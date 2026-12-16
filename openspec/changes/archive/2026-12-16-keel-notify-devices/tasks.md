# Tasks: keel-notify-devices

> Issue: jixoai/keel#349 · 基线 `main` @ `49632345` · 每步验证命令默认在仓库根执行。
> 顺序：存储 → 在线 → Pusher → HTTP → 测试 → 文档。只有本文件及
> `proposal.md`/`design.md`/`specs/**` 属于本次文档提交；`internal/**` 由后续实现提交完成。

## Stage 划分（Owner 2026-12-15 拍板）

| Stage | 范围 | 估价 | 状态 |
|---|---|---|---|
| 1 | 设备订阅表 + store 双实现 + 管理读/写面（本节 1.x、5.1a/5.2/5.3/5.5/5.7） | 本 PR | 已交付 |
| 2 | 在线：hub presence、SSE 登记、`last_seen_at` 节流 touch（2.x、4.3 的 online 填充） | 本 PR | 已交付 |
| 3 | Web Push：endpoint/keys/encrypt/VAPID/pusher、410/404 自动停用（3.x、5.1b、6.2/6.3 的投递部分） | 本 PR | 已交付 |
| 4 | 投递摘要、能力门/权限文案、文档与验收证据（4.2/5.4/5.6、6.x、7.2） | 本 PR | 待合并（E2E 报告除外） |

> Stage 1 的边界：只做持久订阅与管理面；`online` 恒为 false（无 presence），
> 不创建 `internal/webpush`，不实现 VAPID 与每设备投递结果。Stage 1 的端点和
> 密钥校验只在订阅时执行（拨号时校验属 stage 3）。
>
> Stage 2 的边界：presence 是进程内缓存（多副本部署可能重复推送，不会漏推），
> `online` 在管理读面读时计算、不落库；SSE 带 `X-Keel-Device-ID` 或 `?deviceId=`
> 时登记，缺失/非法时不登记且流行为不变。Web Push/VAPID/410 仍属 stage 3。

> Stage 3 的边界：只做发送器与其接线。`internal/webpush` 只用标准库（RFC 8291
> Appendix A 向量、RFC 8292 ES256）；`deliverPush` 合并每设备 targets 并按
> design §4.1 派生 sent/skipped/degraded；`GET /v1/notifications/vapid` 未配置
> 503 `push_unconfigured`。stage 4 的 `View.Delivery` 投影、能力门文案与文档
> （4.2/5.4/5.6/6.3/6.6）不在本 stage。

> Stage 3 复核修正（PR #380）：claim 与 fan-out 拆成两段——claim 在每通知锁内
> 完成，fan-out 出锁、用 `context.WithoutCancel` + 独立 `DeliveryTimeout` 执行，
> 读路径只触发 `SweepAsync` 不等待（详见 design §4.2a）；本地 VAPID 签名失败记
> `vapid_sign_failed`，非法 tenant/session 记 `webpush_invalid_target`。

> Stage 4 的边界（PR 待合）：`View.Delivery` 派生摘要（design §4.3a）、关闭序列
> `WaitForSweepsContext` 有界 drain 与 `SweepAsync` 的 panic 恢复（design §4.4）、
> `notification.write` 文案与 web 权限目录同步、HARNESS/RUNBOOK 文档。浏览器
> E2E HTML 报告（6.3）留给下一步，本 PR 只做到「文档 + API 断言」。


## 1. 存储：设备订阅表（PG + SQLite）

- [x] 1.1 `internal/store/schema.sql`：新增 `notification_devices` 表与
      `notification_devices_by_endpoint` 唯一索引、`notification_devices_by_account`
      列表索引、`notification_devices_active` 部分索引；字段与约束按
      `design.md` §1.1。验证：在空 PG 库与已有库各跑一次 `store.Migrate`，
      `\d notification_devices` 与索引齐全。
- [x] 1.2 `internal/store/notification_devices.go`：`NotificationDeviceRecord` 与
      PG SQL（upsert 双键、list keyset、get、disable、gone、touch、list active）。
      所有语句带 `tenant_id`，账号谓词按 design §1.2。验证：
      `go test ./internal/store -run 'NotificationDevice'`（PG 套件按既有
      `KEEL_TEST_DSN` 约定 skip）。
