package hostcmd

// Workspace materialization tests (task 2.4): visible read/write, reconcile
// back (created/modified/deleted/empty dir), large and binary files, cleanup on
// every path, concurrent-run isolation, symlink refusal (in the session
// workspace and created by the host process), and the null-workspace path.

import (
	"bytes"
	"context"
	"errors"
	"io"
	iofs "io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// memoryWorkspace is an in-memory WorkspaceFS for hostcmd tests (no gbashfs
// dependency keeps this package independent of gbash).
type memoryWorkspace struct {
	mu       sync.Mutex
	files    map[string][]byte
	modes    map[string]iofs.FileMode
	dirs     map[string]bool
	symlinks map[string]string
}

func newMemoryWorkspace() *memoryWorkspace {
	return &memoryWorkspace{
		files:    make(map[string][]byte),
		modes:    make(map[string]iofs.FileMode),
		dirs:     map[string]bool{"/": true, "/workspace": true},
		symlinks: make(map[string]string),
	}
}

func (w *memoryWorkspace) put(name string, data []byte, mode iofs.FileMode) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.files[path.Clean(name)] = append([]byte(nil), data...)
	w.modes[path.Clean(name)] = mode
	parent := path.Dir(path.Clean(name))
	for parent != "/" && parent != "." {
		w.dirs[parent] = true
		parent = path.Dir(parent)
	}
}

func (w *memoryWorkspace) symlink(target, name string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.symlinks[path.Clean(name)] = target
}

func (w *memoryWorkspace) ReadFile(_ context.Context, name string) ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	clean := path.Clean(name)
	if w.symlinks[clean] != "" {
		return nil, errors.New("simulated symlink read")
	}
	data, ok := w.files[clean]
	if !ok {
		return nil, &os.PathError{Op: "open", Path: clean, Err: iofs.ErrNotExist}
	}
	return append([]byte(nil), data...), nil
}

func (w *memoryWorkspace) WriteFile(_ context.Context, name string, data []byte, perm iofs.FileMode) error {
	w.put(name, data, perm)
	return nil
}

func (w *memoryWorkspace) Stat(_ context.Context, name string) (iofs.FileInfo, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	clean := path.Clean(name)
	if w.symlinks[clean] != "" {
		return memoryInfo{name: path.Base(clean), mode: iofs.ModeSymlink | 0o777}, nil
	}
	if data, ok := w.files[clean]; ok {
		mode := w.modes[clean]
		if mode == 0 {
			mode = 0o644
		}
		return memoryInfo{name: path.Base(clean), mode: mode, size: int64(len(data))}, nil
	}
	if w.dirs[clean] {
		return memoryInfo{name: path.Base(clean), mode: iofs.ModeDir | 0o755}, nil
	}
	return nil, &os.PathError{Op: "stat", Path: clean, Err: iofs.ErrNotExist}
}

func (w *memoryWorkspace) ReadDir(_ context.Context, name string) ([]iofs.DirEntry, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	clean := path.Clean(name)
	if !w.dirs[clean] {
		return nil, &os.PathError{Op: "readdir", Path: clean, Err: iofs.ErrNotExist}
	}
	names := map[string]iofs.FileMode{}
	add := func(full string, mode iofs.FileMode) {
		if path.Dir(full) != clean || full == clean {
			return
		}
		names[path.Base(full)] = mode
	}
	for full, data := range w.files {
		mode := w.modes[full]
		if mode == 0 {
			mode = 0o644
		}
		_ = data
		add(full, mode)
	}
	for full := range w.dirs {
		if full != clean {
			add(full, iofs.ModeDir|0o755)
		}
	}
	for full := range w.symlinks {
		add(full, iofs.ModeSymlink|0o777)
	}
	out := make([]iofs.DirEntry, 0, len(names))
	for name, mode := range names {
		out = append(out, memoryEntry{name: name, mode: mode})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

func (w *memoryWorkspace) MkdirAll(_ context.Context, name string, _ iofs.FileMode) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	clean := path.Clean(name)
	for clean != "/" && clean != "." {
		w.dirs[clean] = true
		clean = path.Dir(clean)
	}
	return nil
}

func (w *memoryWorkspace) Remove(_ context.Context, name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	clean := path.Clean(name)
	found := false
	if _, ok := w.files[clean]; ok {
		delete(w.files, clean)
		delete(w.modes, clean)
		found = true
	}
	if w.dirs[clean] {
		delete(w.dirs, clean)
		found = true
		for full := range w.files {
			if strings.HasPrefix(full, clean+"/") {
				delete(w.files, full)
				delete(w.modes, full)
			}
		}
		for full := range w.dirs {
			if strings.HasPrefix(full, clean+"/") {
				delete(w.dirs, full)
			}
		}
	}
	if _, ok := w.symlinks[clean]; ok {
		delete(w.symlinks, clean)
		found = true
	}
	if !found {
		return &os.PathError{Op: "remove", Path: clean, Err: iofs.ErrNotExist}
	}
	return nil
}

func (w *memoryWorkspace) OpenRead(_ context.Context, name string) (io.ReadCloser, error) {
	data, err := w.ReadFile(context.Background(), name)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (w *memoryWorkspace) WriteStream(_ context.Context, name string, perm iofs.FileMode, r io.Reader) error {
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r); err != nil {
		return err
	}
	w.put(name, buf.Bytes(), perm)
	return nil
}

func (w *memoryWorkspace) snapshot() map[string]string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make(map[string]string, len(w.files))
	for name, data := range w.files {
		out[name] = string(data)
	}
	return out
}

