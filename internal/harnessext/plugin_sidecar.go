package harnessext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/gateway"
	"github.com/jixoai/keel/internal/netbridge"
	"github.com/jixoai/keel/internal/plugincontext"
	"github.com/jixoai/keel/internal/pluginpkg"
	"github.com/jixoai/keel/internal/projectroot"
)

// Sidecar plugin loader (change keel-plugin-core, spec S1-S3: `kind: sidecar`).
//
// A sidecar plugin is an external process that speaks the gateway's stdio
// line-JSON-RPC protocol (internal/gateway): the child's stdin/stdout carry
// newline-delimited JSON-RPC 2.0 frames, and the host is the client. Nothing
// about the wire is re-invented here:
//
//	transport  gateway.SpawnStdio  (newline framing, bounded queues, backpressure,
//	                                process-group leadership, shutdown ladder)
//	handshake  gateway.Conn.Connect (initialize + protocol-revision/provider-kind/
//	                                capability validation: a sidecar that does not
//	                                speak the contract does not activate)
//	tools      gateway.ToolClient  (tools/list, tools/call — MCP-verbatim, the
//	                                protocol's tool surface)
//	env        gateway.FilterEnv   (the allowlist that keeps host credentials out)
//	teardown   gateway process-group primitives, through the transport's Close
//
// The verbs of the spec's S1 list map onto that contract as follows:
//
//	initialize  the handshake (Conn.Connect): the sidecar answers with
//	            protocolVersion, provider{type: tool_provider}, capabilities.tools
//	            and serverInfo; anything else is refused before any tool runs.
//	tools.list  tools/list (ToolClient.ListTools, paging included).
//	tools.call  tools/call (ToolClient.CallTool): request timeout, caller
//	            cancellation (propagated as notifications/cancelled) and a dead
//	            connection all surface as definite errors.
//	health      supervision-level: the loader's own health report per plugin
//	            (connection health + process liveness + the recorded failure),
//	            which the manager surfaces as the plugin's state. The reused
//	            protocol has no health method on the tool surface — a
//	            tool_provider connection rejects the agent surface's methods by
//	            construction (see internal/gateway/README.md §1.2/§1.3), and
//	            inventing one would be a second protocol.
//	close       supervision-level, and it does go on the wire: the loader sends
//	            the protocol's `close` method as a best-effort notification
//	            (a sidecar that implements it exits on its own), then runs the
//	            transport's documented shutdown ladder: stdin close → SIGTERM to
//	            the whole process group → SIGKILL to the whole process group.
//
// Isolation is honest: the host controls what the process *receives* (argv, cwd,
// environment) and what it *speaks* (the protocol), and it reaps the whole
// process group on teardown. It does not sandbox the process's own syscalls —
// an in-process plugin is not sandboxed either (spec: 诚实边界); both are
// trusted-by-installation code whose *capability requests* go through the
// permission gate (plugin_permissions.go).

// SidecarOptions configures a SidecarLoader.
type SidecarOptions struct {
	// BaseEnv is the host environment the sidecar's environment is filtered
	// from (normally os.Environ()). A nil value uses os.Environ(): unlike a
	// hand-built child environment, this one can only ever grow by names the
	// manifest declared.
	BaseEnv []string
	// Stderr receives the sidecar's stderr (diagnostics must not corrupt the
	// protocol stream). Nil discards it into the loader's logger at debug level.
	Stderr io.Writer
	// KeelVersion is reported to the sidecar in initialize and in KEEL_VERSION.
	KeelVersion string
	// ConnectTimeout bounds spawn + initialize + tools/list for one activation.
	// Zero uses 15s.
	ConnectTimeout time.Duration
	// RequestTimeout bounds one tools/call when the caller's context carries no
	// deadline of its own. Zero uses 60s.
	RequestTimeout time.Duration
	// CloseGrace bounds each step of the shutdown ladder. Zero uses the
	// transport default (2s); negative kills immediately.
	CloseGrace time.Duration
	// CloseNoticeGrace is how long the loader lets the sidecar act on the
	// best-effort `close` notification before the ladder starts. Zero uses
	// 250ms; negative skips the notification.
	CloseNoticeGrace time.Duration
	// OnDenied, when set, receives every permission denial at the sidecar
	// boundary (an undeclared tool). The plugin manager installs it (through
	// SetDenialSink) so every refusal lands in the audit trail (spec P3).
	OnDenied func(Denial)
	// TrustedContext arms the host-signed invocation envelope
	// (change plugin-trusted-context). Nil keeps sidecars legacy: no tool may
	// declare trusted_context.tools, and no `_meta` is sent.
	TrustedContext *TrustedContextOptions
	// OnInvocation, when set, receives one audit record per sidecar call and
	// refusal. The plugin manager installs it (through SetInvocationSink).
	OnInvocation func(InvocationAudit)
	// HostEnv carries host-generated values (the verification callback URL and
	// its per-process service secret) that are injected only when the manifest
	// declares the same *name* in entry.env. Values always come from the host;
	// a manifest can ask for a name but never supply a value.
	HostEnv map[string]string
	// HostEnvGroups names host-generated values that are only meaningful
	// together. A manifest that declares some, but not all, names of a group
	// fails activation: half a configuration would otherwise start with a
	// missing value and fail later, opaquely. Declaring none is accepted;
	// declaring all requires HostEnv to actually carry a non-empty value for
	// every name, so a fully declaring sidecar never spawns with zero or half
	// of the pair.
	HostEnvGroups []HostEnvGroup
	// HostEnvGroupConsumer, when set, decides whether a manifest that declares
	// a host-env group in full may receive it. A refusal fails activation
	// instead of starting a process without the values it asked for. It lets a
	// host restrict a process-lifetime credential to the one component it was
	// derived for; nil accepts every fully declaring manifest.
	HostEnvGroupConsumer func(*pluginpkg.Manifest) bool
	// SuppliedEnv carries host-resolved values injected only when the manifest
	// declares the same *name* in entry.env. Unlike HostEnv it is not tied to
	// the trusted-context audience: these are process configuration values (for
	// example the local CU adapter's endpoint and token file path), never a
	// secret Keel generated. A same-named process variable is replaced so the
	// host's resolved value wins.
	SuppliedEnv map[string]string
	// InjectCUIdentity enables stable task/action identity injection into the
	// keel.computer-use `computer_use` command for the Desk adapter. It stays
	// off for the legacy fde2e-cu reference core, whose closed command union
	// must not receive Desk's extension fields.
	InjectCUIdentity bool
	// CUController is the stop gate/in-flight registry for `computer_use`.
	// BeginCall is atomic with a Desk user_takeover/stop latch: a call either
	// starts before the stop (and is canceled with the run) or fails closed
	// here with a readable E_STOPPED result. Nil leaves CU ungated (tests and
	// deployments without Desk events).
	CUController CUCallController
	// DataRoots resolves the one data-root path/marker a sidecar may receive.
	// Nil means the project exposes no product file root. A backend without a
	// local path fails this plugin closed (typed), because a process cannot be
	// handed a scoped object.
	DataRoots SidecarDataRootProvider
	// NetworkBridge registers the plugin's loopback HTTP surface with the
	// platform (change keel-plugin-network-bridge). Nil leaves the capability
	// off: a manifest declaring provides.network_bridge then refuses to
	// activate (the platform cannot honor the declaration). A registration
	// happens BEFORE the process spawns and is released when the instance
	// stops, by allocation sequence.
	NetworkBridge NetworkBridgeRegistry
	// PublicBaseURL is the deployment's public origin (KEEL_PUBLIC_BASE_URL).
	// It is the only origin a plugin's bridge is ever exposed on; empty means
	// the deployment has no public origin and the plugin resolves loopback URLs.
	PublicBaseURL string
	Logger        *slog.Logger
	Now           func() time.Time
}

