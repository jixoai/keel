package deskcu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSSEParserCommentsMultilineAndDispatch(t *testing.T) {
	stream := strings.Join([]string{
		": ping",
		"",
		"event: hello",
		"id: 0",
		`data: {"type":"hello","contract_version":1}`,
		"",
		"event: stop",
		"id: 7",
		`data: {"type":"stop",`,
		`data: "epoch":3}`,
		"",
		"event: window",
		"id: 8",
		`data: {"type":"window","seq":8,"window":{"window_id":1}}`,
		"",
	}, "\n") + "\n"
	parser := NewSSEParser(strings.NewReader(stream), SSELimits{})

	first, err := parser.Next()
	if err != nil {
		t.Fatal(err)
	}
	if first.Event != "hello" || first.ID != "0" || !strings.Contains(first.Data, "contract_version") {
		t.Fatalf("first = %+v", first)
	}
	second, err := parser.Next()
	if err != nil {
		t.Fatal(err)
	}
	if second.Event != "stop" || second.ID != "7" {
		t.Fatalf("second = %+v", second)
	}
	if second.Data != "{\"type\":\"stop\",\n\"epoch\":3}" {
		t.Fatalf("multi-line data = %q", second.Data)
	}
	third, err := parser.Next()
	if err != nil {
		t.Fatal(err)
	}
	if third.Event != "window" || third.ID != "8" {
		t.Fatalf("third = %+v", third)
	}
	if _, err := parser.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("end = %v, want EOF", err)
	}
}

func TestSSEParserCRLFAndLoneCR(t *testing.T) {
	for name, separator := range map[string]string{"crlf": "\r\n", "cr": "\r"} {
		t.Run(name, func(t *testing.T) {
			stream := "event: stop" + separator + "id: 4" + separator + `data: {"type":"stop"}` + separator + separator
			parser := NewSSEParser(strings.NewReader(stream), SSELimits{})
			frame, err := parser.Next()
			if err != nil {
				t.Fatal(err)
			}
			if frame.Event != "stop" || frame.ID != "4" || frame.Data != `{"type":"stop"}` {
				t.Fatalf("frame = %+v", frame)
			}
		})
	}
}

func TestSSEParserIgnoresIncompleteEventAtEOF(t *testing.T) {
	parser := NewSSEParser(strings.NewReader(`event: stop
id: 1
data: {"type":"stop"}`), SSELimits{})
	if _, err := parser.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("err = %v, want EOF (no blank-line dispatch)", err)
	}
}

func TestSSEParserBounds(t *testing.T) {
	t.Run("line", func(t *testing.T) {
		parser := NewSSEParser(strings.NewReader(strings.Repeat("x", 64)+"\n"), SSELimits{MaxLineBytes: 32})
		if _, err := parser.Next(); !errors.Is(err, ErrEventStreamTooLarge) {
			t.Fatalf("err = %v, want too large", err)
		}
	})
	t.Run("data", func(t *testing.T) {
		parser := NewSSEParser(strings.NewReader("data: "+strings.Repeat("x", 64)+"\n\n"), SSELimits{MaxDataBytes: 32})
		if _, err := parser.Next(); !errors.Is(err, ErrEventStreamTooLarge) {
			t.Fatalf("err = %v, want too large", err)
		}
	})
	t.Run("event", func(t *testing.T) {
		parser := NewSSEParser(strings.NewReader("event: stop\ndata: "+strings.Repeat("x", 64)+"\n\n"), SSELimits{MaxEventBytes: 32})
		if _, err := parser.Next(); !errors.Is(err, ErrEventStreamTooLarge) {
			t.Fatalf("err = %v, want too large", err)
		}
	})
}

func TestParseEventMalformedAndUnknown(t *testing.T) {
	if _, err := parseEvent(SSEFrame{Data: "{"}); !errors.Is(err, ErrEventStreamMalformed) {
		t.Fatalf("malformed = %v", err)
	}
	if _, err := parseEvent(SSEFrame{Data: `{"seq":1}`}); !errors.Is(err, ErrEventStreamMalformed) {
		t.Fatalf("missing type = %v", err)
	}
	event, err := parseEvent(SSEFrame{Event: "future", ID: "9", Data: `{"seq":9,"future_field":true}`})
	if err != nil {
		t.Fatal(err)
	}
	if event.Type != "future" || event.ID != "9" {
		t.Fatalf("unknown event = %+v", event)
	}
}

