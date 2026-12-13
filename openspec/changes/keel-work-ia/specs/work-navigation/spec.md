# work-navigation

## ADDED Requirements

### Requirement: Workspace chapter and three-mode secondary navigation

「工作」章节的二级导航 MUST 提供 `Bots | Projects | Sessions` 三个模式；三者 MUST 是同一批可见 Session 的投影，不得各自维护一套会话副本。默认模式 MUST 持久化到本机偏好。

#### Scenario: switch modes without data divergence
- **WHEN** 阅读者在三个模式间切换
- **THEN** 同一 Session 在任一模式中出现时标题、最后内容、时间一致
- **AND** 切换不触发会话重复创建或重复读取

#### Scenario: shared sessions only in Sessions
- **WHEN** 一条 Session 被标记为共享
- **THEN** 它 MUST 只出现在 Sessions 模式
- **AND** Bots 与 Projects 模式 MUST NOT 渲染它或把它计入计数
- **AND** 三个模式 MUST NOT 再提供「全部 / 我的 / 共享给我」过滤条

### Requirement: Bots mode hierarchy

Bots 模式 MUST 以 Bot 为一级列表、Session 为二级列表。一级行 MUST 展示头像、名字、头衔；二级行 MUST 展示标题、最后内容、相对时间、Project chips。一级排序键 MUST 是 Owner 最近一次主动消息时间（`last_user_message_at`）；二级排序 MUST 按 Session `updated_at` 倒序。Bots MUST NOT 渲染共享 Session。

#### Scenario: bot list does not jump on bot replies
- **WHEN** 某 Bot 回复一条消息但 Owner 未发言
- **THEN** 该 Bot 在一级列表中的位置不变
- **AND** 该 Bot 的二级 Session 时间/排序可以更新

#### Scenario: project chip navigates
- **WHEN** 阅读者点击二级行上的 Project chip
- **THEN** 应用切到 Projects 模式、定位并展开该 Project，并标出该 Session 在其中的位置

### Requirement: Projects mode hierarchy

Projects 模式 MUST 以 Project 为一级列表、Bot 为二级列表、Session 为三级列表。Project 一级 MUST 展示复合 Logo。Bot 二级 MUST 展示头像、名字、头衔与该 Bot 在该项目下 `create_time` 最新的 Session 内容；「查看其余 N 条会话」MUST 展开三级 Session 列表（没有更多时为「收起」）。Projects MUST NOT 渲染共享 Session。

#### Scenario: latest session chosen by creation time
- **WHEN** 一个 Bot 在项目下有多条 Session
- **THEN** 二级行展示 `create_time` 最大的那条的最后内容，而不是 `updated_at` 最大的那条

### Requirement: Project membership

Project 成员 MUST 是显式成员关系，不得由项目内 Session 自动派生。成员 Bot MUST 可以在没有任何 Session 时加入，并显示「还没有会话」；添加或移除成员 MUST NOT 自动关联、自动解除或删除任何 Session；新 Session MUST 只在会话菜单里显式关联。

成员关系 MUST NOT 被硬化：Bot 与 Project 的关系与 Project 与 Sandbox 的关系同类，MUST 可以随时加入、随时移除，差别只在权限。MUST NOT 引入「历史成员」概念，MUST NOT 因某成员仍有 Session 关联而阻止移除它。

#### Scenario: zero-session member is allowed
- **WHEN** 阅读者把 Bot 加入一个还没有 Session 的 Project
- **THEN** 该 Bot 作为成员显示，项目仍为空项目，不创建 Session

#### Scenario: a non-member bot's session can still link
- **WHEN** a reader links a Session to a Project whose member list does not include the Session's Bot
- **THEN** the link MUST succeed without adding that Bot as a member and without a confirmation gate
- **AND** the Session row MUST show a badge saying the Bot is not an internal Bot of this Project

#### Scenario: removing a member never blocks on its sessions
- **WHEN** 阅读者把一个仍在项目内有 Session 关联的 Bot 移出 Project
- **THEN** 移除 MUST 成功，该 Bot 的 Session MUST 保留在项目里
- **AND** 那些 Session 的 Bot 从此按「非项目内部 Bot」显示（badge），而不是阻止移除

#### Scenario: create from a session pre-selects but does not harden
- **WHEN** a reader creates a Project from Session → 关联到项目 → 新建项目
- **THEN** the Session's Bot MUST be pre-selected in the draft members and visible in the create sheet
- **AND** removing that Bot before creating MUST be allowed; the created Project then shows the Session with the non-member badge

