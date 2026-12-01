package projectroot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
)

// Backend is the storage seam behind one plugin's ScopedRoot. A backend sees
// only relative paths that NormalizeRel already validated, so local, layerfs
// and remote adapters share exactly one containment, quota and entry-metadata
// implementation (scopedRoot) and differ only in how bytes are stored.
//
// A backend owns *physical* safety: the local adapter refuses symlinks, while
// layerfs/remote cannot have one. It never sees the project root or another
// plugin's namespace.
type Backend interface {
	// Capabilities reports what this backend can guarantee for every root.
	Capabilities() Capabilities
	Read(ctx context.Context, rel string) ([]byte, error)
	Write(ctx context.Context, rel string, data []byte, mode os.FileMode) error
	Replace(ctx context.Context, rel string, data []byte, mode os.FileMode) error
	List(ctx context.Context, rel string) ([]Entry, error)
	Stat(ctx context.Context, rel string) (Entry, error)
	Remove(ctx context.Context, rel string) error
	// Usage reports the persistent data/ tree's bytes and file count.
	Usage(ctx context.Context) (bytes, entries int64, err error)
}

// PathLocator is implemented by a ScopedRoot backed by a local directory. A
// sidecar may receive that path (plus a host marker); a root without a local
// path is never handed to a sidecar.
type PathLocator interface {
	LocalPath() string
	// ResolvePath maps one relative path to an absolute path after the same
	// containment/symlink checks as the root. The host calls it for every
	// sidecar path request.
	ResolvePath(ctx context.Context, rel string) (string, error)
}

// Purger is implemented by a project backend that can remove one plugin's
// entire root. It is only called for an explicit purge.
type Purger interface {
	PurgePlugin(ctx context.Context, pluginID string) error
}

// Importer is implemented by a project backend that can restore an export.
type Importer interface {
	Import(ctx context.Context, r io.Reader) error
}

// AtomicImportReporter marks an Importer whose restore publishes whole plugin
// roots atomically (staged or server-side). A remote server advertises
// Capabilities.AtomicImport only for such a project.
type AtomicImportReporter interface {
	AtomicImport() bool
}

// PluginLister is implemented by a project backend that can enumerate the
// plugin roots it owns (export/import and remote discovery).
type PluginLister interface {
	Plugins(ctx context.Context) ([]string, error)
}

// scopedRoot is the one ScopedRoot implementation. It owns path normalization,
// quota accounting and the capability gate; backends implement only storage.
type scopedRoot struct {
	pluginID string
	backend  Backend
	quota    Quota
}

var _ ScopedRoot = (*scopedRoot)(nil)

func newScopedRoot(pluginID string, backend Backend, quota Quota) *scopedRoot {
	return &scopedRoot{pluginID: pluginID, backend: backend, quota: quota}
}

func (r *scopedRoot) PluginID() string { return r.pluginID }

func (r *scopedRoot) Capabilities() Capabilities { return r.backend.Capabilities() }

func (r *scopedRoot) Read(ctx context.Context, rel string) ([]byte, error) {
	clean, err := NormalizeRel(rel)
	if err != nil {
		return nil, err
	}
	return r.backend.Read(ctx, clean)
}

func (r *scopedRoot) Write(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	return r.write(ctx, rel, data, mode, false)
}

func (r *scopedRoot) Replace(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	if !r.backend.Capabilities().AtomicReplace {
		return fmt.Errorf("%w: backend %s cannot replace atomically", ErrCapability, r.backend.Capabilities().Kind)
	}
	return r.write(ctx, rel, data, mode, true)
}

func (r *scopedRoot) write(ctx context.Context, rel string, data []byte, mode os.FileMode, replace bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := NormalizeRel(rel)
	if err != nil {
		return err
	}
	if clean == "" {
		return fmt.Errorf("%w: a file path is required", ErrInvalidPath)
	}
	if err := r.checkQuota(ctx, clean, int64(len(data))); err != nil {
		return err
	}
	if replace {
		return r.backend.Replace(ctx, clean, data, mode)
	}
	return r.backend.Write(ctx, clean, data, mode)
}

func (r *scopedRoot) List(ctx context.Context, rel string) ([]Entry, error) {
	clean, err := NormalizeRel(rel)
	if err != nil {
		return nil, err
	}
	entries, err := r.backend.List(ctx, clean)
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries, nil
}

func (r *scopedRoot) Stat(ctx context.Context, rel string) (Entry, error) {
	clean, err := NormalizeRel(rel)
	if err != nil {
		return Entry{}, err
	}
	return r.backend.Stat(ctx, clean)
}

func (r *scopedRoot) Remove(ctx context.Context, rel string) error {
	clean, err := NormalizeRel(rel)
	if err != nil {
		return err
	}
	if clean == "" {
		return fmt.Errorf("%w: the plugin root itself cannot be removed through a scoped root", ErrInvalidPath)
	}
	return r.backend.Remove(ctx, clean)
}

func (r *scopedRoot) Quota(ctx context.Context) (int64, int64, error) {
	if !r.backend.Capabilities().Quota {
		return 0, 0, fmt.Errorf("%w: backend %s does not report quota", ErrCapability, r.backend.Capabilities().Kind)
	}
	used, _, err := r.backend.Usage(ctx)
	limit, _ := r.limits(ctx)
	if errors.Is(err, ErrNotExist) {
		return 0, limit, nil
	}
	return used, limit, err
}

