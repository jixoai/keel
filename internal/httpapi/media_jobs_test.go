package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/mediajobs"
)

const (
	testMediaTenantA = "11111111-1111-4111-8111-111111111111"
	testMediaTenantB = "22222222-2222-4222-8222-222222222222"
)

type httpRunnerFunc func(context.Context, mediajobs.Job) (mediajobs.Result, error)

func (f httpRunnerFunc) Run(ctx context.Context, job mediajobs.Job) (mediajobs.Result, error) {
	return f(ctx, job)
}

func newMediaJobServer(t *testing.T, runner mediajobs.Runner) (*httptest.Server, *mediajobs.Service) {
	t.Helper()
	service, err := mediajobs.New(mediajobs.Config{
		Root:            t.TempDir(),
		Runner:          runner,
		RecoverInterval: 10 * time.Millisecond,
		QueueSize:       8,
		JobTimeout:      5 * time.Second,
	})
	if err != nil {
		t.Fatalf("mediajobs.New: %v", err)
	}
	server := New(Config{MediaJobs: service})
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)
	return httpServer, service
}

func mediaJobRequest(t *testing.T, client *http.Client, method, url, tenant, body string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if tenant != "" {
		request.Header.Set("X-Tenant-ID", tenant)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer func() { _ = response.Body.Close() }()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	var decoded map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("decode %s: %v (%s)", url, err, raw)
		}
	}
	return response.StatusCode, decoded
}

func TestMediaJobSubmitAndRead(t *testing.T) {
	httpServer, _ := newMediaJobServer(t, httpRunnerFunc(func(context.Context, mediajobs.Job) (mediajobs.Result, error) {
		return mediajobs.Result{}, nil
	}))
	client := httpServer.Client()

	status, body := mediaJobRequest(t, client, http.MethodPost, httpServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"video","input":{"prompt":"a lighthouse","duration":3},"clientJobId":"c1"}`)
	if status != http.StatusAccepted {
		t.Fatalf("submit status = %d, body = %v", status, body)
	}
	jobID, _ := body["jobId"].(string)
	if jobID == "" || body["kind"] != "video" || body["status"] != "queued" || body["createdAt"] == nil {
		t.Fatalf("submit body = %v", body)
	}

	// Same clientJobId returns the same job.
	status, duplicate := mediaJobRequest(t, client, http.MethodPost, httpServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"video","input":{"prompt":"a lighthouse"},"clientJobId":"c1"}`)
	if status != http.StatusAccepted || duplicate["jobId"] != jobID {
		t.Fatalf("duplicate status = %d, body = %v", status, duplicate)
	}

	status, read := mediaJobRequest(t, client, http.MethodGet, httpServer.URL+"/v1/media/jobs/"+jobID, testMediaTenantA, "")
	if status != http.StatusOK {
		t.Fatalf("read status = %d, body = %v", status, read)
	}
	if read["jobId"] != jobID || read["status"] != "queued" {
		t.Fatalf("read body = %v", read)
	}
	artifacts, ok := read["artifacts"].([]any)
	if !ok || len(artifacts) != 0 {
		t.Fatalf("artifacts = %v, want []", read["artifacts"])
	}
	if _, ok := read["createdAt"].(string); !ok {
		t.Fatalf("createdAt = %v", read["createdAt"])
	}

	// Another tenant cannot see the job.
	if status, _ := mediaJobRequest(t, client, http.MethodGet, httpServer.URL+"/v1/media/jobs/"+jobID, testMediaTenantB, ""); status != http.StatusNotFound {
		t.Fatalf("cross-tenant status = %d, want 404", status)
	}
}

func TestMediaJobUnsupportedKindAndAuth(t *testing.T) {
	httpServer, _ := newMediaJobServer(t, httpRunnerFunc(func(context.Context, mediajobs.Job) (mediajobs.Result, error) {
		return mediajobs.Result{}, nil
	}))
	client := httpServer.Client()

	status, body := mediaJobRequest(t, client, http.MethodPost, httpServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"image","input":{"prompt":"x"}}`)
	if status != http.StatusBadRequest || body["code"] != "unsupported_kind" {
		t.Fatalf("unsupported kind status = %d, body = %v", status, body)
	}

	status, _ = mediaJobRequest(t, client, http.MethodPost, httpServer.URL+"/v1/media/jobs", "",
		`{"kind":"video","input":{"prompt":"x"}}`)
	if status != http.StatusUnauthorized {
		t.Fatalf("missing tenant status = %d, want 401", status)
	}

	status, body = mediaJobRequest(t, client, http.MethodPost, httpServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"video","input":{}}`)
	if status != http.StatusBadRequest || body["code"] != "invalid_arguments" {
		t.Fatalf("invalid input status = %d, body = %v", status, body)
	}
}

func TestMediaJobCancelQueuedAndRejectsRunning(t *testing.T) {
	httpServer, _ := newMediaJobServer(t, httpRunnerFunc(func(context.Context, mediajobs.Job) (mediajobs.Result, error) {
		return mediajobs.Result{}, nil
	}))
	client := httpServer.Client()
	status, body := mediaJobRequest(t, client, http.MethodPost, httpServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"video","input":{"prompt":"cancel me"}}`)
	if status != http.StatusAccepted {
		t.Fatalf("submit status = %d, body = %v", status, body)
	}
	jobID := body["jobId"].(string)
	status, body = mediaJobRequest(t, client, http.MethodPost, httpServer.URL+"/v1/media/jobs/"+jobID+"/cancel", testMediaTenantA, "")
	if status != http.StatusOK || body["status"] != "cancelled" {
		t.Fatalf("cancel status = %d, body = %v", status, body)
	}

	// A running job is refused with the stable conflict code.
	started := make(chan struct{}, 1)
	runningServer, runningService := newMediaJobServer(t, httpRunnerFunc(func(ctx context.Context, _ mediajobs.Job) (mediajobs.Result, error) {
		started <- struct{}{}
		<-ctx.Done()
		return mediajobs.Result{}, ctx.Err()
	}))
	runningService.Start(context.Background())
	t.Cleanup(runningService.Close)
	runningClient := runningServer.Client()
	status, body = mediaJobRequest(t, runningClient, http.MethodPost, runningServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"video","input":{"prompt":"long job"}}`)
	if status != http.StatusAccepted {
		t.Fatalf("running submit status = %d, body = %v", status, body)
	}
	runningID := body["jobId"].(string)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not start")
	}
	// Wait until the status route reports running.
	deadline := time.Now().Add(5 * time.Second)
	for {
		status, body = mediaJobRequest(t, runningClient, http.MethodGet, runningServer.URL+"/v1/media/jobs/"+runningID, testMediaTenantA, "")
		if status == http.StatusOK && body["status"] == "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not reach running: %d %v", status, body)
		}
		time.Sleep(10 * time.Millisecond)
	}
	status, body = mediaJobRequest(t, runningClient, http.MethodPost, runningServer.URL+"/v1/media/jobs/"+runningID+"/cancel", testMediaTenantA, "")
	if status != http.StatusConflict || body["code"] != "cancel_not_supported" {
		t.Fatalf("running cancel status = %d, body = %v", status, body)
	}
}

func TestMediaJobServiceNotWired(t *testing.T) {
	server := New(Config{})
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	status, body := mediaJobRequest(t, httpServer.Client(), http.MethodPost, httpServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"video","input":{"prompt":"x"}}`)
	if status != http.StatusServiceUnavailable || body["code"] != "media_jobs_unavailable" {
		t.Fatalf("status = %d, body = %v", status, body)
	}
}
