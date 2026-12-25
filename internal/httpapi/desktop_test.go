package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

const desktopTestToken = "desktop-exit-token-0123456789abcdef"

// newDesktopExitServer builds a server whose only wired seam is the desktop
// exit route; the test uses httptest's loopback listener.
func newDesktopExitServer(t *testing.T, exit *DesktopExit) *httptest.Server {
	t.Helper()
	srv := New(Config{DesktopExit: exit, Logger: discardLogger()})
	return httptest.NewServer(srv)
}

func desktopRequest(t *testing.T, url, token string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url+"/v1/runtime/shutdown", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set(DesktopTokenHeader, token)
	}
	return req
}

// TestDesktopExitAcceptsAndRequestsOnce pins the happy path: the token is the
// authority, a missing or wrong token answers 401 without invoking the seam,
// and the client sees 202 before the teardown starts.
func TestDesktopExitAcceptsAndRequestsOnce(t *testing.T) {
	var requests atomic.Int32
	exit := &DesktopExit{
		Token:   desktopTestToken,
		Request: func(source string) { requests.Add(1) },
	}
	hs := newDesktopExitServer(t, exit)
	defer hs.Close()

	res, err := hs.Client().Do(desktopRequest(t, hs.URL, desktopTestToken))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", res.StatusCode)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("exit seam ran %d times, want 1", got)
	}

	for _, token := range []string{"", "wrong-token"} {
		res, err := hs.Client().Do(desktopRequest(t, hs.URL, token))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("token %q status = %d, want 401", token, res.StatusCode)
		}
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("a rejected request invoked the seam: %d calls", got)
	}
}

// TestDesktopExitUnwiredAnswers503 pins the deployment boundary: serve, daemon
// and the browser fallback have no seam, so a tenant can never end them.
func TestDesktopExitUnwiredAnswers503(t *testing.T) {
	hs := newDesktopExitServer(t, nil)
	defer hs.Close()
	res, err := hs.Client().Do(desktopRequest(t, hs.URL, desktopTestToken))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", res.StatusCode)
	}
}

// TestDesktopExitSurvivesDrain pins the idempotent-duplicate contract: a quit
// request that races the teardown must still be answered, not 503'd by the
// drain gate.
func TestDesktopExitSurvivesDrain(t *testing.T) {
	drain := NewDrainer(1000, 1000)
	drain.Begin()
	var requests atomic.Int32
	exit := &DesktopExit{Token: desktopTestToken, Request: func(string) { requests.Add(1) }}
	srv := New(Config{DesktopExit: exit, Drain: drain, Logger: discardLogger()})
	hs := httptest.NewServer(srv)
	defer hs.Close()

	res, err := hs.Client().Do(desktopRequest(t, hs.URL, desktopTestToken))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("draining status = %d, want 202", res.StatusCode)
	}
}

// TestDesktopExitRequiresLoopbackPeer pins the transport boundary: a token
// leaked to a proxied caller still cannot end the product.
func TestDesktopExitRequiresLoopbackPeer(t *testing.T) {
	var requests atomic.Int32
	exit := &DesktopExit{Token: desktopTestToken, Request: func(string) { requests.Add(1) }}
	handler := New(Config{DesktopExit: exit, Logger: discardLogger()})

	req := httptest.NewRequest(http.MethodPost, "/v1/runtime/shutdown", strings.NewReader("{}"))
	req.Header.Set(DesktopTokenHeader, desktopTestToken)
	req.RemoteAddr = netip.MustParseAddrPort("203.0.113.7:54321").String()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback status = %d, want 403", rec.Code)
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("a non-loopback request reached the exit seam")
	}

	// The same request over the loopback listener succeeds, so the test above
	// fails for the peer check, not for some unrelated condition.
	req.RemoteAddr = netip.MustParseAddrPort("127.0.0.1:54321").String()
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("loopback status = %d, want 202", rec.Code)
	}
}

// TestDesktopExitRequestIsTheDeclaredSource pins the trigger label the host
// logs: the client's request is distinguishable from the child-exit watch.
func TestDesktopExitRequestIsTheDeclaredSource(t *testing.T) {
	// Register controls the last source the seam saw; the route passes the
	// label so a host log names where the exit came from.
	var last atomic.Value
	exit := &DesktopExit{Token: desktopTestToken, Request: func(source string) { last.Store(source) }}
	hs := newDesktopExitServer(t, exit)
	defer hs.Close()
	res, err := hs.Client().Do(desktopRequest(t, hs.URL, desktopTestToken))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got, _ := last.Load().(string); got != desktopExitSource {
		t.Fatalf("source = %q, want %q", got, desktopExitSource)
	}
}
