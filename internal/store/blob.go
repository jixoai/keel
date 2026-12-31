package store

import (
	"context"
	"crypto/sha256"
	"errors"

	"hash"
	"io"

	"time"

	"github.com/google/uuid"
)

// ChunkSize is the fixed size of a blob chunk row. 64KiB is the sweet spot from
// the PG benchmark: big enough that a 1MB image is 16 rows, small enough that a
// streaming read never materialises more than one chunk per row.
const ChunkSize = 64 << 10

// Storage kinds.
const (
	StoragePGChunked int16 = 1
	StorageLocalCAS  int16 = 2
)

// Lane classes: small responses get the fast lane, large ones are shaped.
const (
	LaneSmall int16 = 1
	LaneLarge int16 = 2
)

// BlobMeta is the metadata a stream needs before reading any bytes.
type BlobMeta struct {
	TenantID  uuid.UUID
	BlobID    uuid.UUID
	SHA256    []byte
	Size      int64
	Mime      string
	Storage   int16
	Lane      int16
	Complete  bool
	Chunks    int32
	RefCount  int32
	CreatedAt time.Time
	ExpiresAt *time.Time
	// Thumbnail lifecycle (keel-ga §5): none | pending | ready | failed.
	// ThumbBlobID is set only when ThumbStatus == ThumbReady.
	ThumbStatus string
	ThumbBlobID *uuid.UUID
}

// Thumbnail status values. `none` means "this blob is not an image the
// thumbnailer handles" (or it predates the column), not "queued": only
// `pending` is claimed by the generator.
const (
	ThumbNone    = "none"
	ThumbPending = "pending"
	ThumbReady   = "ready"
	ThumbFailed  = "failed"
)

// ErrNoBlob is returned when a blob does not exist for the tenant.
var ErrNoBlob = errors.New("store: blob not found")

// ErrIncompleteBlob is returned when reading a blob whose upload never finished.
var ErrIncompleteBlob = errors.New("store: blob incomplete")

// CreateBlob reserves metadata for a blob. When the same tenant already holds
// the same sha256, the existing blob_id is returned with existing=true and no
// new rows are written (content dedupe).
func (s *Store) CreateBlob(ctx context.Context, tenantID uuid.UUID, blobID uuid.UUID, sum []byte, size int64, mime string, storage int16) (uuid.UUID, bool, error) {

	return s.sqlite.createBlob(ctx, tenantID, blobID, sum, size, mime, storage)

}

// AppendChunk writes one chunk. Chunks must be written in order; a retry of the
// same seq is idempotent.
func (s *Store) AppendChunk(ctx context.Context, tenantID, blobID uuid.UUID, seq int32, data []byte) error {

	return s.sqlite.appendChunk(ctx, tenantID, blobID, seq, data)

}

// CompleteBlob marks an upload finished and records the blob's byte usage
// (spec: tenancy-quotas / 计量事件: 图片字节、存储字节).
//
// Both facts are objective quantities of the stored object, so they are
// recorded at the moment the object becomes readable rather than when a request
// claimed to be sending one. The dedupe key is the blob id: a retried
// completion records nothing new, and a content-deduped upload (same sha256,
// same blob id) counts once.
//
// There is no price column anywhere in this path: prices live in contracts.
//
// Two statements in one transaction rather than one data-modifying CTE: a CTE
// that both updates `blobs` and inserts into `tenant_usage` can deadlock under
// concurrent uploads (the insert's unique-index probe and the update's row lock
// are taken in an order PostgreSQL does not fix for you — observed as a 40P01
// under parallel test packages). Updating first, then reading the row, gives a
// single deterministic lock order per blob.
func (s *Store) CompleteBlob(ctx context.Context, tenantID, blobID uuid.UUID, chunks int32) error {

	return s.sqlite.completeBlob(ctx, tenantID, blobID, chunks)

	// A blob that does not exist records nothing: metering follows the
	// object, never a request that claimed to finish one.

}

// BlobMetaOf reads blob metadata.
func (s *Store) BlobMetaOf(ctx context.Context, tenantID, blobID uuid.UUID) (BlobMeta, error) {

	return s.sqlite.blobMetaOf(ctx, tenantID, blobID)

}

// ChunkBatch is one keyset-page read: the bytes of chunks [fromSeq, fromSeq+len).
type ChunkBatch struct {
	From int32
	Data []byte // concatenated chunk bytes
}

// ReadChunkBatch reads up to n chunks starting at fromSeq (inclusive) into dst
// (dst[:0] is used as the accumulator, so a pooled buffer can be reused). The
// bytes are copied out of the driver's buffers before the connection is released, so
// the caller may write them slowly without pinning a backend.
func (s *Store) ReadChunkBatch(ctx context.Context, tenantID, blobID uuid.UUID, fromSeq int32, n int, dst []byte) (ChunkBatch, error) {

	return s.sqlite.readChunkBatch(ctx, tenantID, blobID, fromSeq, n, dst)

}

// ReadChunkAt reads a single chunk (for random access / small previews).
func (s *Store) ReadChunkAt(ctx context.Context, tenantID, blobID uuid.UUID, seq int32) ([]byte, error) {

	return s.sqlite.readChunkAt(ctx, tenantID, blobID, seq)

}

// HashReader wraps an io.Reader and computes sha256 as it is consumed. It is
// used by the upload path so the digest is known without a second pass.
type HashReader struct {
	R io.Reader
	H hash.Hash
	N int64
}

// NewHashReader returns a sha256-tracking reader.
func NewHashReader(r io.Reader) *HashReader {
	return &HashReader{R: r, H: sha256.New()}
}

func (h *HashReader) Read(p []byte) (int, error) {
	n, err := h.R.Read(p)
	if n > 0 {
		h.H.Write(p[:n])
		h.N += int64(n)
	}
	return n, err
}

// Sum returns the digest.
func (h *HashReader) Sum() []byte { return h.H.Sum(nil) }
