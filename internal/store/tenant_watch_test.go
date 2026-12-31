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
	"sync"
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

// drainStartupWake consumes the watcher's startup coarse wake (the baseline
// window), so the next wake assertion is about the commit under test.
func drainStartupWake(t *testing.T, wake <-chan struct{}) {
	t.Helper()
	select {
	case <-wake:
	case <-time.After(3 * time.Second):
		t.Fatal("cdc watcher did not publish its startup baseline wake")
	}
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
	waitForWatch(t, "cross-process cdc watcher", func() bool { return backend.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake)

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
	waitForWatch(t, "cross-process cdc watcher", func() bool { return backend.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake)

	rollbackErr := errors.New("intentional rollback")
	err := stB.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, NULL, ?6)`,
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

	if got := backend.identityCDCActiveWatches(); got != 0 {
		t.Fatalf("identity watchers before any subscription = %d, want 0", got)
	}

	_, cancel1 := stA.SubscribeSessionEvents(tenant, session)
	_, cancel2 := stA.SubscribeSessionEvents(tenant, session)
	waitForWatch(t, "one shared cdc watcher", func() bool { return backend.cdcActiveWatches() == 1 })
	if got := stA.cdcWatchCount(); got != 1 {
		t.Fatalf("tenant cdc watchers = %d, want 1 for two subscribers", got)
	}

	cancel2()
	if got := backend.cdcActiveWatches(); got != 1 {
		t.Fatalf("cdc watchers after one unsubscribe = %d, want 1", got)
	}

	cancel1()
	waitForWatch(t, "cdc watcher stop", func() bool { return backend.cdcActiveWatches() == 0 })
	if got := stA.cdcWatchCount(); got != 0 {
		t.Fatalf("tenant cdc watchers after the last cancel = %d, want 0", got)
	}
	if refs := tenantHandleRefs(pool, tenant); refs != 0 {
		t.Fatalf("tenant handle refs after the watcher stopped = %d, want 0", refs)
	}

	// A new subscription starts a fresh probe: a failed/stopped generation is
	// never reused.
	_, cancel3 := stA.SubscribeSessionEvents(tenant, session)
	defer cancel3()
	waitForWatch(t, "restarted cdc watcher", func() bool { return backend.cdcActiveWatches() == 1 })
}

// TestSQLiteTenantWatchStopsOnClose proves Store.Close stops both cdc/queue
// watchers before closing the pools: the identity watcher and the session
// watcher. Each owns a separate handle and tenant-handle reference, so a
// skipped stop would leak both (and leave cdc triggers behind writing queued
// changes).
func TestSQLiteTenantWatchStopsOnClose(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "close.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	_, cancelIdentity := st.SubscribeIdentityEvents(tenant)
	defer cancelIdentity()
	_, cancelSession := st.SubscribeSessionEvents(tenant, session)
	defer cancelSession()
	waitForWatch(t, "identity cdc watcher", func() bool { return backend.identityCDCActiveWatches() == 1 })
	waitForWatch(t, "session cdc watcher", func() bool { return backend.cdcActiveWatches() == 1 })

	st.Close()
	waitForWatch(t, "identity watcher stop on close", func() bool { return backend.identityCDCActiveWatches() == 0 })
	waitForWatch(t, "session cdc watcher stop on close", func() bool { return backend.cdcActiveWatches() == 0 })
}

// TestSQLiteTenantWatchColdOpenDoesNotBlockOtherTenants pins the lock boundary:
// starting a tenant's watcher can cold-open its file (migration, bounded busy
// retries), and that must not hold watchMu. A second tenant's subscribe,
// cancel and the lock-only helpers must stay responsive while tenant A's open
// is blocked; after the open completes, A's subscription must work.
func TestSQLiteTenantWatchColdOpenDoesNotBlockOtherTenants(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "cold-open.db")
	st := openSQLiteTestStore(t, control)
	backend := sqliteBackendOf(t, st)
	tenantA, tenantB := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{tenantA, tenantB} {
		if created, err := st.CreateTenantReport(ctx, id, "cold-open"); err != nil || !created {
			t.Fatalf("create tenant %s: created=%v err=%v", id, created, err)
		}
	}
	sessionA, sessionB := uuid.New(), uuid.New()
	// Tenant B's file is opened (and migrated) before the hook is installed.
	if err := st.CreateSession(ctx, tenantB, sessionB); err != nil {
		t.Fatalf("create tenant B session: %v", err)
	}

	coldOpen := make(chan struct{})
	unblock := make(chan struct{})
	var hookOnce, unblockOnce sync.Once
	releaseColdOpen := func() { unblockOnce.Do(func() { close(unblock) }) }
	defer releaseColdOpen() // a failed assertion must not leave A's open blocked
	backend.tenants.mu.Lock()
	backend.tenants.openHook = func() {
		select {
		case <-unblock:
			return // only the first cold open blocks; later opens proceed
		default:
		}
		hookOnce.Do(func() { close(coldOpen) })
		<-unblock
	}
	backend.tenants.mu.Unlock()

	type subscription struct {
		wake   <-chan struct{}
		cancel func()
	}
	aSub := make(chan subscription, 1)
	go func() {
		wake, cancel := st.SubscribeSessionEvents(tenantA, sessionA)
		aSub <- subscription{wake: wake, cancel: cancel}
	}()
	select {
	case <-coldOpen:
	case <-time.After(5 * time.Second):
		t.Fatal("tenant A's cold open did not start")
	}

	// Tenant B is already open: its subscribe and cancel must not wait for A's
	// cold open, which is still blocked inside the hook. Run it on its own
	// goroutine so a regression fails the assertion instead of hanging on
	// watchMu until the package timeout.
	bDone := make(chan time.Duration, 1)
	go func() {
		start := time.Now()
		_, cancelB := st.SubscribeSessionEvents(tenantB, sessionB)
		cancelB()
		bDone <- time.Since(start)
	}()
	select {
	case elapsed := <-bDone:
		if elapsed > time.Second {
			t.Fatalf("tenant B subscribe+cancel waited %v behind tenant A's cold open", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tenant B's subscribe/cancel is blocked behind tenant A's cold open")
	}
	// The lock-only helpers must stay responsive too.
	countDone := make(chan int, 1)
	go func() { countDone <- st.cdcWatchCount() }()
	select {
	case got := <-countDone:
		if got != 1 {
			t.Fatalf("watch entries during tenant A's cold open = %d, want 1 (A only)", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watchTenantCount is blocked behind tenant A's cold open")
	}

	releaseColdOpen()
	var sub subscription
	select {
	case sub = <-aSub:
	case <-time.After(60 * time.Second):
		// The point under test is that B did not wait; A's own cold open,
		// migration included, is allowed to be slow under the race detector.
		t.Fatal("tenant A's subscription did not finish after its open was unblocked")
	}
	defer sub.cancel()
	waitForWatch(t, "tenant A's cdc watcher", func() bool { return backend.cdcActiveWatches() >= 1 })

	// The cold-open tenant's subscription works: create its session, then let a
	// second Store commit events; the wake must arrive through the cdc watcher.
	if err := st.CreateSession(ctx, tenantA, sessionA); err != nil {
		t.Fatalf("create tenant A session after cold open: %v", err)
	}
	stB := openSQLiteTestStore(t, control)
	if _, err := stB.LoadEvents(ctx, tenantA, sessionA, 0, 1); err != nil {
		t.Fatalf("warm the second store: %v", err)
	}
	// Drop wakes produced by the session creation and the second store's open,
	// so the assertions below are about the appends.
drain:
	for {
		select {
		case <-sub.wake:
		default:
			break drain
		}
	}
	waitWake := func(what string) {
		t.Helper()
		select {
		case <-sub.wake:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not wake tenant A's subscriber", what)
		}
	}
	if _, err := stB.AppendEvent(ctx, tenantA, sessionA, "test.cold.open", map[string]string{"n": "1"}); err != nil {
		t.Fatalf("append first event: %v", err)
	}
	waitWake("the first append")
	if _, err := stB.AppendEvent(ctx, tenantA, sessionA, "test.cold.open", map[string]string{"n": "2"}); err != nil {
		t.Fatalf("append second event: %v", err)
	}
	waitWake("the second append")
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
// process boundary: the child process commits the event, the parent's cdc
// watcher sees the change, and the parent's subscriber wakes. The two in-process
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
	waitForWatch(t, "cross-process cdc watcher", func() bool { return backend.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake)

	if _, err := io.WriteString(stdin, "append\n"); err != nil {
		t.Fatalf("signal helper: %v", err)
	}
	// The child exits immediately after its commit; the cdc signal can take
	// one watchdog interval longer, so a fast clean exit is not a failure. Only an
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
// is open but idle). A watcher must release its own reference on stop.
func tenantHandleRefs(pool *tenantDBPool, tenantID uuid.UUID) int {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	h := pool.handles[tenantID]
	if h == nil {
		return 0
	}
	return h.refs
}
