package bashbridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ewhauser/gbash"
	gbfs "github.com/ewhauser/gbash/fs"
	"github.com/ewhauser/gbash/policy"
)

// Default gbash capture limits. gbash keeps its own bounded copy of stdout for
// ExecutionResult.Stdout; the streaming writer is the only path that sees the
// full output (GBASH-CONTRACT §6.3). 64KiB is enough for diagnostics and small
// enough that a 200MB command never makes gbash retain 1MiB x2 per execution.
const (
	DefaultCaptureBytes = 64 << 10
	DefaultMaxFileBytes = 8 << 20
)

// Config configures a Bridge. All fields are optional.
type Config struct {
	// Workspace supplies the writable workspace. Nil uses TempDirWorkspace.
	Workspace Workspace
	// Commands are extra sandbox commands (registry injection).
	Commands []Command
	// BaseEnv is merged into every execution before request env overrides.
	BaseEnv map[string]string
	// MaxStdoutCapture / MaxStderrCapture bound gbash's own capture buffer.
	// Non-positive values use DefaultCaptureBytes.
	MaxStdoutCapture int64
	MaxStderrCapture int64
	// MaxFileBytes bounds a single file read inside the sandbox. Non-positive
	// keeps gbash's default (8MiB); policy.Unlimited would disable DoS
	// protection and is deliberately not offered.
	MaxFileBytes int64
	// HeadLimit / TailLimit bound the retained output window per stream.
	HeadLimit int
	TailLimit int
}

// Bridge builds isolated sandbox sessions. It is stateless after New and safe
// for concurrent use.
type Bridge struct {
	workspace Workspace
	commands  []Command
	baseEnv   map[string]string
	policy    *policy.Static
	workDir   string
	head      int
	tail      int
}

// New builds a Bridge. It does not execute anything or touch the database.
func New(cfg Config) *Bridge {
	workspace := cfg.Workspace
	if workspace == nil {
		workspace = TempDirWorkspace{}
	}
	captureOut := cfg.MaxStdoutCapture
	if captureOut <= 0 {
		captureOut = DefaultCaptureBytes
	}
	captureErr := cfg.MaxStderrCapture
	if captureErr <= 0 {
		captureErr = DefaultCaptureBytes
	}
	maxFile := cfg.MaxFileBytes
	if maxFile <= 0 {
		maxFile = DefaultMaxFileBytes
	}
	// Limits are fixed, never Unlimited: gbash is not a hardened sandbox and
	// the runtime must keep its DoS floors (GBASH-CONTRACT R2/R9).
	limits := policy.Limits{
		MaxStdoutBytes:         captureOut,
		MaxStderrBytes:         captureErr,
		MaxFileBytes:           maxFile,
		MaxCommandCount:        10000,
		MaxLoopIterations:      10000,
		MaxGlobOperations:      100000,
		MaxBraceExpansionWords: 100000,
		MaxSubstitutionDepth:   50,
		MaxFunctionDepth:       1000,
	}
	head := cfg.HeadLimit
	if head <= 0 {
		head = DefaultHeadLimit
	}
	tail := cfg.TailLimit
	if tail <= 0 {
		tail = DefaultTailLimit
	}
	return &Bridge{
		workspace: workspace,
		commands:  append([]Command(nil), cfg.Commands...),
		baseEnv:   copyEnv(cfg.BaseEnv),
		policy: policy.NewStatic(&policy.Config{
			Limits:      limits,
			SymlinkMode: policy.SymlinkDeny,
		}),
		workDir: DefaultMountPoint,
		head:    head,
		tail:    tail,
	}
}

// HeadLimit / TailLimit expose the configured output window to the caller.
func (b *Bridge) HeadLimit() int { return b.head }
func (b *Bridge) TailLimit() int { return b.tail }

// NewBounded builds a Bounded configured with this bridge's window.
func (b *Bridge) NewBounded() *Bounded { return NewBounded(b.head, b.tail) }

