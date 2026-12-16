// Blob store, byte-usage ledger and blob lifecycle on SQLite.
//
// The three blob tables live in the owning tenant's file, so a reference and
// the counter derived from it are one transaction with the blob metadata they
// name. PostgreSQL's CTE admission (same tenant, complete, one row per event
// seq) is preserved statement-for-statement: the INSERT ... SELECT only sees
// complete blobs of the same tenant, and the conflict target makes a replayed
// event a no-op. SQLite serializes writers with BEGIN IMMEDIATE, so the read of
// the blob row and the counter update cannot interleave.
//
// CASBlobExists, PendingThumbnails and ReleaseExpired are operator paths in the
// PostgreSQL API: their SQL has no tenant predicate because one PostgreSQL
// table holds every tenant. The multi-file layout turns them into explicit
// scans over the control catalog's initialized tenant files (one file at a
// time, every per-file query still tenant-scoped). They never open a
// cross-file transaction. ReleaseExpired re-verifies each candidate inside
// that tenant's write transaction, so a candidate read is only a hint.
//
// Everything else here (AddRefTx inside a caller transaction) stays
// ErrUnsupported in SQLite mode: the store's generic Tx surface is not the
// tenant handle, and the PostgreSQL savepoint exists only to absorb the
// FK/KEY SHARE race. The kernel's same-transaction reference path does not use
// this verb on SQLite: kernel.SQLiteStore runs the admission INSERT and the
// counter update inside its own tenant transaction (internal/kernel/sqlite.go),
// where the writer lock already excludes the sweeper. AddRef records a
// reference in its own BEGIN IMMEDIATE tenant transaction.

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

// sqliteImageMimePredicate is PostgreSQL's
// lower(split_part(mime, ';', 1)) IN (...) without split_part. The appended
// ';' gives the no-parameter form the same first-field result.
const sqliteImageMimePredicate = `lower(substr(mime, 1, instr(mime || ';', ';') - 1)) IN ('image/jpeg', 'image/png', 'image/gif')`

const sqliteBlobMetaColumns = `b.tenant_id, b.blob_id, b.sha256, b.size, b.mime, b.storage_kind, b.lane_class,
	b.complete, b.ref_count, b.created_at, b.expires_at, b.thumb_status, b.thumb_blob_id,
	COALESCE((SELECT MAX(c.seq) + 1 FROM blob_chunks c
	          WHERE c.tenant_id = b.tenant_id AND c.blob_id = b.blob_id), 0)`

func scanSQLiteBlobMeta(row storage.Row) (BlobMeta, error) {
	var (
		meta                   BlobMeta
		rawTenant, rawBlob     string
		sha                    []byte
		size                   int64
		storageKind, laneClass int64
		complete, refCount     int64
		createdAt              int64
		expiresAt              sql.NullInt64
		thumbStatus            string
		thumbBlobID            sql.NullString
		chunks                 int64
	)
	if err := row.Scan(&rawTenant, &rawBlob, &sha, &size, &meta.Mime, &storageKind, &laneClass,
		&complete, &refCount, &createdAt, &expiresAt, &thumbStatus, &thumbBlobID, &chunks); err != nil {
		return BlobMeta{}, err
	}
	tenantID, err := uuid.Parse(rawTenant)
	if err != nil {
		return BlobMeta{}, err
	}
	blobID, err := uuid.Parse(rawBlob)
	if err != nil {
		return BlobMeta{}, err
	}
	meta.TenantID = tenantID
	meta.BlobID = blobID
	meta.SHA256 = sha
	meta.Size = size
	meta.Storage = int16(storageKind)
	meta.Lane = int16(laneClass)
	meta.Complete = complete != 0
	meta.RefCount = int32(refCount)
	meta.Chunks = int32(chunks)
	meta.CreatedAt = microTime(createdAt)
	if expiresAt.Valid {
		expires := microTime(expiresAt.Int64)
		meta.ExpiresAt = &expires
	}
	meta.ThumbStatus = thumbStatus
	if thumbBlobID.Valid && thumbBlobID.String != "" {
		parsed, err := uuid.Parse(thumbBlobID.String)
		if err != nil {
			return BlobMeta{}, err
		}
		meta.ThumbBlobID = &parsed
	}
	return meta, nil
}

