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

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/store"
)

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

	mu sync.Mutex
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
		backoff = time.Second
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
				preflightErr = rejectUnimplementedServeConfig(opts)
			}
			if preflightErr == nil && project.Isolate {
				switch {
				case strings.TrimSpace(opts.DSN) == "":
					preflightErr = fmt.Errorf("%w: storage is not configured", errDeterministicProject)
				case opts.Backend == store.BackendSQLite:
					preflightErr = fmt.Errorf("serve storage backend: %w", store.ErrBackendUnsupported)
				case opts.AuthMode == authModeRequired && opts.TenantID == uuid.Nil:
					preflightErr = fmt.Errorf("%w: server.tenant is required for auth=required", errDeterministicProject)
				default:
					preflightErr = validateAuthBinding(opts.AuthMode, opts.Insecure, opts.Addr)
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
func (d *daemon) preflight() error {
	addrs := map[string]string{}
	storage := map[string]string{}
	for _, project := range d.projects {
		if project.Config == nil {
			continue
		}
		addr := strings.TrimSpace(project.Config.Config.Server.Addr)
		if addr == "" {
			addr = defaultServeAddr
		}
		if previous, ok := addrs[addr]; ok {
			return fmt.Errorf("%w: server.addr %q is used by projects %q and %q", ErrDuplicateProjectTopology, addr, previous, project.Name)
		}
		addrs[addr] = project.Name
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
// storage. The env name (not the DSN value) identifies a PostgreSQL source.
func projectStorageIdentity(project *deploymentconfig.Project) string {
	storage := project.Config.Storage
	switch storage.Backend {
	case deploymentconfig.StorageSQLite:
		return "sqlite:" + storage.SQLiteControl + "|" + storage.SQLiteTenants
	case deploymentconfig.StoragePostgres:
		if storage.DSNEnv != "" {
			return "postgres-env:" + storage.DSNEnv
		}
	}
	return ""
}

func isDeterministicProjectError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errDeterministicProject) || errors.Is(err, ErrNotImplementedInBuild) ||
		errors.Is(err, store.ErrBackendUnsupported) {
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
	return errors.As(err, &secretErr)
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
// process isolation.
func (d *daemon) defaultRunner(project daemonProject) ProjectRunner {
	if project.Isolate {
		return &childProjectRunner{
			globalPath: d.globalPath,
			logDir:     d.global.Config.Daemon.LogDir,
			executable: os.Executable,
		}
	}
	return &inProcessProjectRunner{base: d.base}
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

type childProjectRunner struct {
	globalPath string
	logDir     string
	executable func() (string, error)
	// command and readiness are test seams. Production uses the keel serve
	// child command and TCP listener readiness.
	command   func(context.Context, string, daemonProject) *exec.Cmd
	readiness func(context.Context, daemonProject) error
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
	cmd.Env = os.Environ()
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
	readiness := r.readiness
	if readiness == nil {
		readiness = waitForProjectListener
	}
	if err := readiness(ctx, project); err != nil {
		forceKillChild(cmd)
		_ = cmd.Wait()
		return fmt.Errorf("project child %s readiness: %w", project.Name, err)
	}
	if project.Ready != nil {
		project.Ready()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		forceKillChild(cmd)
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("project child %s: %w", project.Name, err)
	}
	return nil
}

// waitForProjectListener waits until the child accepts TCP connections on the
// project address. A listener that is bound but not yet serving still counts:
// the daemon only needs to know the port was acquired.
func waitForProjectListener(ctx context.Context, project daemonProject) error {
	addr := defaultServeAddr
	if project.Config != nil {
		if configured := strings.TrimSpace(project.Config.Config.Server.Addr); configured != "" {
			addr = configured
		}
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	target := net.JoinHostPort(host, port)
	deadline := time.Now().Add(5 * time.Second)
	for {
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
