package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/toolsurface"
)

// cuStepError preserves the structured refusal of a Keel preflight or a roster
// check. configure_cu renders the same permission_denied/invalid_arguments/
// conflict code the ordinary owner actions use instead of flattening it into a
// backend error.
type cuStepError struct {
	Code    string
	Message string
	Extra   map[string]any
}

// Error implements error.
func (e *cuStepError) Error() string {
	if e == nil {
		return "configure_cu preflight refused"
	}
	return e.Message
}

func cuStepErrorf(code string, extra map[string]any, format string, args ...any) *cuStepError {
	return &cuStepError{Code: code, Message: fmt.Sprintf(format, args...), Extra: extra}
}

// cuErrorFromResult turns an owner-tool refusal result back into its typed
// error. The result carries the same code/message/hint shape the model sees.
func cuErrorFromResult(result agentcore.AgentToolResult) *cuStepError {
	if document, ok := result.StructuredContent.(map[string]any); ok {
		if nested, ok := document["error"].(map[string]any); ok {
			code, _ := nested["code"].(string)
			message, _ := nested["message"].(string)
			extra := make(map[string]any)
			for key, value := range nested {
				switch key {
				case "code", "tool", "message", "hint", "next_action":
					continue
				}
				extra[key] = value
			}
			if code == "" {
				code = toolsurface.CodeBackendFailed
			}
			if strings.TrimSpace(message) == "" {
				message = "configure_cu preflight refused"
			}
			return &cuStepError{Code: code, Message: message, Extra: extra}
		}
	}
	return &cuStepError{Code: toolsurface.CodeBackendFailed, Message: "configure_cu preflight refused"}
}

// planAndApplyKeel builds every Keel step and runs every authority/parameter
// preflight BEFORE the first write. A refusal therefore leaves the store
// untouched, including the Owner Bot Harness. Only then are the writes applied
// in order (Owner Bot, then TeamBot).
func (r *cuConfigureRun) planAndApplyKeel(input ownerConfigureCUInput) error {
	steps := make([]*cuKeelStep, 0, 4)
	if view, ok := findOwnerModelView(r.views, r.model); ok {
		steps = append(steps, &cuKeelStep{
			Name: "keel.model", Status: "configured",
			Before: cuModelAuditView(view), After: cuModelAuditView(view),
		})
	}
	ownerStep, err := r.planOwnerBaseline()
	if err != nil {
		return err
	}
	teamStep, err := r.planDefaultTeam(input)
	if err != nil {
		return err
	}
	steps = append(steps, ownerStep, teamStep)
	r.speech = r.inspectSpeech()
	steps = append(steps, &cuKeelStep{
		Name: "keel.speech", Status: fmt.Sprint(r.speech["status"]),
		Before: r.speech, After: r.speech,
	})
	for _, step := range steps {
		if step.Apply != nil {
			if err := step.Apply(r.ctx); err != nil {
				return err
			}
		}
		r.keel = append(r.keel, step)
		r.auditStep(step)
	}
	return nil
}

func cuModelAuditView(view modelcfg.ModelView) map[string]any {
	return map[string]any{
		"providerId": view.ProviderID, "modelId": view.ModelID,
		"providerType": view.ProviderType, "enabled": view.Enabled,
		"executable": view.Executable, "selectable": view.Selectable,
	}
}

