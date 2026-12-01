// Package mutable adds a mutable, per-plugin namespace on top of the immutable
// layerfs content-addressed store.
//
// layerfs deliberately stores immutable objects: file bytes and canonical tree
// objects. A plugin data root is mutable, so this package keeps one JSON
// pointer per plugin (`pointers/<plugin>.json`) naming the current root tree
// and a monotonic revision. A write stores new file objects, rewrites the
// affected directory trees bottom-up, then atomically replaces the pointer with
// a temp file + fsync + rename. Readers therefore see either the old complete
// tree or the new complete tree, never a partial state.
//
// Tree objects themselves are immutable and content-addressed, so the revision
// history is the sequence of pointer documents (the object layer retains old
// trees until GC). This is the mutable layer fs needed by project roots; it is
// not a POSIX filesystem and does not pretend to be one.
package mutable

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/layerfs"
)

const (
	pointerVersion = 1
	pointerDir     = "pointers"
	objectDir      = "objects"
	tempPattern    = ".ptr-*"
	// DefaultFileMode is used when a caller passes a zero mode.
	DefaultFileMode os.FileMode = 0o600
)

// ErrNotFound reports a missing file or directory inside a plugin root.
var ErrNotFound = errors.New("layerfs/mutable: path does not exist")

// ErrInvalid reports an unsafe path, plugin id or manifest.
var ErrInvalid = errors.New("layerfs/mutable: invalid input")

// ErrQuota reports an import that exceeds a plugin's configured budget.
var ErrQuota = errors.New("layerfs/mutable: quota exceeded")

// ImportLimits is one plugin's byte/entry budget during import (0 = unlimited).
type ImportLimits struct {
	Bytes   int64
	Entries int64
}

// ImportOptions configures ImportWithOptions.
type ImportOptions struct {
	// Limits reports one plugin's budget. Nil means unlimited.
	Limits func(pluginID string) ImportLimits
}

// Options configures a Namespace.
type Options struct {
	// ChunkSize is the layerfs streaming buffer (0 uses the layerfs default).
	ChunkSize int
	// Now overrides the manifest clock (tests).
	Now func() time.Time
}

// Manifest is the current pointer of one plugin root.
type Manifest struct {
	Version   int          `json:"version"`
	Plugin    string       `json:"plugin"`
	Revision  int64        `json:"revision"`
	Tree      layerfs.Hash `json:"tree"`
	UpdatedAt time.Time    `json:"updatedAt"`
}

// Entry is one directory listing entry.
type Entry struct {
	Name     string
	Dir      bool
	Size     int64
	Mode     os.FileMode
	Modified time.Time
}

// Namespace owns the pointer directory and one layerfs Store.
type Namespace struct {
	root     string
	pointers string
	store    *layerfs.Store
	now      func() time.Time

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// Open opens (and creates) a mutable namespace rooted at dir.
func Open(dir string, opts Options) (*Namespace, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, fmt.Errorf("%w: a namespace root is required", ErrInvalid)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: resolve namespace root: %v", ErrInvalid, err)
	}
	pointers := filepath.Join(abs, pointerDir)
	if err := os.MkdirAll(pointers, 0o700); err != nil {
		return nil, fmt.Errorf("%w: create pointer directory: %v", ErrInvalid, err)
	}
	store, err := layerfs.Open(filepath.Join(abs, objectDir), layerfs.Options{ChunkSize: opts.ChunkSize})
	if err != nil {
		return nil, err
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Namespace{root: abs, pointers: pointers, store: store, now: now, locks: make(map[string]*sync.Mutex)}, nil
}

// Close releases the layerfs store.
func (n *Namespace) Close() error {
	if n == nil || n.store == nil {
		return nil
	}
	return n.store.Close()
}

// Store exposes the underlying immutable store (audits and tests).
func (n *Namespace) Store() *layerfs.Store { return n.store }

func (n *Namespace) lock(pluginID string) *sync.Mutex {
	n.mu.Lock()
	defer n.mu.Unlock()
	lock, ok := n.locks[pluginID]
	if !ok {
		lock = &sync.Mutex{}
		n.locks[pluginID] = lock
	}
	return lock
}

func (n *Namespace) pointerPath(pluginID string) string {
	return filepath.Join(n.pointers, pluginID+".json")
}

// Root returns the mutable root of one plugin, creating data/, cache/,
// migrations/ and migrations/manifest.json on first use.
func (n *Namespace) Root(pluginID string) (*Root, error) {
	if !safeComponent(pluginID) {
		return nil, fmt.Errorf("%w: plugin id %q", ErrInvalid, pluginID)
	}
	lock := n.lock(pluginID)
	lock.Lock()
	defer lock.Unlock()

	manifest, err := n.readManifest(pluginID)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		manifest = Manifest{Version: pointerVersion, Plugin: pluginID}
	}
	tree, err := n.load(manifest.Tree)
	if err != nil {
		return nil, err
	}
	if tree == nil {
		tree = &node{dir: true, children: make(map[string]*node)}
	}
	changed, err := n.ensureLayout(tree)
	if err != nil {
		return nil, err
	}
	if manifest.Tree == "" || changed {
		if err := n.commit(pluginID, manifest, tree); err != nil {
			return nil, err
		}
	}
	return &Root{namespace: n, pluginID: pluginID}, nil
}

