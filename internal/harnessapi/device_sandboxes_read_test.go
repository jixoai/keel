package harnessapi

// Device sandbox read surface over a real SQLite tenant (change
// keel-bash-modules, slice 1a, tasks B.0–B.3): the list is row-visible in the
// store query, the parent filter is server-side, show decodes an escaped
// address and an invisible row is the same 404 as a missing one.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

type deviceSandboxListAnswer struct {
	Sandboxes []struct {
		SandboxID     string `json:"sandboxId"`
		DeviceID      string `json:"deviceId"`
		ParentAddress string `json:"parentAddress"`
	} `json:"sandboxes"`
}

type deviceSandboxShowAnswer struct {
	Sandbox struct {
		SandboxID     string   `json:"sandboxId"`
		DeviceID      string   `json:"deviceId"`
		ParentAddress string   `json:"parentAddress"`
		OwnerBotID    string   `json:"ownerBotId"`
		Access        string   `json:"access"`
		AllowPaths    []string `json:"allowPaths"`
		Profile       *struct {
			MountPoints []string `json:"mountPoints"`
			EnvKeys     []string `json:"envKeys"`
		} `json:"profile"`
		Grants struct {
			Projects []struct {
				ProjectID string `json:"projectId"`
				Access    string `json:"access"`
			} `json:"projects"`
			Bots []struct {
				BotID  string `json:"botId"`
				Access string `json:"access"`
			} `json:"bots"`
			Sessions []struct {
				SessionID string `json:"sessionId"`
			} `json:"sessions"`
		} `json:"grants"`
		EffectiveAccess string `json:"effectiveAccess"`
	} `json:"sandbox"`
}

type deviceSandboxFixture struct {
	api       *Server
	store     *store.Store
	tenant    uuid.UUID
	accountID uuid.UUID
	ownerBot  string
	viewerBot string
	access    *fakeAccess
}

func newDeviceSandboxReadFixture(t *testing.T) *deviceSandboxFixture {
	t.Helper()
	api, st, tenant, accountID, ownerBotID, fa := newWorkIATestAPIWithAccess(t)
	ctx := context.Background()
	owner, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatalf("get owner bot: %v", err)
	}
	viewer, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "viewer-" + tenant.String()[:8], Name: "Viewer",
		ProfileID: owner.ProfileID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create viewer bot: %v", err)
	}
	for _, device := range []struct{ id, ssh, owner string }{
		{"alpha", "ssh://deploy@10.0.4.21:22", ownerBotID},
		{"beta", "ssh://deploy@10.0.4.22:22", viewer.ID},
	} {
		if _, err := st.CreateDevice(ctx, store.DeviceRecord{
			TenantID: tenant, DeviceID: device.id, Name: "device " + device.id,
			SSHAddress: device.ssh, RootAddress: "device://" + device.id,
			OwnerBotID: device.owner, Probed: true, Status: "online",
		}); err != nil {
			t.Fatalf("create device %s: %v", device.id, err)
		}
	}
	for _, sandbox := range []struct {
		id, device, parent, owner string
	}{
		{"sandbox://alpha/granted", "alpha", "device://alpha", ownerBotID},
		{"sandbox://alpha/foreign", "alpha", "device://alpha", ownerBotID},
		{"sandbox://beta/own", "beta", "device://beta", viewer.ID},
	} {
		if _, err := st.CreateSandbox(ctx, store.SandboxRecord{
			TenantID: tenant, SandboxID: sandbox.id, DeviceID: sandbox.device,
			ParentAddress: sandbox.parent, OwnerBotID: sandbox.owner,
			AllowPaths: []string{"/srv/support"}, AllowCommands: []string{"ls"},
		}); err != nil {
			t.Fatalf("create sandbox %s: %v", sandbox.id, err)
		}
	}
	// All three grant kinds on one address, so show exercises the full
	// projection.
	if _, err := st.AddBotSandbox(ctx, tenant, viewer.ID, "sandbox://alpha/granted", "read"); err != nil {
		t.Fatalf("add bot grant: %v", err)
	}
	project, err := st.CreateProject(ctx, store.ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "shared"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if _, err := st.AddProjectMember(ctx, tenant, project.ProjectID, viewer.ID); err != nil {
		t.Fatalf("add project member: %v", err)
	}
	if _, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://alpha/granted", "read"); err != nil {
		t.Fatalf("add project sandbox: %v", err)
	}
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: viewer.ID,
		AccountID: accountID, CreatedByAccountID: accountID,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := st.AddSessionSandbox(ctx, tenant, sessionID, "sandbox://alpha/granted"); err != nil {
		t.Fatalf("select session sandbox: %v", err)
	}
	return &deviceSandboxFixture{
		api: api, store: st, tenant: tenant, accountID: accountID,
		ownerBot: ownerBotID, viewerBot: viewer.ID, access: fa,
	}
}

