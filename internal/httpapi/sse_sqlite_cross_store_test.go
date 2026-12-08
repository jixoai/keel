package httpapi

import (
	"bufio"
	"context"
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

// newSQLiteServerForTest builds the shipped Server over an already-open SQLite
// store, with the same wiring newTestServer uses for PostgreSQL.
func newSQLiteServerForTest(t *testing.T, st *store.Store) *httptest.Server {
	t.Helper()
	ctx := context.Background()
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
	return hs
}

// TestSQLiteSSECrossStoreWakeup is the end-to-end contract: the SSE stream
// belongs to one Store/process, the commits are made by a second Store over the
// same SQLite files, and they reach the stream in well under the 30s fallback.
//
// The first event establishes that the stream is live. The second event is the
// strict wakeup proof: by the time the handler has streamed the first event it
// is blocked in its select (it only re-reads after a wakeup, a 15s heartbeat or
// the 30s fallback), so a second event appearing within 2s can only have come
// from the cross-process data_version wakeup.
func TestSQLiteSSECrossStoreWakeup(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "control.db")
	stA, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + control})
	if err != nil {
		t.Fatalf("open SSE store: %v", err)
	}
	t.Cleanup(stA.Close)
	tenant, session := uuid.New(), uuid.New()
	if created, err := stA.CreateTenantReport(ctx, tenant, "sse-cross"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := stA.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}

	stB, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + control})
	if err != nil {
		t.Fatalf("open writer store: %v", err)
	}
	t.Cleanup(stB.Close)
	// Warm the writer's tenant file before the stream subscribes: its first
	// open commits the adapter's migration/trigger refresh, which would
	// otherwise be indistinguishable from the event commits under test.
	if _, err := stB.LoadEvents(ctx, tenant, session, 0, 1); err != nil {
		t.Fatalf("warm writer tenant file: %v", err)
	}

	hs := newSQLiteServerForTest(t, stA)
	hc := hs.Client()

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, "GET", hs.URL+"/v1/sessions/"+session.String()+"/events/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", tenant.String())
	res, err := hc.Do(req)
	if err != nil {
		t.Fatalf("connect SSE: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("SSE status = %d: %s", res.StatusCode, body)
	}
	ids := make(chan string, 8)
	go func() {
		scanner := bufio.NewScanner(res.Body)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "id: ") {
				ids <- strings.TrimPrefix(line, "id: ")
			}
		}
	}()
	waitID := func(want string, budget time.Duration) {
		t.Helper()
		deadline := time.NewTimer(budget)
		defer deadline.Stop()
		for {
			select {
			case id := <-ids:
				if id == want {
					return
				}
			case <-deadline.C:
				t.Fatalf("event %s did not reach the SSE stream within %v", want, budget)
			}
		}
	}

	if _, err := stB.AppendEvent(ctx, tenant, session, "test.sse.cross", map[string]string{"n": "1"}); err != nil {
		t.Fatalf("append first event: %v", err)
	}
	waitID("1", 3*time.Second)

	// The handler is now blocked in its select; only a wakeup can make it read
	// again. The 30s fallback is far outside the budget.
	start := time.Now()
	if _, err := stB.AppendEvent(ctx, tenant, session, "test.sse.cross", map[string]string{"n": "2"}); err != nil {
		t.Fatalf("append second event: %v", err)
	}
	waitID("2", 2*time.Second)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("second event took %v; the 30s fallback must not be the delivery path", elapsed)
	}
}
