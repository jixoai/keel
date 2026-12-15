package accessgate_test

// Edge coverage for escaped path parameters (review of PR #367, P0). The gate
// matches the escaped request path, so a sandbox address that travels as one
// escaped segment still reaches the one-segment wildcard route and the mux
// hands the handler the decoded address. The real accessgate.Gate sits in
// front of a real http.ServeMux here; there is no bypass.

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
)

func TestGateMatchesEscapedSandboxAddressThroughServeMux(t *testing.T) {
	tenant, principal := tenantPrincipal()
	seam := &fakeSeam{principal: principal, allowKeys: map[string]bool{
		access.KeySandboxRead:   true,
		access.KeySandboxManage: true,
	}}

	mux := http.NewServeMux()
	var hits []string
	mux.HandleFunc("GET /v1/device-sandboxes/{sandboxId}", func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, http.MethodGet+" "+r.PathValue("sandboxId"))
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("DELETE /v1/device-sandboxes/{sandboxId}", func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, http.MethodDelete+" "+r.PathValue("sandboxId"))
		w.WriteHeader(http.StatusOK)
	})
	handler := accessgate.New(seam, mux, nil)

	address := "sandbox://local/support"
	escaped := url.PathEscape(address)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		rec := do(t, handler, method, "/v1/device-sandboxes/"+escaped, tenant, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s escaped address: status=%d body=%s handler hits=%v",
				method, rec.Code, rec.Body.String(), hits)
		}
	}
	if len(hits) != 2 {
		t.Fatalf("handler hits = %v, want show and delete", hits)
	}
	if hits[0] != http.MethodGet+" "+address || hits[1] != http.MethodDelete+" "+address {
		t.Fatalf("PathValue = %v, want the decoded address %q", hits, address)
	}
	if len(seam.calls) != 2 ||
		seam.calls[0].key != access.KeySandboxRead ||
		seam.calls[1].key != access.KeySandboxManage {
		t.Fatalf("gate decisions = %+v", seam.calls)
	}
}

// TestGateDecodesEscapedResourceID pins the other half of the escaped-path
// fix: a resource-scoped key sees the decoded id, matching what the handler's
// PathValue exposes.
func TestGateDecodesEscapedResourceID(t *testing.T) {
	tenant, principal := tenantPrincipal()
	seam := &fakeSeam{principal: principal, allowKeys: map[string]bool{access.KeySessionRead: true}}
	rec := do(t, newGate(seam), http.MethodGet, "/v1/sessions/a%2Fb/events", tenant, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("escaped resource id: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(seam.calls) != 1 || seam.calls[0].resource.Type != "session" || seam.calls[0].resource.ID != "a/b" {
		t.Fatalf("decision resource = %+v, want session a/b", seam.calls)
	}
}
