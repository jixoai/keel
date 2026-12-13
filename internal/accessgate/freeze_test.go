package accessgate

import (
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/access"
)

func TestFreezeGuardCoverageDeclarations(t *testing.T) {
	if err := checkFreezeGuardRules(rules); err != nil {
		t.Fatal(err)
	}
	// The declarations must be real matrix routes, not a stale allow-list.
	for route := range freezeGuardedRoutes {
		found := false
		for _, rule := range rules {
			if rule.Method+" "+rule.Pattern == route {
				found = true
				if !rule.FreezeGuarded {
					t.Fatalf("%s is declared but its matrix rule is not marked", route)
				}
			}
		}
		if !found {
			t.Fatalf("freeze-guard declaration %s has no matrix rule", route)
		}
	}
}

// Negative control: a newly registered session write without the explicit
// declaration must fail the same check used by startup.
func TestFreezeGuardCoverageRejectsUndeclaredSessionWrite(t *testing.T) {
	synthetic := append([]Rule(nil), rules...)
	synthetic = append(synthetic, Rule{
		Method: "POST", Pattern: "/v1/sessions/{id}/new-content-write",
		Mode: ModeResourceKey, Key: access.KeySessionWrite,
		ResourceType: "session", ResourceParam: "path:id",
	})
	err := checkFreezeGuardRules(synthetic)
	if err == nil || !strings.Contains(err.Error(), "no freeze-guard declaration") {
		t.Fatalf("undeclared write route error = %v", err)
	}
}
