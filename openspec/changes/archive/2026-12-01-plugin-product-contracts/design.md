# Design: plugin-product-contracts

## 1. Namespaced metadata

### 1.1 Shape

`plugin.yaml` gains one optional field:

```yaml
metadata:
  lens.fde2e.com/apps:
    - id: geo
      label: GEO
      icon: radar
      order: 20
      route: /lens/apps/geo
  acme.example/panel:
    title: Acme
```

The Go type is a dedicated value, not `map[string]any`:

```go
type ProductMetadata map[string]json.RawMessage
```

The YAML decoder converts each value to canonical JSON bytes. A key is the
product namespace; the value is opaque to Keel. Unknown namespaces are kept.

### 1.2 Validation

- Key grammar: `<reverse-domain>/<name>`; lower-case ASCII labels, dot-separated
  domain, at least one dot, no leading/trailing dot or hyphen, `name` matching
  `[a-z0-9][a-z0-9._-]*`. Example: `lens.fde2e.com/apps`.
- Values must be JSON-compatible (mapping/sequence/scalar/null), not YAML tags,
  binary, timestamps or anchors that change meaning. The decoder normalizes to
  JSON; duplicate keys are rejected by YAML strict mode.
- Limits: total canonical JSON ≤64 KiB; each key ≤128 bytes; each value ≤16 KiB;
  nesting depth ≤8; at most 128 namespaces. Exceeding any limit is a
  field-level `metadata` error.
- Keel does not validate the product's inner schema. A product ships its own
  schema (for Lens, `lens.app.schema.json`) and validates after reading the API.
- No secret values: metadata is returned by the plugin API and visible to
  clients. A product must not put tokens in it; Keel cannot detect every secret,
  so the contract states the prohibition and products enforce it.

### 1.3 Hashing and lifecycle

Canonical JSON (sorted keys, no insignificant whitespace) is part of the
package content hash and pack revision. Metadata therefore changes the hash when
it changes, and install/update cannot silently drop it. The package store keeps
the manifest; enable/disable only changes lifecycle state; uninstall removes the
package and its metadata together. A metadata-only update follows normal
package update/version rules (the manifest is part of the package, so the
package version must change if the product wants a new revision).

### 1.4 API and trust boundary

`PluginView` gains:

```go
Metadata map[string]json.RawMessage `json:"metadata,omitempty"`
```

`GET /v1/plugins` and `GET /v1/plugins/{id}` return it verbatim. The field is
additive; clients that do not know a namespace ignore it. Keel MUST NOT use
metadata for scheduling, tool discovery, permissions, quota or execution.
Products MUST treat it as untrusted display data: no HTML/JS injection, no
direct DOM insertion, icon values resolved through a product allowlist.

## 2. Project file roots

### 2.1 Contracts

```go
type ProjectHandle interface {
    ID() string
    Kind() RootKind // local | layerfs | remote
    PluginDataRoot(ctx context.Context, pluginID string) (ScopedRoot, error)
    Export(ctx context.Context, w io.Writer, opts ExportOptions) error
}

type ScopedRoot interface {
    Read(ctx context.Context, rel string) ([]byte, error)
    Write(ctx context.Context, rel string, data []byte, mode os.FileMode) error
    Replace(ctx context.Context, rel string, data []byte, mode os.FileMode) error
    List(ctx context.Context, rel string) ([]Entry, error)
    Stat(ctx context.Context, rel string) (Entry, error)
    Remove(ctx context.Context, rel string) error
    Quota(ctx context.Context) (used, limit int64, err error)
}
```

`rel` is always relative to the plugin data root. The adapter, not the caller,
owns path normalization.

### 2.2 Layout and ownership

Default layout:

```
<project>/.keel/products/<product-id>/plugins/<plugin-id>/
  data/          persistent plugin data
  cache/         disposable; excluded from export
  migrations/    schema version and migration entry
```

`<product-id>` comes from the project configuration (`[project] product =
"lens"` or an explicit root), not from a Keel-hardcoded `.lens`. A product that
already owns `.lens` can map that directory as its product root; the contract
is the scoped root, not the spelling.

Product-wide resources (`evidence/`, `reports/`, `chat/`) live next to the
plugin roots and are product-managed; plugins never receive them. Secrets stay
in Keel's secret store, never in the project tree.

### 2.3 Safety and writes

- Reject absolute paths, `..` components, NUL, empty names and platform reserved
  names. Resolve against the root and re-check containment after symlink
  resolution; the local adapter uses no-follow opens and directory handles.
- Symlinks inside a data root are either refused or resolved and re-checked;
  default is refuse for write paths.
- `Replace` writes a temp file in the same directory, fsyncs, renames and fsyncs
  the directory. Readers never see a partial file.
- Per-plugin quota (bytes and entries) is enforced by the host before writes;
  `Quota` is read-only. Cache can be dropped by the host without notice.
- One writer per plugin data root is not assumed; atomic replace plus a
  per-root write lock is the contract. Cross-plugin concurrent access is denied
  by construction (different scoped roots).

### 2.4 Backends

- Local directory: `openat`/`O_NOFOLLOW`, mode 0700 for plugin roots, owner
  checks on existing roots.
- layerfs: the adapter exposes a mutable product namespace over the immutable
  object layer (tree + manifest versioning); `Replace` creates a new tree
  revision. The same `ScopedRoot` semantics apply.
- Remote mount: a capability-backed adapter; it must pass the same conformance
  suite. If a backend cannot provide atomic replace or quota, it fails closed
  for plugins requiring those capabilities.

### 2.5 Lifecycle and export

- Install/enable: create `dataRoot` and `migrations/manifest.json` if absent.
- Disable: keep all data.
- Update: keep data; the plugin runs its migrations using its own schema
  version. The host does not run plugin migrations.
- Uninstall: keep data by default; `purge=true` removes the root. The package
  manager records whether a root is retained.
- Project export: include `data/` and `migrations/manifest.json`; exclude
  `cache/`; never include secrets. Import restores the same paths and schema
  version.
- Project copy: same rules; cache is rebuilt lazily.

### 2.6 Plugin access

In-process plugins receive a `ScopedRoot` capability through the host bridge.
Sidecar plugins receive only the resolved data-root path and an environment
marker; the host still validates every path the sidecar asks it to serve.
Plugins never receive the project root, another plugin's root, or an arbitrary
absolute path. Structured state remains in the plugin's storage namespace;
`dataRoot` is for file artifacts, not a second database.

## 3. Compatibility and boundaries

- Metadata is additive; manifests without it behave exactly as today.
- Project roots are opt-in per project; a project without a product root does
  not expose file roots to plugins.
- No cross-device sync or conflict merge in this change.
- No Lens-specific schema in Keel; Lens validates `lens.fde2e.com/apps` itself.
- Metadata and file roots never participate in permissions or tool execution.
