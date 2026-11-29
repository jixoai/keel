package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/toolsurface"
)

// ownerToolBackend implements toolsurface.OwnerBackend. It runs inside the
// model tool call, not the HTTP identity surface, so it resolves the caller
// from the session's ownership tuple and then reuses the same store/access
// primitives the HTTP handlers use. The model never supplies its own tenant or
// account.
type ownerToolBackend struct {
	store  *store.Store
	bridge *accesswire.Bridge
	log    *slog.Logger

	mu     sync.RWMutex
	served []string
	// servedSource is the live registry read (assembly refresh, plugin
	// install/uninstall). When set, it wins over the frozen test snapshot.
	servedSource func() []string
}

var _ toolsurface.OwnerBackend = (*ownerToolBackend)(nil)

func newOwnerToolBackend(st *store.Store, bridge *accesswire.Bridge, log *slog.Logger) *ownerToolBackend {
	if log == nil {
		log = slog.Default()
	}
	return &ownerToolBackend{store: st, bridge: bridge, log: log}
}

// setServedTools records the model-facing tool names the current assembly
// actually serves. It runs after servicehost.Boot; the tool only accepts names
// in this snapshot.
func (b *ownerToolBackend) setServedTools(names []string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.served = normalizeOwnerBotTools(names)
	b.servedSource = nil
	b.mu.Unlock()
}

// setServedSource makes validation read the live assembly. Plugin install and
// tenant reassembly change the served set without restarting the process.
func (b *ownerToolBackend) setServedSource(source func() []string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.servedSource = source
	b.mu.Unlock()
}

func (b *ownerToolBackend) servedTools() ([]string, bool) {
	if b == nil {
		return nil, false
	}
	b.mu.RLock()
	source := b.servedSource
	frozen := append([]string(nil), b.served...)
	hasFrozen := b.served != nil
	b.mu.RUnlock()
	if source != nil {
		names := source()
		if names == nil {
			// nil is "assembly unavailable", distinct from an empty served set.
			return nil, false
		}
		return normalizeOwnerBotTools(names), true
	}
	if !hasFrozen {
		return nil, false
	}
	return frozen, true
}

func (b *ownerToolBackend) Invoke(ctx context.Context, action string, args json.RawMessage) (agentcore.AgentToolResult, error) {
	if b == nil || b.store == nil || b.bridge == nil {
		return toolsurface.ErrorResult(toolsurface.CodeNotWired, toolsurface.Owner,
			"the owner tool backend is not configured", nil)
	}
	scope, ok := agentcore.ToolRunScopeFromContext(ctx)
	if !ok {
		return toolsurface.ErrorResult(toolsurface.CodeRunScopeMissing, toolsurface.Owner,
			"the owner tool needs the run's tenant and session scope", nil)
	}
	tenantID, err := uuid.Parse(strings.TrimSpace(scope.TenantID))
	if err != nil {
		return toolsurface.ErrorResult(toolsurface.CodeRunScopeMissing, toolsurface.Owner,
			"the run scope has an invalid tenant id", nil)
	}
	sessionID, err := uuid.Parse(strings.TrimSpace(scope.SessionID))
	if err != nil {
		return toolsurface.ErrorResult(toolsurface.CodeRunScopeMissing, toolsurface.Owner,
			"the run scope has an invalid session id", nil)
	}
	principal, err := b.bridge.SessionPrincipal(ctx, tenantID, sessionID)
	if err != nil {
		if errors.Is(err, accesswire.ErrNoPrincipal) {
			return toolsurface.ErrorResult(toolsurface.CodePermissionDenied, toolsurface.Owner,
				"the session has no live Bot principal: "+err.Error(), nil)
		}
		return toolsurface.ErrorResult(toolsurface.CodeBackendFailed, toolsurface.Owner,
			"resolve the session principal: "+err.Error(), nil)
	}

	switch action {
	case toolsurface.ActionCreateBot:
		return b.createBot(ctx, tenantID, principal, args)
	case toolsurface.ActionCreateTeam:
		return b.createTeam(ctx, tenantID, principal, args)
	case toolsurface.ActionListBots:
		return b.listBots(ctx, tenantID, principal, args)
	case toolsurface.ActionListTeams:
		return b.listTeams(ctx, tenantID, principal, args)
	default:
		return toolsurface.ErrorResult(toolsurface.CodeUnknownAction, toolsurface.Owner,
			fmt.Sprintf("unknown action %q", action), nil)
	}
}

