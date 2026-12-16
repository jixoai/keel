# harness-core delta (keel-notify-devices)

## ADDED Requirements

### Requirement: 设备订阅表是持久事实

系统 MUST 在租户 schema 中持久化 Web Push 设备订阅，至少包含 tenant_id、account_id、
device_id、platform、endpoint、p256dh、auth、user_agent、created_at、last_seen_at、
disabled_at。PostgreSQL 与 SQLite（tenant schema v28）MUST 同语义，所有读写 MUST 带
tenant_id 谓词。

`(tenant_id, device_id)` MUST 是主键，`(tenant_id, endpoint)` MUST 唯一。同一 device
重复订阅 MUST 更新而非新增；同一 endpoint 换 device/账号 MUST 重绑到最新订阅者。

#### Scenario: 首次订阅与重复订阅

- **WHEN** 已认证账号提交 deviceId、platform、endpoint 与合法的 p256dh/auth
- **THEN** 系统创建一行活跃订阅并返回设备视图
- **AND** 同一账号用同一 deviceId 再次提交只更新该行，不产生第二行

#### Scenario: 同一 endpoint 换设备

- **WHEN** 同一租户内一个已存在的 endpoint 以新的 deviceId 重新订阅
- **THEN** 原行被重绑到新 deviceId，endpoint 仍只有一行

### Requirement: 设备订阅生命周期

重新订阅 MUST 清除 disabled_at/disabled_reason 并推进 last_seen_at，created_at MUST
保留首次订阅时间。disabled_at 为空表示活跃，非空表示停用。endpoint、p256dh、auth
是能力材料，任何 HTTP 响应 MUST NOT 回显完整 endpoint 或两个密钥；管理面只 MAY
返回 endpoint 的 host。

#### Scenario: 停用后重新订阅

- **WHEN** 一台已停用的设备重新提交有效订阅
- **THEN** 该行恢复活跃，disabled_at/disabled_reason 清空，created_at 不变

#### Scenario: 响应不回显能力材料

- **WHEN** 客户端读取设备列表或订阅结果
- **THEN** 响应不含 endpoint 路径、p256dh 或 auth

### Requirement: 在线状态由 hub 连接登记提供

hub MUST 在 SSE 会话流打开时按 `(tenant, account, device, session)` 登记并引用计数，
流关闭时注销；同一设备多条连接 MUST 在最后一条关闭后才离线。客户端 MUST 通过
`X-Keel-Device-ID` 头或 `deviceId` 查询参数声明设备；没有设备标识的连接 MUST NOT
被归因为任何订阅设备在线。

管理读面的 online MUST 表示该设备在任一存活会话上有连接；投递免推 MUST 使用通知
所属会话的在线状态。last_seen_at MUST 在订阅与连接登记时更新，连接触发写 MUST 按
设备节流（5 分钟内至多一次）。

#### Scenario: 两设备一在线一离线

- **GIVEN** 同一账号的两台设备都订阅了推送，设备 A 打开了通知所属会话的 SSE 流
- **WHEN** 该会话的一条通知在窗口后触发回退投递
- **THEN** A 记为 skipped_online 且不产生 HTTP 推送
- **AND** B 收到恰好一次 Web Push，记为 sent

#### Scenario: 连接关闭

- **WHEN** 设备的最后一条 SSE 流关闭
- **THEN** 该设备在管理读面变为 offline，后续投递不再把它当作在线

### Requirement: 只有会话内在线才免推

设备在线但打开的是另一条会话时，系统 MUST NOT 据此跳过本会话的推送；该设备 MUST
仍收到一次推送。

#### Scenario: 在线但打开的是另一条会话

- **WHEN** 设备 A 只打开了 session 2，而通知属于 session 1
- **THEN** 对 session 1 的投递不把 A 视为在线，A 仍收到一次推送

### Requirement: 回退投递只 ClaimPush 一次