func (f *deviceSandboxFixture) setCaller(t *testing.T, botID string, grants access.Grants) {
	t.Helper()
	f.access.principal = access.Principal{TenantID: f.tenant, AccountID: f.accountID, BotID: botID}
	f.access.grants = grants
	f.access.decisions = nil
}

func (f *deviceSandboxFixture) request(t *testing.T, method, path string, out any) (int, string) {
	t.Helper()
	server := httptest.NewServer(f.api)
	t.Cleanup(server.Close)
	var raw json.RawMessage
	code := doJSON(t, server.Client(), method, server.URL+path, f.tenant, nil, &raw)
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("decode %s: %v body=%s", path, err, raw)
		}
	}
	return code, string(raw)
}

func sandboxIDsOf(answer deviceSandboxListAnswer) map[string]bool {
	ids := make(map[string]bool, len(answer.Sandboxes))
	for _, sandbox := range answer.Sandboxes {
		ids[sandbox.SandboxID] = true
	}
	return ids
}

func requireSandboxIDs(t *testing.T, label string, answer deviceSandboxListAnswer, want ...string) {
	t.Helper()
	got := sandboxIDsOf(answer)
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", label, got, want)
	}
	for _, id := range want {
		if !got[id] {
			t.Fatalf("%s missing %s (got %v)", label, id, got)
		}
	}
}

func TestDeviceSandboxListIsRowVisibleAndServerFiltered(t *testing.T) {
	f := newDeviceSandboxReadFixture(t)
	readOnly := access.Grants{access.KeySandboxRead: access.ScopeTenant}
	f.setCaller(t, f.viewerBot, readOnly)

	var list deviceSandboxListAnswer
	code, _ := f.request(t, http.MethodGet, "/v1/device-sandboxes", &list)
	if code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	requireSandboxIDs(t, "viewer list", list,
		"device://beta", "sandbox://beta/own", "sandbox://alpha/granted")

	// The parent filter runs in the store query: no root, no foreign sibling.
	code, _ = f.request(t, http.MethodGet, "/v1/device-sandboxes?parent="+url.QueryEscape("device://alpha"), &list)
	if code != http.StatusOK {
		t.Fatalf("parent list = %d", code)
	}
	requireSandboxIDs(t, "viewer parent list", list, "sandbox://alpha/granted")

	code, _ = f.request(t, http.MethodGet, "/v1/device-sandboxes?device=beta", &list)
	if code != http.StatusOK {
		t.Fatalf("device list = %d", code)
	}
	requireSandboxIDs(t, "viewer beta list", list, "device://beta", "sandbox://beta/own")

	// The owning Bot sees its rows without a grant.
	f.setCaller(t, f.ownerBot, readOnly)
	code, _ = f.request(t, http.MethodGet, "/v1/device-sandboxes", &list)
	if code != http.StatusOK {
		t.Fatalf("owner list = %d", code)
	}
	requireSandboxIDs(t, "owner list", list,
		"device://alpha", "sandbox://alpha/granted", "sandbox://alpha/foreign")

	// A human account with sandbox.read alone fails closed.
	f.setCaller(t, "", readOnly)
	code, _ = f.request(t, http.MethodGet, "/v1/device-sandboxes", &list)
	if code != http.StatusOK || len(list.Sandboxes) != 0 {
		t.Fatalf("account read-only list = %d %+v, want 200 empty", code, list.Sandboxes)
	}

	// sandbox.manage (with sandbox.read) administers the whole tree.
	f.setCaller(t, "", access.Grants{
		access.KeySandboxRead:   access.ScopeTenant,
		access.KeySandboxManage: access.ScopeTenant,
	})
	code, _ = f.request(t, http.MethodGet, "/v1/device-sandboxes", &list)
	if code != http.StatusOK {
		t.Fatalf("manage list = %d", code)
	}
	requireSandboxIDs(t, "manage list", list,
		"device://alpha", "sandbox://alpha/granted", "sandbox://alpha/foreign",
		"device://beta", "sandbox://beta/own")
}

