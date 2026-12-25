package main

// The shutdown drain of the detached notification sweep (change
// keel-notify-devices, #349 stage 4; review of PR #380 P2). The read path
// returns before its fan-out finishes, so the serve teardown must wait for it
// before the closers close the store under an in-flight push-result write.
//
// These tests pin the helper the teardown calls, not the whole serve process:
// a blocked sender is observed, an expired bound is reported instead of hanging,
// and a nil service (a deployment without notifications) is a no-op.

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/notify"
)

// blockingSweepPusher blocks inside Push until released or the context ends.
type blockingSweepPusher struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	calls   int
	mu      sync.Mutex
}

func newBlockingSweepPusher() *blockingSweepPusher {
	return &blockingSweepPusher{entered: make(chan struct{}, 4), release: make(chan struct{})}
}

func (p *blockingSweepPusher) releaseAll() {
	p.once.Do(func() { close(p.release) })
}

func (p *blockingSweepPusher) Push(ctx context.Context, _ notify.PushRequestInfo) (notify.PushResult, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	select {
	case p.entered <- struct{}{}:
	default:
	}
	select {
	case <-p.release:
		return notify.PushResult{Channel: notify.ChannelWebPush, Targets: []notify.PushTarget{
			{Kind: "device", ID: "device-a", Status: notify.TargetSent, StatusCode: 201},
		}}, nil
	case <-ctx.Done():
		return notify.PushResult{}, ctx.Err()
	}
}

// sweepClock is the mutable fake clock the service reads: the read path sweeps
// in the background, so the value is mutex-protected.
type sweepClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *sweepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *sweepClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// sweepDrainFixture builds a notification service with one due notification and
// a sender that blocks, mirroring what a LIST leaves behind at stop.
func sweepDrainFixture(t *testing.T) (*notify.Service, *blockingSweepPusher) {
	t.Helper()
	tenant, session := uuid.New(), uuid.New()
	mem := kernel.NewMemStore()
	mem.CreateSession(tenant, session)
	clock := &sweepClock{now: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)}
	pusher := newBlockingSweepPusher()
	service := notify.NewService(notify.Options{
		Store:         notify.NewMemoryStore(),
		Committer:     kernel.New(mem, kernel.Options{}),
		Pusher:        pusher,
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:           clock.Now,
		DefaultWindow: 10 * time.Second,
	})
	if _, err := service.Push(context.Background(), notify.PushRequest{
		TenantID: tenant, SessionID: session, Text: "a task needs you",
		Consumers: []notify.ConsumerSpec{{
			ID: "web", Kind: notify.ConsumerClient, Online: true, ServiceWorker: true,
		}},
	}); err != nil {
		t.Fatalf("push: %v", err)
	}
	clock.advance(11 * time.Second)
	if _, err := service.List(context.Background(), tenant, &session, 10); err != nil {
		t.Fatalf("list: %v", err)
	}
	t.Cleanup(func() {
		pusher.releaseAll()
		service.WaitForSweeps()
	})
	return service, pusher
}

// TestDrainNotificationSweepsWaitsForAnInFlightPass: the teardown drain waits
// for a sweep blocked in the sender, then reports a complete drain.
func TestDrainNotificationSweepsWaitsForAnInFlightPass(t *testing.T) {
	service, pusher := sweepDrainFixture(t)
	select {
	case <-pusher.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the sweep never reached the sender")
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(100 * time.Millisecond)
		pusher.releaseAll()
		close(released)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	drainNotificationSweeps(ctx, service, slog.New(slog.NewTextHandler(io.Discard, nil)))
	<-released
	// A second, immediate drain has nothing to wait for.
	drainNotificationSweeps(ctx, service, slog.New(slog.NewTextHandler(io.Discard, nil)))
	pusher.mu.Lock()
	calls := pusher.calls
	pusher.mu.Unlock()
	if calls != 1 {
		t.Fatalf("pusher calls = %d, want exactly 1", calls)
	}
}

// TestDrainNotificationSweepsReportsAnExpiredBound: a pass the bound cannot
// cover is reported (the operator sees why the store is closing under it), and
// the drain returns instead of hanging the teardown.
func TestDrainNotificationSweepsReportsAnExpiredBound(t *testing.T) {
	service, _ := sweepDrainFixture(t)
	var logs bytes.Buffer
	drainCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	started := time.Now()
	drainNotificationSweeps(drainCtx, service, slog.New(slog.NewTextHandler(&logs, nil)))
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("drain took %v with a 150ms bound", elapsed)
	}
	if logs.Len() == 0 {
		t.Fatal("an expired drain was not logged")
	}
}

// TestDrainNotificationSweepsIsANoOpWithoutService: a deployment without
// notifications (the nil seam) drains instantly.
func TestDrainNotificationSweepsIsANoOpWithoutService(t *testing.T) {
	started := time.Now()
	drainNotificationSweeps(context.Background(), nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if elapsed := time.Since(started); elapsed > 100*time.Millisecond {
		t.Fatalf("a nil service drain took %v", elapsed)
	}
}
