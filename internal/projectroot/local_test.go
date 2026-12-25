package projectroot

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func newTestProject(t *testing.T, quotaBytes int64, quotaEntries int) (*LocalProject, string) {
	t.Helper()
	root := t.TempDir()
	project, err := NewLocal(LocalOptions{
		ProjectID:    "project-1",
		ProjectRoot:  root,
		Product:      "acme",
		QuotaBytes:   quotaBytes,
		QuotaEntries: quotaEntries,
	})
	if err != nil {
		t.Fatalf("new local project: %v", err)
	}
	return project, root
}

func TestLocalProjectLayoutAndScopedRoot(t *testing.T) {
	project, root := newTestProject(t, 0, 0)
	rootHandle, err := project.PluginDataRoot(context.Background(), "vendor.plugin")
	if err != nil {
		t.Fatalf("plugin data root: %v", err)
	}
	base := filepath.Join(root, ".keel", "products", "acme", "plugins", "vendor.plugin")
	for _, dir := range []string{"data", "cache", "migrations"} {
		info, err := os.Stat(filepath.Join(base, dir))
		if err != nil || !info.IsDir() {
			t.Fatalf("%s missing: %v", dir, err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
			t.Fatalf("%s mode = %o, want 0700", dir, info.Mode().Perm())
		}
	}
	manifest, err := os.ReadFile(filepath.Join(base, "migrations", "manifest.json"))
	if err != nil || string(manifest) != defaultManifest {
		t.Fatalf("manifest = %q err=%v", manifest, err)
	}
	if err := rootHandle.Write(context.Background(), "data/state.json", []byte(`{"v":1}`), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	payload, err := rootHandle.Read(context.Background(), "data/state.json")
	if err != nil || string(payload) != `{"v":1}` {
		t.Fatalf("read = %q err=%v", payload, err)
	}
	entry, err := rootHandle.Stat(context.Background(), "data/state.json")
	if err != nil || entry.IsDir || entry.Size != int64(len(`{"v":1}`)) {
		t.Fatalf("stat = %+v err=%v", entry, err)
	}
	entries, err := rootHandle.List(context.Background(), "data")
	if err != nil || len(entries) != 1 || entries[0].Name != "state.json" {
		t.Fatalf("list data = %+v err=%v", entries, err)
	}
	top, err := rootHandle.List(context.Background(), "")
	if err != nil || len(top) < 3 {
		t.Fatalf("list root = %+v err=%v", top, err)
	}
	if err := rootHandle.Replace(context.Background(), "data/state.json", []byte(`{"v":2}`), 0o600); err != nil {
		t.Fatalf("replace: %v", err)
	}
	payload, _ = rootHandle.Read(context.Background(), "data/state.json")
	if string(payload) != `{"v":2}` {
		t.Fatalf("replace content = %q", payload)
	}
	if err := rootHandle.Remove(context.Background(), "data/state.json"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := rootHandle.Read(context.Background(), "data/state.json"); !errors.Is(err, ErrNotExist) {
		t.Fatalf("read removed = %v, want ErrNotExist", err)
	}
	if project.ID() != "project-1" || project.Kind() != RootLocal {
		t.Fatalf("project identity = %q/%q", project.ID(), project.Kind())
	}
	if !rootHandle.Capabilities().AtomicReplace || !rootHandle.Capabilities().Quota {
		t.Fatalf("capabilities = %+v", rootHandle.Capabilities())
	}
}

func TestLocalProjectRejectsUnsafePaths(t *testing.T) {
	project, _ := newTestProject(t, 0, 0)
	root, err := project.PluginDataRoot(context.Background(), "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		"../other/data.txt",
		"data/../../escape.txt",
		"/etc/passwd",
		"data/\x00.txt",
		"data/CON",
		"data/aux.txt",
		"data/trailing.",
	} {
		t.Run(rel, func(t *testing.T) {
			if err := root.Write(context.Background(), rel, []byte("x"), 0o600); !errors.Is(err, ErrInvalidPath) && !errors.Is(err, ErrCrossPlugin) {
				t.Fatalf("write %q = %v", rel, err)
			}
		})
	}
	if err := root.Write(context.Background(), "", []byte("x"), 0o600); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("write root = %v", err)
	}
	other, err := project.PluginDataRoot(context.Background(), "vendor.other")
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Write(context.Background(), "data/secret.txt", []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Read(context.Background(), "../vendor.other/data/secret.txt"); !errors.Is(err, ErrCrossPlugin) {
		t.Fatalf("cross-plugin read = %v", err)
	}
}

func TestLocalProjectRefusesSymlinks(t *testing.T) {
	project, _ := newTestProject(t, 0, 0)
	root, err := project.PluginDataRoot(context.Background(), "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(project.base, "plugins", "vendor.plugin", "data")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(base, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Read(context.Background(), "data/link"); !errors.Is(err, ErrSymlink) {
		t.Fatalf("read symlink = %v", err)
	}
	if err := root.Write(context.Background(), "data/dir/file.txt", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "outside")); err != nil {
		t.Fatal(err)
	}
	if err := root.Write(context.Background(), "data/outside/new.txt", []byte("x"), 0o600); !errors.Is(err, ErrSymlink) {
		t.Fatalf("write through symlink = %v", err)
	}
}

func TestLocalProjectQuota(t *testing.T) {
	project, _ := newTestProject(t, 5, 1)
	root, err := project.PluginDataRoot(context.Background(), "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Write(context.Background(), "data/a.txt", []byte("123456"), 0o600); !errors.Is(err, ErrQuota) {
		t.Fatalf("oversize write = %v", err)
	}
	if err := root.Write(context.Background(), "data/a.txt", []byte("12345"), 0o600); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := root.Write(context.Background(), "data/b.txt", []byte("x"), 0o600); !errors.Is(err, ErrQuota) {
		t.Fatalf("entry quota = %v", err)
	}
	if err := root.Write(context.Background(), "cache/b.txt", []byte("unbounded"), 0o600); err != nil {
		t.Fatalf("cache write should bypass quota: %v", err)
	}
	if err := root.Write(context.Background(), "data/a.txt", []byte("12345"), 0o600); err != nil {
		t.Fatalf("rewrite same file: %v", err)
	}
	used, limit, err := root.Quota(context.Background())
	if err != nil || used != 5 || limit != 5 {
		t.Fatalf("quota = %d/%d err=%v", used, limit, err)
	}
}

func TestLocalProjectExportExcludesCache(t *testing.T) {
	project, _ := newTestProject(t, 0, 0)
	root, err := project.PluginDataRoot(context.Background(), "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Write(context.Background(), "data/keep.txt", []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := root.Write(context.Background(), "cache/drop.txt", []byte("drop"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	if err := project.Export(context.Background(), &buffer, ExportOptions{}); err != nil {
		t.Fatal(err)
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
	if names["plugins/vendor.plugin/data/keep.txt"] != "keep" {
		t.Fatalf("export = %v", names)
	}
	if _, exists := names["plugins/vendor.plugin/migrations/manifest.json"]; !exists {
		t.Fatalf("export missing migration manifest: %v", names)
	}
	for name := range names {
		if strings.Contains(name, "cache") {
			t.Fatalf("cache leaked into export: %s", name)
		}
	}
	if err := project.Export(context.Background(), io.Discard, ExportOptions{IncludeCache: true}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("include cache = %v", err)
	}
}

func TestLocalProjectPurgeAndPreserve(t *testing.T) {
	project, rootDir := newTestProject(t, 0, 0)
	root, err := project.PluginDataRoot(context.Background(), "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Write(context.Background(), "data/keep.txt", []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	pluginDir := filepath.Join(rootDir, ".keel", "products", "acme", "plugins", "vendor.plugin")
	if _, err := os.Stat(filepath.Join(pluginDir, "data", "keep.txt")); err != nil {
		t.Fatalf("data missing before purge: %v", err)
	}
	if err := project.PurgePlugin(context.Background(), "vendor.plugin"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pluginDir); !os.IsNotExist(err) {
		t.Fatalf("plugin root survived purge: %v", err)
	}
	recreated, err := project.PluginDataRoot(context.Background(), "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recreated.Read(context.Background(), "data/keep.txt"); !errors.Is(err, ErrNotExist) {
		t.Fatalf("regenerated root reads old data: %v", err)
	}
}
