package main

// The runtime-directory swap: a bounded retry rides out a native client that
// is still exiting, a real lock is diagnosable (path + pid) and the old tree
// survives both a failed move and a failed install. The Windows sharing
// violation is modeled by a fake rename so the state machine runs on any OS.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeRename is the rename seam with an injectable failure. lockedUntil makes
// the rename answer a Windows sharing violation until that moment; failAlways
// makes it fail for every target. moves records (from, to) in order.
type fakeRename struct {
	calls    int
	moves    []string
	locked   int // number of calls that answer a sharing violation
	failAll  bool
	lockErr  error
	realCall func(string, string) error
}

func (f *fakeRename) rename(from, to string) error {
	f.calls++
	f.moves = append(f.moves, from+" -> "+to)
	if f.locked > 0 {
		f.locked--
		if f.lockErr == nil {
			f.lockErr = errors.New("Access is denied.")
		}
		return f.lockErr
	}
	if f.failAll {
		return errors.New("Access is denied.")
	}
	return f.realCall(from, to)
}

// withFakeRename installs a fake for one test and shrinks the retry policy.
func withFakeRename(t *testing.T, f *fakeRename, lockErr bool) {
	t.Helper()
	oldRename, oldAttempts, oldDelay := renameDir, renameDirAttempts, renameDirDelay
	oldLock, oldHolders := isRuntimeLockErr, runtimeDirHolders
	t.Cleanup(func() {
		renameDir, renameDirAttempts, renameDirDelay = oldRename, oldAttempts, oldDelay
		isRuntimeLockErr, runtimeDirHolders = oldLock, oldHolders
	})
	f.realCall = os.Rename
	renameDir = f.rename
	renameDirAttempts = 3
	renameDirDelay = time.Millisecond
	if lockErr {
		// The fake's "Access is denied." stands in for the Windows sharing
		// violation; make the retry predicate see it as retryable on every OS.
		isRuntimeLockErr = func(error) bool { return true }
	} else {
		isRuntimeLockErr = func(error) bool { return false }
	}
	runtimeDirHolders = func(string) []runtimeDirHolder {
		return []runtimeDirHolder{{PID: 86976, Path: `C:\Users\gaube\.keel\runtime\0.11.0\client\Keel.exe`}}
	}
}

// TestReplaceDirRetriesTransientLockThenSucceeds is the issue's state machine
// in its pure file form: rename fails while the client holds the tree, the
// bounded retry succeeds once it is released, and the new tree is installed.
func TestReplaceDirRetriesTransientLockThenSucceeds(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "client")
	writeTreeFile(t, filepath.Join(dst, "Keel.exe"), "old runner")
	src := root + ".client.tmp-1"
	writeTreeFile(t, filepath.Join(src, "Keel.exe"), "new runner")

	f := &fakeRename{locked: 2}
	withFakeRename(t, f, true)
	err := replaceDir(src, dst)
	if err != nil {
		t.Fatalf("replaceDir = %v; want success after the retry", err)
	}
	if f.calls < 3 {
		t.Fatalf("rename calls = %d; want a retry before the move", f.calls)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "Keel.exe")); err != nil || string(data) != "new runner" {
		t.Fatalf("installed runner = %q err=%v", data, err)
	}
	// The replaced tree stays for rollback at the documented name.
	previous := dst + ".previous"
	if data, err := os.ReadFile(filepath.Join(previous, "Keel.exe")); err != nil || string(data) != "old runner" {
		t.Fatalf("rollback tree = %q err=%v", data, err)
	}
}

// TestReplaceDirLockSurvivesWithDiagnostic pins the persistent lock: the error
// names the directory, the rename target and the holding pid, and both trees
// stay exactly where they were.
func TestReplaceDirLockSurvivesWithDiagnostic(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "client")
	writeTreeFile(t, filepath.Join(dst, "Keel.exe"), "old runner")
	src := root + ".client.tmp-1"
	writeTreeFile(t, filepath.Join(src, "Keel.exe"), "new runner")

	f := &fakeRename{failAll: true}
	withFakeRename(t, f, true)
	err := replaceDir(src, dst)
	if err == nil {
		t.Fatal("replaceDir accepted a permanently locked tree")
	}
	var locked *runtimeLockedError
	if !errors.As(err, &locked) {
		t.Fatalf("error %T = %v; want *runtimeLockedError", err, err)
	}
	if locked.Path != dst {
		t.Fatalf("locked path = %q; want %q", locked.Path, dst)
	}
	if locked.Target != dst+".previous" && locked.Target != fmt.Sprintf("%s.old-%d", dst, os.Getpid()) {
		t.Fatalf("locked target = %q; want a backup name", locked.Target)
	}
	msg := err.Error()
	for _, want := range []string{dst, "pid 86976", "Keel.exe"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("lock error missing %q: %s", want, msg)
		}
	}
	// The old tree is untouched and still usable; the staged new tree is not
	// installed.
	if data, err := os.ReadFile(filepath.Join(dst, "Keel.exe")); err != nil || string(data) != "old runner" {
		t.Fatalf("locked replace disturbed the old tree: %q err=%v", data, err)
	}
}

