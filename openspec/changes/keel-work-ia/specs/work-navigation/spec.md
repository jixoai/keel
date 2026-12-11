# work-navigation

## ADDED Requirements

### Requirement: Workspace chapter and three-mode secondary navigation

「工作」章节的二级导航 MUST 提供 `Bots | Projects | Sessions` 三个模式；三者 MUST 是同一批可见 Session 的投影，不得各自维护一套会话副本。默认模式 MUST 持久化到本机偏好。

#### Scenario: switch modes without data divergence
- **WHEN** 阅读者在三个模式间切换
- **THEN** 同一 Session 在任一模式中出现时标题、最后内容、时间一致
- **AND** 切换不触发会话重复创建或重复读取

### Requirement: Bots mode hierarchy

Bots 模式 MUST 以 Bot 为一级列表、Session 为二级列表。一级行 MUST 展示头像、名字、头衔；二级行 MUST 展示标题、最后内容、相对时间、Project chips。一级排序键 MUST 是 Owner 主动发起对话的时间（具体口径为 #195 待决项）；二级排序 MUST 按 Session `updated_at` 倒序。

#### Scenario: bot list does not jump on bot replies
- **WHEN** 某 Bot 回复一条消息但 Owner 未发言
- **THEN** 该 Bot 在一级列表中的位置不变

#### Scenario: project chip navigates
- **WHEN** 阅读者点击二级行上的 Project chip
- **THEN** 应用切到 Projects 模式、定位并展开该 Project，并标出该 Session 在其中的位置

### Requirement: Projects mode hierarchy

Projects 模式 MUST 以 Project 为一级列表、Bot 为二级列表、Session 为三级列表。Project 一级 MUST 展示 Logo（上传或生成）。Bot 二级 MUST 展示头像、名字、头衔与该 Bot 在该项目下 `create_time` 最新的 Session 内容；「查看其余 N 条会话」MUST 展开三级 Session 列表（没有更多时为「收起」）。

#### Scenario: latest session chosen by creation time
- **WHEN** 一个 Bot 在项目下有多条 Session
- **THEN** 二级行展示 `create_time` 最大的那条的最后内容，而不是 `updated_at` 最大的那条

### Requirement: Sessions mode is a flat list with project chips

Sessions 模式 MUST 只渲染 SessionList；每行 MUST 展示 Bot 头像、标题、最后内容、时间与 Project chips；排序 MUST 按 `updated_at` 倒序。

#### Scenario: flat list shows cross-bot sessions
- **WHEN** 阅读者进入 Sessions 模式
- **THEN** 所有可见 Bot 的 Session 在同一列表按 `updated_at` 排序

### Requirement: Pinned sessions

Pin 管理 MUST 作用于当前操作账号，直到 #195 决策 4（范围与排序）拍板；账号级与 `pinned_at` 倒序是推荐默认，不是本 spec 的硬性冻结。若最终选择租户级或手动排序，Pin 区标签、可见性与排序 UI MUST 按该选择调整。Pin 区 MUST 在三个模式中都出现，并与 SessionList 同构。在 Sessions 模式中，已 Pin 的 Session MUST 从普通列表移除；在 Bots/Projects 模式中 MUST 保持原位显示。Pin/unpin motion MUST 使用 NSH `LayoutAnimation.configureNext` + fade 回退；共享元素 MAY 仅在能力探测确认后作为增强，MUST NOT 被要求。

#### Scenario: pin moves the row only in Sessions
- **WHEN** 阅读者在 Sessions 模式 Pin 一条 Session
- **THEN** 该行从普通列表消失并进入 Pin 区（默认回退为 LayoutAnimation + fade；共享元素仅在能力探测通过后）
- **AND** 同一 Session 在 Bots/Projects 模式仍按原层级显示

#### Scenario: unpin restores the row
- **WHEN** 阅读者取消 Pin
- **THEN** 该 Session 回到按其 `updated_at` 应在的位置

### Requirement: Per-level menus

每个一级/二级/三级列表行 MUST 提供右侧菜单按钮与右键菜单；菜单项 MUST 按列表种类独立定义，不得复用一套万能菜单。

#### Scenario: project menu differs from session menu
- **WHEN** 阅读者打开 Project 行菜单与 Session 行菜单
- **THEN** 两者展示各自领域允许的操作

### Requirement: Project folders and board orthogonality

Project MUST 能关联多个文件夹，并让项目内多个 Bot 共享该工作目录（具体托管/登记语义为 #195 待决项）。关联文件夹 MUST 是项目共享挂载的根目录或其子路径；挂载之外的绝对路径 MUST 被拒绝并给出原因。Project 与 Board-Channel MUST 正交：Project 可关联 Board（channel 路径），Board 仍可独立存在、拆分与归档；不得把 Project 建模为 Board 的父实体。

Session ↔ Project 的关联 MUST 始终是显式动作；添加或移除 Project 成员 MUST NOT 自动关联、自动解除或删除 Session。

#### Scenario: board survives project archive
- **WHEN** 一个关联了 Board 的 Project 被归档
- **THEN** 该 Board 仍可按其原有 channel 路径访问

### Requirement: Realtime reordering is animated

模式内列表 MUST 消费实时变更；当新数据改变排序时 MUST 使用 NSH 布局动画（`LayoutAnimation.configureNext`）并配 fade 回退；经证实的共享元素 MAY 作为增强，不得无条件禁止重排。

#### Scenario: reorder on push
- **WHEN** 一条 Session 的 `updated_at` 因新消息推进
- **THEN** 列表按新顺序重排并播放动画，不重建全部行
