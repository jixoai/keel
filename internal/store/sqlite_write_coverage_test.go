package store

// Coverage tests for the embedded write front end: every Store write path,
// tenant and control, must take its file's Go write slot before the first
// statement. The tests are discriminating on purpose:
//
//   - a deliberately held tenant slot must make an ordinary Store write block
//     (an unqueued write would succeed immediately, because the slot is a
//     Go-only construct);
//   - mixed concurrent Store writes with a 1ms busy_timeout must all succeed
//     with no ErrTransient and no lost updates, which is only true if they
//     queue in Go;
//   - control writes (CreateTenantReport, Migrate, the first-open initialized
//     update and Store.ControlDB() Exec/Begin) serialize on the control file's
//     own queue, and never on a tenant queue;
//   - cancellation while queued returns the context error without writing;
//   - panics and failed transactions release the slot;
//   - a restart starts with an empty coordinator and all rows intact.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sessionfork"
	"github.com/jixoai/keel/internal/store/sqliteadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

func assertControlIdle(t *testing.T, b *sqliteBackend) {
	t.Helper()
	if waiting := b.controlWriter.waiters(controlWriteKey); waiting != 0 {
		t.Fatalf("control coordinator left %d queued writer(s)", waiting)
	}
	if b.controlWriter.held(controlWriteKey) {
		t.Fatal("control coordinator left the control write slot held")
	}
}

