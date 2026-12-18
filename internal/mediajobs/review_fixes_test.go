package mediajobs

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func testServiceWithConfig(t *testing.T, root string, cfg Config) *Service {
	t.Helper()
	cfg.Root = root
	cfg.RecoverInterval = 10 * time.Millisecond
	cfg.QueueSize = 8
	cfg.JobTimeout = 5 * time.Second
	service, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return service
}

// P1-1: a process serving tenant B must not recover or claim a shared-journal
// tenant A job. A remains queued and no B runner sees it.
func TestServingTenantDoesNotRecoverOrClaimOtherTenantJob(t *testing.T) {
	root := t.TempDir()
	writer := testService(t, root, runnerFunc(func(context.Context, Job) (Result, error) {
		return Result{}, nil
	}), "")
	jobA, err := writer.Submit(context.Background(), tenantA, SubmitRequest{
		Kind:  KindVideo,
		Input: Input{Prompt: "tenant A only"},
	})
	if err != nil {
		t.Fatalf("Submit A: %v", err)
	}
	if jobA.Status != StatusQueued {
		t.Fatalf("A status = %q, want queued", jobA.Status)
	}

	var (
		mu       sync.Mutex
		executed []string
	)
	serviceB := testService(t, root, runnerFunc(func(_ context.Context, job Job) (Result, error) {
		mu.Lock()
		executed = append(executed, job.TenantID)
		mu.Unlock()
		return Result{}, nil
	}), tenantB)
	serviceB.Start(context.Background())
	t.Cleanup(serviceB.Close)

	// A direct stale queue entry and a direct claim must both be refused.
	serviceB.enqueue(jobKey{tenant: tenantA, id: jobA.ID})
	if _, err := serviceB.claim(jobKey{tenant: tenantA, id: jobA.ID}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("claim(A) error = %v, want ErrNotFound", err)
	}

	jobB, err := serviceB.Submit(context.Background(), tenantB, SubmitRequest{
		Kind:  KindVideo,
		Input: Input{Prompt: "tenant B"},
	})
	if err != nil {
		t.Fatalf("Submit B: %v", err)
	}
	waitStatus(t, serviceB, tenantB, jobB.ID, StatusSucceeded)

	stillQueued, err := writer.Get(context.Background(), tenantA, jobA.ID)
	if err != nil {
		t.Fatalf("Get A: %v", err)
	}
	if stillQueued.Status != StatusQueued {
		t.Fatalf("A status = %q, want queued (B must not execute it)", stillQueued.Status)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, tenant := range executed {
		if tenant == tenantA {
			t.Fatalf("tenant B runner executed tenant A job: %v", executed)
		}
	}
}

// P1-2: a supplied session must exist in the tenant, and a sha256: reference
// must belong to that same (tenant, session) owner.
func TestSubmitValidatesSessionAndShaReferences(t *testing.T) {
	allowedSession := "77777777-7777-4777-8777-777777777777"
	allowedRef := "sha256:" + strings.Repeat("a", 64)
	otherRef := "sha256:" + strings.Repeat("b", 64)
	var (
		mu           sync.Mutex
		sessionCalls int
		refCalls     []string
	)
	service := testServiceWithConfig(t, t.TempDir(), Config{
		Runner: runnerFunc(func(context.Context, Job) (Result, error) { return Result{}, nil }),
		SessionExists: func(_ context.Context, tenureID, sessionID uuid.UUID) (bool, error) {
			mu.Lock()
			sessionCalls++
			mu.Unlock()
			return sessionID.String() == allowedSession, nil
		},
		ValidateReference: func(_ context.Context, tenureID, sessionID uuid.UUID, ref string) error {
			mu.Lock()
			refCalls = append(refCalls, ref)
			mu.Unlock()
			if sessionID.String() != allowedSession || ref != allowedRef {
				return errors.New("not owned")
			}
			return nil
		},
	})

	if _, err := service.Submit(context.Background(), tenantA, SubmitRequest{
		Kind:    KindVideo,
		Session: uuid.NewString(),
		Input:   Input{Prompt: "random session"},
	}); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("random session error = %v, want ErrSessionNotFound", err)
	}

	accepted, err := service.Submit(context.Background(), tenantA, SubmitRequest{
		Kind:    KindVideo,
		Session: allowedSession,
		Input:   Input{Prompt: "owned reference", ImageURL: allowedRef},
	})
	if err != nil {
		t.Fatalf("owned reference Submit: %v", err)
	}
	if accepted.Session != allowedSession || accepted.Status != StatusQueued {
		t.Fatalf("accepted = %+v", accepted)
	}

	if _, err := service.Submit(context.Background(), tenantA, SubmitRequest{
		Kind:    KindVideo,
		Session: allowedSession,
		Input:   Input{Prompt: "foreign reference", ReferenceImageURLs: []string{otherRef}},
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("foreign reference error = %v, want ErrInvalidInput", err)
	}

	// No session means the job id is the owner; an existing sha256 reference
	// cannot belong to that fresh owner and must be refused.
	if _, err := service.Submit(context.Background(), tenantA, SubmitRequest{
		Kind:  KindVideo,
		Input: Input{Prompt: "no session reference", ImageURL: allowedRef},
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("no-session reference error = %v, want ErrInvalidInput", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if sessionCalls < 3 {
		t.Fatalf("session validation calls = %d, want at least 3", sessionCalls)
	}
	if len(refCalls) != 3 {
		t.Fatalf("reference validation calls = %v, want 3", refCalls)
	}
}

func TestSubmitSessionRequiresValidator(t *testing.T) {
	service := testServiceWithConfig(t, t.TempDir(), Config{
		Runner: runnerFunc(func(context.Context, Job) (Result, error) { return Result{}, nil }),
	})
	if _, err := service.Submit(context.Background(), tenantA, SubmitRequest{
		Kind:    KindVideo,
		Session: uuid.NewString(),
		Input:   Input{Prompt: "x"},
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("session without validator error = %v, want ErrInvalidInput", err)
	}
}

func TestSubmitShaReferenceRequiresValidator(t *testing.T) {
	service := testServiceWithConfig(t, t.TempDir(), Config{
		Runner: runnerFunc(func(context.Context, Job) (Result, error) { return Result{}, nil }),
		SessionExists: func(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
			return true, nil
		},
	})
	if _, err := service.Submit(context.Background(), tenantA, SubmitRequest{
		Kind:    KindVideo,
		Session: uuid.NewString(),
		Input:   Input{Prompt: "x", ImageURL: "sha256:" + strings.Repeat("c", 64)},
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("sha reference without validator error = %v, want ErrInvalidInput", err)
	}
}

// P2-2: a claim left by a crash between the O_EXCL write and the job rename is
// reclaimable after the stale window instead of burning clientJobId forever.
func TestStaleIdempotencyClaimIsReclaimed(t *testing.T) {
	service := testService(t, t.TempDir(), runnerFunc(func(context.Context, Job) (Result, error) {
		return Result{}, nil
	}), "")
	const clientJobID = "burned-by-crash"
	if _, claimed, err := service.journal.reserveIdempotency(tenantA, clientJobID, uuid.NewString()); err != nil || !claimed {
		t.Fatalf("prime claim = claimed %v, err %v", claimed, err)
	}
	path := service.journal.idemPath(tenantA, clientJobID)
	old := time.Now().Add(-2 * idempotencyStaleAfter)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	job, err := service.Submit(context.Background(), tenantA, SubmitRequest{
		Kind:        KindVideo,
		ClientJobID: clientJobID,
		Input:       Input{Prompt: "reclaim"},
	})
	if err != nil {
		t.Fatalf("Submit after stale claim: %v", err)
	}
	if job.Status != StatusQueued {
		t.Fatalf("status = %q, want queued", job.Status)
	}
}

// P2-2 concurrent variant: reclaiming a stale claim must still produce one job.
func TestConcurrentStaleIdempotencyClaimReturnsOneJob(t *testing.T) {
	var (
		mu    sync.Mutex
		calls int
	)
	service := testService(t, t.TempDir(), runnerFunc(func(context.Context, Job) (Result, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return Result{}, nil
	}), "")
	service.Start(context.Background())
	t.Cleanup(service.Close)
	const clientJobID = "concurrent-stale"
	if _, claimed, err := service.journal.reserveIdempotency(tenantA, clientJobID, uuid.NewString()); err != nil || !claimed {
		t.Fatalf("prime claim = claimed %v, err %v", claimed, err)
	}
	path := service.journal.idemPath(tenantA, clientJobID)
	old := time.Now().Add(-2 * idempotencyStaleAfter)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}

	const writers = 8
	ids := make(chan string, writers)
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			job, err := service.Submit(context.Background(), tenantA, SubmitRequest{
				Kind:        KindVideo,
				ClientJobID: clientJobID,
				Input:       Input{Prompt: "reclaim once"},
			})
			if err != nil {
				errs <- err
				return
			}
			ids <- job.ID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent stale Submit: %v", err)
	}
	unique := map[string]bool{}
	for id := range ids {
		unique[id] = true
	}
	if len(unique) != 1 {
		t.Fatalf("unique job ids = %v, want one", unique)
	}
	var jobID string
	for id := range unique {
		jobID = id
	}
	waitStatus(t, service, tenantA, jobID, StatusSucceeded)
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("runner calls = %d, want 1", calls)
	}
}

// P2-3: cancel on a completed job reports a terminal conflict, not "running".
func TestCancelTerminalJobReportsTerminal(t *testing.T) {
	service := testService(t, t.TempDir(), runnerFunc(func(context.Context, Job) (Result, error) {
		return Result{Model: "done"}, nil
	}), "")
	service.Start(context.Background())
	t.Cleanup(service.Close)
	job, err := service.Submit(context.Background(), tenantA, SubmitRequest{Kind: KindVideo, Input: Input{Prompt: "done"}})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitStatus(t, service, tenantA, job.ID, StatusSucceeded)
	if _, err := service.Cancel(context.Background(), tenantA, job.ID); !errors.Is(err, ErrJobTerminal) {
		t.Fatalf("Cancel terminal error = %v, want ErrJobTerminal", err)
	}
}

// P2-4: CloseContext does not block past the teardown budget even when a
// provider call ignores cancellation.
func TestCloseContextHonorsBudget(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	service := testService(t, t.TempDir(), runnerFunc(func(context.Context, Job) (Result, error) {
		started <- struct{}{}
		<-release
		return Result{}, nil
	}), "")
	service.Start(context.Background())
	job, err := service.Submit(context.Background(), tenantA, SubmitRequest{Kind: KindVideo, Input: Input{Prompt: "stuck"}})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not start")
	}
	_ = job
	budget, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	begin := time.Now()
	service.CloseContext(budget)
	if elapsed := time.Since(begin); elapsed > time.Second {
		t.Fatalf("CloseContext took %s, want within the teardown budget", elapsed)
	}
	close(release)
	service.Close()
}
