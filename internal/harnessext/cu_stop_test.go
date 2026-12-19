package harnessext

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/agentcore"
)

func cuTestContext(tenantID, sessionID uuid.UUID, runID string) context.Context {
	return WithRunScope(context.Background(), RunScope{
		TenantID: tenantID, SessionID: sessionID, RunID: runID,
	})
}

func TestCUStopControllerBeginAndLatch(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	ctx := cuTestContext(tenant, session, "run-1")
	controller := NewCUStopController()

	stop, release := controller.BeginCall(ctx, "task-1/app", false)
	if stop != nil {
		t.Fatalf("unexpected stop before takeover: %+v", stop)
	}
	if controller.ActiveCalls() != 1 || controller.KnownSessions() != 1 {
		t.Fatalf("active=%d known=%d", controller.ActiveCalls(), controller.KnownSessions())
	}

	scopes := controller.MarkStopped(CUStop{
		Code: CUStopUserTakeover, Reason: "user_input", Scope: "window",
		WindowID: int64Ptr(42),
	})
	if len(scopes) != 1 || scopes[0].TenantID != tenant || scopes[0].SessionID != session {
		t.Fatalf("scopes = %+v", scopes)
	}

	latched, _ := controller.BeginCall(ctx, "task-1/app", false)
	if latched == nil {
		t.Fatal("a call after takeover was not stopped")
	}
	if latched.Code != CUStopUserTakeover || latched.Reason != "user_input" || latched.Provider != "desk" {
		t.Fatalf("stop = %+v", latched)
	}
	if latched.WindowID == nil || *latched.WindowID != 42 || latched.TaskID != "task-1/app" {
		t.Fatalf("stop fields = %+v", latched)
	}
	if latched.Message == "" {
		t.Fatal("stop has no readable message")
	}
	if checked := controller.Check(ctx); checked == nil || checked.Code != CUStopUserTakeover {
		t.Fatalf("check = %+v", checked)
	}

	release()
	if controller.ActiveCalls() != 0 {
		t.Fatalf("active = %d after release", controller.ActiveCalls())
	}
}

func TestCUStopControllerNewSessionIsNotLatched(t *testing.T) {
	tenant := uuid.New()
	stoppedSession := uuid.New()
	newSession := uuid.New()
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(cuTestContext(tenant, stoppedSession, "run-1"), "task-old", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	controller.MarkStopped(CUStop{Code: CUStopStopped, Reason: "policy", Epoch: 4})
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: newSession, RunID: "run-2"})

	if stop, release := controller.BeginCall(cuTestContext(tenant, newSession, "run-2"), "task-new", false); stop != nil {
		t.Fatalf("a new session inherited the old stop: %+v", stop)
	} else {
		release()
	}
	if checked := controller.Check(cuTestContext(tenant, newSession, "run-2")); checked != nil {
		t.Fatalf("new session check = %+v", checked)
	}
}

func TestCUStopControllerWithoutRunScopeIsUntracked(t *testing.T) {
	controller := NewCUStopController()
	if stop, release := controller.BeginCall(context.Background(), "task", false); stop != nil {
		t.Fatalf("stop = %+v", stop)
	} else {
		release()
	}
	if controller.KnownSessions() != 0 {
		t.Fatalf("known = %d", controller.KnownSessions())
	}
	if checked := controller.Check(context.Background()); checked != nil {
		t.Fatalf("check = %+v", checked)
	}
}

func TestCUStopControllerClearSession(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	ctx := cuTestContext(tenant, session, "run")
	controller := NewCUStopController()
	_, release := controller.BeginCall(ctx, "task", false)
	release()
	controller.MarkStopped(CUStop{Code: CUStopStopped})
	if controller.Check(ctx) == nil {
		t.Fatal("latch missing")
	}
	controller.ClearSession(tenant, session)
	if controller.KnownSessions() != 0 {
		t.Fatalf("known = %d after clear", controller.KnownSessions())
	}
	newCtx := cuTestContext(tenant, session, "run-new")
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "run-new"})
	if checked := controller.Check(newCtx); checked != nil {
		t.Fatalf("latch survived clear: %+v", checked)
	}
}

