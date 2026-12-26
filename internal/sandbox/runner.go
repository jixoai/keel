package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/bashbridge"
)

// execute admits and runs one command in def. It is the only place that talks
// to the shell adapter; the policy it installs is this package's rule language.
func (s *Service) execute(ctx context.Context, def Definition, caller Caller, req RunRequest) (RunResult, error) {
	command := req.Command
	if strings.TrimSpace(command) == "" {
		return RunResult{}, invalidf("run needs a command")
	}
	if len(command) > def.Quota.MaxCommandBytes {
		return RunResult{}, errorf(CodeQuotaExceeded,
			"the command is %d bytes; this sandbox allows at most %d", len(command), def.Quota.MaxCommandBytes)
	}
	timeout := time.Duration(def.Quota.RunTimeoutMS) * time.Millisecond
	if req.TimeoutMS > 0 {
		requested := time.Duration(req.TimeoutMS) * time.Millisecond
		if requested < timeout {
			timeout = requested
		}
	}
	release, ok := s.acquire(def.ID, def.Quota.MaxConcurrency)
	if !ok {
		return RunResult{}, errorf(CodeQuotaExceeded,
			"sandbox %q already has %d run(s) in flight", def.Name, def.Quota.MaxConcurrency)
	}
	defer release()

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	result, runErr := s.runOnce(runCtx, def, caller, command)
	timedOut := errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
	if timedOut {
		result.TimedOut = true
		result.Denials = append(result.Denials, Denial{
			Code: DenialTimeout, Kind: "timeout",
			Reason: fmt.Sprintf("the run exceeded %s", timeout),
		})
	}
	s.audit("sandbox.run", def, caller, "", map[string]any{
		"exit_code":   result.ExitCode,
		"duration_ms": result.DurationMS,
		"timed_out":   result.TimedOut,
		"denials":     len(result.Denials),
	})
	if len(result.Denials) > 0 {
		code := CodeDenied
		if timedOut {
			code = CodeTimeout
		}
		return result, &Error{
			Code:    code,
			Message: result.Denials[0].Reason,
			Denials: result.Denials,
		}
	}
	if runErr != nil {
		// A typed refusal from this package (device root refused, unsupported
		// platform) keeps its code: wrapping it as "invalid" would hide a security
		// decision behind an input error.
		if code := CodeOf(runErr); code != "" {
			return result, runErr
		}
		return result, errorf(CodeInvalid, "sandbox run failed: %v", runErr)
	}
	return result, nil
}

