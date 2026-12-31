package tasklog_test

// Projection freshness (jixoai/keel#137).
//
// The write path commits to the ledger, then materializes the projection. These
// tests simulate the crash window deliberately: they append a task.* event
// through the kernel alone (the ledger commit) and never touch the projection,
// which is exactly the state a SIGKILL between the two leaves behind. The next
// read or write must rebuild that session's projection from the ledger.
//
// They are the mutation test of the repair: with the freshness gate removed,
// every one of them fails (the panel would miss the committed fact, and the
// write path would validate against a card the ledger already superseded).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/tasklog"
)

// commitUnprojected appends one task.* event to the session ledger without
// touching the projection: the crash window between a commit and its
// projection, reproduced without killing a process.
func commitUnprojected(t *testing.T, kern *kernel.Kernel, scope kernel.Scope, kind kernel.EventKind, taskID uuid.UUID, payload map[string]any) int64 {
	t.Helper()
	payload["taskId"] = taskID.String()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("encode %s: %v", kind, err)
	}
	receipt, err := kern.Commit(context.Background(), kernel.CommitRequest{
		Scope:        scope,
		Kind:         kind,
		System:       true,
		TaskEventKey: fmt.Sprintf("crash-window:%s:%s", kind, uuid.NewString()),
		Payload:      raw,
	})
	if err != nil {
		t.Fatalf("commit %s: %v", kind, err)
	}
	if receipt.Deduped {
		t.Fatalf("crash-window event at seq %d was deduped; the test needs a fresh commit", receipt.Seq)
	}
	return receipt.Seq
}

// ledgerTaskSeqs returns the session's task.* sequences in ledger order.
func ledgerTaskSeqs(t *testing.T, kern *kernel.Kernel, scope kernel.Scope) []int64 {
	t.Helper()
	ctx := context.Background()
	var out []int64
	var after int64
	for {
		page, err := kern.LoadEvents(ctx, scope, after, 500)
		if err != nil {
			t.Fatalf("load ledger: %v", err)
		}
		if len(page) == 0 {
			return out
		}
		for _, event := range page {
			if tasklog.IsTaskKind(event.Kind) {
				out = append(out, event.Seq)
			}
		}
		after = page[len(page)-1].Seq
		if len(page) < 500 {
			return out
		}
	}
}

