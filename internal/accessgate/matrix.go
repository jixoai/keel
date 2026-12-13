// Package accessgate is the single HTTP route-permission matrix and the
// default-deny gate in front of it (change keel-bot-identity-access, A4.2a).
//
// Every /v1 route must appear here with one explicit mode:
//
//   - public:          no session is required by product policy (probes, the A2
//     auth surface, token-addressed notification links, compiled-in demo
//     assets, the MCP OAuth callback whose state token is the authority);
//   - operator:        the handler checks the deployment operator credential
//     (KEEL_ADMIN_KEY / runtime admin API);
//   - key:             a tenant-level permission key (no resource relation);
//   - held key:        a resource-scoped key at a collection/create edge where
//     no resource exists yet; any held scope passes and the created
//     resource's owner relation governs later single-resource calls;
//   - tenant key:      a resource-scoped key whose resource is tenant-global
//     (triggers); the grant must reach tenant or all scope;
//   - resource key:    a resource-scoped key plus a relation on one resource
//     identified by the declared path/query parameter.
//
// A registration that is not in this table is a boot failure (cmd/keel runs
// CheckRoutes) and a request for an unlisted /v1 path is a fail-closed 404.
// There is deliberately no "authenticated but no key" mode: every non-public
// route names a key.
package accessgate

import (
	"fmt"
	"net/http"
	"sort"

	"github.com/jixoai/keel/internal/access"
)

// Mode is how the gate decides one route.
type Mode string

const (
	// ModePublic needs no session and no key. Use only for the exceptions the
	// change names (probes, /v1/auth/*, token-addressed links, static assets).
	ModePublic Mode = "public"
	// ModeOperator delegates to the handler's operator-credential check.
	ModeOperator Mode = "operator"
	// ModeKey requires a tenant-level permission key.
	ModeKey Mode = "key"
	// ModeHeldKey requires a resource-scoped key at any held scope; there is no
	// resource to attach a relation to yet (collection/create edge).
	ModeHeldKey Mode = "held_key"
	// ModeTenantKey requires a resource-scoped key at tenant or all scope. It is
	// for tenant-global resources that carry no relation tuples (triggers).
	ModeTenantKey Mode = "tenant_key"
	// ModeResourceKey requires a permission key plus the required relation on
	// one resource named by ResourceParam.
	ModeResourceKey Mode = "resource_key"
	// ModeDelegated marks the product subtree mount. It is validated for
	// coverage but never matched by the gate: the concrete inner route must own
	// the decision.
	ModeDelegated Mode = "delegated"
)

// ValidMode reports whether mode is one of the enumerated modes.
func ValidMode(mode Mode) bool {
	switch mode {
	case ModePublic, ModeOperator, ModeKey, ModeHeldKey, ModeTenantKey, ModeResourceKey, ModeDelegated:
		return true
	}
	return false
}

// Rule is one route declaration.
type Rule struct {
	// Method is the HTTP method, or "" for a method-less mux pattern.
	Method string
	// Pattern is the net/http ServeMux pattern path ("/v1/sessions/{id}/events").
	Pattern string
	// Mode decides the check.
	Mode Mode
	// Key is the required permission key for key/hold/tenant/resource modes.
	Key string
	// ResourceType is the access.Resource type (session, bot, team_bot, ...).
	ResourceType string
	// ResourceParam names where the resource id lives: "path:id" or
	// "query:session_id".
	ResourceParam string
	// Note explains a non-obvious classification to the next reviewer.
	Note string
	// FreezeGuarded marks a session content/execution write whose handler must
	// call the shared sessionstate guard. It is a coverage declaration, not an
	// authorization mode: the key/relation above still decides who may call.
	FreezeGuarded bool
}

// String renders the rule for coverage logs.
func (r Rule) String() string {
	method := r.Method
	if method == "" {
		method = "*"
	}
	return method + " " + r.Pattern
}

// route is a fluent rule constructor used by the matrix below.
func route(method, pattern string, mode Mode, key string) Rule {
	return Rule{Method: method, Pattern: pattern, Mode: mode, Key: key}
}

func resource(method, pattern, key, resourceType, param string) Rule {
	return Rule{
		Method: method, Pattern: pattern, Mode: ModeResourceKey, Key: key,
		ResourceType: resourceType, ResourceParam: param,
	}
}

