// Package harnessapi is the product-layer HarnessAPI (keel-agent): the /v1 surface
// an AI UI (web or TUI) consumes.
//
// It is mounted next to the runtime's existing HTTP edge (internal/httpapi) on
// the same server, so a browser never needs CORS and the SSE endpoint keeps its
// single transport. The package owns:
//
//   - session listing (keyset pagination) and cancellation;
//   - approval decisions (open/answer/wait, idempotent, durable rows);
//   - the token-level partial transport (?partials=1), wired into the runtime's
//     SSE handler through a narrow seam;
//   - capability discovery and the extension query/control plane
//     (plugins/triggers/sub-agents), including the plugin lifecycle surface
//     (internal/harnessapi/plugins.go: inventory, install, enable/disable/
//     uninstall/update, audit);
//   - the settings surface (internal/harnessapi/settings.go): the tenant model
//     configuration write path, secret storage and the plugin inventory —
//     separate from the workspace, mounted under /v1/settings/.
//
// Authentication is NOT implemented here: it is a service-layer concern
// (cmd/keel's cookie/passphrase middleware). This package reads the
// X-Tenant-ID the middleware (or an authenticated API client) supplies, exactly
// like the kernel does. The kernel never learns about cookies, passwords or the
// HarnessAPI's version.
package harnessapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/approval"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/collab"
	"github.com/jixoai/keel/internal/device"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/pluginassembly"
	"github.com/jixoai/keel/internal/routemux"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/tasklog"
	"github.com/jixoai/keel/internal/telemetry"
)

// Version is the HarnessAPI service version reported by /v1/capabilities.
const Version = "keel-agent/0.1.0"

// APIVersion is the URL prefix contract. New capabilities are additive; a
// breaking shape change would need /v2.
const APIVersion = "v1"

// ErrSessionNotFound is the honest 404 of the product API: the session does not
// exist for this tenant (a foreign tenant's session answers the same way).
var ErrSessionNotFound = errors.New("harnessapi: session not found")

// ErrExternalSession reports that the session is owned by an external backend:
// it has no native run to cancel (409).
var ErrExternalSession = errors.New("harnessapi: session is owned by an external backend")

// ErrSessionConflict reports a session state that refuses the write (for
// example an archived session). The native input path already maps it to 409;
// the MCP bridge uses this sentinel so the shared commit refusal is not a 502.
var ErrSessionConflict = errors.New("harnessapi: session state does not allow this operation")

// CancelFunc cancels the session's active run. The adapter lives in the hosting
// process (cmd/keel) because it needs the run seam and the session check.
type CancelFunc func(ctx context.Context, tenantID, sessionID uuid.UUID) (harnessext.CancelResult, error)

// StopRenewalsFunc is the durable-stop completion seam. After a stop's durable
// transaction succeeds, the server calls it once per unique in-scope session id
// (targets plus terminal-target scope sessions) so the hosting process stops
// transient session resources (for example a pending BrowserPort needs_human
// lease renewal). The adapter lives in the hosting process (cmd/keel); nil is
// a no-op. A request that fails before the stop transaction (conflict, scope
// mismatch, missing request id, 404) or a no-Run no-op never calls it.
type StopRenewalsFunc func(tenantID, sessionID string)

// RunStopService is the durable stop-batch seam behind the stop routes.
// *store.Store implements it. GetRunRecord resolves a run route's session
// before authorization; BeginStop is the one transactional target mutation.
type RunStopService interface {
	BeginStop(ctx context.Context, req store.BeginStopRequest) (store.StopResult, error)
	GetRunRecord(ctx context.Context, tenantID, runID uuid.UUID) (store.RunRecord, error)
}

// ParentResolver supplies the parent session of a sub-agent session (the
// in-process registry of the sub-agent runner).
type ParentResolver interface {
	ParentOf(sessionID uuid.UUID) (string, bool)
}

// TeamTaskLister reads the member task cards linked to a captain session. It
// is a read-only projection over task_cards: the cards themselves live in the
// child sessions' ledgers, linked by parentTaskId. Nil answers 503.
type TeamTaskLister interface {
	ListTeamTasks(ctx context.Context, tenantID, sessionID uuid.UUID, limit int, after string) (tasklog.CardPage, error)
}