// planOwnerBaseline mirrors owner_bot.go's seed guard before touching the
// deterministic Owner Bot: a Profile bound to another account/role, a
// non-bot/super-admin/disabled account, super-admin group membership or an
// all-scope grant means "leave this identity untouched", exactly like boot
// reconcile. A real change additionally needs bot.manage and
// account.permission.grant, the keys update_bot requires for a Harness
// permission replacement.
func (r *cuConfigureRun) planOwnerBaseline() (*cuKeelStep, error) {
	record, err := r.backend.store.GetBot(r.ctx, r.tenantID, ownerBotID)
	if err != nil {
		return nil, fmt.Errorf("read owner bot: %w", err)
	}
	var harness botteam.Harness
	if len(record.Harness) > 0 {
		if err := json.Unmarshal(record.Harness, &harness); err != nil {
			return nil, fmt.Errorf("decode owner bot harness: %w", err)
		}
	}
	before := map[string]any{
		"modelKind":    record.ModelKind,
		"defaultModel": decodeModelRef(record.DefaultModel),
		"tools":        append([]string{}, harness.Tools...),
		"permissions":  append([]string{}, harness.Context.Permissions...),
		"instruction":  harness.Context.Instruction,
	}
	if record.ProfileID != ownerBotProfileID(r.tenantID) {
		return r.unchangedOwnerStep(before, "operator_managed"), nil
	}
	profile, err := r.backend.store.GetProfile(r.ctx, r.tenantID, record.ProfileID)
	if err != nil {
		return nil, fmt.Errorf("read owner bot profile: %w", err)
	}
	if profile.AccountID != ownerBotAccountID(r.tenantID) || profile.RoleID != ownerBotRoleID(r.tenantID) {
		return r.unchangedOwnerStep(before, "operator_managed"), nil
	}
	account, err := r.backend.store.GetAccount(r.ctx, r.tenantID, profile.AccountID)
	if err != nil {
		return nil, fmt.Errorf("read owner bot account: %w", err)
	}
	if account.Kind != "bot" || account.IsSuperAdmin || account.DisabledAt != nil {
		return r.unchangedOwnerStep(before, "owner_account_guard"), nil
	}
	groups, err := r.backend.store.ListPermissionGroupsForAccount(r.ctx, r.tenantID, account.ID, 500)
	if err != nil {
		return nil, fmt.Errorf("read owner bot groups: %w", err)
	}
	for _, group := range groups {
		if group.Name == "super-admin" {
			return r.unchangedOwnerStep(before, "owner_super_admin_group"), nil
		}
	}
	grants, err := r.backend.store.ListPermissionGrants(r.ctx, r.tenantID, store.PermissionSubjectAccount, account.ID, 500)
	if err != nil {
		return nil, fmt.Errorf("read owner bot grants: %w", err)
	}
	for _, grant := range grants {
		if grant.Scope == string(access.ScopeAll) {
			return r.unchangedOwnerStep(before, "owner_all_scope_grant"), nil
		}
	}

	tools, served := r.backend.servedTools()
	if !served {
		tools = harness.Tools
	}
	desiredTools := normalizeOwnerBotTools(withoutOwnerBotCUTools(tools))
	if len(desiredTools) == 0 && len(harness.Tools) > 0 {
		desiredTools = normalizeOwnerBotTools(withoutOwnerBotCUTools(harness.Tools))
	}
	desired := botteam.Harness{
		Tools: desiredTools,
		Context: botteam.HarnessContext{
			Instruction: ownerBotRoleInstruction,
			Permissions: ownerTenantPermissions(),
		},
	}
	desiredModel := decodeModelRef(record.DefaultModel)
	if !desiredModel.Complete() || isPlaceholderModel(desiredModel) {
		desiredModel = r.model
	}
	modelKind := strings.TrimSpace(record.ModelKind)
	if modelKind != string(botteam.ModelKindText) {
		modelKind = string(botteam.ModelKindText)
	}
	changed := !sameStrings(harness.Tools, desired.Tools) ||
		!sameStrings(harness.Context.Permissions, desired.Context.Permissions) ||
		harness.Context.Instruction != desired.Context.Instruction ||
		record.ModelKind != modelKind ||
		decodeModelRef(record.DefaultModel) != desiredModel
	after := map[string]any{
		"modelKind": modelKind, "defaultModel": desiredModel,
		"tools": desired.Tools, "permissions": desired.Context.Permissions,
		"instruction": desired.Context.Instruction,
	}
	step := &cuKeelStep{Name: "keel.owner_bot", Status: "unchanged", Before: before, After: after}
	if !changed {
		return step, nil
	}
	// Validation comes before the permission re-check and before the write.
	domain := botteam.Bot{
		ID: ownerBotID, Name: record.Name, ProfileID: record.ProfileID,
		ModelKind: botteam.ModelKind(modelKind), DefaultModel: desiredModel, Harness: desired,
	}
	if err := domain.Validate(); err != nil {
		return nil, cuStepErrorf(toolsurface.CodeInvalidArguments,
			map[string]any{"botId": ownerBotID}, "invalid owner bot configuration: %v", err)
	}
	if err := domain.ValidateHarnessCoherence(); err != nil {
		return nil, cuStepErrorf(toolsurface.CodeInvalidArguments,
			ownerHarnessFeedbackExtra(desired, ownerBotID),
			"incoherent owner bot harness: %v", err)
	}
	if result, allowed := r.backend.authorizeBotResource(r.ctx, r.principal, access.KeyBotManage, "bot", ownerBotID); !allowed {
		return nil, cuErrorFromResult(result)
	}
	if result, allowed := r.backend.authorizeTenantWithContext(r.ctx, r.principal, access.KeyAccountPermissionGrant,
		map[string]any{"permission": access.KeyAccountPermissionGrant, "botId": ownerBotID}); !allowed {
		return nil, cuErrorFromResult(result)
	}
	harnessJSON, err := json.Marshal(desired)
	if err != nil {
		return nil, fmt.Errorf("encode owner bot harness: %w", err)
	}
	modelJSON, err := json.Marshal(desiredModel)
	if err != nil {
		return nil, fmt.Errorf("encode owner bot model: %w", err)
	}
	var updated store.BotRecord
	step.Status = "updated"
	step.Changed = true
	step.Apply = func(ctx context.Context) error {
		var applyErr error
		updated, applyErr = r.backend.store.UpdateBot(ctx, store.BotRecord{
			TenantID: r.tenantID, ID: record.ID, Name: record.Name, ProfileID: record.ProfileID,
			ModelKind: modelKind, DefaultModel: modelJSON, Harness: harnessJSON,
			DefaultReasoning: record.DefaultReasoning, Avatar: record.Avatar, MediaModels: record.MediaModels,
		}, record.Archived)
		return applyErr
	}
	step.Rollback = func(ctx context.Context) (string, error) {
		current, err := r.backend.store.GetBot(ctx, r.tenantID, updated.ID)
		if err != nil {
			return "failed", err
		}
		var currentHarness botteam.Harness
		if len(current.Harness) > 0 {
			_ = json.Unmarshal(current.Harness, &currentHarness)
		}
		currentModel := decodeModelRef(current.DefaultModel)
		if current.ModelKind != modelKind || currentModel != desiredModel ||
			!sameStrings(currentHarness.Tools, desired.Tools) ||
			!sameStrings(currentHarness.Context.Permissions, desired.Context.Permissions) ||
			currentHarness.Context.Instruction != desired.Context.Instruction {
			return "drift", nil
		}
		previousJSON, err := json.Marshal(harness)
		if err != nil {
			return "failed", err
		}
		previousModelJSON, err := json.Marshal(decodeModelRef(record.DefaultModel))
		if err != nil {
			return "failed", err
		}
		if _, err := r.backend.store.UpdateBot(ctx, store.BotRecord{
			TenantID: r.tenantID, ID: record.ID, Name: record.Name, ProfileID: record.ProfileID,
			ModelKind: record.ModelKind, DefaultModel: previousModelJSON, Harness: previousJSON,
			DefaultReasoning: record.DefaultReasoning, Avatar: record.Avatar, MediaModels: record.MediaModels,
		}, current.Archived); err != nil {
			return "failed", err
		}
		return "rolled_back", nil
	}
	return step, nil
}

