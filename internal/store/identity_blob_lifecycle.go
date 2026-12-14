package store

// Identity-icon blob lifecycle (issue #326, follow-up to keel-icon-image-storage).
//
// A project logo and a Bot image avatar are references held by an identity
// document, not by an event. Their blobs are ordinary tenant blobs, so they
// reuse the existing TTL reaper (`blobs.expires_at` -> ReleaseExpired) instead
// of growing a second GC:
//
//   - attaching an image reference clears `expires_at` (the document now owns
//     it, including a content-deduped blob that a previous release had marked);
//   - detaching it (replace, clear, delete) marks the old blob expired only
//     when no other project logo or Bot avatar of the tenant still names it, so
//     a shared/deduped icon stays alive until its last identity reference goes;
//   - event references remain the kernel's `ref_count` path and continue to
//     protect a blob from the reaper.
//
// Both sides run inside the identity write's own transaction: a crash or a
// rejected write leaves the row and its blob expiry in the same state.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// identityBlobQuerier is the statement surface shared by projectDB,
// storage.Tx and sqliteadapter.Tx.
type identityBlobQuerier interface {
	QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row
	Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error)
}

const identityBlobReferencedSQLite = `SELECT EXISTS (
	SELECT 1 FROM projects p
	 WHERE p.tenant_id = ?1
	   AND CASE WHEN json_valid(p.logo) THEN lower(json_extract(p.logo, '$.fileId')) END = ?2)
OR EXISTS (
	SELECT 1 FROM bots b
	 WHERE b.tenant_id = ?1
	   AND b.avatar IS NOT NULL
	   AND CASE WHEN json_valid(b.avatar) THEN lower(json_extract(b.avatar, '$.fileId')) END = ?2)`

const identityBlobReferencedPG = `SELECT EXISTS (
	SELECT 1 FROM projects p
	 WHERE p.tenant_id = $1 AND lower(p.logo->>'fileId') = $2)
OR EXISTS (
	SELECT 1 FROM bots b
	 WHERE b.tenant_id = $1 AND b.avatar IS NOT NULL AND lower(b.avatar->>'fileId') = $2)`

// projectLogoBlobID extracts the image file id from a stored project logo
// document. The store layer never imports botteam/botteam-shaped validation;
// the shape was already normalized at the write edge, and a malformed or legacy
// row simply carries no blob reference.
func projectLogoBlobID(raw json.RawMessage) uuid.UUID {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return uuid.Nil
	}
	var doc struct {
		FileID string `json:"fileId"`
	}
	if err := json.Unmarshal(trimmed, &doc); err != nil {
		return uuid.Nil
	}
	return identityFileID(doc.FileID)
}

// botAvatarBlobID extracts the image file id from a stored Bot avatar. Only
// kind=image carries a blob; mascot and legacy text rows never own one.
func botAvatarBlobID(raw json.RawMessage) uuid.UUID {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return uuid.Nil
	}
	var doc struct {
		Kind   string `json:"kind"`
		FileID string `json:"fileId"`
	}
	if err := json.Unmarshal(trimmed, &doc); err != nil {
		return uuid.Nil
	}
	if doc.Kind != "image" {
		return uuid.Nil
	}
	return identityFileID(doc.FileID)
}

func identityFileID(raw string) uuid.UUID {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil || id == uuid.Nil {
		return uuid.Nil
	}
	return id
}

// identityBlobReferenced reports whether any project logo or Bot avatar in the
// tenant still names blobID. The self row is expected to have been updated or
// deleted in the same transaction before this is called.
func identityBlobReferenced(ctx context.Context, sqlite bool, q identityBlobQuerier, tenantID, blobID uuid.UUID) (bool, error) {
	if sqlite {
		var exists int64
		err := q.QueryRow(ctx, identityBlobReferencedSQLite, tenantID.String(), blobID.String()).Scan(&exists)
		if err != nil {
			return false, err
		}
		return exists != 0, nil
	}
	var exists bool
	err := q.QueryRow(ctx, identityBlobReferencedPG, tenantID, blobID.String()).Scan(&exists)
	if err != nil {
		return false, err
	}
	return exists, nil
}

// lockIdentityBlobs serializes identity attach/release on the blob rows both
// sides touch. PostgreSQL READ COMMITTED makes a plain reference SELECT race a
// concurrent attach (uncommitted row invisible -> false "no references") and a
// pair of concurrent last-detaches (each misses the other -> neither expires).
// FOR UPDATE in sorted id order closes both orderings without a second lock
// hierarchy: every identity writer takes the same blob locks before its retain/
// release decision. SQLite's tenant write transaction is already exclusive.
func lockIdentityBlobs(ctx context.Context, sqlite bool, q identityBlobQuerier, tenantID uuid.UUID, blobIDs ...uuid.UUID) error {
	if sqlite {
		return nil
	}
	seen := make(map[uuid.UUID]struct{}, len(blobIDs))
	ordered := make([]uuid.UUID, 0, len(blobIDs))
	for _, blobID := range blobIDs {
		if blobID == uuid.Nil {
			continue
		}
		if _, duplicate := seen[blobID]; duplicate {
			continue
		}
		seen[blobID] = struct{}{}
		ordered = append(ordered, blobID)
	}
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].String() < ordered[j].String()
	})
	for _, blobID := range ordered {
		var one int
		err := q.QueryRow(ctx,
			`SELECT 1 FROM blobs WHERE tenant_id = $1 AND blob_id = $2 FOR UPDATE`,
			tenantID, blobID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
			// A store-level reference may not have a materialized blob (the HTTP
			// edge proves that fact); there is no row to lock or reap.
			continue
		}
		if err != nil {
			return fmt.Errorf("store: lock identity blob %s: %w", blobID, err)
		}
	}
	return nil
}

