package harnessapi

// GET /v1/storage/events contract tests. A fake event source stands in for
// the manager broadcast so the tests pin the SSE surface: the snapshot frame,
// one storage fact per probe/rebind, the super-admin gate, the unwired 503 and
// the subscription release on cancellation.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/auth"
)

// fakeStorageEvents is the event-source double: one channel the test publishes
// to and a close counter so a leaked subscription is visible.
type fakeStorageEvents struct {
	mu        sync.Mutex
	events    chan StorageEvent
	closed    int
	subscribe int
}

func newFakeStorageEvents() *fakeStorageEvents {
	return &fakeStorageEvents{events: make(chan StorageEvent, 16)}
}

func (f *fakeStorageEvents) SubscribeStorageEvents() (StorageEventCursor, error) {
	f.mu.Lock()
	f.subscribe++
	f.mu.Unlock()
	return &fakeStorageEventCursor{source: f}, nil
}

func (f *fakeStorageEvents) publish(event StorageEvent) {
	f.events <- event
}

func (f *fakeStorageEvents) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

type fakeStorageEventCursor struct {
	source *fakeStorageEvents
	once   sync.Once
}

func (c *fakeStorageEventCursor) Next(ctx context.Context) (StorageEvent, bool) {
	select {
	case <-ctx.Done():
		return StorageEvent{}, false
	case event, ok := <-c.source.events:
		return event, ok
	}
}

func (c *fakeStorageEventCursor) Close() {
	c.once.Do(func() {
		c.source.mu.Lock()
		c.source.closed++
		c.source.mu.Unlock()
	})
}

// storageEventHarness is one SSE test server plus the doubles it was built
// with.
type storageEventHarness struct {
	server *httptest.Server
	events *fakeStorageEvents
	access *storageAccess
}

// newStorageEventAPI builds a server over the storage seam plus its event
// source. A nil principal means the edge middleware did not authenticate.
func newStorageEventAPI(t *testing.T, seam StorageService, events StorageEventSource, principal *auth.Principal, heartbeat time.Duration) *storageEventHarness {
	t.Helper()
	accessDouble := &storageAccess{fakeAccess: permitAllAccess()}
	api := New(Config{Storage: seam, StorageEvents: events, Access: accessDouble, Logger: testLogger(),
		StorageEventsHeartbeat: heartbeat})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if principal != nil {
			r = r.WithContext(auth.WithPrincipal(r.Context(), *principal))
		}
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return &storageEventHarness{server: server, events: newFakeStorageEventsIfNil(events), access: accessDouble}
}

// newFakeStorageEventsIfNil keeps the harness field usable for the unwired
// cases (which never subscribe).
func newFakeStorageEventsIfNil(events StorageEventSource) *fakeStorageEvents {
	if fake, ok := events.(*fakeStorageEvents); ok {
		return fake
	}
	return nil
}

// storageCall performs one request and returns the status and raw body, like
// storageAPIHarness.storageCall.
func (h *storageEventHarness) storageCall(t *testing.T, method, path string, body any, headers map[string]string) (int, string) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequest(method, h.server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := h.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(raw)
}

// storageEventFrame is one parsed SSE frame.
type storageEventFrame struct {
	event string
	data  string
}

// openStorageEventStream opens the SSE route and returns parsed frames plus a
// cancel that closes the connection.
func (h *storageEventHarness) openStorageEventStream(t *testing.T) (<-chan storageEventFrame, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, h.server.URL+"/v1/storage/events", nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	response, err := h.server.Client().Do(request)
	if err != nil {
		cancel()
		t.Fatalf("open stream: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		raw, _ := readAll(response.Body)
		response.Body.Close()
		cancel()
		t.Fatalf("stream status = %d body=%s", response.StatusCode, raw)
	}
	frames := make(chan storageEventFrame)
	go func() {
		defer close(frames)
		defer response.Body.Close()
		reader := bufio.NewReader(response.Body)
		for {
			frame, ok := parseStorageEventFrame(reader)
			if !ok {
				return
			}
			if frame.event == "" {
				// A comment/heartbeat frame: keep reading.
				continue
			}
			frames <- frame
		}
	}()
	return frames, cancel
}

func readAll(body interface{ Read([]byte) (int, error) }) ([]byte, error) {
	var out []byte
	buf := make([]byte, 4096)
	for {
		n, err := body.Read(buf)
		out = append(out, buf[:n]...)
		if err != nil {
			return out, err
		}
	}
}

// parseStorageEventFrame reads one SSE block.
func parseStorageEventFrame(reader *bufio.Reader) (storageEventFrame, bool) {
	var frame storageEventFrame
	seen := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return storageEventFrame{}, false
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if seen {
				return frame, true
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			// A heartbeat/comment line is part of the current block; the
			// terminating blank line follows.
			seen = true
			continue
		}
		seen = true
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimPrefix(value, " ")
		switch key {
		case "event":
			frame.event = value
		case "data":
			frame.data = value
		}
	}
}

