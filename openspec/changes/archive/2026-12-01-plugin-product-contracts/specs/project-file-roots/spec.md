# project-file-roots Specification

## Purpose

Defines the project handle and per-plugin scoped file roots: path safety, quota, atomic writes, lifecycle/export, and local, layerfs and remote backend parity.

## ADDED Requirements

### Requirement: A project exposes an opaque handle and scoped roots

Keel MUST expose a `ProjectHandle` with a stable project id, a root kind
(local directory, layerfs tree or remote mount) and a
`PluginDataRoot(pluginID)` operation. Plugins MUST receive only a scoped
`ScopedRoot`, never the project root or an arbitrary absolute path.

#### Scenario: local and layerfs project
- **WHEN** the same project is opened from a local directory and from a layerfs
  tree
- **THEN** a plugin's `dataRoot` read/write/list semantics are identical
- **AND** the plugin cannot tell which backend owns the project root

#### Scenario: plugin asks for another root
- **WHEN** a plugin requests the project root or another plugin's data root
- **THEN** the host refuses with a typed capability error
- **AND** no path outside its own root is opened

### Requirement: Each plugin gets one host-allocated data root

The host MUST allocate one `dataRoot` per enabled plugin under a product-owned
project namespace, for example
`<project>/.keel/products/<product>/plugins/<plugin>/`. The plugin id and
product id MUST be validated. The root MUST contain `data/`, `cache/` and
`migrations/`; product-wide evidence/reports are outside the plugin root.
Keel MUST NOT hardcode a product name such as `.lens`.

#### Scenario: first enable
- **WHEN** a plugin is enabled in a project without a data root
- **THEN** the host creates its `data/`, `cache/` and `migrations/` directories
- **AND** the plugin receives only that scoped root

#### Scenario: multiple apps, one plugin
- **WHEN** one plugin registers several product apps
- **THEN** they share the plugin's data root
- **AND** no app gets a separate filesystem owner

### Requirement: Scoped paths are safe by construction

`ScopedRoot` MUST reject absolute paths, `..` components, NUL, empty names and
platform-reserved names. The local adapter MUST use no-follow opens and
re-check containment after symlink resolution. Symlinks on write paths MUST be
refused by default.

#### Scenario: traversal attempt
- **WHEN** a plugin requests `../other-plugin/data`
- **THEN** the operation fails with a typed path error
- **AND** no file outside the root is read or written

#### Scenario: symlink escape
- **WHEN** a path inside the root resolves through a symlink outside it
- **THEN** the operation fails closed
- **AND** the target is not modified

### Requirement: Writes are atomic and quota-bounded

`Replace` MUST write a temporary file in the same directory, fsync, rename and
fsync the directory. The host MUST enforce a per-plugin byte/entry quota before
writes; `Quota` MUST report usage and limit. `cache/` MAY be discarded by the
host at any time.

#### Scenario: concurrent readers and replace
- **WHEN** a plugin replaces a file while another reader reads it
- **THEN** the reader sees either the old or the new complete file
- **AND** never a partial write

#### Scenario: quota exceeded
- **WHEN** a write would exceed the plugin's quota
- **THEN** the write fails with a typed quota error
- **AND** the existing data is unchanged

### Requirement: Data-root lifecycle and export are product-safe

Install/enable MUST create the root; disable/update MUST preserve it; uninstall
MUST preserve it by default and delete it only with an explicit purge. Project
export MUST include `data/` and the migration manifest, exclude `cache/`, and
never include secrets. Import MUST restore the same paths and schema version.

#### Scenario: uninstall without purge
- **WHEN** a plugin is uninstalled without purge
- **THEN** its data root remains on disk
- **AND** reinstall can reuse it after the plugin's migration check

#### Scenario: export
- **WHEN** a project is exported
- **THEN** plugin `data/` and `migrations/manifest.json` are included
- **AND** `cache/` and secrets are excluded

### Requirement: File roots are separate from plugin storage namespaces

The `dataRoot` MUST be for file artifacts only. Structured/queryable plugin
state MUST continue to use the plugin's storage namespace. Keel MUST NOT treat
the data root as a second database or use it for scheduling/permissions.

#### Scenario: plugin needs both
- **WHEN** a plugin stores rows and large artifacts
- **THEN** rows go through its storage namespace
- **AND** artifacts go through its scoped data root
- **AND** no transaction spans the two

### Requirement: Backends pass one conformance suite

Local, layerfs and remote adapters MUST pass the same scoped-root conformance
suite. A backend that cannot provide atomic replace or quota MUST fail closed
for plugins requiring that capability, not silently degrade.

#### Scenario: incapable remote backend
- **WHEN** a remote mount cannot provide atomic replace
- **THEN** the capability is reported false
- **AND** an enabled plugin requiring it fails startup with a typed error