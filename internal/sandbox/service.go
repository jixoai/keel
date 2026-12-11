package sandbox

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ServiceOptions configures the sandbox service.
type ServiceOptions struct {
	// Definitions is the definition registry. Nil uses an empty process-local
	// registry (definitions are lost on restart; see design §11).
	Definitions Definitions
	// Guardian is the decision transport. Nil denies every guardian request.
	Guardian Guardian
	// Approver verifies the consent handle on a loosening update. Nil refuses
	// every loosening: an approval token the caller can mint is not consent, so
	// slice 1 (which has no operator approval service) cannot accept one.
	Approver Approver
	// Catalog is the deployment validation context: host roots, forbidden
	// roots and the command vocabulary.
	Catalog Catalog
	// Logger receives the structured audit events.
	Logger *slog.Logger
	// Now is the clock (tests).
	Now func() time.Time
}

// Service owns the sandbox lifecycle: definitions, admission and execution. It
// is safe for concurrent use.
type Service struct {
	defs     Definitions
	guardian Guardian
	approver Approver
	catalog  Catalog
	logger   *slog.Logger
	now      func() time.Time

	mu    sync.Mutex
	gates map[uuid.UUID]*sandboxGate
}

// NewService builds the service. The catalog's command vocabulary is required
// for any definition that names commands; an empty vocabulary refuses every
// command rule (fail closed at create, not at run).
func NewService(opts ServiceOptions) (*Service, error) {
	if opts.Definitions == nil {
		opts.Definitions = NewMemoryDefinitions()
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		defs:     opts.Definitions,
		guardian: opts.Guardian,
		approver: opts.Approver,
		catalog:  opts.Catalog,
		logger:   opts.Logger,
		now:      opts.Now,
		gates:    make(map[uuid.UUID]*sandboxGate),
	}, nil
}

// RunRequest is one sandbox execution.
type RunRequest struct {
	Command string `json:"command"`
	// TimeoutMS may narrow the definition's run timeout; it can never widen it.
	TimeoutMS int64 `json:"timeoutMs,omitempty"`
}

// RunResult is the terminal fact of one sandbox execution. A run that was
// (partly) denied still carries its output and every denial; the caller decides
// how to render it.
type RunResult struct {
	SandboxID  uuid.UUID `json:"sandboxId"`
	Sandbox    string    `json:"sandbox"`
	ExitCode   int       `json:"exitCode"`
	Stdout     string    `json:"stdout"`
	Stderr     string    `json:"stderr"`
	Truncated  bool      `json:"truncated"`
	TimedOut   bool      `json:"timedOut"`
	DurationMS int64     `json:"durationMs"`
	Denials    []Denial  `json:"denials,omitempty"`
}

// List returns the tenant's definitions as summaries.
func (s *Service) List(ctx context.Context, tenantID uuid.UUID) ([]Summary, error) {
	defs, err := s.defs.List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(defs))
	for _, def := range defs {
		out = append(out, s.summary(def))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *Service) summary(def Definition) Summary {
	commands := make([]string, 0, len(def.Commands.Rules))
	for _, rule := range def.Commands.Rules {
		if rule.Mode == ModeDeny {
			continue
		}
		commands = append(commands, rule.Name)
		if rule.Alias != "" {
			commands = append(commands, rule.Alias)
		}
	}
	sort.Strings(commands)
	envKeys := make([]string, 0, len(def.Env))
	for key := range def.Env {
		envKeys = append(envKeys, key)
	}
	sort.Strings(envKeys)
	mountPoints := make([]string, 0, len(def.Mounts)+len(def.Files.Rules))
	for _, mount := range def.Mounts {
		mountPoints = append(mountPoints, mount.Point)
	}
	for _, rule := range def.Files.Rules {
		if rule.Alias != "" && rule.Mode == ModeAllow {
			mountPoints = append(mountPoints, rule.Alias)
		}
	}
	sort.Strings(mountPoints)
	return Summary{
		ID:                def.ID,
		Name:              def.Name,
		Kind:              def.Kind,
		Owner:             def.Owner,
		MountPoints:       mountPoints,
		FileDefault:       def.Files.Default,
		FileRules:         len(def.Files.Rules),
		CommandDefault:    def.Commands.Default,
		Commands:          commands,
		EnvKeys:           envKeys,
		Quota:             def.Quota,
		GuardianTimeoutMS: def.GuardianTimeoutMS,
		Revision:          def.Revision,
		CreatedAt:         def.CreatedAt,
		UpdatedAt:         def.UpdatedAt,
	}
}

