package accessgate_test

// Durable stop route matrix: every new stop entry names session.write; the
// session/subagent routes carry the path session relation, the run route is a
// held-key edge resolved by the handler, and the tenant route is tenant-key.

import (
	"net/http"
	"testing"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
)

func TestStopRouteMatrix(t *testing.T) {
	cases := []struct {
		method string
		path   string
		mode   accessgate.Mode
		frozen bool
	}{
		{http.MethodPost, "/v1/sessions/s-1/stop", accessgate.ModeResourceKey, true},
		{http.MethodPost, "/v1/runs/r-1/stop", accessgate.ModeHeldKey, true},
		{http.MethodPost, "/v1/tenants/t-1/stop", accessgate.ModeTenantKey, false},
		{http.MethodPost, "/v1/subagents/c-1/cancel", accessgate.ModeResourceKey, true},
	}
	for _, tc := range cases {
		match, ok := accessgate.Match(tc.method, tc.path)
		if !ok {
			t.Fatalf("%s %s is not in the access matrix", tc.method, tc.path)
		}
		if match.Rule.Mode != tc.mode || match.Rule.Key != access.KeySessionWrite {
			t.Fatalf("%s %s = mode %s key %s, want %s/%s",
				tc.method, tc.path, match.Rule.Mode, match.Rule.Key, tc.mode, access.KeySessionWrite)
		}
		if match.Rule.FreezeGuarded != tc.frozen {
			t.Fatalf("%s %s FreezeGuarded = %v, want %v",
				tc.method, tc.path, match.Rule.FreezeGuarded, tc.frozen)
		}
		if tc.mode == accessgate.ModeResourceKey && match.Rule.ResourceParam != "path:id" {
			t.Fatalf("%s %s resource param = %q, want path:id",
				tc.method, tc.path, match.Rule.ResourceParam)
		}
	}
	if _, ok := accessgate.Match(http.MethodPost, "/v1/sessions/s-1/cancel"); ok {
		t.Fatal("legacy session cancel route is still in the matrix")
	}
}
