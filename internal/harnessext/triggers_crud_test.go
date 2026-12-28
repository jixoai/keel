package harnessext

// Dynamic trigger CRUD semantics (change keel-trigger-crud). These tests pin the
// engine half: unregister/update/delete replace a live registration atomically,
// a rejected replacement leaves the old one serving, ownership and tenant are
// the authorization facts, and Close never deadlocks with a concurrent write.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

const crudOwner = "api"

// crudEngine builds an engine with the package's fake Bot/ownership seams.
func crudEngine(t *testing.T, starter turnStarter) (*TriggerEngine, *fakeTriggerBot, *recordingTriggerOwner) {
	t.Helper()
	bots := &fakeTriggerBot{botID: "bot-a", account: uuid.New()}
	owner := &recordingTriggerOwner{}
	engine := NewTriggerEngine(TriggerEngineOptions{
		Starter: starter, Logger: testLogger(), Bots: bots, Ownership: owner,
	})
	t.Cleanup(engine.Close)
	return engine, bots, owner
}

func waitForTriggerCondition(t *testing.T, timeout time.Duration, condition func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", message)
}

func TestTriggerUnregisterIsIdempotentAndStopsScheduling(t *testing.T) {
	starter := &countingStarter{}
	engine, _, _ := crudEngine(t, starter)
	tenant := uuid.New()
	registered, err := engine.Register(TriggerSpec{
		ID: "crud.stop", Kind: TriggerInterval, Schedule: "1s", BotID: "bot-a",
		Prompt: "tick", TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForTriggerCondition(t, 3*time.Second, func() bool { return starter.count() >= 1 }, "first scheduled fire")
	if !engine.Unregister("crud.stop") {
		t.Fatal("Unregister reported the live trigger as absent")
	}
	// Idempotent: a second call is false, not a panic and not an error.
	if engine.Unregister("crud.stop") {
		t.Fatal("second Unregister reported success")
	}
	if _, found := engine.Get("crud.stop"); found {
		t.Fatal("unregistered trigger is still listed")
	}
	frozen := starter.count()
	time.Sleep(1200 * time.Millisecond)
	if starter.count() != frozen {
		t.Fatalf("scheduler kept firing after Unregister: %d -> %d", frozen, starter.count())
	}
	// The returned remove function is also idempotent after Unregister.
	registered()
}

func TestTriggerDeleteHonorsOwnerAndTenant(t *testing.T) {
	starter := &countingStarter{}
	engine, _, _ := crudEngine(t, starter)
	tenant := uuid.New()
	other := uuid.New()
	if _, err := engine.Register(TriggerSpec{
		ID: "crud.api", Kind: TriggerWebhook, BotID: "bot-a", Prompt: "p",
		TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Register(TriggerSpec{
		ID: "plugin.owned", Kind: TriggerWebhook, BotID: "bot-a", Prompt: "p",
		TenantID: tenant.String(), Enabled: true, Owner: "keel.example",
	}); err != nil {
		t.Fatal(err)
	}

	if err := engine.Delete("crud.api", crudOwner, tenant); err != nil {
		t.Fatalf("delete API-owned trigger: %v", err)
	}
	if _, found := engine.Get("crud.api"); found {
		t.Fatal("deleted trigger is still listed")
	}
	// Absent is the same not-found as another tenant's; the second Delete is a
	// benign no-op only when the id is absent for a tenant-scoped reason.
	if err := engine.Delete("crud.api", crudOwner, tenant); !errors.Is(err, ErrTriggerNotFound) {
		t.Fatalf("delete absent trigger = %v, want ErrTriggerNotFound", err)
	}
	if err := engine.Delete("plugin.owned", crudOwner, tenant); !errors.Is(err, ErrTriggerReadOnly) {
		t.Fatalf("delete plugin-owned trigger = %v, want ErrTriggerReadOnly", err)
	}
	if _, found := engine.Get("plugin.owned"); !found {
		t.Fatal("a refused delete removed the plugin's trigger")
	}
	// Tenant isolation: tenant B cannot delete (or even see) tenant A's trigger.
	if err := engine.Delete("plugin.owned", "keel.example", other); !errors.Is(err, ErrTriggerNotFound) {
		t.Fatalf("delete from another tenant = %v, want ErrTriggerNotFound", err)
	}
	if _, found := engine.GetForTenant("plugin.owned", other); found {
		t.Fatal("another tenant can read the trigger")
	}
	if status, found := engine.GetForTenant("plugin.owned", tenant); !found || status.Owner != "keel.example" {
		t.Fatalf("owning tenant read = %+v found=%v", status, found)
	}
}

func TestTriggerUpdateReplacesSpecAndFireUsesNewPrompt(t *testing.T) {
	starter := &countingStarter{}
	engine, _, _ := crudEngine(t, starter)
	tenant := uuid.New()
	if _, err := engine.Register(TriggerSpec{
		ID: "crud.update", Kind: TriggerWebhook, BotID: "bot-a", Prompt: "old prompt",
		TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
	}); err != nil {
		t.Fatal(err)
	}
	status, err := engine.UpdateContext(context.Background(), "crud.update", crudOwner, tenant,
		func(spec TriggerSpec) (TriggerSpec, error) {
			spec.Prompt = "new prompt"
			spec.MaxConcurrent = 2
			return spec, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if status.Prompt != "new prompt" || status.MaxConcurrent != 2 || status.Owner != crudOwner ||
		status.TenantID != tenant.String() || status.BotID != "bot-a" {
		t.Fatalf("updated status = %+v", status)
	}
	if _, err := engine.Fire(context.Background(), "crud.update", tenant, FireRequest{
		IdempotencyKey: "after-update", Reason: "manual",
	}); err != nil {
		t.Fatalf("fire after update: %v", err)
	}
	if last := starter.last(); last.Text != "new prompt" {
		t.Fatalf("fire used %q, want the updated prompt", last.Text)
	}
}

func TestTriggerUpdateRejectsInvalidAndKeepsOldRegistration(t *testing.T) {
	starter := &countingStarter{}
	engine, _, _ := crudEngine(t, starter)
	tenant := uuid.New()
	if _, err := engine.Register(TriggerSpec{
		ID: "crud.invalid", Kind: TriggerInterval, Schedule: "5s", BotID: "bot-a",
		Prompt: "keep me", TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
	}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		mutate func(TriggerSpec) TriggerSpec
	}{
		{"bad schedule", func(spec TriggerSpec) TriggerSpec { spec.Schedule = "not-a-duration"; return spec }},
		{"sub-second interval", func(spec TriggerSpec) TriggerSpec { spec.Schedule = "500ms"; return spec }},
		{"blank prompt", func(spec TriggerSpec) TriggerSpec { spec.Prompt = "   "; return spec }},
		{"concurrency over cap", func(spec TriggerSpec) TriggerSpec { spec.MaxConcurrent = maxTriggerConcurrency + 1; return spec }},
		{"negative catch-up", func(spec TriggerSpec) TriggerSpec { spec.CatchUpLimit = -1; return spec }},
	}
	for _, tc := range cases {
		_, err := engine.UpdateContext(context.Background(), "crud.invalid", crudOwner, tenant,
			func(spec TriggerSpec) (TriggerSpec, error) { return tc.mutate(spec), nil })
		if !errors.Is(err, ErrInvalidTrigger) {
			t.Fatalf("%s: %v, want ErrInvalidTrigger", tc.name, err)
		}
		status, found := engine.GetForTenant("crud.invalid", tenant)
		if !found || status.Schedule != "5s" || status.Prompt != "keep me" {
			t.Fatalf("%s left a changed registration: %+v found=%v", tc.name, status, found)
		}
	}
	// The registration is still fireable: a rejected update never unregisters.
	if _, err := engine.Fire(context.Background(), "crud.invalid", tenant, FireRequest{
		IdempotencyKey: "still-alive", Reason: "manual",
	}); err != nil {
		t.Fatalf("fire after rejected updates: %v", err)
	}
}

func TestTriggerUpdateRefusesForeignOwnerKindIdentity(t *testing.T) {
	starter := &countingStarter{}
	engine, _, _ := crudEngine(t, starter)
	tenant := uuid.New()
	if _, err := engine.Register(TriggerSpec{
		ID: "plugin.fixed", Kind: TriggerWebhook, BotID: "bot-a", Prompt: "p",
		TenantID: tenant.String(), Enabled: true, Owner: "keel.example",
	}); err != nil {
		t.Fatal(err)
	}
	_, err := engine.UpdateContext(context.Background(), "plugin.fixed", crudOwner, tenant,
		func(spec TriggerSpec) (TriggerSpec, error) { spec.Prompt = "hijack"; return spec, nil })
	if !errors.Is(err, ErrTriggerReadOnly) {
		t.Fatalf("update plugin-owned trigger = %v, want ErrTriggerReadOnly", err)
	}
	if status, _ := engine.Get("plugin.fixed"); status.Prompt != "p" {
		t.Fatalf("refused update changed the prompt: %q", status.Prompt)
	}

	if _, err := engine.Register(TriggerSpec{
		ID: "crud.identity", Kind: TriggerWebhook, BotID: "bot-a", Prompt: "p",
		TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
	}); err != nil {
		t.Fatal(err)
	}
	// A mutation that tries to re-key, re-own or re-bind the trigger is
	// overridden: the engine preserves the authorized identity.
	status, err := engine.UpdateContext(context.Background(), "crud.identity", crudOwner, tenant,
		func(spec TriggerSpec) (TriggerSpec, error) {
			spec.ID = "crud.other"
			spec.Owner = "attacker"
			spec.BotID = "bot-b"
			spec.TenantID = uuid.New().String()
			return spec, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if status.ID != "crud.identity" || status.Owner != crudOwner || status.BotID != "bot-a" ||
		status.TenantID != tenant.String() {
		t.Fatalf("identity was not preserved: %+v", status)
	}
	if _, found := engine.Get("crud.other"); found {
		t.Fatal("update re-keyed the trigger")
	}
}

func TestTriggerUpdateInvalidBotLeavesOldRegistration(t *testing.T) {
	starter := &countingStarter{}
	bots := &fakeTriggerBot{botID: "bot-a", account: uuid.New()}
	owner := &recordingTriggerOwner{}
	engine := NewTriggerEngine(TriggerEngineOptions{
		Starter: starter, Logger: testLogger(), Bots: bots, Ownership: owner,
	})
	defer engine.Close()
	tenant := uuid.New()
	if _, err := engine.Register(TriggerSpec{
		ID: "crud.bot", Kind: TriggerWebhook, BotID: "bot-a", Prompt: "p",
		TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
	}); err != nil {
		t.Fatal(err)
	}
	// The Bot goes away after registration; an update re-validates it and the
	// live registration must survive the refusal.
	bots.mu.Lock()
	bots.err = ErrTriggerBotMissing
	bots.mu.Unlock()
	_, err := engine.UpdateContext(context.Background(), "crud.bot", crudOwner, tenant,
		func(spec TriggerSpec) (TriggerSpec, error) { spec.Prompt = "new"; return spec, nil })
	if !errors.Is(err, ErrInvalidTrigger) || !errors.Is(err, ErrTriggerBotMissing) {
		t.Fatalf("update with a missing bot = %v, want ErrInvalidTrigger wrapping ErrTriggerBotMissing", err)
	}
	if status, found := engine.GetForTenant("crud.bot", tenant); !found || status.Prompt != "p" {
		t.Fatalf("refused update left an altered registration: %+v found=%v", status, found)
	}
}

func TestTriggerDuplicateRegistrationIsConflict(t *testing.T) {
	starter := &countingStarter{}
	engine, _, _ := crudEngine(t, starter)
	tenant := uuid.New()
	spec := TriggerSpec{
		ID: "crud.dup", Kind: TriggerWebhook, BotID: "bot-a", Prompt: "p",
		TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
	}
	if _, err := engine.Register(spec); err != nil {
		t.Fatal(err)
	}
	_, err := engine.Register(spec)
	if !errors.Is(err, ErrTriggerExists) || !errors.Is(err, ErrInvalidTrigger) {
		t.Fatalf("duplicate register = %v, want ErrTriggerExists (wrapping ErrInvalidTrigger)", err)
	}
	if status, _ := engine.Get("crud.dup"); status.Owner != crudOwner {
		t.Fatalf("duplicate register replaced the original: %+v", status)
	}
}

func TestTriggerUnregisterAfterCloseIsSafe(t *testing.T) {
	starter := &countingStarter{}
	engine, _, _ := crudEngine(t, starter)
	tenant := uuid.New()
	if _, err := engine.Register(TriggerSpec{
		ID: "crud.closed", Kind: TriggerWebhook, BotID: "bot-a", Prompt: "p",
		TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
	}); err != nil {
		t.Fatal(err)
	}
	engine.Close()
	if engine.Unregister("crud.closed") {
		t.Fatal("Unregister reported success after Close")
	}
	// A CRUD write after Close is the engine's closed refusal, not a mutation.
	if err := engine.Delete("crud.closed", crudOwner, tenant); !errors.Is(err, ErrTriggerClosed) && !errors.Is(err, ErrTriggerNotFound) {
		t.Fatalf("delete after Close = %v", err)
	}
	if _, err := engine.UpdateContext(context.Background(), "crud.closed", crudOwner, tenant,
		func(spec TriggerSpec) (TriggerSpec, error) { return spec, nil }); err == nil {
		t.Fatal("update after Close succeeded")
	}
}

// TestTriggerCRUDConcurrentWithClose is the deadlock/race test: writes run
// while Close tears the engine down. Every failure must be the typed closed
// refusal, and the test ending means no lock was held across a wait.
func TestTriggerCRUDConcurrentWithClose(t *testing.T) {
	starter := &countingStarter{}
	bots := &fakeTriggerBot{botID: "bot-a", account: uuid.New()}
	owner := &recordingTriggerOwner{}
	engine := NewTriggerEngine(TriggerEngineOptions{
		Starter: starter, Logger: testLogger(), Bots: bots, Ownership: owner,
	})
	tenant := uuid.New()
	for index := 0; index < 8; index++ {
		if _, err := engine.Register(TriggerSpec{
			ID: fmt.Sprintf("crud.race.%d", index), Kind: TriggerInterval, Schedule: "1s",
			BotID: "bot-a", Prompt: "p", TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
		}); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	done := make(chan struct{})
	failures := make(chan error, 64)
	for worker := 0; worker < 6; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				id := fmt.Sprintf("crud.race.%d", worker%8)
				switch worker % 3 {
				case 0:
					_, err := engine.UpdateContext(context.Background(), id, crudOwner, tenant,
						func(spec TriggerSpec) (TriggerSpec, error) { spec.Prompt = "updated"; return spec, nil })
					if err != nil && !errors.Is(err, ErrTriggerClosed) && !errors.Is(err, ErrTriggerNotFound) &&
						!errors.Is(err, ErrTriggerExists) && !errors.Is(err, ErrTriggerReadOnly) {
						failures <- fmt.Errorf("update: %w", err)
						return
					}
				case 1:
					err := engine.Delete(id, crudOwner, tenant)
					if err != nil && !errors.Is(err, ErrTriggerClosed) && !errors.Is(err, ErrTriggerNotFound) &&
						!errors.Is(err, ErrTriggerReadOnly) {
						failures <- fmt.Errorf("delete: %w", err)
						return
					}
				case 2:
					if _, err := engine.Register(TriggerSpec{
						ID: fmt.Sprintf("crud.spawn.%d", worker), Kind: TriggerWebhook, BotID: "bot-a",
						Prompt: "p", TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
					}); err != nil && !errors.Is(err, ErrTriggerClosed) && !errors.Is(err, ErrTriggerExists) &&
						!errors.Is(err, ErrInvalidTrigger) {
						failures <- fmt.Errorf("register: %w", err)
						return
					}
				}
			}
		}(worker)
	}

	time.Sleep(50 * time.Millisecond)
	closedDone := make(chan struct{})
	go func() {
		defer close(closedDone)
		engine.Close()
	}()
	select {
	case <-closedDone:
	case <-time.After(10 * time.Second):
		close(done)
		t.Fatal("Close blocked while CRUD writes were running (deadlock)")
	}
	close(done)
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatalf("concurrent CRUD write: %v", err)
	}
	// The engine is closed and every registration is gone.
	if list := engine.List(); len(list) != 0 {
		t.Fatalf("Close left registrations: %+v", list)
	}
}

func TestTriggerUpdateCarriesFireHistoryAndCursor(t *testing.T) {
	starter := &countingStarter{}
	engine, _, _ := crudEngine(t, starter)
	tenant := uuid.New()
	if _, err := engine.Register(TriggerSpec{
		ID: "crud.history", Kind: TriggerWebhook, BotID: "bot-a", Prompt: "first",
		TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Fire(context.Background(), "crud.history", tenant, FireRequest{
		IdempotencyKey: "before-patch", Reason: "manual",
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := engine.GetForTenant("crud.history", tenant)
	if before.Fires != 1 || before.LastStatus != "fired" || len(before.Audit) != 1 {
		t.Fatalf("pre-patch status = %+v", before)
	}
	after, err := engine.UpdateContext(context.Background(), "crud.history", crudOwner, tenant,
		func(spec TriggerSpec) (TriggerSpec, error) { spec.Prompt = "second"; return spec, nil })
	if err != nil {
		t.Fatal(err)
	}
	// A PATCH is not a re-creation: the fire history stays attached to the
	// trigger the caller is watching.
	if after.Fires != before.Fires || after.LastStatus != before.LastStatus || len(after.Audit) != len(before.Audit) {
		t.Fatalf("patch dropped history: before=%+v after=%+v", before, after)
	}
	if after.LastFireAt == nil || before.LastFireAt == nil || !after.LastFireAt.Equal(*before.LastFireAt) {
		t.Fatalf("patch dropped lastFireAt: before=%v after=%v", before.LastFireAt, after.LastFireAt)
	}
}

func TestTriggerUpdateResumesScheduledWindows(t *testing.T) {
	starter := &countingStarter{}
	engine, _, _ := crudEngine(t, starter)
	tenant := uuid.New()
	if _, err := engine.Register(TriggerSpec{
		ID: "crud.resume", Kind: TriggerInterval, Schedule: "1s", BotID: "bot-a",
		Prompt: "tick", TenantID: tenant.String(), Enabled: false, Owner: crudOwner,
	}); err != nil {
		t.Fatal(err)
	}
	// Disabled at registration: nothing schedules.
	time.Sleep(300 * time.Millisecond)
	if starter.count() != 0 {
		t.Fatalf("disabled trigger fired %d times", starter.count())
	}
	if _, err := engine.UpdateContext(context.Background(), "crud.resume", crudOwner, tenant,
		func(spec TriggerSpec) (TriggerSpec, error) {
			spec.Enabled = true
			spec.Schedule = "1s"
			return spec, nil
		}); err != nil {
		t.Fatal(err)
	}
	// The replacement started a real scheduler, so the next window fires.
	waitForTriggerCondition(t, 4*time.Second, func() bool { return starter.count() >= 1 }, "resumed scheduler")
	// Pausing it again stops the clock; a fire in the meantime must not panic or
	// keep firing after the pause.
	if _, err := engine.UpdateContext(context.Background(), "crud.resume", crudOwner, tenant,
		func(spec TriggerSpec) (TriggerSpec, error) { spec.Enabled = false; return spec, nil }); err != nil {
		t.Fatal(err)
	}
	frozen := starter.count()
	time.Sleep(1300 * time.Millisecond)
	if starter.count() > frozen {
		// One window may already have been inside the 30s fire deadline when the
		// pause committed; more than one means the scheduler was not replaced.
		if starter.count() > frozen+1 {
			t.Fatalf("paused trigger kept firing: %d -> %d", frozen, starter.count())
		}
	}
}

// TestTriggerUpdateRacingFireKeepsAudit drives a real fire and a concurrent
// PATCH at the same trigger: whichever order the swap lands in, the fire's audit
// must exist exactly once on the surviving definition (never on a discarded
// runtime). Run with -race; repeated for enough iterations to hit both orders.
func TestTriggerUpdateRacingFireKeepsAudit(t *testing.T) {
	tenant := uuid.New()
	for iteration := 0; iteration < 12; iteration++ {
		starter := &countingStarter{}
		bots := &fakeTriggerBot{botID: "bot-a", account: uuid.New()}
		owner := &recordingTriggerOwner{}
		engine := NewTriggerEngine(TriggerEngineOptions{
			Starter: starter, Logger: testLogger(), Bots: bots, Ownership: owner,
		})
		id := "crud.race.fire"
		if _, err := engine.Register(TriggerSpec{
			ID: id, Kind: TriggerWebhook, BotID: "bot-a", Prompt: "p",
			TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
		}); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = engine.Fire(context.Background(), id, tenant, FireRequest{
				IdempotencyKey: fmt.Sprintf("k-%d", iteration), Reason: "manual",
			})
		}()
		go func() {
			defer wg.Done()
			_, _ = engine.UpdateContext(context.Background(), id, crudOwner, tenant,
				func(spec TriggerSpec) (TriggerSpec, error) { spec.Prompt = "p2"; return spec, nil })
		}()
		wg.Wait()
		status, found := engine.GetForTenant(id, tenant)
		if !found {
			t.Fatalf("iteration %d: trigger vanished", iteration)
		}
		if status.Fires != 1 {
			t.Fatalf("iteration %d: fires=%d, want exactly 1 (audit lost or duplicated): %+v",
				iteration, status.Fires, status.Audit)
		}
		fired := 0
		for _, entry := range status.Audit {
			if entry.Status == "fired" {
				fired++
			}
		}
		if fired != 1 {
			t.Fatalf("iteration %d: %d fired audit entries, want 1: %+v", iteration, fired, status.Audit)
		}
		engine.Close()
	}
}

// TestTriggerEngineReservedSessionGuard pins A-NEW-2 at the engine seam: when
// the deployment wires ReservedSessionID (serve passes serveReservedSessionID),
// registration and direct Fire both refuse a trigger pinned to a derived
// decision namespace before creating ownership or starting a turn.
func TestTriggerEngineReservedSessionGuard(t *testing.T) {
	starter := &countingStarter{}
	bots := &fakeTriggerBot{botID: "bot-a", account: uuid.New()}
	owner := &recordingTriggerOwner{}
	tenant := uuid.New()
	reserved := uuid.New()
	engine := NewTriggerEngine(TriggerEngineOptions{
		Starter: starter, Logger: testLogger(), Bots: bots, Ownership: owner,
		ReservedSessionID: func(tenantID, sessionID uuid.UUID) bool {
			return tenantID == tenant && sessionID == reserved
		},
	})
	t.Cleanup(engine.Close)
	if _, err := engine.Register(TriggerSpec{
		ID: "reserved.engine", Kind: TriggerWebhook, Prompt: "p", BotID: "bot-a",
		TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
		SessionID: reserved.String(),
	}); !errors.Is(err, ErrInvalidTrigger) {
		t.Fatalf("engine registration with reserved session = %v, want ErrInvalidTrigger", err)
	}
	engine.reservedSessionID = nil // simulate a legacy direct registration with the guard off
	if _, err := engine.Register(TriggerSpec{
		ID: "reserved.legacy", Kind: TriggerWebhook, Prompt: "p", BotID: "bot-a",
		TenantID: tenant.String(), Enabled: true, Owner: crudOwner,
		SessionID: reserved.String(),
	}); err != nil {
		t.Fatalf("legacy direct registration: %v", err)
	}
	engine.reservedSessionID = func(tenantID, sessionID uuid.UUID) bool {
		return tenantID == tenant && sessionID == reserved
	}
	if _, err := engine.Fire(context.Background(), "reserved.legacy", tenant,
		FireRequest{IdempotencyKey: "reserved-fire"}); !errors.Is(err, ErrInvalidTrigger) {
		t.Fatalf("engine fire into reserved session = %v, want ErrInvalidTrigger", err)
	}
	if starter.count() != 0 {
		t.Fatalf("reserved-session trigger started %d turn(s), want 0", starter.count())
	}
}
