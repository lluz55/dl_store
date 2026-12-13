package main

import (
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"

	"github.com/lluz55/dl_store/internal/keys"
)

func npub(t *testing.T) string {
	t.Helper()
	pub, _ := nostr.GetPublicKey(nostr.GeneratePrivateKey())
	return keys.Npub(pub)
}

func TestAdmin(t *testing.T) {
	nixUser := npub(t)
	cfg := Config{DataDir: t.TempDir(), Users: map[string]string{"lluz": nixUser}, Publishers: []string{"lluz"}}
	run := func(args ...string) (string, error) { return admin(cfg, args) }

	fiama := npub(t)
	if _, err := run("users", "add", "fiama", fiama); err != nil {
		t.Fatal(err)
	}
	if _, err := run("users", "add", "fiama", npub(t)); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if _, err := run("users", "add", "outra", fiama); err == nil {
		t.Fatal("duplicate key accepted")
	}
	if _, err := run("users", "add", "lluz", npub(t)); err == nil {
		t.Fatal("redefining a Nix user accepted")
	}
	if _, err := run("users", "add", "Maria", npub(t)); err == nil {
		t.Fatal("bad name accepted")
	}
	if _, err := run("groups", "set", "todos", "lluz", "fiama"); err != nil {
		t.Fatal(err)
	}
	if _, err := run("groups", "add", "todos", "ninguem"); err == nil {
		t.Fatal("unknown member accepted")
	}
	r, err := loadRegistry(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Resolve([]string{"todos"}); strings.Join(got, ",") != "fiama,lluz" {
		t.Fatalf("todos = %v", got)
	}
	if _, err := run("users", "rm", "lluz"); err == nil {
		t.Fatal("removing a Nix user accepted")
	}
	if _, err := run("users", "rm", "fiama"); err != nil {
		t.Fatal(err)
	}
	r, _ = loadRegistry(cfg)
	if got := r.Resolve([]string{"todos"}); strings.Join(got, ",") != "lluz" {
		t.Fatalf("after rm todos = %v", got)
	}
	out, err := run("users", "list")
	if err != nil || !strings.Contains(out, nixUser) {
		t.Fatalf("list: %v %s", err, out)
	}
}
