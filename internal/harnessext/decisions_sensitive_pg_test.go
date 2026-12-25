package harnessext_test

// PostgreSQL parity for the decision sensitivity marker (issue #307). Skips
// without KEEL_TEST_DSN; the point is the durable task-document round-trip on
// the production store and the default-false rule.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
)

func TestPGDecisionSensitiveSurvivesRestart(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	first := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	secret, _, err := first.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "pg-sensitive",
		Prompt: "API key?", AllowFreeText: true, Sensitive: true, Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	plain, _, err := first.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "pg-plain",
		Prompt: "Note?", AllowFreeText: true, Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	first.Close()

	restarted := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	defer restarted.Close()
	reloadedSecret, found := restarted.Get(ctx, tenant, session, uuid.MustParse(secret.DecisionID))
	if !found || !reloadedSecret.Sensitive || !reloadedSecret.AllowFreeText {
		t.Fatalf("restart lost the sensitive marker: %+v found=%v", reloadedSecret, found)
	}
	reloadedPlain, found := restarted.Get(ctx, tenant, session, uuid.MustParse(plain.DecisionID))
	if !found || reloadedPlain.Sensitive {
		t.Fatalf("the default row became sensitive: %+v found=%v", reloadedPlain, found)
	}
}