type memoryInfo struct {
	name string
	mode iofs.FileMode
	size int64
}

func (i memoryInfo) Name() string        { return i.name }
func (i memoryInfo) Size() int64         { return i.size }
func (i memoryInfo) Mode() iofs.FileMode { return i.mode }
func (i memoryInfo) ModTime() time.Time  { return time.Time{} }
func (i memoryInfo) IsDir() bool         { return i.mode.IsDir() }
func (i memoryInfo) Sys() any            { return nil }

type memoryEntry struct {
	name string
	mode iofs.FileMode
}

func (e memoryEntry) Name() string        { return e.name }
func (e memoryEntry) IsDir() bool         { return e.mode.IsDir() }
func (e memoryEntry) Type() iofs.FileMode { return e.mode.Type() }
func (e memoryEntry) Info() (iofs.FileInfo, error) {
	return memoryInfo{name: e.name, mode: e.mode}, nil
}

func TestMaterializeVisibleReadWriteAndReconcile(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "worker", `printf 'read=%s\n' "$(cat a.txt)"
printf 'modified\n' > a.txt
mkdir -p new/sub
printf 'created\n' > new/sub/b.txt
mkdir -p emptydir
rm gone.txt
`)
	ws := newMemoryWorkspace()
	ws.put("/workspace/a.txt", []byte("original\n"), 0o644)
	ws.put("/workspace/gone.txt", []byte("delete-me\n"), 0o644)
	ws.put("/workspace/sub/keep.txt", []byte("keep\n"), 0o644)
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, func(opts *RunnerOptions) { opts.Audit = nil; opts.OperatorAudit = nil })
	var stdout bytes.Buffer
	result, err := runner.Run(context.Background(), ExecRequest{
		Command: "worker", Workspace: ws, SandboxCwd: "/workspace", Stdout: &stdout,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("exit = %d stdout=%q", result.ExitCode, stdout.String())
	}
	if !strings.Contains(stdout.String(), "read=original") {
		t.Fatalf("host process did not see the session workspace: %q", stdout.String())
	}
	files := ws.snapshot()
	if files["/workspace/a.txt"] != "modified\n" {
		t.Fatalf("a.txt = %q, want the reconciled content", files["/workspace/a.txt"])
	}
	if files["/workspace/new/sub/b.txt"] != "created\n" {
		t.Fatalf("new/sub/b.txt = %q", files["/workspace/new/sub/b.txt"])
	}
	if _, ok := files["/workspace/gone.txt"]; ok {
		t.Fatal("deleted file survived in the workspace")
	}
	if files["/workspace/sub/keep.txt"] != "keep\n" {
		t.Fatalf("untouched file changed: %q", files["/workspace/sub/keep.txt"])
	}
	ws.mu.Lock()
	hasEmpty := ws.dirs["/workspace/emptydir"]
	ws.mu.Unlock()
	if !hasEmpty {
		t.Fatal("empty directory created by the host process was not reconciled")
	}
}

