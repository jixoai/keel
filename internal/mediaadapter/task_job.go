package mediaadapter

// Asynchronous task-job media wire (issue jixoai/keel#133 follow-up).
//
// The Owner-provided base (apib.ai/v1, the APIMart-derived gateway) does not
// answer an OpenAI-images response with image bytes. It acknowledges a submit
// with a task id and answers the result only through a shared task-status
// endpoint:
//
//	POST /images/generations -> 200 {"code":200,"data":[{"status":"submitted","task_id":"task_..."}]}
//	POST /videos/generations -> 200 {"status":"submitted","task_id":"task_..."}
//	GET  /tasks/{id}         -> {"code":200,"data":{"status":"processing|completed|failed|cancelled",
//	                                                  "progress":50,"result":{"images":[{"url":["https://..."]}]},
//	                                                  "error":{"message":"..."},"expires_at":1763174708}}
//
// The wire facts below are the ones the Owner verified against the real base
// (jixoai/keel#133 comments, 2026-12-12): a completed image result is a real
// PNG at data.result.images[0].url[0], a completed video result is a real MP4
// at data.result.videos[0].url[0], and submit accepts model+prompt plus the
// family parameters (the image task wire sends aspect_ratio ratio tokens; its
// providers reject pixel sizes, jixoai/keel#294).
//
// # Lifecycle rules (the money rules)
//
// A submit is billable and is therefore sent exactly once. Polling is an
// idempotent GET and may be retried at the poll cadence until the total
// deadline. When the deadline expires the task id is retained on the error and
// the adapter does not resubmit: the provider may still finish (and bill) the
// first task. Terminal failed/cancelled statuses end the call immediately and
// surface the provider's own data.error.message. A non-transient poll failure
// (401/404/...) is reported as an upstream failure with its reason.
//
// # Memory contract
//
// Media bytes never pass through this file. A completed task yields result
// URLs; the image/video adapter hands those URLs to its SSRF-safe AssetFetcher
// and persists the bounded download. Only task status documents (bounded by
// the wire client's MaxResponseBytes) are read here, and reference images are
// streamed from layerfs through base64.NewEncoder, never materialized.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jixoai/keel/internal/layerfs"
)

// Task-job defaults. The poll interval follows the provider documentation
// (5-10s for video, ~5s for images); the total deadline covers submit+poll
// only. An image normally completes in minutes; a video in 2-10 minutes. 15
// minutes is the documented envelope and the owner-observed upper bound.
const (
	defaultTaskJobTimeout      = 15 * time.Minute
	defaultTaskJobPollInterval = 5 * time.Second
	// defaultTaskJobSubmitPath is the image submit path; the video provider
	// overrides it with /videos/generations.
	defaultTaskJobSubmitPath = "/images/generations"
	// defaultTaskJobTasksPath is appended to the provider base. The base is
	// expected to include the /v1 root (https://host/v1).
	defaultTaskJobTasksPath = "/tasks/{id}"
)

// TaskJobConfig configures one task-job wire client. SubmitPath is the
// family-specific submit endpoint; TasksPath is the shared task-status
// template and must contain "{id}".
type TaskJobConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	// SubmitPath defaults to /images/generations.
	SubmitPath string
	// TasksPath defaults to /tasks/{id}.
	TasksPath string
	// Client and MaxResponseBytes are optional overrides.
	Client           *http.Client
	MaxResponseBytes int64
	// JobTimeout bounds submit + polling. Zero uses 15 minutes.
	JobTimeout time.Duration
	// PollInterval is the delay between status GETs. Zero uses 5 seconds.
	PollInterval time.Duration
}

// TaskJobClient is the shared submit -> poll -> result-URL transport for the
// asynchronous media families. It is safe to share between image and video
// providers only when they have the same base/credential and task path; each
// provider normally owns its instance because the submit path differs.
type TaskJobClient struct {
	wire         *wireClient
	model        string
	submitPath   string
	tasksPath    string
	jobTimeout   time.Duration
	pollInterval time.Duration
	// now is the clock the expires_at check and the poll deadline gate use;
	// sleep is the poll-cadence wait. Both are same-package test seams (nil
	// uses time.Now and sleepContext) so "the deadline was reached" is an
	// explicit clock fact rather than a bet on wall-clock scheduling.
	now   func() time.Time
	sleep func(context.Context, time.Duration) error
}

// NewTaskJobClient validates and builds one task-job wire client.
func NewTaskJobClient(cfg TaskJobConfig) (*TaskJobClient, error) {
	wire, err := newWireClient(cfg.BaseURL, cfg.APIKey, cfg.Client, cfg.MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	submitPath := strings.TrimSpace(cfg.SubmitPath)
	if submitPath == "" {
		submitPath = defaultTaskJobSubmitPath
	}
	tasksPath := strings.TrimSpace(cfg.TasksPath)
	if tasksPath == "" {
		tasksPath = defaultTaskJobTasksPath
	}
	if !strings.Contains(tasksPath, "{id}") {
		return nil, configError(FamilyImage, "poll",
			`the task status path must contain the "{id}" placeholder`)
	}
	jobTimeout := cfg.JobTimeout
	if jobTimeout <= 0 {
		jobTimeout = defaultTaskJobTimeout
	}
	pollInterval := cfg.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultTaskJobPollInterval
	}
	return &TaskJobClient{
		wire:         wire,
		model:        strings.TrimSpace(cfg.Model),
		submitPath:   submitPath,
		tasksPath:    tasksPath,
		jobTimeout:   jobTimeout,
		pollInterval: pollInterval,
		now:          time.Now,
	}, nil
}

// nowTime reads the clock seam (same pattern as the video job journal).
func (c *TaskJobClient) nowTime() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// sleepPoll waits one poll interval through the sleep seam.
func (c *TaskJobClient) sleepPoll(ctx context.Context, delay time.Duration) error {
	if c.sleep != nil {
		return c.sleep(ctx, delay)
	}
	return sleepContext(ctx, delay)
}