// Manifest reports one plugin's current pointer without creating it.
func (n *Namespace) Manifest(pluginID string) (Manifest, error) {
	if !safeComponent(pluginID) {
		return Manifest{}, fmt.Errorf("%w: plugin id %q", ErrInvalid, pluginID)
	}
	return n.readManifest(pluginID)
}

// Plugins lists allocated plugin roots, sorted.
func (n *Namespace) Plugins() ([]string, error) {
	entries, err := os.ReadDir(n.pointers)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		pluginID := strings.TrimSuffix(name, ".json")
		if safeComponent(pluginID) {
			out = append(out, pluginID)
		}
	}
	sort.Strings(out)
	return out, nil
}

// Purge removes one plugin's pointer. Immutable objects are left to the
// store's retention GC; the namespace no longer references them.
func (n *Namespace) Purge(pluginID string) error {
	if !safeComponent(pluginID) {
		return fmt.Errorf("%w: plugin id %q", ErrInvalid, pluginID)
	}
	lock := n.lock(pluginID)
	lock.Lock()
	defer lock.Unlock()
	err := os.Remove(n.pointerPath(pluginID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Export streams every plugin's data/ and migrations/manifest.json in the same
// tar layout as the local adapter. cache/ is never included.
func (n *Namespace) Export(ctx context.Context, w io.Writer) error {
	plugins, err := n.Plugins()
	if err != nil {
		return err
	}
	tw := tar.NewWriter(w)
	defer tw.Close()
	for _, pluginID := range plugins {
		if err := ctx.Err(); err != nil {
			return err
		}
		root, err := n.Root(pluginID)
		if err != nil {
			return err
		}
		if err := root.export(ctx, tw, path.Join("plugins", pluginID)); err != nil {
			return err
		}
	}
	return nil
}

// Import restores a tar produced by Export (or the local adapter).
func (n *Namespace) Import(ctx context.Context, r io.Reader) error {
	return n.ImportWithOptions(ctx, r, ImportOptions{})
}

// ImportWithOptions restores a tar in two phases: every entry is validated and
// written to the object store first, then each plugin's pointer is atomically
// replaced. A validation/quota failure changes no visible root; a pointer
// write failure restores the pointers already published.
func (n *Namespace) ImportWithOptions(ctx context.Context, r io.Reader, opts ImportOptions) error {
	trees := make(map[string]*node)
	bytesUsed := make(map[string]int64)
	entriesUsed := make(map[string]int64)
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
			return fmt.Errorf("layerfs/mutable: read import: %w", err)
		}
		rel, err := safeRel(strings.TrimSuffix(header.Name, "/"))
		if err != nil {
			return err
		}
		if rel == "" {
			continue
		}
		parts := strings.Split(rel, "/")
		if len(parts) < 4 || parts[0] != "plugins" {
			return fmt.Errorf("%w: import entry %q is outside plugins/<id>/<kind>", ErrInvalid, header.Name)
		}
		pluginID := parts[1]
		if !safeComponent(pluginID) {
			return fmt.Errorf("%w: import plugin id %q", ErrInvalid, pluginID)
		}
		inner := path.Join(parts[2:]...)
		if under(inner, "cache") {
			continue
		}
		if !under(inner, "data") && inner != path.Join("migrations", "manifest.json") {
			return fmt.Errorf("%w: import entry %q is not data/ or the migration manifest", ErrInvalid, header.Name)
		}
		tree, ok := trees[pluginID]
		if !ok {
			tree = &node{dir: true, children: make(map[string]*node)}
			trees[pluginID] = tree
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := ensureNodeDir(tree, inner); err != nil {
				return err
			}
		case tar.TypeReg:
			data, err := io.ReadAll(tr)
			if err != nil {
				return fmt.Errorf("layerfs/mutable: read import entry %q: %w", header.Name, err)
			}
			if inner == path.Join("migrations", "manifest.json") {
				if err := validateImportManifest(data); err != nil {
					return fmt.Errorf("layerfs/mutable: import %q: %w", header.Name, err)
				}
			}
			mode := os.FileMode(header.Mode) & 0o777
			if mode == 0 {
				mode = DefaultFileMode
			}
			hash, size, err := n.store.PutBytes(data)
			if err != nil {
				return err
			}
			if err := setImportFile(tree, inner, hash, mode, size); err != nil {
				return err
			}
			if under(inner, "data") {
				bytesUsed[pluginID] += size
				entriesUsed[pluginID]++
			}
		default:
			return fmt.Errorf("%w: import entry %q is not a regular file", ErrInvalid, header.Name)
		}
	}
	if len(trees) == 0 {
		return nil
	}
	ids := make([]string, 0, len(trees))
	hashes := make(map[string]layerfs.Hash, len(trees))
	for id, tree := range trees {
		if opts.Limits != nil {
			limits := opts.Limits(id)
			if limits.Bytes > 0 && bytesUsed[id] > limits.Bytes {
				return fmt.Errorf("%w: import for %s is %d bytes (limit %d)", ErrQuota, id, bytesUsed[id], limits.Bytes)
			}
			if limits.Entries > 0 && entriesUsed[id] > limits.Entries {
				return fmt.Errorf("%w: import for %s has %d entries (limit %d)", ErrQuota, id, entriesUsed[id], limits.Entries)
			}
		}
		if _, err := n.ensureLayout(tree); err != nil {
			return err
		}
		hash, err := n.persist(tree)
		if err != nil {
			return err
		}
		hashes[id] = hash
		ids = append(ids, id)
	}
	sort.Strings(ids)
	restore := make(map[string]previousPointer, len(ids))
	published := make([]string, 0, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			n.rollbackPointers(published, restore)
			return err
		}
		raw, err := os.ReadFile(n.pointerPath(id))
		if err == nil {
			restore[id] = previousPointer{raw: raw, exists: true}
		} else if errors.Is(err, os.ErrNotExist) {
			restore[id] = previousPointer{}
		} else {
			n.rollbackPointers(published, restore)
			return err
		}
		if err := n.publishTree(id, hashes[id]); err != nil {
			n.rollbackPointers(published, restore)
			return err
		}
		published = append(published, id)
	}
	return nil
}

