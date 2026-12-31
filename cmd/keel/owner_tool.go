package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/captain"
	"github.com/jixoai/keel/internal/deskcu"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/hostcmd"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/policyconsent"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/toolsurface"
)

// ownerToolBackend implements toolsurface.OwnerBackend. It runs inside the
// model tool call, not the HTTP identity surface, so it resolves the caller
// from the session's ownership tuple and then reuses the same store/access
// primitives the HTTP handlers use. The model never supplies its own tenant or
// account.
type ownerToolBackend struct {
	store  *store.Store
	bridge *accesswire.Bridge
	log    *slog.Logger

	mu     sync.RWMutex
	served []string
	// servedSource is the live registry read (assembly refresh, plugin
	// install/uninstall). When set, it wins over the frozen test snapshot.
	servedSource func() []string
	// modelViews is the live executable model projection. When set, a team
	// captain's default model must resolve to an executable llm model; nil keeps
	// the domain-only captain policy.
	modelViews func() []modelcfg.ModelView
	// deskFactory builds the Desk CU Profile client. nil uses the production
	// environment discovery; tests inject an httptest-backed client.
	deskFactory func(context.Context) (deskcu.Client, error)

	// Test seams (nil in production). beforeGrantWrite runs after a request is
	// fully resolved and immediately before the live authority re-check, so a
	// test can revoke authority in the exact window the re-check closes.
	beforeGrantWrite func()
	// effectiveGrants overrides the live grant read for list/preflight tests
	// that need an unreadable authority source.
	effectiveGrants func(context.Context, access.Principal) (access.Grants, error)

	// HostExec policy support (change keel-bash-host-exec, #621; S3 task 3.3).
	// policyRoots/policyForbidden are the deployment host executable roots used
	// to validate executable selectors and enumerate resolvable names; nil
	// refuses executable selectors (fail closed). policyDecisions is the shared
	// durable decision broker for loosening consent; nil refuses every loosening.
	policyRoots     []string
	policyForbidden []string
	policyDecisions *harnessext.DecisionBroker
}

var _ toolsurface.OwnerBackend = (*ownerToolBackend)(nil)

func newOwnerToolBackend(st *store.Store, bridge *accesswire.Bridge, log *slog.Logger) *ownerToolBackend {
	if log == nil {
		log = slog.Default()
	}
	return &ownerToolBackend{store: st, bridge: bridge, log: log}
}

// setServedTools records the model-facing tool names the current assembly
// actually serves. It runs after servicehost.Boot; the tool only accepts names
// in this snapshot.
func (b *ownerToolBackend) setServedTools(names []string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.served = normalizeOwnerBotTools(names)
	b.servedSource = nil
	b.mu.Unlock()
}

// setServedSource makes validation read the live assembly. Plugin install and
// tenant reassembly change the served set without restarting the process.
func (b *ownerToolBackend) setServedSource(source func() []string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.servedSource = source
	b.mu.Unlock()
}

// setModelViews makes the captain preflight read the live model projection. It
// runs after Boot, where the runtime's current generation is available.
func (b *ownerToolBackend) setModelViews(source func() []modelcfg.ModelView) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.modelViews = source
	b.mu.Unlock()
}

// setHostExecPolicy installs the deployment host executable roots and the
// durable decision broker for the OwnerBot hostExec policy option (change
// keel-bash-host-exec, #621; S3 task 3.3). Called from serve.go after the
// sandbox catalog and the product decision broker exist.
func (b *ownerToolBackend) setHostExecPolicy(roots, forbidden []string, decisions *harnessext.DecisionBroker) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.policyRoots = append([]string(nil), roots...)
	b.policyForbidden = append([]string(nil), forbidden...)
	b.policyDecisions = decisions
	b.mu.Unlock()
}

// ownerHostExecPolicy is the requested hostExec policy document plus the
// operator-answered consent handle for a loosening update (change
// keel-bash-host-exec, #621; S3 task 3.3). The model tool never mints a token:
// an unknown or unanswered consent handle is refused by policyconsent.Verify.
type ownerHostExecPolicyInput struct {
	Default   string            `json:"default"`
	Rules     []execpolicy.Rule `json:"rules,omitempty"`
	Consent   string            `json:"consent,omitempty"`
	RequestID string            `json:"requestId,omitempty"`
}

// ownerHostExecOutcome is the applied bot-scope policy row (nil when hostExec
// was omitted) plus the audit/consent facts returned to the model.
type ownerHostExecOutcome struct {
	Policy    *store.PermissionPolicyRecord
	Created   bool
	ConsentID uuid.UUID
	Approved  string
	Reasons   []string
}

// ownerHostExecPlan is the fully validated, authorized hostExec decision of one
// create_bot/update_bot call. It is computed before any identity write so a
// refusal (missing key, invalid document, escalation, pending/denied consent)
// leaves no partial account/Bot/grants behind (change keel-bash-host-exec,
// #621; S3 review round).
type ownerHostExecPlan struct {
	Normalized access.PermissionPolicy
	Existing   *store.PermissionPolicyRecord
	Loosening  []string
	ConsentID  uuid.UUID
	ApprovedBy string
	Replayed   bool
	// BeforeRevision is the stored row revision the consent request was bound
	// to (0 for a create); commit uses it as the compare-and-swap expectation
	// so two concurrent replays of one approved change apply once.
	BeforeRevision int64
	// PolicyID is the existing row id bound into the consent digest (zero for
	// a create).
	PolicyID uuid.UUID
	// Request is the exact consent request the operator approved or opened.
	// It lets a CAS-conflict replay verify the applied revision-1 change.
	Request policyconsent.Request
}

func sameOwnerHostExecDocument(existing store.PermissionPolicyRecord, candidate access.PermissionPolicy) bool {
	if existing.Policy.Default != candidate.Default {
		return false
	}
	rules := existing.Policy.Rules
	if rules == nil {
		rules = []execpolicy.Rule{}
	}
	want := candidate.Rules
	if want == nil {
		want = []execpolicy.Rule{}
	}
	if len(rules) != len(want) {
		return false
	}
	for i := range rules {
		if rules[i] != want[i] {
			return false
		}
	}
	return true
}

// auditHostExecRefusal writes one `permission_policy.write` refused audit row
// for every OwnerBot hostExec refusal (validation, authorization, escalation,
// consent) so the operator trail matches the HTTP/CLI policy surface.
func (b *ownerToolBackend) auditHostExecRefusal(ctx context.Context, tenantID uuid.UUID,
	principal access.Principal, botID, action string, detail map[string]any) {
	if b == nil || b.store == nil {
		return
	}
	entry := map[string]any{
		"action":       "refused_" + action,
		"source":       "owner_tool",
		"bot_id":       botID,
		"kind":         store.PermissionPolicyKindShellHostExec,
		"subject_kind": execpolicy.SubjectBot,
		"subject_id":   botID,
	}
	for key, value := range detail {
		entry[key] = value
	}
	event := store.AuthEvent{
		TenantID: tenantID, Kind: store.AuthEventPermissionPolicyWrite,
		Result: store.AuthResultRefused, Detail: entry,
	}
	if principal.AccountID != uuid.Nil {
		actor := principal.AccountID
		event.ActorAccountID = &actor
		entry["actor_account_id"] = actor.String()
	}
	if _, err := b.store.RecordAuthEvent(ctx, event); err != nil {
		b.log.Warn("owner tool: hostExec refusal audit failed", "bot", botID, "err", err)
	}
}

// ownerHostExecChain resolves the target Bot's effective policy chain
// (tenant -> account -> bot) unconditionally: the account ancestor must be
// present even when the Bot has no bot-scope row yet.
func (b *ownerToolBackend) ownerHostExecChain(ctx context.Context, tenantID uuid.UUID, botID string) access.PolicyChain {
	chain := access.PolicyChain{TenantID: tenantID, BotID: botID}
	if bot, err := b.store.GetBot(ctx, tenantID, botID); err == nil {
		if profile, profileErr := b.store.GetProfile(ctx, tenantID, bot.ProfileID); profileErr == nil {
			chain.AccountID = profile.AccountID
		}
	}
	return chain
}

