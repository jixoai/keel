# Tasks

## Owner takeover plan (2026-12-16)

- [x] 2026-12-17 review scope correction: 12 production files are in scope — 11 shared production kit/theme files (`web/src/ui/kit/**`, `web/theme.json`) for 4px spacing/color alignment (old 2/3/6px steps map to 4px), controlled-open pass-through, and preview-only opt-out flags, plus a 390 state sub-chip `touchTargetStyle` 44×44 touch-floor minimum in `web/src/screens/board/queue.tsx` (the `sm 6→4` padding alone can measure 42px under Linux font metrics); the five overlay-spacing files (dialog, popover, context-menu, dropdown-menu, tooltip) are split out to a separate change/PR with real open-state evidence and are not part of this branch. Production routes/storage keys/interaction behavior and call-site defaults remain unchanged, with production regression and per-file audit evidence (`evidence/preview/canvas/20261217-r438-fix/production-regression.*`).

Owner's original brief is recorded verbatim in `proposal.md`. Work is agile, page-first, and synced through GitHub issues/`github-collab` on material milestones. The older C1 ledger below is retained for traceability; it is not a prerequisite list for making ComponentsPreview viewable.

- [x] Record the Owner's original brief and design feedback verbatim in the OpenSpec change.
- [x] Start the current-source standalone ComponentsPreview locally for Owner review.
- [x] Aesthetic/product pass: make the canvas a meaningful developer/designer surface (calm compact chrome, group navigation/search, clear specimen cards, readable focus, complete variant/state access), not a debug dump. Figma-like workbench: docked 208px Layers panel (search, multi-tag filters, group/component index), slim top toolbar (zoom/Fit/Reset/prev-next/theme), 280px Inspector, mobile overlay index + bottom Inspector sheet with reserved canvas space; deep-link/entry focus URL sync and readable overlay directives.
- [x] Light/dark theme parity across all preview components and specimens; fix unthemed text/surface/status colors and verify normal-text contrast in both schemes (browser audit: 0 low-contrast rows in both light and dark).
- [x] Introduce 4px-multiple semantic spacing tokens using gestalt proximity/nesting relationships, applied first to popup/overlay layers (`web/src/ui/kit/tokens.ts`; `overlay-control.test.ts` checks the grid).
- [x] Make popup/overlay preview visibility controllable from code/URL (default closed) for direct layout inspection without bypassing real component APIs (`?overlay=Name:open|closed`, canvas toolbar/inspector, single-item `?entry=...&overlay=...`).
- [x] Run root-transform experiments and build a no-iframe dual-root prototype: untransformed Chrome player + CSS-transformed World player using two `createPlayer` instances, anchored native popups inside the world, modal host in Chrome, host bridge and build script.
- [x] Move camera gestures to the outer viewport controller in the dual-player page: wheel pans, Cmd/Ctrl+wheel zooms with cursor anchor, pointer drag/pinch pan/zoom, works across the whole viewport including letterbox and excludes interactive/scroll owners.
- [x] Add semantic multi-tags to `PreviewEntry` (`form`, `overlay`, `navigation`, `feedback`, `layout`, `shell`, etc.), tag filtering and Inspector tag display; Select/Combobox are tagged both `form` and `overlay`.
- [x] Productize the triple-root player as the canonical standalone canvas path: source moved to `web/kit/preview/canvas/`, build script renamed `scripts/preview-canvas-build.mjs`, deep links/URL sync, mobile layout geometry and banner/overlay auto-open verified; the legacy single-root `ComponentsCanvas` remains only for historical capture/test harnesses and is not the canonical delivery page.
- [x] Add TopLayer Presentation World as an isolated NSH World Player for all components (no canvas Chrome Player, no pan/zoom): one component per stage showing its variants/states/layer specimens; overlay/navigation entries open their real live overlay playground here; main canvas cards stay lightweight and never pollute the canvas viewport; closing restores the previous camera/focus.
- [x] Polish Presentation World layout/content: branded header/tag pills, responsive hero base/variant/state grids, layer-only notice/replay, automatic real overlay open for `overlay=Name:open` and layer-only open control; layer-only entries route their real live overlays through Presentation World while form+overlay controls keep non-polluting anchored inline popups; Figma-like Layers/Inspector/mobile chrome finished.
- [x] UI audit pass #2 (2026-12-17): removed all 9 blocked layout/block cards — added `persist: false` opt-outs to Sidebar/ResizablePane/SidePane/WorkspaceShell/SettingsShell, `viewportWidthPx`/`autoCollapse` preview hooks to ResizablePane/WorkspaceShell, enriched layout demo content via per-render compose factories; replaced overlay placeholder text with real result-layer visual specimens (Dialog/AlertDialog/Sheet/Popover/Tooltip/DropdownMenu/ContextMenu/Toast/ToastViewport) that react to focused variants; fixed TooltipText blank preview; fixed sidebar overlay-target Select popup pointer-events (CSS on Chrome portal); Layers list reveals active focused/deep-linked item; copy overlay URL now copies absolute URL and shows copied feedback; cleaned debug notes/metadata/live badges/group label; 48 tests + 56-entry Presentation sweep + browser regression all green.
- [x] Publish the standalone `web/kit` canvas build to `https://alpha-keel-components-preview.fde2e.com/` via guarded alpha upload (initial 2026-12-16 23:45 CST; refreshed 2026-12-17 with ListPreview + ShellPreview + `?mode=shell`; MemAvailable 1399MB > 1200MB), public smoke HTTP 200 + Playwright canvas/ListPreview/Shell/overlay checks OK.
- [ ] Clean up alpha preview `keel-components-preview` after the 24-hour window (after 2026-12-17 23:45 CST) and stop local preview servers when Owner review completes.
- [x] Sync material alpha milestones to GitHub #316/#361 through `github-collab` (no progress-heartbeat comments; initial canvas + composite/Shell updates).
- [x] Complete the all-components and all-variants preview experience, including composite list/empty/loading presentations: manifest now has 56 entries (53 kit + ContainerProof + ListPreview + ShellPreview); variant coverage expanded for Button/Segmented/InputGroup/Combobox/Select/Popover/DropdownMenu/AlertDialog/Progress; `ListPreview` covers list/loading/empty/error/permission-denied with real selection/create/retry/request actions; 48 kit tests green.
- [ ] After ComponentsPreview is accepted, build the preview Shell/MultiLayers informed by the read-only `../openspecui` reference (no copy).
- [ ] Explore wireframe IR and quantified UI lint (subject presence/area/share, grid alignment) together with the Owner.

