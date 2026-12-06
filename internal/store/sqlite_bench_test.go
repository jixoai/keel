//go:build sqlite

package store

// Hot-path benchmarks for the SQLite backend. They are the baseline for
// openspec/changes/keel-storage-mounts 4.6; tuning (4.7) is a separate slice.
// Every benchmark prepares its tenants/sessions/rows before b.ResetTimer, and
// the batch benchmarks report ns/event in addition to ns/op because one
// iteration appends benchBatchEvents events. Run with:
//
//	go test -tags sqlite -run '^$' -bench 'BenchmarkSQLite' -benchmem -count=3 ./internal/store/
//
// Results are recorded in docs/SQLITE-BENCHMARKS.md.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

const (
	benchBatchEvents = 100
	benchLoadEvents  = 1000
	benchPageLimit   = 200
	benchTaskCount   = 100
)

// benchEventPayload is a small, realistic event body: the JSON marshal is part
// of AppendEvent's cost, so the payload must not be a pre-marshalled blob.
type benchEventPayload struct {
	Text  string `json:"text"`
	Index int    `json:"index"`
}

// openSQLiteBenchStore opens a store on a fresh temp directory. The caller
// gets a cleanup that closes it (and checkpoints the WAL) before TempDir is
// removed.
func openSQLiteBenchStore(b *testing.B, cfg Config) *Store {
	b.Helper()
	if cfg.Backend == "" {
		cfg.Backend = BackendSQLite
	}
	if cfg.DSN == "" {
		cfg.DSN = "sqlite:" + filepath.Join(b.TempDir(), "control.db")
	}
	st, err := Open(context.Background(), cfg)
	if err != nil {
		b.Fatalf("open sqlite store: %v", err)
	}
	b.Cleanup(func() {
		st.Close()
		if err := st.CloseError(); err != nil {
			b.Errorf("close sqlite store: %v", err)
		}
	})
	return st
}

// createBenchTenants registers count tenants and one session per tenant. Tenant
// files open lazily, so the first session is also the cold-open cost; it is
// prepared before the timer starts.
func createBenchTenants(b *testing.B, st *Store, count int) (tenants, sessions []uuid.UUID) {
	b.Helper()
	ctx := context.Background()
	tenants = make([]uuid.UUID, count)
	sessions = make([]uuid.UUID, count)
	for i := range tenants {
		tenants[i], sessions[i] = uuid.New(), uuid.New()
		name := fmt.Sprintf("bench-%d-%s", i, tenants[i].String()[:8])
		if created, err := st.CreateTenantReport(ctx, tenants[i], name); err != nil || !created {
			b.Fatalf("create tenant %d: created=%v err=%v", i, created, err)
		}
		if err := st.CreateSession(ctx, tenants[i], sessions[i]); err != nil {
			b.Fatalf("create session %d: %v", i, err)
		}
	}
	return tenants, sessions
}

// reportPerEvent adds per-event metrics for a batch benchmark whose ns/op is
// reported for benchBatchEvents appends.
func reportPerEvent(b *testing.B, events int64) {
	b.Helper()
	elapsed := b.Elapsed()
	if events <= 0 || elapsed <= 0 {
		return
	}
	b.ReportMetric(float64(elapsed.Nanoseconds())/float64(events), "ns/event")
	b.ReportMetric(float64(events)/elapsed.Seconds(), "events/s")
}