func TestCUStopControllerConcurrentBeginAndStop(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	ctx := cuTestContext(tenant, session, "run")
	// Register the session before the race: MarkStopped only affects sessions
	// Keel already knows about (a brand-new session is a new task).
	if stop, release := controller.BeginCall(ctx, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}

	const callers = 32
	var wait sync.WaitGroup
	wait.Add(callers)
	start := make(chan struct{})
	results := make(chan *CUStop, callers)
	for index := 0; index < callers; index++ {
		go func() {
			defer wait.Done()
			<-start
			stop, release := controller.BeginCall(ctx, "task", false)
			if release != nil {
				defer release()
			}
			results <- stop
		}()
	}
	close(start)
	controller.MarkStopped(CUStop{Code: CUStopStopped, Epoch: 1})
	wait.Wait()
	close(results)

	// Every caller either got the stop or started before it (and is therefore
	// cancelable). After MarkStopped, a new call must always be stopped.
	if stop, release := controller.BeginCall(ctx, "task", false); stop == nil {
		t.Fatalf("call after MarkStopped was allowed")
	} else {
		release()
	}
}

func TestStoppedToolResultIsTypedAndReadable(t *testing.T) {
	windowID := int64(99)
	result := stoppedToolResult("call-1", CUStop{
		Code: CUStopUserTakeover, Reason: "user_input", Provider: "desk",
		Scope: "window", WindowID: &windowID, Epoch: 3, TaskID: "task-1/app",
		Message: "Desk user took over; task stopped, no further input",
	})
	if result.IsError == nil || !*result.IsError {
		t.Fatal("stopped result is not an error result")
	}
	if len(result.Content) == 0 {
		t.Fatal("stopped result has no content")
	}
	var envelope struct {
		OK          bool   `json:"ok"`
		Code        string `json:"code"`
		Message     string `json:"message"`
		Retryable   bool   `json:"retryable"`
		Disposition struct {
			Delivery string `json:"delivery"`
			Retry    string `json:"retry"`
		} `json:"disposition"`
		Detail struct {
			Keel struct {
				Stop CUStop `json:"stop"`
			} `json:"keel"`
		} `json:"detail"`
	}
	if err := json.Unmarshal([]byte(result.Content[0].(agentcore.TextContent).Text), &envelope); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if envelope.OK || envelope.Code != "E_STOPPED" || envelope.Retryable {
		t.Fatalf("envelope = %+v", envelope)
	}
	if envelope.Disposition.Delivery != "not_delivered" || envelope.Disposition.Retry != "unsafe" {
		t.Fatalf("disposition = %+v", envelope.Disposition)
	}
	stop := envelope.Detail.Keel.Stop
	if stop.Code != CUStopUserTakeover || stop.Reason != "user_input" || stop.Provider != "desk" ||
		stop.Epoch != 3 || stop.TaskID != "task-1/app" || stop.WindowID == nil || *stop.WindowID != 99 {
		t.Fatalf("stop detail = %+v", stop)
	}
	if strings.Contains(string(result.Content[0].(agentcore.TextContent).Text), "secret") {
		t.Fatal("stopped result leaked a secret")
	}
}

func TestCUStopControllerEvictsInactiveSessions(t *testing.T) {
	controller := NewCUStopController()
	controller.max = 2
	tenant := uuid.New()
	for index := 0; index < 3; index++ {
		session := uuid.New()
		_, release := controller.BeginCall(cuTestContext(tenant, session, "run"), "task", false)
		release()
	}
	if known := controller.KnownSessions(); known != 2 {
		t.Fatalf("known = %d, want eviction to the bound", known)
	}
}

func int64Ptr(value int64) *int64 { return &value }

func TestCUStopControllerFirstCallRaceIsBlocked(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	ctx := cuTestContext(tenant, session, "run-race")
	controller := NewCUStopController()
	// The run starts, but its first CU call has not arrived yet.
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "run-race"})
	controller.MarkStopped(CUStop{Code: CUStopUserTakeover, Reason: "user_input"})

	stop, release := controller.BeginCall(ctx, "task-race", false)
	if stop == nil {
		t.Fatal("a first call racing the takeover was allowed")
	}
	release()
	if stop.Code != CUStopUserTakeover {
		t.Fatalf("stop = %+v", stop)
	}
}

