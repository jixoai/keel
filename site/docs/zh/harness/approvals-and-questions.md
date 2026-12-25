# 审批与问句

不会发问的智能体只能猜。因此 Harness 有一个一等原语——**decision**——应对一切需要人回答的
事情：工具审批、澄清问句、选项抉择。

设计规则与其他部分一致：原语住在产品层，账本的词汇表不增长。Decision **不是**内核事件
kind（`internal/kernel/validate.go:46`）；它是投影到既有 tasks 记账表上的 durable 行，
带答案日志（`internal/harnessext/doc.go`）。

## 1. 原语

```
open ──▶ （等待中）──┬─▶ answered     （选项和/或自由文本；答案即终局）
                     ├─▶ timed_out    （有界；默认 5m，上限 24h）
                     └─▶ cancelled    （会话被取消）
```

- 状态：`open`、`answered`、`timed_out`、`cancelled`
  （`internal/harnessext/decisions.go:34`）。
- 答案是选项 id、自由文本、两者（仅当 decision 声明了 `allowFreeText`），或一次刻意的跳过
  （`skip: true`，记录为 `skipped: true` 且 `optionId`/`text` 为空）。审批类（kind
  `approval`、`approval.*`、`sandbox.guardian`）与服务端动作门拒绝 skip
  （`ErrDecisionSkipNotAllowed`，HTTP 400），应改用 deny 选项
  （`internal/harnessext/decisions.go:896`、`internal/harnessext/decisions.go:917`）。
- 一个 decision 可以带 `questions[]`（`questionId`、`prompt`、`options`、`allowFreeText`、
  `skipAllowed`）。多题决策的每题独立锁定：未答完时 decision 保持 `open` 且 `remaining`
  递减，全部答完（含 skip）才结算为 `answered`（`DecisionQuestion`，
  `internal/harnessext/decisions.go:87`）。
- 超时按 decision 设界：open 时的 `timeoutMs`，默认 5 分钟，上限 24 小时
  （`internal/harnessext/decisions.go:406`、`internal/harnessext/decisions.go:406`）。
- 每会话对进程内记账设界（512 条 decision）；durable 行本身无上限，但一个打开数千条
  decision 的会话是 bug（`internal/harnessext/decisions.go:412`）。
- 原语是**单副本每会话**：waiter、超时 timer、逐题锁都在本进程内，durable 行只用于
  同进程崩溃重启恢复。多副本部署把 session 路由到一个副本（PostgreSQL 单主 + 租约），
  跨副本并发作答同一条 decision 不在支持范围（见 `docs/RUNBOOK.md` 决策面约束与
  `docs/MATURITY.md`）。
- 被 skip 的 MCP elicitation（`mcp.elicitation`）记录 `skipped: true`，服务端对该轮
  `input_required` 回答 `{"action":"cancel"}`：对 elicitation 而言 skip **就是** cancel，
  绝不是隐式 accept。

## 2. 身份与幂等

两把键，都是 durable，处于不同层级：

| 键 | 作用域 | 含义 |
| --- | --- | --- |
| `requestId`（开题者的键） | 问题 | 同一键开两次返回同一条 decision（`DecisionIDFor`，`internal/harnessext/decisions.go:622`） |
| `decisionId`（确定性 UUID） | 答案 | 作答幂等：同一答案重放为 no-op；*不同*答案是冲突，绝不覆盖 |

答案语义，与实现逐字一致（`internal/harnessext/decisions.go:827`）：

- 相同答案（含相同 skip）重放 → 返回该行且 `duplicate=true`，不产生新的 journal/hook/stream 事实；
- 已锁定/已答但答案**不同** → `ErrDecisionConflict`（HTTP 409）；
- 已是 `timed_out`/`cancelled` → `ErrDecisionClosed`（HTTP 409）；
- 未知选项 id、不允许时使用自由文本、未知/缺失 `questionId`、`skip` 同时带答案，或在
  不允许跳过处 skip（`ErrDecisionSkipNotAllowed`）→ `ErrInvalidDecision`（HTTP 400）。

多题决策中，答一题只锁定该题：其余题仍可答，decision 保持 `open`，中间 journal/stream
条目为 `question_answered`。同题同答案重放幂等，异答案 409；逐题答案保存在 tasks 行文档中，
因此重启/`kill -9` 后 SQLite 与 PostgreSQL 都能续答同一批已锁题。

由于 decision id 是确定性的，网络故障后重发作答的客户端会收敛，而不是把对话分叉。

## 3. 一条问句的生命周期

