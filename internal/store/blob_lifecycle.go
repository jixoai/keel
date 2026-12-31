package store

// Blob lifecycle persistence (change keel-ga §5 blob-lifecycle).
//
// Two derived-state machines live here, both driven from the durable tables:
//
//   - TTL reaping: ReleaseExpired claims unreferenced, expired, *complete*
//     blobs under row locks and deletes metadata -> chunks in one transaction,
//     returning the CAS identities the caller still has to unlink. The order is
//     the spec's: a crashed CAS unlink leaves an unreachable file (cleaned by the
//     orphan scan), never an object whose metadata claims bytes that are gone.
//   - Thumbnail lifecycle: none -> pending -> ready|failed. The generator only
//     claims pending rows, so a failed image is never retried in a storm; a
//     restarted process simply picks up whatever is still pending.
//
// Neither machine knows about tenants' policy: quota and retention policy decide
// *when* expires_at is set; these methods only enforce the invariant that a
// referenced or incomplete object is never removed.

import (
	"context"

	"time"

	"github.com/google/uuid"
)

// ExpiredBlob is one reaped blob plus the CAS objects the sweeper must unlink.
// The row is already gone when this is returned; Thumb* describe the thumbnail
// blob that was removed from the same tenant in the same transaction.
type ExpiredBlob struct {
	TenantID uuid.UUID
	BlobID   uuid.UUID
	SHA256   []byte
	Storage  int16

	ThumbTenantID uuid.UUID
	ThumbBlobID   *uuid.UUID
	ThumbSHA256   []byte
	ThumbStorage  int16
}

// CASRef is one content-addressed object that may need unlinking. The same
// digest can back several blob rows (content dedupe), so callers must re-check
// CASBlobExists after metadata deletion before removing the file.
type CASRef struct {
	TenantID uuid.UUID
	SHA256   []byte
	Storage  int16
}

// CASRefs returns the parent and thumbnail CAS identities worth re-checking.
// Duplicates are left to the caller's per-sweep set: two references to the same
// digest are common (dedupe) and cheap to collapse.
func (e ExpiredBlob) CASRefs() []CASRef {
	out := []CASRef{{TenantID: e.TenantID, SHA256: e.SHA256, Storage: e.Storage}}
	if e.ThumbBlobID != nil && len(e.ThumbSHA256) > 0 {
		out = append(out, CASRef{TenantID: e.ThumbTenantID, SHA256: e.ThumbSHA256, Storage: e.ThumbStorage})
	}
	return out
}

// ReleaseExpired reaps up to limit unreferenced, expired, complete blobs.
//
// Selection and deletion happen in one transaction:
//
//  1. SELECT ... FOR UPDATE SKIP LOCKED takes the candidates (SKIP LOCKED lets
//     several processes sweep concurrently without waiting on each other);
//  2. blob_refs -> blobs -> blob_chunks are deleted in that order, so the
//     metadata disappears before the bytes it describes;
//  3. COMMIT. A failure at any point rolls the whole batch back, and the next
//     sweep sees the same candidates again.
//
// A blob whose row is still pointed at by another row's thumb_blob_id is not a
// candidate: that reference is what keeps a ready thumbnail alive. A blob still
// inside its upload (complete=false), with ref_count>0, or named by a
// resource_blobs identity reference (project logo / Bot avatar) is never a
// candidate, no matter how old or how expired it is.
//
// The returned rows are the CAS unlink work; a second sweep finds no candidates
// and returns an empty slice, which is the idempotent-repeat property.
func (s *Store) ReleaseExpired(ctx context.Context, limit int) ([]ExpiredBlob, error) {

	return s.sqlite.releaseExpired(ctx, limit)

	// The batch identifies rows this sweep is already deleting. A thumbnail is
	// shared state: two parents may point at one row (content dedupe), and a
	// thumbnail upload may dedupe onto a user's existing blob. Both must survive
	// their parent's reap, so the thumb is deleted only when no parent outside
	// this batch still points at it and it carries no event reference.

	// Resolve thumbnail metadata before deleting either row: the CAS unlink
	// needs the digest and storage kind, and after the metadata delete they are
	// gone.

	// Lock the thumbnail row before inspecting its references. An identity
	// attach takes the same blob row lock before inserting resource_blobs, so
	// either this sweep claims the thumbnail first (the attach then fails with
	// ErrNoBlob), or the attach is in flight and SKIP LOCKED leaves the
	// thumbnail alone. Without this lock a post-check attach reference could
	// be cascaded away by the delete below.

	// Gone, or currently owned by a concurrent attach/sweep: keep the
	// parent reap but do not touch the thumbnail.

	// The thumbnail row is already gone (a concurrent sweep or a failed
	// generation cleanup). The parent can still be reaped.

	// The dedupe hit an object still referenced (by events or by a
	// project logo / Bot avatar). Delete only the parent; the referenced
	// row is not ours to reap.

	// Another parent (not part of this batch) still owns the thumbnail.

	// Deduplicate the (tenant, blob) delete list: a thumbnail may itself be a
	// candidate in the same batch, or two parents may share one thumbnail id.

}

