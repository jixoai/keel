package plugins

import (
	"regexp"
	"testing"

	"github.com/jixoai/keel/internal/plugincatalog"
)

// embeddedCatalogTestVersion is the host version the checked-in catalog was
// generated against. It is deliberately independent of Source.Ref: the ref
// identifies the hashed tree, not the Keel release that reads it.
const embeddedCatalogTestVersion = "0.6.2"

var sourceRefPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,99}$`)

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
	if problems := plugincatalog.Validate(catalog, embeddedCatalogTestVersion); len(problems) > 0 {
		t.Fatalf("embedded catalog fails its host version gate: %v", problems)
	}
	ref := catalog.Official[0].Source.Ref
	for _, entry := range catalog.Official {
		if entry.Support != plugincatalog.SupportOfficial {
			t.Fatalf("%s support = %q", entry.ID, entry.Support)
		}
		if entry.Integrity.Digest == "" {
			t.Fatalf("%s has no integrity digest", entry.ID)
		}
		if !sourceRefPattern.MatchString(entry.Source.Ref) {
			t.Fatalf("%s source.ref = %q is not a tag or commit shape", entry.ID, entry.Source.Ref)
		}
		if entry.Source.Ref != ref {
			t.Fatalf("%s source.ref = %q, catalog ref = %q", entry.ID, entry.Source.Ref, ref)
		}
		wantURL := "https://github.com/jixoai/keel/tree/" + entry.Source.Ref + "/plugins/" + entry.ID
		if entry.Source.URL != wantURL {
			t.Fatalf("%s source.url = %q, want %q", entry.ID, entry.Source.URL, wantURL)
		}
	}
	for _, entry := range catalog.Community {
		if entry.Support != plugincatalog.SupportCommunity {
			t.Fatalf("community entry %s claims official support", entry.ID)
		}
		if entry.Endorsed == nil || *entry.Endorsed {
			t.Fatalf("community entry %s is missing endorsed=false", entry.ID)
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
