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

// TestModelCatalogUsesModelRead pins the models.csv catalog routes: both the
// lookup and its refresh status are reads of the public model catalog subtree,
// so they carry model.read (not model.configure — they write no document — and
// not a new key). The lookup is GET-only; a write method must not inherit it.
func TestModelCatalogUsesModelRead(t *testing.T) {
	if err := accessgate.CheckRoutes([]string{"GET /v1/models/catalog", "GET /v1/models/catalog/status"}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/models/catalog", "/v1/models/catalog/status"} {
		match, ok := accessgate.Match(http.MethodGet, path)
		if !ok {
			t.Fatalf("no matrix rule for GET %s", path)
		}
		if match.Rule.Key != access.KeyModelRead || match.Rule.Mode != accessgate.ModeKey {
			t.Fatalf("GET %s = %+v, want model.read key mode", path, match.Rule)
		}
		if write, ok := accessgate.Match(http.MethodPost, path); ok && write.Rule.Key == access.KeyModelRead {
			t.Fatalf("POST %s must not inherit the read rule: %+v", path, write.Rule)
		}
	}
	// The catalog routes must not shadow the reference route or the models
	// collection route.
	if ref, ok := accessgate.Match(http.MethodGet, "/v1/models/reference"); !ok || ref.Rule.Pattern != "/v1/models/reference" {
		t.Fatalf("GET /v1/models/reference matched %+v", ref.Rule)
	}
	if plain, ok := accessgate.Match(http.MethodGet, "/v1/models"); !ok || plain.Rule.Pattern != "/v1/models" {
		t.Fatalf("GET /v1/models matched %+v", plain.Rule)
	}
}
