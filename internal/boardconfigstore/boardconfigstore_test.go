package boardconfigstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/boardconfigstore"
	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/store/storage"
)

func exerciseStore(t *testing.T, store *boardconfigstore.Store) {
	t.Helper()
	ctx := context.Background()
	tenant := uuid.New()
	other := uuid.New()
	record := boardconfigstore.SyncEntryRecord{
		TenantID: tenant, Key: "slack", Platform: "slack", Enabled: true,
		SecretRef:     map[string]string{"signingSecret": "SLACK_SIGNING"},
		Settings:      json.RawMessage(`{"botUserId":"U1"}`),
		Routes:        map[string]string{"C1": "support"},
		StartChannels: []string{"C1", "C2"},
	}
	created, err := store.Create(ctx, record)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Revision != 1 || !created.Enabled || created.SecretRef["signingSecret"] != "SLACK_SIGNING" {
		t.Fatalf("created = %+v", created)
	}
	if len(created.StartChannels) != 2 {
		t.Fatalf("start channels = %v", created.StartChannels)
	}
	if _, err := store.Create(ctx, record); !errors.Is(err, boardconfigstore.ErrSyncEntryExists) {
		t.Fatalf("duplicate create = %v", err)
	}
	got, found, err := store.Get(ctx, tenant, "slack")
	if err != nil || !found || got.Routes["C1"] != "support" || len(got.StartChannels) != 2 {
		t.Fatalf("get = %+v/%v/%v", got, found, err)
	}
	list, err := store.List(ctx, tenant)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v/%v", list, err)
	}
	foreign, err := store.List(ctx, other)
	if err != nil || len(foreign) != 0 {
		t.Fatalf("foreign list = %+v/%v", foreign, err)
	}
	if _, found, err := store.Get(ctx, other, "slack"); err != nil || found {
		t.Fatalf("foreign get = %v/%v", found, err)
	}

	next := got
	next.Settings = json.RawMessage(`{"botUserId":"U2"}`)
	next.Enabled = false
	updated, err := store.Update(ctx, next, 1)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Revision != 2 || updated.Enabled {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := store.Update(ctx, next, 1); !errors.Is(err, boardconfigstore.ErrSyncEntryConflict) {
		t.Fatalf("stale update = %v", err)
	}
	if _, err := store.Update(ctx, boardconfigstore.SyncEntryRecord{TenantID: tenant, Key: "missing"}, 1); !errors.Is(err, boardconfigstore.ErrSyncEntryMissing) {
		t.Fatalf("missing update = %v", err)
	}
	enabled, err := store.SetEnabled(ctx, tenant, "slack", true)
	if err != nil || !enabled.Enabled || enabled.Revision != 3 {
		t.Fatalf("enable = %+v/%v", enabled, err)
	}

	blob := uuid.New()
	key := "tenants/deadbeef/attachments/a1"
	blobRecord := boardconfigstore.BlobKey{Key: key, TenantID: tenant, BlobID: blob, ContentType: "text/plain", Size: 3}
	if err := store.PutBlobKey(ctx, blobRecord); err != nil {
		t.Fatalf("put blob: %v", err)
	}
	if err := store.PutBlobKey(ctx, blobRecord); err != nil {
		t.Fatalf("idempotent put blob: %v", err)
	}
	gotBlob, found, err := store.GetBlobKey(ctx, key)
	if err != nil || !found || gotBlob.BlobID != blob || gotBlob.Size != 3 {
		t.Fatalf("get blob = %+v/%v/%v", gotBlob, found, err)
	}
	referenced, err := store.BlobKeyReferenced(ctx, tenant, blob)
	if err != nil || !referenced {
		t.Fatalf("referenced = %v/%v", referenced, err)
	}
	otherBlob := blobRecord
	otherBlob.BlobID = uuid.New()
	if err := store.PutBlobKey(ctx, otherBlob); err == nil {
		t.Fatal("different blob under one key was accepted")
	}
	if deleted, found, err := store.DeleteBlobKey(ctx, key); err != nil || !found || deleted.Key != key {
		t.Fatalf("delete blob = %+v/%v/%v", deleted, found, err)
	}
	if _, found, err := store.GetBlobKey(ctx, key); err != nil || found {
		t.Fatalf("deleted blob get = %v/%v", found, err)
	}

	if deleted, err := store.Delete(ctx, tenant, "slack"); err != nil || !deleted {
		t.Fatalf("delete = %v/%v", deleted, err)
	}
	if _, found, err := store.Get(ctx, tenant, "slack"); err != nil || found {
		t.Fatalf("deleted get = %v/%v", found, err)
	}
}

func TestDefinitionOwnsOnlyBoardRows(t *testing.T) {
	def := boardconfigstore.Definition()
	if def.Name != pluginstorage.NamespaceBoard {
		t.Fatalf("definition name = %q", def.Name)
	}
	if !def.SharedSQLiteFile {
		t.Fatal("board definition must share the board adapter's SQLite file")
	}
	tenantTables := strings.Join(def.TenantTables, ",")
	if !strings.Contains(tenantTables, "board_tenant_sync_entries") ||
		!strings.Contains(tenantTables, "board_tenant_blob_keys") {
		t.Fatalf("tenant tables = %v", def.TenantTables)
	}
	if len(def.SQLiteMigrations) == 0 {
		t.Fatal("board definition has no SQLite migrations")
	}
}

func TestNewRequiresANamespace(t *testing.T) {
	if _, err := boardconfigstore.New(nil); err == nil {
		t.Fatal("New(nil) succeeded")
	}
}

type fakeNamespace struct{ name pluginstorage.NamespaceName }

func (f fakeNamespace) Name() pluginstorage.NamespaceName { return f.name }
func (f fakeNamespace) Kind() pluginstorage.Kind          { return pluginstorage.KindSQLite }
func (f fakeNamespace) Identity() string                  { return "fake" }
func (f fakeNamespace) DB() storage.DB                    { return nil }
func (f fakeNamespace) Capabilities() storage.Capabilities {
	return storage.Capabilities{Durable: true, Migrations: true}
}
func (f fakeNamespace) Migrate(context.Context) error { return nil }
func (f fakeNamespace) Close() error                  { return nil }

func TestNewRequiresTheBoardNamespace(t *testing.T) {
	if _, err := boardconfigstore.New(fakeNamespace{name: pluginstorage.NamespaceSuperagent}); err == nil ||
		!strings.Contains(err.Error(), "not the board namespace") {
		t.Fatalf("New(superagent namespace) = %v, want a namespace-name refusal", err)
	}
}
