# Spec delta: work-navigation (keel-project-auth-tests)

## ADDED Requirements

### Requirement: Project membership writes require a readable Bot

Project 显式成员写入（`POST /v1/projects` 的 `memberBotIds` 与
`POST /v1/projects/{id}/members`）MUST 在 `project.manage` 之外要求调用方对每个
目标 Bot 持有 `bot.read` 可见性（key 与 viewer 关系）；仅持有 `project.manage`
MUST NOT 添加不可读 Bot。校验 MUST 在任何 store 写入之前完成，拒绝 MUST 统一
403 `forbidden`（`requiredKey=bot.read`）且无副作用；可读路径与响应形状 MUST
保持不变。

#### Scenario: adding an unreadable Bot is refused

- **GIVEN** 调用方持有 `project.manage`，但没有目标 Bot B 的 `bot.read` 关系
- **WHEN** 调用 `POST /v1/projects/{id}/members` 添加 B，或 `POST /v1/projects`
  且 `memberBotIds` 带 B
- **THEN** 请求 MUST 在写库前被拒绝（403 `forbidden`，`requiredKey=bot.read`）
- **AND** `project_members` MUST NOT 出现该成员，create 时项目数 MUST 不变

#### Scenario: unreadable and nonexistent Bot are indistinguishable

- **GIVEN** 调用方持有 `bot.read` 但目标 id 没有关系（存在但不可读，或不存在）
- **WHEN** 调用成员写入
- **THEN** 两种请求 MUST 返回相同的 403 响应形状
- **AND** 响应 MUST NOT 区分“不存在”与“不可读”

#### Scenario: unreadable Bot in memberBotIds refuses the whole create

- **GIVEN** 调用方对可读 Bot A 与不可读 Bot B 都有 `project.manage`，且
  `memberBotIds` 为 `[A, B]`
- **WHEN** 调用 `POST /v1/projects`
- **THEN** 请求 MUST 被拒绝，MUST NOT 创建项目或其成员行

#### Scenario: readable Bot member path keeps working

- **GIVEN** 调用方持有 `project.manage` 且对 Bot A 有 `bot.read` 关系
- **WHEN** 创建带 A 的项目或把 A 加入已有项目
- **THEN** 请求 MUST 成功（201）并写入对应成员行，响应形状与本次变更前一致
