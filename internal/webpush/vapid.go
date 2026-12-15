// RFC 8292 VAPID: the ES256 JWT an application server attaches to a push
// request so the push service can identify it, plus the key material and
// subject the deployment configures once at boot.
//
// The JWT is `{"typ":"JWT","alg":"ES256"}` over
// `{"aud":<endpoint origin>,"exp":<now+ttl>,"sub":<subject>}`. The signature is
// the raw 64-byte R||S form (JWS ES256), not the ASN.1 DER form crypto/ecdsa
// produces, so the signer converts. Tokens are cached per origin until shortly
// before expiry, in a bounded map (design §3.1).
//
// The private key is held in memory only; no accessor returns its bytes as
// text, and every error names the variable, never the value.

package webpush

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"
)

// VAPID header field parameter names and JWT constants (RFC 8292 §3).
const (
	vapidScheme  = "vapid"
	vapidSignAlg = "ES256"
	// maxVAPIDOrigins bounds the per-origin token cache. A deployment pushes to
	// a handful of push services; the cap only exists so a hostile subscription
	// list cannot grow the map without bound.
	maxVAPIDOrigins = 32
	// vapidExpiry is the JWT lifetime: RFC 8292 allows at most 24h and design
	// §3.1 caps it at one hour, which keeps a revoked key's blast radius small.
	vapidExpiry = time.Hour
	// vapidRefreshMargin is how long before expiry a cached token is replaced.
	vapidRefreshMargin = 5 * time.Minute
)

// Config errors. They name the variable that is missing or malformed and never
// include its value.
var (
	// ErrVAPIDConfig reports a partial or malformed VAPID variable set.
	ErrVAPIDConfig = errors.New("webpush: invalid VAPID configuration")
	// ErrVAPIDUnconfigured reports that no VAPID variable is set: the channel is
	// unconfigured (503 push_unconfigured), not unimplemented.
	ErrVAPIDUnconfigured = errors.New("webpush: VAPID is not configured")
	// ErrVAPIDMismatch reports a public key that is not the private key's point.
	ErrVAPIDMismatch = errors.New("webpush: the VAPID public key does not match the private key")
)

// VAPID is one validated application-server identity. The private key never
// leaves this value: callers can read the public key and subject only.
type VAPID struct {
	publicKey  *ecdsa.PublicKey
	privateKey *ecdsa.PrivateKey
	subject    string
	// encodedPublic is the base64url uncompressed point, the `k=` parameter.
	encodedPublic string
	now           func() time.Time

	mu     sync.Mutex
	tokens map[string]cachedToken
}

type cachedToken struct {
	jwt       string
	expiresAt time.Time
}

// VAPIDOptions is the environment-resolved configuration (design §3.1).
// PublicKey and PrivateKey are the base64url strings as read from the
// environment; Subject is the mailto:/https: value.
type VAPIDOptions struct {
	PublicKey  string
	PrivateKey string
	Subject    string
	// Now is the clock seam; nil uses time.Now().UTC().
	Now func() time.Time
}

// Configured reports whether any of the three VAPID variables is present. It is
// the boot decision: all three or none.
func (o VAPIDOptions) Configured() bool {
	return o.PublicKey != "" || o.PrivateKey != "" || o.Subject != ""
}

// NewVAPID validates the configured triple and returns the signer. It fails
// with ErrVAPIDUnconfigured when all three are empty, and with
// ErrVAPIDConfig naming the offending variable when the set is partial, the
// encodings are malformed, or the public key is not the private key's point
// (a mismatch fails the boot rather than failing every delivery with 401/403).
func NewVAPID(opts VAPIDOptions) (*VAPID, error) {
	if !opts.Configured() {
		return nil, ErrVAPIDUnconfigured
	}
	var missing []string
	if opts.PublicKey == "" {
		missing = append(missing, "KEEL_WEBPUSH_VAPID_PUBLIC_KEY")
	}
	if opts.PrivateKey == "" {
		missing = append(missing, "KEEL_WEBPUSH_VAPID_PRIVATE_KEY")
	}
	if opts.Subject == "" {
		missing = append(missing, "KEEL_WEBPUSH_VAPID_SUBJECT")
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%w: %s must be set with the other VAPID variables",
			ErrVAPIDConfig, strings.Join(missing, ", "))
	}
	subject, err := normalizeVAPIDSubject(opts.Subject)
	if err != nil {
		return nil, err
	}
	privateKey, err := parseVAPIDPrivateKey(opts.PrivateKey)
	if err != nil {
		return nil, err
	}
	publicKey, err := parseVAPIDPublicKey(opts.PublicKey)
	if err != nil {
		return nil, err
	}
	if !publicKey.Equal(&privateKey.PublicKey) {
		return nil, ErrVAPIDMismatch
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &VAPID{
		publicKey:     publicKey,
		privateKey:    privateKey,
		subject:       subject,
		encodedPublic: opts.PublicKey,
		now:           now,
		tokens:        make(map[string]cachedToken),
	}, nil
}

