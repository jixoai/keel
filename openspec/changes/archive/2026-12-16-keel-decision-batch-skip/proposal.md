# Proposal: keel-decision-batch-skip

> 立项：2026-12-16。基线：`origin/main` @ `e51ea5c1`。
> 消费方：omni-v2 BFF 的 clarify/value 决策面（omni-v2 #48 决策 2A/3A）。

## Why

omni-v2 BFF 的 clarify/value 仍返回 501（`apps/bff/routes/chat.mjs`），上游缺口在
Keel 的 decision 原语：

- 决策作答必须给出 `optionId` 或 `text`，没有 skip 表示。用户跳过一道题只能伪造一个
  选项或空文本。
- 一个决策只能承载一个答案。N 道独立澄清题要么串行等待（答第一题即放行/其余题死锁），
  要么各自开一个决策（顺序与收口不可控）。
- 非终态的逐题锁定与结算语义缺失：无法在一张决策卡上逐题作答、锁定、显示剩余题数，
  并在最后一题结算全量。

Owner 2026-12-16 拍板（omni-v2 #48 决策 2A/3A）：batch clarify 用「一个决策多问题」，
允许跳过。

## What Changes

### 1. skip 原语

- `harnessext.AnswerDecisionRequest` 增加 `Skip bool`；`DecisionAnswer` 增加
  `Skipped bool` 与 `QuestionID string`。
- 作答体接受 `skip: true`：允许 `optionId`/`text` 均为空，并记录 `skipped: true`；
  同时带 `skip` 与 `optionId`/`text` 是非法请求。
- 审批类（`approval`、`approval.*`、`sandbox.guardian`，以及服务端自有的动作门
  `plugin.*`、`command.*`、`mcp-app.*`）不允许 skip，必须用 deny 选项拒绝；
  非法 skip 返回 400（`ErrDecisionSkipNotAllowed`，同时满足 `errors.Is(..., ErrInvalidDecision)`）。
- skip 与普通答案共用同一个幂等键：重复重放同答案（含 skip）返回 `duplicate: true`，
  不追加 journal 事件、不重复 hook/stream 副作用。

### 2. 多问题决策 `questions[]`

- 决策体（`OpenDecisionRequest` / `Decision`）增加 `questions[]`，每题：
  `questionId`、`prompt`、`options`、`allowFreeText`、`skipAllowed`。
- `Decision` 增加 `answers`（按 `questionId` 的答案集）、`remaining`（未答题数/剩余可答
  计数）与 `skipAllowed`（单题/整体是否允许跳过的派生事实）。
- 作答体接受 `questionId`，按题作答；重复问题 id、未知 question id、缺少 question id
  （多题时）都是 400。
- 单题决策（无 `questions[]`，或 `questions[]` 只有一题）保持现有线协议向后兼容：
  `prompt`/`options`/`allowFreeText` 仍在顶层，作答仍可只给 `optionId`/`text`，
  一答即终态并写入 `answer`。
- `Decision.remaining` 只在决策 `open` 时非零；`answered`/`timed_out`/`cancelled` 为 0。
  多题决策的所有题答完（含 skip）后决策才从 `open` 转为 `answered`，`Wait` 才返回、
  waiter 才被唤醒；任何一题未答都不放行（超时/取消除外）。

### 3. 非终态 per-question lock

- 多题决策的逐题答案立即持久化（`Answers` 在 tasks 行的 Input/Outcome JSON 中，
  SQLite 与 PostgreSQL 同语义）；未答完时 `status` 保持 `open`。
- 已锁定的题不可改：同答案重放 `duplicate: true` 零副作用；不同答案返回 409
  `ErrDecisionConflict`。未锁定题仍可继续作答。
- 末题答完（含 skip）结算全量：`status=answered`，`answers` 含全部题，清理 paused，
  取消超时 timer，唤醒 waiter，写入一条 `answered` journal，hook/stream 各发一次。
- 中间题写入 `question_answered` journal / `decision.question_answered` SSE 帧；
  `answer` 顶层与嵌入 `decision` 均携带该题 `questionId` 与 `skipped`。
- 会话切换/跨会话隔离沿用 tenant+session+decision 键；未答决策在
  `kill -9`/重启后仍持久存在并可续答。

### 4. 能力发现与服务端 fail-closed

- `GET /v1/capabilities` 新增 `decision.batchClarify` 与 `decision.skip` 两个 feature，
  与 decision broker 接线同源；未接线时为 false。
- 服务端按同一 feature 门源 fail-closed：未声明能力时拒绝 `questions[]` 批量请求与
  skip 请求；BFF/asker 据此降级，不猜测版本。
- HTTP 作答响应新增顶层 `remaining`；SSE 帧新增 `questions`、`answers`、`remaining`
  渲染字段。

### 5. 消费面同步

- `harnessapi`（打开/作答/列表/SSE）、`accessgate` matrix（路由权限不变，新增路由无，
  保持覆盖声明）、`access` keys（无新权限键，沿用 session.write）、
  `docs`/`site` 文档与端点表同步（新增状态码、字段、feature）。
- Web/chat-surface 决策类型、解析、投影与卡面同步：保留单题行为；多题卡逐题作答、
  逐题锁定、剩余计数、skip 按钮；`decision.question_answered`/`skipped` 不丢字段。
- 无 schema 变更（复用 tasks 行 JSON 列），因此 SQLite tenant schema 版本与 PG 迁移均不动。

## Capabilities

### New Capabilities

（无。）

### Modified Capabilities

- `approval`: 决策卡片/线协议新增 skip、多问题 `questions[]`、per-question lock、
  `remaining` 与 `decision.batchClarify` / `decision.skip` 能力门，并保留单题线协议兼容。

## Impact

- 代码：`internal/harnessext/decisions.go`、`internal/harnessext/decisions_store.go`、
  `internal/harnessapi/decisions.go`、`internal/harnessapi/decisions_stream.go`、
  `internal/harnessapi/api.go`、`web`/`packages/chat-surface` 决策解析与卡片、
  文档（`docs/HARNESS.md`、`docs/CHAT-SURFACE.md`、`site/docs` 相关页）。
- 测试：`harnessext`、`harnessapi`、`accessgate`、`httpapi`、`cmd/keel`；
  SQLite 与 PG 持久化/重启用例；浏览器/TUI 决策卡用例按现有 harness 约束执行。
- 不改：`internal/store/sandboxes.go`、路由权限矩阵语义、数据库 schema、发版流程。
