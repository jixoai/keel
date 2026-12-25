// Package pluginassembly builds the static process-plugin assembly described by
// the keel-plugin-runtime change: one registry compiled from configuration,
// daemon-owned supervisors for the declared executables, and dial-only kernel
// sessions used for every action.
//
// It is deliberately not a discovery or loading mechanism. A Spec is a value
// from keel.toml; an executable is an absolute file the supervisor hashes
// before launch; a shared library is refused. There is no PATH lookup, no
// plugin.Open and no downloaded artifact.
//
// Lifecycle: New validates every enabled spec and builds the registry before
// any child starts. Start launches (or attaches to) each process and records a
// per-plugin status; a plugin whose handshake fails is unhealthy and is never
// reported ready, but it does not take the rest of the assembly down. Action
// traffic goes through a separate dial-only Session, so a kernel restart only
// closes sessions and re-dials; CloseSessions never stops a child. Stop is the
// daemon shutdown: the caller drains its dispatcher first, then Stop asks every
// supervisor to stop within a bounded context.
package pluginassembly

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/pluginhost"
	"github.com/jixoai/keel/internal/pluginregistry"
)

// EnvDataNamespace is the only out-of-band value the assembly derives from a
// plugin's data_namespace. The plugin owns how it maps a namespace to storage.
const EnvDataNamespace = "KEEL_PLUGIN_DATA_NAMESPACE"

// Errors callers match with errors.Is.
var (
	// ErrPluginUnavailable means the plugin is declared but not ready to serve
	// actions (never started, handshake failed, stopped or restarting).
	ErrPluginUnavailable = errors.New("pluginassembly: plugin is not ready")
	// ErrUnknownPlugin means no static plugin with that id is configured.
	ErrUnknownPlugin = errors.New("pluginassembly: unknown plugin")
	// ErrAssemblyClosed means the assembly was stopped.
	ErrAssemblyClosed = errors.New("pluginassembly: assembly is closed")
	// ErrSessionDirMissing means a process plugin was declared without a stable
	// state directory.
	ErrSessionDirMissing = errors.New("pluginassembly: a plugin state directory is required")
)

// Spec is one configured process plugin. Runtime is optional: an executable
// makes it a process plugin. Inproc specs are rejected by New because this
// assembly only owns process lifecycles.
type Spec struct {
	ID            string
	Version       string
	Executable    string
	Capabilities  []string
	Args          []string
	Env           map[string]string
	DataNamespace string
	Enabled       bool
	Runtime       pluginregistry.Runtime
}

// Options configures an assembly.
type Options struct {
	Specs []Spec
	// StateDir is the stable per-deployment runtime directory. Every plugin
	// gets StateDir/<id> for its socket, token, lock and log.
	StateDir string
	Logger   *slog.Logger
	// Restart is the supervisor policy. Default on-failure.
	Restart pluginhost.RestartPolicy
	// MaxRestarts bounds supervisor restarts. Zero uses the pluginhost default.
	MaxRestarts int
	// RestartBackoff is the base delay before a restart. Zero uses the
	// pluginhost default.
	RestartBackoff time.Duration
	// HandshakeTimeout bounds the start handshake. Zero uses 5s.
	HandshakeTimeout time.Duration
	// StopTimeout bounds one plugin's graceful shutdown. Zero uses 5s.
	StopTimeout time.Duration
	// CallTimeout is the default action deadline. Zero uses 30s.
	CallTimeout time.Duration
}

// Status is one plugin's observable assembly answer. Only a ready plugin's
// capabilities are advertised as available.
type Status struct {
	ID              string   `json:"id"`
	Version         string   `json:"version,omitempty"`
	State           string   `json:"state"`
	Ready           bool     `json:"ready"`
	Capabilities    []string `json:"capabilities,omitempty"`
	PID             int      `json:"pid,omitempty"`
	Restarts        int      `json:"restarts,omitempty"`
	LastError       string   `json:"last_error,omitempty"`
	EndpointNetwork string   `json:"endpoint_network,omitempty"`
}

