package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/assembly"
	"github.com/jixoai/keel/internal/configfile"
	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/store"
)

// childDeterministicExitCode is the exit status a child serve uses for a
// deterministic configuration failure; the supervisor must not restart it.
const childDeterministicExitCode = 78

// ProjectRunner is the testable seam between the daemon supervisor and one
// project runtime. The default implementations are an in-process runtime and
// a supervised child `keel serve`.
type ProjectRunner interface {
	Run(ctx context.Context, project daemonProject) error
}

type daemonProject struct {
	Root    string
	Name    string
	Isolate bool
	Config  *deploymentconfig.Project

	// Ready is called by the runner once the project listener is serving.
	Ready func()
	// ReadyFile is set for a supervised child: the child writes it after
	// runServe reports readiness, and the daemon waits for it instead of
	// dialing the listener it already owns.
	ReadyFile string

	loadErr error
}

// daemonProjectStatus is the per-project readiness/lifecycle fact the daemon
// exposes for logs and tests. A failure in one project never changes another
// project's status.
type daemonProjectStatus struct {
	Name      string
	Root      string
	Isolate   bool
	Starting  bool
	Running   bool
	Failed    bool
	Restarts  int
	LastError string
}

// ErrDuplicateProjectTopology reports two projects that would contend for the
// same listener address or the same storage identity.
var ErrDuplicateProjectTopology = errors.New("daemon: duplicate project topology")

// errDeterministicProject marks startup errors that cannot be fixed by a
// restart (invalid config, unsupported backend).
var errDeterministicProject = errors.New("deterministic project error")

type daemonOptions struct {
	GlobalPath string
	Global     *deploymentconfig.Global
	LookupEnv  func(string) (string, bool)
	// RunnerFor overrides the default runner selection (tests). It is called
	// for every start attempt.
	RunnerFor func(daemonProject) ProjectRunner
	Logger    *slog.Logger
	Backoff   time.Duration
}

type daemon struct {
	global     *deploymentconfig.Global
	globalPath string
	projects   []daemonProject
	statuses   []daemonProjectStatus
	base       serveOptions
	backoff    time.Duration
	logger     *slog.Logger
	runnerFor  func(daemonProject) ProjectRunner

	mu       sync.Mutex
	runnerMu sync.Mutex
	runners  map[string]ProjectRunner
}

// newDaemon loads the global config and every declared project. A project
// that fails to load is recorded as failed and is not started; the remaining
// projects still run. Loading never scans the filesystem for projects.
func newDaemon(opts daemonOptions) (*daemon, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.LookupEnv == nil {
		opts.LookupEnv = os.LookupEnv
	}
	global := opts.Global
	if global == nil {
		loaded, err := deploymentconfig.LoadGlobal(opts.GlobalPath, deploymentconfig.WithEnv(opts.LookupEnv))
		if err != nil {
			return nil, err
		}
		global = loaded
	}
	if len(global.Config.Projects) == 0 {
		return nil, fmt.Errorf("%s declares no [[projects]]; project discovery is explicit", global.Path)
	}
	if logDir := strings.TrimSpace(global.Config.Daemon.LogDir); logDir != "" {
		if err := os.MkdirAll(logDir, 0o755); err != nil {
			return nil, fmt.Errorf("create daemon log_dir %s: %w", logDir, err)
		}
	}
	base := defaultServeOptions()
	depth, children, err := envSubagentOptions()
	if err != nil {
		return nil, err
	}
	base.SubagentMaxDepth = depth
	base.SubagentMaxChildren = children
	base.Log = opts.Logger
	backoff := opts.Backoff
	if backoff <= 0 {
		// The first retry is fast enough to keep an idle kernel restart under
		// the 1s SLO; the exponential cap still protects a crash loop.
		backoff = 100 * time.Millisecond
	}
	d := &daemon{
		global:     global,
		globalPath: global.Path,
		base:       base,
		backoff:    backoff,
		logger:     opts.Logger,
		runnerFor:  opts.RunnerFor,
	}
	if d.runnerFor == nil {
		d.runnerFor = d.defaultRunner
	}
	for _, entry := range global.Config.Projects {
		project := daemonProject{Root: entry.Root, Isolate: entry.Isolate}
		loaded, loadErr := deploymentconfig.LoadProject(entry.Root,
			deploymentconfig.WithGlobal(global),
			deploymentconfig.WithEnv(opts.LookupEnv),
		)
		if loadErr != nil {
			project.loadErr = loadErr
		} else {
			project.Config = loaded
			opts, preflightErr := applyProjectConfig(base, loaded)
			if preflightErr == nil {
				if project.Isolate {
					preflightErr = preflightProjectOptions(opts)
				} else {
					preflightErr = rejectUnimplementedServeConfig(opts)
					if preflightErr == nil {
						preflightErr = validateStaticPluginConfig(opts)
					}
				}
			}
			if preflightErr != nil {
				project.loadErr = fmt.Errorf("%w: %v", errDeterministicProject, preflightErr)
			}
		}
		project.Name = daemonProjectName(project)
		d.projects = append(d.projects, project)
		d.statuses = append(d.statuses, daemonProjectStatus{
			Name:    project.Name,
			Root:    project.Root,
			Isolate: project.Isolate,
		})
	}
	if err := d.preflight(); err != nil {
		return nil, err
	}
	return d, nil
}

