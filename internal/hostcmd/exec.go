package hostcmd

// Host process execution (change keel-bash-host-exec, #621; Slice S2, task
// 2.3). This file is the only place outside internal/sandbox that starts a
// host process for session bash.
//
// The contract:
//
//   - resolution/containment is re-checked at EVERY start through the shared
//     Resolver (a binary swapped for a symlink after session build is refused);
//   - the child environment is constructed, never inherited (PATH = host
//     executable roots, scratch HOME/TMPDIR, loader/shell variables stripped);
//   - the child runs in its own Unix process group and cancellation kills the
//     whole group (no surviving grandchildren); a foreground timeout never
//     reaches this package as a cancellation because keel's timeout-to-job
//     contract keeps the job context alive (only explicit kill/cancel cancels);
//   - output is bounded by a per-stream byte cap: overflow is truncated and
//     flagged, never used to kill the process;
//   - exit status, cancellation (130), duration and forced/truncation are
//     audited through a host-path-free sink (tenant-safe) plus an optional
//     operator sink that may carry the absolute host path;
//   - the session workspace is materialized into a short-lived host temp root
//     and reconciled back after the process ends (materialize.go).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// ErrCode additions for execution and materialization.
const (
	// CodeWorkspaceMaterializeFailed means the session workspace could not be
	// materialized, reconciled, or cleaned up safely (design §4.4).
	CodeWorkspaceMaterializeFailed ErrCode = "workspace_materialize_failed"
	// CodeLaunchFailed means the executable could not be started (exec error).
	CodeLaunchFailed ErrCode = "launch_failed"
)

// DefaultMaxOutputBytes bounds one output stream of a host command. Overflow is
// truncated and flagged; it never kills the process (design §4.4).
const DefaultMaxOutputBytes int64 = 64 << 20

// AuditContext is the attribution carried into audit events. All fields are
// tenant-safe identifiers; no path or ENV value travels here.
type AuditContext struct {
	TenantID  string
	SessionID string
	JobID     string
	CallID    string
	// Command is the command basename the session typed.
	Command string
	// Resolved is the resolved command identity after alias resolution.
	Resolved string
	// ScopeKind/ScopeID name the policy subject that produced the decision
	// ("deployment" when the deployment default decided).
	ScopeKind string
	ScopeID   string
	// Rule is the matched rule description (name/pattern), never a host path.
	Rule string
	// Mode is the effective decision mode (allow|deny|guardian).
	Mode string
}

// AuditEvent is one tenant-safe `session.host_command` event. It never carries
// an absolute host path or an ENV value (design §6.7).
type AuditEvent struct {
	Event     string
	ExitCode  int
	Duration  time.Duration
	Canceled  bool
	TimedOut  bool
	Truncated bool
	Error     string
	AuditContext
}

// OperatorAuditEvent is the operator-log companion: it may carry the absolute
// host executable path and nothing else that is secret.
type OperatorAuditEvent struct {
	Event     string
	Command   string
	Resolved  string
	HostPath  string
	ExitCode  int
	Duration  time.Duration
	Canceled  bool
	Truncated bool
	Error     string
	TenantID  string
	SessionID string
	JobID     string
	CallID    string
}

// RunnerOptions configures a Runner.
type RunnerOptions struct {
	// Resolver is the deployment containment context (roots + forbidden roots).
	Resolver Resolver
	// ScratchRoot is the parent directory of per-command temp roots. Empty uses
	// os.TempDir().
	ScratchRoot string
	// MaxOutputBytes caps one stream; non-positive uses DefaultMaxOutputBytes.
	MaxOutputBytes int64
	// Audit receives tenant-safe events. Nil drops them.
	Audit func(AuditEvent)
	// OperatorAudit receives the operator-only companion carrying the host path.
	// Nil drops it.
	OperatorAudit func(OperatorAuditEvent)
}

// Runner executes host commands for session bash. It is safe for concurrent
// use: each Run owns its temp root and process group.
type Runner struct {
	resolver       Resolver
	scratchRoot    string
	maxOutputBytes int64
	audit          func(AuditEvent)
	operatorAudit  func(OperatorAuditEvent)
}

