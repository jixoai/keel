# Proposal: keel-realtime-cross-process

> 立项：2026-12-09。基线：`main` @ `120820ac`。实现 GitHub issue #86（父 issue #85）。

## Why

SQLite 租户库被另一个进程（升级重叠期、CLI、外部 writer）提交 events 后，本进程的会话 SSE
订阅者收不到任何信号，只能等 30s 兜底扫描（`internal/httpapi/server.go` 的 SQLite fallback）。
进程内 `PublishSessionEvent` 只覆盖本进程的 append；PostgreSQL 有 LISTEN/NOTIFY，SQLite 没有。

## What Changes

- `sqliteadapter.DB` 新增 `WatchDataVersion(ctx)`：用独立的单连接池读取 `PRAGMA data_version`，
  200ms 轮询；值变化时向容量 1 的 channel 非阻塞发送。stop/ctx 结束关闭探测连接与池，stop 幂等；
  `DB.Close` 停止已登记的探测。
- `Store` 新增按 tenant 引用计数的 watcher：第一个 `SubscribeSessionEvents` 启动，最后一个
  cancel 停止；探测持有 tenant handle 的引用，避免 LRU 在订阅期间驱逐租户文件。
- 新增 `PublishTenantEvent(tenantID)`：唤醒该租户下所有 session 订阅者；现有
  `PublishSessionEvent` 保留，重复唤醒由容量 1 channel 合并。
- 文档补充跨进程实时语义。
- 不做：不改 events 表、不加 trigger/outbox、不引入 liustack 依赖、不改 PG 的 LISTEN 路径、
  不把 30s 兜底改成 0。

## Capabilities

### New Capabilities

- `realtime-session-events`: SQLite 会话 SSE 订阅者由跨进程提交唤醒的交付契约与探测生命周期。

### Modified Capabilities

（无：现有 `storage-sqlite` 的 capability truthfulness 不变，`ListenNotify` 仍为 false；
跨进程探测是唤醒来源，不是数据库级通知能力。）

## Impact

- `internal/store/sqliteadapter`：新增 `WatchDataVersion` 与探测生命周期。
- `internal/store`：新增 `tenant_watch.go`、`PublishTenantEvent`、按 tenant 引用计数与
  `Store.Close` 清理。
- `internal/httpapi`：SSE 无需改协议；新增 SQLite 跨 Store 集成测试。
- 文档：`docs/SQLITE.md` 增加 "Realtime across processes"。
- 无新依赖；无 schema/迁移变化；PG 路径不变。
