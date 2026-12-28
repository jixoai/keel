package policyconsent

import (
	"context"
	"errors"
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
		"allow name=node alias=n executable=node",
		"deny pattern=vite*",
		"policy default moves from deny to allow",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
	// The prompt is a tenant-facing projection: never an absolute host path.
	if strings.Contains(prompt, "/host/bin/node") {
		t.Fatalf("prompt leaked the absolute host path:\n%s", prompt)
	}
	// Reasons with a quoted host path are projected to their basename too.
	req.Reasons = []string{`command git launch target changes from "git" to "/host/bin/other-git"`}
	reasonPrompt := Prompt(req)
	if strings.Contains(reasonPrompt, "/host/bin/other-git") || !strings.Contains(reasonPrompt, `to "other-git"`) {
		t.Fatalf("reason prompt leaked or did not project the host path:\n%s", reasonPrompt)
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

// TestDeriveRequestIDIgnoresMutableReasons pins NEW-2: the decision identity
// and digest bind the immutable change and never the human-readable Reasons,
// which can change when an ancestor chain changes while a question is pending.
func TestDeriveRequestIDIgnoresMutableReasons(t *testing.T) {
	req := testRequest()
	base, err := DeriveRequestID(req)
	if err != nil {
		t.Fatal(err)
	}
	changed := req
	changed.Reasons = []string{"different ancestor reason", "another widening reason"}
	got, err := DeriveRequestID(changed)
	if err != nil {
		t.Fatal(err)
	}
	if got != base {
		t.Fatalf("mutable Reasons changed request id: %q vs %q", got, base)
	}
}

// TestOpenReaddressesPendingDecisionWhenReasonsChange pins NEW-2: a pending
// retry whose rendered Reasons changed because the ancestor chain moved must
// resolve the existing decision row, not surface the broker's prompt-conflict
// as an untyped error.
func TestOpenReaddressesPendingDecisionWhenReasonsChange(t *testing.T) {
	ctx := context.Background()
	req := testRequest()
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{})
	t.Cleanup(broker.Close)
	first, err := Open(ctx, broker, req)
	if err != nil {
		t.Fatal(err)
	}
	retry := req
	retry.Reasons = []string{"ancestor changed: command node now moves from deny to allow"}
	again, err := Open(ctx, broker, retry)
	if err != nil {
		t.Fatalf("reasons-change retry errored: %v", err)
	}
	if again.DecisionID != first.DecisionID || again.Status != harnessext.DecisionOpen {
		t.Fatalf("retry decision = %s %s, want same open %s", again.DecisionID, again.Status, first.DecisionID)
	}
}

// TestOpenConflictWhenDerivedIDOccupiedByAnotherKind pins NEW-2: when the
// derived decision id is occupied by a foreign question there is no policy
// approval row to re-read; Open returns the typed ErrConflict so callers
// answer 409 with a new-requestId hint instead of a 500.
func TestOpenConflictWhenDerivedIDOccupiedByAnotherKind(t *testing.T) {
	ctx := context.Background()
	req := testRequest()
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{})
	t.Cleanup(broker.Close)
	derived, err := DeriveRequestID(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := broker.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: req.TenantID, SessionID: Session(req.TenantID),
		RequestID: derived, Kind: "clarify", Prompt: "some other question",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, broker, req); !errors.Is(err, ErrConflict) {
		t.Fatalf("Open on occupied derived id = %v, want ErrConflict", err)
	}
}
