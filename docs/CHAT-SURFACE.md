# CHAT-SURFACE — headless 会话投影核心

`@keel/chat-surface`（`packages/chat-surface/`）是 keel 的**框架无关会话投影核心**：
输入是 keel 已提交事件（SSE/快照）＋本地乐观输入，输出是 `ConversationView`。
零 DOM、零 React、零 NSH、零运行时依赖；不直接 `fetch`（`EventSource` 由宿主注入），
不写 UI。NSH web/TUI 与将来的任意渲染器（assistant-ui 等）共用这一份状态机。

契约单源：`packages/chat-surface/src/types.ts`（冻结）＋本文件（事件/映射/对齐表）。
需求与场景：`openspec/changes/keel-agent/specs/chat-surface/spec.md`。

## 0. 长会话内存与流式契约（#680）

会话面向数十年持续使用，后端内存 MUST 不随事件日志总字节数增长：模型上下文按
「最新 anchored checkpoint 摘要 + `kept_from_seq` 尾部」逐页流式解码；全量事实判定走
有界/索引 SQL；provider 请求体增量流式编码/写出；HTTP 响应的会话事件列表
（`GET /v1/sessions/{id}/events`）逐页流式写回，其余 `writeJSON` 响应按字段编码
后整体缓冲（`externalList`/`getTenantUsage`/`pendingInputs`/`media/chat raw`
等仍可能无界或很大）；流式输出以有界草案分片落库但只有提交的完整 `assistant.message`
可见（"提交即可见"不变，草案不进 transcript/SSE 回放）。前端窗口的流式消费与
before-cursor 路由由并行 lane 负责，本契约只约束后端管线的内存上界。

## 1. 包结构

| 文件 | 职责 |
| --- | --- |
| `src/types.ts` | 冻结契约：`WireEvent` / `ConversationView` / `TurnView` / `SurfaceEngine` / `EventSource` / `SurfaceCommands` |
| `src/events.ts` | wire payload 解析（宽容：字段别名、pi content block、缺省值） |
| `src/projection.ts` | 事件→视图投影 + queue/guide/stop 状态机（纯逻辑，无定时器） |
| `src/engine.ts` | `SurfaceEngine` 门面：乐观输入、订阅、partial、`attach` 断线重连 |
| `src/agui.ts` | `toAgUi(events)`：keel 事件 → AG-UI 事件集 |
| `test/` | 投影/状态机/续传/审批/AG-UI/10k 性能基准（`bun test`） |

```ts
import { ChatSurfaceEngine, toAgUi } from "@keel/chat-surface";
```

## 2. API

### SurfaceEngine（冻结）

| 方法 | 语义 |
| --- | --- |
| `view()` | 当前 `ConversationView` |
| `submit(text, delivery, requestId)` | 乐观输入立即上屏；权威事件按 `requestId` 收敛 |
| `apply(event)` | 应用一条权威事件；按 `(sessionId, seq)` 幂等；返回 `applied`/`duplicate`/`buffered` |
| `applyPartial({text, turnId?})` | token partial：不落视图，仅 `engine.partial()` |
| `hydrate(events)` | 从快照重建（保留乐观输入与游标水位） |
| `requestStop()` | 进入 `stopping`，等待权威确认 |
| `subscribe(fn)` | 视图变化通知；返回取消函数 |

### 扩展面（实现类额外提供，不破坏冻结接口）

| 方法 | 说明 |
| --- | --- |
| `submitNow(text, requestId)` | 忙碌时「立即发送」：stop barrier + reservation（见 §5） |
| `canAutoDrain()` | session ready 且队头可被运行时自动消费时为 true（提示值） |
| `promotionReady()` | 停止确认后，等待宿主用同一 `requestId` 发送的 reservation |
| `resumeAutoDrain()` | 用户显式恢复：解除 stop 后的自动消费暂停 |
| `answerDecision(id, answer)` | 审批乐观作答（首个答案胜出）；POST 仍由宿主执行 |
| `hydratePending(inputs, frozen?)` | 用服务端 `pendingInputs[]` 替换待发卡栈（唯一队列真源）；清掉本地猜测 |
| `applyPendingCard(kind, payload)` | 应用宿主已提交的一张卡事实（自身 PATCH/DELETE 的回答），不推进事件水位 |
| `applyMany(events)` | 批量/补洞应用（按 seq 排序） |
| `attach(source, {partials, limit})` | 快照分页 → 订阅流；断线回到 `open` 时先补拉再信任流 |
| `disconnect()` | 停流并把连接状态置 `closed` |
| `needsResync()` / `lastSeq()` | gap 检测与游标 |
| `partial()` / `setConnection(status)` | partial 帧 / 连接状态投影 |

## 3. wire 事件契约（payload）

`WireEvent = { seq, kind, payload }`；`payload` 为 JSON。解析器接受以下字段（缺省值在括号内）：