func TestBackoffGrowsAndJitterIsBounded(t *testing.T) {
	if got := growBackoff(time.Second, 30*time.Second); got != 2*time.Second {
		t.Fatalf("grow = %v", got)
	}
	if got := growBackoff(20*time.Second, 30*time.Second); got != 30*time.Second {
		t.Fatalf("grow cap = %v", got)
	}
	if got := jitteredBackoff(time.Second, 0, nil); got != time.Second {
		t.Fatalf("no jitter = %v", got)
	}
	if got := jitteredBackoff(time.Second, 0.2, func() float64 { return 0 }); got != 800*time.Millisecond {
		t.Fatalf("low jitter = %v", got)
	}
	if got := jitteredBackoff(time.Second, 0.2, func() float64 { return 1 }); got != 1200*time.Millisecond {
		t.Fatalf("high jitter = %v", got)
	}
}

func eventStreamClient(t *testing.T, server *httptest.Server) *EventStreamClient {
	t.Helper()
	client, err := NewEventStreamClient(EventStreamOptions{
		BaseURL:        server.URL,
		Token:          StaticToken("desk-secret-token"),
		IdleTimeout:    time.Second,
		InitialBackoff: 5 * time.Millisecond,
		MaxBackoff:     10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func writeSSE(t *testing.T, w http.ResponseWriter, frames ...string) {
	t.Helper()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Desk-CU-Contract", "1")
	w.WriteHeader(http.StatusOK)
	for _, frame := range frames {
		if _, err := io.WriteString(w, frame); err != nil {
			return
		}
	}
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

func writeDeskHealth(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Desk-CU-Contract", "1")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `{"ok":true,"contract_version":1,"server_version":"0.1.0","stopped":false,"auth":"required"}`)
}

func TestEventStreamRunDeliversAndSendsHeaders(t *testing.T) {
	var mu sync.Mutex
	var headers []http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		mu.Lock()
		headers = append(headers, r.Header.Clone())
		mu.Unlock()
		writeSSE(t, w,
			"event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1,\"resume\":false}\n\n",
			"event: stop\nid: 7\ndata: {\"type\":\"stop\",\"seq\":7,\"reason\":\"user\",\"epoch\":3}\n\n",
		)
		<-r.Context().Done()
	}))
	defer server.Close()
	client := eventStreamClient(t, server)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	var events []Event
	go func() {
		done <- client.Run(ctx, "", func(event Event) {
			events = append(events, event)
			if event.Type == EventStop {
				cancel()
			}
		})
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if len(events) != 2 || events[0].Type != EventHello || events[1].Type != EventStop {
		t.Fatalf("events = %+v", events)
	}
	if events[1].Reason != "user" || events[1].Epoch != 3 {
		t.Fatalf("stop = %+v", events[1])
	}
	mu.Lock()
	first := headers[0]
	mu.Unlock()
	if first.Get("Authorization") != "Bearer desk-secret-token" {
		t.Fatalf("authorization = %q", first.Get("Authorization"))
	}
	if first.Get("Accept") != "text/event-stream" {
		t.Fatalf("accept = %q", first.Get("Accept"))
	}
	if first.Get("Desk-CU-Contract") != "1" {
		t.Fatalf("contract header = %q", first.Get("Desk-CU-Contract"))
	}
	status := client.Status()
	if status.LastEventID != "7" || status.Events < 2 || status.Connected {
		t.Fatalf("status = %+v", status)
	}
}

func TestEventStreamReconnectUsesLastEventID(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	var lastIDs []string
	second := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		mu.Lock()
		requests++
		lastIDs = append(lastIDs, r.Header.Get("Last-Event-ID"))
		current := requests
		mu.Unlock()
		if current == 1 {
			writeSSE(t, w,
				"event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1}\n\n",
				"event: window\nid: 5\ndata: {\"type\":\"window\",\"seq\":5}\n\n",
			)
			return
		}
		writeSSE(t, w, "event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1,\"resume\":true}\n\n")
		close(second)
		<-r.Context().Done()
	}))
	defer server.Close()
	client := eventStreamClient(t, server)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	resumed := make(chan struct{}, 1)
	go func() {
		done <- client.Run(ctx, "", func(event Event) {
			if event.Type == EventHello && event.Resume {
				select {
				case resumed <- struct{}{}:
				default:
				}
			}
		})
	}()
	select {
	case <-second:
	case <-time.After(3 * time.Second):
		t.Fatal("stream did not reconnect")
	}
	select {
	case <-resumed:
	case <-time.After(3 * time.Second):
		t.Fatal("hello resume was not surfaced")
	}
	cancel()
	<-done

	mu.Lock()
	defer mu.Unlock()
	if len(lastIDs) < 2 {
		t.Fatalf("requests = %d", len(lastIDs))
	}
	if lastIDs[0] != "" {
		t.Fatalf("first Last-Event-ID = %q, want empty", lastIDs[0])
	}
	if lastIDs[1] != "5" {
		t.Fatalf("second Last-Event-ID = %q, want 5", lastIDs[1])
	}
	if status := client.Status(); status.Reconnects < 1 {
		t.Fatalf("status = %+v", status)
	}
}