// NewRunner builds a Runner.
func NewRunner(opts RunnerOptions) *Runner {
	scratch := strings.TrimSpace(opts.ScratchRoot)
	if scratch == "" {
		scratch = os.TempDir()
	}
	maxOutput := opts.MaxOutputBytes
	if maxOutput <= 0 {
		maxOutput = DefaultMaxOutputBytes
	}
	return &Runner{
		resolver:       opts.Resolver,
		scratchRoot:    scratch,
		maxOutputBytes: maxOutput,
		audit:          opts.Audit,
		operatorAudit:  opts.OperatorAudit,
	}
}

// Resolver returns a copy of the runner's resolver.
func (r *Runner) Resolver() Resolver { return r.resolver }

// ExecRequest is one host command invocation from a session bash wrapper.
type ExecRequest struct {
	// Command is the command basename the session typed (audit + PATH lookup).
	Command string
	// ResolvedIdentity is the identity after alias resolution (audit). Empty
	// uses Command.
	ResolvedIdentity string
	// Executable is an explicit rule `executable` mapping. Empty resolves
	// Command from the deployment host executable roots.
	Executable string
	// Args are the arguments after argv[0] as the shell expanded them.
	Args []string
	// SandboxCwd is the shell's working directory (a sandbox path). Only paths
	// at or below /workspace map into the materialized root; anything else
	// runs in the materialized workspace root (documented boundary).
	SandboxCwd string
	// Env is the shell environment (filtered: loader/shell/blocked keys are
	// removed; PATH/HOME/TMPDIR/PWD are always overwritten).
	Env map[string]string
	// Stdin/Stdout/Stderr are the invocation streams. Output past MaxOutputBytes
	// is dropped and flagged.
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Workspace is the session filesystem the workspace is materialized from
	// and reconciled into. Nil skips materialization (a temp scratch cwd only).
	Workspace WorkspaceFS
	// Audit is the attribution for the audit events.
	Audit AuditContext
}

// ExecResult is the terminal fact of one host process run. TimedOut is
// reserved for a per-command timeout, which this runner never knows: a
// foreground tool timeout does not kill the command (it moves to a background
// job, whose job/run row carries the timeout fact), so TimedOut stays false on
// session.host_command events.
type ExecResult struct {
	ExitCode  int
	Duration  time.Duration
	Canceled  bool
	TimedOut  bool
	Truncated bool
	// LaunchError is non-empty when the process could not start (the shell
	// should surface it as a diagnostic with ExitCode).
	LaunchError string
}