func requireNoTransient(t *testing.T, what string, err error) {
	t.Helper()
	if errors.Is(err, ErrTransient) || errors.Is(err, storage.ErrTransient) {
		t.Fatalf("%s surfaced ErrTransient although every write is queued: %v", what, err)
	}
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

// TestSQLiteOrdinaryStoreWritesWaitForTenantSlot is the discriminating test:
// while the tenant slot is held, an ordinary (single-statement or transaction)
// Store write must not complete. A path that skipped the coordinator would
// write past the Go slot immediately; with a 1ms SQLite busy_timeout it would
// also surface ErrTransient under contention. Both outcomes fail here.
func TestSQLiteOrdinaryStoreWritesWaitForTenantSlot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coverage-block.db"), time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	// Prepare rows some write methods need (blob, task, notification,
	// approval) before the slot is held.
	blobID := uuid.New()
	if _, _, err := st.CreateBlob(ctx, tenant, blobID, []byte("sha-block"), 8, "image/png", StorageLocalCAS); err != nil {
		t.Fatalf("prepare blob: %v", err)
	}
	if err := st.AppendChunk(ctx, tenant, blobID, 0, []byte("12345678")); err != nil {
		t.Fatalf("prepare chunk: %v", err)
	}
	if err := st.CompleteBlob(ctx, tenant, blobID, 1); err != nil {
		t.Fatalf("prepare complete blob: %v", err)
	}
	taskID := uuid.New()
	if _, err := st.CreateTask(ctx, TaskRow{TenantID: tenant, SessionID: session, TaskID: taskID, Kind: "coverage"}); err != nil {
		t.Fatalf("prepare task: %v", err)
	}
	notificationID := uuid.New()
	if _, _, err := st.CreateNotification(ctx, NotificationRow{
		TenantID: tenant, NotificationID: notificationID, SessionID: session,
		Title: "blocked", Text: "blocked", Status: "created",
		CreatedAt: time.Now().UTC(), Deadline: time.Now().UTC().Add(time.Hour),
	}); err != nil {
		t.Fatalf("prepare notification: %v", err)
	}
	decisionID := uuid.New()
	if _, _, err := st.CreateApprovalProvenance(ctx, ApprovalProvenanceRow{
		TenantID: tenant, SessionID: session, DecisionID: decisionID,
		Kind: "approval", Mode: "single", Status: "open", UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("prepare approval: %v", err)
	}
	// Sessions the fork and checkpoint-policy writes target. The empty session
	// is intentionally deleted by its write below.
	forkChild, policySession, emptySession := uuid.New(), uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{forkChild, policySession, emptySession} {
		if err := st.CreateSession(ctx, tenant, id); err != nil {
			t.Fatalf("prepare session %s: %v", id, err)
		}
	}
	eventSeq := int64(1000)

	writes := []struct {
		name string
		run  func(context.Context) error
	}{
		{"create session", func(ctx context.Context) error {
			return st.CreateSession(ctx, tenant, uuid.New())
		}},
		{"upsert task card", func(ctx context.Context) error {
			return st.UpsertTaskCardRow(ctx, TaskCardRow{
				TenantID: tenant, SessionID: session, TaskID: uuid.New(),
				Title: "blocked", Status: "open", Origin: "session",
				CreatedSeq: 1, UpdatedSeq: 1,
			})
		}},
		{"insert task event", func(ctx context.Context) error {
			return st.InsertTaskEventRow(ctx, TaskEventRow{
				TenantID: tenant, SessionID: session, Seq: eventSeq,
				TaskID: taskID, Kind: "task.created", Payload: json.RawMessage(`{}`),
			})
		}},
		{"save task", func(ctx context.Context) error {
			return st.SaveTask(ctx, TaskRow{
				TenantID: tenant, SessionID: session, TaskID: taskID,
				Kind: "coverage", Version: 1, Status: "running", Input: json.RawMessage(`{}`),
			})
		}},
		{"replace task projection", func(ctx context.Context) error {
			return st.ReplaceTaskSessionProjection(ctx, tenant, session, nil, nil)
		}},
		{"append chunk", func(ctx context.Context) error {
			return st.AppendChunk(ctx, tenant, blobID, 1, []byte("chunk"))
		}},
		{"complete blob", func(ctx context.Context) error {
			return st.CompleteBlob(ctx, tenant, blobID, 2)
		}},
		{"mark thumb pending", func(ctx context.Context) error {
			_, err := st.MarkThumbPending(ctx, tenant, blobID)
			return err
		}},
		{"mark thumb ready", func(ctx context.Context) error {
			_, err := st.SetThumbReady(ctx, tenant, blobID, uuid.New())
			return err
		}},
		{"mark thumb failed", func(ctx context.Context) error {
			_, err := st.SetThumbFailed(ctx, tenant, blobID)
			return err
		}},
		{"add blob ref", func(ctx context.Context) error {
			return st.AddRef(ctx, tenant, blobID, session, 100)
		}},
		{"set blob expiry", func(ctx context.Context) error {
			_, err := st.SetBlobExpiry(ctx, tenant, blobID, nil)
			return err
		}},
		{"append byte usage", func(ctx context.Context) error {
			_, err := st.AppendByteUsage(ctx, ByteUsageRecord{
				TenantID: tenant, Kind: UsageStorageBytes, Quantity: 8,
				Source: "upload", DedupeKey: "blocked-usage",
			})
			return err
		}},
		{"put plugin state", func(ctx context.Context) error {
			return st.PutPluginState(ctx, tenant, "coverage", "key", "value")
		}},
		{"put plugin config", func(ctx context.Context) error {
			_, err := st.PutPluginConfig(ctx, tenant, "coverage", json.RawMessage(`{}`))
			return err
		}},
		{"put plugin dependency", func(ctx context.Context) error {
			_, err := st.PutPluginDependency(ctx, tenant, PluginDependencyRow{
				PluginID: "coverage", State: "ready",
			})
			return err
		}},
		{"delete plugin state", func(ctx context.Context) error {
			_, err := st.DeletePluginState(ctx, tenant, "coverage", "key")
			return err
		}},
		{"upsert file manifest", func(ctx context.Context) error {
			return st.UpsertFileManifestEntries(ctx, tenant, session, []FileManifestRow{{
				Path: "blocked.txt", Hash: "hash", Mode: 0o644, Size: 1, UpdatedSeq: 1,
			}})
		}},
		{"delete file manifest entry", func(ctx context.Context) error {
			return st.DeleteFileManifestEntry(ctx, tenant, session, "blocked.txt")
		}},
		{"delete stale file manifest entries", func(ctx context.Context) error {
			return st.DeleteStaleFileManifestEntries(ctx, tenant, session, []string{"stale.txt"}, 1)
		}},
		{"put session snapshot", func(ctx context.Context) error {
			return st.PutSessionSnapshot(ctx, tenant, session, 1, "tree")
		}},
		{"create notification", func(ctx context.Context) error {
			_, _, err := st.CreateNotification(ctx, NotificationRow{
				TenantID: tenant, NotificationID: uuid.New(), SessionID: session,
				Title: "blocked", Text: "blocked", Status: "created",
				CreatedAt: time.Now().UTC(), Deadline: time.Now().UTC().Add(time.Hour),
			})
			return err
		}},
		{"save notification", func(ctx context.Context) error {
			return st.SaveNotification(ctx, NotificationRow{
				TenantID: tenant, NotificationID: notificationID, SessionID: session,
				Title: "blocked", Text: "blocked", Status: "delivered",
				CreatedAt: time.Now().UTC(), Deadline: time.Now().UTC().Add(time.Hour),
			})
		}},
		{"claim notification push", func(ctx context.Context) error {
			_, err := st.ClaimNotificationPush(ctx, tenant, notificationID, time.Now().UTC())
			return err
		}},
		{"create approval", func(ctx context.Context) error {
			_, _, err := st.CreateApprovalProvenance(ctx, ApprovalProvenanceRow{
				TenantID: tenant, SessionID: session, DecisionID: uuid.New(),
				Kind: "approval", Mode: "single", Status: "open", UpdatedAt: time.Now().UTC(),
			})
			return err
		}},
		{"save approval", func(ctx context.Context) error {
			return st.SaveApprovalProvenance(ctx, ApprovalProvenanceRow{
				TenantID: tenant, SessionID: session, DecisionID: decisionID,
				Kind: "approval", Mode: "single", Status: "answered", UpdatedAt: time.Now().UTC(),
			})
		}},
		{"enqueue run", func(ctx context.Context) error {
			return st.EnqueueRun(ctx, tenant, session)
		}},
		{"requeue run", func(ctx context.Context) error {
			_, err := st.RequeueRun(ctx, tenant, session)
			return err
		}},
		{"claim run", func(ctx context.Context) error {
			_, err := st.ClaimRun(ctx, time.Minute)
			return err
		}},
		{"record session fork", func(ctx context.Context) error {
			return st.RecordSessionFork(ctx, tenant, forkChild, sessionfork.Fact{
				ParentSessionID: session, OriginSeq: 1,
			})
		}},
		{"clear session fork", func(ctx context.Context) error {
			return st.ClearSessionFork(ctx, tenant, forkChild)
		}},
		{"ensure session active", func(ctx context.Context) error {
			return st.EnsureSessionActive(ctx, tenant, forkChild)
		}},
		{"delete empty session", func(ctx context.Context) error {
			_, err := st.DeleteSessionIfEmpty(ctx, tenant, emptySession)
			return err
		}},
		{"set session checkpoint policy", func(ctx context.Context) error {
			_, err := st.SetSessionCheckpointPolicy(ctx, tenant, policySession, json.RawMessage(`{"maxCheckpoints":1}`))
			return err
		}},
		{"delete session checkpoint policy", func(ctx context.Context) error {
			return st.DeleteSessionCheckpointPolicy(ctx, tenant, policySession)
		}},
	}

	for _, write := range writes {
		write := write
		t.Run(write.name, func(t *testing.T) {
			hold, err := backend.writer.acquire(ctx, tenant)
			if err != nil {
				t.Fatalf("acquire held slot: %v", err)
			}
			done := make(chan error, 1)
			go func() { done <- write.run(ctx) }()
			waitForCoordinator(t, write.name+" to queue", func() bool {
				return backend.writer.waiters(tenant) == 1
			})
			select {
			case err := <-done:
				hold()
				requireNoTransient(t, write.name, err)
				t.Fatalf("%s completed while the tenant slot was held", write.name)
			default:
			}
			hold()
			select {
			case err := <-done:
				requireNoTransient(t, write.name, err)
			case <-time.After(30 * time.Second):
				t.Fatalf("%s did not proceed after the slot was released", write.name)
			}
			assertCoordinatorIdle(t, backend, tenant)
		})
	}
}

// seqCounter is a tiny concurrency-safe sequence source for unique keys.
type seqCounter struct {
	mu sync.Mutex
	n  int64
}

func (s *seqCounter) Add(delta int64) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n += delta
	return s.n
}

