// Package harness runs the same concurrent-write workload against one SQLite
// driver. The driver-specific main packages live in sibling modules because
// modernc.org/sqlite and github.com/liustack/sqlite both register the
// "sqlite" driver name and cannot be linked into one process.
package harness

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Driver is the per-process adapter supplied by the driver-specific main.
type Driver interface {
	Name() string
	// DSN returns the file: URI for path. cfg carries the shared pragmas.
	DSN(path string, cfg Config) string
	Open(dsn string, maxConns int) (*sql.DB, error)
	// Classify reports SQLite result codes for err. extended is the code the
	// adapter's Classify currently expects (modernc returns it from Code;
	// liustack keeps it in ExtendedCode).
	Classify(err error) ErrorClass
	// Stats returns driver-specific counters sampled before Close. It may be
	// nil. The value must be JSON-marshalable.
	Stats() any
}

// ErrorClass is one classified driver error.
type ErrorClass struct {
	Primary  int
	Extended int
	Known    bool
}

// Config is the workload shared by both drivers.
type Config struct {
	Workers      int
	Inserts      int // inserts/rows/operations per worker
	Batch        int // rows per transaction (tx mode only)
	Mode         string
	BusyTimeout  time.Duration
	PayloadBytes int
	Warmup       int // inserts per worker before the measured phase
	Seed         int64
	// Store-shaped workload knobs (see workload.go).
	Workload   string
	Tenants    int // number of tenant files for event-append
	Readers    int // concurrent long readers for wal-pressure
	ChunkBytes int // blob chunk size
	Rows       int // rows per session/table for load/list workloads
}

// LatencyStats is the measured per-operation latency in microseconds.
type LatencyStats struct {
	Count int64   `json:"count"`
	Mean  float64 `json:"mean_us"`
	P50   float64 `json:"p50_us"`
	P95   float64 `json:"p95_us"`
	P99   float64 `json:"p99_us"`
	Max   float64 `json:"max_us"`
}

// MemoryStats records process and Go memory around the measured phase.
type MemoryStats struct {
	RSSBeforeBytes int64 `json:"rss_before_bytes"`
	RSSAfterBytes  int64 `json:"rss_after_bytes"`
	RSSPeakBytes   int64 `json:"rss_peak_bytes"`
	GoHeapBefore   int64 `json:"go_heap_before_bytes"`
	GoHeapAfter    int64 `json:"go_heap_after_bytes"`
	GoSysAfter     int64 `json:"go_sys_after_bytes"`
}

// Result is one measured run.
type Result struct {
	Driver               string           `json:"driver"`
	Mode                 string           `json:"mode"`
	Workers              int              `json:"workers"`
	InsertsPerWorker     int              `json:"inserts_per_worker"`
	Batch                int              `json:"batch"`
	TotalInsertAttempts  int64            `json:"total_insert_attempts"`
	DurationMS           float64          `json:"duration_ms"`
	ThroughputInsertsSec float64          `json:"throughput_inserts_per_sec"`
	ThroughputTxSec      float64          `json:"throughput_transactions_per_sec"`
	Successes            int64            `json:"successes"`
	Failures             int64            `json:"failures"`
	BusyErrors           int64            `json:"busy_errors"`
	LockedErrors         int64            `json:"locked_errors"`
	ErrorCounts          map[string]int64 `json:"error_counts,omitempty"`
	FirstError           string           `json:"first_error,omitempty"`
	Latency              LatencyStats     `json:"latency"`
	Memory               MemoryStats      `json:"memory"`
	DBPath               string           `json:"db_path"`
	DBBytes              int64            `json:"db_bytes"`
	WALBytes             int64            `json:"wal_bytes"`
	DriverStats          any              `json:"driver_stats,omitempty"`
	Workload             string           `json:"workload,omitempty"`
	Operations           int64            `json:"operations,omitempty"`
	ThroughputOpsSec     float64          `json:"throughput_ops_per_sec,omitempty"`
	WALBytesBefore       int64            `json:"wal_bytes_before,omitempty"`
	WALBytesAfter        int64            `json:"wal_bytes_after,omitempty"`
	CheckpointBusy       int64            `json:"checkpoint_busy,omitempty"`
	CheckpointLogFrames  int64            `json:"checkpoint_log_frames,omitempty"`
	CheckpointedFrames   int64            `json:"checkpointed_frames,omitempty"`
	StartedAt            string           `json:"started_at"`
	GoVersion            string           `json:"go_version"`
	Platform             string           `json:"platform"`
}

