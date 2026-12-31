// Package servicehost assembles the production runtime through the service
// graph: it turns the hosting process's tenant document into the default
// loadout (internal/loadout), attaches the concrete service factories, applies
// the loadout to a servicegraph.Engine, and hands the running instances back to
// cmd/runtime.
//
// The package is the wiring layer, not a second runtime: the HTTP edge, the
// store and the contract kernel are created by the caller and injected through
// narrow seams (kernel.Committer/Reader/LeaseManager, agent.RunMirror) — no
// service ever receives a *store.Store write handle or a table handle.
//
// # Run pinning
//
// The engine generation is pinned per run: Runtime.Binding (installed on the
// worker) acquires a servicegraph lease for every claimed run, resolves the
// `pi-loop` instance of that generation and releases the pin when the attempt
// settles. The worker records the pinned loadout revision/generation with the
// run (kernel.FinishRequest.Loadout). Reload applies a new loadout; an
// in-flight run keeps its old generation, which enters RETIRING and is unloaded
// in reverse dependency order once its references drain.
//
// # Idle collection
//
// A host ticker calls Engine.CollectExpired so a RETIRING generation is
// finished even when no run is claimed or loadout applied (the engine alone
// only collects on Apply/Acquire). The collector is started by Boot and
// stopped by Close.
package servicehost

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/agent"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/externalgw"
	"github.com/jixoai/keel/internal/gateway"
	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/loadout"
	"github.com/jixoai/keel/internal/mcp"
	"github.com/jixoai/keel/internal/mcphost"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/provider"
	"github.com/jixoai/keel/internal/quota"
	"github.com/jixoai/keel/internal/servicegraph"
	"github.com/jixoai/keel/internal/skills"
	"github.com/jixoai/keel/internal/spill"
	"github.com/jixoai/keel/internal/supervisor"
	"github.com/jixoai/keel/internal/telemetry"
	"github.com/jixoai/keel/internal/toolsurface"

	"github.com/google/uuid"
)

// Default collector timing. The retire timeout bounds how long an old
// generation may keep running after a reload; the interval bounds how long an
// idle process may keep its effects alive past that deadline.
const (
	DefaultRetireTimeout   = 2 * time.Minute
	DefaultCollectInterval = 5 * time.Second
)

// Seams are the kernel and process seams the services may use. Every field is
// a narrow interface by design (see internal/kernel/seams.go): a service
// factory below receives these through the hosting process, never a *Kernel,
// *store.Store or table handle.
type Seams struct {
	Committer kernel.Committer
	Reader    kernel.Reader
	Leases    kernel.LeaseManager
	// External is the external-session mark seam the external gateway uses
	// (nil disables the external services: a document that declares providers
	// then records an activation diagnostic instead of half-wiring them).
	External kernel.ExternalSessions
	// Runs is the run-row mirror the worker reads for logs/metrics only.
	Runs agent.RunMirror
	// Limits is the kernel admission seam; Reload updates it from the new
	// tenant document (nil disables the update).
	Limits *quota.Limits
	Logger *slog.Logger
}

// MemoryOptions carries the durable byte seam of the keel.spill capability: the
// runner writes pruned tool results here and reads them back by reference. The
// hosting process supplies the tenant blob store; a nil Spill keeps the pruner
// off (the image offload still runs, because image references are already
// durable).
type MemoryOptions struct {
	Spill spill.Store
}

// PromptOptions carries the hosting process's host-assembly inputs that are not
// part of the tenant document: the paths MCP/skills resolution already loaded,
// and the "default MCP section" the prompt appends before the graph runs.
type PromptOptions struct {
	// Preamble overrides Tenant.Agent.SystemPrompt when non-empty (the runtime
	// default prompt). It is kept separate because an empty tenant
	// systemPrompt means "inherit the runtime default".
	Preamble string
	// Sections prepends extra sections to the tenant document's sections.
	Sections []host.Section
}

// MCPOptions configures the mcp service. Entries are the already-loaded
// mcp.json servers (the runtime keeps mcp.json as the connection source; the
// tenant document only names the enabled servers). A nil/empty Entries
// disables the service entirely.
type MCPOptions struct {
	Entries        []mcp.ServerEntry
	ConnectOptions mcp.ConnectOptions
	// Registry, when set, is the host's MCP Apps registry: the mcp service
	// refreshes it after the fleet connects, so app documents are fetched and
	// validated before the surface is published. Its AppReady predicate gates
	// which apps may bind to tool results. Nil means this deployment serves no
	// apps (MCP stays the text-only surface) and the prompt sections are read
	// from the live manager on every republish (the pre-P2 path).
	Registry *mcphost.Registry
	// Events, when set, wires the MCP notification surface (P4): the dispatcher
	// callbacks the connections inject, the debounced catalogue republish and
	// the per-server subscriptions/listen supervisor. Nil keeps the pre-P4
	// behaviour (notifications dropped, server requests answer -32601).
	Events *mcphost.EventsOptions
	// MRTR, when set, is the shared MRTR/legacy-request executor (P5): the mcp
	// service wires ConnectOptions.InputRequests and the capability declaration
	// from it, and the dispatcher uses it for legacy server requests.
	MRTR *mcphost.MRTR
}

// LLMOptions carries the resolved model selection inputs. The tenant document
// names provider/model/baseURL/protocol; the hosting process supplies the
// credential and the environment lookup the provider resolver expects.
type LLMOptions struct {
	APIKey string
	// LookupEnv resolves provider credentials referenced by apiKeyRef or by the
	// provider's own env conventions. Defaults to a lookup that finds nothing.
	LookupEnv func(string) (string, bool)
	// LookupSecret resolves `secret:NAME` references from the tenant secret
	// store (cmd/keel wires it to store.Store + store.SecretBox). Nil means this
	// deployment has no secret storage: a secret: reference fails closed naming
	// the secret instead of falling back to the environment.
	LookupSecret func(name string) (string, bool)
	// Images, when set, is the platform blob source outbound image resolution
	// reads from (keel-ga §3 provider-files). Nil means this deployment has no
	// image pipeline: a transcript image reference degrades to a text notice
	// naming the reason, and the run continues. cmd/keel wires it to
	// blob.ImageSource (store + streaming reader).
	Images BlobSource
	// PublicBaseURL is the origin providers can fetch images from (the url form
	// of an outbound image). Empty disables that form, and the resolver degrades
	// to file_id/base64 — because an unusable URL is worse than no URL.
	PublicBaseURL string
}

// BlobSource is the platform blob seam outbound image resolution reads through
// (provider.BlobSource, restated here so the host input does not name the
// provider package's internals).
type BlobSource = provider.BlobSource

