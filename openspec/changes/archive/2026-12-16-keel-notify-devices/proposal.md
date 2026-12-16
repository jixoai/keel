# Proposal: keel-notify-devices

> 立项：2026-12-15 · Issue: [jixoai/keel#349](https://github.com/jixoai/keel/issues/349)
> 基线：`main` @ `49632345` · 消费方：`jixoai/fde2e-omni-v2` #48 / `apps/bff` Web Push
> 本 change 当前只落规格文档；生产实现在 `tasks.md` 另行推进。

## Why

产品侧的 Web Push 目前停在 `apps/bff` 的单进程内存/JSON 文件实现
（`apps/bff/routes/push.mjs`、`apps/bff/push-store.mjs`）：订阅随进程重启丢失，
多副本无法共享，且 `omni-v2` #48 已经暴露「生产环境 503」的缺口。Owner 2026-12-15
要求把这条通道下沉到 Keel 的通知能力，并让底座能回答两个问题：

1. 哪些设备订阅了推送（持久、可管理、可停用）；
2. 哪些设备此刻在线（由真实连接登记，而不是模型或产品侧猜测）。

`internal/notify` 已有可直接复用的底座：

- durable Notification 行与三态真值表：`internal/notify/notify.go:1-18`；
  `status` 为 created/delivered/consumed，`consumers` 是 JSON，`push_attempted_at`
  与 `push` 记录一次回退投递。
- 恰好一次推送：`internal/notify/notify.go:688-715` 的 `evaluate` 先
  `ClaimPush`，再调用 `Pusher`；`internal/store/notification.go:190` 与
  `internal/store/sqlite_notifications.go:206` 分别实现 PG/SQLite 的
  比较并交换。`TestRestartDoesNotRepush` 与
  `TestCrashBetweenClaimAndRecordIsHonest` 已钉住重启不重推、claim 后崩溃记
  `push_result_unknown` 的语义。
- consumer 已区分 `client/native/url/img`，`ConsumerSpec` 已带 `Online` 与
  `ServiceWorker`：`internal/notify/notify.go:96-105`；`pushPlan` 已能把
  `client + serviceWorker` 规划为 web 通道：`internal/notify/notify.go:818-849`。
- 发送缝：`Pusher` 接口 `internal/notify/notify.go:225-229`；`deliverPush` 已把
  `pusher_unavailable` 等缺口写回 `PushRecord`，不伪造成功。

缺少的是四件事：**持久设备订阅表、连接层在线状态、webpush Pusher、管理读面**。
本 change 把这四件事补成 Keel 的一等通知能力，同时保持既有三态真值表不变：
在线且在窗口内 ack → 不推；在线未 ack → 一次回退尝试，但只投给该会话内离线的设备；
没有任何具备 ack 能力的在线消费者 → 一次回退尝试，投给所有活跃设备。

## What Changes

1. **设备订阅表（tenant schema，PG + SQLite 双实现）**
   - 新表 `notification_devices`：`tenant_id/account_id/device_id/platform/endpoint/
     p256dh/auth/user_agent/created_at/last_seen_at/disabled_at/disabled_reason`。
   - 订阅按 `(tenant, device_id)` 与 `(tenant, endpoint)` 双键幂等 upsert；同一浏览器
     配置文件以最后登录的账号为准（endpoint 唯一，跨账号重绑）。
   - 410/404 投递结果自动写 `disabled_at`；管理面可显式停用；重新订阅清除停用。
   - PostgreSQL 走 `internal/store/schema.sql` 的幂等 DDL；SQLite 走 tenant schema
     v28（当前 v27）与 `sqliteadapter.requiredTables`；新表加入 `rlsTenantTables`。

2. **在线状态由 hub 连接登记**
   - `internal/httpapi/hub.go` 增加设备连接登记/注销：SSE 流打开时按
     `(tenant, account, device, session)` 引用计数登记，关闭时注销。
   - 客户端经 `X-Keel-Device-ID` 头或 `deviceId` 查询参数声明设备；没有设备标识的
     连接不登记（无法把「在线」归因到某台订阅设备）。
   - 管理读面的 `online` 是「该设备有任一存活的会话连接」；投递跳过判断使用
     **session-scoped** 在线（该通知所属会话有连接），避免「设备在线但没打开这条会话」
     时误免推。
   - `last_seen_at` 在订阅与连接登记时更新，按设备节流（≤1 次/5 分钟）。

3. **webpush Pusher 与 VAPID 边界**
   - 新包 `internal/webpush`：RFC 8291 `aes128gcm` 载荷加密 + RFC 8292 VAPID
     （ES256 JWT）；不新增第三方依赖，使用 Go 标准库 `crypto/ecdh`、
     `crypto/ecdsa`、`crypto/hkdf`、AES-128-GCM，并以 RFC 8291 附录 A 测试向量
     与负控证明实现正确。
   - VAPID 只来自服务端配置（`KEEL_WEBPUSH_VAPID_PUBLIC_KEY` /
     `KEEL_WEBPUSH_VAPID_PRIVATE_KEY` / `KEEL_WEBPUSH_VAPID_SUBJECT`，及可选的
     TTL/Urgency）。三件套 all-or-none；缺失时通道返回 503 / 记
     `webpush_unconfigured`，部分或非法配置启动失败。私钥只驻留进程内存，
     **不入库、不写日志、不出 API**。
   - 订阅端点与投递前各做一次 HTTPS/公网地址校验（拒私网、回环、链路本地、
     保留段），拨号时按解析结果再校验（DNS rebinding）；不跟随重定向。
   - 投递结果按设备分类写回：sent / skipped_online / gone(404/410) /
     unauthorized(401/403) / rate_limited(429) / too_large(413) / failed / not_attempted。

4. **投递幂等**
   - 继续复用通知级 `ClaimPush`：一次通知最多一次回退投递尝试；webpush 的设备扇出
     发生在 claim 之内。
   - 在线设备（该会话有连接）不产生 HTTP 推送，记 `skipped_online`；全部目标都在线时
     push 记录为 `skipped`（新增状态，不再假装 sent）。
   - 进程在 claim 后、结果落库前被 `kill -9`：后继进程看到
     `push_attempted_at != nil && push == nil`，记 `push_result_unknown` 降级，
     **不再重推**；已发出的设备可能已收到，这是 at-most-once 的诚实边界。
   - 每设备结果进入 `PushRecord.targets`，`GET /v1/notifications` 增加派生的
     `delivery` 摘要（status/channel/gap/counts/targets），原始 `push` 保留。

5. **管理读面与写面**
   - `POST /v1/notifications/devices`：注册/更新订阅（`notification.write`）。
   - `GET /v1/notifications/devices?limit=&cursor=&includeDisabled=&accountId=`：
     分页读面（`notification.read`），默认只读调用者自己的账号；跨账号读需要
     `account.read` 或超级管理员。
   - `POST /v1/notifications/devices/{deviceId}/disable`：单设备停用
     （`notification.write`；跨账号停用另需 `account.manage`）。
   - `GET /v1/notifications/vapid`：返回 VAPID 公钥与 subject；未配置返回
     503 `push_unconfigured`（不是 501）。
   - API 永不回显 `endpoint`、`p256dh`、`auth`；只返回设备 id、平台、标签、
     endpoint host、UA、时间戳、在线/停用状态。

6. **规格、任务与证据**
   - `specs/harness-core/spec.md` 以 ADDED Requirements 扩展既有「通知与审批是持久事实」。
   - `tasks.md` 按存储 → 在线 → Pusher → HTTP → 测试 → 文档推进；验收覆盖在线免推、
     离线补推一次、410 自动停用、kill -9 不重推、两设备一在线一离线、管理读面分页/权限。

## Capabilities

### New Capabilities

（无。Web Push 设备注册与投递是 `harness-core` 通知契约的扩展，不新建行为域。）

### Modified Capabilities

- `harness-core`: 通知的回退投递从「一个抽象 Pusher」细化为「设备订阅 + 连接在线 +
  webpush 通道 + 管理读面」；三态真值表不变，新增每设备结果、410 自动停用、
  `skipped` 状态与 VAPID 配置边界。

## Non-Goals

- 不做 APNs/FCM 原生推送；本 change 只做标准 Web Push（浏览器 Push API）。
- 不做管理 UI（设备列表、测试推送、停用按钮）——UI 由 omni-v2/web 另立 change；
  Keel 只提供 API 与字段。
- 不做每设备重试队列/投递账本的第二套幂等；v1 维持通知级 at-most-once。
- 不做多副本共享在线状态；v1 的 presence 是进程本地缓存，跨副本精确性另立 change。
- 不提供 VAPID 密钥生成/轮换 API；私钥不进入数据库、设置文档或租户配置。
- 不改变现有 ack 语义：ack 仍是 `POST /v1/notifications/{id}/ack`，按已声明的
  consumer 记账；设备注册不是 ack。

## Impact

- 规格：`openspec/specs/harness-core/spec.md`（本 change 的 delta）。
- 存储：`internal/store/schema.sql`、`internal/store/notification_devices.go`、
  `internal/store/sqlite_notification_devices.go`、`internal/store/rls.go`、
  `internal/store/sqliteadapter/schema.go`（v28）与 schema 测试。
- 通知：`internal/notify/devices.go`（新）、`internal/notify/notify.go`（PushRecord/
  PushResult/View 扩展）、`internal/notify/store.go`（如需新接口适配）。
- Web Push：`internal/webpush/`（新：sender、vapid、encrypt、endpoint 校验）。
- HTTP：`internal/httpapi/hub.go`（presence）、`internal/httpapi/server.go`
  （SSE 登记）、`internal/harnessapi/notifications.go`（新路由）、
  `internal/accessgate/matrix.go`、`internal/access/keys.go`（描述文案）。
- 装配：`cmd/keel/serve.go`（VAPID 配置、Pusher 组合、Presence 注入）。
- 前端显示词表：`web/src/data/permission-catalog.ts`、`web/locales/{zh-CN,en}.json`
  （`notification.write` 的显示文案扩为同时管理推送设备）。
- 文档：`docs/HARNESS.md`、`docs/RUNBOOK.md`。
- 兼容性：路由与 View 字段均为增量；`PushRecord.status` 新增 `skipped`，
  `PushRecord.channel` 在 webpush 实际投递时记录为 `webpush`（`pushPlan` 的计划通道
  `web` 不变）；`notification.write` 的显示描述从「Acknowledge notifications」扩为
  同时管理投递设备；现有通知、ack、URL/pixel 行为不变。
