// Package policyconsent implements the operator-bound consent handle for
// executable permission policy loosening (change keel-bash-host-exec, #621;
// Slice S3, tasks 3.1/3.3).
//
// A policy write that widens the effective executable view is not applied
// directly. The server derives a deterministic durable decision over the shared
// harnessext.DecisionBroker, bound to:
//
//   - the tenant and the target policy subject/kind;
//   - the action ("set" or "delete"), the before revision and the canonical
//     candidate document (or the deleted policy id);
//   - the requesting caller (account and bot handle), so a consent minted for
//     one caller cannot be consumed by another;
//   - the client idempotency key (requestId), when one is supplied.
//
// The decision lives in a tenant-derived synthetic session namespace (the
// decision primitive is session-keyed), has a server-owned "policy.*" kind, and
// is answerable only by a human holding shell.exec.policy (the HTTP answer
// route enforces that; a machine key is refused). The decision id is the consent
// handle: the server never accepts a token it did not issue, and an un-answered
// or denied decision is refused as ErrNotApproved. The model-facing tool never
// invents a token; a supplied handle still has to match an operator answer bound
// to the exact change.
package policyconsent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/logsafe"
)

// Approval protocol vocabulary. The kind lives in the server-owned "policy."
// namespace: the generic session decision route refuses to open it, and the
// skip affordance is disabled (an approval is allow/deny, not a skip).
const (
	// Namespace seeds the derived decision session and request binding.
	Namespace = "keel.permission_policy.approval.v1"
	// KindPrefix is the reserved decision-kind namespace for policy approvals.
	KindPrefix = "policy."
	// Kind is the single policy-loosening approval decision kind.
	Kind = KindPrefix + "shell_host_exec"
	// AllowOption / DenyOption are the closed answer vocabulary.
	AllowOption = "allow"
	DenyOption  = "deny"
	// ActionSet / ActionDelete name the policy write operation bound into the
	// decision id. ActionBotUpdate is the OwnerBot update_bot path.
	ActionSet       = "set"
	ActionDelete    = "delete"
	ActionBotUpdate = "bot_update"
	ActionBotCreate = "bot_create"
)

var (
	// ErrNotApproved is the base refusal: the supplied handle is missing,
	// malformed, bound to a different change/caller, still open, denied,
	// expired, or not answered by a human operator.
	ErrNotApproved = errors.New("policy consent is not approved for this change")
	// ErrPending reports that the approval decision is still open: the caller
	// must answer the decision and replay the same request (exit 3/pending).
	ErrPending = fmt.Errorf("%w: the approval decision is still open", ErrNotApproved)
	// ErrDenied reports that the operator answered deny.
	ErrDenied = fmt.Errorf("%w: the operator denied the approval", ErrNotApproved)
	// ErrExpired reports that the approval decision timed out or was cancelled.
	ErrExpired = fmt.Errorf("%w: the approval decision expired or was cancelled", ErrNotApproved)
	// ErrInvalid reports that the handle does not authorize this exact change
	// (self-minted, malformed, bound to another caller/document).
	ErrInvalid = fmt.Errorf("%w: the consent handle does not authorize this change", ErrNotApproved)
	// ErrUnavailable reports that the decision primitive is not wired.
	ErrUnavailable = errors.New("policy consent requires the decision broker, which is not wired")
	// ErrConflict reports that the derived decision id is already occupied by a
	// question this request cannot re-address (the broker refused a different
	// kind/prompt and no matching policy approval row was found). Callers return
	// a typed conflict/hint-new-requestId refusal; never a 500.
	ErrConflict = errors.New("policy consent request conflicts with an existing decision")
)