// NetworkBridgeRegistry is the seam the sidecar loader uses to publish a
// plugin's loopback HTTP surface. The production implementation is
// *netbridge.Registry; the interface keeps harnessext free of the forwarding
// package (and tests free of a real listener).
type NetworkBridgeRegistry interface {
	Allocate(pluginID string, decl *pluginpkg.NetworkBridgeDecl, publicBaseURL string) (netbridge.Surface, error)
	Release(pluginID string, seq uint64)
}

// HostEnvGroup is a set of host-generated environment names that a manifest
// must request together. The loader treats a partial declaration as an
// activation error, so a sidecar never starts with half of a credential pair.
type HostEnvGroup struct {
	// Names are the environment variable names in the group.
	Names []string
}

// SidecarDataRootProvider is the project-root seam the sidecar loader consults
// once per activation. The host decides which plugin owns which path; the
// sidecar never names a plugin id or a project path.
type SidecarDataRootProvider interface {
	Sidecar(ctx context.Context, pluginID string) (projectroot.SidecarDataRoot, error)
}

// SidecarHealth is the supervision view of one loaded sidecar.
type SidecarHealth struct {
	// PluginID is the plugin the runtime belongs to.
	PluginID string `json:"pluginId"`
	// PID is the sidecar's process id (0 when no process is managed).
	PID int `json:"pid,omitempty"`
	// State is "running" or "failed".
	State string `json:"state"`
	// Reason carries the failure reason (empty while running).
	Reason string `json:"reason,omitempty"`
	// StartedAt stamps the activation.
	StartedAt time.Time `json:"startedAt"`
}

// Sidecar process states.
const (
	sidecarRunning = "running"
	sidecarFailed  = "failed"
)

// SidecarLoader materializes `kind: sidecar` packages into runtime plugins. One
// loader supervises every sidecar it loaded and is safe for concurrent use.
type SidecarLoader struct {
	opts SidecarOptions
	log  *slog.Logger

	mu        sync.Mutex
	instances map[string]*sidecarInstance
	denials   func(Denial)
	failures  func(pluginID, version, reason string)
	// invocations receives the call/refusal audit rows (nil drops them).
	invocations func(InvocationAudit)
}

// sidecarInstance is one supervision record: the live connection, the process
// it owns and what happened to it.
type sidecarInstance struct {
	id        string
	version   string
	conn      *gateway.Conn
	transport *gateway.StdioTransport
	client    *gateway.ToolClient

	mu        sync.Mutex
	stopped   bool
	failed    bool
	reason    string
	startedAt time.Time
	pid       int
	// bridgeSeq is the network-bridge allocation this instance owns (0 when the
	// plugin declares no bridge). The release is by sequence, so a predecessor
	// winding down never deletes its successor's registration.
	bridgeSeq uint64
}

// bridgeSeq maps a surface to its allocation sequence (0 for none).
func bridgeSeq(surface *netbridge.Surface) uint64 {
	if surface == nil {
		return 0
	}
	return surface.Seq
}

// NewSidecarLoader builds the loader for `kind: sidecar` packages. It touches
// nothing until a plugin is loaded.
func NewSidecarLoader(opts SidecarOptions) *SidecarLoader {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if opts.ConnectTimeout <= 0 {
		opts.ConnectTimeout = 15 * time.Second
	}
	if opts.RequestTimeout <= 0 {
		opts.RequestTimeout = 60 * time.Second
	}
	if opts.CloseNoticeGrace == 0 {
		opts.CloseNoticeGrace = 250 * time.Millisecond
	}
	return &SidecarLoader{
		opts:        opts,
		log:         opts.Logger,
		instances:   make(map[string]*sidecarInstance),
		denials:     opts.OnDenied,
		invocations: opts.OnInvocation,
	}
}

// SetDenialSink installs the audit sink for permission denials. The plugin
// manager wires it to the plugin audit trail; the latest sink wins (a
// deployment builds one loader and one manager).
func (l *SidecarLoader) SetDenialSink(sink func(Denial)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.denials = sink
}

// SetFailureSink installs the sink that receives the death of a supervised
// sidecar (plugin id, version, reason) the moment it happens.
func (l *SidecarLoader) SetFailureSink(sink func(pluginID, version, reason string)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.failures = sink
}