// runOnce builds one gbash session with the sandbox's devices, command view and
// rule policy, executes the script and returns the terminal facts.
func (s *Service) runOnce(ctx context.Context, def Definition, caller Caller, command string) (RunResult, error) {
	effective := def
	effective.Mounts = def.effectiveMounts()

	// Every device root is canonicalized and re-checked against the catalog's
	// host/forbidden roots at run time. Create-time validation cannot see a
	// directory that was replaced by a symlink after the definition was accepted,
	// and an alias root is computed from a sandbox path (never from the host
	// filesystem), so it must not be trusted until resolved here.
	mounts := make([]bashbridge.ExtraMount, 0, len(effective.Mounts))
	resolvedMounts := make([]resolvedMount, 0, len(effective.Mounts))
	for _, mount := range effective.Mounts {
		resolved, err := s.catalog.ResolveDeviceRoot(mount.HostPath)
		if err != nil {
			// The audit row names the mount POINT, never the host path: an
			// absolute host path is deployment layout (the storage root, a team
			// share) and belongs only in the operator's own logs, which the service
			// already carries through the refusal error. The tenant-visible row
			// stays layout-free.
			s.audit("sandbox.denied", def, caller, "device root refused at run time", map[string]any{
				"mount": mount.Point, "code": CodeOf(err),
			})
			return RunResult{}, err
		}
		host, err := bashbridge.HostMount(mount.Point, resolved, 0)
		if err != nil {
			if errors.Is(err, bashbridge.ErrHostUnsupported) {
				return RunResult{}, errorf(CodeUnsupported, "host devices are unsupported on this platform")
			}
			return RunResult{}, errorf(CodeInvalid, "mount %s: %v", mount.Point, err)
		}
		mounts = append(mounts, host)
		resolvedMounts = append(resolvedMounts, resolvedMount{Point: mount.Point, HostPath: resolved})
	}

	// The tenant's declared deny/guardian file rules are inherited by this run.
	// They are derived from the live definitions, so a sibling cannot reach a
	// protected host subtree by creating another definition over the same root.
	// A definition with no host device cannot reach host content, so it does not
	// need the index (and a malformed host definition elsewhere cannot block it).
	var protections hostProtections
	if len(def.Mounts) > 0 {
		var protectionErr error
		protections, protectionErr = s.tenantHostProtections(ctx, def)
		if protectionErr != nil {
			s.audit("sandbox.denied", def, caller, "host protection index refused at run time", map[string]any{
				"kind": "protection", "code": CodeOf(protectionErr),
			})
			return RunResult{}, protectionErr
		}
	}

	// Mapped host executables are re-resolved at run time exactly like device
	// roots: a binary swapped for a symlink after create-time validation must be
	// refused before the session is built.
	hostExecs := def.hostExecutables()
	for name, executable := range hostExecs {
		resolved, err := s.catalog.ResolveExecutable(executable)
		if err != nil {
			s.audit("sandbox.denied", def, caller, "host command refused at run time", map[string]any{
				"command": name, "code": CodeOf(err),
			})
			return RunResult{}, err
		}
		hostExecs[name] = resolved
	}

	view := def.commandView(s.catalog.CommandNames)
	aliases := make([]bashbridge.CommandAlias, 0, len(def.Commands.Rules))
	for alias, target := range def.commandAliases() {
		aliases = append(aliases, bashbridge.CommandAlias{Name: alias, Target: target})
		view = append(view, alias)
	}
	sort.Slice(aliases, func(i, j int) bool { return aliases[i].Name < aliases[j].Name })
	sort.Strings(view)

	workDir := ""
	if len(def.Mounts) > 0 {
		workDir = def.Mounts[0].Point
	}
	denials := newDenialLog()
	// The policy runs against the ORIGINAL definition, whose Mounts are the
	// declared devices only. effective.Mounts also contains alias mounts, and
	// aliasSourceFor must not mistake an alias mount for a declared one: doing so
	// disables alias→source translation and makes a valid allow-alias rule fail
	// under files.default=deny.
	policy := &execPolicy{
		service: s, def: def, caller: caller, denials: denials,
		mounts: resolvedMounts, protections: protections,
	}

	// Mapped host executables are injected as session-scoped commands beside
	// the gbash registry. The policy gate above still sees every command name
	// (allow/deny/alias/guardian) before a process starts; the wrapper narrows
	// the invocation to the sandbox path view and sanitized environment.
	var hostCommands []bashbridge.Command
	var scratchHost string
	if len(hostExecs) > 0 {
		var err error
		scratchHost, err = os.MkdirTemp("", "keel-sandbox-host-*")
		if err != nil {
			return RunResult{}, errorf(CodeInvalid, "sandbox host scratch: %v", err)
		}
		defer os.RemoveAll(scratchHost)
		hostCommands = s.buildHostCommands(def, caller, policy, hostExecs, resolvedMounts, scratchHost)
	}

	// The output budget is a hard byte cap across BOTH streams, not a retention
	// window: once the run has produced maxOutputBytes, the streams stop copying
	// and the run is terminated (the shell's ctx is what a real process would
	// have gotten as SIGKILL). Retention without termination only hides output;
	// it does not bound the work a command performs.
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	budget := newOutputBudget(def.Quota.MaxOutputBytes, cancelRun)
	stdout := budget.writer(IoStdout)
	stderr := budget.writer(IoStderr)

	bridge := bashbridge.New(bashbridge.Config{})
	session, err := bridge.NewSessionWithOptions(ctx, bashbridge.SessionOptions{
		ExtraMounts:     mounts,
		AllowedCommands: view,
		Commands:        hostCommands,
		CommandAliases:  aliases,
		Policy:          policy,
		OnTrace:         denials.recordTrace,
		BaseEnv:         def.Env,
		WorkDir:         workDir,
	})
	if err != nil {
		if errors.Is(err, bashbridge.ErrHostUnsupported) {
			return RunResult{}, errorf(CodeUnsupported, "host devices are unsupported on this platform")
		}
		return RunResult{}, errorf(CodeInvalid, "sandbox session: %v", err)
	}
	defer session.Close()

	started := time.Now()
	run, runErr := session.Run(runCtx, bashbridge.RunSpec{
		Command: command,
		Stdout:  stdout,
		Stderr:  stderr,
	})
	elapsed := time.Since(started)
	budget.stop()
	stdoutText, stderrText := budget.retained(IoStdout), budget.retained(IoStderr)

	result := RunResult{
		SandboxID:  def.ID,
		Sandbox:    def.Name,
		ExitCode:   run.ExitCode,
		Stdout:     stdoutText,
		Stderr:     stderrText,
		Truncated:  budget.truncated(),
		DurationMS: elapsed.Milliseconds(),
	}
	if budget.exceeded() {
		result.Denials = append(denials.list(), Denial{
			Code: DenialQuotaExceeded, Kind: "quota",
			Reason: fmt.Sprintf("the run produced more than %d output bytes and was terminated", def.Quota.MaxOutputBytes),
		})
	} else {
		result.Denials = denials.list()
	}
	if runErr != nil {
		return result, runErr
	}
	return result, nil
}