// Request describes one loosening change whose consent is requested or verified.
type Request struct {
	TenantID        uuid.UUID
	Action          string
	CallerAccountID uuid.UUID
	CallerBotID     string
	// Kind is the permission policy kind (shell.host_exec).
	Kind string
	// Subject is the canonical policy subject whose effective view changes.
	Subject access.PolicySubject
	// Candidate is the normalized candidate policy for set/update actions; nil
	// for a delete.
	Candidate *access.PermissionPolicy
	// PolicyID is the existing row id (set/update or delete); zero for a create.
	PolicyID uuid.UUID
	// BeforeRevision is the stored revision the change is based on (0 when the
	// subject has no row). A later write moves it, making the consent stale.
	BeforeRevision int64
	// RequestID is the client's optional idempotency key.
	RequestID string
	// Reasons are the sorted DescribeLoosening reasons rendered in the prompt.
	Reasons []string
}

// Verified is the attribution of an approved decision handle.
type Verified struct {
	DecisionID     uuid.UUID
	RequestID      string
	AnsweredBy     string
	AnsweredByKind string
	AnswerText     string
}

// IsDecisionKind reports whether kind belongs to the server-owned policy
// approval namespace.
func IsDecisionKind(kind string) bool {
	return strings.HasPrefix(strings.TrimSpace(kind), KindPrefix)
}

// Session is the tenant-derived synthetic decision session policy approvals
// live in. It is derived, never random: a restarted process finds the same row.
func Session(tenantID uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(Namespace+"|"+tenantID.String()))
}

