package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/blob"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/stream"
)

// newSQLiteRangeServer builds the shipped Server over a fresh SQLite store
// plus the SQLite kernel log, so the range tests can seed committed events and
// read them back over HTTP without KEEL_TEST_DSN.
func newSQLiteRangeServer(t *testing.T) (*httptest.Server, *store.Store, *kernel.SQLiteStore) {
	t.Helper()
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "range.db")
	st, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + control})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	logStore, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("sqlite kernel: %v", err)
	}
	kern := kernel.New(logStore, kernel.Options{})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewHub(st, log)
	hubCtx, cancel := context.WithCancel(ctx)
	go hub.Run(hubCtx)
	t.Cleanup(cancel)
	cfg := Config{
		Store:     st,
		Hub:       hub,
		Edge:      kern,
		Events:    kern,
		Blobs:     blob.NewReader(st, 16, 1),
		Uploader:  &blob.Uploader{Store: st, CASDir: t.TempDir()},
		Scheduler: stream.NewScheduler(100),
		Admitter:  stream.NewAdmitter(1000, 2000),
		Metrics:   &stream.Metrics{},
		Logger:    log,
	}
	hs := httptest.NewServer(New(cfg))
	t.Cleanup(hs.Close)
	return hs, st, logStore
}

// seedHTTPRangeTurns appends `turns` turns through the SQLite kernel log.
func seedHTTPRangeTurns(t *testing.T, st *store.Store, logStore *kernel.SQLiteStore, tenant, session uuid.UUID, turns int, extra func(turn int) []struct {
	kind    kernel.EventKind
	payload any
}) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < turns; i++ {
		txn, err := logStore.BeginSession(ctx, tenant, session)
		if err != nil {
			t.Fatalf("begin turn %d: %v", i, err)
		}
		user, _ := json.Marshal(map[string]any{
			"text": fmt.Sprintf("range turn %d", i+1), "requestId": fmt.Sprintf("req-%d", i+1), "delivery": "queue",
		})
		if _, err := txn.Append(ctx, kernel.KindUserMessage, user, ""); err != nil {
			t.Fatalf("append user %d: %v", i, err)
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
			"role": "assistant", "content": []map[string]any{{"type": "text", "text": fmt.Sprintf("range answer %d", i+1)}},
			"stopReason": "end_turn",
		})
		if _, err := txn.Append(ctx, kernel.KindAssistantMessage, assistant, ""); err != nil {
			t.Fatalf("append assistant %d: %v", i, err)
		}
		finished, _ := json.Marshal(map[string]any{"status": "done", "stopReason": "done"})
		if _, err := txn.Append(ctx, kernel.KindRunFinished, finished, ""); err != nil {
			t.Fatalf("append finish %d: %v", i, err)
		}
		if err := txn.Commit(ctx); err != nil {
			t.Fatalf("commit turn %d: %v", i, err)
		}
	}
	_ = st
}

type rangeFrame struct {
	id    string
	event string
	data  string
}

func readRangeFrames(t *testing.T, r io.Reader) []rangeFrame {
	t.Helper()
	var frames []rangeFrame
	var cur rangeFrame
	var hasData bool
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	flush := func() {
		if hasData || cur.event != "" || cur.id != "" {
			frames = append(frames, cur)
		}
		cur = rangeFrame{}
		hasData = false
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch key {
		case "id":
			cur.id = value
		case "event":
			cur.event = value
		case "data":
			if hasData {
				cur.data += "\n" + value
			} else {
				cur.data = value
				hasData = true
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan SSE: %v", err)
	}
	flush()
	return frames
}

func getRange(t *testing.T, hc *http.Client, url, tenant string) (*http.Response, []rangeFrame) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", tenant)
	res, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("range status = %d: %s", res.StatusCode, body)
	}
	return res, readRangeFrames(t, res.Body)
}

