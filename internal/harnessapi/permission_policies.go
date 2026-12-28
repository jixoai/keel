package harnessapi

// Executable permission policy HTTP surface (change keel-bash-host-exec, #621;
// Slices S1 tasks 1.7 and S3 task 3.1).
//
// Four routes, all gated by the tenant-level `shell.exec.policy` key through
// the accessgate matrix and re-checked here:
//
//	GET    /v1/permission-policies         list (filters: kind, subjectKind, subjectId)
//	GET    /v1/permission-policies/{id}    one row
//	PUT    /v1/permission-policies         upsert by (subject, kind)
//	DELETE /v1/permission-policies/{id}    delete one row
//
// Store-backed CRUD with validation (shared execpolicy rule language + the
// subject/tenant-guardian rules in internal/access), subject scoping and audit
// via the store's permission_policy.write row. A write that DescribeLoosening
// reports as a loosening requires an operator consent handle bound to the
// exact change (policyconsent over the durable decision broker; the approval
// route is /v1/policy-approvals/{decisionId}); a self-minted handle, an open or
// denied decision and a machine answer are refused, and every refusal or
// approved loosening is audited. Tightening writes are accepted directly under
// shell.exec.policy and audited, matching the spec's tightening scenario.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/hostcmd"
	"github.com/jixoai/keel/internal/policyconsent"
	"github.com/jixoai/keel/internal/store"
)

// PermissionPolicyStore is the store seam behind the policy routes.
// *store.Store satisfies it verbatim; a test can substitute a fake.
type PermissionPolicyStore interface {
	GetPermissionPolicy(ctx context.Context, tenantID uuid.UUID, kind, subjectKind, subjectID string) (store.PermissionPolicyRecord, bool, error)
	GetPermissionPolicyByID(ctx context.Context, tenantID, policyID uuid.UUID) (store.PermissionPolicyRecord, error)
	ListPermissionPolicies(ctx context.Context, tenantID uuid.UUID, filter store.PermissionPolicyFilter, limit int) ([]store.PermissionPolicyRecord, error)
	UpsertPermissionPolicy(ctx context.Context, record store.PermissionPolicyRecord) (store.PermissionPolicyRecord, bool, error)
	UpsertPermissionPolicyCAS(ctx context.Context, record store.PermissionPolicyRecord, expectedRevision int64) (store.PermissionPolicyRecord, bool, error)
	DeletePermissionPolicy(ctx context.Context, tenantID, policyID uuid.UUID, actor uuid.UUID, reason string) error
	DeletePermissionPolicyApproved(ctx context.Context, tenantID, policyID uuid.UUID, actor uuid.UUID, reason string, consentDecisionID uuid.UUID, approvedBy string) error
	DeletePermissionPolicyApprovedIfRevision(ctx context.Context, tenantID, policyID uuid.UUID, expectedRevision int64, actor uuid.UUID, reason string, consentDecisionID uuid.UUID, approvedBy string) error
}

// PolicySource is the read seam behind Effective/loosening: the store satisfies
// it through a thin adapter. Kept here so a test can supply a fake chain.
type PolicySource interface {
	GetPermissionPolicy(ctx context.Context, tenantID uuid.UUID, kind, subjectKind, subjectID string) (store.PermissionPolicyRecord, bool, error)
}

// policySourceAdapter bridges store.PermissionPolicyRecord reads to the pure
// access.PolicySource interface (access.PolicySubject -> store subject strings).
type policySourceAdapter struct {
	source PermissionPolicyStore
}

func (a policySourceAdapter) GetPermissionPolicy(ctx context.Context, tenantID uuid.UUID, kind string, subject access.PolicySubject) (access.PermissionPolicy, bool, error) {
	record, found, err := a.source.GetPermissionPolicy(ctx, tenantID, kind, subject.Kind, subject.ID)
	if err != nil || !found {
		return access.PermissionPolicy{}, found, err
	}
	return accessPolicyOf(record), true, nil
}

func accessPolicyOf(record store.PermissionPolicyRecord) access.PermissionPolicy {
	return access.PermissionPolicy{
		ID: record.ID, TenantID: record.TenantID, Kind: record.Kind,
		Subject: access.PolicySubject{Kind: record.SubjectKind, ID: record.SubjectID},
		Default: record.Policy.Default, Rules: append([]execpolicy.Rule(nil), record.Policy.Rules...),
		Revision: record.Revision, CreatedBy: record.CreatedBy, UpdatedBy: record.UpdatedBy,
		UpdatedReason: record.UpdatedReason, CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}
}

// permissionPolicyView is the wire projection of one policy row.
type permissionPolicyView struct {
	ID            string               `json:"id"`
	Kind          string               `json:"kind"`
	Subject       access.PolicySubject `json:"subject"`
	Default       execpolicy.RuleMode  `json:"default"`
	Rules         []execpolicy.Rule    `json:"rules"`
	Revision      int64                `json:"revision"`
	CreatedBy     string               `json:"createdBy,omitempty"`
	UpdatedBy     string               `json:"updatedBy,omitempty"`
	UpdatedReason string               `json:"updatedReason,omitempty"`
	CreatedAt     any                  `json:"createdAt"`
	UpdatedAt     any                  `json:"updatedAt"`
}

