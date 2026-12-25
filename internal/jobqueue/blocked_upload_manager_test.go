package jobqueue

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

func newSQLiteJobStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "control.db")
	st, err := store.Open(context.Background(), store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func TestCloseContextJoinsJobWithBlockedUpload(t *testing.T) {
	st := newSQLiteJobStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "blocked-upload"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	var logs bytes.Buffer
	uploader := &blockingUploader{started: make(chan struct{}), release: make(chan struct{})}
	defer close(uploader.release)
	manager, err := New(Options{
		Store:         st,
		TenantID:      tenant,
		Logger:        slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})),
		SweepInterval: time.Hour,
	})
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	manager.uploadOverride = uploader
	if err := manager.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer manager.Close()
	result, err := manager.Run(ctx, tenant, uuid.Nil, RunRequest{Command: "printf blocked", Timeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.JobID == nil {
		t.Fatalf("no job id: %#v", result)
	}
	select {
	case <-uploader.started:
	case <-time.After(3 * time.Second):
		t.Fatal("blocked upload never started")
	}
	deadline := 400 * time.Millisecond
	closeCtx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	start := time.Now()
	manager.CloseContext(closeCtx)
	if elapsed := time.Since(start); elapsed > deadline+testDeadlineSlack {
		t.Fatalf("CloseContext returned after %s, want within %s", elapsed, deadline+testDeadlineSlack)
	}
	if got := manager.AbandonedJoins(); got != 0 {
		t.Fatalf("AbandonedJoins() = %d, want 0; log:\n%s", got, logs.String())
	}
	if strings.Contains(logs.String(), "bash job goroutines abandoned") {
		t.Fatalf("blocked upload was abandoned instead of joined; log:\n%s", logs.String())
	}
}