// authorizeTenant checks one tenant-scoped key against the session principal.
// It returns a ready model-facing refusal when denied.
func (b *ownerToolBackend) authorizeTenant(ctx context.Context, principal access.Principal, key string) (agentcore.AgentToolResult, bool) {
	decision, err := b.bridge.Authorize(ctx, principal, key, access.Resource{TenantID: principal.TenantID})
	if err != nil {
		result, _ := toolsurface.ErrorResult(toolsurface.CodeBackendFailed, toolsurface.Owner,
			"authorization failed: "+err.Error(), map[string]any{"permission": key})
		return result, false
	}
	if decision.Denied() {
		result, _ := toolsurface.ErrorResult(toolsurface.CodePermissionDenied, toolsurface.Owner,
			fmt.Sprintf("the caller lacks %s", key),
			map[string]any{"permission": key, "reason": string(decision.Reason)})
		return result, false
	}
	return agentcore.AgentToolResult{}, true
}

type ownerCreateBotInput struct {
	Name        string    `json:"name"`
	Instruction string    `json:"instruction"`
	BotID       string    `json:"botId"`
	ModelKind   string    `json:"modelKind"`
	ProviderID  string    `json:"providerId"`
	ModelID     string    `json:"modelId"`
	Permissions *[]string `json:"permissions"`
	Tools       *[]string `json:"tools"`
}

