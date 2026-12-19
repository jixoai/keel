package harnessext

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/kernel"
)

type fakeDeskEvent struct {
	event deskcu.Event
	ack   chan struct{}
}

type fakeDeskEventSource struct {
	events  chan fakeDeskEvent
	started chan struct{}
	once    sync.Once
	err     error
}

func newFakeDeskEventSource() *fakeDeskEventSource {
	return &fakeDeskEventSource{events: make(chan fakeDeskEvent, 16), started: make(chan struct{})}
}

func (f *fakeDeskEventSource) Run(ctx context.Context, _ string, onEvent func(deskcu.Event)) error {
	f.once.Do(func() { close(f.started) })
	if f.err != nil {
		return f.err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case item := <-f.events:
			onEvent(item.event)
			close(item.ack)
		}
	}
}

// send is synchronous with event handling: the supervisor has applied the
// event (for example installed the stop latch) before send returns. Tests can
// then assert immediately without a scheduling race.
func (f *fakeDeskEventSource) send(event deskcu.Event) {
	ack := make(chan struct{})
	f.events <- fakeDeskEvent{event: event, ack: ack}
	<-ack
}

type fakeSubtreeCanceller struct {
	mu       sync.Mutex
	calls    []string
	sessions []uuid.UUID
	done     chan struct{}
	result   CancelResult
	err      error
}

func newFakeSubtreeCanceller() *fakeSubtreeCanceller {
	return &fakeSubtreeCanceller{
		done:   make(chan struct{}, 16),
		result: CancelResult{Status: "cancelled", RunStatus: "cancelled", Cancelled: true},
	}
}

func (f *fakeSubtreeCanceller) CancelSubtree(_ context.Context, _ uuid.UUID, sessionID uuid.UUID, reason string) (CancelResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, reason)
	f.sessions = append(f.sessions, sessionID)
	result, err := f.result, f.err
	f.mu.Unlock()
	select {
	case f.done <- struct{}{}:
	default:
	}
	return result, err
}

func (f *fakeSubtreeCanceller) snapshot() ([]string, []uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...), append([]uuid.UUID(nil), f.sessions...)
}

// fakeLineage is a static child -> parent map.
type fakeLineage map[uuid.UUID]uuid.UUID

func (f fakeLineage) ParentSession(_ context.Context, _ uuid.UUID, sessionID uuid.UUID) (uuid.UUID, bool, error) {
	parent, ok := f[sessionID]
	return parent, ok, nil
}

// flakyLineage fails the first failures lookups, then behaves like a map.
type flakyLineage struct {
	failures int
	failed   chan struct{}
	parent   uuid.UUID
	child    uuid.UUID
}

func (f *flakyLineage) ParentSession(_ context.Context, _ uuid.UUID, sessionID uuid.UUID) (uuid.UUID, bool, error) {
	if f.failures > 0 {
		f.failures--
		if f.failed != nil {
			select {
			case <-f.failed:
			default:
				close(f.failed)
			}
		}
		return uuid.Nil, false, errors.New("lineage unavailable")
	}
	if sessionID == f.child {
		return f.parent, true, nil
	}
	return uuid.Nil, false, nil
}

func waitChan(t *testing.T, channel <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-channel:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", label)
	}
}

func TestDeskEventSupervisorUserTakeoverCancelsAndLatches(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	ctx := cuTestContext(tenant, session, "run-1")
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(ctx, "task-1/wechat", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		defer release()
	}

	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	stopSeen := make(chan CUStop, 1)
	windowID := int64(1234)
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source:     source,
		Controller: controller,
		Control:    nil,
		Subagents:  canceller,
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnStop:     func(_ context.Context, stop CUStop, _ []RunScope, _ []CUCancelOutcome) { stopSeen <- stop },
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")

	// Non-cancellation events must not stop anything.
	source.send(deskcu.Event{Type: deskcu.EventWindow})
	source.send(deskcu.Event{Type: deskcu.EventFocus})
	source.send(deskcu.Event{Type: deskcu.EventClipboard})
	source.send(deskcu.Event{Type: deskcu.EventProfileChanged})
	time.Sleep(50 * time.Millisecond)
	if calls, _ := canceller.snapshot(); len(calls) != 0 {
		t.Fatalf("non-cancel events cancelled calls: %+v", calls)
	}

	source.send(deskcu.Event{
		Type: deskcu.EventUserTakeover, Scope: "window", Reason: "user_input", WindowID: &windowID,
	})
	waitChan(t, canceller.done, "subtree cancel")

	calls, sessions := canceller.snapshot()
	if len(calls) != 1 || sessions[0] != session {
		t.Fatalf("calls=%+v sessions=%+v", calls, sessions)
	}
	if !containsAll(calls[0], "user_takeover", "user_input") {
		t.Fatalf("cancel reason = %q", calls[0])
	}

	selection := <-stopSeen
	if selection.Code != CUStopUserTakeover || selection.Reason != "user_input" ||
		selection.Provider != "desk" || selection.Scope != "window" ||
		selection.WindowID == nil || *selection.WindowID != windowID {
		t.Fatalf("stop = %+v", selection)
	}

	latched, release := controller.BeginCall(ctx, "task-1/wechat", false)
	if latched == nil {
		t.Fatal("a call after takeover was not stopped")
	}
	if latched.Code != CUStopUserTakeover || latched.TaskID != "task-1/wechat" {
		t.Fatalf("latched = %+v", latched)
	}
	release()

	// A later non-cancel event must not produce another cancellation.
	source.send(deskcu.Event{Type: deskcu.EventWindow})
	time.Sleep(50 * time.Millisecond)
	if calls, _ := canceller.snapshot(); len(calls) != 1 {
		t.Fatalf("window event triggered a second cancel: %+v", calls)
	}
}

func TestDeskEventSupervisorStopEventCarriesEpoch(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	ctx := cuTestContext(tenant, session, "run-1")
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(ctx, "task-1", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		defer release()
	}

	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	stopSeen := make(chan CUStop, 1)
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnStop: func(_ context.Context, stop CUStop, _ []RunScope, _ []CUCancelOutcome) { stopSeen <- stop },
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")

	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "policy", Epoch: 7})
	waitChan(t, canceller.done, "subtree cancel")
	stop := <-stopSeen
	if stop.Code != CUStopStopped || stop.Reason != "policy" || stop.Epoch != 7 {
		t.Fatalf("stop = %+v", stop)
	}
	calls, _ := canceller.snapshot()
	if len(calls) != 1 || !containsAll(calls[0], "stopped", "policy", "epoch 7") {
		t.Fatalf("reason = %+v", calls)
	}
	if supervisor.Status().Stops != 1 {
		t.Fatalf("status = %+v", supervisor.Status())
	}
}

