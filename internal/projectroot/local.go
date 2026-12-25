package projectroot

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	metadataDirName = "migrations"
	manifestName    = "manifest.json"
	defaultManifest = `{"schemaVersion":0}` + "\n"
)

var productPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
var pluginPattern = regexp.MustCompile(`^[a-z][a-z0-9._-]{1,63}$`)

// LocalProject is the local-directory ProjectHandle.
type LocalProject struct {
	id           string
	projectRoot  string
	product      string
	base         string
	quotaBytes   int64
	quotaEntries int
	quotaFor     func(pluginID string) Quota
}

var _ ProjectHandle = (*LocalProject)(nil)
var _ Purger = (*LocalProject)(nil)
var _ Importer = (*LocalProject)(nil)
var _ PluginLister = (*LocalProject)(nil)

// NewLocal builds a local project root. Missing product/plugin directories are
// created lazily by PluginDataRoot; the product base itself is checked or
// created here so a bad path fails at startup, not on first plugin write.
func NewLocal(opts LocalOptions) (*LocalProject, error) {
	projectRoot, err := filepath.Abs(strings.TrimSpace(opts.ProjectRoot))
	if err != nil || strings.TrimSpace(opts.ProjectRoot) == "" {
		return nil, fmt.Errorf("%w: project root is required", ErrInvalidPath)
	}
	product := strings.TrimSpace(opts.Product)
	if !productPattern.MatchString(product) || product == "." || product == ".." {
		return nil, fmt.Errorf("%w: product %q must be a lowercase path component", ErrInvalidPath, product)
	}
	base := strings.TrimSpace(opts.ProductRoot)
	if base == "" {
		base = filepath.Join(projectRoot, ".keel", "products", product)
	} else {
		base, err = filepath.Abs(base)
		if err != nil {
			return nil, fmt.Errorf("%w: product root: %v", ErrInvalidPath, err)
		}
	}
	if opts.QuotaBytes < 0 || opts.QuotaEntries < 0 {
		return nil, fmt.Errorf("%w: quota must not be negative", ErrInvalidPath)
	}
	if err := ensurePrivateDir(base); err != nil {
		return nil, err
	}
	return &LocalProject{
		id:           strings.TrimSpace(opts.ProjectID),
		projectRoot:  projectRoot,
		product:      product,
		base:         base,
		quotaBytes:   opts.QuotaBytes,
		quotaEntries: opts.QuotaEntries,
		quotaFor:     opts.QuotaFor,
	}, nil
}

func (p *LocalProject) ID() string { return p.id }

func (p *LocalProject) Kind() RootKind { return RootLocal }

func (p *LocalProject) Capabilities() Capabilities {
	return Capabilities{Kind: RootLocal, AtomicReplace: true, Quota: true, List: true, Remove: true, AtomicImport: true}
}

// AtomicImport reports the staged import: roots are swapped only after every
// entry, manifest and quota check passed.
func (p *LocalProject) AtomicImport() bool { return true }

func (p *LocalProject) quota(pluginID string) Quota {
	if p.quotaFor != nil {
		return p.quotaFor(pluginID)
	}
	return Quota{Bytes: p.quotaBytes, Entries: p.quotaEntries}
}