// permissionPolicyViewOf projects one stored policy row onto the tenant-facing
// wire surface. The executable mapping is shown by its root-relative display
// selector: a direct-under-root binary by its basename ("node"), a nested
// binary by its path inside the root ("sub/tool"), never an absolute host path
// or root directory name (design §3.5 / §6.7; spec "audit carries no host
// path"). The canonical path stays in the stored record for validation and
// runtime launch. The display selector round-trips through the write surface
// whenever it resolves uniquely inside the configured roots; a selector that
// matches several roots (ambiguous across roots) is refused with the typed
// executable_ambiguous reason and requires an absolute path (the view never
// disambiguates by revealing root layout).
func (s *Server) permissionPolicyViewOf(record store.PermissionPolicyRecord) permissionPolicyView {
	resolver := hostcmd.NewResolver(s.cfg.PolicyExecutableRoots, nil)
	rules := make([]execpolicy.Rule, 0, len(record.Policy.Rules))
	for _, rule := range record.Policy.Rules {
		rule.Executable = executableDisplaySelector(resolver, rule.Executable)
		rules = append(rules, rule)
	}
	view := permissionPolicyView{
		ID: record.ID.String(), Kind: record.Kind,
		Subject: access.PolicySubject{Kind: record.SubjectKind, ID: record.SubjectID},
		Default: record.Policy.Default, Rules: rules, Revision: record.Revision,
		CreatedBy: record.CreatedBy.String(), UpdatedBy: record.UpdatedBy.String(),
		UpdatedReason: record.UpdatedReason,
		CreatedAt:     timeView(record.CreatedAt), UpdatedAt: timeView(record.UpdatedAt),
	}
	if record.CreatedBy == uuid.Nil {
		view.CreatedBy = ""
	}
	if record.UpdatedBy == uuid.Nil {
		view.UpdatedBy = ""
	}
	return view
}

// executableDisplaySelector projects one stored canonical executable path onto
// the tenant-safe selector the view publishes: root-relative when the path is
// inside a configured host executable root (nested "sub/tool" or direct
// "node"), otherwise the basename only (a legacy row or a path outside the
// current roots). It never returns an absolute path.
func executableDisplaySelector(resolver hostcmd.Resolver, raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	if selector := resolver.RelativeSelector(raw); selector != "" {
		return selector
	}
	return access.HostExecutableDisplayName(raw)
}

// policyExecutableChecker validates an executable selector through the shared
// hostcmd resolver built from the deployment's host executable roots. The
// handler holds no catalog of its own: the roots come from the server's
// deployment facts. The selector accepts an absolute path or the tenant-facing
// root-relative display selector the view publishes (direct basename "node",
// nested "sub/tool"; resolved inside the configured roots, exactly one match
// required), so GET -> PUT round-trips. A deployment without host executable
// roots fails closed with the resolver's typed no_roots refusal for any
// selector.
func (s *Server) policyExecutableChecker() func(index int, path string) (string, error) {
	resolver := hostcmd.NewResolver(s.cfg.PolicyExecutableRoots, s.cfg.PolicyForbiddenRoots)
	return func(_ int, path string) (string, error) {
		return resolver.ResolveExecutableSelector(path)
	}
}

// policyLaunchTargetResolver resolves effective launch targets for the
// loosening/escalation comparison through the same hostcmd resolver validation
// uses. nil when no executable roots are wired: comparisons fall back to
// declared mappings (pure tests) and no executable selector can be supplied.
func (s *Server) policyLaunchTargetResolver() access.LaunchTargetResolver {
	if s.cfg.PolicyExecutableRoots == nil {
		return nil
	}
	resolver := hostcmd.NewResolver(s.cfg.PolicyExecutableRoots, s.cfg.PolicyForbiddenRoots)
	return func(name, executable string) (string, bool) {
		if strings.TrimSpace(executable) != "" {
			canonical, err := resolver.ResolveExecutableSelector(executable)
			return canonical, err == nil
		}
		canonical, err := resolver.ResolveCommand(name)
		return canonical, err == nil
	}
}

func (s *Server) permissionPolicyRoutes() {
	s.mux.HandleFunc("GET /v1/permission-policies", s.listPermissionPolicies)
	s.mux.HandleFunc("GET /v1/permission-policies/{id}", s.getPermissionPolicy)
	s.mux.HandleFunc("PUT /v1/permission-policies", s.putPermissionPolicy)
	s.mux.HandleFunc("DELETE /v1/permission-policies/{id}", s.deletePermissionPolicy)
}

// permissionPolicyReady checks the store seam; a deployment without the policy
// store answers 503, never an empty list that looks like "no policies exist".
func (s *Server) permissionPolicyReady(w http.ResponseWriter) (PermissionPolicyStore, bool) {
	if s.cfg.PermissionPolicies == nil || s.cfg.Access == nil || nilInterface(s.cfg.PermissionPolicies) {
		writeErr(w, http.StatusServiceUnavailable, errors.New("the permission policy surface is not wired in this deployment"))
		return nil, false
	}
	return s.cfg.PermissionPolicies, true
}

func (s *Server) listPermissionPolicies(w http.ResponseWriter, r *http.Request) {
	storeSeam, ok := s.permissionPolicyReady(w)
	if !ok {
		return
	}
	if _, _, ok := s.requireKey(w, r, access.KeyShellExecPolicy); !ok {
		return
	}
	tenantID, _ := tenantFrom(w, r)
	limit, err := identityLimit(r)
	if err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	filter := store.PermissionPolicyFilter{
		Kind:        strings.TrimSpace(r.URL.Query().Get("kind")),
		SubjectKind: strings.TrimSpace(r.URL.Query().Get("subjectKind")),
		SubjectID:   strings.TrimSpace(r.URL.Query().Get("subjectId")),
	}
	if filter.Kind == "" {
		filter.Kind = store.PermissionPolicyKindShellHostExec
	}
	if filter.SubjectKind != "" && !store.ValidPermissionPolicySubjectKind(filter.SubjectKind) {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", "subjectKind must be tenant, account, bot or session")
		return
	}
	records, err := storeSeam.ListPermissionPolicies(r.Context(), tenantID, filter, limit)
	if err != nil {
		writePermissionPolicyStoreError(w, err)
		return
	}
	views := make([]permissionPolicyView, 0, len(records))
	for _, record := range records {
		views = append(views, s.permissionPolicyViewOf(record))
	}
	writeJSON(w, http.StatusOK, map[string]any{"policies": views})
}

