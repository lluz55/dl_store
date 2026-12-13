// Package nip98 signs and verifies NIP-98 HTTP auth events.
//
// The event travels in the X-Nostr-Auth header, not Authorization: the
// dl_conn proxy in front of the store strips Authorization (it may carry a
// dl_conn session). Value: "Nostr " + base64(event JSON).
package nip98

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	nostr "github.com/nbd-wtf/go-nostr"
)

// Header carries the signed event.
const Header = "X-Nostr-Auth"

// Kind is the NIP-98 event kind.
const Kind = 27235

// MaxSkew bounds |now - created_at|.
const MaxSkew = 60 * time.Second

// Sign builds the header value for method+url, with the sha256 of the body
// when there is one (bodyHash = "" for none).
func Sign(sk, method, url, bodyHash string) (string, error) {
	pub, err := nostr.GetPublicKey(sk)
	if err != nil {
		return "", errors.New("deriving public key failed")
	}
	// The nonce makes two identical requests in the same second distinct
	// events, so the replay check does not reject the second one.
	var nonce [8]byte
	_, _ = rand.Read(nonce[:])
	tags := nostr.Tags{{"u", url}, {"method", strings.ToUpper(method)}, {"nonce", hex.EncodeToString(nonce[:])}}
	if bodyHash != "" {
		tags = append(tags, nostr.Tag{"payload", bodyHash})
	}
	evt := nostr.Event{PubKey: pub, Kind: Kind, Tags: tags, CreatedAt: nostr.Now()}
	if err := evt.Sign(sk); err != nil {
		return "", errors.New("signing failed")
	}
	b, _ := json.Marshal(evt)
	return "Nostr " + base64.StdEncoding.EncodeToString(b), nil
}

// HashBody returns the hex sha256 of b.
func HashBody(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// Claims is what a verified header proves.
type Claims struct {
	PubKey  string
	Payload string // hex sha256 the signer committed to, "" if none
}

// Verifier checks headers and rejects replays within the skew window.
type Verifier struct {
	now  func() time.Time
	mu   sync.Mutex
	seen map[string]time.Time
}

// NewVerifier returns a Verifier using the wall clock.
func NewVerifier() *Verifier {
	return &Verifier{now: time.Now, seen: map[string]time.Time{}}
}

// Errors are deliberately generic in the response; the detail is for logs.
var (
	ErrMissing = errors.New("missing " + Header)
	ErrInvalid = errors.New("invalid nostr auth")
)

// Verify checks the header for method and the absolute url the client was
// expected to sign.
func (v *Verifier) Verify(header, method, url string) (Claims, error) {
	if header == "" {
		return Claims{}, ErrMissing
	}
	raw, ok := strings.CutPrefix(header, "Nostr ")
	if !ok {
		return Claims{}, errors.Join(ErrInvalid, errors.New("scheme is not Nostr"))
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(b) > 8192 {
		return Claims{}, errors.Join(ErrInvalid, errors.New("bad base64"))
	}
	var evt nostr.Event
	if err := json.Unmarshal(b, &evt); err != nil {
		return Claims{}, errors.Join(ErrInvalid, errors.New("bad event json"))
	}
	if evt.Kind != Kind {
		return Claims{}, errors.Join(ErrInvalid, errors.New("wrong kind"))
	}
	if ok, _ := evt.CheckSignature(); !ok {
		return Claims{}, errors.Join(ErrInvalid, errors.New("bad signature"))
	}
	now := v.now()
	created := evt.CreatedAt.Time()
	if created.Before(now.Add(-MaxSkew)) || created.After(now.Add(MaxSkew)) {
		return Claims{}, errors.Join(ErrInvalid, errors.New("created_at outside window"))
	}
	if tagValue(evt, "u") != url {
		return Claims{}, errors.Join(ErrInvalid, errors.New("u tag does not match "+url))
	}
	if !strings.EqualFold(tagValue(evt, "method"), method) {
		return Claims{}, errors.Join(ErrInvalid, errors.New("method tag mismatch"))
	}
	if !v.remember(evt.ID, now) {
		return Claims{}, errors.Join(ErrInvalid, errors.New("replayed event"))
	}
	return Claims{PubKey: evt.PubKey, Payload: strings.ToLower(tagValue(evt, "payload"))}, nil
}

func tagValue(evt nostr.Event, name string) string {
	if t := evt.Tags.Find(name); len(t) >= 2 {
		return t[1]
	}
	return ""
}

func (v *Verifier) remember(id string, now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for k, t := range v.seen {
		if now.Sub(t) > 2*MaxSkew+time.Minute {
			delete(v.seen, k)
		}
	}
	if _, dup := v.seen[id]; dup {
		return false
	}
	v.seen[id] = now
	return true
}
