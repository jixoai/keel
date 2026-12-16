package sandbox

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
	"strconv"
	"strings"
	"time"

	"github.com/jixoai/keel/internal/bashbridge"
)

// resolvedMount is one effective device view with the canonical host directory
// it resolved to for this run (declared mounts and alias mounts alike).
type resolvedMount struct {
	Point    string
	HostPath string
}

// hostCommandRuntime is the fixed execution envelope of one mapped host
// command for one run. The executable was re-resolved against the catalog
// before the session was built.
type hostCommandRuntime struct {
	name       string
	executable string
	mounts     []resolvedMount
	scratch    string
	pathDirs   []string
}

// buildHostCommands constructs the session-scoped host command wrappers.
//
// A mapped host command is an explicit capability grant: the deployment
// allowlisted its executable and the definition's command rule allowed it. It
// runs as a real host process under the keel process identity. The wrapper
// still enforces the definition's command rules (the gbash policy gate runs
// before the wrapper), the file rules on sandbox path arguments and the
// working directory, and the definition's ENV. OS-level syscall confinement of
// the binary itself is NOT part of this slice (design §3.1).
func (s *Service) buildHostCommands(def Definition, caller Caller, policy *execPolicy, hostExecs map[string]string, mounts []resolvedMount, scratch string) []bashbridge.Command {
	names := make([]string, 0, len(hostExecs))
	for name := range hostExecs {
		names = append(names, name)
	}
	sort.Strings(names)
	pathDirs := append([]string(nil), s.catalog.HostExecutableRoots...)
	commands := make([]bashbridge.Command, 0, len(names))
	for _, name := range names {
		runtime := hostCommandRuntime{
			name:       name,
			executable: hostExecs[name],
			mounts:     mounts,
			scratch:    scratch,
			pathDirs:   pathDirs,
		}
		commandName := name
		spec := runtime
		commands = append(commands, bashbridge.Command{
			Name: commandName,
			Run: func(ctx context.Context, inv bashbridge.Invocation) error {
				return s.runHostCommand(ctx, def, caller, policy, spec, inv)
			},
		})
	}
	return commands
}

// runHostCommand executes one mapped host executable with translated sandbox
// path arguments, a sanitized environment and the resolved working directory.
func (s *Service) runHostCommand(ctx context.Context, def Definition, caller Caller, policy *execPolicy, spec hostCommandRuntime, inv bashbridge.Invocation) error {
	// Translation and the child's cwd must use the same normalized value. The
	// shell can carry a cwd with surrounding whitespace (`cd '/host/ '`);
	// trimming only in hostWorkingDir would let a relative argv path be checked
	// against one path and opened from another.
	sandboxCwd := normalizeHostCwd(inv.Cwd)
	args, err := translateHostArgs(ctx, policy, spec.mounts, sandboxCwd, inv.Args)
	if err != nil {
		return bashbridge.ExitLine(1, "sandbox: "+denialMessage(err))
	}
	cwd, err := hostWorkingDir(ctx, policy, spec, sandboxCwd)
	if err != nil {
		return bashbridge.ExitLine(1, "sandbox: "+denialMessage(err))
	}
	env := hostCommandEnv(def, spec, inv.Env, cwd)

	started := time.Now()
	code, timedOut, canceled, runErr := runHostProcess(ctx, spec.executable, args, cwd, env, inv.Stdin, inv.Stdout, inv.Stderr)
	elapsed := time.Since(started)
	extra := map[string]any{
		"command":     spec.name,
		"exit_code":   code,
		"duration_ms": elapsed.Milliseconds(),
		"timed_out":   timedOut,
		"canceled":    canceled,
	}
	if runErr != nil {
		extra["error"] = runErr.Error()
	}
	s.audit("sandbox.host_command", def, caller, "", extra)
	if runErr != nil {
		return bashbridge.ExitLine(126, fmt.Sprintf("%s: %v", spec.name, runErr))
	}
	if code != 0 {
		if timedOut {
			return bashbridge.ExitStatus(124)
		}
		if canceled {
			return bashbridge.ExitStatus(130)
		}
		return bashbridge.ExitStatus(code)
	}
	return nil
}