func (b *ownerToolBackend) createBot(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	// Creating the chain writes an account, Role, Profile, Bot and grants. The
	// strongest key is account.permission.grant; bot.create alone only lets a
	// caller attach an existing Profile to a Bot and must not mint a new
	// permission subject.
	for _, key := range []string{
		access.KeyAccountManage,
		access.KeyAccountPermissionGrant,
		access.KeyBotCreate,
		access.KeyRoleManage,
		access.KeyProfileManage,
	} {
		if result, allowed := b.authorizeTenant(ctx, principal, key); !allowed {
			return result, nil
		}
	}

	var input ownerCreateBotInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "name is required", nil)
	}
	botID := strings.TrimSpace(input.BotID)
	if botID == "" {
		botID = botteam.GenerateBotID()
	}

	model, refusal := b.resolveBotModel(ctx, tenantID, principal, input)
	if refusal != nil {
		return *refusal, nil
	}
	grants, refusal := b.resolveBotGrants(ctx, principal, input.Permissions)
	if refusal != nil {
		return *refusal, nil
	}
	tools, refusal := b.resolveBotTools(input.Tools)
	if refusal != nil {
		return *refusal, nil
	}
	permissions := make([]string, 0, len(grants))
	for _, grant := range grants {
		permissions = append(permissions, grant.Key)
	}
	sort.Strings(permissions)

	instruction := strings.TrimSpace(input.Instruction)
	if instruction == "" {
		instruction = fmt.Sprintf("You are %s, a Bot in this tenant. Follow the tenant owner's instructions and stay within your permission grants.", name)
	}
	modelKind := strings.TrimSpace(input.ModelKind)
	if modelKind == "" {
		modelKind = string(botteam.ModelKindText)
	}

	// Validate before the first write. ProfileID is a placeholder here; the
	// real one is assigned by CreateProfile.
	domain := botteam.Bot{
		ID: botID, Name: name, ProfileID: uuid.New(),
		ModelKind: botteam.ModelKind(modelKind), DefaultModel: model,
		Harness: botteam.Harness{
			Tools: tools,
			Context: botteam.HarnessContext{
				Instruction: instruction,
				Permissions: permissions,
			},
		},
	}
	if err := domain.Validate(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "invalid bot: "+err.Error(),
			map[string]any{"botId": botID})
	}
	normalized := domain.Normalized()
	// Fail before the first write on the common duplicate cases; the store's
	// unique constraints remain the race-proof backstop.
	if _, err := b.store.GetBot(ctx, tenantID, botID); err == nil {
		return ownerRefusal(toolsurface.CodeConflict,
			fmt.Sprintf("bot %q already exists", botID), map[string]any{"botId": botID})
	} else if !errors.Is(err, store.ErrNotFound) {
		return ownerStoreResult("read existing bot", err)
	}
	username := "bot-" + botID
	if _, err := b.store.GetAccountByUsername(ctx, tenantID, username); err == nil {
		return ownerRefusal(toolsurface.CodeConflict,
			fmt.Sprintf("account username %q already exists", username), map[string]any{"username": username})
	} else if !errors.Is(err, store.ErrNotFound) {
		return ownerStoreResult("read existing account", err)
	}

	accountID := uuid.New()
	account, err := b.store.CreateAccountAudited(ctx, store.AccountRecord{
		TenantID: tenantID, ID: accountID, Username: username,
		DisplayName: name, Kind: "bot",
	}, principal.AccountID)
	if err != nil {
		return ownerStoreResult("create bot account", err)
	}
	role, err := b.store.CreateRole(ctx, store.RoleRecord{
		TenantID: tenantID, ID: uuid.New(), Name: ownerRoleNameFor(name, botID),
		Instruction: instruction,
	})
	if err != nil {
		return ownerStoreResult("create bot role", err)
	}
	profile, err := b.store.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenantID, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		return ownerStoreResult("create bot profile", err)
	}

	modelJSON, err := json.Marshal(model)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode default model: "+err.Error(), nil)
	}
	harnessJSON, err := json.Marshal(normalized.Harness)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode harness: "+err.Error(), nil)
	}
	created, err := b.store.CreateBotWithOwner(ctx, store.BotRecord{
		TenantID: tenantID, ID: botID, Name: normalized.Name, ProfileID: profile.ID,
		ModelKind: string(normalized.ModelKind), DefaultModel: modelJSON, Harness: harnessJSON,
	}, account.ID, principal.AccountID)
	if err != nil {
		return ownerStoreResult("create bot", err)
	}
	// The creating account becomes an owner of the new Bot in addition to the
	// Bot's own independent account. Without this tuple the Owner Bot would be
	// unable to invoke or manage the Bot it just created: a tenant-scope grant
	// extends how far a relation reaches, but never substitutes for one.
	if principal.AccountID != account.ID {
		if _, err := b.store.PutResourceRelation(ctx, store.ResourceRelation{
			TenantID: tenantID, ResourceType: "bot", ResourceID: created.ID,
			Relation: store.RelationOwner, SubjectType: store.RelationSubjectAccount,
			SubjectID: principal.AccountID.String(), CreatedBy: principal.AccountID,
		}); err != nil {
			return ownerStoreResult("relate creator to bot", err)
		}
		if err := b.bridge.AuditRelation(ctx, tenantID, principal.AccountID, "create", "bot", created.ID,
			store.RelationOwner, store.RelationSubjectAccount, principal.AccountID.String()); err != nil {
			b.log.Warn("owner tool: creator relation audit failed", "bot", created.ID, "err", err)
		}
	}
	for _, grant := range grants {
		if _, err := b.store.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
			TenantID: tenantID, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
			SubjectID: account.ID, PermissionKey: grant.Key, Scope: string(grant.Scope),
			GrantedBy: principal.AccountID,
		}); err != nil {
			return ownerStoreResult("grant bot permission", err)
		}
		if err := b.bridge.AuditGrant(ctx, tenantID, principal.AccountID, account.ID,
			"grant", "owner_tool", grant.Key, string(grant.Scope), "ok",
			map[string]any{"bot_id": created.ID, "source": "owner_tool"}); err != nil {
			b.log.Warn("owner tool: grant audit failed", "bot", created.ID, "key", grant.Key, "err", err)
		}
	}
	b.auditBotCreated(ctx, principal, created, account.ID)
	b.log.Info("owner tool created bot", "bot", created.ID, "account", account.ID.String(),
		"actor_bot", principal.BotID, "permissions", len(permissions), "tools", len(tools))

	return ownerJSONResult(map[string]any{
		"bot": map[string]any{
			"botId": created.ID, "name": created.Name,
			"profileId": created.ProfileID.String(), "accountId": account.ID.String(),
			"roleId": role.ID.String(), "modelKind": string(normalized.ModelKind),
			"defaultModel": model,
			"permissions":  permissions,
			"tools":        tools,
		},
	})
}