| kind | 字段 | 说明 |
| --- | --- | --- |
| `user.message` | `text`, `requestId`(`req_<seq>`), `delivery`(`queue`), `origin?`, `turnId?`, `timestamp?` | `delivery=guide` 只在有在途 turn 时有效 |
| `assistant.message` | pi `AssistantMessage`：`content[{type:text|thinking|toolCall,...}]`；keel 扩展 `inputSeqs[]`, `turnId?`, `origin?`, `stopReason?`, `usage?`, `timestamp?` | 也接受扁平 `text`/`thinking`/`toolCalls` |
| `tool.result` | `toolCallId`, `toolName?`, `content`（text blocks）, `details?`, `result?`, `isError?`, `error?`, `durationMs?`, `timestamp?` | 结果优先取 `result` → `details` → 文本 |
| `compaction` | `summary`, `status?`(`completed`), `phase?`, `operationId?`, `manual?`, `tokensBefore?`, `timestamp?` | `started/retrying` 视为维护中 |
| `run.started` | `turnId?`, `runId?` | 只更新已存在 turn，不凭空造 turn |
| `run.finished` | `stopReason?`(`done`), `status?`, `turns?`, `tokensIn/tokensOut?` 或 `tokens{in,out}/usage`, `durationMs?`, `turnId?`, `runId?`, `errorMessage?` | `cancelled/aborted → interrupted`；`error/failed → failed` |
| `decision` (及 `decision.*`) | `decisionId`, `prompt`/`question`, `options[{id|optionId,label,description?}]`, `questions[{questionId,prompt,options,allowFreeText,skipAllowed}]`, `answers{questionId:{optionId?,text?,skipped?,at}}`, `remaining`, `skipAllowed`, `recommendation?`, `status?`(`open`), `answer?`（字符串或 `{optionId,text,skipped?,at}`）, `deadline?`, `paused?`, `pausedAt?` | 同 id 更新同一行；`timed_out → timeout`；`paused` 仍是 `open`；`decision.question_answered` 表示单题已锁但决策仍 `open` |
| `input.edit` | `requestId`, `editing`(bool), `text?`, `delivery?`, `attachments?`, `timestamp?` | 置/解「编辑中」；`editing` 为真的未消费输入按 seq 冻结它及其后的未消费输入（服务端权威；见 §5.4） |
| `input.withdraw` | `requestId`, `timestamp?` | 撤回未消费输入；终态，同 requestId 不再入队也不可编辑 |
| `goal.*` | `status?`/`phase?`, `target?`, ... | 验证/继续活动期间 `busy=true`，阻止 auto-drain |
| `external.event` | 任意 | 兼容日志；落到最近 turn 的 `postTurnEvents` |
| 其它 | 任意 | 前进兼容：落到 `postTurnEvents`（找不到 turn 时丢弃） |

> 服务端 SHOULD 在 `user.message`/`assistant.message` 带 `turnId` 与 `origin`；缺失时见 §4。
> 服务端 MUST 在 `user.message`/`assistant.message`/`tool.result` 带提交时钟 `timestamp`（epoch ms，
> 由提交点写入；`tool.result` 的 `timestamp` 为结果提交时刻，执行起点用 `timestamp - durationMs` 反推）。
> 客户端对 `< EARLIEST_PLAUSIBLE_MS`（2000-01-01）的时间戳按缺失处理（0、秒级、负值都不写入
> `startedAt/endedAt`），时间字段缺失时 `InputView.createdAt` 回退到事件 `seq`，分段计时回退到
> `runSummary.durationMs` 或本地时钟；分段的 `startedAt` 优先由触发输入的提交时间种子化（思考窗口
> 从输入提交起算，而非 assistant 提交），同一「工作中」标签在无账本时间戳时用该回合的本地起始
> 参考显示 `工作中 N 秒`。
> 审批在 `harnessext` 是产品层原语（独立 decision journal，不是内核事件 kind）。服务端通过
> `GET /v1/sessions/{id}/decisions/stream` 推送同形状的 `decision` 事件（§3.1）；`web/` 已由
> `keel-decision-live-client` 订阅该流：活动会话以快照为替换状态、帧映射为 `decision` 事件，
> 停驻窗口的 1s 日志轮询降级为流不可用时的回退；后台 pending command 的日志读（Poll A）保留。
> 核心只消费 `decision` 事件，不直接访问 decisions API。

### 3.1 Decision 事件流与倒计时控制（change `keel-decision-events`）

决策是产品层状态，不是内核事件 kind；服务端为每个会话提供独立 SSE。能力门：
`GET /v1/capabilities` 的 `decisions.stream` / `decisions.deadline` 表示该部署已接好这两个面；
`decision.batchClarify` / `decision.skip` 表示该部署支持多题 `questions[]` 与跳过原语（未声明时
服务端拒绝 batch/skip 请求，客户端隐藏对应控件）。