## Current delivery ledger (2026-12-15)

The team is in **agile prototype implementation and validation**: page-first, then measured detail. GitHub issue/todo tracking and the `github-collab` workflow are the coordination record. This ledger does not authorize commit, push, merge, Shell implementation, or NSH changes. Preserve dirty source/evidence and other lanes; only these five change documents are synchronized in this task: proposal.md, design.md, specs/components-preview/spec.md, specs/shell-multilayers-preview/spec.md, tasks.md.

- [x] C0.1 Five authorized documents synchronized between task worktree and main change copy; the Shell semantic-marker blocker and five-document scope are recorded.
- [x] C0.2 Both repositories have strict-validation, `git diff --check`, and five-document `cmp` evidence from the prior phase.
- [ ] C0.3 Independent review was **CONDITIONAL**, not MERGE. Its residual documentation findings were subsequently corrected, and the user then explicitly directed agile prototype work to begin. This is an implementation-start ledger entry, not a claim of reviewer MERGE. Commit/push/merge remain unauthorized.

### Prototype progress versus acceptance

Current dirty implementation contains the initial canvas/single-item renderer and focused smoke gates are green for the code paths exercised. This records code existence and focused green checks only; it does **not** mark C1 acceptance complete and does not waive evidence or independent review.

- C1 code present: canvas entry path, shared single-item/canvas renderer seam, generated-registry inventory path, provider-safe InputGroup preview, local camera controls, and initial capture/smoke scripts.
- Focused smoke: green only for the exercised inventory/renderer paths; the run-2 result is **internal smoke**, not acceptance evidence.
- Still pending acceptance evidence: measured Fit containment and finite world bounds; readable-scale focus reveal; camera keyboard matrix (expected/actual/status/focus owner, including Home/End); wheel/deltaMode ownership and normalized movement; pointer-anchored zoom; pinch centroid/distance; release-outside/cancel cleanup; search/no-results/jump; resize; mobile toolbar; renderer failure/retry; storage safety; fresh canvas evidence/hash gate; Shell behavior gate; and the separate NSH semantic-marker BLOCKED/UNCOVERED gate.

