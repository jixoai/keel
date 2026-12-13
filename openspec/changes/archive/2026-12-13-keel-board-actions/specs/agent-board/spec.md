# agent-board delta (keel-board-actions)

## ADDED Requirements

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

当租户未开启 `board.sync.enabled` 时，全部 `/v1/board/sync/*` 路由 MUST 返回 404
`sync_disabled`。客户端 MUST 把该 code 呈现为「同步未启用」配置态并说明开关名与影响范围，
MUST NOT 呈现「任务不存在」或进入无意义的重试循环；其他 4xx/5xx MUST 继续走原有错误/重试面。

#### Scenario: 未开启同步

- **WHEN** 租户文档没有开启 `board.sync.enabled`，用户打开「同步」
- **THEN** 页面显示「同步未启用」、`board.sync.enabled` 与「任务/频道/自动化不受影响」
- **AND** 页面没有「重试」按钮，也没有把请求失败描述成任务不存在

#### Scenario: 开启后同一路由可用

- **WHEN** 管理员把 `board.sync.enabled` 设为 true 后重新打开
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
