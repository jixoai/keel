package superagentstore_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/pluginstore"
	"github.com/jixoai/keel/internal/pluginstore/conformance"
	"github.com/jixoai/keel/internal/store/storage"
	"github.com/jixoai/keel/internal/superagentplugin"
	"github.com/jixoai/keel/internal/superagentstore"
)

// openTestNamespace opens the superagent namespace in a temporary SQLite
// directory. The namespace owns its own file and ledger; the core store is not
// consulted for the domain tables.
func openTestNamespace(t *testing.T) pluginstorage.Namespace {
	t.Helper()
	ctx := context.Background()
	provider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: t.TempDir()},
		[]pluginstorage.Definition{superagentstore.Definition()})
	if err != nil {
		t.Fatalf("new superagent storage provider: %v", err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	ns, err := provider.Open(ctx, pluginstorage.NamespaceSuperagent)
	if err != nil {
		t.Fatalf("open superagent namespace: %v", err)
	}
	return ns
}

func openTestStore(t *testing.T) *superagentstore.Store {
	t.Helper()
	ns := openTestNamespace(t)
	domain, err := superagentstore.New(ns)
	if err != nil {
		t.Fatalf("new superagent store: %v", err)
	}
	return domain
}

// fakeNamespace exposes only a capability set and kind; every data operation
// would panic, which is the point: New must decide before any SQL runs.
type fakeNamespace struct {
	name pluginstorage.NamespaceName
	kind pluginstorage.Kind
	caps storage.Capabilities
	db   storage.DB
}

// fakeDB is a non-nil handle whose data operations panic; New must only inspect
// capabilities and identity, never run SQL.
type fakeDB struct{ storage.DB }

func (f fakeNamespace) Name() pluginstorage.NamespaceName {
	if f.name == "" {
		return pluginstorage.NamespaceSuperagent
	}
	return f.name
}
func (f fakeNamespace) Kind() pluginstorage.Kind { return f.kind }
func (f fakeNamespace) Identity() string         { return "fake" }
func (f fakeNamespace) DB() storage.DB {
	if f.db != nil {
		return f.db
	}
	return &fakeDB{}
}
func (f fakeNamespace) Capabilities() storage.Capabilities {
	return f.caps
}
func (f fakeNamespace) Migrate(context.Context) error { return nil }
func (f fakeNamespace) Close() error                  { return nil }

// TestNewRequiresACapableNamespace pins the fail-closed gates: SQLite is the
// only accepted kind, it truthfully reports no cross-process lease, and a
// namespace claiming one is refused before any lease is built.
func TestNewRequiresACapableNamespace(t *testing.T) {
	_, err := superagentstore.New(nil)
	if err == nil {
		t.Fatal("New(nil) accepted a nil namespace")
	}
	_, err = superagentstore.New(fakeNamespace{
		kind: "postgres",
		caps: storage.Capabilities{Durable: true, Migrations: true, CrossProcessLeases: true},
	})
	if !errors.Is(err, storage.ErrUnsupported) {
		t.Fatalf("New(postgres kind) = %v, want ErrUnsupported", err)
	}
	_, err = superagentstore.New(fakeNamespace{
		kind: pluginstorage.KindSQLite,
		caps: storage.Capabilities{Durable: true, Migrations: true, CrossProcessLeases: true},
	})
	if err == nil || !strings.Contains(err.Error(), "cross-process leases") {
		t.Fatalf("New(sqlite claiming leases) = %v, want a capability refusal", err)
	}
	_, err = superagentstore.New(fakeNamespace{
		kind: pluginstorage.KindSQLite,
		caps: storage.Capabilities{Durable: true, Migrations: true},
	})
	if err != nil {
		t.Fatalf("New(sqlite namespace) = %v, want a process-local lease", err)
	}
	_, err = superagentstore.New(fakeNamespace{
		name: pluginstorage.NamespaceBoard,
		kind: pluginstorage.KindSQLite,
		caps: storage.Capabilities{Durable: true, Migrations: true},
	})
	if err == nil || !strings.Contains(err.Error(), "not the superagent namespace") {
		t.Fatalf("New(board namespace) = %v, want a namespace-name refusal", err)
	}
	_, err = superagentstore.New(fakeNamespace{
		kind: "duckdb",
		caps: storage.Capabilities{Durable: true, Migrations: true, CrossProcessLeases: true},
	})
	if !errors.Is(err, storage.ErrUnsupported) {
		t.Fatalf("New(unknown kind) = %v, want ErrUnsupported", err)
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

func TestSuperagentDomainConformance(t *testing.T) {
	adapter := openTestStore(t)
	conformance.RunDomain(t, func(t *testing.T) pluginstore.DomainStore {
		return superagentplugin.DomainStore{Store: adapter}
	}, "superagent")
}