## Canvas implementation and acceptance

- [ ] C1.1 Add standalone `?mode=canvas` without changing no-mode single-item or historical independent `?mode=kit`; derive canonical ids/count dynamically. Render every id exactly once as live/read-only/BLOCKED with evidence, and assert `canonicalCount = liveCount + readOnlyCount + blockedCount`, where `blockedCount` includes BLOCKED and UNCOVERED cards (also report those statuses separately), exact id-set equality and zero duplicate ids (current source inventory: KIT 53 + 3 preview entries = 56; no helpers/types-as-cards).
- [ ] C1.2 Extract one actual entry-scenario renderer shared only by single-item + canvas; retain `?mode=kit` as its historical separate gallery. Reuse kit-only EntryCard/DemoCell patterns, InputGroupPreview lexically under its provider (prevent isolated child mounting), real control outcomes, preview registry isolation, and closed-by-default overlays. Add a structural/import gate proving both callers use the same renderer and no duplicate scenario composition exists. No NSH or production page/screen edits in the canvas renderer (shared kit/theme scope is recorded in the 2026-12-17 scope correction), openspecui copy, drawing Canvas/bitmap or second inventory.
- [ ] C1.3 Audit mounting/actions for storage writes; use controlled/non-persisting APIs, or read-only real layout with visible limitation. Unsafe mounts remain BLOCKED/UNCOVERED. Verify appearance/settings/pane keys unchanged without cleanup disguising mutations.
- [ ] C1.4 Implement grouped measured card/section grid, finite world from actual bounds plus generous gutter, clipped viewport and fixed responsive kit toolbar/search/status; Fit overview, define readable scale as 1 CSS px/world CSS px with visible non-clipped heading/demo, define focus reveal, no-results recovery, Reset=100% first card, resize-center preservation, mobile toolbar reachability and card-local renderer error/retry evidence. Keep inventory ids represented and live renderer/control state stable during camera changes; every listed path is tested or explicitly UNCOVERED.
- [ ] C1.5 Implement local View camera using cropper-style NSH transform/wheel/responder patterns. Declare and measure client/viewport/world coordinate origins and conversion; capture raw wheel deltaX/Y + deltaMode and normalized CSS-pixel movement; prove pointer/pinch centroid anchoring and distinguish trackpad pinch from modifier-wheel. Matrix covers both pan axes; mouse/touch lifecycle incl. release outside, cancel/terminate and cleanup; clamps/resize; camera-owned arrows, +/-/Fit/Reset, Home/End, next/previous card. Child inputs/selection/controls/nested scroll/overlays retain ownership. Unsupported Scroll-vs-View or host responder/capture semantics are UNCOVERED, not inferred.
- [ ] C1.6 Before/after each canvas capture, hash only the enumerated immutable historical files: root `report.json`, `report.html`, historical `screenshots/` and explicitly listed legacy paths. Exclude new `evidence/preview/canvas/**` and `canvas-rollup.json` from the hash set. Require equal pre/post hashes. Scripts write only to the run directory, rejecting root paths/legacy writers. Preserve root reports/assets; optional rollup is write-once with run SHA-256. Record camera/viewport/card bounds, ids/counts, transform/gesture frames, actual hits, `keyboardMatrix` rows (key, expected/actual, status, focus owner; arrows, +/-/F/0/Home/End/next/previous), control focus/value, storage/theme, screenshots and source/package/script hashes.
- [ ] C1.7 Prove exact id equality/one classification per id and count reconciliation; Fit containment, search/no-results/jump/focus reveal, resize, toolbar and renderer failure; transform/pan/anchor accuracy <=1 CSS px only where coordinates are verified; two-scale/nonzero-pan hits, provider safety, camera `keyboardMatrix` with a row per key (expected/actual action, status, focus owner; arrows, +/-/F/0/Home/End/next/previous), focused control safety, overlay dismissal/focus return, wheel normalization, touch/pinch/release-outside/cancel and clamps. Missing/unsupported host observations remain individually UNCOVERED.
- [ ] C1.8 Capture overview/readable targets at 375x667/390x844/768x1024/1440x900 dark/light, toolbar mobile reachability, computed theme and unchanged storage; recapture single-item and legacy kit regression with the new package. Every changed visual source maps before/after; new files before=N/A(new), after=real screenshot, no auto-exempt visual files.
- [ ] C1.9 Layer gates: canvas and Shell behavior require supported assertions passing and all ids accounted; host gaps remain UNCOVERED. NSH marker collector/acceptance alone remains BLOCKED/UNCOVERED. Owner behavior checkpoint needs immutable history and residual dispositions; semantic-marker completion additionally needs upstream proof. No false global UNCOVERED=0; commit/freeze remains separately authorized.