func TestCUStopControllerNewRunRotatesLatch(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	oldCtx := cuTestContext(tenant, session, "run-old")
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "run-old"})
	if stop, release := controller.BeginCall(oldCtx, "task-old", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		release()
	}
	controller.MarkStopped(CUStop{Code: CUStopStopped, Reason: "user", Epoch: 1})
	if stop, release := controller.BeginCall(oldCtx, "task-old", false); stop == nil {
		t.Fatal("the stopped run was allowed")
	} else {
		release()
	}

	// A new run in the same session is a new task: it rotates the latch.
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "run-new"})
	newCtx := cuTestContext(tenant, session, "run-new")
	if stop, release := controller.BeginCall(newCtx, "task-new", false); stop != nil {
		t.Fatalf("a new run was still stopped: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerObservePassesLatch(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	ctx := cuTestContext(tenant, session, "run-1")
	controller := NewCUStopController()
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "run-1"})
	controller.MarkStopped(CUStop{Code: CUStopStopped, Reason: "user"})

	if stop, release := controller.BeginCall(ctx, "task-1", true); stop != nil {
		t.Fatalf("read-only observe was stopped: %+v", stop)
	} else {
		release()
	}
	if stop, release := controller.BeginCall(ctx, "task-1", false); stop == nil {
		t.Fatal("act passed the latch")
	} else {
		release()
	}
	if controller.ActiveCalls() != 0 {
		t.Fatalf("active = %d", controller.ActiveCalls())
	}
}

func TestCUStopControllerUnstableGate(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "run-gap"})
	controller.MarkUnstable(CUStop{Code: CUStopStopped, Reason: "event_gap"})

	ctx := cuTestContext(tenant, session, "run-gap")
	if stop, release := controller.BeginCall(ctx, "task", true); stop != nil {
		t.Fatalf("observe during gap was stopped: %+v", stop)
	} else {
		release()
	}
	if stop, release := controller.BeginCall(ctx, "task", false); stop == nil {
		t.Fatal("act during gap was allowed")
	} else {
		release()
	}

	controller.MarkStable()
	// The run that began before the gap is still stale.
	if stop, release := controller.BeginCall(ctx, "task", false); stop == nil {
		t.Fatal("a pre-gap run resumed after MarkStable")
	} else {
		release()
	}
	// A new run after the verified re-subscribe is a new task.
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "run-after-gap"})
	newCtx := cuTestContext(tenant, session, "run-after-gap")
	if stop, release := controller.BeginCall(newCtx, "task", false); stop != nil {
		t.Fatalf("new run after stable was blocked: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerStrictCapacity(t *testing.T) {
	controller := NewCUStopController()
	controller.max = 1
	tenant := uuid.New()
	first := uuid.New()
	second := uuid.New()
	ctxFirst := cuTestContext(tenant, first, "run-1")
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: first, RunID: "run-1"})
	if stop, release := controller.BeginCall(ctxFirst, "task", false); stop != nil {
		t.Fatalf("unexpected stop: %+v", stop)
	} else {
		defer release()
	}

	ctxSecond := cuTestContext(tenant, second, "run-2")
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: second, RunID: "run-2"})
	stop, release := controller.BeginCall(ctxSecond, "task", false)
	if stop == nil || stop.Reason != "activity_registry_full" {
		t.Fatalf("capacity stop = %+v", stop)
	}
	release()
	if controller.KnownSessions() != 1 {
		t.Fatalf("known = %d, must stay bounded", controller.KnownSessions())
	}
	// Observation may proceed untracked when the bound is full.
	if stop, release := controller.BeginCall(ctxSecond, "task", true); stop != nil {
		t.Fatalf("observe at capacity = %+v", stop)
	} else {
		release()
	}
}

