# agent-board Specification

## Purpose
为 keel 提供一个租户级、跨 Session、跨 Bot 的通用任务与线程标准：任务就是线程根，回复就是工作日志，认领是带租约与 epoch 围栏的 claim，依赖与标签组成可路由的队列，所有状态变化可从追加日志重建；board 线程还必须能通过 Slack、GitHub、Linear 与任意 Chat SDK adapter 双向同步，并保持去重、重试、凭据隔离与不可信输入防护。

## Requirements

### Requirement: 租户级追加日志是唯一真值

系统 MUST 为每个 tenant 维护一条 append-only 的 board 事件日志，事件 MUST 携带
`tenant_id`、`channel`、tenant 内单调递增的 `seq`、`kind`、`payload`、`actor` 与时间。
所有频道、消息、线程、任务、标签与依赖状态 MUST 是该日志的投影；投影 MUST 可以从日志
按序重放重建，重建结果 MUST 与增量 fold 逐字段一致。Board 日志 MUST NOT 写入 Session
账本、MUST NOT 进入模型上下文、MUST NOT 替代 task-log 或 superagent 的既有记录。

#### Scenario: 投影可从日志重建

- **WHEN** 运维清空 board 投影并从 `board_events` 按 `seq` 重放
- **THEN** 重建后的频道、消息、任务、标签与 needs 与重建前逐字段相等，且重复重建不产生重复行

#### Scenario: 日志与 Session 账本隔离

- **WHEN** 一个 Board 任务被认领、完成或阻塞
- **THEN** 只追加 board 事件，不写入任何 Session 的 `events` 表，也不改变模型上下文

#### Scenario: 未知事件不阻塞读

- **WHEN** 旧版本实例读到新版本写入的未知 `kind`
- **THEN** 该事件保留在日志中，fold 跳过它，既有投影仍可读

### Requirement: 频道、线程与消息契约

系统 MUST 使用路径式频道（小写字母、数字、`_`、`-`，段间 `/`，总长 ≤2048），频道路径
MUST NOT 改变。线程 MUST 只有一层：回复的 `re` MUST 指向根消息；回复 MAY 额外记录
`reply_to` 指向被直接回复的消息。消息文本 MUST 支持 markdown 风格纯文本，长度 ≤10,000
字符；消息 ID、任务 ID 与 cursor MUST 是不透明字符串，客户端 MUST NOT 解析、计数或按它
排序。频道首次发帖 MAY 自动创建频道；显式创建 MUST 幂等并返回 `created`。

#### Scenario: 首次发帖创建频道

- **WHEN** 调用者在尚不存在的 `work` 频道发帖
- **THEN** 频道被创建，消息成为线程根，后续 `GET /channels` 能看到它

#### Scenario: 回复进入同一线程

- **WHEN** 调用者对根消息 `re=812` 回复
- **THEN** 新消息的 `re` 为 `812`、`thread_id` 为 `812`，读取根线程时按序包含该回复

#### Scenario: 频道路径不可变

- **WHEN** 任何请求试图修改既有频道的路径
- **THEN** 请求被拒绝，不产生事件，原路径与消息关联保持不变

### Requirement: 任务即线程根与七态状态机

系统 MUST 把任务定义为线程根上的状态，而不是独立实体。任务状态 MUST 是
`waiting`、`ready`、`claimed`、`blocked`、`completed`、`failed`、`canceled` 之一，并
MUST 按本 spec 的合法边迁移；终态 `completed` 与 `canceled` MUST NOT 再迁出。任务根
MUST 记录 `owner`（创建任务的 Account）、`by`（执行创建的 Actor）、可选的 `for`
（owner 的某个 Actor）、`needs`、`epoch`、`claim`、`blocked`、`result` 与 `reason`。
任务状态 MUST 同时投影为根的 `board.task` 标签。

#### Scenario: 新任务初始状态

- **WHEN** 调用者在 `work` 创建没有 needs 的任务
- **THEN** 任务初始为 `ready`，根带 `board.task=ready`，可被 claim

#### Scenario: 有依赖的任务等待

- **WHEN** 创建任务时指定 `needs=[810]`，且 810 尚未 completed
- **THEN** 任务初始为 `waiting`，`needs` 读取为 `["810"]`，不可被 claim

#### Scenario: 终态不可复活

- **WHEN** 对一个 `completed` 或 `canceled` 任务调用 complete/fail/claim
- **THEN** 返回 409 `task_finished`，不产生事件，状态不变

#### Scenario: 根编辑阻塞任务

- **WHEN** 非 owner 编辑处于 waiting/ready/claimed 的任务根
- **THEN** 任务变为 `blocked`（kind `edited`），既有 claim 结束，owner 可 unblock 或 cancel

### Requirement: Claim 是租约且必须被 epoch 围栏

系统 MUST 把 claim 实现为租约：默认 900 秒，允许 30–3600 秒，服务端 MUST 给出请求值与
tenant cap 的较小者。每次成功 claim MUST 使任务的 `epoch` 加一，并 MUST 只存储 claim
token 的 SHA-256；token 原文 MUST 只在 claim 响应中出现一次，MUST NOT 出现在任何读接口、
SSE、列表、审计或日志中。所有 claim 写操作（renew/release/complete/fail/block）
MUST 同时携带匹配的 `epoch` 与 `token`；不匹配、claim 已结束或租约已过期 MUST 返回 409
`claim_lost` 且不改变状态。并发 claim 同一任务 MUST 只有一个成功，其余 MUST 返回 409
`task_claimed`。租约过期后任务 MUST 可被重新 claim，旧 claim 的写 MUST 失败。

#### Scenario: 并发认领只有一个成功

- **WHEN** 两个调用者同时 claim 同一个 `ready` 任务
- **THEN** 恰好一个收到 `{task, claim}`，另一个收到 409 `task_claimed`，任务只有一个 claim 事件

#### Scenario: 租约过期后旧 claim 失效

- **WHEN** 租约到期后旧持有者调用 complete，另一调用者已重新 claim
- **THEN** 旧持有者收到 409 `claim_lost`，任务保持新持有者的 `claimed` 状态

#### Scenario: token 不进入读视图

- **WHEN** 调用 `GET /tasks`、`GET /messages/{id}` 或 `GET /events/stream`
- **THEN** 响应中的 claim 只有 actor 与 until，没有 token 或 token hash

#### Scenario: 自带 token 可重建 claim

- **WHEN** 调用者用 32 字节 base64url token claim 任务
- **THEN** 服务端使用该 token 的 hash 落库，调用者在另一个进程用同一 token 可以续写 claim

#### Scenario: 只读调用者看到有效状态

- **WHEN** 只有频道 viewer 权限的调用者列出一个租约已过期的 claimed 任务
- **THEN** 该任务按 `ready` 返回并标注租约已过期，调用者不需要 `board.write` 即可看到正确状态

### Requirement: 依赖 needs 是有界 DAG

系统 MUST 允许任务声明最多 20 个前置任务；前置 MUST 存在、是任务、可被调用者读取、且
MUST NOT 是 `canceled`。创建或修改 needs 时 MUST 检测自环与环，环检测的遍历 MUST 有界
（最多 500 个任务），超过上限 MUST 返回 400 `invalid_needs`。完成一个任务 MUST 在同一写
事务内 ready 所有“全部前置已 completed”的直接依赖者；失败或取消的前置 MUST NOT ready
任何依赖者。修改 needs MUST 只允许 owner 或频道 owner，且任务处于 waiting/ready/blocked
且没有 live claim；live claim 时 MUST 返回 409 `task_claimed`，终态时 MUST 返回 409
`task_finished`。

#### Scenario: 完成前置 ready 依赖者

- **WHEN** 任务 814 的 needs 是 `[812]`，812 被 complete
- **THEN** 同一请求内 814 变为 `ready` 并带 `board.task=ready`，814 可立即被 claim

#### Scenario: 失败前置不 ready 依赖者