func (n *Namespace) publishTree(pluginID string, hash layerfs.Hash) error {
	manifest, err := n.readManifest(pluginID)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		manifest = Manifest{Version: pointerVersion, Plugin: pluginID}
	}
	manifest.Tree = hash
	manifest.Revision++
	manifest.UpdatedAt = n.now()
	raw, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	return atomicWrite(n.pointerPath(pluginID), raw)
}

func (n *Namespace) rollbackPointers(published []string, restore map[string]previousPointer) {
	for i := len(published) - 1; i >= 0; i-- {
		id := published[i]
		previous := restore[id]
		if previous.exists {
			_ = atomicWrite(n.pointerPath(id), previous.raw)
			continue
		}
		_ = os.Remove(n.pointerPath(id))
	}
}

// previousPointer is the pointer bytes saved before a publish.
type previousPointer struct {
	raw    []byte
	exists bool
}

func ensureNodeDir(root *node, rel string) error {
	current := root
	for _, part := range strings.Split(rel, "/") {
		child, ok := current.children[part]
		if ok && !child.dir {
			return fmt.Errorf("%w: %q is a file, not a directory", ErrInvalid, part)
		}
		if !ok {
			child = &node{dir: true, children: make(map[string]*node)}
			current.children[part] = child
		}
		current = child
	}
	return nil
}