func TestDeskEventSupervisorGapAndStreamError(t *testing.T) {
	controller := NewCUStopController()
	tenant := uuid.New()
	session := uuid.New()
	runScope := RunScope{TenantID: tenant, SessionID: session, RunID: "run-gap"}
	controller.RunStarted(runScope)
	runCtx := WithRunScope(context.Background(), runScope)
	if stop, release := controller.BeginCall(runCtx, "task-1", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}

	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	gapSeen := make(chan deskcu.Event, 1)
	stopSeen := make(chan CUStop, 1)
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnGap: func(event deskcu.Event) { gapSeen <- event },
		OnStop: func(_ context.Context, stop CUStop, _ []RunScope, _ []CUCancelOutcome) {
			stopSeen <- stop
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")

	source.send(deskcu.Event{Type: deskcu.EventHello, Gap: true, SessionID: "sess_1", ContractVersion: deskcu.ContractVersion, ServerVersion: "0.1.0"})
	select {
	case event := <-gapSeen:
		if event.SessionID != "sess_1" {
			t.Fatalf("gap event = %+v", event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("gap was not surfaced")
	}
	waitChan(t, canceller.done, "gap cancellation")
	select {
	case stop := <-stopSeen:
		if stop.Reason != "event_gap" {
			t.Fatalf("gap stop = %+v", stop)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("gap stop was not audited")
	}
	if !supervisor.Status().Gap || !supervisor.Status().Unstable {
		t.Fatalf("status = %+v", supervisor.Status())
	}
	// The stream is untrusted: act fails closed, observation stays usable.
	if stop, release := controller.BeginCall(runCtx, "task-1", false); stop == nil {
		t.Fatal("act during gap was allowed")
	} else {
		release()
	}
	if stop, release := controller.BeginCall(runCtx, "task-1", true); stop != nil {
		t.Fatalf("observe during gap was stopped: %+v", stop)
	} else {
		release()
	}

	// A verified re-subscribe clears the deployment gate; the old run is still
	// stale, but a new run/task is allowed.
	source.send(deskcu.Event{Type: deskcu.EventHello, Gap: false, ContractVersion: deskcu.ContractVersion, ServerVersion: "0.1.0", SessionID: "sess_stable"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !supervisor.Status().Unstable {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if supervisor.Status().Unstable {
		t.Fatal("a verified hello did not clear the unstable gate")
	}
	newScope := RunScope{TenantID: tenant, SessionID: session, RunID: "run-after-gap"}
	controller.RunStarted(newScope)
	newCtx := WithRunScope(context.Background(), newScope)
	if stop, release := controller.BeginCall(newCtx, "task-2", false); stop != nil {
		t.Fatalf("new run after stable was blocked: %+v", stop)
	} else {
		release()
	}

	// event_overrun is treated the same way: fail closed and cancel.
	source.send(deskcu.Event{Type: deskcu.EventError, Code: "event_overrun", Message: "queue overflow"})
	waitChan(t, canceller.done, "event_overrun cancellation")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if status := supervisor.Status(); status.LastError != "" {
			if !containsAll(status.LastError, "event_overrun", "queue overflow") {
				t.Fatalf("last error = %q", status.LastError)
			}
			if !status.Unstable {
				t.Fatalf("status = %+v", status)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("stream error was not recorded")
}

func TestDeskEventSupervisorMalformedHelloDoesNotClearGap(t *testing.T) {
	controller := NewCUStopController()
	source := newFakeDeskEventSource()
	gapSeen := make(chan struct{}, 1)
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller,
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnGap: func(deskcu.Event) { gapSeen <- struct{}{} },
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventHello, Gap: true, ContractVersion: deskcu.ContractVersion, ServerVersion: "0.1.0", SessionID: "sess_gap"})
	waitChan(t, gapSeen, "gap")
	// A null/{}/missing-field hello is not a verified re-subscribe.
	source.send(deskcu.Event{Type: deskcu.EventHello})
	time.Sleep(100 * time.Millisecond)
	if !controller.Unstable() {
		t.Fatal("a malformed hello cleared the gap gate")
	}
	// A version-only hello is still missing the verified server/session identity.
	source.send(deskcu.Event{Type: deskcu.EventHello, ContractVersion: deskcu.ContractVersion})
	time.Sleep(100 * time.Millisecond)
	if !controller.Unstable() {
		t.Fatal("a top-level-shape-only hello cleared the gap gate")
	}
	source.send(deskcu.Event{Type: deskcu.EventHello, ContractVersion: deskcu.ContractVersion, ServerVersion: "0.1.0", SessionID: "sess_valid"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !controller.Unstable() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("a verified hello did not clear the gap gate")
}

func TestDeskEventSupervisorSourceErrorDoesNotBlockStart(t *testing.T) {
	source := newFakeDeskEventSource()
	source.err = errors.New("desk unavailable")
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	supervisor.Start(context.Background())
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if status := supervisor.Status(); !status.Running && status.LastError != "" {
			supervisor.Close()
			if !containsAll(status.LastError, "desk unavailable") {
				t.Fatalf("last error = %q", status.LastError)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	supervisor.Close()
	t.Fatal("a terminal source error did not settle the supervisor")
}

func TestDeskEventSupervisorCancelsRealRunControl(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	runCtx, finish := control.BeginRun(context.Background(), kernel.Scope{TenantID: tenant, SessionID: session}, "run-1")
	defer finish("cancelled")

	controller := NewCUStopController()
	if stop, release := controller.BeginCall(runCtx, "task-1", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		defer release()
	}

	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")

	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	select {
	case <-runCtx.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("the active run was not cancelled")
	}
	// Let the CancelWithReason waiter observe the settled attempt.
	finish("cancelled")
	time.Sleep(20 * time.Millisecond)
	if status, ok := control.Status(kernel.Scope{TenantID: tenant, SessionID: session}); !ok || status != "cancelled" {
		t.Fatalf("run control status = %q, %v", status, ok)
	}
}

func containsAll(value string, parts ...string) bool {
	for _, part := range parts {
		if !strings.Contains(value, part) {
			return false
		}
	}
	return true
}

func TestDeskEventSupervisorCancelsCaptainRootWhenOnlyMemberUsedCU(t *testing.T) {
	tenant := uuid.New()
	captainSession := uuid.New()
	memberSession := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished

	captainCtx, captainFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: captainSession}, "captain-run")
	defer captainFinish("cancelled")
	memberCtx, memberFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: memberSession}, "member-run")
	defer memberFinish("cancelled")
	// Only the member calls CU; the Captain root is active but unknown to the
	// controller.
	if stop, release := controller.BeginCall(memberCtx, "task-member", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	_ = captainCtx

	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	pendingReads := 0
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		// The durable pre-stop snapshot includes both the running Captain root
		// and the member session.
		PendingRuns: func(context.Context) ([]RunScope, error) {
			pendingReads++
			if pendingReads > 1 {
				return nil, nil
			}
			return []RunScope{
				{TenantID: tenant, SessionID: captainSession},
				{TenantID: tenant, SessionID: memberSession},
			}, nil
		},
		Lineage: fakeLineage{memberSession: captainSession},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")

	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitChan(t, canceller.done, "first cancel")
	waitChan(t, canceller.done, "second cancel")
	calls, sessions := canceller.snapshot()
	if len(calls) != 2 {
		t.Fatalf("calls = %+v", calls)
	}
	foundCaptain, foundMember := false, false
	for _, session := range sessions {
		switch session {
		case captainSession:
			foundCaptain = true
		case memberSession:
			foundMember = true
		}
	}
	if !foundCaptain || !foundMember {
		t.Fatalf("sessions = %+v, want captain and member", sessions)
	}
}

func TestDeskEventSupervisorDeduplicatesStopEpoch(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	ctx := cuTestContext(tenant, session, "run-1")
	controller := NewCUStopController()
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "run-1"})
	if stop, release := controller.BeginCall(ctx, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	stopSeen := make(chan CUStop, 2)
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnStop: func(_ context.Context, stop CUStop, _ []RunScope, _ []CUCancelOutcome) { stopSeen <- stop },
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")

	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 9})
	waitChan(t, canceller.done, "cancel")
	<-stopSeen
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 9})
	time.Sleep(50 * time.Millisecond)
	calls, _ := canceller.snapshot()
	if len(calls) != 1 {
		t.Fatalf("replayed epoch produced %d cancellations", len(calls))
	}
	if supervisor.Status().Stops != 1 {
		t.Fatalf("status = %+v", supervisor.Status())
	}
}

func TestDeskEventSupervisorPreservesCancellationFailures(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	ctx := cuTestContext(tenant, session, "run-1")
	controller := NewCUStopController()
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "run-1"})
	if stop, release := controller.BeginCall(ctx, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	canceller := newFakeSubtreeCanceller()
	canceller.result = CancelResult{
		Status: "idle", FailedIDs: []string{session.String()},
		Failures: map[string]string{session.String(): "no active attempt"},
	}
	outcomes := make(chan []CUCancelOutcome, 1)
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnStop: func(_ context.Context, _ CUStop, _ []RunScope, got []CUCancelOutcome) { outcomes <- got },
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	select {
	case got := <-outcomes:
		if len(got) != 1 || got[0].Status != "idle" || len(got[0].FailedIDs) != 1 {
			t.Fatalf("outcomes = %+v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("outcomes were not reported")
	}
}

func TestDeskEventSupervisorDoesNotCancelOtherTenants(t *testing.T) {
	tenant := uuid.New()
	otherTenant := uuid.New()
	session := uuid.New()
	otherSession := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished

	cuCtx, cuFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: session}, "cu-run")
	defer cuFinish("cancelled")
	otherCtx, otherFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: otherTenant, SessionID: otherSession}, "other-run")
	defer otherFinish("cancelled")
	_ = otherCtx
	if stop, release := controller.BeginCall(cuCtx, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}

	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control, Subagents: canceller,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitChan(t, canceller.done, "cancel")
	calls, sessions := canceller.snapshot()
	if len(calls) != 1 || sessions[0] != session {
		t.Fatalf("calls=%+v sessions=%+v", calls, sessions)
	}
}

