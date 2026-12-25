package projectroot

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// fixture is one adapter under the shared conformance suite.
type fixture struct {
	name    string
	project ProjectHandle
	cleanup func()
}

func localFixture(t *testing.T, quota Quota) fixture {
	t.Helper()
	project, err := NewLocal(LocalOptions{
		ProjectID: "project-local", ProjectRoot: t.TempDir(), Product: "acme",
		QuotaBytes: quota.Bytes, QuotaEntries: quota.Entries,
	})
	if err != nil {
		t.Fatalf("new local: %v", err)
	}
	return fixture{name: "local", project: project}
}

func layerFSFixture(t *testing.T, quota Quota) fixture {
	t.Helper()
	project, err := NewLayerFS(LayerFSOptions{
		ProjectID: "project-layerfs", ProjectRoot: t.TempDir(), Product: "acme",
		QuotaBytes: quota.Bytes, QuotaEntries: quota.Entries,
	})
	if err != nil {
		t.Fatalf("new layerfs: %v", err)
	}
	return fixture{name: "layerfs", project: project, cleanup: func() { _ = project.Close() }}
}

func remoteFixture(t *testing.T, quota Quota) fixture {
	t.Helper()
	local, err := NewLocal(LocalOptions{ProjectID: "project-remote", ProjectRoot: t.TempDir(), Product: "acme"})
	if err != nil {
		t.Fatalf("new remote server project: %v", err)
	}
	server := httptest.NewServer(mustRemoteHandler(t, local))
	project, err := NewRemote(RemoteOptions{
		ProjectID: "project-remote", BaseURL: server.URL, Token: "test-token",
		QuotaFor: func(string) Quota { return quota },
	})
	if err != nil {
		server.Close()
		t.Fatalf("new remote: %v", err)
	}
	return fixture{name: "remote", project: project, cleanup: server.Close}
}

func mustRemoteHandler(t *testing.T, project ProjectHandle) http.Handler {
	t.Helper()
	handler, err := NewRemoteHandler(project, RemoteServerOptions{Token: "test-token"})
	if err != nil {
		t.Fatalf("remote handler: %v", err)
	}
	return handler
}

func allFixtures(t *testing.T, quota Quota) []fixture {
	t.Helper()
	return []fixture{localFixture(t, quota), layerFSFixture(t, quota), remoteFixture(t, quota)}
}

func runFixture(t *testing.T, f fixture) {
	t.Helper()
	defer func() {
		if f.cleanup != nil {
			f.cleanup()
		}
	}()
	t.Run(f.name, func(t *testing.T) {
		conformance(t, f.project)
	})
}

