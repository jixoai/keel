package store

// SQLite parity tests for the per-session checkpoint policy override (tenant
// schema v19). The two-hop Get is the load-bearing part: an override miss must
// probe the session row so "no override" and "missing session" stay distinct.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestSQLiteSessionCheckpointPolicyTwoHopRead(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "checkpoint-policy.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	// Hop 1 misses; hop 2 proves the session exists: no override, not an error.
	if _, found, err := st.GetSessionCheckpointPolicy(ctx, tenant, session); err != nil || found {
		t.Fatalf("empty override = (found=%v, err=%v), want none", found, err)
	}
	// Hop 1 misses and hop 2 proves the session does not exist: ErrNoSession.
	if _, _, err := st.GetSessionCheckpointPolicy(ctx, tenant, uuid.New()); !errors.Is(err, ErrNoSession) {
		t.Fatalf("missing session get err = %v, want ErrNoSession", err)
	}
	// An unknown tenant file is also a missing session, matching PostgreSQL.
	if _, _, err := st.GetSessionCheckpointPolicy(ctx, uuid.New(), session); !errors.Is(err, ErrNoSession) {
		t.Fatalf("unknown tenant get err = %v, want ErrNoSession", err)
	}

	doc := json.RawMessage(`{ "maxCheckpoints" : 2, "ttlHours" : 12 }`)
	revision, err := st.SetSessionCheckpointPolicy(ctx, tenant, session, doc)
	if err != nil {
		t.Fatalf("set override: %v", err)
	}
	if revision != 1 {
		t.Fatalf("revision = %d, want 1", revision)
	}
	got, found, err := st.GetSessionCheckpointPolicy(ctx, tenant, session)
	if err != nil || !found || got.Revision != 1 {
		t.Fatalf("get override = (%+v, found=%v, err=%v)", got, found, err)
	}
	// PostgreSQL's jsonb discards insignificant whitespace; the SQLite row is
	// compacted on write so both backends read back the same shape.
	if string(got.Policy) != `{"maxCheckpoints":2,"ttlHours":12}` {
		t.Fatalf("stored policy shape = %s, want compact JSON", got.Policy)
	}
	var decoded map[string]any
	if err := json.Unmarshal(got.Policy, &decoded); err != nil {
		t.Fatalf("stored policy is not JSON: %v", err)
	}
	if decoded["maxCheckpoints"] != float64(2) || decoded["ttlHours"] != float64(12) {
		t.Fatalf("stored policy = %s", got.Policy)
	}

	revision, err = st.SetSessionCheckpointPolicy(ctx, tenant, session, json.RawMessage(`{"manualCompact":false}`))
	if err != nil {
		t.Fatalf("update override: %v", err)
	}
	if revision != 2 {
		t.Fatalf("revision after update = %d, want 2", revision)
	}
	got, found, err = st.GetSessionCheckpointPolicy(ctx, tenant, session)
	if err != nil || !found || got.Revision != 2 {
		t.Fatalf("updated override = (%+v, found=%v, err=%v)", got, found, err)
	}

	// A missing session refuses the write.
	if _, err := st.SetSessionCheckpointPolicy(ctx, tenant, uuid.New(), json.RawMessage(`{}`)); !errors.Is(err, ErrNoSession) {
		t.Fatalf("missing set err = %v, want ErrNoSession", err)
	}
	// Invalid JSON is refused before any row is written.
	if _, err := st.SetSessionCheckpointPolicy(ctx, tenant, session, json.RawMessage(`{`)); err == nil {
		t.Fatal("invalid JSON was stored")
	}

	// Delete removes the override and the next read is a plain tenant policy.
	if err := st.DeleteSessionCheckpointPolicy(ctx, tenant, session); err != nil {
		t.Fatalf("delete override: %v", err)
	}
	if _, found, err := st.GetSessionCheckpointPolicy(ctx, tenant, session); err != nil || found {
		t.Fatalf("after delete = (found=%v, err=%v), want none", found, err)
	}
	// Deleting a missing session is ErrNoSession; deleting again is a no-op
	// because the session still exists.
	if err := st.DeleteSessionCheckpointPolicy(ctx, tenant, uuid.New()); !errors.Is(err, ErrNoSession) {
		t.Fatalf("delete missing session = %v, want ErrNoSession", err)
	}
	if err := st.DeleteSessionCheckpointPolicy(ctx, tenant, session); err != nil {
		t.Fatalf("delete absent override: %v", err)
	}

	// The tenant boundary is the same as every other row: a foreign tenant's
	// session never receives the first tenant's override.
	foreignTenant, foreignSession := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, foreignTenant, "checkpoint-policy-foreign"); err != nil || !created {
		t.Fatalf("create foreign tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, foreignTenant, foreignSession); err != nil {
		t.Fatal(err)
	}
	if _, found, err := st.GetSessionCheckpointPolicy(ctx, foreignTenant, foreignSession); err != nil || found {
		t.Fatalf("foreign override = (found=%v, err=%v), want none", found, err)
	}
	if _, found, err := st.GetSessionCheckpointPolicy(ctx, tenant, foreignSession); found || !errors.Is(err, ErrNoSession) {
		t.Fatalf("cross-tenant override = (found=%v, err=%v), want ErrNoSession", found, err)
	}
}

// TestSQLiteSessionCheckpointPolicyRevisionSurvivesReopen pins the durable row:
// a reopened store (same tenant file) reads the same policy and revision.
func TestSQLiteSessionCheckpointPolicyRevisionSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "checkpoint-policy-reopen.db")
	st := openSQLiteTestStore(t, path)
	tenant, session := mustCreateSQLiteScope(t, st)
	if _, err := st.SetSessionCheckpointPolicy(ctx, tenant, session, json.RawMessage(`{"ttlHours":6}`)); err != nil {
		t.Fatal(err)
	}
	st.Close()

	reopened := openSQLiteTestStore(t, path)
	got, found, err := reopened.GetSessionCheckpointPolicy(ctx, tenant, session)
	if err != nil || !found || got.Revision != 1 {
		t.Fatalf("reopened override = (%+v, found=%v, err=%v)", got, found, err)
	}
	if string(got.Policy) != `{"ttlHours":6}` {
		t.Fatalf("reopened policy = %s", got.Policy)
	}
}
