// Package boardconfigstore owns the keel-side board rows that used to live in
// the host catalog: the tenant sync-entry document and the board attachment
// key translation. They now live in the board storage namespace, next to the
// board's own database, and are opened by the board mount — not by the core
// catalog.
//
// The board's task/channel log remains owned by github.com/jixoai/keel-board;
// this package never reads or migrates those tables. Its SQLite definition is
// marked shared because the board adapter already owns that file.
package boardconfigstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/store/storage"
)

// NamespaceSchema is the default PostgreSQL schema for the board namespace.
const NamespaceSchema = "keel_board"

// NamespaceSQLiteFile is the default SQLite file name; the board mount passes
// the board adapter's own path instead.
const NamespaceSQLiteFile = "board.db"

// The board SQLite adapter owns the shared file. These mirror keel-board's
// sqliteadapter/schema identity (application_id 0x6b65656c "keel" and the
// board_schema_migrations ledger).
const (
	BoardSQLiteApplicationID int64  = 0x6b65656c
	BoardSQLiteLedgerTable   string = "board_schema_migrations"
)

// ErrSyncEntryExists means a create named a key that already exists for the
// tenant. A create is never an implicit update.
var ErrSyncEntryExists = errors.New("boardconfigstore: sync entry already exists")

// ErrSyncEntryMissing means an update named a key the tenant does not have.
var ErrSyncEntryMissing = errors.New("boardconfigstore: sync entry not found")

// ErrSyncEntryConflict means an update's expected revision is stale.
var ErrSyncEntryConflict = errors.New("boardconfigstore: sync entry revision conflict")

