package main

// Session archive host-job teardown (change keel-bash-host-exec, #621; review
// A-P3-6): the archive path must cancel the session's bash jobs before the
// session state is released, and a cancellation failure must fail the archive
// instead of reporting success while a host process can still run.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type recordingSessionCanceler struct {
	tenant, session uuid.UUID
	calls           int
	err             error
}

func (c *recordingSessionCanceler) CancelSession(_ context.Context, tenantID, sessionID uuid.UUID) (int, error) {
	c.calls++
	c.tenant, c.session = tenantID, sessionID
	return 0, c.err
}

func TestCancelSessionHostJobsCallsManagerAndFailsClosed(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	if err := cancelSessionHostJobs(context.Background(), nil, tenant, session); err != nil {
		t.Fatalf("nil jobs = %v, want nil", err)
	}
	canceler := &recordingSessionCanceler{}
	if err := cancelSessionHostJobs(context.Background(), canceler, tenant, session); err != nil {
		t.Fatalf("cancel = %v", err)
	}
	if canceler.calls != 1 || canceler.tenant != tenant || canceler.session != session {
		t.Fatalf("cancel call = %+v, want one call for (tenant, session)", canceler)
	}
	canceler.err = errors.New("store unavailable")
	if err := cancelSessionHostJobs(context.Background(), canceler, tenant, session); err == nil {
		t.Fatal("a cancellation error was swallowed; archive would report success")
	}
}

// TestProductArchiveSessionCancelsBeforeArchive exercises the production
// archive closure constructor: the bash-job cancel runs before the archive
// callback, and a cancel error prevents the archive (fail closed). Deleting the
// cancel call from the constructor makes this test fail.
func TestProductArchiveSessionCancelsBeforeArchive(t *testing.T) {
	tenant, session := uuid.New(), uuid.New()
	canceler := &recordingSessionCanceler{}
	archiveCalled := false
	archive := newProductArchiveSession(canceler, func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
		if canceler.calls != 1 {
			t.Fatalf("archive ran before the bash-job cancel: calls=%d", canceler.calls)
		}
		if tenantID != tenant || sessionID != session {
			t.Fatalf("archive ids = %s/%s, want %s/%s", tenantID, sessionID, tenant, session)
		}
		archiveCalled = true
		return true, nil
	})
	found, err := archive(context.Background(), tenant, session)
	if err != nil || !found || !archiveCalled {
		t.Fatalf("archive = (%v,%v) called=%v", found, err, archiveCalled)
	}
	if canceler.tenant != tenant || canceler.session != session {
		t.Fatalf("cancel ids = %s/%s, want %s/%s", canceler.tenant, canceler.session, tenant, session)
	}

	canceler.err = errors.New("store unavailable")
	archiveCalled = false
	if found, err := archive(context.Background(), tenant, session); err == nil || found || archiveCalled {
		t.Fatalf("cancel error archive = (%v,%v) archiveCalled=%v, want fail closed", found, err, archiveCalled)
	}
}