func (s *Server) getPermissionPolicy(w http.ResponseWriter, r *http.Request) {
	storeSeam, ok := s.permissionPolicyReady(w)
	if !ok {
		return
	}
	if _, _, ok := s.requireKey(w, r, access.KeyShellExecPolicy); !ok {
		return
	}
	policyID, ok := pathUUID(w, r, "id", "invalid_policy_id")
	if !ok {
		return
	}
	tenantID, _ := tenantFrom(w, r)
	record, err := storeSeam.GetPermissionPolicyByID(r.Context(), tenantID, policyID)
	if err != nil {
		writePermissionPolicyStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": s.permissionPolicyViewOf(record)})
}

type permissionPolicyRuleWire struct {
	Mode       execpolicy.RuleMode `json:"mode"`
	Name       string              `json:"name,omitempty"`
	Pattern    string              `json:"pattern,omitempty"`
	Alias      string              `json:"alias,omitempty"`
	Executable string              `json:"executable,omitempty"`
}

type permissionPolicyPutRequest struct {
	Subject       access.PolicySubject       `json:"subject"`
	Kind          string                     `json:"kind"`
	Default       execpolicy.RuleMode        `json:"default"`
	Rules         []permissionPolicyRuleWire `json:"rules,omitempty"`
	UpdatedReason string                     `json:"reason,omitempty"`
	// RequestID is the caller's idempotency key of a loosening approval; the
	// same key with the answered DecisionID applies the approved change once.
	RequestID string `json:"requestId,omitempty"`
	// DecisionID is the operator consent handle returned by the refusal of a
	// loosening write. It must be an answered allow decision bound to this exact
	// change and caller; a caller-minted id is refused.
	DecisionID string `json:"decisionId,omitempty"`
}

// Policy consent refusal codes (change keel-bash-host-exec, #621; S3 review
// round). Only an open, unanswered question is `policy_not_approved` with
// consentRequired:true and a decision handle; a terminal approval is refused
// with its own code so the CLI does not mistake a denied/expired/invalid
// handle for a pending one (exit 3 vs exit 1).
const (
	policyCodePending     = "policy_not_approved"
	policyCodeDenied      = "policy_consent_denied"
	policyCodeExpired     = "policy_consent_expired"
	policyCodeInvalid     = "policy_consent_invalid"
	policyCodeUnavailable = "policy_consent_unavailable"
	policyCodeConflict    = "policy_consent_conflict"
)

func samePolicyDocument(existing store.PermissionPolicyRecord, candidate access.PermissionPolicy) bool {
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

// appliedReplayRequest rebuilds the consent request an already-applied row was
// approved for: the stored revision is one past the approved before-revision,
// and a revision-1 row was a create (PolicyID zero for the consent digest).
func appliedReplayRequest(req policyconsent.Request, existing store.PermissionPolicyRecord) policyconsent.Request {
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

func policyHandleUUID(handle string) (uuid.UUID, bool) {
	parsed, err := uuid.Parse(strings.TrimSpace(handle))
	if err != nil || parsed == uuid.Nil {
		return uuid.Nil, false
	}
	return parsed, true
}

// writePolicyRefusal records one refused `permission_policy.write` audit row
// and writes the typed refusal body. Only pending=true carries
// consentRequired:true and an answerUrl; terminal refusals carry their code and
// a new-requestId hint when the decision cannot be consulted again.
func (s *Server) writePolicyRefusal(w http.ResponseWriter, r *http.Request, storeSeam PermissionPolicyStore,
	tenantID uuid.UUID, principal access.Principal, req policyconsent.Request,
	action, reason, code, statusLabel, message, decisionID string, pending bool,
	bodyStatus int, extra map[string]any) {
	// Reasons are tenant-facing (refusal body + refusal audit detail): project
	// host executable paths to basenames and redact credentials before either
	// surface sees them (design §3.5 / §6.7).
	safeReasons := access.RedactReasons(req.Reasons)
	detail := map[string]any{
		"action":          "refused_" + action,
		"kind":            req.Kind,
		"subject_kind":    req.Subject.Kind,
		"subject_id":      req.Subject.ID,
		"before_revision": req.BeforeRevision,
		"reasons":         safeReasons,
		"refusal_code":    code,
	}
	if strings.TrimSpace(req.RequestID) != "" {
		detail["request_id"] = strings.TrimSpace(req.RequestID)
	}
	if reason = access.RedactHostPaths(strings.TrimSpace(reason)); reason != "" {
		detail["reason"] = reason
	}
	if _, valid := policyHandleUUID(decisionID); valid {
		detail["decision_id"] = strings.TrimSpace(decisionID)
	}
	if statusLabel != "" {
		detail["decision_status"] = statusLabel
	}
	s.recordPolicyRefusal(r, storeSeam, tenantID, principal.AccountID, detail)
	body := map[string]any{"error": access.RedactHostPaths(message), "code": code, "reasons": safeReasons}
	for key, value := range extra {
		body[key] = value
	}
	// Only an open pending question carries the consent handle back to the
	// caller; terminal refusals name their own code and never ask for the same
	// handle to be replayed. The audit row still records a validated decision id.
	if validID, valid := policyHandleUUID(decisionID); valid && pending {
		body["decisionId"] = validID.String()
		body["answerUrl"] = s.policyApprovalAnswerURL(validID.String())
	}
	if pending {
		body["consentRequired"] = true
	}
	writeJSON(w, bodyStatus, body)
}

// policyConsentRefusal writes the typed refusal for one failed policy consent
// resolution and reports allowed=false. It maps the policyconsent sentinel
// taxonomy to distinct codes so only an open question stays `policy_not_approved`
// (pending, exit 3); terminal outcomes are exit 1.
func (s *Server) policyConsentRefusal(w http.ResponseWriter, r *http.Request, storeSeam PermissionPolicyStore,
	tenantID uuid.UUID, principal access.Principal, req policyconsent.Request,
	action, reason, handle string, err error) bool {
	statusLabel := ""
	if given, valid := policyHandleUUID(handle); valid {
		if row, found := s.decisionRow(r, tenantID, given); found {
			statusLabel = string(row.Status)
		}
	}
	switch {
	case errors.Is(err, policyconsent.ErrPending):
		msg := "the policy write loosens the effective executable view and requires operator approval"
		s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, action, reason,
			policyCodePending, string(harnessext.DecisionOpen), msg, handle, true, http.StatusForbidden,
			map[string]any{
				"hint": "answer the approval decision as a human holding shell.exec.policy, then repeat this request with the same requestId and decisionId",
			})
		return false
	case errors.Is(err, policyconsent.ErrDenied):
		s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, action, reason,
			policyCodeDenied, statusLabel, "the operator denied the policy loosening approval", handle, false,
			http.StatusForbidden,
			map[string]any{
				"hint": "the approval decision is terminal; start a new loosening request with a different requestId (or omit requestId) and do not reuse this decisionId",
			})
		return false
	case errors.Is(err, policyconsent.ErrExpired):
		s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, action, reason,
			policyCodeExpired, statusLabel, "the policy loosening approval expired or was cancelled", handle, false,
			http.StatusForbidden,
			map[string]any{
				"hint": "the approval decision is terminal; start a new loosening request with a different requestId (or omit requestId) and do not reuse this decisionId",
			})
		return false
	case errors.Is(err, policyconsent.ErrInvalid):
		s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, action, reason,
			policyCodeInvalid, statusLabel, "the policy loosening consent handle is invalid: "+err.Error(), handle, false,
			http.StatusForbidden,
			map[string]any{
				"hint": "the handle was not issued for this exact change and caller; send the request without a decisionId to open a new approval question",
			})
		return false
	case errors.Is(err, policyconsent.ErrUnavailable):
		s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, action, reason,
			policyCodeUnavailable, statusLabel, "policy consent requires the decision broker, which is not wired", handle, false,
			http.StatusServiceUnavailable, nil)
		return false
	default:
		s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, action, reason,
			policyCodeUnavailable, statusLabel, "policy consent could not be verified: "+err.Error(), handle, false,
			http.StatusServiceUnavailable, nil)
		return false
	}
}

