# Design: keel-nsh-010

> **状态更新（2026-12-23，sg-v2.3.0 bump）：** 第 1 节与 T0 表是立项时（0.9→0.10.0）的快照；
> 当前工具链 pin 为 0.11.0（PR `chore/sg-v2.3.0-bump`；0.10.1 为 PR #527 的中间 pin）。
> T1–T4 计划仍适用。

## 1. Context

见 `proposal.md` 的 Why。当前状态（`origin/main` @ `f2409a57`）：

- 客户端是一份 TSX，同时产出 web 静态站点、macOS/Windows 原生 `.app` 与 TUI 宿主；
  仓内没有 Rust crate（`web/nsh.json` 只依赖官方 `nsh-extra` 的 `speech` 模块）。
- 工具链固定在 0.9.0；`scripts/patch-nsh-testing-wasm.mjs` 是只为 0.9.0
  `nsh-testing` wasm32 缺陷存在的临时补丁，CI/local 都会先改 cargo registry。
- 路由不是 `NavStack`：`web/App.tsx` 按 `store.route()` 条件渲染，切换即挂载/卸载；
  因此 nsh 的页面过渡 API 不能只加一个 prop 就生效。
- 插件体系与 nsh 无关：Go 侧 `internal/harnessext`（声明式插件契约）+ 
  `internal/pluginhost`/`internal/pluginassembly`（进程插件）+ `internal/pluginpkg`
  （manifest 校验）+ `web/src/plugins`（UI slot/bridge）。nsh extensions 是另一套
  同 VM、签名 TSX 包的机制，二者不能混为一谈。

## 2. Goals / Non-Goals

**Goals**

- T0 在一个 PR 内保持绿：工具链 0.10.0、`nsh-extra` 0.10.0、删除 wasm 补丁、
  处理会阻塞构建/测试/打包的 breaking change。
- 把 T1–T4 拆成可独立立项的切片，每项都有 owner 价值、影响面、破坏风险、前置、
  验证门与粗略大小；T1+ 不在本 PR 实现。
- 给出一份诚实的插件 DI 建议：解释 Keel 现在是什么、Rust 生态有哪些参考、
  推荐什么、不推荐什么、迁移代价是什么。
- 把 Android 体验 TODO 收口到一个 tracking issue，不假装已经适配。

**Non-Goals**

- 不实现共享页面过渡、附件拖放、辅助功能补齐、UI 缩放、Dock 菜单、extensions、
  插件 DI 迁移或任何 Android 宿主。
- 不为了「看起来升级完了」而保留 0.9 的兼容层、polyfill 或双版本 pin。
- 不在本 PR 打 tag、发版、合并。

## 3. T0–T4 计划

> 切片大小：S（≤1 天）、M（2–3 天）、L（1–2 周）、XL（>2 周，需拆分）。
> 「破坏风险」指对现有用户行为/发布链路的风险，不是实现难度。

### T0 — 机械升级（本 PR 实现，无用户可见功能）

