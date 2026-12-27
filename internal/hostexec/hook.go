package hostexec

// The session policy hook (task 2.6) and the host command wrapper builder (task
// 2.2 / 2.5).
//
// Enforcement: every command (host wrapper, virtual gbash command, injected
// command) passes bashbridge.Policy.AllowCommand before it runs, and every
// builtin passes AllowBuiltin. The hook evaluates the LIVE effective chain at
// each call:
//
//   - deny -> typed structural refusal (gbash trace policy.denied; never emitted
//     from stderr text);
//   - guardian -> the decision chain decides before the host process starts
//     (fail closed on timeout/unavailable/not-allowed);
//   - allow -> the command proceeds (for a host name: to the wrapper, which
//     re-checks containment at start);
//   - unmatched -> the policy default.
//
// A builtin named by the effective policy is intercepted with the same rules
// (echo/printf guardian rules cover the builtin; deny removes it). A command
// that is not in the session view is refused by the bridge's view before the
// hook and recorded on the structural trace channel.
//
// Host command wrappers are built here in the assembly layer from an
// internal/hostcmd.Runner and injected as bashbridge.Command values; the bridge
// calls the opaque Run only. gbash calls the policy gate before every Run, so
// the wrapper re-checks the LIVE policy for a deny that appeared after the gate
// and never asks the guardian a second time for the same invocation.

import (
	"context"
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"path"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/hostcmd"
)

// SessionBuilderOptions configures the per-session host-exec builder. It is the
// single seam jobqueue.Options.SessionOptions calls for a session (shared with
// keel-bash-modules slice 1b: ExtraCommands are appended beside the job
// commands and host wrappers, never a second session path).
type SessionBuilderOptions struct {
	// Source is the policy read seam. Nil = deployment default all-open.
	Source PolicySource
	// Principals resolves the session's identity chain. Nil keeps the
	// (tenant, session) principal with no bot/account (tenant scope only).
	Principals PrincipalResolver
	// Resolver is the deployment host executable resolver (roots + forbidden).
	Resolver hostcmd.Resolver
	// Runner is the host command executor. Nil means the platform does not
	// support host commands (typed unsupported; virtual shell stays).
	Runner *hostcmd.Runner
	// Guardian is the host-exec guardian transport. Nil fails closed
	// (guardian_unavailable) for a guardian rule.
	Guardian Guardian
	// VirtualCommands is the gbash default registry vocabulary
	// (bashbridge.DefaultCommandNames()).
	VirtualCommands []string
	// ExtraCommands are additional injected commands (keel-bash-modules slice 1b
	// `keel`). They are registered beside the job commands and keep precedence
	// over a host executable of the same name; their names are part of the view.
	ExtraCommands []bashbridge.Command
	// JobBase contains the bridge-level injected commands (jobs/ps/nohup). They
	// are registered by the bridge configuration; this builder adds the session
	// view entries only.
	JobBase []bashbridge.Command
	// Audit receives tenant-safe structured events. Nil drops them.
	Audit func(Event)
	// Now is the clock seam for tests.
	Now func() time.Time
	// GuardianTimeout bounds one guardian decision; zero uses
	// DefaultGuardianTimeout.
	GuardianTimeout time.Duration
	// Supported is the platform gate seam (tests). Nil uses hostcmd.Supported().
	Supported func() bool
}

// DefaultGuardianTimeout matches the sandbox guardian default (design §4.5:
// default 5000ms, bounded 50..60000).
const DefaultGuardianTimeout = 5 * time.Second

// MaxGuardianTimeout is the upper bound of a guardian deadline.
const MaxGuardianTimeout = 60 * time.Second

// Builder builds per-session bashbridge.SessionOptions from the deployment
// host-exec configuration. It is safe for concurrent use across sessions.
type Builder struct {
	opts SessionBuilderOptions
	// candidates is the deployment host executable name scan, cached once per
	// deployment (the resolver's roots are immutable after construction).
	candidates []string
}

