package store

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func sqliteUsageTestScope(t *testing.T, st *Store) (tenant, session, otherTenant, otherSession uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	tenant, session = uuid.New(), uuid.New()
	otherTenant, otherSession = uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{tenant, otherTenant} {
		if err := st.CreateTenant(ctx, id, "usage-ledger-test"); err != nil {
			t.Fatal(err)
		}
	}
	for _, pair := range [][2]uuid.UUID{{tenant, session}, {otherTenant, otherSession}} {
		if err := st.CreateSession(ctx, pair[0], pair[1]); err != nil {
			t.Fatal(err)
		}
	}
	return tenant, session, otherTenant, otherSession
}

// TestSQLiteUsageLedgerAppendIsIdempotentAndSums runs the same contract as
// TestUsageLedgerAppendIsIdempotentAndSums against the SQLite tenant file:
// idempotent replays, settled upgrade of an unaccounted row, filters, and
// tenant isolation.
func TestSQLiteUsageLedgerAppendIsIdempotentAndSums(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, t.TempDir()+"/usage.db")
	tenant, session, otherTenant, otherSession := sqliteUsageTestScope(t, st)

	base := UsageRecord{
		TenantID: tenant, SessionID: session, RequestID: "req-1", Seq: 1,
		Provider: "openai", Model: "gpt-5",
		InputTokens: 100, OutputTokens: 40,
		CacheReadTokens: 30, CacheWriteTokens: 20, ReasoningTokens: 10,
	}
	recorded, err := st.AppendUsage(ctx, base)
	if err != nil || !recorded {
		t.Fatalf("first append recorded=%v err=%v", recorded, err)
	}
	replay := base
	replay.InputTokens = 999
	if recorded, err := st.AppendUsage(ctx, replay); err != nil || recorded {
		t.Fatalf("duplicate request replay recorded=%v err=%v", recorded, err)
	}
	second := base
	second.RequestID = "req-2"
	second.InputTokens = 50
	second.OutputTokens = 5
	second.CacheReadTokens = 0
	second.CacheWriteTokens = 0
	second.ReasoningTokens = 0
	if recorded, err := st.AppendUsage(ctx, second); err != nil || !recorded {
		t.Fatalf("same-seq second request recorded=%v err=%v", recorded, err)
	}
	third := base
	third.RequestID = "req-3"
	third.Seq = 3
	third.Model = "gpt-5-mini"
	third.InputTokens = 7
	third.OutputTokens = 1
	third.CacheReadTokens = 0
	third.CacheWriteTokens = 0
	third.ReasoningTokens = 0
	if recorded, err := st.AppendUsage(ctx, third); err != nil || !recorded {
		t.Fatalf("third append recorded=%v err=%v", recorded, err)
	}
	unaccounted := base
	unaccounted.RequestID = "req-4"
	unaccounted.Seq = 4
	unaccounted.InputTokens = 0
	unaccounted.OutputTokens = 0
	unaccounted.CacheReadTokens = 0
	unaccounted.CacheWriteTokens = 0
	unaccounted.ReasoningTokens = 0
	unaccounted.Status = UsageUnaccounted
	if recorded, err := st.AppendUsage(ctx, unaccounted); err != nil || !recorded {
		t.Fatalf("unaccounted append recorded=%v err=%v", recorded, err)
	}
	foreign := base
	foreign.TenantID = otherTenant
	foreign.SessionID = otherSession
	foreign.InputTokens = 5000
	if recorded, err := st.AppendUsage(ctx, foreign); err != nil || !recorded {
		t.Fatalf("foreign append recorded=%v err=%v", recorded, err)
	}

	totals, err := st.SumUsage(ctx, UsageQuery{TenantID: tenant})
	if err != nil {
		t.Fatal(err)
	}
	if len(totals) != 2 {
		t.Fatalf("groups = %d, want 2: %+v", len(totals), totals)
	}
	major := totals[0]
	if major.Model != "gpt-5" || major.Entries != 3 || major.UnaccountedEntries != 1 ||
		major.InputTokens != 150 || major.OutputTokens != 45 ||
		major.CacheReadTokens != 30 || major.CacheWriteTokens != 20 || major.ReasoningTokens != 10 {
		t.Fatalf("major group = %+v", major)
	}
	if totals[1].Model != "gpt-5-mini" || totals[1].Entries != 1 || totals[1].InputTokens != 7 {
		t.Fatalf("minor group = %+v", totals[1])
	}

	settled := unaccounted
	settled.InputTokens = 33
	settled.OutputTokens = 3
	settled.Status = UsageSettled
	if recorded, err := st.AppendUsage(ctx, settled); err != nil || !recorded {
		t.Fatalf("upgrade recorded=%v err=%v", recorded, err)
	}
	if recorded, err := st.AppendUsage(ctx, settled); err != nil || recorded {
		t.Fatalf("settled replay recorded=%v err=%v", recorded, err)
	}
	totals, err = st.SumUsage(ctx, UsageQuery{TenantID: tenant, Model: "gpt-5"})
	if err != nil {
		t.Fatal(err)
	}
	if len(totals) != 1 || totals[0].Entries != 3 || totals[0].UnaccountedEntries != 0 ||
		totals[0].InputTokens != 183 || totals[0].OutputTokens != 48 {
		t.Fatalf("upgraded totals = %+v", totals)
	}
	filtered, err := st.SumUsage(ctx, UsageQuery{TenantID: tenant, SessionID: &session, Provider: "openai"})
	if err != nil || len(filtered) != 2 {
		t.Fatalf("session filter = %+v err=%v", filtered, err)
	}
	unknown := uuid.New()
	if empty, err := st.SumUsage(ctx, UsageQuery{TenantID: tenant, SessionID: &unknown}); err != nil || len(empty) != 0 {
		t.Fatalf("unknown session totals = %+v err=%v", empty, err)
	}
}

func TestSQLiteUsageLedgerValidatesIdentity(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, t.TempDir()+"/usage-validate.db")
	tenant, session := mustCreateSQLiteScope(t, st)
	record := UsageRecord{TenantID: tenant, SessionID: session, Seq: 1}
	if _, err := st.AppendUsage(ctx, record); err == nil {
		t.Fatal("empty request id was accepted")
	}
	record.RequestID = "req-1"
	record.Status = "bogus"
	if _, err := st.AppendUsage(ctx, record); err == nil {
		t.Fatal("unknown status was accepted")
	}
	record.Status = UsageSettled
	record.InputTokens = -1
	if _, err := st.AppendUsage(ctx, record); err == nil {
		t.Fatal("negative token count was accepted")
	}
	record.InputTokens = 0
	if _, err := st.SumUsage(ctx, UsageQuery{}); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("missing tenant sum = %v, want ErrNoTenant", err)
	}
}
