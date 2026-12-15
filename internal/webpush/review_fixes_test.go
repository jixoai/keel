package webpush

// Delivery-classification regressions from the independent review of PR #380:
//
//   - a local VAPID signing failure must not be recorded as `unauthorized`
//     (that status belongs to a real push-service 401/403);
//   - a malformed tenant/session id must produce a named gap, not the generic
//     `push_failed` the caller's error path would record.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/store"
)

// brokenVAPID is a VAPID identity whose signing always fails: the private key is
// zeroed after construction, which no production path can do but the sender must
// survive. The public half stays valid so the failure happens at signing time,
// exactly like a corrupted deployment key.
func brokenVAPID(t *testing.T) *VAPID {
	t.Helper()
	vapid := newTestVAPID(t)
	vapid.privateKey = nil
	return vapid
}

// TestPushVAPIDSignFailureIsNotUnauthorized pins the classification: a signing
// failure is its own target status and degrades the notification; no HTTP
// request is sent.
func TestPushVAPIDSignFailureIsNotUnauthorized(t *testing.T) {
	devices := &fakeDevices{active: []store.NotificationDeviceRecord{
		testDevice(t, testAccount, "device-a", "https://push.example.test/a"),
	}}
	sender := &fakeSender{}
	pusher, err := NewPusher(Options{
		Devices:  devices,
		Presence: &fakePresence{},
		AccountOfSession: func(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
			return testAccount, nil
		},
		VAPID:    brokenVAPID(t),
		Sender:   sender,
		Resolver: resolverAlways("93.184.216.34"),
		Now:      func() time.Time { return time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewPusher: %v", err)
	}
	result, err := pusher.Push(context.Background(), pushInfo())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	targets := targetsOf(t, result)
	if got := targets["device-a"].Status; got != notify.TargetVAPIDSignFailed {
		t.Fatalf("target status = %q, want %q", got, notify.TargetVAPIDSignFailed)
	}
	if got := targets["device-a"].Status; got == notify.TargetUnauthorized {
		t.Fatalf("a local signing failure was recorded as %q", notify.TargetUnauthorized)
	}
	if len(sender.calls()) != 0 {
		t.Fatal("a signing failure sent an HTTP request")
	}
	// Through the Service, that target set is what makes the record degraded:
	// no target was sent, so the notification cannot claim success.
	for _, target := range result.Targets {
		if target.Status == notify.TargetSent {
			t.Fatalf("a signing failure reported a sent target: %+v", target)
		}
	}
}

// TestPushInvalidIDsUseANamedGap pins P2.4: a malformed tenant or session id
// returns a named gap instead of an error (which deliverPush would turn into
// `push_failed`).
func TestPushInvalidIDsUseANamedGap(t *testing.T) {
	for name, mutate := range map[string]func(*notify.PushRequestInfo){
		"tenant":  func(req *notify.PushRequestInfo) { req.TenantID = "not-a-uuid" },
		"session": func(req *notify.PushRequestInfo) { req.SessionID = "" },
	} {
		devices := &fakeDevices{}
		sender := &fakeSender{}
		pusher, err := NewPusher(Options{
			Devices:  devices,
			Presence: &fakePresence{},
			AccountOfSession: func(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
				return testAccount, nil
			},
			VAPID:    newTestVAPID(t),
			Sender:   sender,
			Resolver: resolverAlways("93.184.216.34"),
		})
		if err != nil {
			t.Fatalf("%s: NewPusher: %v", name, err)
		}
		request := pushInfo()
		mutate(&request)
		result, err := pusher.Push(context.Background(), request)
		if err != nil {
			t.Fatalf("%s: push returned an error (%v); the caller records push_failed", name, err)
		}
		if !result.Degraded || result.Gap != notify.GapInvalidTarget {
			t.Fatalf("%s: result = %+v, want degraded with %q", name, result, notify.GapInvalidTarget)
		}
		if len(sender.calls()) != 0 {
			t.Fatalf("%s: a request was sent for an invalid target", name)
		}
	}
}

// TestPushDeviceKeyFailureStaysFailed pins the neighbouring case: malformed
// subscription keys are the device's problem, so they stay `failed` (the device
// is kept; only 404/410 disable).
func TestPushDeviceKeyFailureStaysFailed(t *testing.T) {
	device := testDevice(t, testAccount, "device-a", "https://push.example.test/a")
	device.P256DH = "not-base64!"
	devices := &fakeDevices{active: []store.NotificationDeviceRecord{device}}
	sender := &fakeSender{}
	pusher, err := NewPusher(Options{
		Devices:  devices,
		Presence: &fakePresence{},
		AccountOfSession: func(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
			return testAccount, nil
		},
		VAPID:    newTestVAPID(t),
		Sender:   sender,
		Resolver: resolverAlways("93.184.216.34"),
	})
	if err != nil {
		t.Fatalf("NewPusher: %v", err)
	}
	result, err := pusher.Push(context.Background(), pushInfo())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if got := targetsOf(t, result)["device-a"].Status; got != notify.TargetFailed {
		t.Fatalf("target status = %q, want failed", got)
	}
	if len(devices.gone) != 0 {
		t.Fatalf("a key failure disabled the device: %+v", devices.gone)
	}
	if len(sender.calls()) != 0 {
		t.Fatal("a request was sent with unusable keys")
	}
}
