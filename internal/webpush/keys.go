// Subscription key material for the Web Push sender.
//
// The parse rules are the same ones the subscribe path applies: strict
// base64url, a 65-byte uncompressed P-256 point that lies on the curve, and a
// 16-64 byte authentication secret (RFC 8291 §3.1/§3.2). notify owns the one
// implementation so subscribe and delivery cannot drift; this file is the thin
// wrapper the sender and its tests use.

package webpush

import (
	"crypto/ecdh"
	"errors"
	"fmt"
	"strings"

	"github.com/jixoai/keel/internal/notify"
)

// ErrKeys reports invalid subscription key material. The error never contains
// the base64 text.
var ErrKeys = errors.New("webpush: invalid subscription keys")

// SubscriptionKeys is one parsed subscription's capability material.
type SubscriptionKeys struct {
	// Public is the user agent's uncompressed P-256 point (the stored p256dh).
	Public *ecdh.PublicKey
	// Auth is the shared authentication secret (16-64 bytes).
	Auth []byte
}

// ParseKeys applies the subscription key rules. It exists beside
// notify.ParseSubscriptionKeys so a caller in this package never has to know
// the notify error sentinel; the rules themselves are not duplicated.
func ParseKeys(p256dh, auth string) (SubscriptionKeys, error) {
	parsed, err := notify.ParseSubscriptionKeys(p256dh, auth)
	if err != nil {
		if errors.Is(err, notify.ErrDeviceInvalid) {
			reason := strings.TrimPrefix(err.Error(), notify.ErrDeviceInvalid.Error()+": ")
			return SubscriptionKeys{}, fmt.Errorf("%w: %s", ErrKeys, reason)
		}
		return SubscriptionKeys{}, err
	}
	return SubscriptionKeys{Public: parsed.Public, Auth: parsed.Auth}, nil
}
