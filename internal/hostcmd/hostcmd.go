// Package hostcmd is the shared seam for host executable resolution and
// containment. The sandbox catalog (internal/sandbox) and the session host
// executable policy (internal/execpolicy validation via an injected checker)
// resolve host executables through this package so both planes agree on the
// deployment's host executable roots and forbidden roots.
//
// This package resolves and validates paths only; it does not execute
// processes. Process execution (env, process groups, workspace materialization)
// belongs to the host-exec runner slices (S2), keeping internal/bashbridge
// free of os/exec and of this package.
package hostcmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrCode is the typed failure vocabulary a caller maps to its own error
// document.
type ErrCode string

// Error codes.
const (
	// CodeUnsupported means the platform cannot execute host commands
	// (Windows/js share the virtual-host contract).
	CodeUnsupported ErrCode = "unsupported"
	// CodeInvalid means the candidate path is not absolute, not resolvable, not
	// a regular file, or not executable.
	CodeInvalid ErrCode = "invalid"
	// CodeForbiddenRoot means the canonical executable overlaps a forbidden root.
	CodeForbiddenRoot ErrCode = "forbidden_root"
	// CodeOutsideRoot means the canonical executable is outside every configured
	// host executable root, or no root is configured.
	CodeOutsideRoot ErrCode = "outside_root"
	// CodeAmbiguous means a bare executable selector matched more than one
	// canonical host executable across the configured roots; the caller must
	// pass an absolute path to disambiguate.
	CodeAmbiguous ErrCode = "ambiguous"
	// CodeNoRoots means the deployment configured no host executable roots, so
	// a relative/bare executable selector cannot be resolved.
	CodeNoRoots ErrCode = "no_roots"
)

// Error is the typed resolution failure.
type Error struct {
	Code    ErrCode
	Message string
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// ErrorCode returns the typed error code so a caller that classifies a wrapped
// refusal without importing this package can assert the code through an
// interface.
func (e *Error) ErrorCode() string { return string(e.Code) }

// Unwrap is nil: the error is already typed.
func (e *Error) Unwrap() error { return nil }

// errorf builds a typed error.
func errorf(code ErrCode, format string, args ...any) error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// CodeOf returns the typed code of err ("" for an untyped error).
func CodeOf(err error) ErrCode {
	var typed *Error
	if errors.As(err, &typed) {
		return typed.Code
	}
	return ""
}

// platformSupported is the platform gate; tests swap it to prove the typed
// unsupported answer without cross-compiling.
var platformSupported = func() bool {
	return runtime.GOOS != "windows" && runtime.GOOS != "js"
}

// Supported reports whether this platform can execute host commands.
func Supported() bool { return platformSupported() }

// isFilesystemRoot reports whether candidate is a filesystem root: "/" on
// POSIX and a drive root or UNC share root on Windows. A filesystem root may
// never be a host executable root: it would make every absolute path legal.
func isFilesystemRoot(candidate string) bool {
	candidate = filepath.Clean(candidate)
	if candidate == "/" || candidate == string(filepath.Separator) {
		return true
	}
	if volume := filepath.VolumeName(candidate); volume != "" {
		return candidate == volume+string(filepath.Separator)
	}
	return false
}

// Resolver is the immutable resolution context: the deployment's canonical
// host executable roots (PATH order) and forbidden roots. Build it once with
// NewResolver; zero value resolves nothing (no roots).
type Resolver struct {
	roots     []string
	forbidden []string
}

// NewResolver canonicalizes the host executable roots and forbidden roots. A
// configured executable root must exist as a directory, must not resolve to a
// filesystem root, and duplicates collapse preserving PATH order; a root that
// cannot be resolved is skipped (a missing PATH directory is not a deployment
// error). A forbidden root may be missing (the CAS directory is created
// lazily), so it falls back to its absolute path.
func NewResolver(hostExecutableRoots, forbiddenRoots []string) Resolver {
	roots := make([]string, 0, len(hostExecutableRoots))
	seen := make(map[string]bool, len(hostExecutableRoots))
	for _, root := range hostExecutableRoots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		resolved, err := filepath.EvalSymlinks(abs)
		if err != nil {
			continue
		}
		resolved = filepath.Clean(resolved)
		info, err := os.Stat(resolved)
		if err != nil || !info.IsDir() || isFilesystemRoot(resolved) {
			continue
		}
		if seen[resolved] {
			continue
		}
		seen[resolved] = true
		roots = append(roots, resolved)
	}
	forbidden := make([]string, 0, len(forbiddenRoots))
	for _, root := range forbiddenRoots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			// An unresolvable forbidden root must fail closed, not disappear: keep
			// the raw value so CheckAllowed can refuse it rather than open it.
			forbidden = append(forbidden, filepath.Clean(root))
			continue
		}
		if resolved, err := canonicalPath(abs); err == nil {
			abs = resolved
		} else {
			// Missing path components are canonicalized through their existing
			// prefix (macOS /tmp -> /private/tmp). Keep the raw abs as a second
			// pattern when the path does not exist yet.
			abs = canonicalizeMissing(abs)
		}
		forbidden = append(forbidden, filepath.Clean(abs))
	}
	return Resolver{roots: roots, forbidden: forbidden}
}