func TestDeskEventSupervisorStopWithoutKnownCUDoesNotCancelUnrelated(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished
	_, finish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: session}, "planning-run")
	defer finish("cancelled")

	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			return []RunScope{{TenantID: tenant, SessionID: session}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	// A deployment-wide stop with no CU provenance must not cancel unrelated
	// tenant work; the unscoped act gate still fail-closes.
	time.Sleep(150 * time.Millisecond)
	if calls, _ := canceller.snapshot(); len(calls) != 0 {
		t.Fatalf("unrelated runs were cancelled: %+v", calls)
	}
}

func TestDeskEventSupervisorQueuedRootSubagentsFallback(t *testing.T) {
	// This is the fallback path: no Control/durable reader is wired, so a
	// subtree canceller handles the snapshot scope. The production Control path
	// is covered by TestDeskEventSupervisorPreLatchQueuedRootDurablyCancelled.
	tenant := uuid.New()
	rootSession := uuid.New()
	memberSession := uuid.New()
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(cuTestContext(tenant, memberSession, "member-run"), "task-member", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	pendingReads := 0
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			pendingReads++
			if pendingReads > 1 {
				return nil, nil
			}
			return []RunScope{
				{TenantID: tenant, SessionID: rootSession},
				{TenantID: tenant, SessionID: memberSession},
			}, nil
		},
		Lineage: fakeLineage{memberSession: rootSession},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitChan(t, canceller.done, "first cancellation")
	waitChan(t, canceller.done, "second cancellation")
	_, sessions := canceller.snapshot()
	seen := make(map[uuid.UUID]bool, len(sessions))
	for _, session := range sessions {
		seen[session] = true
	}
	if !seen[rootSession] || !seen[memberSession] {
		t.Fatalf("sessions = %+v, want the queued root and its CU member", sessions)
	}
}

func TestDeskEventSupervisorPreLatchQueuedRootDurablyCancelled(t *testing.T) {
	tenant := uuid.New()
	root := uuid.New()
	member := uuid.New()
	probe := &durableAttemptProbe{outcome: "failed"}
	control := NewRunControlWithCanceller(nil, probe, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(cuTestContext(tenant, member, "member-run"), "task", false); stop != nil {
		t.Fatalf("unexpected member stop: %+v", stop)
	} else {
		release()
	}
	preLatch := time.Now().Add(-time.Minute)
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Lineage:  fakeLineage{member: root},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			return []RunScope{
				{TenantID: tenant, SessionID: root, AttemptID: "2", RunGeneration: 2, UpdatedAt: preLatch},
				{TenantID: tenant, SessionID: member, AttemptID: "1", RunGeneration: 1, UpdatedAt: preLatch},
			}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		seen := map[int64]bool{}
		for _, generation := range probe.snapshot() {
			seen[generation] = true
		}
		if seen[1] && seen[2] {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("pre-latch queued root/member were not durably cancelled: calls=%v", probe.snapshot())
}

func TestDeskEventSupervisorLatchesBeforePendingSnapshot(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	ctx := cuTestContext(tenant, session, "run-1")
	if stop, release := controller.BeginCall(ctx, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		defer release()
	}
	snapshotStarted := make(chan struct{})
	releaseSnapshot := make(chan struct{})
	var snapshotOnce sync.Once
	firstSnapshot := true
	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			snapshotOnce.Do(func() { close(snapshotStarted) })
			<-releaseSnapshot
			if firstSnapshot {
				firstSnapshot = false
				return []RunScope{{TenantID: tenant, SessionID: session}}, nil
			}
			return nil, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitChan(t, snapshotStarted, "snapshot start")
	// Known in-flight CU scopes are cancelled before/while the snapshot is
	// blocked, so a failing or slow store cannot delay the stop.
	waitChan(t, canceller.done, "known cancel during blocked snapshot")

	// The latch is synchronous: while the durable snapshot is blocked, an act
	// call is refused immediately instead of waiting for the query.
	if stop, release := controller.BeginCall(ctx, "task-race", false); stop == nil {
		t.Fatal("an act call during the pending snapshot was allowed")
	} else {
		release()
	}
	close(releaseSnapshot)
}

func TestDeskEventSupervisorConfirmationDoesNotCancelNewSameSessionRun(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(cuTestContext(tenant, session, "old-run"), "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	reads := 0
	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	canceller.result = CancelResult{Status: "cancelling", Cancelled: true}
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			switch reads {
			case 1:
				return []RunScope{{TenantID: tenant, SessionID: session, AttemptID: "running:1:0:1"}}, nil
			case 2:
				return []RunScope{{TenantID: tenant, SessionID: session, AttemptID: "running:2:0:2"}}, nil
			default:
				return nil, nil
			}
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitChan(t, canceller.done, "known cancel")
	time.Sleep(150 * time.Millisecond)
	if calls, _ := canceller.snapshot(); len(calls) != 1 {
		t.Fatalf("new same-session run was re-cancelled: %+v", calls)
	}
	newScope := RunScope{TenantID: tenant, SessionID: session, RunID: "new-run"}
	controller.RunStarted(newScope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), newScope), "task", false); stop != nil {
		t.Fatalf("a new same-session run stayed blocked: %+v", stop)
	} else {
		release()
	}
}

func TestDeskEventSupervisorConfirmationDoesNotCancelNewAncestorRun(t *testing.T) {
	tenant := uuid.New()
	captainSession := uuid.New()
	memberSession := uuid.New()
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(cuTestContext(tenant, memberSession, "member-old"), "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	reads := 0
	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	canceller.result = CancelResult{Status: "cancelling", Cancelled: true}
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			switch reads {
			case 1:
				return []RunScope{
					{TenantID: tenant, SessionID: captainSession, AttemptID: "running:1:0:1"},
					{TenantID: tenant, SessionID: memberSession, AttemptID: "running:1:0:1"},
				}, nil
			case 2:
				return []RunScope{
					{TenantID: tenant, SessionID: captainSession, AttemptID: "running:2:0:2"},
					{TenantID: tenant, SessionID: memberSession, AttemptID: "running:2:0:2"},
				}, nil
			default:
				return nil, nil
			}
		},
		Lineage: fakeLineage{memberSession: captainSession},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitChan(t, canceller.done, "member cancel")
	waitChan(t, canceller.done, "captain cancel")
	time.Sleep(150 * time.Millisecond)
	if calls, _ := canceller.snapshot(); len(calls) != 2 {
		t.Fatalf("new ancestor/session runs were re-cancelled: %+v", calls)
	}
	newCaptain := RunScope{TenantID: tenant, SessionID: captainSession, RunID: "new-captain"}
	controller.RunStarted(newCaptain)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), newCaptain), "task", false); stop != nil {
		t.Fatalf("a new ancestor run stayed blocked: %+v", stop)
	} else {
		release()
	}
}

