package approval

// Shared approval-provenance conformance. It runs against the memory store,
// the store adapter on real PostgreSQL (KEEL_TEST_DSN) and the store adapter on
// a SQLite tenant file (-tags sqlite). The durable cases pin the behavior the
// old PostgreSQL-only store had: first-write-wins Create, updated_at DESC
// listing, tenant-scoped reads, Save-unknown ErrNotFound and the service's
// idempotent/terminal status transitions.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// provisionFunc creates the control-catalog row a SQLite tenant needs before
// its file can be resolved. It is nil for memory and PostgreSQL.
type provisionFunc func(context.Context, uuid.UUID) error

// conformanceNow is microsecond-aligned so memory, PostgreSQL (timestamptz
// microseconds) and SQLite (INTEGER microseconds) agree exactly.
var conformanceNow = time.Date(2026, 11, 19, 10, 0, 0, 123456000, time.UTC)

type provenanceConformance struct {
	t         *testing.T
	ctx       context.Context
	store     Store
	provision provisionFunc
	used      []uuid.UUID
}

func newProvenanceConformance(t *testing.T, st Store, provision provisionFunc) *provenanceConformance {
	t.Helper()
	return &provenanceConformance{t: t, ctx: context.Background(), store: st, provision: provision}
}

func (h *provenanceConformance) tenant(label string) uuid.UUID {
	h.t.Helper()
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte("approval-conformance|"+h.t.Name()+"|"+label))
	if h.provision != nil {
		if err := h.provision(h.ctx, id); err != nil {
			h.t.Fatalf("provision tenant %s: %v", id, err)
		}
	}
	h.used = append(h.used, id)
	return id
}

func (h *provenanceConformance) create(row Record) (Record, bool) {
	h.t.Helper()
	stored, created, err := h.store.Create(h.ctx, row)
	if err != nil {
		h.t.Fatalf("create %+v: %v", row, err)
	}
	return stored, created
}

func (h *provenanceConformance) get(tenantID, sessionID, decisionID uuid.UUID) (Record, error) {
	h.t.Helper()
	return h.store.Get(h.ctx, tenantID, sessionID, decisionID)
}

func conformanceTimePtr(at time.Time) *time.Time { return &at }

func conformanceSameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func conformanceSameContext(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

func assertRecord(t *testing.T, got, want Record) {
	t.Helper()
	if got.TenantID != want.TenantID || got.SessionID != want.SessionID || got.DecisionID != want.DecisionID ||
		got.Kind != want.Kind || got.Mode != want.Mode || got.Status != want.Status ||
		got.OptionID != want.OptionID || got.Text != want.Text ||
		got.Validated != want.Validated || got.Escape != want.Escape ||
		got.Actor != want.Actor || got.Channel != want.Channel {
		t.Fatalf("record = %+v, want %+v", got, want)
	}
	if !conformanceSameContext(got.Context, want.Context) {
		t.Fatalf("context = %v, want %v", got.Context, want.Context)
	}
	if !conformanceSameTimePtr(got.OpenedAt, want.OpenedAt) || !conformanceSameTimePtr(got.DeliveredAt, want.DeliveredAt) ||
		!conformanceSameTimePtr(got.AnsweredAt, want.AnsweredAt) || !got.UpdatedAt.Equal(want.UpdatedAt) {
		t.Fatalf("timestamps = opened=%v delivered=%v answered=%v updated=%v, want %v %v %v %v",
			got.OpenedAt, got.DeliveredAt, got.AnsweredAt, got.UpdatedAt,
			want.OpenedAt, want.DeliveredAt, want.AnsweredAt, want.UpdatedAt)
	}
}

// runProvenanceConformance runs every shared case and returns the tenants it
// used so a PostgreSQL caller can delete them.
func runProvenanceConformance(t *testing.T, newStore func(*testing.T) Store, provision provisionFunc) []uuid.UUID {
	t.Helper()
	var used []uuid.UUID

	t.Run("roundtrip_and_idempotent_create", func(t *testing.T) {
		h := newProvenanceConformance(t, newStore(t), provision)
		defer func() { used = append(used, h.used...) }()
		tenant, session, decision := h.tenant("tenant"), uuid.New(), uuid.New()
		opened := conformanceNow.Add(-2 * time.Minute)
		delivered := conformanceNow.Add(-time.Minute)
		answered := conformanceNow
		row := Record{
			TenantID: tenant.String(), SessionID: session.String(), DecisionID: decision.String(),
			Kind: KindChoice, Mode: ModeChoice, Status: StatusOpen,
			OptionID: "deploy", Text: "ship it", Validated: true, Escape: true,
			Actor: "owner@example.test", Channel: ChannelHTTP,
			Context:  map[string]string{"requestId": "req-1", "remoteAddr": "127.0.0.1:9"},
			OpenedAt: &opened, DeliveredAt: &delivered, AnsweredAt: &answered,
			UpdatedAt: conformanceNow,
		}
		stored, created := h.create(row)
		if !created {
			t.Fatal("first create reported created=false")
		}
		assertRecord(t, stored, row)

		// A second Create for the same decision keeps the first row.
		duplicate := row
		duplicate.Status = StatusAnswered
		duplicate.OptionID = "rollback"
		duplicate.Text = "second writer"
		duplicate.Context = map[string]string{"other": "value"}
		replayed, created := h.create(duplicate)
		if created {
			t.Fatal("duplicate create reported created=true")
		}
		assertRecord(t, replayed, row)

		got, err := h.get(tenant, session, decision)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		assertRecord(t, got, row)
		list, err := h.store.List(h.ctx, tenant, session)
		if err != nil || len(list) != 1 {
			t.Fatalf("list = %d err=%v", len(list), err)
		}
		assertRecord(t, list[0], row)
	})

	t.Run("unknown_rows_and_tenant_isolation", func(t *testing.T) {
		h := newProvenanceConformance(t, newStore(t), provision)
		defer func() { used = append(used, h.used...) }()
		tenantA, tenantB := h.tenant("tenant-a"), h.tenant("tenant-b")
		sessionA, sessionB, decision := uuid.New(), uuid.New(), uuid.New()

		if _, err := h.get(tenantA, sessionA, decision); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown get = %v, want ErrNotFound", err)
		}
		rowB := Record{
			TenantID: tenantB.String(), SessionID: sessionB.String(), DecisionID: decision.String(),
			Kind: KindConfirm, Mode: ModeConfirm, Status: StatusOpen,
			Actor: "agent", Channel: ChannelTool, UpdatedAt: conformanceNow,
		}
		h.create(rowB)
		if _, err := h.get(tenantA, sessionA, decision); !errors.Is(err, ErrNotFound) {
			t.Fatalf("foreign-tenant get = %v, want ErrNotFound", err)
		}
		if _, err := h.get(tenantB, sessionB, decision); err != nil {
			t.Fatalf("own get after foreign miss: %v", err)
		}
		// Save must not reach another tenant's row.
		rowA := rowB
		rowA.TenantID = tenantA.String()
		rowA.SessionID = sessionA.String()
		if err := h.store.Save(h.ctx, rowA); !errors.Is(err, ErrNotFound) {
			t.Fatalf("cross-tenant save = %v, want ErrNotFound", err)
		}
		// A provisioned tenant with no rows lists empty.
		list, err := h.store.List(h.ctx, tenantA, sessionA)
		if err != nil || len(list) != 0 {
			t.Fatalf("empty tenant list = %d err=%v", len(list), err)
		}
		// Save of a genuinely unknown row.
		rowA.DecisionID = uuid.New().String()
		if err := h.store.Save(h.ctx, rowA); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown save = %v, want ErrNotFound", err)
		}
	})

	t.Run("list_order_and_session_scope", func(t *testing.T) {
		h := newProvenanceConformance(t, newStore(t), provision)
		defer func() { used = append(used, h.used...) }()
		tenant, otherTenant := h.tenant("tenant"), h.tenant("other")
		session, otherSession := uuid.New(), uuid.New()
		first, second, third := uuid.New(), uuid.New(), uuid.New()
		base := conformanceNow.Add(-time.Hour)
		for index, decision := range []uuid.UUID{first, second, third} {
			h.create(Record{
				TenantID: tenant.String(), SessionID: session.String(), DecisionID: decision.String(),
				Kind: KindChoice, Mode: ModeChoice, Status: StatusOpen,
				UpdatedAt: base.Add(time.Duration(index) * time.Minute),
			})
		}
		h.create(Record{
			TenantID: tenant.String(), SessionID: otherSession.String(), DecisionID: uuid.New().String(),
			Kind: KindChoice, Mode: ModeChoice, Status: StatusOpen, UpdatedAt: base.Add(time.Hour),
		})
		h.create(Record{
			TenantID: otherTenant.String(), SessionID: session.String(), DecisionID: uuid.New().String(),
			Kind: KindChoice, Mode: ModeChoice, Status: StatusOpen, UpdatedAt: base.Add(2 * time.Hour),
		})

		list, err := h.store.List(h.ctx, tenant, session)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(list) != 3 {
			t.Fatalf("list len = %d, want 3", len(list))
		}
		for index, want := range []uuid.UUID{third, second, first} {
			if list[index].DecisionID != want.String() {
				t.Fatalf("list[%d] = %s, want %s", index, list[index].DecisionID, want)
			}
		}
		other, err := h.store.List(h.ctx, tenant, otherSession)
		if err != nil || len(other) != 1 {
			t.Fatalf("other session list = %d err=%v", len(other), err)
		}
		crossTenant, err := h.store.List(h.ctx, otherTenant, session)
		if err != nil || len(crossTenant) != 1 {
			t.Fatalf("cross-tenant list = %d err=%v", len(crossTenant), err)
		}
	})

	t.Run("save_rewrites_and_reorders", func(t *testing.T) {
		h := newProvenanceConformance(t, newStore(t), provision)
		defer func() { used = append(used, h.used...) }()
		tenant, session := h.tenant("tenant"), uuid.New()
		older, newer := uuid.New(), uuid.New()
		base := conformanceNow.Add(-time.Hour)
		h.create(Record{
			TenantID: tenant.String(), SessionID: session.String(), DecisionID: older.String(),
			Kind: KindConfirm, Mode: ModeConfirm, Status: StatusOpen, Actor: "agent",
			Channel: ChannelTool, Context: map[string]string{"a": "1"}, UpdatedAt: base,
		})
		h.create(Record{
			TenantID: tenant.String(), SessionID: session.String(), DecisionID: newer.String(),
			Kind: KindConfirm, Mode: ModeConfirm, Status: StatusOpen, UpdatedAt: base.Add(time.Minute),
		})

		updated := Record{
			TenantID: tenant.String(), SessionID: session.String(), DecisionID: older.String(),
			Kind: KindChoice, Mode: ModeChoice, Status: StatusAnswered,
			OptionID: "yes", Text: "confirmed", Validated: true, Actor: "owner@example.test",
			Channel: ChannelURL, Context: map[string]string{"a": "2", "b": "3"},
			OpenedAt: conformanceTimePtr(base), AnsweredAt: timePtr(base.Add(2 * time.Minute)),
			UpdatedAt: base.Add(3 * time.Minute),
		}
		if err := h.store.Save(h.ctx, updated); err != nil {
			t.Fatalf("save: %v", err)
		}
		got, err := h.get(tenant, session, older)
		if err != nil {
			t.Fatalf("get after save: %v", err)
		}
		assertRecord(t, got, updated)
		list, err := h.store.List(h.ctx, tenant, session)
		if err != nil || len(list) != 2 {
			t.Fatalf("list after save = %d err=%v", len(list), err)
		}
		if list[0].DecisionID != older.String() {
			t.Fatalf("saved row did not move to the front: %+v", list)
		}
	})

	t.Run("service_status_transitions", func(t *testing.T) {
		h := newProvenanceConformance(t, newStore(t), provision)
		defer func() { used = append(used, h.used...) }()
		tenant, session := h.tenant("tenant"), uuid.New()
		service := NewService(Options{
			Store: h.store,
			Now:   func() time.Time { return conformanceNow },
		})
		answeredDecision, timedOutDecision := uuid.New(), uuid.New()
		opened, created, err := service.Open(h.ctx, Record{
			TenantID: tenant.String(), SessionID: session.String(), DecisionID: answeredDecision.String(),
			Kind: KindConfirm, Mode: ModeConfirm,
		})
		if err != nil || !created || opened.Status != StatusOpen {
			t.Fatalf("open = %+v created=%v err=%v", opened, created, err)
		}
		if opened.Actor != UnknownActor || opened.Channel != ChannelTool {
			t.Fatalf("open defaults = actor %q channel %q", opened.Actor, opened.Channel)
		}
		answer := Record{
			TenantID: tenant.String(), SessionID: session.String(), DecisionID: answeredDecision.String(),
			Kind: KindConfirm, Mode: ModeConfirm, OptionID: "yes", Validated: true,
			Actor: "owner@example.test", Channel: ChannelHTTP,
		}
		stored, duplicate, err := service.RecordAnswer(h.ctx, answer)
		if err != nil || duplicate || stored.Status != StatusAnswered || stored.OptionID != "yes" {
			t.Fatalf("answer = %+v duplicate=%v err=%v", stored, duplicate, err)
		}
		if _, duplicate, err := service.RecordAnswer(h.ctx, answer); err != nil || !duplicate {
			t.Fatalf("duplicate answer = duplicate=%v err=%v", duplicate, err)
		}
		conflict := answer
		conflict.OptionID = "no"
		if _, _, err := service.RecordAnswer(h.ctx, conflict); !errors.Is(err, ErrConflict) {
			t.Fatalf("conflicting answer = %v, want ErrConflict", err)
		}
		if _, _, err := service.RecordOutcome(h.ctx, Record{
			TenantID: tenant.String(), SessionID: session.String(), DecisionID: answeredDecision.String(),
			Kind: KindConfirm, Mode: ModeConfirm, Status: StatusTimedOut,
		}); !errors.Is(err, ErrClosed) {
			t.Fatalf("timeout after answer = %v, want ErrClosed", err)
		}

		if _, _, err := service.Open(h.ctx, Record{
			TenantID: tenant.String(), SessionID: session.String(), DecisionID: timedOutDecision.String(),
			Kind: KindPrompt, Mode: ModePrompt,
		}); err != nil {
			t.Fatalf("open second: %v", err)
		}
		outcome := Record{
			TenantID: tenant.String(), SessionID: session.String(), DecisionID: timedOutDecision.String(),
			Kind: KindPrompt, Mode: ModePrompt, Status: StatusTimedOut,
		}
		timedOut, duplicate, err := service.RecordOutcome(h.ctx, outcome)
		if err != nil || duplicate || timedOut.Status != StatusTimedOut {
			t.Fatalf("timeout outcome = %+v duplicate=%v err=%v", timedOut, duplicate, err)
		}
		if again, duplicate, err := service.RecordOutcome(h.ctx, outcome); err != nil || !duplicate || again.Status != StatusTimedOut {
			t.Fatalf("repeated timeout = %+v duplicate=%v err=%v", again, duplicate, err)
		}
		if _, _, err := service.RecordAnswer(h.ctx, Record{
			TenantID: tenant.String(), SessionID: session.String(), DecisionID: timedOutDecision.String(),
			Kind: KindPrompt, Mode: ModePrompt, Text: "late", Validated: true,
		}); !errors.Is(err, ErrClosed) {
			t.Fatalf("answer after timeout = %v, want ErrClosed", err)
		}
	})
	return used
}

// TestProvenanceMemoryConformance runs the shared contract against the
// in-process store used by tests and the degraded no-database mode.
func TestProvenanceMemoryConformance(t *testing.T) {
	runProvenanceConformance(t, func(*testing.T) Store { return NewMemoryStore() }, nil)
}
