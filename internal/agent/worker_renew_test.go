package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

// slowSettleMirror blocks the post-settle status read long enough for a lease
// renewal tick to fire between Finish (which clears the lease) and execute
// returning. It is the deterministic stand-in for the window the G5 soak lost
// leases in: 607/652 "lease lost" lines landed within 200ms after that same
// attempt settled.
//
// attemptOf reads the mirror once before the attempt starts (call 1); only the
// post-settle settledStatus read (call 2) waits on release, so the gate never
// delays the attempt itself.
type slowSettleMirror struct {
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (m *slowSettleMirror) GetRun(context.Context, uuid.UUID, uuid.UUID) (store.Run, error) {
	if m.calls.Add(1) >= 2 {
		select {
		case <-m.entered:
		default:
			close(m.entered)
		}
		<-m.release
	}
	return store.Run{Status: store.RunDone}, nil
}

// TestWorkerStopsRenewingBeforeFinish pins that the lease renewal goroutine is
// stopped and joined before Finish clears the lease. With the old unjoined
// goroutine, a tick during the post-settle status read renewed the lease
// Finish had just cleared, got ErrLeaseLost and logged a bogus "lease lost,
// abandoning run" for an attempt that had already settled successfully.
func TestWorkerStopsRenewingBeforeFinish(t *testing.T) {
	ctx := context.Background()
	mem := kernel.NewMemStore()
	k := kernel.New(mem, kernel.Options{})
	tenant, session := uuid.New(), uuid.New()
	mem.CreateSession(tenant, session)
	mem.EnqueueRun(tenant, session)
	scope := kernel.Scope{TenantID: tenant, SessionID: session}

	payload, err := json.Marshal(map[string]any{"text": "hello", "requestId": "r1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "r1", Payload: payload,
	}); err != nil {
		t.Fatalf("commit input: %v", err)
	}

	runner := NewRunner(k, k, FakeStream(), "fake", "fake", "", discardLog())
	var logBuf bytes.Buffer
	mirror := &slowSettleMirror{entered: make(chan struct{}), release: make(chan struct{})}
	worker := &Worker{
		Leases:      k,
		Runs:        mirror,
		Runner:      runner,
		Owner:       "worker-test",
		Lease:       30 * time.Millisecond,
		MaxAttempts: 3,
		Logger:      slog.New(slog.NewJSONHandler(&logBuf, nil)),
	}
	lease, err := k.ClaimScope(ctx, scope, "worker-test", 30*time.Second)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	sem := make(chan struct{}, 1)
	sem <- struct{}{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.execute(ctx, sem, lease)
	}()

	// Wait for Finish to clear the lease (the post-settle read starts only after
	// Finish returned), then hold that read across several renewal ticks
	// (Lease/3 = 10ms).
	select {
	case <-mirror.entered:
	case <-time.After(5 * time.Second):
		close(mirror.release)
		t.Fatal("execute never reached the post-settle status read")
	}
	if state, err := k.LeaseState(ctx, scope); err != nil || state.Live {
		close(mirror.release)
		t.Fatalf("lease state after settle = %+v err %v, want cleared", state, err)
	}
	time.Sleep(120 * time.Millisecond)
	close(mirror.release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("execute did not return")
	}
	if strings.Contains(logBuf.String(), "lease lost, abandoning run") {
		t.Fatalf("renewer outlived the settle and logged a false lease loss:\n%s", logBuf.String())
	}
}
