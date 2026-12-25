package blob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
)

// Errors returned by the uploader.
var (
	ErrTooLarge = errors.New("blob: upload too large")
)

// CASPath maps a sha256 digest to root/aa/bb/<hex>. Two directory levels keep
// any single directory under a few thousand entries.
func CASPath(root string, sha []byte) (string, error) {
	if len(sha) != sha256.Size {
		return "", fmt.Errorf("blob: bad sha256 length %d", len(sha))
	}
	h := hex.EncodeToString(sha)
	return filepath.Join(root, h[0:2], h[2:4], h), nil
}

// Uploader spools one upload to a temp file so memory stays constant, then
// either writes 64KiB chunks into PostgreSQL (small/normal images) or moves the
// file into the local CAS (large originals).
type Uploader struct {
	Store       *store.Store
	TempDir     string
	CASDir      string
	PGThreshold int64 // default 1MiB
	MaxBytes    int64 // default 64MiB
	// Thumbnails, when set, is notified after an image upload commits. The
	// notification is best-effort: the row is already status=pending, so even a
	// lost wakeup is recovered by the generator's periodic scan. The generator's
	// own uploader must leave this nil (a thumbnail must not queue itself).
	Thumbnails *Thumbnailer
	// hooks is a test-only seam; nil in production. Tests inject failures at
	// the post-CreateBlob steps to prove abort cleanup and interleavings.
	hooks *uploadHooks
}

type uploadHooks struct {
	afterCreate     func(tenantID, blobID uuid.UUID)
	appendChunk     func(tenantID, blobID uuid.UUID, seq int32) error
	completeBlob    func(tenantID, blobID uuid.UUID, chunks int32) error
	moveCAS         func(tmpPath string, sum []byte) error
	abortIncomplete func(ctx context.Context, tenantID, blobID uuid.UUID) (store.AbortedBlob, bool, error)
}

const (
	existingUploadPoll  = 20 * time.Millisecond
	existingUploadLimit = 2 * time.Second
	// staleIncompleteUploadAge is how old an incomplete dedupe row must be
	// before a new uploader reclaims it. Younger incomplete rows are treated as
	// another upload still in flight (waiting/retrying); older ones are crash
	// or failed-cleanup leftovers and are aborted so the retry can create a
	// fresh row. The abort predicate still requires the same tenant, same blob
	// id, complete=false and ref_count=0.
	staleIncompleteUploadAge = 15 * time.Minute
)

func (u *Uploader) applyDefaults() {
	if u.PGThreshold == 0 {
		u.PGThreshold = 1 << 20
	}
	if u.MaxBytes == 0 {
		u.MaxBytes = 64 << 20
	}
	if u.TempDir == "" {
		u.TempDir = os.TempDir()
	}
}

// Put consumes r (at most MaxBytes) and stores it for tenantID, returning the
// blob metadata. The digest is computed while spooling, so no second pass over
// the data is needed.
func (u *Uploader) Put(ctx context.Context, tenantID uuid.UUID, mime string, r io.Reader) (store.BlobMeta, error) {
	meta, _, err := u.PutDetailed(ctx, tenantID, mime, r)
	return meta, err
}

