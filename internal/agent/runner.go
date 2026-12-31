package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/agenttool"
	"github.com/jixoai/keel/internal/capturepolicy"
	"github.com/jixoai/keel/internal/compaction"
	"github.com/jixoai/keel/internal/hooks"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/loop"
	"github.com/jixoai/keel/internal/promptcache"
	"github.com/jixoai/keel/internal/provider"
	"github.com/jixoai/keel/internal/spill"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/supervisor"
	"github.com/jixoai/keel/internal/telemetry"
)

// CompactionOptions enables automatic context compaction for a runner. It is
// derived from the tenant document and supplied by the compaction service; a
// nil pointer keeps the loop's historical behavior (compaction off).
type CompactionOptions struct {
	ContextWindow int
	Settings      compaction.CompactionSettings
	// Policy is the checkpoint policy (threshold/retain/max/TTL/manual) the
	// durable checkpoint seam follows. Nil derives the policy from Settings:
	// automatic compaction keeps its historical trigger, manual compaction is
	// allowed and no projection is pruned. A positive ThresholdTokens is mapped
	// onto the loop's existing window-minus-reserve trigger; the other knobs
	// govern what is persisted and retained.
	Policy *compaction.CheckpointPolicy
	// Hygiene configures the keel.compaction memory-hygiene extensions
	// (tool-result pruner and image offload). Its Enabled flag is checked
	// alongside Settings.Enabled by the loop; the production wiring enables both
	// together.
	Hygiene compaction.HygieneSettings
	// Spill is the durable store pruned tool results are written to. Nil keeps
	// the pruner off (the original content stays in context) while the image
	// offload, which needs no write, still runs.
	Spill spill.Store
}

// CheckpointPolicyResolver supplies the effective checkpoint policy of one
// session (the tenant policy narrowed by the session override). It is consulted
// per attempt and per manual compaction, so a policy write applies to later
// decisions without a restart. A read failure is logged and the runner falls
// back to the tenant/generation policy.
type CheckpointPolicyResolver interface {
	CheckpointPolicy(ctx context.Context, tenantID, sessionID uuid.UUID) (compaction.CheckpointPolicy, error)
}

// CheckpointMetrics observes checkpoint lifecycle facts. Labels are fixed by
// the implementation; callers pass only bounded reasons (save/summary/load/
// corrupt/anchor/prune/conflict/policy), never message bodies or identifiers.
type CheckpointMetrics interface {
	CheckpointCreated(tokensBefore, tokensAfter int, duration time.Duration)
	CheckpointRecovered()
	CheckpointFailed(reason string)
	CheckpointPruned(n int64)
}

// Assembly is the host seam: the system prompt and tool registry for a run.
// host.Host implements it; tests can supply a static assembly.
type Assembly interface {
	SystemPrompt() string
	Tools() *agenttool.ToolRegistry
}

// Runner executes one claimed run: rebuild → (fill missing tool results) →
// loop → commit.
//
// The contract kernel owns the write path: every event the runner produces is
// committed through Committer with the run's fencing token, so a drained or
// fenced-out runtime cannot append after another owner took the session over.
// Reads go through the kernel's Reader, which carries the tenant boundary and
// rebuilds the transcript from committed events only.
type Runner struct {
	// Committer is the kernel write seam (Commit + Lookup). Required in
	// production; the runtime injects *kernel.Kernel. The runner uses Commit
	// only: duplicate-answer safety comes from the derived generationId (the
	// kernel dedupes a repeated generation) and from the transcript short
	// circuit, not from Lookup (see internal/kernel/README.md).
	Committer kernel.Committer
	// Events is the kernel read seam (LoadEvents + UnresolvedToolCalls).
	Events kernel.Reader
	// Drafts is the durable streaming draft seam (issue #680): bounded chunks
	// of streamed model output persisted incrementally while a response
	// streams, cleared when the assistant.message commits. Nil disables draft
	// persistence (a test double or a deployment without the seam); drafts are
	// never read into the model context or event replay.
	Drafts kernel.DraftStore
	// DraftMaxBytes bounds the streaming drafts retained per session. Zero uses
	// kernel.DefaultDraftMaxBytes.
	DraftMaxBytes int64
	// Reads is the kernel's durable read-point seam. The runner records the
	// load high-water mark immediately after loading the log and before the
	// first model call: a process killed before Finish must still leave the
	// fact behind, or the successor cannot tell which input this attempt never
	// saw (adversarial review N1/N2). NewRunner wires it from the committer when
	// that value is the kernel; a test double sets it explicitly.
	Reads kernel.ReadMarker
	// Checkpoints is the compaction-projection seam. When set, the runner saves
	// the checkpoint after committing a compaction event and replays a new run
	// from the newest anchored checkpoint (summary + retained tail) instead of
	// the whole log. It is optional: a test double or a deployment without the
	// seam falls back to the full committed log.
	Checkpoints kernel.CheckpointStore
	// CompactionTasks is the in-flight compaction recovery seam (PI
	// CompactionTask: entry checkpoint -> pinned summarize -> retry). It is
	// separate from Checkpoints: a task row never carries a summary and is
	// deleted once the compaction event and its projection are durable. Nil
	// keeps the pre-feature behavior (a crash before commit simply re-selects).
	CompactionTasks kernel.CompactionTaskStore
	// UsageRecorder, when set, mirrors every provider request into the existing
	// usage ledger (unaccounted before the call, settled on the terminal event).
	// It is the ledger's only production caller: the same provider usage the
	// attempt summary reports is what it records. Nil disables accounting and
	// keeps the stream bytes unchanged.
	UsageRecorder UsageRecorder
	// CheckpointPolicies resolves the attempt's effective checkpoint policy
	// (tenant ceiling narrowed by the session override). Nil uses the
	// generation's CompactionOptions policy. It is consulted per attempt and per
	// manual compaction, so a policy write affects later decisions.
	CheckpointPolicies CheckpointPolicyResolver
	// CheckpointMetrics observes checkpoint lifecycle facts (optional). Nil is a
	// no-op.
	CheckpointMetrics CheckpointMetrics
	// ForkPrefixes, when set, resolves the parent ledger prefix a forked session
	// inherits. The prefix is read at run time from the parent log (a reference,
	// never a copy) and prepended to the model transcript; it never participates
	// in the child's owed-turn/unread-input decisions.
	ForkPrefixes ForkPrefixReader
	Stream       provider.StreamFn
	// ProviderName and Model describe the static model the runner calls; they
	// are captured into telemetry and logs and stay the identity of a runner
	// without a Models resolver (the fakestream path and the legacy flat
	// configuration).
	ProviderName string
	Model        string
	APIKey       string
	// ThinkingLevel is the static reasoning level of a runner without a
	// resolver; empty means ThinkingLow (the historical default).
	ThinkingLevel agentcore.ThinkingLevel
	// ConfigHash is the static configuration identity of this runner's
	// generation, recorded in the run snapshot (configHashBefore/After). The
	// worker overwrites it from the loadout the attempt pinned, so a production
	// run records the configuration revision it actually executed under; this
	// field is the fallback for hosts (and tests) that drive a Runner without a
	// binding. Empty means the deployment supplies no configuration identity.
	ConfigHash string
	// ConfigRevision is the loadout revision paired with ConfigHash. Recovery
	// facts record it so "which configuration did this attempt resume under" is
	// answerable without decoding the hash.
	ConfigRevision int64
	// Guardrails supplies the attempt's guardrail policy. It is consulted once
	// per attempt, so a policy rotation affects only later attempts. Nil keeps
	// the default policy (the same environment-driven defaults the process
	// uses); an explicit function returning a zero policy disables guardrails.
	// An error (an invalid repeat-tool policy, fail loud) fails the attempt
	// before any model work.
	Guardrails func() (supervisor.GuardrailPolicy, error)
	// Models, when set, resolves the execution identity per attempt from the
	// run's selection fact (the product-layer provider configuration). It is
	// consulted per attempt, so a configuration change applies to runs that
	// start after it without disturbing the ones already in flight.
	Models ModelResolver
	// Bindings, when set, resolves the attempt's execution binding: the Agent or
	// AgentTeam the input selected, its system prompt and its tool grants. It is
	// consulted per attempt (next to Models), so a team/agent edit applies to
	// the next attempt without touching an attempt already in flight.
	Bindings BindingResolver
	// MediaFallbacks builds the fail-closed media tools for an attempt whose Bot
	// selection names a family the host registry did not wire (a deleted
	// provider/model, an absent family, demo-only, or a stored half reference).
	// The runner appends one only for a Harness-granted media tool name the host
	// registry does not serve, so the model gets a typed config failure instead
	// of an unknown tool while no provider request can leave the process. Nil
	// disables the seam.
	MediaFallbacks func(agentcore.MediaSelection) []agentcore.AgentTool
	Tools          *agenttool.ToolRegistry
	// ToolAccess authorizes every model tool call before execution (A4.2b1).
	// The product layer resolves the session's principal (Bot Account ∩
	// Harness) and checks the tool's required key/relation. Nil is fail-closed:
	// a runner without the seam refuses every tool call. Tests and internal
	// runtimes may inject AllowAllToolAccess explicitly.
	ToolAccess ToolAccess
	// Assembly, when set, overrides Tools and supplies the system prompt. It is
	// the host layer (skills, MCP tools, tenant instructions) plugged into the
	// runtime; the kernel loop never knows about it.
	Assembly Assembly
	// Telemetry, when set, records one span and two metrics per run.
	Telemetry *RunTelemetry
	// Compaction, when set, enables automatic context compaction for every run
	// of this runner (the compaction service adapter). Nil keeps it off.
	Compaction *CompactionOptions
	// Hooks is the tenant extension registry wired into the loop (PI hooks:
	// before_agent_start, context, tool_call, tool_result,
	// session_before_compact, lifecycle notifications). Nil means no hooks.
	Hooks *hooks.Registry
	// MessageCommitted, when set, observes the seq and answer text of every
	// assistant.message this runner commits — the boundary of one model answer.
	// The product layer uses it to drop that message's transient partial draft:
	// the committed body is owned by the event log and never replayed as a
	// preview, while a newer active stream's draft survives a late callback
	// untouched (a late callback cannot drop or relabel the next draft).
	// Nil keeps the runner free of product observation.
	MessageCommitted func(scope kernel.Scope, seq int64, text string)
	// StreamSettled, when set, is called once after the run's model stream has
	// finished and the loop has exited (normal end, error or cancellation). The
	// product layer clears its live partial preview here: every assistant.message
	// the loop was going to commit has been committed by that point, so the clear
	// cannot race ahead of the snapshot's own boundary. Nil is a no-op.
	StreamSettled func(scope kernel.Scope)
	// SessionFrozen, when set, is consulted after each provider response and
	// before any tool call it requested. True retains the assistant result and
	// settles the run without another provider/tool step (freeze semantics).
	SessionFrozen func(ctx context.Context, scope kernel.Scope) bool
	// PromptCache opts into keel.prompt-cache for this runner's attempts. It is
	// an explicit runtime/tenant setting (AgentConfig.PromptCache), default off:
	// off keeps the pre-feature request bytes, on canonicalizes the system/tool
	// prefix and lets a wire with a cache breakpoint use it.
	PromptCache bool
	// MaxTurns caps the number of completed turns (one provider response plus
	// its tool batch). Zero (the default) means unlimited; a positive value is
	// a hard cap and labels the attempt stopReason "max_turns" (issue #600).
	MaxTurns int
	Logger   *slog.Logger
	// Images resolves the durable image references in the transcript into the
	// wire form the attempt's provider accepts, immediately before each request
	// (see internal/agent/images.go). Nil means the deployment has no image
	// pipeline: a referenced image degrades to a text notice naming why, and the
	// run continues.
	Images ImageResolver
	// Media resolves the durable non-image attachment references (documents,
	// audio, video, generic files) into a native wire block or the metadata
	// fallback text, immediately before each request (see
	// internal/agent/attachments.go). Nil means no attachment pipeline: every
	// reference degrades to the same metadata text, so the model still learns the
	// attachment exists and can look for it with file tools. It defaults to
	// Images when that value implements MediaResolver.
	Media MediaResolver
	// ImageWorkspace is the blob scope images resolve against (the tenant id).
	// Empty with a non-nil Images is refused per image, not per run: the
	// transcript still reaches the model.
	ImageWorkspace string
	// SessionContexts, when set, supplies extra context blocks for this attempt
	// (the MCP app context written by ui/update-model-context). They are merged
	// into the attempt's last user message, in memory only: nothing is committed
	// to the ledger (an app context is not a session fact; spec「账本零新增
	// kind」). Nil keeps the pre-P5 prompt byte-identical.
	SessionContexts func(ctx context.Context, scope kernel.Scope) []agentcore.Content
	// CapturePolicy resolves the attempt's capture policy exactly once, at
	// attempt start. The resolved mode is pinned on the tool-execution context
	// (capturepolicy.WithCaptureMode), so a configuration rotation affects only later
	// attempts. Nil keeps the layerfs default (per-tool-call). A checkpoint mode
	// without a Checkpoint hook is refused with a typed error: selecting a mode
	// whose trigger does not exist must never silently swallow capture.
	CapturePolicy func(ctx context.Context, scope kernel.Scope) (RunCapture, error)

	// promptCacheOnce/promptCacheTracker back the keel.prompt-cache invalidation
	// log. The tracker is keyed by session, so concurrent sessions served by this
	// runner never compare plans with each other.
	promptCacheOnce    sync.Once
	promptCacheTracker *promptcache.Tracker
}

// promptTracker returns the runner's lazily built prompt-cache tracker.
func (r *Runner) promptTracker() *promptcache.Tracker {
	r.promptCacheOnce.Do(func() {
		r.promptCacheTracker = promptcache.NewTracker()
	})
	return r.promptCacheTracker
}

// RunCapture is one attempt's resolved capture policy.
type RunCapture struct {
	// Mode is the pinned policy (empty resolves to per-tool-call).
	Mode capturepolicy.CaptureMode
	// Source names where this mode was read (a stored tenant document revision,
	// the pinned generation's tenant document, or boot defaults). The worker
	// records it in the run summary: the model/prompt generation and the capture
	// document can come from different layers until the admin write path grows a
	// reload, and an audit fact must say which one actually governed the run.
	Source string
	// Checkpoint settles the session workspace at attempt completion. It is
	// required when Mode is checkpoint and ignored otherwise. It runs under the
	// live run lease, before the worker commits run.finished.
	Checkpoint func(ctx context.Context, scope kernel.Scope, callID string) error
}

