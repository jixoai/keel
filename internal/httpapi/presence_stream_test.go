package httpapi

// SSE device registration coverage (change keel-notify-devices, #349 stage 2).
// The stream endpoint is exercised over a real HTTP server and a real SQLite
// store: a stream that names a device must register presence, a query-param
// device id must work for native EventSource clients, and every disconnect
// must release the registration so the management view does not leak a
// permanently-online device.

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/stream"
)

type presenceStreamServer struct {
	server  *httptest.Server
	api     *Server
	hub     *Hub
	store   *store.Store
	tenant  uuid.UUID
	account uuid.UUID
	session uuid.UUID
}

func newPresenceStreamServer(t *testing.T) *presenceStreamServer {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "presence-stream.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "presence-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	logStore, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("sqlite kernel: %v", err)
	}
	kern := kernel.New(logStore, kernel.Options{})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewHub(st, log)
	api := New(Config{
		Store:     st,
		Hub:       hub,
		Edge:      kern,
		Events:    kern,
		Scheduler: stream.NewScheduler(10),
		Admitter:  stream.NewAdmitter(100, 200),
		Metrics:   &stream.Metrics{},
		Logger:    log,
	})
	// The production edge resolves the principal and puts it on the request
	// context; a client request context does not cross the wire. Wrap the
	// server handler so streamEvents sees the same identity the edge would set.
	account := uuid.New()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal := auth.Principal{
			Kind: auth.PrincipalHuman, TenantID: tenant, AccountID: account, SessionID: session,
			Username: "presence-test",
		}
		api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
	})
	hs := httptest.NewServer(handler)
	t.Cleanup(hs.Close)
	return &presenceStreamServer{
		server: hs, api: api, hub: hub, store: st, tenant: tenant, account: account, session: session,
	}
}

// openStream connects the SSE endpoint with the optional header/query device
// id. The request context carries the authenticated principal the edge would
// normally inject; closing the body cancels it and unblocks the handler.
func (s *presenceStreamServer) openStream(t *testing.T, header, query string) *http.Response {
	t.Helper()
	target := s.server.URL + "/v1/sessions/" + s.session.String() + "/events/stream"
	if query != "" {
		target += "?deviceId=" + url.QueryEscape(query)
	}
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", s.tenant.String())
	if header != "" {
		req.Header.Set("X-Keel-Device-ID", header)
	}
	res, err := s.server.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatalf("open stream: %v", err)
	}
	t.Cleanup(func() {
		res.Body.Close()
		cancel()
	})
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("stream status = %d: %s", res.StatusCode, body)
	}
	return res
}

