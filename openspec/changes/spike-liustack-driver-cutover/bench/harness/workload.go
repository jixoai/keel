package harness

// Store-shaped workloads: event append (1/8 tenant files), 1k-event session
// load, checkpoint save/load, task list, blob chunk read/write and WAL
// checkpoint pressure. They share the driver modules and BaseDSN with the
// insert workload so modernc and liustack run identical SQL, pragmas and pool
// shapes.

import (
	"context"
	"database/sql"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const eventSchema = `
CREATE TABLE IF NOT EXISTS events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	tenant_id TEXT NOT NULL,
	session_id TEXT NOT NULL,
	seq INTEGER NOT NULL,
	kind TEXT NOT NULL,
	payload BLOB NOT NULL,
	created_us INTEGER NOT NULL,
	UNIQUE (tenant_id, session_id, seq)
);
CREATE INDEX IF NOT EXISTS events_session_seq ON events (tenant_id, session_id, seq);
`

const checkpointSchema = `
CREATE TABLE IF NOT EXISTS checkpoints (
	tenant_id TEXT NOT NULL,
	session_id TEXT NOT NULL,
	checkpoint_id TEXT NOT NULL,
	document BLOB NOT NULL,
	created_us INTEGER NOT NULL,
	PRIMARY KEY (tenant_id, session_id, checkpoint_id)
);
`

const taskSchema = `
CREATE TABLE IF NOT EXISTS tasks (
	task_id TEXT PRIMARY KEY,
	tenant_id TEXT NOT NULL,
	session_id TEXT NOT NULL,
	status TEXT NOT NULL,
	title TEXT NOT NULL,
	updated_us INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS tasks_list ON tasks (tenant_id, session_id, status, updated_us DESC);
`

const blobSchema = `
CREATE TABLE IF NOT EXISTS blob_chunks (
	blob_id TEXT NOT NULL,
	chunk_index INTEGER NOT NULL,
	data BLOB NOT NULL,
	PRIMARY KEY (blob_id, chunk_index)
);
`

// RunStoreWorkload dispatches one store-shaped workload.
func RunStoreWorkload(ctx context.Context, drv Driver, dir string, cfg Config) (Result, error) {
	res := Result{
		Driver:           drv.Name(),
		Mode:             cfg.Mode,
		Workload:         cfg.Workload,
		Workers:          cfg.Workers,
		InsertsPerWorker: cfg.Inserts,
		Batch:            cfg.Batch,
		DBPath:           dir,
		StartedAt:        time.Now().UTC().Format(time.RFC3339),
		GoVersion:        runtime.Version(),
		Platform:         runtime.GOOS + "/" + runtime.GOARCH,
	}
	var err error
	switch cfg.Workload {
	case "event":
		err = runEventAppend(ctx, drv, dir, cfg, &res)
	case "event-load":
		err = runEventLoad(ctx, drv, dir, cfg, &res)
	case "checkpoint":
		err = runCheckpoint(ctx, drv, dir, cfg, &res)
	case "task-list":
		err = runTaskList(ctx, drv, dir, cfg, &res)
	case "blob":
		err = runBlob(ctx, drv, dir, cfg, &res)
	case "wal":
		err = runWALPressure(ctx, drv, dir, cfg, &res)
	default:
		return res, fmt.Errorf("unknown workload %q", cfg.Workload)
	}
	res.DriverStats = drv.Stats()
	return res, err
}

func openBenchDB(drv Driver, path string, cfg Config, maxConns int) (*sql.DB, error) {
	db, err := drv.Open(drv.DSN(path, cfg), maxConns)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func execSchema(ctx context.Context, db *sql.DB, schema string) error {
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	return nil
}

// phaseRun aggregates worker outcomes.
type phaseRun struct {
	successes int64
	failures  int64
	busy      int64
	locked    int64
	ops       int64
	latencies []int64
	firstErr  string
	errorMu   sync.Mutex
}

func (p *phaseRun) addResult(lat time.Duration, ops int64) {
	p.latencies = append(p.latencies, lat.Microseconds())
	p.successes += ops
	p.ops++
}

func (p *phaseRun) addError(err error, class ErrorClass) {
	p.failures++
	p.ops++
	if class.Primary == 5 {
		p.busy++
	}
	if class.Primary == 6 {
		p.locked++
	}
	p.errorMu.Lock()
	if p.firstErr == "" {
		p.firstErr = err.Error()
	}
	p.errorMu.Unlock()
}

// runConcurrent starts workers together and merges their phase results.
func runConcurrent(workers int, fn func(worker int, out *phaseRun)) phaseRun {
	out := phaseRun{}
	parts := make([]phaseRun, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			fn(i, &parts[i])
		}(w)
	}
	close(start)
	wg.Wait()
	for i := range parts {
		out.successes += parts[i].successes
		out.failures += parts[i].failures
		out.busy += parts[i].busy
		out.locked += parts[i].locked
		out.ops += parts[i].ops
		out.latencies = append(out.latencies, parts[i].latencies...)
		if out.firstErr == "" {
			out.firstErr = parts[i].firstErr
		}
	}
	return out
}

func finishResult(res *Result, out phaseRun, started time.Time, rssBefore int64, peak *atomic.Int64, paths ...string) {
	elapsed := time.Since(started)
	res.DurationMS = float64(elapsed.Microseconds()) / 1000
	res.Successes = out.successes
	res.Failures = out.failures
	res.BusyErrors = out.busy
	res.LockedErrors = out.locked
	res.Operations = out.ops
	res.FirstError = out.firstErr
	slices.Sort(out.latencies)
	res.Latency = latencyStats(out.latencies)
	res.ThroughputOpsSec = float64(out.ops) / elapsed.Seconds()
	res.ThroughputInsertsSec = float64(out.successes) / elapsed.Seconds()
	res.Memory.RSSAfterBytes = readRSS()
	res.Memory.RSSPeakBytes = peak.Load()
	res.Memory.RSSBeforeBytes = rssBefore
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	res.Memory.GoHeapAfter = int64(ms.HeapAlloc)
	res.Memory.GoSysAfter = int64(ms.Sys)
	for _, p := range paths {
		res.DBBytes += fileSize(p)
		res.WALBytes += fileSize(p + "-wal")
	}
}

func startSampler(rssBefore int64) (stop func(), peak *atomic.Int64) {
	p := new(atomic.Int64)
	p.Store(rssBefore)
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if rss := readRSS(); rss > p.Load() {
					p.Store(rss)
				}
			}
		}
	}()
	return func() { close(done); wg.Wait() }, p
}

