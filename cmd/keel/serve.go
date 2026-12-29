package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/agent"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/approval"
	"github.com/jixoai/keel/internal/artifactstore"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/blob"
	"github.com/jixoai/keel/internal/boardintegration"
	"github.com/jixoai/keel/internal/boardplugin"
	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/capturepolicy"
	"github.com/jixoai/keel/internal/collab"
	"github.com/jixoai/keel/internal/compaction"
	"github.com/jixoai/keel/internal/configfile"
	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/fetchurl"
	"github.com/jixoai/keel/internal/fileplugin"
	"github.com/jixoai/keel/internal/handoff"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/hostexecguardian"
	"github.com/jixoai/keel/internal/httpapi"
	"github.com/jixoai/keel/internal/jobqueue"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/layerfs"
	"github.com/jixoai/keel/internal/loadout"
	"github.com/jixoai/keel/internal/mcp"
	"github.com/jixoai/keel/internal/mcphost"
	"github.com/jixoai/keel/internal/mediaadapter"
	"github.com/jixoai/keel/internal/mediawiring"
	keelmetrics "github.com/jixoai/keel/internal/metrics"
	"github.com/jixoai/keel/internal/modelcatalog"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/netbridge"
	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/placement"
	placementwiring "github.com/jixoai/keel/internal/placement/wiring"
	"github.com/jixoai/keel/internal/pluginassembly"
	"github.com/jixoai/keel/internal/plugincontext"
	"github.com/jixoai/keel/internal/pluginpkg"
	"github.com/jixoai/keel/internal/pluginpkg/builtin"
	"github.com/jixoai/keel/internal/pluginruntime"
	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/pluginstore/storeadapter"
	"github.com/jixoai/keel/internal/policyconsent"
	"github.com/jixoai/keel/internal/provider"
	"github.com/jixoai/keel/internal/quota"
	"github.com/jixoai/keel/internal/sandbox"
	"github.com/jixoai/keel/internal/sandboxguardian"
	"github.com/jixoai/keel/internal/selfupdate"
	"github.com/jixoai/keel/internal/servicehost"
	"github.com/jixoai/keel/internal/sessionbinding"
	"github.com/jixoai/keel/internal/sessionpolicy"
	"github.com/jixoai/keel/internal/skilllib"
	"github.com/jixoai/keel/internal/spillblob"
	"github.com/jixoai/keel/internal/storagemount"
	"github.com/jixoai/keel/internal/storageregistry"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/stream"
	"github.com/jixoai/keel/internal/superagent"
	"github.com/jixoai/keel/internal/superagentplugin"
	"github.com/jixoai/keel/internal/superagentstore"
	"github.com/jixoai/keel/internal/tasklog"
	"github.com/jixoai/keel/internal/telemetry"
	"github.com/jixoai/keel/internal/testkit"
	"github.com/jixoai/keel/internal/toolauth"
	"github.com/jixoai/keel/internal/toolsurface"
	usagewiring "github.com/jixoai/keel/internal/usage"
	"github.com/jixoai/keel/internal/webpush"
)

// drainerBegin is the drainer the serve teardown itself starts: httpapi.Drainer
// (what the server and the SSE handlers read) plus Begin, the serve-exit
// trigger. A ModeDrainer satisfies it through its embedded GracefulDrainer, so
// one variable serves the plain serve/daemon shape and the desktop shape.
type drainerBegin interface {
	httpapi.Drainer
	Begin()
}

// serveOptions is the resolved `keel serve` configuration (layered deployment
// config plus operational flags).
type serveOptions struct {
	Addr string
	// Storage is the mount-based deployment: core_mount plus the declared
	// mounts. A non-empty CoreMount makes runServe open the core through a
	// storagemount.Manager; a zero value keeps the legacy Backend/DSN path for
	// tests and embedders until slice 5 removes it.
	Storage storagemount.Config
	// StorageManager is the opened manager (set by runServe when Storage is
	// configured). Nil on the legacy path.
	StorageManager *storagemount.Manager
	// Backend selects the storage dialect. Empty infers it from the DSN scheme;
	// the serve graph branches on the opened store's resolved backend
	// (postgres or sqlite). An unknown backend fails typed.
	Backend store.Backend
	DSN     string
	// SQLiteTenantDir is the per-tenant SQLite directory (backend=sqlite).
	SQLiteTenantDir string
	// DisableRLS skips the PostgreSQL row-level-security migration.
	DisableRLS bool
	// NoSignal leaves signal handling to the caller (an in-process daemon
	// project runtime must not install its own handler).
	NoSignal bool
	// DesktopExit is the tray client's product-exit seam
	// (POST /v1/runtime/shutdown). Only `keel start` with a native client
	// wires it; nil (serve/daemon/browser fallback) answers 503 on the route
	// and keeps the signal-driven lifecycle.
	DesktopExit *httpapi.DesktopExit
	// Modules is the project's effective module document. Board and superagent
	// are assembled from this table; a disabled module opens no storage.
	Modules deploymentconfig.ModulesConfig
	// Secrets holds the environment-resolved values referenced by the project
	// document (board DSN, superagent token). The document itself never carries
	// a secret.
	Secrets deploymentconfig.Secrets
	// BrowserPortMock selects the in-process mock adapter for the BrowserPort
	// wire. It is an explicit development/test switch (KEEL_BROWSER_PORT_MOCK);
	// production leaves it false and binds the fail-closed adapter until a real
	// adapter is configured.
	BrowserPortMock bool
	// BrowserPortAudit and BrowserPortJournal are the runtime audit/journal
	// seams. newProductLayer fills them from the core store; tests may
	// substitute in-memory implementations. A configured BrowserPort route
	// refuses to arm when the audit writer is nil.
	BrowserPortAudit   *browserport.Auditor
	BrowserPortJournal *browserport.Journal
	// browserRuntime is the lazy runtime hand-off from the assembled `browser`
	// product extra to the plugin surface's host BrowserPort runtime (the
	// ExtraTools slice is built before newPluginSurface constructs it).
	browserRuntime *browserRuntimeHolder
	// ProjectHome is the resolved project home (the first root, or the project
	// directory when no roots are declared). Module fallbacks resolve beside it.
	ProjectHome string
	// SQLiteBusyTimeout is storage.sqlite_busy_timeout; module SQLite
	// namespaces use the same writer-wait bound as the core store.
	SQLiteBusyTimeout time.Duration
	// SQLiteWALLimit is storage.wal_limit (nil uses 64 MiB; 0 disables the
	// size-triggered checkpoint).
	SQLiteWALLimit *int64
	// SQLiteFailClosedOnSyncError is storage.sqlite_fail_closed_on_sync_error
	// (nil uses true).
	SQLiteFailClosedOnSyncError *bool
	// ProjectRoots is the resolved project root list. The first root is the
	// project home; every root is also a read root for skill discovery.
	ProjectRoots []string
	// ProjectProduct is the product namespace that owns plugin file roots.
	ProjectProduct string
	// ProjectProductRoot is the resolved product base directory; empty uses
	// <project home>/.keel/products/<product>.
	ProjectProductRoot string
	// ProjectDataBackend selects the project data-root backend: local (default),
	// layerfs or remote.
	ProjectDataBackend string
	// ProjectDataRoot is the effective product base directory (data_root, or the
	// legacy product_root).
	ProjectDataRoot string
	// ProjectDataRemoteURL is the remote project-root server (remote backend).
	ProjectDataRemoteURL string
	// ProjectDataRemoteToken is the env-resolved bearer token for the remote
	// backend. It is never stored or logged.
	ProjectDataRemoteToken string
	// Listener is a test/embedding seam: a pre-bound listener replaces the
	// net.Listen on Addr, so a caller can learn the real port without a
	// bind-close-rebind race. The server still owns and closes it.
	Listener net.Listener
	// LocalDesktop marks the single-user desktop product (`keel start`). It
	// publishes the install identity on /v1/health and lets a loopback caller
	// use the graceful stop route without KEEL_ADMIN_KEY, so a newly downloaded
	// binary (and `keel stop`) can find, stop and replace this instance.
	LocalDesktop bool
	// Stop is the one desktop teardown seam the graceful stop route
	// (POST /v1/runtime/stop) calls. `keel start` wires it to the same exit
	// state machine the tray client's POST /v1/runtime/shutdown uses
	// (desktop_shutdown.go): there is one teardown, addressed by two routes
	// with different credentials. Nil keeps the route at 501 (serve/daemon).
	Stop func(context.Context, string) error
	// modelCatalogStatus reports the background models.csv catalog refresher
	// state to the HTTP status endpoint (wired by runServe; nil keeps the
	// embedded catalog facts).
	modelCatalogStatus func() harnessapi.ModelCatalogRefreshStatus
	// Plugins is the static plugin list from the layered config. Enabled
	// process plugins (an executable + declared capabilities) are assembled at
	// startup; an enabled entry without an executable is refused.
	Plugins []deploymentconfig.PluginConfig
	// PluginsStateDir is the stable runtime directory for process-plugin
	// sockets/tokens/locks. Empty resolves KEEL_PLUGIN_STATE_DIR, then
	// $KEEL_HOME/plugin-state, then ~/.keel/plugin-state.
	PluginsStateDir string
	// StaticPlugins is the started process-plugin assembly (runtime wiring set
	// by runServe; nil when no process plugin is configured).
	StaticPlugins *pluginassembly.Assembly
	// PluginActions is the tenant-bound durable action service (runtime wiring
	// set by runServe). Nil answers 503 on the action routes.
	PluginActions harnessapi.PluginActionService
	// OnReady is called once the project listener is bound and serving. A
	// daemon reports the project Running only after this callback.
	OnReady func()
	// teardownBudget overrides serveTeardownBudget. Tests scale the ordered
	// teardown down; production leaves it zero.
	teardownBudget time.Duration
	// teardownCloser is appended last (so it runs first under LIFO) by tests
	// that need slow in-flight teardown work without a real process.
	teardownCloser func(context.Context)
	// onBashReady receives the started bash job manager. Tests use it to create
	// a real background job before the exit; production leaves it nil.
	onBashReady func(*jobqueue.Manager)
	// bashWorkspace overrides the workspace the bash bridge mounts. Tests inject
	// a workspace whose settle blocks to prove CloseContext bounds the job
	// finalization; production leaves it nil and uses the assembled layer space.
	bashWorkspace bashbridge.Workspace
	// UpdatesEnabled mounts the local self-update settings surface. It is set
	// by `keel start` and `keel serve`, never by the daemon (a supervised child
	// must not replace and relaunch the daemon's binary behind it).
	UpdatesEnabled bool
	// Updates is the manager runServe builds for the local product. It is
	// carried to newProductLayer; nil leaves /v1/settings/update at 501.
	Updates *selfupdate.Manager
	WebDir  string
	CASDir  string
	// OARJournalDir is the directory of the OAR record journals
	// (session-<ref>.ndjson). The external-run projection route reads it; empty
	// leaves that route answering 501 oar_not_wired (a deployment without OAR
	// must not serve an empty projection as if the capability were present).
	OARJournalDir string
	TenantID      uuid.UUID
	AuthMode      authMode
	Insecure      bool
	// SecretKey is the 32-byte deployment secret (or an ephemeral key in
	// local-only/off when it is unset). It signs human session tokens and the plugin asset cookie.
	// `keel start` passes it explicitly so it is not exported process-wide.
	SecretKey []byte
	// SecretKeyPersistent distinguishes a durable key (explicit env or the
	// local key file) from the ephemeral local-only fallback. Tenant secret
	// storage is enabled only for a durable key.
	SecretKeyPersistent bool
	// LocalAdmin is the built-in principal for local-only/off.
	LocalAdmin   auth.Principal
	Runs         int
	NoWorker     bool
	Model        string
	Provider     string
	BaseURL      string
	Protocol     string
	APIKey       string
	SystemPrompt string
	SkillsRoots  []string
	// SkillsRoot is the managed skill library root ($KEEL_HOME/skills). The
	// tenant's active/ directory below it is part of skill discovery, so an
	// installed skill reaches the next run without restarting the process.
	SkillsRoot string
	// SkillsSourceRoot is the only directory a skill subscription may point at
	// (default <SkillsRoot>/sources).
	SkillsSourceRoot string
	// Skills is the built library (set by runServe before the product layer).
	Skills          *skilllib.Library
	LoadoutID       string
	LoadoutRevision int64
	MCPConfig       string
	MCPProject      string
	// ModelsConfig is the path of the tenant models document
	// (providers/rules/selection); empty leaves provider configuration off.
	ModelsConfig string
	// ConfigFile is the config.toml path loaded at startup and rotated
	// atomically by the host. Missing is an empty optional document; invalid
	// fails startup.
	ConfigFile string
	// ConfigLoader is the loaded config.toml version (set by runServe before
	// the product layer), so every consumer pins the same version.
	ConfigLoader *configfile.Loader
	// PluginsRoot is the managed plugin directory tree
	// ($KEEL_HOME/plugins/<id>/plugin.yaml). An empty root disables install and
	// discovery; bundled plugins still load.
	PluginsRoot string
	// ExampleBotID is the Bot the built-in example triggers fire as. Empty
	// leaves the example plugin without triggers (every trigger needs a Bot
	// owner); the plugin's tools/hooks still load.
	ExampleBotID    string
	ExampleInterval time.Duration
	Log             *slog.Logger
	// Bash is the keel.shell job manager (timeout-to-background jobs). It is
	// built before the service graph so restart recovery runs before the first
	// run can start.
	Bash *jobqueue.Manager
	// hostExecGuardian is the session bash host-exec guardian transport (change
	// keel-bash-host-exec, #621). Built in runServe before Boot and bound to the
	// product decision broker in newProductLayer; the shell plugin's `decide`
	// action and the HTTP answer gate use it.
	hostExecGuardian *hostexecguardian.Transport
	// FileService is the keel.file plugin's backend. It is built before the
	// service graph so the constant read/write/edit tools have a backend at
	// assembly time; nil keeps them present and answering not_wired.
	FileService *fileplugin.Service
	// Workspace is the per-session execution space the bash bridge mounts. It
	// is also the explicit checkpoint surface behind bash
	// {action:"checkpoint"} and the run-completion capture hook.
	Workspace *bashbridge.LayerWorkspaces
	// SubagentMaxDepth is the deployment's sub-agent depth setting
	// (KEEL_SUBAGENT_MAX_DEPTH): -1 unlimited, 0 forbidden, positive a cap.
	// Nil keeps the mode's three-level default.
	SubagentMaxDepth *int
	// SubagentMaxChildren is the direct-children cap
	// (KEEL_SUBAGENT_MAX_CHILDREN). Nil keeps the mode default (8). The same
	// value reaches the runner's defensive check and the mode descriptor the
	// Host enforces.
	SubagentMaxChildren *int
	// SuperagentWorkerTools bridges the model-facing report/ask tools to the
	// super-agent orchestrator assembled later in this process. It is created
	// before servicehost.Boot (the host assembly captures the tool instances)
	// and receives the orchestrator after newSuperagentRuntime succeeds.
	SuperagentWorkerTools *superagentToolBackend
	// TelemetryConfig is the tenant telemetry section in the plugin vocabulary.
	// It is resolved from the stored tenant document and snapshotted for the
	// boot status/approval preview; TelemetryConfigLoader re-reads it at plugin
	// Start so a config write applies to the next enable without a restart.
	TelemetryConfig       telemetry.Config
	TelemetryConfigLoader func(context.Context) (telemetry.Config, error)
}

const (
	defaultServeAddr     = "127.0.0.1:13750"
	defaultSystemPrompt  = "You are an AI employee running on the Keel Harness. Use the available tools when they help."
	defaultServeWebDir   = "web/dist"
	serveShutdownTimeout = 10 * time.Second
	// serveDrainWindow is how long SSE streams get to close after the drain
	// frame before the HTTP server is shut down.
	serveDrainWindow = 3 * time.Second
	// serveSweepDrainWindow bounds the wait for detached notification sweeps at
	// stop (#349 stage 4). Like the SSE drain it is its own phase of the ordered
	// teardown and is counted in serveTeardownBudget, so a slow drain cannot eat
	// the store reserve.
	serveSweepDrainWindow = 5 * time.Second
	// serveStoreCloseReserve is the time the critical closes — the store's
	// SQLite WAL checkpoint in particular — are guaranteed to have left after
	// the bounded closers ran. It is part of serveCloserBudget, not extra time.
	serveStoreCloseReserve = 10 * time.Second
	// serveCloserBudget is the upper bound of the sequential closer stage:
	// product.close (10s), the service loadout rt.Close (10s), the bash job
	// manager's shutdown wait (jobqueue.CloseWait), plus the critical closes.
	serveCloserBudget = 2*serveShutdownTimeout + jobqueue.CloseWait + serveStoreCloseReserve
	// serveTeardownBudget covers the WHOLE ordered teardown: SSE drain +
	// notification sweep drain + HTTP shutdown + closers. Every phase draws from
	// this one deadline, so no phase can outlive the budget the desktop supervisor
	// enforces (desktopStopGrace). A normal quit with an in-flight run or a
	// background bash job must therefore reach store.Close and its WAL checkpoint.
	serveTeardownBudget = serveDrainWindow + serveSweepDrainWindow + serveShutdownTimeout + serveCloserBudget
)

// bashSessionBackend stamps the run identity on the bash tool's context before
// the keel.shell plugin reaches the bridge. The task gate has already resolved
// the attribution card and stamped it into the arguments; this wrapper forwards
// that same fact (plus the tool-call id) so the workspace provider keys the
// session workspace and the run's fs.capture is attributed without inventing a
// second attribution path.
type bashSessionBackend struct {
	inner toolsurface.BashBackend
}

func (b bashSessionBackend) Invoke(ctx context.Context, action string, args json.RawMessage) (agentcore.AgentToolResult, error) {
	if scope, ok := harnessext.RunScopeFromContext(ctx); ok && scope.TenantID != uuid.Nil && scope.SessionID != uuid.Nil {
		var fields struct {
			TaskID string `json:"taskId"`
		}
		_ = json.Unmarshal(args, &fields)
		mode, _ := capturepolicy.CaptureModeFromContext(ctx)
		ctx = bashbridge.WithSessionIdentity(ctx, bashbridge.SessionIdentity{
			TenantID:    scope.TenantID,
			SessionID:   scope.SessionID,
			TaskID:      strings.TrimSpace(fields.TaskID),
			CallID:      strings.TrimSpace(tasklog.CallIDFromContext(ctx)),
			CaptureMode: mode,
		})
	}
	return b.inner.Invoke(ctx, action, args)
}

// bashJobManager is the slice of *jobqueue.Manager the sandbox job commands
// need. It is an interface so the adapter's mapping stays testable without a
// database.
type bashJobManager interface {
	List(ctx context.Context, tenantID uuid.UUID, limit int) ([]jobqueue.JobView, error)
	Run(ctx context.Context, tenantID, sessionID uuid.UUID, req jobqueue.RunRequest) (jobqueue.RunResult, error)
}

// bashJobCommands adapts the JobManager to the sandbox's jobs/ps/nohup
// commands. The view is the persisted job fact, not a host process: job ids are
// keel job ids, and no numeric host pid is ever rendered.
type bashJobCommands struct {
	manager func() bashJobManager
}

func (b bashJobCommands) managerValue() bashJobManager {
	if b.manager == nil {
		return nil
	}
	return b.manager()
}

// ListJobs implements bashbridge.JobBackend.
func (b bashJobCommands) ListJobs(ctx context.Context, tenantID uuid.UUID, limit int) ([]bashbridge.JobInfo, error) {
	manager := b.managerValue()
	if manager == nil {
		return nil, errors.New("the bash job manager is not wired")
	}
	jobs, err := manager.List(ctx, tenantID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]bashbridge.JobInfo, 0, len(jobs))
	for _, job := range jobs {
		info := bashbridge.JobInfo{
			ID:        job.JobID.String(),
			Command:   job.Command,
			Cwd:       job.Cwd,
			Status:    job.Status,
			Reason:    job.Reason,
			ExitCode:  job.ExitCode,
			CreatedAt: job.CreatedAt,
			Live:      job.Live,
		}
		if job.SessionID != nil {
			info.SessionID = job.SessionID.String()
		}
		out = append(out, info)
	}
	return out, nil
}

// StartJob implements bashbridge.JobBackend. A positive timeout is what makes
// JobManager.Run register a background job and return instead of running
// synchronously; one nanosecond keeps nohup's own wait negligible while the
// command runs in its own session and settles its own fs.capture.
func (b bashJobCommands) StartJob(ctx context.Context, tenantID, sessionID uuid.UUID, command string) (bashbridge.JobInfo, error) {
	manager := b.managerValue()
	if manager == nil {
		return bashbridge.JobInfo{}, errors.New("the bash job manager is not wired")
	}
	result, err := manager.Run(ctx, tenantID, sessionID, jobqueue.RunRequest{
		Command: command,
		Timeout: time.Nanosecond,
	})
	if err != nil {
		return bashbridge.JobInfo{}, err
	}
	info := bashbridge.JobInfo{
		Command:  command,
		Cwd:      result.Cwd,
		Status:   result.Status,
		Reason:   result.Reason,
		ExitCode: result.ExitCode,
		Live:     result.Status == store.BashJobRunning,
	}
	if result.JobID != nil {
		info.ID = result.JobID.String()
	}
	if sessionID != uuid.Nil {
		info.SessionID = sessionID.String()
	}
	return info, nil
}

// openHandoffRegistry builds the durable handoff audit over the store's
// control database. It deliberately takes ControlDB(), not Pool(): the audit
// tables are control-level, and SQLite has no pgx pool to hand out.
func openHandoffRegistry(ctx context.Context, st *store.Store) (*handoff.DBRegistry, error) {
	return handoff.NewRegistry(ctx, st.ControlDB(), handoff.Dialect(st.Backend()), true)
}

// ErrNotImplementedInBuild reports configuration this build cannot honor. It is
// a deterministic startup error: a daemon must not restart such a project.
var ErrNotImplementedInBuild = errors.New("not implemented in this build")

// ensureBuiltinGroupsFn is the seeding seam; tests replace it to prove the
// startup path serializes concurrent project boots.
var ensureBuiltinGroupsFn = accesswire.EnsureBuiltinGroups

var builtinGroupsSeedMu sync.Mutex

func ensureBuiltinGroupsSerialized(ctx context.Context, st *store.Store, tenantID uuid.UUID) error {
	builtinGroupsSeedMu.Lock()
	defer builtinGroupsSeedMu.Unlock()
	return ensureBuiltinGroupsFn(ctx, st, tenantID)
}

// rejectUnimplementedServeConfig fails closed for layered config this build
// cannot honor. Core, identity, placement, board, superagent and static
// process plugins are assembled by this graph; project roots feed read-only
// skill discovery. An enabled plugin declaration without a process executable
// (a compiled-in/inproc entry) is not served through [[plugins]].
func rejectUnimplementedServeConfig(opts serveOptions) error {
	var enabled []string
	for _, plugin := range opts.Plugins {
		if !plugin.Enabled {
			continue
		}
		// A process plugin needs an executable. An enabled inproc declaration is
		// either the historical compiled-in entry this build does not serve
		// through [[plugins]] or a misconfiguration; both fail deterministically.
		if strings.TrimSpace(plugin.Executable) == "" {
			enabled = append(enabled, "plugins["+plugin.ID+"]")
		}
	}
	if len(enabled) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s; an enabled plugin needs a process executable (inproc plugins are compiled in)",
		ErrNotImplementedInBuild, strings.Join(enabled, ", "))
}

// dedupeReadRoots merges project and explicit read roots in precedence order,
// dropping empty entries and exact duplicates.
func dedupeReadRoots(groups ...[]string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, group := range groups {
		for _, raw := range group {
			root := strings.TrimSpace(raw)
			if root == "" {
				continue
			}
			if _, ok := seen[root]; ok {
				continue
			}
			seen[root] = struct{}{}
			out = append(out, root)
		}
	}
	return out
}

// storeCloser is the shutdown surface closeStoreAndLog needs. *store.Store
// implements it; the interface exists so the ordering/logging is testable.
type storeCloser interface {
	Close()
	CloseError() error
}

// closeStoreAndLog closes the store and records a checkpoint/close failure.
// The HTTP metrics endpoint is already stopped by the time deferred closers
// run, so the log line is the operator-visible signal for a failed shutdown
// checkpoint; the corresponding counter was incremented when the failure was
// detected.
func closeStoreAndLog(st storeCloser, log *slog.Logger) {
	if st == nil {
		return
	}
	st.Close()
	if err := st.CloseError(); err != nil {
		if log != nil {
			log.Error("close sqlite store", "err", err)
		}
		return
	}
	// The success line is the operator-visible proof that the ordered teardown
	// reached the store (and, for SQLite, ran its WAL checkpoint) before the
	// process exited. The desktop exit tests assert it.
	if log != nil {
		log.Info("store closed")
	}
}

// teardownDeadline is the one deadline the ordered teardown draws from. It is
// created by the shutdown path or, on an early return, by the deferred closer
// runner.
type teardownDeadline struct {
	ctx    context.Context
	cancel context.CancelFunc
}

// shutdownBudget is the one deadline the whole ordered teardown draws from.
func (o serveOptions) shutdownBudget() time.Duration {
	if o.teardownBudget > 0 {
		return o.teardownBudget
	}
	return serveTeardownBudget
}

