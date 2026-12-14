package harnessapi

// Bot/Session ↔ Sandbox association routes over a real SQLite tenant (change
// keel-work-ia C.2/C.4 prerequisites). The Bot list is the effective union with
// source labels; add/remove edit only the Bot's own grant. The Session list is
// the explicit selection, and adding outside the Bot's effective access is the
// 403 sandbox_not_authorized refusal.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

type botSandboxAnswer struct {
	Sandboxes []struct {
		SandboxID     string   `json:"sandboxId"`
		Access        string   `json:"access"`
		DeviceID      string   `json:"deviceId"`
		ParentAddress string   `json:"parentAddress"`
		OwnerBotID    string   `json:"ownerBotId"`
		Sources       []string `json:"sources"`
	} `json:"sandboxes"`
}

type sessionSandboxAnswer struct {
	Sandboxes []struct {
		SandboxID string   `json:"sandboxId"`
		Access    string   `json:"access"`
		Sources   []string `json:"sources"`
	} `json:"sandboxes"`
}

func hasSource(sources []string, want string) bool {
	for _, source := range sources {
		if source == want {
			return true
		}
	}
	return false
}

func TestBotAndSessionSandboxGrantRoutes(t *testing.T) {
	api, st, tenant, accountID, ownerBotID, _ := newWorkIATestAPIWithAccess(t)
	server := httptest.NewServer(api)
	defer server.Close()
	ctx := context.Background()

	// The fixture Bot owns the device root; the grant tests use a second Bot so
	// the owner-bot branch cannot mask the project/bot union.
	owner, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	extraBot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "bot-extra", Name: "Extra", ProfileID: owner.ProfileID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateDevice(ctx, store.DeviceRecord{
		TenantID: tenant, DeviceID: "local", Name: "Local", OwnerBotID: ownerBotID,
		SSHAddress: "ssh://deploy@10.0.4.21:22", RootAddress: "device://local",
		Probed: true, Status: "online",
	}); err != nil {
		t.Fatal(err)
	}
	const childID = "sandbox://local/support"
	if _, err := st.CreateSandbox(ctx, store.SandboxRecord{
		TenantID: tenant, SandboxID: childID, DeviceID: "local",
		ParentAddress: "device://local", OwnerBotID: ownerBotID,
	}); err != nil {
		t.Fatal(err)
	}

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
	if code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/projects/"+projectID+"/members", tenant,
		map[string]any{"botId": extraBot.ID}, nil); code != http.StatusCreated {
		t.Fatalf("add project member = %d", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPost,
		server.URL+"/v1/projects/"+projectID+"/sandboxes", tenant,
		map[string]any{"sandboxId": childID, "access": "read"}, nil); code != http.StatusCreated {
		t.Fatalf("add project sandbox = %d", code)
	}

	botPath := server.URL + "/v1/bots/" + extraBot.ID + "/sandboxes"
	var list botSandboxAnswer
	if code := doJSON(t, server.Client(), http.MethodGet, botPath, tenant, nil, &list); code != http.StatusOK {
		t.Fatalf("list bot effective = %d", code)
	}
	if len(list.Sandboxes) != 1 || list.Sandboxes[0].Access != "read" ||
		!hasSource(list.Sandboxes[0].Sources, store.SandboxSourceProject) {
		t.Fatalf("project-only effective = %+v", list.Sandboxes)
	}

	// A Bot extra grant unions with the project group on the same Sandbox.
	if code := doJSON(t, server.Client(), http.MethodPost, botPath, tenant,
		map[string]any{"sandboxId": childID, "access": "write"}, nil); code != http.StatusCreated {
		t.Fatalf("add bot sandbox = %d", code)
	}
	if code := doJSON(t, server.Client(), http.MethodGet, botPath, tenant, nil, &list); code != http.StatusOK {
		t.Fatalf("relist bot effective = %d", code)
	}
	if list.Sandboxes[0].Access != "read,write" ||
		!hasSource(list.Sandboxes[0].Sources, store.SandboxSourceProject) ||
		!hasSource(list.Sandboxes[0].Sources, store.SandboxSourceBot) {
		t.Fatalf("project+bot effective = %+v", list.Sandboxes[0])
	}

	// Removing the Bot grant returns the Sandbox to project-only access.
	if code := doJSON(t, server.Client(), http.MethodDelete,
		botPath+"/"+url.PathEscape(childID), tenant, nil, nil); code != http.StatusOK {
		t.Fatalf("remove bot sandbox = %d", code)
	}
	if code := doJSON(t, server.Client(), http.MethodGet, botPath, tenant, nil, &list); code != http.StatusOK ||
		list.Sandboxes[0].Access != "read" {
		t.Fatalf("after bot removal = %d %+v", code, list.Sandboxes)
	}
	var refusal struct {
		Code string `json:"code"`
	}
	if code := doJSON(t, server.Client(), http.MethodDelete,
		botPath+"/"+url.PathEscape(childID), tenant, nil, &refusal); code != http.StatusNotFound ||
		refusal.Code != "bot_sandbox_not_found" {
		t.Fatalf("second removal = %d %q", code, refusal.Code)
	}

	// The owner Bot's effective set is full capability on the whole device.
	ownerPath := server.URL + "/v1/bots/" + ownerBotID + "/sandboxes"
	if code := doJSON(t, server.Client(), http.MethodGet, ownerPath, tenant, nil, &list); code != http.StatusOK ||
		len(list.Sandboxes) != 2 {
		t.Fatalf("owner effective list = %d %+v", code, list.Sandboxes)
	}
	for _, sandbox := range list.Sandboxes {
		if sandbox.Access != "read,write,delete" || !hasSource(sandbox.Sources, store.SandboxSourceOwnerBot) {
			t.Fatalf("owner effective row = %+v", sandbox)
		}
	}

	// Session selections: inside the effective set succeeds, outside is 403.
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: extraBot.ID,
		AccountID: accountID, CreatedByAccountID: accountID,
	}); err != nil {
		t.Fatal(err)
	}
	sessionPath := server.URL + "/v1/sessions/" + sessionID.String() + "/sandboxes"
	if code := doJSON(t, server.Client(), http.MethodPost, sessionPath, tenant,
		map[string]any{"sandboxId": childID}, nil); code != http.StatusCreated {
		t.Fatalf("add session sandbox = %d", code)
	}
	var selections sessionSandboxAnswer
	if code := doJSON(t, server.Client(), http.MethodGet, sessionPath, tenant, nil, &selections); code != http.StatusOK ||
		len(selections.Sandboxes) != 1 || selections.Sandboxes[0].Access != "read" {
		t.Fatalf("session selections = %d %+v", code, selections.Sandboxes)
	}
	if code := doJSON(t, server.Client(), http.MethodDelete,
		sessionPath+"/"+url.PathEscape(childID), tenant, nil, nil); code != http.StatusOK {
		t.Fatalf("remove session sandbox = %d", code)
	}
	if code := doJSON(t, server.Client(), http.MethodDelete,
		sessionPath+"/"+url.PathEscape(childID), tenant, nil, &refusal); code != http.StatusNotFound ||
		refusal.Code != "session_sandbox_not_found" {
		t.Fatalf("second session removal = %d %q", code, refusal.Code)
	}

	// Remove the project grant too: the Bot now has no access, so a selection is
	// refused with the stable sandbox_not_authorized code and writes nothing.
	if code := doJSON(t, server.Client(), http.MethodDelete,
		server.URL+"/v1/projects/"+projectID+"/sandboxes/"+url.PathEscape(childID), tenant, nil, nil); code != http.StatusOK {
		t.Fatalf("remove project sandbox = %d", code)
	}
	if code := doJSON(t, server.Client(), http.MethodPost, sessionPath, tenant,
		map[string]any{"sandboxId": childID}, &refusal); code != http.StatusForbidden ||
		refusal.Code != "sandbox_not_authorized" {
		t.Fatalf("unauthorized selection = %d %q", code, refusal.Code)
	}
	if code := doJSON(t, server.Client(), http.MethodGet, sessionPath, tenant, nil, &selections); code != http.StatusOK ||
		len(selections.Sandboxes) != 0 {
		t.Fatalf("refused selection persisted: %d %+v", code, selections.Sandboxes)
	}

	// Stable not-found answers for the two subjects.
	if code := doJSON(t, server.Client(), http.MethodGet,
		server.URL+"/v1/bots/missing-bot/sandboxes", tenant, nil, &refusal); code != http.StatusNotFound ||
		refusal.Code != "bot_not_found" {
		t.Fatalf("missing bot = %d %q", code, refusal.Code)
	}
	if code := doJSON(t, server.Client(), http.MethodGet,
		server.URL+"/v1/sessions/"+uuid.New().String()+"/sandboxes", tenant, nil, &refusal); code != http.StatusNotFound ||
		refusal.Code != "session_not_found" {
		t.Fatalf("missing session = %d %q", code, refusal.Code)
	}
}
