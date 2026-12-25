package boardintegration

// The public channel list is for every reader, not only board.manage. This
// drives a real non-manager (bob: board.write, no board.manage) through the
// mounted handler and asserts the keel-side alias/archive fields arrive.

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	keelstore "github.com/jixoai/keel/internal/store"
)

func TestPublicChannelListCarriesMetadataForReader(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()
	env.createChannel(t, server, "alice", "work")
	// Bob may read the channel but has no board.manage.
	env.relation(env.tenant, "work", "viewer", env.bob.record.ID)
	at := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := env.st.UpsertBoardChannelMeta(context.Background(), keelstore.BoardChannelMeta{
		TenantID: env.tenant, Channel: "work", DisplayName: "前台", ArchivedAt: &at, UpdatedAt: at,
	}); err != nil {
		t.Fatalf("write metadata: %v", err)
	}
	resp := env.do(t, server, http.MethodGet, "/v1/board/channels", "bob", nil)
	if resp.status != http.StatusOK {
		t.Fatalf("reader channel list = %d %s", resp.status, resp.body)
	}
	body := string(resp.body)
	if !strings.Contains(body, `"displayName":"前台"`) || !strings.Contains(body, `"archived":true`) {
		t.Fatalf("reader channel list lacks metadata: %s", body)
	}
}
