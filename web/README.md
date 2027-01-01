# Keel · NSH 客户端（web + TUI）

`web/` 是 keel 的 NSH 客户端：同一份 TSX 经 `nsh` 打包为 **web 静态站点**，同一份代码
用 NSH **TUI target** 在终端运行。UI 只消费 `packages/chat-surface/src/types.ts` 的冻结契约
和 Harness API（`/v1/*`），不直连内核。

## NSH 版本与用到的特性

| 项 | 值 |
|---|---|
| CLI | **nsh 0.11.0 (02c8f4f)**，2026-12-23 由 0.10.1 (b799cb0) `nsh upgrade` 升级 |
| 安装 | CI 用官方 action `native-shell/setup-nsh@v1`（`with: version: v0.11.0`，SHA-256 校验 + 缓存，自动上 PATH）；本机新机安装见 <https://nsh.dev/docs/installation/>，之后升级走 `nsh upgrade` |
| 组件 | `web`、`tui`（由 `nsh package/run/test` 自动安装）；Rust 1.100.1 + `wasm32-unknown-unknown` + `llvm-tools` + `wasm-bindgen-cli 0.2.132`（web 打包的 nshm 前置） |
| 关键特性 | `List alignment="bottom"`、`--target tui` 开发宿主、`TextView` markdown/streaming、`Picker`、`host` 通道、`nsh test --target tui`、`nshm`（`nsh add` + `nsh.lock`）、`app.fake` |
| 本地参考检出 | `~/Development/GitHub/longbridge/nsh` |
| 0.11.0 升级适配 | `nsh update` 把 `nsh-extra` 升到 0.11.0（checksum 见 `nsh.lock`）。0.11 是带 breaking change 的 minor（2026-12-23 发布）；本仓影响：`Picker.pickFolder`/`pickSavePath` 迁到 `nsh/desktop` `FileDialog`（本仓只用仍保留的 `Picker.pickFiles`）、`NavPage` 桌面端默认立即切页（不再滑动；本仓路由按 `store.route()` 条件渲染，不依赖 NavPage 动画）、`nsh-extra`/`nsh-icon` 不再内建在 macOS dev host/app runner（首次 `nsh run` 需从源码构建，web 打包仍走 Rust/wasm 工具链）、`DataTable` 列顺序（本仓未用 nsh DataTable 作为产品表格）、shared elements 默认 morph（本仓未用 `sharedElement`）、Android target API 36（本仓无 Android 构建）。`nsh check` 0 错；`solid-glass` smoke 2/2；`native-header` 原生 macOS 1/1（sg-v2.3.0 #141 修复）。 |
| 0.10.1 升级适配 | `nsh update` 把 `nsh-extra` 升到 0.10.1（checksum 见 `nsh.lock`）。patch release，无公开 API/breaking change；0.10.0 的适配继续有效。`nsh check` 与 web/kit/TUI 测试通过。 |
| 0.10.0 升级适配 | `nsh update` 把 `nsh-extra` 升到 0.10.0（checksum 见 `nsh.lock`）。breaking change 中影响本仓的只有 `nsh package --target macos` 现在只在 `--sign` 时签名（配置 `updater` 时才写更新包；本仓未配置），`scripts/package-native.sh` 加 `--sign -` 保留 ad-hoc 签名；`Combobox`/`Slider` 的 ref 变成组件 ref（本仓未用它们的 `focus()`）；主题的 `radius-*`/`text-*` 步骤令牌改为驱动 Tailwind（本仓 `theme.solid-glass.json` 未定义这些步骤令牌）。`nsh-testing` 的 wasm32 cfg 缺陷随 0.10.0 修复，删除临时 patch。`nsh check`、board TUI 44/44、board web 11/11 通过。 |
| 0.9.0 升级适配 | `nsh update` 把 `nsh-extra` 升到 0.9.0（checksum 见 `nsh.lock`）。breaking change 主要是 Rust API 重命名（本仓无 Rust 代码）、`nsh.json` 的 `window.defaultVisible` 移除（本仓未用）、检查更严与 RichEditor `listMarker` 拆成 `bulletMarker`/`orderedMarker`（composer 已改）。`nsh update` 现在更新 nshm，升级 NSH 本体改用 `nsh upgrade`；新增 `nsh package --target tui` 与 `MarkdownStream`。 |
| 0.8.1 升级适配 | `nsh update` 直接从 0.8.0 升到 patch release（无公开 API/breaking change），`nsh-extra` 同步 0.8.1（checksum 见 `nsh.lock`）。本版包含 `TextView` 表格流式不变量的修复（#3952），与 `keel-chat-markdown-streaming` 的流式 Markdown 直接相关。 |
| 0.8.0 升级适配 | `nsh-extra` 升至 `^0.8`（0.8.0，checksum 见 `nsh.lock`）；`nsh check`、TUI 测试与 `package --target macos --arch arm64` 全部在 Rust 1.100.1 下通过。macOS 原生包由 `scripts/package-native.sh` 固定该工具链（经 rustup 的 `cargo`/`rustc`，避开自定义 cargo fork）。 |
| 0.7.0/0.7.1 升级适配 | ① `Speech` 从 `nsh` 移到 **`nsh-extra`**：`nsh add nsh-extra --features speech`，`import { Speech } from "nsh-extra"`；测试从 `app.speechRequests()/hear()/endSpeech()` 改为 `await app.fake("nsh-extra/speech", "requests"\|"hear"\|"end", ...)`；② `nsh.lock` 记录 nshm 版本与 checksum；③ web 打包现在会编译 Rust/wasm，需要 rustup 的 wasm target、`llvm-tools` 的 `llvm-ar` 与匹配版本的 `wasm-bindgen-cli` |