// SyncEntryRecord is one tenant's configured platform connection. SecretRef
// values are tenant secret names, never values.
type SyncEntryRecord struct {
	TenantID      uuid.UUID
	Key           string
	Platform      string
	SecretRef     map[string]string
	Settings      json.RawMessage
	Routes        map[string]string
	StartChannels []string
	Enabled       bool
	Revision      int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// BlobKey is one board attachment key's translation to a keel blob.
type BlobKey struct {
	Key         string
	TenantID    uuid.UUID
	BlobID      uuid.UUID
	ContentType string
	Size        int64
}

// Store is the board namespace adapter.
type Store struct {
	db   storage.DB
	kind pluginstorage.Kind
}

// New builds the board config store over the board namespace handle.
func New(ns pluginstorage.Namespace) (*Store, error) {
	if ns == nil {
		return nil, errors.New("boardconfigstore: a storage namespace is required")
	}
	if ns.Name() != pluginstorage.NamespaceBoard {
		return nil, fmt.Errorf("boardconfigstore: namespace %q is not the board namespace", ns.Name())
	}
	caps := ns.Capabilities()
	if err := caps.Require(storage.Capabilities{Durable: true, Migrations: true}); err != nil {
		return nil, fmt.Errorf("boardconfigstore: %w", err)
	}
	switch ns.Kind() {
	case pluginstorage.KindPostgres, pluginstorage.KindSQLite:
	default:
		return nil, fmt.Errorf("%w: boardconfigstore: storage kind %q", storage.ErrUnsupported, ns.Kind())
	}
	raw := ns.DB()
	if raw == nil {
		return nil, errors.New("boardconfigstore: the storage namespace has no database handle")
	}
	return &Store{db: newDialectDB(raw, ns.Kind()), kind: ns.Kind()}, nil
}

// Definition declares the board namespace. The board namespace shares the
// board adapter's SQLite file but owns its ledger and tables.
func Definition() pluginstorage.Definition {
	return pluginstorage.Definition{
		Name:             pluginstorage.NamespaceBoard,
		PostgresSchema:   NamespaceSchema,
		SQLiteFile:       NamespaceSQLiteFile,
		SharedSQLiteFile: true,
		SharedOwner: &pluginstorage.SQLiteOwner{
			ApplicationID: BoardSQLiteApplicationID,
			LedgerTable:   BoardSQLiteLedgerTable,
		},
		PostgresMigrations: []pluginstorage.Migration{{Version: 1, Statements: boardPostgresV1}},
		SQLiteMigrations:   []pluginstorage.Migration{{Version: 1, Statements: boardSQLiteV1}},
		TenantTables:       []string{"board_tenant_sync_entries", "board_tenant_blob_keys"},
	}
}

const syncEntryColumns = `tenant_id, key, platform, secret_ref, settings, routes,
	start_channels, enabled, revision, created_at, updated_at`

// List returns a tenant's entries in key order.
func (s *Store) List(ctx context.Context, tenantID uuid.UUID) ([]SyncEntryRecord, error) {
	rows, err := s.db.Query(ctx,
		`SELECT `+syncEntryColumns+` FROM board_tenant_sync_entries
		 WHERE tenant_id = $1 ORDER BY key`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("boardconfigstore: list sync entries: %w", err)
	}
	defer rows.Close()
	out := make([]SyncEntryRecord, 0, 8)
	for rows.Next() {
		record, err := s.scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, rows.Err()
}

// Get reads one entry. found=false is a missing key.
func (s *Store) Get(ctx context.Context, tenantID uuid.UUID, key string) (SyncEntryRecord, bool, error) {
	record, err := s.scanEntry(s.db.QueryRow(ctx,
		`SELECT `+syncEntryColumns+` FROM board_tenant_sync_entries
		 WHERE tenant_id = $1 AND key = $2`, tenantID, key))
	if errors.Is(err, storage.ErrNotFound) {
		return SyncEntryRecord{}, false, nil
	}
	if err != nil {
		return SyncEntryRecord{}, false, err
	}
	return record, true, nil
}

// Create inserts a new entry with revision 1. An existing key is
// ErrSyncEntryExists.
func (s *Store) Create(ctx context.Context, record SyncEntryRecord) (SyncEntryRecord, error) {
	secretRef, settings, routes, channels, err := marshalEntry(record, s.kind)
	if err != nil {
		return SyncEntryRecord{}, err
	}
	created, err := s.scanEntry(s.db.QueryRow(ctx,
		`INSERT INTO board_tenant_sync_entries
		 (tenant_id, key, platform, secret_ref, settings, routes, start_channels, enabled)
		 VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6::jsonb, $7, $8)
		 ON CONFLICT (tenant_id, key) DO NOTHING
		 RETURNING `+syncEntryColumns,
		record.TenantID, record.Key, record.Platform, secretRef, settings, routes, channels, record.Enabled))
	if errors.Is(err, storage.ErrNotFound) {
		return SyncEntryRecord{}, ErrSyncEntryExists
	}
	if err != nil {
		return SyncEntryRecord{}, err
	}
	return created, nil
}

// Update replaces the mutable fields when the revision still matches.
func (s *Store) Update(ctx context.Context, record SyncEntryRecord, expectedRevision int64) (SyncEntryRecord, error) {
	secretRef, settings, routes, channels, err := marshalEntry(record, s.kind)
	if err != nil {
		return SyncEntryRecord{}, err
	}
	updated, err := s.scanEntry(s.db.QueryRow(ctx,
		`UPDATE board_tenant_sync_entries
		    SET platform = $3, secret_ref = $4::jsonb, settings = $5::jsonb,
		        routes = $6::jsonb, start_channels = $7, enabled = $8,
		        revision = revision + 1, updated_at = now()
		  WHERE tenant_id = $1 AND key = $2 AND revision = $9
		 RETURNING `+syncEntryColumns,
		record.TenantID, record.Key, record.Platform, secretRef, settings, routes,
		channels, record.Enabled, expectedRevision))
	if errors.Is(err, storage.ErrNotFound) {
		var exists bool
		if err := s.db.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM board_tenant_sync_entries WHERE tenant_id = $1 AND key = $2)`,
			record.TenantID, record.Key).Scan(&exists); err != nil {
			return SyncEntryRecord{}, fmt.Errorf("boardconfigstore: sync entry exists: %w", err)
		}
		if !exists {
			return SyncEntryRecord{}, ErrSyncEntryMissing
		}
		return SyncEntryRecord{}, ErrSyncEntryConflict
	}
	if err != nil {
		return SyncEntryRecord{}, err
	}
	return updated, nil
}

// Delete removes one configuration row. A missing row is not an error.
func (s *Store) Delete(ctx context.Context, tenantID uuid.UUID, key string) (bool, error) {
	tag, err := s.db.Exec(ctx,
		`DELETE FROM board_tenant_sync_entries WHERE tenant_id = $1 AND key = $2`, tenantID, key)
	if err != nil {
		return false, fmt.Errorf("boardconfigstore: delete sync entry: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// SetEnabled flips only the enabled flag.
func (s *Store) SetEnabled(ctx context.Context, tenantID uuid.UUID, key string, enabled bool) (SyncEntryRecord, error) {
	record, err := s.scanEntry(s.db.QueryRow(ctx,
		`UPDATE board_tenant_sync_entries
		    SET enabled = $3, revision = revision + 1, updated_at = now()
		  WHERE tenant_id = $1 AND key = $2
		 RETURNING `+syncEntryColumns, tenantID, key, enabled))
	if errors.Is(err, storage.ErrNotFound) {
		return SyncEntryRecord{}, ErrSyncEntryMissing
	}
	if err != nil {
		return SyncEntryRecord{}, err
	}
	return record, nil
}

func marshalEntry(record SyncEntryRecord, kind pluginstorage.Kind) ([]byte, []byte, []byte, any, error) {
	secretRef, err := json.Marshal(nonNilStringMap(record.SecretRef))
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("boardconfigstore: encode secret ref: %w", err)
	}
	settings := record.Settings
	if len(settings) == 0 {
		settings = json.RawMessage("{}")
	}
	if !json.Valid(settings) {
		return nil, nil, nil, nil, errors.New("boardconfigstore: settings is not valid JSON")
	}
	routes, err := json.Marshal(nonNilStringMap(record.Routes))
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("boardconfigstore: encode routes: %w", err)
	}
	channels := record.StartChannels
	if channels == nil {
		channels = []string{}
	}
	if kind == pluginstorage.KindSQLite {
		encoded, err := json.Marshal(channels)
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("boardconfigstore: encode start channels: %w", err)
		}
		return secretRef, settings, routes, string(encoded), nil
	}
	return secretRef, settings, routes, channels, nil
}

func (s *Store) scanEntry(row storage.Row) (SyncEntryRecord, error) {
	var (
		record    SyncEntryRecord
		secretRef []byte
		settings  []byte
		routes    []byte
	)
	if s.kind == pluginstorage.KindSQLite {
		var channels string
		if err := row.Scan(&record.TenantID, &record.Key, &record.Platform, &secretRef,
			&settings, &routes, &channels, &record.Enabled, &record.Revision,
			&record.CreatedAt, &record.UpdatedAt); err != nil {
			return SyncEntryRecord{}, err
		}
		if strings.TrimSpace(channels) != "" {
			if err := json.Unmarshal([]byte(channels), &record.StartChannels); err != nil {
				return SyncEntryRecord{}, fmt.Errorf("boardconfigstore: decode start channels: %w", err)
			}
		}
	} else {
		if err := row.Scan(&record.TenantID, &record.Key, &record.Platform, &secretRef,
			&settings, &routes, &record.StartChannels, &record.Enabled, &record.Revision,
			&record.CreatedAt, &record.UpdatedAt); err != nil {
			return SyncEntryRecord{}, err
		}
	}
	if len(secretRef) > 0 {
		if err := json.Unmarshal(secretRef, &record.SecretRef); err != nil {
			return SyncEntryRecord{}, fmt.Errorf("boardconfigstore: decode secret ref: %w", err)
		}
	}
	if len(settings) > 0 {
		record.Settings = json.RawMessage(settings)
	}
	if len(routes) > 0 {
		if err := json.Unmarshal(routes, &record.Routes); err != nil {
			return SyncEntryRecord{}, fmt.Errorf("boardconfigstore: decode routes: %w", err)
		}
	}
	if record.SecretRef == nil {
		record.SecretRef = map[string]string{}
	}
	if record.Routes == nil {
		record.Routes = map[string]string{}
	}
	if record.StartChannels == nil {
		record.StartChannels = []string{}
	}
	return record, nil
}

// PutBlobKey records key -> (tenant, blob). The board never overwrites a key;
// a retry naming the same blob is idempotent.
func (s *Store) PutBlobKey(ctx context.Context, record BlobKey) error {
	tag, err := s.db.Exec(ctx,
		`INSERT INTO board_tenant_blob_keys (key, tenant_id, blob_id, content_type, size)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (key) DO NOTHING`,
		record.Key, record.TenantID, record.BlobID, record.ContentType, record.Size)
	if err != nil {
		return fmt.Errorf("boardconfigstore: put blob key: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	existing, found, err := s.GetBlobKey(ctx, record.Key)
	if err != nil {
		return err
	}
	if !found {
		return errors.New("boardconfigstore: blob key disappeared during insert")
	}
	if existing.BlobID != record.BlobID || existing.TenantID != record.TenantID {
		return errors.New("boardconfigstore: blob key is already bound to another object")
	}
	return nil
}

// GetBlobKey reads one translation row.
func (s *Store) GetBlobKey(ctx context.Context, key string) (BlobKey, bool, error) {
	var record BlobKey
	err := s.db.QueryRow(ctx,
		`SELECT key, tenant_id, blob_id, content_type, size
		   FROM board_tenant_blob_keys WHERE key = $1`, key).
		Scan(&record.Key, &record.TenantID, &record.BlobID, &record.ContentType, &record.Size)
	if errors.Is(err, storage.ErrNotFound) {
		return BlobKey{}, false, nil
	}
	if err != nil {
		return BlobKey{}, false, fmt.Errorf("boardconfigstore: get blob key: %w", err)
	}
	return record, true, nil
}

// DeleteBlobKey removes one translation row and reports whether it existed.
func (s *Store) DeleteBlobKey(ctx context.Context, key string) (BlobKey, bool, error) {
	var record BlobKey
	err := s.db.QueryRow(ctx,
		`DELETE FROM board_tenant_blob_keys WHERE key = $1
		 RETURNING key, tenant_id, blob_id, content_type, size`, key).
		Scan(&record.Key, &record.TenantID, &record.BlobID, &record.ContentType, &record.Size)
	if errors.Is(err, storage.ErrNotFound) {
		return BlobKey{}, false, nil
	}
	if err != nil {
		return BlobKey{}, false, fmt.Errorf("boardconfigstore: delete blob key: %w", err)
	}
	return record, true, nil
}

// BlobKeyReferenced reports whether another board key still names the blob.
func (s *Store) BlobKeyReferenced(ctx context.Context, tenantID, blobID uuid.UUID) (bool, error) {
	var exists bool
	err := s.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM board_tenant_blob_keys WHERE tenant_id = $1 AND blob_id = $2)`,
		tenantID, blobID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("boardconfigstore: blob key reference: %w", err)
	}
	return exists, nil
}

func nonNilStringMap(value map[string]string) map[string]string {
	if value == nil {
		return map[string]string{}
	}
	return value
}

var boardPostgresV1 = []string{
	`CREATE TABLE IF NOT EXISTS board_tenant_sync_entries (
    tenant_id      uuid NOT NULL,
    key            text NOT NULL,
    platform       text NOT NULL,
    secret_ref     jsonb NOT NULL DEFAULT '{}'::jsonb,
    settings       jsonb NOT NULL DEFAULT '{}'::jsonb,
    routes         jsonb NOT NULL DEFAULT '{}'::jsonb,
    start_channels text[] NOT NULL DEFAULT '{}'::text[],
    enabled        boolean NOT NULL DEFAULT false,
    revision       bigint NOT NULL DEFAULT 1,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, key)
)`,
	`CREATE TABLE IF NOT EXISTS board_tenant_blob_keys (
    key          text PRIMARY KEY,
    tenant_id    uuid NOT NULL,
    blob_id      uuid NOT NULL,
    content_type text NOT NULL DEFAULT '',
    size         bigint NOT NULL DEFAULT 0,
    created_at   timestamptz NOT NULL DEFAULT now()
)`,
	`CREATE INDEX IF NOT EXISTS board_tenant_blob_keys_tenant
    ON board_tenant_blob_keys (tenant_id, blob_id)`,
}

var boardSQLiteV1 = []string{
	`CREATE TABLE IF NOT EXISTS board_tenant_sync_entries (
    tenant_id      TEXT NOT NULL,
    key            TEXT NOT NULL,
    platform       TEXT NOT NULL,
    secret_ref     TEXT NOT NULL DEFAULT '{}',
    settings       TEXT NOT NULL DEFAULT '{}',
    routes         TEXT NOT NULL DEFAULT '{}',
    start_channels TEXT NOT NULL DEFAULT '[]',
    enabled        INTEGER NOT NULL DEFAULT 0,
    revision       INTEGER NOT NULL DEFAULT 1,
    created_at     TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at     TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, key)
)`,
	`CREATE TABLE IF NOT EXISTS board_tenant_blob_keys (
    key          TEXT PRIMARY KEY,
    tenant_id    TEXT NOT NULL,
    blob_id      TEXT NOT NULL,
    content_type TEXT NOT NULL DEFAULT '',
    size         INTEGER NOT NULL DEFAULT 0,
    created_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
)`,
	`CREATE INDEX IF NOT EXISTS board_tenant_blob_keys_tenant
    ON board_tenant_blob_keys (tenant_id, blob_id)`,
}