func (s *presenceStreamServer) waitOnline(t *testing.T, deviceID string, want bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if s.hub.DeviceOnline(s.tenant, s.account, deviceID) == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("device %q online=%v did not become %v", deviceID, !want, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStreamDevicePresenceHeaderReferenceCounting(t *testing.T) {
	s := newPresenceStreamServer(t)
	first := s.openStream(t, "device-a", "")
	s.waitOnline(t, "device-a", true)
	second := s.openStream(t, "device-a", "")
	defer second.Body.Close()

	if got := hubPresenceEntries(s.hub); got != 1 {
		t.Fatalf("presence entries = %d, want one entry for two streams", got)
	}

	// Closing one of two streams keeps the device online.
	first.Body.Close()
	time.Sleep(50 * time.Millisecond)
	if !s.hub.DeviceOnline(s.tenant, s.account, "device-a") {
		t.Fatal("device went offline while the second stream was open")
	}
	if got := hubPresenceEntries(s.hub); got != 1 {
		t.Fatalf("presence entries = %d after one close, want 1", got)
	}

	// Closing the last stream takes it offline.
	second.Body.Close()
	s.waitOnline(t, "device-a", false)
	if got := hubPresenceEntries(s.hub); got != 0 {
		t.Fatalf("presence entries = %d after all closes, want 0", got)
	}
}

func TestStreamDevicePresenceQueryParameter(t *testing.T) {
	s := newPresenceStreamServer(t)
	res := s.openStream(t, "", "device-query")
	s.waitOnline(t, "device-query", true)
	res.Body.Close()
	s.waitOnline(t, "device-query", false)
}

func TestStreamDevicePresenceHeaderWinsOverQuery(t *testing.T) {
	s := newPresenceStreamServer(t)
	res := s.openStream(t, "device-header", "device-query")
	s.waitOnline(t, "device-header", true)
	if s.hub.DeviceOnline(s.tenant, s.account, "device-query") {
		t.Fatal("query device id was registered despite a header value")
	}
	res.Body.Close()
	s.waitOnline(t, "device-header", false)
}

func TestStreamWithoutDevicePresenceIsUnchanged(t *testing.T) {
	s := newPresenceStreamServer(t)
	res := s.openStream(t, "", "")
	if got := hubPresenceEntries(s.hub); got != 0 {
		t.Fatalf("a stream without a device id registered %d entries", got)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("stream without device id = %d", res.StatusCode)
	}
}

func TestStreamInvalidDevicePresenceIsIgnored(t *testing.T) {
	s := newPresenceStreamServer(t)
	// Over the 128-byte limit: the stream still opens, presence is skipped.
	res := s.openStream(t, strings.Repeat("x", 129), "")
	if got := hubPresenceEntries(s.hub); got != 0 {
		t.Fatalf("an over-long device id registered %d entries", got)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("stream with invalid device id = %d", res.StatusCode)
	}
	// A control character in the query form is rejected too.
	res2 := s.openStream(t, "", "bad\x01device")
	if got := hubPresenceEntries(s.hub); got != 0 {
		t.Fatalf("a control-character device id registered %d entries", got)
	}
	res2.Body.Close()
}

// TestStreamDevicePresenceTouchesLastSeen proves the registration path calls
// the throttled store touch: an already-subscribed device whose last_seen_at is
// an hour old is refreshed when its stream opens.
func TestStreamDevicePresenceTouchesLastSeen(t *testing.T) {
	s := newPresenceStreamServer(t)
	ctx := context.Background()
	base := time.Now().UTC().Add(-time.Hour)
	if _, err := s.store.UpsertNotificationDevice(ctx, store.NotificationDeviceRecord{
		TenantID: s.tenant, AccountID: s.account, DeviceID: "device-touch", Platform: "web",
		Endpoint: "https://push.example/touch", P256DH: "pk", Auth: "au",
		CreatedAt: base, LastSeenAt: base,
	}); err != nil {
		t.Fatalf("seed device: %v", err)
	}
	res := s.openStream(t, "device-touch", "")
	defer res.Body.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		records, _, err := s.store.ListNotificationDevices(ctx, s.tenant, s.account, true, nil, 10)
		if err != nil {
			t.Fatalf("list devices: %v", err)
		}
		if len(records) != 1 {
			t.Fatalf("device rows = %d, want 1", len(records))
		}
		if records[0].LastSeenAt.After(base) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("last_seen_at did not advance: %v", records[0].LastSeenAt)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// noFlusherWriter intentionally implements only the base ResponseWriter. The
// stream endpoint must reject it before registering presence.
type noFlusherWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *noFlusherWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *noFlusherWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(data)
}

func (w *noFlusherWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

// TestStreamWithoutFlusherDoesNotRegisterPresence pins the registration order:
// a connection the server cannot stream is rejected before the device registry
// sees it, so it cannot appear online even for the duration of the request.
func TestStreamWithoutFlusherDoesNotRegisterPresence(t *testing.T) {
	s := newPresenceStreamServer(t)
	req := httptest.NewRequest(http.MethodGet, "/v1/sessions/"+s.session.String()+"/events/stream", nil)
	req.Header.Set("X-Tenant-ID", s.tenant.String())
	req.Header.Set("X-Keel-Device-ID", "device-noflush")
	req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{
		Kind: auth.PrincipalHuman, TenantID: s.tenant, AccountID: s.account, SessionID: s.session,
	}))
	recorder := &noFlusherWriter{}
	// Call the mux directly: the server's logging wrapper adds a Flush method
	// to every writer, which would hide the property under test.
	s.api.mux.ServeHTTP(recorder, req)
	if recorder.status != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.status)
	}
	if got := hubPresenceEntries(s.hub); got != 0 {
		t.Fatalf("a non-streaming connection registered %d presence entries", got)
	}
}
