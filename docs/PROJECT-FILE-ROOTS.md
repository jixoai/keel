# Project file roots

> Capability `project-file-roots` (change `plugin-product-contracts`,
> intake jixoai/keel#7). Source of truth: `internal/projectroot` and the
> `openspec/changes/plugin-product-contracts/specs/project-file-roots/spec.md`
> delta. This page is the operator/plugin-author guide: layout, capabilities,
> lifecycle, export/import and the sidecar boundary.

## 1. Layout and configuration

A project exposes file roots only when it names a product namespace:

```toml
[project]
product = "lens"                       # lowercase path component
# product_root = "../shared-product"   # optional; absolute after config resolution
```

The default product base is `<project home>/.keel/products/<product>/`.
Per plugin the host allocates:

```
<base>/plugins/<plugin-id>/
  data/                persistent artifacts; quota applies here
  cache/               disposable; never exported; host may drop it
  migrations/
    manifest.json      {"schemaVersion":0} until the plugin bumps it
```

`<plugin-id>` is validated by the manifest grammar (`^[a-z][a-z0-9._-]{1,63}$`).
Keel never hardcodes a product name (`.lens`); a product that already owns a
directory maps it through `[project] product_root`.

Backends:

| Kind | Root location | Notes |
|---|---|---|
| `local` | `<base>/plugins/<id>/` | directories, 0700, no-follow opens |
| `layerfs` | `<base>/layerfs/pointers/<id>.json` | mutable namespace over immutable CAS (see §6) |
| `remote` | server-owned | narrow HTTP capability contract (see §7) |

The project id and product are opaque to plugins. Plugins receive only a
`ScopedRoot`; the project root and every other plugin's root are unreachable.

## 2. `ScopedRoot` contract

Every backend implements the same interface (`internal/projectroot`):

```go
type ScopedRoot interface {
    Read(ctx, rel string) ([]byte, error)
    Write(ctx, rel string, data []byte, mode os.FileMode) error
    Replace(ctx, rel string, data []byte, mode os.FileMode) error
    List(ctx, rel string) ([]Entry, error)
    Stat(ctx, rel string) (Entry, error)
    Remove(ctx, rel string) error
    Quota(ctx) (used, limit int64, err error)
    Capabilities() Capabilities
}
```

- `rel` is relative to the plugin root; the adapter normalizes it.
- Rejected: absolute paths, volume-qualified paths, `..`, empty/`.` components,
  NUL, backslash and platform-reserved names (`CON`, `aux.txt`, trailing dot).
- The local backend additionally refuses symlinks on read/list/stat/remove and
  refuses to follow a symlink on write/replace.
- `Replace` is atomic: temp file in the same directory, fsync, rename, fsync
  directory. Concurrent readers see the old or the new complete file.
- Quota counts bytes and files under `data/` only. `cache/` is exempt (the host
  may delete it); `migrations/` is host-owned. `Quota` is read-only.
- Removal never removes the root itself; an empty-directory rule matches
  `os.Remove` (a non-empty directory is refused).
- Cross-plugin access fails with `ErrCrossPlugin`; no path outside the root is
  opened.

Capabilities are reported honestly:

```go
type Capabilities struct { Kind RootKind; AtomicReplace, Quota, List, Remove bool }
```

`projectroot.Require(root, Requirements{...})` is the only capability gate.
A backend that cannot provide atomic replace or quota reports `false`; a plugin
that requires it fails with `ErrCapability` (at allocation/activation) instead
of silently receiving a weaker root. A plugin that requires nothing may use the
capability that exists.

## 3. Lifecycle

| Event | Data root |
|---|---|
| install / enable | allocated: `data/`, `cache/`, `migrations/manifest.json` created if absent |
| boot (persisted enabled) | re-allocated/repaired before assembly |
| disable | preserved; layout repaired, no deletion |
| update | preserved; the plugin runs its own migrations |
| uninstall (default) | preserved; reinstall reuses it |
| uninstall `{"purge": true}` | deleted (explicit only) |

The host never runs a plugin's migrations. `migrations/manifest.json` carries
the plugin's schema version; the plugin edits it through its scoped root.

Structured/queryable state remains in the plugin's storage namespace. The data
root is for file artifacts, not a second database; no transaction spans both.

## 4. Export and import

`ProjectHandle.Export` streams a tar:

```
plugins/<plugin-id>/data/...                       (included)
plugins/<plugin-id>/migrations/manifest.json       (included)
plugins/<plugin-id>/cache/...                      (excluded; IncludeCache is an error)
```

Secrets never live in the project tree; the export cannot contain any because
Keel stores secrets separately and refuses cache. `Import` accepts exactly the
same shape, refuses `cache/`, path traversal and reserved names, and restores
data/ plus the schema version. All three backends share this layout (the
conformance suite pins it).

## 5. Plugin access

In-process plugins receive the capability through the host bridge:

```go
plugin.Start(ctx, &harnessext.PluginEnv{DataRoot: scopedRoot})
```

`RuntimeOptions.DataRoots` resolves one root per activation; a failure fails
that plugin's activation closed. The plugin cannot name another plugin id: the
runtime binds the id.

Sidecars are processes, not Go values, so they receive only:

| environment variable | meaning |
|---|---|
| `KEEL_PLUGIN_DATA_ROOT` | resolved directory for this plugin (local backend only) |
| `KEEL_PLUGIN_DATA_ROOT_MARKER` | per-process random marker bound to that plugin |
| `KEEL_PLUGIN_DATA_ROOT_URL` | loopback guard endpoint the host uses to validate every path request |

`POST /v1/project-root/resolve` with `{"marker":"...","path":"data/x"}` answers
the absolute path. The host looks the marker up (never a caller-supplied plugin
id), re-runs the same `NormalizeRel` checks, refuses symlink escape and returns
only inside that plugin's root. A layerfs/remote project has no local path, so a
sidecar activation fails closed with `ErrCapability` rather than inventing one.

The directory itself is handed to the process (a sidecar writes files as an
ordinary process); the guard authenticates and validates the paths it serves.
The same trust boundary as in-process code applies: both are trusted by
installation.

## 6. layerfs backend

`internal/layerfs` is an immutable content-addressed store (files + tree
objects). `internal/layerfs/mutable` adds the missing mutable layer:

- one JSON pointer per plugin under `pointers/<plugin>.json` naming the current
  root tree, a monotonic revision and an update timestamp;
- a write stores file objects, rewrites affected directory trees bottom-up and
  atomically replaces the pointer (temp + fsync + rename);
- old tree objects stay addressable, so every revision is recoverable from the
  object store until GC;
- `data/`, `cache/`, `migrations/manifest.json` are materialized in the tree, so
  `List/Stat/Read/Remove/Quota/Export/Import` behave like the local backend.

The adapter never claims POSIX semantics; it claims exactly the `ScopedRoot`
contract above, and the shared conformance suite runs it against local + remote.

## 7. Remote backend

`RemoteMount` is the narrow capability interface. `HTTPMount` is one
implementation; tests use an `httptest` server built from the same
`NewRemoteHandler` production code and a local project, so containment,
quota, listing and export cannot drift.

Wire contract (all paths relative; the server re-validates):

```
GET    /v1/project-root/capabilities          -> Capabilities
GET    /v1/project-root/plugins               -> {plugins:[...]}
GET    /v1/project-root/export                -> tar stream
POST   /v1/project-root/import                -> tar body
GET    /v1/project-root/plugins/{id}/file?path=
PUT    /v1/project-root/plugins/{id}/file?path=&mode=&replace=1
DELETE /v1/project-root/plugins/{id}/file?path=
GET    /v1/project-root/plugins/{id}/list?path=
GET    /v1/project-root/plugins/{id}/stat?path=
GET    /v1/project-root/plugins/{id}/usage
DELETE /v1/project-root/plugins/{id}          -> explicit purge
```

Capabilities are probed once at construction. `Replace` returns
`ErrCapability` when the mount reports `atomicReplace=false`; `Quota` returns
`ErrCapability` when `quota=false`. `Host`/`Require` refuse only plugins that
declare the missing capability, so a mount without quota can still serve
plugins that do not require it. A bearer token (when configured) authenticates
the mount; it is never written into the project tree.

## 8. What is deliberately out of scope

- Cross-device sync or conflict merge.
- Product schemas (`lensApps`, `.lens` naming, evidence/report layout): a
  product owns those and validates after reading its namespace.
- A second database: rows stay in the plugin storage namespace.
