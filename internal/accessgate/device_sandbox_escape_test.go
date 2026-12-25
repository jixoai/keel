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

// TestGateEscapedFirstSegmentCannotBypassDecision is the round-2 P0: an
// escaped first segment (/%761/sessions) decodes to /v1/sessions, and the mux
// dispatches it. The gate must decide it, not forward it because the escaped
// string no longer has the "/v1/" prefix.
func TestGateEscapedFirstSegmentCannotBypassDecision(t *testing.T) {
	tenant, principal := tenantPrincipal()
	mux := http.NewServeMux()
	hits := 0
	mux.HandleFunc("POST /v1/sessions", func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /v1/device-sandboxes/{sandboxId}", func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	})

	denied := &fakeSeam{principal: principal}
	gate := accessgate.New(denied, mux, nil)
	for _, path := range []string{"/v1/sessions", "/%761/sessions", "/%76%31/sessions"} {
		rec := do(t, gate, http.MethodPost, path, tenant, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("POST %s = %d body=%s, want 403 (handler hits=%d)", path, rec.Code, rec.Body.String(), hits)
		}
	}
	for _, path := range []string{
		"/v1/device-sandboxes/device%3A%2F%2Flocal",
		"/%761/device-sandboxes/device%3A%2F%2Flocal",
	} {
		rec := do(t, gate, http.MethodGet, path, tenant, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("GET %s = %d body=%s, want 403 (handler hits=%d)", path, rec.Code, rec.Body.String(), hits)
		}
	}
	if hits != 0 {
		t.Fatalf("escaped paths reached the handler %d time(s)", hits)
	}

	// Positive control: the same encoded path is the same route, so a caller
	// holding the key reaches the handler exactly as /v1/sessions does.
	allowed := &fakeSeam{principal: principal, grants: access.Grants{access.KeySessionWrite: access.ScopeTenant}}
	rec := do(t, accessgate.New(allowed, mux, nil), http.MethodPost, "/%761/sessions", tenant, nil)
	if rec.Code != http.StatusCreated || hits != 1 {
		t.Fatalf("allowed encoded path = %d hits=%d, want 201/1", rec.Code, hits)
	}
}

// TestGateRejectsDottedOrEncodedPrefix pins the coordinator's extra edge: a
// path the mux would clean (dot segments) must fail closed, and a
// double-encoded prefix must not reach a handler either way. The handler is
// never hit.
func TestGateRejectsDottedOrEncodedPrefix(t *testing.T) {
	tenant, principal := tenantPrincipal()
	mux := http.NewServeMux()
	hits := 0
	mux.HandleFunc("POST /v1/sessions", func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusCreated)
	})
	// An allow-everything seam proves the refusal is path validation, not the
	// engine: even a caller who would be allowed cannot reach the handler.
	allow := &fakeSeam{principal: principal, grants: access.Grants{
		access.KeySessionWrite: access.ScopeTenant,
	}}
	gate := accessgate.New(allow, mux, nil)
	for _, path := range []string{
		"/%2e%2e/v1/sessions",         // dot-dot decodes, mux would clean it
		"/v1/%2e%2e/v1/sessions",      // dot-dot inside the /v1 subtree
		"/%252e%252e/v1/sessions",     // double-encoded dot-dot
		"/%2576%31/sessions",          // double-encoded v1
		"/v1/device-sandboxes/%2e%2e", // dot-dot as a wildcard value
	} {
		rec := do(t, gate, http.MethodPost, path, tenant, nil)
		if rec.Code == http.StatusCreated {
			t.Fatalf("POST %s reached the handler", path)
		}
	}
	if hits != 0 {
		t.Fatalf("dotted/encoded paths reached the handler %d time(s)", hits)
	}
}

// TestMatchEscapedPathResolvesEncodedLiteral is the round-2 P1: per-segment
// decoding makes an encoded literal select the literal rule, not a wildcard
// that happens to accept the raw escape.
func TestMatchEscapedPathResolvesEncodedLiteral(t *testing.T) {
	match, ok := accessgate.MatchEscapedPath(http.MethodGet, "/v1/settings/skills/%73ources")
	if !ok {
		t.Fatal("encoded literal matched no rule")
	}
	if match.Rule.Pattern != "/v1/settings/skills/sources" {
		t.Fatalf("encoded literal matched %q, want the literal sources rule", match.Rule.Pattern)
	}
	if match.Rule.Key != access.KeySkillRead {
		t.Fatalf("encoded literal key = %q, want %q", match.Rule.Key, access.KeySkillRead)
	}

	// Dot segments match nothing on either entry point.
	if _, ok := accessgate.MatchEscapedPath(http.MethodGet, "/%2e%2e/v1/sessions"); ok {
		t.Fatal("escaped dot-dot matched a rule")
	}
	if _, ok := accessgate.Match(http.MethodGet, "/v1/settings/skills/.."); ok {
		t.Fatal("decoded dot-dot matched a rule")
	}
}