// QuotaDetail is Quota plus the persistent file count.
func (r *scopedRoot) QuotaDetail(ctx context.Context) (int64, int64, int64, error) {
	if !r.backend.Capabilities().Quota {
		return 0, 0, 0, fmt.Errorf("%w: backend %s does not report quota", ErrCapability, r.backend.Capabilities().Kind)
	}
	used, entries, err := r.backend.Usage(ctx)
	limit, _ := r.limits(ctx)
	if errors.Is(err, ErrNotExist) {
		return 0, limit, 0, nil
	}
	return used, limit, entries, err
}

// QuotaDetail is implemented by a scoped root that can also report its entry
// count (Quota only returns bytes). The remote server uses it for its usage
// wire response.
type QuotaDetail interface {
	QuotaDetail(ctx context.Context) (used, limit, entries int64, err error)
}

// QuotaLimits lets a backend report the limit it enforces when the caller did
// not configure one locally (a remote mount owns its quota). A zero limit means
// unlimited.
type QuotaLimits interface {
	QuotaLimits(ctx context.Context) (bytes, entries int64, err error)
}

func (r *scopedRoot) limits(ctx context.Context) (int64, int64) {
	bytes, entries := r.quota.Bytes, int64(r.quota.Entries)
	if bytes != 0 && entries != 0 {
		return bytes, entries
	}
	if reporter, ok := r.backend.(QuotaLimits); ok {
		remoteBytes, remoteEntries, err := reporter.QuotaLimits(ctx)
		if err == nil {
			if bytes == 0 {
				bytes = remoteBytes
			}
			if entries == 0 {
				entries = remoteEntries
			}
		}
	}
	return bytes, entries
}

// checkQuota enforces the persistent data/ tree budget before a write. cache/
// and host-owned migrations/ do not count; a backend without the quota
// capability skipped this check only because the host already refused a plugin
// that requires it (Require).
func (r *scopedRoot) checkQuota(ctx context.Context, rel string, incoming int64) error {
	if r.quota.Bytes <= 0 && r.quota.Entries <= 0 {
		return nil
	}
	if !r.backend.Capabilities().Quota {
		return nil
	}
	if !underData(rel) {
		return nil
	}
	usedBytes, usedEntries, err := r.backend.Usage(ctx)
	if err != nil && !errors.Is(err, ErrNotExist) {
		return err
	}
	old := int64(0)
	existing := false
	if entry, statErr := r.backend.Stat(ctx, rel); statErr == nil && !entry.IsDir {
		old, existing = entry.Size, true
	}
	nextBytes := usedBytes - old + incoming
	if r.quota.Bytes > 0 && nextBytes > r.quota.Bytes {
		return fmt.Errorf("%w: %d bytes would exceed %d", ErrQuota, nextBytes, r.quota.Bytes)
	}
	if r.quota.Entries > 0 {
		nextEntries := usedEntries
		if !existing {
			nextEntries++
		}
		if nextEntries > int64(r.quota.Entries) {
			return fmt.Errorf("%w: %d entries would exceed %d", ErrQuota, nextEntries, r.quota.Entries)
		}
	}
	return nil
}

func underData(rel string) bool {
	return rel == "data" || strings.HasPrefix(rel, "data/")
}

func underCache(rel string) bool {
	return rel == "cache" || strings.HasPrefix(rel, "cache/")
}

// NormalizeRel validates one caller-supplied relative path and returns its
// canonical slash form ("" means the root itself). Every adapter calls this
// before touching a backend; a second, divergent path implementation is a bug.
//
// Rejected: empty components, ".", "..", absolute/volume paths, NUL, backslash
// (a separator on Windows and a literal on POSIX) and platform-reserved names.
func NormalizeRel(rel string) (string, error) {
	if strings.IndexByte(rel, 0) >= 0 {
		return "", fmt.Errorf("%w: NUL byte", ErrInvalidPath)
	}
	if rel == "" {
		return "", nil
	}
	if strings.Contains(rel, "\\") {
		return "", fmt.Errorf("%w: backslash in %q", ErrInvalidPath, rel)
	}
	if path.IsAbs(rel) {
		return "", fmt.Errorf("%w: absolute path %q", ErrInvalidPath, rel)
	}
	if volume := volumeName(rel); volume != "" {
		return "", fmt.Errorf("%w: volume-qualified path %q", ErrInvalidPath, rel)
	}
	for _, part := range strings.Split(rel, "/") {
		switch part {
		case "":
			return "", fmt.Errorf("%w: empty path component in %q", ErrInvalidPath, rel)
		case ".":
			return "", fmt.Errorf("%w: dot path component in %q", ErrInvalidPath, rel)
		case "..":
			return "", fmt.Errorf("%w: traversal %q", ErrCrossPlugin, rel)
		}
		if reservedPathName(part) {
			return "", fmt.Errorf("%w: reserved name %q", ErrInvalidPath, part)
		}
	}
	clean := path.Clean(rel)
	if clean == "." {
		return "", nil
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", ErrCrossPlugin
	}
	return clean, nil
}

// volumeName isolates the Windows drive-letter check so POSIX builds do not
// need filepath semantics for caller input.
func volumeName(rel string) string {
	if len(rel) >= 2 && rel[1] == ':' {
		c := rel[0]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			return rel[:2]
		}
	}
	return ""
}
