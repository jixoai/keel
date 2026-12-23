package agent

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/kernel"
)

// queuedLeases is a fake LeaseManager: Claim hands out n runnable leases and
// then answers ErrNoRunnable. Rename/ClaimScope are unused by Worker.Run.
type queuedLeases struct {
	kernel.LeaseManager
	remaining atomic.Int32
	claims    atomic.Int32
	firstAt   atomic.Int64
	lastAt    atomic.Int64
	mu        sync.Mutex
	leases    []kernel.Lease
	// onClaim, when set, runs after each Claim; tests use it to flip the drain
	// gate or cancel the worker context between claims.
	onClaim func(n int32)
}

func newQueuedLeases(n int) *queuedLeases {
	q := &queuedLeases{}
	q.remaining.Store(int32(n))
	return q
}

func (q *queuedLeases) Claim(ctx context.Context, owner string, ttl time.Duration) (kernel.Lease, error) {
	if err := ctx.Err(); err != nil {
		return kernel.Lease{}, err
	}
	if q.remaining.Add(-1) < 0 {
		return kernel.Lease{}, kernel.ErrNoRunnable
	}
	n := q.claims.Add(1)
	now := time.Now().UnixNano()
	q.firstAt.CompareAndSwap(0, now)
	q.lastAt.Store(now)
	lease := kernel.Lease{
		Scope: kernel.Scope{TenantID: uuid.New(), SessionID: uuid.New()},
		Token: kernel.OwnerToken{Owner: owner, Epoch: int64(n)},
		Until: time.Now().Add(ttl),
	}
	q.mu.Lock()
	q.leases = append(q.leases, lease)
	q.mu.Unlock()
	if q.onClaim != nil {
		q.onClaim(n)
	}
	return lease, nil
}

func (q *queuedLeases) Finish(context.Context, kernel.FinishRequest) error { return nil }

func (q *queuedLeases) Release(context.Context, kernel.Lease) error { return nil }

// fastWorker builds a worker whose attempts fail immediately (no runner seams),
// so the semaphore slot is returned before the next poll tick.
func fastWorker(q *queuedLeases, concurrency int, poll time.Duration) *Worker {
	return &Worker{
		Leases:      q,
		Runner:      &Runner{Logger: discardLog()},
		Owner:       "drain-test",
		Concurrency: concurrency,
		Lease:       time.Hour,
		Poll:        poll,
		MaxAttempts: 1,
		Logger:      discardLog(),
	}
}

// TestWorkerRunDrainsClaimsPerPollTick is the #538 regression: Claim returns
// one run per call, so one tick must keep claiming until ErrNoRunnable instead
// of capping the worker at one run per 200 ms tick. With the old one-claim-per-
// tick loop the first-to-last claim span is >= Poll; the drain loop's span is
// a few microseconds.
func TestWorkerRunDrainsClaimsPerPollTick(t *testing.T) {
	const n = 5
	const poll = 300 * time.Millisecond
	q := newQueuedLeases(n)
	worker := fastWorker(q, n, poll)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()

	deadline := time.Now().Add(3 * time.Second)
	for q.claims.Load() < n && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	claimCount := q.claims.Load()
	cancel()
	<-done
	if claimCount != n {
		t.Fatalf("claims = %d, want %d in one poll tick", claimCount, n)
	}
	span := time.Duration(q.lastAt.Load() - q.firstAt.Load())
	if span >= poll/2 {
		t.Fatalf("claim span = %s, want < %s (claims must drain within one tick)", span, poll/2)
	}
}

// TestWorkerRunDrainGateClosedStopsClaims: the drain gate is checked before
// every claim, including claims inside the per-tick drain loop. Closing the
// gate after the first claim must stop the loop immediately.
func TestWorkerRunDrainGateClosedStopsClaims(t *testing.T) {
	q := newQueuedLeases(5)
	gate := &gateStub{}
	gate.claiming.Store(true)
	q.onClaim = func(int32) { gate.claiming.Store(false) }
	worker := fastWorker(q, 5, 5*time.Millisecond)
	worker.DrainGate = gate
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()

	// Let several ticks elapse; the closed gate must keep claim count at 1.
	deadline := time.Now().Add(2 * time.Second)
	for q.claims.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(40 * time.Millisecond)
	got := q.claims.Load()
	cancel()
	<-done
	if got != 1 {
		t.Fatalf("claims = %d after gate closed, want 1", got)
	}
}