func BenchmarkSQLiteAppendEvent(b *testing.B) {
	payload := benchEventPayload{Text: strings.Repeat("event-payload ", 4), Index: 1}

	b.Run("single-tenant/one", func(b *testing.B) {
		st := openSQLiteBenchStore(b, Config{})
		tenants, sessions := createBenchTenants(b, st, 1)
		ctx := context.Background()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := st.AppendEvent(ctx, tenants[0], sessions[0], "bench.event", payload); err != nil {
				b.Fatalf("append event: %v", err)
			}
		}
	})

	b.Run("single-tenant/batch-100", func(b *testing.B) {
		st := openSQLiteBenchStore(b, Config{})
		tenants, sessions := createBenchTenants(b, st, 1)
		ctx := context.Background()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for j := 0; j < benchBatchEvents; j++ {
				if _, err := st.AppendEvent(ctx, tenants[0], sessions[0], "bench.event", payload); err != nil {
					b.Fatalf("append event: %v", err)
				}
			}
		}
		b.StopTimer()
		reportPerEvent(b, int64(b.N)*benchBatchEvents)
	})

	// Sequential round-robin across eight tenant files: the writer slot is
	// taken and released per event, but only one file is active at a time.
	b.Run("eight-tenants/sequential-batch-100", func(b *testing.B) {
		st := openSQLiteBenchStore(b, Config{})
		tenants, sessions := createBenchTenants(b, st, 8)
		ctx := context.Background()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for j := 0; j < benchBatchEvents; j++ {
				idx := (i*benchBatchEvents + j) % len(tenants)
				if _, err := st.AppendEvent(ctx, tenants[idx], sessions[idx], "bench.event", payload); err != nil {
					b.Fatalf("append event: %v", err)
				}
			}
		}
		b.StopTimer()
		reportPerEvent(b, int64(b.N)*benchBatchEvents)
	})

	// Concurrent writers, one file per worker on an 8-CPU host. Each event
	// advances a shared counter so adjacent events normally land on different
	// tenant files; if GOMAXPROCS exceeds 8 some workers share a file and
	// serialize on that tenant's write slot, which is the real behavior.
	b.Run("eight-tenants/parallel", func(b *testing.B) {
		st := openSQLiteBenchStore(b, Config{})
		tenants, sessions := createBenchTenants(b, st, 8)
		ctx := context.Background()
		var next atomic.Uint64
		var reported atomic.Bool
		b.ReportAllocs()
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				idx := int((next.Add(1) - 1) % uint64(len(tenants)))
				if _, err := st.AppendEvent(ctx, tenants[idx], sessions[idx], "bench.event", payload); err != nil {
					if reported.CompareAndSwap(false, true) {
						b.Errorf("append event: %v", err)
					}
					return
				}
			}
		})
	})

	// WAL pressure: a 1 MiB governor limit makes the post-write checkpoint
	// check fire far more often than the 64 MiB default. The governor runs
	// outside the write slot and in the background, so this measures the
	// combined write+checkpoint cost, without sleeps.
	b.Run("single-tenant/batch-100-wal-1MiB", func(b *testing.B) {
		limit := int64(1 << 20)
		st := openSQLiteBenchStore(b, Config{SQLiteWALLimit: &limit})
		tenants, sessions := createBenchTenants(b, st, 1)
		ctx := context.Background()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for j := 0; j < benchBatchEvents; j++ {
				if _, err := st.AppendEvent(ctx, tenants[0], sessions[0], "bench.event", payload); err != nil {
					b.Fatalf("append event: %v", err)
				}
			}
		}
		b.StopTimer()
		reportPerEvent(b, int64(b.N)*benchBatchEvents)
	})

	// Governor off (wal_limit=0): isolates the per-write checkpoint check from
	// the commit cost. Close still truncates the WAL.
	b.Run("single-tenant/batch-100-wal-governor-off", func(b *testing.B) {
		limit := int64(0)
		st := openSQLiteBenchStore(b, Config{SQLiteWALLimit: &limit})
		tenants, sessions := createBenchTenants(b, st, 1)
		ctx := context.Background()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for j := 0; j < benchBatchEvents; j++ {
				if _, err := st.AppendEvent(ctx, tenants[0], sessions[0], "bench.event", payload); err != nil {
					b.Fatalf("append event: %v", err)
				}
			}
		}
		b.StopTimer()
		reportPerEvent(b, int64(b.N)*benchBatchEvents)
	})

	b.Run("eight-tenants/parallel-wal-governor-off", func(b *testing.B) {
		limit := int64(0)
		st := openSQLiteBenchStore(b, Config{SQLiteWALLimit: &limit})
		tenants, sessions := createBenchTenants(b, st, 8)
		ctx := context.Background()
		var next atomic.Uint64
		var reported atomic.Bool
		b.ReportAllocs()
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				idx := int((next.Add(1) - 1) % uint64(len(tenants)))
				if _, err := st.AppendEvent(ctx, tenants[idx], sessions[idx], "bench.event", payload); err != nil {
					if reported.CompareAndSwap(false, true) {
						b.Errorf("append event: %v", err)
					}
					return
				}
			}
		})
	})
}

