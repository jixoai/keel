package hostcmd

// Session workspace materialization (change keel-bash-host-exec, #621; Slice
// S2, task 2.4; design §4.4 and §8.3).
//
// A host process cannot see the session's gbashfs workspace (/workspace is a
// layerfs path index, not a host directory). For the duration of one command
// the workspace is copied into a short-lived host temp root, the child runs
// with that root as its cwd, and changed/created/deleted paths are reconciled
// back through the session filesystem before the temp root is removed.
//
// The filesystem seam is the wrapper's SandboxFS (bashbridge.Invocation.FS),
// extended with OpenRead/WriteStream so large files stream instead of being
// buffered. internal/bashbridge never imports internal/hostcmd: the wrapper is
// built in the assembly layer and passes the interface here.
//
// Boundary (design §4.4/§6): only /workspace is materialized. argv tokens that
// name /workspace or /workspace/... map onto the temp root; any other absolute
// host path stays an OS path and is the documented keel-identity boundary.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	iofs "io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// DefaultMaterializedPrefix is the sandbox mount point the session workspace
// lives at (bashbridge.DefaultMountPoint).
const DefaultMaterializedPrefix = "/workspace"

// WorkspaceFS is the minimal session-filesystem seam for materialization. It
// matches bashbridge.SandboxFS plus the streaming read/write methods the
// wrapper provides.
type WorkspaceFS interface {
	ReadFile(ctx context.Context, name string) ([]byte, error)
	WriteFile(ctx context.Context, name string, data []byte, perm iofs.FileMode) error
	Stat(ctx context.Context, name string) (iofs.FileInfo, error)
	ReadDir(ctx context.Context, name string) ([]iofs.DirEntry, error)
	MkdirAll(ctx context.Context, name string, perm iofs.FileMode) error
	Remove(ctx context.Context, name string) error
	OpenRead(ctx context.Context, name string) (io.ReadCloser, error)
	WriteStream(ctx context.Context, name string, perm iofs.FileMode, r io.Reader) error
}

// MaterializedWorkspace is one command's short-lived host root. It owns the
// workspace copy and the scratch HOME/TMPDIR sibling and must be cleaned up on
// every path.
type MaterializedWorkspace struct {
	root         string
	prefix       string
	original     map[string]materializedFile
	originalDirs map[string]bool
	cleaned      bool
	// removeRoot is the temp-root remover seam (tests inject a failure to prove
	// cleanup errors propagate); nil uses os.RemoveAll.
	removeRoot func(string) error
}

// removeTempRoot is the package-level indirection tests swap to inject a
// cleanup failure. Production always uses os.RemoveAll.
var removeTempRoot = os.RemoveAll

type materializedFile struct {
	hash string
	mode iofs.FileMode
	size int64
}

// MaterializeWorkspace copies prefix's subtree out of fsys into a fresh host
// temp root under scratchRoot. Symlinks inside the workspace are refused with a
// typed workspace_materialize_failed error (no host symlink escape from the
// materialized root). The temp root is removed when materialization fails.
func MaterializeWorkspace(ctx context.Context, fsys WorkspaceFS, prefix, scratchRoot string) (*MaterializedWorkspace, error) {
	if fsys == nil {
		return nil, errorf(CodeInvalid, "workspace materialization needs a session filesystem")
	}
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = DefaultMaterializedPrefix
	}
	prefix = path.Clean(prefix)
	if !strings.HasPrefix(prefix, "/") || prefix == "/" {
		return nil, errorf(CodeWorkspaceMaterializeFailed, "workspace prefix %q is not a non-root absolute path", prefix)
	}
	scratch := strings.TrimSpace(scratchRoot)
	if scratch == "" {
		scratch = os.TempDir()
	}
	if err := os.MkdirAll(scratch, 0o700); err != nil {
		return nil, errorf(CodeWorkspaceMaterializeFailed, "host scratch root: %v", err)
	}
	root, err := os.MkdirTemp(scratch, "keel-hostcmd-*")
	if err != nil {
		return nil, errorf(CodeWorkspaceMaterializeFailed, "host temp root: %v", err)
	}
	m := &MaterializedWorkspace{
		root:         root,
		prefix:       prefix,
		original:     make(map[string]materializedFile),
		originalDirs: make(map[string]bool),
		removeRoot:   removeTempRoot,
	}
	for _, dir := range []string{"workspace", "scratch"} {
		if mkErr := os.MkdirAll(filepath.Join(root, dir), 0o700); mkErr != nil {
			_ = os.RemoveAll(root)
			return nil, errorf(CodeWorkspaceMaterializeFailed, "host temp root %s: %v", dir, mkErr)
		}
	}
	if copyErr := m.copyIn(ctx, fsys); copyErr != nil {
		_ = os.RemoveAll(root)
		return nil, copyErr
	}
	return m, nil
}

