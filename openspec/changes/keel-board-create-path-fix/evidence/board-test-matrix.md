# Board 测试充分性审计矩阵（issue #747；BEFORE 复现基线 main @ `ba7283af6`，rebase 后复采基线 `0a3822eab`，当前分支基线 `30438c88f`）

图例：✅ 有测试且断言真实行为（含负对照/真实 server 或浏览器时标注）；⚠️ 有测试但
覆盖不完整或只测 fixture；❌ 无测试。

| # | 维度 | 现有测试（文件：用例） | 覆盖 | 缺口（本次处理） |
|---|------|------------------------|------|------------------|
| 1 | 创建频道（fresh install） | `board.tui.test.tsx`「五态…」`no-channels` 场景（fixture）；`cmd/keel/serve_lite_board_actions_e2e_test.go`「channel create/list/rename/archive/owner」；`TestLiteBoardFreshInstallCreatePath`（新增） | ⚠️→✅ | TUI 场景只断言能走完，未断言**创建后队列空态离开**；**真实 server 上 fresh 安装 0 频道→创建→建任务**此前无 Go 用例。本次：TUI 增加响应式断言（负对照失败）；Go 新增真实 `keel serve` 用例（`newLiteProject`：`auth="off"`、`insecure=true`、SQLite core mount；**非** `local-only`；浏览器 BEFORE/AFTER 证据用的隔离项目则是 `auth="local-only"`）。 |
| 2 | 创建任务（sheet 键入/提交） | `board.tui.test.tsx` 多处 `type("id:board-new-task-text", …)`+submit（fixture，`type()` 一次性写入）；`board.web.test.tsx` 仅几何；`board.tui.test.tsx:1223/1237/748` | ❌（真实逐键） | **P0 缺口**：TUI `type()` 不逐键、无 DOM 重挂观察面；真实浏览器**键入首字符 sheet 被销毁**（#747 根因 A）。本次：`board.web.test.tsx` 新增真浏览器用例（负对照 `expected "R" to be "Rep"`）。 |
| 3 | 提交禁用原因（无频道/未选频道/缺说明/label） | `board.tui.test.tsx` 从未断言禁用态；`board.i18n.test.tsx` 仅文案；新增 TUI「禁用原因覆盖…」+ WEB「禁用时说明原因」 | ❌→✅ | **验收缺口**：静默 disabled 无原因。本次：`board-new-task-reason`（无频道/未选频道/缺说明）+ 字段级 label 错误（不重复）；TUI 断言四分支文案与 `enabled=false`，WEB 断言缺说明文案；`error` 面由 `board-new-task-error` 承载，不再有死分支/死 key。 |
| 4 | claim / lease / renew / release / complete / fail / block | `board.tui.test.tsx`「可认领任务…」「假时钟——租约到点…」「claim 丢失单一真相…」；`board.test.ts` 「七态词表…」「租约倒计时…」「租约过期后…」；Go `TestBoardEditorCanClaim`（PG fixture）、`TestBoardHTTPIdentityRBACAndCrossTenant` | ⚠️→✅ | **P0 缺口**：fixture 不校验 token 形状，**真实 server 上 claim/claim-on-create 因 32 字符 token 恒 400**（#747 根因 C）。本次：`board.test.ts` token 形状回归 + Go `TestLiteBoardFreshInstallCreatePath` 真实 `keel serve`（SQLite；`newLiteProject` 配置为 `auth="off"`、`insecure=true`，**不是** `auth="local-only"`；二进制即产品 `cmd/keel`）上 claim-on-create 201 与 claim→complete。 |
| 5 | needs（依赖） | `board.tui.test.tsx`「前置 0/2」「worker…」；`board.test.ts`「needs 事实不把未加载的前置冒充完成」；Go `internal/boardintegration/moves_pg_test.go:414`（PG，`POST /tasks/{id}/needs` 只验证 200 + moves；**无 needs 创建/ready 传播/环检测断言**） | ⚠️→❌（DAG） | **缺口（如实记录，本次未补）**：keel 自身没有 needs 创建 / 依赖完成传播 / 环检测（DAG）的 Go 用例；`keel-board@v0.2.1/server/integration_test.go:453 TestNeeds` 有这些断言，但它在**上游模块**里、keel CI 不运行该模块的测试；UI needs 选择器（`board-new-task-need-*`）也无交互断言。 |
| 6 | labels（标签） | `board.test.ts`「标签与平台错误只出产品文案」「label=key=value 编码」「label filter」；`board-i18n` 文案；`board.tui.test.tsx`「新建任务禁用原因覆盖…」（新增：`board.` 前缀 → 字段级 `board-new-task-label-error`，且 `board-new-task-reason` 不重复同一句） | ⚠️→✅ | UI 新任务 label 输入此前仅 i18n；本次补交互断言（label 非法时提交禁用，仅一处文案）。 |
| 7 | archive（归档） | `board.tui.test.tsx`「频道管理…归档」「空态新建任务不提交已归档频道」；`board.test.ts`「队列按服务端顺序过滤…归档」；Go `channel_admin_pg_test.go`、`surface_pg_test.go` | ✅ | 频道归档与任务归档面均有 fixture + PG 用例；真实 SQLite serve 的归档往返在 Go `TestLiteBoardActionsHTTP`（`channels/manage archived:true/false`）。 |
| 8 | filters（状态/频道/标签/owner/for/archived/project） | `board.tui.test.tsx`「项目筛选…」×6、「筛选 search 往返」、「390 筛选参数…」「归档 + Project 同时筛选的空队列只显示归档空态」（新增）；`board.web.test.tsx`「在 Sheet 里选的筛选…」「Filters 的 Escape…」；`board.test.ts`「队列按服务端顺序过滤…」「筛选 search 往返一致」；`project-board.test.ts` | ✅ | 覆盖充分（fixture + web 几何）；本次补 archived+project 组合空态（负对照：回退 `!props.archived` 两空态同时出现）。 |
| 9 | SSE live update / 断线重连 / cursor | `board.test.ts` 多条：SSE 隐藏事件、断线不轮询、手动重连只追赶一次、恢复旧分页 cursor 不回退、replay 插入不丢、offline 保持缓存；`board-sse.test.ts` 6 条；`board.tui.test.tsx`「队列断线」×3；`board-transport.test.ts` 10 条；Go `sse_pg_test.go`×5 + `sse_v011_pg_test.go`×2（PG） | ✅ | 覆盖充分（fixture + PG）。真实 `keel serve` SQLite 的 SSE 在 `cmd/keel/entity_realtime_e2e_test.go`（sse-live 场景）。 |
| 10 | 权限面（board.read/write/manage、403/404、disabled、迁移、只读、embed 只读） | `board.tui.test.tsx`「五态…」（permission/disabled/denied/legacy/reader/deployment-off）；`board.web.test.tsx`「sync/automation 403」；`board-view.smoke.tui.test.tsx` 28 条（只读/DeniedGate/401/403/slots）；Go `TestBoardAuthorizer*`、`TestBoardManageDoesNotBypassChannelRead`、`TestBoardNoRelationDenialIsAudited`、`TestBoardDisabled*`、`TestBoardHTTPIdentityRBACAndCrossTenant`、`TestBoardPermissionKeysAreRegistered`、`TestBoardMeIdentityPermissionsAndTenancy` | ✅ | 覆盖充分。 |
| 11 | 错误 / 重试 / stale | `board.tui.test.tsx`「队列翻页失败…」「任务页缓存根 stale…」「同步缺失字段…」「改名失败…」；`board.test.ts`「错误分类与文案」「读失败与写不确定两档文案」「写失败回滚」「写失败时若实时事件已推进状态 回滚不覆盖」；Go `TestBoardJSONErrorsAndSSESurviveAugmentation` | ✅ | 覆盖充分（fixture + 少量 Go）。 |
| 12 | embed（嵌入 BoardView） | `board-view.smoke.tui.test.tsx` 28 条、`board-view.store.test.tsx` 9 条、`board-view.tui.test.tsx` 23 条、`board-embed.web.test.tsx` 3 条、`embed/board-runtime.test.ts` 12 条 | ✅ | 覆盖充分（可见性/只读/传输隔离/几何）。 |
| 13 | 多频道（切换/继承/别名/归档/管理） | `board.tui.test.tsx`「频道管理…」「首屏频道元数据…」「只读者首屏也使用别名…」；`board.test.ts`「频道管理加载、切换、改名、归档与所有者」「子频道继承父频道所有者」；Go `channel_owner_inheritance*`、`channel_admin*`、`TestBoardChannelOperatorACLUsesRealGroupMembership`、`TestChannelCreate*`、`TestPublicChannelListCarriesMetadataForReader` | ✅ | 覆盖充分（fixture + PG + sqlite channel admin）。 |
| 14 | 真实 `keel serve` 端到端创建（浏览器） | 无既有自动化（仅 `scripts/board-actions-evidence.mjs` 等手工证据脚本，预先 seed 数据） | ❌ | **本次**：手工真实复现 + BEFORE/AFTER 证据；并新增 Go `TestLiteBoardFreshInstallCreatePath` 与 WEB/TUI/数据层回归，纳入 CI（`web-extras` 与 Go 测试 shard）。 |

