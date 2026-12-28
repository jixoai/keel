package hostcmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeExecutable(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	target := filepath.Join(dir, name)
	if err := os.WriteFile(target, []byte("#!/bin/sh\nexit 0\n"), mode); err != nil {
		t.Fatalf("write executable %s: %v", name, err)
	}
	return target
}

// withPlatform forces Supported() for one test and restores it afterwards.
func withPlatform(t *testing.T, supported bool) {
	t.Helper()
	previous := platformSupported
	platformSupported = func() bool { return supported }
	t.Cleanup(func() { platformSupported = previous })
}

// requireSupported skips a test whose subject is POSIX executable/containment
// behavior on a platform where host commands are unsupported (Windows/js share
// the typed-unsupported contract). TestResolverPlatformTypedUnsupported proves
// the typed refusal itself on every platform by forcing the gate false.
func requireSupported(t *testing.T) {
	t.Helper()
	if !Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
}

func TestResolverResolvesInsideRootsAndRefusesOutsideRoot(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	explicitRoot := t.TempDir()
	outside := t.TempDir()
	node := writeExecutable(t, root, "node", 0o755)
	resolver := NewResolver([]string{root}, nil)

	resolved, err := resolver.ResolveExecutable(node)
	if err != nil {
		t.Fatalf("resolve inside root: %v", err)
	}
	if resolved != canonical(t, node) {
		t.Fatalf("resolved = %q, want canonical %q", resolved, canonical(t, node))
	}

	// An explicit executable outside every configured root is refused with the
	// typed containment error.
	outsideExec := writeExecutable(t, outside, "outside", 0o755)
	if _, err := resolver.ResolveExecutable(outsideExec); CodeOf(err) != CodeOutsideRoot {
		t.Fatalf("outside executable err = %v, want %v", err, CodeOutsideRoot)
	}

	// A resolver with no roots exposes nothing.
	if _, err := NewResolver(nil, nil).ResolveExecutable(node); CodeOf(err) != CodeOutsideRoot {
		t.Fatalf("no-roots executable err = %v, want %v", err, CodeOutsideRoot)
	}

	// PATH-order search returns the first root that contains the name.
	second := t.TempDir()
	writeExecutable(t, second, "node", 0o755)
	ordered := NewResolver([]string{second, root}, nil)
	got, err := ordered.ResolveCommand("node")
	if err != nil {
		t.Fatalf("resolve command: %v", err)
	}
	if !strings.HasPrefix(got, canonical(t, second)) {
		t.Fatalf("resolved command = %q, want the first root %q", got, canonical(t, second))
	}
	if _, err := resolver.ResolveCommand("missing"); CodeOf(err) != CodeInvalid {
		t.Fatalf("missing command err = %v, want %v", err, CodeInvalid)
	}
	if _, err := NewResolver([]string{explicitRoot}, nil).ResolveCommand("../node"); CodeOf(err) != CodeInvalid {
		t.Fatalf("path command err = %v, want %v", err, CodeInvalid)
	}
}

func canonical(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestResolverRefusesForbiddenRoot(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	forbidden := filepath.Join(root, "private")
	if err := os.MkdirAll(forbidden, 0o755); err != nil {
		t.Fatal(err)
	}
	exec := writeExecutable(t, forbidden, "secret", 0o755)
	resolver := NewResolver([]string{root}, []string{forbidden})

	if _, err := resolver.ResolveExecutable(exec); CodeOf(err) != CodeForbiddenRoot {
		t.Fatalf("forbidden executable err = %v, want %v", err, CodeForbiddenRoot)
	}
	symlink := filepath.Join(root, "secret")
	if err := os.Symlink(exec, symlink); err != nil {
		t.Fatal(err)
	}
	if _, err := resolver.ResolveCommand("secret"); CodeOf(err) != CodeForbiddenRoot {
		t.Fatalf("forbidden command err = %v, want %v", err, CodeForbiddenRoot)
	}
	// A forbidden root declared as a subdirectory under a root is canonicalized
	// even when it does not exist yet; a path below it is still refused.
	missing := filepath.Join(root, "not-created-yet")
	resolver = NewResolver([]string{root}, []string{missing})
	if _, err := resolver.ResolveExecutable(exec); err != nil {
		t.Fatalf("non-overlapping forbidden root refused a legal executable: %v", err)
	}
	// A root entry that canonicalizes outside the root is refused even if the
	// entry is a symlink to a forbidden subtree.
	other := t.TempDir()
	outside := writeExecutable(t, other, "tool", 0o755)
	linkDir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linkDir, "tool")); err != nil {
		t.Fatal(err)
	}
	if _, err := NewResolver([]string{linkDir}, nil).ResolveCommand("tool"); CodeOf(err) != CodeOutsideRoot {
		t.Fatalf("symlinked root entry err = %v, want %v", err, CodeOutsideRoot)
	}
}

