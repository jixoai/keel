package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/kernel"
)

func deskEventTestServer(t *testing.T, connected chan<- struct{}) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cu/v1/health":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Desk-CU-Contract", "1")
			_, _ = io.WriteString(w, `{"ok":true,"contract_version":1,"server_version":"0.1.0","stopped":false,"auth":"required"}`)
		case "/cu/v1/events":
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Desk-CU-Contract", "1")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, "event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1}\n\n")
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			select {
			case connected <- struct{}{}:
			default:
			}
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestStartDeskCUEventSupervisorStartsAfterDeskBecomesAvailable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("DESK_CU_ENDPOINT", "")
	t.Setenv("DESK_CU_TOKEN", "")
	t.Setenv("DESK_CU_TOKEN_FILE", "")

	connected := make(chan struct{}, 1)
	server := deskEventTestServer(t, connected)
	defer server.Close()

	controller := harnessext.NewCUStopController()
	closer := startDeskCUEventSupervisor(context.Background(), uuid.New(), controller, nil, nil, nil, nil, nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if closer == nil {
		t.Fatal("the supervisor did not start before Desk was configured")
	}
	defer closer(context.Background())

	// Keel starts first; Desk appears later.
	t.Setenv("DESK_CU_ENDPOINT", server.URL)
	t.Setenv("DESK_CU_TOKEN", "desk-secret-token")
	select {
	case <-connected:
	case <-time.After(4 * time.Second):
		t.Fatal("the supervisor did not start listening after Desk became available")
	}
}

func TestStartDeskCUEventSupervisorStopsWhenConfigured(t *testing.T) {
	connected := make(chan struct{}, 1)
	server := deskEventTestServer(t, connected)
	defer server.Close()
	t.Setenv("DESK_CU_ENDPOINT", server.URL)
	t.Setenv("DESK_CU_TOKEN", "desk-secret-token")
	t.Setenv("DESK_CU_TOKEN_FILE", "")

	controller := harnessext.NewCUStopController()
	closer := startDeskCUEventSupervisor(context.Background(), uuid.New(), controller, nil, nil, nil, nil, nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if closer == nil {
		t.Fatal("the configured supervisor did not start")
	}
	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		closer(context.Background())
		t.Fatal("the supervisor did not connect to the Desk events endpoint")
	}
	closer(context.Background())
}

func TestDeskCUStopAuditIdleIsNotFailure(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	result, detail := deskCUStopAudit(
		harnessext.CUStop{Code: harnessext.CUStopStopped, Reason: "user"},
		[]harnessext.RunScope{{TenantID: tenant, SessionID: session}},
		[]harnessext.CUCancelOutcome{{
			TenantID: tenant, SessionID: session, Status: "idle",
		}},
	)
	if result != "ok" {
		t.Fatalf("result = %q, want ok for an idle session", result)
	}
	if detail["idle"] != 1 || detail["failed"] != 0 {
		t.Fatalf("detail = %+v", detail)
	}
}

func TestDeskCUStopAuditIdleWithFailedIDsIsFailure(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	result, detail := deskCUStopAudit(
		harnessext.CUStop{Code: harnessext.CUStopStopped, Reason: "user"},
		[]harnessext.RunScope{{TenantID: tenant, SessionID: session}},
		[]harnessext.CUCancelOutcome{{
			TenantID: tenant, SessionID: session, Status: "idle",
			FailedIDs: []string{session.String()},
		}},
	)
	if result != "failed" {
		t.Fatalf("result = %q, want failed when FailedIDs is non-empty", result)
	}
	if detail["failed"] != 1 {
		t.Fatalf("detail = %+v", detail)
	}
}

func TestDeskCUStopAuditFailureIsFailed(t *testing.T) {
	tenant := uuid.New()
	session := uuid.New()
	result, detail := deskCUStopAudit(
		harnessext.CUStop{Code: harnessext.CUStopStopped, Reason: "user"},
		[]harnessext.RunScope{{TenantID: tenant, SessionID: session}},
		[]harnessext.CUCancelOutcome{{
			TenantID: tenant, SessionID: session, Status: "cancelled",
			FailedIDs: []string{session.String()},
			Failures:  map[string]string{session.String(): "boom"},
		}},
	)
	if result != "failed" {
		t.Fatalf("result = %q, want failed", result)
	}
	if detail["failed"] != 1 || detail["failedSessionIds"] == nil {
		t.Fatalf("detail = %+v", detail)
	}
}

type lineageTestReader struct{ payload []byte }

func (r lineageTestReader) LoadEvents(context.Context, kernel.Scope, int64, int) ([]kernel.Event, error) {
	return []kernel.Event{{Seq: 1, Kind: kernel.KindUserMessage, Payload: r.payload}}, nil
}

func (lineageTestReader) UnresolvedToolCalls(context.Context, kernel.Scope) ([]kernel.ToolCallRef, error) {
	return nil, nil
}

func (lineageTestReader) TaskLedgerSeq(context.Context, kernel.Scope, int64) (int64, error) {
	return 0, nil
}

func TestDeskSessionLineageUsesSpawnLinkOnly(t *testing.T) {
	tenant := uuid.New()
	parent := uuid.New()
	child := uuid.New()
	spawn, _ := json.Marshal(map[string]any{
		"subagent": map[string]any{
			"parentSessionId": parent.String(),
			"depth":           1,
			"mode":            "subagent",
		},
	})
	lineage := deskSessionLineage{reader: lineageTestReader{payload: spawn}}
	got, ok, err := lineage.ParentSession(context.Background(), tenant, child)
	if err != nil || !ok || got != parent {
		t.Fatalf("spawn lineage = %s ok=%v err=%v", got, ok, err)
	}
	fork, _ := json.Marshal(map[string]any{
		"fork": map[string]any{"parentSessionId": parent.String()},
	})
	forkLineage := deskSessionLineage{reader: lineageTestReader{payload: fork}}
	if _, ok, err := forkLineage.ParentSession(context.Background(), tenant, child); err != nil || ok {
		t.Fatalf("fork lineage = ok=%v err=%v, want no delegation link", ok, err)
	}
}
