package mediajobs

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/mediaadapter"
)

type fakeVideoProvider struct {
	mu    sync.Mutex
	calls int
	batch mediaadapter.VideoBatch
	err   error
}

func (p *fakeVideoProvider) GenerateVideo(_ context.Context, _ mediaadapter.VideoRequest) (mediaadapter.VideoBatch, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	return p.batch, p.err
}

type recordingArtifactStore struct {
	mu       sync.Mutex
	scope    agentcore.ToolRunScope
	hasScope bool
	session  string
}

func (s *recordingArtifactStore) Put(ctx context.Context, in mediaadapter.ArtifactInput) (mediaadapter.Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scope, s.hasScope = agentcore.ToolRunScopeFromContext(ctx)
	s.session = in.Session
	return mediaadapter.Artifact{
		Kind:           in.Kind,
		BlobID:         "sha256:0123456789abcdef",
		Mime:           in.Mime,
		Size:           int64(len(in.Data)),
		Width:          in.Width,
		Height:         in.Height,
		DurationMillis: in.DurationMillis,
	}, nil
}

func TestVideoRunnerUsesToolScopeAndArtifactStore(t *testing.T) {
	provider := &fakeVideoProvider{batch: mediaadapter.VideoBatch{
		Model:  "fake-video",
		Assets: []mediaadapter.ProviderAsset{{Data: []byte("mp4"), Mime: "video/mp4", Width: 1280, Height: 720, DurationMillis: 3000}},
		Usage:  mediaadapter.Usage{OutputTokens: 7},
		TaskID: "task_42",
	}}
	store := &recordingArtifactStore{}
	runner := &VideoRunner{Build: func() (*mediaadapter.VideoTool, error) {
		return mediaadapter.NewVideoTool(&mediaadapter.VideoAdapter{Provider: provider, Store: store}), nil
	}}
	job := Job{
		ID:       "33333333-3333-4333-8333-333333333333",
		TenantID: tenantA,
		Kind:     KindVideo,
		Session:  "44444444-4444-4444-8444-444444444444",
		Input:    Input{Prompt: "a river", Duration: 5},
	}
	result, err := runner.Run(context.Background(), job)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Model != "fake-video" || result.TaskID != "task_42" {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Artifacts) != 1 {
		t.Fatalf("artifacts = %+v", result.Artifacts)
	}
	artifact := result.Artifacts[0]
	if artifact.Kind != mediaadapter.ArtifactVideo || artifact.Size != 3 || artifact.DurationMillis != 3000 {
		t.Fatalf("artifact = %+v", artifact)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if !store.hasScope || store.scope.TenantID != tenantA || store.scope.SessionID != job.Session {
		t.Fatalf("scope = %+v, has=%v", store.scope, store.hasScope)
	}
	if store.session != job.Session {
		t.Fatalf("artifact session = %q, want %q", store.session, job.Session)
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want 1", provider.calls)
	}
}

func TestVideoRunnerMapsToolFailure(t *testing.T) {
	provider := &fakeVideoProvider{err: &mediaadapter.Error{
		Family:    mediaadapter.FamilyVideo,
		Op:        "generate",
		Kind:      mediaadapter.KindUpstream,
		Message:   "provider rejected the task",
		TaskID:    "task_bad",
		Retryable: false,
	}}
	runner := &VideoRunner{Build: func() (*mediaadapter.VideoTool, error) {
		return mediaadapter.NewVideoTool(&mediaadapter.VideoAdapter{Provider: provider, Store: &recordingArtifactStore{}}), nil
	}}
	job := Job{
		ID:       "55555555-5555-4555-8555-555555555555",
		TenantID: tenantA,
		Kind:     KindVideo,
		Session:  "66666666-6666-4666-8666-666666666666",
		Input:    Input{Prompt: "fail"},
	}
	_, err := runner.Run(context.Background(), job)
	var runErr *RunError
	if !errors.As(err, &runErr) {
		t.Fatalf("error = %v, want *RunError", err)
	}
	if runErr.Code != string(mediaadapter.KindUpstream) || runErr.TaskID != "task_bad" || runErr.Retryable {
		t.Fatalf("run error = %+v", runErr)
	}
}

func TestVideoRunnerBuildFailure(t *testing.T) {
	runner := &VideoRunner{Build: func() (*mediaadapter.VideoTool, error) {
		return nil, errors.New("no video model")
	}}
	_, err := runner.Run(context.Background(), Job{ID: "x", TenantID: tenantA})
	var runErr *RunError
	if !errors.As(err, &runErr) || runErr.Code != "config" {
		t.Fatalf("error = %v, want config RunError", err)
	}
}

func TestServiceWithRealVideoTool(t *testing.T) {
	provider := &fakeVideoProvider{batch: mediaadapter.VideoBatch{
		Model:  "fake-video",
		Assets: []mediaadapter.ProviderAsset{{Data: []byte("video-bytes"), Mime: "video/mp4", DurationMillis: 1000}},
		TaskID: "task_real",
	}}
	runner := &VideoRunner{Build: func() (*mediaadapter.VideoTool, error) {
		return mediaadapter.NewVideoTool(&mediaadapter.VideoAdapter{Provider: provider, Store: &recordingArtifactStore{}}), nil
	}}
	service := testService(t, t.TempDir(), runner, "")
	service.Start(context.Background())
	t.Cleanup(service.Close)

	submitted, err := service.Submit(context.Background(), tenantA, SubmitRequest{
		Kind:  KindVideo,
		Input: Input{Prompt: "through the real tool"},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	// A real provider returns immediately; poll briefly so the assertion sees a
	// terminal state rather than a scheduling snapshot.
	deadline := time.Now().Add(5 * time.Second)
	for {
		job, err := service.Get(context.Background(), tenantA, submitted.ID)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if job.Status == StatusSucceeded {
			if len(job.Artifacts) != 1 || job.Artifacts[0].BlobID != "sha256:0123456789abcdef" {
				t.Fatalf("artifacts = %+v", job.Artifacts)
			}
			if job.ProviderTaskID != "task_real" {
				t.Fatalf("task id = %q", job.ProviderTaskID)
			}
			return
		}
		if job.Status == StatusFailed {
			t.Fatalf("job failed: %+v", job.Error)
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not finish: %+v", job)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