func TestEventStreamGapClearsResumeCursor(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	var lastIDs []string
	second := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		mu.Lock()
		requests++
		lastIDs = append(lastIDs, r.Header.Get("Last-Event-ID"))
		current := requests
		mu.Unlock()
		if current == 1 {
			writeSSE(t, w, "event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1,\"gap\":true}\n\n")
			return
		}
		writeSSE(t, w, "event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1}\n\n")
		close(second)
		<-r.Context().Done()
	}))
	defer server.Close()
	client := eventStreamClient(t, server)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	var gapSeen bool
	go func() {
		done <- client.Run(ctx, "9", func(event Event) {
			if event.Type == EventHello && event.Gap {
				gapSeen = true
			}
		})
	}()
	select {
	case <-second:
	case <-time.After(3 * time.Second):
		t.Fatal("stream did not reconnect after gap")
	}
	cancel()
	<-done
	if !gapSeen {
		t.Fatal("hello gap was not surfaced")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(lastIDs) < 2 || lastIDs[1] != "" {
		t.Fatalf("Last-Event-ID after gap = %+v, want empty", lastIDs)
	}
	if status := client.Status(); !status.Gap {
		t.Fatalf("status = %+v", status)
	}
}

func TestEventStream401StopsWithoutReconnectOrTokenLeak(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		mu.Lock()
		requests++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"ok":false,"error":{"code":"unauthenticated","message":"missing bearer"}}`)
	}))
	defer server.Close()
	client := eventStreamClient(t, server)
	err := client.Run(context.Background(), "", func(Event) {})
	if !IsAuthMissing(err) {
		t.Fatalf("err = %v, want auth missing", err)
	}
	if strings.Contains(err.Error(), "desk-secret-token") {
		t.Fatal("error leaked the bearer token")
	}
	mu.Lock()
	defer mu.Unlock()
	if requests != 1 {
		t.Fatalf("requests = %d, want 1 (no stale-token retry)", requests)
	}
	if status := client.Status(); !status.AuthFailed || status.Reconnects != 0 {
		t.Fatalf("status = %+v", status)
	}
}

func TestEventStreamRedirectIsRefused(t *testing.T) {
	var targetHits int
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits++
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer source.Close()
	client := eventStreamClient(t, source)
	err := client.Run(context.Background(), "", func(Event) {})
	if !errors.Is(err, ErrEventStreamRedirect) {
		t.Fatalf("err = %v, want redirect refusal", err)
	}
	if targetHits != 0 {
		t.Fatalf("redirect target hit %d times", targetHits)
	}
}

func TestEventStreamIdleTimeoutReconnects(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	reconnected := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		mu.Lock()
		requests++
		current := requests
		mu.Unlock()
		writeSSE(t, w, "event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1}\n\n")
		if current >= 2 {
			close(reconnected)
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	client, err := NewEventStreamClient(EventStreamOptions{
		BaseURL:        server.URL,
		Token:          StaticToken("desk-secret-token"),
		IdleTimeout:    80 * time.Millisecond,
		InitialBackoff: 5 * time.Millisecond,
		MaxBackoff:     10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, "", func(Event) {}) }()
	select {
	case <-reconnected:
	case <-time.After(3 * time.Second):
		t.Fatal("stream did not reconnect after idle timeout")
	}
	cancel()
	<-done
	if status := client.Status(); status.Reconnects < 1 {
		t.Fatalf("status = %+v", status)
	}
}

func TestEventStreamErrorEventIsSurfacedAndReconnects(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	second := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		mu.Lock()
		requests++
		current := requests
		mu.Unlock()
		if current == 1 {
			writeSSE(t, w,
				"event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1}\n\n",
				"event: error\ndata: {\"type\":\"error\",\"code\":\"event_overrun\",\"message\":\"queue overflow\"}\n\n",
			)
			return
		}
		writeSSE(t, w, "event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1}\n\n")
		close(second)
		<-r.Context().Done()
	}))
	defer server.Close()
	client := eventStreamClient(t, server)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, "", func(Event) {}) }()
	select {
	case <-second:
	case <-time.After(3 * time.Second):
		t.Fatal("stream did not reconnect after error event")
	}
	cancel()
	<-done
	status := client.Status()
	if !strings.Contains(status.LastError, "event_overrun") {
		t.Fatalf("status = %+v", status)
	}
}

func TestEventStreamMalformedFrameReconnects(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	second := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		mu.Lock()
		requests++
		current := requests
		mu.Unlock()
		if current == 1 {
			writeSSE(t, w, "event: hello\nid: 0\ndata: {broken json\n\n")
			return
		}
		writeSSE(t, w, "event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1}\n\n")
		close(second)
		<-r.Context().Done()
	}))
	defer server.Close()
	client := eventStreamClient(t, server)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, "", func(Event) {}) }()
	select {
	case <-second:
	case <-time.After(3 * time.Second):
		t.Fatal("stream did not reconnect after malformed frame")
	}
	cancel()
	<-done
	if status := client.Status(); !strings.Contains(status.LastError, "malformed") {
		t.Fatalf("status = %+v", status)
	}
}

func TestEventStreamContractVersionRefused(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Desk-CU-Contract", "2")
		_, _ = io.WriteString(w, "event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":2}\n\n")
	}))
	defer server.Close()
	client := eventStreamClient(t, server)
	err := client.Run(context.Background(), "", func(Event) {})
	if !errors.Is(err, ErrEventStreamContract) {
		t.Fatalf("err = %v, want contract refusal", err)
	}
}

func TestEnvironmentEventStreamRequiresEndpointThenToken(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("DESK_CU_ENDPOINT", "")
	t.Setenv("DESK_CU_TOKEN", "desk-secret-token")
	t.Setenv("DESK_CU_TOKEN_FILE", "")

	// A token without an endpoint is not "configured": the token must not be
	// read before discovery succeeds.
	if client, configured, err := NewEnvironmentEventStream(EventStreamOptions{}); configured || err != nil || client != nil {
		t.Fatalf("configured=%v err=%v client=%v", configured, err, client)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	t.Setenv("DESK_CU_ENDPOINT", server.URL)
	client, configured, err := NewEnvironmentEventStream(EventStreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !configured || client == nil {
		t.Fatalf("configured=%v client=%v", configured, client)
	}
	if status := client.Status(); status.AuthFailed {
		t.Fatalf("status = %+v", status)
	}
}

func TestEventStreamRefusesNonLoopback(t *testing.T) {
	if _, err := NewEventStreamClient(EventStreamOptions{BaseURL: "http://10.0.0.5:51342"}); err == nil {
		t.Fatal("non-loopback endpoint accepted")
	}
	if _, err := NewEventStreamClient(EventStreamOptions{BaseURL: "https://127.0.0.1:51342"}); err == nil {
		t.Fatal("https endpoint accepted")
	}
}

func TestEventStreamErrorMessageRedactsToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":{"code":"permission_denied","message":"missing scope"}}`)
	}))
	defer server.Close()
	client, err := NewEventStreamClient(EventStreamOptions{
		BaseURL: server.URL,
		Token:   StaticToken("super-secret-token"),
	})
	if err != nil {
		t.Fatal(err)
	}
	runErr := client.Run(context.Background(), "", func(Event) {})
	if runErr == nil {
		t.Fatal("403 accepted")
	}
	if strings.Contains(runErr.Error(), "super-secret-token") || strings.Contains(client.Status().LastError, "super-secret-token") {
		t.Fatal("token leaked into an error/status")
	}
	if !IsPermissionDenied(runErr) {
		t.Fatalf("err = %v, want permission denied", runErr)
	}
}

