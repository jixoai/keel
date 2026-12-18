package mediaadapter

// OpenAI videos asynchronous job wire (issue jixoai/keel#133, PR3).
//
// A video call is a job, not a response: POST /videos creates it, GET
// /videos/{id} reports its status, and GET /videos/{id}/content downloads the
// finished bytes. The wire deliberately does not retry the create call. A
// create whose response is lost may already have billed a job; retrying it
// would bill a second one. Polling and content downloads are idempotent GETs
// and may be repeated until the total job deadline.
//
// The shape follows the A6API/Magpie OpenAI-videos compatibility surface used
// by this deployment: `seconds` is a string ("5"), the duration/output hint is
// `resolution` (not `size`, which A6API rejects), and an image-to-video input
// travels as input_reference.image_url (a data URL after reference resolution
// or an https URL passed through).
//
// A provider that does not implement the job endpoint answers POST /videos with
// 404/405. In that case only — before any job exists — the provider falls back
// to the legacy synchronous POST /videos/generations wire. Any other create
// failure is surfaced as-is and is not retried.

import (
	"context"
	"encoding/base64"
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

// Defaults for the video job lifecycle. The total deadline bounds create +
// polling + content download; a video model normally needs minutes, not one
// HTTP timeout. The poll interval is deliberately modest: A6API/Magpie does not
// require sub-second polling and each poll is a billed-free GET.
const (
	defaultVideoJobTimeout      = 10 * time.Minute
	defaultVideoJobPollInterval = 2 * time.Second
	defaultVideoJobPath         = "/videos"
	videoContentMaxAttempts     = 3
)

// OpenAIVideoConfig configures one OpenAI-videos job endpoint.
type OpenAIVideoConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	// Path defaults to /videos. Poll and content paths are derived from it.
	Path string
	// Client and MaxResponseBytes are optional overrides.
	Client           *http.Client
	MaxResponseBytes int64
	// MaxAssetBytes bounds one downloaded video. Zero uses DefaultAssetBytes.
	MaxAssetBytes int64
	// Fetcher downloads a content URL when the provider answers with a redirect
	// or a JSON envelope instead of bytes. It never receives the provider
	// credential.
	Fetcher AssetFetcher
	// JobTimeout bounds the whole job (create + polling + download). Zero uses
	// 10 minutes.
	JobTimeout time.Duration
	// PollInterval is the delay between status polls. Zero uses 2 seconds.
	PollInterval time.Duration
	// Store is the layerfs object store used to stream image inputs. Nil is
	// legal for a text-to-video call; a layerfs reference then fails closed.
	Store *layerfs.Store
	// Journal is the durable tool-call -> job-id journal. Zero derives a
	// layerfs journal from Store; nil with no Store makes GenerateVideo fail
	// closed (a billable job needs crash-replay protection).
	Journal VideoJobJournal
}

// OpenAIVideoProvider implements VideoProvider over the OpenAI videos job
// protocol.
type OpenAIVideoProvider struct {
	wire         *wireClient
	model        string
	path         string
	jobTimeout   time.Duration
	pollInterval time.Duration
	maxAsset     int64
	fetcher      AssetFetcher
	fallback     *HTTPVideoProvider
	store        *layerfs.Store
	journal      VideoJobJournal

	// now/sleep are same-package test seams for the job deadline and the poll
	// cadence; nil uses time.Now and sleepContext. The explicit deadline check
	// in poll makes "the deadline was reached" a clock fact (the task-job wire
	// got the same seam in #280), so a test can advance the clock instead of
	// betting the create path finishes inside a wall-clock budget.
	now   func() time.Time
	sleep func(context.Context, time.Duration) error
}

var _ VideoProvider = (*OpenAIVideoProvider)(nil)

