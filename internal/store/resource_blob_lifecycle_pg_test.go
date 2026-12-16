package store

// Explicit identity-blob references (issue #139) on PostgreSQL: lifecycle
// parity with the SQLite test plus deterministic TOCTOU tests for avatar
// replacement vs retention sweep and Bot delete vs avatar write. Runs only
// with KEEL_TEST_DSN, like the other real-PG tests.

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func pgResourceBlobID(t *testing.T, st *Store, tenant uuid.UUID, resourceType, resourceID string) string {
	t.Helper()
	var id string
	err := st.PoolForTest().QueryRow(context.Background(),
		`SELECT COALESCE((
		     SELECT blob_id::text FROM resource_blobs
		      WHERE tenant_id = $1 AND resource_type = $2 AND resource_id = $3), '')`,
		tenant, resourceType, resourceID).Scan(&id)
	if err != nil {
		t.Fatalf("read resource_blobs row (%s %s): %v", resourceType, resourceID, err)
	}
	return id
}

func pgResourceBlobCount(t *testing.T, st *Store, tenant uuid.UUID) int64 {
	t.Helper()
	var count int64
	if err := st.PoolForTest().QueryRow(context.Background(),
		`SELECT count(*) FROM resource_blobs WHERE tenant_id = $1`, tenant).Scan(&count); err != nil {
		t.Fatalf("count resource_blobs: %v", err)
	}
	return count
}