func TestCUStopGateBlocksActAllowsObserve(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	ctx := cuTestContext(tenant, session, "run-1")
	controller := NewCUStopController()
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "run-1"})
	controller.MarkStopped(CUStop{Code: CUStopUserTakeover, Reason: "user_input"})

	actArgs := json.RawMessage(`{"command":{"name":"act.vision.click","task_id":"task-1/app"}}`)
	result, blocked, release := applyCUStopGate(ctx, controller, actArgs, "call-act")
	if !blocked {
		t.Fatal("act was not blocked by the stop gate")
	}
	release()
	if result.IsError == nil || !*result.IsError {
		t.Fatal("blocked act is not an error result")
	}
	if !strings.Contains(result.Content[0].(agentcore.TextContent).Text, "E_STOPPED") {
		t.Fatal("blocked act has no E_STOPPED envelope")
	}

	observeArgs := json.RawMessage(`{"command":{"name":"observe.capture","task_id":"task-1/app"}}`)
	_, blocked, release = applyCUStopGate(ctx, controller, observeArgs, "call-observe")
	if blocked {
		t.Fatal("observe was blocked by the stop gate")
	}
	release()
	if controller.ActiveCalls() != 0 {
		t.Fatalf("active = %d", controller.ActiveCalls())
	}
}

