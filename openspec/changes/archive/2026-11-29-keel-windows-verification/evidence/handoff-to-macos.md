# Keel Windows 实机验收报告（交付 macOS）

> 日期：2026-11-29（Asia/Shanghai）
> 机器：Windows 11 家庭版中文版 10.0.26300，AMD64，Ryzen 7 8845HS
> 范围：仅 Keel；v0.6.0 验收 → 两个首启缺陷 → v0.6.1 修复/发布 → 中文路径缺陷 →
> v0.6.2 修复/发布/复验。未触碰 fde2e 其他仓库或 keel submodule 指针。
> 工作树：`E:/dev/github/keel-v060-win-verify`（仅 Keel）。

## 1. 结论

| 版本 | Windows 实机结论 | 说明 |
|---|---|---|
| `v0.6.0` | **FAIL** | 无参首启卡死；修 PG 后 `/v1/ready` 仍 503。不得称为 Windows 已验证。 |
| `v0.6.1` | **PARTIAL** | 普通 ASCII 路径 PASS；中文 `KEEL_HOME` 首启 FAIL（`initdb` 0xd6 0xd0）。 |
| `v0.6.2` | **PASS（本次范围内）** | ASCII、中文/空格路径、内嵌 runtime、会话/重启、看板、安装目标、`update --check` 均通过。 |

- 推荐 Windows 用户使用 **v0.6.2**；v0.6.0/v0.6.1 的 tag 与已发布资产**未移动、未重建**。
- v0.6.1 Release 页已补一条 known issue（中文 `KEEL_HOME` 请用 v0.6.2），不改资产。
- 下载页/首页已按 v0.6.2 切版并部署（Site workflow `46184614103` success；线上首页
  `Download v0.6.2`，下载页 12 处 v0.6.2）。
- 四个 change 已归档：`fix-windows-pg-start`、`fix-serve-ready-schema`、
  `fix-windows-nonascii-runtime`、`keel-windows-verification`（`2026-11-29-*`）。
- 本次“已验证”的边界是：Windows 11 x64、本机 ASCII/中文路径、回环服务与本地内嵌
  PostgreSQL；不代表所有 Windows 版本、浏览器下载/SmartScreen 路径或真实模型会话。

## 2. 缺陷与根因

### P0（v0.6.0）— 无参首次启动卡死

- 现象：`keel.exe` 双击/无参数启动后，PostgreSQL 18 已初始化并
  `ready to accept connections`，但 `127.0.0.1:13750` 永不监听；180s 健康探针超时。
- `keel db start` 同样复现：20s 超时（exit 124），PG 已在 13741 监听。
- 根因：`startDevDBCluster` 用 `exec.Command(...).CombinedOutput()` 启动
  `pg_ctl -w start`。Windows 下 daemon 化的 postmaster 继承 stdout/stderr 管道写端，
  `CombinedOutput` 等 EOF 永久阻塞。
- 证据：`fix-windows-pg-start/evidence/04a-start-hang-diagnosis.txt`、
  `04c-db-start-repro.txt`、`dev-pg.log.txt`。

### P1（v0.6.0/v0.6.1）— fresh 产品库 `/v1/ready` 503

- 现象：P0 修复后 health 200，但 `/v1/ready` 持续 503
  `store: ready: missing tables: runtime_instances, handoffs`。
- 根因：`store.CheckReady` 的就绪合同包含 handoff 审计表；这些表只在
  `internal/handoff/schema` 创建，`cmd/runtime` 启动时调用
  `handoff.NewPGRegistry`，而产品壳 `cmd/keel serve` 从未调用。
- 影响：所有平台的 fresh 产品数据库，不只 Windows。
- 证据：`fix-serve-ready-schema/evidence/repro-before-fix.txt`、`repro-ready-503.txt`。

### P1（v0.6.1）— 中文 `KEEL_HOME` 首启失败

- 现象：v0.6.1 真实资产在中文 `KEEL_HOME` 上首启时，`initdb` 退出 1：
  `FATAL: invalid byte sequence for encoding "UTF8": 0xd6 0xd0`。
- 隔离：
  1. 中文 exe 路径 + ASCII home：PASS。
  2. ASCII exe 路径 + 中文 home：FAIL（同一 `initdb` 错误）。
  3. 中文 home + ASCII 外部 runtime（`KEEL_PG_DIR`）：PASS（数据/密码文件/日志都在中文路径）。