// Config wires the product API.
type Config struct {
	// Sessions lists sessions (SQLite-backed in production, a fake in tests).
	// Nil answers 503 on the list endpoint.
	Sessions SessionLister
	// TeamTasks reads the member task cards linked to a captain session
	// (GET /v1/sessions/{id}/team-tasks). It is a read-only projection; nil
	// answers 503 and the capability is reported false.
	TeamTasks TeamTaskLister
	// BoardAvailable reports whether this deployment serves the task board
	// (/v1/board*). Nil reports the capability false. The host passes a closure
	// because the tenant-level switch is read per request; an explicit
	// [modules.board] enabled = false or a document's board.enabled = false must
	// hide the client's board entry instead of opening a page that can only say
	// "disabled" (issue #146). This is a deployment fact, not a grant:
	// board.read still gates the content.
	BoardAvailable func(context.Context) bool
	// Cancel stops a session's active run. Nil answers 501 on the internal
	// archive seam; the product stop routes use Stops instead.
	Cancel CancelFunc
	// Stops is the durable stop-batch engine behind /v1/{sessions,runs,tenants}
	// /stop. Nil answers 503 on those routes (the deployment has no lifecycle
	// stop store).
	Stops RunStopService
	// StopLocal optionally cancels/waits the exact local attempt a stop target
	// names. Nil means every target is treated as remote: 202 without waiting.
	StopLocal harnessext.LocalAttemptStopper
	// StopRenewals notifies the hosting process after a durable stop settled a
	// session scope, once per unique session id (targets, terminal-target scope
	// sessions and subagent cancels included). Nil is a no-op. It is called only
	// after BeginStop succeeded with targets or terminal Runs in scope.
	StopRenewals StopRenewalsFunc
	// CompactSession runs one manual checkpoint compaction
	// (POST /v1/sessions/{id}/compact). The adapter lives in the hosting process
	// because it needs the live runner, the provider stream and the kernel
	// lease. Nil answers 501: the route exists, but the deployment has no
	// compaction seam wired.
	CompactSession CompactSessionFunc
	// CheckpointPolicies is the session checkpoint policy read/write surface
	// (GET/PUT /v1/sessions/{id}/checkpoint-policy). Nil answers 501: the routes
	// exist, but the deployment has no policy store wired.
	CheckpointPolicies SessionCheckpointPolicyService
	// Decisions is the approval primitive. Nil answers 503.
	Decisions *harnessext.DecisionBroker
	// Approvals records and reads approval provenance (who answered, over which
	// channel, validated/escape). Nil keeps the decision routes as they are and
	// omits provenance from their answers.
	Approvals *approval.Service
	// Notifications is the durable notification primitive behind the notify
	// tool and the /v1/notifications routes. Nil answers 503 there.
	Notifications *notify.Service
	// VAPID is the deployment's public Web Push identity presentation
	// (GET /v1/notifications/vapid). It exposes the public key and subject only:
	// the private key has no accessor. Nil (or an unconfigured identity) answers
	// 503 push_unconfigured, which is a deployment fact rather than
	// "not implemented".
	VAPID VAPIDPublicKeySource
	// Partials is the in-process partial hub (non-persistent bypass). Nil makes
	// ?partials=1 a no-op (the flag is then reported false by capabilities).
	Partials *harnessext.PartialHub
	// Sandboxes is the tenant read surface for sandbox definitions (change
	// keel-sandbox). Nil answers 501 and reports the capability false.
	Sandboxes SandboxLister
	// SandboxRunner executes one sandbox command (POST
	// /v1/sandboxes/{ref}/runs), the HTTP/operator surface beside the model
	// tool. Nil answers 501 there; the route is gated by sandbox.run.
	SandboxRunner SandboxRunner
	// SandboxHostCommands reports whether this deployment mapped host command
	// capabilities into the sandbox catalog. It is a deployment fact, not a
	// grant: the route still needs sandbox.run.
	SandboxHostCommands bool
	// GuardianAnswers is the owner gate for HTTP answers to server-owned
	// sandbox guardian decisions. The route's session.write gate is not enough:
	// a team/machine principal holding session.write must not approve. Nil
	// refuses guardian answers (fail closed); ordinary decisions are unaffected.
	GuardianAnswers GuardianAnswerGate
	// Devices is the device row surface behind /v1/devices (change keel-work-ia
	// slice C, issue #195 Q1). Nil answers 501 there: a deployment without
	// device storage must not pretend it can hold a device.
	Devices DeviceStore
	// PermissionPolicies is the store seam behind /v1/permission-policies
	// (change keel-bash-host-exec, #621; Slice S1). Nil answers 503 there: a
	// deployment without the policy table must not pretend it has none or allow
	// everything.
	PermissionPolicies PermissionPolicyStore
	// PolicyExecutableRoots are the deployment's host executable roots used to
	// validate policy `executable` selectors and to enumerate the resolvable
	// names the loosening comparison covers. Nil refuses executable selectors.
	PolicyExecutableRoots []string
	// PolicyForbiddenRoots are the deployment's forbidden roots for executable
	// containment (the same list the sandbox catalog uses).
	PolicyForbiddenRoots []string
	// DeviceProber is the reachability seam `keel device add` runs by default.
	// Nil uses device.DefaultProber (a real SSH handshake); a test substitutes a
	// recording fake to prove the default path probes. It is never nil in
	// production, so a skipped probe is always an explicit choice.
	DeviceProber device.Prober
	// SandboxHostDevices reports whether this deployment can map host
	// directories (configured roots AND platform support). It is a deployment
	// fact, never a guess: the settings page uses it to explain why a host
	// sandbox cannot be created here.
	SandboxHostDevices bool
	// Plugins is the assembled extension runtime. Nil answers 503 on
	// GET /v1/plugins.
	Plugins *harnessext.Runtime
	// PluginManager is the plugin lifecycle surface (inventory, install,
	// enable/disable/uninstall/update, audit). When set, GET /v1/plugins answers
	// the managed inventory; when nil, it answers the assembled snapshot (a host
	// that only compiles plugins in) and the write routes answer 503.
	PluginManager PluginManager
	// Storage is the mount/binding topology surface behind /v1/storage/*. It is
	// super-admin only: where the database lives is deployment infrastructure,
	// not a tenant setting. Nil answers 503 and reports the capability false.
	Storage StorageService
	// StorageEvents is the optional realtime half of the storage seam behind
	// GET /v1/storage/events (SSE). Nil keeps the reads working and answers 503
	// with storage_events_unavailable; the storage.events capability bit reports
	// the same condition.
	StorageEvents StorageEventSource
	// StorageEventsHeartbeat is the SSE keepalive interval for
	// GET /v1/storage/events. Zero uses 15s.
	StorageEventsHeartbeat time.Duration
	// PluginAuditWriter records audit rows for lifecycle writes that never
	// reached the plugin manager (approval refusals). Nil logs the refusal
	// instead: the action is refused either way, but only a wired writer makes
	// it queryable through GET /v1/plugins/audit as `refused`.
	PluginAuditWriter PluginAuditWriter
	// PluginTools is the plugin UI bridge's tool invocation seam: calling a tool
	// the plugin declared. Nil answers 501 on bridge calls.
	PluginTools PluginToolInvoker
	// PluginActions is the durable action task surface (enqueue/status/resolve)
	// for static process plugins. Nil answers 503 on the action routes and
	// reports plugins.actions=false.
	PluginActions PluginActionService
	// StaticPlugins reports the configured process-plugin assembly (readiness,
	// supervisor state and declared capabilities). Nil omits the block from
	// GET /v1/plugins and reports plugins.static=false. Capabilities of a
	// non-ready plugin are reported but never advertised as available.
	StaticPlugins func() []pluginassembly.Status
	// Telemetry is the process-level PI telemetry hub behind
	// GET /v1/telemetry/status. Nil answers 503 and reports the capability false.
	Telemetry *telemetry.Hub
	// TelemetryApproval renders the sanitized telemetry configuration for the
	// keel.telemetry enable approval (exporter, signals, endpoint host, sample
	// ratio, header names). It must never include a header value. Nil omits the
	// lines from the question.
	TelemetryApproval func() []string
	// Theme is the host theme token document pushed to plugin UIs through the
	// bridge state verb ("宿主把主题令牌下发给插件 UI"). It reads theme.json
	// (copied from web/theme.solid-glass.json; web/theme.json is rollback-only); nil omits it.
	Theme json.RawMessage
	// Triggers is the trigger engine. Nil answers 503 on the trigger routes.
	Triggers *harnessext.TriggerEngine
	// Subagents is the sub-agent runner. Nil answers 503 on the sub-agent
	// routes.
	Subagents *harnessext.SubagentRunner
	// SubagentLinks is the durable spawn-link projection (parent/depth/mode).
	// The runner registry is a warm index only: after a restart this seam is
	// what the tree/status reads have. Nil keeps the registry-only behavior.
	SubagentLinks SubagentLinkReader
	// CollabModes projects the deployment's registered collaboration modes
	// (change keel-collab-core). It is read-only: disabled modes stay in the
	// answer with enabled=false so a client can still show existing work.
	// Nil omits the block and reports collab.modes=false.
	CollabModes func() []collab.ModeView
	// Superagent is the super-agent queue's board/inbox plus the worker and
	// operator write loop (change keel-collab-superagent). Nil answers 503 on
	// every route and reports superagent.board=false.
	Superagent SuperagentService
	// Hooks is the hook bus (detailed subscription stats on GET /v1/plugins).
	Hooks *harnessext.HookBus
	// Parents optionally resolves sub-agent parent links; defaults to Subagents.
	Parents ParentResolver
	// Models, when set, exposes the resolved provider configuration as the
	// settings/registry projection (GET /v1/providers, GET /v1/models). The
	// implementation lives in the hosting process, so this package never
	// depends on the service assembly. Nil answers 501 on both endpoints.
	Models ModelCatalog
	// ModelsLive, when set, resolves the model catalog of the current runtime
	// generation per request instead of once at boot, so a settings write is
	// visible to the next /v1/providers and /v1/models call without a restart. A
	// nil result (the current generation carries no provider configuration at
	// all) keeps the 501 answer Models: nil gives.
	ModelsLive func() ModelCatalog
	// ModelSettingsStore and ModelSettingsRuntime are the model settings write
	// path (GET/PUT/DELETE /v1/settings/models): the override store and the live
	// runtime that validates and applies it. Both must be set for the routes to
	// be live; either nil answers 501.
	ModelSettingsStore   ModelSettingsStore
	ModelSettingsRuntime ModelSettingsRuntime
	// ModelSettingsApplied, when set, runs after a models write or reset has
	// been stored and applied to the runtime. The hosting process uses it to
	// converge identity rows that mirror the tenant default model (the seeded
	// Owner Bot's zero-config placeholder) onto the model now serving, without
	// requiring a restart. It is best-effort: the hook has no error return and
	// a failure inside it is logged by the host; the settings write's stored
	// revision and applied generation are never affected.
	ModelSettingsApplied func(ctx context.Context, tenantID uuid.UUID)
	// ModelCatalogStatus, when set, reports the models.csv catalog refresh
	// status (GET /v1/models/catalog/status). Nil reports the embedded catalog.
	ModelCatalogStatus func() ModelCatalogRefreshStatus
	// ProviderProber powers POST /v1/providers/{id}/test: one minimal upstream
	// request through the server's own credential resolution. It is optional;
	// nil answers 501. The probe never mutates configuration and never returns a
	// credential value.
	ProviderProber ProviderProber
	// ProviderReferences is the registry read behind provider deletion
	// protection: the agents/teams whose model bindings name a provider the
	// write would remove. Nil skips the check (a deployment without the
	// agent/team registry).
	ProviderReferences ProviderReferences
	// SecretStore is the tenant secret storage (GET/PUT/DELETE
	// /v1/settings/secrets). Nil means this deployment has no secret storage:
	// the list reports unavailable with SecretStoreReason and writes answer 503.
	SecretStore SecretStore
	// SecretStoreReason explains a missing secret store to an operator. It is
	// rendered verbatim and must never contain a value.
	SecretStoreReason string
	// ConfigFileStatus, when set, reports the active config.toml file version,
	// hash and rotation facts on GET /v1/capabilities. It describes the file
	// (and its capture setting), not the run's loadout-derived configHash:
	// AnchorEventSeq is 0 until a rotation event anchors the file. Nil function
	// or nil result omits the block (a deployment without the file loader).
	ConfigFileStatus func() *ConfigFileCapabilities
	// Skills is the tenant-scoped skill library behind /v1/settings/skills and
	// the `skills` aggregate tool's manage/sources actions. Nil answers 501 on
	// the settings routes (the tool keeps its constant name).
	Skills SkillLibrary
	// Updates is the local self-update state machine behind
	// /v1/settings/update. The host wires it only for a local product
	// (`keel start` or a local-only `keel serve`); nil answers 501 so a
	// multi-tenant deployment never lets a tenant replace the host binary.
	Updates UpdateService
	// SessionFiles lists the open session's file manifest for the composer's
	// `$` file group. It is also the one projection behind
	// GET /v1/sessions/{id}/deliverables: a deliverable is a manifest row, not
	// a second file truth. Nil omits the group and the delivery read.
	SessionFiles SessionFileLister
	// SessionTasks lists the session's task cards for the composer's `$` task
	// group. Nil omits the group from the capability answer.
	SessionTasks SessionTaskLister
	// SessionSearch is the bounded transcript/session search behind
	// GET /v1/sessions/search. Nil answers 501 and reports the capability false
	// (a missing access surface is the separate 503 path).
	SessionSearch SessionSearcher
	// ExternalSessions reads the session's external marks (state_owner,
	// external_ref) for GET /v1/sessions/{id}/external/projection (change
	// keel-oar-renderer). Nil answers 501 oar_not_wired: without the marks there
	// is no journal handle to read.
	ExternalSessions SessionExternalReader
	// OARJournalDir is the directory of the OAR record journals
	// (session-<ref>.ndjson). Empty answers 501 oar_not_wired on the projection
	// route: a deployment without OAR must not serve an empty projection as if
	// the capability were present.
	OARJournalDir string
	// SessionExport is the bounded transcript export behind
	// GET /v1/sessions/{id}/export. Nil answers 501 and reports the capability
	// false (a missing access surface is the separate 503 path). It never dumps
	// a whole session: every page carries a row and byte bound.
	SessionExport SessionExporter
	// TaskPanel is the panel's read of one session's task memory (tree, member
	// cards, attachment references, event stream). It is a projection over
	// task_cards/task_events; nil answers 503 on GET
	// /v1/sessions/{id}/task-panel and reports the capability false.
	TaskPanel TaskPanelLister
	// TaskWrites is the human-facing task write seam (jixoai/keel#54): create,
	// update, close and note a card through the same task log the tools use.
	// Nil answers 501 (not_wired) on the four write routes and reports
	// task.write=false.
	TaskWrites TaskWriter
	// FilePreview is the panel's resource preview: the session file manifest's
	// bounded read. Nil omits GET /v1/sessions/{id}/file-preview.
	FilePreview SessionFileReader
	// SessionArtifacts is the layerfs-backed read of one generated media
	// artifact (issue #133 PR4): GET/HEAD
	// /v1/sessions/{id}/artifacts/{sha256:<hex>}. The implementation checks the
	// session's retention reference and returns the adapter-declared MIME; nil
	// answers 501 and the capability flag is false.
	SessionArtifacts SessionArtifactReader
	// SessionExists validates that a session belongs to the tenant before a
	// product endpoint writes to it (a decision opened on a missing session
	// would be an orphan row). Nil skips the check (tests without a store).
	SessionExists func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error)
	// ArchiveSession backs DELETE /v1/sessions/{id}: a soft delete that takes
	// the session out of the list while its event ledger stays (usage/audit
	// truth is never deleted). It reports false for a missing or foreign
	// session, which the route answers 404. Nil answers 503.
	ArchiveSession func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error)
	// SessionStore is the durable session state behind the shared write guard
	// (change keel-session-freeze). Every content/execution write goes through
	// sessionstate.RequireWritable with this store; freeze/unfreeze read and
	// write their durable record here too. Nil keeps legacy test behavior on
	// write routes (SessionExists still applies), and answers 503 on the freeze
	// endpoints.
	SessionStore *store.Store
	// RunStatus optionally overrides the durable run status (a cancelled run
	// settles as failed in the kernel policy table; the product snapshot
	// remembers the cancellation).
	RunStatus func(tenantID, sessionID uuid.UUID) (string, bool)
	// CommandStore is the durable command invocation state machine behind
	// POST /v1/sessions/{id}/commands/{name} (change keel-plugin-commands). Nil
	// answers 503 on execution; the catalog still renders builtin/skill entries
	// and omits plugin entries.
	CommandStore CommandInvocationStore
	// CommandPlugins is the live plugin command registry (Manager.ListCommands).
	// Nil keeps builtin/skill commands only.
	CommandPlugins CommandPluginRegistry
	// CommandTools is the plugin tool dispatch a plugin command executes
	// (Manager.InvokePluginTool). Nil makes plugin commands answer 503.
	CommandTools PluginToolInvoker
	// CommandSkills is the installed skill catalog and loader behind
	// `/skill:<name>`. Nil omits skill commands from the catalog.
	CommandSkills CommandSkills
	// SessionIdle reports whether a session has no in-flight turn or compaction.
	// Command execution requires it: a missing seam fails closed (503).
	SessionIdle SessionIdleFunc
	// CommandDecisionTimeout bounds the durable decision of a destructive
	// command (default 5 minutes; the broker caps it at 24h).
	CommandDecisionTimeout time.Duration
	// CommandWaitTimeout bounds how long a duplicate requestId waits for the
	// in-flight execution it collided with (default 30s).
	CommandWaitTimeout time.Duration
	// CommandLease bounds one execution's ownership. A live executor renews it;
	// a replay that finds an expired lease reclaims the orphaned run. Default 2m.
	CommandLease time.Duration
	// Provisioner is the tenant provisioning surface (POST /v1/admin/tenants).
	// Nil answers 501: a deployment without it has no operator path, which is a
	// configuration choice, not a bug.
	Provisioner Provisioner
	// Quota reports the tenant's limits and current usage (GET /v1/quota). Nil
	// answers 501.
	Quota QuotaReporter
	// URLFetchLimits describes the deployment's POST /v1/files/fetch budget
	// (bytes, timeout, concurrency, rate, URL length). It is a read-only facts
	// seam: nil omits the block and reports `file.fetch=false`, so a client keeps
	// its own conservative default instead of inventing numbers. cmd/keel binds
	// it to the live fetchurl.Service — the same object that enforces them.
	URLFetchLimits func() URLFetchLimits
	// AdminKey decides whether a request carries the deployment's operator key.
	// Nil means "KEEL_ADMIN_KEY only".
	AdminKey func(r *http.Request) bool
	// SubagentWaitDefault bounds the synchronous wait of a sub-agent spawn over
	// HTTP when the request does not set a budget (default 60s).
	SubagentWaitDefault time.Duration
	// MCPApps is the host's MCP Apps read model (the app catalogue and the
	// document store). Nil answers 501 on the /v1/mcp/apps* routes and reports
	// mcp.apps=false: a deployment without the registry does not serve apps.
	MCPApps MCPAppsSurface
	// MCPAppsSandboxOrigin is the configured second origin of the View sandbox
	// (KEEL_MCP_APP_ORIGIN). Empty means the capability bit is false and the
	// client stays on the opaque-origin form (spec「View 沙箱与跨端承载」).
	MCPAppsSandboxOrigin string
	// MCPAppsTheme is the host theme token document (theme.json, copied from
	// web/theme.solid-glass.json; web/theme.json is rollback-only). The app
	// catalogue maps its cssVars onto the apps standard variables for the View.
	MCPAppsTheme json.RawMessage
	// MCPEvents reports the MCP events capability (subscriptions/listen,
	// notification routing). P4 wires it; until then it is false and clients
	// use the legacy behavior.
	MCPEvents bool
	// MCPAppMetrics records app bridge frames and document fetches (P4.7). Nil
	// is a no-op; the labels are bounded by the metric set, never by session or
	// app instance.
	MCPAppMetrics MCPAppMetrics
	// MCPAppRuntime executes the app bridge's outbound calls (tools/call and
	// resources/read) against the live MCP fleet. Nil answers 501 on the proxy
	// routes: a deployment without MCP connections has nothing to proxy to.
	MCPAppRuntime MCPAppRuntime
	// MCPAppAudit is the durable app audit trail (P3.7). Nil keeps the actions
	// working with a structured-log warning; the audit read route answers 503.
	// Refusal audits are best-effort either way.
	MCPAppAudit MCPAppAuditStore
	// MCPAppContexts persists ui/update-model-context values (P5.5). Nil answers
	// -32601 on the context route and reports mcp.apps.context=false: a
	// deployment without the store must not pretend the context was recorded.
	MCPAppContexts MCPAppContextStore
	// MCPAppInputCommit writes a confirmed ui/message as a normal user.message
	// through the runtime's shared input path (delivery=queue). Nil answers 501
	// on ui/message: a deployment without the write path must not pretend the
	// message was sent.
	MCPAppInputCommit func(ctx context.Context, tenantID, sessionID uuid.UUID, requestID, text string, attachments json.RawMessage) (MCPAppInput, error)
	// MCPAppConfirmTimeout bounds the wait of one app confirmation decision
	// (default 120s, capped at 10 minutes). The app bridge holds the request
	// while the user answers; a timeout answers 202 with the open decision id so
	// the bridge can retry the same logical call.
	MCPAppConfirmTimeout time.Duration
	// AuditNow overrides the audit read's clock (the default upper bound is
	// relative to it). Tests pin it to prove the bound is inclusive at the
	// write's own instant; nil uses time.Now().UTC.
	AuditNow func() time.Time
	// MCPAppNow overrides the limiter clock (tests use a fake clock). Nil uses
	// time.Now.
	MCPAppNow func() time.Time
	// MCPAppAuditDisableSampleTimers stops the real-time flush timer for sampled
	// rejections. A fake clock cannot advance time.AfterFunc, so tests that drive
	// the limiter with a fake clock and flush explicitly set this; otherwise a
	// slow machine can fire the real timer mid-burst and split one fake window.
	MCPAppAuditDisableSampleTimers bool
	// Identity is the identity store behind /v1/accounts, /v1/permission-groups,
	// /v1/bots and /v1/team-bots (change keel-bot-identity-access, A4.1). Nil
	// makes those routes answer 503.
	Identity *store.Store
	// Access is the authorization seam (accesswire.Bridge in production). Nil
	// makes every identity route fail closed (503): there is no "allow all"
	// fallback and no list endpoint that skips the relation filter.
	Access Access
	// IdentityEvents is the tenant-local invalidation hub behind
	// GET /v1/identity/events. Nil builds a private hub: the identity handlers
	// and the stream must share one instance, which this package does by default.
	// A host that also mutates identity rows elsewhere may inject its own. The
	// hub is process-local by design (keel serve is one process); a multi-replica
	// deployment would need a shared fan-out in front of it.
	IdentityEvents *IdentityEvents
	// IdentityWatch returns a coalescing wake channel for
	// GET /v1/identity/events. Nil keeps the stream in-process only. The host
	// wires it to the store's per-tenant liustack cdc/queue watcher over the
	// identity tables (store.SubscribeIdentityEvents, tenant_watch.go), so a
	// commit made by another process — or by a non-handler path — wakes this
	// tenant's identity streams with the coarse `all` fact.
	IdentityWatch func(tenantID uuid.UUID) (<-chan struct{}, func())
	// IdentityEventsHeartbeat is the SSE keepalive interval. Zero uses 15s,
	// which stays under a typical 75s proxy idle timeout.
	IdentityEventsHeartbeat time.Duration
	// StartBotSession starts one bot-owned session (bot invoke and team start).
	// The serve layer owns the turn starter and the ownership write. Nil answers
	// 501 on the invoke/start routes.
	StartBotSession func(ctx context.Context, request BotSessionRequest) (BotSessionResult, error)
	// ToolExists answers whether a tool id is available to this tenant, at the
	// moment a Bot's Harness is saved. Nil skips the existence check and keeps
	// the shape rules (a deployment without a live tool surface must not refuse
	// every save). The host binds it to the assembled plugin/tool surface, so an
	// uninstalled plugin stops validating new saves without a restart.
	ToolExists func(toolID string) bool
	// BrowserPortJournal is the operator journal read seam behind
	// GET /v1/admin/browser-port/journal/{journalId}. Nil answers 503.
	BrowserPortJournal BrowserPortJournalReader
	Logger             *slog.Logger
	MaxBody            int64
}

