//go:build sqlite

package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

// sqliteBlobExec runs a test-only statement against one tenant file inside a
// scoped write transaction; the tenant guard rejects an unscoped write.
func sqliteBlobExec(t *testing.T, st *Store, tenant uuid.UUID, statement string, args ...any) {
	t.Helper()
	err := sqliteBackendOf(t, st).withTenantWrite(context.Background(), tenant, func(tx *sqliteadapter.Tx) error {
		_, err := tx.Exec(context.Background(), statement, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", statement, err)
	}
}

func sqliteBlobInt(t *testing.T, st *Store, tenant uuid.UUID, statement string, args ...any) int64 {
	t.Helper()
	db, release, err := sqliteBackendOf(t, st).tenantDB(context.Background(), tenant)
	if err != nil {
		t.Fatalf("tenant db: %v", err)
	}
	defer release()
	var n int64
	if err := db.QueryRow(context.Background(), statement, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", statement, err)
	}
	return n
}

func TestSQLiteBlobRoundTripChunkingAndUsage(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "blobs.db")
	st := openSQLiteTestStore(t, path)
	tenant, session := mustCreateSQLiteScope(t, st)

	data := []byte("aaabbbccc")
	sum := sha256.Sum256(data)
	blobID := uuid.New()
	created, existing, err := st.CreateBlob(ctx, tenant, blobID, sum[:], int64(len(data)), "image/png", StoragePGChunked)
	if err != nil || created != blobID || existing {
		t.Fatalf("create blob = %s existing=%v err=%v", created, existing, err)
	}
	// Content dedupe is per tenant: the same sha256 returns the first id.
	duplicate, existing, err := st.CreateBlob(ctx, tenant, uuid.New(), sum[:], 9, "image/png", StoragePGChunked)
	if err != nil || duplicate != blobID || !existing {
		t.Fatalf("dedupe create = %s existing=%v err=%v", duplicate, existing, err)
	}
	for seq, chunk := range [][]byte{[]byte("aaa"), []byte("bbb"), []byte("ccc")} {
		if err := st.AppendChunk(ctx, tenant, blobID, int32(seq), chunk); err != nil {
			t.Fatalf("append chunk %d: %v", seq, err)
		}
	}
	// A retried chunk is idempotent.
	if err := st.AppendChunk(ctx, tenant, blobID, 1, []byte("BBB")); err != nil {
		t.Fatalf("retry chunk: %v", err)
	}

	meta, err := st.BlobMetaOf(ctx, tenant, blobID)
	if err != nil {
		t.Fatalf("blob meta: %v", err)
	}
	if meta.Complete || meta.Chunks != 3 || meta.RefCount != 0 || meta.Size != 9 ||
		meta.Mime != "image/png" || meta.Storage != StoragePGChunked || meta.Lane != LaneSmall ||
		!meta.CreatedAt.After(time.Now().Add(-time.Hour)) {
		t.Fatalf("meta = %+v", meta)
	}

	batch, err := st.ReadChunkBatch(ctx, tenant, blobID, 0, 2, nil)
	if err != nil || batch.From != 0 || string(batch.Data) != "aaabbb" {
		t.Fatalf("read batch = %+v err=%v", batch, err)
	}
	batch, err = st.ReadChunkBatch(ctx, tenant, blobID, 2, 1, nil)
	if err != nil || string(batch.Data) != "ccc" {
		t.Fatalf("read last batch = %+v err=%v", batch, err)
	}
	// n outside (0,16] clamps to one chunk, mirroring the PostgreSQL reader.
	batch, err = st.ReadChunkBatch(ctx, tenant, blobID, 0, 99, nil)
	if err != nil || string(batch.Data) != "aaa" {
		t.Fatalf("clamped batch = %+v err=%v", batch, err)
	}
	chunk, err := st.ReadChunkAt(ctx, tenant, blobID, 1)
	if err != nil || string(chunk) != "bbb" {
		t.Fatalf("read chunk at 1 = %q err=%v", chunk, err)
	}
	if _, err := st.ReadChunkAt(ctx, tenant, blobID, 9); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("missing chunk = %v, want ErrNoBlob", err)
	}

	if err := st.CompleteBlob(ctx, tenant, blobID, 3); err != nil {
		t.Fatalf("complete blob: %v", err)
	}
	if err := st.CompleteBlob(ctx, tenant, blobID, 3); err != nil {
		t.Fatalf("repeat complete blob: %v", err)
	}
	if err := st.CompleteBlob(ctx, tenant, uuid.New(), 1); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("complete missing blob = %v, want ErrNoBlob", err)
	}
	meta, err = st.BlobMetaOf(ctx, tenant, blobID)
	if err != nil || !meta.Complete {
		t.Fatalf("completed meta = %+v err=%v", meta, err)
	}
	if stored, err := st.TenantStoredBytes(ctx, tenant); err != nil || stored != 9 {
		t.Fatalf("stored bytes = %d err=%v, want 9", stored, err)
	}

	// CompleteBlob records storage_bytes and, for image/*, image_bytes once.
	totals, err := st.SumByteUsage(ctx, ByteUsageQuery{TenantID: tenant})
	if err != nil || len(totals) != 2 {
		t.Fatalf("usage totals = %+v err=%v", totals, err)
	}
	for _, total := range totals {
		if total.Entries != 1 || total.Bytes != 9 {
			t.Fatalf("usage total %+v, want 1 entry of 9 bytes", total)
		}
	}
	// Manual usage rows keep the dedupe key idempotent.
	blobRef := blobID
	if added, err := st.AppendByteUsage(ctx, ByteUsageRecord{
		TenantID: tenant, Kind: UsageStorageBytes, Quantity: 5, Source: "test",
		BlobID: &blobRef, DedupeKey: "manual-1",
	}); err != nil || !added {
		t.Fatalf("append usage = %v err=%v", added, err)
	}
	if added, err := st.AppendByteUsage(ctx, ByteUsageRecord{
		TenantID: tenant, Kind: UsageStorageBytes, Quantity: 5, Source: "test",
		BlobID: &blobRef, DedupeKey: "manual-1",
	}); err != nil || added {
		t.Fatalf("duplicate usage = %v err=%v, want false", added, err)
	}
	totals, err = st.SumByteUsage(ctx, ByteUsageQuery{TenantID: tenant, Kind: UsageStorageBytes})
	if err != nil || len(totals) != 1 || totals[0].Entries != 2 || totals[0].Bytes != 14 {
		t.Fatalf("storage usage = %+v err=%v, want 2 entries / 14 bytes", totals, err)
	}
	if totals, err := st.SumByteUsage(ctx, ByteUsageQuery{TenantID: tenant, Since: time.Now().Add(time.Hour)}); err != nil || len(totals) != 0 {
		t.Fatalf("future usage window = %+v err=%v", totals, err)
	}

	// Lane class and CAS existence.
	largeSum := sha256.Sum256([]byte("large"))
	largeID := uuid.New()
	if _, _, err := st.CreateBlob(ctx, tenant, largeID, largeSum[:], 1<<20, "application/pdf", StorageLocalCAS); err != nil {
		t.Fatalf("create large blob: %v", err)
	}
	largeMeta, err := st.BlobMetaOf(ctx, tenant, largeID)
	if err != nil || largeMeta.Lane != LaneLarge || largeMeta.Storage != StorageLocalCAS {
		t.Fatalf("large meta = %+v err=%v", largeMeta, err)
	}
	if exists, err := st.CASBlobExists(ctx, largeSum[:]); err != nil || !exists {
		t.Fatalf("cas exists = %v err=%v", exists, err)
	}
	if exists, err := st.CASBlobExists(ctx, sum[:]); err != nil || exists {
		t.Fatalf("pg-chunked digest reported as CAS = %v err=%v", exists, err)
	}

	// Restart durability for metadata and chunks.
	st.Close()
	st = openSQLiteTestStore(t, path)
	meta, err = st.BlobMetaOf(ctx, tenant, blobID)
	if err != nil || !meta.Complete || meta.Chunks != 3 {
		t.Fatalf("meta after restart = %+v err=%v", meta, err)
	}
	chunk, err = st.ReadChunkAt(ctx, tenant, blobID, 2)
	if err != nil || string(chunk) != "ccc" {
		t.Fatalf("chunk after restart = %q err=%v", chunk, err)
	}
	_ = session
}

