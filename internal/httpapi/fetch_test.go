package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/fetchurl"
	"github.com/jixoai/keel/internal/quota"
)

type fakeURLFetcher struct {
	result    fetchurl.Result
	err       error
	calls     int32
	gotTenant uuid.UUID
	gotURL    string
}

func (f *fakeURLFetcher) Fetch(_ context.Context, tenantID uuid.UUID, rawURL string) (fetchurl.Result, error) {
	atomic.AddInt32(&f.calls, 1)
	f.gotTenant = tenantID
	f.gotURL = rawURL
	return f.result, f.err
}

func postFetch(t *testing.T, srv *Server, tenant, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/files/fetch", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if tenant != "" {
		req.Header.Set("X-Tenant-ID", tenant)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestFetchRouteIsDeclaredInPermissionMatrix(t *testing.T) {
	if err := accessgate.CheckRoutes([]string{"POST /v1/files/fetch"}); err != nil {
		t.Fatalf("route matrix: %v", err)
	}
	srv := New(Config{})
	found := false
	for _, pattern := range srv.Routes() {
		if pattern == "POST /v1/files/fetch" {
			found = true
		}
	}
	if !found {
		t.Fatalf("POST /v1/files/fetch not registered: %v", srv.Routes())
	}
}

func TestFetchRouteRequiresTenantHeader(t *testing.T) {
	srv := New(Config{URLFetch: &fakeURLFetcher{}})
	rec := postFetch(t, srv, "", `{"url":"https://example.com/a.png"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestFetchRouteUnwiredIs501(t *testing.T) {
	srv := New(Config{})
	rec := postFetch(t, srv, uuid.NewString(), `{"url":"https://example.com/a.png"}`)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rec.Code)
	}
}

func TestFetchRouteRejectsBadRequests(t *testing.T) {
	srv := New(Config{URLFetch: &fakeURLFetcher{}})
	tenant := uuid.NewString()
	for name, body := range map[string]string{
		"invalid json":   `{`,
		"unknown field":  `{"url":"https://example.com/a.png","extra":1}`,
		"missing url":    `{}`,
		"empty url":      `{"url":""}`,
		"non-string url": `{"url":123}`,
	} {
		t.Run(name, func(t *testing.T) {
			rec := postFetch(t, srv, tenant, body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (%s)", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestFetchRouteSuccessShape(t *testing.T) {
	fake := &fakeURLFetcher{result: fetchurl.Result{
		FileID:       uuid.New(),
		URL:          "/v1/files/00000000-0000-4000-8000-000000000000",
		Size:         123,
		Mime:         "image/png",
		SHA256:       "abc",
		ThumbStatus:  "pending",
		ThumbnailURL: "/v1/files/x/thumbnail",
		SourceURL:    "https://example.com/x.png",
		ContentType:  "image/png",
		Magic:        "png",
	}}
	srv := New(Config{URLFetch: fake})
	tenant := uuid.New()
	rec := postFetch(t, srv, tenant.String(), `{"url":"https://example.com/x.png"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	if atomic.LoadInt32(&fake.calls) != 1 || fake.gotTenant != tenant || fake.gotURL != "https://example.com/x.png" {
		t.Fatalf("fake call = %d tenant=%s url=%q", fake.calls, fake.gotTenant, fake.gotURL)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, field := range []string{"fileId", "url", "size", "mime", "sha256", "magic", "sourceUrl", "contentType"} {
		if _, ok := body[field]; !ok {
			t.Fatalf("response missing %q: %s", field, rec.Body.String())
		}
	}
	if body["mime"] != "image/png" || body["magic"] != "png" {
		t.Fatalf("response = %v", body)
	}
}

func TestFetchRouteErrorMapping(t *testing.T) {
	srv := New(Config{})
	tenant := uuid.NewString()
	// The status keeps the historical HTTP semantics; the code carries the
	// distinction the status cannot (issue #404). A shared status with a shared
	// code would collapse two opposite user remedies (compress vs delete/expand).
	cases := []struct {
		err      error
		want     int
		wantCode string
	}{
		{fetchurl.ErrInvalidURL, http.StatusBadRequest, "invalid_url"},
		{fetchurl.ErrBlockedAddress, http.StatusBadRequest, "address_blocked"},
		{fetchurl.ErrRedirect, http.StatusBadRequest, "redirect_not_allowed"},
		{fetchurl.ErrTooLarge, http.StatusRequestEntityTooLarge, "response_too_large"},
		{quota.ErrStorageQuota, http.StatusRequestEntityTooLarge, "storage_quota"},
		{fetchurl.ErrUnsupportedMedia, http.StatusUnsupportedMediaType, "unsupported_media"},
		{fetchurl.ErrBusy, http.StatusTooManyRequests, "fetch_busy"},
		{fetchurl.ErrRateLimited, http.StatusTooManyRequests, "fetch_rate_limited"},
		{fetchurl.ErrTimeout, http.StatusGatewayTimeout, "fetch_timeout"},
		{fetchurl.ErrUpstream, http.StatusBadGateway, "upstream_fetch_failed"},
		{errors.New("boom"), http.StatusInternalServerError, "fetch_failed"},
	}
	for _, tc := range cases {
		fake := &fakeURLFetcher{err: tc.err}
		srv = New(Config{URLFetch: fake})
		rec := postFetch(t, srv, tenant, `{"url":"https://example.com/a.png"}`)
		if rec.Code != tc.want {
			t.Fatalf("err %v status = %d, want %d", tc.err, rec.Code, tc.want)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("err %v decode: %v (%s)", tc.err, err, rec.Body.String())
		}
		got, _ := body["code"].(string)
		if got != tc.wantCode {
			t.Fatalf("err %v code = %q, want %q (body %s)", tc.err, got, tc.wantCode, rec.Body.String())
		}
		if tc.want == http.StatusTooManyRequests && rec.Header().Get("Retry-After") != "1" {
			t.Fatalf("Retry-After = %q, want 1", rec.Header().Get("Retry-After"))
		}
	}
}

// The two 413s must never share a code: "the file is too big" asks the user to
// compress, "this tenant is out of storage" asks them to delete or expand. A
// client that only sees 413 picks the wrong remedy (omni-v2#147 review P1-1).
func TestFetchRouteDistinguishesBoth413s(t *testing.T) {
	tenant := uuid.NewString()
	codes := map[string]string{}
	for name, err := range map[string]error{
		"too_large":     fetchurl.ErrTooLarge,
		"storage_quota": quota.ErrStorageQuota,
	} {
		srv := New(Config{URLFetch: &fakeURLFetcher{err: err}})
		rec := postFetch(t, srv, tenant, `{"url":"https://example.com/a.png"}`)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s status = %d, want 413", name, rec.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s decode: %v", name, err)
		}
		code, _ := body["code"].(string)
		if code == "" {
			t.Fatalf("%s body carries no code: %s", name, rec.Body.String())
		}
		codes[name] = code
	}
	if codes["too_large"] == codes["storage_quota"] {
		t.Fatalf("both 413s carry %q; they must differ", codes["too_large"])
	}
}

func TestFetchRouteRejectsCarryCode(t *testing.T) {
	srv := New(Config{URLFetch: &fakeURLFetcher{}})
	tenant := uuid.NewString()
	for name, body := range map[string]string{
		"invalid json":  `{`,
		"unknown field": `{"url":"https://example.com/a.png","extra":1}`,
		"missing url":   `{}`,
		"empty url":     `{"url":""}`,
	} {
		t.Run(name, func(t *testing.T) {
			rec := postFetch(t, srv, tenant, body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			var payload map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if payload["code"] != "invalid_request" {
				t.Fatalf("code = %v, want invalid_request (%s)", payload["code"], rec.Body.String())
			}
		})
	}
}
