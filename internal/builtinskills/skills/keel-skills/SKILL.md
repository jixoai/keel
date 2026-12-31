---
name: keel-skills
description: "Built-in Keel manual: the skill library and built-in manuals — how to list and view skills, use the skills tool actions (ls/view/manage/sources), manage tenant skills through /v1/settings/skills and keel skills, and understand sources, trust, pins and immutable versions."
license: MIT
---

# Keel Skills

## What it is

A Skill is a `SKILL.md` manual (YAML frontmatter + Markdown body) plus optional support files under
`references/`, `templates/`, `scripts/` and `assets/`. It follows the Agent Skills specification
(lowercase kebab `name` ≤64 chars, `description` ≤1024 chars, optional `compatibility`,
`allowed-tools`, `disable-model-invocation`, `metadata`).

Three discovery layers exist:

1. **Built-in manuals** — compiled into the `keel` binary (`keel-overview`, `keel-cli`,
   `keel-settings`, `keel-models`, `keel-skills`, `keel-bots-teams`, `keel-access-sandbox`,
   `keel-board-sessions`). Visible to every tenant at the lowest priority: a user root or tenant
   library skill with the same name overrides the built-in one. Shown with source `builtin`.
2. **Configured roots** — project roots, `KEEL_SKILLS_ROOTS` / `--skills-roots`; scanned recursively
   first-wins (the first root carrying a name wins; later duplicates produce a collision warning).
3. **Tenant skill library** — managed, tenant-scoped, content-addressed, hosted at
   `$KEEL_HOME/skills/<tenant>/` with `.versions/<bundle-hash>/` immutable copies, `active/<name>/`
   materialized copies and `.registry.json`. Its active root participates in discovery.

The `skills` aggregate tool is the model-facing surface; `/v1/settings/skills*` is the settings/CLI
write path; `keel skills` is a thin HTTP client of the same routes. All three share one library.

## When to use

- When you need to learn a Keel procedure (load `keel-settings`, `keel-cli`, ...).
- When the user asks to save a reusable experience, edit a skill, install a skill bundle, subscribe
  a local source, pin a version, or inspect skill provenance/conflicts.
- When a skill listed in the prompt index is relevant: load its body with `skills view` before
  acting; do not guess from the description alone.

## How to use

### The `skills` aggregate tool

- `{"action":"ls"}` — lists visible skills (`name`, `description`, `path`, `source`), merging
  discovered roots with the tenant library. Skills with `disable-model-invocation: true` are hidden
  from the index and listed as unavailable here; the user can still load them explicitly with a
  `/skill:<name>` session command.
- `{"action":"view","name":"<skill>"}` — returns the full SKILL.md body, path and `linkedFiles`
  (support roots present). With `file` (alias `filePath`) it returns one text support file
  (`references/...` etc.), up to 1 MiB; traversal, absolute paths, symlinks and binary/large files
  are typed errors (`invalid_arguments`/`not_found`/`file_too_large`/`file_not_text`).
- `{"action":"manage","op":"create|patch|put|delete|write_file|remove_file", ...}`:
  - `create {name, description, body}` — creates a new immutable versioned skill; body supports
    optional `pin`; `trust` inputs are ignored and the record is always `untrusted` (a model cannot
    label its own bytes trusted).
  - `patch {name, description?, body?}` — edits the current skill; unchanged bytes are `up_to_date`.
  - `put {name, files:[{path, content|contentBase64, mode?}]}` — replaces the complete bundle
    (must include `SKILL.md`).
  - `write_file {name, path, content|contentBase64, mode?}` / `remove_file {name, path}` — adds or
    drops one resource (`SKILL.md` itself cannot be removed this way).
  - `delete {name}` — removes the tenant skill; immutable versions are collected when unreferenced.
  Model-originated creates/edits are always recorded `untrusted`; editing a trusted skill produces
  an untrusted new version.
- `{"action":"sources","op":"list|subscribe|unsubscribe|pin", ...}`:
  - `subscribe {id, kind:"local", url}` — subscribes a directory inside the managed source root
    (`<skills-root>/sources`); the model face always records `trust:"untrusted"` and ignores
    `trust`/`allowUntrusted`; absolute/escaping paths are refused.
  - `unsubscribe {id}` — refused while a skill still uses the source (`source_in_use`).
  - `pin {name, hash?}` / `{"name","unpin":true}` — holds or releases an installed version.

