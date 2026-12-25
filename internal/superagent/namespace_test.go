package superagent_test

import (
	"context"

	"testing"

	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/superagentstore"
)

// openDomain opens the superagent storage namespace from the real PostgreSQL
// test database and builds the domain store over that namespace handle. The
// core store is not involved in the domain's tables.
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
