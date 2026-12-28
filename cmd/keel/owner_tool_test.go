package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/demo"
	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/hostcmd"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/policyconsent"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/toolsurface"
)

// ownerToolTestBackend seeds the Owner Bot and returns a backend plus a context
// whose run scope resolves to a live session owned by it. The bridge is the
// production authorizer/audit path, not a fake.
func ownerToolTestBackend(t *testing.T) (*ownerToolBackend, context.Context, uuid.UUID, string) {
	t.Helper()
	return ownerToolTestBackendFromStore(t, testStore(t))
}

// ownerToolTestBackendSQLite is the same fixture on a tenant-file store, so the
// update_bot media-preservation assertion also covers the SQLite write path.
func ownerToolTestBackendSQLite(t *testing.T) (*ownerToolBackend, context.Context, uuid.UUID, string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "owner-tool.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	return ownerToolTestBackendFromStore(t, st)
}

func ownerToolTestBackendFromStore(t *testing.T, st *store.Store) (*ownerToolBackend, context.Context, uuid.UUID, string) {
	t.Helper()
	// No owner-tool test may discover a real Desk endpoint or token. configure_cu
	// tests inject deskFactory; the explicit empty environment pins the
	// fail-closed mapping when they do not.
	t.Setenv(deskcu.EnvEndpoint, "")
	t.Setenv(deskcu.EnvToken, "")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	tenant := uuid.New()
	if st.Backend() == store.BackendSQLite {
		if created, err := st.CreateTenantReport(ctx, tenant, "owner-tool-"+tenant.String()[:8]); err != nil || !created {
			t.Fatalf("create tenant: created=%v err=%v", created, err)
		}
	} else {
		if err := st.CreateTenant(ctx, tenant, "owner-tool-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
		cleanupAuthTenant(t, st, tenant)
	}
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	model := botteam.ModelRef{ProviderID: "fixture", ModelID: "fixture-model"}
	// Seed the Owner Bot with the real tenant-admin narrowing so its session
	// principal holds the keys create_bot derives for defaulted tools. The seed
	// path itself uses nil and relies on reconcile; a test store has no runtime
	// to reconcile from, so pass the production set directly.
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, model,
		[]string{"bash", "read", "write", "edit", "owner"}, nil, nil); err != nil {
		t.Fatalf("seed owner bot: %v", err)
	}
	if err := grantOwnerHarnessPermissions(ctx, st, tenant); err != nil {
		t.Fatalf("grant owner harness permissions: %v", err)
	}
	owner, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.GetProfile(ctx, tenant, owner.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: ownerBotID,
		AccountID: profile.AccountID, CreatedByAccountID: profile.AccountID,
	}); err != nil {
		t.Fatal(err)
	}
	bridge, err := accesswire.NewBridge(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	backend := newOwnerToolBackend(st, bridge, slog.New(slog.NewTextHandler(io.Discard, nil)))
	backend.setServedTools([]string{"bash", "read", "write", "edit", "owner"})
	runCtx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID: tenant.String(), SessionID: sessionID.String(),
	})
	return backend, runCtx, tenant, ownerBotID
}

// grantOwnerHarnessPermissions widens the seeded Owner Bot's Harness narrowing
// to every tenant-scope key the production seed applies, so its session
// principal holds the keys create_bot derives for defaulted tools. The account
// authority comes from the tenant-admin group membership ensureOwnerBot writes;
// the Harness narrowing (Account ∩ Harness) is what this fills in.
func grantOwnerHarnessPermissions(ctx context.Context, st *store.Store, tenant uuid.UUID) error {
	owner, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		return err
	}
	var harness botteam.Harness
	if len(owner.Harness) > 0 {
		if err := json.Unmarshal(owner.Harness, &harness); err != nil {
			return err
		}
	}
	harness.Context.Permissions = ownerTenantPermissions()
	encoded, err := json.Marshal(harness)
	if err != nil {
		return err
	}
	_, err = st.UpdateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: owner.ID, Name: owner.Name, ProfileID: owner.ProfileID,
		ModelKind: owner.ModelKind, DefaultModel: owner.DefaultModel, Harness: encoded,
		DefaultReasoning: owner.DefaultReasoning, Avatar: owner.Avatar,
		MediaModels: owner.MediaModels,
	}, owner.Archived)
	return err
}

func TestOwnerToolCreatesBotAndTeam(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	st := backend.store

	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Research Bot","instruction":"Research carefully.","permissions":["file.read","file.write"],"tools":["read","write"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("create_bot refused: %+v", result.StructuredContent)
	}
	document, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content = %T", result.StructuredContent)
	}
	botView, _ := document["bot"].(map[string]any)
	botID, _ := botView["botId"].(string)
	if botID == "" {
		t.Fatalf("create_bot returned no bot id: %+v", document)
	}

	created, err := st.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "Research Bot" {
		t.Fatalf("name = %q", created.Name)
	}
	profile, err := st.GetProfile(ctx, tenant, created.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	account, err := st.GetAccount(ctx, tenant, profile.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	if account.Kind != "bot" || account.IsSuperAdmin {
		t.Fatalf("new account kind=%q super=%v, want independent bot", account.Kind, account.IsSuperAdmin)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(created.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	wantPermissions := []string{"file.read", "file.write"}
	if len(harness.Context.Permissions) != 2 ||
		harness.Context.Permissions[0] != wantPermissions[0] ||
		harness.Context.Permissions[1] != wantPermissions[1] {
		t.Fatalf("permissions = %v, want %v", harness.Context.Permissions, wantPermissions)
	}
	if len(harness.Tools) != 2 || harness.Tools[0] != "read" || harness.Tools[1] != "write" {
		t.Fatalf("tools = %v", harness.Tools)
	}
	grants, err := st.ListPermissionGrants(ctx, tenant, "account", account.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(grants) != 2 {
		t.Fatalf("grant count = %d, want 2: %+v", len(grants), grants)
	}
	for _, grant := range grants {
		if grant.Scope != "tenant" {
			t.Fatalf("grant %s scope = %q, want the caller's tenant scope", grant.PermissionKey, grant.Scope)
		}
	}

	teamResult, err := backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(
		`{"name":"Research Team","mission":"Answer research questions.","roster":[{"botId":"`+botID+`","role":"captain"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if teamResult.IsError != nil && *teamResult.IsError {
		t.Fatalf("create_team refused: %+v", teamResult.StructuredContent)
	}
	teamDocument, _ := teamResult.StructuredContent.(map[string]any)
	teamView, _ := teamDocument["teamBot"].(map[string]any)
	teamID, _ := teamView["teamBotId"].(string)
	if teamID == "" {
		t.Fatalf("create_team returned no team id: %+v", teamDocument)
	}
	team, err := st.GetTeamBot(ctx, tenant, teamID)
	if err != nil {
		t.Fatal(err)
	}
	var roster []botteam.RosterEntry
	if err := json.Unmarshal(team.Roster, &roster); err != nil {
		t.Fatal(err)
	}
	if len(roster) != 1 || roster[0].BotID != botID || roster[0].Role != botteam.RosterRoleCaptain {
		t.Fatalf("roster = %+v", roster)
	}
	if team.Revision != 1 || team.ContentHash == "" {
		t.Fatalf("team seal = revision %d hash %q", team.Revision, team.ContentHash)
	}
}

func TestOwnerToolRefusesUnknownPermission(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Escalation Bot","permissions":["not.a.real.key"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("unknown permission was accepted")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want %s", inner["code"], toolsurface.CodeInvalidArguments)
	}
}

func TestOwnerToolRefusesPermissionTheCallerDoesNotHold(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	owner, err := backend.store.GetBot(context.Background(), tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(owner.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	// Keep only the keys create_bot itself needs. The account still has
	// tenant-admin grants, but the Harness narrowing is the authority.
	harness.Context.Permissions = []string{
		"account.manage", "account.permission.grant", "bot.create",
		"role.manage", "profile.manage",
	}
	rawHarness, _ := json.Marshal(harness)
	if _, err := backend.store.UpdateBot(context.Background(), store.BotRecord{
		TenantID: tenant, ID: owner.ID, Name: owner.Name, ProfileID: owner.ProfileID,
		ModelKind: owner.ModelKind, DefaultModel: owner.DefaultModel, Harness: rawHarness,
	}, false); err != nil {
		t.Fatal(err)
	}
	before, err := backend.store.ListBots(context.Background(), tenant, true, 100)
	if err != nil {
		t.Fatal(err)
	}
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Escalation Bot","permissions":["secret.read.value"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("a permission the caller does not hold was accepted")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want %s", inner["code"], toolsurface.CodePermissionDenied)
	}
	after, err := backend.store.ListBots(context.Background(), tenant, true, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("refused create wrote %d bot(s)", len(after)-len(before))
	}
}

func TestOwnerToolNormalizesModelKindAndDefaultsToolsToServedBuiltins(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Uppercase Kind","modelKind":"TEXT"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("create_bot refused: %+v", result.StructuredContent)
	}
	document, _ := result.StructuredContent.(map[string]any)
	botView, _ := document["bot"].(map[string]any)
	botID, _ := botView["botId"].(string)
	bot, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	if bot.ModelKind != "text" {
		t.Fatalf("stored model kind = %q, want normalized text", bot.ModelKind)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(bot.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	// The test deployment serves only bash/read/write/edit/owner. The default
	// must be the served subset of the builtins, not a failure on "mcp".
	want := []string{"bash", "edit", "read", "write"}
	if len(harness.Tools) != len(want) {
		t.Fatalf("tools = %v, want %v", harness.Tools, want)
	}
	for index := range want {
		if harness.Tools[index] != want[index] {
			t.Fatalf("tools = %v, want %v", harness.Tools, want)
		}
	}
}

func TestOwnerToolRejectsMalformedTeamBeforeAuthorizing(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)
	for _, body := range []string{
		`{"name":"Bad Team","mission":"m","roster":[{"botId":"","role":"captain"}]}`,
		`{"name":"Bad Team","mission":"m","roster":[{"botId":"x","role":"emperor"}]}`,
	} {
		result, err := backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(body))
		if err != nil {
			t.Fatal(err)
		}
		if result.IsError == nil || !*result.IsError {
			t.Fatalf("malformed team accepted: %s", body)
		}
		document, _ := result.StructuredContent.(map[string]any)
		inner, _ := document["error"].(map[string]any)
		if inner["code"] != toolsurface.CodeInvalidArguments {
			t.Fatalf("%s code = %v, want invalid_arguments", body, inner["code"])
		}
	}
}

func TestOwnerToolCapsSuperAdminGrantsAtTenant(t *testing.T) {
	backend, _, tenant, _ := ownerToolTestBackend(t)
	principal := access.Principal{TenantID: tenant, AccountID: uuid.New(), IsSuperAdmin: true}
	requested := []string{"secret.read.value", "bot.read"}
	grants, refusal := backend.resolveBotGrants(context.Background(), principal, &requested)
	if refusal != nil {
		t.Fatalf("resolve grants: %+v", refusal.StructuredContent)
	}
	for _, grant := range grants {
		if grant.Scope != access.ScopeTenant {
			t.Fatalf("super-admin delegation for %s used scope %q, want tenant", grant.Key, grant.Scope)
		}
	}
}

func TestOwnerToolFailsClosedWhenTheAssemblyIsUnavailable(t *testing.T) {
	backend, _, _, _ := ownerToolTestBackend(t)
	backend.setServedSource(func() []string { return nil })
	if _, refusal := backend.resolveBotTools(nil); refusal == nil {
		t.Fatal("unavailable assembly was treated as an unfiltered tool surface")
	} else if document, _ := refusal.StructuredContent.(map[string]any); document["error"].(map[string]any)["code"] != toolsurface.CodeBackendFailed {
		t.Fatalf("refusal = %+v, want backend_error", document)
	}
	backend.setServedSource(func() []string { return []string{"read"} })
	tools, refusal := backend.resolveBotTools(nil)
	if refusal != nil {
		t.Fatalf("served source refusal: %+v", refusal.StructuredContent)
	}
	if len(tools) != 1 || tools[0] != "read" {
		t.Fatalf("tools = %v, want [read]", tools)
	}
}

func TestOwnerToolListsVisibleRoster(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)
	if _, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Listed Bot","permissions":["file.read"],"tools":["read"]}`)); err != nil {
		t.Fatal(err)
	}
	result, err := backend.Invoke(ctx, toolsurface.ActionListBots, json.RawMessage(`{"limit":10}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("list_bots refused: %+v", result.StructuredContent)
	}
	document, _ := result.StructuredContent.(map[string]any)
	encoded, _ := json.Marshal(document)
	var payload struct {
		Bots []map[string]any `json:"bots"`
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Bots) < 2 {
		t.Fatalf("bots = %+v, want Owner Bot + Listed Bot", payload.Bots)
	}
}

// narrowOwnerHarness restricts the Owner Bot's Harness narrowing to keys so a
// test can prove the caller-lacks-key branch. The account still holds the
// tenant-admin grants; the Harness (Account ∩ Harness) is the authority that
// narrows them away.
func narrowOwnerHarness(t *testing.T, backend *ownerToolBackend, tenant uuid.UUID, keys []string) {
	t.Helper()
	ctx := context.Background()
	owner, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(owner.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	harness.Context.Permissions = keys
	encoded, _ := json.Marshal(harness)
	if _, err := backend.store.UpdateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: owner.ID, Name: owner.Name, ProfileID: owner.ProfileID,
		ModelKind: owner.ModelKind, DefaultModel: owner.DefaultModel, Harness: encoded,
	}, owner.Archived); err != nil {
		t.Fatal(err)
	}
}

// createBotForTest creates a Bot through the owner tool and returns its id.
func createBotForTest(t *testing.T, backend *ownerToolBackend, ctx context.Context, body string) string {
	t.Helper()
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(body))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("create_bot refused: %+v", result.StructuredContent)
	}
	document, _ := result.StructuredContent.(map[string]any)
	view, _ := document["bot"].(map[string]any)
	botID, _ := view["botId"].(string)
	if botID == "" {
		t.Fatalf("create_bot returned no id: %+v", document)
	}
	return botID
}

// T3: create_bot with tools and omitted permissions derives the required keys
// and grants them from the caller's own set.
func TestOwnerToolDerivesPermissionsFromTools(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Derived","tools":["read","write","bash"]}`)
	bot, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(bot.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"file.read": true, "file.write": true, "shell.exec": true}
	got := map[string]bool{}
	for _, key := range harness.Context.Permissions {
		got[key] = true
	}
	if len(got) != len(want) {
		t.Fatalf("derived permissions = %v, want %v", harness.Context.Permissions, want)
	}
	for key := range want {
		if !got[key] {
			t.Fatalf("derived permissions = %v, missing %s", harness.Context.Permissions, key)
		}
	}
}

// T3: a derived key the caller does not hold is a permission_denied naming it.
func TestOwnerToolRefusesDerivedKeyTheCallerDoesNotHold(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	// Keep only the document keys create_bot itself needs, so the derived
	// shell.exec (or file.write) is not held.
	narrowOwnerHarness(t, backend, tenant, []string{
		"account.manage", "account.permission.grant", "bot.create", "role.manage", "profile.manage",
	})
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"No Shell","tools":["bash"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("a derived key the caller does not hold was accepted")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", inner["code"])
	}
	message, _ := inner["message"].(string)
	// bash needs both shell.exec and file.write; the first missing derived key
	// is named, so accept either.
	if !strings.Contains(message, "shell.exec") && !strings.Contains(message, "file.write") {
		t.Fatalf("message %q does not name a key bash needs", message)
	}
}

// T3 negative control: explicit empty permissions with tools is refused,
// naming the keys, instead of producing an unusable Bot.
func TestOwnerToolRefusesExplicitEmptyPermissionsWithTools(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Deny All","tools":["write"],"permissions":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("empty permissions with tools was accepted")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", inner["code"])
	}
	message, _ := inner["message"].(string)
	if !strings.Contains(message, "unable") || !strings.Contains(message, "file.write") {
		t.Fatalf("message %q must explain the Bot is unusable and name file.write", message)
	}
}

// T1: list_permissions returns the catalog joined with the caller's held set.
func TestOwnerToolListsPermissionsCatalogAndHeld(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	result, err := backend.Invoke(ctx, toolsurface.ActionListPermissions, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("list_permissions refused: %+v", result.StructuredContent)
	}
	document, _ := result.StructuredContent.(map[string]any)
	encoded, _ := json.Marshal(document)
	var payload struct {
		Permissions []struct {
			Key       string `json:"key"`
			Held      bool   `json:"held"`
			HeldScope string `json:"heldScope"`
		} `json:"permissions"`
		Held []string `json:"held"`
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Permissions) < 20 {
		t.Fatalf("catalog = %d rows, want the full access.All()", len(payload.Permissions))
	}
	found := false
	for _, row := range payload.Permissions {
		if row.Key == "file.read" {
			found = true
			if !row.Held {
				t.Fatal("file.read not reported held by the tenant admin")
			}
		}
	}
	if !found {
		t.Fatal("file.read missing from the catalog")
	}
	// The held subset equals bridge.Effective for the caller.
	scope, ok := mustEffectivePrincipal(t, backend, ctx, tenant)
	if !ok {
		t.Fatal("no principal")
	}
	if len(payload.Held) == 0 || len(payload.Held) != len(scope) {
		t.Fatalf("held = %d keys, effective = %d", len(payload.Held), len(scope))
	}
}

// T2: update_bot granting file.write turns a previously-unusable write into an
// allowed call, and the grant is audited like create.
func TestOwnerToolUpdateBotRepairsPermissions(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Needs Write","tools":["read"],"permissions":["file.read"]}`)
	// The operator's media document is not update_bot's business; seed one so
	// the repair write can prove it travels through.
	seeded, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	seeded.MediaModels = json.RawMessage(`{"image":{"providerId":"imgprov","modelId":"img-1"}}`)
	if _, err := backend.store.UpdateBot(ctx, seeded, false); err != nil {
		t.Fatalf("seed media reference: %v", err)
	}

	// First, a write declared without file.write is refused by coherence.
	result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","tools":["read","write"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("update_bot accepted tools write without file.write")
	}

	// Grant file.write; the write tool becomes usable.
	result, err = backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","tools":["read","write"],"permissions":["file.read","file.write"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("update_bot refused: %+v", result.StructuredContent)
	}
	bot, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(bot.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	held := map[string]bool{}
	for _, key := range harness.Context.Permissions {
		held[key] = true
	}
	if !held["file.write"] {
		t.Fatalf("permissions = %v, want file.write granted", harness.Context.Permissions)
	}
	var media botteam.MediaModels
	if err := json.Unmarshal(bot.MediaModels, &media); err != nil {
		t.Fatalf("media after update_bot: %v", err)
	}
	if media.Image.ProviderID != "imgprov" || media.Image.ModelID != "img-1" {
		t.Fatalf("update_bot cleared the media reference: %s", bot.MediaModels)
	}
}

// TestOwnerToolUpdateBotPreservesMediaSQLite is the SQLite twin of the media
// assertion above: update_bot rewrites every content column through
// UpdateBot, so the tenant-file backend must also carry the operator's media
// document through a repair write.
func TestOwnerToolUpdateBotPreservesMediaSQLite(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Needs Repair","tools":["read"],"permissions":["file.read"]}`)
	seeded, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	seeded.MediaModels = json.RawMessage(`{"video":{"providerId":"vidprov","modelId":"vid-1"}}`)
	if _, err := backend.store.UpdateBot(ctx, seeded, false); err != nil {
		t.Fatalf("seed media reference: %v", err)
	}
	result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","name":"Repaired","tools":["read"],"permissions":["file.read"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("update_bot refused: %+v", result.StructuredContent)
	}
	bot, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	var media botteam.MediaModels
	if err := json.Unmarshal(bot.MediaModels, &media); err != nil {
		t.Fatalf("media after update_bot: %v", err)
	}
	if media.Video.ProviderID != "vidprov" || media.Video.ModelID != "vid-1" {
		t.Fatalf("update_bot cleared the media reference: %s", bot.MediaModels)
	}
}

