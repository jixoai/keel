package webpush

// Delivery coverage for the Pusher: one target per device, the status taxonomy
// of design §3.4, the 410 auto-disable, online devices skipped, the all-online
// skip, the account resolution (created_by over the Bot owner), the fan-out
// deadline and the endpoint policy at delivery time.

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/store"
)

// fakeDevices is the subscription seam: one active list per (tenant, account)
// and a recorded gone write.
type fakeDevices struct {
	mu      sync.Mutex
	active  []store.NotificationDeviceRecord
	listErr error
	gone    []string
	goneErr error
}

func (f *fakeDevices) ListActiveNotificationDevices(context.Context, uuid.UUID, uuid.UUID) ([]store.NotificationDeviceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	return append([]store.NotificationDeviceRecord(nil), f.active...), nil
}

func (f *fakeDevices) MarkNotificationDeviceGone(_ context.Context, _ uuid.UUID, deviceID string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.goneErr != nil {
		return f.goneErr
	}
	f.gone = append(f.gone, deviceID)
	return nil
}

// fakePresence decides online per (account, device, session).
type fakePresence struct {
	mu     sync.Mutex
	online map[string]bool
}

func (f *fakePresence) DeviceOnlineForSession(_ uuid.UUID, accountID, sessionID uuid.UUID, deviceID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.online[deviceID+"@"+sessionID.String()+"#"+accountID.String()]
}

func (f *fakePresence) set(accountID, sessionID uuid.UUID, deviceID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.online == nil {
		f.online = map[string]bool{}
	}
	f.online[deviceID+"@"+sessionID.String()+"#"+accountID.String()] = true
}

// fakeSender records requests and answers by endpoint path, so two devices in
// one fan-out (which run concurrently) keep deterministic outcomes. An endpoint
// with no entry is a 201. A non-empty queue answers in arrival order and takes
// precedence, for the single-device tests.
type fakeSender struct {
	mu       sync.Mutex
	requests []Request
	answers  []Response
	byPath   map[string]Response
}

func (f *fakeSender) Do(_ context.Context, request Request) Response {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, request)
	if response, ok := f.byPath[request.Endpoint]; ok {
		return response
	}
	if len(f.answers) == 0 {
		return Response{StatusCode: 201}
	}
	answer := f.answers[0]
	f.answers = f.answers[1:]
	return answer
}

func (f *fakeSender) calls() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.requests...)
}

// resolverAlways returns one public address so the delivery-time policy passes
// without real DNS.
func resolverAlways(addresses ...string) notify.EndpointResolver {
	return func(context.Context, string) ([]net.IPAddr, error) {
		out := make([]net.IPAddr, 0, len(addresses))
		for _, raw := range addresses {
			ip := net.ParseIP(raw)
			if ip == nil {
				return nil, errors.New("bad test address")
			}
			out = append(out, net.IPAddr{IP: ip})
		}
		return out, nil
	}
}

// testDevice builds one active subscription with fresh key material.
func testDevice(t *testing.T, accountID uuid.UUID, deviceID, endpoint string) store.NotificationDeviceRecord {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate the device key: %v", err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatalf("generate auth: %v", err)
	}
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	return store.NotificationDeviceRecord{
		TenantID: testTenant, AccountID: accountID, DeviceID: deviceID, Platform: "web",
		Endpoint:  endpoint,
		P256DH:    base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		Auth:      base64.RawURLEncoding.EncodeToString(auth),
		CreatedAt: now, LastSeenAt: now,
	}
}

var (
	testTenant  = uuid.MustParse("aaaaaaaa-1111-1111-1111-111111111111")
	testSession = uuid.MustParse("bbbbbbbb-2222-2222-2222-222222222222")
	testAccount = uuid.MustParse("cccccccc-3333-3333-3333-333333333333")
	testBot     = uuid.MustParse("dddddddd-4444-4444-4444-444444444444")
)

// pusherFor builds a Pusher over fakes and a fixed clock.
func pusherFor(t *testing.T, devices *fakeDevices, presence *fakePresence, sender Sender,
	account uuid.UUID) (*Pusher, *vapidClock) {
	t.Helper()
	clock := &vapidClock{now: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)}
	vapid := newTestVAPIDAt(t, clock.Now)
	pusher, err := NewPusher(Options{
		Devices:  devices,
		Presence: presence,
		AccountOfSession: func(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
			return account, nil
		},
		VAPID:    vapid,
		Sender:   sender,
		Resolver: resolverAlways("93.184.216.34"),
		Now:      clock.Now,
		TTL:      10, Urgency: "high",
		RequestTimeout: 5 * time.Second, FanoutDeadline: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewPusher: %v", err)
	}
	return pusher, clock
}

