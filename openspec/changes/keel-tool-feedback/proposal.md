# Proposal: keel-tool-feedback

## Why

OwnerBot 实测（jixoai/keel#158）：需要给已有成员补权限时，它先用 `create_bot` 传同一个
`botId`，撞 `conflict` 后直接得出「不能改、只能重建」的结论，还声称「没有 update」。实际
`update_bot` 早已存在并在描述里。复盘不是模型笨，而是工具反馈不合格：

1. `create_bot` 在 `botId` 已存在时只返回 `conflict`，消息没有点名 `update_bot`；
2. `owner` 描述把动作清单埋在长段落里，模型出错后没有动机重读；
3. 工具没有能力边界自述，模型只能靠试错发现「不能做什么」；
4. 错误结果没有 `hint` / `next_action`，成功结果没有可自证的状态。

一个合格的工具必须同时回答三件事：成功时「改了什么、现在的有效状态是什么」；失败时
「为什么、下一步用哪个 action、参数长什么样」；以及「哪些操作根本不支持、应该换成哪个
action」。本 change 把这三件事固化成所有内置工具共用的反馈形状，并先修 `owner` 的具体回归。

Fixes: jixoai/keel#158.

## What Changes

### T1 通用反馈形状（`internal/toolsurface`）

新增 `ToolFeedback{Hint, NextAction, State}`：

- `hint`：一句可执行的解释（错误必有，成功可选）；
- `next_action`：`{tool, action, example}`，`example` 是可直接复制的完整参数（含 `action`）；
- `state`：`{changed, values}`，成功变更时给出「改了什么」与「现在的有效值」。

反馈只做加法：错误仍落在 `error.{code,tool,message,...}`，成功仍是各 action 自己的文档；
`hint` / `next_action` / `state` 合并到同一层，不重命名、不删除任何既有字段。

### T2 owner 错误反馈（具体回归）

- `create_bot` 撞已有 `botId`：`conflict` 的 hint 点名 `botId` 已存在，给出
  `update_bot {botId, ...}` 与 `archive_bot {botId}`，并列出完整闭集动作；`next_action`
  指向 `update_bot` 且示例带 `botId`。
- `update_bot` 缺 `account.permission.grant`：hint 点名该键、说明需要 tenant scope 的授权、
  给出「省略 permissions 只改其他字段」的替代路径与 `list_permissions {held:true}` 自查。
- 未知权限键：hint 从 `access.All()` 计算最近邻键（Levenshtein），并指向
  `list_permissions`。
- 声明的工具缺权限（coherence）：hint 给出 `tool -> required key` 对，建议补键或删工具。
- 团队全员 unusable：hint 逐成员列出 unusable tools 与 missingPermissions（诊断新增
  additive 字段 `missingPermissions`）。
- 其余冲突/找不到/归档/修订 CAS/参数缺失/后端故障/未接线/缺运行作用域等错误，按错误码
  生成非空 hint；可修复的给 `next_action`。

### T3 owner 成功状态

`create_bot` / `update_bot` / `archive_bot` / `create_team` / `update_team` /
`archive_team` 成功结果带 `state`：`changed` 是本次变更的字段（创建为
`bot.created` / `team.created`，归档为 `archived`，更新为 `name`/`tools`/`permissions`/
`revision` 等），`values` 含 `tools`、`permissions`（Harness 收窄）、`effectivePermissions`
（Account grants ∩ Harness 的实时重读）、`permissionsAvailable`、团队 `revision` 与成员诊断。
只读 action 也带 `state {changed: [], values: {count...}}`，保持形状一致。

### T4 能力边界自述

`owner` 的 JSON schema 把 `action` 改为闭集 `enum`；描述改为「闭集动作清单 + Not supported
-> use 映射 + hint/next_action/state 示例」。模型在第一次调用前就能看到完整能力边界，
不必靠失败试错。

### T5 回归与门禁

以 OwnerBot 真实序列为 fixture：成功创建 → 重复创建撞 conflict（断言 hint 含
`update_bot`）→ 缺 grant 的 update_bot（断言 hint 含 `account.permission.grant`）→
补权成功（断言 state 含 effectivePermissions）。另有错误路径表（每个可达错误码 hint 非空）、
未知权限键最近邻、团队全员 unusable 成员清单、成功 state 且字段未改名、schema enum 与描述
边界断言。门禁：`gofmt -l`、`go vet ./...`、
`go test -race -p 1 ./cmd/keel ./internal/toolsurface ./internal/botteam -count=1`、
`openspec validate keel-tool-feedback --strict`。

## Impact

- 代码：`internal/toolsurface/{feedback.go,errors.go,surface.go,owner.go}`；
  `cmd/keel/{owner_tool.go,owner_feedback.go}`；对应测试。
- 不改权限语义、不改 action 行为、不改 store/HTTP/toolauth 判定；仅新增反馈字段。
- 不动 model/provider/sandbox 工具；它们后续按同一 `ToolFeedback` 形状接入。
- 既有 JSON 字段全部保留；新增字段对旧调用方是 additive。
