package deploymentconfig

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSQLiteWALimitAndSyncFailClosedParse(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
backend = "sqlite"
sqlite_control = "./data/control.db"
sqlite_tenants = "./data/tenants"
wal_limit = "96MiB"
sqlite_fail_closed_on_sync_error = false
`)
	project, err := projectConfig(t, global, root, nil)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	storage := project.Config.Storage
	if storage.SQLiteWALLimit == nil || *storage.SQLiteWALLimit != 96<<20 {
		t.Fatalf("wal_limit = %v, want 96 MiB", storage.SQLiteWALLimit)
	}
	if storage.SQLiteFailClosedOnSyncError == nil || *storage.SQLiteFailClosedOnSyncError {
		t.Fatalf("sqlite_fail_closed_on_sync_error = %v, want false", storage.SQLiteFailClosedOnSyncError)
	}
}

func TestSQLiteWALimitZeroAndSuffixes(t *testing.T) {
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
backend = "sqlite"
sqlite_control = "./data/control.db"
sqlite_tenants = "./data/tenants"
wal_limit = "`+raw+`"
`)
		project, err := projectConfig(t, global, root, nil)
		if err != nil {
			t.Fatalf("wal_limit %q: %v", raw, err)
		}
		got := project.Config.Storage.SQLiteWALLimit
		if got == nil || *got != want {
			t.Fatalf("wal_limit %q = %v, want %d", raw, got, want)
		}
	}
}

func TestSQLiteWALimitRejectsInvalidValues(t *testing.T) {
	for _, raw := range []string{"lots", "-1MiB", "1.5MiB", ""} {
		globalDir := t.TempDir()
		root := t.TempDir()
		global := globalFor(t, globalDir, "version = 1\n")
		writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
backend = "sqlite"
sqlite_control = "./data/control.db"
sqlite_tenants = "./data/tenants"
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

func TestWALimitIsSQLiteOnly(t *testing.T) {
	globalDir := t.TempDir()
	root := t.TempDir()
	global := globalFor(t, globalDir, "version = 1\n")
	writeConfig(t, filepath.Join(root, ProjectFileName), `
version = 1

[storage]
backend = "postgres"
dsn_env = "KEEL_DSN"
wal_limit = "64MiB"
`)
	_, err := projectConfig(t, global, root, map[string]string{"KEEL_DSN": "postgres://localhost/keel"})
	if err == nil {
		t.Fatal("postgres + wal_limit accepted, want an error")
	}
	if !strings.Contains(err.Error(), "wal_limit") {
		t.Fatalf("error = %v, want wal_limit named", err)
	}
}
