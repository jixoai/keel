//go:build sqlite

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
				// The serve graph owns this seam. accepted-501 must name a 501
				// route; accepted-capability must name the capability bit and
				// must not pretend a 501 route exists.
				switch decision.Status {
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
			case SQLiteProbeClaimCommand:
				_, _, err := st.ClaimCommandInvocation(ctx, CommandInvocation{
					TenantID: tenant, SessionID: session, RequestID: "cap-command",
					Command: "compact", Source: "builtin", Actor: "test",
				}, time.Second)
				assertUnsupported(t, "ClaimCommandInvocation", err)
			case SQLiteProbeRecordSubagentLink:
				err := st.RecordSubagentLink(ctx, SubagentLinkRow{
					TenantID: tenant, SessionID: uuid.New(), ParentSessionID: session,
					ModeID: "worker", Depth: 1, MaxDepth: 1, MaxChildren: 1,
				})
				assertUnsupported(t, "RecordSubagentLink", err)
			case SQLiteProbeGetSessionInfo:
				_, err := st.GetSessionInfo(ctx, tenant, session)
				assertUnsupported(t, "GetSessionInfo", err)
			case SQLiteProbeResumeAttemptCount:
				_, err := st.ResumeAttemptCount(ctx, tenant, session)
				assertUnsupported(t, "ResumeAttemptCount", err)
			case SQLiteProbePruneCheckpoints:
				_, err := st.PruneCheckpoints(ctx, tenant, session, 1, time.Hour)
				assertUnsupported(t, "PruneCheckpoints", err)
			case SQLiteProbeAddRefTx:
				err := st.AddRefTx(ctx, nil, tenant, uuid.New(), session, 1)
				assertUnsupported(t, "AddRefTx", err)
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