// validate refuses a policy the runtime cannot honor. It is also the fail-closed
// gate for a mode whose trigger was not wired.
func (c RunCapture) validate() (RunCapture, error) {
	mode, err := capturepolicy.ParseCaptureMode(string(c.Mode))
	if err != nil {
		return RunCapture{}, err
	}
	c.Mode = mode
	switch mode {
	case capturepolicy.CaptureModeCheckpoint:
		if c.Checkpoint == nil {
			return RunCapture{}, &capturepolicy.CaptureTriggerError{
				Mode:    mode,
				Missing: "run-completion checkpoint hook",
			}
		}
	case capturepolicy.CaptureModeManual:
		if c.Checkpoint == nil {
			return RunCapture{}, &capturepolicy.CaptureTriggerError{
				Mode:    mode,
				Missing: "explicit checkpoint surface",
			}
		}
	}
	return c, nil
}

// registry returns the tool registry for this run, preferring the host.
func (r *Runner) registry() *agenttool.ToolRegistry {
	if r.Assembly != nil {
		if reg := r.Assembly.Tools(); reg != nil {
			return reg
		}
	}
	return r.Tools
}

// systemPrompt returns the host-assembled prompt ("" when no host is wired).
func (r *Runner) systemPrompt() string {
	if r.Assembly != nil {
		return r.Assembly.SystemPrompt()
	}
	return ""
}

// systemPromptFor returns the prompt of this attempt: the Bot's system prompt
// when it contributes one, otherwise the host-assembled deployment prompt. The
// host keeps rendering its dynamic surface (MCP section, plugin sections, skills
// index) around the preamble, so selecting a Bot never silently drops those.
func (r *Runner) systemPromptFor(surface RunSurface) string {
	prompt := strings.TrimSpace(surface.Prompt)
	// The team context (mission + roster) travels with the binding: a captain
	// with no declared prompt still needs both, and a captain with a prompt
	// needs them appended.
	sections := make([]string, 0, 2)
	if mission := renderTeamMission(surface.Mission); mission != "" {
		sections = append(sections, mission)
	}
	if roster := renderTeamMembers(surface.Members); roster != "" {
		sections = append(sections, roster)
	}
	teamContext := strings.Join(sections, "\n\n")
	if prompt == "" {
		if teamContext != "" {
			prompt = teamContext
			if renderer, ok := r.Assembly.(PreambleRenderer); ok {
				return renderer.RenderSystemPrompt(prompt)
			}
			return r.systemPrompt() + "\n\n" + teamContext
		}
		return r.systemPrompt()
	}
	if teamContext != "" {
		prompt += "\n\n" + teamContext
	}
	if renderer, ok := r.Assembly.(PreambleRenderer); ok {
		return renderer.RenderSystemPrompt(prompt)
	}
	// A host that cannot re-render the preamble around its dynamic sections is a
	// wiring error (the servicehost host does implement the renderer). The
	// binding's prompt is still the run's prompt — dropping the MCP/plugin/skills
	// sections is bad, but refusing the attempt is worse — so the degradation is
	// recorded instead of being silent.
	r.Logger.Warn("host cannot render dynamic prompt sections; the bound prompt is sent alone",
		"bot", surface.AgentID)
	return prompt
}

// toolsForRun returns the attempt's tool registry: the host registry filtered by
// the binding's Harness whitelist, or the whole registry for a run with no
// binding (the operator/manager case). A non-nil empty map means the Harness
// grants no tool and yields an empty registry.
//
// A Harness-granted media tool the host registry does not serve is filled from
// MediaFallbacks: the Bot selected a media model whose family the host could
// not wire (deleted provider/model, absent family, demo-only, half reference),
// and the attempt must still expose the capability so the call fails with the
// typed config error instead of "unknown tool".
// sessionID is diagnostic context only (the team auto-keep warning names it).
func (r *Runner) toolsForRun(surface RunSurface, sessionID string) (*agenttool.ToolRegistry, error) {
	registry := r.registry()
	if surface.ToolIDs == nil {
		return registry, nil
	}
	fallbacks := r.mediaFallbackTools(surface)
	names := make([]string, 0, len(surface.ToolIDs))
	for name, enabled := range surface.ToolIDs {
		if !enabled {
			continue
		}
		names = append(names, name)
	}
	// A tool id the registry does not serve (an uninstalled plugin) is dropped
	// with a diagnostic: the spec keeps the user's configuration and shows it as
	// unavailable, it never blocks the run. A media tool with a Bot selection is
	// the exception: the fallback keeps the capability and fails typed.
	selected := make([]agentcore.AgentTool, 0, len(names))
	for _, name := range names {
		if registry != nil {
			if tool, ok := registry.Get(name); ok {
				selected = append(selected, tool)
				continue
			}
		}
		if tool, ok := fallbacks[name]; ok {
			selected = append(selected, tool)
			continue
		}
		r.Logger.Warn("bot harness names an unavailable tool", "tool", name, "bot", surface.AgentID)
	}
	if surface.TeamMode {
		// R3: a team whose captain could never delegate is a silently broken
		// product. The delegation primitive stays available unless the captain
		// explicitly disabled it in its own grants (an explicit decision wins).
		if enabled, declared := surface.ToolIDs[SpawnToolName]; !declared || enabled {
			var spawn agentcore.AgentTool
			if registry != nil {
				spawn, _ = registry.Get(SpawnToolName)
			}
			if spawn != nil {
				selected = append(selected, spawn)
			} else {
				// The registry does not serve the primitive. Nothing can be added
				// to the surface, but a captain silently unable to delegate is
				// exactly the broken product R3 forbids: leave the diagnostic.
				r.Logger.Warn("team mode cannot keep the delegation primitive: the registry does not serve it",
					"tool", SpawnToolName, "agent", surface.AgentID, "team", surface.TeamID,
					"session_id", sessionID)
			}
		}
	}
	out := agenttool.NewToolRegistry()
	seen := make(map[string]bool, len(selected))
	for _, tool := range selected {
		if seen[tool.Name()] {
			continue
		}
		seen[tool.Name()] = true
		if err := out.Register(tool); err != nil {
			return nil, fmt.Errorf("agent: agent binding tool surface: %w", err)
		}
	}
	return out, nil
}

// mediaFallbackTools materializes the fail-closed media tools for a selection
// the host registry did not serve. A zero selection yields none: the family
// keeps its pre-PR2 absent-tool behavior.
func (r *Runner) mediaFallbackTools(surface RunSurface) map[string]agentcore.AgentTool {
	if r.MediaFallbacks == nil || surface.Media.IsZero() {
		return nil
	}
	tools := r.MediaFallbacks(surface.Media)
	if len(tools) == 0 {
		return nil
	}
	out := make(map[string]agentcore.AgentTool, len(tools))
	for _, tool := range tools {
		if tool == nil || tool.Name() == "" {
			continue
		}
		out[tool.Name()] = tool
	}
	return out
}

// SpawnToolName is the delegation primitive a team run always keeps. It is the
// `agent` aggregate tool (action spawn), not a per-capability tool name.
const SpawnToolName = "agent"

// PreambleRenderer is the host capability the binding needs: render the loaded
// assembly with a different preamble (the agent's system prompt) while keeping
// the dynamic sections (MCP, plugins, skills) in place.
type PreambleRenderer interface {
	RenderSystemPrompt(preamble string) string
}

// NewRunner wires the production defaults (an empty fallback registry and a turn
// cap). The fallback registry is empty on purpose: the model-visible surface is
// the host assembly (the 11 builtin aggregate tools plus approved plugin tools),
// and the old clock/echo development tools live in the keel.testkit plugin.
// Tests that drive the deterministic echo round-trip register it on
// runner.Tools themselves. committer and events are the contract kernel seams;
// the runner holds no event-table handle of its own.
func NewRunner(committer kernel.Committer, events kernel.Reader, stream provider.StreamFn, providerName, model, apiKey string, logger *slog.Logger) *Runner {
	if logger == nil {
		logger = slog.Default()
	}
	runner := &Runner{
		Committer:    committer,
		Events:       events,
		Stream:       stream,
		ProviderName: providerName,
		Model:        model,
		APIKey:       apiKey,
		Tools:        agenttool.NewToolRegistry(),
		MaxTurns:     0,
		Logger:       logger,
		// Guardrails are built in: the environment can tune the budgets, and a
		// test remaps the field to disable them. The policy is read per attempt.
		Guardrails: func() (supervisor.GuardrailPolicy, error) {
			return supervisor.GuardrailsFromEnvironment(os.Getenv)
		},
	}
	// The kernel satisfies all three seams; deriving the read marker from the
	// committer keeps the constructor honest without a fourth argument. The
	// checkpoint seam is optional (it is a projection, not a write authority),
	// so only a committer that implements it enables checkpoint replay.
	if marker, ok := committer.(kernel.ReadMarker); ok {
		runner.Reads = marker
	}
	if checkpoints, ok := committer.(kernel.CheckpointStore); ok {
		runner.Checkpoints = checkpoints
	}
	if tasks, ok := committer.(kernel.CompactionTaskStore); ok {
		runner.CompactionTasks = tasks
	}
	if drafts, ok := committer.(kernel.DraftStore); ok {
		runner.Drafts = drafts
	}
	return runner
}

// RunSummary is the attempt's own account of what it did. The worker commits it
// as run.finished right before the attempt settles, so a client can report
// turns/tokens/stop reason without replaying the log. It is bookkeeping and
// never enters the model context.
type RunSummary struct {
	// Status is the attempt outcome: done, failed or cancelled.
	Status string `json:"status"`
	// Turns is how many assistant turns the loop completed.
	Turns int `json:"turns"`
	// Tokens are the provider's reported token counts for the attempt.
	Tokens TokenTotals `json:"tokens"`
	// ToolTimings records every tool execution of the attempt.
	ToolTimings []ToolTiming `json:"toolTimings,omitempty"`
	// Context describes the transcript the attempt ended with.
	Context ContextStats `json:"context"`
	// StopReason is why the attempt ended: a pi stop reason (end_turn,
	// tool_use, length), max_turns for a turn cap, error or aborted.
	StopReason string `json:"stopReason,omitempty"`
	// ErrorMessage is the terminal model/provider failure, when the attempt
	// ended in one. The worker records it as the run's last error.
	ErrorMessage string `json:"error,omitempty"`
	// DurationMs is the attempt's wall clock, load to settle.
	DurationMs int64 `json:"durationMs"`
	// Provider and Model record the resolved execution identity of the attempt
	// (providerId + modelId). They are in the ledger because "which model
	// answered this turn" is an audit fact, and because a retry after a
	// configuration change must be distinguishable from the attempt it
	// replaces.
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	// ReasoningLevel is the thinking level the attempt actually resolved
	// (input fact > Bot default > tenant default > model default). It makes the
	// Bot-level default auditable from the ledger instead of trusting the
	// settings row.
	ReasoningLevel string `json:"reasoningLevel,omitempty"`
	// ConfigHashBefore/After pin the harness configuration identity around the
	// attempt. They are the run snapshot's configHash: the attempt runs under
	// one pinned generation, so a configuration rotation can never change the
	// value mid-attempt and both fields stay equal. The worker fills them from
	// the loadout the attempt pinned; Runner.ConfigHash is the fallback for
	// hosts that drive the runner without a binding. Empty is allowed for logs
	// predating the field.
	ConfigHashBefore string `json:"configHashBefore,omitempty"`
	ConfigHashAfter  string `json:"configHashAfter,omitempty"`
	// AnchorEventSeq pins where the attempt's configuration snapshot starts. A
	// committed config.rotated event is the anchor (the configuration became
	// active there); without one the load high-water mark is used — the newest
	// committed sequence the transcript was built from, i.e. the log position
	// at which this run begins. Always emitted: zero means the log was empty.
	AnchorEventSeq int64 `json:"anchorEventSeq"`
	// ToolManifestHash pins the model-visible tool manifest injected into this
	// attempt, hashed at attempt start from the exact tool slice handed to the
	// loop (the frozen surface). A later MCP/plugin refresh cannot move it. An
	// attempt that injected no tools records the empty-manifest digest.
	ToolManifestHash string `json:"toolManifestHash,omitempty"`
	// AgentID, TeamID, TeamRevision, TeamHash and PromptHash are the execution
	// binding the attempt froze: which Bot answered, which TeamBot it came from,
	// that TeamBot's stored revision and content hash, and the digest of the
	// system prompt the attempt used. The JSON names keep their historical
	// spelling; the values are Bot/TeamBot ids (A4.2b3a). Empty means "no Bot
	// answered" (a manager/operator run).
	AgentID      string `json:"agentId,omitempty"`
	TeamID       string `json:"teamId,omitempty"`
	TeamRevision uint64 `json:"teamRevision,omitempty"`
	TeamHash     string `json:"teamHash,omitempty"`
	PromptHash   string `json:"promptHash,omitempty"`
	// CaptureMode and CaptureSource record the capture policy this attempt
	// pinned and where it was read (see RunCapture.Source). They make a policy
	// whose source differs from the pinned model generation auditable instead
	// of invisible; empty is allowed for logs predating the fields.
	CaptureMode   string `json:"captureMode,omitempty"`
	CaptureSource string `json:"captureSource,omitempty"`
}

// TokenTotals is the objective token accounting of an attempt (no prices: the
// contract layer owns money).
type TokenTotals struct {
	Input  int `json:"input"`
	Output int `json:"output"`
	Total  int `json:"total"`
}

// ToolTiming is one tool execution: the loop's own measurement (hooks
// excluded), matching pi's AgentToolCallOutcome.durationMs.
type ToolTiming struct {
	Tool       string `json:"tool,omitempty"`
	DurationMs int64  `json:"durationMs"`
	IsError    bool   `json:"isError,omitempty"`
}

// ContextStats describes the transcript an attempt ended with.
type ContextStats struct {
	// Messages is the number of messages in the final model context.
	Messages int `json:"messages"`
	// Tokens is the last completed request's context size: input + output +
	// cache read + cache write (the true context, matching the compaction and
	// client calculators; zero when the provider reported no usable usage).
	Tokens int `json:"tokens"`
}