func TestSSEParserRetryFieldIgnored(t *testing.T) {
	stream := fmt.Sprintf("retry: 100\nevent: hello\ndata: {\"type\":\"hello\"}\n\n")
	parser := NewSSEParser(strings.NewReader(stream), SSELimits{})
	frame, err := parser.Next()
	if err != nil {
		t.Fatal(err)
	}
	if frame.Event != "hello" || frame.Data != `{"type":"hello"}` {
		t.Fatalf("frame = %+v", frame)
	}
}

func TestSSEParserIDOnlyCursorAndLeadingNewline(t *testing.T) {
	parser := NewSSEParser(strings.NewReader("id: 12\n\nevent: stop\ndata:\ndata: x\n\n"), SSELimits{})
	idOnly, err := parser.Next()
	if err != nil {
		t.Fatal(err)
	}
	if idOnly.ID != "12" || idOnly.Data != "" {
		t.Fatalf("id-only frame = %+v", idOnly)
	}
	frame, err := parser.Next()
	if err != nil {
		t.Fatal(err)
	}
	if frame.Data != "\nx" {
		t.Fatalf("leading newline data = %q", frame.Data)
	}
}

func TestValidEventID(t *testing.T) {
	for _, value := range []string{"0", "42", "9223372036854775807"} {
		if !validEventID(value) {
			t.Fatalf("%q rejected", value)
		}
	}
	for _, value := range []string{"", "-1", "abc", "1.5", " 1x "} {
		if validEventID(value) {
			t.Fatalf("%q accepted", value)
		}
	}
}

