package harnessapi

// Decision event stream over HTTP (change keel-decision-events): snapshot,
// every lifecycle frame, cursor reconnect, overflow resync and the read/write
// permission split. The tests use the real DecisionBroker behind the real
// handler; no fake SSE writer is involved.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/harnessext"
)

type decisionSSEFrame struct {
	id    string
	event string
	data  string
}

// readDecisionSSEFrame reads one complete frame. It fails the test instead of
// blocking forever when the server emits nothing.
func readDecisionSSEFrame(t *testing.T, br *bufio.Reader) decisionSSEFrame {
	t.Helper()
	type result struct {
		frame decisionSSEFrame
		err   error
	}
	done := make(chan result, 1)
	go func() {
		frame, err := parseDecisionSSEFrame(br)
		done <- result{frame: frame, err: err}
	}()
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("read decision SSE frame: %v", got.err)
		}
		return got.frame
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for a decision SSE frame")
		return decisionSSEFrame{}
	}
}

func parseDecisionSSEFrame(br *bufio.Reader) (decisionSSEFrame, error) {
	frame := decisionSSEFrame{}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return frame, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if frame.event == "" && frame.data == "" && frame.id == "" {
				continue // retry/comment-only frame
			}
			return frame, nil
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch field {
		case "id":
			frame.id = value
		case "event":
			frame.event = value
		case "data":
			frame.data = value
		}
	}
}

type openDecisionStream struct {
	cancel context.CancelFunc
	body   io.ReadCloser
	reader *bufio.Reader
}

func (s *openDecisionStream) close() {
	if s.body != nil {
		s.body.Close()
	}
	if s.cancel != nil {
		s.cancel()
	}
}

func startDecisionStream(t *testing.T, server *httptest.Server, tenant, session uuid.UUID, lastEventID string) *openDecisionStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/stream", nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", tenant.String())
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()
		t.Fatalf("decision stream status = %d: %s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		resp.Body.Close()
		cancel()
		t.Fatalf("Content-Type = %q", got)
	}
	return &openDecisionStream{cancel: cancel, body: resp.Body, reader: bufio.NewReader(resp.Body)}
}

func newDecisionStreamAPI(t *testing.T, tenant, session uuid.UUID, a *fakeAccess) (*httptest.Server, *harnessext.DecisionBroker) {
	t.Helper()
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewMemoryDecisionStore(), Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	server := httptest.NewServer(New(Config{
		Decisions: broker,
		Access:    a,
		// The real session cancel endpoint calls Decisions.CancelSession only
		// when the run seam reports a real cancellation; this stub is that seam,
		// so the test exercises the product path end to end.
		Cancel: func(context.Context, uuid.UUID, uuid.UUID) (harnessext.CancelResult, error) {
			return harnessext.CancelResult{Status: "cancelled", Cancelled: true}, nil
		},
		Logger: testLogger(),
	}))
	t.Cleanup(server.Close)
	return server, broker
}

func decodeFrameData[T any](t *testing.T, frame decisionSSEFrame) T {
	t.Helper()
	var out T
	if err := json.Unmarshal([]byte(frame.data), &out); err != nil {
		t.Fatalf("decode %s data (%s): %v", frame.event, frame.data, err)
	}
	return out
}