// TestReplaceDirFailureRestoresOldTree pins the second failure: the move
// worked but the install rename failed (a transient lock on the source), so
// the old tree is restored to its place instead of being left at .previous.
func TestReplaceDirFailureRestoresOldTree(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "client")
	writeTreeFile(t, filepath.Join(dst, "Keel.exe"), "old runner")
	src := root + ".client.tmp-1"
	writeTreeFile(t, filepath.Join(src, "Keel.exe"), "new runner")

	// The first move succeeds; the install rename fails. A fake keyed on the
	// destination direction expresses that.
	f := &fakeRename{}
	withFakeRename(t, f, false)
	f.realCall = func(from, to string) error {
		if from == src && to == dst {
			return errors.New("Access is denied.")
		}
		return os.Rename(from, to)
	}
	err := replaceDir(src, dst)
	if err == nil {
		t.Fatal("replaceDir reported success after a failed install rename")
	}
	if data, err := os.ReadFile(filepath.Join(dst, "Keel.exe")); err != nil || string(data) != "old runner" {
		t.Fatalf("failed install did not restore the old tree: %q err=%v", data, err)
	}
}

// TestReplaceDirFirstInstallHasNoBackup pins the fresh install: no existing
// tree means no move, no .previous and no error.
func TestReplaceDirFirstInstallHasNoBackup(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "client")
	src := root + ".client.tmp-1"
	writeTreeFile(t, filepath.Join(src, "Keel.exe"), "new runner")
	f := &fakeRename{}
	withFakeRename(t, f, false)
	if err := replaceDir(src, dst); err != nil {
		t.Fatalf("first install = %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "Keel.exe")); err != nil || string(data) != "new runner" {
		t.Fatalf("installed runner = %q err=%v", data, err)
	}
	if _, err := os.Stat(dst + ".previous"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("first install created a rollback tree: %v", err)
	}
}

// TestMoveAsideDirSweepsOnlyStalePidFallbacks pins the recovery rule: a
// leftover per-pid backup from an interrupted upgrade is swept, while the
// current tree is never the one deleted.
func TestMoveAsideDirSweepsOnlyStalePidFallbacks(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "client")
	writeTreeFile(t, filepath.Join(dst, "Keel.exe"), "current")
	stale := filepath.Join(root, fmt.Sprintf("client.old-%d", os.Getpid()+1))
	writeTreeFile(t, filepath.Join(stale, "Keel.exe"), "interrupted")

	f := &fakeRename{}
	withFakeRename(t, f, false)
	backup, err := moveAsideDir(dst)
	if err != nil {
		t.Fatalf("moveAsideDir = %v", err)
	}
	// The moved tree always lands at the unique per-process name; promoting it
	// to <dst>.previous is replaceDir's job, after the new tree is in place.
	want := fmt.Sprintf("%s.old-%d", dst, os.Getpid())
	if backup != want {
		t.Fatalf("backup = %q; want %q", backup, want)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale fallback survived: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(backup, "Keel.exe")); err != nil || string(data) != "current" {
		t.Fatalf("backup tree = %q err=%v", data, err)
	}
}

// TestInstallFailureMentionsRetry pins the user-facing text: the lock report
// says the old tree is still usable and the same command resumes.
func TestInstallFailureMentionsRetry(t *testing.T) {
	locked := &runtimeLockedError{
		Path:   `C:\Users\gaube\.keel\runtime\0.11.0\client`,
		Target: `C:\Users\gaube\.keel\runtime\0.11.0\client.previous`,
		Err:    errors.New("The process cannot access the file because it is being used by another process."),
		Holders: []runtimeDirHolder{{
			PID:  86976,
			Path: `C:\Users\gaube\.keel\runtime\0.11.0\client\Keel.exe`,
		}},
	}
	msg := installFailure(locked).Error()
	for _, want := range []string{"pid 86976", "still in place", "`keel start` again", "rollback"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("install failure missing %q:\n%s", want, msg)
		}
	}
	if msg := installFailure(errors.New("plain failure")).Error(); msg != "plain failure" {
		t.Fatalf("non-lock failure was rewritten: %q", msg)
	}
}