// NewOpenAIVideoProvider validates and builds one job wire client. The legacy
// synchronous provider is built as the fallback for a provider without the job
// endpoint; it shares the same transport.
func NewOpenAIVideoProvider(cfg OpenAIVideoConfig) (*OpenAIVideoProvider, error) {
	wire, err := newWireClient(cfg.BaseURL, cfg.APIKey, cfg.Client, cfg.MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	path := strings.TrimSpace(cfg.Path)
	if path == "" {
		path = defaultVideoJobPath
	}
	jobTimeout := cfg.JobTimeout
	if jobTimeout <= 0 {
		jobTimeout = defaultVideoJobTimeout
	}
	pollInterval := cfg.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultVideoJobPollInterval
	}
	maxAsset := cfg.MaxAssetBytes
	if maxAsset <= 0 {
		maxAsset = DefaultAssetBytes
	}
	fetcher := cfg.Fetcher
	if fetcher == nil {
		fetcher = NewHTTPFetcher(cfg.MaxAssetBytes)
	}
	journal := cfg.Journal
	if journal == nil && cfg.Store != nil {
		journal = NewLayerFSVideoJobJournal(cfg.Store.Root())
	}
	provider := &OpenAIVideoProvider{
		wire:         wire,
		model:        strings.TrimSpace(cfg.Model),
		path:         path,
		jobTimeout:   jobTimeout,
		pollInterval: pollInterval,
		maxAsset:     maxAsset,
		fetcher:      fetcher,
		store:        cfg.Store,
		journal:      journal,
	}
	// The fallback is a compatibility path, not a retry: it is used only when
	// the job endpoint itself is absent (404/405), i.e. before a job exists.
	if fallback, err := NewHTTPVideoProvider(HTTPVideoConfig{
		BaseURL:          cfg.BaseURL,
		APIKey:           cfg.APIKey,
		Model:            cfg.Model,
		Client:           cfg.Client,
		MaxResponseBytes: cfg.MaxResponseBytes,
		Store:            cfg.Store,
	}); err == nil {
		provider.fallback = fallback
	}
	return provider, nil
}

// Name reports the wire family, for diagnostics.
func (p *OpenAIVideoProvider) Name() string { return "openai-videos" }

func (p *OpenAIVideoProvider) nowTime() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

// sleepJob waits one poll interval through the test seam.
func (p *OpenAIVideoProvider) sleepJob(ctx context.Context, delay time.Duration) error {
	if p.sleep != nil {
		return p.sleep(ctx, delay)
	}
	return sleepContext(ctx, delay)
}

type openAIVideoCreateRequest struct {
	Model      string
	Prompt     string
	Seconds    string
	Resolution string
	Input      MediaInput
}

type openAIVideoJobError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type openAIVideoJobUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	PromptTokens int `json:"prompt_tokens"`
}

type openAIVideoJob struct {
	ID          string               `json:"id"`
	Object      string               `json:"object"`
	Status      string               `json:"status"`
	Progress    int                  `json:"progress"`
	Model       string               `json:"model"`
	Seconds     string               `json:"seconds"`
	Size        string               `json:"size"`
	Duration    int64                `json:"duration_ms"`
	Width       int                  `json:"width"`
	Height      int                  `json:"height"`
	CreatedAt   int64                `json:"created_at"`
	CompletedAt int64                `json:"completed_at"`
	ExpiresAt   int64                `json:"expires_at"`
	Error       *openAIVideoJobError `json:"error"`
	Usage       openAIVideoJobUsage  `json:"usage"`
	// Data tolerates a gateway that wraps the object in {"data": {...}}.
	Data *openAIVideoJob `json:"data"`
}

