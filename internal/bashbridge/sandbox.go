package bashbridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ewhauser/gbash"
	"github.com/ewhauser/gbash/commands"
	gbfs "github.com/ewhauser/gbash/fs"
	"github.com/ewhauser/gbash/policy"
	"github.com/ewhauser/gbash/trace"
)

// This file is the per-session seam the sandbox capability (change keel-sandbox)
// uses. Everything upstream-specific still lives here: the rest of the
// repository never imports gbash, and the seam exposes only keel-level types
// (paths, names, errors).
//
// The seam has three parts:
//
//   - ExtraMount: an additional filesystem at a sandbox path beside the
//     session workspace. It is how a sandbox's host directory becomes a
//     read-only device view (HostMount).
//   - SessionOptions: the session's own command view (an exact allowlist of
//     registry names, alias registration and extra injected commands), its
//     environment and its policy hook.
//   - Policy: the sandbox rule gate. The bridge's own policy (limits, symlink
//     denial) stays the base; the hook can only narrow it further.

// DefaultHostMountPoint is the sandbox path a host directory is exposed at by
// default. It is never "/": the host root belongs to the host OS, not to a
// sandbox, and the sandbox root must stay owned by the gbash layout.
const DefaultHostMountPoint = "/host"

// ErrHostUnsupported reports that the platform cannot expose host directories.
// gbash's HostFS is a real, root-confined backend only on POSIX; on Windows it
// is a stub that refuses every operation. The error is typed so callers can
// answer "unsupported" instead of "invalid".
var ErrHostUnsupported = errors.New("bashbridge: host-backed devices are unsupported on this platform")

// hostDevicesSupported is the platform fact plus a deployment switch:
// KEEL_HOST_DEVICES_DISABLED=1 turns host devices off on a platform that has
// them (a tenant-facing deployment may not want any host mapping), and it lets
// tests on any host exercise the Windows branch (typed unsupported, not a
// generic failure). Split into a variable so a test can flip it in-process.
var hostDevicesSupported = runtime.GOOS != "windows" && runtime.GOOS != "js" &&
	!hostDevicesDisabled()

func hostDevicesDisabled() bool {
	value := strings.TrimSpace(os.Getenv("KEEL_HOST_DEVICES_DISABLED"))
	return value == "1" || strings.EqualFold(value, "true")
}

// HostDevicesSupported reports whether this platform can mount host directories.
func HostDevicesSupported() bool { return hostDevicesSupported }

// ReasonCommandNotInView is the policy reason bashbridge itself uses when the
// session's command view refuses a name. It is a stable constant (not a shell
// message) so callers can classify the structural trace denial without parsing
// stderr.
const ReasonCommandNotInView = "the command is not in this sandbox's command view"

// PolicyDenial is one structural policy refusal reported by the shell itself
// (gbash's trace policy.denied event). It is derived from the shell's policy
// path, never from a stream's text, so a command cannot forge or hide it.
type PolicyDenial struct {
	Subject string
	Reason  string
	Action  string
	Path    string
	Command string
}

// ExtraMount is one additional filesystem mounted into a session at a sandbox
// path. FS is deliberately opaque for the same reason as Mount.FS: it must
// implement gbash's fs.Factory or fs.FileSystem, and only this package may
// import gbash.
type ExtraMount struct {
	// Point is the absolute sandbox path, not "/" and not a reserved layout
	// path. An extra mount may not overlap the workspace mount point.
	Point string
	// FS implements gbash's fs.Factory or fs.FileSystem.
	FS any
}

// CommandAlias registers an additional sandbox name for an existing command.
// The alias is part of the session's command view; the target must resolve in
// the same session registry.
type CommandAlias struct {
	Name   string
	Target string
}

// PathAction is the file action the policy hook sees. The values mirror
// gbash's policy.FileAction words so a rule author can reason about them without
// importing gbash.
type PathAction string

