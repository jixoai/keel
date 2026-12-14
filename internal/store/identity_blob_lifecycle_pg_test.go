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
		if meta.ExpiresAt == nil || meta.ExpiresAt.After(time.Now()) {
			t.Fatalf("blob %s expires_at = %v, want expired mark", blobID, meta.ExpiresAt)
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