func TestMaterializeArgvTranslationAndCwd(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "pwdarg", `printf 'cwd=%s\n' "$PWD"
printf 'arg1=%s\n' "$1"
printf 'arg2=%s\n' "$2"
`)
	ws := newMemoryWorkspace()
	ws.put("/workspace/dir/x.txt", []byte("x"), 0o644)
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, func(opts *RunnerOptions) { opts.Audit = nil; opts.OperatorAudit = nil })
	var stdout bytes.Buffer
	_, err := runner.Run(context.Background(), ExecRequest{
		Command: "pwdarg", Args: []string{"/workspace/dir/x.txt", "relative.txt"},
		SandboxCwd: "/workspace/dir", Workspace: ws, Stdout: &stdout,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	out := stdout.String()
	arg1 := ""
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "arg1=") {
			arg1 = strings.TrimPrefix(line, "arg1=")
		}
	}
	if arg1 == "" || arg1 == "/workspace/dir/x.txt" {
		t.Fatalf("argv translation output = %q", out)
	}
	if !filepath.IsAbs(arg1) || filepath.Base(arg1) != "x.txt" {
		t.Fatalf("translated argv = %q, want an absolute host path to x.txt", arg1)
	}
	if !strings.Contains(out, "arg2=relative.txt") {
		t.Fatalf("relative token was rewritten: %q", out)
	}
	// Any absolute path outside /workspace does not map: cwd falls back to the
	// materialized workspace root.
	var fallback bytes.Buffer
	_, err = runner.Run(context.Background(), ExecRequest{
		Command: "pwdarg", SandboxCwd: "/etc", Workspace: ws, Stdout: &fallback,
	})
	if err != nil {
		t.Fatalf("run fallback: %v", err)
	}
	if strings.Contains(fallback.String(), "cwd=/etc") {
		t.Fatalf("host path cwd was not materialized: %q", fallback.String())
	}
}

func TestMaterializeLargeAndBinaryFiles(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "copybin", `cp bin.dat out.dat
cp text.dat text-out.dat
`)
	ws := newMemoryWorkspace()
	binary := make([]byte, 0)
	for index := 0; index < 256; index++ {
		binary = append(binary, byte(index))
	}
	large := bytes.Repeat([]byte("0123456789abcdef"), 64*1024) // 1 MiB
	ws.put("/workspace/bin.dat", binary, 0o644)
	ws.put("/workspace/text.dat", large, 0o644)
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, func(opts *RunnerOptions) { opts.Audit = nil; opts.OperatorAudit = nil })
	if _, err := runner.Run(context.Background(), ExecRequest{Command: "copybin", Workspace: ws, SandboxCwd: "/workspace"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	files := ws.snapshot()
	if !bytes.Equal([]byte(files["/workspace/out.dat"]), binary) {
		t.Fatal("binary file was corrupted by materialization round-trip")
	}
	if len(files["/workspace/text-out.dat"]) != len(large) {
		t.Fatalf("large file size = %d, want %d", len(files["/workspace/text-out.dat"]), len(large))
	}
}

func TestMaterializeCleanupOnEveryPath(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "noop", "exit 0\n")
	writeScript(t, root, "fail", "exit 3\n")
	writeScript(t, root, "sleepy", "sleep 30\n")
	bad := filepath.Join(root, "badinterp")
	if err := os.WriteFile(bad, []byte("#!/nonexistent/interp\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	scratch := t.TempDir()
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, func(opts *RunnerOptions) { opts.ScratchRoot = scratch; opts.Audit = nil; opts.OperatorAudit = nil })
	ws := newMemoryWorkspace()
	// Success, nonzero exit and error path all remove their temp root.
	for _, name := range []string{"noop", "fail", "badinterp", "missing"} {
		_, _ = runner.Run(context.Background(), ExecRequest{Command: name, Workspace: ws, SandboxCwd: "/workspace"})
		entries, err := os.ReadDir(scratch)
		if err != nil {
			t.Fatalf("read scratch: %v", err)
		}
		if len(entries) != 0 {
			t.Fatalf("run %q left temp roots: %v", name, entries)
		}
	}
	// Cancellation path also cleans up.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = runner.Run(ctx, ExecRequest{Command: "sleepy", Workspace: ws, SandboxCwd: "/workspace"})
	}()
	cancel()
	<-done
	entries, err := os.ReadDir(scratch)
	if err != nil {
		t.Fatalf("read scratch: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("canceled run left temp roots: %v", entries)
	}
}

func TestMaterializeRefusesSymlinkInWorkspace(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "noop", "exit 0\n")
	ws := newMemoryWorkspace()
	ws.put("/workspace/a.txt", []byte("a"), 0o644)
	ws.symlink("/etc/passwd", "/workspace/escape")
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, func(opts *RunnerOptions) { opts.Audit = nil; opts.OperatorAudit = nil })
	_, err := runner.Run(context.Background(), ExecRequest{Command: "noop", Workspace: ws, SandboxCwd: "/workspace"})
	if CodeOf(err) != CodeWorkspaceMaterializeFailed {
		t.Fatalf("symlink workspace err = %v, want %v", err, CodeWorkspaceMaterializeFailed)
	}
}