func setImportFile(root *node, rel string, hash layerfs.Hash, mode os.FileMode, size int64) error {
	parts := strings.Split(rel, "/")
	current := root
	for _, part := range parts[:len(parts)-1] {
		child, ok := current.children[part]
		if ok && !child.dir {
			return fmt.Errorf("%w: %q is a file, not a directory", ErrInvalid, part)
		}
		if !ok {
			child = &node{dir: true, children: make(map[string]*node)}
			current.children[part] = child
		}
		current = child
	}
	name := parts[len(parts)-1]
	if existing, ok := current.children[name]; ok && existing.dir {
		return fmt.Errorf("%w: %q is a directory", ErrInvalid, rel)
	}
	current.children[name] = &node{hash: hash, mode: mode, size: size}
	return nil
}

func validateImportManifest(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		return fmt.Errorf("%w: migration manifest is not a JSON object", ErrInvalid)
	}
	value, ok := document["schemaVersion"]
	if !ok {
		return fmt.Errorf("%w: migration manifest has no schemaVersion", ErrInvalid)
	}
	number, ok := value.(json.Number)
	if !ok {
		return fmt.Errorf("%w: migration manifest schemaVersion is not a number", ErrInvalid)
	}
	version, err := number.Int64()
	if err != nil || version < 0 {
		return fmt.Errorf("%w: migration manifest schemaVersion must be a non-negative integer", ErrInvalid)
	}
	return nil
}

// Root is one plugin's mutable namespace.
type Root struct {
	namespace *Namespace
	pluginID  string
}

// PluginID is the root's plugin id.
func (r *Root) PluginID() string { return r.pluginID }

// Revision reports the current pointer revision (0 before the first commit).
func (r *Root) Revision() (int64, error) {
	manifest, err := r.namespace.readManifest(r.pluginID)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	return manifest.Revision, err
}