// contextTokensOf derives the context size from a provider usage block:
// input + output + cache read + cache write. The four input-side counters are
// mutually exclusive (provider decoders subtract cache subsets where the
// provider reports cache separately); reasoning tokens are already inside
// output, so they are not added again.
func contextTokensOf(u *agentcore.Usage) int {
	if u == nil {
		return 0
	}
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// Stop reason values the runner can produce beyond pi's set.
const (
	// StopReasonMaxTurns marks a run that ended because it hit the turn cap.
	StopReasonMaxTurns = "max_turns"
)

// RunResult is what one attempt produced: where it read up to, and how it went.
type RunResult struct {
	// Cursor is the last event sequence the attempt consumed or produced.
	Cursor int64
	// ReadThrough is the load watermark: the highest committed sequence the
	// transcript was built from. Input above it was never part of this attempt
	// (the worker passes it to Finish so the session re-queues).
	ReadThrough int64
	// Summary is the attempt-level account committed as run.finished.
	Summary RunSummary
}

// Run executes the session once under the claim (scope + fencing token). The
// returned cursor is the last event sequence the run consumed or produced; the
// caller uses it to decide whether more input arrived while the run was
// executing.
func (r *Runner) Run(ctx context.Context, lease kernel.Lease) (int64, error) {
	res, err := r.RunAttempt(ctx, lease)
	return res.Cursor, err
}

// RunWithWatermark executes the run once and additionally reports the load
// high-water mark: the highest committed sequence the transcript was built
// from. The cursor alone is not a safe "did input arrive during the run?"
// probe — the run's own commits advance it past input that arrived mid-run and
// was never part of the transcript (which would strand that input: the run
// settles done and no claim ever picks the message up again). The watermark is
// the truthful boundary: a user.message with a higher sequence must force a
// re-queue, which the worker does by passing it to FinishRequest.ReadThrough.
func (r *Runner) RunWithWatermark(ctx context.Context, lease kernel.Lease) (int64, int64, error) {
	res, err := r.RunAttempt(ctx, lease)
	return res.Cursor, res.ReadThrough, err
}

// RunAttempt executes the run once and returns the full result: cursor, read
// watermark and the attempt summary. The worker uses it so the settle carries
// the summary it commits as run.finished.
func (r *Runner) RunAttempt(ctx context.Context, lease kernel.Lease) (RunResult, error) {
	if r.Committer == nil || r.Events == nil || r.Reads == nil {
		return RunResult{}, errors.New("agent: runner needs the contract kernel seams (Committer, Reader and ReadMarker)")
	}
	started := time.Now()
	var res RunResult
	cursor, err := r.observeRun(lease, func(span telemetry.Span) (int64, error) {
		out, runErr := r.run(ctx, lease, span)
		res = out
		return out.Cursor, runErr
	})
	res.Cursor = cursor
	res.Summary.DurationMs = time.Since(started).Milliseconds()
	// The runner's static identity is the fallback for hosts without a loadout
	// binding. In production the worker replaces both fields with the pinned
	// loadout's ConfigHash before committing run.finished, so this can never
	// upgrade a stale value into a fresh one.
	if res.Summary.ConfigHashBefore == "" {
		res.Summary.ConfigHashBefore = r.ConfigHash
	}
	if res.Summary.ConfigHashAfter == "" {
		res.Summary.ConfigHashAfter = r.ConfigHash
	}
	// Every run.finished carries a tool manifest hash. An attempt that returned
	// before resolving a surface (empty log, nothing owed) injected no tools,
	// and the empty-manifest digest is the honest value for that.
	if res.Summary.ToolManifestHash == "" {
		if emptyManifest, err := agenttool.ManifestHash(nil); err == nil {
			res.Summary.ToolManifestHash = emptyManifest
		}
	}
	switch {
	case err != nil:
		res.Summary.Status = kernel.RunSummaryFailed
		if res.Summary.StopReason == "" {
			res.Summary.StopReason = agentcore.StopReasonError
		}
	case res.Summary.StopReason == agentcore.StopReasonError:
		// pi reports a provider failure as a terminal assistant message
		// (stopReason=error), not as a Go error. The attempt failed all the same;
		// the worker turns this into the settle's error so the run is retried and
		// the row records why.
		res.Summary.Status = kernel.RunSummaryFailed
	case res.Summary.Status == "":
		res.Summary.Status = kernel.RunSummaryDone
	}
	if res.Summary.StopReason == "" {
		res.Summary.StopReason = agentcore.StopReasonEndTurn
	}
	// The metric records the attempt's settled outcome, so it is recorded after
	// the status is derived: a provider-turn failure rides the loop as a terminal
	// message and would otherwise be posted as a success.
	r.recordRunMetrics(res, started, err)
	return res, err
}

// ResolveCapturePolicy resolves the attempt's capture policy exactly once. The
// worker calls it at attempt start, pins the returned mode on the tool context
// and runs the checkpoint hook at run close. A nil seam keeps the layerfs
// default; a policy whose mode has no trigger fails with the typed error.
func (r *Runner) ResolveCapturePolicy(ctx context.Context, scope kernel.Scope) (RunCapture, error) {
	if r.CapturePolicy == nil {
		return RunCapture{Mode: capturepolicy.DefaultCaptureMode}, nil
	}
	capture, err := r.CapturePolicy(ctx, scope)
	if err != nil {
		return RunCapture{}, err
	}
	return capture.validate()
}

func (r *Runner) run(ctx context.Context, lease kernel.Lease, span telemetry.Span) (RunResult, error) {
	var res RunResult
	spans := newRunSpanTracker(span)
	if r.Telemetry != nil {
		spans.setRuntime(r.Telemetry.Runtime)
	}
	defer spans.close()
	// The attempt's read high-water mark is one indexed MAX query: the run
	// never loads the whole event log (issue #680). Input committed after it
	// was not seen and must re-queue the run.
	cursor, err := r.latestEventSeqBounded(ctx, lease.Scope)
	if err != nil {
		// The load watermark is the attempt's read boundary: losing it silently
		// would let the run proceed with ReadThrough=0 (issue #680 P2-1).
		return res, fmt.Errorf("agent: latest event seq: %w", err)
	}
	res.ReadThrough = cursor
	res.Cursor = cursor
	// The run snapshot's configuration anchor is taken from the committed log
	// before anything is committed: the newest config.rotated event is the
	// authoritative anchor; without one the run-start read-through is used.
	anchor, rotatedConfigHash, err := r.runSnapshotAnchorBounded(ctx, lease.Scope, cursor)
	res.Summary.AnchorEventSeq = anchor
	if hash := firstNonEmpty(r.ConfigHash, rotatedConfigHash); hash != "" {
		// The attempt pins one generation, so the configuration observed at the
		// end is the one observed at the start. The worker replaces these with
		// the pinned loadout's hash when one is available.
		res.Summary.ConfigHashBefore = hash
		res.Summary.ConfigHashAfter = hash
	}
	if err != nil {
		return res, err
	}
	// A process that died between committing an automatic compaction event and
	// saving its projection leaves the context readable but the projection
	// missing. Recover committed events and discard uncommitted entry markers
	// before building this attempt's view (the event log is unchanged).
	r.recoverAutomaticCompactions(ctx, lease.Scope)
	// A reclaimed lease is a crashed process's attempt being adopted. Record the
	// recovery before any new work: the fact answers who/when/why and which
	// configuration the successor runs under.
	r.recordRecovery(ctx, lease)
	// Persist the load point BEFORE anything else (in particular before
	// fillMissingToolResults can commit): whatever happens next — a model
	// failure, a kill, a drain — the successor can see exactly which input this
	// attempt did not read. A failure here aborts the attempt while nothing has
	// been committed yet, so the retry is clean.
	if err := r.Reads.RecordRead(ctx, lease, cursor); err != nil {
		return res, fmt.Errorf("agent: record read point: %w", err)
	}
	// A payload the kernel would not accept today (legacy or foreign data) is
	// skipped with a diagnostic instead of failing the run: the session must
	// keep moving, and the skipped sequence is visible in the log line.
	//
	// The model transcript is built from the newest anchored checkpoint when
	// one exists: its summary stands in for the compacted prefix and only the
	// retained tail is decoded. The full log still drives every fact decision
	// (owedTurn, generation identity, unread inputs) and remains readable by
	// seq; the checkpoint is a projection, never a replacement for the log.
	// Lazy retention: a session that stopped producing checkpoints still ages
	// old projections. Applying the current policy's TTL/Max on the read path
	// cleans them at the next activity instead of waiting for a new checkpoint
	// save. The newest anchored projection stays protected and events are never
	// touched (pruneCheckpoints is best-effort).
	r.pruneCheckpoints(ctx, lease.Scope)
	// The model view streams the newest anchored checkpoint + retained tail
	// page by page; no []store.Event of the session is built (issue #680). The
	// checkpoint is prepended already when usable; a corrupt or unread-unsafe
	// projection fails closed to a paged stream of the whole log.
	msgs, seqs, _, _, err := r.streamModelView(ctx, lease.Scope, lease.ReadWatermark, true, true, 0)
	if err != nil {
		return res, err
	}
	if len(msgs) == 0 {
		return res, nil
	}
	// Nothing is owed to the model when every committed input is covered. The
	// decision is durable, not a transcript-tail guess: the claim delivers the
	// previous attempt's read watermark, so input committed after it is known
	// to be unread even though an answer the previous attempt produced sits
	// after that input in the log. It is computed from bounded facts.
	owed, err := r.owedTurnBounded(ctx, lease.Scope, lease.ReadWatermark)
	if err != nil {
		return res, err
	}
	if !owed {
		return res, nil
	}
	// A forked session inherits its parent's transcript prefix as a read-time
	// union: the parent log stays the only storage of those facts, and the
	// prefix carries negative synthetic seqs so it can never be mistaken for a
	// child input. It is prepended after the child's own checkpoint summary
	// because a child compaction summarizes only the child's log.
	if prefixMsgs, prefixSeqs, err := r.forkPrefixMessages(ctx, lease.Scope); err != nil {
		return res, err
	} else if len(prefixMsgs) > 0 {
		msgs = append(prefixMsgs, msgs...)
		seqs = append(prefixSeqs, seqs...)
	}

	// The execution identity of this attempt is resolved from the run's
	// selection fact before anything is committed: a selection that cannot be
	// executed fails the attempt here, where no tool call has been dispatched
	// and no event written, so the retry (or the operator's fix) starts clean.
	//
	// The binding resolves first because it may supply the default model an
	// input without a model falls back to (selection > agent default > tenant
	// default); the identity resolution then runs on the merged fact.
	selection, err := r.latestSelectionBounded(ctx, lease.Scope)
	if err != nil {
		return res, err
	}
	surface, err := r.resolveSurface(ctx, lease, selection)
	if err != nil {
		return res, fmt.Errorf("agent: resolve agent binding: %w", err)
	}
	// The fact that resolved the attempt is also the fact tools see: an
	// out-of-band model call during this attempt (MCP sampling) must run on the
	// same model as the attempt itself.
	selectionForModel := MergeSelectionDefaults(selection, surface.DefaultModel)
	model, err := r.activeModelFor(ctx, lease, nil, selectionForModel)
	if err != nil {
		return res, fmt.Errorf("agent: resolve model: %w", err)
	}
	// The attempt's real identity, wherever it is observed: the span replaces
	// the boot defaults the mixer opened it with, and the summary carries it
	// into the run.finished event.
	if span != nil {
		span.SetAttributes(telemetry.SpanAttributes{"provider": model.ProviderID, "model": model.Model})
	}
	res.Summary.Provider = model.ProviderID
	res.Summary.Model = model.Model
	// The resolved level is part of the execution identity: a Bot default, an
	// input override and the tenant/model default all land here, so the ledger
	// records which level actually answered the turn.
	res.Summary.ReasoningLevel = string(model.ThinkingLevel)
	res.Summary.AgentID = surface.AgentID
	res.Summary.TeamID = surface.TeamID
	res.Summary.TeamRevision = surface.TeamRevision
	res.Summary.TeamHash = surface.TeamHash
	tools, err := r.toolsForRun(surface, lease.Scope.SessionID.String())
	if err != nil {
		return res, err
	}
	// An explicitly loaded skill applies to this turn. Its allowed-tools
	// declaration intersects the surface before the model sees it; the same
	// policy also gates execution below (defense in depth for a tool that
	// reaches the executor outside the frozen surface).
	loadedSkills, err := r.pendingLoadedSkillsBounded(ctx, lease.Scope)
	if err != nil {
		return res, err
	}
	skillPolicy := newSkillToolPolicy(loadedSkills)
	if skillPolicy.restricted {
		tools, err = skillPolicy.intersectTools(tools)
		if err != nil {
			return res, err
		}
		r.Logger.Info("skill allowed-tools intersection",
			"session_id", lease.Scope.SessionID, "skills", skillPolicy.skills,
			"allowed", skillPolicy.allowed)
	}
	// The guardrail policy is captured once for this attempt: a rotation
	// affecting the process later changes only later attempts. The guarded
	// registry preserves tool names/schemas, so the manifest hash is unchanged.
	// An invalid repeat-tool policy fails the attempt here, before any model
	// work (fail loud).
	guard, err := newRunGuard(r, lease)
	if err != nil {
		return res, err
	}
	if guard != nil {
		tools, err = guard.wrapRegistry(tools)
		if err != nil {
			return res, err
		}
	}
	// The advisory repeat-tool detector is per attempt (a resumed attempt
	// starts with a fresh chain). It shares the attempt's guardrail snapshot.
	var repeatDetector *repeatToolDetector
	if guard != nil {
		repeatDetector, err = newRepeatToolDetector(guard.policySnapshot(), guard)
		if err != nil {
			return res, err
		}
	}
	// The attempt's injected tool surface, materialized once. This exact slice
	// goes to the loop and is hashed for the run snapshot: a host refresh that
	// adds an MCP server or a plugin tool after this point changes the next
	// attempt's manifest, never this one's. Nil tools means an empty surface
	// (the manifest hash of no tools), not "unknown".
	var injectedTools []agentcore.AgentTool
	if tools != nil {
		injectedTools = tools.List()
	}
	manifestHash, err := agenttool.ManifestHash(injectedTools)
	if err != nil {
		return res, fmt.Errorf("agent: tool manifest hash: %w", err)
	}
	res.Summary.ToolManifestHash = manifestHash
	// A model that cannot run the request must be refused before anything is
	// committed (the same rule the identity resolution follows): the tool list is
	// part of the request, so a model whose configuration denies tool calls may not
	// be handed any.
	if props := model.Properties; props != nil && !props.SupportsToolCall {
		if len(injectedTools) > 0 {
			return res, fmt.Errorf("agent: model %s/%s declares no tool-call support but %d tools are available",
				model.ProviderID, model.Model, len(injectedTools))
		}
	}

	// The tool-execution context carries the attempt's (tenant, session) scope:
	// a tool that receives out-of-band frames (MCP notifications/progress) keys
	// them on this scope plus the call id. The attempt id freezes the MCP
	// catalogue for the whole attempt (the next attempt gets a new id and sees
	// the republished catalogue). Both are transient, never persisted.
	runID, attemptID := "", ""
	if lease.RunID != uuid.Nil {
		runID = lease.RunID.String()
	}
	if lease.AttemptID != uuid.Nil {
		attemptID = lease.AttemptID.String()
	}
	runCtx := agentcore.WithToolRunScope(ctx, agentcore.ToolRunScope{
		TenantID:  lease.Scope.TenantID.String(),
		SessionID: lease.Scope.SessionID.String(),
		TeamID:    surface.TeamID,
		RunID:     runID,
		AttemptID: attemptID,
	})
	runCtx = agentcore.WithMCPAttempt(runCtx, uuid.NewString())
	// Sampling executed by a tool of this attempt must resolve the same session
	// selection the attempt resolved. An app-initiated tool call (no runner
	// attempt) has no such key and keeps the deployment default.
	runCtx = agentcore.WithToolModelSelection(withSurfaceMediaSelection(runCtx, surface), selectionForModel)
	// Durable incremental streaming write (issue #680): streamed deltas are
	// persisted as bounded draft chunks keyed by this attempt; they are cleared
	// when the assistant.message commits and on every attempt exit, and a stale
	// attempt's drafts are discarded when the next attempt starts.
	drafts := r.newDraftWriter(lease)
	if drafts != nil {
		drafts.begin(runCtx)
		defer drafts.end()
	}
	// A previous process may have died after committing an assistant tool call
	// but before committing its results. Execute the missing calls now (at least
	// once) so the model sees a complete turn — through THIS attempt's filtered
	// registry, never the host-wide one: a crash must not become a way to run a
	// tool the binding does not grant (a removed grant, or a captain that
	// explicitly disabled delegation, would otherwise only hold until the next
	// restart).
	msgs, seqs, cursor, err = r.fillMissingToolResults(runCtx, lease, msgs, seqs, cursor, tools, guard, repeatDetector)
	res.Cursor = cursor
	if err != nil {
		return res, err
	}
	if guard != nil {
		if err := guard.err(); err != nil {
			// A recovery replay already reached the failure/timeout limit; do not
			// start a model turn on top of an aborted attempt.
			return res, err
		}
	}
	// The model must see the input this transcript owes an answer to LAST:
	// input that arrived while the previous attempt was running sits before
	// that attempt's answer in the log, so leaving the log order intact makes
	// the model treat the input as already answered (no reply, no tool call —
	// adversarial review B5). "Unread" is the consumption fact when the log
	// carries it: a guide input answered in an earlier attempt must NOT be
	// presented as a new prompt (that would answer it twice).
	unread, consumptionKnown, err := r.unreadInputsBounded(ctx, lease.Scope, lease.ReadWatermark)
	if err != nil {
		return res, err
	}
	msgs, seqs, movedStart := presentUnreadInputLast(msgs, seqs, func(seq int64) bool {
		if consumptionKnown {
			return unread[seq]
		}
		// A read watermark of zero means no attempt has ever proven a read
		// point: the log order is the only information available and is left
		// alone.
		return lease.ReadWatermark > 0 && seq > lease.ReadWatermark
	})
	// The transcript length the loop starts from, before it appends produced
	// messages (and before it inserts an in-memory system declaration). A
	// checkpoint cut at or above movedStart and below this length lands in the
	// moved block, where the in-memory index can no longer be resolved against
	// log-order seqs.
	initialLen := len(msgs)

	// Session context (MCP app context) is merged into the attempt's last user
	// message, in memory only. It is context for this attempt, not a committed
	// fact: no event kind is added and a later attempt re-reads the store.
	if r.SessionContexts != nil {
		msgs = prependSessionContext(msgs, r.SessionContexts(ctx, lease.Scope))
	}

	// The inputs this attempt actually presents to the model. The assistant
	// message records them (payload.inputSeqs) so "unanswered input" is a fact
	// in the log rather than a watermark heuristic: a successor can tell a
	// queue input from a guide input, and a crash between the assistant commit
	// and Finish cannot duplicate an answer. The two slices move in lockstep
	// (presentUnreadInputLast returns them unchanged on a length mismatch).
	inputSeqs := make([]int64, 0, len(msgs))
	if len(seqs) == len(msgs) {
		for i, m := range msgs {
			// seq <= 0 marks history that is not a committed child input: the
			// fork prefix (negative) and an in-process rebuilt tool result (0).
			if m.Role() == agentcore.RoleUser && seqs[i] > 0 {
				inputSeqs = append(inputSeqs, seqs[i])
			}
		}
	}

	// Memory hygiene on the rebuilt transcript, before images are resolved into
	// wire bytes: a large old tool result is spilled and replaced by its
	// reference, and an image reference outside the recent window becomes text
	// naming its blob id. Doing it here keeps the first request of a resumed
	// session small and guarantees an offloaded image is never re-uploaded. The
	// committed transcript is untouched; this is the request view only.
	msgs = r.applyHygienePrePass(ctx, msgs, lease)

	// Outbound image resolution: the transcript stores references (blobId), the
	// provider wire wants bytes, a URL or a file handle. This is the boundary
	// crossing, and it happens per attempt because the right form depends on the
	// provider chosen for this attempt and on handle state (a Gemini handle past
	// its 48h window is re-uploaded here). Nothing resolved enters the log: only
	// this attempt's in-memory view changes.
	msgs, imageReport := r.resolveImages(ctx, msgs, imageResolution{
		resolver:  r.Images,
		workspace: r.imageWorkspace(lease),
		target: provider.ImageTarget{
			Provider: model.ProviderID,
			BaseURL:  model.Endpoint,
			APIKey:   model.APIKey,
		},
		caps:  imageCapsFor(model),
		model: model.Properties,
	})
	if !imageReport.empty() {
		logImageResolution(r.Logger, lease, model, imageReport)
	}
	// Outbound attachment dispatch: the same boundary for non-image references.
	// The model's declared input modalities and the wire's media declaration
	// decide native vs metadata text; an attachment the model cannot receive
	// natively still reaches it as a text block naming the blob, so it is never
	// dropped silently.
	media := r.Media
	if media == nil {
		if legacy, ok := r.Images.(MediaResolver); ok {
			media = legacy
		}
	}
	msgs, attachmentReport := r.resolveAttachments(ctx, msgs, attachmentResolution{
		resolver:  media,
		workspace: r.imageWorkspace(lease),
		target: provider.ImageTarget{
			Provider: model.ProviderID,
			BaseURL:  model.Endpoint,
			APIKey:   model.APIKey,
		},
		model: model.Properties,
		caps:  mediaCapsFor(model),
	})
	if !attachmentReport.empty() {
		logAttachmentResolution(r.Logger, lease, model, attachmentReport)
	}

	// Generation identity: the kernel dedupes assistant messages by
	// generationId, and the id must be the same for a retried attempt, so it is
	// derived from bounded facts over the committed log (last user seq and the
	// count of assistant messages after it).
	generation, err := r.generationBaseBounded(ctx, lease.Scope)
	if err != nil {
		return res, err
	}
	// Provider usage is a durable ledger fact, not a derived number: the wrapper
	// writes the pre-request marker and settles it with the provider's reported
	// usage. The per-request identity is the generation base plus the request
	// ordinal, so a retried attempt replays the same rows instead of billing
	// twice. The wrapper passes every event through unchanged.
	if r.UsageRecorder != nil {
		model.Stream = NewUsageStream(model.Stream, r.UsageRecorder, lease.Scope,
			attemptUsageBaseID(generation), cursor,
			model.ProviderID, model.Model)
	}
	// The steering feed is the loop's GetSteeringMessages source: guide inputs
	// committed after this attempt loaded its transcript, handed out one at a
	// time at PI's drain points (see guideFeed).
	feed := newGuideFeed(r, lease, res.ReadThrough)
	feed.repeat = repeatDetector
	summary := &res.Summary
	turns := 0
	// maxTurnsHit is written by the loop goroutine (ShouldStopAfterTurn) and read
	// here after the stream closed: an atomic is the cheapest correct handoff, and
	// the run-level stop reason is labelled on this side so the two goroutines
	// never share a plain field.
	var maxTurnsHit atomic.Bool
	// answerCommitted records that this attempt committed a terminal answer, which
	// the cancellation guard reads to tell "the caller stopped an attempt that had
	// already answered" from "the attempt produced nothing".
	answerCommitted := false
	// autoTaskID names the in-flight automatic compaction entry checkpoint
	// (empty when no CompactionStartEvent was seen).
	autoTaskID := ""
	// Only a trailing user input is this run's prompt; a run that continues from
	// committed tool results must not replay prompt lifecycle events for them.
	promptCount := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role() != agentcore.RoleUser {
			break
		}
		promptCount++
	}
	beforeToolCall := r.toolAccessGuard(lease.Scope)
	// The skill restriction runs after authorization (a skill never widens the
	// principal's grants) and before guardrails/hooks: a refusal is the skill's
	// rule, not a repeat and not something a hook may override.
	beforeToolCall = composeSkillToolGuard(beforeToolCall, r.skillToolGuard(skillPolicy))
	if guard != nil {
		beforeToolCall = guard.composeBefore(beforeToolCall)
	}
	if r.Hooks != nil {
		beforeToolCall = r.hookBeforeToolCall(beforeToolCall)
	}
	var guardCancel context.CancelFunc
	// Always cancel the loop context when this attempt stops consuming its
	// events. An early return (a commit error, a cancelled client) must not
	// leave the producer blocked on the event buffer or a tool waiting for the
	// ordered tool.started ack.
	loopCtx, guardCancel := context.WithCancel(runCtx)
	defer guardCancel()
	if guard != nil {
		guard.bindCancel(guardCancel)
	}
	cfg := loop.RunConfig{
		LoopConfig: loop.LoopConfig{
			Model:           model.Model,
			Provider:        model.ProviderID,
			APIKey:          model.APIKey,
			Stream:          model.Stream,
			ThinkingLevel:   model.ThinkingLevel,
			NativeWebSearch: model.NativeWebSearch,
			// Transcript tool-loadout declarations (system messages) are not part
			// of the provider wire in Keel: tools travel in LlmContext.Tools, and
			// the OpenAI/Anthropic encoders would drop the system entries anyway.
			// Filter them here so the provider sees the conversational transcript
			// (pi's collapseSystemMessages at the provider boundary).
			ConvertToLlm: func(msgs agentcore.MessageList) agentcore.MessageList {
				out := make(agentcore.MessageList, 0, len(msgs))
				for _, m := range msgs {
					if m.Role() != agentcore.RoleSystem {
						out = append(out, m)
					}
				}
				return out
			},
			// Compaction is off unless the loadout's compaction service
			// supplies settings; the loop reports a successful compaction on
			// CompactionEvent, which the consumer persists below.
			//
			// The system/tool prefix is the provider's cache boundary. With the
			// tenant's explicit opt-in the loop canonicalizes the tool list and
			// the wire driver places its breakpoint at the end of that prefix;
			// the digest is logged and the tracker reports invalidations.
			// Message hygiene happens after the boundary, so it cannot
			// invalidate the cached prefix.
			PromptCache: r.PromptCache,
		},
		Batch: agenttool.BatchConfig{
			ToolExecutorConfig: agenttool.ToolExecutorConfig{
				Registry: tools,
				// Every model tool call is authorized against the session's
				// principal (Bot Account ∩ Harness) before it executes. The guard
				// is fail-closed when no access seam is wired. Guardrails run
				// after authorization, so a refusal is never counted as a repeat.
				BeforeToolCall:    beforeToolCall,
				AfterToolCall:     r.hookAfterToolCall(),
				ObserveToolResult: observeRepeatTool(repeatDetector),
				// The ordered event consumer commits tool.started and acks before
				// the executor runs the tool, so the assistant call is durable
				// first even though the event stream is buffered (#524).
				StartAck: true,
			},
		},
		EventBuffer: 32,
		SessionID:   lease.Scope.SessionID.String(),
		// The run is triggered by its trailing user message(s); they are the
		// prompt whose message lifecycle pi emits.
		PromptCount: promptCount,
		// Guide input is injected inside the running turn: the loop polls this
		// before the first request, after every completed turn (all sibling tool
		// results committed) and again after PrepareNextTurn.
		GetSteeringMessages: feed.poll,
		// The request boundary is where the consumption fact is pinned: the loop
		// has appended the pending steering messages and is about to call the
		// provider, so the snapshot is exactly what this request presents. The
		// runner reads it by request order (structural alignment), never by
		// "current feed state" — the loop may run ahead through the event buffer.
		PrepareRequest: func(ctx context.Context, req loop.PrepareRequestContext) *loop.RequestUpdate {
			feed.beginRequest()
			if r.Hooks != nil && req.Context != nil {
				req.Context.Messages = r.Hooks.EmitContext(ctx, req.Context.Messages)
			}
			return nil
		},
		ShouldStopAfterTurn: func(ctx context.Context, agentCtx *agentcore.AgentContext) bool {
			turns++
			// MaxTurns == 0 means unlimited (issue #600); only an explicit
			// positive cap stops the run and labels it max_turns.
			if r.MaxTurns > 0 && turns >= r.MaxTurns {
				maxTurnsHit.Store(true)
				return true
			}
			return false
		},
		ShouldStopAfterAssistant: func(ctx context.Context, _ agentcore.AgentMessage) bool {
			return r.SessionFrozen != nil && r.SessionFrozen(ctx, lease.Scope)
		},
	}
	if r.PromptCache {
		// The tracker is the production caller of promptcache.Tracker: it turns
		// consecutive plans of this session into an invalidation fact, logged at
		// info when the cached prefix cannot be reused and at debug when it can.
		tracker := r.promptTracker()
		stream := lease.Scope.SessionID.String()
		cfg.OnPromptPrefix = func(model string, plan promptcache.Plan) {
			change := tracker.ObserveStream(stream, model, plan)
			if change.Invalidated {
				r.Logger.Info("prompt prefix invalidated",
					"session_id", lease.Scope.SessionID,
					"model", model,
					"digest", change.Digest,
					"reasons", change.Reasons)
				return
			}
			r.Logger.Debug("prompt prefix stable",
				"session_id", lease.Scope.SessionID,
				"model", model,
				"digest", change.Digest,
				"tools", len(plan.ToolNames),
				"boundary", plan.Boundary)
		}
	}
	// Resolve the effective checkpoint policy once for this attempt: the
	// settings gate, the checkpoint identity and retention all use the same
	// fact, and a session policy write mid-attempt cannot split them.
	attemptCheckpointPolicy := r.checkpointPolicy(ctx, lease.Scope)
	if r.Compaction != nil && r.Compaction.Settings.Enabled {
		// The model's own budget is the primary source (a 1M-context model must
		// not be compacted at the tenant's conservative default); the tenant
		// setting remains the fallback for models that declare nothing.
		window := model.ContextWindow
		if window <= 0 {
			window = r.Compaction.ContextWindow
		}
		// Compaction settings (and the hygiene extension) are configured even
		// when the window is unknown: hygiene's own bounds are token-based and
		// do not need the model's window. Auto-compaction itself still refuses
		// to run without a window.
		cfg.Compaction = r.compactionSettingsFor(attemptCheckpointPolicy, window)
		cfg.Hygiene = r.Compaction.Hygiene
		cfg.Spill = r.Compaction.Spill
		if r.Hooks != nil {
			cfg.BeforeCompaction = func(ctx context.Context, messages agentcore.MessageList) bool {
				result := r.Hooks.EmitSessionBeforeCompact(ctx, &hooks.SessionBeforeCompactEvent{
					Reason: hooks.CompactReasonThreshold,
				})
				return result.Cancel
			}
		}
		cfg.SpillScope = spill.Scope{
			TenantID:  lease.Scope.TenantID.String(),
			SessionID: lease.Scope.SessionID.String(),
		}
		cfg.OnHygiene = func(_ context.Context, report compaction.HygieneReport) {
			logHygiene(r.Logger, lease, report)
		}
		if window > 0 {
			cfg.ContextWindow = window
		}
	}
	// The request overlay of the resolved model travels to the provider as
	// opaque options; nothing in the kernel interprets it.
	if len(model.RequestPatch) > 0 {
		cfg.Extra = model.RequestPatch
	}
	// The prompt that actually goes on the wire: the host renders its dynamic
	// sections (MCP, plugin, skills) around the binding's preamble, so the digest
	// must be taken here, not over the binding text. A reader of run.finished then
	// sees which prompt answered the attempt — including a host-side section
	// change that leaves the agent's own text untouched.
	// A `/skill:<name>` command pins the skill for the NEXT turn by appending a
	// durable skill.loaded event. The attempt projects pending pins into the
	// system prompt by reference; no user/assistant event is fabricated.
	preloadedSection := skillPreloadSectionFor(loadedSkills)
	systemPrompt := applySkillPreloadSection(r.systemPromptFor(surface), preloadedSection)
	res.Summary.PromptHash = promptSummaryHash(surface, systemPrompt, preloadedSection != "")
	if r.Hooks != nil && promptCount > 0 {
		beforePrompt := systemPrompt
		systemPrompt = r.applyBeforeAgentStart(ctx, systemPrompt, trailingUserText(msgs))
		if systemPrompt != beforePrompt {
			res.Summary.PromptHash = digestPrompt(systemPrompt)
		}
	}
	agentCtx := &agentcore.AgentContext{
		SystemPrompt: systemPrompt,
		Messages:     msgs,
		Tools:        injectedTools,
	}
	stream := loop.StartRun(loopCtx, agentCtx, cfg)
	// The settled hook is deferred immediately after the stream starts, so it
	// fires on every exit from here on — a normal end, a commit error, a
	// cancellation or a panic — and only after the loop can no longer commit.
	if r.StreamSettled != nil {
		defer r.StreamSettled(lease.Scope)
	}
	for ev := range stream.Events() {
		spans.observe(ev)
		r.emitHookNotification(ctx, ev)
		if ctx.Err() != nil && !answerCommitted {
			// A cancel that lands after the terminal answer committed must not
			// rewrite a completed attempt as aborted (the same exception the
			// post-loop guard applies); drain the buffered tail instead.
			res.Cursor = cursor
			summary.StopReason = agentcore.StopReasonAborted
			return res, ctx.Err()
		}
		switch e := ev.(type) {
		case agentcore.TurnEndEvent:
			summary.Turns++
			if guard != nil {
				guard.checkMemory()
			}
		case agentcore.MessageUpdateEvent, agentcore.ToolExecutionUpdateEvent:
			// Streaming output is persisted as bounded draft chunks (recovery
			// evidence only; never visible to the model/transcript/SSE). A
			// draft failure is logged once and disables drafting for this
			// attempt, never failing the run.
			drafts.observe(ctx, ev)
		case agentcore.CompactionStartEvent:
			// Entry checkpoint (PI CompactionTask phase "select"): the in-memory
			// compaction has not produced a durable fact yet. The row is keyed by
			// the last committed seq, which a replay of the same log derives
			// identically. It is deleted as soon as the event is committed or the
			// attempt settles without one.
			autoTaskID = autoCompactionRequestID(cursor)
			if err := r.saveCompactionTask(ctx, lease.Scope, kernel.CompactionTaskCheckpoint{
				RequestID:     autoTaskID,
				Phase:         kernel.CompactionPhaseSelect,
				TokensBefore:  e.TokensBefore,
				PolicyVersion: attemptCheckpointPolicy.Version(),
			}); err != nil {
				r.Logger.Warn("save automatic compaction entry checkpoint",
					"session_id", lease.Scope.SessionID, "request_id", autoTaskID, "err", err)
			}
		case agentcore.CompactionEvent:
			// The loop compacted its in-memory context. The compaction event is
			// the durable fact (the summary and the kept boundary), and it is
			// committed here, in the ordered consumer, so it can never precede
			// the messages it summarizes: every MessageEnd/ToolExecutionEnd
			// emitted before it was committed above.
			if e.ErrorMessage != "" || strings.TrimSpace(e.Summary) == "" {
				// A failed compaction is observable on the event stream only; it
				// has no fact to persist (the context was left unchanged).
				r.deleteCompactionTask(ctx, lease.Scope, autoTaskID)
				if r.Hooks != nil {
					r.Hooks.Emit(ctx, &hooks.SessionCompactFailedEvent{
						Reason: "threshold", ErrorMessage: e.ErrorMessage, Aborted: ctx.Err() != nil,
					})
				}
				if r.CheckpointMetrics != nil {
					r.CheckpointMetrics.CheckpointFailed("summary")
				}
				continue
			}
			if r.Hooks != nil {
				r.Hooks.Emit(ctx, &hooks.SessionCompactEvent{Reason: "threshold"})
			}
			// The checkpoint anchor is computed before the commit so the event
			// payload can carry it: that is what lets a later attempt recover a
			// lost projection from the event alone. The pre-commit mapping equals
			// the post-commit one because the compaction event itself is excluded.
			// The pre-commit mapping uses the attempt's load high-water mark as
			// its upper bound (the same boundary the attempt-start log had).
			preAnchor := int64(0)
			switch {
			case feed.handedAny():
				r.Logger.Debug("checkpoint left unanchored: guide input injected", "session_id", lease.Scope.SessionID)
			case movedStart < initialLen && e.FirstKeptTranscriptIndex >= movedStart && e.FirstKeptTranscriptIndex < initialLen:
				r.Logger.Debug("checkpoint left unanchored: cut in moved unread inputs", "session_id", lease.Scope.SessionID,
					"first_kept", e.FirstKeptTranscriptIndex, "moved_start", movedStart, "initial_len", initialLen)
			default:
				preAnchor = r.checkpointAnchor(ctx, lease.Scope, e.FirstKeptTranscriptIndex, res.ReadThrough+1)
			}
			raw, err := marshalPayload(map[string]any{
				"summary":             e.Summary,
				"summaryHash":         kernel.CheckpointSummaryHash(e.Summary),
				"reason":              "threshold",
				"tokensBefore":        e.TokensBefore,
				"tokensAfter":         e.TokensAfter,
				"firstKept":           e.FirstKeptIndex,
				"firstKeptTranscript": e.FirstKeptTranscriptIndex,
				"keptFromSeq":         preAnchor,
				"summarized":          e.SummarizedCount,
				"kept":                e.KeptCount,
				"timestamp":           time.Now().UnixMilli(),
				"requestId":           autoTaskID,
				"policyVersion":       attemptCheckpointPolicy.Version(),
			})
			if err != nil {
				r.Logger.Warn("persist compaction", "err", err)
				r.deleteCompactionTask(ctx, lease.Scope, autoTaskID)
				if r.CheckpointMetrics != nil {
					r.CheckpointMetrics.CheckpointFailed("save")
				}
				continue
			}
			seq, err := r.commitEvent(ctx, lease, kernel.CommitRequest{
				Kind:    kernel.KindCompaction,
				Payload: raw,
			})
			if err != nil {
				// The loop already compacted its in-memory context; failing the
				// attempt would replay the turn from the uncompacted log. Keep
				// the run moving and let the next turn try again. No event exists,
				// so the entry marker is stale.
				r.Logger.Warn("persist compaction", "err", err)
				r.deleteCompactionTask(ctx, lease.Scope, autoTaskID)
				if r.CheckpointMetrics != nil {
					r.CheckpointMetrics.CheckpointFailed("save")
				}
				continue
			}
			cursor = seq
			if r.Checkpoints == nil {
				r.deleteCompactionTask(ctx, lease.Scope, autoTaskID)
				continue
			}
			// The checkpoint is a projection of the event just committed. Its
			// save is best-effort by contract: a failure is logged and never
			// rolls the event back, and replay falls back to the full log.
			//
			// The cut index is in in-memory order, but checkpointAnchor resolves
			// it against log-order seqs. Two situations make that mapping
			// unusable: presentUnreadInputLast moved unread inputs to the tail
			// (a cut in the moved block would resolve to a later seq and drop the
			// input), and the loop injected guide messages at a turn boundary
			// (their log seq order can differ from injection order). In both
			// cases the sample is "replay the full log" (kept_from_seq NULL)
			// instead of guessing a boundary: duplication is recoverable, a lost
			// input is not.
			anchor := int64(0)
			switch {
			case feed.handedAny():
				r.Logger.Debug("checkpoint left unanchored: guide input injected", "session_id", lease.Scope.SessionID, "seq", seq)
			case movedStart < initialLen && e.FirstKeptTranscriptIndex >= movedStart && e.FirstKeptTranscriptIndex < initialLen:
				r.Logger.Debug("checkpoint left unanchored: cut in moved unread inputs", "session_id", lease.Scope.SessionID,
					"seq", seq, "first_kept", e.FirstKeptTranscriptIndex, "moved_start", movedStart, "initial_len", initialLen)
			default:
				anchor = r.checkpointAnchor(ctx, lease.Scope, e.FirstKeptTranscriptIndex, seq)
			}
			saveStarted := time.Now()
			if err := r.Checkpoints.SaveCheckpoint(ctx, lease.Scope, kernel.CheckpointRecord{
				UptoSeq:       seq,
				KeptFromSeq:   anchor,
				Summary:       e.Summary,
				TokensBefore:  e.TokensBefore,
				TokensAfter:   e.TokensAfter,
				PolicyVersion: attemptCheckpointPolicy.Version(),
			}); err != nil {
				r.Logger.Warn("save checkpoint", "session_id", lease.Scope.SessionID, "seq", seq, "err", err)
				if r.CheckpointMetrics != nil {
					r.CheckpointMetrics.CheckpointFailed("save")
				}
			} else {
				r.Logger.Info("checkpoint created",
					"tenant_id", lease.Scope.TenantID,
					"session_id", lease.Scope.SessionID,
					"owner", lease.Token.Owner,
					"epoch", lease.Token.Epoch,
					"cut_seq", seq,
					"kept_from_seq", anchor,
					"policy_version", attemptCheckpointPolicy.Version(),
					"tokens_before", e.TokensBefore,
					"tokens_after", e.TokensAfter,
					"reason", e.Reason,
					"duration_ms", time.Since(saveStarted).Milliseconds())
				if r.CheckpointMetrics != nil {
					r.CheckpointMetrics.CheckpointCreated(e.TokensBefore, e.TokensAfter, time.Since(saveStarted))
				}
				// The event and its projection are durable; the entry marker is
				// finished. A delete failure leaves a stale row that the next
				// attempt discards (the committed event is already projected).
				r.deleteCompactionTask(ctx, lease.Scope, autoTaskID)
				r.pruneCheckpointsFor(ctx, lease.Scope, attemptCheckpointPolicy)
			}
		case agentcore.MessageEndEvent:
			// User prompts and tool results are persisted by their own paths
			// (input submission / tool_execution_end); only assistant answers
			// belong to assistant.message.
			if e.Message.Role() != agentcore.RoleAssistant {
				continue
			}
			committedText := ""
			committed := e.Message
			if assistant, ok := e.Message.(agentcore.AssistantMessage); ok {
				// The body a resumed preview may be seeded with: text blocks
				// only. Thinking and tool-call content never become answer text.
				committedText = assistantText(assistant)
				if assistant.Usage != nil {
					summary.Tokens.Input += assistant.Usage.InputTokens
					summary.Tokens.Output += assistant.Usage.OutputTokens
					// The final context size is the request's full context: input
					// (the uncached remainder), output, and cache read/write. This
					// matches compaction.calculateContextTokens and the client's
					// usage fallback; reporting only InputTokens undercounts a
					// prompt-cached provider (Anthropic reports cache separately;
					// OpenAI/Responses subtract it from input). An error/aborted
					// answer is not a usable measurement and never advances the
					// context size (mirroring compaction.usageApplies).
					if assistant.StopReason != agentcore.StopReasonError && assistant.StopReason != agentcore.StopReasonAborted {
						if total := contextTokensOf(assistant.Usage); total > 0 {
							summary.Context.Tokens = total
						}
					}
				}
				if assistant.StopReason != "" {
					summary.StopReason = assistant.StopReason
				}
				if assistant.StopReason == agentcore.StopReasonEndTurn {
					// A terminal answer is in the log: the attempt's work is done,
					// whatever the caller decides afterwards.
					answerCommitted = true
				}
				if assistant.StopReason == agentcore.StopReasonError {
					summary.ErrorMessage = assistant.ErrorMessage
				}
				// Stamp the commit clock on a copy: providers never set Timestamp,
				// so an unstamped payload would read as epoch 0 on the timeline.
				// The loop's in-memory message stays untouched.
				if assistant.Timestamp == 0 {
					assistant.Timestamp = time.Now().UnixMilli()
					committed = assistant
				}
			}
			raw, err := marshalPayload(committed)
			if err != nil {
				res.Cursor = cursor
				return res, err
			}
			// Record what this answer consumed: the committed user inputs this
			// request presented to the model (the transcript it was built from
			// plus every guide input the loop has injected since). owedTurn uses
			// the union of these sets (not a watermark) to decide what is still
			// owed.
			raw, err = attachInputSeqs(raw, mergeInputSeqs(inputSeqs, feed.takeRequestSeqs()))
			if err != nil {
				res.Cursor = cursor
				return res, err
			}
			seq, err := r.commitEvent(ctx, lease, kernel.CommitRequest{
				Kind:         kernel.KindAssistantMessage,
				GenerationID: generation.next(),
				Payload:      raw,
			})
			if err != nil {
				res.Cursor = cursor
				return res, err
			}
			cursor = seq
			// The committed assistant.message supersedes the attempt's streaming
			// drafts: clear them now (the committed fact is the only visible truth).
			drafts.finalizeCommitted(ctx)
			// Tell the product layer which seq the streamed text just acquired:
			// the committed body is now in the log, so its live partial draft
			// must be dropped (the committed event stream owns the body). The
			// callback is advisory and must never fail the run.
			if r.MessageCommitted != nil {
				// The committed body travels with the boundary: the product
				// layer drops only the draft that equals it or came from a
				// finished provider stream, so a late callback cannot touch a
				// newer stream's live draft.
				r.MessageCommitted(lease.Scope, seq, committedText)
			}
			if guard != nil {
				guard.checkUsage(summary.Tokens.Input, summary.Tokens.Output)
			}
		case agentcore.ToolExecutionStartEvent:
			// The ordered consumer is where tool.started becomes durable. It
			// runs after the assistant message that requested the call (the
			// stream is FIFO) and before the executor proceeds (Ack), so the
			// log order is call -> start -> result regardless of buffering.
			var args json.RawMessage
			if raw, ok := e.Args.(json.RawMessage); ok {
				args = raw
			} else if raw, ok := e.Args.([]byte); ok {
				args = raw
			}
			startErr := r.toolStartRecorder(lease)(ctx, agentcore.AgentToolCall{
				ID: e.ToolCallID, Name: e.ToolName, Arguments: args,
			})
			if e.Ack != nil {
				e.Ack <- startErr
				close(e.Ack)
			}
		case agentcore.ToolExecutionEndEvent:
			timing := ToolTiming{Tool: e.ToolName, IsError: e.IsError}
			if e.DurationMs != nil {
				timing.DurationMs = *e.DurationMs
			}
			summary.ToolTimings = append(summary.ToolTimings, timing)
			msg := agentcore.ToolResultMessage{
				RoleField:  agentcore.RoleToolResult,
				ToolCallID: e.ToolCallID,
				ToolName:   e.ToolName,
				Content:    e.Result.Content,
				Details:    e.Result.Details,
				IsError:    e.IsError,
				// The execution timing travels with the durable result so the
				// timeline derives startedAt from timestamp - durationMs.
				DurationMs: e.DurationMs,
			}
			seq, err := r.appendToolResult(ctx, lease, msg)
			if err != nil {
				res.Cursor = cursor
				return res, err
			}
			cursor = seq
			if guard != nil {
				guard.recordToolResult(e.IsError, e.ToolName, e.ToolCallID)
			}
		}
	}
	// A guardrail abort is this attempt's outcome. It is checked before the
	// cancellation guard: the guard cancels only this attempt's context, and the
	// run must settle as failed (not as an operator cancellation).
	if guard != nil {
		if err := guard.err(); err != nil {
			res.Cursor = cursor
			summary.StopReason = agentcore.StopReasonAborted
			return res, err
		}
	}
	// A cancel that lands while the loop is settling is invisible to the per-event
	// check above: Emit honours the context, so the loop's remaining events are
	// dropped and this consumer sees a plain channel close. The attempt must not
	// settle as a clean finish in that case — the worker's terminal-outcome rule
	// reads the returned error, and "done" would claim an answer nobody produced.
	// The one honest exception is an attempt whose final answer is already
	// committed: that work is done, and reporting it cancelled would hide it.
	if ctxErr := ctx.Err(); ctxErr != nil && !answerCommitted {
		res.Cursor = cursor
		summary.StopReason = agentcore.StopReasonAborted
		return res, ctxErr
	}
	if maxTurnsHit.Load() {
		summary.StopReason = StopReasonMaxTurns
	}
	if _, err := stream.Result(ctx); err != nil && !errors.Is(err, context.Canceled) {
		res.Cursor = cursor
		return res, err
	}
	// The final context size is the transcript the loop ended with; steering may
	// have extended it beyond the messages this attempt loaded.
	summary.Context.Messages = len(agentCtx.Messages)
	summary.Tokens.Total = summary.Tokens.Input + summary.Tokens.Output
	res.Cursor = cursor
	return res, nil
}

