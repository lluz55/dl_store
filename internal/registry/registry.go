// Package registry holds the named identities declared in the host's Nix
// config: users (name → npub), groups (name → users) and publishers.
//
// Access lists elsewhere (app access, release audience) are lists of
// principal names, each a user or a group. They are resolved at check time,
// so editing a group in Nix changes who sees what without touching the
// catalog.
package registry

import (
	"fmt"
	"regexp"
	"sort"

	"github.com/lluz55/dl_store/internal/keys"
)

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// User is one named identity.
type User struct {
	Name   string `json:"name"`
	Npub   string `json:"npub"`
	PubHex string `json:"-"`
}

// Registry is immutable after New.
type Registry struct {
	users      map[string]User     // by name
	byPub      map[string]string   // pubhex → name
	groups     map[string][]string // group → user names
	publishers map[string]bool
}

// New validates the declared identities. users maps name → npub (or hex).
func New(users map[string]string, groups map[string][]string, publishers []string) (*Registry, error) {
	r := &Registry{
		users:      map[string]User{},
		byPub:      map[string]string{},
		groups:     map[string][]string{},
		publishers: map[string]bool{},
	}
	for name, key := range users {
		if !nameRe.MatchString(name) {
			return nil, fmt.Errorf("user name %q: must match %s", name, nameRe)
		}
		pub, err := keys.PubHex(key)
		if err != nil {
			return nil, fmt.Errorf("user %q: %w", name, err)
		}
		if other, dup := r.byPub[pub]; dup {
			return nil, fmt.Errorf("users %q and %q share the same key", other, name)
		}
		r.users[name] = User{Name: name, Npub: keys.Npub(pub), PubHex: pub}
		r.byPub[pub] = name
	}
	for g, members := range groups {
		if !nameRe.MatchString(g) {
			return nil, fmt.Errorf("group name %q: must match %s", g, nameRe)
		}
		if _, clash := r.users[g]; clash {
			return nil, fmt.Errorf("%q is both a user and a group", g)
		}
		for _, m := range members {
			if _, ok := r.users[m]; !ok {
				return nil, fmt.Errorf("group %q: unknown user %q", g, m)
			}
		}
		r.groups[g] = append([]string(nil), members...)
	}
	for _, p := range publishers {
		if _, ok := r.users[p]; !ok {
			return nil, fmt.Errorf("publisher %q is not a declared user", p)
		}
		r.publishers[p] = true
	}
	return r, nil
}

// UserByPub returns the user owning a hex public key.
func (r *Registry) UserByPub(pub string) (User, bool) {
	name, ok := r.byPub[pub]
	if !ok {
		return User{}, false
	}
	return r.users[name], true
}

// User returns a user by name.
func (r *Registry) User(name string) (User, bool) {
	u, ok := r.users[name]
	return u, ok
}

// IsPublisher reports whether the named user may publish.
func (r *Registry) IsPublisher(name string) bool { return r.publishers[name] }

// Validate checks that every principal names a user or a group.
func (r *Registry) Validate(principals []string) error {
	for _, p := range principals {
		if _, ok := r.users[p]; ok {
			continue
		}
		if _, ok := r.groups[p]; ok {
			continue
		}
		return fmt.Errorf("unknown user or group %q (see list_audience)", p)
	}
	return nil
}

// Resolve expands principals into a sorted, de-duplicated list of user names.
// Unknown names are skipped (a group may have been removed from Nix).
func (r *Registry) Resolve(principals []string) []string {
	set := map[string]bool{}
	for _, p := range principals {
		if _, ok := r.users[p]; ok {
			set[p] = true
		}
		for _, m := range r.groups[p] {
			set[m] = true
		}
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Includes reports whether user is covered by principals.
func (r *Registry) Includes(principals []string, user string) bool {
	for _, p := range principals {
		if p == user {
			return true
		}
		for _, m := range r.groups[p] {
			if m == user {
				return true
			}
		}
	}
	return false
}

// Audience is the registry as shown to a publisher.
type Audience struct {
	Users      []User              `json:"users"`
	Groups     map[string][]string `json:"groups"`
	Publishers []string            `json:"publishers"`
}

// Describe lists users, groups and publishers, sorted.
func (r *Registry) Describe() Audience {
	a := Audience{Groups: map[string][]string{}}
	for _, u := range r.users {
		a.Users = append(a.Users, u)
	}
	sort.Slice(a.Users, func(i, j int) bool { return a.Users[i].Name < a.Users[j].Name })
	for g, m := range r.groups {
		a.Groups[g] = append([]string(nil), m...)
	}
	for p := range r.publishers {
		a.Publishers = append(a.Publishers, p)
	}
	sort.Strings(a.Publishers)
	return a
}

// AllUsers returns every user, sorted by name.
func (r *Registry) AllUsers() []User { return r.Describe().Users }
