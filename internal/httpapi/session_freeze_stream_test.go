package httpapi

// Freeze realtime delivery (change keel-session-freeze, 4.3/4.5): a committed
// freeze is published on the same session event stream a second client already
// has open. The frame is the durable `session.frozen` event, not a chat
// message: the chat projection ignores it and the lock comes from the state
// read.

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/stream"
)

func TestFrozenCommitReachesOpenSessionStream(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "freeze-stream.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "freeze-stream"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	logStore, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("sqlite kernel: %v", err)
	}
	kern := kernel.New(logStore, kernel.Options{})
	server := httptest.NewServer(New(Config{
		Store: st, Hub: NewHub(st, discardLogger()), Edge: frozenEdge{}, Events: kern,
		Scheduler: stream.NewScheduler(100), Admitter: stream.NewAdmitter(1000, 2000),
		Metrics: &stream.Metrics{}, Logger: discardLogger(),
	}))
	t.Cleanup(server.Close)

	streamCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(streamCtx, http.MethodGet,
		server.URL+"/v1/sessions/"+session.String()+"/events/stream?after=0", nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	br := bufio.NewReader(res.Body)

	if _, _, err := st.SetSessionFrozen(ctx, tenant, session, store.SessionFreezeOptions{
		Freeze: true, ActorAccountID: uuid.New(), Scope: "own", Reason: "stream", Now: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	frame := readSSEEvent(t, br)
	if frame.event != store.EventSessionFrozen || frame.id != "1" {
		t.Fatalf("freeze frame = %+v, want session.frozen id=1", frame)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(frame.data), &payload); err != nil {
		t.Fatalf("decode freeze payload: %v", err)
	}
	if payload["reason"] != "stream" {
		t.Fatalf("payload = %+v", payload)
	}
}