// ExternalOptions carries the hosting-process inputs the external gateway
// needs beyond the kernel seams: secret resolution for the declared provider
// endpoints, the base environment a spawned provider may derive its minimal
// environment from, and the process supervision policy.
type ExternalOptions struct {
	// LookupEnv resolves ${NAME}/env:NAME/secret:NAME in the tenant document.
	LookupEnv func(string) (string, bool)
	// Environ is the host environment; nil means os.Environ().
	Environ []string
	// Restart bounds backend/tool-provider reconnect attempts.
	Restart gateway.RestartPolicy
	// ConnectTimeout bounds one provider connect attempt.
	ConnectTimeout time.Duration
	// HTTPClient is used for http providers (nil means http.DefaultClient).
	HTTPClient *http.Client
	// Stderr receives spawned providers' stderr (nil means os.Stderr).
	Stderr io.Writer
}

// ProductOptions is the product layer's (keel-agent) assembly hook. It is the
// only place the extension surface touches the run path, and every field is
// optional: a kernel-only deployment passes none of them.
type ProductOptions struct {
	// ExtraTools are static product tools appended to the host registry (plugin
	// tools added later go through Runtime.RefreshProductTools).
	ExtraTools []agentcore.AgentTool
	// MediaTools builds the media generation tools (image_generate /
	// video_generate) for one tenant document. It is invoked once per host
	// assembly — boot and every reload — from that generation's document, so a
	// settings write that adds or changes a media provider applies to the next
	// run. Nil means this deployment serves no media tools. An error fails host
	// assembly: a configured tool whose construction is broken must not silently
	// disappear.
	MediaTools func(tenant host.TenantConfig) ([]agentcore.AgentTool, error)
	// ValidateMedia validates the media/decision slice of a candidate models
	// document at the settings write path. Issues use provider-scoped field
	// paths and are returned alongside the model issues; a non-empty result
	// refuses the save. Nil skips the check.
	ValidateMedia func(tenant host.TenantConfig) []modelcfg.Issue
	// WrapTelemetry decorates the run telemetry context. The runner opens one
	// keel.agent.run span per attempt; the product layer turns that span into
	// the turn.started/turn.finished hooks without a worker change.
	WrapTelemetry func(base telemetry.Context) telemetry.Context
	// WrapStream decorates every provider stream (the run's model calls). It is
	// the product layer's observation point for token-level partials.
	WrapStream func(base provider.StreamFn) provider.StreamFn
	// OnMessageCommitted observes the seq and answer text of every committed
	// assistant.message. The product layer drops that message's transient partial
	// draft on it (the committed body is never replayed as a preview); a late
	// callback leaves a newer active stream's draft untouched. Nil leaves the run
	// path unobserved.
	OnMessageCommitted func(scope kernel.Scope, seq int64, text string)
	// OnStreamSettled observes the end of the run's model stream (after every
	// commit the loop could make). The product layer clears its live partial
	// preview there, which is why the stream decorator must not clear it: the
	// decorator forwards the provider's end before the loop and runner have
	// committed the buffered MessageEnd. Nil leaves the run path unobserved.
	OnStreamSettled func(scope kernel.Scope)
	// RunControl registers each executing attempt so the durable stop route can
	// cancel and wait it locally. The worker consults it per claim; nil treats
	// every target as remote (the stop answers 202 without waiting).
	RunControl agent.RunController
	// ToolBackends supplies the services the constant tool surface drives.
	// MCP is filled by the prompt factory from the resolved ctx.mcp service;
	// Agents/Creation are supplied by the product layer (the sub-agent runner
	// and plugin manager are created after Boot, so the getters are lazy).
	ToolBackends toolsurface.Backends
}

// TelemetryOptions carries the process-level telemetry hub. The hosting process
// creates one hub before Boot so a plugin can register an exporter after the
// service graph exists, and the HTTP status surface reads the same object.
type TelemetryOptions struct {
	Hub *telemetry.Hub
}

// Config is the hosting-process input for Boot.
type Config struct {
	Seams  Seams
	Tenant host.TenantConfig
	// TenantID is the tenant the process serves. The telemetry hub is bound to
	// it (one hub per tenant; multi-tenant processes must not share one).
	TenantID uuid.UUID
	// Telemetry is the process-level hub (nil creates one per graph generation;
	// production wires the long-lived hub).
	Telemetry TelemetryOptions
	// Options is the loadout snapshot header and the process-level worker
	// switch.
	Options loadout.Options
	// RuntimeID is the worker owner identity written into every claim.
	RuntimeID string
	// DeploymentModels is the deployment document the process booted with. It
	// is the fallback a stored override that cannot be served at boot falls
	// back to (Tenant.Models is the override then; the two are equal when no
	// override is in effect).
	DeploymentModels json.RawMessage
	// OverrideRevision is the stored override's revision, named when the
	// override is rejected at boot so the settings read can point at it.
	OverrideRevision int64
	// Concurrency caps the process-wide worker (0 = agent default).
	Concurrency int
	// Metrics observes worker runs (optional).
	Metrics agent.RunObserver
	// Usage records every provider request in the durable usage ledger. The
	// hosting process wires it to the store; nil keeps accounting off (a test
	// deployment without a ledger). It is not a second truth: the run summary
	// and the ledger read the same provider-reported usage.
	Usage agent.UsageRecorder
	// CheckpointPolicies resolves the attempt's effective checkpoint policy:
	// the tenant ceiling narrowed by the session's stored override. Nil keeps
	// the generation's tenant policy. The runner consults it per attempt and per
	// manual compaction, so a policy write applies without a restart.
	CheckpointPolicies agent.CheckpointPolicyResolver
	// DrainGate, when set, closes the worker's claim path during a drain and
	// reports the in-flight run count (internal/handoff's Coordinator).
	DrainGate agent.DrainGate
	// Settlements, when set, observes the end of every attempt: the placement
	// gate uses it to record the observed duration (queue ETA) and to promote
	// the group's FIFO queue. Nil leaves the crash-recovery sweep as the only
	// promotion path.
	Settlements agent.SettlementObserver
	// ToolAccess authorizes every model tool call (A4.2b1). Production wires the
	// access-backed implementation; nil leaves the runner fail-closed (every
	// tool call is refused), never open.
	ToolAccess agent.ToolAccess
	// GuardrailPolicy is the runner's per-attempt guardrail policy source. The
	// runner consults it once per attempt, so a policy rotation affects only
	// later attempts. Nil keeps the runner's environment-driven defaults. An
	// error (an invalid repeat-tool policy, fail loud) fails the attempt.
	GuardrailPolicy func() (supervisor.GuardrailPolicy, error)
	// CapturePolicy resolves the run's workspace capture policy once per
	// attempt. The hosting process supplies it when it owns the execution space
	// (the bash bridge's per-session workspace); a deployment without the seam
	// falls back to the generation's tenant document, and a checkpoint/manual
	// document without a trigger fails the attempt with a typed error instead
	// of silently swallowing capture.
	CapturePolicy func(ctx context.Context, scope kernel.Scope) (agent.RunCapture, error)

	Prompt PromptOptions
	MCP    MCPOptions
	LLM    LLMOptions
	// Memory is the keel.spill durable seam used by the compaction memory
	// hygiene. A zero value keeps the pruner off.
	Memory MemoryOptions
	// Bindings carries the execution-binding read seam (the tenant's Agent and
	// AgentTeam documents) and the root prompt-file references resolve against.
	// A zero value disables the binding surface.
	Bindings BindingsOptions
	// External carries the external gateway's hosting-process inputs. The
	// tenant document (Tenant.External) declares the providers; this is only
	// how the process resolves their secrets and supervises them.
	External ExternalOptions
	// Product is the keel-agent assembly hook (extra tools, telemetry and
	// provider-stream decorators). All fields are optional.
	Product ProductOptions
	// SessionContexts supplies the runner's per-attempt context blocks (the MCP
	// app context written by ui/update-model-context). The hosting process wires
	// it to the store; nil keeps the pre-P5 prompt byte-identical.
	SessionContexts func(ctx context.Context, scope kernel.Scope) []agentcore.Content
	// SessionFrozen, when non-nil, is consulted after each provider response and
	// before tool execution. It is the freeze seam: true retains the result and
	// settles the run without another provider/tool step.
	SessionFrozen func(ctx context.Context, scope kernel.Scope) bool
	// ForkPrefixes resolves a forked session's parent prefix for the runner. The
	// hosting process wires it to the store; nil makes every run read only its
	// own log (the pre-W8 behaviour).
	ForkPrefixes agent.ForkPrefixReader

	RetireTimeout   time.Duration
	CollectInterval time.Duration
}