// NewBuilder builds a session builder. VirtualCommands defaults to
// bashbridge.DefaultCommandNames() when empty.
func NewBuilder(opts SessionBuilderOptions) *Builder {
	if len(opts.VirtualCommands) == 0 {
		opts.VirtualCommands = bashbridge.DefaultCommandNames()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if opts.GuardianTimeout <= 0 {
		opts.GuardianTimeout = DefaultGuardianTimeout
	}
	if opts.GuardianTimeout < 50*time.Millisecond {
		opts.GuardianTimeout = 50 * time.Millisecond
	}
	if opts.GuardianTimeout > MaxGuardianTimeout {
		opts.GuardianTimeout = MaxGuardianTimeout
	}
	return &Builder{opts: opts, candidates: opts.Resolver.CommandNames()}
}

// SessionOptions builds one session's options. The effective chain is loaded
// live here AND re-evaluated at every command start through the hook. A policy
// source error fails closed by returning it (the session is not built).
func (b *Builder) SessionOptions(ctx context.Context, tenantID, sessionID uuid.UUID) (bashbridge.SessionOptions, error) {
	if b == nil {
		return bashbridge.SessionOptions{}, nil
	}
	principal := SessionPrincipal{
		TenantID:  tenantID,
		SessionID: sessionID,
	}
	if identity, ok := bashbridge.SessionIdentityFromContext(ctx); ok {
		principal.JobID = identity.JobID
		principal.CallID = identity.CallID
	}
	extraInjected := make([]string, 0, len(b.opts.ExtraCommands))
	for _, command := range b.opts.ExtraCommands {
		if command.Name != "" {
			extraInjected = append(extraInjected, command.Name)
		}
	}
	view, err := buildViewWithCandidates(ctx, b.opts.Source, b.opts.Principals, b.opts.Resolver, principal, b.opts.VirtualCommands, extraInjected, b.candidates)
	if err != nil {
		return bashbridge.SessionOptions{}, err
	}
	hook := newSessionHook(b, view)
	commands := make([]bashbridge.Command, 0, len(b.opts.ExtraCommands)+len(view.HostCandidates))
	commands = append(commands, b.opts.ExtraCommands...)
	commands = append(commands, b.hostCommands(hook, view)...)
	aliases := make([]bashbridge.CommandAlias, 0, len(view.Aliases))
	for _, alias := range view.Aliases {
		aliases = append(aliases, bashbridge.CommandAlias{Name: alias.Name, Target: alias.Target})
	}
	return bashbridge.SessionOptions{
		AllowedCommands: view.AllowedCommands,
		Commands:        commands,
		CommandAliases:  aliases,
		Policy:          hook,
		OnTrace:         hook.recordTrace,
	}, nil
}

// supported reports whether this deployment can execute host commands.
func (b *Builder) supported() bool {
	if b.opts.Supported != nil {
		return b.opts.Supported()
	}
	return hostcmd.Supported()
}

// hostCommands builds one opaque wrapper per host executable candidate. A
// candidate the policy denies is still registered (the bridge's command view
// refuses it at the policy gate -> structural policy.denied trace); a permitted
// candidate reaches this wrapper, which resolves and executes through
// internal/hostcmd. The bridge never sees internal/hostcmd.
func (b *Builder) hostCommands(hook *sessionHook, view View) []bashbridge.Command {
	if b.opts.Runner == nil {
		return nil
	}
	commands := make([]bashbridge.Command, 0, len(view.HostCandidates))
	for _, name := range view.HostCandidates {
		commandName := name
		commands = append(commands, bashbridge.Command{
			Name: commandName,
			Run: func(ctx context.Context, inv bashbridge.Invocation) error {
				return b.runHostCommand(ctx, hook, commandName, inv)
			},
		})
	}
	return commands
}

// runHostCommand executes one permitted host command wrapper. The bridge's
// policy gate (hook.AllowCommand) already ran before this call; the wrapper
// re-reads the live chain once more and refuses a deny that appeared after the
// gate, then launches the process through internal/hostcmd.
func (b *Builder) runHostCommand(ctx context.Context, hook *sessionHook, name string, inv bashbridge.Invocation) error {
	principal := hook.principal
	if identity, ok := bashbridge.SessionIdentityFromContext(ctx); ok {
		if principal.JobID == "" {
			principal.JobID = identity.JobID
		}
		if principal.CallID == "" {
			principal.CallID = identity.CallID
		}
	}
	if b.opts.Runner == nil || !b.supported() {
		// The platform refusal is a typed, audited denial: the same code the
		// hostcmd resolver uses, not a bare text line with no fact behind it.
		hook.emitDenied(principal, Event{Subject: name, Resolved: name, Kind: "command",
			ScopeKind: "deployment", Mode: string(execpolicy.ModeDeny), Reason: string(hostcmd.CodeUnsupported)})
		return bashbridge.ExitLine(126, name+": "+DenialMarker+string(hostcmd.CodeUnsupported))
	}
	effective, err := hook.refresh.current(ctx)
	if err != nil {
		hook.emitDenied(principal, Event{Subject: name, Resolved: name, Kind: "command", ScopeKind: "deployment",
			Mode: string(execpolicy.ModeDeny), Reason: ReasonPolicyUnavailable})
		return bashbridge.ExitLine(126, name+": "+DenialMarker+ReasonPolicyUnavailable)
	}
	evaluation := hook.view.evaluateFor(effective, name)
	scopeKind, scopeID := ScopeOf(effective, evaluation)
	// A permit left by the bridge gate is valid only for a wrapper that still
	// sees guardian. Any other live decision clears it, so a later invocation
	// cannot replay a stale approval (A-P3-4).
	if evaluation.Mode != execpolicy.ModeGuardian {
		hook.clearGuardianPermits(name, inv.Args)
	}
	if evaluation.Mode == execpolicy.ModeDeny {
		hook.emitDenied(principal, Event{Subject: name, Resolved: name, Kind: "command", ScopeKind: scopeKind, ScopeID: scopeID,
			Rule: RuleLabel(evaluation), Mode: string(execpolicy.ModeDeny), Reason: ReasonPolicyDenied})
		return bashbridge.ExitLine(126, name+": "+DenialMarker+ReasonPolicyDenied)
	}
	// The bridge gate asks the guardian before the wrapper runs and leaves a
	// one-shot permit. Reaching this wrapper with a guardian mode and no permit
	// means the policy changed allow->guardian between the gate and this read:
	// fail closed instead of running without a decision.
	if evaluation.Mode == execpolicy.ModeGuardian && !hook.consumeGuardianPermit(name, inv.Args) {
		hook.emitDenied(principal, Event{Subject: name, Resolved: attributionIdentity(evaluation, name), Kind: "command",
			ScopeKind: scopeKind, ScopeID: scopeID, Rule: RuleLabel(evaluation), Mode: string(execpolicy.ModeGuardian),
			Reason: ReasonGuardianDenied})
		return bashbridge.ExitLine(126, name+": "+DenialMarker+ReasonGuardianDenied)
	}
	attribution := hostcmd.AuditContext{
		TenantID:  principal.TenantID.String(),
		SessionID: principal.SessionID.String(),
		JobID:     principal.JobID,
		CallID:    principal.CallID,
		Command:   name,
		Resolved:  evaluation.Identity,
		ScopeKind: scopeKind,
		ScopeID:   scopeID,
		Rule:      RuleLabel(evaluation),
		Mode:      string(evaluation.Mode),
	}
	if attribution.Resolved == "" {
		attribution.Resolved = name
	}
	workspace := invocationWorkspace{fs: inv.FS}
	result, err := b.opts.Runner.Run(ctx, hostcmd.ExecRequest{
		Command:          name,
		ResolvedIdentity: attribution.Resolved,
		Executable:       ruleExecutable(evaluation),
		Args:             inv.Args,
		SandboxCwd:       inv.Cwd,
		Env:              inv.Env,
		Stdin:            inv.Stdin,
		Stdout:           inv.Stdout,
		Stderr:           inv.Stderr,
		Workspace:        workspace,
		Audit:            attribution,
	})
	if err != nil {
		// Containment/symlink-swap/materialization refusal before start: a typed
		// structural denial with a stable message (no path in the tenant error).
		code := hostcmd.CodeOf(err)
		if code == "" {
			code = hostcmd.CodeInvalid
		}
		hook.emitDenied(principal, Event{Subject: name, Resolved: attribution.Resolved, Kind: "command",
			ScopeKind: scopeKind, ScopeID: scopeID, Rule: attribution.Rule, Mode: attribution.Mode,
			Reason: string(code)})
		return bashbridge.ExitLine(126, fmt.Sprintf("%s: %s%s", name, DenialMarker, code))
	}
	if result.LaunchError != "" {
		return bashbridge.ExitLine(126, fmt.Sprintf("%s: %s", name, result.LaunchError))
	}
	if result.Canceled {
		return bashbridge.ExitStatus(130)
	}
	if result.ExitCode != 0 {
		return bashbridge.ExitStatus(result.ExitCode)
	}
	return nil
}

// invocationWorkspace adapts bashbridge.SandboxFS to hostcmd.WorkspaceFS.
type invocationWorkspace struct {
	fs bashbridge.SandboxFS
}

func (w invocationWorkspace) ReadFile(ctx context.Context, name string) ([]byte, error) {
	if w.fs == nil {
		return nil, errors.New("sandbox filesystem is nil")
	}
	return w.fs.ReadFile(ctx, name)
}

func (w invocationWorkspace) WriteFile(ctx context.Context, name string, data []byte, perm iofs.FileMode) error {
	if w.fs == nil {
		return errors.New("sandbox filesystem is nil")
	}
	return w.fs.WriteFile(ctx, name, data, perm)
}

func (w invocationWorkspace) Stat(ctx context.Context, name string) (iofs.FileInfo, error) {
	if w.fs == nil {
		return nil, errors.New("sandbox filesystem is nil")
	}
	return w.fs.Stat(ctx, name)
}

func (w invocationWorkspace) ReadDir(ctx context.Context, name string) ([]iofs.DirEntry, error) {
	if w.fs == nil {
		return nil, errors.New("sandbox filesystem is nil")
	}
	return w.fs.ReadDir(ctx, name)
}

func (w invocationWorkspace) MkdirAll(ctx context.Context, name string, perm iofs.FileMode) error {
	if w.fs == nil {
		return errors.New("sandbox filesystem is nil")
	}
	return w.fs.MkdirAll(ctx, name, perm)
}

func (w invocationWorkspace) Remove(ctx context.Context, name string) error {
	if w.fs == nil {
		return errors.New("sandbox filesystem is nil")
	}
	return w.fs.Remove(ctx, name)
}

func (w invocationWorkspace) OpenRead(ctx context.Context, name string) (io.ReadCloser, error) {
	if w.fs == nil {
		return nil, errors.New("sandbox filesystem is nil")
	}
	return w.fs.OpenRead(ctx, name)
}

func (w invocationWorkspace) WriteStream(ctx context.Context, name string, perm iofs.FileMode, r io.Reader) error {
	if w.fs == nil {
		return errors.New("sandbox filesystem is nil")
	}
	return w.fs.WriteStream(ctx, name, perm, r)
}

// newSessionHook builds the per-session hook.
func newSessionHook(b *Builder, view View) *sessionHook {
	allowed := make(map[string]bool, len(view.AllowedCommands))
	for _, name := range view.AllowedCommands {
		allowed[name] = true
	}
	return &sessionHook{
		builder:   b,
		principal: view.Principal,
		source:    b.opts.Source,
		refresh:   newSnapshotter(b.opts.Source, view.Principal),
		view:      view,
		onTrace:   b.opts.Audit,
		now:       b.opts.Now,
		allowed:   allowed,
	}
}

// resolutionQueryState is one resolution builtin's per-goroutine audit budget.
// Bare target tokens (and slash-path tokens that name a gbash stub) carry one
// static credit each, keyed by subject basename. A relative slash-path token
// resolves against the shell cwd tracked by bashbridge from gbash's
// call.expanded trace; when the cwd is available it is resolved eagerly and
// contributes a static credit only when the resolved path is a stub. When the
// cwd is unavailable (a direct hook invocation), the relative token stays
// pending and is credited lazily in AllowPath when a refused stub path matches
// its relative suffix. Non-stub path tokens never match a refused stub and
// spend no credit. Each refused stub stat spends at most one credit; a token
// searched through several PATH directories (or a repeated directory) can
// trigger several refused stats, but still audits at most once per token.
type resolutionQueryState struct {
	remaining map[string]int
	emitted   map[string]int
	relative  []relativeResolutionToken
}

// relativeResolutionToken is one relative slash-path target of a resolution
// query, kept for lazy credit when its suffix matches a refused stub path. A
// relative slash token and a bare token with the same basename are two target
// tokens and audit separately when both name stubs.
type relativeResolutionToken struct {
	base     string
	segments []string
	emitted  bool
}

// sessionHook implements bashbridge.Policy for one session.
type sessionHook struct {
	builder   *Builder
	principal SessionPrincipal
	source    PolicySource
	refresh   *snapshotter
	view      View
	onTrace   func(Event)
	now       func() time.Time

	mu sync.Mutex
	// resolutionQueries holds the per-goroutine audit budget of the resolution
	// builtin in flight; it is replaced at each command/type builtin gate and
	// keyed by goroutine so concurrent pipelines cannot cross-talk. Entries are
	// bounded by the number of goroutines that ran a resolution query in this
	// session (a session is one Run; jobqueue builds and closes a session per
	// run), overwritten at the goroutine's next query and dropped with the
	// hook.
	resolutionQueries map[uint64]*resolutionQueryState
	// allowed is the build-time command view. Resolution truthfulness
	// (`command -v`, `type`, `which`) is fixed at session build from this view
	// and its effective chain (design §3.3); a live policy change narrows
	// execution on the next command, and a newly denied host name is reflected
	// in resolution at the next session build.
	allowed map[string]bool
	// permits holds a one-shot guardian approval consumed by the host wrapper:
	// the bridge gate asks the guardian, the wrapper re-evaluates and must not
	// ask again, but a policy that changed allow->guardian between the two reads
	// has no permit and fails closed.
	permits map[string][]time.Time
}

// decision is the resolved answer for one intercepted name.
type decision struct {
	mode      string
	scopeKind string
	scopeID   string
	rule      string
	resolved  string
	reason    string
}

// evaluate resolves one intercepted name at command start: live chain load,
// evaluation, guardian interception, audit. A refusal returns the hook error
// (the marker lets the trace observer skip a duplicate audit).
func (h *sessionHook) evaluate(ctx context.Context, name, kind, rawName string, argv []string) (decision, error) {
	effective, err := h.refresh.current(ctx)
	if err != nil {
		// Policy source unavailable: fail closed.
		h.emitDenied(h.principal, Event{Subject: rawName, Resolved: name, Kind: kind,
			ScopeKind: "deployment", Mode: string(execpolicy.ModeDeny), Reason: ReasonPolicyUnavailable})
		return decision{mode: string(execpolicy.ModeDeny), scopeKind: "deployment", reason: ReasonPolicyUnavailable, resolved: name},
			denialError(ReasonPolicyUnavailable)
	}
	evaluation := h.view.evaluateFor(effective, name)
	scopeKind, scopeID := ScopeOf(effective, evaluation)
	answer := decision{
		mode:      string(evaluation.Mode),
		scopeKind: scopeKind,
		scopeID:   scopeID,
		rule:      RuleLabel(evaluation),
		resolved:  evaluation.Identity,
	}
	if answer.resolved == "" {
		answer.resolved = name
	}
	switch evaluation.Mode {
	case execpolicy.ModeAllow:
		return answer, nil
	case execpolicy.ModeGuardian:
		// Guardian intercepts before any process starts; fail closed on timeout,
		// unavailable transport, or a non-allow answer.
		scope := guardianDeclaringScope(effective, evaluation, scopeKind, scopeID, h.principal.TenantID)
		request := GuardianRequest{
			ID:              newGuardianRequestID(),
			TenantID:        h.principal.TenantID,
			CallerSessionID: h.principal.SessionID,
			Command:         rawName,
			Resolved:        answer.resolved,
			Rule:            answer.rule,
			Scope:           scope,
			Deadline:        h.now().Add(h.builder.opts.GuardianTimeout),
			CallerBot:       h.principal.BotID,
			CallerAccount:   h.principal.AccountID,
		}
		guardian := h.builder.opts.Guardian
		if guardian == nil {
			h.emitDenied(h.principal, Event{Subject: rawName, Resolved: answer.resolved, Kind: kind,
				ScopeKind: answer.scopeKind, ScopeID: answer.scopeID, Rule: answer.rule,
				Mode: string(execpolicy.ModeGuardian), Reason: ReasonGuardianUnavailable,
				RequestID: request.ID, Deadline: request.Deadline.UTC().Format(timeFormatUTC), Decision: "unavailable"})
			answer.reason = ReasonGuardianUnavailable
			return answer, denialError(ReasonGuardianUnavailable)
		}
		outcome, decideErr := guardian.Decide(ctx, request)
		if decideErr != nil || !outcome.Allowed {
			reason := guardianDenialReason(decideErr)
			h.emitDenied(h.principal, Event{Subject: rawName, Resolved: answer.resolved, Kind: kind,
				ScopeKind: answer.scopeKind, ScopeID: answer.scopeID, Rule: answer.rule,
				Mode: string(execpolicy.ModeGuardian), Reason: reason,
				RequestID: request.ID, Deadline: request.Deadline.UTC().Format(timeFormatUTC),
				Decision: guardianOutcomeLabel(decideErr, outcome)})
			answer.reason = reason
			return answer, denialError(reason)
		}
		if kind == "command" && h.view.IsHostSubject(answer.resolved) {
			// Key by the resolved target: a registered alias runs the target's
			// wrapper, whose name is the target, not the typed alias. Only a host
			// subject has a wrapper to consume the permit; a virtual/injected
			// guardian name would otherwise accumulate an unused entry.
			h.recordGuardianPermit(answer.resolved, permitArgs(argv), request.Deadline)
		}
		h.emit(Event{
			Event:     EventGuardian,
			TenantID:  request.TenantID.String(),
			SessionID: request.CallerSessionID.String(),
			JobID:     h.principal.JobID,
			CallID:    h.principal.CallID,
			Subject:   rawName,
			Resolved:  answer.resolved,
			Kind:      kind,
			ScopeKind: answer.scopeKind,
			ScopeID:   answer.scopeID,
			Rule:      answer.rule,
			Mode:      string(execpolicy.ModeGuardian),
			RequestID: request.ID,
			Decision:  "allow",
			DecidedBy: outcome.DecidedBy,
			Deadline:  request.Deadline.UTC().Format(timeFormatUTC),
			Detail:    outcome.Reason,
		})
		return answer, nil
	default:
		h.emitDenied(h.principal, Event{Subject: rawName, Resolved: answer.resolved, Kind: kind,
			ScopeKind: answer.scopeKind, ScopeID: answer.scopeID, Rule: answer.rule,
			Mode: string(execpolicy.ModeDeny), Reason: ReasonPolicyDenied})
		answer.reason = ReasonPolicyDenied
		return answer, denialError(ReasonPolicyDenied)
	}
}

// attributionIdentity returns the audit identity of an evaluation (the name
// when the evaluation carries none).
func attributionIdentity(evaluation execpolicy.Evaluation, name string) string {
	if evaluation.Identity != "" {
		return evaluation.Identity
	}
	return name
}

// ruleExecutable returns the matched rule's explicit executable mapping.
func ruleExecutable(evaluation execpolicy.Evaluation) string {
	if !evaluation.Matched {
		return ""
	}
	return evaluation.Rule.Executable
}

// guardianDeclaringScope returns the policy subject that declared the guardian
// rule (the decision authority). A tenant-scope guardian is refused at write;
// if a malformed chain surfaces one, the tenant subject is returned and the
// transport fails closed (a tenant cannot be the deciding authority).
func guardianDeclaringScope(effective access.EffectivePolicyChain, evaluation execpolicy.Evaluation, scopeKind, scopeID string, tenantID uuid.UUID) access.PolicySubject {
	if scopeKind != "" && scopeKind != "deployment" {
		return access.PolicySubject{Kind: scopeKind, ID: scopeID}
	}
	return access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenantID.String()}
}

