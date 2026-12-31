package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/approval"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/toolsurface"
)

func newMCPApprovalTestGate(t *testing.T) (*mcpApprovalGate, *harnessext.DecisionBroker, *approval.Service, agentcore.ToolRunScope) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:          harnessext.NewMemoryDecisionStore(),
		DefaultTimeout: time.Minute,
		Logger:         logger,
	})
	t.Cleanup(broker.Close)
	provenance := approval.NewService(approval.Options{Store: approval.NewMemoryStore(), Logger: logger})
	gate := &mcpApprovalGate{}
	gate.bind(broker, provenance, logger)
	scope := agentcore.ToolRunScope{
		TenantID: uuid.NewString(), SessionID: uuid.NewString(),
		RunID: uuid.NewString(), AttemptID: uuid.NewString(),
	}
	return gate, broker, provenance, scope
}

// answerMCPApproval polls the decision journal for the open question and
// answers it. A missing question is reported through the test's deadline, never
// silently ignored.
func answerMCPApproval(t *testing.T, broker *harnessext.DecisionBroker, scope agentcore.ToolRunScope, optionID string) {
	t.Helper()
	tenantID, _ := uuid.Parse(scope.TenantID)
	sessionID, _ := uuid.Parse(scope.SessionID)
	ctx := context.Background()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		decisions, err := broker.List(ctx, tenantID, sessionID)
		if err == nil {
			for _, decision := range decisions {
				if decision.Status != harnessext.DecisionOpen {
					continue
				}
				decisionID, err := uuid.Parse(decision.DecisionID)
				if err != nil {
					continue
				}
				if _, _, err := broker.Answer(ctx, harnessext.AnswerDecisionRequest{
					TenantID: tenantID, SessionID: sessionID, DecisionID: decisionID,
					OptionID: optionID, Actor: "reviewer",
				}); err != nil {
					t.Errorf("answer approval: %v", err)
				}
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("no open MCP approval decision appeared")
}

// TestMCPApprovalAllowsOnlyAfterHumanAllow pins the production approval path:
// the gate opens a durable decision, waits, and executes only when the human
// selected Allow.
func TestMCPApprovalAllowsOnlyAfterHumanAllow(t *testing.T) {
	gate, broker, provenance, scope := newMCPApprovalTestGate(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx = agentcore.WithToolRunScope(ctx, scope)
	ctx = agentcore.WithToolCallID(ctx, "call-allow-1")

	answered := make(chan struct{})
	go func() {
		defer close(answered)
		answerMCPApproval(t, broker, scope, mcpApprovalAllowOption)
	}()
	err := gate.Approve(ctx, toolsurface.MCPApprovalRequest{Server: "filesystem", Tool: "delete_file", Destructive: true})
	<-answered
	if err != nil {
		t.Fatalf("approved call = %v, want nil", err)
	}
	decisions, err := broker.List(context.Background(), mustUUID(t, scope.TenantID), mustUUID(t, scope.SessionID))
	if err != nil || len(decisions) != 1 {
		t.Fatalf("decisions = (%d, %v), want one", len(decisions), err)
	}
	if decisions[0].RunID != scope.RunID || decisions[0].AttemptID != scope.AttemptID {
		t.Fatalf("decision attribution = run %q attempt %q, want %q/%q",
			decisions[0].RunID, decisions[0].AttemptID, scope.RunID, scope.AttemptID)
	}
	if decisions[0].Status != harnessext.DecisionAnswered || decisions[0].Answer == nil ||
		decisions[0].Answer.OptionID != mcpApprovalAllowOption {
		t.Fatalf("decision = %+v, want an answered Allow", decisions[0])
	}
	if !strings.Contains(decisions[0].Prompt, "filesystem/delete_file") {
		t.Fatalf("prompt = %q, want the server/tool named", decisions[0].Prompt)
	}
	record, found, err := provenance.Get(context.Background(),
		mustUUID(t, scope.TenantID), mustUUID(t, scope.SessionID), mustUUID(t, decisions[0].DecisionID))
	if err != nil || !found {
		t.Fatalf("provenance row = (found=%v, err=%v), want an open audit row", found, err)
	}
	if record.RunID != scope.RunID || record.AttemptID != scope.AttemptID {
		t.Fatalf("provenance attribution = run %q attempt %q, want %q/%q",
			record.RunID, record.AttemptID, scope.RunID, scope.AttemptID)
	}
}

// TestMCPApprovalDeniesWithoutAllow pins the refusal half: any answer other
// than Allow (and any timeout) is an error, so the tool never executes.
func TestMCPApprovalDeniesWithoutAllow(t *testing.T) {
	gate, broker, _, scope := newMCPApprovalTestGate(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx = agentcore.WithToolRunScope(ctx, scope)
	ctx = agentcore.WithToolCallID(ctx, "call-deny-1")

	answered := make(chan struct{})
	go func() {
		defer close(answered)
		answerMCPApproval(t, broker, scope, "deny")
	}()
	err := gate.Approve(ctx, toolsurface.MCPApprovalRequest{Server: "filesystem", Tool: "delete_file", Destructive: true})
	<-answered
	if err == nil {
		t.Fatal("denied call returned nil")
	}
}

// TestMCPApprovalWaitCancelIsTargetScoped pins that cancelling the waiting
// attempt cancels only its own question. A newer Run in the same session keeps
// its approval open.
func TestMCPApprovalWaitCancelIsTargetScoped(t *testing.T) {
	gate, broker, _, scope := newMCPApprovalTestGate(t)
	ctx, cancel := context.WithCancel(context.Background())
	ctx = agentcore.WithToolRunScope(ctx, scope)
	ctx = agentcore.WithToolCallID(ctx, "call-wait-cancel")
	done := make(chan error, 1)
	go func() {
		done <- gate.Approve(ctx, toolsurface.MCPApprovalRequest{
			Server: "filesystem", Tool: "delete_file", Destructive: true,
		})
	}()

	var first harnessext.Decision
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rows, err := broker.List(context.Background(), mustUUID(t, scope.TenantID), mustUUID(t, scope.SessionID))
		if err == nil && len(rows) == 1 && rows[0].Status == harnessext.DecisionOpen {
			first = rows[0]
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if first.DecisionID == "" {
		cancel()
		t.Fatal("the MCP approval decision never opened")
	}
	if first.RunID != scope.RunID || first.AttemptID != scope.AttemptID {
		t.Fatalf("MCP decision attribution = run %q attempt %q, want %q/%q",
			first.RunID, first.AttemptID, scope.RunID, scope.AttemptID)
	}
	second, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: mustUUID(t, scope.TenantID), SessionID: mustUUID(t, scope.SessionID),
		RunID: "run-newer", RequestID: "newer-run-approval", Prompt: "Newer run?",
		Options: []harnessext.DecisionOption{{ID: "yes"}, {ID: "no"}},
	})
	if err != nil {
		cancel()
		t.Fatalf("open newer approval: %v", err)
	}
	cancel()
	if err := <-done; err == nil {
		t.Fatal("cancelled MCP wait returned success")
	}
	if got, ok := broker.Get(context.Background(), mustUUID(t, scope.TenantID), mustUUID(t, scope.SessionID), mustUUID(t, first.DecisionID)); !ok || got.Status != harnessext.DecisionCancelled {
		t.Fatalf("waiting approval = %+v ok=%v, want cancelled", got, ok)
	}
	if got, ok := broker.Get(context.Background(), mustUUID(t, scope.TenantID), mustUUID(t, scope.SessionID), mustUUID(t, second.DecisionID)); !ok || got.Status != harnessext.DecisionOpen {
		t.Fatalf("newer same-session approval = %+v ok=%v, want open", got, ok)
	}
}

// TestMCPApprovalFailsClosedWithoutSeam pins that an unbound gate refuses.
func TestMCPApprovalFailsClosedWithoutSeam(t *testing.T) {
	gate := &mcpApprovalGate{}
	ctx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID: uuid.NewString(), SessionID: uuid.NewString(),
	})
	if err := gate.Approve(ctx, toolsurface.MCPApprovalRequest{Server: "s", Tool: "delete", Destructive: true}); err == nil {
		t.Fatal("unbound gate approved a destructive call")
	}
}

// TestMCPApprovalRequestIDBindsAttemptCallAndArguments pins the replay guard:
// the decision id is bound to the attempt, the provider call and the exact
// argument digest. A retry inside one attempt reuses the question; a new
// attempt or a different payload asks again.
func TestMCPApprovalRequestIDBindsAttemptCallAndArguments(t *testing.T) {
	scope := agentcore.ToolRunScope{TenantID: uuid.NewString(), SessionID: uuid.NewString()}
	request := toolsurface.MCPApprovalRequest{
		Server: "filesystem", Tool: "delete_file", Arguments: json.RawMessage(`{"path":"/tmp/a"}`),
	}
	ctxA := agentcore.WithToolCallID(agentcore.WithMCPAttempt(context.Background(), "attempt-a"), "call-1")
	ctxB := agentcore.WithToolCallID(agentcore.WithMCPAttempt(context.Background(), "attempt-b"), "call-1")

	first, firstDigest, _, _ := mcpApprovalIdentity(ctxA, scope, request)
	again, againDigest, _, _ := mcpApprovalIdentity(ctxA, scope, request)
	otherAttempt, _, _, _ := mcpApprovalIdentity(ctxB, scope, request)
	changed := request
	changed.Arguments = json.RawMessage(`{"path":"/tmp/b"}`)
	otherArgs, changedDigest, _, _ := mcpApprovalIdentity(ctxA, scope, changed)

	if first != again || firstDigest != againDigest {
		t.Fatalf("same attempt/call/args = %q / %q, want one decision", first, again)
	}
	if first == otherAttempt {
		t.Fatalf("a new attempt reused the answered decision id %q", first)
	}
	if first == otherArgs || firstDigest == changedDigest {
		t.Fatalf("changed arguments reused the decision id/digest")
	}
	if empty, _, _, _ := mcpApprovalIdentity(context.Background(), scope, request); empty == "" {
		t.Fatal("a call without attempt/call ids produced an empty request id")
	}
}

// TestMCPApprovalDoesNotReplayAcrossAttempts is the end-to-end replay guard:
// an answer to attempt A does not stop attempt B's identical call from asking
// again. The second wait is left unanswered and must time out instead of
// returning an auto-approval.
func TestMCPApprovalDoesNotReplayAcrossAttempts(t *testing.T) {
	gate, broker, _, scope := newMCPApprovalTestGate(t)
	request := toolsurface.MCPApprovalRequest{
		Server: "filesystem", Tool: "delete_file", Destructive: true,
		Arguments: json.RawMessage(`{"path":"/tmp/a"}`),
	}
	ctxA, cancelA := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelA()
	ctxA = agentcore.WithToolRunScope(ctxA, scope)
	ctxA = agentcore.WithToolCallID(agentcore.WithMCPAttempt(ctxA, "attempt-a"), "call-1")
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		answerMCPApproval(t, broker, scope, mcpApprovalAllowOption)
	}()
	if err := gate.Approve(ctxA, request); err != nil {
		t.Fatalf("attempt A approval: %v", err)
	}
	<-answered

	ctxB, cancelB := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancelB()
	ctxB = agentcore.WithToolRunScope(ctxB, scope)
	ctxB = agentcore.WithToolCallID(agentcore.WithMCPAttempt(ctxB, "attempt-b"), "call-1")
	if err := gate.Approve(ctxB, request); err == nil {
		t.Fatal("attempt B reused attempt A's answer instead of asking again")
	}
	decisions, err := broker.List(context.Background(), mustUUID(t, scope.TenantID), mustUUID(t, scope.SessionID))
	if err != nil || len(decisions) != 2 {
		t.Fatalf("decisions = (%d, %v), want one per attempt", len(decisions), err)
	}
}

