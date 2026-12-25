# Tasks: keel-icon-blob-lifecycle

## 1. 生命周期

- [x] 1.1 新增身份图标 blob helper：解析 `projects.logo`/`bots.avatar` 的 image fileId、
  retain（清 `expires_at`）、release（无其他身份引用时用数据库 `now()` 过期）、共享引用查询
  同时支持 PostgreSQL 与 SQLite；PostgreSQL 按序对 old/new blob 行取 `FOR UPDATE` 串行化。
- [x] 1.2 Project 写入接入：create/update retain；update/delete 释放旧 logo，事务内完成。
- [x] 1.3 Bot 写入接入：create/update（含 owner/grant replacement）切换 avatar 时
  retain 新 blob、释放旧 image blob；清空/切 mascot 释放；事务内完成。
- [x] 1.4 断言未修改 reaper/ref_count/schema：事件引用 blob 仍不被误回收，共享 icon blob
  仍被引用时不标记过期；PG 并发 attach-vs-detach 与并发 last-detach 有回归测试。

## 2. 拒绝文案统一

- [x] 2.1 Project logo 与 Bot avatar 对 unknown/foreign/incomplete/non-raster/SVG 使用同一
  field code 下的同一 message；保留 400 与无写入副作用。
- [x] 2.2 保留 raster 接受与 SVG 拒绝。

## 3. 测试与交付

- [x] 3.1 新测试文件覆盖：Project logo 替换/清除/删除回收；Bot avatar 替换/清除回收；
  共享 blob 不误回收；统一拒绝（响应一致 + 无写入副作用）；SVG/raster 拒绝；
  PG 并发 attach-vs-detach 与 last-detach 串行化。
- [x] 3.2 运行 `go test`（聚焦包）、`go vet`、`gofmt -l`；PG 测试在环境允许时运行。
- [x] 3.3 提交、推送并开 PR（`Closes #326`），保留 A/B/C 复核声明未声称。