// prepareHostExecPolicy validates, authorizes, compares and (when needed)
// resolves the operator consent of a create_bot/update_bot hostExec option. It
// performs no policy write; the caller commits after its identity writes have
// passed all their own checks.
func (b *ownerToolBackend) prepareHostExecPolicy(ctx context.Context, tenantID uuid.UUID, sessionID uuid.UUID,
	principal access.Principal, botID string, input *ownerHostExecPolicyInput, update bool) (*ownerHostExecPlan, *agentcore.AgentToolResult) {
	if input == nil {
		return nil, nil
	}
	action := policyconsent.ActionBotUpdate
	if !update {
		action = policyconsent.ActionBotCreate
	}
	// The key authorizes reading AND writing policy documents (design §3.4):
	// bot.manage alone must never let a bot-operator write a bot-scope policy.
	if result, allowed := b.authorizeTenantWithContext(ctx, principal, access.KeyShellExecPolicy,
		map[string]any{"permission": access.KeyShellExecPolicy, "botId": botID}); !allowed {
		b.auditHostExecRefusal(ctx, tenantID, principal, botID, action, map[string]any{
			"refusal_code": "forbidden", "permission": access.KeyShellExecPolicy,
		})
		return nil, &result
	}
	b.mu.RLock()
	roots := append([]string(nil), b.policyRoots...)
	forbidden := append([]string(nil), b.policyForbidden...)
	decisions := b.policyDecisions
	b.mu.RUnlock()
	candidate := access.PermissionPolicy{
		ID: uuid.New(), TenantID: tenantID, Kind: store.PermissionPolicyKindShellHostExec,
		Subject:   access.PolicySubject{Kind: execpolicy.SubjectBot, ID: botID},
		Default:   execpolicy.RuleMode(strings.TrimSpace(input.Default)),
		Rules:     append([]execpolicy.Rule(nil), input.Rules...),
		CreatedBy: principal.AccountID, UpdatedBy: principal.AccountID,
		UpdatedReason: "owner tool hostExec policy",
	}
	var names []string
	resolver := hostcmd.NewResolver(roots, forbidden)
	// The selector checker and the launch-target resolver are always wired: a
	// deployment with no configured roots fails closed with the resolver's
	// typed no_roots refusal instead of falling back to an untyped "no checker".
	checker := func(_ int, path string) (string, error) { return resolver.ResolveExecutableSelector(path) }
	launchTarget := func(name, executable string) (string, bool) {
		if strings.TrimSpace(executable) != "" {
			canonical, err := resolver.ResolveExecutableSelector(executable)
			return canonical, err == nil
		}
		canonical, err := resolver.ResolveCommand(name)
		return canonical, err == nil
	}
	seen := map[string]bool{}
	for _, root := range resolver.HostExecutableRoots() {
		entries, readErr := os.ReadDir(root)
		if readErr != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || seen[entry.Name()] {
				continue
			}
			if _, resolveErr := resolver.ResolveExecutable(filepath.Join(root, entry.Name())); resolveErr != nil {
				continue
			}
			seen[entry.Name()] = true
			names = append(names, entry.Name())
		}
	}
	normalized, err := access.ValidatePermissionPolicy(candidate, access.PolicyValidationOptions{CheckExecutable: checker})
	if err != nil {
		// The tenant-facing error and refusal audit never carry an absolute host
		// path (design §3.5 / §6.7): the validation text is projected to
		// executable basenames before it reaches the model or the audit row.
		safeErr := access.RedactHostPaths(err.Error())
		extra := map[string]any{"field": "hostExec", "botId": botID}
		auditDetail := map[string]any{
			"refusal_code": toolsurface.CodeInvalidArguments, "error": safeErr,
		}
		if _, reason, ok := access.ExecutableSelectorRefusal(err); ok {
			extra["reason"] = reason
			auditDetail["reason"] = reason
		}
		b.auditHostExecRefusal(ctx, tenantID, principal, botID, action, auditDetail)
		result := ownerRefusalResult(toolsurface.CodeInvalidArguments, "invalid hostExec policy: "+safeErr, extra)
		return nil, &result
	}
	source := &ownerPolicySource{store: b.store}
	// Escalation: the requested bot-scope policy must be narrower-or-equal
	// per executable name/target than the caller's own effective policy chain.
	callerChain := access.PolicyChain{
		TenantID: tenantID, AccountID: principal.AccountID, BotID: principal.BotID, SessionID: sessionID,
	}
	escalation, err := access.DescribeEscalation(ctx, source, callerChain,
		store.PermissionPolicyKindShellHostExec, normalized, names, launchTarget)
	if err != nil {
		b.auditHostExecRefusal(ctx, tenantID, principal, botID, action, map[string]any{
			"refusal_code": toolsurface.CodeBackendFailed, "error": err.Error(),
		})
		result := ownerRefusalResult(toolsurface.CodeBackendFailed, "read caller host policy: "+err.Error(), map[string]any{"botId": botID})
		return nil, &result
	}
	if len(escalation) > 0 {
		safeEscalation := access.RedactReasons(escalation)
		b.auditHostExecRefusal(ctx, tenantID, principal, botID, action, map[string]any{
			"refusal_code": toolsurface.CodePermissionDenied, "permission": access.KeyShellExecPolicy,
			"reasons": safeEscalation, "error": "requested policy is wider than the caller's effective policy",
		})
		result := ownerRefusalResult(toolsurface.CodePermissionDenied,
			"the requested hostExec policy is wider than the caller's own effective policy: "+strings.Join(safeEscalation, "; "),
			map[string]any{"permission": access.KeyShellExecPolicy, "botId": botID, "reasons": safeEscalation})
		return nil, &result
	}
	var existing *store.PermissionPolicyRecord
	if record, found, lookupErr := b.store.GetPermissionPolicy(ctx, tenantID, store.PermissionPolicyKindShellHostExec,
		execpolicy.SubjectBot, botID); lookupErr != nil {
		b.auditHostExecRefusal(ctx, tenantID, principal, botID, action, map[string]any{
			"refusal_code": toolsurface.CodeBackendFailed, "error": lookupErr.Error(),
		})
		result := ownerRefusalResult(toolsurface.CodeBackendFailed, "read bot host policy: "+lookupErr.Error(), map[string]any{"botId": botID})
		return nil, &result
	} else if found {
		recordCopy := record
		existing = &recordCopy
	}
	botChain := b.ownerHostExecChain(ctx, tenantID, botID)
	loosening, err := access.DescribeLoosening(ctx, source, botChain,
		store.PermissionPolicyKindShellHostExec, normalized.Subject, &normalized, names, launchTarget)
	if err != nil {
		b.auditHostExecRefusal(ctx, tenantID, principal, botID, action, map[string]any{
			"refusal_code": toolsurface.CodeBackendFailed, "error": err.Error(),
		})
		result := ownerRefusalResult(toolsurface.CodeBackendFailed, "compare hostExec policy: "+err.Error(), map[string]any{"botId": botID})
		return nil, &result
	}
	var beforeRevision int64
	var policyID uuid.UUID
	if existing != nil {
		beforeRevision = existing.Revision
		policyID = existing.ID
	}
	plan := &ownerHostExecPlan{
		Normalized: normalized, Existing: existing, Loosening: loosening,
		BeforeRevision: beforeRevision, PolicyID: policyID,
	}
	handle := strings.TrimSpace(input.Consent)
	// Identical policy document: a no-op replay only when no consent handle is
	// supplied. An identical-document update that DOES supply a handle must go
	// through policyconsent.Verify below, or a self-minted/denied handle would
	// be accepted just because the stored state already matches the request
	// (NEW-6; the HTTP path applies the same rule).
	if existing != nil && sameOwnerHostExecDocument(*existing, normalized) && handle == "" {
		if update || strings.TrimSpace(input.RequestID) != "" {
			plan.Replayed = true
			return plan, nil
		}
	}
	if len(loosening) == 0 && handle == "" {
		return plan, nil
	}
	// Internal consent request reasons stay canonical for the decision prompt's
	// own projection; the model-facing refusal/audit copies use the tenant-safe
	// basenames (never an absolute host path).
	request := policyconsent.Request{
		TenantID: tenantID, Action: action,
		CallerAccountID: principal.AccountID, CallerBotID: principal.BotID,
		Kind: store.PermissionPolicyKindShellHostExec, Subject: normalized.Subject,
		Candidate: &normalized, PolicyID: policyID, BeforeRevision: beforeRevision,
		RequestID: input.RequestID, Reasons: loosening,
	}
	plan.Request = request
	safeLoosening := access.RedactReasons(loosening)
	refusalExtra := func(code string, decisionID string, pending bool, extra map[string]any) map[string]any {
		out := map[string]any{
			"code": code, "botId": botID, "reasons": safeLoosening,
			"permission": access.KeyShellExecPolicy,
		}
		if pending {
			out["consentRequired"] = true
		}
		if _, err := uuid.Parse(decisionID); err == nil && decisionID != "" {
			out["decisionId"] = decisionID
			out["answerUrl"] = "/v1/policy-approvals/" + decisionID
			if pending {
				out["hint"] = "answer the approval decision as a human holding shell.exec.policy, then retry this exact update_bot call with the same requestId and consent set to the decisionId"
			}
		}
		for key, value := range extra {
			out[key] = value
		}
		return out
	}
	auditPending := func(code, decisionID, status string) {
		detail := map[string]any{
			"refusal_code": code, "reasons": safeLoosening,
			"before_revision": beforeRevision, "request_id": strings.TrimSpace(input.RequestID),
		}
		if _, err := uuid.Parse(decisionID); err == nil && decisionID != "" {
			detail["decision_id"] = decisionID
		}
		if status != "" {
			detail["decision_status"] = status
		}
		b.auditHostExecRefusal(ctx, tenantID, principal, botID, action, detail)
	}
	if handle != "" {
		if decisions == nil {
			auditPending("policy_consent_unavailable", "", "")
			result := ownerRefusalResult(toolsurface.CodePermissionDenied,
				"policy consent requires the decision broker, which is not wired",
				refusalExtra("policy_consent_unavailable", "", false, nil))
			return nil, &result
		}
		verified, verifyErr := policyconsent.Verify(ctx, decisions, request, handle)
		if verifyErr != nil && existing != nil && sameOwnerHostExecDocument(*existing, normalized) {
			// An already-applied update replay: the stored row equals the
			// candidate and the handle verifies against the revision-1 request
			// (mirrors the HTTP applied-replay fallback). A self-minted or
			// unrelated handle still fails below (NEW-6).
			replayReq := appliedOwnerHostExecReplayRequest(request, *existing)
			if replayed, replayErr := policyconsent.Verify(ctx, decisions, replayReq, handle); replayErr == nil {
				plan.Replayed = true
				plan.ConsentID = replayed.DecisionID
				plan.ApprovedBy = replayed.AnsweredBy
				return plan, nil
			}
		}
		if verifyErr != nil {
			code := "policy_consent_invalid"
			statusLabel := ""
			hint := "send the request without consent to open a new approval question"
			switch {
			case errors.Is(verifyErr, policyconsent.ErrPending):
				code = "policy_not_approved"
			case errors.Is(verifyErr, policyconsent.ErrDenied):
				code = "policy_consent_denied"
				hint = "the approval decision is terminal; retry with a new requestId (or no requestId) and no consent"
			case errors.Is(verifyErr, policyconsent.ErrExpired):
				code = "policy_consent_expired"
				hint = "the approval decision is terminal; retry with a new requestId (or no requestId) and no consent"
			case errors.Is(verifyErr, policyconsent.ErrUnavailable):
				code = "policy_consent_unavailable"
			}
			if given, parseErr := uuid.Parse(handle); parseErr == nil && given != uuid.Nil {
				if row, found := decisions.Get(ctx, tenantID, policyconsent.Session(tenantID), given); found {
					statusLabel = string(row.Status)
				}
			}
			auditPending(code, handle, statusLabel)
			pending := code == "policy_not_approved"
			result := ownerRefusalResult(toolsurface.CodePermissionDenied,
				"the hostExec policy loosening consent was refused: "+verifyErr.Error(),
				refusalExtra(code, handle, pending, map[string]any{"hint": hint}))
			return nil, &result
		}
		plan.ConsentID = verified.DecisionID
		plan.ApprovedBy = verified.AnsweredBy
		return plan, nil
	}
	if decisions == nil {
		auditPending("policy_consent_unavailable", "", "")
		result := ownerRefusalResult(toolsurface.CodePermissionDenied,
			"the requested hostExec policy loosens the bot's effective executable view and requires operator approval, but decisions are not wired",
			refusalExtra("policy_consent_unavailable", "", false, nil))
		return nil, &result
	}
	decision, openErr := policyconsent.Open(ctx, decisions, request)
	if openErr != nil {
		switch {
		case errors.Is(openErr, policyconsent.ErrUnavailable):
			auditPending("policy_consent_unavailable", "", "")
			result := ownerRefusalResult(toolsurface.CodePermissionDenied,
				"open hostExec policy approval: "+openErr.Error(), refusalExtra("policy_consent_unavailable", "", false, nil))
			return nil, &result
		case errors.Is(openErr, policyconsent.ErrConflict):
			auditPending("policy_consent_conflict", "", "")
			result := ownerRefusalResult(toolsurface.CodePermissionDenied,
				"the hostExec policy loosening request conflicts with an existing approval decision: "+openErr.Error(),
				refusalExtra("policy_consent_conflict", "", false, map[string]any{
					"hint": "start a new loosening request with a different requestId (or omit requestId) and repeat the same hostExec document",
				}))
			return nil, &result
		default:
			auditPending("policy_consent_unavailable", "", "")
			result := ownerRefusalResult(toolsurface.CodeBackendFailed,
				"open hostExec policy approval: "+openErr.Error(), refusalExtra("policy_consent_unavailable", "", false, nil))
			return nil, &result
		}
	}
	decisionID := decision.DecisionID
	switch decision.Status {
	case harnessext.DecisionOpen:
		auditPending("policy_not_approved", decisionID, string(decision.Status))
		result := ownerRefusalResult(toolsurface.CodePermissionDenied,
			"the requested hostExec policy loosens the bot's effective executable view and requires operator approval: "+strings.Join(safeLoosening, "; "),
			refusalExtra("policy_not_approved", decisionID, true, map[string]any{"decision": policyconsent.DecisionView(decision)}))
		return nil, &result
	case harnessext.DecisionAnswered:
		if decision.Answer != nil && decision.Answer.OptionID == policyconsent.AllowOption {
			auditPending("policy_not_approved", decisionID, string(decision.Status))
			result := ownerRefusalResult(toolsurface.CodePermissionDenied,
				"the hostExec policy loosening approval decision is already answered allow; retry with the same requestId and consent set to the decisionId",
				refusalExtra("policy_not_approved", decisionID, true, map[string]any{"decision": policyconsent.DecisionView(decision)}))
			return nil, &result
		}
		auditPending("policy_consent_denied", decisionID, string(decision.Status))
		result := ownerRefusalResult(toolsurface.CodePermissionDenied,
			"the requested hostExec policy loosens the effective executable view and the operator denied the approval: "+strings.Join(safeLoosening, "; "),
			refusalExtra("policy_consent_denied", decisionID, false, map[string]any{
				"hint": "the approval decision is terminal; retry with a new requestId (or no requestId) and no consent",
			}))
		return nil, &result
	case harnessext.DecisionTimedOut, harnessext.DecisionCancelled:
		auditPending("policy_consent_expired", decisionID, string(decision.Status))
		result := ownerRefusalResult(toolsurface.CodePermissionDenied,
			"the requested hostExec policy loosens the effective executable view and the approval decision expired: "+strings.Join(safeLoosening, "; "),
			refusalExtra("policy_consent_expired", decisionID, false, map[string]any{
				"hint": "the approval decision is terminal; retry with a new requestId (or no requestId) and no consent",
			}))
		return nil, &result
	default:
		auditPending("policy_consent_invalid", decisionID, string(decision.Status))
		result := ownerRefusalResult(toolsurface.CodePermissionDenied,
			"the requested hostExec policy loosening approval decision is not usable",
			refusalExtra("policy_consent_invalid", decisionID, false, nil))
		return nil, &result
	}
}

// appliedOwnerHostExecReplayRequest rebuilds the consent request an
// already-applied stored row was approved for: the revision is one past the
// approved before-revision, and a revision-1 row was a create.
func appliedOwnerHostExecReplayRequest(req policyconsent.Request, existing store.PermissionPolicyRecord) policyconsent.Request {
	replay := req
	if existing.Revision <= 1 {
		replay.BeforeRevision = 0
		replay.PolicyID = uuid.Nil
	} else {
		replay.BeforeRevision = existing.Revision - 1
		replay.PolicyID = existing.ID
	}
	return replay
}

// commitHostExecPolicy writes the bot-scope row of a prepared hostExec plan and
// returns the outcome carried into the tool result. It uses compare-and-swap on
// the before revision the consent was bound to, so two concurrent replays of
// one operator-approved change apply exactly once; the loser verifies its
// handle against the already-applied revision-1 request and returns the stored
// row (NEW-3, mirroring the HTTP CAS replay fallback).
func (b *ownerToolBackend) commitHostExecPolicy(ctx context.Context, tenantID uuid.UUID, botID string,
	plan *ownerHostExecPlan) (*ownerHostExecOutcome, *agentcore.AgentToolResult) {
	if plan == nil {
		return nil, nil
	}
	if plan.Existing != nil && plan.Replayed {
		return &ownerHostExecOutcome{Policy: plan.Existing, Created: false, ConsentID: plan.ConsentID,
			Approved: plan.ApprovedBy, Reasons: plan.Loosening}, nil
	}
	recordID := uuid.New()
	if plan.Existing != nil {
		recordID = plan.Existing.ID
	}
	normalized := plan.Normalized
	stored, created, err := b.store.UpsertPermissionPolicyCAS(ctx, store.PermissionPolicyRecord{
		ID: recordID, TenantID: tenantID, Kind: normalized.Kind,
		SubjectKind: normalized.Subject.Kind, SubjectID: normalized.Subject.ID,
		Policy:    execpolicy.Policy{Default: normalized.Default, Rules: normalized.Rules},
		CreatedBy: normalized.CreatedBy, UpdatedBy: normalized.UpdatedBy,
		UpdatedReason:     normalized.UpdatedReason,
		ConsentDecisionID: plan.ConsentID, ApprovedBy: plan.ApprovedBy,
	}, plan.BeforeRevision)
	if err != nil {
		if plan.ConsentID != uuid.Nil &&
			(errors.Is(err, store.ErrPermissionPolicyRevisionConflict) || errors.Is(err, store.ErrPermissionPolicyExists)) {
			if current, found, lookupErr := b.store.GetPermissionPolicy(ctx, tenantID, normalized.Kind,
				normalized.Subject.Kind, normalized.Subject.ID); lookupErr == nil && found &&
				sameOwnerHostExecDocument(current, normalized) {
				replayReq := appliedOwnerHostExecReplayRequest(plan.Request, current)
				b.mu.RLock()
				decisions := b.policyDecisions
				b.mu.RUnlock()
				if _, verifyErr := policyconsent.Verify(ctx, decisions, replayReq, plan.ConsentID.String()); verifyErr == nil {
					return &ownerHostExecOutcome{Policy: &current, Created: false, ConsentID: plan.ConsentID,
						Approved: plan.ApprovedBy, Reasons: plan.Loosening}, nil
				}
			}
		}
		result, _ := ownerStoreResultExtra("write bot hostExec policy", err, map[string]any{"botId": botID})
		return nil, &result
	}
	return &ownerHostExecOutcome{Policy: &stored, Created: created, ConsentID: plan.ConsentID,
		Approved: plan.ApprovedBy, Reasons: plan.Loosening}, nil
}

