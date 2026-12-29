# identity-access

## ADDED Requirements

### Requirement: Owner Bot 可按 botId 枚举可见 Session

`owner` 工具闭合 action 集 MUST 包含 `configure_cu` 与只读的 `list_sessions`。
`list_sessions {botId?, limit?, includeArchived?}` MUST 返回调用者可见的会话（按 botId
过滤时只返回该 bot 的；`includeArchived` 默认 false；`limit` 默认 50、上限 200 并有界）。
每个候选 MUST 经 `access.Visible(session.read, "session", ids)` 关系过滤，MUST NOT 用
scope 绕过关系：缺 `session.read` 或对候选无关系 MUST 返回 typed `permission_denied`（不
是空列表），且 MUST NOT 泄露不可见会话 id 或标题。

#### Scenario: 只返回可见会话
- **WHEN** Owner Bot 调用 `list_sessions {botId:"<bot>"}`，该 bot 有可见与不可见会话
- **THEN** 仅可见会话出现在结果中，含 sessionId/title/botId/createdAt/updatedAt
- **AND** 不可见会话的 id 与标题均不出现

#### Scenario: 缺关系拒绝
- **WHEN** 调用者持有 `session.read` 但对所有匹配会话都没有 viewer/editor/owner 关系
- **THEN** 返回 `permission_denied`（`missing_relation`），不是空列表

#### Scenario: 缺权限键拒绝
- **WHEN** 调用者不持有 `session.read`
- **THEN** 返回 `permission_denied`，`permission=session.read`，不返回任何会话

#### Scenario: 有界输出
- **WHEN** 可见会话数超过 `limit`
- **THEN** 结果按 `limit` 截断并标记 `truncated=true`