func (s *Server) decisionRow(r *http.Request, tenantID, decisionID uuid.UUID) (harnessext.Decision, bool) {
	if s.cfg.Decisions == nil {
		return harnessext.Decision{}, false
	}
	return s.cfg.Decisions.Get(r.Context(), tenantID, policyconsent.Session(tenantID), decisionID)
}

// writePolicyStoreConflict maps a store CAS/existence conflict to 409.
func writePolicyStoreConflict(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrPermissionPolicyRevisionConflict):
		writeIdentityError(w, http.StatusConflict, "revision_conflict", "the permission policy revision moved; re-read and retry")
	case errors.Is(err, store.ErrPermissionPolicyExists):
		writeIdentityError(w, http.StatusConflict, "policy_exists", "a permission policy already exists for this subject and kind")
	case errors.Is(err, store.ErrPermissionPolicyNotFound):
		writeIdentityError(w, http.StatusNotFound, "policy_not_found", "permission policy not found")
	default:
		writePermissionPolicyStoreError(w, err)
	}
}

// putPermissionPolicy upserts a policy by (subject, kind). Validation and the
// loosening comparison run over the subject's effective chain; a widening
// write opens a durable operator approval decision and applies only after a
// human holding shell.exec.policy answers allow and the caller replays with the
// same requestId and decisionId. Replays of an already-applied approval are
// idempotent (200, stored row, no revision bump); writes use compare-and-swap
// on the before revision so concurrent replays apply once.
func (s *Server) putPermissionPolicy(w http.ResponseWriter, r *http.Request) {
	storeSeam, ok := s.permissionPolicyReady(w)
	if !ok {
		return
	}
	principal, tenantID, ok := s.requireKey(w, r, access.KeyShellExecPolicy)
	if !ok {
		return
	}
	var body permissionPolicyPutRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	kind := strings.TrimSpace(body.Kind)
	if kind == "" {
		kind = store.PermissionPolicyKindShellHostExec
	}
	rules := make([]execpolicy.Rule, 0, len(body.Rules))
	for _, rule := range body.Rules {
		rules = append(rules, execpolicy.Rule{
			Mode: rule.Mode, Name: rule.Name, Pattern: rule.Pattern,
			Alias: rule.Alias, Executable: rule.Executable,
		})
	}
	candidate := access.PermissionPolicy{
		ID: uuid.New(), TenantID: tenantID, Kind: kind, Subject: access.CanonicalPolicySubject(body.Subject),
		Default: body.Default, Rules: rules, UpdatedReason: body.UpdatedReason,
		CreatedBy: principal.AccountID, UpdatedBy: principal.AccountID,
	}
	normalized, err := access.ValidatePermissionPolicy(candidate, access.PolicyValidationOptions{
		CheckExecutable: s.policyExecutableChecker(),
	})
	if err == nil && normalized.Kind == "" {
		normalized.Kind = store.PermissionPolicyKindShellHostExec
	}
	if err == nil && normalized.Kind != store.PermissionPolicyKindShellHostExec {
		err = fmt.Errorf("access: policy kind %q is not %s", normalized.Kind, store.PermissionPolicyKindShellHostExec)
	}
	if err != nil {
		writePermissionPolicyValidationError(w, err)
		return
	}

	var names []string
	if roots := s.cfg.PolicyExecutableRoots; roots != nil {
		names = resolvableExecutableNames(roots)
	}
	chain, err := s.policyChainForSubject(r.Context(), tenantID, normalized.Subject)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	existing, found, err := storeSeam.GetPermissionPolicy(r.Context(), tenantID, normalized.Kind,
		normalized.Subject.Kind, normalized.Subject.ID)
	if err != nil {
		writePermissionPolicyStoreError(w, err)
		return
	}
	var existingRecord *store.PermissionPolicyRecord
	if found {
		copyRecord := existing
		existingRecord = &copyRecord
	}
	recordID := uuid.New()
	consentPolicyID := uuid.Nil
	var beforeRevision int64
	if found {
		recordID = existing.ID
		consentPolicyID = existing.ID
		beforeRevision = existing.Revision
	}
	req := policyconsent.Request{
		TenantID: tenantID, Action: policyconsent.ActionSet,
		CallerAccountID: principal.AccountID, CallerBotID: principal.BotID,
		Kind: normalized.Kind, Subject: normalized.Subject, Candidate: &normalized,
		PolicyID: consentPolicyID, BeforeRevision: beforeRevision,
		RequestID: body.RequestID,
	}
	loosening, err := access.DescribeLoosening(r.Context(), policySourceAdapter{source: storeSeam},
		chain, store.PermissionPolicyKindShellHostExec, normalized.Subject, &normalized, names,
		s.policyLaunchTargetResolver())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	req.Reasons = loosening
	handle := strings.TrimSpace(body.DecisionID)
	// A non-empty requestId is an idempotency key: an identical document already
	// stored with no handle supplied is the applied result of the same request,
	// not a new write. Return it unchanged without bumping the revision. When a
	// handle is supplied it still goes through verification below (a self-minted
	// or mismatched handle is never accepted just because the state matches).
	if handle == "" && strings.TrimSpace(body.RequestID) != "" && existingRecord != nil &&
		samePolicyDocument(*existingRecord, normalized) {
		writeJSON(w, http.StatusOK, map[string]any{
			"policy": s.permissionPolicyViewOf(*existingRecord), "created": false, "replayed": true,
		})
		return
	}
	var (
		consentDecisionID uuid.UUID
		approvedBy        string
	)
	if handle != "" {
		if _, valid := policyHandleUUID(handle); !valid {
			// A malformed handle never reaches the broker and is never echoed.
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "set", normalized.UpdatedReason,
				policyCodeInvalid, "", "the consent handle is not a decision id", "", false, http.StatusForbidden,
				map[string]any{"hint": "send the request without a decisionId to open a new approval question"})
			return
		}
		if s.cfg.Decisions == nil {
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "set", normalized.UpdatedReason,
				policyCodeUnavailable, "", "policy consent requires the decision broker, which is not wired", "", false,
				http.StatusServiceUnavailable, nil)
			return
		}
		verified, verifyErr := policyconsent.Verify(r.Context(), s.cfg.Decisions, req, handle)
		if verifyErr != nil {
			// An already-applied approval replay: the stored row equals the
			// candidate and the handle verifies against the before-revision one
			// step earlier. Return the stored row without bumping.
			if existingRecord != nil && samePolicyDocument(*existingRecord, normalized) {
				replayReq := appliedReplayRequest(req, *existingRecord)
				if _, replayErr := policyconsent.Verify(r.Context(), s.cfg.Decisions, replayReq, handle); replayErr == nil {
					writeJSON(w, http.StatusOK, map[string]any{
						"policy": s.permissionPolicyViewOf(*existingRecord), "created": false, "replayed": true,
					})
					return
				}
			}
			s.policyConsentRefusal(w, r, storeSeam, tenantID, principal, req, "set", normalized.UpdatedReason, handle, verifyErr)
			return
		}
		consentDecisionID = verified.DecisionID
		approvedBy = verified.AnsweredBy
	} else if len(loosening) > 0 {
		if s.cfg.Decisions == nil {
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "set", normalized.UpdatedReason,
				policyCodeUnavailable, "", "policy consent requires the decision broker, which is not wired", "", false,
				http.StatusServiceUnavailable, nil)
			return
		}
		decision, openErr := policyconsent.Open(r.Context(), s.cfg.Decisions, req)
		if openErr != nil {
			switch {
			case errors.Is(openErr, policyconsent.ErrUnavailable):
				s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "set", normalized.UpdatedReason,
					policyCodeUnavailable, "", "policy consent requires the decision broker, which is not wired", "", false,
					http.StatusServiceUnavailable, nil)
			case errors.Is(openErr, policyconsent.ErrConflict):
				s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "set", normalized.UpdatedReason,
					policyCodeConflict, "", "the policy consent request conflicts with an existing approval decision", "", false,
					http.StatusConflict, map[string]any{
						"hint": "start a new loosening request with a different requestId (or omit requestId) and reuse the same candidate document",
					})
			default:
				writeErr(w, http.StatusInternalServerError, openErr)
			}
			return
		}
		decisionID := decision.DecisionID
		switch decision.Status {
		case harnessext.DecisionOpen:
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "set", normalized.UpdatedReason,
				policyCodePending, string(decision.Status),
				"the policy write loosens the effective executable view and requires operator approval",
				decisionID, true, http.StatusForbidden,
				map[string]any{
					"decision": policyApprovalDecisionView(decision),
					"hint":     "answer the approval decision as a human holding shell.exec.policy, then repeat this request with the same requestId and decisionId",
				})
			return
		case harnessext.DecisionAnswered:
			if decision.Answer != nil && decision.Answer.OptionID == policyconsent.AllowOption {
				s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "set", normalized.UpdatedReason,
					policyCodePending, string(decision.Status),
					"the policy write loosens the effective executable view and its approval decision is already answered allow",
					decisionID, true, http.StatusForbidden,
					map[string]any{
						"decision": policyApprovalDecisionView(decision),
						"hint":     "the approval decision is already answered allow; repeat this request with the same requestId and decisionId",
					})
				return
			}
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "set", normalized.UpdatedReason,
				policyCodeDenied, string(decision.Status), "the operator denied the policy loosening approval",
				decisionID, false, http.StatusForbidden,
				map[string]any{
					"hint": "the approval decision is terminal; start a new loosening request with a different requestId (or omit requestId) and do not reuse this decisionId",
				})
			return
		case harnessext.DecisionTimedOut, harnessext.DecisionCancelled:
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "set", normalized.UpdatedReason,
				policyCodeExpired, string(decision.Status), "the policy loosening approval expired or was cancelled",
				decisionID, false, http.StatusForbidden,
				map[string]any{
					"hint": "the approval decision is terminal; start a new loosening request with a different requestId (or omit requestId) and do not reuse this decisionId",
				})
			return
		default:
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "set", normalized.UpdatedReason,
				policyCodeInvalid, string(decision.Status), "the policy loosening approval is not usable",
				decisionID, false, http.StatusForbidden, nil)
			return
		}
	}

	record := store.PermissionPolicyRecord{
		ID: recordID, TenantID: tenantID, Kind: normalized.Kind,
		SubjectKind: normalized.Subject.Kind, SubjectID: normalized.Subject.ID,
		Policy:    execpolicy.Policy{Default: normalized.Default, Rules: normalized.Rules},
		CreatedBy: normalized.CreatedBy, UpdatedBy: normalized.UpdatedBy,
		UpdatedReason:     normalized.UpdatedReason,
		ConsentDecisionID: consentDecisionID, ApprovedBy: approvedBy,
	}
	stored, created, err := storeSeam.UpsertPermissionPolicyCAS(r.Context(), record, beforeRevision)
	if err != nil {
		// A concurrent replay of the same approved change may have won the CAS,
		// or the row moved: recognize the exact already-applied state once more.
		if handle != "" && (errors.Is(err, store.ErrPermissionPolicyRevisionConflict) || errors.Is(err, store.ErrPermissionPolicyExists)) {
			if current, currentFound, lookupErr := storeSeam.GetPermissionPolicy(r.Context(), tenantID, normalized.Kind,
				normalized.Subject.Kind, normalized.Subject.ID); lookupErr == nil && currentFound &&
				samePolicyDocument(current, normalized) {
				replayReq := appliedReplayRequest(req, current)
				if _, replayErr := policyconsent.Verify(r.Context(), s.cfg.Decisions, replayReq, handle); replayErr == nil {
					writeJSON(w, http.StatusOK, map[string]any{
						"policy": s.permissionPolicyViewOf(current), "created": false, "replayed": true,
					})
					return
				}
			}
		}
		writePolicyStoreConflict(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	s.identityChanged(tenantID, IdentityEventPermissions)
	writeJSON(w, status, map[string]any{"policy": s.permissionPolicyViewOf(stored), "created": created})
}

func (s *Server) deletePermissionPolicy(w http.ResponseWriter, r *http.Request) {
	storeSeam, ok := s.permissionPolicyReady(w)
	if !ok {
		return
	}
	principal, tenantID, ok := s.requireKey(w, r, access.KeyShellExecPolicy)
	if !ok {
		return
	}
	policyID, ok := pathUUID(w, r, "id", "invalid_policy_id")
	if !ok {
		return
	}
	record, err := storeSeam.GetPermissionPolicyByID(r.Context(), tenantID, policyID)
	if err != nil {
		writePermissionPolicyStoreError(w, err)
		return
	}
	var names []string
	if roots := s.cfg.PolicyExecutableRoots; roots != nil {
		names = resolvableExecutableNames(roots)
	}
	subject := access.PolicySubject{Kind: record.SubjectKind, ID: record.SubjectID}
	chain, err := s.policyChainForSubject(r.Context(), tenantID, subject)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	query := r.URL.Query()
	reason := strings.TrimSpace(query.Get("reason"))
	requestID := strings.TrimSpace(query.Get("requestId"))
	decisionHandle := strings.TrimSpace(query.Get("decisionId"))
	if decisionHandle == "" {
		decisionHandle = strings.TrimSpace(query.Get("consent"))
	}
	var deleteBody struct {
		RequestID  string `json:"requestId,omitempty"`
		DecisionID string `json:"decisionId,omitempty"`
		Reason     string `json:"reason,omitempty"`
	}
	if err := decodeBody(w, r, s.cfg.MaxBody, &deleteBody); err != nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if requestID == "" {
		requestID = strings.TrimSpace(deleteBody.RequestID)
	}
	if decisionHandle == "" {
		decisionHandle = strings.TrimSpace(deleteBody.DecisionID)
	}
	if reason == "" {
		reason = strings.TrimSpace(deleteBody.Reason)
	}
	loosening, err := access.DescribeLoosening(r.Context(), policySourceAdapter{source: storeSeam},
		chain, store.PermissionPolicyKindShellHostExec, subject, nil, names,
		s.policyLaunchTargetResolver())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	req := policyconsent.Request{
		TenantID: tenantID, Action: policyconsent.ActionDelete,
		CallerAccountID: principal.AccountID, CallerBotID: principal.BotID,
		Kind: store.PermissionPolicyKindShellHostExec, Subject: subject, Candidate: nil,
		PolicyID: policyID, BeforeRevision: record.Revision,
		RequestID: requestID, Reasons: loosening,
	}
	var consentDecisionID uuid.UUID
	approvedBy := ""
	if decisionHandle != "" {
		if _, valid := policyHandleUUID(decisionHandle); !valid {
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "delete", reason,
				policyCodeInvalid, "", "the consent handle is not a decision id", "", false, http.StatusForbidden,
				map[string]any{"hint": "send the request without a decisionId to open a new approval question"})
			return
		}
		if s.cfg.Decisions == nil {
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "delete", reason,
				policyCodeUnavailable, "", "policy consent requires the decision broker, which is not wired", "", false,
				http.StatusServiceUnavailable, nil)
			return
		}
		verified, verifyErr := policyconsent.Verify(r.Context(), s.cfg.Decisions, req, decisionHandle)
		if verifyErr != nil {
			s.policyConsentRefusal(w, r, storeSeam, tenantID, principal, req, "delete", reason, decisionHandle, verifyErr)
			return
		}
		consentDecisionID = verified.DecisionID
		approvedBy = verified.AnsweredBy
	} else if len(loosening) > 0 {
		if s.cfg.Decisions == nil {
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "delete", reason,
				policyCodeUnavailable, "", "policy consent requires the decision broker, which is not wired", "", false,
				http.StatusServiceUnavailable, nil)
			return
		}
		decision, openErr := policyconsent.Open(r.Context(), s.cfg.Decisions, req)
		if openErr != nil {
			switch {
			case errors.Is(openErr, policyconsent.ErrUnavailable):
				s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "delete", reason,
					policyCodeUnavailable, "", "policy consent requires the decision broker, which is not wired", "", false,
					http.StatusServiceUnavailable, nil)
			case errors.Is(openErr, policyconsent.ErrConflict):
				s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "delete", reason,
					policyCodeConflict, "", "the policy consent request conflicts with an existing approval decision", "", false,
					http.StatusConflict, map[string]any{
						"hint": "start a new loosening request with a different requestId (or omit requestId) and repeat the same delete",
					})
			default:
				writeErr(w, http.StatusInternalServerError, openErr)
			}
			return
		}
		decisionID := decision.DecisionID
		switch decision.Status {
		case harnessext.DecisionOpen:
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "delete", reason,
				policyCodePending, string(decision.Status),
				"the policy write loosens the effective executable view and requires operator approval",
				decisionID, true, http.StatusForbidden,
				map[string]any{
					"decision": policyApprovalDecisionView(decision),
					"hint":     "answer the approval decision as a human holding shell.exec.policy, then repeat this request with the same requestId and decisionId",
				})
			return
		case harnessext.DecisionAnswered:
			if decision.Answer != nil && decision.Answer.OptionID == policyconsent.AllowOption {
				s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "delete", reason,
					policyCodePending, string(decision.Status),
					"the policy write loosens the effective executable view and its approval decision is already answered allow",
					decisionID, true, http.StatusForbidden,
					map[string]any{
						"decision": policyApprovalDecisionView(decision),
						"hint":     "the approval decision is already answered allow; repeat this request with the same requestId and decisionId",
					})
				return
			}
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "delete", reason,
				policyCodeDenied, string(decision.Status), "the operator denied the policy loosening approval",
				decisionID, false, http.StatusForbidden,
				map[string]any{
					"hint": "the approval decision is terminal; start a new loosening request with a different requestId (or omit requestId) and do not reuse this decisionId",
				})
			return
		case harnessext.DecisionTimedOut, harnessext.DecisionCancelled:
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "delete", reason,
				policyCodeExpired, string(decision.Status), "the policy loosening approval expired or was cancelled",
				decisionID, false, http.StatusForbidden,
				map[string]any{
					"hint": "the approval decision is terminal; start a new loosening request with a different requestId (or omit requestId) and do not reuse this decisionId",
				})
			return
		default:
			s.writePolicyRefusal(w, r, storeSeam, tenantID, principal, req, "delete", reason,
				policyCodeInvalid, string(decision.Status), "the policy loosening approval is not usable",
				decisionID, false, http.StatusForbidden, nil)
			return
		}
	}
	if err := storeSeam.DeletePermissionPolicyApprovedIfRevision(r.Context(), tenantID, policyID, record.Revision,
		principal.AccountID, reason, consentDecisionID, approvedBy); err != nil {
		writePolicyStoreConflict(w, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventPermissions)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "policyId": policyID.String()})
}

