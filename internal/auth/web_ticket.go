// Web tickets authorize browser subresource loads that cannot attach a header.
//
// A browser module graph, an iframe document, an <Image> source and a
// WebSocket handshake cannot set `Authorization`. Those loads are still
// session-scoped: the app exchanges its bearer for a short-lived, audience-bound
// ticket and puts it in the URL (or a header where the loader supports one).
//
// The ticket names one session, one audience and one expiry:
//
//	keel_wvt_v1.<base64url(session-id || unix-expiry || audience)>.<base64url(hmac)>
//
// The edge resolves the session through the usual store lookup, so revocation
// and session expiry still apply. The audience keeps a ticket for an MCP App
// document from opening a plugin bridge or a file; it is not a general bearer.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	// WebTicketScheme prefixes every browser-subresource ticket.
	WebTicketScheme = "keel_wvt_"
	// WebTicketHeaderName is the header form for loaders that can set one.
	WebTicketHeaderName = "X-Keel-Ticket"
	// WebTicketQueryName is the query form for <Image>, iframes and WebSocket
	// handshakes, which cannot set a header.
	WebTicketQueryName = "ticket"
)

// ErrBadWebTicket means a ticket is absent, malformed, tampered with, expired
// or bound to another audience. Every case answers 401.
var ErrBadWebTicket = errors.New("auth: invalid web ticket")

// WebTicket signs the short-lived browser-subresource credential.
type WebTicket struct {
	key []byte
}

// NewWebTicket derives the ticket key from the deployment secret.
func NewWebTicket(secret []byte) (*WebTicket, error) {
	if len(secret) != 32 {
		return nil, fmt.Errorf("auth: web ticket key must be 32 bytes, got %d", len(secret))
	}
	return &WebTicket{key: deriveKey(secret, "keel-web-ticket-v1")}, nil
}

// Sign returns the ticket for one session, audience and expiry.
func (t *WebTicket) Sign(sessionID uuid.UUID, audience string, expires time.Time) string {
	payload := make([]byte, 24+len(audience))
	copy(payload[:16], sessionID[:])
	binary.BigEndian.PutUint64(payload[16:24], uint64(expires.Unix()))
	copy(payload[24:], audience)
	return WebTicketScheme + "v1." + base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(t.mac(payload))
}

// Verify authenticates a ticket value against the audience the request is for.
// The audience comparison is constant-time after the HMAC check.
func (t *WebTicket) Verify(value, audience string, now time.Time) (uuid.UUID, error) {
	if !strings.HasPrefix(value, WebTicketScheme) {
		return uuid.Nil, ErrBadWebTicket
	}
	parts := strings.Split(strings.TrimPrefix(value, WebTicketScheme), ".")
	if len(parts) != 3 || parts[0] != "v1" {
		return uuid.Nil, ErrBadWebTicket
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(payload) < 25 {
		return uuid.Nil, ErrBadWebTicket
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return uuid.Nil, ErrBadWebTicket
	}
	if subtle.ConstantTimeCompare(signature, t.mac(payload)) != 1 {
		return uuid.Nil, ErrBadWebTicket
	}
	sessionID, err := uuid.FromBytes(payload[:16])
	if err != nil || sessionID == uuid.Nil {
		return uuid.Nil, ErrBadWebTicket
	}
	expires := time.Unix(int64(binary.BigEndian.Uint64(payload[16:24])), 0)
	if !now.Before(expires) {
		return uuid.Nil, ErrBadWebTicket
	}
	if subtle.ConstantTimeCompare(payload[24:], []byte(audience)) != 1 {
		return uuid.Nil, ErrBadWebTicket
	}
	return sessionID, nil
}

func (t *WebTicket) mac(payload []byte) []byte {
	mac := hmac.New(sha256.New, t.key)
	mac.Write(payload)
	return mac.Sum(nil)
}
