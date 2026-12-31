package store

// Identity-icon blob lifecycle (issues #139 and #326, follow-up to
// keel-icon-image-storage).
//
// A project logo and a Bot image avatar are references held by an identity
// document, not by an event. Two facts keep them live without a second GC:
//
//   - resource_blobs is the explicit reference table: one row pins a blob to
//     one (resource_type, resource_id) identity resource. The TTL reaper
//     excludes any blob still named there even when a retention policy set
//     expires_at, and the identity write's transaction rewrites or deletes the
//     row when the document changes;
//   - blobs.expires_at remains the collectability edge: attaching clears it
//     (including a content-deduped blob a previous release marked), detaching
//     marks the old blob expired once no resource_blobs row (or legacy document
//     scan) still names it, so replacing/clearing makes the old blob
//     collectable by ReleaseExpired;
//   - event references remain the kernel's `ref_count` path and continue to
//     protect a blob from the reaper.
//
// Both sides run inside the identity write's own transaction: a crash or a
// rejected write leaves the document, its resource_blobs row and its blob
// expiry in the same state. The tenant write transaction is already exclusive
// (one writer per tenant file), so concurrent attach/detach/sweep/delete
// orderings serialize on the tenant writer's transaction without a second lock
// hierarchy.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

const (
	// resourceTypeBot is a Bot identity row's image avatar reference.
	resourceTypeBot = "bot"
	// resourceTypeProject is a Project identity row's image logo reference.
	resourceTypeProject = "project"
)

// identityBlobQuerier is the statement surface shared by projectDB,
// storage.Tx and sqliteadapter.Tx.
type identityBlobQuerier interface {
	QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row
	Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error)
}

const identityBlobReferencedSQLite = `SELECT EXISTS (
	SELECT 1 FROM resource_blobs r
	 WHERE r.tenant_id = ?1 AND r.blob_id = ?2)
OR EXISTS (
	SELECT 1 FROM projects p
	 WHERE p.tenant_id = ?1
	   AND CASE WHEN json_valid(p.logo) THEN lower(json_extract(p.logo, '$.fileId')) END = ?2)
OR EXISTS (
	SELECT 1 FROM bots b
	 WHERE b.tenant_id = ?1
	   AND b.avatar IS NOT NULL
	   AND CASE WHEN json_valid(b.avatar) THEN lower(json_extract(b.avatar, '$.fileId')) END = ?2)`

// The legacy scan is the source-of-truth fallback for the store-level
// concurrency tests that mutate projects/bots directly without going through an
// identity write; production releases check resource_blobs as well.
const identityBlobReferencedLegacySQLite = `SELECT EXISTS (
	SELECT 1 FROM projects p
	 WHERE p.tenant_id = ?1
	   AND CASE WHEN json_valid(p.logo) THEN lower(json_extract(p.logo, '$.fileId')) END = ?2)
OR EXISTS (
	SELECT 1 FROM bots b
	 WHERE b.tenant_id = ?1
	   AND b.avatar IS NOT NULL
	   AND CASE WHEN json_valid(b.avatar) THEN lower(json_extract(b.avatar, '$.fileId')) END = ?2)`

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

// identityBlobReferenced reports whether any resource_blobs row, project logo
// or Bot avatar in the tenant still names blobID. The self row is expected to
// have been updated or deleted in the same transaction before this is called;
// the document scan keeps direct store/test writes without resource_blobs rows
// protected as well.
func identityBlobReferenced(ctx context.Context, q identityBlobQuerier, tenantID, blobID uuid.UUID) (bool, error) {
	var exists int64
	err := q.QueryRow(ctx, identityBlobReferencedSQLite, tenantID.String(), blobID.String()).Scan(&exists)
	if err != nil {
		return false, err
	}
	return exists != 0, nil
}

// identityBlobReferencedLegacy reports whether any project logo or Bot avatar
// document in the tenant still names blobID, without consulting resource_blobs.
func identityBlobReferencedLegacy(ctx context.Context, q identityBlobQuerier, tenantID, blobID uuid.UUID) (bool, error) {
	var exists int64
	err := q.QueryRow(ctx, identityBlobReferencedLegacySQLite, tenantID.String(), blobID.String()).Scan(&exists)
	if err != nil {
		return false, err
	}
	return exists != 0, nil
}

// retainIdentityBlob clears a blob's expiry because an identity document now
// owns it. A missing blob row is a no-op here: syncResourceBlobRef already
// rolls back a new attach when its INSERT ... SELECT affects no row.
func retainIdentityBlob(ctx context.Context, q identityBlobQuerier, tenantID, blobID uuid.UUID) error {
	if blobID == uuid.Nil {
		return nil
	}
	if _, err := q.Exec(ctx,
		`UPDATE blobs SET expires_at = NULL
		  WHERE tenant_id = ?1 AND blob_id = ?2 AND expires_at IS NOT NULL`,
		tenantID.String(), blobID.String()); err != nil {
		return fmt.Errorf("store: retain identity blob: %w", err)
	}
	return nil
}

// releaseIdentityBlob marks blobID expired for the existing TTL reaper once it
// has no resource_blobs row and no project/Bot document still names it. Another
// live reference keeps the blob active; a missing blob row is a no-op. The
// caller runs inside the tenant write transaction, so the reference check and
// this mark are one serialized decision.
func releaseIdentityBlob(ctx context.Context, q identityBlobQuerier, tenantID, blobID uuid.UUID) error {
	if blobID == uuid.Nil {
		return nil
	}
	referenced, err := identityBlobReferenced(ctx, q, tenantID, blobID)
	if err != nil {
		return fmt.Errorf("store: check identity blob references: %w", err)
	}
	return markIdentityBlobExpired(ctx, q, tenantID, blobID, referenced)
}