- 根因：data 路径本身可用；失败来自 **PostgreSQL 工具自身位于非 ASCII runtime 路径**。
  `initdb.exe` 启动 postgres bootstrap 子进程时路径经 Windows ANSI 代码页传递，中文路径
  字节被当成 UTF-8（`0xd6 0xd0` 是 GBK 的“中”）。
- 证据：`release-v0.6.1/27-chinese-path.txt`、`27b-ascii-exe-cn-home.txt`、
  `27c-cn-home-ascii-pgdir.txt`、`fix-windows-nonascii-runtime/evidence/preview-embedded.md`。

## 3. 修复与测试

- **P0**：`cmd/keel/db.go` 新增 `startPGDaemon`，`pg_ctl` 的 stdout/stderr 写
  `<dev-pg>.log.ctl`（普通文件，不是管道），用 `Run()` 只等 `pg_ctl` 退出；错误带
  ctl/PG 日志尾部；`keel db reset` 清理 `.ctl`。
- **P1 ready**：`cmd/keel/serve.go` 在 kernel migrate 后调用 `handoff.NewPGRegistry`
  （幂等，与 store/kernel 同 advisory lock），失败即 boot 失败。
- **P1 中文路径**：`cmd/keel/bundle.go` 的 `runtimeRoot()` 在 Windows 且
  `$KEEL_HOME/runtime/<version>` 非 ASCII 时，把内嵌 runtime 解到
  `%LOCALAPPDATA%/Keel/runtime/<version>`；数据库、tenant、`.pass`、日志仍留在
  `$KEEL_HOME`。ASCII home 与非 Windows 行为不变。
- 测试：
  - `cmd/keel/db_test.go`：跨平台 fake pg_ctl + 控制组证明子进程真的持有继承 stdio；
    `startPGDaemon` 必须在 4s 内返回。
  - `cmd/keel/bundle_windows_test.go`：中文 home → ASCII fallback；ASCII home → 原路径。
  - `internal/producte2e`：`startServer` health 后继续等 `/v1/ready` 200（2s HTTP 超时）。
- 提交：
  - `63d8b7d2` P0 修复；`13242551` P2 加固（v0.6.1）。
  - `009b38f8` 中文路径修复（v0.6.2）。
- 文档：`docs/RUNBOOK.md` 增补 Windows 验收、首启排障、中文路径 fallback 与限制。

## 4. 发布事实

### v0.6.1

| 项 | 值 |
|---|---|
| main commit | `13242551`（前一笔 `63d8b7d2`） |
| main CI | `46176761082`（test + image 全绿） |
| tag | `v0.6.1`（annotated，tag object `c500771c5e7e40b67e429327f2e13d4368cbf920`） |
| Release | https://github.com/jixoai/keel/releases/tag/v0.6.1 |
| release CI | `46177863860`（success） |
| Windows asset | `keel-0.6.1-windows-amd64.zip`，59,279,413 B，SHA-256 `fc86074844eeb4201e30b1ae03f81fd19015961e8e74fa0df420e1ff473f20ca` |
| SHA256SUMS digest | `a1f23c712835896f5343c5e4575acf0c92cf2ad2715f2ab1dd7e338ac081d313` |

### v0.6.2

| 项 | 值 |
|---|---|
| main commit | `009b38f8`（title: `fix(windows): use an ASCII runtime cache for a non-ASCII KEEL_HOME`） |
| main CI | `46180864895`（gofmt/vet/test -race/build/size gate/image 全绿） |
| tag | `v0.6.2`（annotated，tag object `172649ab94109c21a047cbce2caa3beb32616613`；因本机 git-over-HTTPS 被重置，tag 通过 GitHub API 创建，指向同一 commit） |
| Release | https://github.com/jixoai/keel/releases/tag/v0.6.2 |
| release CI | `46182224175`（success） |
| Windows asset | `keel-0.6.2-windows-amd64.zip`，59,279,594 B，SHA-256 `67ef92a6a9d2042355613675669d2cecd775a336040d4b0484aad8ae828a6ceb` |
| SHA256SUMS digest | `fe8e49d0a71045a256ca77db706292bb9574f01c12f068df80ae316ef2972679` |