func TestDecisionStreamHTTPSensitiveMarker(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	server, broker := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	stream := startDecisionStream(t, server, tenant, session, "")
	defer stream.close()
	if snapshot := readDecisionSSEFrame(t, stream.reader); snapshot.event != "decisions.snapshot" {
		t.Fatalf("first frame = %+v", snapshot)
	}

	if _, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "sensitive-sse",
		Kind: "approval.prompt", Prompt: "Paste the API key", AllowFreeText: true, Sensitive: true,
	}); err != nil {
		t.Fatal(err)
	}
	opened := readDecisionSSEFrame(t, stream.reader)
	if opened.event != "decision.opened" {
		t.Fatalf("opened frame = %+v", opened)
	}
	type frameBody struct {
		Sensitive bool                `json:"sensitive"`
		Decision  harnessext.Decision `json:"decision"`
	}
	body := decodeFrameData[frameBody](t, opened)
	if !body.Sensitive || !body.Decision.Sensitive {
		t.Fatalf("SSE frame lost the marker: %+v", body)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(opened.data), &raw); err != nil {
		t.Fatal(err)
	}
	if string(raw["sensitive"]) != "true" {
		t.Fatalf("top-level sensitive = %s", raw["sensitive"])
	}

	// A reconnect snapshot carries the same durable fact.
	later := startDecisionStream(t, server, tenant, session, "")
	defer later.close()
	frame := readDecisionSSEFrame(t, later.reader)
	type snapshotBody struct {
		Decisions []harnessext.Decision `json:"decisions"`
	}
	snapshot := decodeFrameData[snapshotBody](t, frame)
	if len(snapshot.Decisions) != 1 || !snapshot.Decisions[0].Sensitive {
		t.Fatalf("snapshot lost the marker: %+v", snapshot.Decisions)
	}
}

