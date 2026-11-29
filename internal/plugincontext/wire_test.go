package plugincontext

import (
	"testing"

	"github.com/jixoai/keel/internal/gateway"
)

// TestWireVocabularyMatchesTheGateway keeps the envelope member name in one
// place across the two sides of the protocol. The gateway is the provider
// boundary and deliberately does not import this package; this test is the
// link that keeps the constants from drifting.
func TestWireVocabularyMatchesTheGateway(t *testing.T) {
	if gateway.DefaultTrustedContextEnvelope != EnvelopeKey {
		t.Fatalf("gateway %q != plugincontext %q", gateway.DefaultTrustedContextEnvelope, EnvelopeKey)
	}
}
