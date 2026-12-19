
# Spec delta: work-roster (keel-work-ia-reduction)

## ADDED Requirements

### Requirement: Work's Bots tab is the employee roster

「工作」的 Bots 模式 MUST 以**全部在任员工**为一级列表，而不是「在会话投影里出现过的 Bot」。一级行 MUST 来自员工索引（`botAccess.bots()`），MUST 包含零会话员工；MUST NOT 由 `SessionSummary[].bot` 推导名单。二级 MUST 是该员工的 Session 列表，按 `updated_at` 倒序，与 Sessions 模式共用同一份投影，MUST NOT 另建会话副本或第二次查询。归档员工 MUST NOT 进入名单（Owner 2026-12-19）：MUST NOT 有「已归档」切换、计数或占位行。

#### Scenario: employee without a session is listed

- **WHEN** 名单里有一位从未有会话的在任员工
- **THEN** Bots 模式的一级列表包含它
- **AND** 展开它时二级显示「还没有会话 · 发送第一条消息才创建」

#### Scenario: archived employee does not enter the roster

- **WHEN** 名单里有一位已归档员工
- **THEN** 它不出现在在任列表里，也没有「已归档」开关或计数
- **AND** 直接打开它的地址仍显示只读详情，不进入草稿

#### Scenario: one projection for the second level

- **WHEN** 读者在同一员工的二级列表与 Sessions 模式里看到同一条 Session
- **THEN** 两处的标题、最后内容、时间一致

### Requirement: Roster ordering is stable

一级排序 MUST 由「选中员工固定在首位」+「其余按该员工最近一条 Session 的 `updated_at` 与员工 `createdAt` 的较晚者倒序」组成。MUST NOT 再以 `last_user_message_at` 作为一级排序键；`last_user_message_at` MUST NOT 因 Bot 回复而改变一级顺序。选中与展开是视图状态，MUST NOT 写入服务端。

#### Scenario: bot reply does not reorder the roster

- **WHEN** 某员工回复一条消息而 Owner 未发言
- **THEN** 该员工的一级位置不变
- **AND** 它的二级 Session 时间可以更新

#### Scenario: zero-session employee keeps its position

- **WHEN** 一位零会话员工与一位有会话员工并列
- **THEN** 零会话员工按 `createdAt` 参与排序，不沉底、不消失

### Requirement: A Bot click expands its sessions; 新会话 opens a draft

点击一级员工行 MUST 只展开/收起该员工的 Session 组（单展开：点另一位员工收起上一位），MUST NOT 直接进入草稿、MUST NOT 发送 `POST /v1/sessions`、MUST NOT 在列表里新增空行。创建入口只有一个动作——打开草稿——且只出现在「新会话」按钮（展开组底部与该员工的会话 tab）。Session MUST 只在第一条消息发出时创建：先 `POST /v1/sessions {botId}`，再写 `user.message`。创建成功而发送失败时 MUST 保留已创建会话并在输入区上方给出原因与重试；创建失败时 MUST 不产生任何会话并把草稿文本与附件还给读者。

#### Scenario: row click only expands

- **WHEN** 读者点击一位员工
- **THEN** 它的会话组展开，主面板与 `GET /v1/sessions` 都不变
- **AND** 草稿页不会因点击行而出现

#### Scenario: new-session button opens the draft

- **WHEN** 读者在展开组底部按「新会话」
- **THEN** 主面板打开该员工的草稿页
- **AND** 草稿页写明「会话会在你发出第一条消息时创建」

#### Scenario: first send creates the session

- **WHEN** 读者在草稿页发出第一条消息
- **THEN** 一个新的 bot-owned Session 被创建并收到该 `user.message`
- **AND** 草稿状态被清除

#### Scenario: create failure keeps the draft

- **WHEN** 创建请求失败
- **THEN** 不出现新会话，输入文本与附件留在草稿页
- **AND** 失败原因在输入区上方，可重试

#### Scenario: double press sends once

- **WHEN** 读者在草稿页连按两次发送
- **THEN** 只创建一个 Session、只写一条 `user.message`

### Requirement: The expanded group has three footer actions and pages sessions by five

展开组的底部 MUST 提供 `详情 · 新会话 · 加载更多` 三个动作：`详情` 打开主面板员工详情，`新会话` 打开该 Bot 的草稿，`加载更多` 再加载 5 条历史会话。组内首屏 MUST 显示最近 5 条；没有更多时 MUST 禁用或隐藏 `加载更多`，MUST NOT 显示一个无声失败的按钮。

#### Scenario: first five then more

- **WHEN** 一位员工有 7 条会话且读者展开它
- **THEN** 组内显示 5 条，`加载更多` 可用
- **AND** 按下后显示 7 条且 `加载更多` 消失

#### Scenario: no more hides the control

- **WHEN** 一位员工只有 3 条会话
- **THEN** 组内显示 3 条，没有 `加载更多`

