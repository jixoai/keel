package notify

// P1 regressions from the independent review of PR #380. The read path used to
// sweep synchronously under the caller's request context, inside the
// per-notification lock:
//
//   - a cancelled 500ms LIST request consumed the durable claim and recorded
//     `targets=[]`, so the offline device never got its one Web Push (the spec
//     requires exactly one);
//   - a slow sender held the per-notification lock, so LIST blocked for the
//     fan-out duration and Ack queued behind it.
//
// The fix moves the network IO out of the lock, detaches the delivery from the
// request context, and makes the read path trigger a background sweep it does
// not wait for. These tests pin all three properties.

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// gatedPusher blocks inside Push until released, and records the context it was
// called with so a test can prove the delivery context is not the caller's.
type gatedPusher struct {
	entered  chan struct{}
	release  chan struct{}
	calls    atomic.Int32
	ctxErrs  atomic.Int32
	requests []PushRequestInfo
}

func newGatedPusher() *gatedPusher {
	return &gatedPusher{entered: make(chan struct{}, 8), release: make(chan struct{})}
}

func (p *gatedPusher) Push(ctx context.Context, request PushRequestInfo) (PushResult, error) {
	p.calls.Add(1)
	p.requests = append(p.requests, request)
	if err := ctx.Err(); err != nil {
		p.ctxErrs.Add(1)
	}
	select {
	case p.entered <- struct{}{}:
	default:
	}
	select {
	case <-p.release:
		return PushResult{Channel: ChannelWebPush, Targets: []PushTarget{
			{Kind: "device", ID: "device-a", Status: TargetSent, StatusCode: 201},
		}}, nil
	case <-ctx.Done():
		return PushResult{}, ctx.Err()
	}
}

