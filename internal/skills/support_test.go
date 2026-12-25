package skills

// Tests for the linked-file resolver (change keel-skills-official-plugin):
// support-root allowlist, traversal refusal, symlink containment, size and
// text limits, and the linkedFiles inventory.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSupportFile(t *testing.T, dir, rel string, content []byte) string {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResolveSupportFileHappyPathPerRoot(t *testing.T) {
	dir := t.TempDir()
	// AbsolutePath is the resolved host path (the skill directory survives
	// EvalSymlinks too, so compare against the resolved root).
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range SupportRoots {
		writeSupportFile(t, dir, root+"/file.md", []byte("content of "+root))
	}
	for _, root := range SupportRoots {
		resolved, err := ResolveSupportFile(dir, root+"/file.md")
		if err != nil {
			t.Fatalf("%s: %v", root, err)
		}
		if resolved.Path != root+"/file.md" {
			t.Fatalf("%s: path = %q", root, resolved.Path)
		}
		want := "content of " + root
		if resolved.Content != want {
			t.Fatalf("%s: content = %q, want %q", root, resolved.Content, want)
		}
		if resolved.Bytes != int64(len(want)) {
			t.Fatalf("%s: bytes = %d, want %d", root, resolved.Bytes, len(want))
		}
		if resolved.AbsolutePath != filepath.Join(realDir, filepath.FromSlash(root+"/file.md")) {
			t.Fatalf("%s: absolute = %q", root, resolved.AbsolutePath)
		}
	}
}

func TestResolveSupportFileNestedPath(t *testing.T) {
	dir := t.TempDir()
	writeSupportFile(t, dir, "references/guides/deep.md", []byte("deep"))
	resolved, err := ResolveSupportFile(dir, "references/guides/deep.md")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Content != "deep" {
		t.Fatalf("content = %q", resolved.Content)
	}
}

func TestResolveSupportFileRefusesBadPaths(t *testing.T) {
	dir := t.TempDir()
	writeSupportFile(t, dir, "references/api.md", []byte("api"))
	cases := map[string]struct {
		path string
		want error
	}{
		"parent traversal":     {"../secret", ErrSupportPathInvalid},
		"traversal in middle":  {"references/../secret", ErrSupportPathInvalid},
		"absolute path":        {"/etc/passwd", ErrSupportPathInvalid},
		"parent-relative":      {"references/../../secret", ErrSupportPathInvalid},
		"NUL byte":             {"references/api\x00.md", ErrSupportPathInvalid},
		"backslash":            {`references\api.md`, ErrSupportPathInvalid},
		"empty":                {"", ErrSupportPathInvalid},
		"root only":            {"references", ErrSupportPathInvalid},
		"unsupported root":     {"docs/api.md", ErrSupportPathInvalid},
		"SKILL.md itself":      {"SKILL.md", ErrSupportPathInvalid},
		"hidden name":          {"references/.secret.md", ErrSupportPathInvalid},
		"node_modules segment": {"references/node_modules/x.md", ErrSupportPathInvalid},
		"missing file":         {"references/nope.md", ErrSupportFileNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ResolveSupportFile(dir, tc.path)
			if !errors.Is(err, tc.want) {
				t.Fatalf("ResolveSupportFile(%q) = %v, want %v", tc.path, err, tc.want)
			}
		})
	}
}

func TestResolveSupportFileRefusesFileSymlink(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	writeSupportFile(t, outside, "secret.md", []byte("secret"))
	if err := os.MkdirAll(filepath.Join(dir, "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(dir, "references", "link.md")); err != nil {
		t.Fatal(err)
	}
	_, err := ResolveSupportFile(dir, "references/link.md")
	if !errors.Is(err, ErrSupportFileNotFound) {
		t.Fatalf("symlinked file = %v, want ErrSupportFileNotFound", err)
	}
}

func TestResolveSupportFileRefusesSymlinkedSupportRoot(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	writeSupportFile(t, outside, "secret.md", []byte("secret"))
	// The support root itself is a symlink to a directory outside the skill:
	// the lexical path is fine, the resolved target is not.
	if err := os.Symlink(outside, filepath.Join(dir, "references")); err != nil {
		t.Fatal(err)
	}
	_, err := ResolveSupportFile(dir, "references/secret.md")
	if !errors.Is(err, ErrSupportFileNotFound) {
		t.Fatalf("escaped support root = %v, want ErrSupportFileNotFound", err)
	}
}

func TestResolveSupportFileRefusesNonRegularFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "references", "dir.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := ResolveSupportFile(dir, "references/dir.md")
	if !errors.Is(err, ErrSupportFileNotFound) {
		t.Fatalf("directory as file = %v, want ErrSupportFileNotFound", err)
	}
}

