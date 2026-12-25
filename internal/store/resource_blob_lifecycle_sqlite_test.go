package store

// Explicit identity-blob references (issue #139) on the SQLite backend: an
// aggressive retention sweep cannot reap a blob still named by a Bot avatar or
// Project logo, replacing/clearing makes the old blob collectable, deleting the
// Bot releases its reference, and a shared blob survives until its last
// identity resource goes.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func sqliteResourceBlobID(t *testing.T, st *Store, tenant uuid.UUID, resourceType, resourceID string) string {
	t.Helper()
	db, release, err := sqliteBackendOf(t, st).tenantDB(context.Background(), tenant)
	if err != nil {
		t.Fatalf("tenant db: %v", err)
	}
	defer release()
	var id string
	err = db.QueryRow(context.Background(),
		`SELECT blob_id FROM resource_blobs
		  WHERE tenant_id = ?1 AND resource_type = ?2 AND resource_id = ?3`,
		tenant.String(), resourceType, resourceID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	if err != nil {
		t.Fatalf("read resource_blobs row (%s %s): %v", resourceType, resourceID, err)
	}
	return id
}

func sqliteResourceBlobCount(t *testing.T, st *Store, tenant uuid.UUID) int64 {
	t.Helper()
	return sqliteBlobInt(t, st, tenant,
		`SELECT count(*) FROM resource_blobs WHERE tenant_id = ?1`, tenant.String())
}

func requireStoredBlobExpiry(t *testing.T, st *Store, tenant, blobID uuid.UUID, wantExpired bool) {
	t.Helper()
	meta, err := st.BlobMetaOf(context.Background(), tenant, blobID)
	if err != nil {
		t.Fatalf("read blob %s: %v", blobID, err)
	}
	if wantExpired && meta.ExpiresAt == nil {
		t.Fatalf("blob %s expires_at = nil, want expired mark", blobID)
	}
	if !wantExpired && meta.ExpiresAt != nil {
		t.Fatalf("blob %s expires_at = %v, want active (nil)", blobID, meta.ExpiresAt)
	}
}