func TestMaterializeRefusesSymlinkCreatedByHostProcess(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "linker", "ln -s /etc/passwd escape\n")
	ws := newMemoryWorkspace()
	ws.put("/workspace/a.txt", []byte("original"), 0o644)
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, func(opts *RunnerOptions) { opts.Audit = nil; opts.OperatorAudit = nil })
	_, err := runner.Run(context.Background(), ExecRequest{Command: "linker", Workspace: ws, SandboxCwd: "/workspace"})
	if CodeOf(err) != CodeWorkspaceMaterializeFailed {
		t.Fatalf("host-created symlink err = %v, want %v", err, CodeWorkspaceMaterializeFailed)
	}
	files := ws.snapshot()
	if _, ok := files["/workspace/escape"]; ok {
		t.Fatal("a symlink path was written back into the workspace")
	}
	if files["/workspace/a.txt"] != "original" {
		t.Fatal("a workspace file was reconciled despite the symlink refusal")
	}
}

func TestMaterializeConcurrentRunsAreIsolated(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "writeid", `printf 'id=%s\n' "$1"
printf '%s\n' "$1" > own.txt
`)
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, func(opts *RunnerOptions) { opts.Audit = nil; opts.OperatorAudit = nil })
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	names := []string{"a", "b", "c", "d"}
	for _, name := range names {
		ws := newMemoryWorkspace()
		ws.put("/workspace/own.txt", []byte("initial\n"), 0o644)
		wg.Add(1)
		go func(name string, ws *memoryWorkspace) {
			defer wg.Done()
			var out bytes.Buffer
			result, err := runner.Run(context.Background(), ExecRequest{
				Command: "writeid", Args: []string{name}, Workspace: ws, SandboxCwd: "/workspace", Stdout: &out,
			})
			if err != nil {
				errs <- err
				return
			}
			if result.ExitCode != 0 {
				errs <- errors.New("nonzero exit")
				return
			}
			if !strings.Contains(out.String(), "id="+name) {
				errs <- errors.New("wrong isolation output " + out.String())
			}
		}(name, ws)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent run: %v", err)
	}
}

func TestMaterializeReconcileSkipsUnchangedFiles(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "reader", "cat a.txt >/dev/null\n")
	ws := newMemoryWorkspace()
	ws.put("/workspace/a.txt", []byte("same\n"), 0o644)
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, func(opts *RunnerOptions) { opts.Audit = nil; opts.OperatorAudit = nil })
	if _, err := runner.Run(context.Background(), ExecRequest{Command: "reader", Workspace: ws, SandboxCwd: "/workspace"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := ws.snapshot()["/workspace/a.txt"]; got != "same\n" {
		t.Fatalf("unchanged file rewritten: %q", got)
	}
}

func TestMaterializeNullWorkspaceStillCleansUp(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "pwd", "printf 'pwd=%s\\n' \"$PWD\"\n")
	scratch := t.TempDir()
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, func(opts *RunnerOptions) { opts.ScratchRoot = scratch; opts.Audit = nil; opts.OperatorAudit = nil })
	var stdout bytes.Buffer
	if _, err := runner.Run(context.Background(), ExecRequest{Command: "pwd", Stdout: &stdout}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if strings.Contains(stdout.String(), "pwd="+root) {
		t.Fatalf("null workspace child ran in the executable root: %q", stdout.String())
	}
	entries, err := os.ReadDir(scratch)
	if err != nil {
		t.Fatalf("read scratch: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("null workspace run left scratch entries: %v", entries)
	}
}

func TestMaterializeCleanupErrorIsTyped(t *testing.T) {
	if CodeWorkspaceMaterializeFailed != ErrCode("workspace_materialize_failed") {
		t.Fatalf("workspace_materialize_failed code drifted: %q", CodeWorkspaceMaterializeFailed)
	}
	if CodeOf(errorf(CodeWorkspaceMaterializeFailed, "x")) != CodeWorkspaceMaterializeFailed {
		t.Fatal("typed workspace error lost its code")
	}
}

// strictWorkspace refuses to create a file whose parent directory does not
// exist, matching the production gbashfs/layerfs workspace (OpenFile requires
// the parent directory node). memoryWorkspace.put auto-creates parents, which
// masked the reconcile ordering bug: a new nested file was written before its
// new parent directory.
type strictWorkspace struct{ *memoryWorkspace }

func (w strictWorkspace) WriteFile(ctx context.Context, name string, data []byte, perm iofs.FileMode) error {
	if err := w.requireParent(name); err != nil {
		return err
	}
	return w.memoryWorkspace.WriteFile(ctx, name, data, perm)
}

func (w strictWorkspace) WriteStream(ctx context.Context, name string, perm iofs.FileMode, r io.Reader) error {
	if err := w.requireParent(name); err != nil {
		return err
	}
	return w.memoryWorkspace.WriteStream(ctx, name, perm, r)
}

func (w strictWorkspace) requireParent(name string) error {
	clean := path.Clean(name)
	parent := path.Dir(clean)
	w.memoryWorkspace.mu.Lock()
	defer w.memoryWorkspace.mu.Unlock()
	// layerfs/gbashfs OpenFile returns EISDIR when the target path is still a
	// directory node (a dir that became a file must be removed first). The
	// memory double otherwise overwrites it and hides the ordering bug.
	if w.memoryWorkspace.dirs[clean] {
		return &os.PathError{Op: "open", Path: name, Err: syscall.EISDIR}
	}
	if !w.memoryWorkspace.dirs[parent] {
		return &os.PathError{Op: "create", Path: name, Err: iofs.ErrNotExist}
	}
	return nil
}

func TestMaterializeReconcileCreatesNestedParentsBeforeFiles(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "nested", `mkdir -p alpha/beta/gamma
printf 'deep\n' > alpha/beta/gamma/file.txt
`)
	ws := &strictWorkspace{newMemoryWorkspace()}
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, func(opts *RunnerOptions) { opts.Audit = nil; opts.OperatorAudit = nil })
	if _, err := runner.Run(context.Background(), ExecRequest{Command: "nested", Workspace: ws, SandboxCwd: "/workspace"}); err != nil {
		t.Fatalf("nested reconcile: %v", err)
	}
	files := ws.snapshot()
	if files["/workspace/alpha/beta/gamma/file.txt"] != "deep\n" {
		t.Fatalf("nested file = %q", files["/workspace/alpha/beta/gamma/file.txt"])
	}
	if !ws.dirs["/workspace/alpha/beta/gamma"] {
		t.Fatal("nested directories were not reconciled")
	}
}

