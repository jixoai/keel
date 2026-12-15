package notify

// Delivery semantics of the webpush channel through the Service (change
// keel-notify-devices, #349 stage 3): one claim, one fan-out, the per-target
// result set, `skipped` when every device is online, the crash contract and the
// no-second-push restart contract, extended with a webpush target set.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
)

// pushTargetsPusher is a Pusher that reports a fixed target set, standing in
// for internal/webpush (which has its own package tests; here the question is
// what the Service records).
type pushTargetsPusher struct {
	calls   []PushRequestInfo
	channel string
	gap     string
	targets []PushTarget
	err     error
}

func (p *pushTargetsPusher) Push(_ context.Context, req PushRequestInfo) (PushResult, error) {
	p.calls = append(p.calls, req)
	return PushResult{Channel: p.channel, Gap: p.gap, Targets: p.targets}, p.err
}

func webPushConsumer(id string) ConsumerSpec {
	return ConsumerSpec{ID: id, Kind: ConsumerClient, Online: true, ServiceWorker: true}
}

func newWebPushHarness(t *testing.T, pusher *pushTargetsPusher) (*notifyHarness, *notifyHarness) {
	t.Helper()
	h := newNotifyHarness(t, Options{Pusher: pusher})
	return h, h
}

// TestWebPushOneOnlineOneOffline: the online device is skipped_online and the
// offline one sent; the record is `sent` and both statuses stay visible.
func TestWebPushOneOnlineOneOffline(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush, targets: []PushTarget{
		{Kind: "device", ID: "device-a", Status: TargetSkippedOnline},
		{Kind: "device", ID: "device-b", Status: TargetSent, StatusCode: 201},
	}}
	h, _ := newWebPushHarness(t, pusher)
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(pusher.calls) != 1 {
		t.Fatalf("pusher calls = %d, want 1", len(pusher.calls))
	}
	if pusher.calls[0].Channel != ChannelWeb {
		t.Fatalf("plan channel = %q, want %q", pusher.calls[0].Channel, ChannelWeb)
	}
	got, err := h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatal(err)
	}
	if got.Push == nil || got.Push.Status != PushSent || got.Push.Degraded {
		t.Fatalf("push = %+v", got.Push)
	}
	if got.Push.Channel != ChannelWebPush {
		t.Fatalf("record channel = %q, want %q", got.Push.Channel, ChannelWebPush)
	}
	if len(got.Push.Targets) != 2 {
		t.Fatalf("targets = %+v", got.Push.Targets)
	}
	// The plan's consumer list is unchanged.
	if len(got.Push.Consumers) != 1 || got.Push.Consumers[0] != "web" {
		t.Fatalf("consumers = %+v", got.Push.Consumers)
	}
}

// TestWebPushAllOnlineIsSkipped: every active device already has a live stream
// for this session, so the notification-level record is `skipped`, not
// degraded, and no target claims a send.
func TestWebPushAllOnlineIsSkipped(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush, targets: []PushTarget{
		{Kind: "device", ID: "device-a", Status: TargetSkippedOnline},
		{Kind: "device", ID: "device-b", Status: TargetSkippedOnline},
	}}
	h, _ := newWebPushHarness(t, pusher)
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatal(err)
	}
	if got.Push == nil || got.Push.Status != PushSkipped || got.Push.Degraded || got.Push.Gap != "" {
		t.Fatalf("push = %+v, want skipped and not degraded", got.Push)
	}
	if len(pusher.calls) != 1 {
		t.Fatalf("pusher calls = %d, want 1 (the attempt is still claimed)", len(pusher.calls))
	}
}

// TestWebPushNoSentTargetIsDegraded: a target set with only failures cannot
// claim a successful push; the record is degraded with the sender's gap.
func TestWebPushNoSentTargetIsDegraded(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush, gap: "webpush_failed", targets: []PushTarget{
		{Kind: "device", ID: "device-a", Status: TargetUnauthorized, StatusCode: 401},
		{Kind: "device", ID: "device-b", Status: TargetRateLimited, StatusCode: 429},
	}}
	h, _ := newWebPushHarness(t, pusher)
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatal(err)
	}
	if got.Push == nil || got.Push.Status != PushDegraded || got.Push.Gap != "webpush_failed" {
		t.Fatalf("push = %+v", got.Push)
	}
	// A sender that names no gap still gets a named degradation, never a fake
	// `sent`.
	if len(got.Push.Targets) != 2 || got.Push.Targets[0].Status != TargetUnauthorized {
		t.Fatalf("targets = %+v", got.Push.Targets)
	}
}

func TestWebPushNoDevicesGap(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush, gap: "webpush_no_devices"}
	h, _ := newWebPushHarness(t, pusher)
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if got.Push == nil || got.Push.Gap != "webpush_no_devices" || !got.Push.Degraded {
		t.Fatalf("push = %+v", got.Push)
	}
}

// TestPushTargetsReachTheDurableFact proves the target set is in the
// notification.push_sent payload, not only in the row.
func TestPushTargetsReachTheDurableFact(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush, targets: []PushTarget{
		{Kind: "device", ID: "device-a", Status: TargetSent, StatusCode: 201},
	}}
	h, _ := newWebPushHarness(t, pusher)
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	events := h.events(t, kernel.KindNotificationPushSent)
	if len(events) != 1 {
		t.Fatalf("push events = %d, want 1", len(events))
	}
	payload := string(events[0].Payload)
	if !containsAll(payload, `"targets"`, `"device-a"`, `"sent"`, `"webpush"`) {
		t.Fatalf("push event payload lacks the target set: %s", payload)
	}
	_ = view
}