v0.6.2 资产校验：GitHub asset digest、本地 SHA-256、`SHA256SUMS.txt` 三者一致，
`sha256sum -c` OK（`release-v0.6.2/21-assets.txt`）。

## 5. v0.6.2 真实资产验收矩阵

环境：中文 exe 路径 + 中文+空格 `KEEL_HOME` 从零首启；未设置 `KEEL_DSN`、
`KEEL_PG_DIR`、`KEEL_SERVE_WEB_DIR`。

| 项目 | 结果 | 证据 |
|---|---|---|
| 资产 SHA-256 | PASS，三种来源一致，`sha256sum -c` OK | `release-v0.6.2/21-assets.txt` |
| `keel version` | `keel 0.6.2`，commit `009b38f8`（release staging 导致 Go 标记 dirty） | `release-v0.6.2/22-version-signature.txt` |
| 中文 exe + 中文 home 首启 | PASS：runtime 解到 `C:/Users/gaube/AppData/Local/Keel/runtime/0.6.2`；initdb 在中文 home；health 5.1s / ready 0.1s | `release-v0.6.2/20-cn-start.txt` |
| 运行时/数据布局 | cache 含 `pg/`、`web/`、`.ready`（`0.6.2 25539188`）；`$KEEL_HOME/runtime` 不存在；`dev-pg`/tenant 在中文 home | `release-v0.6.2/23-cn-runtime-layout.txt` |
| capabilities/web/静态资源 | PASS，200 | `release-v0.6.2/20-cn-start.txt` |
| 会话 + 消息 | PASS，201/201；UI 渲染消息 | `release-v0.6.2/23-session-message.txt`、`screenshots/` |
| 完整停机（serve + PG）重启 | PASS：0.1s health/ready；无重新解压；会话与 user.message 仍在 | `release-v0.6.2/24-stop.txt`、`24-restart-start.txt`、`24-restart-persistence.txt` |
| 看板任务 + 重启 | PASS：任务文本与 id 仍在 | `release-v0.6.2/25-board-create.txt`、`26-board-persistence.txt` |
| 普通 ASCII `KEEL_HOME` | PASS：health 5.1s / ready 0.1s；runtime 留在 `$KEEL_HOME/runtime/0.6.2` | `release-v0.6.2/20b-normal-start.txt` |
| 默认 home、无环境变量（已安装目标，双击等价） | PASS：health 5.1s；未设置 `KEEL_DSN`/`KEEL_HOME`/`KEEL_PG_DIR` | `release-v0.6.2/20d-default-home-start.txt` |
| `keel db stop/start` | PASS：start 0.5s 返回，PG 监听 13741 | `release-v0.6.2/20c-db-start.txt` |
| `keel update --check` | PASS：`keel 0.6.2 is up to date (latest 0.6.2)` | `release-v0.6.2/27-update-check.txt` |
| `keel install --no-open --force` | PASS：已安装目标 0.6.2；HKCU scheme + 开始菜单快捷方式存在 | `release-v0.6.2/28-install.txt` |
| 已安装目标 + 中文 `KEEL_HOME` | PASS：health 1.6s / ready 0.1s，数据在中文 home | `release-v0.6.2/29-installed-cn-start.txt` |
| UI 截图 | PASS：首页 + 会话详情 | `release-v0.6.2/screenshots/01-browser-home.png`、`02-session-detail.png` |

会话的 agent run 在本地 smoke 中没有配置 bot/provider，状态为 `failed`（不是崩溃）；
本项验收的是会话/消息创建与持久化，不是模型回答质量。v0.6.1 也是同样现象。

### v0.6.1 对照

- 普通 ASCII 路径真实资产：无参首启 health 5.1s / ready 0.1s、会话/重启、看板/重启
  均 PASS（`release-v0.6.1/`）。
- 中文 `KEEL_HOME`：FAIL；本次 v0.6.2 修复后 PASS。
- v0.6.1 真实资产未做 UI 截图（只有 0.6.1 预览截图）。

## 6. 系统集成与非阻塞观察

- **代码签名**：NotSigned（`Get-AuthenticodeSignature`）。`gh` 下载的副本没有
  Mark-of-the-Web，只看到 `:$DATA`；因此本次没有触发 SmartScreen。浏览器下载路径
  可能提示，未在本次模拟。
