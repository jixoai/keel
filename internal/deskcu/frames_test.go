package deskcu

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type frameServer struct {
	mu       sync.Mutex
	requests []string
	auth     []string
	server   *httptest.Server
}

func newFrameServer(t *testing.T, handler http.HandlerFunc) *frameServer {
	t.Helper()
	fixture := &frameServer{}
	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixture.mu.Lock()
		fixture.requests = append(fixture.requests, r.URL.RequestURI())
		fixture.auth = append(fixture.auth, r.Header.Get("Authorization"))
		fixture.mu.Unlock()
		handler(w, r)
	}))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func (f *frameServer) client(t *testing.T, token string) *HTTPClient {
	t.Helper()
	client, err := New(Options{BaseURL: f.server.URL, Token: StaticToken(token), HTTPClient: f.server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestSnapshotFrameReadsMetadata(t *testing.T) {
	fixture := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cu/v1/snapshots/snap_1" || r.URL.Query().Get("frame") != "file" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"snapshot_id":"snap_1","frame":{"mode":"file","mime":"image/png","width":10,"height":5,"bytes":16,"sha256":"abc","url":"http://127.0.0.1/frames/snap_1"}}`)
	})
	client := fixture.client(t, "desk-token")
	frame, err := client.SnapshotFrame(context.Background(), "snap_1")
	if err != nil {
		t.Fatal(err)
	}
	if frame.Mime != "image/png" || frame.Width != 10 || frame.Height != 5 || frame.Bytes != 16 || frame.SHA256 != "abc" {
		t.Fatalf("frame = %+v", frame)
	}
	if len(fixture.auth) != 1 || fixture.auth[0] != "Bearer desk-token" {
		t.Fatalf("auth = %+v", fixture.auth)
	}
	if len(fixture.requests) != 1 || fixture.requests[0] != "/cu/v1/snapshots/snap_1?frame=file" {
		t.Fatalf("requests = %+v", fixture.requests)
	}
}

func TestOpenFrameStreamsBytes(t *testing.T) {
	payload := []byte("frame-bytes")
	fixture := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cu/v1/frames/snap_1" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(payload)
	})
	client := fixture.client(t, "desk-token")
	body, err := client.OpenFrame(context.Background(), "snap_1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = body.Close() }()
	got, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("body = %q", got)
	}
	if len(fixture.auth) != 1 || fixture.auth[0] != "Bearer desk-token" {
		t.Fatalf("auth = %+v", fixture.auth)
	}
}

func TestOpenFrameRejectsInvalidSnapshotIDBeforeRequest(t *testing.T) {
	fixture := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	client := fixture.client(t, "desk-token")
	for _, id := range []string{"", "../secret", "snap/1", "snap\n1"} {
		if _, err := client.OpenFrame(context.Background(), id); err == nil {
			t.Fatalf("snapshot id %q was accepted", id)
		}
	}
	if len(fixture.requests) != 0 {
		t.Fatalf("invalid ids reached the server: %+v", fixture.requests)
	}
}

func TestOpenFrameReturnsDeskErrorWithoutToken(t *testing.T) {
	fixture := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusGone)
		_, _ = io.WriteString(w, `{"error":{"code":"stale_snapshot","message":"snapshot expired"}}`)
	})
	client := fixture.client(t, "super-secret-token")
	_, err := client.OpenFrame(context.Background(), "snap_1")
	if err == nil {
		t.Fatal("stale snapshot accepted")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "stale_snapshot" {
		t.Fatalf("error = %v, want the Desk error code", err)
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Fatal("error leaked the bearer token")
	}
}

func TestOpenFrameRejectsOversizeContentLength(t *testing.T) {
	fixture := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconvItoa(maxFrameBytes+1))
		w.WriteHeader(http.StatusOK)
	})
	client := fixture.client(t, "desk-token")
	_, err := client.OpenFrame(context.Background(), "snap_1")
	if err == nil {
		t.Fatal("oversize frame accepted")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "frame_too_large" {
		t.Fatalf("error = %v, want frame_too_large", err)
	}
}

