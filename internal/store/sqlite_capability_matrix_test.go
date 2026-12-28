package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestSQLiteSurfaceDecisionTableIsWellFormed pins the shape of the decision
// table: every row has a status, a reason, the review date and a probe, and no
// surface is listed twice.
func TestSQLiteSurfaceDecisionTableIsWellFormed(t *testing.T) {
	seen := make(map[string]bool, len(SQLiteSurfaceDecisions))
	for _, decision := range SQLiteSurfaceDecisions {
		if decision.Surface == "" {
			t.Fatal("decision with an empty surface")
		}
		if seen[decision.Surface] {
			t.Fatalf("duplicate surface decision %q", decision.Surface)
		}
		seen[decision.Surface] = true
		switch decision.Status {
		case SQLiteSurfaceImplemented, SQLiteSurfaceAccepted501,
			SQLiteSurfaceAcceptedCapability, SQLiteSurfaceNotApplicable:
		default:
			t.Fatalf("%s has unknown status %q", decision.Surface, decision.Status)
		}
		if strings.TrimSpace(decision.Reason) == "" {
			t.Fatalf("%s has no reason", decision.Surface)
		}
		if decision.ReviewDate != SQLiteCapabilityReviewDate {
			t.Fatalf("%s review date = %q, want %q", decision.Surface, decision.ReviewDate, SQLiteCapabilityReviewDate)
		}
		if decision.Probe == "" {
			t.Fatalf("%s has no conformance probe", decision.Surface)
		}
	}
	// These surfaces were called out in review; keeping them in this list stops
	// a future edit from dropping both the code row and the docs row.
	for _, surface := range []string{
		"command execution",
		"trigger catch-up cursor",
		"ListenNotifications()",
	} {
		if !seen[surface] {
			t.Fatalf("required surface %q is missing from the decision table", surface)
		}
	}
	// The parity slice closed every product surface: nothing in the default
	// desktop flow may claim a request-time refusal any more. The only
	// remaining accepted-501 row is ListenNotifications, which has no product
	// route (SSE uses the cdc/queue watcher).
	for _, decision := range SQLiteSurfaceDecisions {
		if decision.Status != SQLiteSurfaceAccepted501 {
			continue
		}
		if decision.Surface != "ListenNotifications()" {
			t.Fatalf("%s still claims accepted-501 after the parity slice", decision.Surface)
		}
	}
}

// TestSQLiteSurfaceDecisionTableMatchesDocs pins the two decision tables
// together. The docs table is the operator-facing contract; a row that exists
// in only one place, or whose status/reason/review date drifted, is how a
// silent degradation gets re-introduced.
func TestSQLiteSurfaceDecisionTableMatchesDocs(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "SQLITE.md"))
	if err != nil {
		t.Fatalf("read docs/SQLITE.md: %v", err)
	}
	type docRow struct{ status, reason, review string }
	normalize := func(s string) string {
		s = strings.ReplaceAll(s, "`", "")
		return strings.Join(strings.Fields(s), " ")
	}
	docs := make(map[string]docRow)
	inSection := false
	rows := 0
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "### PostgreSQL-only surface decisions" {
			inSection = true
			continue
		}
		if !inSection {
			continue
		}
		if strings.HasPrefix(trimmed, "|") {
			cells := strings.Split(trimmed, "|")
			if len(cells) < 5 {
				continue
			}
			surface := strings.ReplaceAll(strings.TrimSpace(cells[1]), "`", "")
			if surface == "" || surface == "Surface" || strings.Contains(surface, "---") {
				continue
			}
			docs[surface] = docRow{
				status: normalize(cells[2]),
				reason: normalize(cells[3]),
				review: normalize(cells[4]),
			}
			rows++
			continue
		}
		if rows > 0 && trimmed != "" {
			break // past the table
		}
	}
	var missing, extra []string
	for _, decision := range SQLiteSurfaceDecisions {
		doc, ok := docs[decision.Surface]
		if !ok {
			missing = append(missing, decision.Surface)
			continue
		}
		if doc.status != string(decision.Status) {
			t.Errorf("%s status: docs=%q code=%q", decision.Surface, doc.status, decision.Status)
		}
		if doc.reason != normalize(decision.Reason) {
			t.Errorf("%s reason: docs=%q code=%q", decision.Surface, doc.reason, normalize(decision.Reason))
		}
		if doc.review != decision.ReviewDate {
			t.Errorf("%s review: docs=%q code=%q", decision.Surface, doc.review, decision.ReviewDate)
		}
	}
	code := make(map[string]bool, len(SQLiteSurfaceDecisions))
	for _, decision := range SQLiteSurfaceDecisions {
		code[decision.Surface] = true
	}
	for surface := range docs {
		if !code[surface] {
			extra = append(extra, surface)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("docs/code decision tables differ: docs-only=%v code-only=%v", extra, missing)
	}
	if len(docs) == 0 {
		t.Fatal("parsed no docs decision rows")
	}
}