// Runtime is one assembled service graph plus the handles the HTTP shell needs.
type Runtime struct {
	engine   *servicegraph.Engine
	cfg      Config
	tenant   host.TenantConfig
	opts     loadout.Options
	provider func(string) servicegraph.Factory

	mu       sync.Mutex
	snapshot *servicegraph.Snapshot
	closed   bool

	// reloadMu serializes the whole reassembly critical section: snapshotting
	// tenant/options, bumping the revision and applying the new generation.
	// Without it a background catalog refresh and a settings write could both
	// snapshot the old document/revision and the later Reload would silently
	// revert the earlier one or reuse its revision.
	reloadMu sync.Mutex
	// reloadSnapshotHook is a test seam invoked after the snapshot+revision
	// step of ApplyModels/RefreshModelCatalog while reloadMu is held. Production
	// leaves it nil.
	reloadSnapshotHook func()

	// publishMu guards the product layer's republish state: the MCP half (tools
	// and prompt sections published by the MCP registry) and the plugin half
	// (tools and prompt sections published by harnessext.Runtime) are composed on
	// every republish, and either sink may fire first (see refreshAssembly).
	// Publishing one half never drops the other: mcp_published records that the
	// MCP half was published at least once, so the assembly switches from the
	// boot-time live read to the published surface exactly once.
	publishMu      sync.Mutex
	pluginTools    []agentcore.AgentTool
	pluginSections []host.Section
	mcpTools       []agentcore.AgentTool
	mcpSections    []host.Section
	mcpPublished   bool

	// rejectedOverride is the stored model settings override this boot refused
	// to serve (its credentials no longer resolve). Nil when what is stored is
	// what is running.
	rejectedOverride *RejectedOverride

	collectCancel context.CancelFunc
	collectDone   chan struct{}
}

// RejectedOverride is a stored models override that could not be served at
// boot: the deployment fell back to its own document, and the settings read
// points the operator at this row so it can be fixed or deleted.
type RejectedOverride struct {
	Revision int64
	Reason   string
}

// withRuntimeModelCatalog stamps the active models.csv catalog digest on the
// loadout options. The llm service instance is frozen per generation, so the
// version must move when the catalog changes; resolution/probe/lookup all read
// the active catalog through modelcfg.
func withRuntimeModelCatalog(opts loadout.Options) loadout.Options {
	opts.ModelCatalogSHA256 = modelcfg.ActiveCSVCatalog().CSVSHA256()
	return opts
}

// RejectedModelsOverride reports the stored override this process refused at
// boot, if any. Zero values when what is stored is what is running.
func (r *Runtime) RejectedModelsOverride() (RejectedOverride, bool) {
	if r == nil || r.rejectedOverride == nil {
		return RejectedOverride{}, false
	}
	return *r.rejectedOverride, true
}

