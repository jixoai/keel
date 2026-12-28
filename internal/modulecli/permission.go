package modulecli

// Permission policy commands (change keel-bash-host-exec, #621; Slice S3, task
// 3.2): `permission policy list|show|set|delete`.
//
// The table exposes the four operator policy verbs behind `shell.exec.policy`
// (the HTTP surface enforces the key; the in-process host re-checks the same
// key through the same authorizer before calling the service). Reads forward
// the server's JSON document unchanged; writes follow the shared exit contract:
// a widening write without operator consent is a PendingFailure (exit 3) whose
// error document carries the decision id and `consentRequired:true`, and a
// re-run with --consent <decisionId> plus the same --request-id applies the
// approved change once.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/jixoai/keel/internal/access"
)

// PermissionPolicyRow is one policy row as GET /v1/permission-policies returns
// it. Field names are the product JSON names.
type PermissionPolicyRow struct {
	ID            string                  `json:"id"`
	Kind          string                  `json:"kind"`
	Subject       PermissionPolicySubject `json:"subject"`
	Default       string                  `json:"default"`
	Rules         []PermissionPolicyRule  `json:"rules"`
	Revision      int64                   `json:"revision"`
	CreatedBy     string                  `json:"createdBy,omitempty"`
	UpdatedBy     string                  `json:"updatedBy,omitempty"`
	UpdatedReason string                  `json:"updatedReason,omitempty"`
	CreatedAt     string                  `json:"createdAt"`
	UpdatedAt     string                  `json:"updatedAt"`
}

// PermissionPolicySubject names the policy subject (tenant|account|bot|session).
type PermissionPolicySubject struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// PermissionPolicyRule is one rule of a policy document.
type PermissionPolicyRule struct {
	Mode       string `json:"mode"`
	Name       string `json:"name,omitempty"`
	Pattern    string `json:"pattern,omitempty"`
	Alias      string `json:"alias,omitempty"`
	Executable string `json:"executable,omitempty"`
}

// PermissionPolicyListRequest is the list query sent to the server (server-side
// filters).
type PermissionPolicyListRequest struct {
	Kind        string
	SubjectKind string
	SubjectID   string
}

// PermissionPolicyWriteRequest is the Upsert/Delete request. For a set, Subject
// is non-nil with Default and Rules; for delete, only PolicyID is used.
type PermissionPolicyWriteRequest struct {
	Action    string
	PolicyID  string
	Subject   *PermissionPolicySubject
	Kind      string
	Default   string
	Rules     []PermissionPolicyRule
	Reason    string
	RequestID string
	Consent   string
}

// PermissionPolicyApproval is the pending-consent document a loosening refusal
// carries: the decision id is the operator consent handle (a human holding
// shell.exec.policy answers it at /v1/policy-approvals/{decisionId}). It
// satisfies error so transports can return it as the typed pending failure.
type PermissionPolicyApproval struct {
	DecisionID      string   `json:"decisionId"`
	ConsentRequired bool     `json:"consentRequired"`
	Reasons         []string `json:"reasons,omitempty"`
	AnswerURL       string   `json:"answerUrl,omitempty"`
	Message         string   `json:"error,omitempty"`
	Code            string   `json:"code,omitempty"`
}

func (p *PermissionPolicyApproval) Error() string {
	if p == nil {
		return ""
	}
	if p.Message != "" {
		return p.Message
	}
	return "policy write requires operator consent decision " + p.DecisionID
}

// PermissionPolicyWriter is the host transport for the policy verbs. Reads and
// writes are typed; a widening write returns *PermissionPolicyApproval as the
// pending error document.
type PermissionPolicyWriter interface {
	ListPermissionPolicies(ctx context.Context, request PermissionPolicyListRequest) ([]PermissionPolicyRow, error)
	ShowPermissionPolicy(ctx context.Context, id string) (PermissionPolicyRow, error)
	SetPermissionPolicy(ctx context.Context, request PermissionPolicyWriteRequest) (PermissionPolicyRow, bool, error)
	DeletePermissionPolicy(ctx context.Context, request PermissionPolicyWriteRequest) error
	// AnswerPermissionPolicyApproval answers a pending approval decision (a
	// human operator only; the HTTP route enforces the human rule).
	AnswerPermissionPolicyApproval(ctx context.Context, decisionID, option, reason string) error
}

