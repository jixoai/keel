package harnessapi

// Operator approval routes for executable permission policy loosening (change
// keel-bash-host-exec, #621; Slice S3, tasks 3.1/3.4).
//
// A policy write that widens the effective executable view opens a durable
// decision over the shared harnessext.DecisionBroker (see internal/policyconsent).
// The decision lives in a tenant-derived synthetic session namespace, so it is
// read/answered through /v1/policy-approvals/{decisionId} rather than a chat
// session route:
//
//	GET  /v1/policy-approvals/{decisionId}                 read the question
//	POST /v1/policy-approvals/{decisionId} {"optionId":"allow"}  answer it
//
// Both routes require `shell.exec.policy`. Answering additionally requires an
// authenticated human principal: a machine key (Bot or service key) cannot
// approve a policy loosening, even when its account holds the key.

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/policyconsent"
	"github.com/jixoai/keel/internal/store"
)

func (s *Server) policyApprovalRoutes() {
	s.mux.HandleFunc("GET /v1/policy-approvals/{decisionId}", s.getPolicyApproval)
	s.mux.HandleFunc("POST /v1/policy-approvals/{decisionId}", s.answerPolicyApproval)
}

func policyApprovalIDFrom(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	decisionID, err := uuid.Parse(strings.TrimSpace(r.PathValue("decisionId")))
	if err != nil || decisionID == uuid.Nil {
		writeIdentityError(w, http.StatusBadRequest, "invalid_decision_id", "decisionId must be a UUID")
		return uuid.Nil, false
	}
	return decisionID, true
}

func (s *Server) getPolicyApproval(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireKey(w, r, access.KeyShellExecPolicy); !ok {
		return
	}
	if s.cfg.Decisions == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("decisions are not wired"))
		return
	}
	tenantID, _ := tenantFrom(w, r)
	decisionID, ok := policyApprovalIDFrom(w, r)
	if !ok {
		return
	}
	decision, found := s.cfg.Decisions.Get(r.Context(), tenantID, policyconsent.Session(tenantID), decisionID)
	if !found {
		writeIdentityError(w, http.StatusNotFound, "approval_not_found", "policy approval decision not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"decision": policyApprovalDecisionView(decision)})
}

func (s *Server) answerPolicyApproval(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.requireKey(w, r, access.KeyShellExecPolicy); !ok {
		return
	}
	if s.cfg.Decisions == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("decisions are not wired"))
		return
	}
	tenantID, _ := tenantFrom(w, r)
	decisionID, ok := policyApprovalIDFrom(w, r)
	if !ok {
		return
	}
	var body answerDecisionRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// Authorize the answer principal before looking up the decision, so a
	// machine key gets the same refusal whether or not the decision exists
	// (no 404-vs-403 existence oracle).
	actor, actorKind, allowed := s.authorizePolicyDecisionAnswer(w, r, tenantID)
	if !allowed {
		return
	}
	if _, found := s.cfg.Decisions.Get(r.Context(), tenantID, policyconsent.Session(tenantID), decisionID); !found {
		writeIdentityError(w, http.StatusNotFound, "approval_not_found", "policy approval decision not found")
		return
	}
	decision, duplicate, err := s.cfg.Decisions.Answer(r.Context(), harnessext.AnswerDecisionRequest{
		TenantID:   tenantID,
		SessionID:  policyconsent.Session(tenantID),
		DecisionID: decisionID,
		OptionID:   body.OptionID,
		Text:       body.Text,
		Skip:       body.Skip,
		QuestionID: body.QuestionID,
		Actor:      actor,
		ActorKind:  actorKind,
	})
	if err != nil {
		writeDecisionAnswerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, decisionAnswerBody(policyApprovalDecisionView(decision), duplicate))
}

// policyApprovalDecisionView projects a policy approval decision onto the
// tenant-visible surface: the prompt and question prompts never carry an
// absolute host path (design §3.5 / §6.7), including a pending row opened by an
// older build.
func policyApprovalDecisionView(decision harnessext.Decision) harnessext.Decision {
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

// authorizePolicyDecisionAnswer enforces "who may answer": a policy loosening
// approval must be answered by an authenticated human holding
// shell.exec.policy in the tenant. A machine key (bot or service) is refused
// outright even if its account holds the key. On success the returned actor and
// kind are recorded on the decision answer, which policyconsent.Verify later
// requires to be a human operator.
func (s *Server) authorizePolicyDecisionAnswer(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID) (string, string, bool) {
	edge, ok := auth.PrincipalFromContext(r.Context())
	if !ok || edge.AccountID == uuid.Nil {
		writeErr(w, http.StatusUnauthorized, errors.New("authentication required to answer a policy approval"))
		return "", "", false
	}
	if edge.IsMachine() {
		writeErr(w, http.StatusForbidden, errors.New("a machine key cannot approve a policy loosening"))
		return "", "", false
	}
	if edge.TenantID != uuid.Nil && edge.TenantID != tenantID {
		writeErr(w, http.StatusForbidden, errors.New("the answer principal belongs to another tenant"))
		return "", "", false
	}
	if s.cfg.Access == nil || nilInterface(s.cfg.Access) {
		writeErr(w, http.StatusServiceUnavailable, errors.New("the authorization surface is not wired"))
		return "", "", false
	}
	principal, err := s.cfg.Access.Principal(r.Context(), tenantID)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, errors.New("authentication required to answer a policy approval"))
		return "", "", false
	}
	granted, err := s.cfg.Access.Authorize(r.Context(), principal, access.KeyShellExecPolicy, access.Resource{TenantID: tenantID})
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("authorization is unavailable"))
		return "", "", false
	}
	if granted.Denied() {
		writeDenied(w, granted)
		return "", "", false
	}
	// The approver attribution is the authenticated account, never a
	// client-supplied header: X-Keel-Actor is advisory display text elsewhere,
	// but approved_by on a policy audit row must name the verified operator.
	return trimActor(edge.AccountID.String()), edge.Kind, true
}

// recordPolicyRefusal writes one `permission_policy.write` audit row with result
// "refused" for a loosening that lacked valid operator consent (change
// keel-bash-host-exec, #621; S3 task 3.1). The detail carries actor, subject,
// before revision, reasons and the approval decision facts; the policy row is
// untouched. When the store seam cannot record audit rows (a fake in a unit
// test), the refusal is logged instead of lost silently.
func (s *Server) recordPolicyRefusal(r *http.Request, storeSeam PermissionPolicyStore, tenantID uuid.UUID, actor uuid.UUID, detail map[string]any) {
	if auditor, ok := storeSeam.(interface {
		RecordAuthEvent(context.Context, store.AuthEvent) (int64, error)
	}); ok {
		event := store.AuthEvent{
			TenantID: tenantID, Kind: store.AuthEventPermissionPolicyWrite,
			Result: store.AuthResultRefused, Detail: detail,
		}
		if actor != uuid.Nil {
			actorCopy := actor
			event.ActorAccountID = &actorCopy
			event.Detail["actor_account_id"] = actor.String()
		}
		if _, err := auditor.RecordAuthEvent(r.Context(), event); err != nil {
			s.cfg.Logger.Warn("permission policy refusal audit write failed", "err", err)
		}
		return
	}
	s.cfg.Logger.Warn("permission policy refusal is not audited: the policy store cannot write audit rows", "detail", detail)
}

func (s *Server) policyApprovalAnswerURL(decisionID string) string {
	return "/v1/policy-approvals/" + decisionID
}