func payloadOf(n int) []byte {
	p := make([]byte, n)
	for i := range p {
		p[i] = byte('a' + i%26)
	}
	return p
}

// runEventAppend models the store's event append: one file per tenant, a
// BEGIN IMMEDIATE transaction per batch, UNIQUE(tenant, session, seq) and a
// session sequence index.
func runEventAppend(ctx context.Context, drv Driver, dir string, cfg Config, res *Result) error {
	tenants := cfg.Tenants
	if tenants < 1 {
		tenants = 1
	}
	type tenantDB struct {
		path string
		db   *sql.DB
	}
	pools := make([]tenantDB, tenants)
	var paths []string
	defer func() {
		for _, t := range pools {
			if t.db != nil {
				t.db.Close()
			}
		}
	}()
	for i := 0; i < tenants; i++ {
		path := fmt.Sprintf("%s/tenant-%02d.db", dir, i)
		db, err := openBenchDB(drv, path, cfg, 2)
		if err != nil {
			return fmt.Errorf("open tenant %d: %w", i, err)
		}
		if err := execSchema(ctx, db, eventSchema); err != nil {
			db.Close()
			return err
		}
		pools[i] = tenantDB{path: path, db: db}
		paths = append(paths, path)
	}
	payload := payloadOf(cfg.PayloadBytes)
	insert := `INSERT INTO events (tenant_id, session_id, seq, kind, payload, created_us) VALUES (?, ?, ?, 'message', ?, ?)`

	// Warmup on separate sessions, then remove them.
	if cfg.Warmup > 0 {
		for w := 0; w < cfg.Workers; w++ {
			t := pools[w%tenants]
			for i := 0; i < cfg.Warmup; i++ {
				if _, err := t.db.ExecContext(ctx, insert, fmt.Sprintf("tenant-%02d", w%tenants), fmt.Sprintf("warm-%02d", w), i, payload, time.Now().UnixMicro()); err != nil {
					return fmt.Errorf("warmup: %w", err)
				}
			}
		}
		for _, t := range pools {
			if _, err := t.db.ExecContext(ctx, `DELETE FROM events WHERE session_id LIKE 'warm-%'`); err != nil {
				return fmt.Errorf("warmup reset: %w", err)
			}
		}
	}

	rssBefore := readRSS()
	stop, peak := startSampler(rssBefore)
	started := time.Now()
	out := runConcurrent(cfg.Workers, func(w int, local *phaseRun) {
		t := pools[w%tenants]
		tenant := fmt.Sprintf("tenant-%02d", w%tenants)
		session := fmt.Sprintf("s-%02d", w)
		batch := cfg.Batch
		for i := 0; i < cfg.Inserts; i += batch {
			t0 := time.Now()
			err := func() error {
				tx, err := t.db.BeginTx(ctx, nil)
				if err != nil {
					return err
				}
				for j := 0; j < batch; j++ {
					seq := w*1_000_000 + i + j
					if _, err := tx.ExecContext(ctx, insert, tenant, session, seq, payload, time.Now().UnixMicro()); err != nil {
						_ = tx.Rollback()
						return err
					}
				}
				return tx.Commit()
			}()
			if err != nil {
				local.addError(err, drv.Classify(err))
				continue
			}
			local.addResult(time.Since(t0), int64(batch))
		}
	})
	stop()
	finishResult(res, out, started, rssBefore, peak, paths...)
	return nil
}

