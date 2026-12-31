# Proposal: keel-board-create-path-fix (#747)

> 立项：2026-12-31。基线：`main` @ `0a3822eab`。Issue：#747
> Owner 原话：「Board 功能到底有没有充分测试通过？我连创建都创建不了」。
> 定位：真实 `keel serve` + 真实浏览器复现 → 修复 fresh-install 创建路径的
> 实际阻断点 → 补真实 server 覆盖的测试与 Board 测试矩阵审计。

## Why

在隔离的本地 `keel serve`（SQLite，`auth = "local-only"`，真实内嵌 web 包）上，
用 Owner 场景走 `/board`：新建任务 → 创建第一个频道 → 填写任务说明 → 创建。
**主分支（`0a3822eab`）真实复现到三个阻断点**，全部不在既有测试视野内：

1. **新建任务 sheet 键入首字符即被销毁**（P0，完全阻断创建）。
   `NewTaskSheet` 的 `Sheet open={state() !== "closed"}` 把原生 NSH `Dialog`
   的 `open` 挂在了**包含草稿文本的派生状态**上。NSH 的 `modal_run` 对 `open`
   是 tracked 读取、memo 按节点身份比较：每次按键改变 `newTaskText()` →
   `state()` 重新求值（仍为 `open`，但 memo 的 `open` 读取被标记变化）→
   `modal_run` 重跑并 `create_element(Tag::Modal)` → 旧 modal 被 `dismiss` +
   `remove`，输入中的 `textarea` 被销毁。实测：键入第 1 个字符后 sheet 节点
   被移除并以新节点重建、焦点跳到 `board-page`、已输入文本丢失。
   既有 `board.tui.test.tsx` 的 `type()` 是**一次性写入**，terminal 宿主无 DOM
   重建观察面，因此 49/49 绿也完全看不到该缺陷。
2. **首个频道创建后，背后的队列仍停在「还没有任务频道」空态**（P1，用户可见
   误导，需刷新才恢复）。`QueueEmpty` 用 body-level `if (...) return <PageEmpty/>`
   做分支；NSH 组件体只运行一次、props 通过 getter 读，早返回冻结了第一次答案。
   `channels` 从 0 → 1 后仍渲染 `board-queue-empty-channels`。
3. **「创建后立即认领」在真实 server 上 400**（P0 for claim path）。
   `newClaimToken()` 逐字节取模生成 **32 字符**，board 协议校验要求
   「32 bytes in base64url: **43 characters**」：
   `{"error":{"code":"invalid_request","message":"token: a claim token is 32 bytes in base64url: 43 characters"}}`。
   普通 `createTask` 不受影响，但 `claim` 复选框与卡片上的「认领」同样 400，
   `fixture-board.ts` 不校验 token 形状，故数据层测试与 TUI 测试均未发现。
4. **提交按钮静默 disabled**（验收要求「给出明确原因而不是静默 disabled」）。
   `no-channel` / `channel-missing` / `invalid` / `label-invalid` 时按钮禁用但
   表单没有任何说明（`board.tui.test.tsx` 只断言能提交，从未断言禁用态原因）。

## What Changes

### 1. 新建任务 sheet 的 `open` 只读 sheet store（根因 A）
- `web/src/weights/board/surface-weight.tsx`：`open={newTaskSheet.open()}`，
  不再经过带草稿依赖的 `state()`。
- `web/src/ui/kit/components/sheet.tsx`：`Sheet` 适配器把 `open` 包进
  `computed(() => Boolean(props.open ?? true))`（值相等 memo），在库层屏蔽
  「派生表达式每次求值不同对象/抖动」导致原生 Dialog 重挂的同类问题；其余
  Sheet/Dialog 调用方（频道创建/管理/改名/owner、任务对话框）继续由各自
  machine/store 状态驱动，行为不变。

