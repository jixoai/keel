// Package deskcu is the Keel client of the Desk local CU API (shared contract
// docs/cu-contract.md, sections 2, 3, 8 and 12.1).
//
// This package is deliberately small: it discovers the loopback endpoint,
// resolves the Keel-issued Bearer token from the raw DESK_CU_TOKEN_FILE (or
// DESK_CU_TOKEN), performs the Profile reads/writes configure_cu needs, reads
// snapshot frame metadata/bytes for visual grounding (never buffering a frame),
// and (pairing.go) claims/rotates/revokes the token. It never executes
// observe/act, never logs a token, and never follows a redirect. A deployment
// without a paired token fails closed with ErrAuthMissing.
package deskcu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Contract version this client speaks.
const ContractVersion = 1

// Environment discovery names live in token.go. DESK_CU_TOKEN is the Keel
// client's own paired token; it is never a Desk engine token, relay key or Keel
// provider key.

// ErrAuthMissing means no paired Desk CU token is available. It is a fail-closed
// state, not an empty credential to retry with.
var ErrAuthMissing = errors.New("deskcu: no paired Desk CU token")

// ErrUnavailable means the loopback endpoint could not be discovered or read.
var ErrUnavailable = errors.New("deskcu: Desk CU endpoint is unavailable")

const (
	maxResponseBytes = 8 << 20
	// maxFrameBytes is the contract's single-frame encoding ceiling. A frame
	// stream is bounded before any byte is read into the process.
	maxFrameBytes  = 8 << 20
	defaultTimeout = 10 * time.Second
)

// SnapshotFrame is the frame metadata of one observe/snapshot response
// (contract §5.2). It carries no bytes.
type SnapshotFrame struct {
	Mode      string `json:"mode"`
	Mime      string `json:"mime"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Bytes     int64  `json:"bytes"`
	SHA256    string `json:"sha256"`
	Path      string `json:"path,omitempty"`
	URL       string `json:"url,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
}

// TokenSource resolves the Bearer token for one request. The token value must
// never appear in an error, log or audit detail.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// StaticToken is a fixed token (tests and an explicit injection path).
type StaticToken string

// Token implements TokenSource.
func (t StaticToken) Token(context.Context) (string, error) {
	value := strings.TrimSpace(string(t))
	if value == "" {
		return "", ErrAuthMissing
	}
	return value, nil
}

// EnvironmentToken resolves DESK_CU_TOKEN, then the user-level Keel token file.
// The file is Keel's own storage (task 4.2b); no other credential is read.
type EnvironmentToken struct{}

// Token implements TokenSource.
func (EnvironmentToken) Token(context.Context) (string, error) {
	if value := strings.TrimSpace(os.Getenv(EnvToken)); value != "" {
		if err := validateRawToken(value); err != nil {
			return "", fmt.Errorf("%w: %v", ErrTokenMalformed, err)
		}
		return value, nil
	}
	stored, err := LoadStoredToken()
	if err != nil {
		return "", err
	}
	return stored.Secret, nil
}

// Profile is one CuProfile draft or stored profile. Version/UpdatedAt/UpdatedBy
// are omitted from a request draft; the server stamps its own monotonic values.
type Profile struct {
	ID          string          `json:"id,omitempty"`
	Match       json.RawMessage `json:"match,omitempty"`
	Observe     []string        `json:"observe"`
	Act         []string        `json:"act"`
	Constraints json.RawMessage `json:"constraints,omitempty"`
	Fallback    json.RawMessage `json:"fallback,omitempty"`
	Version     int64           `json:"version,omitempty"`
	UpdatedAt   int64           `json:"updatedAt,omitempty"`
	UpdatedBy   string          `json:"updatedBy,omitempty"`
}

// Document is the CuProfileDocument read from GET /cu/v1/profiles.
type Document struct {
	SchemaVersion int       `json:"schemaVersion"`
	Revision      int64     `json:"revision"`
	Default       Profile   `json:"default"`
	Apps          []Profile `json:"apps"`
}

