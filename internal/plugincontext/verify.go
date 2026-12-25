package plugincontext

import (
	"time"
)

// VerifierOptions wires the host verifier (the callback side) or an in-process
// verifier that shares the host key. A sidecar never receives the key; it uses
// the callback instead.
type VerifierOptions struct {
	// Secret is the same deployment secret the signer derives from.
	Secret []byte
	// Registry is the closed permission catalog the envelope is checked
	// against.
	Registry *KeyRegistry
	// MaxTTL is the longest accepted envelope window. <= 0 uses DefaultMaxTTL.
	MaxTTL time.Duration
	// Replay is the host nonce registry. Verification consumes from it, so a
	// callback token is single-use. A nil registry refuses every verification.
	Replay *ReplayRegistry
	// Now is the clock (tests). Nil uses time.Now().UTC().
	Now func() time.Time
	// ClockSkew is the tolerated future drift of issuedAt. <= 0 uses 5s.
	ClockSkew time.Duration
}

// Verifier validates envelopes against the host key, the audience, the TTL and
// the nonce registry.
type Verifier struct {
	key       []byte
	registry  *KeyRegistry
	maxTTL    time.Duration
	replay    *ReplayRegistry
	now       func() time.Time
	clockSkew time.Duration
}

// NewVerifier derives the verification key and validates the wiring.
func NewVerifier(opts VerifierOptions) (*Verifier, error) {
	if opts.Registry == nil {
		return nil, errNoRegistry
	}
	key, err := DeriveKey(opts.Secret)
	if err != nil {
		return nil, err
	}
	maxTTL := opts.MaxTTL
	if maxTTL <= 0 {
		maxTTL = DefaultMaxTTL
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	skew := opts.ClockSkew
	if skew <= 0 {
		skew = defaultClockSkew
	}
	return &Verifier{
		key:       key,
		registry:  opts.Registry,
		maxTTL:    maxTTL,
		replay:    opts.Replay,
		now:       now,
		clockSkew: skew,
	}, nil
}

// Verify checks signature, window, audience, permissions and nonce liveness
// without consuming the nonce. Callers that must make a token single-use use
// VerifyAndConsume; a plain Verify is for diagnostics and in-process checks.
// Idempotent read surfaces whose authority does not depend on nonce liveness
// use VerifyReadOnly explicitly instead.
func (v *Verifier) Verify(envelope Envelope, want Audience) (Principal, error) {
	principal, err := v.verifyFactors(envelope, want)
	if err != nil {
		return Principal{}, err
	}
	if v.replay == nil || !v.replay.Has(envelope.Nonce) {
		return Principal{}, fail(CodeReplay, ErrReplay, "the nonce is unknown or already consumed")
	}
	return principal, nil
}

// VerifyReadOnly checks structure, signature, issuance/expiry window, audience
// and permissions without requiring or consuming the nonce. It is for
// idempotent read surfaces that reuse the host-signed envelope of the trusted
// tool call whose mutating command already consumed that invocation: the
// command route stays single-use through VerifyAndConsume, while the read
// route re-checks every authority factor and is audited. A nil verifier fails
// closed.
func (v *Verifier) VerifyReadOnly(envelope Envelope, want Audience) (Principal, error) {
	return v.verifyFactors(envelope, want)
}

// verifyFactors performs every envelope check except nonce liveness. It is
// shared by Verify, VerifyReadOnly and VerifyAndConsume so the three paths
// cannot drift.
func (v *Verifier) verifyFactors(envelope Envelope, want Audience) (Principal, error) {
	if v == nil {
		return Principal{}, fail(CodeMalformed, ErrMalformed, "no verifier is configured")
	}
	if err := envelope.ValidateStructure(); err != nil {
		return Principal{}, err
	}
	if !envelope.signatureMatches(v.key) {
		return Principal{}, fail(CodeSignatureMismatch, ErrSignature, "the envelope signature does not verify")
	}
	now := v.now().UnixMilli()
	if envelope.IssuedAt > now+v.clockSkew.Milliseconds() {
		return Principal{}, fail(CodeNotYetValid, ErrNotYetValid,
			"the envelope was issued in the future")
	}
	if now > envelope.Exp {
		return Principal{}, fail(CodeExpired, ErrExpired, "the envelope expired")
	}
	if window := time.Duration(envelope.Exp-envelope.IssuedAt) * time.Millisecond; window > v.maxTTL {
		return Principal{}, fail(CodeTTLExceeded, ErrTTLExceeded,
			"the envelope window %s exceeds the maximum %s", window, v.maxTTL)
	}
	if want.PluginID != "" && want.PluginID != envelope.PluginID {
		return Principal{}, fail(CodeAudienceMismatch, ErrAudience,
			"the envelope is for plugin %q, not %q", envelope.PluginID, want.PluginID)
	}
	if want.Tool != "" && want.Tool != envelope.Tool {
		return Principal{}, fail(CodeAudienceMismatch, ErrAudience,
			"the envelope is for tool %q, not %q", envelope.Tool, want.Tool)
	}
	if want.ToolCallID != "" && want.ToolCallID != envelope.ToolCallID {
		return Principal{}, fail(CodeAudienceMismatch, ErrAudience,
			"the envelope is for tool call %q, not %q", envelope.ToolCallID, want.ToolCallID)
	}
	if err := validatePermissions(v.registry, envelope.Permissions, envelope.Scopes); err != nil {
		return Principal{}, err
	}
	return envelope.Principal(), nil
}

// VerifyAndConsume verifies and then atomically consumes the nonce. Two
// concurrent verifications of one token: at most one succeeds.
func (v *Verifier) VerifyAndConsume(envelope Envelope, want Audience) (Principal, error) {
	principal, err := v.Verify(envelope, want)
	if err != nil {
		return Principal{}, err
	}
	if v.replay == nil || !v.replay.Consume(envelope.Nonce) {
		return Principal{}, fail(CodeReplay, ErrReplay, "the nonce was already consumed")
	}
	return principal, nil
}
