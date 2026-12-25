package main

// The identity anchor must not diverge between `keel start` (which writes
// $KEEL_HOME/storage-identity.json) and `keel serve`/`keel admin`/`keel storage`
// reading the same $KEEL_HOME/config.toml through the layered loader. A second
// anchor is not a cosmetic difference: each one adopts the database on first
// open, so two files record one deployment and a later reset/move sees half of
// it.
//
// These tests carry no build tag: the anchor resolution is pure path work. The
// integration assertion that opens a real core store twice lives in
// storage_anchor_sqlite_test.go.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/storagemount"
)

// anchorTestTenant is the tenant every deployment document below pins.
var anchorTestTenant = uuid.MustParse("11111111-2222-3333-4444-555555555555")

// localHomeForTest points KEEL_HOME at a temporary directory. keelHome reads the
// environment on every call, so the local config and anchor helpers follow it.
func localHomeForTest(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	return home
}

// TestStorageIdentityFileMatchesLocalAnchorForDeploymentDocument is the reported
// bug: ensureLocalConfigFile writes $KEEL_HOME/config.toml, LoadProject then
// loaded it as a project and storageIdentityFile appended .keel/.
func TestStorageIdentityFileMatchesLocalAnchorForDeploymentDocument(t *testing.T) {
	home := localHomeForTest(t)
	if _, _, err := ensureLocalConfigFile(anchorTestTenant, "127.0.0.1:13750"); err != nil {
		t.Fatalf("ensureLocalConfigFile: %v", err)
	}
	project, err := deploymentconfig.LoadProject(home,
		deploymentconfig.WithGlobalPath(localConfigPath()),
		deploymentconfig.WithEnv(os.LookupEnv),
	)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	got := storageIdentityFile(project)
	want := localConfigAnchorPath()
	if got != want {
		t.Fatalf("storageIdentityFile = %q, want %q (the anchor keel start uses)", got, want)
	}
	if project.GlobalOnly != true {
		t.Fatalf("GlobalOnly = %v for the local deployment document", project.GlobalOnly)
	}
	// The bug's exact symptom: a .keel anchor beside the config.
	duplicate := filepath.Join(home, ".keel", storagemount.AnchorFileName)
	if got == duplicate {
		t.Fatalf("anchor still points at the duplicate location %q", duplicate)
	}
}

// TestStorageIdentityFileFreshDeploymentDocumentNeedsNoExistingAnchor pins the
// ordering case: `keel serve --config $KEEL_HOME/config.toml` before `keel start`
// must already resolve the root anchor. Falling back to .keel while the root
// anchor is absent would mint the duplicate this fix removes.
func TestStorageIdentityFileFreshDeploymentDocumentNeedsNoExistingAnchor(t *testing.T) {
	home := localHomeForTest(t)
	// A hand-written deployment document, never written by ensureLocalConfigFile,
	// so neither anchor exists yet.
	document := `version = 1

[server]
auth = "local-only"
tenant = "11111111-2222-3333-4444-555555555555"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = ` + tomlPath(filepath.Join(home, "data", "keel.db")) + `
`
	path := filepath.Join(home, "config.toml")
	if err := os.WriteFile(path, []byte(document), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	project, err := deploymentconfig.LoadProject(home,
		deploymentconfig.WithGlobalPath(path),
		deploymentconfig.WithEnv(os.LookupEnv),
	)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	got := storageIdentityFile(project)
	want := localConfigAnchorPath()
	if got != want {
		t.Fatalf("storageIdentityFile = %q, want the root anchor %q even though it does not exist yet", got, want)
	}
	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Fatalf("precondition: anchor already exists (%v)", err)
	}
}

// TestStorageIdentityFileProjectKeepsDotKeel proves a real project document (its
// own keel.toml) still anchors under <project home>/.keel.
func TestStorageIdentityFileProjectKeepsDotKeel(t *testing.T) {
	root := t.TempDir()
	document := `version = 1

[server]
auth = "local-only"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = ` + tomlPath(filepath.Join(root, "data", "keel.db")) + `
`
	if err := os.WriteFile(filepath.Join(root, "keel.toml"), []byte(document), 0o600); err != nil {
		t.Fatalf("write keel.toml: %v", err)
	}
	project, err := deploymentconfig.LoadProject(root,
		deploymentconfig.WithGlobalPath(filepath.Join(t.TempDir(), "config.toml")),
		deploymentconfig.WithEnv(os.LookupEnv),
	)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if project.GlobalOnly {
		t.Fatal("GlobalOnly = true for a project with keel.toml")
	}
	got := storageIdentityFile(project)
	want := filepath.Join(root, ".keel", storagemount.AnchorFileName)
	if got != want {
		t.Fatalf("storageIdentityFile = %q, want %q", got, want)
	}
}

// TestStorageIdentityFilePrefersAnExistingRootAnchor proves an existing local
// install anchor wins over a not-yet-written .keel one, so a project document
// that names the same home cannot mint a second identity. Once the project
// anchor exists it is kept: the operator moved to a project deliberately.
func TestStorageIdentityFilePrefersAnExistingRootAnchor(t *testing.T) {
	root := t.TempDir()
	document := `version = 1

[server]
auth = "local-only"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = ` + tomlPath(filepath.Join(root, "data", "keel.db")) + `
`
	if err := os.WriteFile(filepath.Join(root, "keel.toml"), []byte(document), 0o600); err != nil {
		t.Fatalf("write keel.toml: %v", err)
	}
	project, err := deploymentconfig.LoadProject(root,
		deploymentconfig.WithGlobalPath(filepath.Join(t.TempDir(), "config.toml")),
		deploymentconfig.WithEnv(os.LookupEnv),
	)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	rootAnchor := filepath.Join(root, storagemount.AnchorFileName)
	if err := os.WriteFile(rootAnchor, []byte(`{"deployment_id":"existing"}`), 0o600); err != nil {
		t.Fatalf("write root anchor: %v", err)
	}
	if got := storageIdentityFile(project); got != rootAnchor {
		t.Fatalf("storageIdentityFile = %q, want the existing root anchor %q", got, rootAnchor)
	}

	// With both files present the project anchor is the project's own identity.
	projectAnchor := filepath.Join(root, ".keel", storagemount.AnchorFileName)
	if err := os.MkdirAll(filepath.Dir(projectAnchor), 0o700); err != nil {
		t.Fatalf("mkdir .keel: %v", err)
	}
	if err := os.WriteFile(projectAnchor, []byte(`{"deployment_id":"project"}`), 0o600); err != nil {
		t.Fatalf("write project anchor: %v", err)
	}
	if got := storageIdentityFile(project); got != projectAnchor {
		t.Fatalf("storageIdentityFile = %q, want the project anchor %q", got, projectAnchor)
	}
}

// TestStorageIdentityFileEmptyProject returns no path rather than a file under
// an empty join.
func TestStorageIdentityFileEmptyProject(t *testing.T) {
	if got := storageIdentityFile(&deploymentconfig.Project{}); got != "" {
		t.Fatalf("storageIdentityFile(empty) = %q, want empty", got)
	}
}
