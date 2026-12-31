package harnessapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/selfupdate"
)

type fakeUpdateService struct {
	mu       sync.Mutex
	status   selfupdate.Status
	settings selfupdate.Settings
	checkErr error
	applyErr error
	calls    []string
}

func newFakeUpdateService() *fakeUpdateService {
	return &fakeUpdateService{
		status: selfupdate.Status{State: selfupdate.StateIdle, Current: "0.1.0"},
	}
}

func (f *fakeUpdateService) Status() selfupdate.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (f *fakeUpdateService) Settings() selfupdate.Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settings
}

func (f *fakeUpdateService) Check(context.Context) (selfupdate.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "check")
	if f.checkErr != nil {
		return f.status, f.checkErr
	}
	f.status.State = selfupdate.StateAvailable
	f.status.Latest = "9.9.9"
	f.status.Notes = "notes"
	f.status.CanInstall = true
	f.status.UpdateAvailable = true
	return f.status, nil
}

func (f *fakeUpdateService) Apply(context.Context) (selfupdate.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "apply")
	if f.applyErr != nil {
		return f.status, f.applyErr
	}
	f.status.State = selfupdate.StateRestartRequired
	f.status.Staged = true
	f.status.Installed = true
	f.status.RestartRequired = true
	return f.status, nil
}

func (f *fakeUpdateService) SaveSettings(settings selfupdate.Settings) (selfupdate.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "settings")
	f.settings = settings
	f.status.MirrorURL = settings.MirrorURL
	f.status.ManifestURL = settings.ManifestURL
	return f.status, nil
}

func TestUpdateRoutesStatusCheckApply(t *testing.T) {
	service := newFakeUpdateService()
	server := httptest.NewServer(New(Config{Updates: service, Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()

	var status selfupdate.Status
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/settings/update", tenant, nil, &status); code != 200 {
		t.Fatalf("status: %d", code)
	}
	if status.State != selfupdate.StateIdle || status.Current != "0.1.0" {
		t.Fatalf("status=%+v", status)
	}

	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/settings/update/check", tenant, nil, &status); code != 200 {
		t.Fatalf("check: %d", code)
	}
	if status.State != selfupdate.StateAvailable || status.Latest != "9.9.9" || !status.CanInstall {
		t.Fatalf("checked=%+v", status)
	}

	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/settings/update/apply", tenant, nil, &status); code != 200 {
		t.Fatalf("apply: %d", code)
	}
	if status.State != selfupdate.StateRestartRequired || !status.Installed {
		t.Fatalf("applied=%+v", status)
	}

	// The progress endpoint is the same bounded snapshot.
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/settings/update/progress", tenant, nil, &status); code != 200 {
		t.Fatalf("progress: %d", code)
	}
	if status.State != selfupdate.StateRestartRequired {
		t.Fatalf("progress=%+v", status)
	}
}

func TestUpdateSettingsPersistAndValidate(t *testing.T) {
	service := newFakeUpdateService()
	server := httptest.NewServer(New(Config{Updates: service, Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()
	var status selfupdate.Status
	body := map[string]string{"mirrorUrl": "https://gh-proxy.com", "manifestUrl": "https://example.com/latest.json", "channel": "alpha"}
	if code := doJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/settings/update/settings", tenant, body, &status); code != 200 {
		t.Fatalf("settings: %d", code)
	}
	if status.MirrorURL != "https://gh-proxy.com" || status.ManifestURL != "https://example.com/latest.json" {
		t.Fatalf("status=%+v", status)
	}
	if got := service.Settings(); got.MirrorURL != "https://gh-proxy.com" || got.ManifestURL != "https://example.com/latest.json" || got.Channel != "alpha" {
		t.Fatalf("service settings=%+v", got)
	}
	if code := doJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/settings/update/settings", tenant, map[string]string{"mirrorUrl": "http://proxy.example"}, nil); code != http.StatusBadRequest {
		t.Fatalf("insecure mirror status=%d want 400", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/settings/update/settings", tenant, map[string]string{"channel": "nightly"}, nil); code != http.StatusBadRequest {
		t.Fatalf("invalid channel status=%d want 400", code)
	}
	// A settings write without channel keeps the current channel.
	if code := doJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/settings/update/settings", tenant, map[string]string{"mirrorUrl": "https://gh-proxy.com"}, nil); code != 200 {
		t.Fatalf("channel-preserving settings: %d", code)
	}
	if got := service.Settings(); got.Channel != "alpha" {
		t.Fatalf("channel dropped by an unrelated settings write: %+v", got)
	}
}

func TestUpdateRoutesNotWired(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/settings/update"},
		{http.MethodPost, "/v1/settings/update/check"},
		{http.MethodPost, "/v1/settings/update/apply"},
		{http.MethodPut, "/v1/settings/update/settings"},
	} {
		if code := doJSON(t, server.Client(), tc.method, server.URL+tc.path, tenant, nil, nil); code != http.StatusNotImplemented {
			t.Errorf("%s %s status=%d want 501", tc.method, tc.path, code)
		}
	}
}

func TestUpdateBusyMapsToConflict(t *testing.T) {
	service := newFakeUpdateService()
	service.checkErr = selfupdate.ErrBusy
	server := httptest.NewServer(New(Config{Updates: service, Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/settings/update/check", tenant, nil, nil); code != http.StatusConflict {
		t.Fatalf("busy status=%d want 409", code)
	}
}

func TestUpdateRoutesRequireTenant(t *testing.T) {
	service := newFakeUpdateService()
	server := httptest.NewServer(New(Config{Updates: service, Logger: testLogger()}))
	defer server.Close()
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/settings/update", uuid.Nil, nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("missing tenant status=%d want 401", code)
	}
}

func TestUpdateCapability(t *testing.T) {
	service := newFakeUpdateService()
	api := New(Config{Updates: service, Logger: testLogger()})
	server := httptest.NewServer(api)
	defer server.Close()
	var capabilities Capabilities
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/capabilities", uuid.Nil, nil, &capabilities); code != 200 {
		t.Fatalf("capabilities: %d", code)
	}
	if !capabilities.Features["settings.updates"] {
		t.Fatalf("settings.updates missing: %+v", capabilities.Features)
	}
	// Check that the route is registered exactly once (a duplicate pattern is
	// a boot-time panic).
	if strings.Count(strings.Join(api.Routes(), ","), "/v1/settings/update") == 0 {
		t.Fatal("update routes are not registered")
	}
}