func TestPGResourceBlobLifecycleBotAvatar(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, profile, bot := identityFixture(t, st)
	tenant := account.TenantID
	past := time.Now().Add(-time.Hour)

	// Live avatar survives an aggressive retention sweep even after the blob was
	// marked expired post-attach.
	avatarA := pgIdentityIconBlob(t, st, tenant, "image/png")
	bot.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarA.String() + `"}`)
	updated, err := st.UpdateBot(ctx, bot, false)
	if err != nil {
		t.Fatalf("attach avatar A: %v", err)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != avatarA.String() {
		t.Fatalf("bot resource_blobs row = %q, want %s", got, avatarA)
	}
	if ok, err := st.SetBlobExpiry(ctx, tenant, avatarA, &past); err != nil || !ok {
		t.Fatalf("mark live avatar expired: ok=%v err=%v", ok, err)
	}
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep live avatar: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarA); err != nil {
		t.Fatalf("live avatar blob was reaped: %v", err)
	}

	// Replacement releases the old reference and keeps the new avatar live.
	avatarB := pgIdentityIconBlob(t, st, tenant, "image/png")
	updated.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarB.String() + `"}`)
	if _, err := st.UpdateBot(ctx, updated, false); err != nil {
		t.Fatalf("replace avatar A with B: %v", err)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != avatarB.String() {
		t.Fatalf("replaced bot resource_blobs row = %q, want %s", got, avatarB)
	}
	pgRequireBlobExpiry(t, st, tenant, avatarA, true)
	pgRequireBlobExpiry(t, st, tenant, avatarB, false)
	if ok, err := st.SetBlobExpiry(ctx, tenant, avatarB, &past); err != nil || !ok {
		t.Fatalf("mark replaced avatar expired: ok=%v err=%v", ok, err)
	}
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep replaced avatar: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarA); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("replaced avatar blob A = %v, want ErrNoBlob", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarB); err != nil {
		t.Fatalf("current avatar B was reaped: %v", err)
	}

	// Clearing removes the reference and makes B collectable.
	cleared, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatalf("read bot before clear: %v", err)
	}
	cleared.Avatar = nil
	if _, err := st.UpdateBot(ctx, cleared, false); err != nil {
		t.Fatalf("clear avatar: %v", err)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != "" {
		t.Fatalf("cleared bot resource_blobs row = %q, want none", got)
	}
	pgRequireBlobExpiry(t, st, tenant, avatarB, true)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep cleared avatar: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarB); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("cleared avatar blob B = %v, want ErrNoBlob", err)
	}

	// Deleting the Bot releases the image avatar reference.
	avatarC := pgIdentityIconBlob(t, st, tenant, "image/png")
	cleared.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarC.String() + `"}`)
	if _, err := st.UpdateBot(ctx, cleared, false); err != nil {
		t.Fatalf("attach avatar C before delete: %v", err)
	}
	if err := st.DeleteBot(ctx, tenant, bot.ID); err != nil {
		t.Fatalf("delete bot: %v", err)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != "" {
		t.Fatalf("deleted bot resource_blobs row = %q, want none", got)
	}
	pgRequireBlobExpiry(t, st, tenant, avatarC, true)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep deleted bot avatar: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarC); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("deleted bot avatar blob C = %v, want ErrNoBlob", err)
	}

	// Shared blob across a project logo and two Bot avatars stays live until the
	// last reference is gone.
	shared := pgIdentityIconBlob(t, st, tenant, "image/png")
	sharedDoc := json.RawMessage(`{"kind":"image","fileId":"` + shared.String() + `"}`)
	project, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "PG shared logo",
		Logo: json.RawMessage(`{"fileId":"` + shared.String() + `"}`),
	})
	if err != nil {
		t.Fatalf("create project with shared logo: %v", err)
	}
	firstBot, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "pg-shared-one", Name: "Shared One", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness: json.RawMessage(`{}`), Avatar: sharedDoc,
	})
	if err != nil {
		t.Fatalf("create first shared bot: %v", err)
	}
	secondBot, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "pg-shared-two", Name: "Shared Two", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness: json.RawMessage(`{}`), Avatar: sharedDoc,
	})
	if err != nil {
		t.Fatalf("create second shared bot: %v", err)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeProject, project.ProjectID.String()); got != shared.String() {
		t.Fatalf("project resource_blobs row = %q, want %s", got, shared)
	}
	for _, id := range []string{firstBot.ID, secondBot.ID} {
		if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, id); got != shared.String() {
			t.Fatalf("bot %s resource_blobs row = %q, want %s", id, got, shared)
		}
	}
	if ok, err := st.SetBlobExpiry(ctx, tenant, shared, &past); err != nil || !ok {
		t.Fatalf("mark shared blob expired: ok=%v err=%v", ok, err)
	}
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep shared blob: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, shared); err != nil {
		t.Fatalf("shared blob reaped while three identity documents own it: %v", err)
	}

	project.Logo = json.RawMessage(`{}`)
	if _, err := st.UpdateProject(ctx, project); err != nil {
		t.Fatalf("clear shared project logo: %v", err)
	}
	if ok, err := st.SetBlobExpiry(ctx, tenant, shared, &past); err != nil || !ok {
		t.Fatalf("re-mark shared blob expired: ok=%v err=%v", ok, err)
	}
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep shared blob after project clear: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, shared); err != nil {
		t.Fatalf("shared blob reaped while one Bot still owns it: %v", err)
	}

	first, err := st.GetBot(ctx, tenant, firstBot.ID)
	if err != nil {
		t.Fatalf("read first shared bot: %v", err)
	}
	first.Avatar = nil
	if _, err := st.UpdateBot(ctx, first, false); err != nil {
		t.Fatalf("clear first shared avatar: %v", err)
	}
	if ok, err := st.SetBlobExpiry(ctx, tenant, shared, &past); err != nil || !ok {
		t.Fatalf("re-mark shared blob expired again: ok=%v err=%v", ok, err)
	}
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep shared blob after first bot clear: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, shared); err != nil {
		t.Fatalf("shared blob reaped while last Bot still owns it: %v", err)
	}

	if err := st.DeleteBot(ctx, tenant, secondBot.ID); err != nil {
		t.Fatalf("delete last shared bot: %v", err)
	}
	if n := pgResourceBlobCount(t, st, tenant); n != 0 {
		t.Fatalf("resource_blobs rows after last reference = %d, want 0", n)
	}
	pgRequireBlobExpiry(t, st, tenant, shared, true)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep shared blob after last reference: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, shared); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("shared blob after last reference = %v, want ErrNoBlob", err)
	}
}

