package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// AbortedBlob is the metadata an aborted upload removed. The uploader uses it
// to remove a local CAS object only when no other blob row still names the
// digest; the CAS directory is shared across tenants.
type AbortedBlob struct {
	SHA256  []byte
	Storage int16
}

// AbortIncompleteBlob removes an unfinished upload's metadata and chunks in one
// tenant-scoped transaction. It deletes only the named row while that row is
// still incomplete (complete=false) and unreferenced (ref_count=0): a row a
// concurrent uploader completed, a deduped completed object, or another
// tenant's row is never touched. The second result reports whether a row was
// actually removed.
func (s *Store) AbortIncompleteBlob(ctx context.Context, tenantID, blobID uuid.UUID) (AbortedBlob, bool, error) {
	if s.sqlite != nil {
		return s.sqlite.abortIncompleteBlob(ctx, tenantID, blobID)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AbortedBlob{}, false, fmt.Errorf("store: abort blob: %w", err)
	}
	defer tx.Rollback(ctx)

	var out AbortedBlob
	err = tx.QueryRow(ctx,
		`SELECT sha256, storage_kind FROM blobs
		 WHERE tenant_id = $1 AND blob_id = $2 AND NOT complete AND ref_count = 0
		 FOR UPDATE`, tenantID, blobID).Scan(&out.SHA256, &out.Storage)
	if errors.Is(err, ErrNotFound) {
		return AbortedBlob{}, false, nil
	}
	if err != nil {
		return AbortedBlob{}, false, fmt.Errorf("store: abort blob: select: %w", err)
	}
	for _, statement := range []string{
		`DELETE FROM blob_refs WHERE tenant_id = $1 AND blob_id = $2`,
		`DELETE FROM blob_chunks WHERE tenant_id = $1 AND blob_id = $2`,
		`DELETE FROM blobs WHERE tenant_id = $1 AND blob_id = $2 AND NOT complete AND ref_count = 0`,
	} {
		if _, err := tx.Exec(ctx, statement, tenantID, blobID); err != nil {
			return AbortedBlob{}, false, fmt.Errorf("store: abort blob: delete: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return AbortedBlob{}, false, fmt.Errorf("store: abort blob: commit: %w", err)
	}
	return out, true, nil
}
