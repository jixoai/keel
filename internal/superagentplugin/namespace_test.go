package superagentplugin_test

import (
	"context"
	"testing"

	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/superagentstore"
)

// openDomain builds the superagent domain store over its own storage namespace.
// The plugin's tables no longer live in the core catalog.
func openDomain(t *testing.T, dsn string) (*superagentstore.Store, error) {
	t.Helper()
	ctx := context.Background()
	provider, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn},
		[]pluginstorage.Definition{superagentstore.Definition()})
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { _ = provider.Close() })
	ns, err := provider.Open(ctx, pluginstorage.NamespaceSuperagent)
	if err != nil {
		return nil, err
	}
	return superagentstore.New(ns)
}