### Requirement: The employee detail renders in Work's main pane

「查看员工详情」MUST 在渲染 `ChatView` 的同一主面板内显示员工详情，MUST NOT 打开新的章节页或并列窄栏。详情 MUST 使用顶部 tabs `身份 | 行为 | 能力 | 密钥 | 会话`，默认 `身份`；MUST NOT 使用左侧/底部窄栏 tabs（不得保留 `ObjectSpine`）。五个 tabs MUST 复用既有 section 内容；`会话` tab MUST 是该员工的真实 Session 列表，MUST NOT 是占位文案。面板 MUST 提供「收起」回到读者此前的对话面。

#### Scenario: detail opens inside the main pane

- **WHEN** 读者从员工菜单选择「查看员工详情」
- **THEN** 主面板显示该员工详情的顶部 tabs
- **AND** 工作一级列表仍在原位，未被替换为章节页

#### Scenario: five tabs, identity first

- **WHEN** 详情首次打开
- **THEN** 顶部 tabs 依次为 身份 / 行为 / 能力 / 密钥 / 会话
- **AND** 当前 tab 是 身份

#### Scenario: sessions tab is real

- **WHEN** 读者切到会话 tab
- **THEN** 列出该员工的 Session（标题、状态、时间），可打开与置顶
- **AND** 不显示「将在下一版本上线」

#### Scenario: collapse returns to the conversation

- **WHEN** 读者从对话面打开员工详情再按「收起」
- **THEN** 主面板回到此前那条会话，工作列表状态不变

### Requirement: The employee chapter and its index are retired

日常导航 MUST NOT 包含「员工」章节；桌面 rail 与 390 底部 tab MUST 是 工作 / 任务 / 团队（+ 设置）。`/bots` MUST 解析为 Work 的员工名单态，`/bots/:id` MUST 解析为 Work 的员工详情态；MUST NOT 保留员工章节页、索引表、索引空态或索引筛选，MUST NOT 为旧地址提供重定向垫片、双渲染或别名 testID。

#### Scenario: the rail has no employee chapter

- **WHEN** 读者在桌面或 390 打开客户端
- **THEN** rail/底部 tab 只有 工作 / 任务 / 团队 与设置
- **AND** 没有可打开的员工章节

#### Scenario: the old addresses name Work states

- **WHEN** 读者打开 `/bots` 或 `/bots/<id>`
- **THEN** `/bots` 显示工作员工名单，`/bots/<id>` 显示该员工详情
- **AND** 不存在独立的员工章节外壳

### Requirement: The sprite-account action leaves the employee surface

员工面 MUST NOT 提供「新建精灵账号」。该能力 MUST 只在 身份 · 账号 的「新建账号」（类型 精灵）提供一次；MUST NOT 存在第二个入口、MUST NOT 保留固定真灵的对话框文案「从 Bot 页打开」。员工面只保留「新建 Bot」。

#### Scenario: no sprite action on the roster

- **WHEN** 读者查看员工名单的头部动作
- **THEN** 只有「新建 Bot」，没有「新建精灵账号」
- **AND** 身份 · 账号 仍可创建 精灵 类型账号

### Requirement: Every roster surface states its five states

员工名单、二级会话列表、草稿页与员工详情 MUST 各自定义加载 / 空 / 错 / 权限不足 / 成功五态，MUST NOT 以“把空列表画成空白”代替空态；权限不足 MUST 显示缺的键与可返回路径。

#### Scenario: roster read permission

- **WHEN** 账号没有 `bot.read`
- **THEN** Bots 模式显示权限面并写明 `bot.read`
- **AND** Sessions/Projects 模式仍可用

#### Scenario: loading is not empty

- **WHEN** 员工索引读取尚未返回
- **THEN** 名单显示骨架行，不显示「还没有员工」

#### Scenario: foreign or deleted employee

- **WHEN** 读者打开一个已删除或不属本租户的员工 id
- **THEN** 详情显示「这个员工不在你的名单里」
- **AND** 不渲染空表单

### Requirement: Roster gates use capability keys only

名单读取 MUST 由 `bot.read` 决定；二级会话 MUST 由 `session.read` 决定；草稿发送 MUST 同时要求 `session.write` 与 `bot.invoke`（服务端在 bot-owned create 上校验 `bot.invoke`）；创建员工 MUST 要求 `bot.create` 与账号/角色/档案三个文档键。MUST NOT 以 `accountType` 或身份枚举分支渲染；MUST NOT 新增权限键。

#### Scenario: write denied draft

- **WHEN** 账号缺少 `session.write`
- **THEN** 草稿页不显示输入区并写明缺的键
- **AND** 员工详情仍可读

#### Scenario: archived employee refuses a draft

- **WHEN** 读者点击一位已归档员工的行
- **THEN** 打开只读详情，不打开草稿页
- **AND** 草稿发送路径不会为归档员工创建 Session
