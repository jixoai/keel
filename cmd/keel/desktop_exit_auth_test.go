package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jixoai/keel/internal/httpapi"
)

// TestDesktopExitRouteUnderAuthRequired pins the premise of the auth edge's
// exemption: with auth=required and NO session, the token-authoritative exit
// route is forwarded (not answered by the session middleware) and the handler
// still answers 401 without a token. A valid per-launch token is the product
// exit right and is enough; no account session exists in a native launch.
func TestDesktopExitRouteUnderAuthRequired(t *testing.T) {
	const token = "desktop-exit-route-test-token"
	var requests atomic.Int32
	product := httpapi.New(httpapi.Config{
		DesktopExit: &httpapi.DesktopExit{
			Token:   token,
			Request: func(string) { requests.Add(1) },
		},
		Logger: discardLogger(),
	})
	edge := &authController{
		cfg:    authConfig{Mode: authModeRequired},
		logger: discardLogger(),
	}
	server := httptest.NewServer(edge.wrap(product))
	defer server.Close()

	post := func(token string) *http.Response {
		t.Helper()
		request, err := http.NewRequest(http.MethodPost, server.URL+"/v1/runtime/shutdown", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			request.Header.Set(httpapi.DesktopTokenHeader, token)
		}
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response
	}

	if response := post(""); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-session/no-token status = %d, want 401", response.StatusCode)
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("a rejected token started the teardown %d times", got)
	}
	if response := post(token); response.StatusCode != http.StatusAccepted {
		t.Fatalf("no-session/valid-token status = %d, want 202", response.StatusCode)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("valid token requests = %d, want 1", got)
	}
}
