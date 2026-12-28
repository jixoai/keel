# harness-core Specification

## Purpose
Keel 的内核/Harness 边界与共享运行时契约：内核只把一次 run 跑成可重放账本，Harness 通过注入提供能力；Group 是放置与协作单元、会话归属是 lease、并发槽位与配额分层；通知/审批是持久事实且 webhook 投递真实可验，触发器去重/漏跑补偿/并发归属明确；单进程多租户与多用户装配隔离并存，内存预算按统一协议测量。

## Requirements

### Requirement: 内核与 Harness 的边界

内核 MUST 只做「把一个会话的一次 run 跑成可重放账本」；**AgentLoop 包** MUST NOT
感知插件运行时、用户、租户、Group、文件系统。`kernel` layer 插件由内核宿主在装配期
装载，loop 只看到注入能力。Harness MUST 通过注入（工具清单、system sections、
message-parts、invoke 回调）向内核提供一切能力。内核包 MUST NOT import 任何产品层包，
该约束 MUST 由架构测试钉住（沿用 `internal/architecture` 的 `go list -deps` 断言模式）。
内核的读 seam MUST 提供有界（分页/单行/索引事实）读方法供上层使用，不得要求调用方
先把整份会话日志读入内存。

#### Scenario: 内核包 import 产品层即失败
- **WHEN** `internal/loop` 或 `internal/kernel` 直接 import placement/task/fs 包
- **THEN** `go test ./internal/architecture/...` 失败并指出违规 import

#### Scenario: 内核不知道用户
- **WHEN** Harness 为两个不同用户的会话各起一个 run
- **THEN** 内核侧看到的只有会话 id 与注入物，任何事件、日志、span 标签中都不出现用户或租户标识

### Requirement: Group 是放置与协作单元

Group MUST 同时是**项目组**与**资源/放置容器**：每个 Group MUST 由一个 Harness worker
进程承载（本 change 内一组一 worker；一组多 worker 留到后续 change）。一个 Group MAY
承载多个用户的会话；同一个用户的不同会话 MAY 加入不同的 Group。Group MUST 拥有独立的
并发槽位（`max_concurrent_runs`）、内存上限、插件装配集与健康状态。

#### Scenario: 一个用户跨组工作
- **GIVEN** 用户 A 的会话 S1 加入项目组 P，会话 S2 留在组 Q
- **WHEN** S1 在 P 中消耗并发槽位执行任务
- **THEN** S2 在 Q 中的并发额度不受影响；A 的用户级配额在 DB 侧跨组聚合

#### Scenario: 组是进程边界
- **WHEN** 承载组 G 的 worker 进程因内存超限被杀
- **THEN** 组 G 内的会话被标记为可接管，其它组的进程与连接不受影响

### Requirement: 会话归属是 lease，不是静态绑定

`session → group` MUST 记录为带 `epoch` 与 `lease_until` 的 placement 事实。任何 Harness
进程 MUST 能接管任何会话（内核的无状态契约不变）。迁移 MUST 走「旧组排水 → 新组从账本
重建」，不得复制进程内状态。

#### Scenario: 排水迁移后 seq 连续
- **WHEN** 组 G1 排水，会话被 G2 接管
- **THEN** 客户端按 `Last-Event-ID` 续传，事件 seq 连续，不丢事件、不重复最终回答

#### Scenario: 双组争抢同一会话
- **WHEN** G1 与 G2 同时尝试持有同一会话的 lease
- **THEN** 只有 epoch 更高者写入成功，落败方按 409 放弃，不产生第二次并发 run

### Requirement: 组并发槽位与用户配额

每个 Group MUST 用 `max_concurrent_runs` 限制同时在跑的 run。槽位满时 MUST 明确排队或
拒绝（429 + `retry_after`），不得静默丢弃。用户配额（并发 run、tokens、存储字节）MUST 在
DB 侧聚合，跨组一致；分组不得成为超卖配额的通道。