// TestMoveAsideDirKeepsRollbackWhenTheMoveFails pins the ordering this
// function exists for: the CURRENT tree moves aside first, and the previous
// generation (the only rollback tree) is swept only after that move succeeded.
// Before the reorder, a failed move had already deleted .previous, so an
// upgrade that could not rename anything also destroyed the way back.
func TestMoveAsideDirKeepsRollbackWhenTheMoveFails(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "client")
	writeTreeFile(t, filepath.Join(dst, "Keel.exe"), "current")
	rollback := dst + ".previous"
	writeTreeFile(t, filepath.Join(rollback, "Keel.exe"), "previous generation")

	f := &fakeRename{failAll: true}
	withFakeRename(t, f, true)
	backup, err := moveAsideDir(dst)
	if err == nil {
		t.Fatal("moveAsideDir accepted a permanently locked tree")
	}
	if backup != "" {
		t.Fatalf("backup = %q; want none on failure", backup)
	}
	// Both trees are exactly where they were, so the rollback generation
	// survives a failed attempt.
	if data, err := os.ReadFile(filepath.Join(dst, "Keel.exe")); err != nil || string(data) != "current" {
		t.Fatalf("current tree = %q err=%v; it must be untouched", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(rollback, "Keel.exe")); err != nil || string(data) != "previous generation" {
		t.Fatalf("rollback tree = %q err=%v; it must survive a failed move", data, err)
	}
}

// TestSecondUpgradeKeepsRollback is the regression the first reorder missed:
// the SECOND upgrade already has a non-empty .previous, so a move targeting
// .previous fails (ENOTEMPTY) and the tree takes the per-process name. The
// move must not then delete either tree, and after the install succeeds
// .previous must be the previous generation and readable.
func TestSecondUpgradeKeepsRollback(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "client")
	writeTreeFile(t, filepath.Join(dst, "Keel.exe"), "second generation")
	writeTreeFile(t, filepath.Join(dst+".previous", "Keel.exe"), "first generation")

	src := root + ".client.tmp-2"
	writeTreeFile(t, filepath.Join(src, "Keel.exe"), "third generation")

	f := &fakeRename{}
	withFakeRename(t, f, false)
	if err := replaceDir(src, dst); err != nil {
		t.Fatalf("second upgrade = %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "Keel.exe")); err != nil || string(data) != "third generation" {
		t.Fatalf("installed tree = %q err=%v", data, err)
	}
	// Exactly one generation stays for rollback, and it is the tree the
	// second upgrade replaced.
	if data, err := os.ReadFile(filepath.Join(dst+".previous", "Keel.exe")); err != nil || string(data) != "second generation" {
		t.Fatalf("rollback tree = %q err=%v; want the replaced generation", data, err)
	}
	// No per-pid leftovers remain.
	if leftovers, err := filepath.Glob(dst + ".old-*"); err == nil && len(leftovers) != 0 {
		t.Fatalf("leftover moved trees after a successful upgrade: %v", leftovers)
	}
}

// TestSecondUpgradeInstallFailureRestoresTree pins the catastrophic case: when
// the install rename fails on a SECOND upgrade, the current tree must come
// back from the backup and the older .previous must still be reachable. Before
// the fix the just-moved tree was deleted, so the restore had no source and the
// runtime directory was left empty.
func TestSecondUpgradeInstallFailureRestoresTree(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "client")
	writeTreeFile(t, filepath.Join(dst, "Keel.exe"), "second generation")
	writeTreeFile(t, filepath.Join(dst+".previous", "Keel.exe"), "first generation")
	src := root + ".client.tmp-2"
	writeTreeFile(t, filepath.Join(src, "Keel.exe"), "third generation")

	// The MOVE must succeed and only the INSTALL rename may fail: with failAll
	// the test would stop at the move and never exercise the restore branch
	// (older code passed it, so it proved nothing). A direction-keyed fake
	// expresses exactly this.
	f := &fakeRename{}
	withFakeRename(t, f, false)
	f.realCall = func(from, to string) error {
		if from == src && to == dst {
			return errors.New("Access is denied.")
		}
		return os.Rename(from, to)
	}
	err := replaceDir(src, dst)
	if err == nil {
		t.Fatal("replaceDir accepted an install that cannot rename")
	}
	if len(f.moves) == 0 || f.moves[0] == "" || !strings.Contains(f.moves[0], "client >") && !strings.Contains(f.moves[0], "client ->") {
		t.Fatalf("the move did not run before the install failed: %v", f.moves)
	}
	// The current tree is restored where it was, and the rollback generation
	// was never touched.
	if data, err := os.ReadFile(filepath.Join(dst, "Keel.exe")); err != nil || string(data) != "second generation" {
		t.Fatalf("current tree after a failed second upgrade = %q err=%v; it must be restored", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(dst+".previous", "Keel.exe")); err != nil || string(data) != "first generation" {
		t.Fatalf("rollback tree after a failed second upgrade = %q err=%v; it must be untouched", data, err)
	}
}

