// The resume snapshot must be paired with a watermark that already covers the
// boundary the snapshot was built on (issue #123 review P1).
//
// A partial is published before its assistant.message boundary commits. The
// hub therefore holds text that belongs to an uncommitted message while the
// handler's watermark still predates that boundary. The handler samples the
// hub generation immediately before the watermark read and subscribes only
// while it is unchanged; the hub additionally advances that generation when a
// boundary commits (the run's observer) and refuses text whose boundary is not
// at or below the watermark. The stream therefore writes the boundary event
// first, and only then may a replacement carry the body.
package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/stream"
)

// hubPartialSource is the PartialSource seam backed by the real partial hub
// (production wires harnessapi.PartialSource, which is the same adapter). It
// records every watermark/generation pair the handler subscribes with and the
// snapshot frame the hub answered with (if any), so the test can assert the
// pairing itself, not just the resulting wire order.
type hubPartialSource struct {
	hub *harnessext.PartialHub
	mu  sync.Mutex
	// calls is every SubscribePartialsAt call, in order.
	calls []resumeCall
}

type resumeCall struct {
	watermark int64
	epoch     uint64
	first     *harnessext.Partial
}

func (s *hubPartialSource) SubscribePartials(tenantID, sessionID uuid.UUID) (<-chan PartialFrame, func()) {
	in, cancel := s.hub.Subscribe(tenantID, sessionID)
	return pumpPartials(in, nil, cancel)
}

func (s *hubPartialSource) SubscribePartialsAt(tenantID, sessionID uuid.UUID, watermark int64, epoch uint64) (<-chan PartialFrame, func()) {
	in, cancel := s.hub.SubscribeResumeAt(tenantID, sessionID, watermark, epoch)
	// The hub enqueues its snapshot under the same lock that registers the
	// subscriber, so a pending first frame is observable here. Read it and
	// pass it through the pump first: the order on the channel is unchanged.
	var first *harnessext.Partial
	if len(in) > 0 {
		frame := <-in
		first = &frame
	}
	s.mu.Lock()
	s.calls = append(s.calls, resumeCall{watermark: watermark, epoch: epoch, first: first})
	s.mu.Unlock()
	return pumpPartials(in, first, cancel)
}

func (s *hubPartialSource) Epoch(tenantID, sessionID uuid.UUID) uint64 {
	return s.hub.Epoch(tenantID, sessionID)
}

func (s *hubPartialSource) callsSnapshot() []resumeCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]resumeCall(nil), s.calls...)
}

func pumpPartials(in <-chan harnessext.Partial, first *harnessext.Partial, cancelHub func()) (<-chan PartialFrame, func()) {
	out := make(chan PartialFrame, 16)
	var once sync.Once
	stop := make(chan struct{})
	go func() {
		defer close(out)
		if first != nil {
			if raw, err := json.Marshal(*first); err == nil {
				out <- PartialFrame{Event: "partial", Data: raw}
			}
		}
		for {
			select {
			case <-stop:
				return
			case partial, ok := <-in:
				if !ok {
					return
				}
				raw, err := json.Marshal(partial)
				if err != nil {
					continue
				}
				select {
				case out <- PartialFrame{Event: "partial", Data: raw}:
				case <-stop:
					return
				default:
				}
			}
		}
	}()
	return out, func() {
		once.Do(func() {
			close(stop)
			cancelHub()
		})
	}
}

type resumeFrame struct {
	id    string
	event string
	data  string
}

// resumeFrameChannel is the single reader of an SSE response: one goroutine
// parses frames so a caller timeout never abandons a read that could steal the
// next frame.
func resumeFrameChannel(reader *bufio.Reader) <-chan resumeFrame {
	ch := make(chan resumeFrame)
	go func() {
		defer close(ch)
		for {
			frame, ok := parseResumeFrame(reader)
			if !ok {
				return
			}
			ch <- frame
		}
	}()
	return ch
}

func parseResumeFrame(reader *bufio.Reader) (resumeFrame, bool) {
	var frame resumeFrame
	seen := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return resumeFrame{}, false
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if seen {
				return frame, true
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		seen = true
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimPrefix(value, " ")
		switch key {
		case "id":
			frame.id = value
		case "event":
			frame.event = value
		case "data":
			frame.data = value
		}
	}
}

func nextResumeFrame(t *testing.T, frames <-chan resumeFrame, timeout time.Duration) (resumeFrame, bool) {
	t.Helper()
	select {
	case frame, ok := <-frames:
		return frame, ok
	case <-time.After(timeout):
		return resumeFrame{}, false
	}
}

func mustResumeFrame(t *testing.T, frames <-chan resumeFrame) resumeFrame {
	t.Helper()
	frame, ok := nextResumeFrame(t, frames, 10*time.Second)
	if !ok {
		t.Fatal("timed out waiting for an SSE frame")
	}
	return frame
}

