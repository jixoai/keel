package mediajobs

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// injectRead swaps the read seam for one test and restores it afterwards. The
// tests in this package run sequentially, so no service is reading through the
// seam while it is replaced.
func injectRead(t *testing.T, fn func(path string) ([]byte, error)) {
	t.Helper()
	original := readFile
	readFile = fn
	t.Cleanup(func() { readFile = original })
}

// TestJournalGetRetriesTransientRead is the regression test for the second
// Windows failure: a concurrent Submit/rename briefly holds the job file, the
// first reads fail with a sharing violation, and the bounded retry returns the
// correct record once the handle closes.
func TestJournalGetRetriesTransientRead(t *testing.T) {
	j, err := newJournal(t.TempDir())
	if err != nil {
		t.Fatalf("newJournal: %v", err)
	}
	job := testJournalJob()
	if err := j.put(job); err != nil {
		t.Fatalf("seed job: %v", err)
	}

	var calls atomic.Int32
	injectRead(t, func(path string) ([]byte, error) {
		if calls.Add(1) <= 2 {
			return nil, transientFSErrorForTest
		}
		return os.ReadFile(path)
	})

	got, err := j.get(job.TenantID, job.ID)
	if err != nil {
		t.Fatalf("get after transient read failures: %v", err)
	}
	if n := calls.Load(); n != 3 {
		t.Fatalf("read calls = %d, want 3 (two transient failures then success)", n)
	}
	if got.ID != job.ID || got.Kind != job.Kind || got.Status != job.Status || got.Input.Prompt != job.Input.Prompt {
		t.Fatalf("job = %+v, want %+v", got, job)
	}
	if got.TenantID != job.TenantID {
		t.Fatalf("tenant = %q, want %q", got.TenantID, job.TenantID)
	}
}

// TestJournalGetDoesNotRetryPermanentReadError pins the boundary: the read
// retry is only for sharing/access-denied failures.
func TestJournalGetDoesNotRetryPermanentReadError(t *testing.T) {
	j, err := newJournal(t.TempDir())
	if err != nil {
		t.Fatalf("newJournal: %v", err)
	}
	permanent := errors.New("read exploded")
	var calls atomic.Int32
	injectRead(t, func(string) ([]byte, error) {
		calls.Add(1)
		return nil, permanent
	})

	if _, err := j.get(tenantA, "job-1"); !errors.Is(err, permanent) {
		t.Fatalf("get error = %v, want it to be %v", err, permanent)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("read calls = %d, want 1 (a permanent error is not retried)", n)
	}
}

// TestReadFileWithRetryExhaustsAttempts proves the read retry is bounded.
func TestReadFileWithRetryExhaustsAttempts(t *testing.T) {
	var calls atomic.Int32
	injectRead(t, func(string) ([]byte, error) {
		calls.Add(1)
		return nil, transientFSErrorForTest
	})

	if _, err := readFileWithRetry("missing.json"); err == nil {
		t.Fatal("readFileWithRetry returned nil for a persistent transient failure")
	}
	if n := calls.Load(); n != fsRetryAttempts {
		t.Fatalf("read calls = %d, want %d", n, fsRetryAttempts)
	}
}

// TestReadIdempotencyRecordRetriesTransientRead covers the second read site:
// the idempotency lookup sees the same sharing violation while the claim is
// being created or reclaimed.
func TestReadIdempotencyRecordRetriesTransientRead(t *testing.T) {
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
		t.Fatalf("write idempotency record: %v", err)
	}

	var calls atomic.Int32
	injectRead(t, func(path string) ([]byte, error) {
		if calls.Add(1) <= 2 {
			return nil, transientFSErrorForTest
		}
		return os.ReadFile(path)
	})

	record, err := readIdempotencyRecord(path)
	if err != nil {
		t.Fatalf("readIdempotencyRecord after transient read failures: %v", err)
	}
	if n := calls.Load(); n != 3 {
		t.Fatalf("read calls = %d, want 3 (two transient failures then success)", n)
	}
	if record.JobID != "job-1" {
		t.Fatalf("job id = %q, want job-1", record.JobID)
	}
}

// TestReadIdempotencyRecordDoesNotMultiplyRetryBudget ensures the per-read
// budget is spent once: the partial-write loop must not turn five sharing
// attempts into hundreds.
func TestReadIdempotencyRecordDoesNotMultiplyRetryBudget(t *testing.T) {
	var calls atomic.Int32
	injectRead(t, func(string) ([]byte, error) {
		calls.Add(1)
		return nil, transientFSErrorForTest
	})

	if _, err := readIdempotencyRecord("idem.json"); err == nil {
		t.Fatal("readIdempotencyRecord returned nil for a persistent transient failure")
	}
	if n := calls.Load(); n != fsRetryAttempts {
		t.Fatalf("read calls = %d, want %d (the outer partial-write loop must not multiply it)", n, fsRetryAttempts)
	}
}
