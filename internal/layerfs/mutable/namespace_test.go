package mutable

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openTestNamespace(t *testing.T) *Namespace {
	t.Helper()
	namespace, err := Open(t.TempDir(), Options{})
	if err != nil {
		t.Fatalf("open namespace: %v", err)
	}
	t.Cleanup(func() { _ = namespace.Close() })
	return namespace
}

func TestRootLayoutAndRevision(t *testing.T) {
	namespace := openTestNamespace(t)
	root, err := namespace.Root("acme.plugin")
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	entries, err := root.List(context.Background(), "")
	if err != nil {
		t.Fatalf("list root: %v", err)
	}
	names := map[string]bool{}
	for _, entry := range entries {
		names[entry.Name] = entry.Dir
	}
	for _, dir := range []string{"data", "cache", "migrations"} {
		if !names[dir] {
			t.Fatalf("layout missing %s: %+v", dir, entries)
		}
	}
	manifest, err := root.Read(context.Background(), "migrations/manifest.json")
	if err != nil || string(manifest) != "{\"schemaVersion\":0}\n" {
		t.Fatalf("manifest = %q err=%v", manifest, err)
	}
	first, err := root.Revision()
	if err != nil || first == 0 {
		t.Fatalf("revision = %d err=%v", first, err)
	}
	if err := root.Write(context.Background(), "data/a.txt", []byte("one"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	second, err := root.Revision()
	if err != nil || second <= first {
		t.Fatalf("revision after write = %d (first %d) err=%v", second, first, err)
	}
	if err := root.Replace(context.Background(), "data/a.txt", []byte("two"), 0o640); err != nil {
		t.Fatalf("replace: %v", err)
	}
	raw, err := root.Read(context.Background(), "data/a.txt")
	if err != nil || string(raw) != "two" {
		t.Fatalf("read = %q err=%v", raw, err)
	}
	entry, err := root.Stat(context.Background(), "data/a.txt")
	if err != nil || entry.Size != 3 || entry.Mode.Perm() != 0o640 {
		t.Fatalf("stat = %+v err=%v", entry, err)
	}
}

func TestRootPersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	namespace, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	root, err := namespace.Root("acme.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Write(context.Background(), "data/state.json", []byte(`{"v":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	revision, _ := root.Revision()
	if err := namespace.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	again, err := reopened.Root("acme.plugin")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := again.Read(context.Background(), "data/state.json")
	if err != nil || string(raw) != `{"v":1}` {
		t.Fatalf("read after reopen = %q err=%v", raw, err)
	}
	if got, _ := again.Revision(); got != revision {
		t.Fatalf("revision after reopen = %d, want %d", got, revision)
	}
}

func TestRootRemoveAndUnsafePaths(t *testing.T) {
	namespace := openTestNamespace(t)
	root, err := namespace.Root("acme.plugin")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := root.Write(ctx, "data/a.txt", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := root.Remove(ctx, "data"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("remove non-empty dir = %v", err)
	}
	if err := root.Remove(ctx, "data/a.txt"); err != nil {
		t.Fatalf("remove file: %v", err)
	}
	if _, err := root.Read(ctx, "data/a.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read removed = %v", err)
	}
	for _, rel := range []string{"../x", "data/../x", "/etc/passwd", "data/\x00", "data//x", "./data/x"} {
		if _, err := root.Read(ctx, rel); !errors.Is(err, ErrInvalid) {
			t.Fatalf("read %q = %v", rel, err)
		}
	}
}

func TestNamespaceExportImportAndPurge(t *testing.T) {
	namespace := openTestNamespace(t)
	ctx := context.Background()
	root, err := namespace.Root("acme.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Write(ctx, "data/keep.txt", []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := root.Write(ctx, "cache/drop.txt", []byte("drop"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	if err := namespace.Export(ctx, &buffer); err != nil {
		t.Fatalf("export: %v", err)
	}
	names := map[string]string{}
	reader := tar.NewReader(bytes.NewReader(buffer.Bytes()))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(reader)
		names[header.Name] = string(data)
	}
	if names["plugins/acme.plugin/data/keep.txt"] != "keep" {
		t.Fatalf("export = %v", names)
	}
	if _, exists := names["plugins/acme.plugin/migrations/manifest.json"]; !exists {
		t.Fatalf("export missing manifest: %v", names)
	}
	for name := range names {
		if bytes.Contains([]byte(name), []byte("/cache/")) {
			t.Fatalf("cache leaked into export: %s", name)
		}
	}
	if err := namespace.Purge("acme.plugin"); err != nil {
		t.Fatal(err)
	}
	if _, err := namespace.Manifest("acme.plugin"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("manifest after purge = %v", err)
	}
	if err := namespace.Import(ctx, bytes.NewReader(buffer.Bytes())); err != nil {
		t.Fatalf("import: %v", err)
	}
	restored, err := namespace.Root("acme.plugin")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := restored.Read(ctx, "data/keep.txt")
	if err != nil || string(raw) != "keep" {
		t.Fatalf("restored = %q err=%v", raw, err)
	}
	if _, err := restored.Read(ctx, "cache/drop.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cache restored by import: %v", err)
	}
}

