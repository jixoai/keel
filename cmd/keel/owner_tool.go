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
	case toolsurface.ActionUpdateBot:
		return b.updateBot(ctx, tenantID, principal, args)
	case toolsurface.ActionArchiveBot:
		return b.archiveBot(ctx, tenantID, principal, args)
	case toolsurface.ActionCreateTeam:
		return b.createTeam(ctx, tenantID, principal, args)
	case toolsurface.ActionUpdateTeam:
		return b.updateTeam(ctx, tenantID, principal, args)
	case toolsurface.ActionArchiveTeam:
		return b.archiveTeam(ctx, tenantID, principal, args)
	case toolsurface.ActionListBots:
		return b.listBots(ctx, tenantID, principal, args)
	case toolsurface.ActionListTeams:
		return b.listTeams(ctx, tenantID, principal, args)
	case toolsurface.ActionListPermissions:
		return b.listPermissions(ctx, principal, args)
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
	tools, refusal := b.resolveBotTools(input.Tools)
	if refusal != nil {
		return *refusal, nil
	}
	grants, refusal := b.resolveHarnessGrants(ctx, principal, input.Permissions, tools)
	if refusal != nil {
		return *refusal, nil
	}
	permissions := grantKeys(grants)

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
	// The same tool↔permission coherence rule the HTTP POST/PATCH surface uses:
	// a declared tool whose required key the Harness does not hold would be
	// visible but never invocable.
	if err := domain.ValidateHarnessCoherence(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "incoherent bot harness: "+err.Error(),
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

// authorizeBotResource checks one bot/team resource key against the caller.
// It returns a ready model-facing refusal when denied.
func (b *ownerToolBackend) authorizeBotResource(ctx context.Context, principal access.Principal, key, resourceType, resourceID string) (agentcore.AgentToolResult, bool) {
	decision, err := b.bridge.Authorize(ctx, principal, key, access.Resource{
		TenantID: principal.TenantID, Type: resourceType, ID: resourceID,
	})
	if err != nil {
		result, _ := toolsurface.ErrorResult(toolsurface.CodeBackendFailed, toolsurface.Owner,
			"authorization failed: "+err.Error(), map[string]any{"permission": key})
		return result, false
	}
	if decision.Denied() {
		result, _ := toolsurface.ErrorResult(toolsurface.CodePermissionDenied, toolsurface.Owner,
			fmt.Sprintf("the caller lacks %s on %s %q", key, resourceType, resourceID),
			map[string]any{"permission": key, "reason": string(decision.Reason)})
		return result, false
	}
	return agentcore.AgentToolResult{}, true
}

func grantKeys(grants []access.Grant) []string {
	out := make([]string, 0, len(grants))
	for _, grant := range grants {
		out = append(out, grant.Key)
	}
	sort.Strings(out)
	return out
}

// resolveHarnessGrants turns a create/update request's permission intent into
// grants (T3). The three cases are deliberate:
//
//   - omitted permissions + non-empty tools: derive the keys every declared
//     tool needs (aggregate tools expand to all their action keys), require the
//     caller to hold each one, and grant it at the caller's own scope. A Bot
//     whose permissions are omitted therefore still gets the keys its tools
//     need instead of the deny-all trap.
//   - explicit empty permissions + non-empty tools: refuse with
//     invalid_arguments naming the keys, because the Bot would be unable to use
//     any declared tool.
//   - explicit permissions: the normal "grant ⊆ own, scope clamp all→tenant"
//     path.
func (b *ownerToolBackend) resolveHarnessGrants(ctx context.Context, principal access.Principal, requested *[]string, tools []string) ([]access.Grant, *agentcore.AgentToolResult) {
	if requested == nil {
		if len(tools) == 0 {
			return nil, nil
		}
		derived := botteam.ToolPermissionKeys(tools)
		effective, err := b.bridge.Effective(ctx, principal)
		if err != nil {
			return nil, ownerRefusalPtr(toolsurface.CodeBackendFailed,
				"read caller effective grants: "+err.Error(), nil)
		}
		grants := make([]access.Grant, 0, len(derived))
		for _, key := range derived {
			scope, held := effective.ScopeOf(key)
			if !held {
				return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
					fmt.Sprintf("cannot derive %s for the declared tools: the caller does not hold it", key),
					map[string]any{"permission": key})
			}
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
					"cannot grant the derived permissions: "+err.Error(), nil)
			}
		}
		return grants, nil
	}
	if len(*requested) == 0 && len(tools) > 0 {
		keys := botteam.ToolPermissionKeys(tools)
		return nil, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
			fmt.Sprintf("permissions is empty but tools %s are declared; the Bot would be unable to use any declared tool. Pass permissions including %s, or drop the tools",
				strings.Join(tools, ", "), strings.Join(keys, ", ")),
			map[string]any{"permissions": keys})
	}
	return b.resolveBotGrants(ctx, principal, requested)
}

