# memory-plugin Specification

## Purpose
TBD - created by archiving change keel-memory-official-plugin. Update Purpose after archive.

## Requirements

### Requirement: Memory tool surface

The `keel.memory` sidecar SHALL expose a `memory` tool whose `target` (`memory` or
`user`) is required. A single operation uses `action` (`add`/`patch`/`remove`) with
`content` and/or `old_text`; a batch uses `operations`, an array of at most 32
operations applied in order in one atomic call. Supplying both shapes SHALL be
refused as invalid arguments.

#### Scenario: Single add

- **WHEN** the model calls `memory` with `{target:"user",action:"add",content:"..."}`
- **THEN** the entry is appended to `user.ndjson` and the result reports
  `{success,target,applied,entries,usage,total}`.

#### Scenario: Batch composes in call order

- **WHEN** one batch adds an entry and then patches it in a later operation
- **THEN** the patch sees the added entry and the call commits once.

### Requirement: Exact-entry pinning

`patch` SHALL replace exactly one occurrence of `old_text` inside exactly one entry;
`remove` SHALL delete the whole entry containing `old_text`. An `old_text` that occurs
in no entry (`old_text_not_found`) or in more than one entry or more than once in one
entry (`ambiguous_old_text`) SHALL return a structured error carrying
`current_entries` and write nothing.

#### Scenario: Ambiguous patch is refused

- **WHEN** `old_text` matches two entries
- **THEN** the tool returns `isError:true`, `error.code:"ambiguous_old_text"`,
  `current_entries` and the unchanged journal.

### Requirement: Final-budget atomicity

The character budget SHALL be checked on the final result of the whole call, so a
batch can remove stale entries and add new ones together. A call whose final size
exceeds the target budget SHALL be rejected with `budget_exceeded`, the current
entries, `usage` and `projected_usage`, and no operation SHALL be persisted.

#### Scenario: Batch prunes and adds in one call

- **WHEN** the store is at its budget and one batch removes a stale entry and adds a
  new one whose final size fits
- **THEN** both apply atomically and the response reports the new usage.

### Requirement: Durable bounded journal

Each target SHALL persist to its own append-only NDJSON journal. Adds SHALL use
`O_APPEND` with a single line and `fsync`; patch/remove SHALL rewrite atomically via
a temp file plus `rename` and a directory `fsync`. Writes SHALL be serialized by an
in-process chain and a cross-process `mkdir` lock (5s acquire timeout, locks older
than 10s reclaimed). Corrupt lines SHALL be ignored and counted on replay.

#### Scenario: Restart keeps facts

- **WHEN** the sidecar is killed after an acknowledged add and restarted
- **THEN** `recall` returns the fact and the startup stderr reports the entry count.

#### Scenario: Corrupt line is isolated

- **WHEN** the journal contains one truncated JSON line
- **THEN** replay returns the healthy entries and reports `corruptLines: 1`.

### Requirement: Budgets and bounds

Each store SHALL default to 2200 (`memory`) and 1375 (`user`) characters, overridable
by `KEEL_MEMORY_MAX_CHARS` / `KEEL_MEMORY_USER_MAX_CHARS`. A configured budget and a
single entry's content SHALL be hard-capped at 64 KiB, and a store whose serialized
journal would exceed 64 KiB SHALL be refused with `store_full`.

#### Scenario: Store byte ceiling

- **WHEN** an add would push the journal past 64 KiB
- **THEN** the tool returns `isError:true` with `projected_bytes` and writes nothing.

### Requirement: Recall

`recall` SHALL accept `query`, `tags`, `since`/`until`, `mode` (`keyword` default,
`recent`), `limit` (1–50) and `target` (`memory`/`user`/`all`, default `all`). Keyword
mode SHALL score a tag hit three times a body hit; recent mode SHALL sort by
creation time descending. Zero matches SHALL be `count: 0` without `isError`.

#### Scenario: Zero matches is not an error

- **WHEN** `recall` finds no entry matching the query
- **THEN** it returns `count: 0` without `isError`.

### Requirement: Official plugin package

The package SHALL include `plugin.yaml`, `README.md`, `EXTENSIBILITY.md` and
`extensibility.json`, and `go run ./plugins/tools/verifypkg` SHALL report it usable.
The catalog entry is proposed in this change's `CATALOG-NOTES.md` and is merged with
the coordinated catalog update; until then `node scripts/plugin-catalog.mjs --check`
reports the missing entry. The README SHALL state the honest boundaries: no semantic
recall, no prompt injection, no encryption, permissions are declarative.

#### Scenario: Package gate

- **WHEN** `verifypkg` and the `pluginpkg` official-package test run
- **THEN** the manifest, docs, tool list and sidecar offer agree.

#### Scenario: Catalog check after the coordinated merge

- **WHEN** the suggested entry from `CATALOG-NOTES.md` is in `catalog.json` and
  `node scripts/plugin-catalog.mjs --write --check` runs
- **THEN** the catalog lists `keel.memory` as delivered with tools
  `[memory, recall]` and the check passes.