// TestSQLiteMixedStoreWritesQueueWithoutLoss runs every newly covered write
// family concurrently on one tenant with a 1ms busy_timeout. Any unqueued path
// would time out inside SQLite and surface ErrTransient; any lost update would
// show up in the byte-usage sum or the projected row counts.
func TestSQLiteMixedStoreWritesQueueWithoutLoss(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coverage-mixed.db"), time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	const (
		workers = 6
		rounds  = 4
	)
	var seq seqCounter
	blobID := uuid.New()
	if _, _, err := st.CreateBlob(ctx, tenant, blobID, []byte("sha-mixed"), 1<<10, "image/png", StorageLocalCAS); err != nil {
		t.Fatalf("create blob: %v", err)
	}
	if err := st.CompleteBlob(ctx, tenant, blobID, 0); err != nil {
		t.Fatalf("complete blob: %v", err)
	}

	// Run-queue sessions are prepared up front; the queue phase below drives
	// their state transitions concurrently.
	runSessions := make([]uuid.UUID, workers)
	for i := range runSessions {
		runSessions[i] = uuid.New()
		if err := st.CreateSession(ctx, tenant, runSessions[i]); err != nil {
			t.Fatalf("create run session %d: %v", i, err)
		}
	}

	var wg sync.WaitGroup
	errs := make(chan error, workers*rounds*8+workers)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			for round := 0; round < rounds; round++ {
				n := seq.Add(1)
				if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
					TenantID: tenant, SessionID: session, TaskID: uuid.New(),
					Title: fmt.Sprintf("card-%d", n), Status: "open", Origin: "session",
					CreatedSeq: n, UpdatedSeq: n,
				}); err != nil {
					errs <- fmt.Errorf("task card %d: %w", n, err)
				}
				if _, _, err := st.CreateSubmission(ctx, SubmissionRow{
					TenantID: tenant, SessionID: session, SubmissionID: uuid.New(),
					RequestID: fmt.Sprintf("submission-%d", n), Status: "queued",
				}); err != nil {
					errs <- fmt.Errorf("submission %d: %w", n, err)
				}
				if _, err := st.AppendByteUsage(ctx, ByteUsageRecord{
					TenantID: tenant, Kind: UsageStorageBytes, Quantity: 7,
					Source: "test", DedupeKey: fmt.Sprintf("usage-%d", n),
				}); err != nil {
					errs <- fmt.Errorf("byte usage %d: %w", n, err)
				}
				if err := st.PutPluginState(ctx, tenant, "coverage", fmt.Sprintf("key-%d", n), "value"); err != nil {
					errs <- fmt.Errorf("plugin state %d: %w", n, err)
				}
				if _, err := st.PutPluginConfig(ctx, tenant, fmt.Sprintf("plugin-%d", n), json.RawMessage(`{"n":1}`)); err != nil {
					errs <- fmt.Errorf("plugin config %d: %w", n, err)
				}
				if _, err := st.PutPluginDependency(ctx, tenant, PluginDependencyRow{
					PluginID: fmt.Sprintf("plugin-%d", n), Requires: []string{"a", "b"}, State: "ready",
				}); err != nil {
					errs <- fmt.Errorf("plugin dependency %d: %w", n, err)
				}
				if err := st.UpsertFileManifestEntries(ctx, tenant, session, []FileManifestRow{{
					Path: fmt.Sprintf("file-%d.txt", n), Hash: "hash", Mode: 0o644,
					Size: 1, UpdatedSeq: n,
				}}); err != nil {
					errs <- fmt.Errorf("file manifest %d: %w", n, err)
				}
				if err := st.PutSessionSnapshot(ctx, tenant, session, n, fmt.Sprintf("tree-%d", n)); err != nil {
					errs <- fmt.Errorf("session snapshot %d: %w", n, err)
				}
				if _, _, err := st.CreateNotification(ctx, NotificationRow{
					TenantID: tenant, NotificationID: uuid.New(), SessionID: session,
					Title: fmt.Sprintf("notification-%d", n), Text: "body", Status: "created",
					CreatedAt: time.Now().UTC(), Deadline: time.Now().UTC().Add(time.Hour),
				}); err != nil {
					errs <- fmt.Errorf("notification %d: %w", n, err)
				}
				if _, _, err := st.CreateApprovalProvenance(ctx, ApprovalProvenanceRow{
					TenantID: tenant, SessionID: session, DecisionID: uuid.New(),
					Kind: "approval", Mode: "single", Status: "open", UpdatedAt: time.Now().UTC(),
				}); err != nil {
					errs <- fmt.Errorf("approval %d: %w", n, err)
				}
				if err := st.AppendChunk(ctx, tenant, blobID, int32(n-1), []byte("chunk")); err != nil {
					errs <- fmt.Errorf("blob chunk %d: %w", n, err)
				}
				if err := st.AddRef(ctx, tenant, blobID, session, n); err != nil {
					errs <- fmt.Errorf("blob ref %d: %w", n, err)
				}
			}
		}(i)
	}
	for _, sessionID := range runSessions {
		wg.Add(1)
		go func(sessionID uuid.UUID) {
			defer wg.Done()
			<-start
			if err := st.EnqueueRun(ctx, tenant, sessionID); err != nil {
				errs <- fmt.Errorf("enqueue run %s: %w", sessionID, err)
			}
		}(sessionID)
	}
	close(start)
	wg.Wait()

	// Claim every queued run exactly once, then renew/finish them concurrently.
	claimed := make(map[uuid.UUID]Run, len(runSessions))
	for {
		run, err := st.ClaimRun(ctx, time.Minute)
		if errors.Is(err, ErrNoRun) {
			break
		}
		if err != nil {
			errs <- fmt.Errorf("claim run: %w", err)
			break
		}
		if _, duplicate := claimed[run.SessionID]; duplicate {
			errs <- fmt.Errorf("run %s claimed twice", run.SessionID)
		}
		claimed[run.SessionID] = run
	}
	if len(claimed) != len(runSessions) {
		errs <- fmt.Errorf("claimed %d runs, want %d", len(claimed), len(runSessions))
	}
	var runWG sync.WaitGroup
	for sessionID, run := range claimed {
		runWG.Add(1)
		go func(sessionID uuid.UUID, run Run) {
			defer runWG.Done()
			if err := st.RenewLease(ctx, tenant, sessionID, time.Minute); err != nil {
				errs <- fmt.Errorf("renew lease %s: %w", sessionID, err)
				return
			}
			status, err := st.FinishRun(ctx, tenant, sessionID, 0, nil, 0, run.Attempts)
			if err != nil {
				errs <- fmt.Errorf("finish run %s: %w", sessionID, err)
				return
			}
			if status != RunDone {
				errs <- fmt.Errorf("finish run %s status = %q, want done", sessionID, status)
			}
		}(sessionID, run)
	}
	runWG.Wait()
	close(errs)
	for err := range errs {
		requireNoTransient(t, "mixed write", err)
	}

	const writes = workers * rounds
	totals, err := st.SumByteUsage(ctx, ByteUsageQuery{TenantID: tenant, Kind: UsageStorageBytes})
	if err != nil {
		t.Fatalf("sum byte usage: %v", err)
	}
	if len(totals) != 1 || totals[0].Entries != writes+1 || totals[0].Bytes != writes*7+(1<<10) {
		t.Fatalf("byte usage totals = %+v, want %d explicit entries plus the completed blob", totals, writes)
	}
	cards, err := st.ListTaskCardRows(ctx, tenant, &session, nil, "")
	if err != nil || len(cards) != writes {
		t.Fatalf("task cards = %d err=%v, want %d", len(cards), err, writes)
	}
	submissions, err := st.ListSubmissions(ctx, tenant, session)
	if err != nil || len(submissions) != writes {
		t.Fatalf("submissions = %d err=%v, want %d", len(submissions), err, writes)
	}
	states, err := st.ListPluginState(ctx, tenant, "coverage")
	if err != nil || len(states) != writes {
		t.Fatalf("plugin state rows = %d err=%v, want %d", len(states), err, writes)
	}
	manifest, err := st.ListFileManifestEntries(ctx, tenant, session)
	if err != nil || len(manifest) != writes {
		t.Fatalf("file manifest rows = %d err=%v, want %d", len(manifest), err, writes)
	}
	notifications, err := st.ListNotifications(ctx, tenant, nil, 100)
	if err != nil || len(notifications) != writes {
		t.Fatalf("notifications = %d err=%v, want %d", len(notifications), err, writes)
	}
	approvals, err := st.ListApprovalProvenance(ctx, tenant, session)
	if err != nil || len(approvals) != writes {
		t.Fatalf("approval rows = %d err=%v, want %d", len(approvals), err, writes)
	}
	meta, err := st.BlobMetaOf(ctx, tenant, blobID)
	if err != nil || int(meta.Chunks) != writes || int(meta.RefCount) != writes {
		t.Fatalf("blob meta chunks=%d refs=%d err=%v, want %d/%d", meta.Chunks, meta.RefCount, err, writes, writes)
	}
	for sessionID := range claimed {
		run, err := st.GetRun(ctx, tenant, sessionID)
		if err != nil || run.Status != RunDone {
			t.Fatalf("run %s status=%q err=%v, want done", sessionID, run.Status, err)
		}
	}
	assertCoordinatorIdle(t, backend, tenant)

	// Requeue/park/cancel still queue on the same slot.
	cancelSession := uuid.New()
	if err := st.CreateSession(ctx, tenant, cancelSession); err != nil {
		t.Fatalf("create cancel session: %v", err)
	}
	if err := st.EnqueueRun(ctx, tenant, cancelSession); err != nil {
		t.Fatalf("enqueue cancel session: %v", err)
	}
	if cancelled, _, err := st.CancelQueuedRun(ctx, tenant, cancelSession, "coverage"); err != nil || !cancelled {
		t.Fatalf("cancel queued run = %v err=%v, want true", cancelled, err)
	}
	parkSession := uuid.New()
	if err := st.CreateSession(ctx, tenant, parkSession); err != nil {
		t.Fatalf("create park session: %v", err)
	}
	if err := st.EnqueueRun(ctx, tenant, parkSession); err != nil {
		t.Fatalf("enqueue park session: %v", err)
	}
	if parked, err := st.ParkRun(ctx, tenant, parkSession, "coverage"); err != nil || !parked {
		t.Fatalf("park run = %v err=%v, want true", parked, err)
	}
	assertCoordinatorIdle(t, backend, tenant)
}