// TestPGResourceBlobBackfill pins the schema.sql backfill on upgrade: existing
// Project logo / Bot avatar rows without resource_blobs rows gain references
// after Migrate, while a legacy dangling fileId (no blob row) is skipped.
func TestPGResourceBlobBackfill(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, profile, _ := identityFixture(t, st)
	tenant := account.TenantID

	logoBlob := pgIdentityIconBlob(t, st, tenant, "image/png")
	avatarBlob := pgIdentityIconBlob(t, st, tenant, "image/png")
	projectID := uuid.New()
	danglingID := uuid.New()
	if _, err := st.PoolForTest().Exec(ctx,
		`INSERT INTO projects (tenant_id, project_id, name, logo)
		 VALUES ($1, $2, 'Backfill logo', $3::jsonb), ($1, $4, 'Backfill dangling', $5::jsonb)`,
		tenant, projectID, `{"fileId":"`+logoBlob.String()+`"}`,
		danglingID, `{"fileId":"`+uuid.NewString()+`"}`); err != nil {
		t.Fatalf("seed project rows: %v", err)
	}
	const botID = "backfill-avatar-bot"
	if _, err := st.PoolForTest().Exec(ctx,
		`INSERT INTO bots
		    (tenant_id, bot_id, name, profile_id, model_kind, default_model, harness, avatar)
		 VALUES ($1, $2, 'Backfill bot', $3, 'text', $4::jsonb, '{}'::jsonb, $5::jsonb)`,
		tenant, botID, profile.ID, `{"providerId":"fake","modelId":"fake"}`,
		`{"kind":"image","fileId":"`+avatarBlob.String()+`"}`); err != nil {
		t.Fatalf("seed bot row: %v", err)
	}
	if n := pgResourceBlobCount(t, st, tenant); n != 0 {
		t.Fatalf("resource_blobs rows before migrate = %d, want 0", n)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("re-apply schema backfill: %v", err)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeProject, projectID.String()); got != logoBlob.String() {
		t.Fatalf("backfilled project logo ref = %q, want %s", got, logoBlob)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, botID); got != avatarBlob.String() {
		t.Fatalf("backfilled bot avatar ref = %q, want %s", got, avatarBlob)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeProject, danglingID.String()); got != "" {
		t.Fatalf("dangling project backfilled ref = %q, want none", got)
	}
	if n := pgResourceBlobCount(t, st, tenant); n != 2 {
		t.Fatalf("resource_blobs rows after backfill = %d, want 2", n)
	}
}

