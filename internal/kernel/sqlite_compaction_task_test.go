//go:build sqlite

package kernel

// The in-flight compaction-task ledger on the tenant file (tenant schema v18):
// the upsert is keyed by request id, the read/list/delete/prune paths keep the
// PostgreSQL contract, and a missing session answers ErrNotFound instead of an
// empty success.

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSQLiteCompactionTaskLedger(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx

	// A fresh session has no in-flight task.
	if _, found, err := f.log.LoadCompactionTask(ctx, f.tenant, f.session, "manual-1"); err != nil || found {
		t.Fatalf("fresh load = found=%v err=%v", found, err)
	}
	if tasks, err := f.log.ListCompactionTasks(ctx, f.tenant, f.session); err != nil || len(tasks) != 0 {
		t.Fatalf("fresh list = %+v err=%v", tasks, err)
	}

	// The select phase is the pinned-range-free start; a later summarize phase
	// carries the range and is an upsert on the same request id.
	if err := f.log.SaveCompactionTask(ctx, f.tenant, f.session, CompactionTaskCheckpoint{
		RequestID: "manual-1", Phase: CompactionPhaseSelect,
	}); err != nil {
		t.Fatalf("save select: %v", err)
	}
	if err := f.log.SaveCompactionTask(ctx, f.tenant, f.session, CompactionTaskCheckpoint{
		RequestID: "manual-1", Phase: CompactionPhaseSummarize,
		FirstKeptSeq: 4, TailSeq: 9, TokensBefore: 120, PolicyVersion: "v1", Attempt: 1,
	}); err != nil {
		t.Fatalf("save summarize: %v", err)
	}
	task, found, err := f.log.LoadCompactionTask(ctx, f.tenant, f.session, "manual-1")
	if err != nil || !found {
		t.Fatalf("load summarize = found=%v err=%v", found, err)
	}
	if task.Phase != CompactionPhaseSummarize || task.FirstKeptSeq != 4 || task.TailSeq != 9 ||
		task.TokensBefore != 120 || task.PolicyVersion != "v1" || task.Attempt != 1 {
		t.Fatalf("loaded task = %+v", task)
	}

	// The retry phase requires a retry deadline (the table CHECK mirrors the
	// PostgreSQL constraint); the deadline round-trips.
	retryAt := time.Now().UTC().Add(time.Minute).Truncate(time.Microsecond)
	if err := f.log.SaveCompactionTask(ctx, f.tenant, f.session, CompactionTaskCheckpoint{
		RequestID: "manual-1", Phase: CompactionPhaseRetry,
		FirstKeptSeq: 4, TailSeq: 9, TokensBefore: 120, PolicyVersion: "v1",
		Attempt: 2, RetryUntil: retryAt,
	}); err != nil {
		t.Fatalf("save retry: %v", err)
	}
	task, found, err = f.log.LoadCompactionTask(ctx, f.tenant, f.session, "manual-1")
	if err != nil || !found {
		t.Fatalf("load retry = found=%v err=%v", found, err)
	}
	if !task.RetryUntil.Equal(retryAt) {
		t.Fatalf("retry until = %v, want %v", task.RetryUntil, retryAt)
	}

	// A second task is listed ahead of the first (newest updated_at first).
	if err := f.log.SaveCompactionTask(ctx, f.tenant, f.session, CompactionTaskCheckpoint{
		RequestID: "manual-2", Phase: CompactionPhaseSelect,
	}); err != nil {
		t.Fatalf("save second task: %v", err)
	}
	tasks, err := f.log.ListCompactionTasks(ctx, f.tenant, f.session)
	if err != nil || len(tasks) != 2 || tasks[0].RequestID != "manual-2" {
		t.Fatalf("list = %+v err=%v, want manual-2 first", tasks, err)
	}

	// Delete removes exactly one row and is idempotent for an already-gone task.
	if err := f.log.DeleteCompactionTask(ctx, f.tenant, f.session, "manual-2"); err != nil {
		t.Fatalf("delete task: %v", err)
	}
	if err := f.log.DeleteCompactionTask(ctx, f.tenant, f.session, "manual-2"); err != nil {
		t.Fatalf("repeat delete = %v, want a no-op", err)
	}
	if tasks, err := f.log.ListCompactionTasks(ctx, f.tenant, f.session); err != nil || len(tasks) != 1 {
		t.Fatalf("after delete = %+v err=%v", tasks, err)
	}

	// Prune keeps the newest row and reports what it removed.
	if err := f.log.SaveCompactionTask(ctx, f.tenant, f.session, CompactionTaskCheckpoint{
		RequestID: "manual-3", Phase: CompactionPhaseSelect,
	}); err != nil {
		t.Fatalf("save third task: %v", err)
	}
	pruned, err := f.log.PruneCompactionTasks(ctx, f.tenant, f.session, CompactionTaskPruneRequest{MaxTasks: 1})
	if err != nil || pruned != 1 {
		t.Fatalf("prune = %d err=%v, want 1", pruned, err)
	}
	if pruned, err := f.log.PruneCompactionTasks(ctx, f.tenant, f.session, CompactionTaskPruneRequest{}); err != nil || pruned != 0 {
		t.Fatalf("no-op prune = %d err=%v, want 0", pruned, err)
	}

	// Tenant isolation: another tenant's session answers ErrNotFound, never a
	// row, and a foreign id cannot be written.
	other, err := f.st.CreateTenantReport(ctx, uuid.New(), "kernel-compaction-other")
	if err != nil || !other {
		t.Fatalf("create other tenant: created=%v err=%v", other, err)
	}
	foreignTenant, foreignSession := uuid.New(), uuid.New()
	if created, err := f.st.CreateTenantReport(ctx, foreignTenant, "kernel-compaction-foreign"); err != nil || !created {
		t.Fatalf("create foreign tenant: created=%v err=%v", created, err)
	}
	if err := f.st.CreateSession(ctx, foreignTenant, foreignSession); err != nil {
		t.Fatalf("create foreign session: %v", err)
	}
	if err := f.log.SaveCompactionTask(ctx, foreignTenant, uuid.New(), CompactionTaskCheckpoint{
		RequestID: "manual-1", Phase: CompactionPhaseSelect,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("save under a missing session = %v, want ErrNotFound", err)
	}
	// The foreign tenant's file exists, but f.session is not in it: the read is
	// the same missing-session answer PostgreSQL gives.
	if _, _, err := f.log.LoadCompactionTask(ctx, foreignTenant, f.session, "manual-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("load across tenants = %v, want ErrNotFound", err)
	}
	// Its own session reads its own (empty) ledger.
	if _, found, err := f.log.LoadCompactionTask(ctx, foreignTenant, foreignSession, "manual-1"); err != nil || found {
		t.Fatalf("load foreign own session = found=%v err=%v", found, err)
	}
	if _, err := f.log.ListCompactionTasks(ctx, foreignTenant, f.session); !errors.Is(err, ErrNotFound) {
		t.Fatalf("list under a missing session = %v, want ErrNotFound", err)
	}
	if err := f.log.DeleteCompactionTask(ctx, foreignTenant, f.session, "manual-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete under a missing session = %v, want ErrNotFound", err)
	}
	if _, err := f.log.PruneCompactionTasks(ctx, foreignTenant, f.session, CompactionTaskPruneRequest{MaxTasks: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("prune under a missing session = %v, want ErrNotFound", err)
	}
}