// Path actions. Read-class actions are read/stat/lstat/readlink/readdir;
// write-class actions are write/mkdir/remove/rename.
const (
	PathRead     PathAction = "read"
	PathWrite    PathAction = "write"
	PathStat     PathAction = "stat"
	PathLstat    PathAction = "lstat"
	PathReadlink PathAction = "readlink"
	PathReadDir  PathAction = "readdir"
	PathMkdir    PathAction = "mkdir"
	PathRemove   PathAction = "remove"
	PathRename   PathAction = "rename"
)

// Policy is the per-session rule gate. AllowCommand is consulted before a
// registry command runs; AllowPath is consulted before every file action the
// shell or a builtin performs. A nil return allows; any error refuses and is
// surfaced on the command's stderr. Implementations may be called from
// concurrent subshells, so a shared recorder must lock.
//
// The hook cannot widen the bridge's base policy: the base is always evaluated
// first (limits, symlink denial).
type Policy interface {
	AllowCommand(ctx context.Context, name string, argv []string) error
	// AllowBuiltin is consulted before a shell builtin runs. Builtins are not
	// registry commands: they are dispatched by the interpreter itself, so a
	// command-view filter alone cannot see them. A session policy that means to
	// confine the shell MUST answer here too (`source` reads and executes a file,
	// `printf` is a program-like builtin, and `builtin`/`command` are wrappers
	// that re-enter this gate for their target).
	AllowBuiltin(ctx context.Context, name string, argv []string) error
	AllowPath(ctx context.Context, action PathAction, target string) error
}

// SessionOptions are one session's extensions beyond the bridge defaults.
type SessionOptions struct {
	// ExtraMounts are additional mounts beside the workspace (sandbox devices).
	ExtraMounts []ExtraMount
	// AllowedCommands, when non-nil, is the session's command view: only these
	// names may execute. Unlike a registry filter, the full registry stays
	// installed and the view is enforced by the policy gate, so a refused name
	// produces a structural policy.denied trace event (and not just a text
	// "command not found") that a caller can trust.
	AllowedCommands []string
	// Commands are extra injected commands for this session only.
	Commands []Command
	// CommandAliases expose a registry command under another name. An alias
	// resolves to its target's identity: command rules that gate the target also
	// gate the alias.
	CommandAliases []CommandAlias
	// Policy is the session rule gate (sandbox file/command rules).
	Policy Policy
	// OnTrace, when non-nil, receives the shell's structural events. The bridge
	// forwards policy.denied events only (the denial channel); every other event
	// is dropped so a caller cannot accidentally depend on argv material.
	OnTrace func(PolicyDenial)
	// BaseEnv is merged over the bridge's base environment.
	BaseEnv map[string]string
	// WorkDir overrides the session's default working directory. Empty keeps
	// the workspace mount point.
	WorkDir string
}