func (b *sqliteBackend) createBlob(ctx context.Context, tenantID, blobID uuid.UUID, sum []byte, size int64, mime string, storageKind int16) (uuid.UUID, bool, error) {
	lane := LaneSmall
	if size >= 1<<20 {
		lane = LaneLarge
	}
	var (
		deduped  bool
		existing uuid.UUID
	)
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`INSERT INTO blobs (tenant_id, blob_id, sha256, size, mime, storage_kind, lane_class, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)
			 ON CONFLICT (tenant_id, sha256) DO NOTHING`,
			tenantID.String(), blobID.String(), sum, size, mime, storageKind, lane, microsNow())
		if err != nil {
			return fmt.Errorf("store: create blob: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
		var raw string
		if err := db.QueryRow(ctx,
			`SELECT blob_id FROM blobs WHERE tenant_id = ?1 AND sha256 = ?2`,
			tenantID.String(), sum).Scan(&raw); err != nil {
			return fmt.Errorf("store: read dedupe blob: %w", err)
		}
		parsed, err := uuid.Parse(raw)
		if err != nil {
			return fmt.Errorf("store: read dedupe blob: %w", err)
		}
		deduped = true
		existing = parsed
		return nil
	})
	if err != nil {
		return uuid.Nil, false, err
	}
	if deduped {
		return existing, true, nil
	}
	return blobID, false, nil
}

func (b *sqliteBackend) appendChunk(ctx context.Context, tenantID, blobID uuid.UUID, seq int32, data []byte) error {
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		if _, err := db.Exec(ctx,
			`INSERT INTO blob_chunks (tenant_id, blob_id, seq, bytes)
			 VALUES (?1, ?2, ?3, ?4)
			 ON CONFLICT (tenant_id, blob_id, seq) DO NOTHING`,
			tenantID.String(), blobID.String(), seq, data); err != nil {
			return fmt.Errorf("store: append chunk %d: %w", seq, err)
		}
		return nil
	})
}

func (b *sqliteBackend) completeBlob(ctx context.Context, tenantID, blobID uuid.UUID, chunks int32) error {
	return b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var (
			size int64
			mime string
		)
		err := tx.QueryRow(ctx,
			`UPDATE blobs SET complete = 1
			  WHERE tenant_id = ?1 AND blob_id = ?2
			  RETURNING size, mime`, tenantID.String(), blobID.String()).Scan(&size, &mime)
		if errors.Is(err, ErrNotFound) {
			return fmt.Errorf("store: complete blob: %w", ErrNoBlob)
		}
		if err != nil {
			return fmt.Errorf("store: complete blob: %w", err)
		}
		// The dedupe key is the blob id, exactly like PostgreSQL: a retried
		// completion records nothing new and a content-deduped upload counts once.
		if _, err := tx.Exec(ctx,
			`INSERT INTO tenant_usage (tenant_id, kind, quantity, source, blob_id, dedupe_key, recorded_at)
			 VALUES (?1, 'storage_bytes', ?2, 'upload', ?3, ?4, ?5)
			 ON CONFLICT (tenant_id, kind, dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`,
			tenantID.String(), size, blobID.String(), blobID.String(), microsNow()); err != nil {
			return fmt.Errorf("store: record storage usage: %w", err)
		}
		if strings.HasPrefix(mime, "image/") {
			if _, err := tx.Exec(ctx,
				`INSERT INTO tenant_usage (tenant_id, kind, quantity, source, blob_id, dedupe_key, recorded_at)
				 VALUES (?1, 'image_bytes', ?2, 'upload', ?3, ?4, ?5)
				 ON CONFLICT (tenant_id, kind, dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`,
				tenantID.String(), size, blobID.String(), blobID.String(), microsNow()); err != nil {
				return fmt.Errorf("store: record image usage: %w", err)
			}
		}
		return nil
	})
}

