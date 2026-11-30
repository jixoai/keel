# Proposal: plugin-product-contracts

## Why

Keel is a harness other products build on. Two product-facing contracts are
missing:

1. A product (Lens and future products) cannot describe its own plugin surface
   (app entries, icons, ordering, market categories) without adding fields to
   Keel's core `Provides` schema or shipping sidecar files. `plugin.yaml` is
   decoded with `KnownFields(true)`, and `extensibility` is only a document
   pointer, not queryable runtime metadata.
2. A product project is a folder, but Keel has no scoped project-file contract
   for plugin artifacts. If each product invents absolute paths, path traversal,
   symlink handling, quotas, export rules and local/layerfs parity diverge.
   `layerfs` is intentionally an immutable content-addressed byte layer; it is
   not a mutable per-plugin data root.

Both are product-agnostic problems. Keel should carry opaque product metadata
and allocate a scoped file root without understanding any product's semantics.
Lens app semantics, Lens `.lens` naming and Lens evidence/report layout remain
product concerns.

## Related issues

- [jixoai/keel#6 — 插件可扩展元数据：允许产品在 Keel 上定义自己的生态（lensApps）](https://github.com/jixoai/keel/issues/6)
  → capability `plugin-product-metadata`
- [jixoai/keel#7 — 项目文件夹契约：layerfs project root + 每插件 dataRoot](https://github.com/jixoai/keel/issues/7)
  → capability `project-file-roots`

These issues are the intake for this change. Implementation and acceptance are
tracked by this change and its tasks; the issue threads are closed once the
intake is linked here (reopen if the scope needs to change).

## What Changes

### 1. Namespaced plugin metadata

- Add `metadata` to `plugin.yaml`: a map whose keys are product namespaces
  (`<reverse-domain>/<name>`, for example `lens.fde2e.com/apps`) and whose
  values are JSON-compatible documents. Keel preserves unknown namespaces
  verbatim and never interprets them.
- Validate only the namespace grammar, JSON compatibility, and bounded size /
  depth / key length. Reject invalid entries with field-level errors.
- Include canonical metadata in the package content hash and pack revision;
  preserve it across install, enable/disable and update; remove it only with
  the package.
- Expose the raw metadata on `GET /v1/plugins` and `GET /v1/plugins/{id}`
  (`PluginView.metadata`) so products do not read package directories.
- Metadata is untrusted display data: it MUST NOT affect scheduling, tool
  discovery, permissions or execution. Products validate their own schema and
  must not render values as HTML/JS.

### 2. Project file roots

- Add a generic `ProjectHandle` contract: stable project id, root kind
  (local directory, layerfs tree, remote mount), and
  `PluginDataRoot(pluginID) -> ScopedRoot`.
- The host allocates one `dataRoot` per enabled plugin under a product-owned
  project namespace, for example
  `<project>/.keel/products/<product-id>/plugins/<plugin-id>/`.
  Keel does not hardcode `.lens`; a product may configure or map its own root.
- The scoped root exposes read/write/list/stat/remove/atomic-replace/quota and
  rejects absolute paths, `..`, symlink escape and cross-plugin access. The
  local adapter uses no-follow/flags; the layerfs/remote adapter implements the
  same semantics.
- Standard subdirectories: `data/` persistent, `cache/` disposable,
  `migrations/` schema version + migration entry. Product-wide `evidence/`,
  `reports/` and similar stay outside the plugin root and are product-managed.
- Lifecycle: create on install/enable, preserve across disable/update, preserve
  on uninstall by default, delete only on explicit purge. Export includes
  `data/` + a manifest with schema version and excludes `cache/`; secrets never
  live in the project folder.
- Plugins receive only their `dataRoot` capability. They never receive the
  project root or arbitrary absolute paths. Structured/queryable state still
  belongs to the plugin's storage namespace; `dataRoot` is for file artifacts.

## Capabilities

### New Capabilities

- `plugin-product-metadata`: namespaced manifest metadata, limits, hashing,
  lifecycle and read-only API exposure.
- `project-file-roots`: project handle, per-plugin scoped file root, path safety,
  quotas, atomic writes, lifecycle/export and backend parity.

### Modified Capabilities

None. Plugin loading, tool discovery and execution semantics are unchanged.

## Impact

- `internal/pluginpkg/manifest.go`: metadata type, YAML/JSON decoding,
  validation, canonical hash input.
- Plugin package store / manager: hash, install/update/disable preservation.
- `internal/harnessext.PluginView` and `/v1/plugins` API: additive `metadata`.
- New project-root package (local + layerfs/remote adapters), plugin bridge
  capability, sidecar environment/path handoff.
- `keel.toml`/project config: product id and optional product data-root
  selection; path-origin resolution.
- Tests: manifest fuzz/limits, hash/lifecycle, API redaction/round-trip,
  traversal/symlink/quota/atomic replace, local/layerfs parity, export/purge.
- Non-goals: Lens app semantics or `lensApps` as a core field; cross-device
  sync/conflict merge; replacing layerfs with POSIX; secrets in project files.