**为什么锁 v0.11.0**：0.11.0 是带 breaking change 的 minor（gradient text、`FileDialog`、
`ShortcutInput`、`MediaSession`、zstd 包与增量更新；breaking 项见上面 0.11.0 行与
`docs/WEBUI.md`）。0.10.1 的 patch 与 0.10.0 的适配继续有效。升级后 `nsh check` 0 错，
`solid-glass` smoke 2/2 与 `native-header` 原生 macOS 1/1 通过，`nsh package --target web`
作为发布路径继续使用（`scripts/package-web.sh` 与 `scripts/package-native.sh` 断言 0.11.x）。
**web target 测试需要 wasm 工具链**：`nsh test --target web` 会构建 wasm 测试宿主，
需要 `rustup target add wasm32-unknown-unknown`、`rustup component add llvm-tools` 和
`cargo install wasm-bindgen-cli --version 0.2.132 --locked`，并让 `~/.cargo/bin` 与
rustup 的 `llvm-ar` 目录在 `PATH` 内。CI 的 `web-extras` 作业安装同一工具链，
并在三个 TUI 分片并行时运行 `nsh test --target web src/screens/board/board.web.test.tsx`
（#309/#434）。`nsh package --target web` 同样使用这套 wasm 工具链，本仓每次发布都走它。
**不跟随 nightly**：nightly 是滚动目标，不能作为可复现的发布输入（0.6.x nightly 曾移除
`Speech` 导出导致 web 构建失败）。

## 构建与运行

```bash
git submodule update --init third_party/nsh-solid-glass && cd web  # fresh clone; or clone --recurse-submodules

nsh check                                   # 类型检查（生成 .nsh/types）
nsh build                                   # 打包 bundle
nsh package --target web -o dist/web/keel   # 静态站点：dist/web/keel/Keel/
nsh run --target web --port 13680           # 开发宿主（端口只用 13610–13799）
nsh test --target tui                       # 同一份代码在 TUI 宿主上跑测试
nsh run --target tui                        # 真实终端开发宿主
```

> **Board 窄屏裁切门禁**：`board.web.test.tsx` 只有在 `nsh test --target web` 才真正
> 断言（默认 headless 与 `--target tui` 经 `view.forward()` 的
> `ERR_NSH_TEST_UNSUPPORTED` 探测后直接返回，**绿是空断言**，不代表裁切通过）。
> CI 的 `web-extras` 作业运行 `--target web` 版（工具链见上节），与三个 TUI 分片并行，
> 覆盖 queue 与 task 两页在 1280×900 / 390×844 的占比、复制链接边界与真实浏览器
> `clipped`；`nsh check` + `nsh package --target web` + 浏览器证据继续覆盖打包产物。
> `scripts/board-phase2-gates.sh` 的 `board-mobile-web` gate 同样执行该命令。

静态站点用任意静态服务器托管即可（`keel serve` 会把 `dist/web/keel/Keel/` 挂在根路径）。
发布/交付构建走仓库根的 `scripts/package-web.sh`：它在 `nsh package` 之后把
`cmd/keel/main.go` 的产品版本与实际的 `nsh --version` 注入站点
（`scripts/inject-web-version.mjs` 写 `keel-build-info.js` 并在 `index.html` 引用），
并拷入 `theme.json`。构建徽标是 **Web 打包产物**的事实：native/TUI 打包不经过该脚本，
徽标显示「构建信息未注入」；直接 `nsh package` 的开发产物版本仍显示 `0.11.0`
（来自 bundle 的 `appInfo`），只有构建徽标显示「构建信息未注入」。任何构建都不会伪造
0.1.0 或 nightly。
nsh 0.7 的 web runtime 含 wasm；部署若设置 CSP，`script-src` 需要 `'self' 'wasm-unsafe-eval'`，
否则语音等 nshm 能力会被浏览器拒绝。
注意当前 `nsh package` 会在 `-o` 目录下再建一个以 app 名命名的子目录（`Keel/`），
部署时以该子目录为站点根。

## 目录