// TestSQLiteSurfaceConformance asserts the observable result for every row of
// the decision table. A row that claims implemented must run; accepted-501 must
// return the typed refusal; not-applicable must report the capability false or
// refuse explicitly.
func TestSQLiteSurfaceConformance(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "capabilities.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	for _, decision := range SQLiteSurfaceDecisions {
		decision := decision
		t.Run(decision.Surface, func(t *testing.T) {
			switch decision.Probe {
			case SQLiteProbeServeSeam:
				// The serve graph owns this seam. An implemented row must have no
				// refusal language; accepted-501 must name a 501 route;
				// accepted-capability must name the capability bit and must not
				// pretend a 501 route exists.
				switch decision.Status {
				case SQLiteSurfaceImplemented:
					if strings.Contains(decision.Reason, "answers 501") ||
						strings.Contains(decision.Reason, "not_wired") ||
						strings.Contains(decision.Reason, "leaves CommandInvocationStore nil") {
						t.Fatalf("implemented serve seam still claims a refusal: %+v", decision)
					}
				case SQLiteSurfaceAccepted501:
					if !strings.Contains(decision.Reason, "501") && !strings.Contains(decision.Reason, "capabilities") {
						t.Fatalf("accepted-501 serve seam has no 501 reason: %+v", decision)
					}
				case SQLiteSurfaceAcceptedCapability:
					if !strings.Contains(decision.Reason, "triggers.catchup") &&
						!strings.Contains(decision.Reason, "capability") {
						t.Fatalf("accepted-capability seam has no capability reason: %+v", decision)
					}
					if strings.Contains(decision.Reason, "answers 501") {
						t.Fatalf("accepted-capability seam claims a 501 route: %+v", decision)
					}
				default:
					t.Fatalf("serve seam decision has unsupported status %q: %+v", decision.Status, decision)
				}
				if st.Backend() != BackendSQLite {
					t.Fatalf("backend = %q, want sqlite", st.Backend())
				}
			case SQLiteProbeTranscriptReads:
				if decision.Status != SQLiteSurfaceImplemented {
					t.Fatalf("transcript reads decision = %q without an implemented assertion", decision.Status)
				}
				// The store-level seam: the tenant event ledger is readable and a
				// page-shaped read returns. The full page semantics live in
				// internal/harnessapi/session_query_sqlite_test.go.
				if _, err := st.AppendEvent(ctx, tenant, session, "user.message",
					map[string]any{"text": "capability search text"}); err != nil {
					t.Fatalf("append searchable event: %v", err)
				}
				if err := st.TenantRead(ctx, tenant, func(q TenantQuerier) error {
					rows, err := q.Query(ctx,
						`SELECT e.session_id, e.seq, e.kind, e.created_at,
						        substr(CAST(json_extract(e.payload, '$.text') AS TEXT), 1, 4096)
						   FROM events e
						  WHERE e.tenant_id = ?1 AND e.session_id = ?2
						    AND e.kind IN ('user.message', 'assistant.message')
						    AND instr(lower(CAST(json_extract(e.payload, '$.text') AS TEXT)), lower(?3)) > 0
						  ORDER BY e.created_at DESC, e.session_id DESC, e.seq DESC
						  LIMIT ?4`,
						tenant.String(), session.String(), "capability", 3)
					if err != nil {
						return err
					}
					defer rows.Close()
					if !rows.Next() {
						t.Fatalf("bounded transcript page returned no row for a committed match")
					}
					var (
						rawSession string
						seq        int64
						kind       string
						at         int64
						text       string
					)
					return rows.Scan(&rawSession, &seq, &kind, &at, &text)
				}); err != nil {
					t.Fatalf("bounded transcript read = %v", err)
				}
			case SQLiteProbeClaimCommand:
				if decision.Status != SQLiteSurfaceImplemented {
					_, _, err := st.ClaimCommandInvocation(ctx, CommandInvocation{
						TenantID: tenant, SessionID: session, RequestID: "cap-command",
						Command: "compact", Source: "builtin", Actor: "test",
					}, time.Second)
					assertUnsupported(t, "ClaimCommandInvocation", err)
					return
				}
				claimed, owned, err := st.ClaimCommandInvocation(ctx, CommandInvocation{
					TenantID: tenant, SessionID: session, RequestID: "cap-command",
					Command: "compact", Source: "builtin", Actor: "test",
				}, time.Second)
				if err != nil || !owned || claimed.RequestID != "cap-command" {
					t.Fatalf("ClaimCommandInvocation = %+v owned=%v err=%v, want a real claim", claimed, owned, err)
				}
			case SQLiteProbeRecordSubagentLink:
				if decision.Status != SQLiteSurfaceImplemented {
					err := st.RecordSubagentLink(ctx, SubagentLinkRow{
						TenantID: tenant, SessionID: uuid.New(), ParentSessionID: session,
						ModeID: "worker", Depth: 1, MaxDepth: 1, MaxChildren: 1,
					})
					assertUnsupported(t, "RecordSubagentLink", err)
					return
				}
				child := uuid.New()
				if err := st.RecordSubagentLink(ctx, SubagentLinkRow{
					TenantID: tenant, SessionID: child, ParentSessionID: session,
					ModeID: "worker", Depth: 1, MaxDepth: 1, MaxChildren: 1,
				}); err != nil {
					t.Fatalf("RecordSubagentLink = %v, want a real write", err)
				}
				link, found, err := st.SubagentLink(ctx, tenant, child)
				if err != nil || !found || link.ParentSessionID != session {
					t.Fatalf("SubagentLink = %+v found=%v err=%v", link, found, err)
				}
			case SQLiteProbeGetSessionInfo:
				// The external-session projection and the session-info read are
				// one tenant sessions row: the probe asserts both, since the same
				// columns carry the marks and the collaboration facts.
				info, err := st.GetSessionInfo(ctx, tenant, session)
				if err != nil || info.State != "active" || info.TenantID != tenant {
					t.Fatalf("GetSessionInfo = %+v err=%v", info, err)
				}
				if _, err := st.GetSessionInfo(ctx, tenant, uuid.New()); !errors.Is(err, ErrNoSession) {
					t.Fatalf("GetSessionInfo missing session = %v, want ErrNoSession", err)
				}
				created, err := st.CreateExternalSession(ctx, tenant, uuid.New(),
					ExternalMarks{Backend: "dsh", Ref: "external-1"})
				if err != nil {
					t.Fatalf("CreateExternalSession = %v, want a real write", err)
				}
				if created.StateOwner != StateOwnerExternal || created.Ref != "external-1" {
					t.Fatalf("created external session = %+v", created)
				}
				read, found, err := st.GetExternalSession(ctx, tenant, created.SessionID)
				if err != nil || !found || read.Ref != "external-1" {
					t.Fatalf("GetExternalSession = %+v found=%v err=%v", read, found, err)
				}
			case SQLiteProbeResumeAttemptCount:
				if decision.Status != SQLiteSurfaceImplemented {
					_, err := st.ResumeAttemptCount(ctx, tenant, session)
					assertUnsupported(t, "ResumeAttemptCount", err)
					return
				}
				// A committed resume.attempt fact is counted, an operator fact is
				// excluded from the automatic counter, and the escalation counter
				// reads its own kind.
				if _, err := st.AppendEvent(ctx, tenant, session, "resume.attempt", map[string]any{
					"actor": "supervisor", "counted": true,
				}); err != nil {
					t.Fatalf("append supervisor resume: %v", err)
				}
				if _, err := st.AppendEvent(ctx, tenant, session, "resume.attempt", map[string]any{
					"actor": "operator", "counted": false,
				}); err != nil {
					t.Fatalf("append operator resume: %v", err)
				}
				if _, err := st.AppendEvent(ctx, tenant, session, "supervision.escalated", map[string]any{}); err != nil {
					t.Fatalf("append escalation: %v", err)
				}
				total, err := st.ResumeAttemptCount(ctx, tenant, session)
				if err != nil || total != 2 {
					t.Fatalf("ResumeAttemptCount = %d err=%v, want 2", total, err)
				}
				automatic, err := st.AutoResumeCount(ctx, tenant, session)
				if err != nil || automatic != 1 {
					t.Fatalf("AutoResumeCount = %d err=%v, want 1", automatic, err)
				}
				if _, found, err := st.LastAutoResume(ctx, tenant, session); err != nil || !found {
					t.Fatalf("LastAutoResume = found=%v err=%v", found, err)
				}
				if count, err := st.EscalationCount(ctx, tenant, session); err != nil || count != 1 {
					t.Fatalf("EscalationCount = %d err=%v, want 1", count, err)
				}
			case SQLiteProbePruneCheckpoints:
				if decision.Status != SQLiteSurfaceImplemented {
					_, err := st.PruneCheckpoints(ctx, tenant, session, 1, time.Hour)
					assertUnsupported(t, "PruneCheckpoints", err)
					return
				}
				// Two anchored projections: the count bound keeps the newest and
				// the events ledger is untouched by pruning.
				for _, rec := range []CheckpointRecord{
					{UptoSeq: 1, KeptFromSeq: 1, Summary: "first"},
					{UptoSeq: 2, KeptFromSeq: 1, Summary: "second"},
				} {
					if err := st.SaveCheckpoint(ctx, tenant, session, rec); err != nil {
						t.Fatalf("save checkpoint %d: %v", rec.UptoSeq, err)
					}
				}
				before, err := st.LoadEvents(ctx, tenant, session, 0, 1000)
				if err != nil {
					t.Fatalf("load events before prune: %v", err)
				}
				pruned, err := st.PruneCheckpoints(ctx, tenant, session, 1, 0)
				if err != nil || pruned != 1 {
					t.Fatalf("PruneCheckpoints = %d err=%v, want 1", pruned, err)
				}
				cp, found, err := st.LoadCheckpoint(ctx, tenant, session)
				if err != nil || !found || cp.UptoSeq != 2 {
					t.Fatalf("newest checkpoint after prune = %+v found=%v err=%v", cp, found, err)
				}
				after, err := st.LoadEvents(ctx, tenant, session, 0, 1000)
				if err != nil || len(after) != len(before) {
					t.Fatalf("prune changed the event ledger: %d -> %d (%v)", len(before), len(after), err)
				}
			case SQLiteProbeAddRefTx:
				if decision.Status != SQLiteSurfaceImplemented {
					err := st.AddRefTx(ctx, nil, tenant, uuid.New(), session, 1)
					assertUnsupported(t, "AddRefTx", err)
					return
				}
				// A nil transaction is still a typed refusal: the caller's
				// transaction is the contract, not an implicit one.
				if err := st.AddRefTx(ctx, nil, tenant, uuid.New(), session, 1); !errors.Is(err, ErrUnsupported) {
					t.Fatalf("AddRefTx nil tx = %v, want ErrUnsupported", err)
				}
				// The real savepoint path is exercised end to end by
				// TestSQLiteAddRefTxMatchesAddRef; here the assertion is that the
				// method routes to the caller's tenant transaction at all.
				blobID := uuid.New()
				sha := make([]byte, 32)
				for i, b := range []byte(blobID.String()) {
					sha[i%32] ^= b
				}
				if _, _, err := st.CreateBlob(ctx, tenant, blobID, sha, 4, "image/png", StorageLocalCAS); err != nil {
					t.Fatalf("create blob: %v", err)
				}
				if err := st.AppendChunk(ctx, tenant, blobID, 0, []byte("abcd")); err != nil {
					t.Fatalf("append chunk: %v", err)
				}
				if err := st.CompleteBlob(ctx, tenant, blobID, 4); err != nil {
					t.Fatalf("complete blob: %v", err)
				}
				if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
					return st.AddRefTx(ctx, tx.Tx, tenant, blobID, session, 1)
				}); err != nil {
					t.Fatalf("AddRefTx = %v, want a real savepoint ref", err)
				}
			case SQLiteProbeTriggerCursor:
				if decision.Status != SQLiteSurfaceImplemented {
					if _, _, err := st.LoadTriggerState(ctx, tenant, "cap.trigger"); !errors.Is(err, ErrUnsupported) {
						t.Fatalf("LoadTriggerState = %v, want ErrUnsupported", err)
					}
					return
				}
				// SQLite stores timestamps at microsecond precision, so the
				// fixture is truncated before the round trip. Comparing the
				// nanosecond wall clock would fail on a host whose clock has
				// sub-microsecond bits set, which is a fixture bug, not a
				// store regression.
				window := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
				if err := st.SaveTriggerState(ctx, TriggerState{
					TenantID: tenant, TriggerID: "cap.trigger",
					LastScheduledAt: window, LastFiredAt: window, LastStatus: "fired",
				}); err != nil {
					t.Fatalf("SaveTriggerState = %v, want a real write", err)
				}
				loaded, found, err := st.LoadTriggerState(ctx, tenant, "cap.trigger")
				if err != nil || !found || !loaded.LastScheduledAt.Equal(window) {
					t.Fatalf("LoadTriggerState = %+v found=%v err=%v (want LastScheduledAt=%s)", loaded, found, err, window)
				}
			case SQLiteProbeOperatorScoped:
				err := st.OperatorScoped(ctx, func(TenantTx) error { return nil })
				assertUnsupported(t, "OperatorScoped", err)
			case SQLiteProbeListenNotifications:
				err := st.ListenNotifications(ctx, "keel_events", func(string) {})
				assertUnsupported(t, "ListenNotifications", err)
			case SQLiteProbeCapabilities:
				caps := st.pool.Capabilities()
				if caps.RowLevelSecurity || caps.ListenNotify || caps.CrossProcessLeases {
					t.Fatalf("capabilities = %+v, want RLS/notify/leases false", caps)
				}
			case SQLiteProbeControlDB:
				db := st.ControlDB()
				if db == nil {
					t.Fatal("ControlDB() = nil")
				}
				var one int
				if err := db.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil || one != 1 {
					t.Fatalf("ControlDB query = %d, %v", one, err)
				}
			case SQLiteProbePoolForTest:
				if st.PoolForTest() != nil {
					t.Fatal("PoolForTest() must be nil for SQLite")
				}
			case SQLiteProbePoolStats:
				if st.PoolStats() != nil {
					t.Fatal("PoolStats() must be nil for SQLite")
				}
			default:
				t.Fatalf("unknown probe %q", decision.Probe)
			}
		})
	}
}

func assertUnsupported(t *testing.T, name string, err error) {
	t.Helper()
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("%s = %v, want ErrUnsupported", name, err)
	}
}