// T2: grant ⊆ own is still enforced on update_bot.
func TestOwnerToolUpdateBotRefusesGrantBeyondOwn(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Small","tools":["read"],"permissions":["file.read"]}`)
	narrowOwnerHarness(t, backend, tenant, []string{
		"account.manage", "account.permission.grant", "bot.create", "role.manage", "profile.manage", "bot.manage",
	})
	result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","permissions":["secret.read.value"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("update_bot granted a key the caller does not hold")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", inner["code"])
	}
}

// T2: archive_bot retires an identity and refuses a second mutation.
func TestOwnerToolArchiveBotRetiresIdentity(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Retire Me","tools":["read"],"permissions":["file.read"]}`)
	result, err := backend.Invoke(ctx, toolsurface.ActionArchiveBot, json.RawMessage(
		`{"botId":"`+botID+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("archive_bot refused: %+v", result.StructuredContent)
	}
	bot, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	if !bot.Archived {
		t.Fatal("archive_bot did not archive the Bot")
	}
	// An update after archive is refused, not silently resurrected.
	result, err = backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","name":"Back"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("update_bot mutated an archived Bot")
	}
}

// T2: update_team re-seals a team and honours expectedRevision.
func TestOwnerToolUpdateTeamAndRevisionCAS(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Captain","tools":["read"],"permissions":["file.read"]}`)
	team := createTeamForTest(t, backend, ctx, `{"name":"U1","mission":"m","roster":[{"botId":"`+botID+`","role":"captain"}]}`)
	stored, err := backend.store.GetTeamBot(ctx, tenant, team)
	if err != nil {
		t.Fatal(err)
	}
	result, err := backend.Invoke(ctx, toolsurface.ActionUpdateTeam, json.RawMessage(
		`{"teamBotId":"`+team+`","mission":"updated mission","expectedRevision":`+
			itoa(stored.Revision)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("update_team refused: %+v", result.StructuredContent)
	}
	updated, err := backend.store.GetTeamBot(ctx, tenant, team)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Mission != "updated mission" || updated.Revision <= stored.Revision {
		t.Fatalf("team after update = %+v", updated)
	}
	// A stale expectedRevision is a conflict, not a silent overwrite.
	result, err = backend.Invoke(ctx, toolsurface.ActionUpdateTeam, json.RawMessage(
		`{"teamBotId":"`+team+`","mission":"stale","expectedRevision":`+itoa(stored.Revision)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("update_team accepted a stale revision")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodeConflict {
		t.Fatalf("code = %v, want conflict", inner["code"])
	}
}

func createTeamForTest(t *testing.T, backend *ownerToolBackend, ctx context.Context, body string) string {
	t.Helper()
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(body))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("create_team refused: %+v", result.StructuredContent)
	}
	document, _ := result.StructuredContent.(map[string]any)
	view, _ := document["teamBot"].(map[string]any)
	teamID, _ := view["teamBotId"].(string)
	if teamID == "" {
		t.Fatalf("create_team returned no id: %+v", document)
	}
	return teamID
}

func itoa(value int64) string {
	return fmt.Sprintf("%d", value)
}

func mustEffectivePrincipal(t *testing.T, backend *ownerToolBackend, ctx context.Context, tenant uuid.UUID) (access.Grants, bool) {
	t.Helper()
	owner, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := backend.store.GetProfile(ctx, tenant, owner.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	_ = json.Unmarshal(owner.Harness, &harness)
	principal := access.Principal{TenantID: tenant, AccountID: profile.AccountID,
		BotID: owner.ID, HarnessPermissions: harness.Context.Permissions}
	grants, err := backend.bridge.Effective(ctx, principal)
	if err != nil {
		t.Fatal(err)
	}
	return grants, true
}

// T5: a team whose only member cannot use any declared tool is refused; a
// partial roster reports per-member diagnostics.
func TestOwnerToolTeamPreflightDiagnostics(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	// A member with an unusable declared tool (write without file.write).
	weakID := createBotForTest(t, backend, ctx,
		`{"name":"Weak","tools":["read"],"permissions":["file.read"]}`)
	weak, err := backend.store.GetBot(ctx, tenant, weakID)
	if err != nil {
		t.Fatal(err)
	}
	var weakHarness botteam.Harness
	_ = json.Unmarshal(weak.Harness, &weakHarness)
	weakHarness.Tools = []string{"write"} // write now unusable; zero usable tools
	encoded, _ := json.Marshal(weakHarness)
	if _, err := backend.store.UpdateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: weak.ID, Name: weak.Name, ProfileID: weak.ProfileID,
		ModelKind: weak.ModelKind, DefaultModel: weak.DefaultModel, Harness: encoded,
	}, false); err != nil {
		t.Fatal(err)
	}
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(
		`{"name":"Only Weak","mission":"m","roster":[{"botId":"`+weakID+`","role":"captain"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("create_team sealed a team whose only member is unusable")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", inner["code"])
	}

	// A capable member produces diagnostics with effective/unusable tool sets.
	strongID := createBotForTest(t, backend, ctx,
		`{"name":"Strong","tools":["read","write"],"permissions":["file.read","file.write"]}`)
	result, err = backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(
		`{"name":"Mixed","mission":"m","roster":[{"botId":"`+strongID+`","role":"captain"},{"botId":"`+weakID+`","role":"member"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("partial roster refused: %+v", result.StructuredContent)
	}
	document, _ = result.StructuredContent.(map[string]any)
	encodedView, _ := json.Marshal(document)
	var payload struct {
		TeamBot struct {
			Members []struct {
				BotID          string   `json:"botId"`
				EffectiveTools []string `json:"effectiveTools"`
				UnusableTools  []string `json:"unusableTools"`
			} `json:"members"`
		} `json:"teamBot"`
	}
	if err := json.Unmarshal(encodedView, &payload); err != nil {
		t.Fatal(err)
	}
	members := payload.TeamBot.Members
	if len(members) != 2 {
		t.Fatalf("members = %+v, want two diagnostics", members)
	}
	if len(members[0].EffectiveTools) != 2 {
		t.Fatalf("strong member effectiveTools = %+v, want both tools", members[0].EffectiveTools)
	}
	if len(members[1].UnusableTools) != 1 || members[1].UnusableTools[0] != "write" {
		t.Fatalf("weak member unusableTools = %+v, want [write]", members[1].UnusableTools)
	}
}

// T1: list_bots shows tools and effective permissions.
func TestOwnerToolListBotsShowsToolsAndPermissions(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Shown","tools":["read"],"permissions":["file.read"]}`)
	result, err := backend.Invoke(ctx, toolsurface.ActionListBots, json.RawMessage(`{"limit":20}`))
	if err != nil {
		t.Fatal(err)
	}
	document, _ := result.StructuredContent.(map[string]any)
	encoded, _ := json.Marshal(document)
	var payload struct {
		Bots []struct {
			BotID       string   `json:"botId"`
			Tools       []string `json:"tools"`
			Permissions []string `json:"permissions"`
		} `json:"bots"`
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	for _, bot := range payload.Bots {
		if bot.BotID != botID {
			continue
		}
		if len(bot.Tools) != 1 || bot.Tools[0] != "read" {
			t.Fatalf("tools = %v", bot.Tools)
		}
		if len(bot.Permissions) != 1 || bot.Permissions[0] != "file.read" {
			t.Fatalf("permissions = %v", bot.Permissions)
		}
		return
	}
	t.Fatalf("bot %s missing from list_bots", botID)
}

// T3: the simplest call (create_bot {name}, no tools/permissions) stays a
// working create when the caller holds the keys the defaulted tools need. The
// test backend serves a five-tool assembly, so the builtin subset is
// bash/edit/read/write and the derived keys are fixed.
func TestOwnerToolCreateBotWithDefaultsDerivesEveryServedBuiltinKey(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx, `{"name":"Defaults"}`)
	record, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(record.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	wantTools := []string{"bash", "edit", "read", "write"}
	if len(harness.Tools) != len(wantTools) {
		t.Fatalf("default tools = %v, want the served builtin subset %v", harness.Tools, wantTools)
	}
	for index := range wantTools {
		if harness.Tools[index] != wantTools[index] {
			t.Fatalf("default tools = %v, want %v", harness.Tools, wantTools)
		}
	}
	wantKeys := botteam.ToolPermissionKeys(wantTools)
	got := map[string]bool{}
	for _, key := range harness.Context.Permissions {
		got[key] = true
	}
	if len(got) != len(wantKeys) {
		t.Fatalf("derived permissions = %v, want %v", harness.Context.Permissions, wantKeys)
	}
	for _, key := range wantKeys {
		if !got[key] {
			t.Fatalf("derived permissions = %v, missing %s", harness.Context.Permissions, key)
		}
	}
}

// T3: when the caller cannot hold a defaulted tool's key, the simplest call
// refuses with an actionable permission_denied naming the key and the reason.
func TestOwnerToolCreateBotWithDefaultsNamesTheMissingDerivedKey(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	narrowOwnerHarness(t, backend, tenant, []string{
		"account.manage", "account.permission.grant", "bot.create", "role.manage", "profile.manage",
	})
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(`{"name":"Defaults"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("create_bot {name} succeeded although the caller lacks the derived keys")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", inner["code"])
	}
	message, _ := inner["message"].(string)
	if !strings.Contains(message, "file.read") || !strings.Contains(message, "declared tools") {
		t.Fatalf("message %q must name the missing key and explain the derived grant", message)
	}
}

// T2 safety: replacing grants edits the Profile account's direct grants. Two
// Bots can share one Profile/Account (POST /v1/bots with an existing
// profileId), so a blind replacement would revoke the other Bot's grants. The
// repair refuses, names the shared profile, and leaves every grant untouched.
func TestOwnerToolUpdateBotRefusesSharedProfileGrantReplacement(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botA := createBotForTest(t, backend, ctx,
		`{"name":"Grant Owner","tools":["read"],"permissions":["file.read"]}`)
	recordA, err := backend.store.GetBot(ctx, tenant, botA)
	if err != nil {
		t.Fatal(err)
	}
	profileA, err := backend.store.GetProfile(ctx, tenant, recordA.ProfileID)
	if err != nil {
		t.Fatal(err)
	}

	// A second Bot attached to the same Profile/Account. Its Harness needs
	// file.read, which the shared account already holds through botA's create.
	sharedID := "shared-grant-bot"
	sharedHarness, err := json.Marshal(botteam.Harness{
		Tools:   []string{"read"},
		Context: botteam.HarnessContext{Permissions: []string{"file.read"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backend.store.CreateBotWithOwner(ctx, store.BotRecord{
		TenantID: tenant, ID: sharedID, Name: "Shared Grant Bot", ProfileID: profileA.ID,
		ModelKind: recordA.ModelKind, DefaultModel: recordA.DefaultModel, Harness: sharedHarness,
	}, profileA.AccountID, profileA.AccountID); err != nil {
		t.Fatal(err)
	}
	before, err := backend.store.ListPermissionGrants(ctx, tenant,
		store.PermissionSubjectAccount, profileA.AccountID, 500)
	if err != nil {
		t.Fatal(err)
	}
	grantsOf := func(rows []store.PermissionGrantRecord) map[string]string {
		out := map[string]string{}
		for _, row := range rows {
			out[row.PermissionKey] = row.Scope
		}
		return out
	}
	beforeGrants := grantsOf(before)

	result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botA+`","permissions":["file.read","file.write"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("update_bot replaced the grants of a shared profile")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", inner["code"])
	}
	message, _ := inner["message"].(string)
	if !strings.Contains(message, profileA.ID.String()) || !strings.Contains(message, "shares profile") {
		t.Fatalf("message %q must name the shared profile", message)
	}
	if !strings.Contains(message, sharedID) {
		t.Fatalf("message %q must name the Bot that shares it", message)
	}
	after, err := backend.store.ListPermissionGrants(ctx, tenant,
		store.PermissionSubjectAccount, profileA.AccountID, 500)
	if err != nil {
		t.Fatal(err)
	}
	afterGrants := grantsOf(after)
	if len(afterGrants) != len(beforeGrants) {
		t.Fatalf("grants before = %v, after = %v", beforeGrants, afterGrants)
	}
	for key, scope := range beforeGrants {
		if afterGrants[key] != scope {
			t.Fatalf("grant %s changed: before %s after %v", key, scope, afterGrants)
		}
	}
	if _, granted := afterGrants["file.write"]; granted {
		t.Fatal("the refused replacement still granted file.write")
	}
}

// grantKeyMap reads the account's direct grants as key→scope for byte-level
// before/after comparisons.
func grantKeyMap(t *testing.T, backend *ownerToolBackend, ctx context.Context, tenant, accountID uuid.UUID) map[string]string {
	t.Helper()
	rows, err := backend.store.ListPermissionGrants(ctx, tenant, store.PermissionSubjectAccount, accountID, 500)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.PermissionKey] = row.Scope
	}
	return out
}

// P1: the caller's authority is re-read immediately before the atomic write. A
// revocation in the resolution→write window must refuse, not persist.
func TestOwnerToolUpdateBotRechecksAuthorityBeforeGrantWrite(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Revoke Window","tools":["read"],"permissions":["file.read"]}`)
	record, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := backend.store.GetProfile(ctx, tenant, record.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	before := grantKeyMap(t, backend, ctx, tenant, profile.AccountID)

	var hookErr error
	backend.beforeGrantWrite = func() {
		owner, err := backend.store.GetBot(context.Background(), tenant, ownerBotID)
		if err != nil {
			hookErr = err
			return
		}
		ownerProfile, err := backend.store.GetProfile(context.Background(), tenant, owner.ProfileID)
		if err != nil {
			hookErr = err
			return
		}
		// Revoking the caller's tenant-admin membership removes every key the
		// resolution step used one call earlier.
		hookErr = backend.store.RemovePermissionGroupMember(context.Background(), tenant,
			access.BuiltinGroupID(tenant, "tenant-admin"), ownerProfile.AccountID)
	}
	result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","permissions":["file.read","file.write"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if hookErr != nil {
		t.Fatalf("revocation hook: %v", hookErr)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("a caller revoked between resolution and write was allowed to persist")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", inner["code"])
	}
	after := grantKeyMap(t, backend, ctx, tenant, profile.AccountID)
	if len(after) != len(before) {
		t.Fatalf("grants before = %v, after = %v", before, after)
	}
	for key, scope := range before {
		if after[key] != scope {
			t.Fatalf("grant %s changed after the refused write: before %s after %v", key, scope, after)
		}
	}
}

// P1 regression: the live re-check inside the revocation window is a public
// update_bot path, so it MUST return the same typed owner envelope as every
// other refusal (code/message/hint/next_action), not a bare ErrorResult.
//
// Exact sequence: while the caller still holds both keys, an admin-created Bot
// is granted file.read+file.write; then the caller's file.write is revoked in
// the window between resolution and the grant write; then update_bot asks for
// the same file.read+file.write set. Resolution passes, the re-check refuses
// file.write, and nothing is written.
func TestOwnerToolRecheckGrantHoldingsRefusalIsTyped(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Revocation Window","botId":"revocation-window","tools":["read","write"],"permissions":["file.read","file.write"]}`)
	groupID := access.BuiltinGroupID(tenant, "tenant-admin")

	var hookErr error
	backend.beforeGrantWrite = func() {
		// Revoke exactly one key: the caller keeps every other grant, so a
		// denial can only come from the re-check's per-key holding test.
		hookErr = backend.store.RemovePermissionGroupGrant(context.Background(), tenant, groupID,
			access.KeyFileWrite, string(access.ScopeTenant))
	}
	result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","permissions":["file.read","file.write"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if hookErr != nil {
		t.Fatalf("revocation hook: %v", hookErr)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("a caller whose file.write was revoked in the window was allowed to persist")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", problem["code"])
	}
	if problem["permission"] != access.KeyFileWrite {
		t.Fatalf("permission = %v, want %s", problem["permission"], access.KeyFileWrite)
	}
	hint := ownerString(t, problem, "hint")
	if !containsAll(hint, access.KeyFileWrite, "list_permissions", "grant") {
		t.Fatalf("re-check refusal hint does not name the missing key and the repair:\n%s", hint)
	}
	next := ownerMap(t, problem, "next_action")
	if next["tool"] != toolsurface.Owner || next["action"] != toolsurface.ActionListPermissions {
		t.Fatalf("next_action = %+v, want owner.list_permissions", next)
	}
	example := ownerMap(t, next, "example")
	if example["held"] != true {
		t.Fatalf("next_action example = %+v, want held:true", example)
	}
	// The refused write must not have changed the Bot's grants.
	record, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := backend.store.GetProfile(ctx, tenant, record.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	grants := grantKeyMap(t, backend, ctx, tenant, profile.AccountID)
	for _, key := range []string{access.KeyFileRead, access.KeyFileWrite} {
		if _, held := grants[key]; !held {
			t.Fatalf("refused update changed grants: %v, missing %s", grants, key)
		}
	}
}

// P2 regression: when the caller holds bot.manage but has no relation to the
// target Bot, the denial reason is missing_relation. The hint must name the
// relation requirement, not tell the caller to request a key it already holds.
func TestOwnerToolMissingRelationHintNamesRelation(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Unrelated","botId":"unrelated","tools":["read"],"permissions":["file.read"]}`)
	owner, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	ownerProfile, err := backend.store.GetProfile(ctx, tenant, owner.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	// Remove the creator relation create_bot wrote for the owner account. The
	// key grant stays, so only the resource relation is missing.
	if err := backend.store.DeleteResourceRelation(ctx, tenant, "bot", botID,
		store.RelationOwner, store.RelationSubjectAccount, ownerProfile.AccountID.String()); err != nil {
		t.Fatal(err)
	}

	result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","name":"Renamed"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("update_bot without the owner relation was accepted")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", problem["code"])
	}
	if problem["reason"] != "missing_relation" {
		t.Fatalf("reason = %v, want missing_relation", problem["reason"])
	}
	hint := ownerString(t, problem, "hint")
	if !containsAll(hint, access.KeyBotManage, "relation", string(access.RelationOwner), botID) {
		t.Fatalf("missing_relation hint does not name the held key, the relation and the Bot:\n%s", hint)
	}
	if strings.Contains(hint, "lacks "+access.KeyBotManage) {
		t.Fatalf("missing_relation hint still tells the caller to obtain a key it holds:\n%s", hint)
	}
	next := ownerMap(t, problem, "next_action")
	if next["action"] != toolsurface.ActionListBots {
		t.Fatalf("next_action = %+v, want list_bots", next)
	}
	record, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	if record.Name != "Unrelated" {
		t.Fatalf("refused update changed the name to %q", record.Name)
	}
}