func TestCUStopControllerDefiniteStopGatesUnscopedAct(t *testing.T) {
	controller := NewCUStopController()
	controller.MarkStopped(CUStop{Code: CUStopUserTakeover, Reason: "user_input"})
	if stop, release := controller.BeginCall(context.Background(), "task", false); stop == nil {
		t.Fatal("unscoped act was allowed after a definite stop")
	} else {
		release()
	}
	if stop, release := controller.BeginCall(context.Background(), "task", true); stop != nil {
		t.Fatalf("unscoped observe was blocked: %+v", stop)
	} else {
		release()
	}

	// A genuinely new run clears the deployment gate; Desk remains the final
	// ownership gate for the new task.
	scope := RunScope{TenantID: uuid.New(), SessionID: uuid.New(), RunID: "new-run"}
	controller.RunStarted(scope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), scope), "task", false); stop != nil {
		t.Fatalf("new run after stop was blocked: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerEvictKeepsActiveRunGeneration(t *testing.T) {
	controller := NewCUStopController()
	controller.maxRuns = 1
	tenant := uuid.New()
	oldSession := uuid.New()
	newSession := uuid.New()
	oldScope := RunScope{TenantID: tenant, SessionID: oldSession, RunID: "old-run"}
	newScope := RunScope{TenantID: tenant, SessionID: newSession, RunID: "new-run"}
	controller.RunStarted(oldScope)
	controller.MarkStopped(CUStop{Code: CUStopStopped, Reason: "user"})
	// Both runs are active registrations; the cap must not evict the old run's
	// generation, or its first call could slip through.
	controller.RunStarted(newScope)
	stop, release := controller.BeginCall(WithRunScope(context.Background(), oldScope), "task", false)
	if stop == nil {
		t.Fatal("the pre-stop active run generation was evicted")
	}
	release()
}

func TestCUStopControllerSweepGatesThenReleasesNewTask(t *testing.T) {
	tenant := uuid.New()
	preSession := uuid.New()
	newSession := uuid.New()
	controller := NewCUStopController()
	controller.MarkStoppedWithScopes(
		CUStop{Code: CUStopStopped, Reason: "user"},
		[]RunScope{{TenantID: tenant, SessionID: preSession}},
	)

	// While the sweep is pending, every act in the tenant is gated.
	newScope := RunScope{TenantID: tenant, SessionID: newSession, RunID: "new-run"}
	controller.RunStarted(newScope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), newScope), "task", false); stop == nil {
		t.Fatal("a new session during the pending sweep was allowed")
	} else {
		release()
	}
	preScope := RunScope{TenantID: tenant, SessionID: preSession, RunID: "pre-run"}
	controller.RunStarted(preScope)
	ctxPre := WithRunScope(context.Background(), preScope)
	if stop, release := controller.BeginCall(ctxPre, "task", false); stop == nil {
		t.Fatal("a pre-stop queued root was allowed during the sweep")
	} else {
		release()
	}

	// The durable cancel confirmed the pre-stop row terminal: the pause is
	// released and a genuinely new task in the same session can act.
	controller.CompleteSweep(controller.LastSweepID(), []CUCancelOutcome{{
		TenantID: tenant, SessionID: preSession, Status: "settled",
	}})
	afterScope := RunScope{TenantID: tenant, SessionID: preSession, RunID: "after-sweep"}
	controller.RunStarted(afterScope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), afterScope), "task", false); stop != nil {
		t.Fatalf("a new task after sweep success was blocked: %+v", stop)
	} else {
		release()
	}
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), newScope), "task", false); stop != nil {
		t.Fatalf("a new session after sweep success was blocked: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerFailedSweepKeepsGate(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	controller.MarkStoppedWithScopes(
		CUStop{Code: CUStopStopped, Reason: "user"},
		[]RunScope{{TenantID: tenant, SessionID: session}},
	)
	sweepID := controller.LastSweepID()
	controller.CompleteSweep(sweepID, []CUCancelOutcome{{
		TenantID: tenant, SessionID: session, Status: "idle",
		FailedIDs: []string{session.String()},
	}})
	scope := RunScope{TenantID: tenant, SessionID: session, RunID: "late-run"}
	controller.RunStarted(scope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), scope), "task", false); stop == nil {
		t.Fatal("a failed sweep released the gate")
	} else {
		release()
	}

	// RunFinished must not release an unstarted/uncancelled pre-stop root.
	controller.RunFinished(scope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), scope), "task", false); stop == nil {
		t.Fatal("RunFinished released the sweep gate")
	} else {
		release()
	}

	// A later confirmation (cancelling -> settled) releases it.
	controller.CompleteSweep(sweepID, []CUCancelOutcome{{
		TenantID: tenant, SessionID: session, Status: "settled",
	}})
	newScope := RunScope{TenantID: tenant, SessionID: session, RunID: "new-run"}
	controller.RunStarted(newScope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), newScope), "task", false); stop != nil {
		t.Fatalf("a confirmed terminal sweep still blocked a new run: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerMarkStableKeepsSweepGate(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	controller.MarkUnstableWithScopes(
		CUStop{Code: CUStopStopped, Reason: "event_gap"},
		[]RunScope{{TenantID: tenant, SessionID: session}},
	)
	// A verified hello clears the gap gate but not the pending cancellation
	// gate; only a successful sweep confirmation releases it.
	controller.MarkStable()
	scope := RunScope{TenantID: tenant, SessionID: session, RunID: "pre-root"}
	controller.RunStarted(scope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), scope), "task", false); stop == nil {
		t.Fatal("MarkStable released the pending sweep gate")
	} else {
		release()
	}
	controller.CompleteSweep(controller.LastSweepID(), []CUCancelOutcome{{
		TenantID: tenant, SessionID: session, Status: "settled",
	}})
	newScope := RunScope{TenantID: tenant, SessionID: session, RunID: "new-root"}
	controller.RunStarted(newScope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), newScope), "task", false); stop != nil {
		t.Fatalf("a new run after the sweep confirmation was blocked: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerCompleteSweepFailClosed(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	for _, outcome := range [][]CUCancelOutcome{
		nil,
		{},
		{{TenantID: tenant, SessionID: session, Status: "cancelling"}},
		{{TenantID: tenant, SessionID: session, Status: "cancelled", FailedIDs: []string{session.String()}}},
		{{TenantID: tenant, SessionID: session, Status: "cancelled", Error: "boom"}},
	} {
		controller := NewCUStopController()
		controller.MarkStoppedWithScopes(
			CUStop{Code: CUStopStopped, Reason: "user"},
			[]RunScope{{TenantID: tenant, SessionID: session, RunID: "snapshot-token"}},
		)
		controller.CompleteSweep(controller.LastSweepID(), outcome)
		scope := RunScope{TenantID: tenant, SessionID: session, RunID: "root"}
		controller.RunStarted(scope)
		if stop, release := controller.BeginCall(WithRunScope(context.Background(), scope), "task", false); stop == nil {
			t.Fatalf("outcome %+v released the quarantine", outcome)
			release()
		} else {
			release()
		}
	}
}

