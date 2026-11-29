package plugins

import (
	"testing"

	"github.com/jixoai/keel/internal/plugincatalog"
)

// TestEmbeddedCatalogParsesAndValidates keeps the compile-time copy honest: the
// API and CLI trust it, so a malformed or stale document must fail the build's
// tests even before the CLI gate runs.
func TestEmbeddedCatalogParsesAndValidates(t *testing.T) {
	catalog, err := Catalog()
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	if catalog.Schema != plugincatalog.Schema {
		t.Fatalf("schema = %q", catalog.Schema)
	}
	if len(catalog.Official) == 0 {
		t.Fatal("the embedded catalog has no official entries")
	}
	if problems := plugincatalog.Validate(catalog, ""); len(problems) > 0 {
		t.Fatalf("embedded catalog is invalid: %v", problems)
	}
	for _, entry := range catalog.Official {
		if entry.Support != plugincatalog.SupportOfficial {
			t.Fatalf("%s support = %q", entry.ID, entry.Support)
		}
		if entry.Integrity.Digest == "" {
			t.Fatalf("%s has no integrity digest", entry.ID)
		}
	}
	for _, entry := range catalog.Community {
		if entry.Support != plugincatalog.SupportCommunity || entry.Endorsed {
			t.Fatalf("community entry %s claims official support or endorsement", entry.ID)
		}
	}
}

func TestCatalogJSONIsACopy(t *testing.T) {
	raw := CatalogJSON()
	if len(raw) == 0 {
		t.Fatal("CatalogJSON is empty")
	}
	raw[0] = 'x'
	if CatalogJSON()[0] == 'x' {
		t.Fatal("CatalogJSON returned the embedded slice")
	}
}