// PhaseResult is the aggregate of one phase.
type PhaseResult struct {
	Successes    int64
	Failures     int64
	Busy         int64
	Locked       int64
	Transactions int64
	ErrorCounts  map[string]int64
	FirstError   string
	LatencyUS    []int64
}

// Main parses the shared flags, runs one measured workload, and prints JSON.
func Main(drv Driver) {
	var (
		workers = flag.Int("workers", 64, "concurrent worker goroutines")
		inserts = flag.Int("inserts", 500, "inserts per worker")
		batch   = flag.Int("batch", 1, "rows per transaction in tx mode")
		mode    = flag.String("mode", "tx", "tx or autocommit")
		busy    = flag.Duration("busy", 5*time.Second, "SQLite busy_timeout")
		payload = flag.Int("payload", 256, "payload bytes per row")
		warmup  = flag.Int("warmup", 100, "warmup inserts per worker")
		dir     = flag.String("dir", "", "directory for the database file (default: a temp dir)")
		out     = flag.String("out", "", "write the JSON result to this file as well as stdout")
		work    = flag.String("workload", "insert", "insert|event|event-load|checkpoint|task-list|blob|wal")
		tenants = flag.Int("tenants", 1, "tenant files for the event workload (1 or 8)")
		readers = flag.Int("readers", 2, "long readers for the wal workload")
		chunk   = flag.Int("chunk", 65536, "blob chunk bytes")
		rows    = flag.Int("rows", 1000, "rows per session/table for load/list workloads")
	)
	flag.Parse()
	if *workers < 1 || *inserts < 1 || *batch < 1 || *payload < 0 || *warmup < 0 {
		fmt.Fprintln(os.Stderr, "workers, inserts and batch must be positive; payload and warmup non-negative")
		os.Exit(2)
	}
	if *tenants < 1 || *readers < 0 || *chunk < 1 || *rows < 1 {
		fmt.Fprintln(os.Stderr, "tenants, chunk and rows must be positive; readers non-negative")
		os.Exit(2)
	}
	if *mode != "tx" && *mode != "autocommit" {
		fmt.Fprintln(os.Stderr, `mode must be "tx" or "autocommit"`)
		os.Exit(2)
	}
	switch *work {
	case "insert", "event", "event-load", "checkpoint", "task-list", "blob", "wal":
	default:
		fmt.Fprintln(os.Stderr, `workload must be insert, event, event-load, checkpoint, task-list, blob or wal`)
		os.Exit(2)
	}
	path := *dir
	if path == "" {
		var err error
		path, err = os.MkdirTemp("", "keel-sqlite-bench-")
		if err != nil {
			fmt.Fprintln(os.Stderr, "temp dir:", err)
			os.Exit(1)
		}
		defer os.RemoveAll(path)
	}
	cfg := Config{
		Workers:      *workers,
		Inserts:      *inserts,
		Batch:        *batch,
		Mode:         *mode,
		BusyTimeout:  *busy,
		PayloadBytes: *payload,
		Warmup:       *warmup,
		Seed:         time.Now().UnixNano(),
		Workload:     *work,
		Tenants:      *tenants,
		Readers:      *readers,
		ChunkBytes:   *chunk,
		Rows:         *rows,
	}
	var res Result
	var err error
	if cfg.Workload == "insert" {
		res, err = Run(context.Background(), drv, path+"/bench.db", cfg)
	} else {
		res, err = RunStoreWorkload(context.Background(), drv, path, cfg)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "benchmark:", err)
		os.Exit(1)
	}
	body, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "json:", err)
		os.Exit(1)
	}
	fmt.Println(string(body))
	if *out != "" {
		if err := os.WriteFile(*out, append(body, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "write result:", err)
			os.Exit(1)
		}
	}
}