func TestDecisionStreamHTTPSnapshotAndAllFrames(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	server, broker := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	stream := startDecisionStream(t, server, tenant, session, "")
	defer stream.close()

	snapshot := readDecisionSSEFrame(t, stream.reader)
	if snapshot.event != "decisions.snapshot" {
		t.Fatalf("first frame = %+v", snapshot)
	}
	if snapshot.id != "" {
		t.Fatalf("a snapshot must not carry an id cursor: %+v", snapshot)
	}
	snapshotBody := decodeFrameData[struct {
		Decisions []harnessext.Decision `json:"decisions"`
		Epoch     string                `json:"epoch"`
	}](t, snapshot)
	if len(snapshotBody.Decisions) != 0 || snapshotBody.Epoch == "" {
		t.Fatalf("empty snapshot = %+v", snapshotBody)
	}
	var snapshotRaw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(snapshot.data), &snapshotRaw); err != nil {
		t.Fatal(err)
	}
	if _, hasSeq := snapshotRaw["seq"]; hasSeq {
		t.Fatal("a snapshot must not expose a seq cursor")
	}
	epoch := snapshotBody.Epoch

	// opened
	decision, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "http-1", Prompt: "Ship it?",
		Options: []harnessext.DecisionOption{{ID: "yes"}, {ID: "no"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	opened := readDecisionSSEFrame(t, stream.reader)
	if opened.event != "decision.opened" || opened.id != fmt.Sprintf("%s:1", epoch) {
		t.Fatalf("opened frame = %+v", opened)
	}
	openedBody := decodeFrameData[struct {
		DecisionID string                      `json:"decisionId"`
		Status     string                      `json:"status"`
		Paused     bool                        `json:"paused"`
		Deadline   time.Time                   `json:"deadline"`
		Kind       string                      `json:"kind"`
		Prompt     string                      `json:"prompt"`
		Options    []harnessext.DecisionOption `json:"options"`
		Decision   harnessext.Decision         `json:"decision"`
	}](t, opened)
	if openedBody.DecisionID != decision.DecisionID || openedBody.Status != "open" || openedBody.Paused {
		t.Fatalf("opened body = %+v", openedBody)
	}
	if openedBody.Deadline.IsZero() || openedBody.Decision.Prompt != "Ship it?" || len(openedBody.Decision.Options) != 2 {
		t.Fatalf("opened body lost render fields: %+v", openedBody)
	}
	// Render fields are top-level too, and the stream never carries the journal.
	if openedBody.Prompt != "Ship it?" || len(openedBody.Options) != 2 || openedBody.Kind != "approval" {
		t.Fatalf("opened body top-level fields = %+v", openedBody)
	}
	var openedRaw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(opened.data), &openedRaw); err != nil {
		t.Fatal(err)
	}
	var openedDecisionRaw map[string]json.RawMessage
	if err := json.Unmarshal(openedRaw["decision"], &openedDecisionRaw); err != nil {
		t.Fatal(err)
	}
	if _, hasEvents := openedDecisionRaw["events"]; hasEvents {
		t.Fatal("stream decision must not carry the journal")
	}

	// A snapshot taken after the decision exists carries render fields only.
	snapshotLater := startDecisionStream(t, server, tenant, session, "")
	defer snapshotLater.close()
	laterFrame := readDecisionSSEFrame(t, snapshotLater.reader)
	if laterFrame.event != "decisions.snapshot" {
		t.Fatalf("later snapshot = %+v", laterFrame)
	}
	var laterRaw struct {
		Decisions []map[string]json.RawMessage `json:"decisions"`
	}
	if err := json.Unmarshal([]byte(laterFrame.data), &laterRaw); err != nil {
		t.Fatal(err)
	}
	if len(laterRaw.Decisions) != 1 {
		t.Fatalf("later snapshot decisions = %+v", laterRaw.Decisions)
	}
	if _, hasEvents := laterRaw.Decisions[0]["events"]; hasEvents {
		t.Fatal("snapshot decision must not carry the journal")
	}

	deadlineURL := server.URL + "/v1/sessions/" + session.String() + "/decisions/" + decision.DecisionID + "/deadline"
	// pause
	var paused struct {
		Decision  json.RawMessage `json:"decision"`
		Duplicate bool            `json:"duplicate"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant, map[string]any{"mode": "pause"}, &paused); code != 200 {
		t.Fatalf("pause: %d %+v", code, paused)
	}
	var pausedDecision harnessext.Decision
	if err := json.Unmarshal(paused.Decision, &pausedDecision); err != nil {
		t.Fatal(err)
	}
	var pausedRaw map[string]json.RawMessage
	if err := json.Unmarshal(paused.Decision, &pausedRaw); err != nil {
		t.Fatal(err)
	}
	if _, hasEvents := pausedRaw["events"]; hasEvents {
		t.Fatal("deadline response must not carry the journal")
	}
	if !pausedDecision.Paused || pausedDecision.PausedAt == nil || paused.Duplicate {
		t.Fatalf("pause body = %+v", pausedDecision)
	}
	pausedFrame := readDecisionSSEFrame(t, stream.reader)
	if pausedFrame.event != "decision.paused" || pausedFrame.id != fmt.Sprintf("%s:2", epoch) {
		t.Fatalf("paused frame = %+v", pausedFrame)
	}
	pausedData := decodeFrameData[struct {
		Paused   bool       `json:"paused"`
		PausedAt *time.Time `json:"pausedAt"`
	}](t, pausedFrame)
	if !pausedData.Paused || pausedData.PausedAt == nil {
		t.Fatalf("paused frame data = %+v", pausedData)
	}
	// pause retry is idempotent and emits nothing
	if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant, map[string]any{"mode": "pause"}, &paused); code != 200 || !paused.Duplicate {
		t.Fatalf("pause retry: %d %+v", code, paused)
	}

	// extend while paused
	var extended struct {
		Decision  harnessext.Decision `json:"decision"`
		Duplicate bool                `json:"duplicate"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant,
		map[string]any{"mode": "extend", "seconds": 30, "requestId": "ext-1"}, &extended); code != 200 || extended.Duplicate {
		t.Fatalf("extend: %d %+v", code, extended)
	}
	extendedFrame := readDecisionSSEFrame(t, stream.reader)
	if extendedFrame.event != "decision.extended" {
		t.Fatalf("extended frame = %+v", extendedFrame)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant,
		map[string]any{"mode": "extend", "seconds": 30, "requestId": "ext-1"}, &extended); code != 200 || !extended.Duplicate {
		t.Fatalf("extend retry: %d %+v", code, extended)
	}

	// resume
	var resumed struct {
		Decision  harnessext.Decision `json:"decision"`
		Duplicate bool                `json:"duplicate"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant, map[string]any{"mode": "resume"}, &resumed); code != 200 || resumed.Decision.Paused {
		t.Fatalf("resume: %d %+v", code, resumed)
	}
	if frame := readDecisionSSEFrame(t, stream.reader); frame.event != "decision.resumed" {
		t.Fatalf("resumed frame = %+v", frame)
	}

	// answered (the real answer endpoint)
	var answered struct {
		Decision harnessext.Decision `json:"decision"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/"+decision.DecisionID,
		tenant, map[string]string{"optionId": "yes"}, &answered); code != 200 {
		t.Fatalf("answer: %d", code)
	}
	answeredFrame := readDecisionSSEFrame(t, stream.reader)
	if answeredFrame.event != "decision.answered" {
		t.Fatalf("answered frame = %+v", answeredFrame)
	}
	answeredData := decodeFrameData[struct {
		Status string                     `json:"status"`
		Answer *harnessext.DecisionAnswer `json:"answer"`
	}](t, answeredFrame)
	if answeredData.Status != "answered" || answeredData.Answer == nil || answeredData.Answer.OptionID != "yes" {
		t.Fatalf("answered frame data = %+v", answeredData)
	}

	// cancelled: the session cancel endpoint calls CancelSession, which is the
	// real server path.
	cancelledDecision, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "http-cancel", Prompt: "Cancel me?",
	})
	if err != nil {
		t.Fatal(err)
	}
	if frame := readDecisionSSEFrame(t, stream.reader); frame.event != "decision.opened" {
		t.Fatalf("opened frame = %+v", frame)
	}
	// cancelled: the session cancel endpoint calls Decisions.CancelSession, which
	// is the real server path (another client/backend trigger).
	var cancelBody struct {
		DecisionsCancelled int `json:"decisionsCancelled"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/cancel", tenant, nil, &cancelBody); code != http.StatusOK {
		t.Fatalf("cancel session: %d", code)
	}
	if cancelBody.DecisionsCancelled != 1 {
		t.Fatalf("decisionsCancelled = %d", cancelBody.DecisionsCancelled)
	}
	cancelledFrame := readDecisionSSEFrame(t, stream.reader)
	if cancelledFrame.event != "decision.cancelled" {
		t.Fatalf("cancelled frame = %+v", cancelledFrame)
	}
	cancelledData := decodeFrameData[struct {
		DecisionID string `json:"decisionId"`
		Status     string `json:"status"`
	}](t, cancelledFrame)
	if cancelledData.DecisionID != cancelledDecision.DecisionID || cancelledData.Status != "cancelled" {
		t.Fatalf("cancelled frame data = %+v", cancelledData)
	}

	// timed_out: the broker's own timer.
	short, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "http-timeout", Prompt: "Quick?",
		Timeout: 25 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if frame := readDecisionSSEFrame(t, stream.reader); frame.event != "decision.opened" {
		t.Fatalf("opened frame = %+v", frame)
	}
	timeoutFrame := readDecisionSSEFrame(t, stream.reader)
	if timeoutFrame.event != "decision.timed_out" {
		t.Fatalf("timeout frame = %+v", timeoutFrame)
	}
	if data := decodeFrameData[struct {
		DecisionID string `json:"decisionId"`
		Status     string `json:"status"`
	}](t, timeoutFrame); data.DecisionID != short.DecisionID || data.Status != "timed_out" {
		t.Fatalf("timeout frame data = %+v", data)
	}
}

func TestDecisionStreamHTTPReconnectByCursor(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	server, broker := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	first := startDecisionStream(t, server, tenant, session, "")
	if frame := readDecisionSSEFrame(t, first.reader); frame.event != "decisions.snapshot" {
		t.Fatalf("snapshot = %+v", frame)
	}
	// A second reader keeps the session stream (and its replay ring) alive while
	// the first one disconnects; the ring is reclaimed with the last subscriber.
	keeper := startDecisionStream(t, server, tenant, session, "")
	defer keeper.close()
	if frame := readDecisionSSEFrame(t, keeper.reader); frame.event != "decisions.snapshot" {
		t.Fatalf("keeper snapshot = %+v", frame)
	}
	decisionA, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "a", Prompt: "A?",
		Options: []harnessext.DecisionOption{{ID: "yes"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if frame := readDecisionSSEFrame(t, first.reader); frame.event != "decision.opened" {
		t.Fatalf("opened = %+v", frame)
	}
	if code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/"+decisionA.DecisionID,
		tenant, map[string]string{"optionId": "yes"}, nil); code != 200 {
		t.Fatalf("answer: %d", code)
	}
	answered := readDecisionSSEFrame(t, first.reader)
	if answered.event != "decision.answered" || answered.id == "" {
		t.Fatalf("answered = %+v", answered)
	}
	first.close()

	// One transition happens while disconnected.
	decisionB, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "b", Prompt: "B?",
		Options: []harnessext.DecisionOption{{ID: "yes"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	resumed := startDecisionStream(t, server, tenant, session, answered.id)
	defer resumed.close()
	replayed := readDecisionSSEFrame(t, resumed.reader)
	if replayed.event != "decision.opened" {
		t.Fatalf("reconnect first frame = %+v (a snapshot would mean a lost cursor)", replayed)
	}
	if replayed.id == answered.id || replayed.id == "" {
		t.Fatalf("replay id = %q, previous = %q", replayed.id, answered.id)
	}
	if data := decodeFrameData[struct {
		DecisionID string `json:"decisionId"`
	}](t, replayed); data.DecisionID != decisionB.DecisionID {
		t.Fatalf("replayed decision = %+v", data)
	}
	if strings.HasPrefix(replayed.data, `{"decisions"`) {
		t.Fatal("reconnect replayed a snapshot instead of the missed event")
	}

	// A foreign epoch cannot be replayed: replacement state.
	foreign := startDecisionStream(t, server, tenant, session, "other-epoch:7")
	defer foreign.close()
	if frame := readDecisionSSEFrame(t, foreign.reader); frame.event != "decisions.snapshot" {
		t.Fatalf("foreign epoch first frame = %+v", frame)
	}
}

func TestDecisionStreamHTTPPermissionSplit(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	readDenied := &fakeAccess{decisions: map[string]access.Decision{
		access.KeySessionRead: {Allow: false, Key: access.KeySessionRead, Reason: access.ReasonMissingRelation},
	}}
	server, _ := newDecisionStreamAPI(t, tenant, session, readDenied)

	req, err := http.NewRequest(http.MethodGet,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", tenant.String())
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read-denied stream status = %d", resp.StatusCode)
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatal("a denied stream wrote SSE headers")
	}

	writeDenied := &fakeAccess{decisions: map[string]access.Decision{
		access.KeySessionWrite: {Allow: false, Key: access.KeySessionWrite, Reason: access.ReasonMissingRelation},
	}}
	writeServer, writeBroker := newDecisionStreamAPI(t, tenant, session, writeDenied)
	decision, _, err := writeBroker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "deny", Prompt: "?",
	})
	if err != nil {
		t.Fatal(err)
	}
	if code := doJSON(t, writeServer.Client(), http.MethodPost,
		writeServer.URL+"/v1/sessions/"+session.String()+"/decisions/"+decision.DecisionID+"/deadline",
		tenant, map[string]any{"mode": "pause"}, nil); code != http.StatusForbidden {
		t.Fatalf("write-denied deadline status = %d", code)
	}
	// The denied write changed nothing.
	if got, found := writeBroker.Get(context.Background(), tenant, session, uuid.MustParse(decision.DecisionID)); !found || got.Paused {
		t.Fatalf("denied pause changed the decision: %+v", got)
	}
}

func TestDecisionDeadlineHTTPValidationAndTerminal(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	server, _ := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	stream := startDecisionStream(t, server, tenant, session, "")
	defer stream.close()
	if frame := readDecisionSSEFrame(t, stream.reader); frame.event != "decisions.snapshot" {
		t.Fatalf("snapshot = %+v", frame)
	}

	var opened struct {
		Decision harnessext.Decision `json:"decision"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/decisions", tenant,
		map[string]any{"requestId": "validate", "prompt": "?", "options": []map[string]string{{"id": "yes"}}}, &opened); code != 201 {
		t.Fatalf("open: %d", code)
	}
	if frame := readDecisionSSEFrame(t, stream.reader); frame.event != "decision.opened" {
		t.Fatalf("opened frame = %+v", frame)
	}
	deadlineURL := server.URL + "/v1/sessions/" + session.String() + "/decisions/" + opened.Decision.DecisionID + "/deadline"

	cases := []struct {
		name string
		body any
		want int
	}{
		{"zero seconds", map[string]any{"mode": "extend", "seconds": 0}, http.StatusBadRequest},
		{"unknown mode", map[string]any{"mode": "rewind"}, http.StatusBadRequest},
		{"over-long requestId", map[string]any{"mode": "pause", "requestId": strings.Repeat("x", 129)}, http.StatusBadRequest},
	}
	for _, tc := range cases {
		if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant, tc.body, nil); code != tc.want {
			t.Fatalf("%s: %d, want %d", tc.name, code, tc.want)
		}
	}
	if code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/not-a-uuid/deadline",
		tenant, map[string]any{"mode": "pause"}, nil); code != http.StatusBadRequest {
		t.Fatalf("bad decision id: %d", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/"+uuid.NewString()+"/deadline",
		tenant, map[string]any{"mode": "pause"}, nil); code != http.StatusNotFound {
		t.Fatalf("unknown decision: %d", code)
	}

	if code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/"+opened.Decision.DecisionID,
		tenant, map[string]string{"optionId": "yes"}, nil); code != 200 {
		t.Fatalf("answer: %d", code)
	}
	if frame := readDecisionSSEFrame(t, stream.reader); frame.event != "decision.answered" {
		t.Fatalf("answered frame = %+v", frame)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant, map[string]any{"mode": "pause"}, nil); code != http.StatusConflict {
		t.Fatalf("pause after answer: %d", code)
	}
}

