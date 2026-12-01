package approval

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// Postgres provenance round trip and tenant boundary. Skipped without
// KEEL_TEST_DSN, like the other store integration tests.
func TestPostgresProvenanceRoundTrip(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "approval-provenance-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = st.PoolForTest().Exec(context.Background(), `DELETE FROM approval_provenance WHERE tenant_id = $1`, tenant)
		_, _ = st.PoolForTest().Exec(context.Background(), `DELETE FROM tenants WHERE tenant_id = $1`, tenant)
	})

	session := uuid.New()
	decision := uuid.New()
	service := NewService(Options{Store: NewPostgresStore(st)})
	opened, created, err := service.Open(ctx, Record{
		TenantID: tenant.String(), SessionID: session.String(), DecisionID: decision.String(),
		Kind: KindConfirm, Mode: ModeConfirm, Actor: "agent", Channel: ChannelTool,
		Context: map[string]string{
			"arguments":         `{"path":"/tmp/x"}`,
			"argumentsDigest":   "sha256:abc",
			"argumentsRedacted": "true",
			"attemptId":         "attempt-1",
			"toolCallId":        "call-1",
		},
	})
	if err != nil || !created {
		t.Fatalf("open: created=%v err=%v", created, err)
	}
	if opened.Status != StatusOpen {
		t.Fatalf("opened = %+v", opened)
	}

	answer := Record{
		TenantID:   tenant.String(),
		SessionID:  session.String(),
		DecisionID: decision.String(),
		Kind:       KindConfirm,
		Mode:       ModeConfirm,
		Validated:  true,
		OptionID:   "yes",
		Actor:      "owner@example.test",
		Channel:    ChannelHTTP,
		Context:    map[string]string{"remoteAddr": "127.0.0.1:1"},
	}
	stored, duplicate, err := service.RecordAnswer(ctx, answer)
	if err != nil || duplicate {
		t.Fatalf("answer: duplicate=%v err=%v", duplicate, err)
	}
	if stored.Status != StatusAnswered || stored.Text != "" || stored.OptionID != "yes" {
		t.Fatalf("stored = %+v", stored)
	}
	if stored.Context["remoteAddr"] != "127.0.0.1:1" {
		t.Fatalf("context lost: %+v", stored.Context)
	}
	for key, want := range map[string]string{
		"arguments": `{"path":"/tmp/x"}`, "argumentsDigest": "sha256:abc",
		"argumentsRedacted": "true", "attemptId": "attempt-1", "toolCallId": "call-1",
	} {
		if stored.Context[key] != want {
			t.Fatalf("open context[%s] = %q, want %q (context=%v)", key, stored.Context[key], want, stored.Context)
		}
	}
	again, duplicate, err := service.RecordAnswer(ctx, answer)
	if err != nil || !duplicate {
		t.Fatalf("duplicate answer: duplicate=%v err=%v", duplicate, err)
	}
	if again.Actor != "owner@example.test" {
		t.Fatalf("duplicate lost actor: %+v", again)
	}

	if _, found, err := service.Get(ctx, uuid.New(), session, decision); err != nil || found {
		t.Fatalf("foreign tenant read = found=%v err=%v", found, err)
	}
	if _, found, err := service.Get(ctx, tenant, session, decision); err != nil || !found {
		t.Fatalf("own read = found=%v err=%v", found, err)
	}

	conflict := answer
	conflict.OptionID = "no"
	if _, _, err := service.RecordAnswer(ctx, conflict); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict = %v, want ErrConflict", err)
	}
}

// TestPostgresProvenanceConformance runs the shared provenance contract against
// the real PostgreSQL schema through the store adapter.
func TestPostgresProvenanceConformance(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{DSN: dsn, MaxConns: 8, MinConns: 1})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	used := runProvenanceConformance(t, func(*testing.T) Store { return NewPostgresStore(st) }, nil)
	if len(used) == 0 {
		return
	}
	pool := st.PoolForTest()
	if pool == nil {
		t.Fatal("PostgreSQL store has no pool")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM approval_provenance WHERE tenant_id = ANY($1)`, used); err != nil {
		t.Fatalf("clean approval provenance: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM tenants WHERE tenant_id = ANY($1)`, used); err != nil {
		t.Fatalf("clean tenants: %v", err)
	}
}

// TestPostgresProvenanceMalformedContext pins the same degraded read the SQLite
// adapter has: jsonb can hold a non-object scalar, and DecodeContext must turn
// it into "no context" instead of failing the row.
func TestPostgresProvenanceMalformedContext(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session, decision := uuid.New(), uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "approval-malformed-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = st.PoolForTest().Exec(context.Background(), `DELETE FROM approval_provenance WHERE tenant_id = $1`, tenant)
		_, _ = st.PoolForTest().Exec(context.Background(), `DELETE FROM tenants WHERE tenant_id = $1`, tenant)
	})
	writer := NewPostgresStore(st)
	if _, _, err := writer.Create(ctx, Record{
		TenantID: tenant.String(), SessionID: session.String(), DecisionID: decision.String(),
		Kind: KindConfirm, Mode: ModeConfirm, Status: StatusOpen,
		Context: map[string]string{"valid": "before"}, UpdatedAt: conformanceNow,
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := st.PoolForTest().Exec(ctx,
		`UPDATE approval_provenance SET context = '"not-an-object"'::jsonb
		 WHERE tenant_id = $1 AND session_id = $2 AND decision_id = $3`,
		tenant, session, decision); err != nil {
		t.Fatalf("corrupt context: %v", err)
	}
	got, err := writer.Get(ctx, tenant, session, decision)
	if err != nil {
		t.Fatalf("read malformed context: %v", err)
	}
	if got.Context != nil {
		t.Fatalf("malformed context decoded to %v, want nil", got.Context)
	}
	if got.Kind != KindConfirm || got.Status != StatusOpen {
		t.Fatalf("row after malformed context = %+v", got)
	}
}