func guardianDenialReason(err error) string {
	switch {
	case errors.Is(err, ErrGuardianTimeout), errors.Is(err, context.DeadlineExceeded):
		return ReasonGuardianTimeout
	case errors.Is(err, ErrGuardianUnavailable):
		return ReasonGuardianUnavailable
	case errors.Is(err, context.Canceled):
		return ReasonGuardianDenied
	default:
		return ReasonGuardianDenied
	}
}

func guardianOutcomeLabel(err error, outcome GuardianDecision) string {
	switch {
	case errors.Is(err, ErrGuardianTimeout), errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, ErrGuardianUnavailable):
		return "unavailable"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "deny"
	}
}

// emitDenied records one session.host_exec_denied audit event (subject, kind,
// rule, mode, reason, scope). No path/ENV value travels here.
func (h *sessionHook) emitDenied(principal SessionPrincipal, partial Event) {
	event := partial
	event.Event = EventHostExecDenied
	event.TenantID = principal.TenantID.String()
	event.SessionID = principal.SessionID.String()
	if event.JobID == "" {
		event.JobID = principal.JobID
	}
	if event.CallID == "" {
		event.CallID = principal.CallID
	}
	h.emit(event)
}

// denialError builds the hook refusal error. The marker identifies a hook-origin
// refusal so the structural trace observer does not double-audit it.
func denialError(reason string) error {
	return errors.New(DenialMarker + reason)
}

