package mediajobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/mediaadapter"
)

const (
	defaultWorkers         = 2
	defaultQueueSize       = 64
	defaultRecoverInterval = 5 * time.Second
	defaultJobTimeout      = 20 * time.Minute
	maxClientJobIDLength   = 256
	maxSessionLength       = 256
	maxPromptLength        = 32768
	maxReferenceImages     = 8
	maxVideoDuration       = 300
)

// Config wires one job service.
type Config struct {
	// Root is the durable journal root. Root/<tenant>/<job>.json.
	Root string
	// Runner executes one job; normally VideoRunner.
	Runner Runner
	// ServingTenant, when set, is the only tenant this process serves. A
	// different X-Tenant-ID is refused at submit, and recovery/claim/worker
	// paths also filter it so a shared journal root can never execute another
	// tenant's job under this tenant's model/credential configuration. Empty
	// accepts every tenant (tests and a multi-tenant embedder that supplies
	// per-tenant runners).
	ServingTenant string
	// SessionExists validates that a caller-supplied session exists in the
	// tenant before a job is persisted. Nil with a non-empty session fails
	// closed: a random UUID must not silently create an orphan layerfs owner.
	SessionExists func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error)
	// ValidateReference validates a caller-supplied sha256: layerfs reference
	// against the job's (tenant, session) owner marker. Nil with a sha256:
	// reference fails closed; https:/data: references are pass-through.
	ValidateReference func(ctx context.Context, tenantID, sessionID uuid.UUID, ref string) error
	// Workers bounds concurrent provider executions. Zero uses 2.
	Workers int
	// QueueSize bounds the in-memory hand-off. A full queue leaves the job
	// queued in the journal; the recovery ticker re-enqueues it. Zero uses 64.
	QueueSize int
	// RecoverInterval is the journal rescan cadence. Zero uses 5s.
	RecoverInterval time.Duration
	// JobTimeout bounds one execution attempt. Zero uses 20 minutes (the
	// provider's own task timeout is 15 minutes).
	JobTimeout time.Duration
	// Logger defaults to slog.Default.
	Logger *slog.Logger
	// Now is a test seam; nil uses time.Now().UTC().
	Now func() time.Time
}

// Service owns the job state machine and the bounded worker pool. It assumes a
// single serving process is the journal's only writer.
type Service struct {
	cfg     Config
	journal *journal
	log     *slog.Logger

	mu       sync.Mutex
	inflight map[string]bool
	queue    chan jobKey
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	started  bool
}

type jobKey struct {
	tenant string
	id     string
}

func (k jobKey) String() string { return k.tenant + "\x00" + k.id }

// New validates the configuration and returns a service. Start begins work.
func New(cfg Config) (*Service, error) {
	journal, err := newJournal(cfg.Root)
	if err != nil {
		return nil, err
	}
	if cfg.Runner == nil {
		return nil, errors.New("media jobs runner is not configured")
	}
	if cfg.Workers <= 0 {
		cfg.Workers = defaultWorkers
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = defaultQueueSize
	}
	if cfg.RecoverInterval <= 0 {
		cfg.RecoverInterval = defaultRecoverInterval
	}
	if cfg.JobTimeout <= 0 {
		cfg.JobTimeout = defaultJobTimeout
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		cfg:      cfg,
		journal:  journal,
		log:      cfg.Logger,
		inflight: make(map[string]bool),
		queue:    make(chan jobKey, cfg.QueueSize),
	}, nil
}

// Root is the resolved journal root (for diagnostics).
func (s *Service) Root() string {
	if s == nil {
		return ""
	}
	return s.journal.root
}

// Start begins the worker pool and the recovery ticker. It is idempotent.
func (s *Service) Start(ctx context.Context) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.wg.Add(1 + s.cfg.Workers)
	startCtx := s.ctx
	s.mu.Unlock()

	s.recover(startCtx)
	for i := 0; i < s.cfg.Workers; i++ {
		go s.worker(startCtx)
	}
	go s.recoverLoop(startCtx)
}

// Close is CloseContext with no deadline (tests and embedders).
func (s *Service) Close() {
	s.CloseContext(context.Background())
}

// CloseContext stops the workers and waits, but never beyond ctx. In-flight
// jobs are left in the running state on purpose: the next process re-enqueues
// them and resumes the provider task instead of resubmitting it.
func (s *Service) CloseContext(ctx context.Context) {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		s.log.Warn("media job workers did not stop within the teardown budget", "err", ctx.Err())
	}
}