```
run（模型或工具策略需要人来拍板）
  │  DecisionBroker.Open {requestId, kind, prompt, options, questions?, skipAllowed, timeoutMs}
  │    ├─ durable 行落库（tasks 记账表）                       decisions.go:746
  │    ├─ 发出 hook：decision.opened                          hooks.go:25
  │    └─ 排定超时（有界、可取消）                            decisions.go:749
  ▼
客户端看到问题
  │  GET  /v1/sessions/{id}/decisions            （列表）
  │  GET  /v1/sessions/{id}/decisions/{decisionId}
  │  POST /v1/sessions/{id}/decisions/{decisionId}  {optionId?|text?|skip?|questionId?}
  │    └─ 首个答案胜出；hook：decision.answered              decisions.go:925
  ▼
等待者恢复
  │  DecisionBroker.Wait 返回终态 decision                    decisions.go:932
  ▼
run 继续（或结算）——答案重新成为事实
```

取消会话会一次取消其全部未决 decision——`CancelSession`
（`internal/harnessext/decisions.go:1048`）——被停止的 run 绝不会留下无人可答的问题。

broker 也是答案日志的唯一居所：行自带有序事件（`DecisionEvent`
`internal/harnessext/decisions.go:242`），运维因此无需触碰账本就能重建「何时问、何时答」。

## 4. 抵达客户端

Decision 以两种等价方式暴露给客户端：

1. **HTTP**——`/v1/sessions/{id}/decisions` 路由，由产品 API 与其他 `/v1` 路由挂在一起
   （`internal/harnessapi/api.go:645`）。wire 类型是 `Decision` 文档（id、kind、prompt、
   options、questions、answers、remaining、skipAllowed、recommendation、status、answer、时间戳）。
2. **投影**——UI 消费 `decision` 事件。宿主可以把决策 API 的事件喂进去，或从 SSE 邻近通道
   合成同形状事件；投影只认识事件形状，从不访问该 API（`docs/CHAT-SURFACE.md` §3）。

投影把未作答的 decision 当作**中断**：带未决 decision 结束的 run 不是「完成」；AG-UI 客户端
收到 `RUN_FINISHED {outcome: {type: "interrupt", interrupts: [...]}}`，其中
`interrupt.id = decisionId`（`docs/CHAT-SURFACE.md` §7）。人的答案随后开启新的 run——问题
永不阻塞 worker 线程。

若部署没有装配 decision broker，路由返回 503，且 `GET /v1/capabilities` 报告
`"decisions": false`，客户端据此隐藏该区域而不是瞎猜（`internal/harnessapi/api.go:869`）。
能力文档同时暴露 `decision.batchClarify` / `decision.skip`；未声明这些能力的部署会拒绝
`questions[]` 与 `skip` 请求（fail-closed），客户端据此隐藏批量/跳过控件而不是猜测。

## 5. Decision 不是什么

- **不是内核事件。** 内核从不知道审批的语义；它只会看到被提交的下一条
  `user.message`/`assistant.message`（`internal/harnessext/doc.go`）。
- **不是 hook。** Hook 观察；decision 询问并阻塞。Hook 总线携带
  `decision.opened`/`decision.answered`，作为原语的*通知*（`internal/harnessext/hooks.go:25`），
  而不是机制本身。
- **不是 UI 状态。** UI 可以乐观渲染，但 durable 行才是答案的权威；刷新会从 API 重新读取。

## 6. 面向插件的审批（已实现）

插件标准新增两个消费者，二者都建在同一原语之上并已交付：

1. **生命周期写。** `install`、`enable` 与 `update` 是 durable 审批，不是默认值——安装插件
   意味着采用运维没写的代码（`internal/harnessapi/plugin_approval.go:433`）：

   ```
   POST /v1/plugins/install {"path": "..."}                       → 202 {"approvalRequired": true, "decision": …}
   POST /v1/plugin-approvals/{decisionId} {"optionId": "allow"}    （人作答）
   POST /v1/plugins/install {"path": "...", "decisionId": "..."}   → 201（或被拒 409）
   ```

   decision id 由 `(tenant, action, requestId-or-target)` 派生，因此为某个动作或某个包打开的
   问题无法授权另一个。拒绝与超时永不抵达管理器，并以 `refused` 结果记入审计。插件写来自设置
   页而不是聊天回合，因此其 decision 行住在租户作用域的 session 命名空间，而不是某个 run 的
   session。

2. **插件 UI 请求。** 插件页可以通过桥打开自己的问题——`POST /v1/plugins/{id}/bridge/approve`，
   再用 `/v1/plugins/{id}/bridge/approvals/{decisionId}` 这一对读取或作答
   （`internal/harnessapi/plugin_bridge.go:75`）。问题带 `plugin-bridge:` 前缀，以便与其他
   问题区分；整个桥要求插件处于 enabled。

两条路径都没有引入第二套问句机制：它们都是上文所述的 `Decision` 行、答案日志与有界超时
（[权限](/zh/harness/plugins/permissions)、[生命周期](/zh/harness/plugins/lifecycle)）。