### Settings/CLI skill library (`/v1/settings/skills*`)

| Method / path | Permission | Purpose |
| --- | --- | --- |
| `GET /v1/settings/skills[?check=0]` | `skill.read` | `{revision, checked, skills, sources, limits, policy}`. Each record has name, description, `trust` (`trusted`/`untrusted`/`local`/`builtin`), hashes, pinned, versions, logical path `active/<name>`, update/conflict codes, diagnostics. `check=true` (default) reads the sources and reports updates/conflicts. |
| `POST /v1/settings/skills` | `skill.manage` | Install a bundle: `{name, description, body}` convenience form or `{files:[{path, content|contentBase64, mode}], sourceId?, trust?, allowUntrusted?, pin?, name?}`. Returns record (201). |
| `GET /v1/settings/skills/{name}` | `skill.read` | Detail: record + `body` + `allowedTools` + `files` manifest. |
| `DELETE /v1/settings/skills/{name}` | `skill.manage` | Uninstall a tenant skill (`{removed:true}`). Built-in manuals are not tenant records and cannot be removed this way. |
| `POST /v1/settings/skills/{name}/update` | `skill.manage` | Advance to the source's current bundle or `{files, description, body}`; returns `UpdateResult {status, record, previousHash, ...}`. |
| `POST /v1/settings/skills/{name}/pin` / `unpin` | `skill.manage` | Pin to `{hash}` (or current) / release the hold. |
| `GET/POST /v1/settings/skills/sources` | `skill.read` / `skill.manage` | List / subscribe `{id, kind:"local", url, trust}`. |
| `DELETE /v1/settings/skills/sources/{id}` | `skill.manage` | Unsubscribe; refused while in use. |

Rules:

- **Trust is a property of provenance.** Source trust is `trusted` or `untrusted`; manual installs
  default `local`. Installing from an `untrusted` source needs explicit `allowUntrusted: true`
  (403 `untrusted_source` otherwise), and the record keeps `untrusted` forever. `trusted` is an
  operator action on the settings/CLI face; the model face cannot set it.
- **Versions are immutable and content-addressed.** A bundle's identity is the SHA-256 of a
  canonical manifest (`keel-skill-bundle-v1`; all files with size/hash/mode). Equal content is
  stored once; a modified version directory is `bundle_mismatch`, and a hand-modified `active/` copy
  shows `conflict:"modified"`. Limits: 256 files, 8 MiB bundle, 2 MiB per file.
- **Pins hold versions.** While pinned, installing a different hash is refused (`pinned`); a source
  that moved shows `conflict:"pinned"` on read and the update is refused 409 `pinned` until unpinned.
  Other conflicts: `modified`, `source_missing`, `name_mismatch`, `missing_active`.
- **Typed error codes**: `invalid_arguments`, `not_found`, `already_exists`, `untrusted_source`,
  `pinned`, `name_conflict`, `source_in_use`, `unsupported_source`, `source_missing`,
  `source_outside_root`, `version_not_found`, `bundle_mismatch`, `no_source`, `not_wired`.
- **Built-in skills** appear with `trust:"builtin"`/source `builtin`, are read-only via the
  settings API (they are not in the tenant registry), and are overridden by installing a tenant
  skill of the same name. Removing an overriding tenant skill restores the built-in fallback.
- **Scripts are never executed** by the library, CLI, settings page or `skills` tool. A resource
  under `scripts/` is bytes; run it with the `bash` tool so sandbox/job/output policy applies.

### CLI (`keel skills`)

```text
keel skills list [--check=false] [--json]
keel skills show <name> [--json]
keel skills install <name> [--description <text>] [--body <text>|--body-file <path>] \
  [--dir <path>] [--source <id>] [--trust local|trusted|untrusted] [--allow-untrusted] [--pin]
keel skills update <name> [--dir <path>] [--allow-untrusted]
keel skills pin <name> [--hash <bundle-hash>]
keel skills unpin <name>
keel skills remove <name>
keel skills sources list [--json]
keel skills sources subscribe --id <id> --url <relative-dir> [--kind local] [--trust trusted|untrusted]
keel skills sources unsubscribe <id>
```

