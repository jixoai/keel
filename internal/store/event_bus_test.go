package store

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSessionEventBusCoalescesAndIsolates(t *testing.T) {
	st := &Store{}
	tenant, session := uuid.New(), uuid.New()
	other := uuid.New()
	ch, cancel := st.SubscribeSessionEvents(tenant, session)
	defer cancel()

	st.PublishSessionEvent(tenant, session, 1)
	st.PublishSessionEvent(tenant, session, 2)
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("published session event did not wake the subscriber")
	}
	select {
	case <-ch:
		t.Fatal("two publishes queued more than one wakeup")
	case <-time.After(20 * time.Millisecond):
	}

	st.PublishSessionEvent(tenant, other, 3)
	select {
	case <-ch:
		t.Fatal("another session's event woke this subscriber")
	case <-time.After(20 * time.Millisecond):
	}

	cancel()
	st.PublishSessionEvent(tenant, session, 4)
}
