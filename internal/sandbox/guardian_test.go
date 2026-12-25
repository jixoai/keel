package sandbox

// Guardian request-shape tests. The transport (internal/sandboxguardian) is
// covered separately; these tests pin what the rule gate tells it: the
// attempted name/path, the RESOLVED identity the guardian rule matched, the
// matching rule and the caller session. That is the "no bypass via alias or
// builtin" half of the slice-2 contract.

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/bashbridge"
)

type recordedGuardian struct {
	mu       sync.Mutex
	requests []GuardianRequest
}

func (g *recordedGuardian) Decide(_ context.Context, request GuardianRequest) (GuardianDecision, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests = append(g.requests, request)
	return GuardianDecision{Allowed: true, DecidedBy: "parent-bot", Reason: "test allow"}, nil
}

func (g *recordedGuardian) list() []GuardianRequest {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]GuardianRequest(nil), g.requests...)
}

func TestGuardianRequestCarriesResolvedIdentityAndRule(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	guardian := &recordedGuardian{}
	service, rec := newRecordingService(t, []string{root}, nil, guardian)
	caller := testCaller(uuid.New())
	caller.SessionID = uuid.New()

	def := hostSandbox(caller.TenantID, root)
	def.ID = uuid.New()
	def.Owner = Owner{TenantID: caller.TenantID, BotID: caller.BotID, AccountID: caller.AccountID}
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeAllow, Path: "/host/docs", Alias: "/pub"},
		{Mode: ModeGuardian, Path: "/host/docs/secret.txt"},
	}}
	def.Commands = CommandPolicy{Default: ModeDeny, Rules: []CommandRule{
		{Mode: ModeGuardian, Name: "cat"},
		// A hand-built alias that reaches the guarded identity. Create validation
		// refuses this shape, so the gate is the second line of defence.
		{Mode: ModeAllow, Name: "cat", Alias: "peek"},
		{Mode: ModeGuardian, Name: "printf"},
		{Mode: ModeAllow, Name: "ls"},
	}}
	policy := &execPolicy{service: service, def: def, caller: caller, denials: newDenialLog()}

	if err := policy.AllowCommand(context.Background(), "peek", nil); err != nil {
		t.Fatalf("guarded alias: %v", err)
	}
	if err := policy.AllowBuiltin(context.Background(), "printf", nil); err != nil {
		t.Fatalf("guarded builtin: %v", err)
	}
	if err := policy.AllowPath(context.Background(), bashbridge.PathRead, "/pub/secret.txt"); err != nil {
		t.Fatalf("guarded alias path: %v", err)
	}
	// The cache is keyed by the RESOLVED identity: asking for cat after peek must
	// reuse the one decision, not open a second question for the same command.
	if err := policy.AllowCommand(context.Background(), "cat", nil); err != nil {
		t.Fatalf("guarded command after alias: %v", err)
	}

	requests := guardian.list()
	if len(requests) != 3 {
		t.Fatalf("guardian requests = %d, want 3 (alias, builtin and path; cat is cached): %+v", len(requests), requests)
	}
	command := requests[0]
	if command.Kind != "command" || command.Subject != "peek" || command.Resolved != "cat" || command.Rule != "cat" {
		t.Fatalf("command request = %+v, want subject=peek resolved=cat rule=cat", command)
	}
	if command.CallerBot != caller.BotID || command.CallerSessionID != caller.SessionID ||
		command.Owner.BotID != caller.BotID || command.Owner.AccountID != caller.AccountID {
		t.Fatalf("command request identity = %+v, want the caller bot/session/owner", command)
	}
	if command.Deadline.IsZero() {
		t.Fatal("command request has no deadline")
	}
	builtin := requests[1]
	if builtin.Kind != "builtin" || builtin.Subject != "printf" || builtin.Resolved != "printf" || builtin.Rule != "printf" {
		t.Fatalf("builtin request = %+v", builtin)
	}
	file := requests[2]
	if file.Kind != "file" || file.Subject != "/pub/secret.txt" || file.Resolved != "/host/docs/secret.txt" ||
		file.Rule != "/host/docs/secret.txt" || file.Action != string(bashbridge.PathRead) {
		t.Fatalf("file request = %+v, want the alias path and its resolved source", file)
	}

	for _, record := range rec.records {
		if record.Event != "sandbox.guardian" || record.Extra["decision"] != "allow" {
			continue
		}
		if record.Extra["resolved"] == "" || record.Extra["rule"] == "" || record.Extra["caller_session"] == "" {
			t.Fatalf("guardian allow audit is missing rule/resolved/caller_session: %+v", record.Extra)
		}
		if record.Extra["decided_by"] != "parent-bot" {
			t.Fatalf("guardian allow audit did not record the decider: %+v", record.Extra)
		}
		return
	}
	t.Fatal("no sandbox.guardian allow audit row was recorded")
}

// TestGuardianDenyAuditCarriesTheDecider pins the deny half: the structured row
// names the decision, the code and who refused it.
func TestGuardianDenyAuditCarriesTheDecider(t *testing.T) {
	requireHostDevices(t)
	root := t.TempDir()
	guardian := GuardianFunc(func(context.Context, GuardianRequest) (GuardianDecision, error) {
		return GuardianDecision{Allowed: false, DecidedBy: "parent-bot", Reason: "not now"}, nil
	})
	service, rec := newRecordingService(t, []string{root}, nil, guardian)
	caller := testCaller(uuid.New())
	caller.SessionID = uuid.New()
	def := hostSandbox(caller.TenantID, root)
	def.ID = uuid.New()
	def.Owner = Owner{TenantID: caller.TenantID, BotID: caller.BotID, AccountID: caller.AccountID}
	def.Commands.Rules = []CommandRule{{Mode: ModeGuardian, Name: "cat"}}
	policy := &execPolicy{service: service, def: def, caller: caller, denials: newDenialLog()}

	if err := policy.AllowCommand(context.Background(), "cat", nil); err == nil {
		t.Fatal("a denied guardian request was allowed")
	}
	for _, record := range rec.records {
		if record.Event != "sandbox.guardian" || record.Extra["decision"] != "deny" {
			continue
		}
		if record.Extra["decided_by"] != "parent-bot" || record.Extra["code"] != DenialGuardianDenied {
			t.Fatalf("deny audit = %+v, want decided_by and code", record.Extra)
		}
		return
	}
	t.Fatal("no sandbox.guardian deny audit row was recorded")
}