func TestFrameCallsFailClosedWithoutToken(t *testing.T) {
	fixture := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	client := fixture.client(t, "")
	if _, err := client.SnapshotFrame(context.Background(), "snap_1"); !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("snapshot error = %v, want ErrAuthMissing", err)
	}
	if _, err := client.OpenFrame(context.Background(), "snap_1"); !errors.Is(err, ErrAuthMissing) {
		t.Fatalf("frame error = %v, want ErrAuthMissing", err)
	}
	if len(fixture.requests) != 0 {
		t.Fatalf("an unpaired client reached the server: %+v", fixture.requests)
	}
}

func strconvItoa(value int) string {
	const digits = "0123456789"
	if value == 0 {
		return "0"
	}
	var buffer [20]byte
	index := len(buffer)
	for value > 0 {
		index--
		buffer[index] = digits[value%10]
		value /= 10
	}
	return string(buffer[index:])
}

func TestFrameCallsPreserveContextCancellation(t *testing.T) {
	fixture := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = io.WriteString(w, `{"ok":true,"snapshot_id":"snap_1","frame":{"mode":"file","mime":"image/png","width":1,"height":1,"bytes":1,"sha256":"abc"}}`)
	})
	client := fixture.client(t, "desk-token")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.SnapshotFrame(ctx, "snap_1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("snapshot error = %v, want context.Canceled", err)
	}
	if _, err := client.OpenFrame(ctx, "snap_1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("frame error = %v, want context.Canceled", err)
	}
}

func TestFrameCallsPreserveContextDeadline(t *testing.T) {
	fixture := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	client := fixture.client(t, "desk-token")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := client.SnapshotFrame(ctx, "snap_1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("snapshot error = %v, want context.DeadlineExceeded", err)
	}
	if _, err := client.OpenFrame(ctx, "snap_1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("frame error = %v, want context.DeadlineExceeded", err)
	}
}

func TestFrameCallsRejectDotSegments(t *testing.T) {
	fixture := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	client := fixture.client(t, "desk-token")
	for _, id := range []string{".", ".."} {
		if _, err := client.SnapshotFrame(context.Background(), id); err == nil {
			t.Fatalf("snapshot id %q was accepted", id)
		}
		if _, err := client.OpenFrame(context.Background(), id); err == nil {
			t.Fatalf("frame id %q was accepted", id)
		}
	}
	if len(fixture.requests) != 0 {
		t.Fatalf("dot snapshot ids reached the server: %+v", fixture.requests)
	}
}

func TestLimitedFrameBodyReportsOverflow(t *testing.T) {
	body := &limitedFrameBody{body: io.NopCloser(strings.NewReader("abcd")), remaining: 3}
	_, err := io.ReadAll(body)
	if err == nil {
		t.Fatal("overflowing frame body returned no error")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "frame_too_large" {
		t.Fatalf("error = %v, want frame_too_large", err)
	}
}

func TestOpenFrameRejectsNonImageContentType(t *testing.T) {
	fixture := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	client := fixture.client(t, "desk-token")
	if _, err := client.OpenFrame(context.Background(), "snap_1"); err == nil {
		t.Fatal("non-image frame content type was accepted")
	}
}

func TestSnapshotFrameUnauthenticatedRetainsCodeWithoutToken(t *testing.T) {
	fixture := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"code":"unauthenticated","message":"missing bearer"}}`)
	})
	client := fixture.client(t, "super-secret-token")
	_, err := client.SnapshotFrame(context.Background(), "snap_1")
	if err == nil {
		t.Fatal("401 accepted")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "unauthenticated" {
		t.Fatalf("error = %v, want unauthenticated", err)
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Fatal("error leaked the bearer token")
	}
}

func TestFrameRedirectIsRefused(t *testing.T) {
	targetHits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits++
		_, _ = io.WriteString(w, "redirected")
	}))
	defer target.Close()
	source := newFrameServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	})
	client, err := New(Options{BaseURL: source.server.URL, Token: StaticToken("desk-token")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.OpenFrame(context.Background(), "snap_1"); err == nil {
		t.Fatal("redirect was followed")
	}
	if targetHits != 0 {
		t.Fatalf("redirect target was hit %d times", targetHits)
	}
}
