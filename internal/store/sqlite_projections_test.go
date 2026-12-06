//go:build sqlite

package store

// Sub-agent spawn-link and external-session projections on the tenant file:
// the same idempotent write / re-point refusal / closed-vocabulary rules as
// PostgreSQL, plus the session-info read and the ghost-link cleanup.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestSQLiteSubagentLinkProjection(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "subagents.db"))
	tenant, parent := mustCreateSQLiteScope(t, st)

	link := SubagentLinkRow{
		TenantID: tenant, SessionID: uuid.New(), ParentSessionID: parent,
		ModeID: "worker", Depth: 2, MaxDepth: 3, MaxChildren: 4,
		Budget: json.RawMessage(`{"tokens":1000}`),
	}
	// The projection is written before the child's first input: the child's
	// session row does not exist yet and must be created by the link write.
	if err := st.RecordSubagentLink(ctx, link); err != nil {
		t.Fatalf("record link: %v", err)
	}
	stored, found, err := st.SubagentLink(ctx, tenant, link.SessionID)
	if err != nil || !found {
		t.Fatalf("read link = found=%v err=%v", found, err)
	}
	if stored.ParentSessionID != parent || stored.Depth != 2 || stored.ModeID != "worker" ||
		stored.MaxDepth != 3 || stored.MaxChildren != 4 {
		t.Fatalf("stored link = %+v", stored)
	}
	if string(stored.Budget) != `{"tokens":1000}` {
		t.Fatalf("stored budget = %s", stored.Budget)
	}
	// The child session row exists with the default native state.
	if _, err := st.GetSessionInfo(ctx, tenant, link.SessionID); err != nil {
		t.Fatalf("child session row = %v, want the projection to create it", err)
	}

	// The same link twice is idempotent, including with an empty budget.
	if err := st.RecordSubagentLink(ctx, link); err != nil {
		t.Fatalf("idempotent record: %v", err)
	}
	withoutBudget := link
	withoutBudget.Budget = nil
	if err := st.RecordSubagentLink(ctx, withoutBudget); err != nil {
		t.Fatalf("record without budget: %v", err)
	}

	// Re-pointing the child at another parent is refused.
	sibling := SubagentLinkRow{
		TenantID: tenant, SessionID: link.SessionID, ParentSessionID: uuid.New(),
		ModeID: "worker", Depth: 1, MaxDepth: 1, MaxChildren: 1,
	}
	if err := st.RecordSubagentLink(ctx, sibling); err == nil {
		t.Fatal("re-pointing a child at another origin was accepted")
	}

	// Children list is ordered and excludes archived children.
	child2 := SubagentLinkRow{
		TenantID: tenant, SessionID: uuid.New(), ParentSessionID: parent,
		ModeID: "planner", Depth: 1, MaxDepth: 1, MaxChildren: 2,
	}
	if err := st.RecordSubagentLink(ctx, child2); err != nil {
		t.Fatalf("record second child: %v", err)
	}
	if found, err := st.ArchiveSession(ctx, tenant, link.SessionID); err != nil || !found {
		t.Fatalf("archive child = %v err=%v", found, err)
	}
	children, err := st.SubagentChildren(ctx, tenant, parent)
	if err != nil {
		t.Fatalf("list children: %v", err)
	}
	if len(children) != 1 || children[0].SessionID != child2.SessionID {
		t.Fatalf("children = %+v, want only the unarchived child", children)
	}

	// The recursive tree read returns the unarchived descendants under the root.
	tree, err := st.SubagentTree(ctx, tenant, parent)
	if err != nil {
		t.Fatalf("subagent tree: %v", err)
	}
	if len(tree) != 1 || tree[0].SessionID != child2.SessionID || tree[0].Depth != 1 {
		t.Fatalf("tree = %+v, want the unarchived child only", tree)
	}
	if tree[0].ModeID != "planner" || tree[0].ParentSessionID != parent {
		t.Fatalf("tree row = %+v", tree[0])
	}

	// A deleted (ghost) link leaves the child as an ordinary root session.
	if err := st.DeleteSubagentLink(ctx, tenant, child2.SessionID); err != nil {
		t.Fatalf("delete link: %v", err)
	}
	if _, found, err := st.SubagentLink(ctx, tenant, child2.SessionID); err != nil || found {
		t.Fatalf("after delete = found=%v err=%v", found, err)
	}
	if _, err := st.GetSessionInfo(ctx, tenant, child2.SessionID); err != nil {
		t.Fatalf("child session row after link delete = %v, want it kept", err)
	}

	// An invalid link is refused before any write.
	for name, invalid := range map[string]SubagentLinkRow{
		"zero depth": {TenantID: tenant, SessionID: uuid.New(), ParentSessionID: parent,
			ModeID: "worker", MaxDepth: 1},
		"no mode": {TenantID: tenant, SessionID: uuid.New(), ParentSessionID: parent,
			Depth: 1, MaxDepth: 1},
		"zero max depth": {TenantID: tenant, SessionID: uuid.New(), ParentSessionID: parent,
			ModeID: "worker", Depth: 1, MaxDepth: 0},
		"negative children": {TenantID: tenant, SessionID: uuid.New(), ParentSessionID: parent,
			ModeID: "worker", Depth: 1, MaxDepth: 1, MaxChildren: -1},
	} {
		if err := st.RecordSubagentLink(ctx, invalid); err == nil {
			t.Fatalf("%s: invalid link accepted", name)
		}
	}

	// Isolation: another tenant sees neither the link nor the child.
	if _, found, err := st.SubagentLink(ctx, uuid.New(), link.SessionID); err != nil || found {
		t.Fatalf("foreign tenant link = found=%v err=%v", found, err)
	}
	if children, err := st.SubagentChildren(ctx, uuid.New(), parent); err != nil || len(children) != 0 {
		t.Fatalf("foreign tenant children = %+v err=%v", children, err)
	}
}