func partialBody(t *testing.T, frame resumeFrame) harnessext.Partial {
	t.Helper()
	var body harnessext.Partial
	if err := json.Unmarshal([]byte(frame.data), &body); err != nil {
		t.Fatalf("partial body: %v (%s)", err, frame.data)
	}
	return body
}

// TestResumeSnapshotBoundToCommittedWatermark is the interleaving test: the
// client's watermark predates message N's boundary while the hub already holds
// N's prefix. The stream must write N's boundary before any replacement that
// carries the text, and a failed watermark read must keep the client's old
// cursor.
func TestResumeSnapshotBoundToCommittedWatermark(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "resume-watermark"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	klog, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("sqlite kernel: %v", err)
	}
	kern := kernel.New(klog, kernel.Options{})
	wake := NewHub(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	go wake.Run(ctx)
	partials := harnessext.NewPartialHub()
	source := &hubPartialSource{hub: partials}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	commitUser := func(requestID string) int64 {
		t.Helper()
		payload, _ := json.Marshal(map[string]string{"text": requestID})
		receipt, err := kern.Commit(ctx, kernel.CommitRequest{
			Scope:     kernel.Scope{TenantID: tenant, SessionID: session},
			Kind:      kernel.KindUserMessage,
			RequestID: requestID,
			Payload:   payload,
		})
		if err != nil {
			t.Fatal(err)
		}
		return receipt.Seq
	}
	// seq 1: the user turn the client has consumed.
	if seq := commitUser("go"); seq != 1 {
		t.Fatalf("first user message seq = %d, want 1", seq)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	lease, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: session}, "runtime-resume-watermark", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	const body = "Hello 世界"
	commitAssistant := func(generationID, text string) int64 {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{
			"content":    []map[string]string{{"type": "text", "text": text}},
			"stopReason": "end_turn",
		})
		receipt, err := kern.Commit(ctx, kernel.CommitRequest{
			Scope:        kernel.Scope{TenantID: tenant, SessionID: session},
			Kind:         kernel.KindAssistantMessage,
			Token:        lease.Token,
			GenerationID: generationID,
			Payload:      payload,
		})
		if err != nil {
			t.Fatal(err)
		}
		return receipt.Seq
	}

	// The producer streams message N before its boundary commits: the hub holds
	// the whole draft (the three deltas concatenate to the committed body).
	for _, delta := range []string{"Hel", "lo ", "世界"} {
		partials.Publish(tenant, session, harnessext.Partial{Type: harnessext.PartialAssistantDelta, Delta: delta})
	}

	var boundarySeq atomic.Int64
	var epochBefore, epochAfter atomic.Uint64
	var reads atomic.Int64
	var commitOnce sync.Once
	server := httptest.NewServer(New(Config{
		Store:     st,
		Hub:       wake,
		Edge:      kern,
		Events:    kern,
		Scheduler: stream.NewScheduler(16),
		Admitter:  stream.NewAdmitter(100, 200),
		Metrics:   &stream.Metrics{},
		Logger:    log,
		Partials:  source,
		WatermarkRead: func(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
			switch reads.Add(1) {
			case 1:
				// A transient failure must not make the handler drop the
				// client's cursor or subscribe unversioned.
				return 0, context.DeadlineExceeded
			case 2:
				// The watermark read returns the pre-boundary seq (the read
				// raced the commit), and the boundary lands before the
				// handler can subscribe. The run's commit observer binds the
				// draft to the new seq; the model stream's own end clears it
				// later, so the window this test pins is the commit-to-clear
				// one.
				stale, err := st.LatestEventSeq(ctx, tenantID, sessionID)
				if err != nil {
					return 0, err
				}
				epochBefore.Store(partials.Epoch(tenantID, sessionID))
				commitOnce.Do(func() {
					boundarySeq.Store(commitAssistant("answer-n", body))
				})
				partials.CommitMessage(tenantID, sessionID, boundarySeq.Load(), body)
				epochAfter.Store(partials.Epoch(tenantID, sessionID))
				return stale, nil
			default:
				return st.LatestEventSeq(ctx, tenantID, sessionID)
			}
		},
	}))
	defer server.Close()

	openStream := func(cursor int64) (<-chan resumeFrame, context.CancelFunc) {
		t.Helper()
		streamCtx, cancelStream := context.WithCancel(ctx)
		request, err := http.NewRequestWithContext(streamCtx, http.MethodGet,
			server.URL+"/v1/sessions/"+session.String()+"/events/stream?partials=1", nil)
		if err != nil {
			cancelStream()
			t.Fatal(err)
		}
		request.Header.Set("X-Tenant-ID", tenant.String())
		if cursor > 0 {
			request.Header.Set("Last-Event-ID", strconv.FormatInt(cursor, 10))
		}
		response, err := server.Client().Do(request)
		if err != nil {
			cancelStream()
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			cancelStream()
			t.Fatalf("stream status = %d", response.StatusCode)
		}
		return resumeFrameChannel(bufio.NewReader(response.Body)), cancelStream
	}

	frames, stopFirst := openStream(0)
	defer stopFirst()

	// The client's old cursor is still the resume point: the first frame is
	// event 1, not a newer snapshot.
	framesSeen := []resumeFrame{mustResumeFrame(t, frames)}
	if framesSeen[0].id != "1" {
		t.Fatalf("first frame = %+v, want the client's next committed event (id 1)", framesSeen[0])
	}
	// Read until the boundary; no replacement may carry the draft before it.
	var boundaryFrame *resumeFrame
	for boundaryFrame == nil {
		frame, ok := nextResumeFrame(t, frames, 10*time.Second)
		if !ok {
			t.Fatalf("the boundary event never reached the stream: %+v", framesSeen)
		}
		if frame.event == "partial" {
			partial := partialBody(t, frame)
			if partial.Replace && partial.Delta != "" {
				t.Fatalf("replacement carried the draft before its boundary was on the wire: %+v (after %+v)", partial, framesSeen)
			}
		}
		if frame.id == strconv.FormatInt(boundarySeq.Load(), 10) {
			boundaryFrame = &frame
		}
		framesSeen = append(framesSeen, frame)
	}
	if boundaryFrame.event != string(kernel.KindAssistantMessage) {
		t.Fatalf("boundary frame = %+v, want assistant.message", *boundaryFrame)
	}
	// The committed body appeared exactly once, with its boundary id.
	bodyCount := 0
	for _, frame := range framesSeen {
		if frame.event == string(kernel.KindAssistantMessage) && frame.data != "" {
			bodyCount++
		}
	}
	if bodyCount != 1 {
		t.Fatalf("the stream carried %d committed bodies, want exactly 1: %+v", bodyCount, framesSeen)
	}
	// The pairing itself: no subscription made with a watermark below the
	// boundary may have been answered with the draft's text. This is the P1
	// invariant independent of how the two frames race on the wire.
	for _, call := range source.callsSnapshot() {
		if call.first == nil || !call.first.Replace || call.first.Delta == "" {
			continue
		}
		if call.watermark < boundarySeq.Load() {
			t.Fatalf("snapshot text %q paired with watermark %d below its boundary %d",
				call.first.Delta, call.watermark, boundarySeq.Load())
		}
	}
	if got := reads.Load(); got < 3 {
		t.Fatalf("watermark read %d times, want a retry (>2); frames=%+v", got, framesSeen)
	}
	// The boundary commit advanced the generation exactly once.
	if before, after := epochBefore.Load(), epochAfter.Load(); before == 0 || after != before+1 {
		t.Fatalf("generation after the boundary commit = %d, want exactly %d+1", after, before)
	}

	// A resume at the boundary now carries the whole committed body: the
	// boundary that the snapshot was built on is through the cursor, and the
	// text is exactly the concatenation of the published deltas.
	reconnected, stopReconnect := openStream(boundarySeq.Load())
	defer stopReconnect()
	resume := mustResumeFrame(t, reconnected)
	if resume.event != "partial" || resume.id != "" {
		t.Fatalf("reconnect's first frame = %+v, want the id-less resume", resume)
	}
	resumeBody := partialBody(t, resume)
	if !resumeBody.Replace || resumeBody.Delta != body {
		t.Fatalf("resume text = %+v, want the committed body %q", resumeBody, body)
	}
	if resumeBody.Delta != "Hel"+"lo "+"世界" {
		t.Fatalf("resume text = %q, want the delta concatenation", resumeBody.Delta)
	}

	// The next step's draft is uncommitted: a fresh resume gets the id-less
	// empty replacement, never the newer prefix (the boundary replay carries
	// it). This is the invariant's other half.
	for _, delta := range []string{"Next", " step"} {
		partials.Publish(tenant, session, harnessext.Partial{Type: harnessext.PartialAssistantDelta, Delta: delta})
	}
	next, stopNext := openStream(boundarySeq.Load())
	defer stopNext()
	nextFrame := mustResumeFrame(t, next)
	if nextFrame.event != "partial" || nextFrame.id != "" {
		t.Fatalf("next draft's first frame = %+v, want the id-less resume", nextFrame)
	}
	nextBody := partialBody(t, nextFrame)
	if !nextBody.Replace || nextBody.Delta != "" {
		t.Fatalf("next draft resume = %+v, want an empty replacement while its boundary is uncommitted", nextBody)
	}
}
