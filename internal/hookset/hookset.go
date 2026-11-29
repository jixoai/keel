// Package hookset is the one closed set of plugin hook events.
//
// It is a leaf package so the manifest validator (internal/pluginpkg), the
// catalog generator (internal/plugincatalog), the package verifier and the
// runtime (internal/harnessext) all gate `provides.hooks` with the same list.
// Keeping the list in the runtime alone let the catalog accept an event that
// install would refuse; this package removes that second truth.
package hookset

// The closed event set. It only grows: adding an event is compatible, renaming
// or removing one is a breaking change and needs a new name.
const (
	SubagentStarted   = "subagent.started"
	SubagentFinished  = "subagent.finished"
	TriggerBefore     = "trigger.before"
	TriggerAfter      = "trigger.after"
	TurnStarted       = "turn.started"
	TurnFinished      = "turn.finished"
	DecisionOpened    = "decision.opened"
	DecisionAnswered  = "decision.answered"
	MCPSurfaceChanged = "mcp.surface.changed"
)

// Events returns the closed set in declaration order.
func Events() []string {
	return []string{
		SubagentStarted,
		SubagentFinished,
		TriggerBefore,
		TriggerAfter,
		TurnStarted,
		TurnFinished,
		DecisionOpened,
		DecisionAnswered,
		MCPSurfaceChanged,
	}
}

// Valid reports whether name belongs to the closed set.
func Valid(name string) bool {
	for _, event := range Events() {
		if event == name {
			return true
		}
	}
	return false
}
