package accessgate_test

// Durable stop route matrix: every new stop entry names session.write; the
// session/subagent routes carry the path session relation, the run route is a
// held-key edge resolved by the handler, and the tenant route is tenant-key.

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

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

// TestGateRunStopIsHeldSessionWrite proves the run route is not a plain tenant
// key: any held session.write scope passes the gate and the handler is then the
// one that resolves the Run and its session relation. Missing the key is 403
// with the required key named.
func TestGateRunStopIsHeldSessionWrite(t *testing.T) {
	tenant, principal := tenantPrincipal()
	held := &fakeSeam{principal: principal, grants: access.Grants{access.KeySessionWrite: access.ScopeOwn}}
	if rec := do(t, newGate(held), http.MethodPost, "/v1/runs/"+uuid.NewString()+"/stop", tenant, nil); rec.Code != http.StatusOK {
		t.Fatalf("run stop with held session.write = %d, want 200", rec.Code)
	}
	missing := &fakeSeam{principal: principal}
	rec := do(t, newGate(missing), http.MethodPost, "/v1/runs/"+uuid.NewString()+"/stop", tenant, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("run stop without session.write = %d, want 403", rec.Code)
	}
	if missing.denials != 1 {
		t.Fatalf("run stop denials = %d, want 1 audited denial", missing.denials)
	}
}

// TestGateTenantStopRequiresTenantScope proves own scope cannot reach the
// tenant-global stop edge while tenant scope can.
func TestGateTenantStopRequiresTenantScope(t *testing.T) {
	tenant, principal := tenantPrincipal()
	own := &fakeSeam{principal: principal, grants: access.Grants{access.KeySessionWrite: access.ScopeOwn}}
	if rec := do(t, newGate(own), http.MethodPost, "/v1/tenants/"+tenant.String()+"/stop", tenant, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("tenant stop with own scope = %d, want 403", rec.Code)
	}
	tenantScoped := &fakeSeam{principal: principal, grants: access.Grants{access.KeySessionWrite: access.ScopeTenant}}
	if rec := do(t, newGate(tenantScoped), http.MethodPost, "/v1/tenants/"+tenant.String()+"/stop", tenant, nil); rec.Code != http.StatusOK {
		t.Fatalf("tenant stop with tenant scope = %d, want 200", rec.Code)
	}
}

// TestGateSubagentCancelExtractsChildSession pins the resource-key half: the
// path id is passed to the access seam as a session resource, so the relation
// check sees the child, not the tenant-wide stop shortcut.
func TestGateSubagentCancelExtractsChildSession(t *testing.T) {
	tenant, principal := tenantPrincipal()
	child := uuid.New()
	seam := &fakeSeam{principal: principal, allowKeys: map[string]bool{access.KeySessionWrite: true}}
	if rec := do(t, newGate(seam), http.MethodPost, "/v1/subagents/"+child.String()+"/cancel", tenant, nil); rec.Code != http.StatusOK {
		t.Fatalf("subagent cancel = %d, want 200", rec.Code)
	}
	if len(seam.calls) != 1 || seam.calls[0].key != access.KeySessionWrite ||
		seam.calls[0].resource.Type != "session" || seam.calls[0].resource.ID != child.String() {
		t.Fatalf("subagent cancel decision input = %+v", seam.calls)
	}
}
