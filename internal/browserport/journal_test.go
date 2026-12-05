package browserport

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// fakeJournalStore is the in-memory JournalStore used by the business-rule
// tests. It enforces the same caller binding and unknown-only rules the real
// adapter does, so the Journal tests exercise the actual contract.
type fakeJournalStore struct {
	entries     map[string]JournalEntry
	recordCalls int
	lastLimit   int
	// Failure injection for the audit failure-path tests.
	failRecord       error
	failGet          error
	failGetForCaller error
	failList         error
	failReconcile    error
	failPurge        error
}

func newFakeJournalStore() *fakeJournalStore {
	return &fakeJournalStore{entries: make(map[string]JournalEntry)}
}

func journalKey(tenantID, journalID string) string { return tenantID + "\x00" + journalID }

func (f *fakeJournalStore) Record(_ context.Context, entry JournalEntry) error {
	if f.failRecord != nil {
		return f.failRecord
	}
	f.recordCalls++
	if entry.Outcome != OutcomeUnknownOutcome {
		return ErrJournalOutcome
	}
	key := journalKey(entry.TenantID, entry.JournalID)
	if _, exists := f.entries[key]; exists {
		return ErrJournalExists
	}
	f.entries[key] = entry
	return nil
}

func (f *fakeJournalStore) Get(_ context.Context, tenantID, journalID string) (JournalEntry, error) {
	if f.failGet != nil {
		return JournalEntry{}, f.failGet
	}
	entry, ok := f.entries[journalKey(tenantID, journalID)]
	if !ok {
		return JournalEntry{}, ErrJournalNotFound
	}
	return entry, nil
}

func (f *fakeJournalStore) GetForCaller(_ context.Context, tenantID, journalID, botID, accountID, sessionID, toolCallID string) (JournalEntry, error) {
	if f.failGetForCaller != nil {
		return JournalEntry{}, f.failGetForCaller
	}
	entry, ok := f.entries[journalKey(tenantID, journalID)]
	if !ok {
		return JournalEntry{}, ErrJournalNotFound
	}
	if entry.BotID != botID || entry.AccountID != accountID ||
		entry.SessionID != sessionID || entry.ToolCallID != toolCallID {
		return JournalEntry{}, ErrJournalNotFound
	}
	return entry, nil
}

func (f *fakeJournalStore) List(_ context.Context, tenantID string, from, to time.Time, limit int) ([]JournalEntry, error) {
	if f.failList != nil {
		return nil, f.failList
	}
	f.lastLimit = limit
	var out []JournalEntry
	for _, entry := range f.entries {
		if entry.TenantID != tenantID {
			continue
		}
		if !from.IsZero() && entry.CreatedAt.Before(from) {
			continue
		}
		if !to.IsZero() && !entry.CreatedAt.Before(to) {
			continue
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].JournalID < out[j].JournalID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeJournalStore) Reconcile(_ context.Context, tenantID, journalID string, reconciliation Reconciliation, reconciledAt time.Time) (JournalEntry, error) {
	if f.failReconcile != nil {
		return JournalEntry{}, f.failReconcile
	}
	key := journalKey(tenantID, journalID)
	entry, ok := f.entries[key]
	if !ok {
		return JournalEntry{}, ErrJournalNotFound
	}
	if entry.ReconciledAt != nil {
		return JournalEntry{}, ErrJournalReconciled
	}
	value := reconciledAt
	entry.ReconciledAt = &value
	entry.Reconciliation = reconciliation
	f.entries[key] = entry
	return entry, nil
}

func (f *fakeJournalStore) PurgeExpired(_ context.Context, tenantID string, now time.Time) (int64, error) {
	if f.failPurge != nil {
		return 0, f.failPurge
	}
	var deleted int64
	for key, entry := range f.entries {
		if entry.TenantID == tenantID && !entry.PurgeAt.After(now) {
			delete(f.entries, key)
			deleted++
		}
	}
	return deleted, nil
}

func testInvocation() Invocation {
	return Invocation{
		TenantID: "tenant-a", BotID: "bot-a", AccountID: "account-a",
		SessionID: "session-a", ToolCallID: "call-a", PluginID: "lens",
	}
}

func testJournal(t *testing.T, fake *fakeJournalStore, retention time.Duration) *Journal {
	t.Helper()
	journal, err := NewJournal(fake, retention)
	if err != nil {
		t.Fatalf("new journal: %v", err)
	}
	journal.now = func() time.Time { return time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC) }
	journal.newID = func() string { return "bpj_0123456789abcdef0123456789abcdef" }
	return journal
}