// ownerPolicySource adapts *store.Store to access.PolicySource.
type ownerPolicySource struct{ store *store.Store }

func (s *ownerPolicySource) GetPermissionPolicy(ctx context.Context, tenantID uuid.UUID, kind string, subject access.PolicySubject) (access.PermissionPolicy, bool, error) {
	if s == nil || s.store == nil {
		return access.PermissionPolicy{}, false, nil
	}
	record, found, err := s.store.GetPermissionPolicy(ctx, tenantID, kind, subject.Kind, subject.ID)
	if err != nil || !found {
		return access.PermissionPolicy{}, found, err
	}
	return access.PermissionPolicy{
		ID: record.ID, TenantID: record.TenantID, Kind: record.Kind,
		Subject: access.PolicySubject{Kind: record.SubjectKind, ID: record.SubjectID},
		Default: record.Policy.Default, Rules: append([]execpolicy.Rule(nil), record.Policy.Rules...),
		Revision: record.Revision, CreatedBy: record.CreatedBy, UpdatedBy: record.UpdatedBy,
		UpdatedReason: record.UpdatedReason, CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}, true, nil
}

func (b *ownerToolBackend) captainModelViews() *captain.Catalog {
	if b == nil {
		return nil
	}
	b.mu.RLock()
	source := b.modelViews
	b.mu.RUnlock()
	if source == nil {
		return nil
	}
	views := source()
	if views == nil {
		views = []modelcfg.ModelView{}
	}
	return &captain.Catalog{Views: views}
}

func (b *ownerToolBackend) servedTools() ([]string, bool) {
	if b == nil {
		return nil, false
	}
	b.mu.RLock()
	source := b.servedSource
	frozen := append([]string(nil), b.served...)
	hasFrozen := b.served != nil
	b.mu.RUnlock()
	if source != nil {
		names := source()
		if names == nil {
			// nil is "assembly unavailable", distinct from an empty served set.
			return nil, false
		}
		return normalizeOwnerBotTools(names), true
	}
	if !hasFrozen {
		return nil, false
	}
	return frozen, true
}

func (b *ownerToolBackend) Invoke(ctx context.Context, action string, args json.RawMessage) (agentcore.AgentToolResult, error) {
	if b == nil || b.store == nil || b.bridge == nil {
		return ownerRefusal(toolsurface.CodeNotWired,
			"the owner tool backend is not configured", nil)
	}
	scope, ok := agentcore.ToolRunScopeFromContext(ctx)
	if !ok {
		return ownerRefusal(toolsurface.CodeRunScopeMissing,
			"the owner tool needs the run's tenant and session scope", nil)
	}
	tenantID, err := uuid.Parse(strings.TrimSpace(scope.TenantID))
	if err != nil {
		return ownerRefusal(toolsurface.CodeRunScopeMissing,
			"the run scope has an invalid tenant id", nil)
	}
	sessionID, err := uuid.Parse(strings.TrimSpace(scope.SessionID))
	if err != nil {
		return ownerRefusal(toolsurface.CodeRunScopeMissing,
			"the run scope has an invalid session id", nil)
	}
	principal, err := b.bridge.SessionPrincipal(ctx, tenantID, sessionID)
	if err != nil {
		if errors.Is(err, accesswire.ErrNoPrincipal) {
			return ownerRefusal(toolsurface.CodePermissionDenied,
				"the session has no live Bot principal: "+err.Error(), nil)
		}
		return ownerRefusal(toolsurface.CodeBackendFailed,
			"resolve the session principal: "+err.Error(), nil)
	}

	switch action {
	case toolsurface.ActionCreateBot:
		return b.createBot(ctx, tenantID, principal, args)
	case toolsurface.ActionUpdateBot:
		return b.updateBot(ctx, tenantID, principal, args)
	case toolsurface.ActionArchiveBot:
		return b.archiveBot(ctx, tenantID, principal, args)
	case toolsurface.ActionCreateTeam:
		return b.createTeam(ctx, tenantID, principal, args)
	case toolsurface.ActionUpdateTeam:
		return b.updateTeam(ctx, tenantID, principal, args)
	case toolsurface.ActionArchiveTeam:
		return b.archiveTeam(ctx, tenantID, principal, args)
	case toolsurface.ActionListBots:
		return b.listBots(ctx, tenantID, principal, args)
	case toolsurface.ActionListTeams:
		return b.listTeams(ctx, tenantID, principal, args)
	case toolsurface.ActionListPermissions:
		return b.listPermissions(ctx, principal, args)
	case toolsurface.ActionListSessions:
		return b.listSessions(ctx, tenantID, principal, args)
	case toolsurface.ActionConfigureCU:
		return b.configureCU(ctx, tenantID, principal, args)
	default:
		return ownerRefusal(toolsurface.CodeUnknownAction,
			fmt.Sprintf("unknown action %q", action),
			map[string]any{"availableActions": toolsurface.OwnerActions()})
	}
}

// authorizeTenant checks one tenant-scoped key against the session principal.
// It returns a ready model-facing refusal when denied.
func (b *ownerToolBackend) authorizeTenant(ctx context.Context, principal access.Principal, key string) (agentcore.AgentToolResult, bool) {
	return b.authorizeTenantWithContext(ctx, principal, key, map[string]any{"permission": key})
}

// authorizeTenantWithContext is authorizeTenant plus call-site context (for
// example the target botId) so the refusal hint can name the exact repair.
func (b *ownerToolBackend) authorizeTenantWithContext(ctx context.Context, principal access.Principal, key string, extra map[string]any) (agentcore.AgentToolResult, bool) {
	decision, err := b.bridge.Authorize(ctx, principal, key, access.Resource{TenantID: principal.TenantID})
	if err != nil {
		return ownerRefusalResult(toolsurface.CodeBackendFailed,
			"authorization failed: "+err.Error(), extra), false
	}
	if decision.Denied() {
		deniedExtra := make(map[string]any, len(extra)+1)
		for name, value := range extra {
			deniedExtra[name] = value
		}
		deniedExtra["permission"] = key
		deniedExtra["reason"] = string(decision.Reason)
		return ownerRefusalResult(toolsurface.CodePermissionDenied,
			fmt.Sprintf("the caller lacks %s", key), deniedExtra), false
	}
	return agentcore.AgentToolResult{}, true
}

type ownerCreateBotInput struct {
	Name        string                    `json:"name"`
	Instruction string                    `json:"instruction"`
	BotID       string                    `json:"botId"`
	ModelKind   string                    `json:"modelKind"`
	ProviderID  string                    `json:"providerId"`
	ModelID     string                    `json:"modelId"`
	Permissions *[]string                 `json:"permissions"`
	Tools       *[]string                 `json:"tools"`
	HostExec    *ownerHostExecPolicyInput `json:"hostExec"`
}

func (b *ownerToolBackend) createBot(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	// Creating the chain writes an account, Role, Profile, Bot and grants. The
	// strongest key is account.permission.grant; bot.create alone only lets a
	// caller attach an existing Profile to a Bot and must not mint a new
	// permission subject.
	for _, key := range []string{
		access.KeyAccountManage,
		access.KeyAccountPermissionGrant,
		access.KeyBotCreate,
		access.KeyRoleManage,
		access.KeyProfileManage,
	} {
		if result, allowed := b.authorizeTenant(ctx, principal, key); !allowed {
			return result, nil
		}
	}

	var input ownerCreateBotInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "name is required", nil)
	}
	botID := strings.TrimSpace(input.BotID)
	if botID == "" {
		botID = botteam.GenerateBotID()
	}

	model, refusal := b.resolveBotModel(ctx, tenantID, principal, input)
	if refusal != nil {
		return *refusal, nil
	}
	tools, refusal := b.resolveBotTools(input.Tools)
	if refusal != nil {
		return *refusal, nil
	}
	grants, refusal := b.resolveHarnessGrants(ctx, principal, input.Permissions, tools)
	if refusal != nil {
		return *refusal, nil
	}
	permissions := grantKeys(grants)

	instruction := strings.TrimSpace(input.Instruction)
	if instruction == "" {
		instruction = fmt.Sprintf("You are %s, a Bot in this tenant. Follow the tenant owner's instructions and stay within your permission grants.", name)
	}
	modelKind := strings.TrimSpace(input.ModelKind)
	if modelKind == "" {
		modelKind = string(botteam.ModelKindText)
	}

	// Validate before the first write. ProfileID is a placeholder here; the
	// real one is assigned by CreateProfile.
	domain := botteam.Bot{
		ID: botID, Name: name, ProfileID: uuid.New(),
		ModelKind: botteam.ModelKind(modelKind), DefaultModel: model,
		Harness: botteam.Harness{
			Tools: tools,
			Context: botteam.HarnessContext{
				Instruction: instruction,
				Permissions: permissions,
			},
		},
	}
	if err := domain.Validate(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "invalid bot: "+err.Error(),
			map[string]any{"botId": botID})
	}
	// The same tool↔permission coherence rule the HTTP POST/PATCH surface uses:
	// a declared tool whose required key the Harness does not hold would be
	// visible but never invocable.
	if err := domain.ValidateHarnessCoherence(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "incoherent bot harness: "+err.Error(),
			ownerHarnessFeedbackExtra(domain.Harness, botID))
	}
	normalized := domain.Normalized()
	// Fail before the first write on the common duplicate cases; the store's
	// unique constraints remain the race-proof backstop.
	if _, err := b.store.GetBot(ctx, tenantID, botID); err == nil {
		return ownerRefusal(toolsurface.CodeConflict,
			fmt.Sprintf("bot %q already exists", botID), map[string]any{"botId": botID})
	} else if !errors.Is(err, store.ErrNotFound) {
		return ownerStoreResult("read existing bot", err)
	}
	username := "bot-" + botID
	if _, err := b.store.GetAccountByUsername(ctx, tenantID, username); err == nil {
		return ownerRefusal(toolsurface.CodeConflict,
			fmt.Sprintf("account username %q already exists", username), map[string]any{"username": username})
	} else if !errors.Is(err, store.ErrNotFound) {
		return ownerStoreResult("read existing account", err)
	}

	// Re-read the caller's authority immediately before the first write. The
	// resolution above is not a lock: a revocation in between must refuse, not
	// persist. The hook is a test seam for exactly that window.
	if hook := b.beforeGrantWrite; hook != nil {
		hook()
	}
	if result, allowed := b.recheckCreateBotAuthority(ctx, principal, grants); !allowed {
		return result, nil
	}

	// Optional bot-scope hostExec policy is validated, authorized and
	// consent-resolved BEFORE the first identity write: a refusal (missing key,
	// invalid document, escalation, pending/denied consent) leaves no account,
	// role, profile or archived bot behind, so retrying the same botId works.
	hostExecPlan, hostExecRefusal := b.prepareHostExecPolicy(ctx, tenantID, sessionIDFromContext(ctx), principal, botID, input.HostExec, false)
	if hostExecRefusal != nil {
		return *hostExecRefusal, nil
	}

	accountID := uuid.New()
	account, err := b.store.CreateAccountAudited(ctx, store.AccountRecord{
		TenantID: tenantID, ID: accountID, Username: username,
		DisplayName: name, Kind: "bot",
	}, principal.AccountID)
	if err != nil {
		return ownerStoreResult("create bot account", err)
	}
	role, err := b.store.CreateRole(ctx, store.RoleRecord{
		TenantID: tenantID, ID: uuid.New(), Name: ownerRoleNameFor(name, botID),
		Instruction: instruction,
	})
	if err != nil {
		return ownerStoreResult("create bot role", err)
	}
	profile, err := b.store.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenantID, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		return ownerStoreResult("create bot profile", err)
	}

	modelJSON, err := json.Marshal(model)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode default model: "+err.Error(), nil)
	}
	harnessJSON, err := json.Marshal(normalized.Harness)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode harness: "+err.Error(), nil)
	}
	created, err := b.store.CreateBotWithOwner(ctx, store.BotRecord{
		TenantID: tenantID, ID: botID, Name: normalized.Name, ProfileID: profile.ID,
		ModelKind: string(normalized.ModelKind), DefaultModel: modelJSON, Harness: harnessJSON,
	}, account.ID, principal.AccountID)
	if err != nil {
		return ownerStoreResult("create bot", err)
	}
	// Commit the prepared bot-scope hostExec policy (omitted input = no row).
	hostExec, hostExecRefusal := b.commitHostExecPolicy(ctx, tenantID, created.ID, hostExecPlan)
	if hostExecRefusal != nil {
		return *hostExecRefusal, nil
	}
	// The creating account becomes an owner of the new Bot in addition to the
	// Bot's own independent account. Without this tuple the Owner Bot would be
	// unable to invoke or manage the Bot it just created: a tenant-scope grant
	// extends how far a relation reaches, but never substitutes for one.
	if principal.AccountID != account.ID {
		if _, err := b.store.PutResourceRelation(ctx, store.ResourceRelation{
			TenantID: tenantID, ResourceType: "bot", ResourceID: created.ID,
			Relation: store.RelationOwner, SubjectType: store.RelationSubjectAccount,
			SubjectID: principal.AccountID.String(), CreatedBy: principal.AccountID,
		}); err != nil {
			return ownerStoreResult("relate creator to bot", err)
		}
		if err := b.bridge.AuditRelation(ctx, tenantID, principal.AccountID, "create", "bot", created.ID,
			store.RelationOwner, store.RelationSubjectAccount, principal.AccountID.String()); err != nil {
			b.log.Warn("owner tool: creator relation audit failed", "bot", created.ID, "err", err)
		}
	}
	// The account chain is several calls: re-read the caller's authority once
	// more immediately before the grant write. A refusal archives the Bot so the
	// chain does not leave a deny-all identity behind.
	if result, allowed := b.recheckCreateBotAuthority(ctx, principal, grants); !allowed {
		if archiveErr := b.store.ArchiveBot(ctx, tenantID, created.ID); archiveErr != nil {
			b.log.Warn("owner tool: archive bot after refused grant write", "bot", created.ID, "err", archiveErr)
		}
		return result, nil
	}
	if err := b.store.CreateAccountGrants(ctx, tenantID, account.ID, storeGrantSpecs(grants), principal.AccountID); err != nil {
		// An account and Bot without their requested grants is exactly the
		// deny-all shape this change exists to prevent. Archive the Bot so the
		// failed create does not leave a usable-looking identity behind.
		if archiveErr := b.store.ArchiveBot(ctx, tenantID, created.ID); archiveErr != nil {
			b.log.Warn("owner tool: archive bot after failed grant write", "bot", created.ID, "err", archiveErr)
		}
		return ownerStoreResult("grant bot permissions", err)
	}
	for _, grant := range grants {
		if err := b.bridge.AuditGrant(ctx, tenantID, principal.AccountID, account.ID,
			"grant", "owner_tool", grant.Key, string(grant.Scope), "ok",
			map[string]any{"bot_id": created.ID, "source": "owner_tool"}); err != nil {
			b.log.Warn("owner tool: grant audit failed", "bot", created.ID, "key", grant.Key, "err", err)
		}
	}
	b.auditBotCreated(ctx, principal, created, account.ID)
	b.log.Info("owner tool created bot", "bot", created.ID, "account", account.ID.String(),
		"actor_bot", principal.BotID, "permissions", len(permissions), "tools", len(tools))

	// Success state: the model must be able to confirm the effective tools and
	// permissions without another read. The re-read is feedback only; a failure
	// to read authority never turns a successful create into an error.
	stateRecord := created
	stateRecord.Harness = harnessJSON
	effective, effectiveErr := b.effectiveBotPermissions(ctx, tenantID, stateRecord)
	stateValues := map[string]any{
		"botId": created.ID, "name": created.Name,
		"modelKind": string(normalized.ModelKind),
		"tools":     tools, "permissions": permissions,
		"permissionsAvailable": effectiveErr == nil,
	}
	if effectiveErr != nil {
		b.log.Warn("owner tool: created bot effective permissions unavailable", "bot", created.ID, "err", effectiveErr)
		stateValues["effectivePermissions"] = nil
	} else {
		stateValues["effectivePermissions"] = effective
	}
	botView := map[string]any{
		"botId": created.ID, "name": created.Name,
		"profileId": created.ProfileID.String(), "accountId": account.ID.String(),
		"roleId": role.ID.String(), "modelKind": string(normalized.ModelKind),
		"defaultModel": model,
		"permissions":  permissions,
		"tools":        tools,
	}
	if hostExec != nil {
		stateValues["hostExec"] = b.hostExecState(hostExec)
		botView["hostExec"] = b.hostExecState(hostExec)
	}

	return ownerJSONResult(map[string]any{
		"bot": botView,
	}, ownerSuccessFeedback(
		fmt.Sprintf("Created bot %q. It is ready to invoke; update_bot changes it in place and archive_bot retires it.", created.ID),
		[]string{"bot.created"}, stateValues))
}

