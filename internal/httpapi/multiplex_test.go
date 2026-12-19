package httpapi

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// TestMultiplexStreamFanoutAndCursorReplay pins jixoai/keel#523: one
// connection replays a per-session cursor map for 50 sessions, delivers each
// committed event as a flow frame with the session identity, and keeps
// delivering live events after the backlog.
func TestMultiplexStreamFanoutAndCursorReplay(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "multiplex.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "multiplex"); err != nil {
		t.Fatal(err)
	}
	const sessionCount = 50
	sessions := make([]uuid.UUID, 0, sessionCount)
	cursor := make(map[string]int64, sessionCount)
	for i := 0; i < sessionCount; i++ {
		sessionID := uuid.New()
		if err := st.CreateSession(ctx, tenant, sessionID); err != nil {
			t.Fatal(err)
		}
		if _, err := st.AppendEvent(ctx, tenant, sessionID, "test.flow", map[string]int{"n": i}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		sessions = append(sessions, sessionID)
		// Replay from the beginning: 0 is a valid per-session cursor.
		cursor[sessionID.String()] = 0
	}
	rawCursor, err := json.Marshal(cursor)
	if err != nil {
		t.Fatal(err)
	}
	query := make([]string, 0, len(sessions))
	for _, sessionID := range sessions {
		query = append(query, sessionID.String())
	}
	url := "/v1/events/stream?sessions=" + strings.Join(query, ",") +
		"&after=" + base64.RawURLEncoding.EncodeToString(rawCursor)

	hs := newSQLiteServerForTest(t, st)
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, hs.URL+url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", tenant.String())
	res, err := hs.Client().Do(req)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("status = %d: %s", res.StatusCode, body)
	}

	reader := bufio.NewReader(res.Body)
	seen := make(map[string]bool, sessionCount)
	deadline := time.Now().Add(10 * time.Second)
	for len(seen) < sessionCount {
		if time.Now().After(deadline) {
			t.Fatalf("received %d/%d sessions", len(seen), sessionCount)
		}
		frame, ok := readMultiplexFrame(t, reader)
		if !ok {
			t.Fatal("stream ended before every session was delivered")
		}
		if frame.event != "flow" {
			continue
		}
		if frame.id == "" {
			t.Fatal("flow frame has no id line")
		}
		var idDoc struct {
			SessionID string `json:"sessionId"`
			Seq       int64  `json:"seq"`
		}
		decodedID, err := base64.RawURLEncoding.DecodeString(frame.id)
		if err != nil {
			t.Fatalf("decode id: %v", err)
		}
		if err := json.Unmarshal(decodedID, &idDoc); err != nil {
			t.Fatalf("decode id json: %v", err)
		}
		var data struct {
			SessionID string          `json:"sessionId"`
			Seq       int64           `json:"seq"`
			Kind      string          `json:"kind"`
			TS        int64           `json:"ts"`
			Payload   json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal([]byte(frame.data), &data); err != nil {
			t.Fatalf("decode data: %v", err)
		}
		if data.SessionID == "" || data.SessionID != idDoc.SessionID || data.Seq != idDoc.Seq {
			t.Fatalf("id/data disagree: %+v / %+v", idDoc, data)
		}
		if data.Kind != "test.flow" || data.Seq != 1 || data.TS <= 0 {
			t.Fatalf("flow data = %+v", data)
		}
		if seen[data.SessionID] {
			t.Fatalf("duplicate flow for %s", data.SessionID)
		}
		seen[data.SessionID] = true
	}
	if len(seen) != sessionCount {
		t.Fatalf("sessions = %d, want %d", len(seen), sessionCount)
	}

	// Live delivery after the backlog: one more event on the first session.
	if _, err := st.AppendEvent(ctx, tenant, sessions[0], "test.flow.live", map[string]int{"n": 1}); err != nil {
		t.Fatal(err)
	}
	for {
		frame, ok := readMultiplexFrame(t, reader)
		if !ok {
			t.Fatal("stream ended before the live event")
		}
		if frame.event != "flow" {
			continue
		}
		var data struct {
			SessionID string `json:"sessionId"`
			Seq       int64  `json:"seq"`
			Kind      string `json:"kind"`
		}
		if err := json.Unmarshal([]byte(frame.data), &data); err != nil {
			t.Fatal(err)
		}
		if data.SessionID == sessions[0].String() && data.Seq == 2 && data.Kind == "test.flow.live" {
			break
		}
	}
}

// TestMultiplexStreamBoundary pins the pre-header failures: a foreign or
// missing session is a 404 (same boundary as the per-session stream), a
// malformed session/cursor is a 400, and neither opens an SSE body.
func TestMultiplexStreamBoundary(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "multiplex-boundary.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	tenant, foreignTenant := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "multiplex-boundary"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTenant(ctx, foreignTenant, "multiplex-foreign"); err != nil {
		t.Fatal(err)
	}
	sessionID := uuid.New()
	if err := st.CreateSession(ctx, tenant, sessionID); err != nil {
		t.Fatal(err)
	}
	hs := newSQLiteServerForTest(t, st)

	cases := []struct {
		name   string
		tenant uuid.UUID
		query  string
		status int
	}{
		{"foreign session", foreignTenant, sessionID.String(), http.StatusNotFound},
		{"missing session", tenant, uuid.NewString(), http.StatusNotFound},
		{"malformed session", tenant, "not-a-uuid", http.StatusBadRequest},
		{"no sessions", tenant, "", http.StatusBadRequest},
		{"malformed cursor", tenant, sessionID.String() + "&after=!!!", http.StatusBadRequest},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, hs.URL+"/v1/events/stream?sessions="+test.query, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-Tenant-ID", test.tenant.String())
			res, err := hs.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != test.status {
				body, _ := io.ReadAll(res.Body)
				t.Fatalf("status = %d, want %d: %s", res.StatusCode, test.status, body)
			}
			if got := res.Header.Get("Content-Type"); strings.Contains(got, "text/event-stream") {
				t.Fatalf("a failed request opened an SSE body: %q", got)
			}
		})
	}
}

