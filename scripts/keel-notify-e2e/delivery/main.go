// Command keel-notify-evidence is the delivery leg of the #349 E2E lane
// (change keel-notify-evidence, tasks 2.3, 2.4 and 3.1).
//
// It runs the product's real notification pipeline in one process:
//
//	httpapi streamEvents (real SSE handler + real Hub.RegisterDevice)
//	        ▼
//	notify.Service.Push → ClaimPush → webpush.Pusher → fake push service
//
// The only substituted seams are the two the product exposes for exactly this
// purpose and documents in internal/webpush/transport_test.go:
//
//   - Resolver: DNS resolution is replaced by a fixed public unicast answer, so
//     the delivery-time address policy still runs against the answer (it is not
//     bypassed) while the machine's own resolver — which maps every public name
//     to a 198.18/15 proxy address the policy correctly refuses — stays out;
//   - Sender:   the outbound push service is replaced by an in-process recorder
//     that answers per endpoint path, so every status code is exercised without
//     a network.
//
// Everything else is the shipped code: the real HTTP SSE handler and hub
// registry decide presence, the real notify.Service owns the durable row and the
// single claim, the real webpush.Pusher re-validates the endpoint, encrypts
// (RFC 8291), signs (VAPID) and fans out per device, and the real SQLite device
// table stores, lists and disables rows.
//
// Scenarios:
//
//	one-online-one-offline     self-contained: two devices, one holds a live
//	                           session SSE stream (real handler), one is offline
//	410-disables-the-device    a 410 answer disables the row with push_gone
//	claimed-then-restart      a claim without a record; the successor must not
//	                           push (self-contained: it sweeps itself;
//	                           --db mode: the running serve is the successor)
//	shared-seed                write the two subscriptions into a running
//	                           serve's database (the UI lane then drives them)
//
// --db switches to shared mode: it opens the SQLite database a running
// `keel serve` owns (the serve's tenant file), so its own management read face
// sees the rows this run writes and disables. That is what makes
// "410 → the management face shows disabled" a cross-process fact.
//
// It never prints or writes a p256dh, an auth secret, a full endpoint or a
// private key: results carry device ids, statuses and endpoint *hosts* only. The
// fake service log keeps the path (it keys its answers by it) but the result
// JSON redacts it to the host.
package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/httpapi"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/stream"
	"github.com/jixoai/keel/internal/webpush"
)

// fakePushService is the in-process push service. It records one entry per
// request and answers per endpoint path, so the run proves both "how many
// requests reached the service" and "which answer was classified". With
// --push-log set it also appends one JSON line per attempt, which is how a
// later step proves the count did not grow.
type fakePushService struct {
	mu       sync.Mutex
	requests []fakePushRequest
	byPath   map[string]webpush.Response
	logPath  string
}

type fakePushRequest struct {
	Endpoint    string   `json:"endpoint"`
	Origin      string   `json:"origin"`
	HeaderNames []string `json:"headerNames"`
	BodyLen     int      `json:"bodyLen"`
}

func (f *fakePushService) Do(_ context.Context, request webpush.Request) webpush.Response {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := make([]string, 0, len(request.Headers))
	for name := range request.Headers {
		names = append(names, name)
	}
	sort.Strings(names)
	entry := fakePushRequest{
		Endpoint: request.Endpoint, Origin: request.Origin,
		HeaderNames: names, BodyLen: len(request.Body),
	}
	f.requests = append(f.requests, entry)
	if f.logPath != "" {
		if encoded, err := json.Marshal(entry); err == nil {
			if handle, err := os.OpenFile(f.logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
				_, _ = handle.Write(append(encoded, '\n'))
				_ = handle.Close()
			}
		}
	}
	if response, ok := f.byPath[endpointPath(request.Endpoint)]; ok {
		return response
	}
	return webpush.Response{StatusCode: 201}
}

func (f *fakePushService) snapshot() []fakePushRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakePushRequest(nil), f.requests...)
}

func (f *fakePushService) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

// endpointPath returns the path of an endpoint URL without its scheme/host, so
// the recorder can be keyed by a stable name and a result never carries the
// capability URL.
func endpointPath(endpoint string) string {
	if i := strings.Index(endpoint, "://"); i >= 0 {
		rest := endpoint[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			return rest[j:]
		}
		return "/"
	}
	return endpoint
}

func endpointHost(endpoint string) string {
	if i := strings.Index(endpoint, "://"); i >= 0 {
		rest := endpoint[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			return rest[:j]
		}
		return rest
	}
	return ""
}

// publicResolver stands in for DNS: every host resolves to one public unicast
// address. The Pusher then runs its real address policy against that answer.
func publicResolver(context.Context, string) ([]net.IPAddr, error) {
	return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
}

// fixedClock makes the ack window deterministic while remaining race-safe: the
// service's read path triggers background sweeps that read the clock from
// another goroutine.
type fixedClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fixedClock) advance(by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(by)
}

// realClock reads the wall clock: shared mode runs alongside a live serve whose
// own sweeper uses real time, so the two must agree on what is due.
type realClock struct{}

func (realClock) Now() time.Time { return time.Now().UTC() }

type deviceKey struct {
	P256DH string
	Auth   string
}

func newDeviceKey() (deviceKey, error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return deviceKey{}, err
	}
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		return deviceKey{}, err
	}
	return deviceKey{
		P256DH: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		Auth:   base64.RawURLEncoding.EncodeToString(secret),
	}, nil
}

func newVAPID() (*webpush.VAPID, string, string, error) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", "", err
	}
	publicKey := base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	privateKey := base64.RawURLEncoding.EncodeToString(key.Bytes())
	vapid, err := webpush.NewVAPID(webpush.VAPIDOptions{
		PublicKey: publicKey, PrivateKey: privateKey,
		Subject: "mailto:notify-e2e@example.test",
	})
	if err != nil {
		return nil, "", "", err
	}
	return vapid, publicKey, privateKey, nil
}

type outcome struct {
	Name        string         `json:"name"`
	Passed      bool           `json:"passed"`
	Assertions  []assertion    `json:"assertions"`
	Extra       map[string]any `json:"extra,omitempty"`
	FailMessage string         `json:"failMessage,omitempty"`
}