func permissionPolicyListCommand() Command {
	return Command{
		Module:   "permission",
		Verb:     "policy",
		Synopsis: "permission policy list|show|set|delete (see --help)",
		Run:      runPermissionPolicy,
	}
}

// permissionPolicySubcommand returns the policy subcommand and its arguments.
// The closed grammar is `permission policy <list|show|set|delete> ...`; the
// dispatcher sees module=permission, verb=policy and args[0] is the subcommand.
func permissionPolicySubcommand(args []string) (string, []string, bool) {
	if len(args) == 0 {
		return "", nil, false
	}
	switch sub := strings.TrimSpace(args[0]); sub {
	case "list", "show", "set", "delete":
		return sub, args[1:], true
	}
	return "", nil, false
}

const permissionPolicyUsageText = `Usage:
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
decision id (consentRequired:true, answerUrl); answer it as a human holding
shell.exec.policy, then re-run the same command with the same --request-id and
--consent <decisionId>. --no-wait is accepted for scripts: the CLI never blocks
on an open decision, so it is the default pending behavior (exit 3 immediately).
`

func runPermissionPolicy(ctx context.Context, args []string, env Env, out IO) *Failure {
	if len(args) > 0 {
		switch strings.TrimSpace(args[0]) {
		case "help", "--help", "-h":
			out = env.safeIO(out)
			if _, err := io.WriteString(out.Stdout, permissionPolicyUsageText); err != nil {
				return FailureFrom(err)
			}
			return nil
		}
	}
	sub, rest, ok := permissionPolicySubcommand(args)
	if !ok {
		return UsageFailure("usage: keel permission policy list|show|set|delete [flags]")
	}
	switch sub {
	case "list":
		return runPermissionPolicyList(ctx, rest, env, out)
	case "show":
		return runPermissionPolicyShow(ctx, rest, env, out)
	case "set":
		return runPermissionPolicySet(ctx, rest, env, out)
	case "delete":
		return runPermissionPolicyDelete(ctx, rest, env, out)
	}
	return UsageFailure("usage: keel permission policy list|show|set|delete [flags]")
}

// authorizePolicyVerb is the per-subcommand permission check: every policy verb
// requires shell.exec.policy. The HTTP route gate re-checks the same key; an
// in-process host that supplies Env.Authorize gets a pre-request refusal in the
// shared accessgate vocabulary.
func (e Env) authorizePolicyVerb(ctx context.Context) *Failure {
	if e.Authorize == nil {
		return nil
	}
	return e.Authorize(ctx, access.KeyShellExecPolicy)
}

func (e Env) permissionPolicyWriter(server string) (PermissionPolicyWriter, *Failure) {
	if e.NewPermissionPolicy == nil {
		return nil, RefusedFailure(Error{
			Code: "internal_error", Message: "this host does not provide the permission policy reader",
		})
	}
	writer, err := e.NewPermissionPolicy(server)
	if err != nil {
		return nil, FailureFrom(err)
	}
	return writer, nil
}

const permissionPolicySubcommandUsage = `Usage:
  keel permission policy list [--subject-kind <kind>] [--subject-id <id>] [--kind <kind>] [--json|--ids]
  keel permission policy show <policyId> [--json]
  keel permission policy set --subject-kind <kind> --subject-id <id> --default allow|deny
                             [--kind <kind>] [--rule <mode,name=..> ...] [--rules-json <json>]
                             [--reason <text>] [--request-id <id>] [--consent <decisionId>]
                             [--no-wait] [--json]
  keel permission policy delete <policyId> [--reason <text>] [--request-id <id>]
                                 [--consent <decisionId>] [--no-wait] [--json]
`