// GenerateVideo implements VideoProvider: create, poll, download.
//
// Crash replay: the runner may replay an uncommitted tool call. The durable
// tool call id + session key is looked up before create; a hit resumes the
// journaled job and never POSTs again. After a create, the job id is written to
// the journal before polling. The Idempotency-Key header is a second defense;
// it is not the primary one because not every gateway honors it.
func (p *OpenAIVideoProvider) GenerateVideo(ctx context.Context, req VideoRequest) (batch VideoBatch, err error) {
	if p == nil || p.wire == nil {
		return VideoBatch{}, configError(FamilyVideo, "generate", "video job wire is not configured")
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
	key, err := videoJobJournalKey(session, callID)
	if err != nil {
		return VideoBatch{}, err
	}
	if p.journal == nil {
		return VideoBatch{}, configError(FamilyVideo, "generate",
			"video job journal is not configured; refusing to create a billable job without crash replay protection")
	}
	payload, err := p.createPayload(req)
	if err != nil {
		return VideoBatch{}, err
	}
	inputs := mediaInputList(payload.Input, nil)
	writeBody := func(w io.Writer) error {
		return writeOpenAIVideoCreate(w, payload, p.store)
	}
	facts := requestFactsFor(inputs, writeBody)
	defer func() {
		if err != nil {
			err = attachRequestFacts(err, facts)
			return
		}
		if batch.BodyBytes == 0 {
			batch.BodyBytes = facts.BodyBytesEstimate
		}
	}()
	fingerprint := videoJobFingerprint(p.wire.baseURL, payload.Model)
	jobCtx, cancel := context.WithTimeout(ctx, p.jobTimeout)
	defer cancel()
	// Publish this create's window before reserving, so the reservation itself
	// can carry a lease a concurrent replay can observe.
	jobCtx = withMediaJobSubmitBudget(jobCtx, mediaJobReserveBudget(p.wire.client, p.jobTimeout))

	record, claimed, journalErr := p.journal.Reserve(jobCtx, key, fingerprint)
	if journalErr != nil {
		if jobCtx.Err() != nil {
			return VideoBatch{}, p.contextFailure(jobCtx, jobCtx.Err(), "journal")
		}
		return VideoBatch{}, nonRetryableVideoError("journal", journalErr)
	}
	if !claimed {
		if strings.TrimSpace(record.JobID) == "" {
			return VideoBatch{}, configError(FamilyVideo, "journal",
				"a previous video job create has an unknown outcome (no job id); refusing to POST again; manual confirmation required")
		}
		if record.Fingerprint != fingerprint {
			return VideoBatch{}, &Error{
				Family: FamilyVideo, Op: "journal", Kind: KindConfig, Retryable: false,
				Message: "the journaled video job belongs to a different provider/model; refusing to poll or create",
			}
		}
		return p.finishJob(jobCtx, openAIVideoJob{ID: record.JobID}, req, payload.Model)
	}

	body := streamJSONBody(writeBody)
	defer func() { _ = body.Close() }()
	endSubmit := beginMediaJobSubmit(p.journal, key, mediaJobReserveBudget(p.wire.client, p.jobTimeout))
	defer endSubmit()
	headers := map[string]string{"Idempotency-Key": videoJobIdempotencyKey(key)}
	raw, status, createErr := p.wire.postStream(jobCtx, FamilyVideo, "create", p.path, body, headers)
	if createErr != nil {
		// Only a missing job endpoint is a compatibility fact. A 400/5xx/timeout
		// may have created (and billed) a job; falling back or retrying there
		// could produce a second charge.
		if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
			if p.fallback != nil {
				// The reservation stays "creating": a replay must fail closed
				// instead of running a second synchronous generation.
				batch, fallbackErr := p.fallback.GenerateVideo(jobCtx, req)
				if fallbackErr != nil {
					if jobCtx.Err() != nil {
						return VideoBatch{}, p.contextFailure(jobCtx, jobCtx.Err(), "create")
					}
					return VideoBatch{}, nonRetryableVideoError("create", fallbackErr)
				}
				return batch, nil
			}
		}
		if jobCtx.Err() != nil {
			return VideoBatch{}, p.contextFailure(jobCtx, jobCtx.Err(), "create")
		}
		return VideoBatch{}, nonRetryableVideoError("create", createErr)
	}
	job, err := parseVideoJob(raw, "create")
	if err != nil {
		return VideoBatch{}, err
	}
	if err := p.journal.Put(context.WithoutCancel(jobCtx), key, VideoJobRecord{JobID: job.ID, Fingerprint: fingerprint}); err != nil {
		// The job exists and may be billed. Do not continue with a state that a
		// replay cannot recognize: a retry would create a second job.
		return VideoBatch{}, &Error{
			Family: FamilyVideo, Op: "journal", Kind: KindArtifact, Retryable: false,
			Message: fmt.Sprintf("video job %s was created but its replay journal could not be written; refusing to continue", job.ID),
			Err:     err,
		}
	}
	return p.finishJob(jobCtx, job, req, payload.Model)
}