func TestResolverRefusesSymlinkSwap(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	outside := t.TempDir()
	exec := writeExecutable(t, root, "node", 0o755)
	pinned := canonical(t, exec)
	resolver := NewResolver([]string{root}, nil)
	if _, err := resolver.ResolveExecutable(pinned); err != nil {
		t.Fatalf("pre-swap resolve: %v", err)
	}
	outsideExec := writeExecutable(t, outside, "evil", 0o755)
	if err := os.Remove(pinned); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideExec, pinned); err != nil {
		t.Fatal(err)
	}
	if _, err := resolver.ResolveExecutable(pinned); CodeOf(err) != CodeOutsideRoot {
		t.Fatalf("swapped symlink err = %v, want %v", err, CodeOutsideRoot)
	}
	if _, err := resolver.ResolveCommand("node"); CodeOf(err) != CodeOutsideRoot {
		t.Fatalf("swapped command err = %v, want %v", err, CodeOutsideRoot)
	}
}

func TestResolverRefusesNonExecutableAndDirectory(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	plain := writeExecutable(t, root, "plain", 0o644)
	resolver := NewResolver([]string{root}, nil)
	if _, err := resolver.ResolveExecutable(plain); CodeOf(err) != CodeInvalid {
		t.Fatalf("non-executable err = %v, want %v", err, CodeInvalid)
	}
	if _, err := resolver.ResolveExecutable(root); CodeOf(err) != CodeInvalid {
		t.Fatalf("directory err = %v, want %v", err, CodeInvalid)
	}
	if _, err := resolver.ResolveExecutable("relative/node"); CodeOf(err) != CodeInvalid {
		t.Fatalf("relative err = %v, want %v", err, CodeInvalid)
	}
	// A directory named like a command inside a root is skipped by the command
	// search rather than treated as executable.
	sub := filepath.Join(root, "node")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := resolver.ResolveCommand("node"); CodeOf(err) != CodeInvalid {
		t.Fatalf("directory-as-command err = %v, want %v", err, CodeInvalid)
	}
}

