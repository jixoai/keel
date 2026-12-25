package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestSQLiteAbortIncompleteBlob(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "blob-abort.db"))
	tenant, _ := mustCreateSQLiteScope(t, st)
	other := uuid.New()
	if _, err := st.CreateTenantReport(ctx, other, "other"); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("incomplete-upload"))
	blobID := uuid.New()
	if id, existing, err := st.CreateBlob(ctx, tenant, blobID, sum[:], 12, "image/png", StoragePGChunked); err != nil || existing || id != blobID {
		t.Fatalf("create blob = %s existing=%v err=%v", id, existing, err)
	}
	if err := st.AppendChunk(ctx, tenant, blobID, 0, []byte("incomplete-upload")); err != nil {
		t.Fatal(err)
	}

	// Another tenant's id is not ours to abort.
	if _, removed, err := st.AbortIncompleteBlob(ctx, other, blobID); err != nil || removed {
		t.Fatalf("cross-tenant abort: removed=%v err=%v, want false nil", removed, err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, blobID); err != nil {
		t.Fatalf("cross-tenant abort touched the row: %v", err)
	}

	aborted, removed, err := st.AbortIncompleteBlob(ctx, tenant, blobID)
	if err != nil || !removed {
		t.Fatalf("abort incomplete: removed=%v err=%v", removed, err)
	}
	if !bytes.Equal(aborted.SHA256, sum[:]) || aborted.Storage != StoragePGChunked {
		t.Fatalf("aborted = %+v", aborted)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, blobID); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("blob meta after abort err = %v, want ErrNoBlob", err)
	}
	if _, err := st.ReadChunkAt(ctx, tenant, blobID, 0); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("chunk after abort err = %v, want ErrNoBlob", err)
	}
	// A second abort is an idempotent no-op.
	if _, again, err := st.AbortIncompleteBlob(ctx, tenant, blobID); err != nil || again {
		t.Fatalf("second abort: removed=%v err=%v, want false nil", again, err)
	}

	// A complete (deduped) object is never aborted.
	completeID := uuid.New()
	completeSum := sha256.Sum256([]byte("complete-object"))
	if _, _, err := st.CreateBlob(ctx, tenant, completeID, completeSum[:], 16, "image/png", StoragePGChunked); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendChunk(ctx, tenant, completeID, 0, []byte("complete-object")); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteBlob(ctx, tenant, completeID, 1); err != nil {
		t.Fatal(err)
	}
	if _, removed, err := st.AbortIncompleteBlob(ctx, tenant, completeID); err != nil || removed {
		t.Fatalf("complete abort: removed=%v err=%v, want false nil", removed, err)
	}
	if meta, err := st.BlobMetaOf(ctx, tenant, completeID); err != nil || !meta.Complete {
		t.Fatalf("complete blob after abort: meta=%+v err=%v", meta, err)
	}
	if data, err := st.ReadChunkAt(ctx, tenant, completeID, 0); err != nil || string(data) != "complete-object" {
		t.Fatalf("complete chunk after abort = %q err=%v", data, err)
	}
}

func TestPostgresAbortIncompleteBlob(t *testing.T) {
	if os.Getenv("KEEL_TEST_DSN") == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st := readyTestStore(t)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "blob-abort-pg"); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("pg-incomplete"))
	blobID := uuid.New()
	if id, existing, err := st.CreateBlob(ctx, tenant, blobID, sum[:], 13, "image/png", StoragePGChunked); err != nil || existing || id != blobID {
		t.Fatalf("create blob = %s existing=%v err=%v", id, existing, err)
	}
	if err := st.AppendChunk(ctx, tenant, blobID, 0, []byte("pg-incomplete")); err != nil {
		t.Fatal(err)
	}
	aborted, removed, err := st.AbortIncompleteBlob(ctx, tenant, blobID)
	if err != nil || !removed {
		t.Fatalf("abort incomplete: removed=%v err=%v", removed, err)
	}
	if !bytes.Equal(aborted.SHA256, sum[:]) || aborted.Storage != StoragePGChunked {
		t.Fatalf("aborted = %+v", aborted)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, blobID); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("blob meta after abort = %v, want ErrNoBlob", err)
	}
}