func (b *ownerToolBackend) resolveBotModel(ctx context.Context, tenantID uuid.UUID, principal access.Principal, input ownerCreateBotInput) (botteam.ModelRef, *agentcore.AgentToolResult) {
	providerID := strings.TrimSpace(input.ProviderID)
	modelID := strings.TrimSpace(input.ModelID)
	if providerID != "" || modelID != "" {
		model := botteam.ModelRef{ProviderID: providerID, ModelID: modelID}
		if !model.Complete() {
			return botteam.ModelRef{}, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
				"providerId and modelId must be supplied together", nil)
		}
		return model, nil
	}
	if principal.BotID == "" {
		return botteam.ModelRef{}, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
			"providerId and modelId are required when the caller is not a Bot session", nil)
	}
	caller, err := b.store.GetBot(ctx, tenantID, principal.BotID)
	if err != nil {
		return botteam.ModelRef{}, ownerRefusalPtr(toolsurface.CodeBackendFailed,
			"read caller Bot default model: "+err.Error(), nil)
	}
	var model botteam.ModelRef
	if len(caller.DefaultModel) > 0 {
		if err := json.Unmarshal(caller.DefaultModel, &model); err != nil {
			return botteam.ModelRef{}, ownerRefusalPtr(toolsurface.CodeBackendFailed,
				"decode caller Bot default model: "+err.Error(), nil)
		}
	}
	if !model.Complete() {
		return botteam.ModelRef{}, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
			"the caller Bot has no complete default model; pass providerId and modelId", nil)
	}
	return model, nil
}

// resolveBotGrants enforces "a bot cannot grant more than it holds": every
// requested key must already be in the caller's effective grants, and the new
// grant uses that same scope. Omitted permissions produce no grants at all;
// this tool never copies a caller's authority implicitly.
func (b *ownerToolBackend) resolveBotGrants(ctx context.Context, principal access.Principal, requested *[]string) ([]access.Grant, *agentcore.AgentToolResult) {
	if requested == nil {
		return nil, nil
	}
	effective, err := b.bridge.Effective(ctx, principal)
	if err != nil {
		return nil, ownerRefusalPtr(toolsurface.CodeBackendFailed,
			"read caller effective grants: "+err.Error(), nil)
	}
	seen := make(map[string]bool, len(*requested))
	grants := make([]access.Grant, 0, len(*requested))
	for _, raw := range *requested {
		key := strings.TrimSpace(raw)
		if key == "" {
			return nil, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
				"permissions must not contain an empty key", nil)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := access.ValidateKey(key); err != nil {
			return nil, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
				"unknown permission key: "+err.Error(), map[string]any{"permission": key})
		}
		scope, held := effective.ScopeOf(key)
		if !held {
			return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
				fmt.Sprintf("cannot grant %s: the caller does not hold it", key),
				map[string]any{"permission": key})
		}
		// A Bot is tenant-bound. Even when a deployment super admin calls this
		// tool (effective scope all), the new Bot must never receive
		// cross-tenant authority.
		if scope == access.ScopeAll {
			scope = access.ScopeTenant
		}
		spec, _ := access.Lookup(key)
		if !spec.AllowsScope(scope) {
			return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
				fmt.Sprintf("cannot grant %s at scope %s", key, scope), nil)
		}
		grants = append(grants, access.Grant{Key: key, Scope: scope})
	}
	if len(grants) > 0 {
		if err := b.bridge.CanGrant(ctx, principal, grants); err != nil {
			return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
				"cannot grant the requested permissions: "+err.Error(), nil)
		}
	}
	return grants, nil
}