## 本次补齐的高价值测试（全部纳入 CI / 已存在测试门禁）

共 7 处 = 新增 6 条测试（2 WEB 真浏览器 + 2 TUI：归档+Project 组合空态 / 禁用原因四分支 + 1 数据层 token 形状 + 1 Go 真实 serve）+ 既有 TUI `no-channels` 用例补 1 条响应式断言：

1. `web/src/screens/board/board.web.test.tsx`（`--target web`，CI `web-extras` 已跑）：
   - 「新建任务 Sheet 键入首字符不重挂」：fresh `no-channels` 场景创建频道 → `type()`
     填写 → 断言 value 保留 + reason 消失 + 提交成功。负对照：回退两处修复即失败。
   - 「新建任务禁用时说明原因」：断言 `board-new-task-reason` 文案（缺说明）。
2. `web/src/screens/board/board.tui.test.tsx`（TUI 分片已跑）：
   - `no-channels` 用例新增「首个频道创建后队列离开 zero-channel 空态」。负对照：回退
     `QueueEmpty` 即超时失败。
   - 「归档 + Project 同时筛选的空队列只显示归档空态」：断言只有 `board-queue-empty-archived`
     渲染（负对照：回退 `!props.archived` 后 `board-queue-empty-project` 也出现，失败）。
   - 「新建任务禁用原因覆盖无频道/未选频道/缺说明/label 非法（文案不重复）」：断言三处
     reason 文案与 `enabled=false`；label 非法时仅字段级 `board-new-task-label-error` 显示，
     `board-new-task-reason` 不重复同一句。