type slot struct {
	manifest  pluginregistry.Manifest
	spec      Spec
	env       []string
	super     *pluginhost.Supervisor
	startErr  string
	sessionMu sync.Mutex
	session   *pluginhost.Session
}

// Assembly owns the process-plugin set of one deployment.
type Assembly struct {
	opts     Options
	registry *pluginregistry.Registry

	mu      sync.Mutex
	slots   map[string]*slot
	order   []string
	started bool
	closed  bool
}

// New validates the declaration and builds the registry. It starts no child.
func New(opts Options) (*Assembly, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if strings.TrimSpace(opts.StateDir) == "" && len(enabled(opts.Specs)) > 0 {
		return nil, ErrSessionDirMissing
	}
	if opts.StateDir != "" {
		abs, err := filepath.Abs(opts.StateDir)
		if err != nil {
			return nil, fmt.Errorf("pluginassembly: resolve state dir: %w", err)
		}
		if err := os.MkdirAll(abs, 0o700); err != nil {
			return nil, fmt.Errorf("pluginassembly: create state dir: %w", err)
		}
		opts.StateDir = abs
	}
	assembly := &Assembly{opts: opts, slots: make(map[string]*slot)}
	type prepared struct {
		spec     Spec
		manifest pluginregistry.Manifest
		env      []string
	}
	items := make([]prepared, 0, len(opts.Specs))
	manifests := make([]pluginregistry.Manifest, 0, len(opts.Specs))
	for _, spec := range opts.Specs {
		// Disabled declarations are not assembled: an old inproc entry may stay
		// in the file without needing a process executable.
		if !spec.Enabled {
			continue
		}
		normalized, err := normalizeSpec(spec)
		if err != nil {
			return nil, err
		}
		manifest := pluginregistry.Manifest{
			ID:           normalized.ID,
			Version:      normalized.Version,
			Runtime:      pluginregistry.RuntimeProcess,
			Capabilities: append([]string(nil), normalized.Capabilities...),
			Executable:   normalized.Executable,
			Args:         append([]string(nil), normalized.Args...),
		}
		env, err := specEnv(normalized)
		if err != nil {
			return nil, err
		}
		items = append(items, prepared{spec: normalized, manifest: manifest, env: env})
		manifests = append(manifests, manifest)
	}
	// Build the registry over every declared manifest first: duplicate IDs and
	// duplicate capability providers must fail before any slot (or child) is
	// created. Building the slot map first would silently keep the last spec.
	registry, err := pluginregistry.New(manifests...)
	if err != nil {
		return nil, fmt.Errorf("pluginassembly: registry: %w", err)
	}
	assembly.registry = registry
	for _, item := range items {
		assembly.slots[item.manifest.ID] = &slot{manifest: item.manifest, spec: item.spec, env: item.env}
		assembly.order = append(assembly.order, item.manifest.ID)
	}
	sort.Strings(assembly.order)
	return assembly, nil
}

// normalizeSpec applies the runtime inference and the cheap field checks. The
// registry/pluginhost perform the authoritative identity, path and
// shared-library validation.
func normalizeSpec(spec Spec) (Spec, error) {
	spec.ID = strings.TrimSpace(spec.ID)
	if spec.ID == "" {
		return Spec{}, errors.New("pluginassembly: a plugin spec needs an id")
	}
	spec.Runtime = pluginregistry.Runtime(strings.TrimSpace(string(spec.Runtime)))
	if spec.Runtime == "" {
		if strings.TrimSpace(spec.Executable) == "" {
			return Spec{}, fmt.Errorf(
				"pluginassembly: plugin %q declares no executable; inproc plugins are compiled in and not part of this assembly", spec.ID)
		}
		spec.Runtime = pluginregistry.RuntimeProcess
	}
	if spec.Runtime != pluginregistry.RuntimeProcess {
		if spec.Runtime == pluginregistry.RuntimeInProc {
			return Spec{}, fmt.Errorf(
				"pluginassembly: plugin %q is inproc; compiled-in plugins are not part of this process-plugin assembly", spec.ID)
		}
		return Spec{}, fmt.Errorf("pluginassembly: plugin %q runtime %q is not %q",
			spec.ID, spec.Runtime, pluginregistry.RuntimeProcess)
	}
	spec.Executable = strings.TrimSpace(spec.Executable)
	if spec.Executable == "" {
		return Spec{}, fmt.Errorf("pluginassembly: plugin %q is a process plugin and needs an executable", spec.ID)
	}
	if err := pluginregistry.RefuseDynamicLoad(spec.Executable); err != nil {
		return Spec{}, err
	}
	if err := validateExecutable(spec.Executable); err != nil {
		return Spec{}, fmt.Errorf("pluginassembly: plugin %q: %w", spec.ID, err)
	}
	if spec.DataNamespace == "" {
		spec.DataNamespace = spec.ID
	}
	return spec, nil
}

