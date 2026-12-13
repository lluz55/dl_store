package registry

import (
	"reflect"
	"testing"

	nostr "github.com/nbd-wtf/go-nostr"

	"github.com/lluz55/dl_store/internal/keys"
)

func pub() string {
	p, _ := nostr.GetPublicKey(nostr.GeneratePrivateKey())
	return p
}

func TestResolveAndIncludes(t *testing.T) {
	a, b, c := pub(), pub(), pub()
	r, err := New(map[string]string{"lluz": keys.Npub(a), "fiama": b, "maria": c},
		map[string][]string{"todos": {"lluz", "fiama", "maria"}, "casal": {"lluz", "fiama"}}, []string{"lluz"})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Resolve([]string{"casal", "maria", "sumido"}); !reflect.DeepEqual(got, []string{"fiama", "lluz", "maria"}) {
		t.Fatalf("resolve = %v", got)
	}
	if !r.Includes([]string{"todos"}, "maria") || r.Includes([]string{"casal"}, "maria") {
		t.Fatal("includes wrong")
	}
	if u, ok := r.UserByPub(a); !ok || u.Name != "lluz" {
		t.Fatal("npub not decoded")
	}
	if r.Validate([]string{"todos", "fiama"}) != nil || r.Validate([]string{"joao"}) == nil {
		t.Fatal("validate wrong")
	}
}

func TestNewRejects(t *testing.T) {
	a := pub()
	cases := map[string]func() error{
		"bad key": func() error { _, err := New(map[string]string{"x": "npub1nope"}, nil, nil); return err },
		"dup key": func() error { _, err := New(map[string]string{"x": a, "y": a}, nil, nil); return err },
		"unknown member": func() error {
			_, err := New(map[string]string{"x": a}, map[string][]string{"g": {"z"}}, nil)
			return err
		},
		"group=user name": func() error {
			_, err := New(map[string]string{"x": a}, map[string][]string{"x": {"x"}}, nil)
			return err
		},
		"bad publisher": func() error { _, err := New(map[string]string{"x": a}, nil, []string{"z"}); return err },
		"bad name":      func() error { _, err := New(map[string]string{"Not OK": a}, nil, nil); return err },
	}
	for name, f := range cases {
		if f() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