func runPermissionPolicyList(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "permission policy list [--subject-kind <kind>] [--subject-id <id>] [--kind <kind>] [--json|--ids]"
	out = env.safeIO(out)
	if wantsPermissionPolicyHelp(args) {
		if _, err := io.WriteString(out.Stdout, permissionPolicySubcommandUsage); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	fs := flag.NewFlagSet("keel permission policy list", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	ids := fs.Bool("ids", false, "print one policy id per line")
	subjectKind := fs.String("subject-kind", "", "tenant, account, bot or session")
	subjectID := fs.String("subject-id", "", "subject id")
	kind := fs.String("kind", "shell.host_exec", "policy kind")
	positionals, help, failure := parseFlags(fs, args, out, synopsis)
	if failure != nil {
		return failure
	}
	if help {
		return nil
	}
	if len(positionals) != 0 {
		return UsageFailure("usage: keel %s", synopsis)
	}
	if *asJSON && *ids {
		return UsageFailure("--json cannot be combined with --ids")
	}
	if *subjectKind != "" && *subjectKind != "tenant" && *subjectKind != "account" && *subjectKind != "bot" && *subjectKind != "session" {
		return UsageFailure("--subject-kind must be tenant, account, bot or session")
	}
	if failure := env.authorizePolicyVerb(ctx); failure != nil {
		return failure
	}
	writer, failure := env.permissionPolicyWriter(*server)
	if failure != nil {
		return failure
	}
	rows, err := writer.ListPermissionPolicies(ctx, PermissionPolicyListRequest{
		Kind: strings.TrimSpace(*kind), SubjectKind: strings.TrimSpace(*subjectKind), SubjectID: strings.TrimSpace(*subjectID),
	})
	if err != nil {
		return FailureFrom(err)
	}
	for i := range rows {
		rows[i] = projectPermissionPolicyRow(rows[i])
	}
	if *asJSON {
		if rows == nil {
			rows = []PermissionPolicyRow{}
		}
		if err := WriteDocument(out.Stdout, struct {
			Policies []PermissionPolicyRow `json:"policies"`
		}{Policies: rows}); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	if *ids {
		for _, row := range rows {
			if _, err := fmt.Fprintln(out.Stdout, row.ID); err != nil {
				return FailureFrom(err)
			}
		}
		return nil
	}
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out.Stdout, "no permission policies")
		return nil
	}
	return printPermissionPolicyRows(out.Stdout, rows)
}

func printPermissionPolicyRows(w io.Writer, rows []PermissionPolicyRow) *Failure {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "ID\tSUBJECT\tKIND\tDEFAULT\tRULES\tREVISION"); err != nil {
		return FailureFrom(err)
	}
	for _, row := range rows {
		subject := row.Subject.Kind + ":" + row.Subject.ID
		if _, err := fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%d\n", row.ID, subject, row.Kind, row.Default, len(row.Rules), row.Revision); err != nil {
			return FailureFrom(err)
		}
	}
	if err := tw.Flush(); err != nil {
		return FailureFrom(err)
	}
	return nil
}