// execPolicy implements bashbridge.Policy on top of the definition's rules.
type execPolicy struct {
	service *Service
	def     Definition
	caller  Caller
	denials *denialLog

	// mounts is the run's canonical device view (declared and alias mounts).
	// The inherited protection check maps a sandbox path to the host path this
	// run would actually read.
	mounts []resolvedMount
	// protections is the tenant's derived deny/guardian index (protection.go).
	protections hostProtections

	mu        sync.Mutex
	decisions map[string]error
}

// ruleDenialMarker prefixes the reason of a policy error this package produced.
// The shell's trace channel sees both our refusals and its own base-policy
// refusals; the marker tells the two apart structurally (the ones with the
// marker are already recorded synchronously with a richer code), so the two
// channels never double-report the same request.
const ruleDenialMarker = "sandbox rule: "

// AllowCommand implements bashbridge.Policy. The command view is enforced by the
// bridge itself; this hook resolves an alias to its target identity before it
// applies a guardian rule, so a guardian rule covers the command, not just one
// of its names.
func (p *execPolicy) AllowCommand(ctx context.Context, name string, _ []string) error {
	// Alias resolution and the guardian view come from the shared evaluator:
	// an alias resolves to its target identity before the guardian rule applies,
	// so a guardian rule covers the command, not just one of its names.
	policy := p.def.execPolicy()
	identity := policy.ResolveIdentity(name)
	if policy.GuardianCommands()[identity] {
		allowed, reason := p.askGuardian(ctx, "command", name, identity, identity, "")
		if !allowed {
			return errors.New(ruleDenialMarker + reason)
		}
	}
	return nil
}

// AllowBuiltin implements bashbridge.Policy. Builtins never reach the registry,
// so this is the only place that can confine them:
//
//  1. the closed allowlist decides existence (source/eval/exec/mapfile and the
//     rest of the dispatch escapes do not exist in a sandbox);
//  2. an explicit deny command rule for the name wins;
//  3. a guardian command rule intercepts the builtin exactly like a command
//     (printf is a program-like builtin and must be interceptable).
func (p *execPolicy) AllowBuiltin(ctx context.Context, name string, _ []string) error {
	name = builtinRuleName(name)
	if !p.def.builtinView()[name] {
		denial := Denial{
			Code: DenialBuiltinNotInView, Kind: "builtin", Subject: name,
			Reason: "the builtin is not in this sandbox's closed builtin set",
		}
		p.denials.add(denial)
		p.service.audit("sandbox.denied", p.def, p.caller, "", map[string]any{
			"kind": denial.Kind, "code": denial.Code, "subject": denial.Subject,
			"reason": denial.Reason,
		})
		return errors.New(ruleDenialMarker + denial.Reason)
	}
	switch mode := commandRuleMode(p.def, name); mode {
	case ModeDeny:
		denial := Denial{
			Code: DenialCommandRule, Kind: "builtin", Subject: name,
			Reason: "denied by the command rule on " + name,
		}
		p.denials.add(denial)
		p.service.audit("sandbox.denied", p.def, p.caller, "", map[string]any{
			"kind": denial.Kind, "code": denial.Code, "subject": denial.Subject,
			"reason": denial.Reason,
		})
		return errors.New(ruleDenialMarker + denial.Reason)
	case ModeGuardian:
		allowed, reason := p.askGuardian(ctx, "builtin", name, name, name, "")
		if !allowed {
			return errors.New(ruleDenialMarker + reason)
		}
	}
	return nil
}