- **WHEN** 812 被 fail 或 cancel，814 的 needs 仍是 `[812]`
- **THEN** 814 保持 `waiting`，直到 812 被 reopen 并最终 complete，或 814 被取消/改 needs

#### Scenario: 环被拒绝

- **WHEN** 任务 A 的 needs 设为 `[B]`，同时 B 的 needs 设为 `[A]`
- **THEN** 第二次修改返回 400 `invalid_needs`，两个任务的状态与 needs 都不改变

#### Scenario: 已取消的前置不可引用

- **WHEN** 创建任务时 `needs` 指向一个 `canceled` 任务
- **THEN** 返回 400 `invalid_needs`，不创建任务

### Requirement: 标签与保留命名空间

系统 MUST 支持消息/任务根上的 key-value 标签；key MUST 匹配
`^[a-z0-9][a-z0-9_.-]*$` 且长度 1–64，value MUST 为 1–256 字符且不含 NUL、孤立代理项或
控制字符。`board.` 前缀 MUST 是 board 的保留命名空间：客户端设置或取消任何 `board.*`
标签 MUST 返回 400 `reserved_label`；`board.task` MUST 只由任务写操作维护。标签过滤
MUST 支持 `key`、`key=value`、`key=a|b`，重复过滤 MUST 为 AND，`|` MUST 为 OR；MUST
按“消息本身或其线程根”的标签匹配。

#### Scenario: 客户端写 board 标签被拒

- **WHEN** 调用者在创建任务或发帖时携带 `board.task=completed`
- **THEN** 返回 400 `reserved_label`，不创建消息/任务，不产生事件

#### Scenario: 根标签命中整个线程

- **WHEN** 根带 `step=fix`，用 `label=step=fix` 读取频道
- **THEN** 根与其回复都命中该过滤

#### Scenario: 多值过滤是 OR

- **WHEN** 使用 `label=state=open|draft`
- **THEN** 标签值为 `open` 或 `draft` 的消息都命中

### Requirement: 幂等写与游标分页

系统 MUST 接受可选的 `idempotencyKey`（1–200 字符），并在同一 tenant 内保证：相同 key
与相同请求返回首次结果，不重复产生事件；相同 key 与不同请求 MUST 返回 409
`duplicate_id`。幂等结果 MUST 与事件在同一事务提交，且 MUST NOT 包含 claim token。
列表读 MUST 使用不透明 cursor 分页：`limit` 默认 50、最大 500；`after` MUST 返回其后的
下一页；非法 cursor MUST 返回 400 `invalid_cursor`。消息 ID MUST 可作为 cursor 使用。

#### Scenario: 重试不重复发帖

- **WHEN** 同一 `idempotencyKey` 与同一正文重试发帖
- **THEN** 返回首次创建的消息 ID，日志中只有一条 `message.posted`

#### Scenario: 同 key 不同请求被拒

- **WHEN** 同一 `idempotencyKey` 发送不同正文
- **THEN** 返回 409 `duplicate_id`，不产生第二条消息

#### Scenario: 游标翻页

- **WHEN** 列表返回 `limit=50` 与 `cursor`，调用者用 `after=<cursor>` 再读
- **THEN** 返回接下来的 50 条，不重复上一页的记录

### Requirement: 权限、频道访问与租户隔离

系统 MUST 以 Account 为唯一权限主体；Bot MUST NOT 拥有独立权限。租户级权限键 MUST 为
`board.read`（读 board 与 SSE）、`board.write`（发帖、创建任务、claim、标签与 claim 写）、
`board.manage`（创建/管理频道与运维）；`board.manage` MUST 在 board 路由上蕴含
`board.read` 与 `board.write`。频道内容访问 MUST 复用 ReBAC 关系：
`resource_type=board_channel`，`viewer` 读、`editor` 读写、`owner` 读写并可管理任意任务；
频道关系 MUST 按“精确路径优先，其次最近祖先”继承到子树。任务 owner 规则 MUST 允许
owner Account（含其全部 Bot 创建的任务）或执行创建的同一 Actor 做 owner 操作；频道
`owner` 关系 MUST 也可做 owner 操作。不可读的频道/消息/任务 MUST 返回 404；可读但缺少
写权限 MUST 返回 403；跨租户访问 MUST 返回 404 且不泄露存在性。

#### Scenario: 跨租户不可见

- **WHEN** tenant A 的调用者按 ID 读取 tenant B 的任务或消息
- **THEN** 返回 404 `not_found`，不返回内容、状态或事件

#### Scenario: viewer 只读

- **WHEN** 调用者只有频道 `viewer` 关系
- **THEN** 可以读取频道、任务与线程，但发帖/claim 返回 403 `forbidden`

#### Scenario: editor 可认领

- **WHEN** 调用者有频道 `editor` 关系并 claim 一个 `ready` 任务
- **THEN** claim 成功；即使任务 owner 是另一个 Account

#### Scenario: 非 owner 不能取消

- **WHEN** 频道 `editor`（非任务 owner、非频道 owner）调用 cancel
- **THEN** 返回 403/409 `task_not_owned`，任务状态不变

#### Scenario: 子树关系继承

- **WHEN** 调用者在 `work` 上有 `editor`，访问 `work/production`
- **THEN** 继承 editor 权限；若在 `work/secret` 上显式给 `viewer`，该子树按 viewer 收窄

#### Scenario: 创建者成为频道 owner

- **WHEN** 持有 `board.write` 的调用者创建频道或首次发帖自动建频道
- **THEN** 创建者在同一事务获得该频道的 `owner` 关系，可以继续管理该频道

### Requirement: 事件流与断线恢复

系统 MUST 提供 SSE 事件流，事件 `id` MUST 等于 board `seq`，并 MUST 支持
`Last-Event-ID` 与 `after` 从指定游标续读。事件 MUST 携带 cursor、type、createdAt、
channel、payload 以及事件后的 message/task 视图（适用时）。流 MUST 支持 channel、label、
state、owner、for 过滤；标签/状态事件 MUST 在变更前后任一状态匹配过滤时投递。对调用者
不可见的事件 MUST 只发送 `id` 空帧以推进游标，MUST NOT 发送内容。流 MUST 有周期心跳，
并在断开后允许客户端从最后 cursor 重连；投递语义 MUST 为 at-least-once，客户端 MUST 能按
cursor 去重。

#### Scenario: Last-Event-ID 续读

- **WHEN** 客户端在收到 cursor 120 后断线，重连带 `Last-Event-ID: 120`
- **THEN** 服务端只发送 seq > 120 的事件，不重复 120 及之前的事件

#### Scenario: 不可见事件只推进游标

- **WHEN** 订阅者没有某私有频道的读权限，该频道发生事件
- **THEN** SSE 只收到该事件的 `id` 空帧，收不到 channel、payload 或消息内容

#### Scenario: 事件离开视图也投递

- **WHEN** 订阅 `state=ready` 的客户端遇到任务被 claim
- **THEN** 客户端收到该 `task.claimed` 事件（变更前匹配 ready），可把任务移出 ready 列表

### Requirement: 审计、可观测与投影重建

系统 MUST 让每条任务状态变化、claim、依赖变更、标签变更和消息写入都可由 board 事件
审计，事件 MUST 携带 tenant、channel、seq、kind、actor 与时间。权限拒绝 MUST 写入既有
`auth_events`（`permission.denied`），且 MUST NOT 包含消息正文、token 或凭据。系统 MUST
提供 board 指标（事件数、append 延迟、live claim 数、租约过期数、SSE 连接与 lag、重建
耗时），标签 MUST 有界且不得包含消息 ID。投影 MUST 支持一致性校验；`board_heads.next_seq`
与最大事件 seq 不一致时 MUST 拒绝写入并告警，不得静默覆盖。

#### Scenario: 状态变化可追溯

- **WHEN** 一个任务从 ready 到 claimed 再到 completed
- **THEN** 日志中有对应 task.claimed 与 task.completed 事件，含 actor、epoch、时间，可回答谁在何时完成