func TestMaterializeReconcileDirFileSwap(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "swap", `rm -rf convert
printf 'now-a-file\n' > convert
rm -f single
mkdir single
printf 'now-a-child\n' > single/child.txt
`)
	ws := &strictWorkspace{newMemoryWorkspace()}
	ws.put("/workspace/convert/old.txt", []byte("old\n"), 0o644)
	ws.put("/workspace/single", []byte("old-file\n"), 0o644)
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, func(opts *RunnerOptions) { opts.Audit = nil; opts.OperatorAudit = nil })
	if _, err := runner.Run(context.Background(), ExecRequest{Command: "swap", Workspace: ws, SandboxCwd: "/workspace"}); err != nil {
		t.Fatalf("dir/file swap reconcile: %v", err)
	}
	files := ws.snapshot()
	if files["/workspace/convert"] != "now-a-file\n" {
		t.Fatalf("dir->file = %q (files=%v)", files["/workspace/convert"], files)
	}
	if _, ok := files["/workspace/convert/old.txt"]; ok {
		t.Fatal("old child survived a dir->file replacement")
	}
	if files["/workspace/single/child.txt"] != "now-a-child\n" {
		t.Fatalf("file->dir child = %q (files=%v)", files["/workspace/single/child.txt"], files)
	}
}

func TestRunnerRejectsWorkspaceArgEscapeBeforeStart(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "pwdarg", `printf 'arg=%s\n' "$1"
`)
	ws := newMemoryWorkspace()
	ws.put("/workspace/a.txt", []byte("a"), 0o644)
	runner, events, _ := testRunnerRoots(t, []string{root, "/bin", "/usr/bin"}, nil)
	for _, arg := range []string{"/workspace/../escape", "/workspace/a/../../etc/passwd"} {
		var stdout bytes.Buffer
		_, err := runner.Run(context.Background(), ExecRequest{Command: "pwdarg", Args: []string{arg}, Workspace: ws, SandboxCwd: "/workspace", Stdout: &stdout})
		if CodeOf(err) != CodeInvalid {
			t.Fatalf("escape arg %q err = %v, want %v", arg, err, CodeInvalid)
		}
		if stdout.Len() != 0 {
			t.Fatalf("escape arg %q started a process: %q", arg, stdout.String())
		}
	}
	if len(*events) != 0 {
		t.Fatalf("pre-start arg refusal emitted a host command audit: %+v", *events)
	}
}