// retainIdentityBlob clears a blob's expiry because an identity document now
// owns it. A missing blob row is a no-op: store-level callers (and tests) may
// persist a reference without a materialized blob, and the HTTP edge is what
// proves upload facts before a write.
func retainIdentityBlob(ctx context.Context, sqlite bool, q identityBlobQuerier, tenantID, blobID uuid.UUID) error {
	if blobID == uuid.Nil {
		return nil
	}
	if sqlite {
		if _, err := q.Exec(ctx,
			`UPDATE blobs SET expires_at = NULL
			  WHERE tenant_id = ?1 AND blob_id = ?2 AND expires_at IS NOT NULL`,
			tenantID.String(), blobID.String()); err != nil {
			return fmt.Errorf("store: retain identity blob: %w", err)
		}
		return nil
	}
	if _, err := q.Exec(ctx,
		`UPDATE blobs SET expires_at = NULL
		  WHERE tenant_id = $1 AND blob_id = $2 AND expires_at IS NOT NULL`,
		tenantID, blobID); err != nil {
		return fmt.Errorf("store: retain identity blob: %w", err)
	}
	return nil
}

// releaseIdentityBlob marks blobID expired for the existing TTL reaper once no
// identity document still names it. Another live reference keeps the blob
// active; a missing blob row is a no-op. The caller holds the blob's row lock,
// so the reference check and this mark are one serialized decision.
func releaseIdentityBlob(ctx context.Context, sqlite bool, q identityBlobQuerier, tenantID, blobID uuid.UUID) error {
	if blobID == uuid.Nil {
		return nil
	}
	referenced, err := identityBlobReferenced(ctx, sqlite, q, tenantID, blobID)
	if err != nil {
		return fmt.Errorf("store: check identity blob references: %w", err)
	}
	if referenced {
		return nil
	}
	if sqlite {
		if _, err := q.Exec(ctx,
			`UPDATE blobs SET expires_at = ?3 WHERE tenant_id = ?1 AND blob_id = ?2`,
			tenantID.String(), blobID.String(), microsNow()); err != nil {
			return fmt.Errorf("store: release identity blob: %w", err)
		}
		return nil
	}
	// now() is the database clock the reaper also compares against; an
	// application timestamp here made a fresh mark race a sub-millisecond skew
	// on an immediate sweep.
	if _, err := q.Exec(ctx,
		`UPDATE blobs SET expires_at = now() WHERE tenant_id = $1 AND blob_id = $2`,
		tenantID, blobID); err != nil {
		return fmt.Errorf("store: release identity blob: %w", err)
	}
	return nil
}

// syncIdentityBlob applies the attach/detach transition for one identity
// document inside its write transaction. The blob rows are locked before the
// retain/release decision so a concurrent attach/detach of the same blob
// serializes on PostgreSQL.
func syncIdentityBlob(ctx context.Context, sqlite bool, q identityBlobQuerier, tenantID, oldBlob, newBlob uuid.UUID) error {
	if err := lockIdentityBlobs(ctx, sqlite, q, tenantID, oldBlob, newBlob); err != nil {
		return err
	}
	if newBlob != uuid.Nil {
		if err := retainIdentityBlob(ctx, sqlite, q, tenantID, newBlob); err != nil {
			return err
		}
	}
	if oldBlob != uuid.Nil && oldBlob != newBlob {
		if err := releaseIdentityBlob(ctx, sqlite, q, tenantID, oldBlob); err != nil {
			return err
		}
	}
	return nil
}

// botAvatarBlobInTx reads the stored Bot avatar's image blob id inside a write
// transaction. PG takes a row lock so a concurrent avatar write serializes its
// old/new pair; SQLite's tenant write transaction is already exclusive.
func botAvatarBlobInTx(ctx context.Context, sqlite bool, q identityBlobQuerier, tenantID uuid.UUID, botID string) (uuid.UUID, error) {
	var raw []byte
	var err error
	if sqlite {
		err = q.QueryRow(ctx,
			`SELECT avatar FROM bots WHERE tenant_id = ?1 AND bot_id = ?2`,
			tenantID.String(), botID).Scan(&raw)
	} else {
		err = q.QueryRow(ctx,
			`SELECT avatar FROM bots WHERE tenant_id = $1 AND bot_id = $2 FOR UPDATE`,
			tenantID, botID).Scan(&raw)
	}
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return uuid.Nil, nil
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("store: read bot avatar: %w", err)
	}
	return botAvatarBlobID(json.RawMessage(raw)), nil
}