// Create validates and stores a definition owned by the caller.
func (s *Service) Create(ctx context.Context, caller Caller, def Definition) (Definition, error) {
	if caller.TenantID == uuid.Nil {
		return Definition{}, errorf(CodeScopeMissing, "the caller has no tenant")
	}
	if caller.BotID == "" && caller.AccountID == uuid.Nil {
		return Definition{}, ErrNoOwner
	}
	def.ID = uuid.Nil
	def.Revision = 0
	def.CreatedAt, def.UpdatedAt = time.Time{}, time.Time{}
	def.Owner = Owner{TenantID: caller.TenantID, BotID: caller.BotID, AccountID: caller.AccountID}
	validated, err := s.catalog.Validate(def)
	if err != nil {
		return Definition{}, err
	}
	created, err := s.defs.Create(ctx, validated)
	if err != nil {
		return Definition{}, err
	}
	s.audit("sandbox.create", created, caller, "", nil)
	return created, nil
}

// UpdateRequest is one definition replacement. ApprovalToken is the explicit,
// recorded consent for a loosening update (see Update).
type UpdateRequest struct {
	Definition Definition
	// ApprovalToken is required when the update removes or weakens a guardian or
	// deny rule, or widens the device set. It is the operator/guardian consent
	// handle: the owner alone cannot raise its own permissions. Empty is refused.
	ApprovalToken string
	// Reason is recorded in the audit row with the token.
	Reason string
}

// Update replaces a definition the caller owns. The owner and creation facts
// are preserved; the caller cannot hand a sandbox to another owner in this
// slice (reference passing is slice 3).
//
// An update that loosens the definition is refused without an approval token:
// removing or weakening a guardian/deny rule, adding a device, or widening an
// existing device's rules would let the owner grant itself permissions that
// were deliberately withheld. Loosening needs an explicit consent handle and is
// audited with the actor and the reason.
func (s *Service) Update(ctx context.Context, caller Caller, ref string, req UpdateRequest) (Definition, error) {
	current, found, err := s.defs.Get(ctx, caller.TenantID, ref)
	if err != nil {
		return Definition{}, err
	}
	if !found {
		return Definition{}, errorf(CodeNotFound, "no sandbox named %q", ref)
	}
	if !current.owns(caller) {
		return Definition{}, errorf(CodeNotOwner, "only the sandbox owner may update it")
	}
	def := req.Definition
	def.ID = current.ID
	def.Owner = current.Owner
	validated, err := s.catalog.Validate(def)
	if err != nil {
		return Definition{}, err
	}
	loosening := DescribeLoosening(current, validated)
	if len(loosening) > 0 {
		token := strings.TrimSpace(req.ApprovalToken)
		reason := "no approval verifier is wired in this deployment"
		switch {
		case s.approver == nil:
			// Slice 1 has no operator approval service; a token the caller supplies
			// itself is not consent (a Bot could mint its own), so every loosening
			// fails closed here.
		case token == "":
			reason = "the update has no approval token"
		default:
			if err := s.approver.ApproveLoosening(ctx, caller, current, validated, token); err == nil {
				reason = ""
			} else {
				reason = "the approval was refused: " + err.Error()
			}
		}
		if reason != "" {
			s.audit("sandbox.update_refused", current, caller, reason, map[string]any{
				"loosening": loosening,
			})
			return Definition{}, &Error{
				Code:    CodeNotApproved,
				Message: "this update loosens the sandbox without approval: " + strings.Join(loosening, "; "),
			}
		}
	}
	validated.Revision = current.Revision
	validated.CreatedAt = current.CreatedAt
	updated, err := s.defs.Update(ctx, validated)
	if err != nil {
		return Definition{}, err
	}
	extra := map[string]any{}
	if len(loosening) > 0 {
		extra["loosening"] = loosening
		extra["approval_token"] = strings.TrimSpace(req.ApprovalToken)
		extra["reason"] = strings.TrimSpace(req.Reason)
	}
	s.audit("sandbox.update", updated, caller, "", extra)
	return updated, nil
}