func TestDeviceSandboxShowEscapedAddressAndInvisible404(t *testing.T) {
	f := newDeviceSandboxReadFixture(t)
	readOnly := access.Grants{access.KeySandboxRead: access.ScopeTenant}
	f.setCaller(t, f.viewerBot, readOnly)

	// The address contains "://" and "/" but travels as one escaped segment.
	escaped := url.PathEscape("sandbox://alpha/granted")
	var shown deviceSandboxShowAnswer
	code, body := f.request(t, http.MethodGet, "/v1/device-sandboxes/"+escaped, &shown)
	if code != http.StatusOK {
		t.Fatalf("show escaped = %d body=%s", code, body)
	}
	if shown.Sandbox.SandboxID != "sandbox://alpha/granted" ||
		shown.Sandbox.DeviceID != "alpha" || shown.Sandbox.ParentAddress != "device://alpha" {
		t.Fatalf("show projection = %+v", shown.Sandbox)
	}
	// No profile binding exists yet: null, not a derived policy document.
	if shown.Sandbox.Profile != nil {
		t.Fatalf("profile = %+v, want null (no binding in slice 1a)", shown.Sandbox.Profile)
	}
	if len(shown.Sandbox.Grants.Projects) != 1 || len(shown.Sandbox.Grants.Bots) != 1 ||
		len(shown.Sandbox.Grants.Sessions) != 1 {
		t.Fatalf("grants = %+v", shown.Sandbox.Grants)
	}
	if shown.Sandbox.Grants.Bots[0].BotID != f.viewerBot || shown.Sandbox.Grants.Bots[0].Access != "read" {
		t.Fatalf("bot grant = %+v", shown.Sandbox.Grants.Bots[0])
	}
	if shown.Sandbox.EffectiveAccess != "read" {
		t.Fatalf("effectiveAccess = %q, want the bot grant's read", shown.Sandbox.EffectiveAccess)
	}

	// An invisible row answers exactly like a missing one: 404 sandbox_not_found.
	var refusal struct {
		Code string `json:"code"`
	}
	code, body = f.request(t, http.MethodGet, "/v1/device-sandboxes/"+url.PathEscape("sandbox://alpha/foreign"), &refusal)
	if code != http.StatusNotFound || refusal.Code != "sandbox_not_found" {
		t.Fatalf("invisible show = %d %s, want 404 sandbox_not_found", code, body)
	}
	code, body = f.request(t, http.MethodGet, "/v1/device-sandboxes/"+url.PathEscape("sandbox://alpha/missing"), &refusal)
	if code != http.StatusNotFound || refusal.Code != "sandbox_not_found" {
		t.Fatalf("missing show = %d %s, want 404 sandbox_not_found", code, body)
	}

	// A read-only human account sees nothing, including the existing address.
	f.setCaller(t, "", readOnly)
	code, body = f.request(t, http.MethodGet, "/v1/device-sandboxes/"+escaped, &refusal)
	if code != http.StatusNotFound || refusal.Code != "sandbox_not_found" {
		t.Fatalf("account show = %d %s, want 404 sandbox_not_found", code, body)
	}

	// A sandbox.manage holder reads the otherwise invisible row; the caller has
	// no Bot principal, so effectiveAccess stays empty instead of inventing it.
	f.setCaller(t, "", access.Grants{
		access.KeySandboxRead:   access.ScopeTenant,
		access.KeySandboxManage: access.ScopeTenant,
	})
	code, _ = f.request(t, http.MethodGet, "/v1/device-sandboxes/"+url.PathEscape("sandbox://alpha/foreign"), &shown)
	if code != http.StatusOK || shown.Sandbox.EffectiveAccess != "" {
		t.Fatalf("manage show = %d effective=%q", code, shown.Sandbox.EffectiveAccess)
	}
}

