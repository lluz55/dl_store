package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/lluz55/dl_store/internal/keys"
)

// OverlayFile is the name of the runtime registry inside the data dir.
const OverlayFile = "registry.json"

// Overlay holds identities added at runtime (by `dl-store users ...` on the
// host), on top of the ones declared in Nix. Nix users cannot be changed or
// removed here; a group present in both gets the union of members.
type Overlay struct {
	Users      map[string]string   `json:"users"`
	Groups     map[string][]string `json:"groups"`
	Publishers []string            `json:"publishers"`
}

// Declared is the static part, from the daemon config (Nix).
type Declared struct {
	Users      map[string]string
	Groups     map[string][]string
	Publishers []string
}

// LoadOverlay reads <dataDir>/registry.json; a missing file is empty.
func LoadOverlay(dataDir string) (Overlay, error) {
	o := Overlay{Users: map[string]string{}, Groups: map[string][]string{}}
	b, err := os.ReadFile(filepath.Join(dataDir, OverlayFile))
	if errors.Is(err, os.ErrNotExist) {
		return o, nil
	}
	if err != nil {
		return o, err
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return o, fmt.Errorf("%s: %w", OverlayFile, err)
	}
	if o.Users == nil {
		o.Users = map[string]string{}
	}
	if o.Groups == nil {
		o.Groups = map[string][]string{}
	}
	return o, nil
}

// SaveOverlay writes the overlay atomically.
func SaveOverlay(dataDir string, o Overlay) error {
	sort.Strings(o.Publishers)
	b, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dataDir, ".registry-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o640); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dataDir, OverlayFile))
}

// Merge builds the effective registry from Nix + overlay.
func Merge(d Declared, o Overlay) (*Registry, error) {
	users := map[string]string{}
	for n, k := range d.Users {
		users[n] = k
	}
	for n, k := range o.Users {
		if _, nix := d.Users[n]; nix {
			return nil, fmt.Errorf("user %q is declared in Nix; it cannot be redefined at runtime", n)
		}
		users[n] = k
	}
	groups := map[string][]string{}
	add := func(src map[string][]string) {
		for g, ms := range src {
			seen := map[string]bool{}
			for _, m := range groups[g] {
				seen[m] = true
			}
			for _, m := range ms {
				if !seen[m] {
					groups[g] = append(groups[g], m)
					seen[m] = true
				}
			}
			if _, ok := groups[g]; !ok {
				groups[g] = []string{}
			}
		}
	}
	add(d.Groups)
	add(o.Groups)
	pubs := append(append([]string(nil), d.Publishers...), o.Publishers...)
	return New(users, groups, pubs)
}

// Live is a registry that can be swapped while the server runs (SIGHUP).
type Live struct{ p atomic.Pointer[Registry] }

// NewLive wraps r.
func NewLive(r *Registry) *Live {
	l := &Live{}
	l.p.Store(r)
	return l
}

// Get returns the current registry.
func (l *Live) Get() *Registry { return l.p.Load() }

// Set replaces it.
func (l *Live) Set(r *Registry) { l.p.Store(r) }

// Runtime edits. Each validates the merged result before returning, so a
// caller only saves an overlay that the daemon will accept.

// AddUser adds a runtime user. publisher grants publishing (only the host CLI
// offers it; the HTTP API never does, so an agent cannot escalate).
func (o *Overlay) AddUser(d Declared, name, key string, publisher bool) (User, error) {
	pub, err := keys.PubHex(key)
	if err != nil {
		return User{}, fmt.Errorf("invalid npub: %w", err)
	}
	if _, nix := d.Users[name]; nix {
		return User{}, fmt.Errorf("user %q is declared in Nix", name)
	}
	if _, exists := o.Users[name]; exists {
		return User{}, fmt.Errorf("user %q already exists (remove it first to change the npub)", name)
	}
	o.Users[name] = keys.Npub(pub)
	if publisher && !slices.Contains(o.Publishers, name) {
		o.Publishers = append(o.Publishers, name)
	}
	r, err := Merge(d, *o)
	if err != nil {
		delete(o.Users, name)
		o.Publishers = slices.DeleteFunc(o.Publishers, func(s string) bool { return s == name })
		return User{}, err
	}
	u, _ := r.User(name)
	return u, nil
}

// RemoveUser removes a runtime user and its group memberships.
func (o *Overlay) RemoveUser(d Declared, name string) error {
	if _, nix := d.Users[name]; nix {
		return fmt.Errorf("user %q is declared in Nix; remove it in services.dl-store.users", name)
	}
	if _, ok := o.Users[name]; !ok {
		return fmt.Errorf("user %q does not exist", name)
	}
	delete(o.Users, name)
	o.Publishers = slices.DeleteFunc(o.Publishers, func(s string) bool { return s == name })
	for g, ms := range o.Groups {
		o.Groups[g] = slices.DeleteFunc(ms, func(s string) bool { return s == name })
	}
	return nil
}

// SetGroup sets (replace=true) or extends the runtime members of a group.
func (o *Overlay) SetGroup(d Declared, group string, members []string, replace bool) error {
	prev, had := o.Groups[group]
	next := []string{}
	if !replace {
		next = append(next, prev...)
	}
	for _, m := range members {
		if !slices.Contains(next, m) {
			next = append(next, m)
		}
	}
	o.Groups[group] = next
	if _, err := Merge(d, *o); err != nil {
		if had {
			o.Groups[group] = prev
		} else {
			delete(o.Groups, group)
		}
		return err
	}
	return nil
}

// RemoveGroup deletes a runtime group (Nix members, if any, remain).
func (o *Overlay) RemoveGroup(group string) error {
	if _, ok := o.Groups[group]; !ok {
		return fmt.Errorf("group %q does not exist at runtime", group)
	}
	delete(o.Groups, group)
	return nil
}

// Store owns the overlay file and keeps a Live registry in sync with it.
type Store struct {
	*Live
	dir  string
	decl Declared
	mu   sync.Mutex
}

// OpenStore loads Nix + overlay.
func OpenStore(dataDir string, d Declared) (*Store, error) {
	s := &Store{Live: &Live{}, dir: dataDir, decl: d}
	if err := s.Reload(); err != nil {
		return nil, err
	}
	return s, nil
}

// Reload re-reads the overlay (after a host CLI edit); on error the current
// registry stays.
func (s *Store) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, err := LoadOverlay(s.dir)
	if err != nil {
		return err
	}
	r, err := Merge(s.decl, o)
	if err != nil {
		return err
	}
	s.Set(r)
	return nil
}

// Edit applies fn to a fresh copy of the overlay, saves it and swaps the
// live registry. Serialized, so concurrent API calls do not lose updates.
func (s *Store) Edit(fn func(*Overlay, Declared) error) (*Registry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, err := LoadOverlay(s.dir)
	if err != nil {
		return nil, err
	}
	if err := fn(&o, s.decl); err != nil {
		return nil, err
	}
	r, err := Merge(s.decl, o)
	if err != nil {
		return nil, err
	}
	if err := SaveOverlay(s.dir, o); err != nil {
		return nil, err
	}
	s.Set(r)
	return r, nil
}