func (b *ownerToolBackend) resolveBotModel(ctx context.Context, tenantID uuid.UUID, principal access.Principal, input ownerCreateBotInput) (botteam.ModelRef, *agentcore.AgentToolResult) {
	providerID := strings.TrimSpace(input.ProviderID)
	modelID := strings.TrimSpace(input.ModelID)
	if providerID != "" || modelID != "" {
		model := botteam.ModelRef{ProviderID: providerID, ModelID: modelID}
		if !model.Complete() {
			return botteam.ModelRef{}, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
				"providerId and modelId must be supplied together", nil)
		}
		return model, nil
	}
	if principal.BotID == "" {
		return botteam.ModelRef{}, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
			"providerId and modelId are required when the caller is not a Bot session", nil)
	}
	caller, err := b.store.GetBot(ctx, tenantID, principal.BotID)
	if err != nil {
		return botteam.ModelRef{}, ownerRefusalPtr(toolsurface.CodeBackendFailed,
			"read caller Bot default model: "+err.Error(), nil)
	}
	var model botteam.ModelRef
	if len(caller.DefaultModel) > 0 {
		if err := json.Unmarshal(caller.DefaultModel, &model); err != nil {
			return botteam.ModelRef{}, ownerRefusalPtr(toolsurface.CodeBackendFailed,
				"decode caller Bot default model: "+err.Error(), nil)
		}
	}
	if !model.Complete() {
		return botteam.ModelRef{}, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
			"the caller Bot has no complete default model; pass providerId and modelId", nil)
	}
	return model, nil
}

// resolveBotGrants enforces "a bot cannot grant more than it holds": every
// requested key must already be in the caller's effective grants, and the new
// grant uses that same scope. Omitted permissions produce no grants at all;
// this tool never copies a caller's authority implicitly.
func (b *ownerToolBackend) resolveBotGrants(ctx context.Context, principal access.Principal, requested *[]string) ([]access.Grant, *agentcore.AgentToolResult) {
	if requested == nil {
		return nil, nil
	}
	effective, err := b.bridge.Effective(ctx, principal)
	if err != nil {
		return nil, ownerRefusalPtr(toolsurface.CodeBackendFailed,
			"read caller effective grants: "+err.Error(), nil)
	}
	seen := make(map[string]bool, len(*requested))
	grants := make([]access.Grant, 0, len(*requested))
	for _, raw := range *requested {
		key := strings.TrimSpace(raw)
		if key == "" {
			return nil, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
				"permissions must not contain an empty key", nil)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := access.ValidateKey(key); err != nil {
			return nil, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
				"unknown permission key: "+err.Error(), map[string]any{"permission": key})
		}
		scope, held := effective.ScopeOf(key)
		if !held {
			return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
				fmt.Sprintf("cannot grant %s: the caller does not hold it", key),
				map[string]any{"permission": key})
		}
		// A Bot is tenant-bound. Even when a deployment super admin calls this
		// tool (effective scope all), the new Bot must never receive
		// cross-tenant authority.
		if scope == access.ScopeAll {
			scope = access.ScopeTenant
		}
		spec, _ := access.Lookup(key)
		if !spec.AllowsScope(scope) {
			return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
				fmt.Sprintf("cannot grant %s at scope %s", key, scope),
				map[string]any{"permission": key})
		}
		grants = append(grants, access.Grant{Key: key, Scope: scope})
	}
	if len(grants) > 0 {
		if err := b.bridge.CanGrant(ctx, principal, grants); err != nil {
			return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
				"cannot grant the requested permissions: "+err.Error(), nil)
		}
	}
	return grants, nil
}

// authorizeBotResource checks one bot/team resource key against the caller.
// It returns a ready model-facing refusal when denied.
func (b *ownerToolBackend) authorizeBotResource(ctx context.Context, principal access.Principal, key, resourceType, resourceID string) (agentcore.AgentToolResult, bool) {
	decision, err := b.bridge.Authorize(ctx, principal, key, access.Resource{
		TenantID: principal.TenantID, Type: resourceType, ID: resourceID,
	})
	if err != nil {
		extra := map[string]any{"permission": key}
		if resourceType == "bot" {
			extra["botId"] = resourceID
		}
		if resourceType == "team_bot" {
			extra["teamBotId"] = resourceID
		}
		return ownerRefusalResult(toolsurface.CodeBackendFailed, "authorization failed: "+err.Error(), extra), false
	}
	if decision.Denied() {
		extra := map[string]any{"permission": key, "reason": string(decision.Reason)}
		if resourceType == "bot" {
			extra["botId"] = resourceID
		}
		if resourceType == "team_bot" {
			extra["teamBotId"] = resourceID
		}
		return ownerRefusalResult(toolsurface.CodePermissionDenied,
			fmt.Sprintf("the caller lacks %s on %s %q", key, resourceType, resourceID), extra), false
	}
	return agentcore.AgentToolResult{}, true
}

func grantKeys(grants []access.Grant) []string {
	out := make([]string, 0, len(grants))
	for _, grant := range grants {
		out = append(out, grant.Key)
	}
	sort.Strings(out)
	return out
}

// resolveHarnessGrants turns a create/update request's permission intent into
// grants (T3). The three cases are deliberate:
//
//   - omitted permissions + non-empty tools: derive the keys every declared
//     builtin tool needs (aggregate tools expand to all their action keys),
//     require the caller to hold each one, and grant it at the caller's own
//     scope. A tool outside the builtin catalog (media/plugin/owner) has no
//     derivable key: the request is refused and must pass permissions
//     explicitly, because silently deriving nothing would create a deny-all
//     Bot.
//   - explicit empty permissions + non-empty tools: refuse with
//     invalid_arguments naming the keys, because the Bot would be unable to use
//     any declared tool.
//   - explicit permissions: the normal "grant ⊆ own, scope clamp all→tenant"
//     path.
func (b *ownerToolBackend) resolveHarnessGrants(ctx context.Context, principal access.Principal, requested *[]string, tools []string) ([]access.Grant, *agentcore.AgentToolResult) {
	if requested == nil {
		if len(tools) == 0 {
			return nil, nil
		}
		for _, tool := range tools {
			if len(botteam.ToolRequiredKeys(tool)) == 0 {
				return nil, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
					fmt.Sprintf("tool %q is outside the builtin permission catalog, so its key cannot be derived; pass permissions explicitly with the key this tool needs, or drop the tool", tool),
					map[string]any{"tool": tool})
			}
		}
		derived := botteam.ToolPermissionKeys(tools)
		effective, err := b.bridge.Effective(ctx, principal)
		if err != nil {
			return nil, ownerRefusalPtr(toolsurface.CodeBackendFailed,
				"read caller effective grants: "+err.Error(), nil)
		}
		grants := make([]access.Grant, 0, len(derived))
		for _, key := range derived {
			scope, held := effective.ScopeOf(key)
			if !held {
				return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
					fmt.Sprintf("cannot derive %s for the declared tools: the caller does not hold it", key),
					map[string]any{"permission": key})
			}
			if scope == access.ScopeAll {
				scope = access.ScopeTenant
			}
			spec, _ := access.Lookup(key)
			if !spec.AllowsScope(scope) {
				return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
					fmt.Sprintf("cannot grant %s at scope %s", key, scope),
					map[string]any{"permission": key})
			}
			grants = append(grants, access.Grant{Key: key, Scope: scope})
		}
		if len(grants) > 0 {
			if err := b.bridge.CanGrant(ctx, principal, grants); err != nil {
				return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
					"cannot grant the derived permissions: "+err.Error(), nil)
			}
		}
		return grants, nil
	}
	if len(*requested) == 0 && len(tools) > 0 {
		keys := botteam.ToolPermissionKeys(tools)
		if len(keys) == 0 {
			return nil, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
				fmt.Sprintf("permissions is empty but tools %s are declared; none of them has a derivable builtin key, so pass the exact permissions these tools need, or drop the tools",
					strings.Join(tools, ", ")),
				map[string]any{"tools": tools})
		}
		return nil, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
			fmt.Sprintf("permissions is empty but tools %s are declared; the Bot would be unable to use any declared tool. Pass permissions including %s, or drop the tools",
				strings.Join(tools, ", "), strings.Join(keys, ", ")),
			map[string]any{"permissions": keys, "tools": tools})
	}
	return b.resolveBotGrants(ctx, principal, requested)
}

// botHarness decodes a stored Bot's Harness; an unreadable document is an
// empty environment (the same fail-closed shape the runtime uses).
func botHarness(record store.BotRecord) botteam.Harness {
	var harness botteam.Harness
	if len(record.Harness) > 0 {
		_ = json.Unmarshal(record.Harness, &harness)
	}
	return harness
}