| 项 | Owner 价值 | 影响文件/模块 | 破坏风险 | 前置 | 验证门 | 大小 |
|---|---|---|---|---|---|---|
| T0.1 工具链 pin 0.10.0 | 用上 0.10 修复与安全补丁；web 测试不再改 registry | `.github/workflows/ci.yml`（2 个 web-tests job）、`.github/workflows/release.yml`（native-macos / native-windows / web-client）、NSH 缓存键 | 低：pin 本身不改行为；若 0.10 有未发现的 breaking change，CI 会红 | 0.10.0 release 资产可用 | `rg 'version: v0.10.0'` 五处；`rg '0\.9\.0' .github/workflows` 只剩历史注释；CI 五 job 安装后断言 `0.10.0` | S |
| T0.2 nsh-extra 0.10.0 | Speech 模块与 CLI 同版本；锁文件可复现 | `web/nsh.json`、`web/nsh.lock` | 低：Speech API 0.9→0.10 未变；nshm 重新编译 | `nsh upgrade`/0.10 CLI | `nsh.lock` version/checksum/dir 三项；`nsh check` 0 诊断；web/TUI 测试 | S |
| T0.3 删除 wasm32 临时补丁 | 去掉「先改 cargo registry 再测试」的隐性步骤；CI 冷缓存可复现 | 删除 `scripts/patch-nsh-testing-wasm.mjs`；`.github/workflows/ci.yml` patch step；`scripts/board-phase2-gates.sh`；`web/README.md`；`web/src/screens/board/board.web.test.tsx`；`openspec/changes/archive/2026-12-16-keel-board-evidence/*` | 中：若 0.10 实际未修 #5348/#5115，web target 会红——本 PR 已用无补丁的 board web 11/11 证明 | 0.10 CLI 固定 `nsh-testing >= 0.10.0` | 无补丁运行 `nsh test --target web src/screens/board/board.web.test.tsx` 11/11；`rg 'patch-nsh-testing'` 只剩历史说明（或 0） | S |
| T0.4 macOS 打包签名行为 | 0.10 默认不再签名；加 `--sign -` 保留原 ad-hoc 行为，发布链路不断 | `scripts/package-native.sh`；`.github/workflows/release.yml` 的打包调用 | 中：签名影响 macOS 安装；需在 macOS 真机/CI 验证 | 0.10 CLI | `nsh package --target macos --arch arm64 --sign - -o <tmp>` 产出 `Keel.app`；`codesign -dv` 可见 ad-hoc；release 构建绿 | S |
| T0.5 打包脚本版本门与文档 | 防止 0.9/0.10 混用；后来人知道为什么锁 0.10 | `scripts/package-web.sh`、`scripts/package-native.sh`、`scripts/native-client-package/main.go`、`scripts/kit-size-vocabulary.generated.mjs`、`web/README.md`、`docs/WEBUI.md`、`NEEDS.md`、`design/UI-DIRECTION.md` | 低 | T0.1/T0.2 | `go test ./scripts/native-client-package/...`；`bash -n scripts/package-{web,native}.sh`；`node scripts/kit-size-vocabulary.mjs --check --require-typings`；版本门拒绝 0.9.x | S |
| T0.6 breaking-change 审计 | 把「0.10 改了但我们没碰」写成结论，而不是假定 | 全仓（只读审计）+ `web/README.md` 记录 | 低 | T0.1 | `nsh check`；完整 TUI/web 套件；逐条对照 release Breaking Changes：`Combobox`/`Slider` ref 未用 `.focus()`；`nsh.json` 未用新字段；主题未定义 `radius-*`/`text-*` 步骤令牌；`nav.pop()` 未用 `NavStack`；`app.type/clear/submit` 相关测试全绿；0.10 typings 新增的 `verticalAlign` 已进入生成的 size vocabulary；无 Rust crate | M |

**T0 的退出条件**：`nsh --version` = 0.10.x；`nsh check` 0 诊断；board TUI 44/44；
board web 11/11（无补丁）；完整 TUI 套件通过；`nsh package --target web` 通过；
macOS 原生包用 `--sign -` 通过（本机或 CI）。任何一项不绿，T0 不合并。

### T1 — 共享过渡、拖放、辅助功能、UI 缩放（用户可见；另立 change）