// NewSessionWithOptions provisions a session with per-session mounts, a command
// view and a rule policy. The zero options reproduce NewSession.
func (b *Bridge) NewSessionWithOptions(ctx context.Context, opts SessionOptions) (*Session, error) {
	mount, err := b.workspace.Mount(ctx)
	if err != nil {
		return nil, fmt.Errorf("bashbridge: mount workspace: %w", err)
	}
	cleanup := mount.Cleanup
	closeMount := func() error {
		if cleanup == nil {
			return nil
		}
		return cleanup()
	}
	fsFactory, point, err := mountFactory(mount)
	if err != nil {
		_ = closeMount()
		return nil, err
	}

	mounts := []gbfs.MountConfig{{MountPoint: point, Factory: fsFactory}}
	seenPoints := map[string]bool{point: true}
	for _, extra := range opts.ExtraMounts {
		extraFactory, extraPoint, err := mountFactory(Mount{Point: extra.Point, FS: extra.FS})
		if err != nil {
			_ = closeMount()
			return nil, err
		}
		for existing := range seenPoints {
			if extraPoint == existing || isWithin(extraPoint, existing) || isWithin(existing, extraPoint) {
				_ = closeMount()
				return nil, fmt.Errorf("bashbridge: extra mount %q overlaps mount %q", extraPoint, existing)
			}
		}
		seenPoints[extraPoint] = true
		mounts = append(mounts, gbfs.MountConfig{MountPoint: extraPoint, Factory: extraFactory})
	}
	// Explicit memory mounts keep "which backend owns this path" a property of
	// this list, not of upstream layout internals (GBASH-CONTRACT §4.2).
	mounts = append(mounts,
		gbfs.MountConfig{MountPoint: "/bin", Factory: gbfs.Memory()},
		gbfs.MountConfig{MountPoint: "/usr/bin", Factory: gbfs.Memory()},
		gbfs.MountConfig{MountPoint: "/tmp", Factory: gbfs.Memory()},
	)

	registry, err := b.registryFor(opts)
	if err != nil {
		_ = closeMount()
		return nil, err
	}
	workDir := strings.TrimSpace(opts.WorkDir)
	if workDir == "" {
		workDir = point
	} else if !strings.HasPrefix(workDir, "/") {
		_ = closeMount()
		return nil, fmt.Errorf("bashbridge: workdir %q is not an absolute sandbox path", workDir)
	} else {
		workDir = path.Clean(workDir)
	}
	var sessionPolicy policy.Policy = b.policy
	if opts.Policy != nil || opts.AllowedCommands != nil {
		sessionPolicy = hookPolicy{base: b.policy, hook: opts.Policy, view: newCommandView(opts.AllowedCommands)}
	}
	options := []gbash.Option{
		gbash.WithRegistry(registry),
		gbash.WithFileSystem(gbash.MountableFileSystem(gbash.MountableFileSystemOptions{
			Base:       gbfs.Memory(),
			Mounts:     mounts,
			WorkingDir: workDir,
		})),
		gbash.WithPolicy(sessionPolicy),
		// No WithNetwork / WithHTTPAccess: curl and every other network command
		// stays unregistered (GBASH-CONTRACT §4.3).
		// No ExecutionRequest.Timeout is ever set: upstream's timeout kills the
		// command, keel's timeout keeps it running (GBASH-CONTRACT §6.1).
	}
	cwdTracker := newCommandCwdTracker()
	if opts.OnTrace != nil || opts.Policy != nil {
		options = append(options, gbash.WithTracing(gbash.TraceConfig{
			// Policy events carry the policy's own subject/reason (never argv),
			// so redaction loses nothing the caller needs; call.expanded's
			// Command.Dir is not redacted and feeds the cwd tracker.
			Mode: gbash.TraceRedacted,
			OnEvent: func(_ context.Context, event trace.Event) {
				if event.Kind == trace.EventCallExpanded && event.Command != nil {
					cwdTracker.record(event.Command.Dir)
				}
				if event.Kind != trace.EventPolicyDenied || event.Policy == nil || opts.OnTrace == nil {
					return
				}
				opts.OnTrace(PolicyDenial{
					Subject: event.Policy.Subject,
					Reason:  event.Policy.Reason,
					Action:  event.Policy.Action,
					Path:    event.Policy.Path,
					Command: event.Policy.Command,
				})
			},
		}))
	}
	if env := mergeEnv(b.baseEnv, opts.BaseEnv); len(env) > 0 {
		options = append(options, gbash.WithBaseEnv(env))
	}
	runtime, err := gbash.New(options...)
	if err != nil {
		_ = closeMount()
		return nil, fmt.Errorf("bashbridge: new runtime: %w", err)
	}
	session, err := runtime.NewSession(ctx)
	if err != nil {
		_ = closeMount()
		return nil, fmt.Errorf("bashbridge: new session: %w", err)
	}
	return &Session{
		bridge:     b,
		runtime:    runtime,
		session:    session,
		mount:      mount,
		workDir:    workDir,
		baseEnv:    mergeEnv(b.baseEnv, opts.BaseEnv),
		ctx:        ctx,
		cwdTracker: cwdTracker,
	}, nil
}