// finishJob polls and downloads one job. It is shared by the create and replay
// paths so a replay cannot diverge from the original lifecycle.
func (p *OpenAIVideoProvider) finishJob(ctx context.Context, job openAIVideoJob, req VideoRequest, fallbackModel string) (VideoBatch, error) {
	var err error
	if !job.terminal() {
		job, err = p.poll(ctx, job)
		if err != nil {
			return VideoBatch{}, err
		}
	}
	switch job.normalizedStatus() {
	case "completed", "succeeded", "success":
		// continue to content
	case "failed":
		return VideoBatch{}, p.jobFailure(job, "failed", KindUpstream)
	case "cancelled", "canceled":
		return VideoBatch{}, p.jobFailure(job, "cancelled", KindCancelled)
	default:
		return VideoBatch{}, &Error{
			Family:  FamilyVideo,
			Op:      "poll",
			Kind:    KindUpstream,
			Message: fmt.Sprintf("video job reached unexpected terminal status %q", job.Status),
		}
	}

	asset, err := p.downloadContent(ctx, job)
	if err != nil {
		return VideoBatch{}, err
	}
	duration, width, height := job.facts()
	if duration <= 0 && req.DurationSeconds > 0 {
		// The provider did not report a length; the request's value is the only
		// fact available and is what the caller asked for.
		duration = time.Duration(req.DurationSeconds) * time.Second
	}
	asset.DurationMillis = duration.Milliseconds()
	asset.Width = width
	asset.Height = height
	return VideoBatch{
		Model:  firstNonEmpty(job.Model, fallbackModel),
		Assets: []ProviderAsset{asset},
		Usage: Usage{
			InputTokens:  firstPositive(job.Usage.InputTokens, job.Usage.PromptTokens),
			OutputTokens: job.Usage.OutputTokens,
		},
		TaskID: job.ID,
	}, nil
}

func (p *OpenAIVideoProvider) createPayload(req VideoRequest) (openAIVideoCreateRequest, error) {
	payload := openAIVideoCreateRequest{
		Model:      firstNonEmpty(req.Model, p.model),
		Prompt:     strings.TrimSpace(req.Prompt),
		Resolution: strings.TrimSpace(req.Resolution),
	}
	if req.DurationSeconds > 0 {
		payload.Seconds = strconv.Itoa(req.DurationSeconds)
	}
	primary := effectiveMediaInput(req.ImageInput, req.ImageURL)
	references := effectiveMediaInputs(req.ReferenceImageInputs, req.ReferenceImageURLs)
	if !primary.IsZero() && len(references) > 0 {
		return openAIVideoCreateRequest{}, requestError(FamilyVideo, "generate",
			"the openai-videos wire accepts one input reference", []FieldError{{
				Field:   "reference_image_urls",
				Message: "at most one image_to_video input (image_url wins over the reference list)",
			}})
	}
	if len(references) > 1 {
		return openAIVideoCreateRequest{}, requestError(FamilyVideo, "generate",
			"the openai-videos wire accepts one input reference", []FieldError{{
				Field:   "reference_image_urls",
				Message: "at most one image_to_video input",
			}})
	}
	if !primary.IsZero() {
		payload.Input = primary
	} else if len(references) == 1 {
		payload.Input = references[0]
	}
	return payload, nil
}