// validateExecutable is the assembly's pre-child check. pluginhost.New repeats
// it (and hashes the bytes before every launch); doing it here means a bad
// declaration fails startup before the first plugin process is spawned.
func validateExecutable(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("%w: executable %q is not absolute", pluginhost.ErrInvalidExecutable, path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%w: %q: %v", pluginhost.ErrInvalidExecutable, path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %q is not a regular file", pluginhost.ErrInvalidExecutable, path)
	}
	if runtime.GOOS != "windows" {
		if info.Mode().Perm()&0o111 == 0 {
			return fmt.Errorf("%w: %q is not executable", pluginhost.ErrInvalidExecutable, path)
		}
		if info.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("%w: %q is writable by group or others", pluginhost.ErrInvalidExecutable, path)
		}
	}
	return nil
}

func specEnv(spec Spec) ([]string, error) {
	names := make([]string, 0, len(spec.Env))
	for name := range spec.Env {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]string, 0, len(names)+1)
	for _, name := range names {
		value := spec.Env[name]
		if strings.HasPrefix(name, "KEEL_PLUGIN_") {
			return nil, fmt.Errorf("pluginassembly: plugin %q env %q uses the reserved KEEL_PLUGIN_* namespace", spec.ID, name)
		}
		if strings.IndexByte(name, 0) >= 0 || strings.IndexByte(value, 0) >= 0 {
			return nil, fmt.Errorf("pluginassembly: plugin %q env %q contains a NUL byte", spec.ID, name)
		}
		out = append(out, name+"="+value)
	}
	out = append(out, EnvDataNamespace+"="+spec.DataNamespace)
	return out, nil
}

// Registry returns the compiled registry (nil-safe).
func (a *Assembly) Registry() *pluginregistry.Registry {
	if a == nil {
		return nil
	}
	return a.registry
}

