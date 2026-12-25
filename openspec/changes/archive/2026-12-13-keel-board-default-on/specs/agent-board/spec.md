# agent-board delta (keel-board-default-on)

## ADDED Requirements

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
