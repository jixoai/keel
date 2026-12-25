package harnessext

import "testing"

// TestTriggerCatchUpAvailable pins the capability bit the API exposes:
// firing works without a state store, but restart catch-up is only available
// when the durable cursor is wired.
func TestTriggerCatchUpAvailable(t *testing.T) {
	without := NewTriggerEngine(TriggerEngineOptions{Logger: testLogger()})
	defer without.Close()
	if without.CatchUpAvailable() {
		t.Fatal("engine without a state store claims catch-up")
	}
	if (*TriggerEngine)(nil).CatchUpAvailable() {
		t.Fatal("nil engine claims catch-up")
	}
	with := NewTriggerEngine(TriggerEngineOptions{
		Logger: testLogger(),
		State:  &fakeTriggerStateStore{},
	})
	defer with.Close()
	if !with.CatchUpAvailable() {
		t.Fatal("engine with a state store does not claim catch-up")
	}
}