// recordGuardianPermit remembers one bridge-gate guardian approval for the host
// wrapper that follows the gate in the same invocation.
func (h *sessionHook) recordGuardianPermit(name string, argv []string, deadline time.Time) {
	key := guardianPermitKey(name, argv)
	h.mu.Lock()
	if h.permits == nil {
		h.permits = make(map[string][]time.Time)
	}
	h.permits[key] = append(h.permits[key], deadline)
	h.mu.Unlock()
}

// consumeGuardianPermit removes and reports one unexpired approval for the
// invocation. The wrapper uses it to distinguish "the bridge gate already asked
// the guardian" from "the policy became guardian after the gate" (no permit =>
// fail closed).
func (h *sessionHook) consumeGuardianPermit(name string, argv []string) bool {
	key := guardianPermitKey(name, argv)
	now := h.now()
	h.mu.Lock()
	defer h.mu.Unlock()
	permits := h.permits[key]
	for index, deadline := range permits {
		if now.Before(deadline) {
			permits = append(permits[:index], permits[index+1:]...)
			if len(permits) == 0 {
				delete(h.permits, key)
			} else {
				h.permits[key] = permits
			}
			return true
		}
	}
	if len(permits) > 0 {
		delete(h.permits, key)
	}
	return false
}

// clearGuardianPermits drops any unused approval for this invocation. A wrapper
// that runs under allow (or deny) never needs the gate's guardian permit, and a
// later policy flip must not consume it.
func (h *sessionHook) clearGuardianPermits(name string, argv []string) {
	key := guardianPermitKey(name, argv)
	h.mu.Lock()
	delete(h.permits, key)
	h.mu.Unlock()
}