// generation names one model generation: the seq of the newest committed user
// message the run answers plus the ordinal of the assistant message among the
// messages committed after that user message. Both terms are read back from the
// committed log, so a retried run derives exactly the same id as the attempt it
// is resuming and the kernel reuses the committed fact instead of appending a
// second answer (contract-kernel: generationId idempotency).
type generation struct {
	promptSeq int64
	ordinal   int
}

// lastEventSeq returns the newest committed seq, or 0 for an empty log. The
// usage ledger stores it as the request's metadata position; an empty session
// (a manual compaction before any event) must not panic.
func lastEventSeq(events []store.Event) int64 {
	if len(events) == 0 {
		return 0
	}
	return events[len(events)-1].Seq
}

// generationBase reads the generation identity of the next model call out of
// the committed transcript.
func generationBase(events []store.Event) generation {
	var g generation
	for _, ev := range events {
		switch ev.Kind {
		case store.EventUserMessage:
			g.promptSeq = ev.Seq
			g.ordinal = 0
		case store.EventAssistantMessage:
			g.ordinal++
		}
	}
	return g
}

// next returns the generation id for the next assistant message and advances
// the ordinal.
func (g *generation) next() string {
	id := fmt.Sprintf("u%d-a%d", g.promptSeq, g.ordinal)
	g.ordinal++
	return id
}

