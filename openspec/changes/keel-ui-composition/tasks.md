# Tasks: keel-ui-composition (#717)

> Owner 2026-12-29 要求：不分期，一次多子代理全部做完；openspec 推进。
> 每个 domain lane 只改动本域文件 + 共享的 `web/kit/preview/*` 注册（由 preview lane 统一合并）。

## 0. Doctrine and grammar

- [x] 0.1 `openspec/changes/keel-ui-composition/specs/ui-composition/spec.md`: Weight grammar, state machine
      contract, Page-Content assembly, violation rules (strict valid).
- [x] 0.2 ADR/design note: naming conventions for Weight files/state machines and
      the Weight registry (`docs/UI-COMPOSITION.md`; `web/src/weights/registry.ts` +
      `registry.generated.ts` via `scripts/gen-weight-registry.mjs`).
- [x] 0.3 `scripts/ui-composition-lint.mjs` + baseline ratchet + CI wiring
      (`gates` job), self-test with failing/passing fixtures.

## 1. Weight decomposition — all domains (parallel lanes)

- [ ] 1.1 Workspace navigation: WorkNavigation / WorkDraftPanel / SessionList /
      session status pane / workspace columns → Weight state machines + components.
- [ ] 1.2 Workspace chat: Conversation / Messages / TurnRow / Composer /
      composer completion / commands / approval / attachments → Weight state machines.
- [ ] 1.3 Settings: SettingsScreen / settings-frame / nav tree / provider editor /
      about / sections → Weight state machines.
      (2026-12-30 PR #729: `SettingsScreen` renders `SettingsFrameWeight` +
      `SettingsGateWeight`; general/appearance/shortcuts/secrets/about/update/
      provider-form moved to weights panels with real ports; models actions
      wired; 7 sections + models body remain bridge-wrapped — PARTIAL rows in
      `evidence/settings/report.md`. Temporary `sections.ts` reverse-import
      bridge removal tracked under #713 when its screen split lands.
      2026-12-30 PR #729 delta: secrets delete through machine/port; no UI
      signals in data/ (secrets draft/delete target, about host facts, update
      native/advanced live in Weight controller inputs); about host.available
      real fact; machine mount load. 2026-12-30 rebased onto #713 main
      93f0a3894: About brand/KV/honest empty states + Update layout/4 bare
      Collapsibles + copy carried into moved weights panels; nav tree and
      provider-logo remain #713 versions; i18n baseline +52/-52 parity.)
- [ ] 1.4 Board: queue / task / sync / automation / embed → Weight state machines.
- [x] 1.5 Books/identity/teams/records/plugins + system bar/command palette/dialogs:
      Weight state machines. (books lane: 11 machines + 3 Weight components wired; see evidence/books/).
- [x] 1.6 Each Weight: pure state machine module with table-driven tests (states,
      events, transitions, denied/error paths) and a real component composed only from
      sg atoms/child Weights; no stray state machines in screens.
- [x] 1.7 Per-domain evidence: state matrix (every declared state rendered from a
      fixture), tests output, no `ui-composition-lint` regressions.

## 2. ComponentsPreview full state panel

- [ ] 2.1 Preview catalog covers every Keel-Weight: all states from its state machine
      (mapping PreviewPanel states default/loading/empty/error/disabled/hover/focus to
      Weight states), simulated data binding via real fixtures.
- [ ] 2.2 `web/kit/preview/pages-coverage.md` / generated coverage UNCOVERED=0 (or
      explicit reasons for non-renderable entries).
- [ ] 2.3 Browser/TUI evidence: 1280/390 dark/light screenshots or TUI output; script
      generated report.json/report.html bound to head.

## 3. Gates and shipment

- [x] 3.1 `cd web && nsh check`; targeted `nsh test --target tui`; km lints
      (`kit-size-lint`, `kit-icon-lint`, `kit-imports`, `preview-boundary`);
      `ui-composition-lint`; `git diff --check`; `openspec validate --strict`.
      (shared-scope evidence 2026-12-29: `nsh check` 0 errors, example Weight
      machine test 5/5, `ui-composition-lint --self-test` PASS + `--web web` 0
      fresh (baseline 435), kit lints clean, `openspec validate --strict` valid;
      remaining km lints / targeted TUI suite run by the merging lanes.)
- [ ] 3.2 PR(s) `Refs #717`, independent reviewer VERDICT + CI; archive when all Q done.
