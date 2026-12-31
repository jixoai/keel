// Owner Bot provisioning (change owner-bot-bootstrap).
//
// A fresh deployment has a super admin but no Bot: creating any Bot needs a
// Role, Profile and Bot Account first. This file seeds that chain once, using
// only the ordinary store APIs a human admin would use. The Bot is independent
// of the human super-admin account and receives every tenant-scope permission
// and every tool the current assembly serves; it never receives the
// deployment-level super-admin flag.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/servicehost"
	"github.com/jixoai/keel/internal/store"
)

const (
	// ownerBotID names the seeded Owner Bot. It is the same handle the device
	// root owner fallback uses; store.OwnerBotID is the one source.
	ownerBotID              = store.OwnerBotID
	ownerBotName            = "Owner Bot"
	ownerBotAccountUsername = "owner-bot"
	ownerBotRoleName        = "Owner"
	ownerBotRoleInstruction = "You are the tenant owner's standing agent. You can operate the whole Keel product: load the built-in skill `keel-overview` first (skills tool: view), then load `keel-settings`, `keel-cli`, `keel-models`, `keel-bots-teams`, `keel-skills`, `keel-access-sandbox` or `keel-board-sessions` when the task matches. Create and manage Bots, TeamBots and permission groups through the same APIs a human admin uses; the `owner` tool is your model-facing path to create_bot/create_team/update_bot and list the roster, including changing your own configuration (update_bot botId=owner with providerId+modelId, instruction, tools or the full permissions set). Read before you write, keep the previous value for rollback, and stop and ask when a permission is missing; never bypass the permission model."
)

// ownerBotNamespace is the fixed namespace for the deterministic identity ids.
// The same tenant always resolves to the same account/role/profile ids, so a
// retry after a partial seed converges instead of creating a second Owner Bot.
var ownerBotNamespace = uuid.MustParse("b1f6c9d2-7a4e-5c3b-8d10-2e6f4a9c1b77")

// errOwnerBotNoModel means the deployment has no complete default selection.
// It is not a boot failure: without a model no Bot can run, so the seed waits
// for a later boot after the operator configures one.
var errOwnerBotNoModel = errors.New("owner bot seed: no complete default model")

func ownerBotAccountID(tenantID uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(ownerBotNamespace, []byte(tenantID.String()+"/owner-bot/account"))
}

func ownerBotRoleID(tenantID uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(ownerBotNamespace, []byte(tenantID.String()+"/owner-bot/role"))
}

func ownerBotProfileID(tenantID uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(ownerBotNamespace, []byte(tenantID.String()+"/owner-bot/profile"))
}

// ownerTenantPermissions is the Owner Bot's account/Harness authority: every
// registry key that is valid at tenant scope. The built-in tenant-admin group
// carries the same grants; the Harness list is the Bot's narrowing, not a
// second grant source.
func ownerTenantPermissions() []string {
	specs := access.All()
	out := make([]string, 0, len(specs))
	for _, spec := range specs {
		if spec.AllowsScope(access.ScopeTenant) {
			out = append(out, spec.Key)
		}
	}
	sort.Strings(out)
	return out
}

// ownerBotModelFromRuntime returns the deployment's complete default
// selection. Only the configured default qualifies: a deployment with no
// models document, an incomplete default, or a merely selectable catalogue
// entry is not runnable by default, so the seed defers. This keeps the Owner
// Bot's stored model identical to what the next run would resolve and avoids
// baking the zero-config fake model into a durable identity.
func ownerBotModelFromRuntime(rt *servicehost.Runtime) (botteam.ModelRef, bool) {
	if rt == nil {
		return botteam.ModelRef{}, false
	}
	models := rt.Models()
	if models == nil {
		return botteam.ModelRef{}, false
	}
	return ownerBotModelFromSelection(models.DefaultSelection())
}

