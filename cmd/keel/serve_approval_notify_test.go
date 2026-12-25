package main

// Approval provenance and notifications used to be constructed from
// a PostgreSQL pool handle, which is nil on the SQLite backend. This test is the
// constructor-level proof that the serve wiring hands the store adapter to both
// packages and their operations work on a SQLite tenant file.

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/approval"
	"github.com/jixoai/keel/internal/notify"
	"github.com/jixoai/keel/internal/store"
)

func TestApprovalNotifyConstructorsWorkOnSQLite(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	if st.PoolForTest() != nil {
		t.Fatal("SQLite store exposes a pool; this test is not exercising the nil-pool path")
	}
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "serve-approval-notify"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}

	// Approval provenance: open -> answer -> read back through the service.
	approvals := approval.NewService(approval.Options{Store: approval.NewPostgresStore(st)})
	decision := uuid.New()
	if _, created, err := approvals.Open(ctx, approval.Record{
		TenantID: tenant.String(), SessionID: session.String(), DecisionID: decision.String(),
		Kind: approval.KindConfirm, Mode: approval.ModeConfirm, Actor: "agent",
		Channel: approval.ChannelTool, Context: map[string]string{"toolCallId": "call-1"},
	}); err != nil || !created {
		t.Fatalf("approval open: created=%v err=%v", created, err)
	}
	stored, duplicate, err := approvals.RecordAnswer(ctx, approval.Record{
		TenantID: tenant.String(), SessionID: session.String(), DecisionID: decision.String(),
		Kind: approval.KindConfirm, Mode: approval.ModeConfirm, OptionID: "yes",
		Validated: true, Actor: "owner@example.test", Channel: approval.ChannelHTTP,
	})
	if err != nil || duplicate || stored.Status != approval.StatusAnswered || stored.OptionID != "yes" {
		t.Fatalf("approval answer = %+v duplicate=%v err=%v", stored, duplicate, err)
	}
	if got, found, err := approvals.Get(ctx, tenant, session, decision); err != nil || !found ||
		got.Status != approval.StatusAnswered {
		t.Fatalf("approval get = %+v found=%v err=%v", got, found, err)
	}

	// Notifications: push -> read -> list through the service.
	notifications := notify.NewService(notify.Options{
		Store: notify.NewPostgresStore(st),
	})
	// The read path detaches a fallback sweep (#349 stage 4, review P2). Registered
	// after st.Close, so it runs first (t.Cleanup is LIFO): the sweep must be done
	// before the SQLite pool closes and the temp directory is removed, otherwise a
	// ListDue that is still in flight races the WAL checkpoint out of the process
	// and the cleanup fails with "directory not empty". The serve teardown runs
	// the same wait (drainNotificationSweeps) for exactly this reason.
	t.Cleanup(notifications.WaitForSweeps)
	ack := true
	view, err := notifications.Push(ctx, notify.PushRequest{
		TenantID: tenant, SessionID: session, Text: "a task needs you", RequestID: "serve-wiring",
		Consumers: []notify.ConsumerSpec{{ID: "web", Kind: notify.ConsumerClient, Online: true, Ack: &ack}},
	})
	if err != nil {
		t.Fatalf("notification push: %v", err)
	}
	if !view.Created {
		t.Fatal("notification push did not report a fresh row")
	}
	got, err := notifications.Get(ctx, tenant, uuid.MustParse(view.NotificationID))
	if err != nil || got.Text != "a task needs you" {
		t.Fatalf("notification get = %+v err=%v", got, err)
	}
	list, err := notifications.List(ctx, tenant, &session, 10)
	if err != nil || len(list) != 1 || list[0].NotificationID != view.NotificationID {
		t.Fatalf("notification list = %+v err=%v", list, err)
	}
}
