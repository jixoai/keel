package accessgate

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
)

// Access is the authorization seam the gate needs. *accesswire.Bridge
// implements it; a test supplies its own. A nil Access makes the gate answer
// 503 on every non-public route (fail closed).
type Access interface {
	Principal(ctx context.Context, tenantID uuid.UUID) (access.Principal, error)
	Authorize(ctx context.Context, principal access.Principal, key string, resource access.Resource) (access.Decision, error)
	Effective(ctx context.Context, principal access.Principal) (access.Grants, error)
	Visible(ctx context.Context, principal access.Principal, key, resourceType string, candidateIDs []string) (access.VisibleResult, error)
	Denied(ctx context.Context, principal access.Principal, decision access.Decision, resource access.Resource)
}

// Gate is the default-deny HTTP middleware. It runs after the auth middleware
// has resolved the caller and before the route's handler, so no route can be
// reached without its declared decision.
type Gate struct {
	access Access
	next   http.Handler
	logger *slog.Logger
}

// New builds the gate around next.
func New(accessSeam Access, next http.Handler, logger *slog.Logger) *Gate {
	if logger == nil {
		logger = slog.Default()
	}
	return &Gate{access: accessSeam, next: next, logger: logger}
}

// ServeHTTP implements http.Handler.
func (g *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	decodedPath := r.URL.Path
	escapedPath := r.URL.EscapedPath()
	if escapedPath == "" {
		escapedPath = decodedPath
	}
	// Split the escaped form and unescape segment by segment: an escaped "/"
	// stays inside one segment (a sandbox address is
	// sandbox:%2F%2Flocal%2Fsupport), while an encoded literal still resolves
	// to the same route the ServeMux dispatches. The decoder rejects malformed
	// escapes and "."/".." segments, which the mux cleans before dispatch.
	segments, segmentsOK := decodeEscapedSegments(escapedPath)

	// The /v1/ boundary test uses the decoded path. Testing the escaped form
	// here would forward /%761/sessions without a decision even though the mux
	// dispatches it as /v1/sessions (an auth bypass).
	switch {
	case decodedPath == "/v1" || decodedPath == "/v1/":
		// The product subtree mount and its non-slash form are not concrete
		// routes; the inner route decides.
		g.next.ServeHTTP(w, r)
		return
	case !strings.HasPrefix(decodedPath, "/v1/"):
		// Not a product path. A path whose decoded segments read as /v1, or one
		// with a dot segment / malformed escape that the mux would clean, must
		// not be forwarded: the gate and the mux would disagree about what is
		// being served. The root path and trailing-slash non-/v1 paths keep
		// their previous forwarding behavior.
		if segmentsOK && segmentsUnderV1(segments) {
			g.routeNotFound(w)
			return
		}
		if !segmentsOK && escapedPathUnsafeToForward(escapedPath) {
			g.routeNotFound(w)
			return
		}
		g.next.ServeHTTP(w, r)
		return
	}
	// A decoded path under /v1/ must also decode segment-wise under /v1/;
	// this is the re-check that keeps a double-encoded prefix from matching.
	if !segmentsOK || !segmentsUnderV1(segments) {
		g.routeNotFound(w)
		return
	}
	match, ok := matchSegments(r.Method, segments)
	if !ok {
		g.routeNotFound(w)
		return
	}
	rule := match.Rule
	if rule.Mode == ModePublic || rule.Mode == ModeOperator {
		g.next.ServeHTTP(w, r)
		return
	}
	if g.access == nil {
		writeGateJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "the authorization surface is not wired in this deployment",
			"code":  "access_unwired",
		})
		return
	}
	tenantID, ok := gateTenant(w, r)
	if !ok {
		return
	}
	principal, err := g.access.Principal(r.Context(), tenantID)
	if err != nil {
		writeGateJSON(w, http.StatusUnauthorized, map[string]any{
			"error": "authentication required", "code": "invalid_session",
		})
		return
	}
	switch rule.Mode {
	case ModeKey:
		g.decide(w, r, principal, tenantID, rule.Key, access.Resource{TenantID: tenantID})
	case ModeHeldKey:
		g.requireHeld(w, r, principal, tenantID, rule.Key)
	case ModeTenantKey:
		g.requireTenantScope(w, r, principal, tenantID, rule.Key)
	case ModeResourceKey:
		resourceID, ok := g.resourceID(w, r, match)
		if !ok {
			return
		}
		resource := access.Resource{TenantID: tenantID, Type: rule.ResourceType, ID: resourceID}
		g.decide(w, r, principal, tenantID, rule.Key, resource)
	default:
		// Validate() refuses unknown modes at init; this is unreachable unless a
		// future mode is added without a gate branch. Fail closed.
		g.logger.Error("accessgate: unhandled mode", "mode", rule.Mode, "route", rule.String())
		writeGateJSON(w, http.StatusInternalServerError, map[string]any{
			"error": "route permission mode is not implemented", "code": "access_misconfigured",
		})
	}
}

