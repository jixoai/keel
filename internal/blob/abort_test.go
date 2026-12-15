package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

func newBlobSQLiteStore(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "blob-abort.db")
	st, err := store.Open(context.Background(), store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func newBlobTenant(t *testing.T, st *store.Store) uuid.UUID {
	t.Helper()
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(context.Background(), tenant, "blob-abort"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	return tenant
}

func TestPutAbortOnAppendChunkFailure(t *testing.T) {
	ctx := context.Background()
	st := newBlobSQLiteStore(t)
	tenant := newBlobTenant(t, st)
	up := &Uploader{Store: st, CASDir: t.TempDir(), TempDir: t.TempDir(), PGThreshold: 1 << 20}
	var createdID uuid.UUID
	up.hooks = &uploadHooks{
		afterCreate: func(_, id uuid.UUID) { createdID = id },
		appendChunk: func(_, _ uuid.UUID, seq int32) error {
			if seq == 1 {
				return errors.New("injected append chunk failure")
			}
			return nil
		},
	}
	data := bytes.Repeat([]byte("a"), 2*store.ChunkSize)
	_, _, err := up.PutDetailed(ctx, tenant, "image/png", bytes.NewReader(data))
	if err == nil || !strings.Contains(err.Error(), "injected append chunk failure") {
		t.Fatalf("Put err = %v, want injected append failure", err)
	}
	if createdID == uuid.Nil {
		t.Fatal("afterCreate hook was not called")
	}
	if _, err := st.BlobMetaOf(ctx, tenant, createdID); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("blob meta after abort = %v, want ErrNoBlob", err)
	}
	if _, err := st.ReadChunkAt(ctx, tenant, createdID, 0); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("chunk after abort = %v, want ErrNoBlob", err)
	}
}

func TestPutAbortOnCompleteBlobFailureRemovesCAS(t *testing.T) {
	ctx := context.Background()
	st := newBlobSQLiteStore(t)
	tenant := newBlobTenant(t, st)
	casDir := t.TempDir()
	up := &Uploader{Store: st, CASDir: casDir, TempDir: t.TempDir(), PGThreshold: 1}
	var createdID uuid.UUID
	up.hooks = &uploadHooks{
		afterCreate: func(_, id uuid.UUID) { createdID = id },
		completeBlob: func(_, _ uuid.UUID, _ int32) error {
			return errors.New("injected complete failure")
		},
	}
	data := []byte("cas-object-bytes")
	_, _, err := up.PutDetailed(ctx, tenant, "image/png", bytes.NewReader(data))
	if err == nil || !strings.Contains(err.Error(), "injected complete failure") {
		t.Fatalf("Put err = %v, want injected complete failure", err)
	}
	if createdID == uuid.Nil {
		t.Fatal("afterCreate hook was not called")
	}
	if _, err := st.BlobMetaOf(ctx, tenant, createdID); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("blob meta after abort = %v, want ErrNoBlob", err)
	}
	sum := sha256.Sum256(data)
	path, err := CASPath(casDir, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("CAS orphan survives abort: stat err = %v", err)
	}
	if exists, err := st.CASBlobExists(ctx, sum[:]); err != nil || exists {
		t.Fatalf("CASBlobExists after abort = %v err=%v, want false nil", exists, err)
	}
}

