package main

// `keel permission policy list|show|set|delete`: the executable permission
// policy operator CLI (change keel-bash-host-exec, #621; Slice S3, task 3.2).
//
// It is a thin HTTP client of /v1/permission-policies and
// /v1/policy-approvals: the server owns validation, the loosening comparison,
// the durable approval decision and the audit trail. The CLI adds no policy
// rule of its own; it translates flags to the typed write request, preserves
// the server's codes (including `policy_not_approved` with its decision id and
// `consentRequired`), and maps a pending consent to exit 3.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/modulecli"
)

func runPermissionCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		permissionUsage(stderr)
		return 2
	}
	switch strings.TrimSpace(args[0]) {
	case "help", "--help", "-h":
		permissionUsage(stdout)
		return 0
	}
	// The closed module table owns the grammar for `permission policy ...`; an
	// unknown verb/usage error is exit 2 before any request. The operator host
	// keeps --help readable.
	registry := modulecli.New(modulecli.ReadOnlyCommands()...)
	return registry.Dispatch(context.Background(), "permission", args, modulecli.Env{
		DefaultServer: envOr("KEEL_SERVE_ADDR", defaultServeAddr),
		NewPermissionPolicy: func(server string) (modulecli.PermissionPolicyWriter, error) {
			client, err := newCLIClient(server)
			if err != nil {
				return nil, err
			}
			return &permissionPolicyHTTPWriter{client: client}, nil
		},
	}, modulecli.IO{Stdout: stdout, Stderr: stderr})
}

func permissionUsage(w io.Writer) {
	fmt.Fprint(w, `keel permission — manage executable host policies over a running keel serve

Usage:
  keel permission policy list [--subject-kind <kind>] [--subject-id <id>] [--kind <kind>] [--json|--ids]
  keel permission policy show <policyId> [--json]
  keel permission policy set --subject-kind <kind> --subject-id <id> --default allow|deny
                             [--kind <kind>] [--rule <mode,name=..> ...] [--rules-json <json>]
                             [--reason <text>] [--request-id <id>] [--consent <decisionId>]
                             [--no-wait] [--json]
  keel permission policy delete <policyId> [--reason <text>] [--request-id <id>]
                                 [--consent <decisionId>] [--no-wait] [--json]

Every policy verb requires shell.exec.policy. A write that widens the effective
executable view opens a durable operator approval question and exits 3 with the
decision id (consentRequired:true, answerUrl); a human holding shell.exec.policy
answers it at POST /v1/policy-approvals/{decisionId}, then the same command with
the same --request-id and --consent <decisionId> applies the change once.
--no-wait is accepted (the CLI never blocks on an open decision; exit 3 is
immediate pending behavior). A terminal refusal (denied, expired, invalid
handle) exits 1 with its own code.

Common flags:
  --server <addr>           keel serve address (default $KEEL_SERVE_ADDR or 127.0.0.1:13750)
  --username <name>         account login name (default $KEEL_ACCOUNT_USERNAME)
  --password-file <path>    read the account password from a file
  --json                    print raw JSON instead of a table
`)
}

// permissionPolicyHTTPWriter is the operator host's transport: one HTTP request
// per policy verb against /v1/permission-policies.
type permissionPolicyHTTPWriter struct {
	client *cliClient
}

func (w *permissionPolicyHTTPWriter) ListPermissionPolicies(_ context.Context, request modulecli.PermissionPolicyListRequest) ([]modulecli.PermissionPolicyRow, error) {
	query := url.Values{}
	if request.Kind != "" {
		query.Set("kind", request.Kind)
	}
	if request.SubjectKind != "" {
		query.Set("subjectKind", request.SubjectKind)
	}
	if request.SubjectID != "" {
		query.Set("subjectId", request.SubjectID)
	}
	path := "/v1/permission-policies"
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var answer struct {
		Policies []modulecli.PermissionPolicyRow `json:"policies"`
	}
	if err := w.client.do(http.MethodGet, path, nil, &answer); err != nil {
		return nil, moduleCLIError(err)
	}
	return answer.Policies, nil
}

