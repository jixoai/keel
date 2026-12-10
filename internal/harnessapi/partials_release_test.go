// The transport pump's teardown half: the source owns the hub subscriber
// channel's lifetime, so a session release must close it and the pump must
// observe the close and exit (issue #123 review P2).
package harnessapi

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/harnessext"
)

func TestPartialSourcePumpExitsWhenTheHubReleases(t *testing.T) {
	hub := harnessext.NewPartialHub()
	tenant, session := uuid.New(), uuid.New()
	hub.Publish(tenant, session, harnessext.Partial{Type: harnessext.PartialAssistantDelta, Delta: "draft"})
	source := PartialSource(hub)
	out, cancel := source.SubscribePartials(tenant, session)
	defer cancel()
	select {
	case frame, ok := <-out:
		if !ok || frame.Event != "partial" {
			t.Fatalf("first frame = %+v ok=%v, want the resume snapshot", frame, ok)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the source produced no resume frame")
	}

	hub.ReleaseSession(tenant, session)
	select {
	case frame, ok := <-out:
		if ok {
			t.Fatalf("the pump delivered %+v after the hub released the session", frame)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the pump did not observe the closed hub channel")
	}
}