// preflight rejects projects that would collide before any runtime starts.
// normalizeListenAddress canonicalizes wildcard and loopback aliases so two
// projects cannot bind the same socket under different spellings.
func normalizeListenAddress(addr string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return "", err
	}
	host = strings.ToLower(host)
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "0.0.0.0"
	case "localhost":
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port), nil
}

func (d *daemon) preflight() error {
	type listenKey struct {
		host string
		port string
	}
	exact := map[listenKey]string{}
	wildcard := map[string]string{} // port -> project
	storage := map[string]string{}
	pluginScope := map[string]string{}
	for _, project := range d.projects {
		if project.Config == nil {
			continue
		}
		addr := strings.TrimSpace(project.Config.Config.Server.Addr)
		if addr == "" {
			addr = defaultServeAddr
		}
		normalized, err := normalizeListenAddress(addr)
		if err != nil {
			return fmt.Errorf("%w: project %q has invalid server.addr %q", ErrDuplicateProjectTopology, project.Name, addr)
		}
		host, port, _ := net.SplitHostPort(normalized)
		if host == "0.0.0.0" {
			if previous, ok := wildcard[port]; ok {
				return fmt.Errorf("%w: server.addr %q is used by projects %q and %q", ErrDuplicateProjectTopology, normalized, previous, project.Name)
			}
			for key, previous := range exact {
				if key.port == port {
					return fmt.Errorf("%w: server.addr %q is used by projects %q and %q", ErrDuplicateProjectTopology, normalized, previous, project.Name)
				}
			}
			wildcard[port] = project.Name
		} else {
			if previous, ok := wildcard[port]; ok {
				return fmt.Errorf("%w: server.addr %q is used by projects %q and %q", ErrDuplicateProjectTopology, normalized, previous, project.Name)
			}
			key := listenKey{host: host, port: port}
			if previous, ok := exact[key]; ok {
				return fmt.Errorf("%w: server.addr %q is used by projects %q and %q", ErrDuplicateProjectTopology, normalized, previous, project.Name)
			}
			exact[key] = project.Name
		}
		// Static process plugins keep their socket/token/lock in a
		// tenant+project-scoped directory. Two projects that resolve to the
		// same scope would share an orphanable child; refuse before any
		// runtime starts.
		tenant := strings.TrimSpace(project.Config.Config.Server.Tenant)
		if tenant == "" {
			tenant = "local"
		}
		home := project.Root
		if roots := project.Config.Config.Project.Roots; len(roots) > 0 {
			home = roots[0]
		}
		key := tenant + "\x00" + filepath.Clean(home)
		if previous, ok := pluginScope[key]; ok {
			return fmt.Errorf("%w: projects %q and %q share the plugin state scope %q; give each project its own tenant or plugin state directory",
				ErrDuplicateProjectTopology, previous, project.Name, key)
		}
		pluginScope[key] = project.Name

		identity := projectStorageIdentity(project.Config)
		if identity == "" {
			continue
		}
		if previous, ok := storage[identity]; ok {
			return fmt.Errorf("%w: storage identity for projects %q and %q is identical; give each project its own namespace", ErrDuplicateProjectTopology, previous, project.Name)
		}
		storage[identity] = project.Name
	}
	return nil
}

// projectStorageIdentity is a non-secret identity for a project's core
// storage. PostgreSQL uses a hash of the resolved DSN (two env names pointing
// at one database collide); SQLite is identified by its control mount. An
// unresolvable core returns "", which the caller treats as "not comparable"
// rather than as a collision with another project.
func projectStorageIdentity(project *deploymentconfig.Project) string {
	core, err := resolveCoreMount(project.Config, project.Secrets)
	if err != nil {
		return ""
	}
	if core.Backend == store.BackendSQLite {
		return "sqlite:" + core.Layout.Core()
	}
	return ""
}