// P2 regression: the roster preflight authorizes each seat with bot.invoke.
// Its denial must carry the decision reason too, otherwise a missing relation
// still produces the generic "grant bot.invoke" hint.
func TestOwnerToolRosterMissingRelationHintNamesRelation(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	memberID := createBotForTest(t, backend, ctx,
		`{"name":"Roster Member","botId":"roster-member","tools":["read"],"permissions":["file.read"]}`)
	owner, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	ownerProfile, err := backend.store.GetProfile(ctx, tenant, owner.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.store.DeleteResourceRelation(ctx, tenant, "bot", memberID,
		store.RelationOwner, store.RelationSubjectAccount, ownerProfile.AccountID.String()); err != nil {
		t.Fatal(err)
	}

	result, err := backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(
		`{"name":"Roster Team","mission":"m","roster":[{"botId":"`+memberID+`","role":"captain"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("create_team seated a member without the invoke relation")
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("code = %v, want permission_denied", problem["code"])
	}
	if problem["reason"] != "missing_relation" {
		t.Fatalf("reason = %v, want missing_relation", problem["reason"])
	}
	if problem["permission"] != access.KeyBotInvoke {
		t.Fatalf("permission = %v, want %s", problem["permission"], access.KeyBotInvoke)
	}
	hint := ownerString(t, problem, "hint")
	if !containsAll(hint, access.KeyBotInvoke, "relation", string(access.RelationViewer), memberID) {
		t.Fatalf("roster missing_relation hint does not name the held key, the required viewer relation and the Bot:\n%s", hint)
	}
	if strings.Contains(hint, "lacks "+access.KeyBotInvoke) {
		t.Fatalf("roster missing_relation hint still tells the caller to obtain a key it holds:\n%s", hint)
	}
	next := ownerMap(t, problem, "next_action")
	if next["action"] != toolsurface.ActionListBots {
		t.Fatalf("next_action = %+v, want list_bots", next)
	}
}

// P1: a rejected update (incoherent resulting Harness) must not have written
// any grant. The exact review reproduction: permissions ["file.read"] on a Bot
// that still declares write.
func TestOwnerToolUpdateBotRejectsBeforeAnyGrantWrite(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Coherent Pair","tools":["read","write"],"permissions":["file.read","file.write"]}`)
	beforeRecord, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := backend.store.GetProfile(ctx, tenant, beforeRecord.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	beforeGrants := grantKeyMap(t, backend, ctx, tenant, profile.AccountID)

	result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","permissions":["file.read"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("an incoherent update was accepted")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", inner["code"])
	}
	afterRecord, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterRecord.Harness) != string(beforeRecord.Harness) {
		t.Fatalf("harness changed: before %s after %s", beforeRecord.Harness, afterRecord.Harness)
	}
	afterGrants := grantKeyMap(t, backend, ctx, tenant, profile.AccountID)
	if len(afterGrants) != len(beforeGrants) {
		t.Fatalf("grants before = %v, after = %v", beforeGrants, afterGrants)
	}
	for key, scope := range beforeGrants {
		if afterGrants[key] != scope {
			t.Fatalf("grant %s changed: before %s after %v", key, scope, afterGrants)
		}
	}
}