// runEventLoad measures loading a 1k-event session by tenant/session/seq.
func runEventLoad(ctx context.Context, drv Driver, dir string, cfg Config, res *Result) error {
	path := dir + "/load.db"
	db, err := openBenchDB(drv, path, cfg, cfg.Workers+2)
	if err != nil {
		return err
	}
	defer db.Close()
	payload := payloadOf(cfg.PayloadBytes)
	insert := `INSERT INTO events (tenant_id, session_id, seq, kind, payload, created_us) VALUES (?, ?, ?, 'message', ?, ?)`
	if _, err := db.ExecContext(ctx, eventSchema); err != nil {
		return err
	}
	sessions := cfg.Workers
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for s := 0; s < sessions; s++ {
		for i := 0; i < cfg.Rows; i++ {
			if _, err := tx.ExecContext(ctx, insert, "tenant-load", fmt.Sprintf("s-%02d", s), i, payload, time.Now().UnixMicro()); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("setup session %d: %w", s, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	const load = `SELECT id, seq, kind, payload, created_us FROM events WHERE tenant_id = ? AND session_id = ? AND seq > ? ORDER BY seq LIMIT ?`
	rssBefore := readRSS()
	stop, peak := startSampler(rssBefore)
	started := time.Now()
	out := runConcurrent(cfg.Workers, func(w int, local *phaseRun) {
		for i := 0; i < cfg.Inserts; i++ {
			t0 := time.Now()
			rows, err := db.QueryContext(ctx, load, "tenant-load", fmt.Sprintf("s-%02d", w), -1, cfg.Rows)
			if err != nil {
				local.addError(err, drv.Classify(err))
				continue
			}
			n := 0
			for rows.Next() {
				var id, seq, created int64
				var kind string
				var body []byte
				if err := rows.Scan(&id, &seq, &kind, &body, &created); err != nil {
					rows.Close()
					local.addError(err, drv.Classify(err))
					n = -1
					break
				}
				n++
			}
			if n >= 0 {
				if err := rows.Err(); err != nil {
					local.addError(err, drv.Classify(err))
				} else if n != cfg.Rows {
					local.addError(fmt.Errorf("loaded %d rows, want %d", n, cfg.Rows), ErrorClass{})
				} else {
					local.addResult(time.Since(t0), 1)
				}
			}
			rows.Close()
		}
	})
	stop()
	finishResult(res, out, started, rssBefore, peak, path)
	return nil
}

// runCheckpoint measures a 64 KiB checkpoint document save and load.
func runCheckpoint(ctx context.Context, drv Driver, dir string, cfg Config, res *Result) error {
	path := dir + "/checkpoint.db"
	db, err := openBenchDB(drv, path, cfg, cfg.Workers+2)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, checkpointSchema); err != nil {
		return err
	}
	doc := payloadOf(64 << 10)
	save := `INSERT OR REPLACE INTO checkpoints (tenant_id, session_id, checkpoint_id, document, created_us) VALUES (?, ?, ?, ?, ?)`
	load := `SELECT document FROM checkpoints WHERE tenant_id = ? AND session_id = ? AND checkpoint_id = ?`
	rssBefore := readRSS()
	stop, peak := startSampler(rssBefore)
	started := time.Now()
	out := runConcurrent(cfg.Workers, func(w int, local *phaseRun) {
		session := fmt.Sprintf("s-%02d", w)
		for i := 0; i < cfg.Inserts; i++ {
			id := fmt.Sprintf("cp-%d", i%8)
			t0 := time.Now()
			err := func() error {
				tx, err := db.BeginTx(ctx, nil)
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, save, "tenant-cp", session, id, doc, time.Now().UnixMicro()); err != nil {
					_ = tx.Rollback()
					return err
				}
				return tx.Commit()
			}()
			if err != nil {
				local.addError(err, drv.Classify(err))
				continue
			}
			local.addResult(time.Since(t0), 1)

			t1 := time.Now()
			var got []byte
			if err := db.QueryRowContext(ctx, load, "tenant-cp", session, id).Scan(&got); err != nil {
				local.addError(err, drv.Classify(err))
				continue
			}
			if len(got) != len(doc) {
				local.addError(fmt.Errorf("checkpoint %s: %d bytes, want %d", id, len(got), len(doc)), ErrorClass{})
				continue
			}
			local.addResult(time.Since(t1), 1)
		}
	})
	stop()
	finishResult(res, out, started, rssBefore, peak, path)
	return nil
}

// runTaskList measures the store's bounded task-card list query.
func runTaskList(ctx context.Context, drv Driver, dir string, cfg Config, res *Result) error {
	path := dir + "/tasks.db"
	db, err := openBenchDB(drv, path, cfg, cfg.Workers+2)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, taskSchema); err != nil {
		return err
	}
	insert := `INSERT INTO tasks (task_id, tenant_id, session_id, status, title, updated_us) VALUES (?, ?, ?, ?, ?, ?)`
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	statuses := []string{"pending", "running", "blocked", "done"}
	for s := 0; s < cfg.Workers; s++ {
		for i := 0; i < cfg.Rows; i++ {
			if _, err := tx.ExecContext(ctx, insert, fmt.Sprintf("t-%02d-%04d", s, i), "tenant-task", fmt.Sprintf("s-%02d", s), statuses[i%len(statuses)], fmt.Sprintf("task %d", i), int64(i)); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	const list = `SELECT task_id, status, title, updated_us FROM tasks WHERE tenant_id = ? AND session_id = ? AND status IN ('pending','running') ORDER BY updated_us DESC LIMIT 50`
	rssBefore := readRSS()
	stop, peak := startSampler(rssBefore)
	started := time.Now()
	out := runConcurrent(cfg.Workers, func(w int, local *phaseRun) {
		for i := 0; i < cfg.Inserts; i++ {
			t0 := time.Now()
			rows, err := db.QueryContext(ctx, list, "tenant-task", fmt.Sprintf("s-%02d", w))
			if err != nil {
				local.addError(err, drv.Classify(err))
				continue
			}
			n := 0
			for rows.Next() {
				var id, status, title string
				var updated int64
				if err := rows.Scan(&id, &status, &title, &updated); err != nil {
					n = -1
					local.addError(err, drv.Classify(err))
					break
				}
				n++
			}
			rows.Close()
			if n >= 0 {
				local.addResult(time.Since(t0), 1)
			}
		}
	})
	stop()
	finishResult(res, out, started, rssBefore, peak, path)
	return nil
}

// runBlob measures 16 x chunk-sized blob writes in one transaction and a full
// blob read.
func runBlob(ctx context.Context, drv Driver, dir string, cfg Config, res *Result) error {
	path := dir + "/blob.db"
	db, err := openBenchDB(drv, path, cfg, cfg.Workers+2)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, blobSchema); err != nil {
		return err
	}
	chunk := payloadOf(cfg.ChunkBytes)
	const chunks = 16
	const insert = `INSERT OR REPLACE INTO blob_chunks (blob_id, chunk_index, data) VALUES (?, ?, ?)`
	const read = `SELECT data FROM blob_chunks WHERE blob_id = ? ORDER BY chunk_index`
	rssBefore := readRSS()
	stop, peak := startSampler(rssBefore)
	started := time.Now()
	out := runConcurrent(cfg.Workers, func(w int, local *phaseRun) {
		blobID := fmt.Sprintf("blob-%02d", w)
		for i := 0; i < cfg.Inserts; i++ {
			t0 := time.Now()
			err := func() error {
				tx, err := db.BeginTx(ctx, nil)
				if err != nil {
					return err
				}
				for c := 0; c < chunks; c++ {
					if _, err := tx.ExecContext(ctx, insert, blobID, c, chunk); err != nil {
						_ = tx.Rollback()
						return err
					}
				}
				return tx.Commit()
			}()
			if err != nil {
				local.addError(err, drv.Classify(err))
				continue
			}
			local.addResult(time.Since(t0), chunks)

			t1 := time.Now()
			rows, err := db.QueryContext(ctx, read, blobID)
			if err != nil {
				local.addError(err, drv.Classify(err))
				continue
			}
			n := 0
			for rows.Next() {
				var data []byte
				if err := rows.Scan(&data); err != nil {
					n = -1
					local.addError(err, drv.Classify(err))
					break
				}
				n += len(data)
			}
			rows.Close()
			if n >= 0 {
				local.addResult(time.Since(t1), 1)
			}
		}
	})
	stop()
	finishResult(res, out, started, rssBefore, peak, path)
	return nil
}

// runWALPressure keeps read snapshots open while writers append, so the WAL
// cannot be fully checkpointed; it records writer throughput, busy errors and
// the final checkpoint result.
func runWALPressure(ctx context.Context, drv Driver, dir string, cfg Config, res *Result) error {
	path := dir + "/wal.db"
	db, err := openBenchDB(drv, path, cfg, cfg.Workers+2)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, eventSchema); err != nil {
		return err
	}
	payload := payloadOf(cfg.PayloadBytes)
	const insert = `INSERT INTO events (tenant_id, session_id, seq, kind, payload, created_us) VALUES (?, ?, ?, 'message', ?, ?)`
	if _, err := db.ExecContext(ctx, insert, "tenant-wal", "seed", 0, payload, time.Now().UnixMicro()); err != nil {
		return err
	}

	readers := make([]*sql.DB, cfg.Readers)
	for i := range readers {
		readers[i], err = openBenchDB(drv, path, cfg, 1)
		if err != nil {
			return err
		}
		defer readers[i].Close()
	}
	readerCtx, stopReaders := context.WithCancel(ctx)
	var readerWG sync.WaitGroup
	for i, rdb := range readers {
		readerWG.Add(1)
		go func(id int, r *sql.DB) {
			defer readerWG.Done()
			conn, err := r.Conn(readerCtx)
			if err != nil {
				return
			}
			defer conn.Close()
			for readerCtx.Err() == nil {
				if _, err := conn.ExecContext(readerCtx, "BEGIN"); err != nil {
					return
				}
				var body []byte
				_ = conn.QueryRowContext(readerCtx, `SELECT payload FROM events WHERE tenant_id = ? AND session_id = ? LIMIT 1`, "tenant-wal", "seed").Scan(&body)
				select {
				case <-readerCtx.Done():
				case <-time.After(time.Duration(10+id*5) * time.Millisecond):
				}
				if _, err := conn.ExecContext(readerCtx, "ROLLBACK"); err != nil {
					return
				}
			}
		}(i, rdb)
	}

	res.WALBytesBefore = fileSize(path + "-wal")
	rssBefore := readRSS()
	stop, peak := startSampler(rssBefore)
	started := time.Now()
	out := runConcurrent(cfg.Workers, func(w int, local *phaseRun) {
		for i := 0; i < cfg.Inserts; i += cfg.Batch {
			t0 := time.Now()
			err := func() error {
				tx, err := db.BeginTx(ctx, nil)
				if err != nil {
					return err
				}
				for j := 0; j < cfg.Batch; j++ {
					if _, err := tx.ExecContext(ctx, insert, "tenant-wal", fmt.Sprintf("w-%02d", w), w*1_000_000+i+j, payload, time.Now().UnixMicro()); err != nil {
						_ = tx.Rollback()
						return err
					}
				}
				return tx.Commit()
			}()
			if err != nil {
				local.addError(err, drv.Classify(err))
				continue
			}
			local.addResult(time.Since(t0), int64(cfg.Batch))
		}
	})
	stopReaders()
	readerWG.Wait()
	stop()
	res.WALBytesAfter = fileSize(path + "-wal")

	var busy, logFrames, checkpointed int64
	if err := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)").Scan(&busy, &logFrames, &checkpointed); err == nil {
		res.CheckpointBusy, res.CheckpointLogFrames, res.CheckpointedFrames = busy, logFrames, checkpointed
	}
	finishResult(res, out, started, rssBefore, peak, path)
	if res.WALBytesAfter == 0 {
		res.WALBytesAfter = fileSize(path + "-wal")
	}
	return nil
}
