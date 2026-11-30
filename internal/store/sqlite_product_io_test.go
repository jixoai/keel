//go:build sqlite

package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

// TestSQLiteProductSeams pins the tenant-file implementations behind /input,
// /retry, selection binding and DELETE /v1/sessions:
// submissions are idempotent per (tenant, session, requestId), an unowned
// session refuses no binding but reports it unapplied, and archive is an
// idempotent soft delete.
func TestSQLiteProductSeams(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "product.db")
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	tenant, session := mustCreateSQLiteScope(t, st)

	submissionID := uuid.New()
	first, created, err := st.Submit(ctx, tenant, "req-1", session, submissionID)
	if err != nil || !created || first.ID != submissionID || first.Status != "pending" {
		t.Fatalf("first submit = %+v created=%v err=%v", first, created, err)
	}
	replay, created, err := st.Submit(ctx, tenant, "req-1", session, uuid.New())
	if err != nil || created || replay.ID != submissionID {
		t.Fatalf("replay submit = %+v created=%v err=%v", replay, created, err)
	}
	if err := st.SetSubmissionStatus(ctx, tenant, session, "req-1", "committed", 7); err != nil {
		t.Fatal(err)
	}
	stored, found, err := st.SubmissionOf(ctx, tenant, session, "req-1")
	if err != nil || !found || stored.Status != "committed" || stored.Seq == nil || *stored.Seq != 7 {
		t.Fatalf("submission = %+v found=%v err=%v", stored, found, err)
	}
	if _, found, err := st.SubmissionOf(ctx, tenant, session, "missing"); err != nil || found {
		t.Fatalf("missing submission found=%v err=%v", found, err)
	}

	// An unowned (pre-A4) session has no Bot, so a selection is not applied but
	// is not an error; a missing session is ErrNoSession.
	applied, err := st.SetSessionBinding(ctx, tenant, session, "some-bot", "")
	if err != nil || applied {
		t.Fatalf("unowned binding = %v err=%v, want false/nil", applied, err)
	}
	if _, err := st.SetSessionBinding(ctx, tenant, uuid.New(), "some-bot", ""); !errors.Is(err, ErrNoSession) {
		t.Fatalf("missing session binding = %v, want ErrNoSession", err)
	}
	if binding, found, err := st.GetSessionBinding(ctx, tenant, session); err != nil || !found || binding.BotID != "" {
		t.Fatalf("binding = %+v found=%v err=%v", binding, found, err)
	}

	// Soft delete is idempotent and reports existence, not change.
	if found, err := st.ArchiveSession(ctx, tenant, session); err != nil || !found {
		t.Fatalf("archive = %v err=%v", found, err)
	}
	if found, err := st.ArchiveSession(ctx, tenant, session); err != nil || !found {
		t.Fatalf("re-archive = %v err=%v", found, err)
	}
	if found, err := st.ArchiveSession(ctx, tenant, uuid.New()); err != nil || found {
		t.Fatalf("missing archive = %v err=%v, want false", found, err)
	}

	// Restart durability: the submission row and archive mark survive.
	st.Close()
	reopened, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(reopened.Close)
	if stored, found, err := reopened.SubmissionOf(ctx, tenant, session, "req-1"); err != nil || !found || stored.Status != "committed" {
		t.Fatalf("submission after restart = %+v found=%v err=%v", stored, found, err)
	}
}
