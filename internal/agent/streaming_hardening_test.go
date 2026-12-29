package agent

// Always-on SQLite hardening tests for issue #680 review findings P2-1..P2-4.
//
// These run without KEEL_TEST_DSN so the bounded read path (checkpoint tail
// streaming, draft chunking, manual compaction recovery and checkpoint
// validation) is exercised in CI's default SQLite suite, not only through the
// PG-gated tests that skip without a DSN.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/compaction"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// failingLatestReader delegates every Reader/BoundedReader method to the real
// kernel except LatestEventSeq, which fails. The run attempt must fail rather
// than silently proceed with ReadThrough=0 (P2-1: shadowed err overwrote the
// watermark failure with the snapshot-anchor success).
type failingLatestReader struct {
	kernel.Reader
	kernel.BoundedReader
	err error
}

func (f *failingLatestReader) LatestEventSeq(ctx context.Context, scope kernel.Scope) (int64, error) {
	return 0, f.err
}

// TestRunAttemptFailsWhenLatestEventSeqFails pins P2-1: a failure to read the
// attempt's read high-water mark aborts the attempt before any commit; the
// run never settles done with readThrough=0.
func TestRunAttemptFailsWhenLatestEventSeqFails(t *testing.T) {
	st, k, scope := sqliteAgentFixture(t)
	ctx := context.Background()
	if err := st.UpsertTaskCardRow(ctx, store.TaskCardRow{
		TenantID: scope.TenantID, SessionID: scope.SessionID, TaskID: uuid.New(),
		Title: "Session", Status: "open", Origin: "session",
	}); err != nil {
		t.Fatal(err)
	}
	commitInput(t, k, scope, "r1", "hello", "", nil)
	lease, err := k.ClaimScope(ctx, scope, "latest-fail", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	oracleErr := errors.New("injected latest seq failure")
	reader := &failingLatestReader{Reader: k, BoundedReader: k, err: oracleErr}
	runner := NewRunner(k, reader, FakeStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	res, runErr := runner.RunAttempt(ctx, lease)
	if runErr == nil {
		t.Fatalf("RunAttempt = nil error, want the LatestEventSeq failure (res=%+v)", res)
	}
	if !errors.Is(runErr, oracleErr) && !strings.Contains(runErr.Error(), oracleErr.Error()) {
		t.Fatalf("RunAttempt err = %v, want the injected LatestEventSeq failure", runErr)
	}
	if res.ReadThrough != 0 || res.Cursor != 0 {
		t.Fatalf("failed attempt watermark = readThrough:%d cursor:%d, want 0/0", res.ReadThrough, res.Cursor)
	}
	if res.Summary.Status == kernel.RunSummaryDone {
		t.Fatalf("attempt settled done despite the LatestEventSeq failure: %+v", res.Summary)
	}
	if got := assistantEvents(eventsOf(t, st, scope.TenantID, scope.SessionID)); len(got) != 0 {
		t.Fatalf("failed attempt committed %d assistant message(s)", len(got))
	}
}

// TestDraftChunkCutNeverSplitsRunes pins P2-2: draft chunking is rune-safe so
// PostgreSQL TEXT never receives invalid UTF-8 from a long CJK/emoji stream.
func TestDraftChunkCutNeverSplitsRunes(t *testing.T) {
	// 3-byte CJK runes and 4-byte emoji runes placed so a raw 64 KiB slice
	// would land mid-rune.
	cjk := strings.Repeat("汉", 40000)   // 120000 bytes
	emoji := strings.Repeat("😀", 30000) // 120000 bytes
	mixed := cjk + emoji

	for _, s := range []string{cjk, emoji, mixed, strings.Repeat("a", 200000)} {
		rest := s
		chunks := 0
		for len(rest) > 0 {
			cut := draftChunkCut(rest)
			if cut <= 0 {
				t.Fatalf("draftChunkCut(%d bytes) = %d, want > 0", len(rest), cut)
			}
			if cut > draftChunkBytes {
				t.Fatalf("draftChunkCut = %d, exceeds bound %d", cut, draftChunkBytes)
			}
			chunk := rest[:cut]
			if !utf8.ValidString(chunk) {
				t.Fatalf("chunk %d (%d bytes) is not valid UTF-8", chunks, len(chunk))
			}
			rest = rest[cut:]
			chunks++
			if chunks > 1000 {
				t.Fatal("chunk loop did not terminate")
			}
		}
		if chunks < 2 {
			t.Fatalf("expected multiple chunks for %d bytes, got %d", len(s), chunks)
		}
	}

	// SQLite persistence with a long CJK/emoji stream: every stored chunk is
	// valid UTF-8 and the concatenation reconstructs the original text.
	st, k, scope := sqliteAgentFixture(t)
	_ = st
	ctx := context.Background()
	lease := kernel.Lease{Scope: scope, Token: kernel.OwnerToken{Owner: "a", Epoch: 1}}
	d := &draftWriter{
		store: k, scope: scope, attemptID: attemptDraftID(lease), maxBytes: 4 << 20,
		last: map[string]string{},
	}
	d.observe(ctx, agentcore.MessageUpdateEvent{Message: agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		Content:   agentcore.ContentList{agentcore.NewTextContent(mixed)},
	}})
	chunks, err := k.ListDraft(ctx, scope, attemptDraftID(lease), 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) < 2 {
		t.Fatalf("draft chunks = %d, want multiple chunks for a %d-byte stream", len(chunks), len(mixed))
	}
	var rebuilt strings.Builder
	for i, c := range chunks {
		if !utf8.ValidString(c.Payload) {
			t.Fatalf("chunk %d is not valid UTF-8", i)
		}
		if len(c.Payload) > draftChunkBytes {
			t.Fatalf("chunk %d payload %d exceeds bound %d", i, len(c.Payload), draftChunkBytes)
		}
		rebuilt.WriteString(c.Payload)
	}
	if rebuilt.String() != mixed {
		t.Fatal("reassembled draft chunks differ from the streamed text")
	}
}

// TestManualCompactUsesBoundedUnresolvedCheck pins P2-3: manual compaction no
// longer pages the whole log through UnresolvedToolCalls. On a large log with
// many old tool calls plus a tiny retained tail, the call's heap stays bounded
// and does not scale with the old tool-result bytes.
func TestManualCompactUsesBoundedUnresolvedCheck(t *testing.T) {
	st, k, scope := sqliteAgentFixture(t)
	ctx := context.Background()
	if err := st.UpsertTaskCardRow(ctx, store.TaskCardRow{
		TenantID: scope.TenantID, SessionID: scope.SessionID, TaskID: uuid.New(),
		Title: "Session", Status: "open", Origin: "session",
	}); err != nil {
		t.Fatal(err)
	}
	const (
		turns     = 1500
		toolBytes = 60000
		tailTurns = 2
	)
	_, totalBytes := seedLargeLog(t, st, k, scope, turns, toolBytes, tailTurns)
	commitInput(t, k, scope, "tail-input", "please compact now", "", nil)
	if totalBytes < 8<<20 {
		t.Fatalf("fixture log too small: %d bytes", totalBytes)
	}
	policy := compaction.CheckpointPolicy{Enabled: true, RetainTokens: 10, ManualCompact: true}
	runner := NewRunner(k, k, shortSummaryStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	runner.Compaction = &CompactionOptions{
		ContextWindow: 100000,
		Settings:      compaction.CompactionSettings{Enabled: true, KeepRecentTokens: 10},
		Policy:        &policy,
	}
	lease, err := k.ClaimScope(ctx, scope, "manual-bounded", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	res, err := runner.CompactNow(ctx, lease, "manual-bounded-1")
	if err != nil {
		t.Fatalf("CompactNow: %v", err)
	}
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if !res.Performed && !res.Replayed {
		t.Fatalf("CompactNow = %+v, want performed or replayed", res)
	}
	// The old full-log UnresolvedToolCalls scan materialised every assistant /
	// tool payload paged through (~log size); the bounded path builds only the
	// retained tail + pages.
	if after.HeapAlloc > before.HeapAlloc {
		growth := after.HeapAlloc - before.HeapAlloc
		if growth > 16<<20 {
			t.Fatalf("manual compaction heap growth = %.1f MiB for a %.1f MiB log; want bounded",
				float64(growth)/(1<<20), float64(totalBytes)/(1<<20))
		}
	}
}

// seedSQLiteCompaction writes a committed compaction event + anchored
// checkpoint over a manually built history, returning the checkpoint so a test
// can corrupt it. The history is deliberately shaped so the summarized input
// is OUTSIDE the retained tail (kept_from_seq points past it):
//
//	seq1 user "remember ALPHA" (summarized; consumed by seq2)
//	seq2 assistant answer consuming [1]
//	seq3 user "later input" (tail anchor, kept_from_seq=3)
//	seq4 compaction event (summary "summary of ALPHA", kept_from_seq=3)
//	checkpoint upto_seq=4 kept_from_seq=3
//
// With kept_from_seq=1 the summarized input was replayed even when the
// checkpoint was wrongly accepted, so a corrupt-checkpoint test could pass
// without ever taking the fallback path; anchoring the tail at seq3 makes
// "remember ALPHA" observable only when the checkpoint is rejected.
func seedSQLiteCompaction(t *testing.T, st *store.Store, k *kernel.Kernel, scope kernel.Scope) kernel.Checkpoint {
	t.Helper()
	ctx := context.Background()
	commitInput(t, k, scope, "r1", "remember ALPHA", "", nil)
	lease, err := k.ClaimScope(ctx, scope, "seed-compaction", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	assistantRaw, err := json.Marshal(agentcore.AssistantMessage{
		RoleField:  agentcore.RoleAssistant,
		Content:    agentcore.ContentList{agentcore.NewTextContent("noted ALPHA")},
		StopReason: agentcore.StopReasonEndTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	assistantRaw, err = attachInputSeqs(assistantRaw, []int64{1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindAssistantMessage, Token: lease.Token,
		GenerationID: "gen-seed", Payload: assistantRaw,
	}); err != nil {
		t.Fatalf("commit assistant: %v", err)
	}
	if err := k.Release(ctx, lease); err != nil {
		t.Fatalf("release: %v", err)
	}
	// Tail anchor at the next user message, after the summarized exchange.
	commitInput(t, k, scope, "r-tail", "later input", "", nil)
	lease2, err := k.ClaimScope(ctx, scope, "seed-compaction-2", time.Minute)
	if err != nil {
		t.Fatalf("claim 2: %v", err)
	}
	summary := "summary of ALPHA"
	compRaw, err := json.Marshal(map[string]any{
		"summary": summary, "summaryHash": kernel.CheckpointSummaryHash(summary),
		"tokensBefore": 100, "tokensAfter": 10, "keptFromSeq": 3,
		"reason": "threshold", "timestamp": time.Now().UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	compRev, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindCompaction, Token: lease2.Token, Payload: compRaw,
	})
	if err != nil {
		t.Fatalf("commit compaction: %v", err)
	}
	if err := k.SaveCheckpoint(ctx, scope, kernel.CheckpointRecord{
		UptoSeq: compRev.Seq, KeptFromSeq: 3, Summary: summary,
	}); err != nil {
		t.Fatalf("save checkpoint: %v", err)
	}
	if err := k.Release(ctx, lease2); err != nil {
		t.Fatalf("release 2: %v", err)
	}
	cp, found, err := k.LoadCheckpoint(ctx, scope)
	if err != nil || !found {
		t.Fatalf("load seeded checkpoint = (found=%v, err=%v)", found, err)
	}
	return cp
}

// execSQLiteAttempt claims the session and runs one attempt with a recording
// stream, returning the transcript the provider was asked with.
func execSQLiteAttempt(t *testing.T, st *store.Store, k *kernel.Kernel, scope kernel.Scope) []agentcore.Message {
	t.Helper()
	ctx := context.Background()
	recorder := &checkpointRecordingStream{}
	runner := NewRunner(k, k, recorder.stream, "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	lease, err := k.ClaimScope(ctx, scope, "sqlite-attempt", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	res, err := runner.RunAttempt(ctx, lease)
	if err != nil {
		t.Fatalf("RunAttempt: %v", err)
	}
	if err := k.Finish(ctx, kernel.FinishRequest{Lease: lease, Cursor: res.Cursor, ReadThrough: res.ReadThrough, MaxAttempts: 3}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	return recorder.last(t)
}

// banningUnresolvedReader delegates Reader/BoundedReader to the kernel but
// records and fails any UnresolvedToolCalls call: manual compaction must use
// the bounded streamed view instead of the full-log scan (P2-3).
type banningUnresolvedReader struct {
	kernel.Reader
	kernel.BoundedReader
	calls *int
}

func (b *banningUnresolvedReader) UnresolvedToolCalls(ctx context.Context, scope kernel.Scope) ([]kernel.ToolCallRef, error) {
	*b.calls++
	return nil, errors.New("UnresolvedToolCalls must not be called by manual compaction")
}

// TestSQLiteManualCompactRefusesDanglingToolCall is the always-on (SQLite)
// counterpart of the PG-gated TestManualCompactRefusesDanglingToolCall: an
// assistant tool call with no committed result must be refused by
// openToolCallInView without committing a compaction event. It pins the
// dangling-view branch so an openToolCallInView → return false mutation fails
// in CI without KEEL_TEST_DSN.
func TestSQLiteManualCompactRefusesDanglingToolCall(t *testing.T) {
	st, k, scope := sqliteAgentFixture(t)
	ctx := context.Background()
	if err := st.UpsertTaskCardRow(ctx, store.TaskCardRow{
		TenantID: scope.TenantID, SessionID: scope.SessionID, TaskID: uuid.New(),
		Title: "Session", Status: "open", Origin: "session",
	}); err != nil {
		t.Fatal(err)
	}
	commitInput(t, k, scope, "r1", "call a tool", "queue", nil)
	lease, err := k.ClaimScope(ctx, scope, "sqlite-dangling", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	assistant := agentcore.AssistantMessage{
		RoleField:  agentcore.RoleAssistant,
		Content:    agentcore.ContentList{agentcore.NewToolCallContent("call-open", "echo", json.RawMessage(`{"x":"y"}`))},
		StopReason: agentcore.StopReasonToolUse,
	}
	raw, err := json.Marshal(assistant)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindAssistantMessage, Token: lease.Token,
		GenerationID: "gen-sqlite-open", Payload: raw,
	}); err != nil {
		t.Fatalf("commit dangling assistant: %v", err)
	}
	commitInput(t, k, scope, "r2", "next user", "queue", nil)
	if err := k.Release(ctx, lease); err != nil {
		t.Fatalf("release: %v", err)
	}

	policy := compaction.CheckpointPolicy{Enabled: true, RetainTokens: 10, ManualCompact: true}
	runner := NewRunner(k, k, shortSummaryStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	runner.Compaction = &CompactionOptions{
		ContextWindow: 100000,
		Settings:      compaction.CompactionSettings{Enabled: true, KeepRecentTokens: 10},
		Policy:        &policy,
	}
	manualLease, err := k.ClaimScope(ctx, scope, "sqlite-dangling-manual", time.Minute)
	if err != nil {
		t.Fatalf("claim manual: %v", err)
	}
	before := countKind(eventsOf(t, st, scope.TenantID, scope.SessionID), store.EventCompaction)
	if _, err := runner.CompactNow(ctx, manualLease, "sqlite-manual-tool"); !errors.Is(err, ErrManualCompactToolCallOpen) {
		t.Fatalf("CompactNow err = %v, want ErrManualCompactToolCallOpen", err)
	}
	after := countKind(eventsOf(t, st, scope.TenantID, scope.SessionID), store.EventCompaction)
	if after != before {
		t.Fatalf("dangling-tool compaction committed %d event(s)", after-before)
	}
}

// TestManualCompactDoesNotCallUnresolvedToolCalls is the P2-3 guard/mutation
// proof: a runner whose Reader fails UnresolvedToolCalls still compacts
// successfully, and a dangling call inside the bounded view is still refused.
func TestManualCompactDoesNotCallUnresolvedToolCalls(t *testing.T) {
	st, k, scope := sqliteAgentFixture(t)
	ctx := context.Background()
	if err := st.UpsertTaskCardRow(ctx, store.TaskCardRow{
		TenantID: scope.TenantID, SessionID: scope.SessionID, TaskID: uuid.New(),
		Title: "Session", Status: "open", Origin: "session",
	}); err != nil {
		t.Fatal(err)
	}
	commitInput(t, k, scope, "r1", strings.Repeat("context filler ALPHA. ", 300), "", nil)
	runner0 := NewRunner(k, k, FakeStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner0)
	if _, err := execRun(t, k, runner0, scope.TenantID, scope.SessionID); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	commitInput(t, k, scope, "r2", "please compact now", "", nil)

	calls := 0
	reader := &banningUnresolvedReader{Reader: k, BoundedReader: k, calls: &calls}
	policy := compaction.CheckpointPolicy{Enabled: true, RetainTokens: 10, ManualCompact: true}
	runner := NewRunner(k, reader, shortSummaryStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	runner.Compaction = &CompactionOptions{
		ContextWindow: 100000,
		Settings:      compaction.CompactionSettings{Enabled: true, KeepRecentTokens: 10},
		Policy:        &policy,
	}
	lease, err := k.ClaimScope(ctx, scope, "manual-no-scan", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	res, err := runner.CompactNow(ctx, lease, "manual-no-scan-1")
	if err != nil {
		t.Fatalf("CompactNow with UnresolvedToolCalls banned: %v (calls=%d)", err, calls)
	}
	if calls != 0 {
		t.Fatalf("manual compaction called UnresolvedToolCalls %d times, want 0", calls)
	}
	if !res.Performed {
		t.Fatalf("CompactNow = %+v, want performed", res)
	}
}

func mustClaim(t *testing.T, k *kernel.Kernel, scope kernel.Scope, owner string) kernel.Lease {
	t.Helper()
	lease, err := k.ClaimScope(context.Background(), scope, owner, time.Minute)
	if err != nil {
		t.Fatalf("claim %s: %v", owner, err)
	}
	return lease
}

func transcriptContains(msgs []agentcore.Message, needle string) bool {
	return firstUserMessageIn(msgs, needle)
}

func firstUserMessageIn(msgs []agentcore.Message, needle string) bool {
	for _, m := range msgs {
		switch msg := m.(type) {
		case agentcore.UserMessage:
			if strings.Contains(ContentText(msg.Content), needle) {
				return true
			}
		case agentcore.ToolResultMessage:
			if strings.Contains(ContentText(msg.Content), needle) {
				return true
			}
		}
	}
	return false
}

// TestSQLiteCorruptCheckpointFallsBack is the always-on (SQLite) coverage for
// P2-4: a corrupt checkpoint projection (empty summary, tail anchor beyond the
// compaction, upto_seq not a compaction event) is rejected by the bounded
// validator and the attempt streams the full log so the summarized input is
// visible again. The control subcase pins that the fixture actually observes a
// usable checkpoint (the summarized input stays hidden); without it a stubbed
// accept-all validator would keep the other subcases green.
func TestSQLiteCorruptCheckpointFallsBack(t *testing.T) {
	cases := []struct {
		name     string
		corrupt  func(t *testing.T, st *store.Store, tenant uuid.UUID, ctx context.Context, guardSeq int64)
		problem  string // exact checkpointProblemBounded reason; "" for the valid control
		fallback bool
	}{
		{
			name: "empty summary",
			corrupt: func(t *testing.T, st *store.Store, tenant uuid.UUID, ctx context.Context, _ int64) {
				t.Helper()
				execCorrupt(t, st, tenant, ctx, `UPDATE checkpoints SET summary = '', summary_hash = ''`)
			},
			problem:  "empty summary",
			fallback: true,
		},
		{
			name: "tail anchor beyond upto",
			corrupt: func(t *testing.T, st *store.Store, tenant uuid.UUID, ctx context.Context, _ int64) {
				t.Helper()
				execCorrupt(t, st, tenant, ctx, `UPDATE checkpoints SET kept_from_seq = 999999`)
			},
			problem:  "tail anchor is not before the compaction event",
			fallback: true,
		},
		{
			name: "upto is not a compaction",
			corrupt: func(t *testing.T, st *store.Store, tenant uuid.UUID, ctx context.Context, guardSeq int64) {
				t.Helper()
				// guardSeq is the committed "continue" user message: above
				// kept_from_seq and not a compaction event.
				execCorrupt(t, st, tenant, ctx, fmt.Sprintf(`UPDATE checkpoints SET upto_seq = %d`, guardSeq))
			},
			problem:  "compaction event is missing",
			fallback: true,
		},
		{
			name:     "control valid checkpoint uses summary",
			corrupt:  func(*testing.T, *store.Store, uuid.UUID, context.Context, int64) {},
			problem:  "",
			fallback: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, k, scope := sqliteAgentFixture(t)
			ctx := context.Background()
			if err := st.UpsertTaskCardRow(ctx, store.TaskCardRow{
				TenantID: scope.TenantID, SessionID: scope.SessionID, TaskID: uuid.New(),
				Title: "Session", Status: "open", Origin: "session",
			}); err != nil {
				t.Fatal(err)
			}
			seedSQLiteCompaction(t, st, k, scope)
			guardSeq := commitInput(t, k, scope, "r-guard", "continue", "", nil)
			tc.corrupt(t, st, scope.TenantID, ctx, guardSeq)

			// Assert the validator's own reason, not only the attempt's
			// transcript: a deleted specific branch must change the reason
			// even if another branch also rejects the row.
			cp, found, err := k.LoadCheckpoint(ctx, scope)
			if err != nil || !found {
				t.Fatalf("load corrupted checkpoint = (found=%v, err=%v)", found, err)
			}
			probe := NewRunner(k, k, FakeStream(), "fake", "fake", "", discardLog())
			problem, err := probe.checkpointProblemBounded(ctx, scope, cp, 0, true, 0)
			if err != nil {
				t.Fatalf("checkpointProblemBounded: %v", err)
			}
			if problem != tc.problem {
				t.Fatalf("checkpointProblemBounded = %q, want %q", problem, tc.problem)
			}

			msgs := execSQLiteAttempt(t, st, k, scope)
			visible := transcriptContains(msgs, "remember ALPHA")
			if visible != tc.fallback {
				t.Fatalf("summarized input visible = %v (fallback=%v), want %v", visible, tc.fallback, tc.fallback)
			}
		})
	}
}

// execCorrupt applies one checkpoint corruption statement in a tenant
// transaction.
func execCorrupt(t *testing.T, st *store.Store, tenant uuid.UUID, ctx context.Context, stmt string) {
	t.Helper()
	if err := st.TenantTransaction(ctx, tenant, func(tx storage.Tx) error {
		_, err := tx.Exec(ctx, stmt)
		return err
	}); err != nil {
		t.Fatalf("corrupt checkpoint (%s): %v", stmt, err)
	}
}

// TestSQLiteUnreadUnsafeCheckpointFallsBack pins the other half of P2-4: a
// structurally valid checkpoint whose kept_from_seq starts after an unread user
// input is unread-unsafe; the bounded validator must reject it and fall back to
// the full log (so the hidden input stays visible).
func TestSQLiteUnreadUnsafeCheckpointFallsBack(t *testing.T) {
	st, k, scope := sqliteAgentFixture(t)
	ctx := context.Background()
	if err := st.UpsertTaskCardRow(ctx, store.TaskCardRow{
		TenantID: scope.TenantID, SessionID: scope.SessionID, TaskID: uuid.New(),
		Title: "Session", Status: "open", Origin: "session",
	}); err != nil {
		t.Fatal(err)
	}
	// seq1 user ALPHA (consumed by seq2), seq2 assistant answer, seq3 user
	// "hidden" (never consumed), seq4 user "later" (the checkpoint anchor),
	// seq5 compaction event, checkpoint kept_from_seq=4. The unread input at
	// seq3 sits BELOW kept_from_seq and must make the projection unread-unsafe.
	commitInput(t, k, scope, "r1", "remember ALPHA", "", nil)
	lease, err := k.ClaimScope(ctx, scope, "seed-unread", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	assistantRaw, err := json.Marshal(agentcore.AssistantMessage{
		RoleField:  agentcore.RoleAssistant,
		Content:    agentcore.ContentList{agentcore.NewTextContent("noted ALPHA")},
		StopReason: agentcore.StopReasonEndTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	assistantRaw, err = attachInputSeqs(assistantRaw, []int64{1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindAssistantMessage, Token: lease.Token,
		GenerationID: "gen-unread", Payload: assistantRaw,
	}); err != nil {
		t.Fatalf("commit assistant: %v", err)
	}
	if err := k.Release(ctx, lease); err != nil {
		t.Fatalf("release: %v", err)
	}
	commitInput(t, k, scope, "r-hidden", "hidden input", "", nil)
	commitInput(t, k, scope, "r-later", "later input", "", nil)
	// Anchor the checkpoint tail at seq 4 (the "later" user message) after the
	// unread seq 3.
	afterRelease, err := k.ClaimScope(ctx, scope, "seed-unread-2", time.Minute)
	if err != nil {
		t.Fatalf("claim 2: %v", err)
	}
	summary := "summary of ALPHA"
	compRaw, err := json.Marshal(map[string]any{
		"summary": summary, "summaryHash": kernel.CheckpointSummaryHash(summary),
		"tokensBefore": 100, "tokensAfter": 10, "keptFromSeq": 4,
		"reason": "threshold", "timestamp": time.Now().UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	compRev, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindCompaction, Token: afterRelease.Token, Payload: compRaw,
	})
	if err != nil {
		t.Fatalf("commit compaction: %v", err)
	}
	if err := k.SaveCheckpoint(ctx, scope, kernel.CheckpointRecord{
		UptoSeq: compRev.Seq, KeptFromSeq: 4, Summary: summary,
	}); err != nil {
		t.Fatalf("save checkpoint: %v", err)
	}
	if err := k.Release(ctx, afterRelease); err != nil {
		t.Fatalf("release 2: %v", err)
	}
	commitInput(t, k, scope, "r-guard", "continue", "", nil)
	msgs := execSQLiteAttempt(t, st, k, scope)
	if !transcriptContains(msgs, "hidden input") {
		t.Fatal("unread-unsafe checkpoint hid the unread input instead of falling back to the full log")
	}
}