通知级三态真值表 MUST 保持不变：在线且声明 ack 能力者在窗口内 ack → 不推；在线未
ack → 窗口后一次回退尝试；没有在线 ack 能力者 → 窗口后一次回退尝试。一次通知的整个
回退尝试 MUST 由一次 ClaimPush 保护；并发 sweeper 与进程重启 MUST NOT 产生第二次
尝试。

#### Scenario: 离线补推一次

- **GIVEN** 账号有一台离线设备
- **WHEN** 通知超过窗口且未被 ack
- **THEN** 该设备收到恰好一次 Web Push，记录为 sent
- **AND** 后续 sweep 或进程重启 MUST NOT 再次推送

#### Scenario: kill -9 不重推

- **GIVEN** 一次回退尝试已经 ClaimPush，但进程在写入结果前被 kill -9
- **WHEN** 后继进程恢复并 sweep
- **THEN** 它 MUST NOT 调用 pusher，MUST 记录 push_result_unknown 降级

### Requirement: webpush 只投给会话内离线设备

webpush 回退尝试 MUST 以通知所属会话的发起账号为收件账号（
`created_by_account_id`，为零时回退到所属 Bot 的 `account_id`）；无法解析账号时
MUST 记录 webpush_account_unresolved 降级，不得向任意租户设备群发。尝试 MUST 只面向
该账号的活跃设备：会话内离线的设备各发恰好一次；会话内在线的设备跳过 HTTP 并记
skipped_online。全部活跃目标都在线时 push 记录状态 MUST 为 skipped，不得伪造 sent；
至少一个设备 sent 时状态为 sent；没有任何设备被发送时 MUST 为 degraded 并写明 gap。
未在截止时间前触达的设备 MUST 记为 not_attempted，不得静默丢弃。

#### Scenario: 在线免推

- **GIVEN** 账号只有一台活跃设备，且它打开了通知所属会话的 SSE 流
- **WHEN** 通知超过窗口且未被 ack
- **THEN** 回退尝试被 claim，但不产生任何 Web Push HTTP 请求
- **AND** 投递摘要状态为 skipped，该设备结果为 skipped_online

#### Scenario: 人类会话投给人的设备

- **GIVEN** 会话由人类账号 A 发起，所属 Bot 的账号是 B；A 有活跃设备，B 没有
- **WHEN** 该会话的通知触发回退投递
- **THEN** 系统选择 A 的设备，不因会话 owner 是 B 而把推送发到 B 的账号

#### Scenario: 无活跃设备

- **WHEN** 收件账号没有任何活跃设备
- **THEN** push 记录为 degraded，gap 为 webpush_no_devices

### Requirement: 每设备结果与崩溃语义

每设备结果（sent/skipped_online/gone/unauthorized/rate_limited/too_large/failed/
not_attempted）MUST 写入 durable push 记录与 notification.push_sent 事件。进程在
claim 之后、结果落库之前被 kill -9 时，后继进程 MUST 记录 push_result_unknown 且
MUST NOT 重推；系统 MUST NOT 声称 exactly-once。

#### Scenario: 部分在线部分离线

- **WHEN** 两台活跃设备中一台在线、一台离线
- **THEN** push 记录的 targets 同时包含 sent 与 skipped_online

#### Scenario: claim 后崩溃

- **WHEN** 后继进程读到已 claim 但未写 push 的通知
- **THEN** 它记录 push_result_unknown，不调用 pusher

### Requirement: 404/410 自动停用设备

Web Push 服务返回 404 或 410 时，系统 MUST 把该设备标记为停用
（disabled_at=now、disabled_reason=push_gone），后续投递 MUST NOT 再选择它。停用
MUST 幂等；管理读面 MUST 显示 disabledAt/disabledReason；重新订阅 MUST 恢复活跃。
401/403 MUST NOT 自动停用，但 MUST 记录到该设备的结果。

#### Scenario: 410 自动停用

- **WHEN** 推送服务对某设备返回 410
- **THEN** 该设备行被停用，结果为 gone
- **AND** 下一次通知不再向该设备发送，管理面显示停用时间与原因

### Requirement: VAPID 配置边界

