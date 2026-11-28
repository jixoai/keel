# Proposal: fix-windows-nonascii-runtime

## Why

v0.6.1 的真实 Windows 资产在 `KEEL_HOME` 含中文时首启失败：

```
keel: runtime extracted to ...\中文 数据 目录\...\runtime\0.6.1
initializing a PostgreSQL cluster in ...\中文 数据 目录\...\dev-pg
keel serve: initdb failed: exit status 1
FATAL: invalid byte sequence for encoding "UTF8": 0xd6 0xd0
```

隔离测试（Windows 11，v0.6.1 资产）：

1. 中文 exe 路径 + ASCII `KEEL_HOME`：PASS。
2. ASCII exe 路径 + 中文 `KEEL_HOME`：FAIL（`initdb` 同上）。
3. 中文 `KEEL_HOME` + ASCII `KEEL_PG_DIR`（外部 runtime）：**PASS**，数据目录、密码文件、
   日志都在中文路径下。

结论：data/pwfile/log 的中文路径没有问题；失败来自 **PostgreSQL 工具自身位于非 ASCII
runtime 路径**。Windows 下 `initdb.exe` 启动 postgres bootstrap 子进程时，路径经 ANSI
代码页传递，中文路径字节被当成 UTF-8，报 `0xd6 0xd0`（GBK 的「中」）。v0.6.1 只验证了
普通 ASCII 路径，不能宣称所有 Windows 路径已验证；v0.6.1 资产保持不可变，修复走 v0.6.2。

## What Changes

- `runtimeRoot()`：Windows 且 `$KEEL_HOME/runtime/<version>` 含非 ASCII 字符时，把内嵌
  runtime 解到 ASCII 缓存 `%LOCALAPPDATA%\Keel\runtime\<version>`（`os.UserCacheDir()`）；
  非 Windows 或 ASCII 路径保持原行为。
- 数据目录与 tenant 仍留在 `$KEEL_HOME`（中文数据目录已由隔离测试 3 证明可用）；
  `dev-pg.log/.ctl/.pass` 也仍在数据目录旁。
- 新增 Windows-only 单元测试：非 ASCII home → ASCII fallback；ASCII home → 原路径。
- RUNBOOK/站点说明 fallback 位置；启动日志打印实际 runtime 路径。
- 版本 bump `0.6.2`；发布 v0.6.2；不改 v0.6.0/v0.6.1 的 tag 与资产。

## Impact

- 代码：`cmd/keel/bundle.go`（runtimeRoot、isASCII）、Windows 测试、`cmd/keel/main.go` 版本。
- 文档：`docs/RUNBOOK.md` Windows 段落、站点下载/说明。
- 发布：`v0.6.2`；v0.6.1 普通路径验收仍有效，但含中文 `KEEL_HOME` 的 Windows 用户应使用
  v0.6.2 或更高。