```
web/
├── App.tsx                    入口：路由决定 shell（工作区 / 设置页）；工作区宽屏侧栏+主区 / 窄屏两屏；自动打开最近会话
├── App.tui.test.tsx           TUI 行为测试（会话/审批/引导/停止/partial + 设置页 + 会话模型选择器）
├── nsh.json                   app 元数据、外观、theme、capabilities、web.host
├── theme.solid-glass.json     stock Solid Glass 设计令牌（light/dark，sg-v2.14.0 原样，theme 与 v2.1.0 相同；含 v2.1.0 新增 signal*/hud-fill/hud-edge）
├── theme.json                 回滚参考（不被 nsh/预览/运行时引用）
├── host.js                    web host：keel.notify / keel.info / keel.route / keel.navigate
├── src/
│   ├── data/
│   │   ├── contract.ts        冻结契约的 type re-export + UI 侧扩展类型（含 settings/secrets/plugins/selection）
│   │   ├── wire.ts            事件 payload 解析/格式化 + selection/模型能力格式化
│   │   ├── core.ts            @keel/chat-surface 核心的宿主适配层（附件索引/partial 访问）
│   │   ├── http.ts            fetch + SSE EventSource、SurfaceCommands、设置/密钥/插件/任务面 API
│   │   ├── fixture.ts         本地 scripted keel 服务（演示/QA，含设置面与任务面演示数据）
│   │   ├── board.ts           任务面数据层：归一化缓存、SSE/游标、乐观写与回滚、sync/自动化
│   │   ├── board-wire.ts      board v0.1.1 线格式、解析器与纯缓存合并
│   │   ├── fixture-board.ts   任务面演示租户（只在 ?fixture=1 下）
│   │   └── store.ts           会话列表、打开/发送/停止/审批、模式切换、重连、路由、设置/密钥/插件状态
│   ├── screens/               session-list / conversation / messages / composer / settings / model-picker
│   │   ├── board/             任务面：队列 / 任务线程 / 同步 / 自动化 + 五态 harness
│   │   └── books/             工作区外章节：员工 / 团队 / 身份 / 记录
│   └── ui/                    theme tokens、lucide 风格单色 Canvas 图标、primitives
```

## 桌面壳

- `nsh.json`：`singleInstance: true`、`schemes: ["keel"]`。
- 深链：`keel://session/<uuid>`、`keel://session/<uuid>/decision/<id>`、`keel://settings`；
  非法链接只提示，不导航（`src/desktop/links.ts` 纯函数，单测覆盖）。
- 托盘：显示/设置/退出；图标来自显式导入的 `assets/tray-star.svg`（NSH 打包器随
  bundle 带上，macOS 按 template 只取 alpha 并跟随菜单栏文字色，Windows 保留填充色），
  不依赖 NSH「有就用 app icon」的缺省。`nsh.json` 必须声明
  `capabilities.application: true`：NSH 0.8 未授予时 window/menu/tray/global shortcut
  只发警告、全部 no-op。关闭按钮隐藏主窗口而不是销毁，托盘「显示 Keel」/第二实例/
  `mod+shift+k` 唤回同一窗口；关闭最后窗口不退出（tray 退出）。
- 托盘「退出 Keel」= 产品完全退出（`src/desktop/exit.ts`）：客户端先
  `POST /v1/runtime/shutdown`（`X-Keel-Desktop-Token` = 启动器导出的
  `KEEL_DESKTOP_EXIT_TOKEN`，由 `nsh.json` `capabilities.process.env` 授予，1.5s 超时），
  再 `Application.quit()`。host 顺序停 serve/worker，排水、HTTP shutdown 与 closers
  共用 58s 总预算（supervisor grace 68s），正常退出必完成 `store.Close`/WAL checkpoint
  并返回 0；Windows 用 Job Object 连带 WebView2 子进程。页面/TUI/无 token 的开发启动
  不发请求（纯函数 `desktopExitPlan` 有单测）。
- 仅桌面 host 生效（`nsh/desktop` 的 `isAvailable`）；web/TUI 是 no-op。

## 更新（设置 → 关于）

- `设置 → 关于 → 更新` 显示当前/最新版本、Release notes、镜像地址、下载进度与
  `staged/installing/restart-required/error` 状态；按钮调用
  `/v1/settings/update/{check,apply,progress,settings}`（`update.read` /
  `update.manage` 权限门）。状态机与解析在 `src/data/update.ts`，纯函数有单测。
- 镜像、自定义清单保存在 `$KEEL_HOME/update.json`；支持 gh-proxy 前缀与 `{url}`
  模板（`{url}` 会 URL 转义），清单和每个 GitHub 资产请求一致改写；自建主机直连。
  环境变量别名：`KEEL_UPDATE_MIRROR` / `KEEL_DOWNLOAD_MIRROR` / `KEEL_GH_PROXY`。
- 更新包只选择单一 `keel` 资产；旧 `keel-full` / `keel-lite` 安装会收到重装提示，不会被
  静默转换。
- `src/data/update-nsh.ts` 是 NSH 原生适配器：仅在 `nsh/desktop` 可用且该 NSH app
  声明 `updater` 时**动态**加载 `nsh/updater`；Keel 当前是 Go `.app`，所以正常情况
  走 Keel API。web/TUI 不会静态导入 NSH-only 的更新模块。

## 与 headless 核心的接法

- **契约单源**：`src/data/contract.ts` 只做 `export type ... from "../../../packages/chat-surface/src/types"`，
  再加 UI 需要的扩展（`SessionSummary`、`AttachmentRef`、`UiCommands`、`UiEngine`）。
  `packages/chat-surface/src/types.ts` **未改动**。
- **核心已落地并接线**：`src/data/core.ts` 是 `@keel/chat-surface`（`createSurfaceEngine`）的
  宿主适配层——投影、快照→流→重连补齐、queue/guide/stop 状态机全部由核心承担；适配层只加
  冻结契约留给宿主的附件索引与 partial 访问。`UiEngine` 是 UI 面向的窄接口，核心在它背后。
- **UiEngine 的额外方法**（不改冻结契约）：`setConnection`、`setSessionId`、`attachmentsFor`、
  `removeOptimistic`、`resetStopping`、`partialText/partialTurnId`；核心未提供的由适配层空实现
  或映射（例如 stopping 屏障由核心 intent 持有）。