// owedTurn reports whether the run must produce a model turn.
//
// The authoritative rule is the consumption fact recorded in the log: every
// assistant message carries payload.inputSeqs — the committed user inputs that
// request presented to the model. A user message no assistant references is
// unanswered, whatever the watermark says. This is what makes queue and guide
// inputs exact across crashes and interleavings:
//
//   - an answer committed before a crash has already consumed its inputs, so a
//     successor does not answer them twice;
//   - an attempt killed before committing its answer consumed nothing, so its
//     inputs stay owed;
//   - a guide input consumed in a turn and a queue input left for the next turn
//     are distinguished by their seqs, not by their position relative to a
//     watermark.
//
// Legacy logs (no assistant message carries inputSeqs) fall back to the old
// watermark + tail heuristic, so historical sessions keep working. A log that
// straddles the upgrade (some answers carry the fact, older ones do not) keeps
// the legacy decision for the pre-upgrade prefix: re-deciding those inputs from
// inputSeqs alone would answer them a second time.
//
// Independently of input consumption, the newest assistant message carrying
// tool calls means the loop must fill their results and continue.
//
// Bookkeeping events (run.started, run.failed, run.finished, compaction) never
// answer input.
func owedTurn(events []store.Event, readWatermark int64) bool {
	if unread, known := unreadInputs(events, readWatermark); known {
		// A terminal failure (stopReason error/aborted) is not an answer: the
		// turn it was producing was never completed, so the loop must run it
		// again. Without this a failed second turn after a completed tool turn
		// would leave nothing owed and the retry would settle the run "done"
		// without ever calling the model.
		return len(unread) > 0 || newestAssistantHasToolCalls(events) || newestAssistantTerminallyFailed(events)
	}
	return legacyOwedTurn(events, readWatermark)
}

