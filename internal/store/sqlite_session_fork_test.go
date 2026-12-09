package store

// SQLite parity tests for the session fork fact (tenant schema v19). The
// PostgreSQL semantics are pinned in session_fork_test.go; these tests exercise
// the same three outcomes, the idempotent/re-pointing write rules and the
// cleanup helpers through the SQLite backend.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sessionfork"
)

func TestSQLiteSessionForkRoundTripAndRefusals(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "fork.db"))
	tenant, parent := mustCreateSQLiteScope(t, st)
	child := uuid.New()
	if err := st.CreateSession(ctx, tenant, child); err != nil {
		t.Fatal(err)
	}
	fact := sessionfork.Fact{
		ParentSessionID:  parent,
		OriginSeq:        42,
		TreeHash:         "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		ConfigHash:       "sha256:config",
		ToolManifestHash: "sha256:manifest",
		AnchorSeq:        40,
	}
	if err := st.RecordSessionFork(ctx, tenant, child, fact); err != nil {
		t.Fatalf("record fork: %v", err)
	}
	// Idempotent for the same fact.
	if err := st.RecordSessionFork(ctx, tenant, child, fact); err != nil {
		t.Fatalf("record same fork again: %v", err)
	}
	got, found, err := st.SessionFork(ctx, tenant, child)
	if err != nil || !found {
		t.Fatalf("read fork: found=%v err=%v", found, err)
	}
	if got != fact {
		t.Fatalf("fork fact = %+v, want %+v", got, fact)
	}
	// A second origin cannot re-point a deterministic child id.
	other := sessionfork.Fact{ParentSessionID: uuid.New(), OriginSeq: 7}
	if err := st.RecordSessionFork(ctx, tenant, child, other); err == nil {
		t.Fatal("re-pointing a forked session at another parent must fail")
	}
	// The fact is unchanged by the refused write.
	got, found, err = st.SessionFork(ctx, tenant, child)
	if err != nil || !found || got != fact {
		t.Fatalf("fork after refused re-point = %+v found=%v err=%v", got, found, err)
	}
	// A missing session is a typed refusal.
	if err := st.RecordSessionFork(ctx, tenant, uuid.New(), fact); !errors.Is(err, ErrNoSession) {
		t.Fatalf("record missing session = %v, want ErrNoSession", err)
	}
	// A normal session is not a fork.
	plain := uuid.New()
	if err := st.CreateSession(ctx, tenant, plain); err != nil {
		t.Fatal(err)
	}
	if _, found, err := st.SessionFork(ctx, tenant, plain); err != nil || found {
		t.Fatalf("plain session fork = found=%v err=%v", found, err)
	}
	// A session that does not exist answers ErrNoSession, not found=false.
	if _, found, err := st.SessionFork(ctx, tenant, uuid.New()); found || !errors.Is(err, ErrNoSession) {
		t.Fatalf("missing session fork = found=%v err=%v, want ErrNoSession", found, err)
	}
	// Another tenant cannot read the fact.
	if _, _, err := st.SessionFork(ctx, uuid.New(), child); !errors.Is(err, ErrNoSession) {
		t.Fatalf("cross-tenant fork read = %v, want ErrNoSession", err)
	}
}