func denialMessage(err error) string {
	message := err.Error()
	return strings.TrimPrefix(message, ruleDenialMarker)
}

// translateHostArgs resolves every argv token that can denote a path against
// the sandbox cwd and translates it through the effective mounts. Pure flags,
// numbers and option values that cannot denote a path are left untouched.
// Operands after "--" are still checked: the shell has already removed any
// option meaning by that point.
func translateHostArgs(ctx context.Context, policy *execPolicy, mounts []resolvedMount, cwd string, args []string) ([]string, error) {
	out := make([]string, len(args))
	operands := false
	for index, arg := range args {
		if !operands && arg == "--" {
			operands = true
			out[index] = arg
			continue
		}
		translated, err := translateHostToken(ctx, policy, mounts, cwd, arg, operands)
		if err != nil {
			return nil, err
		}
		out[index] = translated
	}
	return out, nil
}

// translateHostToken applies the path policy to one token. A path may be
// absolute, a bare relative name (when it exists under cwd), a path-like
// relative token (contains "/", "\\" or "."), an attached short-option value
// (`-f<path>`), a `--flag=<path>` value, or an operand after "--". A pure flag
// (`-n`, `--verbose`) and a number or attached option value that names no
// existing cwd file are not rewritten.
func translateHostToken(ctx context.Context, policy *execPolicy, mounts []resolvedMount, cwd, token string, operand bool) (string, error) {
	if token == "" {
		return token, nil
	}
	if !operand {
		if strings.HasPrefix(token, "--") {
			if eq := strings.Index(token, "="); eq > 2 {
				translated, ok, err := hostAttachedPath(ctx, policy, mounts, cwd, token[eq+1:])
				if err != nil {
					return "", err
				}
				if ok {
					return token[:eq+1] + translated, nil
				}
			}
			return token, nil
		}
		if strings.HasPrefix(token, "-") && token != "-" {
			if isNumericToken(token) {
				return token, nil
			}
			if prefix, value := splitAttachedShort(token); prefix != "" {
				translated, ok, err := hostAttachedPath(ctx, policy, mounts, cwd, value)
				if err != nil {
					return "", err
				}
				if ok {
					return prefix + translated, nil
				}
				// A bundled short option can hide an attached path behind a
				// later option letter (`-xf<path>`). Check every suffix that
				// names an existing file before leaving the token unchanged.
				if err := checkBundledSuffixes(ctx, policy, mounts, cwd, token); err != nil {
					return "", err
				}
			}
			return token, nil
		}
	}
	translated, ok, err := hostArgPath(ctx, policy, mounts, cwd, token, true, false)
	if err != nil {
		return "", err
	}
	if ok {
		return translated, nil
	}
	return token, nil
}

// splitAttachedShort splits `-f/path`, `-f=/path` and `-DNAME=/path` into the
// option prefix (including "=" when present) and the attached value. Combined
// boolean flags (`-abc`) produce a value that fails the path test and stay
// untouched.
func splitAttachedShort(token string) (prefix, value string) {
	if len(token) <= 2 || token[0] != '-' || token[1] == '-' {
		return "", ""
	}
	rest := token[2:]
	if eq := strings.Index(rest, "="); eq >= 0 {
		return token[:2+eq+1], rest[eq+1:]
	}
	return token[:2], rest
}