// boundedDuration shortens d to the time left on ctx's deadline, so a phase
// can never outlive the teardown budget it shares with the other phases.
func boundedDuration(ctx context.Context, d time.Duration) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok {
		return d
	}
	remaining := time.Until(deadline)
	if remaining < 0 {
		return 0
	}
	if remaining < d {
		return remaining
	}
	return d
}

// bashBridgeWorkspace is the workspace the bash bridge mounts. Production uses
// the assembled layer workspace; a test may substitute one whose settle is slow
// enough to exercise the teardown bound.
func bashBridgeWorkspace(opts serveOptions, sandbox *bashbridge.LayerWorkspaces) bashbridge.Workspace {
	if opts.bashWorkspace != nil {
		return opts.bashWorkspace
	}
	return sandbox
}

// rejectNonSQLiteLegacyStorage guards the legacy single-store path (a Config
// built by a test or an embedder, no mount list). It never lets a PostgreSQL
// DSN reach store.Open: the kernel is SQLite-only and a PostgreSQL core would
// otherwise create a pgx pool and run migrations before the backend check.
func rejectNonSQLiteLegacyStorage(opts serveOptions) error {
	if opts.Backend != "" && opts.Backend != store.BackendSQLite {
		return fmt.Errorf("serve storage backend %q is not supported as core; the kernel binds only %q: %w",
			opts.Backend, store.BackendSQLite, store.ErrBackendUnsupported)
	}
	lower := strings.ToLower(strings.TrimSpace(opts.DSN))
	if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		return fmt.Errorf("serve storage backend: postgres cannot be the core mount; the kernel binds only %q: %w",
			store.BackendSQLite, store.ErrBackendUnsupported)
	}
	return nil
}