- **事件源**：`HttpEventSource` 用 `fetch` + `ReadableStream`/`TextDecoder` 解析 SSE
  （`id:/event:/data:`、心跳注释、`partial` 帧），断线指数退避重连并以 `after`/`Last-Event-ID`
  续传；重连 `open` 后先 `GET /events?after=` 补缺口，再交给核心按 seq 去重。
- **命令面**：`POST /v1/sessions/{id}/input`、`POST /v1/sessions/{id}/stop`（必带
  `requestId`）、`/decisions/{decisionId}`、`POST /v1/files`（raw body）。`sendWithAttachments`
  是 UI 扩展：在 input body 里额外带 `attachments`（`{fileId,name,mime,size}`），不影响冻结的
  `send()`。
- **fixture**：`FixtureClient` 与 HTTP 客户端同形（list/create/delete/source/commands），
  种子覆盖聊天、3 并行工具、审批、引导等待、压缩、失败、空会话；启动时探测
  `/v1/capabilities`，失败即回退 fixture，侧栏可手动切换「演示/实时」。

## 字段控件对齐（docs/UI-ALIGNMENT.md）

字段控件只有一个高度来源 `controlHeight(size)`（表单 `field` = 34px，dense 才用
`sm/default/lg`），触屏 44px 只经 `fieldHeight()` / `fieldHeightProp()` / `touchStyle()`。
复合控件（InputGroup、Combobox）只画一个外壳；内部 Input 透明、prefix Select 用
`variant="ghost"`，焦点环由外壳的 `focusWithinStyle` 承担。ghost 槽位必须自己写
`height: "100%"` + ladder 派生的 `minHeight`：`nsh/base` 对 Select 的 trigger 绝对定位，
`alignSelf` 撑不开它（issue #77 的 9px 偏移）。完整阶梯、Field/FieldGroup/
InputGroup/Combobox 的边界、lint 规则与豁免写法见 [`../docs/UI-ALIGNMENT.md`](../docs/UI-ALIGNMENT.md)。
门禁：

```bash
node scripts/ui-alignment.mjs --self-test
node scripts/ui-alignment.mjs --web web
```

凭据行（prefix 与输入同轴）的浏览器证据由 `scripts/credential-align-evidence.mjs` 生成：
截图 + `geometry.json`，脚本自起 loopback 服务并退出即关。

## 主题（solid-glass）

`theme.solid-glass.json` 是 pinned `nsh-solid-glass` 的 `theme/solid-glass.json`
`cssVars` 原样拷贝（stock 薄荷 `brand`，无 Keel 覆盖）；只在 `cssVars.theme` 补
`radius-card`、`radius-pill`、`font-sans`、`font-mono` 四个技术令牌。`theme.json`
仅作回滚参考，不被 `nsh.json`、预览 canvas 或运行时引用。

- `cssVars.light` / `cssVars.dark` 分别承载两套值；NSH 随系统 appearance 自动切换，
  代码里没有 `isDark` 分支、没有内联色值。
- Solid Glass 的「边缘完成度」用令牌组合在 `src/ui/theme.ts` 的 `glass.panel/card/popover/control/state/field`
  里：rim（`glass-rim`）+ hairline（`glass-edge`）+ shade（`glass-*`），面色中性、无渐变。
- 动效曲线与间距以 `motion`/`space` 代码常量统一（NSH 主题文件不承载曲线/阴影字符串）。

## 屏幕与状态

- **会话列表**：新建、两步删除确认、搜索、空/加载/错误态、最后消息摘要与时间、运行中/失败/已取消标识。
- **会话视图**：用户/助手消息、thinking 折叠、工具组（组内按事件顺序、可展开参数/结果/耗时/失败）、
  图片与附件、压缩分隔、run 状态、`run.finished` 摘要、消息级流式与 partial 开关。
- **聊天列表**：`<List alignment="bottom">`，新内容从底部出现；列表贴底才跟随流式，
  上滚后显示「回到底部」而不强制拉回。
- **Composer**：web 用 `nsh/base` RichEditor（Markdown 快捷输入、粘贴 HTML 导入、
  发送为 Markdown），Enter 发送 / Shift+Enter 换行；TUI 与原生/手机暂保持纯文本 Input；
  高度 5 行封顶；
  queue/guide 切换（缺省 queue；空闲时一律按 queue 发送）、运行中发送 + 独立停止按钮
  （stop barrier 状态）、附件（Picker + `/v1/files`）、「等待引导当前任务…」、服务端降级回队列并保序。
- **审批**：decision 卡（问题/选项/推荐/剩余时间/超时/取消），一键作答后卡片变为 `answered`，
  同一卡片提交中禁用、重复提交幂等。多题决策（`questions[]`）逐题锁定、显示 `remaining`，
  可按题作答/跳过（`skip` 按钮受 `decision.skip` 能力门控制，审批类/禁止跳过的题不出现）；
  `decision.batchClarify` 控制批量卡面。
- **连接**：header 与侧栏显示连接状态；断线重连中显示 `after` 游标；fixture 提供「断线演示」
  验证缺口补发与去重。
