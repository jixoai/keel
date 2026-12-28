package deploymentconfig

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMountWALimitAndSyncFailClosedParse(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
tenants = "./data/tenants"
wal_limit = "96MiB"
fail_closed_on_sync_error = false
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	mount := project.Config.Storage.Mounts[0].SQLite
	if mount.WALLimit == nil || *mount.WALLimit != 96<<20 {
		t.Fatalf("wal_limit = %v, want 96 MiB", mount.WALLimit)
	}
	if mount.FailClosedOnSyncError == nil || *mount.FailClosedOnSyncError {
		t.Fatalf("fail_closed_on_sync_error = %v, want false", mount.FailClosedOnSyncError)
	}
}

func TestMountWALimitZeroAndSuffixes(t *testing.T) {
	cases := map[string]int64{
		"0":       0,
		"65536":   65536,
		"1KiB":    1024,
		"2MB":     2 * 1000 * 1000,
		"3MiB":    3 << 20,
		"1GiB":    1 << 30,
		"1048576": 1 << 20,
	}
	for raw, want := range cases {
		globalDir := t.TempDir()
		root := t.TempDir()
		global := globalFor(t, globalDir, "version = 1\n")
		writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
wal_limit = "`+raw+`"
`)
		project, err := projectConfig(t, global, root, nil)
		if err != nil {
			t.Fatalf("wal_limit %q: %v", raw, err)
		}
		got := project.Config.Storage.Mounts[0].SQLite.WALLimit
		if got == nil || *got != want {
			t.Fatalf("wal_limit %q = %v, want %d", raw, got, want)
		}
	}
}

func TestMountWALimitRejectsInvalidValues(t *testing.T) {
	for _, raw := range []string{"lots", "-1MiB", "1.5MiB", ""} {
		globalDir := t.TempDir()
		root := t.TempDir()
		global := globalFor(t, globalDir, "version = 1\n")
		writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
wal_limit = "`+raw+`"
`)
		_, err := projectConfig(t, global, root, nil)
		if raw == "" {
			// An explicit empty value clears an inherited setting.
			if err != nil {
				t.Fatalf("wal_limit empty: %v", err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("wal_limit %q accepted, want an error", raw)
		}
		if !strings.Contains(err.Error(), "wal_limit") {
			t.Fatalf("wal_limit %q error = %v, want the key named", raw, err)
		}
	}
}

// TestWALimitIsSQLiteOnly pins the engine exclusivity: a postgres mount that
// carries a sqlite key must be refused, not silently accepted with the key
// ignored.
func TestWALimitIsSQLiteOnly(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./local.db"

[[storage.mounts]]
name = "pg"
engine = "postgres"
dsn_env = "KEEL_DSN"
wal_limit = "64MiB"
`)
	_, err := projectConfig(t, global, root, map[string]string{"KEEL_DSN": "postgres://localhost/keel"})
	if err == nil {
		t.Fatal("postgres mount + wal_limit accepted, want an error")
	}
	if !strings.Contains(err.Error(), "wal_limit") && !strings.Contains(err.Error(), "sqlite") {
		t.Fatalf("error = %v, want the sqlite-only key named", err)
	}
}
