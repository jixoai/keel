# Proposal: keel-entity-realtime

> 立项：2026-12-09。基线：`main` @ `386eae2a`。实现 GitHub issue #118（父 epic #85，P1 身份面 #87）。

## Why

Owner 在 0.12.0 实测（#83 / #118）：任务、员工、团队有数据变动，界面不实时更新。

排查结论（两进程实测）：

- **任务（board）**：`/v1/board/events` 走 keel-board 的 `Wait` 每 50ms 轮询 board 文件 head，
  另一进程写入后 A 的 SSE 在 ~19ms 收到 `task.created`。board 本身已满足跨进程秒级。
- **员工 / 团队（identity）**：SQLite 的身份行（accounts/roles/profiles/bots/team_bots/
  permission_groups）在**租户文件**（tenant schema v11），不在 control 库。写成功后只有
  **本进程**的 `IdentityEvents` hub 发布 `bots`/`teams`；另一进程提交后，A 的
  `/v1/identity/events` 只收到 `: connected`，直到手动刷新。
- #93 的 `data_version` probe 按 tenant 引用计数，但只由 `SubscribeSessionEvents` 启动、
  只唤醒 session 订阅者；identity SSE 没有订阅租户文件，也没有唤醒源。

## What Changes

- `Store` 新增 identity 唤醒总线：`SubscribeIdentityEvents(tenantID)` /
  `PublishTenantIdentityEvent(tenantID)`。
- identity 订阅与 session 订阅**共享**同一个按 tenant 引用计数的 `data_version` probe
  （`tenant_watch.go`）：任一 surface 的第一个订阅者启动，最后一个 cancel 停止；
  一个租户文件始终最多一个 probe。
- `harnessapi.Config` 新增 `IdentityWatch` seam；`GET /v1/identity/events` 在订阅
  in-process hub 的同时订阅租户 probe，probe 触发时向该连接写 `kind: "all"`，按
  ≤1 次/秒合并（probe 与 session SSE 共享，也会被普通会话提交触发）。`all` 不携带
  行数据；客户端重读已加载的授权投影。
- Web / 原生客户端（同一份 `web/src/data/identity-stream.ts`）识别 `all`：展开为
  accounts/permissions/bots/teams/sessions/plugins 六类投影重读，沿用 40ms 合并窗口。
- board 不改代码；新增跨进程回归测试证明 `task.created` ≤1s。
- 不做：不改 board/board 模块、不改 events 表、不引入 liustack 依赖、不改 PG 的
  LISTEN/NOTIFY 路径、不把 30s 兜底改成 0、不做 control 库的跨进程插件清单（另列）。

## Capabilities

### New Capabilities

- `realtime-entity-events`: 身份面（Bot/Team/账号/权限组）SSE 订阅者由跨进程提交唤醒的
  交付契约，以及 identity/session 共享租户 probe 的生命周期。

### Modified Capabilities

（无：`realtime-session-events` 的会话语义与 30s 兜底不变；board 的 50ms head 轮询不变。）

## Impact

- `internal/store`：新增 `identity_bus.go`；`tenant_watch.go` 的 signal 同时唤醒 session 与
  identity 总线；`Store` 增加 identity 总线字段。
- `internal/harnessapi`：`IdentityEventAll`（闭集词表）、`Config.IdentityWatch`、
  `/v1/identity/events` 的 `all` 帧。
- `cmd/keel`：SQLite profile 把 `st.SubscribeIdentityEvents` 接到 `IdentityWatch`。
- `web/src/data/identity-stream.ts`：`all` 展开为全部投影重读。
- 无 schema/迁移变化；无新依赖；PG 行为不变。