// WorkspaceDir is the materialized copy of the session workspace (child cwd).
func (m *MaterializedWorkspace) WorkspaceDir() string {
	if m == nil || m.root == "" {
		return ""
	}
	return filepath.Join(m.root, "workspace")
}

// ScratchDir is the throwaway HOME/TMPDIR sibling of the workspace copy.
func (m *MaterializedWorkspace) ScratchDir() string {
	if m == nil || m.root == "" {
		return ""
	}
	return filepath.Join(m.root, "scratch")
}

// Root returns the temp root holding workspace/ and scratch/.
func (m *MaterializedWorkspace) Root() string {
	if m == nil {
		return ""
	}
	return m.root
}

// HostPath maps a sandbox path onto the materialized root. Only paths at or
// below the prefix map; anything else becomes the materialized workspace root.
func (m *MaterializedWorkspace) HostPath(sandboxPath string) string {
	if m == nil {
		return ""
	}
	cleaned := path.Clean(strings.TrimSpace(sandboxPath))
	if cleaned == "." || cleaned == "/" || cleaned == m.prefix {
		return m.WorkspaceDir()
	}
	if strings.HasPrefix(cleaned, m.prefix+"/") {
		rel := strings.TrimPrefix(cleaned, m.prefix+"/")
		if rel == "" {
			return m.WorkspaceDir()
		}
		return filepath.Join(m.WorkspaceDir(), filepath.FromSlash(rel))
	}
	return m.WorkspaceDir()
}

// copyIn walks the session filesystem under prefix and writes the subtree into
// the materialized workspace dir. A symlink entry aborts materialization.
func (m *MaterializedWorkspace) copyIn(ctx context.Context, fsys WorkspaceFS) error {
	workspaceDir := m.WorkspaceDir()
	seenDirs := map[string]bool{"": true}
	var walk func(sandboxPath, rel string) error
	walk = func(sandboxPath, rel string) error {
		if err := ctx.Err(); err != nil {
			return errorf(CodeWorkspaceMaterializeFailed, "workspace copy canceled: %v", err)
		}
		entries, err := fsys.ReadDir(ctx, sandboxPath)
		if err != nil {
			// A missing empty workspace is an empty materialized workspace.
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, iofs.ErrNotExist) {
				return nil
			}
			return errorf(CodeWorkspaceMaterializeFailed, "list workspace %q: %v", sandboxPath, err)
		}
		names := make([]string, 0, len(entries))
		types := make(map[string]iofs.FileMode, len(entries))
		for _, entry := range entries {
			name := entry.Name()
			if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
				return errorf(CodeWorkspaceMaterializeFailed, "workspace entry %q has an invalid name", name)
			}
			names = append(names, name)
			types[name] = entry.Type()
		}
		sort.Strings(names)
		for _, name := range names {
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			childSandbox := sandboxPath + "/" + name
			modeType := types[name]
			if modeType&iofs.ModeSymlink != 0 {
				return errorf(CodeWorkspaceMaterializeFailed,
					"the session workspace contains a symbolic link at %q; symlinks are refused for host execution", childSandbox)
			}
			if modeType.IsDir() {
				hostDir := filepath.Join(workspaceDir, filepath.FromSlash(childRel))
				if err := os.MkdirAll(hostDir, 0o755); err != nil {
					return errorf(CodeWorkspaceMaterializeFailed, "create host dir %q: %v", childRel, err)
				}
				seenDirs[childRel] = true
				m.originalDirs[childRel] = true
				if err := walk(childSandbox, childRel); err != nil {
					return err
				}
				continue
			}
			if !modeType.IsRegular() && modeType != 0 {
				// Devices, FIFOs, sockets in the workspace are refused: they cannot
				// be represented faithfully in a host temp copy.
				return errorf(CodeWorkspaceMaterializeFailed,
					"the session workspace contains a non-regular file at %q", childSandbox)
			}
			info, statErr := fsys.Stat(ctx, childSandbox)
			if statErr != nil {
				return errorf(CodeWorkspaceMaterializeFailed, "stat workspace %q: %v", childSandbox, statErr)
			}
			if info.IsDir() {
				hostDir := filepath.Join(workspaceDir, filepath.FromSlash(childRel))
				if err := os.MkdirAll(hostDir, 0o755); err != nil {
					return errorf(CodeWorkspaceMaterializeFailed, "create host dir %q: %v", childRel, err)
				}
				seenDirs[childRel] = true
				m.originalDirs[childRel] = true
				if err := walk(childSandbox, childRel); err != nil {
					return err
				}
				continue
			}
			mode := info.Mode().Perm()
			if mode == 0 {
				mode = 0o644
			}
			hostFile := filepath.Join(workspaceDir, filepath.FromSlash(childRel))
			hash, size, copyErr := copyWorkspaceFileToHost(ctx, fsys, childSandbox, hostFile, mode)
			if copyErr != nil {
				return copyErr
			}
			// Ensure an existing path cannot be a symlink inside the host root: the
			// host file was created by us with O_CREATE|O_TRUNC under a fresh root,
			// and Lstat verifies it is a regular file.
			if info, lerr := os.Lstat(hostFile); lerr != nil || !info.Mode().IsRegular() {
				return errorf(CodeWorkspaceMaterializeFailed, "host copy of %q is not a regular file", childRel)
			}
			m.original[childRel] = materializedFile{hash: hash, mode: mode, size: size}
		}
		return nil
	}
	return walk(m.prefix, "")
}

