package storeadapter_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginstore"
	"github.com/jixoai/keel/internal/pluginstore/conformance"
	"github.com/jixoai/keel/internal/pluginstore/storeadapter"
	"github.com/jixoai/keel/internal/store"
)

// TestPostgresConformance runs the shared contract against the store adapter on
// the real PostgreSQL schema. It is skipped when KEEL_TEST_DSN is unset; the
// SQLite conformance test covers the embedded backend in the default build.
func TestPostgresConformance(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{DSN: dsn, MaxConns: 4, MinConns: 1})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	adapter := storeadapter.New(st)
	conformance.Run(t, func(t *testing.T) pluginstore.Store { return adapter })
}

// TestPostgresPluginPlatformPersistence pins the PostgreSQL-specific regression
// surface the old pluginstore/pg adapter owned: jsonb normalization, now()
// timestamps, ON CONFLICT update semantics and dependency ordering.
func TestPostgresPluginPlatformPersistence(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{DSN: dsn, MaxConns: 4, MinConns: 1})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	adapter := storeadapter.New(st)
	tenant := uuid.New()

	if err := adapter.PutState(ctx, tenant, "keel.board", "cursor", "1"); err != nil {
		t.Fatalf("put state: %v", err)
	}
	entries, err := adapter.ListState(ctx, tenant, "keel.board")
	if err != nil || len(entries) != 1 {
		t.Fatalf("list state = %+v err=%v", entries, err)
	}
	firstWrite := entries[0].UpdatedAt
	if firstWrite.IsZero() {
		t.Fatal("state updated_at is zero; PostgreSQL now() was not applied")
	}
	if err := adapter.PutState(ctx, tenant, "keel.board", "cursor", "2"); err != nil {
		t.Fatalf("update state: %v", err)
	}
	value, ok, err := adapter.GetState(ctx, tenant, "keel.board", "cursor")
	if err != nil || !ok || value != "2" {
		t.Fatalf("updated state = %q ok=%v err=%v", value, ok, err)
	}

	// A jsonb backend normalizes the document; the contract compares semantics.
	document := json.RawMessage(`{"channel":"ops", "mirror":true}`)
	config, err := adapter.PutConfig(ctx, tenant, "keel.superagent", document)
	if err != nil {
		t.Fatalf("put config: %v", err)
	}
	if !sameJSON(config.Document, document) {
		t.Fatalf("config document = %s", config.Document)
	}
	empty, err := adapter.PutConfig(ctx, tenant, "keel.board", nil)
	if err != nil {
		t.Fatalf("put empty config: %v", err)
	}
	if !sameJSON(empty.Document, json.RawMessage(`{}`)) {
		t.Fatalf("empty config document = %s, want {}", empty.Document)
	}
	if _, err := adapter.PutConfig(ctx, tenant, "keel.board", json.RawMessage(`{"bad"`)); err == nil {
		t.Fatal("malformed config JSON was accepted")
	}

	dependency := pluginstore.Dependency{
		PluginID: "keel.superagent",
		Requires: []string{"keel.board", "keel.telemetry"},
		State:    pluginstore.DependencyPending,
		Reason:   "waiting for: keel.telemetry",
	}
	stored, err := adapter.PutDependency(ctx, tenant, dependency)
	if err != nil {
		t.Fatalf("put dependency: %v", err)
	}
	if stored.PluginID != dependency.PluginID || stored.State != dependency.State ||
		len(stored.Requires) != 2 || stored.Requires[0] != "keel.board" || stored.Requires[1] != "keel.telemetry" {
		t.Fatalf("stored dependency = %+v", stored)
	}
	dependency.State = pluginstore.DependencyReady
	dependency.Reason = ""
	if _, err := adapter.PutDependency(ctx, tenant, dependency); err != nil {
		t.Fatalf("update dependency: %v", err)
	}
	list, err := adapter.ListDependencies(ctx, tenant)
	if err != nil || len(list) != 1 || list[0].State != pluginstore.DependencyReady || list[0].Reason != "" {
		t.Fatalf("updated dependencies = %+v err=%v", list, err)
	}
}

func sameJSON(left, right []byte) bool {
	var a, b any
	if json.Unmarshal(left, &a) != nil || json.Unmarshal(right, &b) != nil {
		return false
	}
	leftCanonical, _ := json.Marshal(a)
	rightCanonical, _ := json.Marshal(b)
	return string(leftCanonical) == string(rightCanonical)
}