// canonicalPath resolves symlinks on an existing path.
func canonicalPath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(resolved), nil
}

// canonicalizeMissing resolves the longest existing prefix of path through
// EvalSymlinks and appends the remaining components, so a not-yet-created
// forbidden root (the lazily created CAS dir) canonicalizes the same way as it
// will once it exists (for example /tmp/cas becomes /private/tmp/cas on macOS).
// A path that is itself missing keeps its cleaned absolute form when no prefix
// can be resolved.
func canonicalizeMissing(path string) string {
	path = filepath.Clean(path)
	var tail []string
	current := path
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			resolved = filepath.Clean(resolved)
			for index := len(tail) - 1; index >= 0; index-- {
				resolved = filepath.Join(resolved, tail[index])
			}
			return resolved
		}
		parent := filepath.Dir(current)
		if parent == current {
			return path
		}
		tail = append(tail, filepath.Base(current))
		current = parent
	}
}

// currentForbiddenPaths re-resolves the forbidden roots at decision time: a
// directory that existed at build time can be renamed and replaced by a symlink
// afterwards (the same class of swap the executable root check defends against).
// The stored canonical path and the live re-resolution are both checked, and a
// forbidden root that cannot be resolved fails closed.
func (r Resolver) currentForbiddenPaths() []string {
	paths := make([]string, 0, len(r.forbidden)*2)
	for _, forbidden := range r.forbidden {
		paths = append(paths, forbidden)
		if live, err := canonicalPath(forbidden); err == nil && live != forbidden {
			paths = append(paths, live)
		} else if err != nil {
			paths = append(paths, canonicalizeMissing(forbidden))
		}
	}
	return paths
}

// HostExecutableRoots returns a copy of the canonical roots in PATH order.
func (r Resolver) HostExecutableRoots() []string {
	return append([]string(nil), r.roots...)
}

// ForbiddenRoots returns a copy of the canonical forbidden roots.
func (r Resolver) ForbiddenRoots() []string {
	return append([]string(nil), r.forbidden...)
}

// pathWithin reports whether candidate is root or inside root (both cleaned).
func pathWithin(candidate, root string) bool {
	candidate = filepath.Clean(candidate)
	root = filepath.Clean(root)
	if candidate == root {
		return true
	}
	return strings.HasPrefix(candidate, root+string(filepath.Separator))
}