// Boot resolves the tenant document into the default loadout, applies it, and
// returns the live runtime. A failed activation of a run-path service is a boot
// error (the runtime cannot serve); services that are optional by document
// (MCP, compaction, telemetry) are absent by construction.
func Boot(ctx context.Context, cfg Config) (*Runtime, error) {
	cfg.Options = withRuntimeModelCatalog(cfg.Options)
	if cfg.Seams.Committer == nil || cfg.Seams.Reader == nil || cfg.Seams.Leases == nil || cfg.Seams.Runs == nil {
		return nil, fmt.Errorf("servicehost: kernel seams (committer, reader, leases, run mirror) are required")
	}
	if cfg.Seams.Logger == nil {
		cfg.Seams.Logger = slog.Default()
	}
	if cfg.RetireTimeout <= 0 {
		cfg.RetireTimeout = DefaultRetireTimeout
	}
	if cfg.CollectInterval <= 0 {
		cfg.CollectInterval = DefaultCollectInterval
	}

	engine := servicegraph.NewEngine(
		servicegraph.WithLogger(cfg.Seams.Logger),
		servicegraph.WithRetireTimeout(cfg.RetireTimeout),
	)
	// tryBoot assembles and applies one tenant document, reporting the
	// activation error when a run-path service did not come up. The provider
	// closure is created per attempt: it is what turns a tenant document into
	// the model service, so a fallback needs its own.
	tryBoot := func(tenant host.TenantConfig) (*servicegraph.Snapshot, func(string) servicegraph.Factory, error) {
		provide := newProvider(tenant, cfg, engine)
		lo, err := loadout.FromTenantConfig(tenant, cfg.Options, provide)
		if err != nil {
			return nil, nil, fmt.Errorf("servicehost: resolve loadout: %w", err)
		}
		snap, err := engine.Apply(ctx, lo)
		activationReason := ""
		if err != nil {
			if activation, ok := err.(*servicegraph.ActivationError); ok {
				// Keep the activation error visible, but only fail boot when a
				// service the run path depends on did not activate.
				cfg.Seams.Logger.Error("loadout activation incomplete", "generation", activation.Generation, "err", err)
				activationReason = err.Error()
			} else {
				return nil, nil, fmt.Errorf("servicehost: apply loadout: %w", err)
			}
		}
		if err := requireActive(snap, cfg.Options.Worker); err != nil {
			// The activation error carries the reason the factory refused (a
			// credential that no longer resolves); requireActive only names the
			// state. The operator-facing message keeps both.
			if activationReason != "" {
				return snap, provide, fmt.Errorf("%w: %s", err, activationReason)
			}
			return snap, provide, err
		}
		return snap, provide, nil
	}
	snap, provide, err := tryBoot(cfg.Tenant)
	var rejected *RejectedOverride
	if err != nil {
		// A stored override whose credentials vanished (a deleted secret, an
		// unset environment variable) must not take the deployment down on the
		// next boot: fall back to the deployment document, say so loudly, and
		// keep the rejection on the runtime so the settings read points the
		// operator at the row they need to fix or delete. A deployment document
		// that cannot be served is still fatal — that is the deployment's own
		// file.
		if len(cfg.DeploymentModels) == 0 || bytes.Equal(cfg.DeploymentModels, cfg.Tenant.Models) {
			engine.Close(context.WithoutCancel(ctx))
			return nil, err
		}
		cfg.Seams.Logger.Error("stored model settings override is not servable; serving the deployment document",
			"revision", cfg.OverrideRevision, "err", err)
		fallback := cfg.Tenant
		fallback.Models = cfg.DeploymentModels
		fallbackSnap, fallbackProvide, fallbackErr := tryBoot(fallback)
		if fallbackErr != nil {
			engine.Close(context.WithoutCancel(ctx))
			return nil, err
		}
		snap, provide = fallbackSnap, fallbackProvide
		cfg.Tenant = fallback
		rejected = &RejectedOverride{Revision: cfg.OverrideRevision, Reason: err.Error()}
	}
	rt := &Runtime{
		engine:           engine,
		cfg:              cfg,
		tenant:           cfg.Tenant,
		opts:             cfg.Options,
		provider:         provide,
		snapshot:         snap,
		rejectedOverride: rejected,
	}
	rt.startCollector(ctx)
	// The MCP half's first publication: the mcp service refreshed the registry
	// while activating, so the app catalogue and the mcp_servers/mcp_apps
	// sections are published onto the assembly before anything can serve. A
	// host without a registry keeps the live read in refreshAssembly (the P1
	// path), so this is a no-op there.
	if err := rt.publishRegistrySurface(); err != nil {
		cfg.Seams.Logger.Warn("publish the MCP surface at boot", "err", err)
	}
	// Even without a registry (the P1 path), the first assembly publication
	// retires the boot-time section read: the live manager is read here once,
	// and every later republish is driven by the published halves.
	if err := rt.refreshAssembly(); err != nil {
		cfg.Seams.Logger.Warn("publish the dynamic surface at boot", "err", err)
	}
	cfg.Seams.Logger.Info("service loadout active",
		"loadout", snap.LoadoutID,
		"revision", snap.Revision,
		"generation", snap.Generation,
		"summary", snap.Summary,
		"services", len(snap.Services),
		"retiring", len(snap.Retiring))
	return rt, nil
}

// requireActive fails boot when a service on the run path is not ACTIVE. A
// document-disabled optional service (mcp/compaction/telemetry/sandbox) is
// simply absent and is not checked.
func requireActive(snap *servicegraph.Snapshot, worker bool) error {
	required := []string{
		loadout.ServiceStore,
		loadout.ServiceLLM,
		loadout.ServicePrompt,
		loadout.ServiceTools,
		loadout.ServicePiLoop,
		loadout.ServiceSessionProjection,
	}
	if worker {
		required = append(required, loadout.ServiceWorker)
	}
	for _, name := range required {
		if snap.State(name) != servicegraph.StateActive {
			return fmt.Errorf("servicehost: service %q is %s, not ACTIVE: %s", name, snap.State(name), snap.Explain(name))
		}
	}
	return nil
}

// Snapshot returns the current graph snapshot.
func (r *Runtime) Snapshot() *servicegraph.Snapshot {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshot
}

// Assembly returns the host assembly (prompt + tool registry + MCP refresh)
// that the HTTP shell exposes to the MCP sign-in endpoint.
func (r *Runtime) Assembly() RefreshableAssembly {
	if r == nil {
		return nil
	}
	if svc, ok := r.engine.Lookup(loadout.ServiceTools); ok {
		if tools, ok := svc.(*toolsService); ok {
			return tools
		}
	}
	return nil
}

// Host exposes the prompt service for diagnostics/tests.
func (r *Runtime) Host() *host.Host {
	if r == nil {
		return nil
	}
	if svc, ok := r.engine.Lookup(loadout.ServicePrompt); ok {
		if prompt, ok := svc.(*promptService); ok {
			return prompt.host
		}
	}
	return nil
}

// RefreshSkills rediscovers the skill roots of the serving generation. The
// product layer calls it after a skill-library write, so the next run's
// system-prompt index and the `skills` tool see the change without a restart.
// A runtime without a prompt service (a kernel-only deployment) is a no-op.
func (r *Runtime) RefreshSkills() ([]skills.Warning, error) {
	assembly := r.Host()
	if assembly == nil {
		return nil, nil
	}
	return assembly.RefreshSkills()
}

// TelemetryHub returns the process-level PI telemetry hub of the current
// generation (nil when the tenant document disables the telemetry service).
// The plugin surface and GET /v1/telemetry/status read the same object, so a
// late exporter registration is visible without a restart.
func (r *Runtime) TelemetryHub() *telemetry.Hub {
	if r == nil {
		return nil
	}
	svc, ok := r.engine.Lookup(loadout.ServiceTelemetry)
	if !ok {
		return r.cfg.Telemetry.Hub
	}
	service, ok := svc.(*telemetryService)
	if !ok {
		return r.cfg.Telemetry.Hub
	}
	return service.hub
}

// Projection returns the read seam of the session-projection service (the
// kernel Reader with the tenant boundary). The HTTP edge reads events through
// it.
func (r *Runtime) Projection() kernel.Reader {
	if r == nil {
		return nil
	}
	if svc, ok := r.engine.Lookup(loadout.ServiceSessionProjection); ok {
		if projection, ok := svc.(*projectionService); ok {
			return projection.reader
		}
	}
	return nil
}

// ProviderName and Model describe the llm service in use.
func (r *Runtime) ProviderName() string { return r.llm().ProviderName() }
func (r *Runtime) Model() string        { return r.llm().Model() }

// Models returns the provider configuration of the current generation, or nil
// when the tenant declares none (no models document and no legacy model): the
// hosting process then exposes no selection vocabulary at all.
func (r *Runtime) Models() ModelService {
	if r == nil {
		return nil
	}
	if svc, ok := r.engine.Lookup(loadout.ServiceLLM); ok {
		if llm, ok := svc.(*llmService); ok {
			return llm.models
		}
	}
	return nil
}

// DeploymentModels returns the models document the process booted with. It is
// never replaced by a reload: it is the fallback a cleared override returns to,
// and the source the settings read view reports as `deployment`.
func (r *Runtime) DeploymentModels() json.RawMessage {
	if r == nil {
		return nil
	}
	return cloneModelDocument(r.cfg.Tenant.Models)
}