func TestDeskEventSupervisorConfirmedTargetIsNotRecancelled(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(cuTestContext(tenant, session, "run-1"), "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	reads := 0
	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			return []RunScope{{TenantID: tenant, SessionID: session, AttemptID: "running:1:0:1"}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitChan(t, canceller.done, "cancel")
	time.Sleep(150 * time.Millisecond)
	if calls, _ := canceller.snapshot(); len(calls) != 1 {
		t.Fatalf("confirmed target was re-cancelled: %+v", calls)
	}
}

func TestRunControlReplacementCancelsOldAttempt(t *testing.T) {
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	scope := kernel.Scope{TenantID: uuid.New(), SessionID: uuid.New()}
	oldCtx, oldFinish := control.BeginRun(context.Background(), scope, "old-run")
	newCtx, newFinish := control.BeginRun(context.Background(), scope, "new-run")
	defer oldFinish("cancelled")
	defer newFinish("cancelled")
	select {
	case <-oldCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("BeginRun replacement did not cancel the previous attempt")
	}
	if newCtx.Err() != nil {
		t.Fatal("BeginRun replacement cancelled the new attempt")
	}
	result, err := control.CancelAttempt(context.Background(), scope, "old-run", "stop")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "not_wired" {
		t.Fatalf("old attempt cancel = %+v, want non-terminal without touching the replacement", result)
	}
	if newCtx.Err() != nil {
		t.Fatal("CancelAttempt(old) cancelled the replacement attempt")
	}
}

func TestRunControlAutomaticOriginCarriesToRunScope(t *testing.T) {
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	scope := kernel.Scope{TenantID: uuid.New(), SessionID: uuid.New()}
	ctx, finish := control.BeginRunWithOrigin(context.Background(), scope, "auto", true)
	defer finish("cancelled")
	runScope, ok := RunScopeFromContext(ctx)
	if !ok || !runScope.Automatic || runScope.RunID != "auto" {
		t.Fatalf("run scope = %+v ok=%v, want automatic true", runScope, ok)
	}
}

func TestDeskEventSupervisorStopNarrowsToCULineage(t *testing.T) {
	tenant := uuid.New()
	cuSession := uuid.New()
	unrelatedSession := uuid.New()
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(cuTestContext(tenant, cuSession, "cu-run"), "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	pendingReads := 0
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			pendingReads++
			if pendingReads > 1 {
				return nil, nil
			}
			return []RunScope{
				{TenantID: tenant, SessionID: cuSession},
				{TenantID: tenant, SessionID: unrelatedSession},
			}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitChan(t, canceller.done, "cancel")
	time.Sleep(100 * time.Millisecond)
	_, sessions := canceller.snapshot()
	if len(sessions) != 1 || sessions[0] != cuSession {
		t.Fatalf("sessions = %+v, want only the CU session", sessions)
	}
}

func TestDeskEventSupervisorGapNoKnownCUDoesNotCancelUnrelated(t *testing.T) {
	tenant := uuid.New()
	unrelatedSession := uuid.New()
	controller := NewCUStopController()
	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			return []RunScope{{TenantID: tenant, SessionID: unrelatedSession}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventHello, Gap: true, ContractVersion: deskcu.ContractVersion, ServerVersion: "0.1.0", SessionID: "sess_gap"})
	time.Sleep(150 * time.Millisecond)
	if calls, _ := canceller.snapshot(); len(calls) != 0 {
		t.Fatalf("a gap with no CU provenance cancelled unrelated work: %+v", calls)
	}
}

func TestDeskEventSupervisorSnapshotFailureKeepsActClosed(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	ctx := cuTestContext(tenant, session, "run-1")
	if stop, release := controller.BeginCall(ctx, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		defer release()
	}
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			return nil, errors.New("store unavailable")
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if stop, release := controller.BeginCall(ctx, "task-after-failure", false); stop != nil {
			release()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("act was allowed after the durable snapshot failed")
}

// durableAttemptProbe records durable CancelRunAttempt calls.
type durableAttemptProbe struct {
	mu      sync.Mutex
	calls   []int64
	outcome string
}

func (*durableAttemptProbe) CancelQueuedRun(context.Context, uuid.UUID, uuid.UUID, string) (bool, string, error) {
	return false, "running", nil
}

func (p *durableAttemptProbe) CancelRunAttempt(_ context.Context, _ uuid.UUID, _ uuid.UUID, generation int64, _ string) (bool, string, error) {
	p.mu.Lock()
	p.calls = append(p.calls, generation)
	outcome := p.outcome
	p.mu.Unlock()
	if outcome == "" {
		outcome = "running"
	}
	return outcome == "failed", outcome, nil
}

func (p *durableAttemptProbe) snapshot() []int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int64(nil), p.calls...)
}

func TestDeskEventSupervisorPreLatchRootCancelsExactLocalAttempt(t *testing.T) {
	tenant := uuid.New()
	captain := uuid.New()
	member := uuid.New()
	probe := &durableAttemptProbe{outcome: "running"}
	control := NewRunControlWithCanceller(nil, probe, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished
	captainCtx, captainFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: captain}, "captain-old")
	defer captainFinish("cancelled")
	memberCtx, memberFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: member}, "member-old")
	defer memberFinish("cancelled")
	if stop, release := controller.BeginCall(memberCtx, "task", false); stop != nil {
		t.Fatalf("unexpected member stop: %+v", stop)
	} else {
		release()
	}
	reads := 0
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Lineage:  fakeLineage{member: captain},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			if reads > 1 {
				return nil, nil
			}
			return []RunScope{
				{TenantID: tenant, SessionID: captain, AttemptID: "1", RunGeneration: 1},
				{TenantID: tenant, SessionID: member, AttemptID: "1", RunGeneration: 1},
			}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	select {
	case <-captainCtx.Done():
	case <-time.After(2 * time.Second):
		t.Fatalf("pre-latch Captain root was not cancelled; err=%v durable calls=%v", captainCtx.Err(), probe.snapshot())
	}
}

