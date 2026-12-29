// Package toolsurface defines the harness-owned, constant model tool surface.
//
// The model sees exactly eleven builtin tools (bash, read, write, edit, mcp,
// skills, tasks, agent, approve, notify, creation) plus whatever approved
// plugins declare in provides.tools and whatever product extras the product
// layer registers (media/decision, super-agent report/ask, owner). Dynamic
// capabilities enter through an aggregate tool's action, never by registering a
// new builtin tool name: adding an MCP server, a skill or a task must not change
// the builtin tool manifest (and therefore its hash). Tool names from the v1
// surface (spawn_subagent, creation_*, skill, clock/echo, mcp__<server>__<tool>)
// are deleted, with no aliases or shims.
package toolsurface

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jixoai/keel/internal/agentcore"
)

// Builtin tool names. This list is the contract: the model-visible builtin set
// is exact, not a minimum.
const (
	Bash     = "bash"
	Read     = "read"
	Write    = "write"
	Edit     = "edit"
	MCP      = "mcp"
	Skills   = "skills"
	Tasks    = "tasks"
	Agent    = "agent"
	Approve  = "approve"
	Notify   = "notify"
	Creation = "creation"
	// Owner is the product extra that lets the tenant's Owner Bot create the
	// rest of the roster. It is not one of the eleven builtin tools: the
	// product layer registers it, and the permission map gates every action.
	Owner = "owner"
)

// Action names, in the closed sets of the tool-surface spec.
const (
	ActionRun  = "run"
	ActionJobs = "jobs"
	// ActionCheckpoint is the explicit capture trigger of the checkpoint/manual
	// policies: it settles the session's pending workspace changes as one
	// fs.capture, without ending the run or starting a command.
	ActionCheckpoint = "checkpoint"
	ActionList       = "list"
	ActionDelete     = "delete"
	ActionDesc       = "describe"
	ActionCall       = "call"
	ActionLs         = "ls"
	ActionView       = "view"
	ActionManage     = "manage"
	ActionSources    = "sources"
	ActionCreate     = "create"
	ActionUpdate     = "update"
	ActionDecide     = "decide"
	ActionAttach     = "attach"
	ActionDetach     = "detach"
	ActionClose      = "close"
	ActionShow       = "show"
	ActionNote       = "note"
	ActionSpawn      = "spawn"
	ActionFork       = "fork"
	ActionResume     = "resume"
	ActionCancel     = "cancel"
	ActionStatus     = "status"
	ActionConfirm    = "confirm"
	ActionPrompt     = "prompt"
	ActionChoice     = "choice"
	ActionPush       = "push"
	ActionAck        = "ack"
	ActionCatalog    = "catalog"
	ActionScaffold   = "scaffold"
	ActionRead       = "read"
	ActionWrite      = "write"
	ActionValidate   = "validate"
	ActionInstall    = "install"
	ActionRemove     = "remove"
	// Owner tool actions. They are verb-first because one aggregate tool owns
	// two resources: create_bot/list_bots and create_team/list_teams.
	ActionCreateBot   = "create_bot"
	ActionUpdateBot   = "update_bot"
	ActionArchiveBot  = "archive_bot"
	ActionCreateTeam  = "create_team"
	ActionUpdateTeam  = "update_team"
	ActionArchiveTeam = "archive_team"
	ActionListBots    = "list_bots"
	ActionListTeams   = "list_teams"
	// ActionListPermissions is the closed permission catalog plus the caller's
	// own held subset: the discoverability entry the model needs before it can
	// ask for or grant a key.
	ActionListPermissions = "list_permissions"
	// ActionListSessions enumerates the caller-visible sessions, optionally
	// filtered to one Bot handle (issue jixoai/keel#716). Read-only; the
	// runtime relation filter decides which rows are visible.
	ActionListSessions = "list_sessions"
	// ActionConfigureCU initializes the computer-use workspace baseline (Keel
	// model/team configuration plus the Desk App Profile defaults). It is a
	// configuration action, never a CU execution path.
	ActionConfigureCU = "configure_cu"
)

