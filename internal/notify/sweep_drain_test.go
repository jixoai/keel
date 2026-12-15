package notify

// Shutdown drain and panic containment for the detached sweep (change
// keel-notify-devices, #349 stage 4; independent review of PR #380 P2/P3).
//
// Two facts the reviewer asked to be pinned:
//
//   - P2: the read path detaches its sweep, so finishing the HTTP handler is
//     not proof the fan-out is done. The serve teardown calls
//     WaitForSweepsContext before the store close; this test blocks a pusher and
//     proves the bounded wait observes it, and that a bound which expires
//     reports "not drained" instead of hanging.
//   - P3: a panic inside a sweep (a store or sender bug) must kill that pass
//     only. It is logged, the process keeps serving, and the in-flight guard is
//     released so the next read can start a pass.

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// panicPusher panics inside Push, standing in for a sender bug.
type panicPusher struct {
	calls atomic.Int32
}

func (p *panicPusher) Push(context.Context, PushRequestInfo) (PushResult, error) {
	p.calls.Add(1)
	panic("sender bug: nil map index")
}

// logRecord is one captured slog line: message plus the handler's attributes.
type logRecord struct {
	message string
	fields  string
}

// recordingHandler keeps the log lines a test asserts on, in order.
type recordingHandler struct {
	mu     sync.Mutex
	stored []logRecord
}

func (h *recordingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *recordingHandler) Handle(_ context.Context, record slog.Record) error {
	var fields strings.Builder
	record.Attrs(func(attr slog.Attr) bool {
		fmt.Fprintf(&fields, "%s=%s ", attr.Key, attr.Value)
		return true
	})
	h.mu.Lock()
	h.stored = append(h.stored, logRecord{message: record.Message, fields: fields.String()})
	h.mu.Unlock()
	return nil
}

func (h *recordingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recordingHandler) WithGroup(string) slog.Handler      { return h }

func (h *recordingHandler) records() []logRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]logRecord(nil), h.stored...)
}

// TestSweepAsyncRecoversAPanic: a panic in the sender does not take the
// process down and does not leave the sweep slot taken. The service answers
// reads afterwards and a second pass starts.
func TestSweepAsyncRecoversAPanic(t *testing.T) {
	pusher := &panicPusher{}
	h := newNotifyHarness(t, Options{Pusher: pusher})
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)

	if _, err := h.service.List(context.Background(), h.scope.TenantID, &h.scope.SessionID, 10); err != nil {
		t.Fatalf("list: %v", err)
	}
	if !h.service.WaitForSweepsContext(deadline(t, 5*time.Second)) {
		t.Fatal("the panicking sweep did not finish; a recover must release the wait group")
	}
	if pusher.calls.Load() != 1 {
		t.Fatalf("pusher calls = %d, want 1", pusher.calls.Load())
	}
	// The claim is durable and the record was never written: the notification
	// stays claimed-but-unrecorded, which the successor summarises honestly.
	got, err := h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatalf("get after a panic: %v", err)
	}
	if got.Push != nil {
		t.Fatalf("a panicked sweep wrote a record: %+v", got.Push)
	}
	// A second read starts a fresh pass: the slot was released by the recover,
	// not leaked with the goroutine. The row is still claimed, so the new pass
	// records `push_result_unknown` instead of calling the (panicking) sender
	// again — at-most-once holds across a recovered panic too.
	if _, err := h.service.List(context.Background(), h.scope.TenantID, &h.scope.SessionID, 10); err != nil {
		t.Fatalf("second list: %v", err)
	}
	if !h.service.WaitForSweepsContext(deadline(t, 5*time.Second)) {
		t.Fatal("the second sweep did not finish")
	}
	if pusher.calls.Load() != 1 {
		t.Fatalf("pusher calls = %d, want 1 (the claimed row must not be re-pushed)", pusher.calls.Load())
	}
	got, err = h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatalf("get after the second pass: %v", err)
	}
	if got.Push == nil || got.Push.Gap != "push_result_unknown" {
		t.Fatalf("push record = %+v, want the unknown gap", got.Push)
	}
}

// TestWaitForSweepsContextWaitsForAnInFlightSweep is the P2 regression at the
// service seam: a detached sweep blocked in the sender is observed by the
// bounded wait (the drain the serve teardown runs before the store close).
func TestWaitForSweepsContextWaitsForAnInFlightSweep(t *testing.T) {
	pusher := newGatedPusher()
	h := newNotifyHarness(t, Options{Pusher: pusher})
	h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)

	if _, err := h.service.List(context.Background(), h.scope.TenantID, &h.scope.SessionID, 10); err != nil {
		t.Fatalf("list: %v", err)
	}
	select {
	case <-pusher.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the background sweep never called the pusher")
	}
	// The sweep is blocked; a short bound must report "not drained" rather than
	// waiting for the sender.
	if h.service.WaitForSweepsContext(deadline(t, 150*time.Millisecond)) {
		t.Fatal("the drain reported success while the sender was still blocked")
	}
	close(pusher.release)
	if !h.service.WaitForSweepsContext(deadline(t, 5*time.Second)) {
		t.Fatal("the sweep did not finish after the sender was released")
	}
}

// TestWaitForSweepsContextReturnsWhenIdle: no sweep was ever started, so the
// drain returns immediately (the common shutdown case).
func TestWaitForSweepsContextReturnsWhenIdle(t *testing.T) {
	h := newNotifyHarness(t, Options{})
	started := time.Now()
	if !h.service.WaitForSweepsContext(deadline(t, time.Second)) {
		t.Fatal("an idle service did not report a complete drain")
	}
	if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
		t.Fatalf("idle drain took %v", elapsed)
	}
}

// TestSweepAsyncLogsARecoveredPanic is the log-side assertion: a recovered
// panic names the pass and carries the panic text, so an operator can find it
// without a process death. The stack goes to the same line.
func TestSweepAsyncLogsARecoveredPanic(t *testing.T) {
	handler := &recordingHandler{}
	pusher := &panicPusher{}
	h := newNotifyHarness(t, Options{Pusher: pusher, Logger: slog.New(handler)})
	h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if _, err := h.service.List(context.Background(), h.scope.TenantID, &h.scope.SessionID, 10); err != nil {
		t.Fatalf("list: %v", err)
	}
	if !h.service.WaitForSweepsContext(deadline(t, 5*time.Second)) {
		t.Fatal("the panicking sweep did not finish")
	}
	records := handler.records()
	var found bool
	for _, record := range records {
		if record.message != "notify background sweep panicked" {
			continue
		}
		found = true
		if !strings.Contains(record.fields, "sender bug") {
			t.Fatalf("the log does not carry the panic text: %s", record.fields)
		}
		if !strings.Contains(record.fields, "notify") {
			t.Fatalf("the log carries no stack: %s", record.fields)
		}
	}
	if !found {
		t.Fatalf("no panic record; got %d records", len(records))
	}
}

// deadline builds a bounded context for a wait. A test that hangs is a bug, so
// the helper makes the bound explicit instead of relying on the go test timeout.
func deadline(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}