// Load implements PluginLoader: it spawns the package's sidecar, negotiates the
// handshake, reads the tool catalogue and returns the runtime plugin. Any
// failure tears the process down before returning, so a refused plugin never
// leaves a process behind (spec S2: no orphans).
func (l *SidecarLoader) Load(ctx context.Context, pkg pluginpkg.Package, manifest *pluginpkg.Manifest) (*Plugin, error) {
	if manifest == nil {
		return nil, errors.New("harnessext: sidecar loader needs the plugin manifest")
	}
	if manifest.Kind != pluginpkg.KindSidecar && manifest.Kind != pluginpkg.KindWebview {
		return nil, fmt.Errorf("harnessext: sidecar loader does not load kind %s", manifest.Kind)
	}
	// A manifest that asks for half of a host-generated pair is refused before a
	// process exists. The error names the missing variable, so the failed
	// activation explains the configuration mistake instead of leaving a
	// sidecar to discover it at runtime.
	if err := l.checkHostEnvGroups(manifest); err != nil {
		return nil, err
	}
	command, args, err := l.resolveCommand(pkg, manifest)
	if err != nil {
		return nil, err
	}
	connectCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.opts.ConnectTimeout)
	defer cancel()

	// Resolve the data root before spawning: a backend that cannot serve a
	// sidecar (no local path) or a plugin that needs a missing capability is
	// refused without leaving a process behind.
	var dataRoot *projectroot.SidecarDataRoot
	if l.opts.DataRoots != nil {
		resolved, err := l.opts.DataRoots.Sidecar(connectCtx, manifest.ID)
		if err != nil {
			return nil, NewPluginError("assemble", manifest.ID, ErrPluginKind,
				"project data root: %v", err)
		}
		dataRoot = &resolved
	}
	// The network bridge is allocated BEFORE the process exists: the port and the
	// public base travel to the sidecar in its environment, so it binds the port
	// the platform forwards to. A manifest that declares the surface while the
	// deployment cannot honor it refuses to activate instead of silently serving
	// a plugin whose public links go nowhere.
	var bridge *netbridge.Surface
	if l.opts.NetworkBridge != nil {
		if decl := manifest.Provides.NetworkBridge; decl != nil && !decl.Empty() {
			allocated, err := l.opts.NetworkBridge.Allocate(manifest.ID, decl, l.opts.PublicBaseURL)
			if err != nil {
				return nil, NewPluginError("assemble", manifest.ID, ErrPluginKind,
					"network bridge: %v", err)
			}
			bridge = &allocated
		}
	} else if manifest.Provides.NetworkBridge != nil && !manifest.Provides.NetworkBridge.Empty() {
		return nil, NewPluginError("assemble", manifest.ID, ErrPluginKind,
			"the plugin declares provides.network_bridge but this deployment runs no network bridge")
	}
	// releaseBridge drops the registration on every failure path below (the
	// process, when it exists, is torn down by the transport's shutdown ladder).
	releaseBridge := func() {
		if bridge != nil {
			l.opts.NetworkBridge.Release(manifest.ID, bridge.Seq)
			bridge = nil
		}
	}

	transport, err := gateway.SpawnStdio(gateway.SpawnOptions{
		Command:    command,
		Args:       args,
		Dir:        pkg.Dir,
		Env:        l.environment(pkg, manifest, dataRoot, bridge),
		Stderr:     l.stderr(manifest.ID),
		CloseGrace: l.opts.CloseGrace,
	})
	if err != nil {
		// No process exists, so nothing else can release the allocation.
		releaseBridge()
		return nil, fmt.Errorf("harnessext: plugin %s: spawn sidecar: %w", manifest.ID, err)
	}
	// A refused plugin must not leave a process behind: every early return
	// below closes the transport, which is the documented shutdown ladder.
	conn := gateway.NewConn(gateway.ConnOptions{
		ClientInfo:      gateway.Implementation{Name: "keel-plugin-host", Version: l.version()},
		AcceptProviders: []gateway.ProviderType{gateway.ProviderTypeToolProvider},
		RequestTimeout:  l.opts.RequestTimeout,
		OnDiagnostic: func(diagnostic gateway.Diagnostic) {
			l.log.Warn("plugin sidecar diagnostic", "plugin", manifest.ID, "kind", diagnostic.Kind, "detail", diagnostic.Detail)
		},
		OnCall: func(record gateway.CallRecord) {
			l.log.Debug("plugin sidecar call", "plugin", manifest.ID, "method", record.Method,
				"target", record.Target, "status", record.Status, "duration_ms", record.Duration.Milliseconds())
		},
	})
	handshake, err := conn.Connect(connectCtx, transport)
	if err != nil {
		_ = transport.Close()
		releaseBridge()
		return nil, NewPluginError("assemble", manifest.ID, ErrPluginKind,
			"sidecar handshake failed: %v", err)
	}
	// Fail closed before tools/list: a plugin that declares a trusted-context
	// tool but whose sidecar/deployment cannot serve one never activates, so
	// there is no window in which the model could call it args-only.
	if err := l.checkTrustedActivation(manifest, handshake); err != nil {
		_ = conn.Close()
		releaseBridge()
		return nil, err
	}
	client := gateway.NewToolProvider(conn)
	definitions, err := client.ListTools(connectCtx)
	if err != nil {
		_ = conn.Close()
		releaseBridge()
		return nil, NewPluginError("assemble", manifest.ID, ErrPluginKind,
			"sidecar tools/list failed: %v", err)
	}

	instance := &sidecarInstance{
		id:        manifest.ID,
		version:   manifest.Version,
		conn:      conn,
		transport: transport,
		client:    client,
		startedAt: l.now(),
		pid:       transport.PID(),
		bridgeSeq: bridgeSeq(bridge),
	}
	l.register(instance)

	tools, refused := l.catalog(manifest, definitions)
	if len(refused) > 0 {
		l.reportDenials(manifest, refused)
	}
	plugin := &Plugin{
		ID:       manifest.ID,
		Version:  manifest.Version,
		Provides: []string{"cap:plugin.sidecar"},
		Tools:    tools,
		// The process is the plugin's side effect: it is cleaned up exactly once,
		// before the plugin's own Stop runs (plugin.go's reverse-order contract),
		// so a half-assembled plugin never keeps a process alive.
		Effects: []Effect{{
			Name: "sidecar-process",
			Stop: func(ctx context.Context) error {
				l.stop(ctx, instance, "unloaded")
				return nil
			},
		}},
		Stop: func(ctx context.Context) error {
			l.stop(ctx, instance, "stopped")
			return nil
		},
	}
	go l.watch(instance)
	l.log.Info("plugin sidecar loaded", "plugin", manifest.ID, "pid", instance.pid,
		"tools", len(tools), "refused", len(refused))
	return plugin, nil
}

