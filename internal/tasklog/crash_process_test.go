package tasklog_test

// Kill -9 crash-window fixture (jixoai/keel#137).
//
// The test binary re-executes itself as a helper process that performs one real
// task write through tasklog.Service — the ledger commit included — and then
// dies at the projection boundary: its projection wrapper blocks inside
// ApplyEvent, after the commit returned and before any projection row was
// written. The parent SIGKILLs it, which is indistinguishable from a crash
// between the ledger commit and the projection.
//
// The assertions are the repair contract: the ledger holds the committed fact,
// the projection does not; the next read (and, in the sibling test, the next
// write) rebuilds that session's projection from the ledger, the card carries
// the committed value, the projection holds exactly the ledger's task sequences
// once each, and the repair does not run again once it converged.
//
// It follows the process-kill pattern of internal/agent/recovery_process_test.go
// (re-exec, marker on stdout, Process.Kill = SIGKILL); the fixture is a SQLite
// control file (github.com/liustack/sqlite) shared by both processes.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/tasklog"
)

const (
	crashHelperEnv    = "KEEL_TASKLOG_CRASH_HELPER"
	crashDBEnv        = "KEEL_TASKLOG_CRASH_DB"
	crashTenantEnv    = "KEEL_TASKLOG_CRASH_TENANT"
	crashSessionEnv   = "KEEL_TASKLOG_CRASH_SESSION"
	crashTaskEnv      = "KEEL_TASKLOG_CRASH_TASK"
	crashTitleEnv     = "KEEL_TASKLOG_CRASH_TITLE"
	crashCommittedMsg = "COMMITTED-UNPROJECTED"
)

// crashingProjection is the real projection with one difference: ApplyEvent
// never writes. It announces that the commit already returned and blocks
// forever, so the parent's SIGKILL lands exactly between the ledger commit and
// the projection write.
type crashingProjection struct {
	*tasklog.SQLiteProjection
}

func (p *crashingProjection) ApplyEvent(context.Context, uuid.UUID, uuid.UUID, tasklog.Event, *tasklog.Card) error {
	fmt.Println(crashCommittedMsg)
	_ = os.Stdout.Sync()
	select {}
}

// TestTaskProjectionCrashHelper is the child process body, not a test: it skips
// unless the parent selected it through crashHelperEnv.
func TestTaskProjectionCrashHelper(t *testing.T) {
	if os.Getenv(crashHelperEnv) == "" {
		t.Skip("crash helper process only")
	}
	dbPath := strings.TrimSpace(os.Getenv(crashDBEnv))
	if dbPath == "" {
		fmt.Fprintln(os.Stderr, "helper: "+crashDBEnv+" is required")
		os.Exit(2)
	}
	tenantID, err := uuid.Parse(os.Getenv(crashTenantEnv))
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper: tenant: %v\n", err)
		os.Exit(2)
	}
	sessionID, err := uuid.Parse(os.Getenv(crashSessionEnv))
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper: session: %v\n", err)
		os.Exit(2)
	}
	taskID, err := uuid.Parse(os.Getenv(crashTaskEnv))
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper: task: %v\n", err)
		os.Exit(2)
	}
	title := os.Getenv(crashTitleEnv)
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + dbPath})
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper: open store: %v\n", err)
		os.Exit(2)
	}
	defer st.Close()
	klog, err := kernel.NewSQLite(st)
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper: kernel: %v\n", err)
		os.Exit(2)
	}
	kern := kernel.New(klog, kernel.Options{})
	service := tasklog.New(tasklog.Options{
		Committer:  kern,
		Reader:     kern,
		Projection: &crashingProjection{SQLiteProjection: tasklog.NewSQLiteProjection(st)},
	})
	scope := kernel.Scope{TenantID: tenantID, SessionID: sessionID}
	// The update commits (the ledger fact is durable) and then blocks in
	// ApplyEvent; the parent kills the process there.
	_, err = service.Update(ctx, scope, taskID, tasklog.UpdateInput{Title: &title}, uuid.NewString())
	fmt.Fprintf(os.Stderr, "helper: update returned before the crash point: %v\n", err)
	os.Exit(2)
}