func guardianPermitKey(name string, argv []string) string {
	return name + "\x00" + strings.Join(argv, "\x00")
}

// permitArgs drops the command word from the bridge policy argv: the gate sees
// argv[0] (the typed name, possibly an alias), while the registered command
// receives only the arguments after it.
func permitArgs(argv []string) []string {
	if len(argv) == 0 {
		return nil
	}
	return argv[1:]
}

// AllowCommand implements bashbridge.Policy. The bridge's view gate runs first
// (a name outside the view is refused by the bridge); this hook applies the
// effective policy to names the view kept (virtual, injected, guardian-guarded
// host, alias).
func (h *sessionHook) AllowCommand(ctx context.Context, name string, argv []string) error {
	// `which` is a virtual registry command, not a shell builtin: hook its
	// arguments here so a denied host name (or a denied virtual command) is not
	// reported as resolvable. The AllowCommand refusal is a per-command failure
	// status (the script continues).
	if name == "which" {
		if err := h.refuseDeniedResolutionTargets(argv); err != nil {
			return err
		}
	}
	_, err := h.evaluate(ctx, name, "command", name, argv)
	return err
}

// AllowBuiltin implements bashbridge.Policy. Builtins are dispatched by the
// interpreter; a policy rule naming a builtin (echo/printf/source/...) is
// intercepted here. The session bash is not the sandbox closed-builtin set: a
// builtin the policy does not deny proceeds.
func (h *sessionHook) AllowBuiltin(ctx context.Context, name string, argv []string) error {
	// Resolution forms (`command -v`/`-V`, `type`) stay truthful through the
	// PATH stub stat refusal in AllowPath, which yields a normal script-level
	// failure status (the builtin returns nonzero and the script continues)
	// rather than a fatal AllowBuiltin abort. The audit is emitted there, when
	// the stub stat is actually refused, so no audit fires for an invalid
	// option, a shadowing function, or a path that is not a PATH stub. This
	// gate only resets the per-goroutine stub-audit dedupe for the invocation;
	// a non-resolution `command CMD ARG...` has no resolution targets.
	if name == "command" || name == "type" {
		h.beginResolutionQuery(ctx, name, argv)
	}
	_, err := h.evaluate(ctx, name, "builtin", name, argv)
	return err
}