// writeOpenAIVideoCreate serializes one create request while streaming a
// layerfs image through base64.NewEncoder. No image bytes or base64 string are
// materialized here.
func writeOpenAIVideoCreate(w io.Writer, payload openAIVideoCreateRequest, store *layerfs.Store) error {
	object := newJSONObject(w)
	if payload.Model != "" {
		if err := object.stringField("model", payload.Model); err != nil {
			return err
		}
	}
	if err := object.stringField("prompt", payload.Prompt); err != nil {
		return err
	}
	if err := object.optionalString("seconds", payload.Seconds); err != nil {
		return err
	}
	if err := object.optionalString("resolution", payload.Resolution); err != nil {
		return err
	}
	if !payload.Input.IsZero() {
		if err := object.rawField("input_reference", func(inner io.Writer) error {
			reference := newJSONObject(inner)
			if err := reference.rawField("image_url", func(value io.Writer) error {
				return writeMediaInputJSON(value, payload.Input, store)
			}); err != nil {
				return err
			}
			return reference.close()
		}); err != nil {
			return err
		}
	}
	return object.close()
}

func parseVideoJob(raw []byte, op string) (openAIVideoJob, error) {
	var job openAIVideoJob
	if err := json.Unmarshal(raw, &job); err != nil {
		return openAIVideoJob{}, &Error{
			Family: FamilyVideo, Op: op, Kind: KindUpstream,
			Message: "provider returned an invalid video job document", Err: err,
		}
	}
	if strings.TrimSpace(job.ID) == "" && job.Data != nil {
		job = *job.Data
	}
	job.Status = job.normalizedStatus()
	if strings.TrimSpace(job.ID) == "" {
		return openAIVideoJob{}, &Error{
			Family: FamilyVideo, Op: op, Kind: KindUpstream,
			Message: "provider returned a video job without an id",
		}
	}
	return job, nil
}

func (j openAIVideoJob) normalizedStatus() string {
	return strings.ToLower(strings.TrimSpace(j.Status))
}

func (j openAIVideoJob) terminal() bool {
	switch j.normalizedStatus() {
	case "completed", "succeeded", "success", "failed", "cancelled", "canceled":
		return true
	default:
		return false
	}
}

// facts fills the artifact metadata from the job when the provider reports it.
func (j openAIVideoJob) facts() (time.Duration, int, int) {
	var duration time.Duration
	if j.Duration > 0 {
		duration = time.Duration(j.Duration) * time.Millisecond
	} else if seconds, err := strconv.Atoi(strings.TrimSpace(j.Seconds)); err == nil && seconds > 0 {
		duration = time.Duration(seconds) * time.Second
	}
	width, height := j.Width, j.Height
	if (width == 0 || height == 0) && strings.TrimSpace(j.Size) != "" {
		if parsedWidth, parsedHeight, ok := parseVideoSize(j.Size); ok {
			width, height = parsedWidth, parsedHeight
		}
	}
	return duration, width, height
}

func parseVideoSize(size string) (int, int, bool) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(size)), "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	width, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || width <= 0 {
		return 0, 0, false
	}
	height, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || height <= 0 {
		return 0, 0, false
	}
	return width, height, true
}

// poll follows the job until it reaches a terminal status or the total deadline
// expires. Poll GETs are idempotent; transient transport/5xx/429 failures are
// retried at the poll cadence and never re-create the job.
func (p *OpenAIVideoProvider) poll(ctx context.Context, job openAIVideoJob) (openAIVideoJob, error) {
	for !job.terminal() {
		// The context deadline bounds in-flight requests; this explicit clock
		// comparison makes "the deadline was reached" a fact the loop acts on,
		// so tests can advance p.now instead of betting the create path
		// finishes inside a wall-clock budget (#280's task-job pattern).
		if deadline, ok := ctx.Deadline(); ok && !p.nowTime().Before(deadline) {
			return openAIVideoJob{}, p.contextFailure(ctx, context.DeadlineExceeded, "poll")
		}
		if err := p.sleepJob(ctx, p.pollInterval); err != nil {
			return openAIVideoJob{}, p.contextFailure(ctx, err, "poll")
		}
		raw, status, err := p.wire.getJSON(ctx, FamilyVideo, "poll", p.jobPath(job.ID))
		if err != nil {
			if transientJobFailure(status, err) && ctx.Err() == nil {
				continue
			}
			if ctx.Err() != nil {
				return openAIVideoJob{}, p.contextFailure(ctx, ctx.Err(), "poll")
			}
			return openAIVideoJob{}, nonRetryableVideoError("poll", err)
		}
		next, err := parseVideoJob(raw, "poll")
		if err != nil {
			return openAIVideoJob{}, err
		}
		if next.normalizedStatus() == "" {
			next.Status = job.Status
		}
		job = next
	}
	return job, nil
}