// Session is one isolated gbash sandbox: one gbash Session, one workspace
// mount, one command registry. A tool call or a background job owns exactly one
// Session and closes it when done.
type Session struct {
	bridge  *Bridge
	runtime *gbash.Runtime
	session *gbash.Session
	mount   Mount
	workDir string
	// baseEnv is the bridge + session base environment merged into every
	// execution (request env overrides it).
	baseEnv map[string]string
	// ctx is the provisioning context. Close uses it (detached from its
	// cancellation) as the default settlement context, so a killed run still
	// settles the writes it produced.
	ctx context.Context
	// executed reports that Run was entered at least once, so Close knows the
	// mount may hold the run's changes (a session that never ran has nothing to
	// settle).
	executed bool
	// cwdTracker records the shell working directory observed from gbash's
	// call.expanded trace event for each goroutine. The policy hook needs the
	// shell cwd to resolve relative slash resolution targets before gbash stats
	// them (the hook's context has no public cwd accessor).
	cwdTracker *commandCwdTracker

	closeOnce sync.Once
	closeErr  error
}

// NewSession provisions a sandbox session with the bridge defaults: the
// workspace mount, the full registry, network disabled, the default virtual
// host ($$ == 1) and only the registry's commands; host binaries are
// unreachable by construction.
func (b *Bridge) NewSession(ctx context.Context) (*Session, error) {
	return b.NewSessionWithOptions(ctx, SessionOptions{})
}

// WorkDir returns the session's default working directory (the mount point).
func (s *Session) WorkDir() string { return s.workDir }

// Run executes one script in this session. It blocks until the script ends or
// ctx is canceled; there is no internal timeout.
type RunSpec struct {
	Command string
	// WorkDir is a sandbox path. Empty uses the workspace mount point.
	WorkDir string
	// Env is merged over the runtime base environment.
	Env    map[string]string
	Stdout io.Writer
	Stderr io.Writer
}

// Result is the terminal fact of one execution. TimedOut is always false: the
// bridge never sets ExecutionRequest.Timeout, so gbash cannot report its own
// timeout. A canceled ctx yields ExitCode 130 and ControlStderr
// "execution canceled", exactly like upstream.
type Result struct {
	ExitCode      int
	ShellExited   bool
	ControlStderr string
	TimedOut      bool
	Duration      time.Duration
	StartedAt     time.Time
	FinishedAt    time.Time
}

// Run executes spec in the session.
func (s *Session) Run(ctx context.Context, spec RunSpec) (Result, error) {
	if s.session == nil {
		return Result{}, errors.New("bashbridge: session is closed")
	}
	if strings.TrimSpace(spec.Command) == "" {
		return Result{}, errors.New("bashbridge: command is empty")
	}
	workDir := strings.TrimSpace(spec.WorkDir)
	if workDir == "" {
		workDir = s.workDir
	} else if !strings.HasPrefix(workDir, "/") {
		return Result{}, fmt.Errorf("bashbridge: workdir %q is not an absolute sandbox path", workDir)
	} else {
		workDir = path.Clean(workDir)
	}
	stdout := spec.Stdout
	if stdout == nil {
		stdout = io.Discard
	}
	stderr := spec.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	// Recorded before Exec: a canceled or failed execution may still have
	// written files, so Close must settle them.
	s.executed = true
	// Resolution truthfulness checks the actual gbash command stub file, not a
	// static PATH directory list: gbash installs stubs at session init for its
	// base PATH and re-lays them out for every Exec (including nested subexec
	// and relative/root PATH spellings). The probe reads the live session
	// filesystem, so every layout gbash performs is visible to the policy hook.
	stubFS := s.session.FileSystem()
	ctx = withCommandStubProbe(ctx, func(probeCtx context.Context, target string) bool {
		return isVirtualCommandStubFile(probeCtx, stubFS, target)
	})
	ctx = withCommandCwdTracker(ctx, s.cwdTracker)
	res, err := s.session.Exec(ctx, &gbash.ExecutionRequest{
		Name:         "keel-bash",
		Script:       spec.Command,
		WorkDir:      workDir,
		Env:          copyEnv(spec.Env),
		Stdout:       stdout,
		Stderr:       stderr,
		ShellVariant: gbash.ShellVariantBash,
	})
	if err != nil {
		return Result{}, fmt.Errorf("bashbridge: exec: %w", err)
	}
	return Result{
		ExitCode:      res.ExitCode,
		ShellExited:   res.ShellExited,
		ControlStderr: res.ControlStderr,
		TimedOut:      res.TimedOut,
		Duration:      res.Duration,
		StartedAt:     res.StartedAt,
		FinishedAt:    res.FinishedAt,
	}, nil
}