// TestMoveAsideDirNeverDeletesTheMovedTree pins the exact bug of the first
// fix: the per-pid name must not be swept as if it were a leftover. The moved
// tree is the restore source, so deleting it loses the runtime.
func TestMoveAsideDirNeverDeletesTheMovedTree(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "client")
	writeTreeFile(t, filepath.Join(dst, "Keel.exe"), "current")
	writeTreeFile(t, filepath.Join(dst+".previous", "Keel.exe"), "previous generation")

	f := &fakeRename{}
	withFakeRename(t, f, false)
	backup, err := moveAsideDir(dst)
	if err != nil {
		t.Fatalf("moveAsideDir = %v", err)
	}
	if _, err := os.Stat(filepath.Join(backup, "Keel.exe")); err != nil {
		t.Fatalf("the moved tree was deleted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst+".previous", "Keel.exe")); err != nil {
		t.Fatalf("the older rollback tree was deleted by the move: %v", err)
	}
	// dst itself is empty again, because the tree moved away.
	if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dst still exists after the move: %v", err)
	}
}

// TestMoveAsideDirSkipsAnOccupiedTargetName pins the recycled-pid edge: a name
// left by an earlier run must not turn the move into a "locked tree" failure.
// An existing target is not a lock, so the move picks the next free name; the
// leftover it displaced is an interrupted upgrade's garbage and is swept, but
// only after the moved tree is safely at its own name.
func TestMoveAsideDirSkipsAnOccupiedTargetName(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "client")
	writeTreeFile(t, filepath.Join(dst, "Keel.exe"), "current")
	occupied := fmt.Sprintf("%s.old-%d", dst, os.Getpid())
	writeTreeFile(t, filepath.Join(occupied, "Keel.exe"), "someone else's leftover")

	f := &fakeRename{}
	withFakeRename(t, f, false)
	backup, err := moveAsideDir(dst)
	if err != nil {
		t.Fatalf("moveAsideDir = %v", err)
	}
	if backup == occupied {
		t.Fatalf("backup reused the occupied name %q", occupied)
	}
	if data, err := os.ReadFile(filepath.Join(backup, "Keel.exe")); err != nil || string(data) != "current" {
		t.Fatalf("moved tree = %q err=%v", data, err)
	}
}

// TestReplaceDirPromotionFailureStillInstalls pins P2-5: a new tree that is
// already in place must not be reported as a failed install when only the
// rollback promotion fails. The caller keeps the marker and the next start
// skips the extraction; the warning names the surviving backup.
func TestReplaceDirPromotionFailureStillInstalls(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "client")
	writeTreeFile(t, filepath.Join(dst, "Keel.exe"), "old runner")
	src := root + ".client.tmp-1"
	writeTreeFile(t, filepath.Join(src, "Keel.exe"), "new runner")

	// The MOVE and the INSTALL succeed; only the promotion to .previous fails.
	// Making .previous a non-empty directory that cannot be removed is hard to
	// do portably, so the fake fails that rename direction instead.
	f := &fakeRename{}
	withFakeRename(t, f, false)
	f.realCall = func(from, to string) error {
		if strings.HasSuffix(to, ".previous") {
			return errors.New("Access is denied.")
		}
		return os.Rename(from, to)
	}
	err := replaceDir(src, dst)
	if err == nil {
		t.Fatal("promotion failure was silent; want a reported warning")
	}
	// The new tree is installed and usable.
	if data, err := os.ReadFile(filepath.Join(dst, "Keel.exe")); err != nil || string(data) != "new runner" {
		t.Fatalf("new tree = %q err=%v; the install must stand", data, err)
	}
	// The backup survivable and named.
	if !strings.Contains(err.Error(), "earlier runtime is still at") {
		t.Fatalf("warning does not name the surviving backup: %v", err)
	}
	// And the caller must be able to tell it apart from a real failure.
	if !isInstallSucceededWarning(err) {
		t.Fatalf("a post-install warning was classified as an install failure: %v", err)
	}
}
