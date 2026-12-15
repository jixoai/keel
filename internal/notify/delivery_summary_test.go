package notify

// The derived delivery summary (change keel-notify-devices, #349 stage 4,
// design §4.3/§5.5). The list view carries a `delivery` object beside the raw
// `push` record, and this file pins its five shapes plus the redaction rule
// stage 1 established: a summary never carries an endpoint or key material.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestViewDeliveryPendingBeforeWindow: a freshly pushed notification has no
// attempt and a window in the future, so the summary is `pending` with an empty
// target array (always present, so a client does not distinguish null from
// empty).
func TestViewDeliveryPendingBeforeWindow(t *testing.T) {
	h := newNotifyHarness(t, Options{})
	view := h.push(t, webPushConsumer("web"))
	if view.Delivery.Status != DeliveryPending {
		t.Fatalf("delivery = %+v, want pending", view.Delivery)
	}
	if view.Delivery.AttemptedAt != nil {
		t.Fatalf("pending delivery carries an attempt time: %+v", view.Delivery)
	}
	if view.Delivery.Targets == nil || len(view.Delivery.Targets) != 0 {
		t.Fatalf("pending delivery targets = %#v, want an empty array", view.Delivery.Targets)
	}
	if view.Delivery.Counts != (DeliveryCounts{}) {
		t.Fatalf("pending delivery counts = %+v, want zero", view.Delivery.Counts)
	}
}

// TestViewDeliverySentSummarisesCounts: one sent and one skipped_online target
// derive `sent` with the per-device lines and the aggregate buckets.
func TestViewDeliverySentSummarisesCounts(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush, targets: []PushTarget{
		{Kind: "device", ID: "device-a", Status: TargetSent, StatusCode: 201},
		{Kind: "device", ID: "device-b", Status: TargetSkippedOnline},
	}}
	h := newNotifyHarness(t, Options{Pusher: pusher})
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	delivery := got.Delivery
	if delivery.Status != PushSent || delivery.Gap != "" {
		t.Fatalf("delivery = %+v, want sent with no gap", delivery)
	}
	if delivery.Channel != ChannelWebPush {
		t.Fatalf("channel = %q, want %q", delivery.Channel, ChannelWebPush)
	}
	if delivery.AttemptedAt == nil {
		t.Fatal("a recorded attempt has no attemptedAt")
	}
	if delivery.Counts.Sent != 1 || delivery.Counts.SkippedOnline != 1 ||
		delivery.Counts.Gone != 0 || delivery.Counts.Failed != 0 {
		t.Fatalf("counts = %+v", delivery.Counts)
	}
	if len(delivery.Targets) != 2 || delivery.Targets[0].DeviceID != "device-a" ||
		delivery.Targets[0].StatusCode != 201 {
		t.Fatalf("targets = %+v", delivery.Targets)
	}
}

// TestViewDeliverySkippedWhenEveryDeviceIsOnline: all targets skipped_online is
// `skipped`, not degraded, and the counts say so.
func TestViewDeliverySkippedWhenEveryDeviceIsOnline(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush, targets: []PushTarget{
		{Kind: "device", ID: "device-a", Status: TargetSkippedOnline},
	}}
	h := newNotifyHarness(t, Options{Pusher: pusher})
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	delivery := got.Delivery
	if delivery.Status != PushSkipped || delivery.Gap != "" {
		t.Fatalf("delivery = %+v, want skipped with no gap", delivery)
	}
	if delivery.Counts.SkippedOnline != 1 || delivery.Counts.Sent != 0 {
		t.Fatalf("counts = %+v, want one skippedOnline", delivery.Counts)
	}
	if len(delivery.Targets) != 1 || delivery.Targets[0].DeviceID != "device-a" ||
		delivery.Targets[0].Status != TargetSkippedOnline {
		t.Fatalf("targets = %+v", delivery.Targets)
	}
}

