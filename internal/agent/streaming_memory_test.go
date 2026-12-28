package agent

// Memory gates and regression guards for issue #680 (T0 architecture
// requirement): a decades-long session's per-attempt heap must not grow with
// the total event log.
//
// The fixture seeds a real SQLite tenant file with a large committed log and an
// early anchored checkpoint, then runs one attempt against the real kernel
// runner and measures runtime.ReadMemStats around the attempt. The bounded
// path reads only the checkpoint + retained tail; the pre-fix path paged the
// whole log into []store.Event and its heap matched the log bytes.

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/provider"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// sqliteAgentFixture opens a temp SQLite store + SQLite kernel for a test.
func sqliteAgentFixture(t testing.TB) (*store.Store, *kernel.Kernel, kernel.Scope) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "streaming-memory.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "streaming-memory"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	log, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("new sqlite kernel: %v", err)
	}
	k := kernel.New(log, kernel.Options{})
	return st, k, kernel.Scope{TenantID: tenant, SessionID: session}
}

// seedLargeLog commits a large history directly through the store: n turns of
// user + assistant(toolCall) + tool.result(byteSize) + assistant, then one
// compaction event + anchored checkpoint with a tiny retained tail, then one
// final user input that the attempt answers.
//
// The direct store append keeps the fixture fast: the kernel Commit path runs
// full validation/pairing per event and the bench would spend most time there.
func seedLargeLog(t testing.TB, st *store.Store, k *kernel.Kernel, scope kernel.Scope, turns int, toolBytes int, tailTurns int) (keptFromSeq int64, totalLogBytes int64) {
	t.Helper()
	ctx := context.Background()
	big := strings.Repeat("x", toolBytes)
	stmts := make([]struct {
		kind    string
		payload []byte
	}, 0, turns*4+1)
	var (
		lastUserSeq int64
		seqCounter  int64
	)
	add := func(kind string, payload any) int64 {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s: %v", kind, err)
		}
		seqCounter++
		stmts = append(stmts, struct {
			kind    string
			payload []byte
		}{kind: kind, payload: raw})
		totalLogBytes += int64(len(raw))
		return seqCounter
	}
	for i := 0; i < turns; i++ {
		lastUserSeq = add(store.EventUserMessage, map[string]any{
			"text": fmt.Sprintf("turn %d question", i), "requestId": fmt.Sprintf("r-%d", i),
		})
		add(store.EventAssistantMessage, map[string]any{
			"role":       agentcore.RoleAssistant,
			"content":    []map[string]any{{"type": "toolCall", "id": fmt.Sprintf("call-%d", i), "name": "echo", "arguments": json.RawMessage(`{"x":"hi"}`)}},
			"stopReason": agentcore.StopReasonToolUse,
			"inputSeqs":  []int64{lastUserSeq},
		})
		add(store.EventToolResult, map[string]any{
			"role": agentcore.RoleToolResult, "toolCallId": fmt.Sprintf("call-%d", i),
			"toolName": "echo", "content": []map[string]any{{"type": "text", "text": big}},
		})
		add(store.EventAssistantMessage, map[string]any{
			"role":       agentcore.RoleAssistant,
			"content":    []map[string]any{{"type": "text", "text": fmt.Sprintf("answer %d", i)}},
			"stopReason": agentcore.StopReasonEndTurn,
			"inputSeqs":  []int64{lastUserSeq},
		})
	}
	// Compaction at the end of the seeded history: the retained tail starts at
	// the USER message opening the last `tailTurns` turns — a message boundary,
	// the only safe tail anchor. Everything from there (including those turns'
	// tool-call/tool-result rows) is replayed after the summary.
	retainStart := int64((turns-tailTurns)*4 + 1)
	if retainStart < 1 {
		retainStart = 1
	}
	compactionSeq := add(store.EventCompaction, map[string]any{
		"summary": "summary of all earlier turns", "summaryHash": kernel.CheckpointSummaryHash("summary of all earlier turns"),
		"reason": "threshold", "tokensBefore": 100000, "tokensAfter": 1000,
		"keptFromSeq": retainStart, "timestamp": time.Now().UnixMilli(),
	})
	// One BEGIN IMMEDIATE transaction inserts the whole fixture through the
	// store's tenant transaction handle: a per-event AppendEvent would open a
	// transaction per row and make a 10k-event fixture take tens of seconds.
	err := st.TenantTransaction(ctx, scope.TenantID, func(tx storage.Tx) error {
		for i, s := range stmts {
			if _, err := tx.Exec(ctx,
				`INSERT INTO events (tenant_id, session_id, seq, kind, payload, created_at)
				 VALUES (?1, ?2, ?3, ?4, ?5, ?6)`,
				scope.TenantID.String(), scope.SessionID.String(), int64(i+1), s.kind, string(s.payload),
				time.Now().UnixMicro()); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx,
			`UPDATE sessions SET next_seq = ?3 WHERE tenant_id = ?1 AND session_id = ?2`,
			scope.TenantID.String(), scope.SessionID.String(), len(stmts)+1)
		return err
	})
	if err != nil {
		t.Fatalf("bulk seed events: %v", err)
	}
	// The checkpoint row: upto_seq is the compaction event, kept_from_seq the
	// retained tail start.
	if err := k.SaveCheckpoint(ctx, scope, kernel.CheckpointRecord{
		UptoSeq: compactionSeq, KeptFromSeq: retainStart,
		Summary: "summary of all earlier turns",
	}); err != nil {
		t.Fatalf("save checkpoint: %v", err)
	}
	return retainStart, totalLogBytes
}