// assertProjectionMatchesLedger is the duplication check: the projection holds
// exactly the ledger's task sequences, once each, and its head is the ledger's.
func assertProjectionMatchesLedger(t *testing.T, st *store.Store, kern *kernel.Kernel, scope kernel.Scope, projection *tasklog.SQLiteProjection) {
	t.Helper()
	ctx := context.Background()
	want := ledgerTaskSeqs(t, kern, scope)
	gotEvents, err := projection.ListSessionEvents(ctx, scope.TenantID, scope.SessionID, 0)
	if err != nil {
		t.Fatalf("read projected events: %v", err)
	}
	got := make([]int64, 0, len(gotEvents))
	seen := map[int64]int{}
	for _, event := range gotEvents {
		got = append(got, event.Seq)
		seen[event.Seq]++
		if seen[event.Seq] > 1 {
			t.Fatalf("projection holds seq %d more than once", event.Seq)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("projection holds %d task events %v, ledger holds %d %v", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("projection seqs %v != ledger task seqs %v", got, want)
		}
	}
	head := int64(0)
	if len(want) > 0 {
		head = want[len(want)-1]
	}
	projected, err := projection.ProjectedSeq(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		t.Fatalf("projection head: %v", err)
	}
	if projected != head {
		t.Fatalf("projection head = %d, ledger task head = %d", projected, head)
	}
	if count, err := projection.CountEvents(ctx, scope.TenantID, scope.SessionID); err != nil {
		t.Fatalf("projection count: %v", err)
	} else if count != len(want) {
		t.Fatalf("projection count = %d, ledger task count = %d", count, len(want))
	}
}

// TestPanelRepairsAProjectionBehindTheLedger is gap (b) of jixoai/keel#137: the
// panel read must repair a projection that lags the ledger, not only a missing
// card. The committed update exists only in the ledger before the read; the
// panel must show it and the projection must then hold exactly the ledger's
// task sequences.
func TestPanelRepairsAProjectionBehindTheLedger(t *testing.T) {
	st, kern, service, scope := taskLogHarness(t)
	ctx := context.Background()
	root := mustCard(t)(service.EnsureCard(ctx, scope))

	seq := commitUnprojected(t, kern, scope, kernel.KindTaskUpdated, root.TaskID,
		map[string]any{"title": "committed before the crash", "status": tasklog.StatusInProgress})

	projection := tasklog.NewSQLiteProjection(st)
	projected, err := projection.ProjectedSeq(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		t.Fatalf("projection head: %v", err)
	}
	if projected >= seq {
		t.Fatalf("test setup: projection head %d already covers the crash-window event at %d", projected, seq)
	}

	panel, err := service.Panel(ctx, scope, 0, 0)
	if err != nil {
		t.Fatalf("panel: %v", err)
	}
	if len(panel.Cards) != 1 || panel.Cards[0].Title != "committed before the crash" || panel.Cards[0].Status != tasklog.StatusInProgress {
		t.Fatalf("panel cards = %+v, want the ledger's committed title/status", panel.Cards)
	}
	found := false
	for _, event := range panel.Events {
		if event.Seq == seq && event.Kind == string(kernel.KindTaskUpdated) {
			found = true
		}
	}
	if !found {
		t.Fatalf("panel events %+v do not include the committed update at seq %d", panel.Events, seq)
	}
	assertProjectionMatchesLedger(t, st, kern, scope, projection)

	// A second read repairs nothing and answers the same: the repair converged.
	health, err := service.VerifyProjection(ctx, scope)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if health.Rebuilt {
		t.Fatalf("second read rebuilt a projection the first read had repaired: %+v", health)
	}
}

// TestWritePathRepairsBeforeValidating proves the write path certifies the
// projection before it decides: a close committed but not projected must make
// Update answer ErrCardClosed rather than append an update to a closed card.
func TestWritePathRepairsBeforeValidating(t *testing.T) {
	st, kern, service, scope := taskLogHarness(t)
	ctx := context.Background()
	root := mustCard(t)(service.EnsureCard(ctx, scope))

	closeSeq := commitUnprojected(t, kern, scope, kernel.KindTaskClosed, root.TaskID,
		map[string]any{"reason": "closed before the crash"})

	_, err := service.Update(ctx, scope, root.TaskID, tasklog.UpdateInput{
		Title: ptr("must not land"),
	}, uuid.NewString())
	if !errors.Is(err, tasklog.ErrCardClosed) {
		t.Fatalf("update on a card the ledger closed returned %v, want ErrCardClosed (the write path read a stale projection)", err)
	}
	if got := ledgerTaskSeqs(t, kern, scope); len(got) != 2 || got[len(got)-1] != closeSeq {
		t.Fatalf("failed update changed the ledger: task seqs %v", got)
	}
	assertProjectionMatchesLedger(t, st, kern, scope, tasklog.NewSQLiteProjection(st))
}

// TestWritePathRepairsAMiddleGap is the case a head comparison alone cannot
// see: the projection is missing seq N, a later write commits N+1. Without the
// pre-commit certificate the projection head would advance to N+1 and the hole
// at N would be invisible forever.
func TestWritePathRepairsAMiddleGap(t *testing.T) {
	st, kern, service, scope := taskLogHarness(t)
	ctx := context.Background()
	root := mustCard(t)(service.EnsureCard(ctx, scope))

	gapSeq := commitUnprojected(t, kern, scope, kernel.KindTaskUpdated, root.TaskID,
		map[string]any{"title": "lost without a rebuild", "status": tasklog.StatusInProgress})

	// A later, successful write to the same session. It projects its own event,
	// which would raise the projection head above the hole.
	if _, err := service.Note(ctx, scope, root.TaskID, "after the crash", uuid.NewString()); err != nil {
		t.Fatalf("note after a projection gap: %v", err)
	}
	projection := tasklog.NewSQLiteProjection(st)
	assertProjectionMatchesLedger(t, st, kern, scope, projection)

	card, err := service.Resolve(ctx, scope, root.TaskID.String())
	if err != nil {
		t.Fatalf("resolve after repair: %v", err)
	}
	if card.Title != "lost without a rebuild" || card.Status != tasklog.StatusInProgress {
		t.Fatalf("card = %+v, want the title/status of the event at seq %d", card, gapSeq)
	}
}

// TestEnsureCardRepairsACrashedInitialCreate: a crash between the initial
// task.created commit and its projection must not mint a second create. The
// gate rebuilds first, finds the card in the ledger and answers it.
func TestEnsureCardRepairsACrashedInitialCreate(t *testing.T) {
	st, kern, service, scope := taskLogHarness(t)
	ctx := context.Background()
	taskID := uuid.New()

	// The exact event EnsureCard would have committed, materialized in the
	// ledger only.
	raw, err := json.Marshal(map[string]any{
		"taskId": taskID.String(), "title": "crashed initial card",
		"status": tasklog.StatusOpen, "origin": tasklog.OriginSession,
	})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	receipt, err := kern.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindTaskCreated, System: true,
		TaskEventKey: scope.SessionID.String() + ":init", Payload: raw,
	})
	if err != nil || receipt.Deduped {
		t.Fatalf("commit initial create: receipt %+v err %v", receipt, err)
	}

	card, err := service.EnsureCard(ctx, scope)
	if err != nil {
		t.Fatalf("ensure card: %v", err)
	}
	if card.TaskID != taskID || card.Title != "crashed initial card" {
		t.Fatalf("card = %+v, want the ledger's initial card", card)
	}
	assertProjectionMatchesLedger(t, st, kern, scope, tasklog.NewSQLiteProjection(st))
}

