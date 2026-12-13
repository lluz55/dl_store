package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lluz55/dl_store/internal/catalog"
	"github.com/lluz55/dl_store/internal/keys"
	"github.com/lluz55/dl_store/internal/nip98"
	"github.com/lluz55/dl_store/internal/push"
	"github.com/lluz55/dl_store/internal/registry"
)

func TestRuntimeUsers(t *testing.T) {
	e := &env{t: t, lluz: newPerson(), fiama: newPerson(), maria: newPerson(), stranger: newPerson(),
		push: &fakePush{sent: map[string][]push.Message{}}}
	dir := t.TempDir()
	ids, err := registry.OpenStore(dir, registry.Declared{
		Users:      map[string]string{"lluz": e.lluz.pub, "maria": e.maria.pub},
		Publishers: []string{"lluz"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cat, _ := catalog.Open(t.TempDir(), 3)
	s := &Server{PublicURL: public, Registry: ids.Live, Identities: ids, Catalog: cat,
		Verifier: nip98.NewVerifier(), Push: e.push, MaxAPK: 10 << 20, ParseAPK: stubParse}
	e.h = s.Handler()
	jsonReq := func(who person, method, path string, v any) int {
		var b []byte
		if v != nil {
			b, _ = json.Marshal(v)
		}
		rec := e.do(who, method, path, b, "application/json")
		if rec.Code >= 300 {
			t.Logf("%s %s → %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Code
	}

	// fiama is unknown until a publisher adds her.
	if c := e.do(e.fiama, http.MethodGet, "/api/me", nil, "").Code; c != http.StatusForbidden {
		t.Fatalf("unknown fiama: %d", c)
	}
	fiamaNpub, _ := keys.PubHex(e.fiama.pub)
	if c := jsonReq(e.maria, http.MethodPost, "/api/admin/users", map[string]string{"name": "fiama", "npub": keys.Npub(fiamaNpub)}); c != http.StatusForbidden {
		t.Fatalf("non-publisher added a user: %d", c)
	}
	if c := jsonReq(e.lluz, http.MethodPost, "/api/admin/users", map[string]string{"name": "fiama", "npub": keys.Npub(fiamaNpub)}); c != http.StatusCreated {
		t.Fatalf("add fiama: %d", c)
	}
	if c := e.do(e.fiama, http.MethodGet, "/api/me", nil, "").Code; c != http.StatusOK {
		t.Fatalf("fiama after add: %d", c)
	}
	// Persisted, and never a publisher.
	b, err := os.ReadFile(filepath.Join(dir, registry.OverlayFile))
	if err != nil || !strings.Contains(string(b), "fiama") {
		t.Fatalf("overlay: %v %s", err, b)
	}
	if ids.Get().IsPublisher("fiama") {
		t.Fatal("API granted publishing")
	}
	// Rules.
	if c := jsonReq(e.lluz, http.MethodPost, "/api/admin/users", map[string]string{"name": "maria", "npub": keys.Npub(fiamaNpub)}); c != http.StatusBadRequest {
		t.Fatalf("redefining Nix user: %d", c)
	}
	if c := jsonReq(e.lluz, http.MethodPost, "/api/admin/users", map[string]string{"name": "outra", "npub": keys.Npub(fiamaNpub)}); c != http.StatusBadRequest {
		t.Fatalf("duplicate key: %d", c)
	}
	if c := jsonReq(e.lluz, http.MethodPost, "/api/admin/users", map[string]string{"name": "x", "npub": "npub1bogus"}); c != http.StatusBadRequest {
		t.Fatalf("bad npub: %d", c)
	}
	// Groups.
	if c := jsonReq(e.lluz, http.MethodPut, "/api/admin/groups/todos", map[string]any{"members": []string{"lluz", "maria", "fiama"}, "replace": true}); c != http.StatusOK {
		t.Fatalf("set group: %d", c)
	}
	if got := ids.Get().Resolve([]string{"todos"}); strings.Join(got, ",") != "fiama,lluz,maria" {
		t.Fatalf("todos = %v", got)
	}
	if c := jsonReq(e.lluz, http.MethodPut, "/api/admin/groups/todos", map[string]any{"members": []string{"ninguem"}}); c != http.StatusBadRequest {
		t.Fatalf("unknown member: %d", c)
	}
	// Remove.
	if c := jsonReq(e.lluz, http.MethodDelete, "/api/admin/users/maria", nil); c != http.StatusBadRequest {
		t.Fatalf("removing Nix user: %d", c)
	}
	if c := jsonReq(e.lluz, http.MethodDelete, "/api/admin/users/fiama", nil); c != http.StatusOK {
		t.Fatalf("remove fiama: %d", c)
	}
	if c := e.do(e.fiama, http.MethodGet, "/api/me", nil, "").Code; c != http.StatusForbidden {
		t.Fatalf("fiama after remove: %d", c)
	}
	if got := ids.Get().Resolve([]string{"todos"}); strings.Join(got, ",") != "lluz,maria" {
		t.Fatalf("todos after rm = %v", got)
	}
	if c := jsonReq(e.lluz, http.MethodDelete, "/api/admin/groups/todos", nil); c != http.StatusOK {
		t.Fatalf("remove group: %d", c)
	}
}
