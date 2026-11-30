package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestBoardDefaultOffWiring keeps the default-off path honest: the mux gets a
// handler that answers 404 board_disabled without opening a board connection.
func TestBoardDefaultOffWiring(t *testing.T) {
	wiring := disabledBoardWiring()
	if wiring.Surface != nil {
		t.Fatal("a disabled deployment opened a board surface")
	}
	mux := http.NewServeMux()
	mux.Handle("/", http.NotFoundHandler())
	mux.Handle("/v1/board", wiring.API)
	mux.Handle("/v1/board/", wiring.API)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/board/channels", nil))
	if recorder.Code != http.StatusNotFound || !strings.Contains(recorder.Body.String(), "board_disabled") {
		t.Fatalf("disabled board = %d: %s", recorder.Code, recorder.Body.String())
	}
}