// Close settles the run's workspace changes (Mount.Finish) and releases the
// mount resources. gbash sessions need no explicit close; the mounted backend
// is the only resource with a lifetime.
//
// The settlement runs on a context detached from the run: a canceled or
// timed-out run may still have written files, and those writes are part of its
// terminal facts. Callers with a teardown deadline use CloseContext instead.
func (s *Session) Close() error {
	settleCtx := context.Background()
	if s.ctx != nil {
		settleCtx = context.WithoutCancel(s.ctx)
	}
	return s.CloseContext(settleCtx)
}

// CloseContext settles the run's workspace changes on ctx. A harness shutdown
// passes its teardown deadline here so a blocked upload/capture cannot outlive
// the exit budget and force the host's os.Exit before the store closes.
func (s *Session) CloseContext(ctx context.Context) error {
	s.closeOnce.Do(func() {
		s.session = nil
		if ctx == nil {
			ctx = context.Background()
		}
		var finishErr error
		if s.executed && s.mount.Finish != nil {
			finishErr = s.mount.Finish(ctx)
		}
		var cleanupErr error
		if s.mount.Cleanup != nil {
			cleanupErr = s.mount.Cleanup()
		}
		s.closeErr = errors.Join(finishErr, cleanupErr)
	})
	return s.closeErr
}

// commandStubProbeKey is the context key carrying the session's command-stub
// probe. The probe reads the live sandbox filesystem (via gbash's session
// filesystem) and reports whether a target path is a gbash virtual command
// stub (the signature gbash itself uses to recognize a command stub).
type commandStubProbeKey struct{}

func withCommandStubProbe(ctx context.Context, probe func(context.Context, string) bool) context.Context {
	return context.WithValue(ctx, commandStubProbeKey{}, probe)
}

// IsVirtualCommandStub reports whether target is a gbash virtual command stub
// in the session attached to ctx. It is false when no session probe is present.
func IsVirtualCommandStub(ctx context.Context, target string) bool {
	probe, ok := ctx.Value(commandStubProbeKey{}).(func(context.Context, string) bool)
	if !ok || probe == nil {
		return false
	}
	return probe(ctx, target)
}

// commandCwdTracker records the shell working directory per goroutine from
// gbash's call.expanded trace events (synchronous, before the builtin policy
// gate for that command). It lets the policy hook resolve relative slash
// resolution targets against the real shell cwd without a public gbash cwd
// accessor. Entries are bounded by goroutines that executed a command in this
// session and replaced at each command event; the tracker is dropped with the
// session.
type commandCwdTracker struct {
	mu          sync.Mutex
	byGoroutine map[uint64]string
}

func newCommandCwdTracker() *commandCwdTracker {
	return &commandCwdTracker{byGoroutine: make(map[uint64]string)}
}

func (t *commandCwdTracker) record(dir string) {
	if t == nil || strings.TrimSpace(dir) == "" {
		return
	}
	t.mu.Lock()
	if t.byGoroutine == nil {
		t.byGoroutine = make(map[uint64]string)
	}
	t.byGoroutine[runtimeGoroutineID()] = dir
	t.mu.Unlock()
}

