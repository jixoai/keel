# S3 B0.6 — evidence and review runbook (per batch)

Every B1–B4 batch produces script-generated evidence and passes three
independent review axes plus a fresh-context vision review. This runbook is the
single recipe; nothing below is hand-written per batch.

## 1. Baseline facts (record before any capture)

- **Pinned sg:** `sg-v2.14.1` (`443d92c46aa9dbe7ec414f7f4ca04ba6530dd6d9`,
  annotated tag object `6edba2a9…`, published 2027-01-01T11:23:03Z; patch on
  `sg-v2.14.0`, 12 commits / 54 files +1859/−419: PR #217 NativeShell top-bar
  brand in the main toolbar on every mode (sidebar `TitleBar` pane keeps only
  the toggle + `sidebarHeader` slot; `native-sidebar-brand` removed;
  `nativeToolbarBrandShown` all true; brand wrapper `minWidth: 24` + title
  region 72 pt floor), Windows adaptive sidebar band (`native-sidebar-header`
  padding 8, no `titleBar().left` read), internal `src/sg/capsule.tsx` all-pill
  radius 996 for capsule `Btn`/`Button`/`IconButton`; PR #216 `previewVariantState`
  + additive `syncStateToVariant` (default false); `SG_VERSION` `"2.14.0"` →
  `"2.14.1"`; 1098 tests / 82 files; contract gate 985 self-checks; contrast
  gate 97; i18n 4001 keys; 281 components / 39 modules; theme/ and
  `scripts/lint-solid-glass.mjs` diffs empty; Keel: product NativeShell keeps
  `brandMode="logo"`, `ComponentsPreview` passes `syncStateToVariant`,
  smoke/header/window/preview tests updated, #760 header evidence stale pending
  recapture; Keel's own nsh pin untouched). Prior pin: `sg-v2.14.0`
  (`b28e1663d7bff7edcadee96025259c80652b3b0a`, annotated tag object
  `04fd3130…`, published 2026-12-31T15:17:53Z; additive minor on
  `sg-v2.13.2` (12 commits / 37 files +1380/−79: PR #204 test-practice aliases
  #203 + README screenshots) and 35 commits / 118 files +11524/−645 after
  `sg-v2.13.1`: PR #207 `feat-sg-shell-header-brand` — brand in the top bar
  (`native-sidebar-brand` full / `native-toolbar-brand` otherwise), `brandMode`
  (`none`/`logo`/`full`, default `full`), `shellSidebarBrandForm`, centered page
  title, `nativeToolbarBrandShown` = `mode !== "full"`; PR #210
  `feat-sg-edge-fade` — `edgeFade` default false, `edgeFadeMask`/
  `edgeFadeMaskFor`/`edgeFadeViewStyle`/`EdgeFade`; PR #211
  `feat-sg-liquid-glass-9376` — nsh#9376 tint-only Liquid Glass, new
  `liquidTintFor`/`liquidEdgeShadow`/`liquidButtonControl`/`LIQUID_TINT_TABLE`,
  `liquidTint` semantic change; PR #208 consumer skill/llms docs; PR #209
  `docs/ICONS.md` + `assets/icon.icon`; `SG_VERSION` `"2.13.1"` → `"2.14.0"`;
  1070 tests / 81 files; contract gate 950 self-checks; contrast gate 97;
  140 Preview entries / 281 components / 39 modules; state matrix 61/99/160;
  theme/ and `scripts/lint-solid-glass.mjs` diffs empty; Keel: product
  NativeShell `brandMode="logo"`, smoke/header/window tests updated, #760
  header evidence invalid pending recapture, sg#214 residuals wait for a later
  sg tag; Keel's own nsh pin untouched). Prior pin: `sg-v2.13.1`
  (`989bed52…`, annotated tag `df0bbca7…`, published 2026-12-30T22:48:34Z; PR
  #197 `feat-sg-testing-best-practice` (sg#196 / longbridge/nsh#9240) — patch
  on `sg-v2.13.0`: `scripts/check-test-practice.mjs` (`--self-test` 31 checks;
  consumer `--root <consumer-root>` mode skipping pinned sg copies) enforcing
  one app per test, upstream suite refactor to 1001 tests / 79 files; no
  `src/sg/**` product change except `src/sg/version.ts` + tests; `SG_VERSION`
  `"2.13.0"` → `"2.13.1"`; cumulative delta `sg-v2.12.0..sg-v2.13.1` 17 commits
  / 65 files +3296/−558) and on top of `sg-v2.12.0` PR #199
  `fix-native-windows-left-rail` (sg#198 / jixoai/keel#746)
  — NativeShell's Windows desktop nav is now the left sidebar (`ShellMode` drops
  `"horizontal"`, `native-nav-strip` removed; `nativeToolbarBrandShown` narrows
  5→4) — and PR #195 `refactor-navpage-back` (sg#194): conditional shell
  `BackHandler` registration + official `NavPage` back contract
  (`popOnBack`/`onBackPress`/`onDismiss`/`popOnSwipe`); 1001 tests / 79 files;
  contract gate 804 self-checks (rule (x) 782→800; rule (ab) 800→804); 140
  Preview entries / 280 components / 39 modules; state matrix 61/99/160; theme/
  and `scripts/lint-solid-glass.mjs` diffs empty; Keel: no call-site change; new
  headless `web-extras` test `web/src/screens/windows-nav.tui.test.tsx` proves
  Windows → left sidebar (honest skip under `--target tui`); smoke test asserts
  `SG_VERSION` + NavPage back contract; consumer test-practice gate (`--root .`)
  clean after fixing 25 findings; Keel's own nsh pin untouched). Prior pin:
  `sg-v2.13.0` (`379cf1c6…`, annotated tag `6562936b…`, published
  2026-12-30T21:23:32Z; PR #199 + PR #195) and `sg-v2.12.0` (`fd32d9d7…`, annotated tag `88ed0b9c…`, published
  2026-12-30T12:08:33Z; 1 upstream tag after `sg-v2.11.0`: PR #191 `fix-sg-preview-bay-scroll-and-scoped-dialog`
  (jixoai/keel#737 / nsh-solid-glass#189) — PreviewPanel bounded bay scroll
  (`BAY_MIN_HEIGHT` 170 / `BAY_MAX_HEIGHT` 420, `${prefix}-bay-scroll`, bounded
  flex chain, natural rail height) + additive `layer?: DialogLayer`
  (`"window" | "container"`, default unchanged; `"container"` in-tree
  `ScopedDialog`/`ScopedSheet`; nsh 0.11.1 has no scoped modal host) — and
  PR #192 `feat-sg-chart-stat-card` (39th module `src/sg/kit/stats.tsx`
  `ChartStatCard` + pure UTC-day window helpers/types); `SG_VERSION` `"2.11.0"`
  → `"2.12.0"`; delta 9 commits / 47 files +3166/−214; 731 tests / 78 files;
  contract gate 782 self-checks (rule (z) 749 + rule (aa) 782); 140 Preview
  entries / 280 components / 39 modules; state matrix 61/99/160; ai-parity 114
  unchanged; contrast gate 85 unchanged; theme/ and
  `scripts/lint-solid-glass.mjs` diffs empty; Keel wiring: kit Dialog/
  AlertDialog/Sheet forward `layer`, ComponentsPreview canvas cards contain
  them via `layer="container"`, main-canvas layer specimens use the real
  adapters, canvas card bodies scroll; PreviewPanel bay scroll needs no call-site
  change; Keel's own nsh pin untouched),
  latest released upstream at verification (see
  `s3-b0-retained-upstream-register.md`). Prior pins: `sg-v2.10.0`
  (`33a7d74c…`, annotated tag `f751dba6…`, published 2026-12-28T20:42:18Z;
  1 upstream tag after `sg-v2.9.13`: progressive-blur regression fix (removes
  injected band-base Views + breaking `rampBaseStyle` removal; host grounding
  via internal `src/sg/ground.tsx`), SmallWindow floating-canvas material +
  whole-surface `windowDrag`, Android always blur-less in nsh 0.11.1
  (longbridge/nsh#8715) + opaque non-native drawer/overlay fallback + `onBack`
  on all three shells, public type change `SmallWindowTier` drops `"android"`,
  demo GitHub link + additive `IconName` `github`; 4 PRs #181/#180/#179/#178 +
  #177 docs; `SG_VERSION` `"2.9.13"` → `"2.10.0"`; `src/sg/index.ts` diff
  empty; delta 22 commits / 113 files +3563/−993; 715 tests / 77 files;
  contract gate 705 self-checks; 139 Preview entries / 279 components / 38
  modules; state matrix 60/98/158; ai-parity 114 unchanged; contrast gate 85
  unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty; no Keel
  product call site for removed/changed symbols), `sg-v2.9.12`
  (`b3fcc6c1…`, annotated tag `093b77a6…`, 1 upstream tag after `sg-v2.9.11`:
  SearchField + progressive-blur ramps (band masks, scroll-driven reveal,
  opaque bases) patch — new public consumer `SearchField` + progressive-blur
  rework, 715 tests / 77 files, 139 Preview entries / 279 components / 38
  modules, state matrix 60/98/158, contract gate 640 (rule (v) SearchField
  598; rule (w) ramps 640); real visual change at existing shell call sites),
  `sg-v2.9.11`
  (`62da1213…`, annotated tag `8a8f6d24…`, 1 upstream tag after `sg-v2.9.10`:
  nsh 0.11.1 runtime pin bump — docs/CI/chips-only patch; 701 tests / 76 files;
  contract gate 586; ai-parity 114), `sg-v2.9.10`
  (`f4893915…`, 1 upstream tag after `sg-v2.9.9`: BubbleReactions in-flow pill
  row + Sheet on the native Dialog layer — fix patch, new `sheetWindowInset`
  export; 701 tests / 76 files; contract gate 586; ai-parity 114), `sg-v2.9.9`
  (`b12d4e02…`, 1 upstream tag after `sg-v2.9.8`: NativeShell Windows-strip
  and phone-bottom-bar intent tests — test/docs-only patch; 688 tests / 75
  files; contract gate 539; did not contain the #167 Sheet/drawer fix — landed
  in `sg-v2.9.10`), `sg-v2.9.8`
  (`05583e6f…`, 1 upstream tag after `sg-v2.9.7`: lazy page/specimen loading,
  preload-on-intent and Solid Glass boot spinner — additive minor: new
  optional props `onItemIntent` on `AppShell`/`NativeShell`/`UnifiedShell`,
  `onEntryIntent` on `PreviewPanel`, `onMouseEnter`/`onFocusIn`/`testID` on
  `Btn`; demo lazy page/specimen loading + web bundle split; Solid Glass web
  boot spinner; contract gate rule (s) adds 6 probes + 6 self-test cases for
  `onEntryIntent` (45 negatives + 2 positives; 533 → 539 self-checks); catalog
  138 Preview entries / 278 components / 38 modules; 685 tests / 75 files; no
  new barrel export, no breaking change, theme sha unchanged, lint script
  unchanged, nsh 0.11.0 unchanged), `sg-v2.9.7`
  (`94b693a3…`, 1 upstream tag after `sg-v2.9.6`: public `PreviewPanel` over
  host-owned private catalog — additive minor: new 38th public module
  `src/sg/preview/` exporting `PreviewPanel` + catalog helpers/types (15 new
  value exports, 11 new type exports), demo adaptation, contract gate rule (s)
  533 self-checks; catalog 138 Preview entries / 278 components / 38 modules;
  669 tests / 72 files; no breaking change, theme sha unchanged, lint script
  unchanged, nsh 0.11.0 unchanged), `sg-v2.9.6`
  (`b5a73e6f…`, 1 upstream tag after `sg-v2.9.5`: consumer lint edges —
  lint/docs-only, `scripts/lint-solid-glass.mjs` `standard-select` hardening,
  self-tests 7 → 28, plus docs; only `src/sg/version.ts` moves, no new barrel
  export, no public API prop/theme/motion/runtime change), `sg-v2.9.5`
  (`0fcff310…`, 2 upstream tags after `sg-v2.9.3`: `sg-v2.9.4` Segmented
  radio semantics behaviour-only inside `Segmented` and `sg-v2.9.5` recorded
  sg-v1.7.0 P3 test gaps closed test/contract/docs-only + SpotlightCard
  `-light` derived testID), `sg-v2.9.3` (`4ae05404…`, patch stack on
  `sg-v2.9.1`: `sg-v2.9.2` field/OTP cell contrast gate script/docs-only and
  `sg-v2.9.3` Submenu keyboard verification test/docs-only), `sg-v2.9.1`
  (`0f81a895…`, additive patch on `sg-v2.9.0`: `ConfirmDialog`/
  `AlertDialog` open with keyboard focus on the footer Cancel + optional
  `OverlayButton` `ref`; the bundle also carries `sg-v2.4.3`/`v2.5.0`/`v2.6.0`/
  `v2.7.0`/`v2.8.0`/`v2.9.0` — `GlassShortcutInput`, `ModelSelector` slots/
  `renderOption`/controlled open, `AIChatCommandView` + `aiChatCommandSlice`,
  `MessageScroller` virtualized `List` body and the `DecisionCard` protocol
  (37th public module `src/sg/kit/decision.tsx`)), `sg-v2.4.2`
  (`8a4b6b5f…`, additive patch on `sg-v2.4.1`: IME/CJK composition gating —
  `compositionGate()` in `Composer`/`PromptInput`, additive
  `onCompositionChange`), `sg-v2.4.1`
  (`aa85fcdb…`, additive patch on `sg-v2.4.0`: AI Chat View default attachment
  thumbnails — `AIChatAttachmentCard` renders `thumbnailUri`/image `uri`
  through kit `AttachmentMedia variant="image"` + nsh `Image` cover 28pt,
  uploading spinner precedence, icon/onError fallback,
  `attachmentThumbnailSource` module-only; Preview default variant thumbnail),
  `sg-v2.4.0` (`ea1dc514…`, additive minor on `sg-v2.3.2`: AI Chat View
  public module `src/sg/views/ai-chat/` (36th module, barrel-exported
  `AIChatView`/`AIChatProvider`/`useAIChat`/`createAIChat`/
  `DEFAULT_AI_CHAT_LABELS`/`resolveAIChatLabels` + public types; Preview entry
  `ai`/`AIChatView`), AI-elements consumer asks (`Suggestion` rows,
  `AttachmentMedia` image children, `MessageHeader`/`MessageFooter` testID),
  NativeShell + UnifiedShell lazy bar-frame styles (#141 follow-ups), AI a11y
  follow-up (#33)), `sg-v2.3.2` (`39cadaa9…`, patch on `sg-v2.3.1`: AI-elements
  consumer asks + UnifiedShell lazy bar-frame), `sg-v2.3.1` (`afd4639d…`,
  patch on `sg-v2.3.0`: AI a11y follow-up #33 + NativeShell lazy bar-frame),
  `sg-v2.3.0` (`eaa9a674…`, additive minor on `sg-v2.2.0`: runtime pin nsh
  0.11.0 (`02c8f4f`), `GradientText` + `gradientTextStyle`,
  `TurnStatus`/`Reasoning` shimmer, native TitleBar height snapshot (issue
  #141 / PR #144), Batch 3 a11y/state-matrix tests), `sg-v2.2.0`
  (`731782b0…`, additive minor on `sg-v2.1.1`: `SmallWindow` layout #133 +
  consumer components issue #135/PR #136 — Item family, Listbox, Status,
  PasswordInput, PageHeader, InputGroup inline orientation,
  MenuSectionHeading), `sg-v2.1.1` (`44deada9…`, patch on `sg-v2.1.0`: RingMeter HUD
  primitive #109/#128 + Windows framed Mica demo fix #129/#130), `sg-v2.1.0`
  (`a5e55c8d…`, additive on the breaking `sg-v2.0.0` shell unification),
  `sg-v1.11.1` (`fa024ff6…`) and `sg-v1.10.1` (`825d6e92…`); the B0 baseline
  capture was on `sg-v1.8.1` (`312ad02`); B1–B4 record the pin they were
  captured on (B4 PR #561 was rebased onto `sg-v2.1.0` at main `6544183a`,
  re-captured on that pin, and consumes the upstream `#111` single-construction
  fix; merged as #561 on main `889b6321`). The `sg-v2.1.1` patch bump, the
  `sg-v2.2.0` minor bump, the `sg-v2.3.0` minor bump, the `sg-v2.4.0`
  minor bump, the `sg-v2.4.1` patch bump, the `sg-v2.4.2` patch bump, the
  `sg-v2.9.1` pin bump (7 tags at once, from `sg-v2.4.2`), the `sg-v2.9.3`
  patch bump (2 tags at once, from `sg-v2.9.1`), the `sg-v2.9.5` patch bump
  (2 tags at once, from `sg-v2.9.3`), the `sg-v2.9.6` patch bump (1 tag,
  lint/docs-only, from `sg-v2.9.5`), the `sg-v2.9.7` additive minor bump
  (1 tag, public `PreviewPanel`, from `sg-v2.9.6`), the `sg-v2.9.8` additive
  minor bump (1 tag, lazy page/specimen loading, preload-on-intent and Solid
  Glass boot spinner, from `sg-v2.9.7`), the `sg-v2.9.9` test/docs-only
  patch bump (1 tag, NativeShell Windows-strip and phone-bottom-bar intent
  tests, from `sg-v2.9.8`), the `sg-v2.9.10` fix patch bump (1 tag,
  BubbleReactions in-flow pill row + Sheet on the native Dialog layer with
  `sheetWindowInset`, from `sg-v2.9.9`; #657 evidence lives under
  `openspec/changes/keel-ui-conversation/evidence/issue-657/`, not a migration
  batch) and the `sg-v2.9.11` docs/CI/chips-only patch bump (1 tag, nsh 0.11.1
  runtime pin in the sg tree, from `sg-v2.9.10`) have no new
  migration evidence dir (theme unchanged,
  no product visual change; no component migrated in the bump; only Segmented
  test assertions follow the sg-v2.9.4 radio role/`checked` vocabulary). The
  `sg-v2.9.12` SearchField + progressive-blur ramps patch bump (1 tag, new
  `SearchField` + band-mask / reveal / opaque-base ramp rework, from
  `sg-v2.9.11`) also has no new migration evidence dir, **but it is a real
  visual change at existing shell call sites** (the reworked ramp masks /
  reveal / underlay render through `NativeShell`/`AppShell`/`UnifiedShell`;
  theme unchanged, no component migrated); visual acceptance on native
  macOS/Windows and Keel screenshots is recorded as a follow-up in §9.9.16.
  The `sg-v2.11.0` minor bump (1 tag from `sg-v2.10.0`: `Collapsible`
  framed/bare faces — optional `variant?: "framed" | "bare"`, `framed`
  default one panel face with row 8 / tile 7, `bare` no root face and row 11;
  props/a11y/motion unchanged; `SG_VERSION` `"2.10.0"` → `"2.11.0"`; delta 11
  commits / 53 files +884/−154; 717 tests / 77 files; contract gate 724
  self-checks; 139 Preview entries / 279 components / 38 modules) has no new
  migration evidence dir; Keel migrates 4 Card-hosted `settings.tsx`
  disclosures to `variant="bare"` (single outer face) and keeps
  `ModelMetadataDialog` `model-advanced` framed; theme unchanged, no
  component migrated; the smoke test renders both faces through the barrel.
  The `sg-v2.10.0` minor bump (1 tag from `sg-v2.9.13`: breaking removal of
  public `rampBaseStyle` + `SidebarBlurBase` with host grounding via internal
  `src/sg/ground.tsx`, SmallWindow floating-canvas material + whole-surface
  `windowDrag`, Android always blur-less in nsh 0.11.1 + opaque non-native
  drawer/overlay fallback + shell `onBack`, public type change
  `SmallWindowTier` drops `"android"`, demo GitHub link + additive `IconName`
  `github`) has no new migration evidence dir; Keel has no product call site
  for the removed/changed symbols (grep 0 in `web/src` product; only the smoke
  test updated), theme unchanged, no component migrated; visual acceptance of
  the grounded shell ramps / Android fallback on native macOS/Windows + Keel
  screenshots remains the §9.9.16 follow-up. The `sg-v2.9.13` patch bump had
  no Keel product visual change.
- **Shell baseline sequence (already executed):** S2-A merged `f41775ca` →
  `chore/sg-v1.8.1` bump `82616bbc` (includes v1.7.2 left-nav scroll,
  brand/search overlay header, sidebarBlur top ramp) → post-bump NativeShell
  visual review `openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`,
  then the `sg-v1.10.1` pin bump (`feat/sg-v1.10.0-bump`) with its visual smoke
  under `openspec/changes/keel-sg-component-migration/evidence/2026-12-21-sg-v1.10.1/`,
  then the `sg-v1.11.1` pin bump (`feat/sg-v1.11.0-bump`) with its visual smoke
  under `openspec/changes/keel-sg-component-migration/evidence/2026-12-21-sg-v1.11.1/`,
  then the `sg-v2.1.0` pin bump (`chore/sg-v2.1.0-bump`) with its visual smoke
  under `openspec/changes/keel-sg-component-migration/evidence/2026-12-22-sg-v2.1.0/`.
  S3 evidence uses this current shell; never the pre-v1.7.2 shell.
- **Before/after builds:** two real packaged builds (`nsh package --target web`)
  on the same fixtures/data/state:
  - before = the batch branch's merge-base with `origin/main` (the pinned code
    before that batch's component changes; if multiple batches merged, the
    merge-base that includes the prior batches);
  - after = the batch head.
  Record each package's file count and whole-package SHA-256.
- **Dirty check:** `sourceDirtyAtCapture` = `git status --porcelain` tracked
  changes at capture time (must be `[]` for a clean capture; if non-empty,
  record the list and do not claim clean). `scripts/s3-evidence-template.mjs`
  writes the report with the FAIL row and **exits 1** on a dirty capture; it
  covers this in `--self-test`.

## 2. Changed-file coverage definition (`UNCOVERED=0`)

Following the project visual-audit rule (as used by S2-A/S2-B evidence):

- The changed-file set = `git diff --name-only <base>..<code>` for the batch
  PR, **excluding** generated evidence outputs under the batch's
  `evidence/<date>/`.
- Every changed file has either:
  1. a **before/after screenshot pair** for its affected screen/state
     (`shots/before/...` + `shots/after/...`), or
  2. an explicit **exemption** with proof:
     - type 1: test / harness / tool / config / documentation / comment-only
       change;
     - type 2: deleted or unreachable file (a removed component implementation
       with its old screenshot if it was reachable);
     - submodule/dependency pin (only a dedicated bump PR);
     - generated registry/pages output regenerated beside its input (list the
       `--check` output as proof).
- `UNCOVERED=0` is asserted by the capture script from this list; a row with no
  pair and no exemption is `uncovered` and fails the run.
  `UNCOVERED` is **not** capture-row count: it is every changed file.

**`headCommit` semantics:** a batch `report.json`/`coverage.json` carries
`headCommit` = the evidence-generation commit the capture/re-render ran from
(B3: `f8d50a3e`), beside `codeCommit` = the packaged product code commit (B3:
`700ca604`) and `baseCommit` (B3: `9f830f78`). The batch's final PR head may be
a later **evidence-only binding commit** that only re-labels `headCommit` and
re-renders the same captures (`capture.mjs --render-existing`); `headCommit`
is therefore **not** required to equal the final PR head. The evidence itself
is unchanged when `sourceDirtyAtCapture=[]` and the shot hashes stay identical.
Do not "correct" `headCommit` to the merge head.

## 3. Capture matrix

| Axis | Values |
|---|---|
| Viewports | **390×844, 768×1024, 1024×768, 1440×900** |
| Themes | **light, dark** (appearance toggle; sg stock palette, no Keel theme edit) |
| TUI | where the component is reachable: the batch's TUI test(s) in `nsh test`; record pass/fail per component state |
| Component states | default / loading / empty / error / permission-denied / disabled / success / press where applicable (the batch's component matrix; B0 lists the required per-batch state faces in `design.md` §8) |
| Screen journeys | the batch's real product screens from the lock list (`s3-b0-ownership.md`); existing fixtures + same data |
| Locales | zh-CN at minimum (en where the batch changes copy); shell locales already covered by S2-A/S2-B evidence |

For every changed component file, capture at least the states it changes; for
every changed screen block, capture the screen journey at 390/768/1024/1440 ×
light/dark. `capture.mjs` writes:
`report.html` (script-rendered), `report.json` (codeCommit, baseCommit,
diffBaseCommit, sourceDirtyAtCapture, builds, matrix, assertions,
changedFiles with kind/proof/registrant/date, shots with sha256/luma/facts,
residuals), and `shots/**`.

## 4. A/B/C review axes (implementer is none of them)

Each axis is a separate reviewer with fresh context; it reads the PR diff,
evidence `report.html`/`report.json` and runs the gate commands below.

- **A — security / red team:** no permission/route/tenant/auth behaviour
  change; no new host/window/network/secret/dependency surface; event and
  controlled semantics preserved (open/close, value/onChange, selection,
  dismissal); a11y state preserved; temp files/processes cleaned (no orphan
  server/browser). P0 = core task impossible or data lost/silently broken;
  P1 = consistency break visible to users.
- **B — functional / link red team:** real journeys for every migrated
  component in its product screens across the required states; no dead
  control; call-site migration preserves data/events/selection/dismissal; TUI
  text/behaviour checks; gallery entries/registries intact; no
  `export *`/dual export; old compound symbols gone.
- **C — visual / device red team:** captures at 390/768/1024/1440 ×
  light/dark; no overflow/clipping; touch targets and keyboard focus;
  accessible names; no Keel style override on sg; contrast ≥ 4.5:1 measured on
  sg's palette; TUI/web parity; scroll owners and overlays correct.

## 5. Vision review (fresh context)

An independent vision reviewer who has not seen the implementation compares
the generated before/after images per changed component/screen and reports
**PASS** or lists P1/P2 findings. P0/P1 must be zero before the batch may use
"done" wording; a P2 is recorded as accepted or fixed. The vision reviewer
does not edit code.

## 6. Gate commands (exact, copyable, from `design.md` §7)

Run from the repo root in the batch worktree with the submodule checked out at
the pinned tag:

```bash
# type checks
( cd web && nsh check )
( cd web/kit && nsh check )

# consumer lint (scoped; --root takes one root)
node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --self-test
node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web/src/ui/kit   # B0 advisory; B2 exit gate clean
node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web              # baseline 2 kit + 2 open-intelligent opt-outs; B2: only 2 open-intelligent

# import/theme/registry/size/icon/alignment/table/preview/shards gates
node scripts/solid-glass-imports.mjs --self-test --web web
node scripts/kit-imports.mjs --web web
node scripts/kit-disposition.mjs --self-test
node scripts/kit-disposition.mjs --web web
node scripts/sg-no-style-override.mjs --self-test
node scripts/sg-no-style-override.mjs --web web
node web/kit/gen-registry.mjs --check
node scripts/pages-coverage.mjs --check
node scripts/kit-size-vocabulary.mjs --check
node scripts/kit-size-lint.mjs --web web
node scripts/kit-icon-lint.mjs --web web
node scripts/ui-alignment.mjs --web web
node scripts/theme-stock-equivalence.test.mjs
node scripts/table-columns.mjs --web web
node scripts/preview-boundary.mjs --web web --kit web/kit
node scripts/web-tests-shards.mjs --check
git diff --check
```

`gen-registry.mjs` / `pages-coverage.mjs` need the workspace TypeScript parser:
on a machine without `node_modules` set `NODE_PATH` to the workspace
`typescript` install (or run where TypeScript is installed). CI's Node 26 LTS
+ OpenSpec toolchain covers it; the batch PR records the exact command output.

Also run the affected kit/TUI/web suites:
`basic`, `container`, `form`, `overlay`, `p0`, `p1-*`, `toolbar-followup`,
`alignment`, `input-group`, `table-layout`, `table-geometry`, plus the batch's
call-site screens (settings/books/board/surfaces). The B0 new tests:
`cd web && nsh test src/ui/kit/components/s3-b0-prereq.test.tsx` and
`cd web && nsh test src/ui/kit/components/s3-b0-forms.test.tsx`.

## 6.1 Non-destructive template check

`node scripts/s3-evidence-template.mjs --base <sha> --head <sha> --coverage
<coverage.json> --dir <evidence-dir> --check` validates changed-file coverage
and the dirty capture without writing a reduced report over the batch's richer
`report.json`/`report.html`. `--check` wins over `--report <file>`: even when
`--report` is passed, no `report.json`/`report.html` is created or overwritten
(proved by `--self-test`). Without `--check`, the template overwrites the
batch's report files unless `--report <file>` names a separate output.

## 7. Evidence path and PR contents

- Evidence directory: `openspec/changes/keel-sg-component-migration/evidence/<YYYY-MM-DD>-<batch>/`
  (or the batch change's own evidence dir if a follow-up change is opened);
  generated only by `capture.mjs` (copy/adapt the S2 generator for the batch's
  screens). No `/tmp` paths in the report; no production writes.
- The batch PR body starts with `🤖jixoai/keel@wedge1⌨️`, includes
  `Refs #528 #485 #519`, states the as-is rule, component list/deletions/gaps,
  evidence path, gate results, P0/P1/P2 review results, `UNCOVERED=0`,
  `sourceDirtyAtCapture`, and opens for review without merging.
- Commit title carries `🤖jixoai/keel@wedge1⌨️`, trailer `🤖 wedge1`.

## 6. B2 outcome (2026-12-21, delivered)

- **Pinned/unreleased wait:** B2 started from `origin/main` `7bcdd846` (B1 merged,
  `sg-v1.11.1` pinned). It found the pinned `sg-v1.11.1` `Combobox` could not
  forward controlled query/filtering, free-text commit or a prefix slot (the
  credential-reference reader loses its free-text `env:NAME` entry and inline
  kind slot). Owner decision: **Option 1 upstream waiting** on
  `jixoai/nsh-solid-glass#115` (opened by Owner; later **accepted upstream** —
  additive pass-throughs implemented on the `sg-v2.0.0` worktree, targeted
  next tag `sg-v2.1.0` not released yet; waiting rationale “accepted upstream,
  pending sg-v2.1.0 tag”). `combobox.tsx` stays frozen, no dual export, no
  paint; the other 8 components migrated.
- **B2.14 lint exit gate (adjusted):** `--root web/src/ui/kit` clean after
  `select` migrates (select opt-out removed); `combobox.tsx` S2-A opt-out
  remains masked as the single waiting exception; `--root web` shows only the 2
  recorded open-intelligent `menus.tsx` hits.
- **input-group / password-input:** evaluated only; both remain frozen. See
  `s3-b2-input-group-password-evaluation.md`.
- **Upstream release seen at the B2 gate:** `sg-v2.0.0` (breaking shell
  unification; no form component change); pin kept `sg-v1.11.1` in B2.
- **Upstream #118 (OPEN P1) blocking residual:** disabled states are visually
  identical to default on `GlassCheckbox`/`GlassRadio`/`RadioGroup`/
  `GlassNumberInput`, and `GlassSwitch` disabled keeps its label/detail at full
  brightness (a label-less `GlassSwitch` also paints a stray 46px top divider).
  Keel-side: label-less product switches gained visible labels + `first`
  (board automation/sync), wrapper a11y is removed (testID-only wrapper;
  visible label is the accessible name, no duplicate announcement), no paint
  override/fork, disabled visuals are not claimed as changed. Recorded in
  `residuals.residualOwnerItems` of the evidence report, the retained
  register §2, design §4/§5, tasks B2.4/B2.5/B2.14, spec and the PR body.
- **Evidence recapture (2026-12-22):** recaptured before `7bcdd846` / after
  the latest code head with `sourceDirtyAtCapture=[]`; added real states for
  the login required-stage form, provider-add credential reference mode
  (env/secret/typed), settings-general, settings devices/skills/storage
  harness states, board sync/automation switch rows and board sheets,
  kit-select pair for `kit-manifest.tsx`; Textarea `work-navigation.tsx`
  preserves 3 rows explicitly and the `surfaces/speech/index.tsx` 3→4 rows
  delta is recorded in residuals; removed the blanket unchanged-pair
  pass; every visual row has its own differing pair or truthful exemption
  (standalone preview files, site citation lock/docs, tests/tooling).