func TestSQLiteSessionForkCleanupHelpers(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "fork-cleanup.db"))
	tenant, parent := mustCreateSQLiteScope(t, st)
	child := uuid.New()
	if err := st.CreateSession(ctx, tenant, child); err != nil {
		t.Fatal(err)
	}
	fact := sessionfork.Fact{ParentSessionID: parent, OriginSeq: 9, TreeHash: "sha256:tree"}
	if err := st.RecordSessionFork(ctx, tenant, child, fact); err != nil {
		t.Fatal(err)
	}
	if err := st.ClearSessionFork(ctx, tenant, child); err != nil {
		t.Fatal(err)
	}
	if _, found, err := st.SessionFork(ctx, tenant, child); err != nil || found {
		t.Fatalf("cleared fork = found=%v err=%v", found, err)
	}

	// Archive then revive (the retry path).
	if archived, err := st.ArchiveSession(ctx, tenant, child); err != nil || !archived {
		t.Fatalf("archive = %v err=%v", archived, err)
	}
	if err := st.EnsureSessionActive(ctx, tenant, child); err != nil {
		t.Fatal(err)
	}
	var archivedAt sql.NullInt64
	if err := st.TenantRead(ctx, tenant, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT archived_at FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
			tenant.String(), child.String()).Scan(&archivedAt)
	}); err != nil {
		t.Fatal(err)
	}
	if archivedAt.Valid {
		t.Fatalf("session still archived at %d", archivedAt.Int64)
	}

	// An empty session is deleted; one with an event is not.
	if deleted, err := st.DeleteSessionIfEmpty(ctx, tenant, child); err != nil || !deleted {
		t.Fatalf("delete empty = %v err=%v", deleted, err)
	}
	withEvent := uuid.New()
	if err := st.CreateSession(ctx, tenant, withEvent); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, tenant, withEvent, EventUserMessage, map[string]string{"text": "x"}); err != nil {
		t.Fatal(err)
	}
	if deleted, err := st.DeleteSessionIfEmpty(ctx, tenant, withEvent); err != nil || deleted {
		t.Fatalf("delete session with events = %v err=%v", deleted, err)
	}
	// A run row also pins the session (the ledger/runs audit truth).
	withRun := uuid.New()
	if err := st.CreateSession(ctx, tenant, withRun); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, withRun); err != nil {
		t.Fatal(err)
	}
	if deleted, err := st.DeleteSessionIfEmpty(ctx, tenant, withRun); err != nil || deleted {
		t.Fatalf("delete session with runs = %v err=%v", deleted, err)
	}
	// A checkpoint policy override is durable session state: deleting the
	// session would orphan the row.
	withPolicy := uuid.New()
	if err := st.CreateSession(ctx, tenant, withPolicy); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetSessionCheckpointPolicy(ctx, tenant, withPolicy, json.RawMessage(`{"maxCheckpoints":1}`)); err != nil {
		t.Fatal(err)
	}
	if deleted, err := st.DeleteSessionIfEmpty(ctx, tenant, withPolicy); err != nil || deleted {
		t.Fatalf("delete session with checkpoint policy = %v err=%v", deleted, err)
	}
	// A submission is durable request state too.
	withSubmission := uuid.New()
	if err := st.CreateSession(ctx, tenant, withSubmission); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Submit(ctx, tenant, "cleanup-submission", withSubmission, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if deleted, err := st.DeleteSessionIfEmpty(ctx, tenant, withSubmission); err != nil || deleted {
		t.Fatalf("delete session with submission = %v err=%v", deleted, err)
	}
}

// TestSQLiteSessionForkColumnsAreSQLTextual pins the storage shape: UUIDs and
// hashes are TEXT, sequence columns are INTEGER, and a non-fork row carries
// NULL/0 exactly like PostgreSQL's defaults.
func TestSQLiteSessionForkColumnsAreSQLTextual(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "fork-shape.db"))
	tenant, parent := mustCreateSQLiteScope(t, st)
	child := uuid.New()
	if err := st.CreateSession(ctx, tenant, child); err != nil {
		t.Fatal(err)
	}
	fact := sessionfork.Fact{ParentSessionID: parent, OriginSeq: 5, TreeHash: "t", AnchorSeq: 4}
	if err := st.RecordSessionFork(ctx, tenant, child, fact); err != nil {
		t.Fatal(err)
	}
	var (
		parentRaw, treeRaw, configRaw, manifestRaw *string
		origin, anchor                             int64
	)
	if err := st.TenantRead(ctx, tenant, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT fork_parent_session_id, fork_origin_seq, fork_tree_hash,
			        fork_config_hash, fork_tool_manifest_hash, fork_anchor_seq
			   FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
			tenant.String(), child.String()).
			Scan(&parentRaw, &origin, &treeRaw, &configRaw, &manifestRaw, &anchor)
	}); err != nil {
		t.Fatal(err)
	}
	if parentRaw == nil || *parentRaw != parent.String() {
		t.Fatalf("fork_parent_session_id = %v, want %s", parentRaw, parent)
	}
	if origin != 5 || anchor != 4 {
		t.Fatalf("origin/anchor = %d/%d, want 5/4", origin, anchor)
	}
	if treeRaw == nil || *treeRaw != "t" {
		t.Fatalf("fork_tree_hash = %v, want t", treeRaw)
	}
	if configRaw == nil || *configRaw != "" || manifestRaw == nil || *manifestRaw != "" {
		t.Fatalf("empty hashes = (%v, %v), want empty strings (PostgreSQL binds them, not NULL)", configRaw, manifestRaw)
	}

	// A fresh session keeps the defaults.
	plain := uuid.New()
	if err := st.CreateSession(ctx, tenant, plain); err != nil {
		t.Fatal(err)
	}
	if err := st.TenantRead(ctx, tenant, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT fork_parent_session_id, fork_origin_seq, fork_anchor_seq
			   FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
			tenant.String(), plain.String()).
			Scan(&parentRaw, &origin, &anchor)
	}); err != nil {
		t.Fatal(err)
	}
	if parentRaw != nil || origin != 0 || anchor != 0 {
		t.Fatalf("plain session fork columns = (%v, %d, %d), want (NULL, 0, 0)", parentRaw, origin, anchor)
	}
}