// Server is the HarnessAPI HTTP handler. Mount it on the runtime's mux under
// /v1/ (specific existing /v1 routes keep precedence in the outer mux).
type Server struct {
	cfg Config
	mux *routemux.Mux
	// settingsMu serializes the model-settings write path (read current →
	// validate → store → apply). Without it two concurrent writes can interleave
	// as store(B), apply(A): the row says B while the generation serves A. The
	// window is small (the store write and the apply are back to back) but the
	// inconsistency is real, and one lock is cheaper than explaining it.
	settingsMu sync.Mutex
	// mcpAppLimits is the per-app bridge budget (P3.8): 200 requests/s and 4
	// concurrent proxy requests per app.
	mcpAppLimits *mcpAppLimiter
	// mcpAuditMu guards the rejection-audit sampler. A rate/concurrency/size
	// refusal is zero-cost to produce, so its audit row is sampled to at most
	// one per (app, action, second); the row carries the suppressed count.
	mcpAuditMu      sync.Mutex
	mcpAuditSamples map[string]*mcpAuditSample
	// identityEvents is the invalidation hub the identity handlers publish to and
	// GET /v1/identity/events tails. It is always set by New.
	identityEvents *IdentityEvents
	// decisionStreamSubscribe is the decision SSE seam. It is set from
	// Config.Decisions at construction; tests replace it to exercise the
	// post-overflow resubscribe path without a real broker failure.
	decisionStreamSubscribe func(ctx context.Context, tenantID, sessionID uuid.UUID, after *harnessext.DecisionStreamCursor) (*harnessext.DecisionStreamSubscription, error)
}

