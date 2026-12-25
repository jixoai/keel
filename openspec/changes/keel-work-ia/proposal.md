# Proposal: keel-work-ia

## Why

Owner 反馈（#195）：现「工作区」只有一条会话列表，「顶部显示“会话”」不是分类；需要把同一批 Session 按 **Bots / Projects / Sessions** 三种方式收纳，并引入 **Project**、**Pin** 与 **Device/Sandbox** 三个一等/基础设施概念。Owner 已于 2026-12-11T12:21:05Z 回答六项决策并更正 Sandbox 模型；本 change 按确认结论重做，不再保留推荐/备选变体。

## Confirmed decisions

1. Bots L1 排序：Owner 最近一次主动消息（`last_user_message_at`）；Bot 回复不改变排序。
2. Project ↔ Bot：显式成员；零会话成员允许。
3. Sandbox：与 Project/Bot/Session **正交**；设备本身是 Sandbox；一个 Sandbox 只属于一个设备；设备本身是该设备的根 Sandbox（根父地址为空）；Sandbox 是纯配置（父地址、所有者 Bot、路径/命令白名单，不含密钥）；Project 是 Sandbox 授权组，Bot 可收额外 Sandbox，Session 只选择 Bash 可用集合。先以 CLI 验收数据模型。
4. Pin：账号级 + 拖拽排序；键盘可操作；并发冲突用版本号处理。
5. Logo：通用复合控件（前景文字/emoji 自动换行、字号、背景图案、可调渐变/颜色）；NSH 内实现。
6. 分类取代过滤：移除「全部/我的/共享给我」；共享会话只出现在 Sessions tab。

## What Changes

### 1. 章节与二级导航

- 章节文案「工作区」→「工作」（路由 id 可保留 `workspace`）。
- 「工作」二级导航从单一会话列表改为 **Bots | Projects | Sessions** 三模式切换器；三者为同一批 Session 的投影，不是三份数据。
- 共享会话只进 Sessions；Bots/Projects 的会话投影排除 `shared`，不再有来源过滤条。
- 每级列表（1/2/3）提供右侧菜单按钮与右键菜单，菜单按列表种类独立；新增 05 设备入口。

### 2. 三种分类视图

- **Bots**：一级 Bot（头像/名字/头衔），按 Owner 最近主动消息排序；二级为该 Bot 的 Session（标题、最后内容、时间、Project chips；按 `updated_at`）。Project chip 点击跳到 Projects tab、定位并展开对应 Project。
- **Projects**：一级 Project（复合 Logo）；二级 Bot（头像/名字/头衔 + 该 Bot 在该项目下 `create_time` 最新的 Session 内容）；「查看其余 N 条会话」三级列表。
- **Sessions**：纯 SessionList（Bot 头像、标题、最后内容/时间、Project chips；按 `updated_at`）；唯一包含共享会话的 tab。
- Project chips 需要 Session ↔ Project 多对多；Session 与 Bot 仍严格 1-1（`sessions.bot_id` 不变）。

### 3. Device / Sandbox（正交）

- **Device**：内置 SSH client 连接；密钥与 known_hosts 只在设备管理；设备本身是顶层 Sandbox（`device://<id>`）；OwnerBot 对当前设备全能力。
- **Sandbox**：纯配置，不含密钥；`device_id` 唯一；设备根本身是 Sandbox 且 `parent_address = null`，非根 Sandbox 的 `parent_address` 指向同设备的父 Sandbox 并最终到达设备根；所有者 Bot；路径/命令白名单 + 黑名单；权限读/写/删。
- **关联表**（独立，不派生）：
  - `project_sandboxes(project_id, sandbox_id, access)`：项目授权组。
  - `bot_sandboxes(bot_id, sandbox_id, access)`：Bot 额外授权；`keel sandbox grant` 的直接授权也写这张表，不另设 `sandbox.grants`。
  - `session_sandboxes(session_id, sandbox_id)`：Bash 可用集合，必须是 Bot 有效授权的子集。
