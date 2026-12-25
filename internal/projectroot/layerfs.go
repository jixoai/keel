package projectroot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/jixoai/keel/internal/layerfs/mutable"
)

// LayerFSOptions configures the layerfs adapter. The project root is a mutable
// per-plugin namespace over internal/layerfs (content-addressed immutable
// objects plus an atomic tree pointer per plugin).
type LayerFSOptions struct {
	// ProjectID is the opaque project identity returned by ID.
	ProjectID string
	// ProjectRoot is the project directory; the default namespace lives under
	// <ProjectRoot>/.keel/products/<Product>/layerfs.
	ProjectRoot string
	// Product is the product namespace below <project>/.keel/products.
	Product string
	// ProductRoot overrides the product base directory.
	ProductRoot string
	// QuotaBytes and QuotaEntries bound data/ by default.
	QuotaBytes   int64
	QuotaEntries int
	// QuotaFor overrides the default quota per plugin id.
	QuotaFor func(pluginID string) Quota
	// ChunkSize is the layerfs streaming buffer (0 uses the default).
	ChunkSize int
}

// LayerFSProject is the layerfs ProjectHandle.
type LayerFSProject struct {
	id           string
	projectRoot  string
	product      string
	base         string
	namespace    *mutable.Namespace
	quotaBytes   int64
	quotaEntries int
	quotaFor     func(string) Quota
}

var _ ProjectHandle = (*LayerFSProject)(nil)
var _ Purger = (*LayerFSProject)(nil)
var _ Importer = (*LayerFSProject)(nil)
var _ PluginLister = (*LayerFSProject)(nil)

// NewLayerFS opens the mutable namespace.
func NewLayerFS(opts LayerFSOptions) (*LayerFSProject, error) {
	projectRoot := strings.TrimSpace(opts.ProjectRoot)
	if projectRoot == "" {
		return nil, fmt.Errorf("%w: project root is required", ErrInvalidPath)
	}
	projectRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("%w: project root: %v", ErrInvalidPath, err)
	}
	product := strings.TrimSpace(opts.Product)
	if !productPattern.MatchString(product) || product == "." || product == ".." {
		return nil, fmt.Errorf("%w: product %q must be a lowercase path component", ErrInvalidPath, product)
	}
	base := strings.TrimSpace(opts.ProductRoot)
	if base == "" {
		base = filepath.Join(projectRoot, ".keel", "products", product, "layerfs")
	} else {
		base = filepath.Join(base, "layerfs")
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return nil, fmt.Errorf("%w: product root: %v", ErrInvalidPath, err)
	}
	if opts.QuotaBytes < 0 || opts.QuotaEntries < 0 {
		return nil, fmt.Errorf("%w: quota must not be negative", ErrInvalidPath)
	}
	namespace, err := mutable.Open(base, mutable.Options{ChunkSize: opts.ChunkSize})
	if err != nil {
		return nil, err
	}
	return &LayerFSProject{
		id:           strings.TrimSpace(opts.ProjectID),
		projectRoot:  projectRoot,
		product:      product,
		base:         base,
		namespace:    namespace,
		quotaBytes:   opts.QuotaBytes,
		quotaEntries: opts.QuotaEntries,
		quotaFor:     opts.QuotaFor,
	}, nil
}

func (p *LayerFSProject) ID() string { return p.id }

func (p *LayerFSProject) Kind() RootKind { return RootLayerFS }

func (p *LayerFSProject) Capabilities() Capabilities {
	return Capabilities{Kind: RootLayerFS, AtomicReplace: true, Quota: true, List: true, Remove: true, AtomicImport: true}
}

// AtomicImport reports the two-phase pointer import.
func (p *LayerFSProject) AtomicImport() bool { return true }

func (p *LayerFSProject) quota(pluginID string) Quota {
	if p.quotaFor != nil {
		return p.quotaFor(pluginID)
	}
	return Quota{Bytes: p.quotaBytes, Entries: p.quotaEntries}
}