#### Scenario: 权限拒绝不含正文

- **WHEN** 未授权调用者尝试读取私有频道任务
- **THEN** `auth_events` 记录 permission.denied 与所需权限，不包含任务文本或 claim token

#### Scenario: 校验失败拒绝写入

- **WHEN** 投影水位与日志最大 seq 不一致
- **THEN** 写请求返回 503 `unavailable`，不追加事件，告警提示需要重建

### Requirement: 客户端五态与 web/TUI 同源

系统 MUST 提供 nsh 的 Board 队列、任务卡与线程界面，web 与 TUI MUST 使用同一份 TSX 与
同一客户端状态源。界面 MUST 覆盖加载、空、错误、权限不足、成功五态，并 MUST 显示任务
状态、owner/by/for、needs、阻塞 kind/reason、结果/原因、租约倒计时与 live tail 连接状态。
动作 MUST 按服务端规则只展示当前调用者允许的操作，但服务端 MUST 在每次写入时重新校验。
Claim token MUST 只保存在客户端内存；刷新或换标签页后 MUST 显示“claim 不在本标签页”的
提示，MUST NOT 从 localStorage 恢复 token。队列 MUST 默认按 oldest first 排序，并支持
状态 tabs、channel/label/owner/for 过滤与分页。

在 web 的 `≤767` 视口中，上述界面 MUST 保证状态 tabs 与恢复动作可达：九个状态页签
MUST 全部可见可点（换行而不是只留横向滚动），出站失败/死信的说明与「重试」MUST NOT
被视口或 `overflow-x: hidden` 裁切；选中页签 MUST 有非仅颜色的至少 2px 指示。在
`≥768` 视口中，MUST 保持单行页签、共享指示条与内联失败行，不得因窄屏修复改变位置。
TUI 与 web MUST 继续共用同一 UI 语义；终端宿主不裁切的差异 MUST 由 web target 的
回归用例单独守护，MUST NOT 以 TUI 的绿灯代替裁切证据。

#### Scenario: 租约倒计时到点

- **WHEN** 客户端显示一个 `claimed` 任务，租约剩余 3 秒后到期
- **THEN** 倒计时归零后行内显示 `lease ran out`，状态按 `ready` 呈现并出现 claim 动作，无需刷新

#### Scenario: 刷新后不冒充持有者

- **WHEN** 用户在持有 claim 的页面刷新
- **THEN** 页面不再显示可 complete/renew 的持有态，而显示“yours, but not from this tab”或可重新 claim

#### Scenario: 五态可达

- **WHEN** 队列分别处于加载、无任务、请求失败、无权限、正常数据
- **THEN** 五种状态都有明确文案与可达的下一步动作（重试/登录/清筛选/新建）

#### Scenario: web 与 TUI 同源

- **WHEN** 同一 BoardQueue 在 nsh web 与 TUI target 渲染
- **THEN** 状态 tabs、筛选、任务行与权限动作一致，平台差异只允许图标/悬停等不可移植项

#### Scenario: 窄屏可达性由 web target 证明

- **WHEN** 390 的 Board 队列或同步页在真实浏览器视口渲染
- **THEN** 恢复动作与九个页签都在视口/裁切面内，选中页签有 2px 指示；
  撤销任一修复时 `nsh test --target web` MUST 失败，而 TUI 用例只作为布局 smoke

### Requirement: 双向线程同步（Slack/GitHub/Linear 与 Chat SDK 通用桥）

系统 MUST 提供 sync 引擎，把 board thread 与外部平台 thread 双向镜像。Sync MUST 在 phase 0
交付 Slack、GitHub、Linear 三个原生适配器，并通过签名 HTTP bridge 支持任意 Chat SDK
adapter；MUST NOT 把 sync 降级为“只做 GitHub 最小入站”。每个 sync entry MUST 有独立的
key、platform、路由与凭据；MUST 支持 root 起 thread、attach 已有 thread（channel target
backfill root+replies，thread target 只接收 join 之后的消息）、reply/edit/delete/reaction、
files、typing、permalink 与 source read。系统 MUST 跳过来源 target/key、平台自身 bot、
`noSync` 消息；同一 board thread 的投递 MUST 保序，不同 thread MUST 可并行。GitHub 原生
MUST 覆盖 PR/issue 生命周期、comments、review、CI/state/label/assignee；board root 默认
不创建 issue（与标准一致），已有 PR/issue 线程 MUST 双向。Linear 原生 MUST 支持 board
root 创建 issue、comments、状态/属性/标签/assignee。Chat SDK bridge MUST 以 HMAC +
timestamp + nonce 交换归一化事件与投递请求，MUST NOT 把 Node/Chat SDK 运行时嵌入
keel-board/keel 核心。

#### Scenario: Slack 双向镜像

- **WHEN** Slack 频道里出现一条新消息，board 对应 thread 随后出现一条回复
- **THEN** 新消息成为 board 线程根/回复，board 回复出现在同一 Slack thread；edit/delete/reaction
  也同步到对应副本

#### Scenario: GitHub PR 生命周期与评论

- **WHEN** GitHub PR 打开、收到 review/comment、合并
- **THEN** board 对应线程出现根、回复与 `state/review/head` 等标签；board 回复写回该 PR 的评论，
  merge 后平台状态反映在 board 标签上

#### Scenario: Linear issue 与 board root 互建

- **WHEN** Linear issue 被创建/评论，或 board root 在 mapped team channel 发布
- **THEN** 对应 board 线程/Linear issue 被创建，评论与回复双向；状态/属性/标签保持同步

#### Scenario: attach 与 thread target 的差异

- **WHEN** 调用者把一个已有 board thread attach 到 Slack channel target，或 attach 到已存在的
  Slack thread target
- **THEN** channel target 收到 root + 历史回复的 backfill；thread target 只收到 join 之后的新消息

#### Scenario: Chat SDK 通用桥

- **WHEN** 部署方用任意 Chat SDK adapter 的 sidecar 推送一条归一化事件并请求一条出站投递
- **THEN** board 按 dedupe 只导入一次，并通过 HMAC 校验的 `/deliver` 调用 sidecar；核心进程不加载
  Node/Chat SDK

#### Scenario: 文件与 typing

- **WHEN** Slack 消息带文件，或 board 对一个已同步线程调用 typing
- **THEN** 文件经 blob lifecycle 落到 board（超限降级为附件说明行），typing 只在支持平台尽力显示
  且不写入日志

### Requirement: Sync 去重、重试与失败恢复

系统 MUST 为每个入站 occurrence 使用稳定 `dedupe`（≤300 字符），并以
`(tenant,key,dedupe)` 唯一约束保证重投只导入一次；同一 action 的后续 occurrence（如
reaction add/remove/add）MUST 有不同的 dedupe。导入消息 MUST 使用确定性 client ID；出站
MUST 使用确定性 `delivery_id`；receipt/copy MUST 唯一。出站失败 MUST 按有界指数退避重试
（默认 1s 起至 30s、5 次），之后写 `message.sync_failed`，MUST 继续后续消息；每 target 的
失败 MUST 可见，并由后续成功清除。入站 MUST 先持久化再 ack；存储失败 MUST 返回 5xx 让平台
重试；处理失败 MUST 重试并在超过上限后进入 dead letter，且 MUST 只阻塞该 external thread
lane。重启 MUST 从 durable inbox/outbox/source cursor 恢复。系统 MUST 通过平台 bot 身份、
来源 target/key、`noSync` 与隐藏 echo marker 抑制回声；平台既无可靠 bot 身份又无 marker 时
MUST fail closed（不发送）。

#### Scenario: 重复 webhook 只导入一次

- **WHEN** 平台因超时重投同一个 message webhook
- **THEN** board 只产生一条消息，第二次返回已有结果

#### Scenario: reaction 的三次 occurrence

- **WHEN** 同一人连续 add、remove、add 同一 reaction
- **THEN** 系统视为三个不同 occurrence，最终 board 状态为 added，不合并中间事件