// RuntimeFailure implements RuntimeHealthReporter: it reports the reason a
// previously loaded sidecar died, so the manager can show the plugin as failed
// while the persisted intent still says enabled (the same rule the runtime's
// own activation failures follow).
func (l *SidecarLoader) RuntimeFailure(pluginID string) (string, bool) {
	l.mu.Lock()
	instance := l.instances[pluginID]
	l.mu.Unlock()
	if instance == nil {
		return "", false
	}
	instance.mu.Lock()
	defer instance.mu.Unlock()
	if !instance.failed {
		return "", false
	}
	return instance.reason, true
}

// Health reports every sidecar the loader supervises (diagnostics surface).
func (l *SidecarLoader) Health() []SidecarHealth {
	l.mu.Lock()
	instances := make([]*sidecarInstance, 0, len(l.instances))
	for _, instance := range l.instances {
		instances = append(instances, instance)
	}
	l.mu.Unlock()
	out := make([]SidecarHealth, 0, len(instances))
	for _, instance := range instances {
		instance.mu.Lock()
		state, reason := sidecarRunning, ""
		if instance.failed {
			state, reason = sidecarFailed, instance.reason
		}
		health := SidecarHealth{PluginID: instance.id, PID: instance.pid, State: state, Reason: reason, StartedAt: instance.startedAt}
		instance.mu.Unlock()
		out = append(out, health)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PluginID < out[j].PluginID })
	return out
}

// Close stops every sidecar the loader still supervises. It is the loader's
// own teardown, for hosts that drop the runtime without unloading plugins.
func (l *SidecarLoader) Close() {
	l.mu.Lock()
	instances := make([]*sidecarInstance, 0, len(l.instances))
	for _, instance := range l.instances {
		instances = append(instances, instance)
	}
	l.mu.Unlock()
	for _, instance := range instances {
		l.stop(context.Background(), instance, "loader closed")
	}
}

// --- catalogue ------------------------------------------------------------

// sidecarRefusal is one tool the sidecar offered but its manifest did not
// declare.
type sidecarRefusal struct {
	name   string
	reason string
}