// ModelsCandidate is a validated candidate models document: the default
// selection the next generation would execute, how many providers/models this
// process could actually serve under it, and which providers it serves. It is
// the write path's summary — derived from the same resolution the generation
// would run, never from a second parse.
type ModelsCandidate struct {
	Selection           modelcfg.Selection
	ProvidersExecutable int
	ModelsSelectable    int
	// ProviderIDs is the id of every provider the candidate resolves to (the
	// projection GET /v1/providers serves), in resolution order. A provider id
	// missing here is not served by the candidate at all, which is how the
	// write path tells "the document stopped declaring it AND it is gone" from
	// "the built-in catalog still ships it".
	ProviderIDs []string
}

// ValidateModelsDocument resolves a candidate models document exactly as the
// next generation would: the same construction the llm service runs (overlay,
// resolver, factory) and the same attempt composition a run runs, including
// credential, wire driver and thinking level. Nothing is applied and nothing is
// stored.
//
// A document this process would refuse comes back as field-path issues (the
// settings view's vocabulary, empty when the document is acceptable). error is
// reserved for a runtime that cannot answer at all.
func (r *Runtime) ValidateModelsDocument(document json.RawMessage) (ModelsCandidate, []modelcfg.Issue, error) {
	if r == nil {
		return ModelsCandidate{}, nil, fmt.Errorf("servicehost: runtime closed")
	}
	tenant := r.tenantConfig()
	tenant.Models = cloneModelDocument(document)
	service, err := buildModelsService(tenant, r.cfg.LLM, r.cfg.Product.WrapStream)
	if err != nil {
		return ModelsCandidate{}, []modelcfg.Issue{{Field: "document", Message: err.Error()}}, nil
	}
	if issues := service.defaultSelectionIssues(); len(issues) > 0 {
		return ModelsCandidate{}, issues, nil
	}
	selection := modelcfg.Selection{}
	// A document that stores no default selection is legal for a generation
	// (defaultSelectionIssues above returns nil for it), and it is the state a
	// fresh deployment starts in. The write path only refuses a candidate that
	// drops a default the serving generation already has: this surface must not
	// let a client silently clear it, but must not require one before it exists
	// either (the add-provider flow's probe draft is provider-only).
	if strings.TrimSpace(service.DefaultSelection().ModelID) == "" {
		if serving := r.Models(); serving != nil && strings.TrimSpace(serving.DefaultSelection().ModelID) != "" {
			return ModelsCandidate{}, []modelcfg.Issue{{
				Field:   "selection.modelId",
				Message: "a default selection is required: every run that carries no selection of its own resolves it",
			}}, nil
		}
	} else {
		active, err := service.resolveActive(nil)
		if err != nil {
			return ModelsCandidate{}, selectionIssues(err), nil
		}
		selection = modelcfg.Selection{
			ProviderID:     active.ProviderID,
			ModelID:        active.ModelID,
			ReasoningLevel: active.ReasoningLevel,
		}
	}
	// The product layer owns the media/decision slice of the same document.
	// Its issues (a decision binding that fails Preflight, a media provider
	// whose tool cannot be built) refuse the save exactly like a model issue,
	// and the field paths point at the provider entry the operator edited.
	if r.cfg.Product.ValidateMedia != nil {
		if issues := r.cfg.Product.ValidateMedia(tenant); len(issues) > 0 {
			return ModelsCandidate{}, issues, nil
		}
	}
	return ModelsCandidate{
		Selection:           selection,
		ProvidersExecutable: service.ProvidersExecutable(),
		ModelsSelectable:    service.ModelsSelectable(),
		ProviderIDs:         service.providerIDs(),
	}, nil, nil
}

// providerIDs returns the ids of the providers the current resolution serves,
// in resolution order (the same order GET /v1/providers renders).
func (m *modelsService) providerIDs() []string {
	views := m.ProviderViews()
	ids := make([]string, 0, len(views))
	for _, view := range views {
		ids = append(ids, view.ProviderID)
	}
	return ids
}

// RefreshModelCatalog reassembles the serving generation so it picks up a
// newly installed runtime model catalog (models.csv refresh). The tenant
// document — including any stored models override — is preserved; the loadout
// revision advances like any other reassembly. A rejected reload leaves the
// previous generation serving and returns the error.
func (r *Runtime) RefreshModelCatalog(ctx context.Context) error {
	if r == nil {
		return fmt.Errorf("servicehost: runtime closed")
	}
	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	tenant := r.tenantConfig()
	opts := r.nextReloadOptions()
	_, err := r.reloadLocked(context.WithoutCancel(ctx), tenant, opts)
	return err
}

// ApplyModels reassembles the runtime with the tenant's models section replaced
// by document. A nil document restores the deployment document (the state a
// cleared override returns to). The loadout revision advances, so a run
// finished afterwards records which configuration served it.
//
// Runs already in flight keep the generation they were pinned to; a document
// that cannot be assembled is rejected with the previous generation still
// serving.
func (r *Runtime) ApplyModels(ctx context.Context, document json.RawMessage) (*servicegraph.Snapshot, error) {
	if r == nil {
		return nil, fmt.Errorf("servicehost: runtime closed")
	}
	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	tenant := r.tenantConfig()
	if document == nil {
		document = cloneModelDocument(r.cfg.Tenant.Models)
	}
	tenant.Models = cloneModelDocument(document)
	opts := r.nextReloadOptions()
	// The activation context must outlive the call: services register
	// shutdown watchdogs on it (the worker stops claiming when it ends), and a
	// settings write arrives on an HTTP request whose context ends as soon as
	// the response is written. Tying the new generation to that context parked
	// the worker until the next restart — the write looked successful and no
	// run was ever claimed again.
	return r.reloadLocked(context.WithoutCancel(ctx), tenant, opts)
}

// tenantConfig snapshots the tenant document the runtime currently serves.
func (r *Runtime) tenantConfig() host.TenantConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tenant
}

// TenantConfig returns a copy of the tenant document the runtime currently
// serves. It is a read-only snapshot for out-of-band callers (the external
// media job worker rebuilding a tool from the current generation).
func (r *Runtime) TenantConfig() host.TenantConfig {
	return r.tenantConfig()
}

// cloneModelDocument copies raw JSON so a caller can never mutate the runtime's
// document (or have its own mutated) through the returned slice.
func cloneModelDocument(document json.RawMessage) json.RawMessage {
	if document == nil {
		return nil
	}
	out := make(json.RawMessage, len(document))
	copy(out, document)
	return out
}

// ExternalAgents returns the AgentBackend service of the current generation
// (nil when the tenant document declares no agent backend). The HTTP edge uses
// it for the external-session endpoints.
func (r *Runtime) ExternalAgents() *externalgw.AgentService {
	if r == nil {
		return nil
	}
	if svc, ok := r.engine.Lookup(loadout.ServiceExternalAgent); ok {
		if agents, ok := svc.(*externalgw.AgentService); ok {
			return agents
		}
	}
	return nil
}

