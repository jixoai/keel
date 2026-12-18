package agent

// The execution binding seam (change keel-bot-identity-access, A4.2b3a).
//
// A session belongs to exactly one Bot, and an input may additionally name the
// Bot (standard mode) or TeamBot (team mode) whose environment answers it. The
// runner needs four things from that binding and nothing more:
//
//   - the system prompt it contributes (and a hash to freeze in the run
//     summary);
//   - the tool ids the Bot's Harness grants (an empty set grants nothing: the
//     Harness is a whitelist, not a default);
//   - a default model binding used only when the input named none (the Bot is
//     a default, never a lock);
//   - the team mission and roster in team mode, so the captain can delegate.
//
// The types here are plain data on purpose: the product layer resolves the
// documents and the runner consumes the result, so the kernel loop never learns
// what a Bot or a TeamBot is (the same split ModelResolver already follows).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
)

// SurfaceModelBinding is a Bot's default execution identity: provider + wire
// model, the Bot's default thinking level and the provider-specific request
// overlay. It carries no credential.
type SurfaceModelBinding struct {
	ProviderID string
	ModelID    string
	// ReasoningLevel is the Bot's default thinking-level token ("" = none). It
	// is applied only when the input names no level and the input executes this
	// binding's model (or names no model): a different model keeps its own
	// default, because a level that model does not declare must not be forced
	// onto it.
	ReasoningLevel string
	Tuning         map[string]any
}

// Complete reports whether the binding names both halves.
func (b *SurfaceModelBinding) Complete() bool {
	return b != nil && strings.TrimSpace(b.ProviderID) != "" && strings.TrimSpace(b.ModelID) != ""
}

// RunSurface is one attempt's resolved execution binding. The zero value means
// "no binding".
type RunSurface struct {
	// Prompt is the system prompt the binding contributes ("" = none).
	Prompt string
	// PromptHash digests Prompt ("" when empty) and is frozen in the run
	// summary so a reader can tell which prompt answered the attempt.
	PromptHash string
	// ToolIDs are the Harness-whitelisted tool ids mapped to true. A non-nil
	// empty map means "the binding grants no tool"; nil still means "no
	// binding", which keeps the deployment registry for a manager/operator run
	// that has no Bot. A Bot's Harness is always a whitelist: an empty list
	// grants nothing.
	ToolIDs map[string]bool
	// TeamMode reports that the binding came from a team selection. A team run
	// always keeps the delegation primitive available (see Runner.toolsForRun).
	TeamMode bool
	// Mission is the TeamBot's objective in team mode ("" otherwise). It is
	// rendered into the prompt as the team context.
	Mission string
	// Members is the captain's roster in team mode (nil in standard mode). It is
	// rendered into the prompt so delegation can name a member instead of
	// guessing a botId.
	Members []RosterMember
	// AgentID, TeamID, TeamRevision and TeamHash are the identity facts frozen
	// into the run summary ("" / 0 when absent). The field names keep the
	// historical wire shape; the values are a Bot id and a TeamBot id
	// (A4.2b3a).
	AgentID      string
	TeamID       string
	TeamRevision uint64
	TeamHash     string
	// DefaultModel is the Bot's default model, used only when the input fact
	// named no model (the selection > Bot default > tenant default order).
	DefaultModel *SurfaceModelBinding
	// Media is the Bot's per-family image/video model choice (issue #133 PR2).
	// It is carried as stored: a complete reference is carried to the media
	// tool, which validates it against the live catalog and fails closed with a
	// typed config error instead of falling back. A zero value means the Bot
	// declared no media model, so each family keeps the tenant family default.
	Media agentcore.MediaSelection
}

// withSurfaceMediaSelection stamps the attempt's media choice on the tool
// execution context. It always writes, including a zero selection: zero is the
// "this attempt chose no media model" fact that clears any parent context's
// selection, and the media tools then use the tenant family default. The helper
// lives here (not in the runner) so the runner's hot path stays a single
// expression.
func withSurfaceMediaSelection(ctx context.Context, surface RunSurface) context.Context {
	return agentcore.WithMediaSelection(ctx, surface.Media)
}

// Bound reports whether the surface names an execution identity.
func (s RunSurface) Bound() bool { return s.AgentID != "" || s.TeamID != "" }

// BindingResolver is the product seam between a run and its execution binding.
// selection is the raw "selection" field of the newest input that carried one
// (nil when none does), exactly what ModelResolver receives. A resolver that
// cannot resolve a binding the input named fails closed: a wrong prompt or a
// too-wide tool surface is worse than a failed attempt.
//
// A runner without a resolver keeps the deployment prompt and the whole
// registry (the pre-binding behaviour).
type BindingResolver interface {
	ResolveBinding(ctx context.Context, scope kernel.Scope, selection json.RawMessage) (RunSurface, error)
}

// resolveSurface returns this attempt's binding (the zero surface when no
// resolver is wired).
func (r *Runner) resolveSurface(ctx context.Context, lease kernel.Lease, selection json.RawMessage) (RunSurface, error) {
	if r.Bindings == nil {
		return RunSurface{}, nil
	}
	return r.Bindings.ResolveBinding(ctx, lease.Scope, selection)
}