VAPID 公钥、私钥与 subject MUST 只来自服务端配置，三件套 MUST all-or-none：缺失时
Web Push 通道 MUST 返回 503 或记录 webpush_unconfigured；部分或非法配置 MUST 使启动
失败。私钥 MUST NOT 写入数据库、设置文档、日志、指标或任何 API 响应；公钥端点 MAY
返回公钥与 subject。

#### Scenario: 未配置 VAPID

- **WHEN** 部署没有配置 VAPID 三件套
- **THEN** GET /v1/notifications/vapid 返回 503 push_unconfigured
- **AND** 到期通知的回退尝试记录 webpush_unconfigured 降级

#### Scenario: 部分配置

- **WHEN** 只配置了公钥或只配置了私钥
- **THEN** 启动失败并指出缺失的配置项，不回显私钥值

### Requirement: 端点与订阅密钥校验

订阅与每次投递 MUST 校验 endpoint：只允许 https（端口 MUST 为空或 443）、无 userinfo、
无 fragment，且解析地址 MUST 是公网单播；私网、回环、链路本地、保留段 MUST 被拒。投递
MUST 不跟随重定向，并 MUST 在拨号时按实际解析地址再次校验。p256dh MUST 是 65 字节未压缩
P-256 点且在曲线上；auth MUST 是 16–64 字节；不符合 MUST 在订阅时返回 400。

#### Scenario: 拒绝私网 endpoint

- **WHEN** 订阅请求的 endpoint 指向回环、私网或链路本地地址
- **THEN** 系统返回 400，且不写入订阅行，响应与日志不含完整 endpoint

#### Scenario: 拒绝非法密钥

- **WHEN** p256dh 不是 65 字节未压缩点或不在 P-256 曲线上，或 auth 长度越界
- **THEN** 系统返回 400，且不写入订阅行

### Requirement: 设备管理读面分页

系统 MUST 提供 GET /v1/notifications/devices：按 created_at DESC、device_id DESC
的 keyset 分页（limit 1–100，默认 20，cursor 不透明），返回设备 id、所属账号、平台、
标签、endpoint host、UA、createdAt、lastSeenAt、online、disabledAt/disabledReason。
排序键 MUST 是不可变的 created_at，不得用会被连接登记更新的 last_seen_at，以免翻页时
设备在页间漂移。默认 MUST 只返回调用者自己的账号；默认 MUST 包含停用设备，activeOnly
MAY 隐藏它们。

#### Scenario: 分页无重复无遗漏

- **WHEN** 同一账号有超过一页的活跃与停用设备，调用者用 limit + cursor 翻页
- **THEN** 两页合并后每台设备恰好出现一次，最后一页的 nextCursor 为空

### Requirement: 设备管理权限与停用

跨账号读 MUST 需要 account.read 或超级管理员，否则 MUST 返回 403。单设备停用 MUST
走 POST /v1/notifications/devices/{deviceId}/disable：账号内需要 notification.write，
跨账号另需 account.manage 或超级管理员；不存在或不可见 MUST 返回 404，越权 MUST 返回
403；重复停用 MUST 幂等；系统 MUST NOT 提供硬删除。

#### Scenario: 权限边界

- **WHEN** 只有 notification.read 的调用者请求另一账号的设备列表
- **THEN** 系统返回 403，不返回该账号的任何设备
- **AND** 同一调用者请求自己的设备列表成功

#### Scenario: 停用自己的设备

- **WHEN** 调用者对自己账号的设备调用停用
- **THEN** 返回 200 且设备 disabledAt 非空；再次调用仍返回 200

### Requirement: 通知投递摘要

GET /v1/notifications MUST 保持既有 session 可见性过滤，并在每个通知上增加投递摘要
（status/channel/gap/attemptedAt/counts/targets）；摘要 MUST NOT 泄露 endpoint 或订阅
密钥。

#### Scenario: 列表带投递摘要

- **WHEN** 调用者读取一条已经过 window 的通知
- **THEN** 该通知带 delivery 摘要，能区分 sent、skipped、degraded、consumed 与 pending
- **AND** 摘要中不出现 endpoint、p256dh 或 auth