- **通知**：web 构建通过 `host.js` 的 `keel.notify` 在审批到达时发系统通知（需权限）；
  非 web 宿主自动 no-op。

## 任务面（change keel-board-v1 Phase 2）

「02 任务」是 board 的唯一任务面；旧 superagent 看板已删除（`/superagent` 是 404 下线页，
不重定向），web 与 TUI 共用同一份 TSX。

- **路由与入口**：`/board`（队列）、`/board/:taskId`（任务线程）、`/board/sync`、`/board/automation`；
  主导航「任务」在 `board.read` 或迁移期 `task.read` 下显示，命令面板「打开任务队列」同语义。
  只有 `task.read` 的账号进入迁移说明页；两者都无则 404 且不显示 02 入口。
- **数据面**：`src/data/board.ts` 是唯一状态源：归一化缓存（channels/messages/threads/tasks/
  actors/labels/needs/claims）、`GET /v1/board/tasks` + `/messages/{id}` 分页、SSE
  `/v1/board/events`（`Last-Event-ID` 优先、游标去重、隐藏事件只推进游标）、断线指数重连后重读
  当前页/线程。`board-wire.ts` 只解析服务端视图，不在客户端 fold 账本。
- **写**：任务写用 `epoch`/`token` 围栏；回复写携带 `If-Revision`（根消息 revision）。token
  只存内存（不用 localStorage），刷新后显示「认领凭据不在本标签页」并提供 takeover / 收回认领
  （由服务端 `moves` 决定）。写前有乐观视图，失败按原任务回滚并保留服务器错误码；实时事件已推进
  的状态不会被旧响应覆盖。同一条草稿/表单重试复用稳定幂等键，成功后丢弃。
- **动作**：任务卡只渲染 TaskView `moves`；未知 move 忽略；缺失 `moves` 即只读。认领、续租、
  释放、完成、失败、阻塞、解除、重开、指派、改依赖、取消、回答都有二次确认与后果文案。
- **归档**：归档任务由服务端 `board.archived=true` 标签过滤（board 没有 `archived` 查询
  参数）；客户端同时校验 `TaskView.archived`，分页由服务端完成。
- **五态**：队列/任务/同步/自动化各自 loading/empty/error/permission/success；空态分「没有打开
  任务 / 筛选无结果 / 无可读频道 / 无归档」，错误保留筛选与已加载内容；404/403/board_disabled
  分开呈现。五态由 `src/screens/board/harness.tsx` 在真实组件树里驱动。
- **实时与租约**：SSE 四态 badge（实时/连接中/重连中/离线）+ 最后可见事件时间；租约每秒本地重算，
  <60s 警告、到点按 ready 呈现并显示「租约已到期」。
- **同步/自动化**：`board.manage` 才显示；entries、inbox/outbox depth、死信、出站失败、重试、
  watcher/schedule 启停、权限被回收自动停发；凭据取 `/v1/board/sync/credentials`，路由只显示不编辑。
  后端尚未提供的 targets/lag/24h 明确显示「未知」，不伪造成功数据。
- **主题**：shadcn 官方组件 + solid-glass/主题令牌 + lucide 单色；状态有图标、文字、颜色三通道；
  390/768/1024/1440 用同一断点，手机 44px、无横向溢出。
- **验证**：`src/data/board.test.ts`（缓存/游标/租约/筛选/moves/回滚/权限）、
  `src/screens/board/board.tui.test.tsx`（队列/任务/claim-lost/回复/同步/自动化/五态/390），
  以及 `scripts/board-phase2-ui-evidence.mjs` 生成的真实 web 截图与 HTML 报告。

## 设置页与会话模型选择（change keel-model-settings）

**设置是独立的面**：路由 `/settings`（深链直达，`keel serve` 的 SPA 回退把页面交给客户端，
客户端 boot 时经 `host.js` 的 `keel.route` 读 `location.pathname` 决定 shell；`keel.navigate`
把应用内路由写回地址栏，浏览器前进/后退经 `popstate` → `keel.route` 事件跟随）。
非 web 宿主（TUI/桌面/测试）没有 URL，路由留在应用内。入口：会话列表 header 的齿轮与
底部「设置」入口；返回「工作区」按钮回到工作区，**原会话保持打开**（store 跨 shell 切换持有
`activeId`/engine，narrow 布局的屏幕位也保留）。

设置页的分区（同一套 primitives/theme，不引入第二套组件体系）：

- **模型接入**：两级结构。第一级＝「当前默认模型」卡（provider / 模型 / 思考档 / 来源与版本，
  右侧只有「更换」「刷新」）＋ 一个 Provider 一张卡（显示名、已配置/未配置/不可用徽标、
  模型 chips、右下「配置」）；空态给「添加 Provider」引导。第二级＝点「配置」打开的 Dialog，
  只编辑这一个 Provider（接口协议 / 服务地址 / 凭据引用 `${NAME}`·`env:NAME`·`secret:NAME` /
  模型列表可增删；保存并生效 / 取消 / 删除该 Provider 二次确认）。原始 JSON 降到卡片列表
  底部的「高级」折叠（默认收起，直接编辑整份配置，保存后立即生效）。
  保存 PUT 整份文档（带 `expectedRevision`）：400 的 `issues` 按字段路径原样列出，409 给出
  「文档已被其它写入更新 + 当前 revision」并给刷新入口；成功后显示新 revision 并刷新
  `/v1/providers` + `/v1/models`。
