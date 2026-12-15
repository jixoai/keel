package boardintegration

// The sync switch's document edit is pure, so its preservation/idempotence
// rules are pinned without a database. The HTTP boundary (board.manage, 403,
// idempotent response, caches) is covered by the PostgreSQL test next to it.

import (
	"encoding/json"
	"testing"
)

func decodeDocument(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatalf("decode document %s: %v", raw, err)
	}
	return document
}

func TestSetSyncEnabledDocument(t *testing.T) {
	t.Run("empty document turns sync on and keeps the board on", func(t *testing.T) {
		updated, flags, changed, err := setSyncEnabledDocument(nil, true)
		if err != nil {
			t.Fatalf("set: %v", err)
		}
		if !changed {
			t.Fatal("an empty document must be written")
		}
		if !flags.Enabled || !flags.Sync || !flags.FullyEnabled() {
			t.Fatalf("flags = %+v, want both on", flags)
		}
		document := decodeDocument(t, updated)
		board := document["board"].(map[string]any)
		syncSection := board["sync"].(map[string]any)
		if syncSection["enabled"] != true {
			t.Fatalf("board.sync.enabled = %v, want true (%s)", syncSection["enabled"], updated)
		}
	})

	t.Run("other sections and board keys survive the edit", func(t *testing.T) {
		original := []byte(`{"telemetry":{"adapter":"memory"},"quota":{"maxSessions":3},"board":{"enabled":true,"sync":{"enabled":false},"custom":"keep"}}`)
		updated, flags, changed, err := setSyncEnabledDocument(original, true)
		if err != nil {
			t.Fatalf("set: %v", err)
		}
		if !changed || !flags.FullyEnabled() {
			t.Fatalf("changed=%v flags=%+v", changed, flags)
		}
		document := decodeDocument(t, updated)
		if document["telemetry"].(map[string]any)["adapter"] != "memory" {
			t.Fatalf("telemetry was lost: %s", updated)
		}
		if document["quota"].(map[string]any)["maxSessions"] != float64(3) {
			t.Fatalf("quota was lost: %s", updated)
		}
		board := document["board"].(map[string]any)
		if board["custom"] != "keep" {
			t.Fatalf("board.custom was lost: %s", updated)
		}
		if board["sync"].(map[string]any)["enabled"] != true {
			t.Fatalf("board.sync.enabled was not set: %s", updated)
		}
	})

	t.Run("repeating the current value is a no-op", func(t *testing.T) {
		original := []byte(`{"board":{"enabled":true,"sync":{"enabled":true}}}`)
		updated, flags, changed, err := setSyncEnabledDocument(original, true)
		if err != nil {
			t.Fatalf("set: %v", err)
		}
		if changed {
			t.Fatal("same value must not report a write")
		}
		if string(updated) != string(original) {
			t.Fatalf("same value rewrote the document: %s", updated)
		}
		if !flags.FullyEnabled() {
			t.Fatalf("flags = %+v", flags)
		}
	})

	t.Run("enabling sync cannot escape a disabled board", func(t *testing.T) {
		updated, flags, changed, err := setSyncEnabledDocument([]byte(`{"board":{"enabled":false}}`), true)
		if err != nil {
			t.Fatalf("set: %v", err)
		}
		if !changed {
			t.Fatal("stored sync value changed from absent to true")
		}
		if flags.Enabled || flags.Sync || flags.FullyEnabled() {
			t.Fatalf("flags = %+v, want sync narrowed off behind a disabled board", flags)
		}
		document := decodeDocument(t, updated)
		if document["board"].(map[string]any)["sync"].(map[string]any)["enabled"] != true {
			t.Fatalf("stored value should still be true: %s", updated)
		}
	})

	t.Run("malformed documents are errors, never a silent rewrite", func(t *testing.T) {
		if _, _, _, err := setSyncEnabledDocument([]byte(`not json`), true); err == nil {
			t.Fatal("invalid JSON was accepted")
		}
		if _, _, _, err := setSyncEnabledDocument([]byte(`{"board":"off"}`), true); err == nil {
			t.Fatal("a non-object board section was accepted")
		}
		if _, _, _, err := setSyncEnabledDocument([]byte(`{"board":{"sync":[]}}`), true); err == nil {
			t.Fatal("a non-object sync section was accepted")
		}
	})
}

func TestHandlesSyncSwitch(t *testing.T) {
	if !handlesSyncSwitch("POST", "/v1/board/sync/enabled") {
		t.Fatal("the switch route is not matched")
	}
	if !handlesSyncSwitch("POST", "/v1/board/sync/enabled/") {
		t.Fatal("a trailing slash should still match")
	}
	if handlesSyncSwitch("GET", "/v1/board/sync/enabled") {
		t.Fatal("GET must not match the mutation")
	}
	if handlesSyncSwitch("POST", "/v1/board/sync/entries") {
		t.Fatal("the entry route must not be swallowed")
	}
}