// runServe assembles the product server and blocks until the process is
// signalled. It is the only place that knows about every layer; the packages it
// wires stay unaware of each other's policy.
func runServe(parent context.Context, opts serveOptions) error {
	log := opts.Log
	if log == nil {
		log = slog.Default()
	}
	if opts.DSN == "" && opts.Storage.CoreMount == "" {
		return errors.New("storage is not configured: declare [[storage.mounts]] entries and set storage.core_mount in the project config")
	}
	if opts.Addr == "" {
		opts.Addr = defaultServeAddr
	}
	if opts.Runs <= 0 {
		opts.Runs = 64
	}
	if opts.LoadoutID == "" {
		opts.LoadoutID = loadout.DefaultID
	}
	if opts.LoadoutRevision <= 0 {
		opts.LoadoutRevision = 1
	}
	if opts.SystemPrompt == "" {
		opts.SystemPrompt = defaultSystemPrompt
	}
	if opts.AuthMode == "" {
		opts.AuthMode = authModeRequired
	}
	if err := validateAuthBinding(opts.AuthMode, opts.Insecure, opts.Addr); err != nil {
		return err
	}
	if opts.AuthMode == authModeRequired && opts.TenantID == uuid.Nil {
		return errors.New("server.tenant is required for auth=required")
	}
	if opts.AuthMode.usesLocalAdmin() && opts.TenantID == uuid.Nil {
		opts.TenantID = localTenantID
	}
	if err := rejectUnimplementedServeConfig(opts); err != nil {
		return err
	}
	if len(opts.SecretKey) == 0 {
		secretKey, err := ensureAuthSecret(opts.AuthMode, log)
		if err != nil {
			return err
		}
		opts.SecretKey = secretKey
		_, envErr := store.SecretKeyFromEnv(os.Getenv)
		opts.SecretKeyPersistent = envErr == nil
	}
	// The kernel binds only github.com/liustack/sqlite. A legacy DSN path (a
	// test/embedding Config without mounts) is held to the same rule BEFORE
	// store.Open: a PostgreSQL DSN must never open a pool or run migrations.
	// This runs after the pure config validation above so a bad auth/tenant
	// config is still reported as such.
	if opts.Storage.CoreMount == "" {
		if err := rejectNonSQLiteLegacyStorage(opts); err != nil {
			return err
		}
	}
	// The super-agent worker tools are captured by the host assembly during
	// Boot; the orchestrator they call is assembled later and installed through
	// this holder. A default deployment registers no report/ask tool.
	if opts.SuperagentWorkerTools == nil {
		opts.SuperagentWorkerTools = newSuperagentToolBackend()
	}

	ctx, cancel := context.WithCancel(parent)
	signalStop := func() {}
	if !opts.NoSignal {
		signalCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		ctx = signalCtx
		signalStop = stopSignals
	}
	// Cleanup order is explicit: cancel the local context first (background
	// loops gate every close), then close resources in reverse dependency order.
	// Every closer receives ONE deadline shared with the drain and HTTP shutdown
	// below, so the closer stage cannot outlive the budget the desktop exit
	// supervisor enforces. The deadline is created by the teardown path; an
	// early return (a failed start) creates one here.
	var closers []func(context.Context)
	var teardown teardownDeadline
	defer func() {
		cancel()
		signalStop()
		if teardown.ctx == nil {
			teardown.ctx, teardown.cancel = context.WithTimeout(context.Background(), opts.shutdownBudget())
		}
		defer teardown.cancel()
		for i := len(closers) - 1; i >= 0; i-- {
			closers[i](teardown.ctx)
		}
	}()

	// Bind the listener before opening the store. A bind conflict must fail
	// promptly without leaving stores, workers or loops that only stop on the
	// cancelled context. Every later consumer uses the bound address, not the
	// configured one: a pre-bound listener (test/embedding seam) keeps the
	// caller-provided port, while a wildcard or port-0 configuration must not
	// leak into logs, probes or the BrowserPort URL handed to a sidecar.
	ln := opts.Listener
	if ln == nil {
		listener, err := net.Listen("tcp", opts.Addr)
		if err != nil {
			return fmt.Errorf("listen %s: %w", opts.Addr, err)
		}
		ln = listener
	}
	opts.Addr = ln.Addr().String()
	closers = append(closers, func(context.Context) { _ = ln.Close() })
	if err := validateListener(opts.AuthMode, ln); err != nil {
		return err
	}

	// The metrics registry is created before the store so SQLite engine metrics
	// (WAL bytes, checkpoints, sync failures) can be reported from the first
	// open. The runtime/MCP sets register into the same registry below.
	metricsReg := keelmetrics.NewRegistry()
	keelmetrics.BindGoRuntime(metricsReg)
	sqliteMetrics := keelmetrics.NewSQLiteSet(metricsReg)

	// Two paths share one variable: the mount Manager owns the core store when
	// the deployment declares mounts, and the legacy single-store path (a Config
	// built by a test or an embedder) stays until slice 5 removes it. Everything
	// below uses the same *store.Store either way, so kernel, placement, board
	// and the HTTP host never learn about mounts.
	var st *store.Store
	if opts.Storage.CoreMount != "" {
		manager, err := storagemount.Open(ctx, opts.Storage, storagemount.Deps{
			TenantID:       opts.TenantID,
			DisableRLS:     opts.DisableRLS,
			SQLiteObserver: sqliteMetrics,
			Logger:         log,
		})
		if err != nil {
			return err
		}
		managerCloser := manager
		closers = append(closers, func(context.Context) {
			if err := managerCloser.Close(); err != nil {
				log.Error("close storage manager", "err", err)
			}
		})
		opened, ok := manager.Core().(*store.Store)
		if !ok {
			manager.Close()
			return errors.New("serve storage: manager core is not a store handle")
		}
		opts.StorageManager = manager
		st = opened
		// Only the modules this process actually opens are required to resolve:
		// an enabled board/superagent with a broken binding fails startup, a
		// disabled one's stale binding is a warning.
		if err := manager.RequireEnabledBindings(storagemount.EnabledBindingsScopes(
			opts.Modules.Board.Enabled, opts.Modules.Superagent.Enabled)); err != nil {
			return err
		}
		log.Info("core storage opened from a mount",
			"mount", manager.CoreMount(),
			"engine", string(manager.CoreLayout().Engine),
			"bound_scopes", len(manager.Bindings().Bindings))
	} else {
		opened, err := store.Open(ctx, store.Config{
			DSN:             opts.DSN,
			Backend:         opts.Backend,
			SQLiteTenantDir: opts.SQLiteTenantDir,
			// A cluster that forbids CREATE ROLE (a managed service) has to
			// provision the tenant role out of band; disable_rls is the explicit
			// switch for that deployment. The default is on, because RLS is the
			// schema contract.
			DisableRLS: opts.DisableRLS,
			// An upgrade from the deployment-level plugin inventory adopts those
			// rows into the serving tenant (one process = one tenant).
			PluginTenant: opts.TenantID,
			// SQLite engine governance: bounded WAL growth, fail-closed sync
			// errors and fixed-cardinality metrics. Ignored by PostgreSQL.
			SQLiteWALLimit:              opts.SQLiteWALLimit,
			SQLiteFailClosedOnSyncError: opts.SQLiteFailClosedOnSyncError,
			SQLiteObserver:              sqliteMetrics,
		})
		if err != nil {
			return fmt.Errorf("open store: %w", err)
		}
		st = opened
	}
	// The store close ignores the shared deadline on purpose: the SQLite WAL
	// checkpoint is the fact a normal exit exists to produce. The budget
	// reserves serveStoreCloseReserve for it, and a genuinely stuck close is
	// what the desktop supervisor's forced exit is for.
	closers = append(closers, func(context.Context) { closeStoreAndLog(st, log) })
	// The kernel binds only github.com/liustack/sqlite: the SQLite kernel log
	// store, tenant-file placement store and cdc/queue SSE watcher. PostgreSQL
	// is an external mount provider for non-core namespaces (board/superagent/
	// plugins), never a core backend; a non-SQLite core fails closed here with
	// the typed sentinel. Board and superagent own their namespaces and are
	// assembled below from the project document.
	backend := st.Backend()
	if backend != store.BackendSQLite {
		return fmt.Errorf("serve storage backend: unsupported core backend %q: %w", backend, store.ErrBackendUnsupported)
	}
	if opts.AuthMode.usesLocalAdmin() {
		localAdmin, err := ensureLocalIdentity(ctx, st, opts.TenantID, log)
		if err != nil {
			return fmt.Errorf("local admin identity: %w", err)
		}
		opts.LocalAdmin = localAdmin
	} else {
		if err := ensureServeTenant(ctx, st, opts.TenantID, log); err != nil {
			return fmt.Errorf("serve tenant: %w", err)
		}
		if err := ensureBootstrapEnvToken(ctx, st, opts.TenantID, log); err != nil {
			return fmt.Errorf("bootstrap token: %w", err)
		}
		if hasSuper, err := st.HasSuperAdmin(ctx); err != nil {
			return fmt.Errorf("bootstrap state: %w", err)
		} else if !hasSuper {
			log.Warn("no super admin exists: run `keel admin bootstrap` (or set KEEL_BOOTSTRAP_TOKEN) before signing in")
		}
	}
	// The built-in permission-group presets are part of the deployment's
	// authority surface: seed (idempotently) before any request can be served. A
	// failure is fatal, so the product never runs with a half-seeded preset.
	if err := ensureBuiltinGroupsSerialized(ctx, st, opts.TenantID); err != nil {
		return fmt.Errorf("seed built-in permission groups: %w", err)
	}

	// Static process plugins are configured, not discovered. The action runtime
	// starts after the serving tenant exists (recovery opens the tenant file).
	// The closer runs after the dispatcher has drained.
	staticPlugins, pluginActions, stopStaticPlugins, err := startStaticPluginAssembly(ctx, st, opts, log)
	if err != nil {
		return err
	}
	opts.StaticPlugins = staticPlugins
	opts.PluginActions = pluginActions
	if stopStaticPlugins != nil {
		closers = append(closers, func(context.Context) { stopStaticPlugins() })
	}

	// The file plugin's byte layer and its per-session execution space are built
	// before the bash manager: the bridge's workspace provider is the same object
	// the file plugin writes through to and captures from, so read/write/edit and
	// bash see one session view. The service itself is built after the kernel
	// (it commits fs.write/fs.capture); the provider resolves it lazily.
	fileStore, err := newFileStore(opts, log)
	if err != nil {
		return err
	}
	closers = append(closers, func(context.Context) {
		if err := fileStore.Close(); err != nil {
			log.Warn("close file store", "err", err)
		}
	})
	var fileService *fileplugin.Service
	bashWorkspace, err := bashbridge.NewLayerWorkspaces(bashbridge.LayerWorkspaceOptions{
		Store:   fileStore,
		Service: func() *fileplugin.Service { return fileService },
		Logger:  log,
	})
	if err != nil {
		return fmt.Errorf("bash workspace provider: %w", err)
	}
	opts.Workspace = bashWorkspace

	// Bash background jobs: the manager is a process-level singleton. Recovery
	// runs before the service graph, so no run can observe a stale "running"
	// row from a previous process. Its output uploader is separate from the
	// image uploader: bash output may be far larger than an image. The manager is
	// also the data source of the sandbox's jobs/ps/nohup commands; the bridge is
	// built first, so the adapter resolves the manager lazily.
	var bashManager *jobqueue.Manager
	jobCommands := bashbridge.NewJobCommands(bashJobCommands{manager: func() bashJobManager {
		if bashManager == nil {
			return nil
		}
		return bashManager
	}})
	// The session host-exec builder (change keel-bash-host-exec, #621; task 2.1)
	// is assembled after the sandbox catalog (below), but the job manager needs
	// the seam now: the holder resolves the builder lazily at session build.
	hostExecHolder := &hostExecStack{}
	bashManager, err = jobqueue.New(jobqueue.Options{
		Store:          st,
		SessionOptions: hostExecHolder.sessionOptions,
		Bridge:         bashbridge.New(bashbridge.Config{Workspace: bashBridgeWorkspace(opts, bashWorkspace), Commands: jobCommands}),
		Uploader: &blob.Uploader{
			Store:       st,
			CASDir:      opts.CASDir,
			TempDir:     os.TempDir(),
			PGThreshold: 1 << 20,
			MaxBytes:    1 << 30,
		},
		TenantID:    opts.TenantID,
		MaxGlobal:   envInt("KEEL_BASH_MAX_JOBS", 8),
		MaxPerGroup: envInt("KEEL_BASH_MAX_JOBS_PER_SESSION", 4),
		Logger:      log,
	})
	if err != nil {
		return fmt.Errorf("bash job manager: %w", err)
	}
	if err := bashManager.Start(ctx); err != nil {
		bashManager.Close()
		return fmt.Errorf("bash job recovery: %w", err)
	}
	closers = append(closers, func(ctx context.Context) { bashManager.CloseContext(ctx) })
	opts.Bash = bashManager
	if opts.onBashReady != nil {
		opts.onBashReady(bashManager)
	}

	limits := quota.New(host.QuotaConfig{
		RunConcurrency:  envInt("KEEL_QUOTA_RUNS", 0),
		EventsPerMinute: envInt("KEEL_QUOTA_EVENTS_PER_MINUTE", 0),
	})
	placementTenantLimit := func(ctx context.Context, tenantID uuid.UUID) (int, error) {
		resolved, err := limits.Quota(ctx, tenantID)
		if err != nil {
			return 0, err
		}
		return resolved.RunConcurrency, nil
	}
	var kernelLog kernel.LogStore
	var sqliteOpts []kernel.SQLiteOption
	if opts.Modules.Placement {
		sqliteOpts = append(sqliteOpts, kernel.WithSQLitePlacementAdmission(placementTenantLimit))
	}
	kernelLog, err = newSQLiteKernel(st, sqliteOpts...)
	if err != nil {
		return fmt.Errorf("kernel migrate: %w", err)
	}
	// The readiness contract (store.CheckReady) includes the handoff audit
	// tables. cmd/runtime applies them through its coordinator; the product
	// shell does not run the handoff coordinator, but it still owns the same
	// schema so a fresh `keel serve` can report ready. The registry is
	// idempotent and takes the same advisory lock as store/kernel migrations.
	if _, err := openHandoffRegistry(ctx, st); err != nil {
		return fmt.Errorf("handoff migrate: %w", err)
	}
	// Run concurrency is admitted durably by the placement gate below; the
	// kernel keeps the event-rate dimension so a run is never counted twice.
	kern := kernel.New(kernelLog, kernel.Options{
		Limits: limits.EventsOnly(),
		Audit:  servicehost.NewAuditSink(log, servicehost.AuditOptions{}),
	})
	// The harness admission gate is part of the boot contract: without it a run
	// would only consume the process-local worker semaphore and the group /
	// tenant durable quota would not exist. A misconfigured gate fails the boot.
	// modules.placement=false keeps the raw kernel as the admission edge and
	// assembles no placement store.
	var (
		admissionEdge kernel.Committer = kern
		placementGate *placement.Gate
		settlements   agent.SettlementObserver
	)
	if opts.Modules.Placement {
		placementRT, err := newPlacementRuntime(st, limits, kern, runtimeID(), log)
		if err != nil {
			return fmt.Errorf("placement admission gate: %w", err)
		}
		// Crash recovery for the placement queue: a queued run whose promotion was
		// lost with a previous process is promoted by this sweep (the settlement and
		// release paths handle the in-process cases).
		go placementwiring.RunQueueSweeper(ctx, placementRT, log)
		admissionEdge = placementRT.Edge
		placementGate = placementRT.Gate
		settlements = placementRT.Gate
	} else {
		log.Warn("placement module disabled: runs are admitted without a durable placement gate")
	}

	// The task log is a harness service, not a plugin: its attribution gate must
	// keep working when keel.tasks is disabled. The plugin only supplies the
	// `tasks` tool's action backend.
	taskProjection := tasklog.NewPGProjection(st)
	taskLog := tasklog.New(tasklog.Options{
		Committer:  kern,
		Reader:     kern,
		Projection: taskProjection,
		Pointers:   taskProjection,
	})

	// The SSE hub is started once the runtime is up (below): on a boot failure
	// it would hold a pool connection and park store.Close, turning a reported
	// error into a silent hang.
	hub := httpapi.NewHub(st, log)

	// Product tools are static at boot: the super-agent worker tools are added
	// when the mode is enabled (their orchestrator is installed later through
	// the same holder). Plugin tools are published after the plugin runtime
	// assembles, through Runtime.RefreshProductTools.
	// The hook bus exists before the service graph so the run telemetry
	// decorator can be installed at assembly time: the runner's
	// keel.agent.run span becomes turn.started/turn.finished with no worker
	// change.
	hooks := harnessext.NewHookBus(harnessext.HookBusOptions{Logger: log})
	// The run-control seam is created before the service graph so the worker
	// registers every attempt: the cancel endpoint can then stop an in-process
	// run instead of answering 501.
	runControl := harnessext.NewRunControlWithCanceller(storeSessions{Store: st}, storeSessions{Store: st}, log)
	// Partials are created before the service graph: the provider-stream tee
	// publishes the run's text deltas into this hub, and the SSE endpoint reads
	// them for clients that ask (?partials=1).
	partials := harnessext.NewPartialHub()

	var mcpEntries []mcp.ServerEntry
	if opts.MCPConfig != "" {
		loaded := mcp.LoadConfigFiles(opts.MCPConfig, opts.MCPProject)
		mcpEntries = loaded.Servers
		for _, message := range loaded.Errors {
			log.Warn("mcp config", "err", message)
		}
	}
	// The MCP Apps host (P2): the registry the mcp service refreshes when the
	// fleet connects, the publication bridge that republishes the MCP half of
	// the assembly, and the API surface's read model. It is created even when
	// no server is configured: an empty catalogue is a valid answer, and the
	// capability bits then honestly report an unwired-app surface.
	mcpAppsPublication := newDynamicSurface(log)
	// The MCP metric set (P4.7) registers into the boot registry created before
	// the store, so /metrics exports one fixed series set.
	// The runtime metric set (G3/G5): the worker's run-concurrency gauge and
	// completion counters are the scale evidence. `cmd/runtime` has wired the
	// same set since its W6 acceptance; `keel serve` owns a worker too, so the
	// same facts must be visible here.
	runMetrics := keelmetrics.NewSet(metricsReg)
	mcpMetrics := mcphost.NewMetrics(metricsReg)
	mcpApps := mcphost.New(mcphost.Options{
		TenantID: opts.TenantID,
		Logger:   log,
		Sinks:    mcpAppsPublication.sinks(),
		Metrics:  mcpMetrics,
		// Document fetch/validation outcomes are durable audit rows (P3.7): the
		// registry and the bridge share one table, one shape and one bound.
		Auditor: mcpAppAuditor{store: st, log: log},
	})
	mcpAppsSandboxOrigin := configuredMCPAppOrigin(log)
	// Establish the fixed series before the first server connects or a change
	// publishes, so a scrape always sees the same set.
	mcpMetrics.ServerStates(0, 0)
	mcpMetrics.SurfaceGeneration(mcpApps.Generation())
	// The tenant models document is the provider configuration source; an empty
	// path leaves provider configuration off (the legacy flat agent config
	// still normalizes to one provider + selection).
	modelsDoc, err := host.LoadModelsDocument(opts.ModelsConfig)
	if err != nil {
		return fmt.Errorf("load models config: %w", err)
	}
	// The models.csv catalog: startup loads the last validated persisted copy
	// from disk synchronously (no network I/O) and falls back to the embedded
	// catalog. The background 8-hour refresh loop starts after the runtime is
	// up; its first attempt runs one jittered interval later.
	modelCatalogCache := ""
	if home := keelHome(); home != "" {
		modelCatalogCache = filepath.Join(home, "model-catalog")
	}
	modelCatalogInterval := envDuration("KEEL_MODEL_CATALOG_REFRESH_INTERVAL", modelcatalog.DefaultInterval)
	if modelCatalogInterval <= 0 {
		modelCatalogInterval = modelcatalog.DefaultInterval
	}
	catalogRefresher, err := modelcatalog.New(modelcatalog.Options{
		CacheDir: modelCatalogCache,
		Interval: modelCatalogInterval,
		Logger:   log,
	})
	if err != nil {
		return fmt.Errorf("model catalog refresher: %w", err)
	}
	if loaded, loadErr := catalogRefresher.LoadPersisted(); loadErr != nil {
		log.Warn("persisted model catalog is not usable; serving the embedded catalog", "err", loadErr)
	} else if loaded {
		log.Info("model catalog loaded from local cache",
			"release", catalogRefresher.Status().Release,
			"sha256", catalogRefresher.Status().SHA256,
			"rows", catalogRefresher.Status().Rows)
	}
	opts.modelCatalogStatus = func() harnessapi.ModelCatalogRefreshStatus {
		status := catalogRefresher.Status()
		return harnessapi.ModelCatalogRefreshStatus{
			Source:          status.Source,
			Release:         status.Release,
			Commit:          status.Commit,
			SHA256:          status.SHA256,
			EmbeddedSHA256:  status.EmbeddedSHA256,
			Rows:            status.Rows,
			Columns:         status.Columns,
			Providers:       status.Providers,
			LastAttemptAt:   status.LastAttemptAt,
			LastSuccessAt:   status.LastSuccessAt,
			LastError:       status.LastError,
			RefreshInterval: status.RefreshInterval,
		}
	}
	// Tenant secret storage (settings > 密钥) is AES-256-GCM through the same
	// SecretBox the MCP OAuth path uses. Without KEEL_SECRET_KEY the feature is
	// disabled explicitly: the settings page reports it, writes are refused, and
	// a `secret:` model reference fails closed — nothing is ever stored in
	// plaintext.
	var secretBox *store.SecretBox
	secretReason := ""
	if !opts.SecretKeyPersistent || len(opts.SecretKey) != 32 {
		secretReason = "tenant secret storage is not enabled: KEEL_SECRET_KEY is not configured"
		log.Info("tenant secret storage disabled", "reason", "no durable deployment key")
	} else if box, err := store.NewSecretBox(opts.SecretKey); err != nil {
		secretReason = "tenant secret storage is not enabled: " + err.Error()
		log.Error("tenant secret storage disabled", "err", err)
	} else {
		secretBox = box
	}
	// The managed skill library: the tenant-scoped registry behind
	// /v1/settings/skills, `keel skills` and the `skills` tool's manage/sources
	// actions. Its active/ directory joins skill discovery, so an install reaches
	// the next run's prompt; the OnChange callback (installed after boot, when the
	// runtime exists) republishes the registry.
	skillLibrary := skilllib.New(skilllib.Options{
		Root:       opts.SkillsRoot,
		SourceRoot: opts.SkillsSourceRoot,
		Logger:     log,
	})
	opts.Skills = skillLibrary
	// Project roots are read roots: the first is the project home used by
	// module fallbacks, and every root participates in skill discovery. The
	// explicit CLI/env roots and the tenant-managed library follow, with
	// duplicates removed so one skill directory is not scanned twice.
	skillsRoots := dedupeReadRoots(opts.ProjectRoots, opts.SkillsRoots)
	if managed := skillLibrary.ActiveRoot(opts.TenantID); managed != "" {
		skillsRoots = append(skillsRoots, managed)
	}
	tenantCfg := host.TenantConfig{
		Agent: host.AgentConfig{
			Provider:     opts.Provider,
			Model:        opts.Model,
			BaseURL:      opts.BaseURL,
			Protocol:     opts.Protocol,
			SystemPrompt: opts.SystemPrompt,
		},
		Models: modelsDoc,
		Skills: host.SkillsConfig{Roots: skillsRoots},
		MCP:    host.MCPConfig{Servers: mcpServerEntries(mcpEntries)},
		Quota:  host.QuotaConfig{RunConcurrency: envInt("KEEL_QUOTA_RUNS", 0), EventsPerMinute: envInt("KEEL_QUOTA_EVENTS_PER_MINUTE", 0)},
	}
	// Boot precedence: a stored override (the settings write path's row) wins
	// over KEEL_MODELS_CONFIG; the deployment document stays the fallback a
	// reset returns to — and the fallback boot takes when the override cannot
	// be served at all (deleted secret, unset environment variable): a settings
	// row must not be able to brick the next boot.
	var overrideRevision int64
	if opts.TenantID != uuid.Nil {
		document, revision, _, found, err := st.GetModelSettings(ctx, opts.TenantID)
		if err != nil {
			return fmt.Errorf("load stored model settings: %w", err)
		}
		if found {
			log.Info("stored model settings override in effect", "revision", revision, "bytes", len(document))
			tenantCfg.Models = document
			overrideRevision = revision
		}
	}
	// The config.toml file is loaded once at startup and fails closed: an
	// unreadable or invalid document stops the process instead of leaving a
	// half-applied policy. A missing file is an empty optional document. The
	// active file version/hash and rotation facts are logged and exposed on the
	// capability document; the per-attempt capture resolver pins the file pin it
	// starts under. The run's loadout configHash is a separate identity.
	// captureDefaults is the boot tenant document BEFORE the config.toml overlay.
	// The per-attempt resolver applies the file pin itself, so a rotation that
	// removes filesystem.capture.mode must fall back through the stored document
	// to this document. Passing the already-overlaid tenantCfg here would leak
	// the removed file value into every later attempt as "boot-default".
	captureDefaults := tenantCfg
	var configFile *configfile.Loader
	if path := strings.TrimSpace(opts.ConfigFile); path != "" {
		configFile, err = configfile.Open(configfile.Options{Path: path})
		if err != nil {
			return fmt.Errorf("load %s: %w", path, err)
		}
		opts.ConfigLoader = configFile
		configStatus := configFile.Status()
		log.Info("config.toml loaded",
			"exists", configStatus.Exists, "revision", configStatus.Revision,
			"hash", configStatus.Hash, "anchorEventSeq", configStatus.AnchorEventSeq,
			"captureMode", configStatus.CaptureMode)
		if configStatus.LastRotation != nil {
			log.Info("config.toml rotation fact",
				"revision", configStatus.LastRotation.Revision,
				"hash", configStatus.LastRotation.Hash,
				"anchorEventSeq", configStatus.LastRotation.AnchorEventSeq,
				"previousRevision", configStatus.LastRotation.PreviousRevision,
				"previousHash", configStatus.LastRotation.PreviousHash)
		}
		if overlaid, applied, err := configfile.OverlayTenant(configFile.Pin(), tenantCfg); err != nil {
			return fmt.Errorf("apply %s: %w", path, err)
		} else if applied {
			tenantCfg = overlaid
		}
	} else {
		log.Info("config.toml disabled: no path resolved")
	}
	limits.Update(tenantCfg.Quota)

	// Tenant secret resolution is one closure shared by the chat provider path
	// and the media wiring: both resolve access.ref / access.env the same way,
	// so "settings says available" and "the call authenticates" cannot drift.
	tenantSecrets := tenantSecretLookup(st, secretBox, opts.TenantID, log)
	// The process telemetry hub is created before Boot so the plugin surface and
	// GET /v1/telemetry/status read the same object the run path writes to. The
	// configured values are recorded for status/approval but stay inert: the
	// OTLP exporter only exists while keel.telemetry is enabled.
	//
	// The telemetry section lives in the tenant document (PUT
	// /v1/tenants/{id}/config), not in the flag/env document built above, so it
	// must be resolved through the stored-document loader. A stored document
	// that cannot be read/parsed does not brick the harness: the boot snapshot
	// falls back to the flag/env + config.toml document, while the plugin Start
	// re-read fails closed (FAILED) instead of exporting with unintended
	// defaults.
	telemetryLoader := newTenantTelemetryLoader(st, opts.TenantID, captureDefaults, configFile)
	telemetryCfg, telemetryErr := telemetryLoader.LoadBounded(ctx)
	if telemetryErr != nil {
		log.Warn("stored tenant telemetry config is not usable; telemetry plugin enable will fail until it is fixed", "err", telemetryErr)
		telemetryCfg = servicehost.TelemetryPluginConfig(tenantCfg)
		telemetryCfg.TenantID = opts.TenantID.String()
	}
	opts.TelemetryConfig = telemetryCfg
	opts.TelemetryConfigLoader = telemetryLoader.LoadBounded
	telemetryHub := telemetry.NewHub(telemetry.HubOptions{
		TenantID: opts.TenantID.String(),
		Base:     telemetry.NoopContext,
		Logger:   log,
	})
	telemetryHub.Configure(telemetry.SummarizeConfig(opts.TelemetryConfig))
	// mediaOptions is the product-layer media seam input for one generation.
	// servicehost calls the builders per host assembly, so a settings write that
	// changes a provider reaches the next run without a restart. The HTTP client
	// and asset fetcher are shared per process: a republish must not mint a new
	// transport (and a new idle connection pool) per generation.
	mediaClient := mediaadapter.BoundedHTTPClient(0)
	mediaFetcher := mediaadapter.NewHTTPFetcher(0)
	mediaOptions := func(tenant host.TenantConfig) mediawiring.Options {
		return mediawiring.Options{
			Models: tenant.Models,
			Legacy: modelcfg.LegacyAgent{
				Provider:  tenant.Agent.Provider,
				Model:     tenant.Agent.Model,
				BaseURL:   tenant.Agent.BaseURL,
				Protocol:  tenant.Agent.Protocol,
				APIKeyRef: tenant.Agent.APIKeyRef,
			},
			Credential: func(access modelcfg.Access) (string, string) {
				return servicehost.ResolveAccessCredential(access, opts.APIKey, os.LookupEnv, tenantSecrets)
			},
			Artifacts:  fileStore,
			HTTPClient: mediaClient,
			Fetcher:    mediaFetcher,
			DeskFrames: deskFrameSource{},
		}
	}

	// The file plugin's manifest is session-scoped; its bytes are the process-wide
	// store built above and its execution space is the same per-session workspace
	// provider the bash bridge mounts.
	fileService, err = newFileService(st, kern, fileStore, log, bashWorkspace, bashWorkspace)
	if err != nil {
		return err
	}
	opts.FileService = fileService

	// The constant tool surface needs the sub-agent runner and the plugin
	// manager, both created after Boot. The getters are captured now and resolve
	// at tool-call time; no run executes before newProductLayer returns.
	var toolSubagents *harnessext.SubagentRunner
	var toolPluginManager *harnessext.Manager
	// Destructive MCP tools need a human decision. The gate refuses until the
	// product layer installs the decision broker and approval provenance after
	// Boot, so a run that starts during assembly can never execute one silently.
	mcpApproval := &mcpApprovalGate{}

	// MRTR / legacy server-request executor (P5). It is constructed before the
	// MCP connections so initialize declares exactly what this host can answer:
	// sampling is advertised only when the deployment has a model configuration,
	// elicitation only while the decision capability is enabled. The decision
	// bridge and sampler depend on services built later, so they are installed
	// after Boot and after the product layer assembles (no tool call can run
	// before then).
	samplingMode := mcphost.SamplingModeFromEnvironment(os.Getenv)
	if samplingMode != mcphost.SamplingOff && len(modelsDoc) == 0 && strings.TrimSpace(opts.Model) == "" {
		samplingMode = mcphost.SamplingOff
	}
	mrtr := mcphost.NewMRTR(mcphost.MRTROptions{
		Logger:       log,
		Auditor:      mcpAppAuditor{store: st, log: log},
		Metrics:      mcpMetrics,
		SamplingMode: samplingMode,
	})

	// The access bridge is shared by the runtime tool surface and the product
	// HTTP surface: one authorizer, one grant/relation read path, one audit
	// stream. The tool seam must exist before Boot because the runner pins it
	// with the generation.
	accessBridge, err := accesswire.NewBridge(st, log)
	if err != nil {
		return fmt.Errorf("access bridge: %w", err)
	}
	toolAccess, err := toolauth.New(accessBridge, log)
	if err != nil {
		return fmt.Errorf("tool access: %w", err)
	}
	// The Owner Bot's model-facing create_bot/create_team path. The backend is
	// built before Boot because the host assembly captures the tool instance;
	// setServedSource runs after Boot and reads the live registry.
	ownerToolBackend := newOwnerToolBackend(st, accessBridge, log)

	// The model-facing browser tool (change keel-model-browser-tool, S2.5/S2.6).
	// The host BrowserPort runtime is built later by newPluginSurface, so the
	// backend resolves it lazily through this holder; before the runtime is set
	// every call fails closed with not_wired.
	if opts.browserRuntime == nil {
		opts.browserRuntime = &browserRuntimeHolder{}
	}
	browserToolBackend := newBrowserToolBackend(opts.browserRuntime, accessBridge, log)

	// The sandbox capability (change keel-sandbox): definitions, the rule
	// language and the bashbridge-backed runner. It is built before Boot because
	// the host assembly captures the sandbox tool instance. Host roots are a
	// deployment configuration; with none configured the default install exposes
	// no host directory and only virtual sandboxes can be created. Host devices
	// also require platform support: on Windows the host filesystem is a stub.
	sandboxCatalog, err := sandbox.NewCatalogWithHost(
		sandboxHostRoots(os.Getenv("KEEL_SANDBOX_HOST_ROOTS")),
		sandboxForbiddenRoots(opts.CASDir),
		sandboxHostPathDirs(os.Getenv("KEEL_SANDBOX_HOST_PATH")),
		sandboxHostCommandNames(os.Getenv("KEEL_SANDBOX_HOST_COMMANDS")),
		bashbridge.DefaultCommandNames(),
	)
	if err != nil {
		return fmt.Errorf("sandbox catalog: %w", err)
	}
	sandboxHostDevices := len(sandboxCatalog.HostRoots) > 0 && bashbridge.HostDevicesSupported()
	sandboxHostCommands := len(sandboxCatalog.HostCommandPaths) > 0
	// The guardian decision transport is built before the service and its tool
	// because both capture it. It is bound to the product decision broker after
	// Boot (newProductLayer); until then it fails closed with
	// guardian_unavailable. The resolver reads the durable sub-agent parent chain
	// and session ownership, so the decision lands on the owning parent Bot's
	// session, not on the child that is blocked inside the run.
	sandboxGuardian := sandboxguardian.New(sandboxguardian.Options{
		Sessions: sandboxguardian.StoreSessions{Store: st},
		Logger:   log,
	})
	sandboxService, err := sandbox.NewService(sandbox.ServiceOptions{
		Catalog:  sandboxCatalog,
		Guardian: sandboxGuardian,
		Logger:   log,
	})
	if err != nil {
		return fmt.Errorf("sandbox service: %w", err)
	}
	// Session bash host-exec (change keel-bash-host-exec, #621; S2 tasks 2.5/2.7):
	// the guardian transport for host-exec rules posts on the declaring policy
	// subject's parent session; it is bound to the decision broker after Boot like
	// sandboxGuardian. The session builder reuses the sandbox catalog's host
	// executable roots and forbidden roots (one deployment allowlist) and no new
	// env var is introduced.
	hostExecGuardian := hostexecguardian.New(hostexecguardian.Options{
		Sessions: hostexecguardian.StoreSessions{Store: st},
		Logger:   log,
	})
	opts.hostExecGuardian = hostExecGuardian
	hostExecBuilder, err := newHostExecStack(st, sandboxService, hostExecGuardian, log)
	if err != nil {
		return fmt.Errorf("session host-exec builder: %w", err)
	}
	hostExecHolder.set(hostExecBuilder)

	// The recovery/guardrail policy is read per attempt by the runner and per
	// scan by the supervisor. One reader keeps both halves on the same document;
	// a rotation therefore changes later attempts only.
	policyReader := newSupervisorPolicyReader(log)
	// manual/never must win before the worker starts claiming; this pass is a
	// no-op for auto.
	if err := parkDisabledBeforeBoot(ctx, st, kern, policyReader, log); err != nil {
		return fmt.Errorf("supervisor pre-boot park: %w", err)
	}
	// keel.spill's durable seam: pruned tool results are tenant blobs, stored and
	// read through the same uploader/reader as attachments. It is built before
	// Boot because the runner pins the seam with the loadout generation.
	spillStore := spillblob.New(
		&blob.Uploader{Store: st, CASDir: opts.CASDir, TempDir: os.TempDir()},
		// The reader must see the same CAS directory as the uploader: payloads
		// above the uploader's PG threshold are stored as CAS files, and a
		// reader without CASDir cannot recover them.
		&blob.ImageSource{Store: st, Reader: blob.NewReaderWithCAS(st, 256, 1, opts.CASDir)},
	)
	// The session checkpoint policy service is built before Boot (the runner
	// pins the resolver with the generation) and follows the live runtime once
	// Boot returns, so a tenant reload is visible to the next policy read.
	var liveCheckpointRuntime atomic.Pointer[servicehost.Runtime]
	initialCheckpointPolicy := servicehost.CheckpointPolicyFor(tenantCfg)
	sessionPolicies := sessionpolicy.New(st, func() compaction.CheckpointPolicy {
		if current := liveCheckpointRuntime.Load(); current != nil {
			return current.CheckpointPolicy()
		}
		return initialCheckpointPolicy
	})
	rt, err := servicehost.Boot(ctx, servicehost.Config{
		Metrics: runMetrics,
		// Every provider request is accounted in the existing usage ledger. The
		// recorder is the ledger's production caller; there is no second
		// accounting path.
		Usage: usagewiring.NewRecorder(st),
		// The session checkpoint policy is the tenant ceiling narrowed by the
		// session's stored override. The closure follows the live generation, so
		// a tenant reload changes later decisions without a restart.
		CheckpointPolicies: sessionPolicies,
		Memory:             servicehost.MemoryOptions{Spill: spillStore},
		// Every model tool call is authorized against the session's principal
		// (Bot Account ∩ Harness) before it executes (A4.2b1).
		ToolAccess:      toolAccess,
		GuardrailPolicy: policyReader.guardrails,
		// The capture policy is resolved once per attempt from the stored tenant
		// document over the PRE-overlay boot document, and the config.toml pin
		// is applied last by the resolver. The generation tenant keeps the boot
		// overlay, but it must not become the resolver's default: a rotation that
		// removes the file setting falls back to the stored/boot document.
		CapturePolicy: newRunCaptureResolver(st, captureDefaults, opts.Workspace, configFile),
		// A settled attempt frees a placement slot: the gate promotes the FIFO
		// queue head and records the observed duration for the ETA. A disabled
		// placement module leaves the observer nil.
		Settlements: settlements,
		Seams: servicehost.Seams{
			// The run loop keeps the raw kernel: its read-marker/checkpoint
			// capabilities are derived from the concrete committer, and the
			// placement gate only owns native input, not run.finished commits.
			Committer: kern,
			Reader:    kern,
			Leases:    kern,
			External:  kern,
			Runs:      st,
			Limits:    limits,
			Logger:    log,
		},
		Tenant: tenantCfg,
		// The telemetry hub is process-level: its exporters survive a loadout
		// reload, and the plugin/serve layers hold the same pointer.
		TenantID:  opts.TenantID,
		Telemetry: servicehost.TelemetryOptions{Hub: telemetryHub},
		// The deployment document stays the boot fallback: a stored override
		// whose credentials no longer resolve falls back to it instead of
		// failing the deployment (the rejection is surfaced on the settings
		// read).
		DeploymentModels: modelsDoc,
		OverrideRevision: overrideRevision,
		// The MCP app context (P5.5): read per attempt, merged into the last user
		// message as <mcp_app_context>, never written to the ledger.
		SessionContexts: func(ctx context.Context, scope kernel.Scope) []agentcore.Content {
			rows, err := st.ListMCPAppContexts(ctx, scope.TenantID, scope.SessionID)
			if err != nil {
				log.Warn("load mcp app context", "session_id", scope.SessionID, "err", err)
				return nil
			}
			contexts := make([]mcphost.AppContext, 0, len(rows))
			for _, row := range rows {
				contexts = append(contexts, mcphost.AppContext{
					AppID:      row.AppID,
					Content:    row.Content,
					Structured: row.Structured,
				})
			}
			return mcphost.RenderAppContexts(contexts)
		},
		// Freeze stop point: after an in-flight provider result commits, the loop
		// must not execute its tool calls or start another provider request.
		SessionFrozen: func(ctx context.Context, scope kernel.Scope) bool {
			state, err := st.ReadSessionWriteState(ctx, scope.TenantID, scope.SessionID)
			if err != nil {
				// Fail closed: a state read failure must not let a run keep writing.
				return true
			}
			return state.Frozen()
		},
		// A forked session's transcript prefix is read from the parent log (a
		// reference, never a copy). The store owns the durable fork fact.
		ForkPrefixes: st,
		Options: loadout.Options{
			ID:             opts.LoadoutID,
			Revision:       opts.LoadoutRevision,
			Worker:         !opts.NoWorker,
			RunConcurrency: opts.Runs,
			// The process owns a telemetry hub; the run path must bind it even
			// when the tenant document carries no telemetry section, so plugin
			// enable/disable and /v1/telemetry/status act on the same hub.
			Telemetry: telemetryHub != nil,
		},
		RuntimeID:   runtimeID(),
		Concurrency: opts.Runs,
		Prompt:      servicehost.PromptOptions{Preamble: opts.SystemPrompt},
		MCP: servicehost.MCPOptions{
			Entries: mcpEntries,
			ConnectOptions: mcp.ConnectOptions{
				ClientName:    "keel",
				ClientVersion: version,
				Logger:        log,
				// P5.4: the configured dialect gate. Empty means the deployment
				// default (auto unless KEEL_MCP_PROTOCOL_ERA says otherwise; an
				// invalid value fails closed to legacy).
				Era: mcp.EraFromEnvironment(os.Getenv),
			},
			Registry: mcpApps,
			// P5.2/P5.3: the shared MRTR executor. The mcp service derives the
			// declared capabilities from it and uses it for legacy server
			// requests.
			MRTR: mrtr,
			// P4: the notification surface. The dispatcher classifies every
			// notification, coalesces catalogue changes into one republish and
			// keeps one listen stream per modern server. The hook event makes a
			// republish observable without changing a running run's tool set.
			Events: &mcphost.EventsOptions{
				Logger:  log,
				Auditor: mcpAppAuditor{store: st, log: log},
				Metrics: mcpMetrics,
				OnSurfaceChanged: func(change mcphost.SurfaceChange) {
					payload := harnessext.HookPayload{
						Event:    harnessext.HookMCPSurfaceChanged,
						TenantID: opts.TenantID.String(),
					}
					payload.SetData("generation", fmt.Sprintf("%d", change.Generation))
					payload.SetData("servers", strings.Join(change.Servers, ","))
					payload.SetData("kinds", strings.Join(change.Kinds, ","))
					payload.SetData("added", strings.Join(change.Added, ","))
					payload.SetData("removed", strings.Join(change.Removed, ","))
					hooks.Emit(payload)
				},
				ListenOptions: mcp.ListenOptions{OnDiagnostic: func(message string) {
					log.Warn("mcp listen", "detail", message)
				}},
			},
		},
		LLM: servicehost.LLMOptions{
			APIKey:       opts.APIKey,
			LookupEnv:    os.LookupEnv,
			LookupSecret: tenantSecrets,
			// Outbound image resolution (keel-ga §3 provider-files): events carry
			// only a blobId, and the worker streams the bytes here before the
			// request leaves. Without it an image reference degrades to a named
			// text notice instead of a silent drop.
			Images: &blob.ImageSource{Store: st, Reader: blob.NewReaderWithCAS(st, 256, 1, opts.CASDir)},
			// Prefix under which a provider may fetch images itself; empty means
			// the url form degrades to file_id/base64 rather than emitting a URL
			// the provider cannot reach.
			PublicBaseURL: os.Getenv("KEEL_PUBLIC_BASE_URL"),
		},
		// The execution binding reads the tenant's Bot/TeamBot/Profile/Role graph.
		// A run is always owned by a Bot; there is no deployment-prompt fallback
		// for an unowned session (fail closed).
		Bindings: servicehost.BindingsOptions{
			Reader:   st,
			TenantID: opts.TenantID,
			// A team captain is not just a label: its default model must be an
			// executable llm model. The closure reads the current generation, so
			// a settings write changes the gate without a restart.
			Models: func() []modelcfg.ModelView {
				current := liveCheckpointRuntime.Load()
				if current == nil || current.Models() == nil {
					return nil
				}
				return current.Models().ModelViews()
			},
		},
		External: servicehost.ExternalOptions{
			LookupEnv: os.LookupEnv,
			Environ:   os.Environ(),
			Stderr:    os.Stderr,
		},
		Product: servicehost.ProductOptions{
			// The super-agent worker tools are product extras, not part of the
			// constant eleven-tool builtin surface: they are registered only
			// when KEEL_SUPERAGENT_SOURCE enables the mode. A non-worker
			// session in an enabled deployment still sees them and gets a
			// typed fail-closed refusal.
			ExtraTools: append(superagentWorkerModelTools(opts.SuperagentWorkerTools),
				toolsurface.NewOwnerTool(ownerToolBackend),
				toolsurface.NewSandboxTool(newSandboxToolBackend(sandboxService, accessBridge, sandboxGuardian, log)),
				toolsurface.NewBrowserTool(browserToolBackend)),
			// Media tools: image_generate/video_generate/speech_tts/speech_stt/
			// decision_ask/vision_ground over the tenant's providers, with
			// generated bytes in this process's layerfs. Build reports per-family
			// state; a configured-but-unusable family is logged here and still
			// fails closed at the tool boundary.
			MediaTools: func(tenant host.TenantConfig) ([]agentcore.AgentTool, error) {
				result := mediawiring.Build(mediaOptions(tenant))
				for _, issue := range result.Issues {
					log.Warn("media wiring", "field", issue.Field, "reason", issue.Message)
				}
				if summary := result.Summary(); summary != "" {
					log.Info("media tools assembled", "families", summary)
				}
				return result.Tools, nil
			},
			// The settings write path's media/decision check: a decision binding
			// that fails Preflight is refused before the document is stored.
			ValidateMedia: func(tenant host.TenantConfig) []modelcfg.Issue {
				return mediawiring.ValidateModels(mediaOptions(tenant))
			},
			WrapTelemetry: func(base telemetry.Context) telemetry.Context {
				return &harnessext.TurnTelemetry{Base: base, Hooks: hooks}
			},
			WrapStream: func(base provider.StreamFn) provider.StreamFn {
				return harnessext.StreamTee(base, partials)
			},
			// The run's committed answer is the boundary the partial preview
			// is bound to: the SSE handler only resumes a snapshot whose own
			// assistant.message seq is already behind the client's watermark.
			OnMessageCommitted: func(scope kernel.Scope, seq int64, text string) {
				partials.CommitMessage(scope.TenantID, scope.SessionID, seq, text)
			},
			// The live preview is cleared only after the run's loop exits, i.e.
			// after the assistant.message the buffered MessageEnd triggers is
			// committed. Clearing it in the stream decorator would race that
			// commit and make every resume snapshot an empty draft.
			OnStreamSettled: func(scope kernel.Scope) {
				partials.ClearSnapshot(scope.TenantID, scope.SessionID)
			},
			RunControl: runControl,
			ToolBackends: toolsurface.Backends{
				Bash:     bashSessionBackend{inner: harnessext.ShellBackend{Manager: func() *harnessext.Manager { return toolPluginManager }}},
				Agents:   harnessext.AgentBackend{Runner: func() *harnessext.SubagentRunner { return toolSubagents }},
				Creation: harnessext.CreationBackend{Manager: func() *harnessext.Manager { return toolPluginManager }},
				Tasks: harnessext.TasksBackend{
					Manager: func() *harnessext.Manager { return toolPluginManager },
					Service: taskLog,
				},
				Approve: harnessext.ApproveBackend{Manager: func() *harnessext.Manager { return toolPluginManager }},
				Notify:  harnessext.NotifyBackend{Manager: func() *harnessext.Manager { return toolPluginManager }},
				Files:   harnessext.FileBackend{Manager: func() *harnessext.Manager { return toolPluginManager }},
				// The skill library is the tenant-scoped registry behind
				// `skills manage`/`sources` and the settings page.
				Skills: skillLibrary,
				// MCP notifications/progress reach the tool row through the same
				// transient bus as token deltas (P4.5). The frame is advisory and
				// never enters the ledger.
				MCPProgress: func(scope agentcore.ToolRunScope, toolCallID string, progress mcp.ProgressNotification) {
					tenantID, tenantErr := uuid.Parse(scope.TenantID)
					sessionID, sessionErr := uuid.Parse(scope.SessionID)
					if tenantErr != nil || sessionErr != nil {
						return
					}
					partials.PublishMCPProgress(tenantID, sessionID, toolCallID, progress)
				},
				// Destructive MCP tools open a durable human decision and execute
				// only after "Allow". The gate is bound to the product decision
				// broker right after the product layer assembles.
				MCPApproval: mcpApproval.Approve,
			},
		},
	})
	if err != nil {
		hooks.Close()
		return fmt.Errorf("assemble service loadout: %w", err)
	}
	liveCheckpointRuntime.Store(rt)
	// The registry is assembled: the Owner tool may now validate requested
	// Harness tool names against the live assembly. Reading through a source
	// instead of a snapshot keeps validation correct after plugin install or a
	// tenant reassembly.
	ownerToolBackend.setServedSource(func() []string { return ownerBotTools(rt) })
	// The captain preflight reads the same live projection the start gate uses:
	// a team captain must resolve to an executable llm default model.
	ownerToolBackend.setModelViews(func() []modelcfg.ModelView {
		if rt == nil || rt.Models() == nil {
			return nil
		}
		return rt.Models().ModelViews()
	})
	closers = append(closers, func(ctx context.Context) {
		closeCtx, closeCancel := context.WithTimeout(ctx, serveShutdownTimeout)
		defer closeCancel()
		if err := rt.Close(closeCtx); err != nil {
			log.Warn("close service loadout", "err", err)
		}
	})
	// The background model catalog refresh loop: non-blocking (the first fetch
	// runs after one jittered interval, never at startup), and a successful swap
	// reassembles the current model generation so resolution uses the new
	// catalog without a restart. A failed fetch/validation logs and keeps the
	// previous catalog; it never affects boot or the run path.
	catalogRefresher.SetOnCatalogApplied(func(ctx context.Context) error {
		return rt.RefreshModelCatalog(ctx)
	})
	closers = append(closers, func(context.Context) { catalogRefresher.Stop() })
	catalogRefresher.Start(ctx)
	// The runtime is up: the sampling executor now points at this generation's
	// model service (the same seam the runner uses, never a second provider
	// path). A deployment without a model leaves it nil and sampling fails
	// closed.
	mrtr.SetSampler(rt.MCPSampler())
	// The skill library's writes (install/update/pin/remove) republish the
	// prompt registry: the active/ directory is a discovery root, so a new skill
	// is indexed before the next run claims. The callback runs after the
	// library's write lock is released from the caller's perspective (the write
	// has landed), and a refresh failure leaves the previous registry in place —
	// the settings write itself still succeeded and says so.
	skillLibrary.SetOnChange(func() {
		warnings, err := rt.RefreshSkills()
		if err != nil {
			log.Warn("skill refresh failed; the previous registry keeps serving", "err", err)
			return
		}
		for _, warning := range warnings {
			log.Warn("skill discovery", "warning", warning.String())
		}
	})
	// The runtime is up: the SSE hub may hold its pool connection now.
	go hub.Run(ctx)
	// The MCP half was buffered while the graph activated (mcpService.Start
	// publishes before the runtime value exists): replay it now, so the first
	// assembly the plugin layer builds already composes both halves.
	mcpAppsPublication.attach(rt)
	if rejected, ok := rt.RejectedModelsOverride(); ok {
		log.Warn("the stored model settings override was rejected at boot; serving the deployment document",
			"revision", rejected.Revision, "reason", rejected.Reason)
	}

	// --- product layer (keel-agent) ---
	// The web build is resolved before the product layer so the layer can hand
	// the published theme.json (copied from web/theme.solid-glass.json) to plugins.
	static := newStaticHandler(opts.WebDir, log)
	if !static.available() {
		log.Warn("web build not found; keel serve answers 404 for non-API paths", "web_dir", opts.WebDir,
			"hint", "build the NSH web target into web/dist")
	}
	// The edge quota enforcer is built before the product layer: the tenant's
	// quota projection reports the same counters the stream and upload paths
	// enforce, so "my usage" and "why was I refused" cannot disagree.
	edge := newEdgeQuota(st)
	// One upload bound for every input path: the HTTP upload handler, the
	// attachment re-check and the MCP ui/message bridge read the same number.
	uploadLimit := httpapi.DefaultMaxUpload
	hostTheme := loadHostTheme(static.root, log)

	// --- board (keel-plugin-split) ---
	// The board is an independent plugin and storage surface selected by
	// [modules.board]. Whether it is ON is module config; WHERE its data lives
	// is the board binding. A disabled module opens no storage and keeps the
	// route shape (404 board_disabled); an enabled module resolves its mount
	// first, then opens the adapter and configuration namespace or fails startup
	// with a typed error naming the scope, the mount and the config.
	boardScope := boardBindingFor(opts, storageregistry.ScopeBoard)
	boardCfg, err := boardConfigFromBinding(opts.Modules.Board, boardScope)
	if err != nil {
		return err
	}
	// The board configuration namespace follows the RLS policy of the mount the
	// board is BOUND to, not the core mount's: storage.disable_rls is per mount,
	// so a SQLite core deployment serving the board from a PostgreSQL mount that
	// forbids CREATE ROLE must release the guard for the board too. The mapping
	// above already carries that mount policy; the deployment-wide switch ORs on
	// top of it.
	boardCfg.DisableBoardConfigRLS = boardCfg.DisableBoardConfigRLS || opts.DisableRLS
	boardWiring := disabledBoardWiring()
	if boardCfg.Enabled {
		surface, openErr := openBoardProjectModule(ctx, boardCfg, boardModuleDeps{
			Access:    accessBridge,
			Store:     st,
			TenantID:  opts.TenantID,
			Logger:    log,
			SecretBox: secretBox,
			BlobDir:   opts.CASDir,
		})
		if openErr != nil {
			return openErr
		}
		boardWiring = boardWiringForSurface(surface)
	}
	boardSurface := boardWiring.Surface
	boardHandler := boardWiring.API
	boardWebhook := boardWiring.Webhook
	if boardSurface != nil {
		// The surface owns its adapter, configuration namespace provider and
		// background loops. LIFO cleanup closes it before the core store.
		closers = append(closers, func(context.Context) { boardSurface.Close() })
		// RLS is PostgreSQL-only. A SQLite board file must never be handed to
		// pgx for this check (or any other): the board adapter owns it.
		if boardSurface.Backend() == boardintegration.BackendPostgres {
			if bypass, err := boardintegration.RoleBypassesRLS(ctx, boardSurface.DSN()); err != nil {
				log.Warn("board role privilege check failed", "detail", "row-level security may not be enforced")
			} else if bypass {
				log.Warn("board PostgreSQL role bypasses row-level security",
					"detail", "use a non-superuser, NOBYPASSRLS role for the board DSN")
			}
		}
	}

	// Local self-update: only a local product may replace the binary it runs
	// from. The manager serializes check/apply and its relaunch callback joins
	// the serve drain below, so the helper starts the new binary after this
	// process exits.
	restartRequested := make(chan struct{}, 1)
	if opts.UpdatesEnabled && opts.AuthMode.usesLocalAdmin() {
		opts.Updates = selfupdate.NewManager(selfupdate.Options{
			CurrentVersion:  version,
			Home:            keelHome(),
			AssetStem:       updateAssetStem,
			RequestRelaunch: true,
			RelaunchArgs:    os.Args[1:],
			OnRelaunch: func() {
				select {
				case restartRequested <- struct{}{}:
				default:
				}
			},
		})
	}
	// Blob uploader and the server-side URL fetch service (issue #391). Both are
	// built before the product layer: /v1/capabilities publishes the very budget
	// POST /v1/files/fetch enforces (issue #404), and the thumbnailer below
	// attaches to this same uploader.
	blobUploader := &blob.Uploader{Store: st, CASDir: opts.CASDir, TempDir: os.TempDir()}
	fetchService, err := fetchurl.New(fetchurl.Options{
		Uploader:     blobUploader,
		StorageQuota: edge,
	})
	if err != nil {
		return fmt.Errorf("url fetch: %w", err)
	}
	fetchLimits := fetchLimitsOf(fetchService)
	product, err := newProductLayer(ctx, st, hub, kern, admissionEdge, placementGate, rt, hooks, runControl, partials, taskLog, fileStore, opts, secretBox, secretReason,
		accessBridge, sandboxService, sandboxHostDevices, sandboxHostCommands, mcpApps, mcpAppsSandboxOrigin, hostTheme, edge, uploadLimit, fetchLimits, mcpMetrics, mrtr,
		newManualCompactor(rt.Binding(), st, kern, log), sessionPolicies, boardSurface, log)
	if err != nil {
		return err
	}
	toolSubagents = product.subagents
	toolPluginManager = product.pluginManager
	// The decision broker and approval provenance now exist: destructive MCP
	// calls can ask a human instead of refusing for lack of a seam.
	mcpApproval.bind(product.decisions, product.approvals, log)
	// The sandbox guardian uses the same decision broker and provenance: a
	// guardian rule opens a real pending decision on the owning parent Bot's
	// session instead of denying for lack of a transport.
	sandboxGuardian.Bind(product.decisions, product.approvals, log)
	// The session bash host-exec guardian uses the same decision broker and
	// provenance: a guardian rule opens a pending decision on the declaring
	// authority's parent session.
	hostExecGuardian.Bind(product.decisions, product.approvals, log)
	// The OwnerBot hostExec policy option (change keel-bash-host-exec, #621; S3
	// task 3.3) uses the same deployment executable roots and decision broker:
	// executable selectors are validated against the sandbox catalog roots and a
	// loosening update needs an operator-answered approval.
	ownerToolBackend.setHostExecPolicy(sandboxService.HostExecutableRoots(), sandboxService.ForbiddenRoots(), product.decisions)
	closers = append(closers, func(ctx context.Context) { product.close(ctx) })
	// External media jobs (jixoai/keel#487): a durable, tenant-scoped job
	// journal whose worker runs the current generation's video_generate tool.
	// The builder is called per attempt, so a model settings write reaches the
	// next job without a restart. Its closer is appended after the product
	// closer, so LIFO teardown stops job workers before the product services.
	mediaJobService, err := newMediaJobService(opts, func() (*mediaadapter.VideoTool, error) {
		result := mediawiring.Build(mediaOptions(rt.TenantConfig()))
		for _, tool := range result.Tools {
			if video, ok := tool.(*mediaadapter.VideoTool); ok {
				return video, nil
			}
		}
		return nil, errors.New("no video model is configured for this tenant")
	}, func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
		// A caller-supplied session must belong to this tenant. The job is an
		// external resource; it cannot invent a layerfs owner namespace.
		_, exists, err := st.SessionOwner(ctx, tenantID, sessionID)
		return exists, err
	}, mediaJobReferenceValidator(fileStore), log)
	if err != nil {
		return fmt.Errorf("media jobs: %w", err)
	}
	mediaJobService.Start(ctx)
	closers = append(closers, func(ctx context.Context) { mediaJobService.CloseContext(ctx) })
	if opts.teardownCloser != nil {
		closers = append(closers, opts.teardownCloser)
	}

	// Automatic recovery is default behavior, not a button: scan every
	// non-terminal run before the listener opens, record the recovery facts and
	// keep reconciling failed runs in the background. The worker's claim/lease
	// path remains the execution engine; this only orchestrates and audits.
	if _, err := newRecoverySupervisor(ctx, st, kern, rt, product, policyReader, log); err != nil {
		return fmt.Errorf("recovery supervisor: %w", err)
	}

	// The stop request cancels its open decisions inline. This bounded sweep is
	// the crash-recovery backstop for a process that died after the Run row
	// became terminal-canceled but before that cancellation committed. It starts
	// after the supervisor's startup scan; only decisions whose own Run is
	// already canceled are touched. A Run left canceling without an executing
	// Attempt is recovery scope (tasks 3.2/3.6), not silently guessed here.
	go runDecisionCancelReconcile(ctx, st, product.decisions, log)

	// Drain is the same edge contract the runtime uses: new requests get 503 +
	// Retry-After, every open SSE stream receives the drain frame and closes at
	// the configured rate. keel serve owns the worker, so draining also stops
	// claiming.
	//
	// The desktop product additionally needs a MODE-aware drainer: its
	// POST /v1/runtime/stop must begin an explicit shutdown drain (new writes
	// answer 503) before the host exits, and the in-place upgrade's wait reads
	// that state. A serve/daemon keeps the plain SIGTERM-like drainer, which
	// has no modes to report.
	var drainer drainerBegin
	if opts.LocalDesktop {
		drainer = httpapi.NewModeDrainer(3000, 200)
	} else {
		drainer = httpapi.NewDrainer(3000, 200)
	}
	streamMetrics := &stream.Metrics{}
	keelmetrics.BindQueueDepth(metricsReg, st)
	keelmetrics.BindStreams(metricsReg, func() int64 { return streamMetrics.StreamsActive.Load() })
	// Readiness probes are expensive under load, so the handler caches them for
	// a short TTL and shares one in-flight probe. The metric set makes the probe
	// cost and the cache hit rate visible (issue #73).
	readyMetrics := keelmetrics.NewReadySet(metricsReg)
	// Blob lifecycle (keel-ga §5). The uploader queues supported images and
	// wakes the generator; the generator's own uploader is bare so a thumbnail
	// never queues itself. The sweeper reaps TTL-expired, unreferenced blobs
	// (metadata -> chunks -> CAS) and retries a crashed unlink through its
	// orphan scan. Both loops stop with the serve context.
	blobReader := blob.NewReaderWithCAS(st, 256, 1, opts.CASDir)
	thumbnails := blob.NewThumbnailer(st, blob.NewReaderWithCAS(st, 4, 1, opts.CASDir), blobUploader, log)
	thumbnails.Interval = envDuration("KEEL_BLOB_THUMB_INTERVAL", blob.ThumbDefaultInterval)
	blobUploader.Thumbnails = thumbnails
	go thumbnails.Run(ctx)
	blobGC := blob.NewSweeper(st, opts.CASDir, log)
	blobGC.Interval = envDuration("KEEL_BLOB_GC_INTERVAL", blob.DefaultGCInterval)
	blobGC.OrphanInterval = envDuration("KEEL_BLOB_ORPHAN_INTERVAL", blob.DefaultOrphanInterval)
	go blobGC.Run(ctx)
	// Run/attempt history retention (keel-durable-run-lifecycle): nonterminal
	// rows are never touched; terminal history follows the 90d/min-30d window.
	go st.RunRunHistoryRetention(ctx, envDuration("KEEL_RUN_RETENTION_INTERVAL", time.Hour), log)
	// Prometheus text at /metrics: the fixed runtime/MCP set registered at
	// boot (P4.7), plus the board families when the board surface is enabled.
	var metricsExporter httpapi.MetricsExporter = metricsReg
	if boardSurface != nil {
		metricsExporter = boardSurface.Expo(metricsReg)
	}
	// MCP OAuth sign-in: enabled only when the deployment configured the secret
	// key, an https callback URL and KEEL_ADMIN_KEY. Credentials persist through
	// the tenant store on both dialects; absent configuration leaves the shared
	// routes at their truthful 503 instead of pretending sign-in is available.
	mcpOAuthConfig := serveMCPOAuth(st, opts.TenantID, mcpEntries, secretBox, rt.ReconnectMCP, log)
	api := httpapi.New(httpapi.Config{
		Store:     st,
		Hub:       hub,
		Edge:      admissionEdge,
		Placement: placementGate,
		Events:    rt.Projection(),
		Blobs:     blobReader,
		Uploader:  blobUploader,
		URLFetch:  fetchService,
		Scheduler: stream.NewScheduler(256),
		Admitter:  stream.NewAdmitter(200, 400),
		Limiter:   stream.NewLimiter(0),
		Metrics:   streamMetrics,
		// MCP OAuth sign-in endpoints: nil answers 503.
		MCPOAuth: mcpOAuthConfig,
		// The input path re-checks the tenant's stored bytes before accepting an
		// attachment reference. The upload middleware already enforces the same
		// ceiling; this seam keeps the two from disagreeing (a lowered quota).
		Quota:     edge,
		MaxUpload: uploadLimit,
		// Prometheus text at /metrics: the fixed runtime/MCP set registered at
		// boot (P4.7).
		MetricsExporter: metricsExporter,
		Ready:           st,
		ReadyMetrics:    readyMetrics,
		Drain:           drainer,
		// The tray client's product-exit request (issue #75). nil for serve,
		// daemon and the browser fallback: those keep the signal-driven
		// lifecycle and the route answers 503.
		DesktopExit: opts.DesktopExit,
		// The local desktop publishes its install identity and accepts a loopback
		// graceful stop (issue #74). Both stop routes share one teardown; see
		// serveOptions.Stop.
		InstanceHome:    localInstanceHome(opts.LocalDesktop),
		InstanceVersion: localInstanceVersion(opts.LocalDesktop),
		LocallyOwned:    opts.LocalDesktop,
		Stop:            opts.Stop,
		Logger:          log,
		CASDir:          opts.CASDir,
		Product:         product.api,
		// External media jobs (jixoai/keel#487): the same process-wide durable
		// journal the serve layer started; nil would answer 503. Job-scoped
		// artifact reads use the same owner-checked layerfs reader as the
		// session artifact route.
		MediaJobs:         mediaJobService,
		MediaJobArtifacts: sessionArtifactsFor(fileStore),
		SessionOwner:      newSessionOwner(st, product.access),
		SessionCreator:    newAccountSessionOwner(st, product.access),
		// Plugin approvals live in a per-tenant derived session; a client must
		// not be able to create that row and mint questions there.
		ReservedSessionID: serveReservedSessionID,
		// A tenant created through the operator API gets the same built-in
		// permission-group presets as the serving tenant at boot (idempotent).
		TenantCreated: func(ctx context.Context, tenantID uuid.UUID) error {
			return ensureBuiltinGroupsSerialized(ctx, st, tenantID)
		},
		// A4.2a: every /v1 route is gated by the single route permission matrix
		// before its handler runs. The startup check below refuses to serve when a
		// registered route is missing from the matrix.
		Access:        product.access,
		AuditRelation: product.access.AuditRelation,
		Partials:      harnessapi.PartialSource(product.partials),
		// The selection vocabulary is read from the CURRENT generation at call
		// time: a settings write installs a new model service, and the input edge
		// must accept exactly what that generation can run. A runtime without
		// provider configuration still refuses every selection.
		//
		// The execution binding (botId/teamBotId) is part of that same gate: the
		// submit path resolves it exactly as an attempt would (existence, archive,
		// seal) and merges the agent's default model into a fact that named none,
		// so "what the edge accepts" stays "what the next attempt runs". The
		// session-aware form resolves against the session's own owner/captain,
		// which is what the attempt will actually run.
		ValidateSelection:        selectFromCurrentGeneration(rt),
		ValidateSessionSelection: selectSessionFromCurrentGeneration(rt),
	})
	// A4.2a route permission coverage: enumerate both muxes (the runtime edge
	// and the nested product API) plus the A2 auth surface and refuse to start
	// when a /v1 route has no declaration. The gate itself is wired above
	// (Config.Access); this check is what makes a forgotten route a boot error
	// instead of a silently unscoped handler.
	if !api.AccessWired() {
		return errors.New("route permission gate is not wired: refusing to serve /v1 without authorization")
	}
	routePatterns := append(api.Routes(), product.api.Routes()...)
	routePatterns = append(routePatterns, accessgate.AuthRoutes()...)
	if err := accessgate.CheckRoutes(routePatterns); err != nil {
		return fmt.Errorf("route permission matrix: %w", err)
	}
	log.Info("route permission matrix verified", "rules", accessgate.RuleCount(), "routes", len(routePatterns))

	// Auth routes live next to the API (same origin). The middleware wraps the
	// dispatcher, not the API alone, so a static request is still servable (the
	// login form must load) while /v1 requires a session.
	apiMux := http.NewServeMux()
	product.auth.register(apiMux)
	apiMux.Handle("/", api)
	// Board routes are a concrete surface beside httpapi, not part of its
	// accessgate matrix: the board authorizer owns board.read/write/manage and
	// the channel relations, and /webhooks stays outside the session edge. The
	// more specific patterns win over "/", so no existing /v1 route changes.
	apiMux.Handle("/v1/board", boardHandler)
	apiMux.Handle("/v1/board/", boardHandler)

	// BrowserPort is a separate auth surface beside httpapi: the wire handler
	// owns the per-process secret and the signed invocation envelope, and the
	// auth edge bypasses machinePrincipal only for the command POST path and the
	// caller journal GET path. It is not part of the accessgate route matrix for
	// the same reason as the board bridge: there is no keel principal to scope.
	if product.browserPort != nil {
		apiMux.Handle(browserPortPath, product.browserPort.handler)
		apiMux.Handle(browserport.WireJournalPrefix, browserJournalHandler(product.browserPort.wire))
	}

	// Plugin UIs are hosted on the same origin (the bridge and the static app
	// share it), and they are not part of the /v1 API surface: the dispatcher
	// routes /plugins/<id>/ to the plugin UI handler before the static app, which
	// serves the same path from the web build only if no plugin claims it.
	pluginUI := newPluginUIHandler(product.pluginManager, log)

	// The plugin network bridge (change keel-plugin-network-bridge): the platform
	// forwards `/plugin/<id>/…` to a registered sidecar's loopback port. The
	// namespace is deliberately distinct from `/plugins/<id>/` (the hosted UI
	// assets): one is a session-authenticated web surface, the other is a
	// capability surface whose authority is the plugin's own token.
	pluginBridge := product.pluginSurface.networkBridgeHandler()

	dispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1" || strings.HasPrefix(r.URL.Path, "/v1/") || r.URL.Path == "/metrics":
			apiMux.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/plugin/"):
			pluginBridge.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/plugins/"):
			// Only the namespace with an id is a plugin UI. The bare /plugins is
			// the web client's own route: a reload there must serve the SPA, not
			// the plugin handler's "a plugin id is required" JSON.
			pluginUI.ServeHTTP(w, r)
		case r.URL.Path == "/webhooks" || strings.HasPrefix(r.URL.Path, "/webhooks/"):
			// Platform webhooks are verified by the board sync provider that
			// owns the key, never by a board session. The auth edge passes
			// non-/v1 paths through; an unknown or disabled key is the board's
			// pre-auth answer.
			boardWebhook.ServeHTTP(w, r)
		default:
			static.ServeHTTP(w, r)
		}
	})
	// The quota middleware sits inside the auth handler, after the principal is
	// known: it needs the resolved X-Tenant-ID to charge the right tenant. Bot
	// keys and cookie sessions are both resolved by the same auth controller, so
	// there is exactly one place that decides "who is calling".
	quotaEdge := &edgeQuotaMiddleware{Edge: edge, Next: dispatch}
	handler, handlers := instrumentHandler(product.auth.wrap(quotaEdge))

	hs := &http.Server{
		Addr:              opts.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       0,
		WriteTimeout:      0,
		IdleTimeout:       75 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	inventory := product.pluginManager.Snapshot()
	log.Info("keel serve listening", "addr", opts.Addr, "tenant", opts.TenantID.String(),
		"auth", product.auth.mode(), "web", webBuildSummary(opts.WebDir), "web_ready", static.available(),
		"worker", !opts.NoWorker, "provider", rt.ProviderName(), "model", rt.Model(),
		"plugins", len(inventory.Plugins), "plugins_enabled", len(inventory.Enabled),
		"plugins_root", opts.PluginsRoot, "triggers", len(product.triggers.List()),
		"project_roots", len(opts.ProjectRoots),
		// Module namespaces are opened and validated before the listener binds;
		// these facts say what the project actually serves.
		"board", boardSurface != nil, "superagent", product.superagent != nil)
	go func() {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("serve", "err", err)
			cancel()
		}
	}()
	if opts.OnReady != nil {
		opts.OnReady()
	}

	select {
	case <-ctx.Done():
	case <-restartRequested:
		log.Info("update installed; restarting after drain")
		cancel()
	}
	// One deadline for the whole ordered teardown: drain, HTTP shutdown and
	// the deferred closers all draw from it. This is the budget the desktop
	// supervisor's grace covers (desktopStopGrace), so an in-flight run or a
	// background bash job can delay the close but never force os.Exit before
	// store.Close runs its WAL checkpoint.
	teardown.ctx, teardown.cancel = context.WithTimeout(context.Background(), opts.shutdownBudget())
	log.Info("keel serve stopping", "budget_ms", opts.shutdownBudget().Milliseconds())
	// Drain: stop claiming immediately, wake SSE streams, give them a bounded
	// window to close before shutting the listener down.
	drainer.Begin()
	rt.StopWorker()
	drainDeadline := time.NewTimer(boundedDuration(teardown.ctx, serveDrainWindow))
	drainTick := time.NewTicker(50 * time.Millisecond)