// Run performs warmup, then the measured phase on one database file.
func Run(ctx context.Context, drv Driver, path string, cfg Config) (Result, error) {
	res := Result{
		Driver:           drv.Name(),
		Mode:             cfg.Mode,
		Workers:          cfg.Workers,
		InsertsPerWorker: cfg.Inserts,
		Batch:            cfg.Batch,
		DBPath:           path,
		StartedAt:        time.Now().UTC().Format(time.RFC3339),
		GoVersion:        runtime.Version(),
		Platform:         runtime.GOOS + "/" + runtime.GOARCH,
	}
	dsn := drv.DSN(path, cfg)
	db, err := drv.Open(dsn, cfg.Workers)
	if err != nil {
		return res, fmt.Errorf("open: %w", err)
	}
	defer db.Close()
	if err := createSchema(ctx, db); err != nil {
		return res, err
	}
	if cfg.Warmup > 0 {
		warm := cfg
		warm.Inserts = cfg.Warmup
		warm.Mode = cfg.Mode
		// Warmup is not measured; errors are reported in the measured phase.
		_, _ = runPhase(ctx, db, warm, drv.Classify)
		if err := resetTable(ctx, db); err != nil {
			return res, fmt.Errorf("warmup reset: %w", err)
		}
	}

	rssBefore := readRSS()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	res.Memory.RSSBeforeBytes = rssBefore
	res.Memory.GoHeapBefore = int64(ms.HeapAlloc)

	stop := make(chan struct{})
	var peak atomic.Int64
	peak.Store(rssBefore)
	var sampler sync.WaitGroup
	sampler.Add(1)
	go func() {
		defer sampler.Done()
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if rss := readRSS(); rss > peak.Load() {
					peak.Store(rss)
				}
			}
		}
	}()

	start := time.Now()
	phase, err := runPhase(ctx, db, cfg, drv.Classify)
	duration := time.Since(start)
	close(stop)
	sampler.Wait()
	res.DurationMS = float64(duration.Microseconds()) / 1000
	if err != nil {
		// A phase error is a driver-level failure (for example open/migrate);
		// worker statement errors are counted, not returned.
		return res, err
	}

	res.Successes = phase.Successes
	res.Failures = phase.Failures
	res.BusyErrors = phase.Busy
	res.LockedErrors = phase.Locked
	res.ErrorCounts = phase.ErrorCounts
	res.FirstError = phase.FirstError
	res.TotalInsertAttempts = int64(cfg.Workers) * int64(cfg.Inserts)
	res.ThroughputInsertsSec = float64(phase.Successes) / duration.Seconds()
	res.ThroughputTxSec = float64(phase.Transactions) / duration.Seconds()
	res.Latency = latencyStats(phase.LatencyUS)

	res.Memory.RSSAfterBytes = readRSS()
	res.Memory.RSSPeakBytes = peak.Load()
	runtime.ReadMemStats(&ms)
	res.Memory.GoHeapAfter = int64(ms.HeapAlloc)
	res.Memory.GoSysAfter = int64(ms.Sys)

	res.DriverStats = drv.Stats()
	res.DBBytes = fileSize(path)
	res.WALBytes = fileSize(path + "-wal")
	return res, nil
}

const insertSQL = `INSERT INTO bench_rows (tenant_id, worker, seq, payload, created_us) VALUES (?, ?, ?, ?, ?)`

func createSchema(ctx context.Context, db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS bench_rows (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			tenant_id TEXT NOT NULL,
			worker INTEGER NOT NULL,
			seq INTEGER NOT NULL,
			payload BLOB NOT NULL,
			created_us INTEGER NOT NULL,
			UNIQUE (worker, seq)
		)`,
		`CREATE INDEX IF NOT EXISTS bench_rows_tenant ON bench_rows (tenant_id, seq)`,
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("schema: %w", err)
		}
	}
	return nil
}

func resetTable(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM bench_rows`); err != nil {
		return err
	}
	// Drop the WAL frames the warmup wrote. A busy checkpoint is not fatal;
	// the measured phase does not depend on the WAL length being zero.
	_, _ = db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return nil
}