// killOutsideProjection runs the helper until it reports that the commit
// landed, then SIGKILLs it: the process dies with the ledger fact durable and
// no projection row written.
func killOutsideProjection(t *testing.T, dbPath string, tenant, session, task uuid.UUID, title string) {
	t.Helper()
	env := append(os.Environ(),
		crashDBEnv+"="+dbPath,
		crashTenantEnv+"="+tenant.String(),
		crashSessionEnv+"="+session.String(),
		crashTaskEnv+"="+task.String(),
		crashTitleEnv+"="+title,
	)
	cmd := exec.Command(os.Args[0], "-test.run=^TestTaskProjectionCrashHelper$", "-test.v")
	cmd.Env = append(env, crashHelperEnv+"=apply")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("helper stdout: %v", err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start crash helper: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	ready := make(chan struct{})
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			if strings.Contains(scanner.Text(), crashCommittedMsg) {
				close(ready)
				return
			}
		}
	}()
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
		t.Fatal("the crash helper never reached the projection boundary")
	}
	// SIGKILL is the crash: no defer runs, no projection write, no cleanup.
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill crash helper: %v", err)
	}
	_ = cmd.Wait()
}

// crashFixture creates one tenant/session/card in a fresh SQLite control file,
// closes its store, and returns the path and ids the helper and the parent share.
func crashFixture(t *testing.T) (dbPath string, tenant, session, task uuid.UUID) {
	t.Helper()
	dbPath = filepath.Join(t.TempDir(), "control.db")
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + dbPath})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	tenant, session = uuid.New(), uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "tasklog-crash-"+tenant.String()[:8]); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	klog, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("kernel: %v", err)
	}
	kern := kernel.New(klog, kernel.Options{})
	service := tasklog.New(tasklog.Options{
		Committer: kern, Reader: kern, Projection: tasklog.NewSQLiteProjection(st),
	})
	root, err := service.EnsureCard(ctx, kernel.Scope{TenantID: tenant, SessionID: session})
	if err != nil {
		t.Fatalf("ensure initial card: %v", err)
	}
	st.Close()
	return dbPath, tenant, session, root.TaskID
}

// reopened wires a fresh store/kernel/service over the same database: the
// parent's equivalent of a restarted process.
func reopened(t *testing.T, dbPath string) (*store.Store, *kernel.Kernel, *tasklog.Service) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + dbPath})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	t.Cleanup(st.Close)
	klog, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("reopen kernel: %v", err)
	}
	kern := kernel.New(klog, kernel.Options{})
	service := tasklog.New(tasklog.Options{
		Committer:  kern,
		Reader:     kern,
		Projection: tasklog.NewSQLiteProjection(st),
		Now:        func() time.Time { return time.Now().UTC() },
	})
	return st, kern, service
}

