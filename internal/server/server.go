// Package server is the store's HTTP API. It sits behind the dl_conn proxy
// (prefix /store, stripped), so every request has already passed dl_conn's
// session check; this layer adds the store's own identity check (NIP-98 in
// X-Nostr-Auth) and per-user visibility.
//
// Device routes:
//
//	GET  /api/me
//	GET  /api/catalog
//	GET  /api/apps/{pkg}/releases/{vc}/apk
//	GET  /api/apps/{pkg}/files/{name}
//
// Publisher routes:
//
//	GET  /api/admin/audience
//	GET  /api/admin/apps
//	POST /api/admin/releases                       multipart: meta, apk, icon, screenshot…
//	PUT  /api/admin/apps/{pkg}/access              {"access": [...]}
//	PUT  /api/admin/apps/{pkg}/releases/{vc}/audience {"audience": [...]}
package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/lluz55/dl_store/internal/apkinfo"
	"github.com/lluz55/dl_store/internal/catalog"
	"github.com/lluz55/dl_store/internal/nip98"
	"github.com/lluz55/dl_store/internal/push"
	"github.com/lluz55/dl_store/internal/registry"
)

// Server wires the pieces together.
type Server struct {
	PublicURL string // e.g. https://dl-conn.tailb4704.ts.net/store (no trailing slash)
	Registry  *registry.Live
	// Identities, when set, lets publishers add users and groups at runtime.
	Identities *registry.Store
	Catalog   *catalog.Catalog
	Verifier  *nip98.Verifier
	Push      push.Notifier
	MaxAPK    int64 // bytes
	// ParseAPK reads an APK; nil means apkinfo.Parse (tests stub it).
	ParseAPK func(path string) (apkinfo.Info, error)
}

type ctxKey struct{}

func userFrom(r *http.Request) registry.User {
	u, _ := r.Context().Value(ctxKey{}).(registry.User)
	return u
}

func payloadFrom(r *http.Request) string {
	p, _ := r.Context().Value(payloadKey{}).(string)
	return p
}

type payloadKey struct{}

// Handler returns the routed handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })

	mux.Handle("GET /api/me", s.auth(false, s.handleMe))
	mux.Handle("GET /api/catalog", s.auth(false, s.handleCatalog))
	mux.Handle("GET /api/apps/{pkg}/releases/{vc}/apk", s.auth(false, s.handleAPK))
	mux.Handle("GET /api/apps/{pkg}/files/{name}", s.auth(false, s.handleFile))

	mux.Handle("GET /api/admin/audience", s.auth(true, s.handleAudience))
	mux.Handle("GET /api/admin/apps", s.auth(true, s.handleAdminApps))
	mux.Handle("POST /api/admin/releases", s.auth(true, s.handlePublish))
	mux.Handle("PUT /api/admin/apps/{pkg}/access", s.auth(true, s.handleSetAccess))
	mux.Handle("PUT /api/admin/apps/{pkg}/releases/{vc}/audience", s.auth(true, s.handleSetAudience))
	mux.Handle("POST /api/admin/users", s.auth(true, s.handleAddUser))
	mux.Handle("DELETE /api/admin/users/{name}", s.auth(true, s.handleRemoveUser))
	mux.Handle("PUT /api/admin/groups/{name}", s.auth(true, s.handleSetGroup))
	mux.Handle("DELETE /api/admin/groups/{name}", s.auth(true, s.handleRemoveGroup))
	return mux
}

