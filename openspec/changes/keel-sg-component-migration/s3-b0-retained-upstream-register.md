# S3 B0.7/B0.8 — retained/waiting + upstream release register

Confirmed against source on **2026-12-20** via `git ls-remote --tags` and
`gh release list -R jixoai/nsh-solid-glass` (proxy env unset), plus the pinned
submodule source. The B0 register was written on `sg-v1.8.1`; the separate
`sg-v1.10.1` pin bump (PR `feat/sg-v1.10.0-bump`) moved the pin and updated
the current-state facts below. No migrations, no upstream actions. Historical
B0-check facts remain marked as historical.

## 1. Version facts (time-stamped, not timeless)

| Fact | Value | Verified how |
|---|---|---|
| **Pinned in this repo** (`third_party/nsh-solid-glass`) | **`sg-v1.10.1`** — annotated tag `a2c4f8e80418768fa76cd0f2387fb857e20a3c8e` → commit `825d6e928934f9496af0bc0b786034c8a40939cf` (pinned by PR `feat/sg-v1.10.0-bump`; B0 had pinned `sg-v1.8.1`, annotated tag `5ff83383…` → `312ad02…`) | `git submodule status`, `git ls-remote --tags`, `gh release view sg-v1.10.1` |
| **Latest released upstream** | **`sg-v1.10.1`** — GitHub release published `2026-12-20T20:32:55Z` with 3 assets (`nsh-solid-glass-web.zip`, `nsh-solid-glass-macos-arm64.zip`, `SHA256SUMS.txt`) | `git ls-remote --tags`, `gh release list`, `gh release view sg-v1.10.1` |
| Between them | `sg-v1.10.0` — annotated tag `c22f7d11…` → commit `5b017d8d…` (Batch 2 editors/layout/nav + review follow-ups, published 2026-12-20T16:26:42Z); `sg-v1.9.0` — annotated tag `fb2e2dad…` → commit `f5f47d0c…` (Windows 11 Mica window-backdrop for NativeShell; tag-only, no GitHub release object at B0; v1.10.0/v1.10.1 notes record v1.9.0 PRs #93–#95). `sg-v1.10.1` is a patch on v1.10.0 | `git ls-remote --tags`, `gh release view sg-v1.10.0`, `gh api .../releases/tags/sg-v1.10.1` body |
| Prior releases | `sg-v1.8.0` `857d4e4c…` → `3d9a8ee0`; `sg-v1.7.2` `77eeaa85…` → `90f42330`; `sg-v1.7.1` `8c968d9e…` → `d1f16455`; `sg-v1.7.0` `54a343db…` → `66ab9724` | `git ls-remote --tags` |

**Historical B0 check (2026-12-20):** `sg-v1.8.1` was then the *pinned*
version on `main` `82616bbc` while `sg-v1.10.0` was the latest released
version; a separate dependency-bump PR moved the pin (first to `sg-v1.10.0`,
then retargeted to the patch release **`sg-v1.10.1`** `825d6e92…`). **Now:**
the pin is `sg-v1.10.1`, which is both the pinned and latest released version;
`sg-v1.8.1`/`sg-v1.10.0` are historical. Any batch PR records the pin it
captured on.

### What `sg-v1.10.1` is (v1.10.0 additive/typing patch + v1.10.1 contrast/platform patch; release notes + source diff vs `sg-v1.8.1`)

- **Batch 2 editors:** `Editor`, `RichEditor`, `TextView` (`kit/editors.tsx`)
  and their types.
- **Batch 2 layout/navigation:** `SplitView`, `DockArea`, **`NavStack`,
  `NavPage`, `createNavStack`** (`kit/layout.tsx`), `TitleBar` (with
  `nativeGlass`), plus `Accordion` parts (`AccordionHeader`, `AccordionItem`,
  `AccordionTrigger`, `AccordionPanel`) and `Menu` (`kit/overlays.tsx`).
- **Review follow-ups:** `Input`/`Textarea` prop typing fixes (`InputProps`
  omits `multiline`/`onContentSizeChange`; `TextareaProps` omits `onSubmit`;
  remaining nsh/base Input host props forwarded via `split()`; caller
  `accessibilityState` preserved under `invalid: true`; `class`/`classList`
  bound on the frame), `DataTable` sort chevron opacity fix.
- **v1.10.1 patch — contrast follow-ups (#69, PR #97):** `Link` hover/active
  opacity 0.72/0.55 → 0.94/0.92; selected/checked class accents moved to the
  shared `glass-state` pane + foreground ink (Collections Pagination/Tree,
  Calendar/DatePicker month/year/day cells, etc.); focus edges use
  `focus-line` (calendar day/month focus, OTP cell ring, DataTable selection
  outline, Tree/DockArea focus-visible); `RichEditor` task checkbox and
  `TextView` checked task marker use `primary` + `primary-foreground`;
  `DataTable` moveIndicator + `Editor` dropCursor/definitionLink/table marks
  use `toneInk("brand")`; contrast gate adds probes/self-tests (42).
- **v1.10.1 patch — platform/layout follow-ups (#14, #75, PR #96):**
  `AppShell` optional `defaultCollapsed`/`onCollapsedChange` (pinned rail
  toggle only; `NativeShell` already had `defaultCollapsed` and still has **no**
  `onCollapsedChange`); Layout **demo** narrow threshold
  `LAYOUT_NARROW_BREAKPOINT = 840` (demo page only; library shell thresholds
  remain NativeShell 760 / AppShell `RAIL_COMPACT_BREAKPOINT` 960 /
  `RAIL_DRAWER_BREAKPOINT` 600); AppShell drawer and NativeShell drawer/More
  sheet widen/pad by side safe-area insets; `sidebarBlurMode` now also drives
  the AppShell dock ramp (`sg-shell-dock-ramp`) and NativeShell phone ramp
  (`native-mobile-ramp`), default still `nativeMode()`; Android facts Android
  8+ / blur API 31; INTEGRATION.md states NSH-only boundary.
- **Runtime/theme pins unchanged:** nsh `0.10.1`; theme stock unchanged;
  additive/patch, no breaking public API change (per release notes). Upstream
  counts: 257 components / 32 modules / 122 Preview entries / 333 tests / 46
  files (v1.10.0 had 326/45).
- None of B1–B4's 32 components outside `nav-stack` are renamed/superseded by
  v1.10.0/v1.10.1; `Menu`/Accordion parts are new upstream primitives for
  future work, not part of the B4 set.

## 2. Retained / waiting register

### On the pinned `sg-v1.10.1` (what B1–B4 must treat as retained today)

| Component | Keel interface | Pinned sg-v1.10.1 status | Decision |
|---|---|---|---|
| `input-group` | form frame `size`/`height`/`invalid`/`disabled`, `InputGroupInput/Textarea/Addon/Text/Button` | Only **AI composer** `InputGroup` in `kit/ai.tsx` (composer padding/gap, input lacks `defaultValue`/`invalid`/`size`, has `disabled`; button requires `icon`+`label`) | **Retained** (B2.10 evaluation only, no implementation change; `password-input` blocked on it) |
| `item` | `ItemGroup/Item/ItemMedia/ItemContent/ItemTitle/ItemDescription/ItemActions/ItemHeader/ItemFooter/ItemSeparator` | No matching export (checked `src/sg/index.ts` and `kit/base.tsx`) | **Retained**; upstream candidate P1 (highest reuse) |
| `listbox` | keyboard listbox/selection (`value/multiple/readOnly/typeahead/Shift/Cmd+A`) | No matching export | **Retained**; upstream candidate P1 |
| `password-input` | masked `InputGroup` + eye toggle | No direct component (only masked `Input` + trailing slot) | **Retained**; upstream candidate P1, blocked by InputGroup decision |
| `status` | quiet dot + label with tones | No matching export (except demo `ui.Dot` atom) | **Retained**; upstream candidate P1 |

**`nav-stack` is no longer retained after the `sg-v1.10.1` pin bump:** the
pinned surface now exports `NavStack`/`NavPage`/`createNavStack`
(`kit/layout.tsx`, `src/sg/index.ts:146`), not `PageHeader`. There are
**5 retained** modules today; `nav-stack` is an ordinary `migrating` module (a
migration candidate, still frozen and NOT migrated by B1–B4).

### Waiting / consume-later

| Component | Status | Decision |
|---|---|---|
| `toolbar` | **Published from `sg-v1.8.0` onward (pinned in `sg-v1.10.1`) and consumable** — `Toolbar`/`ToolbarGroup`/`ToolbarSeparator` + `MenuBar`/`MenuButton`/`Submenu` (`kit/toolbar.tsx`). No duplicate local family | **Wait/consume-later** (registered `waiting`): B4 migrates only `toolbar.tsx`'s bounded overflow-menu DropdownMenu dependency; a Toolbar-family migration follows the pin, not B4. Keel drafts no duplicate Toolbar family; only a priority/folding/overflow extension may be proposed if the released family lacks it |
| any other family under active upstream work | none at B0 check | move to waiting register with “等上游版本/标签后再接，不 pin 未发布 commit” |

No S3 component is `waiting` for an unreleased tag. B0 records the register and
the check; B1–B4 run the gate before starting/merging.

### `sg-v1.10.1` pin effect on the register (bump landed)

- **Historical (pin `sg-v1.8.1`, B0):** the 6 retained items stayed frozen and
  `nav-stack` was retained/frozen (`scripts/kit-disposition.mjs` kept it in
  `RETAINED`). No batch migrated any retained item.
- **After the pin bump to `sg-v1.10.1` (current; v1.10.0 already carried
  these exports):** the pinned surface gained
  `NavStack`/`NavPage`/`createNavStack`, so **`nav-stack` left the retained
  list** (`scripts/kit-disposition.mjs` removed its `RETAINED` entry; it
  is now `migrating`, a migration candidate — NOT migrated by this bump or by
  B1–B4). `NavStack`/`NavPage` can become a thin adapter/direct re-export over
  sg's exports (native routes/state/header props preserved per
  `kit/layout.tsx`), while **`PageHeader`** (Keel's desktop/web page header
  wrapper) has no sg export and stays a Keel no-paint layout wrapper or an
  explicit residual. That migration is a follow-up, not part of the bump PR.
- **Retained on the pinned `sg-v1.10.1`:** `input-group`, `item`, `listbox`,
  `password-input`, `status` — **5 retained** (checked against `sg-v1.10.1`
  `src/sg/index.ts` + `kit/ai.tsx` + `kit/layout.tsx`: no `ItemGroup`,
  `Listbox`, `Status`, `PasswordInput`; `InputGroup` remains the AI composer
  family only). No claim that any of the 5 is covered.

## 3. Ready-to-send `#NSH-Solid-Glass` briefing (updated facts)

> 我们是 Keel（jixoai/keel），S1 已完成 Button/IconButton/Badge 原样消费，S2
> 已确认 NativeShell/AppShell 路线（S2-A 已合并；当前 pin `sg-v1.10.1`）。
> 现在准备 S3 组件迁移（B0 前置已落地），想确认剩余通用组件的去向：
>
> 1) 通用组件：`InputGroup`（单行表单 frame，区别于现有 AI InputGroup，
>    请不要破坏 composer 消费者）、`Item` 家族、`Listbox`、`Status`（dot+label）、
>    `PasswordInput`（masked + reveal）是否在后续计划里？
> 2) 已 pin **`sg-v1.10.1`**（annotated tag `a2c4f8e8…` → commit `825d6e92…`，
>    release 已发布，2026-12-20，v1.10.0 的补丁）：含 v1.10.0 的
>    `NavStack`/`NavPage`/`createNavStack`、`Editor`/`RichEditor`/`TextView`、
>    `SplitView`/`DockArea`/`TitleBar`、Accordion parts、`Menu`、
>    `Input`/`Textarea` host-prop 修复，以及 v1.10.1 的对比度/平台布局修补。
>    `nav-stack` 已从 retained 清单移出、后续按 sg `NavStack`/`NavPage` 迁移。想确认：
>    `PageHeader`（desktop/web 页头 wrapper）是否有上游计划，还是由 Keel 保留无绘制布局
>    wrapper？
> 3) `Toolbar` 家族（v1.8.0 起已发布，v1.10.1 已 pin）我们只做消费，不再另提重复草案；
>    想确认是否有 priority/folding/overflow 扩展计划。
> 4) 我们在 S3 里用到 sg `DropdownMenu` 的自定义 heading；上游 `Menu`（v1.10.0）
>    是否有分组标题（`MenuSectionHeading`）计划？
> 5) Keel 侧原则不变：等上游版本/标签后再接，不 pin 未发布 commit；不在 Keel
>    本地重画样式；32 个 sg 已有组件只做消费迁移，不麻烦上游开 PR。
>
> 每个项的 Keel 真实用法、最小契约、测试与验收见
> `openspec/changes/keel-sg-component-migration/design.md` §9（快照为 v1.7.0
> 规划时点；当前 pin 与保留清单以同目录 `s3-b0-retained-upstream-register.md`
> 为准）。