func newTestVAPIDAt(t *testing.T, now func() time.Time) *VAPID {
	t.Helper()
	publicKey, privateKey, _ := testVAPIDKeys(t)
	vapid, err := NewVAPID(VAPIDOptions{
		PublicKey: publicKey, PrivateKey: privateKey, Subject: "mailto:push@example.test", Now: now,
	})
	if err != nil {
		t.Fatalf("NewVAPID: %v", err)
	}
	return vapid
}

func pushInfo() notify.PushRequestInfo {
	return notify.PushRequestInfo{
		NotificationID: "b7d1c2a4-0000-0000-0000-000000000000",
		TenantID:       testTenant.String(), SessionID: testSession.String(),
		Title: "Task needs you", Text: "a task needs you",
		Channel: notify.ChannelWeb,
	}
}

// targetsOf indexes a result's targets by device id.
func targetsOf(t *testing.T, result notify.PushResult) map[string]notify.PushTarget {
	t.Helper()
	out := make(map[string]notify.PushTarget, len(result.Targets))
	for _, target := range result.Targets {
		out[target.ID] = target
	}
	return out
}

func TestPushClassifiesEveryStatusCode(t *testing.T) {
	for name, tc := range map[string]struct {
		response Response
		want     string
	}{
		"201 created":      {Response{StatusCode: 201}, notify.TargetSent},
		"202 accepted":     {Response{StatusCode: 202}, notify.TargetSent},
		"204 no content":   {Response{StatusCode: 204}, notify.TargetSent},
		"410 gone":         {Response{StatusCode: 410}, notify.TargetGone},
		"404 missing":      {Response{StatusCode: 404}, notify.TargetGone},
		"401 unauthorized": {Response{StatusCode: 401}, notify.TargetUnauthorized},
		"403 forbidden":    {Response{StatusCode: 403}, notify.TargetUnauthorized},
		"413 too large":    {Response{StatusCode: 413}, notify.TargetTooLarge},
		"429 rate limited": {Response{StatusCode: 429}, notify.TargetRateLimited},
		"500 server error": {Response{StatusCode: 500}, notify.TargetFailed},
		"503 unavailable":  {Response{StatusCode: 503}, notify.TargetFailed},
		"timeout":          {Response{Error: context.DeadlineExceeded}, notify.TargetFailed},
	} {
		if got := classifyResponse(tc.response); got != tc.want {
			t.Fatalf("%s: classify = %q, want %q", name, got, tc.want)
		}
	}
}

func TestPushSendsOneTargetPerOfflineDevice(t *testing.T) {
	account := testAccount
	devices := &fakeDevices{active: []store.NotificationDeviceRecord{
		testDevice(t, account, "device-a", "https://push.example.test/a"),
		testDevice(t, account, "device-b", "https://push.example.test/b"),
	}}
	sender := &fakeSender{byPath: map[string]Response{
		"https://push.example.test/a": {StatusCode: 201},
		"https://push.example.test/b": {StatusCode: 202},
	}}
	pusher, _ := pusherFor(t, devices, &fakePresence{}, sender, account)
	result, err := pusher.Push(context.Background(), pushInfo())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if result.Channel != notify.ChannelWebPush {
		t.Fatalf("channel = %q, want %q", result.Channel, notify.ChannelWebPush)
	}
	targets := targetsOf(t, result)
	if targets["device-a"].Status != notify.TargetSent || targets["device-a"].StatusCode != 201 {
		t.Fatalf("device-a = %+v", targets["device-a"])
	}
	if targets["device-b"].Status != notify.TargetSent || targets["device-b"].StatusCode != 202 {
		t.Fatalf("device-b = %+v", targets["device-b"])
	}
	calls := sender.calls()
	if len(calls) != 2 {
		t.Fatalf("requests = %d, want 2", len(calls))
	}
	for _, request := range calls {
		// The request carries the RFC 8291 encoding and the RFC 8292 header.
		if request.Headers["Content-Encoding"] != "aes128gcm" {
			t.Fatalf("Content-Encoding = %q", request.Headers["Content-Encoding"])
		}
		if request.Headers["TTL"] != "10" || request.Headers["Urgency"] != "high" {
			t.Fatalf("TTL/Urgency = %q/%q", request.Headers["TTL"], request.Headers["Urgency"])
		}
		if got := request.Headers["Authorization"]; len(got) < len("vapid t=") ||
			got[:len("vapid t=")] != "vapid t=" {
			t.Fatalf("Authorization = %q", got)
		}
		if request.Origin != "https://push.example.test" {
			t.Fatalf("origin = %q", request.Origin)
		}
		if len(request.Body) <= 86 {
			t.Fatalf("body is %d bytes, want the record header plus ciphertext", len(request.Body))
		}
	}
}