// Submit validates and persists a job, then hands it to the bounded worker
// queue. The job is durable before this method returns.
func (s *Service) Submit(ctx context.Context, tenant string, request SubmitRequest) (Job, error) {
	tenant, err := tenantScope(tenant)
	if err != nil {
		return Job{}, err
	}
	if !s.serves(tenant) {
		return Job{}, ErrTenantNotServed
	}
	request.Kind = strings.TrimSpace(request.Kind)
	if request.Kind != KindVideo {
		return Job{}, fmt.Errorf("%w: %q", ErrUnsupportedKind, request.Kind)
	}
	input, err := validateInput(request.Input)
	if err != nil {
		return Job{}, err
	}
	clientJobID := strings.TrimSpace(request.ClientJobID)
	if len(clientJobID) > maxClientJobIDLength {
		return Job{}, fmt.Errorf("%w: clientJobId is longer than %d bytes", ErrInvalidInput, maxClientJobIDLength)
	}
	session := strings.TrimSpace(request.Session)
	if len(session) > maxSessionLength {
		return Job{}, fmt.Errorf("%w: session is longer than %d bytes", ErrInvalidInput, maxSessionLength)
	}
	tenantID, err := uuid.Parse(tenant)
	if err != nil {
		return Job{}, fmt.Errorf("%w: X-Tenant-ID must be a UUID", ErrInvalidInput)
	}
	var sessionID uuid.UUID
	if session != "" {
		// The session is the layerfs retention/readback owner; a non-UUID value
		// would store artifacts the session artifact route can never resolve.
		parsed, err := uuid.Parse(session)
		if err != nil || parsed == uuid.Nil {
			return Job{}, fmt.Errorf("%w: session must be a non-nil UUID", ErrInvalidInput)
		}
		session = parsed.String()
		sessionID = parsed
		if s.cfg.SessionExists == nil {
			// Fail closed: without a tenant/session check a random UUID would
			// silently create an orphan layerfs owner.
			return Job{}, fmt.Errorf("%w: session validation is not configured", ErrInvalidInput)
		}
		exists, err := s.cfg.SessionExists(ctx, tenantID, sessionID)
		if err != nil {
			return Job{}, fmt.Errorf("validate media job session: %w", err)
		}
		if !exists {
			return Job{}, ErrSessionNotFound
		}
	}
	jobID := uuid.NewString()
	if session == "" {
		// The job id is itself a stable UUID, so a caller that did not bind a
		// session still has a coherent layerfs retention owner. Artifacts are
		// readable through the job-scoped artifact route, not a session route.
		session = jobID
		sessionID = uuid.MustParse(jobID)
	}
	if err := s.validateReferences(ctx, tenantID, sessionID, input); err != nil {
		return Job{}, err
	}
	now := s.cfg.Now()
	job := Job{
		ID:          jobID,
		TenantID:    tenant,
		Kind:        KindVideo,
		Status:      StatusQueued,
		Input:       input,
		ClientJobID: clientJobID,
		Session:     session,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	reserved := false
	if clientJobID != "" {
		existingID, claimed, err := s.journal.reserveIdempotency(tenant, clientJobID, jobID)
		if err != nil {
			return Job{}, err
		}
		if !claimed {
			existing, err := s.waitForJob(ctx, tenant, existingID)
			if err != nil {
				return Job{}, err
			}
			return existing, nil
		}
		reserved = true
	}
	if err := s.journal.put(job); err != nil {
		if reserved {
			s.journal.removeIdempotency(tenant, clientJobID)
		}
		return Job{}, err
	}
	s.enqueue(jobKey{tenant: tenant, id: jobID})
	return job, nil
}

// Get returns one tenant's job.
func (s *Service) Get(_ context.Context, tenant, jobID string) (Job, error) {
	tenant, err := tenantScope(tenant)
	if err != nil {
		return Job{}, err
	}
	if !s.serves(tenant) {
		// Do not reveal that another tenant's job exists.
		return Job{}, ErrNotFound
	}
	jobID, err = jobScope(jobID)
	if err != nil {
		return Job{}, err
	}
	return s.journal.get(tenant, jobID)
}

// Cancel moves a queued job to cancelled. A running job is refused because the
// provider has no cancel API; pretending to cancel it would leave a billable
// task running under a terminal local state.
func (s *Service) Cancel(ctx context.Context, tenant, jobID string) (Job, error) {
	tenant, err := tenantScope(tenant)
	if err != nil {
		return Job{}, err
	}
	if !s.serves(tenant) {
		return Job{}, ErrNotFound
	}
	jobID, err = jobScope(jobID)
	if err != nil {
		return Job{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	job, err := s.journal.get(tenant, jobID)
	if err != nil {
		return Job{}, err
	}
	switch job.Status {
	case StatusCancelled:
		return job, nil
	case StatusQueued:
		job.Status = StatusCancelled
		job.UpdatedAt = s.cfg.Now()
		if err := s.journal.put(job); err != nil {
			return Job{}, err
		}
		return job, nil
	case StatusRunning:
		return job, ErrNotCancellable
	default:
		return job, ErrJobTerminal
	}
}

func validateInput(input Input) (Input, error) {
	input.Prompt = strings.TrimSpace(input.Prompt)
	if input.Prompt == "" {
		return Input{}, fmt.Errorf("%w: prompt is required", ErrInvalidInput)
	}
	if len(input.Prompt) > maxPromptLength {
		return Input{}, fmt.Errorf("%w: prompt is longer than %d bytes", ErrInvalidInput, maxPromptLength)
	}
	if input.Duration < 0 || input.Duration > maxVideoDuration {
		return Input{}, fmt.Errorf("%w: duration must be between 0 and %d seconds", ErrInvalidInput, maxVideoDuration)
	}
	if len(input.ReferenceImageURLs) > maxReferenceImages {
		return Input{}, fmt.Errorf("%w: at most %d reference images are accepted", ErrInvalidInput, maxReferenceImages)
	}
	return input, nil
}

// validateReferences checks every sha256: layerfs reference belongs to the
// job's (tenant, session) owner. A caller must not be able to point the worker
// at another tenant/session's artifact by knowing its content hash.
func (s *Service) validateReferences(ctx context.Context, tenantID, sessionID uuid.UUID, input Input) error {
	refs := make([]string, 0, 1+len(input.ReferenceImageURLs))
	if strings.TrimSpace(input.ImageURL) != "" {
		refs = append(refs, input.ImageURL)
	}
	refs = append(refs, input.ReferenceImageURLs...)
	for _, ref := range refs {
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(ref)), "sha256:") {
			continue
		}
		if s.cfg.ValidateReference == nil {
			return fmt.Errorf("%w: sha256 image references require reference validation", ErrInvalidInput)
		}
		if err := s.cfg.ValidateReference(ctx, tenantID, sessionID, strings.TrimSpace(ref)); err != nil {
			return fmt.Errorf("%w: an image reference is not owned by this tenant/session", ErrInvalidInput)
		}
	}
	return nil
}

func tenantScope(tenant string) (string, error) {
	tenant = strings.TrimSpace(tenant)
	parsed, err := uuid.Parse(tenant)
	if err != nil {
		return "", fmt.Errorf("%w: X-Tenant-ID must be a UUID", ErrInvalidInput)
	}
	return parsed.String(), nil
}

func (s *Service) serves(tenant string) bool {
	serving := strings.TrimSpace(s.cfg.ServingTenant)
	return serving == "" || tenant == serving
}

func jobScope(jobID string) (string, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(jobID))
	if err != nil {
		return "", ErrNotFound
	}
	return parsed.String(), nil
}