// Typed error codes carried in a failed tool result's structured content.
const (
	CodeUnknownAction    = "unknown_action"
	CodeNotImplemented   = "not_implemented"
	CodeInvalidArguments = "invalid_arguments"
	CodeNotFound         = "not_found"
	CodePluginDisabled   = "plugin_disabled"
	CodeNotWired         = "not_wired"
	CodeRunScopeMissing  = "run_scope_missing"
	CodeBackendFailed    = "backend_error"
	// CodeCapacity is the typed "not now" refusal of a group/tenant slot. It
	// mirrors the HTTP 429 + Retry-After (W2's admission vocabulary); the model
	// can read retryAfterMs and decide whether to wait.
	CodeCapacity = "capacity_exhausted"
	// CodeForkSnapshotMissing reports a fork origin whose file view is not an
	// exact captured snapshot. Forking there would invent a file view.
	CodeForkSnapshotMissing = "fork_snapshot_missing"
	// Sub-agent mode refusals (change keel-collab-subagent). The codes are the
	// mode contract's own vocabulary, returned unchanged by the Host and both
	// entry points.
	CodeSubagentDepthExceeded    = "subagent_depth_exceeded"
	CodeSubagentChildrenExceeded = "subagent_children_exceeded"
	CodeSubagentLinkInvalid      = "subagent_link_invalid"
	CodeSubagentMaxDepthWidened  = "subagent_max_depth_widened"
	CodePermissionDenied         = "permission_denied"
	// CodeMCPApprovalRequired is the typed refusal of a destructive MCP tool on
	// the model path when no approval seam is wired: the call is never executed
	// without an explicit human decision.
	CodeMCPApprovalRequired = "mcp_approval_required"
	// CodeMCPApprovalDenied is the typed refusal when the approval seam refused
	// (or could not complete) the decision. The tool was not executed.
	CodeMCPApprovalDenied = "mcp_approval_denied"
)

// actionInput is the envelope every aggregate tool parses.
type actionInput struct {
	Action string `json:"action"`
}

// actionTool is one aggregate tool with a closed action set. Most aggregate
// schemas leave action a plain string so an unknown action reaches Execute and
// gets a typed unknown_action result with the available list. A tool whose
// advertised schema uses an enum (owner) supplies validationSchema: the model
// still sees the capability boundary, while the registry lets an out-of-set
// call reach the tool's own typed envelope instead of replacing it with a
// generic validation error. Tools that compose that envelope in the backend
// (owner) also set unknownToRun.
type actionTool struct {
	name             string
	description      string
	schema           json.RawMessage
	validationSchema json.RawMessage
	actions          []string
	sequential       bool
	unknownToRun     bool
	run              func(ctx context.Context, action string, args json.RawMessage) (agentcore.AgentToolResult, error)
}

func (t *actionTool) Name() string            { return t.name }
func (t *actionTool) Description() string     { return t.description }
func (t *actionTool) Schema() json.RawMessage { return t.schema }

// ValidationSchema implements agenttool.ArgumentValidator: when set, the
// harness validates against this schema, not the advertised enum.
func (t *actionTool) ValidationSchema() json.RawMessage {
	if len(t.validationSchema) > 0 {
		return t.validationSchema
	}
	return t.schema
}

func (t *actionTool) ExecutionMode() agentcore.ToolExecutionMode {
	if t.sequential {
		return agentcore.ToolExecutionSequential
	}
	return agentcore.ToolExecutionParallel
}

func (t *actionTool) Execute(ctx context.Context, callID string, args json.RawMessage, _ agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	// The call id is the correlation key a progress frame echoes (P4.5): tools
	// that can receive out-of-band frames read it from the context.
	ctx = agentcore.WithToolCallID(ctx, callID)
	var input actionInput
	if err := json.Unmarshal(args, &input); err != nil {
		return ErrorResultWithFeedback(CodeInvalidArguments, t.name,
			" arguments are not valid JSON: "+err.Error(), nil,
			ToolFeedback{Hint: fmt.Sprintf(
				"%s arguments MUST be a JSON object with an action field; see the tool description for per-action examples.", t.name)})
	}
	if input.Action == "" {
		return unknownAction(t.name, input.Action, t.actions)
	}
	for _, action := range t.actions {
		if action == input.Action {
			return t.run(ctx, input.Action, args)
		}
	}
	if t.unknownToRun {
		// The backend owns the refusal vocabulary (owner: hint + next_action
		// naming the repair, not just the list of valid actions).
		return t.run(ctx, input.Action, args)
	}
	return unknownAction(t.name, input.Action, t.actions)
}

// schema builds a small top-level schema. Action-specific fields stay
// additionalProperties=true so the action router, not the generic validator,
// owns the closed-set error.
func schema(extra string) json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","description":"The action to run."}` + extra + `},"required":["action"],"additionalProperties":true}`)
}

// schemaWithActions is schema plus an explicit enum of the tool's closed action
// set. The enum is the model's capability boundary: the model sees exactly
// which actions exist before its first call. Tools that use it MUST also supply
// a validation schema (see actionTool.validationSchema): generic validation
// cannot produce the tool's typed unknown_action envelope.
func schemaWithActions(actions []string, extra string) json.RawMessage {
	encoded, _ := json.Marshal(actions)
	return json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":` +
		string(encoded) + `,"description":"The action to run; this set is closed."}` + extra +
		`},"required":["action"],"additionalProperties":true}`)
}