// ExternalTools returns the ToolProvider service of the current generation
// (nil when no tool provider is declared).
func (r *Runtime) ExternalTools() *externalgw.ToolService {
	if r == nil {
		return nil
	}
	if svc, ok := r.engine.Lookup(loadout.ServiceExternalTools); ok {
		if tools, ok := svc.(*externalgw.ToolService); ok {
			return tools
		}
	}
	return nil
}

func (r *Runtime) llm() *llmService {
	if r == nil {
		return &llmService{}
	}
	if svc, ok := r.engine.Lookup(loadout.ServiceLLM); ok {
		if llm, ok := svc.(*llmService); ok {
			return llm
		}
	}
	return &llmService{}
}

// MCPEntries returns the loaded MCP server entries (nil when the service is
// disabled). The HTTP shell uses them for the sign-in endpoint.
func (r *Runtime) MCPEntries() []mcp.ServerEntry {
	if r == nil {
		return nil
	}
	if svc, ok := r.engine.Lookup(loadout.ServiceMCP); ok {
		if mcpService, ok := svc.(*mcpService); ok {
			return mcpService.Entries()
		}
	}
	return nil
}

// MCPManager returns the live MCP manager (nil when the service is disabled).
// The product API's MCP app bridge proxies tools/call and resources/read
// through it, so an app call reaches exactly the connection the model uses.
func (r *Runtime) MCPManager() *mcp.Manager {
	if r == nil {
		return nil
	}
	if svc, ok := r.engine.Lookup(loadout.ServiceMCP); ok {
		if mcpService, ok := svc.(*mcpService); ok {
			return mcpService.manager
		}
	}
	return nil
}

// ReconnectMCP reconnects one MCP server and republishes its tools and prompt
// section on the live host, so a sign-in takes effect without a restart.
func (r *Runtime) ReconnectMCP(ctx context.Context, name string) error {
	if r == nil {
		return fmt.Errorf("servicehost: runtime closed")
	}
	svc, ok := r.engine.Lookup(loadout.ServiceMCP)
	if !ok {
		return fmt.Errorf("servicehost: MCP is not enabled")
	}
	mcpService, ok := svc.(*mcpService)
	if !ok {
		return fmt.Errorf("servicehost: MCP service has unexpected type %T", svc)
	}
	if err := mcpService.Reconnect(ctx, name); err != nil {
		return err
	}
	// The republish is the product form, not an MCP-only refresh: the plugin
	// tools and prompt sections the product published stay live across a
	// reconnect, exactly as the MCP surface survives a plugin change.
	if err := r.publishRegistrySurface(); err != nil {
		return fmt.Errorf("refresh host after MCP reconnect: %w", err)
	}
	return nil
}

// PublishMCPSurface republishes the MCP half of the dynamic assembly: the MCP
// tool set (empty in the v2 exposure, where the builtin `mcp` tool is the only
// model-facing entry) and the MCP prompt sections (mcp_servers and mcp_apps).
//
// The MCP surface is published whole, once per registry refresh, and composed
// with the plugin half on every republish. This is what replaces the
// assembly-time read of the MCP manager: a plugin refresh keeps the MCP sections
// and an MCP refresh keeps the plugin tools/sections, because neither half is
// read from the other's sink.
func (r *Runtime) PublishMCPSurface(tools []agentcore.AgentTool, sections []host.Section) error {
	if r == nil {
		return fmt.Errorf("servicehost: runtime closed")
	}
	r.publishMu.Lock()
	r.mcpTools = append([]agentcore.AgentTool(nil), tools...)
	r.mcpSections = append([]host.Section(nil), sections...)
	r.mcpPublished = true
	r.publishMu.Unlock()
	return r.refreshAssembly()
}

// publishRegistrySurface republishes from the registry's current surface. It is
// the boot publication and the post-reconnect publication; the registry itself
// stays the source of truth, so calling it twice is harmless.
func (r *Runtime) publishRegistrySurface() error {
	if r == nil {
		return fmt.Errorf("servicehost: runtime closed")
	}
	registry := r.cfg.MCP.Registry
	if registry == nil {
		return nil
	}
	surface, ok := registry.Surface()
	if !ok {
		return nil
	}
	_, sections := projectMCPSurface(surface.Tools, surface.Prompt)
	return r.PublishMCPSurface(surface.Tools, sections)
}

// RefreshProductTools republishes the host tool registry with the product
// layer's dynamic tool set (plugin tools). It preserves the MCP and external
// tool providers, which share the one registry, so a refresh never silently
// drops a capability, and — because the republish composes both halves of the
// dynamic surface — the plugin prompt sections published through
// RefreshProductPrompt stay live as well. The registry swap is live: an already
// running attempt resolves tools per model call, so a newly assembled plugin is
// visible without a restart (and an unloaded one disappears).
func (r *Runtime) RefreshProductTools(dynamic []agentcore.AgentTool) error {
	if r == nil {
		return fmt.Errorf("servicehost: runtime closed")
	}
	r.publishMu.Lock()
	r.pluginTools = append([]agentcore.AgentTool(nil), dynamic...)
	r.publishMu.Unlock()
	return r.refreshAssembly()
}

// RefreshProductPrompt republishes the host's dynamic prompt sections with the
// product layer's plugin-contributed set. The sections are appended to the
// assembly's configured sections (and after the MCP section) and reach the
// model on the next assembly read — the runner assembles the system prompt per
// attempt from this host, so a plugin that starts or stops is effective without
// a restart. The call composes the same republish as RefreshProductTools: the
// MCP section, the MCP/external/static/plugin tools and the tenant sections all
// survive; a refresh never publishes a partial surface.
func (r *Runtime) RefreshProductPrompt(sections []host.Section) error {
	if r == nil {
		return fmt.Errorf("servicehost: runtime closed")
	}
	r.publishMu.Lock()
	r.pluginSections = append([]host.Section(nil), sections...)
	r.publishMu.Unlock()
	return r.refreshAssembly()
}

