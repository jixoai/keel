package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/browserport"
	browserportstoreadapter "github.com/jixoai/keel/internal/browserport/storeadapter"
	"github.com/jixoai/keel/internal/plugincontext"
	"github.com/jixoai/keel/internal/pluginpkg"
	"github.com/jixoai/keel/internal/store"
)

// BrowserPort v1 edge wiring (change keel-browser-port, task 1.3).
//
// The wire handler authenticates with two independent factors: a per-process
// bearer secret and the host-signed `keel.invocation` envelope. Neither is a
// keel session, bot key, CSRF token or command argument. The route is mounted
// beside the board bridge and bypasses machinePrincipal for exactly one POST
// path; every other /v1 route keeps the normal session/bot-key edge.

// browserPortPath is the only route the BrowserPort sidecar may call.
const browserPortPath = browserport.WirePath

// The two names task 1.6 injects into the one BrowserPort sidecar. The same
// names gate which manifest supplies the wire audience at boot.
const (
	browserPortEnvURL    = "KEEL_BROWSER_PORT_URL"
	browserPortEnvSecret = "KEEL_BROWSER_PORT_SECRET"
)

// browserPortRoute reports whether (method, path) is the explicit edge-bypass
// route. POST is the command wire; GET is the caller journal read route on the
// same loopback secret + envelope surface. Every other method/path stays on the
// normal auth path.
func browserPortRoute(method, path string) bool {
	return (method == http.MethodPost && path == browserPortPath) ||
		(method == http.MethodGet && browserport.IsJournalPath(path))
}

// browserJournalHandler exposes the caller journal read route
// (GET /v1/browser-port/v1/journal/{journalId}) on the same edge-bypass
// surface as the command wire. It delegates all authentication, binding and
// audit to the wire handler.
func browserJournalHandler(wire *browserport.Wire) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wire.ServeJournalHTTP(w, r)
	})
}

// browserPortWiring is the process-lifetime BrowserPort surface. secret is the
// per-process value generated at boot; it is handed to the handler and, by
// task 1.6, to the one sidecar whose manifest declares the two env names. It is
// never persisted or logged.
type browserPortWiring struct {
	handler http.Handler
	wire    *browserport.Wire
	secret  string
}

// browserPortEnvConsumer fixes the one sidecar that may receive the BrowserPort
// URL/secret once the boot has derived the audience. Before the decision (while
// Boot activates sidecars) every declaring sidecar manifest is allowed; a
// successful boot then has at most one such manifest because two declaring
// sidecars abort startup. Afterwards only the audience plugin is allowed (none
// when the route is unarmed), so a plugin installed later cannot acquire the
// secret without a restart that re-derives the route.
//
// Only kind sidecar manifests are ever consumers. A webview package with an
// optional sidecar backend loads through the same loader, but it is not the
// audience: refusing it here fails its activation instead of letting a second
// process hold the live wire secret.
type browserPortEnvConsumer struct {
	mu       sync.Mutex
	decided  bool
	pluginID string
}