// botDomainOfRecord maps the facts the captain policy reads. The default
// reasoning and default model are the only fields it looks at; a malformed
// document is left for the policy to refuse (incomplete model) instead of being
// guessed.
func botDomainOfRecord(record store.BotRecord) botteam.Bot {
	bot := botteam.Bot{
		ID: record.ID, Name: record.Name, ProfileID: record.ProfileID,
		ModelKind:        botteam.ModelKind(record.ModelKind),
		DefaultReasoning: botteam.ReasoningLevel(record.DefaultReasoning),
	}
	if len(record.DefaultModel) > 0 {
		_ = json.Unmarshal(record.DefaultModel, &bot.DefaultModel)
	}
	return bot.Normalized()
}

// validateCaptainSeat applies the no-thinking default and the shared captain
// policy, returning the same structured owner refusal the rest of the preflight
// uses. The message carries the seat and Bot id.
func (b *ownerToolBackend) validateCaptainSeat(record store.BotRecord, seat botteam.RosterEntry) *agentcore.AgentToolResult {
	bot := captain.ApplyDefaults(botDomainOfRecord(record))
	if err := captain.Validate(bot, b.captainModelViews()); err != nil {
		return ownerRefusalPtr(toolsurface.CodeInvalidArguments,
			fmt.Sprintf("invalid team captain seat %q: %v", seat.BotID, err),
			map[string]any{"botId": seat.BotID, "role": string(seat.Role)})
	}
	return nil
}

// effectiveBotPermissions is the Bot's effective narrowing: its account grants
// ∩ its Harness permissions. It returns an error when the authority source
// cannot be read: callers must not substitute the Harness list, because an
// invented effective set can claim a permission that was revoked.
func (b *ownerToolBackend) effectiveBotPermissions(ctx context.Context, tenantID uuid.UUID, record store.BotRecord) ([]string, error) {
	harness := botHarness(record)
	profile, err := b.store.GetProfile(ctx, tenantID, record.ProfileID)
	if err != nil {
		return nil, fmt.Errorf("read bot profile: %w", err)
	}
	principal := access.Principal{
		TenantID: tenantID, AccountID: profile.AccountID, BotID: record.ID,
		HarnessPermissions: harness.Context.Permissions,
	}
	source := b.bridge.Effective
	if b.effectiveGrants != nil {
		source = b.effectiveGrants
	}
	grants, err := source(ctx, principal)
	if err != nil {
		return nil, fmt.Errorf("read effective grants: %w", err)
	}
	return grants.Keys(), nil
}

func (b *ownerToolBackend) resolveBotTools(requested *[]string) ([]string, *agentcore.AgentToolResult) {
	servedNames, available := b.servedTools()
	if !available {
		return nil, ownerRefusalPtr(toolsurface.CodeBackendFailed,
			"the tool registry is not available; retry after the assembly reloads", nil)
	}
	served := make(map[string]bool, len(servedNames))
	for _, name := range servedNames {
		served[name] = true
	}
	seen := make(map[string]bool)
	out := make([]string, 0)
	appendTool := func(name string) *agentcore.AgentToolResult {
		if seen[name] {
			return nil
		}
		seen[name] = true
		if !served[name] {
			return ownerRefusalPtr(toolsurface.CodeInvalidArguments,
				fmt.Sprintf("tool %q is not served by this deployment", name), nil)
		}
		out = append(out, name)
		return nil
	}
	if requested == nil {
		// A tenant's tools.allow may filter the builtin registry. Omitting tools
		// means "give the new Bot the builtins this deployment actually serves",
		// not "fail because one builtin is filtered out".
		for _, name := range toolsurface.BuiltinNames() {
			if served[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	} else {
		for _, raw := range *requested {
			name := strings.TrimSpace(raw)
			if name == "" {
				return nil, ownerRefusalPtr(toolsurface.CodeInvalidArguments,
					"tools must not contain an empty name", nil)
			}
			if refusal := appendTool(name); refusal != nil {
				return nil, refusal
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

type ownerCreateTeamInput struct {
	Name      string                 `json:"name"`
	Mission   string                 `json:"mission"`
	Roster    *[]botteam.RosterEntry `json:"roster"`
	TeamBotID string                 `json:"teamBotId"`
}

func (b *ownerToolBackend) createTeam(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	// A new TeamBot has no relation yet, so the key-level check is the
	// authority here (the same shape as the HTTP create route). The toolauth
	// seam already gated team_bot.manage; this is the direct-call defense.
	effective, err := b.bridge.Effective(ctx, principal)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "read caller effective grants: "+err.Error(), nil)
	}
	if _, held := effective.ScopeOf(access.KeyTeamBotManage); !held {
		return ownerRefusal(toolsurface.CodePermissionDenied,
			"the caller lacks team_bot.manage", map[string]any{"permission": access.KeyTeamBotManage})
	}
	var input ownerCreateTeamInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "name is required", nil)
	}
	teamID := strings.TrimSpace(input.TeamBotID)
	if teamID == "" {
		teamID = botteam.GenerateTeamBotID()
	}
	roster := []botteam.RosterEntry(nil)
	if input.Roster != nil {
		roster = append(roster, (*input.Roster)...)
	}
	if len(roster) == 0 {
		if principal.BotID == "" {
			return ownerRefusal(toolsurface.CodeInvalidArguments,
				"a roster is required when the caller is not a Bot session", nil)
		}
		roster = []botteam.RosterEntry{{BotID: principal.BotID, Role: botteam.RosterRoleCaptain}}
	}
	for index, seat := range roster {
		roster[index].BotID = strings.TrimSpace(seat.BotID)
		roster[index].Role = botteam.RosterRole(strings.TrimSpace(string(seat.Role)))
	}
	// Shape validation comes first: an empty member id, duplicate seat, missing
	// mission or bad handle is invalid_arguments, not a permission denial. Only
	// then do we authorize/read each referenced Bot.
	team := botteam.NewTeamBot(teamID, name, input.Mission)
	team.Roster = roster
	team.Seal()
	if err := team.Validate(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "invalid team bot: "+err.Error(),
			map[string]any{"teamBotId": teamID})
	}
	// A create always judges the captain: this is the configuration moment.
	diagnostics, refusal := b.preflightRoster(ctx, tenantID, principal, team.Roster, true)
	if refusal != nil {
		return *refusal, nil
	}
	rosterJSON, err := json.Marshal(team.Roster)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode roster: "+err.Error(), nil)
	}
	created, err := b.store.CreateTeamBotWithOwner(ctx, store.TeamBotRecord{
		TenantID: tenantID, ID: team.ID, Name: team.Name, Mission: team.Mission,
		Roster: rosterJSON, Revision: int64(team.Revision()), ContentHash: team.Hash(),
	}, principal.AccountID, principal.AccountID)
	if err != nil {
		return ownerStoreResultExtra("create team bot", err, map[string]any{"teamBotId": teamID})
	}
	if err := b.bridge.AuditRelation(ctx, tenantID, principal.AccountID, "create", "team_bot", created.ID,
		store.RelationOwner, store.RelationSubjectAccount, principal.AccountID.String()); err != nil {
		b.log.Warn("owner tool: team relation audit failed", "team_bot", created.ID, "err", err)
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "team_bot.create", map[string]any{
			"team_bot_id": created.ID, "source": "owner_tool",
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "team_bot", created.ID, "err", err)
		}
	}
	b.log.Info("owner tool created team bot", "team_bot", created.ID, "actor_bot", principal.BotID,
		"seats", len(roster))
	return ownerJSONResult(map[string]any{
		"teamBot": map[string]any{
			"teamBotId": created.ID, "name": created.Name, "mission": created.Mission,
			"roster": created.Roster, "revision": created.Revision,
			"members": diagnostics,
		},
	}, ownerSuccessFeedback(
		fmt.Sprintf("Created team %q at revision %d; update_team re-seals it and archive_team retires it.",
			created.ID, created.Revision),
		[]string{"team.created"},
		map[string]any{
			"teamBotId": created.ID, "name": created.Name, "mission": created.Mission,
			"roster": team.Roster, "revision": created.Revision, "members": diagnostics,
		}))
}

type ownerUpdateTeamInput struct {
	TeamBotID        string                 `json:"teamBotId"`
	Name             string                 `json:"name"`
	Mission          string                 `json:"mission"`
	Roster           *[]botteam.RosterEntry `json:"roster"`
	ExpectedRevision *int64                 `json:"expectedRevision"`
}

// updateTeam re-seals a TeamBot, preserving the revision/content-hash CAS the
// create path uses. Only the fields present in the request change; an omitted
// roster or mission keeps the stored value.
func (b *ownerToolBackend) updateTeam(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	teamBotID := ""
	var probe struct {
		TeamBotID string `json:"teamBotId"`
	}
	if err := json.Unmarshal(raw, &probe); err == nil {
		teamBotID = strings.TrimSpace(probe.TeamBotID)
	}
	if teamBotID == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "teamBotId is required", nil)
	}
	if result, allowed := b.authorizeBotResource(ctx, principal, access.KeyTeamBotManage, "team_bot", teamBotID); !allowed {
		return result, nil
	}
	var input ownerUpdateTeamInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	current, err := b.store.GetTeamBot(ctx, tenantID, teamBotID)
	if err != nil {
		return ownerStoreResultExtra("read team bot", err, map[string]any{"teamBotId": teamBotID})
	}
	if current.Archived {
		return ownerRefusal(toolsurface.CodeConflict,
			fmt.Sprintf("team bot %q is archived", teamBotID), map[string]any{"teamBotId": teamBotID})
	}
	var stored []botteam.RosterEntry
	if err := json.Unmarshal(current.Roster, &stored); err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "decode stored roster: "+err.Error(), nil)
	}
	name := current.Name
	if trimmed := strings.TrimSpace(input.Name); trimmed != "" {
		name = trimmed
	}
	mission := current.Mission
	if trimmed := strings.TrimSpace(input.Mission); trimmed != "" {
		mission = trimmed
	}
	roster := stored
	if input.Roster != nil {
		roster = append([]botteam.RosterEntry(nil), (*input.Roster)...)
	}
	for index, seat := range roster {
		roster[index].BotID = strings.TrimSpace(seat.BotID)
		roster[index].Role = botteam.RosterRole(strings.TrimSpace(string(seat.Role)))
	}
	// Reconstruct the stored TeamBot from its persisted revision/hash so the
	// next Seal advances the revision strictly (create rev=1 -> update rev=2).
	// The decoder treats revision+hash as claims Validate checks against the
	// stored content, so a hand-edited row cannot pass as sealed.
	var team botteam.TeamBot
	storedWire, err := json.Marshal(map[string]any{
		"teamBotId": current.ID, "name": current.Name, "mission": current.Mission,
		"roster": stored, "revision": current.Revision, "hash": current.ContentHash,
	})
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode stored team bot: "+err.Error(), nil)
	}
	if err := json.Unmarshal(storedWire, &team); err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "decode stored team bot: "+err.Error(), nil)
	}
	if err := team.Validate(); err != nil {
		return ownerRefusal(toolsurface.CodeConflict,
			"stored team bot is sealed inconsistently: "+err.Error(), map[string]any{"teamBotId": teamBotID})
	}
	team.Name = name
	team.Mission = mission
	team.Roster = roster
	team.Seal()
	if err := team.Validate(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "invalid team bot: "+err.Error(),
			map[string]any{"teamBotId": teamBotID})
	}
	// P2-3: only a roster change re-judges the captain; a rename/mission update
	// must not fail on a model disabled after the roster was written. Start is
	// the final defense.
	diagnostics, refusal := b.preflightRoster(ctx, tenantID, principal, team.Roster, input.Roster != nil)
	if refusal != nil {
		return *refusal, nil
	}
	expected := current.Revision
	if input.ExpectedRevision != nil {
		expected = *input.ExpectedRevision
	}
	rosterJSON, err := json.Marshal(team.Roster)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode roster: "+err.Error(), nil)
	}
	updated, err := b.store.UpdateTeamBot(ctx, store.TeamBotRecord{
		TenantID: tenantID, ID: teamBotID, Name: team.Name, Mission: team.Mission,
		Roster: rosterJSON, Revision: int64(team.Revision()), ContentHash: team.Hash(),
	}, expected)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return ownerRefusal(toolsurface.CodeConflict,
				fmt.Sprintf("team bot %q revision moved (expected %d); re-read and retry", teamBotID, expected),
				map[string]any{"teamBotId": teamBotID, "expectedRevision": expected})
		}
		return ownerStoreResultExtra("update team bot", err, map[string]any{"teamBotId": teamBotID})
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "team_bot.update", map[string]any{
			"team_bot_id": updated.ID, "source": "owner_tool", "revision": updated.Revision,
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "team_bot", updated.ID, "err", err)
		}
	}
	changed := make([]string, 0, 4)
	if name != current.Name {
		changed = append(changed, "name")
	}
	if mission != current.Mission {
		changed = append(changed, "mission")
	}
	if input.Roster != nil && !sameRoster(stored, roster) {
		changed = append(changed, "roster")
	}
	changed = append(changed, "revision")
	return ownerJSONResult(map[string]any{
		"teamBot": map[string]any{
			"teamBotId": updated.ID, "name": updated.Name, "mission": updated.Mission,
			"roster": updated.Roster, "revision": updated.Revision,
			"members": diagnostics,
		},
	}, ownerSuccessFeedback(
		fmt.Sprintf("Re-sealed team %q at revision %d.", updated.ID, updated.Revision),
		changed,
		map[string]any{
			"teamBotId": updated.ID, "name": updated.Name, "mission": updated.Mission,
			"roster": team.Roster, "revision": updated.Revision, "members": diagnostics,
		}))
}

