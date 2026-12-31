// Non-token usage facts. Token accounting has exactly one home, usage_ledger
// (usage.go); this file records the byte dimensions the ledger has no column
// for: image bytes and total storage bytes a tenant placed. There is
// deliberately no price, amount or currency column anywhere in this schema —
// prices live in contracts, the runtime records objective quantities only.
package store

import (
	"context"

	"time"

	"github.com/google/uuid"
)

// Usage kinds of a byte event.
const (
	// UsageImageBytes is the byte size of an image blob a tenant stored.
	UsageImageBytes = "image_bytes"
	// UsageStorageBytes is the byte size of any blob a tenant stored. An image
	// upload records both rows (image_bytes for the image dimension,
	// storage_bytes for the storage dimension).
	UsageStorageBytes = "storage_bytes"
)

// ValidUsageKind reports whether kind is a known byte-usage dimension.
func ValidUsageKind(kind string) bool {
	return kind == UsageImageBytes || kind == UsageStorageBytes
}

// ByteUsageRecord is one objective byte event.
//
// DedupeKey makes recording idempotent (the same blob recorded twice counts
// once); an empty key means "always a new fact" and is reserved for callers
// that have no natural identity. SessionID and BlobID are optional context,
// never part of the identity.
type ByteUsageRecord struct {
	TenantID  uuid.UUID
	Kind      string
	Quantity  int64
	Source    string
	SessionID *uuid.UUID
	BlobID    *uuid.UUID
	DedupeKey string
}

// AppendByteUsage records one byte event. It reports whether a new row was
// written: a duplicate dedupe key is idempotent and returns false.
func (s *Store) AppendByteUsage(ctx context.Context, record ByteUsageRecord) (bool, error) {

	return s.sqlite.appendByteUsage(ctx, record)

}

// ByteUsageQuery filters an aggregation. A zero Since/Until means "unbounded";
// an empty Kind means "every kind".
type ByteUsageQuery struct {
	TenantID uuid.UUID
	Kind     string
	Since    time.Time
	Until    time.Time
}

// ByteUsageTotals is one aggregation group (kind) or, when Kind is empty, the
// per-kind breakdown.
type ByteUsageTotals struct {
	TenantID uuid.UUID
	Kind     string
	Entries  int64
	Bytes    int64
}

// SumByteUsage aggregates the byte events by kind, optionally narrowed to a
// time window. The tenant id is always required.
func (s *Store) SumByteUsage(ctx context.Context, query ByteUsageQuery) ([]ByteUsageTotals, error) {

	return s.sqlite.sumByteUsage(ctx, query)

}

// TenantStoredBytes reports the tenant's current stored bytes (the storage
// quota input): the sum of blob row sizes. An upload counts once its metadata
// row exists, whether or not it is complete; deleting a blob releases its
// quota. It is a live measurement, not a ledger sum, which a monotonic counter
// could not express.
func (s *Store) TenantStoredBytes(ctx context.Context, tenantID uuid.UUID) (int64, error) {

	return s.sqlite.tenantStoredBytes(ctx, tenantID)

}

// TenantQuota is the per-tenant quota row the process edge enforces. Storage is
// a ceiling on TenantStoredBytes; the stream and bandwidth limits bound what
// one tenant may hold open and consume. Zero means unlimited in every field.
type TenantQuota struct {
	TenantID     uuid.UUID
	Streams      int
	BytesPerSec  int64
	StorageBytes int64
}

// GetTenantQuota reads the quota row. A missing tenant is ErrNoTenant, so an
// unknown tenant is a 404/401 rather than a zero quota that admits everything.
func (s *Store) GetTenantQuota(ctx context.Context, tenantID uuid.UUID) (TenantQuota, error) {

	return s.sqlite.getTenantQuota(ctx, tenantID)

}

// SetTenantQuota writes the quota dimensions this table owns. A negative value
// is rejected; zero means unlimited. The run-concurrency and event-rate budgets
// are NOT here: they live in the tenant configuration document
// (host.QuotaConfig) so there is exactly one quota vocabulary per dimension.
func (s *Store) SetTenantQuota(ctx context.Context, tenantID uuid.UUID, streams int, bytesPerSec, storageBytes int64) error {

	return s.sqlite.setTenantQuota(ctx, tenantID, streams, bytesPerSec, storageBytes)

}