// TestMCPArgumentSummaryDeterministicLargeMap pins P2-5: a map larger than the
// 32-field summary bound keeps the same fields on every render, so a retry uses
// the same decision prompt instead of tripping ErrDecisionConflict.
func TestMCPArgumentSummaryDeterministicLargeMap(t *testing.T) {
	payload := map[string]any{}
	for index := 0; index < 40; index++ {
		payload[fmt.Sprintf("k%02d", index)] = index
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	first, redacted := mcpArgumentSummary(raw)
	if !redacted || !strings.Contains(first, "[more fields]") {
		t.Fatalf("summary = %q redacted=%v, want bounded map marker", first, redacted)
	}
	for index := 0; index < 20; index++ {
		next, _ := mcpArgumentSummary(raw)
		if next != first {
			t.Fatalf("summary changed between renders:\n%s\n%s", first, next)
		}
	}
}

// TestMCPApprovalSameAttemptLargeArgsDoesNotConflict is the end-to-end half:
// the same attempt/call/arguments replay must reuse the answered decision, not
// open a conflicting prompt.
func TestMCPApprovalSameAttemptLargeArgsDoesNotConflict(t *testing.T) {
	gate, broker, _, scope := newMCPApprovalTestGate(t)
	payload := map[string]any{}
	for index := 0; index < 40; index++ {
		payload[fmt.Sprintf("k%02d", index)] = index
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	request := toolsurface.MCPApprovalRequest{
		Server: "filesystem", Tool: "write_file", Destructive: true, Arguments: raw,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx = agentcore.WithToolRunScope(ctx, scope)
	ctx = agentcore.WithToolCallID(agentcore.WithMCPAttempt(ctx, "attempt-large"), "call-large")
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		answerMCPApproval(t, broker, scope, mcpApprovalAllowOption)
	}()
	if err := gate.Approve(ctx, request); err != nil {
		t.Fatalf("first approval: %v", err)
	}
	<-answered
	if err := gate.Approve(ctx, request); err != nil {
		t.Fatalf("same-attempt replay = %v, want the answered decision", err)
	}
	decisions, err := broker.List(context.Background(), mustUUID(t, scope.TenantID), mustUUID(t, scope.SessionID))
	if err != nil || len(decisions) != 1 {
		t.Fatalf("decisions = (%d, %v), want one", len(decisions), err)
	}
}

// TestMCPApprovalPromptAndProvenanceCarryBoundedRedactedArguments pins what a
// human and the audit row can see: a bounded argument summary with sensitive
// values redacted, the digest of the exact payload, and the attempt/call
// identity. The secret must never appear in either surface.
func TestMCPApprovalPromptAndProvenanceCarryBoundedRedactedArguments(t *testing.T) {
	gate, broker, provenance, scope := newMCPApprovalTestGate(t)
	arguments := json.RawMessage(`{"path":"/tmp/a","token":"super-secret-value","note":"` + strings.Repeat("x", 400) + `"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx = agentcore.WithToolRunScope(ctx, scope)
	ctx = agentcore.WithToolCallID(agentcore.WithMCPAttempt(ctx, "attempt-visible"), "call-visible")
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		answerMCPApproval(t, broker, scope, mcpApprovalAllowOption)
	}()
	if err := gate.Approve(ctx, toolsurface.MCPApprovalRequest{
		Server: "filesystem", Tool: "delete_file", Destructive: true, Arguments: arguments,
	}); err != nil {
		t.Fatalf("approval: %v", err)
	}
	<-answered
	decisions, err := broker.List(context.Background(), mustUUID(t, scope.TenantID), mustUUID(t, scope.SessionID))
	if err != nil || len(decisions) != 1 {
		t.Fatalf("decisions = (%d, %v), want one", len(decisions), err)
	}
	prompt := decisions[0].Prompt
	if !strings.Contains(prompt, `"path":"/tmp/a"`) && !strings.Contains(prompt, `"/tmp/a"`) {
		t.Fatalf("prompt = %q, want the benign argument", prompt)
	}
	if !strings.Contains(prompt, "[redacted]") {
		t.Fatalf("prompt = %q, want the token redacted", prompt)
	}
	if strings.Contains(prompt, "super-secret-value") || strings.Contains(prompt, strings.Repeat("x", 200)) {
		t.Fatalf("prompt leaked a secret or the unbounded argument: %q", prompt)
	}
	if len([]rune(prompt)) > 800 {
		t.Fatalf("prompt is %d runes, want a bounded summary", len([]rune(prompt)))
	}
	record, found, err := provenance.Get(context.Background(),
		mustUUID(t, scope.TenantID), mustUUID(t, scope.SessionID), mustUUID(t, decisions[0].DecisionID))
	if err != nil || !found {
		t.Fatalf("provenance = (found=%v, err=%v)", found, err)
	}
	if record.Context["argumentsDigest"] != mcpArgumentsDigest(arguments) {
		t.Fatalf("argumentsDigest = %q, want the exact-payload digest", record.Context["argumentsDigest"])
	}
	if record.Context["argumentsRedacted"] != "true" {
		t.Fatalf("argumentsRedacted = %q, want true", record.Context["argumentsRedacted"])
	}
	if record.Context["attemptId"] != scope.AttemptID || record.Context["toolCallId"] != "call-visible" {
		t.Fatalf("provenance identity = %+v", record.Context)
	}
	auditArguments := record.Context["arguments"]
	if !strings.Contains(auditArguments, "/tmp/a") || !strings.Contains(auditArguments, "[redacted]") ||
		strings.Contains(auditArguments, "super-secret-value") {
		t.Fatalf("audit arguments = %q, want bounded/redacted payload", auditArguments)
	}
}

func mustUUID(t *testing.T, value string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// fakeAccessModes is the session access-mode reader seam for the MCP approval
// tests (change keel-composer-model-context-access, #745).
type fakeAccessModes struct {
	modes map[uuid.UUID]string
}

func (f fakeAccessModes) GetSessionAccessMode(_ context.Context, _ uuid.UUID, sessionID uuid.UUID) (string, error) {
	if mode, ok := f.modes[sessionID]; ok {
		return mode, nil
	}
	return "ask", nil
}

// TestMCPApprovalFullAccessModeAllowsWithoutDecision pins the access-mode
// contract: a `full` session allows a destructive call without a human
// decision, while `ask`/`auto` still open one.
func TestMCPApprovalFullAccessModeAllowsWithoutDecision(t *testing.T) {
	gate, broker, provenance, scope := newMCPApprovalTestGate(t)
	tenantUUID, _ := uuid.Parse(scope.TenantID)
	sessionUUID, _ := uuid.Parse(scope.SessionID)
	gate.bindAccessModes(fakeAccessModes{modes: map[uuid.UUID]string{sessionUUID: "full"}})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctx = agentcore.WithToolRunScope(ctx, scope)
	ctx = agentcore.WithToolCallID(ctx, "call-full-1")
	if err := gate.Approve(ctx, toolsurface.MCPApprovalRequest{Server: "filesystem", Tool: "delete_file", Destructive: true}); err != nil {
		t.Fatalf("full-mode approve = %v, want nil", err)
	}
	decisions, err := broker.List(context.Background(), tenantUUID, sessionUUID)
	if err != nil || len(decisions) != 0 {
		t.Fatalf("full-mode decisions = %d/%v, want 0", len(decisions), err)
	}
	records, err := provenance.List(context.Background(), tenantUUID, sessionUUID)
	if err != nil || len(records) != 1 {
		t.Fatalf("full-mode provenance = %d/%v, want 1", len(records), err)
	}
	if records[0].Actor != "access_mode" || records[0].Channel != approval.ChannelMode || records[0].Context["accessMode"] != "full" {
		t.Fatalf("full-mode provenance = %+v, want access_mode channel", records[0])
	}
	// The auto-allow is a completed outcome, not an open question.
	if records[0].Status != approval.StatusAnswered || records[0].OptionID != mcpApprovalAllowOption || !records[0].Validated {
		t.Fatalf("full-mode provenance = %+v, want completed allow", records[0])
	}
}

// TestMCPApprovalFullAccessModeFailsClosedWithoutProvenance pins P1-2: a full
// session with the provenance service unwired must refuse the destructive call
// instead of allowing it unaudited.
func TestMCPApprovalFullAccessModeFailsClosedWithoutProvenance(t *testing.T) {
	gate, broker, _, scope := newMCPApprovalTestGate(t)
	sessionUUID, _ := uuid.Parse(scope.SessionID)
	gate.bindAccessModes(fakeAccessModes{modes: map[uuid.UUID]string{sessionUUID: "full"}})
	// Rebind without the provenance service.
	gate.bind(broker, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctx = agentcore.WithToolRunScope(ctx, scope)
	ctx = agentcore.WithToolCallID(ctx, "call-full-noprov-1")
	if err := gate.Approve(ctx, toolsurface.MCPApprovalRequest{Server: "filesystem", Tool: "delete_file", Destructive: true}); err == nil {
		t.Fatal("full-mode approve without provenance = nil, want a refusal")
	}
	if decisions, err := broker.List(context.Background(), mustUUID(t, scope.TenantID), sessionUUID); err != nil || len(decisions) != 0 {
		t.Fatalf("full-mode without provenance decisions = %d/%v, want 0", len(decisions), err)
	}
}

// TestMCPApprovalAutoModeStillAsks pins that `auto` keeps the human decision for
// a destructive MCP tool (the tool is destructive by definition).
func TestMCPApprovalAutoModeStillAsks(t *testing.T) {
	gate, broker, _, scope := newMCPApprovalTestGate(t)
	sessionUUID, _ := uuid.Parse(scope.SessionID)
	gate.bindAccessModes(fakeAccessModes{modes: map[uuid.UUID]string{sessionUUID: "auto"}})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx = agentcore.WithToolRunScope(ctx, scope)
	ctx = agentcore.WithToolCallID(ctx, "call-auto-1")
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		answerMCPApproval(t, broker, scope, mcpApprovalAllowOption)
	}()
	if err := gate.Approve(ctx, toolsurface.MCPApprovalRequest{Server: "filesystem", Tool: "delete_file", Destructive: true}); err != nil {
		t.Fatalf("auto-mode approve after human allow = %v", err)
	}
	<-answered
	decisions, err := broker.List(context.Background(), mustUUID(t, scope.TenantID), sessionUUID)
	if err != nil || len(decisions) != 1 {
		t.Fatalf("auto-mode decisions = %d/%v, want 1", len(decisions), err)
	}
}