// reserveWaitBudget is the minimum time a concurrent replay must be allowed
// to wait for the winner's reserve/submit/Put critical section. The submit
// HTTP client timeout bounds the POST; when the client has none, the overall
// job context does. A margin covers journal fsync and the task-id write.
func mediaJobReserveBudget(client *http.Client, jobTimeout time.Duration) time.Duration {
	budget := jobTimeout
	if client != nil && client.Timeout > 0 && (budget <= 0 || client.Timeout < budget) {
		budget = client.Timeout
	}
	if budget <= 0 {
		budget = defaultTaskJobTimeout
	}
	return budget + time.Minute
}

func (c *TaskJobClient) reserveWaitBudget() time.Duration {
	if c == nil || c.wire == nil {
		return mediaJobReserveBudget(nil, 0)
	}
	return mediaJobReserveBudget(c.wire.client, c.jobTimeout)
}

// beginMediaJobSubmit marks the winner's billable submit as in flight when the
// journal supports leases. The returned function is idempotent.
func beginMediaJobSubmit(journal VideoJobJournal, key string, budget time.Duration) func() {
	if lease, ok := journal.(VideoJobSubmitLease); ok {
		return lease.BeginSubmit(key, budget)
	}
	return func() {}
}

// TaskJobSubmit is one submit descriptor. Family names the media family for
// typed errors; WriteBody streams the JSON request (a body builder, so a
// reference image can be encoded from layerfs without a second in-memory
// copy). The submit path is the client's configured one.
type TaskJobSubmit struct {
	Family    string
	WriteBody func(io.Writer) error
}

// TaskJobResult is a completed task: the provider's result URL plus the
// objective facts the status document carried.
type TaskJobResult struct {
	TaskID   string
	Model    string
	AssetURL string
	Progress int
	Usage    Usage
}

// Run submits once and polls to a terminal status under the configured total
// deadline. Providers that need the crash-replay journal drive SubmitOnce and
// PollTask directly so the journal can wrap the submit; this helper remains
// the journal-free convenience path.
func (c *TaskJobClient) Run(ctx context.Context, submit TaskJobSubmit) (TaskJobResult, error) {
	if c == nil || c.wire == nil {
		return TaskJobResult{}, configError(submit.Family, "submit", "task-job wire is not configured")
	}
	jobCtx, cancel := context.WithTimeout(ctx, c.jobTimeout)
	defer cancel()
	taskID, err := c.SubmitOnce(jobCtx, submit)
	if err != nil {
		return TaskJobResult{}, err
	}
	return c.PollTask(jobCtx, submit.Family, taskID)
}

// SubmitOnce sends the submit exactly once and returns the task id. It never
// retries: a submit is billable and a lost response may already have created
// a task. A transport/deadline failure is non-retryable and carries no task
// id (the outcome is unknown).
func (c *TaskJobClient) SubmitOnce(ctx context.Context, submit TaskJobSubmit) (string, error) {
	if c == nil || c.wire == nil {
		return "", configError(submit.Family, "submit", "task-job wire is not configured")
	}
	body := streamJSONBody(submit.WriteBody)
	defer func() { _ = body.Close() }()
	raw, status, err := c.wire.postStream(ctx, submit.Family, "submit", c.submitPath, body, nil)
	if err != nil {
		if ctx.Err() != nil {
			return "", c.contextFailure(ctx, ctx.Err(), submit.Family, "submit", "")
		}
		return "", taskJobFailure(submit.Family, "submit", status, err, "", c.wire.apiKey)
	}
	taskID, err := parseTaskJobSubmit(raw, submit.Family, c.wire.apiKey)
	if err != nil {
		return "", err
	}
	return taskID, nil
}

// PollTask follows GET {base}/tasks/{id} until a terminal status or the
// context deadline. A timeout retains the task id on the error; the caller
// (or an operator) may resume polling the same task, and nothing here ever
// submits again.
func (c *TaskJobClient) PollTask(ctx context.Context, family, taskID string) (TaskJobResult, error) {
	if c == nil || c.wire == nil {
		return TaskJobResult{}, configError(family, "poll", "task-job wire is not configured")
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return TaskJobResult{}, configError(family, "poll", "the task id is required to poll a task")
	}
	for {
		if err := ctx.Err(); err != nil {
			return TaskJobResult{}, c.contextFailure(ctx, err, family, "poll", taskID)
		}
		// The context deadline bounds in-flight requests; this explicit clock
		// comparison makes "the deadline was reached" a fact the poll loop acts
		// on, so tests can advance c.now instead of betting on a wall-clock
		// budget (#280).
		if deadline, ok := ctx.Deadline(); ok && !c.nowTime().Before(deadline) {
			return TaskJobResult{}, c.contextFailure(ctx, context.DeadlineExceeded, family, "poll", taskID)
		}
		if err := c.sleepPoll(ctx, c.pollInterval); err != nil {
			return TaskJobResult{}, c.contextFailure(ctx, err, family, "poll", taskID)
		}
		raw, status, err := c.wire.getJSON(ctx, family, "poll", c.taskPath(taskID))
		if err != nil {
			if transientJobFailure(status, err) && ctx.Err() == nil {
				// Idempotent GET: a transport/429/5xx blip is retried at the
				// poll cadence and never creates a second task.
				continue
			}
			if ctx.Err() != nil {
				return TaskJobResult{}, c.contextFailure(ctx, ctx.Err(), family, "poll", taskID)
			}
			return TaskJobResult{}, taskJobFailure(family, "poll", status, err, taskID, c.wire.apiKey)
		}
		doc, err := parseTaskJobStatus(raw, family, c.wire.apiKey)
		if err != nil {
			return TaskJobResult{}, taskJobFailure(family, "poll", status, err, taskID, c.wire.apiKey)
		}
		result, terminal, err := c.evaluate(doc, family, taskID)
		if err != nil {
			return TaskJobResult{}, err
		}
		if terminal {
			return result, nil
		}
	}
}

// taskPath renders the status path template for one task id.
func (c *TaskJobClient) taskPath(taskID string) string {
	return strings.ReplaceAll(c.tasksPath, "{id}", url.PathEscape(taskID))
}