// Run executes one host command. A returned error is a typed *Error: the
// process never started (unsupported platform, containment refusal, workspace
// materialization/cleanup failure). A started process returns ExecResult (with
// its exit code, including cancellation 130).
func (r *Runner) Run(ctx context.Context, req ExecRequest) (ExecResult, error) {
	if r == nil {
		return ExecResult{}, errorf(CodeInvalid, "no host command runner is configured")
	}
	if !Supported() {
		return ExecResult{}, errorf(CodeUnsupported, "host commands are unsupported on this platform")
	}
	command := strings.TrimSpace(req.Command)
	if command == "" {
		return ExecResult{}, errorf(CodeInvalid, "a host command needs a command name")
	}
	identity := strings.TrimSpace(req.ResolvedIdentity)
	if identity == "" {
		identity = command
	}
	if req.Audit.Command == "" {
		req.Audit.Command = command
	}
	if req.Audit.Resolved == "" {
		req.Audit.Resolved = identity
	}
	req.Audit.Command = command
	req.Audit.Resolved = identity
	executable, err := r.resolveExecutable(req)
	if err != nil {
		return ExecResult{}, err
	}
	if err := validateWorkspaceArgs(req.Args); err != nil {
		return ExecResult{}, err
	}

	started := time.Now()
	var materialized *MaterializedWorkspace
	if req.Workspace != nil {
		materialized, err = MaterializeWorkspace(ctx, req.Workspace, DefaultMaterializedPrefix, r.scratchRoot)
		if err != nil {
			return ExecResult{}, err
		}
	}
	cwd := req.SandboxCwd
	scratchDir := ""
	workspaceDir := ""
	nullScratch := ""
	if materialized != nil {
		workspaceDir = materialized.WorkspaceDir()
		scratchDir = materialized.ScratchDir()
		cwd = materialized.HostPath(req.SandboxCwd)
	} else {
		// No workspace: still give the process an isolated scratch cwd and HOME.
		scratch, scratchErr := os.MkdirTemp(r.scratchRoot, "keel-hostcmd-null-*")
		if scratchErr != nil {
			return ExecResult{}, errorf(CodeWorkspaceMaterializeFailed, "host scratch root: %v", scratchErr)
		}
		nullScratch = scratch
		workspaceDir = scratch
		scratchDir = scratch
		cwd = scratch
	}
	if cwd == "" {
		cwd = workspaceDir
	}
	if info, statErr := os.Stat(cwd); statErr != nil || !info.IsDir() {
		cwd = workspaceDir
	}
	args := translateWorkspaceArgs(req.Args, materialized)
	env := r.commandEnv(req.Env, scratchDir, cwd)

	boundedOut := newLimitedWriter(req.Stdout, r.maxOutputBytes)
	boundedErr := newLimitedWriter(req.Stderr, r.maxOutputBytes)
	exitCode, canceled, launchErr := r.runProcess(ctx, executable, args, cwd, env, req.Stdin, boundedOut, boundedErr)
	duration := time.Since(started)
	truncated := boundedOut.truncated.Load() || boundedErr.truncated.Load()

	reconcileCtx := context.WithoutCancel(ctx)
	var reconcileErr error
	if materialized != nil {
		reconcileErr = materialized.Reconcile(reconcileCtx, req.Workspace)
	}
	// Temp-root cleanup fails closed (design §4.4): a cleanup failure is a
	// typed workspace_materialize_failed, never silently discarded. The cleanup
	// runs after reconciliation on every path because there is no early return
	// between MaterializeWorkspace and here.
	var cleanupErr error
	if materialized != nil {
		cleanupErr = materialized.Cleanup()
	} else if nullScratch != "" {
		if removeErr := removeTempRoot(nullScratch); removeErr != nil {
			cleanupErr = errorf(CodeWorkspaceMaterializeFailed, "remove host scratch root: %v", removeErr)
		}
	}
	result := ExecResult{
		ExitCode:    exitCode,
		Duration:    duration,
		Canceled:    canceled,
		Truncated:   truncated,
		LaunchError: launchErr,
	}
	// Tenant audit error vocabulary is codes only: no absolute host path and no
	// OS error text (which embeds paths) may reach a tenant-facing projection.
	auditErr := ""
	switch {
	case reconcileErr != nil:
		auditErr = string(CodeWorkspaceMaterializeFailed)
	case cleanupErr != nil:
		auditErr = string(CodeWorkspaceMaterializeFailed)
	case launchErr != "":
		auditErr = string(CodeLaunchFailed)
	}
	r.emitAudit(req.Audit, executable, result, auditErr)
	if reconcileErr != nil {
		return result, reconcileErr
	}
	if cleanupErr != nil {
		return result, cleanupErr
	}
	return result, nil
}

// resolveExecutable re-checks containment at every start. An explicit mapping
// (rule `executable`) is validated as an explicit path; a PATH name is resolved
// fresh from the deployment roots.
func (r *Runner) resolveExecutable(req ExecRequest) (string, error) {
	if explicit := strings.TrimSpace(req.Executable); explicit != "" {
		return r.resolver.ResolveExecutable(explicit)
	}
	return r.resolver.ResolveCommand(req.Command)
}

// runProcess launches the executable in its own process group. The caller owns
// the writers (bounded wrappers) and the env.
func (r *Runner) runProcess(ctx context.Context, executable string, args []string, dir string, env []string, stdin io.Reader, stdout, stderr io.Writer) (code int, canceled bool, launchErr string) {
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	configureProcessGroup(cmd)
	runErr := cmd.Run()
	if runErr == nil {
		return 0, false, ""
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		// Cancellation (explicit kill, session delete, harness shutdown) kills
		// the whole process group and maps to shell exit 130.
		return 130, true, ""
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		if status := exitErr.ExitCode(); status >= 0 {
			return status, false, ""
		}
		return 128, false, ""
	}
	if errors.Is(runErr, exec.ErrWaitDelay) && cmd.ProcessState != nil {
		// The command itself exited; a descendant (for example a daemonizing
		// background child) kept the stdout/stderr pipes open past WaitDelay.
		// That is a completed process with its real exit status, not a launch
		// failure. The descendant is not killed here: it is only in the same
		// process group until the leader exits; cancellation kills the group
		// while the leader is alive.
		if status := cmd.ProcessState.ExitCode(); status >= 0 {
			return status, false, ""
		}
		return 128, false, ""
	}
	// The tenant-facing launch diagnostic stays path-free; the operator audit
	// carries the resolved executable path separately.
	return 126, false, "the host command could not be started"
}