// CheckCandidate canonicalizes one executable candidate and checks that it is a
// regular executable file. Containment is not checked here so a caller (the
// catalog scanner) can reuse the file checks.
func CheckCandidate(candidate string) (string, error) {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return "", errorf(CodeInvalid, "a host command needs an executable path")
	}
	if !filepath.IsAbs(candidate) {
		return "", errorf(CodeInvalid, "executable %q is not absolute", candidate)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(candidate))
	if err != nil {
		return "", errorf(CodeInvalid, "executable %q is not resolvable: %v", candidate, err)
	}
	resolved = filepath.Clean(resolved)
	info, err := os.Stat(resolved)
	if err != nil {
		return "", errorf(CodeInvalid, "executable %q: %v", candidate, err)
	}
	if !info.Mode().IsRegular() {
		return "", errorf(CodeInvalid, "executable %q is not a regular file", candidate)
	}
	if info.Mode()&0o111 == 0 {
		return "", errorf(CodeInvalid, "executable %q is not executable", candidate)
	}
	return resolved, nil
}

// CheckAllowed enforces deployment containment for an already canonical
// executable path: outside every forbidden root and inside a configured host
// executable root. No roots configured refuses every host executable.
func (r Resolver) CheckAllowed(resolved string) error {
	resolved = filepath.Clean(resolved)
	// Compare against the stored AND the live forbidden roots: a forbidden
	// directory renamed and symlinked after NewResolver must still refuse paths
	// resolved through the new link, and the canonical candidate is re-derived
	// when it exists so both sides are compared in today's canonical space.
	if live, err := canonicalPath(resolved); err == nil {
		resolved = live
	}
	for _, forbidden := range r.currentForbiddenPaths() {
		if pathWithin(resolved, forbidden) {
			return errorf(CodeForbiddenRoot, "executable %q overlaps a forbidden root (%q)", resolved, forbidden)
		}
	}
	if len(r.roots) == 0 {
		return errorf(CodeOutsideRoot, "this deployment exposes no host command roots; a host executable cannot be mapped")
	}
	for _, root := range r.roots {
		if pathWithin(resolved, root) {
			return nil
		}
	}
	return errorf(CodeOutsideRoot, "executable %q is outside every configured host command root", resolved)
}

// ResolveExecutable canonicalizes an explicit host executable path and applies
// containment: absolute, resolvable, regular, executable, outside forbidden
// roots, inside a configured host executable root. Every run calls it again for
// every mapped command before the session is built, so a binary swapped for a
// symlink after create is refused.
func (r Resolver) ResolveExecutable(candidate string) (string, error) {
	if !Supported() {
		return "", errorf(CodeUnsupported, "host commands are unsupported on this platform")
	}
	resolved, err := CheckCandidate(candidate)
	if err != nil {
		return "", err
	}
	if err := r.CheckAllowed(resolved); err != nil {
		return "", err
	}
	return resolved, nil
}

// ResolveExecutableSelector resolves a policy rule executable selector: either
// an absolute host executable path (ResolveExecutable) or a bare/root-relative
// selector resolved against every configured host executable root. A relative
// selector is joined to each root; parent-directory components are refused so a
// selector can never climb out of a root. Every matching regular executable is
// canonicalized and containment-checked and the selector MUST identify exactly
// one canonical binary (the same file reachable through two roots is one
// match): multiple distinct matches are a typed CodeAmbiguous refusal (an
// absolute path disambiguates), no match is CodeInvalid, and no configured
// roots is CodeNoRoots for any selector (absolute or relative). A matching
// executable whose canonical form escapes containment fails closed instead of
// falling through to a later root.
func (r Resolver) ResolveExecutableSelector(selector string) (string, error) {
	if !Supported() {
		return "", errorf(CodeUnsupported, "host commands are unsupported on this platform")
	}
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return "", errorf(CodeInvalid, "a host executable selector is empty")
	}
	if len(r.roots) == 0 {
		return "", errorf(CodeNoRoots, "this deployment exposes no host command roots; a host executable cannot be mapped")
	}
	if filepath.IsAbs(selector) {
		return r.ResolveExecutable(selector)
	}
	normalized := strings.ReplaceAll(selector, "\\", "/")
	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return "", errorf(CodeInvalid, "executable selector %q must not contain parent directory components", selector)
		}
	}
	cleaned := filepath.Clean(filepath.FromSlash(normalized))
	if cleaned == "." || cleaned == ".." || filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", errorf(CodeInvalid, "executable selector %q must name an executable below a host executable root", selector)
	}
	matched := ""
	for _, root := range r.roots {
		candidate := filepath.Join(root, cleaned)
		if !pathWithin(candidate, root) {
			continue
		}
		resolved, err := CheckCandidate(candidate)
		if err != nil {
			// A missing entry, a directory, a non-executable file or a dangling
			// symlink in this root is not a match.
			continue
		}
		if err := r.CheckAllowed(resolved); err != nil {
			return "", err
		}
		if matched == "" {
			matched = resolved
			continue
		}
		if matched != resolved {
			return "", errorf(CodeAmbiguous, "executable %q matches more than one host binary in the configured roots; pass an absolute path", selector)
		}
	}
	if matched == "" {
		return "", errorf(CodeInvalid, "executable %q is not present in any host executable root", selector)
	}
	return matched, nil
}

