package main

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/jixoai/keel/internal/pluginstorage"
)

// trackingProvider is a shutdown probe: productLayer.close must release the
// superagent provider after the plugin graph and product closeFns are done.
type trackingProvider struct {
	closed atomic.Bool
}

func (p *trackingProvider) Open(context.Context, pluginstorage.NamespaceName) (pluginstorage.Namespace, error) {
	return nil, pluginstorage.ErrUnknownNamespace
}
func (p *trackingProvider) Namespaces() []pluginstorage.NamespaceName {
	return []pluginstorage.NamespaceName{pluginstorage.NamespaceSuperagent}
}
func (p *trackingProvider) Close() error {
	p.closed.Store(true)
	return nil
}

// TestProductLayerClosesSuperagentProviderOnShutdown pins the lifetime fix:
// the provider is owned by productLayer, not by the assembly frame, and is
// closed exactly when the product layer shuts down.
func TestProductLayerClosesSuperagentProviderOnShutdown(t *testing.T) {
	provider := &trackingProvider{}
	layer := &productLayer{superagentProvider: provider}
	if provider.closed.Load() {
		t.Fatal("provider closed before shutdown")
	}
	layer.close(context.Background())
	if !provider.closed.Load() {
		t.Fatal("productLayer.close did not close the superagent provider")
	}
}
