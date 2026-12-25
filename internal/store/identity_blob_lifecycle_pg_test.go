package store

// PostgreSQL parity for the identity-icon blob lifecycle (issue #326). Runs
// only with KEEL_TEST_DSN, like the other real-PG tests.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

func pgIdentityIconBlob(t *testing.T, st *Store, tenant uuid.UUID, mime string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	raw := []byte("pg-icon-blob-" + mime + "-" + uuid.NewString())
	sum := sha256.Sum256(raw)
	id, _, err := st.CreateBlob(ctx, tenant, uuid.New(), sum[:], int64(len(raw)), mime, StoragePGChunked)
	if err != nil {
		t.Fatalf("create blob: %v", err)
	}
	if err := st.AppendChunk(ctx, tenant, id, 0, raw); err != nil {
		t.Fatalf("append chunk: %v", err)
	}
	if err := st.CompleteBlob(ctx, tenant, id, 1); err != nil {
		t.Fatalf("complete blob: %v", err)
	}
	return id
}

func pgRequireBlobExpiry(t *testing.T, st *Store, tenant, blobID uuid.UUID, wantExpired bool) {
	t.Helper()
	meta, err := st.BlobMetaOf(context.Background(), tenant, blobID)
	if err != nil {
		t.Fatalf("read blob %s: %v", blobID, err)
	}
	if wantExpired {
		if meta.ExpiresAt == nil {
			t.Fatalf("blob %s expires_at = nil, want expired mark", blobID)
		}
		return
	}
	if meta.ExpiresAt != nil {
		t.Fatalf("blob %s expires_at = %v, want active (nil)", blobID, meta.ExpiresAt)
	}
}

func TestPGIdentityBlobLifecycleProjectAndBot(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID

	// Project logo: replace, clear and delete each release the old blob.
	first := pgIdentityIconBlob(t, st, tenant, "image/png")
	project, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "PG icon lifecycle",
		Logo: json.RawMessage(`{"fileId":"` + first.String() + `"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	pgRequireBlobExpiry(t, st, tenant, first, false)

	second := pgIdentityIconBlob(t, st, tenant, "image/png")
	project.Logo = json.RawMessage(`{"fileId":"` + second.String() + `"}`)
	if _, err := st.UpdateProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	pgRequireBlobExpiry(t, st, tenant, first, true)
	pgRequireBlobExpiry(t, st, tenant, second, false)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, first); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("replaced project blob = %v, want ErrNoBlob", err)
	}

	if err := st.DeleteProject(ctx, tenant, project.ProjectID); err != nil {
		t.Fatal(err)
	}
	pgRequireBlobExpiry(t, st, tenant, second, true)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, second); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("deleted project blob = %v, want ErrNoBlob", err)
	}

	// Bot avatar: replace and clear release the old image blob.
	avatarA := pgIdentityIconBlob(t, st, tenant, "image/png")
	bot.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarA.String() + `"}`)
	if _, err := st.UpdateBot(ctx, bot, false); err != nil {
		t.Fatal(err)
	}
	pgRequireBlobExpiry(t, st, tenant, avatarA, false)

	avatarB := pgIdentityIconBlob(t, st, tenant, "image/png")
	bot.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarB.String() + `"}`)
	updated, err := st.UpdateBot(ctx, bot, false)
	if err != nil {
		t.Fatal(err)
	}
	pgRequireBlobExpiry(t, st, tenant, avatarA, true)
	pgRequireBlobExpiry(t, st, tenant, avatarB, false)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarA); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("replaced avatar blob = %v, want ErrNoBlob", err)
	}

	updated.Avatar = nil
	if _, err := st.UpdateBot(ctx, updated, false); err != nil {
		t.Fatal(err)
	}
	pgRequireBlobExpiry(t, st, tenant, avatarB, true)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarB); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("cleared avatar blob = %v, want ErrNoBlob", err)
	}

	// A shared blob stays active until the last project references it.
	shared := pgIdentityIconBlob(t, st, tenant, "image/png")
	sharedLogo := json.RawMessage(`{"fileId":"` + shared.String() + `"}`)
	sharedA, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "PG shared A", Logo: sharedLogo,
	})
	if err != nil {
		t.Fatal(err)
	}
	sharedB, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "PG shared B", Logo: sharedLogo,
	})
	if err != nil {
		t.Fatal(err)
	}
	replacement := pgIdentityIconBlob(t, st, tenant, "image/png")
	sharedA.Logo = json.RawMessage(`{"fileId":"` + replacement.String() + `"}`)
	if _, err := st.UpdateProject(ctx, sharedA); err != nil {
		t.Fatal(err)
	}
	pgRequireBlobExpiry(t, st, tenant, shared, false)

	sharedB.Logo = json.RawMessage(`{}`)
	if _, err := st.UpdateProject(ctx, sharedB); err != nil {
		t.Fatal(err)
	}
	pgRequireBlobExpiry(t, st, tenant, shared, true)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, shared); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("shared project blob = %v, want ErrNoBlob", err)
	}
}