func TestPutAbortOnCASMoveFailure(t *testing.T) {
	ctx := context.Background()
	st := newBlobSQLiteStore(t)
	tenant := newBlobTenant(t, st)
	casDir := t.TempDir()
	up := &Uploader{Store: st, CASDir: casDir, TempDir: t.TempDir(), PGThreshold: 1}
	var createdID uuid.UUID
	up.hooks = &uploadHooks{
		afterCreate: func(_, id uuid.UUID) { createdID = id },
		moveCAS: func(_ string, sum []byte) error {
			path, err := CASPath(casDir, sum)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte("partial-cas"), 0o644); err != nil {
				return err
			}
			return errors.New("injected CAS move failure after partial write")
		},
	}
	data := []byte("cas-move-failure-bytes")
	_, _, err := up.PutDetailed(ctx, tenant, "image/png", bytes.NewReader(data))
	if err == nil || !strings.Contains(err.Error(), "injected CAS move failure") {
		t.Fatalf("Put err = %v, want injected CAS move failure", err)
	}
	if createdID == uuid.Nil {
		t.Fatal("afterCreate hook was not called")
	}
	if _, err := st.BlobMetaOf(ctx, tenant, createdID); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("blob meta after abort = %v, want ErrNoBlob", err)
	}
	sum := sha256.Sum256(data)
	path, err := CASPath(casDir, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("partial CAS file survives abort: stat err = %v", err)
	}
	if exists, err := st.CASBlobExists(ctx, sum[:]); err != nil || exists {
		t.Fatalf("CASBlobExists after abort = %v err=%v, want false nil", exists, err)
	}
}

func TestPutAbortOnCompleteBlobFailureRemovesChunks(t *testing.T) {
	ctx := context.Background()
	st := newBlobSQLiteStore(t)
	tenant := newBlobTenant(t, st)
	up := &Uploader{Store: st, CASDir: t.TempDir(), TempDir: t.TempDir(), PGThreshold: 1 << 20}
	var createdID uuid.UUID
	up.hooks = &uploadHooks{
		afterCreate: func(_, id uuid.UUID) { createdID = id },
		completeBlob: func(_, _ uuid.UUID, _ int32) error {
			return errors.New("injected complete failure")
		},
	}
	data := bytes.Repeat([]byte("d"), store.ChunkSize+7)
	_, _, err := up.PutDetailed(ctx, tenant, "image/png", bytes.NewReader(data))
	if err == nil || !strings.Contains(err.Error(), "injected complete failure") {
		t.Fatalf("Put err = %v, want injected complete failure", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, createdID); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("blob meta after abort = %v, want ErrNoBlob", err)
	}
	if _, err := st.ReadChunkAt(ctx, tenant, createdID, 0); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("chunk after abort = %v, want ErrNoBlob", err)
	}
}

func TestPutAbortOnCanceledContext(t *testing.T) {
	st := newBlobSQLiteStore(t)
	tenant := newBlobTenant(t, st)
	up := &Uploader{Store: st, CASDir: t.TempDir(), TempDir: t.TempDir(), PGThreshold: 1 << 20}
	ctx, cancel := context.WithCancel(context.Background())
	var createdID uuid.UUID
	up.hooks = &uploadHooks{
		afterCreate: func(_, id uuid.UUID) { createdID = id },
		appendChunk: func(_, _ uuid.UUID, _ int32) error {
			cancel()
			return context.Canceled
		},
	}
	data := bytes.Repeat([]byte("c"), store.ChunkSize+10)
	if _, _, err := up.PutDetailed(ctx, tenant, "image/png", bytes.NewReader(data)); err == nil {
		t.Fatal("Put succeeded, want canceled context error")
	}
	if createdID == uuid.Nil {
		t.Fatal("afterCreate hook was not called")
	}
	if _, err := st.BlobMetaOf(context.Background(), tenant, createdID); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("blob meta after canceled abort = %v, want ErrNoBlob", err)
	}
	if _, err := st.ReadChunkAt(context.Background(), tenant, createdID, 0); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("chunk after canceled abort = %v, want ErrNoBlob", err)
	}
}