func (b *ownerToolBackend) archiveTeam(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	var input struct {
		TeamBotID string `json:"teamBotId"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	teamBotID := strings.TrimSpace(input.TeamBotID)
	if teamBotID == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "teamBotId is required", nil)
	}
	if result, allowed := b.authorizeBotResource(ctx, principal, access.KeyTeamBotManage, "team_bot", teamBotID); !allowed {
		return result, nil
	}
	if _, err := b.store.GetTeamBot(ctx, tenantID, teamBotID); err != nil {
		return ownerStoreResultExtra("read team bot", err, map[string]any{"teamBotId": teamBotID})
	}
	if err := b.store.ArchiveTeamBot(ctx, tenantID, teamBotID); err != nil {
		return ownerStoreResult("archive team bot", err)
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "team_bot.archive", map[string]any{
			"team_bot_id": teamBotID, "source": "owner_tool",
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "team_bot", teamBotID, "err", err)
		}
	}
	b.log.Info("owner tool archived team bot", "team_bot", teamBotID, "actor_bot", principal.BotID)
	return ownerJSONResult(map[string]any{"teamBotId": teamBotID, "archived": true},
		ownerSuccessFeedback(
			fmt.Sprintf("Archived team %q; archive is one-way. create_team with a new teamBotId is the replacement path.", teamBotID),
			[]string{"archived"},
			map[string]any{"teamBotId": teamBotID, "archived": true}))
}

// teamMemberDiagnostic is the per-member preflight answer (T5): which declared
// tools the member can actually invoke, and which it cannot. MissingPermissions
// is additive feedback (issue #158): the all-unusable refusal names the keys
// each member needs, not just the unusable tool ids.
type teamMemberDiagnostic struct {
	BotID              string   `json:"botId"`
	EffectiveTools     []string `json:"effectiveTools"`
	UnusableTools      []string `json:"unusableTools"`
	MissingPermissions []string `json:"missingPermissions,omitempty"`
}

// preflightRoster authorizes every seat, refuses an archived member, and
// reports per-member tool usability. If every member is unusable the roster is
// refused outright, so a team cannot be sealed around members that can do
// nothing. checkCaptain judges the roster's first (active) captain against the
// shared captain policy; a later captain seat is an ordinary member tool.
func (b *ownerToolBackend) preflightRoster(ctx context.Context, tenantID uuid.UUID, principal access.Principal, roster []botteam.RosterEntry, checkCaptain bool) ([]teamMemberDiagnostic, *agentcore.AgentToolResult) {
	diagnostics := make([]teamMemberDiagnostic, 0, len(roster))
	usable := 0
	captainChecked := false
	for _, seat := range roster {
		decision, err := b.bridge.Authorize(ctx, principal, access.KeyBotInvoke, access.Resource{
			TenantID: tenantID, Type: "bot", ID: seat.BotID,
		})
		if err != nil {
			refusal := ownerRefusalPtr(toolsurface.CodeBackendFailed,
				"authorize roster member: "+err.Error(), map[string]any{"botId": seat.BotID})
			return nil, refusal
		}
		if decision.Denied() {
			refusal := ownerRefusalPtr(toolsurface.CodePermissionDenied,
				fmt.Sprintf("cannot invoke roster member %q", seat.BotID),
				map[string]any{
					"botId": seat.BotID, "permission": access.KeyBotInvoke,
					"reason": string(decision.Reason),
				})
			return nil, refusal
		}
		member, err := b.store.GetBot(ctx, tenantID, seat.BotID)
		if err != nil {
			result, _ := ownerStoreResultExtra("read roster member", err, map[string]any{"botId": seat.BotID})
			return nil, &result
		}
		if member.Archived {
			refusal := ownerRefusalPtr(toolsurface.CodeConflict,
				fmt.Sprintf("roster member %q is archived", seat.BotID), map[string]any{"botId": seat.BotID})
			return nil, refusal
		}
		if checkCaptain && seat.Role == botteam.RosterRoleCaptain && !captainChecked {
			captainChecked = true
			if refusal := b.validateCaptainSeat(member, seat); refusal != nil {
				return nil, refusal
			}
		}
		harness := botHarness(member)
		// Effective usability is account grants ∩ Harness narrowing, not the
		// Harness list alone: a key can be declared but revoked at the account.
		// An unreadable authority source fails the preflight closed; guessing
		// the Harness list could seat a member whose grants no longer exist.
		permissions, permErr := b.effectiveBotPermissions(ctx, tenantID, member)
		if permErr != nil {
			refusal := ownerRefusalPtr(toolsurface.CodeBackendFailed,
				fmt.Sprintf("cannot verify roster member %q permissions: %v", seat.BotID, permErr),
				map[string]any{"botId": seat.BotID})
			return nil, refusal
		}
		unusable, missing, err := botteam.CheckToolPermissionCoherence(harness.Tools, permissions)
		if err != nil {
			refusal := ownerRefusalPtr(toolsurface.CodeBackendFailed,
				fmt.Sprintf("check roster member %q coherence: %v", seat.BotID, err),
				map[string]any{"botId": seat.BotID})
			return nil, refusal
		}
		unusableSet := make(map[string]bool, len(unusable))
		for _, tool := range unusable {
			unusableSet[tool] = true
		}
		effective := make([]string, 0, len(harness.Tools))
		for _, tool := range harness.Tools {
			if !unusableSet[tool] {
				effective = append(effective, tool)
			}
		}
		diagnostics = append(diagnostics, teamMemberDiagnostic{
			BotID: seat.BotID, EffectiveTools: effective, UnusableTools: unusable,
			MissingPermissions: missing,
		})
		// A member with no declared tools cannot do team work: it is unusable,
		// not "vacuously fine".
		if len(harness.Tools) > 0 && len(unusable) < len(harness.Tools) {
			usable++
		}
	}
	if len(roster) > 0 && usable == 0 {
		refusal := ownerRefusalPtr(toolsurface.CodeInvalidArguments,
			"every roster member is unusable: none can invoke any of its declared tools. Grant the members their required permissions or seat a capable Bot",
			map[string]any{"members": diagnostics})
		return nil, refusal
	}
	return diagnostics, nil
}

type ownerListInput struct {
	IncludeArchived bool `json:"includeArchived"`
	Limit           int  `json:"limit"`
}

func (b *ownerToolBackend) listBots(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	var input ownerListInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	records, err := b.store.ListBots(ctx, tenantID, input.IncludeArchived, ownerCandidateLimit)
	if err != nil {
		return ownerStoreResult("list bots", err)
	}
	limit := ownerLimit(input.Limit)
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ID)
	}
	visible, refusal := b.visible(ctx, principal, access.KeyBotRead, "bot", ids)
	if refusal != nil {
		return *refusal, nil
	}
	bots := make([]map[string]any, 0, len(records))
	for _, record := range records {
		if !visible[record.ID] {
			continue
		}
		harness := botHarness(record)
		var defaultModel botteam.ModelRef
		if len(record.DefaultModel) > 0 {
			_ = json.Unmarshal(record.DefaultModel, &defaultModel)
		}
		view := map[string]any{
			"botId": record.ID, "name": record.Name, "profileId": record.ProfileID.String(),
			"modelKind": record.ModelKind, "defaultModel": defaultModel, "archived": record.Archived,
			"instruction": harness.Context.Instruction, "tools": harness.Tools,
		}
		permissions, permErr := b.effectiveBotPermissions(ctx, tenantID, record)
		if permErr != nil {
			// Never invent an effective set: the list must say the permissions
			// could not be resolved instead of echoing the Harness list.
			view["permissions"] = nil
			view["permissionsAvailable"] = false
			b.log.Warn("owner tool: list_bots could not resolve effective permissions",
				"bot", record.ID, "err", permErr)
		} else {
			view["permissions"] = permissions
			view["permissionsAvailable"] = true
		}
		bots = append(bots, view)
		if len(bots) == limit {
			break
		}
	}
	return ownerJSONResult(map[string]any{"bots": bots},
		ownerSuccessFeedback(
			fmt.Sprintf("Listed %d visible Bot(s).", len(bots)),
			[]string{},
			map[string]any{"count": len(bots), "includeArchived": input.IncludeArchived}))
}

func (b *ownerToolBackend) listTeams(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	var input ownerListInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	records, err := b.store.ListTeamBots(ctx, tenantID, input.IncludeArchived, ownerCandidateLimit)
	if err != nil {
		return ownerStoreResult("list team bots", err)
	}
	limit := ownerLimit(input.Limit)
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ID)
	}
	visible, refusal := b.visible(ctx, principal, access.KeyTeamBotRead, "team_bot", ids)
	if refusal != nil {
		return *refusal, nil
	}
	teams := make([]map[string]any, 0, len(records))
	for _, record := range records {
		if !visible[record.ID] {
			continue
		}
		teams = append(teams, map[string]any{
			"teamBotId": record.ID, "name": record.Name, "mission": record.Mission,
			"roster": record.Roster, "revision": record.Revision, "archived": record.Archived,
		})
		if len(teams) == limit {
			break
		}
	}
	return ownerJSONResult(map[string]any{"teamBots": teams},
		ownerSuccessFeedback(
			fmt.Sprintf("Listed %d visible team(s).", len(teams)),
			[]string{},
			map[string]any{"count": len(teams), "includeArchived": input.IncludeArchived}))
}

// ownerListSessionsInput is the list_sessions request (issue jixoai/keel#716).
type ownerListSessionsInput struct {
	BotID           string `json:"botId"`
	IncludeArchived bool   `json:"includeArchived"`
	Limit           int    `json:"limit"`
}

// listSessions enumerates the caller-visible sessions, optionally filtered to
// one Bot handle. It is read-only: candidates come from the tenant session
// projection, and every candidate is filtered through access.Visible over
// `session.read` on resource type session (the same relation gate the HTTP
// session list uses; scope never substitutes for a relation). A caller that
// lacks session.read, or has no relation to any candidate, is refused with a
// typed permission_denied instead of receiving an empty list, and no invisible
// session id or title is ever emitted.
func (b *ownerToolBackend) listSessions(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	var input ownerListSessionsInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	botID := strings.TrimSpace(input.BotID)
	records, err := b.store.ListSessionBriefs(ctx, tenantID, botID, input.IncludeArchived, ownerCandidateLimit)
	if err != nil {
		return ownerStoreResult("list sessions", err)
	}
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.SessionID.String())
	}
	visible, refusal := b.visible(ctx, principal, access.KeySessionRead, "session", ids)
	if refusal != nil {
		return *refusal, nil
	}
	limit := ownerLimit(input.Limit)
	sessions := make([]map[string]any, 0, len(records))
	visibleCount := 0
	for _, record := range records {
		if !visible[record.SessionID.String()] {
			continue
		}
		visibleCount++
		if len(sessions) == limit {
			continue
		}
		sessions = append(sessions, map[string]any{
			"sessionId": record.SessionID.String(),
			"title":     record.Title,
			"botId":     record.BotID,
			"archived":  record.Archived,
			"createdAt": record.CreatedAt.UTC().Format(time.RFC3339Nano),
			"updatedAt": record.UpdatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	if len(records) > 0 && visibleCount == 0 {
		extra := map[string]any{
			"permission": access.KeySessionRead,
			"reason":     string(access.ReasonMissingRelation),
		}
		if botID != "" {
			extra["botId"] = botID
		}
		return ownerRefusal(toolsurface.CodePermissionDenied,
			"the caller has no session.read relation on any matching session", extra)
	}
	truncated := visibleCount > len(sessions) || len(records) >= ownerCandidateLimit
	stateValues := map[string]any{
		"count":           len(sessions),
		"includeArchived": input.IncludeArchived,
		"truncated":       truncated,
	}
	if botID != "" {
		stateValues["botId"] = botID
	}
	document := map[string]any{
		"sessions":  sessions,
		"count":     len(sessions),
		"truncated": truncated,
	}
	if botID != "" {
		document["botId"] = botID
	}
	hint := fmt.Sprintf("Listed %d visible session(s).", len(sessions))
	if truncated {
		hint = fmt.Sprintf("Listed %d visible session(s); the result is bounded (truncated=true). Narrow the query with botId or raise limit (max 200).", len(sessions))
	}
	return ownerJSONResult(document, ownerSuccessFeedback(hint, []string{}, stateValues))
}

// ownerPermissionView is one catalog row plus the caller's own scope (empty
// when the caller does not hold the key).
type ownerPermissionView struct {
	Key           string   `json:"key"`
	DisplayName   string   `json:"displayName"`
	Risk          string   `json:"risk"`
	AllowedScopes []string `json:"allowedScopes"`
	Held          bool     `json:"held"`
	HeldScope     string   `json:"heldScope,omitempty"`
}

// listPermissions (T1) returns the closed permission catalog joined with the
// caller's own effective grants. It is the discoverability entry the model needs
// before it can ask for or grant a key: without it the only option is guessing.
func (b *ownerToolBackend) listPermissions(ctx context.Context, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	if result, allowed := b.authorizeTenant(ctx, principal, access.KeyPermissionRead); !allowed {
		return result, nil
	}
	var input struct {
		Held *bool `json:"held"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	effective, err := b.bridge.Effective(ctx, principal)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "read caller effective grants: "+err.Error(), nil)
	}
	onlyHeld := input.Held != nil && *input.Held
	entries := make([]ownerPermissionView, 0, len(access.All()))
	for _, spec := range access.All() {
		scope, held := effective.ScopeOf(spec.Key)
		if onlyHeld && !held {
			continue
		}
		scopes := make([]string, 0, len(spec.AllowedScopes))
		for _, allowed := range spec.AllowedScopes {
			scopes = append(scopes, string(allowed))
		}
		view := ownerPermissionView{
			Key: spec.Key, DisplayName: spec.DisplayName, Risk: string(spec.Risk),
			AllowedScopes: scopes, Held: held,
		}
		if held {
			view.HeldScope = string(scope)
		}
		entries = append(entries, view)
	}
	heldKeys := effective.Keys()
	return ownerJSONResult(map[string]any{
		"permissions": entries,
		"count":       len(entries),
		"held":        heldKeys,
		"heldCount":   len(heldKeys),
		"catalogSize": len(access.All()),
	}, ownerSuccessFeedback(
		fmt.Sprintf("Returned %d permission key(s); the caller holds %d.", len(entries), len(heldKeys)),
		[]string{},
		map[string]any{"count": len(entries), "heldCount": len(heldKeys), "catalogSize": len(access.All())}))
}

