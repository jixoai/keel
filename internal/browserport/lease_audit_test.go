package browserport

import (
	"testing"
	"time"
)

func TestLeaseRegistryPublishesExpiryEvents(t *testing.T) {
	clock := NewClock(DefaultMockTime)
	registry := NewLeaseRegistry(clock.Now, NewSequentialMinter(), time.Minute, 3*time.Minute)
	var events []LeaseEvent
	registry.SetEventSink(func(event LeaseEvent) { events = append(events, event) })
	invocation := Invocation{
		TenantID: "tenant-a", BotID: "bot-a", AccountID: "account-a",
		SessionID: "session-a", ToolCallID: "call-a", PluginID: "lens",
	}
	lease, typed := registry.Acquire(invocation, "acct-alpha", "profile-alpha")
	if typed != nil {
		t.Fatalf("acquire: %v", typed)
	}

	clock.Advance(time.Minute + time.Second)
	if registry.Live(lease.ID()) {
		t.Fatal("lease survived its idle TTL")
	}
	if len(events) != 1 {
		t.Fatalf("expiry events = %+v", events)
	}
	event := events[0]
	if event.Reason != LeaseExpired || event.LeaseID != lease.ID() ||
		event.TenantID != "tenant-a" || event.BotID != "bot-a" ||
		event.AccountID != "account-a" || event.SessionID != "session-a" ||
		event.ToolCallID != "call-a" || event.PluginID != "lens" ||
		event.AccountRef != "acct-alpha" || event.ProfileRef != "profile-alpha" {
		t.Fatalf("expiry event = %+v", event)
	}
}

func TestLeaseRegistryPublishesAbsoluteLifetimeLoss(t *testing.T) {
	clock := NewClock(DefaultMockTime)
	registry := NewLeaseRegistry(clock.Now, NewSequentialMinter(), time.Minute, 2*time.Minute)
	var events []LeaseEvent
	registry.SetEventSink(func(event LeaseEvent) { events = append(events, event) })
	invocation := Invocation{
		TenantID: "tenant-a", BotID: "bot-a", AccountID: "account-a",
		SessionID: "session-a", ToolCallID: "call-a",
	}
	lease, typed := registry.Acquire(invocation, "acct-alpha", "profile-alpha")
	if typed != nil {
		t.Fatalf("acquire: %v", typed)
	}
	if _, typed := registry.Touch(invocation, "acct-alpha", "profile-alpha", lease.ID()); typed != nil {
		t.Fatalf("touch: %v", typed)
	}
	clock.Advance(2*time.Minute + time.Second)
	if registry.Live(lease.ID()) {
		t.Fatal("lease survived its absolute lifetime")
	}
	// Expiry may be observed by Touch or Live; either way exactly one event is
	// published.
	if len(events) != 1 || events[0].Reason != LeaseLost {
		t.Fatalf("lifetime events = %+v", events)
	}
}

func TestMockDrainsLeaseEvents(t *testing.T) {
	clock := NewClock(DefaultMockTime)
	mock := NewMock(MockConfig{Clock: clock, TTL: time.Minute})
	invocation := Invocation{
		TenantID: "tenant-a", BotID: "bot-1", AccountID: "account-1",
		SessionID: "session-1", ToolCallID: "call-1", PluginID: "lens",
	}
	request := Request{
		Invocation: invocation, AccountRef: "acct-alpha", ProfileRef: "profile-alpha",
		Command: CommandOpen, Args: Args{URL: "https://mock.example/dashboard"},
	}
	opened := mock.Execute(t.Context(), request)
	if opened.Outcome != OutcomeOK {
		t.Fatalf("open = %+v", opened)
	}
	if events := mock.PeekLeaseEvents(); len(events) != 0 {
		t.Fatalf("open published unexpected lease events: %+v", events)
	}
	clock.Advance(time.Minute + time.Second)
	state := request
	state.Command = CommandGetState
	state.LeaseID = opened.LeaseID
	if result := mock.Execute(t.Context(), state); result.Error == nil || result.Error.Code != CodeLeaseLost {
		t.Fatalf("expired getState = %+v", result)
	}
	events := mock.PeekLeaseEvents()
	if len(events) != 1 || events[0].Reason != LeaseExpired || events[0].LeaseID != opened.LeaseID {
		t.Fatalf("peeked events = %+v", events)
	}
	mock.AckLeaseEvents(1)
	if again := mock.PeekLeaseEvents(); len(again) != 0 {
		t.Fatalf("second peek = %+v", again)
	}
}