// TestSQLiteControlWritesSerializeOnTheControlFile pins the control-file
// queue: tenant creation, control migration, Store.ControlDB() Exec/Begin and
// the first-open initialized update all wait behind the same slot.
func TestSQLiteControlWritesSerializeOnTheControlFile(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coverage-control.db"), time.Millisecond)
	backend := sqliteBackendOf(t, st)
	pendingTenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, pendingTenant, "pending"); err != nil || !created {
		t.Fatalf("prepare pending tenant: created=%v err=%v", created, err)
	}
	existingTenant, _ := mustCreateSQLiteScope(t, st)

	type controlOp struct {
		name string
		run  func(context.Context) error
	}
	ops := []controlOp{
		{"create tenant report", func(ctx context.Context) error {
			created, err := st.CreateTenantReport(ctx, uuid.New(), "blocked")
			if err == nil && !created {
				return errors.New("tenant was not created")
			}
			return err
		}},
		{"control db exec", func(ctx context.Context) error {
			_, err := st.ControlDB().Exec(ctx,
				`UPDATE tenants SET name = name WHERE tenant_id = $1`, existingTenant.String())
			return err
		}},
		{"control db begin", func(ctx context.Context) error {
			tx, err := st.ControlDB().Begin(ctx)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx,
				`UPDATE tenants SET name = name WHERE tenant_id = $1`, existingTenant.String()); err != nil {
				_ = tx.Rollback(ctx)
				return err
			}
			return tx.Commit(ctx)
		}},
		{"migrate", func(ctx context.Context) error {
			return st.Migrate(ctx)
		}},
		{"first-open initialized update", func(ctx context.Context) error {
			return st.CreateSession(ctx, pendingTenant, uuid.New())
		}},
	}
	for _, op := range ops {
		op := op
		t.Run(op.name, func(t *testing.T) {
			hold, err := backend.controlWriter.acquire(ctx, controlWriteKey)
			if err != nil {
				t.Fatalf("acquire control slot: %v", err)
			}
			done := make(chan error, 1)
			go func() { done <- op.run(ctx) }()
			waitForCoordinator(t, op.name+" to queue", func() bool {
				return backend.controlWriter.waiters(controlWriteKey) == 1
			})
			select {
			case err := <-done:
				hold()
				requireNoTransient(t, op.name, err)
				t.Fatalf("%s completed while the control slot was held", op.name)
			default:
			}
			hold()
			select {
			case err := <-done:
				requireNoTransient(t, op.name, err)
			case <-time.After(30 * time.Second):
				t.Fatalf("%s did not proceed after the control slot was released", op.name)
			}
			assertControlIdle(t, backend)
		})
	}

	// A control transaction held through ControlDB() blocks CreateTenantReport
	// until it commits; the report then proceeds.
	tx, err := st.ControlDB().Begin(ctx)
	if err != nil {
		t.Fatalf("begin control tx: %v", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE tenants SET name = name WHERE tenant_id = $1`, existingTenant.String()); err != nil {
		t.Fatalf("write in control tx: %v", err)
	}
	reportDone := make(chan error, 1)
	go func() {
		_, err := st.CreateTenantReport(ctx, uuid.New(), "behind-tx")
		reportDone <- err
	}()
	waitForCoordinator(t, "CreateTenantReport to queue behind the control tx", func() bool {
		return backend.controlWriter.waiters(controlWriteKey) == 1
	})
	select {
	case err := <-reportDone:
		_ = tx.Rollback(ctx)
		t.Fatalf("CreateTenantReport completed under an open control transaction: %v", err)
	default:
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit control tx: %v", err)
	}
	select {
	case err := <-reportDone:
		requireNoTransient(t, "create tenant report after control tx", err)
	case <-time.After(30 * time.Second):
		t.Fatal("CreateTenantReport did not proceed after the control transaction committed")
	}
	assertControlIdle(t, backend)

	// Concurrent control writers with a 1ms busy timeout all succeed and every
	// tenant becomes visible.
	const tenants = 12
	var wg sync.WaitGroup
	errs := make(chan error, tenants)
	start := make(chan struct{})
	ids := make([]uuid.UUID, tenants)
	for i := range ids {
		ids[i] = uuid.New()
		wg.Add(1)
		go func(id uuid.UUID, index int) {
			defer wg.Done()
			<-start
			if created, err := st.CreateTenantReport(ctx, id, fmt.Sprintf("tenant-%d", index)); err != nil || !created {
				errs <- fmt.Errorf("create tenant %d: created=%v err=%w", index, created, err)
			}
		}(ids[i], i)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		requireNoTransient(t, "concurrent control write", err)
	}
	for _, id := range ids {
		if _, found, err := st.GetTenant(ctx, id); err != nil || !found {
			t.Fatalf("tenant %s not visible after concurrent create: found=%v err=%v", id, found, err)
		}
	}
	assertControlIdle(t, backend)
}

// TestSQLiteWriteCancellationWhileQueued covers a canceled ordinary Store
// write (not just TenantScoped), on both the tenant and the control queue.
func TestSQLiteWriteCancellationWhileQueued(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coverage-cancel.db"), time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	holdTenant, err := backend.writer.acquire(ctx, tenant)
	if err != nil {
		t.Fatalf("acquire tenant slot: %v", err)
	}
	taskID := uuid.New()
	queuedCtx, cancelQueued := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- st.UpsertTaskCardRow(queuedCtx, TaskCardRow{
			TenantID: tenant, SessionID: session, TaskID: taskID,
			Title: "canceled", Status: "open", Origin: "session", CreatedSeq: 1, UpdatedSeq: 1,
		})
	}()
	waitForCoordinator(t, "task card writer to queue", func() bool {
		return backend.writer.waiters(tenant) == 1
	})
	cancelQueued()
	if err := <-done; !errors.Is(err, context.Canceled) {
		holdTenant()
		t.Fatalf("queued task card write after cancel = %v, want context.Canceled", err)
	}
	if _, err := st.GetTaskCardRow(ctx, tenant, session, taskID); !errors.Is(err, ErrTaskCardNotFound) {
		holdTenant()
		t.Fatalf("canceled write left a task card: %v", err)
	}
	holdTenant()
	assertCoordinatorIdle(t, backend, tenant)

	holdControl, err := backend.controlWriter.acquire(ctx, controlWriteKey)
	if err != nil {
		t.Fatalf("acquire control slot: %v", err)
	}
	newTenant := uuid.New()
	queuedCtx, cancelQueued = context.WithCancel(context.Background())
	controlDone := make(chan error, 1)
	go func() {
		_, err := st.CreateTenantReport(queuedCtx, newTenant, "canceled")
		controlDone <- err
	}()
	waitForCoordinator(t, "control writer to queue", func() bool {
		return backend.controlWriter.waiters(controlWriteKey) == 1
	})
	cancelQueued()
	if err := <-controlDone; !errors.Is(err, context.Canceled) {
		holdControl()
		t.Fatalf("queued control write after cancel = %v, want context.Canceled", err)
	}
	if _, found, err := st.GetTenant(ctx, newTenant); err != nil || found {
		holdControl()
		t.Fatalf("canceled control write created a tenant: found=%v err=%v", found, err)
	}
	holdControl()
	assertControlIdle(t, backend)
}

// TestSQLiteTenantWritesDoNotShareAQueue shows an ordinary Store write on
// tenant B completes while tenant A's slot is held.
func TestSQLiteTenantWritesDoNotShareAQueue(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coverage-tenants.db"), time.Millisecond)
	tenantA, _ := mustCreateSQLiteScope(t, st)
	tenantB, sessionB := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	holdA, err := backend.writer.acquire(ctx, tenantA)
	if err != nil {
		t.Fatalf("acquire tenant A: %v", err)
	}
	defer holdA()
	done := make(chan error, 1)
	go func() {
		done <- st.UpsertTaskCardRow(ctx, TaskCardRow{
			TenantID: tenantB, SessionID: sessionB, TaskID: uuid.New(),
			Title: "independent", Status: "open", Origin: "session",
			CreatedSeq: 1, UpdatedSeq: 1,
		})
	}()
	select {
	case err := <-done:
		requireNoTransient(t, "tenant B write", err)
	case <-time.After(30 * time.Second):
		t.Fatal("tenant B write blocked behind tenant A's held slot")
	}
	if !backend.writer.held(tenantA) {
		t.Fatal("tenant A slot was released by tenant B's write")
	}
	if backend.writer.held(tenantB) {
		t.Fatal("tenant B slot stayed held after its write finished")
	}
}

// TestSQLiteWriteSlotReleasedOnPanicAndRollback pins the release paths of the
// callback helpers, not just the explicit transaction handle.
func TestSQLiteWriteSlotReleasedOnPanicAndRollback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coverage-release.db"), time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	// Panic inside a tenant write callback.
	func() {
		defer func() {
			if recovered := recover(); recovered != "tenant-panic" {
				t.Fatalf("recovered %v, want tenant-panic", recovered)
			}
		}()
		_ = backend.withTenantWrite(ctx, tenant, func(*sqliteadapter.Tx) error {
			panic("tenant-panic")
		})
	}()
	assertCoordinatorIdle(t, backend, tenant)
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: uuid.New(),
		Title: "after-panic", Status: "open", Origin: "session", CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatalf("write after tenant panic: %v", err)
	}
	assertCoordinatorIdle(t, backend, tenant)

	// Panic inside a tenant write transaction: the deferred rollback and slot
	// release run while the panic unwinds.
	func() {
		defer func() {
			if recovered := recover(); recovered != "tenant-tx-panic" {
				t.Fatalf("recovered %v, want tenant-tx-panic", recovered)
			}
		}()
		_ = backend.withTenantWriteTx(ctx, tenant, func(tx storage.Tx) error {
			if _, err := tx.Exec(ctx,
				`INSERT INTO plugin_state (tenant_id, plugin_id, key, value) VALUES ($1, 'panic', 'key', 'value')`,
				tenant.String()); err != nil {
				t.Fatalf("insert before tenant panic: %v", err)
			}
			panic("tenant-tx-panic")
		})
	}()
	assertCoordinatorIdle(t, backend, tenant)
	if _, found, err := st.GetPluginState(ctx, tenant, "panic", "key"); err != nil || found {
		t.Fatalf("tenant panic transaction left a row: found=%v err=%v", found, err)
	}

	// A statement error inside a write transaction rolls back and releases.
	err := backend.withTenantWriteTx(ctx, tenant, func(tx storage.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO no_such_table (tenant_id) VALUES ($1)`, tenant.String()); err != nil {
			return err
		}
		return nil
	})
	if err == nil {
		t.Fatal("invalid statement transaction succeeded")
	}
	assertCoordinatorIdle(t, backend, tenant)

	// A Store-level rollback: the same checkpoint requestId cannot produce a
	// different checkpoint, so the second call fails after its first insert and
	// must release the slot.
	if err := st.SaveCheckpoint(ctx, tenant, session, CheckpointRecord{
		UptoSeq: 1, KeptFromSeq: 1, Summary: "first", RequestID: "coverage-request",
	}); err != nil {
		t.Fatalf("first checkpoint: %v", err)
	}
	if err := st.SaveCheckpoint(ctx, tenant, session, CheckpointRecord{
		UptoSeq: 2, KeptFromSeq: 2, Summary: "conflict", RequestID: "coverage-request",
	}); err == nil {
		t.Fatal("conflicting checkpoint request succeeded")
	}
	assertCoordinatorIdle(t, backend, tenant)
	if cp, found, err := st.LoadCheckpoint(ctx, tenant, session); err != nil || !found || cp.UptoSeq != 1 {
		t.Fatalf("checkpoint after rollback = %+v found=%v err=%v, want upto_seq 1", cp, found, err)
	}

	// Panic inside a control write callback.
	func() {
		defer func() {
			if recovered := recover(); recovered != "control-panic" {
				t.Fatalf("recovered %v, want control-panic", recovered)
			}
		}()
		_ = backend.withControlWrite(ctx, func(storage.DB) error { panic("control-panic") })
	}()
	assertControlIdle(t, backend)
	if created, err := st.CreateTenantReport(ctx, uuid.New(), "after-control-panic"); err != nil || !created {
		t.Fatalf("control write after panic: created=%v err=%v", created, err)
	}
	assertControlIdle(t, backend)

	// Panic inside a control write transaction must also release the slot and
	// roll back the row it wrote before panicking.
	panicTenant := uuid.New()
	func() {
		defer func() {
			if recovered := recover(); recovered != "control-tx-panic" {
				t.Fatalf("recovered %v, want control-tx-panic", recovered)
			}
		}()
		_ = backend.withControlWriteTx(ctx, func(tx storage.Tx) error {
			if _, err := tx.Exec(ctx,
				`INSERT INTO tenants (tenant_id, name) VALUES ($1, 'panic-control')`,
				panicTenant.String()); err != nil {
				t.Fatalf("insert before control panic: %v", err)
			}
			panic("control-tx-panic")
		})
	}()
	assertControlIdle(t, backend)
	if _, found, err := st.GetTenant(ctx, panicTenant); err != nil || found {
		t.Fatalf("control panic transaction left a row: found=%v err=%v", found, err)
	}
}

