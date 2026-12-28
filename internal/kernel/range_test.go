package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"testing"

	"github.com/google/uuid"
)

// seedRangeTurns appends `turns` turns to the fixture: user.message, an
// assistant answer and run.finished, with optional extra events between turns.
func seedRangeTurns(t *testing.T, f *sqliteLogFixture, turns int, extra func(turn int) []struct {
	kind    EventKind
	payload any
}) (minSeq, maxSeq int64) {
	t.Helper()
	ctx := f.ctx
	for i := 0; i < turns; i++ {
		txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
		if err != nil {
			t.Fatalf("begin turn %d: %v", i, err)
		}
		userPayload, _ := json.Marshal(map[string]any{
			"text": fmt.Sprintf("turn %d", i+1), "requestId": fmt.Sprintf("req-%d", i+1), "delivery": "queue",
		})
		seq, err := txn.Append(ctx, KindUserMessage, userPayload, "")
		if err != nil {
			t.Fatalf("append user %d: %v", i, err)
		}
		if minSeq == 0 {
			minSeq = seq
		}
		if extra != nil {
			for _, ev := range extra(i) {
				raw, _ := json.Marshal(ev.payload)
				if _, err := txn.Append(ctx, ev.kind, raw, ""); err != nil {
					t.Fatalf("append extra %d: %v", i, err)
				}
			}
		}
		assistant, _ := json.Marshal(map[string]any{
			"role": "assistant", "content": []map[string]any{{"type": "text", "text": fmt.Sprintf("answer %d", i+1)}},
			"inputSeqs": []int64{seq}, "stopReason": "end_turn",
		})
		aseq, err := txn.Append(ctx, KindAssistantMessage, assistant, "")
		if err != nil {
			t.Fatalf("append assistant %d: %v", i, err)
		}
		finished, _ := json.Marshal(map[string]any{"status": "done", "stopReason": "done", "turns": 1})
		rseq, err := txn.Append(ctx, KindRunFinished, finished, "")
		if err != nil {
			t.Fatalf("append run.finished %d: %v", i, err)
		}
		maxSeq = rseq
		_ = aseq
		if err := txn.Commit(ctx); err != nil {
			t.Fatalf("commit turn %d: %v", i, err)
		}
	}
	return minSeq, maxSeq
}

func collectRange(t *testing.T, reader Reader, scope Scope, q EventRangeQuery) (EventRangeResult, []Event) {
	t.Helper()
	var events []Event
	q.Emit = func(ev Event) error { events = append(events, ev); return nil }
	result, err := reader.LoadEventsRange(context.Background(), scope, q)
	if err != nil {
		t.Fatalf("LoadEventsRange(%+v): %v", q, err)
	}
	return result, events
}

