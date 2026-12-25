package layerfs

// Close-vs-write tests for issue #108 item 8: the layerfs store is the file
// plugin's byte layer and its Close used to be advisory (PutFile never checked
// it, PutStatus/Collect checked only before their long work, RetainBatch wrote
// the journal after close, and Collect's compact reopened the journal). These
// tests pin the real gate: no visible object and no journal write after Close
// returns, with the typed unavailable error and no panic under -race.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// blockingReader blocks its first Read until released. A Put whose reader is
// blocked has already spooled its temp object but has not reached the commit
// point when Close runs.
type blockingReader struct {
	started sync.Once
	ready   chan struct{}
	release chan struct{}
	data    []byte
}

func newBlockingReader(data []byte) *blockingReader {
	return &blockingReader{
		ready:   make(chan struct{}),
		release: make(chan struct{}),
		data:    data,
	}
}

func (r *blockingReader) Read(p []byte) (int, error) {
	r.started.Do(func() { close(r.ready) })
	<-r.release
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func assertJournalClosed(t *testing.T, store *Store) {
	t.Helper()
	store.refs.mu.Lock()
	defer store.refs.mu.Unlock()
	if !store.refs.closed {
		t.Fatal("refs index is not marked closed")
	}
	if store.refs.journal != nil {
		t.Fatal("refs journal was reopened after close")
	}
}

func TestCloseGateRejectsInFlightPut(t *testing.T) {
	store := newTestStore(t, Options{})
	reader := newBlockingReader([]byte("written after close"))
	result := make(chan error, 1)
	go func() {
		_, _, err := store.Put(reader)
		result <- err
	}()
	<-reader.ready

	// Close must not wait for the spooling reader: the commit point is gated,
	// not the read. The Put then observes the closed gate and must not create
	// an object.
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	close(reader.release)
	err := <-result
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("in-flight put after close = %v, want ErrUnavailable", err)
	}
	if used := store.UsageBytes(); used != 0 {
		t.Fatalf("usage after refused put = %d, want 0", used)
	}
	if entries, err := os.ReadDir(filepath.Join(store.Root(), ".tmp")); err != nil {
		t.Fatalf("read temp dir: %v", err)
	} else if len(entries) != 0 {
		t.Fatalf("temp objects left behind after a refused put: %v", entries)
	}
	assertJournalClosed(t, store)
}