#### Scenario: 组满时的可解释失败
- **WHEN** 组内已有 `max_concurrent_runs` 个 run 在跑，第 N+1 个请求到达
- **THEN** 请求返回 429 并带 `retry_after`，或进入队列并返回排位；客户端 UI 可展示原因

#### Scenario: 跨组配额不超卖
- **GIVEN** 用户 A 的并发配额为 15，A 的会话分布在组 P 与 Q
- **WHEN** A 在两个组中合计已启动 15 个 run
- **THEN** 第 16 个 run 被拒绝或排队，不因分组而越过配额

### Requirement: 责任分层

插件 MUST 只向上声明「我做什么」（工具、hook、触发器、能力），MUST NOT 依赖或查询同层
插件的运行时保证（例如 skills 的 patch 不得询问文件系统是否有写保护，bash 不得询问
layerfs 是否强一致）。需要组合语义时 MUST 由 Harness 在装配期决定并注入。

#### Scenario: 插件不检查同层
- **WHEN** 装配 skills 与 file 两个插件
- **THEN** skills 只调用 file-plugin 的公开工具契约，不读取 file-plugin 的内部状态或保证声明

#### Scenario: 装配期决定组合
- **WHEN** Harness 需要「写入前校验任务归属」
- **THEN** 该校验由 Harness 的装配层完成，而不是让 file-plugin 去认识 task-plugin

### Requirement: 通知与审批是持久事实

通知的「已消费」MUST 是持久事件（ack）；审批的 open/answer/timeout MUST 是 durable 状态，
不得用进程内定时器推断。推送 MUST 按三态真值表：①在线且声明 ack 能力者在窗口内 ack → 不推，
ack 落账；②在线且声明 ack 能力者窗口内未 ack → 窗口后推一次，之后仍可 ack；③没有任何具备
ack 能力的在线消费者 → 窗口后推一次。**原生 target MUST 使用系统通知；web target 在无
service worker 能力时 MUST 显式降级为页内通知并登记缺口**，不得假装已推送。
URL 形态的消费 MUST 单次有效且不可猜。

#### Scenario: 在线客户端即时消费
- **GIVEN** 一个持有 live 连接且声明 ack 能力的客户端已收到通知
- **WHEN** 客户端在窗口内 ack
- **THEN** 不触发系统原生推送；ack 落为持久事件

#### Scenario: 在线但未 ack
- **GIVEN** 一个持有 live 连接且声明 ack 能力的客户端已收到通知
- **WHEN** 窗口内未 ack
- **THEN** 窗口后推送一次；之后仍可 ack，不重复推送

#### Scenario: 离线时推送一次
- **GIVEN** 没有任何具备 ack 能力的在线消费者
- **WHEN** 通知超过窗口未被 ack
- **THEN** 触发一次原生推送；进程重启后不重复推送

#### Scenario: 审批超时可回放
- **WHEN** 审批在超时后被重新读取
- **THEN** 返回持久化的超时状态（而非重新计时），答案与超时顺序可从账本复现

### Requirement: 单进程多租户模式保留

`pack` 策略下单进程承载多租户 MUST 继续成立；进程切分 MUST 是 Harness 的放置策略，不是内核
契约，也不是密度目标的必要条件。

#### Scenario: 单进程密度不回归
- **WHEN** 以 `pack` 策略在单进程内跑 1000 个会话
- **THEN** 行为与 v1 一致，且 RSS 满足下一条「内存预算」的要求

### Requirement: 多用户进程与装配隔离

本 change MUST 把 `keel serve` 升级为**多用户进程**：MUST 按凭据解析用户/租户；MUST 在
`/v1/plugins`、triggers、工具面与设置读接口上按租户过滤；插件启用/配置/可见性 MUST 走租户级
`plugin_state`（见 `plugin-system`）；MUST 保证一个租户的装配（插件/技能/MCP/工具）不影响另一个租户。`AGENTS.md` 的「不做每用户进程」MUST 修订为「默认单进程多租户；
`user` 放置是显式 SKU，其资源代价由 cgroup 证据承担」。