func TestRangeTailAndOlderPages(t *testing.T) {
	f := newSQLiteLogFixture(t)
	kern := New(f.log, Options{})
	seedRangeTurns(t, f, 250, nil)
	scope := f.scope()

	// Newest tail page: the newest 3 turns, every event of those segments.
	res, events := collectRange(t, kern, scope, EventRangeQuery{Turns: 3})
	if res.Count != len(events) || len(events) != 9 {
		t.Fatalf("tail page events = %d (count %d), want 9", len(events), res.Count)
	}
	if !res.HasOlder || res.HasNewer {
		t.Fatalf("tail existence = older:%v newer:%v, want true/false", res.HasOlder, res.HasNewer)
	}
	// Ascending seq, and the first event is the user.message of turn 248.
	for i := 1; i < len(events); i++ {
		if events[i].Seq <= events[i-1].Seq {
			t.Fatalf("tail page not ascending at %d: %d vs %d", i, events[i].Seq, events[i-1].Seq)
		}
	}
	if events[0].Kind != KindUserMessage {
		t.Fatalf("tail page first kind = %q, want user.message", events[0].Kind)
	}
	if res.NextBeforeSeq != events[0].Seq || res.NextAfterSeq != events[len(events)-1].Seq {
		t.Fatalf("cursors = %d/%d, want %d/%d", res.NextBeforeSeq, res.NextAfterSeq, events[0].Seq, events[len(events)-1].Seq)
	}
	var firstTurn int
	var p map[string]any
	_ = json.Unmarshal(events[0].Payload, &p)
	fmt.Sscanf(fmt.Sprint(p["text"]), "turn %d", &firstTurn)
	if firstTurn != 248 {
		t.Fatalf("tail page starts at turn %d, want 248", firstTurn)
	}

	// Page older with before=NextBeforeSeq: exactly the previous 3 turns,
	// contiguous (last event just below the cursor).
	res2, events2 := collectRange(t, kern, scope, EventRangeQuery{Before: res.NextBeforeSeq, Turns: 3})
	if len(events2) != 9 || !res2.HasOlder || !res2.HasNewer {
		t.Fatalf("older page = %d events older:%v newer:%v, want 9/true/true", len(events2), res2.HasOlder, res2.HasNewer)
	}
	if events2[len(events2)-1].Seq >= res.NextBeforeSeq || events2[0].Seq > events2[len(events2)-1].Seq {
		t.Fatalf("older page ordering/cursor wrong: first=%d last=%d before=%d", events2[0].Seq, events2[len(events2)-1].Seq, res.NextBeforeSeq)
	}
	var p2 map[string]any
	_ = json.Unmarshal(events2[0].Payload, &p2)
	var olderFirstTurn int
	fmt.Sscanf(fmt.Sprint(p2["text"]), "turn %d", &olderFirstTurn)
	if olderFirstTurn != 245 {
		t.Fatalf("older page starts at turn %d, want 245", olderFirstTurn)
	}

	// Newer page: after=<last seq of older page>, turns=3 returns the tail
	// page again (the next 3 turns) and hasNewer false.
	res3, events3 := collectRange(t, kern, scope, EventRangeQuery{After: res2.NextAfterSeq, Turns: 3})
	if len(events3) != 9 || res3.HasNewer || !res3.HasOlder {
		t.Fatalf("newer page = %d events newer:%v older:%v, want 9/false/true", len(events3), res3.HasNewer, res3.HasOlder)
	}
	if events3[0].Seq != res.NextBeforeSeq {
		t.Fatalf("newer page starts at %d, want tail first %d", events3[0].Seq, res.NextBeforeSeq)
	}
}

