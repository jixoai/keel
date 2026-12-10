package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestBoardExplicitOffWiring keeps the explicit-off path honest: a deployment
// that sets [modules.board] enabled = false gets a handler that answers 404
// board_disabled without opening a board connection (issue #146 made on the
// default, so this path exists only for an operator's explicit choice).
func TestBoardExplicitOffWiring(t *testing.T) {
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
