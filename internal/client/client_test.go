package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	nostr "github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"

	"github.com/lluz55/dl_store/internal/nip98"
)

// The publish body the client signs must be exactly the body the server
// receives, including on the retry after a dl_conn re-login.
func TestPublishSignsBodyAndRetries(t *testing.T) {
	sk := nostr.GeneratePrivateKey()
	nsec, _ := nip19.EncodePrivateKey(sk)
	dir := t.TempDir()
	nsecFile := filepath.Join(dir, "nsec")
	_ = os.WriteFile(nsecFile, []byte(nsec+"\n"), 0o400)
	apk := filepath.Join(dir, "a.apk")
	_ = os.WriteFile(apk, []byte("PK\x03\x04apk"), 0o644)

	var srvURL string
	calls := 0
	v := nip98.NewVerifier()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			if r.Header.Get("X-Dl-Conn-Token") != "tok" {
				http.Error(w, "bad token", 401)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "dl_conn_session", Value: "s1", Path: "/"})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"redirect":"/"}`))
		case "/store/api/admin/releases":
			calls++
			if calls == 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(403) // what the dl_conn proxy answers without a session
				_, _ = w.Write([]byte(`{"error":"forbidden: authenticate at /auth"}`))
				return
			}
			if c, err := r.Cookie("dl_conn_session"); err != nil || c.Value != "s1" {
				t.Errorf("no session cookie on retry")
			}
			body, _ := io.ReadAll(r.Body)
			claims, err := v.Verify(r.Header.Get(nip98.Header), r.Method, srvURL+strings.TrimPrefix(r.URL.RequestURI(), "/store"))
			if err != nil {
				t.Errorf("verify: %v", err)
			}
			if claims.Payload != nip98.HashBody(body) {
				t.Errorf("payload hash does not match body")
			}
			if !strings.Contains(string(body), `"audience":["fiama"]`) {
				t.Errorf("meta missing audience: %s", body)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL + "/store"

	c := New(Settings{BaseURL: srv.URL, Prefix: "/store", NsecFile: nsecFile})
	logins := 0
	c.loginHook = func(context.Context) (string, error) { logins++; return "tok", nil }
	if _, err := c.Publish(context.Background(), PublishRequest{APK: apk, Audience: []string{"fiama"}}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || logins != 2 {
		t.Fatalf("calls=%d logins=%d, want 2 and 2", calls, logins)
	}
}