## 0. 规格、基线与切片边界

- [ ] 0.0 在 issue #316 中维护验收口径，并在 PR 中引用该 issue；验证 issue 链接、OpenSpec 名称与工作分支一致。
- [ ] 0.1 由独立非实现子代理复核 proposal、design、specs 与任务边界；使用 `/Users/admin/Development/GitHub/jixoai/fde2e/node_modules/.bin/openspec validate feat-components-preview-shell --strict` 验证 exit 0，并记录复核报告路径。
- [ ] 0.2 记录基线 `origin/main=27448863`、现有 manifest/registry/gallery/gate 文件所有权和 Keel 会话任务冲突矩阵；验证 task worktree clean（除 change 草稿）且不修改保留 worktree。
- [ ] 0.3 固定 `/Users/admin/Development/GitHub/jixoai/openspecui` 参考 commit `7f841158`，记录参考仓 before/after `git status --porcelain` 与 `git rev-parse HEAD`；验证没有复制代码、测试、资产、品牌或业务实体。
- [ ] 0.4 将本 change 文档以显式路径提交，作为实现冻结基线；验证 main/task 两处 change 文档一致、strict validate 仍 exit 0。

## 1. ComponentsPreview 基础审查面（先于 Shell；单独 checkpoint）

- [ ] 1.1a 建立 standalone ComponentsPreview 入口与 preview-local theme 控制；验证不改 `web/App.tsx`、生产导航或 `keel:appearance`。
- [ ] 1.1b 扩展 manifest 类型（保留 `name/aliases/group/base/compose/wide/states/note` 与 `press` 覆盖），增加 `source: kit | preview`、category、variants（允许 `no-variants`）、scenarios、containerSensitivity，以及 `excludedExports: Record<string, string>`；验证类型/manifest 单测覆盖支持、unsupported 元数据和具名排除理由。
- [ ] 1.1c 扩展 `gen-registry.mjs` 生成 kit-only registry 与 preview registry；验证每个 public renderable export 均作为 entry/alias/composite child 覆盖，非 renderable export 有显式理由，unclassified export 使 gate 非零。
- [ ] 1.1d 实现独立 `KitGallery`（产品 `/kit` 只传 kit registry）与 standalone `ComponentsPreview` host（传 kit+preview registry）的 entry/variant/state selector；验证 unsupported explanation 且不渲染假组件。语义 class marker 验收 BLOCKED：NSH packaged runtime 未传输 `class`/`classList`；marker 断言必须记为 UNCOVERED，禁止以 testID/data-* 替代。
- [ ] 1.1e 建立 preview-only `web/kit/preview/` import boundary；验证 `web/src/**`、`web/App.tsx` 与 `KitGallery.tsx` 的 import graph 及产品 bundle 均不含 preview 模块，且 production storage keys 不被预览改写。
- [ ] 1.2 实现固定 viewport 内 320px/720px 的 preview-only container-sensitive composite；验证 window.innerWidth 不变时一列→两列、child rect 和 container rect 均发生可测变化；container-insensitive 条目显式排除。
- [ ] 1.3 保留 standalone `web/kit` gallery 既有 390/768/1280 default/disabled/error contract；验证 `scripts/kit-gate.sh` 使用 `/?mode=kit`（含 gallery screenshot）仍绿，新 ComponentsPreview 矩阵单独报告。
- [x] 1.3a 对产品应用 `/kit` 做独立 packaged-build 回归：从 `/?fixture=1` 启动后直接打开 `/kit?fixture=1`，另以无 fixture 的生产模式打开 `/kit`；验证 dev fixture 在 390/768/1280（并加 1440）dark/light 解析到 kit，生产模式不渲染 KitGallery（`web/src/data/route.test.ts:23` 断言 `resolveRoute('/kit', false)` 回退 workspace；无后端浏览器停 auth gate），产品 bundle 不含 preview modules。证据：`evidence/preview/canvas/20261217-r438-fix/production-regression.{json,html}`（before `3de8f831` / after `ba493714`；96 张 before/after 截图；209/209 checks）。
- [ ] 1.4 运行 ComponentsPreview 单测/TUI 结构测试并生成 browser evidence；验证 standalone app 在 375×667、390×844、768×1024、1440×900 dark/light 的 required scenarios 产出报告。
- [ ] 1.5 运行 `scripts/kit-gate.sh`、preview-specific import-graph/size/icon/alignment/marker/z-index lint（扫描 `web/kit/preview/**`，排除 tests/generated evidence）、类型检查和相关 kit 测试；切片绿后 owner 通过显式路径立即提交并记录 commit。
- [ ] 1.6 **ComponentsPreview checkpoint**：冻结提交，独立复核 A/B/C 受影响项并由 Owner 接受预览 surface；验证未通过前 2.x 不得开始，回滚 Shell 提交后 1.x 仍绿。