// Read returns one file's bytes.
func (r *Root) Read(ctx context.Context, rel string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	clean, err := safeRel(rel)
	if err != nil {
		return nil, err
	}
	manifest, err := r.manifest()
	if err != nil {
		return nil, err
	}
	tree, err := r.namespace.load(manifest.Tree)
	if err != nil {
		return nil, err
	}
	leaf, err := lookup(tree, clean)
	if err != nil {
		return nil, err
	}
	if leaf.dir {
		return nil, fmt.Errorf("%w: %q is a directory", ErrInvalid, rel)
	}
	object, err := r.namespace.store.Open(leaf.hash)
	if err != nil {
		return nil, err
	}
	defer object.Close()
	raw, err := io.ReadAll(object)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// Write stores one file and atomically publishes a new tree revision.
func (r *Root) Write(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	return r.write(ctx, rel, data, mode)
}

// Replace is Write with the same atomic pointer publication. layerfs has no
// partial-file window, so both operations have Replace's guarantee.
func (r *Root) Replace(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	return r.write(ctx, rel, data, mode)
}

func (r *Root) write(ctx context.Context, rel string, data []byte, mode os.FileMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := safeRel(rel)
	if err != nil {
		return err
	}
	if clean == "" {
		return fmt.Errorf("%w: a file path is required", ErrInvalid)
	}
	if mode == 0 {
		mode = DefaultFileMode
	}
	lock := r.namespace.lock(r.pluginID)
	lock.Lock()
	defer lock.Unlock()

	manifest, err := r.manifest()
	if err != nil {
		return err
	}
	tree, err := r.namespace.load(manifest.Tree)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	hash, size, err := r.namespace.store.PutBytes(data)
	if err != nil {
		return err
	}
	parts := strings.Split(clean, "/")
	dir := tree
	for _, part := range parts[:len(parts)-1] {
		next, ok := dir.children[part]
		if ok && !next.dir {
			return fmt.Errorf("%w: %q is a file, not a directory", ErrInvalid, part)
		}
		if !ok {
			next = &node{dir: true, children: make(map[string]*node)}
			dir.children[part] = next
		}
		dir = next
	}
	name := parts[len(parts)-1]
	if existing, ok := dir.children[name]; ok && existing.dir {
		return fmt.Errorf("%w: %q is a directory", ErrInvalid, clean)
	}
	dir.children[name] = &node{hash: hash, mode: mode, size: size}
	return r.namespace.commit(r.pluginID, manifest, tree)
}

// List returns one directory's entries.
func (r *Root) List(ctx context.Context, rel string) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	clean, err := safeRel(rel)
	if err != nil {
		return nil, err
	}
	manifest, err := r.manifest()
	if err != nil {
		return nil, err
	}
	tree, err := r.namespace.load(manifest.Tree)
	if err != nil {
		return nil, err
	}
	dir, err := lookup(tree, clean)
	if err != nil {
		return nil, err
	}
	if !dir.dir {
		return nil, fmt.Errorf("%w: %q is not a directory", ErrInvalid, rel)
	}
	out := make([]Entry, 0, len(dir.children))
	for name, child := range dir.children {
		out = append(out, Entry{Name: name, Dir: child.dir, Size: child.size, Mode: child.mode, Modified: manifest.UpdatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Stat returns one entry.
func (r *Root) Stat(ctx context.Context, rel string) (Entry, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	clean, err := safeRel(rel)
	if err != nil {
		return Entry{}, err
	}
	manifest, err := r.manifest()
	if err != nil {
		return Entry{}, err
	}
	tree, err := r.namespace.load(manifest.Tree)
	if err != nil {
		return Entry{}, err
	}
	entry, err := lookup(tree, clean)
	if err != nil {
		return Entry{}, err
	}
	name := path.Base(clean)
	if clean == "" {
		name = ""
	}
	return Entry{Name: name, Dir: entry.dir, Size: entry.size, Mode: entry.mode, Modified: manifest.UpdatedAt}, nil
}

// Remove deletes one file or an empty directory and publishes a revision.
func (r *Root) Remove(ctx context.Context, rel string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := safeRel(rel)
	if err != nil {
		return err
	}
	if clean == "" {
		return fmt.Errorf("%w: the plugin root itself cannot be removed", ErrInvalid)
	}
	lock := r.namespace.lock(r.pluginID)
	lock.Lock()
	defer lock.Unlock()
	manifest, err := r.manifest()
	if err != nil {
		return err
	}
	tree, err := r.namespace.load(manifest.Tree)
	if err != nil {
		return err
	}
	parts := strings.Split(clean, "/")
	dir := tree
	for _, part := range parts[:len(parts)-1] {
		next, ok := dir.children[part]
		if !ok {
			return ErrNotFound
		}
		if !next.dir {
			return ErrNotFound
		}
		dir = next
	}
	name := parts[len(parts)-1]
	target, ok := dir.children[name]
	if !ok {
		return ErrNotFound
	}
	if target.dir && len(target.children) > 0 {
		return fmt.Errorf("%w: directory %q is not empty", ErrInvalid, clean)
	}
	delete(dir.children, name)
	return r.namespace.commit(r.pluginID, manifest, tree)
}

// Usage reports the persistent data/ tree's bytes and file count.
func (r *Root) Usage(ctx context.Context) (int64, int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	manifest, err := r.manifest()
	if err != nil {
		return 0, 0, err
	}
	tree, err := r.namespace.load(manifest.Tree)
	if err != nil {
		return 0, 0, err
	}
	data, ok := tree.children["data"]
	if !ok || !data.dir {
		return 0, 0, nil
	}
	var bytes, entries int64
	var walk func(*node) error
	walk = func(dir *node) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		for _, child := range dir.children {
			if child.dir {
				if err := walk(child); err != nil {
					return err
				}
				continue
			}
			entries++
			bytes += child.size
		}
		return nil
	}
	if err := walk(data); err != nil {
		return 0, 0, err
	}
	return bytes, entries, nil
}

// ExportPrefix writes one plugin's data/ and migration manifest under prefix.
func (r *Root) ExportPrefix(ctx context.Context, tw *tar.Writer, prefix string) error {
	return r.export(ctx, tw, prefix)
}

func (r *Root) export(ctx context.Context, tw *tar.Writer, prefix string) error {
	manifest, err := r.manifest()
	if err != nil {
		return err
	}
	tree, err := r.namespace.load(manifest.Tree)
	if err != nil {
		return err
	}
	data, err := lookup(tree, "data")
	if err != nil {
		data = &node{dir: true, children: make(map[string]*node)}
	}
	if err := r.exportDir(ctx, tw, data, path.Join(prefix, "data"), manifest.UpdatedAt); err != nil {
		return err
	}
	migration, err := lookup(tree, "migrations/manifest.json")
	if err == nil && !migration.dir {
		return r.exportFile(tw, migration, path.Join(prefix, "migrations", "manifest.json"), manifest.UpdatedAt)
	}
	return nil
}

func (r *Root) exportDir(ctx context.Context, tw *tar.Writer, dir *node, name string, modified time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	names := make([]string, 0, len(dir.children))
	for child := range dir.children {
		names = append(names, child)
	}
	sort.Strings(names)
	if len(names) == 0 {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name + "/", Mode: 0o700, ModTime: modified}); err != nil {
			return err
		}
		return nil
	}
	for _, child := range names {
		entry := dir.children[child]
		if entry.dir {
			if err := r.exportDir(ctx, tw, entry, path.Join(name, child), modified); err != nil {
				return err
			}
			continue
		}
		if err := r.exportFile(tw, entry, path.Join(name, child), modified); err != nil {
			return err
		}
	}
	return nil
}

func (r *Root) exportFile(tw *tar.Writer, leaf *node, name string, modified time.Time) error {
	object, err := r.namespace.store.Open(leaf.hash)
	if err != nil {
		return err
	}
	defer object.Close()
	mode := leaf.mode
	if mode == 0 {
		mode = DefaultFileMode
	}
	if err := tw.WriteHeader(&tar.Header{
		Typeflag: tar.TypeReg,
		Name:     name,
		Mode:     int64(mode.Perm()),
		Size:     leaf.size,
		ModTime:  modified,
	}); err != nil {
		return err
	}
	_, err = io.Copy(tw, object)
	return err
}

func (r *Root) manifest() (Manifest, error) {
	manifest, err := r.namespace.readManifest(r.pluginID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Manifest{}, fmt.Errorf("%w: plugin root is not allocated", ErrNotFound)
		}
		return Manifest{}, err
	}
	return manifest, nil
}