func BenchmarkSQLiteLoadEvents(b *testing.B) {
	payload := benchEventPayload{Text: strings.Repeat("event-payload ", 4), Index: 1}
	seed := func(b *testing.B) (*Store, uuid.UUID, uuid.UUID) {
		b.Helper()
		st := openSQLiteBenchStore(b, Config{})
		tenants, sessions := createBenchTenants(b, st, 1)
		ctx := context.Background()
		for i := 0; i < benchLoadEvents; i++ {
			if _, err := st.AppendEvent(ctx, tenants[0], sessions[0], "bench.event", payload); err != nil {
				b.Fatalf("seed event %d: %v", i, err)
			}
		}
		return st, tenants[0], sessions[0]
	}

	b.Run("1000-events/single-page", func(b *testing.B) {
		st, tenant, session := seed(b)
		ctx := context.Background()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			events, err := st.LoadEvents(ctx, tenant, session, 0, benchLoadEvents)
			if err != nil {
				b.Fatalf("load events: %v", err)
			}
			if len(events) != benchLoadEvents {
				b.Fatalf("loaded %d events, want %d", len(events), benchLoadEvents)
			}
		}
	})

	b.Run("1000-events/paged-200", func(b *testing.B) {
		st, tenant, session := seed(b)
		ctx := context.Background()
		pages := benchLoadEvents / benchPageLimit
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var (
				afterSeq int64
				loaded   int
			)
			for page := 0; page < pages; page++ {
				events, err := st.LoadEvents(ctx, tenant, session, afterSeq, benchPageLimit)
				if err != nil {
					b.Fatalf("load events page %d: %v", page, err)
				}
				if len(events) == 0 {
					b.Fatalf("page %d returned no events", page)
				}
				loaded += len(events)
				afterSeq = events[len(events)-1].Seq
			}
			if loaded != benchLoadEvents {
				b.Fatalf("paged load returned %d events, want %d", loaded, benchLoadEvents)
			}
		}
	})
}

