# Design: keel-decision-batch-skip

## Context

见 `proposal.md`。当前决策原语（`internal/harnessext/decisions.go`）：

- `DecisionRow` 是 tasks 表的一行：Input 存题目（`decisionDoc`），Checkpoint 存
  journal，Outcome 存单个 `DecisionAnswer`；SQLite 与 PostgreSQL 都走同一个
  `TasksDecisionStore`，没有额外 schema。
- `Answer` 在 keyed lock 下读行、`normalize` 超时、校验 option/free-text，然后一次
  性写 `Status=answered`、`Answer`、journal、cancel timer、notify waiter、hook、stream。
- `Wait` 阻塞到 `Status.Terminal()`；中间态不存在。
- `Decision.Answer` 是单个答案；`DecisionEvent` 有 opened/answered/timed_out/
  cancelled/paused/resumed/extended。
- `GET /v1/capabilities` 的 decisions.* 三项与 `s.cfg.Decisions != nil` 同源。

## Goals / Non-Goals

- Goal：一个决策承载多题；逐题锁定、幂等、持久化、末题结算全量。
- Goal：skip 是正式答案（`skipped: true`），审批/动作门类别拒绝 skip；单题线协议兼容。
- Goal：capabilities 暴露 `decision.batchClarify` / `decision.skip` 并按同源 fail-closed。
- Non-goal：新增数据库表/迁移；改变审批 provenance 模型；给决策加新 kernel event kind。
- Non-goal：在服务端实现 asker/BFF 的编排策略；Keel 只提供原语与线协议。

## Decisions

1. **单题是特例，不搞两套存储。**
   - `Questions` 只有 `len >= 2` 时才进入批处理状态机；`len == 1` 时把
     `prompt/options/allowFreeText` 归一化回顶层字段，仍走单题路径（一答即
     `answered`，写 `Answer`），同时保留 `Questions[0]` 供新客户端读取 `skipAllowed`。
   - 无 `questions[]` 的历史单题行保持原样，`Questions`/`Answers` 省略。
   - `Remaining` 由 `rowToDecision` 派生：open 单题=1、批处理=未答数；终态=0。

2. **多题状态机使用 `Answers map[string]DecisionAnswer`，持久化在 `decisionDoc`。**
   - `decisionDoc` 增加问卷 `questions` 与逐题答案 `answers`；Input 每次 Save 重写，
     因此重启/切会话/`kill -9` 后部分锁定状态仍在。单题仍写 Outcome 的 `answer`，
     既有行无需迁移。
   - `Decision.Answers` 只在多题决策暴露；`Decision.Answer` 只服务单题（兼容旧客户端）。
   - 批处理每题的答案写入 `DecisionAnswer{QuestionID, OptionID, Text, Skipped, At,
     AnsweredBy, AnsweredByKind}`；`sameAnswer` 比较 `OptionID`、`Text`、`Skipped`，
     不比较 questionId/actor（目标题已由请求解析固定）。

3. **逐题锁 = 行级 keyed lock 下的“该题已有答案即锁定”。**
   - 请求先解析目标题：批处理必须有 `questionId` 且命中；单题接受空或唯一
     `questionId`；无 `questions[]` 的单题不接受 `questionId`。
   - 目标题已有答案：同内容→`duplicate=true` 且零事件/零 hook/零 stream；不同→
     `ErrDecisionConflict`(409)。其他未答题不受影响。
   - 中间题：append `question_answered` journal（Answer 为该题答案），保持
     `status=open`、保留 deadline；不 notify waiter、不 cancel timer、不发
     `decision.answered` hook/帧。
   - 末题：append `answered` journal，`status=answered`、`AnsweredAt`、清 paused、
     cancel timer、notify waiter、emit `decision.answered` hook/帧。`Wait` 因此在
     任何未答题存在时继续阻塞。

4. **skip 是答案形状而不是选项。**
   - `Skip=true` 要求 `optionId=text=""`；`DecisionAnswer.Skipped=true`。skip 与普通
     选项答案一样参与幂等/锁定/结算。
   - `decisionKindAllowsSkip(kind)` 拒绝 `approval`、`approval.*`、
     `sandbox.guardian` 以及服务端动作门 `plugin.*`/`command.*`/`mcp-app.*`；
     未知题 `skipAllowed=false` 也拒绝。返回 `ErrDecisionSkipNotAllowed`
     （包装 `ErrInvalidDecision`，HTTP 400），消息明确指出需要改用 deny 选项。
   - 批处理逐题看 `question.skipAllowed`；审批类在 Open 时把 `skipAllowed` 归一化为
     false（并拒绝多题 approval，审批仍是单题屏障）；单题无 `questions[]` 时非审批类
     默认允许 skip，`Decision.SkipAllowed` 暴露派生事实给 UI。