3. `web/src/data/board.test.ts`（headless/CI 已跑）：claim token 形状（43 字符/32 字节），
   覆盖 `createTask(claim)` 与 `claim()`。
4. `cmd/keel/serve_lite_board_fresh_install_test.go`（Go 测试 shard 已跑）：
   `TestLiteBoardFreshInstallCreatePath` —— 真实 `keel serve` 二进制 + SQLite，无 mock
   （`newLiteProject`：`auth="off"`、`insecure=true`，**不是** `local-only`）：
   fresh 0 频道/0 任务 → 无频道建任务 404 → 建首个频道（owner）→ 普通建任务 201 →
   32 字符 token 400 → 43 字符 claim-on-create 201 → claim → complete。

## 仍存在的低优先级缺口（如实列出，未在本次扩展）

- **needs 的 Go 真实行为与 UI**：keel 自身无 needs 创建 / ready 传播 / 环检测的 Go 用例
  （`moves_pg_test.go:414` 只调 `POST /tasks/{id}/needs` 并断言 200 与 moves）；上游
  `keel-board@v0.2.1/server/integration_test.go:453 TestNeeds` 有这些断言，但 keel CI 不运行
  上游模块测试。UI 选择器（`board-new-task-need-*`）无交互断言，真实 SQLite serve 的
  needs 端到端未自动化（手工脚本 `board-actions-evidence.mjs` 仅覆盖部分）。
- **labels 的真实 server UI 交互**：UI label 输入有交互断言（非法 `board.` 前缀）与文案，
  但「UI 表单 → 真实 server」端到端未自动化。
- **SSE 实时刷新在真实 serve 的浏览器端断言**：Go 侧有真实 SQLite SSE 用例，TUI/fixture
  有 6 条 SSE 数据层用例；真实浏览器对 `/v1/board/events` 的 live 行为仍是手工脚本
  `board-realtime-evidence.mjs`（未在 CI 跑，需外部 playwright + 起真实 server）。
- **多标签页 claim token 隔离、图片附件上传/下载**：仅 Go/数据层，无浏览器端到端。
- **Windows 实机**：按项目说明仍待真机验收，不在本矩阵范围。

## 结论

- 基线 49 条 TUI + 15 条 WEB + 5 条 i18n + 20 条 Weight 机测 + 44 条数据层 + 28 条 embed（本次后 TUI 51 / WEB 17 / 数据层 45）覆盖了布局、筛选、同步、自动化、权限面、SSE 数据层、归档、多频道与嵌入；
- **真正被漏掉的是「fresh 安装、真实 server + 真实浏览器、逐键输入、创建后状态刷新、
  claim token 线路形态」这条创建主干路径**——3 个 P0/P1 缺陷全部落在这个缺口里，且
  既有测试（含真实 server 的 Go e2e）都没有走 claim-on-create 与 fresh 逐键输入。
- 本次补齐 7 处（新增 6 条测试 + 既有 TUI `no-channels` 用例 1 条断言；见上节列表），把创建
  主干路径纳入 CI；剩余缺口如实列出。