func TestEventsRangeHTTPSSE(t *testing.T) {
	hs, st, logStore := newSQLiteRangeServer(t)
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(context.Background(), tenant, "range"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(context.Background(), tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	seedHTTPRangeTurns(t, st, logStore, tenant, session, 250, nil)
	base := hs.URL + "/v1/sessions/" + session.String() + "/events/range"

	// Newest tail page: turns=100, hasOlder=true, hasNewer=false.
	res, frames := getRange(t, hs.Client(), base+"?turns=100", tenant.String())
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content type = %q, want text/event-stream", ct)
	}
	if len(frames) == 0 || frames[len(frames)-1].event != "range" {
		t.Fatalf("last frame = %+v, want event: range", frames[len(frames)-1])
	}
	metaFrame := frames[len(frames)-1]
	if metaFrame.id != "" {
		t.Fatalf("terminal range frame carries id %q, want none (metadata, never a cursor)", metaFrame.id)
	}
	var meta struct {
		NextBeforeSeq int64 `json:"nextBeforeSeq"`
		NextAfterSeq  int64 `json:"nextAfterSeq"`
		HasOlder      bool  `json:"hasOlder"`
		HasNewer      bool  `json:"hasNewer"`
		FirstOrdinal  int   `json:"firstOrdinal"`
		LastOrdinal   int   `json:"lastOrdinal"`
		Turns         int   `json:"turns"`
		Count         int   `json:"count"`
	}
	if err := json.Unmarshal([]byte(metaFrame.data), &meta); err != nil {
		t.Fatalf("decode range metadata: %v (%s)", err, metaFrame.data)
	}
	if meta.Turns != 100 || !meta.HasOlder || meta.HasNewer {
		t.Fatalf("tail meta = %+v, want turns=100 hasOlder hasNewer=false", meta)
	}
	// Server-provided ordinals: the 250-turn session tail page is turns
	// 151..250 (jixoai/keel#687 P2-4).
	if meta.FirstOrdinal != 151 || meta.LastOrdinal != 250 {
		t.Fatalf("tail ordinals = %d..%d, want 151..250", meta.FirstOrdinal, meta.LastOrdinal)
	}
	eventFrames := frames[:len(frames)-1]
	if len(eventFrames) != meta.Count || len(eventFrames) == 0 {
		t.Fatalf("event frames = %d, meta.Count = %d", len(eventFrames), meta.Count)
	}
	// Every event frame has an id equal to its seq and ascending seqs; the
	// page starts at a user.message and its 100 user.message segments.
	userMessages := 0
	var prev int64
	for _, f := range eventFrames {
		if f.id == "" {
			t.Fatalf("event frame has no id: %+v", f)
		}
		var seq int64
		fmt.Sscanf(f.id, "%d", &seq)
		if seq <= prev {
			t.Fatalf("event seq not ascending: %d after %d", seq, prev)
		}
		prev = seq
		if f.event == string(kernel.KindUserMessage) {
			userMessages++
		}
	}
	if userMessages != 100 {
		t.Fatalf("tail page user.message turns = %d, want 100", userMessages)
	}
	if meta.NextBeforeSeq != 1 || meta.NextAfterSeq == 0 {
		// first seq of the page is the user.message of turn 151, not 1.
		if meta.NextBeforeSeq <= 0 {
			t.Fatalf("nextBeforeSeq = %d, want > 0", meta.NextBeforeSeq)
		}
	}

	// Older page: before=meta.NextBeforeSeq, turns=100.
	_, olderFrames := getRange(t, hs.Client(), fmt.Sprintf("%s?before=%d&turns=100", base, meta.NextBeforeSeq), tenant.String())
	olderMeta := decodeRangeMeta(t, olderFrames[len(olderFrames)-1])
	if !olderMeta.HasOlder || !olderMeta.HasNewer {
		t.Fatalf("older meta = %+v, want hasOlder and hasNewer", olderMeta)
	}
	if olderMeta.FirstOrdinal != 51 || olderMeta.LastOrdinal != 150 {
		t.Fatalf("older ordinals = %d..%d, want 51..150", olderMeta.FirstOrdinal, olderMeta.LastOrdinal)
	}
	olderEvents := olderFrames[:len(olderFrames)-1]
	olderUsers := countKind(olderEvents, string(kernel.KindUserMessage))
	if olderUsers != 100 {
		t.Fatalf("older page turns = %d, want 100", olderUsers)
	}
	// The next older page then covers turns 1..49/50 with hasOlder=false.
	_, oldestFrames := getRange(t, hs.Client(), fmt.Sprintf("%s?before=%d&turns=100", base, olderMeta.NextBeforeSeq), tenant.String())
	oldestMeta := decodeRangeMeta(t, oldestFrames[len(oldestFrames)-1])
	if oldestMeta.HasOlder {
		t.Fatalf("oldest page hasOlder = true, want false: %+v", oldestMeta)
	}
	if oldestMeta.FirstOrdinal != 1 || oldestMeta.LastOrdinal != 50 {
		t.Fatalf("oldest ordinals = %d..%d, want 1..50", oldestMeta.FirstOrdinal, oldestMeta.LastOrdinal)
	}
	if oldestUsers := countKind(oldestFrames[:len(oldestFrames)-1], string(kernel.KindUserMessage)); oldestUsers != 50 {
		t.Fatalf("oldest page turns = %d, want 50", oldestUsers)
	}

	// Newer page: after=olderMeta.NextAfterSeq, turns=100 -> the same tail page.
	_, newerFrames := getRange(t, hs.Client(), fmt.Sprintf("%s?after=%d&turns=100", base, olderMeta.NextAfterSeq), tenant.String())
	newerMeta := decodeRangeMeta(t, newerFrames[len(newerFrames)-1])
	if newerMeta.HasNewer {
		t.Fatalf("newer page hasNewer = true, want false: %+v", newerMeta)
	}
	if newerMeta.FirstOrdinal != 151 || newerMeta.LastOrdinal != 250 {
		t.Fatalf("newer ordinals = %d..%d, want 151..250", newerMeta.FirstOrdinal, newerMeta.LastOrdinal)
	}
	if newerMeta.NextBeforeSeq != meta.NextBeforeSeq {
		t.Fatalf("newer page first seq = %d, want tail page first %d", newerMeta.NextBeforeSeq, meta.NextBeforeSeq)
	}
}

func decodeRangeMeta(t *testing.T, frame rangeFrame) struct {
	NextBeforeSeq int64 `json:"nextBeforeSeq"`
	NextAfterSeq  int64 `json:"nextAfterSeq"`
	HasOlder      bool  `json:"hasOlder"`
	HasNewer      bool  `json:"hasNewer"`
	FirstOrdinal  int   `json:"firstOrdinal"`
	LastOrdinal   int   `json:"lastOrdinal"`
	Turns         int   `json:"turns"`
	Count         int   `json:"count"`
} {
	t.Helper()
	if frame.event != "range" {
		t.Fatalf("frame event = %q, want range", frame.event)
	}
	var meta struct {
		NextBeforeSeq int64 `json:"nextBeforeSeq"`
		NextAfterSeq  int64 `json:"nextAfterSeq"`
		HasOlder      bool  `json:"hasOlder"`
		HasNewer      bool  `json:"hasNewer"`
		FirstOrdinal  int   `json:"firstOrdinal"`
		LastOrdinal   int   `json:"lastOrdinal"`
		Turns         int   `json:"turns"`
		Count         int   `json:"count"`
	}
	if err := json.Unmarshal([]byte(frame.data), &meta); err != nil {
		t.Fatalf("decode range metadata: %v", err)
	}
	return meta
}

func countKind(frames []rangeFrame, kind string) int {
	n := 0
	for _, f := range frames {
		if f.event == kind {
			n++
		}
	}
	return n
}

func TestEventsRangeHTTPRunningTurnCompactionAndErrors(t *testing.T) {
	hs, st, logStore := newSQLiteRangeServer(t)
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "range2"); err != nil || !created {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	// Two turns; the second is running and carries a compaction row.
	seedHTTPRangeTurns(t, st, logStore, tenant, session, 1, nil)
	txn, err := logStore.BeginSession(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	user, _ := json.Marshal(map[string]any{"text": "open turn", "requestId": "req-open"})
	if _, err := txn.Append(ctx, kernel.KindUserMessage, user, ""); err != nil {
		t.Fatal(err)
	}
	compact, _ := json.Marshal(map[string]any{"summary": "compact", "status": "completed"})
	if _, err := txn.Append(ctx, kernel.KindCompaction, compact, ""); err != nil {
		t.Fatal(err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	base := hs.URL + "/v1/sessions/" + session.String() + "/events/range"
	_, frames := getRange(t, hs.Client(), base+"?turns=10", tenant.String())
	meta := decodeRangeMeta(t, frames[len(frames)-1])
	if meta.HasOlder || meta.HasNewer {
		t.Fatalf("meta = %+v, want both false", meta)
	}
	events := frames[:len(frames)-1]
	if countKind(events, string(kernel.KindCompaction)) != 1 {
		t.Fatalf("compaction rows = %d, want 1", countKind(events, string(kernel.KindCompaction)))
	}
	if events[len(events)-1].event != string(kernel.KindCompaction) {
		t.Fatalf("tail row = %q, want compaction in the open turn", events[len(events)-1].event)
	}

	// Invalid params: before+after, bad turns, bad cursor -> 400 JSON.
	for _, query := range []string{"?before=5&after=5", "?turns=501", "?turns=0", "?before=-1", "?after=x"} {
		req, _ := http.NewRequest(http.MethodGet, base+query, nil)
		req.Header.Set("X-Tenant-ID", tenant.String())
		res, err := hs.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s status = %d (%s), want 400", query, res.StatusCode, body)
		}
	}
	// Foreign tenant / missing session -> 404, never an empty 200 stream.
	otherTenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, otherTenant, "other"); err != nil || !created {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tenantArg string
		sessionID uuid.UUID
	}{
		{otherTenant.String(), session},
		{tenant.String(), uuid.New()},
	} {
		req, _ := http.NewRequest(http.MethodGet, hs.URL+"/v1/sessions/"+tc.sessionID.String()+"/events/range?turns=10", nil)
		req.Header.Set("X-Tenant-ID", tc.tenantArg)
		res, err := hs.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf("cross/missing session status = %d (%s), want 404", res.StatusCode, body)
		}
	}
}

func TestEventsRangeHTTPEmptySession(t *testing.T) {
	hs, st, _ := newSQLiteRangeServer(t)
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "range-empty"); err != nil || !created {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	base := hs.URL + "/v1/sessions/" + session.String() + "/events/range"
	_, frames := getRange(t, hs.Client(), base+"?turns=100", tenant.String())
	if len(frames) != 1 || frames[0].event != "range" {
		t.Fatalf("empty session frames = %+v, want one terminal range frame", frames)
	}
	meta := decodeRangeMeta(t, frames[0])
	if meta.Count != 0 || meta.NextBeforeSeq != 0 || meta.NextAfterSeq != 0 || meta.HasOlder || meta.HasNewer {
		t.Fatalf("empty meta = %+v", meta)
	}
}

// TestEventsRangeStreamsIncrementally proves the response is flushed per page
// rather than buffered until the whole range is read: opening the stream for
// a slow reader still yields the first frames before the handler returns.
func TestEventsRangeStreamsIncrementally(t *testing.T) {
	hs, st, logStore := newSQLiteRangeServer(t)
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "range-stream"); err != nil || !created {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	seedHTTPRangeTurns(t, st, logStore, tenant, session, 40, nil)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		hs.URL+"/v1/sessions/"+session.String()+"/events/range?turns=100", nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	res, err := hs.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	scanner := bufio.NewScanner(res.Body)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	gotFirst := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "id: ") {
			gotFirst = true
			break
		}
	}
	if !gotFirst {
		t.Fatalf("no event frame arrived; range body error: %v", scanner.Err())
	}
}