// rules is the single matrix. It is ordered by route family so review can see
// a family whole; AllRules sorts defensively.
var rules = []Rule{
	// --- probes, A2 auth surface and explicit token/public exceptions -------
	// Liveness, readiness and health are the unauthenticated probe surface a
	// container/k8s probe and a load balancer reach before any credential
	// exists. /v1/live must answer when the store is down (it must not take the
	// process down with it), so it never touches the store.
	route(http.MethodGet, "/v1/health", ModePublic, ""),
	route(http.MethodGet, "/v1/live", ModePublic, ""),
	route(http.MethodGet, "/v1/ready", ModePublic, ""),
	// The Prometheus scrape endpoint is not a tenant route and the A2 auth edge
	// deliberately exempts it (operator network placement is the boundary). It is
	// public by contract, not a fake operator route.
	{Method: http.MethodGet, Pattern: "/metrics", Mode: ModePublic,
		Note: "operator/Prometheus scrape contract; the auth edge exempts /metrics"},
	{Method: http.MethodGet, Pattern: "/v1/metrics", Mode: ModeOperator,
		Note: "handler enforces the KEEL_ADMIN_KEY Bearer credential (requireAdmin)"},
	route(http.MethodPost, "/v1/auth/login", ModePublic, ""),
	route(http.MethodPost, "/v1/auth/logout", ModePublic, ""),
	route(http.MethodGet, "/v1/auth/session", ModePublic, ""),
	// The local desktop's own administrator session (change keel-local-admin).
	// Public like login: the handler owns the mode and loopback checks, and
	// auth=required answers a typed 409 instead of minting anything.
	route(http.MethodPost, "/v1/auth/local-session", ModePublic, ""),
	route(http.MethodPost, "/v1/auth/password", ModePublic, ""),
	route(http.MethodPost, "/v1/auth/bootstrap", ModePublic, ""),
	// The edge authenticates the session and mints an audience-bound ticket;
	// the resource handler still owns the actual read/write decision.
	route(http.MethodPost, "/v1/auth/webticket", ModePublic, ""),
	// whoami is identity introspection, not a resource read: A2's own surface
	// answers it for every authenticated credential (including bot keys).
	route(http.MethodGet, "/v1/auth/whoami", ModePublic, ""),
	// The notification open/pixel links carry a single-use capability token and
	// deliberately do not require X-Tenant-ID. The unguessable token is the
	// authority: the auth edge must let these two paths through even in
	// auth=required, the handler answers 401 for a missing/invalid token, and the
	// row supplies its tenant.
	route(http.MethodGet, "/v1/notifications/{id}/open", ModePublic, ""),
	route(http.MethodGet, "/v1/notifications/{id}/pixel", ModePublic, ""),
	// Compiled-in demo tiles: fixed bytes, no tenant data.
	route(http.MethodGet, "/v1/demo/assets/{name}", ModePublic, ""),
	// MCP OAuth callback: the provider redirects the browser here; the signed
	// state is the authority, so no permission key can be required.
	route("", "/v1/mcp/callback", ModePublic, ""),
	// Product subtree mount; the concrete harnessapi route owns the decision.
	{Pattern: "/v1/", Mode: ModeDelegated, Note: "product subtree mount"},
	// The board surface (/v1/board and /webhooks) is mounted beside httpapi and
	// owns its authorization: board.read/write/manage plus channel relations in
	// internal/boardintegration. It is deliberately not listed here; listing it
	// as public or delegating a second prefix would let a request bypass one of
	// the two decision points.

	// --- operator surface (deployment credential checked in the handler) ----
	route(http.MethodPost, "/v1/tenants", ModeOperator, ""),
	route(http.MethodPut, "/v1/tenants/{id}/config", ModeOperator, ""),
	route(http.MethodGet, "/v1/tenants/{id}/config", ModeOperator, ""),
	route(http.MethodGet, "/v1/tenants/{id}/usage", ModeOperator, ""),
	route(http.MethodGet, "/v1/runtime/status", ModeOperator, ""),
	route(http.MethodPost, "/v1/runtime/drain", ModeOperator, ""),
	// The desktop exit request is token-authoritative, not session- or
	// operator-key-authoritative: the per-launch capability reaches only the
	// native client (its environment) and the handler also demands a loopback
	// peer. A deployment without a desktop answers 503 in the handler, so a
	// tenant key can never end a serve/daemon process.
	{Method: http.MethodPost, Pattern: "/v1/runtime/shutdown", Mode: ModePublic,
		Note: "desktop launcher only; the per-launch X-Keel-Desktop-Token is the authority"},
	// The graceful stop the desktop upgrade path (and `keel stop`) calls. The
	// handler owns the credential check; a LocallyOwned instance additionally
	// accepts a loopback caller, which this row does not decide. stop and
	// shutdown share one teardown seam (cmd/keel desktop exit), so this row
	// is an authority variant, not a second exit implementation.
	route(http.MethodPost, "/v1/runtime/stop", ModeOperator, ""),
	route(http.MethodPost, "/v1/mcp/servers/{name}/signin", ModeOperator, ""),
	// The legacy tenant provisioning API accepts KEEL_ADMIN_KEY or a
	// super-admin principal; the handler enforces it (A4.2b deletes the route).
	route(http.MethodPost, "/v1/admin/tenants", ModeOperator, ""),

	// --- storage topology (change keel-storage-mounts) ----------------------
	// The mount topology is deployment infrastructure, not a tenant surface:
	// every route delegates to the handler's super-admin check, exactly like
	// the operator surface above (a tenant key can never reach it).
	route(http.MethodGet, "/v1/storage/engines", ModeOperator, ""),
	route(http.MethodGet, "/v1/storage/mounts", ModeOperator, ""),
	route(http.MethodGet, "/v1/storage/mounts/{name}", ModeOperator, ""),
	route(http.MethodPost, "/v1/storage/mounts/{name}/probe", ModeOperator, ""),
	route(http.MethodGet, "/v1/storage/bindings", ModeOperator, ""),
	route(http.MethodPut, "/v1/storage/bindings", ModeOperator, ""),
	// The SSE tail is the same deployment surface: the handler applies the same
	// super-admin check as the reads above.
	route(http.MethodGet, "/v1/storage/events", ModeOperator, ""),

	// --- Work IA: Projects, project↔session links and account-scoped pins -----
	// Project membership is data, not a permission relation, so project.read /
	// project.manage are tenant-level keys. The session-link handlers also
	// enforce session visibility; the pin routes use the resource-scoped
	// session.pin key.
	route(http.MethodGet, "/v1/projects", ModeKey, access.KeyProjectRead),
	route(http.MethodPost, "/v1/projects", ModeKey, access.KeyProjectManage),
	route(http.MethodGet, "/v1/projects/{id}", ModeKey, access.KeyProjectRead),
	route(http.MethodPatch, "/v1/projects/{id}", ModeKey, access.KeyProjectManage),
	route(http.MethodDelete, "/v1/projects/{id}", ModeKey, access.KeyProjectManage),
	route(http.MethodPost, "/v1/projects/{id}/archive", ModeKey, access.KeyProjectManage),
	route(http.MethodPost, "/v1/projects/{id}/restore", ModeKey, access.KeyProjectManage),
	route(http.MethodGet, "/v1/projects/{id}/members", ModeKey, access.KeyProjectRead),
	route(http.MethodPost, "/v1/projects/{id}/members", ModeKey, access.KeyProjectManage),
	route(http.MethodDelete, "/v1/projects/{id}/members/{botId}", ModeKey, access.KeyProjectManage),
	route(http.MethodGet, "/v1/projects/{id}/sessions", ModeKey, access.KeyProjectRead),
	route(http.MethodPost, "/v1/projects/{id}/sessions", ModeKey, access.KeyProjectManage),
	route(http.MethodDelete, "/v1/projects/{id}/sessions/{sessionId}", ModeKey, access.KeyProjectManage),
	route(http.MethodGet, "/v1/sessions/{id}/projects", ModeKey, access.KeyProjectRead),
	route(http.MethodPost, "/v1/sessions/{id}/projects", ModeKey, access.KeyProjectManage),
	route(http.MethodDelete, "/v1/sessions/{id}/projects/{projectId}", ModeKey, access.KeyProjectManage),
	route(http.MethodGet, "/v1/session-pins", ModeHeldKey, access.KeySessionPin),
	resource(http.MethodPut, "/v1/session-pins/{sessionId}", access.KeySessionPin, "session", "path:sessionId"),
	resource(http.MethodDelete, "/v1/session-pins/{sessionId}", access.KeySessionPin, "session", "path:sessionId"),
	route(http.MethodPut, "/v1/session-pins/order", ModeHeldKey, access.KeySessionPin),
	route(http.MethodPut, "/v1/pins/order", ModeHeldKey, access.KeySessionPin),

	// --- sessions ----------------------------------------------------------
	route(http.MethodGet, "/v1/sessions", ModeHeldKey, access.KeySessionRead),
	route(http.MethodPost, "/v1/sessions", ModeHeldKey, access.KeySessionWrite),
	resource(http.MethodGet, "/v1/sessions/{id}/events", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/events", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/events/stream", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/input", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/retry", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/run", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/run", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/run/loadout", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodDelete, "/v1/sessions/{id}", access.KeySessionDelete, "session", "path:id"),
	// Freeze/unfreeze are metadata actions: they use the high-risk owner-bound
	// session.freeze key and are deliberately NOT refused by the frozen state.
	resource(http.MethodPost, "/v1/sessions/{id}/freeze", access.KeySessionFreeze, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/unfreeze", access.KeySessionFreeze, "session", "path:id"),
	// Pending-input cards (change keel-message-cards). The session read is the
	// only way a client learns the card stack; editing/withdrawing one card is a
	// session write (it mutates the session's queued input), not a new resource.
	resource(http.MethodGet, "/v1/sessions/{id}", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodPatch, "/v1/sessions/{id}/inputs/{requestId}", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodDelete, "/v1/sessions/{id}/inputs/{requestId}", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/cancel", access.KeySessionWrite, "session", "path:id"),
	// Manual checkpoint compaction (change keel-checkpoint): a write on the
	// session's context, idempotent by requestId.
	resource(http.MethodPost, "/v1/sessions/{id}/compact", access.KeySessionWrite, "session", "path:id"),
	// Chat commands (change keel-plugin-commands): the outer gate checks that the
	// caller holds the key at some scope; the handler then resolves the session
	// (a foreign/missing session is 404, not a relation 403) and applies the
	// relation decision plus the command-level keys (plugin.invoke / skill.read /
	// model.invoke).
	route(http.MethodGet, "/v1/sessions/{id}/commands", ModeHeldKey, access.KeySessionRead),
	route(http.MethodPost, "/v1/sessions/{id}/commands/{name}", ModeHeldKey, access.KeySessionWrite),
	// Session checkpoint policy: the read projection is session.read; writing a
	// narrowing override is session.write (the effective policy can never exceed
	// the tenant ceiling).
	resource(http.MethodGet, "/v1/sessions/{id}/checkpoint-policy", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodPut, "/v1/sessions/{id}/checkpoint-policy", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/decisions", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/decisions", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/decisions/{decisionId}", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/decisions/{decisionId}", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/approvals", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/approvals/{decisionId}", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/team-tasks", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/files", access.KeySessionRead, "session", "path:id"),
	// The file-content read (issue #132, T4) is a session.read resource read: a
	// caller needs the relation on the named session, so a coarse tenant-level
	// file.read never reaches another session's artifact through HTTP either.
	resource(http.MethodGet, "/v1/sessions/{id}/files/{path...}", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/file-preview", access.KeySessionRead, "session", "path:id"),
	// Generated media artifacts (issue #133 PR4) are one session's layerfs reads:
	// the same session.read relation as the file reads, so a coarse media.read
	// never reaches another session's bytes. HEAD shares the GET decision; the
	// product mux registers both methods.
	resource(http.MethodGet, "/v1/sessions/{id}/artifacts/{blobRef}", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodHead, "/v1/sessions/{id}/artifacts/{blobRef}", access.KeySessionRead, "session", "path:id"),
	// The W12 product reads. Tenant-wide search is a collection read (the
	// handler filters candidates through Visible); export and deliverables are
	// one session's resource reads.
	route(http.MethodGet, "/v1/sessions/search", ModeHeldKey, access.KeySessionRead),
	resource(http.MethodGet, "/v1/sessions/{id}/export", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/deliverables", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/tasks", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodGet, "/v1/sessions/{id}/task-panel", access.KeySessionRead, "session", "path:id"),
	// Human-facing task-card writes (jixoai/keel#54). They take the dedicated
	// task.write key on the session resource, the same relation the `tasks`
	// tool checks: an editor of the session writes cards; session.write alone is
	// not enough. A foreign/missing session is the handler's 404.
	resource(http.MethodPost, "/v1/sessions/{id}/tasks", access.KeyTaskWrite, "session", "path:id"),
	resource(http.MethodPatch, "/v1/sessions/{id}/tasks/{taskId}", access.KeyTaskWrite, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/tasks/{taskId}/close", access.KeyTaskWrite, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/tasks/{taskId}/notes", access.KeyTaskWrite, "session", "path:id"),
	// The external-run projection (change keel-oar-renderer) is one session's
	// read of its external backend's records: it carries exactly the transcript's
	// visibility, so it takes the same session.read relation as the neighboring
	// session reads (task-panel/export/file-preview) and there is no new key.
	{
		Method: http.MethodGet, Pattern: "/v1/sessions/{id}/external/projection",
		Mode: ModeResourceKey, Key: access.KeySessionRead,
		ResourceType: "session", ResourceParam: "path:id",
		Note: "read-only OAR renderer projection; same session.read relation as task-panel",
	},
	resource(http.MethodPost, "/v1/sessions/{id}/subagents", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/fork", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/resume", access.KeySessionWrite, "session", "path:id"),
	// Sharing writes/reads relation tuples. session.share requires the owner
	// relation, so an editor can never re-share (widening access). Revoke is a
	// POST with a body: the matrix stays method+pattern simple.
	resource(http.MethodGet, "/v1/sessions/{id}/shares", access.KeySessionShare, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/shares", access.KeySessionShare, "session", "path:id"),
	resource(http.MethodPost, "/v1/sessions/{id}/shares/revoke", access.KeySessionShare, "session", "path:id"),
	route(http.MethodGet, "/v1/subagents", ModeHeldKey, access.KeySessionRead),
	resource(http.MethodGet, "/v1/subagents/{id}", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodPost, "/v1/subagents/{id}/cancel", access.KeySessionWrite, "session", "query:parentSessionId"),

	// --- super-agent worker writes -----------------------------------------
	// The retired board's read projections and operator writes are gone; only
	// the worker's report/ask remain (a Bot's model tools are the usual path,
	// but the HTTP seam stays for a worker host that posts directly).
	route(http.MethodPost, "/v1/superagent/tickets/{id}/report", ModeHeldKey, access.KeyTaskWrite),
	route(http.MethodPost, "/v1/superagent/tickets/{id}/ask", ModeHeldKey, access.KeyTaskWrite),

	// --- realtime voice bridge ---------------------------------------------
	resource(http.MethodGet, "/v1/realtime", access.KeySessionRead, "session", "query:session_id"),
	route(http.MethodGet, "/v1/realtime/status", ModeKey, access.KeyAppRead),

	// --- sandbox definitions (change keel-sandbox) -------------------------
	// The read surface lists the tenant's sandbox definitions. It is a tenant
	// setting, so it needs the tenant-level sandbox.read key.
	route(http.MethodGet, "/v1/sandboxes", ModeKey, access.KeySandboxRead),

	// --- devices (change keel-work-ia slice C; issue #195 Q1) --------------
	// A device is the SSH transport target. Reading the list, adding a device
	// (which records a reachability fact) and re-probing are tenant-level
	// actions; there is no per-device relation in this slice.
	route(http.MethodGet, "/v1/devices", ModeKey, access.KeyDeviceRead),
	route(http.MethodPost, "/v1/devices", ModeKey, access.KeyDeviceManage),
	route(http.MethodPost, "/v1/devices/{id}/probe", ModeKey, access.KeyDeviceManage),

	// --- external gateway sessions -----------------------------------------
	route(http.MethodPost, "/v1/external/sessions", ModeHeldKey, access.KeySessionWrite),
	route(http.MethodGet, "/v1/external/sessions", ModeHeldKey, access.KeySessionRead),
	resource(http.MethodGet, "/v1/external/sessions/{id}", access.KeySessionRead, "session", "path:id"),
	resource(http.MethodPost, "/v1/external/sessions/{id}/messages", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodPost, "/v1/external/sessions/{id}/cancel", access.KeySessionWrite, "session", "path:id"),
	resource(http.MethodPost, "/v1/external/sessions/{id}/close", access.KeySessionWrite, "session", "path:id"),
	route(http.MethodGet, "/v1/external/backends", ModeHeldKey, access.KeySessionRead),

	// --- decisions and approvals (session subresources) --------------------
	route(http.MethodPost, "/v1/decisions/ask", ModeKey, access.KeyModelInvoke),
	// Plugin approvals are plugin actions; listing them is plugin.read.
	route(http.MethodGet, "/v1/plugin-approvals/{decisionId}", ModeKey, access.KeyPluginInvoke),
	route(http.MethodPost, "/v1/plugin-approvals/{decisionId}", ModeKey, access.KeyPluginInvoke),

	// --- identity: accounts -------------------------------------------------
	route(http.MethodGet, "/v1/accounts", ModeKey, access.KeyAccountRead),
	route(http.MethodPost, "/v1/accounts", ModeKey, access.KeyAccountManage),
	route(http.MethodGet, "/v1/accounts/{id}", ModeKey, access.KeyAccountRead),
	route(http.MethodPost, "/v1/accounts/{id}/disable", ModeKey, access.KeyAccountManage),
	route(http.MethodPost, "/v1/accounts/{id}/password-reset", ModeKey, access.KeyAccountCredentialReset),
	route(http.MethodGet, "/v1/accounts/{id}/groups", ModeKey, access.KeyAccountRead),
	route(http.MethodPost, "/v1/accounts/{id}/groups", ModeKey, access.KeyAccountPermissionGrant),
	route(http.MethodDelete, "/v1/accounts/{id}/groups/{groupId}", ModeKey, access.KeyAccountPermissionGrant),
	// Account-level service credentials (change keel-account-api-keys). The
	// handler additionally requires kind=service; the key is the tenant-level
	// management authority and the path supplies the resource boundary.
	route(http.MethodGet, "/v1/accounts/{id}/keys", ModeKey, access.KeyAccountManage),
	route(http.MethodPost, "/v1/accounts/{id}/keys", ModeKey, access.KeyAccountManage),
	route(http.MethodDelete, "/v1/accounts/{id}/keys/{keyId}", ModeKey, access.KeyAccountManage),

	// --- identity: roles and profiles --------------------------------------
	// Both are tenant-level documents. Role never grants authority; Profile is
	// the Account+Role binding a Bot runs under. A profile rebind moves Bot
	// owner relations in the same store transaction.
	route(http.MethodGet, "/v1/roles", ModeKey, access.KeyRoleRead),
	route(http.MethodPost, "/v1/roles", ModeKey, access.KeyRoleManage),
	route(http.MethodGet, "/v1/roles/{id}", ModeKey, access.KeyRoleRead),
	route(http.MethodPatch, "/v1/roles/{id}", ModeKey, access.KeyRoleManage),
	route(http.MethodDelete, "/v1/roles/{id}", ModeKey, access.KeyRoleManage),
	route(http.MethodGet, "/v1/profiles", ModeKey, access.KeyProfileRead),
	route(http.MethodPost, "/v1/profiles", ModeKey, access.KeyProfileManage),
	route(http.MethodGet, "/v1/profiles/{id}", ModeKey, access.KeyProfileRead),
	route(http.MethodPatch, "/v1/profiles/{id}", ModeKey, access.KeyProfileManage),
	route(http.MethodDelete, "/v1/profiles/{id}", ModeKey, access.KeyProfileManage),

	// --- identity: permission groups ---------------------------------------
	route(http.MethodGet, "/v1/permission-groups", ModeKey, access.KeyPermissionRead),
	route(http.MethodPost, "/v1/permission-groups", ModeKey, access.KeyPermissionManage),
	route(http.MethodGet, "/v1/permission-groups/{id}", ModeKey, access.KeyPermissionRead),
	route(http.MethodPatch, "/v1/permission-groups/{id}", ModeKey, access.KeyPermissionManage),
	route(http.MethodDelete, "/v1/permission-groups/{id}", ModeKey, access.KeyPermissionManage),
	route(http.MethodPost, "/v1/permission-groups/{id}/members", ModeKey, access.KeyAccountPermissionGrant),
	route(http.MethodDelete, "/v1/permission-groups/{id}/members/{accountId}", ModeKey, access.KeyAccountPermissionGrant),
	route(http.MethodPost, "/v1/permission-groups/{id}/grants", ModeKey, access.KeyPermissionManage),
	route(http.MethodDelete, "/v1/permission-groups/{id}/grants/{key}", ModeKey, access.KeyPermissionManage),

	// --- identity: bots -----------------------------------------------------
	route(http.MethodGet, "/v1/bots", ModeHeldKey, access.KeyBotRead),
	route(http.MethodPost, "/v1/bots", ModeKey, access.KeyBotCreate),
	resource(http.MethodGet, "/v1/bots/{id}", access.KeyBotRead, "bot", "path:id"),
	resource(http.MethodPatch, "/v1/bots/{id}", access.KeyBotManage, "bot", "path:id"),
	resource(http.MethodPost, "/v1/bots/{id}/archive", access.KeyBotManage, "bot", "path:id"),
	resource(http.MethodPost, "/v1/bots/{id}/invoke", access.KeyBotInvoke, "bot", "path:id"),
	resource(http.MethodGet, "/v1/bots/{id}/keys", access.KeyBotManage, "bot", "path:id"),
	resource(http.MethodPost, "/v1/bots/{id}/keys", access.KeyBotManage, "bot", "path:id"),
	resource(http.MethodDelete, "/v1/bots/{id}/keys/{keyId}", access.KeyBotManage, "bot", "path:id"),
	resource(http.MethodGet, "/v1/bots/{id}/shares", access.KeyBotManage, "bot", "path:id"),
	resource(http.MethodPost, "/v1/bots/{id}/shares", access.KeyBotManage, "bot", "path:id"),
	resource(http.MethodPost, "/v1/bots/{id}/shares/revoke", access.KeyBotManage, "bot", "path:id"),

	// --- identity: team bots -------------------------------------------------
	route(http.MethodGet, "/v1/team-bots", ModeHeldKey, access.KeyTeamBotRead),
	route(http.MethodPost, "/v1/team-bots", ModeHeldKey, access.KeyTeamBotManage),
	resource(http.MethodGet, "/v1/team-bots/{id}", access.KeyTeamBotRead, "team_bot", "path:id"),
	resource(http.MethodPatch, "/v1/team-bots/{id}", access.KeyTeamBotManage, "team_bot", "path:id"),
	resource(http.MethodPost, "/v1/team-bots/{id}/archive", access.KeyTeamBotManage, "team_bot", "path:id"),
	resource(http.MethodPost, "/v1/team-bots/{id}/roster", access.KeyTeamBotManage, "team_bot", "path:id"),
	resource(http.MethodPost, "/v1/team-bots/{id}/start", access.KeyTeamBotManage, "team_bot", "path:id"),
	resource(http.MethodGet, "/v1/team-bots/{id}/shares", access.KeyTeamBotManage, "team_bot", "path:id"),
	resource(http.MethodPost, "/v1/team-bots/{id}/shares", access.KeyTeamBotManage, "team_bot", "path:id"),
	resource(http.MethodPost, "/v1/team-bots/{id}/shares/revoke", access.KeyTeamBotManage, "team_bot", "path:id"),

	// --- audit trail ---------------------------------------------------------
	// The ledger is tenant-global (no relation tuples). The handler additionally
	// checks ?tenantId=: another tenant requires the deployment super admin.
	route(http.MethodGet, "/v1/audit/events", ModeKey, access.KeyAuditRead),
	route(http.MethodGet, "/v1/audit/events/{id}", ModeKey, access.KeyAuditRead),

	// --- triggers ------------------------------------------------------------
	// Triggers are tenant-global runtime registrations with no relation tuples.
	// The key must reach tenant scope and the handler filters by tenant.
	route(http.MethodGet, "/v1/triggers", ModeTenantKey, access.KeyTriggerRead),
	route(http.MethodPost, "/v1/triggers", ModeTenantKey, access.KeyTriggerManage),
	route(http.MethodGet, "/v1/triggers/{id}", ModeTenantKey, access.KeyTriggerRead),
	route(http.MethodPatch, "/v1/triggers/{id}", ModeTenantKey, access.KeyTriggerManage),
	route(http.MethodDelete, "/v1/triggers/{id}", ModeTenantKey, access.KeyTriggerManage),
	route(http.MethodPost, "/v1/triggers/{id}/fire", ModeTenantKey, access.KeyTriggerManage),

	// --- settings: models, providers and secrets ---------------------------
	route(http.MethodGet, "/v1/providers", ModeKey, access.KeyModelRead),
	route(http.MethodPost, "/v1/providers/{id}/test", ModeKey, access.KeyModelConfigure),
	route(http.MethodGet, "/v1/models", ModeKey, access.KeyModelRead),
	route(http.MethodGet, "/v1/settings/models", ModeKey, access.KeyModelRead),
	route(http.MethodPut, "/v1/settings/models", ModeKey, access.KeyModelConfigure),
	route(http.MethodDelete, "/v1/settings/models", ModeKey, access.KeyModelConfigure),
	route(http.MethodGet, "/v1/settings/secrets", ModeKey, access.KeySecretReadMetadata),
	route(http.MethodPut, "/v1/settings/secrets/{name}", ModeKey, access.KeySecretWrite),
	route(http.MethodDelete, "/v1/settings/secrets/{name}", ModeKey, access.KeySecretWrite),
	// The provider editor's direct-entry path stores the value in the same tenant
	// secret store as PUT /v1/settings/secrets/{name} (the models document is
	// saved separately), so it carries the secret-write authority rather than the
	// model-configure one.
	route(http.MethodPut, "/v1/settings/providers/{id}/credential", ModeKey, access.KeySecretWrite),

	// --- settings: self-update ------------------------------------------------
	// Local product only: the host wires the update service for `keel start`
	// and local-only serve; a multi-tenant deployment answers 501. The manage
	// key replaces the running binary, so a read key never authorizes it.
	route(http.MethodGet, "/v1/settings/update", ModeKey, access.KeyUpdateRead),
	route(http.MethodGet, "/v1/settings/update/progress", ModeKey, access.KeyUpdateRead),
	route(http.MethodPost, "/v1/settings/update/check", ModeKey, access.KeyUpdateRead),
	route(http.MethodPost, "/v1/settings/update/apply", ModeKey, access.KeyUpdateManage),
	route(http.MethodPut, "/v1/settings/update/settings", ModeKey, access.KeyUpdateManage),

	// --- settings: skills ----------------------------------------------------
	route(http.MethodGet, "/v1/settings/skills", ModeKey, access.KeySkillRead),
	route(http.MethodPost, "/v1/settings/skills", ModeKey, access.KeySkillManage),
	route(http.MethodGet, "/v1/settings/skills/sources", ModeKey, access.KeySkillRead),
	route(http.MethodPost, "/v1/settings/skills/sources", ModeKey, access.KeySkillManage),
	route(http.MethodDelete, "/v1/settings/skills/sources/{id}", ModeKey, access.KeySkillManage),
	route(http.MethodGet, "/v1/settings/skills/{name}", ModeKey, access.KeySkillRead),
	route(http.MethodDelete, "/v1/settings/skills/{name}", ModeKey, access.KeySkillManage),
	route(http.MethodPost, "/v1/settings/skills/{name}/update", ModeKey, access.KeySkillManage),
	route(http.MethodPost, "/v1/settings/skills/{name}/pin", ModeKey, access.KeySkillManage),
	route(http.MethodPost, "/v1/settings/skills/{name}/unpin", ModeKey, access.KeySkillManage),

	// --- plugins -------------------------------------------------------------
	route(http.MethodGet, "/v1/plugins", ModeKey, access.KeyPluginRead),
	route(http.MethodGet, "/v1/plugins/audit", ModeKey, access.KeyAuditRead),
	route(http.MethodGet, "/v1/settings/plugins", ModeKey, access.KeyPluginRead),
	route(http.MethodPost, "/v1/plugins/install", ModeKey, access.KeyPluginLifecycleInstall),
	route(http.MethodPost, "/v1/plugins/{id}/enable", ModeKey, access.KeyPluginLifecycleEnable),
	route(http.MethodPost, "/v1/plugins/{id}/disable", ModeKey, access.KeyPluginLifecycleDisable),
	route(http.MethodPost, "/v1/plugins/{id}/uninstall", ModeKey, access.KeyPluginLifecycleUninstall),
	route(http.MethodPost, "/v1/plugins/{id}/purge-data", ModeKey, access.KeyPluginLifecycleUninstall),
	// An update replaces the installed code; the install authority is the closest
	// registry key (there is no coarse plugin.write).
	route(http.MethodPost, "/v1/plugins/{id}/update", ModeKey, access.KeyPluginLifecycleInstall),
	route(http.MethodGet, "/v1/plugins/{id}/bridge/state", ModeKey, access.KeyPluginRead),
	route(http.MethodGet, "/v1/plugins/{id}/bridge/subscribe", ModeKey, access.KeyPluginRead),
	// Telemetry status is a plugin read: it exposes the optional exporter's
	// bounded state, never a header value or a record payload.
	route(http.MethodGet, "/v1/telemetry/status", ModeKey, access.KeyPluginRead),
	route(http.MethodGet, "/v1/plugins/{id}/bridge/approvals/{decisionId}", ModeKey, access.KeyPluginInvoke),
	route(http.MethodPost, "/v1/plugins/{id}/bridge/call", ModeKey, access.KeyPluginInvoke),
	route(http.MethodPost, "/v1/plugins/{id}/bridge/approve", ModeKey, access.KeyPluginInvoke),
	route(http.MethodPost, "/v1/plugins/{id}/bridge/approvals/{decisionId}", ModeKey, access.KeyPluginInvoke),
	// Durable plugin actions (change keel-plugin-runtime). Enqueue/resolve carry
	// the high-risk plugin.invoke key (the owner-level action authority); the
	// task store is tenant-scoped. Status is a plugin read.
	route(http.MethodPost, "/v1/plugins/{id}/actions", ModeKey, access.KeyPluginInvoke),
	route(http.MethodGet, "/v1/plugin-actions/{task}", ModeKey, access.KeyPluginRead),
	route(http.MethodPost, "/v1/plugin-actions/{task}/resolve", ModeKey, access.KeyPluginInvoke),

	// --- MCP servers and apps ------------------------------------------------
	route(http.MethodGet, "/v1/mcp/servers", ModeKey, access.KeyMCPRead),
	route(http.MethodGet, "/v1/mcp/apps", ModeKey, access.KeyMCPRead),
	route(http.MethodGet, "/v1/mcp/apps/audit", ModeKey, access.KeyAuditRead),
	route(http.MethodPost, "/v1/mcp/apps/audit", ModeKey, access.KeyMCPUse),
	route(http.MethodGet, "/v1/mcp/apps/{appId}/view", ModeKey, access.KeyMCPRead),
	route(http.MethodPost, "/v1/mcp/apps/{appId}/tools/call", ModeKey, access.KeyMCPUse),
	route(http.MethodPost, "/v1/mcp/apps/{appId}/resources/read", ModeKey, access.KeyMCPUse),
	route(http.MethodPost, "/v1/mcp/apps/{appId}/ui/message", ModeKey, access.KeyMCPUse),
	route(http.MethodPost, "/v1/mcp/apps/{appId}/ui/open-link", ModeKey, access.KeyMCPUse),
	route(http.MethodPost, "/v1/mcp/apps/{appId}/context", ModeKey, access.KeyMCPUse),

	// --- notifications -------------------------------------------------------
	// The key is tenant-level; the handler narrows the list to sessions the
	// caller may read (and ack to sessions the caller may write).
	route(http.MethodGet, "/v1/notifications", ModeKey, access.KeyNotificationRead),
	route(http.MethodPost, "/v1/notifications/{id}/ack", ModeKey, access.KeyNotificationWrite),

	// --- files ---------------------------------------------------------------
	route(http.MethodPost, "/v1/files", ModeKey, access.KeyFileWrite),
	route(http.MethodGet, "/v1/files/{id}/meta", ModeKey, access.KeyFileRead),
	route(http.MethodGet, "/v1/files/{id}/thumbnail", ModeKey, access.KeyFileRead),
	route(http.MethodGet, "/v1/files/{id}", ModeKey, access.KeyFileRead),
	// The attachment projection is message-scoped: reading it is reading the
	// session's committed message, so it requires session.read on that session
	// (and the blob read is tenant-predicated).
	resource(http.MethodGet, "/v1/sessions/{id}/attachments/{fileId}/part", access.KeySessionRead, "session", "path:id"),

	// --- media gateway -------------------------------------------------------
	route(http.MethodGet, "/v1/media/capabilities", ModeKey, access.KeyMediaRead),
	route(http.MethodPost, "/v1/media/images/generate", ModeKey, access.KeyMediaInvoke),
	route(http.MethodPost, "/v1/media/images/edit", ModeKey, access.KeyMediaInvoke),
	route(http.MethodPost, "/v1/media/decision", ModeKey, access.KeyMediaInvoke),
	route(http.MethodPost, "/v1/media/llm/chat", ModeKey, access.KeyMediaInvoke),
	route(http.MethodPost, "/v1/media/audio/speech", ModeKey, access.KeyMediaInvoke),
	route(http.MethodPost, "/v1/media/audio/transcriptions", ModeKey, access.KeyMediaInvoke),

	// --- application discovery and quota ------------------------------------
	route(http.MethodGet, "/v1/capabilities", ModeKey, access.KeyAppRead),
	route(http.MethodGet, "/v1/quota", ModeKey, access.KeyAppRead),
	// The identity invalidation stream: the same tenant-level discovery key as
	// capabilities. Facts are projection names and times, scoped by the hub to
	// the caller's tenant.
	route(http.MethodGet, "/v1/identity/events", ModeKey, access.KeyAppRead),
	// The model reference table lookup (change keel-model-taxonomy): a read of
	// a compiled-in, repo-maintained catalog with no tenant data, so it carries
	// the same key as the registry it sits beside. Declared here (after the
	// cited block) so no locked source line moves.
	route(http.MethodGet, "/v1/models/reference", ModeKey, access.KeyModelRead),
}

// freezeGuardedRoutes is the explicit coverage declaration for session
// content/execution writes (change keel-session-freeze). A route appears here
// exactly when its handler calls sessionstate.RequireWritable. Archive, share,
// freeze/unfreeze, project membership and pin routes are metadata actions and
// deliberately do not appear. The coverage test fails when a session.write or
// task.write resource route is added without a declaration here.
var freezeGuardedRoutes = map[string]bool{
	"POST /v1/sessions/{id}/events":                 true,
	"POST /v1/sessions/{id}/input":                  true,
	"POST /v1/sessions/{id}/retry":                  true,
	"POST /v1/sessions/{id}/run":                    true,
	"PATCH /v1/sessions/{id}/inputs/{requestId}":    true,
	"DELETE /v1/sessions/{id}/inputs/{requestId}":   true,
	"POST /v1/sessions/{id}/cancel":                 true,
	"POST /v1/sessions/{id}/compact":                true,
	"POST /v1/sessions/{id}/commands/{name}":        true,
	"PUT /v1/sessions/{id}/checkpoint-policy":       true,
	"POST /v1/sessions/{id}/decisions":              true,
	"POST /v1/sessions/{id}/decisions/{decisionId}": true,
	"POST /v1/sessions/{id}/tasks":                  true,
	"PATCH /v1/sessions/{id}/tasks/{taskId}":        true,
	"POST /v1/sessions/{id}/tasks/{taskId}/close":   true,
	"POST /v1/sessions/{id}/tasks/{taskId}/notes":   true,
	"POST /v1/sessions/{id}/subagents":              true,
	"POST /v1/sessions/{id}/fork":                   true,
	"POST /v1/sessions/{id}/resume":                 true,
	"POST /v1/subagents/{id}/cancel":                true,
	"POST /v1/external/sessions/{id}/messages":      true,
	"POST /v1/external/sessions/{id}/cancel":        true,
	"POST /v1/external/sessions/{id}/close":         true,
}

func init() {
	for i := range rules {
		if freezeGuardedRoutes[rules[i].Method+" "+rules[i].Pattern] {
			rules[i].FreezeGuarded = true
		}
	}
}

// checkFreezeGuardRules fails the matrix when a session write route lacks its
// guard declaration. It runs from CheckRoutes, so a new write route cannot be
// registered without making the coverage decision explicit.
func checkFreezeGuardRules(ruleList []Rule) error {
	declared := make(map[string]bool, len(freezeGuardedRoutes))
	for route := range freezeGuardedRoutes {
		declared[route] = true
	}
	for _, rule := range ruleList {
		route := rule.Method + " " + rule.Pattern
		if rule.FreezeGuarded {
			delete(declared, route)
		}
		isSessionWrite := rule.Key == access.KeySessionWrite &&
			rule.Method+" "+rule.Pattern != "POST /v1/sessions" &&
			rule.Method+" "+rule.Pattern != "POST /v1/external/sessions"
		isSessionTaskWrite := rule.Key == access.KeyTaskWrite && rule.ResourceType == "session"
		if (isSessionWrite || isSessionTaskWrite) && !rule.FreezeGuarded {
			return fmt.Errorf("accessgate: %s writes session content but has no freeze-guard declaration", route)
		}
	}
	for route := range declared {
		return fmt.Errorf("accessgate: freeze-guard declaration %s has no route", route)
	}
	return nil
}

// AuthRoutes returns the A2 auth patterns the host mounts outside the runtime
// server. They are public by design and included in the startup coverage check.
func AuthRoutes() []string {
	return []string{
		"POST /v1/auth/login",
		"POST /v1/auth/logout",
		"GET /v1/auth/session",
		"POST /v1/auth/local-session",
		"POST /v1/auth/password",
		"POST /v1/auth/bootstrap",
		"POST /v1/auth/webticket",
	}
}

// AllRules returns a copy of the matrix sorted for review.
func AllRules() []Rule {
	out := append([]Rule(nil), rules...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pattern != out[j].Pattern {
			return out[i].Pattern < out[j].Pattern
		}
		return out[i].Method < out[j].Method
	})
	return out
}
