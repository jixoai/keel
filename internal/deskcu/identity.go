// CU command identity injection for the Desk adapter (shared contract
// docs/cu-contract.md sections 11.7 and 11.8).
//
// The sidecar is a transport: it writes the model's command object verbatim.
// Keel's tool dispatch is the layer that knows the logical call and the
// deployment's single-task fallback, so it fills:
//
//   - command.task_id: the model-provided value wins; otherwise a task id
//     stamped on the execution context; otherwise DESK_CU_TASK_ID (a
//     single-task deployment). Keel never invents one from session_id,
//     run_id or request_id.
//   - command.idempotency_key (act.* only): the model-provided value wins;
//     otherwise a deterministic UUIDv5 over (task_id, logical action id). The
//     tool executor retries a failed call (Go error) with the same tool-call id,
//     so that retry reuses the key. A structured CU receipt such as E_TIMEOUT is
//     not a Go error: the model's next call is a new logical action with a new
//     id, so it must supply the original key to be a true retry. The key is NOT
//     derived from the command contents.
//
// When no task identity exists, nothing is injected: the Desk adapter then
// fails closed with a readable INVALID_ARGS/task_id_required. There is no
// fallback that fabricates identity.

package deskcu

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"

	"github.com/google/uuid"
)

// getenv is the environment seam; production reads the process environment.
var getenv = os.Getenv

const (
	maxTaskIDLength         = 128
	maxIdempotencyKeyLength = 128
	minIdempotencyKeyLength = 8
	// idempotencyNamespace seeds action keys. It is Keel's own logical-action
	// namespace, not a content hash and not Desk's request_id derivation.
	idempotencyNamespace = "https://desk.fde2e.local/cu/action/"
)

type taskIDKey struct{}
type actionIDKey struct{}

// WithTaskID stamps the stable "task + application/segment" identity on a tool
// execution context. Callers that own a task must set it; a zero value is a
// no-op, matching the contract's "no task identity" fail-closed state.
func WithTaskID(ctx context.Context, taskID string) context.Context {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return ctx
	}
	return context.WithValue(ctx, taskIDKey{}, taskID)
}

// TaskIDFromContext returns the stamped task identity, empty when absent.
func TaskIDFromContext(ctx context.Context) string {
	value, _ := ctx.Value(taskIDKey{}).(string)
	return strings.TrimSpace(value)
}

// WithActionID stamps a logical action identity. The agent tool executor always
// provides the tool-call id, so this is for callers that dispatch a CU command
// outside that loop (for example a future Captain wrapper).
func WithActionID(ctx context.Context, actionID string) context.Context {
	actionID = strings.TrimSpace(actionID)
	if actionID == "" {
		return ctx
	}
	return context.WithValue(ctx, actionIDKey{}, actionID)
}

// ActionIDFromContext returns the stamped action identity, empty when absent.
func ActionIDFromContext(ctx context.Context) string {
	value, _ := ctx.Value(actionIDKey{}).(string)
	return strings.TrimSpace(value)
}

// DeskAdapterConfigured reports whether the deployment's CU core is the Desk
// adapter, which is the only core that accepts command.task_id and
// command.idempotency_key. The legacy fde2e-cu reference core has a closed
// command union and must not receive these extension fields (contract section
// 11.7). Detection is explicit first (KEEL_CU_ADAPTER=desk|fde2e), then an
// exact executable basename in KEEL_CU_BIN. A directory that merely contains
// "desk-cu" in its path (an old build, a backup tree) is NOT a match, and a
// KEEL_CU_ARGS element is never treated as the executable: a wrapper launch
// must set KEEL_CU_ADAPTER=desk explicitly.
func DeskAdapterConfigured(lookup func(string) string) bool {
	if lookup == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(lookup("KEEL_CU_ADAPTER"))) {
	case "desk", "desk-cu", "desk_cu":
		return true
	case "fde2e", "fde2e-cu", "legacy":
		return false
	}
	return executableBase(lookup("KEEL_CU_BIN")) == "desk-cu"
}