// Allows implements harnessext's host-env group consumer predicate.
func (c *browserPortEnvConsumer) Allows(manifest *pluginpkg.Manifest) bool {
	if manifest == nil || manifest.Kind != pluginpkg.KindSidecar {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.decided {
		return true
	}
	return manifest.ID == c.pluginID
}

// decide freezes the consumer to pluginID ("" denies every later declaration).
func (c *browserPortEnvConsumer) decide(pluginID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.decided = true
	c.pluginID = pluginID
}

// browserPortURL turns the bound API listener address into the loopback wire
// URL handed to the sidecar. The wire refuses non-loopback Host headers and
// peers, so a listener that is not reachable over loopback cannot serve the
// port; that is a boot error when the port is configured rather than an
// environment value that always fails.
func browserPortURL(listenAddr string) (string, error) {
	addr := strings.TrimSpace(listenAddr)
	if addr == "" {
		return "", errors.New("browser port: the API listener address is not available")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("browser port: listener address %q: %w", addr, err)
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	switch {
	case strings.TrimSpace(host) == "" || (ip != nil && ip.IsUnspecified()):
		// A wildcard bind still accepts loopback; hand the sidecar the
		// loopback spelling the wire requires.
		host = "127.0.0.1"
	case ip != nil && ip.IsLoopback():
		// Keep the bound loopback address (127.0.0.1 or ::1).
	case ip == nil && strings.EqualFold(host, "localhost"):
		host = "127.0.0.1"
	default:
		return "", fmt.Errorf("browser port: the API listener %s is not reachable over loopback", addr)
	}
	return "http://" + net.JoinHostPort(host, port) + browserPortPath, nil
}

// newBrowserPortWiring builds the v1 handler over port for the one trusted
// sidecar audience derived from its manifest. A nil verifier, port or audit
// writer fails here instead of degrading to an anonymous, un-auditable or
// foreign-audience surface.
func newBrowserPortWiring(verifier *plugincontext.Verifier, port browserport.Port, audience plugincontext.Audience, audit *browserport.Auditor, journal *browserport.Journal, adapter string) (*browserPortWiring, error) {
	secret, err := plugincontext.NewServiceSecret()
	if err != nil {
		return nil, err
	}
	return newBrowserPortWiringWithSecret(verifier, port, audience, secret, audit, journal, adapter, nil)
}

// newBrowserPortWiringWithSecret builds the handler over a secret the caller
// already injected into the declaring sidecar's environment. The handler and
// the environment must carry the same value; generating another one here would
// leave the sidecar with a stale secret and turn every call into a 401.
func newBrowserPortWiringWithSecret(verifier *plugincontext.Verifier, port browserport.Port, audience plugincontext.Audience, secret string, audit *browserport.Auditor, journal *browserport.Journal, adapter string, logger *slog.Logger) (*browserPortWiring, error) {
	return newBrowserPortWiringWithExecutor(verifier, port, audience, secret, audit, journal, adapter, logger, nil)
}

// newBrowserPortWiringWithExecutor builds the wire handler over an optional
// shared executor. Production passes the host runtime's executor so the wire
// and model paths share one adapter, audit writer, journal and lease drain.
func newBrowserPortWiringWithExecutor(verifier *plugincontext.Verifier, port browserport.Port, audience plugincontext.Audience, secret string, audit *browserport.Auditor, journal *browserport.Journal, adapter string, logger *slog.Logger, executor *browserport.Executor) (*browserPortWiring, error) {
	if verifier == nil {
		return nil, errors.New("browser port: an envelope verifier is required")
	}
	if err := audience.Validate(); err != nil {
		return nil, fmt.Errorf("browser port: audience: %w", err)
	}
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("browser port: a service secret is required")
	}
	if audit == nil {
		return nil, errors.New("browser port: an audit writer is required")
	}
	// A stateful adapter owns leases and must expose their expiry/lost
	// transitions; only the stateless fail-closed adapter may omit them. This
	// closes the "optional drainer => expiry never audited" gap at assembly.
	if _, stateless := port.(browserPortUnavailable); !stateless {
		if _, ok := port.(browserport.LeaseEventDrainer); !ok {
			return nil, fmt.Errorf("browser port: adapter %q must expose lease expiry/lost events for audit", adapter)
		}
	}
	wire, err := browserport.NewWire(browserport.WireOptions{
		Executor: executor,
		Port:     port,
		Secret:   []byte(secret),
		Verifier: verifier,
		Audience: audience,
		Audit:    audit,
		Journal:  journal,
		Adapter:  adapter,
		Logger:   logger,
	})
	if err != nil {
		return nil, err
	}
	return &browserPortWiring{handler: wire, wire: wire, secret: secret}, nil
}

// browserPortAdapter selects the v1 adapter. Production binds the fail-closed
// port: no command can produce a fake success until a real adapter replaces it
// at assembly time. The in-process mock is an explicit development/test opt-in
// (KEEL_BROWSER_PORT_MOCK), never the production default.
func browserPortAdapter(mock bool) browserport.Port {
	if mock {
		return browserport.NewMock(browserport.DefaultMockConfig())
	}
	return browserPortUnavailable{}
}

// browserPortAdapterName is the audit metadata name of the selected adapter.
func browserPortAdapterName(mock bool) string {
	if mock {
		return "mock"
	}
	return "unavailable"
}

// newBrowserPortAuditor builds the auth_events-backed audit writer. The wire
// requires it: a serving graph without an audit ledger must not arm the route.
func newBrowserPortAuditor(core *store.Store) (*browserport.Auditor, error) {
	if core == nil {
		return nil, errors.New("browser port: an audit store is required")
	}
	adapter := browserportstoreadapter.NewAuditor(core)
	if adapter == nil {
		return nil, errors.New("browser port: an audit store is required")
	}
	return browserport.NewAuditor(adapter)
}

// newBrowserPortJournal builds the durable unknown_outcome journal over the
// same core store. The wire refuses an unknown outcome it cannot journal.
func newBrowserPortJournal(core *store.Store) (*browserport.Journal, error) {
	if core == nil {
		return nil, errors.New("browser port: a journal store is required")
	}
	return browserport.NewJournal(browserportstoreadapter.New(core), 0)
}

// browserPortRuntime is the host BrowserPort runtime (change
// keel-model-browser-tool, S1.2). It is built from the core store's auditor,
// journal and selected adapter and is independent of the sidecar wire
// audience/secret: the wire route stays unarmed when no sidecar declares it,
// while the model path (S2) can still execute through this runtime. It owns the
// shared executor, the host-side human-renewal lifecycle and the lease audit
// drain.
type browserPortRuntime struct {
	// executor owns the selected adapter, auditor, journal and lease drain; the
	// runtime keeps no duplicate references to them.
	executor *browserport.Executor
	// resolver is the default BrowserBindingResolver unless a product override
	// was injected.
	resolver browserport.BrowserBindingResolver
}

// browserPortRuntimeOptions wires one host runtime. Port and Audit are
// mandatory; Journal may be nil only for test wiring, in which case an
// unknown_outcome is refused fail-closed by the executor.
type browserPortRuntimeOptions struct {
	Port     browserport.Port
	Audit    *browserport.Auditor
	Journal  *browserport.Journal
	Adapter  string
	Logger   *slog.Logger
	Resolver browserport.BrowserBindingResolver
	// Now and HumanRenewalInterval are test seams; nil/<=0 select the
	// production clock and the 30 s renewal ticker.
	Now                  func() time.Time
	HumanRenewalInterval time.Duration
}

// newBrowserPortRuntime validates the wiring and returns the host runtime. A
// stateful adapter must expose lease expiry/lost events so natural expiry is
// audited; the stateless fail-closed adapter is the only exception.
func newBrowserPortRuntime(opts browserPortRuntimeOptions) (*browserPortRuntime, error) {
	if opts.Port == nil {
		return nil, errors.New("browser port runtime: an adapter is required")
	}
	if opts.Audit == nil {
		return nil, errors.New("browser port runtime: an audit writer is required")
	}
	if _, stateless := opts.Port.(browserPortUnavailable); !stateless {
		if _, ok := opts.Port.(browserport.LeaseEventDrainer); !ok {
			return nil, fmt.Errorf("browser port runtime: adapter %q must expose lease expiry/lost events for audit", opts.Adapter)
		}
	}
	executor, err := browserport.NewExecutor(browserport.ExecutorOptions{
		Port:                 opts.Port,
		Audit:                opts.Audit,
		Journal:              opts.Journal,
		Adapter:              opts.Adapter,
		Logger:               opts.Logger,
		Now:                  opts.Now,
		HumanRenewalInterval: opts.HumanRenewalInterval,
	})
	if err != nil {
		return nil, err
	}
	resolver := opts.Resolver
	if resolver == nil {
		resolver = browserport.DefaultBrowserBindingResolver{}
	}
	return &browserPortRuntime{
		executor: executor,
		resolver: resolver,
	}, nil
}

// ExecuteModel runs one model-path command through the shared host executor.
// The caller supplies the host-derived requestId; authentication and identity
// derivation stay outside the runtime.
func (r *browserPortRuntime) ExecuteModel(ctx context.Context, request browserport.Request, requestID string) browserport.Execution {
	if r == nil || r.executor == nil {
		return browserport.Execution{Err: &browserport.Error{
			Code:      browserport.CodeAdapterUnavailable,
			Message:   "the browser port runtime is not wired",
			Retryable: false,
		}}
	}
	return r.executor.ExecuteModel(ctx, request, requestID)
}

// SweepLeaseAudits flushes adapter-observed expiry/lost transitions for the
// model path as well as the wire path.
func (r *browserPortRuntime) SweepLeaseAudits(ctx context.Context) error {
	if r == nil || r.executor == nil {
		return nil
	}
	return r.executor.SweepLeaseAudits(ctx)
}

// ResolveBinding resolves the trusted principal's browser binding through the
// configured resolver (the canonical default unless a product override was
// supplied). Request data is never consulted.
func (r *browserPortRuntime) ResolveBinding(ctx context.Context, principal browserport.BindingPrincipal) (browserport.BrowserBinding, error) {
	resolver := browserport.BrowserBindingResolver(browserport.DefaultBrowserBindingResolver{})
	if r != nil && r.resolver != nil {
		resolver = r.resolver
	}
	return resolver.Resolve(ctx, principal)
}

// StopSessionRenewals stops pending needs_human renewal for one trusted
// session, for run/session termination.
func (r *browserPortRuntime) StopSessionRenewals(tenantID, sessionID string) {
	if r == nil || r.executor == nil {
		return
	}
	r.executor.StopSessionRenewals(tenantID, sessionID)
}

// browserPortStopRenewals returns the nil-safe callback production
// termination paths (durable stops, sub-agent cancels, superagent CancelTree)
// share: it resolves the host BrowserPort runtime lazily through the holder and
// stops pending needs_human renewal for the closed session. A nil holder or nil
// runtime is a no-op.
func browserPortStopRenewals(holder *browserRuntimeHolder) func(tenantID, sessionID string) {
	return func(tenantID, sessionID string) {
		if holder == nil {
			return
		}
		if runtime := holder.browserPortRuntime(); runtime != nil {
			runtime.StopSessionRenewals(tenantID, sessionID)
		}
	}
}

// Close stops every pending needs_human renewal. The host close path calls it.
func (r *browserPortRuntime) Close() {
	if r == nil || r.executor == nil {
		return
	}
	r.executor.Close()
}

// browserPortLeaseSweepInterval bounds how long a naturally expired lease can
// stay unaudited when no command arrives. The wire also drains after every
// command/control call, so this is the idle-path upper bound, not the only path.
const browserPortLeaseSweepInterval = 30 * time.Second

// browserPortLeaseSweeper is implemented by both the wire handler and the host
// runtime; the idle sweep drains whichever one owns the shared adapter.
type browserPortLeaseSweeper interface {
	SweepLeaseAudits(ctx context.Context) error
}

// SweepLeaseAudits flushes adapter-observed expiry/lost transitions. The host
// scheduler calls it; tests and the sweeper use the same path as the wire.
func (w *browserPortWiring) SweepLeaseAudits(ctx context.Context) error {
	if w == nil || w.wire == nil {
		return nil
	}
	return w.wire.SweepLeaseAudits(ctx)
}

// startBrowserPortLeaseSweep runs the idle-path lease audit sweep until the
// returned stop function is called. A nil sweeper is a no-op.
func startBrowserPortLeaseSweep(sweeper browserPortLeaseSweeper, logger *slog.Logger) func() {
	if sweeper == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(browserPortLeaseSweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sweepCtx, sweepCancel := context.WithTimeout(context.Background(), browserport.AuditWriteTimeout)
				err := sweeper.SweepLeaseAudits(sweepCtx)
				sweepCancel()
				if err != nil && logger != nil {
					logger.Error("browser port lease audit sweep failed", "err", err)
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// newBrowserPortWiringForServe selects the adapter for one configured sidecar
// audience and generates a fresh secret (tests and standalone callers). The
// serving path uses newBrowserPortWiringWithSecret so the injected environment
// and the handler share one value.
func newBrowserPortWiringForServe(mock bool, verifier *plugincontext.Verifier, audience plugincontext.Audience, audit *browserport.Auditor, journal *browserport.Journal) (*browserPortWiring, error) {
	return newBrowserPortWiring(verifier, browserPortAdapter(mock), audience, audit, journal, browserPortAdapterName(mock))
}

// browserPortUnavailable is the production default until a real adapter is
// bound. Every operation fails closed with adapter_unavailable; it never reads
// page state and never fabricates a success.
type browserPortUnavailable struct{}

// Execute implements browserport.Port.
func (browserPortUnavailable) Execute(context.Context, browserport.Request) browserport.Result {
	return browserport.Result{
		Outcome: browserport.OutcomeFailed,
		Error: &browserport.Error{
			Code:    browserport.CodeAdapterUnavailable,
			Message: "no browser adapter is bound",
		},
	}
}

// Heartbeat implements browserport.Port.
func (browserPortUnavailable) Heartbeat(context.Context, browserport.Invocation, browserport.AccountRef, browserport.ProfileRef, string) (browserport.LeaseInfo, *browserport.Error) {
	return browserport.LeaseInfo{}, &browserport.Error{
		Code:    browserport.CodeAdapterUnavailable,
		Message: "no browser adapter is bound",
	}
}

// browserPortAudienceFromManifests derives the one trusted tool audience of the
// sidecar that declares both BrowserPort env names. The manifest is the signing
// authority: harnessext signs the envelope with manifest.ID and the local tool
// name, so deriving the same pair here prevents a silent 401 when they drift.
//
// No matching sidecar means the port is not configured (configured=false). More
// than one matching sidecar, or a matching sidecar without exactly one trusted
// tool, is a boot error: the route has one envelope audience, and guessing
// would turn a configuration mistake into a runtime refusal.
func browserPortAudienceFromManifests(manifests []*pluginpkg.Manifest) (plugincontext.Audience, bool, error) {
	var matches []*pluginpkg.Manifest
	for _, manifest := range manifests {
		if manifest == nil || manifest.Kind != pluginpkg.KindSidecar {
			continue
		}
		if manifestDeclaresEnv(manifest, browserPortEnvURL) && manifestDeclaresEnv(manifest, browserPortEnvSecret) {
			matches = append(matches, manifest)
		}
	}
	switch len(matches) {
	case 0:
		return plugincontext.Audience{}, false, nil
	case 1:
	default:
		ids := make([]string, 0, len(matches))
		for _, manifest := range matches {
			ids = append(ids, manifest.ID)
		}
		sort.Strings(ids)
		return plugincontext.Audience{}, false, fmt.Errorf(
			"browser port: %d sidecars declare %s and %s (%s); exactly one may",
			len(matches), browserPortEnvURL, browserPortEnvSecret, strings.Join(ids, ", "))
	}

	manifest := matches[0]
	tools := make([]string, 0, len(manifest.TrustedContext.Tools))
	seen := make(map[string]bool, len(manifest.TrustedContext.Tools))
	for _, declared := range manifest.TrustedContext.Tools {
		local := declared
		if bare, ok := strings.CutPrefix(declared, manifest.ID+"."); ok {
			local = bare
		}
		local = strings.TrimSpace(local)
		if local == "" {
			return plugincontext.Audience{}, false, fmt.Errorf(
				"browser port: sidecar %q declares an empty trusted_context tool", manifest.ID)
		}
		if !seen[local] {
			seen[local] = true
			tools = append(tools, local)
		}
	}
	if len(tools) != 1 {
		return plugincontext.Audience{}, false, fmt.Errorf(
			"browser port: sidecar %q must declare exactly one trusted_context tool (found %d)",
			manifest.ID, len(tools))
	}
	if !providesTool(manifest, tools[0]) {
		return plugincontext.Audience{}, false, fmt.Errorf(
			"browser port: sidecar %q trusted tool %q is not in provides.tools", manifest.ID, tools[0])
	}
	return plugincontext.Audience{PluginID: manifest.ID, Tool: tools[0]}, true, nil
}

func manifestDeclaresEnv(manifest *pluginpkg.Manifest, name string) bool {
	for _, declared := range manifest.Entry.Env {
		if declared == name {
			return true
		}
	}
	return false
}

func providesTool(manifest *pluginpkg.Manifest, tool string) bool {
	for _, declared := range manifest.Provides.Tools {
		if declared == tool {
			return true
		}
	}
	return false
}