// AllowPath implements bashbridge.Policy: deny/allow/guardian per the rule
// language, folded together with the tenant's inherited host protections. A
// denial is recorded once, audited, and returned to the shell.
//
// Precedence is deny > guardian > allow across BOTH the running definition and
// the declarations inherited from its siblings: a hard denial from this
// definition is final, then an inherited deny, then this definition's guardian,
// then every inherited guardian. An inherited guardian is answered by the owner
// of the definition that declared it, and every matching declaration must
// allow. The check uses the host path the request resolves to, so aliases and
// differently mounted roots are covered too.
func (p *execPolicy) AllowPath(ctx context.Context, action bashbridge.PathAction, target string) error {
	decision := p.def.decideFile(action, target)
	// A hard denial (a write on a read-only device, a path outside every
	// device, or an explicit deny rule) is final. A guardian is not final:
	// another definition may still declare a deny over the same host subtree.
	if !decision.allowed && !decision.guardian {
		return p.denyFile(target, action, decision.code, decision.reason, nil)
	}

	hostPath, hasHost := resolveHostPath(p.mounts, target)
	var inheritedDeny *hostProtection
	var inheritedGuardians []hostProtection
	if hasHost {
		inheritedDeny, inheritedGuardians = p.protections.match(hostPath)
	}
	if inheritedDeny != nil {
		reason := "denied by the " + string(inheritedDeny.Mode) + " file rule at " +
			inheritedDeny.RulePath + " declared by sandbox " + inheritedDeny.sourceLabel()
		return p.denyFile(target, action, DenialFileRule, reason, inheritedDeny)
	}

	if decision.guardian {
		resolved := target
		if source, aliased := p.def.aliasSourceFor(target); aliased {
			resolved = source
		}
		allowed, reason := p.askGuardian(ctx, "file", target, resolved, decision.rule, string(action))
		if !allowed {
			return errors.New(ruleDenialMarker + reason)
		}
	}
	for _, protection := range inheritedGuardians {
		allowed, reason := p.askInheritedGuardian(ctx, "file", target, string(action), protection)
		if !allowed {
			return errors.New(ruleDenialMarker + reason)
		}
	}
	return nil
}

// denyFile records one refusal, audits it, and returns the shell error. source
// is non-nil when the refusal comes from an inherited protection; the audit
// row then names the declaring sandbox and its rule (never an absolute host
// path, which is deployment layout).
func (p *execPolicy) denyFile(target string, action bashbridge.PathAction, code, reason string, source *hostProtection) error {
	denial := Denial{
		Code:    code,
		Kind:    "file",
		Subject: target,
		Action:  string(action),
		Reason:  reason,
	}
	p.denials.add(denial)
	extra := map[string]any{
		"kind": denial.Kind, "code": denial.Code, "subject": denial.Subject,
		"action": denial.Action, "reason": denial.Reason,
	}
	if source != nil {
		extra["source_sandbox"] = source.sourceLabel()
		extra["source_rule"] = source.RulePath
		extra["source_mode"] = string(source.Mode)
	}
	p.service.audit("sandbox.denied", p.def, p.caller, "", extra)
	return errors.New(ruleDenialMarker + reason)
}