#### Scenario: 租户互不可见
- **WHEN** 租户 A 安装了插件并注册了工具
- **THEN** 租户 B 的 `/v1/plugins`、工具清单与设置面都看不到它；B 的调用不能命中 A 的实例

#### Scenario: user 放置是显式 SKU
- **WHEN** 某租户选择 `user` 策略（一人一组）
- **THEN** 其进程边界、内存上限与成本可见，且默认策略仍是 `pack`

### Requirement: 内存预算

后端整体（各 group worker + layerfs + 控制面）MUST 满足 **硬上限 ≤500MB、目标 ≤300MB**。
判据：>500 失败；300–500 通过但记「未达目标」；≤300 达标。
前端（NSH 客户端）可分离部署，其 surface VM MUST 有配额（默认单 surface 32–64MB）且关闭即卸；
MUST NOT 以"前端可分离"为由取消前端配额。测量协议见下一条。

#### Scenario: 内存不回归
- **WHEN** 以 `pack` 跑 1000 会话 + M 并发 run，并打开与关闭重型插件面板
- **THEN** RSS 峰值 ≤500MB、稳态落在 ≤300MB 目标区间且可解释；面板关闭后内存回落可测

#### Scenario: 单组越界不扩散
- **WHEN** 一个 Group 的资源触顶
- **THEN** 只有该组的会话受影响，其它组的 RSS 与连接不受影响

### Requirement: 内存测量协议

- **RSS**：对所有后端进程（各 group worker、layerfs、控制面）读 `/proc/<pid>/status` 的
  `VmRSS` 定时采样（≤10s）并求和；`VmRSS` 不含 page cache。
- **cgroup peak**：同时单列 `memory.peak`（含 page cache），仅用于与 v1 基线对比。
- **作用域**：预算指**全机后端总和**；MUST 另报每 group 的分解。

v1 基线为 cgroup `memory.peak` **523.8–639.1MB**；RSS 基线 MUST 在本 change 中实测补登，
MUST NOT 用 cgroup peak 与 RSS 直接比较。

#### Scenario: 两种读数都在
- **WHEN** 提交 G4 内存报告
- **THEN** 同时给出 RSS 与 cgroup peak、全机与每 group 分解，并注明采样间隔与进程清单

### Requirement: Webhook 投递真实性

webhook 触发 MUST 用每触发器的 HMAC-SHA256 secret 校验
`v1\n<tenantId>\n<triggerId>\n<timestamp>\n<idempotencyKey>\n<rawBody>`，时间戳 MUST 落在
配置的重放窗口内，签名比较 MUST 为常量时间。未配置 secret 的 webhook 触发 MUST fail-closed；
缺失、错误或过期签名 MUST 被拒绝。任何拒绝 MUST 审计。secret MUST NOT 出现在 API、事件、
日志或插件快照中。

#### Scenario: 错误签名被拒并审计
- **WHEN** 一个 webhook 投递的签名错误或时间戳超出窗口
- **THEN** 请求被拒绝、没有 `user.message`，`GET /v1/triggers` 的审计出现一条 rejected

#### Scenario: 未配置 secret 的 webhook 失败关闭
- **WHEN** 触发器声明为 webhook 但未配置 HMAC secret，且收到带签名的投递
- **THEN** 投递被拒绝并审计，绝不“无签名放行”

### Requirement: 触发器去重与漏跑补偿

同一幂等键 MUST 只提交一条 `user.message`；进程内重复投递返回 `deduped`，跨重启由 kernel
requestId 去重。interval/cron MUST 持久化最后处理的计划窗口；重启后 MUST 按该 last-run 追赶
错过的窗口，且 MUST 同时有数量上限与回看窗口上限；超出部分 MUST 合并跳过并审计，
MUST NOT 形成重启风暴。