// Delete removes a definition the caller owns.
func (s *Service) Delete(ctx context.Context, caller Caller, ref string) error {
	current, found, err := s.defs.Get(ctx, caller.TenantID, ref)
	if err != nil {
		return err
	}
	if !found {
		return errorf(CodeNotFound, "no sandbox named %q", ref)
	}
	if !current.owns(caller) {
		return errorf(CodeNotOwner, "only the sandbox owner may delete it")
	}
	if err := s.defs.Delete(ctx, caller.TenantID, current.ID); err != nil {
		return err
	}
	s.audit("sandbox.delete", current, caller, "", nil)
	return nil
}

// Run admits and executes one command in the caller's sandbox.
func (s *Service) Run(ctx context.Context, caller Caller, ref string, req RunRequest) (RunResult, error) {
	def, found, err := s.defs.Get(ctx, caller.TenantID, ref)
	if err != nil {
		return RunResult{}, err
	}
	if !found {
		return RunResult{}, errorf(CodeNotFound, "no sandbox named %q", ref)
	}
	if !def.owns(caller) {
		return RunResult{}, errorf(CodeNotOwner, "only the sandbox owner may run it; reference passing is a later slice")
	}
	return s.execute(ctx, def, caller, req)
}

// Get returns one definition (used by the read surface and tests).
func (s *Service) Get(ctx context.Context, tenantID uuid.UUID, ref string) (Definition, bool, error) {
	return s.defs.Get(ctx, tenantID, ref)
}

// sandboxGate is the per-sandbox concurrency gate. The limit is read from the
// definition on every admission, so an update applies to the next run.
type sandboxGate struct {
	mu     sync.Mutex
	limit  int
	active int
}

// tryAcquire takes a slot; full reports the typed refusal at the call site.
func (g *sandboxGate) tryAcquire(limit int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.limit = limit
	if g.active >= limit {
		return false
	}
	g.active++
	return true
}

func (g *sandboxGate) release() {
	g.mu.Lock()
	if g.active > 0 {
		g.active--
	}
	g.mu.Unlock()
}

func (s *Service) acquire(id uuid.UUID, limit int) (func(), bool) {
	if limit <= 0 {
		limit = DefaultMaxConcurrency
	}
	s.mu.Lock()
	gate := s.gates[id]
	if gate == nil {
		gate = &sandboxGate{}
		s.gates[id] = gate
	}
	s.mu.Unlock()
	if !gate.tryAcquire(limit) {
		return func() {}, false
	}
	return gate.release, true
}

// audit emits one structured audit event. Slice 1 records these as log records
// with fixed keys; durable audit rows land with the storage slice (design §13).
func (s *Service) audit(event string, def Definition, caller Caller, detail string, extra map[string]any) {
	args := []any{
		"event", event,
		"tenant_id", def.Owner.TenantID.String(),
		"sandbox_id", def.ID.String(),
		"sandbox", def.Name,
		"caller_bot", caller.BotID,
		"caller_account", caller.AccountID.String(),
	}
	if detail != "" {
		args = append(args, "detail", detail)
	}
	for key, value := range extra {
		args = append(args, key, value)
	}
	s.logger.Info("sandbox audit", args...)
}
