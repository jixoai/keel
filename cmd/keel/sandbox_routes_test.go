package main

// Route registration guard for the sandbox read surface: the production product
// mux must expose the route and the permission matrix must declare it (the same
// boot gate `keel serve` runs).

import (
	"testing"

	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/harnessapi"
)

func TestSandboxRoutesAreDeclared(t *testing.T) {
	api := harnessapi.New(harnessapi.Config{})
	registered := map[string]bool{}
	for _, pattern := range api.Routes() {
		registered[pattern] = true
	}
	pattern := "GET /v1/sandboxes"
	if !registered[pattern] {
		t.Fatalf("route %q is not registered on the product mux", pattern)
	}
	if err := accessgate.CheckRoutes([]string{pattern}); err != nil {
		t.Fatalf("route %q has no permission declaration: %v", pattern, err)
	}
	runPattern := "POST /v1/sandboxes/{ref}/runs"
	if !registered[runPattern] {
		t.Fatalf("route %q is not registered on the product mux", runPattern)
	}
	if err := accessgate.CheckRoutes([]string{runPattern}); err != nil {
		t.Fatalf("route %q has no permission declaration: %v", runPattern, err)
	}
}