## 4. Per-batch upstream wait gate (B0 establishes; every batch runs it)

Before starting and before merging each B1–B4 PR:

1. `env -u http_proxy -u https_proxy -u all_proxy -u HTTP_PROXY -u HTTPS_PROXY -u ALL_PROXY git ls-remote --tags https://github.com/jixoai/nsh-solid-glass.git`
2. `env -u http_proxy -u https_proxy -u all_proxy -u HTTP_PROXY -u HTTPS_PROXY -u ALL_PROXY gh release list -R jixoai/nsh-solid-glass --limit 10`
3. Ask `#NSH-Solid-Glass` whether any batch component family (or one of the
   remaining retained items) is under active upstream development.
4. If a family is active upstream: move it to the waiting register, do not
   migrate it against the current pin, do not duplicate upstream work, and do
   not pin an unreleased commit; the waiting task wording is
   “等上游版本/标签后再接，不 pin 未发布 commit”. The rest of the batch may
   proceed.
5. After a tagged release: a separate dependency-bump PR updates the pin (with
   NOTICE/`SG_VERSION`/gates/theme equivalence), then the waiting batch
   consumes it. **B0 does not bump the pin and opens no upstream issue/PR or
   session message.**

Commands used for this register (results in §1):

```bash
env -u http_proxy -u https_proxy -u all_proxy -u HTTP_PROXY -u HTTPS_PROXY -u ALL_PROXY \
  git ls-remote --tags https://github.com/jixoai/nsh-solid-glass.git
env -u http_proxy -u https_proxy -u all_proxy -u HTTP_PROXY -u HTTPS_PROXY -u ALL_PROXY \
  gh release list -R jixoai/nsh-solid-glass --limit 10
env -u http_proxy -u https_proxy -u all_proxy -u HTTP_PROXY -u HTTPS_PROXY -u ALL_PROXY \
  gh api repos/jixoai/nsh-solid-glass/releases/tags/sg-v1.10.1
```

## 5. No upstream action in B0

This B0 PR changes no `third_party/nsh-solid-glass` gitlink, opens no
upstream issue/PR, sends no session message, and edits no Keel issue. Owner
confirmation is required before any §3 briefing is sent.