// TestProjectionRepairsAfterKill9BetweenCommitAndProjection is the issue's
// crash-window test on the read path: kill -9 after the ledger commit and
// before the projection write, then the next panel read must repair the card.
func TestProjectionRepairsAfterKill9BetweenCommitAndProjection(t *testing.T) {
	dbPath, tenant, session, task := crashFixture(t)
	scope := kernel.Scope{TenantID: tenant, SessionID: session}
	const title = "committed just before the kill"

	killOutsideProjection(t, dbPath, tenant, session, task, title)

	st, kern, service := reopened(t, dbPath)
	ctx := context.Background()
	// The crash state is exactly the window: the ledger has the update, the
	// projection never received it.
	ledgerSeq, err := st.TaskLedgerSeq(ctx, tenant, session, 0)
	if err != nil {
		t.Fatalf("ledger head: %v", err)
	}
	projectedSeq, err := st.TaskProjectionSeq(ctx, tenant, session)
	if err != nil {
		t.Fatalf("projection head: %v", err)
	}
	if projectedSeq >= ledgerSeq {
		t.Fatalf("the killed helper projected its event (projection %d >= ledger %d); the crash window was not exercised", projectedSeq, ledgerSeq)
	}
	if count, err := st.CountTaskEvents(ctx, tenant, session); err != nil || count != 1 {
		t.Fatalf("projection rows after the kill = %d (%v), want the initial card only", count, err)
	}

	// The next read repairs from the ledger.
	panel, err := service.Panel(ctx, scope, 0, 0)
	if err != nil {
		t.Fatalf("panel after the kill: %v", err)
	}
	if len(panel.Cards) != 1 || panel.Cards[0].Title != title {
		t.Fatalf("panel cards after the kill = %+v, want the committed title %q", panel.Cards, title)
	}
	projection := tasklog.NewSQLiteProjection(st)
	assertProjectionMatchesLedger(t, st, kern, scope, projection)
	if count, err := st.CountTaskEvents(ctx, tenant, session); err != nil || count != 2 {
		t.Fatalf("projection rows after the repair = %d (%v), want created + committed update once each", count, err)
	}

	// The repair converged: the next probe rebuilds nothing.
	health, err := service.VerifyProjection(ctx, scope)
	if err != nil {
		t.Fatalf("verify after repair: %v", err)
	}
	if health.Rebuilt {
		t.Fatalf("the read after the repair rebuilt again: %+v", health)
	}

	// A write after the repair appends exactly one event and keeps the
	// projection equal to the ledger (no duplicates by ledger sequence).
	note, err := service.Note(ctx, scope, task, "after the repair", uuid.NewString())
	if err != nil {
		t.Fatalf("note after the repair: %v", err)
	}
	assertProjectionMatchesLedger(t, st, kern, scope, projection)
	if got := ledgerTaskSeqs(t, kern, scope); len(got) != 3 || got[len(got)-1] != note.Seq {
		t.Fatalf("task seqs after the repair write = %v, want created, update, note at %d", got, note.Seq)
	}
}

// TestProjectionRepairsOnNextWriteAfterKill9 is the same crash window closed by
// the write path: the next mutation must certify the projection before it
// validates the card, so the committed-but-unprojected title is what the
// update's response is built on.
func TestProjectionRepairsOnNextWriteAfterKill9(t *testing.T) {
	dbPath, tenant, session, task := crashFixture(t)
	scope := kernel.Scope{TenantID: tenant, SessionID: session}
	const crashed = "committed just before the kill"

	killOutsideProjection(t, dbPath, tenant, session, task, crashed)

	st, kern, service := reopened(t, dbPath)
	ctx := context.Background()
	next := "written after the restart"
	card, err := service.Update(ctx, scope, task, tasklog.UpdateInput{Title: &next}, uuid.NewString())
	if err != nil {
		t.Fatalf("update after the kill: %v", err)
	}
	if card.Title != next || card.Status != tasklog.StatusOpen {
		t.Fatalf("card after the repair write = %+v, want title %q kept open", card, next)
	}
	projection := tasklog.NewSQLiteProjection(st)
	assertProjectionMatchesLedger(t, st, kern, scope, projection)

	events, err := projection.ListEvents(ctx, tenant, session, task)
	if err != nil {
		t.Fatalf("card events: %v", err)
	}
	var titles []string
	for _, event := range events {
		var payload struct {
			Title string `json:"title"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatalf("decode event %d: %v", event.Seq, err)
		}
		if payload.Title != "" {
			titles = append(titles, payload.Title)
		}
	}
	if len(titles) != 3 || titles[1] != crashed || titles[2] != next {
		t.Fatalf("title history = %v, want the initial card, the crashed commit, then the post-restart write", titles)
	}
}
