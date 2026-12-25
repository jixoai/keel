# Proposal: keel-release-slim

> 立项：2026-12-01。0.7.1 的 full/lite 拆分后，full 仍被 68 MiB 压缩 PostgreSQL
> 与 ~29 MiB 原始 web 树支配；默认下载不应包含数据库运行时。

## Why

默认 `keel` 归档 100 MB，其中 PostgreSQL 运行时 68 MB、原始 web 树 29 MB。
大多数首次用户只需要本地产品，不应先下载一整棵原始 web 文件；需要完全离线的用户
仍应有一个自包含选项。

## What Changes

1. **web 载荷压缩**：release 把 web 树打成 `assets/web.tar.gz` 后嵌入；源码构建
   保持只有 `assets/README.txt` 的占位，`ensureRuntime` 解压到
   `$KEEL_HOME/runtime/<version>/web`。删除 `copyEmbeddedDir` 的逐文件路径。
2. **默认 thin 变体**：`keel` 内嵌 web、不内嵌 PostgreSQL；首次 `start`/`install`
   从同一 Release 下载 `keel-pg-<pg>-<os>-<arch>.txz`，按 `SHA256SUMS.txt` 校验，
   解压到 `$KEEL_HOME/runtime/<version>/pg`。`KEEL_DOWNLOAD_MIRROR` /
   `KEEL_GH_PROXY` 复用更新器的 URL 重写。
3. **可选自包含 full**：`keel-full` 用 `keel_pg_embedded` 构建标签嵌入
   `pgassets/pg.txz`；`pgassets` 独立目录保证 thin/lite 永不误带 PostgreSQL。
4. **lite 保持无 PostgreSQL**：`keel-lite` 增加 `keel_lite` 标签，仍只带 SQLite
   内核与 board 适配器。
5. **更新保持变体**：`keel update` 按当前变体选择 `keel` / `keel-full` /
   `keel-lite` 资产与归档内二进制名。
6. **体积门禁与文档**：release 打印每个资产字节数并设上限；`docs/RELEASE.md`
   记录构建标签、实测 before/after 与剩余热点。所有 release 构建固定
   `-buildvcs=false -trimpath -ldflags "-s -w"`，不使用 UPX。

## Impact

- 代码：`cmd/keel/{bundle,download,update,start,install,main,db}.go`、新增
  `runtime_variant*.go` 与 `pg_embedded*.go`；`cmd/keel/bundle_web_test.go`、
  `download_test.go`。
- 发布：`.github/workflows/release.yml`（三种产物 + PG 资产 + size guardrail）、
  `scripts/package-self-contained.sh`。
- 资产：`cmd/keel/assets/web.tar.gz`（ignored）、`cmd/keel/pgassets/`（ignored）。
- 兼容：Alpha 零兼容；旧 `keel-full` 二进制更新到 `keel-full`，默认 `keel` 更新到
  thin。macOS 实机启动/安装已验证；Windows 只做交叉编译，实机由 Owner 后续验收。
