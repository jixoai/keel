// Package projectroot defines the product-owned project file root exposed to
// plugins. It is deliberately independent of the plugin package store: a
// plugin's structured state belongs to its storage namespace, while this root
// is for file artifacts (data, cache, migrations).
package projectroot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// RootKind is the backend of a project root.
type RootKind string

const (
	// RootLocal is a local directory owned by the host.
	RootLocal RootKind = "local"
	// RootLayerFS is a mutable product namespace over the immutable layerfs
	// content layer (internal/layerfs/mutable).
	RootLayerFS RootKind = "layerfs"
	// RootRemote is a capability-backed remote mount.
	RootRemote RootKind = "remote"
)

// Errors callers match with errors.Is.
var (
	// ErrInvalidPath reports an absolute path, traversal, NUL or reserved name.
	ErrInvalidPath = errors.New("projectroot: invalid path")
	// ErrNotExist reports a missing entry.
	ErrNotExist = errors.New("projectroot: path does not exist")
	// ErrSymlink reports a symlink in a path that must be regular.
	ErrSymlink = errors.New("projectroot: symlink escape is refused")
	// ErrQuota reports a write that would exceed the plugin root quota.
	ErrQuota = errors.New("projectroot: quota exceeded")
	// ErrCrossPlugin reports an access that escapes the plugin root.
	ErrCrossPlugin = errors.New("projectroot: cross-plugin access is refused")
	// ErrUnsupported reports an adapter/capability this build does not provide.
	ErrUnsupported = errors.New("projectroot: operation is unsupported")
	// ErrCapability reports a plugin that requires a ScopedRoot capability its
	// backend cannot guarantee. The host fails that plugin closed instead of
	// handing it a weaker implementation silently.
	ErrCapability = errors.New("projectroot: required capability is unavailable")
	// ErrUnauthorized reports a sidecar path request with an unknown marker.
	ErrUnauthorized = errors.New("projectroot: sidecar data-root marker is not valid")
	// ErrConfig reports an unusable project data-root configuration (for
	// example remote without a URL or token).
	ErrConfig = errors.New("projectroot: invalid project data-root configuration")
)

// Capabilities describes what one scoped root can guarantee. A plugin that
// requires a missing capability fails closed instead of receiving a weaker
// implementation silently.
type Capabilities struct {
	// Kind is the backend that reported these capabilities.
	Kind          RootKind
	AtomicReplace bool
	Quota         bool
	List          bool
	Remove        bool
	// AtomicImport reports a server-side import that publishes a whole plugin
	// root atomically (remote) or a backend whose Import is staged and swapped
	// (local/layerfs).
	AtomicImport bool
}

// Quota is one plugin root's byte/entry budget. Zero means unlimited. It only
// applies to the persistent data/ tree: cache/ is disposable and migrations/
// is host-owned.
type Quota struct {
	Bytes   int64
	Entries int
}

// Requirements is the capability set a plugin needs from its data root. A
// backend that cannot guarantee one refuses the plugin with ErrCapability.
type Requirements struct {
	AtomicReplace bool
	Quota         bool
	List          bool
	Remove        bool
}

// Missing returns the capability names a backend lacks, sorted.
func (c Capabilities) Missing(required Requirements) []string {
	var missing []string
	if required.AtomicReplace && !c.AtomicReplace {
		missing = append(missing, "atomic-replace")
	}
	if required.Quota && !c.Quota {
		missing = append(missing, "quota")
	}
	if required.List && !c.List {
		missing = append(missing, "list")
	}
	if required.Remove && !c.Remove {
		missing = append(missing, "remove")
	}
	return missing
}

// Require refuses a root that cannot guarantee required. It is the only
// capability gate: a plugin never receives a root weaker than it declared.
func Require(root ScopedRoot, required Requirements) error {
	if root == nil {
		return fmt.Errorf("%w: no data root", ErrCapability)
	}
	if missing := root.Capabilities().Missing(required); len(missing) > 0 {
		return fmt.Errorf("%w: backend %s lacks %s", ErrCapability, root.Capabilities().Kind, strings.Join(missing, ", "))
	}
	return nil
}

// Entry is one file or directory relative to a scoped root.
type Entry struct {
	Path     string      `json:"path"`
	Name     string      `json:"name"`
	IsDir    bool        `json:"isDir"`
	Size     int64       `json:"size"`
	Mode     os.FileMode `json:"mode"`
	Modified time.Time   `json:"modified"`
}

// ExportOptions configures ProjectHandle.Export. Cache is never exported;
// IncludeCache exists only to make an attempted inclusion an explicit error in
// tests, not a silent choice.
type ExportOptions struct {
	IncludeCache bool
}

// ProjectHandle is the opaque product project file contract. A plugin only
// receives a ScopedRoot; it never receives this handle, the project root or
// another plugin's root.
type ProjectHandle interface {
	ID() string
	Kind() RootKind
	PluginDataRoot(ctx context.Context, pluginID string) (ScopedRoot, error)
	Export(ctx context.Context, w io.Writer, opts ExportOptions) error
}

// ScopedRoot is one plugin's file root. Every relative path is resolved by the
// adapter; callers never join raw filesystem paths.
type ScopedRoot interface {
	Read(ctx context.Context, rel string) ([]byte, error)
	Write(ctx context.Context, rel string, data []byte, mode os.FileMode) error
	Replace(ctx context.Context, rel string, data []byte, mode os.FileMode) error
	List(ctx context.Context, rel string) ([]Entry, error)
	Stat(ctx context.Context, rel string) (Entry, error)
	Remove(ctx context.Context, rel string) error
	Quota(ctx context.Context) (used, limit int64, err error)
	Capabilities() Capabilities
}

// LocalOptions configures the local-directory adapter.
type LocalOptions struct {
	// ProjectID is the opaque project identity returned by ID.
	ProjectID string
	// ProjectRoot is the project directory (absolute).
	ProjectRoot string
	// Product is the product namespace below <project>/.keel/products.
	Product string
	// ProductRoot overrides the default product base directory. It is absolute
	// after config path-origin resolution.
	ProductRoot string
	// QuotaBytes and QuotaEntries bound the persistent data/ tree. Zero means
	// unlimited; cache is always disposable and excluded.
	QuotaBytes   int64
	QuotaEntries int
	// QuotaFor overrides the default quota for one plugin id. Nil uses
	// QuotaBytes/QuotaEntries for every plugin.
	QuotaFor func(pluginID string) Quota
}