// TestPGResourceBlobReplacementVsSweepSerialized holds a replacement
// transaction open after it locks the old/new blobs and writes the new
// resource reference. A concurrent sweep sees the locked blob rows (SKIP
// LOCKED) and cannot reap the new avatar before the replacement commits; after
// commit the old blob becomes collectable and the new one stays live.
func TestPGResourceBlobReplacementVsSweepSerialized(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID

	avatarA := pgIdentityIconBlob(t, st, tenant, "image/png")
	bot.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarA.String() + `"}`)
	if _, err := st.UpdateBot(ctx, bot, false); err != nil {
		t.Fatalf("attach avatar A: %v", err)
	}
	avatarB := pgIdentityIconBlob(t, st, tenant, "image/png")
	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(ctx, tenant, avatarB, &past); err != nil || !ok {
		t.Fatalf("expire replacement blob B: ok=%v err=%v", ok, err)
	}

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
	if oldAvatar != avatarA {
		t.Fatalf("locked old avatar = %s, want %s", oldAvatar, avatarA)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE bots SET avatar = $3::jsonb, updated_at = now()
		  WHERE tenant_id = $1 AND bot_id = $2`,
		tenant, bot.ID, `{"kind":"image","fileId":"`+avatarB.String()+`"}`); err != nil {
		t.Fatalf("update bot avatar in tx: %v", err)
	}
	if err := syncIdentityResourceBlob(ctx, false, tx, tenant, resourceTypeBot, bot.ID, oldAvatar, avatarB); err != nil {
		t.Fatalf("sync replacement in tx: %v", err)
	}

	// The uncommitted replacement holds blob A/B locks. A sweep running now
	// must not reap B (or A) prematurely; the committed reference is still A.
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("concurrent sweep: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarB); err != nil {
		t.Fatalf("replacement blob B reaped before commit: %v", err)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != avatarA.String() {
		t.Fatalf("committed view resource_blobs row = %q, want old %s", got, avatarA)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit replacement: %v", err)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != avatarB.String() {
		t.Fatalf("committed replacement row = %q, want %s", got, avatarB)
	}
	pgRequireBlobExpiry(t, st, tenant, avatarA, true)
	pgRequireBlobExpiry(t, st, tenant, avatarB, false)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep after replacement commit: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarA); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("old avatar after replacement = %v, want ErrNoBlob", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarB); err != nil {
		t.Fatalf("new avatar after replacement sweep: %v", err)
	}
}

// TestPGResourceBlobReplacementLosesSweepSafely pins the other ordering: the
// sweep locks and deletes the replacement blob first. The identity write must
// fail and roll back its avatar/ref change instead of committing a reference to
// the deleted blob; the old avatar and its reference stay intact.
func TestPGResourceBlobReplacementLosesSweepSafely(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID

	avatarA := pgIdentityIconBlob(t, st, tenant, "image/png")
	bot.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarA.String() + `"}`)
	attached, err := st.UpdateBot(ctx, bot, false)
	if err != nil {
		t.Fatalf("attach avatar A: %v", err)
	}
	avatarC := pgIdentityIconBlob(t, st, tenant, "image/png")
	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(ctx, tenant, avatarC, &past); err != nil || !ok {
		t.Fatalf("expire replacement blob C: ok=%v err=%v", ok, err)
	}

	sweepTx, err := st.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer sweepTx.Rollback(ctx)
	if _, err := sweepTx.Exec(ctx, "SET LOCAL idle_in_transaction_session_timeout = 0"); err != nil {
		t.Fatalf("relax idle timeout: %v", err)
	}
	var locked uuid.UUID
	if err := sweepTx.QueryRow(ctx,
		`SELECT blob_id FROM blobs WHERE tenant_id = $1 AND blob_id = $2 FOR UPDATE`,
		tenant, avatarC).Scan(&locked); err != nil {
		t.Fatalf("lock sweep candidate C: %v", err)
	}

	record := attached
	record.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarC.String() + `"}`)
	updateDone := make(chan error, 1)
	go func() {
		_, err := st.UpdateBot(ctx, record, false)
		updateDone <- err
	}()
	waitForLockWait(t, st, "SELECT 1 FROM blobs WHERE tenant_id")

	// Sweeper deletes C in the same order ReleaseExpired uses.
	for _, sql := range []string{
		`DELETE FROM blob_refs WHERE tenant_id = $1 AND blob_id = $2`,
		`DELETE FROM resource_blobs WHERE tenant_id = $1 AND blob_id = $2`,
		`DELETE FROM blobs WHERE tenant_id = $1 AND blob_id = $2`,
		`DELETE FROM blob_chunks WHERE tenant_id = $1 AND blob_id = $2`,
	} {
		if _, err := sweepTx.Exec(ctx, sql, tenant, avatarC); err != nil {
			t.Fatalf("sweeper delete: %v", err)
		}
	}
	if err := sweepTx.Commit(ctx); err != nil {
		t.Fatalf("sweeper commit: %v", err)
	}

	select {
	case err := <-updateDone:
		if !errors.Is(err, ErrNoBlob) {
			t.Fatalf("replacement after sweep delete err = %v, want ErrNoBlob", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("avatar replacement never returned after the sweep committed")
	}
	stored, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatalf("read bot after failed replacement: %v", err)
	}
	if string(stored.Avatar) != string(attached.Avatar) {
		t.Fatalf("bot avatar after failed replacement = %s, want old %s", stored.Avatar, attached.Avatar)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != avatarA.String() {
		t.Fatalf("resource_blobs row after failed replacement = %q, want %s", got, avatarA)
	}
	pgRequireBlobExpiry(t, st, tenant, avatarA, false)
	if _, err := st.BlobMetaOf(ctx, tenant, avatarC); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("swept replacement blob C = %v, want ErrNoBlob", err)
	}
}

