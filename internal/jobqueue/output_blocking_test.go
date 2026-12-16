package jobqueue

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/bashbridge"
	"github.com/jixoai/keel/internal/store"
)

// blockingUploader models an upload stuck in a store write: it drains the pipe
// like blob.Uploader does, then ignores its context until the test releases it.
type blockingUploader struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingUploader) Put(ctx context.Context, tenantID uuid.UUID, mime string, r io.Reader) (store.BlobMeta, error) {
	_, _ = io.Copy(io.Discard, r)
	b.once.Do(func() { close(b.started) })
	<-b.release
	return store.BlobMeta{}, errors.New("test: uploader released")
}

func TestOutputSinkCloseAbandonsBlockedUploadOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	uploader := &blockingUploader{started: make(chan struct{}), release: make(chan struct{})}
	defer close(uploader.release)
	sink := newOutputSink(ctx, uploader, uuid.New(), bashbridge.New(bashbridge.Config{}).NewBounded())
	if _, err := sink.Write([]byte("blocked upload output")); err != nil {
		t.Fatalf("write: %v", err)
	}

	done := make(chan Output, 1)
	go func() { done <- sink.Close() }()
	select {
	case <-uploader.started:
	case <-time.After(2 * time.Second):
		t.Fatal("uploader never reached its blocked state")
	}
	cancel()
	select {
	case out := <-done:
		if out.Error == "" || !strings.Contains(out.Error, context.Canceled.Error()) {
			t.Fatalf("output error = %q, want the canceled upload error", out.Error)
		}
		if !out.Truncated {
			t.Fatal("blocked upload output was not marked truncated")
		}
		if out.BlobID != nil {
			t.Fatal("blocked upload reported a blob id")
		}
		if out.Head != "blocked upload output" {
			t.Fatalf("bounded head = %q", out.Head)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Close blocked on a stuck uploader after the upload context was canceled")
	}
}