// canonicalCandidateDigest hashes the normalized policy document and its
// address so the decision is bound to the exact change.
func canonicalCandidateDigest(req Request) (string, error) {
	h := sha256.New()
	write := func(part string) {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	write(req.Kind)
	subject := access.CanonicalPolicySubject(req.Subject)
	write(subject.Kind)
	write(subject.ID)
	write(req.Action)
	write(req.PolicyID.String())
	write(fmt.Sprintf("%d", req.BeforeRevision))
	if req.Candidate != nil {
		// nil and empty Rules are the same policy document; canonicalize so the
		// digest depends on the document, never on Go slice nilness.
		rules := req.Candidate.Rules
		if rules == nil {
			rules = []execpolicy.Rule{}
		}
		raw, err := json.Marshal(struct {
			Default execpolicy.RuleMode `json:"default"`
			Rules   []execpolicy.Rule   `json:"rules"`
		}{Default: req.Candidate.Default, Rules: rules})
		if err != nil {
			return "", fmt.Errorf("policyconsent: encode candidate: %w", err)
		}
		write(string(raw))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// DeriveRequestID returns the deterministic decision opener key of a change.
// It includes the caller identity and the optional client requestId, so a
// replay by another caller or for another document cannot reuse the row.
func DeriveRequestID(req Request) (string, error) {
	digest, err := canonicalCandidateDigest(req)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	write := func(part string) {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	write(req.TenantID.String())
	write(req.CallerAccountID.String())
	write(strings.TrimSpace(req.CallerBotID))
	write(strings.TrimSpace(req.RequestID))
	write(digest)
	return KindPrefix + req.Action + ":" + hex.EncodeToString(h.Sum(nil))[:48], nil
}

// hostExecutableBasename is the tenant-safe display name of an executable
// path: its basename, never the absolute deployment path.
func hostExecutableBasename(path string) string {
	base := access.HostExecutableDisplayName(path)
	if base == "" {
		return "executable"
	}
	return base
}

// hostSafeReason projects a reason string onto the tenant-visible surface: the
// prompt and refusal reasons never include an absolute host path or ENV value.
func hostSafeReason(reason string) string {
	return access.RedactHostPaths(logsafe.Redact(strings.TrimSpace(reason)))
}

// Prompt renders the bounded human question shown to the operator.
func Prompt(req Request) string {
	var b strings.Builder
	b.WriteString("Approve widening the host executable policy?\n")
	fmt.Fprintf(&b, "Action: %s\n", req.Action)
	fmt.Fprintf(&b, "Policy kind: %s\n", req.Kind)
	fmt.Fprintf(&b, "Subject: %s %s\n", req.Subject.Kind, req.Subject.ID)
	fmt.Fprintf(&b, "Requested by: account %s", req.CallerAccountID)
	if bot := strings.TrimSpace(req.CallerBotID); bot != "" {
		fmt.Fprintf(&b, ", bot %q", bot)
	}
	b.WriteString("\n")
	if req.Candidate != nil {
		fmt.Fprintf(&b, "Candidate: default %s, %d rule(s)\n", req.Candidate.Default, len(req.Candidate.Rules))
		for _, rule := range req.Candidate.Rules {
			parts := []string{string(rule.Mode)}
			if rule.Name != "" {
				parts = append(parts, "name="+rule.Name)
			}
			if rule.Pattern != "" {
				parts = append(parts, "pattern="+rule.Pattern)
			}
			if rule.Alias != "" {
				parts = append(parts, "alias="+rule.Alias)
			}
			if rule.Executable != "" {
				// The operator prompt is a tenant-visible projection: never echo
				// an absolute host path, only the executable basename (design
				// §3.5 / §6.7).
				parts = append(parts, "executable="+hostExecutableBasename(rule.Executable))
			}
			fmt.Fprintf(&b, "  - %s\n", strings.Join(parts, " "))
		}
	}
	if req.PolicyID != uuid.Nil {
		fmt.Fprintf(&b, "Policy id: %s\n", req.PolicyID)
	}
	fmt.Fprintf(&b, "Before revision: %d\n", req.BeforeRevision)
	if len(req.Reasons) > 0 {
		b.WriteString("Widens:\n")
		for _, reason := range req.Reasons {
			fmt.Fprintf(&b, "- %s\n", hostSafeReason(reason))
		}
	}
	b.WriteString("Allow applies this exact change once; deny keeps the stored policy unchanged.")
	return b.String()
}

// DecisionView projects a policy approval decision onto the tenant-visible
// surface: the prompt and question prompts never carry an absolute host path
// (design §3.5 / §6.7), including a pending row opened by an older build. It
// is the single projection used by the approval routes, the loosening refusal
// bodies (HTTP PUT/DELETE) and the OwnerBot refusal body, so an old-format row
// re-addressed through any path cannot leak the deployment layout.
func DecisionView(decision harnessext.Decision) harnessext.Decision {
	out := decision
	out.Prompt = access.RedactHostPaths(decision.Prompt)
	if len(decision.Questions) > 0 {
		questions := make([]harnessext.DecisionQuestion, len(decision.Questions))
		copy(questions, decision.Questions)
		for i := range questions {
			questions[i].Prompt = access.RedactHostPaths(questions[i].Prompt)
		}
		out.Questions = questions
	}
	return out
}

// Open creates (or returns the existing) durable approval question for req.
// Repeating the same change with the same caller and requestId re-addresses the
// same row instead of duplicating it. The decision identity and request digest
// bind only the immutable change (kind, subject, action, policy id, before
// revision, canonical candidate, caller, requestId); the rendered Reasons are
// human-readable and can legitimately change when an ancestor chain changes
// while a question is pending. The broker compares the rendered prompt, so an
// ErrDecisionConflict for the same derived decision id is resolved by
// re-reading that exact policy approval row; anything else is a typed
// ErrConflict (never an untyped broker error/500).
func Open(ctx context.Context, broker *harnessext.DecisionBroker, req Request) (harnessext.Decision, error) {
	if broker == nil {
		return harnessext.Decision{}, ErrUnavailable
	}
	requestID, err := DeriveRequestID(req)
	if err != nil {
		return harnessext.Decision{}, err
	}
	decision, _, err := broker.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID:  req.TenantID,
		SessionID: Session(req.TenantID),
		RequestID: requestID,
		Kind:      Kind,
		Prompt:    Prompt(req),
		Options: []harnessext.DecisionOption{
			{ID: AllowOption, Label: "Allow"},
			{ID: DenyOption, Label: "Deny"},
		},
	})
	if err != nil {
		if errors.Is(err, harnessext.ErrDecisionConflict) {
			expected := harnessext.DecisionIDFor(req.TenantID, Session(req.TenantID), requestID)
			if existing, found := broker.Get(ctx, req.TenantID, Session(req.TenantID), expected); found &&
				existing.Kind == Kind && existing.RequestID == requestID {
				return existing, nil
			}
			return harnessext.Decision{}, fmt.Errorf("%w: %v", ErrConflict, err)
		}
		return harnessext.Decision{}, fmt.Errorf("policyconsent: open approval: %w", err)
	}
	return decision, nil
}

// Verify checks that decisionID is the answered allow decision for req. A token
// the server did not derive for exactly this change/caller is refused, as are an
// open, denied, timed-out or cancelled decision and an answer not attributed to
// a human operator.
func Verify(ctx context.Context, broker *harnessext.DecisionBroker, req Request, decisionID string) (Verified, error) {
	if broker == nil {
		return Verified{}, ErrUnavailable
	}
	given, err := uuid.Parse(strings.TrimSpace(decisionID))
	if err != nil || given == uuid.Nil {
		return Verified{}, fmt.Errorf("%w: the consent handle is not a decision id", ErrInvalid)
	}
	requestID, err := DeriveRequestID(req)
	if err != nil {
		return Verified{}, err
	}
	expected := harnessext.DecisionIDFor(req.TenantID, Session(req.TenantID), requestID)
	if given != expected {
		return Verified{}, fmt.Errorf("%w: the consent handle was not issued for this change", ErrInvalid)
	}
	decision, found := broker.Get(ctx, req.TenantID, Session(req.TenantID), expected)
	if !found {
		return Verified{}, fmt.Errorf("%w: approval decision not found", ErrInvalid)
	}
	if decision.Kind != Kind || decision.RequestID != requestID {
		return Verified{}, fmt.Errorf("%w: the decision is not this policy approval", ErrInvalid)
	}
	switch decision.Status {
	case harnessext.DecisionOpen:
		return Verified{}, fmt.Errorf("%w (decision %s)", ErrPending, given)
	case harnessext.DecisionTimedOut, harnessext.DecisionCancelled:
		return Verified{}, fmt.Errorf("%w: the approval decision is %s", ErrExpired, decision.Status)
	case harnessext.DecisionAnswered:
	default:
		return Verified{}, fmt.Errorf("%w: the approval decision is %s", ErrInvalid, decision.Status)
	}
	if decision.Answer == nil || decision.Answer.OptionID != AllowOption {
		answered := "no answer"
		if decision.Answer != nil && decision.Answer.OptionID != "" {
			answered = "answered " + decision.Answer.OptionID
		}
		return Verified{}, fmt.Errorf("%w: the approver %s", ErrDenied, answered)
	}
	kind := strings.TrimSpace(decision.Answer.AnsweredByKind)
	if strings.TrimSpace(decision.Answer.AnsweredBy) == "" || (kind != "human" && kind != "local") {
		return Verified{}, fmt.Errorf("%w: the answer is not attributed to a human operator", ErrInvalid)
	}
	return Verified{
		DecisionID: given, RequestID: requestID,
		AnsweredBy: decision.Answer.AnsweredBy, AnsweredByKind: kind,
		AnswerText: decision.Answer.Text,
	}, nil
}

// SortedReasons returns a deterministic copy of reasons (deduplicated).
func SortedReasons(reasons []string) []string {
	seen := make(map[string]bool, len(reasons))
	out := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		reason = strings.TrimSpace(reason)
		if reason == "" || seen[reason] {
			continue
		}
		seen[reason] = true
		out = append(out, reason)
	}
	sort.Strings(out)
	return out
}
