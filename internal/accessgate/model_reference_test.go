package accessgate_test

import (
	"net/http"
	"testing"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
)

// TestModelReferenceUsesModelRead pins the reference table route: it is a read
// of the model registry subtree, so it carries model.read — not model.configure
// (it never writes a document) and not a new key (it reveals no tenant data).
func TestModelReferenceUsesModelRead(t *testing.T) {
	if err := accessgate.CheckRoutes([]string{"GET /v1/models/reference"}); err != nil {
		t.Fatal(err)
	}
	match, ok := accessgate.Match(http.MethodGet, "/v1/models/reference")
	if !ok {
		t.Fatal("no matrix rule for GET /v1/models/reference")
	}
	if match.Rule.Key != access.KeyModelRead {
		t.Fatalf("key = %q, want %q", match.Rule.Key, access.KeyModelRead)
	}
	if match.Rule.Mode != accessgate.ModeKey {
		t.Fatalf("mode = %q, want %q", match.Rule.Mode, accessgate.ModeKey)
	}

	// The literal rule must beat the collection rule: GET /v1/models alone is
	// still its own declaration, and the reference path must not fall back to
	// it (a wildcard or prefix regression would hide here otherwise).
	if plain, ok := accessgate.Match(http.MethodGet, "/v1/models"); !ok || plain.Rule.Pattern != "/v1/models" {
		t.Fatalf("GET /v1/models matched %+v", plain.Rule)
	}
	if write, ok := accessgate.Match(http.MethodPut, "/v1/models/reference"); ok && write.Rule.Key == access.KeyModelRead {
		t.Fatalf("PUT /v1/models/reference must not inherit the read rule: %+v", write.Rule)
	}
}
