//go:build sqlite

package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestSQLiteBashJobLifecycle pins the lite jobqueue adapter: keel.shell's
// timeout-to-background jobs are durable tenant-file rows with the same limit,
// progress, finish and restart semantics PostgreSQL provides.
func TestSQLiteBashJobLifecycle(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "jobs.db")
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	tenant, session := mustCreateSQLiteScope(t, st)

	jobID := uuid.New()
	job := BashJob{
		TenantID: tenant, JobID: jobID, SessionID: &session,
		GroupKey: "group-a", Command: "sleep 1", Cwd: "/tmp",
		Status: BashJobRunning, CreatedAt: time.Now().UTC(),
	}
	if err := st.CreateBashJob(ctx, job, 1, 1); err != nil {
		t.Fatalf("create bash job: %v", err)
	}
	if err := st.CreateBashJob(ctx, BashJob{TenantID: tenant, JobID: uuid.New(), Status: BashJobRunning}, 1, 1); !errors.Is(err, ErrBashJobLimit) {
		t.Fatalf("second job = %v, want ErrBashJobLimit", err)
	}

	got, err := st.GetBashJob(ctx, tenant, jobID)
	if err != nil || got.Command != "sleep 1" || got.GroupKey != "group-a" || got.SessionID == nil || *got.SessionID != session {
		t.Fatalf("get job = %+v err=%v", got, err)
	}
	jobs, err := st.ListBashJobs(ctx, tenant, "", 10)
	if err != nil || len(jobs) != 1 || jobs[0].JobID != jobID {
		t.Fatalf("list jobs = %+v err=%v", jobs, err)
	}
	running, err := st.RunningBashJobsBySession(ctx, tenant, session)
	if err != nil || len(running) != 1 {
		t.Fatalf("running by session = %+v err=%v", running, err)
	}
	if active, err := st.SessionActive(ctx, tenant, session); err != nil || !active {
		t.Fatalf("session active = %v err=%v", active, err)
	}

	if updated, err := st.UpdateBashJobProgress(ctx, tenant, jobID, "head", "tail", "", "", 12, 0, false); err != nil || !updated {
		t.Fatalf("update progress = %v err=%v", updated, err)
	}
	exit := 0
	blobID := uuid.New()
	if finished, err := st.FinishBashJob(ctx, tenant, jobID, BashJobFinish{
		Status: BashJobExited, ExitCode: &exit, StdoutBlobID: &blobID,
		StdoutBytes: 12, StdoutHead: "head", StdoutTail: "tail",
	}); err != nil || !finished {
		t.Fatalf("finish = %v err=%v", finished, err)
	}
	got, err = st.GetBashJob(ctx, tenant, jobID)
	if err != nil || got.Status != BashJobExited || got.ExitCode == nil || *got.ExitCode != 0 || got.FinishedAt == nil {
		t.Fatalf("finished job = %+v err=%v", got, err)
	}

	// A nil-tenant converge is the process-restart sweep over initialized files.
	if err := st.CreateBashJob(ctx, BashJob{TenantID: tenant, JobID: uuid.New(), Status: BashJobRunning}, 0, 0); err != nil {
		t.Fatal(err)
	}
	converged, err := st.ConvergeRunningBashJobs(ctx, nil, BashJobInterrupted, "harness restart")
	if err != nil || len(converged) != 1 || converged[0].Reason != "harness restart" {
		t.Fatalf("converge = %+v err=%v", converged, err)
	}

	// Restart durability: a new store handle reads the terminal rows.
	st.Close()
	if err := st.CloseError(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	reopened, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(reopened.Close)
	got, err = reopened.GetBashJob(ctx, tenant, jobID)
	if err != nil || got.Status != BashJobExited {
		t.Fatalf("job after restart = %+v err=%v", got, err)
	}
}

// TestSQLiteBashJobsAbsentTenantParity pins the routing answers for a tenant
// that cannot own a file (uuid.Nil or uncatalogued): reads answer like missing
// rows, writes fail with the typed tenant error, never the routing sentinel.
func TestSQLiteBashJobsAbsentTenantParity(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + filepath.Join(t.TempDir(), "jobs.db")})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()
	for _, tenant := range []uuid.UUID{uuid.Nil, uuid.New()} {
		jobID := uuid.New()
		if _, err := st.GetBashJob(ctx, tenant, jobID); !errors.Is(err, ErrNoBashJob) {
			t.Fatalf("get job tenant %s = %v, want ErrNoBashJob", tenant, err)
		}
		if jobs, err := st.ListBashJobs(ctx, tenant, "", 10); err != nil || len(jobs) != 0 {
			t.Fatalf("list jobs tenant %s = %+v err=%v, want empty", tenant, jobs, err)
		}
		if active, err := st.SessionActive(ctx, tenant, uuid.New()); err != nil || active {
			t.Fatalf("session active tenant %s = %v err=%v, want false", tenant, active, err)
		}
		if updated, err := st.FinishBashJob(ctx, tenant, jobID, BashJobFinish{Status: BashJobInterrupted}); err != nil || updated {
			t.Fatalf("finish job tenant %s = %v err=%v, want false", tenant, updated, err)
		}
		if err := st.CreateBashJob(ctx, BashJob{TenantID: tenant, JobID: jobID}, 0, 0); !errors.Is(err, ErrNoTenant) {
			t.Fatalf("create job tenant %s = %v, want ErrNoTenant", tenant, err)
		}
	}
}
