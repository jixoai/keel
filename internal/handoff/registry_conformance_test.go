package handoff

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// runRegistryConformance is the shared contract every Registry implementation
// must satisfy: the same upserts, newest-first listings, filters and unknown
// sentinels on memory, PostgreSQL and SQLite. Backend-specific tests add
// restart durability and the PostgreSQL upsert lifecycle rules.
func runRegistryConformance(t *testing.T, newRegistry func(t *testing.T) Registry) {
	t.Helper()
	ctx := context.Background()
	// Fixed future timestamps keep the runtime listing's top-N deterministic
	// even when the shared PostgreSQL test database holds rows from other
	// tests (their times are now).
	base := time.Date(2101, 1, 1, 0, 0, 0, 0, time.UTC)

	t.Run("runtime round trip", func(t *testing.T) {
		reg := newRegistry(t)
		rec := RuntimeRecord{
			RuntimeID: "conformance-rt-" + uuid.NewString(),
			LoadoutID: "keel-default",
			Revision:  4,
			Status:    RuntimeReady,
			Mode:      ModeHandoff,
			Deadline:  base.Add(time.Minute),
			InFlight:  3,
			StartedAt: base,
			ReadyAt:   base.Add(time.Second),
			DrainAt:   base.Add(2 * time.Second),
			StoppedAt: base.Add(3 * time.Second),
			Reason:    "upgrade",
		}
		if err := reg.SaveRuntime(ctx, rec); err != nil {
			t.Fatalf("save runtime: %v", err)
		}
		got, err := reg.Runtime(ctx, rec.RuntimeID)
		if err != nil {
			t.Fatalf("read runtime: %v", err)
		}
		if got.RuntimeID != rec.RuntimeID || got.LoadoutID != rec.LoadoutID ||
			got.Revision != rec.Revision || got.Status != rec.Status ||
			got.Mode != rec.Mode || got.InFlight != rec.InFlight || got.Reason != rec.Reason {
			t.Fatalf("runtime round trip = %+v, want %+v", got, rec)
		}
		for name, pair := range map[string][2]time.Time{
			"started":  {got.StartedAt, rec.StartedAt},
			"ready":    {got.ReadyAt, rec.ReadyAt},
			"drain":    {got.DrainAt, rec.DrainAt},
			"stopped":  {got.StoppedAt, rec.StoppedAt},
			"deadline": {got.Deadline, rec.Deadline},
		} {
			if !pair[0].Equal(pair[1]) {
				t.Fatalf("%s time = %s, want %s", name, pair[0], pair[1])
			}
		}

		// Upsert: a later save replaces the identity/lifecycle fields.
		updated := rec
		updated.LoadoutID = "keel-next"
		updated.Revision = 9
		updated.Status = RuntimeDraining
		updated.Mode = ModeShutdown
		updated.InFlight = 5
		updated.Reason = "sigterm"
		if err := reg.SaveRuntime(ctx, updated); err != nil {
			t.Fatalf("upsert runtime: %v", err)
		}
		got, err = reg.Runtime(ctx, rec.RuntimeID)
		if err != nil {
			t.Fatalf("read updated runtime: %v", err)
		}
		if got.LoadoutID != updated.LoadoutID || got.Revision != updated.Revision ||
			got.Status != updated.Status || got.Mode != updated.Mode ||
			got.InFlight != updated.InFlight || got.Reason != updated.Reason {
			t.Fatalf("updated runtime = %+v, want %+v", got, updated)
		}

		if _, err := reg.Runtime(ctx, rec.RuntimeID+"-absent"); !errors.Is(err, ErrUnknownRuntime) {
			t.Fatalf("unknown runtime error = %v, want ErrUnknownRuntime", err)
		}
	})

	t.Run("runtimes newest first with limit", func(t *testing.T) {
		reg := newRegistry(t)
		oldID := "conformance-rt-" + uuid.NewString()
		midID := "conformance-rt-" + uuid.NewString()
		newID := "conformance-rt-" + uuid.NewString()
		for id, started := range map[string]time.Time{
			oldID: base.Add(time.Hour),
			midID: base.Add(2 * time.Hour),
			newID: base.Add(3 * time.Hour),
		} {
			if err := reg.SaveRuntime(ctx, RuntimeRecord{
				RuntimeID: id, Status: RuntimeReady, StartedAt: started,
			}); err != nil {
				t.Fatalf("save runtime %s: %v", id, err)
			}
		}
		rows, err := reg.Runtimes(ctx, 3)
		if err != nil {
			t.Fatalf("list runtimes: %v", err)
		}
		if len(rows) != 3 {
			t.Fatalf("runtimes = %d rows, want 3", len(rows))
		}
		if rows[0].RuntimeID != newID || rows[1].RuntimeID != midID || rows[2].RuntimeID != oldID {
			t.Fatalf("runtimes order = [%s %s %s], want [%s %s %s]",
				rows[0].RuntimeID, rows[1].RuntimeID, rows[2].RuntimeID, newID, midID, oldID)
		}
		one, err := reg.Runtimes(ctx, 1)
		if err != nil {
			t.Fatalf("list runtimes limit 1: %v", err)
		}
		if len(one) != 1 || one[0].RuntimeID != newID {
			t.Fatalf("runtimes limit 1 = %+v, want [%s]", one, newID)
		}
	})

	t.Run("handoff round trip and finish", func(t *testing.T) {
		reg := newRegistry(t)
		tenant, session := uuid.New(), uuid.New()
		rec := HandoffRecord{
			ID:          "conformance-ho-" + uuid.NewString(),
			TenantID:    tenant,
			SessionID:   session,
			Mode:        ModeHandoff,
			FromRuntime: "conformance-from-" + uuid.NewString(),
			ToRuntime:   "conformance-to-" + uuid.NewString(),
			FromEpoch:   7,
			ToEpoch:     8,
			LoadoutID:   "keel-default",
			Revision:    3,
			Status:      HandoffStarted,
			InFlight:    2,
			StartedAt:   base,
			Detail:      "adoption",
		}
		if err := reg.SaveHandoff(ctx, rec); err != nil {
			t.Fatalf("save handoff: %v", err)
		}
		got, err := reg.Handoff(ctx, rec.ID)
		if err != nil {
			t.Fatalf("read handoff: %v", err)
		}
		if got.ID != rec.ID || got.TenantID != tenant || got.SessionID != session ||
			got.Mode != rec.Mode || got.FromRuntime != rec.FromRuntime ||
			got.ToRuntime != rec.ToRuntime || got.FromEpoch != rec.FromEpoch ||
			got.ToEpoch != rec.ToEpoch || got.LoadoutID != rec.LoadoutID ||
			got.Revision != rec.Revision || got.Status != rec.Status ||
			got.InFlight != rec.InFlight || got.Detail != rec.Detail ||
			!got.StartedAt.Equal(rec.StartedAt) {
			t.Fatalf("handoff round trip = %+v, want %+v", got, rec)
		}
		if !got.FinishedAt.IsZero() {
			t.Fatalf("unfinished handoff has finished_at %s", got.FinishedAt)
		}

		// SaveHandoff is an upsert for the mutable tail, matching the durable
		// adoption path that re-persists a started row.
		rec.Status = HandoffCompleted
		rec.InFlight = 1
		rec.Detail = "completed"
		rec.FinishedAt = base.Add(time.Minute)
		if err := reg.SaveHandoff(ctx, rec); err != nil {
			t.Fatalf("upsert handoff: %v", err)
		}
		got, err = reg.Handoff(ctx, rec.ID)
		if err != nil {
			t.Fatalf("read updated handoff: %v", err)
		}
		if got.Status != HandoffCompleted || got.InFlight != 1 || got.Detail != "completed" ||
			!got.FinishedAt.Equal(rec.FinishedAt) {
			t.Fatalf("updated handoff = %+v, want status/in-flight/detail/finished", got)
		}

		if _, err := reg.Handoff(ctx, rec.ID+"-absent"); !errors.Is(err, ErrUnknownHandoff) {
			t.Fatalf("unknown handoff error = %v, want ErrUnknownHandoff", err)
		}
		if err := reg.FinishHandoff(ctx, rec.ID+"-absent", HandoffCompleted, 0, "", base); !errors.Is(err, ErrUnknownHandoff) {
			t.Fatalf("finish unknown handoff error = %v, want ErrUnknownHandoff", err)
		}
		finishAt := base.Add(2 * time.Second)
		if err := reg.FinishHandoff(ctx, rec.ID, HandoffTimedOut, 3, "late timeout", finishAt); err != nil {
			t.Fatalf("finish handoff: %v", err)
		}
		finished, err := reg.Handoff(ctx, rec.ID)
		if err != nil {
			t.Fatalf("read finished handoff: %v", err)
		}
		if finished.Status != HandoffTimedOut || finished.InFlight != 3 || finished.Detail != "late timeout" ||
			!finished.FinishedAt.Equal(finishAt) {
			t.Fatalf("finished handoff = %+v, want status/in-flight/detail/finished-at", finished)
		}
	})

	t.Run("runtime level handoff has no tenant", func(t *testing.T) {
		reg := newRegistry(t)
		rec := HandoffRecord{
			ID:          "conformance-ho-" + uuid.NewString(),
			Mode:        ModeShutdown,
			FromRuntime: "conformance-from-" + uuid.NewString(),
			Status:      HandoffStarted,
			StartedAt:   base,
		}
		if err := reg.SaveHandoff(ctx, rec); err != nil {
			t.Fatalf("save runtime-level handoff: %v", err)
		}
		got, err := reg.Handoff(ctx, rec.ID)
		if err != nil {
			t.Fatalf("read runtime-level handoff: %v", err)
		}
		if got.TenantID != uuid.Nil || got.SessionID != uuid.Nil {
			t.Fatalf("runtime-level handoff tenant/session = %s/%s, want nil", got.TenantID, got.SessionID)
		}
	})

	t.Run("list handoffs filters order and limit", func(t *testing.T) {
		reg := newRegistry(t)
		tenantA, tenantB := uuid.New(), uuid.New()
		sessionA, sessionB := uuid.New(), uuid.New()
		from := "conformance-from-" + uuid.NewString()
		to := "conformance-to-" + uuid.NewString()
		oldID := "conformance-ho-" + uuid.NewString()
		midID := "conformance-ho-" + uuid.NewString()
		newID := "conformance-ho-" + uuid.NewString()
		rows := []HandoffRecord{
			{ID: oldID, TenantID: tenantA, SessionID: sessionA, Mode: ModeHandoff,
				FromRuntime: from, ToRuntime: to, Status: HandoffStarted, StartedAt: base.Add(time.Minute)},
			{ID: midID, TenantID: tenantA, SessionID: sessionA, Mode: ModeHandoff,
				FromRuntime: from, ToRuntime: to, Status: HandoffCompleted, StartedAt: base.Add(2 * time.Minute)},
			{ID: newID, TenantID: tenantB, SessionID: sessionB, Mode: ModeShutdown,
				FromRuntime: from, ToRuntime: to, Status: HandoffStarted, StartedAt: base.Add(3 * time.Minute)},
		}
		for _, rec := range rows {
			if err := reg.SaveHandoff(ctx, rec); err != nil {
				t.Fatalf("save handoff %s: %v", rec.ID, err)
			}
		}

		list := func(q HandoffQuery) []HandoffRecord {
			t.Helper()
			out, err := reg.ListHandoffs(ctx, q)
			if err != nil {
				t.Fatalf("list handoffs %+v: %v", q, err)
			}
			return out
		}
		assertIDs := func(got []HandoffRecord, want ...string) {
			t.Helper()
			if len(got) != len(want) {
				t.Fatalf("handoffs = %d rows, want %d (%v)", len(got), len(want), want)
			}
			for i, id := range want {
				if got[i].ID != id {
					t.Fatalf("handoffs[%d] = %s, want %s", i, got[i].ID, id)
				}
			}
		}

		assertIDs(list(HandoffQuery{FromRuntime: from}), newID, midID, oldID)
		assertIDs(list(HandoffQuery{FromRuntime: from, TenantID: tenantA}), midID, oldID)
		// Tenant isolation: a second tenant's rows are not visible through the
		// tenant predicate, even when the other filters match.
		assertIDs(list(HandoffQuery{FromRuntime: from, TenantID: tenantB}), newID)
		assertIDs(list(HandoffQuery{FromRuntime: from, TenantID: uuid.New()}))
		assertIDs(list(HandoffQuery{FromRuntime: from, SessionID: sessionA}), midID, oldID)
		assertIDs(list(HandoffQuery{FromRuntime: from, ToRuntime: to}), newID, midID, oldID)
		assertIDs(list(HandoffQuery{FromRuntime: from, ToRuntime: to + "-other"}))
		assertIDs(list(HandoffQuery{FromRuntime: from, Limit: 2}), newID, midID)
	})
}