- **密钥**：`GET /v1/settings/secrets` 只返回名字与创建/更新时间；写入/覆盖（值输入框 masked，
  保存后清空，值永不回显、不进列表）；两步删除确认；`available:false` 时显示服务端 `reason`
  禁用表单（永不回退明文）。
- **插件**：`GET /v1/plugins`（generation、插件状态/版本/provides/requires/tools/hooks/triggers/
  diagnostics/启停时间、hook 统计、工具清单）与 `GET /v1/triggers`（计划、启停、次数、上次结果）；
  每个触发器有「触发」按钮（`POST /v1/triggers/{id}/fire`，manual 来源），结果显示/错误原样呈现；
  明示「插件在启动时装载，这里看状态与控制触发，不做代码级配置」。

**会话内模型选择器**：会话 header 的 chip 显示本会话的模型（与租户默认分开显示；未选择时显示
租户默认）；弹层列出 `/v1/models` 中 `selectable` 的模型（按 provider 分组）与思考档，可一键
「恢复默认」。选择是**输入事实**：之后每条 `POST /v1/sessions/{id}/input` 带
`selection:{providerId,modelId,reasoningLevel?}`（`HttpCommands.send/sendWithAttachments` 的
`SendOptions`），不写租户文档；清除选择后输入不再带该字段（服务端回租户默认）。

## QA 产物

- `qa/screens/*.png`：headless Chrome 截取的 21 个关键状态（列表/对话/工具卡/引导等待+发送/停止中/
  已停止/压缩/partial 流式/重连/搜索/新建/删除确认/浅色/移动端列表与对话）。
- `qa/tui/*.png|txt`：`nsh test --target tui` 的 in-memory terminal cell dump 经
  `qa/tui-render.mjs` 渲染的 6 个终端状态（列表/审批/已作答/对话/引导等待/已停止）。
- `qa/tui-test.log`：TUI 测试 5/5 通过的日志；`qa/tui-run.log`：真实 `nsh run --target tui`
  在 120×40 PTY 中的启动日志。
- 重新生成：
  ```bash
  nsh package --target web -o dist/web/keel
  (cd dist/web/keel/Keel && python3 -m http.server 13680 --bind 127.0.0.1)
  NODE_PATH=<含 playwright-core 的 node_modules> node qa/screenshot.mjs
  nsh test --target tui
  NODE_PATH=<同上> node qa/tui-render.mjs
  ```

## 已知限制 / 待向 NSH 作者提

1. **keel 发布流水线不带 TUI 产物（本仓缺口，不是 NSH 限制）**：NSH 0.9 起
   `nsh package --target tui` 已可产出终端宿主目录与 `.tar.gz`；是 keel 的发布流水线目前仍不构建
   TUI 产物，所以 `keel tui` 走开发宿主（`nsh run --target tui`）或按官方 `nsh-platform-tui` 嵌入。
   补齐 `tui` 打包属于 keel 自己的任务，不需要上游提供新能力。
2. **web 产物目录多一层**：`nsh package --target web -o dist/web/keel` 实际输出
   `dist/web/keel/Keel/`；本仓按此部署，若能让 `-o` 直接作为站点根更符合直觉。
3. **TUI 截图不是位图**：`app.screenshot` 在 `--target tui` 下返回 `nsh-tui-cells` JSON（终端 cell），
   不是 PNG；本仓 `qa/tui-render.mjs` 自行渲染。建议文档化该格式或提供位图。
4. **Web Push / service worker**：`nsh package --target web` 没有公开自定义 service worker/public 文件的
   入口，本仓只做 host 通知；真正的 Web Push 需官方支持。
5. **`nsh test --target tui` 的终端尺寸不可配**（观测 49×53 cells）；窄终端适配已做，但不能模拟宽终端。
6. **`List alignment="bottom"` 只在 nightly**：发布版 0.3.0 缺失（本仓已用 0.6.0 nightly）。
7. **自定义组件的 `testID` 透传**：经 `Press` 包装后 `id:` 选择器找不到（`Input` 直接使用正常），
   本仓测试改用 `label:`；若为官方 bug 建议修复，否则请在文档说明限制。

### nsh-testing 0.9.0 / wasm32（fixed in nsh 0.10.0）

0.9.0 的 `nsh-testing` 在 wasm32 上缺少 `Screen::chain`（上游 longbridge/nsh#5348），
冷 cargo 缓存会让 web 测试宿主构建报 E0599。nsh 0.10.0 固定 `nsh-testing 0.10.0` 并包含
上游 #5115 的修复，CI 的 web gate 不再需要临时 patch 脚本。

## 后端契约缺口（本地客户端已按宽容形状处理）

- `GET /v1/sessions` 的 spec 只要求 `sessionId/createdAt/updatedAt/lastSeq/runStatus/lastMessageAt`，
  没有标题/摘要；客户端在缺失时用 `GET /v1/sessions/{id}/events` 尾部事件补全（最多前 12 个会话）。
- `DELETE /v1/sessions/{id}` 不在 agent-api spec / 现有 runtime 路由中；客户端已接，服务端未提供时
  会在 UI 显示删除失败，不吞错。