// hostAttachedPath handles an option value. A path-like value (absolute,
// containing a separator, a dot or a backslash) MUST be checked even when it
// does not exist; a path-like value with no existing target is a typed denial
// rather than a token handed to the host process. A bare value that names no
// existing cwd path remains an option value. A comma-separated value is checked
// as a complete path first, then segment by segment, because an option parser
// may treat either the whole value or its parts as paths.
func hostAttachedPath(ctx context.Context, policy *execPolicy, mounts []resolvedMount, cwd, value string) (string, bool, error) {
	if value == "" || value == "-" {
		return "", false, nil
	}
	if strings.Contains(value, ",") {
		fullTranslated, fullHandled, err := hostAttachedFullValue(ctx, policy, mounts, cwd, value)
		if err != nil {
			return "", false, err
		}
		translated, segmentHandled, err := hostAttachedCommaPath(ctx, policy, mounts, cwd, value)
		if err != nil {
			return "", false, err
		}
		if segmentHandled {
			return translated, true, nil
		}
		if fullHandled {
			return fullTranslated, true, nil
		}
		return "", false, nil
	}
	return hostArgPath(ctx, policy, mounts, cwd, value, true, true)
}

// hostAttachedFullValue checks the complete comma-bearing value before it is
// split. A file literally named `secret,foo` must be denied when its rule
// matches; checking only `secret` and `foo` would translate it into the denied
// `<root>/secret,foo` path. A missing full value falls through to the segment
// checks.
func hostAttachedFullValue(ctx context.Context, policy *execPolicy, mounts []resolvedMount, cwd, value string) (string, bool, error) {
	if value == "" || value == "-" {
		return "", false, nil
	}
	if strings.Contains(value, "\\") {
		return "", false, policy.denyHostPathReason(value, DenialOutsideMounts, "backslash path separators are not accepted in host command arguments")
	}
	sandboxPath := path.Clean(value)
	if !strings.HasPrefix(value, "/") {
		sandboxPath = path.Clean(path.Join(cwd, value))
	}
	if err := policy.AllowPath(ctx, bashbridge.PathRead, sandboxPath); err != nil {
		return "", false, err
	}
	hostPath, exists := hostPathExists(mounts, sandboxPath)
	if !exists {
		return "", false, nil
	}
	return hostPath, true, nil
}

// hostAttachedCommaPath translates and checks each segment of a comma-joined
// option value. A segment that names an existing cwd file or hits a deny rule
// is checked even when it starts with "-" (`-secret`); otherwise pure option
// segments (`-rpath`) and non-path values stay as they are.
func hostAttachedCommaPath(ctx context.Context, policy *execPolicy, mounts []resolvedMount, cwd, value string) (string, bool, error) {
	segments := strings.Split(value, ",")
	changed := false
	for index, segment := range segments {
		if segment == "" {
			continue
		}
		translated, ok, err := hostAttachedCommaSegment(ctx, policy, mounts, cwd, segment)
		if err != nil {
			return "", false, err
		}
		if ok {
			segments[index] = translated
			changed = true
		}
	}
	if changed {
		return strings.Join(segments, ","), true, nil
	}
	return "", false, nil
}

// hostAttachedCommaSegment checks one candidate path inside a comma list or a
// bundled option suffix. The file rules are applied before the existence test,
// so a deny rule for a missing leading-dash name still fails closed. A segment
// that is neither path-like, existing, nor denied remains a plain option value.
func hostAttachedCommaSegment(ctx context.Context, policy *execPolicy, mounts []resolvedMount, cwd, segment string) (string, bool, error) {
	if segment == "" {
		return "", false, nil
	}
	sandboxPath := path.Clean(segment)
	if !strings.HasPrefix(segment, "/") {
		sandboxPath = path.Clean(path.Join(cwd, segment))
	}
	if err := policy.AllowPath(ctx, bashbridge.PathRead, sandboxPath); err != nil {
		return "", false, err
	}
	return hostArgPath(ctx, policy, mounts, cwd, segment, true, true)
}

// checkBundledSuffixes checks every suffix of a bundled short-option token.
// `-xf<path>` is semantically ambiguous without the command's option table, so
// a hidden denied path (including `-xf-secret`) must still fail before exec.
// Suffixes that name no path and hit no deny rule are left alone.
func checkBundledSuffixes(ctx context.Context, policy *execPolicy, mounts []resolvedMount, cwd, token string) error {
	if len(token) <= 2 || token[0] != '-' || token[1] == '-' {
		return nil
	}
	for index := 2; index < len(token); index++ {
		suffix := token[index:]
		if suffix == "" {
			continue
		}
		if strings.Contains(suffix, ",") {
			// A comma list can itself be hidden behind a bundle
			// (`-xfsecret,extra`); run the same complete-value and segment
			// checks on the suffix before leaving the token unchanged.
			if _, _, err := hostAttachedPath(ctx, policy, mounts, cwd, suffix); err != nil {
				return err
			}
			continue
		}
		if _, _, err := hostAttachedCommaSegment(ctx, policy, mounts, cwd, suffix); err != nil {
			return err
		}
	}
	return nil
}

