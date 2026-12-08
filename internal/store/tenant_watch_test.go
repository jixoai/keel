package store

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

const (
	crossProcessDirEnv     = "KEEL_SQLITE_XPROC_DIR"
	crossProcessTenantEnv  = "KEEL_SQLITE_XPROC_TENANT"
	crossProcessSessionEnv = "KEEL_SQLITE_XPROC_SESSION"
)

// openCrossStorePair opens two Stores over the same SQLite control file and
// tenant directory, which is the two-process topology: each Store has its own
// connection pools, in-memory bus and LRU, and only the filesystem is shared.
func openCrossStorePair(t *testing.T) (stA, stB *Store, tenant, session uuid.UUID) {
	t.Helper()
	control := filepath.Join(t.TempDir(), "control.db")
	stA = openSQLiteTestStore(t, control)
	tenant, session = mustCreateSQLiteScope(t, stA)
	stB = openSQLiteTestStore(t, control)
	// Warm B's tenant file before A subscribes. The first open runs the
	// adapter's migration/trigger-refresh transaction, so doing it after the
	// probe starts would make that open commit look like a session event.
	if _, err := stB.LoadEvents(context.Background(), tenant, session, 0, 1); err != nil {
		t.Fatalf("warm second store's tenant file: %v", err)
	}
	return stA, stB, tenant, session
}

