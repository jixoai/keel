package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/artifactstore"
	"github.com/jixoai/keel/internal/mediaadapter"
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

func newMediaJobServer(t *testing.T, runner mediajobs.Runner, readers ...MediaJobArtifactReader) (*httptest.Server, *mediajobs.Service) {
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
	cfg := Config{MediaJobs: service}
	if len(readers) > 0 {
		cfg.MediaJobArtifacts = readers[0]
	}
	server := New(cfg)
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
	if _, ok := read["input"]; ok {
		t.Fatalf("status response exposed the journal input: %v", read["input"])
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

type testReadSeekCloser struct{ *bytes.Reader }

func (testReadSeekCloser) Close() error { return nil }

type fakeJobArtifactReader struct {
	mu      sync.Mutex
	tenant  uuid.UUID
	session uuid.UUID
	blob    string
	body    []byte
	mime    string
}

func (r *fakeJobArtifactReader) OpenSessionArtifact(_ context.Context, tenantID, sessionID uuid.UUID, blobRef string) (artifactstore.SessionArtifact, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tenant, r.session, r.blob = tenantID, sessionID, blobRef
	if blobRef != "sha256:"+strings.Repeat("a", 64) {
		return artifactstore.SessionArtifact{}, artifactstore.ErrNotFound
	}
	return artifactstore.SessionArtifact{
		Content: testReadSeekCloser{bytes.NewReader(r.body)},
		BlobID:  blobRef,
		ETag:    `"etag"`,
		Mime:    r.mime,
		Size:    int64(len(r.body)),
	}, nil
}

func mediaJobRawRequest(t *testing.T, client *http.Client, method, url, tenant string, headers map[string]string) (int, http.Header, []byte) {
	t.Helper()
	request, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if tenant != "" {
		request.Header.Set("X-Tenant-ID", tenant)
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer func() { _ = response.Body.Close() }()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return response.StatusCode, response.Header, raw
}

func TestMediaJobArtifactRead(t *testing.T) {
	blobID := "sha256:" + strings.Repeat("a", 64)
	reader := &fakeJobArtifactReader{body: []byte("video"), mime: "video/mp4"}
	httpServer, service := newMediaJobServer(t, httpRunnerFunc(func(context.Context, mediajobs.Job) (mediajobs.Result, error) {
		return mediajobs.Result{
			Model: "fake-video",
			Artifacts: []mediaadapter.Artifact{{
				Kind: mediaadapter.ArtifactVideo, BlobID: blobID, Mime: "video/mp4", Size: 5, DurationMillis: 1000,
			}},
		}, nil
	}), reader)
	service.Start(context.Background())
	t.Cleanup(service.Close)
	client := httpServer.Client()

	status, body := mediaJobRequest(t, client, http.MethodPost, httpServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"video","input":{"prompt":"artifact"}}`)
	if status != http.StatusAccepted {
		t.Fatalf("submit status = %d, body = %v", status, body)
	}
	jobID := body["jobId"].(string)
	deadline := time.Now().Add(5 * time.Second)
	for {
		status, body = mediaJobRequest(t, client, http.MethodGet, httpServer.URL+"/v1/media/jobs/"+jobID, testMediaTenantA, "")
		if status == http.StatusOK && body["status"] == "succeeded" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not succeed: %d %v", status, body)
		}
		time.Sleep(10 * time.Millisecond)
	}

	status, header, raw := mediaJobRawRequest(t, client, http.MethodGet,
		httpServer.URL+"/v1/media/jobs/"+jobID+"/artifacts/0", testMediaTenantA, nil)
	if status != http.StatusOK || string(raw) != "video" {
		t.Fatalf("artifact index status = %d, body = %q", status, raw)
	}
	if got := header.Get("Content-Type"); got != "video/mp4" {
		t.Fatalf("Content-Type = %q", got)
	}
	reader.mu.Lock()
	if reader.tenant.String() != testMediaTenantA || reader.session.String() != jobID || reader.blob != blobID {
		t.Fatalf("reader call = %s/%s/%s", reader.tenant, reader.session, reader.blob)
	}
	reader.mu.Unlock()

	status, _, raw = mediaJobRawRequest(t, client, http.MethodGet,
		httpServer.URL+"/v1/media/jobs/"+jobID+"/artifacts/"+blobID, testMediaTenantA, nil)
	if status != http.StatusOK || string(raw) != "video" {
		t.Fatalf("artifact blob status = %d, body = %q", status, raw)
	}

	status, header, raw = mediaJobRawRequest(t, client, http.MethodGet,
		httpServer.URL+"/v1/media/jobs/"+jobID+"/artifacts/0", testMediaTenantA,
		map[string]string{"Range": "bytes=0-1"})
	if status != http.StatusPartialContent || string(raw) != "vi" {
		t.Fatalf("range status = %d, body = %q", status, raw)
	}
	if got := header.Get("Content-Range"); got != "bytes 0-1/5" {
		t.Fatalf("Content-Range = %q", got)
	}

	status, header, _ = mediaJobRawRequest(t, client, http.MethodHead,
		httpServer.URL+"/v1/media/jobs/"+jobID+"/artifacts/0", testMediaTenantA, nil)
	if status != http.StatusOK || header.Get("Content-Length") != "5" {
		t.Fatalf("HEAD status = %d, length = %q", status, header.Get("Content-Length"))
	}

	// Another tenant cannot reach the job, and an unlisted ref is 404.
	if status, _, _ := mediaJobRawRequest(t, client, http.MethodGet,
		httpServer.URL+"/v1/media/jobs/"+jobID+"/artifacts/0", testMediaTenantB, nil); status != http.StatusNotFound {
		t.Fatalf("cross-tenant artifact status = %d, want 404", status)
	}
	if status, _, _ := mediaJobRawRequest(t, client, http.MethodGet,
		httpServer.URL+"/v1/media/jobs/"+jobID+"/artifacts/99", testMediaTenantA, nil); status != http.StatusNotFound {
		t.Fatalf("missing artifact index status = %d, want 404", status)
	}
}

func TestMediaJobArtifactReaderNotWired(t *testing.T) {
	blobID := "sha256:" + strings.Repeat("a", 64)
	httpServer, service := newMediaJobServer(t, httpRunnerFunc(func(context.Context, mediajobs.Job) (mediajobs.Result, error) {
		return mediajobs.Result{Artifacts: []mediaadapter.Artifact{{Kind: mediaadapter.ArtifactVideo, BlobID: blobID, Mime: "video/mp4", Size: 5}}}, nil
	}))
	service.Start(context.Background())
	t.Cleanup(service.Close)
	client := httpServer.Client()
	status, body := mediaJobRequest(t, client, http.MethodPost, httpServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"video","input":{"prompt":"x"}}`)
	if status != http.StatusAccepted {
		t.Fatalf("submit status = %d, body = %v", status, body)
	}
	jobID := body["jobId"].(string)
	waitMediaJobHTTPStatus(t, client, httpServer.URL, testMediaTenantA, jobID, "succeeded")
	status, body = mediaJobRequest(t, client, http.MethodGet,
		httpServer.URL+"/v1/media/jobs/"+jobID+"/artifacts/0", testMediaTenantA, "")
	if status != http.StatusNotImplemented || body["code"] != "artifact_reader_not_wired" {
		t.Fatalf("unwired reader status = %d, body = %v", status, body)
	}
}

func TestMediaJobSessionAndTerminalErrors(t *testing.T) {
	session := "88888888-8888-4888-8888-888888888888"
	httpServer, _ := newMediaJobServer(t, httpRunnerFunc(func(context.Context, mediajobs.Job) (mediajobs.Result, error) {
		return mediajobs.Result{Model: "done"}, nil
	}))
	// The default helper has no SessionExists; a supplied session must fail
	// closed (400 invalid_arguments) rather than create an orphan owner.
	client := httpServer.Client()
	status, body := mediaJobRequest(t, client, http.MethodPost, httpServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"video","session":"`+session+`","input":{"prompt":"x"}}`)
	if status != http.StatusBadRequest || body["code"] != "invalid_arguments" {
		t.Fatalf("session without validator status = %d, body = %v", status, body)
	}

	// A wired validator that reports "not in this tenant" is the stable 404.
	validatedService, err := mediajobs.New(mediajobs.Config{
		Root:   t.TempDir(),
		Runner: httpRunnerFunc(func(context.Context, mediajobs.Job) (mediajobs.Result, error) { return mediajobs.Result{}, nil }),
		SessionExists: func(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
			return false, nil
		},
	})
	if err != nil {
		t.Fatalf("mediajobs.New: %v", err)
	}
	validatedServer := httptest.NewServer(New(Config{MediaJobs: validatedService}))
	t.Cleanup(validatedServer.Close)
	status, body = mediaJobRequest(t, validatedServer.Client(), http.MethodPost, validatedServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"video","session":"`+session+`","input":{"prompt":"x"}}`)
	if status != http.StatusNotFound || body["code"] != "session_not_found" {
		t.Fatalf("unknown session status = %d, body = %v", status, body)
	}

	// A completed job's cancel is a terminal conflict, not a "running" claim.
	terminalServer, terminalService := newMediaJobServer(t, httpRunnerFunc(func(context.Context, mediajobs.Job) (mediajobs.Result, error) {
		return mediajobs.Result{Model: "done"}, nil
	}))
	terminalService.Start(context.Background())
	t.Cleanup(terminalService.Close)
	terminalClient := terminalServer.Client()
	status, body = mediaJobRequest(t, terminalClient, http.MethodPost, terminalServer.URL+"/v1/media/jobs", testMediaTenantA,
		`{"kind":"video","input":{"prompt":"done"}}`)
	if status != http.StatusAccepted {
		t.Fatalf("terminal submit status = %d, body = %v", status, body)
	}
	terminalID := body["jobId"].(string)
	waitMediaJobHTTPStatus(t, terminalClient, terminalServer.URL, testMediaTenantA, terminalID, "succeeded")
	status, body = mediaJobRequest(t, terminalClient, http.MethodPost,
		terminalServer.URL+"/v1/media/jobs/"+terminalID+"/cancel", testMediaTenantA, "")
	if status != http.StatusConflict || body["code"] != "job_terminal" {
		t.Fatalf("terminal cancel status = %d, body = %v", status, body)
	}
	if message, _ := body["error"].(string); strings.Contains(message, "running") {
		t.Fatalf("terminal cancel message still says running: %q", message)
	}
}

func waitMediaJobHTTPStatus(t *testing.T, client *http.Client, baseURL, tenant, jobID, want string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		status, body := mediaJobRequest(t, client, http.MethodGet, baseURL+"/v1/media/jobs/"+jobID, tenant, "")
		if status == http.StatusOK && body["status"] == want {
			return body
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %s did not reach %s: %d %v", jobID, want, status, body)
		}
		time.Sleep(10 * time.Millisecond)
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