// downloadContent fetches GET /videos/{id}/content. The job already exists, so
// retrying this idempotent request cannot duplicate the charge. Redirects are
// followed through the uncredentialed AssetFetcher: a signed storage URL must
// never receive the provider bearer token.
func (p *OpenAIVideoProvider) downloadContent(ctx context.Context, job openAIVideoJob) (ProviderAsset, error) {
	path := p.jobPath(job.ID) + "/content"
	var lastErr error
	for attempt := 1; attempt <= videoContentMaxAttempts; attempt++ {
		asset, status, err := p.fetchContentOnce(ctx, path)
		if err == nil {
			return asset, nil
		}
		lastErr = err
		if !transientJobFailure(status, err) || attempt == videoContentMaxAttempts {
			break
		}
		if err := p.sleepJob(ctx, p.pollInterval); err != nil {
			return ProviderAsset{}, p.contextFailure(ctx, err, "content")
		}
	}
	if ctx.Err() != nil {
		return ProviderAsset{}, p.contextFailure(ctx, ctx.Err(), "content")
	}
	return ProviderAsset{}, nonRetryableVideoError("content", lastErr)
}

func (p *OpenAIVideoProvider) fetchContentOnce(ctx context.Context, path string) (ProviderAsset, int, error) {
	endpoint, err := p.wire.endpoint(path)
	if err != nil {
		return ProviderAsset{}, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ProviderAsset{}, 0, configError(FamilyVideo, "content", "content request could not be built")
	}
	req.Header.Set("Accept", "video/mp4, application/octet-stream, application/json")
	if p.wire.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.wire.apiKey)
	}
	resp, err := p.wire.client.Do(req)
	if err != nil {
		return ProviderAsset{}, 0, providerError(FamilyVideo, "content", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		location := strings.TrimSpace(resp.Header.Get("Location"))
		if location == "" {
			return ProviderAsset{}, resp.StatusCode, &Error{
				Family: FamilyVideo, Op: "content", Kind: KindUpstream, Status: resp.StatusCode,
				Message: "provider redirected the video content without a Location header",
			}
		}
		base, err := url.Parse(endpoint)
		if err != nil {
			return ProviderAsset{}, resp.StatusCode, configError(FamilyVideo, "content", "content endpoint is not a URL")
		}
		target, err := base.Parse(location)
		if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
			return ProviderAsset{}, resp.StatusCode, &Error{
				Family: FamilyVideo, Op: "content", Kind: KindUpstream, Status: resp.StatusCode,
				Message: "provider redirected the video content to an unsupported URL",
			}
		}
		if p.fetcher == nil {
			return ProviderAsset{}, resp.StatusCode, configError(FamilyVideo, "content", "no asset fetcher is configured for the video redirect")
		}
		fetched, err := p.fetcher.Fetch(ctx, target.String())
		if err != nil {
			return ProviderAsset{}, 0, providerError(FamilyVideo, "content", err)
		}
		if err := checkAssetSize(FamilyVideo, len(fetched.Data), p.maxAsset); err != nil {
			return ProviderAsset{}, resp.StatusCode, err
		}
		return ProviderAsset{Data: fetched.Data, Mime: videoContentMime(fetched.Mime)}, resp.StatusCode, nil
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, p.wire.maxResponse))
		if readErr != nil {
			return ProviderAsset{}, resp.StatusCode, providerError(FamilyVideo, "content", readErr)
		}
		return ProviderAsset{}, resp.StatusCode, nonRetryableVideoError("content",
			upstreamError(FamilyVideo, "content", resp.StatusCode, upstreamMessage(raw), p.wire.apiKey))
	}

	contentType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if strings.EqualFold(contentType, "application/json") {
		return p.contentFromJSON(resp, path)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, p.maxAsset+1))
	if err != nil {
		return ProviderAsset{}, resp.StatusCode, providerError(FamilyVideo, "content", err)
	}
	if int64(len(data)) > p.maxAsset {
		return ProviderAsset{}, resp.StatusCode, &Error{
			Family: FamilyVideo, Op: "content", Kind: KindUpstream, Status: resp.StatusCode,
			Message: fmt.Sprintf("video content exceeds the %d-byte limit", p.maxAsset),
		}
	}
	if len(data) == 0 {
		return ProviderAsset{}, resp.StatusCode, &Error{
			Family: FamilyVideo, Op: "content", Kind: KindUpstream, Status: resp.StatusCode,
			Message: "provider returned an empty video content body",
		}
	}
	return ProviderAsset{Data: data, Mime: videoContentMime(contentType)}, resp.StatusCode, nil
}