`keel skills list` prints a `TRUST` column (including `builtin`); `show` prints trust, hashes,
logical path, resources and the SKILL.md body, never a host path.

## Boundaries and forbidden

- **Never execute a skill resource through the skill tools.** Use `bash` for scripts; the library
  does not run them.
- **Never try to set `trust:"trusted"` from the model face**; model-created/edited skills and
  model subscriptions are untrusted. Trusted installs are operator acts on the settings/CLI face.
- **Never subscribe a source outside the managed source root**; absolute paths, `..` and symlink
  escapes are refused (`source_outside_root`).
- **Never bypass a pin** or rewrite an immutable version directory; repair with pin/update flows.
- **Never rely on unsupported source kinds** (`unsupported_source`); only `local` exists in this
  build.
- **Never print host root paths** in replies; use logical `active/<name>` paths.
- **Never delete a skill someone still depends on** without confirmation; removal is explicit and
  tenant-scoped.
- **Do not confuse built-in manuals with tenant skills**: built-ins are shipped read-only, can be
  shadowed by a same-name tenant skill, and reappear when the override is removed.
- **Do not load disabled skills by guessing**; a `disable-model-invocation` skill is absent from
  `ls`/`view`/prompt index and loads only via an explicit `/skill:<name>` command.
- **Never claim a skill update applied** without the server's returned `record`/`status` (or a
  read-back).

## Example commands

Load a built-in manual and view a linked file (model tool):

```json
{"action":"view","name":"keel-overview"}
```
```json
{"action":"ls"}
```
Create a skill from experience, then inspect it:

```json
{"action":"manage","op":"create","name":"deploy-checklist","description":"Checklist before a release","body":"# Deploy\n1. Read revision.\n2. Verify health."}
```
```json
{"action":"view","name":"deploy-checklist"}
```

Use the host CLI with a directory bundle:

```sh
keel skills list
keel skills show keel-overview
keel skills install deploy-flow --dir ./deploy-flow --pin
keel skills sources list
keel skills sources subscribe --id team --url team --trust trusted
keel skills install deploy-flow --source team --allow-untrusted
keel skills update deploy-flow --allow-untrusted
keel skills pin deploy-flow
keel skills unpin deploy-flow
keel skills remove deploy-flow
```

HTTP write through the settings API (auth/tenant headers from the caller's session):

```sh
curl -s -X POST -H "X-Tenant-ID: <tenant>" -H "Authorization: Bearer <token>" \
  -H 'Content-Type: application/json' \
  -d '{"name":"deploy-flow","description":"Ship a release","body":"1. Build."}' \
  http://127.0.0.1:13750/v1/settings/skills
```

## On failure

- `unknown skill "<name>"` on `view`: call `ls`; check the spelling (lowercase kebab) and whether
  the skill is disabled or hidden. A library skill installed during a run may appear on the next
  `ls` through the backend merge.
- `invalid_arguments` on linked file: the path must be relative, canonical, under
  `references/`, `templates/`, `scripts/` or `assets/`, with no `..`, no leading dot segment, no
  backslash.
- `file_too_large` / `file_not_text`: the support file exceeds 1 MiB or is binary; do not retry.
- `untrusted_source` (403): an operator must pass `allowUntrusted` / `--allow-untrusted`, or
  subscribe with `trust:"trusted"`. The model tool cannot.
- `pinned` (409): unpin first (`skills pin`/`unpin` or `sources pin`), then update.
- `source_in_use` (409): remove or update the skill that uses the source before unsubscribing.
- `modified` / `source_missing` / `name_mismatch`: the active copy or source no longer matches the
  registry. Reinstall or pin a known version; report the conflict code verbatim.
- `not_wired` (501): the deployment has no skill library configured; only discovered skills are
  available. Report the code.
- `up_to_date` on patch/update: nothing changed; report that, do not claim an update.
- Skill scripts fail when run via bash: that is a bash/sandbox policy matter (see
  `keel-access-sandbox`), not the skill library.