// waitForJob closes the small window between the idempotency reservation and
// the job write: a concurrent duplicate submit waits for the winner's record
// instead of erroring.
func (s *Service) waitForJob(ctx context.Context, tenant, jobID string) (Job, error) {
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		job, err := s.journal.get(tenant, jobID)
		if err == nil {
			return job, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return Job{}, err
		}
		select {
		case <-ctx.Done():
			return Job{}, ctx.Err()
		case <-deadline.C:
			return Job{}, errors.New("media job idempotency reservation has no job yet")
		case <-ticker.C:
		}
	}
}

func (s *Service) enqueue(key jobKey) {
	if key.id == "" || key.tenant == "" || !s.serves(key.tenant) {
		return
	}
	s.mu.Lock()
	if s.inflight[key.String()] {
		s.mu.Unlock()
		return
	}
	s.inflight[key.String()] = true
	ctx := s.ctx
	s.mu.Unlock()
	if ctx != nil && ctx.Err() != nil {
		s.markNotInflight(key)
		return
	}
	select {
	case s.queue <- key:
	default:
		// The queue is bounded. The job stays queued in the journal; the
		// recovery ticker will offer it again.
		s.markNotInflight(key)
	}
}

func (s *Service) markNotInflight(key jobKey) {
	s.mu.Lock()
	delete(s.inflight, key.String())
	s.mu.Unlock()
}

func (s *Service) worker(ctx context.Context) {
	defer s.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case key := <-s.queue:
			s.runJob(ctx, key)
		}
	}
}