- [x] 1.3 `internal/store/sqlite_notification_devices.go`：用
      `withTenantWrite`/`tenantDB` 实现同一组方法；时间戳用 Unix micros，JSON
      不适用（本表无 JSON 列）。验证：SQLite 单测覆盖 upsert/rebind/disable/touch。
- [x] 1.4 `internal/store/sqliteadapter/schema.go`：新增 `tenantSchemaV28`，
      `tenantSpec.version` 27 → 28，登记 `{version: 28, statements:
      tenantSchemaV28}`，`requiredTables` 加 `notification_devices`；新增
      `schema_v28_test.go` 并把 `schema_release_upgrade_test.go` 的升级断言扩到 v28。
      验证：`go test ./internal/store/sqliteadapter`。
- [x] 1.5 `internal/store/rls.go`：`rlsTenantTables` 加 `notification_devices`；
      确认 tenant guard 自动为该表生成触发器（非空 `tenant_id`）。
      验证：`go test ./internal/store -run 'RLS|TenantGuard'`（PG 环境）。
- [x] 1.6 订阅 upsert 的并发/幂等测试：同 deviceId 重复、同 endpoint 换
      deviceId、device 行与 endpoint 行同时存在时合并为一行、跨账号重绑、并发两次
      upsert 最后只有一行。验证：
      `go test ./internal/store -run 'NotificationDeviceUpsert' -count=10`。

## 2. 在线：hub 连接登记

- [x] 2.1 `internal/httpapi/hub.go`：在 `Hub` 增加 presence map 与
      `RegisterDevice(tenant, account, session, device)` 返回 release、
      `DeviceOnline`、`DeviceOnlineForSession`；引用计数、零引用删除。
      验证：`go test -race ./internal/httpapi -run 'Presence|DeviceOnline'`。
- [x] 2.2 `internal/httpapi/server.go` `streamEvents`：SSE 准入后读取
      `X-Keel-Device-ID` 或 `?deviceId=`，从 `auth.PrincipalFromContext` 取
      account，登记并在流结束时 release；无 device id 不登记。
      验证：httptest 开两条流、关闭一条，online 仍为 true；全关为 false。
- [x] 2.3 `internal/store.TouchNotificationDeviceLastSeen`：`last_seen_at` 条件更新
      （`last_seen_at < now-5m`，带账号谓词），SSE 登记时异步调用；失败只记日志，
      不影响流。验证：连续两次 touch 只写一次；跨账号/跨租户 device 不更新。
- [x] 2.4 session-scoped 语义测试：设备 A 打开 session 1、设备 B 打开 session 2；
      对 session 1 的投递只把 A 视为 online。验证：
      `go test ./internal/httpapi -run 'Presence'`。

## 3. Web Push：Pusher 与 VAPID

- [x] 3.1 `internal/webpush/endpoint.go`：HTTPS/默认 443 端口/无 userinfo/无
      fragment/公网地址校验（端口仅 443，收紧 SSRF 面）；注入 resolver 便于测试；
      供订阅与投递复用。验证：表驱动用例覆盖 127.0.0.1、10/8、169.254/16、::1、
      fc00::/7、内网域名、https 正常、http 拒绝、非 443 端口拒绝。
- [x] 3.2 `internal/webpush/keys.go`：严格 base64url、p256dh 65 字节未压缩点
      且在 P-256 曲线上、auth 16–64 字节；订阅与投递共用。
      验证：off-curve 65 字节点被拒；长度/字符集边界用例。
- [x] 3.3 `internal/webpush/encrypt.go`：RFC 8291 `aes128gcm`（ECDH + HKDF +
      AES-128-GCM），载荷 JSON 与 3072 字节截断（UTF-8 rune 边界）。
      验证：RFC 8291 Appendix A 测试向量逐字节相等；`utf8.Valid` 断言。
- [x] 3.4 `internal/webpush/vapid.go`：ES256 JWT（`aud`=endpoint origin，`exp`≤1h，
      `sub`），公钥/私钥/subject 启动校验（all-or-none、公私钥匹配），JWT 按 origin
      缓存且有界。验证：用公钥验签；错误 aud/过期/缺 sub 的负控；部分配置或公私钥
      不匹配时启动失败。