func copyWorkspaceFileToHost(ctx context.Context, fsys WorkspaceFS, sandboxPath, hostPath string, mode iofs.FileMode) (string, int64, error) {
	if err := os.MkdirAll(filepath.Dir(hostPath), 0o755); err != nil {
		return "", 0, errorf(CodeWorkspaceMaterializeFailed, "create host parent dir: %v", err)
	}
	reader, err := fsys.OpenRead(ctx, sandboxPath)
	if err != nil {
		return "", 0, errorf(CodeWorkspaceMaterializeFailed, "read workspace %q: %v", sandboxPath, err)
	}
	defer reader.Close()
	file, err := os.OpenFile(hostPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return "", 0, errorf(CodeWorkspaceMaterializeFailed, "open host copy %q: %v", hostPath, err)
	}
	hasher := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(file, hasher), reader)
	closeErr := file.Close()
	if copyErr != nil {
		return "", 0, errorf(CodeWorkspaceMaterializeFailed, "copy workspace file %q: %v", sandboxPath, copyErr)
	}
	if closeErr != nil {
		return "", 0, errorf(CodeWorkspaceMaterializeFailed, "close host copy %q: %v", sandboxPath, closeErr)
	}
	return hex.EncodeToString(hasher.Sum(nil)), size, nil
}

