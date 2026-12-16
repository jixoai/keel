package toolsurface

import (
	"context"
	"encoding/json"

	"github.com/jixoai/keel/internal/agentcore"
)

// Sandbox is the product extra tool behind the sandbox capability (change
// keel-sandbox). It is not one of the constant eleven builtin tools: the
// product layer registers it, and the permission map gates every action.
//
// The tool is deliberately a thin contract: the backend owns definitions,
// admission and execution. It never sees a raw gbash type.
const Sandbox = "sandbox"

// SandboxBackend is the product-layer adapter behind the `sandbox` tool.
type SandboxBackend interface {
	Invoke(ctx context.Context, action string, args json.RawMessage) (agentcore.AgentToolResult, error)
}

var sandboxActions = []string{ActionList, ActionCreate, ActionUpdate, ActionDelete, ActionRun, ActionDecide}

const sandboxToolDescription = "Sandbox devices: named, tenant-scoped capability views (host directories virtualized " +
	"read-only, a command view, ENV and quota). A sandbox is NOT the Bot workspace: /workspace is the Bot's private " +
	"disk and a sandbox run does not mount it. Content moves only through the explicit transfer primitive (a later " +
	"slice); a sandbox is the shared medium a Bot can pass to another Bot by reference. " +
	"Actions: " +
	"list {} returns the tenant's sandboxes (owner, mounts, command names, ENV keys and quota; never ENV values). " +
	"create {name, kind: host|virtual|root, mounts:[{point,hostPath,readOnly}], files:{default: allow|deny, rules:[{mode: allow|deny|guardian, path, alias?}]}, " +
	"commands:{default: allow|deny, rules:[{mode: allow|deny|guardian, name, executable?, alias?}]}, env, quota:{cpuMillis,memoryBytes,diskBytes,maxConcurrency,maxCommandBytes,maxOutputBytes,runTimeoutMs}, guardianTimeoutMs} " +
	"creates a sandbox owned by the caller; a host sandbox maps a host directory inside the deployment's host roots, " +
	"read-only, and may map a command rule with executable set to an allowlisted host binary (an explicit host capability). " +
	"An operator may explicitly map a shell/interpreter too; the default root template does not include one. " +
	"File and command rules constrain the gbash view, translated argv and cwd; they do not confine the mapped binary's own syscalls, " +
	"so an executable mapping is a trusted capability. " +
	"kind root derives its host roots and mapped commands from the deployment catalog and must be named root. " +
	"update {sandbox, ...same definition} replaces a sandbox the caller owns. delete {sandbox}. " +
	"run {sandbox, command, timeoutMs?} executes a shell script inside the sandbox's command view " +
	"(gbash shell; a command rule with executable runs that host binary as an explicit capability) and returns exit code, " +
	"bounded stdout/stderr and typed denials. A command outside the command view, a path outside the mounts, a write to a " +
	"read-only device and a guardian request without an allow decision are all typed denials; a guardian timeout denies by default. " +
	"decide {requestId, decision: allow|deny, reason?} answers a pending guardian request; only the owning Parent " +
	"Bot/account in the session the request was sent to may decide, and an answer after the deadline is refused as stale."

func sandboxSchema() json.RawMessage {
	return schema(`, "sandbox":{"type":"string"}, "name":{"type":"string"}, "kind":{"type":"string"}, ` +
		`"mounts":{"type":"array","items":{"type":"object","properties":{"point":{"type":"string"},"hostPath":{"type":"string"},"readOnly":{"type":"boolean"}}}}, ` +
		`"files":{"type":"object","properties":{"default":{"type":"string"},"rules":{"type":"array","items":{"type":"object","properties":{"mode":{"type":"string"},"path":{"type":"string"},"alias":{"type":"string"}}}}}}, ` +
		`"commands":{"type":"object","properties":{"default":{"type":"string"},"rules":{"type":"array","items":{"type":"object","properties":{"mode":{"type":"string"},"name":{"type":"string"},"executable":{"type":"string"},"alias":{"type":"string"}}}}}}, ` +
		`"env":{"type":"object"}, ` +
		`"quota":{"type":"object","properties":{"cpuMillis":{"type":"integer"},"memoryBytes":{"type":"integer"},"diskBytes":{"type":"integer"},"maxConcurrency":{"type":"integer"},"maxCommandBytes":{"type":"integer"},"maxOutputBytes":{"type":"integer"},"runTimeoutMs":{"type":"integer"}}}, ` +
		`"guardianTimeoutMs":{"type":"integer"}, "requestId":{"type":"string"}, "decision":{"type":"string","enum":["allow","deny"]}, "reason":{"type":"string"}, ` +
		`"command":{"type":"string"}, "timeoutMs":{"type":"integer","minimum":0}`)
}

// NewSandboxTool builds the aggregate sandbox tool. The backend may be nil in a
// deployment that does not serve the product layer; the tool then answers
// not_wired instead of disappearing.
func NewSandboxTool(backend SandboxBackend) agentcore.AgentTool {
	return &actionTool{
		name:        Sandbox,
		description: sandboxToolDescription,
		schema:      sandboxSchema(),
		actions:     sandboxActions,
		// A definition write and a run are ordered facts: a create followed by a
		// run must not race inside one model turn.
		sequential: true,
		run: func(ctx context.Context, action string, raw json.RawMessage) (agentcore.AgentToolResult, error) {
			if backend == nil {
				return notWired(Sandbox, "no sandbox backend is wired in this deployment")
			}
			return backend.Invoke(ctx, action, raw)
		},
	}
}