// PluginDataRoot creates/returns one plugin's scoped root. The layout is
// <base>/plugins/<plugin>/{data,cache,migrations}; only data/ counts toward
// quota and only data/ plus migrations/manifest.json is exported.
func (p *LocalProject) PluginDataRoot(ctx context.Context, pluginID string) (ScopedRoot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pluginID = strings.TrimSpace(pluginID)
	if !pluginPattern.MatchString(pluginID) {
		return nil, fmt.Errorf("%w: plugin id %q is not a safe path component", ErrInvalidPath, pluginID)
	}
	root := filepath.Join(p.base, "plugins", pluginID)
	if err := ensurePrivateDir(root); err != nil {
		return nil, err
	}
	for _, dir := range []string{"data", "cache", metadataDirName} {
		if err := ensurePrivateDir(filepath.Join(root, dir)); err != nil {
			return nil, err
		}
	}
	manifest := filepath.Join(root, metadataDirName, manifestName)
	if _, err := os.Stat(manifest); errorsIsNotExist(err) {
		if err := writeAtomic(manifest, []byte(defaultManifest), 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("projectroot: inspect migration manifest: %w", err)
	}
	return &localRoot{scopedRoot: newScopedRoot(pluginID, &localBackend{root: root}, p.quota(pluginID)), root: root}, nil
}

// Plugins lists the allocated plugin roots, sorted.
func (p *LocalProject) Plugins(ctx context.Context) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(p.base, "plugins"))
	if errorsIsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("projectroot: list plugins: %w", err)
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry.IsDir() && pluginPattern.MatchString(entry.Name()) {
			out = append(out, entry.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// Export streams a tar of every plugin's data/ and migrations/manifest.json.
// cache/ is excluded; no path outside the product base is read.
func (p *LocalProject) Export(ctx context.Context, w io.Writer, opts ExportOptions) error {
	if opts.IncludeCache {
		return fmt.Errorf("%w: cache is never exported", ErrUnsupported)
	}
	plugins, err := p.Plugins(ctx)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(w)
	defer tw.Close()
	for _, pluginID := range plugins {
		if err := ctx.Err(); err != nil {
			return err
		}
		for _, rel := range []string{"data", path.Join(metadataDirName, manifestName)} {
			if err := tarPath(ctx, tw, p.base, path.Join("plugins", pluginID, rel)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Import restores a tar produced by Export. Only plugins/<id>/data/** and
// plugins/<id>/migrations/manifest.json are accepted; cache and any path that
// escapes the product namespace are refused.
//
// The import is staged under the product namespace and published only after
// every entry parsed, every path/type/manifest validated and every plugin's
// quota checked. A failure before publish leaves the previous roots untouched;
// a failure during publish rolls back the roots already swapped.
func (p *LocalProject) Import(ctx context.Context, r io.Reader) error {
	staging, err := os.MkdirTemp(p.base, ".import-*")
	if err != nil {
		return fmt.Errorf("projectroot: create import staging: %w", err)
	}
	defer os.RemoveAll(staging)
	if err := os.Chmod(staging, 0o700); err != nil {
		return err
	}
	type stagedPlugin struct {
		id      string
		dir     string
		bytes   int64
		entries int64
	}
	staged := make(map[string]*stagedPlugin)
	tr := tar.NewReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("projectroot: read import: %w", err)
		}
		name, err := NormalizeRel(strings.TrimSuffix(header.Name, "/"))
		if err != nil {
			return err
		}
		if name == "" {
			continue
		}
		parts := strings.Split(name, "/")
		if len(parts) < 4 || parts[0] != "plugins" {
			return fmt.Errorf("%w: import entry %q is outside plugins/<id>/<kind>", ErrInvalidPath, header.Name)
		}
		pluginID := parts[1]
		if !pluginPattern.MatchString(pluginID) {
			return fmt.Errorf("%w: import plugin id %q", ErrInvalidPath, pluginID)
		}
		rel := path.Join(parts[2:]...)
		if underCache(rel) {
			continue
		}
		if !underData(rel) && rel != path.Join(metadataDirName, manifestName) {
			return fmt.Errorf("%w: import entry %q is not data/ or the migration manifest", ErrInvalidPath, header.Name)
		}
		plugin, ok := staged[pluginID]
		if !ok {
			dir := filepath.Join(staging, pluginID)
			if err := ensurePrivateDir(dir); err != nil {
				return err
			}
			plugin = &stagedPlugin{id: pluginID, dir: dir}
			staged[pluginID] = plugin
		}
		target := filepath.Join(plugin.dir, filepath.FromSlash(rel))
		if !IsInside(plugin.dir, target) {
			return ErrCrossPlugin
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := ensurePrivateDir(target); err != nil {
				return err
			}
		case tar.TypeReg:
			data, err := io.ReadAll(tr)
			if err != nil {
				return fmt.Errorf("projectroot: read import entry %q: %w", header.Name, err)
			}
			if rel == path.Join(metadataDirName, manifestName) {
				if err := validateImportManifest(data); err != nil {
					return fmt.Errorf("projectroot: import %q: %w", header.Name, err)
				}
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return err
			}
			mode := os.FileMode(header.Mode) & 0o777
			if mode == 0 {
				mode = 0o600
			}
			if err := os.WriteFile(target, data, mode); err != nil {
				return fmt.Errorf("projectroot: stage import entry %q: %w", header.Name, err)
			}
			if underData(rel) {
				plugin.entries++
				plugin.bytes += int64(len(data))
			}
		default:
			return fmt.Errorf("%w: import entry %q is not a regular file", ErrInvalidPath, header.Name)
		}
	}
	if len(staged) == 0 {
		return nil
	}
	// Quota and layout are validated before any visible root changes.
	ids := make([]string, 0, len(staged))
	for id, plugin := range staged {
		quota := p.quota(id)
		if quota.Bytes > 0 && plugin.bytes > quota.Bytes {
			return fmt.Errorf("%w: import for %s is %d bytes (limit %d)", ErrQuota, id, plugin.bytes, quota.Bytes)
		}
		if quota.Entries > 0 && plugin.entries > int64(quota.Entries) {
			return fmt.Errorf("%w: import for %s has %d entries (limit %d)", ErrQuota, id, plugin.entries, quota.Entries)
		}
		for _, dir := range []string{"data", "cache", metadataDirName} {
			if err := ensurePrivateDir(filepath.Join(plugin.dir, dir)); err != nil {
				return err
			}
		}
		manifest := filepath.Join(plugin.dir, metadataDirName, manifestName)
		if _, err := os.Stat(manifest); errorsIsNotExist(err) {
			if err := writeAtomic(manifest, []byte(defaultManifest), 0o600); err != nil {
				return err
			}
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	pluginsDir := filepath.Join(p.base, "plugins")
	if err := ensurePrivateDir(pluginsDir); err != nil {
		return err
	}
	type published struct {
		id     string
		root   string
		backup string
	}
	done := make([]published, 0, len(ids))
	rollback := func() {
		for i := len(done) - 1; i >= 0; i-- {
			_ = os.RemoveAll(done[i].root)
			if done[i].backup != "" {
				_ = os.Rename(done[i].backup, done[i].root)
			}
		}
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			rollback()
			return err
		}
		plugin := staged[id]
		root := filepath.Join(pluginsDir, id)
		backup := ""
		if info, err := os.Lstat(root); err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				rollback()
				return fmt.Errorf("%w: %s", ErrSymlink, root)
			}
			backup = filepath.Join(staging, ".backup-"+id)
			if err := os.Rename(root, backup); err != nil {
				rollback()
				return fmt.Errorf("projectroot: stage previous root %s: %w", id, err)
			}
		} else if !errorsIsNotExist(err) {
			rollback()
			return err
		}
		if err := os.Rename(plugin.dir, root); err != nil {
			if backup != "" {
				_ = os.Rename(backup, root)
			}
			rollback()
			return fmt.Errorf("projectroot: publish import root %s: %w", id, err)
		}
		done = append(done, published{id: id, root: root, backup: backup})
	}
	return nil
}

// validateImportManifest requires a JSON object with a non-negative numeric
// schemaVersion. The host does not run migrations, but it refuses a manifest a
// plugin could not read back.
func validateImportManifest(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		return fmt.Errorf("%w: migration manifest is not a JSON object", ErrInvalidPath)
	}
	value, ok := document["schemaVersion"]
	if !ok {
		return fmt.Errorf("%w: migration manifest has no schemaVersion", ErrInvalidPath)
	}
	number, ok := value.(json.Number)
	if !ok {
		return fmt.Errorf("%w: migration manifest schemaVersion is not a number", ErrInvalidPath)
	}
	version, err := number.Int64()
	if err != nil || version < 0 {
		return fmt.Errorf("%w: migration manifest schemaVersion must be a non-negative integer", ErrInvalidPath)
	}
	return nil
}

// PurgePlugin deletes one plugin root. It is the explicit purge; uninstall
// without it preserves the root for a reinstall.
func (p *LocalProject) PurgePlugin(ctx context.Context, pluginID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pluginID = strings.TrimSpace(pluginID)
	if !pluginPattern.MatchString(pluginID) {
		return fmt.Errorf("%w: plugin id %q", ErrInvalidPath, pluginID)
	}
	root := filepath.Join(p.base, "plugins", pluginID)
	if !IsInside(p.base, root) {
		return ErrCrossPlugin
	}
	info, err := os.Lstat(root)
	if errorsIsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return ErrSymlink
	}
	return os.RemoveAll(root)
}

// localBackend is the local-directory storage primitive. The shared
// scopedRoot validates every rel first; this type only refuses symlinks and
// keeps permissions private.
type localBackend struct {
	root string
}

var _ Backend = (*localBackend)(nil)

func (b *localBackend) Capabilities() Capabilities {
	return Capabilities{Kind: RootLocal, AtomicReplace: true, Quota: true, List: true, Remove: true}
}

func (b *localBackend) Read(ctx context.Context, rel string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target, err := b.resolve(rel, false)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(target)
	if errorsIsNotExist(err) {
		return nil, ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, ErrSymlink
	}
	return os.ReadFile(target)
}

func (b *localBackend) Write(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := b.resolve(rel, true)
	if err != nil {
		return err
	}
	if target == b.root {
		return fmt.Errorf("%w: a file path is required", ErrInvalidPath)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	if err := checkNoSymlink(b.root, filepath.Dir(target), true); err != nil {
		return err
	}
	if existing, err := os.Lstat(target); err == nil && existing.Mode()&os.ModeSymlink != 0 {
		return ErrSymlink
	}
	return writeAtomic(target, data, mode)
}

func (b *localBackend) Replace(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := b.resolve(rel, true)
	if err != nil {
		return err
	}
	if target == b.root {
		return fmt.Errorf("%w: a file path is required", ErrInvalidPath)
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	if err := checkNoSymlink(b.root, parent, true); err != nil {
		return err
	}
	return writeAtomic(target, data, mode)
}

func (b *localBackend) List(ctx context.Context, rel string) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target, err := b.resolve(rel, false)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(target)
	if errorsIsNotExist(err) {
		return nil, ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, ErrSymlink
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		child := filepath.Join(target, entry.Name())
		childInfo, err := os.Lstat(child)
		if err != nil {
			return nil, err
		}
		if childInfo.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: %s", ErrSymlink, child)
		}
		out = append(out, entryOf(rel, childInfo))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (b *localBackend) Stat(ctx context.Context, rel string) (Entry, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	target, err := b.resolve(rel, false)
	if err != nil {
		return Entry{}, err
	}
	info, err := os.Lstat(target)
	if errorsIsNotExist(err) {
		return Entry{}, ErrNotExist
	}
	if err != nil {
		return Entry{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return Entry{}, ErrSymlink
	}
	return entryOf(rel, info), nil
}

func (b *localBackend) Remove(ctx context.Context, rel string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := b.resolve(rel, false)
	if err != nil {
		return err
	}
	if target == b.root {
		return fmt.Errorf("%w: the plugin root itself cannot be removed through a scoped root", ErrInvalidPath)
	}
	info, err := os.Lstat(target)
	if errorsIsNotExist(err) {
		return ErrNotExist
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return ErrSymlink
	}
	return os.Remove(target)
}

func (b *localBackend) Usage(ctx context.Context) (int64, int64, error) {
	var bytes, entries int64
	err := filepath.WalkDir(filepath.Join(b.root, "data"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return ErrSymlink
		}
		if d.IsDir() {
			return nil
		}
		entries++
		bytes += info.Size()
		return nil
	})
	return bytes, entries, err
}

func (b *localBackend) resolve(rel string, allowMissing bool) (string, error) {
	target := b.root
	if rel != "" {
		target = filepath.Join(b.root, filepath.FromSlash(rel))
	}
	if !IsInside(b.root, target) {
		return "", ErrCrossPlugin
	}
	if err := checkNoSymlink(b.root, target, allowMissing); err != nil {
		return "", err
	}
	return target, nil
}

// localRoot is the concrete local ScopedRoot shape used by the sidecar path
// seam: it is a scopedRoot plus a PathLocator.
type localRoot struct {
	*scopedRoot
	root string
}

var _ PathLocator = (*localRoot)(nil)

func (r *localRoot) LocalPath() string { return r.root }

func (r *localRoot) ResolvePath(ctx context.Context, rel string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	clean, err := NormalizeRel(rel)
	if err != nil {
		return "", err
	}
	target := r.root
	if clean != "" {
		target = filepath.Join(r.root, filepath.FromSlash(clean))
	}
	if !IsInside(r.root, target) {
		return "", ErrCrossPlugin
	}
	if err := checkNoSymlink(r.root, target, true); err != nil {
		return "", err
	}
	return target, nil
}

func entryOf(parent string, info os.FileInfo) Entry {
	rel := strings.TrimSuffix(parent, "/")
	return Entry{
		Path:     path.Join(rel, info.Name()),
		Name:     info.Name(),
		IsDir:    info.IsDir(),
		Size:     info.Size(),
		Mode:     info.Mode(),
		Modified: info.ModTime().UTC(),
	}
}

func tarPath(ctx context.Context, tw *tar.Writer, root, rel string) error {
	target := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(target)
	if errorsIsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return ErrSymlink
	}
	if info.IsDir() {
		entries, err := os.ReadDir(target)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			return writeTarDir(tw, rel, info, info.ModTime().UTC())
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := tarPath(ctx, tw, root, path.Join(rel, entry.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	header.Name = path.Clean(filepath.ToSlash(rel))
	if err := tw.WriteHeader(header); err != nil {
		return err
	}
	file, err := os.Open(target)
	if err != nil {
		return err
	}
	_, err = io.Copy(tw, file)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func writeTarDir(tw *tar.Writer, rel string, info os.FileInfo, modified time.Time) error {
	header := &tar.Header{
		Typeflag: tar.TypeDir,
		Name:     path.Clean(filepath.ToSlash(rel)) + "/",
		Mode:     int64(info.Mode().Perm()),
		ModTime:  modified,
	}
	return tw.WriteHeader(header)
}

func writeAtomic(target string, data []byte, mode os.FileMode) error {
	parent := filepath.Dir(target)
	tmp, err := os.CreateTemp(parent, ".keel-write-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := renameWithRetry(tmpName, target); err != nil {
		return err
	}
	if dir, err := os.Open(parent); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func checkNoSymlink(root, target string, allowMissing bool) error {
	current := filepath.Clean(root)
	info, err := os.Lstat(current)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%w: %s", ErrSymlink, current)
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ErrCrossPlugin
	}
	if rel == "." {
		return nil
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errorsIsNotExist(err) {
			if allowMissing {
				return nil
			}
			return ErrNotExist
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s", ErrSymlink, current)
		}
	}
	return nil
}

func ensurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%w: %s", ErrSymlink, dir)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	return nil
}

// IsInside reports whether target stays inside root after lexical cleaning.
func IsInside(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func errorsIsNotExist(err error) bool { return err != nil && os.IsNotExist(err) }

func reservedPathName(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if upper == "" || strings.HasSuffix(upper, ".") || strings.HasSuffix(upper, " ") {
		return true
	}
	base := strings.SplitN(upper, ".", 2)[0]
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		return base[3] >= '1' && base[3] <= '9'
	}
	return false
}

// renameWithRetry lets a concurrent reader close its handle on Windows, where
// rename cannot replace a file that is currently open. Unix succeeds first try.
func renameWithRetry(src, dst string) error {
	var err error
	for i := 0; i < 200; i++ {
		if err = os.Rename(src, dst); err == nil {
			return nil
		}
		time.Sleep(5 * time.Millisecond)
	}
	return err
}
