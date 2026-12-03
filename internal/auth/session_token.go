// Session tokens and the plugin-asset cookie.
//
// API authentication is a Bearer token, not an ambient cookie: `keel_sess_`
// followed by the signed session id. The session row still exists for
// revocation and expiry, but no CSRF double-submit is needed because a
// cross-site page cannot set an Authorization header.
//
// The `keel_plugin_session` cookie remains only for `/plugins/<id>/` static assets:
// a WebView import cannot attach a header to its module graph. It is not an
// API credential and every `/v1` request must use the bearer token.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const (
	// SessionTokenScheme prefixes every human session bearer token.
	SessionTokenScheme = "keel_sess_"
	// SessionCookieName is retained only for plugin WebView asset hosting.
	PluginSessionCookieName = "keel_plugin_session"
	// LegacySessionCookieName is the pre-header-auth cookie; it is expired on
	// login/logout and never accepted.
	LegacySessionCookieName = "keel_session"
)

// ErrBadSessionToken means a session bearer is absent, malformed, tampered with
// or from an older format. Every case answers 401.
var ErrBadSessionToken = errors.New("auth: invalid session token")

// ErrBadCookie means a plugin-asset session cookie is absent, malformed,
// tampered with or from an older format.
var ErrBadCookie = errors.New("auth: invalid session cookie")

// SessionToken signs and verifies the human-session bearer.
type SessionToken struct {
	key []byte
}

// NewSessionToken derives the token key from the deployment secret.
func NewSessionToken(secret []byte) (*SessionToken, error) {
	if len(secret) != 32 {
		return nil, fmt.Errorf("auth: session token key must be 32 bytes, got %d", len(secret))
	}
	return &SessionToken{key: deriveKey(secret, "keel-session-token-v1")}, nil
}

// Sign returns "keel_sess_v1.<base64url(session uuid)>.<base64url(hmac)>".
func (t *SessionToken) Sign(sessionID uuid.UUID) string {
	payload := sessionID[:]
	return SessionTokenScheme + "v1." + base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(t.mac(payload))
}

// Verify parses and authenticates a bearer value. It never returns a partial
// result: any error means "not a live session".
func (t *SessionToken) Verify(value string) (uuid.UUID, error) {
	if !strings.HasPrefix(value, SessionTokenScheme) {
		return uuid.Nil, ErrBadSessionToken
	}
	parts := strings.Split(strings.TrimPrefix(value, SessionTokenScheme), ".")
	if len(parts) != 3 || parts[0] != "v1" {
		return uuid.Nil, ErrBadSessionToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(payload) != 16 {
		return uuid.Nil, ErrBadSessionToken
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return uuid.Nil, ErrBadSessionToken
	}
	if subtle.ConstantTimeCompare(signature, t.mac(payload)) != 1 {
		return uuid.Nil, ErrBadSessionToken
	}
	sessionID, err := uuid.FromBytes(payload)
	if err != nil || sessionID == uuid.Nil {
		return uuid.Nil, ErrBadSessionToken
	}
	return sessionID, nil
}

func (t *SessionToken) mac(payload []byte) []byte {
	mac := hmac.New(sha256.New, t.key)
	mac.Write(payload)
	return mac.Sum(nil)
}

// LooksLikeSessionToken reports whether value claims to be a human session
// bearer. The edge uses it to hand the value to the session path instead of the
// machine-key path.
func LooksLikeSessionToken(value string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), SessionTokenScheme)
}

// SessionCookie signs the opaque value used only by plugin WebView asset
// requests. It carries the session id with an HMAC, exactly as before.
type SessionCookie struct {
	key []byte
}

// NewSessionCookie derives the plugin-asset cookie key from the deployment
// secret. The secret must already be a 32-byte key.
func NewSessionCookie(secret []byte) (*SessionCookie, error) {
	if len(secret) != 32 {
		return nil, fmt.Errorf("auth: cookie key must be 32 bytes, got %d", len(secret))
	}
	return &SessionCookie{key: deriveKey(secret, "keel-plugin-asset-cookie-v1")}, nil
}

// Sign returns "v1.<base64url(session uuid)>.<base64url(hmac)>".
func (c *SessionCookie) Sign(sessionID uuid.UUID) string {
	payload := sessionID[:]
	return "v1." + base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(c.mac(payload))
}

// Verify parses and authenticates a cookie value.
func (c *SessionCookie) Verify(value string) (uuid.UUID, error) {
	parts := strings.Split(value, ".")
	if len(parts) != 3 || parts[0] != "v1" {
		return uuid.Nil, ErrBadCookie
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(payload) != 16 {
		return uuid.Nil, ErrBadCookie
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return uuid.Nil, ErrBadCookie
	}
	if subtle.ConstantTimeCompare(signature, c.mac(payload)) != 1 {
		return uuid.Nil, ErrBadCookie
	}
	sessionID, err := uuid.FromBytes(payload)
	if err != nil || sessionID == uuid.Nil {
		return uuid.Nil, ErrBadCookie
	}
	return sessionID, nil
}

func (c *SessionCookie) mac(payload []byte) []byte {
	mac := hmac.New(sha256.New, c.key)
	mac.Write(payload)
	return mac.Sum(nil)
}

// deriveKey is HMAC-SHA256(secret, label): 32 bytes of independent key material
// per purpose.
func deriveKey(secret []byte, label string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(label))
	return mac.Sum(nil)
}