func (b *sqliteBackend) abortIncompleteBlob(ctx context.Context, tenantID, blobID uuid.UUID) (AbortedBlob, bool, error) {
	var out AbortedBlob
	removed := false
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var (
			sha  []byte
			kind int64
		)
		err := tx.QueryRow(ctx,
			`SELECT sha256, storage_kind FROM blobs
			 WHERE tenant_id = ?1 AND blob_id = ?2 AND complete = 0 AND ref_count = 0`,
			tenantID.String(), blobID.String()).Scan(&sha, &kind)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: abort blob: select: %w", err)
		}
		for _, statement := range []string{
			`DELETE FROM blob_refs WHERE tenant_id = ?1 AND blob_id = ?2`,
			`DELETE FROM blob_chunks WHERE tenant_id = ?1 AND blob_id = ?2`,
			`DELETE FROM blobs WHERE tenant_id = ?1 AND blob_id = ?2 AND complete = 0 AND ref_count = 0`,
		} {
			if _, err := tx.Exec(ctx, statement, tenantID.String(), blobID.String()); err != nil {
				return fmt.Errorf("store: abort blob: delete: %w", err)
			}
		}
		out = AbortedBlob{SHA256: sha, Storage: int16(kind)}
		removed = true
		return nil
	})
	if err != nil {
		return AbortedBlob{}, false, err
	}
	return out, removed, nil
}

func (b *sqliteBackend) blobMetaOf(ctx context.Context, tenantID, blobID uuid.UUID) (BlobMeta, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return BlobMeta{}, fmt.Errorf("store: blob meta: %w", err)
	}
	defer release()
	meta, err := scanSQLiteBlobMeta(db.QueryRow(ctx,
		`SELECT `+sqliteBlobMetaColumns+` FROM blobs b WHERE b.tenant_id = ?1 AND b.blob_id = ?2`,
		tenantID.String(), blobID.String()))
	if errors.Is(err, ErrNotFound) {
		return BlobMeta{}, ErrNoBlob
	}
	if err != nil {
		return BlobMeta{}, fmt.Errorf("store: blob meta: %w", err)
	}
	return meta, nil
}

func (b *sqliteBackend) readChunkBatch(ctx context.Context, tenantID, blobID uuid.UUID, fromSeq int32, n int, dst []byte) (ChunkBatch, error) {
	if n <= 0 || n > 16 {
		n = 1
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return ChunkBatch{}, fmt.Errorf("store: read chunks: %w", err)
	}
	defer release()
	rows, err := db.Query(ctx,
		`SELECT bytes FROM blob_chunks
		 WHERE tenant_id = ?1 AND blob_id = ?2 AND seq >= ?3
		 ORDER BY seq LIMIT ?4`, tenantID.String(), blobID.String(), fromSeq, n)
	if err != nil {
		return ChunkBatch{}, fmt.Errorf("store: read chunks: %w", err)
	}
	defer rows.Close()
	out := dst[:0]
	for rows.Next() {
		var chunk []byte
		if err := rows.Scan(&chunk); err != nil {
			return ChunkBatch{}, fmt.Errorf("store: scan chunk: %w", err)
		}
		out = append(out, chunk...)
	}
	if err := rows.Err(); err != nil {
		return ChunkBatch{}, err
	}
	return ChunkBatch{From: fromSeq, Data: out}, nil
}

func (b *sqliteBackend) readChunkAt(ctx context.Context, tenantID, blobID uuid.UUID, seq int32) ([]byte, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: read chunk: %w", err)
	}
	defer release()
	var chunk []byte
	err = db.QueryRow(ctx,
		`SELECT bytes FROM blob_chunks WHERE tenant_id = ?1 AND blob_id = ?2 AND seq = ?3`,
		tenantID.String(), blobID.String(), seq).Scan(&chunk)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNoBlob
	}
	if err != nil {
		return nil, fmt.Errorf("store: read chunk: %w", err)
	}
	return chunk, nil
}

