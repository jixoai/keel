package main

import (
	"os"
	"runtime"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/storageengine"
)

// TestEnsureLocalConfigFileWritesMount proves the desktop first run leaves a
// config that the same layered loader serve/admin use can parse, with the local
// SQLite mount selected as core.
func TestEnsureLocalConfigFileWritesMount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KEEL_HOME", home)
	tenant := uuid.New()

	path, created, err := ensureLocalConfigFile(tenant, "127.0.0.1:13750")
	if err != nil {
		t.Fatalf("ensureLocalConfigFile: %v", err)
	}
	if !created {
		t.Fatal("first call did not create the config")
	}
	if path != localConfigPath() {
		t.Fatalf("config path = %q, want %q", path, localConfigPath())
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat config: %v", err)
	}
	// Windows does not model Unix permission bits: os.Chmod(0600) reports 0666.
	// The mode is only meaningful on the Unix platforms.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %o, want 600", info.Mode().Perm())
	}

	global, err := deploymentconfig.LoadGlobal(path)
	if err != nil {
		t.Fatalf("LoadGlobal: %v", err)
	}
	if !global.Exists {
		t.Fatal("loader did not see the written config")
	}
	if global.Config.Server.Tenant != tenant.String() {
		t.Fatalf("tenant = %q, want %q", global.Config.Server.Tenant, tenant)
	}
	if global.Config.Storage.CoreMount != localMountName {
		t.Fatalf("core mount = %q, want %q", global.Config.Storage.CoreMount, localMountName)
	}
	if len(global.Config.Storage.Mounts) != 1 {
		t.Fatalf("mounts = %d, want 1", len(global.Config.Storage.Mounts))
	}
	mount := global.Config.Storage.Mounts[0]
	if mount.Engine != storageengine.KindSQLite || mount.SQLite == nil {
		t.Fatalf("mount = %+v, want a sqlite mount", mount)
	}
	if mount.SQLite.Path == "" || mount.SQLite.Tenants == "" {
		t.Fatalf("mount paths = path %q tenants %q, want both set", mount.SQLite.Path, mount.SQLite.Tenants)
	}

	// Write-once: an existing user-edited config is never overwritten.
	marker := []byte("# user edit\n" + mustRead(t, path))
	if err := os.WriteFile(path, marker, 0o600); err != nil {
		t.Fatalf("rewrite config: %v", err)
	}
	if _, created, err := ensureLocalConfigFile(tenant, "127.0.0.1:13750"); err != nil {
		t.Fatalf("second ensureLocalConfigFile: %v", err)
	} else if created {
		t.Fatal("second call overwrote an existing config")
	}
	if got := mustRead(t, path); got != string(marker) {
		t.Fatal("existing config was modified")
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}