drainWait:
	for {
		select {
		case <-drainDeadline.C:
			log.Warn("drain window elapsed", "active_streams", streamMetrics.StreamsActive.Load())
			break drainWait
		case <-drainTick.C:
			if streamMetrics.StreamsActive.Load() == 0 {
				break drainWait
			}
		}
	}
	drainDeadline.Stop()
	drainTick.Stop()
	shutdownCtx, shutdownCancel := context.WithTimeout(teardown.ctx, serveShutdownTimeout)
	defer shutdownCancel()
	if err := hs.Shutdown(shutdownCtx); err != nil {
		log.Warn("shutdown", "err", err)
		// Shutdown leaves active handlers running past its deadline. Close drops
		// connections, cancelling request contexts, but does not join handlers.
		if closeErr := hs.Close(); closeErr != nil {
			log.Warn("force close http server", "err", closeErr)
		}
		if remaining := handlers.wait(teardown.ctx); remaining > 0 {
			log.Warn("http handlers abandoned after the teardown budget", "active", remaining, "err", teardown.ctx.Err())
		}
	}
	// The notification read path detaches its fallback sweep (#349 stage 4,
	// review P2): a LIST that started a fan-out returns without waiting, so the
	// handler being finished is not proof the work is. Drain it here, before the
	// closers close the store under an in-flight push-result write.
	drainNotificationSweeps(teardown.ctx, product.notifications, log)
	rt.StopWorker()
	log.Info("keel serve stopped")
	return nil
}