// TestDecisionDeadlineHTTPAdjustmentCapAnswers409 drives the cap through the
// real HTTP route: 32 pause/resume pairs fill the 64-entry adjustment journal,
// and the next pause or extend must answer 409 instead of silently truncating
// or extending (decisions.go maps ErrDecisionAdjustmentLimit).
func TestDecisionDeadlineHTTPAdjustmentCapAnswers409(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	server, broker := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	decision, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "cap", Prompt: "Approve?",
		Options: []harnessext.DecisionOption{{ID: "yes"}}, Timeout: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	deadlineURL := server.URL + "/v1/sessions/" + session.String() + "/decisions/" + decision.DecisionID + "/deadline"
	for i := 0; i < 32; i++ {
		if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant, map[string]any{"mode": "pause"}, nil); code != http.StatusOK {
			t.Fatalf("pause %d = %d", i, code)
		}
		if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant, map[string]any{"mode": "resume"}, nil); code != http.StatusOK {
			t.Fatalf("resume %d = %d", i, code)
		}
	}
	for _, body := range []map[string]any{
		{"mode": "pause"},
		{"mode": "extend", "seconds": 1, "requestId": "over-cap"},
	} {
		var failure struct {
			Error string `json:"error"`
		}
		if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant, body, &failure); code != http.StatusConflict {
			t.Fatalf("%v at the cap = %d, want 409", body, code)
		}
		if !strings.Contains(failure.Error, "adjustment limit") {
			t.Fatalf("%v cap body = %+v", body, failure)
		}
	}
	// The refused calls changed nothing: the row is still open and its journal
	// is still exactly at the cap.
	got, found := broker.Get(context.Background(), tenant, session, uuid.MustParse(decision.DecisionID))
	if !found || got.Status != harnessext.DecisionOpen || got.Paused {
		t.Fatalf("the refused cap request changed the decision: %+v", got)
	}
	if adjustments := countAdjustmentEvents(got.Events); adjustments != 64 {
		t.Fatalf("journal adjustment entries = %d, want 64", adjustments)
	}
}