// nextStorageEvent waits for one named frame.
func nextStorageEvent(t *testing.T, frames <-chan storageEventFrame, name string) storageEventFrame {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case frame, ok := <-frames:
			if !ok {
				t.Fatalf("stream closed before event %q", name)
			}
			if frame.event == name {
				return frame
			}
		case <-deadline:
			t.Fatalf("event %q did not arrive", name)
		}
	}
}

// TestStorageEventsSnapshotFirst proves the first frame carries the current
// mounts and bindings without a second GET.
func TestStorageEventsSnapshotFirst(t *testing.T) {
	seam := newFakeStorage()
	events := newFakeStorageEvents()
	harness := newStorageEventAPI(t, seam, events, superAdminPrincipal(), 0)
	frames, cancel := harness.openStorageEventStream(t)
	defer cancel()

	frame := nextStorageEvent(t, frames, "snapshot")
	var snapshot StorageEventsSnapshot
	if err := json.Unmarshal([]byte(frame.data), &snapshot); err != nil {
		t.Fatalf("snapshot body: %v (%s)", err, frame.data)
	}
	if snapshot.CoreMount != "core-local" || snapshot.Revision != 1 {
		t.Fatalf("snapshot head = %+v", snapshot)
	}
	if len(snapshot.Mounts) != 2 || snapshot.Mounts[0].Name != "core-local" {
		t.Fatalf("snapshot mounts = %+v", snapshot.Mounts)
	}
	if len(snapshot.Bindings) != 3 {
		t.Fatalf("snapshot bindings = %+v", snapshot.Bindings)
	}
	assertNoSecret(t, frame.data)
}

// TestStorageEventsStreamFacts proves a probe fact and a binding fact reach the
// stream in the wire shape, and that cancellation releases the subscription.
func TestStorageEventsStreamFacts(t *testing.T) {
	seam := newFakeStorage()
	events := newFakeStorageEvents()
	harness := newStorageEventAPI(t, seam, events, superAdminPrincipal(), 0)
	frames, cancel := harness.openStorageEventStream(t)
	nextStorageEvent(t, frames, "snapshot")

	events.publish(StorageEvent{Type: "mount", Mount: "team-pg", Health: "unavailable", At: "2026-12-06T00:00:00Z"})
	frame := nextStorageEvent(t, frames, "storage")
	var mountEvent StorageEvent
	if err := json.Unmarshal([]byte(frame.data), &mountEvent); err != nil {
		t.Fatalf("mount event: %v (%s)", err, frame.data)
	}
	if mountEvent.Type != "mount" || mountEvent.Mount != "team-pg" || mountEvent.Health != "unavailable" {
		t.Fatalf("mount event = %+v", mountEvent)
	}

	events.publish(StorageEvent{Type: "bindings", Revision: 7, Scopes: []string{"board"}})
	frame = nextStorageEvent(t, frames, "storage")
	var bindingEvent StorageEvent
	if err := json.Unmarshal([]byte(frame.data), &bindingEvent); err != nil {
		t.Fatalf("binding event: %v (%s)", err, frame.data)
	}
	if bindingEvent.Type != "bindings" || bindingEvent.Revision != 7 || len(bindingEvent.Scopes) != 1 {
		t.Fatalf("binding event = %+v", bindingEvent)
	}
	assertNoSecret(t, frame.data)

	// Cancellation must release the subscription: a leaked one would keep
	// counting on the source after the client is gone.
	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if events.closeCount() == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("subscription not closed after cancellation (closes=%d)", events.closeCount())
}

// TestStorageEventsRequireSuperAdmin proves the same gate as the other storage
// routes: 401 without a principal and 403 for a non-super-admin.
func TestStorageEventsRequireSuperAdmin(t *testing.T) {
	seam := newFakeStorage()
	events := newFakeStorageEvents()
	// 401: no principal.
	harness := newStorageEventAPI(t, seam, events, nil, 0)
	code, raw := harness.storageCall(t, http.MethodGet, "/v1/storage/events", nil, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated = %d body=%s", code, raw)
	}
	if events.subscribe != 0 {
		t.Fatalf("the event source was subscribed before authentication")
	}

	// 403: a tenant principal.
	principal := auth.Principal{
		Kind: auth.PrincipalHuman, TenantID: storageTestTenant,
		AccountID: uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-222222222222"), Username: "tenant-admin",
	}
	harness = newStorageEventAPI(t, seam, events, &principal, 0)
	code, raw = harness.storageCall(t, http.MethodGet, "/v1/storage/events", nil, nil)
	if code != http.StatusForbidden {
		t.Fatalf("non-super-admin = %d body=%s", code, raw)
	}
	if !strings.Contains(raw, storageCodeForbidden) {
		t.Fatalf("forbidden code missing: %s", raw)
	}
	if events.subscribe != 0 {
		t.Fatalf("a non-super-admin reached the event source")
	}
	if len(harness.access.denials) != 1 || harness.access.denials[0].Allow {
		t.Fatalf("denials = %+v", harness.access.denials)
	}
}