- [x] 3.5 `internal/webpush/pusher.go`：实现 `notify.Pusher`；解析 session 的收件
      账号（`CreatedByAccountID` 优先，回退 `AccountID`），列活跃设备，按
      `DeviceOnlineForSession` 跳过在线设备，逐设备发送，分类
      2xx/404/410/401/403/413/429/5xx/timeout，410/404 调
      `MarkNotificationDeviceGone`；有界并发、每请求超时与总扇出 deadline
      （未触达设备记 not_attempted）。
      验证：fake push service 的每种状态码都有 target 结果；410 后设备 disabled；
      人类会话选择 created_by 账号而不是 Bot owner 账号。
- [x] 3.6 VAPID 环境配置：`KEEL_WEBPUSH_VAPID_*` 解析、私钥不落库/日志/响应；
      未配置时 `webpush_unconfigured`，部分配置启动失败。验证：
      `go test ./internal/webpush -run 'VAPIDConfig'`。
- [x] 3.7 `cmd/keel/serve.go`：构造 `webpush.Pusher`，与 native pusher 组成
      `compositePusher`（按 `req.Channel` 分派，未知 channel 记 gap），注入
      `notify.Options.Pusher`/`Devices` 与 `harnessapi.Config`。验证：
      `go test ./cmd/keel -run 'Notify'`。

## 4. 通知投递语义

- [x] 4.1 `internal/notify/notify.go`：`PushTarget`、`PushResult.Targets`、
      `PushRecord.Targets`、`PushSkipped = "skipped"`；`deliverPush` 合并 target
      结果；`finishPush` 把 targets 写进行与 `notification.push_sent` payload。
      验证：`go test ./internal/notify`。
- [x] 4.2 `notify.View` 增加派生 `Delivery` 摘要（status/channel/gap/attemptedAt/
      counts/targets），原始 `Push` 保留；`delivery` 在窗口前为 pending，被 ack
      消费且未推送时为 consumed。验证：golden JSON 用例覆盖
      pending/sent/degraded/skipped/consumed。
- [x] 4.3 `internal/notify/devices.go`：`DeviceStore` 接口、订阅/列表/停用/
      活跃列表方法；`Service` 在 `ListDevices` 里填 `online`（`Presence` 接口），
      在订阅/停用里做账号边界与校验。验证：`go test ./internal/notify -run 'Device'`。
      **证据**：stage 1/2 已交付（`internal/notify/devices.go:59` 的 `DeviceStore`、
      `:81` 的 `Presence`、`Service.ListDevices` 读时投影 `online`）。本 follow-up
      复跑 `go test -count=1 -v ./internal/notify -run 'Device'`：13/13 PASS
      （含 `TestListDevicesProjectsPresenceOnline`、`TestDeviceServiceWithoutStoreAnswersUnwired`、
      7 个 `ValidateDeviceSubscription*` 校验用例）；账号边界由
      `internal/harnessapi` 的 `TestNotificationDeviceCrossAccountPermissions`、
      `TestNotificationDeviceDisableCrossAccountNeedsManage`、
      `TestNotificationDeviceNilAccountPrincipalForbidden` 覆盖，均为 PASS。
      该行此前未勾只是文档遗漏，不是实现缺口。
- [x] 4.4 幂等/崩溃回归：扩展现有 `TestRestartDoesNotRepush` 与
      `TestCrashBetweenClaimAndRecordIsHonest`，加入 webpush targets；claim 后
      后继进程零 pusher 调用且 `push_result_unknown`。验证：
      `go test ./internal/notify -run 'Repush|Crash'`。
- [x] 4.5 多设备语义：一在线一离线 → 仅离线设备收到 HTTP，记录
      `sent`+`skipped_online`；全在线 → `skipped`；无设备 → `webpush_no_devices`；
      未配置 → `webpush_unconfigured`。验证：`go test ./internal/notify -run 'WebPush'`。

## 5. HTTP：管理读面与写面

