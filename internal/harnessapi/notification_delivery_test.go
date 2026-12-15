package harnessapi

// GET /v1/notifications carries the derived delivery summary (change
// keel-notify-devices, #349 stage 4, tasks 5.4). This file pins the four
// recorded shapes plus the two recordless ones over the real HTTP route, so a
// web client reading the wire document can tell them apart without parsing the
// raw push record.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/notify"
)

// shapePusher answers by the notification text, so one service can produce the
// shapes the list route must render.
type shapePusher struct{}

func (shapePusher) Push(_ context.Context, req notify.PushRequestInfo) (notify.PushResult, error) {
	switch req.Text {
	case "sent":
		return notify.PushResult{Channel: notify.ChannelWebPush, Targets: []notify.PushTarget{
			{Kind: "device", ID: "device-a", Status: notify.TargetSent, StatusCode: 201},
			{Kind: "device", ID: "device-b", Status: notify.TargetSkippedOnline},
		}}, nil
	case "skipped":
		return notify.PushResult{Channel: notify.ChannelWebPush, Targets: []notify.PushTarget{
			{Kind: "device", ID: "device-a", Status: notify.TargetSkippedOnline},
		}}, nil
	case "degraded":
		return notify.PushResult{Channel: notify.ChannelWebPush, Degraded: true, Gap: "webpush_no_devices"}, nil
	case "gone":
		return notify.PushResult{Channel: notify.ChannelWebPush, Targets: []notify.PushTarget{
			{Kind: "device", ID: "device-a", Status: notify.TargetGone, StatusCode: 410},
		}}, nil
	default:
		return notify.PushResult{Channel: notify.ChannelWebPush}, nil
	}
}

// deliveryAPI builds the notification HTTP fixture over the shape pusher.
type deliveryAPI struct {
	server  *httptest.Server
	service *notify.Service
	store   *notify.MemoryStore
	clock   *apiClock
	tenant  uuid.UUID
	session uuid.UUID
}

func newDeliveryAPI(t *testing.T) *deliveryAPI {
	t.Helper()
	tenant, session := uuid.New(), uuid.New()
	mem := kernel.NewMemStore()
	mem.CreateSession(tenant, session)
	clock := &apiClock{now: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)}
	store := notify.NewMemoryStore()
	service := notify.NewService(notify.Options{
		Store:         store,
		Committer:     kernel.New(mem, kernel.Options{}),
		Pusher:        shapePusher{},
		Logger:        testLogger(),
		Now:           clock.Now,
		URLTTL:        30 * time.Minute,
		DefaultWindow: 10 * time.Second,
	})
	server := httptest.NewServer(New(Config{Notifications: service, Access: permitAllAccess(), Logger: testLogger()}))
	t.Cleanup(func() {
		// The read route detaches its sweep; join it before the server closes so
		// the fixture never leaves a goroutine behind.
		service.WaitForSweeps()
		server.Close()
	})
	return &deliveryAPI{server: server, service: service, store: store, clock: clock, tenant: tenant, session: session}
}

func (a *deliveryAPI) push(t *testing.T, text string) notify.View {
	t.Helper()
	view, err := a.service.Push(context.Background(), notify.PushRequest{
		TenantID: a.tenant, SessionID: a.session, Text: text,
		Consumers: []notify.ConsumerSpec{{
			ID: "web", Kind: notify.ConsumerClient, Online: true, ServiceWorker: true,
		}},
	})
	if err != nil {
		t.Fatalf("push %q: %v", text, err)
	}
	return view
}

// listedNotification is the wire row a list client reads. Delivery is decoded
// typed; the raw object is kept so a test can assert the redaction rule over the
// bytes the server actually wrote.
type listedNotification struct {
	Text     string             `json:"text"`
	Push     *notify.PushRecord `json:"push"`
	Delivery notify.Delivery    `json:"delivery"`
}

