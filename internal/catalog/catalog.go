// Package catalog keeps the store's apps and releases.
//
// State is one JSON file rewritten atomically on every change; files live
// beside it:
//
//	<dir>/catalog.json
//	<dir>/apps/<package>/<versionCode>.apk
//	<dir>/apps/<package>/icon.<ext>
//	<dir>/apps/<package>/shot-<n>.<ext>
//
// The catalog knows principals only as names; resolving them against the
// registry is the server's job.
package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/lluz55/dl_store/internal/apkinfo"
)

// Channels a release can be published to.
const (
	Stable = "stable"
	Beta   = "beta"
)

// ValidChannel reports whether c is a known channel.
func ValidChannel(c string) bool { return c == Stable || c == Beta }

// Release is one published APK.
type Release struct {
	VersionCode int64     `json:"version_code"`
	VersionName string    `json:"version_name"`
	Channel     string    `json:"channel"`
	Changelog   string    `json:"changelog,omitempty"`
	Audience    []string  `json:"audience,omitempty"` // empty = the app's access
	SHA256      string    `json:"sha256"`
	Size        int64     `json:"size"`
	MinSDK      int32     `json:"min_sdk,omitempty"`
	PublishedAt time.Time `json:"published_at"`
	PublishedBy string    `json:"published_by"`
}