## 2. Shell/MultiLayers 预览组件（依赖 1.6 checkpoint）

- [ ] 2.1 BLOCKED marker lane only: no semantic DOM collector/acceptance until independently packaged upstream NSH class transport proof; no testID/data-* or DOM mutation substitute. Shell behavior work below is not blocked by this marker dependency.
- [x] 2.2 Implement preview Shell composition with existing Keel layout/tokens and real composites for desktop parallel/mobile focused layers, context, action and overlay; verify no openspecui code/branding/business copying and preview imports/lints pass. `ShellPreview` registered in manifest (56 entries) + full-screen `?mode=shell` route; preview-boundary SOURCE-PASS, kit imports/size/icon clean; no openspecui code copied.
- [x] Non-marker browser behavior verified: 1440×900 desktop parallel layers, 390×844 mobile focused context, light/dark states, focus return to invoking Button, scroll preservation (120px/140px), overlay focus/Escape/confirm, document scroll zero, no overflow.
- [x] Implement `open-context`, in-app `back`, `close`; verified context mount, primary scrollTop preserved exactly (desktop 120px, mobile 140px) and focus returned to the exact invoking `shell-open-context` Button; primary stays mounted.
- [x] Implement scroll ownership, blocking overlay, focus capture/return and safe-area token padding; verified document scrollTop=0, document vertical overflow=0, primary/context internal Scroll ownership, overlay covers background and focus returns after Escape/confirm; marker-derived assertions remain separately BLOCKED/UNCOVERED.
- [x] Register Shell in ComponentsPreview (manifest card + Presentation World + full-screen route) and cover states default/loading/empty/error/permission-denied plus 24-row long content; verified primary subject/action reachability at 390×844 and 1440×900 dark/light with zero horizontal/document overflow; remaining viewport sizes use the same responsive composition.
- [x] Verified Shell geometry/overflow/action reachability across 375×667, 768×1024, 1024×768 and 1440×900 in dark/light (0 document/horizontal overflow; action reachable; internal scroll heights measured). Formal evidence bundle export remains in 3.x.
- [x] Run Shell browser checks (Playwright desktop/mobile/light/dark/focus/scroll/overlay/launcher) and TUI model/manifest tests (48/48); marker-gate remains BLOCKED/UNCOVERED until upstream transport proof (no DOM semantic-class claim).

## 3. 集成、冻结与交付证据