func (s *Service) runJob(ctx context.Context, key jobKey) {
	defer s.markNotInflight(key)
	job, err := s.claim(key)
	if err != nil {
		// A cancelled/terminal job may still be sitting in the queue; that is a
		// normal skip, not an execution failure.
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNotCancellable) {
			return
		}
		s.log.Warn("media job claim failed", "job", key.id, "err", err)
		return
	}
	jobCtx, cancel := context.WithTimeout(ctx, s.cfg.JobTimeout)
	defer cancel()
	result, runErr := s.cfg.Runner.Run(jobCtx, job)
	// Shutdown: leave the job running so the next process resumes the provider
	// task instead of marking a billable job failed.
	if ctx.Err() != nil {
		return
	}
	if runErr != nil {
		s.finishFailed(key, runErr)
		return
	}
	s.finishSucceeded(key, result)
}

// claim atomically moves a queued/running job to running under the service
// mutex. Cancel uses the same mutex, so exactly one of "cancel" and "claim"
// wins; a running job can never be locally cancelled.
func (s *Service) claim(key jobKey) (Job, error) {
	if !s.serves(key.tenant) {
		// Defense in depth: recovery/enqueue already filter, but a stale queue
		// entry must never execute under another tenant's configuration.
		return Job{}, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	job, err := s.journal.get(key.tenant, key.id)
	if err != nil {
		return Job{}, err
	}
	switch job.Status {
	case StatusQueued, StatusRunning:
	default:
		return Job{}, ErrNotCancellable
	}
	job.Status = StatusRunning
	job.UpdatedAt = s.cfg.Now()
	if err := s.journal.put(job); err != nil {
		return Job{}, err
	}
	return job, nil
}

func (s *Service) finishSucceeded(key jobKey, result Result) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, err := s.journal.get(key.tenant, key.id)
	if err != nil {
		s.log.Warn("media job result could not be read", "job", key.id, "err", err)
		return
	}
	job.Status = StatusSucceeded
	job.Model = result.Model
	job.Usage = usagePointer(result.Usage)
	job.Artifacts = append([]mediaadapter.Artifact(nil), result.Artifacts...)
	job.Error = nil
	if result.TaskID != "" {
		job.ProviderTaskID = result.TaskID
	}
	job.UpdatedAt = s.cfg.Now()
	if err := s.journal.put(job); err != nil {
		s.log.Error("media job success could not be persisted", "job", key.id, "err", err)
	}
}

func (s *Service) finishFailed(key jobKey, runErr error) {
	failure := asRunError(runErr)
	s.mu.Lock()
	defer s.mu.Unlock()
	job, err := s.journal.get(key.tenant, key.id)
	if err != nil {
		s.log.Warn("media job failure could not be read", "job", key.id, "err", err)
		return
	}
	job.Status = StatusFailed
	job.Error = &Error{
		Code:      failure.Code,
		Message:   sanitizeErrorMessage(failure.Message),
		Retryable: failure.Retryable,
		TaskID:    failure.TaskID,
	}
	if failure.TaskID != "" {
		job.ProviderTaskID = failure.TaskID
	}
	job.UpdatedAt = s.cfg.Now()
	if err := s.journal.put(job); err != nil {
		s.log.Error("media job failure could not be persisted", "job", key.id, "err", err)
	}
}

func asRunError(err error) *RunError {
	var typed *RunError
	if errors.As(err, &typed) && typed != nil {
		copied := *typed
		if strings.TrimSpace(copied.Code) == "" {
			copied.Code = "internal_error"
		}
		if strings.TrimSpace(copied.Message) == "" {
			copied.Message = "media job execution failed"
		}
		return &copied
	}
	message := "media job execution failed"
	if err != nil {
		message = err.Error()
	}
	return &RunError{Code: "internal_error", Message: message, Retryable: false}
}

func usagePointer(usage mediaadapter.Usage) *mediaadapter.Usage {
	if usage == (mediaadapter.Usage{}) {
		return nil
	}
	return &usage
}

func (s *Service) recover(ctx context.Context) {
	var (
		jobs []Job
		err  error
	)
	if serving := strings.TrimSpace(s.cfg.ServingTenant); serving != "" {
		// Read only the serving tenant's directory: another tenant's job input
		// must not even be loaded into this process.
		jobs, err = s.journal.listTenant(serving)
	} else {
		jobs, err = s.journal.list()
	}
	if err != nil {
		s.log.Warn("media job recovery scan failed", "err", err)
		return
	}
	for _, job := range jobs {
		if !s.serves(job.TenantID) {
			// Defense in depth if a caller supplied the full list.
			continue
		}
		if job.Status != StatusQueued && job.Status != StatusRunning {
			continue
		}
		s.enqueue(jobKey{tenant: job.TenantID, id: job.ID})
	}
}

func (s *Service) recoverLoop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(s.cfg.RecoverInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.recover(ctx)
		}
	}
}
