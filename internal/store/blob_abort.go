package store

import (
	"context"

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

	return s.sqlite.abortIncompleteBlob(ctx, tenantID, blobID)

}