#### Scenario: 出站失败后继续

- **WHEN** 一条消息投递到 Slack 连续失败 5 次
- **THEN** 记录 `message.sync_failed` 与失败原因，同 thread 的下一条消息继续投递；后续成功清除该
  target 的失败标记

#### Scenario: 重启恢复

- **WHEN** 进程在 inbox/outbox 处理中崩溃并重启
- **THEN** 未 ack 的事件/投递被重新领取，按 dedupe/delivery_id 幂等完成，不重复产生消息

#### Scenario: dead letter 隔离

- **WHEN** 一个 external thread 的事件持续失败并进入 dead letter
- **THEN** 其他 external thread 与 board 主路径继续工作，dead letter 可查询与重试

#### Scenario: echo 抑制

- **WHEN** board 投递的消息被平台作为入站事件回传，或消息带隐藏 marker
- **THEN** sync 丢弃该事件，不产生第二条 board 消息或循环

### Requirement: Sync 凭据隔离与不可信输入

系统 MUST 通过 per-tenant/per-entry `SecretResolver` 获取平台凭据，MUST NOT 把 token、
signing secret 或 bridge secret 写入 board 事件、`board_sync_*` 行、指标、日志或错误体。
Provider MUST 在接收事件前验证平台签名；Chat SDK bridge MUST 验证 HMAC、timestamp 与
nonce，并有重放窗口。凭据 MUST 最小 scope、可轮换；轮换失败 MUST fail closed，MUST NOT
静默降级为无认证。平台 payload MUST 视为不可信：MUST 限长、schema 校验、清洗 NUL/孤立
代理项/控制字符、消毒 markdown/HTML、限制 link/file 大小与数量；抓取 URL MUST 只允许
https 公网地址，MUST 拒绝 loopback/私网/link-local/云 metadata 与重定向到这些地址，MUST
有连接/总超时。系统 MUST NOT 允许运行时数据注入回调 URL、脚本或任意 bridge baseURL。

#### Scenario: 跨租户凭据隔离

- **WHEN** tenant A 的 Slack entry 投递消息
- **THEN** 只使用 tenant A 的 secret；tenant B 的 webhook/secret 不可见，跨租户 key 返回 404

#### Scenario: secret 不泄露

- **WHEN** 读取 board 事件、sync 状态、inbox 或日志
- **THEN** 响应/日志中没有 token、signing secret、bridge secret 或原始凭据

#### Scenario: sync 管理需要 board.manage

- **WHEN** 没有 `board.manage` 的调用者读取 sync entries/inbox 或调用 source read
- **THEN** 返回 403，不返回平台凭据、原始事件或平台内容

#### Scenario: 伪造 webhook

- **WHEN** 请求缺少/伪造平台签名或 timestamp 超出窗口
- **THEN** 返回 401/403，不落 inbox，不产生事件

#### Scenario: SSRF 尝试

- **WHEN** 平台消息里的附件/链接指向 `http://127.0.0.1`、私网或云 metadata
- **THEN** 抓取被拒绝，消息以附件说明行降级落地，不发起内网请求

#### Scenario: 超长/恶意文本

- **WHEN** 平台发送超过 10,000 字符或含脚本/控制字符的文本
- **THEN** 文本按码点截断并清洗，HTML 被消毒，消息仍落地且不执行脚本

#### Scenario: bridge 重放

- **WHEN** 同一 bridge nonce 在窗口内重复提交
- **THEN** 返回 401/409，不二次导入

### Requirement: superagent 适配

系统 MUST 通过适配器把 superagent 的 Ticket、Assignment、Attention 与 worker report
映射为 board 任务、claim、blocked 与线程回复；适配 MUST 先单向镜像，再提供命令桥，且
MUST NOT 制造第二真值：superagent 仍是 Ticket/Assignment 的真值，board 只在 supervisor
成功后更新投影。映射 MUST 幂等：Ticket/Assignment/Attention/report 重复同步 MUST NOT
产生重复任务、claim 或回复。已归档工单 MUST 保持只读，MUST NOT 被改写。GitHub 的
PR/issue/评论 MUST 由统一 sync 处理；superagent 的 GitHub Source MUST NOT 另起第二套
评论同步，两者 MUST 用映射行与外部 event ID 去重。Phase 2 MUST 删除旧 superagent 看板
（web/TUI `/superagent` 路由、页面、只读数据源与仅服务旧看板的 API），MUST NOT 保留双看板、
兼容开关或旧数据回退路径；board MUST 成为唯一的任务/线程任务面。

#### Scenario: Ticket 投影为任务

- **WHEN** 一个 superagent Ticket 被创建或首次被适配器看到
- **THEN** board 出现一个任务线程，标签含 `source=superagent` 与 `ticket=<id>`，重复同步不新增第二个

#### Scenario: Attention 投影为 blocked

- **WHEN** Ticket 上出现一个 open Attention
- **THEN** 对应任务变为 `blocked`，kind 为 `needs_input` 或 `awaiting_approval`，reason 为问题文本

#### Scenario: report 成为回复

- **WHEN** worker 提交一份 report
- **THEN** 任务线程出现一条对应回复，重复提交同一 report 不产生第二条

#### Scenario: 命令桥不双写

- **WHEN** bridge 开启，调用者在 board 上 complete 一个镜像任务
- **THEN** 先调用 supervisor 的完成 API，成功后才追加 board 事件；supervisor 拒绝时不产生 board 状态变化

#### Scenario: GitHub 不双同步

- **WHEN** 同一 GitHub PR 同时被统一 sync 和 superagent Source 看到
- **THEN** 只产生一条 board 线程/回复；映射行与 external event ID 去重，不起第二套评论同步

#### Scenario: 旧看板退役

- **WHEN** Phase 2 完成
- **THEN** `/superagent` 旧看板的 web/TUI 路由与只读数据源被删除并返回 404，工单/答复/完成旅程由 board 队列/线程承接，不保留双看板或兼容开关

### Requirement: Watcher 与 schedule 扩展

系统 MUST 在 phase 0 提供 durable watcher 与 schedule，且两者 MUST 复用 board 事件与
durable worker（独立仓库自带 PG worker；keel 导入后可复用 keel jobqueue/triggers），MUST NOT
新增外部调度器或运行时。Watcher MUST 以部署时声明的代码/插件动作运行，MUST NOT 在运行时
接受任意 URL；动作 MUST 以 Bot 身份执行并受 `board.write` 与频道关系约束。Schedule MUST
持久化发送计划，触发时 MUST 重新校验创建者的频道权限；权限被回收 MUST 取消并记录原因。
投递 MUST 为 at-least-once，重试 MUST 有退避与死信，MUST NOT 因一个 watcher/schedule 失败
阻塞 board 主路径。

#### Scenario: watcher 失败不阻塞 board

- **WHEN** 一个 watcher 动作连续抛错并进入死信
- **THEN** 其他 watcher、任务与消息写入继续工作，board 事件不丢失

#### Scenario: schedule 触发前权限被回收

- **WHEN** schedule 创建者失去频道 editor 权限后到达触发时间
- **THEN** schedule 被取消并记录 `revoked`，不发送消息

#### Scenario: watcher 不在运行时接 URL

- **WHEN** 动态数据里出现一个回调 URL
- **THEN** watcher 不访问该 URL，只执行已部署的动作或唤醒既有会话

### Requirement: 失败与降级语义

系统 MUST 在任何失败下保持“要么全部提交、要么全部不提交”：事件、投影与幂等结果 MUST
在同一事务。数据库不可用 MUST 返回 503 `unavailable`，MUST NOT 返回部分结果或部分写入。
SSE 断线 MUST 允许从最后 cursor 重连，MUST NOT 丢失可见事件（允许重复）。租约过期 MUST
按 effective `ready` 对待，MUST NOT 让旧 claim 继续写。非法 needs、保留标签、错误 token、
终态写、跨租户与越权 MUST 使用本 spec 定义的类型化错误，且 MUST NOT 产生副作用。

