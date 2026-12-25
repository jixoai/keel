# Spec delta: agent-board (keel-bash-modules)

## ADDED Requirements

### Requirement: 运维 CLI 的 board 读面是只读子集

`keel board` MUST 只注册 `status`、`channels`、`tasks`、`task`、`messages`
五个读动词；写动词、sync、附件与投影管理 MUST NOT 在本切片注册。读面 MUST
透传 board 的既有文档：任务行是 `protocol.ThreadSummary`，包装为
`{"tasks":[...],"cursor":"..."}`；线程是根消息加回复。`--channel` MUST
原样透传：裸路径是精确匹配，尾随 `/` 选择子树，CLI MUST NOT 增删斜杠。

#### Scenario: 精确与子树由调用者决定

- **WHEN** 调用者执行 `keel board tasks --channel acme`
- **THEN** 请求携带 `channel=acme`，不带尾随斜杠
- **AND** `--channel acme/` 原样携带 `channel=acme%2F`

#### Scenario: 文档不经过第二套 schema

- **WHEN** board 返回 `{"tasks":[{"message":{...},"replies":2}],"cursor":"c2"}`
- **THEN** CLI 原样输出该 `ThreadSummary` 数组与 `cursor:"c2"`
- **AND** 消息 ID、频道路径与 cursor 不被重新编码或排序

### Requirement: Board status 只报其路由携带的事实

`keel board status` 的 `syncEnabled`/`syncStatus` MUST 只在
`can.board.manage` 且 `syncConfigured` 时读 `/v1/board/sync/status`，否则为
`null` 与 `not_authorized`（未配置时为 `not_configured`）。status MUST NOT
报告 board head 或频道总数，频道列表以 `keel board channels` 为权威。

#### Scenario: 只读调用者不触达 sync 路由

- **WHEN** `can.board.manage` 为 false
- **THEN** `syncEnabled` 为 `null`、`syncStatus` 为 `not_authorized`
- **AND** 不请求 `/v1/board/sync/status`

#### Scenario: 未配置同步是配置态

- **WHEN** discovery 报告 `syncConfigured:false`
- **THEN** `syncStatus` 为 `not_configured`，且不请求 sync 路由

### Requirement: Board 禁用与拒绝语义在 keel 读面保持原样

board 模块禁用时，每个 board 读动词 MUST 收到 board 的 `404 board_disabled`
并以退出码 1 结束，MUST NOT 呈现为空页。`keel board task` MUST NOT 把拒绝改写为
403：未知 ID 或不可读频道 MUST 是 board 的 `404 message_not_found`；可读祖先
MUST NOT 让未知线程 ID 变成 200。`keel board messages` 是频道列表路由：可读祖先
下的未知子频道 MUST 是 `200` 且 `messages:[]`；没有可读祖先 MUST 是 board 的
`404 not_found`；`403 forbidden` MUST 只在 key 缺失但持有 relation 时出现。
keel 读面 MUST NOT 预检 key 来替换 board 自己的回答。

#### Scenario: 禁用的 board 不是空 board

- **WHEN** 部署停用 board 且调用任一 board 读命令
- **THEN** 命令以 `board_disabled` 退出 1
- **AND** stdout 不包含伪装的空列表

#### Scenario: 线程拒绝不泄露关系

- **WHEN** `keel board task` 指向未知 ID 或不可读频道
- **THEN** 命令以 `message_not_found` 退出 1，且不是 403

#### Scenario: 消息列表区分未知与越权

- **WHEN** 目标频道是可读祖先下的未知子频道
- **THEN** 返回 200 与 `messages:[]`
- **AND** 无可读祖先时保留 `404 not_found`
- **AND** `403 forbidden` 只在持有 relation 但缺 key 时出现