func conformance(t *testing.T, project ProjectHandle) {
	t.Helper()
	ctx := context.Background()
	root, err := project.PluginDataRoot(ctx, "vendor.plugin")
	if err != nil {
		t.Fatalf("plugin data root: %v", err)
	}
	entries, err := root.List(ctx, "")
	if err != nil {
		t.Fatalf("list root: %v", err)
	}
	found := map[string]bool{}
	for _, entry := range entries {
		found[entry.Name] = entry.IsDir
	}
	for _, dir := range []string{"data", "cache", "migrations"} {
		if !found[dir] {
			t.Fatalf("%s layout missing %s: %+v", project.Kind(), dir, entries)
		}
	}
	manifest, err := root.Read(ctx, "migrations/manifest.json")
	if err != nil || string(manifest) != defaultManifest {
		t.Fatalf("%s manifest = %q err=%v", project.Kind(), manifest, err)
	}

	if err := root.Write(ctx, "data/state.json", []byte(`{"v":1}`), 0o600); err != nil {
		t.Fatalf("%s write: %v", project.Kind(), err)
	}
	if raw, err := root.Read(ctx, "data/state.json"); err != nil || string(raw) != `{"v":1}` {
		t.Fatalf("%s read = %q err=%v", project.Kind(), raw, err)
	}
	if err := root.Replace(ctx, "data/state.json", []byte(`{"v":2}`), 0o600); err != nil {
		t.Fatalf("%s replace: %v", project.Kind(), err)
	}
	if raw, _ := root.Read(ctx, "data/state.json"); string(raw) != `{"v":2}` {
		t.Fatalf("%s replace content = %q", project.Kind(), raw)
	}
	entry, err := root.Stat(ctx, "data/state.json")
	if err != nil || entry.IsDir || entry.Size != int64(len(`{"v":2}`)) {
		t.Fatalf("%s stat = %+v err=%v", project.Kind(), entry, err)
	}
	listed, err := root.List(ctx, "data")
	if err != nil || len(listed) != 1 || listed[0].Name != "state.json" {
		t.Fatalf("%s list data = %+v err=%v", project.Kind(), listed, err)
	}

	for _, rel := range []string{
		"../other/data/x", "data/../../escape", "/etc/passwd", "data/\x00", "data/CON", "data/aux.txt", "data/trailing.",
	} {
		if err := root.Write(ctx, rel, []byte("x"), 0o600); err == nil {
			t.Fatalf("%s accepted unsafe path %q", project.Kind(), rel)
		}
	}
	if err := root.Write(ctx, "", []byte("x"), 0o600); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("%s write root = %v", project.Kind(), err)
	}

	other, err := project.PluginDataRoot(ctx, "vendor.other")
	if err != nil {
		t.Fatalf("%s other root: %v", project.Kind(), err)
	}
	if err := other.Write(ctx, "data/secret.txt", []byte("other"), 0o600); err != nil {
		t.Fatalf("%s other write: %v", project.Kind(), err)
	}
	if _, err := root.Read(ctx, "../vendor.other/data/secret.txt"); !errors.Is(err, ErrCrossPlugin) {
		t.Fatalf("%s cross-plugin read = %v", project.Kind(), err)
	}
	if _, err := root.Read(ctx, "data/secret.txt"); !errors.Is(err, ErrNotExist) {
		t.Fatalf("%s sibling data leaked = %v", project.Kind(), err)
	}

	// Concurrent replace + read: every read is one complete revision. Windows
	// opens files without delete sharing, so a reader and renameReplace cannot
	// overlap there; the platform's bounded behavior is documented instead of
	// asserting a Unix-equivalent guarantee in CI.
	if runtime.GOOS != "windows" {
		var wait sync.WaitGroup
		wait.Add(1)
		stop := make(chan struct{})
		var readErr error
		go func() {
			defer wait.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				raw, err := root.Read(ctx, "data/atomic.txt")
				if err != nil {
					if errors.Is(err, ErrNotExist) {
						continue
					}
					readErr = err
					return
				}
				if string(raw) != strings.Repeat("A", 1024) && string(raw) != strings.Repeat("B", 1024) {
					readErr = fmt.Errorf("partial read %d bytes", len(raw))
					return
				}
			}
		}()
		for i := 0; i < 20; i++ {
			payload := strings.Repeat("A", 1024)
			if i%2 == 1 {
				payload = strings.Repeat("B", 1024)
			}
			if err := root.Replace(ctx, "data/atomic.txt", []byte(payload), 0o600); err != nil {
				t.Fatalf("%s concurrent replace: %v", project.Kind(), err)
			}
		}
		close(stop)
		wait.Wait()
		if readErr != nil {
			t.Fatalf("%s concurrent read: %v", project.Kind(), readErr)
		}
	}

	if err := root.Write(ctx, "cache/drop.txt", []byte("drop"), 0o600); err != nil {
		t.Fatalf("%s cache write: %v", project.Kind(), err)
	}
	var exported bytes.Buffer
	if err := project.Export(ctx, &exported, ExportOptions{}); err != nil {
		t.Fatalf("%s export: %v", project.Kind(), err)
	}
	names := tarNames(t, exported.Bytes())
	if names["plugins/vendor.plugin/data/state.json"] != `{"v":2}` {
		t.Fatalf("%s export = %v", project.Kind(), names)
	}
	if _, ok := names["plugins/vendor.plugin/migrations/manifest.json"]; !ok {
		t.Fatalf("%s export missing manifest: %v", project.Kind(), names)
	}
	for name := range names {
		if strings.Contains(name, "/cache/") {
			t.Fatalf("%s cache leaked into export: %s", project.Kind(), name)
		}
	}
	if err := project.Export(ctx, io.Discard, ExportOptions{IncludeCache: true}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("%s include cache = %v", project.Kind(), err)
	}

	// Purge is explicit; import restores data/ and the migration manifest.
	purger, ok := project.(Purger)
	if !ok {
		t.Fatalf("%s does not implement Purger", project.Kind())
	}
	if err := purger.PurgePlugin(ctx, "vendor.plugin"); err != nil {
		t.Fatalf("%s purge: %v", project.Kind(), err)
	}
	recreated, err := project.PluginDataRoot(ctx, "vendor.plugin")
	if err != nil {
		t.Fatalf("%s recreate after purge: %v", project.Kind(), err)
	}
	if _, err := recreated.Read(ctx, "data/state.json"); !errors.Is(err, ErrNotExist) {
		t.Fatalf("%s data survived purge: %v", project.Kind(), err)
	}
	importer, ok := project.(Importer)
	if !ok {
		t.Fatalf("%s does not implement Importer", project.Kind())
	}
	if err := importer.Import(ctx, bytes.NewReader(exported.Bytes())); err != nil {
		t.Fatalf("%s import: %v", project.Kind(), err)
	}
	restored, err := project.PluginDataRoot(ctx, "vendor.plugin")
	if err != nil {
		t.Fatalf("%s restored root: %v", project.Kind(), err)
	}
	if raw, err := restored.Read(ctx, "data/state.json"); err != nil || string(raw) != `{"v":2}` {
		t.Fatalf("%s restored data = %q err=%v", project.Kind(), raw, err)
	}
	if raw, err := restored.Read(ctx, "migrations/manifest.json"); err != nil || string(raw) != defaultManifest {
		t.Fatalf("%s restored manifest = %q err=%v", project.Kind(), raw, err)
	}
}