// list reads the route. It waits for the detached sweep the first read triggers,
// then reads again so the assertions see the recorded shapes deterministically.
func (a *deliveryAPI) list(t *testing.T) ([]listedNotification, []byte) {
	t.Helper()
	url := a.server.URL + "/v1/notifications?sessionId=" + a.session.String()
	var first struct {
		Count         int                  `json:"count"`
		Notifications []listedNotification `json:"notifications"`
	}
	if code := doJSON(t, a.server.Client(), http.MethodGet, url, a.tenant, nil, &first); code != http.StatusOK {
		t.Fatalf("first list = %d", code)
	}
	a.service.WaitForSweeps()

	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Tenant-ID", a.tenant.String())
	response, err := a.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Count         int                  `json:"count"`
		Notifications []listedNotification `json:"notifications"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode list: %v body=%s", err, raw)
	}
	return body.Notifications, raw
}

// byText indexes the rows on the fixture's stable handle (the notification text).
func byText(t *testing.T, rows []listedNotification) map[string]listedNotification {
	t.Helper()
	out := make(map[string]listedNotification, len(rows))
	for _, row := range rows {
		out[row.Text] = row
	}
	return out
}

// TestNotificationListCarriesDeliverySummaries is tasks 5.4: every notification
// on the list carries a delivery summary, and the recorded shapes (sent,
// skipped, degraded-by-gap, degraded-by-targets, unknown-after-claim) are
// distinguishable on the wire.
func TestNotificationListCarriesDeliverySummaries(t *testing.T) {
	api := newDeliveryAPI(t)
	sent := api.push(t, "sent")
	api.push(t, "skipped")
	api.push(t, "degraded")
	api.push(t, "gone")
	crashed := api.push(t, "crashed")
	api.clock.Advance(11 * time.Second)
	// Simulate a process that claimed the push and died before recording it: the
	// next sweep writes push_result_unknown (the "unknown" record shape).
	if claimed, err := api.store.ClaimPush(context.Background(), api.tenant,
		uuid.MustParse(crashed.NotificationID), api.clock.Now()); err != nil || !claimed {
		t.Fatalf("claim = %v err=%v", claimed, err)
	}

	rows, raw := api.list(t)
	if len(rows) != 5 {
		t.Fatalf("list carried %d notifications, want 5: %s", len(rows), raw)
	}
	indexed := byText(t, rows)

	assertShape := func(text, wantStatus, wantGap string) notify.Delivery {
		t.Helper()
		row, present := indexed[text]
		if !present {
			t.Fatalf("%q is missing from the list", text)
		}
		delivery := row.Delivery
		if delivery.Status != wantStatus {
			t.Fatalf("%q status = %q, want %q (%+v)", text, delivery.Status, wantStatus, delivery)
		}
		if delivery.Gap != wantGap {
			t.Fatalf("%q gap = %q, want %q", text, delivery.Gap, wantGap)
		}
		if row.Push == nil {
			t.Fatalf("%q has a summary but no raw push record", text)
		}
		if delivery.Channel != row.Push.Channel {
			t.Fatalf("%q summary channel %q disagrees with the record %q",
				text, delivery.Channel, row.Push.Channel)
		}
		return delivery
	}
	// At least one target sent -> sent; every target online -> skipped; a named
	// deployment gap -> degraded with that gap; targets with no send -> degraded
	// with the sender's fallback gap and the target statuses visible; a claim
	// without a record -> the successor's push_result_unknown.
	sentDelivery := assertShape("sent", notify.PushSent, "")
	skipped := assertShape("skipped", notify.PushSkipped, "")
	degraded := assertShape("degraded", notify.PushDegraded, "webpush_no_devices")
	gone := assertShape("gone", notify.PushDegraded, "webpush_failed")
	unknown := assertShape("crashed", notify.PushDegraded, "push_result_unknown")
	if skipped.Counts.SkippedOnline != 1 {
		t.Fatalf("skipped counts = %+v", skipped.Counts)
	}
	if degraded.Counts != (notify.DeliveryCounts{}) {
		t.Fatalf("a gap-only degradation has targets: %+v", degraded.Counts)
	}
	if gone.Counts.Gone != 1 || len(gone.Targets) != 1 || gone.Targets[0].StatusCode != 410 {
		t.Fatalf("gone summary = %+v", gone)
	}
	if unknown.Gap != "push_result_unknown" || len(unknown.Targets) != 0 {
		t.Fatalf("unknown summary = %+v", unknown)
	}

	if sentDelivery.Counts.Sent != 1 || sentDelivery.Counts.SkippedOnline != 1 ||
		len(sentDelivery.Targets) != 2 {
		t.Fatalf("sent summary = %+v", sentDelivery)
	}
	if sentDelivery.Targets[0].DeviceID != "device-a" || sentDelivery.Targets[0].StatusCode != 201 {
		t.Fatalf("sent target = %+v", sentDelivery.Targets[0])
	}
	if sentDelivery.AttemptedAt == nil {
		t.Fatal("a recorded attempt has no attemptedAt on the wire")
	}

	// The raw push record stays for callers that read it, and it agrees with the
	// summary (a client must never see two answers).
	got, err := api.service.Get(context.Background(), api.tenant, uuid.MustParse(sent.NotificationID))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Push == nil || got.Push.Status != notify.PushSent {
		t.Fatalf("raw push = %+v", got.Push)
	}
}

// TestNotificationListDeliveryIsPendingThenConsumed pins the two recordless
// shapes over HTTP: a fresh notification is pending, and an ack before the
// window makes it consumed.
func TestNotificationListDeliveryIsPendingThenConsumed(t *testing.T) {
	api := newDeliveryAPI(t)
	api.push(t, "sent")
	consumed := api.push(t, "consumed")
	// Consumed before any sweep runs: an ack inside the window.
	if _, _, err := api.service.Ack(context.Background(), api.tenant,
		uuid.MustParse(consumed.NotificationID), "web", "owner@example.test", notify.ChannelAPI); err != nil {
		t.Fatalf("ack: %v", err)
	}
	rows, raw := api.list(t)
	if len(rows) != 2 {
		t.Fatalf("list carried %d notifications: %s", len(rows), raw)
	}
	indexed := byText(t, rows)
	if got := indexed["sent"].Delivery; got.Status != notify.DeliveryPending {
		t.Fatalf("pending summary = %+v", got)
	} else if got.AttemptedAt != nil {
		t.Fatalf("pending summary claims an attempt: %+v", got)
	}
	if got := indexed["consumed"].Delivery; got.Status != notify.DeliveryConsumed {
		t.Fatalf("consumed summary = %+v", got)
	} else if got.Gap != "" || got.AttemptedAt != nil {
		t.Fatalf("consumed summary carries attempt facts: %+v", got)
	}
}

// TestNotificationListDeliveryLeaksNoSubscriptionFacts is the stage-1 redaction
// rule kept for stage 4: the summary and the raw push record carry a device id
// and a status, never an endpoint or key material.
func TestNotificationListDeliveryLeaksNoSubscriptionFacts(t *testing.T) {
	api := newDeliveryAPI(t)
	api.push(t, "sent")
	api.clock.Advance(11 * time.Second)
	rows, raw := api.list(t)
	if len(rows) != 1 {
		t.Fatalf("list carried %d notifications: %s", len(rows), raw)
	}
	for _, forbidden := range []string{"endpoint", "p256dh", "auth", "Endpoint", "P256DH"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("the list leaks %q: %s", forbidden, raw)
		}
	}
}