// contextFailure classifies a deadline/cancellation while a task exists. Both
// are non-retryable: the adapter must not invite a second billable submit.
func (c *TaskJobClient) contextFailure(ctx context.Context, err error, family, op, taskID string) *Error {
	if family == "" {
		family = FamilyImage
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		message := fmt.Sprintf(
			"the task did not finish within %s; it was not resubmitted (the provider may still complete and bill it)",
			c.jobTimeout)
		return &Error{
			Family: family, Op: op, Kind: KindTimeout, TaskID: taskID,
			Message: message, Retryable: false, Err: err,
		}
	}
	return &Error{
		Family: family, Op: op, Kind: KindCancelled, TaskID: taskID,
		Message:   "the task was cancelled before it reached a terminal state; it was not resubmitted",
		Retryable: false, Err: err,
	}
}

// evaluate turns one parsed status document into either a terminal result or
// "keep polling". Failure/cancelled statuses are terminal errors here.
func (c *TaskJobClient) evaluate(doc taskJobStatusDoc, family, taskID string) (TaskJobResult, bool, error) {
	switch doc.normalizedStatus() {
	case "completed", "succeeded", "success":
		assetURL, expiresAt, err := doc.resultURL(family)
		if err != nil {
			return TaskJobResult{}, true, taskJobStatusError(family, taskID, err.Error(), c.wire.apiKey)
		}
		if expiresAt > 0 && c.nowTime().Unix() >= expiresAt {
			return TaskJobResult{}, true, taskJobStatusError(family, taskID, fmt.Sprintf(
				"the result URL expired at %d (unix seconds); refusing to download it", expiresAt), c.wire.apiKey)
		}
		return TaskJobResult{
			TaskID:   firstNonEmpty(doc.ID, taskID),
			Model:    doc.Model,
			AssetURL: assetURL,
			Progress: doc.Progress,
			Usage: Usage{
				InputTokens:  firstPositive(doc.Usage.InputTokens, doc.Usage.PromptTokens),
				OutputTokens: doc.Usage.OutputTokens,
			},
		}, true, nil
	case "failed":
		return TaskJobResult{}, true, &Error{
			Family: family, Op: "poll", Kind: KindUpstream, TaskID: taskID,
			Message:   firstNonEmpty(doc.errorMessage(c.wire.apiKey), "the task failed without an error message"),
			Retryable: false,
		}
	case "cancelled", "canceled":
		return TaskJobResult{}, true, &Error{
			Family: family, Op: "poll", Kind: KindCancelled, TaskID: taskID,
			Message:   firstNonEmpty(doc.errorMessage(c.wire.apiKey), "the provider cancelled the task"),
			Retryable: false,
		}
	default:
		// pending/processing and any unknown non-terminal status keep polling
		// inside the deadline; an unknown token is not a terminal fact.
		return TaskJobResult{}, false, nil
	}
}

// taskJobFailure forces retryable=false (a task may exist and bill) and
// attaches the task id when one is known. The provider key is scrubbed from
// both typed messages (which may have been built before the key was available)
// and raw errors.
func taskJobFailure(family, op string, status int, err error, taskID, key string) error {
	if err == nil {
		return nil
	}
	var typed *Error
	if errors.As(err, &typed) {
		copied := *typed
		copied.Retryable = false
		copied.TaskID = firstNonEmpty(copied.TaskID, taskID)
		copied.Message = sanitize(copied.Message, key)
		if copied.Op == "" {
			copied.Op = op
		}
		return &copied
	}
	return &Error{
		Family: family, Op: op, Kind: KindUpstream, Status: status, TaskID: taskID,
		Message: sanitize(err.Error(), key), Retryable: false, Err: err,
	}
}

func taskJobStatusError(family, taskID, message, key string) *Error {
	return &Error{
		Family: family, Op: "poll", Kind: KindUpstream, TaskID: taskID,
		Message: sanitize(message, key), Retryable: false,
	}
}

// nonRetryableTaskJobError is the task-job equivalent of
// nonRetryableVideoError: both submit and poll failures must never invite an
// automatic second billable submit, and both are rendered without the key.
func nonRetryableTaskJobError(family, op, key string, err error) error {
	if err == nil {
		return nil
	}
	var typed *Error
	if errors.As(err, &typed) {
		copied := *typed
		copied.Family = family
		copied.Retryable = false
		if copied.Op == "" {
			copied.Op = op
		}
		copied.Message = taskJobMessage(family, sanitize(copied.Message, key))
		return &copied
	}
	return &Error{
		Family: family, Op: op, Kind: KindUpstream,
		Message: taskJobMessage(family, sanitize(err.Error(), key)), Retryable: false, Err: err,
	}
}

// taskJobMessage keeps the shared LayerFSVideoJobJournal's legacy wording from
// leaking into an image failure. The journal implementation predates the image
// task wire and its record format remains shared, but callers should see the
// family they actually invoked.
func taskJobMessage(family, message string) string {
	if family != FamilyImage {
		return message
	}
	message = strings.ReplaceAll(message, "video job journal", "image task journal")
	message = strings.ReplaceAll(message, "video job create", "image task submit")
	message = strings.ReplaceAll(message, "video job", "image task")
	message = strings.ReplaceAll(message, "video task", "image task")
	return message
}

// taskJobSubmitEnvelope tolerates the two submit shapes the provider base
// documents: the OpenAI-images envelope ({"code":200,"data":[{"status":
// "submitted","task_id":...}]}) and the flat video envelope ({"status":
// "submitted","task_id":...}). Both are pinned in the fake tests.
type taskJobSubmitEnvelope struct {
	Code    json.RawMessage `json:"code"`
	Status  string          `json:"status"`
	TaskID  string          `json:"task_id"`
	Data    json.RawMessage `json:"data"`
	Error   json.RawMessage `json:"error"`
	Message string          `json:"message"`
}

