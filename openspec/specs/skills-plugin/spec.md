# skills-plugin Specification

## Purpose
TBD - created by archiving change keel-skills-official-plugin. Update Purpose after archive.

## Requirements

### Requirement: Builtin skill plugin entity

Keel SHALL ship a builtin `keel.skills` plugin (version 1.0.0, kind in-process) declaring
the internal tools `keel.skills.ls`, `.view`, `.manage` and `.sources`. It SHALL be
constructed from the deployment's skill library and listed in `cmd/keel serve`'s
builtin plugin set.

#### Scenario: Plugin can be disabled

- **WHEN** an operator disables `keel.skills`
- **THEN** the internal `keel.skills.*` tools are unavailable while boot-discovered
  skills remain readable through the harness-owned `skills` `ls`/`view` actions.

### Requirement: Linked-file viewing

The `skills` aggregate tool's `view` action SHALL accept an optional `file` (alias
`filePath`) and read only regular files under the skill's `references/`, `templates/`,
`scripts/` and `assets/` directories. Text files up to 1 MiB SHALL return path, byte
count and content; larger or binary files SHALL return a typed error.

#### Scenario: Reference file is readable

- **WHEN** a skill contains `references/api.md` and the model calls `skills` with
  `{action:"view", name:"<skill>", file:"references/api.md"}`
- **THEN** the tool returns that file's UTF-8 content plus its path and byte count.

#### Scenario: Traversal is refused

- **WHEN** `file` is `../secret`, an absolute path, or a symlink pointing outside the
  skill directory
- **THEN** the tool returns `invalid_arguments`/`not_found` and reads nothing.

### Requirement: Linked files discovery

A plain `view` (no `file`) SHALL return `linkedFiles`, a map of support root to the
relative file paths present, so the model can discover what to request next.

#### Scenario: Plain view lists support files

- **WHEN** the model calls `skills` with `{action:"view", name:"<skill>"}`
- **THEN** the response includes `linkedFiles.references` and/or the other populated
  support roots with relative paths.

### Requirement: Catalog truth

`plugins/keel.plugin-market/catalog.json` SHALL list `keel.skills` as `delivered` with
the four internal tool names, and `plugins/COVERAGE.md` SHALL map `dsh.skill` to it.

#### Scenario: Catalog check passes

- **WHEN** `node scripts/plugin-catalog.mjs --check` runs
- **THEN** the catalog entry, COVERAGE row and generated §H agree with the manifest.