func TestJournalRecordsOnlyUnknownOutcome(t *testing.T) {
	fake := newFakeJournalStore()
	journal := testJournal(t, fake, 0)
	if journal.Retention() != JournalDefaultRetention {
		t.Fatalf("retention = %s, want default %s", journal.Retention(), JournalDefaultRetention)
	}
	request := Request{
		Invocation: testInvocation(),
		AccountRef: "lens-acct:1",
		ProfileRef: "lens-profile:1",
		Command:    CommandFill,
		Args:       Args{Selector: "#email", Value: "hunter2"},
	}
	result := Result{
		Outcome:   OutcomeUnknownOutcome,
		Attempted: true,
		Timeout:   &TimeoutDetail{Phase: TimeoutDispatch},
		Evidence: Evidence{
			HTML:             `<html><body>secret page</body></html>`,
			Text:             "secret page text",
			Snapshot:         "secret snapshot",
			HTMLRef:          "blob:sha256:deadbeef",
			TextRef:          "blob:sha256:feedface",
			ScreenshotRef:    "blob:sha256:screenshot",
			DownloadRef:      "blob:sha256:download",
			HTMLSha256:       "html-hash",
			TextSha256:       "text-hash",
			SnapshotSha256:   "snapshot-hash",
			ScreenshotSha256: "screenshot-hash",
			DownloadSha256:   "download-hash",
		},
	}
	entry, err := journal.RecordUnknown(context.Background(), request.Invocation, "req-1", request, result)
	if err != nil {
		t.Fatalf("record unknown: %v", err)
	}
	if entry.JournalID != "bpj_0123456789abcdef0123456789abcdef" ||
		entry.TenantID != "tenant-a" || entry.BotID != "bot-a" ||
		entry.AccountID != "account-a" || entry.SessionID != "session-a" ||
		entry.ToolCallID != "call-a" || entry.CallerKind != "plugin" || entry.CallerID != "lens" {
		t.Fatalf("entry identity = %+v", entry)
	}
	if entry.Outcome != OutcomeUnknownOutcome || entry.Command != CommandFill ||
		entry.Phase != TimeoutDispatch || !entry.Attempted {
		t.Fatalf("entry outcome = %+v", entry)
	}
	if !entry.PurgeAt.Equal(entry.CreatedAt.Add(JournalDefaultRetention)) {
		t.Fatalf("purgeAt = %s, created = %s", entry.PurgeAt, entry.CreatedAt)
	}
	if entry.HTMLSHA256 != "html-hash" || entry.TextSHA256 != "text-hash" ||
		entry.SnapshotSHA256 != "snapshot-hash" || entry.ScreenshotSHA256 != "screenshot-hash" ||
		entry.DownloadSHA256 != "download-hash" {
		t.Fatalf("evidence hashes = %+v", entry)
	}

	encoded, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"hunter2", "secret page", "blob:", "<html>"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("journal entry leaked %q: %s", secret, encoded)
		}
	}

	// The data model itself has no field for a page body, form value, ref or
	// credential. Pinning the field set keeps a future edit from adding one.
	allowed := map[string]bool{
		"TenantID": true, "JournalID": true, "RequestID": true, "CallerKind": true,
		"CallerID": true, "BotID": true, "AccountID": true, "SessionID": true,
		"ToolCallID": true, "AccountRef": true, "ProfileRef": true, "LeaseID": true,
		"Command": true, "Outcome": true, "Phase": true, "Attempted": true,
		"HTMLSHA256": true, "TextSHA256": true, "SnapshotSHA256": true,
		"ScreenshotSHA256": true, "DownloadSHA256": true, "CreatedAt": true,
		"PurgeAt": true, "ReconciledAt": true, "Reconciliation": true,
	}
	typ := reflect.TypeOf(JournalEntry{})
	for index := 0; index < typ.NumField(); index++ {
		if name := typ.Field(index).Name; !allowed[name] {
			t.Fatalf("JournalEntry gained unexpected field %q (page body/form value/ref/credential?)", name)
		}
	}

	// Ordinary and timeout outcomes are not journal material.
	for _, outcome := range []Outcome{OutcomeOK, OutcomeFailed, OutcomeTimeout, OutcomeCancelled} {
		result.Outcome = outcome
		if _, err := journal.RecordUnknown(context.Background(), request.Invocation, "req-2", request, result); !errors.Is(err, ErrJournalOutcome) {
			t.Fatalf("outcome %s = %v, want ErrJournalOutcome", outcome, err)
		}
	}
	if fake.recordCalls != 1 {
		t.Fatalf("store received %d records, want 1 (ordinary outcomes must not reach it)", fake.recordCalls)
	}

	// A partial trusted invocation or an unknown timeout phase is refused.
	partial := request.Invocation
	partial.ToolCallID = ""
	if _, err := journal.RecordUnknown(context.Background(), partial, "req-3", request, result); !errors.Is(err, ErrJournalRequest) {
		t.Fatalf("partial invocation = %v, want ErrJournalRequest", err)
	}
	badPhase := result
	badPhase.Outcome = OutcomeUnknownOutcome
	badPhase.Timeout = &TimeoutDetail{Phase: TimeoutPhase("bogus")}
	if _, err := journal.RecordUnknown(context.Background(), request.Invocation, "req-4", request, badPhase); !errors.Is(err, ErrJournalRequest) {
		t.Fatalf("bad phase = %v, want ErrJournalRequest", err)
	}
}

