package browserport

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func validCommandAuditEvent() AuditEvent {
	return AuditEvent{
		At:         time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
		Kind:       AuditKindCommand,
		Operation:  AuditOperation(CommandClick),
		Scope:      AuditScopeCaller,
		Adapter:    "mock",
		TenantID:   "tenant-a",
		BotID:      "bot-a",
		AccountID:  "account-a",
		SessionID:  "session-a",
		ToolCallID: "call-a",
		PluginID:   "lens",
		AccountRef: "acct-alpha",
		ProfileRef: "profile-alpha",
		LeaseID:    "lease-1",
		JournalID:  "bpj_1",
		RequestID:  "req-1",
		Command:    CommandClick,
		Outcome:    OutcomeUnknownOutcome,
		ErrorCode:  CodeUnknownOutcome,
		Phase:      TimeoutDispatch,
		Attempted:  true,
		Duration:   12 * time.Millisecond,
		HTMLSHA256: strings.Repeat("a", 64),
	}
}

func TestAuditEventValidation(t *testing.T) {
	valid := validCommandAuditEvent()
	if err := valid.validate(); err != nil {
		t.Fatalf("valid event rejected: %v", err)
	}

	cases := map[string]func(*AuditEvent){
		"missing tenant":       func(e *AuditEvent) { e.TenantID = "" },
		"missing bot":          func(e *AuditEvent) { e.BotID = "" },
		"missing account":      func(e *AuditEvent) { e.AccountID = "" },
		"missing session":      func(e *AuditEvent) { e.SessionID = "" },
		"missing tool call":    func(e *AuditEvent) { e.ToolCallID = "" },
		"missing ref":          func(e *AuditEvent) { e.AccountRef = "" },
		"overlong ref":         func(e *AuditEvent) { e.ProfileRef = ProfileRef(strings.Repeat("x", 257)) },
		"unknown kind":         func(e *AuditEvent) { e.Kind = "browser_port.other" },
		"unknown operation":    func(e *AuditEvent) { e.Operation = "evaluate" },
		"command mismatch":     func(e *AuditEvent) { e.Operation = AuditOperation(CommandOpen) },
		"invalid outcome":      func(e *AuditEvent) { e.Outcome = "success" },
		"missing error code":   func(e *AuditEvent) { e.ErrorCode = "" },
		"unknown error code":   func(e *AuditEvent) { e.ErrorCode = "mystery" },
		"short hash":           func(e *AuditEvent) { e.HTMLSHA256 = "abc" },
		"non-hex hash":         func(e *AuditEvent) { e.HTMLSHA256 = strings.Repeat("z", 64) },
		"negative duration":    func(e *AuditEvent) { e.Duration = -time.Second },
		"control in lease id":  func(e *AuditEvent) { e.LeaseID = "lease\n1" },
		"unknown phase":        func(e *AuditEvent) { e.Phase = "wait" },
		"unknown lease reason": func(e *AuditEvent) { e.LeaseReason = "released?" },
	}
	for name, mutate := range cases {
		event := valid
		mutate(&event)
		if err := event.validate(); !errors.Is(err, ErrAuditInvalid) {
			t.Errorf("%s: err=%v, want ErrAuditInvalid", name, err)
		}
	}

	// An ordinary ok result carries no error code.
	okEvent := valid
	okEvent.Outcome = OutcomeOK
	okEvent.ErrorCode = ""
	if err := okEvent.validate(); err != nil {
		t.Fatalf("ok event rejected: %v", err)
	}
	okEvent.ErrorCode = CodeTimeout
	if err := okEvent.validate(); err == nil {
		t.Fatal("ok event with an error code accepted")
	}
}

