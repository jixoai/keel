package browserport

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// SHA256Hex returns the lowercase hex SHA-256 of data. It is the digest
// spelling every evidence hash and reference uses, exported so a conformance
// harness can verify an adapter's claim.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ConformanceFixture describes an adapter to the exported conformance suite: the
// trusted bindings it accepts, the role pages a case may open, its lease TTL,
// and the test controls a case needs. A real adapter's fixture resolves a
// human challenge through its human driver and restarts its process; the mock
// uses a scripted page and a virtual clock.
type ConformanceFixture struct {
	// Bindings are trusted tenant/account/profile bindings the adapter accepts.
	// The suite uses at least two, under one tenant, and one under another.
	Bindings []Binding
	// Roles maps a Fixture* role name to the URL of the page that plays it.
	Roles map[string]string
	// TTL is the lease idle lifetime. The suite advances the clock past it.
	TTL time.Duration
	// HumanTTL is the human-challenge lifetime. The suite advances the clock
	// past it while the lease is still alive; it must be shorter than TTL.
	HumanTTL time.Duration
	// AdvanceHuman resolves the pending human challenge for a profile, as a
	// human typing into the visible window would.
	AdvanceHuman func(ProfileRef) error
	// AdvanceClock moves the adapter's clock forward (virtual clock adapters)
	// or blocks for the duration (real adapters). The suite bounds its use to
	// lease/human expiry.
	AdvanceClock func(time.Duration)
	// Restart drops every lease and context, as an adapter process restart does.
	Restart func()
	// ResolveRef returns the stored bytes behind a content-addressed evidence
	// reference. It is required: the suite scans referenced blobs for secrets
	// and cross-checks their SHA-256.
	ResolveRef func(ref string) ([]byte, error)
	// ForceRedactionFailure injects a redaction failure when non-nil. Nil means
	// the adapter cannot simulate one and the suite skips that case.
	ForceRedactionFailure func(fail bool)
}
