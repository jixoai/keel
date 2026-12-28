package policyconsent

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/harnessext"
)

func testRequest() Request {
	tenant := uuid.New()
	return Request{
		TenantID: tenant, Action: ActionSet,
		CallerAccountID: uuid.New(), CallerBotID: "owner",
		Kind:    access.PolicyKindShellHostExec,
		Subject: access.PolicySubject{Kind: execpolicy.SubjectTenant, ID: tenant.String()},
		Candidate: &access.PermissionPolicy{
			Default: execpolicy.ModeAllow,
			Rules:   []execpolicy.Rule{{Mode: execpolicy.ModeDeny, Name: "vite"}},
		},
		PolicyID: uuid.Nil, BeforeRevision: 0, RequestID: "r-1",
		Reasons: []string{"policy default moves from deny to allow"},
	}
}

func TestDeriveRequestIDBindsChangeAndCaller(t *testing.T) {
	req := testRequest()
	base, err := DeriveRequestID(req)
	if err != nil || base == "" {
		t.Fatalf("derive: %q %v", base, err)
	}
	// nil and empty Rules are the same document: the digest must not split.
	nilRules := req
	nilCandidate := *req.Candidate
	nilCandidate.Rules = nil
	nilRules.Candidate = &nilCandidate
	emptyRules := req
	emptyCandidate := *req.Candidate
	emptyCandidate.Rules = []execpolicy.Rule{}
	emptyRules.Candidate = &emptyCandidate
	nilID, _ := DeriveRequestID(nilRules)
	emptyID, _ := DeriveRequestID(emptyRules)
	if nilID != emptyID {
		t.Fatalf("nil vs empty rules digest = %q vs %q", nilID, emptyID)
	}
	// PolicyID zero is the create binding; a random create id must not change it.
	withRandom := req
	withRandom.PolicyID = uuid.New()
	randomID, _ := DeriveRequestID(withRandom)
	if randomID == base {
		t.Fatal("PolicyID is not bound into the digest")
	}
	// Caller, request id, subject and candidate each change the digest.
	for name, mutate := range map[string]func(*Request){
		"caller":      func(r *Request) { r.CallerAccountID = uuid.New() },
		"bot":         func(r *Request) { r.CallerBotID = "other" },
		"requestId":   func(r *Request) { r.RequestID = "r-2" },
		"candidate":   func(r *Request) { r.Candidate.Rules[0].Name = "node" },
		"beforeRev":   func(r *Request) { r.BeforeRevision = 3 },
		"subjectKind": func(r *Request) { r.Subject.Kind = execpolicy.SubjectBot; r.Subject.ID = "bot-1" },
	} {
		changed := req
		candidateCopy := *req.Candidate
		candidateCopy.Rules = append([]execpolicy.Rule(nil), req.Candidate.Rules...)
		changed.Candidate = &candidateCopy
		mutate(&changed)
		id, err := DeriveRequestID(changed)
		if err != nil || id == base {
			t.Fatalf("%s did not change digest: %q", name, id)
		}
	}
}

func TestPromptRendersNormalizedRulesAndReasons(t *testing.T) {
	req := testRequest()
	req.Candidate.Rules = []execpolicy.Rule{
		{Mode: execpolicy.ModeAllow, Name: "node", Executable: "/host/bin/node", Alias: "n"},
		{Mode: execpolicy.ModeDeny, Pattern: "vite*"},
	}
	prompt := Prompt(req)
	for _, want := range []string{
		"Candidate: default allow, 2 rule(s)",
		"allow name=node alias=n executable=/host/bin/node",
		"deny pattern=vite*",
		"policy default moves from deny to allow",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestVerifyStatusTaxonomy(t *testing.T) {
	ctx := context.Background()
	req := testRequest()
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{})
	t.Cleanup(broker.Close)
	decision, err := Open(ctx, broker, req)
	if err != nil {
		t.Fatal(err)
	}
	decisionID := decision.DecisionID
	// A caller-minted or malformed handle is invalid.
	if _, err := Verify(ctx, broker, req, uuid.NewString()); err == nil || !strings.Contains(err.Error(), "not approved") {
		t.Fatalf("self-minted verify = %v", err)
	}
	if _, err := Verify(ctx, broker, req, "not-a-uuid"); err == nil {
		t.Fatal("malformed handle accepted")
	}
	// An open question is pending, never approved.
	if _, err := Verify(ctx, broker, req, decisionID); err == nil || !strings.Contains(err.Error(), "still open") {
		t.Fatalf("open verify = %v", err)
	}
	// A human deny is terminal denied; a machine allow is not a human answer.
	if _, _, err := broker.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID: req.TenantID, SessionID: Session(req.TenantID), DecisionID: uuid.MustParse(decisionID),
		OptionID: DenyOption, Actor: req.CallerAccountID.String(), ActorKind: "human",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(ctx, broker, req, decisionID); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("denied verify = %v", err)
	}
}
