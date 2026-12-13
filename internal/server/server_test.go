package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"

	nostr "github.com/nbd-wtf/go-nostr"

	"github.com/lluz55/dl_store/internal/apkinfo"
	"github.com/lluz55/dl_store/internal/catalog"
	"github.com/lluz55/dl_store/internal/nip98"
	"github.com/lluz55/dl_store/internal/push"
	"github.com/lluz55/dl_store/internal/registry"
)

const public = "https://dl-conn.example.ts.net/store"

type person struct{ sk, pub string }

func newPerson() person {
	sk := nostr.GeneratePrivateKey()
	pub, _ := nostr.GetPublicKey(sk)
	return person{sk, pub}
}

type fakePush struct {
	mu   sync.Mutex
	sent map[string][]push.Message // pub → messages
}

func (f *fakePush) Notify(to []string, m push.Message) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range to {
		f.sent[p] = append(f.sent[p], m)
	}
}
func (f *fakePush) PubKey() string { return "store" }

type env struct {
	t                  *testing.T
	h                  http.Handler
	lluz, fiama, maria person
	stranger           person
	push               *fakePush
}

// fakeAPK is "PK\x03\x04" + JSON(apkinfo.Info): the stub parser reads it back.
func fakeAPK(info apkinfo.Info) []byte {
	b, _ := json.Marshal(info)
	return append([]byte("PK\x03\x04"), b...)
}

func stubParse(path string) (apkinfo.Info, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return apkinfo.Info{}, err
	}
	var info apkinfo.Info
	err = json.Unmarshal(b[4:], &info)
	return info, err
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, lluz: newPerson(), fiama: newPerson(), maria: newPerson(), stranger: newPerson(),
		push: &fakePush{sent: map[string][]push.Message{}}}
	reg, err := registry.New(
		map[string]string{"lluz": e.lluz.pub, "fiama": e.fiama.pub, "maria": e.maria.pub},
		map[string][]string{"todos": {"lluz", "fiama", "maria"}},
		[]string{"lluz"},
	)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := catalog.Open(t.TempDir(), 3)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{PublicURL: public, Registry: registry.NewLive(reg), Catalog: cat, Verifier: nip98.NewVerifier(),
		Push: e.push, MaxAPK: 10 << 20, ParseAPK: stubParse}
	e.h = s.Handler()
	return e
}

func (e *env) do(who person, method, path string, body []byte, ctype string) *httptest.ResponseRecorder {
	e.t.Helper()
	hash := ""
	if body != nil {
		hash = nip98.HashBody(body)
	}
	auth, err := nip98.Sign(who.sk, method, public+path, hash)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.doRaw(auth, method, path, body, ctype)
}

func (e *env) doRaw(auth, method, path string, body []byte, ctype string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if auth != "" {
		req.Header.Set(nip98.Header, auth)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func publishBody(t *testing.T, meta map[string]any, apk []byte, icon []byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mb, _ := json.Marshal(meta)
	_ = mw.WriteField("meta", string(mb))
	w, _ := mw.CreateFormFile("apk", "app.apk")
	_, _ = w.Write(apk)
	if icon != nil {
		w, _ = mw.CreateFormFile("icon", "icon.png")
		_, _ = w.Write(icon)
	}
	_ = mw.Close()
	return buf.Bytes(), mw.FormDataContentType()
}

var pngIcon = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)

func info(vc int64, cert string) apkinfo.Info {
	return apkinfo.Info{Package: "com.lluz.demo", VersionCode: vc, VersionName: "1.0." + string(rune('0'+vc)), CertSHA256: cert}
}

func (e *env) publish(meta map[string]any, inf apkinfo.Info) *httptest.ResponseRecorder {
	body, ct := publishBody(e.t, meta, fakeAPK(inf), pngIcon)
	return e.do(e.lluz, "POST", "/api/admin/releases", body, ct)
}

type catalogResp struct {
	Apps []struct {
		Package  string `json:"package"`
		IconPath string `json:"icon_path"`
		Releases []struct {
			VersionCode int64  `json:"version_code"`
			Channel     string `json:"channel"`
			APKPath     string `json:"apk_path"`
			SHA256      string `json:"sha256"`
		} `json:"releases"`
	} `json:"apps"`
}

func (e *env) catalog(who person) catalogResp {
	e.t.Helper()
	rec := e.do(who, "GET", "/api/catalog", nil, "")
	if rec.Code != 200 {
		e.t.Fatalf("catalog: %d %s", rec.Code, rec.Body)
	}
	var c catalogResp
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
		e.t.Fatal(err)
	}
	return c
}