// botHarness decodes a stored Bot's Harness; an unreadable document is an
// empty environment (the same fail-closed shape the runtime uses).
func botHarness(record store.BotRecord) botteam.Harness {
	var harness botteam.Harness
	if len(record.Harness) > 0 {
		_ = json.Unmarshal(record.Harness, &harness)
	}
	return harness
}

// effectiveBotPermissions is the Bot's effective narrowing: its account grants
// ∩ its Harness permissions. It falls back to the Harness list when the grant
// source cannot be read, so a list read never fails on one bot.
func (b *ownerToolBackend) effectiveBotPermissions(ctx context.Context, tenantID uuid.UUID, record store.BotRecord) []string {
	harness := botHarness(record)
	profile, err := b.store.GetProfile(ctx, tenantID, record.ProfileID)
	if err != nil {
		return append([]string(nil), harness.Context.Permissions...)
	}
	principal := access.Principal{
		TenantID: tenantID, AccountID: profile.AccountID, BotID: record.ID,
		HarnessPermissions: harness.Context.Permissions,
	}
	grants, err := b.bridge.Effective(ctx, principal)
	if err != nil {
		return append([]string(nil), harness.Context.Permissions...)
	}
	return grants.Keys()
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
	diagnostics, refusal := b.preflightRoster(ctx, tenantID, principal, team.Roster)
	if refusal != nil {
		return *refusal, nil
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
			"members": diagnostics,
		},
	})
}

type ownerUpdateTeamInput struct {
	TeamBotID        string                 `json:"teamBotId"`
	Name             string                 `json:"name"`
	Mission          string                 `json:"mission"`
	Roster           *[]botteam.RosterEntry `json:"roster"`
	ExpectedRevision *int64                 `json:"expectedRevision"`
}

