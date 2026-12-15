# work-navigation

## ADDED Requirements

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
