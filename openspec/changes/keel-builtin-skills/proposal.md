# Proposal: keel-builtin-skills

> Issue: [jixoai/keel#762](https://github.com/jixoai/keel/issues/762) (Owner 2026-12-31:
> `keel` CLI 内置 skills — OwnerBot 不了解 Keel、无法全权代理操控软件).
> Baseline: `origin/main` @ `983849172`.

## Why

The `keel` binary ships none of its own knowledge as Agent Skills. A fresh install's
`<skills>` index is empty (or contains unrelated host skills), so OwnerBot does not know
Keel's CLI, settings, model, skill, access or board contracts and can only guess when asked
to change its own configuration or operate the product. Keel needs product-grade manuals
embedded in the binary, discoverable like ordinary skills, plus automated gates that keep
the manuals truthful against the live CLI/API/permission/action registries.

## What Changes

- Add `internal/builtinskills`: eight embedded manuals (`keel-overview`, `keel-cli`,
  `keel-settings`, `keel-models`, `keel-skills`, `keel-bots-teams`, `keel-access-sandbox`,
  `keel-board-sessions`) materialized read-only with `source=builtin`.
- Discovery precedence: built-ins are the lowest-priority root for every tenant; configured
  roots and tenant library same-name skills override them without collision warnings or
  duplicates; `disable-model-invocation` semantics are unchanged.
- Surface `source=builtin`: system prompt `<skills>` (`<source>` tag), `skills` tool
  `ls`/`view`, `/v1/settings/skills*`, Settings Skills page, and `keel skills list`/`show`.
- Skill library: built-ins are listed with `trust=builtin`/`source=builtin` and logical
  `builtin/<name>` path; library writes on built-ins refuse `409 builtin_read_only`; tenant
  installs shadow them and remove restores the built-in.
- OwnerBot wiring: the default `keel serve`/`keel start` assembly indexes built-ins, the
  Owner Bot role instruction directs loading `keel-overview` then the task-specific manual
  and self-configuration through `owner update_bot botId=owner`; the `owner` tool exposes
  `defaultModel` and `instruction` in `list_bots`.
- Anti-drift gates in `internal/builtinskills` (routes, permission keys, tool/owner actions)
  and `cmd/keel` (CLI command grammar parsed from actual usage), plus effect tests and two
  end-to-end tests (OwnerBot self-config and lite serve settings/CLI).

## Capabilities

### New Capabilities

- `builtin-skills`: embedded manuals, discovery precedence, source attribution, read-only
  library semantics, OwnerBot default wiring/self-configuration, and truth gates.

### Modified Capabilities

(none)

## Impact

- New package and embedded manuals: `internal/builtinskills/**`.
- Core: `internal/skills/skills.go`, `internal/host/host.go`, `internal/skilllib/library.go`,
  `internal/toolsurface/skills.go`, `internal/harnessapi/skills.go`,
  `internal/servicehost/services.go`.
- CLI/OwnerBot: `cmd/keel/owner_bot.go`, `cmd/keel/owner_tool.go`, `cmd/keel/serve.go`,
  `cmd/keel/skills.go`.
- Web settings type/panel: `web/src/data/contract.ts`, `web/src/data/http.ts`,
  `web/src/weights/settings/skills-panel.tsx`, settings stub.
- Tests: package-level builtin tests, consistency gates, OwnerBot self-config E2E,
  lite-serve builtin acceptance, CLI manual gate.