// updateTeam re-seals a TeamBot, preserving the revision/content-hash CAS the
// create path uses. Only the fields present in the request change; an omitted
// roster or mission keeps the stored value.
func (b *ownerToolBackend) updateTeam(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	teamBotID := ""
	var probe struct {
		TeamBotID string `json:"teamBotId"`
	}
	if err := json.Unmarshal(raw, &probe); err == nil {
		teamBotID = strings.TrimSpace(probe.TeamBotID)
	}
	if teamBotID == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "teamBotId is required", nil)
	}
	if result, allowed := b.authorizeBotResource(ctx, principal, access.KeyTeamBotManage, "team_bot", teamBotID); !allowed {
		return result, nil
	}
	var input ownerUpdateTeamInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	current, err := b.store.GetTeamBot(ctx, tenantID, teamBotID)
	if err != nil {
		return ownerStoreResult("read team bot", err)
	}
	if current.Archived {
		return ownerRefusal(toolsurface.CodeConflict,
			fmt.Sprintf("team bot %q is archived", teamBotID), map[string]any{"teamBotId": teamBotID})
	}
	var stored []botteam.RosterEntry
	if err := json.Unmarshal(current.Roster, &stored); err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "decode stored roster: "+err.Error(), nil)
	}
	name := current.Name
	if trimmed := strings.TrimSpace(input.Name); trimmed != "" {
		name = trimmed
	}
	mission := current.Mission
	if trimmed := strings.TrimSpace(input.Mission); trimmed != "" {
		mission = trimmed
	}
	roster := stored
	if input.Roster != nil {
		roster = append([]botteam.RosterEntry(nil), (*input.Roster)...)
	}
	for index, seat := range roster {
		roster[index].BotID = strings.TrimSpace(seat.BotID)
		roster[index].Role = botteam.RosterRole(strings.TrimSpace(string(seat.Role)))
	}
	// Reconstruct the stored TeamBot from its persisted revision/hash so the
	// next Seal advances the revision strictly (create rev=1 -> update rev=2).
	// The decoder treats revision+hash as claims Validate checks against the
	// stored content, so a hand-edited row cannot pass as sealed.
	var team botteam.TeamBot
	storedWire, err := json.Marshal(map[string]any{
		"teamBotId": current.ID, "name": current.Name, "mission": current.Mission,
		"roster": stored, "revision": current.Revision, "hash": current.ContentHash,
	})
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode stored team bot: "+err.Error(), nil)
	}
	if err := json.Unmarshal(storedWire, &team); err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "decode stored team bot: "+err.Error(), nil)
	}
	if err := team.Validate(); err != nil {
		return ownerRefusal(toolsurface.CodeConflict,
			"stored team bot is sealed inconsistently: "+err.Error(), map[string]any{"teamBotId": teamBotID})
	}
	team.Name = name
	team.Mission = mission
	team.Roster = roster
	team.Seal()
	if err := team.Validate(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "invalid team bot: "+err.Error(),
			map[string]any{"teamBotId": teamBotID})
	}
	diagnostics, refusal := b.preflightRoster(ctx, tenantID, principal, team.Roster)
	if refusal != nil {
		return *refusal, nil
	}
	expected := current.Revision
	if input.ExpectedRevision != nil {
		expected = *input.ExpectedRevision
	}
	rosterJSON, err := json.Marshal(team.Roster)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode roster: "+err.Error(), nil)
	}
	updated, err := b.store.UpdateTeamBot(ctx, store.TeamBotRecord{
		TenantID: tenantID, ID: teamBotID, Name: team.Name, Mission: team.Mission,
		Roster: rosterJSON, Revision: int64(team.Revision()), ContentHash: team.Hash(),
	}, expected)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return ownerRefusal(toolsurface.CodeConflict,
				fmt.Sprintf("team bot %q revision moved (expected %d); re-read and retry", teamBotID, expected),
				map[string]any{"teamBotId": teamBotID, "expectedRevision": expected})
		}
		return ownerStoreResult("update team bot", err)
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "team_bot.update", map[string]any{
			"team_bot_id": updated.ID, "source": "owner_tool", "revision": updated.Revision,
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "team_bot", updated.ID, "err", err)
		}
	}
	return ownerJSONResult(map[string]any{
		"teamBot": map[string]any{
			"teamBotId": updated.ID, "name": updated.Name, "mission": updated.Mission,
			"roster": updated.Roster, "revision": updated.Revision,
			"members": diagnostics,
		},
	})
}

