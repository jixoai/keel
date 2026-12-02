package metrics

import (
	"context"
	"testing"
)

func TestSQLiteSetFixedCardinality(t *testing.T) {
	reg := NewRegistry()
	set := NewSQLiteSet(reg)
	ctx := context.Background()

	for _, kind := range []string{"control", "tenant", "board", "plugin"} {
		set.WALBytes(kind, 4096)
		set.Checkpoint(kind, "ok")
	}
	set.Checkpoint("control", "busy")
	set.Checkpoint("tenant", "error")
	set.Checkpoint("board", "timeout")
	set.SyncFailure()

	// Unknown db_kind values are dropped instead of creating new series.
	for _, kind := range []string{"", "tenant-1234", "/var/lib/keel/tenant.db", "other"} {
		set.WALBytes(kind, 1<<20)
		set.Checkpoint(kind, "ok")
	}
	// Unknown results are dropped too.
	set.Checkpoint("control", "weird")

	snaps := reg.Snapshot(ctx)
	for _, kind := range []string{"control", "tenant", "board", "plugin"} {
		if v, ok := familyValue(snaps, "sqlite_wal_bytes", map[string]string{"db_kind": kind}); !ok || v != 4096 {
			t.Fatalf("sqlite_wal_bytes{%s} = %v (ok=%v), want 4096", kind, v, ok)
		}
	}
	if v, ok := familyValue(snaps, "sqlite_checkpoint_total", map[string]string{"db_kind": "control", "result": "ok"}); !ok || v != 1 {
		t.Fatalf("control ok checkpoints = %v (ok=%v), want 1", v, ok)
	}
	if v, ok := familyValue(snaps, "sqlite_checkpoint_total", map[string]string{"db_kind": "tenant", "result": "error"}); !ok || v != 1 {
		t.Fatalf("tenant error checkpoints = %v (ok=%v), want 1", v, ok)
	}
	if v, ok := familyValue(snaps, "sqlite_sync_failures_total", nil); !ok || v != 1 {
		t.Fatalf("sync failures = %v (ok=%v), want 1", v, ok)
	}

	// Series count is fixed: the unknown values did not add a family sample.
	for _, family := range snaps {
		switch family.Name {
		case "sqlite_wal_bytes":
			if len(family.Samples) != 4 {
				t.Fatalf("sqlite_wal_bytes series = %d, want 4", len(family.Samples))
			}
		case "sqlite_checkpoint_total":
			// 4 ok + control busy + tenant error + board timeout = 7.
			if len(family.Samples) != 7 {
				t.Fatalf("sqlite_checkpoint_total series = %d, want 7", len(family.Samples))
			}
		}
	}
}

func TestSQLiteSetNilSafe(t *testing.T) {
	var set *SQLiteSet
	set.WALBytes("tenant", 1)
	set.Checkpoint("tenant", "ok")
	set.SyncFailure()
}
