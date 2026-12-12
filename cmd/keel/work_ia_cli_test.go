package main

// CLI end-to-end for the Work IA surface (change keel-work-ia, T0 S.2): a real
// temp SQLite tenant, the production harnessapi handler, and the actual
// `keel project ...` / `keel session ...` commands. Only the auth edge and the
// access decision are test doubles; every project/pin write goes through the
// same store and HTTP routes production uses.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/store"
)

type workIACLIAccess struct {
	tenant    uuid.UUID
	accountID uuid.UUID
}

func (a workIACLIAccess) Principal(context.Context, uuid.UUID) (access.Principal, error) {
	return access.Principal{TenantID: a.tenant, AccountID: a.accountID}, nil
}
func (a workIACLIAccess) Authorize(_ context.Context, _ access.Principal, key string, _ access.Resource) (access.Decision, error) {
	return access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeTenant}, nil
}
func (a workIACLIAccess) Visible(_ context.Context, _ access.Principal, key, _ string, ids []string) (access.VisibleResult, error) {
	return access.VisibleResult{IDs: ids, Scope: access.ScopeTenant,
		Decision: access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeTenant}}, nil
}
func (a workIACLIAccess) Effective(context.Context, access.Principal) (access.Grants, error) {
	return access.Grants{
		access.KeySessionPin:    access.ScopeAll,
		access.KeySessionRead:   access.ScopeAll,
		access.KeySessionWrite:  access.ScopeAll,
		access.KeyProjectRead:   access.ScopeTenant,
		access.KeyProjectManage: access.ScopeTenant,
	}, nil
}
func (a workIACLIAccess) CanGrant(context.Context, access.Principal, []access.Grant) error {
	return nil
}
func (a workIACLIAccess) BotOwnerAccount(context.Context, uuid.UUID, string) (uuid.UUID, bool, error) {
	return a.accountID, false, nil
}
func (a workIACLIAccess) AuditGrant(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string, string, string, string, map[string]any) error {
	return nil
}
func (a workIACLIAccess) AuditRelation(context.Context, uuid.UUID, uuid.UUID, string, string, string, string, string, string) error {
	return nil
}
func (a workIACLIAccess) AuditSuperAdmin(context.Context, access.Principal, string, map[string]any) error {
	return nil
}
func (a workIACLIAccess) AuditInvoke(context.Context, uuid.UUID, access.Principal, string, uuid.UUID, string) error {
	return nil
}
func (a workIACLIAccess) AuditBotKey(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string, string, string, string) error {
	return nil
}
func (a workIACLIAccess) Denied(context.Context, access.Principal, access.Decision, access.Resource) {
}

func TestWorkIACLIEndToEndOnTempSQLite(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "cli-work-ia.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "cli-work-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "客服专员"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "bot-" + tenant.String()[:8], Name: "客服一号",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`), Harness: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, tenant, sessionID, "user.message", map[string]any{"text": "退款流程"}); err != nil {
		t.Fatal(err)
	}

	api := harnessapi.New(harnessapi.Config{
		Identity: st,
		Access:   workIACLIAccess{tenant: tenant, accountID: account.ID},
		Sessions: harnessapi.NewPGSessionLister(st),
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/auth/session", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"authenticated":false,"bootstrapRequired":false}`))
	})
	mux.HandleFunc("POST /v1/auth/login", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":"keel_sess_cli_work_ia"}`))
	})
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Tenant-ID", tenant.String())
		api.ServeHTTP(w, r)
	}))
	server := httptest.NewServer(mux)
	defer server.Close()
	setAccountEnv(t, "owner", "correct horse")

	// create project
	code, stdout, stderr := runCLI(t, "project", "create", "--server", server.URL,
		"--name", "售后支持", "--description", "退款与换货", "--member", bot.ID, "--json")
	if code != 0 {
		t.Fatalf("project create exit=%d stderr=%s", code, stderr)
	}
	var created struct {
		Project struct {
			ProjectID string `json:"projectId"`
			Name      string `json:"name"`
		} `json:"project"`
	}
	if err := json.Unmarshal([]byte(stdout), &created); err != nil {
		t.Fatalf("create json: %v\n%s", err, stdout)
	}
	if created.Project.ProjectID == "" || created.Project.Name != "售后支持" {
		t.Fatalf("created = %+v", created)
	}
	projectID := created.Project.ProjectID

	// link the session to the project (member already exists)
	code, _, stderr = runCLI(t, "project", "session", "add", "--server", server.URL, projectID, sessionID.String(), "--json")
	if code != 0 {
		t.Fatalf("session add exit=%d stderr=%s", code, stderr)
	}

	// pin it, then read the pin list back.
	code, stdout, stderr = runCLI(t, "session", "pin", "--server", server.URL, sessionID.String(), "--json")
	if code != 0 {
		t.Fatalf("pin exit=%d stderr=%s", code, stderr)
	}
	var pinAnswer struct {
		Pin struct {
			SessionID string `json:"sessionId"`
		} `json:"pin"`
		SortVersion int64 `json:"sortVersion"`
	}
	if err := json.Unmarshal([]byte(stdout), &pinAnswer); err != nil {
		t.Fatalf("pin json: %v\n%s", err, stdout)
	}
	if pinAnswer.Pin.SessionID != sessionID.String() || pinAnswer.SortVersion != 1 {
		t.Fatalf("pin = %+v", pinAnswer)
	}
	code, stdout, stderr = runCLI(t, "session", "pins", "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("pins exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, sessionID.String()) || !strings.Contains(stdout, `"sortVersion": 1`) {
		t.Fatalf("pins output:\n%s", stdout)
	}

	// Reorder with the explicit version, then read the project list back.
	code, stdout, stderr = runCLI(t, "session", "reorder", "--server", server.URL,
		sessionID.String(), "--sort-version", "1", "--json")
	if code != 0 {
		t.Fatalf("reorder exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, `"sortVersion": 2`) {
		t.Fatalf("reorder output:\n%s", stdout)
	}
	code, stdout, stderr = runCLI(t, "project", "list", "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("project list exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, projectID) || !strings.Contains(stdout, "售后支持") {
		t.Fatalf("project list output:\n%s", stdout)
	}
}
