# agent-board Specification

## MODIFIED Requirements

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

## ADDED Requirements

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
