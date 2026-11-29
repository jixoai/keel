package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/toolsurface"
)

// ownerToolTestBackend seeds the Owner Bot and returns a backend plus a context
// whose run scope resolves to a live session owned by it. The bridge is the
// production authorizer/audit path, not a fake.
func ownerToolTestBackend(t *testing.T) (*ownerToolBackend, context.Context, uuid.UUID, string) {
	t.Helper()
	st := testStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-tool-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	cleanupAuthTenant(t, st, tenant)
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	model := botteam.ModelRef{ProviderID: "fixture", ModelID: "fixture-model"}
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, model,
		[]string{"bash", "read", "write", "edit", "owner"}, nil, nil); err != nil {
		t.Fatalf("seed owner bot: %v", err)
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

func TestOwnerToolCreatesBotAndTeam(t *testing.T) {
	backend, ctx, tenant, _ := ownerToolTestBackend(t)
	st := backend.store

	result, err := backend.Invoke(ctx, toolsurface.ActionCreateBot, json.RawMessage(
		`{"name":"Research Bot","instruction":"Research carefully.","permissions":["bot.read","session.read"],"tools":["read","write"]}`))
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
	wantPermissions := []string{"bot.read", "session.read"}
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
		`{"name":"Listed Bot","permissions":["bot.read"],"tools":["read"]}`)); err != nil {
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