- `GET /v1/sessions/{id}/decisions/stream`（权限 `session.read`）
  - 首次连接先收到一帧 `event: decisions.snapshot`，`data = {decisions:[...], epoch}`；
    `decisions[]` 与 `GET /v1/sessions/{id}/decisions` 同形（但不含 journal `events[]`）。
    **snapshot 不带 `id:` 行，也不带 `seq`**：它是状态，不是游标，客户端不得用它推进
    `Last-Event-ID`。
  - 之后的事件名：`decision.opened`、`decision.question_answered`、`decision.answered`、
    `decision.timed_out`、`decision.cancelled`、`decision.paused`、`decision.resumed`、
    `decision.extended`。`decision.timed_out` 是 SSE 词表；chat 核心的状态词是 `timeout`，
    客户端映射时必须 `timed_out → timeout`（与既有 journal 投影一致）。
  - 帧格式与内核 SSE 相同：`id: <epoch>:<seq>`、`event:`、`data:`，heartbeat 为
    `: heartbeat`。`data` 顶层给出 `decisionId`、`status`、`paused`、`deadline`、
    `kind`、`prompt`、`options`、`questions?`、`answers?`、`remaining`、`skipAllowed`、
    `allowFreeText`、`requestId?`、`answer?`、`pausedAt?`，以及不含 journal 的完整
    `decision` 对象。事件/快照都不携带 `events[]`；需要 journal 的读者走 decisions 读接口。
  - 多题决策（`questions[]`）：`POST /v1/sessions/{id}/decisions/{decisionId}` 体带
    `questionId` 逐题作答；中间题锁定后 `decision.question_answered` 帧到达、决策保持
    `open` 且 `remaining` 递减；末题（含 skip）结算全量并转发 `decision.answered`。同答案
    重放 `duplicate:true` 零副作用，异答案 409；`skip:true` 记录 `skipped:true` 空答案，
    审批/动作门与 `skipAllowed:false` 的题返回 400（`ErrDecisionSkipNotAllowed`）。
    客户端从帧名保留 `transition`（如 `question_answered`），并以 `lockedQuestionId`
    （帧顶层 `answer.questionId` 或已锁答案自带的 questionId）识别「该题已锁、其余题仍可答」，
    不能只靠 `status`（中间帧仍是 `open`）。
    单题决策（无 `questions[]` 或单题）保持既有顶层 `prompt`/`options`/`answer` 线协议。
  - `Last-Event-ID: <epoch>:<seq>`：epoch 绑定会话与当前 stream 实例（最后一个订阅者离开后
    stream 回收，重建时 epoch 改变）；跨会话/旧实例游标不会被 replay。同 epoch 从进程内 ring
    精确续传（不重发已收到的）；epoch 不同或游标已被 ring 淘汰时回落到新的
    `decisions.snapshot`（替换状态，不丢事件）。ring/stream 随最后一个订阅者回收；每会话
    最多 8 个订阅者，超出返回 503 + `Retry-After`。
  - 服务端在真实持久化路径上 emit：open/answer、`expireIfDue` 定时器与惰性读、`CancelSession`；
    客户端无需轮询即可看到其它客户端/后端触发的终态。
- `POST /v1/sessions/{id}/decisions/{decisionId}/deadline`（权限 `session.write`，与作答同级；
  frozen/archived 会话拒绝；`plugin.*` 决策复用作答的 plugin lifecycle 门，机器 key 拒绝）
  - `{"mode":"pause"}`：冻结倒计时。`deadline` 保留，`pausedAt` 记录冻结时刻，
    剩余时间 = `deadline - pausedAt`；暂停期间不会 timeout。决策仍是 `status:"open"`。
  - `{"mode":"resume"}`：以 `now + (deadline - pausedAt)` 重新排定 deadline 并重启计时器。
  - `{"mode":"extend","seconds":N,"requestId?":"..."}`：把剩余倒计时增加 N 秒（上限 24h）。
    带 `requestId` 时重试幂等；pause/resume 天然幂等。终态决策返回 409。
  - 每次状态变化追加 journal 条目（`paused`/`resumed`/`extended`，带 `actor`/`actorKind`）
    并推送到上面的流；`duplicate:true` 表示幂等重试、未产生新事实。单个 decision 的
    pause/resume/extend 条目硬上限 64，超出返回 409（决策仍可作答）；若已处于 paused，
    最后一次 resume 允许写下超限 1 条以重新计时，避免决策被上限永久冻结。读接口的 journal
    因此有界。作答/取消/超时后 `paused`/`pausedAt` 清空。
  - 响应 `decision` 为 render view（不含 `events[]`）。
- 客户端（change `keel-decision-live-client`，已落地）：
  - 活动会话订阅该流；`decisions.snapshot` 是替换状态（重建 deadline 映射、逐行应用一次），
    `decision.*` 帧映射为 `applyDecision` 的 `decision` 事件（`timed_out → timeout`，
    `paused`/`pausedAt` 原样进入投影）。epoch 变化/游标淘汰/重连快照都从快照重建，不留下
    过期的 open 卡。
  - `DECISION_JOURNAL_POLL_MS`（停驻窗口轮询）只在流尚未 `live`（connecting/reconnecting/
    unavailable/unsupported）时运行，是 503（每会话 8 订阅者）与旧部署的回退；流 `live` 时
    终态帧到达即可结算，无需读日志。
  - `COMMAND_DECISION_POLL_MS`（Poll A）保留：pending destructive command 可能属于读者已切走的
    后台会话，而决策流只订阅活动会话；为每个后台命令各开一条流会占用每会话订阅者预算，且
    不能等价替代“命令发出时尚未建立流”的日志读。Poll A 受决策窗口约束并在终态停止。
  - 倒计时控制走 deadline 路由：自由文本第一次编辑发送 `pause`（仍在 open 时提交失败则
    `resume`）；卡片提供显式的 `暂停倒计时`/`继续倒计时`（映射服务端 pause/resume，不取消
    决策）；暂停时可见剩余 = `deadline - pausedAt`，服务端 deadline 不变。

## 4. Turn 投影

- **权威身份**：`turnId`。缺失时派生 `t_<起手事件 seq>`（确定性）。显式 `turnId` 晚到且输入
  属于已在途 turn 时作为**别名**并入（first identity wins），避免同一 turn 裂成两条。
- **`ordinal` 仅展示**，投影与恢复从不拿它做锚点。
- **origin 推断**：payload `origin` 优先；否则 guide 消费→`turn_steer`；提交时忙碌→`queue_drain`；
  否则 `user_prompt`；无输入的新 turn→`goal_continuation`（有历史时）。