func TestDeskEventSupervisorPostLatchCaptainNotDurableTarget(t *testing.T) {
	tenant := uuid.New()
	captain := uuid.New()
	member := uuid.New()
	probe := &durableAttemptProbe{outcome: "failed"}
	control := NewRunControlWithCanceller(nil, probe, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished
	memberCtx, memberFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: member}, "member-old")
	defer memberFinish("cancelled")
	if stop, release := controller.BeginCall(memberCtx, "task", false); stop != nil {
		t.Fatalf("unexpected member stop: %+v", stop)
	} else {
		release()
	}
	var once sync.Once
	captainReady := make(chan context.Context, 1)
	reads := 0
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Lineage:  fakeLineage{member: captain},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			once.Do(func() {
				captainCtx, finish := control.BeginRun(context.Background(),
					kernel.Scope{TenantID: tenant, SessionID: captain}, "captain-new")
				captainReady <- captainCtx
				_ = finish
			})
			// Keep reporting both rows: the Captain is a skipped post-latch
			// task and the member already finished before the latch.
			return []RunScope{
				{TenantID: tenant, SessionID: captain, AttemptID: "2", RunGeneration: 2},
				{TenantID: tenant, SessionID: member, AttemptID: "1", RunGeneration: 1},
			}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	memberFinish("cancelled")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	var captainCtx context.Context
	select {
	case captainCtx = <-captainReady:
	case <-time.After(2 * time.Second):
		t.Fatal("captain did not start")
	}
	time.Sleep(250 * time.Millisecond)
	if captainCtx.Err() != nil {
		t.Fatal("post-latch captain context was cancelled")
	}
	if calls := probe.snapshot(); containsGeneration(calls, 2) {
		t.Fatalf("post-latch captain row became a durable target: %v", calls)
	}
	if scopes := controller.SweepScopes(controller.LastSweepID()); len(scopes) == 0 {
		t.Fatal("a durable running old member row must keep the sweep gated")
	}
}

func TestDeskEventSupervisorPostLatchAutomaticRetryStillCancelled(t *testing.T) {
	tenant := uuid.New()
	captain := uuid.New()
	member := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished
	memberCtx, memberFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: member}, "member-old")
	defer memberFinish("cancelled")
	if stop, release := controller.BeginCall(memberCtx, "task", false); stop != nil {
		t.Fatalf("unexpected member stop: %+v", stop)
	} else {
		release()
	}
	var once sync.Once
	captainReady := make(chan context.Context, 1)
	reads := 0
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Lineage:  fakeLineage{member: captain},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			once.Do(func() {
				captainCtx, finish := control.BeginRunWithOrigin(context.Background(),
					kernel.Scope{TenantID: tenant, SessionID: captain}, "captain-retry", true)
				captainReady <- captainCtx
				_ = finish
			})
			if reads > 1 {
				return nil, nil
			}
			return []RunScope{
				{TenantID: tenant, SessionID: captain, AttemptID: "1", RunGeneration: 2, Automatic: true},
				{TenantID: tenant, SessionID: member, AttemptID: "1", RunGeneration: 1},
			}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	var captainCtx context.Context
	select {
	case captainCtx = <-captainReady:
	case <-time.After(2 * time.Second):
		t.Fatal("captain did not start")
	}
	select {
	case <-captainCtx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("post-latch automatic retry of the same task was not cancelled")
	}
}

func TestDeskEventSupervisorAutomaticRetryDuringConfirmationCancelled(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished
	runCtx, runFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: session}, "attempt-old")
	defer runFinish("cancelled")
	go func() {
		<-runCtx.Done()
		runFinish("cancelled")
	}()
	if stop, release := controller.BeginCall(runCtx, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}

	retryReady := make(chan context.Context, 1)
	reads := 0
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			switch reads {
			case 1:
				return []RunScope{{TenantID: tenant, SessionID: session, AttemptID: "1", RunGeneration: 1}}, nil
			case 2:
				retryCtx, finish := control.BeginRunWithOrigin(context.Background(),
					kernel.Scope{TenantID: tenant, SessionID: session}, "attempt-retry", true)
				retryReady <- retryCtx
				_ = finish
				return []RunScope{{TenantID: tenant, SessionID: session, AttemptID: "2",
					RunGeneration: 2, Automatic: true}}, nil
			default:
				return nil, nil
			}
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	var retryCtx context.Context
	select {
	case retryCtx = <-retryReady:
	case <-time.After(2 * time.Second):
		t.Fatal("automatic retry did not start")
	}
	select {
	case <-retryCtx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("automatic retry that appeared during confirmation was not cancelled")
	}
}

func TestDeskEventSupervisorPreLatchReplacementAfterKnownCallCancelled(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished

	oldCtx, oldFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: session}, "old-run")
	defer oldFinish("cancelled")
	if stop, release := controller.BeginCall(oldCtx, "task-old", false); stop != nil {
		t.Fatalf("unexpected old stop: %+v", stop)
	} else {
		release()
	}
	// The replacement starts before the stop. It is a pre-latch local attempt
	// even though it is newer than the known CU call.
	newCtx, newFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: session}, "new-pre-latch")
	defer newFinish("cancelled")

	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			return []RunScope{{TenantID: tenant, SessionID: session,
				AttemptID: "2", RunGeneration: 2}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	select {
	case <-newCtx.Done():
	case <-time.After(2 * time.Second):
		t.Fatalf("pre-latch replacement was not cancelled; sweep=%+v",
			controller.SweepScopes(controller.LastSweepID()))
	}
}

