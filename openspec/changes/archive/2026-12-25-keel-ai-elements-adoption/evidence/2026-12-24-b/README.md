# Slice B evidence — keel-ai-elements-adoption (#604)

Script-generated bundle for Slice B (composer controls, pending attachments,
attachment row, welcome suggestions). Owner 2026-12-23 direction: pinned sg AI
Elements (`sg-v2.4.2` at PR base/head, commit `8a4b6b5`, submodule
`third_party/nsh-solid-glass`) consumed as-is, no Keel paint/style overrides;
layout-only wrappers at call sites are listed.

- change: `keel-ai-elements-adoption` · issue #604 · Slice B
- before: PR base `41e55b8ae` packaged web (sg-v2.4.2; Keel Card/Badge/Button/
  Tabs composer + welcome + attachment row)
- after: code commit `44b3f5c92` (ancestor of head) packaged web (same base +
  Slice B diff; sg-v2.4.2 AI Elements: `ComposerFooter`/`ComposerFooterEnd`,
  `Tag`, `Attachment` family, `Suggestion` rows); `sg.beforeSubmodule` =
  `sg.afterSubmodule` = `8a4b6b5f656f1f7121ad5060454b34cdaa5ef54d`
- generator: `capture.mjs` (re-run: `node openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-b/capture.mjs --before …/before/Keel --after …/after/Keel --base-commit 41e55b8ae --code-commit <code commit> --diff-base 41e55b8ae --out <dir>`; `--recompute <report.json>` recomputes assertions/coverage from existing captures)
- outputs: `report.json` (facts + assertions + coverage), `report.html`,
  `coverage.json`, `shots/{before,after}/matrix/*.png`,
  `shots/{before,after}/harness/*.png`, `shots/{before,after}/tui/*.json`
- numbers: 156 captures (78 before + 78 after; 2 × (64 matrix + 14 harness))
  · 115 assertions · 0 failed · UNCOVERED=0 · 19 changed files (3 visual + 16
  exempt) · `sourceDirtyAtCapture=[]`
- `s3-evidence-template --check --base 41e55b8ae --head <head> --coverage coverage.json --dir <this dir>`: PASS (19 changed files, UNCOVERED=0, clean capture)
- package hashes: before `c422eb5e175efff2…` / after `1f90ce7627a6ad53…` (87 files each)

## Review-round fixes reflected in this bundle

- **P1 stale base fixed**: evidence is bound to the real PR base `41e55b8ae`
  (sg-v2.4.2) and a code commit rebased onto it; both packages were rebuilt at
  those commits (`builds.before.commit` / `builds.after.commit`) and the whole
  bundle was re-captured from scratch.
- **P2 768 busy-composer wrap fixed**: mode `Tabs` no longer mount an icon on
  narrow columns (sg `Tabs` always renders its label, so the old "icon-only"
  narrow mode only added a 14 pt glyph per tab and pushed the row to 148+32 pt
  inside the 263 pt footer content box, wrapping to a 72 pt / 144 px shell).
  The toolbar is now one row at 768: before shell 104 px vs after 108 px
  (footer 36 px, delta +4 px; a wrapped footer would be 144 px). Asserted in
  `conversation.web.test.tsx` ("768 忙碌输入区单行工具栏") and in this bundle
  for 1440/1280/1024/768 + 390 (footer 44 px, shell 116 px; touch floor 44 px).
  Note: "icon-only mode tabs" was never a working contract at 768 — sg `Tabs`
  has no icon-only mode, so the narrow comment in `composer.tsx` now states the
  one-row contract as exactly what it is: sg `Tabs` as-is (labels, no added
  icon).
- **P2 harness backdrop committed**: `attachment-row.harness.tsx` now carries
  `backgroundColor: color.background` (from `../ui/kit`, the page shell colour)
  in the PR tree together with `restoreAppearance()`. The **after** capture runs
  the committed harness files unchanged (`harnessSourceParity.afterPatched=false`);
  no runtime patch is applied to the after build. The **before** worktree is a
  detached checkout at `41e55b8ae` (its harness predates this slice and is not
  in the PR diff), so the same two lines are written into that detached tree for
  the before screenshot run only (`harnessSourceParity.beforePatched=true`,
  recorded in `report.json` and `coverage.json`).