// refreshAssembly republishes the host assembly's dynamic surface: every tool
// (MCP, external providers, static product tools, plugin tools) and every
// dynamic prompt section (mcp_servers, mcp_apps, plugin contributions). The MCP
// and plugin halves are published through separate sinks; both are composed
// here from their last published state, so a refresh on one sink never drops
// what the other published — the rule is the one the tool registry already
// follows: the published set is replaced wholesale, never merged into.
func (r *Runtime) refreshAssembly() error {
	assembly := r.Assembly()
	if assembly == nil {
		return fmt.Errorf("servicehost: host assembly is not available")
	}
	r.publishMu.Lock()
	pluginTools := append([]agentcore.AgentTool(nil), r.pluginTools...)
	pluginSections := append([]host.Section(nil), r.pluginSections...)
	mcpPublished := r.mcpPublished
	mcpTools := append([]agentcore.AgentTool(nil), r.mcpTools...)
	mcpSections := append([]host.Section(nil), r.mcpSections...)
	r.publishMu.Unlock()

	mcpTools, mcpSection, mcpExtra := r.mcpHalf(mcpPublished, mcpTools, mcpSections)

	var extra []agentcore.AgentTool
	extra = append(extra, mcpTools...)
	if svc, ok := r.engine.Lookup(loadout.ServiceExternalTools); ok {
		if toolsService, ok := svc.(*externalgw.ToolService); ok {
			extra = append(extra, toolsService.Tools()...)
		}
	}
	extra = append(extra, r.cfg.Product.ExtraTools...)
	// Media tools are generation configuration, not a static product tool: the
	// assembly built them from the current tenant document, and a republish must
	// rebuild them from the same document instead of dropping them. For image and
	// video, the builder records route metadata only (no credential resolution,
	// no network IO); TTS/STT/decision keep their pre-existing Build-time
	// credential/config preflight. Calling the builder on a republish is safe.
	if r.cfg.Product.MediaTools != nil {
		mediaTools, err := r.cfg.Product.MediaTools(r.tenantConfig())
		if err != nil {
			return fmt.Errorf("republish media tools: %w", err)
		}
		extra = append(extra, mediaTools...)
	}
	extra = append(extra, pluginTools...)
	// MCP's extra sections come first, then the product/plugin contributions.
	extraSections := append(mcpExtra, pluginSections...)
	return assembly.RefreshSections(extra, mcpSection, extraSections)
}

// mcpHalf resolves the MCP half of the dynamic surface. The registry's
// published surface is authoritative when one is wired and has published; the
// explicitly published half covers a host without a registry; the live read is
// the boot/legacy path (the manager has connected but nothing has been
// published yet). The three are mutually exclusive, so no section can appear
// twice.
func (r *Runtime) mcpHalf(published bool, publishedTools []agentcore.AgentTool, publishedSections []host.Section) ([]agentcore.AgentTool, string, []host.Section) {
	if registry := r.cfg.MCP.Registry; registry != nil {
		if surface, ok := registry.Surface(); ok {
			tools, sections := projectMCPSurface(surface.Tools, surface.Prompt)
			section, extra := splitMCPSections(sections)
			return tools, section, extra
		}
	}
	if published {
		section, extra := splitMCPSections(publishedSections)
		return publishedTools, section, extra
	}
	var sections []host.Section
	if svc, ok := r.engine.Lookup(loadout.ServiceMCP); ok {
		if mcpService, ok := svc.(*mcpService); ok {
			if content := mcpService.PromptSection(); content != "" {
				sections = append(sections, host.Section{Name: "mcp_servers", Content: content})
			}
			if content := mcpService.AppsPromptSection(); content != "" {
				sections = append(sections, host.Section{Name: "mcp_apps", Content: content})
			}
		}
	}
	section, extra := splitMCPSections(sections)
	return nil, section, extra
}

// splitMCPSections splits the MCP sections into the mcp_servers argument of
// RefreshSections and the remaining named sections (mcp_apps). RefreshSections
// renders mcp_servers itself, so passing it twice would duplicate the section.
func splitMCPSections(sections []host.Section) (string, []host.Section) {
	section := ""
	var extra []host.Section
	for _, candidate := range sections {
		if candidate.Name == "mcp_servers" && section == "" {
			section = candidate.Content
			continue
		}
		extra = append(extra, candidate)
	}
	return section, extra
}

// projectMCPSurface maps the registry's surface types onto the assembly types.
// It is called with the registry's published value, which never mutates.
func projectMCPSurface(tools []agentcore.AgentTool, sections []mcphost.Section) ([]agentcore.AgentTool, []host.Section) {
	out := make([]host.Section, 0, len(sections))
	for _, section := range sections {
		out = append(out, host.Section{Name: section.Name, Content: section.Content})
	}
	return tools, out
}

// StopWorker stops claiming new runs (SIGTERM drain) without unloading the
// graph; in-flight attempts continue and Close is still required.
func (r *Runtime) StopWorker() {
	if r == nil {
		return
	}
	if svc, ok := r.engine.Lookup(loadout.ServiceWorker); ok {
		if worker, ok := svc.(*workerService); ok {
			worker.Drain()
		}
	}
}

// Reload resolves and applies a new tenant document (the next-run picture): a
// new snapshot revision/generation becomes current, while runs already pinned
// to the previous generation keep their instances. On a rejected loadout the
// current generation stays untouched.
//
// The factories are rebuilt from the incoming document, so a document-derived
// service (the model configuration) is assembled from the configuration being
// applied. A document that leaves a required run-path service failed is
// reported as a reload error instead of being adopted silently.
func (r *Runtime) Reload(ctx context.Context, tenant host.TenantConfig, opts loadout.Options) (*servicegraph.Snapshot, error) {
	if r == nil {
		return nil, fmt.Errorf("servicehost: runtime closed")
	}
	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	return r.reloadLocked(ctx, tenant, opts)
}

// nextReloadOptions snapshots the runtime's serving options and advances the
// revision past what is currently serving. It must be called with reloadMu
// held. The hook (tests) runs after the snapshot while the lock is still held
// so a concurrent caller cannot interleave between snapshot and apply.
func (r *Runtime) nextReloadOptions() loadout.Options {
	r.mu.Lock()
	opts := r.opts
	// Advance past the revision that is serving, not merely past the boot
	// options: the loadout may default an unset revision (0 -> 1), and a run
	// finished afterwards must still record a distinct configuration.
	if r.snapshot != nil && r.snapshot.Revision >= opts.Revision {
		opts.Revision = r.snapshot.Revision
	}
	r.mu.Unlock()
	opts.Revision++
	if r.reloadSnapshotHook != nil {
		r.reloadSnapshotHook()
	}
	return opts
}

