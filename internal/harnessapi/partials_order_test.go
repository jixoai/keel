// The SSE handler must take the resume snapshot only after the COMPLETE
// committed backlog through a watermark is on the wire (issue #117 reviews).
//
// Two orderings are pinned here:
//
//   - the snapshot must not precede any backlog (a boundary inside it would
//     reset the accumulator after the snapshot seeded text);
//   - the backlog spans more than one 200-event page, and a boundary is
//     committed after the first page is loaded. The handler must write through
//     the watermark it fixed before subscribing, so the snapshot still follows
//     that boundary.
package harnessapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/httpapi"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/stream"
)

// backlogCountingSource records how many committed frames the client had read
// when the subscription happened.
type backlogCountingSource struct {
	read     *atomic.Int64
	snapshot string
	ready    chan struct{}
}

func (p *backlogCountingSource) SubscribePartials(uuid.UUID, uuid.UUID) (<-chan httpapi.PartialFrame, func()) {
	ch := make(chan httpapi.PartialFrame, 1)
	p.ready <- struct{}{}
	ch <- httpapi.PartialFrame{Event: "partial", Data: []byte(fmt.Sprintf(`{"type":"assistant.delta","delta":%q,"replace":true}`, p.snapshot))}
	return ch, func() {}
}

func TestPartialsSubscribeAfterCompleteBacklog(t *testing.T) {
	st := openTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := testLogger()
	klog, err := kernel.NewPG(ctx, st.ControlDB())
	if err != nil {
		t.Fatal(err)
	}
	kern := kernel.New(klog, kernel.Options{})
	hub := httpapi.NewHub(st, log)
	go hub.Run(ctx)
	var committedRead atomic.Int64
	source := &backlogCountingSource{read: &committedRead, snapshot: "text from the last step", ready: make(chan struct{}, 1)}
	product := New(Config{Sessions: NewPGSessionLister(st), Logger: log})
	edge := httpapi.New(httpapi.Config{
		Store:     st,
		Hub:       hub,
		Edge:      kern,
		Events:    kern,
		Scheduler: stream.NewScheduler(16),
		Admitter:  stream.NewAdmitter(100, 200),
		Metrics:   &stream.Metrics{},
		Logger:    log,
		Product:   product,
		Partials:  source,
	})
	server := httptest.NewServer(edge)
	defer server.Close()

	tenantID, sessionID := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenantID, "partials-order"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenantID, sessionID); err != nil {
		t.Fatal(err)
	}
	commitUser := func(requestID string) int64 {
		t.Helper()
		payload, _ := json.Marshal(map[string]string{"text": requestID})
		receipt, err := kern.Commit(ctx, kernel.CommitRequest{
			Scope:     kernel.Scope{TenantID: tenantID, SessionID: sessionID},
			Kind:      kernel.KindUserMessage,
			RequestID: requestID,
			Payload:   payload,
		})
		if err != nil {
			t.Fatal(err)
		}
		return receipt.Seq
	}
	// A committed answer is owner-scoped: the commit needs the run's fencing
	// lease, exactly as a worker would hold it. A claim needs an enqueued run
	// row first.
	if err := st.EnqueueRun(ctx, tenantID, sessionID); err != nil {
		t.Fatal(err)
	}
	lease, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenantID, SessionID: sessionID}, "runtime-partials-order", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	commitAssistant := func(generationID string) int64 {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{
			"content":    []map[string]string{{"type": "text", "text": generationID}},
			"stopReason": "end_turn",
		})
		receipt, err := kern.Commit(ctx, kernel.CommitRequest{
			Scope:        kernel.Scope{TenantID: tenantID, SessionID: sessionID},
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
	// 250 committed events = two pages (the handler reads 200 per page). The
	// last one is a boundary, so a snapshot taken after only the first page
	// would precede it.
	for i := 0; i < 249; i++ {
		commitUser(fmt.Sprintf("filler-%d", i))
	}
	boundarySeq := commitAssistant("the-boundary")

	streamCtx, cancelStream := context.WithCancel(ctx)
	defer cancelStream()
	request, err := http.NewRequestWithContext(streamCtx, http.MethodGet,
		server.URL+"/v1/sessions/"+sessionID.String()+"/events/stream?partials=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Tenant-ID", tenantID.String())
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	frames := frameChannel(bufio.NewReader(response.Body))

	// Read the whole backlog page by page; the last frame read is the boundary.
	var lastFrame sseFrame
	for i := int64(0); i < boundarySeq; i++ {
		lastFrame = readFrame(t, frames)
		seq, err := strconv.ParseInt(lastFrame.id, 10, 64)
		if err != nil {
			t.Fatalf("frame id %q: %v", lastFrame.id, err)
		}
		committedRead.Store(seq)
	}
	if lastFrame.id != fmt.Sprintf("%d", boundarySeq) {
		t.Fatalf("last backlog frame = %+v, want the boundary seq %d", lastFrame, boundarySeq)
	}

	// The subscription happens only now, i.e. after the full backlog. The
	// snapshot therefore follows the boundary it would otherwise precede.
	select {
	case <-source.ready:
	case <-time.After(2 * time.Second):
		t.Fatal("the partial source was never subscribed after the backlog")
	}
	if got := committedRead.Load(); got != boundarySeq {
		t.Fatalf("subscription happened after %d committed frames, want the full backlog %d", got, boundarySeq)
	}
	partial := readUntilEvent(t, frames, "partial", 5*time.Second)
	if partial.id != "" {
		t.Fatalf("resume frame carries an SSE id: %+v", partial)
	}
	var body struct {
		Delta   string `json:"delta"`
		Replace bool   `json:"replace"`
	}
	if err := json.Unmarshal([]byte(partial.data), &body); err != nil {
		t.Fatalf("resume body: %v (%s)", err, partial.data)
	}
	if !body.Replace || body.Delta != source.snapshot {
		t.Fatalf("resume frame = %+v, want %q with replace", body, source.snapshot)
	}
}
