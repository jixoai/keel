package pluginhost

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// TestFileIdempotencyStorePersistsAndExpires lives in the internal test package
// so it can drive the store's clock seam. The previous version slept 300ms past
// a 250ms TTL and then required Save+Lookup to finish within another 250ms,
// which flaked whenever the race job's scheduler or disk stalled (issue #278).
// Expiry is now an explicit clock fact, not a bet on elapsed wall time.
func TestFileIdempotencyStorePersistsAndExpires(t *testing.T) {
	path := filepath.Join(t.TempDir(), "idempotency.json")
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	store, err := NewFileIdempotencyStore(path, 250*time.Millisecond)
	if err != nil {
		t.Fatalf("new file store: %v", err)
	}
	store.now = func() time.Time { return now }
	record := StoredResult{
		Method:      "echo",
		Fingerprint: "sha256:test",
		Status:      StoredOK,
		Result:      []byte(`{"ok":true}`),
	}
	if err := store.Save(context.Background(), "key", record); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, found, err := store.Lookup(context.Background(), "key")
	if err != nil || !found {
		t.Fatalf("lookup = %+v, %v, %v", loaded, found, err)
	}
	if string(loaded.Result) != `{"ok":true}` {
		t.Fatalf("loaded result = %s", loaded.Result)
	}

	reopened, err := NewFileIdempotencyStore(path, 0)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	if _, found, err := reopened.Lookup(context.Background(), "key"); err != nil || !found {
		t.Fatalf("durable lookup = %v, %v", found, err)
	}

	// Advance the fake clock past the TTL: lookup must treat the record as gone.
	now = now.Add(250*time.Millisecond + time.Nanosecond)
	if _, found, err := store.Lookup(context.Background(), "key"); err != nil || found {
		t.Fatalf("expired lookup = found=%v err=%v", found, err)
	}
	if err := store.Save(context.Background(), "key", record); err != nil {
		t.Fatalf("save after expiry: %v", err)
	}
	if _, found, err := store.Lookup(context.Background(), "key"); err != nil || !found {
		t.Fatalf("re-saved lookup = found=%v err=%v", found, err)
	}

	// Negative control: push the clock past the re-saved record's TTL and
	// require not found, then rewind inside the TTL and require found. This
	// proves Lookup follows the seam rather than the wall clock.
	now = now.Add(250*time.Millisecond + time.Nanosecond)
	_, pastTTL, err := store.Lookup(context.Background(), "key")
	t.Logf("negative control past TTL: found=%v err=%v", pastTTL, err)
	if err != nil || pastTTL {
		t.Fatalf("negative control after TTL = found=%v err=%v", pastTTL, err)
	}
	now = now.Add(-(250*time.Millisecond + time.Nanosecond))
	_, restored, err := store.Lookup(context.Background(), "key")
	t.Logf("negative control after rewind: found=%v err=%v", restored, err)
	if err != nil || !restored {
		t.Fatalf("negative control after rewind = found=%v err=%v", restored, err)
	}
}