| 项 | Owner 价值 | 影响文件/模块 | 破坏风险 | 前置 | 验证门 | 大小 |
|---|---|---|---|---|---|---|
| T1.1 共享页面过渡 | 路由切换有空间连续性，列表卡片→详情、设置入口→子页不再「硬切」；接近原生产品 | `web/App.tsx`、`web/src/data/store.ts`（route 状态）、`web/src/screens/*`、`web/src/ui/kit/*`、测试 | 高：Keel 目前没有 `NavStack`，条件渲染改 `createNavStack`/`NavStack` 会动返回栈、深链、会话选择、测试选择器 | 先决定路由权威：`store.route()` 还是 nav routes；深链/返回/恢复草稿的契约测试；T0 绿 | `nsh test --target tui`/`web` 的深链、返回、会话切换、设置 IA 用例全绿；共享元素在 1280/390 的截图 before/after；`onTransitionStart/End` 驱动测试 | L（分两批：设置/插件子页 → 顶栏/会话） |
| T1.2 附件拖放 | Finder/Explorer 拖文件进 Composer 直接入队；应用内拖动附件可排序；延续 #39 的「native 拖放不静默」缺口 | `web/src/screens/composer.tsx`（`addPicked`/`attachments`）、`web/src/screens/attachment-row.tsx`、`web/src/ui/kit/layout/composer-dock.tsx`、`web/src/plugins/slots.tsx`（附件预览）、`web/nsh.json`（`fs` capability） | 中：native 端 `onFileDrop` 给 `file:` URI，读字节需要 `fs.read` 根；放错根是安全面；web 端 100 文件/512 MiB 上限需与 2 MiB 附件上限合并 | 决定 `fs` 只读根（Downloads/Desktop/Home 的哪一层）；2 MiB 上限与 `tooLarge` 文案；键盘/选择器替代路径 | `onFileDrop` 在 macOS/Windows/Linux 真机与 web 各拖入 1 张图 + 1 个非图片；超限/拒绝权限有可见说明；应用内拖动排序后发送顺序正确；`nsh test` 的 `app.drag` 覆盖重排；无拖放也能用 `Picker` | M |
| T1.3 辅助功能（a11y） | 屏幕阅读器/键盘用户能完成主旅程：导航、会话、审批、发送；Windows UIA 与 macOS 富文本不再「能看不能用」 | `web/src/ui/kit/components/*`、`web/src/screens/*`、`web/src/embed/chat-view.tsx`、测试 | 低–中：多为 additive；但 `role`/`current`/`status` 改动会改测试选择器与焦点顺序 | 用 `app.accessibility()` 建基线；确定实时区（streaming/断线/审批）用 `status` 的边界；TalkBack/VoiceOver/NVDA 验证资源 | `app.accessibility()` 断言主旅程的 role/name/current/expanded；`nsh test --target macos` 覆盖富文本；Windows UIA 在 `test-windows` 或真机抽检；键盘 only 走查截图；未覆盖项标 UNCOVERED | M–L（按旅程分批） |
| T1.4 `set_ui_scale` 50%–200% 设置面 | 用户按屏幕/视力调界面密度；与系统字体缩放分开 | `web/src/screens/settings.tsx`、`web/src/data/store.ts`（持久化）、`web/App.tsx`、可能的 native host bridge、`web/nsh.json` | 高：0.10 的接口缩放是 **host API**，不是 TSX API；纯 TSX 无法设置原生窗口缩放。用 CSS/transform 伪造会破坏布局、命中测试与滚动 | 上游提供 TSX `setUiScale`，或 Keel 增加原生 host bridge；web 端可用 `player.setUiScale` / 根 `zoom` 作为降级；50/75/100/125/150/200 的设计稿 | 设置持久化并在重启后恢复；web 端 50/100/200 截图与布局断言；原生端只有在 host bridge 落地后才宣称支持；`open({ uiScale })` 测试 50/200 的布局；未支持平台显示「此平台暂不支持」而非假开关 | M（设置面）+ L（原生 bridge） |

**T1.4 的诚实结论**：0.10.0 的 `set_ui_scale` 在 Rust `AppView`（GPUI/macOS/Linux/Windows）、
iOS 的 `uiScale`、Android 的 `setUiScale`、web 的 `uiScale`/`player.setUiScale` 上；
0.10.0 的 TSX typings 没有对应导出。Keel 是 TSX-only 应用，因此本项在 0.10 上**不能只靠前端完成**。
建议顺序：先做设置面 + 持久化 + web 降级，同时向上游提 TSX API；原生端等 host bridge。
不要用 `transform: scale()` 伪装，那会让 `layout()`、命中测试、滚动与 a11y 全部失真。

### T2 — 桌面集成与扩展性（用户可见/架构；另立 change）

