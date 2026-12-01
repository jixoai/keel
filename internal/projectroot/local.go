package projectroot

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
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
}

var _ ProjectHandle = (*LocalProject)(nil)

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
	}, nil
}

func (p *LocalProject) ID() string { return p.id }

func (p *LocalProject) Kind() RootKind { return RootLocal }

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
	return &localRoot{root: root, quotaBytes: p.quotaBytes, quotaEntries: p.quotaEntries}, nil
}

// Export streams a tar of every plugin's data/ and migrations/manifest.json.
// cache/ is excluded; no path outside the product base is read.
func (p *LocalProject) Export(ctx context.Context, w io.Writer, opts ExportOptions) error {
	if opts.IncludeCache {
		return fmt.Errorf("%w: cache is never exported", ErrUnsupported)
	}
	pluginsDir := filepath.Join(p.base, "plugins")
	entries, err := os.ReadDir(pluginsDir)
	if errorsIsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("projectroot: list plugins: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	tw := tar.NewWriter(w)
	defer tw.Close()
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.IsDir() || !pluginPattern.MatchString(entry.Name()) {
			continue
		}
		for _, rel := range []string{"data", filepath.Join(metadataDirName, manifestName)} {
			if err := tarPath(ctx, tw, p.base, filepath.Join("plugins", entry.Name(), rel)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *LocalProject) PurgePlugin(pluginID string) error {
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

type localRoot struct {
	root         string
	quotaBytes   int64
	quotaEntries int
}

var _ ScopedRoot = (*localRoot)(nil)

func (r *localRoot) Capabilities() Capabilities {
	return Capabilities{AtomicReplace: true, Quota: true, List: true, Remove: true}
}

func (r *localRoot) Read(ctx context.Context, rel string) ([]byte, error) {
	target, err := r.target(rel, false)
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

func (r *localRoot) Write(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := r.target(rel, true)
	if err != nil {
		return err
	}
	if target == r.root {
		return fmt.Errorf("%w: a file path is required", ErrInvalidPath)
	}
	if err := r.checkQuota(target, int64(len(data)), mode); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	if err := checkNoSymlink(r.root, filepath.Dir(target), true); err != nil {
		return err
	}
	if existing, err := os.Lstat(target); err == nil && existing.Mode()&os.ModeSymlink != 0 {
		return ErrSymlink
	}
	return os.WriteFile(target, data, mode)
}

func (r *localRoot) Replace(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := r.target(rel, true)
	if err != nil {
		return err
	}
	if target == r.root {
		return fmt.Errorf("%w: a file path is required", ErrInvalidPath)
	}
	if err := r.checkQuota(target, int64(len(data)), mode); err != nil {
		return err
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	if err := checkNoSymlink(r.root, parent, true); err != nil {
		return err
	}
	return writeAtomic(target, data, mode)
}

func (r *localRoot) List(ctx context.Context, rel string) ([]Entry, error) {
	target, err := r.target(rel, false)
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

func (r *localRoot) Stat(ctx context.Context, rel string) (Entry, error) {
	target, err := r.target(rel, false)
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

func (r *localRoot) Remove(ctx context.Context, rel string) error {
	target, err := r.target(rel, false)
	if err != nil {
		return err
	}
	if target == r.root {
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

func (r *localRoot) Quota(ctx context.Context) (int64, int64, error) {
	bytes, _, err := r.usage(ctx)
	if errorsIsNotExist(err) {
		return 0, r.quotaBytes, nil
	}
	return bytes, r.quotaBytes, err
}

// usage returns the persistent data/ tree's bytes and file count.
func (r *localRoot) usage(ctx context.Context) (int64, int64, error) {
	var bytes, entries int64
	err := filepath.WalkDir(filepath.Join(r.root, "data"), func(path string, d os.DirEntry, err error) error {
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

func (r *localRoot) target(rel string, allowMissing bool) (string, error) {
	target, err := securePath(r.root, rel)
	if err != nil {
		return "", err
	}
	if err := checkNoSymlink(r.root, target, allowMissing); err != nil {
		return "", err
	}
	return target, nil
}

func (r *localRoot) checkQuota(target string, incoming int64, mode os.FileMode) error {
	if r.quotaBytes <= 0 && r.quotaEntries <= 0 {
		return nil
	}
	rel, err := filepath.Rel(r.root, target)
	if err != nil {
		return err
	}
	rel = filepath.ToSlash(rel)
	if rel == "cache" || strings.HasPrefix(rel, "cache/") {
		return nil
	}
	usedBytes, usedEntries, err := r.usage(context.Background())
	if err != nil && !errorsIsNotExist(err) {
		return err
	}
	old := int64(0)
	exists := false
	if info, err := os.Lstat(target); err == nil && info.Mode().IsRegular() {
		old = info.Size()
		exists = true
	}
	if r.quotaBytes > 0 && usedBytes-old+incoming > r.quotaBytes {
		return fmt.Errorf("%w: %d bytes would exceed %d", ErrQuota, usedBytes-old+incoming, r.quotaBytes)
	}
	if r.quotaEntries > 0 {
		next := usedEntries
		if !exists && incoming >= 0 {
			next++
		}
		if next > int64(r.quotaEntries) {
			return fmt.Errorf("%w: %d entries would exceed %d", ErrQuota, next, r.quotaEntries)
		}
	}
	return nil
}

func entryOf(parent string, info os.FileInfo) Entry {
	return Entry{
		Path:     path.Join(strings.TrimPrefix(filepath.ToSlash(parent), "./"), info.Name()),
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
			return writeTarDir(tw, rel, info)
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := tarPath(ctx, tw, root, filepath.Join(rel, entry.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	header.Name = filepath.ToSlash(rel)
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

func writeTarDir(tw *tar.Writer, rel string, info os.FileInfo) error {
	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	header.Name = filepath.ToSlash(rel) + "/"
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
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	if dir, err := os.Open(parent); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func securePath(root, rel string) (string, error) {
	if strings.IndexByte(rel, 0) >= 0 {
		return "", fmt.Errorf("%w: NUL byte", ErrInvalidPath)
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("%w: absolute path %q", ErrInvalidPath, rel)
	}
	if volume := filepath.VolumeName(rel); volume != "" {
		return "", fmt.Errorf("%w: volume-qualified path %q", ErrInvalidPath, rel)
	}
	clean := path.Clean(strings.ReplaceAll(rel, "\\", "/"))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%w: traversal %q", ErrCrossPlugin, rel)
	}
	if clean == "." {
		clean = ""
	}
	if clean != "" {
		for _, part := range strings.Split(clean, "/") {
			if part == "" || part == "." || part == ".." {
				return "", fmt.Errorf("%w: path component %q", ErrInvalidPath, part)
			}
			if reservedPathName(part) {
				return "", fmt.Errorf("%w: reserved name %q", ErrInvalidPath, part)
			}
		}
	}
	target := filepath.Join(root, filepath.FromSlash(clean))
	if !IsInside(root, target) {
		return "", ErrCrossPlugin
	}
	return target, nil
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
