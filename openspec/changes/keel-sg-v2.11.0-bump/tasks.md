# Tasks: keel-sg-v2.11.0-bump

## 1. Pin bump

- [x] 1.1 `third_party/nsh-solid-glass` gitlink `33a7d74c…` (sg-v2.10.0) →
      `84603cc74ee7eaf14e57a190e3c4c388d7f6b813` (sg-v2.11.0, annotated tag
      object `d1cde3bec1d0fba44b95d57261a3842a4d49ebfb`, published
      2026-12-29T15:06:30Z; 3 assets: macos 20751812 sha256 `3feaea2b…`, web
      20132840 sha256 `26a816d9…`, SHA256SUMS 188 sha256 `e1442909…`).
      Upstream delta 11 commits / 53 files +884/−154; `SG_VERSION` `"2.10.0"`
      → `"2.11.0"`; `src/sg/index.ts` diff empty (no new runtime export;
      `CollapsibleVariant` via existing `export * from "./kit/navigation"`);
      theme/ and `scripts/lint-solid-glass.mjs` diffs empty; rule (y) 11
      probes + 11 self-test cases → 724 self-checks; 717 tests / 77 files;
      139 Preview entries / 279 components / 38 modules.

## 2. Call-site migration

- [x] 2.1 `web/src/screens/settings.tsx` `settings-advanced` (in `AdvancedCard`'s
      `Card`), `settings-models-diagnostics` (nested in `AdvancedCard`),
      `settings-plugin-diagnostics` (in `settings-plugins` `CardContent`),
      `settings-update-advanced` (in `settings-update` `CardContent`): add
      `variant="bare"`; outer `Card`s unchanged.
- [x] 2.2 `ModelMetadataDialog`'s `model-advanced` keeps the default `framed`
      with a comment (FieldGroup, no outer Card).
- [x] 2.3 `web/src/ui/kit/components/collapsible.tsx`: header updated to
      `sg-v2.11.0`, documents `variant` and re-exports `CollapsibleVariant`.
- [x] 2.4 Other `Collapsible` sites evaluated and recorded (not changed):
      `plugins.tsx` `plugin-detail-*` (in Card), `board/task.tsx` copy error
      row, `messages.tsx` turn-error banner Card + segment fold,
      `surfaces/image` negative prompt in CardContent, kit `harness-container`
      (standalone), `open-intelligent` demo catalog (separate vendored layer).

## 3. Pin text + smoke test

- [x] 3.1 `NOTICE` (`sg-v2.11.0`, commit `84603cc74ee7eaf14e57a190e3c4c388d7f6b813`),
      `design/PRODUCT-DESIGN.md`, `web/README.md`, `scripts/kit-disposition.mjs`
      pinned lists, kit comment current-pin headers, `s3-b0-form-contract.ts`.
- [x] 3.2 `web/src/ui/solid-glass.smoke.test.tsx`: `SG_VERSION`/`sgVersion`
      2.11.0; pin comment for the additive Collapsible variant; new test
      `TUI: sg-v2.11.0 Collapsible faces — framed one panel face, bare adds
      none` with `web/src/ui/solid-glass.collapsible.harness.tsx`; barrel test
      asserts `typeof Collapsible === "function"`.
- [x] 3.3 OpenSpec current-pin text updated for `keel-sg-component-migration`
      (design §9.9.19 header/pin note, proposal, tasks X.29, s3-b0-* docs,
      spec narration), `keel-native-header-actions/design.md`,
      `openspec/specs/app-shell/spec.md`; historical `docs/releases/*` and
      archived changes untouched.

## 4. Gates

- [x] 4.1 `cd web && nsh check` (`✓ No type errors`).
- [x] 4.2 `nsh test --target tui src/ui/solid-glass.smoke.test.tsx` (3 tests
      passed; negative control: with the pre-bump assertion the bare-row
      corner-radius check fails).
- [x] 4.3 `node scripts/kit-size-lint.mjs --web web`, `kit-icon-lint.mjs`,
      `kit-imports.mjs`, `kit-disposition.mjs --web web` (+ `--self-test`),
      `solid-glass-imports.mjs --web web`, `sg-no-style-override.mjs --web web`
      (+ `--self-test`), `theme-stock-equivalence.test.mjs`,
      `ui-doctrine-lint.mjs --web web`, `web-tests-shards.mjs --check`,
      `git diff --check`.
- [x] 4.4 `openspec validate keel-sg-v2.11.0-bump --strict` valid.
- [x] 4.5 `node site/scripts/check-citations.mjs` (EN+ZH plugin docs citation
      `settings.tsx:7127` → `7139`, lock updated; 1669 OK).

## 5. Not covered / follow-ups

- Other `Collapsible` sites inside Cards (`plugins.tsx` detail, messages
  turn-error banner / segment fold, image negative prompt) are candidates for
  a later `variant="bare"` pass; no visual evidence dir for this bump.
- `settings.tsx` is also touched by the parallel #713 visual lane; conflicts
  are expected at the 4 migrated call sites and the new comments.
