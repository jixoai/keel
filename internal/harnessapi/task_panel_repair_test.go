package harnessapi

// The HTTP task panel must repair a projection that lags the ledger
// (jixoai/keel#137, gap b): before this change the panel read only repaired
// through a card-resolution miss, so a session whose projection missed a
// committed task event rendered the old card until a rebuild happened to run.
//
// The fixture commits the event straight into the in-memory ledger, which is
// exactly the state a crash between the commit and the projection leaves, and
// asserts the next GET repairs it from the ledger without duplicating rows.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/tasklog"
)

func TestTaskPanelRepairsAProjectionBehindTheLedger(t *testing.T) {
	fixture := newTaskWriteFixture(t)
	ctx := context.Background()

	created, err := fixture.service.Create(ctx, fixture.scope(), tasklog.CreateInput{
		Title: "before the crash", Origin: tasklog.OriginHuman,
	}, uuid.NewString())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// The crash window: the ledger gets the update, the projection does not.
	raw, err := json.Marshal(map[string]any{
		"taskId": created.TaskID.String(), "title": "committed before the crash",
		"status": tasklog.StatusInProgress,
	})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if _, err := fixture.ledger.Commit(ctx, kernel.CommitRequest{
		Scope: fixture.scope(), Kind: kernel.KindTaskUpdated, System: true,
		TaskEventKey: "crash-window:" + uuid.NewString(), Payload: raw,
	}); err != nil {
		t.Fatalf("commit outside the projection: %v", err)
	}
	if seq, err := fixture.projection.ProjectedSeq(ctx, fixture.tenant, fixture.session); err != nil || seq != created.UpdatedSeq {
		t.Fatalf("projection head before the read = %d (%v), want the create seq %d", seq, err, created.UpdatedSeq)
	}

	var body TaskPanelView
	code := doJSON(t, fixture.server.Client(), http.MethodGet,
		fixture.server.URL+"/v1/sessions/"+fixture.session.String()+"/task-panel",
		fixture.tenant, nil, &body)
	if code != http.StatusOK {
		t.Fatalf("GET task-panel = %d", code)
	}
	if len(body.Cards) != 1 || body.Cards[0].Title != "committed before the crash" || body.Cards[0].Status != tasklog.StatusInProgress {
		t.Fatalf("panel cards = %+v, want the ledger's committed title/status", body.Cards)
	}
	found := false
	for _, event := range body.Events {
		if event.Kind == string(kernel.KindTaskUpdated) {
			found = true
		}
	}
	if !found {
		t.Fatalf("panel events = %+v, want the committed task.updated", body.Events)
	}
	ledgerSeq, err := fixture.ledger.TaskLedgerSeq(ctx, fixture.scope(), 0)
	if err != nil {
		t.Fatalf("ledger head: %v", err)
	}
	projectedSeq, err := fixture.projection.ProjectedSeq(ctx, fixture.tenant, fixture.session)
	if err != nil {
		t.Fatalf("projection head: %v", err)
	}
	if projectedSeq != ledgerSeq {
		t.Fatalf("projection head after the read = %d, ledger head = %d", projectedSeq, ledgerSeq)
	}
	ledgerEvents, err := fixture.ledger.LoadEvents(ctx, fixture.scope(), 0, 0)
	if err != nil {
		t.Fatalf("ledger events: %v", err)
	}
	count, err := fixture.projection.CountEvents(ctx, fixture.tenant, fixture.session)
	if err != nil {
		t.Fatalf("projection count: %v", err)
	}
	if count != len(ledgerEvents) {
		t.Fatalf("projection holds %d events, ledger holds %d: the repair duplicated or dropped rows", count, len(ledgerEvents))
	}
}
