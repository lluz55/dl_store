// Package client talks to the store the way a device does, through both
// layers:
//
//  1. dl_conn: an encrypted discover_services DM (NIP-44) to the host returns
//     a one-time token; POST /auth with X-Dl-Conn-Token redeems it for the
//     dl_conn_session cookie, kept in a cookie jar.
//  2. dl_store: every request carries a NIP-98 event in X-Nostr-Auth.
//
// The nsec is read from a file (a sops-nix secret) on every handshake/sign
// and never appears in a result, a log line or an error.
package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"

	nostr "github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip44"

	"github.com/lluz55/dl_store/internal/keys"
	"github.com/lluz55/dl_store/internal/nip98"
)

// Settings is the non-secret configuration.
type Settings struct {
	BaseURL  string   // https://dl-conn.tailb4704.ts.net
	Prefix   string   // /store
	HostPub  string   // dl_conn host pubkey (hex)
	Relays   []string // relays shared with dl_conn
	NsecFile string
}

// Client is safe for sequential use by one process.
type Client struct {
	s    Settings
	http *http.Client
	mu   sync.Mutex
	has  bool // a dl_conn session cookie was obtained
	// loginHook replaces the Nostr handshake in tests.
	loginHook func(context.Context) (string, error)
}

// New builds a client.
func New(s Settings) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		s: s,
		http: &http.Client{
			Jar:     jar,
			Timeout: 15 * time.Minute,
			// A redirect means dl_conn wants a login; never follow it.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// StoreURL is the absolute URL of a store path (the URL that gets signed).
func (c *Client) StoreURL(path string) string {
	return strings.TrimRight(c.s.BaseURL, "/") + c.s.Prefix + path
}

// Body produces a fresh request body each time (a request may be retried).
type Body struct {
	Open        func() (io.ReadCloser, error)
	Size        int64
	SHA256      string // hex, signed into the NIP-98 payload tag
	ContentType string
}

// JSONBody wraps a value.
func JSONBody(v any) (*Body, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return &Body{
		Open:        func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(string(b))), nil },
		Size:        int64(len(b)),
		SHA256:      nip98.HashBody(b),
		ContentType: "application/json",
	}, nil
}

// HTTPError is a non-2xx answer from the store.
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	var m struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(e.Body), &m) == nil && m.Error != "" {
		return fmt.Sprintf("HTTP %d: %s", e.Status, m.Error)
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, strings.TrimSpace(e.Body))
}

// Do sends method path (relative to the store) and returns the body.
func (c *Client) Do(ctx context.Context, method, path string, body *Body) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.has {
		if err := c.login(ctx); err != nil {
			return nil, err
		}
	}
	out, status, err := c.send(ctx, method, path, body)
	if err == nil && needsLogin(status) {
		// The dl_conn session expired or is bound to an old address: one fresh login.
		if err := c.login(ctx); err != nil {
			return nil, err
		}
		out, status, err = c.send(ctx, method, path, body)
	}
	if err != nil {
		return nil, err
	}
	if needsLogin(status) {
		return nil, errors.New("dl_conn refused the session right after login (is this npub authorized in dl_conn?)")
	}
	if status/100 != 2 {
		return nil, &HTTPError{Status: status, Body: string(out)}
	}
	return out, nil
}

// needsLogin: send maps dl_conn's session failure to -401; a redirect is
// dl_conn sending a browser to its login page.
func needsLogin(status int) bool { return status == -401 || (status >= 300 && status < 400) }

// isDlConnAuthFailure tells dl_conn's "no session" apart from the store's own
// 401/403 (always JSON with a different message). dl_conn's proxy answers a
// missing session with 403 {"error":"forbidden: authenticate at /auth"};
// its /auth endpoints use a plain-text 401.
func isDlConnAuthFailure(status int, ctype string, body []byte) bool {
	switch status {
	case http.StatusForbidden:
		return strings.Contains(string(body), "authenticate at /auth")
	case http.StatusUnauthorized:
		return !strings.HasPrefix(ctype, "application/json")
	}
	return false
}

