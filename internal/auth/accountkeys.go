// Account-level service credentials (change keel-account-api-keys).
//
// A service key is `keel_svc_<32 random bytes, base64url>`. It binds to one
// (tenant, account) pair and never to a Bot: authentication produces an
// account principal with no Bot identity and no Harness narrowing. Only
// SHA-256(plaintext) and a short display prefix are stored; the plaintext
// appears once in the issue response and is never logged, echoed or
// recoverable.
//
// The prefix is a deliberate credential shape: a `Bearer keel_svc_...` or
// `X-API-Key: keel_svc_...` is unambiguously an account key. A `keel_bot_`
// credential never enters this path.
package auth

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
)

const (
	// ServiceKeyScheme prefixes every account-level service credential.
	ServiceKeyScheme = "keel_svc_"
	// ServiceKeyBytes is the entropy of a service key (256 bits).
	ServiceKeyBytes = 32
	// ServiceKeyDisplayChars is how much of the random part a list may show.
	ServiceKeyDisplayChars = 8
	// ServiceKeyPrefixLength is the stored display prefix.
	ServiceKeyPrefixLength = len(ServiceKeyScheme) + ServiceKeyDisplayChars
)

// MintedServiceKey is a freshly generated account credential. Plaintext is
// returned to the issuer exactly once; nothing in this package retains it.
type MintedServiceKey struct {
	Plaintext string
	Prefix    string
	Hash      []byte
}

// MintServiceKey generates a new account credential. It fails only when the
// system random source fails; there is no weak fallback.
func MintServiceKey() (MintedServiceKey, error) {
	buf := make([]byte, ServiceKeyBytes)
	if _, err := rand.Read(buf); err != nil {
		return MintedServiceKey{}, fmt.Errorf("auth: generate service key: %w", err)
	}
	plaintext := ServiceKeyScheme + base64.RawURLEncoding.EncodeToString(buf)
	return MintedServiceKey{
		Plaintext: plaintext,
		Prefix:    plaintext[:ServiceKeyPrefixLength],
		Hash:      HashServiceKey(plaintext),
	}, nil
}

// HashServiceKey is the lookup identity of a plaintext service key.
func HashServiceKey(plaintext string) []byte {
	return HashToken(plaintext)
}

// LooksLikeServiceKey reports whether a credential is in this package's format.
// It is a pure string test: a truncated or foreign token must not be handed to
// a database lookup.
func LooksLikeServiceKey(credential string) bool {
	credential = strings.TrimSpace(credential)
	if !strings.HasPrefix(credential, ServiceKeyScheme) {
		return false
	}
	rest := credential[len(ServiceKeyScheme):]
	if len(rest) < ServiceKeyDisplayChars {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(rest)
	return err == nil && len(decoded) == ServiceKeyBytes
}