func TestEventStreamRediscoversEndpointOnReconnect(t *testing.T) {
	var mu sync.Mutex
	discoveries := 0
	var oldEventRequests int
	var newLastIDs []string
	newEvent := make(chan struct{})

	oldServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		mu.Lock()
		oldEventRequests++
		mu.Unlock()
		writeSSE(t, w,
			"event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1}\n\n",
			"event: window\nid: 5\ndata: {\"type\":\"window\",\"seq\":5}\n\n",
		)
	}))
	defer oldServer.Close()

	newServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		mu.Lock()
		newLastIDs = append(newLastIDs, r.Header.Get("Last-Event-ID"))
		mu.Unlock()
		writeSSE(t, w, "event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1,\"resume\":true}\n\n")
		close(newEvent)
		<-r.Context().Done()
	}))
	defer newServer.Close()

	client, err := NewEventStreamClient(EventStreamOptions{
		Discover: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			discoveries++
			if discoveries == 1 {
				return oldServer.URL, nil
			}
			return newServer.URL, nil
		},
		Token:          StaticToken("desk-secret-token"),
		IdleTimeout:    time.Second,
		HealthTimeout:  time.Second,
		InitialBackoff: 5 * time.Millisecond,
		MaxBackoff:     10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, "", func(Event) {}) }()
	select {
	case <-newEvent:
	case <-time.After(3 * time.Second):
		t.Fatal("the stream did not move to the rediscovered endpoint")
	}
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if oldEventRequests != 1 {
		t.Fatalf("old endpoint event requests = %d", oldEventRequests)
	}
	if len(newLastIDs) == 0 || newLastIDs[0] != "5" {
		t.Fatalf("new endpoint Last-Event-ID = %+v", newLastIDs)
	}
}

