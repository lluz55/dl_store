// Command dartvectors writes test vectors from go-nostr (the reference the
// backend uses) for the Flutter app's own Nostr code:
//
//	go run ./tools/dartvectors > app/test/fixtures/nostr_vectors.json
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	nostr "github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
	"github.com/nbd-wtf/go-nostr/nip44"
)

func det(seed string) string { s := sha256.Sum256([]byte(seed)); return hex.EncodeToString(s[:]) }

func main() {
	type key struct{ SK, Pub, Nsec, Npub string }
	type n44 struct{ SK1, Pub2, ConversationKey, Nonce, Plaintext, Payload string }
	type evt struct {
		SK, Pub    string
		CreatedAt  int64
		Kind       int
		Tags       [][]string
		Content    string
		ID, Sig    string
		Serialized string
	}
	out := struct {
		Keys   []key
		Nip44  []n44
		Events []evt
	}{}
	for i := 0; i < 4; i++ {
		sk := det(fmt.Sprint("key", i))
		pub, _ := nostr.GetPublicKey(sk)
		nsec, _ := nip19.EncodePrivateKey(sk)
		npub, _ := nip19.EncodePublicKey(pub)
		out.Keys = append(out.Keys, key{sk, pub, nsec, npub})
	}
	plains := []string{"a", `{"action":"discover_services"}`, strings.Repeat("é", 40), strings.Repeat("x", 1000)}
	for i, p := range plains {
		sk1 := out.Keys[i%4].SK
		pub2 := out.Keys[(i+1)%4].Pub
		ck, _ := nip44.GenerateConversationKey(pub2, sk1)
		nonce, _ := hex.DecodeString(det(fmt.Sprint("nonce", i)))
		payload, err := nip44.Encrypt(p, ck, nip44.WithCustomNonce(nonce))
		if err != nil {
			panic(err)
		}
		out.Nip44 = append(out.Nip44, n44{sk1, pub2, hex.EncodeToString(ck[:]), hex.EncodeToString(nonce), p, payload})
	}
	e := nostr.Event{Kind: 27235, CreatedAt: 1765500000, Content: "",
		Tags: nostr.Tags{{"u", "https://dl-conn.tailb4704.ts.net/store/api/catalog"}, {"method", "GET"}, {"nonce", "00ff"}}}
	e2 := nostr.Event{Kind: 4, CreatedAt: 1765500001, Content: "olá \"mundo\"\n\t\\ <tag> \u0001",
		Tags: nostr.Tags{{"p", out.Keys[1].Pub}}}
	for _, ev := range []nostr.Event{e, e2} {
		ev.Sign(out.Keys[0].SK)
		tags := [][]string{}
		for _, t := range ev.Tags {
			tags = append(tags, t)
		}
		out.Events = append(out.Events, evt{out.Keys[0].SK, ev.PubKey, int64(ev.CreatedAt), ev.Kind, tags, ev.Content, ev.ID, ev.Sig, string(ev.Serialize())})
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}