// Manifest returns one enabled manifest.
func (a *Assembly) Manifest(id string) (pluginregistry.Manifest, bool) {
	if a == nil {
		return pluginregistry.Manifest{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	item, ok := a.slots[id]
	if !ok {
		return pluginregistry.Manifest{}, false
	}
	return item.manifest, true
}

// Start launches or attaches every enabled plugin. It returns an error only
// when the assembly itself cannot run (no state directory, an invalid or
// missing executable preflight). A plugin whose process fails or whose
// handshake is refused is recorded unhealthy and reported by Statuses; it is
// never routable.
func (a *Assembly) Start(ctx context.Context) error {
	if a == nil {
		return ErrAssemblyClosed
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return ErrAssemblyClosed
	}
	if a.started {
		a.mu.Unlock()
		return nil
	}
	a.started = true
	slots := a.snapshotSlotsLocked()
	a.mu.Unlock()

	// Preflight every supervisor before the first child starts: a missing,
	// non-absolute or shared-library executable is a deterministic startup
	// error, not a per-plugin unhealthy state.
	supervisors := make(map[string]*pluginhost.Supervisor, len(slots))
	for _, item := range slots {
		supervisor, err := a.newSupervisor(item)
		if err != nil {
			for _, opened := range supervisors {
				_ = opened.Stop(context.Background())
			}
			return fmt.Errorf("pluginassembly: plugin %q: %w", item.manifest.ID, err)
		}
		supervisors[item.manifest.ID] = supervisor
	}

	for _, item := range slots {
		startCtx := ctx
		cancel := func() {}
		if a.opts.HandshakeTimeout > 0 {
			startCtx, cancel = context.WithTimeout(ctx, a.opts.HandshakeTimeout)
		}
		supervisor, err := a.startOne(startCtx, item, supervisors[item.manifest.ID])
		cancel()
		if err != nil {
			item.super = supervisor
			a.recordStartError(item, err)
			a.opts.Logger.Warn("process plugin is not routable",
				"plugin", item.manifest.ID, "err", err)
			continue
		}
		item.super = supervisor
		a.ensureSession(ctx, item)
	}
	return nil
}

// startOne prefers Attach: if a previous kernel left a healthy child behind,
// the new kernel adopts it without stopping or relaunching it. A stale file or
// dead process falls back to Start.
func (a *Assembly) startOne(ctx context.Context, item *slot, supervisor *pluginhost.Supervisor) (*pluginhost.Supervisor, error) {
	if rendezvous, err := pluginhost.RendezvousFile(a.opts.StateDir, item.manifest.ID); err == nil {
		if _, statErr := os.Stat(rendezvous); statErr == nil {
			attached, attachErr := pluginhost.Attach(ctx, a.supervisorOptions(item))
			if attachErr == nil {
				return attached, nil
			}
			if errors.Is(attachErr, pluginhost.ErrAlreadyRunning) {
				// Another owner still holds the lock: never launch a duplicate
				// child next to a live plugin.
				return supervisor, attachErr
			}
			a.opts.Logger.Info("process plugin attach failed; starting a fresh child",
				"plugin", item.manifest.ID, "err", attachErr)
		}
	}
	if err := supervisor.Start(ctx); err != nil {
		return supervisor, err
	}
	return supervisor, nil
}

func (a *Assembly) supervisorOptions(item *slot) pluginhost.Options {
	return pluginhost.Options{
		Manifest:         item.manifest,
		StateDir:         a.opts.StateDir,
		Env:              append([]string(nil), item.env...),
		Restart:          a.opts.Restart,
		RestartBackoff:   a.opts.RestartBackoff,
		MaxRestarts:      a.opts.MaxRestarts,
		HandshakeTimeout: a.opts.HandshakeTimeout,
		StopTimeout:      a.opts.StopTimeout,
		CallTimeout:      a.opts.CallTimeout,
		Logger:           a.opts.Logger,
	}
}

func (a *Assembly) newSupervisor(item *slot) (*pluginhost.Supervisor, error) {
	output, err := a.openOutput(item.manifest.ID)
	if err != nil {
		return nil, err
	}
	defer output.Close()
	supervisor, err := pluginhost.New(pluginhost.Options{
		Manifest:         item.manifest,
		StateDir:         a.opts.StateDir,
		Env:              append([]string(nil), item.env...),
		Restart:          a.opts.Restart,
		RestartBackoff:   a.opts.RestartBackoff,
		MaxRestarts:      a.opts.MaxRestarts,
		HandshakeTimeout: a.opts.HandshakeTimeout,
		StopTimeout:      a.opts.StopTimeout,
		CallTimeout:      a.opts.CallTimeout,
		Output:           output,
		Logger:           a.opts.Logger,
	})
	if err != nil {
		return nil, err
	}
	return supervisor, nil
}

func (a *Assembly) openOutput(pluginID string) (*os.File, error) {
	dir, err := pluginhost.PluginDir(a.opts.StateDir, pluginID)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("pluginassembly: create plugin dir: %w", err)
	}
	file, err := os.OpenFile(filepath.Join(dir, "plugin.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("pluginassembly: open plugin log: %w", err)
	}
	return file, nil
}

func (a *Assembly) recordStartError(item *slot, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	item.startErr = err.Error()
}

// ensureSession dials the dial-only kernel session. A failure leaves the
// plugin ready at the supervisor but routable only after the next successful
// lazy dial; Call reports the dial error.
func (a *Assembly) ensureSession(ctx context.Context, item *slot) {
	item.sessionMu.Lock()
	defer item.sessionMu.Unlock()
	if item.session != nil && !item.session.Closed() {
		return
	}
	session, err := a.dialSession(ctx, item)
	if err != nil {
		a.opts.Logger.Warn("process plugin session dial failed", "plugin", item.manifest.ID, "err", err)
		return
	}
	item.session = session
}

func (a *Assembly) dialSession(ctx context.Context, item *slot) (*pluginhost.Session, error) {
	return pluginhost.DialPlugin(ctx, item.manifest, a.opts.StateDir, pluginhost.DialOptions{
		HandshakeTimeout: a.opts.HandshakeTimeout,
		CallTimeout:      a.opts.CallTimeout,
	})
}

// Call sends one action to a ready plugin through a dial-only session.
func (a *Assembly) Call(ctx context.Context, pluginID, method string, params any, key string) (pluginhost.Result, error) {
	item, err := a.readySlot(pluginID)
	if err != nil {
		return pluginhost.Result{}, err
	}
	session, err := a.sessionFor(ctx, item)
	if err != nil {
		return pluginhost.Result{}, err
	}
	result, err := session.Call(ctx, method, params, pluginhost.CallOptions{Key: key})
	if err != nil {
		if errors.Is(err, pluginhost.ErrClosed) || errors.Is(err, pluginhost.ErrOutcomeUnknown) {
			a.dropSession(item)
		}
		return result, err
	}
	return result, nil
}

// Resolve asks a ready plugin for the stored outcome of method+key.
func (a *Assembly) Resolve(ctx context.Context, pluginID, method, key string) (pluginhost.Result, bool, error) {
	item, err := a.readySlot(pluginID)
	if err != nil {
		return pluginhost.Result{}, false, err
	}
	session, err := a.sessionFor(ctx, item)
	if err != nil {
		return pluginhost.Result{}, false, err
	}
	result, found, err := session.Resolve(ctx, method, key)
	if err != nil {
		if errors.Is(err, pluginhost.ErrClosed) {
			a.dropSession(item)
		}
		return result, found, err
	}
	return result, found, nil
}

// Health performs a protocol health request.
func (a *Assembly) Health(ctx context.Context, pluginID string) error {
	item, err := a.readySlot(pluginID)
	if err != nil {
		return err
	}
	session, err := a.sessionFor(ctx, item)
	if err != nil {
		return err
	}
	if err := session.Health(ctx); err != nil {
		if errors.Is(err, pluginhost.ErrClosed) {
			a.dropSession(item)
		}
		return err
	}
	return nil
}

func (a *Assembly) readySlot(pluginID string) (*slot, error) {
	if a == nil {
		return nil, ErrAssemblyClosed
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil, ErrAssemblyClosed
	}
	item, ok := a.slots[pluginID]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownPlugin, pluginID)
	}
	if item.super == nil || item.startErr != "" {
		reason := item.startErr
		if reason == "" {
			reason = "plugin was not started"
		}
		return nil, fmt.Errorf("%w: %q: %s", ErrPluginUnavailable, pluginID, reason)
	}
	if snapshot := item.super.Status(); snapshot.State != pluginhost.StateReady {
		return nil, fmt.Errorf("%w: %q is %s", ErrPluginUnavailable, pluginID, snapshot.State)
	}
	return item, nil
}