- **CLI 面**：`keel device list|add|remove|probe`；`keel sandbox list|create|update|delete|grant`；`keel project sandbox add|remove`；`keel bot sandbox add|remove`；`keel session sandbox set|list`。约束：一个 Sandbox 只属于一个设备、非根父链无环并到达设备根、根父地址为空、OwnerBot 权限与授权语义。
- **UI**：章节 05 设备打开设备与 Sandbox 管理 Sheet；项目设置 → Sandbox；Bot 菜单 → Sandbox 授权；Session 菜单 → Bash Sandbox；均显示独立关联说明与五态。
- **设备移除**：当前设备不可移除；根 Sandbox 不计入「还有 Sandbox」；存在子 Sandbox 或任一 Sandbox 被 Session 使用时拒绝；通过后级联删除设备、根 Sandbox 与根 Sandbox 关联。

### 4. Pin（置顶）

- Pin 区在三个 tab 都出现，与 SessionList 同构。
- 账号级 `session_pins(tenant_id, owner_account_id, session_id, pinned_at, sort_key, sort_version)`；支持拖拽与键盘排序（Space 拿起、↑/↓ 移动、Enter 放下、Esc 取消）。
- 保存 `PUT /v1/pins/order` 带 ordered ids + `sort_version`；409 时刷新服务端顺序并 toast，不覆盖他人。
- Sessions tab Pin 后该条从普通列表消失并进入 Pin 区；Bots/Projects tab 原位保留。默认动效为 `LayoutAnimation.configureNext` + fade 回退，共享元素仅在能力探测通过后作为增强。

### 5. Project 与 Logo

- 新增 Project 实体与项目管理；显式成员；Project 关联多个 Sandbox（授权组，不是文件夹/挂载）。创建时持久化成员、所选 Sandbox 组与访问；允许零成员；从 Session「关联到项目 → 新建项目」创建时把来源会话加入新项目；新项目顶部插入并展开。
- 复合 Logo：文字/emoji、字号、图案、渐变起止色与角度、形状；项目行、chips、设置预览同步。
- Project 与 Board-Channel 正交：Keel 没有自有 board 行；Project→Board 只能是 project→channel 路径/前缀映射。Board 仍可独立存在、拆分、归档。

### 6. 数据面与实时

- 会话列表投影补齐：`last_user_message_at`、`latest_session_created_at`、Bot 摘要（名字/头衔/头像）、Project chips。
- 工作区级列表流（或等价机制）支持实时重排；列表重排使用 NSH `LayoutAnimation.configureNext`；共享元素先做能力勘察，仅作为确认后的增强。
- 权限键：`project.read` / `project.manage` / `session.pin` / `session.write` / `device.read` / `device.manage` / `sandbox.grant` / `sandbox.manage`。

## Out of scope

- 真实 SSH 连接、密钥托管、known_hosts 校验的运行时实现；本 change 先冻结设备管理面、数据模型与 CLI 语义。
- Sandbox 路径/命令策略在 Bash 执行层的运行时拦截；本 change 只定义配置与 CLI 校验。
- per-bot Board grant 的完整授权/订阅层；二阶段单独设计。
- 跨租户 Project；多 Profile/多窗口；Project 内自动数据迁移（alpha 零兼容，新增表）。
- 浅色主题、TUI golden、1024/768 全量视觉帧（L5）。

## Impact

- Web：`web/App.tsx`、`web/src/screens/session-list.tsx`、`web/src/data/store.ts`、`web/src/data/contract.ts`、`web/src/data/http.ts`、locale、新 `screens/books/projects*`、`screens/books/work-*`、设备/Sandbox 管理面、Pin 拖拽、复合 Logo。
- 后端：sessions 列表投影、projects/project_members/project_sessions、devices/sandboxes + 三张关联表、session_pins 排序版本、工作区级 SSE；租户 schema 递增（PG + SQLite）。
- CLI：`keel device|sandbox|project sandbox|bot sandbox|session sandbox` 子命令与稳定错误码。
- 设计：`design/work-ia/` 设计板与五态；OpenSpec specs 增量。