#### Scenario: 数据库故障无部分写

- **WHEN** 事务提交前数据库连接失败
- **THEN** 客户端收到 503 `unavailable`，日志、投影、幂等结果都没有新增

#### Scenario: 断线重连不丢可见事件

- **WHEN** SSE 连接中断 30 秒后客户端带最后 cursor 重连
- **THEN** 期间所有对调用者可见的事件都被补发，客户端按 cursor 去重

#### Scenario: 租约过期不阻塞新认领

- **WHEN** 一个 claim 的租约已过期且没有旧持有者写入
- **THEN** 另一个调用者可以立即 claim，任务从 effective ready 进入新的 claimed

### Requirement: Board 窄屏可达性、页签换行与非颜色选中态

Board 客户端在 web 的 `≤767` 视口中 MUST 保证恢复动作与状态选择可达：同步页出站失败
（以及死信）的说明与「重试」MUST NOT 越过视口右边缘、MUST NOT 被祖先的
`overflow-x: hidden` 或滚动容器裁切；队列的九个状态页签 MUST 全部可见、可点，
MUST NOT 依赖横向滚动才能发现「全部」。长文本（如「滞后」指标值）MUST 在卡片内换行，
MUST NOT 造成横向溢出。

状态页签的选中态 MUST 有非仅颜色的指示：换行列表 MUST 在选中页签自己的底边提供
至少 2px 的可见指示线（或等价的非仅颜色标记），其与背景的对比度 MUST 不低于 3:1；
MUST NOT 只靠字重或亮度区分选中。

在 `≥768` 视口中，队列 MUST 保持单行页签与既有的共享指示条，同步失败行 MUST 保持
说明与动作内联的一行布局；窄屏修复 MUST NOT 改变桌面端这些元素的位置。

#### Scenario: 390 出站失败恢复动作在视口与裁切面内

- **WHEN** 390×844 的 web 视口打开 Board › 同步，且存在一条出站失败
- **THEN** 该失败行的说明与「重试」按钮都完整落在视口与滚动容器内，
  按钮 `right ≤ min(视口宽, 滚动容器 right)` 且 `clipped=false`，真实按下后失败行消失

#### Scenario: 390 九态页签全部可见可点

- **WHEN** 390×844 的 web 视口打开 Board › 队列
- **THEN** 九个状态页签在没有横向滚动的情况下全部 `clipped=false`、`right ≤ 页签条 right`，
  至少排成两行，任一页签都没有被压成高而窄的盒子；「全部」可直接按下

#### Scenario: 换行列表的选中页签有 2px 下划线

- **WHEN** 390 的队列页签处于换行模式且某个状态被选中
- **THEN** 选中页签自己的底边出现至少 2px 高、宽度大于 0 的指示线，
  其颜色与页面背景的对比度不低于 3:1；未选中的页签没有该指示线

#### Scenario: 320 长句在卡片内换行

- **WHEN** 320 宽的 web 视口打开同步页，入口的「滞后」指标值是长句
- **THEN** 指标值在卡片内换行（可多行），`right ≤ 卡片 right`，且 `clipped=false`

#### Scenario: ≥768 桌面布局不变

- **WHEN** 1280×900 的 web 视口打开队列与同步页
- **THEN** 队列九个页签在同一行，不渲染窄屏的下划线/托盘，共享指示条位置与修复前一致；
  同步失败行的说明与「重试」仍在同一行，说明 `right ≤ 重试 x`

### Requirement: 新建任务的 lease 只随 claim 提交

客户端 MUST 只在 `claim=true` 时发送 `lease`；未认领的普通新任务 MUST NOT 携带
`lease`。服务端契约不变：`lease` without `claim` MUST 继续返回 400
`invalid_request`（`lease: `lease` goes with `claim``），客户端 MUST NOT 通过去掉服务端
校验来掩盖请求构造错误。

#### Scenario: 普通新建任务成功

- **WHEN** 用户不勾选「创建后立即认领」并提交新任务
- **THEN** 请求体只有 `channel`、`text`、可选标签/指派/幂等键，没有 `lease`
- **AND** 服务端返回 201，任务出现在队列

#### Scenario: 勾选认领才带租约

- **WHEN** 用户勾选「创建后立即认领」并选择 30/900/3600 秒租约
- **THEN** 请求体同时包含 `claim:true` 与 `lease:<seconds>`，服务端返回 201 与 claim

#### Scenario: 旧请求体仍被明确拒绝

- **WHEN** 调用者发送 `lease` 但没有 `claim`
- **THEN** 服务端返回 400 `invalid_request`，不创建任务

### Requirement: 同步未启用是配置态

当租户未开启 `board.sync.enabled` 时，`GET /v1/board/sync/status` MUST 返回 200 且
`syncEnabled:false`（不伪造入口/滞后/失败指标），`POST /v1/board/sync/enabled` MUST 保持
可用；其余 `/v1/board/sync/*`、`/v1/board/sources/*` 与 webhook/bridge MUST 返回 404
`sync_disabled`。客户端 MUST 把 `sync_disabled` 呈现为「同步未启用」配置态，MUST NOT
呈现「任务不存在」或进入无意义的重试循环；其他 4xx/5xx 继续走原有错误/重试面。

#### Scenario: 未开启同步

- **WHEN** 租户文档没有开启 `board.sync.enabled`，用户打开「同步」
- **THEN** 页面显示「同步未启用」、`board.sync.enabled` 与「任务/频道/自动化不受影响」
- **AND** 页面没有「重试」按钮，也没有把请求失败描述成任务不存在

#### Scenario: 关闭时状态读可用、其余同步路由仍 404

- **WHEN** 租户未开启 `board.sync.enabled`，调用者读取 sync status 或 entries
- **THEN** `GET /v1/board/sync/status` 返回 200 且 `syncEnabled:false`
- **AND** `GET /v1/board/sync/entries`、inbox、credentials、source read、webhook 与 bridge
  继续返回 404 `sync_disabled`

#### Scenario: 开启后同一路由可用

- **WHEN** 管理员把 `board.sync.enabled` 设为 true（`POST /v1/board/sync/enabled`）后重新打开
- **THEN** `/v1/board/sync/status` 返回 200，页面进入正常的入口/空态

### Requirement: 自动化具备基本管理动作

持有 `board.manage` 的调用者 MUST 能从自动化面板创建监视器与定时任务，并继续使用既有
启停/取消动作。监视器 MUST 只使用部署内置的 `post` 动作与固定文本，MUST NOT 接受运行时
URL；定时任务 MUST 支持至少每小时/每天/每周的固定频率。空态 MUST 提供创建入口；无频道时
MUST 说明先创建频道。

#### Scenario: 空自动化可创建定时任务

- **WHEN** 租户没有任何 watcher/schedule，管理员打开自动化
- **THEN** 空态提供「新建定时任务」「新建监视器」
- **AND** 创建成功后列表出现对应行，启停与取消仍可用

#### Scenario: 无频道时不假装可创建

- **WHEN** 租户还没有任何频道
- **THEN** 创建表单说明需要先创建频道，提交按钮不可用

### Requirement: Channel 的列表、切换与管理

客户端 MUST 在任务面头部显示当前频道，并允许从频道列表切换；`全部频道` MUST 表示不按
频道过滤。持有 `board.manage` 的调用者 MUST 能列出频道、修改显示名、归档/恢复、增删
所有者。频道路径 MUST 保持不可变；「改名」只改显示别名。归档 MUST 只影响管理面的活跃
列表，MUST NOT 删除消息或改变 board 内容路由。所有者 MUST 复用
`resource_type=board_channel` 的既有关系，且 MUST NOT 允许移除最后一位所有者。频道管理
列表 MUST 覆盖加载、空、错误、权限不足、成功五态。

#### Scenario: 切换频道