func (b *ownerToolBackend) archiveTeam(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	var input struct {
		TeamBotID string `json:"teamBotId"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	teamBotID := strings.TrimSpace(input.TeamBotID)
	if teamBotID == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "teamBotId is required", nil)
	}
	if result, allowed := b.authorizeBotResource(ctx, principal, access.KeyTeamBotManage, "team_bot", teamBotID); !allowed {
		return result, nil
	}
	if _, err := b.store.GetTeamBot(ctx, tenantID, teamBotID); err != nil {
		return ownerStoreResult("read team bot", err)
	}
	if err := b.store.ArchiveTeamBot(ctx, tenantID, teamBotID); err != nil {
		return ownerStoreResult("archive team bot", err)
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "team_bot.archive", map[string]any{
			"team_bot_id": teamBotID, "source": "owner_tool",
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "team_bot", teamBotID, "err", err)
		}
	}
	b.log.Info("owner tool archived team bot", "team_bot", teamBotID, "actor_bot", principal.BotID)
	return ownerJSONResult(map[string]any{"teamBotId": teamBotID, "archived": true})
}

// teamMemberDiagnostic is the per-member preflight answer (T5): which declared
// tools the member can actually invoke, and which it cannot.
type teamMemberDiagnostic struct {
	BotID          string   `json:"botId"`
	EffectiveTools []string `json:"effectiveTools"`
	UnusableTools  []string `json:"unusableTools"`
}

// preflightRoster authorizes every seat, refuses an archived member, and
// reports per-member tool usability. If every member is unusable the roster is
// refused outright, so a team cannot be sealed around members that can do
// nothing.
func (b *ownerToolBackend) preflightRoster(ctx context.Context, tenantID uuid.UUID, principal access.Principal, roster []botteam.RosterEntry) ([]teamMemberDiagnostic, *agentcore.AgentToolResult) {
	diagnostics := make([]teamMemberDiagnostic, 0, len(roster))
	usable := 0
	for _, seat := range roster {
		decision, err := b.bridge.Authorize(ctx, principal, access.KeyBotInvoke, access.Resource{
			TenantID: tenantID, Type: "bot", ID: seat.BotID,
		})
		if err != nil {
			refusal := ownerRefusalPtr(toolsurface.CodeBackendFailed, "authorize roster member: "+err.Error(), nil)
			return nil, refusal
		}
		if decision.Denied() {
			refusal := ownerRefusalPtr(toolsurface.CodePermissionDenied,
				fmt.Sprintf("cannot invoke roster member %q", seat.BotID),
				map[string]any{"botId": seat.BotID})
			return nil, refusal
		}
		member, err := b.store.GetBot(ctx, tenantID, seat.BotID)
		if err != nil {
			result, _ := ownerStoreResult("read roster member", err)
			return nil, &result
		}
		if member.Archived {
			refusal := ownerRefusalPtr(toolsurface.CodeConflict,
				fmt.Sprintf("roster member %q is archived", seat.BotID), map[string]any{"botId": seat.BotID})
			return nil, refusal
		}
		harness := botHarness(member)
		// Effective usability is account grants ∩ Harness narrowing, not the
		// Harness list alone: a key can be declared but revoked at the account.
		permissions := b.effectiveBotPermissions(ctx, tenantID, member)
		unusable, _, err := botteam.CheckToolPermissionCoherence(harness.Tools, permissions)
		if err != nil {
			refusal := ownerRefusalPtr(toolsurface.CodeBackendFailed,
				fmt.Sprintf("check roster member %q coherence: %v", seat.BotID, err), nil)
			return nil, refusal
		}
		unusableSet := make(map[string]bool, len(unusable))
		for _, tool := range unusable {
			unusableSet[tool] = true
		}
		effective := make([]string, 0, len(harness.Tools))
		for _, tool := range harness.Tools {
			if !unusableSet[tool] {
				effective = append(effective, tool)
			}
		}
		diagnostics = append(diagnostics, teamMemberDiagnostic{
			BotID: seat.BotID, EffectiveTools: effective, UnusableTools: unusable,
		})
		if len(unusable) < len(harness.Tools) || len(harness.Tools) == 0 {
			usable++
		}
	}
	if len(roster) > 0 && usable == 0 {
		refusal := ownerRefusalPtr(toolsurface.CodeInvalidArguments,
			"every roster member is unusable: none can invoke any of its declared tools. Grant the members their required permissions or seat a capable Bot",
			map[string]any{"members": diagnostics})
		return nil, refusal
	}
	return diagnostics, nil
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
		harness := botHarness(record)
		bots = append(bots, map[string]any{
			"botId": record.ID, "name": record.Name, "profileId": record.ProfileID.String(),
			"modelKind": record.ModelKind, "archived": record.Archived,
			"tools":       harness.Tools,
			"permissions": b.effectiveBotPermissions(ctx, tenantID, record),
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

// ownerPermissionView is one catalog row plus the caller's own scope (empty
// when the caller does not hold the key).
type ownerPermissionView struct {
	Key           string   `json:"key"`
	DisplayName   string   `json:"displayName"`
	Risk          string   `json:"risk"`
	AllowedScopes []string `json:"allowedScopes"`
	Held          bool     `json:"held"`
	HeldScope     string   `json:"heldScope,omitempty"`
}

// listPermissions (T1) returns the closed permission catalog joined with the
// caller's own effective grants. It is the discoverability entry the model needs
// before it can ask for or grant a key: without it the only option is guessing.
func (b *ownerToolBackend) listPermissions(ctx context.Context, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	if result, allowed := b.authorizeTenant(ctx, principal, access.KeyPermissionRead); !allowed {
		return result, nil
	}
	var input struct {
		Held *bool `json:"held"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	effective, err := b.bridge.Effective(ctx, principal)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "read caller effective grants: "+err.Error(), nil)
	}
	onlyHeld := input.Held != nil && *input.Held
	entries := make([]ownerPermissionView, 0, len(access.All()))
	for _, spec := range access.All() {
		scope, held := effective.ScopeOf(spec.Key)
		if onlyHeld && !held {
			continue
		}
		scopes := make([]string, 0, len(spec.AllowedScopes))
		for _, allowed := range spec.AllowedScopes {
			scopes = append(scopes, string(allowed))
		}
		view := ownerPermissionView{
			Key: spec.Key, DisplayName: spec.DisplayName, Risk: string(spec.Risk),
			AllowedScopes: scopes, Held: held,
		}
		if held {
			view.HeldScope = string(scope)
		}
		entries = append(entries, view)
	}
	heldKeys := effective.Keys()
	return ownerJSONResult(map[string]any{
		"permissions": entries,
		"count":       len(entries),
		"held":        heldKeys,
		"heldCount":   len(heldKeys),
		"catalogSize": len(access.All()),
	})
}

