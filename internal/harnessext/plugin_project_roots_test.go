package harnessext

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/pluginpkg"
	"github.com/jixoai/keel/internal/projectroot"
)

func newProjectHost(t *testing.T) (*projectroot.Host, *projectroot.LocalProject, string) {
	t.Helper()
	projectDir := t.TempDir()
	project, err := projectroot.NewLocal(projectroot.LocalOptions{
		ProjectID: "project-test", ProjectRoot: projectDir, Product: "acme",
	})
	if err != nil {
		t.Fatalf("new project: %v", err)
	}
	host, err := projectroot.NewHost(projectroot.HostOptions{Project: project})
	if err != nil {
		t.Fatalf("new host: %v", err)
	}
	return host, project, projectDir
}

func pluginRootPath(projectDir, pluginID string) string {
	return filepath.Join(projectDir, ".keel", "products", "acme", "plugins", pluginID)
}

func TestRuntimeHandsEachPluginItsOwnScopedRoot(t *testing.T) {
	host, _, projectDir := newProjectHost(t)
	var (
		rootOne projectroot.ScopedRoot
		rootTwo projectroot.ScopedRoot
	)
	one := &Plugin{
		ID: "vendor.one", Version: "1.0.0",
		Start: func(_ context.Context, env *PluginEnv) error {
			if env.DataRoot == nil {
				return errors.New("no data root")
			}
			rootOne = env.DataRoot
			return env.DataRoot.Write(context.Background(), "data/one.txt", []byte("one"), 0o600)
		},
	}
	two := &Plugin{
		ID: "vendor.two", Version: "1.0.0",
		Start: func(_ context.Context, env *PluginEnv) error {
			if env.DataRoot == nil {
				return errors.New("no data root")
			}
			rootTwo = env.DataRoot
			return env.DataRoot.Write(context.Background(), "data/two.txt", []byte("two"), 0o600)
		},
	}
	runtime := NewRuntime(RuntimeOptions{Plugins: []*Plugin{one, two}, DataRoots: host, Logger: testLogger()})
	defer runtime.Close(context.Background())
	if err := runtime.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rootOne == nil || rootTwo == nil {
		t.Fatalf("roots = %v/%v", rootOne, rootTwo)
	}
	for pluginID, name := range map[string]string{"vendor.one": "one.txt", "vendor.two": "two.txt"} {
		raw, err := os.ReadFile(filepath.Join(pluginRootPath(projectDir, pluginID), "data", name))
		if err != nil {
			t.Fatalf("%s data: %v", pluginID, err)
		}
		if string(raw) != strings.TrimSuffix(name, ".txt") {
			t.Fatalf("%s data = %q", pluginID, raw)
		}
	}
	if _, err := rootOne.Read(context.Background(), "../vendor.two/data/two.txt"); !errors.Is(err, projectroot.ErrCrossPlugin) {
		t.Fatalf("cross-plugin read = %v", err)
	}
}

type failingDataRoots struct{ err error }

func (f failingDataRoots) PluginDataRoot(context.Context, string) (projectroot.ScopedRoot, error) {
	return nil, f.err
}

func TestRuntimeFailsClosedWhenDataRootCannotBeAllocated(t *testing.T) {
	started := false
	plugin := &Plugin{
		ID: "vendor.one", Version: "1.0.0",
		Start: func(context.Context, *PluginEnv) error {
			started = true
			return nil
		},
	}
	runtime := NewRuntime(RuntimeOptions{
		Plugins:   []*Plugin{plugin},
		DataRoots: failingDataRoots{err: projectroot.ErrCapability},
		Logger:    testLogger(),
	})
	defer runtime.Close(context.Background())
	if err := runtime.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if started {
		t.Fatal("a plugin started without its required data root")
	}
	statuses := runtime.Snapshot().Plugins
	if len(statuses) != 1 || statuses[0].State != PluginFailed {
		t.Fatalf("statuses = %+v", statuses)
	}
	if len(statuses[0].Diagnostics) == 0 || !strings.Contains(statuses[0].Diagnostics[0], "required capability") {
		t.Fatalf("diagnostics = %v", statuses[0].Diagnostics)
	}
}

