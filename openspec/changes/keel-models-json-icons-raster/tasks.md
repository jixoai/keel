# Tasks: keel-models-json-icons-raster (#710)

> Owner 2026-12-29 需求。基线 `origin/main` @ `121365683`（rebase 后的 main；原基线 `5a416cc54`）；分支
> `feat/models-json-icons-raster`；工作区 `/private/tmp/keel-icons-pack`。
> 一个 PR 交付；任务勾选必须有树内证据或实跑门禁输出。
> 源 zip：`/tmp/models-json-icons-20261229/icons-svg.zip`（release
> `v2026.12.29`，sha256 `13e1ed74a3780ed9e607096cb75c1f009a6c7d0651eb8dad5f0ab3e44432b85f`）

## 0. Planning

- [x] 0.1 Issue #710 created with Owner's verbatim request; OpenSpec change
      `keel-models-json-icons-raster` proposal + provider-logos spec delta
      written; `openspec validate keel-models-json-icons-raster --strict` valid.
- [x] 0.2 Verified zip facts: 44 entries (41 `vector.svg`: 16 brand + 25 agent,
      LICENSE-lobe-icons, NOTICE, manifest.json); zip manifest `schemaVersion: 1`,
      `pack: "icons-svg"`, per-icon 8-hex `sourceHash`; all 41 zip SVG bytes
      sha256 == embedded `icons.manifest.json` `sourceSha256` (41/41 match).

## 1. Embed the full icon pack

- [x] 1.1 Extend `scripts/sync-model-catalog.mjs` to accept the release zip
      (`--icons-zip <path>`), validate the zip manifest (schemaVersion 1, MIT,
      `sourceHash` == sha256(svg) first 8 hex, iconName token, vendorIds),
      normalize all 41 SVGs into `web/assets/provider-logos/` (mono marks get
      light+dark inks per existing LIGHT_INK/DARK_INK; brand marks keep colors),
      write normalized file sha256/bytes into `models.csv.manifest.json`
      `icons.bundledAssets` (10 brand + 25 agent entries; `alibaba` is its own
      brand entry so the picker lists all 41 manifest icons without an alias;
      the 9 pre-existing pack-derived brand assets are byte-compared, never
      overwritten), refresh embedded `icons.manifest.json`, keep
      `web/src/data/models-json-icons.ts` brand-only exports AND add agent mark
      exports (`MODELS_JSON_AGENT_ICONS`, `MODELS_JSON_AGENT_ICON_BY_VENDOR`,
      `modelsJSONAgentIconNameFor`). NOTICE records the models-json pack release.
