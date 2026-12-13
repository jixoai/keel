package harnessapi

// Project ↔ Sandbox grant routes (change keel-work-ia, B.4) over a real SQLite
// tenant. The grant is an authorization group: adding/removing it never touches
// the sandbox row and never creates Bot/Session rows (those endpoints belong to
// a later slice and are asserted absent by route shape).

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

func createProjectSandboxFixture(t *testing.T, st *store.Store, tenant uuid.UUID, botID string) string {
	t.Helper()
	ctx := context.Background()
	if _, err := st.CreateDevice(ctx, store.DeviceRecord{
		TenantID: tenant, DeviceID: "local", Name: "Local",
		SSHAddress: "ssh://owner@127.0.0.1:22", RootAddress: "device://local",
		Probed: true, Status: "online",
	}); err != nil {
		t.Fatalf("create device: %v", err)
	}
	if _, err := st.CreateSandbox(ctx, store.SandboxRecord{
		TenantID: tenant, SandboxID: "device://local", DeviceID: "local", OwnerBotID: botID,
	}); err != nil {
		t.Fatalf("create root sandbox: %v", err)
	}
	const sandboxID = "sandbox://local/support"
	if _, err := st.CreateSandbox(ctx, store.SandboxRecord{
		TenantID: tenant, SandboxID: sandboxID, DeviceID: "local",
		ParentAddress: "device://local", OwnerBotID: botID,
	}); err != nil {
		t.Fatalf("create child sandbox: %v", err)
	}
	return sandboxID
}

func TestProjectSandboxGrantRoutes(t *testing.T) {
	api, st, tenant, _, botID, fa := newWorkIATestAPIWithAccess(t)
	server := httptest.NewServer(api)
	defer server.Close()
	sandboxID := createProjectSandboxFixture(t, st, tenant, botID)

	var created struct {
		Project struct {
			ProjectID string `json:"projectId"`
		} `json:"project"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, server.URL+"/v1/projects", tenant,
		map[string]any{"name": "售后沙箱"}, &created); code != http.StatusCreated {
		t.Fatalf("create project = %d", code)
	}
	projectID := created.Project.ProjectID
	sandboxPath := server.URL + "/v1/projects/" + projectID + "/sandboxes"

	var grant struct {
		ProjectID string `json:"projectId"`
		SandboxID string `json:"sandboxId"`
		Access    string `json:"access"`
		Created   bool   `json:"created"`
	}
	if code := doJSON(t, server.Client(), http.MethodPost, sandboxPath, tenant,
		map[string]any{"sandboxId": sandboxID, "access": "read,write"}, &grant); code != http.StatusCreated {
		t.Fatalf("add grant = %d", code)
	}
	if grant.Access != "read,write" || !grant.Created || grant.SandboxID != sandboxID {
		t.Fatalf("grant answer = %+v", grant)
	}

	var list struct {
		Sandboxes []struct {
			SandboxID     string `json:"sandboxId"`
			Access        string `json:"access"`
			DeviceID      string `json:"deviceId"`
			ParentAddress string `json:"parentAddress"`
		} `json:"sandboxes"`
	}
	if code := doJSON(t, server.Client(), http.MethodGet, sandboxPath, tenant, nil, &list); code != http.StatusOK {
		t.Fatalf("list grants = %d", code)
	}
	if len(list.Sandboxes) != 1 || list.Sandboxes[0].SandboxID != sandboxID ||
		list.Sandboxes[0].DeviceID != "local" || list.Sandboxes[0].ParentAddress != "device://local" {
		t.Fatalf("grants = %+v", list.Sandboxes)
	}

	// A second add updates the access in place (200, created=false).
	if code := doJSON(t, server.Client(), http.MethodPost, sandboxPath, tenant,
		map[string]any{"sandboxId": sandboxID, "access": "read,write,delete"}, &grant); code != http.StatusOK {
		t.Fatalf("update grant = %d", code)
	}
	if grant.Created || grant.Access != "read,write,delete" {
		t.Fatalf("updated grant = %+v", grant)
	}

	// Removing the grant keeps the sandbox row.
	if code := doJSON(t, server.Client(), http.MethodDelete,
		sandboxPath+"/"+url.PathEscape(sandboxID), tenant, nil, nil); code != http.StatusOK {
		t.Fatalf("remove grant = %d", code)
	}
	if _, err := st.GetSandbox(context.Background(), tenant, sandboxID); err != nil {
		t.Fatalf("sandbox disappeared with its grant: %v", err)
	}
	if code := doJSON(t, server.Client(), http.MethodGet, sandboxPath, tenant, nil, &list); code != http.StatusOK || len(list.Sandboxes) != 0 {
		t.Fatalf("grants after removal = %d %+v", code, list.Sandboxes)
	}

	// Stable errors: missing grant, missing sandbox, invalid access.
	if code := doJSON(t, server.Client(), http.MethodDelete,
		sandboxPath+"/"+url.PathEscape(sandboxID), tenant, nil, nil); code != http.StatusNotFound {
		t.Fatalf("second removal = %d, want 404", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, sandboxPath, tenant,
		map[string]any{"sandboxId": "sandbox://local/missing", "access": "read"}, nil); code != http.StatusNotFound {
		t.Fatalf("missing sandbox grant = %d, want 404", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, sandboxPath, tenant,
		map[string]any{"sandboxId": sandboxID, "access": "read,admin"}, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown access = %d, want 400", code)
	}

	// project.manage denial is a 403 at the edge, before the store is reached.
	fa.decisions = map[string]access.Decision{
		access.KeyProjectManage: {
			Allow: false, Key: access.KeyProjectManage,
			Reason: access.ReasonMissingGrant, Detail: "no project.manage grant",
		},
	}
	if code := doJSON(t, server.Client(), http.MethodPost, sandboxPath, tenant,
		map[string]any{"sandboxId": sandboxID, "access": "read"}, nil); code != http.StatusForbidden {
		t.Fatalf("denied grant = %d, want 403", code)
	}
}