// policyAncestorStore is the optional identity read seam used to resolve the
// ancestors of a bot or session policy subject (change keel-bash-host-exec,
// #621; S3 task 3.4). *store.Store satisfies it; a fake store without identity
// reads keeps the S1 subject+tenant chain.
type policyAncestorStore interface {
	GetBot(ctx context.Context, tenantID uuid.UUID, botID string) (store.BotRecord, error)
	GetProfile(ctx context.Context, tenantID, profileID uuid.UUID) (store.ProfileRecord, error)
	GetSessionOwnership(ctx context.Context, tenantID, sessionID uuid.UUID) (store.SessionOwnership, error)
	SessionOwnerAccount(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, bool, error)
}

// policyChainForSubject resolves the effective chain of a policy subject from
// durable identity/session ownership: session → bot → account → tenant. An
// ancestor row that does not exist is skipped (the scope has no policy); a real
// read error fails the request closed so a loosening comparison never runs on a
// partial chain. The subject existence is not required for bot/session/account
// (a policy may be pre-seeded for an identity created later); the tenant subject
// id is validated to equal the request tenant in ValidatePermissionPolicy.
func (s *Server) policyChainForSubject(ctx context.Context, tenantID uuid.UUID, subject access.PolicySubject) (access.PolicyChain, error) {
	chain := access.PolicyChain{TenantID: tenantID}
	ancestors, _ := any(s.cfg.PermissionPolicies).(policyAncestorStore)
	switch subject.Kind {
	case execpolicy.SubjectBot:
		chain.BotID = subject.ID
		if ancestors != nil {
			bot, err := ancestors.GetBot(ctx, tenantID, subject.ID)
			switch {
			case err == nil:
				if profile, profileErr := ancestors.GetProfile(ctx, tenantID, bot.ProfileID); profileErr == nil {
					chain.AccountID = profile.AccountID
				} else if !errors.Is(profileErr, store.ErrNotFound) {
					return access.PolicyChain{}, fmt.Errorf("resolve policy subject profile: %w", profileErr)
				}
			case !errors.Is(err, store.ErrNotFound):
				return access.PolicyChain{}, fmt.Errorf("resolve policy subject bot: %w", err)
			}
		}
	case execpolicy.SubjectAccount:
		if parsed, err := uuid.Parse(subject.ID); err == nil {
			chain.AccountID = parsed
		}
	case execpolicy.SubjectSession:
		if parsed, err := uuid.Parse(subject.ID); err == nil {
			chain.SessionID = parsed
		}
		if ancestors != nil && chain.SessionID != uuid.Nil {
			ownership, err := ancestors.GetSessionOwnership(ctx, tenantID, chain.SessionID)
			switch {
			case err == nil:
				chain.BotID = ownership.BotID
				chain.AccountID = ownership.AccountID
				if chain.AccountID == uuid.Nil {
					if owner, found, ownerErr := ancestors.SessionOwnerAccount(ctx, tenantID, chain.SessionID); ownerErr == nil && found {
						chain.AccountID = owner
					} else if ownerErr != nil && !errors.Is(ownerErr, store.ErrNotFound) {
						return access.PolicyChain{}, fmt.Errorf("resolve policy subject session owner: %w", ownerErr)
					}
				}
			case !errors.Is(err, store.ErrNotFound):
				return access.PolicyChain{}, fmt.Errorf("resolve policy subject session: %w", err)
			}
		}
	}
	return chain, nil
}