func isDeterministicProjectError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errDeterministicProject) || errors.Is(err, ErrNotImplementedInBuild) ||
		errors.Is(err, store.ErrBackendUnsupported) || errors.Is(err, ErrModuleStorage) ||
		errors.Is(err, ErrBoardModuleConfig) || errors.Is(err, ErrSuperagentModuleConfig) {
		return true
	}
	var configErr *deploymentconfig.Error
	if errors.As(err, &configErr) {
		return true
	}
	var pathErr *deploymentconfig.PathError
	if errors.As(err, &pathErr) {
		return true
	}
	var secretErr *deploymentconfig.SecretError
	if errors.As(err, &secretErr) {
		return true
	}
	var assemblyErr *assembly.Error
	return errors.As(err, &assemblyErr)
}

// serveExitCode maps a serve failure to the process status. A deterministic
// configuration error uses childDeterministicExitCode so a supervising daemon
// can classify it without inspecting logs.
func serveExitCode(err error) int {
	if isDeterministicProjectError(err) {
		return childDeterministicExitCode
	}
	return 1
}

// preflightProjectOptions validates everything a project runtime reads before
// a store is opened. Both the in-process and isolated runners use it so an
// invalid DSN, assembly document, models document or missing secret is a
// deterministic failure rather than a restart loop.
func preflightProjectOptions(opts serveOptions) error {
	if err := rejectUnimplementedServeConfig(opts); err != nil {
		return err
	}
	if err := validateStaticPluginConfig(opts); err != nil {
		return fmt.Errorf("%w: static plugin: %v", errDeterministicProject, err)
	}
	if strings.TrimSpace(opts.DSN) == "" {
		return fmt.Errorf("%w: storage is not configured", errDeterministicProject)
	}
	if _, _, err := net.SplitHostPort(opts.Addr); err != nil {
		return fmt.Errorf("%w: server.addr %q is invalid", errDeterministicProject, opts.Addr)
	}
	if err := validateAuthBinding(opts.AuthMode, opts.Insecure, opts.Addr); err != nil {
		return fmt.Errorf("%w: %v", errDeterministicProject, err)
	}
	if opts.AuthMode == authModeRequired && opts.TenantID == uuid.Nil {
		return fmt.Errorf("%w: server.tenant is required for auth=required", errDeterministicProject)
	}
	if opts.AuthMode == authModeRequired {
		if _, err := ensureAuthSecret(opts.AuthMode, opts.Log); err != nil {
			return fmt.Errorf("%w: %v", errDeterministicProject, err)
		}
	} else if value, ok := os.LookupEnv("KEEL_SECRET_KEY"); ok && strings.TrimSpace(value) != "" {
		// An explicitly configured but malformed key is deterministic too.
		if _, err := ensureAuthSecret(opts.AuthMode, opts.Log); err != nil {
			return fmt.Errorf("%w: %v", errDeterministicProject, err)
		}
	}
	if path := strings.TrimSpace(opts.ConfigFile); path != "" {
		if _, err := configfile.Open(configfile.Options{Path: path}); err != nil {
			return fmt.Errorf("%w: assembly document: %v", errDeterministicProject, err)
		}
	}
	if path := strings.TrimSpace(opts.ModelsConfig); path != "" {
		if _, err := host.LoadModelsDocument(path); err != nil {
			return fmt.Errorf("%w: models document: %v", errDeterministicProject, err)
		}
	}
	// The kernel binds only SQLite: a PostgreSQL core is rejected as a
	// deterministic storage error (the loader already refuses core_mount=postgres;
	// this covers a programmatically built opts). No DSN value is echoed.
	if opts.Backend != "" && opts.Backend != store.BackendSQLite {
		return fmt.Errorf("%w: storage backend %q is not supported; the kernel binds only sqlite", errDeterministicProject, opts.Backend)
	}
	if lower := strings.ToLower(strings.TrimSpace(opts.DSN)); strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		return fmt.Errorf("%w: postgres cannot be the core mount; the kernel binds only sqlite", errDeterministicProject)
	}
	return nil
}

func daemonProjectName(project daemonProject) string {
	if project.Config != nil {
		if name := strings.TrimSpace(project.Config.Config.Project.Name); name != "" {
			return name
		}
	}
	if base := filepath.Base(project.Root); base != "" && base != "." && base != string(filepath.Separator) {
		return base
	}
	return "project"
}