// unreadInputs returns the committed user inputs that still owe an answer, plus
// whether the log carries any consumption fact at all.
//
// A terminal failure (stopReason error/aborted) does NOT consume its input: the
// model saw it but produced no answer, so the input stays owed and a retry
// re-asks. Only a completed turn (end_turn/tool_use/…) is an answer.
//
// The upgrade boundary is the seq of the first assistant message carrying
// inputSeqs: everything committed before it was decided by the old watermark
// heuristic, and an input below it that the watermark already covered is
// treated as answered (re-answering old input is the one outcome this fact
// must never cause).
func unreadInputs(events []store.Event, readWatermark int64) (map[int64]bool, bool) {
	// withdrawn names requestIds an input.withdraw fact removed (change
	// keel-message-cards): a withdrawn input is never consumed by a later run,
	// so it must not re-open the queue in order to drain the card the client
	// just deleted.
	withdrawn := map[string]bool{}
	// The cheap kind-only pass collects the user inputs and any withdraw facts.
	// Neither needs an assistant payload parse.
	var users []store.Event
	for _, ev := range events {
		switch ev.Kind {
		case store.EventInputWithdraw:
			var payload struct {
				RequestID string `json:"requestId"`
			}
			if err := json.Unmarshal(ev.Payload, &payload); err == nil && payload.RequestID != "" {
				withdrawn[payload.RequestID] = true
			}
		case store.EventUserMessage:
			users = append(users, ev)
		}
	}
	// Walk assistants from the end. Every committed assistant message carries
	// its inputSeqs, and in practice each answer lists the whole transcript
	// prefix, so the newest successful answer covers every earlier input: after
	// it, any input still unanswered is newer than that answer and no earlier
	// answer can consume it. That makes the common case one payload parse
	// instead of one per answer — the per-attempt cost used to grow with the
	// session transcript (jixoai/keel#538).
	answered := make(map[int64]bool)
	var boundary int64
	known := false
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev.Kind != store.EventAssistantMessage {
			continue
		}
		var payload struct {
			InputSeqs  []int64 `json:"inputSeqs"`
			StopReason string  `json:"stopReason"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			continue
		}
		if len(payload.InputSeqs) == 0 {
			continue
		}
		if !known || ev.Seq < boundary {
			boundary = ev.Seq
		}
		known = true
		if payload.StopReason == agentcore.StopReasonError || payload.StopReason == agentcore.StopReasonAborted {
			// A terminal failure presented the input but produced no answer; it
			// consumes nothing, so the input stays owed (the retry re-asks).
			// Keep walking: an earlier completed answer may still have consumed
			// earlier inputs, and the pre-upgrade boundary lives further back.
			continue
		}
		for _, seq := range payload.InputSeqs {
			answered[seq] = true
		}
		// Stop as soon as every input that could be consumed by an earlier
		// assistant is consumed: an unscanned assistant has seq < ev.Seq, so an
		// input whose seq is above ev.Seq cannot appear in it. Any input left
		// unanswered above this point (the current unread tail) is already final,
		// and boundary <= ev.Seq, so the pre-upgrade rule cannot apply to it.
		wantMore := false
		for _, ev2 := range users {
			if !answered[ev2.Seq] && ev2.Seq < ev.Seq {
				wantMore = true
				break
			}
		}
		if !wantMore {
			break
		}
	}
	if !known {
		return nil, false
	}
	unread := make(map[int64]bool)
	for _, ev := range users {
		if answered[ev.Seq] {
			continue
		}
		if len(withdrawn) > 0 {
			var payload struct {
				RequestID string `json:"requestId"`
			}
			if err := json.Unmarshal(ev.Payload, &payload); err == nil && payload.RequestID != "" && withdrawn[payload.RequestID] {
				continue
			}
		}
		// A pre-upgrade input that the watermark already covered keeps the old
		// decision. This holds even when a boundary message *presented* it: the
		// boundary message may itself be a terminal failure (the first
		// post-upgrade attempt failed), and its presentation consumed nothing.
		if ev.Seq < boundary && readWatermark > 0 && ev.Seq <= readWatermark {
			continue
		}
		unread[ev.Seq] = true
	}
	return unread, true
}

// newestAssistantTerminallyFailed reports whether the newest assistant message
// is a terminal failure (the provider errored or the turn was aborted). Such a
// message is a record of an attempt, not an answer: the turn still owes work.
func newestAssistantTerminallyFailed(events []store.Event) bool {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind != store.EventAssistantMessage {
			continue
		}
		var payload struct {
			StopReason string `json:"stopReason"`
		}
		if err := json.Unmarshal(events[i].Payload, &payload); err != nil {
			return false
		}
		return payload.StopReason == agentcore.StopReasonError || payload.StopReason == agentcore.StopReasonAborted
	}
	return false
}

// newestAssistantHasToolCalls reports whether the newest assistant message
// declares tool calls (their results may still be missing after a crash).
func newestAssistantHasToolCalls(events []store.Event) bool {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind != store.EventAssistantMessage {
			continue
		}
		var m agentcore.AssistantMessage
		if err := json.Unmarshal(events[i].Payload, &m); err != nil {
			// A payload that cannot be decoded cannot be answered for; the
			// transcript skips it with a diagnostic.
			return false
		}
		return len(m.ToolCalls()) > 0
	}
	return false
}

// legacyOwedTurn is the pre-inputSeqs heuristic, kept for logs that predate the
// consumption fact (and for messages persisted by helpers that do not record
// it). New logs never take this path.
//
// Bookkeeping kinds are skipped when reading the log tail: a failed attempt
// commits its summary and settles without ever producing an answer, so
// "run.finished is the newest event" says nothing about whether the input was
// answered. Reading the tail literally would strand the input of every
// deployment whose very first attempt fails before committing anything (an
// unrunnable selection, a missing credential): the watermark that attempt
// recorded covers the input, so the retry would settle done with no answer at
// all.
func legacyOwedTurn(events []store.Event, readWatermark int64) bool {
	if readWatermark > 0 {
		for _, ev := range events {
			if ev.Kind == store.EventUserMessage && ev.Seq > readWatermark {
				return true
			}
		}
	}
	for i := len(events) - 1; i >= 0; i-- {
		switch events[i].Kind {
		case store.EventUserMessage:
			return true
		case store.EventAssistantMessage, store.EventToolResult:
			return newestAssistantHasToolCalls(events)
		default:
			// Every non-transcript kind is bookkeeping (run.*, task.*, fs.*,
			// config.*, placement.*, supervision.*, guardrail.*, resume.attempt,
			// notification.*). It must not hide an owed input: a resume.attempt
			// committed after the user.message is exactly the W8 case where the
			// old "break on anything unknown" rule settled a resumed run without
			// ever calling the model.
			continue
		}
	}
	return newestAssistantHasToolCalls(events)
}

// fillMissingToolResults executes tool calls that a crashed process left
// unresolved. The call is at-least-once; tools are expected to be idempotent or
// to carry their own idempotency keys.
//
// The registry is the attempt's filtered surface (toolsForRun), not the host
// one: recovery replays work the same agent asked for under the same grants, so
// a call outside the surface must fail as an unknown tool rather than execute.
func (r *Runner) fillMissingToolResults(ctx context.Context, lease kernel.Lease, msgs agentcore.MessageList, seqs []int64, cursor int64, tools *agenttool.ToolRegistry, guard *runGuard, repeat *repeatToolDetector) (agentcore.MessageList, []int64, int64, error) {
	lastAssistant := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if _, ok := msgs[i].(agentcore.AssistantMessage); ok {
			lastAssistant = i
			break
		}
	}
	if lastAssistant < 0 {
		return msgs, seqs, cursor, nil
	}
	assistant, _ := msgs[lastAssistant].(agentcore.AssistantMessage)
	calls := assistant.ToolCalls()
	if len(calls) == 0 {
		return msgs, seqs, cursor, nil
	}
	done := map[string]bool{}
	for _, m := range msgs[lastAssistant+1:] {
		if tr, ok := m.(agentcore.ToolResultMessage); ok {
			done[tr.ToolCallID] = true
		}
	}
	var missing []agentcore.AgentToolCall
	for _, c := range calls {
		if !done[c.ID] {
			missing = append(missing, agentcore.AgentToolCall{ID: c.ID, Name: c.Name, Arguments: c.Arguments})
		}
	}
	if len(missing) == 0 {
		return msgs, seqs, cursor, nil
	}
	r.Logger.Warn("resuming unresolved tool calls", "session", lease.Scope.SessionID, "count", len(missing))
	// Recovery replays calls the same agent asked for; they pass through the
	// same authorization seam as a live call, so a revoked grant cannot be
	// resurrected by a crash/restart. The guardrails apply too: a recovered
	// attempt is still one attempt.
	before := r.toolAccessGuard(lease.Scope)
	if guard != nil {
		before = guard.composeBefore(before)
	}
	if r.Hooks != nil {
		before = r.hookBeforeToolCall(before)
	}
	var observe func(agentcore.AgentToolCall, bool)
	if repeat != nil {
		observe = repeat.observe
	}
	results, _ := agenttool.ExecuteToolCalls(ctx, agenttool.BatchConfig{
		ToolExecutorConfig: agenttool.ToolExecutorConfig{
			Registry:          tools,
			BeforeToolCall:    before,
			AfterToolCall:     r.hookAfterToolCall(),
			ObserveToolResult: observe,
			// A recovered call is a real re-execution: it must leave the same
			// start fact as a live call (deduped by toolCallId when the crashed
			// attempt already committed it).
			OnToolStart: r.toolStartRecorder(lease),
		},
	}, missing, nil)
	for _, tr := range results {
		if guard != nil {
			guard.recordToolResult(tr.IsError, tr.ToolName, tr.ToolCallID)
		}
		msgs = append(msgs, tr)
		// A re-executed result was not read from the log: it belongs after the
		// call it answers, never in the "unread input" set.
		seqs = append(seqs, 0)
		seq, err := r.appendToolResult(ctx, lease, tr)
		if err != nil {
			return msgs, seqs, cursor, err
		}
		cursor = seq
	}
	return msgs, seqs, cursor, nil
}

// presentUnreadInputLast moves the user messages no committed answer consumed
// (unread(seq)) to the end of the transcript, keeping their relative order. The
// rest of the transcript — including the previous attempt's answer, which sits
// AFTER that input in the log — stays in front. A model then sees the input it
// owes an answer to as its prompt, so the input is actually answered (and any
// tool call it triggers executes) instead of being swallowed by an answer to
// older input.
//
// The seq slice moves in lockstep with the messages: the assistant message's
// inputSeqs consumption fact and a checkpoint anchor both pair the two by index,
// and a reorder that left seqs behind would attribute the wrong committed input
// to the reordered message.
//
// The returned movedStart is the index where the moved block begins (== len of
// the transcript when nothing moved). A checkpoint index that lands in that
// block cannot be resolved against the log-order seqs (the moved message's seq
// is older than the message occupying its in-memory position), so the caller
// must treat it as unanchorable rather than guess.
//
// unread is the caller's rule: the inputSeqs consumption fact for new logs, the
// read watermark for legacy ones.
func presentUnreadInputLast(msgs agentcore.MessageList, seqs []int64, unread func(seq int64) bool) (agentcore.MessageList, []int64, int) {
	if len(msgs) == 0 || len(seqs) != len(msgs) {
		return msgs, seqs, len(msgs)
	}
	kept := make(agentcore.MessageList, 0, len(msgs))
	keptSeqs := make([]int64, 0, len(seqs))
	moved := make(agentcore.MessageList, 0, len(msgs))
	movedSeqs := make([]int64, 0, len(seqs))
	for i, m := range msgs {
		// seq 0 marks a message rebuilt in-process (a re-executed tool result),
		// never a committed user input.
		if m.Role() == agentcore.RoleUser && seqs[i] > 0 && unread(seqs[i]) {
			moved = append(moved, m)
			movedSeqs = append(movedSeqs, seqs[i])
			continue
		}
		kept = append(kept, m)
		keptSeqs = append(keptSeqs, seqs[i])
	}
	if len(moved) == 0 {
		return msgs, seqs, len(msgs)
	}
	// An unread input already at the tail (the common queue case: the run was
	// claimed for it) needs no reorder. Reporting it as a moved block would
	// make every checkpoint cut at that boundary look unanchorable after the
	// turn consumed it, and the projection would be pruned unused.
	alreadyLast := true
	for i, seq := range movedSeqs {
		if seqs[len(kept)+i] != seq {
			alreadyLast = false
			break
		}
	}
	if alreadyLast {
		return msgs, seqs, len(msgs)
	}
	return append(kept, moved...), append(keptSeqs, movedSeqs...), len(kept)
}

// prependSessionContext merges this attempt's extra context blocks into the last
// user message's content, in memory. The message is copied, never mutated, so
// the transcript value read from the log stays untouched. A transcript with no
// user message gets one trailing synthetic message: losing the context would be
// worse than an extra turn of context.
func prependSessionContext(msgs agentcore.MessageList, contents []agentcore.Content) agentcore.MessageList {
	if len(contents) == 0 {
		return msgs
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role() != agentcore.RoleUser {
			continue
		}
		user, ok := msgs[i].(agentcore.UserMessage)
		if !ok {
			return msgs
		}
		merged := make(agentcore.ContentList, 0, len(contents)+len(user.Content))
		merged = append(merged, contents...)
		merged = append(merged, user.Content...)
		user.Content = merged
		out := append(agentcore.MessageList(nil), msgs...)
		out[i] = user
		return out
	}
	contextOnly := agentcore.UserMessage{
		RoleField: agentcore.RoleUser,
		Content:   append(agentcore.ContentList(nil), contents...),
		Timestamp: time.Now().UnixMilli(),
	}
	return append(msgs, contextOnly)
}

// loadEventsLegacy removed: the run path streams the bounded model view
// (see streamModelView in stream.go, issue #680). The helpers below remain for
// pure-function test coverage of the checkpoint validation rules; they no
// longer sit on any run path.

// modelView returns the events that build the model transcript for tests and
// migration helpers (pure-function path). The run path uses streamModelView,
// which reads pages through the bounded seam without materialising the log.
func (r *Runner) modelView(ctx context.Context, scope kernel.Scope, events []store.Event) ([]store.Event, *agentcore.CompactionMessage, int64) {
	return r.loadModelView(ctx, scope, events, 0, false, true)
}

// loadModelView is the pure-model-view projection used by tests and
// checkpointAnchor helpers: with an anchored checkpoint it returns the events
// from kept_from_seq (skipping compaction rows up to upto_seq) and the
// reconstructed summary message; without a usable projection it returns the
// full events slice unchanged (fail closed).
func (r *Runner) loadModelView(ctx context.Context, scope kernel.Scope, events []store.Event, readWatermark int64, guardUnread, observe bool) ([]store.Event, *agentcore.CompactionMessage, int64) {
	if r.Checkpoints == nil {
		return events, nil, 0
	}
	cp, found, err := r.Checkpoints.LoadCheckpoint(ctx, scope)
	if err != nil {
		// The checkpoint is a projection: a read failure must not stop the run.
		r.Logger.Warn("load checkpoint", "session_id", scope.SessionID, "err", err)
		if observe && r.CheckpointMetrics != nil {
			r.CheckpointMetrics.CheckpointFailed("load")
		}
		return events, nil, 0
	}
	if !found {
		return events, nil, 0
	}
	if problem := corruptCheckpointReason(cp, events); problem != "" {
		r.Logger.Warn("checkpoint unusable; rebuilding from the full event log",
			"session_id", scope.SessionID, "checkpoint_seq", cp.UptoSeq, "reason", problem)
		if observe && r.CheckpointMetrics != nil {
			r.CheckpointMetrics.CheckpointFailed("corrupt")
		}
		return events, nil, 0
	}
	if guardUnread && unreadBelowCheckpoint(events, readWatermark, cp.KeptFromSeq) {
		r.Logger.Warn("checkpoint hides an unread input; rebuilding from the full event log",
			"session_id", scope.SessionID, "checkpoint_seq", cp.UptoSeq, "kept_from_seq", cp.KeptFromSeq)
		if observe && r.CheckpointMetrics != nil {
			r.CheckpointMetrics.CheckpointFailed("corrupt")
		}
		return events, nil, 0
	}
	if observe && r.CheckpointMetrics != nil {
		r.CheckpointMetrics.CheckpointRecovered()
	}
	if observe {
		r.Logger.Info("checkpoint recovered",
			"tenant_id", scope.TenantID,
			"session_id", scope.SessionID,
			"checkpoint_seq", cp.UptoSeq,
			"kept_from_seq", cp.KeptFromSeq,
			"policy_version", cp.PolicyVersion,
			"tokens_before", cp.TokensBefore,
			"tokens_after", cp.TokensAfter)
	}
	trimmed := make([]store.Event, 0, len(events))
	for _, ev := range events {
		if ev.Seq < cp.KeptFromSeq {
			continue
		}
		// The checkpoint stands in for its own compaction event; replaying the
		// event too would duplicate the summary. Older compaction events inside
		// the retained range are covered by the same summary (the newest
		// summary folds them in), so they are skipped as well.
		if ev.Kind == store.EventCompaction && ev.Seq <= cp.UptoSeq {
			continue
		}
		trimmed = append(trimmed, ev)
	}
	msg := checkpointMessage(cp, events)
	return trimmed, &msg, cp.UptoSeq
}

// unreadBelowCheckpoint reports whether the checkpoint's retained tail begins
// after a committed user input the attempt has not read. Such an input would be
// hidden by the summary forever (it can never be answered), so recovery must
// fail closed instead of truncating on it.
func unreadBelowCheckpoint(events []store.Event, readWatermark, keptFromSeq int64) bool {
	if keptFromSeq <= 0 {
		return false
	}
	if unread, known := unreadInputs(events, readWatermark); known {
		for seq := range unread {
			if seq > 0 && seq < keptFromSeq {
				return true
			}
		}
		return false
	}
	if readWatermark <= 0 {
		return false
	}
	for _, ev := range events {
		if ev.Kind == store.EventUserMessage && ev.Seq > readWatermark && ev.Seq < keptFromSeq {
			return true
		}
	}
	return false
}

// corruptCheckpointReason validates a projection against the committed event
// log. An empty result means the checkpoint can stand in for its summarized
// prefix. The checks prove the row names committed facts and that its summary
// hash (and, when present, the compaction event's hash) agree; they never claim
// the summary is semantically good.
func corruptCheckpointReason(cp kernel.Checkpoint, events []store.Event) string {
	if cp.UptoSeq <= 0 {
		return "missing compaction seq"
	}
	if strings.TrimSpace(cp.Summary) == "" {
		return "empty summary"
	}
	wantHash := kernel.CheckpointSummaryHash(cp.Summary)
	if cp.SummaryHash != "" && cp.SummaryHash != wantHash {
		return "summary hash does not match the summary"
	}
	if cp.KeptFromSeq <= 0 {
		return "missing tail anchor"
	}
	if cp.KeptFromSeq >= cp.UptoSeq {
		return "tail anchor is not before the compaction event"
	}
	compactionFound := false
	eventSummaryHash := ""
	tailFound := false
	tailKind := ""
	for _, ev := range events {
		if ev.Seq == cp.UptoSeq && ev.Kind == store.EventCompaction {
			compactionFound = true
			var payload struct {
				SummaryHash string `json:"summaryHash"`
			}
			if err := json.Unmarshal(ev.Payload, &payload); err == nil {
				eventSummaryHash = payload.SummaryHash
			}
		}
		if ev.Seq == cp.KeptFromSeq {
			tailFound = true
			tailKind = ev.Kind
		}
	}
	if !compactionFound {
		return "compaction event is missing"
	}
	if eventSummaryHash != "" && eventSummaryHash != wantHash {
		return "summary does not match the compaction event"
	}
	if !tailFound {
		return "retained tail anchor is missing"
	}
	if tailKind != store.EventUserMessage && tailKind != store.EventAssistantMessage {
		return "retained tail anchor is not a message boundary"
	}
	return ""
}

// checkpointMessage rebuilds the CompactionMessage a checkpoint stands for,
// preferring the projection's own token accounting and falling back to the
// committed compaction event for fields older rows did not store (tokens-before
// and timestamp).
func checkpointMessage(cp kernel.Checkpoint, events []store.Event) agentcore.CompactionMessage {
	msg := agentcore.CompactionMessage{
		RoleField:    agentcore.RoleCompaction,
		Summary:      cp.Summary,
		TokensBefore: cp.TokensBefore,
	}
	for _, ev := range events {
		if ev.Seq != cp.UptoSeq || ev.Kind != store.EventCompaction {
			continue
		}
		var p struct {
			TokensBefore int   `json:"tokensBefore"`
			Timestamp    int64 `json:"timestamp"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err == nil {
			if msg.TokensBefore == 0 {
				msg.TokensBefore = p.TokensBefore
			}
			msg.Timestamp = p.Timestamp
		}
		break
	}
	return msg
}

