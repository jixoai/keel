package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/demo"
	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/harnessext"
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
// task 3.3): omitted = no bot-scope row; a requested blacklist/whitelist is
// validated and audited; a policy wider than the caller's own effective policy
// is refused; update tightens directly and loosens only with operator consent.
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
	// Audit row names the actor, bot id and revision.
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

	// 5. Update tightening applies directly (caller can narrow below its own
	// denied-node chain: a deny rule is never wider than the caller).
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

	// 6. Update loosening: removing the denies widens the bot chain and is
	// refused without a consent handle (typed policy_not_approved).
	loosened, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[]}}`))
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
	// A self-minted consent handle is refused too.
	minted, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[],"consent":"`+uuid.NewString()+`"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if minted.IsError == nil || !*minted.IsError {
		t.Fatalf("self-minted consent accepted: %+v", minted.StructuredContent)
	}

	// 7. A human operator answers a real approval decision bound to this exact
	// update; the replay with the same requestId + consent applies it.
	record, _, _ = backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", botID)
	reasons, err := access.DescribeLoosening(ctx, &ownerPolicySource{store: backend.store},
		access.PolicyChain{TenantID: tenant, BotID: botID}, store.PermissionPolicyKindShellHostExec,
		access.PolicySubject{Kind: "bot", ID: botID}, &access.PermissionPolicy{
			ID: record.ID, TenantID: tenant, Kind: store.PermissionPolicyKindShellHostExec,
			Subject: access.PolicySubject{Kind: "bot", ID: botID}, Default: execpolicy.ModeAllow, Rules: nil,
		}, []string{"node", "git", "vite"})
	if err != nil || len(reasons) == 0 {
		t.Fatalf("expected loosening reasons, got %v err=%v", reasons, err)
	}
	// The owner tool's consent request uses the calling session's principal
	// chain; open and answer it via policyconsent with the same caller binding.
	ownerBot, err := backend.store.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	ownerProfile, err := backend.store.GetProfile(ctx, tenant, ownerBot.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	ownerAccount, err := backend.store.GetAccount(ctx, tenant, ownerProfile.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	_ = ownerAccount
	candidate := access.PermissionPolicy{
		ID: record.ID, TenantID: tenant, Kind: store.PermissionPolicyKindShellHostExec,
		Subject: access.PolicySubject{Kind: "bot", ID: botID}, Default: execpolicy.ModeAllow,
	}
	// The caller binding is the owner Bot principal (AccountID + BotID).
	scope, ok := agentcore.ToolRunScopeFromContext(ctx)
	if !ok {
		t.Fatal("owner tool test context has no run scope")
	}
	ownerPrincipal, err := backend.bridge.SessionPrincipal(ctx, tenant, uuid.MustParse(scope.SessionID))
	if err != nil {
		t.Fatal(err)
	}
	consentReq := policyconsent.Request{
		TenantID: tenant, Action: policyconsent.ActionBotUpdate,
		CallerAccountID: ownerPrincipal.AccountID, CallerBotID: ownerPrincipal.BotID,
		Kind: store.PermissionPolicyKindShellHostExec, Subject: access.PolicySubject{Kind: "bot", ID: botID},
		Candidate: &candidate, PolicyID: record.ID, BeforeRevision: record.Revision,
		RequestID: "owner-req-1", Reasons: reasons,
	}
	decision, err := policyconsent.Open(ctx, broker, consentReq)
	if err != nil {
		t.Fatalf("open consent: %v", err)
	}
	if _, _, err := broker.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID: tenant, SessionID: policyconsent.Session(tenant),
		DecisionID: uuid.MustParse(decision.DecisionID), OptionID: policyconsent.AllowOption,
		Actor: ownerPrincipal.AccountID.String(), ActorKind: auth.PrincipalHuman,
	}); err != nil {
		t.Fatalf("answer consent: %v", err)
	}
	approved, err := backend.Invoke(ctx, toolsurface.ActionUpdateBot, json.RawMessage(
		`{"botId":"`+botID+`","hostExec":{"default":"allow","rules":[],"requestId":"owner-req-1","consent":"`+decision.DecisionID+`"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if approved.IsError != nil && *approved.IsError {
		t.Fatalf("approved loosening refused: %+v", approved.StructuredContent)
	}
	if record, found, err := backend.store.GetPermissionPolicy(ctx, tenant, store.PermissionPolicyKindShellHostExec, "bot", botID); err != nil || !found || record.Revision != 3 || len(record.Policy.Rules) != 0 {
		t.Fatalf("approved row = %+v found=%v err=%v", record, found, err)
	}

	// 8. Escalation refused: caller's tenant scope denies node, so a child
	// policy allowing node is rejected; no live Bot remains.
	if _, _, err := backend.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: tenant, SubjectKind: "tenant", SubjectID: tenant.String(),
		Kind:      store.PermissionPolicyKindShellHostExec,
		Policy:    execpolicy.Policy{Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "node"}}},
		CreatedBy: backendAdminID(t, backend, tenant), UpdatedBy: backendAdminID(t, backend, tenant),
	}); err != nil {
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
	if escalatedBot, err := backend.store.GetBot(ctx, tenant, "bot-escalated"); err == nil && !escalatedBot.Archived {
		t.Fatalf("refused escalated create left a live bot: %+v", escalatedBot)
	}

}

func backendAdminID(t *testing.T, backend *ownerToolBackend, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	accounts, err := backend.store.ListAccounts(context.Background(), tenant, 10)
	if err != nil || len(accounts) == 0 {
		t.Fatalf("list accounts: %v", err)
	}
	return accounts[0].ID
}
