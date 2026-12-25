# Tasks: keel-product-packs

## 1. Manifest and hashing

- [ ] 1.1 Add `internal/packpkg` with the `keel.pack/1` schema, strict unknown-field
      parsing, duplicate-id checks, template shapes (including `templates.accounts`),
      cross-reference validation and the no-`templates.ui` rule.
- [ ] 1.2 Define the canonical JSON form and `sha256:<hex>` pack hash over the normalized
      manifest minus `hash`; include `plugins[].hash`, `skills[].hash` and
      `companion.execHash` in the hash; keep `revision` monotonic per pack.
- [ ] 1.3 Recompute entry hashes in preflight: `pluginpkg.HashTree` for each plugin,
      `skills.LoadBundle`/`Bundle.Hash` for each skill, SHA-256 of the resolved companion
      executable; fail closed on a missing or mismatched hash.
- [ ] 1.4 Preflight the static inventory: plugin presence, declared version, engine gate,
      optional failure policy, ownership overlap with another applied pack, port
      availability, companion executable/data directory and the caller's effective grants.
- [ ] 1.5 Preflight template validity: account username collisions, role/profile/bot/
      team-bot references, `defaultModel` against the configured model catalog, harness
      tools against the union of the current surface and static pack manifests, harness and
      permission-group keys against the closed registry, permission-group members as
      accounts, skill name/hash and schedule Bot; return the prerequisite plan and block
      unsatisfied entries.
- [ ] 1.6 Remove `provides.agents` and `provides.agent_teams` from `pluginpkg` parsing and
      validation; reject them as unknown fields with no compatibility path.

## 2. Persistence

- [ ] 2.1 Add `packs` (tenant, id, version, revision, content hash, state, companion state,
      applied/updated timestamps) and `pack_resources` (tenant, pack, kind, template id,
      resource id, template hash, applied revision, managed field values) with no new
      `owner` column on identity/skill rows.
- [ ] 2.2 Add companion runtime state (last health, restart count, last error, pid/port
      diagnostics) without storing secrets or environment values.
- [ ] 2.3 Add PostgreSQL and SQLite migrations and schema tests; enforce tenant scoping in
      both dialects (SQLite does not use RLS; the store layer scopes every query).

## 3. Approval and API

- [ ] 3.1 Add `GET /v1/packs`, `GET /v1/packs/{id}`, `POST /v1/packs/{id}/apply`,
      `POST /v1/packs/{id}/upgrade`, `POST /v1/packs/{id}/uninstall`, and register
      `pack.read`/`pack.manage` in the permission registry/accessgate matrix.
- [ ] 3.2 Implement the single pack-level durable decision in the
      `keel.pack.approval.v1` namespace, bound to pack hash/action (`purgeData` included for
      uninstall), answered through `/v1/pack-approvals/{decisionId}`; no per-plugin
      decision during pack apply.
- [ ] 3.3 Wire the caller's effective grants for every effect using the per-action matrix
      in `design.md` §3.5, including plugin disable/uninstall and `bot.manage` for
      uninstall; refuse before mutation when a required key or owner relation is missing.
- [ ] 3.4 Emit audit rows for plan/apply/upgrade/uninstall, plugin effects, companion
      lifecycle and purge; never log template bodies or secrets.

## 4. Apply, upgrade and uninstall

- [ ] 4.1 Implement the ordered apply pipeline (plugin install/update with expected hash →
      enable → accounts → roles → profiles → permission groups (grants then members) → bots
      → team bots → skills → schedules → companion).
- [ ] 4.2 Pass each plugin's declared hash (bare digest) as `InstallRequest.ExpectedHash`
      or `UpdateRequest.ExpectedHash` and verify the installed `ContentHash`; verify the
      skill bundle hash after install.
- [ ] 4.3 Implement compensating rollback for a failed required step and degradation for
      failed optional plugins; assert no orphan process.
- [ ] 4.4 Implement the three-way diff with the managed-field rule, conflict reporting and
      non-pack resource collision refusal.
- [ ] 4.5 Implement the per-kind remove verb table, reference-check skip/retained
      reporting, idempotent already-removed handling, retained user-edited templates,
      default data preservation and the explicit `purgeData` path with the
      `data_ownership` boundary.
- [ ] 4.6 Implement idempotent re-apply (same hash) and boot reconciliation (pack/plugin/
      companion hash mismatch marks degraded, never silently re-applies templates).

## 5. Companion

- [ ] 5.1 Start/stop/restart the companion as a process group with the `companion.env`
      allowlist, `dataDir` working directory, declared port check, start order and bounded
      logs.
- [ ] 5.2 Verify `execHash` at preflight and immediately before `exec`; refuse to start on
      mismatch.
- [ ] 5.3 Implement the health probe on `http://127.0.0.1:<port><health.path>`, degraded
      status, bounded restart with backoff and failure visibility.
- [ ] 5.4 Guarantee shutdown on uninstall and `keel serve` shutdown; add an orphan-process
      test.

## 6. Provenance and plugin ownership

- [ ] 6.1 Add `pack {id, version, revision}` to `PluginView` / `GET /v1/plugins`; keep the
      real `source` object unchanged and do not add a `pack` source type.
- [ ] 6.2 Refuse individual uninstall of a pack-owned plugin while the pack is applied with
      a typed `pack_owned` error; keep disable allowed and report it as degradation.
- [ ] 6.3 Ensure individual install/update outside a pack keeps the existing per-plugin
      approval and does not accidentally adopt pack ownership.

## 7. Tests and docs

- [ ] 7.1 Unit tests: manifest/hash including entry hashes, preflight (including
      defaultModel and overlap), ordering, three-way diff, purge boundary, provenance and
      pack-owned refusal.
- [ ] 7.2 Integration test with a fake companion: one approval, apply twice, upgrade with
      user edits, uninstall default/purge, no orphan, tampered plugin/skill/companion hash.
- [ ] 7.3 Update `site/docs/harness/plugins/` (manifest/lifecycle/ui) and
      `site/docs/zh/harness/plugins/`, and the Lens pack integration note.
- [ ] 7.4 Run `go test` affected packages, `go vet`, `openspec validate
      keel-product-packs --strict`; independent review P0/P1=0.
