package storeadapter_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/browserport/storeadapter"
	"github.com/jixoai/keel/internal/store"
)

type recordingAuthStore struct {
	events []store.AuthEvent
	err    error
}

func (r *recordingAuthStore) RecordAuthEvent(_ context.Context, event store.AuthEvent) (int64, error) {
	if r.err != nil {
		return 0, r.err
	}
	r.events = append(r.events, event)
	return int64(len(r.events)), nil
}

func testAuditEvent(tenant uuid.UUID, account uuid.UUID) browserport.AuditEvent {
	return browserport.AuditEvent{
		At:         time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
		Kind:       browserport.AuditKindCommand,
		Operation:  browserport.AuditOperation(browserport.CommandClick),
		Scope:      browserport.AuditScopeCaller,
		Adapter:    "mock",
		TenantID:   tenant.String(),
		BotID:      "bot-a",
		AccountID:  account.String(),
		SessionID:  uuid.NewString(),
		ToolCallID: "call-a",
		PluginID:   "lens",
		AccountRef: "lens-acct:1",
		ProfileRef: "lens-profile:1",
		LeaseID:    "lease-1",
		JournalID:  "bpj_1",
		RequestID:  "req-audit",
		Command:    browserport.CommandClick,
		Outcome:    browserport.OutcomeUnknownOutcome,
		ErrorCode:  browserport.CodeUnknownOutcome,
		Phase:      browserport.TimeoutDispatch,
		Attempted:  true,
		Duration:   25 * time.Millisecond,
		HTMLSHA256: strings.Repeat("a", 64),
		TextSHA256: strings.Repeat("b", 64),
	}
}

func TestAuditAdapterMapsEveryRequiredField(t *testing.T) {
	tenant, account := uuid.New(), uuid.New()
	core := &recordingAuthStore{}
	auditor, err := browserport.NewAuditor(storeadapter.NewAuditor(core))
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	if err := auditor.Record(context.Background(), testAuditEvent(tenant, account)); err != nil {
		t.Fatalf("record: %v", err)
	}
	if len(core.events) != 1 {
		t.Fatalf("events = %+v", core.events)
	}
	row := core.events[0]
	if row.TenantID != tenant || row.Kind != string(browserport.AuditKindCommand) ||
		row.Result != store.AuthResultFailed || row.AccountID == nil || *row.AccountID != account {
		t.Fatalf("row = %+v", row)
	}
	want := map[string]any{
		"operation":    "click",
		"scope":        "caller",
		"adapter":      "mock",
		"bot_id":       "bot-a",
		"account_id":   account.String(),
		"tool_call_id": "call-a",
		"plugin_id":    "lens",
		"account_ref":  "lens-acct:1",
		"profile_ref":  "lens-profile:1",
		"lease_id":     "lease-1",
		"journal_id":   "bpj_1",
		"request_id":   "req-audit",
		"command":      "click",
		"outcome":      "unknown_outcome",
		"error_code":   "unknown_outcome",
		"phase":        "dispatch",
		"attempted":    true,
		"duration_ms":  int64(25),
		"html_sha256":  strings.Repeat("a", 64),
		"text_sha256":  strings.Repeat("b", 64),
	}
	for key, value := range want {
		got, ok := row.Detail[key]
		if !ok || got != value {
			t.Fatalf("detail[%q] = %#v (present=%v), want %#v; detail=%+v", key, got, ok, value, row.Detail)
		}
	}
	if _, ok := row.Detail["session_id"]; !ok {
		t.Fatalf("detail has no session_id: %+v", row.Detail)
	}
	raw, err := json.Marshal(row.Detail)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"<html>", "hunter2", "Cookie", "Authorization", "csrf"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("audit detail leaked %q: %s", forbidden, raw)
		}
	}
}

func TestAuditAdapterMapsNeedsHumanAndDenied(t *testing.T) {
	tenant, account := uuid.New(), uuid.New()
	core := &recordingAuthStore{}
	auditor, _ := browserport.NewAuditor(storeadapter.NewAuditor(core))

	human := testAuditEvent(tenant, account)
	human.Outcome = browserport.OutcomeNeedsHuman
	human.ErrorCode = browserport.CodeNeedsHuman
	human.JournalID = ""
	human.Command = browserport.CommandOpen
	human.Operation = browserport.AuditOperation(browserport.CommandOpen)
	if err := auditor.Record(context.Background(), human); err != nil {
		t.Fatal(err)
	}
	denied := testAuditEvent(tenant, account)
	denied.Outcome = browserport.OutcomeFailed
	denied.ErrorCode = browserport.CodePolicyDenied
	denied.JournalID = ""
	if err := auditor.Record(context.Background(), denied); err != nil {
		t.Fatal(err)
	}
	if core.events[0].Result != store.AuthResultOK {
		t.Fatalf("needs_human result = %q", core.events[0].Result)
	}
	if core.events[1].Result != store.AuthResultDenied {
		t.Fatalf("policy_denied result = %q", core.events[1].Result)
	}
}

func TestAuditAdapterRejectsMalformedAndPropagatesFailure(t *testing.T) {
	core := &recordingAuthStore{}
	auditor, _ := browserport.NewAuditor(storeadapter.NewAuditor(core))
	bad := testAuditEvent(uuid.New(), uuid.New())
	bad.TenantID = "tenant-a"
	if err := auditor.Record(context.Background(), bad); !errors.Is(err, browserport.ErrAuditInvalid) {
		t.Fatalf("non-UUID tenant = %v, want ErrAuditInvalid", err)
	}
	badAccount := testAuditEvent(uuid.New(), uuid.New())
	badAccount.AccountID = "account-a"
	if err := auditor.Record(context.Background(), badAccount); !errors.Is(err, browserport.ErrAuditInvalid) {
		t.Fatalf("non-UUID account = %v, want ErrAuditInvalid", err)
	}

	core.err = errors.New("store down")
	if err := auditor.Record(context.Background(), testAuditEvent(uuid.New(), uuid.New())); err == nil {
		t.Fatal("store failure was swallowed")
	}
}