// PublicKey returns the base64url uncompressed P-256 point, the value a client
// passes to `pushManager.subscribe({applicationServerKey})`. It is public
// information, not a secret.
func (v *VAPID) PublicKey() string {
	if v == nil {
		return ""
	}
	return v.encodedPublic
}

// Subject returns the configured subject (mailto: or https:).
func (v *VAPID) Subject() string {
	if v == nil {
		return ""
	}
	return v.subject
}

// Authorization returns the `Authorization` header value for one endpoint
// origin: `vapid t=<jwt>, k=<public key>`. The token is cached per origin until
// shortly before expiry. The origin must already have passed the endpoint
// policy; a malformed origin is refused rather than signed.
func (v *VAPID) Authorization(origin string) (string, error) {
	if v == nil {
		return "", ErrVAPIDUnconfigured
	}
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return "", fmt.Errorf("%w: an endpoint origin is required", ErrVAPIDConfig)
	}
	jwt, err := v.token(origin, false)
	if err != nil {
		return "", err
	}
	return vapidScheme + " t=" + jwt + ", k=" + v.encodedPublic, nil
}

// Sign returns the ES256 JWT for one origin. It exists for tests and for the
// public-key route's seam; production callers use Authorization.
func (v *VAPID) Sign(origin string) (string, error) {
	if v == nil {
		return "", ErrVAPIDUnconfigured
	}
	return v.token(origin, true)
}

// token returns a cached or freshly signed JWT for the origin. force skips the
// cache, which a test uses to observe the signature deterministically.
func (v *VAPID) token(origin string, force bool) (string, error) {
	// A deployment whose key material never validated must fail closed here rather
	// than panic a request goroutine: the pusher classifies the failure as
	// vapid_sign_failed and keeps the devices.
	if v.privateKey == nil {
		return "", fmt.Errorf("%w: the VAPID private key is not available", ErrVAPIDConfig)
	}
	now := v.now()
	if !force {
		v.mu.Lock()
		if cached, ok := v.tokens[origin]; ok {
			if now.Add(vapidRefreshMargin).Before(cached.expiresAt) {
				v.mu.Unlock()
				return cached.jwt, nil
			}
		}
		v.mu.Unlock()
	}
	expiresAt := now.Add(vapidExpiry)
	jwt, err := v.sign(origin, expiresAt)
	if err != nil {
		return "", err
	}
	v.mu.Lock()
	if v.tokens == nil {
		v.tokens = make(map[string]cachedToken)
	}
	// Bounded cache: drop the entries whose tokens have expired when the map is
	// full instead of growing without limit (design §3.1's "bounded map").
	if len(v.tokens) >= maxVAPIDOrigins {
		for candidate, cached := range v.tokens {
			if now.After(cached.expiresAt.Add(-vapidRefreshMargin)) {
				delete(v.tokens, candidate)
			}
		}
		if len(v.tokens) >= maxVAPIDOrigins {
			for candidate := range v.tokens {
				delete(v.tokens, candidate)
				break
			}
		}
	}
	v.tokens[origin] = cachedToken{jwt: jwt, expiresAt: expiresAt}
	v.mu.Unlock()
	return jwt, nil
}

// sign builds and signs the JWT for one origin at one expiry instant.
func (v *VAPID) sign(origin string, expiresAt time.Time) (string, error) {
	header := base64URLJSON(map[string]any{"typ": "JWT", "alg": vapidSignAlg})
	claims := base64URLJSON(map[string]any{
		"aud": origin,
		"exp": expiresAt.Unix(),
		"sub": v.subject,
	})
	signingInput := header + "." + claims
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, v.privateKey, digest[:])
	if err != nil {
		return "", fmt.Errorf("webpush: sign the VAPID token: %w", err)
	}
	// JWS ES256 carries R and S as fixed-width 32-byte integers (RFC 7518 §3.4),
	// not the ASN.1 DER structure SignASN1 produces.
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return signingInput + "." + base64URLBytes(signature), nil
}