type videoContentEnvelope struct {
	URL     string          `json:"url"`
	B64JSON string          `json:"b64_json"`
	Data    json.RawMessage `json:"data"`
}

func (p *OpenAIVideoProvider) contentFromJSON(resp *http.Response, path string) (ProviderAsset, int, error) {
	// A base64 envelope is ~4/3 the asset size, so the JSON reader must allow
	// more than the generic status-document limit; otherwise a valid 32MiB
	// video would be truncated before it could be decoded.
	limit := p.maxAsset*4/3 + 64<<10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return ProviderAsset{}, resp.StatusCode, providerError(FamilyVideo, "content", err)
	}
	if int64(len(raw)) > limit {
		return ProviderAsset{}, resp.StatusCode, &Error{
			Family: FamilyVideo, Op: "content", Kind: KindUpstream, Status: resp.StatusCode,
			Message: fmt.Sprintf("video content document exceeds the %d-byte limit", limit),
		}
	}
	var envelope videoContentEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return ProviderAsset{}, resp.StatusCode, &Error{
			Family: FamilyVideo, Op: "content", Kind: KindUpstream, Status: resp.StatusCode,
			Message: "provider returned an invalid video content document", Err: err,
		}
	}
	if strings.TrimSpace(envelope.URL) != "" {
		if p.fetcher == nil {
			return ProviderAsset{}, resp.StatusCode, configError(FamilyVideo, "content", "no asset fetcher is configured for the video URL")
		}
		fetched, err := p.fetcher.Fetch(resp.Request.Context(), envelope.URL)
		if err != nil {
			return ProviderAsset{}, 0, providerError(FamilyVideo, "content", err)
		}
		if err := checkAssetSize(FamilyVideo, len(fetched.Data), p.maxAsset); err != nil {
			return ProviderAsset{}, resp.StatusCode, err
		}
		return ProviderAsset{Data: fetched.Data, Mime: videoContentMime(fetched.Mime)}, resp.StatusCode, nil
	}
	encoded := strings.TrimSpace(envelope.B64JSON)
	if encoded == "" {
		encoded = rawDataString(envelope.Data)
	}
	if encoded == "" {
		return ProviderAsset{}, resp.StatusCode, &Error{
			Family: FamilyVideo, Op: "content", Kind: KindUpstream, Status: resp.StatusCode,
			Message: fmt.Sprintf("provider returned a JSON content document without bytes (path %s)", path),
		}
	}
	if int64(len(encoded)) > p.maxAsset*4/3+4 {
		return ProviderAsset{}, resp.StatusCode, &Error{
			Family: FamilyVideo, Op: "content", Kind: KindUpstream, Status: resp.StatusCode,
			Message: fmt.Sprintf("video content exceeds the %d-byte limit", p.maxAsset),
		}
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return ProviderAsset{}, resp.StatusCode, &Error{
			Family: FamilyVideo, Op: "content", Kind: KindUpstream, Status: resp.StatusCode,
			Message: "provider returned invalid base64 video content", Err: err,
		}
	}
	if err := checkAssetSize(FamilyVideo, len(data), p.maxAsset); err != nil {
		return ProviderAsset{}, resp.StatusCode, err
	}
	return ProviderAsset{Data: data, Mime: "video/mp4"}, resp.StatusCode, nil
}