func TestNamespaceRejectsUnsafeImportEntries(t *testing.T) {
	namespace := openTestNamespace(t)
	build := func(name string) *bytes.Buffer {
		var buffer bytes.Buffer
		writer := tar.NewWriter(&buffer)
		_ = writer.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o600, Size: 1})
		_, _ = writer.Write([]byte("x"))
		_ = writer.Close()
		return &buffer
	}
	for _, name := range []string{
		"../escape.txt",
		"plugins/acme/../../escape.txt",
		"plugins/acme/data/ok.txt", // accepted shape but unsafe id below? no: this is valid
	} {
		err := namespace.Import(context.Background(), bytes.NewReader(build(name).Bytes()))
		if err != nil && name == "plugins/acme/data/ok.txt" {
			t.Fatalf("valid import refused: %v", err)
		}
		if name != "plugins/acme/data/ok.txt" && err == nil {
			t.Fatalf("unsafe import %q was accepted", name)
		}
	}
	// A valid entry but a reserved/unsafe plugin id is refused.
	if err := namespace.Import(context.Background(), bytes.NewReader(build("plugins/../data/x.txt").Bytes())); err == nil {
		t.Fatal("traversal plugin id accepted")
	}
}

func TestNamespacePluginListAndPointerAtomicity(t *testing.T) {
	dir := t.TempDir()
	namespace, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer namespace.Close()
	if _, err := namespace.Root("acme.one"); err != nil {
		t.Fatal(err)
	}
	if _, err := namespace.Root("acme.two"); err != nil {
		t.Fatal(err)
	}
	plugins, err := namespace.Plugins()
	if err != nil || len(plugins) != 2 || plugins[0] != "acme.one" || plugins[1] != "acme.two" {
		t.Fatalf("plugins = %v err=%v", plugins, err)
	}
	// The pointer is a regular file under pointers/, never a partially written
	// temp file visible under a .json name.
	entries, err := os.ReadDir(filepath.Join(dir, pointerDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			t.Fatalf("unexpected pointer artifact %q", entry.Name())
		}
	}
}

func TestDeepOrInvalidPluginPathsAreRejectedBeforePersisting(t *testing.T) {
	namespace := openTestNamespace(t)
	root, err := namespace.Root("acme.plugin")
	if err != nil {
		t.Fatal(err)
	}
	deep := strings.Repeat("data/", maxTreeDepth) + "x"
	if err := root.Write(context.Background(), deep, []byte("x"), 0o600); !errors.Is(err, ErrInvalid) {
		t.Fatalf("deep write = %v, want ErrInvalid", err)
	}
	if err := root.Write(context.Background(), strings.Repeat("a", 5000), []byte("x"), 0o600); !errors.Is(err, ErrInvalid) {
		t.Fatalf("long write = %v, want ErrInvalid", err)
	}
	if _, err := root.List(context.Background(), "data"); err != nil {
		t.Fatalf("root became unreadable after rejected writes: %v", err)
	}
	if _, err := namespace.Root("A"); err == nil {
		t.Fatal("invalid plugin id was accepted")
	}
}