func TestSQLiteBotAvatarResourceBlobLifecycle(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "resource-blobs.db"))
	ctx := context.Background()
	account, _, profile, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	// A live avatar survives an aggressive retention sweep even when the
	// retention policy marks its blob expired after attach.
	avatarA := sqliteCompleteBlob(t, st, tenant, true)
	bot.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarA.String() + `"}`)
	updated, err := st.UpdateBot(ctx, bot, false)
	if err != nil {
		t.Fatalf("attach avatar A: %v", err)
	}
	if got := sqliteResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != avatarA.String() {
		t.Fatalf("bot resource_blobs row = %q, want %s", got, avatarA)
	}
	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(ctx, tenant, avatarA, &past); err != nil || !ok {
		t.Fatalf("mark live avatar expired: ok=%v err=%v", ok, err)
	}
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep live avatar: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarA); err != nil {
		t.Fatalf("live avatar blob was reaped: %v", err)
	}
	if got := sqliteResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != avatarA.String() {
		t.Fatalf("live bot resource_blobs row = %q, want %s", got, avatarA)
	}

	// Replacement releases the old reference and makes A collectable while B
	// stays live behind its new reference.
	avatarB := sqliteCompleteBlob(t, st, tenant, true)
	updated.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarB.String() + `"}`)
	if _, err := st.UpdateBot(ctx, updated, false); err != nil {
		t.Fatalf("replace avatar A with B: %v", err)
	}
	if got := sqliteResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != avatarB.String() {
		t.Fatalf("replaced bot resource_blobs row = %q, want %s", got, avatarB)
	}
	requireStoredBlobExpiry(t, st, tenant, avatarA, true)
	requireStoredBlobExpiry(t, st, tenant, avatarB, false)
	if ok, err := st.SetBlobExpiry(ctx, tenant, avatarB, &past); err != nil || !ok {
		t.Fatalf("mark replaced avatar expired: ok=%v err=%v", ok, err)
	}
	time.Sleep(2 * time.Millisecond)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep replaced avatar: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarA); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("replaced avatar blob A = %v, want ErrNoBlob", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarB); err != nil {
		t.Fatalf("current avatar B was reaped: %v", err)
	}

	// Clearing releases B and removes its reference row.
	cleared, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatalf("read bot before clear: %v", err)
	}
	cleared.Avatar = nil
	if _, err := st.UpdateBot(ctx, cleared, false); err != nil {
		t.Fatalf("clear avatar: %v", err)
	}
	if got := sqliteResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != "" {
		t.Fatalf("cleared bot resource_blobs row = %q, want none", got)
	}
	requireStoredBlobExpiry(t, st, tenant, avatarB, true)
	time.Sleep(2 * time.Millisecond)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep cleared avatar: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarB); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("cleared avatar blob B = %v, want ErrNoBlob", err)
	}

	// Deleting a Bot releases its image avatar reference.
	avatarC := sqliteCompleteBlob(t, st, tenant, true)
	cleared.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + avatarC.String() + `"}`)
	if _, err := st.UpdateBot(ctx, cleared, false); err != nil {
		t.Fatalf("attach avatar C before delete: %v", err)
	}
	if err := st.DeleteBot(ctx, tenant, bot.ID); err != nil {
		t.Fatalf("delete bot: %v", err)
	}
	if got := sqliteResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != "" {
		t.Fatalf("deleted bot resource_blobs row = %q, want none", got)
	}
	requireStoredBlobExpiry(t, st, tenant, avatarC, true)
	time.Sleep(2 * time.Millisecond)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep deleted bot avatar: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, avatarC); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("deleted bot avatar blob C = %v, want ErrNoBlob", err)
	}

	// Shared blob: project logo plus two Bot avatars. Nothing may reap it while
	// any identity document still names it.
	shared := sqliteCompleteBlob(t, st, tenant, true)
	sharedDoc := json.RawMessage(`{"kind":"image","fileId":"` + shared.String() + `"}`)
	project, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "Shared logo",
		Logo: json.RawMessage(`{"fileId":"` + shared.String() + `"}`),
	})
	if err != nil {
		t.Fatalf("create project with shared logo: %v", err)
	}
	firstBot, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "shared-bot-one", Name: "Shared One", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness: json.RawMessage(`{}`), Avatar: sharedDoc,
	})
	if err != nil {
		t.Fatalf("create first shared bot: %v", err)
	}
	secondBot, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "shared-bot-two", Name: "Shared Two", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness: json.RawMessage(`{}`), Avatar: sharedDoc,
	})
	if err != nil {
		t.Fatalf("create second shared bot: %v", err)
	}
	if got := sqliteResourceBlobID(t, st, tenant, resourceTypeProject, project.ProjectID.String()); got != shared.String() {
		t.Fatalf("project resource_blobs row = %q, want %s", got, shared)
	}
	for _, id := range []string{firstBot.ID, secondBot.ID} {
		if got := sqliteResourceBlobID(t, st, tenant, resourceTypeBot, id); got != shared.String() {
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

	// Clearing the project leaves the two Bot references.
	project.Logo = json.RawMessage(`{}`)
	if _, err := st.UpdateProject(ctx, project); err != nil {
		t.Fatalf("clear shared project logo: %v", err)
	}
	if got := sqliteResourceBlobID(t, st, tenant, resourceTypeProject, project.ProjectID.String()); got != "" {
		t.Fatalf("cleared project resource_blobs row = %q, want none", got)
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

	// Clearing the first Bot leaves the second Bot reference.
	first, err := st.GetBot(ctx, tenant, firstBot.ID)
	if err != nil {
		t.Fatalf("read first shared bot: %v", err)
	}
	first.Avatar = nil
	if _, err := st.UpdateBot(ctx, first, false); err != nil {
		t.Fatalf("clear first shared avatar: %v", err)
	}
	if got := sqliteResourceBlobID(t, st, tenant, resourceTypeBot, firstBot.ID); got != "" {
		t.Fatalf("cleared first bot resource_blobs row = %q, want none", got)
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

	// Deleting the last Bot releases the final reference and makes the shared
	// blob collectable.
	if err := st.DeleteBot(ctx, tenant, secondBot.ID); err != nil {
		t.Fatalf("delete last shared bot: %v", err)
	}
	if got := sqliteResourceBlobID(t, st, tenant, resourceTypeBot, secondBot.ID); got != "" {
		t.Fatalf("deleted last bot resource_blobs row = %q, want none", got)
	}
	if n := sqliteResourceBlobCount(t, st, tenant); n != 0 {
		t.Fatalf("resource_blobs rows after last reference = %d, want 0", n)
	}
	requireStoredBlobExpiry(t, st, tenant, shared, true)
	time.Sleep(2 * time.Millisecond)
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep shared blob after last reference: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, shared); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("shared blob after last reference = %v, want ErrNoBlob", err)
	}
}

// TestSQLiteResourceBlobFirstAttachAfterReapRollsBack pins the #139 review
// finding: an attach/change whose new blob was swept between the HTTP edge's
// validation and the store transaction must fail, not commit a dangling
// identity document. Create Bot/Project use the same sync path.
func TestSQLiteResourceBlobFirstAttachAfterReapRollsBack(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "resource-first-attach.db"))
	ctx := context.Background()
	account, _, profile, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	reaped := sqliteCompleteBlob(t, st, tenant, true)
	past := time.Now().Add(-time.Hour)
	if ok, err := st.SetBlobExpiry(ctx, tenant, reaped, &past); err != nil || !ok {
		t.Fatalf("expire attach target: ok=%v err=%v", ok, err)
	}
	if _, err := st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep attach target: %v", err)
	}
	if _, err := st.BlobMetaOf(ctx, tenant, reaped); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("attach target after sweep = %v, want ErrNoBlob", err)
	}

	// First attach on an existing Bot.
	bot.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + reaped.String() + `"}`)
	if _, err := st.UpdateBot(ctx, bot, false); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("first attach to a reaped blob err = %v, want ErrNoBlob", err)
	}
	stored, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatalf("read bot after refused attach: %v", err)
	}
	if len(stored.Avatar) != 0 {
		t.Fatalf("refused attach stored avatar %s, want nil", stored.Avatar)
	}
	if got := sqliteResourceBlobID(t, st, tenant, resourceTypeBot, bot.ID); got != "" {
		t.Fatalf("refused attach resource_blobs row = %q, want none", got)
	}

	// Bot create with the same missing blob.
	if _, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "first-attach-reaped", Name: "Reaped",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness:      json.RawMessage(`{}`),
		Avatar:       json.RawMessage(`{"kind":"image","fileId":"` + reaped.String() + `"}`),
	}); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("create bot with reaped avatar err = %v, want ErrNoBlob", err)
	}
	if _, err := st.GetBot(ctx, tenant, "first-attach-reaped"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refused create left a bot row: %v", err)
	}

	// Project create with a missing logo takes the same rollback path.
	projectID := uuid.New()
	if _, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: projectID, Name: "Reaped logo",
		Logo: json.RawMessage(`{"fileId":"` + reaped.String() + `"}`),
	}); !errors.Is(err, ErrNoBlob) {
		t.Fatalf("create project with reaped logo err = %v, want ErrNoBlob", err)
	}
	if _, err := st.GetProject(ctx, tenant, projectID); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("refused project create left a row: %v", err)
	}
}