// releaseIdentityBlobLegacy is the document-scan-only form used by the old
// syncIdentityBlob helper, whose callers write projects/bots SQL directly.
func releaseIdentityBlobLegacy(ctx context.Context, q identityBlobQuerier, tenantID, blobID uuid.UUID) error {
	if blobID == uuid.Nil {
		return nil
	}
	referenced, err := identityBlobReferencedLegacy(ctx, q, tenantID, blobID)
	if err != nil {
		return fmt.Errorf("store: check identity blob references: %w", err)
	}
	return markIdentityBlobExpired(ctx, q, tenantID, blobID, referenced)
}

func markIdentityBlobExpired(ctx context.Context, q identityBlobQuerier, tenantID, blobID uuid.UUID, referenced bool) error {
	if referenced {
		return nil
	}
	if _, err := q.Exec(ctx,
		`UPDATE blobs SET expires_at = ?3 WHERE tenant_id = ?1 AND blob_id = ?2`,
		tenantID.String(), blobID.String(), microsNow()); err != nil {
		return fmt.Errorf("store: release identity blob: %w", err)
	}
	return nil
}

// syncResourceBlobRef replaces one identity resource's explicit reference:
// a resource holds at most one icon blob. The INSERT selects from blobs so a
// store-level reference to an unmaterialized UUID writes no dangling row and
// the FK still proves the blob exists; the caller holds the blob row lock.
func syncResourceBlobRef(ctx context.Context, q identityBlobQuerier, tenantID uuid.UUID, resourceType, resourceID string, oldBlob, newBlob uuid.UUID) error {
	if resourceType == "" || resourceID == "" {
		return nil
	}
	if oldBlob != newBlob || newBlob == uuid.Nil {
		if _, err := q.Exec(ctx,
			`DELETE FROM resource_blobs
			  WHERE tenant_id = ?1 AND resource_type = ?2 AND resource_id = ?3`,
			tenantID.String(), resourceType, resourceID); err != nil {
			return fmt.Errorf("store: delete resource blob reference: %w", err)
		}
	}
	if newBlob == uuid.Nil {
		return nil
	}
	result, err := q.Exec(ctx,
		`INSERT INTO resource_blobs (tenant_id, blob_id, resource_type, resource_id)
		 SELECT ?1, b.blob_id, ?3, ?4 FROM blobs b
		  WHERE b.tenant_id = ?1 AND b.blob_id = ?2
		 ON CONFLICT (tenant_id, resource_type, resource_id)
		 DO UPDATE SET blob_id = excluded.blob_id`,
		tenantID.String(), newBlob.String(), resourceType, resourceID)
	if err != nil {
		return fmt.Errorf("store: upsert resource blob reference: %w", err)
	}
	if newBlob != uuid.Nil && oldBlob != newBlob {
		if result.RowsAffected() == 0 {
			// A first attach or a change lost a race with a retention sweep (or
			// named a blob that never materialized): fail the whole identity write
			// instead of committing a document that names a deleted object. An
			// unchanged historical avatar/logo (oldBlob == newBlob) stays readable.
			return fmt.Errorf("store: resource blob %s is unavailable: %w", newBlob, ErrNoBlob)
		}
	}
	return nil
}

// syncIdentityResourceBlob applies the attach/detach transition for one
// identity document inside its write transaction. The tenant writer lock
// serializes a concurrent attach/detach/sweep of the same blob.
func syncIdentityResourceBlob(ctx context.Context, q identityBlobQuerier, tenantID uuid.UUID, resourceType, resourceID string, oldBlob, newBlob uuid.UUID) error {
	if err := syncResourceBlobRef(ctx, q, tenantID, resourceType, resourceID, oldBlob, newBlob); err != nil {
		return err
	}
	if newBlob != uuid.Nil {
		if err := retainIdentityBlob(ctx, q, tenantID, newBlob); err != nil {
			return err
		}
	}
	if oldBlob != uuid.Nil && oldBlob != newBlob {
		if err := releaseIdentityBlob(ctx, q, tenantID, oldBlob); err != nil {
			return err
		}
	}
	return nil
}

// syncIdentityBlob is the identity-agnostic retain/release transition used by
// the store-level concurrency tests that manipulate source rows directly. The
// production write paths go through syncIdentityResourceBlob so the explicit
// resource_blobs row commits with the document.
func syncIdentityBlob(ctx context.Context, q identityBlobQuerier, tenantID, oldBlob, newBlob uuid.UUID) error {
	if newBlob != uuid.Nil {
		if err := retainIdentityBlob(ctx, q, tenantID, newBlob); err != nil {
			return err
		}
	}
	if oldBlob != uuid.Nil && oldBlob != newBlob {
		if err := releaseIdentityBlobLegacy(ctx, q, tenantID, oldBlob); err != nil {
			return err
		}
	}
	return nil
}

// botAvatarBlobInTx reads the stored Bot avatar's image blob id inside a write
// transaction. The tenant write transaction is already exclusive, so a
// concurrent avatar write serializes its old/new pair.
func botAvatarBlobInTx(ctx context.Context, q identityBlobQuerier, tenantID uuid.UUID, botID string) (uuid.UUID, error) {
	var raw []byte
	err := q.QueryRow(ctx,
		`SELECT avatar FROM bots WHERE tenant_id = ?1 AND bot_id = ?2`,
		tenantID.String(), botID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return uuid.Nil, nil
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("store: read bot avatar: %w", err)
	}
	return botAvatarBlobID(json.RawMessage(raw)), nil
}