// TestCancelledReadRequestStillDeliversThePush is the 500ms regression: the
// request context is cancelled while the sweep is running, and the push still
// goes out and is recorded `sent`.
func TestCancelledReadRequestStillDeliversThePush(t *testing.T) {
	pusher := newGatedPusher()
	h := newNotifyHarness(t, Options{Pusher: pusher})
	view := h.push(t, webPushConsumer("web"))
	id := uuid.MustParse(view.NotificationID)
	h.clock.Advance(11 * time.Second)

	requestCtx, cancel := context.WithCancel(context.Background())
	// A GET whose client gives up after 500ms: start the read, then cancel it
	// while the sender is blocked, exactly as the review reproduced.
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	if _, err := h.service.List(requestCtx, h.scope.TenantID, &h.scope.SessionID, 10); err != nil {
		t.Fatalf("list: %v", err)
	}
	// The read returned without waiting for the fan-out.
	// Wait until the sender is actually inside Push, then let it finish.
	select {
	case <-pusher.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the pusher was never called")
	}
	close(pusher.release)
	h.service.WaitForSweeps()

	if got := pusher.ctxErrs.Load(); got != 0 {
		t.Fatalf("%d pusher calls saw a cancelled context", got)
	}
	got, err := h.service.Get(context.Background(), h.scope.TenantID, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Push == nil || got.Push.Status != PushSent || len(got.Push.Targets) != 1 {
		t.Fatalf("push = %+v, want sent with one target", got.Push)
	}
	if got.Push.Targets[0].Status != TargetSent || got.Push.Targets[0].StatusCode != 201 {
		t.Fatalf("target = %+v", got.Push.Targets[0])
	}
	if pusher.calls.Load() != 1 {
		t.Fatalf("pusher calls = %d, want 1", pusher.calls.Load())
	}
}

// TestReadPathDoesNotWaitForASlowSender bounds the read path: a LIST returns
// promptly while the sender is still blocked, and a following Ack is not gated
// behind the fan-out.
func TestReadPathDoesNotWaitForASlowSender(t *testing.T) {
	pusher := newGatedPusher()
	h := newNotifyHarness(t, Options{Pusher: pusher})
	view := h.push(t, webPushConsumer("web"))
	id := uuid.MustParse(view.NotificationID)
	h.clock.Advance(11 * time.Second)

	started := time.Now()
	if _, err := h.service.List(context.Background(), h.scope.TenantID, &h.scope.SessionID, 10); err != nil {
		t.Fatalf("list: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("List waited %v for a blocked sender", elapsed)
	}
	// The sender is now held; an Ack must still get the per-notification lock.
	select {
	case <-pusher.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the pusher was never called")
	}
	acker := make(chan error, 1)
	go func() {
		_, _, err := h.service.Ack(context.Background(), h.scope.TenantID, id, "web", "owner@example.test", ChannelAPI)
		acker <- err
	}()
	select {
	case err := <-acker:
		if err != nil {
			t.Fatalf("ack: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Ack blocked behind the outstanding fan-out")
	}
	close(pusher.release)
	h.service.WaitForSweeps()

	// The ack consumed the notification; the completed push must not resurrect it.
	got, err := h.service.Get(context.Background(), h.scope.TenantID, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status != StatusConsumed {
		t.Fatalf("status after ack = %s, want consumed (the push record must not overwrite the ack)", got.Status)
	}
	if got.Push == nil || got.Push.Status != PushSent {
		t.Fatalf("push record = %+v, want the sent attempt preserved", got.Push)
	}
}

// TestSlowFanoutIsSingleFlight proves the in-flight guard: a sweep that runs
// while the first fan-out is still outstanding skips the row instead of
// double-sending or misreading the outstanding claim as a crashed process.
func TestSlowFanoutIsSingleFlight(t *testing.T) {
	pusher := newGatedPusher()
	h := newNotifyHarness(t, Options{Pusher: pusher})
	view := h.push(t, webPushConsumer("web"))
	id := uuid.MustParse(view.NotificationID)
	h.clock.Advance(11 * time.Second)

	// Sweep is synchronous for its caller: the fan-out completes before it returns.
	// Drive it from a goroutine so the test can interleave a second pass.
	firstDone := make(chan error, 1)
	go func() { firstDone <- h.service.Sweep(context.Background()) }()
	select {
	case <-pusher.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the pusher was never called")
	}
	// A second pass while the first fan-out is outstanding must return promptly
	// (the guard skips the row) and must not record a result.
	secondDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		secondDone <- h.service.Sweep(ctx)
	}()
	select {
	case err := <-secondDone:
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("second sweep: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a concurrent sweep blocked instead of skipping the in-flight row")
	}
	if pusher.calls.Load() != 1 {
		t.Fatalf("pusher calls = %d, want 1", pusher.calls.Load())
	}
	got, err := h.service.Get(context.Background(), h.scope.TenantID, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Push != nil {
		t.Fatalf("a concurrent sweep recorded a result before the fan-out finished: %+v", got.Push)
	}
	close(pusher.release)
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatalf("first sweep: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the first sweep never returned")
	}
	h.service.WaitForSweeps()
	got, err = h.service.Get(context.Background(), h.scope.TenantID, id)
	if err != nil {
		t.Fatalf("get after release: %v", err)
	}
	if got.Push == nil || got.Push.Gap == "push_result_unknown" {
		t.Fatalf("push = %+v, want the real result", got.Push)
	}
	if got.Push.Status != PushSent {
		t.Fatalf("status = %s, want sent", got.Push.Status)
	}
}

// TestReadSweepKeepsOneClaimAcrossRepeatedLists: repeated reads of a due
// notification produce exactly one pusher call and one durable claim.
func TestReadSweepKeepsOneClaimAcrossRepeatedLists(t *testing.T) {
	pusher := newGatedPusher()
	h := newNotifyHarness(t, Options{Pusher: pusher})
	h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	for index := 0; index < 5; index++ {
		if _, err := h.service.List(context.Background(), h.scope.TenantID, &h.scope.SessionID, 10); err != nil {
			t.Fatalf("list %d: %v", index, err)
		}
	}
	select {
	case <-pusher.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the pusher was never called")
	}
	close(pusher.release)
	h.service.WaitForSweeps()
	if pusher.calls.Load() != 1 {
		t.Fatalf("pusher calls = %d, want 1 across five reads", pusher.calls.Load())
	}
}
