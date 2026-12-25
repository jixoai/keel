# Tasks: plugin-product-contracts

> GitHub intake: [#6](https://github.com/jixoai/keel/issues/6)
> (plugin metadata) · [#7](https://github.com/jixoai/keel/issues/7)
> (project root + dataRoot). Implementation and acceptance live here.

## 1. Namespaced plugin metadata

> 2026-12-01 evidence: `internal/pluginpkg/metadata.go` (YAML->canonical JSON,
> namespace grammar, limits, depth, aliases/timestamps refused); `Metadata` on
> `Manifest`; package hash changes with metadata-only edits; `PluginView.Metadata`
> and `/v1/plugins` round-trip; manager install/enable/disable/update/uninstall
> preservation test.

- [x] 1.1 Add `ProductMetadata` to `pluginpkg.Manifest` with YAML→canonical JSON
      decoding, strict duplicate handling and a JSON round-trip type. No
      product field in `Provides`.
- [x] 1.2 Validate namespace grammar, JSON compatibility, total/per-key size,
      depth and namespace count; return field-level errors on `metadata[...]`.
- [x] 1.3 Include canonical metadata in the package content hash and pack
      revision; prove metadata-only changes alter the hash.
- [x] 1.4 Preserve metadata across install, enable, disable and update; remove
      it only with the package. No ghost metadata after uninstall.
- [x] 1.5 Add `metadata` to `harnessext.PluginView` and both plugin APIs;
      return it verbatim and never interpret it in scheduling/tools/permissions.
- [x] 1.6 Tests: valid namespaces, unknown namespace preserved, invalid key,
      non-JSON/YAML-tag value, oversize/deep/narrow limits, hash/lifecycle,
      API round-trip, clients ignoring unknown namespaces.

## 2. Project file roots

> 2026-12-01 evidence: `internal/projectroot` defines `ProjectHandle`,
> `ScopedRoot`, `RootKind`, `Entry`, `ExportOptions` and capabilities; the local
> adapter rejects traversal/absolute/NUL/reserved names/symlinks, creates
> 0700 roots, performs atomic Replace, enforces byte/entry quota, exports
> data+migrations and excludes cache, and purges/preserves plugin roots.
> `[project].product` / `product_root` resolve against the declaring layer
> (`internal/deploymentconfig` tests).

- [x] 2.1 Define `ProjectHandle`, `ScopedRoot`, `RootKind`, `Entry`,
      `ExportOptions` and capability requirements; resolve the product id/root
      from project config with path-origin rules.
- [x] 2.2 Implement the local-directory adapter: containment checks, no
      absolute/`..`/NUL, symlink refusal, 0700 roots, atomic `Replace`, quota,
      listing and removal.
- [x] 2.3 Implement the layerfs adapter over a mutable product namespace with
      the same `ScopedRoot` semantics and tree revisioning; add the remote
      capability adapter or fail closed with a typed error.
      Evidence: `internal/layerfs/mutable` (per-plugin JSON pointer, atomic
      pointer replace, tree revisions), `internal/projectroot/layerfs.go`,
      `internal/projectroot/remote.go` (`RemoteMount`, `HTTPMount`,
      `NewRemoteHandler`). Conformance runs local+layerfs+remote:
      `internal/projectroot/conformance_test.go`, `remote_test.go`,
      `internal/layerfs/mutable/namespace_test.go`.
- [x] 2.4 Allocate `dataRoot` per enabled plugin under
      `<project>/.keel/products/<product>/plugins/<plugin>/`; create
      `data/`, `cache/`, `migrations/manifest.json`; no project root exposure.
      Evidence: `internal/projectroot/host.go` (`Host.Allocate`),
      `internal/harnessext/plugin_manager_ops.go` (`allocateProjectRoot` on
      install/enable/assembly). Test:
      `internal/harnessext/plugin_project_roots_test.go`
      (`TestManagerAllocatesPreservesAndPurgesProjectDataRoot`).
- [x] 2.5 Expose only `ScopedRoot` to in-process plugins and only the resolved
      data-root path/marker to sidecars; host validates every path request.
      Evidence: `harnessext.PluginEnv.DataRoot` + `RuntimeOptions.DataRoots`
      (`internal/harnessext/plugin.go`), sidecar env injection
      (`internal/harnessext/plugin_sidecar.go`), host guard
      (`internal/projectroot/host.go`) and `cmd/keel/project_root.go`. Tests:
      `TestRuntimeHandsEachPluginItsOwnScopedRoot`,
      `TestSidecarEnvironmentCarriesOnlyItsOwnDataRoot`,
      `TestHostAllocationSidecarAndGuard`.
- [x] 2.6 Lifecycle: preserve on disable/update, preserve on uninstall by
      default, explicit purge, export includes data+manifest and excludes
      cache, secrets never enter the tree.
      Evidence: `internal/harnessext/plugin_manager_ops.go`
      (`preserveProjectRoot`, `UninstallWithOptions`, `UninstallOptions`);
      `POST /v1/plugins/{id}/uninstall {"purge":true}` in
      `internal/harnessapi/plugins.go`; export/import in
      `internal/projectroot/{local,layerfs,remote}.go`; conformance
      export/import/purge subtests.
- [x] 2.7 Tests: traversal/symlink/NUL/reserved names, atomic replace/read,
      quota, cross-plugin denial, local/layerfs parity, restart/export/import,
      purge vs preserve, sidecar path validation.
      Evidence: `internal/projectroot/local_test.go`,
      `conformance_test.go` (traversal, NUL, reserved, cross-plugin,
      concurrent replace, quota, export/import/purge),
      `remote_test.go` (capability fail-closed, HTTP capabilities, host
      marker/guard), `internal/layerfs/mutable/namespace_test.go`
      (restart persistence, export/import), and
      `internal/harnessext/plugin_project_roots_test.go` (lifecycle,
      in-process root isolation, sidecar env).
- [x] 2.8 Documentation: project root layout, product id configuration, plugin
      capability, migration/export rules, cache/evidence boundaries.
      Evidence: `docs/PROJECT-FILE-ROOTS.md` (layout, backends, capabilities,
      lifecycle, export/import, in-process/sidecar boundary, layerfs/remote).

## 3. Close-out

> 2026-12-01 evidence: default `go test ./...` green; combined sqlite tags
> green; `go vet ./...`; Windows cross-build; `openspec validate --all
> --strict` 60/60; site build 37 pairs / 4457 links verified; macOS thin/full
> start+install and lite serve smokes. Docs: `docs/PROJECT-FILE-ROOTS.md`,
> `docs/PLUGIN-EXTENSIBILITY.md` metadata section, README/RUNBOOK/site matrix.

- [x] 3.1 Run `openspec validate --all --strict`, full tests, vet/build and the
      project-file/metadata conformance suite.
- [x] 3.2 Update plugin and project docs; add examples for a product namespace
      and a generic `dataRoot`.
- [x] 3.3 Archive only after both capabilities have passing evidence.

## Dependencies and ordering

- 1.x is independent of 2.x; both are independent of the lite runtime.
- 2.3 layerfs adapter depends on the layerfs mutable-namespace design; it may
  land after the local adapter with a typed unavailable error.
- 2.4 depends on the project handle and plugin manager lifecycle hooks.
- Metadata and file roots never change execution/permission semantics.