// TestProjectionRepairIsScopedToOneSession proves the repair is bounded to the
// session that is behind: another session's projection rows are untouched.
func TestProjectionRepairIsScopedToOneSession(t *testing.T) {
	st, kern, service, scope := taskLogHarness(t)
	ctx := context.Background()
	root := mustCard(t)(service.EnsureCard(ctx, scope))

	otherSession := uuid.New()
	if err := st.CreateSession(ctx, scope.TenantID, otherSession); err != nil {
		t.Fatalf("create second session: %v", err)
	}
	otherScope := kernel.Scope{TenantID: scope.TenantID, SessionID: otherSession}
	otherRoot := mustCard(t)(service.EnsureCard(ctx, otherScope))

	commitUnprojected(t, kern, scope, kernel.KindTaskUpdated, root.TaskID,
		map[string]any{"title": "only this session is stale"})

	beforeOther, err := st.CountTaskEvents(ctx, scope.TenantID, otherSession)
	if err != nil {
		t.Fatalf("other count: %v", err)
	}
	if _, err := service.Panel(ctx, scope, 0, 0); err != nil {
		t.Fatalf("panel: %v", err)
	}
	afterOther, err := st.CountTaskEvents(ctx, scope.TenantID, otherSession)
	if err != nil {
		t.Fatalf("other count after repair: %v", err)
	}
	if beforeOther != afterOther {
		t.Fatalf("repairing session %s rewrote session %s's projection: %d -> %d rows",
			scope.SessionID, otherSession, beforeOther, afterOther)
	}
	if otherCard, err := tasklog.NewSQLiteProjection(st).GetCard(ctx, scope.TenantID, otherSession, otherRoot.TaskID); err != nil || otherCard.Title != otherRoot.Title {
		t.Fatalf("other session's card = %+v err %v, want it untouched", otherCard, err)
	}
}