func TestSQLiteBlobRefsAndExpirySweep(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "blob-refs.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	sum := sha256.Sum256([]byte("expiring"))
	blobID := uuid.New()
	if _, _, err := st.CreateBlob(ctx, tenant, blobID, sum[:], 8, "image/png", StoragePGChunked); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendChunk(ctx, tenant, blobID, 0, []byte("expiring")); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteBlob(ctx, tenant, blobID, 1); err != nil {
		t.Fatal(err)
	}
	// A reference is one row per event seq and increments the counter once.
	for i := 0; i < 2; i++ {
		if err := st.AddRef(ctx, tenant, blobID, session, 7); err != nil {
			t.Fatalf("add ref: %v", err)
		}
	}
	meta, err := st.BlobMetaOf(ctx, tenant, blobID)
	if err != nil || meta.RefCount != 1 {
		t.Fatalf("ref count after duplicate event = %+v err=%v, want 1", meta, err)
	}
	// A different event seq is a second reference.
	if err := st.AddRef(ctx, tenant, blobID, session, 8); err != nil {
		t.Fatal(err)
	}
	if refs := sqliteBlobInt(t, st, tenant,
		`SELECT ref_count FROM blobs WHERE tenant_id=$1 AND blob_id=$2`,
		tenant.String(), blobID.String()); refs != 2 {
		t.Fatalf("ref_count = %d, want 2", refs)
	}
	// An incomplete or foreign blob admits no reference.
	incompleteID := uuid.New()
	incompleteSum := sha256.Sum256([]byte("incomplete"))
	if _, _, err := st.CreateBlob(ctx, tenant, incompleteID, incompleteSum[:], 10, "image/png", StoragePGChunked); err != nil {
		t.Fatal(err)
	}
	if err := st.AddRef(ctx, tenant, incompleteID, session, 1); err != nil {
		t.Fatalf("add ref to incomplete blob: %v", err)
	}
	if refs := sqliteBlobInt(t, st, tenant,
		`SELECT ref_count FROM blobs WHERE tenant_id=$1 AND blob_id=$2`,
		tenant.String(), incompleteID.String()); refs != 0 {
		t.Fatalf("incomplete ref_count = %d, want 0", refs)
	}
	if err := st.AddRef(ctx, tenant, uuid.New(), session, 1); err != nil {
		t.Fatalf("add ref to unknown blob = %v, want nil", err)
	}

	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(ctx, tenant, blobID, &past); err != nil || !ok {
		t.Fatalf("expire blob: ok=%v err=%v", ok, err)
	}
	if swept, err := st.ReleaseExpired(ctx, 100); err != nil || len(swept) != 0 {
		t.Fatalf("sweep referenced blob = %+v err=%v, want none", swept, err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, blobID); err != nil {
		t.Fatalf("referenced blob disappeared: %v", err)
	}

	// Remove the two references directly (there is no public unref), then the
	// next sweep reaps metadata, refs and chunks.
	sqliteBlobExec(t, st, tenant,
		`DELETE FROM blob_refs WHERE tenant_id=$1 AND blob_id=$2`,
		tenant.String(), blobID.String())
	sqliteBlobExec(t, st, tenant,
		`UPDATE blobs SET ref_count = 0 WHERE tenant_id=$1 AND blob_id=$2`,
		tenant.String(), blobID.String())
	swept, err := st.ReleaseExpired(ctx, 100)
	if err != nil || len(swept) != 1 || swept[0].BlobID != blobID {
		t.Fatalf("sweep = %+v err=%v", swept, err)
	}
	if len(swept[0].CASRefs()) != 1 || swept[0].CASRefs()[0].Storage != StoragePGChunked {
		t.Fatalf("cas refs = %+v", swept[0].CASRefs())
	}
	if _, err := st.BlobMetaOf(ctx, tenant, blobID); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("blob after sweep = %v, want ErrNoBlob", err)
	}
	if chunks := sqliteBlobInt(t, st, tenant,
		`SELECT count(*) FROM blob_chunks WHERE tenant_id=$1 AND blob_id=$2`,
		tenant.String(), blobID.String()); chunks != 0 {
		t.Fatalf("chunks after sweep = %d", chunks)
	}
	if again, err := st.ReleaseExpired(ctx, 100); err != nil || len(again) != 0 {
		t.Fatalf("second sweep = %+v err=%v", again, err)
	}
	if exists, err := st.CASBlobExists(ctx, sum[:]); err != nil || exists {
		t.Fatalf("cas exists after sweep = %v err=%v", exists, err)
	}
}

