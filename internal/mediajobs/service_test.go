package mediajobs

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/mediaadapter"
)

const (
	tenantA = "11111111-1111-4111-8111-111111111111"
	tenantB = "22222222-2222-4222-8222-222222222222"
)

type runnerFunc func(context.Context, Job) (Result, error)

func (f runnerFunc) Run(ctx context.Context, job Job) (Result, error) { return f(ctx, job) }

func testService(t *testing.T, root string, runner Runner, servingTenant string) *Service {
	t.Helper()
	service, err := New(Config{
		Root:            root,
		Runner:          runner,
		ServingTenant:   servingTenant,
		RecoverInterval: 10 * time.Millisecond,
		QueueSize:       8,
		JobTimeout:      5 * time.Second,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return service
}

func waitStatus(t *testing.T, service *Service, tenant, jobID, want string) Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		job, err := service.Get(context.Background(), tenant, jobID)
		if err != nil {
			t.Fatalf("Get(%s): %v", jobID, err)
		}
		if job.Status == want {
			return job
		}
		if job.Status == StatusFailed && want != StatusFailed {
			t.Fatalf("job failed while waiting for %s: %+v", want, job.Error)
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %s status %s, want %s", jobID, job.Status, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSubmitSucceedsAndClientJobIDIsIdempotent(t *testing.T) {
	root := t.TempDir()
	var (
		mu    sync.Mutex
		calls int
	)
	service := testService(t, root, runnerFunc(func(_ context.Context, job Job) (Result, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		if job.Session != job.ID {
			t.Errorf("session = %q, want job id %q", job.Session, job.ID)
		}
		return Result{
			Model:     "video-model",
			Usage:     mediaadapter.Usage{Videos: 1, Bytes: 4},
			Artifacts: []mediaadapter.Artifact{{Kind: mediaadapter.ArtifactVideo, BlobID: "sha256:abc", Mime: "video/mp4", Size: 4, DurationMillis: 2000}},
			TaskID:    "task_1",
		}, nil
	}), "")
	service.Start(context.Background())
	t.Cleanup(service.Close)

	request := SubmitRequest{
		Kind:        KindVideo,
		ClientJobID: "client-1",
		Input:       Input{Prompt: "a wave", Duration: 3},
	}
	submitted, err := service.Submit(context.Background(), tenantA, request)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if submitted.Status != StatusQueued {
		t.Fatalf("submit status = %q, want queued", submitted.Status)
	}
	job := waitStatus(t, service, tenantA, submitted.ID, StatusSucceeded)
	if job.Model != "video-model" || job.ProviderTaskID != "task_1" {
		t.Fatalf("job = %+v", job)
	}
	if len(job.Artifacts) != 1 || job.Artifacts[0].Kind != mediaadapter.ArtifactVideo {
		t.Fatalf("artifacts = %+v", job.Artifacts)
	}
	if job.Usage == nil || job.Usage.Videos != 1 {
		t.Fatalf("usage = %+v", job.Usage)
	}
	if _, err := filepath.Glob(filepath.Join(root, tenantA, submitted.ID+".json")); err != nil {
		t.Fatalf("journal glob: %v", err)
	}

	duplicate, err := service.Submit(context.Background(), tenantA, request)
	if err != nil {
		t.Fatalf("duplicate Submit: %v", err)
	}
	if duplicate.ID != submitted.ID {
		t.Fatalf("duplicate id = %q, want %q", duplicate.ID, submitted.ID)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("runner calls = %d, want 1", calls)
	}
}

func TestConcurrentClientJobIDReturnsOneJob(t *testing.T) {
	var (
		mu    sync.Mutex
		calls int
	)
	service := testService(t, t.TempDir(), runnerFunc(func(context.Context, Job) (Result, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return Result{Model: "once"}, nil
	}), "")
	service.Start(context.Background())
	t.Cleanup(service.Close)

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
				ClientJobID: "same-client-key",
				Input:       Input{Prompt: "once"},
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
		t.Fatalf("concurrent Submit: %v", err)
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

func TestFailureEnvelopeAndProviderTaskID(t *testing.T) {
	service := testService(t, t.TempDir(), runnerFunc(func(context.Context, Job) (Result, error) {
		return Result{}, &RunError{
			Code: "upstream_error", Message: "post https://provider.example/v1/jobs failed", Retryable: false, TaskID: "task_failed",
		}
	}), "")
	service.Start(context.Background())
	t.Cleanup(service.Close)

	submitted, err := service.Submit(context.Background(), tenantA, SubmitRequest{Kind: KindVideo, Input: Input{Prompt: "x"}})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	job := waitStatus(t, service, tenantA, submitted.ID, StatusFailed)
	if job.Error == nil || job.Error.Code != "upstream_error" || job.Error.Retryable {
		t.Fatalf("error = %+v", job.Error)
	}
	if strings.Contains(job.Error.Message, "provider.example") {
		t.Fatalf("error leaked the provider URL: %q", job.Error.Message)
	}
	if !strings.Contains(job.Error.Message, "[redacted-url]") {
		t.Fatalf("error was not URL-redacted: %q", job.Error.Message)
	}
	if job.Error.TaskID != "task_failed" || job.ProviderTaskID != "task_failed" {
		t.Fatalf("task id = %q / %q", job.Error.TaskID, job.ProviderTaskID)
	}
}

func TestRestartResumesRunningJob(t *testing.T) {
	root := t.TempDir()
	started := make(chan struct{}, 1)
	first := testService(t, root, runnerFunc(func(ctx context.Context, _ Job) (Result, error) {
		started <- struct{}{}
		<-ctx.Done()
		return Result{}, ctx.Err()
	}), "")
	first.Start(context.Background())
	submitted, err := first.Submit(context.Background(), tenantA, SubmitRequest{Kind: KindVideo, Input: Input{Prompt: "restart"}})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not start")
	}
	waitStatus(t, first, tenantA, submitted.ID, StatusRunning)
	first.Close()

	// The journal must still carry the job as running; a graceful shutdown does
	// not fabricate a terminal failure.
	job, err := first.Get(context.Background(), tenantA, submitted.ID)
	if err != nil {
		t.Fatalf("Get after close: %v", err)
	}
	if job.Status != StatusRunning {
		t.Fatalf("status after close = %q, want running", job.Status)
	}

	var (
		mu    sync.Mutex
		calls int
	)
	second := testService(t, root, runnerFunc(func(_ context.Context, job Job) (Result, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return Result{Model: "resumed", TaskID: "task_resumed"}, nil
	}), "")
	second.Start(context.Background())
	t.Cleanup(second.Close)
	resumed := waitStatus(t, second, tenantA, submitted.ID, StatusSucceeded)
	if resumed.ID != submitted.ID || resumed.CreatedAt != submitted.CreatedAt {
		t.Fatalf("resumed job identity changed: %+v", resumed)
	}
	if resumed.ProviderTaskID != "task_resumed" {
		t.Fatalf("provider task id = %q", resumed.ProviderTaskID)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("recovery runner calls = %d, want 1", calls)
	}
}

func TestCancelQueuedJob(t *testing.T) {
	// No workers: the job is durable and queued, which is the only state in
	// which cancel is allowed.
	service := testService(t, t.TempDir(), runnerFunc(func(context.Context, Job) (Result, error) {
		return Result{}, nil
	}), "")
	job, err := service.Submit(context.Background(), tenantA, SubmitRequest{Kind: KindVideo, Input: Input{Prompt: "queued cancel"}})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	cancelled, err := service.Cancel(context.Background(), tenantA, job.ID)
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if cancelled.Status != StatusCancelled {
		t.Fatalf("status = %q, want cancelled", cancelled.Status)
	}
}

func TestCancelRunningJobIsRejected(t *testing.T) {
	started := make(chan struct{}, 1)
	service := testService(t, t.TempDir(), runnerFunc(func(ctx context.Context, _ Job) (Result, error) {
		started <- struct{}{}
		<-ctx.Done()
		return Result{}, ctx.Err()
	}), "")
	service.Start(context.Background())
	t.Cleanup(service.Close)
	submitted, err := service.Submit(context.Background(), tenantA, SubmitRequest{Kind: KindVideo, Input: Input{Prompt: "running"}})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not start")
	}
	if _, err := service.Cancel(context.Background(), tenantA, submitted.ID); !errors.Is(err, ErrNotCancellable) {
		t.Fatalf("Cancel error = %v, want ErrNotCancellable", err)
	}
}

func TestValidationAndTenantScope(t *testing.T) {
	service := testService(t, t.TempDir(), runnerFunc(func(context.Context, Job) (Result, error) {
		return Result{}, nil
	}), tenantA)
	cases := []struct {
		name    string
		tenant  string
		request SubmitRequest
		want    error
	}{
		{"unsupported kind", tenantA, SubmitRequest{Kind: "image", Input: Input{Prompt: "x"}}, ErrUnsupportedKind},
		{"empty prompt", tenantA, SubmitRequest{Kind: KindVideo}, ErrInvalidInput},
		{"duration", tenantA, SubmitRequest{Kind: KindVideo, Input: Input{Prompt: "x", Duration: 301}}, ErrInvalidInput},
		{"references", tenantA, SubmitRequest{Kind: KindVideo, Input: Input{Prompt: "x", ReferenceImageURLs: make([]string, 9)}}, ErrInvalidInput},
		{"other tenant", tenantB, SubmitRequest{Kind: KindVideo, Input: Input{Prompt: "x"}}, ErrTenantNotServed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := service.Submit(context.Background(), tc.tenant, tc.request); !errors.Is(err, tc.want) {
				t.Fatalf("Submit error = %v, want %v", err, tc.want)
			}
		})
	}

	job, err := service.Submit(context.Background(), tenantA, SubmitRequest{Kind: KindVideo, Input: Input{Prompt: "ok"}})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if _, err := service.Get(context.Background(), tenantB, job.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant Get error = %v, want ErrNotFound", err)
	}
}