func TestResolverPlatformTypedUnsupported(t *testing.T) {
	root := t.TempDir()
	exec := writeExecutable(t, root, "node", 0o755)
	withPlatform(t, false)
	if Supported() {
		t.Fatal("Supported() = true after forcing unsupported")
	}
	resolver := NewResolver([]string{root}, nil)
	if _, err := resolver.ResolveExecutable(exec); CodeOf(err) != CodeUnsupported {
		t.Fatalf("unsupported ResolveExecutable err = %v, want %v", err, CodeUnsupported)
	}
	if _, err := resolver.ResolveCommand("node"); CodeOf(err) != CodeUnsupported {
		t.Fatalf("unsupported ResolveCommand err = %v, want %v", err, CodeUnsupported)
	}
	_, _, err := resolver.ResolveCommandCandidate("node")
	if CodeOf(err) != CodeUnsupported {
		t.Fatalf("unsupported ResolveCommandCandidate err = %v, want %v", err, CodeUnsupported)
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Code != CodeUnsupported {
		t.Fatal("unsupported error is not a typed *Error")
	}
}

func TestResolverNewResolverCanonicalizesRoots(t *testing.T) {
	real := t.TempDir()
	linkDir := t.TempDir()
	link := filepath.Join(linkDir, "root-link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	// A root that is a symlink to a directory is canonicalized; a missing root
	// is skipped; duplicates collapse preserving order; "/" is refused.
	resolver := NewResolver([]string{link, missing, real, "/", "  "}, nil)
	roots := resolver.HostExecutableRoots()
	if len(roots) != 1 || roots[0] != canonical(t, real) {
		t.Fatalf("roots = %v, want [%s]", roots, canonical(t, real))
	}
	if got := NewResolver(nil, nil).ForbiddenRoots(); len(got) != 0 {
		t.Fatalf("forbidden roots = %v", got)
	}
	if Supported() {
		// Default platform gate on the test host.
		exec := writeExecutable(t, real, "node", 0o755)
		if _, err := resolver.ResolveCommand("node"); err != nil {
			t.Fatalf("resolve command via canonicalized root: %v", err)
		}
		if _, err := resolver.ResolveExecutable(exec); err != nil {
			t.Fatalf("resolve executable via canonicalized root: %v", err)
		}
	}
}

// TestResolverForbiddenRootMissingCanonicalizesSymlinkPrefix pins the lazy CAS
// forbidden root case: the forbidden directory does not exist at build time
// (a missing /tmp/... path on macOS canonicalizes to /private/tmp/... once it
// is created), so a later executable created inside it must still be refused.
func TestResolverForbiddenRootMissingCanonicalizesSymlinkPrefix(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	outside := t.TempDir()
	// A symlinked parent directory: the forbidden root is created after the
	// resolver is built, under the real parent, while the configured root names
	// the link path.
	realParent := t.TempDir()
	linkParent := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(realParent, linkParent); err != nil {
		t.Fatal(err)
	}
	forbidden := filepath.Join(linkParent, "cas")
	resolver := NewResolver([]string{root}, []string{forbidden})
	// Create the forbidden directory afterwards (lazy CAS dir) through the real
	// path and place an executable inside; the root link resolves to it.
	if err := os.MkdirAll(filepath.Join(realParent, "cas"), 0o755); err != nil {
		t.Fatal(err)
	}
	exec := writeExecutable(t, filepath.Join(realParent, "cas"), "tool", 0o755)
	if _, err := resolver.ResolveExecutable(exec); CodeOf(err) != CodeForbiddenRoot {
		t.Fatalf("lazily created forbidden root exec err = %v, want %v", err, CodeForbiddenRoot)
	}
	// The same executable referenced through the symlinked path is refused too.
	viaLink := filepath.Join(linkParent, "cas", "tool")
	if _, err := resolver.ResolveExecutable(viaLink); CodeOf(err) != CodeForbiddenRoot {
		t.Fatalf("forbidden exec through link err = %v, want %v", err, CodeForbiddenRoot)
	}
	// A ResolveCommand search whose root entry is the forbidden executable.
	rootWithLink := t.TempDir()
	if err := os.Symlink(filepath.Join(realParent, "cas", "tool"), filepath.Join(rootWithLink, "tool")); err != nil {
		t.Fatal(err)
	}
	if _, err := NewResolver([]string{rootWithLink}, []string{forbidden}).ResolveCommand("tool"); CodeOf(err) != CodeForbiddenRoot {
		t.Fatalf("command through forbidden link err = %v, want %v", err, CodeForbiddenRoot)
	}
	_ = outside
	_ = exec
}

// TestResolverForbiddenRootRenamedAndSymlinkedAfterBuild pins the swap: a
// forbidden root exists at build time, is renamed away and replaced by a
// symlink to another directory inside the host root afterwards; an executable
// inside the new target resolves inside the host root and would be accepted
// unless the forbidden root is re-canonicalized at decision time.
func TestResolverForbiddenRootRenamedAndSymlinkedAfterBuild(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	forbidden := filepath.Join(root, "private-real")
	if err := os.MkdirAll(forbidden, 0o755); err != nil {
		t.Fatal(err)
	}
	resolver := NewResolver([]string{root}, []string{forbidden})
	// Rename the forbidden directory to a sibling inside the host root and
	// replace its old name with a symlink pointing at the new location.
	renamed := filepath.Join(root, "private-renamed")
	if err := os.Rename(forbidden, renamed); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(renamed, forbidden); err != nil {
		t.Fatal(err)
	}
	// The executable sits inside the renamed forbidden tree and is reachable
	// through the host root via the symlink: canonical form is inside root, so
	// only the live forbidden re-resolution refuses it.
	secret := writeExecutable(t, renamed, "secret", 0o755)
	if _, err := resolver.ResolveExecutable(secret); CodeOf(err) != CodeForbiddenRoot {
		t.Fatalf("renamed forbidden root exec err = %v, want %v", err, CodeForbiddenRoot)
	}
	viaSwap := filepath.Join(forbidden, "secret")
	if _, err := resolver.ResolveExecutable(viaSwap); CodeOf(err) != CodeForbiddenRoot {
		t.Fatalf("symlinked forbidden root exec err = %v, want %v", err, CodeForbiddenRoot)
	}
	if _, err := resolver.ResolveCommand("secret"); err == nil {
		t.Fatal("ResolveCommand accepted an executable inside the renamed/symlinked forbidden root")
	}
}

// TestCommandNamesUnsupportedPlatformEnumeratesRegularFiles pins the Windows/js
// candidate scan (review B-P2): file modes there carry no 0o111 bit, so the
// unsupported path must enumerate regular files without the executable-bit
// check. A typed name then reaches the wrapper's typed unsupported answer.
func TestCommandNamesUnsupportedPlatformEnumeratesRegularFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "tool.exe"), []byte("not-a-real-binary"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolver := NewResolver([]string{root}, nil)
	withPlatform(t, false)
	names := resolver.CommandNames()
	found := false
	for _, name := range names {
		if name == "tool.exe" {
			found = true
		}
	}
	if !found {
		t.Fatalf("unsupported CommandNames = %v, want the regular file without 0o111", names)
	}
	// Windows roots hold tool.exe; a session types tool. The stem must be in
	// the view so it reaches the typed unsupported wrapper.
	if !containsCommandName(names, "tool") {
		t.Fatalf("unsupported CommandNames = %v, want the extensionless stem tool", names)
	}
	if got := unsupportedExecutableStem("NODE.EXE"); got != "NODE" {
		t.Fatalf("unsupportedExecutableStem(NODE.EXE) = %q, want NODE", got)
	}
	if got := unsupportedExecutableStem("node"); got != "" {
		t.Fatalf("unsupportedExecutableStem(node) = %q, want empty", got)
	}
	withPlatform(t, true)
	for _, name := range resolver.CommandNames() {
		if name == "tool.exe" {
			t.Fatal("supported CommandNames accepted a non-executable file")
		}
	}
}

func containsCommandName(names []string, target string) bool {
	for _, name := range names {
		if name == target {
			return true
		}
	}
	return false
}

// TestResolverExecutableSelector pins ResolveExecutableSelector: a bare or
// relative selector resolves uniquely inside the configured host executable
// roots (the tenant-facing policy view publishes basenames), an ambiguous
// selector across roots is the typed CodeAmbiguous refusal, no roots is
// CodeNoRoots, parent traversal is CodeInvalid, and containment still refuses
// an escaping binary.
func TestResolverExecutableSelector(t *testing.T) {
	requireSupported(t)
	first := t.TempDir()
	second := t.TempDir()
	node := writeExecutable(t, first, "node", 0o755)
	writeExecutable(t, second, "git", 0o755)
	writeExecutable(t, first, "git", 0o755)
	sub := filepath.Join(first, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	tool := writeExecutable(t, sub, "tool", 0o755)
	resolver := NewResolver([]string{first, second}, nil)

	// Unique basename resolves to the canonical path (same form a stored
	// absolute pin uses).
	got, err := resolver.ResolveExecutableSelector("node")
	if err != nil || got != canonical(t, node) {
		t.Fatalf("unique basename node = %q %v, want %q", got, err, canonical(t, node))
	}
	// Relative selector inside a root resolves too.
	got, err = resolver.ResolveExecutableSelector("sub/tool")
	if err != nil || got != canonical(t, tool) {
		t.Fatalf("relative selector sub/tool = %q %v, want %q", got, err, canonical(t, tool))
	}
	// Absolute path still works (unchanged semantics).
	got, err = resolver.ResolveExecutableSelector(node)
	if err != nil || got != canonical(t, node) {
		t.Fatalf("absolute selector node = %q %v, want %q", got, err, canonical(t, node))
	}
	// A basename present in two roots with distinct canonical binaries is
	// ambiguous and typed: the caller must pass an absolute path.
	if _, err := resolver.ResolveExecutableSelector("git"); CodeOf(err) != CodeAmbiguous {
		t.Fatalf("ambiguous basename git err = %v, want %v", err, CodeAmbiguous)
	}
	// The same binary reachable through two roots is one match, not ambiguous.
	linkRoot := t.TempDir()
	if err := os.Symlink(node, filepath.Join(linkRoot, "node")); err != nil {
		t.Fatal(err)
	}
	same := NewResolver([]string{first, linkRoot}, nil)
	if got, err := same.ResolveExecutableSelector("node"); err != nil || got != canonical(t, node) {
		t.Fatalf("same binary through two roots = %q %v, want %q", got, err, canonical(t, node))
	}
	// Missing basename, empty selector and parent traversal are CodeInvalid.
	for _, selector := range []string{"missing", "", "   ", "../node", "sub/../node", "/"} {
		if _, err := resolver.ResolveExecutableSelector(selector); CodeOf(err) != CodeInvalid {
			t.Fatalf("selector %q err = %v, want %v", selector, err, CodeInvalid)
		}
	}
	// No roots configured cannot resolve a relative selector: typed CodeNoRoots.
	if _, err := NewResolver(nil, nil).ResolveExecutableSelector("node"); CodeOf(err) != CodeNoRoots {
		t.Fatalf("no-roots selector err = %v, want %v", err, CodeNoRoots)
	}
	// Containment still applies: a binary inside a forbidden root is refused.
	forbidden := filepath.Join(first, "private")
	if err := os.MkdirAll(forbidden, 0o755); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, forbidden, "secret", 0o755)
	forbiddenResolver := NewResolver([]string{first}, []string{forbidden})
	if _, err := forbiddenResolver.ResolveExecutableSelector("private/secret"); CodeOf(err) != CodeForbiddenRoot {
		t.Fatalf("forbidden relative selector err = %v, want %v", err, CodeForbiddenRoot)
	}
}

// TestResolverRelativeSelector pins RelativeSelector: a root-relative display
// selector that never contains an absolute path or root directory name — the
// basename for a direct-under-root binary, "sub/tool" for a nested binary, and
// "" for an empty/outside/root path.
func TestResolverRelativeSelector(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	node := writeExecutable(t, root, "node", 0o755)
	nestedDir := filepath.Join(root, "sub")
	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tool := writeExecutable(t, nestedDir, "tool", 0o755)
	outside := writeExecutable(t, t.TempDir(), "outside", 0o755)
	resolver := NewResolver([]string{root}, nil)
	if got := resolver.RelativeSelector(node); got != "node" {
		t.Fatalf("direct selector = %q, want node", got)
	}
	if got := resolver.RelativeSelector(tool); got != "sub/tool" {
		t.Fatalf("nested selector = %q, want sub/tool", got)
	}
	for _, path := range []string{"", root, outside, "/", "not-absolute"} {
		if got := resolver.RelativeSelector(path); got != "" {
			t.Fatalf("RelativeSelector(%q) = %q, want empty", path, got)
		}
	}
	// Without configured roots no relative selector is invented (the view falls
	// back to the basename; the write surface refuses typed).
	if got := NewResolver(nil, nil).RelativeSelector(node); got != "" {
		t.Fatalf("no-roots selector = %q, want empty", got)
	}
}

// TestResolverSelectorRoundTripSubdirectoryAndAmbiguous pins the round-trip
// design: a nested binary's root-relative display selector ("sub/tool")
// resolves back to the same canonical path, and a same-name binary in two
// roots is refused typed (cross-root ambiguity requires an absolute path).
func TestResolverSelectorRoundTripSubdirectoryAndAmbiguous(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	tool := writeExecutable(t, sub, "tool", 0o755)
	resolver := NewResolver([]string{root}, nil)
	selector := resolver.RelativeSelector(tool)
	if selector != "sub/tool" {
		t.Fatalf("nested selector = %q, want sub/tool", selector)
	}
	canonical, err := resolver.ResolveExecutableSelector(selector)
	if err != nil || canonical != canonicalOf(t, tool) {
		t.Fatalf("nested selector round-trip = %q %v, want %q", canonical, err, canonicalOf(t, tool))
	}
	// Two roots, same relative selector, distinct binaries: typed ambiguous.
	first, second := t.TempDir(), t.TempDir()
	writeExecutable(t, first, "node", 0o755)
	writeExecutable(t, second, "node", 0o755)
	two := NewResolver([]string{first, second}, nil)
	if _, err := two.ResolveExecutableSelector("node"); CodeOf(err) != CodeAmbiguous {
		t.Fatalf("cross-root ambiguous selector err = %v, want %v", err, CodeAmbiguous)
	}
	// Absolute selector with no configured roots is typed no_roots.
	noRoots := NewResolver(nil, nil)
	if _, err := noRoots.ResolveExecutableSelector(filepath.Join(first, "node")); CodeOf(err) != CodeNoRoots {
		t.Fatalf("no-roots absolute selector err = %v, want %v", err, CodeNoRoots)
	}
}

func canonicalOf(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}