func TestDeskEventSupervisorSkipLocalDoesNotReleaseOldRunningRow(t *testing.T) {
	tenant := uuid.New()
	captain := uuid.New()
	member := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished

	memberCtx, memberFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: member}, "member-old")
	defer memberFinish("cancelled")
	if stop, release := controller.BeginCall(memberCtx, "task", false); stop != nil {
		t.Fatalf("unexpected member stop: %+v", stop)
	} else {
		release()
	}

	var captainCtx context.Context
	ready := make(chan context.Context, 1)
	reads := 0
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Lineage:  fakeLineage{member: captain},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			if reads == 1 {
				var finish func(string)
				captainCtx, finish = control.BeginRun(context.Background(),
					kernel.Scope{TenantID: tenant, SessionID: captain}, "captain-new")
				ready <- captainCtx
				_ = finish
			}
			// Keep reporting both rows: a skipped new task must not be released
			// only because the fake store forgets it.
			return []RunScope{
				{TenantID: tenant, SessionID: captain, AttemptID: "1", RunGeneration: 1},
				{TenantID: tenant, SessionID: member, AttemptID: "1", RunGeneration: 1},
			}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	memberFinish("cancelled")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	select {
	case captainCtx = <-ready:
	case <-time.After(2 * time.Second):
		t.Fatal("captain did not start")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(controller.SweepScopes(controller.LastSweepID())) == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if captainCtx.Err() != nil {
		t.Fatal("post-latch captain was cancelled")
	}
	if scopes := controller.SweepScopes(controller.LastSweepID()); len(scopes) == 0 {
		t.Fatal("skipping the new local attempt released the old running member row")
	}
}