// beginResolutionQuery records the denied-target audit budget for one
// command/type invocation on the current goroutine. Targets are parsed here
// for accounting only; the audit and refusal are emitted in AllowPath where
// the stub stat is actually denied (never for an invalid option, a shadowing
// function or a non-stub path).
func (h *sessionHook) beginResolutionQuery(ctx context.Context, name string, argv []string) {
	var targets []string
	args := stripFirstWord(name, argv)
	switch name {
	case "command":
		if parsed, ok := commandResolutionTargets(args); ok {
			targets = parsed
		}
	case "type":
		targets = nonOptionTargets(args)
	}
	state := &resolutionQueryState{
		remaining: make(map[string]int, len(targets)),
		emitted:   make(map[string]int, len(targets)),
	}
	var relative []relativeResolutionToken
	for _, target := range targets {
		subject := resolutionSubjectName(target)
		if subject == "" {
			continue
		}
		if normalized, absolute, ok := slashResolutionTarget(target); ok {
			if !absolute {
				// A relative slash token resolves against the shell working
				// directory. When the session tracks it (call.expanded trace),
				// resolve now and credit only a real stub; otherwise keep it
				// pending and credit it in AllowPath when a refused stub path
				// matches its relative suffix.
				if cwd, known := bashbridge.CurrentDirFromContext(ctx); known {
					// Join the raw (separator-normalized, not pre-cleaned) target
					// with the shell cwd so ".." segments resolve against it.
					resolved := path.Join(cwd, normalizeResolutionPath(target))
					if bashbridge.IsVirtualCommandStub(ctx, resolved) {
						state.remaining[subject]++
					}
					continue
				}
				if segments := relativeResolutionSegments(normalized); len(segments) > 0 {
					relative = append(relative, relativeResolutionToken{base: subject, segments: segments})
				}
				continue
			}
			// An absolute slash token is one concrete file, not a PATH search:
			// only a gbash command stub can produce a refused stub stat.
			if bashbridge.IsVirtualCommandStub(ctx, normalized) {
				state.remaining[subject]++
			}
			continue
		}
		state.remaining[subject]++
	}
	state.relative = append(state.relative, relative...)
	id := currentGoroutineID()
	h.mu.Lock()
	if h.resolutionQueries == nil {
		h.resolutionQueries = make(map[uint64]*resolutionQueryState)
	}
	h.resolutionQueries[id] = state
	h.mu.Unlock()
}

// slashResolutionTarget reports whether a resolution target contains a path
// separator and returns its normalized path and whether it is absolute. A
// relative slash target is normalized lexically but not anchored at "/": gbash
// resolves it against the shell working directory.
// Relative targets return absolute=false and are kept pending for lazy audit
// credit matching in AllowPath.
func slashResolutionTarget(raw string) (normalized string, absolute bool, ok bool) {
	target := normalizeResolutionPath(raw)
	if target == "" || !strings.Contains(target, "/") {
		return "", false, false
	}
	if strings.HasPrefix(target, "/") {
		return path.Clean(target), true, true
	}
	return path.Clean(target), false, true
}

// normalizeResolutionPath trims a resolution target and, on Windows, maps the
// backslash separator to "/". On POSIX a backslash is an ordinary filename
// character, so it is preserved (a literal file named `a\\b` is not the path
// `a/b`).
func normalizeResolutionPath(raw string) string {
	target := strings.TrimSpace(raw)
	if runtime.GOOS == "windows" {
		target = strings.ReplaceAll(target, "\\", "/")
	}
	return target
}

// relativeResolutionSegments returns the path suffix of a lexically normalized
// relative slash target. Leading "." and ".." segments are dropped because the
// shell cwd depth is unknown here; the remaining suffix is matched against the
// absolute path gbash actually stats.
func relativeResolutionSegments(cleaned string) []string {
	parts := strings.Split(cleaned, "/")
	index := 0
	for index < len(parts) && (parts[index] == "" || parts[index] == "." || parts[index] == "..") {
		index++
	}
	segments := make([]string, 0, len(parts)-index)
	for _, part := range parts[index:] {
		if part != "" && part != "." {
			segments = append(segments, part)
		}
	}
	return segments
}

// resolutionPathSuffixMatches reports whether the absolute refused stub path
// ends with a relative target's path segments.
func resolutionPathSuffixMatches(target string, segments []string) bool {
	if len(segments) == 0 {
		return false
	}
	target = path.Clean(normalizeResolutionPath(target))
	parts := strings.Split(strings.TrimPrefix(target, "/"), "/")
	if len(parts) < len(segments) {
		return false
	}
	tail := parts[len(parts)-len(segments):]
	for index := range segments {
		if tail[index] != segments[index] {
			return false
		}
	}
	return true
}

// commandResolutionTargets reports the targets of `command CMD ARG...` only
// when the command is the resolution form (`-v` or `-V` option present). It
// returns nil, false for the ordinary form (whose words are a command and its
// arguments).
func commandResolutionTargets(args []string) ([]string, bool) {
	resolution := false
	index := 0
	for ; index < len(args); index++ {
		arg := args[index]
		if arg == "--" {
			index++
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			break
		}
		for _, flag := range arg[1:] {
			if flag == 'v' || flag == 'V' {
				resolution = true
			}
		}
	}
	if !resolution {
		return nil, false
	}
	return args[index:], true
}