func (r *cuConfigureRun) unchangedOwnerStep(before map[string]any, status string) *cuKeelStep {
	return &cuKeelStep{Name: "keel.owner_bot", Status: status, Before: before, After: before}
}

// authorizeTeamCreate mirrors owner_tool.createTeam: team_bot.manage is a
// resource-scoped key, so a new team has no resource relation yet; the caller's
// effective grant is the authority check.
func (r *cuConfigureRun) authorizeTeamCreate() *cuStepError {
	effective, err := r.backend.bridge.Effective(r.ctx, r.principal)
	if err != nil {
		return cuStepErrorf(toolsurface.CodeBackendFailed, nil, "read caller effective grants: %v", err)
	}
	if _, held := effective.ScopeOf(access.KeyTeamBotManage); !held {
		return cuStepErrorf(toolsurface.CodePermissionDenied,
			map[string]any{"permission": access.KeyTeamBotManage},
			"the caller lacks %s", access.KeyTeamBotManage)
	}
	return nil
}

// planDefaultTeam applies the same authority and roster rules as create_team /
// update_team. Defaults (id/name/mission/roster) are only used when the team
// does not exist; an existing team only receives fields the caller explicitly
// passed, so a plain configure_cu repeat never overwrites a user-edited roster.
func (r *cuConfigureRun) planDefaultTeam(input ownerConfigureCUInput) (*cuKeelStep, error) {
	teamID := strings.TrimSpace(input.TeamBotID)
	if teamID == "" {
		teamID = cuDefaultTeamBotID
	}
	nameSet := strings.TrimSpace(input.Name) != ""
	missionSet := strings.TrimSpace(input.Mission) != ""
	rosterSet := input.Roster != nil

	current, err := r.backend.store.GetTeamBot(r.ctx, r.tenantID, teamID)
	if err == nil {
		return r.planExistingTeam(current, input, nameSet, missionSet, rosterSet)
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("read team bot: %w", err)
	}
	// A create is a new resource: the same effective-key check create_team
	// performs (team_bot.manage is resource-scoped, so a tenant-only Authorize
	// would demand a relation the new team cannot have yet).
	if refusal := r.authorizeTeamCreate(); refusal != nil {
		return nil, refusal
	}
	name := cuDefaultTeamName
	if nameSet {
		name = strings.TrimSpace(input.Name)
	}
	mission := cuDefaultTeamMission
	if missionSet {
		mission = strings.TrimSpace(input.Mission)
	}
	roster := []botteam.RosterEntry{{BotID: r.principal.BotID, Role: botteam.RosterRoleCaptain}}
	if rosterSet {
		roster = append([]botteam.RosterEntry(nil), (*input.Roster)...)
	}
	for index, seat := range roster {
		roster[index].BotID = strings.TrimSpace(seat.BotID)
		roster[index].Role = botteam.RosterRole(strings.TrimSpace(string(seat.Role)))
	}
	team := botteam.NewTeamBot(teamID, name, mission)
	team.Roster = roster
	team.Seal()
	if err := team.Validate(); err != nil {
		return nil, cuStepErrorf(toolsurface.CodeInvalidArguments,
			map[string]any{"teamBotId": teamID}, "invalid team bot: %v", err)
	}
	diagnostics, refusal := r.backend.preflightRoster(r.ctx, r.tenantID, r.principal, team.Roster, true)
	if refusal != nil {
		return nil, cuErrorFromResult(*refusal)
	}
	rosterJSON, err := json.Marshal(team.Roster)
	if err != nil {
		return nil, fmt.Errorf("encode roster: %w", err)
	}
	var created store.TeamBotRecord
	step := &cuKeelStep{
		Name: "keel.team", Status: "created", Changed: true,
		Before: map[string]any{"exists": false},
		After: map[string]any{
			"teamBotId": teamID, "name": team.Name, "mission": team.Mission,
			"roster": team.Roster, "revision": team.Revision(), "members": diagnostics,
		},
	}
	step.Apply = func(ctx context.Context) error {
		var applyErr error
		created, applyErr = r.backend.store.CreateTeamBotWithOwner(ctx, store.TeamBotRecord{
			TenantID: r.tenantID, ID: team.ID, Name: team.Name, Mission: team.Mission,
			Roster: rosterJSON, Revision: int64(team.Revision()), ContentHash: team.Hash(),
		}, r.principal.AccountID, r.principal.AccountID)
		if applyErr != nil {
			return applyErr
		}
		if err := r.backend.bridge.AuditRelation(ctx, r.tenantID, r.principal.AccountID, "create", "team_bot", created.ID,
			store.RelationOwner, store.RelationSubjectAccount, r.principal.AccountID.String()); err != nil {
			r.backend.log.Warn("configure_cu: team relation audit failed", "team_bot", created.ID, "err", err)
		}
		return nil
	}
	step.Rollback = func(ctx context.Context) (string, error) {
		live, err := r.backend.store.GetTeamBot(ctx, r.tenantID, created.ID)
		if errors.Is(err, store.ErrNotFound) {
			return "already_gone", nil
		}
		if err != nil {
			return "failed", err
		}
		if live.Archived {
			return "already_archived", nil
		}
		if live.Revision != created.Revision {
			return "drift", nil
		}
		// A TeamBot created in this uncommitted run has no Sessions; deleting it
		// (rather than the one-way archive) keeps a same-runId retry possible.
		if err := r.backend.store.DeleteTeamBot(ctx, r.tenantID, created.ID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return "already_gone", nil
			}
			return "failed", err
		}
		return "deleted", nil
	}
	return step, nil
}