func waitForWatch(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// TestSQLiteCrossStoreSessionEventWakeup is the two-process contract: Store A
// subscribes to a session, Store B commits an event to the same tenant file,
// and A's subscriber is woken without A making the commit itself.
func TestSQLiteCrossStoreSessionEventWakeup(t *testing.T) {
	ctx := context.Background()
	stA, stB, tenant, session := openCrossStorePair(t)
	backend := sqliteBackendOf(t, stA)

	wake, cancel := stA.SubscribeSessionEvents(tenant, session)
	defer cancel()
	waitForWatch(t, "cross-process probe", func() bool { return backend.activeWatches() == 1 })

	if _, err := stB.AppendEvent(ctx, tenant, session, "test.cross.process", map[string]string{"n": "1"}); err != nil {
		t.Fatalf("append through the second store: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the second store's commit did not wake the first store's subscriber")
	}

	// The durable log is the truth, and the second store's write is visible to
	// the first store: the wakeup is not standing in for delivery.
	events, err := stA.LoadEvents(ctx, tenant, session, 0, 10)
	if err != nil {
		t.Fatalf("load events from the first store: %v", err)
	}
	if len(events) != 1 || events[0].Kind != "test.cross.process" {
		t.Fatalf("events = %+v, want the second store's commit", events)
	}
}

// TestSQLiteCrossStoreRollbackDoesNotWake pins the other half of the signal:
// SQLite increments data_version only for committed changes, so a rolled-back
// append must not wake subscribers.
func TestSQLiteCrossStoreRollbackDoesNotWake(t *testing.T) {
	ctx := context.Background()
	stA, stB, tenant, session := openCrossStorePair(t)
	backend := sqliteBackendOf(t, stA)

	wake, cancel := stA.SubscribeSessionEvents(tenant, session)
	defer cancel()
	waitForWatch(t, "cross-process probe", func() bool { return backend.activeWatches() == 1 })

	rollbackErr := errors.New("intentional rollback")
	err := stB.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key, created_at)
			 VALUES ($1, $2, $3, $4, $5, NULL, $6)`,
			tenant.String(), session.String(), 99, "test.rollback", "{}", time.Now().UnixMicro())
		if err != nil {
			return err
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("tenant-scoped rollback = %v, want the callback error", err)
	}

	// Longer than two poll intervals: a committed change would have fired.
	select {
	case <-wake:
		t.Fatal("a rolled-back append woke the subscriber")
	case <-time.After(700 * time.Millisecond):
	}
}

// TestSQLiteTenantWatchLifecycle pins the reference counting: subscribers
// share one probe per tenant, the probe outlives a partial unsubscribe, and the
// last cancel stops it and releases the tenant handle it held.
func TestSQLiteTenantWatchLifecycle(t *testing.T) {
	stA, _, tenant, session := openCrossStorePair(t)
	backend := sqliteBackendOf(t, stA)
	pool := backend.tenants

	if got := backend.activeWatches(); got != 0 {
		t.Fatalf("probes before any subscription = %d, want 0", got)
	}

	_, cancel1 := stA.SubscribeSessionEvents(tenant, session)
	_, cancel2 := stA.SubscribeSessionEvents(tenant, session)
	waitForWatch(t, "one shared probe", func() bool { return backend.activeWatches() == 1 })
	if got := stA.watchTenantCount(); got != 1 {
		t.Fatalf("tenant probes = %d, want 1 for two subscribers", got)
	}

	cancel2()
	if got := backend.activeWatches(); got != 1 {
		t.Fatalf("probes after one unsubscribe = %d, want 1", got)
	}

	cancel1()
	waitForWatch(t, "probe stop", func() bool { return backend.activeWatches() == 0 })
	if got := stA.watchTenantCount(); got != 0 {
		t.Fatalf("tenant probes after the last cancel = %d, want 0", got)
	}
	if refs := tenantHandleRefs(pool, tenant); refs != 0 {
		t.Fatalf("tenant handle refs after the probe stopped = %d, want 0", refs)
	}

	// A new subscription starts a fresh probe: a failed/stopped generation is
	// never reused.
	_, cancel3 := stA.SubscribeSessionEvents(tenant, session)
	defer cancel3()
	waitForWatch(t, "restarted probe", func() bool { return backend.activeWatches() == 1 })
}

// TestSQLiteTenantWatchStopsOnClose proves Store.Close stops the probes before
// closing the pools; the probe owns a separate pool and tenant-handle
// reference, so a skipped stop would leak both.
func TestSQLiteTenantWatchStopsOnClose(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "close.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	_, cancel := st.SubscribeSessionEvents(tenant, session)
	defer cancel()
	waitForWatch(t, "cross-process probe", func() bool { return backend.activeWatches() == 1 })

	st.Close()
	waitForWatch(t, "probe stop on close", func() bool { return backend.activeWatches() == 0 })
}

// TestSQLiteCrossProcessAppendHelper is the child half of the real two-process
// test. It opens its own Store over the shared files, warms the tenant file
// (its open-time migration/trigger refresh must not be mistaken for the event),
// announces readiness, waits for the parent, then appends one event.
func TestSQLiteCrossProcessAppendHelper(t *testing.T) {
	dir := os.Getenv(crossProcessDirEnv)
	if dir == "" {
		t.Skip("helper process only")
	}
	tenant, err := uuid.Parse(os.Getenv(crossProcessTenantEnv))
	if err != nil {
		t.Fatalf("helper tenant: %v", err)
	}
	session, err := uuid.Parse(os.Getenv(crossProcessSessionEnv))
	if err != nil {
		t.Fatalf("helper session: %v", err)
	}
	ctx := context.Background()
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + filepath.Join(dir, "control.db")})
	if err != nil {
		t.Fatalf("helper open: %v", err)
	}
	defer st.Close()
	if _, err := st.LoadEvents(ctx, tenant, session, 0, 1); err != nil {
		t.Fatalf("helper warm: %v", err)
	}
	fmt.Println("ready")
	if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
		t.Fatalf("helper stdin: %v", err)
	}
	if _, err := st.AppendEvent(ctx, tenant, session, "test.cross.process", map[string]string{"from": "child"}); err != nil {
		t.Fatalf("helper append: %v", err)
	}
}

// TestSQLiteCrossProcessSessionEventWakeup proves the wakeup across a real OS
// process boundary: the child process commits the event, the parent's probe
// sees the file change, and the parent's subscriber wakes. The two in-process
// Stores above prove the same connection semantics without process setup; this
// test is the issue's two-process reproduction.
func TestSQLiteCrossProcessSessionEventWakeup(t *testing.T) {
	if os.Getenv(crossProcessDirEnv) != "" {
		t.Skip("helper process")
	}
	ctx := context.Background()
	dir := t.TempDir()
	tenant, session := uuid.New(), uuid.New()
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + filepath.Join(dir, "control.db")})
	if err != nil {
		t.Fatalf("open parent store: %v", err)
	}
	t.Cleanup(st.Close)
	if created, err := st.CreateTenantReport(ctx, tenant, "xproc"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	backend := sqliteBackendOf(t, st)

	cmd := exec.Command(os.Args[0], "-test.run=^TestSQLiteCrossProcessAppendHelper$")
	cmd.Env = append(os.Environ(),
		crossProcessDirEnv+"="+dir,
		crossProcessTenantEnv+"="+tenant.String(),
		crossProcessSessionEnv+"="+session.String(),
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("helper stdout: %v", err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("helper stdin: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	ready := make(chan struct{})
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		if err == nil && strings.TrimSpace(line) == "ready" {
			close(ready)
		}
	}()
	select {
	case <-ready:
	case err := <-waited:
		t.Fatalf("helper exited before ready: %v\n%s", err, stderr.String())
	case <-time.After(15 * time.Second):
		t.Fatal("helper did not become ready")
	}

	wake, cancel := st.SubscribeSessionEvents(tenant, session)
	defer cancel()
	waitForWatch(t, "cross-process probe", func() bool { return backend.activeWatches() == 1 })

	if _, err := io.WriteString(stdin, "append\n"); err != nil {
		t.Fatalf("signal helper: %v", err)
	}
	// The child exits immediately after its commit; the probe signal can take
	// one poll interval longer, so a fast clean exit is not a failure. Only an
	// append error or the 5s budget is (the 30s fallback is still far away).
	var (
		exitErr error
		exited  bool
	)
	wakeTimer := time.NewTimer(5 * time.Second)
	defer wakeTimer.Stop()
	for woke := false; !woke; {
		select {
		case <-wake:
			woke = true
		case err := <-waited:
			exitErr, exited = err, true
			waited = nil
			if err != nil {
				t.Fatalf("helper append failed: %v\n%s", err, stderr.String())
			}
		case <-wakeTimer.C:
			t.Fatalf("a child process's append did not wake the parent subscriber (helper exited=%v err=%v)", exited, exitErr)
		}
	}
	if !exited {
		select {
		case err := <-waited:
			if err != nil {
				t.Fatalf("helper append failed: %v\n%s", err, stderr.String())
			}
		case <-time.After(5 * time.Second):
			t.Fatal("helper did not exit after its append")
		}
	}
}

// tenantHandleRefs reports the open handle's reference count (0 when the file
// is open but idle). The probe must release its own reference on stop.
func tenantHandleRefs(pool *tenantDBPool, tenantID uuid.UUID) int {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	h := pool.handles[tenantID]
	if h == nil {
		return 0
	}
	return h.refs
}
