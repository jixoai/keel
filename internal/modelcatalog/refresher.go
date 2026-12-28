// Package modelcatalog refreshes Keel's embedded models.csv catalog from
// github.com/jixoai/models-json (issue #669).
//
// The refresher owns the background 8-hour refresh loop, validates downloaded
// release artifacts (SHA256SUMS + column contract + catalog counts), atomically
// swaps the process-wide catalog read by resolution/probe/lookup, and persists
// the last-good copy under $KEEL_HOME/model-catalog so the next start uses it
// without network I/O. Startup never blocks on, or performs, a network fetch.
package modelcatalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/modelcfg"
)

const (
	// DefaultInterval is the upstream refresh cadence: models-json updates about
	// three times a day, so every 8 hours stays fresh without hammering it.
	DefaultInterval = 8 * time.Hour
	// DefaultBaseURL is the public models-json repository; release assets are
	// resolved under it.
	DefaultBaseURL = "https://github.com/jixoai/models-json"

	maxCSVBytes        = 8 << 20
	maxColumnsBytes    = 2 << 20
	maxSHA256SUMSBytes = 512 << 10
	maxTagPageBytes    = 2 << 20
	refreshTimeout     = 2 * time.Minute
)

var (
	// releaseTagPattern is one release tag as a URL path segment (for example
	// v2026.12.27.2): no slash, whitespace or control characters.
	releaseTagPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`)
	commitPattern     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	sha256Pattern     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// releaseCommitPattern reads the commit link from the release tag page; the
	// page is public HTML, the commit is provenance only (optional).
	releaseCommitPattern = regexp.MustCompile(`/jixoai/models-json/commit/([0-9a-f]{40})`)
)

// Options configures one Refresher. Zero values pick production defaults; the
// BaseURL and Client seams exist for tests and embedding (no runtime env knob,
// so a deployment cannot redirect the catalog fetch to an arbitrary host).
type Options struct {
	// CacheDir is the persistence root ($KEEL_HOME/model-catalog in serve).
	// Empty disables persistence: the refresher still refreshes in memory.
	CacheDir string
	// BaseURL defaults to DefaultBaseURL. Non-HTTPS is refused except loopback
	// hosts, which only tests use.
	BaseURL string
	// Client defaults to a bounded-timeout https client.
	Client *http.Client
	// Interval defaults to DefaultInterval (8h).
	Interval time.Duration
	// Jitter returns the extra delay added to one interval; nil adds a random
	// 0..10% jitter. Tests pass a zero-returning function for determinism.
	Jitter func(time.Duration) time.Duration
	Logger *slog.Logger
	// Now defaults to time.Now (injectable clock for tests).
	Now func() time.Time
	// OnCatalogApplied, when set, runs after a successfully validated catalog
	// has been installed (before Refresh returns). Serve uses it to reassemble
	// the current model generation so resolution reads the new catalog too.
	// An error is logged and does not roll back the already-active catalog.
	OnCatalogApplied func(ctx context.Context) error
}

// Status is the read-only refresh state exposed through
// GET /v1/models/catalog/status. Source/Release/Commit/SHA256/Rows/Columns/
// Providers describe the active catalog; LastAttemptAt/LastSuccessAt/LastError
// describe refresh attempts.
type Status struct {
	Source          string
	Release         string
	Commit          string
	SHA256          string
	EmbeddedSHA256  string
	Rows            int
	Columns         int
	Providers       int
	LastAttemptAt   string
	LastSuccessAt   string
	LastError       string
	RefreshInterval string
}

// Refresher is the process-wide background catalog refresher.
type Refresher struct {
	cacheDir  string
	baseURL   string
	client    *http.Client
	interval  time.Duration
	jitter    func(time.Duration) time.Duration
	log       *slog.Logger
	now       func() time.Time
	onApplied func(ctx context.Context) error

	mu     sync.Mutex
	status Status

	randMu sync.Mutex
	rand   *rand.Rand

	// refreshMu serializes Refresh calls (the loop tick and a manual call).
	refreshMu sync.Mutex

	lifeMu  sync.Mutex
	started bool
	cancel  context.CancelFunc
	done    chan struct{}
}

// New validates the options and returns a refresher with the embedded catalog
// as its initial status. It performs no network I/O; call LoadPersisted to
// apply the last persisted copy (disk only) and Start to arm the loop.
func New(opts Options) (*Refresher, error) {
	baseURL, err := normalizeBaseURL(opts.BaseURL)
	if err != nil {
		return nil, err
	}
	interval := opts.Interval
	if interval < 0 {
		return nil, errors.New("modelcatalog: refresh interval must not be negative")
	}
	if interval == 0 {
		interval = DefaultInterval
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	embedded := modelcfg.EmbeddedCSVCatalog()
	rows, providers := embedded.Counts()
	embeddedSHA := embedded.CSVSHA256()
	columns := 41
	release := ""
	commit := ""
	if manifest, ok := embedded.Manifest(); ok {
		columns = manifest.Catalog.Columns
		release = manifest.Source.Release
		commit = manifest.Source.Commit
	}
	r := &Refresher{
		cacheDir:  strings.TrimSpace(opts.CacheDir),
		baseURL:   baseURL,
		client:    client,
		interval:  interval,
		jitter:    opts.Jitter,
		log:       logger,
		now:       now,
		onApplied: opts.OnCatalogApplied,
		rand:      rand.New(rand.NewSource(now().UnixNano() ^ 0x6b65656c)),
		status: Status{
			Source:          "embedded",
			Release:         release,
			Commit:          commit,
			SHA256:          embeddedSHA,
			EmbeddedSHA256:  embeddedSHA,
			Rows:            rows,
			Columns:         columns,
			Providers:       providers,
			RefreshInterval: interval.String(),
		},
	}
	return r, nil
}

func normalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultBaseURL, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("modelcatalog: base URL: %w", err)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("modelcatalog: base URL must not carry credentials, query or fragment")
	}
	switch parsed.Scheme {
	case "https":
	case "http":
		if !isLoopbackHost(parsed.Hostname()) {
			return "", errors.New("modelcatalog: base URL must use https (http is allowed only for loopback tests)")
		}
	default:
		return "", fmt.Errorf("modelcatalog: base URL scheme %q is not https", parsed.Scheme)
	}
	if parsed.Host == "" {
		return "", errors.New("modelcatalog: base URL has no host")
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Status returns a copy of the current refresh status.
func (r *Refresher) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status
}

// SetOnCatalogApplied installs the post-swap hook. It must be called before
// Start; later calls are still synchronized.
func (r *Refresher) SetOnCatalogApplied(fn func(ctx context.Context) error) {
	r.mu.Lock()
	r.onApplied = fn
	r.mu.Unlock()
}

// Start launches the background loop. It returns immediately and performs no
// network I/O: the first attempt runs after one (jittered) interval. Calling
// Start twice is a no-op; Stop stops the loop.
func (r *Refresher) Start(ctx context.Context) {
	r.lifeMu.Lock()
	if r.started {
		r.lifeMu.Unlock()
		return
	}
	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	r.started = true
	r.cancel = cancel
	r.done = done
	r.lifeMu.Unlock()
	go r.loop(loopCtx, done)
}

// Stop cancels the background loop and waits for it to exit. It is safe to call
// more than once; a refresher that was never started returns immediately.
func (r *Refresher) Stop() {
	r.lifeMu.Lock()
	cancel, done := r.cancel, r.done
	r.started = false
	r.cancel = nil
	r.done = nil
	r.lifeMu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

func (r *Refresher) loop(ctx context.Context, done chan struct{}) {
	defer close(done)
	timer := time.NewTimer(r.nextDelay())
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			attemptCtx, cancel := context.WithTimeout(ctx, refreshTimeout)
			err := r.Refresh(attemptCtx)
			cancel()
			if err != nil {
				r.log.Warn("model catalog refresh failed; keeping previous catalog", "err", err)
			} else {
				status := r.Status()
				r.log.Info("model catalog refreshed",
					"release", status.Release, "commit", status.Commit, "sha256", status.SHA256,
					"rows", status.Rows, "providers", status.Providers)
			}
			if ctx.Err() != nil {
				return
			}
			timer.Reset(r.nextDelay())
		}
	}
}

func (r *Refresher) nextDelay() time.Duration {
	delay := r.interval
	if r.jitter != nil {
		if extra := r.jitter(r.interval); extra > 0 {
			delay += extra
		}
		return delay
	}
	// Default: up to +10% jitter so instances do not stampede upstream on the
	// same schedule.
	r.randMu.Lock()
	max := int64(r.interval / 10)
	extra := int64(0)
	if max > 0 {
		extra = r.rand.Int63n(max + 1)
	}
	r.randMu.Unlock()
	return delay + time.Duration(extra)
}

// LoadPersisted validates and installs the last-good persisted copy under the
// cache directory. It is disk-only (no network) and synchronous so serve can
// call it before booting resolution. A nil error with loaded=false means there
// was no persisted copy; absence is not corruption. A corrupt copy is not
// installed and leaves the embedded (or currently active) catalog untouched.
func (r *Refresher) LoadPersisted() (loaded bool, err error) {
	if r.cacheDir == "" {
		return false, nil
	}
	loaded, meta, catalog, err := loadPersisted(r.cacheDir)
	if err != nil {
		return false, err
	}
	if !loaded {
		return false, nil
	}
	modelcfg.InstallCSVCatalog(catalog)
	rows, providers := catalog.Counts()
	r.mu.Lock()
	r.status.Source = "persisted"
	r.status.Release = meta.Release
	r.status.Commit = meta.Commit
	r.status.SHA256 = meta.SHA256
	r.status.Rows = rows
	r.status.Columns = meta.Columns
	r.status.Providers = providers
	r.status.LastSuccessAt = meta.FetchedAt
	r.status.LastError = ""
	r.mu.Unlock()
	return true, nil
}

// Refresh performs one synchronous refresh attempt: resolve the latest release,
// verify SHA256SUMS, validate columns + catalog, persist the copy, then swap the
// active catalog atomically. Any failure leaves the previous catalog and its
// persisted copy untouched and records LastError.
func (r *Refresher) Refresh(ctx context.Context) error {
	r.refreshMu.Lock()
	defer r.refreshMu.Unlock()

	attemptAt := r.now().UTC().Format(time.RFC3339)
	r.mu.Lock()
	r.status.LastAttemptAt = attemptAt
	r.mu.Unlock()

	fail := func(err error) error {
		r.mu.Lock()
		r.status.LastError = err.Error()
		r.mu.Unlock()
		return err
	}

	tag, err := r.fetchLatestTag(ctx)
	if err != nil {
		return fail(fmt.Errorf("resolve latest release: %w", err))
	}
	commit, err := r.fetchReleaseCommit(ctx, tag)
	if err != nil {
		// Commit is provenance only; a missing tag page must not discard a
		// valid release artifact.
		r.log.Debug("model catalog release commit unavailable", "release", tag, "err", err)
		commit = ""
	}
	sumsURL := r.releaseFileURL(tag, "SHA256SUMS.txt")
	sumsRaw, err := r.fetchBytes(ctx, sumsURL, maxSHA256SUMSBytes)
	if err != nil {
		return fail(fmt.Errorf("fetch SHA256SUMS.txt: %w", err))
	}
	sums, err := parseSHA256SUMS(sumsRaw)
	if err != nil {
		return fail(fmt.Errorf("SHA256SUMS.txt: %w", err))
	}
	csvBytes, err := r.fetchVerified(ctx, tag, "models.csv", sums, maxCSVBytes)
	if err != nil {
		return fail(err)
	}
	columnsBytes, err := r.fetchVerified(ctx, tag, "models.csv.columns.json", sums, maxColumnsBytes)
	if err != nil {
		return fail(err)
	}
	catalog, err := modelcfg.LoadRefreshedCSVCatalog(csvBytes, columnsBytes, modelcfg.EmbeddedIconManifestJSON(), tag, commit)
	if err != nil {
		return fail(fmt.Errorf("validate models.csv release %s: %w", tag, err))
	}
	rows, providers := catalog.Counts()
	columns := catalog.ColumnCount()
	if r.cacheDir != "" {
		meta := persistedMeta{
			SchemaVersion: 1,
			Source:        "refreshed",
			Release:       tag,
			Commit:        commit,
			SHA256:        catalog.CSVSHA256(),
			Bytes:         len(csvBytes),
			ColumnsSHA256: sha256Hex(columnsBytes),
			ColumnsBytes:  len(columnsBytes),
			Rows:          rows,
			Columns:       columns,
			Providers:     providers,
			FetchedAt:     attemptAt,
		}
		if err := persistCopy(r.cacheDir, csvBytes, columnsBytes, meta); err != nil {
			return fail(fmt.Errorf("persist model catalog: %w", err))
		}
	}
	modelcfg.InstallCSVCatalog(catalog)
	r.mu.Lock()
	onApplied := r.onApplied
	r.mu.Unlock()
	if onApplied != nil {
		if err := onApplied(ctx); err != nil {
			r.log.Warn("model catalog applied; model generation reassembly failed", "err", err)
		}
	}
	r.mu.Lock()
	r.status.Source = "refreshed"
	r.status.Release = tag
	r.status.Commit = commit
	r.status.SHA256 = catalog.CSVSHA256()
	r.status.Rows = rows
	r.status.Columns = columns
	r.status.Providers = providers
	r.status.LastSuccessAt = r.now().UTC().Format(time.RFC3339)
	r.status.LastError = ""
	r.mu.Unlock()
	return nil
}

func (r *Refresher) releaseFileURL(tag, name string) string {
	return r.baseURL + "/releases/download/" + url.PathEscape(tag) + "/" + url.PathEscape(name)
}

func (r *Refresher) fetchLatestTag(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.baseURL+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "keel-model-catalog")
	resp, err := r.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if err := checkResponseURL(resp); err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("releases/latest: HTTP %s", resp.Status)
	}
	// Following /releases/latest lands on /releases/tag/<tag>. The redirect
	// target is the authority; a body-parsed tag would be guesswork.
	segments := strings.Split(strings.Trim(resp.Request.URL.Path, "/"), "/")
	if len(segments) < 2 || segments[len(segments)-2] != "tag" {
		return "", fmt.Errorf("releases/latest resolved to %q without a tag segment", resp.Request.URL.Path)
	}
	tag := segments[len(segments)-1]
	if !releaseTagPattern.MatchString(tag) {
		return "", fmt.Errorf("release tag %q is not a valid models-json release tag", tag)
	}
	return tag, nil
}

func (r *Refresher) fetchReleaseCommit(ctx context.Context, tag string) (string, error) {
	page, err := r.fetchBytes(ctx, r.baseURL+"/releases/tag/"+url.PathEscape(tag), maxTagPageBytes)
	if err != nil {
		return "", err
	}
	match := releaseCommitPattern.FindSubmatch(page)
	if len(match) != 2 {
		return "", errors.New("release tag page carries no jixoai/models-json commit link")
	}
	commit := string(match[1])
	if !commitPattern.MatchString(commit) {
		return "", errors.New("release tag page commit is not a 40-hex commit")
	}
	return commit, nil
}

func (r *Refresher) fetchVerified(ctx context.Context, tag, name string, sums map[string]string, max int64) ([]byte, error) {
	data, err := r.fetchBytes(ctx, r.releaseFileURL(tag, name), max)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", name, err)
	}
	want, ok := sums[name]
	if !ok {
		return nil, fmt.Errorf("SHA256SUMS.txt has no entry for %s", name)
	}
	if got := sha256Hex(data); got != want {
		return nil, fmt.Errorf("%s sha256 %s does not match SHA256SUMS.txt %s", name, got, want)
	}
	return data, nil
}

func (r *Refresher) fetchBytes(ctx context.Context, rawURL string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "keel-model-catalog")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := checkResponseURL(resp); err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("response exceeds %d bytes", max)
	}
	return data, nil
}

// checkResponseURL refuses a downgraded or foreign-scheme final URL. Redirects
// from github.com to its release-assets CDN stay https and pass; a redirect to
// plain http (other than loopback tests) is rejected before any bytes are used.
func checkResponseURL(resp *http.Response) error {
	if resp == nil || resp.Request == nil || resp.Request.URL == nil {
		return errors.New("response has no final URL")
	}
	final := resp.Request.URL
	if final.Scheme == "https" {
		return nil
	}
	if final.Scheme == "http" && isLoopbackHost(final.Hostname()) {
		return nil
	}
	return fmt.Errorf("refused non-HTTPS response URL %q", final.Redacted())
}

func parseSHA256SUMS(raw []byte) (map[string]string, error) {
	sums := make(map[string]string)
	for index, line := range bytes.Split(raw, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		fields := strings.Fields(string(line))
		if len(fields) != 2 {
			return nil, fmt.Errorf("line %d is not \"<sha256>  <filename>\"", index+1)
		}
		digest := strings.ToLower(fields[0])
		if !sha256Pattern.MatchString(digest) {
			return nil, fmt.Errorf("line %d digest %q is not a sha256", index+1, fields[0])
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == "" || strings.ContainsAny(name, "/\\") {
			return nil, fmt.Errorf("line %d filename %q is not a plain asset name", index+1, fields[1])
		}
		if previous, duplicate := sums[name]; duplicate {
			return nil, fmt.Errorf("line %d duplicates asset %q (already %s)", index+1, name, previous)
		}
		sums[name] = digest
	}
	for _, required := range []string{"models.csv", "models.csv.columns.json"} {
		if _, ok := sums[required]; !ok {
			return nil, fmt.Errorf("missing %s entry", required)
		}
	}
	return sums, nil
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
