package notify

// Shared notification conformance. It runs against the memory store and the
// store adapter on a SQLite tenant file (issue #749 removed PostgreSQL and the
// KEEL_TEST_DSN gate). The cases pin the behavior the old
// PostgreSQL-only store had: first-write-wins Create, tenant-scoped Get/List,
// the global due selection and claim compare-and-set, and the consumer/push
// JSON round trip.

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

// notificationProvisionFunc creates the control-catalog row a SQLite tenant
// needs before its file can be resolved. It is nil for memory and PostgreSQL.
type notificationProvisionFunc func(context.Context, uuid.UUID) error

// notifyConformanceNow is microsecond-aligned so memory, PostgreSQL
// (timestamptz microseconds) and SQLite (INTEGER microseconds) agree exactly.
var notifyConformanceNow = time.Date(2026, 11, 19, 10, 0, 0, 654321000, time.UTC)

type notificationConformance struct {
	t         *testing.T
	ctx       context.Context
	store     Store
	provision notificationProvisionFunc
	used      []uuid.UUID
}

func newNotificationConformance(t *testing.T, st Store, provision notificationProvisionFunc) *notificationConformance {
	t.Helper()
	return &notificationConformance{t: t, ctx: context.Background(), store: st, provision: provision}
}

func (h *notificationConformance) tenant(label string) uuid.UUID {
	h.t.Helper()
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte("notify-conformance|"+h.t.Name()+"|"+label))
	if h.provision != nil {
		if err := h.provision(h.ctx, id); err != nil {
			h.t.Fatalf("provision tenant %s: %v", id, err)
		}
	}
	h.used = append(h.used, id)
	return id
}

func (h *notificationConformance) create(row Notification) (Notification, bool) {
	h.t.Helper()
	stored, created, err := h.store.Create(h.ctx, row)
	if err != nil {
		h.t.Fatalf("create %s: %v", row.NotificationID, err)
	}
	return stored, created
}

func notificationTimePtr(at time.Time) *time.Time { return &at }

func sameNotificationTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func assertNotification(t *testing.T, got, want Notification) {
	t.Helper()
	if got.NotificationID != want.NotificationID || got.TenantID != want.TenantID ||
		got.SessionID != want.SessionID || got.Title != want.Title || got.Text != want.Text ||
		got.Status != want.Status {
		t.Fatalf("notification = %+v, want %+v", got, want)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) || !got.Deadline.Equal(want.Deadline) ||
		!got.UpdatedAt.Equal(want.UpdatedAt) || !sameNotificationTime(got.PushAttemptedAt, want.PushAttemptedAt) {
		t.Fatalf("notification timestamps = created=%s deadline=%s updated=%s attempted=%v, want %s %s %s %v",
			got.CreatedAt, got.Deadline, got.UpdatedAt, got.PushAttemptedAt,
			want.CreatedAt, want.Deadline, want.UpdatedAt, want.PushAttemptedAt)
	}
	if len(got.Consumers) != len(want.Consumers) {
		t.Fatalf("consumers = %+v, want %+v", got.Consumers, want.Consumers)
	}
	for index := range want.Consumers {
		gotConsumer, wantConsumer := got.Consumers[index], want.Consumers[index]
		if gotConsumer.ID != wantConsumer.ID || gotConsumer.Kind != wantConsumer.Kind ||
			gotConsumer.Label != wantConsumer.Label || gotConsumer.Online != wantConsumer.Online ||
			gotConsumer.AckCapable != wantConsumer.AckCapable ||
			gotConsumer.ServiceWorker != wantConsumer.ServiceWorker ||
			gotConsumer.AckedBy != wantConsumer.AckedBy || gotConsumer.AckChannel != wantConsumer.AckChannel ||
			gotConsumer.TokenHash != wantConsumer.TokenHash || gotConsumer.TokenUsed != wantConsumer.TokenUsed ||
			!sameNotificationTime(gotConsumer.DeliveredAt, wantConsumer.DeliveredAt) ||
			!sameNotificationTime(gotConsumer.AckedAt, wantConsumer.AckedAt) ||
			!sameNotificationTime(gotConsumer.TokenExpiresAt, wantConsumer.TokenExpiresAt) {
			t.Fatalf("consumer[%d] = %+v, want %+v", index, gotConsumer, wantConsumer)
		}
	}
	if want.Push == nil {
		if got.Push != nil {
			t.Fatalf("push = %+v, want nil", got.Push)
		}
		return
	}
	if got.Push == nil {
		t.Fatalf("push = nil, want %+v", *want.Push)
	}
	if got.Push.Status != want.Push.Status || got.Push.Channel != want.Push.Channel ||
		got.Push.Degraded != want.Push.Degraded || got.Push.Gap != want.Push.Gap ||
		!got.Push.At.Equal(want.Push.At) || !slices.Equal(got.Push.Consumers, want.Push.Consumers) ||
		!samePushTargets(got.Push.Targets, want.Push.Targets) {
		t.Fatalf("push = %+v, want %+v", *got.Push, *want.Push)
	}
}