// P2: an extra served tool (media/plugin) has no derivable builtin key. With
// permissions omitted the create must refuse and require an explicit list.
func TestOwnerToolCreateBotRefusesExtraToolWithoutDerivation(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	backend.setServedTools([]string{"bash", "read", "write", "edit", "owner", "image_generate"})

	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Media Bot","tools":["image_generate"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("an extra tool with omitted permissions was accepted")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", inner["code"])
	}
	message, _ := inner["message"].(string)
	if !strings.Contains(message, "image_generate") || !strings.Contains(message, "permissions explicitly") {
		t.Fatalf("message %q must name the tool and ask for explicit permissions", message)
	}

	// The explicit form still works: media.invoke is in the caller's own set.
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Media Bot OK","tools":["image_generate"],"permissions":["media.invoke"]}`)
	created, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(created.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	if len(harness.Context.Permissions) != 1 || harness.Context.Permissions[0] != "media.invoke" {
		t.Fatalf("permissions = %v, want [media.invoke]", harness.Context.Permissions)
	}

	// The same refusal applies to update_bot: a supplied tool list without
	// permissions cannot prove the extra tool's key is held.
	result, err = backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","tools":["image_generate"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("update_bot accepted an extra tool with omitted permissions")
	}
	document, _ = result.StructuredContent.(map[string]any)
	inner, _ = document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("update code = %v, want invalid_arguments", inner["code"])
	}
	message, _ = inner["message"].(string)
	if !strings.Contains(message, "image_generate") || !strings.Contains(message, "permissions explicitly") {
		t.Fatalf("update message %q must name the tool and ask for explicit permissions", message)
	}
}

// P2: a member with no declared tools cannot do team work; a roster of only
// such members is refused.
func TestOwnerToolTeamRefusesZeroToolMember(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)
	emptyID := createBotForTest(t, backend, ctx,
		`{"name":"No Tools","tools":[],"permissions":[]}`)
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(
		`{"name":"Empty Team","mission":"m","roster":[{"botId":"`+emptyID+`","role":"captain"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("a zero-tool member was counted as usable")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", inner["code"])
	}
	message, _ := inner["message"].(string)
	if !strings.Contains(message, "unusable") {
		t.Fatalf("message %q must explain the roster is unusable", message)
	}
}

// P2: an unreadable authority source must not be replaced with the Harness
// list. list_bots marks permissions unavailable; preflight fails closed.
func TestOwnerToolEffectivePermissionsUnavailable(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Unknown Grants","tools":["read"],"permissions":["file.read"]}`)
	backend.effectiveGrants = func(context.Context, access.Principal) (access.Grants, error) {
		return nil, errors.New("authority source down")
	}

	result, err := backend.Invoke(ctx, toolsurface.ActionListBots, json.RawMessage(`{"limit":20}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("list_bots refused: %+v", result.StructuredContent)
	}
	encoded, _ := json.Marshal(result.StructuredContent)
	var payload struct {
		Bots []struct {
			BotID                string   `json:"botId"`
			Permissions          []string `json:"permissions"`
			PermissionsAvailable bool     `json:"permissionsAvailable"`
		} `json:"bots"`
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, bot := range payload.Bots {
		if bot.BotID != botID {
			continue
		}
		found = true
		if bot.PermissionsAvailable || bot.Permissions != nil {
			t.Fatalf("bot = %+v, want permissions unavailable with no invented list", bot)
		}
	}
	if !found {
		t.Fatal("the Bot was missing from list_bots")
	}

	result, err = backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(
		`{"name":"Blind Team","mission":"m","roster":[{"botId":"`+botID+`","role":"captain"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatal("preflight seated a member whose authority could not be read")
	}
	document, _ := result.StructuredContent.(map[string]any)
	inner, _ := document["error"].(map[string]any)
	if inner["code"] != toolsurface.CodeBackendFailed {
		t.Fatalf("code = %v, want backend_failed", inner["code"])
	}
}

// P1 regression: update_bot that REMOVES a grant must work on PostgreSQL. The
// pre-fix store path executed DELETE while a SELECT result set was open, which
// pgx rejects ("conn busy"); the rollback kept the old grants and returned a
// backend error. Two grants become one, and the kept key/scope survive.
func TestOwnerToolUpdateBotRevokesPermission(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Revoke Me","tools":["read","write"],"permissions":["file.read","file.write"]}`)
	record, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := backend.store.GetProfile(ctx, tenant, record.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	before := grantKeyMap(t, backend, ctx, tenant, profile.AccountID)
	if len(before) != 2 || before["file.write"] == "" {
		t.Fatalf("grants before = %v, want file.read + file.write", before)
	}
	keptScope := before["file.read"]

	result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","tools":["read"],"permissions":["file.read"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("update_bot revoke refused: %+v", result.StructuredContent)
	}
	after := grantKeyMap(t, backend, ctx, tenant, profile.AccountID)
	if len(after) != 1 {
		t.Fatalf("grants after = %v, want only file.read", after)
	}
	if after["file.read"] != keptScope {
		t.Fatalf("kept grant scope = %q, want %q", after["file.read"], keptScope)
	}
	if _, exists := after["file.write"]; exists {
		t.Fatal("file.write grant was not revoked")
	}
	stored, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(stored.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	if len(harness.Tools) != 1 || harness.Tools[0] != "read" {
		t.Fatalf("tools after = %v, want [read]", harness.Tools)
	}
	if len(harness.Context.Permissions) != 1 || harness.Context.Permissions[0] != "file.read" {
		t.Fatalf("permissions after = %v, want [file.read]", harness.Context.Permissions)
	}
}

// TestOwnerToolUpdateBotKeepsIdentityFacts pins the owner tool's update_bot:
// it edits tools/permissions/name/model, and the row's default reasoning level
// and avatar must survive both the plain and the grant-replacement branches
// (UpdateBot overwrites every content column).
func TestOwnerToolUpdateBotKeepsIdentityFacts(t *testing.T) {
	for _, withPermissions := range []bool{false, true} {
		name := "tools only"
		if withPermissions {
			name = "grant replacement"
		}
		t.Run(name, func(t *testing.T) {
			backend, ctx, tenant, _ := ownerToolTestBackend(t)
			botID := createBotForTest(t, backend, ctx,
				`{"name":"Identity Keeper","tools":["read"],"permissions":["file.read"]}`)
			record, err := backend.store.GetBot(ctx, tenant, botID)
			if err != nil {
				t.Fatal(err)
			}
			record.DefaultReasoning = "high"
			record.Avatar = json.RawMessage(`{"kind":"mascot","nonce":1}`)
			if _, err := backend.store.UpdateBot(ctx, record, false); err != nil {
				t.Fatalf("seed identity facts: %v", err)
			}

			call := `{"botId":"` + botID + `","name":"Identity Renamed"}`
			if withPermissions {
				call = `{"botId":"` + botID + `","tools":["read","write"],"permissions":["file.read","file.write"]}`
			}
			result, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(call))
			if err != nil {
				t.Fatal(err)
			}
			if result.IsError != nil && *result.IsError {
				t.Fatalf("update_bot refused: %+v", result.StructuredContent)
			}
			updated, err := backend.store.GetBot(ctx, tenant, botID)
			if err != nil {
				t.Fatal(err)
			}
			if updated.DefaultReasoning != "high" {
				t.Fatalf("%s: level cleared: %q", name, updated.DefaultReasoning)
			}
			var avatar botteam.Avatar
			if err := json.Unmarshal(updated.Avatar, &avatar); err != nil {
				t.Fatalf("%s: avatar not decodable: %v", name, err)
			}
			if avatar.Kind != botteam.AvatarKindMascot || avatar.Nonce == nil || *avatar.Nonce != 1 {
				t.Fatalf("%s: avatar changed: %s", name, updated.Avatar)
			}
		})
	}
}

// ownerDemoModelViews is the demo provider projection the captain preflight
// reads in these tests.
func ownerDemoModelViews() []modelcfg.ModelView {
	levels := modelcfg.OptionSpecs{ReasoningLevel: modelcfg.EnumSpec{Values: []string{"off", "low", "high"}}}
	return []modelcfg.ModelView{
		{ProviderID: demo.ProviderID, ModelID: demo.ModelLLM, ProviderType: modelcfg.ProviderTypeLLM, Enabled: true, Executable: true, Options: levels},
		{ProviderID: demo.ProviderID, ModelID: demo.ModelDecision, ProviderType: modelcfg.ProviderTypeDecision, Enabled: true, Executable: true, Options: levels},
		{ProviderID: demo.ProviderID, ModelID: demo.ModelRealtime, ProviderType: modelcfg.ProviderTypeRealtime, Enabled: true, Executable: true, Options: levels},
	}
}

// P1-2: create_team must judge the captain's real model family, not just the
// Bot's modelKind label.
func TestOwnerToolRefusesNonLLMCaptainOnCreate(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return ownerDemoModelViews() })

	for _, modelID := range []string{demo.ModelDecision, demo.ModelRealtime} {
		botID := "captain-" + modelID
		createBotForTest(t, backend, ctx, fmt.Sprintf(
			`{"name":%q,"botId":%q,"modelKind":"text","providerId":%q,"modelId":%q}`,
			botID, botID, demo.ProviderID, modelID))
		teamID := "team-" + modelID
		result, err := backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(fmt.Sprintf(
			`{"teamBotId":%q,"name":"Team","mission":"m","roster":[{"botId":%q,"role":"captain"}]}`,
			teamID, botID)))
		if err != nil {
			t.Fatal(err)
		}
		if result.IsError == nil || !*result.IsError {
			t.Fatalf("%s captain was accepted", modelID)
		}
		problem := decodeOwnerError(t, result.StructuredContent)
		if problem["code"] != toolsurface.CodeInvalidArguments {
			t.Fatalf("%s code = %v, want invalid_arguments", modelID, problem["code"])
		}
		if message := ownerString(t, problem, "message"); !strings.Contains(message, botteam.CodeCaptainRequiresTextModel) ||
			!strings.Contains(message, botID) {
			t.Fatalf("%s message = %q", modelID, message)
		}
		if _, err := backend.store.GetTeamBot(ctx, tenant, teamID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("%s refused captain still created a team: %v", modelID, err)
		}
	}
}

