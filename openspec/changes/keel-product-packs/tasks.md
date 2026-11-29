# Tasks: keel-product-packs

## 1. Manifest and hashing

- [ ] 1.1 Add `internal/packpkg` with the `keel.pack/1` schema, strict unknown-field
      parsing, duplicate-id checks, template shapes and cross-reference validation.
- [ ] 1.2 Define the canonical form and SHA-256 content hash; reject a hash that does not
      match the normalized manifest; keep `revision` monotonic per pack.
- [ ] 1.3 Preflight the static inventory: plugin presence, declared version, engine gate,
      optional failure policy, port availability and companion executable/data directory.
- [ ] 1.4 Remove `provides.agents` and `provides.agent_teams` from `pluginpkg` parsing and
      validation; reject them as unknown fields with no compatibility path.

## 2. Persistence

- [ ] 2.1 Add `packs` (tenant, id, version, revision, content hash, state, companion
      state, applied/updated timestamps) and `pack_resources` (tenant, pack, kind,
      resource id, owner, template hash, applied revision, managed field set).
- [ ] 2.2 Add companion runtime state (last health, restart count, last error, pid/port
      diagnostics) without storing secrets or environment values.
- [ ] 2.3 Migrations and schema tests; tenant scoping and RLS registration for the new
      tables.

## 3. Approval and API

- [ ] 3.1 Add `GET /v1/packs`, `GET /v1/packs/{id}`, `POST /v1/packs/{id}/apply`,
      `POST /v1/packs/{id}/upgrade`, `POST /v1/packs/{id}/uninstall`.
- [ ] 3.2 Implement the single pack-level durable decision bound to pack hash/action
      (`purgeData` included for uninstall); no per-plugin decision during pack apply.
- [ ] 3.3 Wire the caller's effective grants for every effect; refuse before mutation when
      a required key is missing.
- [ ] 3.4 Emit audit rows for plan/apply/upgrade/uninstall, plugin effects, companion
      lifecycle and purge; never log template bodies or secrets.

## 4. Apply, upgrade and uninstall

- [ ] 4.1 Implement the ordered apply pipeline (install → enable → roles → profiles →
      permission_groups → bots → team_bots → skills → schedules → ui → companion).
- [ ] 4.2 Implement compensating rollback for a failed required step and degradation for
      failed optional plugins; assert no orphan process.
- [ ] 4.3 Implement the three-way diff with the managed-field rule, conflict reporting and
      non-pack resource collision refusal.
- [ ] 4.4 Implement uninstall ordering, retained user-edited templates, default data
      preservation and the explicit `purgeData` path with the `data_ownership` boundary.
- [ ] 4.5 Implement idempotent re-apply (same hash) and boot reconciliation (hash/plugin
      mismatch marks degraded, never silently re-applies templates).

## 5. Companion

- [ ] 5.1 Start/stop/restart the companion as a process group with an env allowlist,
      declared port check, start order and bounded logs.
- [ ] 5.2 Implement the health probe, degraded status, bounded restart with backoff and
      failure visibility.
- [ ] 5.3 Guarantee shutdown on uninstall and `keel serve` shutdown; add an orphan-process
      test.

## 6. Provenance and plugin ownership

- [ ] 6.1 Add `pack {id, version, revision}` and `pack:<id>@<version>` provenance to
      `GET /v1/plugins`.
- [ ] 6.2 Refuse individual uninstall of a pack-owned plugin while the pack is applied;
      keep disable allowed and report it as degradation.
- [ ] 6.3 Ensure individual install/update outside a pack keeps the existing per-plugin
      approval and does not accidentally adopt pack ownership.

## 7. Tests and docs

- [ ] 7.1 Unit tests: manifest/hash, preflight, ordering, three-way diff, purge boundary,
      provenance and pack-owned refusal.
- [ ] 7.2 Integration test with a fake companion: one approval, apply twice, upgrade with
      user edits, uninstall default/purge, no orphan.
- [ ] 7.3 Update `docs/PLUGIN-EXTENSIBILITY.md`, `docs/HARNESS.md` and the Lens pack
      integration notes.
- [ ] 7.4 Run `go test` affected packages, `go vet`, `openspec validate
      keel-product-packs --strict`; independent review P0/P1=0.