// VerifyVAPIDToken checks a token against a public key. It is exported for the
// unit test's self-confirmation (sign -> verify) and never runs in production:
// push services verify, not this server.
func VerifyVAPIDToken(jwt string, publicKey *ecdsa.PublicKey) (map[string]any, error) {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("%w: a JWT has three segments", ErrVAPIDConfig)
	}
	header, err := base64URLToMap(parts[0])
	if err != nil {
		return nil, err
	}
	if header["alg"] != vapidSignAlg {
		return nil, fmt.Errorf("%w: alg is not %s", ErrVAPIDConfig, vapidSignAlg)
	}
	claims, err := base64URLToMap(parts[1])
	if err != nil {
		return nil, err
	}
	signature, err := base64RawURLDecode(parts[2])
	if err != nil {
		return nil, fmt.Errorf("%w: the signature is not base64url", ErrVAPIDConfig)
	}
	if len(signature) != 64 {
		return nil, fmt.Errorf("%w: the ES256 signature must be 64 bytes, got %d", ErrVAPIDConfig, len(signature))
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r := new(big.Int).SetBytes(signature[:32])
	s := new(big.Int).SetBytes(signature[32:])
	if !ecdsa.Verify(publicKey, digest[:], r, s) {
		return nil, fmt.Errorf("%w: the signature does not verify", ErrVAPIDConfig)
	}
	return claims, nil
}

// vapidPrivateScalarLength is the raw P-256 private scalar length (32 bytes).
const vapidPrivateScalarLength = 32

// parseVAPIDPrivateKey decodes a base64url 32-byte P-256 scalar.
func parseVAPIDPrivateKey(encoded string) (*ecdsa.PrivateKey, error) {
	raw, err := base64RawURLDecode(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: KEEL_WEBPUSH_VAPID_PRIVATE_KEY is not base64url", ErrVAPIDConfig)
	}
	if len(raw) != vapidPrivateScalarLength {
		return nil, fmt.Errorf("%w: KEEL_WEBPUSH_VAPID_PRIVATE_KEY must be a %d-byte scalar, got %d bytes",
			ErrVAPIDConfig, vapidPrivateScalarLength, len(raw))
	}
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		// The parser rejects zero and out-of-range scalars; its message names no
		// value, and this wrapper adds the variable name.
		return nil, fmt.Errorf("%w: KEEL_WEBPUSH_VAPID_PRIVATE_KEY is not a valid P-256 scalar",
			ErrVAPIDConfig)
	}
	return key, nil
}

// parseVAPIDPublicKey decodes a base64url 65-byte uncompressed P-256 point.
func parseVAPIDPublicKey(encoded string) (*ecdsa.PublicKey, error) {
	raw, err := base64RawURLDecode(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: KEEL_WEBPUSH_VAPID_PUBLIC_KEY is not base64url", ErrVAPIDConfig)
	}
	if len(raw) != 65 || raw[0] != 0x04 {
		return nil, fmt.Errorf("%w: KEEL_WEBPUSH_VAPID_PUBLIC_KEY must be a 65-byte uncompressed P-256 point",
			ErrVAPIDConfig)
	}
	key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
	if err != nil {
		return nil, fmt.Errorf("%w: KEEL_WEBPUSH_VAPID_PUBLIC_KEY is not a point on P-256", ErrVAPIDConfig)
	}
	return key, nil
}

// normalizeVAPIDSubject enforces RFC 8292's mailto: or https: subject.
func normalizeVAPIDSubject(raw string) (string, error) {
	subject := strings.TrimSpace(raw)
	if subject == "" {
		return "", fmt.Errorf("%w: KEEL_WEBPUSH_VAPID_SUBJECT is required", ErrVAPIDConfig)
	}
	lower := strings.ToLower(subject)
	switch {
	case strings.HasPrefix(lower, "mailto:"):
		if len(subject) <= len("mailto:") {
			return "", fmt.Errorf("%w: KEEL_WEBPUSH_VAPID_SUBJECT has an empty mailto address", ErrVAPIDConfig)
		}
		return subject, nil
	case strings.HasPrefix(lower, "https://"):
		if len(subject) <= len("https://") {
			return "", fmt.Errorf("%w: KEEL_WEBPUSH_VAPID_SUBJECT has an empty https URL", ErrVAPIDConfig)
		}
		return subject, nil
	default:
		return "", fmt.Errorf("%w: KEEL_WEBPUSH_VAPID_SUBJECT must start with mailto: or https://", ErrVAPIDConfig)
	}
}