func TestSQLiteThumbnailLifecycleAndSharedThumbnailSweep(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "thumbs.db"))
	tenant, _ := mustCreateSQLiteScope(t, st)

	upload := func(name string, size int64, mime string) uuid.UUID {
		t.Helper()
		sum := sha256.Sum256([]byte(name))
		id := uuid.New()
		if _, _, err := st.CreateBlob(ctx, tenant, id, sum[:], size, mime, StoragePGChunked); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if err := st.AppendChunk(ctx, tenant, id, 0, []byte(name)); err != nil {
			t.Fatalf("chunk %s: %v", name, err)
		}
		if err := st.CompleteBlob(ctx, tenant, id, 1); err != nil {
			t.Fatalf("complete %s: %v", name, err)
		}
		return id
	}

	parent := upload("parent", 6, "image/png")
	if ok, err := st.MarkThumbPending(ctx, tenant, parent); err != nil || !ok {
		t.Fatalf("mark pending = %v err=%v", ok, err)
	}
	if ok, err := st.MarkThumbPending(ctx, tenant, parent); err != nil || ok {
		t.Fatalf("repeat mark pending = %v err=%v, want false", ok, err)
	}
	jobs, err := st.PendingThumbnails(ctx, 10)
	if err != nil || len(jobs) != 1 || jobs[0].BlobID != parent || jobs[0].TenantID != tenant {
		t.Fatalf("pending thumbnails = %+v err=%v", jobs, err)
	}
	thumb := upload("thumb", 5, "image/png")
	if ok, err := st.SetThumbReady(ctx, tenant, parent, thumb); err != nil || !ok {
		t.Fatalf("set ready = %v err=%v", ok, err)
	}
	if ok, err := st.SetThumbReady(ctx, tenant, parent, thumb); err != nil || ok {
		t.Fatalf("repeat set ready = %v err=%v, want false", ok, err)
	}
	meta, err := st.BlobMetaOf(ctx, tenant, parent)
	if err != nil || meta.ThumbStatus != ThumbReady || meta.ThumbBlobID == nil || *meta.ThumbBlobID != thumb {
		t.Fatalf("ready meta = %+v err=%v", meta, err)
	}
	if jobs, err := st.PendingThumbnails(ctx, 10); err != nil || len(jobs) != 0 {
		t.Fatalf("pending after ready = %+v err=%v", jobs, err)
	}
	// Non-images, unfinished uploads and terminal failures never queue.
	pdf := upload("doc", 3, "application/pdf")
	if ok, err := st.MarkThumbPending(ctx, tenant, pdf); err != nil || ok {
		t.Fatalf("pdf mark pending = %v err=%v, want false", ok, err)
	}
	unfinishedSum := sha256.Sum256([]byte("unfinished"))
	unfinished := uuid.New()
	if _, _, err := st.CreateBlob(ctx, tenant, unfinished, unfinishedSum[:], 4, "image/png", StoragePGChunked); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.MarkThumbPending(ctx, tenant, unfinished); err != nil || ok {
		t.Fatalf("unfinished mark pending = %v err=%v, want false", ok, err)
	}
	failed := upload("failed", 7, "image/jpeg")
	if ok, err := st.MarkThumbPending(ctx, tenant, failed); err != nil || !ok {
		t.Fatalf("failed mark pending = %v err=%v", ok, err)
	}
	if ok, err := st.SetThumbFailed(ctx, tenant, failed); err != nil || !ok {
		t.Fatalf("set failed = %v err=%v", ok, err)
	}
	if ok, err := st.SetThumbReady(ctx, tenant, failed, uuid.New()); err != nil || ok {
		t.Fatalf("ready after failed = %v err=%v, want false", ok, err)
	}
	if ok, err := st.MarkThumbPending(ctx, tenant, failed); err != nil || ok {
		t.Fatalf("re-mark failed = %v err=%v, want false", ok, err)
	}

	// A shared thumbnail is not reaped while a parent outside the batch points
	// at it; its reaped parent keeps no thumbnail reference.
	secondParent := upload("second-parent", 8, "image/png")
	if ok, err := st.MarkThumbPending(ctx, tenant, secondParent); err != nil || !ok {
		t.Fatalf("second parent pending = %v err=%v", ok, err)
	}
	if ok, err := st.SetThumbReady(ctx, tenant, secondParent, thumb); err != nil || !ok {
		t.Fatalf("second parent ready = %v err=%v", ok, err)
	}
	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(ctx, tenant, parent, &past); err != nil || !ok {
		t.Fatalf("expire parent: ok=%v err=%v", ok, err)
	}
	swept, err := st.ReleaseExpired(ctx, 100)
	if err != nil || len(swept) != 1 || swept[0].BlobID != parent || swept[0].ThumbBlobID != nil {
		t.Fatalf("shared-thumb sweep = %+v err=%v, want only parent without thumbnail", swept, err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, thumb); err != nil {
		t.Fatalf("shared thumbnail disappeared: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, parent); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("parent after sweep = %v, want ErrNoBlob", err)
	}

	// Expiring every remaining parent and the thumbnail reaps them together.
	for _, id := range []uuid.UUID{secondParent, thumb} {
		if ok, err := st.SetBlobExpiry(ctx, tenant, id, &past); err != nil || !ok {
			t.Fatalf("expire %s: ok=%v err=%v", id, ok, err)
		}
	}
	swept, err = st.ReleaseExpired(ctx, 100)
	if err != nil {
		t.Fatalf("final sweep: %v", err)
	}
	reaped := map[uuid.UUID]ExpiredBlob{}
	for _, victim := range swept {
		reaped[victim.BlobID] = victim
	}
	secondVictim, ok := reaped[secondParent]
	if !ok || secondVictim.ThumbBlobID == nil || *secondVictim.ThumbBlobID != thumb {
		t.Fatalf("final sweep victims = %+v, want second parent with its thumbnail", swept)
	}
	if len(secondVictim.CASRefs()) != 2 {
		t.Fatalf("reaped parent cas refs = %+v, want parent + thumbnail", secondVictim.CASRefs())
	}
	for _, id := range []uuid.UUID{secondParent, thumb} {
		if _, err := st.BlobMetaOf(ctx, tenant, id); !errors.Is(err, ErrNoBlob) {
			t.Fatalf("blob %s after final sweep = %v, want ErrNoBlob", id, err)
		}
	}
}

func TestSQLiteBlobTenantIsolationAndRefusals(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "blob-isolation.db"))
	tenantA, sessionA := mustCreateSQLiteScope(t, st)
	tenantB, sessionB := mustCreateSQLiteScope(t, st)

	data := []byte("isolation")
	sum := sha256.Sum256(data)
	blobA := uuid.New()
	if _, _, err := st.CreateBlob(ctx, tenantA, blobA, sum[:], int64(len(data)), "image/png", StorageLocalCAS); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendChunk(ctx, tenantA, blobA, 0, data); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteBlob(ctx, tenantA, blobA, 1); err != nil {
		t.Fatal(err)
	}
	// Dedupe is per tenant: tenant B stores its own row for the same digest.
	blobB := uuid.New()
	createdB, existing, err := st.CreateBlob(ctx, tenantB, blobB, sum[:], int64(len(data)), "image/png", StorageLocalCAS)
	if err != nil || createdB != blobB || existing {
		t.Fatalf("tenant B create = %s existing=%v err=%v", createdB, existing, err)
	}
	if err := st.AppendChunk(ctx, tenantB, blobB, 0, data); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteBlob(ctx, tenantB, blobB, 1); err != nil {
		t.Fatal(err)
	}

	// Cross-tenant reads and writes see nothing / refuse.
	if _, err := st.BlobMetaOf(ctx, tenantB, blobA); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("foreign blob meta = %v, want ErrNoBlob", err)
	}
	if _, err := st.ReadChunkAt(ctx, tenantB, blobA, 0); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("foreign chunk = %v, want ErrNoBlob", err)
	}
	if batch, err := st.ReadChunkBatch(ctx, tenantB, blobA, 0, 1, nil); err != nil || len(batch.Data) != 0 {
		t.Fatalf("foreign batch = %+v err=%v, want empty", batch, err)
	}
	if err := st.CompleteBlob(ctx, tenantB, blobA, 1); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("foreign complete = %v, want ErrNoBlob", err)
	}
	if err := st.AppendChunk(ctx, tenantB, blobA, 5, []byte("x")); err != nil {
		t.Fatalf("foreign append chunk = %v, want a no-op insert", err)
	}
	if ok, err := st.SetThumbReady(ctx, tenantB, blobA, uuid.New()); err != nil || ok {
		t.Fatalf("foreign set thumb ready = %v err=%v, want false", ok, err)
	}
	if ok, err := st.SetBlobExpiry(ctx, tenantB, blobA, nil); err != nil || ok {
		t.Fatalf("foreign set expiry = %v err=%v, want false", ok, err)
	}
	if err := st.AddRef(ctx, tenantB, blobA, sessionB, 1); err != nil {
		t.Fatalf("foreign add ref = %v, want nil (no admission)", err)
	}

	// Each tenant's storage and usage is its own.
	if stored, err := st.TenantStoredBytes(ctx, tenantA); err != nil || stored != int64(len(data)) {
		t.Fatalf("tenant A stored = %d err=%v", stored, err)
	}
	if stored, err := st.TenantStoredBytes(ctx, tenantB); err != nil || stored != int64(len(data)) {
		t.Fatalf("tenant B stored = %d err=%v", stored, err)
	}
	totalsA, err := st.SumByteUsage(ctx, ByteUsageQuery{TenantID: tenantA})
	if err != nil || len(totalsA) != 2 {
		t.Fatalf("tenant A usage = %+v err=%v", totalsA, err)
	}
	// The CAS check is global by design (the directory is shared): the digest
	// tenant A stored is present, as PostgreSQL would report.
	if exists, err := st.CASBlobExists(ctx, sum[:]); err != nil || !exists {
		t.Fatalf("global cas exists = %v err=%v", exists, err)
	}

	// Unknown tenants fail typed and never create a file.
	unknown := uuid.New()
	if _, _, err := st.CreateBlob(ctx, unknown, uuid.New(), sum[:], 1, "image/png", StoragePGChunked); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("create for unknown tenant = %v, want ErrNoTenant", err)
	}
	if _, err := st.BlobMetaOf(ctx, unknown, blobA); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("meta for unknown tenant = %v, want ErrNoTenant", err)
	}
	if _, err := st.TenantStoredBytes(ctx, unknown); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("stored bytes for unknown tenant = %v, want ErrNoTenant", err)
	}
	if _, err := st.BlobMetaOf(ctx, uuid.Nil, blobA); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("nil tenant meta = %v, want ErrNoTenant", err)
	}

	// Input validation mirrors the PostgreSQL method.
	if _, err := st.AppendByteUsage(ctx, ByteUsageRecord{TenantID: uuid.Nil, Kind: UsageStorageBytes}); err == nil {
		t.Fatal("usage without tenant succeeded")
	}
	if _, err := st.AppendByteUsage(ctx, ByteUsageRecord{TenantID: tenantA, Kind: "unknown"}); err == nil {
		t.Fatal("unknown usage kind succeeded")
	}
	if _, err := st.AppendByteUsage(ctx, ByteUsageRecord{TenantID: tenantA, Kind: UsageStorageBytes, Quantity: -1}); err == nil {
		t.Fatal("negative usage succeeded")
	}
	_ = sessionA
}

