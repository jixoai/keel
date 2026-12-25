# Proposal: keel-sqlite-080

> 立项：2026-12-13。基线：`main` @ `4362a68c`。父 issue：#244（第 1 步）。
> 侦察结论见 issue #244 末条评论：根包导出 API 在 v0.6.1 / v0.7.0 / v0.8.0
> 逐字节相同，内嵌 SQLite 引擎同为 3.54.1，v24 老库跨版本读写已实测通过。

## Why

1. **版本跟进**：`github.com/liustack/sqlite` 最新稳定版为 v0.8.0。根包
   `go doc -all` 三版本各 1142 行完全一致，keel 只 import 根包，因此升级不
   触碰适配层、authorizer 与 watch 代码。
2. **平台修复**：v0.7.0 修复「中断的 journal header 写入会暴露旧 APFS 字节、
   导致 `journal_mode=delete` 库在 kill 后损坏」。macOS 是主力平台，这条修复
   值得独立吃下。
3. **风险隔离**：v0.7/v0.8 的 realtime 能力以 `watcher`→`cdc` + queue 形态
   提供，不是 drop-in 的 `update_hook`；采纳它需要每表主键、触发器 DDL、
   独立无 authorizer 连接与写放大，和 #85 已否决的方向冲突。本 change 明确
   不采纳，单独留给后续 spike。

## What Changes

### 1. 依赖

- `go.mod`：`github.com/liustack/sqlite v0.6.1` → `v0.8.0`；`go mod tidy`。
- `github.com/jixoai/keel-board v0.2.1` 仍 require v0.6.1，由 MVS 选 v0.8.0。
- `go.sum` 只新增 v0.8.0 的 module 与 go.mod 哈希；不顺手升级任何其它依赖。

### 2. 活引用对齐

- `NOTICE`：v0.6.1 → v0.8.0。
- `docs/SQLITE.md`：Engine 段驱动版本与行为说明。
- `internal/store/sqlite_placeholder_parity_test.go`：文件头版本注释。
- 不动归档 change、release notes 或其它历史记录。

### 3. 明确不变量

- 内嵌引擎仍为 SQLite 3.54.1；无 DB 文件格式变化；tenant schema 保持 v24、
  control schema 保持 v4；不新增迁移。
- WAL governor 的四条可观察不变量在新驱动上继续成立：成功 RESTART 后 active
  WAL ≤ 1.25× limit、active WAL ≤ `-wal` 文件大小、PASSIVE 不缩小 `-wal`、
  close 的 TRUNCATE 让 `-wal` 归零。

## Capabilities

### New Capabilities

（无。）

### Modified Capabilities

- `storage-sqlite`：把生产驱动版本钉为 v0.8.0，新增「升级不改变 DB 格式与
  schema 版本」不变量，并把既有 WAL governor 不变量在新驱动上的保持写成
  requirement。

## Impact

- Code：`go.mod` / `go.sum`、一个测试注释、`NOTICE`、`docs/SQLITE.md`。
  预期零 adapter / authorizer / watch 代码改动。
- Runtime：单驱动不变；无 flag、无 build tag、无 schema 迁移。
- Release：无版本、tag、发布动作；本 change 只开 PR。
- Risk：若 v0.8.0 需要任何适配层改动，说明侦察结论被推翻，必须先回报再继续。

## Non-goals

- 不采纳 `queue` / `watcher` / `cdc` / `replica`，不引入触发器或队列表。
- 不改 #85 的 200ms `PRAGMA data_version` 轮询设计。
- 不升级 `keel-board` 或任何其它依赖。
- 不合并 PR、不打 tag、不发布。