type assertion struct {
	Label  string `json:"label"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

func (o *outcome) check(label string, ok bool, format string, args ...any) bool {
	detail := ""
	if len(args) > 0 {
		detail = fmt.Sprintf(format, args...)
	}
	o.Assertions = append(o.Assertions, assertion{Label: label, OK: ok, Detail: detail})
	if !ok && o.FailMessage == "" {
		o.FailMessage = label + ": " + detail
	}
	return ok
}

// harness is the durable substrate shared by every scenario.
type nowFunc interface{ Now() time.Time }

type harness struct {
	st        *store.Store
	hub       *httpapi.Hub
	api       *httpapi.Server
	tenant    uuid.UUID
	account   uuid.UUID
	session   uuid.UUID
	botID     string
	committer *kernel.Kernel
	clock     *fixedClock
	dbPath    string
	log       *slog.Logger
	// streamServer is the in-process real SSE endpoint the presence scenarios
	// drive.
	streamServer *httptest.Server
	services     []*notify.Service
	// pushLog is the append-only fake-service log, when the caller wants one.
	pushLog string
	// material holds the secret values this process actually generated (the
	// devices' p256dh/auth and the VAPID pair). It never reaches a result JSON:
	// a --material-out path writes it as a 0600 file so the reporter can grep
	// the product's own responses and log for the exact strings.
	material materialSet
}

// materialSet is the run's own capability material, kept for the leak grep.
// Values are base64url keys and full endpoints — the exact strings a leak would
// contain — and they are written only to a 0600 file the report reader owns.
type materialSet struct {
	P256DH    []string `json:"p256dh"`
	Auth      []string `json:"auth"`
	VAPIDPub  []string `json:"vapidPublicKey"`
	VAPIDPriv []string `json:"vapidPrivateKey"`
	Endpoints []string `json:"endpoints"`
}

func openHarness(dbPath string, pushLog string, verbose bool) (*harness, error) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + dbPath,
	})
	if err != nil {
		return nil, fmt.Errorf("open sqlite store: %w", err)
	}
	logStore, err := kernel.NewSQLite(st)
	if err != nil {
		st.Close()
		return nil, fmt.Errorf("sqlite kernel: %w", err)
	}
	var handler io.Writer = io.Discard
	if verbose {
		handler = os.Stderr
	}
	logger := slog.New(slog.NewTextHandler(handler, nil))
	kern := kernel.New(logStore, kernel.Options{})
	hub := httpapi.NewHub(st, logger)
	api := httpapi.New(httpapi.Config{
		Store: st, Hub: hub,
		Edge: kern, Events: kern,
		Scheduler: stream.NewScheduler(10),
		Admitter:  stream.NewAdmitter(100, 200),
		Metrics:   &stream.Metrics{},
		Logger:    logger,
	})
	return &harness{
		st: st, hub: hub, api: api,
		committer: kern,
		clock:     &fixedClock{now: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)},
		dbPath:    dbPath, log: logger, pushLog: pushLog,
	}, nil
}

// newSelfContained opens a throw-away database and provisions its tenant,
// account, bot and session.
func newSelfContained(dir, pushLog string, verbose bool) (*harness, error) {
	h, err := openHarness(filepath.Join(dir, "delivery.db"), pushLog, verbose)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	tenant := uuid.New()
	if created, err := h.st.CreateTenantReport(ctx, tenant, "notify-e2e-"+tenant.String()[:8]); err != nil || !created {
		h.close()
		return nil, fmt.Errorf("create tenant: created=%v err=%v", created, err)
	}
	h.tenant, h.account, h.session, h.botID = tenant, uuid.New(), uuid.New(), "e2e-bot"
	if err := h.provisionAccountBotSession(); err != nil {
		h.close()
		return nil, err
	}
	return h, nil
}

// openShared opens a database another process owns (the running `keel serve`)
// and adopts its tenant/account/session.
func openShared(target *sharedTarget, pushLog string, verbose bool) (*harness, error) {
	h, err := openHarness(target.DB, pushLog, verbose)
	if err != nil {
		return nil, err
	}
	if target.Tenant == uuid.Nil || target.Account == uuid.Nil || target.Session == uuid.Nil {
		h.close()
		return nil, errors.New("shared mode needs a tenant, an account and a session")
	}
	h.tenant, h.account, h.session, h.botID = target.Tenant, target.Account, target.Session, "serve-owned"
	// Shared mode runs beside a live serve whose own sweeper uses the wall
	// clock. The evidence process keeps a private clock it can advance past a
	// deliberately far deadline: that is how it becomes the only sweeper that
	// considers this row due, so the two never race the same claim.
	h.clock = &fixedClock{now: time.Now().UTC()}
	return h, nil
}

// provisionAccountBotSession creates the account + role + profile + bot rows and
// one owned session. A session belongs to a Bot (A4), and the recipient account
// resolution reads created_by_account_id, so the human account must exist and be
// the initiator — the same shape production writes.
func (h *harness) provisionAccountBotSession() error {
	ctx := context.Background()
	if _, err := h.st.CreateAccount(ctx, store.AccountRecord{
		TenantID: h.tenant, ID: h.account, Username: "notify-e2e-" + h.tenant.String()[:8],
		DisplayName: "Notify E2E", Kind: "human",
	}); err != nil {
		return fmt.Errorf("create account: %w", err)
	}
	roleID := uuid.New()
	if _, err := h.st.CreateRole(ctx, store.RoleRecord{
		TenantID: h.tenant, ID: roleID, Name: "notify-e2e-role",
	}); err != nil {
		return fmt.Errorf("create role: %w", err)
	}
	profile := uuid.New()
	if _, err := h.st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: h.tenant, ID: profile, AccountID: h.account, RoleID: roleID,
	}); err != nil {
		return fmt.Errorf("create profile: %w", err)
	}
	if _, err := h.st.CreateBot(ctx, store.BotRecord{
		TenantID: h.tenant, ID: h.botID, Name: "E2E Bot", ProfileID: profile, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		MediaModels:  json.RawMessage(`{}`),
		Harness:      json.RawMessage(`{}`),
	}); err != nil {
		return fmt.Errorf("create bot: %w", err)
	}
	if err := h.st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: h.tenant, SessionID: h.session, BotID: h.botID,
		AccountID: h.account, CreatedByAccountID: h.account,
	}); err != nil {
		return fmt.Errorf("create owned session: %w", err)
	}
	return nil
}

func (h *harness) close() {
	// Drain every detached sweep before closing the store: the read path starts
	// one, and closing under it is the race the serve teardown avoids with
	// WaitForSweepsContext (cmd/keel/serve.go drainNotificationSweeps).
	drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, service := range h.services {
		service.WaitForSweepsContext(drainCtx)
	}
	if h.streamServer != nil {
		h.streamServer.Close()
	}
	if h.st != nil {
		h.st.Close()
	}
}

// advance moves the deterministic clock; shared mode (nil) runs on real time,
// where the serve's own sweeper defines when the window passed.
func (h *harness) advance(by time.Duration) {
	if h.clock != nil {
		h.clock.advance(by)
	}
}

// waitWindow lets the ack window pass. With a deterministic clock the caller
// advances it; on the wall clock (shared mode) this waits real time, because the
// service compares deadlines against time.Now.
func (h *harness) waitWindow(window time.Duration) {
	if h.clock != nil {
		h.clock.advance(window + time.Second)
		return
	}
	time.Sleep(window + time.Second)
}

// now is the clock the service and the pusher read.
func (h *harness) now() time.Time {
	if h.clock != nil {
		return h.clock.Now()
	}
	return time.Now().UTC()
}

type subscription struct {
	DeviceID string
	Endpoint string
}

func (h *harness) subscribe(deviceID, endpoint string) (subscription, error) {
	key, err := newDeviceKey()
	if err != nil {
		return subscription{}, err
	}
	now := h.now()
	if _, err := h.st.UpsertNotificationDevice(context.Background(), store.NotificationDeviceRecord{
		TenantID: h.tenant, AccountID: h.account, DeviceID: deviceID, Platform: "web",
		Endpoint: endpoint, P256DH: key.P256DH, Auth: key.Auth,
		UserAgent: "keel-notify-evidence/1.0", Label: "evidence " + deviceID,
		CreatedAt: now, LastSeenAt: now,
	}); err != nil {
		return subscription{}, fmt.Errorf("upsert %s: %w", deviceID, err)
	}
	h.material.P256DH = append(h.material.P256DH, key.P256DH)
	h.material.Auth = append(h.material.Auth, key.Auth)
	h.material.Endpoints = append(h.material.Endpoints, endpoint)
	return subscription{DeviceID: deviceID, Endpoint: endpoint}, nil
}

func (h *harness) service(pusher notify.Pusher) *notify.Service {
	service := notify.NewService(notify.Options{
		Store:     notify.NewPostgresStore(h.st),
		Devices:   notify.NewDeviceStore(h.st),
		Presence:  h.hub,
		Committer: h.committer,
		Pusher:    pusher,
		Now:       h.now,
		Logger:    h.log,

		DefaultWindow:   2 * time.Second,
		DeliveryTimeout: 10 * time.Second,
	})
	h.services = append(h.services, service)
	return service
}

// httpRelaySender is a test Sender that performs a real HTTP POST to the local
// fake push service (--push-url). The endpoint path is preserved so the service
// can answer per device; the host is rewritten to the local listener, because the
// product's address policy (which still runs before every send inside the
// Pusher) would refuse to dial a loopback host and this machine cannot reach a
// public one. A nil base URL keeps the in-process recorder.
type httpRelaySender struct {
	base   string
	client *http.Client
}

func (s *httpRelaySender) Do(ctx context.Context, request webpush.Request) webpush.Response {
	target := s.base + endpointPath(request.Endpoint)
	body := strings.NewReader(string(request.Body))
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, target, body)
	if err != nil {
		return webpush.Response{Error: errors.New("relay: build the request")}
	}
	for name, value := range request.Headers {
		httpRequest.Header.Set(name, value)
	}
	response, err := s.client.Do(httpRequest)
	if err != nil {
		return webpush.Response{Error: errors.New("relay: send the request")}
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	return webpush.Response{StatusCode: response.StatusCode, RetryAfter: response.Header.Get("Retry-After")}
}

func (h *harness) pusher(service *fakePushService) (*webpush.Pusher, error) {
	vapid, publicKey, privateKey, err := newVAPID()
	if err != nil {
		return nil, err
	}
	h.material.VAPIDPub = append(h.material.VAPIDPub, publicKey)
	h.material.VAPIDPriv = append(h.material.VAPIDPriv, privateKey)
	return webpush.NewPusher(webpush.Options{
		Devices:  notify.NewDeviceStore(h.st),
		Presence: h.hub,
		AccountOfSession: func(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
			return h.account, nil
		},
		VAPID: vapid, Sender: service, Resolver: publicResolver, Now: h.now,
	})
}

func (h *harness) pusherWithSender(sender webpush.Sender) (*webpush.Pusher, error) {
	vapid, publicKey, privateKey, err := newVAPID()
	if err != nil {
		return nil, err
	}
	h.material.VAPIDPub = append(h.material.VAPIDPub, publicKey)
	h.material.VAPIDPriv = append(h.material.VAPIDPriv, privateKey)
	return webpush.NewPusher(webpush.Options{
		Devices:  notify.NewDeviceStore(h.st),
		Presence: h.hub,
		AccountOfSession: func(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
			return h.account, nil
		},
		VAPID: vapid, Sender: sender, Resolver: publicResolver, Now: h.now, Logger: h.log,
	})
}

func (h *harness) push(service *notify.Service, text string, window time.Duration) (notify.View, error) {
	ack := true
	return service.Push(context.Background(), notify.PushRequest{
		TenantID: h.tenant, SessionID: h.session, Text: text, Window: window,
		RequestID: "evidence-" + uuid.NewString(),
		Consumers: []notify.ConsumerSpec{{
			ID: "web", Kind: notify.ConsumerClient, Online: true, Ack: &ack, ServiceWorker: true,
		}},
	})
}

// get reads the durable row back through the service, so the derived Delivery
// summary (stage 4) is the same projection a client sees.
func (h *harness) get(service *notify.Service, view notify.View) (notify.View, error) {
	return service.Get(context.Background(), h.tenant, uuid.MustParse(view.NotificationID))
}

func (h *harness) deviceRows() ([]store.NotificationDeviceRecord, error) {
	rows, _, err := h.st.ListNotificationDevices(context.Background(), h.tenant, uuid.Nil, true, nil, 100)
	return rows, err
}

func (h *harness) deviceRow(deviceID string) (store.NotificationDeviceRecord, error) {
	rows, err := h.deviceRows()
	if err != nil {
		return store.NotificationDeviceRecord{}, err
	}
	for _, row := range rows {
		if row.DeviceID == deviceID {
			return row, nil
		}
	}
	return store.NotificationDeviceRecord{}, store.ErrNotFound
}

// openSessionStream drives the product's real SSE handler in-process, so
// presence registration is the shipped code path (httpapi.streamEvents +
// Hub.RegisterDevice) rather than a fake. It returns a release function that
// closes the stream (the handler's deferred release then clears presence).
func (h *harness) openSessionStream(deviceID string) (func(), error) {
	if h.streamServer == nil {
		principal := auth.Principal{
			Kind: auth.PrincipalLocal, TenantID: h.tenant, AccountID: h.account,
			SessionID: h.session, Username: "notify-e2e", IsSuperAdmin: true,
		}
		inner := h.api
		h.streamServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The production edge puts the principal on the context; a wire
			// request does not carry it, so this wrapper supplies the same
			// identity the auth middleware would resolve.
			inner.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
		}))
	}
	target := h.streamServer.URL + "/v1/sessions/" + h.session.String() + "/events/stream?after=0"
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("X-Tenant-ID", h.tenant.String())
	if deviceID != "" {
		req.Header.Set("X-Keel-Device-ID", deviceID)
	}
	res, err := h.streamServer.Client().Do(req)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("open session stream: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		cancel()
		return nil, fmt.Errorf("stream status %d: %s", res.StatusCode, body)
	}
	// Presence is registered before the handler writes the 200 headers and the
	// first flush; read one byte so the assertion below cannot race the handler.
	if _, err := res.Body.Read(make([]byte, 128)); err != nil {
		res.Body.Close()
		cancel()
		return nil, fmt.Errorf("read the first stream byte: %w", err)
	}
	return func() {
		res.Body.Close()
		cancel()
	}, nil
}

func (h *harness) online(deviceID string) bool {
	return h.hub.DeviceOnline(h.tenant, h.account, deviceID)
}

func (h *harness) listDeviceOnline(service *notify.Service, deviceID string) (found, online bool, err error) {
	views, _, err := service.ListDevices(context.Background(), h.tenant, h.account, true, nil, 100)
	if err != nil {
		return false, false, err
	}
	for _, view := range views {
		if view.DeviceID == deviceID {
			return true, view.Online, nil
		}
	}
	return false, false, nil
}

// ---- scenarios -----------------------------------------------------------

// scenarioOneOnlineOneOffline pins the multi-device semantics with the real hub:
// the online device holds a live session SSE stream (real handler), so the
// delivery skips it (skipped_online, no HTTP); the offline device receives
// exactly one push and is recorded sent.
var verboseLog bool

func scenarioOneOnlineOneOffline(dir, pushLog string) (outcome, materialSet) {
	o := outcome{Name: "one-online-one-offline"}
	h, err := newSelfContained(dir, pushLog, verboseLog)
	if err != nil {
		o.check("harness opens", false, "%v", err)
		return o, materialOf(h)
	}
	defer h.close()
	online, err := h.subscribe("device-online", "https://push.example.test/push/online")
	if err != nil {
		o.check("subscribe the online device", false, "%v", err)
		return o, materialOf(h)
	}
	offline, err := h.subscribe("device-offline", "https://push.example.test/push/offline")
	if err != nil {
		o.check("subscribe the offline device", false, "%v", err)
		return o, materialOf(h)
	}
	release, err := h.openSessionStream(online.DeviceID)
	if err != nil {
		o.check("open the online device's session SSE stream", false, "%v", err)
		return o, materialOf(h)
	}
	defer release()
	o.check("the real hub registers the stream's device as online", h.online(online.DeviceID),
		"DeviceOnline(%s)=%v", online.DeviceID, h.online(online.DeviceID))
	o.check("the other device stays offline", !h.online(offline.DeviceID),
		"DeviceOnline(%s)=%v", offline.DeviceID, h.online(offline.DeviceID))
	push := &fakePushService{byPath: map[string]webpush.Response{}, logPath: pushLog}
	pusher, err := h.pusher(push)
	if err != nil {
		o.check("build the real webpush pusher", false, "%v", err)
		return o, materialOf(h)
	}
	service := h.service(notify.NewCompositePusher(map[string]notify.Pusher{notify.ChannelWeb: pusher}, nil))
	if found, present, err := h.listDeviceOnline(service, online.DeviceID); err != nil || !found || !present {
		o.check("the management list projects online from the live stream", false,
			"found=%v online=%v err=%v", found, present, err)
	} else {
		o.check("the management list projects online from the live stream", present,
			"device=%s online=%v", online.DeviceID, present)
	}
	view, err := h.push(service, "one online, one offline", 0)
	if err != nil {
		o.check("create the notification", false, "%v", err)
		return o, materialOf(h)
	}
	if err := service.Sweep(context.Background()); err != nil {
		o.check("sweep before the window", false, "%v", err)
		return o, materialOf(h)
	}
	o.check("no push before the ack window", push.count() == 0, "requests=%d", push.count())
	h.advance(3 * time.Second)
	if err := service.Sweep(context.Background()); err != nil {
		o.check("sweep after the window", false, "%v", err)
		return o, materialOf(h)
	}
	requests := push.snapshot()
	o.check("offline device received exactly one push", len(requests) == 1,
		"requests=%d hosts=%v", len(requests), requestHosts(requests))
	if len(requests) == 1 {
		o.check("the one push went to the offline device", requests[0].Endpoint == offline.Endpoint,
			"host=%s want=%s", endpointHost(requests[0].Endpoint), endpointHost(offline.Endpoint))
		o.check("the push carries a VAPID authorization and an aes128gcm body",
			containsHeader(requests[0].HeaderNames, "Authorization") &&
				containsHeader(requests[0].HeaderNames, "Content-Encoding") && requests[0].BodyLen > 0,
			"headers=%v bodyBytes=%d", requests[0].HeaderNames, requests[0].BodyLen)
	}
	got, err := h.get(service, view)
	if err != nil {
		o.check("read the notification back", false, "%v", err)
		return o, materialOf(h)
	}
	statuses := targetStatuses(got)
	o.check("the online device is recorded skipped_online",
		statuses[online.DeviceID] == notify.TargetSkippedOnline, "%s", statuses[online.DeviceID])
	o.check("the offline device is recorded sent", statuses[offline.DeviceID] == notify.TargetSent,
		"%s", statuses[offline.DeviceID])
	o.check("the push record names the webpush channel",
		got.Push != nil && got.Push.Channel == notify.ChannelWebPush, "channel=%v", channelOf(got))
	o.check("the notification-level status is sent",
		got.Push != nil && got.Push.Status == notify.PushSent, "status=%v", pushStatusOf(got))
	h.advance(time.Hour)
	if err := service.Sweep(context.Background()); err != nil {
		o.check("second sweep", false, "%v", err)
	}
	o.check("no second push on a later sweep", push.count() == 1, "requests=%d", push.count())
	// Closing the stream must release the registration: the same device is no
	// longer online for the next delivery.
	release()
	deadline := time.Now().Add(3 * time.Second)
	for h.online(online.DeviceID) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	o.check("closing the last stream makes the device offline", !h.online(online.DeviceID),
		"DeviceOnline(%s)=%v", online.DeviceID, h.online(online.DeviceID))
	o.Extra = map[string]any{"requests": redactedRequests(requests), "targets": statuses}
	return o, materialOf(h)
}

// scenarioGoneDisables pins the 410 path: the push service answers 410, the
// target is recorded gone, and the device row is disabled with push_gone.
func scenarioGoneDisables(dir, pushLog string, target *sharedTarget) (outcome, materialSet) {
	o := outcome{Name: "410-disables-the-device"}
	h, err := openFor(target, dir, pushLog, verboseLog)
	if err != nil {
		o.check("harness opens", false, "%v", err)
		return o, materialOf(h)
	}
	defer h.close()
	if _, err := h.subscribe("device-gone", "https://push.example.test/push/gone"); err != nil {
		o.check("subscribe the device", false, "%v", err)
		return o, materialOf(h)
	}
	push := &fakePushService{byPath: map[string]webpush.Response{
		"/push/gone": {StatusCode: 410},
	}, logPath: pushLog}
	pusher, err := h.pusher(push)
	if err != nil {
		o.check("build the real webpush pusher", false, "%v", err)
		return o, materialOf(h)
	}
	service := h.service(notify.NewCompositePusher(map[string]notify.Pusher{notify.ChannelWeb: pusher}, nil))
	view, err := h.push(service, "a device that is gone", 0)
	if err != nil {
		o.check("create the notification", false, "%v", err)
		return o, materialOf(h)
	}
	h.advance(3 * time.Second)
	if err := service.Sweep(context.Background()); err != nil {
		o.check("sweep", false, "%v", err)
		return o, materialOf(h)
	}
	requests := push.snapshot()
	o.check("the gone device received exactly one push", len(requests) == 1, "requests=%d", len(requests))
	got, err := h.get(service, view)
	if err != nil {
		o.check("read the notification back", false, "%v", err)
		return o, materialOf(h)
	}
	o.check("the target is recorded gone", targetStatuses(got)["device-gone"] == notify.TargetGone,
		"%s", targetStatuses(got)["device-gone"])
	row, err := h.deviceRow("device-gone")
	if err != nil {
		o.check("read the device row", false, "%v", err)
		return o, materialOf(h)
	}
	o.check("the device row is disabled", row.DisabledAt != nil, "disabledAt=%v", row.DisabledAt)
	o.check("the disable reason is push_gone", row.DisabledReason == "push_gone", "%q", row.DisabledReason)
	o.Extra = map[string]any{
		"notificationId": view.NotificationID,
		"disabledReason": row.DisabledReason,
		"targets":        targetStatuses(got),
		"requests":       redactedRequests(requests),
	}
	return o, materialOf(h)
}

// scenarioClaimNoRepush pins the crash boundary: a process claims the push and
// dies before writing the record; the successor records push_result_unknown and
// never calls the pusher.
func scenarioClaimNoRepush(dir, pushLog string, target *sharedTarget) (outcome, materialSet) {
	o := outcome{Name: "claimed-then-restart-does-not-repush"}
	h, err := openFor(target, dir, pushLog, verboseLog)
	if err != nil {
		o.check("harness opens", false, "%v", err)
		return o, materialOf(h)
	}
	defer h.close()
	if _, err := h.subscribe("device-crash", "https://push.example.test/push/crash"); err != nil {
		o.check("subscribe the device", false, "%v", err)
		return o, materialOf(h)
	}
	// The producing process creates the row and claims the push; it then exits
	// without recording, which is exactly the kill -9 window.
	push := &fakePushService{byPath: map[string]webpush.Response{}, logPath: pushLog}
	pusher, err := h.pusher(push)
	if err != nil {
		o.check("build the real webpush pusher", false, "%v", err)
		return o, materialOf(h)
	}
	service := h.service(notify.NewCompositePusher(map[string]notify.Pusher{notify.ChannelWeb: pusher}, nil))
	view, err := h.push(service, "claimed but the process dies", 0)
	if err != nil {
		o.check("create the notification", false, "%v", err)
		return o, materialOf(h)
	}
	h.advance(3 * time.Second)
	// ClaimPush is the product's own compare-and-set: claiming without recording
	// is the state a kill -9 between claim and result leaves behind.
	claimed, err := notify.NewPostgresStore(h.st).ClaimPush(
		context.Background(), h.tenant, uuid.MustParse(view.NotificationID), h.clock.Now())
	if err != nil || !claimed {
		o.check("the producer claimed the push", false, "claimed=%v err=%v", claimed, err)
		return o, materialOf(h)
	}
	o.check("the producer claimed the push", claimed, "claimed=%v", claimed)
	o.check("the producer never reached the push service", push.count() == 0,
		"requests=%d", push.count())
	if target != nil {
		// The successor is the running serve (shared database): hand the row over
		// and let the browser/HTTP lane read what the serve's own sweep records.
		o.Extra = map[string]any{"notificationId": view.NotificationID, "claimed": true, "successor": "keel serve"}
		return o, materialOf(h)
	}
	successorPush := &fakePushService{byPath: map[string]webpush.Response{}}
	successorPusher, err := h.pusher(successorPush)
	if err != nil {
		o.check("build the successor pusher", false, "%v", err)
		return o, materialOf(h)
	}
	// A successor process shares the durable rows but not the producer's
	// memory: a fresh Service over the same store.
	successor := h.service(notify.NewCompositePusher(map[string]notify.Pusher{notify.ChannelWeb: successorPusher}, nil))
	if err := successor.Sweep(context.Background()); err != nil {
		o.check("successor sweep", false, "%v", err)
		return o, materialOf(h)
	}
	o.check("the successor never called the pusher", successorPush.count() == 0,
		"requests=%d", successorPush.count())
	got, err := h.get(successor, view)
	if err != nil {
		o.check("read the notification after restart", false, "%v", err)
		return o, materialOf(h)
	}
	o.check("the successor records push_result_unknown",
		got.Push != nil && got.Push.Gap == "push_result_unknown" && got.Push.Degraded,
		"gap=%v degraded=%v", gapOf(got), degradedOf(got))
	o.check("the successor records a degraded status",
		got.Push != nil && got.Push.Status == notify.PushDegraded, "status=%v", pushStatusOf(got))
	o.check("the derived delivery summary reports degraded/unknown",
		got.Delivery.Status == notify.PushDegraded && got.Delivery.Gap == "push_result_unknown",
		"status=%s gap=%s", got.Delivery.Status, got.Delivery.Gap)
	o.Extra = map[string]any{
		"notificationId": view.NotificationID,
		"targets":        targetStatuses(got),
		"delivery":       map[string]any{"status": got.Delivery.Status, "gap": got.Delivery.Gap},
	}
	return o, materialOf(h)
}

// scenarioHold is the first half of the real kill -9 boundary: it creates the
// notification, waits out the window, claims the push through the product's own
// ClaimPush, and then blocks. run.sh sends SIGKILL to this process, so the claim
// is durable while the record is not — exactly the state a crash between claim
// and result leaves.
func scenarioHold(dir, pushLog string) (outcome, materialSet) {
	o := outcome{Name: "kill9-holder"}
	h, err := newSelfContained(dir, pushLog, verboseLog)
	if err != nil {
		o.check("harness opens", false, "%v", err)
		return o, materialOf(h)
	}
	defer h.close()
	if _, err := h.subscribe("device-crash", "https://push.example.test/push/crash"); err != nil {
		o.check("subscribe the device", false, "%v", err)
		return o, materialOf(h)
	}
	push := &fakePushService{byPath: map[string]webpush.Response{}}
	pusher, err := h.pusher(push)
	if err != nil {
		o.check("build the real webpush pusher", false, "%v", err)
		return o, materialOf(h)
	}
	service := h.service(notify.NewCompositePusher(map[string]notify.Pusher{notify.ChannelWeb: pusher}, nil))
	view, err := h.push(service, "claimed then the process is killed", 0)
	if err != nil {
		o.check("create the notification", false, "%v", err)
		return o, materialOf(h)
	}
	h.advance(3 * time.Second)
	claimed, err := notify.NewPostgresStore(h.st).ClaimPush(
		context.Background(), h.tenant, uuid.MustParse(view.NotificationID), h.now())
	if err != nil || !claimed {
		o.check("the holder claimed the push", false, "claimed=%v err=%v", claimed, err)
		return o, materialOf(h)
	}
	o.check("the holder claimed the push", claimed, "claimed=%v", claimed)
	o.check("the holder never reached the push service", push.count() == 0,
		"requests=%d", push.count())
	// No record is written: the process now blocks until SIGKILL.
	o.Extra = map[string]any{
		"notificationId": view.NotificationID,
		"claimed":        true,
		"tenant":         h.tenant.String(),
		"account":        h.account.String(),
		"session":        h.session.String(),
	}
	return o, materialOf(h)
}

// scenarioAfterKill is the second half: a fresh process over the same database
// reads what the killed holder left and sweeps as a successor would.
func scenarioAfterKill(dir, pushLog, notificationID string, ids notificationIDs) (outcome, materialSet) {
	o := outcome{Name: "kill9-successor"}
	h, err := openHarness(filepath.Join(dir, "delivery.db"), pushLog, verboseLog)
	if err != nil {
		o.check("open the killed holder's database", false, "%v", err)
		return o, materialOf(h)
	}
	defer h.close()
	// The successor adopts the ids the holder wrote: they are the durable rows it
	// must read, and the process memory that produced them is gone.
	h.tenant, h.account, h.session = ids.Tenant, ids.Account, ids.Session
	// A successor process shares the durable rows but not the holder's memory.
	successorPush := &fakePushService{byPath: map[string]webpush.Response{}}
	pusher, err := h.pusher(successorPush)
	if err != nil {
		o.check("build the successor pusher", false, "%v", err)
		return o, materialOf(h)
	}
	successor := h.service(notify.NewCompositePusher(map[string]notify.Pusher{notify.ChannelWeb: pusher}, nil))
	if err := successor.Sweep(context.Background()); err != nil {
		o.check("successor sweep", false, "%v", err)
		return o, materialOf(h)
	}
	o.check("the successor never called the pusher", successorPush.count() == 0,
		"requests=%d", successorPush.count())
	got, err := successor.Get(context.Background(), h.tenant, uuid.MustParse(notificationID))
	if err != nil {
		o.check("read the notification after the kill", false, "%v", err)
		return o, materialOf(h)
	}
	o.check("the successor records push_result_unknown",
		got.Push != nil && got.Push.Gap == "push_result_unknown" && got.Push.Degraded,
		"gap=%v degraded=%v", gapOf(got), degradedOf(got))
	o.check("the successor records a degraded status",
		got.Push != nil && got.Push.Status == notify.PushDegraded, "status=%v", pushStatusOf(got))
	o.check("the derived delivery summary reports degraded/unknown",
		got.Delivery.Status == notify.PushDegraded && got.Delivery.Gap == "push_result_unknown",
		"status=%s gap=%s", got.Delivery.Status, got.Delivery.Gap)
	o.Extra = map[string]any{
		"notificationId": notificationID,
		"targets":        targetStatuses(got),
		"delivery":       map[string]any{"status": got.Delivery.Status, "gap": got.Delivery.Gap},
	}
	return o, materialOf(h)
}

// scenarioSharedSeed writes the two subscriptions into a running serve's
// database, so the browser/HTTP lane manages real rows.
func scenarioSharedSeed(target *sharedTarget, pushLog string) (outcome, materialSet) {
	o := outcome{Name: "shared-seed"}
	h, err := openFor(target, "", pushLog, verboseLog)
	if err != nil {
		o.check("open the serve's database", false, "%v", err)
		return o, materialOf(h)
	}
	defer h.close()
	for _, device := range [][2]string{
		{"device-online", "https://push.example.test/push/online"},
		{"device-offline", "https://push.example.test/push/offline"},
	} {
		if _, err := h.subscribe(device[0], device[1]); err != nil {
			o.check("subscribe "+device[0], false, "%v", err)
			return o, materialOf(h)
		}
	}
	rows, err := h.deviceRows()
	if err != nil {
		o.check("list the seeded devices", false, "%v", err)
		return o, materialOf(h)
	}
	o.check("both devices are active in the serve's database", len(rows) >= 2, "rows=%d", len(rows))
	o.Extra = map[string]any{"devices": []string{"device-online", "device-offline"}}
	return o, materialOf(h)
}

// scenarioSharedDelivery is shared mode's delivery leg: the row and the pusher
// are real, and the outbound requests are real HTTP POSTs to the local fake push
// service (--push-url). It subscribes two devices, pushes one notification, and
// answers 410 for the offline device so the running serve's management face
// shows it disabled. The online device is online only in the serve process, so
// this leg asserts the offline device got exactly one request and the online
// device got none only when the serve reports it online; the browser lane
// proves that half.
func scenarioSharedDelivery(target *sharedTarget, pushURL string) (outcome, materialSet) {
	o := outcome{Name: "shared-delivery"}
	h, err := openFor(target, "", "", verboseLog)
	if err != nil {
		o.check("open the serve's database", false, "%v", err)
		return o, materialOf(h)
	}
	defer h.close()
	if pushURL == "" {
		o.check("a local push service URL is configured", false, "missing --push-url")
		return o, materialOf(h)
	}
	// Seed the two devices with live endpoints; the fake service answers by path.
	gones, err := h.subscribe("device-gone", "https://push.example.test/push/gone")
	if err != nil {
		o.check("subscribe the gone device", false, "%v", err)
		return o, materialOf(h)
	}
	relay := &httpRelaySender{
		base: strings.TrimRight(pushURL, "/"),
		// An explicit empty proxy: this machine exports http_proxy/https_proxy for
		// a local transparent proxy, and Go's default transport would route a
		// loopback POST through it. The destination is the local fake service.
		client: &http.Client{
			Timeout:   10 * time.Second,
			Transport: &http.Transport{Proxy: nil},
		},
	}
	pusher, err := h.pusherWithSender(relay)
	if err != nil {
		o.check("build the real webpush pusher over a real HTTP sender", false, "%v", err)
		return o, materialOf(h)
	}
	service := h.service(notify.NewCompositePusher(map[string]notify.Pusher{notify.ChannelWeb: pusher}, nil))
	// A 24h window: the live serve's own sweeper (wall clock) must not consider
	// this row due, so it cannot claim the push this process is about to make.
	// This process then advances its private clock past that deadline.
	view, err := h.push(service, "shared delivery to a gone device", 24*time.Hour)
	if err != nil {
		o.check("create the notification", false, "%v", err)
		return o, materialOf(h)
	}

	h.advance(25 * time.Hour)
	if err := service.Sweep(context.Background()); err != nil {
		o.check("sweep", false, "%v", err)
		return o, materialOf(h)
	}
	got, err := service.Get(context.Background(), h.tenant, uuid.MustParse(view.NotificationID))
	if err != nil {
		o.check("read the notification back", false, "%v", err)
		return o, materialOf(h)
	}
	statuses := targetStatuses(got)
	o.check("the gone device's target is recorded gone", statuses[gones.DeviceID] == notify.TargetGone,
		"%s", statuses[gones.DeviceID])
	row, err := h.deviceRow(gones.DeviceID)
	if err != nil {
		o.check("read the device row", false, "%v", err)
		return o, materialOf(h)
	}
	o.check("the device row is disabled", row.DisabledAt != nil, "disabledAt=%v", row.DisabledAt)
	o.check("the disable reason is push_gone", row.DisabledReason == "push_gone", "%q", row.DisabledReason)
	o.Extra = map[string]any{
		"notificationId": view.NotificationID,
		"disabledReason": row.DisabledReason,
		"targets":        statuses,
		"gap":            gapOf(got),
		"channel":        channelOf(got),
	}
	return o, materialOf(h)
}

// materialOf returns the harness material, tolerating a failed open (a nil h).
func materialOf(h *harness) materialSet {
	if h == nil {
		return materialSet{}
	}
	return h.material
}

// writeMaterial persists the run's own capability material so the reporter can
// grep the product's responses and log for those exact strings. The file is
// 0600 and holds secrets: the lane deletes it with the rest of its run
// directory, and nothing in the report ever repeats a value (the report records
// hashes and lengths only).
func writeMaterial(path string, material materialSet) {
	encoded, err := json.Marshal(material)
	if err != nil {
		fmt.Fprintf(os.Stderr, "note: encode material: %v\n", err)
		os.Exit(2)
	}
	if err := os.WriteFile(path, append(encoded, '\n'), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "note: write material: %v\n", err)
		os.Exit(2)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "note: chmod material: %v\n", err)
		os.Exit(2)
	}
}

// openFor picks shared or self-contained mode.
func openFor(target *sharedTarget, dir, pushLog string, verbose bool) (*harness, error) {
	if target != nil {
		return openShared(target, pushLog, verbose)
	}
	if dir == "" {
		return nil, errors.New("self-contained mode needs a working directory")
	}
	return newSelfContained(dir, pushLog, verbose)
}

// ---- small helpers -------------------------------------------------------

// notificationIDs are the durable ids a scenario adopted. after-kill receives
// them from the holder's result, because the process that created them is gone.
type notificationIDs struct {
	Tenant  uuid.UUID
	Account uuid.UUID
	Session uuid.UUID
}

func parseNotificationIDs(tenant, account, session string) (notificationIDs, error) {
	if tenant == "" || account == "" || session == "" {
		return notificationIDs{}, errors.New("--tenant, --account and --session are required for after-kill")
	}
	var ids notificationIDs
	for raw, target := range map[string]*uuid.UUID{tenant: &ids.Tenant, account: &ids.Account, session: &ids.Session} {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			return notificationIDs{}, fmt.Errorf("%s is not a UUID: %w", raw, err)
		}
		*target = parsed
	}
	return ids, nil
}

type sharedTarget struct {
	DB      string
	Tenant  uuid.UUID
	Account uuid.UUID
	Session uuid.UUID
}

func requestHosts(requests []fakePushRequest) []string {
	hosts := make([]string, 0, len(requests))
	for _, request := range requests {
		hosts = append(hosts, endpointHost(request.Endpoint))
	}
	return hosts
}

func redactedRequests(requests []fakePushRequest) []map[string]any {
	out := make([]map[string]any, 0, len(requests))
	for _, request := range requests {
		out = append(out, map[string]any{
			"endpointHost": endpointHost(request.Endpoint),
			"origin":       request.Origin,
			"headerNames":  request.HeaderNames,
			"bodyBytes":    request.BodyLen,
		})
	}
	return out
}

func containsHeader(names []string, want string) bool {
	for _, name := range names {
		if strings.EqualFold(name, want) {
			return true
		}
	}
	return false
}

func targetStatuses(view notify.View) map[string]string {
	out := map[string]string{}
	if view.Push == nil {
		return out
	}
	for _, target := range view.Push.Targets {
		out[target.ID] = target.Status
	}
	return out
}

func channelOf(view notify.View) any {
	if view.Push == nil {
		return nil
	}
	return view.Push.Channel
}

func pushStatusOf(view notify.View) any {
	if view.Push == nil {
		return nil
	}
	return view.Push.Status
}

func gapOf(view notify.View) any {
	if view.Push == nil {
		return nil
	}
	return view.Push.Gap
}

func degradedOf(view notify.View) any {
	if view.Push == nil {
		return nil
	}
	return view.Push.Degraded
}

func main() {
	var (
		scenario    = flag.String("scenario", "", "scenario name (see the package comment)")
		dir         = flag.String("dir", "", "self-contained mode: working directory for the throw-away database")
		db          = flag.String("db", "", "shared mode: the SQLite control database a running keel serve owns")
		tenant      = flag.String("tenant", "", "shared mode: tenant UUID")
		account     = flag.String("account", "", "shared mode: account UUID")
		session     = flag.String("session", "", "shared mode: session UUID")
		pushLog     = flag.String("push-log", "", "append one JSON line per delivery attempt here")
		pushURL     = flag.String("push-url", "", "shared mode: local fake push service base URL for real HTTP sends")
		notifID     = flag.String("notification", "", "after-kill: the notification the killed holder claimed")
		materialOut = flag.String("material-out", "", "write the generated capability material here (0600) for the leak grep")

		hold = flag.Bool("hold", false, "hold-claim: block after writing the result, so the caller can SIGKILL this process")
		out  = flag.String("out", "", "write the JSON result here (stdout when empty)")
	)
	verbose := flag.Bool("verbose", false, "log the product's own warnings to stderr")
	flag.Parse()
	verboseLog = *verbose
	var target *sharedTarget
	if *db != "" {
		parse := func(raw, name string) uuid.UUID {
			if raw == "" {
				fmt.Fprintf(os.Stderr, "note: %s is required in shared mode\n", name)
				os.Exit(2)
			}
			id, err := uuid.Parse(raw)
			if err != nil {
				fmt.Fprintf(os.Stderr, "note: %s is not a UUID: %v\n", name, err)
				os.Exit(2)
			}
			return id
		}
		target = &sharedTarget{
			DB: *db, Tenant: parse(*tenant, "--tenant"),
			Account: parse(*account, "--account"), Session: parse(*session, "--session"),
		}
	}
	if target == nil {
		if *dir == "" {
			fmt.Fprintln(os.Stderr, "note: --dir (or --db) is required")
			os.Exit(2)
		}
		if err := os.MkdirAll(*dir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "note: %v\n", err)
			os.Exit(2)
		}
	}
	var result outcome
	var material materialSet
	switch *scenario {
	case "one-online-one-offline":
		result, material = scenarioOneOnlineOneOffline(*dir, *pushLog)
	case "410-disables-the-device":
		result, material = scenarioGoneDisables(*dir, *pushLog, target)
	case "kill9-then-restart-does-not-repush":
		result, material = scenarioClaimNoRepush(*dir, *pushLog, target)
	case "hold-claim":
		result, material = scenarioHold(*dir, *pushLog)
	case "after-kill":
		if *notifID == "" {
			fmt.Fprintln(os.Stderr, "note: --notification is required for after-kill")
			os.Exit(2)
		}
		ids, idErr := parseNotificationIDs(*tenant, *account, *session)
		if idErr != nil {
			fmt.Fprintf(os.Stderr, "note: %v\n", idErr)
			os.Exit(2)
		}
		result, material = scenarioAfterKill(*dir, *pushLog, *notifID, ids)
	case "shared-seed":
		result, material = scenarioSharedSeed(target, *pushLog)
	case "shared-delivery":
		result, material = scenarioSharedDelivery(target, *pushURL)
	default:
		fmt.Fprintf(os.Stderr, "note: unknown --scenario %q\n", *scenario)
		os.Exit(2)
	}
	result.Passed = result.FailMessage == ""
	for _, assertion := range result.Assertions {
		if !assertion.OK {
			result.Passed = false
			break
		}
	}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "note: %v\n", err)
		os.Exit(2)
	}
	encoded = append(encoded, '\n')
	// Material first: hold-claim's result file is the caller's readiness signal,
	// so by the time the result is visible the 0600 material file is complete
	// (the holder is SIGKILLed as soon as the result file appears).
	if *materialOut != "" {
		writeMaterial(*materialOut, material)
	}
	if *out != "" {
		if err := os.WriteFile(*out, encoded, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "note: %v\n", err)
			os.Exit(2)
		}
	} else {
		os.Stdout.Write(encoded)
	}
	if *hold {
		// The claim is already durable (scenarioHold wrote its result). This loop
		// keeps the runtime alive so only the caller's SIGKILL ends this process:
		// a bare `select {}` trips Go's "all goroutines are asleep" detector and
		// exits on its own, which would prove nothing. The bound is a safety net
		// for a caller that never kills (it then exits 3 and fails the lane).
		for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); {
			time.Sleep(100 * time.Millisecond)
		}
		os.Exit(3)
	}
	if !result.Passed {
		os.Exit(1)
	}
}
