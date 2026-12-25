# session-query delta: keel-bot-grant-coherence

## ADDED Requirements

### Requirement: 会话文件内容可按 {sessionId, path} 有界取回

`GET /v1/sessions/{id}/files/{path...}` MUST 返回该会话 `file_manifest` 中一个 path 的
**有界内容页**，用于取回子代理等隔离会话的产物。该路由 MUST 声明为资源权限门：
`session.read` + `path:id`（与 `GET /v1/sessions/{id}/files` 同一 key 和关系），MUST NOT
用 tenant 级 `file.read` 替代会话关系。

回答 MUST 包含 `{sessionId, path, hash, size, seq, offset, limit, totalLines,
returnedLines, nextOffset, truncated, content}`，其中 `hash` MUST 是 manifest 行自身的值
（MUST NOT 由返回的分页内容重算）。`offset` MUST ≥0；`limit` MUST 默认 200、最大 2000，
超限 MUST 是 400，MUST NOT 静默截断。

#### Scenario: 子代理产物取回

- **WHEN** 父会话对子会话 `GET /v1/sessions/{child}/files/artifacts/pelican-bike.html`
- **AND** 调用者持有该子会话的 `session.read`
- **THEN** 返回 200、完整内容与子会话 manifest 的 hash
- **AND** 该 hash 与写入时返回或 manifest 列表中的 hash 完全一致

#### Scenario: 无目标会话关系

- **WHEN** 调用者没有目标子会话的 `session.read` 关系
- **THEN** accessgate 回答 403，`requiredKey=session.read`，不返回任何内容

### Requirement: 会话文件取回的路径、分页与租户边界

会话 MUST 先按租户校验存在性：缺失或跨租户 MUST 404，MUST NOT 泄露会话是否存在。
路径 MUST 是相对的、无空段的文件路径：绝对路径、`..` 穿越、空段、尾随斜杠 MUST 是 typed
400；manifest 中不存在的 path MUST 404。`GET /v1/sessions/{id}/file-preview` 的既有行为
MUST NOT 改变。

#### Scenario: 跨租户不泄露存在性

- **WHEN** 会话 id 属于另一个租户
- **THEN** 回答 404（与不存在同形），不返回内容、hash 或会话元数据

#### Scenario: 坏路径与超限分页

- **WHEN** path 为 `../secret`、绝对路径、含空段，或 `limit=2001`
- **THEN** 回答 400，不读取 layerfs
- **AND** path 合法但不存在时回答 404