// Run starts every project and blocks until ctx is cancelled. One project's
// failure is recorded and does not stop the others; restart policy decides
// whether that project is retried.
func (d *daemon) Run(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer d.closeRunners()

	var wg sync.WaitGroup
	for index := range d.projects {
		project := d.projects[index]
		if project.loadErr != nil {
			d.markFailed(index, project.loadErr)
			d.logger.Error("project config failed", "project", project.Name, "root", project.Root, "err", project.loadErr)
			continue
		}
		wg.Add(1)
		go func(index int, project daemonProject) {
			defer wg.Done()
			project.Ready = func() { d.markReady(index) }
			d.supervise(runCtx, index, project)
		}(index, project)
	}
	<-ctx.Done()
	cancel()
	wg.Wait()
	return nil
}

// Statuses returns a snapshot of per-project lifecycle state.
func (d *daemon) Statuses() []daemonProjectStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]daemonProjectStatus, len(d.statuses))
	copy(out, d.statuses)
	return out
}

func (d *daemon) supervise(ctx context.Context, index int, project daemonProject) {
	policy := d.global.Config.Daemon.Restart
	attempt := 0
	for {
		runner := d.runnerFor(project)
		d.markStarting(index)
		err := runner.Run(ctx, project)
		d.markStopped(index)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			if policy != deploymentconfig.RestartAlways {
				return
			}
			d.logger.Info("project runtime exited; restarting", "project", project.Name)
		} else {
			d.markFailure(index, err)
			d.logger.Error("project runtime failed", "project", project.Name, "err", err)
			if policy == deploymentconfig.RestartNever || isDeterministicProjectError(err) {
				d.markFailed(index, err)
				return
			}
		}
		attempt++
		d.markRestart(index)
		if !d.waitBackoff(ctx, attempt) {
			return
		}
	}
}

