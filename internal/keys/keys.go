// Package keys decodes Nostr keys (npub/nsec/hex) and reads secrets from
// files without ever putting the secret in an error message.
package keys

import (
	"bytes"
	"errors"
	"os"
	"strings"

	nostr "github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

// PubHex accepts an npub or a 64-char hex public key.
func PubHex(v string) (string, error) {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "npub") {
		prefix, data, err := nip19.Decode(v)
		if err != nil || prefix != "npub" {
			return "", errors.New("invalid npub")
		}
		s, _ := data.(string)
		return s, nil
	}
	if nostr.IsValid32ByteHex(v) {
		return strings.ToLower(v), nil
	}
	return "", errors.New("invalid public key (want npub1… or 64 hex chars)")
}

// Npub encodes a hex public key as npub.
func Npub(pubHex string) string {
	s, err := nip19.EncodePublicKey(pubHex)
	if err != nil {
		return pubHex
	}
	return s
}

// SecretHex accepts an nsec or a 64-char hex private key.
func SecretHex(v string) (string, error) {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "nsec") {
		prefix, data, err := nip19.Decode(v)
		if err != nil || prefix != "nsec" {
			return "", errors.New("invalid nsec")
		}
		s, _ := data.(string)
		return s, nil
	}
	if nostr.IsValid32ByteHex(v) {
		return strings.ToLower(v), nil
	}
	return "", errors.New("invalid nsec")
}

// ErrSecretFile is all a caller learns about an unreadable secret: the
// underlying error could echo part of the file.
var ErrSecretFile = errors.New("nsec file not readable or empty")

// ReadSecretFile reads an nsec (sops-nix secret) and returns the hex key.
func ReadSecretFile(path string) (string, error) {
	if path == "" {
		return "", ErrSecretFile
	}
	b, err := os.ReadFile(path)
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return "", ErrSecretFile
	}
	defer func() {
		for i := range b {
			b[i] = 0
		}
	}()
	sk, err := SecretHex(string(b))
	if err != nil {
		return "", errors.New("the secret file does not hold a valid nsec")
	}
	return sk, nil
}
