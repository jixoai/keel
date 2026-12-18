// Package mediajobs is the external media job surface: submit a video
// generation, persist it durably, execute it through the existing VideoTool,
// and let a caller poll the terminal result.
//
// The package deliberately contains no provider knowledge. It owns the job
// state machine, the tenant-scoped durable journal and the bounded worker; the
// VideoRunner adapter in video_runner.go projects a job onto VideoToolArgs and
// delegates to mediaadapter.
package mediajobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jixoai/keel/internal/mediaadapter"
)

// KindVideo is the only job kind accepted in the first version. The kind stays
// in the wire contract so image/audio can be added without changing the route.
const KindVideo = "video"

// Job statuses. They are stable strings a client can branch on.
const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// ErrNotFound is the honest answer for a missing job or a job owned by another
// tenant. The HTTP layer maps both to 404 so existence never leaks.
var ErrNotFound = errors.New("media job not found")

// ErrUnsupportedKind reports a kind this version does not serve.
var ErrUnsupportedKind = errors.New("unsupported media job kind")

// ErrInvalidInput wraps a request-shape failure. The message is caller-facing.
var ErrInvalidInput = errors.New("invalid media job input")

// ErrNotCancellable reports a running job whose provider work already started.
// The provider has no cancel API, so the job is left running instead of
// pretending otherwise.
var ErrNotCancellable = errors.New("media job cannot be cancelled")

// ErrJobTerminal reports a cancel attempt on a job that already reached a
// terminal status. It is distinct from ErrNotCancellable so the HTTP layer does
// not claim a completed job is "running".
var ErrJobTerminal = errors.New("media job is already terminal")

// ErrSessionNotFound reports a session that does not exist in the caller's
// tenant. The HTTP layer maps it to 404 without revealing whether the session
// exists in another tenant.
var ErrSessionNotFound = errors.New("media job session not found")

// ErrTenantNotServed reports a tenant this serving instance does not host. A
// keel serve process owns one tenant's model document and credentials, so
// accepting another tenant's job would execute it with the wrong provider.
var ErrTenantNotServed = errors.New("media job tenant is not served by this instance")

// Input is the video request. It mirrors mediaadapter.VideoToolArgs without the
// model-facing negative_prompt (the external contract in #487 does not include
// it; adding a field later is backward compatible).
type Input struct {
	Prompt             string   `json:"prompt"`
	Duration           int      `json:"duration,omitempty"`
	AspectRatio        string   `json:"aspect_ratio,omitempty"`
	Resolution         string   `json:"resolution,omitempty"`
	ImageURL           string   `json:"image_url,omitempty"`
	ReferenceImageURLs []string `json:"reference_image_urls,omitempty"`
	Seed               *int     `json:"seed,omitempty"`
	Audio              *bool    `json:"audio,omitempty"`
}

// SubmitRequest is the POST /v1/media/jobs body.
type SubmitRequest struct {
	Kind        string `json:"kind"`
	Input       Input  `json:"input"`
	ClientJobID string `json:"clientJobId,omitempty"`
	Session     string `json:"session,omitempty"`
}

// Error is the failed-job envelope. TaskID is the provider handle when a submit
// was acknowledged (a poll timeout keeps it so an operator can inspect the task
// without resubmitting).
type Error struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
	TaskID    string `json:"taskId,omitempty"`
}

// Job is one durable job fact. TenantID is directory-scoped in the journal and
// never serialized into the file itself.
//
// Input is persisted verbatim because a restart must re-execute the same
// request. It is bounded by the 1 MiB HTTP body cap and may contain
// caller-supplied data: URLs or presigned URLs; the journal directory is 0700,
// files are 0600, and the input is never included in an API response.
type Job struct {
	ID             string                  `json:"jobId"`
	TenantID       string                  `json:"-"`
	Kind           string                  `json:"kind"`
	Status         string                  `json:"status"`
	Model          string                  `json:"model,omitempty"`
	Usage          *mediaadapter.Usage     `json:"usage,omitempty"`
	Artifacts      []mediaadapter.Artifact `json:"artifacts,omitempty"`
	Error          *Error                  `json:"error,omitempty"`
	Input          Input                   `json:"input"`
	ClientJobID    string                  `json:"clientJobId,omitempty"`
	Session        string                  `json:"session,omitempty"`
	ProviderTaskID string                  `json:"providerTaskId,omitempty"`
	CreatedAt      time.Time               `json:"createdAt"`
	UpdatedAt      time.Time               `json:"updatedAt"`
}

// Result is the objective outcome a Runner returns.
type Result struct {
	Model     string
	Usage     mediaadapter.Usage
	Artifacts []mediaadapter.Artifact
	TaskID    string
}

// RunError is a typed runner failure. The service stores its fields as the
// public error envelope; Message is expected to be already sanitized by the
// adapter and is redacted again before persistence.
type RunError struct {
	Code      string
	Message   string
	Retryable bool
	TaskID    string
}

func (e *RunError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code == "" {
		return e.Message
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Runner executes one job. It must be safe for concurrent use by the worker
// pool. Returning a *RunError keeps the provider's code/retryable/task-id;
// other errors become a non-retryable internal_error.
type Runner interface {
	Run(ctx context.Context, job Job) (Result, error)
}