// P1-2/P2-3: update_team judges the captain only when the roster changes. A
// rename with a now-unresolvable captain model still succeeds; a roster swap to
// a non-llm captain is refused and leaves the stored roster untouched.
func TestOwnerToolCaptainPolicyOnRosterUpdate(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	backend.setModelViews(func() []modelcfg.ModelView { return ownerDemoModelViews() })

	captainID := createBotForTest(t, backend, ctx,
		`{"name":"Captain","botId":"captain","providerId":"demo","modelId":"demo-llm","tools":["read","write"],"permissions":["file.read","file.write"]}`)
	judgeID := createBotForTest(t, backend, ctx,
		`{"name":"Judge","botId":"judge","modelKind":"text","providerId":"demo","modelId":"demo-decision"}`)

	created, err := backend.Invoke(ctx, toolsurface.ActionCreateTeam, json.RawMessage(
		`{"name":"Team","mission":"m","roster":[{"botId":"`+captainID+`","role":"captain"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.IsError != nil && *created.IsError {
		t.Fatalf("create_team refused a valid captain: %+v", created.StructuredContent)
	}
	document, _ := created.StructuredContent.(map[string]any)
	teamView, _ := document["teamBot"].(map[string]any)
	teamID, _ := teamView["teamBotId"].(string)

	// A name-only update must not re-judge a captain whose model disappeared.
	backend.setModelViews(func() []modelcfg.ModelView { return nil })
	renamed, err := backend.Invoke(ctx, toolsurface.ActionUpdateTeam, json.RawMessage(
		`{"teamBotId":"`+teamID+`","name":"Renamed"}`))
	if err != nil {
		t.Fatal(err)
	}
	if renamed.IsError != nil && *renamed.IsError {
		t.Fatalf("name-only update re-judged the captain: %+v", renamed.StructuredContent)
	}

	// A roster update with a non-llm captain is refused.
	backend.setModelViews(func() []modelcfg.ModelView { return ownerDemoModelViews() })
	refused, err := backend.Invoke(ctx, toolsurface.ActionUpdateTeam, json.RawMessage(
		`{"teamBotId":"`+teamID+`","roster":[{"botId":"`+judgeID+`","role":"captain"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if refused.IsError == nil || !*refused.IsError {
		t.Fatal("a decision-family captain was accepted by update_team")
	}
	problem := decodeOwnerError(t, refused.StructuredContent)
	if problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("code = %v, want invalid_arguments", problem["code"])
	}
	if message := ownerString(t, problem, "message"); !strings.Contains(message, botteam.CodeCaptainRequiresTextModel) ||
		!strings.Contains(message, judgeID) {
		t.Fatalf("message = %q", message)
	}
	stored, err := backend.store.GetTeamBot(ctx, tenant, teamID)
	if err != nil {
		t.Fatal(err)
	}
	var roster []botteam.RosterEntry
	if err := json.Unmarshal(stored.Roster, &roster); err != nil {
		t.Fatal(err)
	}
	if len(roster) != 1 || roster[0].BotID != captainID {
		t.Fatalf("refused roster update changed the roster: %+v", roster)
	}
}

// TestOwnerToolHostExecPolicyCreateAndUpdate covers the optional hostExec
// policy object on create_bot/update_bot (change keel-bash-host-exec, #621; S3
// task 3.3 + review round): omitted = no bot-scope row; blacklist/whitelist
// validates, audits and returns; a policy wider than the caller's effective
// policy is refused; update tightens directly, loosens only with operator
// consent opened by the production tool path; refusals leave no partial write.
func TestOwnerToolHostExecPolicyCreateAndUpdate(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	root := t.TempDir()
	for _, name := range []string{"node", "git", "vite"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(broker.Close)
	backend.setHostExecPolicy([]string{root}, nil, broker)

	// 1. Omitted hostExec writes no bot-scope row: the new Bot inherits the
	// tenant default (all-open).
	plainID := createBotForTest(t, backend, ctx, `{"name":"Plain","tools":["read"],"permissions":["file.read"]}`)
	if _, found, err := backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", plainID); err != nil || found {
		t.Fatalf("omitted hostExec wrote a row: found=%v err=%v", found, err)
	}

	// 2. Create with a blacklist writes the bot-scope row, audited, returned.
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Blocked","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"allow","rules":[{"mode":"deny","name":"vite"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError != nil && *result.IsError {
		t.Fatalf("create_bot with hostExec refused: %+v", result.StructuredContent)
	}
	document, _ := result.StructuredContent.(map[string]any)
	view, _ := document["bot"].(map[string]any)
	botID, _ := view["botId"].(string)
	hostState, _ := view["hostExec"].(map[string]any)
	if botID == "" || hostState == nil || hostState["default"] != "allow" || hostState["revision"] != int64(1) {
		t.Fatalf("created bot hostExec = %v", view)
	}
	record, found, err := backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", botID)
	if err != nil || !found || record.Revision != 1 || record.Policy.Default != execpolicy.ModeAllow ||
		len(record.Policy.Rules) != 1 || record.Policy.Rules[0].Mode != execpolicy.ModeDeny || record.Policy.Rules[0].Name != "vite" {
		t.Fatalf("stored bot policy = %+v found=%v err=%v", record, found, err)
	}
	events, err := backend.store.ListAuthEvents(context.Background(), tenant, store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 0)
	if err != nil || len(events) == 0 {
		t.Fatalf("audit events = %d err=%v", len(events), err)
	}
	audited := false
	for _, event := range events {
		if event.Detail["subject_kind"] == "bot" && event.Detail["subject_id"] == botID &&
			(event.Detail["after_revision"] == int64(1) || event.Detail["after_revision"] == float64(1)) && event.Detail["actor_account_id"] != nil {
			audited = true
		}
	}
	if !audited {
		t.Fatalf("hostExec create audit missing: %+v", events)
	}

	// 3. Create with a whitelist (default deny + allow node with alias).
	whitelistResult, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Whitelisted","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"deny","rules":[{"mode":"allow","name":"node","alias":"n"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if whitelistResult.IsError != nil && *whitelistResult.IsError {
		t.Fatalf("whitelist create refused: %+v", whitelistResult.StructuredContent)
	}
	wlDoc, _ := whitelistResult.StructuredContent.(map[string]any)
	wlBot, _ := wlDoc["bot"].(map[string]any)
	wlID, _ := wlBot["botId"].(string)
	if record, found, err := backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", wlID); err != nil || !found || record.Policy.Default != execpolicy.ModeDeny || len(record.Policy.Rules) != 1 || record.Policy.Rules[0].Alias != "n" {
		t.Fatalf("whitelist stored = %+v found=%v err=%v", record, found, err)
	}

	// 4. Update tightening applies directly.
	tightened, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[{"mode":"deny","name":"vite"},{"mode":"deny","name":"node"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if tightened.IsError != nil && *tightened.IsError {
		t.Fatalf("tightening update refused: %+v", tightened.StructuredContent)
	}
	if record, found, err := backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", botID); err != nil || !found || record.Revision != 2 || len(record.Policy.Rules) != 2 {
		t.Fatalf("tightened row = %+v found=%v err=%v", record, found, err)
	}

	// 5. Update loosening: removing the denies opens a production approval
	// decision (no test-only opener) and returns decisionId/answerUrl.
	loosened, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[],"requestId":"owner-req-1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if loosened.IsError == nil || !*loosened.IsError {
		t.Fatalf("loosening update accepted without consent: %+v", loosened.StructuredContent)
	}
	loosenProblem := loosened.StructuredContent.(map[string]any)["error"].(map[string]any)
	if loosenProblem["code"] != "policy_not_approved" || loosenProblem["consentRequired"] != true {
		t.Fatalf("loosening refusal = %+v", loosenProblem)
	}
	decisionID, _ := loosenProblem["decisionId"].(string)
	if decisionID == "" || loosenProblem["answerUrl"] != "/v1/policy-approvals/"+decisionID {
		t.Fatalf("loosening refusal missing decision handle: %+v", loosenProblem)
	}
	// The production path opened a durable row in the approval namespace.
	opened, found := broker.Get(ctx, tenant, policyconsent.Session(tenant), uuid.MustParse(decisionID))
	if !found || opened.Status != harnessext.DecisionOpen {
		t.Fatalf("loosening did not open a production decision: found=%v %+v", found, opened)
	}
	// The refusal audited as refused with the decision id.
	refusals, err := backend.store.ListAuthEvents(ctx, tenant, store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 0)
	if err != nil {
		t.Fatal(err)
	}
	refusedAudit := false
	for _, event := range refusals {
		if event.Result == store.AuthResultRefused && event.Detail["decision_id"] == decisionID && event.Detail["bot_id"] == botID {
			refusedAudit = true
		}
	}
	if !refusedAudit {
		t.Fatalf("loosening refusal audit missing: %+v", refusals)
	}
	// A self-minted consent handle is refused terminal, not pending.
	minted, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[],"requestId":"owner-req-1","consent":"`+uuid.NewString()+`"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if minted.IsError == nil || !*minted.IsError {
		t.Fatalf("self-minted consent accepted: %+v", minted.StructuredContent)
	}
	mintedProblem := minted.StructuredContent.(map[string]any)["error"].(map[string]any)
	if mintedProblem["code"] != "policy_consent_invalid" || mintedProblem["consentRequired"] == true {
		t.Fatalf("self-minted refusal = %+v", mintedProblem)
	}

	// 6. Answer the opened decision via the production HTTP approval route
	// (/v1/policy-approvals/{decisionId}) with an authenticated human super
	// admin; no fabricated ActorKind bypass.
	approvalAPI := newOwnerToolApprovalServer(t, backend)
	answerReq, _ := http.NewRequest(http.MethodPost, approvalAPI.URL+"/v1/policy-approvals/"+decisionID,
		strings.NewReader(`{"optionId":"allow"}`))
	answerReq.Header.Set("X-Tenant-ID", tenant.String())
	answerReq.Header.Set("Content-Type", "application/json")
	answerResp, err := approvalAPI.Client().Do(answerReq)
	if err != nil {
		t.Fatal(err)
	}
	answerResp.Body.Close()
	if answerResp.StatusCode != http.StatusOK {
		t.Fatalf("approval answer = %d, want 200", answerResp.StatusCode)
	}
	approved, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[],"requestId":"owner-req-1","consent":"`+decisionID+`"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if approved.IsError != nil && *approved.IsError {
		t.Fatalf("approved loosening refused: %+v", approved.StructuredContent)
	}
	if record, found, err := backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", botID); err != nil || !found || record.Revision != 3 || len(record.Policy.Rules) != 0 {
		t.Fatalf("approved row = %+v found=%v err=%v", record, found, err)
	}

	// 7. A refused update leaves the other requested fields (name/tools)
	// unchanged (validate/authorize before persisting anything).
	if r, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","name":"Renamed Attempt","hostExec":{"default":"allow","rules":[{"mode":"deny","name":"vite"},{"mode":"deny","name":"node"}]}}`)); err != nil {
		t.Fatal(err)
	} else if r.IsError != nil && *r.IsError {
		t.Fatalf("tightening rename refused: %+v", r.StructuredContent)
	}
	beforeBot, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	refusedRename, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","name":"Should Not Persist","hostExec":{"default":"allow","rules":[],"requestId":"rename-loosen-1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if refusedRename.IsError == nil || !*refusedRename.IsError {
		t.Fatalf("loosening rename accepted: %+v", refusedRename.StructuredContent)
	}
	afterBot, err := backend.store.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatal(err)
	}
	if afterBot.Name != beforeBot.Name {
		t.Fatalf("refused hostExec update partially applied name: before=%q after=%q", beforeBot.Name, afterBot.Name)
	}

	// 8. Escalation refused: caller's tenant scope denies node, so a child
	// policy allowing node is rejected; the refused create leaves NO account,
	// role, profile or bot residue and the same botId can be retried.
	if _, _, err := backend.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: tenant, SubjectKind: "tenant", SubjectID: tenant.String(),
		Kind:      store.PermissionPolicyKindShellHostExec,
		Policy:    execpolicy.Policy{Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "node"}}},
		CreatedBy: backendAdminID(t, backend, tenant), UpdatedBy: backendAdminID(t, backend, tenant),
	}); err != nil {
		t.Fatal(err)
	}
	accountsBefore, err := backend.store.ListAccounts(ctx, tenant, 100)
	if err != nil {
		t.Fatal(err)
	}
	botsBefore, err := backend.store.ListBots(ctx, tenant, true, 100)
	if err != nil {
		t.Fatal(err)
	}
	escalated, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Escalated","botId":"bot-escalated","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"allow","rules":[{"mode":"allow","name":"node"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if escalated.IsError == nil || !*escalated.IsError {
		t.Fatalf("escalating hostExec policy accepted: %+v", escalated.StructuredContent)
	}
	problem := escalated.StructuredContent.(map[string]any)["error"].(map[string]any)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("escalation code = %v, want permission_denied", problem["code"])
	}
	accountsAfter, err := backend.store.ListAccounts(ctx, tenant, 100)
	if err != nil {
		t.Fatal(err)
	}
	botsAfter, err := backend.store.ListBots(ctx, tenant, true, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(accountsAfter) != len(accountsBefore) || len(botsAfter) != len(botsBefore) {
		t.Fatalf("refused escalated create left residue: accounts %d->%d bots %d->%d",
			len(accountsBefore), len(accountsAfter), len(botsBefore), len(botsAfter))
	}
	if _, err := backend.store.GetBot(ctx, tenant, "bot-escalated"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("refused escalated create left a bot row: %v", err)
	}
	// The same botId can now be created without hostExec (no archived row blocks it).
	retried, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Retried","botId":"bot-escalated","tools":["read"],"permissions":["file.read"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if retried.IsError != nil && *retried.IsError {
		t.Fatalf("retry same botId after refused hostExec failed: %+v", retried.StructuredContent)
	}

	// 9. Missing shell.exec.policy refuses hostExec on create AND update before
	// any write; bot.manage alone (bot-operator) must not write a bot policy.
	owner, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(owner.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	// Drop shell.exec.policy from the caller's Harness narrowing ONLY (the
	// account still holds tenant-admin).
	filtered := make([]string, 0, len(harness.Context.Permissions))
	for _, key := range harness.Context.Permissions {
		if key != access.KeyShellExecPolicy {
			filtered = append(filtered, key)
		}
	}
	harness.Context.Permissions = filtered
	rawHarness, _ := json.Marshal(harness)
	if _, err := backend.store.UpdateBot(context.Background(), store.BotRecord{
		TenantID: tenant, ID: owner.ID, Name: owner.Name, ProfileID: owner.ProfileID,
		ModelKind: owner.ModelKind, DefaultModel: owner.DefaultModel, Harness: rawHarness,
		DefaultReasoning: owner.DefaultReasoning, Avatar: owner.Avatar, MediaModels: owner.MediaModels,
	}, false); err != nil {
		t.Fatal(err)
	}
	deniedCreate, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"NoPolicyKey","botId":"bot-no-policy-key","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"allow","rules":[{"mode":"deny","name":"vite"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if deniedCreate.IsError == nil || !*deniedCreate.IsError {
		t.Fatalf("create hostExec without shell.exec.policy accepted: %+v", deniedCreate.StructuredContent)
	}
	deniedProblem := deniedCreate.StructuredContent.(map[string]any)["error"].(map[string]any)
	if deniedProblem["code"] != toolsurface.CodePermissionDenied || deniedProblem["permission"] != access.KeyShellExecPolicy {
		t.Fatalf("missing key refusal = %+v", deniedProblem)
	}
	if _, err := backend.store.GetBot(ctx, tenant, "bot-no-policy-key"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("refused create without key left a bot: %v", err)
	}
	deniedUpdate, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[{"mode":"deny","name":"vite"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if deniedUpdate.IsError == nil || !*deniedUpdate.IsError {
		t.Fatalf("update hostExec without shell.exec.policy accepted: %+v", deniedUpdate.StructuredContent)
	}
	updateProblem := deniedUpdate.StructuredContent.(map[string]any)["error"].(map[string]any)
	if updateProblem["code"] != toolsurface.CodePermissionDenied || updateProblem["permission"] != access.KeyShellExecPolicy {
		t.Fatalf("missing key update refusal = %+v", updateProblem)
	}
}

// newOwnerToolApprovalServer builds the production HTTP approval route over the
// owner tool test's store and broker with an authenticated human super admin.
func newOwnerToolApprovalServer(t *testing.T, backend *ownerToolBackend) *httptest.Server {
	t.Helper()
	api := harnessapi.New(harnessapi.Config{
		Identity: backend.store, Access: backend.bridge, Decisions: backend.policyDecisions,
		PermissionPolicies: backend.store, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tenantID, _ := uuid.Parse(r.Header.Get("X-Tenant-ID"))
		accounts, _ := backend.store.ListAccounts(r.Context(), tenantID, 10)
		if len(accounts) > 0 {
			ctx := auth.WithPrincipal(r.Context(), auth.Principal{
				Kind: auth.PrincipalHuman, TenantID: tenantID, AccountID: accounts[0].ID, IsSuperAdmin: true,
			})
			r = r.WithContext(ctx)
		}
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

func backendAdminID(t *testing.T, backend *ownerToolBackend, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	accounts, err := backend.store.ListAccounts(context.Background(), tenant, 10)
	if err != nil || len(accounts) == 0 {
		t.Fatalf("list accounts: %v", err)
	}
	return accounts[0].ID
}

// TestOwnerToolHostExecAncestorAndEscalation pins review B-P1-3/B-P2-7: the
// loosening comparison resolves the target Bot's account ancestor even when
// the Bot has no bot-scope row yet, so a candidate that widens the account
// chain needs consent; and a caller account policy narrower than a child
// candidate refuses the escalation.
func TestOwnerToolHostExecAncestorAndEscalation(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	root := t.TempDir()
	for _, name := range []string{"node", "git"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(broker.Close)
	backend.setHostExecPolicy([]string{root}, nil, broker)

	// Create a child Bot with no bot-scope row (omitted hostExec).
	childID := createBotForTest(t, backend, ctx, `{"name":"Ancestor Child","tools":["read"],"permissions":["file.read"]}`)
	child, err := backend.store.GetBot(ctx, tenant, childID)
	if err != nil {
		t.Fatal(err)
	}
	childProfile, err := backend.store.GetProfile(ctx, tenant, child.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	// Its owning account gets a narrowing account-scope policy (default deny,
	// allow node). The Bot still has NO bot-scope row.
	if _, _, err := backend.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: tenant, SubjectKind: store.PermissionPolicySubjectAccount, SubjectID: childProfile.AccountID.String(),
		Kind:      store.PermissionPolicyKindShellHostExec,
		Policy:    execpolicy.Policy{Default: execpolicy.ModeDeny, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "node"}}},
		CreatedBy: backendAdminID(t, backend, tenant), UpdatedBy: backendAdminID(t, backend, tenant),
	}); err != nil {
		t.Fatal(err)
	}
	// Updating the child with default allow would widen its account chain
	// (git/vite denied -> allowed). Before the fix AccountID was only resolved
	// when a bot row existed, so this was accepted without consent.
	widened, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+childID+`","hostExec":{"default":"allow","rules":[{"mode":"allow","name":"node","alias":"nx"}],"requestId":"ancestor-1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if widened.IsError == nil || !*widened.IsError {
		t.Fatalf("loosening across the account ancestor accepted without consent: %+v", widened.StructuredContent)
	}
	problem := widened.StructuredContent.(map[string]any)["error"].(map[string]any)
	if problem["code"] != "policy_not_approved" || problem["consentRequired"] != true || problem["decisionId"] == "" {
		t.Fatalf("ancestor loosening refusal = %+v", problem)
	}
	if _, found, err := backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", childID); err != nil || found {
		t.Fatalf("refused ancestor loosening wrote a row: found=%v err=%v", found, err)
	}

	// Caller-side ancestor chain: give the Owner Bot's account a narrowing
	// tenant? The caller chain is session->bot->account->tenant. Put a caller
	// account policy that denies git; a child candidate remapping git must be
	// refused as escalation even when the mode is equal.
	ownerBotRecord, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	ownerProfile, err := backend.store.GetProfile(ctx, tenant, ownerBotRecord.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := backend.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: tenant, SubjectKind: store.PermissionPolicySubjectAccount, SubjectID: ownerProfile.AccountID.String(),
		Kind:      store.PermissionPolicyKindShellHostExec,
		Policy:    execpolicy.Policy{Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "git"}}},
		CreatedBy: backendAdminID(t, backend, tenant), UpdatedBy: backendAdminID(t, backend, tenant),
	}); err != nil {
		t.Fatal(err)
	}
	// A requested child policy allowing git is wider than the caller's chain.
	escalated, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"CallerEscalation","botId":"bot-caller-escalation","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"allow","rules":[{"mode":"allow","name":"git"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if escalated.IsError == nil || !*escalated.IsError {
		t.Fatalf("caller chain escalation accepted: %+v", escalated.StructuredContent)
	}
	escProblem := escalated.StructuredContent.(map[string]any)["error"].(map[string]any)
	if escProblem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("caller escalation = %+v", escProblem)
	}
	switch reasons := escProblem["reasons"].(type) {
	case []string:
		if len(reasons) == 0 {
			t.Fatalf("caller escalation missing reasons: %+v", escProblem)
		}
	case []any:
		if len(reasons) == 0 {
			t.Fatalf("caller escalation missing reasons: %+v", escProblem)
		}
	default:
		t.Fatalf("caller escalation reasons = %T %+v", escProblem["reasons"], escProblem)
	}
}

// writeOwnerToolExecutable writes a tiny POSIX executable under a canonical
// temp root (macOS /var is a symlink to /private/var; hostcmd canonicalizes).
func writeOwnerToolExecutable(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func canonicalOwnerToolRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if canonical, err := filepath.EvalSymlinks(root); err == nil {
		return canonical
	}
	return root
}

// TestOwnerToolHostExecCreateRemapRequiresConsent pins A-NEW-1 on the OwnerBot
// path: a child Bot policy created with an executable pin that changes the
// child chain's effective launch target requires operator consent when it is
// narrower-or-equal than the caller's own chain (which already pins the same
// target). Before the after-chain scope-order fix this create was not seen as
// a loosening (the bot row was appended after the tenant row).
func TestOwnerToolHostExecCreateRemapRequiresConsent(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	root := canonicalOwnerToolRoot(t)
	writeOwnerToolExecutable(t, root, "git")
	otherGit := writeOwnerToolExecutable(t, root, "other-git")
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(broker.Close)
	backend.setHostExecPolicy([]string{root}, nil, broker)

	// The caller's account already pins git to other-git; the tenant chain is
	// all-open. A child Bot pinning git to other-git is therefore equal to the
	// caller's effective target (no escalation) but widens the child's own
	// effective target from PATH-resolved root/git to other-git.
	ownerRecord, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	ownerProfile, err := backend.store.GetProfile(ctx, tenant, ownerRecord.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := backend.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: tenant, SubjectKind: store.PermissionPolicySubjectAccount, SubjectID: ownerProfile.AccountID.String(),
		Kind:      store.PermissionPolicyKindShellHostExec,
		Policy:    execpolicy.Policy{Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "git", Executable: otherGit}}},
		CreatedBy: backendAdminID(t, backend, tenant), UpdatedBy: backendAdminID(t, backend, tenant),
	}); err != nil {
		t.Fatal(err)
	}
	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Remap Child","botId":"bot-create-remap","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"deny","rules":[{"mode":"allow","name":"git","executable":"`+otherGit+`"}],"requestId":"owner-create-remap-1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError == nil || !*result.IsError {
		t.Fatalf("create remap accepted without consent: %+v", result.StructuredContent)
	}
	problem := decodeOwnerError(t, result.StructuredContent)
	if problem["code"] != "policy_not_approved" || problem["consentRequired"] != true ||
		problem["decisionId"] == "" || problem["reasons"] == nil {
		t.Fatalf("create remap refusal = %+v", problem)
	}
	reasons, _ := problem["reasons"].([]any)
	if !containsAnyString(reasons, "launch target") {
		t.Fatalf("create remap reasons = %v, want launch target", problem["reasons"])
	}
	if _, err := backend.store.GetBot(ctx, tenant, "bot-create-remap"); err == nil {
		t.Fatal("refused create remap left a Bot row")
	}
}

// TestOwnerToolHostExecMixedNamePatternExecutable pins the mixed-rule delta
// review on the OwnerBot path: a create with a mixed {name,pattern} allow rule
// and no executable from all-open is neutral (no false-positive consent), while
// adding an executable to the same mixed rule remaps pattern-matched node16 and
// requires operator consent. The refusal/audit/model-facing surfaces never carry
// the absolute host path.
func TestOwnerToolHostExecMixedNamePatternExecutable(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	root := canonicalOwnerToolRoot(t)
	nodePath := writeOwnerToolExecutable(t, root, "node")
	writeOwnerToolExecutable(t, root, "node16")
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(broker.Close)
	backend.setHostExecPolicy([]string{root}, nil, broker)

	// 1. All-open: creating a mixed allow rule without an executable is neutral
	// (node16 still resolves by its own name); no consent decision is opened.
	created, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Mixed Plain","botId":"bot-mixed-plain","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"deny","rules":[{"mode":"allow","name":"node","pattern":"node*"}],"requestId":"owner-mixed-plain"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.IsError != nil && *created.IsError {
		t.Fatalf("all-open mixed allow rule was refused (false-positive consent?): %+v", created.StructuredContent)
	}
	plainDoc, _ := created.StructuredContent.(map[string]any)
	plainView, _ := plainDoc["bot"].(map[string]any)
	plainHost, _ := plainView["hostExec"].(map[string]any)
	if plainHost == nil || plainHost["revision"] != int64(1) {
		t.Fatalf("mixed plain bot view = %v", plainView)
	}
	if _, found := broker.Get(ctx, tenant, policyconsent.Session(tenant), uuid.Nil); found {
		t.Fatal("unexpected decision row for a neutral mixed rule")
	}

	// 2. Make the caller's own chain pin the same mixed rule target so the child
	// remap is a pure child-chain loosening (not an escalation).
	ownerRecord, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	ownerProfile, err := backend.store.GetProfile(ctx, tenant, ownerRecord.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := backend.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: tenant, SubjectKind: store.PermissionPolicySubjectAccount, SubjectID: ownerProfile.AccountID.String(),
		Kind: store.PermissionPolicyKindShellHostExec,
		Policy: execpolicy.Policy{Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeAllow, Name: "node", Pattern: "node*", Executable: nodePath},
		}},
		CreatedBy: backendAdminID(t, backend, tenant), UpdatedBy: backendAdminID(t, backend, tenant),
	}); err != nil {
		t.Fatal(err)
	}

	// 3. Updating the child's mixed rule to add executable node remaps node16:
	// refused pending consent, never applied.
	refused, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"bot-mixed-plain","hostExec":{"default":"deny","rules":[{"mode":"allow","name":"node","pattern":"node*","executable":"`+nodePath+`"}],"requestId":"owner-mixed-remap-1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if refused.IsError == nil || !*refused.IsError {
		t.Fatalf("mixed remap accepted without consent: %+v", refused.StructuredContent)
	}
	problem := decodeOwnerError(t, refused.StructuredContent)
	if problem["code"] != "policy_not_approved" || problem["consentRequired"] != true ||
		problem["decisionId"] == "" || problem["reasons"] == nil {
		t.Fatalf("mixed remap refusal = %+v", problem)
	}
	reasons, _ := problem["reasons"].([]any)
	joined := strings.Join(ownerReasonStrings(reasons), " ")
	if !strings.Contains(joined, "command node16") || !strings.Contains(joined, "launch target") {
		t.Fatalf("mixed remap reasons = %v, want node16 launch target", problem["reasons"])
	}
	rawProblem, _ := json.Marshal(problem)
	if strings.Contains(string(rawProblem), root) || strings.Contains(string(rawProblem), nodePath) {
		t.Fatalf("OwnerBot refusal leaked the absolute host path: %s", rawProblem)
	}
	if decision, _ := problem["decision"].(map[string]any); decision != nil {
		if prompt, _ := decision["prompt"].(string); strings.Contains(prompt, root) || strings.Contains(prompt, nodePath) {
			t.Fatalf("OwnerBot approval prompt leaked the absolute host path: %q", prompt)
		}
	}
	// Refusal audit details carry no absolute path either.
	events, err := backend.store.ListAuthEvents(ctx, tenant, store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 0)
	if err != nil {
		t.Fatal(err)
	}
	foundRefusal := false
	for _, event := range events {
		if event.Result == store.AuthResultRefused && event.Detail["bot_id"] == "bot-mixed-plain" {
			foundRefusal = true
			rawEvent, _ := json.Marshal(event.Detail)
			if strings.Contains(string(rawEvent), root) || strings.Contains(string(rawEvent), nodePath) {
				t.Fatalf("OwnerBot refusal audit leaked the absolute host path: %s", rawEvent)
			}
		}
	}
	if !foundRefusal {
		t.Fatalf("mixed remap refusal not audited: %+v", events)
	}
	// Stored row is still the unpinned revision 1.
	record, found, err := backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", "bot-mixed-plain")
	if err != nil || !found || record.Revision != 1 || record.Policy.Rules[0].Executable != "" {
		t.Fatalf("refused mixed remap changed row: %+v found=%v err=%v", record, found, err)
	}
}

func ownerReasonStrings(values []any) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if text, ok := value.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// TestOwnerToolHostExecCanonicalPinComparison pins NEW-4 on the OwnerBot path:
// a child rule pinning the same canonical binary PATH resolves is neutral and
// succeeds directly, while an explicit pin to a different root binary is an
// escalation (wider than the caller's effective policy).
func TestOwnerToolHostExecCanonicalPinComparison(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	root := canonicalOwnerToolRoot(t)
	gitPath := writeOwnerToolExecutable(t, root, "git")
	otherGit := writeOwnerToolExecutable(t, root, "other-git")
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(broker.Close)
	backend.setHostExecPolicy([]string{root}, nil, broker)

	// Caller chain is all-open: git resolves to root/git through PATH. A child
	// whitelist pinning git to that same canonical binary is not an escalation.
	same, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Same Pin","botId":"bot-same-pin","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"deny","rules":[{"mode":"allow","name":"git","executable":"`+gitPath+`"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if same.IsError != nil && *same.IsError {
		t.Fatalf("same-root pin create refused (false-positive escalation?): %+v", same.StructuredContent)
	}
	// A pin to another binary changes the launch target and is refused as wider
	// than the caller's effective policy.
	other, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Other Pin","botId":"bot-other-pin","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"deny","rules":[{"mode":"allow","name":"git","executable":"`+otherGit+`"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if other.IsError == nil || !*other.IsError {
		t.Fatalf("other-root pin escalation accepted: %+v", other.StructuredContent)
	}
	problem := decodeOwnerError(t, other.StructuredContent)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("other-root pin refusal = %+v", problem)
	}
	reasons, _ := problem["reasons"].([]any)
	if !containsAnyString(reasons, "launch target") {
		t.Fatalf("other-root pin reasons = %v, want launch target", problem["reasons"])
	}
	if _, err := backend.store.GetBot(ctx, tenant, "bot-other-pin"); err == nil {
		t.Fatal("refused other-root pin create left a Bot row")
	}
}

func containsAnyString(values []any, want string) bool {
	for _, value := range values {
		if text, ok := value.(string); ok && strings.Contains(text, want) {
			return true
		}
	}
	return false
}

// TestOwnerToolHostExecIdenticalUpdateVerifiesConsent pins NEW-6: an update
// whose hostExec document is identical to the stored row is an early replay
// only when no consent handle is supplied; a supplied self-minted handle is
// verified and refused terminal invalid, never accepted because the state
// matches.
func TestOwnerToolHostExecIdenticalUpdateVerifiesConsent(t *testing.T) {
	backend, ctx, _, _ := ownerToolTestBackendSQLite(t)
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(broker.Close)
	backend.setHostExecPolicy(nil, nil, broker)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Identical HostExec","botId":"bot-identical-hostexec","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"allow","rules":[{"mode":"deny","name":"vite"}]}}`)
	// An identical-document update WITH a self-minted consent handle is refused.
	refused, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[{"mode":"deny","name":"vite"}],"consent":"`+uuid.NewString()+`"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if refused.IsError == nil || !*refused.IsError {
		t.Fatalf("identical update with self-minted consent accepted: %+v", refused.StructuredContent)
	}
	problem := decodeOwnerError(t, refused.StructuredContent)
	if problem["code"] != "policy_consent_invalid" || problem["consentRequired"] == true {
		t.Fatalf("identical update refusal = %+v", problem)
	}
	// Without a handle the identical-document update is still a no-op replay.
	replayed, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[{"mode":"deny","name":"vite"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if replayed.IsError != nil && *replayed.IsError {
		t.Fatalf("identical no-consent update refused: %+v", replayed.StructuredContent)
	}
	doc, _ := replayed.StructuredContent.(map[string]any)
	view, _ := doc["bot"].(map[string]any)
	hostState, _ := view["hostExec"].(map[string]any)
	if hostState == nil || hostState["revision"] != int64(1) {
		t.Fatalf("identical update bumped revision: %v", view)
	}
}

// TestOwnerToolHostExecConcurrentApprovedReplayOnce pins NEW-3: two concurrent
// update_bot replays of the same operator-approved loosening apply the policy
// row once (CAS), both return success with the same revision, and only one
// approval audit row is written.
func TestOwnerToolHostExecConcurrentApprovedReplayOnce(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(broker.Close)
	backend.setHostExecPolicy(nil, nil, broker)
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Concurrent HostExec","botId":"bot-concurrent-hostexec","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"allow","rules":[{"mode":"deny","name":"vite"}]}}`)
	// Ask for a loosening update: remove the deny.
	ask, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[],"requestId":"concurrent-owner-1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if ask.IsError == nil || !*ask.IsError {
		t.Fatalf("loosening ask accepted: %+v", ask.StructuredContent)
	}
	askProblem := ask.StructuredContent.(map[string]any)["error"].(map[string]any)
	decisionID, _ := askProblem["decisionId"].(string)
	if decisionID == "" {
		t.Fatalf("loosening ask missing decisionId: %+v", askProblem)
	}
	approvalAPI := newOwnerToolApprovalServer(t, backend)
	answerReq, _ := http.NewRequest(http.MethodPost, approvalAPI.URL+"/v1/policy-approvals/"+decisionID,
		strings.NewReader(`{"optionId":"allow"}`))
	answerReq.Header.Set("X-Tenant-ID", tenant.String())
	answerReq.Header.Set("Content-Type", "application/json")
	answerResp, err := approvalAPI.Client().Do(answerReq)
	if err != nil {
		t.Fatal(err)
	}
	answerResp.Body.Close()
	if answerResp.StatusCode != http.StatusOK {
		t.Fatalf("approval answer = %d, want 200", answerResp.StatusCode)
	}

	const workers = 2
	// Both update_bot calls reach the grant-write window (after their own
	// prepareHostExecPolicy read the same before-revision) before either commits;
	// this deterministic barrier forces the concurrent approved-replay race.
	arrived := make(chan struct{}, workers)
	release := make(chan struct{})
	backend.beforeGrantWrite = func() {
		arrived <- struct{}{}
		<-release
	}

	bodies := []string{
		`{"botId":"` + botID + `","permissions":["file.read"],"hostExec":{"default":"allow","rules":[],"requestId":"concurrent-owner-1","consent":"` + decisionID + `"}}`,
		`{"botId":"` + botID + `","permissions":["file.read"],"hostExec":{"default":"allow","rules":[],"requestId":"concurrent-owner-1","consent":"` + decisionID + `"}}`,
	}
	type outcome struct {
		result agentcore.AgentToolResult
		err    error
	}
	outcomes := make(chan outcome, workers)
	for i := 0; i < workers; i++ {
		body := bodies[i]
		go func() {
			result, invokeErr := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(body))
			outcomes <- outcome{result: result, err: invokeErr}
		}()
	}
	for i := 0; i < workers; i++ {
		select {
		case <-arrived:
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d of %d concurrent update_bot calls reached the barrier", i, workers)
		}
	}
	close(release)
	for i := 0; i < workers; i++ {
		got := <-outcomes
		if got.err != nil {
			t.Fatalf("concurrent update_bot %d error: %v", i, got.err)
		}
		if got.result.IsError != nil && *got.result.IsError {
			t.Fatalf("concurrent approved replay %d refused: %+v", i, got.result.StructuredContent)
		}
	}
	record, found, err := backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", botID)
	if err != nil || !found {
		t.Fatalf("read final policy: found=%v err=%v", found, err)
	}
	if record.Revision != 2 {
		t.Fatalf("concurrent replay policy revision = %d, want 2 (one-shot)", record.Revision)
	}
	events, err := backend.store.ListAuthEvents(ctx, tenant, store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 0)
	if err != nil {
		t.Fatal(err)
	}
	approvedAudits := 0
	for _, event := range events {
		if event.Result == store.AuthResultOK && event.Detail["consent_decision_id"] == decisionID {
			approvedAudits++
		}
	}
	if approvedAudits != 1 {
		t.Fatalf("approved policy audits = %d, want 1: %+v", approvedAudits, events)
	}
}

// TestOwnerToolHostExecAncestorChangedPendingRetry pins NEW-2 on the OwnerBot
// path: when an ancestor chain changes while the loosening question is pending,
// retrying the same request returns the same pending decision instead of a
// backend error.
func TestOwnerToolHostExecAncestorChangedPendingRetry(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(broker.Close)
	backend.setHostExecPolicy(nil, nil, broker)
	childID := createBotForTest(t, backend, ctx, `{"name":"Ancestor Retry Child","botId":"bot-ancestor-retry","tools":["read"],"permissions":["file.read"]}`)
	child, err := backend.store.GetBot(ctx, tenant, childID)
	if err != nil {
		t.Fatal(err)
	}
	childProfile, err := backend.store.GetProfile(ctx, tenant, child.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	accountID := childProfile.AccountID.String()
	// Account ancestor whitelist: default deny allow node+git.
	if _, _, err := backend.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: tenant, SubjectKind: store.PermissionPolicySubjectAccount, SubjectID: accountID,
		Kind: store.PermissionPolicyKindShellHostExec,
		Policy: execpolicy.Policy{Default: execpolicy.ModeDeny, Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeAllow, Name: "node"}, {Mode: execpolicy.ModeAllow, Name: "git"},
		}},
		CreatedBy: backendAdminID(t, backend, tenant), UpdatedBy: backendAdminID(t, backend, tenant),
	}); err != nil {
		t.Fatal(err)
	}
	body := `{"botId":"` + childID + `","hostExec":{"default":"deny","rules":[{"mode":"allow","name":"node","alias":"nx"},{"mode":"allow","name":"git","alias":"ng"}],"requestId":"owner-ancestor-retry-1"}}`
	first, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(body))
	if err != nil {
		t.Fatal(err)
	}
	if first.IsError == nil || !*first.IsError {
		t.Fatalf("initial loosening accepted: %+v", first.StructuredContent)
	}
	firstProblem := first.StructuredContent.(map[string]any)["error"].(map[string]any)
	decisionID, _ := firstProblem["decisionId"].(string)
	if decisionID == "" || firstProblem["code"] != "policy_not_approved" {
		t.Fatalf("initial loosening refusal = %+v", firstProblem)
	}
	// Tighten the ancestor: drop git allow so the rendered Reasons change.
	if _, _, err := backend.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: tenant, SubjectKind: store.PermissionPolicySubjectAccount, SubjectID: accountID,
		Kind: store.PermissionPolicyKindShellHostExec,
		Policy: execpolicy.Policy{Default: execpolicy.ModeDeny, Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeAllow, Name: "node"},
		}},
		CreatedBy: backendAdminID(t, backend, tenant), UpdatedBy: backendAdminID(t, backend, tenant),
	}); err != nil {
		t.Fatal(err)
	}
	retry, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(body))
	if err != nil {
		t.Fatal(err)
	}
	if retry.IsError == nil || !*retry.IsError {
		t.Fatalf("ancestor-changed pending retry accepted: %+v", retry.StructuredContent)
	}
	retryProblem := retry.StructuredContent.(map[string]any)["error"].(map[string]any)
	if retryProblem["code"] != "policy_not_approved" || retryProblem["decisionId"] != decisionID || retryProblem["consentRequired"] != true {
		t.Fatalf("ancestor-changed pending retry = %+v, want same pending %s", retryProblem, decisionID)
	}
}

// TestOwnerToolHostExecBasenameSelectorRoundTrip pins issue #688 finding 1 on
// the OwnerBot path: the bot view projects the executable to a basename, and
// the same policy can be written with that basename (unique match in the host
// executable roots) instead of requiring the absolute path.
func TestOwnerToolHostExecBasenameSelectorRoundTrip(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	root := canonicalOwnerToolRoot(t)
	nodePath := writeOwnerToolExecutable(t, root, "node")
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(broker.Close)
	backend.setHostExecPolicy([]string{root}, nil, broker)

	// Create with an absolute pin: the view projects the executable to its
	// basename and carries no path.
	created, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Basename Pin","botId":"bot-basename-pin","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"deny","rules":[{"mode":"allow","name":"node","executable":"`+nodePath+`"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.IsError != nil && *created.IsError {
		t.Fatalf("absolute pin create refused: %+v", created.StructuredContent)
	}
	rawCreated, _ := json.Marshal(created.StructuredContent)
	if strings.Contains(string(rawCreated), root) || strings.Contains(string(rawCreated), nodePath) {
		t.Fatalf("OwnerBot create view leaked the absolute host path: %s", rawCreated)
	}
	doc, _ := created.StructuredContent.(map[string]any)
	view, _ := doc["bot"].(map[string]any)
	hostState, _ := view["hostExec"].(map[string]any)
	encodedHost, _ := json.Marshal(hostState["rules"])
	var viewRules []map[string]any
	if err := json.Unmarshal(encodedHost, &viewRules); err != nil || len(viewRules) != 1 || viewRules[0]["executable"] != "node" {
		t.Fatalf("OwnerBot create view rules = %v, want basename node", hostState["rules"])
	}

	// Rewriting the same document with the basename is a neutral identical
	// write (accepted, no consent) and the stored executable stays canonical.
	updated, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"bot-basename-pin","hostExec":{"default":"deny","rules":[{"mode":"allow","name":"node","executable":"node"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if updated.IsError != nil && *updated.IsError {
		t.Fatalf("basename rewrite refused: %+v", updated.StructuredContent)
	}
	record, found, err := backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", "bot-basename-pin")
	if err != nil || !found || record.Revision != 1 || len(record.Policy.Rules) != 1 || record.Policy.Rules[0].Executable != nodePath {
		t.Fatalf("stored canonical executable after basename rewrite = %+v found=%v err=%v", record, found, err)
	}

	// An ambiguous basename is refused with the typed reason and no path leaks.
	ambiguousRoot := canonicalOwnerToolRoot(t)
	writeOwnerToolExecutable(t, ambiguousRoot, "git")
	writeOwnerToolExecutable(t, root, "git")
	backend.setHostExecPolicy([]string{root, ambiguousRoot}, nil, broker)
	refused, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Ambiguous Pin","botId":"bot-ambiguous-pin","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"deny","rules":[{"mode":"allow","name":"git","executable":"git"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if refused.IsError == nil || !*refused.IsError {
		t.Fatalf("ambiguous basename accepted: %+v", refused.StructuredContent)
	}
	problem := decodeOwnerError(t, refused.StructuredContent)
	if problem["code"] != toolsurface.CodeInvalidArguments || problem["reason"] != "executable_ambiguous" {
		t.Fatalf("ambiguous refusal = %+v, want invalid_arguments reason executable_ambiguous", problem)
	}
	rawProblem, _ := json.Marshal(problem)
	if strings.Contains(string(rawProblem), root) || strings.Contains(string(rawProblem), ambiguousRoot) {
		t.Fatalf("ambiguous OwnerBot refusal leaked a host path: %s", rawProblem)
	}
	if _, err := backend.store.GetBot(ctx, tenant, "bot-ambiguous-pin"); err == nil {
		t.Fatal("refused ambiguous create left a Bot row")
	}

	// A validation refusal naming an outside absolute path projects it to the
	// basename in the model-facing body and the refusal audit row.
	outsideRoot := canonicalOwnerToolRoot(t)
	outsidePath := writeOwnerToolExecutable(t, outsideRoot, "outside-node")
	backend.setHostExecPolicy([]string{root}, nil, broker)
	outsideRefused, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Outside Pin","botId":"bot-outside-pin","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"deny","rules":[{"mode":"allow","name":"outside-node","executable":"`+outsidePath+`"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if outsideRefused.IsError == nil || !*outsideRefused.IsError {
		t.Fatalf("outside absolute pin accepted: %+v", outsideRefused.StructuredContent)
	}
	outsideProblem := decodeOwnerError(t, outsideRefused.StructuredContent)
	if outsideProblem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("outside pin refusal = %+v", outsideProblem)
	}
	rawOutside, _ := json.Marshal(outsideProblem)
	if strings.Contains(string(rawOutside), outsideRoot) || strings.Contains(string(rawOutside), outsidePath) {
		t.Fatalf("OwnerBot validation refusal leaked the absolute host path: %s", rawOutside)
	}
	events, err := backend.store.ListAuthEvents(ctx, tenant, store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 0)
	if err != nil {
		t.Fatal(err)
	}
	auditedOutside := false
	for _, event := range events {
		if event.Detail["bot_id"] == "bot-outside-pin" && event.Result == store.AuthResultRefused {
			auditedOutside = true
			rawEvent, _ := json.Marshal(event.Detail)
			if strings.Contains(string(rawEvent), outsideRoot) || strings.Contains(string(rawEvent), outsidePath) {
				t.Fatalf("OwnerBot validation audit leaked the absolute host path: %s", rawEvent)
			}
		}
	}
	if !auditedOutside {
		t.Fatalf("outside pin refusal not audited: %+v", events)
	}
}

// TestOwnerToolHostExecLegacyDecisionProjected pins issue #688 finding 2 on the
// OwnerBot refusal body: a legacy pending row whose stored prompt carries an
// absolute host path is projected to basenames when re-addressed.
func TestOwnerToolHostExecLegacyDecisionProjected(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	root := canonicalOwnerToolRoot(t)
	nodePath := writeOwnerToolExecutable(t, root, "node")
	writeOwnerToolExecutable(t, root, "vite")
	storeSeam := harnessext.NewMemoryDecisionStore()
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  storeSeam,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	t.Cleanup(broker.Close)
	backend.setHostExecPolicy([]string{root}, nil, broker)

	// Create a narrowing bot policy (default deny + allow node pinned) so
	// removing the rules is a loosening that opens a consent question.
	botID := createBotForTest(t, backend, ctx,
		`{"name":"Legacy Prompt Bot","botId":"bot-legacy-prompt","tools":["read"],"permissions":["file.read"],"hostExec":{"default":"deny","rules":[{"mode":"allow","name":"node","executable":"`+nodePath+`"}]}}`)
	record, found, err := backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", botID)
	if err != nil || !found {
		t.Fatalf("read bot policy: found=%v err=%v", found, err)
	}
	// Derive the consent request the same way prepareHostExecPolicy does and
	// seed a legacy row for it with an absolute path in the stored prompt. The
	// caller identity is the session principal the tool resolves, not an
	// arbitrary account row.
	scope, _ := agentcore.ToolRunScopeFromContext(ctx)
	sessionID, err := uuid.Parse(scope.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := backend.bridge.SessionPrincipal(ctx, tenant, sessionID)
	if err != nil {
		t.Fatalf("resolve session principal: %v", err)
	}
	ownerID := principal.AccountID
	pinned := execpolicy.Policy{Default: execpolicy.ModeDeny, Rules: []execpolicy.Rule{
		{Mode: execpolicy.ModeAllow, Name: "node", Executable: nodePath},
	}}
	_ = pinned
	candidate := access.PermissionPolicy{
		ID: uuid.New(), TenantID: tenant, Kind: store.PermissionPolicyKindShellHostExec,
		Subject:   access.PolicySubject{Kind: execpolicy.SubjectBot, ID: botID},
		Default:   execpolicy.ModeAllow,
		CreatedBy: ownerID, UpdatedBy: ownerID,
	}
	normalized, err := access.ValidatePermissionPolicy(candidate, access.PolicyValidationOptions{
		CheckExecutable: func(int, string) (string, error) { return nodePath, nil },
	})
	if err != nil {
		t.Fatalf("validate candidate: %v", err)
	}
	req := policyconsent.Request{
		TenantID: tenant, Action: policyconsent.ActionBotUpdate,
		CallerAccountID: ownerID, CallerBotID: principal.BotID,
		Kind: store.PermissionPolicyKindShellHostExec, Subject: normalized.Subject,
		Candidate: &normalized, PolicyID: record.ID, BeforeRevision: record.Revision,
		RequestID: "owner-legacy-prompt-1",
	}
	derived, err := policyconsent.DeriveRequestID(req)
	if err != nil {
		t.Fatal(err)
	}
	session := policyconsent.Session(tenant)
	decisionID := harnessext.DecisionIDFor(tenant, session, derived)
	if err := storeSeam.Create(context.Background(), harnessext.DecisionRow{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, RequestID: derived,
		Kind:      policyconsent.Kind,
		Prompt:    "Approve widening? legacy prompt with executable=" + nodePath,
		Options:   []harnessext.DecisionOption{{ID: policyconsent.AllowOption, Label: "Allow"}, {ID: policyconsent.DenyOption, Label: "Deny"}},
		Status:    harnessext.DecisionOpen,
		CreatedAt: time.Now().UTC(), Deadline: time.Now().UTC().Add(5 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	refused, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[],"requestId":"owner-legacy-prompt-1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if refused.IsError == nil || !*refused.IsError {
		t.Fatalf("loosening accepted without consent: %+v", refused.StructuredContent)
	}
	problem := decodeOwnerError(t, refused.StructuredContent)
	if problem["code"] != "policy_not_approved" || problem["consentRequired"] != true || problem["decisionId"] != decisionID.String() {
		t.Fatalf("legacy prompt refusal = %+v", problem)
	}
	rawProblem, _ := json.Marshal(problem)
	if strings.Contains(string(rawProblem), root) || strings.Contains(string(rawProblem), nodePath) {
		t.Fatalf("OwnerBot refusal body leaked the absolute host path: %s", rawProblem)
	}
	decision, _ := problem["decision"].(map[string]any)
	if prompt, _ := decision["prompt"].(string); !strings.Contains(prompt, "executable=node") {
		t.Fatalf("OwnerBot refusal did not project the legacy prompt: %q", prompt)
	}
}

// TestOwnerToolHostExecNestedDisplaySelector pins the root-relative display
// selector in the OwnerBot hostExec view for a nested binary ("sub/tool") and
// its round-trip through the backend's selector resolver (never an absolute
// path or root name).
func TestOwnerToolHostExecNestedDisplaySelector(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	backend, ctx, tenant, _ := ownerToolTestBackendSQLite(t)
	root := canonicalOwnerToolRoot(t)
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	toolPath := writeOwnerToolExecutable(t, sub, "tool")
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(broker.Close)
	backend.setHostExecPolicy([]string{root}, nil, broker)

	ownerID := backendAdminID(t, backend, tenant)
	record, _, err := backend.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: tenant, SubjectKind: store.PermissionPolicySubjectBot, SubjectID: "bot-nested-owner",
		Kind: store.PermissionPolicyKindShellHostExec,
		Policy: execpolicy.Policy{Default: execpolicy.ModeDeny, Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeAllow, Name: "tool", Executable: toolPath},
		}},
		CreatedBy: ownerID, UpdatedBy: ownerID,
	})
	if err != nil {
		t.Fatal(err)
	}
	state := backend.hostExecState(&ownerHostExecOutcome{Policy: &record, Created: true})
	rawState, _ := json.Marshal(state)
	if strings.Contains(string(rawState), root) {
		t.Fatalf("OwnerBot hostExec view leaked the absolute root path: %s", rawState)
	}
	rules, _ := json.Marshal(state["rules"])
	var decoded []map[string]any
	if err := json.Unmarshal(rules, &decoded); err != nil || len(decoded) != 1 || decoded[0]["executable"] != "sub/tool" {
		t.Fatalf("OwnerBot hostExec view rules = %s, want executable sub/tool", rules)
	}
	// A direct-under-root binary still projects to the bare basename.
	nodePath := writeOwnerToolExecutable(t, root, "node")
	record.Policy.Rules = []execpolicy.Rule{{Mode: execpolicy.ModeAllow, Name: "node", Executable: nodePath}}
	state = backend.hostExecState(&ownerHostExecOutcome{Policy: &record, Created: true})
	rulesJSON, _ := json.Marshal(state["rules"])
	if !strings.Contains(string(rulesJSON), `"executable":"node"`) {
		t.Fatalf("OwnerBot direct view rules = %s, want executable node", rulesJSON)
	}
}