// drainNotificationSweeps waits for the notification service's detached sweeps
// inside the teardown budget, capped at serveSweepDrainWindow.
//
// A pass that outlives the bound is left to its own DeliveryTimeout: the claim
// is already durable, so the successor process records push_result_unknown
// instead of pushing a second time (at-most-once survives a truncated drain). A
// nil service (a deployment without notifications) is a no-op.
func drainNotificationSweeps(ctx context.Context, service *notify.Service, log *slog.Logger) {
	if service == nil {
		return
	}
	bound := boundedDuration(ctx, serveSweepDrainWindow)
	drainCtx, cancel := context.WithTimeout(ctx, bound)
	drained := service.WaitForSweepsContext(drainCtx)
	cancel()
	if !drained {
		log.Warn("notification sweep drain window elapsed", "bound_ms", bound.Milliseconds())
		return
	}
	log.Info("notification sweeps drained")
}

// productLayer owns every product-layer service and its shutdown order.
type productLayer struct {
	hooks     *harnessext.HookBus
	decisions *harnessext.DecisionBroker
	// approvals is the durable provenance store of human answers. The MCP
	// destructive-tool gate records its questions here; the HTTP decision route
	// records the answers.
	approvals *approval.Service
	partials  *harnessext.PartialHub
	runCtrl   *harnessext.RunControl
	starter   *harnessext.TurnStarter
	subagents *harnessext.SubagentRunner
	// collabModes is the deployment's collaboration mode catalogue. It is
	// read-only at this layer; mode registration happens during assembly.
	collabModes *collab.ModeRegistry
	triggers    *harnessext.TriggerEngine
	plugins     *harnessext.Runtime
	// pluginManager is the lifecycle authority over plugins; api serves it and
	// the runtime is only ever told what to load through it.
	pluginManager *harnessext.Manager
	// pluginSurface carries the plugin layer's non-manager seams: the trusted
	// context callback, the project file roots and the network bridge registry
	// (nil when the deployment switch is off).
	pluginSurface *pluginSurface
	// notifications and taskLog are the recovery supervisor's owner/parent
	// rungs. They stay product-layer services; the supervisor receives narrow
	// adapters.
	notifications *notify.Service
	taskLog       *tasklog.Service
	api           *harnessapi.Server
	auth          *authController
	// browserPort is the v1 BrowserPort wire handler; nil when trusted context
	// is unarmed and the route stays on the normal auth edge.
	browserPort *browserPortWiring
	// browserPortHost is the host BrowserPort runtime shared by the wire and
	// the future model path.
	browserPortHost *browserPortRuntime
	// superagent is the assembled queue, nil when the deployment does not run
	// one. serve attaches the board mirror/command bridge through it.
	superagent harnessapi.SuperagentService
	// access is the product authorization bridge shared by the identity routes,
	// the bot invoke/start seams and the generic session-owner callback.
	access *accesswire.Bridge

	closeFns []func(context.Context)
	// servicePlugins owns the board/superagent plugin graph. close unloads it
	// in reverse dependency order before the product services go away.
	servicePlugins *pluginruntime.Runtime
	// superagentProvider owns the superagent storage namespace. It outlives the
	// plugin graph and every HTTP/tool caller, so close releases it after
	// servicePlugins.Unload and the product closeFns.
	superagentProvider pluginstorage.Provider
}

func (p *productLayer) close(parent context.Context) {
	// Cap one product close at the shared per-phase timeout but never exceed
	// the remaining teardown budget: the store's WAL checkpoint runs after this
	// and the budget reserves time for it.
	ctx, cancel := context.WithTimeout(parent, serveShutdownTimeout)
	defer cancel()
	if p.servicePlugins != nil {
		if err := p.servicePlugins.Unload(ctx); err != nil {
			slog.Default().Warn("service plugin unload", "err", err)
		}
	}
	for i := len(p.closeFns) - 1; i >= 0; i-- {
		p.closeFns[i](ctx)
	}
	if p.superagentProvider != nil {
		_ = p.superagentProvider.Close()
	}
}

// forkSnapshots adapts the file plugin's manifest to the sub-agent fork seam.
// The tree hash travels as its prefixed string form because harnessext treats it
// as an opaque reference.
type forkSnapshots struct{ manifest fileplugin.Manifest }

func (f forkSnapshots) SnapshotAtOrBefore(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (string, int64, bool, error) {
	tree, snapshotSeq, ok, err := f.manifest.SnapshotAtOrBefore(ctx, tenantID, sessionID, seq)
	if err != nil || !ok {
		return "", snapshotSeq, ok, err
	}
	return tree.Prefixed(), snapshotSeq, true, nil
}

// forkCards adapts the task log to the fork card seam (origin resolution and
// the new card's parentTaskId).
type forkCards struct{ service *tasklog.Service }

func (f forkCards) OriginCard(ctx context.Context, scope kernel.Scope, seq int64) (uuid.UUID, error) {
	card, err := f.service.OriginCard(ctx, scope, seq)
	if err != nil {
		return uuid.Nil, err
	}
	return card.TaskID, nil
}

func (f forkCards) ForkCard(ctx context.Context, origin kernel.Scope, originTaskID uuid.UUID, originSeq int64, target kernel.Scope, title, callID string) (uuid.UUID, error) {
	card, err := f.service.ForkCard(ctx, origin, originTaskID, originSeq, target, title, callID)
	if err != nil {
		return uuid.Nil, err
	}
	return card.TaskID, nil
}

func (f forkCards) CloseForkCard(ctx context.Context, scope kernel.Scope, childSessionID uuid.UUID, reason, callID string) error {
	return f.service.CloseForkCardOfSession(ctx, scope, childSessionID, reason, callID)
}

// filePreviewReader adapts the file service to the panel's preview seam. The
// preview is a read, so it never touches the ledger or the manifest; a nil
// service answers the route as not wired.
type filePreviewReader struct{ service *fileplugin.Service }

func (f filePreviewReader) ReadEntry(ctx context.Context, scope fileplugin.Scope, path string, offset, limit int) (fileplugin.ReadResult, error) {
	if f.service == nil {
		return fileplugin.ReadResult{}, fileplugin.Errorf(fileplugin.CodeUnavailable, "the file service is not wired")
	}
	return f.service.ReadEntry(ctx, scope, path, offset, limit)
}

// filePreviewFor keeps the "not wired" state honest: a typed nil service must
// not become a non-nil interface value, or the capability probe would advertise
// session.filePreview and the route would answer 500 instead of 404.
func filePreviewFor(service *fileplugin.Service) harnessapi.SessionFileReader {
	if service == nil {
		return nil
	}
	return filePreviewReader{service: service}
}

// sessionArtifactsFor keeps the same honesty for issue #133 PR4: a deployment
// without the process-wide layerfs store leaves the route at 501 not_wired
// instead of advertising session.artifacts with an implementation that can
// only fail.
func sessionArtifactsFor(store *layerfs.Store) harnessapi.SessionArtifactReader {
	if store == nil {
		return nil
	}
	return &artifactstore.Reader{
		Store:    store,
		Metadata: artifactstore.NewMetadataStore(store.Root()),
	}
}

// forkAdmission compensates a failed fork's placement reservation. Release
// drops the pending run slot; Leave removes the placement EnsurePlacement may
// have created before admission failed.
type forkAdmission struct{ gate *placement.Gate }

func (f forkAdmission) Release(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	if f.gate == nil {
		return nil
	}
	return f.gate.Release(ctx, tenantID, sessionID)
}

func (f forkAdmission) Leave(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	if f.gate == nil {
		return nil
	}
	service := f.gate.Service()
	current, err := service.Store().GetPlacement(ctx, tenantID, sessionID)
	if errors.Is(err, placement.ErrPlacementNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = service.Leave(ctx, placement.LeaveRequest{
		TenantID: tenantID, SessionID: sessionID,
		WorkerID: current.WorkerID, ExpectedEpoch: current.Epoch,
	})
	return err
}

// runRequeuer adapts the store's run requeue to the sub-agent resume seam.
type runRequeuer struct{ store *store.Store }

func (r runRequeuer) RequeueRun(ctx context.Context, tenantID, sessionID uuid.UUID) (harnessext.RequeueOutcome, error) {
	outcome, err := r.store.RequeueRun(ctx, tenantID, sessionID)
	return harnessext.RequeueOutcome{Status: outcome.Status, Attempts: outcome.Attempts}, err
}

// webPushAccountResolver resolves the recipient account of a notification's
// session (design §4.1): the initiator (created_by_account_id) wins over the Bot
// owner (account_id), so a human chat pushes to the human's devices. A session
// whose ownership row names no account resolves to uuid.Nil, which the sender
// records as webpush_account_unresolved.
func webPushAccountResolver(st *store.Store) func(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, error) {
	return func(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, error) {
		ownership, err := st.GetSessionOwnership(ctx, tenantID, sessionID)
		if err != nil {
			return uuid.Nil, err
		}
		if ownership.CreatedByAccountID != uuid.Nil {
			return ownership.CreatedByAccountID, nil
		}
		return ownership.AccountID, nil
	}
}

// newNotificationPusher composes the channel dispatcher the notification service
// uses. A deployment without a Web Push sender keeps the pre-stage-3 behaviour
// for native/in-page plans (the plan's own gap is recorded, and an unrouted
// native channel reports pusher_unavailable); the web channel is routed to the
// Web Push sender only when VAPID is configured, and otherwise records
// webpush_unconfigured.
func newNotificationPusher(webPushPusher notify.Pusher) notify.Pusher {
	if webPushPusher == nil {
		return notify.NewCompositePusher(nil, notify.ErrWebPushUnconfigured)
	}
	return notify.NewCompositePusher(map[string]notify.Pusher{
		notify.ChannelWeb: webPushPusher,
	}, nil)
}

// webPushPublicKeySource projects the boot-resolved VAPID configuration onto the
// product API's public-key seam. A nil *webpush.VAPID would satisfy the interface
// while panicking on accessors, so an unconfigured deployment passes nil: the
// route then answers 503 push_unconfigured.
func webPushPublicKeySource(config webpush.Config) harnessapi.VAPIDPublicKeySource {
	if config.VAPID == nil {
		return nil
	}
	return config.VAPID
}

// newProductLayer assembles the extension surface over an already-booted
// service runtime. secretBox (nil when KEEL_SECRET_KEY is unset) enables the
// settings secret store; secretReason explains its absence to an operator;
// theme is the host theme token document handed to plugin UIs through the
// bridge (nil when the web build has none).
// fetchLimitsOf adapts the live fetch service's budget to the discovery shape.
// It is nil-safe: a deployment without the fetch service keeps both the feature
// bit and the block absent instead of publishing invented numbers.
func fetchLimitsOf(service *fetchurl.Service) func() harnessapi.URLFetchLimits {
	if service == nil {
		return nil
	}
	return func() harnessapi.URLFetchLimits {
		limits := service.Limits()
		return harnessapi.URLFetchLimits{
			MaxBytes:               limits.MaxBytes,
			TimeoutMillis:          limits.TimeoutMillis,
			MaxConcurrentPerTenant: limits.MaxConcurrentPerTenant,
			RatePerMinute:          limits.RatePerMinute,
			MaxURLLength:           limits.MaxURLLength,
		}
	}
}

// newSessionCancelFunc builds the session-cancel seam used by the archive/cancel
// routes. It stops the sub-agent subtree and, once the subtree cancel returns
// without error, stops any pending model-path needs_human lease renewal for the
// session (browserport S1). The durable stop routes (Stops/StopLocal) are a
// separate harnessapi path and do not go through this function; wiring
// renewal stop there is tracked for S2.
func newSessionCancelFunc(st *store.Store, subagents *harnessext.SubagentRunner, browserPortHost *browserPortRuntime) func(context.Context, uuid.UUID, uuid.UUID) (harnessext.CancelResult, error) {
	return func(cancelCtx context.Context, tenantID, sessionID uuid.UUID) (harnessext.CancelResult, error) {
		owner, exists, err := st.SessionOwner(cancelCtx, tenantID, sessionID)
		if err != nil {
			return harnessext.CancelResult{}, err
		}
		if !exists {
			return harnessext.CancelResult{}, harnessapi.ErrSessionNotFound
		}
		if owner == store.StateOwnerExternal {
			return harnessext.CancelResult{Status: "idle", RunStatus: "external",
				Detail: "external sessions have no native run to cancel"}, harnessapi.ErrExternalSession
		}
		// One subtree entry for the whole stop: it cancels this session (a local
		// attempt or a durable queued row) and every descendant, persists the
		// cancelled state and audits each outcome. A child failure is reported,
		// never hidden.
		result, err := subagents.CancelSubtree(cancelCtx, tenantID, sessionID, "parent session cancelled")
		if err != nil {
			return result, err
		}
		// The session's runs are stopped (or settled); a pending model-path
		// needs_human continuation must not keep heartbeating its lease after
		// the run/session ended. Nil-safe: the runtime is absent when the audit
		// ledger is unwired.
		if browserPortHost != nil {
			browserPortHost.StopSessionRenewals(tenantID.String(), sessionID.String())
		}
		if len(result.FailedIDs) > 0 {
			result.Detail = joinDetail(result.Detail, fmt.Sprintf("sub-agent tree cancel: %d cancelled, %d failed", len(result.CancelledIDs), len(result.FailedIDs)))
		} else if len(result.CancelledIDs) > 0 {
			result.Detail = joinDetail(result.Detail, fmt.Sprintf("sub-agent tree cancel: %d cancelled", len(result.CancelledIDs)))
		}
		return result, nil
	}
}

// sessionJobCanceler is the session-scoped bash job teardown seam
// (jobqueue.Manager.CancelSession).
type sessionJobCanceler interface {
	CancelSession(ctx context.Context, tenantID, sessionID uuid.UUID) (int, error)
}

// cancelSessionHostJobs cancels every live bash job of the session and
// converges orphan rows. Archive must not report success while a host process
// from the session is still running; an error fails the archive (fail closed).
func cancelSessionHostJobs(ctx context.Context, jobs sessionJobCanceler, tenantID, sessionID uuid.UUID) error {
	if jobs == nil {
		return nil
	}
	if _, err := jobs.CancelSession(ctx, tenantID, sessionID); err != nil {
		return fmt.Errorf("cancel session bash jobs: %w", err)
	}
	return nil
}

// sessionArchiveFunc is the product DELETE /v1/sessions/{id} teardown.
type sessionArchiveFunc func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error)

// newProductArchiveSession composes the session-scoped bash-job cancel with the
// existing run-cancel/archive sequence. The constructor is the production
// wiring point so the ordering is testable without a full product layer.
func newProductArchiveSession(jobs sessionJobCanceler, archive sessionArchiveFunc) sessionArchiveFunc {
	return func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
		// Session-scoped bash jobs are independent of the run cancel in archive:
		// cancel their process groups before the transient state is released, so
		// a background host command cannot outlive the archived session.
		if err := cancelSessionHostJobs(ctx, jobs, tenantID, sessionID); err != nil {
			return false, err
		}
		return archive(ctx, tenantID, sessionID)
	}
}