func TestSQLiteActiveSubagentCounters(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "counters.db"))
	tenant, parent := mustCreateSQLiteScope(t, st)

	// A live child run counts; a finished child does not occupy a width slot.
	live := uuid.New()
	if err := st.RecordSubagentLink(ctx, SubagentLinkRow{
		TenantID: tenant, SessionID: live, ParentSessionID: parent,
		ModeID: "worker", Depth: 1, MaxDepth: 1, MaxChildren: 1,
	}); err != nil {
		t.Fatalf("record live child: %v", err)
	}
	if err := st.EnqueueRun(ctx, tenant, live); err != nil {
		t.Fatalf("enqueue live child: %v", err)
	}
	finished := uuid.New()
	if err := st.RecordSubagentLink(ctx, SubagentLinkRow{
		TenantID: tenant, SessionID: finished, ParentSessionID: parent,
		ModeID: "worker", Depth: 1, MaxDepth: 1, MaxChildren: 1,
	}); err != nil {
		t.Fatalf("record finished child: %v", err)
	}
	if err := st.EnqueueRun(ctx, tenant, finished); err != nil {
		t.Fatalf("enqueue finished child: %v", err)
	}
	claimed, err := st.ClaimRun(ctx, 10_000_000_000)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	// Settle the claimed row (the claim is FIFO, but naming it keeps the test
	// independent of ordering).
	if _, err := st.FinishRun(ctx, claimed.TenantID, claimed.SessionID, 0, nil,
		claimed.Attempts+1, claimed.Attempts); err != nil {
		t.Fatalf("finish claimed run: %v", err)
	}
	if claimed.SessionID == live {
		// The FIFO claim took the first child; the second stays live.
		if err := st.EnqueueRun(ctx, tenant, finished); err != nil {
			t.Fatalf("re-enqueue finished child: %v", err)
		}
	}

	active, err := st.CountActiveSubagentChildren(ctx, tenant, parent)
	if err != nil {
		t.Fatalf("count active children: %v", err)
	}
	if active != 1 {
		t.Fatalf("active children = %d, want 1 (one live run)", active)
	}
	byMode, err := st.CountActiveSubagentSessions(ctx, tenant, "worker")
	if err != nil {
		t.Fatalf("count active by mode: %v", err)
	}
	if byMode != 1 {
		t.Fatalf("active worker sessions = %d, want 1", byMode)
	}
}

