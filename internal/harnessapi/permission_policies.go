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
	DeletePermissionPolicy(ctx context.Context, tenantID, policyID uuid.UUID, actor uuid.UUID, reason string) error
	DeletePermissionPolicyApproved(ctx context.Context, tenantID, policyID uuid.UUID, actor uuid.UUID, reason string, consentDecisionID uuid.UUID, approvedBy string) error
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

func permissionPolicyViewOf(record store.PermissionPolicyRecord) permissionPolicyView {
	rules := record.Policy.Rules
	if rules == nil {
		rules = []execpolicy.Rule{}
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

// policyCheckExecutable validates an executable selector through the shared
// hostcmd resolver built from the deployment's host executable roots. The
// handler holds no catalog of its own: the roots come from the server's
// deployment facts. When no resolver is wired (a test or an assembly without
// host roots), any executable selector is refused fail-closed.
func (s *Server) policyExecutableChecker() func(index int, path string) (string, error) {
	if s.cfg.PolicyExecutableRoots == nil {
		return nil
	}
	resolver := hostcmd.NewResolver(s.cfg.PolicyExecutableRoots, s.cfg.PolicyForbiddenRoots)
	return func(_ int, path string) (string, error) {
		return resolver.ResolveExecutable(path)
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
		views = append(views, permissionPolicyViewOf(record))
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
	writeJSON(w, http.StatusOK, map[string]any{"policy": permissionPolicyViewOf(record)})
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

// putPermissionPolicy upserts a policy by (subject, kind). It validates the
// document through internal/access (shared execpolicy language + subject rules),
// refuses a loosening write with 403 policy_not_approved (the consent handle is
// S3 task 3.1; this slice never accepts an un-approved loosening), writes the
// row with revision increment and audit, and returns the stored row.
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
	if err != nil {
		writePermissionPolicyValidationError(w, err)
		return
	}

	// Loosening baseline: compare the subject's effective chain before vs after
	// (the candidate replacing the subject's row) over every resolvable
	// executable name. A widening write requires an operator-bound consent
	// handle: the server opens a durable approval decision on first attempt and
	// applies the change only after a human holding shell.exec.policy answers
	// allow, replays the same request with the same requestId and decisionId.
	// Tightening is direct. Every refusal is audited.
	var names []string
	if roots := s.cfg.PolicyExecutableRoots; roots != nil {
		names = resolvableExecutableNames(roots)
	}
	chain, err := s.policyChainForSubject(r.Context(), tenantID, normalized.Subject)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	loosening, err := access.DescribeLoosening(r.Context(), policySourceAdapter{source: storeSeam},
		chain, store.PermissionPolicyKindShellHostExec, normalized.Subject, &normalized, names)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	policyID := uuid.New()
	var beforeRevision int64
	if existing, found, lookupErr := storeSeam.GetPermissionPolicy(r.Context(), tenantID, normalized.Kind,
		normalized.Subject.Kind, normalized.Subject.ID); lookupErr != nil {
		writePermissionPolicyStoreError(w, lookupErr)
		return
	} else if found {
		policyID = existing.ID
		beforeRevision = existing.Revision
	}
	var consentDecisionID uuid.UUID
	approvedBy := ""
	if len(loosening) > 0 {
		decisionID, approvedActor, allowed := s.authorizePolicyLoosening(w, r, storeSeam, tenantID, principal,
			policyconsent.Request{
				TenantID: tenantID, Action: policyconsent.ActionSet,
				CallerAccountID: principal.AccountID, CallerBotID: principal.BotID,
				Kind: normalized.Kind, Subject: normalized.Subject, Candidate: &normalized,
				PolicyID: policyID, BeforeRevision: beforeRevision,
				RequestID: body.RequestID, Reasons: loosening,
			},
			"set", body.DecisionID, normalized.UpdatedReason)
		if !allowed {
			return
		}
		consentDecisionID = decisionID
		approvedBy = approvedActor
	}

	record, created, err := storeSeam.UpsertPermissionPolicy(r.Context(), store.PermissionPolicyRecord{
		ID: policyID, TenantID: tenantID, Kind: normalized.Kind,
		SubjectKind: normalized.Subject.Kind, SubjectID: normalized.Subject.ID,
		Policy:    execpolicy.Policy{Default: normalized.Default, Rules: normalized.Rules},
		CreatedBy: normalized.CreatedBy, UpdatedBy: normalized.UpdatedBy,
		UpdatedReason:     normalized.UpdatedReason,
		ConsentDecisionID: consentDecisionID, ApprovedBy: approvedBy,
	})
	if err != nil {
		writePermissionPolicyStoreError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	s.identityChanged(tenantID, IdentityEventPermissions)
	writeJSON(w, status, map[string]any{"policy": permissionPolicyViewOf(record), "created": created})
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
	// Deleting a row is a loosening only when it widens at least one resolvable
	// name (the removed row replaced by absence); otherwise it is neutral.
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
		chain, store.PermissionPolicyKindShellHostExec, subject, nil, names)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	var consentDecisionID uuid.UUID
	approvedBy := ""
	if len(loosening) > 0 {
		decisionID, approvedActor, allowed := s.authorizePolicyLoosening(w, r, storeSeam, tenantID, principal,
			policyconsent.Request{
				TenantID: tenantID, Action: policyconsent.ActionDelete,
				CallerAccountID: principal.AccountID, CallerBotID: principal.BotID,
				Kind: store.PermissionPolicyKindShellHostExec, Subject: subject, Candidate: nil,
				PolicyID: policyID, BeforeRevision: record.Revision,
				RequestID: requestID, Reasons: loosening,
			},
			"delete", decisionHandle, reason)
		if !allowed {
			return
		}
		consentDecisionID = decisionID
		approvedBy = approvedActor
	}
	if err := storeSeam.DeletePermissionPolicyApproved(r.Context(), tenantID, policyID, principal.AccountID, reason, consentDecisionID, approvedBy); err != nil {
		writePermissionPolicyStoreError(w, err)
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
// partial chain.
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

// authorizePolicyLoosening owns the operator consent flow of one widening
// policy write (change keel-bash-host-exec, #621; S3 task 3.1). It returns the
// approved decision id and approver attribution only when handle is an answered
// allow decision bound to this exact change and caller; otherwise it writes the
// typed refusal (403 policy_not_approved with decisionId and
// consentRequired:true when the question is open, or the terminal refusal) and
// audits the refusal, returning allowed=false. The first request without a
// handle opens the durable question; a handle minted by the caller is refused.
func (s *Server) authorizePolicyLoosening(w http.ResponseWriter, r *http.Request, storeSeam PermissionPolicyStore,
	tenantID uuid.UUID, principal access.Principal, req policyconsent.Request,
	action, handle, reason string) (uuid.UUID, string, bool) {
	refusalDetail := func(decisionID string, status harnessext.DecisionStatus, extraReason string) map[string]any {
		detail := map[string]any{
			"action":          "refused_" + action,
			"kind":            req.Kind,
			"subject_kind":    req.Subject.Kind,
			"subject_id":      req.Subject.ID,
			"before_revision": req.BeforeRevision,
			"reasons":         req.Reasons,
		}
		if strings.TrimSpace(req.RequestID) != "" {
			detail["request_id"] = strings.TrimSpace(req.RequestID)
		}
		if reason := strings.TrimSpace(reason); reason != "" {
			detail["reason"] = reason
		}
		if decisionID != "" {
			detail["decision_id"] = decisionID
		}
		if status != "" {
			detail["decision_status"] = string(status)
		}
		if extraReason != "" {
			detail["refusal_reason"] = extraReason
		}
		return detail
	}
	writeRefusal := func(decisionID string, status harnessext.DecisionStatus, extraReason, message string, body map[string]any) {
		s.recordPolicyRefusal(r, storeSeam, tenantID, principal.AccountID, refusalDetail(decisionID, status, extraReason))
		body["error"] = message
		body["code"] = "policy_not_approved"
		body["reasons"] = req.Reasons
		if decisionID != "" {
			body["decisionId"] = decisionID
		}
		body["consentRequired"] = true
		writeJSON(w, http.StatusForbidden, body)
	}
	trimmedHandle := strings.TrimSpace(handle)
	if trimmedHandle == "" {
		if s.cfg.Decisions == nil {
			writeRefusal("", "", "the decision broker is not wired",
				"the policy write loosens the effective executable view and requires operator approval, but decisions are not wired",
				map[string]any{})
			return uuid.Nil, "", false
		}
		decision, err := policyconsent.Open(r.Context(), s.cfg.Decisions, req)
		if err != nil {
			if errors.Is(err, policyconsent.ErrUnavailable) {
				writeRefusal("", "", err.Error(),
					"the policy write loosens the effective executable view and requires operator approval, but decisions are not wired",
					map[string]any{})
				return uuid.Nil, "", false
			}
			writeErr(w, http.StatusInternalServerError, err)
			return uuid.Nil, "", false
		}
		writeRefusal(decision.DecisionID, decision.Status, "no consent handle supplied",
			"the policy write loosens the effective executable view and requires operator approval",
			map[string]any{
				"decision":        decision,
				"consentRequired": true,
				"answerUrl":       s.policyApprovalAnswerURL(decision.DecisionID),
				"hint":            "answer the approval decision as a human holding shell.exec.policy, then repeat this request with the same requestId and decisionId",
			})
		return uuid.Nil, "", false
	}
	if s.cfg.Decisions == nil {
		writeRefusal(trimmedHandle, "", "the decision broker is not wired",
			"the policy write loosens the effective executable view and requires operator approval, but decisions are not wired",
			map[string]any{})
		return uuid.Nil, "", false
	}
	verified, err := policyconsent.Verify(r.Context(), s.cfg.Decisions, req, trimmedHandle)
	if err != nil {
		status := harnessext.DecisionStatus("")
		if given, parseErr := uuid.Parse(trimmedHandle); parseErr == nil && given != uuid.Nil {
			if row, found := s.cfg.Decisions.Get(r.Context(), tenantID, policyconsent.Session(tenantID), given); found {
				status = row.Status
			}
		}
		extraReason := err.Error()
		if errors.Is(err, policyconsent.ErrNotApproved) {
			writeRefusal(trimmedHandle, status, extraReason,
				"the policy write loosens the effective executable view and requires operator approval: "+extraReason,
				map[string]any{})
			return uuid.Nil, "", false
		}
		writeErr(w, http.StatusInternalServerError, err)
		return uuid.Nil, "", false
	}
	return verified.DecisionID, verified.AnsweredBy, true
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
	var validation *execpolicy.ValidationError
	switch {
	case errors.As(err, &validation):
		code := "invalid_policy"
		if validation.Code == execpolicy.TenantGuardian {
			code = "invalid_policy"
		}
		writeIdentityError(w, http.StatusBadRequest, code, validation.Detail)
	case errors.Is(err, access.ErrInvalidGrant):
		writeIdentityError(w, http.StatusBadRequest, "invalid_policy", err.Error())
	default:
		writeIdentityError(w, http.StatusBadRequest, "invalid_policy", err.Error())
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