// TestPGResourceBlobDeleteBotVsAvatarWriteSerialized pauses DeleteBot after it
// holds the Bot row lock, starts an avatar write that must wait, then releases
// the delete. The write loses cleanly (ErrNotFound) and leaves no resource_blobs
// row; the old avatar is released and the new blob is untouched.
func TestPGResourceBlobDeleteBotVsAvatarWriteSerialized(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID

	avatarA := pgIdentityIconBlob(t, st, tenant, "image/png")
	bot.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarA.String() + `"}`)
	attached, err := st.UpdateBot(ctx, bot, false)
	if err != nil {
		t.Fatalf("attach avatar A: %v", err)
	}
	avatarB := pgIdentityIconBlob(t, st, tenant, "image/png")
	writer := attached
	writer.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarB.String() + `"}`)

	locked := make(chan struct{})
	release := make(chan struct{})
	var lockedOnce, releaseOnce sync.Once
	releaseDelete := func() { releaseOnce.Do(func() { close(release) }) }
	st.botDeleteGuardLocked = func() {
		lockedOnce.Do(func() { close(locked) })
		<-release
	}
	t.Cleanup(func() {
		releaseDelete()
		st.botDeleteGuardLocked = nil
	})

	deleteDone := make(chan error, 1)
	go func() { deleteDone <- st.DeleteBot(ctx, tenant, bot.ID) }()
	<-locked

	writeDone := make(chan error, 1)
	go func() {
		_, err := st.UpdateBot(ctx, writer, false)
		writeDone <- err
	}()
	select {
	case err := <-writeDone:
		t.Fatalf("avatar write completed before the Bot delete released: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	releaseDelete()
	if err := <-deleteDone; err != nil {
		t.Fatalf("delete bot: %v", err)
	}
	select {
	case err := <-writeDone:
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("avatar write after delete err = %v, want ErrNotFound", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("avatar write never returned after delete committed")
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != "" {
		t.Fatalf("resource_blobs row after delete race = %q, want none", got)
	}
	if n := pgResourceBlobCount(t, st, tenant); n != 0 {
		t.Fatalf("resource_blobs rows after delete race = %d, want 0", n)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarB); err != nil {
		t.Fatalf("avatar write's blob B vanished: %v", err)
	}
	pgRequireBlobExpiry(t, st, tenant, avatarA, true)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep released avatar: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarA); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("released avatar A = %v, want ErrNoBlob", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarB); err != nil {
		t.Fatalf("untouched avatar B reaped: %v", err)
	}
}

// TestPGResourceBlobAvatarWriteThenDeleteSerialized pins the reverse ordering:
// an avatar write transaction holds the Bot row and its new reference while
// DeleteBot waits; after commit DeleteBot must read and release the new avatar.
func TestPGResourceBlobAvatarWriteThenDeleteSerialized(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID

	avatarB := pgIdentityIconBlob(t, st, tenant, "image/png")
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
	if oldAvatar != uuid.Nil {
		t.Fatalf("initial bot avatar = %s, want none", oldAvatar)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE bots SET avatar = $3::jsonb, updated_at = now()
		  WHERE tenant_id = $1 AND bot_id = $2`,
		tenant, bot.ID, `{"kind":"image","fileId":"`+avatarB.String()+`"}`); err != nil {
		t.Fatalf("write avatar in tx: %v", err)
	}
	if err := syncIdentityResourceBlob(ctx, false, tx, tenant, resourceTypeBot, bot.ID, oldAvatar, avatarB); err != nil {
		t.Fatalf("sync avatar write in tx: %v", err)
	}

	deleteDone := make(chan error, 1)
	go func() { deleteDone <- st.DeleteBot(ctx, tenant, bot.ID) }()
	waitForLockWait(t, st, "SELECT 1 FROM bots WHERE tenant_id")
	select {
	case err := <-deleteDone:
		t.Fatalf("delete completed before the avatar write committed: %v", err)
	default:
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit avatar write: %v", err)
	}
	select {
	case err := <-deleteDone:
		if err != nil {
			t.Fatalf("delete after avatar write: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("delete never returned after avatar write committed")
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != "" {
		t.Fatalf("resource_blobs row after write-then-delete = %q, want none", got)
	}
	if n := pgResourceBlobCount(t, st, tenant); n != 0 {
		t.Fatalf("resource_blobs rows after write-then-delete = %d, want 0", n)
	}
	pgRequireBlobExpiry(t, st, tenant, avatarB, true)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep deleted avatar: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarB); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("deleted avatar B = %v, want ErrNoBlob", err)
	}
}

// TestPGResourceBlobFirstAttachVsSweep pins the #139 review finding: a first
// attach (oldBlob == Nil) must not commit when the sweep deleted the new blob
// after the HTTP edge validated it. The same rollback covers create paths.
func TestPGResourceBlobFirstAttachVsSweep(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, profile, bot := identityFixture(t, st)
	tenant := account.TenantID

	avatarC := pgIdentityIconBlob(t, st, tenant, "image/png")
	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(ctx, tenant, avatarC, &past); err != nil || !ok {
		t.Fatalf("expire attach target: ok=%v err=%v", ok, err)
	}

	sweepTx, err := st.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer sweepTx.Rollback(ctx)
	if _, err := sweepTx.Exec(ctx, "SET LOCAL idle_in_transaction_session_timeout = 0"); err != nil {
		t.Fatalf("relax idle timeout: %v", err)
	}
	var locked uuid.UUID
	if err := sweepTx.QueryRow(ctx,
		`SELECT blob_id FROM blobs WHERE tenant_id = $1 AND blob_id = $2 FOR UPDATE`,
		tenant, avatarC).Scan(&locked); err != nil {
		t.Fatalf("lock sweep candidate: %v", err)
	}

	record := bot
	record.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarC.String() + `"}`)
	updateDone := make(chan error, 1)
	go func() {
		_, err := st.UpdateBot(ctx, record, false)
		updateDone <- err
	}()
	waitForLockWait(t, st, "SELECT 1 FROM blobs WHERE tenant_id")

	for _, sql := range []string{
		`DELETE FROM blob_refs WHERE tenant_id = $1 AND blob_id = $2`,
		`DELETE FROM resource_blobs WHERE tenant_id = $1 AND blob_id = $2`,
		`DELETE FROM blobs WHERE tenant_id = $1 AND blob_id = $2`,
		`DELETE FROM blob_chunks WHERE tenant_id = $1 AND blob_id = $2`,
	} {
		if _, err := sweepTx.Exec(ctx, sql, tenant, avatarC); err != nil {
			t.Fatalf("sweeper delete: %v", err)
		}
	}
	if err := sweepTx.Commit(ctx); err != nil {
		t.Fatalf("sweeper commit: %v", err)
	}

	select {
	case err := <-updateDone:
		if !errors.Is(err, ErrNoBlob) {
			t.Fatalf("first attach after sweep err = %v, want ErrNoBlob", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first attach never returned after the sweep committed")
	}
	stored, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatalf("read bot after refused attach: %v", err)
	}
	if len(stored.Avatar) != 0 {
		t.Fatalf("refused attach stored avatar %s, want nil", stored.Avatar)
	}
	if got := pgResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != "" {
		t.Fatalf("refused attach resource_blobs row = %q, want none", got)
	}

	// The same missing newBlob on a create path rolls back the whole row.
	if _, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "first-attach-reaped", Name: "Reaped",
		ProfileID: bot.ProfileID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
		Avatar:       json.RawMessage(`{"kind":"image","fileId":"` + avatarC.String() + `"}`),
	}); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("create bot with reaped avatar err = %v, want ErrNoBlob", err)
	}
	if _, err := st.GetBot(ctx, tenant, "first-attach-reaped"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refused create left a bot row: %v", err)
	}

	// CreateBotWithOwner takes the same transition and rolls back too.
	if _, err := st.CreateBotWithOwner(ctx, BotRecord{
		TenantID: tenant, ID: "first-attach-owner", Name: "Owner Reaped",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
		Avatar:       json.RawMessage(`{"kind":"image","fileId":"` + avatarC.String() + `"}`),
	}, account.ID, account.ID); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("create bot with owner + reaped avatar err = %v, want ErrNoBlob", err)
	}
	if _, err := st.GetBot(ctx, tenant, "first-attach-owner"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refused owner create left a bot row: %v", err)
	}

	// The inline Account/Role/Profile create is one transaction: the missing
	// avatar rolls back every row it would have written.
	inlineAccount := AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "inline-" + uuid.NewString()[:8],
		DisplayName: "Inline", Kind: "bot",
	}
	inlineRole := RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Inline"}
	inlineProfile := ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: inlineAccount.ID, RoleID: inlineRole.ID,
	}
	if _, err := st.CreateBotWithAccountProfile(ctx, inlineAccount, inlineRole, inlineProfile, BotRecord{
		TenantID: tenant, ID: "first-attach-inline", Name: "Inline Reaped",
		ProfileID: inlineProfile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
		Avatar:       json.RawMessage(`{"kind":"image","fileId":"` + avatarC.String() + `"}`),
	}, account.ID); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("inline create with reaped avatar err = %v, want ErrNoBlob", err)
	}
	if _, err := st.GetBot(ctx, tenant, "first-attach-inline"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refused inline create left a bot row: %v", err)
	}
	if _, err := st.GetAccount(ctx, tenant, inlineAccount.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refused inline create left an account row: %v", err)
	}
}
