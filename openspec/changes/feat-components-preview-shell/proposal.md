# Proposal

## Owner's original brief (verbatim)

> Recorded 2026-12-16 at the Owner's request. These are the Owner's original words from the earlier GPT-model session; they are the intent source for this change and take precedence over previous paraphrases.

### 1. shell + component + lint

> 我觉得得这样走：shell+component+lint。
> shell 提供界面的脚手架，这个脚手架是我和你一起打磨好，后续的内容往这个脚手架里面去添加就行。不单单是 nav+topbar 这样的概念，还有 layer，以及各种 layer 的规范。这个 shell 为桌面端和移动端提供了低心智负担的框架。
>
> component 提供标准的容器查询优化后的组件。我们也要有一个全局组件库的 preview 页面来做全局审查。除了基础组件，还有复合组件，这种组件通常是页面的主体，比如某类数据结构的列表、空列表、加载中的列表。我们一直需要一个 preview all compoents and variants 的界面。
>
> lint，是指将界面的验收标准做量化，比如界面一定要出现主体，什么是主体：基于当前聚焦的层级视图，这个主体在界面中的面积至少多少，占比至少多少等等，我们需要转化成可量化的东西。这些是很抽象的，核心的技术方向大概是将不同尺寸的界面渲染后，导出线框内容，这需要我们对界面的内容先做好标识。导出线框后，基于标识信息，去做lint。比如和网格的对齐比率多少，主体占比多少等等。这个方向目前在业内没成标准的东西，得我们自己手搓。需要你和我一起打磨

### 2. Start with ComponentsPreview, then Shell preview

> 首先在 shell 的设计上，我建议你参考我另外一个项目 ../openspecui，这个项目提供了一种移动端到桌面端都适用的一种 Shell，并包含 MultiLayers。不是让你复刻，只是让你学习其中的思路。
>
> 不过你得先把 ComponentsPreview 先搭起来。然后把这个 Shell 组件搞出来给我做预览。

### 3. Real-time pan/zoom canvas

> 我需要实时预览，在一个巨大的可以平移缩放的画布中看到所有

### 4. Agile delivery and GitHub sync

> 敏捷开发，快速把页面搭建出来，然后补细节。使用 github issues todo 向我跟进你的计划。
> 你也要用 github-collab 和我同步

### 5. Reference project

> https://ui-journey.bymona.dev/ 这个项目你看一下，能不能帮到你

### 6. Over-defense feedback

> 你是不是多度防御性编程了，基本的工作都没推进？

## Owner takeover and design feedback (verbatim, 2026-12-16)

> 你不要迷信之前 GPT 之前做的这套，我更相信你的审美，请你来主导推进，用 openspec 记录我的原话，完成我们的愿景

> 而且我很不喜欢它目前展示组件的方式。你用你自己的审美来做来打磨，要做出真正有意义的，对我们的项目开发有价值的，对设计师有价值的东西来

> 另外你发现没有，很多组件没有正确适配亮色模式暗色模式。

> 这个 ComponentsPreview 暴露出很多问题，你可以安排 vision 子代理来修复：
>
> “建议以 4 为倍数的全局间距体系，token 化，根据产品内各元素的逻辑关系（含嵌套），使用格式塔原则进行赋值。”
> 这个建议特别要用在一些弹出层上，我个人建议是，弹出层统一能通过代码来控制显隐，这样你和我才能直观一些布局问题。

## Why

