package harnessapi

// POST /v1/files/fetch discovery facts (jixoai/keel#404). The capability bit
// and the `urlFetch` block follow the one seam: a deployment without the fetch
// stack reports false and omits the numbers, so no client invents a budget.

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
)

func TestURLFetchCapabilityAndLimits(t *testing.T) {
	// Unwired: the feature stays false and the block is absent.
	unwired := settingsServer(t, func(cfg *Config) {})
	var bare struct {
		Features map[string]bool `json:"features"`
		URLFetch struct {
			MaxBytes int64 `json:"maxBytes"`
		} `json:"urlFetch"`
	}
	if code := doJSON(t, unwired.Client(), http.MethodGet, unwired.URL+"/v1/capabilities", uuid.New(), nil, &bare); code != http.StatusOK {
		t.Fatalf("capabilities = %d", code)
	}
	if bare.Features["file.fetch"] {
		t.Fatal("file.fetch reported true without a fetch seam")
	}
	if bare.URLFetch.MaxBytes != 0 {
		t.Fatalf("unwired urlFetch maxBytes = %d, want absent", bare.URLFetch.MaxBytes)
	}

	// Wired: the published numbers are the ones the seam reports, so an operator
	// who lowers the budget changes the document without a code change.
	const budget = int64(4 << 20)
	wired := settingsServer(t, func(cfg *Config) {
		cfg.URLFetchLimits = func() URLFetchLimits {
			return URLFetchLimits{
				MaxBytes:      budget,
				TimeoutMillis: 5_000,
				MaxURLLength:  2048,
			}
		}
	})
	var body struct {
		Features map[string]bool `json:"features"`
		URLFetch *URLFetchLimits `json:"urlFetch"`
	}
	if code := doJSON(t, wired.Client(), http.MethodGet, wired.URL+"/v1/capabilities", uuid.New(), nil, &body); code != http.StatusOK {
		t.Fatalf("wired capabilities = %d", code)
	}
	if !body.Features["file.fetch"] {
		t.Fatal("file.fetch reported false with a wired limits seam")
	}
	if body.URLFetch == nil {
		t.Fatal("urlFetch block missing with a wired limits seam")
	}
	if body.URLFetch.MaxBytes != budget || body.URLFetch.TimeoutMillis != 5_000 || body.URLFetch.MaxURLLength != 2048 {
		t.Fatalf("urlFetch = %+v, want the seam's numbers", *body.URLFetch)
	}
}