// resolvableExecutableNames lists the executable basenames present in the
// deployment host executable roots in PATH order (the resolvable names the
// loosening comparison covers).
func resolvableExecutableNames(roots []string) []string {
	resolver := hostcmd.NewResolver(roots, nil)
	seen := make(map[string]bool)
	var names []string
	for _, root := range resolver.HostExecutableRoots() {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if seen[name] || entry.IsDir() {
				continue
			}
			if _, err := resolver.ResolveExecutable(filepath.Join(root, name)); err != nil {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}

func writePermissionPolicyValidationError(w http.ResponseWriter, err error) {
	// A validation detail from hostcmd may embed the deployment's absolute host
	// root/executable path; the tenant-facing 400 names the basename only.
	// Typed executable-selector refusals (ambiguous, outside root, forbidden
	// root, invalid, unsupported) carry a stable `reason` token so a client
	// can tell a disambiguation failure from a structural one.
	if _, reason, ok := access.ExecutableSelectorRefusal(err); ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  access.RedactHostPaths(err.Error()),
			"code":   "invalid_policy",
			"reason": reason,
		})
		return
	}
	var validation *execpolicy.ValidationError
	switch {
	case errors.As(err, &validation):
		writeIdentityError(w, http.StatusBadRequest, "invalid_policy",
			access.RedactHostPaths(validation.Detail))
	case errors.Is(err, access.ErrInvalidGrant):
		writeIdentityError(w, http.StatusBadRequest, "invalid_policy",
			access.RedactHostPaths(err.Error()))
	default:
		writeIdentityError(w, http.StatusBadRequest, "invalid_policy",
			access.RedactHostPaths(err.Error()))
	}
}

func writePermissionPolicyStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrPermissionPolicyNotFound):
		writeIdentityError(w, http.StatusNotFound, "policy_not_found", "permission policy not found")
	case errors.Is(err, store.ErrPermissionPolicyExists):
		writeIdentityError(w, http.StatusConflict, "policy_exists", "a permission policy already exists for this subject and kind")
	case errors.Is(err, store.ErrInvalid):
		writeIdentityError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeStoreError(w, err)
	}
}