// hostArgPath is the shared path decision. It returns ok=false for a token the
// policy keeps verbatim (a flag, a number with no matching cwd file, or a
// non-path value); a path decision always passes the file rules before it is
// translated. requireExisting is set for an attached value: a path-like attached
// value with no target is denied, while a bare value with no matching cwd file
// remains an option value.
func hostArgPath(ctx context.Context, policy *execPolicy, mounts []resolvedMount, cwd, value string, allowBare, requireExisting bool) (string, bool, error) {
	if value == "" || value == "-" {
		return "", false, nil
	}
	if strings.Contains(value, "\\") {
		return "", false, policy.denyHostPathReason(value, DenialOutsideMounts, "backslash path separators are not accepted in host command arguments")
	}
	if strings.HasPrefix(value, "/") {
		return checkedHostPath(ctx, policy, mounts, path.Clean(value), requireExisting)
	}
	candidate := path.Clean(path.Join(cwd, value))
	// A numeric token is a number unless a file of that exact name exists under
	// cwd; only then is it a path subject to the file rules.
	if isNumericToken(value) {
		if _, exists := hostPathExists(mounts, candidate); !exists {
			return "", false, nil
		}
		return checkedHostPath(ctx, policy, mounts, candidate, requireExisting)
	}
	if isPathLikeRelative(value) {
		return checkedHostPath(ctx, policy, mounts, candidate, requireExisting)
	}
	if !allowBare {
		return "", false, nil
	}
	if _, exists := hostPathExists(mounts, candidate); !exists {
		return "", false, nil
	}
	return checkedHostPath(ctx, policy, mounts, candidate, requireExisting)
}

func checkedHostPath(ctx context.Context, policy *execPolicy, mounts []resolvedMount, sandboxPath string, requireExisting bool) (string, bool, error) {
	if err := policy.AllowPath(ctx, bashbridge.PathRead, sandboxPath); err != nil {
		return "", false, err
	}
	hostPath, ok := resolveHostPath(mounts, sandboxPath)
	if !ok {
		return "", false, policy.denyHostPath(sandboxPath)
	}
	if requireExisting {
		if _, err := os.Stat(hostPath); err != nil {
			return "", false, policy.denyHostPathReason(sandboxPath, DenialPathNotFound,
				"the attached path does not exist in the sandbox view")
		}
	}
	return hostPath, true, nil
}

// hostPathExists maps a sandbox path to its host path and reports whether that
// target exists. It is used only to decide whether a token is path-like; the
// file rules are still applied separately.
func hostPathExists(mounts []resolvedMount, sandboxPath string) (string, bool) {
	hostPath, ok := resolveHostPath(mounts, sandboxPath)
	if !ok {
		return "", false
	}
	if _, err := os.Stat(hostPath); err != nil {
		return "", false
	}
	return hostPath, true
}

func isPathLikeRelative(value string) bool {
	return strings.ContainsAny(value, "/\\.")
}

func isNumericToken(value string) bool {
	if value == "" {
		return false
	}
	_, err := strconv.ParseFloat(value, 64)
	return err == nil
}

// denyHostPath records a path that passed the layout allowance but has no
// device mapping for a host command (for example /bin/x, which is a virtual
// shell layout path, not a host device).
func (p *execPolicy) denyHostPath(target string) error {
	return p.denyHostPathReason(target, DenialOutsideMounts, "the path is not inside a sandbox device")
}