| 项 | Owner 价值 | 影响文件/模块 | 破坏风险 | 前置 | 验证门 | 大小 |
|---|---|---|---|---|---|---|
| T2.1 `Menu.setDockMenu` + 插件开放 | macOS Dock 右键有「新建会话/打开 Board/设置」；插件可贡献 Dock 项但不抢占全局 chrome | `web/App.tsx`（desktop effect）、`web/src/plugins/types.ts`/`registry.ts`/`slots.tsx`、`internal/pluginpkg/manifest.go`、`internal/harnessext/plugin_extension.go`、`cmd/keel/plugins_bridge.go`、specs | 中：Dock 菜单是 macOS 全局面；插件项的生命周期、禁用/卸载、权限与冲突需要宿主裁决 | 先定 slot 形状（`data` 贡献：label/action/tool/route）；能力门；最多 N 项；插件禁用即移除 | macOS 真机：Dock 菜单出现、每项执行正确、`null` 清理；禁用插件后项消失；`nsh test --target macos` 或 host test seam；截图证据 | M |
| T2.2 `titleBar.controls: "app"`（#6111） | macOS/Windows/Linux 统一自绘窗口按钮，去掉系统交通灯/标题栏按钮与自绘按钮并存；配合现有 SystemBar 做真正的产品级顶栏 | `web/nsh.json`、`web/src/screens/system-bar.tsx`、`system-bar-metrics.ts`、`system-bar.test.tsx` | 中–高：窗口关闭/最小化/最大化/全屏是关键路径；平台差异大；错误会留下无法关窗的窗口 | T0 绿；`titleBar()` 在 0.10 的 `controls` 语义；三平台真机/CI | macOS/Windows/Linux：隐藏系统按钮、自绘按钮可点、全屏恢复、拖拽区不吞点击、a11y label 正确；`nsh run --target` 三平台截图 | M |
| T2.3 nsh extensions 评估 | 如果未来要第三方 UI 插件，能用签名包/独立更新/试用回滚，而不是把代码塞进主包 | `web/nsh.json`（`extensions.api/roots`）、`web/src/plugins/*`、签名密钥、release 流水线、docs | 高：同 VM、同权限、不可卸载；与 Keel 现有插件权限模型重复；签名/根管理是新的信任面 | 明确「是否真的需要第三方 UI 生态」；先定 host API 版本（MAJOR.MINOR）与 TypeScript 声明包；安全评审 | `nsh publish --extension` + `nsh verify` + `Extensions.activate` 的隔离实验；API 1.0 兼容矩阵；失败回滚演示；不进入正式发布，除非安全评审通过 | L（评估/原型） |
| T2.4 插件依赖注入（DI）设计与迁移 | 插件作者只拿到自己声明的服务；宿主能静态校验依赖图；减少 `PluginEnv` 上帝对象与运行时 nil 判断 | `internal/harnessext/plugin.go`/`plugin_manager.go`、`internal/pluginpkg/manifest.go`、`internal/pluginregistry/registry.go`、`internal/pluginassembly/*`、`cmd/keel/static_plugins.go`、`web/src/plugins/*`、specs | 高：破坏所有 in-tree 插件构造；需要一次迁移；process 协议可保持 | 先落设计（本 design 第 6 节）；决定 `Deps` 接口与 capability 图；分批迁移 builtins | `go test ./internal/harnessext/... ./internal/pluginassembly/... ./internal/pluginregistry/...`；依赖图缺失/循环的 fail-closed 测试；`GET /v1/plugins` 不回归；插件禁用/热重启 | L–XL（设计 M，迁移 L） |

### T3 — Android 体验（只收口，不实现）