// TestSQLiteCoordinatedWritesSurviveRestart writes one row per covered family,
// restarts the store, and verifies both the rows and a clean coordinator.
func TestSQLiteCoordinatedWritesSurviveRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "coverage-restart.db")
	st := openSQLiteTestStoreWithBusy(t, path, time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)

	taskID := uuid.New()
	if _, err := st.CreateTask(ctx, TaskRow{TenantID: tenant, SessionID: session, TaskID: taskID, Kind: "restart"}); err != nil {
		t.Fatalf("create task: %v", err)
	}
	cardID := uuid.New()
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: cardID,
		Title: "restart-card", Status: "open", Origin: "session", CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatalf("upsert card: %v", err)
	}
	blobID := uuid.New()
	if _, _, err := st.CreateBlob(ctx, tenant, blobID, []byte("sha-restart"), 5, "image/png", StorageLocalCAS); err != nil {
		t.Fatalf("create blob: %v", err)
	}
	if err := st.AppendChunk(ctx, tenant, blobID, 0, []byte("hello")); err != nil {
		t.Fatalf("append chunk: %v", err)
	}
	if err := st.CompleteBlob(ctx, tenant, blobID, 1); err != nil {
		t.Fatalf("complete blob: %v", err)
	}
	if err := st.AddRef(ctx, tenant, blobID, session, 1); err != nil {
		t.Fatalf("add ref: %v", err)
	}
	if err := st.PutPluginState(ctx, tenant, "coverage", "key", "value"); err != nil {
		t.Fatalf("put plugin state: %v", err)
	}
	if err := st.UpsertFileManifestEntries(ctx, tenant, session, []FileManifestRow{{
		Path: "restart.txt", Hash: "hash", Mode: 0o644, Size: 5, UpdatedSeq: 1,
	}}); err != nil {
		t.Fatalf("upsert manifest: %v", err)
	}
	notificationID := uuid.New()
	if _, _, err := st.CreateNotification(ctx, NotificationRow{
		TenantID: tenant, NotificationID: notificationID, SessionID: session,
		Title: "restart", Text: "body", Status: "created",
		CreatedAt: time.Now().UTC(), Deadline: time.Now().UTC().Add(time.Hour),
	}); err != nil {
		t.Fatalf("create notification: %v", err)
	}
	decisionID := uuid.New()
	if _, _, err := st.CreateApprovalProvenance(ctx, ApprovalProvenanceRow{
		TenantID: tenant, SessionID: session, DecisionID: decisionID,
		Kind: "approval", Mode: "single", Status: "open", UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("create approval: %v", err)
	}
	if _, err := st.AppendByteUsage(ctx, ByteUsageRecord{
		TenantID: tenant, Kind: UsageStorageBytes, Quantity: 5, Source: "test", DedupeKey: "restart-usage",
	}); err != nil {
		t.Fatalf("append usage: %v", err)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatalf("enqueue run: %v", err)
	}
	st.Close()

	reopened := openSQLiteTestStoreWithBusy(t, path, time.Millisecond)
	if _, err := reopened.GetTask(ctx, tenant, session, taskID); err != nil {
		t.Fatalf("task after restart: %v", err)
	}
	if card, err := reopened.GetTaskCardRow(ctx, tenant, session, cardID); err != nil || card.Title != "restart-card" {
		t.Fatalf("card after restart = %+v err=%v", card, err)
	}
	if meta, err := reopened.BlobMetaOf(ctx, tenant, blobID); err != nil || !meta.Complete || meta.RefCount != 1 || meta.Chunks != 1 {
		t.Fatalf("blob after restart = %+v err=%v", meta, err)
	}
	if value, found, err := reopened.GetPluginState(ctx, tenant, "coverage", "key"); err != nil || !found || value != "value" {
		t.Fatalf("plugin state after restart = %q found=%v err=%v", value, found, err)
	}
	if entry, found, err := reopened.GetFileManifestEntry(ctx, tenant, session, "restart.txt"); err != nil || !found || entry.Size != 5 {
		t.Fatalf("manifest after restart = %+v found=%v err=%v", entry, found, err)
	}
	if notification, err := reopened.GetNotification(ctx, tenant, notificationID); err != nil || notification.Title != "restart" {
		t.Fatalf("notification after restart = %+v err=%v", notification, err)
	}
	if approval, err := reopened.GetApprovalProvenance(ctx, tenant, session, decisionID); err != nil || approval.Status != "open" {
		t.Fatalf("approval after restart = %+v err=%v", approval, err)
	}
	if run, err := reopened.GetRun(ctx, tenant, session); err != nil || run.Status != RunPending {
		t.Fatalf("run after restart = %+v err=%v", run, err)
	}
	totals, err := reopened.SumByteUsage(ctx, ByteUsageQuery{TenantID: tenant, Kind: UsageStorageBytes})
	if err != nil || len(totals) != 1 || totals[0].Bytes != 10 || totals[0].Entries != 2 {
		t.Fatalf("usage after restart = %+v err=%v, want the upload (5) plus the explicit event (5)", totals, err)
	}
	// The reopened store has a fresh coordinator and accepts writes.
	if err := reopened.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: uuid.New(),
		Title: "after-restart", Status: "open", Origin: "session", CreatedSeq: 2, UpdatedSeq: 2,
	}); err != nil {
		t.Fatalf("write after restart: %v", err)
	}
	assertCoordinatorIdle(t, sqliteBackendOf(t, reopened), tenant)
	assertControlIdle(t, sqliteBackendOf(t, reopened))
}

