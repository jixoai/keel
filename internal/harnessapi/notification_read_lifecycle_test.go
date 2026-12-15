package harnessapi

// HTTP-level regressions from the independent review of PR #380: the
// notification read route must not block on a push fan-out, and the Ack route
// must stay answerable while one is outstanding.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/notify"
)

// blockingPusher holds every Push call until released and reports one sent
// target, so a test can measure the read path against a slow sender.
type blockingPusher struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	calls   atomic.Int32
}

func newBlockingPusher() *blockingPusher {
	return &blockingPusher{entered: make(chan struct{}, 4), release: make(chan struct{})}
}

// releaseOnce makes the test's own release and the cleanup's release coexist.
func (p *blockingPusher) releaseAll() {
	p.once.Do(func() { close(p.release) })
}

func (p *blockingPusher) Push(ctx context.Context, _ notify.PushRequestInfo) (notify.PushResult, error) {
	p.calls.Add(1)
	select {
	case p.entered <- struct{}{}:
	default:
	}
	select {
	case <-p.release:
		return notify.PushResult{Channel: notify.ChannelWebPush, Targets: []notify.PushTarget{
			{Kind: "device", ID: "device-a", Status: notify.TargetSent, StatusCode: 201},
		}}, nil
	case <-ctx.Done():
		return notify.PushResult{}, ctx.Err()
	}
}

// slowNotifyAPI builds the notification HTTP fixture over a blocking pusher and
// a window the fake clock can cross.
func slowNotifyAPI(t *testing.T) (*notifyAPI, *blockingPusher) {
	t.Helper()
	tenant, session := uuid.New(), uuid.New()
	mem := kernel.NewMemStore()
	mem.CreateSession(tenant, session)
	clock := &apiClock{now: time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)}
	pusher := newBlockingPusher()
	service := notify.NewService(notify.Options{
		Store:         notify.NewMemoryStore(),
		Committer:     kernel.New(mem, kernel.Options{}),
		Pusher:        pusher,
		Logger:        testLogger(),
		Now:           clock.Now,
		URLTTL:        30 * time.Minute,
		DefaultWindow: 10 * time.Second,
	})
	server := httptest.NewServer(New(Config{Notifications: service, Access: permitAllAccess(), Logger: testLogger()}))
	t.Cleanup(func() {
		pusher.releaseAll()
		service.WaitForSweeps()
		server.Close()
	})
	return &notifyAPI{server: server, service: service, clock: clock, tenant: tenant, session: session}, pusher
}

// TestNotificationListDoesNotBlockOnASlowSender bounds the read route: with a
// due notification and a sender that never returns, the LIST response still
// arrives quickly, and the Ack route answers while the fan-out is outstanding.
func TestNotificationListDoesNotBlockOnASlowSender(t *testing.T) {
	api, pusher := slowNotifyAPI(t)
	ack := true
	view, err := api.service.Push(context.Background(), notify.PushRequest{
		TenantID: api.tenant, SessionID: api.session, Text: "a task needs you",
		Consumers: []notify.ConsumerSpec{{
			ID: "web", Kind: notify.ConsumerClient, Online: true, Ack: &ack, ServiceWorker: true,
		}},
	})
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	api.clock.Advance(11 * time.Second)

	started := time.Now()
	var list struct {
		Count int `json:"count"`
	}
	code := doJSON(t, api.server.Client(), http.MethodGet,
		api.server.URL+"/v1/notifications?sessionId="+api.session.String(), api.tenant, nil, &list)
	if code != http.StatusOK || list.Count != 1 {
		t.Fatalf("list = %d %+v", code, list)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("GET /v1/notifications took %v with a blocked sender", elapsed)
	}

	// The detached sweep did reach the pusher.
	select {
	case <-pusher.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the background sweep never called the pusher")
	}

	// The Ack route answers while the fan-out is still outstanding.
	started = time.Now()
	var acked struct {
		Notification notify.View `json:"notification"`
		Duplicate    bool        `json:"duplicate"`
	}
	code = doJSON(t, api.server.Client(), http.MethodPost,
		api.server.URL+"/v1/notifications/"+view.NotificationID+"/ack", api.tenant,
		map[string]any{"consumerId": "web"}, &acked)
	if code != http.StatusOK || acked.Notification.Status != notify.StatusConsumed {
		t.Fatalf("ack = %d %+v", code, acked)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("POST ack took %v behind an outstanding fan-out", elapsed)
	}
}

// TestNotificationListSurvivesACancelledClient is the 500ms regression at the
// HTTP layer: the request context dies while the sweep runs, and the push still
// goes out exactly once.
func TestNotificationListSurvivesACancelledClient(t *testing.T) {
	api, pusher := slowNotifyAPI(t)
	view, err := api.service.Push(context.Background(), notify.PushRequest{
		TenantID: api.tenant, SessionID: api.session, Text: "a task needs you",
		Consumers: []notify.ConsumerSpec{{
			ID: "web", Kind: notify.ConsumerClient, Online: true, ServiceWorker: true,
		}},
	})
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	api.clock.Advance(11 * time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		api.server.URL+"/v1/notifications?sessionId="+api.session.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Tenant-ID", api.tenant.String())
	if _, err := api.server.Client().Do(request); err != nil {
		// The client gave up; the server-side work is what matters.
		t.Logf("client request ended: %v", err)
	}
	pusher.releaseAll()
	api.service.WaitForSweeps()

	got, err := api.service.Get(context.Background(), api.tenant, uuid.MustParse(view.NotificationID))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Push == nil || got.Push.Targets == nil {
		t.Fatalf("push = %+v, want a recorded target set", got.Push)
	}
	if pusher.calls.Load() != 1 {
		t.Fatalf("pusher calls = %d, want 1", pusher.calls.Load())
	}
}