- **visibleInputs**：放在 turn 里的输入。首个输入在 turn 创建时进入；其余输入在
  `assistant.inputSeqs` 首次引用时进入并标记 `consumed`。`inputSeqs` 是**整段 transcript**
  （多轮 tool 循环会重复旧 seq）：新 turn 只认领尚未消费的 fresh 输入，避免把
  queue-drain 的回答挂回已完成的旧 turn。
- **workSegments**：turn 创建即有 `s0`（trigger=首个输入）；**每条被消费的 guide 输入新开一段**；
  同一 turn 的 `turnId` 不变。工具调用/结果/assistant 文本/thinking 落到当前段。
- **assistantOutput**：各段 assistant 文本按顺序拼接（段间/消息间 `\n\n`）。
- **runSummary**：`run.finished` 落到收口 turn。
- **postTurnEvents**：compaction / goal.* / external / 未知 kind 的追加日志
  `{kind, seq, note?}`（note 截断 500 字符）。
- **状态**：`running` → `settling`（assistant 已产出但 goal verifier 等 post work 未收口）
  → `completed|interrupted|failed`（`run.finished` 权威）。`assistant.stopReason=error/aborted`
  可提前把 turn 置 `failed/interrupted`。
- **压缩**：active compaction 使 `busy=true`，但**不改变 turn 边界**；`completed` 不是
  session-ready 边界（仍等 `run.finished`）。手动压缩且无在途 turn 时创建
  `origin=manual_compact` 的 turn。
- **有界**：只保留最近 `windowTurns`（默认 200，`0`=不限）；裁剪时同步清 toolCall 索引与
  已消费输入的 seq 索引；`ordinal` 继续递增。窗口化流式模式下（§10）初始只加载最近
  `pageTurns`（默认 100）个 turn，并在头尾哨兵进入视口时按 100 turn 分段加载；保留的滑动窗口
  （默认 `windowTurns: 300` = 3 页，web 适配层配置）在两个方向裁剪，开放 turn 永不驱逐；
  驱逐时经 `onEvictedTurns` 通知宿主释放每 turn 的附件/工具结果索引。

### 与冻结类型的差异（types.ts 不可改）

| spec 字段 | 本包落点 | 原因 |
| --- | --- | --- |
| `workLog` | `workSegments[].toolCalls` + `postTurnEvents` | 冻结的 `TurnView` 无 `workLog` 字段；工具天然属于工作段 |
| `actionTargets` | 渲染器从 `visibleInputs`/`assistantOutput` 派生 | 冻结的 `TurnView` 无该字段 |

## 5. queue / guide / stop 状态机

### 状态变量

- `busy = stopping || compactionActive || goalActive || 存在 running/settling turn`
  （`ConversationView.busy`）。
- `stopping`：用户已请求停止，等权威确认。
- `pausedAfterStop`：用户 stop 确认后，队列**不自动发送**，直到用户显式发送/恢复。
- `pending`（投影为 `ConversationView.queue`）：未进入 turn 的输入（乐观 + 权威未消费）。
  - `delivery="guide"` 的 pending 项 = 渲染器在对话流末尾渲染的「等待引导当前任务…」临时行。
  - `delivery="queue"` = 队列面板项。
  - `immediate=true` = 「立即发送」reservation。
- `canAutoDrain()`：`!stopping && !pausedAfterStop && !maintenance && 无在途 turn &&
  无 immediate reservation && 队头是 queue`。这是**提示值**：真正 drain 属运行时，核心不维护
  第二份权威队列。
- `frozen`（`QueueItemView.frozen`）：服务端按 seq 推导的冻结事实（见 §5.4）。客户端只读它，
  不得本地推算；`hydratePending(inputs, frozen)` 进来的服务端冻结集合作为视图覆盖，直到
  一条实时 `input.edit`/`input.withdraw` 让本地推导成为最新。

### 5.4 编辑中的卡片（change keel-message-cards）

- 输入框是「消息卡堆」：每张未消费输入是一张卡，`GET /v1/sessions/{id}` 的 `pendingInputs[]`
  是所有客户端唯一的卡真源。
- 一张卡置为编辑中（`input.edit` 的 `editing=true`）时，它本身及其后**按 seq** 的所有未消费卡
  冻结（`frozen=true`）。冻结期间服务端拒绝消费这些输入（`input_frozen`），客户端也不得发送。
- 取消编辑（`editing=false`）解冻且不丢文本；提交编辑等同一次 `input.edit` 带上保存后的
  `text`/`attachments`/`delivery`（省略的字段保留原值）。
- 撤回（`input.withdraw`）是终态：该 requestId 从所有客户端的卡堆消失，之后不可再编辑、不可再被消费。

### 主流程

```text
submit(guide) & busy & !stopping
  -> pending guide（对话流末尾 + 等待提示）
  -> 权威 user.message：
       delivery=guide  -> 保持 pending guide
       delivery=queue  -> 降级：同一 requestId 项回到队列面板（顺序不变）
  -> assistant.inputSeqs 引用该 seq
       -> 标记 consumed、移出 queue、进入 turn.visibleInputs、新开 workSegment
  -> run.finished 仍未消费
       -> 同一项改投 queue（原文/requestId/顺序不变）

submit(queue) & busy
  -> pending queue；assistant.inputSeqs 在 ready 后的新 turn 消费 -> origin=queue_drain

submit(queue) & idle
  -> 权威 user.message 直接开 turn（origin=user_prompt）

submitNow & busy
  -> immediate 项置队头 + stopping + guide 全部降级
  -> run.finished 确认 -> stopping=false
  -> promotionReady() 返回该项；宿主用同一 requestId 发送 -> user.message 收敛

requestStop & busy
  -> stopping=true；pending guide 全部降级 queue
  -> run.finished（cancelled/done）-> stopping=false
  -> pausedAfterStop=true（队列停摆）；用户显式发送或 resumeAutoDrain() 解除
```

