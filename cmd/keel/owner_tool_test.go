package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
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
		`{"botId":"`+botA+`","permissions":["file.write"]}`))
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