- [x] 5.1a `internal/harnessapi/notification_devices.go`（stage 1）：新增
      `POST /v1/notifications/devices`、`GET /v1/notifications/devices`、
      `POST /v1/notifications/devices/{deviceId}/disable`；请求/响应按 design §5，
      错误映射 400/401/403/404/503。验证：
      `go test ./internal/harnessapi -run 'NotificationDevice'`。
- [x] 5.1b `GET /v1/notifications/vapid`（stage 3）：配置时返回公钥/subject，
      未配置 503 `push_unconfigured`；本 stage 不创建该路由。
- [x] 5.2 列表分页：`limit` 1–100、`cursor` keyset、`includeDisabled`/`activeOnly`、
      `accountId`/`all` 的权限检查；默认只返回 principal.AccountID。验证：
      两页翻页无重复/无遗漏；viewer 指定他人 accountId 返回 403。
- [x] 5.3 `POST .../disable`：账号内幂等；跨账号需 `account.manage`（或超管），
      否则 403；禁止硬删除。验证：重复停用 200；他人设备 403；不存在 404。
- [x] 5.4 `GET /v1/notifications`：每个 View 带 `delivery` 摘要，保留既有
      session 可见性过滤；未授权 session 仍不可见。验证：既有测试全绿 + 新增
      delivery 断言。
- [x] 5.5 `internal/accessgate/matrix.go`：三条设备路由登记
      （devices GET/POST、disable POST）并复用通知权限键；`GET .../vapid`
      属 stage 3，登记随该路由一起做。`internal/httpapi` route coverage 测试已通过。
      验证：`go test ./internal/accessgate ./internal/httpapi`。
- [x] 5.6 `internal/access/keys.go`：`notification.write` 的显示描述扩为
      「Acknowledge notifications and manage push devices」；不新增 key。同步
      `web/src/data/permission-catalog.ts`、`web/locales/{zh-CN,en}.json` 的
      `identity.capability.notification_write` 文案。验证：`go test ./internal/access`；
      web 侧如本机可跑则 `nsh test --target tui`，否则记录未跑原因。
- [x] 5.7 认证边界：新路由不在 `notificationTokenRoute` 匿名白名单；未登录
      401；无 key 403；token 路由 open/pixel 行为不变。验证：
      `go test ./cmd/keel -run 'Auth.*Notification|Anonymous'`。

## 6. 验收与证据

- [x] 6.1 单测/包测：`gofmt -l .` 无输出；`go vet ./...`；
      `go test ./internal/notify ./internal/webpush ./internal/store
      ./internal/store/sqliteadapter ./internal/harnessapi ./internal/httpapi
      ./internal/accessgate ./internal/access ./cmd/keel`。
- [x] 6.2 PG 双实现：设置 `KEEL_TEST_DSN` 跑 `internal/store`/`internal/notify`
      的 PG 套件；无 DSN 时按既有约定 skip，并在报告里注明。
      **证据**：`keel-notify-evidence/evidence/pg-dual-implementation.txt` —
      临时 PostgreSQL 18.7（127.0.0.1:13797，`KEEL_TEST_DSN` 指向一次性库），
      `go test -p 1 -count=1 -v ./internal/store ./internal/notify
      ./internal/harnessapi`：**987 PASS / 0 FAIL / 0 个 `KEEL_TEST_DSN not set`（首次跑次 981，rebase 到 `2878dc0e` 后重跑因 main 新增用例升至 987；两次的 FAIL 与 DSN 门控跳过都是 0）
      跳过**，7 个 `TestPGNotificationDevice*` 包装全部真实执行；两个 `--- SKIP`
      是 helper 进程专用用例（`TestSQLiteWALCrashHelper`、
      `TestSQLiteCrossProcessAppendHelper`），与 DSN 无关。集群随后 `pg_ctl -m
      fast stop` + 删数据目录，`receipt.json` 断言 13797 已释放。