// App is one Android package.
type App struct {
	Package     string    `json:"package"`
	Name        string    `json:"name"`
	Summary     string    `json:"summary,omitempty"`
	Description string    `json:"description,omitempty"`
	Icon        string    `json:"icon,omitempty"`        // file name
	Screenshots []string  `json:"screenshots,omitempty"` // file names
	Access      []string  `json:"access"`
	CertSHA256  string    `json:"cert_sha256"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Releases    []Release `json:"releases"` // newest versionCode first
}

// EffectiveAudience is who a release reaches.
func (a *App) EffectiveAudience(r Release) []string {
	if len(r.Audience) > 0 {
		return r.Audience
	}
	return a.Access
}

// Image is an uploaded picture, already read into memory and size-checked.
type Image struct {
	Ext  string // png, jpg, webp
	Data []byte
}

// PublishInput is everything a publish carries besides the APK.
type PublishInput struct {
	Name        string
	Summary     string
	Description string
	Changelog   string
	Channel     string
	Access      []string // nil = keep; required on first publish
	Audience    []string // nil = the app's access
	Icon        *Image
	Screenshots []Image // nil = keep, non-nil replaces
	Publisher   string
}

// Errors the server maps to 4xx.
var (
	ErrNotFound       = errors.New("not found")
	ErrCertMismatch   = errors.New("APK is signed with a different certificate than earlier releases of this app")
	ErrStaleVersion   = errors.New("versionCode must be greater than every release already in this channel")
	ErrDuplicate      = errors.New("this versionCode is already published")
	ErrAccessRequired = errors.New("first release of an app needs access (who may see it)")
	ErrBadChannel     = errors.New("channel must be stable or beta")
	ErrNameRequired   = errors.New("first release of an app needs a name")
)

// Catalog is safe for concurrent use.
type Catalog struct {
	dir  string
	keep int // releases kept per channel; older APKs are deleted
	mu   sync.RWMutex
	apps map[string]*App
	now  func() time.Time
}

// Open loads (or creates) the catalog in dir. keep ≤ 0 keeps everything.
func Open(dir string, keep int) (*Catalog, error) {
	if err := os.MkdirAll(filepath.Join(dir, "apps"), 0o750); err != nil {
		return nil, err
	}
	c := &Catalog{dir: dir, keep: keep, apps: map[string]*App{}, now: func() time.Time { return time.Now().UTC() }}
	b, err := os.ReadFile(c.statePath())
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		var list []*App
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, fmt.Errorf("catalog.json: %w", err)
		}
		for _, a := range list {
			c.apps[a.Package] = a
		}
	}
	return c, nil
}

func (c *Catalog) statePath() string { return filepath.Join(c.dir, "catalog.json") }

func (c *Catalog) appDir(pkg string) string { return filepath.Join(c.dir, "apps", pkg) }

// TempDir is where uploads are staged (same filesystem as the store).
func (c *Catalog) TempDir() string { return c.dir }

func (c *Catalog) saveLocked() error {
	list := make([]*App, 0, len(c.apps))
	for _, a := range c.apps {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Package < list[j].Package })
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(c.statePath(), b)
}

func writeAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o640); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Publish adds a release whose APK is staged at apkPath (moved on success)
// and described by info.
func (c *Catalog) Publish(in PublishInput, info apkinfo.Info, apkPath, sha string, size int64) (App, Release, error) {
	if !ValidChannel(in.Channel) {
		return App{}, Release{}, ErrBadChannel
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	app, exists := c.apps[info.Package]
	if !exists {
		if len(in.Access) == 0 {
			return App{}, Release{}, ErrAccessRequired
		}
		name := in.Name
		if name == "" {
			name = info.Label
		}
		if name == "" {
			return App{}, Release{}, ErrNameRequired
		}
		app = &App{Package: info.Package, Name: name, CertSHA256: info.CertSHA256, CreatedAt: now}
	} else {
		if app.CertSHA256 != info.CertSHA256 {
			return App{}, Release{}, ErrCertMismatch
		}
		for _, r := range app.Releases {
			if r.VersionCode == info.VersionCode {
				return App{}, Release{}, ErrDuplicate
			}
			if r.Channel == in.Channel && r.VersionCode > info.VersionCode {
				return App{}, Release{}, ErrStaleVersion
			}
		}
	}
	// Work on a copy so a failed file operation leaves the catalog as it was.
	next := cloneApp(app)
	if in.Name != "" {
		next.Name = in.Name
	}
	if in.Summary != "" {
		next.Summary = in.Summary
	}
	if in.Description != "" {
		next.Description = in.Description
	}
	if in.Access != nil {
		next.Access = append([]string(nil), in.Access...)
	}

	dir := c.appDir(info.Package)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return App{}, Release{}, err
	}
	if in.Icon != nil {
		name := "icon." + in.Icon.Ext
		if err := writeAtomic(filepath.Join(dir, name), in.Icon.Data); err != nil {
			return App{}, Release{}, err
		}
		if next.Icon != "" && next.Icon != name {
			_ = os.Remove(filepath.Join(dir, next.Icon))
		}
		next.Icon = name
	}
	if in.Screenshots != nil {
		var names []string
		stamp := now.Unix()
		for i, s := range in.Screenshots {
			name := fmt.Sprintf("shot-%d-%d.%s", stamp, i, s.Ext)
			if err := writeAtomic(filepath.Join(dir, name), s.Data); err != nil {
				return App{}, Release{}, err
			}
			names = append(names, name)
		}
		for _, old := range next.Screenshots {
			_ = os.Remove(filepath.Join(dir, old))
		}
		next.Screenshots = names
	}

	rel := Release{
		VersionCode: info.VersionCode,
		VersionName: info.VersionName,
		Channel:     in.Channel,
		Changelog:   in.Changelog,
		Audience:    append([]string(nil), in.Audience...),
		SHA256:      sha,
		Size:        size,
		MinSDK:      info.MinSDK,
		PublishedAt: now,
		PublishedBy: in.Publisher,
	}
	if err := os.Rename(apkPath, filepath.Join(dir, apkName(rel.VersionCode))); err != nil {
		return App{}, Release{}, err
	}
	next.Releases = append([]Release{rel}, next.Releases...)
	sort.Slice(next.Releases, func(i, j int) bool { return next.Releases[i].VersionCode > next.Releases[j].VersionCode })
	next.UpdatedAt = now
	pruned := c.prune(next)

	c.apps[info.Package] = next
	if err := c.saveLocked(); err != nil {
		c.apps[info.Package] = app
		if !exists {
			delete(c.apps, info.Package)
		}
		_ = os.Remove(filepath.Join(dir, apkName(rel.VersionCode)))
		return App{}, Release{}, err
	}
	for _, vc := range pruned {
		_ = os.Remove(filepath.Join(dir, apkName(vc)))
	}
	return *cloneApp(next), rel, nil
}

// prune drops releases past c.keep per channel from a and returns their
// versionCodes (files are removed after the state is saved).
func (c *Catalog) prune(a *App) []int64 {
	if c.keep <= 0 {
		return nil
	}
	count := map[string]int{}
	var kept []Release
	var dropped []int64
	for _, r := range a.Releases {
		count[r.Channel]++
		if count[r.Channel] > c.keep {
			dropped = append(dropped, r.VersionCode)
			continue
		}
		kept = append(kept, r)
	}
	a.Releases = kept
	return dropped
}

func apkName(vc int64) string { return fmt.Sprintf("%d.apk", vc) }

// SetAccess replaces who may see an app.
func (c *Catalog) SetAccess(pkg string, access []string) (App, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, ok := c.apps[pkg]
	if !ok {
		return App{}, ErrNotFound
	}
	if len(access) == 0 {
		return App{}, errors.New("access cannot be empty")
	}
	prev := a.Access
	a.Access = append([]string(nil), access...)
	a.UpdatedAt = c.now()
	if err := c.saveLocked(); err != nil {
		a.Access = prev
		return App{}, err
	}
	return *cloneApp(a), nil
}

// SetAudience replaces who a release reaches (nil/empty = the app's access).
func (c *Catalog) SetAudience(pkg string, vc int64, audience []string) (App, Release, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, ok := c.apps[pkg]
	if !ok {
		return App{}, Release{}, ErrNotFound
	}
	for i := range a.Releases {
		if a.Releases[i].VersionCode != vc {
			continue
		}
		prev := a.Releases[i].Audience
		a.Releases[i].Audience = append([]string(nil), audience...)
		if err := c.saveLocked(); err != nil {
			a.Releases[i].Audience = prev
			return App{}, Release{}, err
		}
		return *cloneApp(a), a.Releases[i], nil
	}
	return App{}, Release{}, ErrNotFound
}

// Get returns a copy of one app.
func (c *Catalog) Get(pkg string) (App, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	a, ok := c.apps[pkg]
	if !ok {
		return App{}, false
	}
	return *cloneApp(a), true
}

// List returns copies of every app, sorted by name.
func (c *Catalog) List() []App {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]App, 0, len(c.apps))
	for _, a := range c.apps {
		out = append(out, *cloneApp(a))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// APKPath is the file of a release.
func (c *Catalog) APKPath(pkg string, vc int64) string {
	return filepath.Join(c.appDir(pkg), apkName(vc))
}

// FilePath is an icon or screenshot file of an app.
func (c *Catalog) FilePath(pkg, name string) string {
	return filepath.Join(c.appDir(pkg), filepath.Base(name))
}

func cloneApp(a *App) *App {
	n := *a
	n.Access = append([]string(nil), a.Access...)
	n.Screenshots = append([]string(nil), a.Screenshots...)
	n.Releases = make([]Release, len(a.Releases))
	for i, r := range a.Releases {
		r.Audience = append([]string(nil), r.Audience...)
		n.Releases[i] = r
	}
	return &n
}