// TestMultiplexPumpAnnouncesLag pins the slow-consumer contract without a real
// socket: a full connection queue produces one lag frame naming exactly the
// dropped range, never a silent gap.
func TestMultiplexPumpAnnouncesLag(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	// An unbuffered queue is saturated by construction: every flow send takes
	// the default branch, so the pump must announce one lag frame.
	emit := make(chan muxFrame)
	events := []store.Event{
		{Seq: 1, Kind: "test.flow", Payload: json.RawMessage(`{"n":1}`)},
		{Seq: 2, Kind: "test.flow", Payload: json.RawMessage(`{"n":2}`)},
		{Seq: 3, Kind: "test.flow", Payload: json.RawMessage(`{"n":3}`)},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	pump := muxPump{
		tenantID: tenant, sessionID: session, wake: make(chan struct{}), fallback: time.Hour,
		emit: emit, now: time.Now,
		load: func(context.Context, uuid.UUID, uuid.UUID, int64, int) ([]store.Event, error) {
			return events, nil
		},
	}
	go func() {
		pumpSessionEvents(ctx, pump)
		close(done)
	}()
	// Let the pump run its first page with no receiver: every flow send takes
	// the default branch, and the lag send parks until this test receives.
	time.Sleep(20 * time.Millisecond)
	var lag muxFrame
	select {
	case lag = <-emit:
	case <-time.After(2 * time.Second):
		t.Fatal("no lag frame")
	}
	if lag.event != "lag" || lag.id != "" {
		t.Fatalf("lag frame = %+v", lag)
	}
	var payload struct {
		SessionID string `json:"sessionId"`
		FromSeq   int64  `json:"fromSeq"`
		ToSeq     int64  `json:"toSeq"`
	}
	if err := json.Unmarshal([]byte(lag.data), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.SessionID != session.String() || payload.FromSeq != 1 || payload.ToSeq != 3 {
		t.Fatalf("lag payload = %+v", payload)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("pump did not stop on cancel")
	}
}

// TestMultiplexPumpKeepsPerSessionOrder pins the no-duplicate/no-gap case: a
// queue that is not saturated delivers every event exactly once in seq order.
func TestMultiplexPumpKeepsPerSessionOrder(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	emit := make(chan muxFrame, 16)
	var events []store.Event
	for seq := int64(1); seq <= 5; seq++ {
		events = append(events, store.Event{Seq: seq, Kind: "test.flow", Payload: json.RawMessage(`{}`)})
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go pumpSessionEvents(ctx, muxPump{
		tenantID: tenant, sessionID: session, wake: make(chan struct{}), fallback: time.Hour,
		emit: emit, now: time.Now,
		load: func(context.Context, uuid.UUID, uuid.UUID, int64, int) ([]store.Event, error) {
			return events, nil
		},
	})
	for want := int64(1); want <= 5; want++ {
		select {
		case frame := <-emit:
			if frame.event != "flow" {
				t.Fatalf("frame event = %q, want flow", frame.event)
			}
			var data struct {
				Seq int64 `json:"seq"`
			}
			if err := json.Unmarshal([]byte(frame.data), &data); err != nil {
				t.Fatal(err)
			}
			if data.Seq != want {
				t.Fatalf("seq = %d, want %d", data.Seq, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no frame for seq %d", want)
		}
	}
}

// TestMultiplexPartialDataAddsSessionID pins the `?partials=1` routing key: a
// transient frame keeps its own fields and gains the session identity, never an
// SSE id.
func TestMultiplexPartialDataAddsSessionID(t *testing.T) {
	sessionID := uuid.New()
	out, err := muxPartialData(sessionID, []byte(`{"type":"tool.progress","toolCallId":"call_1","progress":3}`))
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Type       string  `json:"type"`
		ToolCallID string  `json:"toolCallId"`
		Progress   float64 `json:"progress"`
		SessionID  string  `json:"sessionId"`
	}
	if err := json.Unmarshal([]byte(out), &body); err != nil {
		t.Fatal(err)
	}
	if body.SessionID != sessionID.String() || body.Type != "tool.progress" ||
		body.ToolCallID != "call_1" || body.Progress != 3 {
		t.Fatalf("partial data = %+v", body)
	}
}

type multiplexSSEFrame struct {
	id    string
	event string
	data  string
}

// readMultiplexFrame reads one SSE frame. Comments (heartbeats) yield ok=false
// with empty event; callers loop until a real frame.
func readMultiplexFrame(t *testing.T, reader *bufio.Reader) (multiplexSSEFrame, bool) {
	t.Helper()
	var frame multiplexSSEFrame
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return frame, false
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case line == "":
			if frame.event == "" {
				continue
			}
			return frame, true
		case strings.HasPrefix(line, ":"):
			continue
		case strings.HasPrefix(line, "id: "):
			frame.id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			frame.event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			frame.data = strings.TrimPrefix(line, "data: ")
		}
	}
}
