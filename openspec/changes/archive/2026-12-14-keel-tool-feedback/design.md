# Design: keel-tool-feedback

## Context

工具结果是模型唯一的证据来源。现状里，类型化错误只回答「哪个 code」，成功只回答「写入的
文档」，模型需要自己推断「能不能改、怎么改、改完生效没有」。OwnerBot 的误判
（`create_bot` conflict → 「不能修改」）是这条缺口的直接后果。

本 change 定义 additive 的反馈形状：错误带 `hint` 与 `next_action`，成功带 `state`，
能力边界进 schema/description。所有既有字段保留，权限语义与 action 行为不变。

## Goals / Non-Goals

**Goals**

- 每个 owner 错误都有非空 `hint`；可修复的错误有 `next_action`（动作名 + 可直接复制的示例）。
- `create_bot` conflict 必定指向 `update_bot` / `archive_bot`，并列出闭集动作。
- 权限类错误点名精确 key、scope 与获得方式；未知 key 给 catalog 最近邻。
- coherence / 团队 preflight 错误点名「工具 → 缺失键」「成员 → 不可用工具/缺失键」。
- 成功变更带 `state.changed` 与有效状态（tools、permissions、effectivePermissions、revision）。
- `owner` schema 的 `action` 是 enum；描述自述「不支持 → 用哪个 action」。

**Non-Goals**

- 不改权限模型、scope、grant 判定、toolauth requirement 或 action 业务行为。
- 不改 store/HTTP 错误码；不引入新 action。
- 不迁移 model/provider/sandbox 工具；它们后续复用 `ToolFeedback`。
- 不删除、不改名任何既有 JSON 字段。

## Decisions

### D1. 反馈是 additive 的 envelope 扩展

`internal/toolsurface/feedback.go` 定义：

```go
type ToolFeedback struct {
    Hint       string          `json:"hint,omitempty"`
    NextAction *ToolNextAction `json:"next_action,omitempty"`
    State      *ToolState      `json:"state,omitempty"`
}
type ToolNextAction struct {
    Tool    string         `json:"tool"`
    Action  string         `json:"action"`
    Example map[string]any `json:"example,omitempty"`
}
type ToolState struct {
    Changed []string       `json:"changed"`
    Values  map[string]any `json:"values,omitempty"`
}
```

`ErrorResultWithFeedback` 把反馈合并进既有 `error` 文档；`WithFeedback` 合并进成功文档。
`ErrorResult` 保持原签名（零反馈），其他工具不需要一次性迁移。`Example` 包含 `action`
字段，模型可直接把它作为下一次调用的参数。

### D2. 错误 hint 的合成：code 兜底 + 调用点上下文

owner 的 `ownerRefusal` 统一调用 `ownerErrorFeedback(code, message, extra)`：

- 先按 code 给出兜底 hint（保证**每个** code 非空，包括 `not_implemented` / `capacity` 等
  未来路径）；
- 调用点把已知事实放进 `extra`（`botId`、`teamBotId`、`permission`、`tool`、
  `unusableTools`、`missingPermissions`、`members`、`username`），合成具体 hint 与
  `next_action`；
- `next_action` 只在存在另一个模型可调用 action 时给出；`not_wired` / `run_scope_missing`
  这类接线故障只给 hint，不诱导模型换参数重试。

关键分支的固定文案：

- **create_bot 已有 botId**：`botId "<id>" already exists, so create_bot cannot create it
  again. To modify ... call update_bot {...}; to retire it, call archive_bot {...}. Do not
  retry create_bot with this id. owner actions: ...`
- **update_bot 缺 grant**：`Changing a Bot's permissions requires account.permission.grant,
  which this caller does not hold ... Ask a tenant owner to grant account.permission.grant
  to this Bot at tenant scope ... To change only name/instruction/tools/model, omit the
  permissions field. list_permissions {"held":true} ...`