// TestStorageEventsUnwired proves a deployment without the event source answers
// 503 with its own code and reports storage.events=false.
func TestStorageEventsUnwired(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageEventAPI(t, seam, nil, superAdminPrincipal(), 0)
	code, raw := harness.storageCall(t, http.MethodGet, "/v1/storage/events", nil, nil)
	if code != http.StatusServiceUnavailable {
		t.Fatalf("unwired events = %d body=%s", code, raw)
	}
	if !strings.Contains(raw, storageCodeEventsUnavailable) {
		t.Fatalf("unwired code missing: %s", raw)
	}
	code, raw = harness.storageCall(t, http.MethodGet, "/v1/capabilities", nil, nil)
	var body Capabilities
	decode(t, raw, &body)
	if body.Features["storage.events"] {
		t.Fatalf("storage.events = true without an event source (body %s)", raw)
	}
}

// TestStorageEventsCapability proves the flag follows both halves of the seam
// and the super-admin gate the SSE route applies: a non-super-admin is not told
// it may open the stream.
func TestStorageEventsCapability(t *testing.T) {
	for _, tc := range []struct {
		name      string
		seam      StorageService
		events    StorageEventSource
		principal *auth.Principal
		want      bool
	}{
		{"unwired", nil, nil, superAdminPrincipal(), false},
		{"seam only", newFakeStorage(), nil, superAdminPrincipal(), false},
		{"both", newFakeStorage(), newFakeStorageEvents(), superAdminPrincipal(), true},
		{"both, tenant admin", newFakeStorage(), newFakeStorageEvents(), tenantAdminPrincipal(), false},
		{"both, unauthenticated", newFakeStorage(), newFakeStorageEvents(), nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			harness := newStorageEventAPI(t, tc.seam, tc.events, tc.principal, 0)
			code, raw := harness.storageCall(t, http.MethodGet, "/v1/capabilities", nil, nil)
			if code != http.StatusOK {
				t.Fatalf("capabilities = %d body=%s", code, raw)
			}
			var body Capabilities
			decode(t, raw, &body)
			if body.Features["storage.events"] != tc.want {
				t.Fatalf("storage.events = %v, want %v", body.Features["storage.events"], tc.want)
			}
		})
	}
}

// TestStorageEventsHeaders pin the SSE transport headers a fetch-stream client
// relies on, including the spec's Cache-Control/Connection pair.
func TestStorageEventsHeaders(t *testing.T) {
	harness := newStorageEventAPI(t, newFakeStorage(), newFakeStorageEvents(), superAdminPrincipal(), 0)
	request, err := http.NewRequest(http.MethodGet, harness.server.URL+"/v1/storage/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := harness.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	wants := map[string]string{
		"Content-Type":  "text/event-stream",
		"Cache-Control": "no-cache",
		"Connection":    "keep-alive",
	}
	for name, prefix := range wants {
		if got := response.Header.Get(name); !strings.HasPrefix(got, prefix) {
			t.Fatalf("%s = %q, want prefix %q", name, got, prefix)
		}
	}
	if got := response.Header.Get("X-Accel-Buffering"); got != "no" {
		t.Fatalf("X-Accel-Buffering = %q, want no", got)
	}
}

// TestStorageEventsHeartbeat proves an idle stream emits the keepalive comment,
// so a proxy does not drop it.
func TestStorageEventsHeartbeat(t *testing.T) {
	seam := newFakeStorage()
	events := newFakeStorageEvents()
	harness := newStorageEventAPI(t, seam, events, superAdminPrincipal(), 40*time.Millisecond)
	frames, cancel := harness.openStorageEventStream(t)
	defer cancel()
	nextStorageEvent(t, frames, "snapshot")

	// The parser skips comments, so the heartbeat is observed on the raw socket
	// by opening the connection directly and scanning for ": ping".
	request, err := http.NewRequest(http.MethodGet, harness.server.URL+"/v1/storage/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	principal := *superAdminPrincipal()
	request = request.WithContext(auth.WithPrincipal(context.Background(), principal))
	response, err := harness.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read heartbeat: %v", err)
		}
		if strings.TrimSpace(line) == ": ping" {
			return
		}
	}
	t.Fatal("no heartbeat comment on an idle stream")
}