### 与 zcode `interaction-behavior.md` 对齐表

| zcode 行为 | 本包实现 | 备注 |
| --- | --- | --- |
| `queue` 为默认 | `parseUserMessage` 缺省 `queue`；`submit` 缺省 queue | 一致 |
| 运行中输入进入队列面板 | pending `delivery=queue`；`assistant.inputSeqs` 消费后进 turn | 一致 |
| 队列消费边界 = session ready，而非任意 timeline 完成 | `busy` 只由 `run.finished`（及维护活动）清除；assistant 文本完成不清除 | 一致 |
| `context_compaction.started/retrying` 不自动 drain | `compactionActive → busy`；`canAutoDrain()=false` | 一致 |
| auto compact `completed` 不是 ready 边界 | `compactionActive=false` 后 turn 仍 running，busy 仍 true | 一致 |
| goal verification 进行中不 drain；target 未 complete 不消费 | verifier started → `settling + goalActive`；target 状态由服务端 guard | **客户端只投影 busy；drain 纪律由服务端执行**（客户端看不到 target 全量） |
| guide 只在 streaming、无附件、无 stop 时尝试 | `submit` 本地：idle/stopping/维护时降级 queue；权威事件若 `guide` 但无在途 turn 也按 queue 投影 | 一致（附件资格由服务端判定） |
| guide 等 tool result batch，一次一条 | 服务端不变量；客户端按 `inputSeqs` 事实投影（多条 guide 被引用则各开一段） | 与 zcode renderer 一样「只做 projection 分流」 |
| guide 临时行 + 「等待引导当前任务…」 | `queue[]` 中 `delivery=guide` 的项 | 渲染约定见 §9 |
| guide 降级回队列，同一 identity/顺序 | 同一 `requestId`（zcode `sourceCommandId`），更新 `delivery`，`InputView.downgraded=true` | 一致 |
| run 结束未消费 guide 原地改投 queue | `run.finished` → `downgradePendingGuides()` | 一致 |
| stop barrier + reservation（`startNow` 原子抢占） | `submitNow`：immediate 队头 + stopping；确认后 `promotionReady()` | **差异**：冻结的 `SurfaceCommands.send` 无 `startNow`；核心只表达 reservation，宿主用同一 requestId 发送（不产生第二条 QueueItem 投影） |
| 停止确认前禁止 drain | `stopping → canAutoDrain()=false` | 一致 |
| stop 后队列不自动发送 | `pausedAfterStop`（直到显式发送/`resumeAutoDrain()`） | 一致（比 zcode 显式化） |
| renderer 不维护第二份权威队列 | 队列完全由事件 + 本地乐观输入派生；核心无发送/调度副作用 | 一致 |
| `Cmd/Ctrl+Enter` 覆盖单条投递语义 | UI 层决策；核心暴露 `submit(..., delivery)` 与 `submitNow` | 本包不含快捷键 |

### 刻意差异清单

1. **startNow 表示**：冻结接口没有 `startNow` 命令；`submitNow` 只做状态表达与 reservation，
   真正抢占由宿主/BFF 用同一 `requestId` 发起。核心绝不自行调用网络。
2. **无墙钟定时器**：decision 超时、compaction 超时都以**事件**为准；核心不设 `setTimeout`，
   保证同一 fixture 逐字节确定。渲染层若需倒计时，用 decision 的 `deadline`/`timeoutAt` 自行展示。
3. **turnId 派生**：服务端未带 `turnId` 时派生 `t_<seq>`；显式 id 晚到以「first identity wins」
   并入，避免重挂载。
4. **workLog/actionTargets 落点**：冻结类型没有这两个字段（见 §4 差异表）。
5. **渲染窗口**：投影默认 `windowTurns: 200`、`pageTurns: 100`（窗口化流式模式见 §10；
   web 适配层用 `windowTurns: 300, pageTurns: 100`，首屏只加载最近 100 个 turn 并按哨兵
   分段加载，不再是固定 500-turn 窗口，也不再首屏拉取全量日志）；可用 `windowTurns: 0` 关闭。
6. **target=complete guard**：客户端无法看到 goal target 全量；本包只把 verifier 活动折算成
   `busy`，**服务端 MUST 继续执行 target guard**，客户端不以 UI 状态代替调度。

## 6. 续传与幂等

- **幂等键**：引擎实例绑定一个 `sessionId`；`(sessionId, seq)` 等价于水位 `seq <= lastSeq → duplicate`。
  重复事件不改变视图（逐字节一致）。
- **gap**：`seq > lastSeq + 1` 时事件进入 4096 条缓冲（`buffered`），`needsResync()=true`；
  缺失 seq 到达后连续 flush。宿主看到 `buffered` 或连接 `open`（曾断开）时调用
  `attach` 的补拉路径：`list(after=lastSeq)` 分页 → `applyMany` → 再信任流。
- **attach 顺序**：`connecting → list(after) 分页 → stream(after) → open`；流中断 →
  `reconnecting/closed`；恢复 `open` 时**先 list 补洞再信任重连流**。
