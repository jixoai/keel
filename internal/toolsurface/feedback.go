package toolsurface

// Tool feedback contract (issue #158).
//
// A tool result is not just a payload: it is the model's only evidence about
// what happened and what it may do next. The contract is additive on purpose:
//
//   - hint        one actionable sentence explaining why this happened and
//     what to do next (always present on an error);
//   - next_action one model-callable action plus a copy-pasteable example
//     (present whenever a different action can fix the call);
//   - state       the success contract: what changed and the effective values
//     (tools, effective permissions, revision) so the model can
//     self-confirm instead of guessing.
//
// Existing envelope fields (error.code/tool/message, the action's own success
// document) MUST NOT be renamed or removed. Feedback merges into the top-level
// document of a success result and into the nested error document of a failure.
type ToolFeedback struct {
	// Hint is one actionable sentence: what happened and what to do next.
	Hint string `json:"hint,omitempty"`
	// NextAction names one follow-up action and a concrete example, so the
	// model does not have to rediscover the capability.
	NextAction *ToolNextAction `json:"next_action,omitempty"`
	// State is the success contract: what changed plus the effective values.
	State *ToolState `json:"state,omitempty"`
}

// ToolNextAction is one follow-up invocation. Example is copy-pasteable as the
// named tool's arguments and includes the action field itself.
type ToolNextAction struct {
	Tool    string         `json:"tool"`
	Action  string         `json:"action"`
	Example map[string]any `json:"example,omitempty"`
}

// ToolState documents one successful call. Changed is a stable list of field
// names or creation markers (for example "bot.created", "permissions"), and
// Values carries the effective values the model must be able to confirm.
type ToolState struct {
	Changed []string       `json:"changed"`
	Values  map[string]any `json:"values,omitempty"`
}

// WithFeedback merges the feedback fields into a result document. Existing
// keys are preserved; only hint/next_action/state are added.
func WithFeedback(document map[string]any, feedback ToolFeedback) map[string]any {
	if document == nil {
		document = make(map[string]any, 3)
	}
	if feedback.Hint != "" {
		document["hint"] = feedback.Hint
	}
	if feedback.NextAction != nil {
		document["next_action"] = feedback.NextAction
	}
	if feedback.State != nil {
		document["state"] = feedback.State
	}
	return document
}

// NextAction builds one follow-up descriptor. example is the tool's full
// argument object, including action.
func NextAction(tool, action string, example map[string]any) *ToolNextAction {
	return &ToolNextAction{Tool: tool, Action: action, Example: example}
}