func TestBackendConformance(t *testing.T) {
	for _, f := range allFixtures(t, Quota{}) {
		runFixture(t, f)
	}
}

func TestBackendQuotaConformance(t *testing.T) {
	for _, f := range allFixtures(t, Quota{Bytes: 5, Entries: 1}) {
		runFixtureFunc(t, f, func(t *testing.T, project ProjectHandle) {
			ctx := context.Background()
			root, err := project.PluginDataRoot(ctx, "vendor.plugin")
			if err != nil {
				t.Fatalf("plugin data root: %v", err)
			}
			if err := root.Write(ctx, "data/a.txt", []byte("123456"), 0o600); !errors.Is(err, ErrQuota) {
				t.Fatalf("%s oversize write = %v", project.Kind(), err)
			}
			if err := root.Write(ctx, "data/a.txt", []byte("12345"), 0o600); err != nil {
				t.Fatalf("%s first write: %v", project.Kind(), err)
			}
			if err := root.Write(ctx, "data/b.txt", []byte("x"), 0o600); !errors.Is(err, ErrQuota) {
				t.Fatalf("%s entry quota = %v", project.Kind(), err)
			}
			if err := root.Write(ctx, "cache/b.txt", []byte("unbounded"), 0o600); err != nil {
				t.Fatalf("%s cache should bypass quota: %v", project.Kind(), err)
			}
			used, limit, err := root.Quota(ctx)
			if err != nil || used != 5 || limit != 5 {
				t.Fatalf("%s quota = %d/%d err=%v", project.Kind(), used, limit, err)
			}
		})
	}
}