func pgSetProjectLogo(t *testing.T, ctx context.Context, tx storage.Tx, tenant, projectID uuid.UUID, logo string) {
	t.Helper()
	if _, err := tx.Exec(ctx,
		`UPDATE projects SET logo = $3::jsonb, updated_at = now()
		  WHERE tenant_id = $1 AND project_id = $2`,
		tenant, projectID, logo); err != nil {
		t.Fatalf("set project logo: %v", err)
	}
	// Match the production write's explicit reference transition so this raw
	// SQL simulation does not leave a stale resource_blobs row for the old logo.
	if err := syncResourceBlobRef(ctx, false, tx, tenant, resourceTypeProject, projectID.String(),
		uuid.Nil, projectLogoBlobID(json.RawMessage(logo))); err != nil {
		t.Fatalf("sync project logo reference: %v", err)
	}
}

// pgIdentitySyncSettled reports whether the sync returned inside the probe
// window. A false means it is blocked on a blob row lock held by the other
// transaction, which is the expected serialization.
func pgIdentitySyncSettled(done <-chan error) (bool, error) {
	select {
	case err := <-done:
		return true, err
	case <-time.After(250 * time.Millisecond):
		return false, nil
	}
}

// TestPGIdentityBlobAttachDetachSerialized reproduces the dangerous ordering:
// an attach transaction updates its project row and retains the blob, then a
// detach transaction updates its own row and checks references before the
// attach commits. Without the blob lock the detach sees no uncommitted attach,
// marks the blob expired, and the attach commits a reference to a reapable
// blob. With the lock the detach waits; after the attach commit it sees the new
// reference and leaves the blob active.
func TestPGIdentityBlobAttachDetachSerialized(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, _ := identityFixture(t, st)
	tenant := account.TenantID

	blobID := pgIdentityIconBlob(t, st, tenant, "image/png")
	target, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "PG attach target", Logo: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "PG detach source",
		Logo: json.RawMessage(`{"fileId":"` + blobID.String() + `"}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	attachTx, err := st.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer attachTx.Rollback(ctx)
	pgSetProjectLogo(t, ctx, attachTx, tenant, target.ProjectID, `{"fileId":"`+blobID.String()+`"}`)
	if err := syncIdentityBlob(ctx, false, attachTx, tenant, uuid.Nil, blobID); err != nil {
		t.Fatalf("attach sync: %v", err)
	}

	detachTx, err := st.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer detachTx.Rollback(ctx)
	pgSetProjectLogo(t, ctx, detachTx, tenant, source.ProjectID, `{}`)
	detachDone := make(chan error, 1)
	go func() {
		detachDone <- syncIdentityBlob(ctx, false, detachTx, tenant, blobID, uuid.Nil)
	}()

	settled, err := pgIdentitySyncSettled(detachDone)
	if settled {
		if err != nil {
			t.Fatalf("detach sync: %v", err)
		}
		t.Fatal("detach completed before the attach transaction committed; blob row lock missing")
	}
	if err := attachTx.Commit(ctx); err != nil {
		t.Fatalf("commit attach: %v", err)
	}
	if err := <-detachDone; err != nil {
		t.Fatalf("detach sync after attach commit: %v", err)
	}
	if err := detachTx.Commit(ctx); err != nil {
		t.Fatalf("commit detach: %v", err)
	}
	pgRequireBlobExpiry(t, st, tenant, blobID, false)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, blobID); err != nil {
		t.Fatalf("attached blob reaped after detach: %v", err)
	}
}

// TestPGIdentityBlobConcurrentLastDetachSerialized pins the opposite ordering:
// two transactions hold the last two references and both remove them. Without
// the blob lock each reference check misses the other's uncommitted removal and
// neither writer marks the blob expired (a permanent leak). With the lock the
// second writer runs after the first commit, sees zero references, and marks
// the blob expired.
func TestPGIdentityBlobConcurrentLastDetachSerialized(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, _ := identityFixture(t, st)
	tenant := account.TenantID

	blobID := pgIdentityIconBlob(t, st, tenant, "image/png")
	logo := json.RawMessage(`{"fileId":"` + blobID.String() + `"}`)
	first, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "PG last detach A", Logo: logo,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "PG last detach B", Logo: logo,
	})
	if err != nil {
		t.Fatal(err)
	}

	firstTx, err := st.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer firstTx.Rollback(ctx)
	pgSetProjectLogo(t, ctx, firstTx, tenant, first.ProjectID, `{}`)
	if err := syncIdentityBlob(ctx, false, firstTx, tenant, blobID, uuid.Nil); err != nil {
		t.Fatalf("first detach sync: %v", err)
	}

	secondTx, err := st.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer secondTx.Rollback(ctx)
	pgSetProjectLogo(t, ctx, secondTx, tenant, second.ProjectID, `{}`)
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- syncIdentityBlob(ctx, false, secondTx, tenant, blobID, uuid.Nil)
	}()

	settled, err := pgIdentitySyncSettled(secondDone)
	if settled {
		if err != nil {
			t.Fatalf("second detach sync: %v", err)
		}
		t.Fatal("second detach completed before the first transaction committed; blob row lock missing")
	}
	if err := firstTx.Commit(ctx); err != nil {
		t.Fatalf("commit first detach: %v", err)
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second detach sync after first commit: %v", err)
	}
	if err := secondTx.Commit(ctx); err != nil {
		t.Fatalf("commit second detach: %v", err)
	}
	pgRequireBlobExpiry(t, st, tenant, blobID, true)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, blobID); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("last-detached blob = %v, want ErrNoBlob", err)
	}
}
