package harnessext

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// stuckTriggerStarter models a fire that is in flight when shutdown begins and
// does not honor the engine context. CloseContext must still return at its
// deadline and record the abandoned scheduler.
type stuckTriggerStarter struct {
	entered chan struct{}
	release chan struct{}
}

func (s *stuckTriggerStarter) StartTurn(_ context.Context, req StartTurnRequest) (StartTurnResult, error) {
	select {
	case <-s.entered:
	default:
		close(s.entered)
	}
	<-s.release
	return StartTurnResult{
		TenantID: req.TenantID, SessionID: req.SessionID, Seq: 1, RequestID: req.RequestID,
	}, nil
}

type lockedCloseLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedCloseLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedCloseLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// TestTriggerCloseContextBoundsAbandonedFire pins the bounded teardown
// contract: CloseContext waits for an in-flight scheduler only until its
// budget, writes the abandoned record (AbandonedJoins plus a warning), cancels
// the engine context, and stops accepting new fires. It must never block
// forever on a fire that ignores cancellation.
func TestTriggerCloseContextBoundsAbandonedFire(t *testing.T) {
	tenantID := uuid.New()
	base := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	seed := base.Add(-1500 * time.Millisecond)
	state := &fakeTriggerStateStore{
		ok: true,
		state: store.TriggerState{
			TenantID:        tenantID,
			TriggerID:       "close.drain",
			LastScheduledAt: seed,
			LastFiredAt:     seed,
			LastStatus:      "fired",
		},
	}
	starter := &stuckTriggerStarter{entered: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	logs := &lockedCloseLog{}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	bots, owner := testTriggerOwnership()
	engine := NewTriggerEngine(TriggerEngineOptions{
		Starter: starter, Logger: log, Now: func() time.Time { return base },
		State: state, CatchUpLimit: 2, Bots: bots, Ownership: owner,
	})
	t.Cleanup(engine.Close)
	t.Cleanup(func() { releaseOnce.Do(func() { close(starter.release) }) })
	if _, err := engine.Register(TriggerSpec{
		ID: "close.drain", Kind: TriggerInterval, Schedule: "1s",
		BotID: "test-bot", Prompt: "tick", TenantID: tenantID.String(), Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-starter.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("scheduled fire never started")
	}

	const closeDeadline = 50 * time.Millisecond
	const closeSlack = 300 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), closeDeadline)
	defer cancel()
	start := time.Now()
	engine.CloseContext(ctx)
	if elapsed := time.Since(start); elapsed > closeDeadline+closeSlack {
		t.Fatalf("CloseContext returned after %s, want within %s of the %s deadline",
			elapsed, closeDeadline+closeSlack, closeDeadline)
	}
	if got := engine.AbandonedJoins(); got != 1 {
		t.Fatalf("AbandonedJoins() = %d, want 1", got)
	}
	if logged := logs.String(); !strings.Contains(logged, "trigger fires abandoned after the teardown budget") {
		t.Fatalf("warning log missing the abandoned-fire record; log:\n%s", logged)
	}
	select {
	case <-engine.rootCtx.Done():
	default:
		t.Fatal("CloseContext returned without cancelling the engine context after the abandon")
	}
	if _, err := engine.Fire(context.Background(), "close.drain", tenantID, FireRequest{
		IdempotencyKey: "after-close", Reason: "manual",
	}); err == nil {
		t.Fatal("CloseContext kept accepting new fires")
	}

	releaseOnce.Do(func() { close(starter.release) })
	waitFor(t, 2*time.Second, func() bool { return engine.activeGoroutines.Load() == 0 },
		"abandoned scheduler to exit after its block was released")
}