// auth verifies NIP-98 against the public URL the client saw.
func (s *Server) auth(publisherOnly bool, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		url := s.PublicURL + r.URL.RequestURI()
		claims, err := s.Verifier.Verify(r.Header.Get(nip98.Header), r.Method, url)
		if err != nil {
			log.Printf("auth: %s %s: %v", r.Method, r.URL.Path, err)
			writeErr(w, http.StatusUnauthorized, "nostr auth required (NIP-98 in "+nip98.Header+")")
			return
		}
		u, ok := s.Registry.Get().UserByPub(claims.PubKey)
		if !ok {
			log.Printf("auth: unknown key %s on %s", claims.PubKey[:12], r.URL.Path)
			writeErr(w, http.StatusForbidden, "this key is not registered in the store")
			return
		}
		if publisherOnly && !s.Registry.Get().IsPublisher(u.Name) {
			writeErr(w, http.StatusForbidden, u.Name+" is not a publisher")
			return
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, u)
		ctx = context.WithValue(ctx, payloadKey{}, claims.Payload)
		next(w, r.WithContext(ctx))
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// --- device routes ---------------------------------------------------------

type meResp struct {
	Name        string `json:"name"`
	Npub        string `json:"npub"`
	Publisher   bool   `json:"publisher"`
	StorePubKey string `json:"store_pubkey,omitempty"`
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	writeJSON(w, http.StatusOK, meResp{u.Name, u.Npub, s.Registry.Get().IsPublisher(u.Name), s.Push.PubKey()})
}

type releaseView struct {
	VersionCode int64  `json:"version_code"`
	VersionName string `json:"version_name"`
	Channel     string `json:"channel"`
	Changelog   string `json:"changelog,omitempty"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	MinSDK      int32  `json:"min_sdk,omitempty"`
	PublishedAt string `json:"published_at"`
	APKPath     string `json:"apk_path"`
}

type appView struct {
	Package     string        `json:"package"`
	Name        string        `json:"name"`
	Summary     string        `json:"summary,omitempty"`
	Description string        `json:"description,omitempty"`
	IconPath    string        `json:"icon_path,omitempty"`
	Screenshots []string      `json:"screenshot_paths,omitempty"`
	CertSHA256  string        `json:"cert_sha256"`
	UpdatedAt   string        `json:"updated_at"`
	Releases    []releaseView `json:"releases"`
}

func (s *Server) canSeeApp(user string, a *catalog.App) bool {
	return s.Registry.Get().IsPublisher(user) || s.Registry.Get().Includes(a.Access, user)
}

func (s *Server) canSeeRelease(user string, a *catalog.App, rel catalog.Release) bool {
	return s.Registry.Get().IsPublisher(user) || s.Registry.Get().Includes(a.EffectiveAudience(rel), user)
}

func (s *Server) view(user string, a *catalog.App) (appView, bool) {
	if !s.canSeeApp(user, a) {
		return appView{}, false
	}
	v := appView{
		Package: a.Package, Name: a.Name, Summary: a.Summary, Description: a.Description,
		CertSHA256: a.CertSHA256, UpdatedAt: a.UpdatedAt.Format(timeFmt),
		Releases: []releaseView{},
	}
	if a.Icon != "" {
		v.IconPath = filePath(a.Package, a.Icon)
	}
	for _, sh := range a.Screenshots {
		v.Screenshots = append(v.Screenshots, filePath(a.Package, sh))
	}
	for _, rel := range a.Releases {
		if !s.canSeeRelease(user, a, rel) {
			continue
		}
		v.Releases = append(v.Releases, releaseView{
			VersionCode: rel.VersionCode, VersionName: rel.VersionName, Channel: rel.Channel,
			Changelog: rel.Changelog, SHA256: rel.SHA256, Size: rel.Size, MinSDK: rel.MinSDK,
			PublishedAt: rel.PublishedAt.Format(timeFmt),
			APKPath:     "/api/apps/" + a.Package + "/releases/" + strconv.FormatInt(rel.VersionCode, 10) + "/apk",
		})
	}
	if len(v.Releases) == 0 && !s.Registry.Get().IsPublisher(user) {
		return appView{}, false
	}
	return v, true
}

const timeFmt = "2006-01-02T15:04:05Z07:00"

func filePath(pkg, name string) string { return "/api/apps/" + pkg + "/files/" + name }

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	out := []appView{}
	for _, a := range s.Catalog.List() {
		if v, ok := s.view(u.Name, &a); ok {
			out = append(out, v)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": out})
}

func (s *Server) handleAPK(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	a, ok := s.Catalog.Get(r.PathValue("pkg"))
	vc, err := strconv.ParseInt(r.PathValue("vc"), 10, 64)
	if !ok || err != nil || !s.canSeeApp(u.Name, &a) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	for _, rel := range a.Releases {
		if rel.VersionCode != vc || !s.canSeeRelease(u.Name, &a, rel) {
			continue
		}
		f, err := os.Open(s.Catalog.APKPath(a.Package, vc))
		if err != nil {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		defer func() { _ = f.Close() }()
		st, _ := f.Stat()
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Disposition", `attachment; filename="`+a.Package+"-"+strconv.FormatInt(vc, 10)+`.apk"`)
		w.Header().Set("X-Content-SHA256", rel.SHA256)
		w.Header().Set("Cache-Control", "private, no-store")
		http.ServeContent(w, r, "", st.ModTime(), f) // supports Range for resumed downloads
		log.Printf("download: %s %s %d", u.Name, a.Package, vc)
		return
	}
	writeErr(w, http.StatusNotFound, "not found")
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	a, ok := s.Catalog.Get(r.PathValue("pkg"))
	name := r.PathValue("name")
	if !ok || !s.canSeeApp(u.Name, &a) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	known := name == a.Icon
	for _, sh := range a.Screenshots {
		known = known || name == sh
	}
	if !known || strings.ContainsAny(name, `/\`) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, s.Catalog.FilePath(a.Package, name))
}

// --- publisher routes ------------------------------------------------------

func (s *Server) handleAudience(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.Registry.Get().Describe())
}

type adminRelease struct {
	catalog.Release
	ResolvedAudience []string `json:"resolved_audience"`
}

type adminApp struct {
	catalog.App
	ResolvedAccess []string       `json:"resolved_access"`
	Releases       []adminRelease `json:"releases"`
}

func (s *Server) adminView(a catalog.App) adminApp {
	out := adminApp{App: a, ResolvedAccess: s.Registry.Get().Resolve(a.Access), Releases: []adminRelease{}}
	for _, rel := range a.Releases {
		out.Releases = append(out.Releases, adminRelease{rel, s.Registry.Get().Resolve(a.EffectiveAudience(rel))})
	}
	return out
}

func (s *Server) handleAdminApps(w http.ResponseWriter, _ *http.Request) {
	out := []adminApp{}
	for _, a := range s.Catalog.List() {
		out = append(out, s.adminView(a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": out})
}

// readJSONBody reads a small JSON body and checks it against the signed payload hash.
func readJSONBody(r *http.Request, v any) error {
	b, err := readLimited(r, 64<<10)
	if err != nil {
		return err
	}
	if p := payloadFrom(r); p == "" || p != nip98.HashBody(b) {
		return errors.New("body does not match the payload hash signed in " + nip98.Header)
	}
	return json.Unmarshal(b, v)
}

func (s *Server) handleSetAccess(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Access []string `json:"access"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Registry.Get().Validate(body.Access); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	a, err := s.Catalog.SetAccess(r.PathValue("pkg"), body.Access)
	if err != nil {
		writeCatalogErr(w, err)
		return
	}
	log.Printf("access: %s set %s → %v", userFrom(r).Name, a.Package, body.Access)
	writeJSON(w, http.StatusOK, s.adminView(a))
}

func (s *Server) handleSetAudience(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Audience []string `json:"audience"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Registry.Get().Validate(body.Audience); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	vc, err := strconv.ParseInt(r.PathValue("vc"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad versionCode")
		return
	}
	before, ok := s.Catalog.Get(r.PathValue("pkg"))
	if !ok {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	var prevUsers []string
	for _, rel := range before.Releases {
		if rel.VersionCode == vc {
			prevUsers = s.Registry.Get().Resolve(before.EffectiveAudience(rel))
		}
	}
	a, rel, err := s.Catalog.SetAudience(before.Package, vc, body.Audience)
	if err != nil {
		writeCatalogErr(w, err)
		return
	}
	// Tell only the people who just gained the release.
	added := diff(s.Registry.Get().Resolve(a.EffectiveAudience(rel)), prevUsers)
	s.notify(a, rel, added)
	log.Printf("audience: %s set %s %d → %v (new: %v)", userFrom(r).Name, a.Package, vc, body.Audience, added)
	writeJSON(w, http.StatusOK, s.adminView(a))
}

func diff(now, before []string) []string {
	had := map[string]bool{}
	for _, b := range before {
		had[b] = true
	}
	var out []string
	for _, n := range now {
		if !had[n] {
			out = append(out, n)
		}
	}
	return out
}

func (s *Server) notify(a catalog.App, rel catalog.Release, users []string) {
	var pubs []string
	for _, name := range users {
		if u, ok := s.Registry.Get().User(name); ok {
			pubs = append(pubs, u.PubHex)
		}
	}
	s.Push.Notify(pubs, push.Message{
		Type: "release", Package: a.Package, Name: a.Name,
		VersionCode: rel.VersionCode, VersionName: rel.VersionName, Channel: rel.Channel,
	})
}

func writeCatalogErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, catalog.ErrNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, catalog.ErrCertMismatch), errors.Is(err, catalog.ErrStaleVersion), errors.Is(err, catalog.ErrDuplicate):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, catalog.ErrAccessRequired), errors.Is(err, catalog.ErrBadChannel), errors.Is(err, catalog.ErrNameRequired):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		log.Printf("catalog error: %v", err)
		writeErr(w, http.StatusInternalServerError, "internal error")
	}
}