func (b *ownerToolBackend) resolveBotTools(requested *[]string) ([]string, *agentcore.AgentToolResult) {
	servedNames, available := b.servedTools()
	if !available {
		return nil, ownerRefusalPtr(toolsurface.CodeBackendFailed,
			"the tool registry is not available; retry after the assembly reloads", nil)
	}
	served := make(map[string]bool, len(servedNames))
	for _, name := range servedNames {
		served[name] = true
	}
	seen := make(map[string]bool)
	out := make([]string, 0)
	appendTool := func(name string) *agentcore.AgentToolResult {
		if seen[name] {
			return nil
		}
		seen[name] = true
		if !served[name] {
			return ownerRefusalPtr(toolsurface.CodeInvalidArguments,
				fmt.Sprintf("tool %q is not served by this deployment", name), nil)
		}
		out = append(out, name)
		return nil
	}
	if requested == nil {
		// A tenant's tools.allow may filter the builtin registry. Omitting tools
		// means "give the new Bot the builtins this deployment actually serves",
		// not "fail because one builtin is filtered out".
		for _, name := range toolsurface.BuiltinNames() {
			if served[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	} else {
		for _, raw := range *requested {
			name := strings.TrimSpace(raw)
			if name == "" {
				return nil, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
					"tools must not contain an empty name", nil)
			}
			if refusal := appendTool(name); refusal != nil {
				return nil, refusal
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

type ownerCreateTeamInput struct {
	Name      string                 `json:"name"`
	Mission   string                 `json:"mission"`
	Roster    *[]botteam.RosterEntry `json:"roster"`
	TeamBotID string                 `json:"teamBotId"`
}

func (b *ownerToolBackend) createTeam(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	// A new TeamBot has no relation yet, so the key-level check is the
	// authority here (the same shape as the HTTP create route). The toolauth
	// seam already gated team_bot.manage; this is the direct-call defense.
	effective, err := b.bridge.Effective(ctx, principal)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "read caller effective grants: "+err.Error(), nil)
	}
	if _, held := effective.ScopeOf(access.KeyTeamBotManage); !held {
		return ownerRefusal(toolsurface.CodePermissionDenied,
			"the caller lacks team_bot.manage", map[string]any{"permission": access.KeyTeamBotManage})
	}
	var input ownerCreateTeamInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "name is required", nil)
	}
	teamID := strings.TrimSpace(input.TeamBotID)
	if teamID == "" {
		teamID = botteam.GenerateTeamBotID()
	}
	roster := []botteam.RosterEntry(nil)
	if input.Roster != nil {
		roster = append(roster, (*input.Roster)...)
	}
	if len(roster) == 0 {
		if principal.BotID == "" {
			return ownerRefusal(toolsurface.CodeInvalidArguments,
				"a roster is required when the caller is not a Bot session", nil)
		}
		roster = []botteam.RosterEntry{{BotID: principal.BotID, Role: botteam.RosterRoleCaptain}}
	}
	for index, seat := range roster {
		roster[index].BotID = strings.TrimSpace(seat.BotID)
		roster[index].Role = botteam.RosterRole(strings.TrimSpace(string(seat.Role)))
	}
	// Shape validation comes first: an empty member id, duplicate seat, missing
	// mission or bad handle is invalid_arguments, not a permission denial. Only
	// then do we authorize/read each referenced Bot.
	team := botteam.NewTeamBot(teamID, name, input.Mission)
	team.Roster = roster
	team.Seal()
	if err := team.Validate(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "invalid team bot: "+err.Error(),
			map[string]any{"teamBotId": teamID})
	}
	for _, seat := range team.Roster {
		decision, err := b.bridge.Authorize(ctx, principal, access.KeyBotInvoke, access.Resource{
			TenantID: tenantID, Type: "bot", ID: seat.BotID,
		})
		if err != nil {
			return ownerRefusal(toolsurface.CodeBackendFailed, "authorize roster member: "+err.Error(), nil)
		}
		if decision.Denied() {
			return ownerRefusal(toolsurface.CodePermissionDenied,
				fmt.Sprintf("cannot invoke roster member %q", seat.BotID),
				map[string]any{"botId": seat.BotID})
		}
		member, err := b.store.GetBot(ctx, tenantID, seat.BotID)
		if err != nil {
			return ownerStoreResult("read roster member", err)
		}
		if member.Archived {
			return ownerRefusal(toolsurface.CodeConflict,
				fmt.Sprintf("roster member %q is archived", seat.BotID), nil)
		}
	}
	rosterJSON, err := json.Marshal(team.Roster)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode roster: "+err.Error(), nil)
	}
	created, err := b.store.CreateTeamBotWithOwner(ctx, store.TeamBotRecord{
		TenantID: tenantID, ID: team.ID, Name: team.Name, Mission: team.Mission,
		Roster: rosterJSON, Revision: int64(team.Revision()), ContentHash: team.Hash(),
	}, principal.AccountID, principal.AccountID)
	if err != nil {
		return ownerStoreResult("create team bot", err)
	}
	if err := b.bridge.AuditRelation(ctx, tenantID, principal.AccountID, "create", "team_bot", created.ID,
		store.RelationOwner, store.RelationSubjectAccount, principal.AccountID.String()); err != nil {
		b.log.Warn("owner tool: team relation audit failed", "team_bot", created.ID, "err", err)
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "team_bot.create", map[string]any{
			"team_bot_id": created.ID, "source": "owner_tool",
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "team_bot", created.ID, "err", err)
		}
	}
	b.log.Info("owner tool created team bot", "team_bot", created.ID, "actor_bot", principal.BotID,
		"seats", len(roster))
	return ownerJSONResult(map[string]any{
		"teamBot": map[string]any{
			"teamBotId": created.ID, "name": created.Name, "mission": created.Mission,
			"roster": created.Roster, "revision": created.Revision,
		},
	})
}