func (a *Assembly) sessionFor(ctx context.Context, item *slot) (*pluginhost.Session, error) {
	item.sessionMu.Lock()
	defer item.sessionMu.Unlock()
	if item.session != nil && !item.session.Closed() {
		return item.session, nil
	}
	session, err := a.dialSession(ctx, item)
	if err != nil {
		return nil, fmt.Errorf("%w: dial %q: %v", ErrPluginUnavailable, item.manifest.ID, err)
	}
	item.session = session
	return session, nil
}

func (a *Assembly) dropSession(item *slot) {
	item.sessionMu.Lock()
	defer item.sessionMu.Unlock()
	if item.session != nil {
		_ = item.session.Close()
		item.session = nil
	}
}

// Ready reports whether the plugin's supervisor is ready. A ready supervisor
// may still need a fresh dial session; readiness is the process handshake.
func (a *Assembly) Ready(pluginID string) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	item, ok := a.slots[pluginID]
	if !ok || item.super == nil || a.closed {
		return false
	}
	return item.super.Status().State == pluginhost.StateReady
}

// Statuses returns every configured process plugin in id order. Capabilities
// are reported but the Ready flag is the authority: a client must not treat a
// stopped/failed plugin's declaration as available.
func (a *Assembly) Statuses() []Status {
	if a == nil {
		return nil
	}
	type observable struct {
		item     *slot
		startErr string
	}
	a.mu.Lock()
	observables := make([]observable, 0, len(a.order))
	for _, id := range a.order {
		if item, ok := a.slots[id]; ok {
			observables = append(observables, observable{item: item, startErr: item.startErr})
		}
	}
	closed := a.closed
	a.mu.Unlock()

	out := make([]Status, 0, len(observables))
	for _, entry := range observables {
		item := entry.item
		status := Status{
			ID:           item.manifest.ID,
			Version:      item.manifest.Version,
			Capabilities: append([]string(nil), item.manifest.Capabilities...),
			State:        "stopped",
			LastError:    entry.startErr,
		}
		if item.super != nil {
			snapshot := item.super.Status()
			status.State = string(snapshot.State)
			status.PID = snapshot.PID
			status.Restarts = snapshot.Restarts
			status.EndpointNetwork = snapshot.Endpoint.Network
			if snapshot.LastError != "" {
				status.LastError = snapshot.LastError
			}
			status.Ready = snapshot.State == pluginhost.StateReady && !closed
		}
		out = append(out, status)
	}
	return out
}