// RelativeSelector returns the root-relative display selector of a canonical
// host executable path: the path relative to the first configured host
// executable root that contains it, slash-separated (for example "sub/tool"
// for a nested binary or "node" for a direct-under-root binary). It never
// returns an absolute path or a root directory name, so the tenant-facing
// policy view can publish it without leaking deployment layout; it returns ""
// when the path is empty, outside every configured root, or equal to a root.
func (r Resolver) RelativeSelector(canonical string) string {
	canonical = strings.TrimSpace(canonical)
	if canonical == "" {
		return ""
	}
	if resolved, err := canonicalPath(canonical); err == nil {
		canonical = resolved
	} else {
		canonical = filepath.Clean(canonical)
	}
	if !filepath.IsAbs(canonical) {
		return ""
	}
	for _, root := range r.roots {
		if !pathWithin(canonical, root) {
			continue
		}
		rel, err := filepath.Rel(root, canonical)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
			continue
		}
		return rel
	}
	return ""
}

// ResolveCommand resolves a command basename by searching the host executable
// roots in PATH order. Each candidate is canonicalized, required to be a
// regular executable file and checked against the roots; a candidate that
// canonicalizes outside the roots (a symlink swap) is a typed refusal, not
// silently skipped, so a swapped binary in a configured root fails closed.
// Returns CodeInvalid when no root contains the name.
func (r Resolver) ResolveCommand(name string) (string, error) {
	if !Supported() {
		return "", errorf(CodeUnsupported, "host commands are unsupported on this platform")
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "/\\") {
		return "", errorf(CodeInvalid, "command name %q is not a bare executable name", name)
	}
	for _, root := range r.roots {
		candidate := filepath.Join(root, name)
		resolved, err := CheckCandidate(candidate)
		if err != nil {
			// A missing entry, a directory, a non-executable file or a dangling
			// symlink in this root does not shadow a later root's executable.
			continue
		}
		if err := r.CheckAllowed(resolved); err != nil {
			// A real executable whose canonical form escapes containment (for
			// example a symlink swapped after validation) fails closed instead
			// of falling through to a later root.
			return "", err
		}
		return resolved, nil
	}
	return "", errorf(CodeInvalid, "command %q is not present in any host executable root", name)
}

// ResolveCommandCandidate resolves name like ResolveCommand but reports
// (path, found, err) so a catalog scan can skip a missing name without treating
// it as an error, while a containment refusal still fails closed.
func (r Resolver) ResolveCommandCandidate(name string) (string, bool, error) {
	resolved, err := r.ResolveCommand(name)
	if err == nil {
		return resolved, true, nil
	}
	if CodeOf(err) == CodeInvalid {
		return "", false, nil
	}
	return "", false, err
}