// askGuardian consults the decision transport once per (kind, resolved, action)
// and caches the outcome for the rest of the run. The cache key is the RESOLVED
// identity, so invoking one guarded command through two aliases (or one guarded
// path through two aliases) asks one question, not one per name. An unwired
// transport, an error or a missed deadline is a denial; the request never
// proceeds on uncertainty. It returns (allowed, reason): a cached allow returns
// an empty reason.
func (p *execPolicy) askGuardian(ctx context.Context, kind, subject, resolved, rule, action string) (bool, string) {
	key := kind + "\x00" + resolved + "\x00" + action
	p.mu.Lock()
	if cached, ok := p.decisions[key]; ok {
		p.mu.Unlock()
		return cached == nil, cacheReason(cached)
	}
	p.mu.Unlock()

	err := p.requestGuardian(ctx, kind, subject, resolved, rule, action, p.def.Owner, nil)
	p.mu.Lock()
	if p.decisions == nil {
		p.decisions = make(map[string]error)
	}
	p.decisions[key] = err
	p.mu.Unlock()
	return err == nil, cacheReason(err)
}

// askInheritedGuardian consults the owner of the definition that declared an
// inherited guardian rule. The cache key names the declaration (source id and
// rule path), so a run asks each declaration once even when several paths
// inside it are checked; a sibling's own guardian with the same resolved path
// is a different question. The declaring owner is the authority: a grant on the
// running definition is not consent for a restriction another definition
// declared over the same host device.
func (p *execPolicy) askInheritedGuardian(ctx context.Context, kind, subject, action string, protection hostProtection) (bool, string) {
	key := kind + "\x00" + protection.SourceID.String() + "\x00" + protection.RulePath + "\x00" + action
	p.mu.Lock()
	if cached, ok := p.decisions[key]; ok {
		p.mu.Unlock()
		return cached == nil, cacheReason(cached)
	}
	p.mu.Unlock()

	err := p.requestGuardian(ctx, kind, subject, protection.RulePath, protection.RulePath, action, protection.SourceOwner, &protection)
	p.mu.Lock()
	if p.decisions == nil {
		p.decisions = make(map[string]error)
	}
	p.decisions[key] = err
	p.mu.Unlock()
	return err == nil, cacheReason(err)
}

func cacheReason(err error) string {
	if err == nil {
		return ""
	}
	return strings.TrimPrefix(err.Error(), ruleDenialMarker)
}

func (p *execPolicy) requestGuardian(ctx context.Context, kind, subject, resolved, rule, action string, owner Owner, source *hostProtection) error {
	timeout := p.def.guardianTimeout()
	request := GuardianRequest{
		ID:              uuid.NewString(),
		TenantID:        p.def.Owner.TenantID,
		SandboxID:       p.def.ID,
		SandboxName:     p.def.Name,
		Owner:           owner,
		Kind:            kind,
		Subject:         subject,
		Resolved:        resolved,
		Rule:            rule,
		Action:          action,
		CallerBot:       p.caller.BotID,
		CallerAccount:   p.caller.AccountID,
		CallerSessionID: p.caller.SessionID,
		Deadline:        time.Now().Add(timeout),
	}
	if source != nil {
		request.SourceSandboxID = source.SourceID
		request.SourceSandboxName = source.SourceName
	}
	if p.service.guardian == nil {
		return p.denyGuardian(request, DenialGuardianUnavailable,
			"no guardian decision transport is wired in this deployment", "")
	}
	guardianCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	decision, err := p.service.guardian.Decide(guardianCtx, request)
	switch {
	case errors.Is(err, ErrGuardianTimeout):
		return p.denyGuardian(request, DenialGuardianTimeout,
			fmt.Sprintf("the owning Bot did not decide within %s", timeout), "")
	case err != nil && errors.Is(guardianCtx.Err(), context.DeadlineExceeded):
		// Only an error may be mapped from the expired context: a nil error means
		// the transport settled on an answer that won the deadline race, and that
		// answer must stand.
		return p.denyGuardian(request, DenialGuardianTimeout,
			fmt.Sprintf("the owning Bot did not decide within %s", timeout), "")
	case errors.Is(err, ErrGuardianUnavailable):
		return p.denyGuardian(request, DenialGuardianUnavailable,
			"no owning Bot session can decide this request: "+err.Error(), "")
	case err != nil:
		return p.denyGuardian(request, DenialGuardianDenied,
			"the guardian decision failed: "+err.Error(), "")
	case !decision.Allowed:
		reason := strings.TrimSpace(decision.Reason)
		if reason == "" {
			reason = "the owning Bot denied the request"
		}
		return p.denyGuardian(request, DenialGuardianDenied, reason, decision.DecidedBy)
	}
	// A guardian allow is a security-relevant grant: it is audited exactly like
	// a denial, so the trail shows who let the request through.
	p.service.audit("sandbox.guardian", p.def, p.caller, "",
		guardianAuditExtra(request, "allow", "", decision.DecidedBy))
	return nil
}