// checkpointAnchor resolves the seq of the first event retained by a
// compaction. It indexes the pre-compaction model view (the newest previous
// checkpoint plus committed events before uptoSeq), which both the checkpoint
// row and the compaction event's firstKept index refer to. The event-derived
// view can only be shorter than the loop's in-memory list (uncommitted
// messages), and extra unpolled inputs sit later in the log; indexing it
// therefore resolves to an earlier-or-equal boundary, never a later one that
// would drop retained messages. Zero means "not anchored": the checkpoint is
// still written, and replay falls back to the full log.
func (r *Runner) checkpointAnchor(ctx context.Context, scope kernel.Scope, firstKeptIndex int, uptoSeq int64) int64 {
	return r.checkpointAnchorBounded(ctx, scope, firstKeptIndex, uptoSeq)
}

// messageBoundaryEvent reports whether seq names a user or assistant message in
// the committed log: the only safe starts for a retained tail.
func messageBoundaryEvent(events []store.Event, seq int64) bool {
	for _, ev := range events {
		if ev.Seq == seq {
			return ev.Kind == store.EventUserMessage || ev.Kind == store.EventAssistantMessage
		}
	}
	return false
}

// checkpointPolicy is the effective checkpoint policy of this attempt. A
// resolver (the session policy service) is authoritative when set: it narrows
// the tenant policy with the session override and can fail; a failure falls
// back to the generation policy, because a policy read must never stop a run.
// Without a resolver the generation policy is used directly.
func (r *Runner) checkpointPolicy(ctx context.Context, scope kernel.Scope) compaction.CheckpointPolicy {
	fallback := r.generationCheckpointPolicy()
	if r.CheckpointPolicies == nil {
		return fallback
	}
	policy, err := r.CheckpointPolicies.CheckpointPolicy(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		r.Logger.Warn("resolve checkpoint policy", "session_id", scope.SessionID, "err", err)
		if r.CheckpointMetrics != nil {
			r.CheckpointMetrics.CheckpointFailed("policy")
		}
		return fallback
	}
	if err := policy.Validate(); err != nil {
		r.Logger.Warn("invalid checkpoint policy", "session_id", scope.SessionID, "err", err)
		return fallback
	}
	return policy
}