func (w *permissionPolicyHTTPWriter) ShowPermissionPolicy(_ context.Context, id string) (modulecli.PermissionPolicyRow, error) {
	var answer struct {
		Policy modulecli.PermissionPolicyRow `json:"policy"`
	}
	if err := w.client.do(http.MethodGet, "/v1/permission-policies/"+url.PathEscape(strings.TrimSpace(id)), nil, &answer); err != nil {
		return modulecli.PermissionPolicyRow{}, moduleCLIError(err)
	}
	return answer.Policy, nil
}

func (w *permissionPolicyHTTPWriter) SetPermissionPolicy(_ context.Context, request modulecli.PermissionPolicyWriteRequest) (modulecli.PermissionPolicyRow, bool, error) {
	if request.Subject == nil {
		return modulecli.PermissionPolicyRow{}, false, &modulecli.Error{Code: "internal_error", Message: "policy set requires a subject"}
	}
	body := map[string]any{
		"subject": request.Subject, "kind": request.Kind, "default": request.Default,
		"reason": request.Reason,
	}
	if len(request.Rules) > 0 {
		body["rules"] = request.Rules
	}
	if request.RequestID != "" {
		body["requestId"] = request.RequestID
	}
	if request.Consent != "" {
		body["decisionId"] = request.Consent
	}
	var answer struct {
		Policy  modulecli.PermissionPolicyRow `json:"policy"`
		Created bool                          `json:"created"`
	}
	if err := w.client.do(http.MethodPut, "/v1/permission-policies", body, &answer); err != nil {
		return modulecli.PermissionPolicyRow{}, false, policyCLIError(err)
	}
	return answer.Policy, answer.Created, nil
}

func (w *permissionPolicyHTTPWriter) DeletePermissionPolicy(_ context.Context, request modulecli.PermissionPolicyWriteRequest) error {
	query := url.Values{}
	if request.Reason != "" {
		query.Set("reason", request.Reason)
	}
	if request.RequestID != "" {
		query.Set("requestId", request.RequestID)
	}
	if request.Consent != "" {
		query.Set("decisionId", request.Consent)
	}
	path := "/v1/permission-policies/" + url.PathEscape(strings.TrimSpace(request.PolicyID))
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	if err := w.client.do(http.MethodDelete, path, nil, nil); err != nil {
		return policyCLIError(err)
	}
	return nil
}

func (w *permissionPolicyHTTPWriter) AnswerPermissionPolicyApproval(_ context.Context, decisionID, option, reason string) error {
	path := "/v1/policy-approvals/" + url.PathEscape(strings.TrimSpace(decisionID))
	if err := w.client.do(http.MethodPost, path, map[string]any{"optionId": option, "text": reason}, nil); err != nil {
		return moduleCLIError(err)
	}
	return nil
}

// policyCLIError maps a policy write refusal to the module envelope: a 403
// policy_not_approved pending consent becomes the typed approval error (so the
// dispatcher exits 3 with the decision id and consentRequired), while every
// other layer code (forbidden with requiredKey, invalid_policy, policy_not_found,
// conflict) is preserved unchanged.
func policyCLIError(err error) error {
	moduleErr := moduleCLIError(err)
	typed, ok := moduleErr.(*modulecli.Error)
	if !ok || typed.Code != "policy_not_approved" {
		return moduleErr
	}
	var refusal *apiError
	if !anAPIError(err, &refusal) {
		return typed
	}
	// Only an open, unanswered question is the pending exit-3 contract; a
	// refusal the server marked terminal (consentRequired false/absent) stays
	// an ordinary exit-1 error with its own code.
	if !refusal.ConsentRequired {
		return &modulecli.Error{
			Code: typed.Code, Message: typed.Message, Hint: typed.Hint,
			DecisionID: refusal.DecisionID, Reasons: access.RedactReasons(refusal.Reasons), AnswerURL: refusal.AnswerURL,
		}
	}
	return &modulecli.PermissionPolicyApproval{
		DecisionID: refusal.DecisionID, ConsentRequired: true, Reasons: access.RedactReasons(refusal.Reasons),
		AnswerURL: refusal.AnswerURL, Code: typed.Code, Message: typed.Message,
	}
}

func anAPIError(err error, out **apiError) bool {
	if refusal, ok := err.(*apiError); ok {
		*out = refusal
		return true
	}
	return false
}

// moduleCLIError is in project_cli.go; the policy transport uses it plus the
// pending-consent mapping above.
var _ modulecli.PermissionPolicyWriter = (*permissionPolicyHTTPWriter)(nil)