#### Scenario: remove member keeps sessions
- **WHEN** 阅读者把一个成员 Bot 移出 Project
- **THEN** 该 Bot 已有且仍关联到该项目的 Session 保留在项目里
- **AND** 之后的新 Session 不会自动加入该项目

### Requirement: Sessions mode is a flat list with project chips

Sessions 模式 MUST 只渲染 SessionList；每行 MUST 展示 Bot 头像、标题、最后内容、时间与 Project chips；排序 MUST 按 `updated_at` 倒序。Sessions MUST 是唯一包含共享 Session 的模式；共享行 MUST 标「共享」并保留来源短语。

#### Scenario: flat list shows cross-bot sessions
- **WHEN** 阅读者进入 Sessions 模式
- **THEN** 所有可见 Bot 的 Session 在同一列表按 `updated_at` 排序

#### Scenario: shared session is visible in Sessions
- **WHEN** 一条共享 Session 存在
- **THEN** Sessions 列表包含它并显示共享标记
- **AND** Bots/Projects 不包含它

### Requirement: Pinned sessions

Pin 的归属 MUST 是账号级（`owner_account_id`），不是租户级或项目属性。置顶区 MUST 在三个模式中都出现，并与 SessionList 同构。

#### Scenario: pin appears in all three modes
- **WHEN** 阅读者 Pin 一条 Session
- **THEN** 该 Session 出现在 Bots、Projects、Sessions 三个模式的置顶区
- **AND** 置顶区与该模式的 SessionList 同构

### Requirement: Shared sessions pin only in Sessions

共享会话只在 Sessions 可见，因此共享会话的 Pin MUST 从 Bots/Projects 的置顶区排除，并且只能在 Sessions 置顶。

#### Scenario: shared session cannot pin in Bots or Projects
- **WHEN** 一条共享 Session 存在
- **THEN** Bots/Projects 的置顶区不包含它
- **AND** Sessions 的置顶区可以包含它

### Requirement: Pin ordering is one-step only

排序 MUST 由 `sort_key` 决定。重排只提供「置顶 / 置底」单一方式；MUST NOT 提供拖拽排序（nsh 官方尚未支持拖拽，Owner 2026-12-13 Q4 决定搁置），也 MUST NOT 提供键盘拿起/移动/放下。置顶/置底通过行右键菜单触发。留这个单一入口的理由：OwnerBot 有权限调用同一接口替用户排序。

#### Scenario: right-click pin to top
- **WHEN** 阅读者对一个已 Pin 的行右键选择「置顶」
- **THEN** 该行移动到置顶区首位并保存 `sort_key`
- **AND** 不需要拖拽或键盘操作

#### Scenario: right-click pin to bottom
- **WHEN** 阅读者对一个已 Pin 的行右键选择「置底」
- **THEN** 该行移动到置顶区末位并保存 `sort_key`

#### Scenario: no drag affordance exists
- **WHEN** 阅读者查看置顶区任意一行
- **THEN** 不存在拖拽 handle（grip）
- **AND** 不存在键盘重排提示

### Requirement: Stale pin order is rejected

提交 MUST 携带 `sort_version`；`409` 时 MUST 刷新服务端顺序并提示，不得覆盖他人修改。

#### Scenario: stale sort version
- **WHEN** 保存 Pin 顺序时服务端返回 `409`（`sort_version` 不匹配）
- **THEN** 客户端 MUST 用服务端最新顺序替换本地顺序

### Requirement: Pin motion uses LayoutAnimation

Pin/unpin motion MUST 使用 NSH `LayoutAnimation.configureNext` + fade 回退；共享元素 MAY 仅在能力探测确认后作为增强，MUST NOT 被要求。

#### Scenario: pin animation falls back to layout animation
- **WHEN** 阅读者 Pin 或 unpin 一条 Session
- **THEN** 动效 MUST 为 `LayoutAnimation.configureNext` + fade

#### Scenario: pin moves the row only in Sessions
- **WHEN** 阅读者在 Sessions 模式 Pin 一条 Session
- **THEN** 该行从普通列表消失并进入 Pin 区（默认回退为 LayoutAnimation + fade；共享元素仅在能力探测通过后）
- **AND** 同一 Session 在 Bots/Projects 模式仍按原层级显示

