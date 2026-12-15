package httpapi

// Hub presence registry coverage (change keel-notify-devices, #349 stage 2).
// The tests pin the reference counting, the two readings of "online"
// (session-agnostic for management, session-scoped for delivery), the
// isolation between tenants/accounts/devices, and the no-op contract for a
// connection that carries no device id.

import (
	"io"
	"log/slog"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func newPresenceTestHub() *Hub {
	return NewHub(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func hubPresenceEntries(h *Hub) int {
	h.presenceMu.Lock()
	defer h.presenceMu.Unlock()
	return len(h.presence)
}

func TestHubPresenceReferenceCounts(t *testing.T) {
	hub := newPresenceTestHub()
	tenant, account, session := uuid.New(), uuid.New(), uuid.New()
	const device = "device-a"

	first := hub.RegisterDevice(tenant, account, session, device)
	second := hub.RegisterDevice(tenant, account, session, device)
	if !hub.DeviceOnline(tenant, account, device) {
		t.Fatal("two registrations did not make the device online")
	}
	if !hub.DeviceOnlineForSession(tenant, account, session, device) {
		t.Fatal("two registrations did not make the device online for the session")
	}

	// A release is idempotent: calling it twice must not decrement a second
	// registration.
	first()
	first()
	if !hub.DeviceOnline(tenant, account, device) {
		t.Fatal("device went offline while one stream was still open")
	}
	if hubPresenceEntries(hub) != 1 {
		t.Fatalf("presence entries = %d, want 1", hubPresenceEntries(hub))
	}

	second()
	if hub.DeviceOnline(tenant, account, device) {
		t.Fatal("device stayed online after the last release")
	}
	if hub.DeviceOnlineForSession(tenant, account, session, device) {
		t.Fatal("session-scoped reading stayed online after the last release")
	}
	if hubPresenceEntries(hub) != 0 {
		t.Fatalf("presence entries = %d after release, want 0", hubPresenceEntries(hub))
	}
}

func TestHubPresenceSessionAndIdentityIsolation(t *testing.T) {
	hub := newPresenceTestHub()
	tenant, otherTenant := uuid.New(), uuid.New()
	account, otherAccount := uuid.New(), uuid.New()
	sessionOne, sessionTwo := uuid.New(), uuid.New()

	release := hub.RegisterDevice(tenant, account, sessionOne, "device-a")
	defer release()
	releaseTwo := hub.RegisterDevice(tenant, account, sessionTwo, "device-b")
	defer releaseTwo()

	if !hub.DeviceOnlineForSession(tenant, account, sessionOne, "device-a") {
		t.Fatal("own session reading is false")
	}
	if !hub.DeviceOnlineForSession(tenant, account, sessionTwo, "device-b") {
		t.Fatal("second session reading is false")
	}
	if hub.DeviceOnlineForSession(tenant, account, sessionOne, "device-b") {
		t.Fatal("device-b is online for session one")
	}
	if hub.DeviceOnlineForSession(tenant, account, sessionTwo, "device-a") {
		t.Fatal("device-a is online for session two")
	}
	// A device connected to another session is offline for THIS session: the
	// delivery path must not skip its push.
	if hub.DeviceOnlineForSession(tenant, account, sessionTwo, "device-a") {
		t.Fatal("a stream for session one made session two online")
	}
	if hub.DeviceOnline(tenant, account, "missing-device") {
		t.Fatal("an unregistered device is online")
	}
	if hub.DeviceOnline(otherTenant, account, "device-a") {
		t.Fatal("another tenant sees the device online")
	}
	if hub.DeviceOnline(tenant, otherAccount, "device-a") {
		t.Fatal("another account sees the device online")
	}
	if hub.DeviceOnlineForSession(tenant, otherAccount, sessionOne, "device-a") {
		t.Fatal("another account sees the session-scoped device online")
	}
}

func TestHubPresenceIgnoresConnectionsWithoutDeviceID(t *testing.T) {
	hub := newPresenceTestHub()
	tenant, account, session := uuid.New(), uuid.New(), uuid.New()

	release := hub.RegisterDevice(tenant, account, session, "")
	release()
	if hubPresenceEntries(hub) != 0 {
		t.Fatalf("empty device id registered %d entries", hubPresenceEntries(hub))
	}
	if hub.DeviceOnline(tenant, account, "") {
		t.Fatal("empty device id reported online")
	}
	// Missing ids are no-ops rather than malformed keys.
	hub.RegisterDevice(uuid.Nil, account, session, "device-a")
	hub.RegisterDevice(tenant, uuid.Nil, session, "device-a")
	hub.RegisterDevice(tenant, account, uuid.Nil, "device-a")
	if hubPresenceEntries(hub) != 0 {
		t.Fatalf("nil ids registered %d entries", hubPresenceEntries(hub))
	}
}

func TestHubPresenceConcurrentRegisterAndRelease(t *testing.T) {
	hub := newPresenceTestHub()
	tenant, account, session := uuid.New(), uuid.New(), uuid.New()
	const streams = 32

	releases := make(chan func(), streams)
	var registered sync.WaitGroup
	for i := 0; i < streams; i++ {
		registered.Add(1)
		go func() {
			defer registered.Done()
			releases <- hub.RegisterDevice(tenant, account, session, "device-race")
		}()
	}
	registered.Wait()
	close(releases)
	if !hub.DeviceOnline(tenant, account, "device-race") {
		t.Fatal("concurrent registrations did not make the device online")
	}
	if got := hubPresenceEntries(hub); got != 1 {
		t.Fatalf("presence entries = %d, want 1", got)
	}

	var released sync.WaitGroup
	for release := range releases {
		released.Add(1)
		go func(release func()) {
			defer released.Done()
			release()
		}(release)
	}
	released.Wait()
	if hub.DeviceOnline(tenant, account, "device-race") {
		t.Fatal("device stayed online after all concurrent releases")
	}
	if got := hubPresenceEntries(hub); got != 0 {
		t.Fatalf("presence entries = %d after releases, want 0", got)
	}
}
