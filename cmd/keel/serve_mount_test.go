//go:build sqlite

package main

// Slice 1b's serve/start acceptance tests. They need a real SQLite core, so they
// carry the sqlite tag like the rest of the lite graph.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
	"github.com/jixoai/keel/internal/storageregistry"
)

// TestServeWithSQLiteMount starts the real serve graph from a mount-based
// deployment and reads /v1/ready. It proves the Manager path is the one runServe
// uses when Storage is configured, that the core store is the mount's file, and
// that the registry seeded and the anchor was written.
func TestServeWithSQLiteMount(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	// The project helper now declares mounts; assert it went through the
	// Manager rather than the legacy DSN path.
	if project.opts.Storage.CoreMount == "" {
		t.Fatal("applyProjectConfig left Storage empty; the Manager path is not wired")
	}

	run := startLiteServe(t, project.opts)
	waitLiteReady(t, run)

	client := liteClient(t)
	status, body := liteDo(t, client, http.MethodGet, "http://"+run.addr+"/v1/ready", nil, "")
	if status != http.StatusOK {
		t.Fatalf("/v1/ready status = %d body=%s", status, body)
	}
	var ready struct {
		Readiness bool `json:"ready"`
	}
	if err := json.Unmarshal([]byte(body), &ready); err == nil && !ready.Readiness {
		// A deployment that reports ready=false while answering 200 would be
		// a contradictory signal; the key may be named differently, so only a
		// present false value fails.
		t.Fatalf("/v1/ready reported false: %s", body)
	}

	// runServe takes serveOptions by value, so StorageManager is not visible
	// through the caller's struct. Assert the Manager's observable effects on
	// disk instead: the core control file, the seeded registry and the anchor.
	core := filepath.Join(project.root, "data", "control.db")
	if _, err := os.Stat(core); err != nil {
		t.Fatalf("core control file missing at %s: %v", core, err)
	}
	anchor := filepath.Join(project.root, ".keel", storagemount.AnchorFileName)
	if _, err := os.Stat(anchor); err != nil {
		t.Fatalf("identity anchor missing at %s: %v", anchor, err)
	}
	// Read the seeded registry back through a fresh manager, proving the rows
	// the served Manager wrote are on disk.
	probe, err := storagemount.Open(context.Background(), project.opts.Storage, storagemount.Deps{
		TenantID: localTenantID, Logger: slogDiscard(),
	})
	if err != nil {
		t.Fatalf("reopen manager: %v", err)
	}
	defer probe.Close()
	set := probe.Bindings()
	if set.Revision != 1 || len(set.Bindings) != 3 {
		t.Fatalf("bindings after serve = %+v, want 3 scopes at revision 1", set)
	}
	for _, binding := range set.Bindings {
		if binding.Mount != "local" {
			t.Fatalf("scope %q bound to %q, want local", binding.Scope, binding.Mount)
		}
	}
}

// TestStartUsesLocalSQLiteMount proves `keel start` builds a local SQLite mount
// and never touches PostgreSQL: the resolved mount, its layout and the store
// config all name SQLite under KEEL_HOME.
func TestStartUsesLocalSQLiteMount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	// Any inherited DSN must be irrelevant now.
	t.Setenv("KEEL_DSN", "postgres://should-not-be-used")

	mount, err := localSQLiteMount()
	if err != nil {
		t.Fatalf("localSQLiteMount: %v", err)
	}
	if mount.spec.Engine != storageengine.KindSQLite {
		t.Fatalf("engine = %q, want sqlite", mount.spec.Engine)
	}
	wantControl := filepath.Join(home, "data", "keel.db")
	if mount.layout.Core() != wantControl {
		t.Fatalf("core = %q, want %q", mount.layout.Core(), wantControl)
	}
	if mount.layout.Tenants() != filepath.Join(home, "data", "tenants") {
		t.Fatalf("tenants = %q", mount.layout.Tenants())
	}
	// The data directories exist after resolution (a desktop first run must not
	// fail on a missing parent).
	for _, dir := range []string{filepath.Join(home, "data"), filepath.Join(home, "data", "tenants")} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("directory %s missing: %v", dir, err)
		}
	}
	cfg := mount.storageConfig()
	if cfg.CoreMount != localMountName || len(cfg.Mounts) != 1 {
		t.Fatalf("storage config = %+v", cfg)
	}
	if cfg.IdentityFile != filepath.Join(home, storagemount.AnchorFileName) {
		t.Fatalf("identity file = %q", cfg.IdentityFile)
	}

	// The local product does not require PostgreSQL: a KEEL_DSN naming postgres
	// is ignored, and the store config is SQLite.
	selection, err := resolveCoreMount(deploymentconfig.Config{
		Storage: deploymentconfig.StorageConfig{CoreMount: localMountName, Mounts: cfg.Mounts},
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("resolveCoreMount: %v", err)
	}
	if string(selection.Backend) != "sqlite" {
		t.Fatalf("backend = %q, want sqlite", selection.Backend)
	}
	if !strings.HasPrefix(selection.DSN, "sqlite:") {
		t.Fatalf("DSN = %q, want a sqlite path", selection.DSN)
	}
}