func (t *commandCwdTracker) current() (string, bool) {
	if t == nil {
		return "", false
	}
	t.mu.Lock()
	dir, ok := t.byGoroutine[runtimeGoroutineID()]
	t.mu.Unlock()
	return dir, ok && dir != ""
}

func runtimeGoroutineID() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	text := strings.TrimPrefix(string(buf[:n]), "goroutine ")
	if index := strings.IndexByte(text, ' '); index > 0 {
		if id, err := strconv.ParseUint(text[:index], 10, 64); err == nil {
			return id
		}
	}
	return 0
}

// commandCwdKey is the context key carrying the session cwd tracker.
type commandCwdKey struct{}

func withCommandCwdTracker(ctx context.Context, tracker *commandCwdTracker) context.Context {
	if tracker == nil {
		return ctx
	}
	return context.WithValue(ctx, commandCwdKey{}, tracker)
}

// CurrentDirFromContext returns the shell working directory of the command
// being dispatched on the current goroutine, when the session tracks it.
func CurrentDirFromContext(ctx context.Context) (string, bool) {
	tracker, _ := ctx.Value(commandCwdKey{}).(*commandCwdTracker)
	if tracker == nil {
		return "", false
	}
	return tracker.current()
}

// The gbash virtual command stub signature (mirrors gbash's own resolution).
// gbash writes "# gbash virtual command stub: <name>\n" into each stub file.
const (
	virtualCommandStubPrefix   = "# gbash virtual command stub: "
	maxVirtualCommandStubBytes = 256
)

// stubProbeTimeout bounds one resolution-stub probe (Stat + Open + bounded
// read + handle validation). A regular file read finishes in microseconds; the
// bound keeps a concurrent rename that swaps the path to a FIFO or device from
// blocking the shell's resolution builtin indefinitely (gbash's FIFO handles
// wake their reads when the context passed to Open is done).
const stubProbeTimeout = 200 * time.Millisecond

// isVirtualCommandStubFile reads a bounded prefix of target from the live
// session filesystem and reports whether it is a gbash command stub for that
// basename. Only executable regular files count: gbash's own command lookup
// requires the executable bit on platforms with executable semantics
// (isExecutableCommandFile). The probe stats before opening so a FIFO, device
// or directory is normally never opened, re-validates the opened handle's mode
// after Open (a rename between Stat and Open can swap in a non-regular file),
// and runs the whole probe under a short timeout so even a swap that slips
// between the open and read cannot block resolution; on timeout, error or
// non-stub content it reports false (not a stub).
func isVirtualCommandStubFile(ctx context.Context, fsys gbfs.FileSystem, target string) bool {
	if fsys == nil {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, stubProbeTimeout)
	defer cancel()
	info, err := fsys.Stat(probeCtx, target)
	if err != nil || info == nil || !info.Mode().IsRegular() {
		return false
	}
	if requiresExecutableBit() && info.Mode()&0o111 == 0 {
		return false
	}
	file, err := fsys.Open(probeCtx, target)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	// Re-validate the opened handle before reading: another writer can replace
	// the path between Stat and Open; a named pipe/dir/device handle must not
	// be read. Some FS handle Stats re-stat the path, so this is a best-effort
	// second check; the timeout below is the backstop.
	if opened, statErr := file.Stat(); statErr != nil || opened == nil || !opened.Mode().IsRegular() {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(file, maxVirtualCommandStubBytes+1))
	if err != nil || len(data) > maxVirtualCommandStubBytes {
		return false
	}
	name, ok := strings.CutPrefix(strings.TrimSpace(string(data)), virtualCommandStubPrefix)
	if !ok {
		return false
	}
	name = strings.TrimSpace(name)
	return name != "" && !strings.ContainsAny(name, "/ \t\r\n") && name == path.Base(target)
}

// requiresExecutableBit matches gbash's PlatformDefaults: only OSWindows
// disables the executable-bit requirement on a command file.
func requiresExecutableBit() bool {
	return runtime.GOOS != "windows"
}

func copyEnv(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for key, value := range src {
		out[key] = value
	}
	return out
}