- `decision` 事件 payload 未在 spec 定形；客户端接受 `decisionId|id`、`question|prompt|title`、
  `options[{optionId|id,label|title,description}]`、`questions[]`、`answers`、`remaining`、
  `skipAllowed`、`recommendation`、`status`、`answer`（含 `skipped`）、`timeoutAt|expiresAt`；
  多题中间态用 `decision.question_answered` 帧，末题仍为 `decision.answered`。
- partial 帧未定形；客户端假设 SSE `event: partial`，`data` 为 `{text, turnId?}` 的**累计**文本
  （若服务端发 delta，需要一行适配）。
- 附件不在冻结的 `SurfaceCommands.send` / `InputView` 中；客户端以 `attachments` 扩展字段发送，
  并在 UI 侧按 requestId 索引展示。若核心/协议定形，改 `HttpCommands.sendWithAttachments` 一处即可。
- `/v1/sessions` 与 `/v1/capabilities` 之外的扩展面（plugins/triggers）本期 UI 未消费。

## 本地打包提示

`scripts/package-native.sh` 与 `scripts/native-client-package` 都只从 `PATH` 找 `nsh`
（不再 prepend `$HOME/.nsh/bin`）。本机新装 nsh 后，`https://nsh.dev/install.sh` 只**打印**
一行 `export PATH="<bin>:$PATH"`，它不写任何 shell profile——所以要自己把那一行加进
`~/.zshrc` / `~/.bashrc`，或只对本次会话执行它；否则工具会在解析 `nsh` 时失败。

Windows 原生客户端由纯 Go 的 `scripts/native-client-package` 打包（issue #245）：

```
go run ./scripts/native-client-package package [out-dir] [zip-path]
```

它依次解析 host、安装固定 toolchain、断言 nsh 0.11.x、加 MSVC target 与 `llvm-tools`、
缺则安装 cargo-xwin、以固定 toolchain 环境执行 `nsh package --target windows`，然后归档并校验。
整条链一个 argv 一个工具，不依赖 `bash`/`sh`、`zip`/`unzip`/`grep` 或 Git for Windows：
Windows pool 上 `bash` 解析到 WSL stub（甚至没有 bash）也能出包。

## 多语言门禁（i18n lint · issue #671）

`web/locales/en.json` 与 `web/locales/zh-CN.json` 是两套扁平 key 的 catalog，界面文案一律
`t("key")`（`nsh/i18n`）渲染。`scripts/i18n-lint.mjs` 把「一边有、一边没有」和「硬编码
中文 / 硬编码英文」做成静态门禁，CI 的 `gates` job 在 `i18n lint` 步骤运行：

```bash
node scripts/i18n-lint.mjs --self-test      # 内存夹具：每条规则命中 + 干净夹具通过 + ratchet 负例
node scripts/i18n-lint.test.mjs             # 真实 CLI 夹具：每条规则必须对坏夹具 exit 1，对好夹具 exit 0
node scripts/i18n-lint.mjs --web web        # 扫当前树，与 baseline 比对
node scripts/i18n-lint.mjs --web web --json # 机器可读输出（计数、fresh、豁免、动态 key）
```

门禁检查（规则 id 即输出里的 `[rule]`）：

- **catalog 一致**：`catalog-missing-in-en` / `catalog-missing-in-zh`（只在一侧存在的 key，
  定位到文件与行）、`catalog-duplicate`（重复 key，`JSON.parse` 会静默取最后一个）、
  `catalog-empty`（空串）、`catalog-placeholder`（`%{name}` 参数集不一致）、
  `catalog-identical`（两语言值完全相同且含英文单词：**warning**，可用 allowlist 豁免，不失败）。
- **`t()` / `tCount()` key**：字面量 key 必须存在于两套 catalog（`unknown-key`）；
  `labelKey` / `descriptionKey` 等翻译键字段的字面量也检查（`key-field-unknown`）。
  模板/表达式 key（`` t(`x.${k}`) ``、`t(key)`）无法静态判定：按计数豁免
  （`dynamic t() skipped N`）并在 `--json` 的 `dynamicCalls` 列出；可在调用处上一行或本行写
  `// i18n-lint-dynamic-key <原因>` 显式记录并转为已标记豁免。
- **硬编码中文（`hardcoded-zh`）**：产品源码（`web/src/**`、`web/App.tsx`）里任何含汉字的
  字符串字面量或 JSX 文本节点都是违规——属性、对象字段、返回标签、模板片段、传给函数渲染的
  文案一视同仁。仅 CJK 标点（`、` `。` 等）构成的连接/切分字面量不算。`console.*` 日志是
  结构性豁免（计数）。
- **硬编码英文（`hardcoded-en`）**：只在文位判定——JSX 文本节点、文本类属性/对象字段
  （`label` `title` `description` `placeholder` `accessibilityLabel` `hint` `error` `text`
  `message` 等，完整表在脚本头 `TEXT_PROPS`）、文本子表达式、`flash`/`toast`/`notify`/
  `copyText` 的实参、label 风格映射表（`*_LABEL`/`*Label`/`*Text`…）里的自然语言。标识符
  （camelCase/snake_case/kebab/CAPS）、点分 key、URL/路径、`%{…}` 占位符、CSS 值不是文案；
  markdown/HTML/JSON/config 片段是结构性豁免（计数）。