// samePushTargets compares the per-device target set element by element: both
// dialects must round-trip the additive targets field (stage 3).
func samePushTargets(got, want []PushTarget) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range want {
		if got[index].Kind != want[index].Kind || got[index].ID != want[index].ID ||
			got[index].Status != want[index].Status || got[index].StatusCode != want[index].StatusCode ||
			!got[index].At.Equal(want[index].At) {
			return false
		}
	}
	return true
}

func notificationRowsForTenant(rows []Notification, tenantID uuid.UUID) []Notification {
	out := make([]Notification, 0, len(rows))
	for _, row := range rows {
		if row.TenantID == tenantID.String() {
			out = append(out, row)
		}
	}
	return out
}

// runNotificationConformance runs every shared case and returns the tenants it
// used so a PostgreSQL caller can delete them.
func runNotificationConformance(t *testing.T, newStore func(*testing.T) Store, provision notificationProvisionFunc) []uuid.UUID {
	t.Helper()
	var used []uuid.UUID

	t.Run("roundtrip_and_idempotent_create", func(t *testing.T) {
		h := newNotificationConformance(t, newStore(t), provision)
		defer func() { used = append(used, h.used...) }()
		tenant, session, id := h.tenant("tenant"), uuid.New(), uuid.New()
		expires := notifyConformanceNow.Add(24 * time.Hour)
		delivered := notifyConformanceNow.Add(-time.Minute)
		attempted := notifyConformanceNow.Add(-2 * time.Minute)
		row := Notification{
			NotificationID: id.String(), TenantID: tenant.String(), SessionID: session.String(),
			Title: "Keel", Text: "please look", Status: StatusDelivered,
			CreatedAt: notifyConformanceNow.Add(-3 * time.Minute),
			Deadline:  notifyConformanceNow.Add(10 * time.Second),
			Consumers: []Consumer{
				{
					ID: "mail", Kind: ConsumerURL, Label: "email", Online: false,
					AckCapable: true, TokenHash: "sha256:abc", TokenExpiresAt: &expires,
				},
				{
					ID: "web", Kind: ConsumerClient, Online: true, AckCapable: true,
					DeliveredAt: &delivered,
				},
			},
			PushAttemptedAt: &attempted,
			Push: &PushRecord{
				Status: PushSent, Channel: "webpush", Consumers: []string{"mail"},
				// The stage-3 additive field must round-trip through both dialects'
				// JSON column, including a zero statusCode being omitted.
				Targets: []PushTarget{
					{Kind: "device", ID: "device-a", Status: TargetSkippedOnline,
						At: notifyConformanceNow.Add(-time.Minute)},
					{Kind: "device", ID: "device-b", Status: TargetSent, StatusCode: 201,
						At: notifyConformanceNow.Add(-time.Minute)},
				},
				At: notifyConformanceNow.Add(-time.Minute),
			},
			UpdatedAt: notifyConformanceNow,
		}
		stored, created := h.create(row)
		if !created {
			t.Fatal("first create reported created=false")
		}
		assertNotification(t, stored, row)

		duplicate := row
		duplicate.Text = "second writer"
		duplicate.Status = StatusConsumed
		duplicate.Consumers = nil
		duplicate.Push = nil
		replayed, created := h.create(duplicate)
		if created {
			t.Fatal("duplicate create reported created=true")
		}
		assertNotification(t, replayed, row)

		got, err := h.store.Get(h.ctx, tenant, id)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		assertNotification(t, got, row)
		any, err := h.store.GetAny(h.ctx, id)
		if err != nil {
			t.Fatalf("get any: %v", err)
		}
		assertNotification(t, any, row)
	})

	t.Run("unknown_rows_and_tenant_isolation", func(t *testing.T) {
		h := newNotificationConformance(t, newStore(t), provision)
		defer func() { used = append(used, h.used...) }()
		tenantA, tenantB := h.tenant("tenant-a"), h.tenant("tenant-b")
		sessionA, sessionB, id := uuid.New(), uuid.New(), uuid.New()
		if _, err := h.store.Get(h.ctx, tenantA, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown get = %v, want ErrNotFound", err)
		}
		if _, err := h.store.GetAny(h.ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown get any = %v, want ErrNotFound", err)
		}
		rowB := Notification{
			NotificationID: id.String(), TenantID: tenantB.String(), SessionID: sessionB.String(),
			Text: "foreign", Status: StatusCreated, CreatedAt: notifyConformanceNow,
			Deadline: notifyConformanceNow.Add(time.Minute), UpdatedAt: notifyConformanceNow,
		}
		h.create(rowB)
		if _, err := h.store.Get(h.ctx, tenantA, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("foreign-tenant get = %v, want ErrNotFound", err)
		}
		if _, err := h.store.Get(h.ctx, tenantB, id); err != nil {
			t.Fatalf("own get after foreign miss: %v", err)
		}
		// Save must not reach another tenant's row.
		rowA := rowB
		rowA.TenantID = tenantA.String()
		rowA.SessionID = sessionA.String()
		if err := h.store.Save(h.ctx, rowA); !errors.Is(err, ErrNotFound) {
			t.Fatalf("cross-tenant save = %v, want ErrNotFound", err)
		}
		// Save of a genuinely unknown row in a provisioned tenant.
		rowA.NotificationID = uuid.New().String()
		if err := h.store.Save(h.ctx, rowA); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown save = %v, want ErrNotFound", err)
		}
		// A provisioned tenant with no rows lists empty.
		list, err := h.store.List(h.ctx, tenantA, nil, 10)
		if err != nil || len(list) != 0 {
			t.Fatalf("empty tenant list = %d err=%v", len(list), err)
		}
		// Claim of a foreign/unknown row does not claim it. The memory store
		// reports the missing row (ErrNotFound) while the durable backends
		// report the bare UPDATE result; both mean "not claimed".
		if claimed, err := h.store.ClaimPush(h.ctx, tenantA, id, notifyConformanceNow); claimed ||
			(err != nil && !errors.Is(err, ErrNotFound)) {
			t.Fatalf("foreign claim = %v err=%v", claimed, err)
		}
	})

	t.Run("list_order_session_filter_and_limits", func(t *testing.T) {
		h := newNotificationConformance(t, newStore(t), provision)
		defer func() { used = append(used, h.used...) }()
		tenant, otherTenant := h.tenant("tenant"), h.tenant("other")
		sessionA, sessionB := uuid.New(), uuid.New()
		base := notifyConformanceNow.Add(-time.Hour)
		ids := make([]uuid.UUID, 4)
		sessions := []uuid.UUID{sessionA, sessionB, sessionA, sessionB}
		for index := range ids {
			ids[index] = uuid.New()
			h.create(Notification{
				NotificationID: ids[index].String(), TenantID: tenant.String(),
				SessionID: sessions[index].String(), Text: "row", Status: StatusDelivered,
				CreatedAt: base.Add(time.Duration(index) * time.Minute),
				Deadline:  base.Add(time.Hour), UpdatedAt: base.Add(time.Duration(index) * time.Minute),
			})
		}
		h.create(Notification{
			NotificationID: uuid.New().String(), TenantID: otherTenant.String(),
			SessionID: sessionB.String(), Text: "other tenant", Status: StatusDelivered,
			CreatedAt: base.Add(2 * time.Hour), Deadline: base.Add(3 * time.Hour),
			UpdatedAt: base.Add(2 * time.Hour),
		})

		list, err := h.store.List(h.ctx, tenant, nil, 10)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(list) != 4 {
			t.Fatalf("list len = %d, want 4", len(list))
		}
		for index, want := range []uuid.UUID{ids[3], ids[2], ids[1], ids[0]} {
			if list[index].NotificationID != want.String() {
				t.Fatalf("list[%d] = %s, want %s", index, list[index].NotificationID, want)
			}
		}
		bySession, err := h.store.List(h.ctx, tenant, &sessionA, 10)
		if err != nil || len(bySession) != 2 {
			t.Fatalf("session list = %d err=%v", len(bySession), err)
		}
		if bySession[0].NotificationID != ids[2].String() || bySession[1].NotificationID != ids[0].String() {
			t.Fatalf("session list order = %s, %s", bySession[0].NotificationID, bySession[1].NotificationID)
		}
		limited, err := h.store.List(h.ctx, tenant, nil, 2)
		if err != nil || len(limited) != 2 || limited[0].NotificationID != ids[3].String() ||
			limited[1].NotificationID != ids[2].String() {
			t.Fatalf("limited list = %+v err=%v", limited, err)
		}
		// Zero uses the default page size (20), which still returns all four.
		defaulted, err := h.store.List(h.ctx, tenant, nil, 0)
		if err != nil || len(defaulted) != 4 {
			t.Fatalf("default-limit list = %d err=%v", len(defaulted), err)
		}
		other, err := h.store.List(h.ctx, otherTenant, nil, 10)
		if err != nil || len(other) != 1 {
			t.Fatalf("other tenant list = %d err=%v", len(other), err)
		}
	})

	t.Run("due_selection_claim_and_reconciliation", func(t *testing.T) {
		h := newNotificationConformance(t, newStore(t), provision)
		defer func() { used = append(used, h.used...) }()
		tenant, session := h.tenant("tenant"), uuid.New()
		// Ten-year-old deadlines keep this tenant's due rows at the front of
		// the global PostgreSQL/SQLite ordering regardless of other tests.
		dueEarly := notifyConformanceNow.AddDate(-10, 0, 0)
		dueLate := notifyConformanceNow.AddDate(-10, 0, 0).Add(time.Hour)
		future := notifyConformanceNow.Add(time.Hour)
		futureID, earlyID, lateID, pushedID, consumedID :=
			uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
		createRow := func(id uuid.UUID, status string, deadline time.Time) Notification {
			return Notification{
				NotificationID: id.String(), TenantID: tenant.String(), SessionID: session.String(),
				Text: "due", Status: status, CreatedAt: notifyConformanceNow.Add(-24 * time.Hour),
				Deadline: deadline, UpdatedAt: notifyConformanceNow.Add(-24 * time.Hour),
			}
		}
		h.create(createRow(futureID, StatusDelivered, future))
		h.create(createRow(earlyID, StatusDelivered, dueEarly))
		late := createRow(lateID, StatusDelivered, dueLate)
		late.PushAttemptedAt = notificationTimePtr(dueLate.Add(-time.Minute))
		h.create(late)
		pushed := createRow(pushedID, StatusDelivered, dueEarly)
		pushed.PushAttemptedAt = notificationTimePtr(dueEarly)
		pushed.Push = &PushRecord{Status: PushSent, Channel: "native", At: dueEarly}
		h.create(pushed)
		h.create(createRow(consumedID, StatusConsumed, dueEarly))

		due, err := h.store.ListDue(h.ctx, notifyConformanceNow, 100)
		if err != nil {
			t.Fatalf("list due: %v", err)
		}
		ours := notificationRowsForTenant(due, tenant)
		if len(ours) != 2 || ours[0].NotificationID != earlyID.String() ||
			ours[1].NotificationID != lateID.String() {
			t.Fatalf("due rows = %+v, want [%s %s]", ours, earlyID, lateID)
		}
		limited, err := h.store.ListDue(h.ctx, notifyConformanceNow, 1)
		if err != nil || len(limited) != 1 || limited[0].NotificationID != earlyID.String() {
			t.Fatalf("due limit 1 = %+v err=%v", limited, err)
		}
		two, err := h.store.ListDue(h.ctx, notifyConformanceNow, 2)
		if err != nil || len(two) != 2 || two[0].NotificationID != earlyID.String() ||
			two[1].NotificationID != lateID.String() {
			t.Fatalf("due limit 2 = %+v err=%v", two, err)
		}
		// Claim is a compare-and-set and marks updated_at too.
		claimedAt := notifyConformanceNow.Add(-time.Minute)
		claimed, err := h.store.ClaimPush(h.ctx, tenant, earlyID, claimedAt)
		if err != nil || !claimed {
			t.Fatalf("claim = %v err=%v", claimed, err)
		}
		if claimed, err := h.store.ClaimPush(h.ctx, tenant, earlyID, claimedAt); err != nil || claimed {
			t.Fatalf("second claim = %v err=%v", claimed, err)
		}
		got, err := h.store.Get(h.ctx, tenant, earlyID)
		if err != nil {
			t.Fatalf("get claimed: %v", err)
		}
		if !sameNotificationTime(got.PushAttemptedAt, &claimedAt) || !got.UpdatedAt.Equal(claimedAt) {
			t.Fatalf("claimed row = attempted %v updated %s, want %s", got.PushAttemptedAt, got.UpdatedAt, claimedAt)
		}
		// A claimed row with no push stays in the due set for reconciliation.
		due, err = h.store.ListDue(h.ctx, notifyConformanceNow, 100)
		if err != nil {
			t.Fatalf("list due after claim: %v", err)
		}
		ours = notificationRowsForTenant(due, tenant)
		if len(ours) != 2 || ours[0].NotificationID != earlyID.String() {
			t.Fatalf("due rows after claim = %+v", ours)
		}
		// Recording the push takes it out of the due set.
		got.Push = &PushRecord{Status: PushSent, Channel: "native", At: claimedAt}
		if err := h.store.Save(h.ctx, got); err != nil {
			t.Fatalf("save push: %v", err)
		}
		due, err = h.store.ListDue(h.ctx, notifyConformanceNow, 100)
		if err != nil {
			t.Fatalf("list due after push: %v", err)
		}
		ours = notificationRowsForTenant(due, tenant)
		if len(ours) != 1 || ours[0].NotificationID != lateID.String() {
			t.Fatalf("due rows after push = %+v", ours)
		}
		// Already-attempted, already-pushed, consumed and unknown rows are not
		// claimable.
		for _, id := range []uuid.UUID{lateID, pushedID, consumedID, uuid.New()} {
			if claimed, err := h.store.ClaimPush(h.ctx, tenant, id, notifyConformanceNow); claimed {
				t.Fatalf("claim of %s succeeded", id)
			} else if err != nil && !errors.Is(err, ErrNotFound) {
				t.Fatalf("claim of %s = %v", id, err)
			}
		}
		_ = futureID
	})
	return used
}

// TestNotificationMemoryConformance runs the shared contract against the
// in-process store used by tests and the degraded no-database mode.
func TestNotificationMemoryConformance(t *testing.T) {
	runNotificationConformance(t, func(*testing.T) Store { return NewMemoryStore() }, nil)
}