- [ ] 3.1 Canvas run reports write only to `evidence/preview/canvas/<run-id>/`; historical root `evidence/preview/report.json` and assets remain immutable. Optional `canvas-rollup.json` is separately named, write-once, and references run reports by SHA-256. Enumerate scenarios from capture manifests; report layered PASS/FAIL/BLOCKED/UNCOVERED, never false global UNCOVERED=0 while semantic transport is blocked.
- [x] 3.2 运行生产回归 capture：1440×900 / 1280×800 / 768×1024 / 390×844 × dark/light 的 workspace/settings/plugins/board 与 `/kit?fixture=1` + `/kit`（无 fixture）before/after；验证 production geometry、route behavior、console/HTTP 0 errors、无横向溢出、storage keys 仅 `keel:appearance` 且 before/after 一致（`zcode-settings-last-section`/pane-width keys 未被 preview 改写）。12 个生产文件逐文件审计：6 个 visual-source 有 before/after 截图（tokens/theme/kbd/separator/spinner + `board/queue.tsx`），6 个 opt-in behavior/API 有明确豁免理由；5 个 overlay 间距文件已拆出本 PR，待独立 change/PR 补真实开态证据。证据：`evidence/preview/canvas/20261217-r438-fix/production-regression.json` / `.html`（209/209 checks，48 对截图）。
- [ ] 3.3 冻结同一 commit，分别委托独立 A 安全、B 功能链路、C 视觉设备子代理；每份 verdict 必须含 frozen SHA、reviewer identity、commands/exit codes、P0/P1/P2 table、evidence paths、MERGE/REJECT 与“实现者未兼任”声明；证据落在 `openspec/changes/feat-components-preview-shell/evidence/gates/`。
- [ ] 3.4 汇总 E2E 每步截图、HTML report 和视觉 before/after 覆盖表；新文件 `before: N/A (new)` 且 after 必须有真实截图。要求 supported functional assertions 无失败、残余 BLOCKED/UNCOVERED 均列 owner/dependency/disposition、P0/P1=0、P2 有 issue/owner；不得要求全局 UNCOVERED=0 而抹去 NSH blocker。
- [ ] 3.5 通过 Keel alpha 交付路径发布 Owner-accessible preview 到 `https://alpha-keel-components-preview.fde2e.com/`；主线程为部署 owner，保留 24 小时后清理；按需先登记 `PORT.md`，记录 build identity/URL/清理时间；验证部署后停止自有服务器/浏览器并留 `lsof`/PID evidence。
- [ ] 3.6 PR 引用 issue #316，包含行为变化、file:line、命令/退出码、证据路径、三轴独立 MERGE 结论；合并后按 Keel release/changelog 规则纳入发布批次和 `docs/releases/v<version>.md`。

## 审查门禁

- [ ] **A 安全红队**（独立子代理）：检查 preview 入口、fixture 数据边界、任意输入/链接/overlay 行为与权限状态；证据：`openspec/changes/feat-components-preview-shell/evidence/gates/axis-a-REPORT.md` 与 `axis-a.verdict.json`。
- [ ] **B 功能与链路红队**（独立子代理）：逐条复现 entry/variant/state、容器变化、layer open/back/close、焦点恢复、滚动、blocking overlay、失败恢复与生产回归；证据：`openspec/changes/feat-components-preview-shell/evidence/gates/axis-b-REPORT.md` 与 `axis-b.verdict.json`。
- [ ] **C 视觉与设备红队**（独立子代理）：检查 375×667 / 390×844 / 768×1024 / 1440×900、dark/light、容器宽度、主次层级、溢出、主体可见性、对比度与生产回归；证据：`openspec/changes/feat-components-preview-shell/evidence/gates/axis-c-REPORT.md` 与 `axis-c.verdict.json`。
- [ ] **P0/P1 清零**；P2 已进入 backlog 并有 issue/owner 去向。
- [ ] 缺陷分级表已回填：问题、严重度、修复提交或豁免理由、复验结果。

## 验收

- [ ] 相关 preview/kit lint、类型检查、TUI/browser 测试与 capture 输出已记录命令、退出码和关键行；`scripts/kit-gate.sh` 仍绿。
- [ ] E2E HTML 图文报告由脚本生成，包含每步截图和结构化断言，禁止手写。
- [ ] 预览交付链接不是 localhost/127.0.0.1；临时本地服务器仅用于受控采集并在结束后回收。
- [ ] 规格变更与实现同步；生产 Shell/Board/会话/Settings 路由未在本 change 中迁移。

## Workflow follow-up

- ComponentsPreview checkpoint 未通过前不得启动 Shell 实现；checkpoint 通过后，Shell 2.2–2.6 behavior slice may proceed while semantic marker collector/acceptance stays independently BLOCKED.
- Behavior archive/checkpoint requires P0/P1 清零、所需 E2E/coverage、部署验证和独立 A/B/C review plus documented residual blockers; it is not blocked by marker transport. Only a claim that semantic-marker work is complete requires packaged upstream proof and marker gate PASS.