func newProductLayer(ctx context.Context, st *store.Store, hub *httpapi.Hub, kern *kernel.Kernel, admission kernel.Committer, admissionGate *placement.Gate, rt *servicehost.Runtime, hooks *harnessext.HookBus, runControl *harnessext.RunControl, partials *harnessext.PartialHub, taskLog *tasklog.Service, artifacts *layerfs.Store, opts serveOptions, secretBox *store.SecretBox, secretReason string, accessBridge *accesswire.Bridge, sandboxService *sandbox.Service, sandboxHostDevices, sandboxHostCommands bool, mcpApps *mcphost.Registry, mcpAppsSandboxOrigin string, theme json.RawMessage, edge *quota.Edge, maxUpload int64, fetchLimits func() harnessapi.URLFetchLimits, mcpMetrics *mcphost.Metrics, mrtr *mcphost.MRTR, compactSession harnessapi.CompactSessionFunc, checkpointPolicies harnessapi.SessionCheckpointPolicyService, boardSurface *boardintegration.Surface, log *slog.Logger) (*productLayer, error) {
	sessions := storeSessions{Store: st}
	decisions := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  harnessext.NewTasksDecisionStore(st),
		Hooks:  hooks,
		Logger: log,
	})
	// The MRTR executor opens elicitations through the same decision primitive
	// the product UI answers. No tool call can run before this point, so the
	// capability declared at initialize is honest by the time it is used.
	mrtr.SetDecisions(decisions)
	// Approval provenance and notifications are durable product facts. The
	// provenance rows are the audit of who answered; the notification rows carry
	// the consumer set, while notification.ack / notification.push_sent are the
	// event-ized truth (the kernel is the committer).
	approvals := approval.NewService(approval.Options{
		Store: approval.NewPostgresStore(st),
	})
	// The Web Push sender (#349 stage 3). The VAPID triple is resolved once at
	// boot: unconfigured leaves the channel off (the route answers 503
	// push_unconfigured and a due webpush attempt records that gap); a partial or
	// malformed set fails startup with a typed error naming the variable. The
	// private key never leaves this process.
	webPushConfig, err := webpush.ConfigFromEnv(os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("web push configuration: %w", err)
	}
	var webPushPusher *webpush.Pusher
	if webPushConfig.Configured {
		webPushPusher, err = webpush.NewPusher(webpush.Options{
			Devices:          notify.NewDeviceStore(st),
			Presence:         hub,
			AccountOfSession: webPushAccountResolver(st),
			VAPID:            webPushConfig.VAPID,
			TTL:              webPushConfig.TTL,
			Urgency:          webPushConfig.Urgency,
			Resolver:         notify.DefaultEndpointResolver,
			Logger:           log,
		})
		if err != nil {
			return nil, fmt.Errorf("web push sender: %w", err)
		}
		log.Info("web push sender enabled", "ttl", webPushConfig.TTL, "urgency", webPushConfig.Urgency)
	} else {
		log.Info("web push channel unconfigured: /v1/notifications/vapid answers 503 push_unconfigured")
	}
	pusher := newNotificationPusher(webPushPusher)
	notifications := notify.NewService(notify.Options{
		Store:     notify.NewPostgresStore(st),
		Devices:   notify.NewDeviceStore(st),
		Presence:  hub,
		Pusher:    pusher,
		Committer: kern,
		Logger:    log,
		BaseURL:   os.Getenv("KEEL_PUBLIC_BASE_URL"),
	})
	// The binding projection is one recorder shared by every TurnStarter path
	// (triggers, sub-agent spawn, manual fire) and by the HTTP input paths. It
	// only writes the derived sessions.bound_* index; the event ledger stays the
	// truth.
	bindingRecorder := sessionbinding.New(st)
	starter := harnessext.NewTurnStarter(sessions, admission, hooks, log)
	starter.Bindings = bindingRecorder
	var placementPrepare func(context.Context, uuid.UUID, uuid.UUID) error
	if admissionGate != nil {
		placementPrepare = admissionGate.Prepare
		starter.Prepare = placementPrepare
	}
	// The archived/frozen append guard. StartTurn is the one seam bot invoke,
	// team start, trigger fire, super-agent delivery and sub-agent spawn/fork
	// share, so wiring it here closes all of them at once instead of one route
	// at a time. A route whose permission key is not session.write cannot
	// bypass the lock this way.
	starter.Writes = st
	var forkSnapshotReader harnessext.ForkSnapshotReader
	if opts.FileService != nil {
		forkSnapshotReader = forkSnapshots{manifest: opts.FileService.Manifest()}
	}
	var forkAdmissionOpt harnessext.ForkAdmission
	if admissionGate != nil {
		forkAdmissionOpt = forkAdmission{gate: admissionGate}
	}
	subagentMaxDepth := resolveSubagentMaxDepth(opts.SubagentMaxDepth)
	subagentMaxChildren := resolveSubagentMaxChildren(opts.SubagentMaxChildren)
	// The same bot.invoke checker serves the Host and the runner's defensive
	// spawnChild check, so a direct launcher call cannot authorize one policy
	// while the Host enforces another.
	subagentPermissions := collabPermissionChecker{store: st, access: accessBridge}
	subagents := harnessext.NewSubagentRunner(harnessext.SubagentOptions{
		// Any sub-agent cancel path (cancelFn, agent tool cancel, budget
		// exhaustion, superagent CancelTree, subagent cancel) stops pending
		// BrowserPort needs_human lease renewals for the stopped sessions. The
		// host runtime is built later, so resolve it through the holder; nil
		// (no audit ledger wired) is a no-op.
		SessionStopped:   browserPortStopRenewals(opts.browserRuntime),
		Gate:             sessions,
		Edge:             admission,
		PlacementPrepare: placementPrepare,
		Events:           kern,
		Runs:             sessions,
		Control:          runControl,
		Hooks:            hooks,
		Logger:           log,
		// The mode's depth setting lives in the request layer: -1/0 are
		// interpreted there, and the Host only enforces the explicit DepthPolicy.
		MaxDepth: &subagentMaxDepth,
		// The same direct-children cap reaches the descriptor (the Host's guard)
		// and the runner's defensive check.
		MaxChildren: subagentMaxChildren,
		// The spawn link projection (parent/depth/caps/budget) makes width
		// counting, restart recovery and a cold idempotent retry queryable; the
		// first user.message stays the semantic truth.
		Links: collabSubagentLinks{store: st},
		// Runner-side refusals and cancellations land in the same auth_events
		// stream as the Host's rows (ids/codes/numbers, no task text).
		Audit: collabAuditSink{store: st, log: log},
		BotInvoker: func(ctx context.Context, tenantID, parentSessionID uuid.UUID, botID string) error {
			return subagentPermissions.CheckBotInvoke(ctx, tenantID,
				collab.SessionRef{TenantID: tenantID, SessionID: parentSessionID}, botID)
		},
		// A team run exposes only its non-captain roster Bots as member tools.
		// The product resolver owns the roster lookup; the runner audits a
		// refusal before any child session exists and the agent tool maps it to
		// a structured permission_denied the model can read.
		TeamMemberCheck: func(ctx context.Context, tenantID, parentSessionID uuid.UUID, botID string) error {
			err := rt.CheckTeamMemberSpawn(ctx, tenantID, parentSessionID, botID)
			if err == nil {
				return nil
			}
			var scopeErr *servicehost.TeamMemberScopeError
			if errors.As(err, &scopeErr) {
				return &harnessext.TeamMemberError{
					ParentSessionID: parentSessionID, TeamBotID: scopeErr.TeamBotID, BotID: scopeErr.BotID,
				}
			}
			return err
		},
		// A spawned child's input carries a selection fact exactly like a
		// session input; the spawn must refuse an unexecutable one at the call,
		// before the child session or its user.message exists. Bind the same
		// per-generation gate the /input edge uses so the two cannot drift.
		ValidateSelection: selectFromCurrentGeneration(rt),
		// A live child session must block its Agent's delete/archive exactly like
		// a session started through POST /input (session reference protection).
		Bindings: bindingRecorder,
		// Fork/resume (W8): the fork origin is a durable session fact (tree hash
		// + ledger origin), the card writer points the new card at the origin
		// card, and resume re-enqueues the same run row.
		Forks:     st,
		Snapshots: forkSnapshotReader,
		Cards:     forkCards{service: taskLog},
		Admission: forkAdmissionOpt,
		Cleanup:   st,
		Requeue:   runRequeuer{store: st},
		Notes:     taskLog,
		ConfigVersion: func() (string, int64) {
			snapshot := rt.Snapshot()
			if snapshot == nil {
				return "", 0
			}
			return agent.ConfigHashForLoadout(snapshot.LoadoutID, snapshot.Revision), snapshot.Revision
		},
		// A spawned/forked child is a session resource: inherit the parent's
		// owner relation before the child's first input, so its routes authorize
		// exactly like the parent's. A spawn naming a member Bot owns the child
		// as that member (its Profile's Account), so the member's tools run under
		// the member's Account ∩ Harness, not the captain's.
		InheritOwnership: newSessionOwnershipInheritor(st),
		OwnSpawnedChild:  st.CreateSpawnedSession,
	})
	// The collaboration mode source resolves (and caches) each request tenant's
	// catalogue. Duplicate ids and unknown disable targets must fail startup, so
	// the deployment tenant's registry is built eagerly here and shared with the
	// super-agent queue and the read-only capability projection. The guarded
	// collab.Host is then built over the same runner, so the `agent` tool and
	// the HTTP sub-agent routes share one enforced creation gate.
	collabRegistries, err := newCollabRegistries(subagentMaxDepth, subagentMaxChildren)
	if err != nil {
		return nil, fmt.Errorf("collaboration modes: %w", err)
	}
	collabModes, err := collabRegistries.Registry(ctx, opts.TenantID)
	if err != nil {
		return nil, fmt.Errorf("collaboration modes: %w", err)
	}
	if _, err := newCollabHost(opts.TenantID, collabRegistries, st, kern, accessBridge, subagents, log); err != nil {
		return nil, err
	}
	// Triggers fire as a Bot: the store-backed resolver validates the Bot
	// (existence/archive/tenant) at registration and before every fire, and
	// the ownership writer creates the session with its Bot/account/created-by
	// tuple in one transaction. Without these seams a fire is fail closed.
	triggerOwnership := triggerBotOwner{store: st}
	// The durable catch-up cursor is the tenant file's trigger_state row on
	// SQLite (tenant schema v10) and the PostgreSQL table on the PG backend; the
	// store method is the same on both. Wiring it is what makes
	// triggers.catchup=true: an interval/cron trigger replays the window it
	// missed while the process was down.
	triggerState := harnessext.TriggerStateStore(st)
	triggers := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{
		Starter: starter,
		Hooks:   hooks,
		Logger:  log,
		// The durable cursor makes an interval/cron trigger replay what it
		// missed while the process was down; the task log creates the initial
		// card as part of a fire (task-log: 会话起步即有卡).
		State:             triggerState,
		Tasks:             taskLog,
		Bots:              triggerOwnership,
		Ownership:         triggerOwnership,
		ReservedSessionID: serveReservedSessionID,
	})

	// The super-agent queue is selected by [modules.superagent]. The plugin owns
	// its own domain store; the core store keeps the sessions/bots/auth facts.
	// The supervisor is built inside the plugin's Start, after the board plugin
	// published `board`, so a board that is absent or failed to start leaves
	// superagent PENDING with no orchestrator, writer or HTTP/tool surface
	// running. A disabled module opens no storage.
	//
	// Lifetime: the provider owns the namespace and must outlive every runtime
	// that uses the domain (the service plugins and the HTTP superagent
	// service). It is closed by productLayer.close, after the plugin graph is
	// unloaded. It must not be closed while newProductLayer is still returning.
	superagentChanges := newSuperagentChangeSink()
	superagentCfg, err := superagentConfigFromBinding(opts.Modules.Superagent, opts.Secrets, superagentBindingFor(opts))
	if err != nil {
		return nil, err
	}
	var (
		domain             *superagentstore.Store
		superagentProvider pluginstorage.Provider
	)
	superagentProviderOwned := false
	defer func() {
		if !superagentProviderOwned && superagentProvider != nil {
			_ = superagentProvider.Close()
		}
	}()
	if superagentCfg.Enabled {
		storage, storageErr := openSuperagentProjectStorage(ctx, superagentCfg, superagentStorageConfigForServe(superagentBindingFor(opts), opts))
		if storageErr != nil {
			return nil, storageErr
		}
		domain = storage.Domain
		superagentProvider = storage.Provider
		log.Info("super-agent storage namespace opened",
			"source", superagentCfg.Source, "sqlite", st.Backend() == store.BackendSQLite)
	}
	var supervisor *superagent.Orchestrator
	serviceBoard := boardService(boardSurface)
	servicePlugins, err := pluginruntime.New(pluginruntime.Options{
		Plugins: []*pluginruntime.Plugin{
			boardplugin.NewPlugin(boardplugin.Options{
				Service: serviceBoard, Domain: boardSurface,
				Disabled: boardSurface == nil, Logger: log,
			}),
			superagentplugin.NewPlugin(superagentplugin.Options{
				Domain: superagentplugin.DomainStore{Store: domain},
				// A deployment without a Source is genuinely stopped. A board
				// dependency problem is not: the plugin must stay PENDING so the
				// missing requirement is visible.
				Disabled: !superagentCfg.Enabled,
				Build: func(buildCtx context.Context, board boardplugin.Service) (*superagentplugin.Built, error) {
					runtime, err := newSuperagentRuntime(buildCtx, superagentCfg, opts.TenantID, st, domain, collabModes, accessBridge, subagents, starter, superagentChanges.Publish, browserPortStopRenewals(opts.browserRuntime), log)
					if err != nil {
						return nil, err
					}
					if runtime == nil {
						return nil, errors.New("superagentplugin: an enabled super-agent produced no supervisor")
					}
					writer := newSuperagentBoardWriter(buildCtx, opts.TenantID, st, domain, boardSurface, board, superagentCfg.WorkerBot, runtime.OrchestratorSessionID(),
						func(ctx context.Context, ticketID uuid.UUID) error {
							_, err := runtime.DispatchTicket(ctx, opts.TenantID, ticketID)
							return err
						}, log)
					supervisor = runtime
					return &superagentplugin.Built{Service: runtime, Writer: writer}, nil
				},
				Logger: log,
			}),
		},
		Kernel: storeadapter.New(st), TenantID: opts.TenantID, Logger: log,
	})
	if err != nil {
		return nil, fmt.Errorf("service plugins: %w", err)
	}
	if err := servicePlugins.Load(ctx); err != nil {
		return nil, fmt.Errorf("service plugins: %w", err)
	}
	// Until the product layer owns the runtime, an error below must not leave
	// the already-started supervisors and writer goroutines behind. Successful
	// assembly transfers ownership by clearing this guard.
	pluginsUnowned := servicePlugins
	defer func() {
		if pluginsUnowned != nil {
			unloadCtx, cancel := context.WithTimeout(context.Background(), serveShutdownTimeout)
			defer cancel()
			if err := pluginsUnowned.Unload(unloadCtx); err != nil {
				log.Warn("service plugin unload after assembly failure", "err", err)
			}
		}
	}()
	for _, status := range servicePlugins.Snapshot() {
		if status.State != pluginruntime.StateActive {
			log.Warn("service plugin is not active", "plugin", status.ID, "state", status.State, "reason", status.Reason)
		}
	}
	// The model-facing report/ask tools were captured at Boot. They may only
	// name an orchestrator whose plugin actually started: a PENDING/FAILED
	// superagent leaves them answering the typed unavailable refusal, and the
	// HTTP product surface sees no supervisor at all. Build can have produced a
	// supervisor before a later Start step failed, so the kernel state — not the
	// pointer — is the gate.
	supervisor = activeSupervisor(servicePlugins, supervisor)
	opts.SuperagentWorkerTools.set(supervisor)

	// The plugin inventory (`plugins`) and lifecycle audit are durable on both
	// supported backends. PostgreSQL keeps them in the catalog schema; SQLite
	// keeps them in the control file (control schema v4), so a lifecycle write
	// never opens a tenant file and an installed/disabled state survives a
	// restart. The plugin state/config/dependency rows remain on the tenant file.
	pluginPersistence := harnessext.PluginPersistence(st)
	// BrowserPort reads reuse the existing auth_events audit ledger (no
	// parallel table) and its journal table. Both are runtime stores: tests may
	// inject in-memory seams through serveOptions, production builds them here.
	if opts.BrowserPortAudit == nil {
		audit, auditErr := newBrowserPortAuditor(st)
		if auditErr != nil {
			return nil, auditErr
		}
		opts.BrowserPortAudit = audit
	}
	if opts.BrowserPortJournal == nil {
		journal, journalErr := newBrowserPortJournal(st)
		if journalErr != nil {
			return nil, journalErr
		}
		opts.BrowserPortJournal = journal
	}
	opts.BrowserPortJournal.SetAuditor(opts.BrowserPortAudit)
	surface, err := newPluginSurface(ctx, rt, pluginPersistence, opts, accessBridge, hooks, triggers, decisions, approvals, notifications, subagents, partials, taskLog, tenantSecretLookup(st, secretBox, opts.TenantID, log), log)
	if err != nil {
		return nil, err
	}
	// The host BrowserPort runtime now exists: expose it to the model-facing
	// browser tool backend. When nil (no audit ledger wired) every browser call
	// stays typed not_wired.
	if opts.browserRuntime != nil {
		opts.browserRuntime.set(surface.browserPortHost)
	}
	// The callback listener is owned by the product layer now. Until the layer
	// is built (and its close path registered), an error below must stop it.
	callbackOwned := surface.callback
	projectRootOwned := surface.projectRoot
	defer func() {
		if callbackOwned != nil {
			closeCtx, cancel := context.WithTimeout(context.Background(), serveShutdownTimeout)
			defer cancel()
			callbackOwned.Close(closeCtx)
		}
		if projectRootOwned != nil {
			closeCtx, cancel := context.WithTimeout(context.Background(), serveShutdownTimeout)
			defer cancel()
			projectRootOwned.Close(closeCtx)
		}
	}()
	manager, toolIndex, plugins := surface.manager, surface.toolIndex, surface.runtime

	cancelFn := newSessionCancelFunc(st, subagents, surface.browserPortHost)

	// The settings/registry projection (GET /v1/providers, GET /v1/models) comes
	// from the same assembly as the selection vocabulary. It is read per request
	// off the live runtime (ModelsLive): a settings write installs a new model
	// service without a restart, and a generation without provider
	// configuration answers 501 exactly like a boot without a models document.
	modelSeam := modelRuntimeSeam{rt: rt}
	// The product identity surface shares one authorizer across HTTP, the Bot
	// invoke/start seams, whoami and the runtime tool surface. It reads grants
	// and relations from the same store the request path uses; there is no
	// second permission cache.
	if accessBridge == nil {
		return nil, errors.New("access bridge is required")
	}
	// Product seams on both backends: the bounded transcript search/export, the
	// command invocation state machine, the subagent-link and the
	// external-session projections all have a tenant-file form now
	// (internal/harnessapi/session_query_sqlite.go, internal/store/sqlite_*.go),
	// selected by the store's backend inside each seam. A future dialect that
	// lacks one must leave the seam nil AND say so in the decision table
	// (internal/store/sqlite_capability_matrix.go).
	//
	// Tenant secret storage needs the KEEL_SECRET_KEY-backed cipher, not a
	// dialect: the same encrypted row API serves PostgreSQL and the SQLite
	// tenant file.
	var secretStore harnessapi.SecretStore
	if secretBox != nil {
		secretStore = tenantSecretSeam{store: st, box: secretBox}
	}
	var (
		sessionSearch   harnessapi.SessionSearcher
		sessionExport   harnessapi.SessionExporter
		commandStore    harnessapi.CommandInvocationStore
		pluginAudit     harnessapi.PluginAuditWriter
		mcpAppAudit     harnessapi.MCPAppAuditStore
		mcpAppContexts  harnessapi.MCPAppContextStore
		subagentLinks   harnessapi.SubagentLinkReader
		externalSession harnessapi.SessionExternalReader
	)
	// The bounded transcript seam answers on both backends: NewPGSessionQuery
	// keeps the PostgreSQL SQL for PG and dispatches to the tenant-file
	// projection for SQLite (session_query_sqlite.go). A nil constructor result
	// (no store) must stay an nil interface, not a typed nil: a typed nil would
	// make the capability document advertise a seam that panics on use.
	if query := harnessapi.NewPGSessionQuery(st); query != nil {
		sessionSearch = query
		sessionExport = query
	}
	// The command invocation state machine is a tenant table on both backends
	// (SQLite tenant schema v17).
	commandStore = st
	subagentLinks = collabSubagentLinks{store: st}
	externalSession = st
	pluginAudit = pluginAuditStore{store: st}
	mcpAppAudit = st
	mcpAppContexts = st
	// A typed nil *superagent.Orchestrator in an interface would advertise the
	// board as wired; keep the interface nil unless the supervisor's plugin is
	// active (board published, Build succeeded, services provided).
	var superagentService harnessapi.SuperagentService
	if supervisor != nil {
		superagentService = supervisor
	}
	// The superagent -> board mirror and command bridge attach in serve, after
	// the board surface exists. The service stays on the product layer so the
	// wiring does not reach back into this function's locals.
	// The identity management surface is assembled only when modules.identity
	// is enabled; core auth and the access bridge stay on the same store. A
	// disabled module answers 503 on its routes instead of pretending to be
	// wired, and it opens no additional storage.
	var identitySurface *store.Store
	if opts.Modules.Identity {
		identitySurface = st
	} else {
		log.Warn("identity module disabled: /v1/accounts, /v1/bots and the grant surface are not mounted")
	}
	// The stored models override is a tenant table on both supported backends
	// (tenant schema v13 on SQLite). The route is wired whenever a serving tenant
	// exists; the runtime seam performs its own validation/apply.
	var modelSettingsStore harnessapi.ModelSettingsStore
	if opts.TenantID != uuid.Nil {
		modelSettingsStore = st
	}
	// Identity rows live in the tenant file, so the identity stream keeps the
	// tenant's coarse data_version probe (decoupled from session SSE, which uses
	// liustack cdc/queue Follow). PostgreSQL is an external mount provider for
	// non-core namespaces, not a core backend, so only the SQLite identity
	// watch is wired here.
	var identityWatch func(uuid.UUID) (<-chan struct{}, func())
	if st.Backend() == store.BackendSQLite {
		identityWatch = st.SubscribeIdentityEvents
	}
	api := harnessapi.New(harnessapi.Config{
		Sessions: harnessapi.NewPGSessionLister(st),
		// Manual compaction and the session policy surface (change
		// keel-checkpoint). Manual compaction runs the live runner under the
		// session's run lease; the policy service reads/writes the session
		// override and always narrows it against the current tenant policy.
		CompactSession:     compactSession,
		CheckpointPolicies: checkpointPolicies,
		// Identity/access surface (change keel-bot-identity-access, A4.1): the
		// same store and authorizer the auth middleware uses. A bot invoke/start
		// creates an owned session and commits the turn through the one starter.
		Identity: identitySurface,
		Access:   accessBridge,
		// The shared write guard and freeze/unfreeze durable state. All session
		// content writes go through sessionstate with this store.
		SessionStore: st,
		// Sandbox definitions are written by the model tool; HTTP provides the
		// read surface and the sandbox.run run route. The host flags are the
		// deployment facts a settings page must not guess.
		Sandboxes:           sandboxService,
		SandboxRunner:       sandboxService,
		SandboxHostDevices:  sandboxHostDevices,
		SandboxHostCommands: sandboxHostCommands,
		// GuardianAnswers re-checks an HTTP answer to a guardian decision against
		// the declaring authority and exact parent session; the decision route's
		// session.write gate alone is not enough. The composite gate dispatches by
		// the pending decision's kind (sandbox guardian vs bash host-exec guardian).
		GuardianAnswers: hostExecGuardianAnswerGate{sandbox: sandboxService, hostExec: opts.hostExecGuardian},
		// Devices (change keel-work-ia slice C; issue #195 Q1): the SSH
		// transport target and the default-on reachability probe. Device rows
		// live in the tenant database, so the same store serves both backends;
		// the prober is left nil so the server uses device.DefaultProber.
		Devices: st,
		// Executable permission policies (change keel-bash-host-exec, #621; S1):
		// policy rows live in the tenant table on both backends. The executable
		// containment roots are the same deployment catalog the sandbox plane
		// uses (host executable roots + forbidden roots).
		PermissionPolicies:    permissionPolicyStore(identitySurface),
		PolicyExecutableRoots: sandboxService.HostExecutableRoots(),
		PolicyForbiddenRoots:  sandboxService.ForbiddenRoots(),
		IdentityWatch:         identityWatch,
		StartBotSession:       newBotSessionStarter(st, starter),
		// A Bot's Harness tool list is a whitelist of tools the deployment
		// actually serves. The lookup is resolved per request, so a plugin
		// install/uninstall moves what a new save may name without a restart.
		ToolExists: func(toolID string) bool {
			_, ok := rt.Assembly().Tools().Get(toolID)
			return ok
		},
		// The member-task projection of a captain session: the child cards stay
		// in their own ledgers and are read through parentTaskId. Read-only.
		TeamTasks: taskLog,
		// DELETE /v1/sessions/{id} is the soft delete: the session leaves the
		// list, its ledger stays (see store.ArchiveSession). The active run is
		// cancelled before the transient partial state is released, so a live
		// producer cannot outlive it; a frame that still lands afterwards is
		// dropped by the released tombstone, and the hub keeps no entry per
		// archived session.
		ArchiveSession: newProductArchiveSession(opts.Bash, func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
			return harnessext.ArchiveSessionState(ctx, log, cancelFn, st.ArchiveSession, partials, tenantID, sessionID)
		}),
		Cancel: cancelFn,
		// Durable stop routes: the store owns the epoch/target transaction; the
		// RunControl is the exact local-attempt cancel/wait seam.
		Stops:     st,
		StopLocal: runControl,
		// Durable stop completion (S2): stop a pending BrowserPort needs_human
		// lease renewal for every target session the stop settled. Nil-safe: the
		// host runtime may be absent in a deployment without an audit ledger.
		StopRenewals: browserPortStopRenewals(opts.browserRuntime),
		// A product write must land on a session this tenant owns: a decision
		// opened on a missing session would be an orphan row.
		SessionExists: func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
			_, exists, err := st.SessionOwner(ctx, tenantID, sessionID)
			return exists, err
		},
		Decisions:     decisions,
		Approvals:     approvals,
		Notifications: notifications,
		// The public VAPID identity (#349 stage 3): the route answers the public
		// key and subject, or 503 push_unconfigured when the deployment has no
		// push keys. The private key has no seam and no accessor.
		VAPID:         webPushPublicKeySource(webPushConfig),
		Partials:      partials,
		Plugins:       plugins,
		PluginManager: manager,
		// The mount/binding topology (change keel-storage-mounts). The seam is
		// nil on the legacy single-store path (no mounts declared), and then
		// every /v1/storage route answers 503 and the capability flags are
		// false. The running process keeps the namespaces it already opened;
		// a committed rebind answers restartRequired.
		Storage: newStorageSeam(opts.StorageManager),
		// The realtime half of the same seam (GET /v1/storage/events). Nil on the
		// legacy path, so storage.events is false there and the route answers 503
		// with its own code.
		StorageEvents: newStorageEventSource(opts.StorageManager),
		// The approval refusal of a lifecycle write never reaches the manager, so
		// the product API writes its audit row through the store directly; the
		// bridge's tool calls execute over the same registry the model uses, and
		// plugin UIs receive the host theme tokens with their state.
		PluginAuditWriter: pluginAudit,
		PluginTools:       &pluginToolBridge{index: toolIndex, manager: manager},
		// Static process plugins and the durable action envelope (change
		// keel-plugin-runtime). Both are nil when the deployment declares no
		// process plugin; the routes then answer 503.
		PluginActions: opts.PluginActions,
		StaticPlugins: func() []pluginassembly.Status {
			if opts.StaticPlugins == nil {
				return nil
			}
			return opts.StaticPlugins.Statuses()
		},
		// Telemetry status and the enable question read the process hub and the
		// tenant section; the question re-reads the stored document so it shows
		// what the next enable will actually apply.
		Telemetry: rt.TelemetryHub(),
		TelemetryApproval: func() []string {
			return telemetryApprovalLinesWithLoader(opts.TelemetryConfig, opts.TelemetryConfigLoader)
		},
		Theme: theme,
		// Chat commands (change keel-plugin-commands): the durable invocation
		// state machine is the same store; plugin commands come from the live
		// manager registry and execute through Manager.InvokePluginTool (never
		// the UI bridge's index); skills are the tenant library. A command is
		// idle-only, so the idle seam reads the durable run row: queued/pending/
		// running means a turn is owed or in flight.
		CommandStore:   commandStore,
		CommandPlugins: manager,
		CommandTools:   manager,
		CommandSkills:  opts.Skills,
		SessionIdle: func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
			run, err := st.GetRun(ctx, tenantID, sessionID)
			if errors.Is(err, store.ErrNoRun) {
				return true, nil
			}
			if err != nil {
				return false, err
			}
			switch run.Status {
			case store.RunQueued, store.RunPending, store.RunRunning:
				return false, nil
			default:
				return true, nil
			}
		},
		// MCP Apps (P2): the catalogue/document surface and the two capability
		// inputs (the configured sandbox origin and the host theme palettes the
		// View maps onto the apps standard variables). Nil registry answers 501
		// on the MCP app routes and reports mcp.apps=false.
		MCPApps:              mcpApps,
		MCPAppsSandboxOrigin: mcpAppsSandboxOrigin,
		MCPAppsTheme:         theme,
		// The app bridge (P3): tools/call and resources/read execute over the
		// same MCP connections the model uses; a confirmed ui/message commits
		// through the runtime's shared input path; every action reaches the
		// durable audit table.
		MCPAppRuntime:     mcpAppRuntimeOrNil(rt),
		MCPAppAudit:       mcpAppAudit,
		MCPAppInputCommit: mcpAppInputCommit(st, admission, edge, maxUpload, placementPrepare),
		// P5.5: ui/update-model-context persists into mcp_app_contexts (never the
		// ledger); the runner reads the same table for the next attempt.
		MCPAppContexts: mcpAppContexts,
		// P4: the dispatcher is wired by the MCP service (Events above), so the
		// events capability is honest for clients that gate on it.
		MCPEvents:     true,
		MCPAppMetrics: mcpMetrics,
		Triggers:      triggers,
		Subagents:     subagents,
		// The durable spawn-link projection: the registry is a warm index, this
		// is what GET /v1/subagents?rootSessionId= and the single-record read
		// answer after a restart.
		SubagentLinks: subagentLinks,
		// The read-only collaboration catalogue (change keel-collab-core):
		// enabled and disabled modes alike, so a client can keep existing work
		// visible after a disable.
		CollabModes: collabModes.List,
		// The read-only super-agent ticket board / attention inbox. Nil keeps
		// both routes at 503 and superagent.board=false.
		Superagent: superagentService,
		// board reports the task board surface. It is wired only when the
		// module opened a surface, and the closure re-reads the deployment
		// tenant's board.enabled switch so an explicit false hides the client's
		// entry (issue #146). A disabled module is a nil seam: false.
		BoardAvailable: boardAvailableFor(boardSurface),
		Hooks:          hooks,
		ModelsLive: func() harnessapi.ModelCatalog {
			if rt.Models() == nil {
				return nil
			}
			return modelSeam
		},
		ModelSettingsStore:   modelSettingsStore,
		ModelSettingsRuntime: modelSeam,
		// After a models write or reset is applied, converge the seeded Owner
		// Bot still carrying the zero-config placeholder onto the serving default
		// model (issue #714) without a restart. The boot reconcile rules and
		// guards are reused; failures are logged and never change the accepted
		// settings result.
		ModelSettingsApplied: func(applyCtx context.Context, tenantID uuid.UUID) {
			ownerBotModelSettingsApplied(applyCtx, st, rt, tenantID, opts.LocalAdmin.AccountID,
				opts.AuthMode.usesLocalAdmin(), log)
		},
		// The models.csv catalog refresh status: wired by runServe from the
		// background refresher owned by the process (nil falls back to the
		// embedded catalog facts).
		ModelCatalogStatus: opts.modelCatalogStatus,
		// A provider test is one minimal upstream request through the same
		// credential resolution an attempt uses; the CLI never sees the value.
		ProviderProber: modelSeam,
		// Provider deletion protection reads the agent/team registry (a provider
		// an agent or a team still binds is refused, with the referrers listed).
		ProviderReferences: st,
		SecretStore:        secretStore,
		SecretStoreReason:  secretReason,
		// The active config.toml file version/hash and rotation facts are a
		// capability fact. They describe the file and the capture policy source,
		// not the run's loadout-derived configHash.
		ConfigFileStatus: func() *harnessapi.ConfigFileCapabilities {
			if opts.ConfigLoader == nil {
				return nil
			}
			status := opts.ConfigLoader.Status()
			block := harnessapi.ConfigFileCapabilities{
				Exists:         status.Exists,
				Revision:       status.Revision,
				Hash:           status.Hash,
				AnchorEventSeq: status.AnchorEventSeq,
				CaptureMode:    status.CaptureMode,
				Rotations:      status.Rotations,
			}
			if fact := status.LastRotation; fact != nil {
				block.LastRotation = &harnessapi.ConfigFileRotation{
					Revision:         fact.Revision,
					Hash:             fact.Hash,
					AnchorEventSeq:   fact.AnchorEventSeq,
					PreviousRevision: fact.PreviousRevision,
					PreviousHash:     fact.PreviousHash,
					RotatedAt:        fact.RotatedAt.Format(time.RFC3339Nano),
				}
			}
			return &block
		},
		// The skill settings surface and the session-local completion sources:
		// both read services the tools already use, never a second copy.
		Skills: opts.Skills,
		// The local self-update state machine (nil on a multi-tenant or daemon
		// deployment: /v1/settings/update answers 501).
		Updates:      opts.Updates,
		SessionFiles: opts.FileService,
		SessionTasks: taskLog,
		// Bounded transcript search/export (W12 `keel.session-query`). The
		// handler filters every candidate through the same access relation the
		// session list uses.
		SessionSearch: sessionSearch,
		SessionExport: sessionExport,
		// The run surface's task panel (W4): the task-log projection read and
		// the file manifest's bounded read behind the resource preview. Both
		// are the services the tools already use; neither writes task state.
		TaskPanel: taskLog,
		// The human-facing card writes (keel#54): the same task-log service the
		// `tasks` tool drives, so HTTP and run writes share one ledger.
		TaskWrites:  taskLog,
		FilePreview: filePreviewFor(opts.FileService),
		// Session artifact readback (issue #133 PR4): the same process-wide
		// layerfs store the media tools write into. The reader checks the
		// session's retention reference and the adapter metadata record; it
		// streams the object, never the whole file.
		SessionArtifacts: sessionArtifactsFor(artifacts),
		// The external-run projection (change keel-oar-renderer): the session's
		// external marks come from the same store the rest of the request path
		// reads, and the journal directory is the deployment's OAR journal
		// (-oar-journal-dir > KEEL_OAR_JOURNAL_DIR, resolved in main.go). Empty
		// keeps the route registered and answering 501 oar_not_wired.
		ExternalSessions: externalSession,
		OARJournalDir:    opts.OARJournalDir,
		// Tenancy surface (change keel-ga §2): the operator provisioning path and
		// the tenant's own quota projection. Both read the same store the request
		// path uses; neither is reachable with a tenant credential alone.
		Provisioner: tenantProvisioner{store: st},
		Quota:       quotaReporter{store: st, edge: edge},
		// The discovery document reports the same budget the fetch route enforces;
		// the closure reads the live service, so a lowered/raised budget is published.
		URLFetchLimits:     fetchLimits,
		AdminKey:           adminKeyFromEnv,
		BrowserPortJournal: opts.BrowserPortJournal,
		RunStatus: func(tenantID, sessionID uuid.UUID) (string, bool) {
			return runControl.Status(kernel.Scope{TenantID: tenantID, SessionID: sessionID})
		},
	})
	// A lifecycle write (API or creation tool) invalidates the tenant's plugin
	// inventory over the same SSE tail the identity pages use; the client
	// re-reads GET /v1/plugins, never a row from the event.
	manager.SetChangeSink(api.PublishPluginChange)
	// A successful super-agent ticket/Attention write invalidates the board and
	// Attention inbox over the same SSE tail; the client re-reads the board,
	// never a row from the event.
	superagentChanges.set(api)
	// The Owner Bot is the first agent an operator can talk to. It is seeded
	// through the ordinary identity store (independent bot account + tenant-admin
	// grants) once a default model and the current tool assembly exist. A
	// model-less auth=required deployment defers; the built-in local admin seeds
	// with the placeholder model so a fresh desktop is never empty.
	seedOwner := func(seedCtx context.Context, actorAccountID uuid.UUID) {
		seedOwnerBotForBoot(seedCtx, st, opts.TenantID, actorAccountID, rt, accessBridge, log, opts.AuthMode.usesLocalAdmin())
	}
	auth, err := newAuthController(authConfig{
		Mode:               opts.AuthMode,
		Store:              st,
		TenantID:           opts.TenantID,
		SecretKey:          opts.SecretKey,
		LocalAdmin:         opts.LocalAdmin,
		BrowserPortEnabled: surface.browserPort != nil,
		OnBootstrap: func(bootstrapCtx context.Context, account store.AccountRecord) {
			seedOwner(bootstrapCtx, account.ID)
		},
	}, log)
	if err != nil {
		return nil, err
	}
	if opts.AuthMode.usesLocalAdmin() {
		seedOwner(ctx, opts.LocalAdmin.AccountID)
	} else if account, found, lookupErr := firstSuperAdminAccount(ctx, st, opts.TenantID); lookupErr != nil {
		log.Warn("owner bot seed: cannot read the first super admin", "err", lookupErr)
	} else if found {
		seedOwner(ctx, account.ID)
	}

	layer := &productLayer{
		hooks:              hooks,
		decisions:          decisions,
		approvals:          approvals,
		partials:           partials,
		runCtrl:            runControl,
		starter:            starter,
		subagents:          subagents,
		collabModes:        collabModes,
		triggers:           triggers,
		plugins:            plugins,
		pluginManager:      manager,
		pluginSurface:      surface,
		notifications:      notifications,
		taskLog:            taskLog,
		api:                api,
		auth:               auth,
		browserPort:        surface.browserPort,
		browserPortHost:    surface.browserPortHost,
		access:             accessBridge,
		servicePlugins:     servicePlugins,
		superagent:         superagentService,
		superagentProvider: superagentProvider,
	}
	layer.closeFns = []func(context.Context){
		// First in the slice means last on the reverse walk: the callback stops
		// after the supervised sidecars (and their in-flight calls) are gone.
		// It closes through surface (never the ownership flag, which is cleared
		// on the successful return below).
		func(ctx context.Context) { surface.projectRoot.Close(ctx) },
		func(ctx context.Context) { surface.callback.Close(ctx) },
		func(ctx context.Context) { plugins.Close(ctx) },
		func(ctx context.Context) { triggers.CloseContext(ctx) },
		func(ctx context.Context) { decisions.CloseContext(ctx) },
		func(ctx context.Context) { hooks.CloseContext(ctx) },
		func(context.Context) {
			surface.stopBrowserPortSweep()
			if surface.browserPortHost != nil {
				surface.browserPortHost.Close()
			}
		},
	}
	// productLayer.close owns the reverse unload and the namespace handle from
	// here on.
	callbackOwned = nil
	pluginsUnowned = nil
	superagentProviderOwned = true
	return layer, nil
}