- [x] 6.3 E2E 浏览器/客户端：订阅两台设备（一台保持会话 SSE，一台关闭）；
      触发 due 通知；断言在线设备只收到 SSE/页内、离线设备收到一次 Web Push；
      410 后管理面显示 disabled；`kill -9` 重启后无第二次推送。证据：
      脚本生成的 HTML 图文报告（每步截图/请求日志），不手写。
      **证据**：`keel-notify-evidence/evidence/report.html`（脚本
      `scripts/keel-notify-e2e/report.mjs` 生成，4 张真实截图在 `evidence/shots/`）
      + `steps.json`（42/42 断言）+ `evidence/delivery/*.json`（33 条断言）。
      投递腿：真实 `notify.Service` + 真实 `webpush.Pusher`（RFC 8291 加密、
      VAPID 签名、端点策略全部是产品代码），只替换 resolver（DNS）与 sender
      （假 push 服务）两个产品为此公开的接缝 — 在线设备 `skipped_online` 且
      零 HTTP、离线设备恰好一次 `sent`、410 → `gone` + `disabledReason=push_gone`
      且被运行中的 `keel serve` 管理面读回、claim 后无记录 → 后继进程零 pusher
      调用并记 `push_result_unknown`。浏览器腿：真实打包 web 客户端打真实
      `keel serve`，设置-设备页与通知面板逐步截图（03/04 为不同帧，sha256
      已断言不等）；真实会话 SSE 用
      `X-Keel-Device-ID` 驱动 `httpapi.streamEvents`，引用计数与关闭后转离线
      都由 hub 自己的代码证明。**显式豁免（报告第 5 节逐条列理由，2 条去重）**：
      浏览器 service-worker `push` 事件（`nsh package --target web` 无自定义
      SW 入口、无 FCM 凭据）、以及设备页渲染推送订阅行（该页是 SSH 设备面，
      推送设备管理面是 HTTP API，属 #349 之外的 UI 变更）。
- [x] 6.4 安全负控：私网 endpoint/off-curve key/错误 VAPID 被拒；日志与
      API 响应中以本次运行真实生成的材料值 grep 不到任何密钥。
      **证据**：`keel-notify-evidence/evidence/grep.json` +
      `steps.json` 的 `security negative controls` 组：回环/RFC1918/链路本地
      元数据/非 443 端口/http/userinfo endpoint、off-curve p256dh、非
      base64url p256dh、过短 auth 全部 400 `invalid_request` 且回显零密钥材料；
      VAPID 公私钥不配对时 `keel serve` 启动失败（typed `the VAPID public key
      does not match the private key`，退出码非 0、不绑端口，`leaksPublicKey`
      与 `leaksPrivateKey` 分别断言为 false）。
      grep 用本次运行真实生成的材料（8 个设备 `p256dh`/`auth`、8 对 VAPID
      公私钥、4 个完整 endpoint；`grep.json` 只记 sha256 与计数，不落原值）
      逐字节搜索 16 份真实响应体 + 整份 `serve.log`（合计 17 个文本目标，
      28,623 字节）：`leaks=0`；仅 `GET /v1/notifications/vapid` 按契约返回
      VAPID 公钥（单列为 `allowedPublicKeyExposure=1`），其余出现均为泄漏；
      完整 endpoint 路径 `endpointPathLeaks=0`（`endpointHost` 是产品允许的
      投影，只到 host）。`serve.log` 对全部材料零命中。
- [x] 6.5 `openspec validate keel-notify-devices --strict` 通过。
- [x] 6.6 文档：`docs/HARNESS.md` §2「通知与推送设备」补设备/在线/VAPID/管理面；
      `docs/RUNBOOK.md` 新增「Web Push」一节（三件套、轮换、410 观察、投递分类、
      at-most-once 边界、跨副本限制、排障）。

## 7. 收口

- [x] 7.1 PR 正文引用 #349，写清行为变化、file:line、测试输出、证据路径；
      独立子代理复核 P0/P1=0 后合并。
      **证据**：stage 1–4 的 PR #364/#380/#394/#397 均在正文引用 #349；
      本 follow-up PR 引用 #349 与上述 6.2–6.4 的证据路径。
- [x] 7.2 合并后归档 change 到 `openspec/specs/harness-core/spec.md`，更新
      `openspec/changes/MAINLINE.md` 板面。
      **证据**：`openspec archive keel-notify-devices` →
      `openspec/changes/archive/2026-12-16-keel-notify-devices/`；合并后的
      requirement 文本与 delta 逐字相等；`MAINLINE.md` 板面已更新。
