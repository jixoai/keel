package store

// Regression for the review finding that ReleaseExpired checked a thumbnail's
// resource references before taking its row lock. An in-flight identity attach
// can insert a resource reference between the check and the delete; the sweep
// must instead SKIP LOCKED the thumbnail, reap the parent, and leave the
// avatar's blob/reference intact.

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPGReleaseExpiredSkipsLockedThumbnailResource(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID

	parent := pgIdentityIconBlob(t, st, tenant, "image/png")
	thumb := pgIdentityIconBlob(t, st, tenant, "image/png")
	if _, err := st.PoolForTest().Exec(ctx,
		`UPDATE blobs SET thumb_status = 'ready', thumb_blob_id = $3, thumb_updated_at = now()
		  WHERE tenant_id = $1 AND blob_id = $2`,
		tenant, parent, thumb); err != nil {
		t.Fatalf("set parent thumbnail: %v", err)
	}
	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(ctx, tenant, parent, &past); err != nil || !ok {
		t.Fatalf("expire parent: ok=%v err=%v", ok, err)
	}

	// Hold the thumbnail lock in an in-flight first attach, as the identity
	// write does before inserting resource_blobs.
	tx, err := st.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL idle_in_transaction_session_timeout = 0"); err != nil {
		t.Fatalf("relax idle timeout: %v", err)
	}
	oldAvatar, err := botAvatarBlobInTx(ctx, false, tx, tenant, bot.ID)
	if err != nil {
		t.Fatalf("lock bot avatar: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE bots SET avatar = $3::jsonb, updated_at = now()
		  WHERE tenant_id = $1 AND bot_id = $2`,
		tenant, bot.ID, `{"kind":"image","fileId":"`+thumb.String()+`"}`); err != nil {
		t.Fatalf("update bot avatar: %v", err)
	}
	if err := syncIdentityResourceBlob(ctx, false, tx, tenant, resourceTypeBot, bot.ID, oldAvatar, thumb); err != nil {
		t.Fatalf("sync thumbnail attach: %v", err)
	}

	sweepDone := make(chan error, 1)
	go func() { _, err := st.ReleaseExpired(ctx, 100); sweepDone <- err }()
	select {
	case err := <-sweepDone:
		if err != nil {
			t.Fatalf("concurrent sweep: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sweep blocked on a locked thumbnail; FOR UPDATE SKIP LOCKED is missing")
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit thumbnail attach: %v", err)
	}

	if _, err := st.BlobMetaOf(ctx, tenant, parent); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("expired thumbnail parent = %v, want ErrNoBlob", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, thumb); err != nil {
		t.Fatalf("locked thumbnail was reaped despite in-flight attach: %v", err)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != thumb.String() {
		t.Fatalf("thumbnail resource ref = %q, want %s", got, thumb)
	}
	stored, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatalf("read bot after thumbnail attach: %v", err)
	}
	if got := botAvatarBlobID(stored.Avatar); got != thumb {
		t.Fatalf("bot avatar after thumbnail attach names %s, want %s", got, thumb)
	}
}