// TestVerifyProjectionReportsTheProbe pins the evidence shape: a fresh session
// certifies without a rebuild, a stale one reports the two sequences and the
// rebuild, and the call is idempotent.
func TestVerifyProjectionReportsTheProbe(t *testing.T) {
	_, kern, service, scope := taskLogHarness(t)
	ctx := context.Background()
	root := mustCard(t)(service.EnsureCard(ctx, scope))

	health, err := service.VerifyProjection(ctx, scope)
	if err != nil {
		t.Fatalf("verify fresh: %v", err)
	}
	if health.Rebuilt {
		t.Fatalf("fresh session reported a rebuild: %+v", health)
	}
	if health.LedgerSeq == 0 || health.LedgerSeq != health.ProjectedSeq {
		t.Fatalf("fresh probe = %+v, want equal non-zero heads", health)
	}

	seq := commitUnprojected(t, kern, scope, kernel.KindTaskUpdated, root.TaskID,
		map[string]any{"title": "stale"})
	health, err = service.VerifyProjection(ctx, scope)
	if err != nil {
		t.Fatalf("verify stale: %v", err)
	}
	if !health.Rebuilt || health.LedgerSeq != seq || health.ProjectedSeq >= seq {
		t.Fatalf("stale probe = %+v, want a rebuild from %d to %d", health, health.ProjectedSeq, seq)
	}
	if health.Stats.Events != 2 || health.Stats.Cards != 1 {
		t.Fatalf("rebuild stats = %+v, want 2 events / 1 card", health.Stats)
	}

	health, err = service.VerifyProjection(ctx, scope)
	if err != nil {
		t.Fatalf("verify again: %v", err)
	}
	if health.Rebuilt || health.ProjectedSeq != seq {
		t.Fatalf("second probe = %+v, want a no-op at %d", health, seq)
	}
}

func ptr(value string) *string { return &value }

// TestDedupedCreateRetryRepairsTheCrashWindow covers the one dedupe path that
// does not pass requireCard: Create's retry returns through replayCard.
// A create committed and projected, then a later update committed but not
// projected (the crash window), then the SAME create request retried: the
// retry must repair the session before answering, not hand back the stale
// create card while the projection stays behind the ledger.
func TestDedupedCreateRetryRepairsTheCrashWindow(t *testing.T) {
	st, kern, service, scope := taskLogHarness(t)
	ctx := context.Background()
	const callID = "retry-after-crash"

	created, err := service.Create(ctx, scope, tasklog.CreateInput{
		Title: "created before the crash", Origin: tasklog.OriginHuman, IdempotencyKey: callID,
	}, callID)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	taskID := created.TaskID
	// The crash window: a later update committed, never projected.
	seq := commitUnprojected(t, kern, scope, kernel.KindTaskUpdated, taskID,
		map[string]any{"title": "committed before the retry", "status": tasklog.StatusInProgress})
	if seq <= created.UpdatedSeq {
		t.Fatalf("test setup: crash-window seq %d is not after the create seq %d", seq, created.UpdatedSeq)
	}

	// The same idempotency key and task id: the kernel dedupes the create.
	replayed, err := service.Create(ctx, scope, tasklog.CreateInput{
		Title: "created before the crash", Origin: tasklog.OriginHuman, IdempotencyKey: callID,
	}, callID)
	if err != nil {
		t.Fatalf("deduped create retry: %v", err)
	}
	if replayed.TaskID != taskID {
		t.Fatalf("retry answered task %s, want the same card %s", replayed.TaskID, taskID)
	}
	if replayed.Title != "committed before the retry" || replayed.Status != tasklog.StatusInProgress {
		t.Fatalf("deduped retry answered %+v, want the ledger's committed title/status", replayed)
	}
	if replayed.UpdatedSeq != seq {
		t.Fatalf("deduped retry answered UpdatedSeq %d, want the repaired head %d", replayed.UpdatedSeq, seq)
	}
	assertProjectionMatchesLedger(t, st, kern, scope, tasklog.NewSQLiteProjection(st))
}