// newPostgresRegistry opens the shared PostgreSQL test database, cleans any
// rows from an earlier conformance run and returns a migrated registry.
func newPostgresRegistry(t *testing.T) Registry {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{DSN: os.Getenv("KEEL_TEST_DSN")})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	cleanup := func() {
		for _, statement := range []string{
			`DELETE FROM runtime_instances WHERE runtime_id LIKE 'conformance-%'`,
			`DELETE FROM handoffs WHERE handoff_id LIKE 'conformance-%'`,
		} {
			if _, err := st.ControlDB().Exec(ctx, statement); err != nil {
				t.Fatalf("clean conformance rows: %v", err)
			}
		}
	}
	reg, err := NewRegistry(ctx, st.ControlDB(), DialectPostgres, true)
	if err != nil {
		t.Fatalf("open postgres registry: %v", err)
	}
	cleanup()
	t.Cleanup(cleanup)
	return reg
}

func TestRegistryConformanceMemory(t *testing.T) {
	runRegistryConformance(t, func(t *testing.T) Registry {
		return NewMemRegistry()
	})
}

func TestRegistryConformancePostgres(t *testing.T) {
	if os.Getenv("KEEL_TEST_DSN") == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	runRegistryConformance(t, newPostgresRegistry)
}

// TestPostgresRegistryDurabilityAndUpsert pins the two behaviours only the
// durable PostgreSQL path has: a restart re-reads the audit rows, and the
// runtime upsert keeps the first non-zero ready/drain/stop marks.
func TestPostgresRegistryDurabilityAndUpsert(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	base := time.Date(2101, 2, 1, 0, 0, 0, 0, time.UTC)
	runtimeID := "conformance-rt-" + uuid.NewString()
	handoffID := "conformance-ho-" + uuid.NewString()
	tenant, session := uuid.New(), uuid.New()

	open := func() (*store.Store, Registry) {
		t.Helper()
		st, err := store.Open(ctx, store.Config{DSN: dsn})
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		reg, err := NewRegistry(ctx, st.ControlDB(), DialectPostgres, true)
		if err != nil {
			st.Close()
			t.Fatalf("open registry: %v", err)
		}
		return st, reg
	}
	cleanup := func() {
		st, err := store.Open(ctx, store.Config{DSN: dsn})
		if err != nil {
			t.Fatalf("open store for cleanup: %v", err)
		}
		defer st.Close()
		if _, err := st.ControlDB().Exec(ctx, `DELETE FROM runtime_instances WHERE runtime_id = $1`, runtimeID); err != nil {
			t.Fatalf("clean runtime: %v", err)
		}
		if _, err := st.ControlDB().Exec(ctx, `DELETE FROM handoffs WHERE handoff_id = $1`, handoffID); err != nil {
			t.Fatalf("clean handoff: %v", err)
		}
	}
	st, reg := open()
	cleanup()
	t.Cleanup(cleanup)
	if err := reg.SaveRuntime(ctx, RuntimeRecord{
		RuntimeID: runtimeID, Status: RuntimeReady, StartedAt: base,
		ReadyAt: base.Add(time.Second), InFlight: 2,
	}); err != nil {
		t.Fatalf("save runtime: %v", err)
	}
	if err := reg.SaveHandoff(ctx, HandoffRecord{
		ID: handoffID, TenantID: tenant, SessionID: session, Mode: ModeHandoff,
		FromRuntime: "conformance-a", ToRuntime: "conformance-b",
		Status: HandoffStarted, StartedAt: base,
	}); err != nil {
		t.Fatalf("save handoff: %v", err)
	}
	st.Close()

	st, reg = open()
	defer st.Close()
	got, err := reg.Runtime(ctx, runtimeID)
	if err != nil {
		t.Fatalf("read runtime after restart: %v", err)
	}
	if !got.ReadyAt.Equal(base.Add(time.Second)) || got.InFlight != 2 {
		t.Fatalf("runtime after restart = %+v", got)
	}
	ho, err := reg.Handoff(ctx, handoffID)
	if err != nil {
		t.Fatalf("read handoff after restart: %v", err)
	}
	if ho.TenantID != tenant || ho.SessionID != session || !ho.StartedAt.Equal(base) {
		t.Fatalf("handoff after restart = %+v", ho)
	}

	// A later save with zero ready/drain/stop marks must not erase the durable
	// lifecycle marks; a non-zero drain mark does win.
	if err := reg.SaveRuntime(ctx, RuntimeRecord{
		RuntimeID: runtimeID, Status: RuntimeDraining, StartedAt: base,
		DrainAt: base.Add(2 * time.Second),
	}); err != nil {
		t.Fatalf("drain runtime: %v", err)
	}
	got, err = reg.Runtime(ctx, runtimeID)
	if err != nil {
		t.Fatalf("read drained runtime: %v", err)
	}
	if !got.ReadyAt.Equal(base.Add(time.Second)) {
		t.Fatalf("ready_at = %s after a zero save, want the first value", got.ReadyAt)
	}
	if !got.DrainAt.Equal(base.Add(2 * time.Second)) {
		t.Fatalf("drain_started_at = %s, want the drained value", got.DrainAt)
	}
}