#### Scenario: 重启后按 last-run 追赶但有界
- **WHEN** 进程停机跨越 K 个 interval/cron 窗口后重启
- **THEN** 至多补跑配置上限内的最近窗口，其余以 skipped 审计合并；同窗口不会产生第二条
  `user.message`

#### Scenario: 重复投递不产生第二回合
- **WHEN** 同一个已成功的 webhook 幂等键在进程内被再次投递
- **THEN** 返回 `deduped:true`，账本仍只有一条 `user.message`

### Requirement: 触发器并发与归属

每触发器 MUST 有在飞 fire 上限；超限 MUST 显式拒绝（429）或排队，MUST NOT 无界排队或静默
丢弃；拒绝 MUST 审计。一次成功 fire MUST 使目标会话立即可归属：初始任务卡随 fire 创建，
失败可见但不回滚已提交回合。

#### Scenario: 并发超限可解释
- **WHEN** 同一触发器已有 `maxConcurrent` 个 fire 在飞，第 N+1 个到达
- **THEN** 返回 429 + `Retry-After`（或明确的排队语义），并记录 throttled 审计

#### Scenario: 触发会话起步即有卡
- **WHEN** 一次 trigger fire 为没有任务的会话提交了第一条输入
- **THEN** 该会话的初始任务卡已存在，响应携带 `taskCardId`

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

### Requirement: 触发器关闭时在飞游标的有界排水

关闭/停止触发器引擎 MUST 先停止接收新 fire 并停止调度器，再在调用者的 teardown budget
内等待在飞计划 fire 及其 `saveCursor` 完成，之后才取消引擎上下文。预算内完成的 fire 的
计划窗口游标 MUST 落库，重启后 MUST NOT 重放该窗口。调用者没有 deadline 时排水 MUST 仍有
界（默认 5s 上限）。预算耗尽仍在运行的 fire 或游标写 MUST 被抛弃（MUST NOT 无界等待），
其引擎上下文随即取消，并以 `AbandonedJoins` 计数与告警记录丢弃；该路径 MUST NOT 声称
游标已持久化。

#### Scenario: 预算内完成的在飞 fire 游标落库
- **WHEN** 关闭到达时一次计划 fire 已提交、其 `saveCursor` 仍在写 `trigger_state`
- **THEN** 引擎等待该写完成而不提前取消上下文，游标窗口落库，重启不重放该窗口

#### Scenario: 预算耗尽仍在飞的 fire 被抛弃并记录
- **WHEN** 一次在飞 fire 或其游标写到 teardown budget 仍未结束（包括忽略取消的阻塞）
- **THEN** 关闭在预算内返回、`AbandonedJoins` 递增且告警记录丢弃，引擎上下文被取消，
  不无界等待

### Requirement: 数十年长会话的内存与日志总量解耦

后端 MUST 保证一次 run attempt 的常驻内存不随会话事件日志总字节数增长：模型上下文
MUST 只由最新 anchored checkpoint 摘要与其保留尾部（`kept_from_seq..`）构成，
且 MUST 边读边解码（数据库分页游标 → `agentcore.Message` → 请求编码器），
MUST NOT 构造整份 `[]store.Event` 或整份 provider 请求体。无 checkpoint 或
checkpoint 缺失/损坏/未读安全校验失败时 MUST fail closed 回退到按页流式读取
全量日志，同样 MUST NOT 一次性把全量事件或全部 payload 累积进内存。

#### Scenario: 大日志单次 attempt 堆有界
- **GIVEN** 一个会话有 10k+ 事件、数百 MB 的已提交事件日志，且存在一个较早的
  anchored checkpoint
- **WHEN** runner 执行一次 `RunAttempt`
- **THEN** `runtime.ReadMemStats` 测得的 attempt 堆增量只与 checkpoint 尾部 + 单页
  相关，远低于日志总字节数（目标 < 32 MiB 对 ~200 MB 日志）

#### Scenario: checkpoint 损坏时流式回退
- **WHEN** 最新 checkpoint 摘要哈希不符、compaction 事件缺失或 tail 锚点不在
  `user.message`/`assistant.message` 边界
