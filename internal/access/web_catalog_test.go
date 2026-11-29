package access

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestWebPermissionCatalogParity keeps the display catalogue
// (web/src/data/permission-catalog.ts) in step with the Go registry. The web
// copy is intentionally display-only, but a missing or wrong key/risk/scope
// makes the permission UI lie about what the server will accept.
func TestWebPermissionCatalogParity(t *testing.T) {
	path := filepath.Join("..", "..", "web", "src", "data", "permission-catalog.ts")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read web permission catalogue: %v", err)
	}
	// spec("key", "label", "risk") or spec(..., TENANT_SCOPES)
	pattern := regexp.MustCompile(`spec\("([^"]+)",\s*"[^"]*",\s*"(normal|high|critical)"(?:,\s*(ALL_SCOPES|TENANT_SCOPES))?\)`)
	matches := pattern.FindAllStringSubmatch(string(raw), -1)
	if len(matches) == 0 {
		t.Fatal("web permission catalogue has no spec() entries")
	}
	type webSpec struct {
		risk   string
		scopes []string
	}
	web := make(map[string]webSpec, len(matches))
	for _, match := range matches {
		scopes := []string{"own", "team", "tenant", "all"}
		if match[3] == "TENANT_SCOPES" {
			scopes = []string{"tenant", "all"}
		}
		if _, duplicate := web[match[1]]; duplicate {
			t.Fatalf("web permission catalogue declares %q twice", match[1])
		}
		web[match[1]] = webSpec{risk: match[2], scopes: scopes}
	}
	server := make(map[string]KeySpec, len(All()))
	for _, spec := range All() {
		server[spec.Key] = spec
	}
	if len(web) != len(server) {
		t.Fatalf("web catalogue has %d keys, registry has %d; keep them in sync", len(web), len(server))
	}
	for key, spec := range server {
		entry, ok := web[key]
		if !ok {
			t.Fatalf("web catalogue is missing %q", key)
		}
		if entry.risk != string(spec.Risk) {
			t.Fatalf("%s risk = %q, want %q", key, entry.risk, spec.Risk)
		}
		gotScopes := append([]string(nil), entry.scopes...)
		wantScopes := make([]string, 0, len(spec.AllowedScopes))
		for _, scope := range spec.AllowedScopes {
			wantScopes = append(wantScopes, string(scope))
		}
		sort.Strings(gotScopes)
		sort.Strings(wantScopes)
		if strings.Join(gotScopes, ",") != strings.Join(wantScopes, ",") {
			t.Fatalf("%s scopes = %v, want %v", key, gotScopes, wantScopes)
		}
	}
	for _, domain := range []string{`{ id: "browser"`, `{ id: "computer"`} {
		if !strings.Contains(string(raw), domain) {
			t.Fatalf("web DOMAIN_ORDER is missing %s", domain)
		}
	}
}