// modelViewSnapshot reads the live model projection and distinguishes "no
// source wired" (false) from an empty projection (true).
func (b *ownerToolBackend) modelViewSnapshot() ([]modelcfg.ModelView, bool) {
	if b == nil {
		return nil, false
	}
	b.mu.RLock()
	source := b.modelViews
	b.mu.RUnlock()
	if source == nil {
		return nil, false
	}
	return source(), true
}

func findOwnerModelView(views []modelcfg.ModelView, reference botteam.ModelRef) (modelcfg.ModelView, bool) {
	for _, view := range views {
		if view.ProviderID == reference.ProviderID && view.ModelID == reference.ModelID {
			return view, true
		}
	}
	return modelcfg.ModelView{}, false
}

// ownerUpdateBotInput is the repair request. Every field but botId is optional;
// an omitted field keeps the stored value.
type ownerUpdateBotInput struct {
	BotID       string                    `json:"botId"`
	Name        string                    `json:"name"`
	Instruction string                    `json:"instruction"`
	ModelKind   string                    `json:"modelKind"`
	ProviderID  string                    `json:"providerId"`
	ModelID     string                    `json:"modelId"`
	Permissions *[]string                 `json:"permissions"`
	Tools       *[]string                 `json:"tools"`
	HostExec    *ownerHostExecPolicyInput `json:"hostExec"`
}

// updateBot (T2) repairs an existing Bot in place. Changing the permission set
// additionally needs account.permission.grant, and reuses the create path's
// grant resolution (grant ⊆ own, scope all→tenant, identical audit rows).
func (b *ownerToolBackend) updateBot(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	var input ownerUpdateBotInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	botID := strings.TrimSpace(input.BotID)
	if botID == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "botId is required", nil)
	}
	if result, allowed := b.authorizeBotResource(ctx, principal, access.KeyBotManage, "bot", botID); !allowed {
		return result, nil
	}
	if input.Permissions != nil {
		// Changing a Bot's grants is the same privilege as creating them.
		if result, allowed := b.authorizeTenantWithContext(ctx, principal, access.KeyAccountPermissionGrant,
			map[string]any{"permission": access.KeyAccountPermissionGrant, "botId": botID}); !allowed {
			return result, nil
		}
	}
	current, err := b.store.GetBot(ctx, tenantID, botID)
	if err != nil {
		return ownerStoreResultExtra("read bot", err, map[string]any{"botId": botID})
	}
	if current.Archived {
		return ownerRefusal(toolsurface.CodeConflict,
			fmt.Sprintf("bot %q is archived; archive is one-way", botID), map[string]any{"botId": botID})
	}
	profile, err := b.store.GetProfile(ctx, tenantID, current.ProfileID)
	if err != nil {
		return ownerStoreResultExtra("read bot profile", err, map[string]any{"botId": botID})
	}

	harness := botHarness(current)
	previousHarness := harness
	var model botteam.ModelRef
	if len(current.DefaultModel) > 0 {
		_ = json.Unmarshal(current.DefaultModel, &model)
	}
	previousModel := model

	// tools: an omitted field keeps the stored set; a supplied field replaces it.
	if input.Tools != nil {
		tools, refusal := b.resolveBotTools(input.Tools)
		if refusal != nil {
			return *refusal, nil
		}
		harness.Tools = tools
		if botID == ownerBotID {
			// The seeded Owner Bot is the configuration identity, never a CU
			// executor. CU tools belong on a Captain/member Bot; the Owner Bot
			// must not be able to grant itself execution authority via update_bot
			// between reconciles.
			for _, tool := range harness.Tools {
				if isOwnerBotCUTool(tool) {
					return ownerRefusal(toolsurface.CodeInvalidArguments,
						fmt.Sprintf("the seeded Owner Bot is a configuration identity and cannot use CU execution tool %q; assign CU tools to a Captain or member Bot instead", tool),
						map[string]any{"botId": botID, "tool": tool})
				}
			}
		}
	}
	// A supplied tool list with omitted permissions keeps the stored narrowing.
	// A tool outside the builtin catalog has no derivable key, so the new
	// declaration cannot be checked against what the Bot holds: require the
	// permissions explicitly instead of adding a tool that may be dead.
	if input.Tools != nil && input.Permissions == nil {
		for _, tool := range harness.Tools {
			if len(botteam.ToolRequiredKeys(tool)) == 0 {
				return ownerRefusal(toolsurface.CodeInvalidArguments,
					fmt.Sprintf("tool %q is outside the builtin permission catalog; when tools change, pass permissions explicitly so its key is known", tool),
					map[string]any{"tool": tool, "botId": botID})
			}
		}
	}

	// permissions: an omitted field keeps the stored narrowing; a supplied field
	// is resolved exactly like create_bot (including T3 derivation/refusal). The
	// grant write itself happens after the complete Harness has validated, in
	// the same transaction as the Bot document.
	var grants []access.Grant
	if input.Permissions != nil {
		resolved, refusal := b.resolveHarnessGrants(ctx, principal, input.Permissions, harness.Tools)
		if refusal != nil {
			return *refusal, nil
		}
		grants = resolved
		harness.Context.Permissions = grantKeys(grants)
	}

	if trimmed := strings.TrimSpace(input.Instruction); trimmed != "" {
		harness.Context.Instruction = trimmed
	}
	name := current.Name
	if trimmed := strings.TrimSpace(input.Name); trimmed != "" {
		name = trimmed
	}
	modelKind := current.ModelKind
	if trimmed := strings.TrimSpace(input.ModelKind); trimmed != "" {
		modelKind = trimmed
	}
	providerID := strings.TrimSpace(input.ProviderID)
	modelID := strings.TrimSpace(input.ModelID)
	if providerID != "" || modelID != "" {
		if providerID == "" || modelID == "" {
			return ownerRefusal(toolsurface.CodeInvalidArguments,
				"providerId and modelId must be supplied together", nil)
		}
		model = botteam.ModelRef{ProviderID: providerID, ModelID: modelID}
	}

	domain := botteam.Bot{
		ID: botID, Name: name, ProfileID: current.ProfileID,
		ModelKind: botteam.ModelKind(modelKind), DefaultModel: model, Harness: harness,
	}
	if err := domain.Validate(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "invalid bot: "+err.Error(),
			map[string]any{"botId": botID})
	}
	if err := domain.ValidateHarnessCoherence(); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "incoherent bot harness: "+err.Error(),
			ownerHarnessFeedbackExtra(domain.Harness, botID))
	}
	normalized := domain.Normalized()
	modelJSON, err := json.Marshal(model)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode default model: "+err.Error(), nil)
	}
	harnessJSON, err := json.Marshal(normalized.Harness)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode harness: "+err.Error(), nil)
	}
	record := store.BotRecord{
		TenantID: tenantID, ID: botID, Name: normalized.Name, ProfileID: current.ProfileID,
		ModelKind: string(normalized.ModelKind), DefaultModel: modelJSON, Harness: harnessJSON,
		// This tool edits tools, permissions, name and model. The row's identity
		// facts and media references are not its business: UpdateBot overwrites
		// every content column, so the stored values must travel with the write.
		DefaultReasoning: current.DefaultReasoning,
		Avatar:           current.Avatar,
		MediaModels:      current.MediaModels,
	}
	// The optional hostExec policy is authorized, validated and consent-resolved
	// BEFORE any bot document or grant write: a refused loosening must not leave
	// the other requested fields (name/tools/permissions) partially applied.
	hostExecPlan, hostExecRefusal := b.prepareHostExecPolicy(ctx, tenantID, sessionIDFromContext(ctx), principal, botID, input.HostExec, true)
	if hostExecRefusal != nil {
		return *hostExecRefusal, nil
	}

	var updated store.BotRecord
	if input.Permissions != nil {
		// Everything validated above; the hook is the test seam for the window
		// between resolution and the live re-check.
		if hook := b.beforeGrantWrite; hook != nil {
			hook()
		}
		if result, allowed := b.recheckBotGrantWrite(ctx, principal, botID, grants); !allowed {
			return result, nil
		}
		var replacement store.GrantReplacement
		updated, replacement, err = b.store.UpdateBotWithGrantReplacement(
			ctx, record, current.Archived, profile.AccountID, storeGrantSpecs(grants), principal.AccountID)
		if err != nil {
			var shared *store.SharedProfileError
			if errors.As(err, &shared) {
				return sharedProfileRefusal(botID, shared), nil
			}
			return ownerStoreResultExtra("update bot", err, map[string]any{"botId": botID})
		}
		b.auditGrantReplacement(ctx, tenantID, principal, botID, profile.AccountID, replacement)
	} else {
		updated, err = b.store.UpdateBot(ctx, record, current.Archived)
		if err != nil {
			return ownerStoreResultExtra("update bot", err, map[string]any{"botId": botID})
		}
	}
	// Commit the prepared bot-scope hostExec policy (omitted input = no row).
	hostExec, hostExecRefusal := b.commitHostExecPolicy(ctx, tenantID, updated.ID, hostExecPlan)
	if hostExecRefusal != nil {
		return *hostExecRefusal, nil
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "bot.update", map[string]any{
			"bot_id": updated.ID, "source": "owner_tool",
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "bot", updated.ID, "err", err)
		}
	}
	b.log.Info("owner tool updated bot", "bot", updated.ID, "actor_bot", principal.BotID,
		"permissions", len(normalized.Harness.Context.Permissions), "tools", len(normalized.Harness.Tools))

	changed := make([]string, 0, 6)
	if current.Name != normalized.Name {
		changed = append(changed, "name")
	}
	if previousHarness.Context.Instruction != normalized.Harness.Context.Instruction {
		changed = append(changed, "instruction")
	}
	if current.ModelKind != string(normalized.ModelKind) {
		changed = append(changed, "modelKind")
	}
	if !sameStringSlice(previousHarness.Tools, normalized.Harness.Tools) {
		changed = append(changed, "tools")
	}
	if !sameStringSlice(previousHarness.Context.Permissions, normalized.Harness.Context.Permissions) {
		changed = append(changed, "permissions")
	}
	if previousModel != model {
		changed = append(changed, "defaultModel")
	}
	changedText := "no effective field changed"
	if len(changed) > 0 {
		changedText = "changed: " + strings.Join(changed, ", ")
	}

	stateRecord := updated
	stateRecord.Harness = harnessJSON
	effective, effectiveErr := b.effectiveBotPermissions(ctx, tenantID, stateRecord)
	stateValues := map[string]any{
		"botId": updated.ID, "name": updated.Name, "modelKind": updated.ModelKind,
		"tools": normalized.Harness.Tools, "permissions": normalized.Harness.Context.Permissions,
		"archived": updated.Archived, "permissionsAvailable": effectiveErr == nil,
	}
	if hostExec != nil {
		stateValues["hostExec"] = b.hostExecState(hostExec)
	}
	if effectiveErr != nil {
		b.log.Warn("owner tool: updated bot effective permissions unavailable", "bot", updated.ID, "err", effectiveErr)
		stateValues["effectivePermissions"] = nil
	} else {
		stateValues["effectivePermissions"] = effective
	}

	return ownerJSONResult(map[string]any{
		"bot": func() map[string]any {
			view := map[string]any{
				"botId": updated.ID, "name": updated.Name, "profileId": updated.ProfileID.String(),
				"modelKind": updated.ModelKind, "defaultModel": model,
				"permissions": normalized.Harness.Context.Permissions,
				"tools":       normalized.Harness.Tools,
				"archived":    updated.Archived,
			}
			if hostExec != nil {
				view["hostExec"] = b.hostExecState(hostExec)
			}
			return view
		}(),
	}, ownerSuccessFeedback(
		fmt.Sprintf("Updated bot %q (%s).", updated.ID, changedText),
		changed, stateValues))
}