func runPermissionPolicyShow(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "permission policy show <policyId> [--json]"
	out = env.safeIO(out)
	if wantsPermissionPolicyHelp(args) {
		if _, err := io.WriteString(out.Stdout, permissionPolicySubcommandUsage); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	fs := flag.NewFlagSet("keel permission policy show", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	positionals, help, failure := parseFlags(fs, args, out, synopsis)
	if failure != nil {
		return failure
	}
	if help {
		return nil
	}
	if len(positionals) != 1 || strings.TrimSpace(positionals[0]) == "" {
		return UsageFailure("usage: keel %s", synopsis)
	}
	if failure := env.authorizePolicyVerb(ctx); failure != nil {
		return failure
	}
	writer, failure := env.permissionPolicyWriter(*server)
	if failure != nil {
		return failure
	}
	row, err := writer.ShowPermissionPolicy(ctx, strings.TrimSpace(positionals[0]))
	if err != nil {
		return FailureFrom(err)
	}
	row = projectPermissionPolicyRow(row)
	if *asJSON {
		if err := WriteDocument(out.Stdout, struct {
			Policy PermissionPolicyRow `json:"policy"`
		}{Policy: row}); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	return printPermissionPolicyShow(out.Stdout, row)
}

// projectPermissionPolicyRow keeps the displayed policy document tenant-safe:
// an executable mapping is rendered by its root-relative display selector (a
// direct-under-root basename, or "sub/tool" for a nested binary), never the
// absolute host path (design §3.5 / §6.7), even when a server returns the raw
// path. The selector is what the write surface accepts, so `show --json` output
// can be fed straight back to `set --rules-json`.
func projectPermissionPolicyRow(row PermissionPolicyRow) PermissionPolicyRow {
	if len(row.Rules) == 0 {
		return row
	}
	rules := make([]PermissionPolicyRule, len(row.Rules))
	copy(rules, row.Rules)
	for i := range rules {
		if rules[i].Executable != "" {
			rules[i].Executable = access.HostExecutableDisplaySelector(rules[i].Executable)
		}
	}
	row.Rules = rules
	return row
}

func printPermissionPolicyShow(w io.Writer, row PermissionPolicyRow) *Failure {
	fmt.Fprintf(w, "id:       %s\n", row.ID)
	fmt.Fprintf(w, "kind:     %s\n", row.Kind)
	fmt.Fprintf(w, "subject:  %s %s\n", row.Subject.Kind, row.Subject.ID)
	fmt.Fprintf(w, "default:  %s\n", row.Default)
	fmt.Fprintf(w, "revision: %d\n", row.Revision)
	if row.UpdatedReason != "" {
		fmt.Fprintf(w, "reason:   %s\n", row.UpdatedReason)
	}
	if len(row.Rules) == 0 {
		fmt.Fprintln(w, "rules:    (none)")
		return nil
	}
	fmt.Fprintln(w, "rules:")
	for _, rule := range row.Rules {
		parts := []string{rule.Mode}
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
			parts = append(parts, "executable="+rule.Executable)
		}
		fmt.Fprintf(w, "  - %s\n", strings.Join(parts, " "))
	}
	return nil
}

// parsePolicyRuleFlag parses one repeatable --rule value in the compact
// `mode[,name=..][,pattern=..][,alias=..][,executable=..]` grammar, or a JSON
// object. Rules may also arrive as --rules-json (a JSON array).
// wantsPermissionPolicyHelp reports a leading help switch (the dispatcher
// consumes the module/verb and passes only the leaf flags here). Only the
// first argument is inspected so flag values such as `--reason help` or
// `--subject-id help` perform the requested write; a --help in flag position
// is handled by flag.FlagSet.Parse (flag.ErrHelp) in parseFlags.
func wantsPermissionPolicyHelp(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch strings.TrimSpace(args[0]) {
	case "--help", "-h", "help":
		return true
	}
	return false
}

func parsePolicyRuleFlag(raw string) (PermissionPolicyRule, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		var rule PermissionPolicyRule
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&rule); err != nil {
			return PermissionPolicyRule{}, fmt.Errorf("parse --rule JSON: %w", err)
		}
		if strings.TrimSpace(rule.Mode) == "" {
			return PermissionPolicyRule{}, fmt.Errorf("--rule JSON needs a mode")
		}
		return rule, nil
	}
	parts := strings.Split(raw, ",")
	rule := PermissionPolicyRule{Mode: strings.TrimSpace(parts[0])}
	if rule.Mode != "allow" && rule.Mode != "deny" && rule.Mode != "guardian" {
		return PermissionPolicyRule{}, fmt.Errorf("--rule must start with allow, deny or guardian")
	}
	for _, part := range parts[1:] {
		key, value, found := strings.Cut(part, "=")
		if !found {
			return PermissionPolicyRule{}, fmt.Errorf("--rule field %q is not key=value", part)
		}
		switch strings.TrimSpace(key) {
		case "name":
			rule.Name = strings.TrimSpace(value)
		case "pattern":
			rule.Pattern = strings.TrimSpace(value)
		case "alias":
			rule.Alias = strings.TrimSpace(value)
		case "executable":
			rule.Executable = strings.TrimSpace(value)
		default:
			return PermissionPolicyRule{}, fmt.Errorf("--rule has unknown field %q", strings.TrimSpace(key))
		}
	}
	return rule, nil
}