- **P3 nits**: `messages.tsx` comment says three suggestion keys; the PR body
  and coverage rows describe `composer-ai-elements.tui.test.tsx` as pinning the
  sg row root + terminal face (the five projection states are covered by
  `attachment-row.tui.test.tsx` + the web harness); that test now asserts the
  queue↔guide mode switch in both directions; `design.md` documents the
  768×900 viewport used by this evidence (same as Slice A's precedent).

## Matrix and states

Viewports 1440×900, 1280×900, 1024×900, 768×900, 390×844 × light/dark × zh;
extras at 1280/768 × light/dark × zh; en chrome states at 1280/768 ×
light/dark.

- Matrix screens (10 screens = 64 cells per phase: 4 matrix screens × 5
  viewports × light/dark = 40, plus 6 extra/en screens × 2 viewports ×
  light/dark = 24):
  `welcome` (empty session, sg `Suggestion` rows), `composer-queue` (会议纪要整理
  running: queue card + mode `Tabs`), `attachment-ready` (发布审批 attachment row),
  `composer-chips` (empty session with 2 pending sg `Tag` chips, added through
  the real `Picker.pickImages` file-chooser path), `welcome-prefill` (suggestion
  pressed → input prefilled, no send), `composer-guide` (queue → guide tab
  switch), `composer-chips-remove` (one chip removed), `welcome-en`,
  `composer-queue-en`, `attachment-ready-en`.
- Harness states (7 × light/dark, 1024, via `nsh test --target web` screenshots):
  `attachment-ready`, `attachment-loading`, `attachment-forbidden`,
  `attachment-error`, `attachment-file-forbidden`; `welcome-default`,
  `welcome-prefill`.
- TUI terminal face: `attachment-row.harness` at 1024 (`nsh test --target tui`
  cell dump) — `attachment-terminal-face` + image status + name present in both
  builds.

## Non-vacuous assertions (DOM/text/geometry — no visual PASS claimed)

1. **sg structure in after** — `composer-footer`/`composer-footer-end` inside
   `composer-surface` on every composer screen (before has neither); pending
   chips are 2 sg `Tag`s (`composer-attachment-1/2`, 28 px, wrapper accessible
   names, localized remove label), before was Keel Badge + 32 px IconButton
   (no `composer-attachment-N` / `composer-attachments` testIDs); attachment row
   root is sg `Attachment` (`attachment-local-0`, facts inside
   `AttachmentContent`, accessible name on wrapper) vs Keel Card whose root
   carried the label and was 243 px tall; welcome rows are sg `Suggestion` rows
   whose accessible name is the row text (before: Button label
   `填入建议，不会发送：…`).
2. **Before/after press changes** — welcome suggestion press prefills the input
   (`把这段材料整理成清晰的行动项`) with welcome still mounted and no running
   indicator, in both builds; queue ↔ guide tab switch flips
   `aria-selected` and the placeholder (`输入消息，当前任务后发送…` ↔
   `输入引导，注入当前任务…` / narrow variants), in both builds; removing a
   chip drops it from the list (2 → 1 chips, 2 → 1 remove controls).
3. **Attachment five states** — harness titles per state (`正在读取附件`,
   `无权限查看附件`, `附件读取失败` + retry, `无权限查看附件内容` + disabled
   download, ready chunk preview) with facts line always visible; every state
   passes in both builds at light and dark, and before ≠ after on ready/welcome.
4. **zh ≠ en** — after `welcome-en`/`composer-queue-en`/`attachment-ready-en` at
   1280/768 × light/dark: `lang=en` vs `zh-CN`; suggestion labels
   `Ask me a few questions…` vs `先问我几句…`; tabs `Queue/Guide` vs
   `队列/引导`; placeholder `Write a message…` vs `输入消息…`; download
   `Download attachment demo-shot.png` vs `下载附件 demo-shot.png`; row label
   `Attachment …` vs `附件 …`; no Chinese in en chrome and no English in zh
   chrome; pixel pairs differ.
5. **light ≠ dark** — 20/20 matrix screen×viewport pairs in after differ in
   luminance and pixels; 7/7 harness states light vs dark differ.
6. **before ≠ after** — every matrix cell differs (40/40: 4 matrix screens × 5
   viewports × light/dark); every zh screen pair differs at 1280 dark zh (7/7).
7. **Narrow toolbar stays one row** — after 1440/1280/1024/768 busy composer
   `composer-footer` height 36 px (≤ 40), attach/mode/stop/send all inside the
   footer band, shell 108 px (≤ 112); 768 before/after shell delta +4 px (104 →
   108), vs 144 px if wrapped; 390 footer 44 px, shell 116 px, all controls
   inside (≤ 124). Mirror test at 768 in `conversation.web.test.tsx`.
8. **Touch size & overflow at 390** — welcome rows ≥ 44 px (56 px), composer
   attach/send/stop ≥ 44 px in busy and idle states, in both builds; no
   horizontal overflow on any after screen at 390.
9. **Owner as-is static audit** — no sg paint/class override on
   `ComposerFooter`/`Tag`/`Attachment*`/`Suggestion` in changed screens; only
   `../ui/solid-glass` import; `QueuePanel` absent from `messages.tsx`; the dead
   locale keys (`welcome.suggestionA11y`, `conversation.queue.*`) absent from
   both locales and unreferenced in sources.
10. **Coverage** — `sourceDirtyAtCapture=[]`; 19 changed files, UNCOVERED=0;
    `s3-evidence-template --check` PASS.
11. **Focused TUI suites** — `composer-ai-elements` (3), `composer-attachments`
    (2), `composer-queue-preview` (1), `attachment-row` (15), `conversation`
    (incl. queue/guide/stop), `transcript-ai-elements`, `App`; 0 failed (see
    gate transcript in the PR body; `report.json` harness runs 14/14 per phase).

## Owner as-is rule and decisions

- **No sg paint overrides**: the changed screens import sg components from
  `../ui/solid-glass` and pass only data/layout-lean props.
  `sg-no-style-override`, `kit-disposition`, `solid-glass-imports`,
  `kit-imports`, `ui-doctrine-lint` (baseline 585, 0 new) are green. One
  layout-only `style={{ width: "100%" }}` on the sg `Attachment` root lets it
  fill the 320 px attachment column (sg's `fit-content` root collapses to its
  160 px minWidth; sg's own specimen passes a width the same way).
- **Layout-only wrappers** at call sites: `ComposerFooterEnd` inner row
  `View`; pending-chip list group `View` (accessible name, testID) and per-chip
  `View` (accessible label — `Tag` has no label prop); `EmptyConversation`
  reading-measure `View` around `Suggestion`; attachment row outer `View`
  (alignment, 320 px width, accessible name — `Attachment` has no label prop);
  `AttachmentContent` inner column `View` (gap/width); `AttachmentTitle`
  wrapper (shrink/ellipsis).
- **ComposerPick decision**: evaluated for the queue/guide mode select and NOT
  mounted — the mode control is the kit/sg `Tabs` (two-way selected state +
  `composer-mode-queue`/`composer-mode-guide` testIDs pinned by tests);
  `ComposerPick` is a single-value popover trigger with no tab semantics.
  Toolbar row uses `ComposerFooter`/`ComposerFooterEnd` with the kit Buttons/
  `Tabs` inside.
- **Narrow toolbar one row**: sg `ComposerFooter` carries `flexWrap: wrap`
  (4 pt gap) and `ComposerFooterEnd` flexes; with the tabs' labels + added
  14 pt icons the narrow row wrapped to two lines. Removing the extra mode-tab
  icons (sg `Tabs` always renders labels regardless) restores the single row
  within the as-is constraint; there is no sg prop for label-less/icon-only
  tabs. Narrow Stop still uses the icon-only 32×32 button (unchanged).
- **QueuePanel removed** (dead code: no product caller or test) with its four
  `conversation.queue.*` locale keys; ui-doctrine baseline tightened 587→585.
- **Suggestion rows**: upstream sg-v2.4.2 already ships `layout="rows"`,
  `rowMinHeight` and per-option `testID`, so `layout="rows"
  rowMinHeight={rowHeight.band}` (56 px) with per-option `testID` needs no
  call-site touch wrapper; accessible name is the suggestion text.
- **Attachment states**: `loading`→`processing`, `forbidden`/`error`/access
  denied→`error`, `ready`→`done`; all per-state faces, plugin preview,
  thumbnail block, delivery fact and download action stay children inside
  `AttachmentContent`/`AttachmentActions`; no `AttachmentMedia` (the 280×158
  preview block is not sg's 40 pt media square); no `AttachmentTrigger` (no
  whole-card open press; download is the one action).
- **Tag chip cap**: Keel's chip name cap tightened 28→16 characters so a long
  name never pushes the 16 pt remove control out of `Tag`'s fixed 176 pt max
  width.
- **Accepted deltas** (recorded in `report.json.residuals`):
  - Welcome suggestion rows: the old bordered card group becomes three sg
    `Suggestion` rows (glass-control each, message glyph, no chevron); row
    height stays 56 px. Accessible name is the suggestion text (old
    `填入建议，不会发送：<text>`); the two `App.tui.test.tsx` presses moved from
    `label:` to `id:conversation-welcome-suggestion-N`.
  - Pending chips: Badge + trailing x IconButton (two controls) becomes one sg
    `Tag` (icon + label + inline remove, 28 px chip / 16 pt remove control).
  - Attachment row: Keel Card (243 px) becomes sg `Attachment` pane (227 px);
    the row's accessible name moves from the root to a layout-only wrapper.
  - sg `Tabs` mode control remains 30 px at 390 (sg's accepted B3 tab height,
    unchanged by this slice); welcome rows and primary composer controls meet
    the 44 pt mobile floor.
- **Upstream asks** recorded (`report.json.residuals.upstreamAsks`): `Tag`
  touch-size/hitSlop for the remove action + label/max-width props;
  `Attachment` label/width prop and a forbidden/error message slot;
  `AttachmentAction` labeled variant; `ComposerFooter` narrow wrapping.

## Selector moves (PR list)

Kept ids: `composer-surface`, `composer-input`, `composer-attach`,
`composer-mode`, `composer-mode-queue`, `composer-mode-guide`, `composer-stop`,
`composer-send`, `composer-hint`, `composer-queue`, `composer-queue-item-N`,
`composer-queue-count`, `conversation-welcome`, `conversation-welcome-title`,
`conversation-welcome-suggestion-1/2/3`, `attachment-local-0`,
`attachment-<fileId>`, `attachment-state-loading/forbidden/error/
file-forbidden`, `attachment-thumb-pending/failed/none`,
`attachment-delivery`, `attachment-terminal-face`.

- New ids: `composer-footer` (sg `ComposerFooter`), `composer-footer-end` (sg
  `ComposerFooterEnd`), `composer-attachments` (pending-chip list wrapper),
  `composer-attachment-N` (sg `Tag` chip).
- Accessible-name moves: welcome suggestion rows now carry the suggestion text
  as their name (old `填入建议，不会发送：<text>`); `App.tui.test.tsx` presses
  `id:conversation-welcome-suggestion-1/2`; `conversation-welcome.layout.test.tsx`
  presses `id:conversation-welcome-suggestion-1` and asserts the sg row name.
- Attachment row accessible name `附件 <name>` stays on the layout wrapper
  (before: on the Card root); `attachment-<id>` stays on the sg `Attachment`
  root.
- Pending-chip accessible names: `已添加附件` on the list wrapper, `附件 <name>`
  on each chip wrapper, `移除附件 <name>` on the sg `Tag` remove control
  (before: Badge label + IconButton label).
- New test: `web/src/screens/conversation.web.test.tsx` "WEB: 768 忙碌输入区单行工具栏——模式标签不换行，壳高不增" (no selector removed).

## Residuals / unreachable

- **Vision limitation (honest)**: this environment's vision model receives only
  a text description of a screenshot (no pixels). No visual PASS is claimed;
  every assertion in this bundle is DOM/text/geometry/luminance based. The 156
  captures are in `shots/` for human/vision review.
- **Before worktree harness shim**: the before phase runs a detached worktree at
  `41e55b8ae`, whose harness predates `restoreAppearance()` and the page
  backdrop; those two lines are written into that detached tree for the before
  screenshot run only and restored afterwards. The after phase runs the
  committed harness files with no patch. The before screenshots are therefore
  taken with the same harness source as after (modulo the landscape/Slice B
  code), which is what makes the light/dark and before/after pixel pairs
  comparable; the shim is disclosed here and in `report.json.harnessSourceParity`.
- **Harness ready thumbnail**: the harness `ready` scenario's fixture thumbnail
  URL (`/v1/files/…/thumbnail`) is not served by the static build, so its
  screenshot shows the failure placeholder; the product `attachment-ready`
  capture uses the bundled `demo-shot` asset and shows the ready thumbnail (the
  TUI cell dump shows `图片附件 · 缩略图已就绪`).
- **File picker**: a real picker dialog cannot be shown headless; Chrome's
  file-chooser interception answers `Picker.pickImages` with
  `web/assets/demo-shot.png`, running the real picker path.
- **sg `Tag` touch size**: pinned Tag's remove control is 16 pt inside a 28 pt
  chip (below 44 pt mobile floor) — as-is rule; upstream ask recorded.
- Native macOS evidence not captured (TUI + packed web only; Slice D owns it if
  a target is available).
- Before/after uses the packaged web build served by a local static server; the
  `composer-queue`/`composer-guide` states are captured from a real send with
  wall clock frozen only for relative timestamps.