- **hydrate**：完整快照重建（排序、去重、重置投影），保留乐观输入（快照内已有同一
  `requestId` 则不重复）、保留 `stopping/paused` 客户端意图、水位不回退。
- **乐观收敛**：`submit` 以 `requestId` 建 pending；权威 `user.message` 合并同一条
  `InputView`（补 `seq`/文本/投递模式），消费后进 turn，不产生重复行。已进入日志的
  `requestId` 对 `submit` 永久幂等（迟到重试不会造出幽灵队列项；已知请求表上限 10,000）。
- **partial**：`applyPartial` 不进入 `ConversationView`；`engine.partial()` 提供最新帧；
  已提交 `assistant.message` 到达即清空。partial 不参与 `Last-Event-ID`。
- **断开期间**：pending 输入不丢；重连后事件按 seq 收敛。若用户已点 stop，`stopping`
  在 hydrate 中保留（客户端意图优先）。

## 7. AG-UI 映射（`toAgUi`）

`toAgUi(events, {threadId?, view?})` 纯函数、确定性；重复 seq 忽略；按 seq 排序。
`view` 传入时先发 `STATE_SNAPSHOT`（当前 `ConversationView`）。

| keel 事件 | AG-UI 事件 | 说明 |
| --- | --- | --- |
| （任意首事件） | `RUN_STARTED {threadId, runId}` | `runId` = payload.runId 或 `run_<seq>` |
| `user.message` | `CUSTOM keel.user.message` + Step 边界 | Step 名 `turn:<turnId|t_seq>` |
| `assistant.message` 文本 | `TEXT_MESSAGE_START/CONTENT/END` | 每个 text block 一条消息，id `msg_<seq>[_i]` |
| `assistant.message` thinking | `REASONING_START`, `REASONING_MESSAGE_START/CONTENT/END`, `REASONING_END` | id `reason_<seq>[_i]` |
| `assistant.message` toolCalls | `TOOL_CALL_START/ARGS/END` | args 一次 JSON 字符串；`parentMessageId` 指向文本消息 |
| `tool.result` | `TOOL_CALL_RESULT` | `role:"tool"`；`isError` 另发 `CUSTOM keel.tool.error` |
| `run.started` | `RUN_STARTED` | 已在 run 内则忽略 |
| `run.finished` 正常 | `STEP_FINISHED` + `RUN_FINISHED {outcome:success, result}` | `result.stopReason/turns/durationMs` |
| `run.finished` + 未答 decision | `RUN_FINISHED {outcome:{type:"interrupt",interrupts}}` | AG-UI 的 HITL 暂停形态；`interrupt.id=decisionId` |
| `run.finished` error/failed | `RUN_ERROR {message, code}` | 不再发 `RUN_FINISHED` |
| `decision` | `CUSTOM keel.decision` | 完整问题/选项/推荐/状态；开/答/超时/取消都发 |
| `compaction` | `CUSTOM keel.compaction` | 状态/摘要/tokensBefore |
| `goal.*` | `CUSTOM keel.goal` | 生命周期事实 |
| `external.event` | `CUSTOM keel.external` | |
| 未知 kind | `CUSTOM keel.event` | 前进兼容 |
| payload `state` / `patch` | `STATE_SNAPSHOT` / `STATE_DELTA` | 任意 kind 的附加状态帧 |

- 恢复（resume）：AG-UI 客户端以 `RUN_FINISHED.outcome.interrupts[].id` 作为 `decisionId`
  提交答案后开启新 run；本包不实现 run 输入协议，只负责映射。
- partial 不映射（AG-UI 消费方可直接读 `engine.partial()`）。

映射由 `test/agui.test.ts` 的精确类型序列钉住。

## 8. 性能与有界

基准：10,000 事件（2,000 个完整 turn：user → assistant(tool) → tool.result → assistant →
run.finished），`windowTurns=200`。环境：Bun 1.4.4 / Apple Silicon arm64 / 2026-11-06。

| 操作 | best | median（5 次） | 门限 |
| --- | --- | --- | --- |
| `hydrate(10k)` + `view()` | 5.6–14.6 ms | 8.8–24.9 ms | best < 50 ms |
| 逐条 `apply` 10k + `view()` | 7.5–15.1 ms | 10.3–21.1 ms | best < 100 ms |

> 门限取多次采样的 **best**（“单次投影”本身），median 一并记录以观察 GC/调度噪声；
> 共享 CI 机器上偶发的一次 >1s 暂停属于环境，不是投影复杂度。

有界策略：
- `windowTurns`（默认 200）裁剪 turn；同步清 toolCall 索引与已消费输入索引；驱逐的 turnId 经
  `onEvictedTurns` 回调交给宿主释放附件/工具结果索引（窗口化模式下保留内存随窗口大小而非会话长度）；
- `knownRequests` 上限 10,000（hydrate 乐观输入去重）；
- gap 缓冲上限 4,096；
- pending/queue 只含未消费输入；decisions 只随审批数量增长（非事件量），未做丢弃以免破坏审计。

## 9. NSH 渲染器使用示例

