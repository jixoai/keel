package main

// The runtime is a SQLite graph now: a sqlite:<path> DSN is accepted and a
// PostgreSQL DSN is a typed startup refusal.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/store"
)

func TestRuntimeAcceptsSQLiteDSN(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.db")
	st, err := openRuntimeStore(context.Background(), "sqlite:"+path)
	if err != nil {
		t.Fatalf("openRuntimeStore(SQLite) = %v, want success", err)
	}
	defer st.Close()
	if st.Backend() != store.BackendSQLite {
		t.Fatalf("backend = %q, want sqlite", st.Backend())
	}
}

func TestRuntimeRejectsPostgresDSN(t *testing.T) {
	for _, dsn := range []string{"postgres://localhost/keel", "postgresql://localhost/keel"} {
		st, err := openRuntimeStore(context.Background(), dsn)
		if err == nil {
			st.Close()
			t.Fatalf("openRuntimeStore(%q) succeeded, want a typed refusal", dsn)
		}
		if !errors.Is(err, store.ErrBackendUnsupported) {
			t.Fatalf("openRuntimeStore(%q) = %v, want ErrBackendUnsupported", dsn, err)
		}
		if !strings.Contains(err.Error(), "sqlite") {
			t.Fatalf("refusal %q does not name sqlite", err.Error())
		}
	}
}

func TestRuntimeRejectsEmptyDSN(t *testing.T) {
	if _, err := openRuntimeStore(context.Background(), ""); !errors.Is(err, store.ErrBackendUnsupported) {
		t.Fatalf("openRuntimeStore(empty) = %v, want ErrBackendUnsupported", err)
	}
}

func TestDefaultRuntimeDSNIsSQLite(t *testing.T) {
	t.Setenv("KEEL_HOME", t.TempDir())
	dsn := defaultRuntimeDSN("")
	if !strings.HasPrefix(dsn, "sqlite:") || !strings.HasSuffix(dsn, "runtime.db") {
		t.Fatalf("defaultRuntimeDSN = %q, want sqlite:<KEEL_HOME>/data/runtime.db", dsn)
	}
}
