//go:build sqlite

package store

// Supervisor event-JSON counters on the tenant file: the resume.attempt /
// supervision.escalated predicates run through json_extract, matching the
// PostgreSQL jsonb operators, and a malformed or missing field reads as the
// COALESCE default (not an error).

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSQLiteSupervisorEventCounters(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "supervision.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	// Nothing yet: every counter is zero and there is no last resume.
	if count, err := st.ResumeAttemptCount(ctx, tenant, session); err != nil || count != 0 {
		t.Fatalf("empty ResumeAttemptCount = %d err=%v", count, err)
	}
	if _, found, err := st.LastAutoResume(ctx, tenant, session); err != nil || found {
		t.Fatalf("empty LastAutoResume = found=%v err=%v", found, err)
	}

	// One counted automatic resume, one operator resume (not counted), one
	// escalation, and a malformed resume payload that must not error.
	appendEvent := func(kind string, payload any) int64 {
		t.Helper()
		seq, err := st.AppendEvent(ctx, tenant, session, kind, payload)
		if err != nil {
			t.Fatalf("append %s: %v", kind, err)
		}
		return seq
	}
	appendEvent("resume.attempt", map[string]any{"actor": "supervisor", "counted": true})
	time.Sleep(time.Millisecond)
	appendEvent("resume.attempt", map[string]any{"actor": "supervisor", "counted": true})
	appendEvent("resume.attempt", map[string]any{"actor": "operator", "counted": false})
	// A payload with no counted field at all: json_type returns NULL and the
	// COALESCE default must keep it out of the automatic count.

	appendEvent("resume.attempt", map[string]any{"actor": "supervisor"})
	appendEvent("supervision.escalated", map[string]any{"reason": "retry_exhausted"})

	if count, err := st.ResumeAttemptCount(ctx, tenant, session); err != nil || count != 4 {
		t.Fatalf("ResumeAttemptCount = %d err=%v, want 4", count, err)
	}
	if count, err := st.AutoResumeCount(ctx, tenant, session); err != nil || count != 2 {
		t.Fatalf("AutoResumeCount = %d err=%v, want 2", count, err)
	}
	if at, found, err := st.LastAutoResume(ctx, tenant, session); err != nil || !found || at.IsZero() {
		t.Fatalf("LastAutoResume = %v found=%v err=%v", at, found, err)
	}
	if count, err := st.EscalationCount(ctx, tenant, session); err != nil || count != 1 {
		t.Fatalf("EscalationCount = %d err=%v, want 1", count, err)
	}
	if count, err := st.EscalationsSince(ctx, tenant, session, time.Now().Add(-time.Minute)); err != nil || count != 1 {
		t.Fatalf("EscalationsSince(now) = %d err=%v, want 1", count, err)
	}
	if count, err := st.EscalationsSince(ctx, tenant, session, time.Now().Add(time.Hour)); err != nil || count != 0 {
		t.Fatalf("EscalationsSince(future) = %d err=%v, want 0", count, err)
	}

	// LatestSelection reads the newest selection fact and ignores a JSON null.
	appendEvent("user.message", map[string]any{
		"text": "hello", "selection": map[string]any{"provider": "alpha", "model": "m1"},
	})
	appendEvent("resume.attempt", map[string]any{
		"actor": "supervisor", "counted": true, "selection": nil,
	})
	selection, err := st.LatestSelection(ctx, tenant, session)
	if err != nil {
		t.Fatalf("LatestSelection: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(selection, &decoded); err != nil || decoded["provider"] != "alpha" {
		t.Fatalf("selection = %s (%v), want the newest non-null selection", selection, err)
	}

	// The counters are tenant-scoped and read an empty file as zero.
	if count, err := st.ResumeAttemptCount(ctx, tenant, uuid.New()); err != nil || count != 0 {
		t.Fatalf("other session = %d err=%v, want 0", count, err)
	}
	otherTenant := uuid.New()
	if err := st.CreateTenant(ctx, otherTenant, "supervision-other"); err != nil {
		t.Fatalf("create other tenant: %v", err)
	}
	if count, err := st.ResumeAttemptCount(ctx, otherTenant, session); err != nil || count != 0 {
		t.Fatalf("other tenant = %d err=%v, want 0", count, err)
	}
}