// planExistingTeam applies only the fields the caller explicitly passed and
// authorizes the team resource before reading or writing it.
func (r *cuConfigureRun) planExistingTeam(current store.TeamBotRecord, input ownerConfigureCUInput, nameSet, missionSet, rosterSet bool) (*cuKeelStep, error) {
	if result, allowed := r.backend.authorizeBotResource(r.ctx, r.principal, access.KeyTeamBotManage, "team_bot", current.ID); !allowed {
		return nil, cuErrorFromResult(result)
	}
	if current.Archived {
		return nil, cuStepErrorf(toolsurface.CodeConflict,
			map[string]any{"teamBotId": current.ID}, "team bot %q is archived; archive is one-way", current.ID)
	}
	var stored []botteam.RosterEntry
	if err := json.Unmarshal(current.Roster, &stored); err != nil {
		return nil, fmt.Errorf("decode stored roster: %w", err)
	}
	name := current.Name
	if nameSet {
		name = strings.TrimSpace(input.Name)
	}
	mission := current.Mission
	if missionSet {
		mission = strings.TrimSpace(input.Mission)
	}
	roster := stored
	if rosterSet {
		roster = append([]botteam.RosterEntry(nil), (*input.Roster)...)
	}
	for index, seat := range roster {
		roster[index].BotID = strings.TrimSpace(seat.BotID)
		roster[index].Role = botteam.RosterRole(strings.TrimSpace(string(seat.Role)))
	}
	before := map[string]any{
		"teamBotId": current.ID, "name": current.Name, "mission": current.Mission,
		"roster": stored, "revision": current.Revision,
	}
	rosterChanged := !sameRoster(stored, roster)
	if current.Name == name && current.Mission == mission && !rosterChanged {
		return &cuKeelStep{Name: "keel.team", Status: "unchanged", Before: before, After: before}, nil
	}
	var team botteam.TeamBot
	storedWire, err := json.Marshal(map[string]any{
		"teamBotId": current.ID, "name": current.Name, "mission": current.Mission,
		"roster": stored, "revision": current.Revision, "hash": current.ContentHash,
	})
	if err != nil {
		return nil, fmt.Errorf("encode stored team bot: %w", err)
	}
	if err := json.Unmarshal(storedWire, &team); err != nil {
		return nil, fmt.Errorf("decode stored team bot: %w", err)
	}
	if err := team.Validate(); err != nil {
		return nil, cuStepErrorf(toolsurface.CodeConflict,
			map[string]any{"teamBotId": current.ID}, "stored team bot is sealed inconsistently: %v", err)
	}
	team.Name = name
	team.Mission = mission
	team.Roster = roster
	team.Seal()
	if err := team.Validate(); err != nil {
		return nil, cuStepErrorf(toolsurface.CodeInvalidArguments,
			map[string]any{"teamBotId": current.ID}, "invalid team bot: %v", err)
	}
	diagnostics, refusal := r.backend.preflightRoster(r.ctx, r.tenantID, r.principal, team.Roster, rosterChanged)
	if refusal != nil {
		return nil, cuErrorFromResult(*refusal)
	}
	rosterJSON, err := json.Marshal(team.Roster)
	if err != nil {
		return nil, fmt.Errorf("encode roster: %w", err)
	}
	expectedRevision := current.Revision
	var updated store.TeamBotRecord
	step := &cuKeelStep{
		Name: "keel.team", Status: "updated", Changed: true, Before: before,
		After: map[string]any{
			"teamBotId": current.ID, "name": team.Name, "mission": team.Mission,
			"roster": team.Roster, "revision": team.Revision(), "members": diagnostics,
		},
	}
	step.Apply = func(ctx context.Context) error {
		var applyErr error
		updated, applyErr = r.backend.store.UpdateTeamBot(ctx, store.TeamBotRecord{
			TenantID: r.tenantID, ID: current.ID, Name: team.Name, Mission: team.Mission,
			Roster: rosterJSON, Revision: int64(team.Revision()), ContentHash: team.Hash(),
		}, expectedRevision)
		if applyErr != nil && errors.Is(applyErr, store.ErrConflict) {
			return cuStepErrorf(toolsurface.CodeConflict,
				map[string]any{"teamBotId": current.ID, "expectedRevision": expectedRevision},
				"team bot %q revision moved (expected %d); re-read and retry", current.ID, expectedRevision)
		}
		return applyErr
	}
	step.Rollback = func(ctx context.Context) (string, error) {
		live, err := r.backend.store.GetTeamBot(ctx, r.tenantID, updated.ID)
		if errors.Is(err, store.ErrNotFound) {
			return "already_gone", nil
		}
		if err != nil {
			return "failed", err
		}
		if live.Revision != updated.Revision {
			return "drift", nil
		}
		previousRoster, err := json.Marshal(stored)
		if err != nil {
			return "failed", err
		}
		restored, err := r.backend.store.UpdateTeamBot(ctx, store.TeamBotRecord{
			TenantID: r.tenantID, ID: current.ID, Name: current.Name, Mission: current.Mission,
			Roster: previousRoster, Revision: current.Revision, ContentHash: current.ContentHash,
		}, live.Revision)
		if err != nil {
			return "failed", err
		}
		if restored.Revision <= live.Revision {
			return "failed", fmt.Errorf("team revision did not advance")
		}
		return "rolled_back", nil
	}
	return step, nil
}