// rawDataString accepts either a JSON string (base64) or an object with a
// url/b64_json member in the envelope's data field.
func rawDataString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	var object struct {
		B64JSON string `json:"b64_json"`
	}
	if json.Unmarshal(raw, &object) == nil {
		return strings.TrimSpace(object.B64JSON)
	}
	return ""
}

func (p *OpenAIVideoProvider) jobPath(id string) string {
	return p.path + "/" + url.PathEscape(strings.TrimSpace(id))
}

// jobFailure renders a terminal failed/cancelled job as a stable, sanitized
// error. It is not retryable: retrying would create a second job.
func (p *OpenAIVideoProvider) jobFailure(job openAIVideoJob, status string, kind ErrorKind) *Error {
	message := "video job " + status
	if job.Error != nil {
		// The provider controls both fields. An upstream may echo a credential
		// in either; sanitize both and bound them before they reach a log, an
		// event or the model context.
		code := ""
		if strings.TrimSpace(job.Error.Code) != "" {
			code = sanitize(job.Error.Code, p.wire.apiKey)
		}
		detail := sanitize(job.Error.Message, p.wire.apiKey)
		switch {
		case code != "" && detail != "":
			message += ": " + code + ": " + detail
		case code != "":
			message += ": " + code
		case detail != "":
			message += ": " + detail
		}
	}
	return &Error{
		Family: FamilyVideo, Op: "poll", Kind: kind, Retryable: false,
		Message: message,
	}
}

// contextFailure classifies a deadline/cancellation during the job. A timeout
// never triggers a retry: the provider may still bill the started job.
func (p *OpenAIVideoProvider) contextFailure(ctx context.Context, err error, op string) *Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return &Error{
			Family: FamilyVideo, Op: op, Kind: KindTimeout, Retryable: false,
			Message: fmt.Sprintf("video job did not finish within %s; it was not retried (the provider may still bill it)", p.jobTimeout),
			Err:     err,
		}
	}
	return &Error{
		Family: FamilyVideo, Op: op, Kind: KindCancelled, Retryable: false,
		Message: "video job was cancelled before it reached a terminal state; it was not retried",
		Err:     err,
	}
}

// nonRetryableVideoError preserves the typed kind/status but forces retryable
// false. The video job path must never invite an automatic second charge.
func nonRetryableVideoError(op string, err error) error {
	if err == nil {
		return nil
	}
	var typed *Error
	if errors.As(err, &typed) {
		copied := *typed
		copied.Retryable = false
		if copied.Op == "" {
			copied.Op = op
		}
		return &copied
	}
	return &Error{
		Family: FamilyVideo, Op: op, Kind: KindUpstream,
		Message: sanitize(err.Error(), ""), Retryable: false, Err: err,
	}
}

func transientJobStatus(status int) bool {
	return status == 0 || status == http.StatusTooManyRequests || status >= 500
}

// videoContentMime normalizes a content type. A gateway that serves the bytes
// as application/octet-stream still produced a video; the artifact contract
// (and the consumer) expects video/mp4.
func videoContentMime(contentType string) string {
	mime := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch mime {
	case "", "application/octet-stream", "binary/octet-stream":
		return "video/mp4"
	default:
		return mime
	}
}

// transientJobFailure is the retry predicate for idempotent job GETs. A
// configuration/request error has no chance of healing by a retry; transport,
// 429 and 5xx failures do.
func transientJobFailure(status int, err error) bool {
	var typed *Error
	if errors.As(err, &typed) {
		switch typed.Kind {
		case KindConfig, KindRequest:
			return false
		}
	}
	return transientJobStatus(status)
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