- **未知权限键**：`permission key "<key>" is not in the catalog. Nearest valid keys: ...
  Call list_permissions ...`
- **coherence**：`Declared tools require permission keys ... Tool -> required key: write ->
  file.write. Add the missing keys ... or remove the tools.`
- **全员 unusable**：`Every roster member is unusable ... Per member: weak-a: unusable tools
  [write], missing permissions [file.write]; ...`

未知键的最近邻用 Levenshtein 距离在 `access.All()` 上排序，最多 3 个；只从 catalog 取候选，
绝不发明键名。

### D3. 成功 state：changed 是字段级事实，values 是有效状态

- `create_bot` → `changed: ["bot.created"]`；`values` 含 `botId/name/tools/permissions/
  effectivePermissions/permissionsAvailable/modelKind`。
- `update_bot` → `changed` 是实际发生变化的字段（name/instruction/modelKind/tools/
  permissions/defaultModel）；`values` 同上，`effectivePermissions` 在写事务后用
  `effectiveBotPermissions` 重读（Account grants ∩ Harness），读取失败时
  `permissionsAvailable:false`，不把失败变成写入错误。
- `archive_bot` / `archive_team` → `changed: ["archived"]`。
- `create_team` → `changed: ["team.created"]`，`values.revision` 为 seal 后的 revision，
  `members` 为逐成员诊断（含 `missingPermissions`）。
- `update_team` → `changed` 为 name/mission/roster 中实际变化的字段 + `revision`；
  `values.revision` 为 CAS 后的新 revision。
- `list_*` → `changed: []`，`values` 为 count/catalogSize 等只读事实，保持形状一致。

`effectivePermissions` 必须是实时交集，不能直接回显 Harness 列表：否则被撤销的 grant 会被
成功结果伪装成仍然有效。

### D4. 能力边界进 schema 与 description

`ownerSchema` 改用 `schemaWithActions(ownerActions, ...)`：`action` 属性的 `enum` 精确等于
`ownerActions`。描述新增三段：

1. 闭集动作清单与「These are the ONLY supported operations」；
2. `Not supported -> use` 映射（delete→archive、modify→update_bot、rename team→update_team、
   grant→update_bot/create_bot、discover keys→list_permissions、find handle→list_*）；
3. `hint` / `next_action` / `state` 的真实示例。

enum 只负责让模型在首次调用前看到闭集；registry 校验使用 `actionTool` 提供的开放
`validationSchema`（`agenttool.ArgumentValidator`），因此拼错的 action 不会被通用 validator
替换成无结构的 `ValidationErrorResult`，而是进入 owner backend 的 typed `unknown_action`
（带 `availableActions` + hint + next_action）。

### D5. 为什么 feedback 在 toolsurface 而不是各工具里

`hint` / `next_action` / `state` 是模型面契约，不是 owner 私有格式。放在 `internal/toolsurface`
可以让后续 model/provider/sandbox 工具直接复用同一个构造器与 JSON 形状；owner 的领域语义
（哪个 action 能修复哪个错误）留在 `cmd/keel/owner_feedback.go`，不污染通用层。

## Risks / Trade-offs

- **描述变长**：模型上下文略增；换来的是首次调用即可见的能力边界，避免失败的往返。
- **state 的额外读**：仅成功变更时重读 effective permissions；失败时降级为
  `permissionsAvailable:false`，不影响写入结果。
- **enum 与 typed unknown_action 并存**：advertised schema 的 enum 只做能力边界展示；
  registry 以开放的 validation schema 校验，out-of-set action 得到 typed `unknown_action`
  （含 hint/next_action），不会退化成无结构的 schema 错误。
- **not_wired / backend_error 无 next_action**：这类故障不是换 action 能修的，给出
  `list_*` 验证或明确要求报告 operator，避免诱导无效重试。

## Migration

无数据迁移。JSON 字段只增不改；旧客户端忽略新增字段即可。
