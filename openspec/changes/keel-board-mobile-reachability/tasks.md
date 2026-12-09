# Tasks: keel-board-mobile-reachability

> 全部条目在 head `9d8a28bd` 之后的本轮修复中完成；最终 head 与证据见 PR #97。
> 验证命令均在 `web/` 下执行（除非另注）。

## 1. 代码

- [x] 1.1 `sync.tsx`：≤767 出站失败行改成两段——说明（`flex:1` + `minWidth:0`，可换行）
      在上，右侧对齐的 `重试` 动作行在下；≥768 保持单行内联。给失败行/消息/说明/重试
      加 testID，保留 `重试出站失败 814` 的 accessibilityLabel。
      验证：`board.web.test.tsx › WEB: 390 同步…`；geometry JSON
      `evidence/after-sync-390.json`。
- [x] 1.2 `sync.tsx`：卡片内 nowrap 文本/行补 `minWidth:0` + `flexShrink:1`；Metric 容器
      与值补 `maxWidth:"100%"` / `flexShrink:1` / `minWidth:0`，320 长句在卡内换行。
      验证：`WEB: 320 同步…`；`evidence/after-1280.json` 的 1280 lag 仍为单行。
- [x] 1.3 `queue.tsx` + `tabs.tsx`：kit `Tabs` 增加 `wrap`；≤767 用两行 wrap tabs，
      `全部` 可见可点；≥768 保持单行 `ScrollArea` + `reveal`。
      验证：`WEB: 390 队列…`；`evidence/after-queue-390.json`。
- [x] 1.4 `tabs.tsx` + `queue.tsx`：`Tab underline`（选中时 2px 前景色线，testID
      `<tab>-underline`）与 `selected` 托盘令牌一起标示选中；桌面不渲染。
      验证：下划线 `backgroundColor="#d4d4d4ff"`，390 几何 `w=36,h=2`；1280
      `underline=false`。

## 2. 回归保护（web target）

- [x] 2.1 新增 `web/src/screens/board/board.web.test.tsx`，只在 `nsh test --target web`
      做真实 390×844 视口的 `layout()`/`clipped` 断言；非 web target 通过
      `view.forward()` 探测返回，且只吞 `ERR_NSH_TEST_UNSUPPORTED`，其它错误重新抛出。
      验证：`nsh test --target web src/screens/board/board.web.test.tsx` 4/4。
- [x] 2.2 突变 1：用 PR base `120820ac` 的 `sync.tsx` 恢复单行失败行 →
      `expected 531 to be less than or equal to 378`（`retry right=531,clipped=true`）；
      恢复后绿。命令与结果记入 PR 描述。
- [x] 2.3 突变 2：只去掉手机分支 `Tabs` 的 `wrap` → `expected 400 to be less than or
      equal to 390`（`已完成 right=400`，`已失败/已取消/全部` 无布局）；恢复后绿。
- [x] 2.4 收紧断言：390 队列 tab `right <= right(tablist)`；390 同步
      error/retry `right <= right(scroll)`；320 lag `right <= right(card)`；下划线
      `width > 0`。验证：web 4/4。
- [x] 2.5 `board.tui.test.tsx` 两条 390 用例标注为 TUI smoke：终端宿主会折行/压窄，
      真实裁切由 web 文件守护。验证：`nsh test --target tui
      src/screens/board/board.tui.test.tsx` 14/14。

## 3. 门禁与文档

- [x] 3.1 `scripts/board-phase2-gates.sh` 增加 `board-mobile-web` gate：
      `nsh test --target web src/screens/board/board.web.test.tsx`（在 `nsh check` 之后、
      full TUI 之前；日志 `board-mobile-web.log`）。`EXPECTED_TUI_TESTS` 与失败判定保持
      原语义不变：full-TUI 在 base 与 head 均有 15 条同名既有失败（见 PR #97 描述与
      `nsh test --target tui --junit`），该 gate 的 count/clean-run 断言属独立 follow-up，
      不由本 PR 改绿。
      CI 无 nsh，不跑该 gate；PR 描述写明位置与这一事实。
- [x] 3.2 `web/README.md` 写明：默认 headless 与 `--target tui` 下 `board.web.test.tsx`
      是空断言（4/4 绿不代表裁切通过），真实裁切门禁是 `--target web`。
- [x] 3.3 `nsh check` 0 errors；`node scripts/ui-alignment.mjs --self-test --web web`
      self-test PASS + clean。
- [x] 3.4 `openspec validate keel-board-mobile-reachability --strict` 通过。

## 4. 证据（提交在 evidence/）

- [x] 4.1 before/after 几何 JSON：`before-sync-390.json`、`after-sync-390.json`、
      `before-queue-390.json`、`after-queue-390.json`、`base-1280.json`、
      `after-1280.json`。
- [x] 4.2 关键截图：`before-sync-390.png`、`after-sync-390.png`、
      `after-queue-390.png`、`after-queue-390-tabs.png`；1280 tab 区
      `base-queue-1280-tabs.png` / `after-queue-1280-tabs.png`。
- [x] 4.3 `evidence/README.md` 记录采集命令、before/after 定义，以及 1280 tab 区的
      「像素字节 sha256（`39c30b29e425e073`）≠ PNG 文件 sha256
      （`4e1ab5af84c61e3f2363af9521a8632b3572ef0d3cf1c947b068ecf77fa0e320`）」口径。
- [x] 4.4 PR #97 描述使用本 change 的仓库内证据链接，并写明门禁位置、CI 不跑 web
      测试的事实，以及两次突变的红/绿命令与结果。

## 5. 合并前 checklist

- [x] `nsh check`（web）
- [x] `nsh test --target tui src/screens/board/board.tui.test.tsx`
- [x] `nsh test --target web src/screens/board/board.web.test.tsx`
- [x] `node scripts/ui-alignment.mjs --self-test --web web`
- [x] `openspec validate keel-board-mobile-reachability --strict`
- [x] 1280 无回归：base/after 几何 JSON 相同，tab 区像素一致