func parseTaskJobSubmit(raw []byte, family, key string) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return "", taskJobStatusError(family, "", "provider returned an empty submit response", key)
	}
	var envelope taskJobSubmitEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return "", taskJobStatusError(family, "", "provider returned an invalid submit document", key)
	}
	if taskID := strings.TrimSpace(envelope.TaskID); taskID != "" {
		return taskID, nil
	}
	if len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		// The OpenAI-images shape is an array with one submitted entry.
		var entries []struct {
			Status string `json:"status"`
			TaskID string `json:"task_id"`
		}
		if json.Unmarshal(envelope.Data, &entries) == nil {
			for _, entry := range entries {
				if strings.TrimSpace(entry.TaskID) != "" {
					return strings.TrimSpace(entry.TaskID), nil
				}
			}
		}
		var object struct {
			TaskID string `json:"task_id"`
		}
		if json.Unmarshal(envelope.Data, &object) == nil && strings.TrimSpace(object.TaskID) != "" {
			return strings.TrimSpace(object.TaskID), nil
		}
	}
	if message := taskJobEnvelopeMessage(raw, key); message != "" {
		return "", taskJobStatusError(family, "", message, key)
	}
	return "", taskJobStatusError(family, "",
		"the provider acknowledged the submit without a task id; refusing to guess or resubmit", key)
}

// taskJobStatusDoc is one task-status payload under data (or a flat document).
type taskJobStatusDoc struct {
	Code      json.RawMessage `json:"code"`
	ID        string          `json:"id"`
	Status    string          `json:"status"`
	Progress  int             `json:"progress"`
	Model     string          `json:"model"`
	ExpiresAt json.RawMessage `json:"expires_at"`
	Result    struct {
		Images []json.RawMessage `json:"images"`
		Videos []json.RawMessage `json:"videos"`
	} `json:"result"`
	Error   json.RawMessage `json:"error"`
	Message string          `json:"message"`
	Usage   struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
		PromptTokens int `json:"prompt_tokens"`
	} `json:"usage"`
	// Data tolerates a second level of wrapping ({"data":{"data":{...}}}).
	Data json.RawMessage `json:"data"`
}

func (d taskJobStatusDoc) normalizedStatus() string {
	return strings.ToLower(strings.TrimSpace(d.Status))
}

func (d taskJobStatusDoc) errorMessage(key string) string {
	code, message := taskJobErrorParts(d.Error)
	if code == "" && message == "" {
		message = strings.TrimSpace(d.Message)
	}
	if code == "" && message == "" {
		// A gateway may wrap the failure in a second envelope.
		message = taskJobEnvelopeMessage(d.Data, key)
	}
	return sanitize(joinTaskJobError(code, message), key)
}

// taskJobErrorParts extracts code/message from the common error shapes without
// losing either field. The provider controls both, so both are sanitized by the
// caller before they can reach a log, event or model context.
func taskJobErrorParts(raw json.RawMessage) (string, string) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return "", strings.TrimSpace(text)
	}
	var object struct {
		Code    json.RawMessage `json:"code"`
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
		Error   json.RawMessage `json:"error"`
		Data    json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &object) != nil {
		return "", ""
	}
	code := strings.TrimSpace(jsonText(object.Code))
	message := strings.TrimSpace(object.Message)
	if message == "" {
		message = strings.TrimSpace(jsonText(object.Detail))
	}
	if message == "" && len(object.Error) > 0 && string(object.Error) != "null" {
		nestedCode, nestedMessage := taskJobErrorParts(object.Error)
		code = firstNonEmpty(code, nestedCode)
		message = nestedMessage
	}
	if message == "" && len(object.Data) > 0 && string(object.Data) != "null" {
		nestedCode, nestedMessage := taskJobErrorParts(object.Data)
		code = firstNonEmpty(code, nestedCode)
		message = nestedMessage
	}
	return code, message
}

func joinTaskJobError(code, message string) string {
	code = strings.TrimSpace(code)
	message = strings.TrimSpace(message)
	switch {
	case code != "" && message != "":
		return code + ": " + message
	case code != "":
		return code
	default:
		return message
	}
}

// resultURL extracts the first result URL for the family and the expiry the
// provider attached to it (0 = none declared).
func (d taskJobStatusDoc) resultURL(family string) (string, int64, error) {
	items := d.Result.Images
	kind := "image"
	if family == FamilyVideo {
		items = d.Result.Videos
		kind = "video"
	}
	if len(items) == 0 {
		return "", 0, fmt.Errorf("the task completed without any %s result", kind)
	}
	var item struct {
		URL       json.RawMessage `json:"url"`
		ExpiresAt json.RawMessage `json:"expires_at"`
	}
	if err := json.Unmarshal(items[0], &item); err != nil {
		return "", 0, fmt.Errorf("the %s result is malformed", kind)
	}
	assetURL := taskJobURLString(item.URL)
	if assetURL == "" {
		return "", 0, fmt.Errorf("the %s result carried no URL", kind)
	}
	expiresAt := taskJobUnix(item.ExpiresAt)
	if expiresAt == 0 {
		expiresAt = taskJobUnix(d.ExpiresAt)
	}
	return assetURL, expiresAt, nil
}

// taskJobURLString accepts the documented URL array (or a bare string) and
// returns the first non-empty entry.
func taskJobURLString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var single string
	if json.Unmarshal(raw, &single) == nil {
		return strings.TrimSpace(single)
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		for _, value := range list {
			if strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}

// parseTaskJobStatus unwraps the envelope and returns the status document.
func parseTaskJobStatus(raw []byte, family, key string) (taskJobStatusDoc, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return taskJobStatusDoc{}, taskJobStatusError(family, "", "the provider returned an empty task status response", key)
	}
	var envelope taskJobStatusDoc
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return taskJobStatusDoc{}, taskJobStatusError(family, "", "the provider returned an invalid task status document", key)
	}
	doc := envelope
	if len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		var inner taskJobStatusDoc
		if err := json.Unmarshal(envelope.Data, &inner); err == nil {
			if strings.TrimSpace(inner.Status) != "" || len(inner.Result.Images) > 0 || len(inner.Result.Videos) > 0 {
				doc = inner
			}
		}
		// A gateway may wrap the object in a one-element array.
		var list []json.RawMessage
		if json.Unmarshal(envelope.Data, &list) == nil && len(list) > 0 {
			var first taskJobStatusDoc
			if json.Unmarshal(list[0], &first) == nil && strings.TrimSpace(first.Status) != "" {
				doc = first
			}
		}
	}
	if strings.TrimSpace(doc.Status) == "" && len(doc.Result.Images) == 0 && len(doc.Result.Videos) == 0 {
		if message := taskJobEnvelopeMessage(raw, key); message != "" {
			return taskJobStatusDoc{}, taskJobStatusError(family, "", message, key)
		}
		return taskJobStatusDoc{}, taskJobStatusError(family, "", "the task status document carried no status", key)
	}
	doc.Status = doc.normalizedStatus()
	return doc, nil
}