// routeNotFound is the gate's fail-closed answer for a /v1 path that no matrix
// rule covers. It is also what a decoded escape/dot path gets, so the gate
// never forwards a request whose route it cannot name.
func (g *Gate) routeNotFound(w http.ResponseWriter) {
	writeGateJSON(w, http.StatusNotFound, map[string]any{
		"error": "route not found", "code": "not_found",
	})
}

// segmentsUnderV1 reports whether the decoded segments form /v1, /v1/ or a
// path below /v1/.
func segmentsUnderV1(segments []string) bool {
	joined := "/" + strings.Join(segments, "/")
	return joined == "/v1" || joined == "/v1/" || strings.HasPrefix(joined, "/v1/")
}

// decide runs the engine decision and writes the structured 403 on denial.
func (g *Gate) decide(w http.ResponseWriter, r *http.Request, principal access.Principal, tenantID uuid.UUID, key string, resource access.Resource) {
	decision, err := g.access.Authorize(r.Context(), principal, key, resource)
	if err != nil {
		writeGateJSON(w, http.StatusInternalServerError, map[string]any{
			"error": "authorization is unavailable",
		})
		return
	}
	if decision.Denied() {
		WriteDenied(w, decision)
		return
	}
	g.next.ServeHTTP(w, r)
}

// requireHeld enforces a resource-scoped key at a collection/create edge: the
// key must be held at some scope, but there is no resource row yet to attach a
// relation to. The owner relation written by the create is what later
// single-resource calls use.
func (g *Gate) requireHeld(w http.ResponseWriter, r *http.Request, principal access.Principal, tenantID uuid.UUID, key string) {
	effective, err := g.access.Effective(r.Context(), principal)
	if err != nil {
		writeGateJSON(w, http.StatusInternalServerError, map[string]any{"error": "authorization is unavailable"})
		return
	}
	if _, held := effective.ScopeOf(key); held {
		g.next.ServeHTTP(w, r)
		return
	}
	decision := access.Decision{
		Allow: false, Reason: access.ReasonMissingGrant, Key: key,
		Detail: "the principal does not hold the collection key",
	}
	g.access.Denied(r.Context(), principal, decision, access.Resource{TenantID: tenantID})
	WriteDenied(w, decision)
}

// requireTenantScope enforces a resource-scoped key on a tenant-global
// resource (triggers). own/team cannot reach a tenant-global registration.
func (g *Gate) requireTenantScope(w http.ResponseWriter, r *http.Request, principal access.Principal, tenantID uuid.UUID, key string) {
	effective, err := g.access.Effective(r.Context(), principal)
	if err != nil {
		writeGateJSON(w, http.StatusInternalServerError, map[string]any{"error": "authorization is unavailable"})
		return
	}
	scope, held := effective.ScopeOf(key)
	if held && (scope == access.ScopeTenant || scope == access.ScopeAll) {
		g.next.ServeHTTP(w, r)
		return
	}
	detail := "the principal does not hold the tenant-scoped key"
	if held {
		detail = "scope " + string(scope) + " does not reach a tenant-global resource"
	}
	decision := access.Decision{
		Allow: false, Reason: access.ReasonMissingGrant, Key: key, Scope: scope, Detail: detail,
	}
	g.access.Denied(r.Context(), principal, decision, access.Resource{TenantID: tenantID})
	WriteDenied(w, decision)
}

// resourceID extracts the id declared by the rule (path or query).
func (g *Gate) resourceID(w http.ResponseWriter, r *http.Request, match MatchResult) (string, bool) {
	prefix, name, _ := strings.Cut(match.Rule.ResourceParam, ":")
	var id string
	switch prefix {
	case "path":
		// The matcher returns decoded params (see MatchEscapedPath), the same
		// value the handler's PathValue will expose.
		id = strings.TrimSpace(match.Params[name])
	case "query":
		id = strings.TrimSpace(r.URL.Query().Get(name))
	}
	if id == "" {
		writeGateJSON(w, http.StatusBadRequest, map[string]any{
			"error": "the route requires " + match.Rule.ResourceParam, "code": "invalid_request",
		})
		return "", false
	}
	return id, true
}

func gateTenant(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	raw := strings.TrimSpace(r.Header.Get("X-Tenant-ID"))
	if raw == "" {
		writeGateJSON(w, http.StatusUnauthorized, map[string]any{
			"error": "X-Tenant-ID is required", "code": "invalid_session",
		})
		return uuid.Nil, false
	}
	tenantID, err := uuid.Parse(raw)
	if err != nil {
		writeGateJSON(w, http.StatusUnauthorized, map[string]any{
			"error": "X-Tenant-ID is not a UUID", "code": "invalid_session",
		})
		return uuid.Nil, false
	}
	return tenantID, true
}

func WriteDenied(w http.ResponseWriter, decision access.Decision) {
	body := map[string]any{
		"error":       "forbidden",
		"code":        "forbidden",
		"reason":      decision.Reason.String(),
		"requiredKey": decision.Key,
	}
	if decision.Scope != "" {
		body["scope"] = string(decision.Scope)
	}
	writeGateJSON(w, http.StatusForbidden, body)
}

func writeGateJSON(w http.ResponseWriter, status int, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}
