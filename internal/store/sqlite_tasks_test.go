package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

// sqliteTaskExec runs a test-only statement inside a scoped tenant write
// transaction; an unscoped tenant row write is rejected by the guard.
func sqliteTaskExec(t *testing.T, st *Store, tenant uuid.UUID, statement string, args ...any) {
	t.Helper()
	ctx := context.Background()
	err := sqliteBackendOf(t, st).withTenantWrite(ctx, tenant, func(tx *sqliteadapter.Tx) error {
		_, err := tx.Exec(ctx, statement, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", statement, err)
	}
}

func TestSQLiteDurableTaskLifecycle(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tasks.db")
	st := openSQLiteTestStore(t, path)
	tenant, session := mustCreateSQLiteScope(t, st)

	taskID := uuid.New()
	started := time.Now().Add(-time.Second)
	row, err := st.CreateTask(ctx, TaskRow{
		TenantID: tenant, SessionID: session, TaskID: taskID,
		Kind: "pi.generation", Version: 2,
		Checkpoint: json.RawMessage(`{"phase":"request","attempt":1}`),
		Status:     "running",
		StartedAt:  &started,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if row.Kind != "pi.generation" || row.Version != 2 || row.Status != "running" || row.Restarts != 0 {
		t.Fatalf("created task = %+v", row)
	}
	if string(row.Input) != `{}` {
		t.Fatalf("default input = %s, want {}", row.Input)
	}
	if row.StartedAt == nil || row.StartedAt.UnixMicro() != started.UnixMicro() {
		t.Fatalf("started_at = %v, want %v", row.StartedAt, started)
	}
	again, err := st.CreateTask(ctx, TaskRow{
		TenantID: tenant, SessionID: session, TaskID: taskID, Kind: "pi.generation", Status: "pending",
	})
	if err != nil || again.Status != "running" {
		t.Fatalf("idempotent create = %+v err=%v, want the stored running row", again, err)
	}

	owner := uuid.New()
	ended := time.Now()
	row.Status = "terminal"
	row.Restarts = 3
	row.Owner = &owner
	row.EndedAt = &ended
	row.Outcome = json.RawMessage(`{"status":"completed","result":{"entryId":7}}`)
	row.Checkpoint = nil
	row.AbortRequested = true
	row.Background = true
	row.AbandonOnRestart = true
	if err := st.SaveTask(ctx, row); err != nil {
		t.Fatalf("save task: %v", err)
	}
	got, err := st.GetTask(ctx, tenant, session, taskID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	var outcome struct {
		Status string `json:"status"`
		Result struct {
			EntryID int64 `json:"entryId"`
		} `json:"result"`
	}
	if err := json.Unmarshal(got.Outcome, &outcome); err != nil {
		t.Fatalf("outcome json: %v (%s)", err, got.Outcome)
	}
	if got.Status != "terminal" || got.Restarts != 3 || got.Owner == nil || *got.Owner != owner ||
		outcome.Status != "completed" || outcome.Result.EntryID != 7 ||
		!got.AbortRequested || !got.Background || !got.AbandonOnRestart ||
		got.EndedAt == nil || got.EndedAt.UnixMicro() != ended.UnixMicro() || len(got.Checkpoint) != 0 {
		t.Fatalf("saved task = %+v outcome=%s", got, got.Outcome)
	}
	if live, err := st.ListTasks(ctx, tenant, session, true); err != nil || len(live) != 0 {
		t.Fatalf("terminal task listed live: %+v err=%v", live, err)
	}
	liveTaskID := uuid.New()
	if _, err := st.CreateTask(ctx, TaskRow{
		TenantID: tenant, SessionID: session, TaskID: liveTaskID, Kind: "pi.ask",
	}); err != nil {
		t.Fatal(err)
	}
	if live, err := st.ListTasks(ctx, tenant, session, true); err != nil || len(live) != 1 || live[0].TaskID != liveTaskID {
		t.Fatalf("live tasks = %+v err=%v", live, err)
	}
	if all, err := st.ListTasks(ctx, tenant, session, false); err != nil || len(all) != 2 {
		t.Fatalf("all tasks = %+v err=%v", all, err)
	}
	if _, err := st.GetTask(ctx, tenant, session, uuid.New()); err != ErrTaskNotFound {
		t.Fatalf("missing task = %v, want ErrTaskNotFound", err)
	}
	if err := st.SaveTask(ctx, TaskRow{
		TenantID: tenant, SessionID: session, TaskID: uuid.New(), Status: "pending",
	}); err != ErrTaskNotFound {
		t.Fatalf("save missing task = %v, want ErrTaskNotFound", err)
	}

	// Tenant isolation: the same session/task ids in another tenant are absent.
	tenantB, _ := mustCreateSQLiteScope(t, st)
	if _, err := st.GetTask(ctx, tenantB, session, taskID); err != ErrTaskNotFound {
		t.Fatalf("foreign task = %v, want ErrTaskNotFound", err)
	}
	if all, err := st.ListTasks(ctx, tenantB, session, false); err != nil || len(all) != 0 {
		t.Fatalf("foreign tasks = %+v err=%v", all, err)
	}

	// Restart durability.
	st.Close()
	st = openSQLiteTestStore(t, path)
	got, err = st.GetTask(ctx, tenant, session, taskID)
	if err != nil || got.Status != "terminal" || got.Restarts != 3 {
		t.Fatalf("task after restart = %+v err=%v", got, err)
	}
}

func TestSQLiteTaskEventsProjectionAndRebuild(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "task-events.db")
	st := openSQLiteTestStore(t, path)
	tenant, session := mustCreateSQLiteScope(t, st)
	taskID := uuid.New()

	kinds := []string{"task.started", "task.attached", "task.updated", "task.detached", "task.completed"}
	for i, kind := range kinds {
		if err := st.InsertTaskEventRow(ctx, TaskEventRow{
			TenantID: tenant, SessionID: session, Seq: int64(i + 1), TaskID: taskID,
			Kind: kind, Payload: json.RawMessage(`{"n":` + string(rune('1'+i)) + `}`),
		}); err != nil {
			t.Fatalf("insert event %d: %v", i+1, err)
		}
	}
	// The ledger sequence is the identity: a replayed row is a no-op.
	if err := st.InsertTaskEventRow(ctx, TaskEventRow{
		TenantID: tenant, SessionID: session, Seq: 1, TaskID: taskID,
		Kind: "task.replayed", Payload: json.RawMessage(`{"n":99}`),
	}); err != nil {
		t.Fatalf("duplicate insert: %v", err)
	}
	events, err := st.ListTaskEventRows(ctx, tenant, session, taskID)
	if err != nil || len(events) != 5 {
		t.Fatalf("task events = %+v err=%v", events, err)
	}
	if events[0].Kind != "task.started" || string(events[0].Payload) != `{"n":1}` {
		t.Fatalf("duplicate event overwrote seq 1: %+v", events[0])
	}
	for i := 1; i < len(events); i++ {
		if events[i].Seq != events[i-1].Seq+1 {
			t.Fatalf("event order = %+v", events)
		}
	}
	newest, err := st.ListSessionTaskEventRows(ctx, tenant, session, 3)
	if err != nil || len(newest) != 3 || newest[0].Seq != 3 || newest[2].Seq != 5 {
		t.Fatalf("newest page = %+v err=%v", newest, err)
	}
	all, err := st.ListSessionTaskEventRows(ctx, tenant, session, 0)
	if err != nil || len(all) != 5 {
		t.Fatalf("all session events = %+v err=%v", all, err)
	}
	attachments, err := st.ListSessionTaskAttachmentEventRows(ctx, tenant, session, 0)
	if err != nil || len(attachments) != 2 || attachments[0].Seq != 2 || attachments[1].Seq != 4 {
		t.Fatalf("attachment events = %+v err=%v", attachments, err)
	}
	one, err := st.ListSessionTaskAttachmentEventRows(ctx, tenant, session, 1)
	if err != nil || len(one) != 1 || one[0].Seq != 4 {
		t.Fatalf("newest attachment = %+v err=%v", one, err)
	}
	if count, err := st.CountTaskEvents(ctx, tenant, session); err != nil || count != 5 {
		t.Fatalf("count events = %d err=%v", count, err)
	}

	// Rebuild replaces the whole projection in one transaction.
	cards := []TaskCardRow{
		{TenantID: tenant, SessionID: session, TaskID: uuid.New(), Title: "root", Status: "open",
			Origin: "session", CreatedSeq: 1, UpdatedSeq: 1},
		{TenantID: tenant, SessionID: session, TaskID: uuid.New(), ParentTaskID: &taskID, Title: "child",
			Status: "open", Origin: "session", CreatedSeq: 2, UpdatedSeq: 2},
	}
	rebuilt := []TaskEventRow{
		{TenantID: tenant, SessionID: session, Seq: 10, TaskID: cards[0].TaskID, Kind: "task.created",
			Payload: json.RawMessage(`{"title":"root"}`)},
		{TenantID: tenant, SessionID: session, Seq: 11, TaskID: cards[1].TaskID, Kind: "task.created",
			Payload: json.RawMessage(`{"title":"child"}`)},
		{TenantID: tenant, SessionID: session, Seq: 12, TaskID: cards[1].TaskID, Kind: "task.attached",
			Payload: json.RawMessage(`{}`)},
	}
	if err := st.ReplaceTaskSessionProjection(ctx, tenant, session, cards, rebuilt); err != nil {
		t.Fatalf("replace projection: %v", err)
	}
	if count, err := st.CountTaskEvents(ctx, tenant, session); err != nil || count != 3 {
		t.Fatalf("count after rebuild = %d err=%v", count, err)
	}
	if listed, err := st.ListTaskCardRowsInCreationOrder(ctx, tenant, session, 0); err != nil || len(listed) != 2 ||
		listed[0].Title != "root" || listed[1].Title != "child" {
		t.Fatalf("cards after rebuild = %+v err=%v", listed, err)
	}
	if events, err := st.ListSessionTaskEventRows(ctx, tenant, session, 0); err != nil || len(events) != 3 ||
		events[0].Seq != 10 {
		t.Fatalf("events after rebuild = %+v err=%v", events, err)
	}
	// Running the same rebuild twice yields the same projection.
	if err := st.ReplaceTaskSessionProjection(ctx, tenant, session, cards, rebuilt); err != nil {
		t.Fatalf("idempotent rebuild: %v", err)
	}
	if count, err := st.CountTaskEvents(ctx, tenant, session); err != nil || count != 3 {
		t.Fatalf("count after second rebuild = %d err=%v", count, err)
	}

	// A projection row from another tenant/session is refused before any write.
	mismatched := TaskCardRow{TenantID: uuid.New(), SessionID: session, TaskID: uuid.New(), Title: "foreign"}
	if err := st.ReplaceTaskSessionProjection(ctx, tenant, session, []TaskCardRow{mismatched}, nil); err == nil {
		t.Fatal("mismatched projection row was accepted")
	}
	if count, err := st.CountTaskEvents(ctx, tenant, session); err != nil || count != 3 {
		t.Fatalf("projection changed after refusal: %d err=%v", count, err)
	}
	if err := st.ReplaceTaskSessionProjection(ctx, tenant, session, nil,
		[]TaskEventRow{{TenantID: tenant, SessionID: uuid.New(), Seq: 1, TaskID: taskID, Kind: "x"}}); err == nil {
		t.Fatal("mismatched projection event was accepted")
	}

	// Tenant isolation.
	tenantB, sessionB := mustCreateSQLiteScope(t, st)
	if count, err := st.CountTaskEvents(ctx, tenantB, session); err != nil || count != 0 {
		t.Fatalf("foreign event count = %d err=%v", count, err)
	}
	if events, err := st.ListSessionTaskEventRows(ctx, tenantB, session, 0); err != nil || len(events) != 0 {
		t.Fatalf("foreign session events = %+v err=%v", events, err)
	}
	if err := st.InsertTaskEventRow(ctx, TaskEventRow{
		TenantID: tenantB, SessionID: sessionB, Seq: 1, TaskID: uuid.New(), Kind: "task.created",
		Payload: json.RawMessage(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	if count, err := st.CountTaskEvents(ctx, tenant, session); err != nil || count != 3 {
		t.Fatalf("tenant A count after tenant B insert = %d err=%v", count, err)
	}

	// Restart durability for the projection.
	st.Close()
	st = openSQLiteTestStore(t, path)
	if count, err := st.CountTaskEvents(ctx, tenant, session); err != nil || count != 3 {
		t.Fatalf("count after restart = %d err=%v", count, err)
	}
	if cards, err := st.ListTaskCardRowsInCreationOrder(ctx, tenant, session, 0); err != nil || len(cards) != 2 {
		t.Fatalf("cards after restart = %+v err=%v", cards, err)
	}
}

func TestSQLiteListChildTaskCardRows(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "child-cards.db"))
	tenant, parentSession := mustCreateSQLiteScope(t, st)
	childSession := uuid.New()
	if err := st.CreateSession(ctx, tenant, childSession); err != nil {
		t.Fatal(err)
	}
	parentTask := uuid.New()
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: parentSession, TaskID: parentTask,
		Title: "parent", Status: "open", Origin: "session", CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatal(err)
	}
	children := []struct {
		id        uuid.UUID
		updatedAt int64
	}{
		{uuid.MustParse("00000000-0000-0000-0000-000000000001"), 100},
		{uuid.MustParse("00000000-0000-0000-0000-000000000002"), 200},
		{uuid.MustParse("00000000-0000-0000-0000-000000000003"), 300},
	}
	for i, child := range children {
		parent := parentTask
		if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
			TenantID: tenant, SessionID: childSession, TaskID: child.id,
			ParentTaskID: &parent, Title: "child", Status: "open", Origin: "session",
			CreatedSeq: int64(i + 2), UpdatedSeq: int64(i + 2),
		}); err != nil {
			t.Fatalf("upsert child %d: %v", i, err)
		}
		// Pin distinct activity timestamps so the keyset order is deterministic.
		sqliteTaskExec(t, st, tenant,
			`UPDATE task_cards SET updated_at=?3 WHERE tenant_id=?1 AND task_id=?2`,
			tenant.String(), child.id.String(), child.updatedAt)
	}

	listed, err := st.ListChildTaskCardRows(ctx, tenant, parentSession, 10, nil, nil)
	if err != nil || len(listed) != 3 {
		t.Fatalf("child cards = %+v err=%v", listed, err)
	}
	for i, child := range children {
		if listed[len(listed)-1-i].TaskID != child.id {
			t.Fatalf("child order = %+v, want newest first", listed)
		}
	}
	page, err := st.ListChildTaskCardRows(ctx, tenant, parentSession, 2, nil, nil)
	if err != nil || len(page) != 2 || page[0].TaskID != children[2].id || page[1].TaskID != children[1].id {
		t.Fatalf("first page = %+v err=%v", page, err)
	}
	afterTime := microTime(children[2].updatedAt)
	afterID := children[2].id
	next, err := st.ListChildTaskCardRows(ctx, tenant, parentSession, 10, &afterTime, &afterID)
	if err != nil || len(next) != 2 || next[0].TaskID != children[1].id || next[1].TaskID != children[0].id {
		t.Fatalf("keyset page = %+v err=%v", next, err)
	}
	if other, err := st.ListChildTaskCardRows(ctx, tenant, uuid.New(), 10, nil, nil); err != nil || len(other) != 0 {
		t.Fatalf("unrelated parent session = %+v err=%v", other, err)
	}
	tenantB, _ := mustCreateSQLiteScope(t, st)
	if foreign, err := st.ListChildTaskCardRows(ctx, tenantB, parentSession, 10, nil, nil); err != nil || len(foreign) != 0 {
		t.Fatalf("foreign child cards = %+v err=%v", foreign, err)
	}
}

func TestSQLiteTaskProjectionConcurrentWriters(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "task-race.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	taskID := uuid.New()
	cards := []TaskCardRow{
		{TenantID: tenant, SessionID: session, TaskID: taskID, Title: "card", Status: "open",
			Origin: "session", CreatedSeq: 1, UpdatedSeq: 1},
	}
	events := func(base int64) []TaskEventRow {
		var out []TaskEventRow
		for i := int64(0); i < 3; i++ {
			out = append(out, TaskEventRow{
				TenantID: tenant, SessionID: session, Seq: base + i, TaskID: taskID,
				Kind: "task.updated", Payload: json.RawMessage(`{}`),
			})
		}
		return out
	}

	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(base int64) {
			defer wg.Done()
			if err := st.ReplaceTaskSessionProjection(ctx, tenant, session, cards, events(base)); err != nil {
				errs <- err
			}
		}(int64(1 + i*10))
	}
	// Concurrent duplicate event inserts stay idempotent while rebuilds run.
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := st.InsertTaskEventRow(ctx, TaskEventRow{
				TenantID: tenant, SessionID: session, Seq: 500, TaskID: taskID,
				Kind: "task.updated", Payload: json.RawMessage(`{}`),
			}); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent projection writer: %v", err)
	}
	count, err := st.CountTaskEvents(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	// Every rebuild writes exactly three events; the final transaction is one of
	// them, so the count is either three (no seq 500 survived) or four.
	if count != 3 && count != 4 {
		t.Fatalf("event count after concurrent rebuilds = %d, want 3 or 4", count)
	}
	if listed, err := st.ListTaskCardRowsInCreationOrder(ctx, tenant, session, 0); err != nil || len(listed) != 1 {
		t.Fatalf("cards after concurrent rebuilds = %+v err=%v", listed, err)
	}
}

// TestSQLiteTaskCardUpsertDoesNotRollBackNewerParent pins the projection's
// sequence guard for parent_task_id: an older upsert (a replayed create or
// update) must not move the parent or the status back, and must not bump
// updated_at. It mirrors the PostgreSQL statement.
func TestSQLiteTaskCardUpsertDoesNotRollBackNewerParent(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "task-card-parent.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	taskID := uuid.New()
	parentA, parentB := uuid.New(), uuid.New()
	parent := func(id uuid.UUID) *uuid.UUID { return &id }

	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: taskID,
		ParentTaskID: parent(parentA), Title: "card", Status: "open", Origin: "human",
		CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: taskID,
		ParentTaskID: parent(parentB), Title: "card", Status: "in_progress", Origin: "human",
		CreatedSeq: 1, UpdatedSeq: 2,
	}); err != nil {
		t.Fatal(err)
	}
	before, err := st.GetTaskCardRow(ctx, tenant, session, taskID)
	if err != nil {
		t.Fatal(err)
	}

	// A replayed create (seq 1, parent A) arrives after the reparent.
	if err := st.UpsertTaskCardRow(ctx, TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: taskID,
		ParentTaskID: parent(parentA), Title: "card", Status: "open", Origin: "human",
		CreatedSeq: 1, UpdatedSeq: 1,
	}); err != nil {
		t.Fatal(err)
	}
	card, err := st.GetTaskCardRow(ctx, tenant, session, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if card.ParentTaskID == nil || *card.ParentTaskID != parentB {
		t.Fatalf("parent after stale upsert = %v, want B %s", card.ParentTaskID, parentB)
	}
	if card.Status != "in_progress" || card.UpdatedSeq != 2 {
		t.Fatalf("card after stale upsert = %+v", card)
	}
	if !card.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("updated_at moved on a stale upsert: %s -> %s", before.UpdatedAt, card.UpdatedAt)
	}
}