// Profile returns the named profile, including the reserved "default" id.
func (d Document) Profile(id string) (Profile, bool) {
	id = strings.TrimSpace(id)
	if id == "default" {
		profile := d.Default
		profile.ID = ""
		return profile, true
	}
	for _, profile := range d.Apps {
		if profile.ID == id {
			return profile, true
		}
	}
	return Profile{}, false
}

// Example is one built-in example draft returned by GET /profiles/examples.
type Example struct {
	ID      string  `json:"id"`
	Profile Profile `json:"profile"`
}

// PutProfileRequest is the PUT /profiles/{id} body. Mode "ensure" makes a
// semantically identical profile a no-op, which is what configure_cu wants for
// a repeated run.
type PutProfileRequest struct {
	ExpectedRevision int64   `json:"expected_revision"`
	UpdatedBy        string  `json:"updated_by"`
	Note             string  `json:"note,omitempty"`
	Mode             string  `json:"mode,omitempty"`
	IdempotencyKey   string  `json:"idempotency_key"`
	Profile          Profile `json:"profile"`
}

// PutProfileResult is the successful write envelope.
type PutProfileResult struct {
	Changed          bool    `json:"changed"`
	Revision         int64   `json:"revision"`
	Profile          Profile `json:"profile"`
	IdempotentReplay bool    `json:"idempotent_replay,omitempty"`
}

// DeleteProfileRequest is the DELETE /profiles/{id} body.
type DeleteProfileRequest struct {
	ExpectedRevision int64  `json:"expected_revision"`
	UpdatedBy        string `json:"updated_by"`
	Note             string `json:"note,omitempty"`
	IdempotencyKey   string `json:"idempotency_key"`
}

// DeleteProfileResult is the successful delete envelope.
type DeleteProfileResult struct {
	Revision int64 `json:"revision"`
}

// Client is the Profile surface configure_cu uses. A fake may implement it in
// tests; HTTPClient is the only production implementation.
type Client interface {
	Health(ctx context.Context) error
	Profiles(ctx context.Context) (Document, error)
	Examples(ctx context.Context) ([]Example, error)
	PutProfile(ctx context.Context, id string, request PutProfileRequest) (PutProfileResult, error)
	DeleteProfile(ctx context.Context, id string, request DeleteProfileRequest) (DeleteProfileResult, error)
}

// APIError is a Desk error envelope (or a transport/discovery failure) with the
// contract code preserved verbatim. Error() never includes the token.
type APIError struct {
	Code      string         `json:"code"`
	Status    int            `json:"status,omitempty"`
	Message   string         `json:"message,omitempty"`
	Retryable bool           `json:"retryable,omitempty"`
	Details   map[string]any `json:"details,omitempty"`
	// RetryAfter is the server's Retry-After hint, expressed as a duration. It
	// is never part of the JSON envelope (the header is authoritative).
	RetryAfter time.Duration `json:"-"`
	// Cause is the transport/context error this envelope wraps. It is not part
	// of the JSON body; errors.Is(err, context.Canceled/DeadlineExceeded) must
	// survive the Desk client so a cancelled frame is not reported as
	// retryable unavailable.
	Cause error `json:"-"`
}

// Unwrap exposes the transport/context cause.
func (e *APIError) Unwrap() error { return e.Cause }

// DeskCode exposes the contract code to a package that cannot import deskcu
// (mediaadapter's stream writer classifies frame_too_large through this
// interface).
func (e *APIError) DeskCode() string { return e.Code }

// Error implements error.
func (e *APIError) Error() string {
	if e == nil {
		return "deskcu: unknown error"
	}
	if e.Status != 0 {
		return fmt.Sprintf("deskcu: %s (HTTP %d): %s", e.Code, e.Status, e.Message)
	}
	return fmt.Sprintf("deskcu: %s: %s", e.Code, e.Message)
}

// ActualRevision returns details.actual_revision from a revision conflict.
func (e *APIError) ActualRevision() (int64, bool) {
	if e == nil || e.Details == nil {
		return 0, false
	}
	value, ok := e.Details["actual_revision"]
	if !ok {
		return 0, false
	}
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		return parsed, err == nil
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	default:
		return 0, false
	}
}