// ownerUpdateBotInput is the repair request. Every field but botId is optional;
// an omitted field keeps the stored value.
type ownerUpdateBotInput struct {
	BotID       string    `json:"botId"`
	Name        string    `json:"name"`
	Instruction string    `json:"instruction"`
	ModelKind   string    `json:"modelKind"`
	ProviderID  string    `json:"providerId"`
	ModelID     string    `json:"modelId"`
	Permissions *[]string `json:"permissions"`
	Tools       *[]string `json:"tools"`
}

// updateBot (T2) repairs an existing Bot in place. Changing the permission set
// additionally needs account.permission.grant, and reuses the create path's
// grant resolution (grant ⊆ own, scope all→tenant, identical audit rows).
func (b *ownerToolBackend) updateBot(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	var input ownerUpdateBotInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	botID := strings.TrimSpace(input.BotID)
	if botID == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "botId is required", nil)
	}
	if result, allowed := b.authorizeBotResource(ctx, principal, access.KeyBotManage, "bot", botID); !allowed {
		return result, nil
	}
	if input.Permissions != nil {
		// Changing a Bot's grants is the same privilege as creating them.
		if result, allowed := b.authorizeTenant(ctx, principal, access.KeyAccountPermissionGrant); !allowed {
			return result, nil
		}
	}
	current, err := b.store.GetBot(ctx, tenantID, botID)
	if err != nil {
		return ownerStoreResult("read bot", err)
	}
	if current.Archived {
		return ownerRefusal(toolsurface.CodeConflict,
			fmt.Sprintf("bot %q is archived; archive is one-way", botID), map[string]any{"botId": botID})
	}
	profile, err := b.store.GetProfile(ctx, tenantID, current.ProfileID)
	if err != nil {
		return ownerStoreResult("read bot profile", err)
	}
	// Replacing grants edits the Profile account's direct grants. That account is
	// only the Bot's own when the Bot's profile is exclusive: a shared profile
	// (two Bots on one profile) or a non-bot account (a human identity) would
	// have its grants revoked as a side effect. Refuse instead of silently
	// changing another identity's authority.
	if input.Permissions != nil {
		if refusal := b.requireExclusiveBotAccount(ctx, tenantID, botID, profile); refusal != nil {
			return *refusal, nil
		}
	}

	harness := botHarness(current)
	var model botteam.ModelRef
	if len(current.DefaultModel) > 0 {
		_ = json.Unmarshal(current.DefaultModel, &model)
	}

	// tools: an omitted field keeps the stored set; a supplied field replaces it.
	if input.Tools != nil {
		tools, refusal := b.resolveBotTools(input.Tools)
		if refusal != nil {
			return *refusal, nil
		}
		harness.Tools = tools
	}

	// permissions: an omitted field keeps the stored narrowing; a supplied field
	// is resolved exactly like create_bot (including T3 derivation/refusal).
	if input.Permissions != nil {
		grants, refusal := b.resolveHarnessGrants(ctx, principal, input.Permissions, harness.Tools)
		if refusal != nil {
			return *refusal, nil
		}
		harness.Context.Permissions = grantKeys(grants)
		if err := b.replaceBotGrants(ctx, tenantID, principal, profile.AccountID, botID, grants); err != nil {
			return ownerRefusal(toolsurface.CodeBackendFailed, "replace bot permissions: "+err.Error(), nil)
		}
	}

	if trimmed := strings.TrimSpace(input.Instruction); trimmed != "" {
		harness.Context.Instruction = trimmed
	}
	name := current.Name
	if trimmed := strings.TrimSpace(input.Name); trimmed != "" {
		name = trimmed
	}
	modelKind := current.ModelKind
	if trimmed := strings.TrimSpace(input.ModelKind); trimmed != "" {
		modelKind = trimmed
	}
	providerID := strings.TrimSpace(input.ProviderID)
	modelID := strings.TrimSpace(input.ModelID)
	if providerID != "" || modelID != "" {
		if providerID == "" || modelID == "" {
			return ownerRefusal(toolsurface.CodeInvalidArguments,
				"providerId and modelId must be supplied together", nil)
		}
		model = botteam.ModelRef{ProviderID: providerID, ModelID: modelID}
	}

	domain := botteam.Bot{
		ID: botID, Name: name, ProfileID: current.ProfileID,
		ModelKind: botteam.ModelKind(modelKind), DefaultModel: model, Harness: harness,
	}
	if err := domain.Validate(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "invalid bot: "+err.Error(),
			map[string]any{"botId": botID})
	}
	if err := domain.ValidateHarnessCoherence(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "incoherent bot harness: "+err.Error(),
			map[string]any{"botId": botID})
	}
	normalized := domain.Normalized()
	modelJSON, err := json.Marshal(model)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode default model: "+err.Error(), nil)
	}
	harnessJSON, err := json.Marshal(normalized.Harness)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode harness: "+err.Error(), nil)
	}
	updated, err := b.store.UpdateBot(ctx, store.BotRecord{
		TenantID: tenantID, ID: botID, Name: normalized.Name, ProfileID: current.ProfileID,
		ModelKind: string(normalized.ModelKind), DefaultModel: modelJSON, Harness: harnessJSON,
	}, current.Archived)
	if err != nil {
		return ownerStoreResult("update bot", err)
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "bot.update", map[string]any{
			"bot_id": updated.ID, "source": "owner_tool",
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "bot", updated.ID, "err", err)
		}
	}
	b.log.Info("owner tool updated bot", "bot", updated.ID, "actor_bot", principal.BotID,
		"permissions", len(normalized.Harness.Context.Permissions), "tools", len(normalized.Harness.Tools))
	return ownerJSONResult(map[string]any{
		"bot": map[string]any{
			"botId": updated.ID, "name": updated.Name, "profileId": updated.ProfileID.String(),
			"modelKind": updated.ModelKind, "defaultModel": model,
			"permissions": normalized.Harness.Context.Permissions,
			"tools":       normalized.Harness.Tools,
			"archived":    updated.Archived,
		},
	})
}