// generationCheckpointPolicy is the policy frozen into this runner's
// CompactionOptions. A host that supplies one is authoritative; otherwise the
// policy is derived from the loop settings so the historical deployment keeps
// its behavior (automatic compaction on/off, the same retained budget,
// unlimited projections, no expiry). The derived policy still allows manual
// compaction because the loop settings never modeled it.
func (r *Runner) generationCheckpointPolicy() compaction.CheckpointPolicy {
	if r.Compaction != nil && r.Compaction.Policy != nil {
		return *r.Compaction.Policy
	}
	policy := compaction.DefaultCheckpointPolicy()
	policy.ManualCompact = true
	if r.Compaction != nil {
		policy.Enabled = r.Compaction.Settings.Enabled
		policy.RetainTokens = r.Compaction.Settings.KeepRecentTokens
	}
	return policy
}

// compactionSettings derives the loop's settings from the configured ones and
// the effective checkpoint policy. An absolute policy threshold is expressed as
// a reserve against the window the attempt actually runs with, so the loop's
// existing trigger (tokens > window - reserve) is exactly the policy threshold.
func (r *Runner) compactionSettings(ctx context.Context, scope kernel.Scope, window int) compaction.CompactionSettings {
	return r.compactionSettingsFor(r.checkpointPolicy(ctx, scope), window)
}

// compactionSettingsFor is compactionSettings with an already-resolved policy.
func (r *Runner) compactionSettingsFor(policy compaction.CheckpointPolicy, window int) compaction.CompactionSettings {
	if r.Compaction == nil {
		return compaction.CompactionSettings{}
	}
	settings := r.Compaction.Settings
	// The effective policy is authoritative for the loop's on/off and retained
	// budget too: a session that disables compaction or retains less must change
	// the automatic trigger, not only the projection it would write.
	settings.Enabled = policy.Enabled
	settings.KeepRecentTokens = policy.RetainTokens
	if policy.ThresholdTokens <= 0 || window <= 0 {
		return settings
	}
	reserve := window - policy.ThresholdTokens
	if reserve < 0 {
		reserve = 0
	}
	settings.ReserveTokens = reserve
	return settings
}

// pruneCheckpoints applies the policy's retention to the session's projections.
// It is best-effort like the save: the event log is the truth and a pruning
// failure never affects the run. Only the newest projection is protected by the
// seam; the policy bounds everything older.
func (r *Runner) pruneCheckpoints(ctx context.Context, scope kernel.Scope) {
	r.pruneCheckpointsFor(ctx, scope, r.checkpointPolicy(ctx, scope))
	// The requestId ledger is bounded independently of the projections, so a
	// session whose projection policy is unlimited still cannot grow it without
	// limit. The bounds are deliberately generous: recent requestIds must keep
	// replaying long after the projection they produced was pruned.
	r.pruneCheckpointRequests(ctx, scope)
}

// Bounds of the manual-compaction idempotency ledger. They are independent of
// the checkpoint policy: a requestId replay is expected to outlive its
// projection by far, but not forever.
const (
	checkpointRequestMax = 1000
	checkpointRequestTTL = 30 * 24 * time.Hour
	// compactionTaskMax bounds abandoned/in-flight task rows per session. A
	// healthy path deletes its row; this cap only catches repeated crashes.
	compactionTaskMax = 100
)

func (r *Runner) pruneCheckpointRequests(ctx context.Context, scope kernel.Scope) {
	pruner, ok := r.Checkpoints.(kernel.CheckpointRequestPruner)
	if !ok {
		return
	}
	// The caller may be a cancelled manual compaction; pruning is maintenance
	// and must not inherit that cancellation.
	pruneCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	pruned, err := pruner.PruneCheckpointRequests(pruneCtx, scope, kernel.CheckpointRequestPruneRequest{
		MaxRequests: checkpointRequestMax,
		TTL:         checkpointRequestTTL,
	})
	if err != nil {
		r.Logger.Warn("prune checkpoint requests", "session_id", scope.SessionID, "err", err)
		return
	}
	if pruned > 0 {
		r.Logger.Info("pruned checkpoint request rows", "session_id", scope.SessionID, "pruned", pruned,
			"max", checkpointRequestMax, "ttl", checkpointRequestTTL.String())
	}
	r.pruneCompactionTasks(pruneCtx, scope)
}

// pruneCompactionTasks caps abandoned task rows; the task seam is optional.
func (r *Runner) pruneCompactionTasks(ctx context.Context, scope kernel.Scope) {
	pruner, ok := r.CompactionTasks.(kernel.CompactionTaskPruner)
	if !ok {
		return
	}
	pruned, err := pruner.PruneCompactionTasks(ctx, scope, kernel.CompactionTaskPruneRequest{MaxTasks: compactionTaskMax})
	if err != nil {
		r.Logger.Warn("prune compaction tasks", "session_id", scope.SessionID, "err", err)
		return
	}
	if pruned > 0 {
		r.Logger.Info("pruned compaction task rows", "session_id", scope.SessionID, "pruned", pruned, "max", compactionTaskMax)
	}
}

// pruneCheckpointsFor applies retention for an already-resolved policy.
func (r *Runner) pruneCheckpointsFor(ctx context.Context, scope kernel.Scope, policy compaction.CheckpointPolicy) {
	pruner, ok := r.Checkpoints.(kernel.CheckpointPruner)
	if !ok {
		return
	}
	if policy.MaxCheckpoints <= 0 && policy.TTL <= 0 {
		return
	}
	pruned, err := pruner.PruneCheckpoints(ctx, scope, kernel.PruneRequest{
		MaxCheckpoints: policy.MaxCheckpoints,
		TTL:            policy.TTL,
	})
	if err != nil {
		r.Logger.Warn("prune checkpoints", "session_id", scope.SessionID, "err", err)
		if r.CheckpointMetrics != nil {
			r.CheckpointMetrics.CheckpointFailed("prune")
		}
		return
	}
	if pruned > 0 {
		r.Logger.Info("pruned checkpoint projections", "session_id", scope.SessionID,
			"pruned", pruned, "max", policy.MaxCheckpoints, "ttl", policy.TTL.String())
		if r.CheckpointMetrics != nil {
			r.CheckpointMetrics.CheckpointPruned(pruned)
		}
	}
}

// toolStartPayload is the durable tool.started document (jixoai/keel#524).
// Arguments are reduced to a digest: the start fact never copies tool input.
type toolStartPayload struct {
	ToolCallID string `json:"toolCallId"`
	ToolName   string `json:"toolName"`
	AttemptID  string `json:"attemptId,omitempty"`
	StartedAt  int64  `json:"startedAt"`
	ArgsSHA256 string `json:"argsSha256,omitempty"`
	Server     string `json:"server,omitempty"`
	Tool       string `json:"tool,omitempty"`
	App        string `json:"app,omitempty"`
}

// toolStartRecorder returns the durable start-fact seam wired into the tool
// executor. It runs synchronously before prepare/execute, so a crash after the
// tool call is committed but before its result leaves a start row the
// successor pairs with tool.result. The commit is keyed by toolCallId in its
// own idempotency space, so a recovery replay of the same call dedupes.
// leaseStateVerifier is the optional kernel seam that reads a session's current
// fencing state. The kernel implements it; a test double without lease state
// skips the pre-dedupe verification (its commits are still fenced).
type leaseStateVerifier interface {
	LeaseState(ctx context.Context, scope kernel.Scope) (kernel.LeaseState, error)
}

// verifyCurrentLease rejects a stale or expired claim before a deduped start
// fact can let the executor run a tool under a lost fence. Commit performs the
// same check inside the session lock; the Lookup fast path skips Commit, so it
// verifies here.
func (r *Runner) verifyCurrentLease(ctx context.Context, lease kernel.Lease) error {
	verifier, ok := r.Committer.(leaseStateVerifier)
	if !ok {
		return nil
	}
	state, err := verifier.LeaseState(ctx, lease.Scope)
	if err != nil {
		return err
	}
	if !state.Found {
		return kernel.ErrLeaseLost
	}
	if state.Lease.Token != lease.Token {
		return kernel.ErrStaleEpoch
	}
	if !state.Live {
		return kernel.ErrLeaseExpired
	}
	return nil
}

func (r *Runner) toolStartRecorder(lease kernel.Lease) func(context.Context, agentcore.AgentToolCall) error {
	return func(ctx context.Context, call agentcore.AgentToolCall) error {
		// Recovery re-executes an unresolved call after a crash. If the crashed
		// attempt already committed the start fact, the replay must dedupe
		// against it instead of writing a second start with this attempt's
		// identity (which would trip the kernel's same-key/different-content
		// conflict rule). The Lookup fast path bypasses Commit's fence check,
		// so it verifies the current lease first.
		key := kernel.KeyRef{Kind: kernel.KeyToolStarted, Value: call.ID}
		if receipt, found, err := r.Committer.Lookup(ctx, lease.Scope, key); err != nil {
			return err
		} else if found {
			if err := r.verifyCurrentLease(ctx, lease); err != nil {
				return err
			}
			r.Logger.Debug("tool start already committed", "tool_call_id", call.ID, "seq", receipt.Seq)
			return nil
		}
		payload := toolStartPayload{
			ToolCallID: call.ID,
			ToolName:   call.Name,
			AttemptID:  agentcore.RunAttemptFromContext(ctx),
			StartedAt:  time.Now().UTC().UnixMilli(),
		}
		if payload.AttemptID == "" {
			// An app-initiated call (no worker attempt) still has the frozen MCP
			// attempt key; it is the only available execution identity.
			payload.AttemptID = agentcore.MCPAttemptFromContext(ctx)
		}
		if len(call.Arguments) > 0 {
			sum := sha256.Sum256(call.Arguments)
			payload.ArgsSHA256 = hex.EncodeToString(sum[:])
		}
		// The aggregate MCP call carries its provenance in the arguments. Only
		// the action:"call" shape names a server/tool; list/describe do not.
		if call.Name == "mcp" {
			var args struct {
				Action string `json:"action"`
				Server string `json:"server"`
				Tool   string `json:"tool"`
			}
			if json.Unmarshal(call.Arguments, &args) == nil && args.Action == "call" {
				payload.Server = args.Server
				payload.Tool = args.Tool
			}
		}
		raw, err := marshalPayload(payload)
		if err != nil {
			return err
		}
		_, err = r.commitEvent(ctx, lease, kernel.CommitRequest{
			Kind:          kernel.KindToolStarted,
			ToolStartedID: call.ID,
			Payload:       raw,
		})
		return err
	}
}

// appendToolResult commits a tool result through the kernel with its
// toolCallId as the idempotency key. The execution layer is at-least-once; the
// log holds exactly one result per call, and the kernel rejects a result whose
// call is not committed (no orphan results).
func (r *Runner) appendToolResult(ctx context.Context, lease kernel.Lease, msg agentcore.ToolResultMessage) (int64, error) {
	// The single commit choke point for live and recovered tool results: a
	// result without a clock is stamped with the commit time.
	if msg.Timestamp == 0 {
		msg.Timestamp = time.Now().UnixMilli()
	}
	raw, err := marshalPayload(msg)
	if err != nil {
		r.Logger.Error("marshal tool result", "err", err)
		return 0, err
	}
	return r.commitEvent(ctx, lease, kernel.CommitRequest{
		Kind:       kernel.KindToolResult,
		ToolCallID: msg.ToolCallID,
		Payload:    raw,
	})
}

// commitEvent fills the scope and the run's fencing token into the request and
// commits it through the kernel. It returns the sequence the fact was committed
// at (the existing one on a deduplicated replay).
func (r *Runner) commitEvent(ctx context.Context, lease kernel.Lease, req kernel.CommitRequest) (int64, error) {
	req.Scope = lease.Scope
	req.Token = lease.Token
	receipt, err := r.Committer.Commit(ctx, req)
	if err != nil {
		r.Logger.Error("commit event", "kind", req.Kind, "err", err)
		return 0, err
	}
	if receipt.Deduped {
		r.Logger.Debug("commit event deduplicated", "kind", req.Kind, "seq", receipt.Seq)
	}
	return receipt.Seq, nil
}

// marshalPayload marshals an event payload. A failure (a tool returning a
// value JSON cannot represent, for example) keeps the caller on the error path
// instead of storing a half-empty fact.
func marshalPayload(v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("agent: marshal event payload: %w", err)
	}
	return raw, nil
}

// attachInputSeqs adds the consumed-input fact (payload.inputSeqs) to an
// assistant message payload. Values are kept as raw JSON so the message's own
// encoding is untouched; only the added key changes. An empty set is omitted:
// there is nothing to consume.
func attachInputSeqs(raw json.RawMessage, seqs []int64) (json.RawMessage, error) {
	if len(seqs) == 0 {
		return raw, nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("agent: assistant payload is not an object: %w", err)
	}
	encoded, err := json.Marshal(seqs)
	if err != nil {
		return nil, fmt.Errorf("agent: encode inputSeqs: %w", err)
	}
	payload["inputSeqs"] = encoded
	out, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("agent: marshal assistant payload: %w", err)
	}
	return out, nil
}

// MarshalAssistant is a small helper for callers that persist a message outside
// the loop (tests, migrations).
func MarshalAssistant(m agentcore.AssistantMessage) (json.RawMessage, error) {
	return json.Marshal(m)
}

// assistantText is the answer body of one committed assistant message: its text
// blocks only. Thinking and tool-call content are not part of the answer a
// resumed preview may be seeded with, and they must not make two different
// messages look equal. It mirrors the product layer's extractor without
// importing it into the kernel loop.
func assistantText(message agentcore.AssistantMessage) string {
	var builder strings.Builder
	for _, content := range message.Content {
		if block, ok := content.(agentcore.TextContent); ok {
			builder.WriteString(block.Text)
		}
	}
	return builder.String()
}
