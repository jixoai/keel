package boardintegration

import (
	"strings"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/store"
)

// The public channel page is re-marshalled after enrichment; lastIndex is a
// uint64 the board can grow past 2^53, so it must pass through exactly rather
// than through float64 (review P3).
func TestEnrichChannelPageKeepsLargeNumbers(t *testing.T) {
	page, ok := decodeChannelPage([]byte(`{"channels":[{"path":"ops","lastIndex":9007199254740993,"messages":1,"threads":0}],"cursor":"9007199254740993"}`))
	if !ok {
		t.Fatal("decodeChannelPage rejected a valid page")
	}
	archivedAt := time.Now().UTC()
	body, ok := enrichChannelPage(page, []store.BoardChannelMeta{
		{Channel: "ops", DisplayName: "运营归档", ArchivedAt: &archivedAt},
	})
	if !ok {
		t.Fatal("enrichChannelPage rejected a valid page")
	}
	text := string(body)
	for _, want := range []string{
		`"lastIndex":9007199254740993`,
		`"cursor":"9007199254740993"`,
		`"displayName":"运营归档"`,
		`"archived":true`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("enriched page missing %s:\n%s", want, text)
		}
	}
}