// TestSQLiteControlDBBeginReleasesOnRollback covers the coordinated
// Store.ControlDB() transaction handle.
func TestSQLiteControlDBBeginReleasesOnRollback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coverage-control-tx.db"), time.Millisecond)
	backend := sqliteBackendOf(t, st)
	tenant, _ := mustCreateSQLiteScope(t, st)

	tx, err := st.ControlDB().Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE tenants SET name = name WHERE tenant_id = $1`, tenant.String()); err != nil {
		t.Fatalf("exec: %v", err)
	}
	if !backend.controlWriter.held(controlWriteKey) {
		t.Fatal("control transaction did not hold the control slot")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	assertControlIdle(t, backend)
	if created, err := st.CreateTenantReport(ctx, uuid.New(), "after-rollback"); err != nil || !created {
		t.Fatalf("control write after rollback: created=%v err=%v", created, err)
	}
	assertControlIdle(t, backend)
}

// TestSQLiteInvalidSQLInsideTenantWriteReleases catches the helper's rollback
// path independently of any Store method.
func TestSQLiteInvalidSQLInsideTenantWriteReleases(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coverage-invalid.db"), time.Millisecond)
	tenant, _ := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)
	err := backend.withTenantWrite(ctx, tenant, func(db *sqliteadapter.Tx) error {
		_, err := db.Exec(ctx, `INSERT INTO no_such_table (tenant_id) VALUES ($1)`, tenant.String())
		return err
	})
	if err == nil {
		t.Fatal("invalid statement succeeded")
	}
	assertCoordinatorIdle(t, backend, tenant)
}

// TestSQLiteControlAndOpenTenantQueuesAreIndependent pins both directions of
// the independence claim: an already-open tenant write does not wait on control
// work, and a control write does not wait on a tenant slot.
func TestSQLiteControlAndOpenTenantQueuesAreIndependent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coverage-independent.db"), time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	holdControl, err := backend.controlWriter.acquire(ctx, controlWriteKey)
	if err != nil {
		t.Fatalf("acquire control slot: %v", err)
	}
	tenantDone := make(chan error, 1)
	go func() {
		tenantDone <- st.UpsertTaskCardRow(ctx, TaskCardRow{
			TenantID: tenant, SessionID: session, TaskID: uuid.New(),
			Title: "control-independent", Status: "open", Origin: "session",
			CreatedSeq: 1, UpdatedSeq: 1,
		})
	}()
	select {
	case err := <-tenantDone:
		requireNoTransient(t, "tenant write under held control slot", err)
	case <-time.After(30 * time.Second):
		holdControl()
		t.Fatal("already-open tenant write blocked behind the control slot")
	}
	holdControl()
	assertControlIdle(t, backend)

	holdTenant, err := backend.writer.acquire(ctx, tenant)
	if err != nil {
		t.Fatalf("acquire tenant slot: %v", err)
	}
	controlDone := make(chan struct {
		created bool
		err     error
	}, 1)
	go func() {
		created, err := st.CreateTenantReport(ctx, uuid.New(), "tenant-independent")
		controlDone <- struct {
			created bool
			err     error
		}{created, err}
	}()
	select {
	case result := <-controlDone:
		requireNoTransient(t, "control write under held tenant slot", result.err)
		if !result.created {
			t.Fatal("control write reported success without creating the tenant")
		}
	case <-time.After(30 * time.Second):
		holdTenant()
		t.Fatal("control write blocked behind a tenant slot")
	}
	holdTenant()
	assertControlIdle(t, backend)
}

// TestSQLiteTenantOpenGateSerializesSlotlessReaders blocks the first cold
// opener inside the gate and proves a second slotless reader actually waits on
// that in-flight open instead of opening the file again.
func TestSQLiteTenantOpenGateSerializesSlotlessReaders(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// Each handshake step below asserts "eventually", not "quickly": the proof
	// is that the second reader waits on one in-flight open. A 5s wall clock
	// flaked once under -race on a loaded host, so the bound is 30s while the
	// 60s ctx still fails a genuinely hung gate before the package timeout.
	const waitBound = 30 * time.Second
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coverage-cold-open.db"), time.Millisecond)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "cold-open"); err != nil || !created {
		t.Fatalf("create tenant report: created=%v err=%v", created, err)
	}
	backend := sqliteBackendOf(t, st)
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	backend.tenants.openHook = func() {
		once.Do(func() { close(started) })
		<-release
	}
	defer func() { backend.tenants.openHook = nil }()

	firstDone := make(chan error, 1)
	go func() {
		firstDone <- st.TenantRead(ctx, tenant, func(TenantQuerier) error { return nil })
	}()
	select {
	case <-started:
	case <-time.After(waitBound):
		t.Fatal("first reader never entered the open gate")
	}

	secondDone := make(chan error, 1)
	go func() {
		secondDone <- st.TenantRead(ctx, tenant, func(TenantQuerier) error { return nil })
	}()
	deadline := time.Now().Add(waitBound)
	for backend.tenants.openGateWaitCount() == 0 {
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("second reader never waited on the in-flight open")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	for name, done := range map[string]<-chan error{"first": firstDone, "second": secondDone} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("%s reader: %v", name, err)
			}
		case <-time.After(waitBound):
			t.Fatalf("%s reader did not finish after the gate opened", name)
		}
	}
	if n := backend.openTenantFiles(); n != 1 {
		t.Fatalf("open tenant files = %d, want exactly one published handle", n)
	}
}