// ownerBotModelFromSelection is the pure half of the model check: only a
// selection naming both a provider and a model is complete. A selectable
// catalogue entry is not a default, and the zero-config fake model is not a
// durable identity.
func ownerBotModelFromSelection(selection modelcfg.Selection) (botteam.ModelRef, bool) {
	providerID := strings.TrimSpace(selection.ProviderID)
	modelID := strings.TrimSpace(selection.ModelID)
	if providerID == "" || modelID == "" {
		return botteam.ModelRef{}, false
	}
	return botteam.ModelRef{ProviderID: providerID, ModelID: modelID}, true
}

// ownerBotTools snapshots the model-facing tool names of the current assembly.
// The Harness is a whitelist; an empty registry is allowed and yields a Bot
// with no tools, which is the honest representation of an assembly with none.
// This is the raw assembly snapshot: seeded Owner Bot persistence filters the
// CU execution surface, while the owner tool validates requested Bot tools
// against the full served set (captains and members may use CU tools).
func ownerBotTools(rt *servicehost.Runtime) []string {
	if rt == nil {
		return nil
	}
	assembly := rt.Assembly()
	if assembly == nil || assembly.Tools() == nil {
		return nil
	}
	tools := assembly.Tools().List()
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		if tool == nil {
			continue
		}
		names = append(names, tool.Name())
	}
	return normalizeOwnerBotTools(names)
}

// ownerBotCUToolPrefixes are the computer-use tool spellings the Owner Bot must
// never inherit. Installing keel.computer-use publishes its tools as
// keel_computer-use_<local>; the bare local names are covered too so a
// differently-namespaced assembly cannot smuggle execution authority into the
// configuration baseline.
var ownerBotCUToolPrefixes = []string{
	"keel_computer-use_",
	"keel.computer-use_",
	"computer_",
}

// ownerBotScreenToolNames are non-computer-use tools that read the screen. The
// Owner Bot configures the workspace; it never observes the screen, even
// through the vision grounding tool. Keep the match exact so a future tool with
// a similar name is a deliberate addition here, not an accidental grant.
var ownerBotScreenToolNames = map[string]bool{
	"vision_ground": true,
}

// isOwnerBotCUTool reports whether a tool name belongs to the CU execution or
// screen-observation surface. The Owner Bot configures the workspace; it never
// observes the screen or sends input.
func isOwnerBotCUTool(name string) bool {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if normalized == "" {
		return false
	}
	if ownerBotScreenToolNames[normalized] {
		return true
	}
	if normalized == "keel.computer-use" {
		return true
	}
	for _, prefix := range ownerBotCUToolPrefixes {
		if strings.HasPrefix(normalized, prefix) {
			return true
		}
	}
	return false
}

// withoutOwnerBotCUTools drops CU execution tools from a Harness snapshot. It
// keeps order and duplicates so normalizeOwnerBotTools stays the single
// canonicalizer.
func withoutOwnerBotCUTools(tools []string) []string {
	if len(tools) == 0 {
		return tools
	}
	kept := make([]string, 0, len(tools))
	for _, tool := range tools {
		if isOwnerBotCUTool(tool) {
			continue
		}
		kept = append(kept, tool)
	}
	return kept
}