- **Defender**：本机 `AntivirusEnabled=True`，但 `RealTimeProtectionEnabled=False`；
  没有可报告的 Defender 扫描结果，不声称“已通过 Defender”。
- **防火墙**：没有 keel 相关规则；服务只监听 `127.0.0.1:13750/13741`，无需入站规则。
- **控制台/托盘**：本版本没有托盘；`CloseMainWindow()` 返回 true 但进程 3s 后仍存活，
  验收脚本强制 `Stop-Process`。这不是“点击控制台 X”的严格等价测试。
- **`(dirty)` 标记**：`keel version` 的 commit 行有 `(dirty)`，原因是 release workflow
  在 checkout 内生成内嵌资产，Go VCS stamping 看到工作树不干净。功能无影响；v0.6.0/
  v0.6.1 也有同样现象。
- **中文 fallback 的限制**：回退要求 `%LOCALAPPDATA%` 本身为 ASCII。若 Windows 用户名
  也是中文，需要把 `KEEL_HOME` 指到 ASCII 路径（RUNBOOK 已写明）。本次机器用户名是
  ASCII，所以中文 `KEEL_HOME` 路径验收成立，但不宣称覆盖“中文用户名”机器。
- **Windows 不在 CI 矩阵**：CI 仍在 Ubuntu 跑；Windows 修复靠本次实机 +
  WSL 交叉编译的 Windows 测试二进制。若后续加 Windows CI，需先处理
  `internal/producte2e` 的 Unix-only `syscall` 使用。
- **全量 specs strict 基线**：OpenSpec 2.2.0 对既有 7 个长 Requirement 报 warning，
  `--specs --strict` 记录为基线；四个 change 各自 strict 通过，未改 frozen specs。

## 7. 给 macOS 的建议

1. Windows 对外口径使用 **v0.6.2**；v0.6.0 不可称 Windows 已验证，v0.6.1 只覆盖普通
   ASCII 路径。v0.6.1 Release 页已补 known issue（不改资产）。
2. 下载页/首页已切 `v0.6.2`，并写明 v0.6.0 首启问题、v0.6.1 中文 `KEEL_HOME` 问题。
3. macOS 侧建议做一次 v0.6.2 smoke：`keel version`、`keel start`、`/v1/ready` 200、
   `keel install`（ad-hoc 签名），确认跨平台构建无回归。
4. fde2e 主仓的 keel submodule 指针单独提交，不混入本次 Windows 验收。
5. 若要对外发布 Windows 支持声明，建议限定为“Windows 11 x64，ASCII/中文 `KEEL_HOME`，
   v0.6.2 起”，并保留未签名/SmartScreen 的说明。

## 8. 证据索引

> 跨 change 的相对路径均指 `openspec/changes/archive/2026-11-29-*`。

- 验收 change：`openspec/changes/archive/2026-11-29-keel-windows-verification/`
- P0 修复：`openspec/changes/archive/2026-11-29-fix-windows-pg-start/`
- P1 ready 修复：`openspec/changes/archive/2026-11-29-fix-serve-ready-schema/`
- 中文路径修复：`openspec/changes/archive/2026-11-29-fix-windows-nonascii-runtime/`
- v0.6.2 原始命令：`.../evidence/release-v0.6.2/`
- v0.6.1 原始命令：`.../evidence/release-v0.6.1/`
- v0.6.2 截图：`.../evidence/release-v0.6.2/screenshots/`
- 最终矩阵：`.../evidence/windows-verification.md`
- 发布事实：`.../evidence/release-v0.6.1.md`、`release-v0.6.2.md`
- 缺陷总表：`.../evidence/defects.md`

## 9. 边界声明

- 本报告只覆盖 Windows 11 x64 实机与 Keel；未改 fde2e 其他仓库或 submodule 指针。
- v0.6.0/v0.6.1 的 tag 与已发布资产未被重建、替换或移动。
- 未做 Windows 代码签名；未模拟浏览器 Mark-of-the-Web/SmartScreen；Defender 实时保护
  在本机为关闭状态。
- 自更新只做 `--check` 级别验证；没有覆盖唯一验收产物。
- 会话 run 的失败态源于本地 smoke 未配置 bot/provider，不代表模型链路已验证。
