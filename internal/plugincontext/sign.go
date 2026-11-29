package plugincontext

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"io"
	"time"
)

// DefaultTTL is the one-tool-call lifetime of an envelope when a deployment
// does not configure one.
const DefaultTTL = 30 * time.Second

// DefaultMaxTTL is the verifier/signer ceiling. A longer configured TTL is
// clamped, and a received envelope longer than the verifier's ceiling is
// refused: replay protection degrades linearly with token lifetime.
const DefaultMaxTTL = 5 * time.Minute

// defaultClockSkew tolerates a small issuedAt future drift between host and
// verifier clocks. Expiry is checked without skew.
const defaultClockSkew = 5 * time.Second

// SignerOptions wires the host signer.
type SignerOptions struct {
	// Secret is the deployment secret (KEEL_SECRET_KEY). At least
	// MinSecretBytes are required; the HMAC key is derived with HKDF.
	Secret []byte
	// Registry is the closed host permission catalog. Required: an envelope
	// carries only keys from it.
	Registry *KeyRegistry
	// TTL is the envelope lifetime. <= 0 uses DefaultTTL. Values above MaxTTL
	// are clamped.
	TTL time.Duration
	// MaxTTL caps TTL. <= 0 uses DefaultMaxTTL.
	MaxTTL time.Duration
	// Replay is the bounded nonce registry. Nil creates one.
	Replay *ReplayRegistry
	// Now is the clock (tests). Nil uses time.Now().UTC().
	Now func() time.Time
	// Random is the nonce entropy source. Nil uses crypto/rand.Reader.
	Random io.Reader
}

// Signer issues envelopes. It is safe for concurrent use.
type Signer struct {
	key      []byte
	registry *KeyRegistry
	ttl      time.Duration
	maxTTL   time.Duration
	replay   *ReplayRegistry
	now      func() time.Time
	random   io.Reader
}

// NewSigner derives the signing key and validates the wiring. A host without a
// closed permission registry cannot sign: fail closed at construction.
func NewSigner(opts SignerOptions) (*Signer, error) {
	if opts.Registry == nil {
		return nil, errNoRegistry
	}
	key, err := DeriveKey(opts.Secret)
	if err != nil {
		return nil, err
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	maxTTL := opts.MaxTTL
	if maxTTL <= 0 {
		maxTTL = DefaultMaxTTL
	}
	if ttl > maxTTL {
		ttl = maxTTL
	}
	replay := opts.Replay
	if replay == nil {
		replay = NewReplayRegistry(DefaultReplayCapacity)
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	random := opts.Random
	if random == nil {
		random = rand.Reader
	}
	return &Signer{
		key:      key,
		registry: opts.Registry,
		ttl:      ttl,
		maxTTL:   maxTTL,
		replay:   replay,
		now:      now,
		random:   random,
	}, nil
}

// Replay exposes the signer's nonce registry (the verifier must share it to
// make a token single-use).
func (s *Signer) Replay() *ReplayRegistry { return s.replay }

// TTL is the configured (clamped) envelope lifetime.
func (s *Signer) TTL() time.Duration { return s.ttl }

// Sign assembles and signs the envelope for one tool call. The envelope is
// issued "now", expires at min(now+TTL, the caller's deadline), gets a fresh
// nonce and is bound to the plugin/tool audience.
func (s *Signer) Sign(ctx context.Context, principal Principal, audience Audience) (Envelope, error) {
	if s == nil {
		return Envelope{}, fail(CodeMalformed, ErrMalformed, "no signer is configured")
	}
	if err := principal.Validate(); err != nil {
		return Envelope{}, err
	}
	if err := audience.Validate(); err != nil {
		return Envelope{}, err
	}
	permissions := canonicalPermissions(principal.Permissions)
	scopes := cloneScopes(principal.Scopes)
	if err := validatePermissions(s.registry, permissions, scopes); err != nil {
		return Envelope{}, err
	}
	if principal.RequestID == "" {
		principal.RequestID = principal.ToolCallID
	}
	now := s.now()
	ttl := s.ttl
	if ttl > s.maxTTL {
		ttl = s.maxTTL
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := deadline.Sub(now)
		if remaining <= 0 {
			return Envelope{}, fail(CodeExpired, ErrExpired, "the tool call deadline has already passed")
		}
		if remaining < ttl {
			ttl = remaining
		}
	}
	nonce, err := s.newNonce()
	if err != nil {
		return Envelope{}, err
	}
	envelope := Envelope{
		V:           EnvelopeVersion,
		TenantID:    principal.TenantID,
		BotID:       principal.BotID,
		AccountID:   principal.AccountID,
		SessionID:   principal.SessionID,
		RunID:       principal.RunID,
		ToolCallID:  principal.ToolCallID,
		RequestID:   principal.RequestID,
		PluginID:    audience.PluginID,
		Tool:        audience.Tool,
		Permissions: permissions,
		Scopes:      scopes,
		IssuedAt:    now.UnixMilli(),
		Exp:         now.Add(ttl).UnixMilli(),
		Nonce:       nonce,
	}
	if envelope.Exp <= envelope.IssuedAt {
		// Sub-millisecond deadlines: one millisecond is the smallest honest
		// window the wire can express.
		envelope.Exp = envelope.IssuedAt + 1
	}
	// Register before signing: if the registry is full the call fails closed,
	// and a signed-but-unregistered token could never be verified.
	if err := s.replay.Add(envelope.Nonce, envelope.Exp); err != nil {
		return Envelope{}, err
	}
	envelope.Sig = envelope.sign(s.key)
	return envelope, nil
}

func (s *Signer) newNonce() (string, error) {
	buffer := make([]byte, 24)
	if _, err := io.ReadFull(s.random, buffer); err != nil {
		return "", fail(CodeMalformed, ErrMalformed, "read nonce entropy: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}