func TestJournalRetentionBounds(t *testing.T) {
	fake := newFakeJournalStore()
	cases := []struct {
		name      string
		retention time.Duration
		want      time.Duration
		ok        bool
	}{
		{"default", 0, JournalDefaultRetention, true},
		{"minimum", JournalMinRetention, JournalMinRetention, true},
		{"maximum", JournalMaxRetention, JournalMaxRetention, true},
		{"below", JournalMinRetention - time.Second, 0, false},
		{"above", JournalMaxRetention + time.Second, 0, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			journal, err := NewJournal(fake, test.retention)
			if test.ok {
				if err != nil {
					t.Fatalf("NewJournal(%s): %v", test.retention, err)
				}
				if journal.Retention() != test.want {
					t.Fatalf("retention = %s, want %s", journal.Retention(), test.want)
				}
				return
			}
			if err == nil || !errors.Is(err, ErrJournalRequest) {
				t.Fatalf("NewJournal(%s) = %v, want ErrJournalRequest", test.retention, err)
			}
		})
	}
	if _, err := NewJournal(nil, 0); !errors.Is(err, ErrJournalUnavailable) {
		t.Fatalf("nil store = %v, want ErrJournalUnavailable", err)
	}

	// A seven-day journal stamps purge_at from the same configured window.
	journal := testJournal(t, fake, JournalMinRetention)
	request := Request{Invocation: testInvocation(), AccountRef: "a", ProfileRef: "p", Command: CommandClick}
	entry, err := journal.RecordUnknown(context.Background(), request.Invocation, "req-7d", request,
		Result{Outcome: OutcomeUnknownOutcome, Attempted: true})
	if err != nil {
		t.Fatal(err)
	}
	if !entry.PurgeAt.Equal(entry.CreatedAt.Add(JournalMinRetention)) {
		t.Fatalf("purgeAt = %s, want +7d", entry.PurgeAt)
	}
}

func TestJournalCallerAndOperatorReads(t *testing.T) {
	fake := newFakeJournalStore()
	journal := testJournal(t, fake, 0)
	base := journal.now()
	for index, journalID := range []string{"bpj_a", "bpj_b", "bpj_c"} {
		entry := JournalEntry{
			TenantID: "tenant-a", JournalID: journalID, RequestID: "req", BotID: "bot-a",
			AccountID: "account-a", SessionID: "session-a", ToolCallID: "call-" + journalID,
			AccountRef: "a", ProfileRef: "p", Command: CommandClick,
			Outcome: OutcomeUnknownOutcome, Attempted: true, CreatedAt: base.Add(time.Duration(index) * time.Hour),
			PurgeAt: base.Add(30 * 24 * time.Hour),
		}
		if index == 2 {
			entry.BotID = "bot-b"
		}
		fake.entries[journalKey(entry.TenantID, entry.JournalID)] = entry
	}
	invocation := testInvocation()
	caller := invocation
	caller.ToolCallID = "call-bpj_a"
	entry, err := journal.ForCaller(context.Background(), caller, "bpj_a")
	if err != nil || entry.JournalID != "bpj_a" {
		t.Fatalf("caller read = %+v err=%v", entry, err)
	}
	foreignCall := invocation
	foreignCall.ToolCallID = "call-c"
	if _, err := journal.ForCaller(context.Background(), foreignCall, "bpj_c"); !errors.Is(err, ErrJournalNotFound) {
		t.Fatalf("foreign caller = %v, want ErrJournalNotFound", err)
	}
	foreignTenant := caller
	foreignTenant.TenantID = "tenant-b"
	if _, err := journal.ForCaller(context.Background(), foreignTenant, "bpj_a"); !errors.Is(err, ErrJournalNotFound) {
		t.Fatalf("foreign tenant = %v, want ErrJournalNotFound", err)
	}
	if _, err := journal.ForCaller(context.Background(), Invocation{TenantID: "tenant-a"}, "bpj_a"); !errors.Is(err, ErrJournalRequest) {
		t.Fatalf("partial invocation = %v, want ErrJournalRequest", err)
	}

	entry, err = journal.ForOperator(context.Background(), "tenant-a", "bpj_b")
	if err != nil || entry.JournalID != "bpj_b" {
		t.Fatalf("operator read = %+v err=%v", entry, err)
	}
	if _, err := journal.ForOperator(context.Background(), "tenant-b", "bpj_a"); !errors.Is(err, ErrJournalNotFound) {
		t.Fatalf("operator foreign tenant = %v, want ErrJournalNotFound", err)
	}
	if _, err := journal.ForOperator(context.Background(), "", "bpj_a"); !errors.Is(err, ErrJournalRequest) {
		t.Fatalf("operator empty tenant = %v, want ErrJournalRequest", err)
	}

	list, err := journal.ListForOperator(context.Background(), "tenant-a", base.Add(30*time.Minute), base.Add(150*time.Minute), 10)
	if err != nil || len(list) != 2 || list[0].JournalID != "bpj_c" || list[1].JournalID != "bpj_b" {
		t.Fatalf("operator list = %+v err=%v", list, err)
	}
	list, err = journal.ListForOperator(context.Background(), "tenant-a", time.Time{}, time.Time{}, 0)
	if err != nil || len(list) != 3 {
		t.Fatalf("unbounded list = %+v err=%v", list, err)
	}
	if fake.lastLimit != 100 {
		t.Fatalf("default list limit = %d, want 100", fake.lastLimit)
	}
	if _, err := journal.ListForOperator(context.Background(), "tenant-a", base.Add(time.Hour), base, 10); !errors.Is(err, ErrJournalRequest) {
		t.Fatalf("inverted window = %v, want ErrJournalRequest", err)
	}
	if _, err := journal.ListForOperator(context.Background(), "", time.Time{}, time.Time{}, 10); !errors.Is(err, ErrJournalRequest) {
		t.Fatalf("empty tenant list = %v, want ErrJournalRequest", err)
	}
}