// --- pointer and object model ---------------------------------------------

type node struct {
	dir      bool
	children map[string]*node
	hash     layerfs.Hash
	mode     os.FileMode
	size     int64
}

func (n *Namespace) readManifest(pluginID string) (Manifest, error) {
	raw, err := os.ReadFile(n.pointerPath(pluginID))
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("%w: decode pointer %s: %v", ErrInvalid, pluginID, err)
	}
	if manifest.Version != pointerVersion || manifest.Plugin != pluginID || manifest.Tree == "" {
		return Manifest{}, fmt.Errorf("%w: pointer %s is malformed", ErrInvalid, pluginID)
	}
	if !manifest.Tree.Valid() {
		return Manifest{}, fmt.Errorf("%w: pointer %s has an invalid tree", ErrInvalid, pluginID)
	}
	return manifest, nil
}

func (n *Namespace) commit(pluginID string, manifest Manifest, tree *node) error {
	hash, err := n.persist(tree)
	if err != nil {
		return err
	}
	manifest.Version = pointerVersion
	manifest.Plugin = pluginID
	manifest.Tree = hash
	manifest.Revision++
	manifest.UpdatedAt = n.now()
	raw, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	return atomicWrite(n.pointerPath(pluginID), raw)
}

func (n *Namespace) persist(dir *node) (layerfs.Hash, error) {
	names := make([]string, 0, len(dir.children))
	for name := range dir.children {
		names = append(names, name)
	}
	sort.Strings(names)
	entries := make([]layerfs.TreeEntry, 0, len(names))
	for _, name := range names {
		child := dir.children[name]
		if child.dir {
			hash, err := n.persist(child)
			if err != nil {
				return "", err
			}
			entries = append(entries, layerfs.TreeEntry{Name: name, Kind: layerfs.TreeDir, Hash: hash, Mode: 0o700})
			continue
		}
		mode := child.mode
		if mode == 0 {
			mode = DefaultFileMode
		}
		entries = append(entries, layerfs.TreeEntry{
			Name: name, Kind: layerfs.TreeFile, Hash: child.hash, Mode: uint32(mode.Perm()), Size: child.size,
		})
	}
	return n.store.PutTree(entries)
}

