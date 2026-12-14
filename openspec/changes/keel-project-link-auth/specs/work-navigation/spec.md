# Spec delta: work-navigation（keel-project-link-auth）

## ADDED Requirements

### Requirement: Project session links require a readable session

Project ↔ Session 关联与解除 MUST 在 `project.manage` 之外要求调用方对目标 Session 持有
`session.read` 关系；仅持有 `project.manage` MUST NOT 关联或解除不可读 Session。
不可读与不存在的 Session MUST 统一 fail-closed，且失败时 MUST NOT 写或删除
`project_sessions`，也 MUST NOT 因 `addMember` 写 `project_members`。
从 Session 新建 Project 时，source Session MUST 通过同一可见性判定；拒绝时 MUST NOT
创建 Project。成功响应形状与路由 MUST 保持不变。

#### Scenario: linking an unreadable session is refused

- **GIVEN** 调用方持有 `project.manage`，但与 Session S 没有 `session.read` 关系
- **WHEN** 调用 `POST /v1/projects/{id}/sessions` 关联 S
- **THEN** 请求 MUST 在写库前被拒绝（403 `forbidden`）
- **AND** `project_sessions` MUST NOT 出现该关联，`project_members` MUST NOT 变化

#### Scenario: unlinking an unreadable session is refused

- **GIVEN** Session S 已关联到 Project P，调用方现在没有 S 的 `session.read` 关系
- **WHEN** 调用 `DELETE /v1/projects/{id}/sessions/{sessionId}`
- **THEN** 请求 MUST 被拒绝（403 `forbidden`）
- **AND** P 与 S 的原关联 MUST 保留

#### Scenario: creating a project from an unreadable source session is refused

- **GIVEN** 调用方持有 `project.manage`，但不可读 Session S
- **WHEN** 调用 `POST /v1/projects` 且 body 带 `sessionId = S`
- **THEN** 请求 MUST 被拒绝（403 `forbidden`）
- **AND** MUST NOT 创建 Project，也 MUST NOT 写 `project_sessions`

#### Scenario: unreadable and nonexistent are indistinguishable

- **GIVEN** 调用方持有 `project.manage`，且没有目标 Session 的 `session.read` 关系
- **WHEN** 目标 Session 不存在，或存在但不可读
- **THEN** 两种请求 MUST 返回相同的拒绝（403 `forbidden`）
- **AND** 响应 MUST NOT 区分“不存在”与“不可读”

#### Scenario: readable paths keep working

- **GIVEN** 调用方对 Session S 持有 `session.read` 关系
- **WHEN** 关联 S、从 S 新建 Project，或解除一个已有关联
- **THEN** 请求 MUST 成功，响应形状与本次变更前一致
