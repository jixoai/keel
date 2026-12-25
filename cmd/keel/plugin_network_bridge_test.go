package main

// The serving edge of the plugin network bridge (change
// keel-plugin-network-bridge): the auth middleware must classify `/plugin/`
// as a capability surface (no session, but no identity smuggling either), the
// deployment switch must fail closed on an unknown value, and a deployment
// with the switch off must answer 404 for the whole namespace instead of
// exposing an unregistered handler.

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/netbridge"
)

func TestPluginBridgeRouteClassification(t *testing.T) {
	cases := map[string]bool{
		"/plugin/com.fde2e.bu/link/abc":       true,
		"/plugin/com.fde2e.bu/api/executor":   true,
		"/plugin/":                            true,
		"/plugins/com.fde2e.bu/ui/index.html": false, // hosted UI keeps the session
		"/v1/plugins":                         false,
		"/plugin":                             false, // no trailing slash: not the namespace
		"/app-shell/feed.json":                false,
	}
	for path, want := range cases {
		if got := pluginBridgeRoute(path); got != want {
			t.Fatalf("pluginBridgeRoute(%q) = %v, want %v", path, got, want)
		}
	}
}

// TestPluginBridgePassesThroughTheAuthEdge proves the capability surface is
// reachable without a session in the strictest deployment mode: the plugin's
// token is the only authority, so the middleware must not answer 401 first.
// The middleware itself injects nothing on this branch; the netbridge forwarder
// then strips anything a client sent (covered by netbridge's own tests).
func TestPluginBridgePassesThroughTheAuthEdge(t *testing.T) {
	controller := &authController{
		cfg:    authConfig{Mode: authModeRequired, TenantID: uuid.New()},
		logger: slog.Default(),
	}
	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		// The edge must not have resolved a principal for this surface.
		if r.Header.Get("X-Tenant-ID") != "" && r.Header.Get("X-Tenant-ID") != "forged" {
			t.Errorf("auth edge injected X-Tenant-ID = %q", r.Header.Get("X-Tenant-ID"))
		}
		w.WriteHeader(http.StatusNoContent)
	})
	request := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/abc", nil)
	request.RemoteAddr = "127.0.0.1:54321"
	request.Host = "127.0.0.1:54321"
	request.Header.Set("X-Tenant-ID", "forged")
	recorder := httptest.NewRecorder()
	controller.serve(recorder, request, next)
	if !reached || recorder.Code != http.StatusNoContent {
		t.Fatalf("/plugin without a session = %d, reached=%v; want 204/true (the plugin token is the authority)", recorder.Code, reached)
	}
}

func TestPluginNetworkBridgeSwitchFailsClosedOnUnknownValue(t *testing.T) {
	enabled := map[string]bool{
		"":         true,
		"on":       true,
		"  ON  ":   true,
		"1":        true,
		"true":     true,
		"enabled":  true,
		"off":      false,
		"0":        false,
		"false":    false,
		"disabled": false,
		"garbage":  false, // an operator typo must not open a public surface
	}
	for value, want := range enabled {
		if got := pluginNetworkBridgeEnabled(value); got != want {
			t.Fatalf("pluginNetworkBridgeEnabled(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestNetworkBridgeHandlerAnswers404WhenDisabled(t *testing.T) {
	var surface *pluginSurface
	handler := surface.networkBridgeHandler()
	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", rec.Body.String())
	}
	if body["code"] != "E_NO_BRIDGE" || body["gateway"] != netbridge.KeyPrefix {
		t.Fatalf("body = %v", body)
	}
	// An enabled deployment without a registry is the same honest 404.
	wired := &pluginSurface{}
	if rec := httptest.NewRecorder(); true {
		wired.networkBridgeHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("unwired registry status = %d, want 404", rec.Code)
		}
	}
}

func TestNetworkBridgeHandlerDispatchesToRegistry(t *testing.T) {
	registry := netbridge.NewRegistry(nil)
	surface := &pluginSurface{networkBridge: registry}
	handler := surface.networkBridgeHandler()
	req := httptest.NewRequest(http.MethodGet, "/plugin/demo.plugin/link/x", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	// No registration yet: the registry's own 404, still a platform refusal.
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", rec.Body.String())
	}
	if body["gateway"] != netbridge.KeyPrefix {
		t.Fatalf("gateway marker missing: %v", body)
	}
}
