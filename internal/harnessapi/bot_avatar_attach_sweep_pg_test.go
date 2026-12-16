package harnessapi

// Issue #139 review: a first avatar attach must roll back when the blob is
// reaped between the HTTP edge validation and the store transaction. This is
// the real PATCH path, paused deterministically on the Bot row lock.

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/store"
)

func waitForIdentityLockWait(t *testing.T, st *store.Store, needle string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting bool
		err := st.PoolForTest().QueryRow(context.Background(),
			`SELECT EXISTS(
			   SELECT 1 FROM pg_stat_activity
			   WHERE datname = current_database()
			     AND wait_event_type = 'Lock'
			     AND query LIKE $1)`, "%"+needle+"%").Scan(&waiting)
		if err == nil && waiting {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("statement %q never waited on a lock (err=%v)", needle, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBotsHTTPAvatarFirstAttachVsSweepPG(t *testing.T) {
	env := newIdentityEnv(t)
	ctx := context.Background()
	botPath := "/v1/bots/" + env.aliceBot.ID

	avatar := completeTestBlob(t, env.st, env.tenant, "image/png")
	past := time.Now().Add(-time.Hour)
	if ok, err := env.st.SetBlobExpiry(ctx, env.tenant, avatar, &past); err != nil || !ok {
		t.Fatalf("expire attach target: ok=%v err=%v", ok, err)
	}

	// Hold the Bot row so the handler completes blob validation, then blocks in
	// UpdateBot before the avatar reference is written.
	tx, err := env.st.PoolForTest().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL idle_in_transaction_session_timeout = 0"); err != nil {
		t.Fatalf("relax idle timeout: %v", err)
	}
	var locked string
	if err := tx.QueryRow(ctx,
		`SELECT bot_id FROM bots WHERE tenant_id = $1 AND bot_id = $2 FOR UPDATE`,
		env.tenant, env.aliceBot.ID).Scan(&locked); err != nil {
		t.Fatalf("lock bot row: %v", err)
	}

	type response struct {
		status int
		body   map[string]any
	}
	respCh := make(chan response, 1)
	go func() {
		status, body := env.asAlice(http.MethodPatch, botPath, map[string]any{
			"avatar": map[string]any{"kind": "image", "fileId": avatar.String()},
		})
		respCh <- response{status: status, body: body}
	}()
	waitForIdentityLockWait(t, env.st, "SELECT avatar FROM bots")

	// The retention sweep deletes the validated blob while the write waits.
	if _, err := env.st.ReleaseExpired(ctx, 100); err != nil {
		t.Fatalf("sweep attach target: %v", err)
	}
	if _, err := env.st.BlobMetaOf(ctx, env.tenant, avatar); !errors.Is(err, store.ErrNoBlob) {
		t.Fatalf("attach target after sweep = %v, want ErrNoBlob", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("release bot row lock: %v", err)
	}

	select {
	case resp := <-respCh:
		if resp.status != http.StatusConflict {
			t.Fatalf("attach vs sweep = %d body=%v, want 409", resp.status, resp.body)
		}
		if resp.body["code"] != "blob_not_found" {
			t.Fatalf("attach vs sweep code = %v, want blob_not_found", resp.body["code"])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("PATCH never returned after the sweeper committed")
	}

	record, err := env.st.GetBot(ctx, env.tenant, env.aliceBot.ID)
	if err != nil {
		t.Fatalf("read bot after refused attach: %v", err)
	}
	if len(record.Avatar) != 0 {
		t.Fatalf("refused attach stored avatar %s, want nil", record.Avatar)
	}
	var refs int
	if err := env.st.PoolForTest().QueryRow(ctx,
		`SELECT count(*) FROM resource_blobs WHERE tenant_id = $1 AND resource_type = 'bot' AND resource_id = $2`,
		env.tenant, env.aliceBot.ID).Scan(&refs); err != nil {
		t.Fatalf("count resource refs: %v", err)
	}
	if refs != 0 {
		t.Fatalf("refused attach resource_blobs rows = %d, want 0", refs)
	}
}