```ts
import { ChatSurfaceEngine } from "@keel/chat-surface";
import type { EventSource, SurfaceCommands } from "@keel/chat-surface";

const engine = new ChatSurfaceEngine({ sessionId, windowTurns: 200 });
const source: EventSource = { list, stream };          // 宿主实现（HTTP/SSE 或 BFF）
const commands: SurfaceCommands = { send, stop, answerDecision };

const render = () => {
  const view = engine.view();
  // view.turns[].workSegments[].toolCalls -> 工具卡
  // view.queue.filter(q => q.delivery === "guide") -> 对话流末尾的「等待引导当前任务…」行
  // view.queue.filter(q => q.delivery === "queue")  -> 队列面板
  // view.queue[0]?.immediate                       -> 「立即发送」reservation
  // view.decisions                                 -> 审批卡
  // view.busy / view.stopping / view.connection    -> 停止按钮/连接状态
};
const off = engine.subscribe(render);
const detach = await engine.attach(source, { partials: true });

// 发送（queue 默认；运行中切 guide）
await commands.send(text, { requestId: crypto.randomUUID(), delivery: mode });

// 「立即发送」：引擎表达 reservation，宿主用同一 requestId 发送
const input = engine.submitNow(text, requestId);
engine.requestStop();
void commands.stop();
// run.finished 确认后：
const promote = engine.promotionReady();
if (promote) await commands.send(promote.text, { requestId: promote.requestId, delivery: "queue" });

// 审批
const ok = engine.answerDecision(decisionId, optionId);
if (ok) await commands.answerDecision(decisionId, optionId);

// 卸载
off();
detach();
engine.disconnect();
```

## 10. 流式滑动窗口（change `keel-streaming-window` / issue #681）

固定 500-turn 窗口已移除。会话历史改为**按 turn 边界的流式滑动窗口**：首屏只加载最近
`pageTurns`（默认 100）个 turn，头尾哨兵进入列表视口时按 100 turn 分段加载，滚动让不可见
哨兵重新进入视窗时再次触发；加载本身是 `QueryDB → PIPE → SSE` 的分页流式读取。

### 服务端协议：`GET /v1/sessions/{id}/events/range`

- 参数：`before=<seq>`（排他上界，向更旧翻页）、`after=<seq>`（排他下界，向更新翻页）或都不带
  （最新尾页）；`turns=<n>` 为每页 turn 边界数（默认 100，1..500）。`before` 与 `after` 不能同用
  （400）。权限与 `GET /v1/sessions/{id}/events` 相同（`session.read` 资源规则）。
- **turn 边界 = 已提交且非 guide 的 `user.message`**（与投影 `t_<seq>` 同一身份；guide 输入
  并入运行中 turn，不开新 segment）：一个 segment 从一条边界到（不含）下一条；没有边界的会话按
  一个从 seq 1 起的隐式 segment
  分页；compaction 与簿记事件留在其 seq 所属 segment 内，不拆分 segment；运行中的开放 turn
  就是最后一个 segment（以读取时最新已提交行为止）。
- 响应为 SSE（`text/event-stream`）：每个事件一帧 `id: <seq>` / `event: <kind>` /
  `data: <payload JSON>`（按 seq 升序），末尾一帧 `event: range` 元数据（**不带 `id:` 行**）：
  `{nextBeforeSeq, nextAfterSeq, hasOlder, hasNewer, firstOrdinal, lastOrdinal, turns, count}`。
  空页也发元数据帧，且空页的 `hasOlder=false, hasNewer=false`、游标/ordinal 为 0（没有页边缘
  可探，客户端不会越过尾部死循环）。`firstOrdinal`/`lastOrdinal` 是该页首/末 turn 的 1-based
  展示序号（由会话的 `user.message` 边界计数得出，跨 SQLite/PG/Mem 一致）。
  跨租户/缺失会话在任何 SSE 头写出前 404；未接内核 503；非法参数 400。
- **服务端内存有界**：存储层用 keyset 游标 + 小页扫描（`ScanPage` 默认 200，上限 500）和
  `user.message` 边界索引查询（`LoadTurnBoundaries`/`LoadEventsReverse`）；HTTP 处理器逐帧写出并
  flush，不整份载入日志。100k 事件夹具的堆增长有界测试见 `internal/kernel/range_test.go`。
- 既有 `GET /v1/sessions/{id}/events` 与 `/events/stream` 契约不变；live SSE 仍以
  `Last-Event-ID`/seq 从水位续传。

### chat-surface 窗口化模式（与全量 `hydrate` 并存）

- `ProjectionOptions`：`windowTurns`（默认 200，0 不限）、`pageTurns`（默认 100）、
  `onEvictedTurns(turnIds)`；`hydrateWindow(events, {firstOrdinal?, keep?, preserveHostState?})`
  只重建 turn 相关投影，保留宿主注入的 pending 卡栈/决策行/已知 request 表；裁掉 turn 时同步清
  `turnById`/`toolCallIndex`/`inputsBySeq` 并回调 `onEvictedTurns`。
