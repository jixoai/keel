//go:build sqlite

package store

import (
	"context"
	"errors"
	"path/filepath"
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
		case SQLiteSurfaceImplemented, SQLiteSurfaceAccepted501, SQLiteSurfaceNotApplicable:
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
				// The serve graph owns this seam: it stays nil on SQLite and
				// the HTTP route answers 501. cmd/keel's lite E2E test asserts
				// /v1/sessions/search = 501; here we pin the decision wording so
				// a silent "implemented" claim fails.
				if decision.Status != SQLiteSurfaceAccepted501 || !strings.Contains(decision.Reason, "501") {
					t.Fatalf("serve seam decision must stay accepted-501 with a 501 reason: %+v", decision)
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