// TestStartFlagRemovals pins the deleted flags: asking for them is a usage
// error, not a silent ignore.
func TestStartFlagRemovals(t *testing.T) {
	for _, flag := range []string{"--dsn=postgres://x", "--no-auto-db"} {
		var stdout, stderr strings.Builder
		code := runStartCmd([]string{flag}, &stdout, &stderr)
		if code == 0 {
			t.Fatalf("%s exits 0; want a usage error", flag)
		}
		if !strings.Contains(stderr.String(), "was removed") {
			t.Fatalf("%s stderr = %q, want a removal notice", flag, stderr.String())
		}
	}
}

// TestServeRejectsUndeclaredCoreMount proves the mirror between the document and
// the defaults: a project whose core mount is missing fails before a listener
// binds.
func TestServeRejectsUndeclaredCoreMount(t *testing.T) {
	opts := defaultServeOptions()
	opts.Storage = storagemount.Config{
		CoreMount: "missing",
		Mounts: []storageengine.MountSpec{{
			Name: "local", Engine: storageengine.KindSQLite,
			SQLite: &storageengine.SQLiteSettings{Path: filepath.Join(t.TempDir(), "keel.db")},
		}},
		IdentityFile: filepath.Join(t.TempDir(), storagemount.AnchorFileName),
	}
	opts.NoSignal = true
	opts.NoWorker = true
	opts.AuthMode = authModeLocalOnly
	opts.TenantID = localTenantID
	opts.Log = slogDiscard()
	listener := bindLoopback(t)
	opts.Listener = listener
	opts.Addr = listener.Addr().String()

	err := runServe(context.Background(), opts)
	if err == nil {
		t.Fatal("serve accepted an undeclared core mount")
	}
	if !strings.Contains(err.Error(), "missing") {
		t.Fatalf("error %q does not name the core mount", err)
	}
}

// TestDoctorReportsMounts proves the doctor reports mount topology instead of
// assuming PostgreSQL.
func TestDoctorReportsMounts(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "project")
	if err := os.MkdirAll(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	document := `version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/keel.db"
tenants = "./data/tenants"
`
	if err := os.WriteFile(filepath.Join(root, "keel.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr strings.Builder
	code := runDoctorCmd([]string{
		"--project", root,
		"--tenant", localTenantID.String(),
		"--auth", string(authModeLocalOnly),
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("doctor exit = %d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "core_mount=local") {
		t.Fatalf("doctor output does not report the core mount: %s", out)
	}
	if !strings.Contains(out, "engine=sqlite") {
		t.Fatalf("doctor output does not report the engine: %s", out)
	}
	if !strings.Contains(out, "identity anchor") {
		t.Fatalf("doctor output does not report the anchor: %s", out)
	}
	if strings.Contains(out, "postgres://") {
		t.Fatalf("doctor output leaks a DSN: %s", out)
	}
}

// TestServeManagerRegistryIsTheCoreRegistry proves the store the manager returns
// and the registry the manager read are the same database: a binding written
// through Manager.Core().ControlDB() survives RefreshBindings.
func TestServeManagerRegistryIsTheCoreRegistry(t *testing.T) {
	dir := t.TempDir()
	core := storageengine.MountSpec{
		Name: "local", Engine: storageengine.KindSQLite,
		SQLite: &storageengine.SQLiteSettings{Path: filepath.Join(dir, "keel.db")},
	}
	cfg := storagemount.Config{
		CoreMount:    "local",
		Mounts:       []storageengine.MountSpec{core},
		IdentityFile: filepath.Join(dir, storagemount.AnchorFileName),
	}
	manager, err := storagemount.Open(context.Background(), cfg, storagemount.Deps{
		TenantID: localTenantID, Logger: slogDiscard(),
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer manager.Close()
	set := manager.Bindings()
	next, err := storageregistry.PutBindings(context.Background(), manager.Core().ControlDB(),
		storageregistry.DialectSQLite, map[string]string{storageregistry.ScopeSuperagent: "local"},
		set.Revision, "test")
	if err != nil {
		t.Fatalf("PutBindings: %v", err)
	}
	if next != set.Revision+1 {
		t.Fatalf("revision = %d, want %d", next, set.Revision+1)
	}
	refreshed, err := manager.RefreshBindings(context.Background())
	if err != nil {
		t.Fatalf("RefreshBindings: %v", err)
	}
	if refreshed.Revision != next {
		t.Fatalf("refresh revision = %d, want %d", refreshed.Revision, next)
	}
}