func TestSQLiteExternalSessionProjection(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "external.db"))
	tenant, native := mustCreateSQLiteScope(t, st)

	if _, found, err := st.GetExternalSession(ctx, tenant, uuid.New()); err != nil || found {
		t.Fatalf("unknown session = found=%v err=%v", found, err)
	}

	// A pristine native session may be promoted; the marks round-trip.
	sessionID := uuid.New()
	if err := st.CreateSession(ctx, tenant, sessionID); err != nil {
		t.Fatalf("create native session: %v", err)
	}
	promoted, err := st.CreateExternalSession(ctx, tenant, sessionID,
		ExternalMarks{Backend: "dsh", Ref: "ref-1"})
	if err != nil {
		t.Fatalf("promote session: %v", err)
	}
	if promoted.StateOwner != StateOwnerExternal || promoted.Backend != "dsh" ||
		promoted.Ref != "ref-1" || promoted.Status != ExternalStatusActive ||
		promoted.Metering != MeteringNone {
		t.Fatalf("promoted marks = %+v", promoted)
	}
	if !promoted.CompatMode() {
		t.Fatal("external session does not report compatibility mode")
	}

	// An idempotent refresh keeps the ref when the request names none, and
	// refuses a different backend or reference.
	refresh, err := st.CreateExternalSession(ctx, tenant, sessionID,
		ExternalMarks{Backend: "dsh", Status: ExternalStatusOpening, Metering: MeteringExternal})
	if err != nil {
		t.Fatalf("refresh session: %v", err)
	}
	if refresh.Ref != "ref-1" || refresh.Status != ExternalStatusOpening || refresh.Metering != MeteringExternal {
		t.Fatalf("refreshed marks = %+v", refresh)
	}
	if _, err := st.CreateExternalSession(ctx, tenant, sessionID,
		ExternalMarks{Backend: "other"}); !errors.Is(err, ErrExternalConflict) {
		t.Fatalf("backend change = %v, want ErrExternalConflict", err)
	}
	if _, err := st.CreateExternalSession(ctx, tenant, sessionID,
		ExternalMarks{Backend: "dsh", Ref: "ref-2"}); !errors.Is(err, ErrExternalConflict) {
		t.Fatalf("ref change = %v, want ErrExternalConflict", err)
	}

	// A native session with history is refused (no promotion of a live ledger).
	if _, err := st.AppendEvent(ctx, tenant, native, "user.message", map[string]any{"text": "hi"}); err != nil {
		t.Fatalf("append native event: %v", err)
	}
	if _, err := st.CreateExternalSession(ctx, tenant, native,
		ExternalMarks{Backend: "dsh"}); !errors.Is(err, ErrExternalConflict) {
		t.Fatalf("native promotion = %v, want ErrExternalConflict", err)
	}

	// Status transitions are the closed vocabulary; closed is terminal.
	for _, status := range []string{ExternalStatusActive, ExternalStatusUnavailable} {
		if err := st.SetExternalStatus(ctx, tenant, sessionID, status); err != nil {
			t.Fatalf("set status %s: %v", status, err)
		}
	}
	if err := st.SetExternalStatus(ctx, tenant, sessionID, ExternalStatusClosed); err != nil {
		t.Fatalf("close session: %v", err)
	}
	if err := st.SetExternalStatus(ctx, tenant, sessionID, ExternalStatusActive); !errors.Is(err, ErrExternalConflict) {
		t.Fatalf("reopen closed session = %v, want ErrExternalConflict", err)
	}
	if err := st.SetExternalStatus(ctx, tenant, native, ExternalStatusActive); !errors.Is(err, ErrExternalConflict) {
		t.Fatalf("status on native session = %v, want ErrExternalConflict", err)
	}

	// A backend-wide mark touches open sessions of that backend only.
	list, err := st.ListExternalSessions(ctx, tenant)
	if err != nil || len(list) != 1 || list[0].SessionID != sessionID {
		t.Fatalf("list external = %+v err=%v", list, err)
	}
	other, err := st.CreateExternalSession(ctx, tenant, uuid.New(), ExternalMarks{Backend: "dsh"})
	if err != nil {
		t.Fatalf("create second external: %v", err)
	}
	changed, err := st.MarkBackendUnavailable(ctx, tenant, "dsh")
	if err != nil || changed != 1 {
		t.Fatalf("mark backend unavailable = %d err=%v, want 1 (the closed row stays)", changed, err)
	}
	if read, found, err := st.GetExternalSession(ctx, tenant, other.SessionID); err != nil || !found ||
		read.Status != ExternalStatusUnavailable {
		t.Fatalf("second external after mark = %+v found=%v err=%v", read, found, err)
	}

	// GetSessionInfo is the session row read the collaboration index uses.
	for _, session := range []uuid.UUID{sessionID, native} {
		info, err := st.GetSessionInfo(ctx, tenant, session)
		if err != nil || info.SessionID != session || info.TenantID != tenant || info.State != "active" {
			t.Fatalf("session info %s = %+v err=%v", session, info, err)
		}
	}
	if _, err := st.GetSessionInfo(ctx, tenant, uuid.New()); !errors.Is(err, ErrNoSession) {
		t.Fatalf("missing session info = %v, want ErrNoSession", err)
	}
	// The archived flag is projected from archived_at.
	if found, err := st.ArchiveSession(ctx, tenant, native); err != nil || !found {
		t.Fatalf("archive native = %v err=%v", found, err)
	}
	info, err := st.GetSessionInfo(ctx, tenant, native)
	if err != nil || !info.Archived {
		t.Fatalf("archived session info = %+v err=%v", info, err)
	}

	// Isolation: a foreign tenant reads nothing and marks nothing.
	if _, found, err := st.GetExternalSession(ctx, uuid.New(), sessionID); err != nil || found {
		t.Fatalf("foreign tenant external = found=%v err=%v", found, err)
	}
	if list, err := st.ListExternalSessions(ctx, uuid.New()); err != nil || len(list) != 0 {
		t.Fatalf("foreign tenant list = %+v err=%v", list, err)
	}
	foreignTenant := uuid.New()
	if err := st.CreateTenant(ctx, foreignTenant, "external-foreign"); err != nil {
		t.Fatalf("create foreign tenant: %v", err)
	}
	foreign, err := st.CreateExternalSession(ctx, foreignTenant, uuid.New(),
		ExternalMarks{Backend: "dsh"})
	if err != nil {
		t.Fatalf("create foreign external session: %v", err)
	}
	if list, err := st.ListExternalSessions(ctx, foreign.TenantID); err != nil || len(list) != 1 {
		t.Fatalf("foreign tenant list after create = %+v err=%v", list, err)
	}
}