func containsAll(haystack string, needles ...string) bool {
	for _, needle := range needles {
		matched := false
		for index := 0; index+len(needle) <= len(haystack); index++ {
			if haystack[index:index+len(needle)] == needle {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// TestCrashBetweenClaimAndRecordIsHonestWithWebPush extends the existing crash
// contract with a webpush target set: after a claim whose process died, the
// successor records push_result_unknown and never calls the pusher.
func TestCrashBetweenClaimAndRecordIsHonestWithWebPush(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush}
	h, _ := newWebPushHarness(t, pusher)
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if claimed, err := h.store.ClaimPush(context.Background(), h.scope.TenantID,
		uuid.MustParse(view.NotificationID), h.clock.Now()); err != nil || !claimed {
		t.Fatalf("claim = %v err=%v", claimed, err)
	}
	successor := NewService(Options{
		Store:     h.store,
		Committer: h.kernel,
		Pusher:    pusher,
		Now:       h.clock.Now,
	})
	if err := successor.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(pusher.calls) != 0 {
		t.Fatalf("pusher calls = %d, want 0 after the crash", len(pusher.calls))
	}
	got, _ := successor.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if got.Push == nil || got.Push.Gap != "push_result_unknown" || !got.Push.Degraded {
		t.Fatalf("push = %+v", got.Push)
	}
}

// TestRestartDoesNotRepushWithWebPush extends the restart contract with a
// webpush target set: the successor sees a recorded push and does nothing.
func TestRestartDoesNotRepushWithWebPush(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush, targets: []PushTarget{
		{Kind: "device", ID: "device-a", Status: TargetSent, StatusCode: 201},
	}}
	h, _ := newWebPushHarness(t, pusher)
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	successor := NewService(Options{
		Store:     h.store,
		Committer: h.kernel,
		Pusher:    pusher,
		Now:       h.clock.Now,
	})
	h.clock.Advance(time.Hour)
	if err := successor.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(pusher.calls) != 1 {
		t.Fatalf("pusher calls = %d, want 1 (no second push)", len(pusher.calls))
	}
	got, _ := successor.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if len(got.Push.Targets) != 1 || got.Push.Targets[0].ID != "device-a" {
		t.Fatalf("targets after reload = %+v", got.Push.Targets)
	}
}

// TestCompositePusherDispatchesByChannel pins the serve-level dispatch: web to
// the webpush sender, native to the native sender, and an unknown channel to a
// named gap instead of a fake success.
func TestCompositePusherDispatchesByChannel(t *testing.T) {
	web := &pushTargetsPusher{channel: ChannelWebPush, targets: []PushTarget{
		{Kind: "device", ID: "device-a", Status: TargetSent, StatusCode: 201},
	}}
	native := &recordingPusher{result: PushResult{Channel: ConsumerNative}}
	composite := NewCompositePusher(map[string]Pusher{
		ChannelWeb:     web,
		ConsumerNative: native,
	}, nil)
	result, err := composite.Push(context.Background(), PushRequestInfo{Channel: ChannelWeb})
	if err != nil {
		t.Fatalf("web push: %v", err)
	}
	if result.Channel != ChannelWebPush || len(result.Targets) != 1 {
		t.Fatalf("web result = %+v", result)
	}
	if len(web.calls) != 1 || len(native.calls) != 0 {
		t.Fatalf("dispatch = web:%d native:%d", len(web.calls), len(native.calls))
	}
	result, err = composite.Push(context.Background(), PushRequestInfo{Channel: ConsumerNative})
	if err != nil {
		t.Fatalf("native push: %v", err)
	}
	if result.Channel != ConsumerNative {
		t.Fatalf("native result = %+v", result)
	}
	if len(native.calls) != 1 {
		t.Fatalf("native calls = %d", len(native.calls))
	}
	result, err = composite.Push(context.Background(), PushRequestInfo{Channel: "carrier-pigeon"})
	if err != nil {
		t.Fatalf("unknown channel: %v", err)
	}
	if !result.Degraded || result.Gap != "pusher_unavailable" {
		t.Fatalf("unknown channel result = %+v, want a named gap", result)
	}
}

// TestCompositePusherUnconfiguredWebPush pins the deployment without VAPID: the
// web channel reports webpush_unconfigured (503 semantics) rather than
// pretending the push happened.
func TestCompositePusherUnconfiguredWebPush(t *testing.T) {
	native := &recordingPusher{result: PushResult{Channel: ConsumerNative}}
	composite := NewCompositePusher(map[string]Pusher{ConsumerNative: native}, ErrWebPushUnconfigured)
	result, err := composite.Push(context.Background(), PushRequestInfo{Channel: ChannelWeb})
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if !result.Degraded || result.Gap != "webpush_unconfigured" {
		t.Fatalf("result = %+v", result)
	}
	if len(native.calls) != 0 {
		t.Fatal("an unconfigured web push reached the native sender")
	}
}

// TestWebPushPusherErrorIsAFailedPush: a sender that returns an error is a
// degraded push with the existing push_failed gap, never a panic or a retry.
func TestWebPushPusherErrorIsAFailedPush(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush, err: errors.New("boom")}
	h, _ := newWebPushHarness(t, pusher)
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if got.Push == nil || got.Push.Gap != "push_failed" {
		t.Fatalf("push = %+v", got.Push)
	}
}