// TestWorkerRunDrainStopsWhenSemaphoreFull: while every concurrency slot is
// occupied the drain loop must not claim more runs.
func TestWorkerRunDrainStopsWhenSemaphoreFull(t *testing.T) {
	const concurrency = 2
	q := newQueuedLeases(5)
	release := make(chan struct{})
	var blocked atomic.Int32
	worker := fastWorker(q, concurrency, 10*time.Millisecond)
	worker.Runner = &Runner{
		Logger: discardLog(),
		CapturePolicy: func(ctx context.Context, _ kernel.Scope) (RunCapture, error) {
			blocked.Add(1)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return RunCapture{}, errors.New("blocked attempt released")
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for (q.claims.Load() < concurrency || blocked.Load() < concurrency) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if q.claims.Load() != concurrency || blocked.Load() != concurrency {
		cancel()
		<-done
		t.Fatalf("claims=%d blocked=%d, want %d each", q.claims.Load(), blocked.Load(), concurrency)
	}
	// Several ticks pass: no free slot, so no further claim.
	time.Sleep(60 * time.Millisecond)
	if got := q.claims.Load(); got != concurrency {
		cancel()
		<-done
		t.Fatalf("claims = %d with full semaphore, want %d", got, concurrency)
	}
	close(release)
	deadline = time.Now().Add(2 * time.Second)
	for q.claims.Load() <= concurrency && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	got := q.claims.Load()
	cancel()
	<-done
	if got <= concurrency {
		t.Fatalf("claims = %d after slots freed, want > %d", got, concurrency)
	}
}

// TestWorkerRunCancelExitsPromptly: a cancelled context exits Run promptly
// while waiting for a tick.
func TestWorkerRunCancelExitsPromptly(t *testing.T) {
	q := newQueuedLeases(0)
	worker := fastWorker(q, 2, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not exit after context cancellation")
	}
}

// TestWorkerRunCancelBetweenClaims: cancellation set inside Claim stops the
// drain loop before the next claim (checked at the top of every iteration).
func TestWorkerRunCancelBetweenClaims(t *testing.T) {
	q := newQueuedLeases(5)
	ctx, cancel := context.WithCancel(context.Background())
	q.onClaim = func(n int32) {
		if n == 1 {
			cancel()
		}
	}
	worker := fastWorker(q, 5, 5*time.Millisecond)
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not exit promptly after cancellation inside drain loop")
	}
	if got := q.claims.Load(); got != 1 {
		t.Fatalf("claims = %d after cancel between claims, want 1", got)
	}
}

// TestWorkerRunWakesOnSlotFree: a freed slot must wake the claim loop
// immediately instead of waiting for the next Poll tick. Poll is set to 2s, so
// the second claim can only land within 500ms of the first attempt returning
// its slot if the wake signal fires (the tick would arrive a full 2s later).
func TestWorkerRunWakesOnSlotFree(t *testing.T) {
	const poll = 2 * time.Second
	q := newQueuedLeases(2)
	release := make(chan struct{})
	var blocked atomic.Int32
	worker := fastWorker(q, 1, poll)
	worker.Runner = &Runner{
		Logger: discardLog(),
		CapturePolicy: func(ctx context.Context, _ kernel.Scope) (RunCapture, error) {
			if blocked.Add(1) == 1 {
				select {
				case <-release:
				case <-ctx.Done():
				}
			}
			return RunCapture{}, errors.New("attempt failed after slot release")
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()
	// The first poll tick claims one run; its slot is then held.
	deadline := time.Now().Add(3 * time.Second)
	for q.claims.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if q.claims.Load() != 1 {
		cancel()
		<-done
		t.Fatalf("claims = %d, want 1 while the only slot is busy", q.claims.Load())
	}
	releasedAt := time.Now()
	close(release)
	deadline = time.Now().Add(500 * time.Millisecond)
	for q.claims.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	got := q.claims.Load()
	since := time.Since(releasedAt)
	cancel()
	<-done
	if got != 2 {
		t.Fatalf("claims = %d after slot freed (waited %s), want 2 from the wake signal, not the %s poll tick", got, since, poll)
	}
	if since >= poll/2 {
		t.Fatalf("second claim took %s after release, want < %s (woke on slot free, not the poll tick)", since, poll/2)
	}
}