// reloadLocked is Reload without taking reloadMu; callers must hold it.
func (r *Runtime) reloadLocked(ctx context.Context, tenant host.TenantConfig, opts loadout.Options) (*servicegraph.Snapshot, error) {
	opts = withRuntimeModelCatalog(opts)
	provide := newProvider(tenant, r.cfg, r.engine)
	lo, err := loadout.FromTenantConfig(tenant, opts, provide)
	if err != nil {
		return nil, fmt.Errorf("servicehost: reload resolve: %w", err)
	}
	snap, err := r.engine.Apply(ctx, lo)
	if err != nil {
		if _, ok := err.(*servicegraph.ActivationError); !ok {
			return nil, fmt.Errorf("servicehost: reload apply: %w", err)
		}
		r.cfg.Seams.Logger.Error("reload activation incomplete", "err", err)
	}
	if err := requireActive(snap, opts.Worker); err != nil {
		// The engine already adopted the new graph (its instances are live but
		// failed to activate), and the services it replaced are gone: restore the
		// document that was serving before the rejection is reported, so a
		// rejected reload never takes the run path down with it.
		r.restore(ctx)
		return nil, fmt.Errorf("servicehost: reload rejected: %w", err)
	}
	r.mu.Lock()
	r.tenant, r.opts, r.snapshot, r.provider = tenant, opts, snap, provide
	r.mu.Unlock()
	if r.cfg.Seams.Limits != nil {
		r.cfg.Seams.Limits.Update(tenant.Quota)
	}
	// A reload assembles a fresh host, and the plugin runtime has no reason to
	// publish again: the product's dynamic surface (plugin tools and prompt
	// sections) is republished onto the new generation here, so a model settings
	// write never silently drops what the plugin layer published. A failure is
	// reported, not fatal — the reload itself already succeeded.
	if err := r.refreshAssembly(); err != nil {
		r.cfg.Seams.Logger.Warn("republish product surface after reload", "err", err)
	}
	r.cfg.Seams.Logger.Info("service loadout reloaded",
		"loadout", snap.LoadoutID, "revision", snap.Revision, "generation", snap.Generation,
		"summary", snap.Summary, "retiring", len(snap.Retiring))
	return snap, nil
}

// restore re-applies the document the runtime was serving (the last accepted
// tenant document) after a rejected reload the engine had already adopted. It
// re-derives fresh instances from the accepted document — the replaced ones
// were unloaded by the failed apply — so the run path keeps serving. An error
// here is logged, not returned: the caller is already reporting the rejection.
func (r *Runtime) restore(ctx context.Context) {
	tenant := r.tenantConfig()
	r.mu.Lock()
	opts := r.opts
	r.mu.Unlock()
	opts = withRuntimeModelCatalog(opts)
	provide := newProvider(tenant, r.cfg, r.engine)
	lo, err := loadout.FromTenantConfig(tenant, opts, provide)
	if err != nil {
		r.cfg.Seams.Logger.Error("reload rollback could not resolve the previous loadout", "err", err)
		return
	}
	snap, err := r.engine.Apply(ctx, lo)
	if err != nil {
		r.cfg.Seams.Logger.Error("reload rollback incomplete", "err", err)
	}
	if snap != nil {
		r.mu.Lock()
		r.snapshot = snap
		r.mu.Unlock()
	}
	// The rollback generation is a fresh host too: republish the product surface
	// onto it so a rejected reload does not leave the plugin tools and prompt
	// sections behind on the replaced generation.
	if err := r.refreshAssembly(); err != nil {
		r.cfg.Seams.Logger.Warn("republish product surface after rollback", "err", err)
	}
	r.cfg.Seams.Logger.Warn("rejected reload rolled back to the serving configuration",
		"loadout", lo.ID, "revision", lo.Revision)
}

// Binding returns the per-run service pin installed on the worker (also
// exposed for tests that exercise reassembly).
func (r *Runtime) Binding() agent.RunBinding {
	return &graphBinding{engine: r.engine}
}

func (r *Runtime) startCollector(ctx context.Context) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	r.collectCancel = cancel
	r.collectDone = make(chan struct{})
	interval := r.cfg.CollectInterval
	go func() {
		defer close(r.collectDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// CollectExpired only force-unloads generations past their
				// drain deadline and invalidates the leases still holding
				// them; an idle process therefore still finishes RETIRING.
				if n, err := r.engine.CollectExpired(ctx); err != nil {
					r.cfg.Seams.Logger.Warn("collect expired loadout generations", "error", err)
				} else if n > 0 {
					r.cfg.Seams.Logger.Info("expired loadout generation collected", "instances", n)
				}
			}
		}
	}()
}

// Close stops the collector and unloads every service in reverse dependency
// order (worker first, store last). It is idempotent.
func (r *Runtime) Close(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	r.mu.Unlock()
	if r.collectCancel != nil {
		r.collectCancel()
		if r.collectDone != nil {
			// The collector is a ticker loop on a context that ignores the
			// serve cancellation (WithoutCancel); Close is its only stop. It
			// normally exits on the next select, but the teardown must not
			// block forever here: the caller's deadline is the upper bound.
			select {
			case <-r.collectDone:
			case <-ctx.Done():
				if r.cfg.Seams.Logger != nil {
					r.cfg.Seams.Logger.Warn("service loadout collector did not stop within the shutdown budget",
						"err", ctx.Err())
				}
			}
		}
	}
	// Honor the caller's deadline in the unload: context.WithoutCancel here
	// dropped the teardown budget, which let a slow plugin unload outlive the
	// exit supervisor's grace and skip the store close behind it.
	return r.engine.Close(ctx)
}

// graphBinding implements agent.RunBinding over one engine generation.
type graphBinding struct {
	engine *servicegraph.Engine
}

func (b *graphBinding) Acquire(ctx context.Context) (agent.BoundRun, error) {
	lease, err := b.engine.Acquire()
	if err != nil {
		return nil, err
	}
	instance, ok := lease.Lookup(loadout.ServicePiLoop)
	if !ok {
		lease.Release(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("servicehost: generation %d has no %s instance", lease.Generation(), loadout.ServicePiLoop)
	}
	loop, ok := instance.(*loopService)
	if !ok {
		lease.Release(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("servicehost: %s instance has unexpected type %T", loadout.ServicePiLoop, instance)
	}
	return &boundRun{
		lease:  lease,
		runner: loop.Runner(),
		loadout: agent.LoadoutRef{
			ID:         lease.LoadoutID(),
			Revision:   lease.Revision(),
			Generation: lease.Generation(),
			ConfigHash: agent.ConfigHashForLoadout(lease.LoadoutID(), lease.Revision()),
		},
	}, nil
}

type boundRun struct {
	lease   *servicegraph.Lease
	runner  *agent.Runner
	loadout agent.LoadoutRef
}

func (b *boundRun) Runner() *agent.Runner             { return b.runner }
func (b *boundRun) Loadout() agent.LoadoutRef         { return b.loadout }
func (b *boundRun) Release(ctx context.Context) error { return b.lease.Release(ctx) }

var _ agent.RunBinding = (*graphBinding)(nil)
var _ agent.BoundRun = (*boundRun)(nil)

// RefreshableAssembly is the host view the HTTP shell uses; it is agent.Assembly
// plus the republish seam for the dynamic surface of the assembly: the tools
// and the prompt sections that MCP servers and plugins contribute.
type RefreshableAssembly interface {
	agent.Assembly
	// agent.PreambleRenderer is the seam the execution binding renders through:
	// the host is the only place that can re-render its dynamic sections around
	// a different preamble, so the runner must never assemble a prompt itself.
	agent.PreambleRenderer
	RefreshSections(extra []agentcore.AgentTool, mcpSection string, pluginSections []host.Section) error
}

var _ RefreshableAssembly = (*toolsService)(nil)