// IsRevisionConflict reports the profile-write CAS conflict only. Other 409
// codes (idempotency_conflict, idempotency_in_progress, profile_mismatch) have
// their own contract meaning and must not be retried as a revision conflict.
func IsRevisionConflict(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == "revision_conflict"
}

// IsIdempotencyInProgress reports a same-key request still executing. The caller
// must wait at least RetryAfter and must never resend immediately.
func IsIdempotencyInProgress(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == "idempotency_in_progress"
}

// IsIdempotencyConflict reports the same key used with a different body.
func IsIdempotencyConflict(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == "idempotency_conflict"
}

// IsOutcomeUncertain reports a write whose outcome is unknown (cache lost after
// restart, or the delivery could not be confirmed). It is never "definitely not
// written": compensation must inspect the stored content before deciding.
func IsOutcomeUncertain(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == "idempotency_cache_lost" || apiErr.Code == "delivery_uncertain"
}

// IsDefinitiveRefusal reports a refusal that happened before the write was
// applied (auth/scope/validation). An uncertain or in-flight result is not
// definitive.
func IsDefinitiveRefusal(err error) bool {
	if err == nil || IsRevisionConflict(err) || IsIdempotencyInProgress(err) ||
		IsIdempotencyConflict(err) || IsOutcomeUncertain(err) || IsUnavailable(err) {
		return false
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Status >= 400 && apiErr.Status < 500
}

// IsAuthMissing reports a missing token or a 401 from Desk.
func IsAuthMissing(err error) bool {
	if errors.Is(err, ErrAuthMissing) {
		return true
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == "unauthenticated" || apiErr.Status == http.StatusUnauthorized
}

// IsPermissionDenied reports a 403 from Desk (a token scope problem).
func IsPermissionDenied(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == "permission_denied" || apiErr.Status == http.StatusForbidden
}

// IsUnavailable reports a transport failure, discovery failure or 5xx. A 503
// idempotency-store failure is still "Desk cannot serve this write now".
func IsUnavailable(err error) bool {
	if errors.Is(err, ErrUnavailable) {
		return true
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.Code == "desk_unavailable" || apiErr.Status >= 500
}

// DiscoveryError preserves the discovery stage in a readable message.
type DiscoveryError struct {
	Stage string
	Err   error
}

// Error implements error.
func (e *DiscoveryError) Error() string {
	if e == nil {
		return "deskcu: discovery failed"
	}
	return fmt.Sprintf("deskcu: discover %s: %v", e.Stage, e.Err)
}

// Unwrap implements errors.Unwrap.
func (e *DiscoveryError) Unwrap() error { return e.Err }

// Options configures an HTTPClient. The zero value is not usable; use New.
type Options struct {
	BaseURL    string
	Token      TokenSource
	HTTPClient *http.Client
}

// HTTPClient is the loopback Desk CU API client.
type HTTPClient struct {
	baseURL string
	token   TokenSource
	http    *http.Client
}

// New validates the base URL and builds the client. The URL must be a bare
// loopback http origin (contract section 2.2); every other shape is refused
// before a token is read or a request is sent.
func New(options Options) (*HTTPClient, error) {
	baseURL, err := ValidateBaseURL(options.BaseURL)
	if err != nil {
		return nil, err
	}
	token := options.Token
	if token == nil {
		token = EnvironmentToken{}
	}
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: defaultTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errors.New("deskcu: redirects are not allowed")
			},
		}
	}
	return &HTTPClient{baseURL: baseURL, token: token, http: client}, nil
}

// NewFromEnvironment discovers the endpoint and token source used by a real
// deployment. A missing token is ErrAuthMissing; an unreadable endpoint is
// ErrUnavailable.
func NewFromEnvironment() (*HTTPClient, error) {
	baseURL, err := DiscoverEndpoint()
	if err != nil {
		return nil, err
	}
	client, err := New(Options{BaseURL: baseURL, Token: EnvironmentToken{}})
	if err != nil {
		return nil, err
	}
	// Fail before any Keel write when this deployment is not paired.
	if _, err := client.token.Token(context.Background()); err != nil {
		return nil, err
	}
	return client, nil
}