#### Scenario: unpin restores the row
- **WHEN** 阅读者取消 Pin
- **THEN** 该 Session 回到按其 `updated_at` 应在的位置

#### Scenario: stale sort version
- **WHEN** 保存 Pin 顺序时服务端返回 `409`（`sort_version` 不匹配）
- **THEN** 客户端 MUST 用服务端最新顺序替换本地顺序
- **AND** MUST 提示「置顶顺序已被另一台设备更新；已刷新为最新顺序」，不得静默覆盖

### Requirement: Composite Project Logo

Project Logo MUST 是通用复合控件：前景文字/emoji（自动换行）、字号、背景图案、可调渐变起止色与角度、形状。保存后项目行、Project chip 与设置预览 MUST 同步更新；无图片也能成立。实现 MUST 可在 NSH 内用渐变/图案/文本完成。

#### Scenario: composite logo persists
- **WHEN** 阅读者修改 Logo 文字、字号、图案、渐变或形状并保存
- **THEN** 项目行与所有 Project chips MUST 显示新 Logo
- **AND** 刷新后仍保留该配置

### Requirement: Per-level menus

每个一级/二级/三级列表行 MUST 提供右侧菜单按钮与右键菜单；菜单项 MUST 按列表种类独立定义，不得复用一套万能菜单。Project 菜单 MUST 提供「管理 Sandbox」；Bot / Project-Bot 菜单 MUST 提供「Sandbox 授权…」；Session / Project-Session 菜单 MUST 提供「Bash Sandbox…」。

#### Scenario: project menu differs from session menu
- **WHEN** 阅读者打开 Project 行菜单与 Session 行菜单
- **THEN** 两者展示各自领域允许的操作，Sandbox 入口只出现在对应对象

### Requirement: Project creation persists the chosen container inputs

Creating a Project MUST persist the explicitly selected member Bots, the selected `project_sandboxes` rows with the chosen access, and the optional source Session when creation was entered from Session → link-project. Creating with zero members MUST be allowed. The new Project MUST appear at the top of Projects and expand after success; it MUST NOT fabricate Board channel rows before any Board is associated.

#### Scenario: create with a Sandbox group
- **WHEN** a reader creates a Project with the preselected Sandbox and access `read,write,delete`
- **THEN** a `project_sandboxes` row MUST exist for that project and Sandbox with `read,write,delete`
- **AND** the project Settings → Sandbox section MUST show that row

#### Scenario: create with zero members
- **WHEN** a reader removes all member chips and creates the Project
- **THEN** the Project MUST be created with zero members and still keep its selected Sandbox group

#### Scenario: create from a Session
- **WHEN** a reader enters Session menu → 关联到项目 → 新建项目 and submits the create form
- **THEN** the new Project MUST be created and the source Session MUST be associated to it
- **AND** the session's Project chips MUST show the new Project

#### Scenario: new project has no Board yet
- **WHEN** a newly created Project has no associated Board
- **THEN** the Board panel MUST show an empty state instead of a fabricated channel path

### Requirement: Project sandboxes and Board orthogonality

Project ↔ Sandbox MUST 是独立关联表 `project_sandboxes(project_id, sandbox_id, access)`：Project 只把 Sandbox 授权给成员 Bot，不拥有 Sandbox 或目录，不保存密钥。关联/移除 MUST NOT 删除 Sandbox，也 MUST NOT 自动写 `bot_sandboxes` 或 `session_sandboxes`。Project 与 Board-Channel MUST 正交：Project 可关联 Board（channel 路径），Board 仍可独立存在、拆分与归档；不得把 Project 建模为 Board 的父实体。

#### Scenario: project sandbox grant is independent
- **WHEN** 阅读者把 Sandbox 关联到 Project，再移除
- **THEN** Sandbox 本身、Bot 额外授权与 Session 集合 MUST 保持原样（除非另有显式操作）

#### Scenario: board survives project archive
- **WHEN** 一个关联了 Board 的 Project 被归档
- **THEN** 该 Board 仍可按其原有 channel 路径访问

### Requirement: Realtime reordering is animated

模式内列表 MUST 消费实时变更；当新数据改变排序时 MUST 使用 NSH 布局动画（`LayoutAnimation.configureNext`）并配 fade 回退；经证实的共享元素 MAY 作为增强，不得无条件禁止重排。

#### Scenario: reorder on push
- **WHEN** 一条 Session 的 `updated_at` 因新消息推进
- **THEN** 列表按新顺序重排并播放动画，不重建全部行
