# Tasks: keel-web-test-baseline

> 基线：`origin/main` @ `562bb869`。本机（macOS arm64，nsh 0.9.0）复现：
> `cd web && nsh test --target tui` → **960 tests, 937 passed, 21 failed, 2 skipped (21m10s)**。
> issue #138 记录的 23/26 是不同宿主 locale 下的计数；本 change 以本机复现名单为准。

## 1. 基线与名单

- [x] 1.1 在 `task/keel-web-baseline` 工作树复现全量 TUI 套件，保存 failure 名称、计数与耗时
      （`/tmp/keel-baseline-before.log` → `evidence/before.txt`）。
- [x] 1.2 按类别归因：locale 4 · TUI 几何 6（table 3 + resizable 3）· i18n 3 ·
      插件 top-band 1 · 陈旧 blocked 1 · headless-only 6。没有产品功能失败。
      验证：见 §1 名单与各条的 targeted run。

## 2. locale 单一来源

- [x] 2.1 `permission-catalog.ts` 的 `scopeDisabledReason` 改走
      `identity.groups.scopeTenantOnly` / `scopeUnsupported` / `cannotGrant` /
      `maxHeld`；`maxHeld` 与两个 scope 句子在 en/zh-CN 都补齐。
      验证：`nsh test src/data/identity-access.test.ts` 3/3。
- [x] 2.2 `shares.ts` 的 `relationLabel` 改走 `share.relation.viewer/editor`；两语言补齐。
      验证：`nsh test src/data/shares.test.ts` 2/2。
- [x] 2.3 两个单元测试的期望值改读 `t(key)`（与实现同一张表），不写死中/英字面量。
- [x] 2.4 `share.tui.test.tsx` 显式以 zh-CN 打开并 `afterEach setLocale(null)`；
      不再依赖宿主 locale（中文宿主通过、英文宿主失败）。
      验证：`nsh test --target tui src/screens/share.tui.test.tsx` 3/3。
- [x] 2.5 `i18n-english.tui.test.tsx` 的 shell chrome 过滤按**系统栏动作自身 testID**计数
      （`id:system-bar-* >> text:<label>`），不再按字符串全局删除；同一字符串出现在
      ChapterRail/交付面时仍然计入。新增负向用例：无 chrome 计数的 `设置` 必失败、chrome
      计数 1 但出现两次仍失败、恰好一次才放行。
      验证：`nsh test --target tui src/screens/books/i18n-english.tui.test.tsx` 8/8。

## 3. TUI 几何

- [x] 3.1 `table-geometry.tui.test.tsx` 的可访问名对齐当前树：头像为 `image`，不进入 cell
      name；bot/team/account/group 四个名字改为 `客服一号 …` / `客服团队 …` / `李娜 lina` /
      `客服组`。没有删除任何对齐断言。
      验证：`nsh test --target tui src/screens/books/table-geometry.tui.test.tsx` 3/3。
- [x] 3.2 `resizable.tsx` 新增 `paneSeparatorLayoutPx()`：TUI 的 native handle 在流内 8px，
      web/desktop 1px；`ResizablePane` 用它预留每个边界。
      验证：768 左栏 168、二级 264、主区 320；1440 左 208/二级 264/右 560。
- [x] 3.3 TUI 的 native drag 不挂 drawn band，pointer latch 不可用；同视口（`lastViewportPx`
      未变）的 `onResize` 视为用户拖动并持久化，断点挤压仍不持久化。
      验证：`container: a drag commits the width and persists it` 通过且 storage 写入 248。
- [x] 3.4 存储宽度在 TUI 8px 网格取整：260 的提交读数仍是 260，绘制盒 256；测试同时断言
      两者，其余 clamp（320 / 168）不变。
      验证：`resizable-pane.test.tsx` 10/10。
- [x] 3.5 约束断点挤压不写存储：TUI 不支持 `app.setViewport`（终端尺寸由 `open` 固定），
      因此用固定视口复现——768 下 stored 320 被 clamp 成 168（读数 `168|264|0`），
      `storage` 仍是 `320`；默认 1280/768 不新增 key。与 3.3 的正向 drag 持久化互为对照。
      验证：`container: a constrained breakpoint squeeze leaves storage unchanged`。
- [x] 3.6 kit registry 随新导出重生成（`cd web && node kit/gen-registry.mjs`）：
      `exported 252 (unlisted 172)`，`kit-registry.generated.tsx` 与生成器一致。
      验证：`node web/kit/gen-registry.mjs` 后 `git diff --exit-code` 无差异。

## 4. 系统栏与插件 slot

- [x] 4.1 终端窄屏（`platform.idiom === "terminal" && isMobile()`）的系统栏文字动作使用紧凑
      横向 padding；390 下 top-band 槽从 24px 增至 80px，`W12 插件条` 恢复渲染。
      web 手机的 44px 触控目标不变。
      验证：`nsh test --target tui src/plugins/slots.tui.test.tsx` 3/3。
- [x] 4.2 `system-bar.test.tsx` 的 `modules` 用例在 target 运行下断言
      `ERR_NSH_TEST_UNSUPPORTED`（nsh 的 headless-only 契约），浏览器宿主用例按宿主断言
      12px（headless）/16px（TUI `TitleBar` inset）；没有假绿（0ms 但确有断言）。
      验证：TUI 7/7，headless 7/7。

## 5. 陈旧事实与 flaky

- [x] 5.1 inventory：`CATALOG_ENTRIES.length === PORTED_ENTRIES.length`（55/55 ported 后
      `+3` blocked 不再存在）。
      验证：`nsh test src/open-intelligent/catalog/inventory.test.ts` 2/2。
- [x] 5.2 Open Intelligent TUI 目录断言 files 三个名字、`55 / 55 ported`、无 `(blocked)`。
      验证：`nsh test --target tui src/screens/open-intelligent.tui.test.tsx` 6/6。
- [x] 5.3 `realtime.test.tsx` 的 `host.handlers` 能力只探测一次并缓存；每个用例只打开一次
      app，去掉每例一次被拒的 engine。
      验证：TUI 8/8 连续绿（每次 12/12），headless 8/8 连续绿；无 retry。

## 6. 证据与门

- [x] 6.1 `cd web && nsh check`：退出码 0，无诊断。
- [x] 6.2 全量 `cd web && nsh test --target tui`：962 tests，960 passed / 0 failed / 2 skipped
      （20m59s，EXIT=0；基线 960 个 + 本 change 新增 2 个 P2 回归用例）；after 日志与计数写入
      `evidence/after.txt`。
- [x] 6.3 `cd web && KIT_SHOTS_DIR=/tmp/keel-kit-gate-138 bash ../scripts/kit-gate.sh`：
      registry / ui-alignment / table-columns / size / icon / imports / check-web / check-kit /
      tui-web / package-kit / 三个 viewport 的 probe 与 coverage 全部 PASS；
      `tui-web` 960 tests / 958 passed / 0 failed / 2 skipped，`kit-gate: PASS`，EXIT=0。
      kit gate 跑在产品代码提交 `4e6bc5ef`；P2 提交只改测试与 evidence，新增的 2 个用例由
      6.2 的 962-test 全量 run 覆盖。
- [x] 6.4 `openspec validate keel-web-test-baseline --strict` 通过。
- [x] 6.5 提交、推送、开 PR（引用 #138），不合并；正文含 before/after 计数、命令与失败名单。
