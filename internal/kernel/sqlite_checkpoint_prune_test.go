//go:build sqlite

package kernel

// Checkpoint pruning parity on the SQLite log store: the retention contract
// (count bound, TTL bound, newest anchor always kept, projections only) and the
// missing-session refusal. It mirrors TestPruneCheckpointsKeepsNewest from
// checkpoint_test.go against the tenant file, which the shared `implementations`
// table does not include.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func TestSQLitePruneCheckpointsKeepsNewest(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx

	for seq := int64(3); seq <= 9; seq += 3 {
		if err := f.log.SaveCheckpoint(ctx, f.tenant, f.session, CheckpointRecord{
			UptoSeq: seq, KeptFromSeq: seq - 1, Summary: "s", TokensBefore: 100, TokensAfter: 10,
		}); err != nil {
			t.Fatalf("save checkpoint %d: %v", seq, err)
		}
	}
	pruned, err := f.log.PruneCheckpoints(ctx, f.tenant, f.session, PruneRequest{MaxCheckpoints: 2})
	if err != nil {
		t.Fatalf("prune by count: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("pruned = %d, want 1", pruned)
	}
	cp, found, err := f.log.LoadCheckpoint(ctx, f.tenant, f.session)
	if err != nil || !found || cp.UptoSeq != 9 {
		t.Fatalf("newest after count prune = (%+v, found=%v, err=%v), want seq 9", cp, found, err)
	}

	// Age every checkpoint row past the TTL; the newest anchor always survives.
	age := time.Now().Add(-48 * time.Hour).UTC().UnixMicro()
	if err := f.st.TenantScoped(ctx, f.tenant, func(tx store.TenantTx) error {
		_, err := tx.Exec(ctx,
			`UPDATE checkpoints SET created_at = $3 WHERE tenant_id = $1 AND session_id = $2`,
			f.tenant.String(), f.session.String(), age)
		return err
	}); err != nil {
		t.Fatalf("age checkpoints: %v", err)
	}
	pruned, err = f.log.PruneCheckpoints(ctx, f.tenant, f.session, PruneRequest{TTL: time.Hour})
	if err != nil {
		t.Fatalf("prune by ttl: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("pruned by ttl = %d, want 1 (the older anchored row)", pruned)
	}
	cp, found, err = f.log.LoadCheckpoint(ctx, f.tenant, f.session)
	if err != nil || !found || cp.UptoSeq != 9 {
		t.Fatalf("newest after ttl prune = (%+v, found=%v, err=%v), want seq 9", cp, found, err)
	}

	// A no-op bound deletes nothing; a missing session is ErrNotFound.
	if pruned, err := f.log.PruneCheckpoints(ctx, f.tenant, f.session, PruneRequest{}); err != nil || pruned != 0 {
		t.Fatalf("no-op prune = (%d, %v), want (0, nil)", pruned, err)
	}
	if _, err := f.log.PruneCheckpoints(ctx, f.tenant, uuid.New(), PruneRequest{MaxCheckpoints: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing session prune = %v, want ErrNotFound", err)
	}

	// The events ledger is untouched by every prune above.
	events, err := f.log.LoadEvents(ctx, f.tenant, f.session, 0, 100)
	if err != nil {
		t.Fatalf("load events after prune: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("events after prune = %d, want none (only checkpoints were pruned)", len(events))
	}
}

// TestSQLitePreparedCheckpointPrunersHonourTheirBounds pins the checkpoint-request
// ledger pruning independently of the projection: the count bound keeps the
// newest rows and the ledger is never confused with checkpoints.
func TestSQLitePruneCheckpointRequestsHonoursBounds(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "prune-requests.db")
	st, log := openSQLiteKernelStore(t, path)
	defer st.Close()
	tenant, session := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "kernel-prune"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	for _, requestID := range []string{"r1", "r2", "r3"} {
		if err := log.SaveCheckpoint(ctx, tenant, session, CheckpointRecord{
			UptoSeq: 1, KeptFromSeq: 1, Summary: "s", RequestID: requestID,
		}); err != nil {
			t.Fatalf("save checkpoint %s: %v", requestID, err)
		}
	}
	pruned, err := log.PruneCheckpointRequests(ctx, tenant, session, CheckpointRequestPruneRequest{MaxRequests: 1})
	if err != nil {
		t.Fatalf("prune requests: %v", err)
	}
	if pruned != 2 {
		t.Fatalf("pruned requests = %d, want 2", pruned)
	}
	// The projection row itself survives: the two ledgers are independent.
	if _, found, err := log.LoadCheckpoint(ctx, tenant, session); err != nil || !found {
		t.Fatalf("checkpoint after request prune = found=%v err=%v, want kept", found, err)
	}
	if _, err := log.PruneCheckpointRequests(ctx, tenant, uuid.New(), CheckpointRequestPruneRequest{MaxRequests: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing session request prune = %v, want ErrNotFound", err)
	}
}