func (p *execPolicy) denyGuardian(request GuardianRequest, code, reason, decidedBy string) error {
	denial := Denial{Code: code, Kind: "guardian", Subject: request.Subject, Action: request.Action, Reason: reason}
	p.denials.add(denial)
	extra := guardianAuditExtra(request, "deny", reason, decidedBy)
	extra["code"] = code
	p.service.audit("sandbox.guardian", p.def, p.caller, "", extra)
	return errors.New(ruleDenialMarker + reason)
}

// guardianAuditExtra is the durable-log shape of one guardian decision: who
// asked (the base row carries caller_bot/caller_account; caller_session is
// here), which sandbox and rule matched, the resolved subject, the deadline,
// the answer and who gave it. The decision row and its approval provenance are
// the durable forms of the same facts.
func guardianAuditExtra(request GuardianRequest, decision, reason, decidedBy string) map[string]any {
	extra := map[string]any{
		"kind":           request.Kind,
		"subject":        request.Subject,
		"resolved":       request.Resolved,
		"rule":           request.Rule,
		"action":         request.Action,
		"decision":       decision,
		"request_id":     request.ID,
		"caller_session": request.CallerSessionID.String(),
		"deadline":       request.Deadline,
		"sandbox_id":     request.SandboxID.String(),
	}
	if reason != "" {
		extra["reason"] = reason
	}
	if decidedBy != "" {
		extra["decided_by"] = decidedBy
	}
	if request.SourceSandboxName != "" {
		extra["source_sandbox"] = request.SourceSandboxName
	}
	if request.SourceSandboxID != uuid.Nil {
		extra["source_sandbox_id"] = request.SourceSandboxID.String()
	}
	return extra
}

// denialLog deduplicates the per-request facts of one run. The shell may check
// the same path for several actions (stat, then read), so the log reports one
// denial per (code, subject, action).
type denialLog struct {
	mu      sync.Mutex
	seen    map[string]bool
	denials []Denial
}

func newDenialLog() *denialLog {
	return &denialLog{seen: make(map[string]bool)}
}

func (l *denialLog) add(denial Denial) {
	key := denial.Code + "\x00" + denial.Kind + "\x00" + denial.Subject + "\x00" + denial.Action
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen[key] {
		return
	}
	l.seen[key] = true
	l.denials = append(l.denials, denial)
}

func (l *denialLog) list() []Denial {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Denial(nil), l.denials...)
}

// recordTrace consumes the shell's structural policy.denied events. It is the
// ONLY channel this package accepts as evidence of a shell-level denial: stderr
// text is attacker-controlled inside the sandbox (a command can print any
// message), while these events are produced by the shell's own policy path.
//
// Two kinds of refusal reach it:
//   - the bridge's command view (reason == bashbridge.ReasonCommandNotInView),
//     recorded as a typed command denial;
//   - the bridge's base policy (limits, symlink denial), recorded as a generic
//     policy denial.
//
// Refusals this package already recorded synchronously through its own hook
// carry ruleDenialMarker in the reason and are skipped, so one request is never
// double-reported.
func (l *denialLog) recordTrace(denial bashbridge.PolicyDenial) {
	reason := strings.TrimSpace(denial.Reason)
	if strings.HasPrefix(reason, ruleDenialMarker) {
		return
	}
	switch {
	case reason == bashbridge.ReasonCommandNotInView:
		name := strings.TrimSpace(denial.Command)
		if name == "" {
			name = strings.TrimSpace(denial.Subject)
			name = strings.TrimPrefix(name, "command ")
			name = strings.Trim(name, `"`)
		}
		l.add(Denial{
			Code: DenialCommandNotInView, Kind: "command", Subject: name,
			Reason: "the command is not in this sandbox's command view",
		})
	default:
		subject := strings.TrimSpace(denial.Subject)
		if subject == "" {
			subject = strings.TrimSpace(denial.Path)
		}
		l.add(Denial{
			Code: DenialShellPolicy, Kind: "policy", Subject: subject,
			Action: strings.TrimSpace(denial.Action), Reason: reason,
		})
	}
}

