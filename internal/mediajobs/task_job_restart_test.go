package mediajobs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/mediaadapter"
)

type fakeAssetFetcher struct{}

func (fakeAssetFetcher) Fetch(context.Context, string) (mediaadapter.FetchedAsset, error) {
	return mediaadapter.FetchedAsset{Data: []byte("fetched-video"), Mime: "video/mp4"}, nil
}

// TestRestartResumesProviderTaskWithoutResubmit is the money test: the
// provider task id lives in the existing VideoJobJournal, and a restarted
// service re-executes the same (session, jobId) identity, so the task-job wire
// polls task_1 instead of creating a second billable task.
func TestRestartResumesProviderTaskWithoutResubmit(t *testing.T) {
	var submits, polls atomic.Int32
	var complete atomic.Bool
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos/generations":
			submits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"submitted","task_id":"task_1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/tasks/task_1":
			polls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if !complete.Load() {
				_, _ = w.Write([]byte(`{"status":"processing","progress":10}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":"completed","result":{"videos":[{"url":["https://asset.example/video.mp4"]}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer providerServer.Close()

	jobRoot := t.TempDir()
	providerJournalRoot := t.TempDir()

	build := func() (*mediaadapter.VideoTool, error) {
		provider, err := mediaadapter.NewTaskJobVideoProvider(mediaadapter.TaskJobVideoConfig{
			BaseURL:      providerServer.URL,
			APIKey:       "test-key",
			Model:        "video-model",
			SubmitPath:   "/videos/generations",
			TasksPath:    "/tasks/{id}",
			PollInterval: 5 * time.Millisecond,
			JobTimeout:   30 * time.Second,
			Journal:      mediaadapter.NewLayerFSVideoJobJournal(providerJournalRoot),
		})
		if err != nil {
			t.Fatalf("NewTaskJobVideoProvider: %v", err)
		}
		return mediaadapter.NewVideoTool(&mediaadapter.VideoAdapter{
			Provider: provider,
			Store:    &recordingArtifactStore{},
			Fetcher:  fakeAssetFetcher{},
		}), nil
	}

	first := testService(t, jobRoot, &VideoRunner{Build: build}, "")
	first.Start(context.Background())
	submitted, err := first.Submit(context.Background(), tenantA, SubmitRequest{
		Kind:  KindVideo,
		Input: Input{Prompt: "a long task"},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for polls.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("provider was not polled before shutdown")
		}
		time.Sleep(5 * time.Millisecond)
	}
	first.Close()
	if submits.Load() != 1 {
		t.Fatalf("submits before restart = %d, want 1", submits.Load())
	}
	running, err := first.Get(context.Background(), tenantA, submitted.ID)
	if err != nil {
		t.Fatalf("Get after close: %v", err)
	}
	if running.Status != StatusRunning {
		t.Fatalf("status after shutdown = %q, want running", running.Status)
	}

	complete.Store(true)
	second := testService(t, jobRoot, &VideoRunner{Build: build}, "")
	second.Start(context.Background())
	t.Cleanup(second.Close)
	finished := waitStatus(t, second, tenantA, submitted.ID, StatusSucceeded)
	if finished.ProviderTaskID != "task_1" {
		t.Fatalf("provider task id = %q, want task_1", finished.ProviderTaskID)
	}
	if submits.Load() != 1 {
		t.Fatalf("submits after restart = %d, want 1 (a restart must poll, not resubmit)", submits.Load())
	}
	if polls.Load() < 2 {
		t.Fatalf("polls = %d, want at least 2 (before and after restart)", polls.Load())
	}
}