// PutDetailed is Put plus the created flag: true means this call wrote a new
// blob row, false means content dedupe returned an existing row (same tenant,
// same sha256). Callers that attach derived state to the object must not mutate
// a deduped row that belongs to someone else; the thumbnailer uses this to set
// its orphan-TTL only on a freshly created thumbnail row.
func (u *Uploader) PutDetailed(ctx context.Context, tenantID uuid.UUID, mime string, r io.Reader) (store.BlobMeta, bool, error) {
	u.applyDefaults()
	tmp, err := os.CreateTemp(u.TempDir, "upload-*")
	if err != nil {
		return store.BlobMeta{}, false, fmt.Errorf("blob: temp: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	h := sha256.New()
	limited := io.LimitReader(r, u.MaxBytes+1)
	n, err := io.Copy(io.MultiWriter(tmp, h), limited)
	if err != nil {
		tmp.Close()
		return store.BlobMeta{}, false, fmt.Errorf("blob: spool: %w", err)
	}
	if n > u.MaxBytes {
		tmp.Close()
		return store.BlobMeta{}, false, ErrTooLarge
	}
	if err := tmp.Close(); err != nil {
		return store.BlobMeta{}, false, fmt.Errorf("blob: close temp: %w", err)
	}
	sum := h.Sum(nil)

	storage := store.StoragePGChunked
	if n > u.PGThreshold && u.CASDir != "" {
		storage = store.StorageLocalCAS
	}
	// Dedupe only trusts a completed row. An incomplete existing row is another
	// upload still in flight (or one that will abort and delete itself); wait
	// briefly and retry so this call can dedupe onto the completed object or
	// become the creator of a fresh row after the other upload aborted.
	blobID := uuid.New()
	deadline := time.Now().Add(existingUploadLimit)
	var id uuid.UUID
	for {
		existingID, existing, err := u.Store.CreateBlob(ctx, tenantID, blobID, sum, n, mime, storage)
		if err != nil {
			return store.BlobMeta{}, false, err
		}
		if !existing {
			id = existingID
			break
		}
		meta, metaErr := u.Store.BlobMetaOf(ctx, tenantID, existingID)
		if metaErr == nil && meta.Complete {
			u.queueThumbnail(ctx, tenantID, existingID)
			return meta, false, nil
		}
		if metaErr != nil && !errors.Is(metaErr, store.ErrNoBlob) {
			return store.BlobMeta{}, false, metaErr
		}
		if metaErr == nil && !meta.Complete && time.Since(meta.CreatedAt) >= staleIncompleteUploadAge {
			// A row older than the reclaim age is a crash or failed-cleanup
			// leftover, not an in-flight upload: abort it (same tenant and
			// blob id, incomplete only) so the next retry recreates a fresh row.
			u.abortIncompleteUpload(ctx, tenantID, existingID)
		}
		if time.Now().After(deadline) {
			return store.BlobMeta{}, false, fmt.Errorf("blob: existing upload is incomplete: %w", store.ErrIncompleteBlob)
		}
		timer := time.NewTimer(existingUploadPoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return store.BlobMeta{}, false, ctx.Err()
		case <-timer.C:
		}
	}

	if h := u.hooks; h != nil && h.afterCreate != nil {
		h.afterCreate(tenantID, id)
	}
	abort := func(cause error) (store.BlobMeta, bool, error) {
		u.abortIncompleteUpload(ctx, tenantID, id)
		return store.BlobMeta{}, false, cause
	}
	switch storage {
	case store.StorageLocalCAS:
		if err := u.moveCAS(tmpPath, sum); err != nil {
			return abort(err)
		}
	case store.StoragePGChunked:
		if err := u.writeChunks(ctx, tenantID, id, tmpPath); err != nil {
			return abort(err)
		}
	}
	if err := u.completeBlob(ctx, tenantID, id, int32((n+store.ChunkSize-1)/store.ChunkSize)); err != nil {
		return abort(err)
	}
	u.queueThumbnail(ctx, tenantID, id)
	meta, err := u.Store.BlobMetaOf(ctx, tenantID, id)
	return meta, true, err
}

// queueThumbnail marks a completed image pending and wakes the generator. It
// never turns a thumbnail problem into an upload failure: the blob is already
// durable and readable at this point.
//
// The queue write deliberately does not inherit the request context: the upload
// has already committed, and a client that disconnected while reading the
// response must not leave the row stuck at thumb_status=none forever. A short
// independent timeout bounds the write (same shape as the capture path).
func (u *Uploader) queueThumbnail(ctx context.Context, tenantID, blobID uuid.UUID) {
	if u.Thumbnails == nil {
		return
	}
	qctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	queued, err := u.Store.MarkThumbPending(qctx, tenantID, blobID)
	if err != nil {
		if u.Thumbnails.Logger != nil {
			u.Thumbnails.Logger.Warn("thumbnail queue failed", "tenant", tenantID, "blob", blobID, "err", err)
		}
		return
	}
	if queued {
		u.Thumbnails.Notify()
	}
}

func (u *Uploader) writeChunks(ctx context.Context, tenantID, blobID uuid.UUID, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("blob: reopen temp: %w", err)
	}
	defer f.Close()
	buf := make([]byte, store.ChunkSize)
	var seq int32
	for {
		n, err := io.ReadFull(f, buf)
		if err == io.EOF {
			return nil
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			return fmt.Errorf("blob: read temp: %w", err)
		}
		if n > 0 {
			if err := u.appendChunk(ctx, tenantID, blobID, seq, buf[:n]); err != nil {
				return err
			}
			seq++
		}
		if err == io.ErrUnexpectedEOF {
			return nil
		}
	}
}

func (u *Uploader) appendChunk(ctx context.Context, tenantID, blobID uuid.UUID, seq int32, data []byte) error {
	if h := u.hooks; h != nil && h.appendChunk != nil {
		if err := h.appendChunk(tenantID, blobID, seq); err != nil {
			return err
		}
	}
	return u.Store.AppendChunk(ctx, tenantID, blobID, seq, data)
}

func (u *Uploader) completeBlob(ctx context.Context, tenantID, blobID uuid.UUID, chunks int32) error {
	if h := u.hooks; h != nil && h.completeBlob != nil {
		if err := h.completeBlob(tenantID, blobID, chunks); err != nil {
			return err
		}
	}
	return u.Store.CompleteBlob(ctx, tenantID, blobID, chunks)
}

func (u *Uploader) moveCAS(tmpPath string, sum []byte) error {
	if h := u.hooks; h != nil && h.moveCAS != nil {
		if err := h.moveCAS(tmpPath, sum); err != nil {
			return err
		}
	}
	return u.moveIntoCAS(tmpPath, sum)
}

// logger resolves the uploader's logger, falling back to slog.Default so bare
// Uploader callers (no Thumbnails wired) still leave a cleanup failure log.
func (u *Uploader) logger() *slog.Logger {
	if u.Thumbnails != nil && u.Thumbnails.Logger != nil {
		return u.Thumbnails.Logger
	}
	return slog.Default()
}

// abortIncompleteUpload removes the metadata and chunks of an upload that never
// completed, then unlinks the local CAS object only when no other blob row
// (same or another tenant) still names the digest. Cleanup uses a detached,
// bounded context so a canceled request (the common failure trigger) still
// removes the orphan instead of leaving it incomplete forever.
func (u *Uploader) abortIncompleteUpload(ctx context.Context, tenantID, blobID uuid.UUID) {
	cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var (
		aborted store.AbortedBlob
		removed bool
		err     error
	)
	if h := u.hooks; h != nil && h.abortIncomplete != nil {
		aborted, removed, err = h.abortIncomplete(cleanCtx, tenantID, blobID)
	} else {
		aborted, removed, err = u.Store.AbortIncompleteBlob(cleanCtx, tenantID, blobID)
	}
	if err != nil {
		u.logger().Warn("blob abort cleanup failed", "tenant", tenantID, "blob", blobID, "err", err)
		return
	}
	if !removed || aborted.Storage != store.StorageLocalCAS || u.CASDir == "" {
		return
	}
	exists, err := u.Store.CASBlobExists(cleanCtx, aborted.SHA256)
	if exists || err != nil {
		if err != nil {
			u.logger().Warn("blob abort CAS check failed", "tenant", tenantID, "blob", blobID, "err", err)
		}
		return
	}
	path, err := CASPath(u.CASDir, aborted.SHA256)
	if err != nil {
		return
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		u.logger().Warn("blob abort CAS unlink failed", "tenant", tenantID, "blob", blobID, "err", err)
	}
}

func (u *Uploader) moveIntoCAS(tmpPath string, sum []byte) error {
	path, err := CASPath(u.CASDir, sum)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("blob: cas dir: %w", err)
	}
	if _, err := os.Stat(path); err == nil {
		return nil // another upload won the race; content is identical
	}
	if err := os.Rename(tmpPath, path); err != nil {
		// Cross-device rename: fall back to a copy.
		in, err2 := os.Open(tmpPath)
		if err2 != nil {
			return fmt.Errorf("blob: cas open: %w", err)
		}
		defer in.Close()
		out, err2 := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err2 != nil {
			if errors.Is(err2, os.ErrExist) {
				return nil
			}
			return fmt.Errorf("blob: cas create: %w", err2)
		}
		defer out.Close()
		if _, err2 := io.Copy(out, in); err2 != nil {
			return fmt.Errorf("blob: cas copy: %w", err2)
		}
		return nil
	}
	return nil
}