// sharedProfileRefusal renders the store's authoritative exclusivity refusal.
// The store decided inside the write transaction; cmd/keel only formats it.
func sharedProfileRefusal(botID string, shared *store.SharedProfileError) agentcore.AgentToolResult {
	sharers := make([]string, 0, len(shared.OtherBotIDs)+len(shared.OtherProfileIDs)+1)
	for _, id := range shared.OtherProfileIDs {
		sharers = append(sharers, "profile "+id.String())
	}
	for _, id := range shared.OtherBotIDs {
		sharers = append(sharers, "bot "+id)
	}
	if shared.AccountKind != "" && shared.AccountKind != "bot" {
		sharers = append(sharers, "account kind "+shared.AccountKind)
	}
	result, _ := ownerRefusal(toolsurface.CodeInvalidArguments,
		fmt.Sprintf("bot %q shares profile %s (account %s) with %s; update_bot cannot replace the account's grants without revoking theirs. Give the Bot a dedicated profile/account (create_bot does) or change grants through the identity API",
			botID, shared.ProfileID.String(), shared.AccountID.String(), strings.Join(sharers, ", ")),
		map[string]any{
			"botId": botID, "profileId": shared.ProfileID.String(),
			"accountId": shared.AccountID.String(), "sharedWith": sharers,
		})
	return result
}

// storeGrantSpecs converts the resolved grants to the store's key+scope shape.
func storeGrantSpecs(grants []access.Grant) []store.GrantKeyScope {
	out := make([]store.GrantKeyScope, 0, len(grants))
	for _, grant := range grants {
		out = append(out, store.GrantKeyScope{Key: grant.Key, Scope: string(grant.Scope)})
	}
	return out
}

// auditGrantReplacement writes the grant/revoke rows the atomic replacement
// committed, with the same shape the create path uses.
func (b *ownerToolBackend) auditGrantReplacement(ctx context.Context, tenantID uuid.UUID, principal access.Principal, botID string, accountID uuid.UUID, replacement store.GrantReplacement) {
	for _, revoked := range replacement.Revoked {
		if err := b.bridge.AuditGrant(ctx, tenantID, principal.AccountID, accountID,
			"revoke", "owner_tool", revoked.Key, revoked.Scope, "ok",
			map[string]any{"bot_id": botID, "source": "owner_tool"}); err != nil {
			b.log.Warn("owner tool: revoke audit failed", "bot", botID, "key", revoked.Key, "err", err)
		}
	}
	for _, granted := range replacement.Granted {
		if err := b.bridge.AuditGrant(ctx, tenantID, principal.AccountID, accountID,
			"grant", "owner_tool", granted.Key, granted.Scope, "ok",
			map[string]any{"bot_id": botID, "source": "owner_tool"}); err != nil {
			b.log.Warn("owner tool: grant audit failed", "bot", botID, "key", granted.Key, "err", err)
		}
	}
}

// recheckCreateBotAuthority re-reads every key create_bot needs (including the
// grant authority) immediately before the first write.
func (b *ownerToolBackend) recheckCreateBotAuthority(ctx context.Context, principal access.Principal, grants []access.Grant) (agentcore.AgentToolResult, bool) {
	for _, key := range []string{
		access.KeyAccountManage,
		access.KeyAccountPermissionGrant,
		access.KeyBotCreate,
		access.KeyRoleManage,
		access.KeyProfileManage,
	} {
		if result, allowed := b.authorizeTenant(ctx, principal, key); !allowed {
			return result, false
		}
	}
	return b.recheckGrantHoldings(ctx, principal, grants)
}

// recheckBotGrantWrite re-reads the live authority for an in-place grant
// replacement: bot.manage on the target, the tenant grant key, and every grant
// the caller is about to write.
func (b *ownerToolBackend) recheckBotGrantWrite(ctx context.Context, principal access.Principal, botID string, grants []access.Grant) (agentcore.AgentToolResult, bool) {
	if result, allowed := b.authorizeBotResource(ctx, principal, access.KeyBotManage, "bot", botID); !allowed {
		return result, false
	}
	if result, allowed := b.authorizeTenant(ctx, principal, access.KeyAccountPermissionGrant); !allowed {
		return result, false
	}
	return b.recheckGrantHoldings(ctx, principal, grants)
}

// recheckGrantHoldings verifies the caller still holds every key it is about to
// grant, and that CanGrant still accepts the set. Resolution happened earlier;
// this is the last read before the atomic write.
func (b *ownerToolBackend) recheckGrantHoldings(ctx context.Context, principal access.Principal, grants []access.Grant) (agentcore.AgentToolResult, bool) {
	if len(grants) == 0 {
		return agentcore.AgentToolResult{}, true
	}
	effective, err := b.bridge.Effective(ctx, principal)
	if err != nil {
		return ownerRefusalResult(toolsurface.CodeBackendFailed,
			"read caller effective grants: "+err.Error(), nil), false
	}
	for _, grant := range grants {
		if _, held := effective.ScopeOf(grant.Key); !held {
			return ownerRefusalResult(toolsurface.CodePermissionDenied,
				fmt.Sprintf("cannot grant %s: the caller does not hold it", grant.Key),
				map[string]any{"permission": grant.Key}), false
		}
	}
	if err := b.bridge.CanGrant(ctx, principal, grants); err != nil {
		// CanGrant is the second live read; extract the rejected key so the
		// refusal still names it when the two reads raced a revocation.
		extra := map[string]any(nil)
		var rejection *access.GrantRejection
		if errors.As(err, &rejection) {
			extra = map[string]any{"permission": rejection.Key, "reason": string(rejection.Reason)}
		}
		return ownerRefusalResult(toolsurface.CodePermissionDenied,
			"cannot grant the requested permissions: "+err.Error(), extra), false
	}
	return agentcore.AgentToolResult{}, true
}

// archiveBot (T2) retires a mis-created identity one-way. The botId is not
// reusable, so an archived Bot must be retired, not silently left denied.
func (b *ownerToolBackend) archiveBot(ctx context.Context, tenantID uuid.UUID, principal access.Principal, raw json.RawMessage) (agentcore.AgentToolResult, error) {
	var input struct {
		BotID string `json:"botId"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "arguments are not valid JSON: "+err.Error(), nil)
	}
	botID := strings.TrimSpace(input.BotID)
	if botID == "" {
		return ownerRefusal(toolsurface.CodeInvalidArguments, "botId is required", nil)
	}
	if result, allowed := b.authorizeBotResource(ctx, principal, access.KeyBotManage, "bot", botID); !allowed {
		return result, nil
	}
	if _, err := b.store.GetBot(ctx, tenantID, botID); err != nil {
		return ownerStoreResultExtra("read bot", err, map[string]any{"botId": botID})
	}
	if err := b.store.ArchiveBot(ctx, tenantID, botID); err != nil {
		return ownerStoreResultExtra("archive bot", err, map[string]any{"botId": botID})
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "bot.archive", map[string]any{
			"bot_id": botID, "source": "owner_tool",
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "bot", botID, "err", err)
		}
	}
	b.log.Info("owner tool archived bot", "bot", botID, "actor_bot", principal.BotID)
	return ownerJSONResult(map[string]any{"botId": botID, "archived": true},
		ownerSuccessFeedback(
			fmt.Sprintf("Archived bot %q; archive is one-way. create_bot with a new botId is the replacement path.", botID),
			[]string{"archived"},
			map[string]any{"botId": botID, "archived": true}))
}

func (b *ownerToolBackend) visible(ctx context.Context, principal access.Principal, key, resourceType string, ids []string) (map[string]bool, *agentcore.AgentToolResult) {
	result, err := b.bridge.Visible(ctx, principal, key, resourceType, ids)
	if err != nil {
		return nil, ownerRefusalPtr(toolsurface.CodeBackendFailed, "visibility check failed: "+err.Error(), nil)
	}
	if !result.Allowed() {
		return nil, ownerRefusalPtr(toolsurface.CodePermissionDenied,
			fmt.Sprintf("the caller lacks %s", key),
			map[string]any{"permission": key, "reason": string(result.Decision.Reason)})
	}
	allowed := make(map[string]bool, len(result.IDs))
	for _, id := range result.IDs {
		allowed[id] = true
	}
	return allowed, nil
}

func (b *ownerToolBackend) auditBotCreated(ctx context.Context, principal access.Principal, bot store.BotRecord, accountID uuid.UUID) {
	if err := b.bridge.AuditRelation(ctx, principal.TenantID, principal.AccountID, "create", "bot", bot.ID,
		store.RelationOwner, store.RelationSubjectAccount, accountID.String()); err != nil {
		b.log.Warn("owner tool: bot relation audit failed", "bot", bot.ID, "err", err)
	}
	if principal.IsSuperAdmin {
		if err := b.bridge.AuditSuperAdmin(ctx, principal, "bot.create", map[string]any{
			"bot_id": bot.ID, "account_id": accountID.String(), "source": "owner_tool",
		}); err != nil {
			b.log.Warn("owner tool: super admin audit failed", "bot", bot.ID, "err", err)
		}
	}
}

func ownerRefusal(code, message string, extra map[string]any) (agentcore.AgentToolResult, error) {
	return toolsurface.ErrorResultWithFeedback(code, toolsurface.Owner, message, extra,
		ownerErrorFeedback(code, message, extra))
}

// ownerRefusalResult is the single-value form for authorize* helpers that
// return (result, allowed).
func ownerRefusalResult(code, message string, extra map[string]any) agentcore.AgentToolResult {
	result, _ := ownerRefusal(code, message, extra)
	return result
}

func ownerRefusalPtr(code, message string, extra map[string]any) *agentcore.AgentToolResult {
	result, _ := ownerRefusal(code, message, extra)
	return &result
}

func ownerStoreResult(operation string, err error) (agentcore.AgentToolResult, error) {
	return ownerStoreResultExtra(operation, err, nil)
}

// ownerStoreResultExtra maps a store error to the typed owner refusal and adds
// the call's identity context, so the hint can name the id that did not exist
// or conflicted.
func ownerStoreResultExtra(operation string, err error, extra map[string]any) (agentcore.AgentToolResult, error) {
	if errors.Is(err, store.ErrConflict) {
		return ownerRefusal(toolsurface.CodeConflict, operation+": the handle or name already exists", extra)
	}
	if errors.Is(err, store.ErrNotFound) {
		return ownerRefusal(toolsurface.CodeNotFound, operation+": not found", extra)
	}
	return ownerRefusal(toolsurface.CodeBackendFailed, operation+": "+err.Error(), extra)
}

func ownerJSONResult(document map[string]any, feedback toolsurface.ToolFeedback) (agentcore.AgentToolResult, error) {
	document = toolsurface.WithFeedback(document, feedback)
	encoded, err := json.Marshal(document)
	if err != nil {
		return ownerRefusal(toolsurface.CodeBackendFailed, "encode result: "+err.Error(), nil)
	}
	return agentcore.AgentToolResult{
		Content:           agentcore.ContentList{agentcore.NewTextContent(string(encoded))},
		StructuredContent: document,
	}, nil
}

const (
	// ownerCandidateLimit is the bounded pre-filter window. Limiting before the
	// relation filter could hide later visible rows, so read the same window the
	// HTTP list endpoints use, then truncate to the requested page.
	ownerCandidateLimit = 500
)

func ownerLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	if limit > 200 {
		return 200
	}
	return limit
}

func ownerRoleNameFor(name, botID string) string {
	candidate := strings.TrimSpace(name) + " Role"
	if len(candidate) <= 120 {
		return candidate
	}
	return botID + " Role"
}

// sessionIDFromContext extracts the run scope session id for hostExec policy
// consent binding; zero when the tool is called outside a scoped run.
func sessionIDFromContext(ctx context.Context) uuid.UUID {
	scope, ok := agentcore.ToolRunScopeFromContext(ctx)
	if !ok {
		return uuid.Nil
	}
	sessionID, err := uuid.Parse(strings.TrimSpace(scope.SessionID))
	if err != nil {
		return uuid.Nil
	}
	return sessionID
}

func (b *ownerToolBackend) hostExecState(outcome *ownerHostExecOutcome) map[string]any {
	if outcome == nil || outcome.Policy == nil {
		return nil
	}
	// The model-facing hostExec view is a tenant-facing projection: the rule's
	// executable mapping is shown by its root-relative display selector (a
	// direct-under-root binary by basename, a nested binary by "sub/tool"), never
	// an absolute host path or root directory name (design §3.5 / §6.7). The
	// selector round-trips through update_bot/create_bot when it resolves
	// uniquely inside the configured roots.
	b.mu.RLock()
	roots := append([]string(nil), b.policyRoots...)
	b.mu.RUnlock()
	resolver := hostcmd.NewResolver(roots, nil)
	rules := make([]execpolicy.Rule, 0, len(outcome.Policy.Policy.Rules))
	for _, rule := range outcome.Policy.Policy.Rules {
		if selector := resolver.RelativeSelector(rule.Executable); selector != "" {
			rule.Executable = selector
		} else {
			rule.Executable = access.HostExecutableDisplayName(rule.Executable)
		}
		rules = append(rules, rule)
	}
	state := map[string]any{
		"policyId": outcome.Policy.ID.String(),
		"kind":     outcome.Policy.Kind,
		"subject":  map[string]any{"kind": outcome.Policy.SubjectKind, "id": outcome.Policy.SubjectID},
		"default":  string(outcome.Policy.Policy.Default),
		"rules":    rules,
		"revision": outcome.Policy.Revision,
		"created":  outcome.Created,
	}
	if outcome.ConsentID != uuid.Nil {
		state["consentDecisionId"] = outcome.ConsentID.String()
		state["approvedBy"] = outcome.Approved
	}
	return state
}
