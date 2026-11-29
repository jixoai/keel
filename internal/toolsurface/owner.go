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

var ownerActions = []string{ActionCreateBot, ActionCreateTeam, ActionListBots, ActionListTeams}

const ownerToolDescription = "Owner administration: create and list the tenant's Bots and TeamBots. " +
	"create_bot {name, instruction?, botId?, modelKind?, providerId?, modelId?, permissions?, tools?} " +
	"provisions an independent bot account, Role and Profile, then the Bot; the model defaults to the caller Bot's " +
	"default model, tools default to the builtin set, and permissions default to none. A requested permission must " +
	"already be in the caller's effective grants; a Bot cannot grant more than it holds. " +
	"create_team {name, mission, roster:[{botId, role}], teamBotId?} seals a roster of existing, invocable Bots " +
	"(role is captain or member; at least one captain); an omitted roster seats the calling Bot as captain. " +
	"list_bots {includeArchived?, limit?}; list_teams {includeArchived?, limit?}. " +
	"Registration of this product extra is what gives the Owner Bot a model-callable path; every action is " +
	"permission-gated like any other tool."

func ownerSchema() json.RawMessage {
	return schema(`, "name":{"type":"string"}, "instruction":{"type":"string"}, "botId":{"type":"string"}, ` +
		`"modelKind":{"type":"string"}, "providerId":{"type":"string"}, "modelId":{"type":"string"}, ` +
		`"permissions":{"type":"array","items":{"type":"string"}}, "tools":{"type":"array","items":{"type":"string"}}, ` +
		`"mission":{"type":"string"}, ` +
		`"roster":{"type":"array","items":{"type":"object","properties":{"botId":{"type":"string"},"role":{"type":"string"}},` +
		`"required":["botId","role"]}}, "teamBotId":{"type":"string"}, ` +
		`"includeArchived":{"type":"boolean"}, "limit":{"type":"integer","minimum":0}`)
}

// NewOwnerTool builds the aggregate owner tool. The backend may be nil in a
// deployment that does not serve the product layer; the tool then answers
// not_wired instead of disappearing.
func NewOwnerTool(backend OwnerBackend) agentcore.AgentTool {
	return &actionTool{
		name:        Owner,
		description: ownerToolDescription,
		schema:      ownerSchema(),
		actions:     ownerActions,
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