func runFixtureFunc(t *testing.T, f fixture, run func(*testing.T, ProjectHandle)) {
	t.Helper()
	defer func() {
		if f.cleanup != nil {
			f.cleanup()
		}
	}()
	t.Run(f.name, func(t *testing.T) { run(t, f.project) })
}

func TestLayerFSTreeRevisioning(t *testing.T) {
	project, err := NewLayerFS(LayerFSOptions{ProjectID: "p", ProjectRoot: t.TempDir(), Product: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	defer project.Close()
	ctx := context.Background()
	first, err := project.PluginDataRoot(ctx, "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Write(ctx, "data/a.txt", []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := first.Replace(ctx, "data/a.txt", []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest, err := project.namespace.Manifest("vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Revision < 3 || !manifest.Tree.Valid() {
		t.Fatalf("manifest = %+v", manifest)
	}
	// The old tree objects remain addressable: revisioning never rewrites an
	// object in place.
	second, err := project.PluginDataRoot(ctx, "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := second.Read(ctx, "data/a.txt"); err != nil || string(raw) != "two" {
		t.Fatalf("read = %q err=%v", raw, err)
	}
}

func TestLocalAndLayerFSParity(t *testing.T) {
	local, err := NewLocal(LocalOptions{ProjectID: "p", ProjectRoot: t.TempDir(), Product: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	layer, err := NewLayerFS(LayerFSOptions{ProjectID: "p", ProjectRoot: t.TempDir(), Product: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	defer layer.Close()
	ctx := context.Background()
	localRoot, err := local.PluginDataRoot(ctx, "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	layerRoot, err := layer.PluginDataRoot(ctx, "vendor.plugin")
	if err != nil {
		t.Fatal(err)
	}
	if err := localRoot.Write(ctx, "data/a/b.txt", []byte("same"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := layerRoot.Write(ctx, "data/a/b.txt", []byte("same"), 0o600); err != nil {
		t.Fatalf("layerfs parity write: %v", err)
	}
	for _, root := range []ScopedRoot{localRoot, layerRoot} {
		raw, err := root.Read(ctx, "data/a/b.txt")
		if err != nil || string(raw) != "same" {
			t.Fatalf("%s read = %q err=%v", root.Capabilities().Kind, raw, err)
		}
		entries, err := root.List(ctx, "data/a")
		if err != nil || len(entries) != 1 || entries[0].Name != "b.txt" {
			t.Fatalf("%s list = %+v err=%v", root.Capabilities().Kind, entries, err)
		}
	}
}

func tarNames(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	names := map[string]string{}
	reader := tar.NewReader(bytes.NewReader(raw))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read tar: %v", err)
		}
		data, _ := io.ReadAll(reader)
		names[header.Name] = string(data)
	}
	return names
}

func TestExportLayoutIsShared(t *testing.T) {
	// Guard the one export layout against drift: every adapter writes
	// plugins/<id>/{data,migrations/manifest.json}.
	for _, f := range allFixtures(t, Quota{}) {
		runFixtureFunc(t, f, func(t *testing.T, project ProjectHandle) {
			ctx := context.Background()
			root, err := project.PluginDataRoot(ctx, "vendor.plugin")
			if err != nil {
				t.Fatal(err)
			}
			if err := root.Write(ctx, "data/x.txt", []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			var buffer bytes.Buffer
			if err := project.Export(ctx, &buffer, ExportOptions{}); err != nil {
				t.Fatal(err)
			}
			names := tarNames(t, buffer.Bytes())
			for _, want := range []string{
				"plugins/vendor.plugin/data/x.txt",
				"plugins/vendor.plugin/migrations/manifest.json",
			} {
				if _, ok := names[want]; !ok {
					t.Fatalf("%s export missing %s: %v", project.Kind(), want, names)
				}
			}
		})
	}
}