// commandEnv builds the child environment. The host process never inherits the
// keel process environment: PATH is the deployment's host executable roots,
// HOME/TMPDIR are the throwaway scratch dir, and loader/shell variables are
// stripped so a script cannot inject a host preload (mirrors
// internal/sandbox/hostexec.go hostEnvBlocked without importing sandbox).
func (r *Runner) commandEnv(shellEnv map[string]string, scratch, cwd string) []string {
	values := make(map[string]string, len(shellEnv)+4)
	for key, value := range shellEnv {
		if hostEnvBlocked(key) {
			continue
		}
		values[key] = value
	}
	values["PATH"] = strings.Join(r.resolver.HostExecutableRoots(), string(os.PathListSeparator))
	values["HOME"] = scratch
	values["TMPDIR"] = scratch
	values["PWD"] = cwd
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, key+"="+values[key])
	}
	return out
}

// blockedHostEnv is the loader/shell variable blocklist shared with the
// sandbox plane's host command env. A shell-local export of any of these never
// reaches a host process.
var blockedHostEnv = map[string]bool{
	"PATH": true, "HOME": true, "TMPDIR": true, "PWD": true, "OLDPWD": true,
	"SHELL": true, "IFS": true, "BASH_ENV": true, "ENV": true,
	"SHELLOPTS": true, "BASHOPTS": true, "PS4": true, "CDPATH": true,
	"GLOBIGNORE": true, "PROMPT_COMMAND": true, "LD_PRELOAD": true,
	"LD_LIBRARY_PATH": true, "DYLD_INSERT_LIBRARIES": true, "DYLD_LIBRARY_PATH": true,
}

func hostEnvBlocked(key string) bool {
	if blockedHostEnv[key] {
		return true
	}
	return strings.HasPrefix(key, "LD_") || strings.HasPrefix(key, "DYLD_")
}

// limitedWriter caps one stream at limit bytes. Past the cap writes succeed
// with the full len(p) reported (so the child never sees EPIPE and never gets
// killed) while the excess is dropped and Truncated is flagged.
type limitedWriter struct {
	writer    io.Writer
	limit     int64
	written   atomic.Int64
	truncated atomic.Bool
}

func newLimitedWriter(w io.Writer, limit int64) *limitedWriter {
	if w == nil {
		w = io.Discard
	}
	if limit <= 0 {
		limit = DefaultMaxOutputBytes
	}
	return &limitedWriter{writer: w, limit: limit}
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	remaining := l.limit - l.written.Load()
	if remaining <= 0 {
		if len(p) > 0 {
			l.truncated.Store(true)
		}
		return len(p), nil
	}
	if int64(len(p)) <= remaining {
		l.written.Add(int64(len(p)))
		if _, err := l.writer.Write(p); err != nil {
			return 0, err
		}
		return len(p), nil
	}
	l.truncated.Store(true)
	take := int(remaining)
	l.written.Add(int64(take))
	if _, err := l.writer.Write(p[:take]); err != nil {
		return 0, err
	}
	return len(p), nil
}

// validateWorkspaceArgs refuses an argv token that starts at the workspace
// prefix but escapes it after path cleaning (`/workspace/../../etc/hosts`),
// before any workspace materialization or process start. A token that merely
// names `/workspace/...` inside the prefix is accepted; any other absolute path
// is left to the OS boundary stated in design §6.
func validateWorkspaceArgs(args []string) error {
	for _, arg := range args {
		if err := validateWorkspaceToken(arg, DefaultMaterializedPrefix); err != nil {
			return err
		}
	}
	return nil
}

func validateWorkspaceToken(token, sandboxPrefix string) error {
	if token == sandboxPrefix {
		return nil
	}
	if !strings.HasPrefix(token, sandboxPrefix+"/") {
		return nil
	}
	cleaned := path.Clean(token)
	if cleaned == sandboxPrefix || strings.HasPrefix(cleaned, sandboxPrefix+"/") {
		return nil
	}
	// The typed error stays path-free: the tenant-facing denial vocabulary is
	// codes only.
	return errorf(CodeInvalid, "a workspace argument escapes the session workspace")
}