// serveReservedSessionID reports the tenant-derived decision namespaces a
// client must never create/claim through POST /v1/sessions: plugin approvals
// and policy approvals (change keel-bash-host-exec, #621; S3).
func serveReservedSessionID(tenantID, sessionID uuid.UUID) bool {
	return sessionID == harnessext.PluginApprovalSessionID(tenantID) ||
		sessionID == policyconsent.Session(tenantID)
}

// permissionPolicyStore avoids assigning a typed-nil *store.Store to the
// store interface: a nil pointer in a non-nil interface would pass the
// harnessapi readiness check and panic on the first method call. A disabled
// identity module leaves the seam nil so the route answers 503.
func permissionPolicyStore(st *store.Store) harnessapi.PermissionPolicyStore {
	if st == nil {
		return nil
	}
	return st
}

// newBotSessionStarter is the bot invoke/team start seam. It writes the session
// ownership (bot → account, initiator, optional team mission) before committing
// the turn, so a new session is private from its first row. The turn itself goes
// through the same TurnStarter triggers and sub-agents use.
func newBotSessionStarter(st *store.Store, starter *harnessext.TurnStarter) func(context.Context, harnessapi.BotSessionRequest) (harnessapi.BotSessionResult, error) {
	return func(ctx context.Context, request harnessapi.BotSessionRequest) (harnessapi.BotSessionResult, error) {
		if st == nil || starter == nil {
			return harnessapi.BotSessionResult{}, errors.New("bot session starter is not configured")
		}
		sessionID := request.SessionID
		if sessionID == uuid.Nil {
			sessionID = uuid.New()
		}
		if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
			TenantID: request.TenantID, SessionID: sessionID, BotID: request.BotID,
			AccountID: request.AccountID, CreatedByAccountID: request.ActorAccountID,
			TeamBotID: request.TeamBotID,
		}); err != nil {
			return harnessapi.BotSessionResult{}, err
		}
		var extras map[string]any
		var teamStart *harnessext.TeamStart
		if request.TeamBotID != "" {
			// A team start names the TeamBot in the input's selection fact: the
			// attempt resolves the captain/mission/roster from it, and the session
			// ownership below records the same team as the mission snapshot.
			extras = map[string]any{
				"selection": map[string]string{"teamBotId": request.TeamBotID},
				"teamBotId": request.TeamBotID,
			}
			if request.Mission != "" {
				extras["teamMission"] = request.Mission
			}
			teamStart = &harnessext.TeamStart{
				TeamID: request.TeamBotID, TeamRevision: request.TeamRevision,
				TeamHash: request.TeamHash, CaptainBotID: request.BotID, Mission: request.Mission,
			}
		} else {
			// A bot invoke names the Bot in the selection fact so the attempt uses
			// that Bot's Role/Harness prompt, tool whitelist and default model.
			extras = map[string]any{
				"selection": map[string]string{"botId": request.BotID},
			}
		}
		result, err := starter.StartTurn(ctx, harnessext.StartTurnRequest{
			TenantID: request.TenantID, SessionID: sessionID,
			Text: request.Text, RequestID: request.RequestID, Extras: extras,
			TeamStart: teamStart,
		})
		if err != nil {
			return harnessapi.BotSessionResult{}, err
		}
		return harnessapi.BotSessionResult{
			SessionID: result.SessionID, Seq: result.Seq,
			RequestID: result.RequestID, Deduped: result.Deduped,
		}, nil
	}
}

// pluginSurface is the product's plugin layer: the lifecycle authority, the
// tool index the UI bridge shares with the model registry, and the runtime the
// api reads snapshots from.
type pluginSurface struct {
	manager   *harnessext.Manager
	toolIndex *productToolIndex
	runtime   *harnessext.Runtime
	// callback is the loopback verification listener; nil when trusted context
	// is unarmed (no deployment secret/access bridge).
	callback *pluginContextCallback
	// projectRoot is the project file-root host and its sidecar guard; nil when
	// the project configures no [project] product.
	projectRoot *projectRootWiring
	// browserPort is the v1 wire surface. It shares the sidecar verifier and its
	// nonce registry; nil when trusted context is unarmed.
	browserPort *browserPortWiring
	// browserPortHost is the host BrowserPort runtime (adapter + auditor +
	// journal + shared executor), independent of the sidecar wire route. It is
	// nil only when no BrowserPort audit ledger is wired.
	browserPortHost *browserPortRuntime
	// stopBrowserPortSweep stops the idle lease-expiry audit ticker; nil when
	// no BrowserPort surface is armed.
	stopBrowserPortSweep func()
	// networkBridge is the platform's plugin HTTP surface registry (change
	// keel-plugin-network-bridge); nil when the deployment switch is off.
	networkBridge *netbridge.Registry
}

// trustedOptions unwraps the loader options from the wiring (nil when unarmed).
func trustedOptions(wiring *trustedContextWiring) *harnessext.TrustedContextOptions {
	if wiring == nil {
		return nil
	}
	return wiring.Options
}

// newPluginSurface builds the plugin lifecycle authority over the live host
// assembly: the bundled plugin set this product ships (ordinary plugin packages
// whose manifests live in the binary — the manager drives their enablement like
// any other plugin, so `keel.example` can be disabled from the API and stays
// disabled), the runtime publication sinks, and the sidecar loader of this
// build. persistence is the durable inventory/audit store (nil keeps the
// manager in memory). The manager is booted — the inventory is reconciled
// against what is on disk and assembled from persisted intent, so a plugin an
// operator disabled stays disabled — before it is returned.
//
// It is a constructor rather than inline code so the serving path and its tests
// share exactly this wiring: the model-side proof that a plugin's prompt
// section reaches the system prompt rides on these sinks.
// trustedAccessBridge is the principal/grants source a trusted sidecar call
// needs. *accesswire.Bridge satisfies it in production; tests substitute a
// fake to exercise the production wiring without PostgreSQL.
type trustedAccessBridge interface {
	SessionPrincipal(ctx context.Context, tenantID, sessionID uuid.UUID) (access.Principal, error)
	Effective(ctx context.Context, principal access.Principal) (access.Grants, error)
}

// trustedContextWiring is the host side of the sidecar invocation envelope
// (change plugin-trusted-context). Options arm the sidecar loader. The callback
// builds its own verifier from Signer/Secret/Registry; Verifier is a second
// verifier over the same key, registry and signer.Replay() for the BrowserPort
// wire, so both surfaces share one nonce registry and an envelope is single-use
// across them.
type trustedContextWiring struct {
	Options  *harnessext.TrustedContextOptions
	Signer   *plugincontext.Signer
	Secret   []byte
	Registry *plugincontext.KeyRegistry
	Verifier *plugincontext.Verifier
}

// newTrustedContextWiring derives the signing key (HKDF) from the deployment
// secret; the principal resolver is the same access bridge toolauth authorizes
// against, so a sidecar sees exactly the identity the runtime checked. Without a
// secret or bridge the seam is unarmed: a plugin declaring trusted tools refuses
// activation instead of falling back to arguments.
func newTrustedContextWiring(opts serveOptions, bridge trustedAccessBridge, log *slog.Logger) *trustedContextWiring {
	if isNilInterface(bridge) || len(opts.SecretKey) < plugincontext.MinSecretBytes {
		log.Warn("plugin trusted context is unarmed: a deployment secret (KEEL_SECRET_KEY) and the access bridge are required; trusted sidecar tools will refuse activation")
		return nil
	}
	registry := plugincontext.NewKeyRegistry(access.Keys())
	signer, err := plugincontext.NewSigner(plugincontext.SignerOptions{
		Secret:   opts.SecretKey,
		Registry: registry,
		TTL:      plugincontext.DefaultTTL,
	})
	if err != nil {
		log.Error("plugin trusted context is unarmed: derive the invocation key", "err", err)
		return nil
	}
	verifier, err := plugincontext.NewVerifier(plugincontext.VerifierOptions{
		Secret:   opts.SecretKey,
		Registry: registry,
		Replay:   signer.Replay(),
	})
	if err != nil {
		log.Error("plugin trusted context is unarmed: derive the verification key", "err", err)
		return nil
	}
	options := &harnessext.TrustedContextOptions{
		Signer: signer,
		Caller: func(ctx context.Context, tenantID, sessionID uuid.UUID) (harnessext.TrustedCaller, error) {
			principal, err := bridge.SessionPrincipal(ctx, tenantID, sessionID)
			if err != nil {
				return harnessext.TrustedCaller{}, err
			}
			grants, err := bridge.Effective(ctx, principal)
			if err != nil {
				return harnessext.TrustedCaller{}, err
			}
			scopes := make(map[string]string, len(grants))
			for key, scope := range grants {
				scopes[key] = string(scope)
			}
			return harnessext.TrustedCaller{
				Principal: plugincontext.Principal{
					TenantID:  principal.TenantID.String(),
					BotID:     principal.BotID,
					AccountID: principal.AccountID.String(),
					SessionID: sessionID.String(),
				},
				Grants: scopes,
			}, nil
		},
	}
	return &trustedContextWiring{
		Options:  options,
		Signer:   signer,
		Secret:   opts.SecretKey,
		Registry: registry,
		Verifier: verifier,
	}
}

// isNilInterface catches a typed nil pointer stored in an interface, which a
// plain `v == nil` check does not.
func isNilInterface(v any) bool {
	if v == nil {
		return true
	}
	value := reflect.ValueOf(v)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func newPluginSurface(ctx context.Context, rt *servicehost.Runtime, persistence harnessext.PluginPersistence, opts serveOptions, accessBridge trustedAccessBridge, hooks *harnessext.HookBus, triggers *harnessext.TriggerEngine, decisions *harnessext.DecisionBroker, approvals *approval.Service, notifications *notify.Service, subagents *harnessext.SubagentRunner, partials *harnessext.PartialHub, tasks *tasklog.Service, lookupSecret func(string) (string, bool), log *slog.Logger) (*pluginSurface, error) {
	builtinManifests, err := builtin.Manifests()
	if err != nil {
		return nil, fmt.Errorf("builtin plugin manifests: %w", err)
	}
	// Creation mode drives the plugin manager itself, so its factory resolves the
	// manager lazily: the manager is built with (and after) this builtin set.
	var pluginManager *harnessext.Manager
	// The verification callback must exist before the manager boots: Boot
	// activates sidecars, and a sidecar only learns the callback URL/secret from
	// its environment. The listener is loopback-only and its audit sink writes
	// to the real plugin_audit store. Ownership transfers to the product layer
	// on a successful return; any error below closes it here.
	//
	// The callback's audit sink is the durable plugin inventory; without it the
	// seam is unarmed (a trusted sidecar tool refuses activation) rather than
	// serving an unauditable identity.
	trusted := newTrustedContextWiring(opts, accessBridge, log)
	if trusted != nil && persistence == nil {
		log.Warn("plugin trusted context is unarmed: no durable plugin audit store is wired")
		trusted = nil
	}
	// The host BrowserPort runtime is independent of the sidecar wire route: it
	// is built from the core store's auditor, journal and selected adapter
	// whenever the audit ledger is wired, so the model path can run without a
	// sidecar audience/secret. Adapter selection stays fail-closed/mock-dev-only.
	// Select the adapter once so the wire and the host runtime share one port
	// (one lease registry and one lease-event queue when the mock is enabled).
	browserPortSelected := browserPortAdapter(opts.BrowserPortMock)
	browserPortSelectedName := browserPortAdapterName(opts.BrowserPortMock)
	var browserPortHost *browserPortRuntime
	if opts.BrowserPortAudit != nil {
		hostRuntime, runtimeErr := newBrowserPortRuntime(browserPortRuntimeOptions{
			Port:    browserPortSelected,
			Audit:   opts.BrowserPortAudit,
			Journal: opts.BrowserPortJournal,
			Adapter: browserPortSelectedName,
			Logger:  log,
		})
		if runtimeErr != nil {
			return nil, fmt.Errorf("browser port runtime: %w", runtimeErr)
		}
		browserPortHost = hostRuntime
	}
	var callback *pluginContextCallback
	hostEnv := map[string]string{}
	if trusted != nil {
		callback, err = startPluginContextCallback(trusted.Signer, trusted.Secret, trusted.Registry, opts.TenantID, persistence, log)
		if err != nil {
			return nil, err
		}
		hostEnv[plugincontext.EnvCallbackURL] = callback.URL()
		hostEnv[plugincontext.EnvServiceSecret] = callback.Secret()
	}
	// BrowserPort's two host-generated values must exist before manager.Boot:
	// Boot activates sidecars, and the loader reads HostEnv at activation. Only
	// the envelope audience waits for the manifests Boot discovers; the secret
	// does not depend on the audience, so generating it here closes the 1.3
	// ordering gap without restarting an already-running sidecar. The values are
	// injected only into a manifest that declares both names (the loader also
	// fails a partial declaration), and the secret is never logged or persisted.
	//
	// A caller without a bound listener (tests) keeps the default address; the
	// serving path always passes the listener it bound before this constructor.
	browserPortListenAddr := opts.Addr
	if strings.TrimSpace(browserPortListenAddr) == "" {
		browserPortListenAddr = defaultServeAddr
	}
	browserPortURLValue, browserPortURLErr := browserPortURL(browserPortListenAddr)
	browserPortSecret, err := plugincontext.NewServiceSecret()
	if err != nil {
		return nil, err
	}
	if browserPortURLErr != nil {
		// A listener bound to a non-loopback address cannot serve the
		// loopback-only wire. Do not hand a sidecar a URL that always fails. The
		// warning waits for the post-Boot audience derivation: an unrelated
		// deployment that never configures the port must stay quiet, and the
		// configured case fails startup there.
	} else {
		hostEnv[browserPortEnvURL] = browserPortURLValue
		hostEnv[browserPortEnvSecret] = browserPortSecret
	}
	// The audience is derived after Boot from the discovered manifests, but the
	// values above are already in HostEnv. The consumer starts permissive for
	// Boot (two declaring sidecars make startup fail) and is frozen to the one
	// audience plugin afterwards, so a later install cannot acquire the secret.
	browserPortConsumer := &browserPortEnvConsumer{}
	// Ownership is registered before any later constructor can fail: the
	// BrowserPort and project-root wiring below may return an error, and the
	// loopback callback listener must not leak on those paths.
	callbackOwned := callback
	defer func() {
		if callbackOwned != nil {
			closeCtx, cancel := context.WithTimeout(context.Background(), serveShutdownTimeout)
			defer cancel()
			callbackOwned.Close(closeCtx)
		}
	}()
	// The plugin network bridge is a deployment switch: when on, a sidecar that
	// declares provides.network_bridge gets a loopback port and this origin as
	// its public base. The switch chooses whether the platform offers the IO
	// capability at all; the plugin decides whether it uses it.
	publicBaseURL := strings.TrimSpace(os.Getenv("KEEL_PUBLIC_BASE_URL"))
	var networkBridgeRegistry *netbridge.Registry
	if pluginNetworkBridgeEnabled(os.Getenv("KEEL_PLUGIN_NETWORK_BRIDGE")) {
		networkBridgeRegistry = netbridge.NewRegistry(log)
		log.Info("plugin network bridge enabled", "public_base", publicBaseURL != "")
	} else {
		log.Info("plugin network bridge disabled", "switch", "KEEL_PLUGIN_NETWORK_BRIDGE=off")
	}
	// Project file roots are opt-in per project: a project without a product
	// namespace exposes no data root, and a plugin's DataRoot stays nil.
	projectRoots, err := newProjectRootWiring(opts, log)
	if err != nil {
		return nil, err
	}
	projectRootOwned := projectRoots
	defer func() {
		if projectRootOwned != nil {
			closeCtx, cancel := context.WithTimeout(context.Background(), serveShutdownTimeout)
			defer cancel()
			projectRootOwned.Close(closeCtx)
		}
	}()
	var (
		dataRootSource harnessext.DataRootSource
		managerRoots   harnessext.ProjectRoots
		sidecarRoots   harnessext.SidecarDataRootProvider
	)
	if projectRoots != nil {
		dataRootSource = projectRoots.host
		managerRoots = projectRoots.host
		sidecarRoots = projectRoots.host
	}
	builtinFactories := map[string]func() *harnessext.Plugin{
		harnessext.ExamplePluginID: func() *harnessext.Plugin {
			return harnessext.NewExamplePlugin(harnessext.ExamplePluginOptions{
				TenantID: opts.TenantID.String(),
				Interval: opts.ExampleInterval,
				// A signed webhook delivery proves its origin with this key. The
				// value is resolved from the environment at registration; without
				// it the trigger stays fail-closed for signed deliveries and the
				// manual fire route remains available.
				WebhookSecretEnv: "KEEL_EXAMPLE_WEBHOOK_SECRET",
				BotID:            opts.ExampleBotID,
			})
		},
		harnessext.OpenIntelligentPluginID: func() *harnessext.Plugin {
			return harnessext.NewOpenIntelligentPlugin()
		},
		testkit.PluginID: func() *harnessext.Plugin { return harnessext.NewTestkitPlugin() },
		harnessext.FilePluginID: func() *harnessext.Plugin {
			return harnessext.NewFilePlugin(harnessext.FilePluginOptions{Service: opts.FileService})
		},
		harnessext.ModelPluginID:   func() *harnessext.Plugin { return harnessext.NewModelPlugin() },
		harnessext.BotPluginID:     func() *harnessext.Plugin { return harnessext.NewBotPlugin() },
		harnessext.TeamBotPluginID: func() *harnessext.Plugin { return harnessext.NewTeamBotPlugin() },
		harnessext.SpillPluginID:   func() *harnessext.Plugin { return harnessext.NewSpillPlugin() },
		harnessext.CreationPluginID: func() *harnessext.Plugin {
			return harnessext.NewCreationPlugin(harnessext.CreationOptions{
				Manager:  func() *harnessext.Manager { return pluginManager },
				TenantID: opts.TenantID,
			})
		},
		harnessext.TasksPluginID: func() *harnessext.Plugin {
			return harnessext.NewTasksPlugin(harnessext.TasksOptions{Service: tasks})
		},
		// keel.skills is constructed from the deployment's managed library, the
		// same instance `skills manage/sources` and the settings page drive —
		// never a second registry. A deployment without a library (tests, an
		// unwired product) leaves the backend nil and every internal tool
		// answers typed not_wired.
		harnessext.SkillsPluginID: func() *harnessext.Plugin {
			var library harnessext.SkillsBackend
			if opts.Skills != nil {
				library = opts.Skills
			}
			return harnessext.NewSkillsPlugin(harnessext.SkillsOptions{Library: library})
		},
		harnessext.ShellPluginID: func() *harnessext.Plugin {
			return harnessext.NewShellPlugin(harnessext.ShellOptions{
				Service:  func() *jobqueue.Manager { return opts.Bash },
				TenantID: opts.TenantID,
				Checkpoint: func(ctx context.Context) (map[string]any, error) {
					return checkpointDocument(ctx, opts.Workspace)
				},
				// bash {action:"decide"} answers a pending host-exec guardian request
				// in the caller's session or parent session (change keel-bash-host-exec,
				// #621; task 2.7). A deployment without the transport answers typed
				// not_wired.
				GuardianAnswers: opts.hostExecGuardian,
				Caller:          hostExecShellCaller(accessBridge),
			})
		},
		harnessext.ApprovalPluginID: func() *harnessext.Plugin {
			return harnessext.NewApprovalPlugin(harnessext.ApprovalOptions{
				Decisions:  decisions,
				Provenance: approvals,
				Logger:     log,
			})
		},
		harnessext.NotifyPluginID: func() *harnessext.Plugin {
			return harnessext.NewNotifyPlugin(harnessext.NotifyOptions{
				Service: notifications,
				Logger:  log,
			})
		},
		harnessext.TelemetryPluginID: func() *harnessext.Plugin {
			return harnessext.NewTelemetryPlugin(harnessext.TelemetryPluginOptions{
				TenantID:     opts.TenantID.String(),
				Config:       opts.TelemetryConfig,
				ConfigLoader: opts.TelemetryConfigLoader,
				LookupSecret: lookupSecret,
				Logger:       log,
			})
		},
	}
	builtins := make([]harnessext.Builtin, 0, len(builtinManifests))
	for _, manifest := range builtinManifests {
		if manifest.ID == harnessext.ExamplePluginID && strings.TrimSpace(opts.ExampleBotID) == "" {
			// The example factory declares its triggers only when a Bot is
			// configured (an unowned trigger cannot register). Keep the
			// advertised manifest consistent with what actually loads.
			manifest.Provides.Triggers = nil
		}
		factory, ok := builtinFactories[manifest.ID]
		if !ok {
			return nil, fmt.Errorf("no built-in plugin is registered for the manifest %s", manifest.ID)
		}
		defaultEnabled := manifest.ID != testkit.PluginID && manifest.ID != harnessext.TelemetryPluginID
		builtins = append(builtins, harnessext.Builtin{Manifest: manifest, Factory: factory, DefaultEnabled: defaultEnabled})
	}
	// The tool index mirrors the dynamic tool set the plugin runtime publishes:
	// the plugin UI bridge calls a plugin's own tools through it, so a bridge call
	// executes exactly what the model would execute.
	toolIndex := newProductToolIndex()
	auditSink := func(ctx context.Context, pluginID, version, action, result string, detail map[string]any) {
		if pluginManager == nil {
			return
		}
		tenantID := opts.TenantID
		pluginManager.RecordAudit(ctx, harnessext.AuditContext{TenantID: &tenantID, Actor: "system:plugin-start"},
			pluginID, version, action, result, detail)
	}
	plugins := newPluginRuntime(rt, toolIndex, hooks, triggers, decisions, subagents, partials, dataRootSource, auditSink, log)
	manager, err := harnessext.NewPluginManager(harnessext.ManagerOptions{
		// Plugin install/state/audit is tenant-scoped (keel-creation). `keel serve`
		// is a single-tenant process, so this is the one tenant and the only code
		// path.
		TenantID:    opts.TenantID,
		Root:        opts.PluginsRoot,
		Runtime:     plugins,
		Persistence: persistence,
		Builtins:    builtins,
		// The sidecar loader is the one loading strategy this build ships for
		// non-compiled kinds; the manager installs its denial and invocation
		// sinks so a sidecar's refusals and calls land in the audit trail (spec
		// P3). Trusted context is armed from the deployment secret below; when it
		// is unarmed a plugin declaring trusted tools refuses activation rather
		// than falling back to args-only identity.
		Loaders: map[pluginpkg.Kind]harnessext.PluginLoader{
			pluginpkg.KindSidecar: harnessext.NewSidecarLoader(harnessext.SidecarOptions{
				KeelVersion:    version,
				Logger:         log,
				TrustedContext: trustedOptions(trusted),
				HostEnv:        hostEnv,
				// The BrowserPort URL and per-process secret are a pair: a
				// manifest listing one without the other fails activation
				// instead of starting with half a configuration.
				HostEnvGroups: []harnessext.HostEnvGroup{{
					Names: []string{browserPortEnvURL, browserPortEnvSecret},
				}},
				// Only the boot-derived audience plugin may hold the secret
				// after Boot; during Boot the unique-match check is the gate.
				HostEnvGroupConsumer: browserPortConsumer.Allows,
				DataRoots:            sidecarRoots,
				// The Desk CU adapter discovers its endpoint and reads its
				// Bearer token from Keel's user-level token file. Keel injects
				// those process-configuration values only into manifests that
				// declare the names (keel.computer-use does), never into the
				// model context. The token value itself never travels here.
				SuppliedEnv: deskcu.AdapterEnvironment(),
				// Stable task/idempotency identity is a Desk-adapter extension.
				// The legacy fde2e-cu reference core has a closed command union
				// and must not receive the fields.
				InjectCUIdentity: deskcu.DeskAdapterConfigured(os.Getenv),
				// The platform-owned HTTP surface: a sidecar that declares
				// provides.network_bridge gets a loopback port and the public
				// base of this deployment, injected in its environment. Empty
				// when the deployment switch is off (KEEL_PLUGIN_NETWORK_BRIDGE=off).
				NetworkBridge: networkBridgeRegistry,
				PublicBaseURL: publicBaseURL,
			}),
		},
		KeelVersion: version,
		Logger:      log,
		// Plugin manifests may narrow the host permission keys their trusted
		// tools receive, but only keys from the closed access registry exist:
		// a plugin can never register a global key at runtime.
		KnownPermissionKey: func(key string) bool { return access.ValidateKey(key) == nil },
		ProjectRoots:       managerRoots,
		// Telemetry lifecycle rows carry the exporter/signals/endpoint/sampling
		// projection; header values and payloads never enter audit.
		AuditDetail: func(pluginID string) map[string]any {
			hub := rt.TelemetryHub()
			if pluginID != harnessext.TelemetryPluginID || hub == nil {
				return nil
			}
			status := hub.Status()
			detail := map[string]any{
				"telemetryState":   string(status.State),
				"adapter":          status.Config.Adapter,
				"signals":          telemetrySignalStrings(status.Signals),
				"endpointHost":     status.EndpointHost,
				"sampleRatio":      status.SampleRatio,
				"logRatio":         status.LogRatio,
				"headerNames":      status.HeaderNames,
				"headerCount":      status.HeaderCount,
				"queueDepth":       status.QueueDepth,
				"dropped":          status.Dropped,
				"exported":         status.Exported,
				"lastErrorClass":   status.LastErrorClass,
				"metricSeriesDrop": status.MetricSeriesDropped,
			}
			if status.Reason != "" {
				detail["reason"] = status.Reason
			}
			return detail
		},
	})
	if err != nil {
		return nil, fmt.Errorf("plugin manager: %w", err)
	}
	pluginManager = manager
	// Boot assembles live plugins (sidecars included). Any error below — the
	// audience derivation or the BrowserPort wire construction — must unload
	// them before returning; the product layer disarms this after a successful
	// return.
	pluginsBooted := true
	defer func() {
		if pluginsBooted {
			closeCtx, cancel := context.WithTimeout(context.Background(), serveShutdownTimeout)
			defer cancel()
			plugins.Close(closeCtx)
		}
	}()
	applyCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	err = manager.Boot(applyCtx)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("assemble plugins: %w", err)
	}
	// The sidecar manifest is the signing authority for the BrowserPort
	// envelope audience. Derive it from the one sidecar that declares both env
	// names; no match leaves the route off. Ambiguity is a boot error instead of
	// a silent runtime 401. The secret was generated before Boot and already
	// injected into that manifest's environment, so the handler must use the
	// same value: a fresh secret here would be a guaranteed 401.
	audience, browserPortConfigured, err := browserPortAudienceFromManifests(manager.Manifests())
	if err != nil {
		return nil, err
	}
	if browserPortConfigured {
		browserPortConsumer.decide(audience.PluginID)
	} else {
		// The route is unarmed; a manifest installed later must not receive the
		// secret without a restart that re-derives the audience.
		browserPortConsumer.decide("")
	}
	var browserPort *browserPortWiring
	if browserPortConfigured {
		if browserPortURLErr != nil {
			// Now that a manifest actually configures the port, the unavailable
			// loopback URL is a startup error, not background noise.
			log.Warn("browser port is configured but its wire URL is unavailable", "err", browserPortURLErr)
			return nil, browserPortURLErr
		}
		if trusted == nil {
			return nil, fmt.Errorf(
				"browser port: a sidecar declares %s and %s but trusted context is unarmed",
				browserPortEnvURL, browserPortEnvSecret)
		}
		if opts.BrowserPortAudit == nil {
			return nil, fmt.Errorf(
				"browser port: a sidecar declares %s and %s but the audit ledger is unarmed",
				browserPortEnvURL, browserPortEnvSecret)
		}
		if opts.BrowserPortJournal != nil {
			opts.BrowserPortJournal.SetAuditor(opts.BrowserPortAudit)
		}
		var sharedExecutor *browserport.Executor
		if browserPortHost != nil {
			sharedExecutor = browserPortHost.executor
		}
		browserPort, err = newBrowserPortWiringWithExecutor(trusted.Verifier, browserPortSelected, audience, browserPortSecret, opts.BrowserPortAudit, opts.BrowserPortJournal, browserPortSelectedName, log, sharedExecutor)
		if err != nil {
			return nil, fmt.Errorf("browser port wire: %w", err)
		}
		log.Info("browser port armed",
			"url", browserPortURLValue,
			"plugin", audience.PluginID,
			"tool", audience.Tool,
			"mock", opts.BrowserPortMock)
	}
	// One idle lease sweep covers both surfaces: when the runtime exists it
	// shares the wire's executor (or is the only surface when no sidecar route
	// is armed); without a runtime only a test-wired bare wire is swept.
	var sweeper browserPortLeaseSweeper
	if browserPortHost != nil {
		sweeper = browserPortHost
	} else if browserPort != nil {
		sweeper = browserPort
	}
	stopBrowserPortSweep := startBrowserPortLeaseSweep(sweeper, log)
	surface := &pluginSurface{manager: manager, toolIndex: toolIndex, runtime: plugins, callback: callback,
		projectRoot: projectRoots, browserPort: browserPort, browserPortHost: browserPortHost,
		networkBridge: networkBridgeRegistry, stopBrowserPortSweep: stopBrowserPortSweep}
	// The product layer owns the listeners and the live plugin runtime from here;
	// the deferred cleanup is for the error paths above.
	pluginsBooted = false
	callbackOwned = nil
	projectRootOwned = nil
	return surface, nil
}