// executableBase normalizes a path-like value to its lowercase basename without
// an .exe suffix. It accepts both slash styles so a configuration checked on
// one platform is not misread on another.
func executableBase(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = strings.ReplaceAll(value, `\`, "/")
	if index := strings.LastIndex(value, "/"); index >= 0 {
		value = value[index+1:]
	}
	return strings.TrimSuffix(strings.ToLower(value), ".exe")
}

// InjectToolArguments applies identity injection to the arguments of the
// keel.computer-use `computer_use` tool ({command, timeoutMs}). Arguments that
// are not shaped that way are returned untouched, so the sidecar keeps its
// single validation authority.
func InjectToolArguments(ctx context.Context, args json.RawMessage, callID string) (json.RawMessage, bool, error) {
	object, ok := decodeJSONObject(args)
	if !ok {
		return args, false, nil
	}
	command, ok := object["command"].(map[string]any)
	if !ok || command == nil {
		return args, false, nil
	}
	changed, err := injectIdentity(ctx, command, callID)
	if err != nil || !changed {
		return args, false, err
	}
	encoded, err := json.Marshal(object)
	if err != nil {
		return args, false, err
	}
	return encoded, true, nil
}

// StripDeskExtensionFields removes the Desk adapter extension fields from the
// keel.computer-use `computer_use` arguments when the deployment runs a legacy
// core. The reference `computer-adapter/0.1` closed command union does not
// accept them; forwarding a model-supplied value would make an otherwise valid
// command fail. It returns the original bytes when there is nothing to strip.
func StripDeskExtensionFields(args json.RawMessage) (json.RawMessage, bool, error) {
	object, ok := decodeJSONObject(args)
	if !ok {
		return args, false, nil
	}
	command, ok := object["command"].(map[string]any)
	if !ok || command == nil {
		return args, false, nil
	}
	changed := false
	for _, name := range []string{"task_id", "idempotency_key"} {
		if _, present := command[name]; present {
			delete(command, name)
			changed = true
		}
	}
	if !changed {
		return args, false, nil
	}
	encoded, err := json.Marshal(object)
	if err != nil {
		return args, false, err
	}
	return encoded, true, nil
}

// InjectCommandIdentity applies identity injection to a bare CU command object.
func InjectCommandIdentity(ctx context.Context, command json.RawMessage, callID string) (json.RawMessage, bool, error) {
	object, ok := decodeJSONObject(command)
	if !ok {
		return command, false, nil
	}
	changed, err := injectIdentity(ctx, object, callID)
	if err != nil || !changed {
		return command, false, err
	}
	encoded, err := json.Marshal(object)
	if err != nil {
		return command, false, err
	}
	return encoded, true, nil
}

// decodeJSONObject preserves number precision (json.Number) so re-encoding a
// command cannot corrupt an int64 window id or a large timestamp.
func decodeJSONObject(raw json.RawMessage) (map[string]any, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil || object == nil {
		return nil, false
	}
	return object, true
}

func injectIdentity(ctx context.Context, command map[string]any, callID string) (bool, error) {
	name, _ := command["name"].(string)
	name = strings.TrimSpace(name)
	if name == "" || (!strings.HasPrefix(name, "observe.") && !strings.HasPrefix(name, "act.")) {
		return false, nil
	}
	taskID := ""
	if raw, present := command["task_id"]; present {
		text, ok := raw.(string)
		if !ok {
			// A present non-string value is a malformed caller input; leave it
			// for the adapter's INVALID_ARGS instead of masking it.
			return false, nil
		}
		text = strings.TrimSpace(text)
		if text != "" {
			if !validTaskID(text) {
				return false, nil
			}
			taskID = text
		}
	}
	if taskID == "" {
		taskID = TaskIDFromContext(ctx)
	}
	if taskID == "" {
		taskID = strings.TrimSpace(getenv(EnvTaskID))
	}
	if !validTaskID(taskID) {
		// No usable identity: leave the command exactly as written so the
		// adapter fails closed with task_id_required. Never fabricate.
		return false, nil
	}
	changed := false
	if commandTaskID(command) == "" {
		command["task_id"] = taskID
		changed = true
	}
	if !strings.HasPrefix(name, "act.") {
		return changed, nil
	}
	if raw, present := command["idempotency_key"]; present {
		switch typed := raw.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return changed, nil
			}
			// An empty string is "absent", not a caller decision worth keeping.
		default:
			// A malformed value is the adapter's INVALID_ARGS to report; do not
			// overwrite a caller's explicit (even wrong) input.
			return changed, nil
		}
	}
	actionID := strings.TrimSpace(callID)
	if actionID == "" {
		actionID = ActionIDFromContext(ctx)
	}
	if actionID == "" {
		return changed, nil
	}
	command["idempotency_key"] = actionKey(taskID, actionID)
	return true, nil
}

// ToolTaskID reads the stable task identity from a `computer_use` tool
// argument object ({command:{...,task_id}}). It is used only to annotate an
// in-flight call and a stop result; when absent the adapter still fails closed.
func ToolTaskID(args json.RawMessage) string {
	object, ok := decodeJSONObject(args)
	if !ok {
		return ""
	}
	command, ok := object["command"].(map[string]any)
	if !ok || command == nil {
		return ""
	}
	return commandTaskID(command)
}

// ResolveTaskID resolves the task identity used for a CU stop result with the
// contract's precedence: model command.task_id, then the stamped execution
// context (deskcu.WithTaskID), then DESK_CU_TASK_ID. It never fabricates one.
func ResolveTaskID(ctx context.Context, args json.RawMessage) string {
	if id := ToolTaskID(args); id != "" {
		return id
	}
	if id := TaskIDFromContext(ctx); id != "" {
		return id
	}
	return strings.TrimSpace(getenv(EnvTaskID))
}

// ToolCommandName reads the CU command name from a `computer_use` argument
// object ({command:{name}}). It is empty when the argument is not shaped that
// way; the sidecar remains the validation authority.
func ToolCommandName(args json.RawMessage) string {
	object, ok := decodeJSONObject(args)
	if !ok {
		return ""
	}
	command, ok := object["command"].(map[string]any)
	if !ok || command == nil {
		return ""
	}
	name, _ := command["name"].(string)
	return strings.TrimSpace(name)
}

// ReadOnlyCommand reports the closed read-only command families that remain
// usable while a session is latched. The Desk contract keeps observation
// available after a stop/takeover ("观察类仍可用"); mutating act.* commands do
// not pass the gate.
func ReadOnlyCommand(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	return strings.HasPrefix(name, "observe.") || strings.HasPrefix(name, "meta.")
}

func commandTaskID(command map[string]any) string {
	value, _ := command["task_id"].(string)
	return strings.TrimSpace(value)
}

func validTaskID(taskID string) bool {
	return taskID != "" && len(taskID) <= maxTaskIDLength
}

// actionKey returns the stable UUIDv5 idempotency key for one logical action.
func actionKey(taskID, actionID string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(idempotencyNamespace+taskID+"/"+actionID)).String()
}

// ValidIdempotencyKey reports the contract's 8..128 character range. It is used
// by tests and by a caller that wants to explain a pre-flight rejection; the
// adapter remains the authority that fails closed.
func ValidIdempotencyKey(key string) bool {
	return len(key) >= minIdempotencyKeyLength && len(key) <= maxIdempotencyKeyLength
}
