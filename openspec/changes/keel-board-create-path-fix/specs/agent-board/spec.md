# Spec delta: agent-board (keel-board-create-path-fix, #747)

## MODIFIED Requirements

### Requirement: 频道、线程与消息契约

系统 MUST 使用路径式频道（小写字母、数字、`_`、`-`，段间 `/`，总长 ≤2048），频道路径
MUST NOT 改变。线程 MUST 只有一层：回复的 `re` MUST 指向根消息；回复 MAY 额外记录
`reply_to` 指向被直接回复的消息。消息文本 MUST 支持 markdown 风格纯文本，长度 ≤10,000
字符；消息 ID、任务 ID 与 cursor MUST 是不透明字符串，客户端 MUST NOT 解析、计数或按它
排序。频道首次发帖 MAY 自动创建频道；显式创建 MUST 幂等并返回 `created`。
fresh 安装的客户端 MUST 能完成「创建首个频道 → 在该频道创建任务」的完整路径，
无频道时 MUST 给出可执行的下一步（创建频道入口）而不是静默禁用。

#### Scenario: 首次发帖创建频道

- **WHEN** 调用者在尚不存在的 `work` 频道发帖
- **THEN** 频道被创建，消息成为线程根，后续 `GET /channels` 能看到它

#### Scenario: 回复进入同一线程

- **WHEN** 调用者对根消息 `re=812` 回复
- **THEN** 新消息的 `re` 为 `812`、`thread_id` 为 `812`，读取根线程时按序包含该回复

#### Scenario: 频道路径不可变

- **WHEN** 任何请求试图修改既有频道的路径
- **THEN** 请求被拒绝，不产生事件，原路径与消息关联保持不变

#### Scenario: fresh 安装经频道 bootstrap 创建首个任务

- **WHEN** fresh 安装的本地管理员（0 个频道、0 个任务）打开 `/board` 并新建任务
- **THEN** 新建入口 MUST 进入「创建首个频道」流程（无频道时不得只给禁用的提交按钮）
- **AND** `POST /v1/board/channels` 成功后创建者成为该频道 owner，下一步新建任务提交
  `POST /v1/board/tasks` 返回 201
- **AND** 频道建立后队列 MUST 离开「还没有任务频道」空态，无需刷新

#### Scenario: 新任务表单在真实浏览器中键入不丢输入

- **WHEN** 用户在新建任务 sheet 的说明字段逐键输入文本
- **THEN** sheet MUST 保持打开、焦点留在字段内、已输入文本完整保留
- **AND** 提交按钮禁用时 MUST 显示原因（无频道 / 未选频道 / 缺说明；label 非法用
  字段级错误显示一次，不得在别处重复同一句），补齐输入后原因消失并可提交

### Requirement: Claim 是租约且必须被 epoch 围栏

系统 MUST 把 claim 实现为租约：默认 900 秒，允许 30–3600 秒，服务端 MUST 给出请求值与
tenant cap 的较小者。每次成功 claim MUST 使任务的 `epoch` 加一，并 MUST 只存储 claim
token 的 SHA-256；token 原文 MUST 只在 claim 响应中出现一次，MUST NOT 出现在任何读接口、
SSE、列表、审计或日志中。所有 claim 写操作（renew/release/complete/fail/block）
MUST 同时携带匹配的 `epoch` 与 `token`；不匹配、claim 已结束或租约已过期 MUST 返回 409
`claim_lost` 且不改变状态。并发 claim 同一任务 MUST 只有一个成功，其余 MUST 返回 409
`task_claimed`。租约过期后任务 MUST 可被重新 claim，旧 claim 的写 MUST 失败。
客户端的 claim token 生成器 MUST 产出服务端校验器接受的线路形态：32 字节的
unpadded base64url（恰好 43 个字符），不得以逐字节取模或其它长度/字母表产出。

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

#### Scenario: 客户端 token 生成器与校验器同形

- **WHEN** 客户端生成 claim token（`newClaimToken`）并用于 claim 或 claim-on-create
- **THEN** 该 token MUST 匹配 `^[A-Za-z0-9_-]{43}$`，解码后恰为 32 字节
- **AND** 真实 `keel serve` 对 claim-on-create 返回 201（`task.state=claimed`），
  不得因 token 长度返回 400 `invalid_request`

#### Scenario: 只读调用者看到有效状态

- **WHEN** 只有频道 viewer 权限的调用者列出一个租约已过期的 claimed 任务
- **THEN** 该任务按 `ready` 返回并标注租约已过期，调用者不需要 `board.write` 即可看到正确状态