// DiscoverEndpoint resolves DESK_CU_ENDPOINT, then <stateDir>/cu/endpoint.json.
func DiscoverEndpoint() (string, error) {
	if value := strings.TrimSpace(os.Getenv(EnvEndpoint)); value != "" {
		return ValidateBaseURL(value)
	}
	path, err := endpointFilePath()
	if err != nil {
		return "", &DiscoveryError{Stage: "endpoint", Err: err}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", &DiscoveryError{Stage: "endpoint", Err: ErrUnavailable}
	}
	var document struct {
		ContractVersion int    `json:"contract_version"`
		BaseURL         string `json:"base_url"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return "", &DiscoveryError{Stage: "endpoint", Err: ErrUnavailable}
	}
	if document.ContractVersion != ContractVersion {
		return "", &DiscoveryError{Stage: "endpoint",
			Err: fmt.Errorf("contract_version %d is not supported (want %d)", document.ContractVersion, ContractVersion)}
	}
	return ValidateBaseURL(document.BaseURL)
}

// ValidateBaseURL accepts only a bare loopback http origin. It performs no
// request and reads no token.
func ValidateBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", &DiscoveryError{Stage: "endpoint", Err: ErrUnavailable}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", &DiscoveryError{Stage: "endpoint", Err: ErrUnavailable}
	}
	if !strings.EqualFold(parsed.Scheme, "http") {
		return "", &DiscoveryError{Stage: "endpoint", Err: errors.New("endpoint must use http (https is not the loopback CU contract)")}
	}
	if parsed.User != nil {
		return "", &DiscoveryError{Stage: "endpoint", Err: errors.New("endpoint must not carry userinfo")}
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", &DiscoveryError{Stage: "endpoint", Err: errors.New("endpoint must not carry a query or fragment")}
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", &DiscoveryError{Stage: "endpoint", Err: errors.New("endpoint must not carry a path")}
	}
	host := parsed.Hostname()
	port := parsed.Port()
	if host == "" || port == "" {
		return "", &DiscoveryError{Stage: "endpoint", Err: errors.New("endpoint must carry a host and port")}
	}
	number, err := strconv.Atoi(port)
	if err != nil || number <= 0 || number > 65535 {
		return "", &DiscoveryError{Stage: "endpoint", Err: errors.New("endpoint port is invalid")}
	}
	if !loopbackHost(host) {
		return "", &DiscoveryError{Stage: "endpoint", Err: errors.New("endpoint host must be a loopback address")}
	}
	return "http://" + parsed.Host, nil
}

func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		addresses, err := net.LookupHost(host)
		if err != nil || len(addresses) == 0 {
			return false
		}
		for _, address := range addresses {
			ip := net.ParseIP(address)
			if ip == nil || !ip.IsLoopback() {
				return false
			}
		}
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Health implements GET /cu/v1/health (no bearer).
func (c *HTTPClient) Health(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodGet, "/cu/v1/health", nil, false, nil)
	return err
}

// Profiles implements GET /cu/v1/profiles.
func (c *HTTPClient) Profiles(ctx context.Context) (Document, error) {
	var envelope struct {
		Document Document `json:"document"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/cu/v1/profiles", nil, true, &envelope); err != nil {
		return Document{}, err
	}
	return envelope.Document, nil
}

