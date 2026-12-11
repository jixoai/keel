# Proposal: keel-web-test-baseline

> 立项：2026-12-12（issue #138）。基线：`origin/main` @ `562bb869`（v0.16.0 之后，
> #205 已合并）。消费方：web/TUI 客户端的本地与 CI 测试门。

## Why

`cd web && nsh test --target tui` 在 `origin/main` 上不是零失败：本机复现为
**960 tests / 937 passed / 21 failed / 2 skipped（21m10s）**。失败不是产品回归，而是
测试与宿主事实脱节：

- **locale 来源分叉**：`shares.test.ts`、`identity-access.test.ts` 断言中文，headless
  运行时解析为 en；`scopeDisabledReason` 与 `relationLabel` 又把中文写死在实现里，en
  界面出现「最高 Team」这类半翻译。
- **TUI 几何/宿主事实**：`table-geometry` 的选择器仍带旧的头像文本（`客 客服一号 …`），
  而 TUI 的头像现在是 `image` 节点、不进入 cell 的可访问名；`resizable-pane` 仍按
  web 的 1px splitter 与任意宽度断言，TUI 实际按 8px 原生 handle 与 8px 单元格网格布局。
- **陈旧事实**：Open Intelligent 已 55/55 ported，但 inventory 仍断言 `+3` blocked、
  TUI 目录仍等 `FileInput (blocked)`。
- **headless-only 测试混入 target**：`system-bar.test.tsx` 用 `modules` 伪造
  `nsh/desktop`，`nsh test --target tui` 按契约拒绝 `modules`，5 个用例必失败；浏览器宿主
  用例在 TUI 下又多出 `TitleBar` 自己的 4px inset。
- **插件 top-band 在 390 被系统栏挤没**：终端六个文字动作占 320px，插件槽只剩 24px，
  `W12 插件条` 不渲染，违反 `client-shell`「插件 top-band 贡献 MUST 继续渲染在系统栏内」。
- **flaky realtime**：每个用例先带 `host.handlers` 打开一次（TUI 必拒），再打开一次；
  失败引擎是该文件唯一的非确定性资源路径。

没有零失败门，`#199`（把 web 测试接入 CI）无法落地；本地也只能按文件跑并按名单对照基线。

## What Changes

- **locale 单一来源**
  - 生产实现补 key：`scopeDisabledReason` 的 tenant-only / unsupported / max-held 三种句子，
    `relationLabel` 的 viewer/editor；`identity.groups.cannotGrant` 复用已有 key。
  - 测试用 `t(key)` 读同一张表（`shares.test.ts`、`identity-access.test.ts`），不再写死中文；
    `share.tui.test.tsx` 显式以 zh-CN 打开（它断言的是中文界面）。
  - English 守卫不再按字符串全局删除系统栏 chrome：每个终端短标签只在它自己的
    `id:system-bar-*` 动作节点内按渲染次数扣除；ChapterRail `shell.settings` 或任何其他位置的
    同名「设置」仍会失败。负向用例覆盖 0 次、1 次 chrome + 1 个重复、恰好 1 次三种情况
    （`i18n-english.tui.test.tsx`）。
- **TUI 几何按宿主事实断言**
  - `table-geometry.tui.test.tsx` 改用当前可访问名：头像 `image` 不进入 cell name
    （`客服一号 …`、`客服团队 …`、`李娜 lina`、`客服组`）。
  - `resizable-pane` 新增 `paneSeparatorLayoutPx()`：TUI 的 native handle 在流内占 8px，
    web/desktop 仍是 1px；range 预留 8px 后 768 的左栏为 168、主区保 320 下限。
  - TUI 不挂载 drawn band，pointer latch 不生效；同视口下的 `onResize` 视为用户拖动并持久化，
    视口变化（断点挤压）仍不写存储。
  - 存储宽度经 TUI 8px 网格取整（260 → 绘制 256，提交值仍 260）；测试同时断言提交读数与
    绘制盒，不把宿主取整当成产品丢值。
- **系统栏在 390 给插件槽留空间**：终端窄屏下六个文字动作改用紧凑横向 padding；插件
  top-band 在 390 仍渲染（`W12 插件条` 可见），web 手机的 44px 触控目标不变。
- **陈旧的 blocked 事实**：inventory 改为 `CATALOG_ENTRIES.length === PORTED_ENTRIES.length`；
  Open Intelligent TUI 目录断言 `55 / 55 ported`、files 三个名字可见且无 `(blocked)`。
- **headless-only 用例**：`system-bar.test.tsx` 的 `modules` 用例在目标运行下断言
  `ERR_NSH_TEST_UNSUPPORTED`（nsh 的明确契约），浏览器宿主用例按宿主断言 12/16px gutter；
  TUI 系统栏行为仍由 `system-bar.tui.test.tsx` 覆盖。
- **realtime 去抖**：`host.handlers` 能力只探测一次并缓存；每个用例只打开一次 app。

**不做**：不改 `.github/workflows/ci.yml`（#199 单独落地）；不引入 allowed-failures 名单；
不把几何断言降级为「无断言」；不改 `nsh.json`/nsh 版本。

## Capabilities

### New Capabilities

- `web-test-baseline`: web/TUI 测试门的零失败、locale 单一来源、TUI 几何语义化与异步确定性。

### Modified Capabilities

（无。`localization` 已有的「new strings keyed」要求由本 change 补齐实现；`client-shell`
的 390 无溢出与 top-band 渲染要求不变，本 change 修复实现。）

## Impact

- `web/src/data/permission-catalog.ts`、`web/src/data/shares.ts`
- `web/locales/{en,zh-CN}.json`
- `web/src/data/{shares,identity-access,identity-stream}.test.ts`
- `web/src/screens/books/{i18n-english,table-geometry}.tui.test.tsx`
- `web/src/screens/{share.tui,system-bar}.test.tsx`、`web/src/screens/system-bar.tsx`
- `web/src/screens/open-intelligent.tui.test.tsx`
- `web/src/open-intelligent/catalog/inventory.test.ts`
- `web/src/ui/kit/layout/{resizable,resizable-pane}.tsx`、`resizable-pane.test.tsx`
- `web/kit/kit-registry.generated.tsx`（新增 `paneSeparatorLayoutPx` 的 kit 导出登记）
- `web/realtime.test.tsx`
- 不改：Go 服务、`cmd/keel`、web 打包产物、CI workflow。