func TestDeviceSandboxReadsRequireSandboxRead(t *testing.T) {
	f := newDeviceSandboxReadFixture(t)
	f.setCaller(t, f.viewerBot, access.Grants{access.KeySandboxRead: access.ScopeTenant})
	f.access.decisions = map[string]access.Decision{
		access.KeySandboxRead: {
			Allow: false, Key: access.KeySandboxRead,
			Reason: access.ReasonMissingKey, Detail: "no sandbox.read grant",
		},
	}
	var refusal struct {
		Error       string `json:"error"`
		Code        string `json:"code"`
		RequiredKey string `json:"requiredKey"`
	}
	code, body := f.request(t, http.MethodGet, "/v1/device-sandboxes", &refusal)
	if code != http.StatusForbidden || refusal.Code != "forbidden" || refusal.RequiredKey != access.KeySandboxRead {
		t.Fatalf("keyless list = %d %s", code, body)
	}
	code, body = f.request(t, http.MethodGet, "/v1/device-sandboxes/"+url.PathEscape("sandbox://alpha/granted"), &refusal)
	if code != http.StatusForbidden || refusal.Code != "forbidden" || refusal.RequiredKey != access.KeySandboxRead {
		t.Fatalf("keyless show = %d %s", code, body)
	}
}

// TestDeviceSandboxShowPublishesNoHostSecrets pins the show projection: the
// row's allow/deny arrays are policy input to the profile and are not
// republished, the profile is absent, and no absolute host path or ENV value
// can appear. The list response is the positive control: it does carry
// `allowPaths`, so the show grep is not vacuous.
func TestDeviceSandboxShowPublishesNoHostSecrets(t *testing.T) {
	f := newDeviceSandboxReadFixture(t)
	f.setCaller(t, f.viewerBot, access.Grants{access.KeySandboxRead: access.ScopeTenant})

	code, listBody := f.request(t, http.MethodGet, "/v1/device-sandboxes", nil)
	if code != http.StatusOK || !strings.Contains(listBody, `"allowPaths":[`) {
		t.Fatalf("list positive control = %d body=%s", code, listBody)
	}

	code, body := f.request(t, http.MethodGet, "/v1/device-sandboxes/"+url.PathEscape("sandbox://alpha/granted"), nil)
	if code != http.StatusOK {
		t.Fatalf("show = %d", code)
	}
	for _, forbidden := range []string{
		`"allowPaths"`, `"denyPaths"`, `"allowCommands"`, `"denyCommands"`,
		`"profile":{`, `"hostPath"`, `"envKeys"`, `"envValue"`,
	} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("show leaked %q:\n%s", forbidden, body)
		}
	}
	for _, want := range []string{
		`"sandboxId":"sandbox://alpha/granted"`, `"profile":null`,
		`"grants":{`, `"effectiveAccess":"read"`, `"createdAt":`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("show missing %q:\n%s", want, body)
		}
	}
}