func TestPutConcurrentSameSHAFailureKeepsSuccessfulBlob(t *testing.T) {
	ctx := context.Background()
	st := newBlobSQLiteStore(t)
	tenant := newBlobTenant(t, st)
	up := &Uploader{Store: st, CASDir: t.TempDir(), TempDir: t.TempDir(), PGThreshold: 1 << 20}
	reached := make(chan uuid.UUID, 1)
	release := make(chan struct{})
	var once sync.Once
	up.hooks = &uploadHooks{
		completeBlob: func(_, blobID uuid.UUID, _ int32) error {
			first := false
			once.Do(func() { first = true })
			if !first {
				return nil
			}
			reached <- blobID
			<-release
			return errors.New("injected complete failure")
		},
	}
	type result struct {
		meta    store.BlobMeta
		created bool
		err     error
	}
	data := []byte("same-content-concurrent")
	aCh := make(chan result, 1)
	go func() {
		m, c, e := up.PutDetailed(ctx, tenant, "image/png", bytes.NewReader(data))
		aCh <- result{m, c, e}
	}()
	var failedID uuid.UUID
	select {
	case failedID = <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("first upload never reached CompleteBlob")
	}
	bCh := make(chan result, 1)
	go func() {
		m, c, e := up.PutDetailed(ctx, tenant, "image/png", bytes.NewReader(data))
		bCh <- result{m, c, e}
	}()
	time.Sleep(60 * time.Millisecond)
	close(release)
	a := <-aCh
	b := <-bCh
	if a.err == nil {
		t.Fatal("failing upload returned nil error")
	}
	if b.err != nil {
		t.Fatalf("concurrent upload failed: %v", b.err)
	}
	if !b.meta.Complete || b.meta.BlobID == failedID {
		t.Fatalf("successful meta = %+v, failed id = %s", b.meta, failedID)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, b.meta.BlobID); err != nil {
		t.Fatalf("successful blob disappeared: %v", err)
	}
	if dataNow, err := st.ReadChunkAt(ctx, tenant, b.meta.BlobID, 0); err != nil || !bytes.Equal(dataNow, data) {
		t.Fatalf("successful chunk = %q err=%v", dataNow, err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, failedID); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("failed blob after abort = %v, want ErrNoBlob", err)
	}
}

func TestAbortKeepsCASSharedByOtherTenant(t *testing.T) {
	ctx := context.Background()
	st := newBlobSQLiteStore(t)
	tenantA := newBlobTenant(t, st)
	tenantB := newBlobTenant(t, st)
	casDir := t.TempDir()
	data := bytes.Repeat([]byte("shared-cas"), 64)
	upB := &Uploader{Store: st, CASDir: casDir, TempDir: t.TempDir(), PGThreshold: 1}
	success, err := upB.Put(ctx, tenantB, "image/png", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("successful tenant upload: %v", err)
	}
	upA := &Uploader{Store: st, CASDir: casDir, TempDir: t.TempDir(), PGThreshold: 1}
	var failedID uuid.UUID
	upA.hooks = &uploadHooks{
		afterCreate: func(_, id uuid.UUID) { failedID = id },
		completeBlob: func(_, _ uuid.UUID, _ int32) error {
			return errors.New("injected complete failure")
		},
	}
	if _, _, err := upA.PutDetailed(ctx, tenantA, "image/png", bytes.NewReader(data)); err == nil {
		t.Fatal("failing tenant upload succeeded")
	}
	metaB, err := st.BlobMetaOf(ctx, tenantB, success.BlobID)
	if err != nil || !metaB.Complete {
		t.Fatalf("successful tenant blob = %+v err=%v", metaB, err)
	}
	if _, err := st.BlobMetaOf(ctx, tenantA, failedID); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("failed tenant blob after abort = %v, want ErrNoBlob", err)
	}
	sum := sha256.Sum256(data)
	path, err := CASPath(casDir, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("successful tenant CAS file deleted: %v", err)
	}
}

