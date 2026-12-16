# Tasks: keel-decision-batch-skip

## 1. harnessext 决策原语

- [x] 1.1 `DecisionQuestion` / `Decision.Questions` / `Decision.Answers` /
      `Decision.Remaining` / `Decision.SkipAllowed`；`DecisionAnswer` 增加
      `QuestionID`、`Skipped`；`OpenDecisionRequest` 增加 `Questions`；
      `AnswerDecisionRequest` 增加 `QuestionID`、`Skip`。
- [x] 1.2 `Open` 校验并归一化问题：题 id 唯一非空、每题 prompt/options 合法、
      option id 唯一、单题归一化回顶层兼容字段、审批类 `skipAllowed=false` 且拒绝多题；
      reopen 同 `requestId` 比对 `questions` 身份。
- [x] 1.3 `Answer` 状态机：目标题解析、skip 校验（审批/动作门/`skipAllowed` 拒绝，
      `ErrDecisionSkipNotAllowed` 包装 `ErrInvalidDecision`）、逐题锁定、幂等重放
      （无事件/无副作用）、中间 `question_answered`、末题 `answered` 结算全量并唤醒
      `Wait`/hook/stream。
- [x] 1.4 `decisionDoc` 持久化 `questions`/`answers`；Memory 与 Tasks store 深拷贝；
      SQLite/PG 重启后部分锁定与 `skip` 可续答。`rowToDecision` 派生 `Remaining` 与
      `SkipAllowed`。

## 2. harnessapi HTTP 与 capability 门

- [x] 2.1 `openDecisionRequest`/`answerDecisionRequest` 增加字段并透传；
      作答响应带 `remaining`；错误映射 400/409 不变（skip 非法 400）。
- [x] 2.2 `/v1/capabilities` 增加 `decision.batchClarify`、`decision.skip`；
      `openDecision` 的 `questions[]` 与 `answerDecision` 的 `skip` 按同源 feature
      fail-closed。
- [x] 2.3 SSE 帧 data 增加 `questions`、`answers`、`remaining`；快照/列表/读取同形。
- [x] 2.4 审批/插件/bridge/command 等消费面检查：answer 结构透传新字段（审批仍只认
      deny 选项），provenance 只在 valid 单题终态记录。

## 3. 消费面与文档同步

- [x] 3.1 `internal/accessgate/matrix.go`：路由无新增，确认 decisions 路由与
      freeze-guarded 声明保持覆盖（`CheckRoutes` 测试）。
- [x] 3.2 `docs/HARNESS.md`、`docs/CHAT-SURFACE.md`、`site/docs` 端点/审批页记录
      `questions[]`、`questionId`、`skip`/`skipped`、`remaining`、
      `decision.question_answered`、两个 capability 与错误状态（400 skip 非法/409 锁定冲突）。
- [x] 3.3 Web / chat-surface：`DecisionView`/`DecisionQuestionView`、
      `parseDecision`、`decisionRowOf`、projection、store/http answer 透传
      `questionId`/`skip`、`remaining`/`answers`/`skipped`；ApprovalCard 多题与 skip 渲染，
      单题卡保持原行为；`App.tsx` 注册 client capabilities。

## 4. 验收测试

- [x] 4.1 harnessext：单题兼容、多题部分锁、末题结算、重复作答幂等（同答案无新事件、
      异答案 409）、skip、all-skip、审批类 skip 拒绝、跨会话不串、wait 仅末题返回。
- [x] 4.2 harnessext SQLite + PG：部分锁定/kill-reopen 后未答决策仍在且可续答；
      持久化答案与 skipped 字段一致（PG 无 DSN 时按约定 skip）。
- [x] 4.3 harnessapi：HTTP 打开/作答/列表/SSE/快照、`remaining`、skip 400、锁定 409、
      幂等 duplicate、capabilities 两个 feature 及未接线 fail-closed、跨会话 404。
- [x] 4.4 cmd/keel：真实 `keel serve`（SQLite lite）重启/`kill -9` 后未答决策可续答；
      `go test` 相关包（harnessext、harnessapi、store、accessgate、access、httpapi、cmd/keel）。
- [x] 4.5 Web/chat-surface 决策解析/投影/UI 测试；`openspec validate keel-decision-batch-skip --strict`、
      `go vet ./...`、gofmt 改动文件为空、`node site/scripts/check-citations.mjs`。

## 5. 收尾

- [x] 5.1 commit（带 `🤖jixoai/keel@cutting240⌨️`）、push、开 PR（base main，不 merge）。
- [x] 5.2 PR 正文记录变更、测试命令/结果、关键 file:line、未覆盖项/Owner 待决。
