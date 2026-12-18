package mediajobs

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// injectRename swaps the rename seam for one test and restores it afterwards.
// The tests in this package run sequentially, so no service is writing through
// the seam while it is replaced.
func injectRename(t *testing.T, fn func(oldPath, newPath string) error) {
	t.Helper()
	original := renameFile
	renameFile = fn
	t.Cleanup(func() { renameFile = original })
}

func testJournalJob() Job {
	return Job{
		ID:       "job-1",
		TenantID: tenantA,
		Kind:     KindVideo,
		Status:   StatusQueued,
		Input:    Input{Prompt: "a transient rename"},
	}
}

// TestJournalPutRetriesTransientRename is the regression test for the
// test-windows failure: a scanner holding the destination makes the first
// renames fail with a sharing violation, and a bounded retry commits the job
// once the handle closes. The retry must leave the file content intact.
func TestJournalPutRetriesTransientRename(t *testing.T) {
	j, err := newJournal(t.TempDir())
	if err != nil {
		t.Fatalf("newJournal: %v", err)
	}
	var calls atomic.Int32
	injectRename(t, func(oldPath, newPath string) error {
		if calls.Add(1) <= 2 {
			return transientRenameErrorForTest
		}
		return os.Rename(oldPath, newPath)
	})

	job := testJournalJob()
	if err := j.put(job); err != nil {
		t.Fatalf("put after transient rename failures: %v", err)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("rename calls = %d, want 3 (two transient failures then success)", got)
	}

	raw, err := os.ReadFile(j.jobPath(job.TenantID, job.ID))
	if err != nil {
		t.Fatalf("read committed job: %v", err)
	}
	var stored Job
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatalf("decode committed job: %v", err)
	}
	if stored.ID != job.ID || stored.Kind != job.Kind || stored.Status != job.Status || stored.Input.Prompt != job.Input.Prompt {
		t.Fatalf("committed job = %+v, want %+v", stored, job)
	}
	if stored.TenantID != "" {
		t.Fatalf("tenant must not be serialized into the journal file, got %q", stored.TenantID)
	}

	// The temp file is renamed into place, not copied, so no staging file may
	// survive a successful commit.
	leftovers, err := filepath.Glob(filepath.Join(j.tenantDir(job.TenantID), ".tmp-*"))
	if err != nil {
		t.Fatalf("glob temp files: %v", err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("temp files after commit = %v, want none", leftovers)
	}
}

// TestJournalPutDoesNotRetryPermanentRenameError pins the boundary: only
// sharing/access-denied failures are retried. A durable failure is returned
// from the first call, unchanged.
func TestJournalPutDoesNotRetryPermanentRenameError(t *testing.T) {
	j, err := newJournal(t.TempDir())
	if err != nil {
		t.Fatalf("newJournal: %v", err)
	}
	permanent := errors.New("rename exploded")
	var calls atomic.Int32
	injectRename(t, func(string, string) error {
		calls.Add(1)
		return permanent
	})

	err = j.put(testJournalJob())
	if !errors.Is(err, permanent) {
		t.Fatalf("put error = %v, want it to wrap %v", err, permanent)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("rename calls = %d, want 1 (a permanent error is not retried)", got)
	}
	if _, statErr := os.Stat(j.jobPath(tenantA, "job-1")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("job file must not exist after a failed commit, stat err = %v", statErr)
	}
}

// TestReleaseStaleClaimRetriesTransientRename covers the second rename site:
// stale idempotency reclaim moves the claim with the same Windows failure mode.
func TestReleaseStaleClaimRetriesTransientRename(t *testing.T) {
	root := t.TempDir()
	j, err := newJournal(root)
	if err != nil {
		t.Fatalf("newJournal: %v", err)
	}
	path := j.idemPath(tenantA, "client-1")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create tenant dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"jobId":"job-1"}`), 0o600); err != nil {
		t.Fatalf("write stale claim: %v", err)
	}

	var calls atomic.Int32
	injectRename(t, func(oldPath, newPath string) error {
		if calls.Add(1) <= 2 {
			return transientRenameErrorForTest
		}
		return os.Rename(oldPath, newPath)
	})

	if err := j.releaseStaleClaim(path); err != nil {
		t.Fatalf("releaseStaleClaim after transient rename failures: %v", err)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("rename calls = %d, want 3 (two transient failures then success)", got)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stale claim still at %s after release, stat err = %v", path, err)
	}
}

// TestRenameWithRetryExhaustsAttempts proves the retry is bounded: a failure
// that never clears costs exactly renameAttempts calls, not an unbounded loop.
func TestRenameWithRetryExhaustsAttempts(t *testing.T) {
	var calls atomic.Int32
	injectRename(t, func(string, string) error {
		calls.Add(1)
		return transientRenameErrorForTest
	})

	err := renameWithRetry("source", "dest")
	if err == nil {
		t.Fatal("renameWithRetry returned nil for a persistent transient failure")
	}
	if got := calls.Load(); got != renameAttempts {
		t.Fatalf("rename calls = %d, want %d", got, renameAttempts)
	}

	// The backoff must stay small enough that five attempts cannot stall a
	// submit: base + 2*base + 2*base + 2*base = 70ms.
	if bound := time.Duration(renameAttempts-1) * renameMaxDelay; bound > 200*time.Millisecond {
		t.Fatalf("retry budget %s is too large for a journal write", bound)
	}
}

// TestTransientRenameErrorClassification checks the predicate directly so a
// platform accidentally widening the retry class is caught.
func TestTransientRenameErrorClassification(t *testing.T) {
	if !transientRenameError(transientRenameErrorForTest) {
		t.Fatalf("%v must be classified as transient", transientRenameErrorForTest)
	}
	if transientRenameError(nil) {
		t.Fatal("nil error must not be transient")
	}
	if transientRenameError(errors.New("boom")) {
		t.Fatal("a plain error must not be transient")
	}
	if transientRenameError(fs.ErrNotExist) {
		t.Fatal("fs.ErrNotExist must not be transient")
	}
}