func parsePolicyRulesJSON(raw string) ([]PermissionPolicyRule, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var rules []PermissionPolicyRule
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&rules); err != nil {
		return nil, fmt.Errorf("parse --rules-json: %w", err)
	}
	return rules, nil
}

func runPermissionPolicySet(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "permission policy set --subject-kind <kind> --subject-id <id> --default allow|deny [--kind <kind>] [--rule <mode,name=..> ...] [--rules-json <json>] [--reason <text>] [--request-id <id>] [--consent <decisionId>] [--no-wait] [--json]"
	out = env.safeIO(out)
	if wantsPermissionPolicyHelp(args) {
		if _, err := io.WriteString(out.Stdout, permissionPolicySubcommandUsage); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	fs := flag.NewFlagSet("keel permission policy set", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	subjectKind := fs.String("subject-kind", "", "tenant, account, bot or session")
	subjectID := fs.String("subject-id", "", "subject id")
	kind := fs.String("kind", "shell.host_exec", "policy kind")
	defaultMode := fs.String("default", "", "default allow|deny")
	reason := fs.String("reason", "", "audit reason")
	requestID := fs.String("request-id", "", "idempotency key of the loosening request")
	consent := fs.String("consent", "", "operator consent decision id for a loosening write")
	fs.Bool("no-wait", false, "accepted for scripts: print the pending decision and exit 3 immediately (the default behavior; the CLI never blocks)")
	rulesJSON := fs.String("rules-json", "", "JSON array of rules")
	var rulesFlags repeatedFlag
	fs.Var(&rulesFlags, "rule", "rule as mode[,name=..][,pattern=..][,alias=..][,executable=..] or a JSON object (repeatable)")
	positionals, help, failure := parseFlags(fs, args, out, synopsis)
	if failure != nil {
		return failure
	}
	if help {
		return nil
	}
	if len(positionals) != 0 {
		return UsageFailure("usage: keel %s", synopsis)
	}
	sk := strings.TrimSpace(*subjectKind)
	sid := strings.TrimSpace(*subjectID)
	if sk != "tenant" && sk != "account" && sk != "bot" && sk != "session" {
		return UsageFailure("--subject-kind is required and must be tenant, account, bot or session")
	}
	if sid == "" {
		return UsageFailure("--subject-id is required")
	}
	def := strings.TrimSpace(*defaultMode)
	if def != "allow" && def != "deny" {
		return UsageFailure("--default is required and must be allow or deny")
	}
	if len(rulesFlags) > 0 && strings.TrimSpace(*rulesJSON) != "" {
		return UsageFailure("--rule and --rules-json are mutually exclusive")
	}
	rules := make([]PermissionPolicyRule, 0, len(rulesFlags))
	for _, raw := range rulesFlags {
		rule, err := parsePolicyRuleFlag(raw)
		if err != nil {
			return UsageFailure("%v", err)
		}
		rules = append(rules, rule)
	}
	if strings.TrimSpace(*rulesJSON) != "" {
		parsed, err := parsePolicyRulesJSON(*rulesJSON)
		if err != nil {
			return UsageFailure("%v", err)
		}
		rules = parsed
	}
	if failure := env.authorizePolicyVerb(ctx); failure != nil {
		return failure
	}
	writer, failure := env.permissionPolicyWriter(*server)
	if failure != nil {
		return failure
	}
	policy, created, err := writer.SetPermissionPolicy(ctx, PermissionPolicyWriteRequest{
		Action: "set", Subject: &PermissionPolicySubject{Kind: sk, ID: sid},
		Kind: strings.TrimSpace(*kind), Default: def, Rules: rules,
		Reason: strings.TrimSpace(*reason), RequestID: strings.TrimSpace(*requestID), Consent: strings.TrimSpace(*consent),
	})
	if err != nil {
		return failureFromPolicyWrite(err)
	}
	policy = projectPermissionPolicyRow(policy)
	if *asJSON {
		if err := WriteDocument(out.Stdout, struct {
			Policy  PermissionPolicyRow `json:"policy"`
			Created bool                `json:"created"`
		}{Policy: policy, Created: created}); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	verb := "updated"
	if created {
		verb = "created"
	}
	fmt.Fprintf(out.Stdout, "%s policy %s (%s %s %s, revision %d)\n", verb, policy.ID, policy.Subject.Kind, policy.Subject.ID, policy.Kind, policy.Revision)
	return nil
}

func runPermissionPolicyDelete(ctx context.Context, args []string, env Env, out IO) *Failure {
	const synopsis = "permission policy delete <policyId> [--reason <text>] [--request-id <id>] [--consent <decisionId>] [--no-wait] [--json]"
	out = env.safeIO(out)
	if wantsPermissionPolicyHelp(args) {
		if _, err := io.WriteString(out.Stdout, permissionPolicySubcommandUsage); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	fs := flag.NewFlagSet("keel permission policy delete", flag.ContinueOnError)
	server := fs.String("server", env.DefaultServer, "keel serve address")
	asJSON := fs.Bool("json", false, "print one JSON document")
	reason := fs.String("reason", "", "audit reason")
	requestID := fs.String("request-id", "", "idempotency key of the loosening request")
	consent := fs.String("consent", "", "operator consent decision id for a loosening delete")
	fs.Bool("no-wait", false, "accepted for scripts: print the pending decision and exit 3 immediately (the default behavior; the CLI never blocks)")
	positionals, help, failure := parseFlags(fs, args, out, synopsis)
	if failure != nil {
		return failure
	}
	if help {
		return nil
	}
	if len(positionals) != 1 || strings.TrimSpace(positionals[0]) == "" {
		return UsageFailure("usage: keel %s", synopsis)
	}
	if failure := env.authorizePolicyVerb(ctx); failure != nil {
		return failure
	}
	writer, failure := env.permissionPolicyWriter(*server)
	if failure != nil {
		return failure
	}
	err := writer.DeletePermissionPolicy(ctx, PermissionPolicyWriteRequest{
		Action: "delete", PolicyID: strings.TrimSpace(positionals[0]),
		Reason: strings.TrimSpace(*reason), RequestID: strings.TrimSpace(*requestID), Consent: strings.TrimSpace(*consent),
	})
	if err != nil {
		return failureFromPolicyWrite(err)
	}
	if *asJSON {
		if err := WriteDocument(out.Stdout, struct {
			Deleted  bool   `json:"deleted"`
			PolicyID string `json:"policyId"`
		}{Deleted: true, PolicyID: strings.TrimSpace(positionals[0])}); err != nil {
			return FailureFrom(err)
		}
		return nil
	}
	fmt.Fprintf(out.Stdout, "deleted policy %s\n", strings.TrimSpace(positionals[0]))
	return nil
}

// failureFromPolicyWrite maps a policy write error to the shared exit contract.
// A pending consent is exit 3 with the decision id and consentRequired:true; a
// terminal refusal keeps exit 1 and the server's code.
func failureFromPolicyWrite(err error) *Failure {
	var pending *PermissionPolicyApproval
	if errors.As(err, &pending) {
		doc := Error{
			Code: "policy_not_approved", Message: "the policy write loosens the effective executable view and requires operator approval",
			Hint:       "answer the approval decision as a human holding shell.exec.policy, then re-run with the same --request-id and --consent <decisionId>",
			DecisionID: pending.DecisionID, ConsentRequired: true, Reasons: access.RedactReasons(pending.Reasons),
		}
		doc.AnswerURL = pending.AnswerURL
		if pending.AnswerURL != "" {
			doc.Hint = doc.Hint + " (answerUrl: " + pending.AnswerURL + ")"
		}
		return PendingFailure(doc)
	}
	return FailureFrom(err)
}
