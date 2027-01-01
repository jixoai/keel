# Design: keel-native-header-actions

## 根因链（实测）

```
NativeShell.toolbarBarStyle()
  height: barHeight()
    → windowBarHeight(platform.desktop, titleBar().height, insets().top)
      → titleBar()  ← nsh/desktop 响应式 memo
TitleBar (nsh/base, Rust component host)
  style={toolbarBarStyle()}  ← reactive style
    → nsh-core 0.10.1 intercept Op::SetStyle for host
      (crates/nsh-core/src/core/components.rs:2702 `if self.is_host(id)`)
      → inline_style() rebuilt from inst.root.attrs only (inst.bound ignored)
    → nested Rust-component buttons lose press / click
```

对照（`nsh test --target macos`，ScratchShell 复制 `sg/native-shell.tsx`）：

| 变体 | `meta-kit` press |
|---|---|
| `toolbarBarStyle` `height: 44`（字面量） | 触发 |
| `toolbarBarStyle` `height: barHeight()` / `44 + titleBar().height` | **不触发**（bisect 会话实测；探针日志未入库） |
| `toolbarBarStyle` `height: 44 + insets().top`（无 `titleBar()`） | 触发 |
| `windowBarHeight(platform.desktop, 0, 0)`（静态参数） | 触发 |
| `barFrame` 用普通 `View`（含 `desktop={{ windowDrag: true }}`） | 触发 |
| `windowDrag: false` 包住 `headerMeta` | **不修复** |
| 去掉 compact Popover / 手机 More Sheet 的 `headerMeta` 引用 | **不修复** |
| 独立 JS shell `TitleBar` style 读 `titleBar().height` | 触发（需要 NativeShell 组合） |

## 修复选项与选择（Owner as-is）

1. **sg 侧（推荐）**：`barHeight()` 在 shell body 里一次性快照，`toolbarBarStyle`
   不再响应式读 `titleBar()`；或把 `barHeight` 移出 style 函数 / 改为静态。
   本 change 已实测该改动使 `native-header.test.tsx` 1/1 通过（`evidence/after-snapshot-workaround-native-header.txt`）。
2. **nsh 侧**：修 Rust 组件 host 的 reactive style 更新不要丢失嵌套 Rust 组件按钮
   的 press；`3adf71b3e`（#6877，0.11.0）同路径，但 bisect 会话里 nightly `58f2f64` 仍复现（探针日志未入库）。
3. **Keel 侧（不做）**：任何本地覆盖（patch sg、样式 hack、`windowDrag:false`）都
   违反 Owner as-is 规则；且实测无效。

## 上游追踪

- jixoai/nsh-solid-glass#141
- longbridge/nsh#7518

上游修复后：Keel 以 sg 新 tag（或 nsh 新版本）pin-bump PR，把
`native-header.test.tsx` 转绿后关闭 #603。

## 交付边界

- 新增 `web/src/screens/native-header.test.tsx`（target-gated，TUI/headless skip）。
- 新增 change 文档与 `evidence/`（before 红、snapshot workaround 绿、TUI skip、
  六张面板截图）。
- 不改 `third_party/nsh-solid-glass` / `web/nsh.json` / `web/nsh.lock` / 产品代码。

## 上游修复与当前 pin（2026-12-23 更新；2026-12-24 current pin sg-v2.4.2；2026-12-25 current pin sg-v2.9.1；2026-12-26 current pin sg-v2.9.3；2026-12-26 later current pin sg-v2.9.5；2026-12-26 later current pin sg-v2.9.6；2026-12-26 later current pin sg-v2.9.7；2026-12-26 later current pin sg-v2.9.8；2026-12-26 later current pin sg-v2.9.9；2026-12-26 latest current pin sg-v2.9.10；2026-12-26 later current pin sg-v2.9.11；2026-12-27 current pin sg-v2.9.12；2026-12-28 current pin sg-v2.9.13；2026-12-29 current pin sg-v2.10.0；2026-12-30 current pin sg-v2.12.0；2026-12-31 current pin sg-v2.13.1；2027-01-01 current pin sg-v2.14.1）