func runPhase(ctx context.Context, db *sql.DB, cfg Config, classify func(error) ErrorClass) (PhaseResult, error) {
	out := PhaseResult{ErrorCounts: map[string]int64{}}
	latencies := make([][]int64, cfg.Workers)
	payload := make([]byte, cfg.PayloadBytes)
	for i := range payload {
		payload[i] = byte('a' + i%26)
	}
	var (
		wg       sync.WaitGroup
		firstMu  sync.Mutex
		firstErr string
		start    = make(chan struct{})
	)
	perWorker := cfg.Inserts
	batches := cfg.Batch
	if cfg.Mode == "autocommit" {
		// Autocommit is one statement per insert; batch is ignored.
		batches = 1
	}
	for w := 0; w < cfg.Workers; w++ {
		wg.Add(1)
		latencies[w] = make([]int64, 0, perWorker/batches)
		go func(worker int) {
			defer wg.Done()
			<-start
			tenant := fmt.Sprintf("tenant-%02d", worker%4)
			local := PhaseResult{ErrorCounts: map[string]int64{}}
			for seq := worker * 1_000_000; seq < worker*1_000_000+perWorker; seq += batches {
				t0 := time.Now()
				var err error
				if cfg.Mode == "tx" {
					err = insertTx(ctx, db, tenant, worker, seq, batches, payload)
					local.Transactions++
				} else {
					_, err = db.ExecContext(ctx, insertSQL, tenant, worker, seq, payload, t0.UnixMicro())
					local.Transactions++
				}
				lat := time.Since(t0).Microseconds()
				latencies[worker] = append(latencies[worker], lat)
				if err != nil {
					local.Failures++
					class := classify(err)
					key := errorKey(class)
					local.ErrorCounts[key]++
					if class.Primary == 5 {
						local.Busy++
					}
					if class.Primary == 6 {
						local.Locked++
					}
					firstMu.Lock()
					if firstErr == "" {
						firstErr = err.Error()
					}
					firstMu.Unlock()
					continue
				}
				if cfg.Mode == "tx" {
					local.Successes += int64(batches)
				} else {
					local.Successes++
				}
			}
			firstMu.Lock()
			out.Successes += local.Successes
			out.Failures += local.Failures
			out.Busy += local.Busy
			out.Locked += local.Locked
			out.Transactions += local.Transactions
			for k, v := range local.ErrorCounts {
				out.ErrorCounts[k] += v
			}
			firstMu.Unlock()
		}(w)
	}
	close(start)
	wg.Wait()
	out.FirstError = firstErr
	for _, lats := range latencies {
		out.LatencyUS = append(out.LatencyUS, lats...)
	}
	slices.Sort(out.LatencyUS)
	return out, nil
}

func insertTx(ctx context.Context, db *sql.DB, tenant string, worker, seq, batch int, payload []byte) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for j := 0; j < batch; j++ {
		if _, err := tx.ExecContext(ctx, insertSQL, tenant, worker, seq+j, payload, time.Now().UnixMicro()); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// BaseDSN is the pragma set both drivers share. It mirrors the production
// adapter's WAL/NORMAL/foreign_keys/recursive_triggers/busy_timeout/2MiB cache
// settings and BEGIN IMMEDIATE transaction mode.
func BaseDSN(path string, cfg Config) string {
	u := url.URL{Scheme: "file", Path: path}
	q := url.Values{}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", cfg.BusyTimeout.Milliseconds()))
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "recursive_triggers(1)")
	q.Add("_pragma", "cache_size(-2000)")
	q.Set("_txlock", "immediate")
	u.RawQuery = q.Encode()
	return u.String()
}

func errorKey(c ErrorClass) string {
	if !c.Known {
		return "UNKNOWN"
	}
	return fmt.Sprintf("SQLITE_%d/%d", c.Primary, c.Extended)
}

func latencyStats(samples []int64) LatencyStats {
	if len(samples) == 0 {
		return LatencyStats{}
	}
	var sum int64
	for _, v := range samples {
		sum += v
	}
	pct := func(q float64) float64 {
		idx := int(math.Ceil(q*float64(len(samples)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(samples) {
			idx = len(samples) - 1
		}
		return float64(samples[idx])
	}
	return LatencyStats{
		Count: int64(len(samples)),
		Mean:  float64(sum) / float64(len(samples)),
		P50:   pct(0.50),
		P95:   pct(0.95),
		P99:   pct(0.99),
		Max:   float64(samples[len(samples)-1]),
	}
}

func readRSS() int64 {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return 0
	}
	kb, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return 0
	}
	return kb * 1024
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}