// addRef records one event's reference to a blob. It mirrors the PostgreSQL
// CTE: only a complete blob of the same tenant admits the reference, the
// (blob, session, event seq) conflict is a no-op, and the counter moves only
// when the INSERT created a row.
func (b *sqliteBackend) addRef(ctx context.Context, tenantID, blobID, sessionID uuid.UUID, eventSeq int64) error {
	// The admission SQL is shared with Store.AddRefTx (blob_refs.go): one rule,
	// two transaction shapes. The outer transaction here is the method's own, so
	// it takes the tenant's write slot exactly like every other Store write.
	return b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		return addRefSQLite(ctx, tx, tenantID, blobID, sessionID, eventSeq)
	})
}

func (b *sqliteBackend) setBlobExpiry(ctx context.Context, tenantID, blobID uuid.UUID, at *time.Time) (bool, error) {
	var expires any
	if at != nil {
		expires = at.UnixMicro()
	}
	var updated bool
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE blobs SET expires_at = ?3 WHERE tenant_id = ?1 AND blob_id = ?2`,
			tenantID.String(), blobID.String(), expires)
		if err != nil {
			return fmt.Errorf("store: set blob expiry: %w", err)
		}
		updated = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return updated, nil
}

// casBlobExists is the operator read PostgreSQL implements without a tenant
// predicate (the CAS directory is shared). One SQLite file cannot answer for
// every tenant, so the check scans initialized tenant files until one still
// names the digest. Every per-file query is tenant-scoped.
func (b *sqliteBackend) casBlobExists(ctx context.Context, sha []byte) (bool, error) {
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return false, fmt.Errorf("store: cas blob exists: %w", err)
	}
	for _, tenantID := range tenants {
		db, release, err := b.tenantDB(ctx, tenantID)
		if err != nil {
			return false, fmt.Errorf("store: cas blob exists: %w", err)
		}
		var exists int64
		err = db.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM blobs
			               WHERE tenant_id = ?1 AND sha256 = ?2 AND storage_kind = ?3)`,
			tenantID.String(), sha, StorageLocalCAS).Scan(&exists)
		release()
		if err != nil {
			return false, fmt.Errorf("store: cas blob exists: %w", err)
		}
		if exists != 0 {
			return true, nil
		}
	}
	return false, nil
}

