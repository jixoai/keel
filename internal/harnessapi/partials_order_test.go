// The SSE handler must take the resume snapshot only after the first backlog
// page is on the wire (issue #117 review P2.1).
//
// The snapshot is captured when the partial source is subscribed. Capturing it
// before the backlog could hand the client a pre-boundary draft that the
// backlog itself is about to reset, so the following deltas would append to the
// previous step until its commit arrives.
package harnessapi

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/httpapi"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/stream"
)

// orderedPartialSource is a PartialSource whose subscription blocks until the
// test has read the backlog frame from the response, then delivers one frame.
type orderedPartialSource struct {
	t           *testing.T
	backlogRead chan struct{}
}

func (p *orderedPartialSource) SubscribePartials(uuid.UUID, uuid.UUID) (<-chan httpapi.PartialFrame, func()) {
	select {
	case <-p.backlogRead:
	case <-time.After(2 * time.Second):
		p.t.Error("SubscribePartials ran before the backlog was delivered")
	}
	ch := make(chan httpapi.PartialFrame, 1)
	ch <- httpapi.PartialFrame{Event: "partial", Data: []byte(`{"type":"assistant.delta","delta":"current text","replace":true}`)}
	return ch, func() {}
}

func TestPartialsSubscribeAfterBacklog(t *testing.T) {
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
	source := &orderedPartialSource{t: t, backlogRead: make(chan struct{})}
	product := New(Config{
		Sessions: NewPGSessionLister(st),
		Logger:   log,
	})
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
	payload, _ := json.Marshal(map[string]string{"text": "first"})
	if _, err := kern.Commit(ctx, kernel.CommitRequest{
		Scope:     kernel.Scope{TenantID: tenantID, SessionID: sessionID},
		Kind:      kernel.KindUserMessage,
		RequestID: "r1",
		Payload:   payload,
	}); err != nil {
		t.Fatal(err)
	}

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

	// The backlog frame is readable before the source is even subscribed. The
	// fake blocks inside SubscribePartials until this read happens: with the
	// subscription taken before the backlog (the pre-fix order) it would time
	// out, because the handler could not reach the load to write this frame.
	first := readFrame(t, frames)
	if first.event != string(kernel.KindUserMessage) || first.id == "" {
		t.Fatalf("first frame = %+v, want the committed user message with its id", first)
	}
	close(source.backlogRead)

	// The subscription now happens, and its frame follows the backlog.
	partial := readUntilEvent(t, frames, "partial", 5*time.Second)
	if partial.id != "" {
		t.Fatalf("resume frame carries an SSE id: %+v", partial)
	}
}