| 项 | Owner 价值 | 影响文件/模块 | 破坏风险 | 前置 | 验证门 | 大小 |
|---|---|---|---|---|---|---|
| T3.1 Android tracking issue | 员工端/移动端路线有单一事实源；不把 Android 适配混进桌面升级 | [#427](https://github.com/jixoai/keel/issues/427)；`web/nsh.json` 的 `android.*` 未来字段；未来 `android/` host；`scripts/` 发布 | 高（若现在做）：仓库没有 Android 宿主，等于新平台 | Android 宿主技术选型（Kotlin/Java + `nsh-embed-android`）；分发方式（Play/企业）；认证与深链；设备矩阵 | 只创建 issue 并链接 #423；本 PR 不改 Android 代码；issue 内每项有「验收证据」占位 | S（收口）/ XL（实现，另立） |

### T4 — 长尾/新特性（按批合并）

| 项 | Owner 价值 | 影响文件/模块 | 破坏风险 | 前置 | 验证门 | 大小 |
|---|---|---|---|---|---|---|
| T4.1 Reactivity/async UI | 少样板、少闪烁；异步加载有统一 `<Loading>` 边界 | `web/src/screens/*`、`web/src/data/*` | 低–中：`linkedSignal`/async `computed` 改状态所有权，容易重复请求 | 选定 1–2 个屏幕试点（如模型选择/筛选） | `nsh check`；相关 TUI/web 测试；请求次数断言；竞态/取消测试 | M（每批） |
| T4.2 桌面/文件能力 | 附件「在 Finder 中显示」、另存为、移到废纸篓、项目文件夹选择、日志导出；桌面产品感 | `web/src/screens/attachment-row.tsx`、`web/src/screens/settings*.tsx`、`web/src/data/*` | 中：`openPath/revealPath/pickSavePath/moveToTrash` 涉及本地文件与权限；误删不可逆 | `fs`/`openUrl` 能力边界；确认对话框；撤销策略 | 各平台真机：路径存在/不存在、取消、权限拒绝、废纸篓可恢复；`nsh test --target macos` | M |
| T4.3 排版/主题长尾 | 上下标、带 padding 的 span 换行、`min()/max()/clamp()` 令牌、系统强调色、字体缩放、选区色 | `web/theme.json`、`web/src/ui/kit/*`、`web/src/screens/*` | 低：视觉回归为主 | 设计确认；主题令牌评审 | before/after 截图；`nsh check`；a11y 对比度 | S–M |
| T4.4 组件/测试长尾 | `fadingEdgeLength`、`onAuxClick`、`imageRendering: pixelated`、`SplitView` 宽度、`List onPrefetch`、`Resizable` 键盘、`Toast` role、`Dock` 拖出窗口；测试 `app.layoutTree`/`wheel`/中键/`compose`/软键盘/`nativeProps`/`viewStyle` | `web/src/ui/kit/*`、`web/src/screens/*`、测试 | 低 | 按组件 owner 排优先级 | 组件测试 + 视觉证据；新增测试 API 的用例 | M（分批） |
| T4.5 打包/CLI 长尾 | `nsh check --format json`、增量检查、`--auto-reload`、SVG 图标、应用名本地化、MSIX URL scheme/file type、extension 更新 | `.github/workflows/*`、`scripts/*`、`web/nsh.json` | 低–中：发布/签名面 | 发布流水线 owner 确认 | `nsh check --format json`；release dry run；图标/名称/协议验证 | S–M |
| T4.6 复核 0.9 时代 workaround | 0.10 可能已修 `ResizableGroupWidth` 冻结、残留 splitter、面板材质与 generic group 间距；能删的 workaround 应删，不能删的有 0.10 证据 | `web/src/ui/kit/layout/resizable*.tsx`、`sidebar.tsx`、`workspace-shell.tsx`、`materials.ts`、`web/App.tsx`、`docs/UI-ALIGNMENT.md` | 低–中：删除 workaround 可能暴露 0.10 的真实回归 | 先读 0.10 变更/实测；三栏 resize 与材质截图基线 | 1280/1440/390 三栏 resize、拖动/复位/键盘、材质截图 before/after；`nsh test` 相关用例；删不掉的保留并注明 0.10 仍存在 | M |

## 4. T1 关键设计说明

### 4.1 共享页面过渡

nsh 0.10 提供两条相关能力：

1. `NavPage animation="shared"`，配 `onTransitionStart` / `onTransitionEnd` /
   `onGestureCancel`；页面在 `NavStack` 内推入/弹出时做共享过渡。
2. `View sharedElement` / `sharedBounds` + `sharedTransition`：同一更新内离开/进入的两个
   view 以同一个 key 配对，做元素级移动/交叉淡入。

Keel 目前没有 `NavStack`，`web/App.tsx` 的 `Routed`/`appRoute()` 是条件渲染。直接给现有
`View` 加 `sharedElement` 只能覆盖「同一更新内替换」的局部场景（例如列表卡片→详情面板），
不能自动获得页面推入/返回的过渡。建议分两批：

- **批次 A（低风险）**：在已有「主从」结构的屏幕（Board 队列→任务页、设置入口→子页）用
  `sharedElement`/`sharedBounds` 配 `sharedTransition`，不引入 `NavStack`；验证列表滚动回收、
  `overflow: hidden` 裁剪、减少动态效果。
- **批次 B（高成本）**：把顶层路由迁到 `createNavStack` + `NavStack`/`NavPage`，让
  `animation="shared"` 真正覆盖前进/返回；必须先冻结返回栈、深链、会话选择、草稿恢复的
  契约，并为测试提供 `onTransitionEnd` 等待点。若批次 B 的产品收益不足，可以只保留 A。

### 4.2 附件拖放

0.10 的 `onFileDrop` 与 `dragValue`/`onDrop` 是两套互补能力：

- **外部文件**（Finder/Explorer/浏览器拖入）：`onFileDrop` 在桌面上给 `uris`（`file:` URL）
  与 `mimeTypes`，在 web 上给 `files`（带字节的 `File`）。Composer 需要新增
  `dropAttachments(event)`：web 直接把 `files` 走现有 `addPicked` 路径；native 用
  `nsh/fs` 按 `uris` 读字节（需要 `fs.read` 根），并套用现有 2 MiB 附件上限。
  `onFileDragEnter/Leave` 用于显示拖放态；`onFileDrop` 的 `tooLarge`/空列表要有可见说明，
  不能静默。
- **应用内拖放**（待发附件排序、从会话/文件面板拖到 Composer）：`dragValue` 携带附件 id，
  `canDrop` 拒绝自身，`onDragOver` 用 `y > height/2` 画插入线，`onDrop` 重排数组。
  这是核心手势，`nsh test` 的 `app.drag` 可覆盖。

关联 issue #39：它记录了「web 支持拖放，native 拖放给可见提示」的遗留；0.10 的
`onFileDrop` 原生支持正好补上 native 这一半。T1.2 验收时必须同时跑 web 与 macOS/Windows
真机，不能只跑 TUI。

### 4.3 辅助功能

0.10 的增量：`status` role、Windows UIA 暴露 Input 文本/焦点/模态/RichEditor、
macOS 富文本的文本/选区/边界、`current` 在测试查询里、a11y 树缓存。
Keel 的 a11y 工作分三类：

1. **语义**：导航/标签页用 `current`；实时区（流式输出、断线、审批倒计时）用
   `role="status"` + `accessibilityLiveRegion`；图标按钮必须有 `accessibilityLabel`。
2. **键盘等价**：拖放必须同时提供「上移/下移/移动到…」；Resizable 分隔条可键盘移动；
   Composer 的附件删除/排序不用鼠标也能完成。
3. **平台验证**：TUI/headless 只能证明树形状；VoiceOver/NVDA/TalkBack 必须真机或
   `nsh test --target macos`/Windows 抽检，未跑的目标标 UNCOVERED。

### 4.4 UI 缩放（重要限制）

见 T1.4 的诚实结论。补充：`nsh/test` 的 `open({ uiScale })` 可以在测试里模拟宿主缩放，
所以「布局在 50%/200% 不炸」可以测；但产品设置要真正改变宿主缩放，仍需要原生 host
或上游 TSX API。不要用 CSS `zoom` 以外的 transform 伪造；web 端 `zoom` 只作为 web
降级，并在设置里标明「仅 Web」。

## 5. T2 关键设计说明

### 5.1 Dock 菜单

`Menu.setDockMenu(items | null)` 只在 macOS 生效，其他平台 no-op。Dock 菜单是全局 chrome，
建议 **宿主拥有、插件声明**：

- 宿主在 `web/App.tsx` 的 `effect` 里根据信号构建固定项：新建会话、打开 Board、设置、
  显示主窗口。
- 插件不直接调用 `setDockMenu`（否则两个插件互相覆盖）。插件在 manifest 的
  `contributes` 里声明 `slot: "keel.ui.dock-menu"`、`form: "data"`，payload 只允许
  `label` + `action`（`route` 或已声明的 tool id），不支持任意回调。
- 宿主合并固定项 + 已启用插件项（按 plugin order），最多 N 项；插件禁用/卸载即移除；
  动作走现有 `callTool`/权限门，Dock 项本身不携带权限。
- 这样 Dock 菜单与现有 slot/registry/bridge 的权限模型一致，也避免 macOS 主线程上的
  跨进程回调。

### 5.2 应用自绘窗口按钮

`titleBar.controls: "app"` 让 NSH 隐藏系统按钮（macOS traffic lights、Windows caption
buttons、Linux GTK controls），`titleBar().left/right` 变为 0；现有
`windowControlsAvailableFor()` 正好会在此时返回 true，SystemBar 的自绘
`windowControl` 按钮就会接管。风险在窗口关键路径：关闭/最小化/最大化/全屏/拖拽区/
双击标题栏。必须三平台真机验证，TUI/web 只能证明分支。

### 5.3 nsh extensions

nsh extensions 的定位是「宿主 API 的签名 TSX 附加模块」：同 VM、同权限、无 Rust、
不可卸载、按 `MAJOR.MINOR` 版本兼容、独立更新源、试用失败回滚。它与 Keel 插件体系的关系：

| 维度 | Keel 进程插件 | Keel UI slot | nsh extension |
|---|---|---|---|
| 隔离 | 独立进程 + JSON 协议 + 能力握手 | 主 VM/chunk 或独立 package/iframe | 同 VM |
| 能力 | tools/hooks/triggers/CLI/权限 | state/call/approve/subscribe | 宿主给的 API 对象 |
| 语言 | Go/任意进程 | TSX | TSX |
| 分发 | 静态配置/安装 | 插件包 | 签名 `.nshpkg` + 更新源 |
| 卸载 | 可停用/替换 | 可禁用 | 不可卸载 |

结论：**不把 nsh extensions 当作 Keel 核心插件的替代**。它只适合「可选 UI 附加包」；
若未来确有第三方 UI 生态需求，先做 T2.3 的隔离原型，API 只暴露导航/只读状态，
所有写操作仍走 Keel 进程插件与 `can(x)` 能力门。

## 6. 插件依赖注入（DI）建议

### 6.1 Keel 现在是什么

- `internal/harnessext.Plugin` 是声明式结构：`Provides`/`Requires`/`Tools`/`Hooks`/
  `Triggers`/`Effects`/`PromptSections`/`Start`/`Stop`。`Runtime.assemble` 按 `Requires`
  排序、反向卸载；`PluginEnv` 把 HookBus、DecisionBroker、TriggerEngine、Subagents、
  PartialHub、Telemetry、Audit、DataRoot 一次性传给每个 `Start`。
- 这已经是「服务容器注入」，但容器是 **上帝对象**：每个插件都能看到全部服务，
  `Requires` 只是字符串，缺服务通常在 `Start` 里才变成 nil 判断；依赖图不是类型系统的一部分。
- 进程插件：`internal/pluginregistry` 是编译期注册表（inproc/process 两种 runtime），
  `internal/pluginassembly` 从静态配置构建，`internal/pluginhost` 用本地 socket + 换行 JSON
  协议 + 握手 capability + 幂等记录；明确拒绝 `plugin.Open`/PATH 查找/共享库。
- UI 插件：`web/src/plugins` 的 slot registry（chunk/package/iframe/data）+ capability
  过滤的 `keel.plugin.*` bridge；和 Go 侧通过 inventory/HTTP 同步。
- 结论：Keel 是「声明式 manifest + 编译期注册 + 进程隔离 + UI slot」的混合体系；
  它不是动态 `dlopen` 插件系统，也不应该变成。

### 6.2 Rust 生态参考与取舍

| 参考 | 技术 | 适合什么 | 不适合什么 |
|---|---|---|---|
| `typetag` | serde 序列化 trait object | 配置/线协议的多态 | 不是加载器；无隔离；跨版本脆弱 |
| `inventory` / `linkme` | 链接段/分布式切片，编译期注册 | 编译进二进制的扩展点、内置插件 | 不能热插拔；二进制膨胀 |
| `abi_stable` | 稳定 Rust ABI 的 trait object/dylib | 可信、同构建链的动态库 | 重、unsafe 边界、版本/工具链耦合 |
| `libloading` + C ABI | 直接加载动态库 | 性能极致、可信扩展 | ABI/崩溃/安全风险最高；平台差异 |
| `wasmtime`（component model/WASI） | WASM 沙箱、稳定 ABI、host functions | 不可信第三方、跨语言 | 每次调用序列化/拷贝；系统能力需 host 暴露；生态/工具链成本 |
| `Extism` | 基于 WASM 的插件框架、PDK、多语言 | 快速做「第三方插件市场」 | 同上；Go 宿主需 cgo/嵌入运行时；调试复杂 |
| `hashicorp/go-plugin`（Go 类比） | 子进程 + RPC + 握手 | 进程插件 | 与 Keel 现有 pluginhost 重叠；额外依赖 |

业内没有单一「最棒插件库」：VS Code 用独立 extension host + API 版本化，Figma 用沙箱，
Envoy 用 WASM filter，JetBrains 用 classloader/DI。共同点是 **信任边界 + 版本化 API +
生命周期**，而不是某个序列化库。Rust 侧若要做不可信第三方，最接近的是 Extism/wasmtime；
若只做编译期扩展点，`typetag` + `inventory` 足够。

### 6.3 推荐

1. **可信/内置插件：类型化构造器注入，替换 `PluginEnv` 上帝对象。**
   新增 `pluginapi` 包，定义窄接口（`Hooks`、`Decisions`、`Triggers`、`Subagents`、
   `Partials`、`Telemetry`、`Audit`、`DataRoot`），每个插件声明 `Deps` 结构并由
   `func New(Deps) (*Plugin, error)` 构造。`pluginregistry` 的 `Requires` 从字符串升级为
   服务 ID，装配时校验「声明的依赖都有 provider、无环、无重复」，缺失即 fail-closed。
   这是 Go 惯用的手动 DI：无反射、无运行时容器、编译期可查。
2. **不可信/第三方：保留进程边界。**
   `pluginhost` + `pluginassembly` 的方向是对的（独立进程、握手 capability、幂等、
   daemon 所有权）。不要为了「DI 心智」把第三方插件拉进 kernel 进程；那会把崩溃/权限/
   版本风险变成宿主风险。可以基于 manifest 的 schema 生成类型化 SDK，宿主仍按不可信处理。
3. **UI 插件：保留 slot registry，桥接口类型化。**
   `PluginBridge` 已经是 capability 过滤的门面；把 `state/call/approve/subscribe` 定义成
   接口而不是宽松 JSON，让 TSX 插件作者有类型；不可信 UI 用 `package`（独立 NSH surface/VM）
   或 `iframe`，不要和主 VM 共享权限。
4. **WASM/Extism：现在不引入。**
   除非出现「跨语言、不可信、第三方插件市场」的真实需求；届时用 wasmtime/Extism 作为
   第三平面，不替换现有 process/inproc。代价是 host function 设计、序列化、调试、
   Go 嵌入运行时的运维成本。
5. **nsh extensions：不作为核心插件平面**（见 5.3）。

迁移代价：`harnessext` 的每个 builtin 构造函数、`plugin_manager`、`cmd/keel` 的装配点、
测试 helper 都要改；这是破坏性变更，但 alpha 阶段可接受。建议单独 change `keel-plugin-di`，
先落 `pluginapi` 与依赖图校验，再逐个迁移 builtins，最后删除 `PluginEnv` 的宽接口。

## 7. Risks / Trade-offs

- **0.10 更严格的样式/主题校验** → `nsh check` 已 0 诊断，但视觉变化只能靠完整套件 + 截图；
  T0 退出条件包含完整 TUI 套件与 `nsh package --target web`。
- **macOS 签名行为** → `--sign -` 保留 ad-hoc；发布 run 必须验证 `codesign -dv`；本仓无
  `updater` 配置，更新包不是本仓验收项；未验证前不宣称发布链路完好。
- **T1.1 路由重构** → 先做元素级 `sharedElement`，`NavStack` 迁移单独立项；返回栈/深链/
  测试选择器是硬前置。
- **T1.2 原生拖放读文件** → `fs.read` 根是安全面；只给用户主动拖入的路径、只读、2 MiB 上限，
  并保留 `Picker` 作为无拖放替代。
- **T1.4 UI 缩放** → 没有 TSX API，不能假实现；设置面可以先做，原生支持必须等 host bridge。
- **T1.3 a11y** → TUI/headless 不能证明屏幕阅读器；macOS/Windows/TalkBack 未跑的目标标
  UNCOVERED，不用其它目标绿灯推断。
- **T2.1 Dock 菜单/插件** → 宿主拥有、插件只声明 data；否则插件互相覆盖全局 chrome。
- **T2.2 窗口按钮** → 三平台关键路径；错误会让窗口无法关闭；必须真机/CI 三平台。
- **T2.3 extensions** → 同 VM、不可卸载、无 Rust；只做 UI 附加包，不承载权限动作。
- **T2.4 DI 迁移** → 破坏所有 in-tree 插件；先设计、再分 builtins 迁移；process 协议不变。
- **T3 Android** → 仓库没有宿主，XL；只收口 issue，不承诺时间。
- **keel-nsh-0.9 仍未归档** → 其 spec delta 也声明了 0.9 pin，而 `nsh-toolchain` 主 spec 尚不存在。
  归档时必须先处理 0.9：要么把 0.9 的固定要求改写成 0.10（本 change 的 ADDED 改为 MODIFIED
  覆盖它），要么在 0.9 归档后立即用 MODIFIED 删除旧 requirement；不能简单把两份 ADDED
  并列，留下互相矛盾的 0.9/0.10 pin。

## 8. Migration Plan

- **T0**：合并后 CI/release 使用 0.10.0；回滚只需 revert pin + `nsh.lock`，无数据迁移。
  `web/nsh.json` 的 `nsh-extra` 与 lock 必须同一次提交，禁止只改一头。
- **T1–T4**：各自新开 OpenSpec change；T1.1/T1.4/T2.4 先写设计再写代码；T3.1 先建 issue。
  所有新功能遵守项目红线：能力门 `can(x)`、五态、E2E 截图、无 localhost 链接。
- **归档**：本 change 的 T0 完成即可归档到 `openspec/specs/nsh-toolchain/spec.md`；
  T1–T4 的未完成项不进入本 change 的归档范围。`keel-nsh-0.9` 必须先处理：它归档会创建
  `nsh-toolchain` 的 0.9 pin requirement；本 change 归档时应把 0.10 pin 作为 MODIFIED 覆盖/删除
  0.9 的要求，避免两份互相矛盾的 pin 并存。

## 9. Open Questions

- 上游是否计划在 0.10.x/0.11 暴露 TSX 的 `setUiScale`？没有的话，Keel 是否愿意为原生
  缩放引入一个最小 Rust host crate？
- Android 宿主的技术选型与分发方式（企业内部分发 vs Play）？这决定 T3 的认证/升级/签名。
- 是否真的需要第三方 UI 生态？如果不需要，T2.3 可以直接关闭，不做 extensions。
- `keel-nsh-0.9` 的归档时间与方式；它未完成的任务 6.1（web target）已被本 change 解决，
  其 0.9 pin requirement 需要在本 change 归档时被 0.10 覆盖，而不是并列保留。