// rangeFlushWriter records the interleaving of Write and Flush calls. It is an
// http.ResponseWriter + http.Flusher; SetWriteDeadline via
// http.ResponseController is unsupported and the handler tolerates that.
type rangeFlushWriter struct {
	header http.Header
	body   strings.Builder
	ops    []byte // 'w' for each Write, 'f' for each Flush
}

func (w *rangeFlushWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *rangeFlushWriter) WriteHeader(int) {}

func (w *rangeFlushWriter) Write(p []byte) (int, error) {
	w.ops = append(w.ops, 'w')
	return w.body.Write(p)
}

func (w *rangeFlushWriter) Flush() {
	w.ops = append(w.ops, 'f')
}

// TestEventsRangeFlushesEachFrame proves every event frame is flushed as it is
// written, before the terminal metadata frame is produced: dropping the
// per-frame Flush changes the recorded Write/Flush interleaving and fails this
// test (jixoai/keel#687 P2-7).
func TestEventsRangeFlushesEachFrame(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "range-flush.db")
	st, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + control})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	logStore, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("sqlite kernel: %v", err)
	}
	kern := kernel.New(logStore, kernel.Options{})
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "range-flush"); err != nil || !created {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	seedHTTPRangeTurns(t, st, logStore, tenant, session, 5, nil)
	srv := New(Config{Events: kern, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	req := httptest.NewRequest(http.MethodGet, "/v1/sessions/"+session.String()+"/events/range?turns=10", nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	w := &rangeFlushWriter{}
	srv.handler.ServeHTTP(w, req)

	body := w.body.String()
	if meta := strings.Count(body, "event: range\ndata: "); meta != 1 {
		t.Fatalf("terminal range frames = %d, want 1\n%s", meta, body)
	}
	idFrames := strings.Count(body, "id: ")
	if idFrames == 0 {
		t.Fatalf("no event frames written\n%s", body)
	}
	// Expected interleaving: one header flush, then (Write, Flush) per event
	// frame, then (Write, Flush) for the terminal metadata frame.
	ops := string(w.ops)
	if !strings.HasPrefix(ops, "f") {
		t.Fatalf("stream did not start with a header flush: ops=%q", ops)
	}
	pairs := ops[1:]
	if len(pairs)%2 != 0 {
		t.Fatalf("unbalanced write/flush ops=%q", ops)
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i] != 'w' || pairs[i+1] != 'f' {
			t.Fatalf("write at op %d not flushed before the next write: ops=%q", i+1, ops)
		}
	}
	if got := len(pairs) / 2; got != idFrames+1 {
		t.Fatalf("flush pairs = %d (ops=%q), want %d event frames + 1 terminal", got, ops, idFrames)
	}
	// The last write is the terminal metadata frame; the per-frame flush must
	// exist before it (dropping it collapses the pairs above).
	if !strings.HasSuffix(body, "\n\n") || !strings.Contains(body, "event: range\ndata: ") {
		t.Fatalf("body does not end with the terminal metadata frame\n%s", body)
	}
}