func TestCUStopControllerOverlappingSweepsAreIsolated(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	controller.MarkStoppedWithScopes(
		CUStop{Code: CUStopUserTakeover, Reason: "user_input"},
		[]RunScope{{TenantID: tenant, SessionID: session, RunID: "token-1"}},
	)
	takeoverSweep := controller.LastSweepID()
	controller.MarkStoppedWithScopes(
		CUStop{Code: CUStopStopped, Reason: "user"},
		[]RunScope{{TenantID: tenant, SessionID: session, RunID: "token-2"}},
	)
	stopSweep := controller.LastSweepID()

	// Complete only the takeover sweep; the stop sweep's pre-stop root is still
	// quarantined.
	controller.CompleteSweep(takeoverSweep, []CUCancelOutcome{{
		TenantID: tenant, SessionID: session, Status: "cancelled", Cancelled: true,
	}})
	firstNew := RunScope{TenantID: tenant, SessionID: session, RunID: "first-new"}
	controller.RunStarted(firstNew)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), firstNew), "task", false); stop == nil {
		t.Fatal("completing one sweep released another sweep's quarantine")
	} else {
		release()
	}

	controller.CompleteSweep(stopSweep, []CUCancelOutcome{{
		TenantID: tenant, SessionID: session, Status: "cancelled", Cancelled: true,
	}})
	secondNew := RunScope{TenantID: tenant, SessionID: session, RunID: "second-new"}
	controller.RunStarted(secondNew)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), secondNew), "task", false); stop != nil {
		t.Fatalf("a new run after both sweeps was blocked: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerTenantScopedGate(t *testing.T) {
	tenantA := uuid.New()
	tenantB := uuid.New()
	sessionA := uuid.New()
	sessionB := uuid.New()
	controller := NewCUStopController()
	sweepID, _ := controller.BeginSweepForTenant(CUStop{Code: CUStopStopped, Reason: "user"}, false, tenantA)
	// Tenant A's pending sweep does not block tenant B's scoped act.
	if stop, release := controller.BeginCall(cuTestContext(tenantB, sessionB, "b-run"), "task", false); stop != nil {
		t.Fatalf("tenant B was blocked by tenant A's sweep: %+v", stop)
	} else {
		release()
	}
	if stop, release := controller.BeginCall(cuTestContext(tenantA, sessionA, "a-run"), "task", false); stop == nil {
		t.Fatal("tenant A act passed its pending sweep")
	} else {
		release()
	}
	controller.CompleteSweep(sweepID, nil)
	newScope := RunScope{TenantID: tenantA, SessionID: uuid.New(), RunID: "a-new"}
	controller.RunStarted(newScope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), newScope), "task", false); stop != nil {
		t.Fatalf("tenant A stayed blocked after sweep completion: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerPartialSweepKeepsGate(t *testing.T) {
	tenant := uuid.New()
	first := uuid.New()
	second := uuid.New()
	controller := NewCUStopController()
	controller.MarkStoppedWithScopes(
		CUStop{Code: CUStopStopped, Reason: "user"},
		[]RunScope{{TenantID: tenant, SessionID: first}, {TenantID: tenant, SessionID: second}},
	)
	sweepID := controller.LastSweepID()
	controller.CompleteSweep(sweepID, []CUCancelOutcome{{
		TenantID: tenant, SessionID: first, Status: "settled",
	}})
	scope := RunScope{TenantID: tenant, SessionID: second, RunID: "second-run"}
	controller.RunStarted(scope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), scope), "task", false); stop == nil {
		t.Fatal("a partial sweep released the gate")
	} else {
		release()
	}
	controller.CompleteSweep(sweepID, []CUCancelOutcome{
		{TenantID: tenant, SessionID: first, Status: "settled"},
		{TenantID: tenant, SessionID: second, Status: "settled"},
	})
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), scope), "task", false); stop != nil {
		t.Fatalf("a fully confirmed sweep stayed blocked: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerCheckDuringSweep(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	controller.MarkStoppedWithScopes(
		CUStop{Code: CUStopStopped, Reason: "user"},
		[]RunScope{{TenantID: tenant, SessionID: session}},
	)
	scope := RunScope{TenantID: tenant, SessionID: session, RunID: "check-run"}
	controller.RunStarted(scope)
	if checked := controller.Check(WithRunScope(context.Background(), scope)); checked == nil {
		t.Fatal("Check passed a pending sweep")
	}
	controller.CompleteSweep(controller.LastSweepID(), []CUCancelOutcome{{
		TenantID: tenant, SessionID: session, Status: "settled",
	}})
	if checked := controller.Check(WithRunScope(context.Background(), scope)); checked != nil {
		t.Fatalf("Check = %+v after sweep completion", checked)
	}
}