// newPluginRuntime wires the plugin runtime's publication sinks to the live
// host assembly. Both are the republish form — whatever the runtime currently
// publishes becomes the surface — so a plugin that starts or stops is effective
// on the next model call, without a restart:
//
//	Tools  → the bridge's tool index + the host registry (servicehost composes
//	         the MCP, external, static and plugin tools);
//	Prompt → the host's dynamic prompt sections (servicehost composes the MCP
//	         section and the plugin sections; the tenant/static sections stay).
//
// The prompt sink is what makes a plugin's PromptSections reach the model:
// RuntimeOptions.Prompt is the runtime's seam, and this is its wiring.
func newPluginRuntime(rt *servicehost.Runtime, toolIndex *productToolIndex, hooks *harnessext.HookBus, triggers *harnessext.TriggerEngine, decisions *harnessext.DecisionBroker, subagents *harnessext.SubagentRunner, partials *harnessext.PartialHub, dataRoots harnessext.DataRootSource, audit func(ctx context.Context, pluginID, version, action, result string, detail map[string]any), log *slog.Logger) *harnessext.Runtime {
	return harnessext.NewRuntime(harnessext.RuntimeOptions{
		Hooks:     hooks,
		Triggers:  triggers,
		Decisions: decisions,
		Subagents: subagents,
		Partials:  partials,
		DataRoots: dataRoots,
		// The telemetry hub is the same process object the run path uses; a
		// plugin registering an exporter later is exactly the late-registration
		// seam the hub exists for.
		Telemetry: rt.TelemetryHub(),
		Audit:     audit,
		Tools: func(tools []agentcore.AgentTool) error {
			toolIndex.publish(tools)
			return rt.RefreshProductTools(tools)
		},
		Prompt: func(sections []harnessext.PromptSection) error {
			return rt.RefreshProductPrompt(pluginPromptSections(sections))
		},
	})
}

func telemetrySignalStrings(signals []telemetry.Signal) []string {
	out := make([]string, 0, len(signals))
	for _, signal := range signals {
		out = append(out, string(signal))
	}
	return out
}

// telemetryApprovalLinesWithLoader renders the enable question from the latest
// stored document. A loader failure is shown as unavailable instead of silently
// rendering an outdated boot snapshot.
func telemetryApprovalLinesWithLoader(boot telemetry.Config, loader func(context.Context) (telemetry.Config, error)) []string {
	if loader == nil {
		return telemetryApprovalLines(boot)
	}
	ctx, cancel := context.WithTimeout(context.Background(), telemetryConfigLoadTimeout)
	defer cancel()
	loaded, err := loader(ctx)
	if err != nil {
		return []string{"configUnavailable=the stored tenant document could not be read; check serve logs"}
	}
	return telemetryApprovalLines(loaded)
}

// telemetryApprovalLines renders the sanitized telemetry configuration for the
// keel.telemetry enable question: exporter, signals, endpoint host, sampling and
// header names/count. It never renders a header value or a secret reference.
func telemetryApprovalLines(config telemetry.Config) []string {
	summary := telemetry.SummarizeConfig(config)
	lines := []string{
		"exporter=" + summary.Adapter,
		"signals=" + strings.Join(telemetrySignalStrings(summary.Signals), ","),
		"sampleRatio=" + telemetry.FormatRatio(summary.SampleRatio),
		"logRatio=" + telemetry.FormatRatio(summary.LogRatio),
	}
	if summary.EndpointHost != "" {
		lines = append(lines, "endpointHost="+summary.EndpointHost)
	}
	if len(summary.HeaderNames) > 0 {
		lines = append(lines, "headers="+strings.Join(summary.HeaderNames, ","))
	}
	if !summary.Valid && summary.Reason != "" {
		lines = append(lines, "configProblem="+summary.Reason)
	}
	return lines
}

// pluginPromptSections projects the plugin runtime's published prompt sections
// onto the host assembly's section type. Section names carry over verbatim: the
// name is what the model sees (<name>...</name>), and the runtime has already
// dropped empty contributions.
func pluginPromptSections(sections []harnessext.PromptSection) []host.Section {
	if len(sections) == 0 {
		return nil
	}
	out := make([]host.Section, 0, len(sections))
	for _, section := range sections {
		out = append(out, host.Section{Name: section.Name, Content: section.Content})
	}
	return out
}

// storeSessions adapts the durable store to the product seams: the session gate
// (create + classify), the run-status reader and the sub-agent parent link.
type storeSessions struct {
	*store.Store
}

// modelRuntimeSeam adapts the live service runtime to the product API's model
// seams. Both sides read the CURRENT generation per call (never a boot capture):
// the registry projections the picker consumes, and the settings write path's
// validate/apply pair. It lives in cmd/keel because that is the only package
// that knows both sides: harnessapi must not depend on servicehost.
type modelRuntimeSeam struct {
	rt *servicehost.Runtime
}

// ProviderViews implements harnessapi.ModelCatalog.
func (m modelRuntimeSeam) ProviderViews() []modelcfg.ProviderView {
	if service := m.rt.Models(); service != nil {
		return service.ProviderViews()
	}
	return nil
}

// ModelViews implements harnessapi.ModelCatalog.
func (m modelRuntimeSeam) ModelViews() []modelcfg.ModelView {
	if service := m.rt.Models(); service != nil {
		return service.ModelViews()
	}
	return nil
}

// ResolutionIssues implements harnessapi.ModelCatalog.
func (m modelRuntimeSeam) ResolutionIssues() []modelcfg.Issue {
	if service := m.rt.Models(); service != nil {
		return service.ResolutionIssues()
	}
	return nil
}

// DefaultSelection implements harnessapi.ModelCatalog.
func (m modelRuntimeSeam) DefaultSelection() modelcfg.Selection {
	if service := m.rt.Models(); service != nil {
		return service.DefaultSelection()
	}
	return modelcfg.Selection{}
}

// ProbeProvider implements harnessapi.ProviderProber.
func (m modelRuntimeSeam) ProbeProvider(ctx context.Context, providerID string) (modelcfg.ProviderProbe, bool, error) {
	service := m.rt.Models()
	if service == nil {
		return modelcfg.ProviderProbe{}, false, nil
	}
	return service.ProbeProvider(ctx, providerID)
}

// DeploymentModels implements harnessapi.ModelSettingsRuntime.
func (m modelRuntimeSeam) DeploymentModels() json.RawMessage { return m.rt.DeploymentModels() }

// RejectedModelsOverride implements harnessapi.ModelSettingsRuntime.
func (m modelRuntimeSeam) RejectedModelsOverride() (int64, string, bool) {
	rejected, ok := m.rt.RejectedModelsOverride()
	if !ok {
		return 0, "", false
	}
	return rejected.Revision, rejected.Reason, true
}

// ValidateModelsDocument implements harnessapi.ModelSettingsRuntime.
func (m modelRuntimeSeam) ValidateModelsDocument(document json.RawMessage) (harnessapi.ModelCandidate, []modelcfg.Issue, error) {
	candidate, issues, err := m.rt.ValidateModelsDocument(document)
	if err != nil || len(issues) > 0 {
		return harnessapi.ModelCandidate{}, issues, err
	}
	return harnessapi.ModelCandidate{
		Selection:           candidate.Selection,
		ProvidersExecutable: candidate.ProvidersExecutable,
		ModelsSelectable:    candidate.ModelsSelectable,
		ProviderIDs:         candidate.ProviderIDs,
	}, nil, nil
}

// ApplyModels implements harnessapi.ModelSettingsRuntime.
func (m modelRuntimeSeam) ApplyModels(ctx context.Context, document json.RawMessage) error {
	_, err := m.rt.ApplyModels(ctx, document)
	return err
}

// newFileStore builds the process-wide layerfs byte store. The CAS root is
// shared with the blob uploader's directory but isolated in a layerfs/ subtree:
// layerfs GC must never delete an object the blob table still references.
// Without KEEL_CAS_DIR the root is ephemeral (Phase A); the log line makes that
// visible instead of silently losing files on restart.
func newFileStore(opts serveOptions, log *slog.Logger) (*layerfs.Store, error) {
	root := strings.TrimSpace(opts.CASDir)
	if root == "" {
		root = filepath.Join(os.TempDir(), "keel-layerfs")
		log.Warn("KEEL_CAS_DIR is not set; layerfs uses an ephemeral temp root", "root", root)
	} else {
		root = filepath.Join(root, "layerfs")
	}
	store, err := layerfs.Open(root, layerfs.Options{})
	if err != nil {
		return nil, fmt.Errorf("open layerfs: %w", err)
	}
	return store, nil
}

// newFileService builds the file plugin service over the process-wide store.
// The execution space is session-scoped (the bash bridge's workspace provider):
// it is passed as both the write-through surface and the capture snapshot
// source, so "write then bash read" and "bash write then capture" act on one
// view. The directory Surface/CaptureRoot pair remains for the local/test
// adapter and is deliberately left unset here.
func newFileService(st *store.Store, kern *kernel.Kernel, fileStore *layerfs.Store, log *slog.Logger,
	surface fileplugin.SessionSurface, snapshots fileplugin.SnapshotSource) (*fileplugin.Service, error) {
	manifest, err := fileplugin.NewStoreManifest(st)
	if err != nil {
		return nil, fmt.Errorf("file manifest: %w", err)
	}
	service, err := fileplugin.New(fileplugin.Options{
		Store:          fileStore,
		Manifest:       manifest,
		Committer:      kern,
		Leases:         kern,
		SessionSurface: surface,
		SnapshotSource: snapshots,
		Forks:          st,
		Logger:         log,
	})
	if err != nil {
		return nil, fmt.Errorf("file plugin: %w", err)
	}
	return service, nil
}

// selectFromCurrentGeneration is the input edge's selection validator: it
// validates against the model service the runtime is serving right now, so a
// settings write changes what the next input may ask for without a restart. A
// runtime without provider configuration refuses every selection, exactly like
// a boot without a models document always did.
//
// It delegates to the runtime's own gate so the execution binding (botId/
// teamBotId) travels the same path: resolving it here as well would be a second
// rule that could drift from what the attempt runs.
func selectFromCurrentGeneration(rt *servicehost.Runtime) func(json.RawMessage) error {
	return func(selection json.RawMessage) error {
		if rt == nil {
			return errors.New("selection is not supported by this server")
		}
		return rt.ValidateSelection(context.Background(), selection)
	}
}

// selectSessionFromCurrentGeneration is the session-aware input gate: it resolves
// the selection against the session's own binding (the owner Bot is the team's
// captain) exactly as the next attempt will, so a submit-time acceptance cannot
// drift from the run.
func selectSessionFromCurrentGeneration(rt *servicehost.Runtime) func(context.Context, uuid.UUID, uuid.UUID, json.RawMessage) error {
	return func(ctx context.Context, tenantID, sessionID uuid.UUID, selection json.RawMessage) error {
		if rt == nil {
			return errors.New("selection is not supported by this server")
		}
		return rt.ValidateSessionSelection(ctx, tenantID, sessionID, selection)
	}
}

// tenantSecretSeam adapts the store's encrypted tenant secrets to
// harnessapi.SecretStore. The value crosses this boundary exactly once, on the
// way in; no method here returns one to a caller.
type tenantSecretSeam struct {
	store *store.Store
	box   *store.SecretBox
}

func (s tenantSecretSeam) List(ctx context.Context, tenantID uuid.UUID) ([]harnessapi.SecretMeta, error) {
	metas, err := s.store.ListTenantSecrets(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]harnessapi.SecretMeta, 0, len(metas))
	for _, meta := range metas {
		out = append(out, harnessapi.SecretMeta{
			Name:      meta.Name,
			Preview:   meta.Preview,
			CreatedAt: meta.CreatedAt,
			UpdatedAt: meta.UpdatedAt,
		})
	}
	return out, nil
}

func (s tenantSecretSeam) Put(ctx context.Context, tenantID uuid.UUID, name string, value []byte) (time.Time, error) {
	return s.store.PutTenantSecret(ctx, tenantID, name, value, s.box)
}

func (s tenantSecretSeam) Delete(ctx context.Context, tenantID uuid.UUID, name string) (bool, error) {
	return s.store.DeleteTenantSecret(ctx, tenantID, name)
}

// tenantSecretLookup resolves `secret:NAME` model credentials from the boot
// tenant's secret store. It is nil when this deployment has no secret storage
// (or no configured tenant): a secret: reference then fails closed in the
// resolver, naming the secret. The read gets its own bounded context because
// the resolution pipeline is also called from ctx-free projections (the
// settings views) — it must never hand an unbounded store query to them. Only
// the name and the failure are ever logged.
func tenantSecretLookup(st *store.Store, box *store.SecretBox, tenantID uuid.UUID, log *slog.Logger) func(string) (string, bool) {
	if st == nil || box == nil || tenantID == uuid.Nil {
		return nil
	}
	return func(name string) (string, bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		value, found, err := st.GetTenantSecret(ctx, tenantID, name, box)
		if err != nil {
			log.Warn("model settings: read tenant secret failed", "secret", name, "err", err)
			return "", false
		}
		if !found || len(value) == 0 {
			return "", false
		}
		return string(value), true
	}
}

// RunState implements harnessext.RunStatusReader.
// CancelQueuedRun durably stops a queued/pending run for RunControl (the
// session cancel path uses CancelSubtree, which reaches this through the
// control seam).
func (s storeSessions) CancelQueuedRun(ctx context.Context, tenantID, sessionID uuid.UUID, reason string) (bool, string, error) {
	return s.Store.CancelQueuedRun(ctx, tenantID, sessionID, reason)
}

func (s storeSessions) RunState(ctx context.Context, tenantID, sessionID uuid.UUID) (harnessext.RunState, error) {
	run, err := s.Store.GetRun(ctx, tenantID, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNoRun) {
			return harnessext.RunState{}, harnessext.ErrNoRun
		}
		return harnessext.RunState{}, err
	}
	return harnessext.RunState{Status: run.Status, Attempts: run.Attempts, CursorSeq: run.CursorSeq, LastError: run.LastError}, nil
}

// adminKeyFromEnv decides whether a request carries the deployment's operator
// key. It reads KEEL_ADMIN_KEY per request (the key may be rotated without a
// restart) and compares in constant time; the value is never logged.
func adminKeyFromEnv(r *http.Request) bool {
	expected := strings.TrimSpace(os.Getenv("KEEL_ADMIN_KEY"))
	if expected == "" {
		return false
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "bearer") {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(token)), []byte(expected)) == 1
}

func runtimeID() string {
	if id := os.Getenv("KEEL_RUNTIME_ID"); id != "" {
		return id
	}
	hostname, _ := os.Hostname()
	return fmt.Sprintf("%s-%d", hostname, os.Getpid())
}

// mcpServerEntries projects the loaded MCP servers onto the tenant document's
// server map (the one vocabulary the prompt assembly reads).
func mcpServerEntries(entries []mcp.ServerEntry) map[string]host.MCPServerConfig {
	if len(entries) == 0 {
		return nil
	}
	out := make(map[string]host.MCPServerConfig, len(entries))
	for _, entry := range entries {
		server := host.MCPServerConfig{
			Command: mcp.ServerField(entry.Config, "command"),
			URL:     mcp.ServerField(entry.Config, "url"),
		}
		if server.Command == "" && server.URL == "" {
			continue
		}
		out[entry.Name] = server
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// buildInfo returns the module version and VCS revision for `keel version`.
func buildInfo() (module, revision string, modified bool) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", "", false
	}
	revision = ""
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	return info.Main.Version, revision, modified
}

// joinDetail appends one cancellation detail without losing the earlier one.
func joinDetail(existing, added string) string {
	existing = strings.TrimSpace(existing)
	added = strings.TrimSpace(added)
	switch {
	case existing == "":
		return added
	case added == "":
		return existing
	default:
		return existing + "; " + added
	}
}

// pluginNetworkBridgeEnabled reads the deployment switch. Empty means on (the
// capability ships enabled); the closed set of values is "", "on", "1",
// "true", "enabled" for on and "off", "0", "false", "disabled" for off. An
// unrecognized value fails closed (off) and is logged by the caller: an
// operator typo must not silently open a public surface.
func pluginNetworkBridgeEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "on", "1", "true", "enabled", "yes":
		return true
	case "off", "0", "false", "disabled", "no":
		return false
	default:
		return false
	}
}

// networkBridgeHandler is the dispatcher entry for `/plugin/<id>/…`. A
// deployment with the switch off answers 404 for the whole namespace (the
// capability is honestly absent rather than silently open), and an enabled
// deployment without a registry is a wiring bug worth surfacing the same way.
func (s *pluginSurface) networkBridgeHandler() http.Handler {
	if s == nil || s.networkBridge == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"E_NO_BRIDGE","error":"the plugin network bridge is not enabled in this deployment","gateway":"` + netbridge.KeyPrefix + `"}`))
		})
	}
	return s.networkBridge.RegistryHandler()
}
