package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/store"
)

func ownerTestAdmin(t *testing.T, st *store.Store, tenant uuid.UUID) store.AccountRecord {
	t.Helper()
	account, err := st.CreateAccountAudited(context.Background(), store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "admin-" + tenant.String()[:8],
		DisplayName: "Deployment Owner", Kind: "human", IsSuperAdmin: true,
	}, uuid.Nil)
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	return account
}

func TestEnsureOwnerBotProvisionsIndependentTenantAdmin(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-bot-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	cleanupAuthTenant(t, st, tenant)
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	model := botteam.ModelRef{ProviderID: "fixture", ModelID: "fixture-model"}
	tools := []string{"read", "bash", "owner"}

	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, model, tools, nil, nil); err != nil {
		t.Fatalf("seed: %v", err)
	}
	bot, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatalf("owner bot: %v", err)
	}
	if bot.Name != ownerBotName {
		t.Fatalf("bot name = %q", bot.Name)
	}
	var storedModel botteam.ModelRef
	if err := json.Unmarshal(bot.DefaultModel, &storedModel); err != nil || storedModel != model {
		t.Fatalf("default model = %+v err=%v", storedModel, err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(bot.Harness, &harness); err != nil {
		t.Fatalf("harness: %v", err)
	}
	if len(harness.Tools) != 3 || harness.Tools[0] != "bash" || harness.Tools[1] != "owner" || harness.Tools[2] != "read" {
		t.Fatalf("tools = %v, want sorted snapshot including owner", harness.Tools)
	}
	if !containsString(harness.Context.Permissions, access.KeyBotCreate) ||
		!containsString(harness.Context.Permissions, access.KeyTeamBotManage) ||
		!containsString(harness.Context.Permissions, access.KeyPermissionManage) ||
		!containsString(harness.Context.Permissions, access.KeyShellExecPolicy) {
		t.Fatalf("permissions missing bot/team/permission management: %v", harness.Context.Permissions)
	}

	profile, err := st.GetProfile(ctx, tenant, bot.ProfileID)
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	account, err := st.GetAccount(ctx, tenant, profile.AccountID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if account.Kind != "bot" || account.IsSuperAdmin {
		t.Fatalf("owner account kind=%q super=%v, want independent bot", account.Kind, account.IsSuperAdmin)
	}
	if account.ID == admin.ID {
		t.Fatal("Owner Bot was bound to the human super-admin account")
	}

	groupID := access.BuiltinGroupID(tenant, "tenant-admin")
	members, err := st.ListPermissionGroupMembers(ctx, tenant, groupID, 0)
	if err != nil {
		t.Fatalf("members: %v", err)
	}
	if !containsAccount(members, account.ID) {
		t.Fatalf("owner account is not in tenant-admin: %+v", members)
	}

	// A second pass is a no-op: still one owner Bot, same account/profile.
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, model, tools, nil, nil); err != nil {
		t.Fatalf("second seed: %v", err)
	}
	again, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil || again.ProfileID != bot.ProfileID {
		t.Fatalf("second seed changed the bot: %+v err=%v", again, err)
	}
}

func TestEnsureOwnerBotReconcilesSeededHarness(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-bot-reconcile-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	cleanupAuthTenant(t, st, tenant)
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	model := botteam.ModelRef{ProviderID: "fixture", ModelID: "fixture-model"}
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, model, []string{"read"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	// The user's identity facts on the Owner Bot: the reconcile owns tools,
	// permissions and the default model only, so a snapshot change must keep
	// these. (Regression: the reconcile used to rebuild the row without them and
	// UpdateBot overwrites every content column.)
	seeded, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	seeded.DefaultReasoning = "high"
	seeded.Avatar = json.RawMessage(`{"kind":"text","text":"K","preset":0}`)
	seeded.MediaModels = json.RawMessage(`{"image":{"providerId":"imgprov","modelId":"img-1"}}`)
	if _, err := st.UpdateBot(ctx, seeded, false); err != nil {
		t.Fatalf("set owner bot identity facts: %v", err)
	}
	groupID := access.BuiltinGroupID(tenant, "tenant-admin")
	if err := st.RemovePermissionGroupMember(ctx, tenant, groupID, ownerBotAccountID(tenant)); err != nil {
		t.Fatal(err)
	}
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, model, []string{"read", "owner"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	members, err := st.ListPermissionGroupMembers(ctx, tenant, groupID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !containsAccount(members, ownerBotAccountID(tenant)) {
		t.Fatal("reconcile did not restore tenant-admin membership")
	}
	bot, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(bot.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	if !containsString(harness.Tools, "owner") || !containsString(harness.Tools, "read") {
		t.Fatalf("reconciled tools = %v, want read+owner", harness.Tools)
	}
	if bot.DefaultReasoning != "high" {
		t.Fatalf("reconcile cleared the owner bot reasoning level: %q", bot.DefaultReasoning)
	}
	if len(bot.Avatar) == 0 {
		t.Fatal("reconcile cleared the owner bot avatar")
	}
	// The retained avatar is the same document (PostgreSQL jsonb normalizes
	// whitespace and key order, so this compares by value).
	var retainedAvatar, wantAvatar botteam.Avatar
	if err := json.Unmarshal(bot.Avatar, &retainedAvatar); err != nil {
		t.Fatalf("retained avatar is not decodable: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"kind":"text","text":"K","preset":0}`), &wantAvatar); err != nil {
		t.Fatal(err)
	}
	if retainedAvatar.Kind != wantAvatar.Kind || retainedAvatar.Text != wantAvatar.Text ||
		retainedAvatar.Preset == nil || *retainedAvatar.Preset != 0 {
		t.Fatalf("reconcile changed the avatar document: %s", bot.Avatar)
	}
	var retainedMedia botteam.MediaModels
	if err := json.Unmarshal(bot.MediaModels, &retainedMedia); err != nil {
		t.Fatalf("retained media is not decodable: %v", err)
	}
	if retainedMedia.Image.ProviderID != "imgprov" || retainedMedia.Image.ModelID != "img-1" {
		t.Fatalf("reconcile cleared the owner bot media reference: %s", bot.MediaModels)
	}
}

// TestEnsureOwnerBotReconcilePreservesMediaSQLite is the SQLite twin of the
// media assertion above: the reconcile record construction is backend-neutral,
// but the document write is not, so both stores must prove the reference
// survives a snapshot change.
func TestEnsureOwnerBotReconcilePreservesMediaSQLite(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "owner-bot.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "owner-bot-sqlite-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	model := botteam.ModelRef{ProviderID: "fixture", ModelID: "fixture-model"}
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, model, []string{"read"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	seeded, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	seeded.DefaultReasoning = "high"
	seeded.Avatar = json.RawMessage(`{"kind":"text","text":"K","preset":0}`)
	seeded.MediaModels = json.RawMessage(`{"video":{"providerId":"vidprov","modelId":"vid-1"}}`)
	if _, err := st.UpdateBot(ctx, seeded, false); err != nil {
		t.Fatalf("set owner bot facts: %v", err)
	}
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, model, []string{"read", "owner"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	bot, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	var media botteam.MediaModels
	if err := json.Unmarshal(bot.MediaModels, &media); err != nil {
		t.Fatalf("retained media is not decodable: %v", err)
	}
	if media.Video.ProviderID != "vidprov" || media.Video.ModelID != "vid-1" {
		t.Fatalf("reconcile cleared the owner bot media reference: %s", bot.MediaModels)
	}
	if bot.DefaultReasoning != "high" || len(bot.Avatar) == 0 {
		t.Fatalf("reconcile cleared identity facts: reasoning=%q avatar=%s", bot.DefaultReasoning, bot.Avatar)
	}
}

// TestEnsureOwnerBotExcludesCUToolsAndEnforcesTextBaseline pins the two facts
// the CU workspace depends on: the seeded Owner Bot never inherits the
// computer-use execution tools, and a seeded row reconciled from an older
// assembly converges back to modelKind=text. A nil tools snapshot must still
// strip CU tools that an earlier assembly stored.
func TestEnsureOwnerBotExcludesCUToolsAndEnforcesTextBaseline(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "owner-bot-cu.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "owner-bot-cu-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	model := botteam.ModelRef{ProviderID: "fixture", ModelID: "fixture-model"}
	tools := []string{
		"read", "owner",
		"keel_computer-use_computer_use",
		"keel_computer-use_computer_capabilities",
		"computer_use",
		"computer_status",
		"vision_ground",
	}
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, model, tools, nil, nil); err != nil {
		t.Fatalf("seed: %v", err)
	}
	bot, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	if bot.ModelKind != string(botteam.ModelKindText) {
		t.Fatalf("seeded model kind = %q, want text", bot.ModelKind)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(bot.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	if len(harness.Tools) != 2 || harness.Tools[0] != "owner" || harness.Tools[1] != "read" {
		t.Fatalf("seeded tools = %v, want owner+read only", harness.Tools)
	}
	// Simulate a row seeded by an older assembly that kept the CU tools and a
	// non-text model kind.
	bot.ModelKind = "realtime"
	legacyHarness := botteam.Harness{
		Tools:   append(append([]string(nil), harness.Tools...), "keel_computer-use_computer_use"),
		Context: harness.Context,
	}
	encoded, err := json.Marshal(legacyHarness)
	if err != nil {
		t.Fatal(err)
	}
	bot.Harness = encoded
	if _, err := st.UpdateBot(ctx, bot, false); err != nil {
		t.Fatalf("write legacy owner bot: %v", err)
	}
	// A nil snapshot is the "assembly unavailable" case: the reconcile must
	// still remove CU tools and restore the text baseline without wiping the
	// remaining tools.
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, model, nil, nil, nil); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	reconciled, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	if reconciled.ModelKind != string(botteam.ModelKindText) {
		t.Fatalf("reconciled model kind = %q, want text", reconciled.ModelKind)
	}
	if err := json.Unmarshal(reconciled.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	for _, tool := range harness.Tools {
		if isOwnerBotCUTool(tool) {
			t.Fatalf("reconciled harness kept CU tool %q: %v", tool, harness.Tools)
		}
	}
	if !containsString(harness.Tools, "owner") || !containsString(harness.Tools, "read") {
		t.Fatalf("reconcile wiped non-CU tools: %v", harness.Tools)
	}
}

func TestOwnerBotCUToolFilterCoversPublishedAndBareNames(t *testing.T) {
	cases := map[string]bool{
		"keel_computer-use_computer_use":          true,
		"keel_computer-use_computer_capabilities": true,
		"keel.computer-use_computer_use":          true,
		"computer_use":                            true,
		"computer_status":                         true,
		"vision_ground":                           true,
		"read":                                    false,
		"owner":                                   false,
		"computer":                                false,
		"vision_grounding":                        false,
	}
	for name, want := range cases {
		if got := isOwnerBotCUTool(name); got != want {
			t.Fatalf("isOwnerBotCUTool(%q) = %v, want %v", name, got, want)
		}
	}
	filtered := withoutOwnerBotCUTools([]string{"read", "computer_use", "owner", "vision_ground"})
	if len(filtered) != 2 || filtered[0] != "read" || filtered[1] != "owner" {
		t.Fatalf("filtered = %v, want [read owner]", filtered)
	}
}

func TestEnsureOwnerBotReconcilesAPartialRole(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-bot-partial-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	cleanupAuthTenant(t, st, tenant)
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	if _, err := st.CreateRole(ctx, store.RoleRecord{
		TenantID: tenant, ID: ownerBotRoleID(tenant), Name: "stale", Instruction: "stale",
	}); err != nil {
		t.Fatal(err)
	}
	model := botteam.ModelRef{ProviderID: "fixture", ModelID: "fixture-model"}
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, model, []string{"read"}, nil, nil); err != nil {
		t.Fatalf("seed over partial role: %v", err)
	}
	role, err := st.GetRole(ctx, tenant, ownerBotRoleID(tenant))
	if err != nil {
		t.Fatal(err)
	}
	if role.Name != ownerBotRoleName || role.Instruction != ownerBotRoleInstruction {
		t.Fatalf("partial role was not reconciled: %+v", role)
	}
	if _, err := st.GetBot(ctx, tenant, ownerBotID); err != nil {
		t.Fatalf("owner bot missing after partial role repair: %v", err)
	}
}

func TestEnsureOwnerBotDefersWithoutDefaultModel(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-bot-no-model-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	cleanupAuthTenant(t, st, tenant)
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	err := ensureOwnerBot(ctx, st, tenant, admin.ID, botteam.ModelRef{}, nil, nil, nil)
	if !errors.Is(err, errOwnerBotNoModel) {
		t.Fatalf("seed err = %v, want errOwnerBotNoModel", err)
	}
	if _, err := st.GetBot(ctx, tenant, ownerBotID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("owner bot exists without a model: %v", err)
	}
}

func TestEnsureOwnerBotNeverOverwritesAnExistingOwner(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-bot-existing-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	cleanupAuthTenant(t, st, tenant)
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Custom"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: admin.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	custom, err := st.CreateBotWithOwner(ctx, store.BotRecord{
		TenantID: tenant, ID: ownerBotID, Name: "Operator-owned bot",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness:      json.RawMessage(`{"tools":[]}`),
	}, admin.ID, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, botteam.ModelRef{ProviderID: "p", ModelID: "m"}, []string{"read"}, nil, nil); err != nil {
		t.Fatalf("seed: %v", err)
	}
	got, err := st.GetBot(ctx, tenant, custom.ID)
	if err != nil || got.Name != "Operator-owned bot" || got.ProfileID != profile.ID {
		t.Fatalf("existing owner bot was overwritten: %+v err=%v", got, err)
	}
}

func TestOwnerBotModelSelectionRequiresACompleteDefault(t *testing.T) {
	cases := []struct {
		name      string
		selection modelcfg.Selection
		want      botteam.ModelRef
		ok        bool
	}{
		{name: "empty", selection: modelcfg.Selection{}},
		{name: "provider only", selection: modelcfg.Selection{ProviderID: "p"}},
		{name: "model only", selection: modelcfg.Selection{ModelID: "m"}},
		{name: "complete", selection: modelcfg.Selection{ProviderID: "p", ModelID: "m"},
			want: botteam.ModelRef{ProviderID: "p", ModelID: "m"}, ok: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, ok := ownerBotModelFromSelection(test.selection)
			if ok != test.ok || got != test.want {
				t.Fatalf("selection = %+v ok=%v, want %+v ok=%v", got, ok, test.want, test.ok)
			}
		})
	}
	// A nil runtime is the boot-before-assembly case: there is no default.
	if _, ok := ownerBotModelFromRuntime(nil); ok {
		t.Fatal("a nil runtime produced a model")
	}
}

func TestSeedOwnerBotForBootDefersWithoutRuntime(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-boot-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	cleanupAuthTenant(t, st, tenant)
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	// No runtime means no default model. A required-auth deployment must leave
	// the identity untouched and stay silent (a nil logger is the default logger).
	seedOwnerBotForBoot(ctx, st, tenant, admin.ID, nil, nil, nil, false)
	if _, err := st.GetBot(ctx, tenant, ownerBotID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("owner bot exists without a default model: %v", err)
	}
}

func TestSeedOwnerBotForBootSeedsLocalZeroConfig(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-boot-local-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	cleanupAuthTenant(t, st, tenant)
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)

	seedOwnerBotForBoot(ctx, st, tenant, admin.ID, nil, nil, nil, true)
	bot, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatalf("local zero-config owner bot: %v", err)
	}
	var model botteam.ModelRef
	if err := json.Unmarshal(bot.DefaultModel, &model); err != nil {
		t.Fatal(err)
	}
	if model.ProviderID != "fake" || model.ModelID != "fake" {
		t.Fatalf("owner bot model = %+v; want fake/fake", model)
	}

	// A later complete default model replaces the placeholder through the
	// normal reconcile path.
	if err := ensureOwnerBot(ctx, st, tenant, admin.ID, botteam.ModelRef{ProviderID: "real", ModelID: "model-1"}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	bot, err = st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(bot.DefaultModel, &model); err != nil {
		t.Fatal(err)
	}
	if model.ProviderID != "real" || model.ModelID != "model-1" {
		t.Fatalf("owner bot model after reconcile = %+v; want real/model-1", model)
	}
}

func TestFirstSuperAdminAccount(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-bot-admin-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	cleanupAuthTenant(t, st, tenant)
	first := ownerTestAdmin(t, st, tenant)
	second, err := st.CreateAccountAudited(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "admin2-" + tenant.String()[:8],
		DisplayName: "Second", Kind: "human", IsSuperAdmin: true,
	}, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := firstSuperAdminAccount(ctx, st, tenant)
	if err != nil || !found {
		t.Fatalf("first super admin: found=%v err=%v", found, err)
	}
	if got.ID != first.ID {
		t.Fatalf("first super admin = %s, want %s (second=%s)", got.ID, first.ID, second.ID)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsAccount(members []store.PermissionGroupMemberRecord, want uuid.UUID) bool {
	for _, member := range members {
		if member.AccountID == want {
			return true
		}
	}
	return false
}

// TestOwnerTenantPermissionsIncludesShellExecPolicy pins that the OwnerBot seed
// picks up shell.exec.policy automatically (it enumerates every tenant-scope
// registry key; keel-bash-host-exec #621). Pure test, no database needed.
func TestOwnerTenantPermissionsIncludesShellExecPolicy(t *testing.T) {
	permissions := ownerTenantPermissions()
	if !containsString(permissions, access.KeyShellExecPolicy) {
		t.Fatalf("ownerTenantPermissions missing %q", access.KeyShellExecPolicy)
	}
	if !containsString(permissions, access.KeyShellExec) {
		t.Fatalf("ownerTenantPermissions missing %q", access.KeyShellExec)
	}
}

// TestPermissionPolicyStoreRejectsTypedNil pins the review P2: a disabled
// identity module must leave the PermissionPolicies seam nil (interface nil),
// not a typed-nil *store.Store that would pass readiness and panic on use.
func TestPermissionPolicyStoreRejectsTypedNil(t *testing.T) {
	if seam := permissionPolicyStore(nil); seam != nil {
		t.Fatalf("permissionPolicyStore(nil) returned a non-nil interface %#v", seam)
	}
	st := &store.Store{}
	if seam := permissionPolicyStore(st); seam == nil {
		t.Fatal("permissionPolicyStore(non-nil) returned nil")
	}
}