// registryFor builds the session's command registry: the default registry, the
// bridge's injected commands, the session's injected commands and the aliases.
//
// The command view is deliberately NOT a registry filter. A filtered registry
// makes a refused name disappear, and gbash then reports only a text
// "command not found" with no structural event; the sandbox policy could not
// distinguish that from a command that printed the same text. Keeping the full
// registry and refusing at the policy gate gives every refusa a structural
// policy.denied trace event (see hookPolicy), which is the denial channel the
// sandbox rules are allowed to trust.
func (b *Bridge) registryFor(opts SessionOptions) (*commands.Registry, error) {
	registry := gbash.DefaultRegistry()
	if err := registerCommands(registry, b.commands); err != nil {
		return nil, err
	}
	if err := registerCommands(registry, opts.Commands); err != nil {
		return nil, err
	}
	if err := registerAliases(registry, opts.CommandAliases); err != nil {
		return nil, err
	}
	if names := opts.AllowedCommands; names != nil {
		// Validate the view against the final registry here (at session build),
		// not at run time: a view naming an unknown command is a caller bug.
		for _, raw := range names {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			if _, ok := registry.Lookup(name); !ok {
				return nil, fmt.Errorf("bashbridge: command %q is not in the sandbox command registry", name)
			}
		}
	}
	return registry, nil
}

// registerAliases registers one wrapper command per alias that forwards to its
// target. The wrapper inherits the target's behavior; the alias is a distinct
// registry name, which is why the policy gate maps it back to the target.
func registerAliases(registry *commands.Registry, aliases []CommandAlias) error {
	for _, alias := range aliases {
		name := strings.TrimSpace(alias.Name)
		target := strings.TrimSpace(alias.Target)
		if name == "" {
			return fmt.Errorf("bashbridge: command alias has no name")
		}
		if target == "" {
			return fmt.Errorf("bashbridge: command alias %q has no target", name)
		}
		cmd, ok := registry.Lookup(target)
		if !ok {
			return fmt.Errorf("bashbridge: command alias %q target %q is not registered", name, target)
		}
		aliased := cmd
		if err := registry.Register(commands.DefineCommand(name, func(ctx context.Context, inv *commands.Invocation) error {
			return commands.RunCommand(ctx, aliased, inv)
		})); err != nil {
			return fmt.Errorf("bashbridge: register command alias %q: %w", name, err)
		}
	}
	return nil
}

// hookPolicy adapts a keel Policy into a session policy. The base policy is
// always evaluated first, so a hook can only narrow what the bridge allows.
// The command view (when configured) is enforced here rather than by filtering
// the registry, so a refused name produces a structural policy.denied event.
type hookPolicy struct {
	base policy.Policy
	hook Policy
	view *commandView
}

// commandView is the session's executable-name set. Alias resolution is applied
// when the view is built, so a name reaches the gate already normalized.
type commandView struct {
	names map[string]bool
}

// newCommandView returns nil for an unconfigured view: an explicit empty slice
// keeps nothing (an empty map), while a nil slice keeps everything.
func newCommandView(names []string) *commandView {
	if names == nil {
		return nil
	}
	view := &commandView{names: make(map[string]bool, len(names))}
	for _, raw := range names {
		if name := strings.TrimSpace(raw); name != "" {
			view.names[name] = true
		}
	}
	return view
}

func (v *commandView) allows(name string) bool {
	if v == nil {
		return true
	}
	return v.names[strings.TrimSpace(name)]
}

func (p hookPolicy) AllowCommand(ctx context.Context, name string, argv []string) error {
	if p.base != nil {
		if err := p.base.AllowCommand(ctx, name, argv); err != nil {
			return err
		}
	}
	if !p.view.allows(name) {
		return &policy.DeniedError{
			Subject: fmt.Sprintf("command %q", name),
			Reason:  ReasonCommandNotInView,
		}
	}
	if p.hook == nil {
		return nil
	}
	if err := p.hook.AllowCommand(ctx, name, argv); err != nil {
		return &policy.DeniedError{Subject: fmt.Sprintf("command %q", name), Reason: err.Error()}
	}
	return nil
}

