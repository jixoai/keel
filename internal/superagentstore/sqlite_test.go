package superagentstore_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/boardconfigstore"
	"github.com/jixoai/keel/internal/collab"
	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/superagent"
	"github.com/jixoai/keel/internal/superagentstore"
)

// initBoardOwnerFile simulates the board adapter creating and migrating the
// shared SQLite file before the board configuration namespace opens.
func initBoardOwnerFile(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open owner file: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(fmt.Sprintf("PRAGMA application_id = %d", boardconfigstore.BoardSQLiteApplicationID)); err != nil {
		t.Fatalf("set owner application_id: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS ` + boardconfigstore.BoardSQLiteLedgerTable + ` (version INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("create owner ledger: %v", err)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO ` + boardconfigstore.BoardSQLiteLedgerTable + ` (version) VALUES (1)`); err != nil {
		t.Fatalf("record owner migration: %v", err)
	}
}

func openSQLiteProvider(t *testing.T, dir string) *pluginstorage.SQLiteProvider {
	t.Helper()
	initBoardOwnerFile(t, filepath.Join(dir, boardconfigstore.NamespaceSQLiteFile))
	provider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: dir},
		[]pluginstorage.Definition{superagentstore.Definition(), boardconfigstore.Definition()})
	if err != nil {
		t.Fatalf("new sqlite namespace provider: %v", err)
	}
	// The provider owns every namespace connection. Register its close here so
	// no test can leak a handle: on Windows SQLite keeps the file locked until
	// the last connection closes, which turns a leaked provider into a
	// t.TempDir cleanup failure. Close is idempotent, so tests that close the
	// provider explicitly to prove a reopen still work.
	t.Cleanup(func() {
		if err := provider.Close(); err != nil {
			t.Errorf("close sqlite namespace provider: %v", err)
		}
	})
	return provider
}