func codes(c catalogResp) []int64 {
	var out []int64
	for _, a := range c.Apps {
		for _, r := range a.Releases {
			out = append(out, r.VersionCode)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func TestPublishAndVisibility(t *testing.T) {
	e := newEnv(t)

	// First release without access is refused.
	if rec := e.publish(map[string]any{"name": "Demo", "channel": "stable"}, info(1, "c1")); rec.Code != 400 ||
		!strings.Contains(rec.Body.String(), "access") {
		t.Fatalf("want 400 access required, got %d %s", rec.Code, rec.Body)
	}

	// Stable for lluz+fiama, then a beta only for lluz.
	if rec := e.publish(map[string]any{"name": "Demo", "access": []string{"lluz", "fiama"}, "changelog": "first"}, info(1, "c1")); rec.Code != 201 {
		t.Fatalf("publish v1: %d %s", rec.Code, rec.Body)
	}
	if rec := e.publish(map[string]any{"channel": "beta", "audience": []string{"lluz"}}, info(2, "c1")); rec.Code != 201 {
		t.Fatalf("publish v2: %d %s", rec.Code, rec.Body)
	}

	if got := codes(e.catalog(e.lluz)); len(got) != 2 {
		t.Fatalf("lluz sees %v, want both", got)
	}
	if got := codes(e.catalog(e.fiama)); len(got) != 1 || got[0] != 1 {
		t.Fatalf("fiama sees %v, want [1]", got)
	}
	if got := e.catalog(e.maria); len(got.Apps) != 0 {
		t.Fatalf("maria sees %v, want nothing", got)
	}

	// Push went to the audience only.
	if n := len(e.push.sent[e.fiama.pub]); n != 1 {
		t.Fatalf("fiama got %d pushes, want 1 (only v1)", n)
	}
	if n := len(e.push.sent[e.maria.pub]); n != 0 {
		t.Fatalf("maria got %d pushes", n)
	}

	// Fiama cannot download the beta, can download v1 and its sha matches.
	if rec := e.do(e.fiama, "GET", "/api/apps/com.lluz.demo/releases/2/apk", nil, ""); rec.Code != 404 {
		t.Fatalf("fiama beta download: %d", rec.Code)
	}
	rec := e.do(e.fiama, "GET", "/api/apps/com.lluz.demo/releases/1/apk", nil, "")
	if rec.Code != 200 {
		t.Fatalf("fiama v1 download: %d", rec.Code)
	}
	sum := sha256.Sum256(rec.Body.Bytes())
	if rec.Header().Get("X-Content-SHA256") != hex.EncodeToString(sum[:]) {
		t.Fatal("sha header does not match body")
	}
	// Icon is served to someone with access.
	c := e.catalog(e.fiama)
	if rec := e.do(e.fiama, "GET", c.Apps[0].IconPath, nil, ""); rec.Code != 200 {
		t.Fatalf("icon: %d", rec.Code)
	}

	// Promote the beta to everyone with access: fiama is notified.
	body, _ := json.Marshal(map[string]any{"audience": []string{}})
	if rec := e.do(e.lluz, "PUT", "/api/admin/apps/com.lluz.demo/releases/2/audience", body, "application/json"); rec.Code != 200 {
		t.Fatalf("set audience: %d %s", rec.Code, rec.Body)
	}
	if got := codes(e.catalog(e.fiama)); len(got) != 2 {
		t.Fatalf("after promotion fiama sees %v", got)
	}
	if n := len(e.push.sent[e.fiama.pub]); n != 2 {
		t.Fatalf("fiama pushes after promotion = %d, want 2", n)
	}

	// Widen app access to the group: maria now sees stable+beta.
	body, _ = json.Marshal(map[string]any{"access": []string{"todos"}})
	if rec := e.do(e.lluz, "PUT", "/api/admin/apps/com.lluz.demo/access", body, "application/json"); rec.Code != 200 {
		t.Fatalf("set access: %d %s", rec.Code, rec.Body)
	}
	if got := codes(e.catalog(e.maria)); len(got) != 2 {
		t.Fatalf("maria after access sees %v", got)
	}
}

func TestPublishRules(t *testing.T) {
	e := newEnv(t)
	if rec := e.publish(map[string]any{"name": "Demo", "access": []string{"todos"}}, info(5, "c1")); rec.Code != 201 {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	cases := []struct {
		name string
		meta map[string]any
		inf  apkinfo.Info
		code int
	}{
		{"older versionCode in channel", map[string]any{}, info(4, "c1"), 409},
		{"same versionCode", map[string]any{"channel": "beta"}, info(5, "c1"), 409},
		{"other certificate", map[string]any{}, info(6, "OTHER"), 409},
		{"unknown audience", map[string]any{"audience": []string{"joao"}}, info(6, "c1"), 400},
		{"bad channel", map[string]any{"channel": "nightly"}, info(6, "c1"), 400},
		{"expect_package mismatch", map[string]any{"expect_package": "com.other"}, info(6, "c1"), 400},
	}
	for _, c := range cases {
		if rec := e.publish(c.meta, c.inf); rec.Code != c.code {
			t.Errorf("%s: got %d %s, want %d", c.name, rec.Code, rec.Body, c.code)
		}
	}
	// A beta with a lower versionCode than stable is fine (separate channel).
	if rec := e.publish(map[string]any{"channel": "beta"}, info(3, "c1")); rec.Code != 201 {
		t.Errorf("lower beta: %d %s", rec.Code, rec.Body)
	}
}

func TestAuth(t *testing.T) {
	e := newEnv(t)

	if rec := e.doRaw("", "GET", "/api/me", nil, ""); rec.Code != 401 {
		t.Errorf("no header: %d", rec.Code)
	}
	if rec := e.do(e.stranger, "GET", "/api/me", nil, ""); rec.Code != 403 {
		t.Errorf("unregistered key: %d", rec.Code)
	}
	if rec := e.do(e.fiama, "GET", "/api/admin/apps", nil, ""); rec.Code != 403 {
		t.Errorf("non-publisher on admin: %d", rec.Code)
	}

	// Signed for another URL.
	auth, _ := nip98.Sign(e.fiama.sk, "GET", public+"/api/catalog", "")
	if rec := e.doRaw(auth, "GET", "/api/me", nil, ""); rec.Code != 401 {
		t.Errorf("wrong url: %d", rec.Code)
	}
	// Signed for another method.
	auth, _ = nip98.Sign(e.fiama.sk, "POST", public+"/api/me", "")
	if rec := e.doRaw(auth, "GET", "/api/me", nil, ""); rec.Code != 401 {
		t.Errorf("wrong method: %d", rec.Code)
	}
	// Replay.
	auth, _ = nip98.Sign(e.fiama.sk, "GET", public+"/api/me", "")
	if rec := e.doRaw(auth, "GET", "/api/me", nil, ""); rec.Code != 200 {
		t.Fatalf("first use: %d %s", rec.Code, rec.Body)
	}
	if rec := e.doRaw(auth, "GET", "/api/me", nil, ""); rec.Code != 401 {
		t.Errorf("replay: %d", rec.Code)
	}

	// Body swapped after signing.
	good, ct := publishBody(t, map[string]any{"name": "Demo", "access": []string{"todos"}}, fakeAPK(info(1, "c1")), nil)
	evil, _ := publishBody(t, map[string]any{"name": "Evil", "access": []string{"todos"}}, fakeAPK(info(1, "c1")), nil)
	auth, _ = nip98.Sign(e.lluz.sk, "POST", public+"/api/admin/releases", nip98.HashBody(good))
	if rec := e.doRaw(auth, "POST", "/api/admin/releases", evil, ct); rec.Code != 400 {
		t.Errorf("swapped body: %d %s", rec.Code, rec.Body)
	}
	// Publish without payload hash.
	auth, _ = nip98.Sign(e.lluz.sk, "POST", public+"/api/admin/releases", "")
	if rec := e.doRaw(auth, "POST", "/api/admin/releases", good, ct); rec.Code != 400 {
		t.Errorf("no payload tag: %d", rec.Code)
	}

	var me meResp
	rec := e.do(e.lluz, "GET", "/api/me", nil, "")
	_ = json.Unmarshal(rec.Body.Bytes(), &me)
	if me.Name != "lluz" || !me.Publisher {
		t.Errorf("me = %+v", me)
	}
}

func TestPruneKeepsPerChannel(t *testing.T) {
	e := newEnv(t) // keep = 3
	if rec := e.publish(map[string]any{"name": "Demo", "access": []string{"todos"}}, info(1, "c1")); rec.Code != 201 {
		t.Fatal(rec.Body)
	}
	for vc := int64(2); vc <= 5; vc++ {
		if rec := e.publish(map[string]any{}, info(vc, "c1")); rec.Code != 201 {
			t.Fatal(rec.Body)
		}
	}
	if got := codes(e.catalog(e.lluz)); len(got) != 3 || got[0] != 3 {
		t.Fatalf("kept %v, want [3 4 5]", got)
	}
	if rec := e.do(e.lluz, "GET", "/api/apps/com.lluz.demo/releases/1/apk", nil, ""); rec.Code != 404 {
		t.Errorf("pruned apk still served: %d", rec.Code)
	}
	_ = io.Discard
}
