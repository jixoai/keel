package webpush

import (
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/jixoai/keel/internal/notify"
)

// base64URLBytes encodes without padding, the form both RFC 8291 and RFC 8292
// use on the wire.
func base64URLBytes(raw []byte) string {
	return base64.RawURLEncoding.EncodeToString(raw)
}

// base64URLJSON encodes a value as base64url JSON (a JWT segment).
func base64URLJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		// The callers only pass string/number maps built in this file; a
		// marshal failure would be a programmer error, and returning "" makes
		// the JWT unverifiable rather than panicking a request goroutine.
		return ""
	}
	return base64URLBytes(raw)
}

// base64URLToMap decodes a JWT segment into a generic map.
func base64URLToMap(segment string) (map[string]any, error) {
	raw, err := base64RawURLDecode(segment)
	if err != nil {
		return nil, fmt.Errorf("%w: a JWT segment is not base64url", ErrVAPIDConfig)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%w: a JWT segment is not a JSON object", ErrVAPIDConfig)
	}
	return out, nil
}

// base64RawURLDecode accepts the strict base64url alphabet only. The shared
// decoder lives in notify (one implementation for subscriptions and VAPID), and
// its error carries no value.
func base64RawURLDecode(raw string) ([]byte, error) {
	return notify.DecodeStrictBase64URL(raw)
}
