# agent-board delta (keel-board-conformance)

## ADDED Requirements

### Requirement: 队列状态页签是五个主状态加打开子筛选

队列 MUST 渲染五个一级状态页签：`打开`、`完成`、`失败`、`已取消`、`全部`，
对应 query `state=open|completed|failed|canceled|all`。`打开` 被选中时 MUST 在
页签下方显示五个子筛选 chips：`全部打开`、`等待依赖`、`可认领`、`已认领`、
`待回复`，对应 `state=open|waiting|ready|claimed|blocked`。既有深链 MUST 继续
有效：`?state=ready`（以及 `waiting/claimed/blocked`）MUST 选中一级 `打开` 并选中
对应 chip，MUST NOT 404 或落到空列表。切换一级页签 MUST 写入真实 query，MUST NOT
出现不可达的页签。键盘 `[`/`]` MUST 在一级页签间循环，`1`–`5` MUST 在 `打开` 时
选择子筛选。

#### Scenario: 深链 state=ready 仍可达

- **WHEN** 打开 `/board?state=ready`
- **THEN** 一级页签 `打开` 选中，chip `可认领` 选中
- **AND** 队列请求仍携带 `state=ready`，列表只显示可认领任务

#### Scenario: 一级页签与 chip 都能切换

- **WHEN** 用户按 `完成` 一级页签，再按 `打开`，再按 chip `等待依赖`
- **THEN** query 依次变为 `completed`、`open`、`waiting`
- **AND** 每次都只显示对应状态，不存在只改视觉不改数据的页签

#### Scenario: 手机一行放下五个一级页签

- **WHEN** 390 视口打开队列
- **THEN** 五个一级页签在同一行内完整可见、可点，不被裁切
- **AND** 子筛选 chips 允许换行，不横向滚到半个字

### Requirement: 403/权限页不渲染不可用页头

同步或自动化视图缺少 `board.manage`（客户端能力或服务端 403）时，页面 MUST 只
渲染权限说明和返回路径（队列），MUST NOT 渲染页头、Live/只读 badge、视图 tabs、
频道切换器、刷新或新建任务等不可用入口。队列自身的权限/404/迁移页保持既有 quiet
形态。任何 403 页面 MUST NOT 先闪出完整页头再被替换。

#### Scenario: 读者深链同步页

- **WHEN** 只有 `board.read` 的读者打开 `/board/sync`
- **THEN** 页面显示缺少 `board.manage` 的说明和返回队列
- **AND** 不出现 live badge、同步/自动化视图 tabs、频道切换器、刷新或新建任务

#### Scenario: 服务端拒绝管理面

- **WHEN** 客户端自认有 `board.manage` 但同步状态读取返回 403
- **THEN** 同步页切换到同一个 quiet 权限页
- **AND** 不保留任何管理动作或页头操作

### Requirement: 新建任务 Sheet 使用 480px 桌面与全屏手机规格

新建任务 Sheet 在桌面（>767）MUST 是右侧 480px 面板；在手机（≤767）MUST 是
全屏 Sheet（宽高 100%、圆角 0、footer 固定可见）。控件继续使用 `field` 尺寸与
44px 触控下限；提交/取消在两种尺寸下都可达。

#### Scenario: 桌面 480

- **WHEN** 1280 视口打开新建任务
- **THEN** Sheet 面板宽度为 480px，body 可滚动，footer 固定

#### Scenario: 390 全屏

- **WHEN** 390 视口打开新建任务
- **THEN** Sheet 覆盖整个视口高度、圆角 0，提交按钮在视口内且 ≥44px

### Requirement: 状态 badge 使用设计稿的语义令牌与图标

状态 badge MUST 同时有文字、lucide 单色图标与主题 tint，并 MUST 按
DESIGN.md §3.3 映射：`waiting` outline + clock，`ready` default（实心）+ inbox，
`claimed` info + play，`blocked` warning + message，`completed` success + check，
`failed` destructive + alert，`canceled` secondary + x。MUST NOT 用绿色或 lock
表示 `claimed`，MUST NOT 只用颜色表达状态。

#### Scenario: 可认领是实心而不是 info

- **WHEN** 队列渲染一个 ready 任务
- **THEN** 状态 badge 使用 default 实心变体与 inbox 图标

#### Scenario: 已认领不是绿色锁

- **WHEN** 队列渲染一个 claimed 任务
- **THEN** 状态 badge 使用 info 变体与 play 图标
- **AND** 与 completed 的 success/check 在颜色和图标上可区分

#### Scenario: 待回复用 message

- **WHEN** 任务处于 blocked
- **THEN** 状态 badge 使用 warning 变体与 message 图标

### Requirement: 同步入口可启用/停用且失败回滚

同步入口卡 MUST 提供 `启用/停用` Switch（仅 `board.manage` 可见），调用
`PATCH /v1/board/sync/entries/{key}` 的 `enabled` 字段。停用 MUST 先二次确认并说明
“停用后不再收发外部消息；已同步的副本保留”；启用 MAY 立即生效。开关 MUST 先乐观
更新，失败 MUST 回滚到原值并在入口卡内显示可读错误，MUST NOT 假装成功。租户级
`board.sync.enabled=false` MUST 继续呈现为部署配置的空态，MUST NOT 伪造一个可编辑
的租户开关。

#### Scenario: 停用需要确认

- **WHEN** 管理者在入口卡上关闭 Switch
- **THEN** 出现确认框，说明停用后停止收发、副本保留
- **AND** 取消后入口保持启用，不发请求

#### Scenario: 停用成功

- **WHEN** 管理者确认停用
- **THEN** 开关立即显示停用，请求成功后入口状态为 `已停用`
- **AND** 出现成功提示

#### Scenario: 写失败回滚

- **WHEN** PATCH 返回 500
- **THEN** 开关回到原值，入口卡内显示失败原因
- **AND** 不出现“已停用”的假状态

### Requirement: 读取失败与写入不确定使用不同文案

同步/自动化状态读取失败 MUST 说“没能读到同步/自动化状态”，并明确“这次读取没有
写入任何内容”，提供重试与 request id（服务端提供时）。它们 MUST NOT 复用写入路径
的 `连接中断，结果未确认` / `可能已经写入` 文案。写入路径的“结果未确认”文案 MAY
保留给真正的写操作。队列/任务的读取失败继续说明“读取失败、已加载内容保留并标记
过期”，MUST NOT 暗示写入。

#### Scenario: 同步读取 500

- **WHEN** 同步状态读取返回 500（带 request id）
- **THEN** 页面标题为“没能读到同步状态”，说明没有写入任何内容
- **AND** 显示重试与 request id，不出现“可能已经写入”

#### Scenario: 自动化读取 500

- **WHEN** 自动化状态读取返回 500（带 request id）
- **THEN** 页面标题为“没能读到自动化状态”，说明没有写入任何内容
- **AND** 显示重试与 request id，不出现“可能已经写入”

### Requirement: 实时队列没有刷新，观察面保留显式刷新

队列视图 MUST NOT 渲染刷新按钮；断线只提供重连。同步/自动化是没有实时流的观察面，
MUST 保留设计稿 §4.4.1/§4.5.1 的显式刷新，用于重新读取健康状态；该刷新 MUST NOT
变成轮询或写入动作。

#### Scenario: 队列无刷新

- **WHEN** 1440 或 390 视口打开队列
- **THEN** 页面上没有 `board-refresh`

#### Scenario: 同步/自动化保留刷新

- **WHEN** 管理者打开同步或自动化
- **THEN** 页头提供刷新按钮，点击重新读取对应状态
- **AND** 队列仍没有刷新按钮