// Reconcile copies the process's changes back into the session filesystem:
// created and modified regular files are streamed through WriteStream, deleted
// files and empty directories are removed, unchanged files are skipped. A
// symlink anywhere in the materialized root is refused (typed
// workspace_materialize_failed) and nothing is written back: a host process
// could otherwise turn a session path into a link to a host file.
func (m *MaterializedWorkspace) Reconcile(ctx context.Context, fsys WorkspaceFS) error {
	if m == nil || fsys == nil {
		return nil
	}
	workspaceDir := m.WorkspaceDir()
	present := make(map[string]materializedFile)
	presentDirs := make(map[string]bool)
	var walk func(dir, rel string) error
	walk = func(dir, rel string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return errorf(CodeWorkspaceMaterializeFailed, "scan host temp workspace: %v", err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
				return errorf(CodeWorkspaceMaterializeFailed, "host temp workspace entry %q has an invalid name", name)
			}
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			full := filepath.Join(dir, name)
			info, lerr := os.Lstat(full)
			if lerr != nil {
				return errorf(CodeWorkspaceMaterializeFailed, "stat host temp entry %q: %v", childRel, lerr)
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return errorf(CodeWorkspaceMaterializeFailed,
					"the host process created a symbolic link at workspace path %q; symlinks are refused", childRel)
			}
			if info.IsDir() {
				presentDirs[childRel] = true
				if err := walk(full, childRel); err != nil {
					return err
				}
				continue
			}
			if !info.Mode().IsRegular() {
				return errorf(CodeWorkspaceMaterializeFailed,
					"the host process created a non-regular file at workspace path %q", childRel)
			}
			mode := info.Mode().Perm()
			if mode == 0 {
				mode = 0o644
			}
			hash, size, herr := hashHostFile(full)
			if herr != nil {
				return errorf(CodeWorkspaceMaterializeFailed, "read host temp entry %q: %v", childRel, herr)
			}
			present[childRel] = materializedFile{hash: hash, mode: mode, size: size}
		}
		return nil
	}
	if err := walk(workspaceDir, ""); err != nil {
		return err
	}

	// Reconcile order is significant for the production layerfs workspace: a
	// new file's parent directory path must already exist when the file is
	// streamed in (gbashfs OpenFile requires the parent directory node; it does
	// not create parents), and a directory path that became a file must be
	// removed before the file is written at the same path. So:
	//   1. deleted files (deepest first),
	//   2. removed directories (deepest first; this also clears a dir path that
	//      is now a file, and a file path that is now a directory was cleared
	//      by step 1),
	//   3. new directories (shallowest first, so parents exist),
	//   4. created/modified files (sorted; parents exist by now).
	deleted := make([]string, 0)
	for rel := range m.original {
		if _, ok := present[rel]; !ok {
			deleted = append(deleted, rel)
		}
	}
	sort.Slice(deleted, func(i, j int) bool {
		di, dj := strings.Count(deleted[i], "/"), strings.Count(deleted[j], "/")
		if di != dj {
			return di > dj
		}
		return deleted[i] > deleted[j]
	})
	for _, rel := range deleted {
		if err := fsys.Remove(ctx, m.prefix+"/"+rel); err != nil && !isNotExist(err) {
			return errorf(CodeWorkspaceMaterializeFailed, "remove deleted workspace file %q: %v", rel, err)
		}
	}
	removedDirs := make([]string, 0)
	for rel := range m.originalDirs {
		if !presentDirs[rel] {
			removedDirs = append(removedDirs, rel)
		}
	}
	sort.Slice(removedDirs, func(i, j int) bool {
		di, dj := strings.Count(removedDirs[i], "/"), strings.Count(removedDirs[j], "/")
		if di != dj {
			return di > dj
		}
		return removedDirs[i] > removedDirs[j]
	})
	for _, rel := range removedDirs {
		if err := fsys.Remove(ctx, m.prefix+"/"+rel); err != nil && !isNotExist(err) && !isNotEmpty(err) {
			return errorf(CodeWorkspaceMaterializeFailed, "remove workspace dir %q: %v", rel, err)
		}
	}
	newDirs := make([]string, 0)
	for rel := range presentDirs {
		if !m.originalDirs[rel] {
			newDirs = append(newDirs, rel)
		}
	}
	sort.Slice(newDirs, func(i, j int) bool {
		di, dj := strings.Count(newDirs[i], "/"), strings.Count(newDirs[j], "/")
		if di != dj {
			return di < dj
		}
		return newDirs[i] < newDirs[j]
	})
	for _, rel := range newDirs {
		if err := fsys.MkdirAll(ctx, m.prefix+"/"+rel, 0o755); err != nil {
			return errorf(CodeWorkspaceMaterializeFailed, "create workspace dir %q: %v", rel, err)
		}
	}
	changedFiles := make([]string, 0, len(present))
	for _, rel := range sortedKeys(present) {
		after := present[rel]
		if before, existed := m.original[rel]; existed && before.hash == after.hash && before.mode == after.mode {
			continue
		}
		changedFiles = append(changedFiles, rel)
	}
	for _, rel := range changedFiles {
		after := present[rel]
		hostFile := filepath.Join(workspaceDir, filepath.FromSlash(rel))
		reader, err := os.Open(hostFile)
		if err != nil {
			return errorf(CodeWorkspaceMaterializeFailed, "open changed workspace file %q: %v", rel, err)
		}
		writeErr := fsys.WriteStream(ctx, m.prefix+"/"+rel, after.mode, reader)
		_ = reader.Close()
		if writeErr != nil {
			return errorf(CodeWorkspaceMaterializeFailed, "write back workspace file %q: %v", rel, writeErr)
		}
	}
	return nil
}

// Cleanup removes the temp root. It is idempotent; a cleanup failure is a
// typed workspace_materialize_failed (design §4.4: fails closed on clean-up
// errors). A timed-out command keeps its temp root until its job settles: the
// job's goroutine owns the wrapper call, so Cleanup runs when the process ends.
func (m *MaterializedWorkspace) Cleanup() error {
	if m == nil || m.cleaned {
		return nil
	}
	m.cleaned = true
	if m.root == "" {
		return nil
	}
	remove := m.removeRoot
	if remove == nil {
		remove = removeTempRoot
	}
	if err := remove(m.root); err != nil {
		return errorf(CodeWorkspaceMaterializeFailed, "remove host temp root: %v", err)
	}
	return nil
}

func hashHostFile(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hasher := sha256.New()
	size, err := io.Copy(hasher, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hasher.Sum(nil)), size, nil
}

func sortedKeys(values map[string]materializedFile) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func isNotExist(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, iofs.ErrNotExist)
}

func isNotEmpty(err error) bool {
	if errors.Is(err, os.ErrInvalid) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "not empty")
}

// MaterializedPrefixFor returns the workspace prefix a session uses
// (documented single source for the wrapper's argv translation).
func MaterializedPrefixFor() string { return DefaultMaterializedPrefix }