// TestSQLiteSubagentLinkOnExistingChildRow pins the other write order: the
// child's session row already exists (CreateSession ran first) when the link is
// recorded. The projection must attach to that row, not create a second one, and
// the child keeps its original created_at.
func TestSQLiteSubagentLinkOnExistingChildRow(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "subagents-existing.db"))
	tenant, parent := mustCreateSQLiteScope(t, st)
	child := uuid.New()
	if err := st.CreateSession(ctx, tenant, child); err != nil {
		t.Fatalf("create child session: %v", err)
	}
	before, err := st.GetSessionInfo(ctx, tenant, child)
	if err != nil {
		t.Fatalf("child info before link: %v", err)
	}
	if err := st.RecordSubagentLink(ctx, SubagentLinkRow{
		TenantID: tenant, SessionID: child, ParentSessionID: parent,
		ModeID: "worker", Depth: 1, MaxDepth: 1, MaxChildren: 2,
	}); err != nil {
		t.Fatalf("record link on existing child: %v", err)
	}
	after, err := st.GetSessionInfo(ctx, tenant, child)
	if err != nil {
		t.Fatalf("child info after link: %v", err)
	}
	if after.SessionID != before.SessionID || after.State != before.State || after.BotID != before.BotID {
		t.Fatalf("existing row changed: before=%+v after=%+v", before, after)
	}
	stored, found, err := st.SubagentLink(ctx, tenant, child)
	if err != nil || !found || stored.ParentSessionID != parent {
		t.Fatalf("link on existing row = %+v found=%v err=%v", stored, found, err)
	}
}