// TestViewDeliveryDegradedKeepsGapAndCounts: a sender that reports no sent
// target is degraded, the gap survives, and every non-sent/skipped status lands
// in the residual `failed` bucket (the four buckets always sum to len(targets)).
func TestViewDeliveryDegradedKeepsGapAndCounts(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush, targets: []PushTarget{
		{Kind: "device", ID: "device-a", Status: TargetGone, StatusCode: 410},
		{Kind: "device", ID: "device-b", Status: TargetUnauthorized, StatusCode: 401},
	}}
	h := newNotifyHarness(t, Options{Pusher: pusher})
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	delivery := got.Delivery
	if delivery.Status != PushDegraded {
		t.Fatalf("delivery = %+v, want degraded", delivery)
	}
	if delivery.Counts.Gone != 1 || delivery.Counts.Failed != 1 ||
		delivery.Counts.Sent != 0 || delivery.Counts.SkippedOnline != 0 {
		t.Fatalf("counts = %+v", delivery.Counts)
	}
	if got := delivery.Counts.Sent + delivery.Counts.SkippedOnline +
		delivery.Counts.Gone + delivery.Counts.Failed; got != len(delivery.Targets) {
		t.Fatalf("counts sum = %d, targets = %d", got, len(delivery.Targets))
	}
	if delivery.Targets[0].StatusCode != 410 || delivery.Targets[1].StatusCode != 401 {
		t.Fatalf("targets = %+v", delivery.Targets)
	}
}

// TestViewDeliveryConsumedAfterAck: an ack before the window consumes the
// notification, so no push runs and the summary is `consumed`.
func TestViewDeliveryConsumedAfterAck(t *testing.T) {
	h := newNotifyHarness(t, Options{})
	view := h.push(t, webPushConsumer("web"))
	if _, _, err := h.service.Ack(context.Background(), h.scope.TenantID,
		uuid.MustParse(view.NotificationID), "web", "owner@example.test", ChannelAPI); err != nil {
		t.Fatalf("ack: %v", err)
	}
	got, err := h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Delivery.Status != DeliveryConsumed || got.Delivery.Gap != "" {
		t.Fatalf("delivery = %+v, want consumed", got.Delivery)
	}
	if got.Delivery.AttemptedAt != nil {
		t.Fatalf("consumed delivery claims an attempt: %+v", got.Delivery)
	}
}

// TestViewDeliveryUnknownAfterCrash: a claimed row with no record (the process
// died mid-push) summarises as degraded with the same gap the successor writes
// into the raw record, so the two never disagree.
func TestViewDeliveryUnknownAfterCrash(t *testing.T) {
	h := newNotifyHarness(t, Options{})
	view := h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if claimed, err := h.store.ClaimPush(context.Background(), h.scope.TenantID,
		uuid.MustParse(view.NotificationID), h.clock.Now()); err != nil || !claimed {
		t.Fatalf("claim = %v err=%v", claimed, err)
	}
	got, err := h.service.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Delivery.Status != PushDegraded || got.Delivery.Gap != "push_result_unknown" {
		t.Fatalf("delivery = %+v, want degraded/push_result_unknown", got.Delivery)
	}
	// The successor records the same gap; the summary follows the record.
	successor := NewService(Options{
		Store: h.store, Committer: h.kernel, Pusher: h.pusher, Now: h.clock.Now,
	})
	if err := successor.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err = successor.Get(context.Background(), h.scope.TenantID, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatalf("get after sweep: %v", err)
	}
	if got.Push == nil || got.Push.Gap != "push_result_unknown" {
		t.Fatalf("push record = %+v", got.Push)
	}
	if got.Delivery.Gap != got.Push.Gap || got.Delivery.Status != got.Push.Status {
		t.Fatalf("summary %+v disagrees with record %+v", got.Delivery, got.Push)
	}
}