// TestPushGoneDisablesTheDevice is the 410/404 auto-disable: the device is
// written gone and reported `gone`.
func TestPushGoneDisablesTheDevice(t *testing.T) {
	account := testAccount
	devices := &fakeDevices{active: []store.NotificationDeviceRecord{
		testDevice(t, account, "device-a", "https://push.example.test/a"),
	}}
	sender := &fakeSender{answers: []Response{{StatusCode: 410}}}
	pusher, _ := pusherFor(t, devices, &fakePresence{}, sender, account)
	result, err := pusher.Push(context.Background(), pushInfo())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	targets := targetsOf(t, result)
	if targets["device-a"].Status != notify.TargetGone || targets["device-a"].StatusCode != 410 {
		t.Fatalf("device-a = %+v", targets["device-a"])
	}
	devices.mu.Lock()
	gone := append([]string(nil), devices.gone...)
	devices.mu.Unlock()
	if len(gone) != 1 || gone[0] != "device-a" {
		t.Fatalf("gone writes = %+v, want device-a once", gone)
	}
	// A 401 keeps the device (a key rotation, not a dead subscription).
	devices = &fakeDevices{active: []store.NotificationDeviceRecord{
		testDevice(t, account, "device-a", "https://push.example.test/a"),
	}}
	sender = &fakeSender{answers: []Response{{StatusCode: 401}}}
	pusher, _ = pusherFor(t, devices, &fakePresence{}, sender, account)
	result, err = pusher.Push(context.Background(), pushInfo())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if targets := targetsOf(t, result); targets["device-a"].Status != notify.TargetUnauthorized {
		t.Fatalf("401 target = %+v", targets["device-a"])
	}
	if len(devices.gone) != 0 {
		t.Fatalf("a 401 disabled a device: %+v", devices.gone)
	}
}

func TestPushSkipsOnlineDevicesPerSession(t *testing.T) {
	account := testAccount
	devices := &fakeDevices{active: []store.NotificationDeviceRecord{
		testDevice(t, account, "device-a", "https://push.example.test/a"),
		testDevice(t, account, "device-b", "https://push.example.test/b"),
	}}
	presence := &fakePresence{}
	presence.set(account, testSession, "device-a")
	sender := &fakeSender{answers: []Response{{StatusCode: 201}}}
	pusher, _ := pusherFor(t, devices, presence, sender, account)
	result, err := pusher.Push(context.Background(), pushInfo())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	targets := targetsOf(t, result)
	if targets["device-a"].Status != notify.TargetSkippedOnline {
		t.Fatalf("online device-a = %+v", targets["device-a"])
	}
	if targets["device-b"].Status != notify.TargetSent {
		t.Fatalf("offline device-b = %+v", targets["device-b"])
	}
	if calls := sender.calls(); len(calls) != 1 {
		t.Fatalf("requests = %d, want 1 (the online device gets no HTTP)", len(calls))
	}
}

// TestPushAllOnlineIsSkipped: every target online means the live channel
// delivered the notification and no HTTP request runs.
func TestPushAllOnlineIsSkipped(t *testing.T) {
	account := testAccount
	devices := &fakeDevices{active: []store.NotificationDeviceRecord{
		testDevice(t, account, "device-a", "https://push.example.test/a"),
		testDevice(t, account, "device-b", "https://push.example.test/b"),
	}}
	presence := &fakePresence{}
	presence.set(account, testSession, "device-a")
	presence.set(account, testSession, "device-b")
	sender := &fakeSender{}
	pusher, _ := pusherFor(t, devices, presence, sender, account)
	result, err := pusher.Push(context.Background(), pushInfo())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if len(sender.calls()) != 0 {
		t.Fatalf("requests = %d, want 0", len(sender.calls()))
	}
	for _, target := range result.Targets {
		if target.Status != notify.TargetSkippedOnline {
			t.Fatalf("target = %+v, want every target skipped_online", target)
		}
	}
}