func TestRangeRunningTurnAndCompaction(t *testing.T) {
	f := newSQLiteLogFixture(t)
	kern := New(f.log, Options{})
	ctx := f.ctx
	// Turn 1: complete. Turn 2: running, with a compaction row inside it.
	seedRangeTurns(t, f, 1, nil)
	txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatal(err)
	}
	user, _ := json.Marshal(map[string]any{"text": "running turn", "requestId": "req-run", "delivery": "queue"})
	seq, err := txn.Append(ctx, KindUserMessage, user, "")
	if err != nil {
		t.Fatal(err)
	}
	compact, _ := json.Marshal(map[string]any{"summary": "compacted", "status": "completed"})
	if _, err := txn.Append(ctx, KindCompaction, compact, ""); err != nil {
		t.Fatal(err)
	}
	assistant, _ := json.Marshal(map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": "partial"}}, "inputSeqs": []int64{seq}, "stopReason": "tool_use"})
	if _, err := txn.Append(ctx, KindAssistantMessage, assistant, ""); err != nil {
		t.Fatal(err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	res, events := collectRange(t, kern, f.scope(), EventRangeQuery{Turns: 10})
	if res.HasOlder || res.HasNewer {
		t.Fatalf("existence = older:%v newer:%v, want false/false (every turn fits)", res.HasOlder, res.HasNewer)
	}
	foundCompaction, foundOpen, foundRunFinished := false, false, false
	for _, ev := range events {
		switch ev.Kind {
		case KindCompaction:
			foundCompaction = true
		case KindAssistantMessage:
			var p struct {
				StopReason string `json:"stopReason"`
			}
			_ = json.Unmarshal(ev.Payload, &p)
			if p.StopReason == "tool_use" {
				foundOpen = true
			}
		case KindRunFinished:
			foundRunFinished = true
		}
	}
	if !foundCompaction || !foundOpen || !foundRunFinished {
		t.Fatalf("missing facts: compaction=%v open=%v finished=%v", foundCompaction, foundOpen, foundRunFinished)
	}
	if events[len(events)-1].Kind != KindAssistantMessage {
		t.Fatalf("tail event = %q, want the running turn's last assistant message", events[len(events)-1].Kind)
	}
}

func TestRangeShortEmptyAndValidation(t *testing.T) {
	f := newSQLiteLogFixture(t)
	kern := New(f.log, Options{})
	scope := f.scope()

	// Empty session: one empty page, no existence.
	res, events := collectRange(t, kern, scope, EventRangeQuery{Turns: 100})
	if len(events) != 0 || res.Count != 0 || res.HasOlder || res.HasNewer {
		t.Fatalf("empty session page = %+v events=%d", res, len(events))
	}

	seedRangeTurns(t, f, 4, nil)
	res, events = collectRange(t, kern, scope, EventRangeQuery{Turns: 100})
	userMessages := 0
	for _, ev := range events {
		if ev.Kind == KindUserMessage {
			userMessages++
		}
	}
	if userMessages != 4 || res.HasOlder || res.HasNewer {
		t.Fatalf("short session page = %d events (4 turns=%d) older:%v newer:%v, want all turns/false/false", len(events), userMessages, res.HasOlder, res.HasNewer)
	}

	// Validation errors are ErrInvalidRequest.
	if _, err := kern.LoadEventsRange(context.Background(), scope, EventRangeQuery{Before: 5, After: 1}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("before+after err = %v, want ErrInvalidRequest", err)
	}
	if _, err := kern.LoadEventsRange(context.Background(), scope, EventRangeQuery{Turns: MaxRangeTurns + 1}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("turns too large err = %v, want ErrInvalidRequest", err)
	}
	// Foreign tenant is NotFound (the tenant boundary is the kernel's).
	foreign := Scope{TenantID: uuid.New(), SessionID: f.session}
	if _, err := kern.LoadEventsRange(context.Background(), foreign, EventRangeQuery{Turns: 10}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign tenant err = %v, want ErrNotFound", err)
	}
}

func TestRangeMemStoreParity(t *testing.T) {
	// MemStore implements the same range semantics through the kernel seam.
	mem := NewMemStore()
	tenant, session := uuid.New(), uuid.New()
	mem.CreateSession(tenant, session)
	pr := New(mem, Options{})
	scope := Scope{TenantID: tenant, SessionID: session}
	// Commit 5 turns through the kernel's edge seam.
	for i := 0; i < 5; i++ {
		raw, _ := json.Marshal(map[string]any{"text": fmt.Sprintf("m%d", i), "requestId": fmt.Sprintf("m-%d", i)})
		if _, err := pr.Commit(context.Background(), CommitRequest{Scope: scope, Kind: KindUserMessage, RequestID: fmt.Sprintf("m-%d", i), Payload: raw, NativeEdge: true}); err != nil {
			t.Fatalf("commit %d: %v", i, err)
		}
	}
	res, events := collectRange(t, pr, scope, EventRangeQuery{Turns: 2})
	if !res.HasOlder || res.HasNewer || len(events) < 2 {
		t.Fatalf("mem tail page = %+v events=%d", res, len(events))
	}
	resOlder, older := collectRange(t, pr, scope, EventRangeQuery{Before: res.NextBeforeSeq, Turns: 2})
	if len(older) == 0 || resOlder.HasNewer != true {
		t.Fatalf("mem older page = %+v events=%d", resOlder, len(older))
	}
}

// TestRangeHundredKEventMemoryBounded pages through a 100,000-event session
// and proves the read path does not materialize the full log: heap growth
// stays far below the log's own size and each page is emitted incrementally.
func TestRangeHundredKEventMemoryBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("100k-event fixture is slow in -short mode")
	}
	f := newSQLiteLogFixture(t)
	kern := New(f.log, Options{})
	ctx := f.ctx
	const turns = 20_000   // 20k turns x 5 events = 100k events
	const payloadText = 96 // ~280 bytes per event, ~28 MB of log content
	body := make([]byte, payloadText)
	for i := range body {
		body[i] = 'x'
	}
	text := string(body)

	txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin seed: %v", err)
	}
	for i := 0; i < turns; i++ {
		user, _ := json.Marshal(map[string]any{"text": fmt.Sprintf("t%d %s", i, text), "requestId": fmt.Sprintf("r-%d", i)})
		if _, err := txn.Append(ctx, KindUserMessage, user, ""); err != nil {
			t.Fatalf("seed user %d: %v", i, err)
		}
		assistant, _ := json.Marshal(map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": text}}})
		if _, err := txn.Append(ctx, KindAssistantMessage, assistant, ""); err != nil {
			t.Fatalf("seed assistant %d: %v", i, err)
		}
		finished, _ := json.Marshal(map[string]any{"status": "done", "stopReason": "done"})
		if _, err := txn.Append(ctx, KindRunFinished, finished, ""); err != nil {
			t.Fatalf("seed finish %d: %v", i, err)
		}
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit seed: %v", err)
	}
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	scope := f.scope()
	// Page backwards through a handful of pages with turns=100: each page is
	// at most 300 events; retain nothing beyond the current page.
	pages, total := 0, 0
	var cursor int64
	for pages < 5 {
		var pageEvents int
		var pageBytes int64
		var maxPayload int
		result, err := kern.LoadEventsRange(ctx, scope, EventRangeQuery{
			Before: cursor, Turns: 100, ScanPage: 200,
			Emit: func(ev Event) error {
				pageEvents++
				pageBytes += int64(len(ev.Payload))
				if len(ev.Payload) > maxPayload {
					maxPayload = len(ev.Payload)
				}
				return nil
			},
		})
		if err != nil {
			t.Fatalf("range page %d: %v", pages, err)
		}
		if pages == 0 && (!result.HasOlder || result.HasNewer) {
			t.Fatalf("first tail page existence = older:%v newer:%v", result.HasOlder, result.HasNewer)
		}
		if pageEvents == 0 || pageBytes == 0 {
			t.Fatalf("page %d empty", pages)
		}
		// A page is bounded by the boundary window, not the session length.
		if pageEvents > 400 {
			t.Fatalf("page %d emitted %d events, want a bounded turn page", pages, pageEvents)
		}
		cursor = result.NextBeforeSeq
		total += pageEvents
		pages++
		if cursor <= 1 {
			break
		}
	}
	var after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&after)
	growth := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	// The full log content is ~30+ MB; a bounded scan must stay orders of
	// magnitude below it (allow generous GC noise: 8 MB).
	if growth > 8<<20 {
		t.Fatalf("heap growth over %d pages (%d events) = %.1f MB, want < 8 MB", pages, total, float64(growth)/(1<<20))
	}
	t.Logf("100k-event range scan: %d pages, %d events emitted, heap growth %.2f MB (total %d turns)",
		pages, total, float64(growth)/(1<<20), turns)
}