func countAdjustmentEvents(events []harnessext.DecisionEvent) int {
	count := 0
	for _, event := range events {
		switch event.Type {
		case harnessext.DecisionEventPaused, harnessext.DecisionEventResumed, harnessext.DecisionEventExtended:
			count++
		}
	}
	return count
}

func TestDecisionStreamHTTPMalformedCursorSnapshots(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	server, _ := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	for _, cursor := range []string{"garbage", "epoch", ":5", "epoch:"} {
		stream := startDecisionStream(t, server, tenant, session, cursor)
		frame := readDecisionSSEFrame(t, stream.reader)
		if frame.event != "decisions.snapshot" {
			t.Fatalf("cursor %q first frame = %+v", cursor, frame)
		}
		stream.close()
	}
}

func TestDecisionStreamHTTPPausedAnswerClears(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	server, broker := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	stream := startDecisionStream(t, server, tenant, session, "")
	defer stream.close()
	if frame := readDecisionSSEFrame(t, stream.reader); frame.event != "decisions.snapshot" {
		t.Fatalf("snapshot = %+v", frame)
	}
	decision, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "paused-answer", Prompt: "?",
		Options: []harnessext.DecisionOption{{ID: "yes"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if frame := readDecisionSSEFrame(t, stream.reader); frame.event != "decision.opened" {
		t.Fatalf("opened = %+v", frame)
	}
	deadlineURL := server.URL + "/v1/sessions/" + session.String() + "/decisions/" + decision.DecisionID + "/deadline"
	if code := doJSON(t, server.Client(), http.MethodPost, deadlineURL, tenant, map[string]any{"mode": "pause"}, nil); code != 200 {
		t.Fatalf("pause: %d", code)
	}
	if frame := readDecisionSSEFrame(t, stream.reader); frame.event != "decision.paused" {
		t.Fatalf("paused = %+v", frame)
	}
	var answered struct {
		Decision harnessext.Decision `json:"decision"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/"+decision.DecisionID,
		tenant, map[string]string{"optionId": "yes"}, &answered); code != 200 {
		t.Fatalf("answer: %d", code)
	}
	if answered.Decision.Status != harnessext.DecisionAnswered || answered.Decision.Paused || answered.Decision.PausedAt != nil {
		t.Fatalf("paused answer response = %+v", answered.Decision)
	}
	answerFrame := readDecisionSSEFrame(t, stream.reader)
	if answerFrame.event != "decision.answered" {
		t.Fatalf("answered frame = %+v", answerFrame)
	}
	var answerRaw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(answerFrame.data), &answerRaw); err != nil {
		t.Fatal(err)
	}
	if string(answerRaw["paused"]) != "false" {
		t.Fatalf("answered frame paused = %s", answerRaw["paused"])
	}
	if _, hasPausedAt := answerRaw["pausedAt"]; hasPausedAt {
		t.Fatal("answered frame still carries pausedAt")
	}
}

// expiredDecisionSession creates n decisions at t0 and advances the clock past
// their deadline, so a fresh snapshot's List expires all of them and publishes
// more events than one subscriber queue can hold.
func expiredDecisionSession(t *testing.T, broker *harnessext.DecisionBroker, tenant, session uuid.UUID, now *time.Time, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		if _, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
			TenantID: tenant, SessionID: session, RequestID: fmt.Sprintf("expired-%d", i),
			Prompt: "?", Timeout: time.Minute,
		}); err != nil {
			t.Fatal(err)
		}
	}
	*now = (*now).Add(2 * time.Minute)
}

func newClockDecisionStreamAPI(t *testing.T, now *time.Time, a *fakeAccess) (*httptest.Server, *harnessext.DecisionBroker) {
	t.Helper()
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewMemoryDecisionStore(), Logger: testLogger(),
		Now: func() time.Time { return *now },
	})
	t.Cleanup(broker.Close)
	server := httptest.NewServer(New(Config{Decisions: broker, Access: a, Logger: testLogger()}))
	t.Cleanup(server.Close)
	return server, broker
}

func TestDecisionStreamHTTPResyncAfterOverflow(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	now := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	server, broker := newClockDecisionStreamAPI(t, &now, &fakeAccess{})
	// 300 > the 256-event subscriber buffer: the snapshot List expires all of
	// them, overflows the channel, and the handler resynchronizes.
	expiredDecisionSession(t, broker, tenant, session, &now, 300)

	stream := startDecisionStream(t, server, tenant, session, "")
	defer stream.close()
	first := readDecisionSSEFrame(t, stream.reader)
	if first.event != "decisions.snapshot" {
		t.Fatalf("first frame = %+v", first)
	}
	second := readDecisionSSEFrame(t, stream.reader)
	if second.event != "decisions.snapshot" {
		t.Fatalf("overflow resync frame = %+v (buffered events should be deduplicated)", second)
	}
	for i, frame := range []decisionSSEFrame{first, second} {
		var body struct {
			Decisions []harnessext.Decision `json:"decisions"`
		}
		if err := json.Unmarshal([]byte(frame.data), &body); err != nil {
			t.Fatalf("snapshot %d: %v", i, err)
		}
		if len(body.Decisions) != 300 {
			t.Fatalf("snapshot %d decisions = %d", i, len(body.Decisions))
		}
	}
}

// TestDecisionStreamHTTPSaturatedAnswersRetryAfter fills every subscriber slot
// with real streams, so the next connection is refused by the broker itself
// (ErrDecisionStreamSaturated), and asserts the handler's 503 carries the
// reconnect hint. A client that only retries immediately would hammer a
// session that is already at its reader budget.
func TestDecisionStreamHTTPSaturatedAnswersRetryAfter(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	server, _ := newDecisionStreamAPI(t, tenant, session, &fakeAccess{})
	// maxDecisionStreamSubscribers is 8; each startDecisionStream has already
	// subscribed by the time it returns (the broker registers before headers).
	var held []*openDecisionStream
	for i := 0; i < 8; i++ {
		held = append(held, startDecisionStream(t, server, tenant, session, ""))
	}
	defer func() {
		for _, stream := range held {
			stream.close()
		}
	}()
	req, err := http.NewRequest(http.MethodGet,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", tenant.String())
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("saturated stream status = %d: %s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("Retry-After"); got != "5" {
		t.Fatalf("Retry-After = %q, want 5", got)
	}
	// Releasing one reader restores the slot.
	held[0].close()
	held = held[1:]
	deadline := time.Now().Add(2 * time.Second)
	for {
		ctx, cancel := context.WithCancel(context.Background())
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			server.URL+"/v1/sessions/"+session.String()+"/decisions/stream", nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		req.Header.Set("X-Tenant-ID", tenant.String())
		resp, err := server.Client().Do(req)
		if err == nil {
			status := resp.StatusCode
			resp.Body.Close()
			cancel()
			if status == http.StatusOK {
				return
			}
		} else {
			cancel()
		}
		if time.Now().After(deadline) {
			t.Fatal("the stream slot was not released")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDecisionStreamHTTPResyncFailureDoesNotPanic(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	now := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewMemoryDecisionStore(), Logger: testLogger(),
		Now: func() time.Time { return now },
	})
	t.Cleanup(broker.Close)
	expiredDecisionSession(t, broker, tenant, session, &now, 300)

	api := New(Config{Decisions: broker, Access: &fakeAccess{}, Logger: testLogger()})
	realSubscribe := api.decisionStreamSubscribe
	var calls atomic.Int32
	api.decisionStreamSubscribe = func(ctx context.Context, tenantID, sessionID uuid.UUID, after *harnessext.DecisionStreamCursor) (*harnessext.DecisionStreamSubscription, error) {
		if calls.Add(1) >= 2 {
			return nil, fmt.Errorf("synthetic resubscribe failure")
		}
		return realSubscribe(ctx, tenantID, sessionID, after)
	}
	logBuf := &lockedLogBuffer{}
	srv := httptest.NewUnstartedServer(api)
	srv.Config.ErrorLog = log.New(logBuf, "", 0)
	srv.Start()
	defer srv.Close()

	stream := startDecisionStream(t, srv, tenant, session, "")
	defer stream.close()
	if frame := readDecisionSSEFrame(t, stream.reader); frame.event != "decisions.snapshot" {
		t.Fatalf("first frame = %+v", frame)
	}
	// The handler skips the deduplicated buffered events, the resubscribe fails,
	// and it closes the connection. A nil Close would panic and be logged.
	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, stream.reader)
		done <- err
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not close after the resubscribe failure")
	}
	if calls.Load() < 2 {
		t.Fatalf("subscribe calls = %d, want a failed resubscribe", calls.Load())
	}
	if strings.Contains(logBuf.String(), "panic") {
		t.Fatalf("resync failure panicked: %s", logBuf.String())
	}
}

// lockedLogBuffer serializes the httptest server's error log writes with the
// test's read.
type lockedLogBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedLogBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLogBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
