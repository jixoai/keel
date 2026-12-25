package main

// Static process-plugin assembly wiring (change keel-plugin-runtime).
//
// `[[plugins]]` entries with an executable are compiled-in configuration, not
// discovery: runServe builds one registry and starts the declared executables
// through pluginhost supervisors. The serving kernel then talks to each child
// through a dial-only session, so a kernel-only restart re-dials without
// stopping a healthy child. Durable actions use the tenant action table; the
// dispatcher owns execution and the startup reclaimer settles expired leases.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/pluginaction"
	pluginactionstore "github.com/jixoai/keel/internal/pluginaction/storeadapter"
	"github.com/jixoai/keel/internal/pluginassembly"
	"github.com/jixoai/keel/internal/pluginhost"
	"github.com/jixoai/keel/internal/pluginregistry"
	"github.com/jixoai/keel/internal/store"
)

// staticPluginSpecs converts the layered plugin declarations into assembly
// specs. Disabled entries are kept (with Enabled=false) so inventory can still
// show them; the assembly ignores them.
func staticPluginSpecs(plugins []deploymentconfig.PluginConfig) []pluginassembly.Spec {
	if len(plugins) == 0 {
		return nil
	}
	specs := make([]pluginassembly.Spec, 0, len(plugins))
	for _, plugin := range plugins {
		specs = append(specs, pluginassembly.Spec{
			ID:            plugin.ID,
			Version:       plugin.Version,
			Executable:    plugin.Executable,
			Capabilities:  append([]string(nil), plugin.Capabilities...),
			Args:          append([]string(nil), plugin.Args...),
			Env:           copyStringMap(plugin.Env),
			DataNamespace: plugin.DataNamespace,
			Enabled:       plugin.Enabled,
			Runtime:       pluginregistry.Runtime(plugin.Runtime),
		})
	}
	return specs
}

func copyStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func hasEnabledProcessPlugin(plugins []deploymentconfig.PluginConfig) bool {
	for _, plugin := range plugins {
		if plugin.Enabled && strings.TrimSpace(plugin.Executable) != "" {
			return true
		}
	}
	return false
}

// pluginStateDir resolves the stable plugin runtime directory. It survives a
// kernel restart, which is what lets the next kernel re-dial a live child.
//
// The base is always scoped by tenant and project home: a daemon with several
// projects must not share a socket/token/lock directory, or one project could
// attach to another project's orphaned child and read its data namespace.
func pluginStateDir(opts serveOptions) string {
	base := ""
	if value := strings.TrimSpace(opts.PluginsStateDir); value != "" {
		base = value
	} else if value := strings.TrimSpace(os.Getenv("KEEL_PLUGIN_STATE_DIR")); value != "" {
		base = value
	} else if home := strings.TrimSpace(os.Getenv("KEEL_HOME")); home != "" {
		base = filepath.Join(home, "plugin-state")
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		base = filepath.Join(home, ".keel", "plugin-state")
	} else {
		base = filepath.Join(opts.ProjectHome, ".keel", "plugin-state")
	}
	return filepath.Join(base, pluginStateScope(opts))
}

// pluginStateScope is the tenant/project identity appended to every state-dir
// base. The project part is a short hash of the resolved project home, so the
// path is filesystem-safe and two roots never share a directory.
func pluginStateScope(opts serveOptions) string {
	tenant := "default"
	if opts.TenantID != uuid.Nil {
		tenant = opts.TenantID.String()
	}
	project := "default"
	if home := strings.TrimSpace(opts.ProjectHome); home != "" {
		if abs, err := filepath.Abs(home); err == nil {
			sum := sha256.Sum256([]byte(abs))
			project = hex.EncodeToString(sum[:6])
		}
	}
	return filepath.Join(tenant, project)
}

func staticAssemblyOptions(opts serveOptions, log *slog.Logger) pluginassembly.Options {
	return pluginassembly.Options{
		Specs:            staticPluginSpecs(opts.Plugins),
		StateDir:         pluginStateDir(opts),
		Logger:           log,
		Restart:          pluginhost.RestartOnFailure,
		HandshakeTimeout: 5 * time.Second,
		StopTimeout:      serveShutdownTimeout,
		CallTimeout:      30 * time.Second,
	}
}

// validateStaticPluginConfig is the pre-store preflight: it builds the registry
// and checks every enabled executable without starting a child.
func validateStaticPluginConfig(opts serveOptions) error {
	if !hasEnabledProcessPlugin(opts.Plugins) {
		return nil
	}
	assembly, err := pluginassembly.New(staticAssemblyOptions(opts, slog.Default()))
	if err != nil {
		return err
	}
	_ = assembly
	return nil
}

