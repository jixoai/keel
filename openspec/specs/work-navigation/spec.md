# work-navigation Specification

## Purpose
Work navigation: Project Board work is a read-only embedding, project session
links are readable-only, and membership writes require a readable Bot.

## Requirements

### Requirement: Project Board work is a read-only embedding

Projects 模式 MUST 在展开的 Project 下展示该 Project 的 Board 工作（只读），
来源 MUST 是现有模型：Project 的显式成员 Bot 加上该项目关联 Session 的 Bot；
通过 Board actor 列表的 `handle == botId` 映射为 actor ID，再按任务的
`by` / `owner` / `for` 归属过滤。Embedding MUST NOT 引入新的 Project↔Board
关系表、Board 行或 per-Bot 授权；MUST 明确说明这是「项目成员 Bot 的 Board
工作」，不是 Project 拥有 Board。Project 归档或删除 MUST NOT 影响 Board。

#### Scenario: project shows its bots' board work
- **WHEN** a Project has a member Bot whose Board task exists in a readable channel
- **THEN** the expanded Project shows a Board work section
- **AND** the section groups the tasks by channel and lists the tasks/threads
- **AND** opening a task goes to `/board/<taskId>`
- **AND** `在 Board 中查看` opens the Board queue with `project=<projectId>`

#### Scenario: no derivation across projects
- **WHEN** a Board task is attributed to a Bot that is not a member of the Project and whose Session is not linked to it
- **THEN** the task MUST NOT appear in that Project's Board work
- **AND** the Project's Board work MUST NOT list a channel with no matching task

#### Scenario: count and empty are honest about the loaded window
- **WHEN** the Project section derives from the queue's loaded page
- **THEN** its count copy MUST say the tasks are loaded/read, not a total
- **AND** the empty copy MUST name the loaded window
- **AND** it MUST offer load-more while the queue has more pages

#### Scenario: board module off hides the section
- **WHEN** the deployment does not expose the `board` capability
- **THEN** the Project surface MUST NOT render the Board work section

#### Scenario: board read denied
- **WHEN** the reader holds `project.read` but not `board.read`
- **THEN** the Project Board section MUST render a permission state naming `board.read`
- **AND** it MUST NOT render an empty list or a dead entry

#### Scenario: section survives board read failure
- **WHEN** the Board read answers an error
- **THEN** the section MUST show an error state with a retry action
- **AND** the rest of the Project surface MUST remain usable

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