// TestSQLiteNamespaceLifecycle pins the SQLite half of the namespace boundary:
// the superagent store runs on its own file and ledger, survives a reopen, keeps
// tenants apart, refuses a second in-process writer lease, and cannot see the
// board namespace's tables.
func TestSQLiteNamespaceLifecycle(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	provider := openSQLiteProvider(t, dir)
	ns, err := provider.Open(ctx, pluginstorage.NamespaceSuperagent)
	if err != nil {
		t.Fatalf("open superagent namespace: %v", err)
	}
	board, err := provider.Open(ctx, pluginstorage.NamespaceBoard)
	if err != nil {
		t.Fatalf("open board namespace: %v", err)
	}
	domain, err := superagentstore.New(ns)
	if err != nil {
		t.Fatalf("new superagent store: %v", err)
	}

	// Independent migration ledgers: each namespace records its own version.
	for _, name := range []pluginstorage.NamespaceName{pluginstorage.NamespaceSuperagent, pluginstorage.NamespaceBoard} {
		handle := ns
		if name == pluginstorage.NamespaceBoard {
			handle = board
		}
		var versions int
		if err := handle.DB().QueryRow(ctx,
			`SELECT count(*) FROM namespace_migrations WHERE namespace = ?`, string(name)).Scan(&versions); err != nil {
			t.Fatalf("read %s ledger: %v", name, err)
		}
		if versions == 0 {
			t.Fatalf("%s namespace has no migration ledger rows", name)
		}
	}

	tenantA, tenantB := uuid.New(), uuid.New()
	item := collab.WorkItem{
		ID: uuid.New(), TenantID: tenantA, ModeID: collab.ModeSuperagent,
		Title: "namespace ticket", Status: collab.WorkItemOpen,
	}
	created, err := domain.CreateWorkItem(ctx, item)
	if err != nil {
		t.Fatalf("CreateWorkItem: %v", err)
	}
	if _, err := domain.GetWorkItem(ctx, tenantB, item.ID); !errors.Is(err, collab.ErrWorkItemNotFound) {
		t.Fatalf("cross-tenant GetWorkItem = %v, want ErrWorkItemNotFound", err)
	}

	// No cross-namespace query: the board tables do not exist in the
	// superagent file, and the superagent tables do not exist in the board file.
	if _, err := ns.DB().Exec(ctx, `SELECT 1 FROM board_tenant_sync_entries`); err == nil {
		t.Fatal("superagent namespace can read a board table")
	}
	if _, err := board.DB().Exec(ctx, `SELECT 1 FROM superagent_work_items`); err == nil {
		t.Fatal("board namespace can read a superagent table")
	}
	// A transaction belongs to one namespace at the API boundary: beginning on
	// the superagent handle cannot reach the board file, and vice versa.
	tx, err := ns.DB().Begin(ctx)
	if err != nil {
		t.Fatalf("begin superagent tx: %v", err)
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM board_tenant_sync_entries`); err == nil {
		t.Fatalf("cross-namespace transaction reached a board table")
	}
	_ = tx.Rollback(ctx)

	// Process-local writer lease: the second Store handle in this process is
	// refused, and release makes it available again. Another process is not
	// excluded (SQLite reports CrossProcessLeases=false).
	lease, err := domain.AcquireWriterLease(ctx, tenantA)
	if err != nil {
		t.Fatalf("acquire lease: %v", err)
	}
	if err := lease.Healthy(ctx); err != nil {
		t.Fatalf("healthy lease: %v", err)
	}
	second, err := superagentstore.New(ns)
	if err != nil {
		t.Fatalf("second store: %v", err)
	}
	if _, err := second.AcquireWriterLease(ctx, tenantA); !errors.Is(err, superagent.ErrWriterLeaseHeld) {
		t.Fatalf("second lease = %v, want ErrWriterLeaseHeld", err)
	}
	if err := lease.Release(ctx); err != nil {
		t.Fatalf("release lease: %v", err)
	}
	if err := lease.Healthy(ctx); !errors.Is(err, superagent.ErrWriterLeaseHeld) {
		t.Fatalf("healthy after release = %v, want ErrWriterLeaseHeld", err)
	}
	regained, err := domain.AcquireWriterLease(ctx, tenantA)
	if err != nil {
		t.Fatalf("reacquire lease: %v", err)
	}
	_ = regained.Release(ctx)

	// Link dedupe exercises the SQLite ON CONFLICT/expression-index rewrite.
	link := collab.Link{
		ID: uuid.New(), TenantID: tenantA, Kind: collab.LinkReview,
		From:      collab.LinkEndpoint{Type: collab.LinkEndpointWorkItem, ID: item.ID.String()},
		To:        collab.LinkEndpoint{Type: collab.LinkEndpointWorkItem, ID: uuid.NewString()},
		CreatedAt: time.Now().UTC(),
	}
	first, err := domain.AddLink(ctx, link)
	if err != nil {
		t.Fatalf("AddLink: %v", err)
	}
	again, err := domain.AddLink(ctx, collab.Link{
		ID: uuid.New(), TenantID: tenantA, Kind: collab.LinkReview,
		From: link.From, To: link.To, CreatedAt: time.Now().UTC(),
	})
	if err != nil || again.ID != first.ID {
		t.Fatalf("link dedupe = %+v err=%v, want %s", again, err, first.ID)
	}

	// Restart: close the provider, reopen the same directory, read the row.
	if err := provider.Close(); err != nil {
		t.Fatalf("close provider: %v", err)
	}
	reopenedProvider := openSQLiteProvider(t, dir)
	defer reopenedProvider.Close()
	reopenedNS, err := reopenedProvider.Open(ctx, pluginstorage.NamespaceSuperagent)
	if err != nil {
		t.Fatalf("reopen superagent namespace: %v", err)
	}
	reopened, err := superagentstore.New(reopenedNS)
	if err != nil {
		t.Fatalf("reopen superagent store: %v", err)
	}
	stored, err := reopened.GetWorkItem(ctx, tenantA, item.ID)
	if err != nil {
		t.Fatalf("read after restart: %v", err)
	}
	if stored.Title != created.Title || stored.ID != created.ID {
		t.Fatalf("restart row = %+v, want %+v", stored, created)
	}
	if _, err := reopened.GetWorkItem(ctx, tenantB, item.ID); !errors.Is(err, collab.ErrWorkItemNotFound) {
		t.Fatalf("cross-tenant read after restart = %v, want ErrWorkItemNotFound", err)
	}
}

// TestSQLiteNamespaceFiles pins the one-file-per-namespace rule and the
// superagent file's application identity.
func TestSQLiteNamespaceFiles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	provider := openSQLiteProvider(t, dir)
	if _, err := provider.Open(ctx, pluginstorage.NamespaceSuperagent); err != nil {
		t.Fatalf("open superagent: %v", err)
	}
	if _, err := provider.Open(ctx, pluginstorage.NamespaceBoard); err != nil {
		t.Fatalf("open board: %v", err)
	}
	for _, name := range []string{"superagent.db", "board.db"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.IsDir() {
			t.Fatalf("namespace file %s: %v", name, err)
		}
	}
	var applied int64
	if err := func() error {
		ns, err := provider.Open(ctx, pluginstorage.NamespaceSuperagent)
		if err != nil {
			return err
		}
		return ns.DB().QueryRow(ctx, `SELECT count(*) FROM namespace_migrations WHERE namespace = ?`,
			string(pluginstorage.NamespaceSuperagent)).Scan(&applied)
	}(); err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	if applied != 1 {
		t.Fatalf("superagent ledger rows = %d, want 1", applied)
	}
	if !strings.Contains(superagentstore.NamespaceSQLiteFile, "superagent") {
		t.Fatalf("default sqlite file = %q", superagentstore.NamespaceSQLiteFile)
	}
}

// TestSQLiteDomainSurface exercises every table family through the real store
// methods, so a PostgreSQL-shaped statement that the rewrite cannot map fails
// here rather than only in a lite deployment.
func TestSQLiteDomainSurface(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	provider := openSQLiteProvider(t, dir)
	defer provider.Close()
	ns, err := provider.Open(ctx, pluginstorage.NamespaceSuperagent)
	if err != nil {
		t.Fatalf("open namespace: %v", err)
	}
	domain, err := superagentstore.New(ns)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	tenant := uuid.New()
	now := time.Now().UTC()

	item, err := domain.CreateWorkItem(ctx, collab.WorkItem{
		ID: uuid.New(), TenantID: tenant, ModeID: collab.ModeSuperagent,
		Title: "surface", Status: collab.WorkItemOpen,
	})
	if err != nil {
		t.Fatalf("create work item: %v", err)
	}
	assignment, err := domain.CreateAssignment(ctx, collab.Assignment{
		ID: uuid.New(), TenantID: tenant, WorkItemID: item.ID, ModeID: item.ModeID,
		BotID: "worker", SessionID: uuid.New(), Status: collab.AssignmentActive,
		Title: "work", Input: json.RawMessage(`{"a":1}`), CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create assignment: %v", err)
	}
	assignments, err := domain.ListAssignmentsByStatus(ctx, tenant, collab.AssignmentActive)
	if err != nil || len(assignments) != 1 {
		t.Fatalf("list assignments by status = %d, %v", len(assignments), err)
	}
	allAssignments, err := domain.ListAssignmentsByStatus(ctx, tenant)
	if err != nil || len(allAssignments) != 1 {
		t.Fatalf("list all assignments = %d, %v", len(allAssignments), err)
	}
	if _, _, err := domain.ClaimWorkerReport(ctx, superagent.WorkerReport{
		TenantID: tenant, WorkItemID: item.ID, AssignmentID: assignment.ID,
		SessionID: assignment.SessionID, RequestID: "r1", State: superagent.ReportWaiting,
		Summary: "waiting", Result: json.RawMessage(`{"ok":true}`), CreatedAt: now,
	}); err != nil {
		t.Fatalf("claim worker report: %v", err)
	}
	if _, created, err := domain.ClaimWorkerReport(ctx, superagent.WorkerReport{
		TenantID: tenant, WorkItemID: item.ID, AssignmentID: assignment.ID,
		SessionID: assignment.SessionID, RequestID: "r1", State: superagent.ReportWaiting,
	}); err != nil || created {
		t.Fatalf("replayed claim created=%v err=%v", created, err)
	}
	reports, err := domain.ListWorkerReports(ctx, tenant, item.ID)
	if err != nil || len(reports) != 1 || reports[0].Result == nil {
		t.Fatalf("list reports = %+v err=%v", reports, err)
	}
	if ok, err := domain.MarkWorkerReportAudited(ctx, tenant, reports[0].ID, now); err != nil || !ok {
		t.Fatalf("audit report = %v/%v", ok, err)
	}

	attention, err := domain.CreateAttention(ctx, collab.Attention{
		ID: uuid.New(), TenantID: tenant, WorkItemID: item.ID, AssignmentID: assignment.ID,
		ModeID: item.ModeID, SessionID: assignment.SessionID, RequestID: "q1",
		Kind: "question", Prompt: "approve?", Options: []collab.AttentionOption{{ID: "yes"}},
		Route: collab.AttentionRouteHuman, Status: collab.AttentionOpen,
		CreatedAt: now, Deadline: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("create attention: %v", err)
	}
	open, err := domain.ListOpenAttentions(ctx, tenant)
	if err != nil || len(open) != 1 {
		t.Fatalf("list open attentions = %d, %v", len(open), err)
	}
	byStatus, err := domain.ListAttentionsByStatus(ctx, tenant, item.ModeID, 10, collab.AttentionOpen)
	if err != nil || len(byStatus) != 1 {
		t.Fatalf("list attentions by status = %d, %v", len(byStatus), err)
	}
	attention.Status = collab.AttentionAnswered
	if _, err := domain.UpdateAttention(ctx, attention); err != nil {
		t.Fatalf("update attention: %v", err)
	}

	if seen, err := domain.SourceEventSeen(ctx, tenant, "github", "e1"); err != nil || seen {
		t.Fatalf("seen before = %v/%v", seen, err)
	}
	if err := domain.RecordSourceEvent(ctx, superagent.SeenEvent{
		TenantID: tenant, SourceID: "github", EventID: "e1", Kind: "issue",
		Payload: json.RawMessage(`{"n":1}`), Decision: "accepted", WorkItemID: item.ID,
		ReceivedAt: now, CreatedAt: now,
	}); err != nil {
		t.Fatalf("record source event: %v", err)
	}
	if seen, err := domain.SourceEventSeen(ctx, tenant, "github", "e1"); err != nil || !seen {
		t.Fatalf("seen after = %v/%v", seen, err)
	}
	if err := domain.SetSourceCursor(ctx, tenant, "github", "c1"); err != nil {
		t.Fatalf("set cursor: %v", err)
	}
	if cursor, err := domain.GetSourceCursor(ctx, tenant, "github"); err != nil || cursor != "c1" {
		t.Fatalf("cursor = %q/%v", cursor, err)
	}

	subscription, err := domain.CreateSubscription(ctx, superagent.Subscription{
		ID: uuid.New(), TenantID: tenant, WorkItemID: item.ID,
		Thread: superagent.ThreadRef{Source: "github", Kind: "issue", ID: "1"}, Active: true,
	})
	if err != nil {
		t.Fatalf("create subscription: %v", err)
	}
	subs, err := domain.ListThreadSubscriptions(ctx, tenant, subscription.Thread)
	if err != nil || len(subs) != 1 {
		t.Fatalf("thread subscriptions = %d/%v", len(subs), err)
	}

	message, err := domain.EnqueueOutbox(ctx, superagent.OutboxMessage{
		TenantID: tenant, WorkItemID: item.ID, AttentionID: attention.ID,
		ChannelID: "channel", Thread: superagent.ThreadRef{Kind: "thread", ID: "t1"},
		Text: "hello", Data: json.RawMessage(`{"x":1}`), IdempotencyKey: "m1",
	})
	if err != nil {
		t.Fatalf("enqueue outbox: %v", err)
	}
	if again, err := domain.EnqueueOutbox(ctx, superagent.OutboxMessage{
		TenantID: tenant, ChannelID: "channel", Text: "hello", IdempotencyKey: "m1",
	}); err != nil || again.ID != message.ID {
		t.Fatalf("outbox idempotency = %+v/%v", again, err)
	}
	pending, err := domain.ListOutbox(ctx, tenant, superagent.OutboxPending, 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("list outbox = %d/%v", len(pending), err)
	}
	message.Status = superagent.OutboxSent
	if _, err := domain.UpdateOutbox(ctx, message); err != nil {
		t.Fatalf("update outbox: %v", err)
	}

	parent := uuid.New()
	if err := domain.Put(ctx, collab.SessionRef{
		TenantID: tenant, SessionID: parent, BotID: "orchestrator",
		ModeID: item.ModeID, State: collab.SessionActive, CreatedAt: now,
	}); err != nil {
		t.Fatalf("put session: %v", err)
	}
	if err := domain.Put(ctx, collab.SessionRef{
		TenantID: tenant, SessionID: assignment.SessionID, ParentSessionID: parent,
		BotID: "worker", ModeID: item.ModeID, WorkItemID: item.ID,
		State: collab.SessionActive, CreatedAt: now,
	}); err != nil {
		t.Fatalf("put child session: %v", err)
	}
	if children, err := domain.Children(ctx, tenant, parent); err != nil || len(children) != 1 {
		t.Fatalf("children = %d/%v", len(children), err)
	}
	if count, err := domain.InterruptActiveCollabSessions(ctx, tenant, item.ModeID, parent); err != nil || count != 1 {
		t.Fatalf("interrupt sessions = %d/%v", count, err)
	}
	if err := domain.SetState(ctx, tenant, assignment.SessionID, collab.SessionCancelled); err != nil {
		t.Fatalf("set state: %v", err)
	}

	// superagent_board_links is the mirror identity map; it has its own partial
	// unique index and reverse lookup that the SQLite schema must preserve.
	link, err := domain.PutBoardLink(ctx, superagentstore.BoardLink{
		TenantID: tenant, Source: "superagent", SourceID: item.ID.String(),
		Kind: superagentstore.BoardLinkTicket, BoardTaskID: 42,
	})
	if err != nil || link.BoardTaskID != 42 {
		t.Fatalf("put board link = %+v/%v", link, err)
	}
	if again, err := domain.PutBoardLink(ctx, superagentstore.BoardLink{
		TenantID: tenant, Source: "superagent", SourceID: item.ID.String(),
		Kind: superagentstore.BoardLinkTicket, BoardTaskID: 42,
	}); err != nil || again.BoardTaskID != 42 {
		t.Fatalf("idempotent board link = %+v/%v", again, err)
	}
	if _, err := domain.PutBoardLink(ctx, superagentstore.BoardLink{
		TenantID: tenant, Source: "superagent", SourceID: item.ID.String(),
		Kind: superagentstore.BoardLinkTicket, BoardTaskID: 43,
	}); err == nil {
		t.Fatal("a second board task for one source key was accepted")
	}
	if err := domain.SetBoardLinkClaimEpoch(ctx, tenant, "superagent", item.ID.String(),
		superagentstore.BoardLinkTicket, 7); err != nil {
		t.Fatalf("set claim epoch: %v", err)
	}
	if found, ok, err := domain.GetBoardLinkByTask(ctx, tenant, "superagent",
		superagentstore.BoardLinkTicket, 42); err != nil || !ok || found.ClaimEpoch != 7 {
		t.Fatalf("board link by task = %+v/%v/%v", found, ok, err)
	}
	if _, ok, err := domain.GetBoardLink(ctx, uuid.New(), "superagent", item.ID.String(),
		superagentstore.BoardLinkTicket); err != nil || ok {
		t.Fatalf("foreign board link = %v/%v", ok, err)
	}
}

// TestDomainSurvivesAssemblyAndStopsOnShutdown pins the provider/namespace
// lifetime contract: the handle stays open after the assembly helper returns
// (the store is usable from the long-lived runtime), and closing the provider
// is what stops it. A constructor-frame defer would pass the first half and
// fail the second, which is the regression this test exists for.
func TestDomainSurvivesAssemblyAndStopsOnShutdown(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	provider := openSQLiteProvider(t, dir)
	assemble := func() *superagentstore.Store {
		ns, err := provider.Open(ctx, pluginstorage.NamespaceSuperagent)
		if err != nil {
			t.Fatalf("open namespace: %v", err)
		}
		domain, err := superagentstore.New(ns)
		if err != nil {
			t.Fatalf("new store: %v", err)
		}
		return domain
	}
	// The assembly frame (and any defer it might carry) is gone here.
	domain := assemble()
	tenant := uuid.New()
	item, err := domain.CreateWorkItem(ctx, collab.WorkItem{
		ID: uuid.New(), TenantID: tenant, ModeID: collab.ModeSuperagent,
		Title: "post-assembly", Status: collab.WorkItemOpen,
	})
	if err != nil {
		t.Fatalf("call after assembly: %v", err)
	}
	if _, err := domain.GetWorkItem(ctx, tenant, item.ID); err != nil {
		t.Fatalf("read after assembly: %v", err)
	}
	// Hold the process-local writer lease at shutdown without releasing it. The
	// namespace close must clear it, or a restart of the same file deadlocks.
	lease, err := domain.AcquireWriterLease(ctx, tenant)
	if err != nil {
		t.Fatalf("acquire lease: %v", err)
	}
	if err := lease.Healthy(ctx); err != nil {
		t.Fatalf("lease health: %v", err)
	}

	if err := provider.Close(); err != nil {
		t.Fatalf("shutdown close: %v", err)
	}
	if _, err := domain.GetWorkItem(ctx, tenant, item.ID); err == nil {
		t.Fatal("the store still works after the provider/namespace was closed")
	}

	// Restart on the same file: the closed namespace released the stale lease,
	// so the released lease can be reacquired by the new store.
	restartedProvider := openSQLiteProvider(t, dir)
	defer restartedProvider.Close()
	restartedNS, err := restartedProvider.Open(ctx, pluginstorage.NamespaceSuperagent)
	if err != nil {
		t.Fatalf("reopen namespace: %v", err)
	}
	restarted, err := superagentstore.New(restartedNS)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	regained, err := restarted.AcquireWriterLease(ctx, tenant)
	if err != nil {
		t.Fatalf("reacquire lease after namespace close: %v", err)
	}
	_ = regained.Release(ctx)
	if err := lease.Healthy(ctx); !errors.Is(err, superagent.ErrWriterLeaseHeld) {
		t.Fatalf("old lease after namespace close = %v, want ErrWriterLeaseHeld", err)
	}
	if _, err := restarted.GetWorkItem(ctx, tenant, item.ID); err != nil {
		t.Fatalf("read after restart: %v", err)
	}
}