func seedIncompleteBlob(t *testing.T, st *store.Store, tenant uuid.UUID, data []byte, age time.Duration) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	sum := sha256.Sum256(data)
	id := uuid.New()
	created, existing, err := st.CreateBlob(ctx, tenant, id, sum[:], int64(len(data)), "image/png", store.StoragePGChunked)
	if err != nil || existing || created != id {
		t.Fatalf("seed create blob = %s existing=%v err=%v", created, existing, err)
	}
	if err := st.AppendChunk(ctx, tenant, id, 0, data); err != nil {
		t.Fatalf("seed append chunk: %v", err)
	}
	old := time.Now().Add(-age).UnixMicro()
	err = st.TenantTransaction(ctx, tenant, func(tx storage.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE blobs SET created_at = ?1 WHERE tenant_id = ?2 AND blob_id = ?3`,
			old, tenant.String(), id.String())
		return err
	})
	if err != nil {
		t.Fatalf("age incomplete blob: %v", err)
	}
	return id
}

func TestPutReclaimsStaleIncompleteRow(t *testing.T) {
	ctx := context.Background()
	st := newBlobSQLiteStore(t)
	tenant := newBlobTenant(t, st)
	data := []byte("stale-incomplete-content")
	staleID := seedIncompleteBlob(t, st, tenant, data, staleIncompleteUploadAge+time.Minute)
	up := &Uploader{Store: st, CASDir: t.TempDir(), TempDir: t.TempDir(), PGThreshold: 1 << 20}
	meta, created, err := up.PutDetailed(ctx, tenant, "image/png", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Put after stale row: %v", err)
	}
	if !created || !meta.Complete || meta.BlobID == staleID {
		t.Fatalf("meta = %+v created=%v, want a fresh complete blob != %s", meta, created, staleID)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, staleID); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("stale row after reclaim = %v, want ErrNoBlob", err)
	}
	if _, err := st.ReadChunkAt(ctx, tenant, staleID, 0); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("stale chunk after reclaim = %v, want ErrNoBlob", err)
	}
	if got, err := st.ReadChunkAt(ctx, tenant, meta.BlobID, 0); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("fresh blob chunk = %q err=%v", got, err)
	}
}

func TestPutKeepsFreshIncompleteRowUntouched(t *testing.T) {
	ctx := context.Background()
	st := newBlobSQLiteStore(t)
	tenant := newBlobTenant(t, st)
	data := []byte("fresh-incomplete-content")
	freshID := seedIncompleteBlob(t, st, tenant, data, 0)
	up := &Uploader{Store: st, CASDir: t.TempDir(), TempDir: t.TempDir(), PGThreshold: 1 << 20}
	start := time.Now()
	_, _, err := up.PutDetailed(ctx, tenant, "image/png", bytes.NewReader(data))
	if !errors.Is(err, store.ErrIncompleteBlob) {
		t.Fatalf("Put err = %v, want ErrIncompleteBlob", err)
	}
	if time.Since(start) < existingUploadLimit {
		t.Fatalf("Put returned after %v, want wait >= %v", time.Since(start), existingUploadLimit)
	}
	meta, err := st.BlobMetaOf(ctx, tenant, freshID)
	if err != nil || meta.Complete {
		t.Fatalf("fresh row after wait: meta=%+v err=%v, want present incomplete", meta, err)
	}
	if got, err := st.ReadChunkAt(ctx, tenant, freshID, 0); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("fresh chunk after wait = %q err=%v", got, err)
	}
}

func TestAbortCleanupLogsWithBareUploader(t *testing.T) {
	ctx := context.Background()
	st := newBlobSQLiteStore(t)
	tenant := newBlobTenant(t, st)
	up := &Uploader{Store: st, CASDir: t.TempDir(), TempDir: t.TempDir(), PGThreshold: 1 << 20}
	up.hooks = &uploadHooks{
		appendChunk: func(_, _ uuid.UUID, _ int32) error {
			return errors.New("injected append failure")
		},
		abortIncomplete: func(context.Context, uuid.UUID, uuid.UUID) (store.AbortedBlob, bool, error) {
			return store.AbortedBlob{}, false, errors.New("injected abort failure")
		},
	}
	var buf bytes.Buffer
	oldLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(oldLogger)
	data := bytes.Repeat([]byte("e"), store.ChunkSize+5)
	_, _, err := up.PutDetailed(ctx, tenant, "image/png", bytes.NewReader(data))
	if err == nil || !strings.Contains(err.Error(), "injected append failure") {
		t.Fatalf("Put err = %v, want injected append failure", err)
	}
	if !strings.Contains(buf.String(), "blob abort cleanup failed") {
		t.Fatalf("cleanup failure was not logged: %q", buf.String())
	}
}