func TestClosedStoreRejectsEveryWrite(t *testing.T) {
	store := newTestStore(t, Options{})
	hash, _, err := store.Put(bytes.NewReader([]byte("before close")))
	if err != nil {
		t.Fatal(err)
	}
	ref := Ref{Session: "session-a", Seq: 1}
	if _, err := store.Retain(hash, ref); err != nil {
		t.Fatal(err)
	}
	journalPath := filepath.Join(store.Root(), "refs.log")
	before, err := os.ReadFile(journalPath)
	if err != nil {
		t.Fatalf("read journal before close: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	external := filepath.Join(t.TempDir(), "after-close.txt")
	if err := os.WriteFile(external, []byte("after close"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries := []RefEntry{{Hash: hash, Ref: Ref{Session: "session-b", Seq: 2}}}

	writes := []struct {
		name string
		call func() error
	}{
		{"Put", func() error { _, _, err := store.Put(bytes.NewReader([]byte("after close"))); return err }},
		{"PutStatus", func() error {
			_, err := store.PutStatus(bytes.NewReader([]byte("after close")))
			return err
		}},
		{"PutFile", func() error { _, err := store.PutFile(external); return err }},
		{"Collect", func() error { _, err := store.Collect(time.Nanosecond); return err }},
		{"Retain", func() error { _, err := store.Retain(hash, Ref{Session: "session-b", Seq: 2}); return err }},
		{"RetainBatch", func() error { _, err := store.RetainBatch(entries); return err }},
		{"Release", func() error { _, err := store.Release(hash, ref); return err }},
		{"ReleaseSession", func() error { _, err := store.ReleaseSession("session-a"); return err }},
	}
	for _, write := range writes {
		if err := write.call(); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s after close = %v, want ErrUnavailable", write.name, err)
		}
	}

	after, err := os.ReadFile(journalPath)
	if err != nil {
		t.Fatalf("read journal after refused writes: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("refs journal changed after close:\nbefore=%q\nafter=%q", before, after)
	}
	// The refused ref mutations must not have changed the in-memory index
	// either: requireOpenLocked runs before the map mutation, so a closed store
	// is a no-op rather than an append error after a half-applied change.
	if got := store.RefCount(hash); got != 1 {
		t.Fatalf("refcount after refused mutations = %d, want 1", got)
	}
	assertJournalClosed(t, store)
	if err := store.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}

func TestCompactAfterCloseDoesNotReopenJournal(t *testing.T) {
	store := newTestStore(t, Options{})
	hash, _, err := store.Put(bytes.NewReader([]byte("compact")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Retain(hash, Ref{Session: "s", Seq: 1}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.refs.compact(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("compact after close = %v, want ErrUnavailable", err)
	}
	if _, err := store.refs.retainBatch([]RefEntry{{Hash: hash, Ref: Ref{Session: "s2", Seq: 1}}}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("retainBatch after close = %v, want ErrUnavailable", err)
	}
	assertJournalClosed(t, store)
}

// TestConcurrentCloseWithWritesAndCollect exercises the ordering under the race
// detector: a writer either completes before Close or gets ErrUnavailable, and
// no goroutine panics or leaves the journal open.
func TestConcurrentCloseWithWritesAndCollect(t *testing.T) {
	store := newTestStore(t, Options{})
	kept, _, err := store.Put(bytes.NewReader([]byte("kept")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Retain(kept, Ref{Session: "keeper", Seq: 1}); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	write := func(id int) {
		defer wg.Done()
		<-start
		for i := 0; i < 100; i++ {
			hash, _, err := store.Put(bytes.NewReader([]byte{byte(id), byte(i)}))
			if errors.Is(err, ErrUnavailable) {
				return
			}
			if err != nil {
				t.Errorf("put: %v", err)
				return
			}
			if _, err := store.RetainBatch([]RefEntry{{Hash: hash, Ref: Ref{Session: "writer", Seq: int64(id*1000 + i)}}}); errors.Is(err, ErrUnavailable) {
				return
			} else if err != nil {
				t.Errorf("retain: %v", err)
				return
			}
		}
	}
	for id := 0; id < 4; id++ {
		wg.Add(1)
		go write(id)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 100; i++ {
			if _, err := store.Collect(time.Nanosecond); errors.Is(err, ErrUnavailable) {
				return
			} else if err != nil {
				t.Errorf("collect: %v", err)
				return
			}
		}
	}()
	close(start)
	time.Sleep(2 * time.Millisecond)
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	wg.Wait()

	if _, _, err := store.Put(bytes.NewReader([]byte("after close"))); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("put after close = %v, want ErrUnavailable", err)
	}
	if _, err := store.Collect(time.Nanosecond); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("collect after close = %v, want ErrUnavailable", err)
	}
	assertJournalClosed(t, store)
}

// TestCloseWaitsForCommitLock pins Close's side of the commit barrier: it takes
// casMu, so a commit that is already inside the critical section finishes before
// Close returns instead of racing the journal close.
func TestCloseWaitsForCommitLock(t *testing.T) {
	store := newTestStore(t, Options{})
	store.casMu.Lock()
	closed := make(chan struct{})
	go func() {
		_ = store.Close()
		close(closed)
	}()
	select {
	case <-closed:
		store.casMu.Unlock()
		t.Fatal("Close returned while the commit lock was held")
	case <-time.After(50 * time.Millisecond):
	}
	store.casMu.Unlock()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return after the commit lock was released")
	}
	assertJournalClosed(t, store)
}

// TestPutFileCommitGateRejectsAfterClose pins PutFile's commit-point check: the
// entry gate passed and the file was hashed before Close ran, so only the gate
// under casMu can refuse the rename.
func TestPutFileCommitGateRejectsAfterClose(t *testing.T) {
	store := newTestStore(t, Options{})
	source := filepath.Join(t.TempDir(), "commit-gate.txt")
	if err := os.WriteFile(source, []byte("hashed before close"), 0o644); err != nil {
		t.Fatal(err)
	}
	hashed := make(chan struct{})
	release := make(chan struct{})
	store.testHookBeforeCommit = func() {
		close(hashed)
		<-release
	}
	defer func() { store.testHookBeforeCommit = nil }()

	result := make(chan error, 1)
	go func() {
		_, err := store.PutFile(source)
		result <- err
	}()
	<-hashed
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	close(release)
	if err := <-result; !errors.Is(err, ErrUnavailable) {
		t.Fatalf("PutFile after close = %v, want ErrUnavailable", err)
	}
	if used := store.UsageBytes(); used != 0 {
		t.Fatalf("usage after refused PutFile = %d, want 0", used)
	}
	if entries, err := os.ReadDir(filepath.Join(store.Root(), ".tmp")); err != nil {
		t.Fatalf("read temp dir: %v", err)
	} else if len(entries) != 0 {
		t.Fatalf("temp objects left behind after a refused PutFile: %v", entries)
	}
	assertJournalClosed(t, store)
}

// TestCollectCommitGateRejectsAfterClose pins Collect's under-casMu check: the
// entry check passed and the retention clock was read before Close ran, so only
// the gate under casMu can keep the sweep from deleting an object.
func TestCollectCommitGateRejectsAfterClose(t *testing.T) {
	store := newTestStore(t, Options{})
	orphan, _, err := store.Put(bytes.NewReader([]byte("unreferenced orphan")))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)

	clockRead := make(chan struct{})
	releaseClock := make(chan struct{})
	store.now = func() time.Time {
		close(clockRead)
		<-releaseClock
		return time.Now()
	}
	type outcome struct {
		removed int
		err     error
	}
	result := make(chan outcome, 1)
	go func() {
		removed, err := store.Collect(time.Nanosecond)
		result <- outcome{removed: removed, err: err}
	}()
	<-clockRead
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	close(releaseClock)
	got := <-result
	if got.removed != 0 {
		t.Fatalf("Collect removed %d objects after close, want 0", got.removed)
	}
	if !errors.Is(got.err, ErrUnavailable) {
		t.Fatalf("Collect after close = %v, want ErrUnavailable", got.err)
	}
	if !store.Has(orphan) {
		t.Fatal("Collect deleted an object after close")
	}
	assertJournalClosed(t, store)
}

// TestClosedStoreRefMutationsAreNoOps pins requireOpenLocked: a refused ref
// mutation must not half-apply to the in-memory index before the journal append
// fails. The batch add and the release are checked separately because the full
// write sequence can otherwise cancel out to the original count.
func TestClosedStoreRefMutationsAreNoOps(t *testing.T) {
	store := newTestStore(t, Options{})
	hash, _, err := store.Put(bytes.NewReader([]byte("ref no-op")))
	if err != nil {
		t.Fatal(err)
	}
	ref := Ref{Session: "session-a", Seq: 1}
	if _, err := store.Retain(hash, ref); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := store.RetainBatch([]RefEntry{{Hash: hash, Ref: Ref{Session: "session-b", Seq: 2}}}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("retainBatch after close = %v, want ErrUnavailable", err)
	}
	if got := store.RefCount(hash); got != 1 {
		t.Fatalf("refcount after refused retainBatch = %d, want 1", got)
	}
	if _, err := store.Release(hash, ref); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("release after close = %v, want ErrUnavailable", err)
	}
	if got := store.RefCount(hash); got != 1 {
		t.Fatalf("refcount after refused release = %d, want 1", got)
	}
	assertJournalClosed(t, store)
}