func BenchmarkSQLiteCheckpoint(b *testing.B) {
	b.Run("save", func(b *testing.B) {
		st := openSQLiteBenchStore(b, Config{})
		tenants, sessions := createBenchTenants(b, st, 1)
		ctx := context.Background()
		rec := CheckpointRecord{
			KeptFromSeq:   1,
			Summary:       strings.Repeat("checkpoint summary ", 16),
			TokensBefore:  4096,
			TokensAfter:   512,
			PolicyVersion: "bench-v1",
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			rec.UptoSeq = int64(i + 1)
			if err := st.SaveCheckpoint(ctx, tenants[0], sessions[0], rec); err != nil {
				b.Fatalf("save checkpoint: %v", err)
			}
		}
	})

	b.Run("load", func(b *testing.B) {
		st := openSQLiteBenchStore(b, Config{})
		tenants, sessions := createBenchTenants(b, st, 1)
		ctx := context.Background()
		rec := CheckpointRecord{
			UptoSeq:       1,
			KeptFromSeq:   1,
			Summary:       strings.Repeat("checkpoint summary ", 16),
			TokensBefore:  4096,
			TokensAfter:   512,
			PolicyVersion: "bench-v1",
		}
		if err := st.SaveCheckpoint(ctx, tenants[0], sessions[0], rec); err != nil {
			b.Fatalf("seed checkpoint: %v", err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			cp, found, err := st.LoadCheckpoint(ctx, tenants[0], sessions[0])
			if err != nil {
				b.Fatalf("load checkpoint: %v", err)
			}
			if !found || cp.UptoSeq != rec.UptoSeq {
				b.Fatalf("checkpoint found=%v upto=%d, want %d", found, cp.UptoSeq, rec.UptoSeq)
			}
		}
	})
}

func BenchmarkSQLiteListTasks(b *testing.B) {
	b.Run("100-tasks", func(b *testing.B) {
		st := openSQLiteBenchStore(b, Config{})
		tenants, sessions := createBenchTenants(b, st, 1)
		ctx := context.Background()
		for i := 0; i < benchTaskCount; i++ {
			if _, err := st.CreateTask(ctx, TaskRow{
				TenantID:  tenants[0],
				SessionID: sessions[0],
				TaskID:    uuid.New(),
				Kind:      "bench",
				Status:    "pending",
				Input:     []byte(`{"goal":"benchmark task"}`),
			}); err != nil {
				b.Fatalf("seed task %d: %v", i, err)
			}
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			tasks, err := st.ListTasks(ctx, tenants[0], sessions[0], false)
			if err != nil {
				b.Fatalf("list tasks: %v", err)
			}
			if len(tasks) != benchTaskCount {
				b.Fatalf("listed %d tasks, want %d", len(tasks), benchTaskCount)
			}
		}
	})
}

func BenchmarkSQLiteBlobChunks(b *testing.B) {
	chunk := bytes.Repeat([]byte("blob"), ChunkSize/4)
	if len(chunk) != ChunkSize {
		b.Fatalf("chunk size %d, want %d", len(chunk), ChunkSize)
	}

	b.Run("append-64KiB-chunk", func(b *testing.B) {
		st := openSQLiteBenchStore(b, Config{})
		tenants, _ := createBenchTenants(b, st, 1)
		ctx := context.Background()
		sum := sha256.Sum256(chunk)
		blobID := uuid.New()
		if created, existing, err := st.CreateBlob(ctx, tenants[0], blobID, sum[:], int64(len(chunk)), "application/octet-stream", StoragePGChunked); err != nil || existing || created != blobID {
			b.Fatalf("create blob: created=%s existing=%v err=%v", created, existing, err)
		}
		b.SetBytes(int64(len(chunk)))
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := st.AppendChunk(ctx, tenants[0], blobID, int32(i), chunk); err != nil {
				b.Fatalf("append chunk %d: %v", i, err)
			}
		}
	})

	b.Run("read-batch-2x64KiB", func(b *testing.B) {
		st := openSQLiteBenchStore(b, Config{})
		tenants, _ := createBenchTenants(b, st, 1)
		ctx := context.Background()
		const chunks = 16 // one 1 MiB blob
		sum := sha256.Sum256(chunk)
		blobID := uuid.New()
		if _, _, err := st.CreateBlob(ctx, tenants[0], blobID, sum[:], int64(chunks*len(chunk)), "application/octet-stream", StoragePGChunked); err != nil {
			b.Fatalf("create blob: %v", err)
		}
		for seq := 0; seq < chunks; seq++ {
			if err := st.AppendChunk(ctx, tenants[0], blobID, int32(seq), chunk); err != nil {
				b.Fatalf("seed chunk %d: %v", seq, err)
			}
		}
		dst := make([]byte, 0, 2*ChunkSize)
		b.SetBytes(int64(2 * ChunkSize))
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			from := int32((i * 2) % chunks)
			batch, err := st.ReadChunkBatch(ctx, tenants[0], blobID, from, 2, dst)
			if err != nil {
				b.Fatalf("read chunk batch: %v", err)
			}
			if len(batch.Data) != 2*ChunkSize {
				b.Fatalf("read %d bytes, want %d", len(batch.Data), 2*ChunkSize)
			}
		}
	})
}
