package harnessapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jixoai/keel/internal/store"
)

// TestWriteErrMapsStoreUnsupportedTo501 pins the central mapping: a storage
// seam the selected backend does not implement answers 501 instead of 500.
func TestWriteErrMapsStoreUnsupportedTo501(t *testing.T) {
	recorder := httptest.NewRecorder()
	writeErr(recorder, http.StatusInternalServerError, fmt.Errorf("projection: %w", store.ErrUnsupported))
	if recorder.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", recorder.Code)
	}
	if body := recorder.Body.String(); body == "" {
		t.Fatal("501 body is empty")
	}
	recorder = httptest.NewRecorder()
	writeErr(recorder, http.StatusInternalServerError, fmt.Errorf("plain failure"))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("plain failure status = %d, want 500", recorder.Code)
	}
}