### 2. `QueueEmpty` 改为 `<If>` 响应式分支（根因 B）
- `web/src/weights/board/queue-weight.tsx`：五个零行空态（无频道-可创建 / 无频道-
  无权限 / 归档 / Project / 筛选 / 默认）全部改为 `<If when={...}>`，去掉
  body-level early return；首个频道创建后队列立刻从「还没有任务频道」切到
  「队列是空的」。归档分支优先于 Project 分支（与 `boardQueueStateOf` 一致）：
  `!noChannels() && !props.archived && projectEmpty()`，避免归档+Project 同时
  筛选时空队列同时渲染两个空态。

### 3. claim token 生成器改为标准 32 字节 base64url（根因 C）
- `web/src/data/board.ts` 的 `newClaimToken()`：按 3 字节一组编码为 43 字符
  unpadded base64url（与 `base64.RawURLEncoding` 一致）。
- 服务端无需改动（协议校验本身正确；是客户端生成器错）。

### 4. 禁用提交给出可见原因（验收要求）
- `board-new-task-reason` `StateNote`（info tone），由 `newTaskState` 的机器
  状态派生：无频道 → 「请先创建第一个频道」；未选频道 → 「请选择一个频道」；
  缺说明文本 → 「请先用一句话描述任务」。
- `label-invalid` 由字段级 `board-new-task-label-error`（紧贴 label 输入框）唯一显示，
  不再在 `reason` 里重复同一句；`error` 面由 `board-new-task-error`（服务端失败文案）
  承载，因此删除了不可达的 `blockedRecentError` 分支与 locale key。
- `web/locales/{en,zh-CN}.json` 新增 3 个 key（`board.newTask.blockedNoChannel` /
  `blockedChannelMissing` / `textRequired`，双语对等）。

### 5. 测试补齐（真实路径 + 负对照）
- **WEB (`--target web`, 真浏览器)**
  - `board.web.test.tsx`: 「Sheet 键入首字符不重挂」——fresh `no-channels` 场景
    创建频道 → `type()` 填写 → 断言 value 保留、说明原因消失、提交成功；
    负对照（回退两处修复）复现 `expected "R" to be "Rep"`（第 1 键后 value 丢失）。
  - `board.web.test.tsx`: 「禁用时说明原因」——断言 `board-new-task-reason` 文本。
- **TUI**
  - `board.tui.test.tsx`: `no-channels` 用例新增「首个频道创建后队列必须离开
    zero-channel 空态」断言；负对照（原 `QueueEmpty`）该断言失败（timed out）。
- **数据层**
  - `board.test.ts`: claim token 形状回归（43 字符、解码 32 字节），覆盖
    `createTask(claim)` 与 `claim()` 两条生成路径。
- **Go（真实 `keel serve` + SQLite，无 mock）**
  - `cmd/keel/serve_lite_board_fresh_install_test.go`：
    `TestLiteBoardFreshInstallCreatePath` —— fresh 安装 0 频道/0 任务、
    local-admin 持有 board.read/write/manage；无频道建任务 404；创建首个频道
    （创建者成为 owner）；普通建任务 201（无 claim/无 lease）；32 字符 token 被
    400 拒绝（旧客户端形态）；43 字符 base64url token 的 claim-on-create 201
    且 `task.state=claimed`、`claim.token` 回显、lease 未来；卡片 claim →
    complete 200。

### 6. Board 测试矩阵审计（见 `evidence/board-test-matrix.md` 与 PR 正文）
按 9 个维度（创建频道 / 创建任务 / claim-lease / needs / labels / archive /
filters / SSE live / 权限面 / 错误重试 / embed / 多频道）盘点现有测试与缺口；
本次补齐 fresh-install create + claim token 形状 + 队列空态响应性三项。

## Capabilities

### Modified Capabilities

- `agent-board`：新增 fresh-install 创建路径与 claim token 线路格式的验收场景；
  Web 新建任务 sheet 在真实浏览器下键入不重挂、队列空态随频道集合响应式变化。

## Impact

- 仅 web 客户端（`web/src/{data,weights/board,ui/kit}`、locales）与新增 Go 测试；
  board 模块、协议、存储零改动。
- 不改 API 形状：所有请求/响应字段保持不变。
- 无迁移、无兼容层（alpha 阶段零兼容原则）。
