package fetchurl

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/blob"
	"github.com/jixoai/keel/internal/notify"
)

const (
	DefaultTimeout                = 15 * time.Second
	DefaultMaxBytes               = 16 << 20
	DefaultMaxConcurrentPerTenant = 4
	DefaultRatePerMinute          = 60
	MaxURLLength                  = 2048
	dialLookupTimeout             = 5 * time.Second
	sniffHeadBytes                = 512
	// rateWindowSweepThreshold bounds the rateWindow map when many tenants send
	// traffic inside one window: stale entries are swept once the map crosses it
	// or a minute has passed since the previous sweep.
	rateWindowSweepThreshold = 1024
)

var (
	ErrInvalidURL       = errors.New("fetchurl: invalid url")
	ErrBlockedAddress   = errors.New("fetchurl: address is not public")
	ErrRedirect         = errors.New("fetchurl: redirects are not allowed")
	ErrTooLarge         = errors.New("fetchurl: response exceeds the byte limit")
	ErrUnsupportedMedia = errors.New("fetchurl: media type is not supported")
	ErrUpstream         = errors.New("fetchurl: upstream fetch failed")
	ErrTimeout          = errors.New("fetchurl: fetch timed out")
	ErrBusy             = errors.New("fetchurl: too many concurrent fetches for this tenant")
	ErrRateLimited      = errors.New("fetchurl: tenant fetch rate exceeded")
)

// StorageQuota is the tenant storage admission seam (quota.Edge satisfies it).
type StorageQuota interface {
	AdmitStorage(ctx context.Context, tenantID uuid.UUID, size int64) (int64, error)
}

// Options wires one Service. Zero values use the documented defaults; a
// negative concurrency/rate value disables that limiter.
type Options struct {
	Uploader *blob.Uploader
	Resolver notify.EndpointResolver
	Dial     func(ctx context.Context, network, address string) (net.Conn, error)
	// TLSConfig is a TEST-ONLY seam; production leaves it nil.
	TLSConfig              *tls.Config
	Timeout                time.Duration
	MaxBytes               int64
	MaxConcurrentPerTenant int
	RatePerMinute          int
	StorageQuota           StorageQuota
	Now                    func() time.Time
}

// Result is the response of a successful fetch. fileId is the blob id.
type Result struct {
	FileID       uuid.UUID `json:"fileId"`
	URL          string    `json:"url"`
	Size         int64     `json:"size"`
	Mime         string    `json:"mime"`
	SHA256       string    `json:"sha256"`
	Storage      int16     `json:"storage"`
	Chunks       int32     `json:"chunks"`
	ThumbStatus  string    `json:"thumbStatus"`
	ThumbnailURL string    `json:"thumbnailUrl"`
	SourceURL    string    `json:"sourceUrl"`
	ContentType  string    `json:"contentType,omitempty"`
	Magic        string    `json:"magic"`
}

type rateWindow struct {
	start time.Time
	count int
}

// Limits is the deployment's fetch budget as a client should state it.
// /v1/capabilities publishes these so callers render the real numbers instead
// of duplicating today's defaults, which an operator may lower or raise.
type Limits struct {
	MaxBytes               int64 `json:"maxBytes"`
	TimeoutMillis          int64 `json:"timeoutMillis"`
	MaxConcurrentPerTenant int   `json:"maxConcurrentPerTenant"`
	RatePerMinute          int   `json:"ratePerMinute"`
	MaxURLLength           int   `json:"maxUrlLength"`
}

// Service is the fetch capability. It is safe for concurrent use.
type Service struct {
	uploader      *blob.Uploader
	resolver      notify.EndpointResolver
	timeout       time.Duration
	maxBytes      int64
	quota         StorageQuota
	now           func() time.Time
	client        *http.Client
	maxConcur     int
	rate          int
	mu            sync.Mutex
	inflight      map[uuid.UUID]int
	rateWindow    map[uuid.UUID]*rateWindow
	lastRateSweep time.Time
}