- 上游修复已随 **`sg-v2.3.0`**（annotated tag `053c2298…` → commit `eaa9a674…`，
  2026-12-23T13:29:33Z 发布；issue #141 / PR #144：三个 shell 与 kit `TitleBar` 在
  mount 时一次性快照原生标题栏高度 `barHeightInitial`）与运行时 **nsh 0.11.0**
  （`02c8f4f`）交付；当前 pin 为 **`sg-v2.14.1`**（`443d92c46…`，annotated
  tag 对象 `6edba2a9…`，2027-01-01T11:23:03Z 发布；patch on `sg-v2.14.0`，
  12 commits / 54 files +1859/−419：PR #217 NativeShell 顶栏品牌进主工具栏
  （所有模式：侧栏 `TitleBar` pane 只留折叠按钮 + `sidebarHeader` 槽位；
  `native-sidebar-brand` 移除；`nativeToolbarBrandShown` 恒 true）、Windows
  侧栏顶带去 macOS inset（`native-sidebar-header` padding 8，不读
  `titleBar().left`）、capsule 内按钮统一 pill 圆角 996；PR #216
  `previewVariantState` + 可选 `syncStateToVariant`（默认 false）；
  `SG_VERSION` `"2.14.0"` → `"2.14.1"`；1098 tests / 82 files；contract gate
  985 self-checks；contrast gate 97；i18n 4001 keys；281 components / 39
  modules；Keel 产品 NativeShell 保持 `brandMode="logo"`（Owner 2027-01-01：
  顶栏仅 LOGO），`ComponentsPreview` 传 `syncStateToVariant`，#760 header
  证据待重采；Keel 自身 nsh pin 不动）；前一个 pin 为 **`sg-v2.14.0`**
  （`b28e1663…`，additive minor on `sg-v2.13.2` + 35 commits / 118 files：
  PR #207 统一 shell header、PR #210 `edgeFade`、PR #211 Liquid Glass 调优、
  PR #208/#209 文档；`SG_VERSION` `"2.13.1"` → `"2.14.0"`；1070 tests / 81
  files；contract gate 950 self-checks）；前一个 pin 为 **`sg-v2.13.1`**（`989bed52…`，1 个 tag 在
  `sg-v2.13.0` 之后：`sg-v2.13.1` — PR #197 消费者 test-practice 门
  （`scripts/check-test-practice.mjs` + `--self-test` 31 checks + `--root`
  消费者模式跳过 pinned sg 副本；one app per test；上游 suite 重构到 1001
  tests / 79 files）— patch；`src/sg/**` 产品代码仅 `version.ts` + 测试文件
  变更，`SG_VERSION` `"2.13.0"` → `"2.13.1"`；累计 delta
  `sg-v2.12.0..sg-v2.13.1` 17 commits / 65 files +3296/−558；1001 tests / 79
  files；`src/sg/index.ts` diff 为空；contract gate 804 self-checks；140
  Preview entries / 280 components / 39 modules；state matrix 61/99/160；
  theme/ 与 `scripts/lint-solid-glass.mjs` diff 为空）；它在 `sg-v2.12.0` 之上
  含 PR #199 Windows 一级导航改回左侧栏（移除 `native-nav-strip`，`ShellMode`
  去掉 `"horizontal"`，`nativeToolbarBrandShown` 联合类型 5→4，jixoai/keel#746
  / sg#198）与 PR #195 NavPage 官方 back 契约 + shell `BackHandler` 条件注册
  （sg#194）；Keel 侧无调用点变更（不消费收窄后的联合类型、不渲染
  `native-nav-strip`、无 shell `onBack`、无产品 `NavPage`），新增 headless
  `web-extras` 测试 `web/src/screens/windows-nav.tui.test.tsx` 证明 Windows →
  左侧栏（`--target tui` 下诚实 skip）；消费者 test-practice 门 `--root .`
  修复其 25 个初报问题后干净并接入 CI `gates`；前一个 pin：**`sg-v2.13.0`**
  （`379cf1c6…`，PR #199 + PR #195，6 commits / 38 files +1179/−302；735 tests
  / 79 files）；前一个 pin：**`sg-v2.12.0`**
  （`fd32d9d7…`，1 个 tag 在 `sg-v2.11.0` 之后：`sg-v2.12.0` — PR #191 PreviewPanel bay 有界滚动 + additive
  `layer?: DialogLayer` 容器层（`"window" | "container"`，默认不变；nsh 0.11.1
  无 scoped modal host）与 PR #192 `ChartStatCard`（第 39 个 module）；`SG_VERSION`
  `"2.11.0"` → `"2.12.0"`，delta 9 commits / 47 files +3166/−214；731 tests / 78
  files；contract gate 782 self-checks；140 Preview entries / 280 components / 39
  modules；state matrix 61/99/160；theme/ 与 `scripts/lint-solid-glass.mjs` diff
  为空）；前一个 pin：**`sg-v2.11.0`**（`84603cc7…`，1 个 tag 在
  `sg-v2.10.0` 之后：`sg-v2.11.0` — `Collapsible` framed/bare faces（PR #186，
  jixoai/keel#713 Q7）：可选 `variant?: "framed" | "bare"`（默认 `framed`：单
  `panel()` 卡面 + row inset 6pt、concentric `concentric(R.card, 6)` = 8、icon tile 7；
  `bare`：无根 panel/padding/ring、row `R.control` = 11，用于嵌入调用方
  `Card`/dialog；props/a11y/内容挂载/motion 不变）；`SG_VERSION` `"2.10.0"` →
  `"2.11.0"`；`src/sg/index.ts` diff 为空（无新导出，`CollapsibleVariant` 经既有
  `export * from "./kit/navigation"` 导出）；delta 11 commits / 53 files +884/−154；
  717 tests / 77 files；contract gate 724 self-checks（rule (y)）；theme/ 与
  `scripts/lint-solid-glass.mjs` diff 为空；Keel 侧 4 处 Card 内 settings 调用点改
  `variant="bare"`、ModelMetadataDialog 保留 `framed`；前一个 pin：
  **`sg-v2.10.0`**（`33a7d74c…`，1 个 tag 在
  `sg-v2.9.13` 之后：`sg-v2.10.0` — progressive-blur regression fix（移除注入的 band-
  base Views + 破坏性移除 `rampBaseStyle`；host grounding 走内部
  `src/sg/ground.tsx`）、SmallWindow floating-canvas material + whole-surface
  `windowDrag`、Android always blur-less（nsh 0.11.1，longbridge/nsh#8715）+
  opaque 非原生 drawer/overlay fallback + 三个 shell 的新增 `onBack`、demo GitHub
  link + 新增 `IconName` `github`；4 个 PR #181/#180/#179/#178 + #177
  docs；`SG_VERSION` `"2.9.13"` → `"2.10.0"`；`src/sg/index.ts` diff
  为空（无新导出）；delta 22 commits / 113 files +3563/−993；715 tests / 77
  files；contract gate 705 self-checks；theme/ 与 `scripts/lint-solid-
  glass.mjs` diff 为空；Keel 对移除/变化符号无产品调用点；前一个 pin：
  `sg-v2.9.13`（`9de0132c…`，1 个 tag 在
  `sg-v2.9.12` 之后：`sg-v2.9.13` — SearchField accessible-name fallback for
  empty label/placeholder（PR #174），patch — `src/sg/kit/consumer.tsx`
  （+6/−2）用新的 `fieldLabel()` helper（`props.accessibilityLabel?.trim() ||
  props.placeholder?.trim() || "Search"`）计算 `SearchField` 的 accessible
  name：空串或纯空白的 `accessibilityLabel`/`placeholder` 视为缺失并回退到
  `"Search"`，不再产生空 accessible name；无新 prop、无公共 API/theme/motion/
  runtime 变化；`SG_VERSION` `"2.9.12"` → `"2.9.13"`；`src/sg/index.ts` diff
  为空（无新导出）；delta 5 commits / 23 files +138/−56；上游归档 OpenSpec
  `2026-12-28-fix-sg-search-label-fallback`；contract gate rule (v) probe
  收紧为要求 `fieldLabel()` + trim 链并加 `??` 链负例（640 self-checks）；新增
  SearchField fixture `search-empty-placeholder` / `search-blank-placeholder`
  与 `src/sg/kit/search-field.test.tsx` +5/0（套件仍 715 tests / 77 files ·
  139 Preview entries / 279 components / 38 modules · state matrix
  60/98/158 · ai-parity 114 · contrast gate 85 · theme/ 与
  `scripts/lint-solid-glass.mjs` diff 为空；sg 树仍要求 nsh 0.11.1+，Keel
  自身 nsh pin 不变；`SearchField` 在 Keel 产品代码中无调用点，故
  Keel 无 product 源码/测试变化），其前为
  **`sg-v2.9.12`**（`b3fcc6c1…`，1 个 tag 在
  `sg-v2.9.11` 之后：`sg-v2.9.12` — SearchField + progressive-blur ramps
  （band masks / scroll-driven reveal / opaque bases），patch — 新增公共
  consumer 组件 `SearchField`（`src/sg/kit/consumer.tsx`，barrel 导出
  `SearchField` + `SearchFieldProps` + `SearchFieldLabels`：kit `Input` +
  前置 search mark、`role="search"`（可 opt-out 为 `textbox`）、非空时 clear
  `IconButton`（Escape 清空并恢复焦点）、`loading` 时 `Spinner` +
  `accessibilityState.busy`、`onSubmit`、受控/非受控、sm/md）与新增纯函数导出
  `rampMounted` / `rampProgress` / `rampBaseStyle`（progressive-blur.tsx 经
  既有 `export * from "./progressive-blur"` 再导出）；progressive-blur 重做：
  `buildRows` 改为 MagicUI 四停 band mask（末层 `transparent (N-1)/N%, black
  100%`），`ProgressiveBlur` 新增可选 `reveal?: () => number` + `dir?`（translate
  滑入滑出由滚动进度驱动，root opacity 保持 1），宿主 `shell-core.tsx`
  （`SidebarBlurBase`）、`layout.tsx`、`native-shell.tsx`、`unified-shell.tsx`、
  `preview/panel.tsx` 适配新 ramp API 并在 in-app token-fill + blur 路径加
  不透明 ramp base（floating/Mica/native/无 blur fallback 跳过），修复 Owner
  报告的 dark-mode ramp white haze；`SG_VERSION` `"2.9.11"` → `"2.9.12"`；
  delta 11 commits / 68 files +2197/−284；计数 715 tests / 77 files · 139
  Preview entries / 279 components / 38 modules · state matrix 60/98/158 ·
  contract gate 640（rule (v) SearchField 598；rule (w) ramps 640）· ai-parity
  114 · theme/ 与 `scripts/lint-solid-glass.mjs` diff 为空；sg 树仍要求 nsh
  0.11.1+，Keel 自身 nsh pin 不变；Keel 无新调用点/product 源码变化，既有
  `NativeShell`/`AppShell`/`UnifiedShell`/`ProgressiveBlur` 调用点由 pinned shell
  源码自带 ramp 重做），其前为
  **`sg-v2.9.11`**（`62da1213…`，1 个 tag 在
  `sg-v2.9.10` 之后：`sg-v2.9.11` — nsh 0.11.1 runtime pin bump
  （docs/CI/chips-only），patch — 无生产代码、无公共 API、无 theme/motion
  变更、无测试计数变化；sg 树自身的 runtime pin 移到 nsh 0.11.1（`9b9260c`），
  只动 CI、README×12、AGENTS、INTEGRATION、runtime chips、locales、research
  笔记与 `src/sg/**` 注释；`SG_VERSION` `"2.9.10"` → `"2.9.11"` 为唯一
  runtime 可见导出变化；`src/sg/index.ts` diff 为空；无新导出；delta 5
  commits / 51 files +295/−133；归档上游 OpenSpec
  `2026-12-27-nsh-0111-runtime-pin`；计数 701 tests / 76 files 不变，contract
  gate 586 不变，ai-parity 114 不变，contrast gate 85 不变，theme/lint diff
  为空；Keel 无调用点变化，Keel 自身 nsh pin 不变），其前为
  **`sg-v2.9.10`**（`f4893915…`，1 个 tag 在 `sg-v2.9.9` 之后：`sg-v2.9.10`
  BubbleReactions in-flow pill row + Sheet on the native Dialog layer（两项
  Owner 报告修复，#167/#657，release patch — 无 breaking change、`SheetProps`
  不变；新命名导出 `sheetWindowInset` 于 `src/sg/window.ts` +29，经
  `src/sg/index.ts` 既有 `export * from "./window"` 再导出；`SG_VERSION`
  `"2.9.9"` → `"2.9.10"`；Sheet 渲染在 `nsh/base` `Dialog`（原生层）并对顶边
  面板（fullscreen/top/left/right）加桌面标题栏 band inset `max(44,
  titleBar().height)` + safe top，bottom 面板无；BubbleReactions 改为 in-flow
  flat glass pill row（无绝对定位覆盖），`BubbleContent` 对齐默认继承
  `Bubble`（`BubbleAlignContext`）；delta 8 commits / 39 files +1519/−181；
  计数 701 tests / 76 files，contract gate 586，ai-parity 114，contrast gate
  85 不变），其前为 **`sg-v2.9.9`**（`b12d4e02…`，1 个 tag 在 `sg-v2.9.8` 之后：`sg-v2.9.9`
  NativeShell Windows-strip and phone-bottom-bar intent tests（test/docs-only
  patch — 无生产代码、无公共 API、无新 barrel 导出、无 theme/motion/runtime
  变更；`SG_VERSION` `"2.9.8"` → `"2.9.9"` 为唯一 runtime 可见导出变化；
  `src/sg/intent.test.tsx` +109/−4 新增 3 个 live headless `onItemIntent`
  测试；计数 685 → 688 tests / 75 files，contract gate 539 不变，contrast gate
  85 不变；当时不含 #167 Sheet/drawer 修复，已由 sg-v2.9.10 落地）），其前为
  **`sg-v2.9.8`**（`05583e6f…`，1 个 tag 在 `sg-v2.9.7` 之后：`sg-v2.9.8`
  lazy page/specimen loading, preload-on-intent and Solid Glass boot
  spinner（additive minor — 新可选 props `onItemIntent` 于
  `AppShell`/`NativeShell`/`UnifiedShell`、`onEntryIntent` 于
  `PreviewPanel`、`onMouseEnter`/`onFocusIn`/`testID` 于 `Btn`；demo 懒加载
  page/specimen + web bundle 拆分；Solid Glass web boot spinner；contract
  gate rule (s) adds 6 probes + 6 self-test cases for `onEntryIntent` (45
  negatives + 2 positives; 533 → 539 self-checks)；catalog 138 Preview
  entries / 278 components / 38 modules；685 tests / 75 files；version
  metadata 2.9.7→2.9.8，无新 barrel
  导出，无 breaking API，theme/lint/nsh 不变），再前为
  **`sg-v2.9.7`**（`94b693a3…`，1 个 tag 在 `sg-v2.9.6` 之后：`sg-v2.9.7`
  public PreviewPanel over host-owned private
  catalog（additive minor — 新第 38 个公共模块 `src/sg/preview/` 导出
  `PreviewPanel` + catalog 帮助函数/类型：15 个新值导出、11 个新类型导出，
  demo 适配，contract gate rule (s) 533 self-checks；catalog 138 Preview
  entries / 278 components / 38 modules；669 tests / 72 files；version
  metadata 2.9.6→2.9.7，无 breaking API，theme/lint/nsh 不变），再前为
  **`sg-v2.9.6`**（`b5a73e6f…`，1 个 tag 在 `sg-v2.9.5` 之后：`sg-v2.9.6`
  consumer lint edges（lint/docs-only — `scripts/lint-solid-glass.mjs`
  `standard-select` 加固：跳过 type-only import/re-export，标记 namespace
  import/use 与 raw/named/aliased/multiline/wildcard re-export，ignore 注释
  仍整文件豁免，self-test 7 → 28 项 + 文档）；version metadata 2.9.5→2.9.6，
  仅 `src/sg/version.ts` 变动，无新 barrel 导出、无公共 API
  prop/theme/motion/runtime 变更），再前为 **`sg-v2.9.5`**
  （`0fcff310…`，2 个 tag 在 `sg-v2.9.3` 之后：`sg-v2.9.4` Segmented radio
  semantics（behaviour-only inside `Segmented`：`nsh/base` `RadioGroup`/
  `Radio`，`checked`，Left/Right/Space，无 Home/End；look/API 不变）与
  `sg-v2.9.5` recorded sg-v1.7.0 P3 test gaps closed（test/contract/docs-only
  + SpotlightCard 内层光 derived `-light` testID）；无新 barrel 导出、无公共
  API prop/theme/motion/runtime 变更），再前为 **`sg-v2.9.3`**（`4ae05404…`，
  2 个 patch tag 在 `sg-v2.9.1` 之后：`sg-v2.9.2` field/OTP cell contrast
  gate（script/docs-only）与 `sg-v2.9.3` Submenu keyboard verification
  （test/docs-only）），再前为 **`sg-v2.9.1`**（`0f81a895…`，7 个 tag 一并 bump from `sg-v2.4.2`：
  `sg-v2.4.3` preview state honesty round 2；`sg-v2.5.0` `GlassShortcutInput`；
  `sg-v2.6.0` `ModelSelector` slots/`renderOption`/controlled open；
  `sg-v2.7.0` `AIChatCommandView` + `aiChatCommandSlice`；`sg-v2.8.0`
  `MessageScroller` virtualized `List` body；`sg-v2.9.0` `DecisionCard`
  protocol（37th module `src/sg/kit/decision.tsx`）；`sg-v2.9.1`
  `ConfirmDialog`/`AlertDialog` initial focus on footer Cancel + optional
  `OverlayButton` `ref`）；`sg-v2.4.2` 含 IME/CJK composition gating；
  `sg-v2.4.1` 含 AI Chat View default attachment thumbnails；`sg-v2.4.0` 含 #141
  后续的 NativeShell/UnifiedShell lazy bar-frame 样式修复；theme sha 不变、
  nsh 0.11.0 不变、无 breaking API，见 `keel-sg-component-migration`
  §9.9.4/§9.9.5/§9.9.6/§9.9.7/§9.9.8/§9.9.9/§9.9.10/§9.9.11）。
  Keel 的 `chore/sg-v2.3.0-bump`（`Refs #603`，不 Closes）把 pin
  升到 `sg-v2.3.0` 并验证：`KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target
  macos src/screens/native-header.test.tsx` → `exit 0`，`1 passed, 0 failed`
  （测试行 13.2 s，日志 15.7 s）。#603 的上游阻塞在本 pin 已解除；issue 是否关闭
  由 MainAgent 记录。
- 快照方案的权衡（上游已采用）：mount 后系统标题栏 area/安全区变化（macOS 全屏、
  旋转）不再跟随 shell 自身高度；运行时 `TitleBar` 仍重排自身控件内边距。上游
  appearance-toggle quirk 仍记为后续项。

## 风险 / 未覆盖

- 旧 pin（`sg-v2.2.0` + nsh 0.10.1）下该测试是**红的**（真实反映 #603）；这不是
  回归，是上游当时未修复的事实。当前 pin（`sg-v2.14.1` + Keel runtime nsh 0.11.0；自
  `sg-v2.3.0` 起转绿）下已转绿。
  CI 不跑 `--target macos`（#199），因此不会把 main 变红。
- 快照 workaround 的语义：全屏切入/切出时系统标题栏 area 变化不再跟随；上游
  修复后应采用完整方案而非快照。
- Windows：`WindowCaptionControls` 仅在 `appWindowControls().shown`（Windows
  无框/Mica 且 `titleBar().right <= 0`）时绘制；本 bug 是 native macOS 的
  press 分发问题，Windows 需上游修复后按同样 `native-header.test.tsx` 思路补
  `--target windows` 用例，尚未实测（UNCOVERED）。
