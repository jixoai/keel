package toolsurface

import (
	"context"
	"encoding/json"

	"github.com/jixoai/keel/internal/agentcore"
)

// OwnerBackend is the product-layer adapter behind the model-facing `owner`
// tool. The tool itself is harness-owned so its schema and action vocabulary do
// not drift; the backend owns the identity writes.
type OwnerBackend interface {
	Invoke(ctx context.Context, action string, args json.RawMessage) (agentcore.AgentToolResult, error)
}

var ownerActions = []string{
	ActionCreateBot, ActionUpdateBot, ActionArchiveBot,
	ActionCreateTeam, ActionUpdateTeam, ActionArchiveTeam,
	ActionListBots, ActionListTeams, ActionListPermissions, ActionConfigureCU,
	ActionListSessions,
}

// OwnerActions returns the owner tool's closed action set. It is exported for
// the product-layer feedback that names the set in hints and for discovery
// tests; the returned slice is a copy.
func OwnerActions() []string {
	return append([]string(nil), ownerActions...)
}

const ownerToolDescription = "Owner administration over a closed action set: create_bot, update_bot, archive_bot, " +
	"create_team, update_team, archive_team, list_bots, list_teams, list_permissions, configure_cu, list_sessions. These are the ONLY supported " +
	"operations. Not supported -> use: delete/remove a Bot or Team -> archive_bot/archive_team; modify an existing " +
	"Bot (name, instruction, tools, permissions, model) -> update_bot, NEVER create_bot with an existing botId; rename " +
	"or re-seal a team -> update_team; grant or revoke a permission -> update_bot/create_bot with permissions; discover " +
	"permission keys -> list_permissions; find a Bot/Team handle -> list_bots/list_teams; initialize the computer-use " +
	"workspace baseline -> configure_cu (it configures, it never executes screen or input actions). " +
	"Every refusal the tool composes carries hint and, when another action can fix it, next_action {tool, action, " +
	"example} with a complete example object; schema-shape errors rejected before the tool runs carry only the " +
	"field-level message. Every successful mutation carries state {changed, values}: create_bot/update_bot include " +
	"the effective tools and permissions, team updates include revision, archive results report {id, archived} only. " +
	"Example error: create_bot on an existing botId returns conflict, hint \"botId ... already exists; use " +
	"update_bot ...\", next_action update_bot {action:\"update_bot\", botId:\"...\"}; the example omits permissions " +
	"because permissions replaces the stored set, so when you pass it include every key the Bot already holds plus " +
	"the new ones. " +
	"Example success: update_bot returns state {changed:[\"permissions\"], values:{botId, tools, effectivePermissions}}. " +
	"list_permissions {held?} returns the catalog with display names, risk, scopes and whether the caller holds each " +
	"key (held:true filters to the caller's subset); call it first. " +
	"create_bot {name, instruction?, botId?, modelKind?, providerId?, modelId?, permissions?, tools?} provisions an " +
	"independent bot account, Role and Profile, then the Bot. The model defaults to the caller Bot's default; tools " +
	"default to the builtin set. Empty permissions are DENY-ALL, not inheritance: permissions [] with declared tools " +
	"is refused (the Bot could see but never invoke). When permissions is omitted and tools is non-empty the tool " +
	"derives the needed keys (read->file.read, write/edit->file.write, bash->shell.exec) and intersects them with the " +
	"caller's own grants; a tool outside the builtin catalog (media/plugin extras) has no derivable key, so requesting " +
	"one with permissions omitted is refused and the permissions must be listed explicitly. A requested permission " +
	"must already be in the caller's effective grants; a Bot cannot grant more than it holds. " +
	"update_bot {botId, tools?, permissions?, instruction?, name?, modelKind?, providerId?, modelId?} repairs an " +
	"existing Bot in place (no new botId). Changing permissions additionally requires account.permission.grant, and " +
	"each grant must be within the caller's own set; the Bot's profile/account must be exclusive, because a profile " +
	"shared with another Bot is refused (replacing its account grants would revoke the other Bot's). " +
	"archive_bot {botId} retires a mis-created identity one-way; archived Bots stay readable and refuse new Sessions. " +
	"configure_cu {idempotencyKey?, runId?, expectedRevision?, deskProfiles?, teamBotId?, name?, mission?, roster?} " +
	"initializes the computer-use workspace baseline as one idempotent step. The Owner Bot must resolve to a real " +
	"text model (modelKind text, provider family llm; the fake/fake placeholder is visibility only) and the caller " +
	"needs cu.configure. It reconciles the Owner Bot's model-facing tool surface, ensures the default TeamBot " +
	"(default id cu-workspace; default roster seats the Owner Bot as captain; an explicit roster follows the same " +
	"captain/member rules as create_team), reports local ASR/TTS readiness from the existing tts/stt model views and " +
	"speech tools, and ensures Desk App Profiles through the local Desk CU API with mode ensure and revision-bearing " +
	"idempotency keys. deskProfiles defaults to [\"default\"]; built-in example ids may be requested and are read with " +
	"GET /profiles/examples first. A Desk failure restores each Desk profile this run changed and then rolls the Keel " +
	"writes back; a repeated run with the same runId and unchanged state is a no-op. The default team seats the " +
	"seeded Owner Bot, which excludes CU execution tools; configure_cu reports cuCapable=false until a CU-capable " +
	"captain or member is seated. It never executes screen/input actions. " +
	"create_team {name, mission, roster:[{botId, role}], teamBotId?} seals a roster of existing, invocable Bots " +
	"(role is captain or member; at least one captain); an omitted roster seats the calling Bot as captain. " +
	"create_team returns per-member diagnostics {botId, effectiveTools, unusableTools, missingPermissions} and refuses " +
	"if every member is unusable. update_team {teamBotId, roster?, mission?, name?, expectedRevision?} re-seals a team " +
	"(CAS on revision). archive_team {teamBotId} retires a team one-way. list_bots {includeArchived?, limit?} returns " +
	"each Bot with its tools and effective permissions; list_teams {includeArchived?, limit?}. " +
	"list_sessions {botId?, limit?, includeArchived?} returns the sessions the caller can see (bounded, newest " +
	"updatedAt first), optionally only those owned by botId; it is read-only and counts only rows whose session.read " +
	"relation the caller holds, so a caller without session.read or without a relation on a session cannot see it."

