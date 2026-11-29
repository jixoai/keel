package boardintegration

import "testing"

// TestBoardSurfaceDefaultsToPostgres is the PG regression seam for the storage
// refactor: an Options value that only carries the historical DSN still opens
// PostgreSQL under the cluster profile. The rest of the PG suite exercises the
// same surface through the narrow interfaces.
func TestBoardSurfaceDefaultsToPostgres(t *testing.T) {
	env := newTestEnv(t, nil)
	if env.surf.Backend() != BackendPostgres {
		t.Fatalf("default backend = %q, want postgres", env.surf.Backend())
	}
	if env.surf.Profile() != ProfileCluster {
		t.Fatalf("default profile = %q, want cluster", env.surf.Profile())
	}
	if env.surf.SyncStore() == nil || env.surf.AuditStore() == nil {
		t.Fatal("the PostgreSQL surface did not expose its storage adapters")
	}
}