// startStaticPluginAssembly starts the configured process plugins, the durable
// action dispatcher and one startup recovery pass. It returns nil wiring when
// no process plugin is declared. The returned closer drains the dispatcher and
// stops the children within the serve shutdown timeout.
func startStaticPluginAssembly(ctx context.Context, st *store.Store, opts serveOptions, log *slog.Logger) (*pluginassembly.Assembly, *pluginaction.Service, func(), error) {
	if !hasEnabledProcessPlugin(opts.Plugins) {
		return nil, nil, nil, nil
	}
	assembly, err := pluginassembly.New(staticAssemblyOptions(opts, log))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("static plugin assembly: %w", err)
	}
	startCtx, startCancel := context.WithTimeout(ctx, 30*time.Second)
	defer startCancel()
	if err := assembly.Start(startCtx); err != nil {
		return nil, nil, nil, fmt.Errorf("static plugin assembly: %w", err)
	}
	for _, status := range assembly.Statuses() {
		if status.Ready {
			log.Info("process plugin ready", "plugin", status.ID, "version", status.Version,
				"pid", status.PID, "capabilities", status.Capabilities)
			continue
		}
		log.Warn("process plugin is not routable", "plugin", status.ID,
			"state", status.State, "err", status.LastError)
	}

	adapter := pluginactionstore.New(st)
	maxAttempts := envInt("KEEL_PLUGIN_ACTION_MAX_ATTEMPTS", pluginaction.DefaultMaxAttempts)
	service, err := pluginaction.NewService(pluginaction.ServiceOptions{
		TenantID: opts.TenantID, Store: adapter, Plugins: assembly,
		Registry: assembly.Registry(), Ready: assembly.Ready,
		MaxAttempts: maxAttempts, Logger: log,
	})
	if err != nil {
		stopAssembly(assembly, log)
		return nil, nil, nil, fmt.Errorf("plugin actions: %w", err)
	}
	owner := fmt.Sprintf("%s-%d", hostname(), os.Getpid())
	lease := envDuration("KEEL_PLUGIN_ACTION_LEASE", 30*time.Second)
	dispatcher, err := pluginaction.NewDispatcher(pluginaction.DispatcherOptions{
		TenantID: opts.TenantID, Store: adapter, Plugins: assembly, Owner: owner,
		Lease:         lease,
		RenewInterval: envDuration("KEEL_PLUGIN_ACTION_RENEW", lease/3),
		PollInterval:  envDuration("KEEL_PLUGIN_ACTION_POLL", 250*time.Millisecond),
		CallTimeout:   envDuration("KEEL_PLUGIN_ACTION_CALL_TIMEOUT", 30*time.Second),
		MaxAttempts:   maxAttempts,
		Logger:        log,
	})
	if err != nil {
		stopAssembly(assembly, log)
		return nil, nil, nil, fmt.Errorf("plugin action dispatcher: %w", err)
	}
	// Startup recovery: expired running leases become unknown and are settled
	// from the plugin's durable record. A database failure fails startup; a
	// plugin that is not reachable leaves the row unknown for the operator or a
	// later pass.
	reclaimer := &pluginaction.Reclaimer{
		TenantID: opts.TenantID, Store: adapter, Service: service,
		MaxAttempts: maxAttempts, Logger: log, Now: time.Now,
	}
	reclaimCtx, reclaimCancel := context.WithTimeout(ctx, 15*time.Second)
	report, reclaimErr := reclaimer.ReclaimStartup(reclaimCtx)
	reclaimCancel()
	if reclaimErr != nil {
		stopAssembly(assembly, log)
		return nil, nil, nil, fmt.Errorf("plugin action recovery: %w", reclaimErr)
	}
	log.Info("plugin action startup recovery",
		"recovered", report.Recovered, "expired", report.Expired,
		"resolved", report.Resolved, "requeued", report.Requeued,
		"failed", report.Failed, "deferred", report.Deferred, "errors", report.Errors)

	// A periodic pass recovers leases whose dispatcher died after startup (for
	// example a sidecar restart that did not restart the kernel). Startup
	// already handled every row that was running at process start.
	recoveryCtx, recoveryCancel := context.WithCancel(ctx)
	recoveryDone := make(chan struct{})
	go func() {
		defer close(recoveryDone)
		pluginActionRecoveryLoop(recoveryCtx, reclaimer, log)
	}()

	dispatchCtx, dispatchCancel := context.WithCancel(ctx)
	dispatchDone := make(chan struct{})
	go func() {
		defer close(dispatchDone)
		dispatcher.Run(dispatchCtx)
	}()
	closeFn := func() {
		// Stop claiming first, then give the current plugin call its settle
		// window. Only after the bounded drain deadline is the call cancelled.
		dispatcher.Close()
		drainCtx, drainCancel := context.WithTimeout(context.Background(), serveShutdownTimeout)
		if err := dispatcher.Drain(drainCtx); err != nil {
			log.Warn("plugin action dispatcher drain deadline reached", "err", err)
		}
		drainCancel()
		recoveryCancel()
		dispatchCancel()
		for _, done := range []chan struct{}{dispatchDone, recoveryDone} {
			select {
			case <-done:
			case <-time.After(serveShutdownTimeout):
				log.Warn("plugin action shutdown did not finish before the deadline")
			}
		}
		stopAssembly(assembly, log)
	}
	return assembly, service, closeFn, nil
}

// pluginActionRecoveryLoop periodically expires dead dispatcher leases and
// settles unknown tasks. It never claims or executes an action.
func pluginActionRecoveryLoop(ctx context.Context, reclaimer *pluginaction.Reclaimer, log *slog.Logger) {
	interval := envDuration("KEEL_PLUGIN_ACTION_RECOVERY", 5*time.Second)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		passCtx, cancel := context.WithTimeout(ctx, interval)
		report, err := reclaimer.Reclaim(passCtx)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("plugin action periodic recovery", "err", err)
			}
			continue
		}
		if report.Expired+report.Resolved+report.Requeued+report.Failed > 0 {
			log.Info("plugin action periodic recovery",
				"expired", report.Expired, "resolved", report.Resolved,
				"requeued", report.Requeued, "failed", report.Failed,
				"deferred", report.Deferred, "errors", report.Errors)
		}
	}
}

func stopAssembly(assembly *pluginassembly.Assembly, log *slog.Logger) {
	if assembly == nil {
		return
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), serveShutdownTimeout)
	defer cancel()
	if err := assembly.Stop(stopCtx); err != nil && !errors.Is(err, context.Canceled) {
		log.Warn("process plugin shutdown", "err", err)
	}
}

func hostname() string {
	if value, err := os.Hostname(); err == nil && strings.TrimSpace(value) != "" {
		return value
	}
	return "keel"
}