// translateWorkspaceArgs maps argv tokens that name the sandbox workspace
// (`/workspace` or `/workspace/...`) onto the materialized host root. This is
// the whole argv translation (design §4.4): relative paths already resolve
// against the child cwd, and any other absolute path is left to the OS
// boundary stated in design §6.
func translateWorkspaceArgs(args []string, materialized *MaterializedWorkspace) []string {
	if materialized == nil || len(args) == 0 {
		return args
	}
	out := make([]string, len(args))
	root := materialized.WorkspaceDir()
	for index, arg := range args {
		out[index] = translateWorkspaceToken(arg, DefaultMaterializedPrefix, root)
	}
	return out
}

func translateWorkspaceToken(token, sandboxPrefix, hostRoot string) string {
	if token == sandboxPrefix {
		return hostRoot
	}
	if strings.HasPrefix(token, sandboxPrefix+"/") {
		cleaned := path.Clean(token)
		rest := strings.TrimPrefix(cleaned, sandboxPrefix+"/")
		// filepath.FromSlash keeps the translation identical on every platform.
		return filepath.Join(hostRoot, filepath.FromSlash(rest))
	}
	return token
}

// emitAudit sends the tenant-safe event and the operator companion.
func (r *Runner) emitAudit(attribution AuditContext, executable string, result ExecResult, errorText string) {
	event := AuditEvent{
		Event:        "session.host_command",
		ExitCode:     result.ExitCode,
		Duration:     result.Duration,
		Canceled:     result.Canceled,
		TimedOut:     result.TimedOut,
		Truncated:    result.Truncated,
		Error:        errorText,
		AuditContext: attribution,
	}
	if r.audit != nil {
		r.audit(event)
	}
	if r.operatorAudit != nil {
		r.operatorAudit(OperatorAuditEvent{
			Event: event.Event, Command: event.Command, Resolved: event.Resolved,
			HostPath: executable, ExitCode: result.ExitCode, Duration: result.Duration,
			Canceled: result.Canceled, Truncated: result.Truncated, Error: errorText,
			TenantID: attribution.TenantID, SessionID: attribution.SessionID,
			JobID: attribution.JobID, CallID: attribution.CallID,
		})
	}
}

// unsupportedExecutableStem maps a Windows executable file name to the
// extensionless command name a session types (PATHEXT stems). Other platforms
// have no such mapping.
func unsupportedExecutableStem(name string) string {
	ext := filepath.Ext(name)
	switch strings.ToUpper(ext) {
	case ".EXE", ".COM", ".BAT", ".CMD":
		return strings.TrimSuffix(name, ext)
	default:
		return ""
	}
}

// CommandNames scans the deployment host executable roots and returns every
// resolvable executable basename (sorted, deduplicated). An entry that fails
// candidate checks or containment is skipped: it is not part of the host view.
// The session builder filters out virtual/injected names and applies the
// effective policy to the result.
func (r Resolver) CommandNames() []string {
	seen := make(map[string]bool)
	names := make([]string, 0, 64)
	for _, root := range r.roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if seen[name] || strings.HasPrefix(name, ".") {
				continue
			}
			if !Supported() {
				// Unsupported platform: executed wrappers answer typed unsupported.
				// Enumerating regular files lets a session reach that typed answer
				// instead of command-not-found; no process can start here. Windows
				// file modes carry no 0o111 bit, so the executable-bit check of the
				// supported path cannot be reused (it would enumerate nothing).
				if entry.IsDir() {
					continue
				}
				info, infoErr := entry.Info()
				if infoErr != nil || !info.Mode().IsRegular() {
					continue
				}
				if !seen[name] {
					seen[name] = true
					names = append(names, name)
				}
				// Windows roots hold `node.exe`; a session types `node`. Register
				// the extensionless stem too so it reaches the typed unsupported
				// wrapper instead of command-not-found.
				if stem := unsupportedExecutableStem(name); stem != "" && !seen[stem] {
					seen[stem] = true
					names = append(names, stem)
				}
				continue
			}
			resolved, found, err := r.ResolveCommandCandidate(name)
			if err != nil || !found || resolved == "" {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// DescribeExecutable returns the host executable basename for audit (never the
// directory layout).
func DescribeExecutable(path string) string {
	base := filepath.Base(filepath.Clean(path))
	if base == "." || base == string(filepath.Separator) {
		return ""
	}
	return base
}

// FormatExitDiagnostic renders the shell-visible launch diagnostic for an
// execution that failed to start.
func FormatExitDiagnostic(command string, err error) string {
	return fmt.Sprintf("%s: %v", command, err)
}
