//go:build sqlite

package store

// AddRefTx inside a caller's tenant transaction: the SAVEPOINT form must record
// exactly the refs AddRef records, stay healthy after a rejected reference, and
// leave neither the ref nor the counter behind when the outer transaction rolls
// back.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// sqliteBlobRefTester creates a complete (or incomplete) blob and reads back its
// ref bookkeeping.
func sqliteRefCounts(t *testing.T, st *Store, tenant, blobID uuid.UUID) (meta BlobMeta, rows int64) {
	t.Helper()
	var err error
	meta, err = st.BlobMetaOf(context.Background(), tenant, blobID)
	if err != nil {
		t.Fatalf("blob meta: %v", err)
	}
	if err := st.TenantRead(context.Background(), tenant, func(q TenantQuerier) error {
		return q.QueryRow(context.Background(),
			`SELECT count(*) FROM blob_refs WHERE tenant_id = $1 AND blob_id = $2`,
			tenant.String(), blobID.String()).Scan(&rows)
	}); err != nil {
		t.Fatalf("count blob refs: %v", err)
	}
	return meta, rows
}

func sqliteCompleteBlob(t *testing.T, st *Store, tenant uuid.UUID, complete bool) uuid.UUID {
	t.Helper()
	blobID := uuid.New()
	// The sha256 column is UNIQUE per tenant; a per-blob digest keeps every
	// fixture distinct without hashing the body.
	sha := make([]byte, 32)
	for i, b := range []byte(blobID.String()) {
		sha[i%32] ^= b
	}
	if _, _, err := st.CreateBlob(context.Background(), tenant, blobID, sha, 4, "image/png", StorageLocalCAS); err != nil {
		t.Fatalf("create blob: %v", err)
	}
	if err := st.AppendChunk(context.Background(), tenant, blobID, 0, []byte("abcd")); err != nil {
		t.Fatalf("append chunk: %v", err)
	}
	if complete {
		if err := st.CompleteBlob(context.Background(), tenant, blobID, 4); err != nil {
			t.Fatalf("complete blob: %v", err)
		}
	}
	return blobID
}

func TestSQLiteAddRefTxMatchesAddRef(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "addreftx.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	// Complete blob: the SAVEPOINT form records one ref and one counter tick.
	blobID := sqliteCompleteBlob(t, st, tenant, true)
	if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		return st.AddRefTx(ctx, tx.Tx, tenant, blobID, session, 7)
	}); err != nil {
		t.Fatalf("AddRefTx complete blob: %v", err)
	}
	if meta, rows := sqliteRefCounts(t, st, tenant, blobID); meta.RefCount != 1 || rows != 1 {
		t.Fatalf("after AddRefTx = refCount %d rows %d, want 1/1", meta.RefCount, rows)
	}

	// The same (blob, session, seq) through AddRef is a no-op: the two forms
	// share one admission rule.
	if err := st.AddRef(ctx, tenant, blobID, session, 7); err != nil {
		t.Fatalf("AddRef replayed ref: %v", err)
	}
	if meta, rows := sqliteRefCounts(t, st, tenant, blobID); meta.RefCount != 1 || rows != 1 {
		t.Fatalf("after replayed AddRef = refCount %d rows %d, want 1/1", meta.RefCount, rows)
	}

	// An incomplete blob admits nothing through either form, and the caller's
	// transaction stays usable afterwards.
	incomplete := sqliteCompleteBlob(t, st, tenant, false)
	err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		if err := st.AddRefTx(ctx, tx.Tx, tenant, incomplete, session, 8); err != nil {
			return err
		}
		// A second statement after the rejected ref proves the savepoint
		// rollback left the outer transaction healthy.
		var one int64
		return tx.QueryRow(ctx, `SELECT 1`).Scan(&one)
	})
	if err != nil {
		t.Fatalf("AddRefTx incomplete blob + follow-up: %v", err)
	}
	if _, rows := sqliteRefCounts(t, st, tenant, incomplete); rows != 0 {
		t.Fatalf("incomplete blob refs = %d, want 0", rows)
	}

	// A foreign tenant's blob admits nothing either.
	other := uuid.New()
	if err := st.CreateTenant(ctx, other, "addreftx-other"); err != nil {
		t.Fatalf("create other tenant: %v", err)
	}
	foreignBlob := sqliteCompleteBlob(t, st, other, true)
	if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		return st.AddRefTx(ctx, tx.Tx, tenant, foreignBlob, session, 9)
	}); err != nil {
		t.Fatalf("AddRefTx foreign blob: %v", err)
	}
	if _, rows := sqliteRefCounts(t, st, other, foreignBlob); rows != 0 {
		t.Fatalf("foreign blob refs = %d, want 0", rows)
	}

	// An outer rollback discards the savepoint's work: neither the ref nor the
	// counter remains (the event it belonged to never committed).
	rollbackBlob := sqliteCompleteBlob(t, st, tenant, true)
	err = st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		if err := st.AddRefTx(ctx, tx.Tx, tenant, rollbackBlob, session, 10); err != nil {
			return err
		}
		return errRollbackForTest
	})
	if err == nil {
		t.Fatal("expected the sentinel rollback error")
	}
	if meta, rows := sqliteRefCounts(t, st, tenant, rollbackBlob); meta.RefCount != 0 || rows != 0 {
		t.Fatalf("after outer rollback = refCount %d rows %d, want 0/0", meta.RefCount, rows)
	}

	// A nil transaction is a typed refusal, never a panic or a silent write.
	if err := st.AddRefTx(ctx, nil, tenant, blobID, session, 11); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("AddRefTx nil tx = %v, want ErrUnsupported", err)
	}
}

// errRollbackForTest is the sentinel that ends a tenant transaction with a
// deliberate failure.
var errRollbackForTest = storage.ErrNotFound
