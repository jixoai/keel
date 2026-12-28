package accessgate_test

import (
	"testing"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
)

// TestEventsRangeUsesSessionRead pins jixoai/keel#681: the turn-aligned range
// read is a session content read, never a write or a broad key.
func TestEventsRangeUsesSessionRead(t *testing.T) {
	match, ok := accessgate.Match("GET", "/v1/sessions/00000000-0000-0000-0000-000000000000/events/range")
	if !ok {
		t.Fatal("no matrix rule for GET /v1/sessions/{id}/events/range")
	}
	if match.Rule.Key != access.KeySessionRead {
		t.Fatalf("range key = %q, want %q", match.Rule.Key, access.KeySessionRead)
	}
	if match.Rule.Mode != accessgate.ModeResourceKey {
		t.Fatalf("range mode = %q, want resource_key", match.Rule.Mode)
	}
	if match.Rule.ResourceType != "session" || match.Rule.ResourceParam != "path:id" {
		t.Fatalf("range resource = %q %q", match.Rule.ResourceType, match.Rule.ResourceParam)
	}
}