func (n *Namespace) load(hash layerfs.Hash) (*node, error) {
	if hash == "" {
		return &node{dir: true, children: make(map[string]*node)}, nil
	}
	return n.loadTree(hash, 0)
}

const maxTreeDepth = 256

func (n *Namespace) loadTree(hash layerfs.Hash, depth int) (*node, error) {
	if depth > maxTreeDepth {
		return nil, fmt.Errorf("%w: tree depth exceeds %d", ErrInvalid, maxTreeDepth)
	}
	entries, err := n.store.Tree(hash)
	if err != nil {
		return nil, err
	}
	root := &node{dir: true, children: make(map[string]*node, len(entries))}
	for _, entry := range entries {
		switch entry.Kind {
		case layerfs.TreeDir:
			child, err := n.loadTree(entry.Hash, depth+1)
			if err != nil {
				return nil, err
			}
			root.children[entry.Name] = child
		case layerfs.TreeFile:
			root.children[entry.Name] = &node{hash: entry.Hash, mode: os.FileMode(entry.Mode & 0o777), size: entry.Size}
		default:
			return nil, fmt.Errorf("%w: tree entry %q has kind %q", ErrInvalid, entry.Name, entry.Kind)
		}
	}
	return root, nil
}

func (n *Namespace) ensureLayout(tree *node) (bool, error) {
	changed := false
	for _, dir := range []string{"data", "cache", "migrations"} {
		child, ok := tree.children[dir]
		if ok && child.dir {
			continue
		}
		tree.children[dir] = &node{dir: true, children: make(map[string]*node)}
		changed = true
	}
	migrations := tree.children["migrations"]
	if _, ok := migrations.children["manifest.json"]; !ok {
		hash, size, err := n.store.PutBytes([]byte(`{"schemaVersion":0}` + "\n"))
		if err != nil {
			return false, err
		}
		migrations.children["manifest.json"] = &node{hash: hash, mode: DefaultFileMode, size: size}
		changed = true
	}
	return changed, nil
}

func lookup(root *node, rel string) (*node, error) {
	if rel == "" {
		return root, nil
	}
	current := root
	for _, part := range strings.Split(rel, "/") {
		child, ok := current.children[part]
		if !ok {
			return nil, ErrNotFound
		}
		current = child
	}
	return current, nil
}

func safeRel(rel string) (string, error) {
	if strings.Contains(rel, "\\") {
		return "", fmt.Errorf("%w: backslash in %q", ErrInvalid, rel)
	}
	if rel == "" {
		return "", nil
	}
	if strings.ContainsRune(rel, 0) || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("%w: path %q", ErrInvalid, rel)
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("%w: path component %q", ErrInvalid, part)
		}
	}
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%w: path %q", ErrInvalid, rel)
	}
	if len(clean) > 4096 || strings.Count(clean, "/") >= maxTreeDepth {
		return "", fmt.Errorf("%w: path %q exceeds the depth/length limit", ErrInvalid, rel)
	}
	return clean, nil
}

var pluginIDPattern = regexp.MustCompile(`^[a-z][a-z0-9._-]{1,63}$`)

func safeComponent(name string) bool {
	return pluginIDPattern.MatchString(name)
}

func under(rel, dir string) bool {
	return rel == dir || strings.HasPrefix(rel, dir+"/")
}

func atomicWrite(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, tempPattern)
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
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
	if err := renameWithRetry(name, target); err != nil {
		return err
	}
	if handle, err := os.Open(dir); err == nil {
		_ = handle.Sync()
		_ = handle.Close()
	}
	return nil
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