const ownerSchemaExtra = `, "name":{"type":"string"}, "instruction":{"type":"string"}, ` +
	`"botId":{"type":"string","description":"Target Bot handle. update_bot/archive_bot address it; list_sessions filters to it when present; create_bot may name it."}, ` +
	`"modelKind":{"type":"string"}, "providerId":{"type":"string"}, "modelId":{"type":"string"}, ` +
	`"permissions":{"type":"array","items":{"type":"string"},"description":"Empty means deny-all: a Bot with tools but no permissions cannot use them."}, ` +
	`"tools":{"type":"array","items":{"type":"string"}}, ` +
	`"mission":{"type":"string"}, ` +
	`"roster":{"type":"array","items":{"type":"object","properties":{"botId":{"type":"string"},"role":{"type":"string"}},` +
	`"required":["botId","role"]}}, "teamBotId":{"type":"string"}, ` +
	`"expectedRevision":{"type":"integer","minimum":0,"description":"update_team: CAS revision. configure_cu: optional Desk profiles document revision precondition (0 or omitted means no precondition; a positive value must equal the current document revision). Per-profile expected revisions are always re-read and never copied from this field."}, ` +
	`"held":{"type":"boolean","description":"list_permissions: return only the caller's own held keys."}, ` +
	`"hostExec":{"type":"object","description":"create_bot/update_bot: optional Bot-scope shell.host_exec policy. Omitted = no row (inherits tenant default all-open); a requested policy must be narrower-or-equal than the caller's own effective policy.","properties":{"default":{"type":"string","enum":["allow","deny"]},"rules":{"type":"array","items":{"type":"object","properties":{"mode":{"type":"string","enum":["allow","deny","guardian"]},"name":{"type":"string"},"pattern":{"type":"string"},"alias":{"type":"string"},"executable":{"type":"string"}},"required":["mode"]}},"consent":{"type":"string","description":"update_bot loosening only: operator-answered approval decision id"},"requestId":{"type":"string","description":"update_bot loosening only: idempotency key of the approval request"}},"required":["default"]}, ` +
	`"idempotencyKey":{"type":"string","description":"configure_cu: caller-supplied idempotency key for the whole initialization."}, ` +
	`"runId":{"type":"string","description":"configure_cu: stable run identity (max 24 chars) used in Desk idempotency keys; omitted means idempotencyKey, then a deterministic per-tenant id."}, ` +
	`"deskProfiles":{"type":"array","items":{"type":"string"},"description":"configure_cu: Desk profile ids to ensure; omit for [\"default\"]. Built-in example ids are read from GET /profiles/examples first."}, ` +
	`"includeArchived":{"type":"boolean"}, "limit":{"type":"integer","minimum":0}`

func ownerSchema() json.RawMessage {
	return schemaWithActions(ownerActions, ownerSchemaExtra)
}

// ownerValidationSchema is what the harness enforces. Action stays a plain
// string so an out-of-set call reaches the owner backend and returns its typed
// envelope (availableActions, hint, next_action); the advertised ownerSchema
// keeps the enum so the model still sees the capability boundary.
func ownerValidationSchema() json.RawMessage {
	return schema(ownerSchemaExtra)
}

// NewOwnerTool builds the aggregate owner tool. The backend may be nil in a
// deployment that does not serve the product layer; the tool then answers
// not_wired instead of disappearing.
func NewOwnerTool(backend OwnerBackend) agentcore.AgentTool {
	return &actionTool{
		name:             Owner,
		description:      ownerToolDescription,
		schema:           ownerSchema(),
		validationSchema: ownerValidationSchema(),
		actions:          ownerActions,
		// The owner refusal vocabulary is richer than the generic unknown_action
		// helper: it carries a hint and next_action naming the repair. Delegate
		// an out-of-set action to the backend so the model gets that envelope.
		unknownToRun: true,
		// Creating an account/profile/bot chain is a multi-write identity
		// mutation. Keeping the batch sequential prevents two creates from
		// racing each other inside one model turn.
		sequential: true,
		run: func(ctx context.Context, action string, raw json.RawMessage) (agentcore.AgentToolResult, error) {
			if backend == nil {
				return notWired(Owner, "no owner backend is wired in this deployment")
			}
			return backend.Invoke(ctx, action, raw)
		},
	}
}