// catalog turns the sidecar's tool definitions into runtime tool specs. The
// manifest's provides.tools is the declared surface (spec: 工具白名单在派发处校验):
// a sidecar that lists a tool its manifest never declared gets that tool
// REFUSED — it is not published to the model, and the refusal is audited. A
// plugin cannot widen its own surface at run time.
//
// Published names are `<plugin>.<tool>` (spec S3), normalized to the wire
// grammar (spec: 发布名必须是 wire 安全的 `<a-zA-Z0-9_->{1,64}`): the sidecar
// speaks its own local names, the host namespaces them, so two plugins can both
// ship a `search` tool without a global-uniqueness accident, and `demo.sidecar`
// + `greet` is published as `demo_sidecar_greet` — a name a real model can call.
// A declared entry matches either the local name or the already-namespaced one,
// because both readings of "provides.tools" are natural in a manifest.
func (l *SidecarLoader) catalog(manifest *pluginpkg.Manifest, definitions []gateway.ToolDefinition) ([]ToolSpec, []sidecarRefusal) {
	declared := make(map[string]bool, len(manifest.Provides.Tools))
	for _, name := range manifest.Provides.Tools {
		declared[name] = true
	}
	tools := make([]ToolSpec, 0, len(definitions))
	var refused []sidecarRefusal
	seen := make(map[string]bool, len(definitions))
	for _, definition := range definitions {
		local := definition.Name
		qualified := qualifiedToolName(manifest.ID, local)
		if !declaredTool(declared, manifest.ID, local) {
			refused = append(refused, sidecarRefusal{name: local,
				reason: fmt.Sprintf("the sidecar offers tool %q but the manifest does not declare it in provides.tools (expected %q)", local, qualified)})
			continue
		}
		// A published name outside the wire grammar cannot be called by a model
		// (manifest validation already refuses such a declaration; this is the
		// runtime half of the same rule, for a package edited on disk).
		if !pluginpkg.ValidPublishedToolName(qualified) {
			refused = append(refused, sidecarRefusal{name: local,
				reason: fmt.Sprintf("the published tool name %q (from %q) must match ^[A-Za-z0-9_-]{1,%d}$",
					qualified, local, pluginpkg.MaxPublishedToolName)})
			continue
		}
		if seen[qualified] {
			refused = append(refused, sidecarRefusal{name: local,
				reason: fmt.Sprintf("the sidecar lists tool %q twice", local)})
			continue
		}
		seen[qualified] = true
		tools = append(tools, l.toolSpec(manifest, definition, qualified, manifest.RequiresTrustedContext(local)))
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	return tools, refused
}

// qualifiedToolName is the model-facing name of a sidecar's local tool: the
// host namespaces it, so two plugins can both ship a `search` tool, and the
// result is normalized to the wire grammar (`.` is not a callable function name
// on an OpenAI-compatible endpoint). A sidecar that already namespaces its own
// tools keeps its name; both spellings normalize to the same publication name.
func qualifiedToolName(pluginID, local string) string {
	if strings.HasPrefix(local, pluginID+".") {
		return pluginpkg.NormalizePublishedToolName(local)
	}
	return pluginpkg.NamespacedPublishedToolName(pluginID, local)
}

// declaredTool reports whether the manifest declares this sidecar tool, in
// either spelling: the local name, the qualified name, or the local name of an
// already-qualified listing.
func declaredTool(declared map[string]bool, pluginID, local string) bool {
	if declared[local] || declared[pluginID+"."+local] {
		return true
	}
	if bare, ok := strings.CutPrefix(local, pluginID+"."); ok && declared[bare] {
		return true
	}
	return false
}

// toolSpec wraps one sidecar tool as a runtime ToolSpec. The dispatch is bound
// to the caller's context (so a canceled turn cancels the call and the gateway
// propagates notifications/cancelled) and to the connection of *this*
// activation; a dead process surfaces as a definite error, never as a hang.
//
// trusted marks a tool declared in the manifest's trusted_context.tools. Its
// dispatch assembles the signed envelope after resolving the session principal;
// a legacy tool keeps the argument-only path but still has caller identity
// stripped and is still audited.
func (l *SidecarLoader) toolSpec(manifest *pluginpkg.Manifest, definition gateway.ToolDefinition, qualified string, trusted bool) ToolSpec {
	local := definition.Name
	schema := definition.InputSchema
	if len(schema) == 0 {
		schema = json.RawMessage(`{"type":"object","additionalProperties":true}`)
	}
	description := definition.Description
	if description == "" {
		description = definition.Title
	}
	if description == "" {
		description = fmt.Sprintf("sidecar tool %s of plugin %s", local, manifest.ID)
	}
	return ToolSpec{
		Name:        qualified,
		Description: description,
		Schema:      schema,
		Execute: func(ctx context.Context, id string, args json.RawMessage, _ agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
			// The model controls arguments, the host controls identity. `_meta`
			// (and any keel.invocation object) is a protocol injection and is
			// refused; caller identity keys are stripped so the sidecar can only
			// learn identity from the envelope.
			cleanArgs, stripped, err := plugincontext.SanitizeArguments(args)
			if err != nil {
				call, _ := l.resolveSidecarCall(ctx, manifest, local, id, trusted)
				call.audit.Stripped = stripped
				l.refuseInvocation(call, plugincontext.CodeOf(err))
				return agentcore.AgentToolResult{}, err
			}
			call, err := l.resolveSidecarCall(ctx, manifest, local, id, trusted)
			call.audit.Stripped = stripped
			if err != nil {
				l.refuseInvocation(call, plugincontext.CodeOf(err))
				return agentcore.AgentToolResult{}, err
			}
			// Desk stop gate (change keel-cu-ownerbot-team, task 4.4): a session
			// latched by user_takeover/stop refuses later act.* calls before the
			// sidecar is contacted. observe.*/meta.* remain usable (the contract
			// keeps observation available). BeginCall is atomic with the
			// supervisor's latch and records this call as in-flight so a stop
			// arriving mid-call cancels the run (and therefore this child).
			if isComputerUseTool(manifest.ID, local) && l.opts.CUController != nil {
				result, blocked, release := applyCUStopGate(ctx, l.opts.CUController, cleanArgs, call.toolCallID)
				if release != nil {
					defer release()
				}
				if blocked {
					call.audit.Result = InvocationRefused
					call.audit.Reason = "E_STOPPED"
					l.recordInvocation(call.audit)
					return result, nil
				}
			}
			// Desk adapter identity (change keel-cu-ownerbot-team, tasks 4.2b
			// and 4.3): fill the stable task id and the deterministic per-action
			// idempotency key before the command reaches the transport. The
			// sidecar still passes the object through verbatim, and a missing
			// task identity is left missing so the adapter fails closed rather
			// than Keel inventing one.
			if injected, changed, injectErr := applyCUCommandIdentity(ctx, l.opts.InjectCUIdentity, manifest.ID, local, cleanArgs, id); injectErr != nil {
				return agentcore.AgentToolResult{}, fmt.Errorf("plugin %s tool %s: CU identity: %w", manifest.ID, local, injectErr)
			} else if changed {
				cleanArgs = injected
			}
			var envelope plugincontext.Envelope
			var meta json.RawMessage
			if trusted {
				envelope, meta, err = l.signCall(ctx, manifest, local, call)
				if err != nil {
					l.refuseInvocation(call, plugincontext.CodeOf(err))
					return agentcore.AgentToolResult{}, err
				}
			}
			client, err := l.clientOf(manifest.ID)
			if err != nil {
				call.audit.Result = InvocationFailed
				call.audit.Reason = "runtime_unavailable"
				l.recordInvocation(call.audit)
				if trusted {
					return agentcore.AgentToolResult{}, plugincontext.Errorf(plugincontext.CodeUnavailable,
						plugincontext.ErrUnavailable, "the sidecar runtime is not available")
				}
				return agentcore.AgentToolResult{}, fmt.Errorf("plugin %s tool %s: %w", manifest.ID, local, err)
			}
			result, callErr := client.CallToolWithMeta(ctx, local, cleanArgs, meta)
			if callErr != nil {
				if denial, ok := sidecarDenial(callErr, manifest.ID, local, call.toolCallID); ok {
					call.audit.Result = InvocationRefused
					call.audit.Reason = denial.Code
					l.recordInvocation(call.audit)
					return agentcore.AgentToolResult{}, denial
				}
				call.audit.Result = InvocationFailed
				call.audit.Reason = "call_failed"
				l.recordInvocation(call.audit)
				if trusted {
					// The provider's raw error could echo request material; the
					// model gets the typed refusal and the correlation id is in
					// the audit row.
					return agentcore.AgentToolResult{}, plugincontext.Errorf(plugincontext.CodeUnavailable,
						plugincontext.ErrUnavailable, "the sidecar call failed")
				}
				return agentcore.AgentToolResult{}, fmt.Errorf("plugin %s tool %s: %w", manifest.ID, local, callErr)
			}
			l.recordInvocation(call.audit)
			return sidecarToolResult(redactSidecarResult(result, envelope, meta)), nil
		},
	}
}

// applyCUCommandIdentity is the single gate for CU command identity. With the
// Desk adapter it fills task/action identity; with any legacy core it strips
// the Desk-only extension fields so a model that was told about them cannot
// make the closed command union fail. Every other sidecar tool is untouched.
//
// There is no production task-identity stamp in Keel yet: the run scope carries
// tenant/session only, and the shared contract forbids deriving task_id from
// session_id/run_id/request_id. The production path is therefore a model-supplied
// command.task_id (the tool description asks for a stable task + app segment) or
// DESK_CU_TASK_ID for a single-task deployment; deskcu.WithTaskID is the seam a
// future Captain/task layer must use. Absent identity is left absent so the
// adapter fails closed rather than Keel fabricating one.
func applyCUCommandIdentity(ctx context.Context, deskAdapter bool, pluginID, local string, args json.RawMessage, callID string) (json.RawMessage, bool, error) {
	if !isComputerUseTool(pluginID, local) {
		return args, false, nil
	}
	if deskAdapter {
		return deskcu.InjectToolArguments(ctx, args, callID)
	}
	return deskcu.StripDeskExtensionFields(args)
}

// applyCUStopGate is the single pre-sidecar gate for `computer_use`. It
// resolves the read-only command family and the stable task identity, then asks
// the controller atomically whether this call may start. A blocked call returns
// the readable E_STOPPED result; otherwise the caller must call release when
// the sidecar call settles.
func applyCUStopGate(ctx context.Context, controller CUCallController, args json.RawMessage, callID string) (agentcore.AgentToolResult, bool, func()) {
	commandName := deskcu.ToolCommandName(args)
	stop, release := controller.BeginCall(ctx,
		deskcu.ResolveTaskID(ctx, args), deskcu.ReadOnlyCommand(commandName))
	if stop != nil {
		return stoppedToolResult(callID, *stop), true, release
	}
	return agentcore.AgentToolResult{}, false, release
}

// isComputerUseTool names the one sidecar tool the CU identity injection and
// the Desk stop gate apply to. Read-only probes (computer_status,
// computer_capabilities, computer_grant) are never cancelled or latched.
func isComputerUseTool(pluginID, local string) bool {
	return pluginID == "keel.computer-use" && local == "computer_use"
}

// refuseInvocation records a refused dispatch. The reason is the typed code,
// never a free-form string that could carry envelope material.
func (l *SidecarLoader) refuseInvocation(call sidecarCall, code plugincontext.ErrorCode) {
	call.audit.Result = InvocationRefused
	call.audit.Reason = string(code)
	if call.audit.Reason == "" {
		call.audit.Reason = "refused"
	}
	l.recordInvocation(call.audit)
}

// clientOf resolves the live connection for a plugin. It fails fast when the
// sidecar process is gone (the model then sees a definite, named error).
func (l *SidecarLoader) clientOf(pluginID string) (*gateway.ToolClient, error) {
	l.mu.Lock()
	instance := l.instances[pluginID]
	l.mu.Unlock()
	if instance == nil {
		return nil, errors.New("the plugin is not loaded")
	}
	instance.mu.Lock()
	failed, reason := instance.failed, instance.reason
	instance.mu.Unlock()
	if failed {
		return nil, fmt.Errorf("the plugin process is not available: %s", reason)
	}
	return instance.client, nil
}

// sidecarToolResult maps the protocol's tool result onto the runtime's.
func sidecarToolResult(result gateway.ToolResult) agentcore.AgentToolResult {
	out := agentcore.AgentToolResult{Content: make(agentcore.ContentList, 0, len(result.Content))}
	for _, block := range result.Content {
		switch block.Type {
		case "text":
			out.Content = append(out.Content, agentcore.NewTextContent(block.Text))
		case "image":
			out.Content = append(out.Content, agentcore.NewImageContent(block.Data, block.MimeType))
		default:
			raw, marshalErr := json.Marshal(block)
			if marshalErr != nil {
				continue
			}
			out.Content = append(out.Content, agentcore.NewTextContent(string(raw)))
		}
	}
	if len(result.StructuredContent) > 0 {
		var structured any
		if err := json.Unmarshal(result.StructuredContent, &structured); err == nil {
			out.StructuredContent = structured
		}
	}
	if result.IsError {
		isError := true
		out.IsError = &isError
	}
	return out
}

// --- supervision ----------------------------------------------------------

// watch records the plugin's death the moment the connection ends, unless the
// loader itself stopped it. The record is what RuntimeFailure reports and what
// the manager renders as the failed state.
func (l *SidecarLoader) watch(instance *sidecarInstance) {
	<-instance.conn.Done()
	instance.mu.Lock()
	if instance.stopped {
		instance.mu.Unlock()
		return
	}
	reason := "the plugin process exited"
	if terminal := instance.conn.Terminal(); terminal != nil {
		reason = terminal.Error()
	}
	if state := instance.transport.ExitState(); state != nil {
		reason = "the plugin process exited: " + state.String()
	}
	instance.failed = true
	instance.reason = reason
	// The process is gone, so its listener is gone: release the bridge
	// registration now instead of waiting for a teardown that may never come
	// (review P2-8). Release is idempotent (it checks the allocation sequence),
	// so a later stop() no-ops.
	seq := instance.bridgeSeq
	instance.bridgeSeq = 0
	instance.mu.Unlock()
	if seq != 0 && l.opts.NetworkBridge != nil {
		l.opts.NetworkBridge.Release(instance.id, seq)
	}
	l.log.Warn("plugin sidecar died", "plugin", instance.id, "pid", instance.pid, "reason", reason)
	l.mu.Lock()
	sink := l.failures
	l.mu.Unlock()
	if sink != nil {
		sink(instance.id, instance.version, reason)
	}
}

// stop shuts one sidecar down: the best-effort `close` notification, then the
// transport's ladder (stdin close, then SIGTERM/SIGKILL to the whole process
// group, so nothing the sidecar spawned survives it). ctx bounds the close
// notification and the grace wait: a caller with a spent teardown budget does
// not give the sidecar another fixed 2s. The transport close itself is still
// the bounded ladder (see gateway_stdio).
func (l *SidecarLoader) stop(ctx context.Context, instance *sidecarInstance, why string) {
	if ctx == nil {
		ctx = context.Background()
	}
	instance.mu.Lock()
	if instance.stopped {
		instance.mu.Unlock()
		return
	}
	instance.stopped = true
	// A connection that already ended (a crash) gets no `close` notification and
	// no grace: writing to a dead stream only produces a spurious diagnostic.
	alreadyFailed := instance.failed
	instance.mu.Unlock()
	l.unregister(instance)

	if !alreadyFailed && l.opts.CloseNoticeGrace > 0 {
		sendCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		// Best effort: a sidecar that implements the notification exits on its
		// own; one that does not never sees the ladder differently.
		_ = instance.transport.Send(sendCtx, &gateway.Notification{JSONRPC: gateway.JSONRPCVersion, Method: gateway.MethodClose})
		cancel()
		graceDeadline := time.Now().Add(l.opts.CloseNoticeGrace)
		for time.Now().Before(graceDeadline) {
			if instance.transport.ExitState() != nil {
				break
			}
			select {
			case <-ctx.Done():
				// The caller's teardown budget is spent: stop waiting for the
				// notification and let the transport close kill the process.
				graceDeadline = time.Time{}
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	_ = instance.conn.Close()
	// Drop the bridge registration only after the process is gone: a client must
	// never be forwarded to a dying listener (the 502 path covers the race
	// either way, but releasing first would turn a live surface into a 404).
	if instance.bridgeSeq != 0 && l.opts.NetworkBridge != nil {
		l.opts.NetworkBridge.Release(instance.id, instance.bridgeSeq)
	}
	l.log.Info("plugin sidecar stopped", "plugin", instance.id, "pid", instance.pid, "why", why)
}

func (l *SidecarLoader) register(instance *sidecarInstance) {
	l.mu.Lock()
	previous := l.instances[instance.id]
	l.instances[instance.id] = instance
	l.mu.Unlock()
	if previous != nil && previous != instance {
		// A re-activation while an old instance is still winding down: take the
		// old one down so two processes never serve one plugin id.
		l.stop(context.Background(), previous, "replaced")
	}
}

// unregister drops an instance, but only when the map still holds *that*
// instance: a re-activated plugin replaces its record, and stopping the old
// process must not unregister the new one.
func (l *SidecarLoader) unregister(instance *sidecarInstance) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if current := l.instances[instance.id]; current == instance {
		delete(l.instances, instance.id)
	}
}

// reportDenials sends every refused tool to the audit sink (spec P3: 越权拒绝写审计).
func (l *SidecarLoader) reportDenials(manifest *pluginpkg.Manifest, refusals []sidecarRefusal) {
	l.mu.Lock()
	sink := l.denials
	l.mu.Unlock()
	for _, refusal := range refusals {
		l.log.Warn("plugin sidecar tool refused", "plugin", manifest.ID, "tool", refusal.name, "reason", refusal.reason)
		if sink == nil {
			continue
		}
		sink(Denial{
			PluginID: manifest.ID,
			Version:  manifest.Version,
			Kind:     PermissionTool,
			Target:   refusal.name,
			Reason:   refusal.reason,
			At:       l.now(),
		})
	}
}

// --- process plumbing -----------------------------------------------------

// resolveCommand turns the manifest's entry into an argv. A command that names
// a path (`./bin/sidecar`, `bin/sidecar`) resolves inside the package and must
// exist; a bare name (`node`, `python3`) is left to PATH. The package is never
// allowed to point at a binary outside itself by accident of the working
// directory: the child's cwd is the package directory either way.
func (l *SidecarLoader) resolveCommand(pkg pluginpkg.Package, manifest *pluginpkg.Manifest) (string, []string, error) {
	if len(manifest.Entry.Command) == 0 {
		return "", nil, NewPluginError("assemble", manifest.ID, ErrPluginKind,
			"kind sidecar requires entry.command")
	}
	argv := append(append([]string(nil), manifest.Entry.Command...), manifest.Entry.Args...)
	head := argv[0]
	if strings.TrimSpace(head) == "" {
		return "", nil, NewPluginError("assemble", manifest.ID, ErrPluginKind, "entry.command[0] is empty")
	}
	if !filepath.IsAbs(head) && strings.ContainsRune(head, '/') {
		if pkg.Dir == "" {
			return "", nil, NewPluginError("assemble", manifest.ID, ErrPluginKind,
				"entry.command %q is relative to the package, which has no directory", head)
		}
		head = filepath.Clean(filepath.Join(pkg.Dir, head))
	}
	if filepath.IsAbs(head) {
		info, err := os.Stat(head)
		if err != nil {
			return "", nil, NewPluginError("assemble", manifest.ID, ErrPluginKind,
				"entry.command %q: %v", head, err)
		}
		if info.IsDir() {
			return "", nil, NewPluginError("assemble", manifest.ID, ErrPluginKind,
				"entry.command %q is a directory", head)
		}
	}
	return head, argv[1:], nil
}

// checkHostEnvGroups refuses a manifest that lists only part of a declared
// host-generated pair, or lists all of it while the host carries no value for
// one of the names. A group is all-or-nothing per manifest and per host: none
// means the sidecar does not use the capability, all means every value is
// injected. The check runs before resolveCommand/spawn, so a refused activation
// never leaves a process behind.
func (l *SidecarLoader) checkHostEnvGroups(manifest *pluginpkg.Manifest) error {
	if manifest == nil || len(l.opts.HostEnvGroups) == 0 {
		return nil
	}
	declared := make(map[string]bool, len(manifest.Entry.Env))
	for _, name := range manifest.Entry.Env {
		declared[name] = true
	}
	for _, group := range l.opts.HostEnvGroups {
		present := make([]string, 0, len(group.Names))
		missing := make([]string, 0, len(group.Names))
		seen := make(map[string]bool, len(group.Names))
		for _, name := range group.Names {
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			if declared[name] {
				present = append(present, name)
			} else {
				missing = append(missing, name)
			}
		}
		if len(present) == 0 {
			continue
		}
		if len(missing) > 0 {
			return NewPluginError("assemble", manifest.ID, ErrPluginInvalid,
				"entry.env declares %s without %s; host-generated values in this group are injected together",
				strings.Join(present, ", "), strings.Join(missing, ", "))
		}
		// Declaring every name is not enough: the host must actually carry the
		// values. Otherwise a boot where the host-generated pair is unavailable
		// would spawn the sidecar with zero or half a configuration, and the
		// failure would surface later as an opaque authentication error.
		absent := make([]string, 0, len(present))
		for _, name := range present {
			if strings.TrimSpace(l.opts.HostEnv[name]) == "" {
				absent = append(absent, name)
			}
		}
		if len(absent) > 0 {
			return NewPluginError("assemble", manifest.ID, ErrPluginInvalid,
				"entry.env declares the host-generated group %s, but the host provides no value for %s",
				strings.Join(present, ", "), strings.Join(absent, ", "))
		}
		if l.opts.HostEnvGroupConsumer != nil && !l.opts.HostEnvGroupConsumer(manifest) {
			return NewPluginError("assemble", manifest.ID, ErrPluginInvalid,
				"entry.env declares the host-generated group %s, but this process is not its consumer",
				strings.Join(present, ", "))
		}
	}
	return nil
}

// environment is the sidecar's complete environment: the host's safe defaults
// plus exactly the variable *names* the manifest declared (values always come
// from the host, never from the manifest), plus the host's own identity
// variables. A host secret the manifest did not declare cannot reach the child
// even if it lives in os.Environ().
//
// HostEnv is the one deliberate exception to "values come from os.Environ()":
// the host generates those values (the callback URL and its service secret) and
// injects them only for names the manifest declared. They are appended after
// the filtered host environment, and any same-named host variable is removed
// first, so a deployment cannot shadow the generated value.
//
// The data root is a different kind of host-generated value: it is the plugin's
// own scoped directory plus a per-process marker, so it is injected for every
// sidecar when the project exposes one (never overridable from the environment).
func (l *SidecarLoader) environment(pkg pluginpkg.Package, manifest *pluginpkg.Manifest, dataRoot *projectroot.SidecarDataRoot, bridge *netbridge.Surface) []string {
	base := l.opts.BaseEnv
	if base == nil {
		base = os.Environ()
	}
	hostEnv := l.opts.HostEnv
	if len(hostEnv) > 0 {
		// Even a non-trusted package must not inherit a same-named host
		// variable; the value is reserved for trusted manifests.
		base = withoutEnvNames(base, hostEnv)
	}
	if len(l.opts.SuppliedEnv) > 0 {
		// A host-resolved value replaces a same-named process variable, so a
		// stale deployment value cannot shadow the CU token path Keel resolved.
		base = withoutEnvNames(base, l.opts.SuppliedEnv)
	}
	if dataRoot != nil {
		base = withoutEnvNames(base, map[string]string{
			projectroot.EnvDataRoot:       "",
			projectroot.EnvDataRootMarker: "",
			projectroot.EnvDataRootToken:  "",
			projectroot.EnvDataRootURL:    "",
		})
	}
	// The network-bridge variables are host-generated authority: a deployment
	// environment must never shadow them, whether or not the manifest asks for
	// the names.
	var bridgeEnv map[string]string
	if bridge != nil {
		bridgeEnv = bridge.Environment()
		base = withoutEnvNames(base, bridgeEnv)
	}
	allowed := append([]string(nil), gateway.DefaultEnvAllowlist...)
	allowed = append(allowed, manifest.Entry.Env...)
	env := gateway.FilterEnv(base, allowed...)
	env = append(env,
		"KEEL_PLUGIN_ID="+manifest.ID,
		"KEEL_PLUGIN_VERSION="+manifest.Version,
		"KEEL_PLUGIN_DIR="+pkg.Dir,
		"KEEL_PLUGIN_PROTOCOL="+gateway.ProtocolVersion,
		"KEEL_VERSION="+l.version(),
	)
	if dataRoot != nil {
		env = append(env,
			projectroot.EnvDataRoot+"="+dataRoot.Path,
			projectroot.EnvDataRootMarker+"="+dataRoot.Marker,
			projectroot.EnvDataRootToken+"="+dataRoot.Token,
		)
		if dataRoot.URL != "" {
			env = append(env, projectroot.EnvDataRootURL+"="+dataRoot.URL)
		}
	}
	// The network bridge (change keel-plugin-network-bridge) is injected for the
	// names the manifest declared, like the callback values: a manifest can ask
	// for a name, never supply a value. The port is the one the platform forwards
	// to, so a sidecar that wants public reachability must bind it.
	if len(bridgeEnv) > 0 {
		declaredEnv := map[string]bool{}
		for _, name := range manifest.Entry.Env {
			declaredEnv[name] = true
		}
		names := make([]string, 0, len(bridgeEnv))
		for name := range bridgeEnv {
			if declaredEnv[name] {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		for _, name := range names {
			env = append(env, name+"="+bridgeEnv[name])
		}
	}
	// Host-resolved process configuration (the CU adapter endpoint/token-file
	// path) is injected for exactly the names the manifest declared. The values
	// are configuration, not generated credentials, so this path is open to a
	// legacy sidecar too.
	if len(l.opts.SuppliedEnv) > 0 {
		supplied := make([]string, 0, len(l.opts.SuppliedEnv))
		for _, name := range manifest.Entry.Env {
			if value, ok := l.opts.SuppliedEnv[name]; ok && value != "" {
				supplied = append(supplied, name+"="+value)
			}
		}
		sort.Strings(supplied)
		env = append(env, supplied...)
	}
	// The callback URL/service secret are host-generated authority. Inject them
	// only into a package that actually declares a trusted-context tool; a
	// legacy sidecar has no reason to hold the shared callback secret.
	if len(hostEnv) == 0 || !manifest.HasTrustedContext() {
		return env
	}
	declared := make(map[string]bool, len(manifest.Entry.Env))
	for _, name := range manifest.Entry.Env {
		declared[name] = true
	}
	names := make([]string, 0, len(hostEnv))
	for name := range hostEnv {
		if declared[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		// A group name belongs to the one component its values were derived for.
		// Load already refuses a non-consumer that declares the group in full;
		// this keeps a direct environment() call from injecting it.
		if !l.hostEnvGroupAllows(name, manifest) {
			continue
		}
		env = append(env, name+"="+hostEnv[name])
	}
	return env
}

// hostEnvGroupAllows reports whether hostEnv name may reach manifest. Names
// outside every declared group are always allowed (the callback URL/secret are
// per-deployment, not per-consumer); a group name requires the configured
// consumer predicate to accept the manifest.
func (l *SidecarLoader) hostEnvGroupAllows(name string, manifest *pluginpkg.Manifest) bool {
	if l.opts.HostEnvGroupConsumer == nil {
		return true
	}
	for _, group := range l.opts.HostEnvGroups {
		for _, groupName := range group.Names {
			if groupName != name {
				continue
			}
			return l.opts.HostEnvGroupConsumer(manifest)
		}
	}
	return true
}

// withoutEnvNames drops NAME=value entries for the given names from an
// environment slice.
func withoutEnvNames(env []string, names map[string]string) []string {
	if len(names) == 0 {
		return env
	}
	out := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if _, generated := names[name]; generated {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// stderr routes the sidecar's stderr. Without an explicit writer the bytes go
// to the logger at debug level instead of the host's stderr, so a chatty plugin
// cannot scribble over the product's own output.
func (l *SidecarLoader) stderr(pluginID string) io.Writer {
	if l.opts.Stderr != nil {
		return l.opts.Stderr
	}
	return &logWriter{log: l.log, pluginID: pluginID}
}

// logWriter turns a child's stderr stream into log records.
type logWriter struct {
	log      *slog.Logger
	pluginID string
	mu       sync.Mutex
	line     []byte
}

func (w *logWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.line = append(w.line, data...)
	for {
		index := -1
		for i, b := range w.line {
			if b == '\n' {
				index = i
				break
			}
		}
		if index < 0 {
			break
		}
		line := strings.TrimRight(string(w.line[:index]), "\r")
		w.line = append(w.line[:0], w.line[index+1:]...)
		if line != "" {
			w.log.Debug("plugin sidecar stderr", "plugin", w.pluginID, "line", line)
		}
	}
	if len(w.line) > 8<<10 {
		w.line = w.line[len(w.line)-(8<<10):]
	}
	return len(data), nil
}

func (l *SidecarLoader) version() string {
	if l.opts.KeelVersion == "" {
		return "0.0.0"
	}
	return l.opts.KeelVersion
}

func (l *SidecarLoader) now() time.Time { return l.opts.Now() }