// Examples implements GET /cu/v1/profiles/examples.
func (c *HTTPClient) Examples(ctx context.Context) ([]Example, error) {
	var envelope struct {
		Examples []Example `json:"examples"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/cu/v1/profiles/examples", nil, true, &envelope); err != nil {
		return nil, err
	}
	return envelope.Examples, nil
}

// SnapshotFrame implements GET /cu/v1/snapshots/{snapshot_id}?frame=file and
// returns only the frame metadata. It never reads image bytes.
func (c *HTTPClient) SnapshotFrame(ctx context.Context, snapshotID string) (SnapshotFrame, error) {
	id, err := validateSnapshotID(snapshotID)
	if err != nil {
		return SnapshotFrame{}, err
	}
	path := "/cu/v1/snapshots/" + url.PathEscape(id) + "?frame=file"
	var envelope struct {
		SnapshotID string         `json:"snapshot_id"`
		Frame      *SnapshotFrame `json:"frame"`
	}
	if _, err := c.do(ctx, http.MethodGet, path, nil, true, &envelope); err != nil {
		return SnapshotFrame{}, err
	}
	if envelope.Frame == nil {
		return SnapshotFrame{}, &APIError{Code: "invalid_response", Message: "snapshot has no frame metadata"}
	}
	return *envelope.Frame, nil
}

// OpenFrame implements GET /cu/v1/frames/{snapshot_id} as a streaming body.
// The caller owns and closes the reader. A Content-Length over the contract
// frame ceiling is refused before a byte is read; a chunked body is bounded by
// limitedFrameBody, which reports frame_too_large past the same ceiling.
func (c *HTTPClient) OpenFrame(ctx context.Context, snapshotID string) (io.ReadCloser, error) {
	id, err := validateSnapshotID(snapshotID)
	if err != nil {
		return nil, err
	}
	response, err := c.openStream(ctx, "/cu/v1/frames/"+url.PathEscape(id))
	if err != nil {
		return nil, err
	}
	if response.ContentLength > maxFrameBytes {
		_ = response.Body.Close()
		return nil, &APIError{
			Code: "frame_too_large", Status: http.StatusRequestEntityTooLarge,
			Message: fmt.Sprintf("frame exceeds the %d-byte contract limit", maxFrameBytes),
		}
	}
	if contentType := strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0]); contentType != "" &&
		!strings.HasPrefix(strings.ToLower(contentType), "image/") {
		_ = response.Body.Close()
		return nil, &APIError{
			Code: "invalid_response", Status: response.StatusCode,
			Message: "frame response is not an image",
		}
	}
	return &limitedFrameBody{body: response.Body, remaining: maxFrameBytes}, nil
}

// limitedFrameBody bounds a chunked frame response to the contract's 8 MiB
// encoding ceiling. It reads one extra byte past the boundary so an exactly
// 8 MiB body ends with EOF instead of a false overflow.
type limitedFrameBody struct {
	body      io.ReadCloser
	remaining int64
}

func (b *limitedFrameBody) Read(p []byte) (int, error) {
	if b == nil || b.body == nil {
		return 0, io.EOF
	}
	if b.remaining <= 0 {
		var probe [1]byte
		n, err := b.body.Read(probe[:])
		if n > 0 {
			return 0, &APIError{
				Code: "frame_too_large", Status: http.StatusRequestEntityTooLarge,
				Message: fmt.Sprintf("frame exceeds the %d-byte contract limit", maxFrameBytes),
			}
		}
		return 0, err
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.body.Read(p)
	b.remaining -= int64(n)
	return n, err
}

func (b *limitedFrameBody) Close() error {
	if b == nil || b.body == nil {
		return nil
	}
	return b.body.Close()
}

func validateSnapshotID(snapshotID string) (string, error) {
	id := strings.TrimSpace(snapshotID)
	if id == "" || id == "." || id == ".." || len(id) > 200 || strings.ContainsAny(id, "\x00\r\n\t/\\") {
		return "", &APIError{Code: "invalid_argument", Status: http.StatusBadRequest, Message: "snapshot id is invalid"}
	}
	return id, nil
}

// openStream sends one Bearer GET and returns the live response body. The
// token lives only in the request header; an error path never formats it.
func (c *HTTPClient) openStream(ctx context.Context, path string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, &APIError{Code: "desk_unavailable", Message: "build request", Cause: err}
	}
	request.Header.Set("Accept", "image/*")
	request.Header.Set("Desk-CU-Contract", strconv.Itoa(ContractVersion))
	token, tokenErr := c.token.Token(ctx)
	if tokenErr != nil {
		return nil, tokenErr
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := c.http.Do(request)
	if err != nil {
		return nil, &APIError{Code: "desk_unavailable", Message: "request failed", Cause: err}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		defer response.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		return nil, applyRetryAfter(decodeError(response.StatusCode, raw), response.Header)
	}
	return response, nil
}

// PutProfile implements PUT /cu/v1/profiles/{id}.
func (c *HTTPClient) PutProfile(ctx context.Context, id string, request PutProfileRequest) (PutProfileResult, error) {
	if strings.TrimSpace(id) == "" {
		return PutProfileResult{}, &APIError{Code: "invalid_argument", Status: http.StatusBadRequest, Message: "profile id is required"}
	}
	request.Profile.ID = strings.TrimSpace(request.Profile.ID)
	if id != "default" {
		request.Profile.ID = id
	} else {
		request.Profile.ID = ""
		request.Profile.Match = nil
	}
	var result PutProfileResult
	path := "/cu/v1/profiles/" + url.PathEscape(id)
	if _, err := c.do(ctx, http.MethodPut, path, request, true, &result); err != nil {
		return PutProfileResult{}, err
	}
	return result, nil
}

// DeleteProfile implements DELETE /cu/v1/profiles/{id}. The default profile may
// not be deleted; Desk refuses it and the error is returned verbatim.
func (c *HTTPClient) DeleteProfile(ctx context.Context, id string, request DeleteProfileRequest) (DeleteProfileResult, error) {
	if strings.TrimSpace(id) == "" || id == "default" {
		return DeleteProfileResult{}, &APIError{Code: "invalid_argument", Status: http.StatusBadRequest, Message: "profile id is not deletable"}
	}
	var result DeleteProfileResult
	path := "/cu/v1/profiles/" + url.PathEscape(id)
	if _, err := c.do(ctx, http.MethodDelete, path, request, true, &result); err != nil {
		return DeleteProfileResult{}, err
	}
	return result, nil
}

func (c *HTTPClient) do(ctx context.Context, method, path string, body any, bearer bool, out any) ([]byte, error) {
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, &APIError{Code: "invalid_argument", Message: "encode request: " + err.Error()}
		}
		payload = encoded
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, &APIError{Code: "desk_unavailable", Message: "build request", Cause: err}
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Desk-CU-Contract", strconv.Itoa(ContractVersion))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if bearer {
		token, tokenErr := c.token.Token(ctx)
		if tokenErr != nil {
			return nil, tokenErr
		}
		// The token lives only in this header; no error path formats it.
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, &APIError{Code: "desk_unavailable", Message: "request failed", Cause: err}
	}
	defer response.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if readErr != nil {
		return nil, &APIError{Code: "desk_unavailable", Status: response.StatusCode, Message: "read response failed", Cause: readErr}
	}
	if len(raw) > maxResponseBytes {
		return nil, &APIError{Code: "response_too_large", Status: response.StatusCode, Message: "response exceeds the 8 MiB contract limit"}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, applyRetryAfter(decodeError(response.StatusCode, raw), response.Header)
	}
	var envelope struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && !envelope.OK {
		return nil, applyRetryAfter(decodeError(response.StatusCode, raw), response.Header)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, &APIError{Code: "invalid_response", Status: response.StatusCode, Message: "decode response failed"}
		}
	}
	return raw, nil
}

func decodeError(status int, raw []byte) error {
	var envelope struct {
		Error APIError `json:"error"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && envelope.Error.Code != "" {
		envelope.Error.Status = status
		return &envelope.Error
	}
	return &APIError{Code: "desk_error", Status: status, Message: fmt.Sprintf("Desk answered HTTP %d", status)}
}

// applyRetryAfter copies the Retry-After header onto the typed error.
func applyRetryAfter(err error, header http.Header) error {
	var apiErr *APIError
	if !errors.As(err, &apiErr) || header == nil {
		return err
	}
	value := strings.TrimSpace(header.Get("Retry-After"))
	if value == "" {
		return err
	}
	seconds, parseErr := strconv.Atoi(value)
	if parseErr != nil || seconds <= 0 {
		return err
	}
	apiErr.RetryAfter = time.Duration(seconds) * time.Second
	return err
}

func endpointFilePath() (string, error) {
	stateDir := strings.TrimSpace(os.Getenv("XDG_STATE_HOME"))
	if stateDir != "" {
		if !filepath.IsAbs(stateDir) {
			return "", ErrRelativeTokenPath
		}
	} else {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		stateDir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(stateDir, "fde2e-desk", "cu", "endpoint.json"), nil
}