func TestJournalReconcileAndPurge(t *testing.T) {
	fake := newFakeJournalStore()
	journal := testJournal(t, fake, 0)
	base := journal.now()
	fake.entries[journalKey("tenant-a", "bpj_a")] = JournalEntry{
		TenantID: "tenant-a", JournalID: "bpj_a", RequestID: "req", BotID: "bot-a",
		AccountID: "account-a", SessionID: "session-a", ToolCallID: "call-a",
		AccountRef: "a", ProfileRef: "p", Command: CommandClick,
		Outcome: OutcomeUnknownOutcome, Attempted: true, CreatedAt: base,
		PurgeAt: base.Add(30 * 24 * time.Hour),
	}
	entry, err := journal.Reconcile(context.Background(), "tenant-a", "bpj_a", ReconciliationOK)
	if err != nil || entry.Reconciliation != ReconciliationOK || entry.ReconciledAt == nil || !entry.ReconciledAt.Equal(base) {
		t.Fatalf("reconcile = %+v err=%v", entry, err)
	}
	if _, err := journal.Reconcile(context.Background(), "tenant-a", "bpj_a", ReconciliationFailed); !errors.Is(err, ErrJournalReconciled) {
		t.Fatalf("second reconcile = %v, want ErrJournalReconciled", err)
	}
	if _, err := journal.Reconcile(context.Background(), "tenant-a", "bpj_a", Reconciliation("bogus")); !errors.Is(err, ErrJournalRequest) {
		t.Fatalf("bogus reconciliation = %v, want ErrJournalRequest", err)
	}
	if _, err := journal.Reconcile(context.Background(), "tenant-a", "bpj_missing", ReconciliationOK); !errors.Is(err, ErrJournalNotFound) {
		t.Fatalf("missing reconcile = %v, want ErrJournalNotFound", err)
	}

	if deleted, err := journal.PurgeExpired(context.Background(), "tenant-a"); err != nil || deleted != 0 {
		t.Fatalf("early purge = %d err=%v", deleted, err)
	}
	journal.now = func() time.Time { return base.Add(30 * 24 * time.Hour) }
	if deleted, err := journal.PurgeExpired(context.Background(), "tenant-a"); err != nil || deleted != 1 {
		t.Fatalf("purge = %d err=%v", deleted, err)
	}
	if _, err := journal.ForOperator(context.Background(), "tenant-a", "bpj_a"); !errors.Is(err, ErrJournalNotFound) {
		t.Fatalf("purged row = %v, want ErrJournalNotFound", err)
	}
	if _, err := journal.PurgeExpired(context.Background(), ""); !errors.Is(err, ErrJournalRequest) {
		t.Fatalf("empty tenant purge = %v, want ErrJournalRequest", err)
	}
}