// New builds the API and its routes.
func New(cfg Config) *Server {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.MaxBody <= 0 {
		cfg.MaxBody = 1 << 20
	}
	if cfg.SubagentWaitDefault <= 0 {
		cfg.SubagentWaitDefault = 60 * time.Second
	}
	if cfg.Parents == nil && cfg.Subagents != nil {
		cfg.Parents = cfg.Subagents
	}
	if cfg.MCPAppConfirmTimeout <= 0 {
		cfg.MCPAppConfirmTimeout = mcpAppConfirmDefaultTimeout
	}
	if cfg.MCPAppConfirmTimeout > mcpAppConfirmMaxTimeout {
		cfg.MCPAppConfirmTimeout = mcpAppConfirmMaxTimeout
	}
	if cfg.AuditNow == nil {
		cfg.AuditNow = func() time.Time { return time.Now().UTC() }
	}
	if cfg.MCPAppNow == nil {
		cfg.MCPAppNow = func() time.Time { return time.Now().UTC() }
	}
	events := cfg.IdentityEvents
	if events == nil {
		events = NewIdentityEvents()
	}
	s := &Server{
		cfg:             cfg,
		mux:             routemux.New(),
		mcpAppLimits:    newMCPAppLimiter(cfg.MCPAppNow),
		mcpAuditSamples: make(map[string]*mcpAuditSample),
		identityEvents:  events,
	}
	if cfg.Decisions != nil {
		s.decisionStreamSubscribe = func(ctx context.Context, tenantID, sessionID uuid.UUID, after *harnessext.DecisionStreamCursor) (*harnessext.DecisionStreamSubscription, error) {
			return cfg.Decisions.SubscribeDecisionStream(ctx, tenantID, sessionID, after)
		}
	}
	s.routes()
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// Routes returns every pattern registered on the product mux. The host's
// startup permission-coverage check enumerates it alongside the runtime mux.
func (s *Server) Routes() []string { return s.mux.Patterns() }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /v1/capabilities", s.capabilities)
	// Storage topology: super-admin only, and only when the host wired the
	// seam. The capability flags below report the same condition.
	s.mux.HandleFunc("GET /v1/storage/engines", s.storageEngines)
	s.mux.HandleFunc("GET /v1/storage/mounts", s.storageMounts)
	s.mux.HandleFunc("GET /v1/storage/mounts/{name}", s.storageMount)
	s.mux.HandleFunc("POST /v1/storage/mounts/{name}/probe", s.storageProbeMount)
	s.mux.HandleFunc("GET /v1/storage/bindings", s.storageBindings)
	s.mux.HandleFunc("PUT /v1/storage/bindings", s.storagePutBindings)
	// The SSE tail is always registered so an unwired deployment answers 503
	// with its own code instead of 404.
	s.mux.HandleFunc("GET /v1/storage/events", s.storageEvents)
	s.mux.HandleFunc("GET /v1/providers", s.listProviders)
	s.mux.HandleFunc("POST /v1/providers/{id}/test", s.testProvider)
	s.mux.HandleFunc("GET /v1/models", s.listModels)
	s.settingsRoutes()
	s.updateRoutes()
	s.skillsRoutes()
	s.sandboxesRoutes()
	s.completionRoutes()
	s.sessionArtifactRoutes()
	s.taskPanelRoutes()
	s.taskWriteRoutes()
	s.sessionQueryRoutes()
	s.deliverableRoutes()
	s.mux.HandleFunc("GET /v1/sessions", s.listSessions)
	// Work IA (keel-work-ia T0): Projects, project↔session links and
	// account-scoped pins. The handlers are in projects.go.
	s.projectRoutes()
	// Devices (change keel-work-ia slice C; issue #195 Q1): the SSH transport
	// target plus the default-on reachability probe. Always registered so an
	// unwired deployment answers 501 instead of 404.
	s.deviceRoutes()
	// Device-bound Sandbox tree (C.3b): list, create and delete over the
	// sandboxes store added by the C.1/C.2 data layer.
	s.deviceSandboxRoutes()
	// Bot/Session Sandbox associations (change keel-work-ia C.2/C.4
	// prerequisites): independent grant tables over the same device-bound
	// Sandbox tree.
	s.botSessionSandboxRoutes()
	s.mux.HandleFunc("GET /v1/sessions/{id}/team-tasks", s.listTeamTasks)
	// The external run projection (change keel-oar-renderer): read-only, always
	// registered so an unwired deployment can answer 501 instead of 404.
	s.mux.HandleFunc("GET /v1/sessions/{id}/external/projection", s.externalProjection)
	s.mux.HandleFunc("DELETE /v1/sessions/{id}", s.archiveSession)
	s.mux.HandleFunc("POST /v1/sessions/{id}/freeze", s.freezeSession)
	s.mux.HandleFunc("POST /v1/sessions/{id}/unfreeze", s.unfreezeSession)
	// Durable stop surface (change keel-durable-run-lifecycle): the old
	// POST /v1/sessions/{id}/cancel is gone. The session route defaults to the
	// subtree; run and tenant routes complete the scope table.
	s.mux.HandleFunc("POST /v1/sessions/{id}/stop", s.stopSession)
	s.mux.HandleFunc("POST /v1/runs/{id}/stop", s.stopRun)
	s.mux.HandleFunc("POST /v1/tenants/{id}/stop", s.stopTenant)
	s.mux.HandleFunc("POST /v1/sessions/{id}/compact", s.compactSession)
	s.commandRoutes()
	s.mux.HandleFunc("GET /v1/sessions/{id}/checkpoint-policy", s.getCheckpointPolicy)
	s.mux.HandleFunc("PUT /v1/sessions/{id}/checkpoint-policy", s.putCheckpointPolicy)
	s.mux.HandleFunc("GET /v1/sessions/{id}/decisions", s.listDecisions)
	s.mux.HandleFunc("POST /v1/sessions/{id}/decisions", s.openDecision)
	// The decision stream is a literal segment: net/http's ServeMux prefers it
	// over the {decisionId} pattern, so a decision literally named "stream"
	// cannot shadow the endpoint. Snapshot, then decision.* frames (change
	// keel-decision-events).
	s.mux.HandleFunc("GET /v1/sessions/{id}/decisions/stream", s.streamDecisions)
	s.mux.HandleFunc("GET /v1/sessions/{id}/decisions/{decisionId}", s.getDecision)
	s.mux.HandleFunc("POST /v1/sessions/{id}/decisions/{decisionId}", s.answerDecision)
	// Server-authoritative countdown control for the approval card (pause while
	// typing, resume, extend); a session write, same gate as answering.
	s.mux.HandleFunc("POST /v1/sessions/{id}/decisions/{decisionId}/deadline", s.adjustDecisionDeadline)
	s.approvalRoutes()
	s.notificationRoutes()
	s.pluginRoutes()
	s.mux.HandleFunc("GET /v1/telemetry/status", s.telemetryStatus)
	// MCP Apps (P2.4): the fleet projection, the app catalogue and the
	// document host. The httpapi edge keeps the more specific /v1/mcp routes
	// (sign-in, callback) and forwards the rest here.
	s.mcpAppRoutes()
	s.mux.HandleFunc("GET /v1/triggers", s.listTriggers)
	// Dynamic trigger CRUD (change keel-trigger-crud): a tenant's own triggers
	// are created, patched and deleted through this surface; the
	// `POST /v1/triggers/{id}/fire` route stays last-word on firing. The BFF maps
	// its schedule document onto TriggerSpec and re-registers after a restart —
	// Keel keeps no definition table.
	s.mux.HandleFunc("POST /v1/triggers", s.createTrigger)
	s.mux.HandleFunc("GET /v1/triggers/{id}", s.getTrigger)
	s.mux.HandleFunc("PATCH /v1/triggers/{id}", s.patchTrigger)
	s.mux.HandleFunc("DELETE /v1/triggers/{id}", s.deleteTrigger)
	s.mux.HandleFunc("POST /v1/triggers/{id}/fire", s.fireTrigger)
	s.mux.HandleFunc("GET /v1/subagents", s.listSubagents)
	s.mux.HandleFunc("POST /v1/sessions/{id}/subagents", s.spawnSubagent)
	s.mux.HandleFunc("POST /v1/sessions/{id}/fork", s.forkSubagent)
	s.mux.HandleFunc("POST /v1/sessions/{id}/resume", s.resumeSubagent)
	s.mux.HandleFunc("POST /v1/subagents/{id}/cancel", s.cancelSubagent)
	s.mux.HandleFunc("GET /v1/subagents/{id}", s.getSubagent)
	// Super-agent board (change keel-collab-superagent): read-only tickets and
	// attention inbox; no create/stop/answer route in the first slice.
	s.superagentRoutes()
	// Tenancy surface (change keel-ga §2): who am I, provisioning, quota.
	s.registerTenancyRoutes()
	// Identity surface (change keel-bot-identity-access, A4.1): accounts,
	// permission groups, bots, team bots and bot keys.
	s.identityRoutes()
	// Executable permission policies (change keel-bash-host-exec, #621; Slice
	// S1): the read/write policy document surface behind shell.exec.policy.
	s.permissionPolicyRoutes()
	// Policy loosening approvals (S3): durable operator consent questions live
	// in the tenant-derived approval session, outside any chat session route.
	s.policyApprovalRoutes()
	// Audit read surface (A4.4c): the 记录 page's GET /v1/audit/events.
	s.auditRoutes()
}