// requireExclusiveBotAccount guards replaceBotGrants: the replacement edits the
// Profile account's direct grants, so the account must belong to this Bot alone.
// It refuses (invalid_arguments, naming the shared profile) when:
//
//   - the account is not a bot account (a human/service login shares it);
//   - the account has more than one Profile (another identity path shares the
//     grant subject);
//   - another Bot in the tenant runs under the same Profile.
//
// The bot scan is the same bounded window the list surfaces use; a tenant with
// more bots than that window is already outside the owner tool's list ceiling.
func (b *ownerToolBackend) requireExclusiveBotAccount(ctx context.Context, tenantID uuid.UUID, botID string, profile store.ProfileRecord) *agentcore.AgentToolResult {
	account, err := b.store.GetAccount(ctx, tenantID, profile.AccountID)
	if err != nil {
		return ownerRefusalPtr(toolsurface.CodeBackendFailed,
			"read bot account: "+err.Error(), map[string]any{"botId": botID})
	}
	sharers := make([]string, 0, 2)
	if account.Kind != "bot" {
		sharers = append(sharers, fmt.Sprintf("account %q (kind %s)", account.Username, account.Kind))
	}
	profiles, err := b.store.ListProfilesForAccount(ctx, tenantID, profile.AccountID, ownerCandidateLimit)
	if err != nil {
		return ownerRefusalPtr(toolsurface.CodeBackendFailed,
			"list bot account profiles: "+err.Error(), map[string]any{"botId": botID})
	}
	for _, other := range profiles {
		if other.ID != profile.ID {
			sharers = append(sharers, "profile "+other.ID.String())
		}
	}
	records, err := b.store.ListBots(ctx, tenantID, true, ownerCandidateLimit)
	if err != nil {
		return ownerRefusalPtr(toolsurface.CodeBackendFailed,
			"list bots for the shared-account check: "+err.Error(), map[string]any{"botId": botID})
	}
	for _, record := range records {
		if record.ID == botID || record.ProfileID != profile.ID {
			continue
		}
		sharers = append(sharers, "bot "+record.ID)
	}
	if len(sharers) == 0 {
		return nil
	}
	return ownerRefusalPtr(toolsurface.CodeInvalidArguments,
		fmt.Sprintf("bot %q shares profile %s (account %s) with %s; update_bot cannot replace the account's grants without revoking theirs. Give the Bot a dedicated profile/account (create_bot does) or change grants through the identity API",
			botID, profile.ID.String(), profile.AccountID.String(), strings.Join(sharers, ", ")),
		map[string]any{
			"botId": botID, "profileId": profile.ID.String(),
			"accountId": profile.AccountID.String(), "sharedWith": sharers,
		})
}