- **THEN** attempt 忽略该 projection，按页流式从 seq 1 重建模型上下文，结果与全量
  日志语义一致，且不产生全量切片

### Requirement: 事实判定使用有界/索引查询而非全量扫描

每次 attempt 前的全量事实判定（未答输入/owedTurn、未读输入、generation 去重基数、
selection、run 快照锚点、待消费 skill pin、最后 seq、自动压缩恢复、checkpoint 锚点
校验）MUST 通过索引 SQL 查询或水位推导得到；MUST NOT 依赖先把整份日志加载到
`[]store.Event` 再线性扫描。既有 durability 语义（unread input、generation 去重、
重试幂等、checkpoint unread-guard）MUST 保持逐字一致。

#### Scenario: 未答输入/消费事实保持
- **WHEN** 最新 assistant 消息为 `stopReason: error|aborted` 或带 toolCall、或存在
  未消费/未撤回 user.message
- **THEN** owedTurn 结论与既有语义一致；未读输入在 checkpoint 的 `kept_from_seq`
  之上时 MUST 继续被呈现给模型

#### Scenario: 重试 generation 幂等
- **WHEN** 同一输入的重试 attempt 推导 generation id
- **THEN** 由有界查询得到的 `u<promptSeq>-a<ordinal>` 与全量扫描推导完全一致，
  kernel 去重不产生第二条答案

### Requirement: 无整包 JSON 物化的请求与响应流式管线

Provider 请求体 MUST 增量编码为管道/分块请求体（DB/上下文 → JSON 编码器 → HTTP
request body），MUST NOT 先把整个请求体 marshal 成 `[]byte`。HTTP 大 JSON 响应
（至少 session events 列表）MUST 逐页/分块写回响应流；SSE 按 keyset 分页流式
保持不变。增量编码器 MUST 与现有整包编码器在相同请求上产生字节一致的输出。

#### Scenario: 大 transcript 请求体流式
- **GIVEN** 一个包含数 MB 工具结果 transcript 的 CompletionRequest
- **WHEN** OpenAI/Anthropic 驱动构造并发送请求
- **THEN** 请求体由流式管道产生，进程峰值堆不按请求体总字节线性增长，且请求体
  字节与 `encodeOpenAIRequest`/`encodeAnthropicRequest` 输出一致

#### Scenario: 事件列表响应流式写回
- **WHEN** `GET /v1/sessions/{id}/events` 返回大量事件
- **THEN** 响应由逐页编码器流式写出，不构建整份 `[]store.Event` 或整包 JSON

### Requirement: 流式输出的可恢复增量持久化

模型流式输出（文本、思考、工具输出）MUST 以有界分片/增量持久化草案行（或
等价有界 spool）方式落库，最终闭合时仍只提交一次完整的 `assistant.message`。
草案行 MUST NOT 进入模型上下文、transcript、checkpoint 或 SSE 事件回放；
只有已提交的完整消息才可见（"提交即可见"不变）。草案 MUST 有每会话字节上限、
在消息提交/attempt 结束/过期时清理，崩溃后新 attempt MUST 丢弃或忽略旧 attempt
的草案行。本 change 实现最小正确版本；将草案恢复到 UI 预览属于后续 follow-up。

#### Scenario: 长流不无限累积且提交后清理
- **WHEN** 一次模型流产生多 MB 文本/工具输出后以 `MessageEndEvent` 闭合
- **THEN** 流过程中草案按 ≤64 KiB 分片持久化且受每会话上限约束；闭合提交
  `assistant.message` 后草案被清理；重连/重启回放只看到完整消息

#### Scenario: 崩溃丢弃未提交草案
- **WHEN** 进程在消息闭合前崩溃，下一次 attempt 启动
- **THEN** 旧 attempt 的草案行被清理或忽略，模型上下文与 SSE 回放不含任何半条
  消息