// outputBudget is the run's hard output ceiling. It retains the first bytes of
// each stream (so a caller sees the beginning of the output) and counts every
// byte; when the combined volume passes maxOutputBytes it fires the cancel
// callback once, so the run is terminated rather than merely truncated. A
// retention window alone only hides output — it does not bound the work.
type outputBudget struct {
	mu         sync.Mutex
	limit      int
	buffers    map[IoStream]*cappedBuffer
	total      int64
	overBudget bool
	onExceed   func()
}

// IoStream names one output stream of a run.
type IoStream string

const (
	IoStdout IoStream = "stdout"
	IoStderr IoStream = "stderr"
)

func newOutputBudget(limit int, cancel func()) *outputBudget {
	if limit < 1 {
		limit = 1
	}
	// Halve the retention per stream so both streams keep visible output; the
	// ceiling itself is combined, not per stream.
	half := limit / 2
	if half < 1 {
		half = 1
	}
	return &outputBudget{
		limit:    limit,
		buffers:  map[IoStream]*cappedBuffer{IoStdout: newCappedBuffer(half), IoStderr: newCappedBuffer(half)},
		onExceed: cancel,
	}
}

func (b *outputBudget) writer(stream IoStream) io.Writer {
	return &budgetWriter{budget: b, stream: stream}
}

func (b *outputBudget) stop() {}

func (b *outputBudget) retained(stream IoStream) string { return b.buffers[stream].String() }

func (b *outputBudget) truncated() bool {
	return b.buffers[IoStdout].Truncated() || b.buffers[IoStderr].Truncated()
}

func (b *outputBudget) exceeded() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.overBudget
}

type budgetWriter struct {
	budget *outputBudget
	stream IoStream
}

func (w *budgetWriter) Write(p []byte) (int, error) {
	b := w.budget
	b.mu.Lock()
	remaining := int64(b.limit) - b.total
	total := int64(len(p))
	written := total
	if remaining <= 0 {
		written = 0
	} else if total > remaining {
		written = remaining
	}
	b.total += written
	// The run is over budget the first time a write finds no room: the streams
	// saw more bytes than the definition allows. Fire the cancellation once,
	// outside the lock.
	exceededNow := written < total && !b.overBudget
	if exceededNow {
		b.overBudget = true
	}
	b.mu.Unlock()

	if written > 0 {
		_, _ = b.buffers[w.stream].Write(p[:written])
	}
	if exceededNow && b.onExceed != nil {
		b.onExceed()
	}
	// Always report the full length: a short write would make the shell treat
	// the stream as broken and stop the script for the wrong reason. The budget
	// termination is the cancel callback's job.
	return int(total), nil
}

// cappedBuffer retains at most limit bytes and reports whether it dropped any:
// a truncated stream is reported, never silently cut without a fact.
type cappedBuffer struct {
	mu      sync.Mutex
	limit   int
	data    []byte
	dropped bool
}

func newCappedBuffer(limit int) *cappedBuffer {
	return &cappedBuffer{limit: limit}
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := c.limit - len(c.data); room > 0 {
		if len(p) <= room {
			c.data = append(c.data, p...)
		} else {
			c.data = append(c.data, p[:room]...)
			c.dropped = true
		}
	} else if len(p) > 0 {
		c.dropped = true
	}
	return len(p), nil
}

func (c *cappedBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.data)
}

func (c *cappedBuffer) Truncated() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dropped
}
