package boardintegration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel-board/protocol"

	keelstore "github.com/jixoai/keel/internal/store"
)

func completeBoardAvatarBlob(t *testing.T, env *testEnv, mime string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	raw := []byte("board-avatar-" + uuid.NewString())
	sum := sha256.Sum256(raw)
	id := uuid.New()
	if _, _, err := env.st.CreateBlob(ctx, env.tenant, id, sum[:], int64(len(raw)), mime, keelstore.StoragePGChunked); err != nil {
		t.Fatalf("create board avatar blob: %v", err)
	}
	if err := env.st.AppendChunk(ctx, env.tenant, id, 0, raw); err != nil {
		t.Fatalf("append board avatar blob: %v", err)
	}
	if err := env.st.CompleteBlob(ctx, env.tenant, id, 1); err != nil {
		t.Fatalf("complete board avatar blob: %v", err)
	}
	return id
}

// TestBoardBotActorCarriesStoredImageAvatar is issue #325 at the HTTP
// boundary: a Bot's stored image avatar projects into the board actor's one
// `avatar` string as the blob route, every later actor read resolves that
// reference, and a legacy text avatar keeps the letter fallback (nil).
func TestBoardBotActorCarriesStoredImageAvatar(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()

	// The fixture bot gets a real image avatar document through the same store
	// write the identity API uses. The blob is materialized because the identity
	// write path now refuses a first attach to a missing blob (issue #139).
	fileID := completeBoardAvatarBlob(t, env, "image/png")
	bot := env.bot
	bot.Avatar = json.RawMessage(`{"kind":"image","fileId":"` + fileID.String() + `"}`)
	if _, err := env.st.UpdateBot(context.Background(), bot, false); err != nil {
		t.Fatalf("update bot avatar: %v", err)
	}

	env.createChannel(t, server, "alice", "work")

	post := env.do(t, server, "POST", "/v1/board/messages", "bot", map[string]any{"channel": "work", "text": "avatar check"})
	if post.status != 201 {
		t.Fatalf("bot post = %d: %s", post.status, post.body)
	}
	var posted struct {
		Message protocol.MessageView `json:"message"`
	}
	env.decode(t, post, &posted)
	want := "/v1/files/" + fileID.String()
	if posted.Message.By == nil || posted.Message.By.Avatar == nil || *posted.Message.By.Avatar != want {
		t.Fatalf("bot author avatar = %+v, want %q", posted.Message.By, want)
	}

	// The actor record is the fact a later read resolves; the write response is
	// not the only carrier. A client that never saw the write sees it too.
	page := env.do(t, server, "GET", "/v1/board/actors?limit=50", "alice", nil)
	if page.status != 200 {
		t.Fatalf("actors = %d: %s", page.status, page.body)
	}
	var actors protocol.ActorsPage
	env.decode(t, page, &actors)
	wantActor := BotActorID(env.alice.record.ID, env.bot.ID)
	var found bool
	for _, actor := range actors.Actors {
		if string(actor.ID) != wantActor {
			continue
		}
		found = true
		if actor.Avatar == nil || *actor.Avatar != want {
			t.Fatalf("actor record avatar = %v, want %q", actor.Avatar, want)
		}
	}
	if !found {
		t.Fatalf("actor %q is not in the actors page: %s", wantActor, page.body)
	}

	// A legacy text avatar (read-only history) is not an image reference: the
	// next write updates the actor record, and the board falls back to letters.
	bot.Avatar = json.RawMessage(`{"kind":"text","text":"研","preset":0}`)
	if _, err := env.st.UpdateBot(context.Background(), bot, false); err != nil {
		t.Fatalf("update bot text avatar: %v", err)
	}
	legacy := env.do(t, server, "POST", "/v1/board/messages", "bot", map[string]any{"channel": "work", "text": "legacy avatar"})
	if legacy.status != 201 {
		t.Fatalf("bot legacy post = %d: %s", legacy.status, legacy.body)
	}
	posted = struct {
		Message protocol.MessageView `json:"message"`
	}{}
	env.decode(t, legacy, &posted)
	if posted.Message.By == nil || posted.Message.By.Avatar != nil {
		t.Fatalf("legacy text avatar = %+v, want nil (letter fallback)", posted.Message.By)
	}
}
