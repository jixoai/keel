package superagentstore_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginstore"
	"github.com/jixoai/keel/internal/pluginstore/conformance"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
	"github.com/jixoai/keel/internal/superagentplugin"
	"github.com/jixoai/keel/internal/superagentstore"
)

func openTestKeelStore(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{DSN: dsn, MaxConns: 4, MinConns: 1})
	if err != nil {
		t.Fatalf("open keel store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func openTestStore(t *testing.T) *superagentstore.Store {
	t.Helper()
	domain, err := superagentstore.New(openTestKeelStore(t).ControlDB())
	if err != nil {
		t.Fatalf("new superagent store: %v", err)
	}
	return domain
}

// capabilityDB exposes only a capability set; every data operation would panic,
// which is the point: New must refuse before any SQL runs.
type capabilityDB struct{ storage.DB }

func (capabilityDB) Capabilities() storage.Capabilities {
	return storage.Capabilities{Durable: true, Migrations: true}
}

// TestNewRequiresCrossProcessLeases pins the fail-closed gate: a handle that
// does not declare cross-process leases is refused with storage.ErrUnsupported
// instead of running the writer-lease SQL against it. SQLite is not a superagent
// domain backend in this slice.
func TestNewRequiresCrossProcessLeases(t *testing.T) {
	_, err := superagentstore.New(capabilityDB{})
	if !errors.Is(err, storage.ErrUnsupported) {
		t.Fatalf("New(no lease capability) = %v, want ErrUnsupported", err)
	}
	if !strings.Contains(err.Error(), "cross_process_leases") {
		t.Fatalf("New error = %v, want the missing capability named", err)
	}
}

func TestBoardLinksTenantIsolationAndIdempotency(t *testing.T) {
	adapter := openTestStore(t)
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()
	linkA, err := adapter.PutBoardLink(ctx, superagentstore.BoardLink{
		TenantID: tenantA, Source: "superagent", SourceID: "ticket-a", Kind: superagentstore.BoardLinkTicket, BoardTaskID: 7,
	})
	if err != nil {
		t.Fatalf("put A: %v", err)
	}
	if linkA.BoardTaskID != 7 {
		t.Fatalf("task = %d", linkA.BoardTaskID)
	}
	again, err := adapter.PutBoardLink(ctx, superagentstore.BoardLink{
		TenantID: tenantA, Source: "superagent", SourceID: "ticket-a", Kind: superagentstore.BoardLinkTicket, BoardTaskID: 7,
	})
	if err != nil || again.BoardTaskID != 7 {
		t.Fatalf("repeat put = %+v err=%v", again, err)
	}
	if _, err := adapter.PutBoardLink(ctx, superagentstore.BoardLink{
		TenantID: tenantA, Source: "superagent", SourceID: "ticket-a", Kind: superagentstore.BoardLinkTicket, BoardTaskID: 8,
	}); err == nil {
		t.Fatal("a second task for one source key was accepted")
	}
	// One board task may map to only one ticket. A second source id naming the
	// same task is the import loop's self-collision (the writer projected the
	// task); the adapter must return the winner's link, not fail the pass.
	if existing, err := adapter.PutBoardLink(ctx, superagentstore.BoardLink{
		TenantID: tenantA, Source: "superagent", SourceID: "ticket-b", Kind: superagentstore.BoardLinkTicket, BoardTaskID: 7,
	}); err != nil || existing.SourceID != "ticket-a" || existing.BoardTaskID != 7 {
		t.Fatalf("board task conflict = %+v err=%v, want the existing ticket-a link", existing, err)
	}
	if _, err := adapter.PutBoardLink(ctx, superagentstore.BoardLink{
		TenantID: tenantB, Source: "superagent", SourceID: "ticket-a", Kind: superagentstore.BoardLinkTicket, BoardTaskID: 7,
	}); err != nil {
		t.Fatalf("put B: %v", err)
	}
	if _, found, err := adapter.GetBoardLink(ctx, tenantA, "superagent", "ticket-b", superagentstore.BoardLinkTicket); err != nil || found {
		t.Fatalf("missing link found=%v err=%v", found, err)
	}
	if err := adapter.SetBoardLinkClaimEpoch(ctx, tenantA, "superagent", "ticket-a", superagentstore.BoardLinkTicket, 4); err != nil {
		t.Fatalf("set epoch: %v", err)
	}
	updated, _, err := adapter.GetBoardLink(ctx, tenantA, "superagent", "ticket-a", superagentstore.BoardLinkTicket)
	if err != nil || updated.ClaimEpoch != 4 {
		t.Fatalf("epoch = %d err=%v", updated.ClaimEpoch, err)
	}
	if err := adapter.SetBoardLinkClaimEpoch(ctx, tenantB, "superagent", "missing", superagentstore.BoardLinkTicket, 1); !errors.Is(err, superagentstore.ErrNotFound) {
		t.Fatalf("missing epoch update = %v, want ErrNotFound", err)
	}
}

func TestBoardLinksRLSIsForced(t *testing.T) {
	// The RLS catalog check reads PostgreSQL system catalogs, not the domain
	// store, so it uses the test's raw pool (test-only; the adapter API has no
	// Pool method).
	st := openTestKeelStore(t)
	ctx := context.Background()
	var enabled, forced bool
	if err := st.Pool().QueryRow(ctx, `
		SELECT relrowsecurity, relforcerowsecurity
		  FROM pg_class
		 WHERE relname = 'superagent_board_links' AND relnamespace = current_schema()::regnamespace`).
		Scan(&enabled, &forced); err != nil {
		t.Fatalf("read superagent_board_links rls flags: %v", err)
	}
	if !enabled || !forced {
		t.Fatalf("superagent_board_links rls enabled=%v forced=%v", enabled, forced)
	}
	var policies int
	if err := st.Pool().QueryRow(ctx, `
		SELECT count(*) FROM pg_policies
		 WHERE schemaname = current_schema() AND tablename = 'superagent_board_links' AND policyname = 'tenant_isolation'`).
		Scan(&policies); err != nil {
		t.Fatalf("read superagent_board_links policy: %v", err)
	}
	if policies != 1 {
		t.Fatalf("superagent_board_links tenant_isolation policies = %d, want 1", policies)
	}
}

func TestSuperagentDomainConformance(t *testing.T) {
	adapter := openTestStore(t)
	conformance.RunDomain(t, func(t *testing.T) pluginstore.DomainStore {
		return superagentplugin.DomainStore{Store: adapter}
	}, "superagent")
}
