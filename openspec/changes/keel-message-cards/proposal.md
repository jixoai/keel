# Proposal: keel-message-cards

## Why

Owner 在 #231 第 10 条定下了输入区的本质：**输入框是一个「消息卡片」堆**，不是一条文本框。
排队中/引导中的消息都应该是卡片，可随时回到卡内编辑；编辑中的卡片及其之后的卡片冻结不发送；
「停止」是会话动作而不是卡片动作；发送=创建卡片；队列/引导与发送融合。

现状与这个模型有三处结构性冲突：

1. 输入区只有**一条**草稿（`composer` 的 draft/attachments），队列只是只读列表 `QueueCard`，无法回编辑。
2. 队列项没有「编辑中/冻结」的服务端事实：`QueueItemView` 只有 `requestId/text/delivery/immediate`，
   多端（web/TUI/原生）各自猜本地状态，无法共享同一真值。Owner 要求明确：同一用户在多个客户端
   看到的卡片状态必须一致（#231）。
3. 排队中的输入没有「撤回/修改」API：`POST /input` 一旦提交就进 ledger 等下一轮，无法编辑或删除。

## What Changes

- **服务端事实**：`user.message` 事件 payload 增加可选 `editing` 标记（`input.edit` 事件切换），
  以及 `input.withdraw`（撤回未消费输入）。`GET /v1/sessions/{id}` 的投影增加
  `pendingInputs[]`（含 `requestId/text/delivery/attachments/immediate/editing/createdAt`），
  作为所有客户端卡片的唯一真值。
- **编辑 API**：`PATCH /v1/sessions/{id}/inputs/{requestId}` 修改未消费输入的 `text`/`attachments`/
  `delivery`（仅当状态 `queued|guide` 未消费）；`DELETE .../inputs/{requestId}` 撤回未消费输入。
  两者 MUST 幂等（同一 requestId 重复调用返回同一结果），MUST 拒绝已消费输入（409 `input_consumed`）。
- **冻结规则（服务端权威）**：一个输入被置为 `editing` 时，客户端 MUST 把它及其之后（按 seq）
  的未消费输入视为冻结，不发送；解除 editing 或提交后才解冻。冻结判定由 `pendingInputs` 的
  `editing` 字段驱动，客户端不得自造。
- **UI 结构**：输入区从「一条草稿」改为「草稿卡 + 队列卡堆」，每张卡可进入卡内编辑；
  「停止」移出输入区、放到会话动作区；发送按钮=创建卡片，队列/引导作为卡片的投递方式融合在卡内。
  （UI 表现由 vision 按 DESIGN-LANGUAGE-V2 决定，本 change 只定状态与事件契约。）

## Impact

- 后端：`internal/httpapi`（PATCH/DELETE inputs）、`internal/kernel`（input.edit/withdraw 事件与校验）、
  `internal/store`（未消费输入的查询与幂等写）、`packages/chat-surface`（QueueItemView 扩展）。
- 前端：`web/src/data/{contract,store}.ts`、`composer.tsx` 的队列投影读服务端 `pendingInputs`。
- 无新增表：未消费输入本就在事件账本里；`editing` 是事件事实，不是新列。

## Non-goals

- 不改变已消费的回合语义、不改变 SSE 主通道、不改 queue/guide 的投递时机规则。
- 不在本 change 里决定卡片的视觉样式（交给 design/DESIGN-LANGUAGE-V2.md）。