- `ChatSurfaceEngine` 扩展（冻结的 `types.ts` 不变）：
  - `attachWindowed(source, {partials, pageTurns, windowTurns})`：快照 = 一个 turn 对齐尾页
    （默认 100 turn），随后接 live stream；
  - `loadOlder()` / `loadNewer()`：一次一页（100 turn），并发保护；向更旧翻页越过窗口上限时
    裁剪最新已关闭 turn（开放 turn 永不驱逐，但计入窗口上限：保留 turn 数不得超过 `windowTurns`），
    `loadNewer` 从保留连续前缀末端（`gapCursor`）按 turn 对齐补齐缺口，到达 live 尾后恢复普通
    增量 apply；缺口状态通过 `hasNewer`、`tailBoundarySeq` 与 `gapCursor()` 暴露；
  - 重连 resync / `applyMany` 在窗口化模式下逐事件走窗口化 apply 路径，保留事件缓存、cut/gap
    状态与真实 ordinal 不丢；同一会话重新 attach（partials 开关）走 `reattachStream` 原地复用
    已加载窗口（按 `sessionId`/源身份匹配，重包 tap 包装器，仅重启 live 流）；
  - `windowState()`：`loadedTurns, windowTurns, pageTurns, hasOlder, hasNewer, oldestSeq,
    newestSeq, watermarkSeq, firstOrdinal, headBoundarySeq, tailBoundarySeq, loadingOlder,
    loadingNewer, retainedEventCount`；`retainedEventCount` 是保留事件缓存条数（按保留 turn
    区间裁剪，开放 tail 跨 gap 时也有界）；
  - `PagedEventSource`（`EventSource` + `range({before?, after?, turns?})`）：源不支持 `range`
    时回退旧 `list` 快照路径（`hasOlder=false`）。
- 窗口内 turn 的 `ordinal` 保持真实且唯一：服务端 range 末帧直接给出 `firstOrdinal`/`lastOrdinal`，
  客户端优先用服务端值，缺失时由 `lastOrdinal` 与页内边界数或当前窗口推算；每页的非 guide
  `user.message` 边界 seq 映射到绝对 ordinal（`ordinalsBySeq`），保留 turn 跨重建保持原 ordinal，
  锚定到边界的 turn 取该边界 ordinal，live/resync 新边界从已知会话 turn 数（`knownTurnCount`）
  递增，窗口滑动或补 gap 不重编号、不重复；`manual_compact` 维护 turn、未锚定 turn 以及无新
  `user.message` 的 assistant-only 续跑 turn（`origin=goal_continuation`，如 `POST /run` 重试）
  不是会话边界，不消耗/不推进会话 ordinal，取负数递减的非会话值；UI 只对正数会话 ordinal 渲染
  `#N`（`messages.tsx` 的 `ordinalDetail()` 在 `ordinal <= 0` 时省略 header detail，单测钉住），
  因此不会显示 `#-1`；无 `user.message` 的隐式单段会话保持服务端 ordinal 1。**guide 输入不
  构成 turn 边界**（服务端 `LoadTurnBoundaries`/`CountTurnBoundaries` 与客户端
  `isTurnBoundaryEvent` 一致排除 `delivery="guide"`）。仅展示用。
- live 尾帧在窗口被翻到旧侧时仍会落地：以 `keep="newest"` 滑到最新侧（最旧 turn 离开窗口），
  并在保留前缀与最新 tail 之间留下可补的 gap（`hasNewer=true`、`tailBoundarySeq`、`gapCursor()`），
  `loadNewer` 按缺口游标分段补齐，不会把跨 gap 的事件伪装成连续窗口。

### web 适配层与 UI 哨兵

- `web/src/data/core.ts`：`createCoreEngine(sessionId, {windowTurns, pageTurns})`，默认
  `windowTurns: 300`（3 页，保证 prepend 时锚点与新侧都可达）/ `pageTurns: 100`；移除
  `windowTurns: 500` 与 `limit: 2000` 全量 attach。适配层的 `attachmentsByRequest` /
  `toolResultsByCall` 按事件 seq 与保留窗口裁剪：窗口外条目的附件/工具结果不再驻留（乐观未提交
  条目保留至提交或 `removeOptimistic`）。
- `conversation.tsx`：行列表头尾挂 `window-sentinel-head` / `window-sentinel-tail` 哨兵行
  （`WindowSentinelRow`，文案走 `t("conversation.window.loadingOlder/loadingNewer")`，两种语言
  均有 key）。可见性判定主路径是 NSH `List` 原生 `onViewableItemsChange`（`viewabilityConfig`
  任意可见像素即算可见）：哨兵在 `viewableItems` 中 → 触发对应方向加载；加载后哨兵仍在视口 →
  继续触发下一页；离开视口 → 停止；再次进入 → 再次触发。`onScroll` 上用哨兵行高
  （`onLayout` 记录）与 offset/viewport/contentSize 做确定性回退判定。加载并发由每方向
  in-flight 守卫防重。`sentinelLoadDecision(visible, window)` 与
  `applySentinelDecision(visible, window, load)` 为纯函数并由单测钉住（latch 只由可见性与
  存在性决定，没有 previous 参数），组件实际调用的就是 `applySentinelDecision`（方向无更多页
  时 latch 清零，不是死代码）。
- 适配层 `attachmentsByRequest` / `toolResultsByCall` 按引擎的保留 turn seq 区间
  (`retainedSeqRanges()`) 裁剪，而非按 watermark：开放 tail turn 跨 gap 保留时被驱逐 turn 的
  附件/工具结果不会滞留（jixoai/keel#687 P1）。
- 尾哨兵位于保留窗口末端边界（`tailBoundarySeq`）：更旧分页滑掉的新 turn 位于哨兵之后，滚到
  底部让尾哨兵进入视口即可按 100 turn 重新加载到 live 尾。头哨兵始终在列表头部。
- **锚点保持**：NSH `List` 在 prepend 时保持可见行位置（`maintainVisibleContentPosition` 负责
  底部跟随），窗口化加载不写回读者滚动记忆。
- 既有聊天语义保持：live SSE 尾帧、pending 卡队列、决策流/日志、压缩行、停止/忙碌状态、排序、
  去重、乐观输入与 `hydrate` 全量 API 均不变。