func TestResolveSupportFileRefusesOversize(t *testing.T) {
	dir := t.TempDir()
	large := []byte(strings.Repeat("a", MaxSupportFileBytes+1))
	writeSupportFile(t, dir, "references/big.md", large)
	_, err := ResolveSupportFile(dir, "references/big.md")
	if !errors.Is(err, ErrSupportFileTooLarge) {
		t.Fatalf("oversize = %v, want ErrSupportFileTooLarge", err)
	}
	// At the limit is allowed.
	writeSupportFile(t, dir, "references/limit.md", []byte(strings.Repeat("a", MaxSupportFileBytes)))
	if _, err := ResolveSupportFile(dir, "references/limit.md"); err != nil {
		t.Fatalf("file at the limit: %v", err)
	}
}

func TestResolveSupportFileRefusesBinary(t *testing.T) {
	dir := t.TempDir()
	writeSupportFile(t, dir, "assets/image.png", []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a})
	_, err := ResolveSupportFile(dir, "assets/image.png")
	if !errors.Is(err, ErrSupportFileNotText) {
		t.Fatalf("binary = %v, want ErrSupportFileNotText", err)
	}
}

func TestListSupportFilesInventory(t *testing.T) {
	dir := t.TempDir()
	writeSupportFile(t, dir, "references/b.md", []byte("b"))
	writeSupportFile(t, dir, "references/a.md", []byte("a"))
	writeSupportFile(t, dir, "references/guides/deep.md", []byte("deep"))
	writeSupportFile(t, dir, "templates/plan.md", []byte("plan"))
	writeSupportFile(t, dir, "scripts/run.sh", []byte("#!/bin/sh\n"))
	writeSupportFile(t, dir, "references/.hidden.md", []byte("hidden"))
	writeSupportFile(t, dir, "references/node_modules/dep.md", []byte("dep"))

	files := ListSupportFiles(dir)
	if got := strings.Join(files["references"], ","); got != "a.md,b.md,guides/deep.md" {
		t.Fatalf("references = %q", got)
	}
	if got := strings.Join(files["templates"], ","); got != "plan.md" {
		t.Fatalf("templates = %q", got)
	}
	if got := strings.Join(files["scripts"], ","); got != "run.sh" {
		t.Fatalf("scripts = %q", got)
	}
	// assets/ is empty, so it must not appear: a plain view publishes only the
	// populated roots.
	if _, ok := files["assets"]; ok {
		t.Fatalf("empty root listed: %v", files)
	}
	if strings.Contains(strings.Join(files["references"], ","), "hidden") ||
		strings.Contains(strings.Join(files["references"], ","), "node_modules") {
		t.Fatalf("hidden/node_modules entries listed: %v", files)
	}
}

func TestListSupportFilesSkipsSymlinks(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	writeSupportFile(t, outside, "secret.md", []byte("secret"))
	if err := os.MkdirAll(filepath.Join(dir, "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(dir, "references", "link.md")); err != nil {
		t.Fatal(err)
	}
	writeSupportFile(t, dir, "references/real.md", []byte("real"))
	files := ListSupportFiles(dir)
	if got := strings.Join(files["references"], ","); got != "real.md" {
		t.Fatalf("references = %q, want only the regular file", got)
	}
}

func TestListSupportFilesMissingDirectory(t *testing.T) {
	files := ListSupportFiles(filepath.Join(t.TempDir(), "does-not-exist"))
	if len(files) != 0 {
		t.Fatalf("missing skill dir = %v, want empty", files)
	}
}