// taskJobEnvelopeMessage extracts a human-readable upstream message from the
// common envelopes, including the task-status data.error.message path.
func taskJobEnvelopeMessage(raw json.RawMessage, key string) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var envelope struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
		Data    struct {
			Error   json.RawMessage `json:"error"`
			Message string          `json:"message"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return ""
	}
	message := ""
	switch {
	case strings.TrimSpace(envelope.Message) != "":
		message = envelope.Message
	case strings.TrimSpace(envelope.Data.Message) != "":
		message = envelope.Data.Message
	case len(envelope.Error) > 0 && string(envelope.Error) != "null":
		code, detail := taskJobErrorParts(envelope.Error)
		message = joinTaskJobError(code, detail)
		if message == "" {
			message = jsonText(envelope.Error)
		}
	case len(envelope.Data.Error) > 0 && string(envelope.Data.Error) != "null":
		code, detail := taskJobErrorParts(envelope.Data.Error)
		message = joinTaskJobError(code, detail)
		if message == "" {
			message = jsonText(envelope.Data.Error)
		}
	case jsonText(envelope.Detail) != "" && string(envelope.Detail) != "null":
		message = jsonText(envelope.Detail)
	}
	return sanitize(message, key)
}

// taskJobUnix parses an expires_at value that may be a number or a numeric
// string.
func taskJobUnix(raw json.RawMessage) int64 {
	if len(raw) == 0 || string(raw) == "null" {
		return 0
	}
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		if value, err := number.Int64(); err == nil {
			return value
		}
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		value, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		if err == nil {
			return value
		}
	}
	return 0
}

// TaskJobImageProvider implements ImageProvider over the asynchronous task
// wire. The request body is model/prompt/aspect_ratio (a ratio token: pixel
// sizes are rejected by the provider, jixoai/keel#294) and, when reference
// inputs are present, image_urls (the provider's documented reference field).
// The completed result is a URL; the adapter — not the provider — downloads it
// through the SSRF-safe fetcher.
type TaskJobImageProvider struct {
	job        *TaskJobClient
	model      string
	submitPath string
	journal    VideoJobJournal
	store      *layerfs.Store
}

// TaskJobImageConfig configures one image task provider.
type TaskJobImageConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	// SubmitPath defaults to /images/generations.
	SubmitPath       string
	TasksPath        string
	Client           *http.Client
	MaxResponseBytes int64
	JobTimeout       time.Duration
	PollInterval     time.Duration
	// Store streams sha256 reference inputs into image_urls and, when Journal
	// is nil, supplies the journal root.
	Store *layerfs.Store
	// Journal is the durable tool-call -> task-id journal. Nil derives one from
	// Store; nil with no Store makes GenerateImage fail closed, exactly like the
	// video task wire.
	Journal VideoJobJournal
}

// NewTaskJobImageProvider validates and builds one image task provider.
func NewTaskJobImageProvider(cfg TaskJobImageConfig) (*TaskJobImageProvider, error) {
	submitPath := strings.TrimSpace(cfg.SubmitPath)
	if submitPath == "" {
		submitPath = defaultTaskJobSubmitPath
	}
	client, err := NewTaskJobClient(TaskJobConfig{
		BaseURL:          cfg.BaseURL,
		APIKey:           cfg.APIKey,
		Model:            cfg.Model,
		SubmitPath:       submitPath,
		TasksPath:        cfg.TasksPath,
		Client:           cfg.Client,
		MaxResponseBytes: cfg.MaxResponseBytes,
		JobTimeout:       cfg.JobTimeout,
		PollInterval:     cfg.PollInterval,
	})
	if err != nil {
		return nil, err
	}
	journal := cfg.Journal
	if journal == nil && cfg.Store != nil {
		journal = NewLayerFSVideoJobJournal(cfg.Store.Root())
	}
	return &TaskJobImageProvider{
		job:        client,
		model:      strings.TrimSpace(cfg.Model),
		submitPath: submitPath,
		journal:    journal,
		store:      cfg.Store,
	}, nil
}

var _ ImageProvider = (*TaskJobImageProvider)(nil)

// Name reports the wire family, for diagnostics.
func (p *TaskJobImageProvider) Name() string { return "task-job" }

// GenerateImage implements ImageProvider with the same durable replay
// contract as the video task wire: validate -> reserve -> submit once ->
// journal the task id -> poll to terminal. The runner can replay an
// uncommitted image tool call; a blind second submit would bill twice.
func (p *TaskJobImageProvider) GenerateImage(ctx context.Context, req ImageRequest) (batch ImageBatch, err error) {
	if p == nil || p.job == nil {
		return ImageBatch{}, configError(FamilyImage, "generate", "task-job image wire is not configured")
	}
	aspectRatio, err := normalizeImageAspectRatio(FamilyImage, req.AspectRatio)
	if err != nil {
		return ImageBatch{}, err
	}
	if size := strings.TrimSpace(req.Size); size != "" {
		// Issue jixoai/keel#294: this wire's providers accept ratio tokens and
		// reject pixel sizes. Refuse before the reservation and the billable
		// submit instead of sending a size upstream to be rejected.
		return ImageBatch{}, requestError(FamilyImage, "generate",
			"the task-job image wire sends aspect_ratio ratio tokens (for example 16:9) and does not accept a WIDTHxHEIGHT size; use aspect_ratio instead",
			[]FieldError{{
				Field:   "size",
				Message: "not supported by the task-job wire; use aspect_ratio",
			}})
	}
	model := firstNonEmpty(req.Model, p.model)
	payload := taskJobImageRequest{
		Model:       model,
		Prompt:      strings.TrimSpace(req.Prompt),
		AspectRatio: aspectRatio,
		N:           req.N,
	}
	inputs := taskJobImageInputs(req)
	writeBody := func(w io.Writer) error {
		return writeTaskJobImageRequest(w, payload, inputs, p.store)
	}
	// The body estimate is computed before the reservation/submit so every
	// failure after this point (including a 413) can report how large the
	// request was. It reads no image bytes: blobs are accounted by size.
	facts := requestFactsFor(inputs, writeBody)
	defer func() {
		if err != nil {
			err = attachRequestFacts(err, facts)
			return
		}
		batch.BodyBytes = facts.BodyBytesEstimate
	}()
	if err := checkTaskJobInputs(FamilyImage, inputs, p.store); err != nil {
		// Fail before the reservation and before the submit: an input the body
		// writer cannot serialize must not create a journal record or a billable
		// task with a truncated request.
		return ImageBatch{}, err
	}
	callID, ok := ToolCallIDFromContext(ctx)
	if !ok {
		return ImageBatch{}, configError(FamilyImage, "generate",
			"image generation requires a stable tool call id for crash replay protection")
	}
	session, ok := artifactSession(ctx)
	if !ok {
		return ImageBatch{}, configError(FamilyImage, "generate",
			"image generation requires a session for crash replay protection")
	}
	if p.journal == nil {
		return ImageBatch{}, configError(FamilyImage, "generate",
			"image task journal is not configured; refusing to create a billable task without crash replay protection")
	}
	key, err := videoJobJournalKey(session, callID)
	if err != nil {
		return ImageBatch{}, err
	}
	fingerprint := taskJobFingerprint(p.job.wire.baseURL, model, p.submitPath)
	jobCtx, cancel := context.WithTimeout(ctx, p.job.jobTimeout)
	defer cancel()
	// Publish this submit's window before reserving, so the reservation itself
	// can carry a lease a concurrent replay can observe.
	jobCtx = withMediaJobSubmitBudget(jobCtx, p.job.reserveWaitBudget())

	journal := p.journal
	record, claimed, journalErr := journal.Reserve(jobCtx, key, fingerprint)
	if journalErr != nil {
		if jobCtx.Err() != nil {
			return ImageBatch{}, p.job.contextFailure(jobCtx, jobCtx.Err(), FamilyImage, "journal", "")
		}
		return ImageBatch{}, nonRetryableTaskJobError(FamilyImage, "journal", p.job.wire.apiKey, journalErr)
	}
	if !claimed {
		if strings.TrimSpace(record.JobID) == "" {
			return ImageBatch{}, configError(FamilyImage, "journal",
				"a previous image task submit has an unknown outcome (no task id); refusing to POST again; manual confirmation required")
		}
		if record.Fingerprint != fingerprint {
			return ImageBatch{}, &Error{
				Family: FamilyImage, Op: "journal", Kind: KindConfig, Retryable: false,
				Message: "the journaled image task belongs to a different provider/model; refusing to poll or submit",
			}
		}
		return p.finish(jobCtx, model, record.JobID)
	}

	endSubmit := beginMediaJobSubmit(journal, key, p.job.reserveWaitBudget())
	defer endSubmit()
	taskID, err := p.job.SubmitOnce(jobCtx, TaskJobSubmit{
		Family:    FamilyImage,
		WriteBody: writeBody,
	})
	if err != nil {
		if jobCtx.Err() != nil {
			return ImageBatch{}, p.job.contextFailure(jobCtx, jobCtx.Err(), FamilyImage, "submit", "")
		}
		return ImageBatch{}, nonRetryableTaskJobError(FamilyImage, "submit", p.job.wire.apiKey, err)
	}
	if err := journal.Put(context.WithoutCancel(jobCtx), key, VideoJobRecord{
		JobID:       taskID,
		Fingerprint: fingerprint,
	}); err != nil {
		// The task exists and may be billed; continuing would leave the runner
		// replay without a task id and could submit again.
		return ImageBatch{}, &Error{
			Family: FamilyImage, Op: "journal", Kind: KindArtifact, TaskID: taskID,
			Retryable: false,
			Message: fmt.Sprintf(
				"image task %s was created but its replay journal could not be written; refusing to continue", taskID),
			Err: err,
		}
	}
	return p.finish(jobCtx, model, taskID)
}

// finish polls one existing task and maps the completed result URL to the
// image batch. It is shared by the submit and replay paths.
func (p *TaskJobImageProvider) finish(ctx context.Context, model, taskID string) (ImageBatch, error) {
	result, err := p.job.PollTask(ctx, FamilyImage, taskID)
	if err != nil {
		return ImageBatch{}, nonRetryableTaskJobError(FamilyImage, "poll", p.job.wire.apiKey, err)
	}
	if strings.TrimSpace(result.AssetURL) == "" {
		return ImageBatch{}, &Error{
			Family: FamilyImage, Op: "poll", Kind: KindUpstream, TaskID: taskID,
			Message: "the task completed without an image URL",
		}
	}
	return ImageBatch{
		Model:  firstNonEmpty(result.Model, model),
		Assets: []ProviderAsset{{URL: result.AssetURL}},
		Usage:  result.Usage,
	}, nil
}

type taskJobImageRequest struct {
	Model       string
	Prompt      string
	AspectRatio string
	N           int
}

// writeTaskJobImageRequest serializes the image task body. This wire carries a
// ratio token, never a pixel size (issue jixoai/keel#294). Reference images are
// streamed from layerfs through the shared JSON writers; scalar fields are the
// only materialized values.
func writeTaskJobImageRequest(w io.Writer, payload taskJobImageRequest, inputs []MediaInput, store *layerfs.Store) error {
	object := newJSONObject(w)
	if payload.Model != "" {
		if err := object.stringField("model", payload.Model); err != nil {
			return err
		}
	}
	if err := object.stringField("prompt", payload.Prompt); err != nil {
		return err
	}
	if err := object.optionalInt("n", payload.N); err != nil {
		return err
	}
	if err := object.optionalString("aspect_ratio", payload.AspectRatio); err != nil {
		return err
	}
	if len(inputs) > 0 {
		if err := object.rawField("image_urls", func(value io.Writer) error {
			return writeMediaInputsArray(value, inputs, store)
		}); err != nil {
			return err
		}
	}
	return object.close()
}

// taskJobImageInputs merges the primary source image and the reference list
// into the provider's single image_urls array (documented up to 9 entries).
func taskJobImageInputs(req ImageRequest) []MediaInput {
	primary := effectiveMediaInput(req.ImageInput, req.ImageURL)
	references := effectiveMediaInputs(req.ReferenceImageInputs, req.ReferenceImageURLs)
	if primary.IsZero() {
		return references
	}
	inputs := make([]MediaInput, 0, len(references)+1)
	inputs = append(inputs, primary)
	return append(inputs, references...)
}

// checkTaskJobInputs refuses an input set the request writer could not
// serialize before the submit is sent. The provider documents at most 9
// reference images; a layerfs blob needs a store to be streamed. Both are
// observable facts, so a bad input fails with a request/config error instead
// of a billable task carrying a truncated request.
func checkTaskJobInputs(family string, inputs []MediaInput, store *layerfs.Store) error {
	if len(inputs) > MaxReferenceImages {
		return requestError(family, "generate",
			fmt.Sprintf("at most %d reference images are accepted by this wire", MaxReferenceImages),
			[]FieldError{{
				Field:   "reference_image_urls",
				Message: fmt.Sprintf("at most %d reference images", MaxReferenceImages),
			}})
	}
	for _, input := range inputs {
		if input.Blob == nil {
			continue
		}
		if store == nil {
			return configError(family, "generate",
				"a layerfs image reference needs the artifact store to be streamed to this wire")
		}
		if !input.Blob.Hash.Valid() || input.Blob.Size <= 0 || supportedImageMIME(input.Blob.Mime) == "" {
			return requestError(family, "generate",
				"a layerfs image reference is malformed", nil)
		}
	}
	return nil
}

// wire: POST /videos/generations (model/prompt/duration/aspect_ratio/
// resolution/image_urls) -> GET /tasks/{id} -> result.videos[0].url[0].
//
// A video task is billable and long-running, so this provider reuses the
// durable crash-replay journal the synchronous video job introduced: a
// replayed tool call resumes the journaled task id instead of submitting
// again. Without a journal the provider fails closed.
type TaskJobVideoProvider struct {
	job        *TaskJobClient
	model      string
	submitPath string
	journal    VideoJobJournal
	store      *layerfs.Store
}

// TaskJobVideoConfig configures one video task provider.
type TaskJobVideoConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	// SubmitPath defaults to /videos/generations.
	SubmitPath       string
	TasksPath        string
	Client           *http.Client
	MaxResponseBytes int64
	JobTimeout       time.Duration
	PollInterval     time.Duration
	// Store streams sha256 reference inputs into image_urls and, when Journal
	// is nil, supplies the journal root.
	Store *layerfs.Store
	// Journal is the durable tool-call -> task-id journal. Nil derives one
	// from Store; nil with no Store makes GenerateVideo fail closed.
	Journal VideoJobJournal
}

// NewTaskJobVideoProvider validates and builds one video task provider.
func NewTaskJobVideoProvider(cfg TaskJobVideoConfig) (*TaskJobVideoProvider, error) {
	submitPath := strings.TrimSpace(cfg.SubmitPath)
	if submitPath == "" {
		submitPath = "/videos/generations"
	}
	client, err := NewTaskJobClient(TaskJobConfig{
		BaseURL:          cfg.BaseURL,
		APIKey:           cfg.APIKey,
		Model:            cfg.Model,
		SubmitPath:       submitPath,
		TasksPath:        cfg.TasksPath,
		Client:           cfg.Client,
		MaxResponseBytes: cfg.MaxResponseBytes,
		JobTimeout:       cfg.JobTimeout,
		PollInterval:     cfg.PollInterval,
	})
	if err != nil {
		return nil, err
	}
	journal := cfg.Journal
	if journal == nil && cfg.Store != nil {
		journal = NewLayerFSVideoJobJournal(cfg.Store.Root())
	}
	return &TaskJobVideoProvider{
		job:        client,
		model:      strings.TrimSpace(cfg.Model),
		submitPath: submitPath,
		journal:    journal,
		store:      cfg.Store,
	}, nil
}

var _ VideoProvider = (*TaskJobVideoProvider)(nil)

// Name reports the wire family, for diagnostics.
func (p *TaskJobVideoProvider) Name() string { return "task-job" }

// GenerateVideo implements VideoProvider with the durable replay contract:
// validate -> reserve -> submit once -> journal the task id -> poll to
// terminal. Validation deliberately precedes Reserve: a malformed input must
// not leave a journal record behind or burn a billable task.
func (p *TaskJobVideoProvider) GenerateVideo(ctx context.Context, req VideoRequest) (batch VideoBatch, err error) {
	if p == nil || p.job == nil {
		return VideoBatch{}, configError(FamilyVideo, "generate", "task-job video wire is not configured")
	}
	model := firstNonEmpty(req.Model, p.model)
	payload := taskJobVideoRequest{
		Model:       model,
		Prompt:      strings.TrimSpace(req.Prompt),
		Duration:    req.DurationSeconds,
		AspectRatio: strings.TrimSpace(req.AspectRatio),
		Resolution:  strings.TrimSpace(req.Resolution),
	}
	inputs := taskJobVideoInputs(req)
	writeBody := func(w io.Writer) error {
		return writeTaskJobVideoRequest(w, payload, inputs, p.store)
	}
	// Same pre-send accounting as the image task wire: the estimate is
	// available for a 413 and for the success details, and reads no image bytes.
	facts := requestFactsFor(inputs, writeBody)
	defer func() {
		if err != nil {
			err = attachRequestFacts(err, facts)
			return
		}
		batch.BodyBytes = facts.BodyBytesEstimate
	}()
	if err := checkTaskJobInputs(FamilyVideo, inputs, p.store); err != nil {
		// Fail before the reservation and before the submit: a body that cannot
		// be serialized must not create a journal record or a billable task with
		// a truncated request.
		return VideoBatch{}, err
	}
	callID, ok := ToolCallIDFromContext(ctx)
	if !ok {
		return VideoBatch{}, configError(FamilyVideo, "generate",
			"video generation requires a stable tool call id for crash replay protection")
	}
	session, ok := artifactSession(ctx)
	if !ok {
		return VideoBatch{}, configError(FamilyVideo, "generate",
			"video generation requires a session for crash replay protection")
	}
	if p.journal == nil {
		return VideoBatch{}, configError(FamilyVideo, "generate",
			"video task journal is not configured; refusing to create a billable task without crash replay protection")
	}
	key, err := videoJobJournalKey(session, callID)
	if err != nil {
		return VideoBatch{}, err
	}
	fingerprint := taskJobFingerprint(p.job.wire.baseURL, model, p.submitPath)
	jobCtx, cancel := context.WithTimeout(ctx, p.job.jobTimeout)
	defer cancel()
	// Publish this submit's window before reserving, so the reservation itself
	// can carry a lease a concurrent replay can observe.
	jobCtx = withMediaJobSubmitBudget(jobCtx, p.job.reserveWaitBudget())

	journal := p.journal
	record, claimed, journalErr := journal.Reserve(jobCtx, key, fingerprint)
	if journalErr != nil {
		if jobCtx.Err() != nil {
			return VideoBatch{}, p.job.contextFailure(jobCtx, jobCtx.Err(), FamilyVideo, "journal", "")
		}
		return VideoBatch{}, nonRetryableTaskJobError(FamilyVideo, "journal", p.job.wire.apiKey, journalErr)
	}
	if !claimed {
		if strings.TrimSpace(record.JobID) == "" {
			return VideoBatch{}, configError(FamilyVideo, "journal",
				"a previous video task submit has an unknown outcome (no task id); refusing to POST again; manual confirmation required")
		}
		if record.Fingerprint != fingerprint {
			return VideoBatch{}, &Error{
				Family: FamilyVideo, Op: "journal", Kind: KindConfig, Retryable: false,
				Message: "the journaled video task belongs to a different provider/model; refusing to poll or submit",
			}
		}
		return p.finish(jobCtx, req, record.JobID)
	}

	endSubmit := beginMediaJobSubmit(journal, key, p.job.reserveWaitBudget())
	defer endSubmit()
	taskID, err := p.job.SubmitOnce(jobCtx, TaskJobSubmit{
		Family:    FamilyVideo,
		WriteBody: writeBody,
	})
	if err != nil {
		if jobCtx.Err() != nil {
			return VideoBatch{}, p.job.contextFailure(jobCtx, jobCtx.Err(), FamilyVideo, "submit", "")
		}
		return VideoBatch{}, nonRetryableTaskJobError(FamilyVideo, "submit", p.job.wire.apiKey, err)
	}
	if err := journal.Put(context.WithoutCancel(jobCtx), key, VideoJobRecord{
		JobID:       taskID,
		Fingerprint: fingerprint,
	}); err != nil {
		// The task exists and may be billed; continue only if a replay can
		// recognize the task id.
		return VideoBatch{}, &Error{
			Family: FamilyVideo, Op: "journal", Kind: KindArtifact, TaskID: taskID,
			Retryable: false,
			Message: fmt.Sprintf(
				"video task %s was created but its replay journal could not be written; refusing to continue", taskID),
			Err: err,
		}
	}
	return p.finish(jobCtx, req, taskID)
}

// finish polls one existing task and maps the completed result URL to the
// video batch. It is shared by the submit and replay paths.
func (p *TaskJobVideoProvider) finish(ctx context.Context, req VideoRequest, taskID string) (VideoBatch, error) {
	result, err := p.job.PollTask(ctx, FamilyVideo, taskID)
	if err != nil {
		return VideoBatch{}, nonRetryableTaskJobError(FamilyVideo, "poll", p.job.wire.apiKey, err)
	}
	if strings.TrimSpace(result.AssetURL) == "" {
		return VideoBatch{}, &Error{
			Family: FamilyVideo, Op: "poll", Kind: KindUpstream, TaskID: taskID,
			Message: "the task completed without a video URL",
		}
	}
	return VideoBatch{
		Model:  firstNonEmpty(result.Model, p.model),
		Assets: []ProviderAsset{{URL: result.AssetURL}},
		Usage:  result.Usage,
		TaskID: taskID,
	}, nil
}

type taskJobVideoRequest struct {
	Model       string
	Prompt      string
	Duration    int
	AspectRatio string
	Resolution  string
}

// writeTaskJobVideoRequest serializes the video task body. The provider
// documents model/prompt/duration/aspect_ratio/resolution/image_urls; seed and
// native-audio are not part of its surface and are not sent (the tool accepts
// them because providers may ignore unsupported options).
func writeTaskJobVideoRequest(w io.Writer, payload taskJobVideoRequest, inputs []MediaInput, store *layerfs.Store) error {
	object := newJSONObject(w)
	if payload.Model != "" {
		if err := object.stringField("model", payload.Model); err != nil {
			return err
		}
	}
	if err := object.stringField("prompt", payload.Prompt); err != nil {
		return err
	}
	if err := object.optionalInt("duration", payload.Duration); err != nil {
		return err
	}
	if err := object.optionalString("aspect_ratio", payload.AspectRatio); err != nil {
		return err
	}
	if err := object.optionalString("resolution", payload.Resolution); err != nil {
		return err
	}
	if len(inputs) > 0 {
		if err := object.rawField("image_urls", func(value io.Writer) error {
			return writeMediaInputsArray(value, inputs, store)
		}); err != nil {
			return err
		}
	}
	return object.close()
}

// taskJobVideoInputs merges the image-to-video source and references into
// image_urls (the provider's documented reference field, up to 9 entries).
func taskJobVideoInputs(req VideoRequest) []MediaInput {
	primary := effectiveMediaInput(req.ImageInput, req.ImageURL)
	references := effectiveMediaInputs(req.ReferenceImageInputs, req.ReferenceImageURLs)
	if primary.IsZero() {
		return references
	}
	inputs := make([]MediaInput, 0, len(references)+1)
	inputs = append(inputs, primary)
	return append(inputs, references...)
}

// taskJobFingerprint identifies the provider/model/wire a journaled task
// belongs to, so a replay cannot poll another deployment's task.
func taskJobFingerprint(baseURL, model, submitPath string) string {
	value := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "\x00" +
		strings.TrimSpace(model) + "\x00" + strings.TrimSpace(submitPath)
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