func (c *Client) send(ctx context.Context, method, path string, body *Body) ([]byte, int, error) {
	sk, err := keys.ReadSecretFile(c.s.NsecFile)
	if err != nil {
		return nil, 0, err
	}
	u := c.StoreURL(path)
	var rd io.Reader
	hash := ""
	if body != nil {
		rc, err := body.Open()
		if err != nil {
			return nil, 0, err
		}
		defer func() { _ = rc.Close() }()
		rd = rc
		hash = body.SHA256
	}
	auth, err := nip98.Sign(sk, method, u, hash)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set(nip98.Header, auth)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.ContentLength = body.Size
		req.Header.Set("Content-Type", body.ContentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, cleanErr(method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	status := resp.StatusCode
	if isDlConnAuthFailure(status, resp.Header.Get("Content-Type"), b) {
		status = -401 // dl_conn's session check, not the store's
	}
	return b, status, nil
}

func cleanErr(method, path string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("%s %s: %v", method, path, err)
}

// login runs the dl_conn handshake and redeems the token for a session.
func (c *Client) login(ctx context.Context) error {
	fetch := c.fetchToken
	if c.loginHook != nil {
		fetch = c.loginHook
	}
	token, err := fetch(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.s.BaseURL, "/")+"/auth", nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Dl-Conn-Token", token)
	resp, err := c.http.Do(req)
	if err != nil {
		return cleanErr("POST", "/auth", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("dl_conn /auth: HTTP %d", resp.StatusCode)
	}
	c.has = true
	return nil
}

type discoverRequest struct {
	Action string `json:"action"`
}

type discoverResponse struct {
	AuthToken string `json:"auth_token"`
}

// fetchToken: discover_services DM → host → reply with a short-lived token.
func (c *Client) fetchToken(ctx context.Context) (string, error) {
	sk, err := keys.ReadSecretFile(c.s.NsecFile)
	if err != nil {
		return "", err
	}
	me, err := nostr.GetPublicKey(sk)
	if err != nil {
		return "", errors.New("deriving public key failed")
	}
	ck, err := nip44.GenerateConversationKey(c.s.HostPub, sk)
	if err != nil {
		return "", errors.New("bad dl_conn host key")
	}
	reqJSON, _ := json.Marshal(discoverRequest{Action: "discover_services"})
	content, err := nip44.Encrypt(string(reqJSON), ck)
	if err != nil {
		return "", errors.New("encrypting request failed")
	}
	evt := nostr.Event{PubKey: me, Kind: 4, Content: content, Tags: nostr.Tags{{"p", c.s.HostPub}}, CreatedAt: nostr.Now()}
	if err := evt.Sign(sk); err != nil {
		return "", errors.New("signing request failed")
	}

	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	pool := nostr.NewSimplePool(ctx)
	since := nostr.Timestamp(time.Now().Add(-10 * time.Second).Unix())
	replies := pool.SubscribeMany(ctx, c.s.Relays, nostr.Filter{
		Kinds: []int{4}, Authors: []string{c.s.HostPub},
		Tags: nostr.TagMap{"p": []string{me}}, Since: &since,
	})
	time.Sleep(1500 * time.Millisecond) // subscribed before publishing
	published := 0
	for res := range pool.PublishMany(ctx, c.s.Relays, evt) {
		if res.Error == nil {
			published++
		}
	}
	if published == 0 {
		return "", errors.New("could not publish the dl_conn request to any relay")
	}
	for {
		select {
		case <-ctx.Done():
			return "", errors.New("no answer from the dl_conn host within 45s (is dl_conn running and this npub authorized there?)")
		case re, ok := <-replies:
			if !ok {
				return "", errors.New("relay subscriptions closed before the host answered")
			}
			if re.Event == nil || re.CreatedAt < evt.CreatedAt-5 {
				continue
			}
			if ok, _ := re.CheckSignature(); !ok {
				continue
			}
			plain, err := nip44.Decrypt(re.Content, ck)
			if err != nil {
				continue
			}
			var resp discoverResponse
			if json.Unmarshal([]byte(plain), &resp) != nil || resp.AuthToken == "" {
				continue
			}
			return resp.AuthToken, nil
		}
	}
}

// Check reports, step by step, whether this machine can reach the store:
// its npub (public), the dl_conn login and the store's /api/me. It never
// prints the secret.
func (c *Client) Check(ctx context.Context) string {
	var b strings.Builder
	sk, err := keys.ReadSecretFile(c.s.NsecFile)
	if err != nil {
		return "nsec: " + err.Error()
	}
	pub, _ := nostr.GetPublicKey(sk)
	fmt.Fprintf(&b, "npub deste publicador: %s\n", keys.Npub(pub))
	c.mu.Lock()
	err = c.login(ctx)
	c.mu.Unlock()
	if err != nil {
		fmt.Fprintf(&b, "dl_conn: FALHOU: %v\n", err)
		return b.String()
	}
	b.WriteString("dl_conn: ok (handshake Nostr + sessão)\n")
	out, err := c.Do(ctx, http.MethodGet, "/api/me", nil)
	if err != nil {
		fmt.Fprintf(&b, "loja (%s): FALHOU: %v\n", c.StoreURL("/api/me"), err)
		return b.String()
	}
	fmt.Fprintf(&b, "loja: ok %s\n", strings.TrimSpace(string(out)))
	return b.String()
}