func (b *sqliteBackend) markThumbPending(ctx context.Context, tenantID, blobID uuid.UUID) (bool, error) {
	var updated bool
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE blobs
			 SET thumb_status = 'pending', thumb_updated_at = ?3
			 WHERE tenant_id = ?1 AND blob_id = ?2
			   AND complete = 1
			   AND thumb_status = 'none'
			   AND `+sqliteImageMimePredicate,
			tenantID.String(), blobID.String(), microsNow())
		if err != nil {
			return fmt.Errorf("store: mark thumb pending: %w", err)
		}
		updated = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return updated, nil
}

// pendingThumbnails is the global thumbnail queue. PostgreSQL reads one table;
// SQLite merges one bounded, tenant-scoped page per initialized tenant file and
// keeps the global created_at order plus the LIMIT.
func (b *sqliteBackend) pendingThumbnails(ctx context.Context, limit int) ([]ThumbJob, error) {
	if limit <= 0 {
		limit = 20
	}
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: pending thumbnails: %w", err)
	}
	type candidate struct {
		job       ThumbJob
		createdAt int64
	}
	var candidates []candidate
	for _, tenantID := range tenants {
		db, release, err := b.tenantDB(ctx, tenantID)
		if err != nil {
			return nil, fmt.Errorf("store: pending thumbnails: %w", err)
		}
		rows, err := db.Query(ctx,
			`SELECT tenant_id, blob_id, mime, size, created_at
			 FROM blobs
			 WHERE tenant_id = ?1
			   AND thumb_status = 'pending'
			   AND complete = 1
			   AND `+sqliteImageMimePredicate+`
			 ORDER BY created_at, blob_id
			 LIMIT ?2`, tenantID.String(), limit)
		if err != nil {
			release()
			return nil, fmt.Errorf("store: pending thumbnails: %w", err)
		}
		for rows.Next() {
			var (
				rawTenant, rawBlob string
				job                ThumbJob
				createdAt          int64
			)
			if err := rows.Scan(&rawTenant, &rawBlob, &job.Mime, &job.Size, &createdAt); err != nil {
				rows.Close()
				release()
				return nil, fmt.Errorf("store: pending thumbnails: scan: %w", err)
			}
			tenantID, err := uuid.Parse(rawTenant)
			if err != nil {
				rows.Close()
				release()
				return nil, fmt.Errorf("store: pending thumbnails: scan: %w", err)
			}
			blobID, err := uuid.Parse(rawBlob)
			if err != nil {
				rows.Close()
				release()
				return nil, fmt.Errorf("store: pending thumbnails: scan: %w", err)
			}
			job.TenantID = tenantID
			job.BlobID = blobID
			candidates = append(candidates, candidate{job: job, createdAt: createdAt})
		}
		err = rows.Err()
		rows.Close()
		release()
		if err != nil {
			return nil, fmt.Errorf("store: pending thumbnails: %w", err)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].createdAt != candidates[j].createdAt {
			return candidates[i].createdAt < candidates[j].createdAt
		}
		if candidates[i].job.TenantID != candidates[j].job.TenantID {
			return candidates[i].job.TenantID.String() < candidates[j].job.TenantID.String()
		}
		return candidates[i].job.BlobID.String() < candidates[j].job.BlobID.String()
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	out := make([]ThumbJob, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, c.job)
	}
	return out, nil
}

func (b *sqliteBackend) setThumbReady(ctx context.Context, tenantID, blobID, thumbBlobID uuid.UUID) (bool, error) {
	var updated bool
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE blobs
			 SET thumb_status = 'ready', thumb_blob_id = ?3, thumb_updated_at = ?4
			 WHERE tenant_id = ?1 AND blob_id = ?2 AND thumb_status = 'pending'`,
			tenantID.String(), blobID.String(), thumbBlobID.String(), microsNow())
		if err != nil {
			return fmt.Errorf("store: set thumb ready: %w", err)
		}
		updated = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return updated, nil
}

