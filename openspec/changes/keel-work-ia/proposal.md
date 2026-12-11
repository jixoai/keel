# Proposal: keel-work-ia

## Why

Owner 反馈（#195）：现「工作区」只有一条会话列表，「顶部显示“会话”」不是分类；需要把同一批 Session 按 **Bots / Projects / Sessions** 三种方式收纳，引入 **Project**（项目）与 **Pin**（置顶）两个一等概念，并让 Project 能承载共享文件夹与 Board（与 Board-Channel 正交）。这是产品 IA 与数据模型的破坏性升级，必须先设计、再分切片实现。

## What Changes

### 1. 章节与二级导航

- 章节文案「工作区」→「工作」（路由 id 可保留 `workspace`，UI 文案改）。
- 「工作」二级导航从单一会话列表改为 **Bots | Projects | Sessions** 三模式切换器；三者为同一批 Session 的投影，不是三份数据。
- 每级列表（1/2/3）提供右侧菜单按钮与右键菜单，菜单按列表种类独立。

### 2. 三种分类视图

- **Bots**：一级 Bot（头像/名字/头衔），按 Owner 最近主动发起对话时间排序；二级为该 Bot 的 Session（标题、最后内容、时间、Project chips；按 `updated_at`）。Project chip 点击跳到 Projects tab、定位并展开对应 Project，标出该 Session 在 Project 中的位置。
- **Projects**：一级 Project（Logo 可自定义/生成）；二级 Bot（头像/名字/头衔 + 该 Bot 在该项目下 `create_time` 最新的 Session 内容）；「查看其余 N 条会话」三级列表。
- **Sessions**：纯 SessionList（Bot 头像、标题、最后内容/时间、Project chips；按 `updated_at`）。
- Project chips 需要 Session ↔ Project 多对多；Session 与 Bot 仍严格 1-1（`sessions.bot_id` 不变）。

### 3. Pin（置顶）

- Pin 区在三个 tab 都出现，与 SessionList 同构。
- 在 Sessions tab，Pin 后该条从下方普通列表消失并进入 Pin 区；默认动效为 `LayoutAnimation.configureNext` + fade 回退，共享元素仅在能力探测通过后作为增强。在 Bots/Projects tab 正常显示、不受影响。
- Pin 归属与排序口径见 #195 的待决项（推荐账号级、`pinned_at` 倒序）。

### 4. Project 数据与工作目录

- 新增 Project 实体与项目管理；Project 可关联多个文件夹（预建 sandbox），多个 Bot 在项目内共享。
- Project 与 Board-Channel 正交：Keel 没有自有 board 行，Board 是 keel-board 模块按 tenant 的 channel 路径；Project→Board 只能是 project→channel 路径/前缀 的映射。Board 仍可独立存在、拆分、归档。

### 5. 数据面与实时

- 会话列表投影补齐：`last_user_message_at`（Bots 排序）、`latest_session_created_at`（Projects 二级排序）、Bot 摘要（名字/头衔/头像）、Project chips。
- 工作区级列表流（或等价机制）支持实时重排；列表重排使用 NSH `LayoutAnimation.configureNext`；共享元素先做能力勘察，仅作为确认后的增强。
- 权限键：`project.read` / `project.manage` / `session.pin`（名称待定）；Project 文件夹走 sandbox 权限。

## 待 Owner 拍板（#195 评论，2026-12-11）

1. Bots 排序取「最近一次 Owner 消息」还是「最近一次新建会话」。
2. Project↔Bot 显式成员还是会话派生。
3. Project 文件夹：登记宿主目录还是 Keel 托管；项目内是否共享挂载。
4. Pin 账号级 vs 租户级；是否手动排序。
5. Project Logo 是否接受生成器 + 上传。
6. 「全部/我的/共享给我」过滤保留还是由分类取代。

## Out of scope

- 跨租户 Project；多 Profile/多窗口；Project 内自动数据迁移（alpha 零兼容，新增表）。
- Board 分发与拆分若 Owner 选择放到后续批次，则本 change 只保留数据字段与设计，不在 v1 实现。

## Impact

- Web：`web/App.tsx`、`web/src/screens/session-list.tsx`、`web/src/data/store.ts`、`web/src/data/contract.ts`、`web/src/data/http.ts`、locale、新 `screens/books/projects*`、`screens/books/work-*`。
- 后端：sessions 列表投影、projects/pins 表与 API、工作区级 SSE；租户 schema 递增（PG + SQLite）。
- 设计：`design/work-ia/` 设计板与五态；OpenSpec specs 增量。