// currentGoroutineID returns the runtime goroutine id (for per-goroutine
// dedupe only; the stack scan already relies on goroutine-local frames).
func currentGoroutineID() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	text := strings.TrimPrefix(string(buf[:n]), "goroutine ")
	if index := strings.IndexByte(text, ' '); index > 0 {
		if id, err := strconv.ParseUint(text[:index], 10, 64); err == nil {
			return id
		}
	}
	return 0
}

func stripFirstWord(name string, argv []string) []string {
	if len(argv) > 0 && argv[0] == name {
		return argv[1:]
	}
	return argv
}

// nonOptionTargets returns the non-option arguments of a resolution command
// (`type`, `which`); `--` ends option parsing and later tokens are targets even
// if they start with '-'.
func nonOptionTargets(args []string) []string {
	out := make([]string, 0, len(args))
	optionsDone := false
	for _, arg := range args {
		if !optionsDone {
			if arg == "--" {
				optionsDone = true
				continue
			}
			if len(arg) > 1 && arg[0] == '-' {
				continue
			}
		}
		if strings.TrimSpace(arg) != "" {
			out = append(out, arg)
		}
	}
	return out
}

// resolutionSubjectName returns the command subject a resolution target names:
// trimmed, and for a path token its basename (a stub path names the command).
func resolutionSubjectName(raw string) string {
	name := normalizeResolutionPath(raw)
	if strings.Contains(name, "/") {
		name = path.Base(name)
	}
	if name == "" || name == "." || name == "/" {
		return ""
	}
	return name
}

// resolutionDenial evaluates whether a resolution subject is denied by the
// session's command view. Resolution truthfulness (`command -v`, `type`,
// `which`) is fixed at session build from the same effective chain the view
// was computed from (design §3.3/§4.2); a live deny still applies at command
// execution through the command gate. A scope-default deny is reported as
// default_deny; an explicit deny rule is policy_denied.
func (h *sessionHook) resolutionDenial(effective access.EffectivePolicyChain, name string) (execpolicy.Evaluation, string, bool) {
	evaluation := h.view.evaluateFor(effective, name)
	if evaluation.Mode != execpolicy.ModeDeny {
		return evaluation, "", false
	}
	reason := ReasonPolicyDenied
	if evaluation.DecidingDefault {
		reason = ReasonDefaultDeny
	}
	return evaluation, reason, true
}

// emitResolutionDenialAll audits every denied resolution target: each denied
// target is one decision and produces its own session.host_exec_denied event.
// It returns the first denial reason (the refusal the AllowCommand path
// returns).
func (h *sessionHook) emitResolutionDenialAll(targets []string) (string, bool) {
	effective := h.view.Effective
	firstReason := ""
	refused := false
	for _, target := range targets {
		name := resolutionSubjectName(target)
		if name == "" {
			continue
		}
		evaluation, reason, denied := h.resolutionDenial(effective, name)
		if !denied {
			continue
		}
		scopeKind, scopeID := ScopeOf(effective, evaluation)
		h.emitDenied(h.principal, Event{Subject: name, Resolved: attributionIdentity(evaluation, name), Kind: "command",
			ScopeKind: scopeKind, ScopeID: scopeID, Rule: RuleLabel(evaluation), Mode: string(evaluation.Mode),
			Reason: reason})
		if !refused {
			firstReason = reason
			refused = true
		}
	}
	return firstReason, refused
}

// refuseDeniedResolutionTargets refuses `which` when any target name is a
// denied subject (host or virtual/injected). Every denied target is audited;
// the refusal is returned on the AllowCommand path, which gives the script a
// failed status without aborting it.
func (h *sessionHook) refuseDeniedResolutionTargets(argv []string) error {
	targets := nonOptionTargets(stripFirstWord("which", argv))
	if len(targets) == 0 {
		return nil
	}
	if reason, denied := h.emitResolutionDenialAll(targets); denied {
		return denialError(reason)
	}
	return nil
}

// AllowPath implements bashbridge.Policy: host-exec adds no file rules (the
// session workspace stays the layerfs view, design §4.4/§4.7), except for the
// gbash virtual command stubs. `command -v`/`-V` and `type` resolve a name by
// stat'ing the stub files gbash installs for its commands. gbash lays those
// stubs out for its session-init base PATH and again for every Exec (including
// nested `bash -c`/`env CMD` subexec and relative or root PATH spellings), so
// the hook does not enumerate directories: it asks the live session filesystem
// whether the stat target is a gbash virtual command stub (bashbridge's
// IsVirtualCommandStub probe reads the stub signature gbash itself recognizes).
// A stat of a denied subject's stub is refused here so resolution stays
// truthful with a script-level failure status (not a fatal AllowBuiltin abort),
// and the audit event is emitted here because here is where the refusal is
// actually decided (never for an invalid option, a shadowing builtin function
// or a non-stub path). A real workspace file named like a denied command (for
// example a script with a shebang) stays visible; a file whose first line is
// the gbash stub signature for its basename is a virtual command stub to gbash
// itself and is refused and audited like any registry stub. Shadowing only the
// target (`vite(){}`) still resolves the command
// name and audits the refused stub stat once; the shell reports the function.
//
// The scope is the resolution builtin's own call stack plus a per-goroutine
// audit budget for its target tokens, not shared hook state: concurrent
// pipeline or background components cannot clear or borrow another
// invocation's resolution scope, a later `[[ -e /usr/bin/vite ]]` under the
// same session is unaffected, repeated PATH directories never double-audit one
// target, and two target tokens with the same basename audit separately. Only
// the resolution-only frames `.typeMatches`/`.typeBuiltin` match; plain
// `command CMD ARG...` is not a resolution query.
func (h *sessionHook) AllowPath(ctx context.Context, action bashbridge.PathAction, target string) error {
	if action != bashbridge.PathStat {
		return nil
	}
	if !inResolutionBuiltin() {
		return nil
	}
	clean := path.Clean(normalizeResolutionPath(target))
	name := path.Base(clean)
	if name == "" || name == "." || name == "/" {
		return nil
	}
	if !bashbridge.IsVirtualCommandStub(ctx, clean) {
		return nil
	}
	_, reason, denied := h.resolutionDenial(h.view.Effective, name)
	if !denied {
		return nil
	}
	if h.shouldAuditResolution(clean, name) {
		evaluation := h.view.evaluateFor(h.view.Effective, name)
		scopeKind, scopeID := ScopeOf(h.view.Effective, evaluation)
		h.emitDenied(h.principal, Event{Subject: name, Resolved: attributionIdentity(evaluation, name), Kind: "command",
			ScopeKind: scopeKind, ScopeID: scopeID, Rule: RuleLabel(evaluation), Mode: string(evaluation.Mode),
			Reason: reason})
	}
	return denialError(reason)
}