// waitBackoff uses capped exponential backoff so a crash loop cannot spin.
func (d *daemon) waitBackoff(ctx context.Context, attempt int) bool {
	delay := d.backoff
	for i := 1; i < attempt && delay < time.Minute; i++ {
		delay *= 2
	}
	if delay > time.Minute {
		delay = time.Minute
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// defaultRunner selects the in-process runtime unless the project asked for
// process isolation. Isolated runners are retained per project so the daemon
// owns one listener across child restarts.
func (d *daemon) defaultRunner(project daemonProject) ProjectRunner {
	if project.Isolate {
		d.runnerMu.Lock()
		defer d.runnerMu.Unlock()
		if d.runners == nil {
			d.runners = map[string]ProjectRunner{}
		}
		if runner, ok := d.runners[project.Root]; ok {
			return runner
		}
		runner := &childProjectRunner{
			globalPath: d.globalPath,
			logDir:     d.global.Config.Daemon.LogDir,
			executable: os.Executable,
			handoff:    &projectHandoff{},
			baseLogger: d.logger,
		}
		d.runners[project.Root] = runner
		return runner
	}
	return &inProcessProjectRunner{base: d.base}
}

// closeRunners releases daemon-owned project listeners after every supervised
// child has drained.
func (d *daemon) closeRunners() {
	d.runnerMu.Lock()
	runners := make([]ProjectRunner, 0, len(d.runners))
	for _, runner := range d.runners {
		runners = append(runners, runner)
	}
	d.runnerMu.Unlock()
	for _, runner := range runners {
		if child, ok := runner.(*childProjectRunner); ok && child.handoff != nil {
			child.handoff.close()
		}
	}
}

type inProcessProjectRunner struct {
	base serveOptions
}

// Run assembles the project in this process. Listener ownership and FD
// handoff are deliberately left to a later slice: each project binds its own
// configured address today.
func (r *inProcessProjectRunner) Run(ctx context.Context, project daemonProject) error {
	if project.Config == nil {
		return errors.New("project config is not loaded")
	}
	opts, err := applyProjectConfig(r.base, project.Config)
	if err != nil {
		return fmt.Errorf("%w: %v", errDeterministicProject, err)
	}
	if err := preflightProjectOptions(opts); err != nil {
		return err
	}
	opts.NoSignal = true
	opts.OnReady = project.Ready
	opts.Log = r.base.Log
	if opts.Log != nil {
		opts.Log = opts.Log.With("project", project.Name)
	} else {
		opts.Log = slog.Default().With("project", project.Name)
	}
	return runServe(ctx, opts)
}

const childDrainBudget = 5 * time.Second

// childWait is the single Wait observation shared by the readiness probe and
// the supervisor; Wait must be called exactly once.
type childWait struct {
	done chan struct{}
	err  error
}

type childProjectRunner struct {
	globalPath string
	logDir     string
	executable func() (string, error)
	// handoff is daemon-owned and persists across child attempts. A nil value
	// keeps the legacy child-binds path (tests, non-FD platforms).
	handoff    *projectHandoff
	baseLogger *slog.Logger
	// command and readiness are test seams. Production uses the keel serve
	// child command and TCP listener readiness.
	command   func(context.Context, string, daemonProject) *exec.Cmd
	readiness func(context.Context, daemonProject, *childWait) error
}

// Run launches the same `keel serve` single-project runtime as a supervised
// OS child. The daemon restarts it according to [daemon] restart. A stop sends
// SIGTERM to the child process group and only force-kills after the drain
// budget.
func (r *childProjectRunner) Run(ctx context.Context, project daemonProject) error {
	executable := r.executable
	if executable == nil {
		executable = os.Executable
	}
	path, err := executable()
	if err != nil {
		return fmt.Errorf("resolve keel executable: %w", err)
	}
	command := r.command
	if command == nil {
		command = func(ctx context.Context, path string, project daemonProject) *exec.Cmd {
			return exec.CommandContext(ctx, path, childServeArgs(r.globalPath, project.Root)...)
		}
	}
	cmd := command(ctx, path, project)
	// Preserve a test seam's environment additions; production commands leave
	// Env nil and inherit the daemon environment.
	cmd.Env = append(os.Environ(), cmd.Env...)
	var readyDir string
	if r.handoff != nil {
		control, err := r.handoff.ensure(projectListenAddress(project), listenerIDFor(project.Root), r.logger())
		if err != nil {
			return fmt.Errorf("claim project listener: %w", err)
		}
		if control != nil {
			dir, err := os.MkdirTemp("", "keel-ready-")
			if err != nil {
				return fmt.Errorf("create readiness directory: %w", err)
			}
			readyDir = dir
			project.ReadyFile = filepath.Join(dir, "ready")
			_ = os.Remove(project.ReadyFile)
			cmd.Env = append(cmd.Env, control.ChildEnv()...)
			cmd.Env = append(cmd.Env, serveReadyFileEnv+"="+project.ReadyFile)
		}
	}
	if readyDir != "" {
		defer os.RemoveAll(readyDir)
	}
	prepareChildProcess(cmd)
	cmd.Cancel = func() error { return terminateChild(cmd) }
	cmd.WaitDelay = childDrainBudget
	var logFile *os.File
	if logDir := strings.TrimSpace(r.logDir); logDir != "" {
		file, err := os.OpenFile(filepath.Join(logDir, safeLogName(project.Name)+".log"),
			os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return fmt.Errorf("open project log: %w", err)
		}
		logFile = file
		defer logFile.Close()
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	} else {
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start project child %s: %w", project.Name, err)
	}
	wait := &childWait{done: make(chan struct{})}
	go func() {
		wait.err = cmd.Wait()
		close(wait.done)
	}()
	readiness := r.readiness
	if readiness == nil {
		readiness = waitForProjectListener
	}
	if err := readiness(ctx, project, wait); err != nil {
		forceKillChild(cmd)
		<-wait.done
		return childRunError(project, err)
	}
	if project.Ready != nil {
		project.Ready()
	}
	<-wait.done
	err = wait.err
	if ctx.Err() != nil {
		forceKillChild(cmd)
		return ctx.Err()
	}
	if err != nil {
		return childRunError(project, err)
	}
	return nil
}

// childRunError classifies a child exit. Exit status 78 is the child serve's
// deterministic configuration failure and must not be restarted.
func childRunError(project daemonProject, err error) error {
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == childDeterministicExitCode {
		return fmt.Errorf("%w: child %s exited with a deterministic configuration error", errDeterministicProject, project.Name)
	}
	return fmt.Errorf("project child %s: %w", project.Name, err)
}

// waitForProjectListener waits until the child accepts TCP connections on the
// project address. A listener that is bound but not yet serving still counts:
// the daemon only needs to know the port was acquired.
func waitForProjectListener(ctx context.Context, project daemonProject, wait *childWait) error {
	if project.ReadyFile != "" {
		return waitForReadyFile(ctx, project.ReadyFile, wait)
	}
	addr := defaultServeAddr
	if project.Config != nil {
		if configured := strings.TrimSpace(project.Config.Config.Server.Addr); configured != "" {
			addr = configured
		}
	}
	normalized, err := normalizeListenAddress(addr)
	if err != nil {
		return err
	}
	host, port, err := net.SplitHostPort(normalized)
	if err != nil {
		return err
	}
	if host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	target := net.JoinHostPort(host, port)
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case <-wait.done:
			if wait.err == nil {
				return errors.New("child exited before the listener was ready")
			}
			return wait.err
		default:
		}
		conn, dialErr := net.DialTimeout("tcp", target, 100*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("listener %s did not become ready: %w", target, dialErr)
		}
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-wait.done:
			timer.Stop()
			if wait.err == nil {
				return errors.New("child exited before the listener was ready")
			}
			return wait.err
		case <-timer.C:
		}
	}
}