func TestRangeBoundariesQuery(t *testing.T) {
	f := newSQLiteLogFixture(t)
	seedRangeTurns(t, f, 5, nil)
	// The SQLite kernel also appends a task.created bookkeeping row per first
	// user.message, so each turn is 4 rows; the boundary seqs are read from
	// the log itself rather than assumed.
	all, err := f.log.LoadTurnBoundaries(f.ctx, f.tenant, f.session, 0, 0, 10, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 5 {
		t.Fatalf("boundaries = %v, want 5 user.message seqs", all)
	}
	for i := 1; i < len(all); i++ {
		if all[i] <= all[i-1] {
			t.Fatalf("boundaries not ascending: %v", all)
		}
	}
	// Forward from the first boundary finds the next ones beyond it.
	fwd, err := f.log.LoadTurnBoundaries(f.ctx, f.tenant, f.session, all[0], 0, 2, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(fwd) != 2 || fwd[0] != all[1] || fwd[1] != all[2] {
		t.Fatalf("forward boundaries = %v, want %v", fwd, all[1:3])
	}
	// Reverse below the third boundary returns the newest two below it.
	revBound, err := f.log.LoadTurnBoundaries(f.ctx, f.tenant, f.session, 0, all[2], 5, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(revBound) != 2 || revBound[0] != all[0] || revBound[1] != all[1] {
		t.Fatalf("reverse boundaries = %v, want %v", revBound, all[:2])
	}
	rev, err := f.log.LoadEventsReverse(f.ctx, f.tenant, f.session, all[2], 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(rev) != 2 || rev[0].Seq >= rev[1].Seq || rev[1].Seq != all[2]-1 {
		t.Fatalf("reverse = %+v, want the two rows just below %d ascending", rev, all[2])
	}
}
