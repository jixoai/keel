package harnessapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sandbox"
)

type sandboxListerFake struct {
	tenant uuid.UUID
	items  []sandbox.Summary
	calls  int
}

func (f *sandboxListerFake) List(_ context.Context, tenantID uuid.UUID) ([]sandbox.Summary, error) {
	f.calls++
	f.tenant = tenantID
	return f.items, nil
}

// TestListSandboxes pins the read surface: the tenant's summaries plus the
// deployment facts a settings page needs, and a 501 when the seam is unwired.
func TestListSandboxes(t *testing.T) {
	tenant := uuid.New()
	owner := uuid.New()
	fake := &sandboxListerFake{items: []sandbox.Summary{{
		ID:   uuid.New(),
		Name: "host-files",
		Kind: sandbox.KindHost,
		Owner: sandbox.Owner{
			TenantID: tenant, AccountID: owner, BotID: "bot-owner",
		},
		MountPoints: []string{"/host"},
		Commands:    []string{"cat", "ls"},
		EnvKeys:     []string{"LANG"},
	}}}
	server := httptest.NewServer(New(Config{
		Sandboxes:           fake,
		SandboxHostDevices:  true,
		SandboxHostCommands: true,
		Logger:              testLogger(),
	}))
	defer server.Close()

	var body struct {
		Sandboxes []sandbox.Summary `json:"sandboxes"`
		Policy    struct {
			HostDevices     bool   `json:"hostDevices"`
			HostCommands    bool   `json:"hostCommands"`
			WritableDevices bool   `json:"writableDevices"`
			Execution       string `json:"execution"`
			Guardian        string `json:"guardian"`
		} `json:"policy"`
	}
	code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/sandboxes", tenant, nil, &body)
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if fake.calls != 1 || fake.tenant != tenant {
		t.Fatalf("lister calls=%d tenant=%s, want one call for %s", fake.calls, fake.tenant, tenant)
	}
	if len(body.Sandboxes) != 1 || body.Sandboxes[0].Name != "host-files" {
		t.Fatalf("sandboxes = %+v", body.Sandboxes)
	}
	if !body.Policy.HostDevices || body.Policy.WritableDevices {
		t.Fatalf("policy = %+v", body.Policy)
	}
	if !body.Policy.HostCommands {
		t.Fatalf("policy = %+v, want hostCommands reported", body.Policy)
	}
	if body.Policy.Execution != "virtual" || body.Policy.Guardian != "deny_by_default" {
		t.Fatalf("policy = %+v", body.Policy)
	}
}

// TestListSandboxesNotWired pins the unwired answer: 501, not an empty list.
func TestListSandboxesNotWired(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()
	var body map[string]any
	code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/sandboxes", uuid.New(), nil, &body)
	if code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501 (body=%v)", code, body)
	}
}

// TestListSandboxesRequiresTenant pins the tenant header contract.
func TestListSandboxesRequiresTenant(t *testing.T) {
	server := httptest.NewServer(New(Config{Sandboxes: &sandboxListerFake{}, Logger: testLogger()}))
	defer server.Close()
	code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/sandboxes", uuid.Nil, nil, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", code)
	}
}