// PluginDataRoot returns one plugin's mutable root, creating the standard
// layout on first use.
func (p *LayerFSProject) PluginDataRoot(ctx context.Context, pluginID string) (ScopedRoot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pluginID = strings.TrimSpace(pluginID)
	if !pluginPattern.MatchString(pluginID) {
		return nil, fmt.Errorf("%w: plugin id %q is not a safe path component", ErrInvalidPath, pluginID)
	}
	root, err := p.namespace.Root(pluginID)
	if err != nil {
		return nil, err
	}
	return newScopedRoot(pluginID, &layerfsBackend{root: root}, p.quota(pluginID)), nil
}

func (p *LayerFSProject) Plugins(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return p.namespace.Plugins()
}

func (p *LayerFSProject) Export(ctx context.Context, w io.Writer, opts ExportOptions) error {
	if opts.IncludeCache {
		return fmt.Errorf("%w: cache is never exported", ErrUnsupported)
	}
	return p.namespace.Export(ctx, w)
}

func (p *LayerFSProject) Import(ctx context.Context, r io.Reader) error {
	err := p.namespace.ImportWithOptions(ctx, r, mutable.ImportOptions{
		Limits: func(pluginID string) mutable.ImportLimits {
			quota := p.quota(pluginID)
			return mutable.ImportLimits{Bytes: quota.Bytes, Entries: int64(quota.Entries)}
		},
	})
	if errors.Is(err, mutable.ErrQuota) {
		return fmt.Errorf("%w: %v", ErrQuota, err)
	}
	if errors.Is(err, mutable.ErrInvalid) {
		return fmt.Errorf("%w: %v", ErrInvalidPath, err)
	}
	return err
}

func (p *LayerFSProject) PurgePlugin(ctx context.Context, pluginID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return p.namespace.Purge(strings.TrimSpace(pluginID))
}

// Close releases the underlying store. The project handle is unusable after.
func (p *LayerFSProject) Close() error {
	if p == nil || p.namespace == nil {
		return nil
	}
	return p.namespace.Close()
}

type layerfsBackend struct {
	root *mutable.Root
}

var _ Backend = (*layerfsBackend)(nil)

func (b *layerfsBackend) Capabilities() Capabilities {
	return Capabilities{Kind: RootLayerFS, AtomicReplace: true, Quota: true, List: true, Remove: true}
}

func (b *layerfsBackend) Read(ctx context.Context, rel string) ([]byte, error) {
	raw, err := b.root.Read(ctx, rel)
	if err == mutable.ErrNotFound {
		return nil, ErrNotExist
	}
	return raw, err
}

func (b *layerfsBackend) Write(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	return b.root.Write(ctx, rel, data, mode)
}

func (b *layerfsBackend) Replace(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	return b.root.Replace(ctx, rel, data, mode)
}

func (b *layerfsBackend) List(ctx context.Context, rel string) ([]Entry, error) {
	entries, err := b.root.List(ctx, rel)
	if err == mutable.ErrNotFound {
		return nil, ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, Entry{
			Path:     path.Join(rel, entry.Name),
			Name:     entry.Name,
			IsDir:    entry.Dir,
			Size:     entry.Size,
			Mode:     entry.Mode,
			Modified: entry.Modified,
		})
	}
	return out, nil
}

func (b *layerfsBackend) Stat(ctx context.Context, rel string) (Entry, error) {
	entry, err := b.root.Stat(ctx, rel)
	if err == mutable.ErrNotFound {
		return Entry{}, ErrNotExist
	}
	if err != nil {
		return Entry{}, err
	}
	name := entry.Name
	if name == "" {
		name = path.Base(rel)
	}
	return Entry{
		Path:     rel,
		Name:     name,
		IsDir:    entry.Dir,
		Size:     entry.Size,
		Mode:     entry.Mode,
		Modified: entry.Modified,
	}, nil
}

func (b *layerfsBackend) Remove(ctx context.Context, rel string) error {
	err := b.root.Remove(ctx, rel)
	if err == mutable.ErrNotFound {
		return ErrNotExist
	}
	return err
}

func (b *layerfsBackend) Usage(ctx context.Context) (int64, int64, error) {
	return b.root.Usage(ctx)
}
