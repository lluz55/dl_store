// Package push tells devices about a new release over Nostr: one NIP-44
// encrypted DM (kind 4, the same envelope dl_conn uses) per recipient,
// signed with the store's own key. The app listens while it is open; in the
// background it relies on its periodic check, so a lost DM costs only delay.
package push

import (
	"context"
	"encoding/json"
	"log"
	"time"

	nostr "github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip44"
)

// Message is the decrypted DM content.
type Message struct {
	Type        string `json:"type"` // "release"
	Package     string `json:"package"`
	Name        string `json:"name"`
	VersionCode int64  `json:"version_code"`
	VersionName string `json:"version_name"`
	Channel     string `json:"channel"`
}

// Notifier sends release notices.
type Notifier interface {
	Notify(recipients []string, msg Message) // hex pubkeys; non-blocking
	PubKey() string                          // "" when disabled
}

// Nop is used when the store has no key.
type Nop struct{}

func (Nop) Notify([]string, Message) {}
func (Nop) PubKey() string           { return "" }

// Nostr publishes DMs to relays.
type Nostr struct {
	sk, pub string
	relays  []string
}

// New returns a Nostr notifier for the hex secret key sk.
func New(sk string, relays []string) (*Nostr, error) {
	pub, err := nostr.GetPublicKey(sk)
	if err != nil {
		return nil, err
	}
	return &Nostr{sk: sk, pub: pub, relays: relays}, nil
}

// PubKey is the store's public key (the app trusts DMs only from it).
func (n *Nostr) PubKey() string { return n.pub }

// Notify sends in the background and logs the outcome.
func (n *Nostr) Notify(recipients []string, msg Message) {
	if len(recipients) == 0 || len(n.relays) == 0 {
		return
	}
	body, _ := json.Marshal(msg)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		pool := nostr.NewSimplePool(ctx)
		sent := 0
		for _, to := range recipients {
			ck, err := nip44.GenerateConversationKey(to, n.sk)
			if err != nil {
				continue
			}
			content, err := nip44.Encrypt(string(body), ck)
			if err != nil {
				continue
			}
			evt := nostr.Event{
				PubKey: n.pub, Kind: 4, Content: content,
				Tags: nostr.Tags{{"p", to}}, CreatedAt: nostr.Now(),
			}
			if err := evt.Sign(n.sk); err != nil {
				continue
			}
			ok := false
			for res := range pool.PublishMany(ctx, n.relays, evt) { // drain fully
				ok = ok || res.Error == nil
			}
			if ok {
				sent++
			}
		}
		log.Printf("push: %s %d → %d/%d recipients reached a relay", msg.Package, msg.VersionCode, sent, len(recipients))
	}()
}