type ownerListInput struct {
	IncludeArchived bool `json:"includeArchived"`
	Limit           int  `json:"limit"`
}

func (b *ownerToolBackend) listBots(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	var input ownerListInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	records, err := b.store.ListBots(ctx, tenantID, input.IncludeArchived, ownerCandidateLimit)
	if err != nil {
		return ownerStoreResult("list bots", err)
	}
	limit := ownerLimit(input.Limit)
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ID)
	}
	visible, refusal := b.visible(ctx, principal, access.KeyBotRead, "bot", ids)
	if refusal != nil {
		return *refusal, nil
	}
	bots := make([]map[string]any, 0, len(records))
	for _, record := range records {
		if !visible[record.ID] {
			continue
		}
		bots = append(bots, map[string]any{
			"botId": record.ID, "name": record.Name, "profileId": record.ProfileID.String(),
			"modelKind": record.ModelKind, "archived": record.Archived,
		})
		if len(bots) == limit {
			break
		}
	}
	return ownerJSONResult(map[string]any{"bots": bots})
}

func (b *ownerToolBackend) listTeams(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	var input ownerListInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	records, err := b.store.ListTeamBots(ctx, tenantID, input.IncludeArchived, ownerCandidateLimit)
	if err != nil {
		return ownerStoreResult("list team bots", err)
	}
	limit := ownerLimit(input.Limit)
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ID)
	}
	visible, refusal := b.visible(ctx, principal, access.KeyTeamBotRead, "team_bot", ids)
	if refusal != nil {
		return *refusal, nil
	}
	teams := make([]map[string]any, 0, len(records))
	for _, record := range records {
		if !visible[record.ID] {
			continue
		}
		teams = append(teams, map[string]any{
			"teamBotId": record.ID, "name": record.Name, "mission": record.Mission,
			"roster": record.Roster, "revision": record.Revision, "archived": record.Archived,
		})
		if len(teams) == limit {
			break
		}
	}
	return ownerJSONResult(map[string]any{"teamBots": teams})
}