func TestPushNoDevicesAndUnresolvedAccount(t *testing.T) {
	sender := &fakeSender{}
	pusher, _ := pusherFor(t, &fakeDevices{}, &fakePresence{}, sender, testAccount)
	result, err := pusher.Push(context.Background(), pushInfo())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if !result.Degraded || result.Gap != "webpush_no_devices" {
		t.Fatalf("result = %+v, want the webpush_no_devices gap", result)
	}
	if len(sender.calls()) != 0 {
		t.Fatal("an empty device list sent a request")
	}

	// An unresolved recipient account records its own gap and fans out nothing.
	vapid := newTestVAPID(t)
	unresolved, err := NewPusher(Options{
		Devices: &fakeDevices{active: []store.NotificationDeviceRecord{
			testDevice(t, testBot, "device-a", "https://push.example.test/a"),
		}},
		Presence:         &fakePresence{},
		AccountOfSession: func(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) { return uuid.Nil, nil },
		VAPID:            vapid,
		Sender:           sender,
		Resolver:         resolverAlways("93.184.216.34"),
	})
	if err != nil {
		t.Fatalf("NewPusher: %v", err)
	}
	result, err = unresolved.Push(context.Background(), pushInfo())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if result.Gap != "webpush_account_unresolved" {
		t.Fatalf("result = %+v", result)
	}
}

// TestPushRejectsAReboundEndpointAtDelivery: a stored endpoint that now resolves
// to a private address is a failed target, not a request and not a disable
// (design §3.2).
func TestPushRejectsAReboundEndpointAtDelivery(t *testing.T) {
	account := testAccount
	devices := &fakeDevices{active: []store.NotificationDeviceRecord{
		testDevice(t, account, "device-a", "https://push.example.test/a"),
	}}
	sender := &fakeSender{}
	pusher, _ := pusherFor(t, devices, &fakePresence{}, sender, account)
	pusher.resolver = resolverAlways("10.0.0.7", "127.0.0.1")
	result, err := pusher.Push(context.Background(), pushInfo())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if targets := targetsOf(t, result); targets["device-a"].Status != notify.TargetFailed {
		t.Fatalf("target = %+v, want failed", targets["device-a"])
	}
	if len(sender.calls()) != 0 {
		t.Fatal("a private endpoint reached the HTTP layer")
	}
	if len(devices.gone) != 0 {
		t.Fatal("a private endpoint disabled the device")
	}
}

// TestPushDeadlineRecordsNotAttempted: a device the fan-out deadline never
// reached is recorded as such, never dropped.
func TestPushDeadlineRecordsNotAttempted(t *testing.T) {
	account := testAccount
	active := make([]store.NotificationDeviceRecord, 0, 32)
	for index := 0; index < 32; index++ {
		active = append(active, testDevice(t, account, "device-"+itoa(index),
			"https://push.example.test/"+itoa(index)))
	}
	devices := &fakeDevices{active: active}
	sender := &slowSender{delay: 20 * time.Millisecond}
	pusher, _ := pusherFor(t, devices, &fakePresence{}, nil, account)
	pusher.sender = sender
	pusher.concurrency = 1
	pusher.fanoutDeadline = 25 * time.Millisecond
	result, err := pusher.Push(context.Background(), pushInfo())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	notAttempted := 0
	for _, target := range result.Targets {
		if target.Status == notify.TargetNotAttempted {
			notAttempted++
		}
	}
	if notAttempted == 0 {
		t.Fatalf("no target was recorded not_attempted after the deadline: %+v", result.Targets)
	}
	if len(result.Targets) != len(active) {
		t.Fatalf("targets = %d, want one per device (%d)", len(result.Targets), len(active))
	}
}

// slowSender blocks long enough for the deadline to cut the fan-out short.
type slowSender struct {
	delay time.Duration

	mu    sync.Mutex
	count int
}

func (s *slowSender) Do(ctx context.Context, _ Request) Response {
	select {
	case <-time.After(s.delay):
	case <-ctx.Done():
		return Response{Error: ctx.Err()}
	}
	s.mu.Lock()
	s.count++
	s.mu.Unlock()
	return Response{StatusCode: 201}
}

// TestPushRequiresBothWiringSeams pins the constructor contract: a sender without
// a device store or without an account resolver is a programming error, not a
// silently degraded channel.
func TestPushRequiresBothWiringSeams(t *testing.T) {
	vapid := newTestVAPID(t)
	for name, opts := range map[string]Options{
		"no vapid":   {},
		"no devices": {VAPID: vapid, AccountOfSession: func(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) { return uuid.Nil, nil }},
		"no account": {VAPID: vapid, Devices: &fakeDevices{}},
	} {
		if _, err := NewPusher(opts); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}