func TestSidecarEnvironmentCarriesOnlyItsOwnDataRoot(t *testing.T) {
	host, _, _ := newProjectHost(t)
	host.SetSidecarEndpoint("http://127.0.0.1:1"+projectroot.GuardPath, "")
	ctx := context.Background()
	if _, err := host.Allocate(ctx, "vendor.one"); err != nil {
		t.Fatal(err)
	}
	dataRoot, err := host.Sidecar(ctx, "vendor.one")
	if err != nil {
		t.Fatal(err)
	}
	loader := NewSidecarLoader(SidecarOptions{
		BaseEnv: []string{
			"PATH=/bin",
			projectroot.EnvDataRoot + "=/poisoned",
			"KEEL_PLUGIN_DATA_ROOT_MARKER=poisoned",
			"KEEL_PLUGIN_DATA_ROOT_TOKEN=poisoned",
		},
		Logger:    testLogger(),
		DataRoots: host,
	})
	manifest := &pluginpkg.Manifest{ID: "vendor.one", Version: "1.0.0", Kind: pluginpkg.KindSidecar}
	env := loader.environment(pluginpkg.Package{Dir: t.TempDir(), Manifest: manifest}, manifest, &dataRoot, nil)
	values := map[string]string{}
	for _, entry := range env {
		name, value, ok := strings.Cut(entry, "=")
		if ok {
			values[name] = value
		}
	}
	if values[projectroot.EnvDataRoot] != dataRoot.Path {
		t.Fatalf("data root env = %q, want %q", values[projectroot.EnvDataRoot], dataRoot.Path)
	}
	if values[projectroot.EnvDataRootMarker] != dataRoot.Marker {
		t.Fatalf("marker env = %q, want %q", values[projectroot.EnvDataRootMarker], dataRoot.Marker)
	}
	if values[projectroot.EnvDataRootToken] != dataRoot.Token {
		t.Fatalf("token env = %q, want the host token", values[projectroot.EnvDataRootToken])
	}
	if values["KEEL_PLUGIN_DATA_ROOT_MARKER"] == "poisoned" || values["KEEL_PLUGIN_DATA_ROOT_TOKEN"] == "poisoned" {
		t.Fatal("the process environment shadowed host credentials")
	}
	if dataRoot.URL == "" {
		t.Fatal("guard URL was not set on the host")
	}
	if values[projectroot.EnvDataRootURL] != dataRoot.URL {
		t.Fatalf("guard URL env = %q, want %q", values[projectroot.EnvDataRootURL], dataRoot.URL)
	}
}

func TestManagerAllocatesPreservesAndPurgesProjectDataRoot(t *testing.T) {
	pluginsRoot := t.TempDir()
	harness := newManagerHarness(t, pluginsRoot, nil)
	host, _, projectDir := newProjectHost(t)
	harness.manager.projectRoots = host
	ctx := context.Background()
	if err := harness.manager.Boot(ctx); err != nil {
		t.Fatal(err)
	}
	source := writePluginPackage(t, filepath.Join(t.TempDir(), "panel"), map[string]string{
		"plugin.yaml":   webviewManifest("vendor.panel", "1.0.0", nil, false),
		"ui/index.html": "<html>panel</html>",
	})
	if _, err := harness.manager.Install(ctx, InstallRequest{Path: source}, AuditContext{Actor: "tester"}); err != nil {
		t.Fatal(err)
	}
	root := pluginRootPath(projectDir, "vendor.panel")
	for _, dir := range []string{"data", "cache", "migrations"} {
		if _, err := os.Stat(filepath.Join(root, dir)); err != nil {
			t.Fatalf("install did not allocate %s: %v", dir, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "migrations", "manifest.json")); err != nil {
		t.Fatalf("migration manifest missing: %v", err)
	}
	if _, err := harness.manager.Enable(ctx, "vendor.panel", AuditContext{Actor: "tester"}); err != nil {
		t.Fatal(err)
	}
	scoped, err := host.Allocate(ctx, "vendor.panel")
	if err != nil {
		t.Fatal(err)
	}
	if err := scoped.Write(ctx, "data/keep.txt", []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.manager.Disable(ctx, "vendor.panel", AuditContext{Actor: "tester"}); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(root, "data", "keep.txt")
	if raw, err := os.ReadFile(keep); err != nil || string(raw) != "keep" {
		t.Fatalf("disable lost data: %q err=%v", raw, err)
	}

	updated := writePluginPackage(t, filepath.Join(t.TempDir(), "panel-2"), map[string]string{
		"plugin.yaml":   webviewManifest("vendor.panel", "1.1.0", nil, false),
		"ui/index.html": "<html>panel 2</html>",
	})
	if _, err := harness.manager.Update(ctx, "vendor.panel", UpdateRequest{Path: updated}, AuditContext{Actor: "tester"}); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(keep); err != nil || string(raw) != "keep" {
		t.Fatalf("update lost data: %q err=%v", raw, err)
	}
	if _, err := harness.manager.Uninstall(ctx, "vendor.panel", AuditContext{Actor: "tester"}); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(keep); err != nil || string(raw) != "keep" {
		t.Fatalf("uninstall without purge lost data: %q err=%v", raw, err)
	}

	// Reinstall reuses the preserved root; an explicit purge deletes it.
	if _, err := harness.manager.Install(ctx, InstallRequest{Path: source}, AuditContext{Actor: "tester"}); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(keep); err != nil || string(raw) != "keep" {
		t.Fatalf("reinstall did not preserve data: %q err=%v", raw, err)
	}
	if _, err := harness.manager.Enable(ctx, "vendor.panel", AuditContext{Actor: "tester"}); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.manager.Disable(ctx, "vendor.panel", AuditContext{Actor: "tester"}); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.manager.UninstallWithOptions(ctx, "vendor.panel", UninstallOptions{Purge: true}, AuditContext{Actor: "tester"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("explicit purge left the data root: %v", err)
	}
}