// SetBlobExpiry sets (or clears, with nil) the expiry mark. Retention policy is
// the caller's decision; a nil mark means "never expires", which is what
// ordinary uploads carry until a policy says otherwise.
func (s *Store) SetBlobExpiry(ctx context.Context, tenantID, blobID uuid.UUID, at *time.Time) (bool, error) {

	return s.sqlite.setBlobExpiry(ctx, tenantID, blobID, at)

}

// CASBlobExists reports whether any blob row still names this content digest on
// the local CAS. The CAS directory is shared by every tenant (content dedupe is
// per tenant but the file is not), so the check deliberately has no tenant
// predicate: unlinking a digest another tenant still owns would break that
// tenant's object.
func (s *Store) CASBlobExists(ctx context.Context, sha []byte) (bool, error) {

	return s.sqlite.casBlobExists(ctx, sha)

}

// ThumbJob is one queued thumbnail.
type ThumbJob struct {
	TenantID uuid.UUID
	BlobID   uuid.UUID
	Mime     string
	Size     int64
}

// MarkThumbPending queues an uploaded image for thumbnail generation. It is a
// no-op for non-images, for blobs whose thumbnail already exists (ready) or has
// permanently failed, and for an unfinished upload. queueing is idempotent.
func (s *Store) MarkThumbPending(ctx context.Context, tenantID, blobID uuid.UUID) (bool, error) {

	return s.sqlite.markThumbPending(ctx, tenantID, blobID)

}

// PendingThumbnails returns queued thumbnails in upload order. The partial index
// keeps this proportional to the queue. Multiple processes may see the same row
// (there is no claim mark): generation is deterministic and the ready update is
// conditional, so duplicate work is wasted CPU, never two different thumbs.
func (s *Store) PendingThumbnails(ctx context.Context, limit int) ([]ThumbJob, error) {

	return s.sqlite.pendingThumbnails(ctx, limit)

}

// SetThumbReady records the thumbnail object. It only applies while the source
// is still pending, so a late duplicate generator cannot overwrite a terminal
// state. false means the row moved on (deleted, failed, or already ready).
func (s *Store) SetThumbReady(ctx context.Context, tenantID, blobID, thumbBlobID uuid.UUID) (bool, error) {

	return s.sqlite.setThumbReady(ctx, tenantID, blobID, thumbBlobID)

}

// SetThumbFailed marks a permanent generation failure. It only applies while
// pending: failed is terminal by design, so the periodic scan cannot turn a bad
// image into a retry storm.
func (s *Store) SetThumbFailed(ctx context.Context, tenantID, blobID uuid.UUID) (bool, error) {

	return s.sqlite.setThumbFailed(ctx, tenantID, blobID)

}