// CloseSessions detaches the kernel from every plugin without stopping a
// child. It is the kernel-only restart path; the next Call re-dials.
func (a *Assembly) CloseSessions() {
	if a == nil {
		return
	}
	a.mu.Lock()
	slots := a.snapshotSlotsLocked()
	a.mu.Unlock()
	for _, item := range slots {
		a.dropSession(item)
	}
}

// Stop closes the kernel sessions and asks every supervisor to stop within
// ctx. It is idempotent. An error is the joined per-plugin stop failure; a
// caller with a bounded shutdown context reports the timeout instead.
func (a *Assembly) Stop(ctx context.Context) error {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.closed = true
	slots := a.snapshotSlotsLocked()
	a.mu.Unlock()

	for _, item := range slots {
		a.dropSession(item)
	}
	var wg sync.WaitGroup
	errs := make([]error, len(slots))
	for index, item := range slots {
		if item.super == nil {
			continue
		}
		wg.Add(1)
		go func(index int, item *slot) {
			defer wg.Done()
			if err := item.super.Stop(ctx); err != nil && !errors.Is(err, pluginhost.ErrDetached) {
				errs[index] = fmt.Errorf("plugin %q: %w", item.manifest.ID, err)
				if errors.Is(err, pluginhost.ErrProcessAlive) {
					// Stop proved the process did not die (a draining or hung
					// handler kept the PID alive). Never leave an orphan owned
					// by nobody: kill by the retained handshake PID.
					if pid := item.super.Status().PID; pid > 0 {
						if killErr := pluginhost.KillProcess(pid); killErr != nil {
							errs[index] = errors.Join(errs[index],
								fmt.Errorf("plugin %q kill pid %d: %w", item.manifest.ID, pid, killErr))
						} else {
							waitProcessGone(pid, 2*time.Second)
						}
					}
				}
			}
		}(index, item)
	}
	wg.Wait()
	return errors.Join(errs...)
}

func waitProcessGone(pid int, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !pluginhost.ProcessAlive(pid) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (a *Assembly) snapshotSlotsLocked() []*slot {
	out := make([]*slot, 0, len(a.order))
	for _, id := range a.order {
		if item, ok := a.slots[id]; ok {
			out = append(out, item)
		}
	}
	return out
}

func enabled(specs []Spec) []Spec {
	out := make([]Spec, 0, len(specs))
	for _, spec := range specs {
		if spec.Enabled {
			out = append(out, spec)
		}
	}
	return out
}