// waitForReadyFile waits for the child's post-runServe marker. A queued
// connection on the daemon-owned listener is not readiness.
func waitForReadyFile(ctx context.Context, path string, wait *childWait) error {
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return nil
		}
		select {
		case <-wait.done:
			if wait.err == nil {
				return errors.New("child exited before the readiness marker was written")
			}
			return wait.err
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("child readiness marker %s was not written", path)
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-wait.done:
			timer.Stop()
			if wait.err == nil {
				return errors.New("child exited before the readiness marker was written")
			}
			return wait.err
		case <-timer.C:
		}
	}
}

// childServeArgs is the child command line. The child reloads the same
// layered config; only the two config paths are passed.
func childServeArgs(globalPath, root string) []string {
	args := []string{"serve", "--project", root}
	if strings.TrimSpace(globalPath) != "" {
		args = append(args, "--config", globalPath)
	}
	return args
}

func (r *childProjectRunner) logger() *slog.Logger {
	if r != nil && r.baseLogger != nil {
		return r.baseLogger
	}
	return slog.Default()
}

func safeLogName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "project"
	}
	var builder strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			builder.WriteRune(r)
		default:
			builder.WriteRune('-')
		}
	}
	return builder.String()
}

func (d *daemon) markStarting(index int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.statuses[index].Starting = true
	d.statuses[index].Running = false
}

// markReady is called by the runner once the project listener is serving.
func (d *daemon) markReady(index int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.statuses[index].Starting = false
	d.statuses[index].Running = true
	d.statuses[index].LastError = ""
}

func (d *daemon) markStopped(index int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.statuses[index].Starting = false
	d.statuses[index].Running = false
}

func (d *daemon) markFailure(index int, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.statuses[index].LastError = err.Error()
}

func (d *daemon) markFailed(index int, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.statuses[index].Failed = true
	d.statuses[index].Starting = false
	d.statuses[index].Running = false
	d.statuses[index].LastError = err.Error()
}

func (d *daemon) markRestart(index int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.statuses[index].Restarts++
}

// runDaemonCmd hosts every project declared by the global config. The global
// config path is the only selectable input; the project list is explicit.
func runDaemonCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keel daemon", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "global deployment config (default $KEEL_HOME/config.toml or ~/.keel/config.toml)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := rejectLegacyModuleEnv(os.Environ()); err != nil {
		fmt.Fprintf(stderr, "keel daemon: %v\n", err)
		return 1
	}
	// Release binaries embed the web client; extract it once for daemon-served
	// projects without triggering a PostgreSQL download (they use their
	// configured DSNs).
	if _, err := ensureWebRuntime(stderr); err != nil {
		fmt.Fprintf(stderr, "keel daemon: web runtime: %v\n", err)
		return 1
	}
	log := slog.New(logsafe.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	global, err := deploymentconfig.LoadGlobal(*configPath, deploymentconfig.WithEnv(os.LookupEnv))
	if err != nil {
		fmt.Fprintf(stderr, "keel daemon: %v\n", err)
		return 1
	}
	d, err := newDaemon(daemonOptions{Global: global, LookupEnv: os.LookupEnv, Logger: log})
	if err != nil {
		fmt.Fprintf(stderr, "keel daemon: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("keel daemon started", "config", global.Path, "projects", len(d.projects),
		"restart", string(global.Config.Daemon.Restart), "log_dir", global.Config.Daemon.LogDir)
	if err := d.Run(ctx); err != nil {
		log.Error("keel daemon failed", "err", err)
		return 1
	}
	log.Info("keel daemon stopped")
	return 0
}