func TestCUStopControllerTenantStopBlocksUnscoped(t *testing.T) {
	tenant := uuid.New()
	controller := NewCUStopController()
	sweepID, _ := controller.BeginSweepForTenant(CUStop{Code: CUStopStopped, Reason: "user"}, false, tenant)
	controller.CompleteSweep(sweepID, nil) // release pause, keep tenant stop
	if stop, release := controller.BeginCall(context.Background(), "task", false); stop == nil {
		t.Fatal("unscoped act bypassed a tenant stop")
	} else {
		release()
	}
	if checked := controller.Check(context.Background()); checked == nil {
		t.Fatal("unscoped Check bypassed a tenant stop")
	}
	if stop, release := controller.BeginCall(context.Background(), "task", true); stop != nil {
		t.Fatalf("unscoped observe was blocked: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerTenantGapBlocksUnscoped(t *testing.T) {
	tenant := uuid.New()
	controller := NewCUStopController()
	sweepID, _ := controller.BeginSweepForTenant(CUStop{Code: CUStopStopped, Reason: "event_gap"}, true, tenant)
	controller.CompleteSweep(sweepID, nil) // release pause, keep tenant gap
	if stop, release := controller.BeginCall(context.Background(), "task", false); stop == nil {
		t.Fatal("unscoped act bypassed a tenant gap")
	} else {
		release()
	}
	if checked := controller.Check(context.Background()); checked == nil {
		t.Fatal("unscoped Check bypassed a tenant gap")
	}
	controller.MarkStable()
	if stop, release := controller.BeginCall(context.Background(), "task", false); stop != nil {
		t.Fatalf("unscoped act stayed blocked after MarkStable: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerAutomaticRunDoesNotRotateLatch(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "old"})
	controller.MarkStopped(CUStop{Code: CUStopStopped, Reason: "user"})
	// An automatic retry/requeue/takeover is the same task: it must not clear
	// the latch.
	autoScope := RunScope{TenantID: tenant, SessionID: session, RunID: "auto-retry", Automatic: true}
	controller.RunStarted(autoScope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), autoScope), "task", false); stop == nil {
		t.Fatal("an automatic retry rotated the stop latch")
	} else {
		release()
	}
	// A genuinely new user task rotates it.
	newScope := RunScope{TenantID: tenant, SessionID: session, RunID: "new-task"}
	controller.RunStarted(newScope)
	if stop, release := controller.BeginCall(WithRunScope(context.Background(), newScope), "task", false); stop != nil {
		t.Fatalf("a new task was still blocked: %+v", stop)
	} else {
		release()
	}
}

func TestCUStopControllerStrictRunCapacity(t *testing.T) {
	controller := NewCUStopController()
	controller.maxRuns = 1
	tenant := uuid.New()
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: uuid.New(), RunID: "first"})
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: uuid.New(), RunID: "second"})
	if len(controller.runs) != 1 {
		t.Fatalf("tracked runs = %d, want the strict cap", len(controller.runs))
	}
}

func TestCUStopControllerCheckNewRunRotation(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	controller := NewCUStopController()
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "old"})
	controller.MarkStopped(CUStop{Code: CUStopStopped, Reason: "user"})
	if checked := controller.Check(cuTestContext(tenant, session, "old")); checked == nil {
		t.Fatal("old run check passed the latch")
	}
	controller.RunStarted(RunScope{TenantID: tenant, SessionID: session, RunID: "new"})
	if checked := controller.Check(cuTestContext(tenant, session, "new")); checked != nil {
		t.Fatalf("new run check = %+v", checked)
	}
}
