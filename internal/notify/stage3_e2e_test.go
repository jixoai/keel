package notify_test

// One end-to-end delivery through the real Service and the real webpush Pusher
// (change keel-notify-devices, #349 stage 3): the plan selects `web`, the service
// claims once, the sender fans out to a fake push service, and the durable
// record carries `webpush` plus the per-device targets. This is the chain the
// package unit tests split apart; it lives here as an external test because
// webpush imports notify.

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/webpush"
)

// recordingPushService is the push-service stand-in: it records every request and
// answers per endpoint.
type recordingPushService struct {
	requests []webpush.Request
	byPath   map[string]webpush.Response
}

func (r *recordingPushService) Do(_ context.Context, request webpush.Request) webpush.Response {
	r.requests = append(r.requests, request)
	if response, ok := r.byPath[request.Endpoint]; ok {
		return response
	}
	return webpush.Response{StatusCode: 201}
}

// publicResolver claims every test host resolves to a public address, so the
// delivery-time policy runs without real DNS.
func publicResolver() notify.EndpointResolver {
	return func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
	}
}

// stage3Clock is a mutable clock so the ack window can pass deterministically.
// stage3Clock is a race-safe fake clock (the read path sweeps in the background).
type stage3Clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *stage3Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *stage3Clock) advance(by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(by)
}

// stage3Presence marks named devices online for this session.
type stage3Presence struct{ online map[string]bool }

func (p stage3Presence) DeviceOnlineForSession(_ uuid.UUID, _ uuid.UUID, _ uuid.UUID, deviceID string) bool {
	return p.online[deviceID]
}

func stage3Device(t *testing.T, tenant, account uuid.UUID, deviceID, endpoint string, at time.Time) store.NotificationDeviceRecord {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate the device key: %v", err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatalf("generate auth: %v", err)
	}
	return store.NotificationDeviceRecord{
		TenantID: tenant, AccountID: account, DeviceID: deviceID, Platform: "web",
		Endpoint:  endpoint,
		P256DH:    base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		Auth:      base64.RawURLEncoding.EncodeToString(auth),
		CreatedAt: at, LastSeenAt: at,
	}
}

func stage3VAPID(t *testing.T) *webpush.VAPID {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate the VAPID key: %v", err)
	}
	vapid, err := webpush.NewVAPID(webpush.VAPIDOptions{
		PublicKey:  base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		PrivateKey: base64.RawURLEncoding.EncodeToString(key.Bytes()),
		Subject:    "mailto:push@example.test",
	})
	if err != nil {
		t.Fatalf("NewVAPID: %v", err)
	}
	return vapid
}

// stage3Harness builds the whole chain over a real SQLite store: one online
// device (skipped) and one offline device answered 410 (gone and disabled).
func stage3Harness(t *testing.T) (*notify.Service, *recordingPushService, *store.Store, *kernel.Kernel,
	*uuid.UUID, *uuid.UUID, *stage3Clock) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, account, session := uuid.New(), uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "notify-e2e-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	clock := &stage3Clock{now: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)}
	if _, err := st.UpsertNotificationDevice(ctx, stage3Device(t, tenant, account,
		"device-a", "https://push.example.test/a", clock.now)); err != nil {
		t.Fatalf("upsert device-a: %v", err)
	}
	if _, err := st.UpsertNotificationDevice(ctx, stage3Device(t, tenant, account,
		"device-b", "https://push.example.test/b", clock.now)); err != nil {
		t.Fatalf("upsert device-b: %v", err)
	}
	pushService := &recordingPushService{byPath: map[string]webpush.Response{
		"https://push.example.test/b": {StatusCode: 410},
	}}
	pusher, err := webpush.NewPusher(webpush.Options{
		Devices:  notify.NewDeviceStore(st),
		Presence: stage3Presence{online: map[string]bool{"device-a": true}},
		AccountOfSession: func(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
			return account, nil
		},
		VAPID:    stage3VAPID(t),
		Sender:   pushService,
		Resolver: publicResolver(),
		Now:      clock.Now,
	})
	if err != nil {
		t.Fatalf("NewPusher: %v", err)
	}
	mem := kernel.NewMemStore()
	mem.CreateSession(tenant, session)
	committer := kernel.New(mem, kernel.Options{})
	service := notify.NewService(notify.Options{
		Store:     notify.NewMemoryStore(),
		Devices:   notify.NewDeviceStore(st),
		Committer: committer,
		Pusher: notify.NewCompositePusher(map[string]notify.Pusher{
			notify.ChannelWeb: pusher,
		}, nil),
		Now:           clock.Now,
		DefaultWindow: 2 * time.Second,
	})
	return service, pushService, st, committer, &tenant, &session, clock
}