// shouldAuditResolution reports whether this refused stub stat emits an audit:
// one per denied, stub-relevant target token of the current query. A static
// credit (bare token or absolute stub token) is spent across the token's
// refused stub stats; a relative slash token is credited when the refused stub
// path matches its relative suffix; a non-stub path token never spends a
// credit and never reaches this function because its stat is not a stub. State
// is per goroutine, replaced at each command/type builtin gate.
func (h *sessionHook) shouldAuditResolution(clean, name string) bool {
	id := currentGoroutineID()
	h.mu.Lock()
	defer h.mu.Unlock()
	state, ok := h.resolutionQueries[id]
	if !ok {
		return true
	}
	if state.remaining[name] > 0 && state.emitted[name] < state.remaining[name] {
		state.emitted[name]++
		return true
	}
	for index := range state.relative {
		token := &state.relative[index]
		if token.emitted || token.base != name {
			continue
		}
		if !resolutionPathSuffixMatches(clean, token.segments) {
			continue
		}
		token.emitted = true
		return true
	}
	return false
}

// inResolutionBuiltin reports whether the current goroutine's call stack is
// inside gbash's resolution-only branch for `command -v`/`-V` or `type` (the
// only callers that must not resolve a denied PATH stub). gbash's
// commandBuiltin also serves plain `command CMD ARG...`; that execution wrapper
// is intentionally not matched, so a target argument is never treated as a
// resolution query. runtime.Callers stays per-goroutine, so this is safe under
// concurrent pipelines and background jobs.
func inResolutionBuiltin() bool {
	pcs := make([]uintptr, 32)
	n := runtime.Callers(2, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		switch {
		// Only the resolution-only frames scope the refusal: gbash's
		// commandBuiltin also serves the plain `command CMD ARG...` execution
		// wrapper, which must not turn a denied target argument into a stat
		// refusal. typeMatches is the resolution branch shared by `command -v/-V`
		// and `type`; typeBuiltin is the type resolver itself.
		case strings.HasSuffix(frame.Function, ".typeBuiltin"),
			strings.HasSuffix(frame.Function, ".typeMatches"):
			return true
		}
		if !more {
			return false
		}
	}
}

// recordTrace is the structural denial channel (bashbridge.OnTrace). It records
// view-refusal events the bridge produced (a command outside the session view):
// those are the view's own structural denials. Hook refusals carry the marker
// and are already audited synchronously, so they are skipped (no duplicate).
func (h *sessionHook) recordTrace(denial bashbridge.PolicyDenial) {
	reason := strings.TrimSpace(denial.Reason)
	if strings.HasPrefix(reason, DenialMarker) {
		return
	}
	if reason != bashbridge.ReasonCommandNotInView {
		return // the bridge base policy (limits/symlink denial) is not host-exec.
	}
	name := strings.TrimSpace(denial.Command)
	if name == "" {
		name = strings.TrimPrefix(strings.Trim(strings.TrimSpace(denial.Subject), `"`), "command ")
	}
	// Every decision is audited: two identical view refusals are two decisions
	// and produce two events (no name-keyed dedupe).
	// Enrich the view refusal with the live policy that decided the name: the view
	// is built from the policy chain, so a denied name has a matching scope/rule.
	event := Event{
		Event:     EventHostExecDenied,
		TenantID:  h.principal.TenantID.String(),
		SessionID: h.principal.SessionID.String(),
		JobID:     h.principal.JobID,
		CallID:    h.principal.CallID,
		Subject:   name,
		Kind:      "command",
		ScopeKind: "view",
		Mode:      string(execpolicy.ModeDeny),
		Reason:    ReasonCommandNotInView,
	}
	if effective, err := h.refresh.current(context.Background()); err == nil {
		evaluation := h.view.evaluateFor(effective, name)
		if evaluation.Mode == execpolicy.ModeDeny {
			scopeKind, scopeID := ScopeOf(effective, evaluation)
			event.ScopeKind = scopeKind
			event.ScopeID = scopeID
			event.Rule = RuleLabel(evaluation)
			event.Mode = string(evaluation.Mode)
			if evaluation.DecidingDefault {
				// A scope's default deny removed the name from the view: the audit
				// names that scope (tenant/bot/account/session), not "deployment".
				// Only the no-policy deployment default is reported as the view.
				event.Reason = ReasonDefaultDeny
				if event.ScopeKind == "deployment" {
					event.ScopeKind = "view"
				}
			}
		}
	}
	h.emit(event)
}

// emit sends one tenant-safe event to the configured audit sink.
func (h *sessionHook) emit(event Event) {
	if h.onTrace != nil {
		h.onTrace(event)
	}
}

func newGuardianRequestID() string { return "guardian:" + uuid.NewString() }

const timeFormatUTC = time.RFC3339Nano

// sortNames is a small helper kept for deterministic diagnostics in tests.
func sortNames(names []string) []string {
	out := append([]string(nil), names...)
	sort.Strings(out)
	return out
}
