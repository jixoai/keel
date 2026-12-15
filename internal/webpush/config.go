// The VAPID configuration boundary (design §3.1): resolved once at boot from
// the environment, all three variables or none.
//
//   - none          -> the channel is unconfigured. The service boots, the rest
//     of the notification surface works, GET /v1/notifications/vapid answers 503
//     `push_unconfigured`, and a due webpush attempt records that same gap;
//   - all three     -> the identity is validated here (base64url shapes, the
//     public key must be the private scalar's point) and passed to the Pusher;
//   - partial or malformed -> a typed error naming the variable (never its
//     value), which fails startup instead of failing every delivery with 401.
//
// The private key has no accessor: it is resolved into the pushed *VAPID and is
// never written to the store, a log line, a stored document or an HTTP response.

package webpush

import (
	"fmt"
	"strconv"
	"strings"
)

// Environment variable names (design §3.1).
const (
	EnvVAPIDPublicKey  = "KEEL_WEBPUSH_VAPID_PUBLIC_KEY"
	EnvVAPIDPrivateKey = "KEEL_WEBPUSH_VAPID_PRIVATE_KEY"
	EnvVAPIDSubject    = "KEEL_WEBPUSH_VAPID_SUBJECT"
	EnvTTL             = "KEEL_WEBPUSH_TTL"
	EnvUrgency         = "KEEL_WEBPUSH_URGENCY"
)

// Config is the boot-resolved Web Push configuration.
type Config struct {
	// Configured reports whether the VAPID triple was present. False means the
	// channel is unconfigured (not unimplemented).
	Configured bool
	// VAPID is the validated identity; nil when unconfigured.
	VAPID *VAPID
	// TTL is the push-service TTL in seconds (default 43200).
	TTL int
	// Urgency is the RFC 8030 urgency (default normal).
	Urgency string
}

// EnvFunc reads one environment variable. os.Getenv is the production value; a
// test passes a map lookup so no process state is involved.
type EnvFunc func(key string) string

// ConfigFromEnv resolves the VAPID triple and the optional TTL/urgency.
// Unconfigured is (Config{Configured: false}, nil): a deployment without keys
// still boots. A partial or malformed set is an error; the message names the
// variable and not the value.
func ConfigFromEnv(getenv EnvFunc) (Config, error) {
	publicKey := strings.TrimSpace(getenv(EnvVAPIDPublicKey))
	privateKey := strings.TrimSpace(getenv(EnvVAPIDPrivateKey))
	subject := strings.TrimSpace(getenv(EnvVAPIDSubject))
	triple := VAPIDOptions{PublicKey: publicKey, PrivateKey: privateKey, Subject: subject}
	if !triple.Configured() {
		// None configured: the optional knobs still have to parse, because a
		// deployment that sets them expects them to apply.
		ttl, urgency, err := optionalKnobs(getenv)
		if err != nil {
			return Config{}, err
		}
		return Config{Configured: false, TTL: ttl, Urgency: urgency}, nil
	}
	vapid, err := NewVAPID(triple)
	if err != nil {
		return Config{}, err
	}
	ttl, urgency, err := optionalKnobs(getenv)
	if err != nil {
		return Config{}, err
	}
	return Config{Configured: true, VAPID: vapid, TTL: ttl, Urgency: urgency}, nil
}

// optionalKnobs parses KEEL_WEBPUSH_TTL and KEEL_WEBPUSH_URGENCY.
func optionalKnobs(getenv EnvFunc) (int, string, error) {
	ttl := defaultTTL
	if raw := strings.TrimSpace(getenv(EnvTTL)); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			return 0, "", fmt.Errorf("%w: %s must be a positive number of seconds", ErrVAPIDConfig, EnvTTL)
		}
		ttl = parsed
	}
	urgency := urgencyDefault
	if raw := strings.TrimSpace(getenv(EnvUrgency)); raw != "" {
		if !validUrgencies[raw] {
			return 0, "", fmt.Errorf("%w: %s must be one of very-low|low|normal|high", ErrVAPIDConfig, EnvUrgency)
		}
		urgency = raw
	}
	return ttl, urgency, nil
}

// PublicKeySource is the read-only projection a client needs: the public key and
// the subject. *VAPID satisfies it.
type PublicKeySource interface {
	PublicKey() string
	Subject() string
}