func TestEventStreamStaleEndpointDoesNotLeakBearer(t *testing.T) {
	var mu sync.Mutex
	healthRequests := 0
	bearerSeen := 0
	nonDesk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		healthRequests++
		if r.Header.Get("Authorization") != "" {
			bearerSeen++
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"contract_version":1,"auth":"required"}`)
	}))
	defer nonDesk.Close()
	client, err := NewEventStreamClient(EventStreamOptions{
		BaseURL: nonDesk.URL, Token: StaticToken("super-secret-token"),
		HealthTimeout: 100 * time.Millisecond, InitialBackoff: 5 * time.Millisecond, MaxBackoff: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	err = client.Run(ctx, "", func(Event) {})
	if err == nil {
		t.Fatal("a non-Desk endpoint was accepted")
	}
	mu.Lock()
	defer mu.Unlock()
	if healthRequests == 0 {
		t.Fatal("the health probe was not attempted")
	}
	if bearerSeen != 0 {
		t.Fatalf("a Bearer was sent to a non-Desk endpoint %d times", bearerSeen)
	}
	if strings.Contains(client.Status().LastError, "super-secret-token") {
		t.Fatal("token leaked into status")
	}
}

func TestEventStreamHealthIdentityMismatch(t *testing.T) {
	nonDesk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"contract_version":1,"server_version":"not-desk","auth":"optional"}`)
	}))
	defer nonDesk.Close()
	client, err := NewEventStreamClient(EventStreamOptions{
		BaseURL: nonDesk.URL, Token: StaticToken("desk-secret-token"), HealthTimeout: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err = client.Run(ctx, "", func(Event) {})
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		// A context timeout is expected because identity mismatch is retried.
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(client.Status().LastError, "health probe") {
		t.Fatalf("status = %+v", client.Status())
	}
}

func TestEventStreamInvalidCursorIsNotSent(t *testing.T) {
	var mu sync.Mutex
	var lastIDs []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		mu.Lock()
		lastIDs = append(lastIDs, r.Header.Get("Last-Event-ID"))
		mu.Unlock()
		writeSSE(t, w, "event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1}\n\n")
		<-r.Context().Done()
	}))
	defer server.Close()
	client := eventStreamClient(t, server)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, "not-a-number", func(Event) {}) }()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := len(lastIDs)
		mu.Unlock()
		if got > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if len(lastIDs) == 0 || lastIDs[0] != "" {
		t.Fatalf("Last-Event-ID = %+v, want empty", lastIDs)
	}
}

func TestResolveTaskIDPrecedence(t *testing.T) {
	t.Setenv("DESK_CU_TASK_ID", "env-task")
	ctx := WithTaskID(context.Background(), "ctx-task")
	if got := ResolveTaskID(ctx, json.RawMessage(`{"command":{"task_id":"arg-task"}}`)); got != "arg-task" {
		t.Fatalf("argument task id = %q", got)
	}
	if got := ResolveTaskID(ctx, json.RawMessage(`{"command":{}}`)); got != "ctx-task" {
		t.Fatalf("context task id = %q", got)
	}
	if got := ResolveTaskID(context.Background(), json.RawMessage(`{"command":{}}`)); got != "env-task" {
		t.Fatalf("env task id = %q", got)
	}
	if got := ResolveTaskID(context.Background(), json.RawMessage(`{"not":"a command"}`)); got != "env-task" {
		t.Fatalf("fallback task id = %q", got)
	}
}

func TestReadOnlyCommand(t *testing.T) {
	for _, name := range []string{"observe.capture", "observe.ax_read", "meta.capabilities", "META.wait"} {
		if !ReadOnlyCommand(name) {
			t.Fatalf("%q was not read-only", name)
		}
	}
	for _, name := range []string{"act.vision.click", "act.ax.set_text", "", "batch_run"} {
		if ReadOnlyCommand(name) {
			t.Fatalf("%q was read-only", name)
		}
	}
}

type countingToken struct{ calls *int }

func (c countingToken) Token(context.Context) (string, error) {
	*c.calls++
	return "desk-secret-token", nil
}

func TestEnvironmentEventStreamValidatesExplicitEndpointBeforeToken(t *testing.T) {
	calls := 0
	client, configured, err := NewEnvironmentEventStream(EventStreamOptions{
		BaseURL: "https://127.0.0.1:51342",
		Token:   countingToken{calls: &calls},
	})
	if err == nil {
		t.Fatal("an invalid explicit endpoint was accepted")
	}
	if configured || client != nil {
		t.Fatalf("configured=%v client=%v", configured, client)
	}
	if calls != 0 {
		t.Fatalf("the token was read before endpoint validation (%d calls)", calls)
	}
}