5. **多题 approval 不支持。**
   审批 provenance 是单 option/text 行；若允许批处理 approval，审计会丢失/语义
   不清。Open 对审批类 + `len(questions)>1` 返回 400；单题 approval 不变。

6. **capabilities 与 handler 读同一个门源。**
   - `Server.decisionFeatureEnabled(name)` 要求 `s.cfg.Decisions != nil`；
     `decision.batchClarify` 与 `decision.skip` 都由它决定。
   - `openDecision` 对带 `questions[]` 的请求、`answerDecision` 对 `skip=true` 的请求先查
     同源 feature；未声明时 fail-closed（400）。未接线 `Decisions` 时既有 503 先返回。
   - web 客户端在 `App.tsx` 注册两个 client capability，UI 可按 `can()` 隐藏批量/skip。

7. **HTTP/SSE 字段是增量的。**
   - `openDecisionRequest` 增加 `questions`；`answerDecisionRequest` 增加 `questionId`、
     `skip`（`decodeBody` 依旧 `DisallowUnknownFields`）。
   - 作答响应增加顶层 `remaining`；SSE 帧 data 增加 `questions`、`answers`、
     `remaining` 与已有 `answer`；快照自然携带完整 `Decision`（含新字段）。
   - 新 journal/stream 事件类型为 `question_answered` / `decision.question_answered`。

## 单进程每会话（不变量）

- 决策 broker 的 waiter、超时 timer、SSE ring、逐题 keyed lock 全部是**进程内**状态；
  持久化行（tasks 表 Input/Checkpoint/Outcome）只用于**同进程崩溃重启恢复**：重启后
  重读行、重挂 deadline、继续作答。恢复能力由 SQLite/PG 重启用例与真实 `kill -9` 用例
  覆盖。
- `TasksDecisionStore.Save` 走既有的 `store.SaveTask` 整行 UPDATE，没有 CAS/版本条件；
  同一决策在两处同时作答时后写覆盖先写。这不是本 change 引入的回归：在它之前，
  `Wait`/waiter/超时 timer 就已经是进程内的，同一 session 本来就不可能由两个副本同时
  服务。
- 因此把它写成**显式架构不变量**而不是隐含假设：**同一 session 同一时刻只由一个副本
  服务**。多副本部署沿用 `docs/MATURITY.md` 的 PG 单主 + 无状态 + 租约模型（租约路由
  把 session 固定到一个副本），决策面属于「单副本每会话」；跨副本并发作答**不在支持
  范围**，`internal/harnessext/decisions_batch_test.go` 的双 broker 防御测试钉住当前
  行为（后写覆盖 → 决策停留 open），防止有人误把它当能力。
- 不改 `store.SaveTask` 的通用语义（调用面太大，属另一个 change）。若未来要支持跨
  副本共享作答，需要另立 change：DB 层原子读-合并-写（CAS/版本号/单写者）加上跨进程
  唤醒机制，本原语不提供。

## Risks / Trade-offs

- [旧客户端收到带 `questions[]` 的单题决策] → 顶层 prompt/options/allowFreeText 已从
  唯一题归一化，答案仍写 `answer`；旧客户端忽略未知字段即可。
- [多题决策部分答完就超时] → `Answers` 保留已锁题，终态 timed_out，未答不再可答；
  `remaining=0`，审计仍可从 `answers` 看到已答内容。不自动把跳过当同意。
- [重放乱序/跨会话] → keyed lock + tenant/session/decision 三元键 + 持久化行；
  跨会话/跨租户答案 404，未答决策保持原状。
- [批处理行体积] → 每题选项/提示与答案在既有 body cap（`maxDecisionQuestions=32`）
  内有界；journal 仍按每题一条，不新增无限的调整型条目。

## Migration Plan

无 schema/接口破坏：新增 JSON 字段与可选请求字段；旧单题行按原路径读取。
rollback 只需回退代码；已写入的多题行在原版本上按未知字段忽略（但旧 broker 无法
续答多题，属回退期的预期降级）。

## Open Questions

无。