// TestViewDeliveryJSONShape pins the wire shape of the summary: the exact key
// names a client reads, the counts object present at all times, and no endpoint,
// p256dh or auth anywhere in the encoded view.
func TestViewDeliveryJSONShape(t *testing.T) {
	pusher := &pushTargetsPusher{channel: ChannelWebPush, targets: []PushTarget{
		{Kind: "device", ID: "device-a", Status: TargetSent, StatusCode: 201},
		{Kind: "device", ID: "device-b", Status: TargetSkippedOnline},
	}}
	h := newNotifyHarness(t, Options{Pusher: pusher})
	h.push(t, webPushConsumer("web"))
	h.clock.Advance(11 * time.Second)
	if err := h.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := h.service.List(context.Background(), h.scope.TenantID, &h.scope.SessionID, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("list = %d err=%v", len(rows), err)
	}
	raw, err := json.Marshal(rows[0])
	if err != nil {
		t.Fatalf("marshal view: %v", err)
	}
	var body struct {
		Push *struct {
			Status  string `json:"status"`
			Channel string `json:"channel"`
		} `json:"push"`
		Delivery struct {
			Status      string  `json:"status"`
			Channel     string  `json:"channel"`
			Gap         string  `json:"gap"`
			AttemptedAt *string `json:"attemptedAt"`
			Counts      struct {
				Sent          int `json:"sent"`
				SkippedOnline int `json:"skippedOnline"`
				Gone          int `json:"gone"`
				Failed        int `json:"failed"`
			} `json:"counts"`
			Targets []struct {
				DeviceID   string `json:"deviceId"`
				Status     string `json:"status"`
				StatusCode int    `json:"statusCode"`
			} `json:"targets"`
		} `json:"delivery"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("unmarshal view: %v", err)
	}
	if body.Push == nil || body.Push.Status != PushSent || body.Push.Channel != ChannelWebPush {
		t.Fatalf("raw push = %+v", body.Push)
	}
	if body.Delivery.Status != PushSent || body.Delivery.Channel != ChannelWebPush ||
		body.Delivery.AttemptedAt == nil {
		t.Fatalf("delivery = %+v", body.Delivery)
	}
	if body.Delivery.Counts.Sent != 1 || body.Delivery.Counts.SkippedOnline != 1 {
		t.Fatalf("counts = %+v", body.Delivery.Counts)
	}
	if len(body.Delivery.Targets) != 2 || body.Delivery.Targets[0].DeviceID != "device-a" ||
		body.Delivery.Targets[0].StatusCode != 201 {
		t.Fatalf("targets = %+v", body.Delivery.Targets)
	}
	for _, forbidden := range []string{"endpoint", "p256dh", "auth", "Endpoint", "P256DH"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("view JSON leaks %q: %s", forbidden, raw)
		}
	}
}

// TestDeliveryGoldenJSON pins the exact serialized summary for the five states
// (design §4.3, tasks 4.2): pending, sent, degraded, skipped and consumed.
// Counting on the struct field order, so an accidental tag or field change is a
// visible diff instead of a silent wire change.
func TestDeliveryGoldenJSON(t *testing.T) {
	at := time.Date(2026, 12, 15, 10, 0, 30, 0, time.UTC)
	attempted := at
	cases := []struct {
		name string
		row  Notification
		want string
	}{
		{
			name: "pending",
			row:  Notification{Status: StatusCreated},
			want: `{"status":"pending","channel":"","gap":"","counts":{"sent":0,"skippedOnline":0,"gone":0,"failed":0},"targets":[]}`,
		},
		{
			name: "sent",
			row: Notification{Status: StatusDelivered, PushAttemptedAt: &attempted, Push: &PushRecord{
				Status: PushSent, Channel: ChannelWebPush, At: at,
				Targets: []PushTarget{
					{Kind: "device", ID: "device-a", Status: TargetSent, StatusCode: 201},
					{Kind: "device", ID: "device-b", Status: TargetSkippedOnline},
				},
			}},
			want: `{"status":"sent","channel":"webpush","gap":"","attemptedAt":"2026-12-15T10:00:30Z","counts":{"sent":1,"skippedOnline":1,"gone":0,"failed":0},"targets":[{"deviceId":"device-a","status":"sent","statusCode":201},{"deviceId":"device-b","status":"skipped_online"}]}`,
		},
		{
			name: "degraded",
			row: Notification{Status: StatusDelivered, PushAttemptedAt: &attempted, Push: &PushRecord{
				Status: PushDegraded, Channel: ChannelWebPush, Gap: "webpush_no_devices", Degraded: true, At: at,
			}},
			want: `{"status":"degraded","channel":"webpush","gap":"webpush_no_devices","attemptedAt":"2026-12-15T10:00:30Z","counts":{"sent":0,"skippedOnline":0,"gone":0,"failed":0},"targets":[]}`,
		},
		{
			name: "skipped",
			row: Notification{Status: StatusDelivered, PushAttemptedAt: &attempted, Push: &PushRecord{
				Status: PushSkipped, Channel: ChannelWebPush, At: at,
				Targets: []PushTarget{{Kind: "device", ID: "device-a", Status: TargetSkippedOnline}},
			}},
			want: `{"status":"skipped","channel":"webpush","gap":"","attemptedAt":"2026-12-15T10:00:30Z","counts":{"sent":0,"skippedOnline":1,"gone":0,"failed":0},"targets":[{"deviceId":"device-a","status":"skipped_online"}]}`,
		},
		{
			name: "consumed",
			row:  Notification{Status: StatusConsumed},
			want: `{"status":"consumed","channel":"","gap":"","counts":{"sent":0,"skippedOnline":0,"gone":0,"failed":0},"targets":[]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.row.View(nil, false).Delivery)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(raw) != tc.want {
				t.Fatalf("delivery JSON =\n%s\nwant\n%s", raw, tc.want)
			}
		})
	}
}