// New builds the fetch service. It fails closed when the uploader is missing.
func New(opts Options) (*Service, error) {
	if opts.Uploader == nil {
		return nil, errors.New("fetchurl: uploader is required")
	}
	resolver := opts.Resolver
	if resolver == nil {
		resolver = notify.DefaultEndpointResolver
	}
	dial := opts.Dial
	if dial == nil {
		d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		dial = d.DialContext
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	maxConcur := opts.MaxConcurrentPerTenant
	if maxConcur == 0 {
		maxConcur = DefaultMaxConcurrentPerTenant
	}
	rate := opts.RatePerMinute
	if rate == 0 {
		rate = DefaultRatePerMinute
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	tlsConfig := opts.TLSConfig
	if tlsConfig == nil {
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	policy := &dialPolicy{resolver: resolver, dial: dial, lookupTimeout: dialLookupTimeout}
	transport := &http.Transport{
		DialContext:            policy.DialContext,
		DisableCompression:     true,
		TLSClientConfig:        tlsConfig,
		MaxIdleConns:           16,
		MaxIdleConnsPerHost:    2,
		IdleConnTimeout:        90 * time.Second,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  timeout,
		MaxResponseHeaderBytes: 64 << 10,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &Service{
		uploader:   opts.Uploader,
		resolver:   resolver,
		timeout:    timeout,
		maxBytes:   maxBytes,
		quota:      opts.StorageQuota,
		now:        now,
		client:     client,
		maxConcur:  maxConcur,
		rate:       rate,
		inflight:   make(map[uuid.UUID]int),
		rateWindow: make(map[uuid.UUID]*rateWindow),
	}, nil
}

// Limits reports the budget this service enforces. It is the single source the
// capabilities document publishes, so a client never restates a default.
func (s *Service) Limits() Limits {
	return Limits{
		MaxBytes:               s.maxBytes,
		TimeoutMillis:          s.timeout.Milliseconds(),
		MaxConcurrentPerTenant: s.maxConcur,
		RatePerMinute:          s.rate,
		MaxURLLength:           MaxURLLength,
	}
}

// Fetch validates rawURL, downloads its body, stores it as a blob in tenantID
// and returns the blob reference plus metadata.
func (s *Service) Fetch(ctx context.Context, tenantID uuid.UUID, rawURL string) (Result, error) {
	if tenantID == uuid.Nil {
		return Result{}, fmt.Errorf("%w: tenant is required", ErrInvalidURL)
	}
	release, err := s.acquire(tenantID)
	if err != nil {
		return Result{}, err
	}
	defer release()

	normalized, err := s.validateURL(ctx, rawURL)
	if err != nil {
		return Result{}, err
	}

	fetchCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, normalized, nil)
	if err != nil {
		return Result{}, fmt.Errorf("%w: build request", ErrInvalidURL)
	}
	req.Header.Set("User-Agent", "keel-fetch/1")
	req.Header.Set("Accept", "image/png, image/jpeg, image/webp, image/gif, video/mp4")
	req.Header.Set("Accept-Encoding", "identity")

	resp, err := s.client.Do(req)
	if err != nil {
		return Result{}, classifyFetchError(fetchCtx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return Result{}, ErrRedirect
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("%w: upstream status %d", ErrUpstream, resp.StatusCode)
	}
	if resp.ContentLength > s.maxBytes {
		return Result{}, ErrTooLarge
	}

	tmpDir := s.uploader.TempDir
	if tmpDir == "" {
		tmpDir = os.TempDir()
	}
	tmp, err := os.CreateTemp(tmpDir, "fetch-*")
	if err != nil {
		return Result{}, fmt.Errorf("%w: temp file", ErrUpstream)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	n, copyErr := io.Copy(tmp, io.LimitReader(resp.Body, s.maxBytes+1))
	if copyErr != nil {
		tmp.Close()
		return Result{}, classifyFetchError(fetchCtx, copyErr)
	}
	if n > s.maxBytes {
		tmp.Close()
		return Result{}, ErrTooLarge
	}
	if err := tmp.Close(); err != nil {
		return Result{}, fmt.Errorf("%w: temp close", ErrUpstream)
	}

	file, err := os.Open(tmpName)
	if err != nil {
		return Result{}, fmt.Errorf("%w: reopen temp", ErrUpstream)
	}
	defer file.Close()
	head := make([]byte, sniffHeadBytes)
	read, readErr := io.ReadFull(file, head)
	if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) && !errors.Is(readErr, io.EOF) {
		return Result{}, fmt.Errorf("%w: read head", ErrUpstream)
	}
	mediaType, magic, ok := sniffMagic(head[:read])
	if !ok {
		return Result{}, ErrUnsupportedMedia
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return Result{}, fmt.Errorf("%w: rewind temp", ErrUpstream)
	}
	if s.quota != nil {
		if _, err := s.quota.AdmitStorage(ctx, tenantID, n); err != nil {
			return Result{}, err
		}
	}
	meta, err := s.uploader.Put(ctx, tenantID, mediaType, file)
	if err != nil {
		if errors.Is(err, blob.ErrTooLarge) {
			return Result{}, ErrTooLarge
		}
		return Result{}, err
	}
	return Result{
		FileID:       meta.BlobID,
		URL:          "/v1/files/" + meta.BlobID.String(),
		Size:         meta.Size,
		Mime:         meta.Mime,
		SHA256:       hex.EncodeToString(meta.SHA256),
		Storage:      meta.Storage,
		Chunks:       meta.Chunks,
		ThumbStatus:  meta.ThumbStatus,
		ThumbnailURL: "/v1/files/" + meta.BlobID.String() + "/thumbnail",
		SourceURL:    normalized,
		ContentType:  canonicalContentType(resp.Header.Get("Content-Type")),
		Magic:        magic,
	}, nil
}

func (s *Service) acquire(tenantID uuid.UUID) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.maxConcur > 0 && s.inflight[tenantID] >= s.maxConcur {
		return nil, ErrBusy
	}
	if s.rate > 0 {
		now := s.now()
		if s.lastRateSweep.IsZero() {
			s.lastRateSweep = now
		} else if len(s.rateWindow) > rateWindowSweepThreshold || now.Sub(s.lastRateSweep) >= time.Minute {
			for id, window := range s.rateWindow {
				if now.Sub(window.start) >= time.Minute {
					delete(s.rateWindow, id)
				}
			}
			s.lastRateSweep = now
		}
		window := s.rateWindow[tenantID]
		if window == nil || now.Sub(window.start) >= time.Minute {
			window = &rateWindow{start: now}
			s.rateWindow[tenantID] = window
		}
		if window.count >= s.rate {
			return nil, ErrRateLimited
		}
		window.count++
	}
	s.inflight[tenantID]++
	tenant := tenantID
	return func() {
		s.mu.Lock()
		if s.inflight[tenant] > 0 {
			s.inflight[tenant]--
		}
		if s.inflight[tenant] == 0 {
			delete(s.inflight, tenant)
		}
		s.mu.Unlock()
	}, nil
}

func classifyFetchError(ctx context.Context, err error) error {
	if errors.Is(err, ErrBlockedAddress) {
		return ErrBlockedAddress
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return ErrTimeout
	}
	return fmt.Errorf("%w: request failed", ErrUpstream)
}