// TestStage3EndToEndOneOnlineOneOffline is the whole-chain proof: one claimed
// attempt, one HTTP request (the online device gets none), the 410 disables that
// device, and the record carries `webpush` with both target statuses.
func TestStage3EndToEndOneOnlineOneOffline(t *testing.T) {
	service, pushService, st, committer, tenant, session, clock := stage3Harness(t)
	ctx := context.Background()
	ack := true
	view, err := service.Push(ctx, notify.PushRequest{
		TenantID: *tenant, SessionID: *session, Text: "a task needs you",
		Consumers: []notify.ConsumerSpec{{
			ID: "web", Kind: notify.ConsumerClient, Online: true, Ack: &ack, ServiceWorker: true,
		}},
	})
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if !view.Created {
		t.Fatal("the notification was not created")
	}
	// Before the window: no claim, no request.
	if err := service.Sweep(ctx); err != nil {
		t.Fatalf("sweep before the window: %v", err)
	}
	if len(pushService.requests) != 0 {
		t.Fatalf("requests before the window = %d, want 0", len(pushService.requests))
	}
	clock.advance(3 * time.Second)
	if err := service.Sweep(ctx); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(pushService.requests) != 1 {
		t.Fatalf("requests = %d, want 1 (only the offline device)", len(pushService.requests))
	}
	if pushService.requests[0].Endpoint != "https://push.example.test/b" {
		t.Fatalf("request endpoint = %q, want device-b", pushService.requests[0].Endpoint)
	}
	got, err := service.Get(ctx, *tenant, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Push == nil || got.Push.Channel != notify.ChannelWebPush {
		t.Fatalf("push = %+v, want channel webpush", got.Push)
	}
	if len(got.Push.Targets) != 2 {
		t.Fatalf("targets = %+v", got.Push.Targets)
	}
	statuses := map[string]string{}
	for _, target := range got.Push.Targets {
		statuses[target.ID] = target.Status
	}
	if statuses["device-a"] != notify.TargetSkippedOnline || statuses["device-b"] != notify.TargetGone {
		t.Fatalf("statuses = %+v", statuses)
	}
	// A 410 is the only answer that disables: the record says gone and the row
	// is disabled with the push_gone reason.
	rows, cursor, err := st.ListNotificationDevices(ctx, *tenant, uuid.Nil, true, nil, 10)
	if err != nil || cursor != "" {
		t.Fatalf("list: %v", err)
	}
	var reasons []string
	for _, row := range rows {
		if row.DeviceID == "device-b" {
			if row.DisabledAt == nil || row.DisabledReason != "push_gone" {
				t.Fatalf("device-b row = %+v, want disabled with push_gone", row)
			}
			reasons = append(reasons, row.DisabledReason)
		}
	}
	if len(reasons) != 1 {
		t.Fatalf("device-b disabled reasons = %v", reasons)
	}
	// The durable fact carries the target set too.
	events, err := committer.LoadEvents(ctx, kernel.Scope{TenantID: *tenant, SessionID: *session}, 0, 50)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	var pushEvents int
	for _, event := range events {
		if event.Kind == kernel.KindNotificationPushSent {
			pushEvents++
			if err := json.Unmarshal(event.Payload, &map[string]any{}); err != nil {
				t.Fatalf("push event is not JSON: %v", err)
			}
			for _, needle := range []string{`"targets"`, `"device-b"`, `"gone"`, `"skipped_online"`, `"webpush"`} {
				if !strings.Contains(string(event.Payload), needle) {
					t.Fatalf("push event payload lacks %s: %s", needle, event.Payload)
				}
			}
		}
	}
	if pushEvents != 1 {
		t.Fatalf("push events = %d, want 1", pushEvents)
	}
	// A later sweep does not push again.
	clock.advance(time.Hour)
	if err := service.Sweep(ctx); err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if len(pushService.requests) != 1 {
		t.Fatalf("requests after the second sweep = %d, want 1", len(pushService.requests))
	}
}