// denyHostPathReason records a refused host path with its stable denial code.
// The run stops before the host process is started.
func (p *execPolicy) denyHostPathReason(target, code, reason string) error {
	p.denials.add(Denial{
		Code:    code,
		Kind:    "file",
		Subject: target,
		Action:  string(bashbridge.PathRead),
		Reason:  reason,
	})
	p.service.audit("sandbox.denied", p.def, p.caller, "", map[string]any{
		"kind": "file", "code": code, "subject": target,
		"action": string(bashbridge.PathRead), "reason": reason,
	})
	return errors.New(ruleDenialMarker + reason)
}

// normalizeHostCwd is the single cwd normalization used by argv translation,
// hostWorkingDir and PWD. It trims surrounding whitespace and cleans the path.
func normalizeHostCwd(cwd string) string {
	return path.Clean(strings.TrimSpace(cwd))
}

func hostWorkingDir(ctx context.Context, policy *execPolicy, spec hostCommandRuntime, cwd string) (string, error) {
	cleaned := normalizeHostCwd(cwd)
	if cleaned == "." || cleaned == "/" {
		return spec.scratch, nil
	}
	if err := policy.AllowPath(ctx, bashbridge.PathRead, cleaned); err != nil {
		return "", err
	}
	hostPath, ok := resolveHostPath(spec.mounts, cleaned)
	if !ok {
		return spec.scratch, nil
	}
	return hostPath, nil
}

// resolveHostPath maps a sandbox path to the canonical host directory a device
// exposes for this run. The longest matching point wins, so a future nested
// mount form cannot be shadowed by an outer mount.
func resolveHostPath(mounts []resolvedMount, sandboxPath string) (string, bool) {
	cleaned := path.Clean(sandboxPath)
	best := -1
	var match resolvedMount
	for _, mount := range mounts {
		if cleaned == mount.Point || strings.HasPrefix(cleaned, mount.Point+"/") {
			if len(mount.Point) > best {
				best = len(mount.Point)
				match = mount
			}
		}
	}
	if best < 0 {
		return "", false
	}
	rel := strings.TrimPrefix(cleaned, match.Point)
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" {
		return filepath.Clean(match.HostPath), true
	}
	return filepath.Clean(filepath.Join(match.HostPath, filepath.FromSlash(rel))), true
}

// hostCommandEnv builds the child environment. The host process never inherits
// the keel process environment: PATH is the deployment's host executable
// roots, HOME/TMPDIR are a throwaway run scratch, and the gbash/shell and
// dynamic-loader variables are filtered so a script cannot inject a host
// preload. Definition ENV and script-local assignments survive.
func hostCommandEnv(def Definition, spec hostCommandRuntime, shellEnv map[string]string, cwd string) []string {
	values := make(map[string]string, len(def.Env)+len(shellEnv)+4)
	for key, value := range shellEnv {
		if hostEnvBlocked(key) {
			continue
		}
		values[key] = value
	}
	for key, value := range def.Env {
		if hostEnvBlocked(key) {
			continue
		}
		if _, exists := values[key]; !exists {
			values[key] = value
		}
	}
	values["PATH"] = strings.Join(spec.pathDirs, string(os.PathListSeparator))
	values["HOME"] = spec.scratch
	values["TMPDIR"] = spec.scratch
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

// runHostProcess launches the executable in its own process group, wiring the
// invocation streams so the outer output budget bounds it and the outer timeout
// cancels it. A canceled or timed-out run kills the whole process group, not
// just the direct child.
func runHostProcess(ctx context.Context, executable string, args []string, dir string, env []string, stdin io.Reader, stdout, stderr io.Writer) (code int, timedOut, canceled bool, err error) {
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	configureProcessGroup(cmd)
	runErr := cmd.Run()
	if runErr == nil {
		return 0, false, false, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return 130, errors.Is(ctxErr, context.DeadlineExceeded), !errors.Is(ctxErr, context.DeadlineExceeded), nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		if status := exitErr.ExitCode(); status >= 0 {
			return status, false, false, nil
		}
		return 128, false, false, nil
	}
	return 126, false, false, runErr
}