func TestSQLiteBlobConcurrentRefsAndDedupe(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "blob-concurrency.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	sum := sha256.Sum256([]byte("shared"))
	blobID := uuid.New()
	if _, _, err := st.CreateBlob(ctx, tenant, blobID, sum[:], 6, "image/png", StoragePGChunked); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendChunk(ctx, tenant, blobID, 0, []byte("shared")); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteBlob(ctx, tenant, blobID, 1); err != nil {
		t.Fatal(err)
	}

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers*3)
	ids := make(chan uuid.UUID, workers)

	// Distinct event seqs: every call adds one reference.
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(seq int64) {
			defer wg.Done()
			if err := st.AddRef(ctx, tenant, blobID, session, seq+1); err != nil {
				errs <- err
			}
		}(int64(i))
	}
	wg.Wait()
	if refs := sqliteBlobInt(t, st, tenant,
		`SELECT ref_count FROM blobs WHERE tenant_id=$1 AND blob_id=$2`,
		tenant.String(), blobID.String()); refs != workers {
		t.Fatalf("ref_count = %d, want %d", refs, workers)
	}

	// The same event seq from many writers is one reference.
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := st.AddRef(ctx, tenant, blobID, session, 1000); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	if refs := sqliteBlobInt(t, st, tenant,
		`SELECT ref_count FROM blobs WHERE tenant_id=$1 AND blob_id=$2`,
		tenant.String(), blobID.String()); refs != workers+1 {
		t.Fatalf("ref_count after duplicate seq = %d, want %d", refs, workers+1)
	}

	// Concurrent dedupe inserts converge on one row and one id.
	newSum := sha256.Sum256([]byte("dedupe-race"))
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, _, err := st.CreateBlob(ctx, tenant, uuid.New(), newSum[:], 11, "image/png", StoragePGChunked)
			if err != nil {
				errs <- err
				return
			}
			ids <- id
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent blob operation: %v", err)
	}
	close(ids)
	var first uuid.UUID
	for id := range ids {
		if first == uuid.Nil {
			first = id
		}
		if id != first {
			t.Fatalf("dedupe returned two ids: %s and %s", first, id)
		}
	}
	if rows := sqliteBlobInt(t, st, tenant,
		`SELECT count(*) FROM blobs WHERE tenant_id=$1 AND sha256=$2`,
		tenant.String(), newSum[:]); rows != 1 {
		t.Fatalf("dedupe rows = %d, want 1", rows)
	}
}