func TestHealthProbeTimeoutRetries(t *testing.T) {
	var mu sync.Mutex
	healthRequests := 0
	bearerSeen := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/events" {
			mu.Lock()
			if r.Header.Get("Authorization") != "" {
				bearerSeen++
			}
			mu.Unlock()
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		healthRequests++
		if r.Header.Get("Authorization") != "" {
			bearerSeen++
		}
		mu.Unlock()
		<-r.Context().Done()
	}))
	defer server.Close()
	client, err := NewEventStreamClient(EventStreamOptions{
		BaseURL: server.URL, Token: StaticToken("desk-secret-token"),
		HealthTimeout: 40 * time.Millisecond, InitialBackoff: 5 * time.Millisecond, MaxBackoff: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	err = client.Run(ctx, "", func(Event) {})
	if err == nil {
		t.Fatal("a hung health probe returned success")
	}
	mu.Lock()
	defer mu.Unlock()
	if healthRequests < 2 {
		t.Fatalf("health requests = %d, want retries after timeout", healthRequests)
	}
	if bearerSeen != 0 {
		t.Fatalf("a Bearer was sent before a successful health probe (%d)", bearerSeen)
	}
}

func TestHealth404RediscoversEndpoint(t *testing.T) {
	var mu sync.Mutex
	discoveries := 0
	var oldBearer int
	newEvent := make(chan struct{})
	oldServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if r.Header.Get("Authorization") != "" {
			oldBearer++
		}
		mu.Unlock()
		http.NotFound(w, r)
	}))
	defer oldServer.Close()
	newServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cu/v1/health" {
			writeDeskHealth(t, w)
			return
		}
		writeSSE(t, w, "event: hello\nid: 0\ndata: {\"type\":\"hello\",\"contract_version\":1}\n\n")
		select {
		case newEvent <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer newServer.Close()
	client, err := NewEventStreamClient(EventStreamOptions{
		Discover: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			discoveries++
			if discoveries == 1 {
				return oldServer.URL, nil
			}
			return newServer.URL, nil
		},
		Token: StaticToken("desk-secret-token"), HealthTimeout: time.Second,
		InitialBackoff: 5 * time.Millisecond, MaxBackoff: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, "", func(Event) {}) }()
	select {
	case <-newEvent:
	case <-time.After(3 * time.Second):
		t.Fatal("the health 404 did not trigger rediscovery")
	}
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if oldBearer != 0 {
		t.Fatalf("the 404 endpoint received a Bearer %d times", oldBearer)
	}
}

func TestHealthShapeOnlyFakeIsRejected(t *testing.T) {
	var mu sync.Mutex
	bearerSeen := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if r.Header.Get("Authorization") != "" {
			bearerSeen++
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		// Complete, plausible JSON but no Desk-CU-Contract response header.
		_, _ = io.WriteString(w, `{"ok":true,"contract_version":1,"server_version":"0.1.0","stopped":false,"auth":"required"}`)
	}))
	defer server.Close()
	client, err := NewEventStreamClient(EventStreamOptions{
		BaseURL: server.URL, Token: StaticToken("desk-secret-token"),
		HealthTimeout: 40 * time.Millisecond, InitialBackoff: 5 * time.Millisecond, MaxBackoff: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	_ = client.Run(ctx, "", func(Event) {})
	mu.Lock()
	defer mu.Unlock()
	if bearerSeen != 0 {
		t.Fatalf("a shape-only fake received a Bearer %d times", bearerSeen)
	}
	if !strings.Contains(client.Status().LastError, "health") {
		t.Fatalf("status = %+v", client.Status())
	}
}

type blockingHealthBody struct {
	closed chan struct{}
	once   sync.Once
}

func (b *blockingHealthBody) Read([]byte) (int, error) {
	<-b.closed
	return 0, io.EOF
}

func (b *blockingHealthBody) Close() error {
	b.once.Do(func() { close(b.closed) })
	return nil
}

func TestReadBoundedBodyTimeoutWaitsForReader(t *testing.T) {
	body := &blockingHealthBody{closed: make(chan struct{})}
	start := time.Now()
	raw := readBoundedBody(body, 1024, 20*time.Millisecond)
	if len(raw) != 0 {
		t.Fatalf("raw = %q", raw)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("readBoundedBody took %v", elapsed)
	}
}

// stubbornHealthBody's Close never unblocks Read. readBoundedBody must still
// return within its own timeout; the one parked reader goroutine is the
// documented residual, never an unbounded caller wait.
type stubbornHealthBody struct{ block chan struct{} }

func (b *stubbornHealthBody) Read([]byte) (int, error) { <-b.block; return 0, io.EOF }
func (*stubbornHealthBody) Close() error               { return nil }

func TestReadBoundedBodyUncooperativeCloseReturns(t *testing.T) {
	body := &stubbornHealthBody{block: make(chan struct{})}
	start := time.Now()
	if raw := readBoundedBody(body, 1024, 20*time.Millisecond); len(raw) != 0 {
		t.Fatalf("raw = %q", raw)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("readBoundedBody waited unbounded on a non-conforming body: %v", elapsed)
	}
}