// MergeSelectionDefaults merges a binding's default model and thinking level
// into a selection fact that named neither of its own. Field presence is what
// the resolver reads, so the merge happens on the decoded value and is
// re-encoded; the binding keys (botId/teamBotId) and the picker hints travel
// unchanged.
//
// The merge is field-local and never overrides a choice:
//
//   - a fact that names a model keeps it; the default model is filled only when
//     the fact names neither provider nor model (a provider-only fact is a half
//     binding the resolver refuses, and the default must not paper over it);
//   - the default level is filled only when the fact names no level AND the
//     fact executes the binding's model (or names no model). A fact that chose
//     another model keeps that model's own default.
//
// It returns the original fact when nothing needs merging (nil stays nil: "no
// choice made" is a distinct fact from "an empty object").
func MergeSelectionDefaults(selection json.RawMessage, binding *SurfaceModelBinding) json.RawMessage {
	if !binding.Complete() {
		return selection
	}
	var current map[string]any
	if len(strings.TrimSpace(string(selection))) > 0 {
		if err := json.Unmarshal(selection, &current); err != nil || current == nil {
			current = nil
		}
	}
	if current == nil {
		current = map[string]any{}
	}
	modelID, _ := current["modelId"].(string)
	providerID, _ := current["providerId"].(string)
	reasoningLevel, reasoningLevelIsString := selectionReasoningLevel(current)
	modelID = strings.TrimSpace(modelID)
	providerID = strings.TrimSpace(providerID)

	if modelID != "" {
		// The input chose a model: the Bot default never overrides a choice. The
		// default level still applies when that choice is this Bot's own model;
		// another model keeps its own default. A present-but-non-string level is
		// left exactly as the caller wrote it so the strict model gate refuses it:
		// laundering it into a valid string would hide a malformed fact.
		if binding.ReasoningLevel == "" || reasoningLevel != "" || !reasoningLevelIsString ||
			modelID != binding.ModelID || (providerID != "" && providerID != binding.ProviderID) {
			return selection
		}
		setSelectionReasoningLevel(current, binding.ReasoningLevel)
		merged, err := json.Marshal(current)
		if err != nil {
			return selection
		}
		return merged
	}
	if providerID != "" {
		// A half binding is the resolver's refusal to report (provider without a
		// model is ambiguous); the Bot default must not paper over it.
		return selection
	}
	current["providerId"] = binding.ProviderID
	current["modelId"] = binding.ModelID
	if binding.ReasoningLevel != "" && reasoningLevel == "" && reasoningLevelIsString {
		setSelectionReasoningLevel(current, binding.ReasoningLevel)
	}
	merged, err := json.Marshal(current)
	if err != nil {
		return selection
	}
	return merged
}

// selectionReasoningLevel returns the level the fact itself named, reading the
// canonical top-level key and the `options.reasoningLevel` alias. modelcfg's
// parser accepts the alias (the model's own option vocabulary spells the level
// there), so the merge must not treat an aliased fact as "named no level" and
// overwrite the user's choice with the Bot default.
//
// The second return reports whether the named value is a string. A present
// non-string value (a number, an object) is a malformed fact, not "no level":
// the merge leaves it in place and the strict model gate refuses the input
// instead of a Bot default silently replacing it with a valid token.
func selectionReasoningLevel(current map[string]any) (string, bool) {
	if raw, present := current["reasoningLevel"]; present {
		text, ok := raw.(string)
		if !ok {
			return "", false
		}
		return strings.TrimSpace(text), true
	}
	options, _ := current["options"].(map[string]any)
	if options == nil {
		return "", true
	}
	if raw, present := options["reasoningLevel"]; present {
		text, ok := raw.(string)
		if !ok {
			return "", false
		}
		return strings.TrimSpace(text), true
	}
	return "", true
}

// setSelectionReasoningLevel records the merged level on the decoded fact. A
// fact that already carries the alias keeps that spelling (the alias is what
// the caller wrote); otherwise the canonical top-level key is used.
func setSelectionReasoningLevel(current map[string]any, level string) {
	options, _ := current["options"].(map[string]any)
	if options != nil {
		if _, aliased := options["reasoningLevel"]; aliased {
			if _, top := current["reasoningLevel"]; !top {
				options["reasoningLevel"] = level
				return
			}
		}
	}
	current["reasoningLevel"] = level
}

// digestPrompt is the stable identity of a system prompt in the run summary:
// "sha256:<hex>" over the trimmed bytes, "" for an empty prompt. The digest is
// taken over the prompt that goes on the wire (the host's rendered form), so a
// change in a host-side section — MCP servers, plugin standard, skills index —
// changes the summary even when the agent's own text did not.
func digestPrompt(prompt string) string {
	trimmed := strings.TrimSpace(prompt)
	if trimmed == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(trimmed))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// RosterMember is one teammate as the captain sees it: the bot id the agent
// tool's spawn action takes, plus the label and role text that make the choice
// informed.
type RosterMember struct {
	BotID       string
	Label       string
	Description string
}

// renderTeamMission is the prompt section stating the team's objective. An
// empty mission renders nothing.
func renderTeamMission(mission string) string {
	mission = strings.TrimSpace(mission)
	if mission == "" {
		return ""
	}
	return "<team_mission>\n" + mission + "\n</team_mission>"
}

// renderTeamMembers is the prompt section listing the team's members. An empty
// roster renders nothing (a captain-only team has no one to delegate to).
func renderTeamMembers(members []RosterMember) string {
	if len(members) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<team_members>\n")
	for _, m := range members {
		label := strings.TrimSpace(m.Label)
		if label == "" {
			label = m.BotID
		}
		b.WriteString("- ")
		b.WriteString(m.BotID)
		b.WriteString(" — ")
		b.WriteString(label)
		if role := strings.TrimSpace(m.Description); role != "" {
			b.WriteString(": ")
			b.WriteString(role)
		}
		b.WriteString("\n")
	}
	b.WriteString("</team_members>")
	b.WriteString("\nEach member is a tool: call it with agent.spawn {botId, task}. ")
	b.WriteString("The child runs under that member Bot's own Account ∩ Harness permissions; ")
	b.WriteString("the active captain is not a member tool.")
	return b.String()
}
