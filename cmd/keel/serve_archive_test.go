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
