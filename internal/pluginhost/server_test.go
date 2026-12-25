package pluginhost

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewServerRequiresDurableIdempotencyStore(t *testing.T) {
	base := ServerOptions{
		ID:             "test.plugin",
		Version:        "1.0.0",
		RunID:          "run",
		Token:          "token",
		RendezvousPath: filepath.Join(t.TempDir(), "plugin.json"),
		Handler:        HandlerFunc(func(context.Context, string, json.RawMessage) (json.RawMessage, error) { return nil, nil }),
	}
	ephemeral := base
	ephemeral.Idempotency = NewMemoryIdempotencyStore()
	if _, err := newServer(context.Background(), ephemeral); err == nil || !strings.Contains(err.Error(), "durable") {
		t.Fatalf("ephemeral store = %v, want durable-store refusal", err)
	}
	ephemeral.AllowEphemeralStore = true
	if _, err := newServer(context.Background(), ephemeral); err != nil {
		t.Fatalf("explicit ephemeral store: %v", err)
	}
	fileStore, err := NewFileIdempotencyStore(filepath.Join(t.TempDir(), "idempotency.json"), 0)
	if err != nil {
		t.Fatalf("file store: %v", err)
	}
	durable := base
	durable.Idempotency = fileStore
	if _, err := newServer(context.Background(), durable); err != nil {
		t.Fatalf("durable store: %v", err)
	}
}