func normalizeOwnerBotTools(tools []string) []string {
	seen := make(map[string]bool, len(tools))
	names := make([]string, 0, len(tools))
	for _, raw := range tools {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ensureOwnerBot provisions the Owner Bot idempotently. actorAccountID is the
// human super admin completing bootstrap / the built-in local admin. The Owner
// Bot account belongs to the Bot, not to that human account.
func ensureOwnerBot(
	ctx context.Context,
	st *store.Store,
	tenantID, actorAccountID uuid.UUID,
	model botteam.ModelRef,
	tools []string,
	bridge *accesswire.Bridge,
	log *slog.Logger,
) error {
	if st == nil {
		return errors.New("owner bot seed: store is required")
	}
	if tenantID == uuid.Nil || actorAccountID == uuid.Nil {
		return errors.New("owner bot seed: tenant and admin account are required")
	}
	if !model.Complete() {
		return errOwnerBotNoModel
	}
	if log == nil {
		log = slog.Default()
	}

	// An existing `owner` Bot is authoritative. A Bot the operator created or
	// rebind-ed under that handle is left untouched. If it is the deterministic
	// seed this change created, its Harness snapshot is reconciled so an
	// in-place upgrade gains the current tools/permissions and a previously
	// deferred or fake model can recover.
	existing, err := st.GetBot(ctx, tenantID, ownerBotID)
	if err == nil {
		return reconcileSeededOwnerBot(ctx, st, tenantID, actorAccountID, existing, model, tools, log)
	}
	if !errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("owner bot seed: read existing bot: %w", err)
	}

	accountID := ownerBotAccountID(tenantID)
	roleID := ownerBotRoleID(tenantID)
	profileID := ownerBotProfileID(tenantID)

	account, err := st.GetAccount(ctx, tenantID, accountID)
	if errors.Is(err, store.ErrNotFound) {
		if existing, lookupErr := st.GetAccountByUsername(ctx, tenantID, ownerBotAccountUsername); lookupErr == nil && existing.ID != accountID {
			return fmt.Errorf("owner bot seed: username %q belongs to another account", ownerBotAccountUsername)
		} else if lookupErr != nil && !errors.Is(lookupErr, store.ErrNotFound) {
			return fmt.Errorf("owner bot seed: read account name: %w", lookupErr)
		}
		account, err = st.CreateAccountAudited(ctx, store.AccountRecord{
			TenantID: tenantID, ID: accountID, Username: ownerBotAccountUsername,
			DisplayName: ownerBotName, Kind: "bot",
		}, actorAccountID)
	}
	if err != nil {
		return fmt.Errorf("owner bot seed: account: %w", err)
	}
	if account.Kind != "bot" || account.IsSuperAdmin {
		return fmt.Errorf("owner bot seed: deterministic account %s is not an independent bot account", accountID)
	}

	role, err := st.GetRole(ctx, tenantID, roleID)
	if errors.Is(err, store.ErrNotFound) {
		role, err = st.CreateRole(ctx, store.RoleRecord{
			TenantID: tenantID, ID: roleID, Name: ownerBotRoleName,
			Instruction: ownerBotRoleInstruction,
		})
	}
	if err != nil {
		return fmt.Errorf("owner bot seed: role: %w", err)
	}
	if role.Name != ownerBotRoleName || role.Instruction != ownerBotRoleInstruction {
		// A partial seed may have created the deterministic Role before this
		// change's instruction landed. The Role belongs to the reserved seed,
		// so reconcile it instead of failing every later boot forever.
		role, err = st.UpdateRole(ctx, store.RoleRecord{
			TenantID: tenantID, ID: roleID, Name: ownerBotRoleName,
			Instruction: ownerBotRoleInstruction,
		})
		if err != nil {
			return fmt.Errorf("owner bot seed: reconcile role: %w", err)
		}
	}

	profile, err := st.GetProfile(ctx, tenantID, profileID)
	if errors.Is(err, store.ErrNotFound) {
		profile, err = st.CreateProfile(ctx, store.ProfileRecord{
			TenantID: tenantID, ID: profileID, AccountID: accountID, RoleID: role.ID,
		})
	}
	if err != nil {
		return fmt.Errorf("owner bot seed: profile: %w", err)
	}
	if profile.AccountID != accountID || profile.RoleID != role.ID {
		return fmt.Errorf("owner bot seed: deterministic profile %s is bound to another account or role", profileID)
	}

	groupID := access.BuiltinGroupID(tenantID, "tenant-admin")
	if _, err := st.GetPermissionGroup(ctx, tenantID, groupID); err != nil {
		return fmt.Errorf("owner bot seed: tenant-admin group is not seeded: %w", err)
	}
	if _, err := st.AddPermissionGroupMember(ctx, tenantID, groupID, accountID, actorAccountID); err != nil {
		return fmt.Errorf("owner bot seed: tenant-admin membership: %w", err)
	}

	permissions := ownerTenantPermissions()
	// The Owner Bot is a configuration identity, never a CU executor. The
	// snapshot is filtered even when the plugin is installed.
	tools = normalizeOwnerBotTools(withoutOwnerBotCUTools(tools))
	harness := botteam.Harness{
		Tools: tools,
		Context: botteam.HarnessContext{
			Instruction: ownerBotRoleInstruction,
			Permissions: permissions,
		},
	}
	domain := botteam.Bot{
		ID: ownerBotID, Name: ownerBotName, ProfileID: profileID,
		ModelKind: botteam.ModelKindText, DefaultModel: model, Harness: harness,
	}
	if err := domain.Validate(); err != nil {
		return fmt.Errorf("owner bot seed: invalid bot: %w", err)
	}
	modelJSON, err := json.Marshal(model)
	if err != nil {
		return fmt.Errorf("owner bot seed: encode default model: %w", err)
	}
	harnessJSON, err := json.Marshal(harness)
	if err != nil {
		return fmt.Errorf("owner bot seed: encode harness: %w", err)
	}
	if _, err := st.CreateBotWithOwner(ctx, store.BotRecord{
		TenantID: tenantID, ID: ownerBotID, Name: ownerBotName,
		ProfileID: profileID, ModelKind: string(botteam.ModelKindText),
		DefaultModel: modelJSON, Harness: harnessJSON,
	}, accountID, actorAccountID); err != nil {
		return fmt.Errorf("owner bot seed: create bot: %w", err)
	}
	if bridge != nil {
		admin := access.Principal{TenantID: tenantID, AccountID: actorAccountID, IsSuperAdmin: true}
		if err := bridge.AuditSuperAdmin(ctx, admin, "bot.create", map[string]any{
			"bot_id": ownerBotID, "account_id": accountID.String(), "source": "owner-bot-bootstrap",
		}); err != nil {
			log.Warn("owner bot seed: audit failed", "err", err)
		}
	}
	log.Info("owner bot provisioned", "bot", ownerBotID, "account", accountID.String(),
		"profile", profileID.String(), "group", groupID.String(), "tools", len(tools), "permissions", len(permissions))
	return nil
}

// reconcileSeededOwnerBot refreshes the Harness snapshot of the Bot this seed
// created. It never touches an operator-created `owner` Bot: only the
// deterministic Profile/Account ids qualify, and an archived Bot stays
// archived. The reserved Role is refreshed too, so a partial seed converges.
func reconcileSeededOwnerBot(ctx context.Context, st *store.Store, tenantID, actorAccountID uuid.UUID,
	existing store.BotRecord, model botteam.ModelRef, tools []string, log *slog.Logger) error {
	eligible, err := seededOwnerBotEligible(ctx, st, tenantID, existing, log)
	if err != nil || !eligible {
		return err
	}
	profile, err := st.GetProfile(ctx, tenantID, existing.ProfileID)
	if err != nil {
		return fmt.Errorf("owner bot seed: read existing profile: %w", err)
	}
	account, err := st.GetAccount(ctx, tenantID, profile.AccountID)
	if err != nil {
		return fmt.Errorf("owner bot seed: read existing account: %w", err)
	}
	groupID := access.BuiltinGroupID(tenantID, "tenant-admin")
	if _, err := st.GetPermissionGroup(ctx, tenantID, groupID); err != nil {
		return fmt.Errorf("owner bot seed: tenant-admin group is not seeded: %w", err)
	}
	if _, err := st.AddPermissionGroupMember(ctx, tenantID, groupID, account.ID, actorAccountID); err != nil {
		return fmt.Errorf("owner bot seed: reconcile tenant-admin membership: %w", err)
	}
	if role, err := st.GetRole(ctx, tenantID, ownerBotRoleID(tenantID)); err == nil {
		if role.Name != ownerBotRoleName || role.Instruction != ownerBotRoleInstruction {
			if _, err := st.UpdateRole(ctx, store.RoleRecord{
				TenantID: tenantID, ID: role.ID, Name: ownerBotRoleName,
				Instruction: ownerBotRoleInstruction,
			}); err != nil {
				return fmt.Errorf("owner bot seed: reconcile role: %w", err)
			}
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("owner bot seed: read existing role: %w", err)
	}

	var harness botteam.Harness
	if len(existing.Harness) > 0 {
		if err := json.Unmarshal(existing.Harness, &harness); err != nil {
			return fmt.Errorf("owner bot seed: decode existing harness: %w", err)
		}
	}
	changed := false
	// A seeded Owner Bot from an earlier assembly may have inherited the CU
	// plugin's tools. Remove them even when the live snapshot is unavailable, so
	// the configuration identity never keeps execution authority.
	if stored := normalizeOwnerBotTools(withoutOwnerBotCUTools(harness.Tools)); !sameStrings(harness.Tools, stored) {
		harness.Tools = stored
		changed = true
	}
	if normalized := normalizeOwnerBotTools(withoutOwnerBotCUTools(tools)); len(normalized) > 0 && !sameStrings(harness.Tools, normalized) {
		harness.Tools = normalized
		changed = true
	}
	if permissions := ownerTenantPermissions(); !sameStrings(harness.Context.Permissions, permissions) {
		harness.Context.Permissions = permissions
		changed = true
	}
	if harness.Context.Instruction != ownerBotRoleInstruction {
		harness.Context.Instruction = ownerBotRoleInstruction
		changed = true
	}
	// The Owner Bot is the CU configuration baseline, so a seeded row always
	// converges to a text model kind. An operator-created owner never reaches
	// this path; its model kind stays whatever the operator chose.
	modelKind := existing.ModelKind
	if strings.TrimSpace(modelKind) != string(botteam.ModelKindText) {
		modelKind = string(botteam.ModelKindText)
		changed = true
	}
	defaultModel := existing.DefaultModel
	var current botteam.ModelRef
	if len(defaultModel) > 0 {
		_ = json.Unmarshal(defaultModel, &current)
	}
	if !current.Complete() || (isPlaceholderModel(current) && !isPlaceholderModel(model)) {
		encoded, err := json.Marshal(model)
		if err != nil {
			return fmt.Errorf("owner bot seed: encode reconciled model: %w", err)
		}
		defaultModel = encoded
		changed = true
	}
	if !changed {
		return nil
	}
	encodedHarness, err := json.Marshal(harness)
	if err != nil {
		return fmt.Errorf("owner bot seed: encode reconciled harness: %w", err)
	}
	updated, err := st.UpdateBot(ctx, store.BotRecord{
		TenantID: tenantID, ID: existing.ID, Name: existing.Name,
		ProfileID: existing.ProfileID, ModelKind: modelKind,
		DefaultModel: defaultModel, Harness: encodedHarness,
		// The reconcile owns tools, permissions, the model kind and the default
		// model only. The row's identity facts (the default thinking level and the
		// avatar) and the media references travel verbatim: UpdateBot overwrites
		// every content column, so a field omitted here would be silently cleared
		// on every snapshot change.
		DefaultReasoning: existing.DefaultReasoning,
		Avatar:           existing.Avatar,
		MediaModels:      existing.MediaModels,
	}, false)
	if err != nil {
		return fmt.Errorf("owner bot seed: reconcile bot: %w", err)
	}
	log.Info("owner bot reconciled", "bot", updated.ID, "tools", len(harness.Tools),
		"permissions", len(harness.Context.Permissions))
	return nil
}

// seededOwnerBotEligible applies the Owner Bot reconciliation guards: only the
// deterministic seed row (deterministic Profile id, the reserved Account and
// Role, an active independent bot account with no super-admin or all-scope
// authority, and not archived) is reconciled. An operator-managed, archived or
// otherwise diverged row is reported ineligible and left untouched.
func seededOwnerBotEligible(ctx context.Context, st *store.Store, tenantID uuid.UUID,
	existing store.BotRecord, log *slog.Logger) (bool, error) {
	if log == nil {
		log = slog.Default()
	}
	if existing.Archived {
		log.Info("owner bot seed: deterministic owner is archived; leaving it untouched", "bot", existing.ID)
		return false, nil
	}
	if existing.ProfileID != ownerBotProfileID(tenantID) {
		log.Info("owner bot seed: operator-managed owner left untouched", "bot", existing.ID)
		return false, nil
	}
	profile, err := st.GetProfile(ctx, tenantID, existing.ProfileID)
	if err != nil {
		return false, fmt.Errorf("owner bot seed: read existing profile: %w", err)
	}
	if profile.AccountID != ownerBotAccountID(tenantID) {
		log.Info("owner bot seed: deterministic profile is bound to another account; leaving the owner untouched",
			"bot", existing.ID, "account", profile.AccountID.String())
		return false, nil
	}
	if profile.RoleID != ownerBotRoleID(tenantID) {
		log.Info("owner bot seed: deterministic profile is bound to another role; leaving the owner untouched",
			"bot", existing.ID, "role", profile.RoleID.String())
		return false, nil
	}
	account, err := st.GetAccount(ctx, tenantID, profile.AccountID)
	if err != nil {
		return false, fmt.Errorf("owner bot seed: read existing account: %w", err)
	}
	if account.Kind != "bot" || account.IsSuperAdmin || account.DisabledAt != nil {
		log.Warn("owner bot seed: deterministic account is no longer an independent active bot; leaving the owner untouched",
			"bot", existing.ID, "kind", account.Kind, "super_admin", account.IsSuperAdmin, "disabled", account.DisabledAt != nil)
		return false, nil
	}
	groups, err := st.ListPermissionGroupsForAccount(ctx, tenantID, account.ID, 500)
	if err != nil {
		return false, fmt.Errorf("owner bot seed: read existing groups: %w", err)
	}
	for _, group := range groups {
		if group.Name == "super-admin" {
			log.Warn("owner bot seed: deterministic account joined super-admin; leaving the owner untouched", "bot", existing.ID)
			return false, nil
		}
	}
	grants, err := st.ListPermissionGrants(ctx, tenantID, store.PermissionSubjectAccount, account.ID, 500)
	if err != nil {
		return false, fmt.Errorf("owner bot seed: read existing grants: %w", err)
	}
	for _, grant := range grants {
		if grant.Scope == string(access.ScopeAll) {
			log.Warn("owner bot seed: deterministic account holds an all-scope grant; leaving the owner untouched",
				"bot", existing.ID, "permission", grant.PermissionKey)
			return false, nil
		}
	}
	return true, nil
}

// convergeSeededOwnerBotModel is the settings-write convergence of the seeded
// Owner Bot's default model (issue #714): after a models write or reset has
// been applied, a seeded Owner Bot whose default is still the zero-config
// fake/fake placeholder (or incomplete) moves to the model now serving, without
// a restart. It is best-effort: the settings write is already stored and
// applied, so every failure is logged and never returned. It applies the same
// guards as the boot reconcile and the same replacement rule (only an
// incomplete or placeholder model is replaced; a complete model an operator
// chose is preserved), and it writes ONLY the default model: tools, role,
// permissions and identity facts are left as the boot reconcile left them.
func convergeSeededOwnerBotModel(ctx context.Context, st *store.Store, rt *servicehost.Runtime,
	tenantID, actorAccountID uuid.UUID, log *slog.Logger) {
	if st == nil || tenantID == uuid.Nil {
		return
	}
	if log == nil {
		log = slog.Default()
	}
	model, ok := ownerBotModelFromRuntime(rt)
	if !ok || isPlaceholderModel(model) {
		// No complete executable default serving (a reset to a model-less
		// deployment document): keep whatever the seeded row already carries.
		return
	}
	if actorAccountID == uuid.Nil {
		// The reconcile records membership additions against an actor; without
		// one (no super admin yet) the convergence waits for boot bootstrap.
		log.Warn("owner bot model converge: no actor account; leaving the owner untouched", "tenant", tenantID.String())
		return
	}
	existing, err := st.GetBot(ctx, tenantID, ownerBotID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			log.Warn("owner bot model converge: read bot failed", "tenant", tenantID.String(), "err", err)
		}
		// Absent or unreadable: no seeded row to converge (a required-auth
		// deployment without a model at boot stays deferred until next boot).
		return
	}
	eligible, err := seededOwnerBotEligible(ctx, st, tenantID, existing, log)
	if err != nil {
		log.Warn("owner bot model converge failed; settings write is unaffected",
			"tenant", tenantID.String(), "err", err)
		return
	}
	if !eligible {
		return
	}
	var current botteam.ModelRef
	if len(existing.DefaultModel) > 0 {
		_ = json.Unmarshal(existing.DefaultModel, &current)
	}
	if current.Complete() && !isPlaceholderModel(current) {
		// A complete model is a deliberate choice; the convergence only heals
		// the placeholder/incomplete state.
		return
	}
	encoded, err := json.Marshal(model)
	if err != nil {
		log.Warn("owner bot model converge: encode model failed",
			"tenant", tenantID.String(), "err", err)
		return
	}
	existing.DefaultModel = encoded
	if _, err := st.UpdateBot(ctx, existing, false); err != nil {
		log.Warn("owner bot model converge failed; settings write is unaffected",
			"tenant", tenantID.String(), "err", err)
		return
	}
	log.Info("owner bot model converged from settings write", "tenant", tenantID.String(),
		"provider", model.ProviderID, "model", model.ModelID)
}

// ownerBotModelSettingsApplied is the harnessapi ModelSettingsApplied wiring:
// resolve the reconcile actor (the built-in local admin on a local-only
// deployment, otherwise the first super admin) and converge the seeded Owner
// Bot model. A tenant without an admin yet is a no-op: the next boot's seed
// path owns that provisioning.
func ownerBotModelSettingsApplied(ctx context.Context, st *store.Store, rt *servicehost.Runtime,
	tenantID uuid.UUID, localActor uuid.UUID, usesLocalAdmin bool, log *slog.Logger) {
	if log == nil {
		log = slog.Default()
	}
	actor := localActor
	if !usesLocalAdmin {
		account, found, err := firstSuperAdminAccount(ctx, st, tenantID)
		if err != nil {
			log.Warn("owner bot model converge: cannot read the first super admin", "tenant", tenantID.String(), "err", err)
			return
		}
		if !found {
			return
		}
		actor = account.ID
	}
	convergeSeededOwnerBotModel(ctx, st, rt, tenantID, actor, log)
}

// isPlaceholderModel reports whether a model reference is the zero-config
// fake/fake placeholder. Provider and model ids are identifiers; match them
// case-insensitively and trimmed so a manual variant cannot bypass the
// placeholder handling.
func isPlaceholderModel(model botteam.ModelRef) bool {
	return model.IsPlaceholder()
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// firstSuperAdminAccount returns the oldest enabled super admin, used to seed
// the Owner Bot on an auth=required deployment that bootstrapped earlier.
func firstSuperAdminAccount(ctx context.Context, st *store.Store, tenantID uuid.UUID) (store.AccountRecord, bool, error) {
	return st.FirstSuperAdminAccount(ctx, tenantID)
}

// seedOwnerBotForBoot is the best-effort boot wrapper: a deployment without a
// default model or a super admin is not an error, and a seed failure must not
// prevent the admin surface from starting.
func seedOwnerBotForBoot(ctx context.Context, st *store.Store, tenantID, actorAccountID uuid.UUID,
	rt *servicehost.Runtime, bridge *accesswire.Bridge, log *slog.Logger, allowZeroConfig bool) {
	if log == nil {
		log = slog.Default()
	}
	model, ok := ownerBotModelFromRuntime(rt)
	if !ok && allowZeroConfig {
		// The built-in local admin has no provider yet on a fresh install. Seed
		// the Owner Bot with the zero-config placeholder, so the first agent is
		// visible immediately; a later complete default model replaces it via
		// reconcileSeededOwnerBot.
		model = botteam.ModelRef{ProviderID: "fake", ModelID: "fake"}
		ok = true
		log.Warn("owner bot seed: using the zero-config placeholder model", "tenant", tenantID.String())
	}
	if !ok {
		log.Warn("owner bot seed deferred: no complete default model", "tenant", tenantID.String())
		return
	}
	if err := ensureOwnerBot(ctx, st, tenantID, actorAccountID, model, ownerBotTools(rt), bridge, log); err != nil {
		if errors.Is(err, errOwnerBotNoModel) {
			log.Warn("owner bot seed deferred: no complete default model", "tenant", tenantID.String())
			return
		}
		log.Warn("owner bot seed failed; the admin surface stays available and will retry on the next boot",
			"tenant", tenantID.String(), "err", err)
	}
}