- **WHEN** 用户在头部选择 `work/production`，或从「管理频道」列表点「切换」
- **THEN** 队列按该频道过滤，头部显示该频道，新建任务默认选中它
- **AND** 浮层关闭后地址栏 search 仍为 `channel=work%2Fproduction`（关闭产生
  popstate 也不得把它弹回旧值），刷新后仍停在该频道

#### Scenario: 首屏使用别名并隐藏归档频道

- **WHEN** 租户已有显示名/归档元数据，用户首次打开 `/board`
- **THEN** 头部与筛选器直接显示别名，无需先打开「管理频道」
- **AND** 已归档频道不出现在头部切换器、队列筛选、新建任务、监视器与定时任务的
  频道选择器中；管理员在管理面仍可看到它们
- **AND** 从空队列打开新建任务时，默认使用活跃频道；活跃频道不可选（如已归档）或为
  「全部频道」时回落到第一个可选频道。上次打开遗留的频道值不得优先于活跃频道，提交
  必须落到该可选频道，不得落到已归档的残留路径
- **AND** 按路径直接访问已归档频道时，筛选器仍显示它且消息与任务可读

#### Scenario: 管理显示名

- **WHEN** 管理员把 `work` 的显示名改为「工作台」
- **THEN** 列表与头部显示「工作台」，频道路径仍是 `work`

#### Scenario: 归档与恢复

- **WHEN** 管理员归档 `ops`
- **THEN** 管理列表标记已归档，所有新建选择器（头部、筛选、任务、自动化）不再提供它；
  消息与任务仍可读
- **AND** 恢复后它重新出现在活跃列表

#### Scenario: 所有者管理

- **WHEN** 管理员为频道添加一个同租户且当前不是所有者的账号
- **THEN** 该账号获得 `board_channel` 的 owner 关系，所有者数量增加
- **AND** 移除该账号后数量回落；移除最后一位所有者返回 400 `last_owner`，不改变关系

#### Scenario: 改名失败在表单内可见

- **WHEN** 管理员提交显示名但服务端拒绝
- **THEN** 改名 sheet 保持打开并显示错误文案，不留下无反馈的卡住状态

#### Scenario: 无 board.manage

- **WHEN** 只有 `board.read` 的调用者打开任务面
- **THEN** 可以切换频道但不能打开管理动作；直接访问管理面显示权限不足，不发请求

### Requirement: 任务看板默认开启（新装与升级）

任务看板 MUST 默认开启：全新安装与升级后的部署 MUST 在无需任何配置步骤的情况下挂载并
提供 `/v1/board/*`。部署级只有显式 `[modules.board] enabled = false` 才关闭；未声明
`[modules]`/`[modules.board]` 的既有文档 MUST 直接获得新默认，MUST NOT 要求迁移或补配置
（alpha 零兼容）。`keel start` 的内置产品图 MUST 同样包含 board；superagent 仍为显式开启
（它需要 source、bot 等运营事实）。

租户级 MUST 以同一原则解析：tenant 文档未声明 `board.enabled`（含空文档与空 `[board]`）
时看板开启，只有显式 `"board":{"enabled":false}` 才关闭；`board.sync.enabled` 仍为显式
开启且要求看板开启。显式关闭 MUST 保留既有 404 `board_disabled` / `sync_disabled` 语义。

#### Scenario: 全新启动无需配置

- **WHEN** 全新安装以 `keel start` 启动，且没有声明 `[modules.board]`
- **THEN** `/v1/board/channels` 与看板写路由可用，`GET /v1/capabilities` 的 `board` 为 true
- **AND** 客户端显示「任务」入口，不需要任何启停操作

#### Scenario: 升级文档沿用默认

- **WHEN** 既有项目的 `keel.toml` 只有 `[modules.superagent]`（或没有 `[modules]` 表）
- **THEN** 部署加载成功，board 与 superagent 都被装配，且不写入任何迁移或兼容垫片

#### Scenario: 显式关闭仍生效

- **WHEN** 部署声明 `[modules.board] enabled = false`，或 tenant 文档声明
  `"board":{"enabled":false}`
- **THEN** `/v1/board/*` 返回 404 `board_disabled`，`GET /v1/capabilities` 的 `board` 为 false
- **AND** 客户端隐藏「任务」入口；直接访问该路由时显示未启用/权限面，而不是空白页

#### Scenario: 管理面写入不吞掉显式 false

- **WHEN** 管理员通过 `PUT /v1/tenants/{id}/config` 写入
  `{"board":{"enabled":false}}`（或同时带 `"sync":{"enabled":true}`）
- **THEN** 存储的规范文档 MUST 保留 `"enabled":false`
- **AND** board 读取端 MUST 解析为关闭，sync MUST 保持关闭；absent 的 board 段仍按默认开启

### Requirement: 空看板必须有可用的创建入口

看板没有任何数据时 MUST 显示正常空态，MUST NOT 隐藏入口或显示空白页。零频道时，拥有
`board.write` 或 `board.manage` 的调用者 MUST 能创建第一个频道并随即创建任务（创建者成为
频道 owner，沿用既有 `POST /v1/board/channels` 与权限规则）；只有查看权限的调用者 MUST
看到只读说明与申请路径，MUST NOT 看到创建按钮。权限门仍以 `board.read`/`board.write`/
`board.manage` 与频道关系为准；默认开启 MUST NOT 放宽任何读写授权。

#### Scenario: 新租户的写者从零创建任务

- **WHEN** 看板开启、租户还没有任何频道，调用者持有 `board.write`
- **THEN** 队列空态提供「创建频道」
- **AND** 创建频道后直接打开新建任务面，在该频道创建任务成功并进入任务页

#### Scenario: 只读者不出现创建入口

- **WHEN** 同一空看板由只有 `board.read` 的调用者打开
- **THEN** 空态显示「你还没有可访问的频道」与申请说明，没有「创建频道」
- **AND** 页面不是空白，也没有编辑动作

#### Scenario: 无权限仍是权限面

- **WHEN** 调用者没有 `board.read`（或只有旧 `task.read`）
- **THEN** 页面显示权限不足或迁移面，入口按权限键隐藏，MUST NOT 显示空队列或空白

### Requirement: 任务面文案必须由 locale 驱动

任务面的所有可见文案 MUST 来自 `web/locales/{en,zh-CN}.json` 的 `board.*`
命名空间：状态、筛选、租约/期限、空态、错误、确认、频道、新建任务、监视器、
定时任务、权限提示与动作反馈。`web/src/data/board.ts` 与 board 屏幕 MUST NOT
把中文字面量直接作为渲染文案；注释、用户/服务器数据（任务标题、人名、频道名、
服务端错误原文）不属于界面文案。

两种 locale 的 `board.*` 键集合 MUST 一致。缺失键 MUST 由运行时显示为
`<locale>.<key>`（nsh 的缺键行为），MUST NOT 回退到写死中文；测试 MUST 断言
缺键可见。切换 locale 后已挂载的 board MUST 原地更新，MUST NOT 需要重载。

#### Scenario: 英文 locale 的主路径没有中文

- **WHEN** 设备 locale 为 `en`，用户打开任务面队列、任务页、新建任务、同步或自动化
- **THEN** 渲染文本中的界面文案为英文
- **AND** 除 fixture/用户数据外没有中文字符
- **AND** 队列、状态、空态、错误、确认、频道与筛选文案都来自 `board.*`

#### Scenario: 中文 locale 保持既有文案

- **WHEN** 设备 locale 为 `zh-CN`，用户打开同一组页面
- **THEN** 界面显示既有的中文文案（任务队列、新建任务、全部频道、打开、已认领、
  前置依赖等）
- **AND** 不显示英文占位文案

#### Scenario: 缺键可见而不是中文兜底

- **WHEN** 代码读取一个两种 locale 都不存在的 `board.*` 键
- **THEN** 运行时返回 `<locale>.<key>`（例如 `en.board.missing.key`）
- **AND** 返回值不是空串，也不是任何写死的中文

### Requirement: 任务面控件按角色使用 kit 尺寸令牌