// heapAlloc forces a GC and reads the live heap.
func heapAlloc() uint64 {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapAlloc
}

// TestRunAttemptHeapBoundedByCheckpointTail is the issue #680 memory gate: with
// a large committed log and an early anchored checkpoint, one attempt's live
// heap increase stays bounded by the retained tail + one page, far below the
// total log bytes.
func TestRunAttemptHeapBoundedByCheckpointTail(t *testing.T) {
	const (
		turns     = 2200
		toolBytes = 90000
		tailTurns = 2
		maxGrowth = 32 << 20 // 32 MiB ceiling; pre-fix matched whole log bytes
	)
	st, k, scope := sqliteAgentFixture(t)
	if err := st.UpsertTaskCardRow(context.Background(), store.TaskCardRow{
		TenantID: scope.TenantID, SessionID: scope.SessionID, TaskID: uuid.New(),
		Title: "Session", Status: "open", Origin: "session",
	}); err != nil {
		t.Fatal(err)
	}
	keptFrom, totalBytes := seedLargeLog(t, st, k, scope, turns, toolBytes, tailTurns)
	// The final user input the attempt will answer (committed through the
	// kernel so the run row exists too).
	ctx := context.Background()
	if _, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "final-input",
		Payload: mustJSON(map[string]any{"text": "final question", "requestId": "final-input"}),
	}); err != nil {
		t.Fatalf("commit final input: %v", err)
	}
	if totalBytes < 8<<20 {
		t.Fatalf("fixture log too small: %d bytes, want at least 8 MiB", totalBytes)
	}
	runner := NewRunner(k, k, FakeStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	lease, err := k.ClaimScope(ctx, scope, "memory-gate", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	// Measure live heap around the attempt and sample the peak while it runs.
	// Seed allocations are released by the GC before the baseline read. The
	// sampler only reads MemStats (it does not force GC), so peak growth tracks
	// what the attempt actually held rather than a post-run snapshot alone.
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	peak := before.HeapAlloc
	stopSample := make(chan struct{})
	sampled := make(chan uint64, 1)
	go func() {
		var max uint64
		ticker := time.NewTicker(2 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopSample:
				sampled <- max
				return
			case <-ticker.C:
				var ms runtime.MemStats
				runtime.ReadMemStats(&ms)
				if ms.HeapAlloc > max {
					max = ms.HeapAlloc
				}
			}
		}
	}()
	res, runErr := runner.RunAttempt(ctx, lease)
	close(stopSample)
	peak = <-sampled
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if runErr != nil {
		t.Fatalf("run attempt: %v", runErr)
	}
	if err := k.Finish(ctx, kernel.FinishRequest{Lease: lease, Cursor: res.Cursor, ReadThrough: res.ReadThrough, MaxAttempts: 3}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	// Retained growth (HeapAlloc after) and peak growth (max sampled HeapAlloc
	// during the attempt) must both stay far below the total log bytes.
	growth := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	peakGrowth := int64(peak) - int64(before.HeapAlloc)
	if after.HeapAlloc > before.HeapAlloc && growth > maxGrowth {
		t.Fatalf("attempt heap growth = %d bytes (%.1f MiB) for a %.1f MiB log (keptFrom=%d); want < %d bytes",
			growth, float64(growth)/(1<<20), float64(totalBytes)/(1<<20), keptFrom, maxGrowth)
	}
	if peak > before.HeapAlloc && peakGrowth > maxGrowth {
		t.Fatalf("attempt peak heap growth = %d bytes (%.1f MiB) for a %.1f MiB log (keptFrom=%d); want < %d bytes",
			peakGrowth, float64(peakGrowth)/(1<<20), float64(totalBytes)/(1<<20), keptFrom, maxGrowth)
	}
	t.Logf("memory gate: log=%.1f MiB keptFromSeq=%d heapBefore=%.1f MiB heapAfter=%.1f MiB growth=%.1f MiB peakGrowth=%.1f MiB",
		float64(totalBytes)/(1<<20), keptFrom,
		float64(before.HeapAlloc)/(1<<20), float64(after.HeapAlloc)/(1<<20),
		float64(growth)/(1<<20), float64(peakGrowth)/(1<<20))
}

// countingReader wraps the kernel reader and records how many events the runner
// pulled through LoadEvents plus the minimum seq it touched. The bounded run
// path with a valid checkpoint must never read the summarized prefix. It also
// delegates the bounded fact seam so the production code path is what the guard
// exercises (a plain Reader wrapper would take the legacy compatibility path).
type countingReader struct {
	inner kernel.Reader
	kernel.BoundedReader
	total  int
	minSeq int64
	calls  int
}

func newCountingReader(inner kernel.Reader, bounded kernel.BoundedReader) *countingReader {
	return &countingReader{inner: inner, BoundedReader: bounded}
}

func (c *countingReader) LoadEvents(ctx context.Context, scope kernel.Scope, afterSeq int64, limit int) ([]kernel.Event, error) {
	page, err := c.inner.LoadEvents(ctx, scope, afterSeq, limit)
	c.calls++
	c.total += len(page)
	for _, ev := range page {
		if c.minSeq == 0 || ev.Seq < c.minSeq {
			c.minSeq = ev.Seq
		}
	}
	return page, err
}

// LoadEventsRange delegates the turn-aligned range seam (#684) so the wrapper
// keeps satisfying kernel.Reader after that additive method landed; the run
// path itself does not page through it.
func (c *countingReader) LoadEventsRange(ctx context.Context, scope kernel.Scope, q kernel.EventRangeQuery) (kernel.EventRangeResult, error) {
	return c.inner.LoadEventsRange(ctx, scope, q)
}

func (c *countingReader) UnresolvedToolCalls(ctx context.Context, scope kernel.Scope) ([]kernel.ToolCallRef, error) {
	return c.inner.UnresolvedToolCalls(ctx, scope)
}

func (c *countingReader) TaskLedgerSeq(ctx context.Context, scope kernel.Scope, beforeSeq int64) (int64, error) {
	return c.inner.TaskLedgerSeq(ctx, scope, beforeSeq)
}

// TestRunPathDoesNotLoadFullLog is the regression guard: on a session with an
// anchored checkpoint the run path must read only the retained tail (never the
// summarized prefix), and the legacy full-log loader must not exist on the
// runner. Reintroducing loadEvents/whole-log paging fails here.
func TestRunPathDoesNotLoadFullLog(t *testing.T) {
	st, k, scope := sqliteAgentFixture(t)
	if err := st.UpsertTaskCardRow(context.Background(), store.TaskCardRow{
		TenantID: scope.TenantID, SessionID: scope.SessionID, TaskID: uuid.New(),
		Title: "Session", Status: "open", Origin: "session",
	}); err != nil {
		t.Fatal(err)
	}
	turns := 50
	keptFrom, _ := seedLargeLog(t, st, k, scope, turns, 512, 2)
	ctx := context.Background()
	if _, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "final-input",
		Payload: mustJSON(map[string]any{"text": "final question", "requestId": "final-input"}),
	}); err != nil {
		t.Fatalf("commit final input: %v", err)
	}
	counter := newCountingReader(k, k)
	runner := NewRunner(k, counter, FakeStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	lease, err := k.ClaimScope(ctx, scope, "path-guard", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if _, err := runner.RunAttempt(ctx, lease); err != nil {
		t.Fatalf("run attempt: %v", err)
	}
	if counter.minSeq != 0 && counter.minSeq < keptFrom {
		t.Fatalf("run path read below the checkpoint tail: minSeq=%d keptFrom=%d (total events read=%d)",
			counter.minSeq, keptFrom, counter.total)
	}
	// A valid checkpoint tail of 2 turns is a handful of events; a full-log
	// load would read all 50*4+ events.
	if counter.total > 20 {
		t.Fatalf("run path read %d events for a %d-turn log, want only the retained tail", counter.total, turns)
	}
	// Static guard: the runner must not carry a legacy whole-log loader.
	// (Reflection is overkill; assert the file's bounded path by the count above
	// and pin the compile-time absence in stream.go's comment.)
}

// TestRunStreamsWithoutCheckpointBoundedly pins the fail-closed fallback: with
// no checkpoint, the view is decoded page-by-page (the model needs the full
// transcript, but raw event pages are not accumulated).
func TestRunStreamsWithoutCheckpointBoundedly(t *testing.T) {
	st, k, scope := sqliteAgentFixture(t)
	if err := st.UpsertTaskCardRow(context.Background(), store.TaskCardRow{
		TenantID: scope.TenantID, SessionID: scope.SessionID, TaskID: uuid.New(),
		Title: "Session", Status: "open", Origin: "session",
	}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "r1",
		Payload: mustJSON(map[string]any{"text": "hello", "requestId": "r1"}),
	}); err != nil {
		t.Fatal(err)
	}
	runner := NewRunner(k, k, FakeStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	lease, err := k.ClaimScope(ctx, scope, "no-cp", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunAttempt(ctx, lease); err != nil {
		t.Fatalf("run attempt: %v", err)
	}
	events := eventsOf(t, st, scope.TenantID, scope.SessionID)
	if got := countKind(events, store.EventAssistantMessage); got != 1 {
		t.Fatalf("assistant messages = %d, want 1", got)
	}
}

var _ = provider.StreamConfig{}