// replaceBotGrants makes the Bot account's direct grants equal the requested
// set: unchanged keys stay, keys that are no longer wanted are revoked, missing
// keys are granted. Revokes and grants are audited with the same shape the
// create path uses.
func (b *ownerToolBackend) replaceBotGrants(ctx context.Context, tenantID uuid.UUID, principal access.Principal, accountID uuid.UUID, botID string, grants []access.Grant) error {
	wanted := make(map[string]access.Grant, len(grants))
	for _, grant := range grants {
		wanted[grant.Key] = grant
	}
	existing, err := b.store.ListPermissionGrants(ctx, tenantID, store.PermissionSubjectAccount, accountID, ownerCandidateLimit)
	if err != nil {
		return err
	}
	for _, row := range existing {
		if _, keep := wanted[row.PermissionKey]; keep {
			delete(wanted, row.PermissionKey)
			continue
		}
		if err := b.store.DeletePermissionGrant(ctx, tenantID, row.ID); err != nil {
			return err
		}
		if err := b.bridge.AuditGrant(ctx, tenantID, principal.AccountID, accountID,
			"revoke", "owner_tool", row.PermissionKey, row.Scope, "ok",
			map[string]any{"bot_id": botID, "source": "owner_tool"}); err != nil {
			b.log.Warn("owner tool: revoke audit failed", "bot", botID, "key", row.PermissionKey, "err", err)
		}
	}
	for _, grant := range grants {
		if _, missing := wanted[grant.Key]; !missing {
			continue
		}
		if _, err := b.store.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
			TenantID: tenantID, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
			SubjectID: accountID, PermissionKey: grant.Key, Scope: string(grant.Scope),
			GrantedBy: principal.AccountID,
		}); err != nil {
			return err
		}
		if err := b.bridge.AuditGrant(ctx, tenantID, principal.AccountID, accountID,
			"grant", "owner_tool", grant.Key, string(grant.Scope), "ok",
			map[string]any{"bot_id": botID, "source": "owner_tool"}); err != nil {
			b.log.Warn("owner tool: grant audit failed", "bot", botID, "key", grant.Key, "err", err)
		}
	}
	return nil
}

// archiveBot (T2) retires a mis-created identity one-way. The botId is not
// reusable, so an archived Bot must be retired, not silently left denied.
func (b *ownerToolBackend) archiveBot(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	var input struct {
		BotID string `json:"botId"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	botID := strings.TrimSpace(input.BotID)
	if botID == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "botId is required", nil)
	}
	if result, allowed := b.authorizeBotResource(ctx, principal, access.KeyBotManage, "bot", botID); !allowed {
		return result, nil
	}
	if _, err := b.store.GetBot(ctx, tenantID, botID); err != nil {
		return ownerStoreResult("read bot", err)
	}
	if err := b.store.ArchiveBot(ctx, tenantID, botID); err != nil {
		return ownerStoreResult("archive bot", err)
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "bot.archive", map[string]any{
			"bot_id": botID, "source": "owner_tool",
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "bot", botID, "err", err)
		}
	}
	b.log.Info("owner tool archived bot", "bot", botID, "actor_bot", principal.BotID)
	return ownerJSONResult(map[string]any{"botId": botID, "archived": true})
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