// --- shared helpers ------------------------------------------------------

// tenantFrom reads X-Tenant-ID. The auth middleware injects it; a direct API
// caller supplies it. An absent or malformed header is 401, never an implicit
// default tenant.
func tenantFrom(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	raw := strings.TrimSpace(r.Header.Get("X-Tenant-ID"))
	if raw == "" {
		writeErr(w, http.StatusUnauthorized, errors.New("X-Tenant-ID is required"))
		return uuid.Nil, false
	}
	tenantID, err := uuid.Parse(raw)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, fmt.Errorf("X-Tenant-ID is not a UUID: %w", err))
		return uuid.Nil, false
	}
	return tenantID, true
}

func sessionFrom(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	sessionID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("bad session id: %w", err))
		return uuid.Nil, false
	}
	return sessionID, true
}

func decodeBody(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		if errors.Is(err, http.ErrBodyReadAfterClose) {
			return errors.New("body closed")
		}
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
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

// writeErr is the product API's error body. Like httpapi's, it masks
// credential-shaped substrings: the text is composed somewhere else, and this is
// the one place every agent API error passes through.
func writeErr(w http.ResponseWriter, status int, err error) {
	if err != nil && errors.Is(err, store.ErrUnsupported) {
		// A storage seam the selected backend does not implement is a 501, not
		// a generic 500: the route exists, but this deployment cannot serve it
		// (for example a PostgreSQL-only projection on a SQLite lite project).
		writeJSON(w, http.StatusNotImplemented, map[string]any{
			"error": "this deployment does not support the requested capability on its storage backend",
		})
		return
	}
	writeJSON(w, status, map[string]any{"error": logsafe.Redact(err.Error())})
}

// --- capabilities --------------------------------------------------------

// URLFetchLimits is the read-only budget a deployment enforces behind
// POST /v1/files/fetch. /v1/capabilities publishes it as the `urlFetch` block
// next to `features["file.fetch"]`, so a client states the real numbers instead
// of duplicating today's defaults.
type URLFetchLimits struct {
	MaxBytes               int64 `json:"maxBytes"`
	TimeoutMillis          int64 `json:"timeoutMillis"`
	MaxConcurrentPerTenant int   `json:"maxConcurrentPerTenant"`
	RatePerMinute          int   `json:"ratePerMinute"`
	MaxURLLength           int   `json:"maxUrlLength"`
}

// Capabilities is the discovery document. Clients downgrade on false flags
// instead of guessing at the server version.
type Capabilities struct {
	APIVersion     string          `json:"apiVersion"`
	ServiceVersion string          `json:"serviceVersion"`
	Features       map[string]bool `json:"features"`
	Limits         map[string]int  `json:"limits"`
	Hooks          []string        `json:"hooks"`
	// URLFetch is the fetch budget block (issue #404). Present only when the
	// deployment wired the capability; absence is the same signal as
	// features["file.fetch"]=false.
	URLFetch *URLFetchLimits `json:"urlFetch,omitempty"`
	// Plugins is the enabled plugin ids of the current inventory, and
	// PluginRevision is its change identity: an enable/disable/install moves it,
	// so a client can see hot plugin changes without polling the full inventory.
	Plugins        []string `json:"plugins,omitempty"`
	PluginRevision int64    `json:"pluginRevision,omitempty"`
	// MCPApps is the MCP Apps block (P2.5): the deployed sandbox-origin
	// enhancement, the catalogue generation and the app count. It is present
	// only when the app surface is wired; the feature flags below are the
	// stable booleans clients gate on.
	MCPApps *MCPAppsCapabilities `json:"mcpApps,omitempty"`
	// ConfigFile is the active config.toml file version and its rotation facts.
	// It is present only when the deployment loaded a file loader. It is the
	// capture-policy/file source a new attempt resolves, NOT the run's
	// loadout-derived configHash; AnchorEventSeq is 0 at boot and only becomes
	// a ledger sequence when a rotation event anchors the file.
	ConfigFile *ConfigFileCapabilities `json:"configFile,omitempty"`
	// Collab is the read-only collaboration mode catalogue
	// (change keel-collab-core). It is the UI's discovery source for which
	// modes this deployment serves and which are disabled.
	Collab *CollabCapabilities `json:"collab,omitempty"`
}

// CollabCapabilities is the collaboration discovery block. Modes include
// disabled descriptors: a client must be able to show existing work after an
// operator disables a mode.
type CollabCapabilities struct {
	Modes []collab.ModeView `json:"modes"`
}

// ConfigFileCapabilities is the config.toml discovery block. It deliberately
// omits the filesystem path (a local path is not a client fact).
type ConfigFileCapabilities struct {
	Exists         bool                `json:"exists"`
	Revision       int64               `json:"revision"`
	Hash           string              `json:"hash"`
	AnchorEventSeq int64               `json:"anchorEventSeq"`
	CaptureMode    string              `json:"captureMode,omitempty"`
	Rotations      int64               `json:"rotations"`
	LastRotation   *ConfigFileRotation `json:"lastRotation,omitempty"`
}

// ConfigFileRotation is one successful atomic rotation. AnchorEventSeq is the
// ledger sequence the caller committed for the version; PreviousRevision/Hash
// make the transition auditable.
type ConfigFileRotation struct {
	Revision         int64  `json:"revision"`
	Hash             string `json:"hash"`
	AnchorEventSeq   int64  `json:"anchorEventSeq"`
	PreviousRevision int64  `json:"previousRevision"`
	PreviousHash     string `json:"previousHash"`
	RotatedAt        string `json:"rotatedAt"`
}

// MCPAppsCapabilities is the MCP Apps discovery block.
type MCPAppsCapabilities struct {
	// SandboxOrigin is the configured second origin of the View sandbox
	// (empty when the deployment serves the single-origin opaque-origin form).
	SandboxOrigin string `json:"sandboxOrigin,omitempty"`
	Generation    int64  `json:"generation"`
	Apps          int    `json:"apps"`
}

func (s *Server) capabilities(w http.ResponseWriter, r *http.Request) {
	// storage.manage is a write capability, so it follows the same authorization
	// the write routes apply: wired AND the authenticated caller is the
	// deployment super admin. The read bits stay wire-level on purpose: a
	// signed-in non-super-admin must still discover the surface so the GET
	// routes can answer their designed 403 (the permission face), instead of the
	// client silently hiding the page and the operator never learning why.
	//
	// An unauthenticated request has no principal; it gets false without a
	// super-admin check, which fails closed.
	principal, authenticated := auth.PrincipalFromContext(r.Context())
	superAdmin := authenticated && principal.IsSuperAdmin
	features := map[string]bool{
		"sessions.list": s.cfg.Sessions != nil && s.cfg.Access != nil,
		"sessions.stop": s.cfg.Stops != nil,
		"decisions":     s.cfg.Decisions != nil,
		// The decision stream and countdown control are additive capabilities:
		// a client can detect the push surface before subscribing and keep the
		// journal read as its fallback.
		"decisions.stream":   s.cfg.Decisions != nil,
		"decisions.deadline": s.cfg.Decisions != nil,
		// The batch clarify and skip primitives are advertised separately so a
		// client can detect the extended decision contract before using it; the
		// handlers enforce the same feature gates (fail closed).
		FeatureDecisionBatchClarify: s.decisionFeatureEnabled(FeatureDecisionBatchClarify),
		FeatureDecisionSkip:         s.decisionFeatureEnabled(FeatureDecisionSkip),
		"partials":                  s.cfg.Partials != nil,
		"plugins":                   s.cfg.Plugins != nil,
		// Storage topology. mounts/engines/bindings say what the client may read
		// and follow the seam alone; storage.manage and storage.events gate the
		// super-admin controls (write and SSE tail respectively) and are false
		// for anyone else. All are false when the host wired no seam.
		"storage.manage":   s.cfg.Storage != nil && superAdmin,
		"storage.mounts":   s.cfg.Storage != nil,
		"storage.engines":  s.cfg.Storage != nil,
		"storage.bindings": s.cfg.Storage != nil,
		// storage.events needs both halves of the seam (the projections for the
		// snapshot and the source for the facts) AND the super-admin gate the SSE
		// route applies.
		"storage.events": s.storageEventsReady() && superAdmin,
		"plugins.manage": s.cfg.PluginManager != nil,
		"plugins.audit":  s.cfg.PluginManager != nil && s.cfg.PluginAuditWriter != nil,
		// plugins.approvals gates a capability this deployment may not serve: the
		// manager without the decision primitive refuses every lifecycle write
		// (fail closed), so a client must be able to see that before offering the
		// control. plugins.bridge is the plugin-UI capability channel.
		"plugins.approvals": s.cfg.PluginManager != nil && s.cfg.Decisions != nil,
		"plugins.bridge":    s.cfg.PluginManager != nil,
		// plugins.static is the process-plugin assembly (configuration-derived,
		// no dynamic loading); plugins.actions is the durable task envelope.
		"plugins.static":   s.cfg.StaticPlugins != nil,
		"plugins.actions":  s.cfg.PluginActions != nil,
		"telemetry.status": s.cfg.Telemetry != nil,
		"triggers":         s.cfg.Triggers != nil,
		// triggers.catchup is separate from triggers: the engine can fire
		// without a durable cursor, but a restart then has no replay. Clients
		// that show a catch-up affordance must check this flag.
		"triggers.catchup": s.cfg.Triggers != nil && s.cfg.Triggers.CatchUpAvailable(),
		"subagents":        s.cfg.Subagents != nil,
		// collab.modes is the read-only collaboration catalogue. It does not
		// gate a write surface: session creation remains the Host's job.
		"collab.modes": s.cfg.CollabModes != nil,
		// superagent.board is the read-only ticket board / attention inbox; the
		// queue itself is assembled by the host process, not by this API.
		"superagent.board": s.cfg.Superagent != nil,
		"team.tasks":       s.cfg.TeamTasks != nil,
		// board is the task board surface (/v1/board*). Since issue #146 it is
		// on by default, so a fresh install shows the entry with no
		// configuration; an explicit deployment or tenant false reports false
		// and the client hides the entry rather than opening a dead page.
		"board": s.cfg.BoardAvailable != nil && s.cfg.BoardAvailable(r.Context()),
		"hooks": s.cfg.Plugins != nil,
		// Settings is its own surface: the model write path and secret storage
		// are separately discoverable, so a client can hide a section this
		// deployment does not serve.
		"settings.models":  s.modelSettingsWired(),
		"settings.secrets": s.cfg.SecretStore != nil,
		"settings.updates": s.cfg.Updates != nil,
		// The skill library is its own settings surface and the backend of the
		// `skills` tool's manage/sources actions. The completion flag reports the
		// data a `$` group needs (the shell decides which groups to draw).
		"settings.skills":   s.cfg.Skills != nil,
		"skills.completion": s.cfg.SessionFiles != nil || s.cfg.SessionTasks != nil,
		// task.panel: the run surface's task tree / event stream / resource
		// preview. A deployment without the task-log projection leaves the
		// panel's read out, and the surface says so instead of drawing an
		// empty tree. task.write is separate: a deployment can serve the read
		// without pretending the write routes exist.
		"task.panel":          s.cfg.TaskPanel != nil,
		"task.write":          s.cfg.TaskWrites != nil,
		"session.filePreview": s.cfg.FilePreview != nil,
		// session.artifacts is the layerfs readback route for generated media
		// (issue #133 PR4). False means the route answers 501 not_wired.
		"session.artifacts": s.cfg.SessionArtifacts != nil,
		// The W12 product reads: bounded transcript search/export and the
		// manifest-backed delivery projection. Each flag follows the seam it
		// needs; a deployment without one leaves the client's entry out.
		"session.search":       s.cfg.SessionSearch != nil && s.cfg.Access != nil,
		"session.export":       s.cfg.SessionExport != nil && s.cfg.Access != nil,
		"session.deliverables": s.cfg.SessionFiles != nil && s.cfg.Access != nil,
		// MCP Apps (change feat-mcp-apps-events): the app catalogue and the
		// document host exist only when the host registry is wired. The sandbox
		// origin is a separate capability because it is a deployment choice:
		// false means the client uses the opaque-origin form, which is not a
		// degraded experience, just the single-origin one.
		"mcp.apps":               s.cfg.MCPApps != nil,
		"mcp.apps.sandboxOrigin": s.cfg.MCPApps != nil && s.cfg.MCPAppsSandboxOrigin != "",
		// mcp.apps.context is true only when ui/update-model-context is actually
		// persisted: the View must keep hostCapabilities.updateModelContext off
		// when this is false (spec「未接线能力不假装」).
		"mcp.apps.context": s.cfg.MCPApps != nil && s.cfg.MCPAppContexts != nil,
		// Per-action bridge capabilities. They follow the seam each action
		// actually needs, so the View offers only methods this deployment can
		// execute: tools/resources need the outbound runtime, a message needs
		// both the input write path and the decision gate, and a link needs the
		// decision gate (the host front end opens the confirmed URL itself).
		"mcp.apps.tools":     s.cfg.MCPAppRuntime != nil,
		"mcp.apps.resources": s.cfg.MCPAppRuntime != nil,
		"mcp.apps.message":   s.cfg.MCPAppInputCommit != nil && s.cfg.Decisions != nil,
		"mcp.apps.links":     s.cfg.Decisions != nil,
		// MCP events (P4): subscriptions/listen and notification routing. False
		// until the dispatcher is wired; clients then keep the legacy behavior.
		"mcp.events": s.cfg.MCPEvents,
		// Chat commands (change keel-plugin-commands): the catalog is served
		// whenever the access surface exists; execution additionally needs the
		// durable invocation store and the idle seam.
		"commands":         s.cfg.Access != nil,
		"commands.execute": s.commandWired(),
		// Session freeze (change keel-session-freeze): true only when the durable
		// row store is wired. A deployment without it has no lock to offer (the
		// freeze/unfreeze routes answer 503), so the client must not show the
		// affordance; the ordinary write guard simply has no frozen state to
		// consult. cmd/keel always wires it.
		"session.freeze": s.cfg.SessionStore != nil,
		// Server-side URL fetch (change keel-fetch-url, issue #404): true only
		// when the deployment wired the SSRF stack, so a client can state the real
		// budget (the urlFetch block below) and the availability of `from-url`
		// instead of offering an affordance this deployment cannot serve.
		"file.fetch": s.cfg.URLFetchLimits != nil,
	}
	hooks := make([]string, 0, len(harnessext.HookEvents()))
	for _, event := range harnessext.HookEvents() {
		hooks = append(hooks, string(event))
	}
	capabilities := Capabilities{
		APIVersion:     APIVersion,
		ServiceVersion: Version,
		Features:       features,
		Limits: map[string]int{
			"sessionsPageDefault":  defaultSessionsLimit,
			"sessionsPageMax":      maxSessionsLimit,
			"subagentsPageMax":     200,
			"teamTasksPageDefault": tasklog.DefaultTeamTaskLimit,
			"teamTasksPageMax":     tasklog.MaxTeamTaskLimit,
			"searchPageDefault":    defaultSearchLimit,
			"searchPageMax":        maxSearchLimit,
			"exportPageDefault":    defaultExportLimit,
			"exportPageMax":        maxExportLimit,
			"exportPageBytes":      exportPageBytes,
			"deliverablesDefault":  defaultDeliverablesLimit,
			"deliverablesMax":      maxDeliverablesLimit,
		},
		Hooks: hooks,
	}
	if s.cfg.URLFetchLimits != nil {
		// The block carries the numbers a caller must display (the same ones
		// POST /v1/files/fetch enforces); nil keeps both the block and the
		// feature flag absent so clients fall back to their own default.
		limits := s.cfg.URLFetchLimits()
		capabilities.URLFetch = &limits
	}
	if s.cfg.PluginManager != nil {
		inventory := s.cfg.PluginManager.Snapshot()
		capabilities.Plugins = inventory.Enabled
		capabilities.PluginRevision = inventory.Revision
		if capabilities.Plugins == nil {
			capabilities.Plugins = []string{}
		}
	}
	if s.cfg.MCPApps != nil {
		block := &MCPAppsCapabilities{SandboxOrigin: s.cfg.MCPAppsSandboxOrigin}
		if surface, published := s.cfg.MCPApps.Surface(); published {
			block.Generation = surface.Generation
			block.Apps = len(surface.Apps)
		}
		capabilities.MCPApps = block
	}
	if s.cfg.ConfigFileStatus != nil {
		if block := s.cfg.ConfigFileStatus(); block != nil {
			capabilities.ConfigFile = block
		}
	}
	if s.cfg.CollabModes != nil {
		modes := s.cfg.CollabModes()
		if modes == nil {
			modes = []collab.ModeView{}
		}
		capabilities.Collab = &CollabCapabilities{Modes: modes}
	}
	writeJSON(w, http.StatusOK, capabilities)
}

// queryInt parses an optional bounded integer query parameter.
func queryInt(r *http.Request, name string, def, min, max int) (int, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", name)
	}
	if value < min || value > max {
		return 0, fmt.Errorf("%s must be between %d and %d", name, min, max)
	}
	return value, nil
}