func (b *sqliteBackend) setThumbFailed(ctx context.Context, tenantID, blobID uuid.UUID) (bool, error) {
	var updated bool
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE blobs
			 SET thumb_status = 'failed', thumb_updated_at = ?3
			 WHERE tenant_id = ?1 AND blob_id = ?2 AND thumb_status = 'pending'`,
			tenantID.String(), blobID.String(), microsNow())
		if err != nil {
			return fmt.Errorf("store: set thumb failed: %w", err)
		}
		updated = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return updated, nil
}

// releaseExpired reaps up to limit unreferenced, expired, complete blobs.
//
// PostgreSQL selects and deletes the whole batch in one transaction. SQLite has
// one file per tenant, so the sweep is a bounded fan-out: each initialized file
// contributes its oldest candidates, the merged page is cut to limit, and each
// tenant's share is re-verified and deleted inside that file's BEGIN IMMEDIATE
// transaction (refs -> metadata -> chunks). The candidate read is a hint, so a
// concurrent claim cannot delete a blob twice; a cross-tenant batch is not
// atomic, and a crash leaves each file internally consistent.
func (b *sqliteBackend) releaseExpired(ctx context.Context, limit int) ([]ExpiredBlob, error) {
	if limit <= 0 {
		limit = 100
	}
	now := microsNow()
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: release expired: select: %w", err)
	}
	type candidate struct {
		tenantID  uuid.UUID
		blobID    uuid.UUID
		expiresAt int64
	}
	var candidates []candidate
	for _, tenantID := range tenants {
		db, release, err := b.tenantDB(ctx, tenantID)
		if err != nil {
			return nil, fmt.Errorf("store: release expired: select: %w", err)
		}
		rows, err := db.Query(ctx,
			`SELECT b.blob_id, b.expires_at
			 FROM blobs b
			 WHERE b.tenant_id = ?1
			   AND b.ref_count = 0
			   AND b.complete = 1
			   AND b.expires_at IS NOT NULL
			   AND b.expires_at < ?2
			   AND NOT EXISTS (
			       SELECT 1 FROM blobs p
			       WHERE p.tenant_id = b.tenant_id
			         AND p.thumb_blob_id = b.blob_id
			         AND p.blob_id <> b.blob_id)
			   AND NOT EXISTS (
			       SELECT 1 FROM resource_blobs r
			       WHERE r.tenant_id = b.tenant_id
			         AND r.blob_id = b.blob_id)
			 ORDER BY b.expires_at, b.blob_id
			 LIMIT ?3`, tenantID.String(), now, limit)
		if err != nil {
			release()
			return nil, fmt.Errorf("store: release expired: select: %w", err)
		}
		for rows.Next() {
			var (
				rawBlob   string
				expiresAt int64
			)
			if err := rows.Scan(&rawBlob, &expiresAt); err != nil {
				rows.Close()
				release()
				return nil, fmt.Errorf("store: release expired: scan: %w", err)
			}
			blobID, err := uuid.Parse(rawBlob)
			if err != nil {
				rows.Close()
				release()
				return nil, fmt.Errorf("store: release expired: scan: %w", err)
			}
			candidates = append(candidates, candidate{tenantID: tenantID, blobID: blobID, expiresAt: expiresAt})
		}
		err = rows.Err()
		rows.Close()
		release()
		if err != nil {
			return nil, fmt.Errorf("store: release expired: %w", err)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].expiresAt != candidates[j].expiresAt {
			return candidates[i].expiresAt < candidates[j].expiresAt
		}
		if candidates[i].tenantID != candidates[j].tenantID {
			return candidates[i].tenantID.String() < candidates[j].tenantID.String()
		}
		return candidates[i].blobID.String() < candidates[j].blobID.String()
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	byTenant := make(map[uuid.UUID][]uuid.UUID)
	var tenantOrder []uuid.UUID
	for _, c := range candidates {
		if _, seen := byTenant[c.tenantID]; !seen {
			tenantOrder = append(tenantOrder, c.tenantID)
		}
		byTenant[c.tenantID] = append(byTenant[c.tenantID], c.blobID)
	}
	var victims []ExpiredBlob
	for _, tenantID := range tenantOrder {
		reaped, err := b.reapExpiredTenant(ctx, tenantID, byTenant[tenantID], now)
		if err != nil {
			return nil, err
		}
		victims = append(victims, reaped...)
	}
	return victims, nil
}

// reapExpiredTenant deletes the still-eligible candidates of one tenant in one
// write transaction, resolving shared thumbnails exactly like PostgreSQL.
func (b *sqliteBackend) reapExpiredTenant(ctx context.Context, tenantID uuid.UUID, candidateIDs []uuid.UUID, now int64) ([]ExpiredBlob, error) {
	var victims []ExpiredBlob
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		for _, blobID := range candidateIDs {
			var (
				v                  ExpiredBlob
				rawTenant, rawBlob string
				thumbBlobID        sql.NullString
			)
			err := tx.QueryRow(ctx,
				`SELECT b.tenant_id, b.blob_id, b.sha256, b.storage_kind, b.thumb_blob_id
				 FROM blobs b
				 WHERE b.tenant_id = ?1 AND b.blob_id = ?2
				   AND b.ref_count = 0
				   AND b.complete = 1
				   AND b.expires_at IS NOT NULL
				   AND b.expires_at < ?3
			   AND NOT EXISTS (
			       SELECT 1 FROM blobs p
			       WHERE p.tenant_id = b.tenant_id
			         AND p.thumb_blob_id = b.blob_id
			         AND p.blob_id <> b.blob_id)
			   AND NOT EXISTS (
			       SELECT 1 FROM resource_blobs r
			       WHERE r.tenant_id = b.tenant_id
			         AND r.blob_id = b.blob_id)`,
				tenantID.String(), blobID.String(), now).
				Scan(&rawTenant, &rawBlob, &v.SHA256, &v.Storage, &thumbBlobID)
			if errors.Is(err, ErrNotFound) {
				// A concurrent sweep already reaped it (or its state changed). The
				// candidate read is only a hint.
				continue
			}
			if err != nil {
				return fmt.Errorf("store: release expired: scan: %w", err)
			}
			if v.TenantID, err = uuid.Parse(rawTenant); err != nil {
				return fmt.Errorf("store: release expired: scan: %w", err)
			}
			if v.BlobID, err = uuid.Parse(rawBlob); err != nil {
				return fmt.Errorf("store: release expired: scan: %w", err)
			}
			if thumbBlobID.Valid && thumbBlobID.String != "" {
				parsed, err := uuid.Parse(thumbBlobID.String)
				if err != nil {
					return fmt.Errorf("store: release expired: scan: %w", err)
				}
				v.ThumbBlobID = &parsed
			}
			victims = append(victims, v)
		}
		if len(victims) == 0 {
			return nil
		}

		type blobKey struct {
			tenant uuid.UUID
			blob   uuid.UUID
		}
		batch := make(map[blobKey]struct{}, len(victims))
		for _, v := range victims {
			batch[blobKey{v.TenantID, v.BlobID}] = struct{}{}
		}
		// Resolve thumbnail metadata before deleting either row; a thumbnail shared
		// by a surviving parent (or still referenced by an event) is left alone.
		for i := range victims {
			v := &victims[i]
			if v.ThumbBlobID == nil {
				continue
			}
			var (
				tenant        string
				thumbRow      string
				sum           []byte
				kind          int64
				refCount      int64
				resourceBound int64
			)
			err := tx.QueryRow(ctx,
				`SELECT b.tenant_id, b.blob_id, b.sha256, b.storage_kind, b.ref_count,
				        EXISTS (
				            SELECT 1 FROM resource_blobs r
				             WHERE r.tenant_id = b.tenant_id AND r.blob_id = b.blob_id)
				 FROM blobs b WHERE b.tenant_id = ?1 AND b.blob_id = ?2`,
				v.TenantID.String(), v.ThumbBlobID.String()).
				Scan(&tenant, &thumbRow, &sum, &kind, &refCount, &resourceBound)
			if errors.Is(err, ErrNotFound) {
				v.ThumbBlobID = nil
				continue
			}
			if err != nil {
				return fmt.Errorf("store: release expired: thumbnail: %w", err)
			}
			if refCount > 0 || resourceBound != 0 {
				v.ThumbBlobID = nil
				continue
			}
			rows, err := tx.Query(ctx,
				`SELECT blob_id FROM blobs WHERE tenant_id = ?1 AND thumb_blob_id = ?2`,
				v.TenantID.String(), v.ThumbBlobID.String())
			if err != nil {
				return fmt.Errorf("store: release expired: thumbnail parents: %w", err)
			}
			survivor := false
			for rows.Next() {
				var parentID string
				if err := rows.Scan(&parentID); err != nil {
					rows.Close()
					return fmt.Errorf("store: release expired: thumbnail parents: %w", err)
				}
				parsed, err := uuid.Parse(parentID)
				if err != nil {
					rows.Close()
					return fmt.Errorf("store: release expired: thumbnail parents: %w", err)
				}
				if _, dying := batch[blobKey{v.TenantID, parsed}]; !dying {
					survivor = true
				}
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return fmt.Errorf("store: release expired: thumbnail parents: %w", err)
			}
			if survivor {
				v.ThumbBlobID = nil
				continue
			}
			thumbTenantID, err := uuid.Parse(tenant)
			if err != nil {
				return fmt.Errorf("store: release expired: thumbnail: %w", err)
			}
			v.ThumbTenantID = thumbTenantID
			v.ThumbSHA256 = sum
			v.ThumbStorage = int16(kind)
		}

		keys := make(map[blobKey]struct{}, len(victims)*2)
		for _, v := range victims {
			keys[blobKey{v.TenantID, v.BlobID}] = struct{}{}
			if v.ThumbBlobID != nil {
				keys[blobKey{v.ThumbTenantID, *v.ThumbBlobID}] = struct{}{}
			}
		}
		for k := range keys {
			for _, statement := range []string{
				`DELETE FROM blob_refs WHERE tenant_id = ?1 AND blob_id = ?2`,
				`DELETE FROM blobs WHERE tenant_id = ?1 AND blob_id = ?2`,
				`DELETE FROM blob_chunks WHERE tenant_id = ?1 AND blob_id = ?2`,
			} {
				if _, err := tx.Exec(ctx, statement, k.tenant.String(), k.blob.String()); err != nil {
					return fmt.Errorf("store: release expired: delete: %w", err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return victims, nil
}

func (b *sqliteBackend) appendByteUsage(ctx context.Context, record ByteUsageRecord) (bool, error) {
	if record.TenantID == uuid.Nil {
		return false, errors.New("store: usage event needs a tenant")
	}
	if !ValidUsageKind(record.Kind) {
		return false, fmt.Errorf("store: unknown usage kind %q", record.Kind)
	}
	if record.Quantity < 0 {
		return false, errors.New("store: usage quantity must be >= 0")
	}
	var dedupe any
	if record.DedupeKey != "" {
		dedupe = record.DedupeKey
	}
	var sessionID, blobID any
	if record.SessionID != nil {
		sessionID = record.SessionID.String()
	}
	if record.BlobID != nil {
		blobID = record.BlobID.String()
	}
	var inserted bool
	err := b.withTenantWrite(ctx, record.TenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`INSERT INTO tenant_usage (tenant_id, kind, quantity, source, session_id, blob_id, dedupe_key, recorded_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)
			 ON CONFLICT (tenant_id, kind, dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING`,
			record.TenantID.String(), record.Kind, record.Quantity, record.Source,
			sessionID, blobID, dedupe, microsNow())
		if err != nil {
			return fmt.Errorf("store: append usage event: %w", err)
		}
		inserted = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return inserted, nil
}

func (b *sqliteBackend) sumByteUsage(ctx context.Context, query ByteUsageQuery) ([]ByteUsageTotals, error) {
	conditions := []string{"tenant_id = ?1"}
	args := []any{query.TenantID.String()}
	add := func(condition string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(condition, len(args)))
	}
	if query.Kind != "" {
		add("kind = ?%d", query.Kind)
	}
	if !query.Since.IsZero() {
		add("recorded_at >= ?%d", query.Since.UnixMicro())
	}
	if !query.Until.IsZero() {
		add("recorded_at < ?%d", query.Until.UnixMicro())
	}
	db, release, err := b.tenantDB(ctx, query.TenantID)
	if err != nil {
		return nil, fmt.Errorf("store: sum usage events: %w", err)
	}
	defer release()
	rows, err := db.Query(ctx,
		`SELECT tenant_id, kind, COUNT(*), COALESCE(SUM(quantity), 0)
		 FROM tenant_usage
		 WHERE `+strings.Join(conditions, " AND ")+`
		 GROUP BY tenant_id, kind
		 ORDER BY kind`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: sum usage events: %w", err)
	}
	defer rows.Close()
	out := make([]ByteUsageTotals, 0, 2)
	for rows.Next() {
		var (
			totals    ByteUsageTotals
			rawTenant string
		)
		if err := rows.Scan(&rawTenant, &totals.Kind, &totals.Entries, &totals.Bytes); err != nil {
			return nil, fmt.Errorf("store: scan usage event: %w", err)
		}
		if totals.TenantID, err = uuid.Parse(rawTenant); err != nil {
			return nil, fmt.Errorf("store: scan usage event: %w", err)
		}
		out = append(out, totals)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: sum usage events: %w", err)
	}
	return out, nil
}

func (b *sqliteBackend) tenantStoredBytes(ctx context.Context, tenantID uuid.UUID) (int64, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("store: tenant stored bytes: %w", err)
	}
	defer release()
	var total int64
	if err := db.QueryRow(ctx,
		`SELECT COALESCE(SUM(size), 0) FROM blobs WHERE tenant_id = ?1`,
		tenantID.String()).Scan(&total); err != nil {
		return 0, fmt.Errorf("store: tenant stored bytes: %w", err)
	}
	return total, nil
}