func TestDeskEventSupervisorDetachesGenuinelyNewCaptain(t *testing.T) {
	tenant := uuid.New()
	captain := uuid.New()
	member := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished
	canceller := newFakeSubtreeCanceller()

	memberCtx, memberFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: member}, "member-old")
	defer memberFinish("cancelled")
	if stop, release := controller.BeginCall(memberCtx, "task", false); stop != nil {
		t.Fatalf("unexpected member stop: %+v", stop)
	} else {
		release()
	}

	var captainCtx context.Context
	ready := make(chan context.Context, 1)
	reads := 0
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Lineage:  fakeLineage{member: captain},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			if reads == 1 {
				var finish func(string)
				captainCtx, finish = control.BeginRun(context.Background(),
					kernel.Scope{TenantID: tenant, SessionID: captain}, "captain-new")
				ready <- captainCtx
				_ = finish
			}
			// Only the new Captain remains durable; the old member row is gone.
			return []RunScope{{TenantID: tenant, SessionID: captain,
				AttemptID: "new", RunGeneration: 1}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	select {
	case captainCtx = <-ready:
	case <-time.After(2 * time.Second):
		t.Fatal("captain did not start")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(controller.SweepScopes(controller.LastSweepID())) == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if captainCtx.Err() != nil {
		t.Fatal("genuinely new captain was cancelled")
	}
	if scopes := controller.SweepScopes(controller.LastSweepID()); len(scopes) != 0 {
		t.Fatalf("detached new captain still held the sweep: %+v", scopes)
	}
	if stop, _ := controller.BeginCall(captainCtx, "task", false); stop != nil {
		t.Fatalf("detached new captain is still gated: %+v", stop)
	}
}

func TestDeskEventSupervisorPreLatchPromotedRootStillCancelled(t *testing.T) {
	tenant := uuid.New()
	root := uuid.New()
	member := uuid.New()
	probe := &durableAttemptProbe{outcome: "failed"}
	control := NewRunControlWithCanceller(nil, probe, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(cuTestContext(tenant, member, "member-run"), "task", false); stop != nil {
		t.Fatalf("unexpected member stop: %+v", stop)
	} else {
		release()
	}
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Lineage:  fakeLineage{member: root},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			return []RunScope{{TenantID: tenant, SessionID: root, AttemptID: "2",
				RunGeneration: 2, UpdatedAt: time.Now().Add(time.Hour)}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitForDurableGeneration(t, probe, 2)
}

func TestDeskEventSupervisorAutomaticSnapshotRetryCancelled(t *testing.T) {
	tenant := uuid.New()
	root := uuid.New()
	member := uuid.New()
	probe := &durableAttemptProbe{outcome: "failed"}
	control := NewRunControlWithCanceller(nil, probe, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(cuTestContext(tenant, member, "member-run"), "task", false); stop != nil {
		t.Fatalf("unexpected member stop: %+v", stop)
	} else {
		release()
	}
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Lineage:  fakeLineage{member: root},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			return []RunScope{{TenantID: tenant, SessionID: root, AttemptID: "2",
				RunGeneration: 2, Automatic: true, UpdatedAt: time.Now().Add(time.Hour)}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitForDurableGeneration(t, probe, 2)
}

func TestDeskEventSupervisorDetachedTargetReattachesForAutomaticRetry(t *testing.T) {
	tenant := uuid.New()
	captain := uuid.New()
	member := uuid.New()
	probe := &durableAttemptProbe{outcome: "failed"}
	control := NewRunControlWithCanceller(nil, probe, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished
	if stop, release := controller.BeginCall(cuTestContext(tenant, member, "member-run"), "task", false); stop != nil {
		t.Fatalf("unexpected member stop: %+v", stop)
	} else {
		release()
	}
	var captainCtx context.Context
	reads := 0
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Lineage:  fakeLineage{member: captain},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			switch reads {
			case 1:
				var finish func(string)
				captainCtx, finish = control.BeginRun(context.Background(),
					kernel.Scope{TenantID: tenant, SessionID: captain}, "captain-new")
				_ = finish
				return []RunScope{{TenantID: tenant, SessionID: captain,
					AttemptID: "1", RunGeneration: 1}}, nil
			case 2:
				return []RunScope{{TenantID: tenant, SessionID: captain,
					AttemptID: "2", RunGeneration: 2, Automatic: true}}, nil
			default:
				return nil, nil
			}
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(controller.SweepScopes(controller.LastSweepID())) == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if calls := probe.snapshot(); len(calls) == 0 || calls[len(calls)-1] != 2 {
		t.Fatalf("reopened automatic retry was not durably cancelled: calls=%v", calls)
	}
	if captainCtx != nil && captainCtx.Err() != nil {
		t.Fatal("reopening the durable retry cancelled the new local attempt")
	}
	if scopes := controller.SweepScopes(controller.LastSweepID()); len(scopes) != 0 {
		t.Fatalf("reattached automatic retry left the sweep unresolved: %+v", scopes)
	}
}

func TestDeskEventSupervisorFinishedMemberQueuedDurablyCancelled(t *testing.T) {
	tenant := uuid.New()
	root := uuid.New()
	member := uuid.New()
	probe := &durableAttemptProbe{outcome: "failed"}
	control := NewRunControlWithCanceller(nil, probe, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished
	memberCtx, memberFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: member}, "member-old")
	if stop, release := controller.BeginCall(memberCtx, "task", false); stop != nil {
		t.Fatalf("unexpected member stop: %+v", stop)
	} else {
		release()
	}
	memberFinish("cancelled")
	preLatch := time.Now().Add(-time.Minute)
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Lineage:  fakeLineage{member: root},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			return []RunScope{
				{TenantID: tenant, SessionID: root, AttemptID: "2", RunGeneration: 2, UpdatedAt: preLatch},
				{TenantID: tenant, SessionID: member, AttemptID: "1", RunGeneration: 1, UpdatedAt: preLatch},
			}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		seen := map[int64]bool{}
		for _, generation := range probe.snapshot() {
			seen[generation] = true
		}
		if seen[1] && seen[2] {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("finished member queued row was not durably cancelled: calls=%v", probe.snapshot())
}

func containsGeneration(generations []int64, want int64) bool {
	for _, generation := range generations {
		if generation == want {
			return true
		}
	}
	return false
}

func waitForDurableGeneration(t *testing.T, probe *durableAttemptProbe, generation int64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, got := range probe.snapshot() {
			if got == generation {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("durable generation %d was not cancelled: calls=%v", generation, probe.snapshot())
}

func TestDeskEventSupervisorPostLatchQueuedRootNotDurablyCancelled(t *testing.T) {
	tenant := uuid.New()
	member := uuid.New()
	captain := uuid.New()
	probe := &durableAttemptProbe{outcome: "failed"}
	control := NewRunControlWithCanceller(nil, probe, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished
	memberCtx, memberFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: member}, "member-old")
	defer memberFinish("cancelled")
	if stop, release := controller.BeginCall(memberCtx, "task", false); stop != nil {
		t.Fatalf("unexpected member stop: %+v", stop)
	} else {
		release()
	}

	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Lineage:  fakeLineage{member: captain},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			return []RunScope{{TenantID: tenant, SessionID: captain,
				AttemptID: "2", RunGeneration: 2}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	time.Sleep(400 * time.Millisecond)
	if calls := probe.snapshot(); len(calls) != 0 {
		t.Fatalf("post-latch queued root was durably cancelled: %v", calls)
	}
}

func TestDeskEventSupervisorKnownLocalCancelKeepsRunningRowGated(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished

	oldCtx, oldFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: session}, "old-run")
	if stop, release := controller.BeginCall(oldCtx, "task-old", false); stop != nil {
		t.Fatalf("unexpected old stop: %+v", stop)
	} else {
		release()
	}
	go func() {
		<-oldCtx.Done()
		oldFinish("cancelled")
	}()

	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			return []RunScope{{TenantID: tenant, SessionID: session,
				AttemptID: "1", RunGeneration: 1}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	time.Sleep(500 * time.Millisecond)
	if len(controller.SweepScopes(controller.LastSweepID())) == 0 {
		t.Fatal("sweep released while the durable row was still reported running")
	}
}

func TestDeskEventSupervisorKnownMissingLocalKeepsGate(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(cuTestContext(tenant, session, "remote-old"), "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			return []RunScope{{TenantID: tenant, SessionID: session, AttemptID: "1", RunGeneration: 1}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	time.Sleep(400 * time.Millisecond)
	if len(controller.SweepScopes(controller.LastSweepID())) == 0 {
		t.Fatal("sweep released while a known nonterminal row was never cancelled")
	}
}

func TestDeskEventSupervisorNewCaptainDuringSnapshotNotCancelled(t *testing.T) {
	tenant := uuid.New()
	captainSession := uuid.New()
	memberSession := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished

	memberCtx, memberFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: memberSession}, "member-old")
	defer memberFinish("cancelled")
	if stop, release := controller.BeginCall(memberCtx, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}

	var once sync.Once
	captainReady := make(chan context.Context, 1)
	reads := 0
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			once.Do(func() {
				// Start a new Captain root after the latch, from inside the first
				// snapshot read. It must never be adopted as the pre-stop target.
				var finish func(string)
				captainCtx, finish := control.BeginRun(context.Background(),
					kernel.Scope{TenantID: tenant, SessionID: captainSession}, "captain-new")
				captainReady <- captainCtx
				_ = finish
			})
			if reads > 1 {
				return nil, nil
			}
			return []RunScope{
				{TenantID: tenant, SessionID: captainSession, AttemptID: "1", RunGeneration: 1},
				{TenantID: tenant, SessionID: memberSession, AttemptID: "1", RunGeneration: 1},
			}, nil
		},
		Lineage: fakeLineage{memberSession: captainSession},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	select {
	case <-memberCtx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the pre-latch member run was not cancelled")
	}
	var captainCtx context.Context
	select {
	case captainCtx = <-captainReady:
	case <-time.After(2 * time.Second):
		t.Fatal("the post-latch captain run was not started")
	}
	if captainCtx.Err() != nil {
		t.Fatal("the post-latch captain run was cancelled by the sweep")
	}
}

func TestDeskEventSupervisorNewSameSessionDuringSnapshotNotCancelled(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished

	oldCtx, oldFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: session}, "old-run")
	defer oldFinish("cancelled")
	if stop, release := controller.BeginCall(oldCtx, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	var once sync.Once
	newReady := make(chan context.Context, 1)
	reads := 0
	source := newFakeDeskEventSource()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			once.Do(func() {
				var finish func(string)
				newCtx, finish := control.BeginRun(context.Background(),
					kernel.Scope{TenantID: tenant, SessionID: session}, "new-run")
				newReady <- newCtx
				_ = finish
			})
			if reads > 1 {
				return nil, nil
			}
			return []RunScope{{TenantID: tenant, SessionID: session, AttemptID: "1", RunGeneration: 1}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	select {
	case <-oldCtx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the pre-latch same-session run was not cancelled")
	}
	var newCtx context.Context
	select {
	case newCtx = <-newReady:
	case <-time.After(2 * time.Second):
		t.Fatal("the post-latch same-session run was not started")
	}
	if newCtx.Err() != nil {
		t.Fatal("the post-latch same-session run was cancelled by the sweep")
	}
}

func TestDeskEventSupervisorSnapshotFailureRecovers(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	ctx := cuTestContext(tenant, session, "run-1")
	if stop, release := controller.BeginCall(ctx, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		defer release()
	}
	reads := 0
	firstFailure := make(chan struct{})
	var once sync.Once
	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	stopSeen := make(chan CUStop, 2)
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnStop: func(_ context.Context, stop CUStop, _ []RunScope, _ []CUCancelOutcome) {
			stopSeen <- stop
		},
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			switch reads {
			case 1:
				once.Do(func() { close(firstFailure) })
				return nil, errors.New("store unavailable")
			case 2:
				return []RunScope{{TenantID: tenant, SessionID: session}}, nil
			default:
				return nil, nil
			}
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitChan(t, firstFailure, "first snapshot failure")
	waitChan(t, canceller.done, "known cancellation during snapshot failure")
	select {
	case <-stopSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("audit was not emitted when the snapshot failed")
	}
	if stop, release := controller.BeginCall(ctx, "task-during-failure", false); stop == nil {
		t.Fatal("act was allowed while the snapshot was failing")
	} else {
		release()
	}
	newScope := RunScope{TenantID: tenant, SessionID: uuid.New(), RunID: "new-run"}
	controller.RunStarted(newScope)
	deadline := time.Now().Add(2 * time.Second)
	recovered := false
	for time.Now().Before(deadline) {
		if stop, release := controller.BeginCall(WithRunScope(context.Background(), newScope), "task", false); stop == nil {
			release()
			recovered = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !recovered {
		t.Fatal("act stayed closed after the snapshot recovered")
	}
	time.Sleep(100 * time.Millisecond)
	select {
	case <-stopSeen:
		t.Fatal("audit was duplicated after recovery")
	default:
	}
}

func TestDeskEventSupervisorLineageFailureKeepsGate(t *testing.T) {
	tenant := uuid.New()
	captainSession := uuid.New()
	memberSession := uuid.New()
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(cuTestContext(tenant, memberSession, "member-run"), "task-member", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	reads := 0
	lineage := &flakyLineage{failures: 3, failed: make(chan struct{}), parent: captainSession, child: memberSession}
	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PendingRuns: func(context.Context) ([]RunScope, error) {
			reads++
			if reads > 4 {
				return nil, nil
			}
			return []RunScope{
				{TenantID: tenant, SessionID: captainSession},
				{TenantID: tenant, SessionID: memberSession},
			}, nil
		},
		Lineage: lineage,
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitChan(t, lineage.failed, "lineage failure")
	// Known in-memory CU scopes are cancelled immediately even though the
	// lineage read failed. The gate stays closed until the retry succeeds.
	waitChan(t, canceller.done, "known member cancel during lineage failure")
	if _, sessions := canceller.snapshot(); len(sessions) == 0 || sessions[0] != memberSession {
		t.Fatalf("known member was not cancelled on lineage failure: %+v", sessions)
	}
	newScope := RunScope{TenantID: tenant, SessionID: uuid.New(), RunID: "new-run"}
	controller.RunStarted(newScope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), newScope), "task", false); stop == nil {
		t.Fatal("act was allowed after a lineage failure")
	} else {
		release()
	}
	waitChan(t, canceller.done, "captain cancel")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if stop, release := controller.BeginCall(WithRunScope(context.Background(), newScope), "task", false); stop == nil {
			release()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("act stayed closed after lineage recovered")
}

// parentLinkReader is a kernel.Reader whose sole event carries the durable
// sub-agent parent link.
type parentLinkReader struct {
	events []kernel.Event
	err    error
}

func (r parentLinkReader) LoadEvents(context.Context, kernel.Scope, int64, int) ([]kernel.Event, error) {
	return r.events, r.err
}

func (parentLinkReader) UnresolvedToolCalls(context.Context, kernel.Scope) ([]kernel.ToolCallRef, error) {
	return nil, nil
}

func (parentLinkReader) TaskLedgerSeq(context.Context, kernel.Scope, int64) (int64, error) {
	return 0, nil
}

func TestDurableParentSession(t *testing.T) {
	tenant := uuid.New()
	parent := uuid.New()
	child := uuid.New()
	payload := []byte(`{"subagent":{"parentSessionId":"` + parent.String() + `","agent":"captain"}}`)
	reader := parentLinkReader{events: []kernel.Event{{Seq: 1, Kind: kernel.KindUserMessage, Payload: payload}}}
	got, ok, err := DurableParentSession(context.Background(), reader, tenant, child)
	if err != nil || !ok || got != parent {
		t.Fatalf("parent = %s ok=%v err=%v", got, ok, err)
	}
	if _, _, err := DurableParentSession(context.Background(), parentLinkReader{err: errors.New("read failed")}, tenant, child); err == nil {
		t.Fatal("a read error was ignored")
	}
	if _, ok, err := DurableParentSession(context.Background(), parentLinkReader{}, tenant, child); err != nil || ok {
		t.Fatalf("no link = ok=%v err=%v", ok, err)
	}
}

func TestDeskEventSupervisorEmptyKnownDoesNotCancelOtherTenant(t *testing.T) {
	servingTenant := uuid.New()
	otherTenant := uuid.New()
	otherSession := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished
	_, finish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: otherTenant, SessionID: otherSession}, "other-run")
	defer finish("cancelled")

	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control, Subagents: canceller,
		TenantID: servingTenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	time.Sleep(100 * time.Millisecond)
	if calls, _ := canceller.snapshot(); len(calls) != 0 {
		t.Fatalf("another tenant was cancelled: %+v", calls)
	}
}

func TestDeskEventSupervisorResetsStopEpochOnNewStreamSession(t *testing.T) {
	controller := NewCUStopController()
	source := newFakeDeskEventSource()
	stopSeen := make(chan CUStop, 4)
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnStop: func(_ context.Context, stop CUStop, _ []RunScope, _ []CUCancelOutcome) { stopSeen <- stop },
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")

	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	select {
	case <-stopSeen:
	case <-time.After(3 * time.Second):
		t.Fatal("first epoch 1 stop was not processed")
	}
	// Desk restarts: a fresh stream session with resume=false resets the epoch.
	source.send(deskcu.Event{Type: deskcu.EventHello, Resume: false, SessionID: "sess_new", ContractVersion: deskcu.ContractVersion, ServerVersion: "0.1.0"})
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	select {
	case <-stopSeen:
	case <-time.After(3 * time.Second):
		t.Fatal("epoch 1 after a Desk restart was suppressed as a replay")
	}
	if supervisor.Status().Stops < 2 {
		t.Fatalf("status = %+v", supervisor.Status())
	}
}

func TestDeskEventSupervisorDoesNotCancelUnrelatedSameTenantRun(t *testing.T) {
	tenant := uuid.New()
	cuSession := uuid.New()
	unrelatedSession := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	control.OnRunFinish = controller.RunFinished
	cuCtx, cuFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: cuSession}, "cu-run")
	defer cuFinish("cancelled")
	_, unrelatedFinish := control.BeginRun(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: unrelatedSession}, "unrelated-run")
	defer unrelatedFinish("cancelled")
	if stop, release := controller.BeginCall(cuCtx, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}

	source := newFakeDeskEventSource()
	canceller := newFakeSubtreeCanceller()
	pendingReads := 0
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{
		Source: source, Controller: controller, Control: control, Subagents: canceller,
		TenantID: tenant,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		// Only the CU session is in the durable pre-stop snapshot.
		PendingRuns: func(context.Context) ([]RunScope, error) {
			pendingReads++
			if pendingReads > 1 {
				return nil, nil
			}
			return []RunScope{{TenantID: tenant, SessionID: cuSession}}, nil
		},
	})
	supervisor.Start(context.Background())
	defer supervisor.Close()
	waitChan(t, source.started, "stream start")
	source.send(deskcu.Event{Type: deskcu.EventStop, Reason: "user", Epoch: 1})
	waitChan(t, canceller.done, "cu cancel")
	calls, sessions := canceller.snapshot()
	if len(calls) != 1 || sessions[0] != cuSession {
		t.Fatalf("calls=%+v sessions=%+v, want only the CU session", calls, sessions)
	}
}

func TestEnrichTargetAdoptsPreLatchLocalAttempt(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	control := NewRunControl(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controller := NewCUStopController()
	control.OnRunStart = controller.RunStarted
	_, finish := control.BeginRun(context.Background(), kernel.Scope{TenantID: tenant, SessionID: session}, "pre")
	defer finish("cancelled")
	supervisor := NewDeskEventSupervisor(DeskEventSupervisorOptions{Controller: controller, Control: control})
	sweepID, _ := controller.BeginSweepForTenant(CUStop{Code: CUStopStopped}, false, tenant)
	target := &sweepTarget{scope: RunScope{TenantID: tenant, SessionID: session, AttemptID: "1", RunGeneration: 1}}
	supervisor.enrichTarget(target, controller.SweepGeneration(sweepID))
	if target.scope.RunID != "pre" || target.scope.SkipCancel || target.scope.DurableOnly {
		t.Fatalf("target = %+v", target.scope)
	}
}