Issue [#316](https://github.com/jixoai/keel/issues/316) tracks the need for a durable review surface before Keel UI work is promoted into product routes. Keel has a real kit registry and gallery, but reviewers cannot inspect all registered components, supported states, container behavior, or a responsive spatial Shell from one controlled surface.

This change is deliberately ordered: **ComponentsPreview is implemented and independently accepted first; Shell/MultiLayers preview is then enabled as a second slice inside that surface.** The Shell remains preview-only until its spatial contracts have been reviewed against rendered evidence.

## What Changes

- Evolve the existing standalone `web/kit` gallery into a ComponentsPreview review app while preserving the manifest → generated registry → gallery → gate relationship and the existing `/kit` contract.
- Add one shared manifest schema for kit sources and preview-only sources; preview-only entries live outside `web/src/ui/kit` and cannot be imported by production screens.
- Register primitive and composite components with supported variants/states and expose real rendered scenarios, including explicit unsupported-state results.
- Add preview-local theme controls, fixed-viewport narrow/wide container scenarios, and machine-readable scenario evidence.
- Add opt-in `?mode=canvas`: one pannable/zoomable View surface containing every canonical id exactly once as a live default card or explicitly classified BLOCKED/UNCOVERED/read-only card, grouped by existing kit groups. Source inspection on 2026-12-17 finds 53 kit entries + 3 preview entries (`ContainerProof`, `ListPreview`, `ShellPreview`) = 56; implementation/capture derives counts and ids dynamically, not from runtime exports/helpers/types. The canvas is app chrome, not an inventory entry.
- Preserve current default single-item review and historical independent `?mode=kit` gallery. Single-item and canvas share the real entry-scenario renderer, verified by structural/import gate; reuse kit card/demo patterns and the provider-safe InputGroup wrapper, whose compound children stay nested under their provider. Use generated-registry controls, not bitmap/drawing Canvas.
- Provide pointer-anchored Ctrl/Meta-wheel and pinch zoom, two-axis wheel and mouse/touch pan, kit +/-/Fit/Reset, keyboard navigation, and search/jump at readable zoom without stealing child-control input. A fit-all default overview does not claim coverage of every variant/state.
- Bind new canvas screenshots and camera/bounds/transform/hit-testing/focus/mobile/theme measurements to a new packaged build under `evidence/preview/canvas/<run-id>/`; preserve root `evidence/preview/report.json` and assets as immutable history. Use layered functional/host/semantic gates; never require false global `UNCOVERED=0` while NSH semantic markers remain blocked. Archive requires independent gates passing or explicit blocker disposition and Owner checkpoint.
- After the ComponentsPreview checkpoint, add a reusable preview-only Shell/MultiLayers composition informed by the pinned, read-only `openspecui` reference at commit `7f841158`.
- Give Shell layers, primary subject, focus, scroll ownership, actions, and state shared TypeScript marker constants/model metadata. Applying DOM classes, NSH transport, and marker collector acceptance alone are BLOCKED/UNCOVERED until packaged upstream NSH proves `class`/`classList`; no Keel-side substitute is permitted.
- Shell behavior slices (desktop/mobile composition, open/back/close, focus return, scroll ownership, overlays and primary states) may proceed independently with non-marker evidence. Keep semantic marker assertions UNCOVERED and marker gate BLOCKED until upstream packaged-runtime proof; see design, Shell spec and tasks for the split. This dependency does not prohibit behavior implementation, testing, or a non-marker behavior checkpoint.
- Produce current-build screenshots, measurements, and generated HTML evidence for review and future Wireframe IR/Experience Lint work.

## Capabilities

### New Capabilities

- `components-preview`: A real generated-registry-backed preview app for kit and explicitly isolated preview entries, variants, states, themes, container widths, and evidence.
- `shell-multilayers-preview`: A preview-only Shell with responsive MultiLayers behavior, focus/scroll/overlay contracts, and semantic geometry markers.

### Modified Capabilities

- None. The existing `ui-kit` `/kit` contract is unchanged; ComponentsPreview is an additive capability with its own standalone host and evidence matrix.

## Impact

- Keel `web/kit/{KitGallery.tsx,kit-manifest.tsx,gen-registry.mjs,kit-registry.generated.tsx,nsh.json}` and related preview tests/evidence scripts.
- New preview-only modules under `web/kit/preview/`; these are not public production kit exports and must not be imported by `web/src/**` or `web/App.tsx`.
- Existing kit gates (`scripts/kit-gate.sh`, `kit-imports.mjs`, `kit-size-lint.mjs`, `kit-icon-lint.mjs`, `ui-alignment.mjs`), new preview-specific import-graph/size/icon/alignment/marker/z-index gates, and change-scoped evidence.
- No backend, API, database, production route, or production Shell migration is part of this change; the only production screen edit is the 390 state sub-chip touch-floor minimum in `web/src/screens/board/queue.tsx` recorded in the scope correction below.
- `/Users/admin/Development/GitHub/jixoai/openspecui` is read-only reference material pinned to `7f841158`; no code, tests, assets, branding, or business entities are copied.
- Historical implementation baseline is `origin/main` SHA `27448863`; the existing dirty task worktree is preserved. Canvas phase-1 authorization is documentation only: synchronize all five authorized change documents, including `specs/shell-multilayers-preview/spec.md`, validate both repositories and independently review before product implementation/build/browser work. Freeze-commit tasks remain pending explicit user authorization; no commit is authorized by this plan.
- Canvas implementation itself is limited to preview host/modules, shared kit-only preview renderer seams, and new capture scripts; no NSH changes. Default overlays are closed; storage-affecting layout demos use controlled/read-only APIs and disclose any isolation limitation.
- Scope correction (2026-12-17 review): this branch intentionally carries 12 production files — 11 shared kit/theme files (`web/src/ui/kit/**`, `web/theme.json`) for the Owner's 4px spacing/color alignment, controlled-open pass-through, and preview-only opt-out flags (`persist`, `viewportWidthPx`, `autoCollapse`), plus one accessibility touch-floor adaptation in `web/src/screens/board/queue.tsx` (explicit `touchTargetStyle` 44×44 minimum on the 390 state sub-chips, because the `sm 6→4` padding alone can measure 42px under Linux font metrics). The five overlay-spacing files (dialog, popover, context-menu, dropdown-menu, tooltip) are split out to a separate change/PR that will carry real open-state evidence; they are not in this branch. The 4px ladder maps the old 2/3/6px steps to 4px (`xxs 2→4`, `dense 3→4`, `sm 6→4`), keeping compact layouts (session rows, board header/task cards) within their geometry gates. Production routes, storage keys, interaction behavior and opt-in call-site defaults are unchanged. This scope requires the production before/after regression capture and per-file audit under `evidence/preview/canvas/<run-id>/production-regression.*`. Preview modules remain prohibited from the production import graph/bundle.
