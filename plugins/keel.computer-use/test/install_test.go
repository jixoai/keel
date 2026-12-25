// Package computertest exercises the keel.computer-use package through the
// kernel's package contract: the official-package release gate, install (a
// managed copy into a plugins root), list (Discover) and uninstall
// (RemoveTree). It runs no sidecar and needs no CU CLI, so it is safe in CI.
package computertest

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jixoai/keel/internal/pluginpkg"
)

// packageDir resolves the checked-in plugin directory from this test file's
// location (plugins/keel.computer-use/test -> plugins/keel.computer-use).
func packageDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join(".."))
	if err != nil {
		t.Fatalf("resolve package dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, pluginpkg.PluginFileName)); err != nil {
		t.Fatalf("%s is not a plugin package: %v", dir, err)
	}
	return dir
}

func releaseEnv() pluginpkg.Environment {
	return pluginpkg.Environment{KeelVersion: "0.1.0", RequireExtensibility: true}
}

// TestOfficialPackagePassesTheReleaseGate is the same gate the release build
// runs over every official package: the manifest parses, every field validates,
// the extensibility documents exist and agree, and the version range admits the
// host.
func TestOfficialPackagePassesTheReleaseGate(t *testing.T) {
	pkg := pluginpkg.LoadDir(packageDir(t), releaseEnv())
	if !pkg.Usable() {
		t.Fatalf("package is not usable: %v", pkg.Problem)
	}
	if pkg.Manifest.ID != "keel.computer-use" {
		t.Errorf("id = %q, want keel.computer-use", pkg.Manifest.ID)
	}
	if pkg.Manifest.Version != "1.0.0" {
		t.Errorf("version = %q, want 1.0.0", pkg.Manifest.Version)
	}
	if pkg.Manifest.Kind != pluginpkg.KindSidecar {
		t.Errorf("kind = %q, want sidecar", pkg.Manifest.Kind)
	}
	if pkg.Manifest.ResolvedLayer() != pluginpkg.LayerProvider {
		t.Errorf("layer = %q, want provider", pkg.Manifest.ResolvedLayer())
	}
	if err := pkg.Manifest.CheckEngines("0.1.0"); err != nil {
		t.Errorf("engines.keel does not admit the host: %v", err)
	}
	// entry.env declares the five KEEL_CU_* launch names plus the four
	// Desk adapter names the shared CU contract requires Keel to inject
	// (endpoint, token file path, single-task default and adapter timeout).
	// It must not declare Electron's ELECTRON_RUN_AS_NODE: the host does not
	// generate that value and no other official sidecar declares it, so listing
	// it here would only suggest an injection the manifest cannot perform. The
	// token *value* names (DESK_CU_TOKEN) are deliberately absent.
	wantEnv := []string{
		"KEEL_CU_BIN", "KEEL_CU_ARGS", "KEEL_CU_TIMEOUT_MS", "KEEL_CU_MAX_OUTPUT_BYTES", "KEEL_CU_ENV_ALLOW",
		"DESK_CU_ENDPOINT", "DESK_CU_TOKEN_FILE", "DESK_CU_TASK_ID", "DESK_CU_REQUEST_TIMEOUT_MS",
		"XDG_STATE_HOME", "XDG_CONFIG_HOME",
	}
	if !slices.Equal(pkg.Manifest.Entry.Env, wantEnv) {
		t.Errorf("entry.env = %v, want %v", pkg.Manifest.Entry.Env, wantEnv)
	}
	want := map[string]string{
		"computer_use":          "keel_computer-use_computer_use",
		"computer_capabilities": "keel_computer-use_computer_capabilities",
		"computer_status":       "keel_computer-use_computer_status",
		"computer_grant":        "keel_computer-use_computer_grant",
	}
	published := pkg.Manifest.PublishedTools()
	if len(published) != len(want) {
		t.Fatalf("published %d tools, want %d", len(published), len(want))
	}
	for _, tool := range published {
		if want[tool.Local] != tool.Published {
			t.Errorf("%s publishes %q, want %q", tool.Local, tool.Published, want[tool.Local])
		}
	}
}

// TestInstallListUninstall walks the package lifecycle without a host database:
// the managed copy is what install stores, Discover is what list reads, and
// RemoveTree is what uninstall deletes.
func TestInstallListUninstall(t *testing.T) {
	source := packageDir(t)
	root := t.TempDir()
	installed := filepath.Join(root, "keel.computer-use")

	if err := pluginpkg.CopyTree(source, installed); err != nil {
		t.Fatalf("install (CopyTree): %v", err)
	}
	if _, err := os.Stat(filepath.Join(installed, pluginpkg.PluginFileName)); err != nil {
		t.Fatalf("installed copy has no manifest: %v", err)
	}

	scan := pluginpkg.Discover(root, releaseEnv())
	if len(scan.Errors) != 0 || len(scan.Invalid) != 0 {
		t.Fatalf("list reported errors=%v invalid=%v", scan.Errors, scan.Invalid)
	}
	if len(scan.Packages) != 1 {
		t.Fatalf("list returned %d packages, want 1", len(scan.Packages))
	}
	listed := scan.Packages[0]
	if listed.ID() != "keel.computer-use" || listed.Version() != "1.0.0" {
		t.Errorf("listed %s@%s, want keel.computer-use@1.0.0", listed.ID(), listed.Version())
	}
	sourcePkg := pluginpkg.LoadDir(source, releaseEnv())
	if !sourcePkg.Usable() {
		t.Fatalf("source package is not usable: %v", sourcePkg.Problem)
	}
	if listed.Hash != sourcePkg.Hash {
		t.Errorf("installed hash %q differs from source hash %q", listed.Hash, sourcePkg.Hash)
	}

	if err := pluginpkg.RemoveTree(root, installed); err != nil {
		t.Fatalf("uninstall (RemoveTree): %v", err)
	}
	if _, err := os.Stat(installed); !os.IsNotExist(err) {
		t.Fatalf("uninstall left the package directory behind: %v", err)
	}
	scan = pluginpkg.Discover(root, releaseEnv())
	if len(scan.Packages) != 0 || len(scan.Invalid) != 0 {
		t.Fatalf("after uninstall list returned packages=%d invalid=%d", len(scan.Packages), len(scan.Invalid))
	}
}

// TestRemoveTreeRefusesToEscapeTheRoot pins the uninstall guard: a path outside
// the plugins root is refused instead of deleted.
func TestRemoveTreeRefusesToEscapeTheRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := pluginpkg.RemoveTree(root, outside); err == nil {
		t.Fatal("RemoveTree accepted a directory outside the plugins root")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside directory was damaged: %v", err)
	}
}