func (p hookPolicy) AllowBuiltin(ctx context.Context, name string, argv []string) error {
	if p.base != nil {
		if err := p.base.AllowBuiltin(ctx, name, argv); err != nil {
			return err
		}
	}
	if p.hook == nil {
		return nil
	}
	if err := p.hook.AllowBuiltin(ctx, name, argv); err != nil {
		return &policy.DeniedError{Subject: fmt.Sprintf("builtin %q", name), Reason: err.Error()}
	}
	return nil
}

func (p hookPolicy) AllowPath(ctx context.Context, action policy.FileAction, target string) error {
	if p.base != nil {
		if err := p.base.AllowPath(ctx, action, target); err != nil {
			return err
		}
	}
	if p.hook == nil {
		return nil
	}
	if err := p.hook.AllowPath(ctx, PathAction(action), target); err != nil {
		return &policy.DeniedError{
			Subject: fmt.Sprintf("%s %q", string(action), target),
			Reason:  err.Error(),
		}
	}
	return nil
}

func (p hookPolicy) Limits() policy.Limits {
	if p.base == nil {
		return policy.Limits{}
	}
	return p.base.Limits()
}

func (p hookPolicy) SymlinkMode() policy.SymlinkMode {
	if p.base == nil {
		return policy.SymlinkDeny
	}
	return p.base.SymlinkMode()
}

// HostMount builds the extra mount for a read-only host directory view. The
// directory is exposed through gbash's HostFS (root-confined, read-only) at
// point; the caller's sandbox rules still gate which paths are reachable. The
// host root must exist and be a directory; "/" is refused by the mount
// validation.
//
// On Windows (and js) gbash's HostFS is a stub that refuses every operation, so
// this returns ErrHostUnsupported instead of a mount that would fail later with
// an unexplained "invalid" error.
func HostMount(point, root string, maxFileBytes int64) (ExtraMount, error) {
	if !HostDevicesSupported() {
		return ExtraMount{}, ErrHostUnsupported
	}
	point = strings.TrimSpace(point)
	if point == "" {
		point = DefaultHostMountPoint
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return ExtraMount{}, fmt.Errorf("bashbridge: a host mount needs a root directory")
	}
	if !filepath.IsAbs(root) {
		abs, err := filepath.Abs(root)
		if err != nil {
			return ExtraMount{}, fmt.Errorf("bashbridge: resolve host root %q: %w", root, err)
		}
		root = abs
	}
	info, err := os.Stat(root)
	if err != nil {
		return ExtraMount{}, fmt.Errorf("bashbridge: host mount root %q: %w", root, err)
	}
	if !info.IsDir() {
		return ExtraMount{}, fmt.Errorf("bashbridge: host mount root %q is not a directory", root)
	}
	// Canonicalize here as well: NewHost does it too, but the caller's own
	// containment checks must see the same root the backend will use, or a
	// symlinked root could be validated as "inside" one directory and mounted
	// from another.
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return ExtraMount{}, fmt.Errorf("bashbridge: resolve host root %q: %w", root, err)
	}
	return ExtraMount{
		Point: point,
		FS: gbfs.Host(gbfs.HostOptions{
			Root:             filepath.Clean(resolved),
			VirtualRoot:      "/",
			MaxFileReadBytes: maxFileBytes,
		}),
	}, nil
}

// DefaultCommandNames returns the names of the default virtual command
// registry. A sandbox definition validates its command rules against this list
// so a rule can never name a command the bridge cannot provide.
func DefaultCommandNames() []string {
	return gbash.DefaultRegistry().Names()
}

func isWithin(candidate, root string) bool {
	candidate = path.Clean(candidate)
	root = path.Clean(root)
	return strings.HasPrefix(candidate, root+"/")
}

func mergeEnv(base, override map[string]string) map[string]string {
	if len(base) == 0 && len(override) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+len(override))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range override {
		out[key] = value
	}
	return out
}