- [x] 1.2 `--check` validates the embedded pack offline: every manifest entry
      has its bundled file(s) with matching sha256; missing/drifted file fails.
      All 41 manifest entries are covered: 35 `icons.bundledAssets`
      (10 pack brand + 25 agent) + 6 `icons.legacyAssets`
      (openai/anthropic/google/deepseek/moonshot/zhipu: their pre-pack
      @lobehub assets with pinned file bytes/sha256 + provenance; they are not
      the pack's normalized vector and are never overwritten).
      Add `scripts/sync-model-catalog.test.mjs` cases (zip manifest validation,
      sourceHash mismatch rejection, agent-mark normalization, --check drift,
      missing/tampered legacy brand file fails, dropped legacyAssets fails,
      missing `--icons-zip` path fails).
- [x] 1.3 Pin the sync provenance: `models.csv.manifest.json` records the icons
      pack release `v2026.12.29` + zip sha256 + manifest sha256; document in
      `docs/PROVIDER-LOGOS.md` §2/§3 and `docs/MODEL-CATALOG.md` §9.6.

## 2. Pure logo matching + catalog-addressable marks

- [x] 2.1 `web/src/data/provider-logos.ts`: add entries for all 25 agent marks
      (assets imported from `web/assets/provider-logos/`), extend
      `PROVIDER_LOGO_ALIASES` with agent ids (`claude-code`→`claudecode`,
      `gemini-cli`→`geminicli`, `github-copilot`→`githubcopilot`,
      `command-code`→`commandcode`, `hermes`→`hermesagent`, `zcode`→`zai` etc.),
      keep `openai-compatible` / unknown ids neutral.
- [x] 2.2 Pure resolver `providerLogoMatchOf(providerId, modelIds, catalogLookups)`:
      providerId/alias first, then unique `iconName` from the existing catalog
      lookups for the provider's model ids; returns `{key, name, kind: "brand"|"agent", via: "provider-id"|"model-catalog"}` or undefined.
      Catalog lookup mappings stay brand-only: an agent mark named by a lookup
      resolves to undefined (provider-id/alias still resolves agent marks).
      Tests: table-driven (provider id, alias, agent id, catalog iconName,
      ambiguous/unknown/agent-iconName → undefined).
- [x] 2.3 Provider editor shows the auto-matched mark state (自动匹配: <name>)
      using the resolver; no match keeps placeholder; add flow preset tiles
      continue to resolve through ProviderLogo.

## 3. Builtin logo picker + unified rasterization

- [x] 3.1 Add rasterizer `renderLogoBlob(source, size=128)` in `web/src/data/icon-image.ts`
      (or sibling `logo-image.ts`): builtin SVG asset → 24-box scaled into
      128×128 transparent PNG; uploaded image blob → contain-centered on the
      same 128×128 transparent canvas; throws `IconRenderUnavailableError` on
      hosts without OffscreenCanvas. Fixture SVG fallback stays fixture-only.
- [x] 3.2 Provider editor logo field: builtin logo picker (searchable list of
      all bundled brand + agent marks via kit components; no inline SVG paths)
      + existing upload button; both call the same
      `applyProviderLogoSource()` → `renderLogoBlob` → `uploadIconBlob` →
      `editorLogoFileId.set(fileId)`; remove returns to builtin fallback.
      Terminal host shows the honest unavailable state (existing copy).
      The add-provider flow (review P2-4) reuses the same `ProviderLogoField`
      (builtin picker + upload + auto-match label) on its credential step;
      `providerAddProviderRecord` writes only `logo: { fileId }` via
      `withProviderLogo`, and a copy starts from the source row's logo fileId.
- [x] 3.3 Persisted document unchanged: `withProviderLogo(provider, fileId)`
      → server `validateProviderLogos` accepts only the complete raster blob.
      No server change.
- [x] 3.4 Tests: rasterizer unit tests (mock OffscreenCanvas/uploader seam:
      builtin SVG path, upload path, unavailable host, upload blob URL stays
      alive through convertToBlob then revokes, failing convert still releases),
      resolver tests, TUI harness tests under `--target tui` (scripted picker
      runs there too: upload/pick builtin → 128×128 rasterize → upload → save →
      reopen shows custom; add flow logo field; auto-match), existing
      `settings-provider-logo*.test.*` updated.

## 4. Docs, gates, evidence

- [x] 4.1 Update `docs/PROVIDER-LOGOS.md` (§2 table rows for agent marks +
      pack provenance, §3 aliases, §7 picker/rasterization) and
      `docs/MODEL-CATALOG.md` §9.6; `site` citations untouched unless cited
      lines move (`node site/scripts/check-citations.mjs`).
- [x] 4.2 Gates (incl. the #717 composition gates after rebase onto #726):
      `node scripts/gen-weight-registry.mjs --check`,
      `node scripts/ui-composition-lint.mjs --self-test`,
      `node scripts/ui-composition-lint.mjs --web web` (0 fresh; the
      provider-logo field's six `bare-signal`s carry reasoned inline
      `ui-composition: allow-bare-signal <reason>` exemptions until the
      settings Weight lane #717 1.3 owns the migration),
      `node scripts/sync-model-catalog.mjs --check`,
      `node scripts/sync-model-catalog.test.mjs`, `cd web && nsh check`,
      `nsh test --target tui src/data/provider-logos.test.ts src/data/models-json-icons.test.ts src/data/icon-image.test.ts src/screens/settings-provider-logo.test.ts src/screens/settings-provider-logo.tui.test.tsx`,
      `node scripts/kit-size-lint.mjs --web web`, `node scripts/kit-icon-lint.mjs --web web`,
      `node scripts/kit-imports.mjs --web web`, `gofmt -l internal/modelcfg`
      (manifest untouched or regenerated with Go test `go test ./internal/modelcfg -run 'Icon|Catalog'`).
- [x] 4.3 Check in evidence (report + screenshots or TUI harness output) under
      `openspec/changes/keel-models-json-icons-raster/evidence/` proving:
      builtin picker shows all marks, selecting + saving stores a raster fileId,
      upload goes through 128×128 rasterization, auto-match label appears.
      Binding: `evidence/report.json`/`report.html` are regenerated on a clean
      tree; the report records `productCommit` (the commit the gates ran
      against, `workingTreeDirty: false` measured after the transient nsh
      files are restored; the report pair is the child commit of
      `productCommit`). No browser package screenshots were captured (web
      package build not attempted; the report's UNCOVERED list says so
      honestly). Re-run
      `node openspec/changes/keel-models-json-icons-raster/evidence/capture.mjs`
      on a clean tree and commit the pair.
- [ ] 4.4 PR opened with `Refs #710`, green gates, independent reviewer MERGE
      verdict, then merge. (Not done in this lane: the main agent pushes the
      branch and opens/merges the PR; the branch is committed locally only.)

## Notes (relaunch after runtime crash)

- Implemented from scratch on the same worktree; no Codex used; only this
  worktree touched. `--icons-zip` was run against
  `/private/tmp/icons-pack-input/icons-svg.zip` (release `v2026.12.29`).
- The TUI harness (`settings-models.harness.tsx`, `rasterHarness` param) stubs
  only the platform canvas/image-size primitives (`setProviderLogoRasterForTest`)
  so the real `renderProviderLogoBlob` geometry/mono-ink/upload path runs on the
  headless/TUI target. Real OffscreenCanvas pixels were not captured (no web
  package build attempted; evidence says so).