任务面控件 MUST 按角色映射到组件库尺寸令牌，MUST NOT 为单个页面新增一次性高度
数字：标准动作、表单字段、对话框与空态动作使用 `field`（34px）；视图与状态 tab
使用 38px 的 `rowHeight.line` tab 线；dense 行内/图标动作使用 `default`（28px）；
手机 MUST 经 `touchStyle()`/`touchHeightProp()` 清过 44px 触控下限。本要求只收敛
尺寸与令牌，不改变 #197 负责的视觉结构（状态 tab IA、403 页头、Sheet 尺寸、状态色、
同步开关、错误文案、行高/纸面宽度）。

#### Scenario: 1440 的角色高度

- **WHEN** 1440 视口打开任务面
- **THEN** 标准按钮与字段高度为 34px
- **AND** 视图/状态 tab 高度为 38px
- **AND** dense 图标动作为 28px

#### Scenario: 390 的触控下限

- **WHEN** 390 视口打开任务面、新建任务或筛选
- **THEN** 同一组按钮、tab、字段与 sheet 动作的实测高度 ≥44px

#### Scenario: 尺寸不改变行为

- **WHEN** 仅应用尺寸/令牌收敛
- **THEN** 频道切换、断线重连、新建任务、筛选、监视器/定时任务与五态行为不变
- **AND** 既有 test ID 与路由深链不变

### Requirement: 频道所有者按有效继承集合解析

频道所有者管理视图与 last-owner 保护 MUST 解析与授权器相同的有效 owner 集合：
`resource_type=board_channel` 的 owner 关系 MUST 按“精确路径优先，其次最近祖先”继承到
子树，且同一主体在更具体路径上的任何关系（viewer/editor/owner）MUST 截断其祖先关系。
有效 owner 主体 MUST 包含 `account`、`group` 与 `team_bot`；群组/Team Bot 行 MUST 以
只读的系统/共享授权呈现，MUST NOT 通过账号增删接口移除。管理视图 MUST 保持租户隔离：
一个租户的祖先/群组 owner MUST NOT 出现在另一租户的频道中，即使两者使用相同路径。

#### Scenario: 子频道显示继承 owner

- **WHEN** 账号 A 是 `frontdesk` 的 owner，子频道 `frontdesk/night` 没有直接关系
- **THEN** `frontdesk/night` 的管理视图列出 A，并标记 `inheritedFrom: "frontdesk"`
- **AND** `frontdesk` 自身的 owner 行没有 `inheritedFrom`

#### Scenario: 群组拥有的 superagent 频道

- **WHEN** `superagent` 频道的 owner 关系授予 `tenant-admin` 与 `bot-operator` 群组
- **THEN** 管理视图列出两行 `subjectType: "group"`，显示群组名且 `canRemove: false`
- **AND** 群组成员仍可读写该频道；在群组 owner 存在时移除最后一个直接账号 owner MUST
  成功，而不是返回 `last_owner`

#### Scenario: 最近祖先与显式收窄

- **WHEN** A 拥有 `frontdesk`，B 拥有 `frontdesk/night`，`frontdesk/night/audit` 没有
  直接关系
- **THEN** `audit` 的视图列出 A（`inheritedFrom: "frontdesk"`）与 B
  （`inheritedFrom: "frontdesk/night"`）
- **AND** 若 A 在 `frontdesk/night` 显式获得 `viewer`，`audit` 的视图不再把 A 列为
  owner，B 的继承保持不变

#### Scenario: 跨租户隔离

- **WHEN** tenant A 与 tenant B 各自拥有同名 `frontdesk/night`，且各自有同名群组 owner
- **THEN** tenant A 的管理视图只显示 tenant A 的 owner 与其祖先来源
- **AND** 任一租户的 owner 都不会出现在另一租户的 `owners` 中

### Requirement: 有效 owner 只计当前可授权主体

有效 owner MUST 以当前可授权主体为准：已停用账号 MUST NOT 计入有效 owner 集合、
MUST NOT 出现在管理视图中，也 MUST NOT 让子频道越过 last-owner 保护；其直接关系
MAY 被清理删除。群组 owner MUST 仅在该群组至少有一个未停用成员时有效；Team Bot owner
MUST 仅在其 roster 非空时有效；空群组/仅停用成员群组/空 roster MUST NOT 出现在有效
视图，也 MUST NOT 让 last-owner 保护放行。

#### Scenario: 空群组不保留保护

- **WHEN** 频道只有直接 owner A 与一个没有任何成员的群组 owner
- **THEN** 管理视图只列出 A
- **AND** 移除 A MUST 返回 400 `last_owner`；给群组加入成员后，移除 A MUST 成功

#### Scenario: 已停用账号不是有效 owner

- **WHEN** 频道唯一直接 owner 的账号被停用
- **THEN** 该行 MUST NOT 出现在有效 owner 视图，移除其他最后有效 owner MUST 返回
  400 `last_owner`
- **AND** 该已停用账号的直接关系 MAY 被清理删除，重新启用后重新成为有效 owner

### Requirement: Owner 管理行携带继承来源与可移除性

管理 API 的每个 owner 行 MUST 携带 `subjectType` 与 `subjectId`（账号行另带
`accountId`），继承行 MUST 标记 `inheritedFrom=<path>`；直接关系 MUST NOT 携带该字段。
`canRemove` MUST 表示该行是否可由本接口移除：只有直接账号关系、且移除后仍有有效 owner
时为 true；继承行、群组/Team Bot 行 MUST 为 false。移除 MUST 以“移除后的有效 owner
集合”判定，而不是当前行数：同一账号的直接关系即使与继承关系重复，删除直接关系仍 MUST
成功；移除最后一个直接 owner 而仍有继承或群组 owner 时 MUST 成功；移除后有效 owner 为
空时 MUST 返回 400 `last_owner` 且不改变任何关系。

#### Scenario: 移除最后一个直接 owner 但保留继承 owner

- **WHEN** `frontdesk/night` 有继承 owner A 与直接 owner B，管理员移除 B
- **THEN** 移除成功，视图仍列出 A 且标记 `inheritedFrom: "frontdesk"`
- **AND** B 不能通过移除 `frontdesk/night` 的继承行来删除 A；A 的关系只在
  `frontdesk` 上移除

#### Scenario: 直接与继承重复时删除直接关系

- **WHEN** 账号 A 同时通过 `frontdesk/night` 的直接关系和 `frontdesk` 的继承关系拥有
  `frontdesk/night`
- **THEN** 删除直接关系 MUST 成功，视图保留 A 并标记 `inheritedFrom: "frontdesk"`
- **AND** `canRemove` 对该直接行 MUST 为 true，对继承行 MUST 为 false

#### Scenario: 唯一有效 owner 仍被保护

- **WHEN** 频道只有一个有效 owner（直接或继承，且无群组/Team Bot owner）
- **THEN** 移除该 owner 返回 400 `last_owner`，关系不变

### Requirement: Last-owner 删除在单个存储事务中原子判定

删除与判定 MUST 在同一个存储事务中原子完成：PostgreSQL MUST 对 `(tenant, channel)`
持有事务级 advisory lock，SQLite MUST 使用 `BEGIN IMMEDIATE` 写事务；锁内删除、重读
频道与祖先的关系集合，并通过同一事务重新读取每个 owner 主体的当前启用状态（账号未停用、
群组至少一个未停用成员、Team roster 非空），空则回滚。预读缓存 MUST NOT 用于该判定；
删除前发生的账号停用、群组成员移除或 roster 清空 MUST 让该删除回滚为 400 `last_owner`。
同一频道的并发 owner 删除 MUST 串行化，MUST NOT 出现两个删除都成功而 owner 归零。

#### Scenario: 并发删除两个直接 owner

- **WHEN** 频道只有直接 owner A 与 B，两个请求同时删除 A 和 B
- **THEN** 两个删除 MUST 串行化：恰好一个返回 200，另一个返回 400 `last_owner`
- **AND** 频道最终仍有一位有效 owner，MUST NOT 出现 owner 归零

