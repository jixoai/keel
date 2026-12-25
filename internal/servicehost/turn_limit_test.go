package servicehost

import (
	"context"
	"testing"

	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/loadout"
)

// TestTenantMaxTurnsWiring pins the tenant document -> runner turn-cap contract
// (issue #600): omitted/0 keeps the runner default (0 = unlimited); a positive
// agent.maxTurns is applied to the runner of that generation.
func TestTenantMaxTurnsWiring(t *testing.T) {
	t.Run("default is unlimited", func(t *testing.T) {
		rt := bootForTest(t, host.TenantConfig{}, loadout.Options{})
		bound, err := rt.Binding().Acquire(context.Background())
		if err != nil {
			t.Fatalf("Acquire: %v", err)
		}
		defer bound.Release(context.Background())
		if got := bound.Runner().MaxTurns; got != 0 {
			t.Fatalf("runner.MaxTurns = %d, want 0 (unlimited default)", got)
		}
	})
	t.Run("positive tenant value applies", func(t *testing.T) {
		rt := bootForTest(t, host.TenantConfig{Agent: host.AgentConfig{MaxTurns: 12}}, loadout.Options{})
		bound, err := rt.Binding().Acquire(context.Background())
		if err != nil {
			t.Fatalf("Acquire: %v", err)
		}
		defer bound.Release(context.Background())
		if got := bound.Runner().MaxTurns; got != 12 {
			t.Fatalf("runner.MaxTurns = %d, want 12", got)
		}
	})
	t.Run("explicit zero stays unlimited", func(t *testing.T) {
		rt := bootForTest(t, host.TenantConfig{Agent: host.AgentConfig{MaxTurns: 0}}, loadout.Options{})
		bound, err := rt.Binding().Acquire(context.Background())
		if err != nil {
			t.Fatalf("Acquire: %v", err)
		}
		defer bound.Release(context.Background())
		if got := bound.Runner().MaxTurns; got != 0 {
			t.Fatalf("runner.MaxTurns = %d, want 0", got)
		}
	})
}