**写代码时**：新增用户可见文案先在 `en.json` 与 `zh-CN.json` 同时加 key，再 `t("key")`；
不要把文案塞进 `store.flash({ text: "…" })` 之外的自制函数而不走 `t()`。

**豁免**（每条都计数并在输出里打印）：

- **只有 `hardcoded-zh` / `hardcoded-en`（以及不失败的 `catalog-identical` warning）可豁免**：
  catalog 一致（缺 key / 重复 / 空值 / 占位符）、`unknown-key`、`key-field-unknown` 与 marker
  错误**永不可豁免、永不入 baseline**，行内 marker 和 allowlist 都遮不住。
- 行内：违规行或上一行写 `// i18n-lint-ignore <原因>`；无原因的 marker 本身是违规
  （`exemption-without-reason`）。
- `scripts/i18n-allowlist.json`：`{ file, rule, match?, key?, reason }`；`file` 可为文件路径或
  目录 glob（`web/src/…/**`），`match` 是对命中文案的正则。缺 `reason` 的条目不生效且报
  `allowlist-entry-without-reason`；未知 `rule` 或 `rule` 不在可豁免集合内报
  `allowlist-entry-invalid`。当前 allowlist：`open-intelligent/catalog/**` 拆成两条显式规则
  `hardcoded-zh`（69）与 `hardcoded-en`（452）（组件目录演示路由，上游演示文案，见 change
  `keel-i18n-lint` design.md §D2，不用通配符，因此该目录里的 unknown-key 等仍会失败）、
  产品名/品牌名（Slack/Linear/Chat SDK/Keel/Open Intelligent/Stat；7 条），合计 528 条匹配。

**存量 ratchet**：`scripts/i18n-baseline.json` 只记录 `hardcoded-zh` / `hardcoded-en` 的存量
（当前 2911 条：2895 中文 + 16 英文；pre-allowlist 原始扫描 3439 = 2964 中文 + 475 英文）。条目是 `[fingerprint, detail]`，fingerprint 不含行号
（`rule|file|sha1(归一化文案)[0..12]`，同文件同文案按出现顺序加 `-2`、`-3` 后缀）。存量通过、
任何新 fingerprint 失败；修掉存量后跑 `node scripts/i18n-lint.mjs --web web --update-baseline`
收紧并打印 `+/-`。`maxViolations` 必须等于 `entries.length`；`--max-violations N` 只能
收紧（更小）不能放宽，高于 `maxViolations` 直接 exit 2；手改 `maxViolations` 与条目数不符也
exit 2。catalog 不一致、未知 key 与 marker 错误 **永不入 baseline、永不可豁免**，永远失败。

`--web <dir>` 而不带 `--baseline` / `--allowlist` 时，两者默认取该被扫目录旁的
`<dir>/../scripts/i18n-baseline.json` 与 `i18n-allowlist.json`（默认 `--web web` 即本仓
`scripts/`）：扫另一个 checkout 不会读/改写本仓的 baseline。

扫描面：`web/src/**` 与 `web/App.tsx`，排除测试/harness/fixture/evidence/preview 宿主、
`web/src/ui/kit/test/**`、`*-test-helpers.ts` 与 vendored `web/src/open-intelligent/ui/**`；
`web/kit/**` 是独立 gallery app，不在产品客户端扫描面内。

## 流式滑动窗口（issue #681）

会话历史不再使用固定 500-turn 窗口，而是**流式智能滑动窗口**：首屏只加载最近 100 个 turn
（`GET /v1/sessions/{id}/events/range?turns=100`，SSE 分页，末帧 `event: range` 带
`nextBeforeSeq/nextAfterSeq/hasOlder/hasNewer/firstOrdinal/lastOrdinal`）；列表头尾挂载 `conversation-sentinel-head` /
`conversation-sentinel-tail` 哨兵行，哨兵在视口内（NSH `List` 原生 `onViewableItemsChange`，
`onScroll` 行高回退判定）即加载下 100 turn，离开视口停、再次进入再触发。保留滑动窗口 300 turn；
`core.ts` 的附件/工具结果索引按保留 turn 的 seq 区间（而非 watermark）随窗口驱逐，开放 tail
跨 gap 保留时同样有界；保留内存与窗口大小成正比而非会话长度。后端分页扫描与协议细节见
`docs/CHAT-SURFACE.md` §10。

## 应用图标（issue #702，Vitro）

应用图标（`web/icon.png`）由 Vitro 的 Liquid Glass 图标源 `design/app-icon/keel.icon` 经
`design/app-icon/build.sh` 导出（1024 squircle + 透明角，8-bit sRGB RGBA）；`scripts/keel-brand.mjs`
只负责扁平矢量标记（`assets/brand/keel-*.svg`、`assets/tray-star.svg`、`favicon.svg`）、
16/24/32 标记 PNG 与 `assets/brand/manifest.json`。`web/icon.png` 是唯一被 NSH 读取的应用图标源
（macOS `AppIcon.icns`、Windows `Keel.exe` 16–64 DIB + 256 PNG、Linux PNG、web favicon），
Windows 同时保留 macOS 风格的 squircle 透明角；外层 Go `keel.exe` 图标来自
`cmd/keel/rsrc_windows_amd64.syso`（`go run ./scripts/gen-win-icon` 从 `web/icon.png` 重生成）。
细节见 `design/app-icon/README.md`，证据见 `design/app-icon-vitro/`。