#### Scenario: 删除期间其他 owner 被停用

- **WHEN** 删除 A 的请求已通过预读，另一个请求在锁内判定前停用唯一其他 owner B
- **THEN** 守卫事务 MUST 读到 B 已停用，删除 MUST 回滚为 400 `last_owner`
- **AND** A 的直接关系 MUST 保留，MUST NOT 出现 owners 为空

#### Scenario: 删除期间最后群组成员被移除

- **WHEN** 移除直接 owner A 的请求已通过预读，另一个请求在锁内判定前移除唯一群组 owner
  的最后一个启用成员
- **THEN** 守卫事务 MUST 读到群组已无启用成员，删除 MUST 回滚为 400 `last_owner`
- **AND** A 的直接关系 MUST 保留

### Requirement: 任务队列与任务线程不提供手动刷新

队列与任务线程 MUST 是实时面：MUST NOT 提供手动「刷新」按钮或其他只为掩盖实时
中断的手动重读控件。队列数据 MUST 继续由 SSE 推送驱动；删除刷新控件 MUST NOT
引入轮询、定时重读或隐藏的列表重取。同步/自动化这类非实时管理面可以保留显式重读，
但不得把该控件带进队列。

既有加载、空、错误、权限不足、成功五态、分页、频道切换、筛选与新建任务流程
MUST 保持可用；初始读取失败仍可提供「重试」，该动作属于错误恢复而不是实时刷新。

#### Scenario: 队列没有刷新按钮

- **WHEN** 用户打开任务队列或任务线程
- **THEN** 页面没有「刷新」按钮（`board-refresh` 不渲染）
- **AND** 队列只随 SSE 推送更新，断开期间不会周期性重取列表

### Requirement: 断线状态与重连入口

当实时流处于断开或降级（`offline`/`reconnecting`）时，客户端 MUST 显示明确的
「实时连接已断开」状态，并 MUST NOT 把断开前加载的行继续呈现为「实时」。该状态
MUST 说明当前显示的是断开前的数据，并提供「重连」动作；重连 MUST 重新打开
`/v1/board/events` 并从最后 cursor 或 `Last-Event-ID` 续读，MUST NOT 清空缓存、
筛选或频道，也 MUST NOT 退化为一次性列表重读。断线状态与重连入口 MUST 在队列、
任务线程以及同步/自动化管理面一致可见；不能只在队列显示。

#### Scenario: 断线显示实时连接状态

- **WHEN** SSE 连接断开或进入退避重试，队列已有数据
- **THEN** 页面显示「实时连接已断开」和「重连」动作
- **AND** 头部实时徽标不再显示「实时」，最后更新文案说明展示的是断开前的数据

#### Scenario: 手动重连从最后游标续读

- **WHEN** 用户在断线状态按下「重连」
- **THEN** 客户端重新打开 SSE，并携带最后 cursor 或 `Last-Event-ID`
- **AND** 连接恢复后按当前频道与筛选补齐缺口，页面回到「实时」

#### Scenario: offline 也可重连

- **WHEN** SSE 因 401/403/404 形态进入 `offline` 且不再自动重试
- **THEN** 页面显示「实时连接已断开」和「重连」
- **AND** 按下「重连」重新打开 SSE，成功后可回到 `live`

#### Scenario: 非实时管理面保留显式重读

- **WHEN** 用户打开同步或自动化管理面
- **THEN** 该面可以保留自己的显式重读按钮
- **AND** 队列/任务线程不显示该按钮
- **AND** 管理面同样显示断线状态与「重连」，不使用队列专属文案

### Requirement: 重连补齐、去重与追赶页合并

传输自行恢复时 MUST 自动重连并追赶；手动「重连」MUST 在 `offline` 或退避重试
等待期间可用。任一路径恢复到 `live` 后，客户端 MUST 按当前查询补齐缺口，且队列
MUST 不出现重复行、不丢失重连期间的可见更新。追赶页 MUST 只作为已有队列的部分
视图：页面响应 MUST NOT 覆盖并发 replay 已插入的可见行，MUST 保留已加载的分页，
并在合并后按当前查询重新过滤；不得用「页面 1 重置」抹掉新任务。服务端
at-least-once 投递 MUST 由 cursor/去重门处理；页面读取得到的旧 cursor MUST NOT
使已推进的 `Last-Event-ID` 回退。cursor 比较 MUST 使用精确的 uint64 十进制顺序，
MUST NOT 因 Number 精度把不同 ref 视为相等；HTTP SSE 读取器与 store MUST 使用同一
比较规则，`Last-Event-ID` 必须跟随最新收到的 uint64 ref。

#### Scenario: 网络恢复自动追上

- **WHEN** 传输在退避后自行恢复，用户没有按「重连」
- **THEN** 客户端自动恢复 `live` 状态并补齐断线期间的可见更新
- **AND** 断线提示消失，不出现重复任务行

#### Scenario: 重连不丢更新也不重复

- **WHEN** 断线期间同一查询下产生了新的可见事件，随后重连成功
- **THEN** 客户端用 cursor 去重并按当前查询核对列表，新任务出现且只出现一行
- **AND** 已加载的筛选、频道和分页状态保持，重连读取不会把 cursor 回退

#### Scenario: 超过一页时 replay 行不被追赶页抹掉

- **WHEN** 当前查询有超过 `PAGE_LIMIT` 行，断线期间新建的任务不在页面 1
- **AND** replay 帧先于追赶页面响应把该任务插入队列
- **THEN** 追赶页合并而非替换队列，replay 插入的新任务仍在可见队列中
- **AND** 已经通过「加载更多」载入的行不因重连回到页面 1 而消失

### Requirement: 任务线程缓存读取失败可重试且不谎报断线

任务线程有缓存根但读取失败时 MUST 在页面内提供「重试」恢复入口，并 MUST NOT 只
显示「正在重试」或指向已移除的刷新按钮。该失败 MUST 被描述为任务读取失败/缓存
内容的展示，MUST NOT 声称实时连接已中断——`api.boardThread()` 失败并不证明 SSE
已断开，SSE 徽标可以继续显示「实时」。

#### Scenario: 任务线程缓存根可重试

- **WHEN** 任务线程已有缓存根，后续读取失败导致 stale
- **THEN** 页面显示「重试读取任务」入口
- **AND** 文案说明是任务读取失败/缓存内容，不声称实时连接已中断
- **AND** 若 SSE 仍在连接，实时徽标继续显示「实时」
- **AND** 重试成功后 stale 提示消失，页面不要求使用已移除的刷新按钮

### Requirement: 租户同步开关

`POST /v1/board/sync/enabled` MUST 要求 tenant-scope `board.manage`。body MUST 严格为
`{"enabled":true|false}`：未知字段、非布尔值或尾随 JSON MUST 返回 400。重复当前值 MUST
返回 200 且不重写租户文档（幂等）。成功写入与幂等成功 MUST 都失效该租户的开关读缓存，
使紧随其后的 status 读立即看到新值。

#### Scenario: 鉴权与严格 body

- **WHEN** 没有 `board.manage` 的调用者调用 `POST /v1/board/sync/enabled`
- **THEN** 返回 403，不写租户文档
- **AND** `board.manage` 调用者提交未知字段、非布尔值或尾随 JSON 时返回 400

#### Scenario: 幂等与缓存失效

- **WHEN** 调用者重复提交当前值
- **THEN** 返回 200，文档 revision 与内容保持不变
- **AND** 即使文档刚被 admin PUT 或另一副本改过，本进程的 status 读也不得继续使用陈旧开关

#### Scenario: 从启动时关闭的状态开启无需重启

- **WHEN** 进程启动时 `board.sync.enabled=false`，管理员随后通过开关开启同步
- **THEN** status 与 entries 读在同一个进程内恢复 200
- **AND** 启动时已装载且凭据/路由就绪的 entry 可由开关恢复 worker；structurally pending 的
  entry 仍按其自身修复/重启语义处理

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
