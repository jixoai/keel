# agent-board

## ADDED Requirements

### Requirement: Project filter

Board 队列 MUST 提供 Project 过滤：仅当调用者同时持有 `board.read` 与
`project.read` 且工作导航 API 可用时显示。选中 Project 后，队列 MUST 只显示
该 Project 的 Bot actor（`project_members` 的 Bot 加上关联 Session 的 Bot，
按 Board actor 的 `handle == botId` 解析）在任务的 `by` / `owner` / `for`
字段上署名的工作。过滤 MUST 是只读客户端过滤，MUST NOT 新增 Board 查询参数
或改变 Board 的服务端契约。`project=<id>` MUST 进入队列 URL，并在打开任务
线程和返回队列时保留。当前生效的 Project MUST 以 chip 呈现，并提供
`返回项目` 进入 Projects 模式并展开该 Project。

#### Scenario: filter by project
- **WHEN** the reader selects a Project in the Board filter bar
- **THEN** rows whose `by`, `owner` or `for` is one of that Project's Bot actors remain
- **AND** rows attributed to any other actor are hidden
- **THEN** the URL carries `project=<id>` and reopening a task keeps it

#### Scenario: cold board mount offers the filter
- **WHEN** the reader opens `/board` directly while holding `board.read` and `project.read`
- **THEN** the Project select MUST be available without visiting the Work screen first
- **AND** a subsequent actor/session read that completes later MUST re-derive the filter, not leave an empty actor set

#### Scenario: cold project deep link shows loading
- **WHEN** the reader opens `/board?project=<id>` before the Project list/detail request settles
- **THEN** the filter MUST show its loading face, not a generic read error
- **AND** after the request settles it MUST show the filtered queue or a real error
- **AND** the queue MUST NOT be presented as unfiltered while the filter is unresolved

#### Scenario: permission gate requires both keys
- **WHEN** the reader holds `board.read` but not `project.read`
- **THEN** the Project select MUST NOT be offered
- **AND** a `project=<id>` deep link MUST render a permission state naming `project.read`
- **AND** it MUST NOT show an unfiltered queue under a project filter

#### Scenario: project not found or work API unavailable
- **WHEN** the URL names a project the Work API cannot resolve
- **THEN** the queue MUST show an error state with the project filter cleared or retryable
- **AND** the rows MUST NOT silently drop the filter and show all tasks

#### Scenario: empty is honest about the loaded window
- **WHEN** the project filter is active and the loaded page contains no matching task
- **THEN** the empty state MUST say the loaded tasks contain no work for this Project
- **AND** it MUST offer load-more when the queue has more pages
- **AND** it MUST offer a way back to the Project

#### Scenario: board P1 behavior is unchanged
- **WHEN** the Project filter is absent
- **THEN** the five primary tabs and five sub-chips, the quiet 403 faces, the sync switch and the read/write failure copy MUST behave exactly as before