func TestAuditEventValidatesLeaseAndJournalRows(t *testing.T) {
	base := validCommandAuditEvent()
	base.Kind = AuditKindLease
	base.Operation = AuditOperationHeartbeat
	base.Command = ""
	base.Outcome = OutcomeOK
	base.ErrorCode = ""
	base.Phase = ""
	base.Attempted = false
	base.JournalID = ""
	if err := base.validate(); err != nil {
		t.Fatalf("heartbeat lease row rejected: %v", err)
	}

	expiry := base
	expiry.Operation = AuditOperationExpiry
	expiry.Outcome = OutcomeFailed
	expiry.ErrorCode = CodeLeaseLost
	expiry.LeaseReason = LeaseExpired
	expiry.Scope = AuditScopeSystem
	if err := expiry.validate(); err != nil {
		t.Fatalf("expiry lease row rejected: %v", err)
	}

	record := base
	record.Kind = AuditKindJournal
	record.Operation = AuditOperationRecord
	record.Command = CommandClick
	record.Outcome = OutcomeUnknownOutcome
	record.ErrorCode = CodeUnknownOutcome
	record.JournalID = "bpj_1"
	record.RequestID = "req-1"
	if err := record.validate(); err != nil {
		t.Fatalf("journal record rejected: %v", err)
	}

	read := record
	read.Operation = AuditOperationRead
	read.Scope = AuditScopeOperator
	read.Command = ""
	read.Outcome = ""
	read.ErrorCode = ""
	read.JournalID = ""
	read.RequestID = ""
	read.List = true
	read.Limit = 100
	if err := read.validate(); err != nil {
		t.Fatalf("operator list read rejected: %v", err)
	}
	read.Scope = AuditScopeCaller
	if err := read.validate(); err == nil {
		t.Fatal("caller list read accepted")
	}

	reconcile := record
	reconcile.Operation = AuditOperationReconcile
	reconcile.Scope = AuditScopeOperator
	reconcile.Command = ""
	reconcile.Outcome = ""
	reconcile.ErrorCode = ""
	reconcile.Reconciliation = ReconciliationOK
	if err := reconcile.validate(); err != nil {
		t.Fatalf("reconcile rejected: %v", err)
	}

	purge := record
	purge.Operation = AuditOperationPurge
	purge.Scope = AuditScopeSystem
	purge.Command = ""
	purge.Outcome = ""
	purge.ErrorCode = ""
	purge.JournalID = ""
	purge.RequestID = ""
	purge.Purged = 3
	if err := purge.validate(); err != nil {
		t.Fatalf("purge rejected: %v", err)
	}
}

func TestAuditorFailsClosedAndDefaultsTime(t *testing.T) {
	store := NewMemoryAudit()
	auditor, err := NewAuditor(store)
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	event := validCommandAuditEvent()
	event.At = time.Time{}
	if err := auditor.Record(context.Background(), event); err != nil {
		t.Fatalf("record: %v", err)
	}
	events := store.Events()
	if len(events) != 1 || events[0].At.IsZero() {
		t.Fatalf("events = %+v", events)
	}

	store.SetFailure(errors.New("audit down"))
	event.At = time.Time{}
	if err := auditor.Record(context.Background(), event); err == nil {
		t.Fatal("failing store recorded an event")
	}

	if _, err := NewAuditor(nil); !errors.Is(err, ErrAuditUnavailable) {
		t.Fatalf("nil store = %v, want ErrAuditUnavailable", err)
	}
}

func TestAuditEventCarriesNoPageContentOrCredentials(t *testing.T) {
	event := AuditEventOfResult(Request{
		Invocation: Invocation{TenantID: "tenant-a", BotID: "bot-a", AccountID: "account-a",
			SessionID: "session-a", ToolCallID: "call-a", PluginID: "lens"},
		AccountRef: "acct-alpha", ProfileRef: "profile-alpha", Command: CommandRead,
		Args: Args{Value: "hunter2", Selector: "#password"},
	}, "req-1", "mock", Result{
		Outcome: OutcomeOK,
		Evidence: Evidence{
			HTML:       `<p>Cookie: sessionid=session-abc123</p><input value="hunter2">`,
			Text:       "Authorization: Bearer tok-live-abc123",
			HTMLSha256: strings.Repeat("b", 64),
		},
	}, time.Millisecond, time.Now().UTC())
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	encoded := string(raw)
	for _, forbidden := range []string{
		"hunter2", "session-abc123", "tok-live-abc123", "Cookie",
		"Authorization", "<p>", "input value",
	} {
		if strings.Contains(encoded, forbidden) {
			t.Fatalf("audit event leaked %q: %s", forbidden, encoded)
		}
	}
	if !strings.Contains(encoded, strings.Repeat("b", 64)) {
		t.Fatalf("audit event lost the evidence digest: %s", encoded)
	}
}
