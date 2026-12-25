package jobqueue

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// TestClosedManagerFinalWriteIsBoundedByFlushContext pins issue #108 item 3:
// a start racing Close records its interrupted row on the manager's flush
// context capped by closedStartFinishWait, not an unbounded Background write.
// With the manager closed (flushStop canceled), the bounded write fails fast
// and leaves the row running for restart convergence; reverting to
// context.Background() would mark it interrupted instead.
func TestClosedManagerFinalWriteIsBoundedByFlushContext(t *testing.T) {
	st := newSQLiteJobStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "closed-start"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	var logs bytes.Buffer
	manager, err := New(Options{
		Store:         st,
		TenantID:      tenant,
		Logger:        slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})),
		SweepInterval: time.Hour,
	})
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	manager.Close()

	_, err = manager.Run(ctx, tenant, uuid.Nil, RunRequest{Command: "true", Timeout: time.Second})
	if !errors.Is(err, ErrClosed) {
		t.Fatalf("Run after Close error = %v, want ErrClosed", err)
	}
	jobs, err := st.ListBashJobs(ctx, tenant, "", 10)
	if err != nil {
		t.Fatalf("list bash jobs: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(jobs))
	}
	if jobs[0].Status != store.BashJobRunning {
		t.Fatalf("closed manager row status = %q, want running (bounded write refused by canceled flush context)", jobs[0].Status)
	}
	if !strings.Contains(logs.String(), "record interrupted bash job refused after close") {
		t.Fatalf("warning log missing the refused bounded write; log:\n%s", logs.String())
	}
}