func (b *ownerToolBackend) visible(ctx context.Context, principal access.Principal, key, resourceType string, ids []string) (map[string]bool, *agentcore.AgentToolResult) {
	result, err := b.bridge.Visible(ctx, principal, key, resourceType, ids)
	if err != nil {
		return nil, ownerRefusalPtr(toolsurface.CodeBackendFailed, "visibility check failed: "+err.Error(), nil)
	}
	if !result.Allowed() {
		return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
			fmt.Sprintf("the caller lacks %s", key), map[string]any{"permission": key})
	}
	allowed := make(map[string]bool, len(result.IDs))
	for _, id := range result.IDs {
		allowed[id] = true
	}
	return allowed, nil
}

func (b *ownerToolBackend) auditBotCreated(ctx context.Context, principal access.Principal, bot store.BotRecord, accountID uuid.UUID) {
	if err := b.bridge.AuditRelation(ctx, principal.TenantID, principal.AccountID, "create", "bot", bot.ID,
		store.RelationOwner, store.RelationSubjectAccount, accountID.String()); err != nil {
		b.log.Warn("owner tool: bot relation audit failed", "bot", bot.ID, "err", err)
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "bot.create", map[string]any{
			"bot_id": bot.ID, "account_id": accountID.String(), "source": "owner_tool",
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "bot", bot.ID, "err", err)
		}
	}
}

func ownerRefusal(code, message string, extra map[string]any) (agentcore.AgentToolResult, error) {
	return toolsurface.ErrorResult(code, toolsurface.Owner, message, extra)
}

func ownerRefusalPtr(code, message string, extra map[string]any) *agentcore.AgentToolResult {
	result, _ := toolsurface.ErrorResult(code, toolsurface.Owner, message, extra)
	return &result
}

func ownerStoreResult(operation string, err error) (agentcore.AgentToolResult, error) {
	if errors.Is(err, store.ErrConflict) {
		return ownerRefusal(toolsurface.CodeConflict, operation+": the handle or name already exists", nil)
	}
	if errors.Is(err, store.ErrNotFound) {
		return ownerRefusal(toolsurface.CodeNotFound, operation+": not found", nil)
	}
	return ownerRefusal(toolsurface.CodeBackendFailed, operation+": "+err.Error(), nil)
}

func ownerJSONResult(document any) (agentcore.AgentToolResult, error) {
	encoded, err := json.Marshal(document)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode result: "+err.Error(), nil)
	}
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(encoded))},
		StructuredContent: document,
	}, nil
}

const (
	// ownerCandidateLimit is the bounded pre-filter window. Limiting before the
	// relation filter could hide later visible rows, so read the same window the
	// HTTP list endpoints use, then truncate to the requested page.
	ownerCandidateLimit = 500
)

func ownerLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	if limit > 200 {
		return 200
	}
	return limit
}

func ownerRoleNameFor(name, botID string) string {
	candidate := strings.TrimSpace(name) + " Role"
	if len(candidate) <= 120 {
		return candidate
	}
	return botID + " Role"
}
