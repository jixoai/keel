# 运行手册

## 本地存储：SQLite core（唯一内核后端）或外部 PostgreSQL mount（仅非 core）

`keel start` 不需要任何数据库准备工作：首次运行创建 `$KEEL_HOME/data/keel.db` 并使用
内置的 local SQLite mount，控制库与每租户文件都在 `$KEEL_HOME/data` 下。它不下载、不启动
PostgreSQL，也不需要 `KEEL_DSN`；`keel db`、`keel start --dsn`、`keel start --no-auto-db`
与 `KEEL_NO_AUTO_DB` 均已删除。

```bash
go build -o keel ./cmd/keel
./keel start             # 本地 SQLite，local-only，127.0.0.1:13750
```

单项目/多项目部署用分层配置（全局 `~/.keel/config.toml` < `keel.toml` <
`keel.local.toml`）；存储只来自 `[[storage.mounts]]`：

```toml
version = 1

[server]
addr = "127.0.0.1:13750"
auth = "required"
tenant = "<tenant-uuid>"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "/var/lib/keel/keel.db"       # 控制库；租户目录默认 <path>.tenants
busy_timeout = "5s"
wal_limit = 67108864
synchronous = "NORMAL"
```

需要 PostgreSQL 时配置一个**外部** `postgres` mount（只能绑给 board/superagent 等非 core 命名空间；`core_mount` 必须保持 SQLite，PG core 会在配置加载阶段被拒绝。DSN 只通过 `dsn_env` 引用环境变量）：

```toml
[storage]
core_mount = "local"
[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "/var/lib/keel/keel.db"
[[storage.mounts]]
name = "pg"
engine = "postgres"
dsn_env = "KEEL_TEAM_DSN"             # 只写环境变量名
schema = "keel"                       # profile = "cluster"
```

```bash
export KEEL_TEAM_DSN='postgres://<user>@127.0.0.1:5432/keel?sslmode=disable'
./keel storage bind board pg --project . && ./keel serve --project .
```

PG 实例由外部提供（本机、容器或托管均可）。Docker 一次性实例（仅用于测试/验收，端口
13741 与 `cmd/runtime` 示例一致）：

```bash
docker run -d --name keel-runtime-pg \
  -e POSTGRES_PASSWORD=runtime -e POSTGRES_DB=runtime \
  -p 13741:5432 --memory=2g --cpus=2 postgres:18
export KEEL_TEAM_DSN='postgres://postgres:runtime@127.0.0.1:13741/runtime?sslmode=disable'
```

`keel serve` / `keel daemon` 只从分层配置读取监听、认证与模块拓扑，不接受
`--dsn/--tenant/--auth/--addr` 或 `KEEL_DSN` 等旧拓扑输入。旧 `[storage]
backend/dsn_env/sqlite_control/...` 是破坏性删除，启动会给出新的 `[[storage.mounts]]`
示例，不做翻译；board/superagent 的旧存储键同样已删除，错误会指向
`keel storage bind <scope> <mount>`。完整模型、身份防误指与迁移矩阵见
[`docs/STORAGE-MOUNTS.md`](STORAGE-MOUNTS.md)。

## 起服务（`cmd/runtime`，SQLite 容器运行时）

`cmd/runtime` 是自包含的 SQLite 多租户运行时（内核只绑定 `github.com/liustack/sqlite`），
**不使用 mount 模型**；它的 DSN 仍来自 `-dsn`/`KEEL_DSN`（必须是 `sqlite:<path>`；缺省为
`$KEEL_HOME/data/runtime.db`，`postgres://` 会在启动前被 `store.ErrBackendUnsupported` 拒绝），
与 `keel serve` 的存储配置是两条边界。

```bash
export KEEL_DSN='sqlite:/data/runtime.db'   # 或 -dsn sqlite:<path>
go build -o /tmp/keel-runtime ./cmd/runtime
GOMEMLIMIT=1610612736 /tmp/keel-runtime \
  -addr 127.0.0.1:13740 -cas /tmp/keel-cas \
  -streams 2200 -chunk-batch 1 -admit-rate 1200
```

- `-streams` 是总并发流上限；1000 会话需要 ≥1000（SSE）+ 图片流余量，建议 1600–2200。
- `-chunk-batch 1` ≈150KB/流；`2` 是 1Gbps 模式（查询减半）。
- `-bandwidth` 是全局出站字节/秒（0=不限）；生产按链路 85–90% 设。
- `-cas` 必须与上传目录一致，否则 >1MiB 的图读不出来。

## 发布产物与首次运行

每个平台只发布一个 `keel` 归档（Windows 为 zip），另有 `keel-web-<ver>.zip` 与
`SHA256SUMS.txt`。二进制内嵌压缩网页客户端、平台原生客户端（有则内嵌）与 SQLite 引擎；
没有 `keel-full` / `keel-lite` / `keel-pg-*`，也没有数据库运行时资产：

| 产物 | 构建 | 内容 |
|---|---|---|
| `keel-<ver>-<os>-<arch>` | `go build ./cmd/keel`（无 tag） | keel + README；web/native/client 由构建资产决定 |
| `keel-web-<ver>.zip` | web client | 独立网页客户端产物 |
| `SHA256SUMS.txt` | — | 所有资产的校验和 |

- **首次运行**：`keel start` 在 `$KEEL_HOME/data/keel.db` 建本地 SQLite mount；不下载
  PostgreSQL、不读 `KEEL_DSN`、不需要 `createdb` 或 setup token。
- **网页负载**：归档内嵌约 6.1 MiB 的 raw-only `web.tar.gz`（独立 `keel-web-<ver>.zip` 仍带
  raw + `.gz` + `.br`），启动时解到 `$KEEL_HOME/runtime/<version>/web`；不再内嵌未压缩网页树。
- **镜像**：`KEEL_UPDATE_MIRROR` / `KEEL_DOWNLOAD_MIRROR`（别名 `KEEL_GH_PROXY`）与
  `$KEEL_HOME/update.json`、`--mirror` 共用一套优先级，作用于 `keel update`；只有
  GitHub host 会被改写，校验和与归档都走镜像。明文 HTTP 仅限回环。
- **更新**：`keel update` 只选择单一 `keel` 资产。旧 `keel-full` / `keel-lite` 安装会
  收到明确错误，要求从 `keel` 归档重装；不会被静默换算变体。桌面端在
  **设置 → 关于 → 更新** 提供同一路径。
- **平台边界**：Windows 实机验收仍待完成，不能把交叉编译绿灯当成 Windows 验收。
- **历史**：v0.9.2 及更早是多变体发布（thin/full/lite + PG 运行时）；这些资产已退役，
  只保留在旧 Release 中，不再更新。

## SQLite 默认存储

默认发布只带 SQLite。`keel.toml` 用 `[storage] core_mount` 加 `[[storage.mounts]]` 选择
本地 mount；`keel serve --project` 与 `keel daemon` 使用同一份配置（没有单独的 lite
二进制）：

```toml
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/keel.db"          # 控制库
# tenants = "./data/tenants"     # 可选；默认 <path>.tenants
busy_timeout = "5s"
wal_limit = "64MiB"              # 0 关闭尺寸触发；也接受字节数或 KiB/MiB/GiB
synchronous = "NORMAL"           # FULL 用于掉电持久性
# fail_closed_on_sync_error = true
```

```bash
./keel serve --project .
./keel daemon --config ~/.keel/config.toml
```

- 控制库只有 `tenants`、路由目录、handoff 审计与迁移账本；每个租户一个文件在
  `tenants` 下，按需懒打开（默认 LRU 上限 16，busy handle 不会被驱逐）。
- 单进程模型：不要多进程共享同一 SQLite mount；跨进程 lease 需要 `postgres` mount。
- SQLite 数据、WAL 与在线 `.backup` 边界见 `docs/SQLITE.md`；mount 命名空间布局见
  `docs/STORAGE-MOUNTS.md`。

## 备份、恢复与故障排查

- **SQLite**：停进程后复制 control（`keel.db`）+ `keel.db.tenants/` + `keel.board.db` +
  `keel.superagent.db`；在线快照对每个文件执行 `sqlite3 <file> "PRAGMA
  wal_checkpoint(TRUNCATE);"` 后 `.backup`/`VACUUM INTO`。不要只复制主 `.db` 而漏掉
  WAL 或租户目录。
- **PostgreSQL mount（仅非 core）**：用外部 `pg_dump`/物理备份覆盖 board/superagent schema；core 只支持 SQLite，不能是 PostgreSQL mount；Keel 不提供跨引擎导出。
- **身份 anchor**：core 库与 `storage-identity.json`（项目默认 `.keel/`，`keel start`
  默认 `$KEEL_HOME/`）必须一起移动；只把库拷到新路径而 anchor 仍记旧位置会被身份检查
  拒绝。没有 anchor 的旧库（如旧 SQLite 控制库）是接管路径：以库内 `deployment_id` 为准
  补写 anchor，不换身份。唯一显式重置路径是
  `keel storage reset-core --project <dir> --yes`：先做一致性备份（`VACUUM INTO`，含
  anchor），再重建 `deployment_id` 并对齐当前 core mount/位置；bindings 与 revision 保留；
  PG core 配置加载即拒绝（core 只支持 SQLite；先外部 `pg_dump` 并换新 DSN）。
- **排障**：

| 现象 | 检查 |
|---|---|
| 启动报 core identity mismatch | anchor 与 core 库是否同一次部署；是否把 core 指到空库；需要时 `reset-core` |
| 启动报 mount 未配置但仍绑定 | 恢复该 mount，或 `keel storage bind <scope> <other>` 后重启 |
| board/superagent 数据“不见了” | 改绑不会搬数据；检查旧 mount 的 namespace 是否还在 |
| PG mount 不可达 | `dsn_env` 是否设置、网络/权限、`profile` 是否匹配；`keel storage test <mount>` |
| SQLite 写忙 | 单进程模型；不要多进程共享同一 SQLite mount；检查 `busy_timeout` |
| 旧配置启动失败 | 按错误里的 `[[storage.mounts]]` 示例改写；旧键不翻译 |

`keel storage engines|mounts|status|test|bind|bindings|reset-core` 与对应 HTTP API
（`/v1/storage/*`，SSE 在 `/v1/storage/events`）已落地；排障时先用这些命令，
配合启动日志、`keel doctor --project <dir>` 与直接检查文件/DSN。

## `keel daemon` 与监听器交接（0.7.1 起）

`keel daemon --config ~/.keel/config.toml` 按全局配置启动每个 `[[projects]]`：

```toml
[daemon]
restart = "on-failure"   # never | on-failure | always
log_dir = "~/.keel/logs" # 每项目日志；空 = 继承 stdio

[[projects]]
root = "/srv/keel/one"   # 含 keel.toml 的项目目录
isolate = true           # 受管子进程；省略/false = 进程内
```

- **监听器归 daemon 所有（`isolate = true`，Linux/macOS）**：daemon 只 bind 一次，
  通过带随机 token 的 Unix control socket 用 SCM_RIGHTS 把 listening descriptor 交给
  每个 child；child 崩溃/空闲重启不重新 bind、不丢端口。证据：child 被 `SIGKILL` 后
  0.184–0.195s 再次 ready（首个退避 100ms，1s SLO）。
- **Windows / 无 fd 传递平台 = bounded rebind**：daemon 返回 `rebind` 并关闭自己的
  listener，successor 在 Acquire 超时窗口内重试 `net.Listen` 同一地址；窗口内新连接被
  拒绝。这是文档化降级，不把「端口交接成功」写进证据。
- `isolate` 省略或 `false` 的项目在 daemon 进程内运行，各自 bind 自己的
  `server.addr`，不涉及 fd 传递。
- 同一地址/同一存储身份的两个 project 在启动前被拒绝（`ErrDuplicateProjectTopology`）；
  一个项目启动失败不影响其他项目；确定性配置错误（child exit 78）不重启，其余按
  `restart` 策略做有上限的指数退避。

## Windows 实机验收

Windows 发布只有一个 `keel.exe`（zip）；本地库在 `$KEEL_HOME\data\keel.db`，不需要
PostgreSQL 进程或 DSN。实机验收仍待完成，不能把交叉编译绿灯当成 Windows 验收。
`0.6.1` 修复了两个首启缺陷，`0.6.2` 修复了中文 `KEEL_HOME`（见下方排障）。

```powershell
# 1) 资产与版本
Get-FileHash .\keel-<ver>-windows-amd64.zip -Algorithm SHA256
Get-Content .\SHA256SUMS.txt | Select-String 'windows-amd64'
Expand-Archive .\keel-<ver>-windows-amd64.zip -DestinationPath .\keel -Force
.\keel\keel.exe version

# 2) 无参首启（等价双击）：首次会自动安装到 %LOCALAPPDATA%\Keel
$env:KEEL_DSN = $null; $env:KEEL_HOME = $null
Start-Process .\keel\keel.exe
# 等 ready 200；serving 127.0.0.1:13750，任务管理器里不应出现 postgres
for ($i=0; $i -lt 120; $i++) {
  try { if ((Invoke-WebRequest http://127.0.0.1:13750/v1/ready -UseBasicParsing).StatusCode -eq 200) { break } } catch {}
  Start-Sleep -Seconds 1
}
Invoke-WebRequest http://127.0.0.1:13750/v1/health -UseBasicParsing
Invoke-WebRequest http://127.0.0.1:13750/v1/ready -UseBasicParsing
Invoke-WebRequest http://127.0.0.1:13750/v1/capabilities -UseBasicParsing

# 3) 隔离数据目录（不污染默认安装）；先停上一实例，13750 必须空闲
Stop-Process -Name keel -ErrorAction SilentlyContinue
$env:KEEL_HOME = 'D:\Keel 验收 测试\home'
Start-Process .\keel\keel.exe

# 4) 重启持久化：停进程后再启动，确认会话/看板任务仍在
# 5) 看板：keel start 默认启用 board（issue #146），无需配置；显式关闭写在
#    ~/.keel/config.toml（$KEEL_HOME/config.toml）的 [modules.board] enabled = false。
#    需要独立 board mount 时用 [storage] mounts 的 keel.toml 启动 keel serve --project
Stop-Process -Name keel -ErrorAction SilentlyContinue
$env:KEEL_ADMIN_KEY = '<local-test-key>'       # 仅本机测试；不要写入公开材料
Start-Process .\keel\keel.exe -ArgumentList 'serve','--project','D:\Keel 验收 测试\project'
# 等 ready 200（同 step 2）；board 已默认开启。需要 sync 时再写 tenant 级 board.sync.enabled
$tenant = (Invoke-RestMethod http://127.0.0.1:13750/v1/auth/session).tenantId
Invoke-RestMethod -Method Put -Headers @{Authorization="Bearer $env:KEEL_ADMIN_KEY"} `
  -ContentType application/json `
  -Body '{"board":{"enabled":true,"sync":{"enabled":true}}}' `
  "http://127.0.0.1:13750/v1/tenants/$tenant/config"

# 6) 外部 PG mount 冒烟（可选）：在 keel.toml 加 postgres mount + dsn_env，
#    停进程、设置 DSN 环境变量后再启动，确认 /v1/ready 200 且数据在远端的 schema 内。

# 7) 自更新：keel.exe update --check
```

- Windows 无 code signing：浏览器下载的 zip 可能带 Mark-of-the-Web，SmartScreen 可能提示；
  `gh`/`curl` 下载通常不带 MOTW。记录实际提示，不要声称已签名。
- `keel start` 是前台控制台进程，同时是桌面产品的 **host**：服务、worker 与托盘客户端
  （`client\Keel.exe`）都归它管。没有原生客户端的构建才回退到浏览器。
- **桌面退出语义**（0.11.x 起，issue #75）：托盘「退出 Keel」= 产品完全退出。客户端先
  发 `POST /v1/runtime/shutdown`（`X-Keel-Desktop-Token` = 本次启动从环境拿到的能力值，
  `KEEL_DESKTOP_EXIT_TOKEN`，仅 loopback；该 token 就是本次启动的**产品退出权**，不是
  租户凭据，父环境里的残留值会在启动 native 客户端时剥除），host 顺序执行
  cancel serve → SSE 排水（3s）→ 停 worker → `http.Server.Shutdown`（10s）→ 通知 sweep drain（≤5s）→ 逆向关闭
  store/plugins。四个相位共用**一个总预算 63s**（3s + 10s + 5s + 45s；45s = product 10s +
  servicehost 10s + bash CloseWait 15s + 关键关闭预留 10s）。有 context 的 closers 只能
  花剩余预算；触发器在飞 fire 与游标写在预算内排水，到点抛弃并记录（AbandonedJoins + abandoned 告警）；bash job 的收尾（输出上传、workspace capture、终态写入）在预算内被有界取消
  与 join；真正卡死的 goroutine 记为抛弃（AbandonedJoins + abandoned 告警），不等待。
  强制 Close 后在途 HTTP handler 同样只在剩余预算内 join，到点记为 abandoned。store.Close
  （SQLite WAL checkpoint）是刻意例外：预算耗尽仍会执行，由预留 10s 与 supervisor 余量兜底。
  supervisor grace = 63s + 10s = 73s，**强制退出阈值是 73s grace，不是 63s 预算**；正常退出
  必定执行 store.Close 并以 0 退出，只有超出 73s grace 的真卡死才强制退出。Windows 用
  Job Object（KILL_ON_JOB_CLOSE）保证 WebView2 孙进程也一起退出；超时路径日志为
  desktop exit timeout action=force-terminate-process-tree 与 forced=true。
- 反过来同样成立：host 自己退出（Ctrl-C/SIGTERM、自更新重启、启动失败）会终止托盘客户端，
  不留「没有服务端的窗口」。
- **诊断残留进程**：host 日志按顺序记录 `desktop exit requested source=…`、
  `desktop exit step 1/3..3/3`、超时与 `desktop exit complete`；`source` 是
  `native-request`（客户端请求）、`native-exit`（观察到客户端退出）或 `serve-returned`。
  真机验收：托盘退出后 `tasklist | findstr /i "keel"` 为空，
  `netstat -ano | findstr 13750` 为空；立即重启可正常进入。
- `keel install` 只写 HKCU `Software\Classes\keel`、开始菜单快捷方式、`%LOCALAPPDATA%\Keel`，
  以及首次启动时解压的 `%USERPROFILE%\.keel\runtime\<version>`（或 `$KEEL_HOME\runtime\<version>`）；
  不触发 UAC；`keel uninstall --purge` 才删数据。
- Windows 下若 `KEEL_HOME` 含非 ASCII（如中文）路径，内嵌 runtime 会解到
  `%LOCALAPPDATA%\Keel\runtime\<version>`；数据库与 tenant 仍在 `$KEEL_HOME`。
  旧 PostgreSQL runtime 路径不再使用；启动日志会打印实际 runtime 路径。

### 首启排障

- **旧 `keel db` / `dev-pg` 相关命令报错**：`keel db`、`keel start --dsn`、
  `--no-auto-db`、`KEEL_NO_AUTO_DB` 已删除；本地库固定为 `$KEEL_HOME\data\keel.db`。
- **`/v1/ready` 503 `missing tables: runtime_instances, handoffs`**：旧版
  `keel serve` 没有应用 handoff schema；0.6.1 起在 kernel migrate 后调用
  `handoff.NewRegistry`（幂等，与 store/kernel 同 advisory lock）。健康 200 不等于
  ready 200，验收必须两者都查。

## Harness 产品进程（`keel serve`）

`cmd/runtime` 是多租户运行时（每请求 `X-Tenant-ID` + `KEEL_ADMIN_KEY`）；`keel serve` 是产品壳，
认证模型不同：**账号 + 密码**登录，机器客户端用绑定到具体 Bot 的 key。

```bash
export KEEL_SERVE_TENANT='<tenant-uuid>'            # 仅下面的 keel admin 默认值
export KEEL_SECRET_KEY='<32-byte base64/hex>'       # 会话 token/租户密钥签名
cat > keel.toml <<'TOML'
version = 1

[server]
addr = "127.0.0.1:13750"
auth = "required"
tenant = "<tenant-uuid>"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/keel.db"
TOML
keel admin bootstrap --project . --tenant "$KEEL_SERVE_TENANT"  # 空库首次；一次性 setup token
keel serve --project .
```

需要 PostgreSQL 时把 `[storage]` 换成一个外部 `postgres` mount（`dsn_env` 指向环境变量，
见本文开头），不要写回旧的 `[storage] backend/dsn_env`。`keel admin` 默认读
`KEEL_SERVE_TENANT`，存储也来自 `--project`（或全局配置），不再读 `KEEL_DSN`。

拓扑只来自分层配置（全局 `~/.keel/config.toml` < `keel.toml` < `keel.local.toml`）；
`keel serve`/`keel daemon` 不再接受 `--dsn/--tenant/--auth/--addr` 或 `KEEL_DSN` 等旧拓扑输入。
旧脚本可用临时兼容包装 `scripts/lib/keel-serve-compat.sh <keel-bin> serve <旧参数…>`，
实际迁移目标仍是 `--project` + `keel.toml`（`[assembly] file` 取代 `--config-file`）；
该包装仍生成旧 `[storage]` 键时只适合临时过渡，不能作为 mount 配置示例。

- 浏览器用 setup token 完成首个超管设置，设置即完成并直接进入；之后用户名/密码登录。CLI/管理员重置出的临时密码仍需先改密。
- CLI/TUI：`KEEL_ACCOUNT_USERNAME` + `KEEL_ACCOUNT_PASSWORD`（或 `--password-file`）；
  登录后每个请求带 `Authorization: Bearer keel_sess_...`，没有 CSRF 头。
- 机器客户端：`KEEL_AGENT_TOKEN=keel_bot_...`（绑定 `account_id + bot_id`，不能登录浏览器）。
- **Owner Bot 预置**：首次启动或首个超管 bootstrap 后，若存在完整默认模型，会自动创建
  `owner`（显示名 `Owner Bot`）及其独立 bot 账号、`Owner` 人设、Profile 与
  `tenant-admin` 权限组成员关系；它不是超管。无完整默认模型（含零配置 fake 模型）时不创建，
  配置模型后的下一次启动重试。Owner Bot 通过产品工具 `owner` 的
  `create_bot`/`create_team`/`list_bots`/`list_teams` 管理 roster；`create_bot` 默认不授
  任何权限，请求的权限必须是它自己已持有的子集，不能借新 Bot 提权。
  外部 agent 需要凭据时，用现有 Bot 页/CLI 签发它的 key，不会自动打印明文。
- `[server].auth required|local-only|off`：`required` 默认；`local-only` 仅回环，本机客户端
  以内置 local-admin 身份经 `POST /v1/auth/local-session` 进入（CLI/curl 必须带 `X-Keel-Local-Session: 1`，跨站请求 403 `local_session_preflight_required`）；显式退出/密码登录后匿名
  回环返回 401，刷新停留在登录门（带"以本机管理员继续"），不静默恢复；`off` 必须显式
  `[server].insecure = true`，公网拒绝启动。打包的 NSH 原生壳没有登录/退出登录：启动
  自动进入本机管理员，设置页只显示"本机管理员"；Web 页面保留登录门与退出/切换
  （#189；多窗口/多 Profile 评估见 `docs/MULTI-PROFILE.md`）。
- **零兼容**：`KEEL_SERVE_PASSWORD`、旧 cookie、旧 `api_keys`、旧 `agents`/`agent_teams` schema
  全部失效；启动会拒绝旧 schema 并给出重建指令，不提供迁移。升级即重新初始化账号与 Bot。

### 静态进程插件与动作任务（keel-plugin-runtime）

`[[plugins]]` 是编译期配置，不是发现：带 `executable` 的条目由 `keel serve` 通过
`pluginhost.Supervisor` 启动，内核只用 dial-only Session 调它。没有 PATH 查找、
`plugin.Open` 或运行时下载；共享库后缀直接拒绝。完整配置/契约见
[`docs/PLUGINS.md`](PLUGINS.md)。

```toml
[[plugins]]
id = "com.example.search"
version = "1.4.0"
executable = "/opt/keel/plugins/search"   # 绝对路径；相对路径按声明文件目录解析
capabilities = ["search.query", "search.index"]
args = ["--mode", "serve"]
data_namespace = "com.example.search"
env = { LOG_LEVEL = "info" }
```

启动与排障：

- 状态目录默认 `$KEEL_HOME/plugin-state`（可用 `KEEL_PLUGIN_STATE_DIR` 覆盖），
  并按 `<tenant>/<project-home-hash>` 分域；多项目守护进程不会共享
  socket/token/lock，`keel daemon` 预检会拒绝同一域的两个项目。内含每个插件的
  socket/token/lock 与 `plugin.log`；必须跨重启保留，内核重启才能重新 dial 存活
  子进程（PID 不变）。`KEEL_PLUGIN_*` 是 supervisor 保留命名空间，不能写进
  `env`。
- `GET /v1/plugins` 的 `static` 数组给出 `ready/state/pid/last_error`；只有
  handshake 成功的插件 `ready=true`。启动日志同样打印 ready/unroutable。
- 停止顺序：停止接受新 action → `Drain` 等待当前插件调用与落库（默认 10s 上限，
  超时才取消调用）→ 关闭 Session → `Stop` 子进程；`Stop` 仍失败时按 handshake PID
  兜底 kill。正常重启不需要手工 kill；崩溃后子进程若仍存活，新的 `keel serve`
  会先尝试 Attach（同一状态目录），失败才拉起新进程。
- 重试参数：`KEEL_PLUGIN_ACTION_MAX_ATTEMPTS`（默认 5）、`KEEL_PLUGIN_ACTION_LEASE`
  （默认 30s）、`KEEL_PLUGIN_ACTION_RENEW`（默认 10s）、
  `KEEL_PLUGIN_ACTION_CALL_TIMEOUT`（默认 30s）、`KEEL_PLUGIN_ACTION_POLL`
  （默认 250ms）。

动作任务（tenant 数据，PG / SQLite 同一状态机）：

```bash
# 入队（202 新建；200 表示幂等重放）
curl -sS -X POST "$BASE/v1/plugins/com.example.search/actions" \
  -H "X-Tenant-ID: $TENANT" -H "Content-Type: application/json" \
  -d '{"method":"search.index","capability":"search.index","payload":{"docId":"a1"},"idempotencyKey":"idx-a1","retrySafe":true}'

# 状态 / 未知结果结算
curl -sS "$BASE/v1/plugin-actions/<task-id>" -H "X-Tenant-ID: $TENANT"
curl -sS -X POST "$BASE/v1/plugin-actions/<task-id>/resolve" -H "X-Tenant-ID: $TENANT" -d '{}'
```

`unknown` 表示动作可能已执行。启动时 reclaimer 会把所有 `running`（即使租约
尚未到期）置为 `unknown`，之后周期 reclaim 只处理过期租约；`resolve` 读取插件自己的幂等记录：有记录 → 成功/失败；无记录且
`retrySafe=true` 且未超预算 → 回到 `pending`；否则失败为
`attempts_exhausted` / `outcome_unknown`。非幂等动作绝不会被自动重放。

### 决策面（审批/问句）的运维约束

decision（审批/问句）的 waiter、超时 timer 与逐题锁都在**进程内**；tasks 表里的
durable 行只用于**同进程崩溃重启恢复**（重启后重读行、重挂 deadline、继续作答）。

- **重启恢复可用**：`kill -9` / 进程重启后，未答决策仍在原 `open` 状态并可续答；
  已锁的题（含 `skipped`）保留。SQLite 与 PostgreSQL 语义一致。
- **单副本每会话**：同一 session 同一时刻必须只由一个副本服务。多副本部署沿用
  PG 单主 + 无状态 + 租约模型（租约把 session 固定到一个副本），决策面属于
  「单副本每会话」；**跨副本并发作答不在支持范围**——`store.SaveTask` 是整行
  UPDATE，没有 CAS，两处同时作答会丢题。
- 若将来需要跨副本共享作答，需另立 change（DB 层原子读-合并-写 + 跨进程唤醒），
  不要靠调大副本数解决。

### Board（keel-board v0.2.0）

> `keel serve` 只从 `[modules.board]` 读取 board 拓扑；旧的 `KEEL_BOARD_*`
> 环境变量会被直接拒绝。board 模块已接线（完整 SQLite 图见 `docs/SQLITE.md`）。

`keel serve` 启动时在同一个进程内挂载 board 表面（`github.com/jixoai/keel-board@v0.2.0`，
commit `7813e4da67234920fb710f60fec76b5221513d7a`，tag `v0.2.0`）。board 是独立授权面：
`board.read/write/manage` + 频道 `resource_relations`，不经过 keel 的 `accessgate` 矩阵。

**开关与存储**

board 的部署拓扑只来自项目 `keel.toml`（local overlay 可覆盖）；`keel serve` 不读任何
`KEEL_BOARD_*` 变量，设置了会被 CLI 拒绝。

```toml
[modules.board]
# 默认开启（issue #146）：/v1/board/* 与 /webhooks/* 默认挂载；只有显式 false
# 才让它们返回 404 board_disabled。未声明 [modules.board] 的旧文档升级后同样开启。
enabled = true
# channel_scan = "5m"             # 可选；频道 owner 关系修复间隔；负值只跑启动扫描
# file_hosts = ["files.slack.com"]        # 可选；入站文件/链接允许的 host，空=全部拒绝
# provider_hosts = ["gateway.internal"]  # 可选；自定义平台 API endpoint 的 HTTPS host 白名单
# max_file_bytes = 26214400       # 可选；单文件上限（默认 50 MiB）
# max_files = 10                  # 可选；单条消息文件数
# max_links = 10                  # 可选；单条消息链接数
# max_webhook_bytes = 1048576     # 可选；webhook body 上限
# file_timeout = "10s"            # 可选；单个入站文件下载超时
```

board 的存储不再来自 `[modules.board]` 的 backend/dsn_env/schema/sqlite_path（这些是破坏性
删除的旧键）。board 是 `board` 命名空间，默认跟随 core mount；需要独立文件/schema 时声明
另一个 mount，再用 `keel storage bind board <mount>` 改绑：

```toml
[[storage.mounts]]
name = "board-pg"
engine = "postgres"
dsn_env = "BOARD_DSN"
schema = "keel_board"
profile = "cluster"
[storage.mounts.namespaces]
board = "keel_board"              # 接管旧 board schema 时才需要；默认 keel_board
```

```bash
keel storage bind board board-pg
# 输出 restart_required=true；改绑只改变下次启动打开的命名空间，不搬数据
```

绑定存 core store 的 `storage_bindings` 表（带全局 revision 的 CAS 写入），
`keel storage bindings` 与 `PUT /v1/storage/bindings` 读/写同一矩阵；`namespaces.board`
只用于接管旧文件/旧 schema，不是绑定。

`KEEL_SECRET_KEY` 仍是进程环境 secret（sync 凭据必需；缺失时 credential=missing，sync fail closed）。

- 启动幂等执行 board 的 `board_*` 迁移（core / sync / automation / audit RLS）。
- **RLS 双设置边界**：keel 既有表用 `app.tenant_id`；board 表用 `keel.tenant_id`，且
  **不**注册进 keel 的 `rlsTenantTables`。两套 policy 不互相覆盖；board 查询由 board 自己的
  连接设置 tenant，未设置时匹配零行（fail closed）。keel 侧的 sync entry 配置表
  `board_tenant_sync_entries` 与附件映射 `board_tenant_blob_keys` 属于 board storage
  namespace（独立 schema/文件），使用 keel 的 `app.tenant_id` policy + operator bypass；
  它们不再属于 core catalog，也不在 core 的 `rlsTenantTables` 中。PostgreSQL 下
  `namespaces.board` 不能指向 `public`/`pg_catalog`/`information_schema`/`pg_toast`
  （<=63 字节）；board 备份/授权必须包含该 schema
  （`pg_dump -n keel_board`，并授予 board 角色该 schema 的 USAGE/CREATE 与
  DML；namespace 会为 `keel_app` 安装同一套 SELECT/INSERT/UPDATE/DELETE + RLS 策略）。
  `disable_rls = true` 时 board 配置 namespace 跳过策略安装并报告 `RowLevelSecurity=false`。
- board 的 DSN 建议使用**非超级用户**角色（拥有 board 表即可；`FORCE RLS` 对 owner 生效，
  超级用户/`BYPASSRLS` 总是绕过 RLS）。`keel serve` 启动时会检查该角色并 warn（不阻断）。
- **SQLite（单进程）**：SQLite mount 内 board 使用 `<control>.board.db`，文件 0600、
  WAL/`synchronous=FULL`、`BEGIN IMMEDIATE`，每条语句显式带 `tenant_id`（SQLite 无 RLS）。
  单进程模型的跨进程 lease 由 mount profile 约束；多副本/跨进程租约使用 `postgres` mount。
  单一 `keel` 二进制无条件链接 SQLite store 与 board adapter，没有存储构建 tag，也不存在
  单独的 board/lite 分发。
- **SQLite 数据边界**：SQLite 承载 board 域数据（event log、sync 队列、audit、
  automation）与 board storage namespace 的配置表（`board_tenant_sync_entries` /
  `board_tenant_blob_keys`）。附件字节仍走 keel blob store；凭据仍在 keel 的
  `tenant_secrets`。
- **SQLite 备份/checkpoint**：运行中优先 `sqlite3 keel.board.db ".backup '/backup/keel.board.db'"` 或
  `VACUUM INTO`；冷备先停进程，再复制文件（若残留 `-wal`/`-shm`，三者一起复制）。
  目录用 0700、文件 0600；不要对 live 数据库裸 `cp`。完整说明见 board v0.2.0
  `docs/SQLITE.md` 的 “WAL, durability, backup” 一节：
  <https://github.com/jixoai/keel-board/blob/v0.2.0/docs/SQLITE.md#wal-durability-backup>。
- 镜像/Dockerfile 只构建 `cmd/runtime`，**不含 board**。生产 board 入口是 `keel serve`
  （默认开启；显式 `[modules.board] enabled = false` 才关闭）；若要让 runtime 也提供
  board，需要另一条接入 lane。
  `scripts/binary-size.sh` 按依赖变更门禁 `cmd/keel`/`cmd/runtime` 的增长（默认 128 KiB
  预算），单一 `keel` 构建已包含 SQLite/board，不再单列 lite 预算。
- 跨租户：HTTP 侧 tenant 只来自登录 principal（不读 header/path），A 租户读不到 B 的行；
  数据库侧见 `internal/boardintegration` 的 RLS 测试（restricted role + unset tenant）。

**Phase 2 契约（keel 挂载层，board 模块未改）**

- `GET /v1/board/me`：当前 actor / account / bot、`tenant`、`can.board.{read,write,manage}`、
  可读频道的 `channels{path:{read,write,manage}}`。未认证 401；跨租户只看到本租户（tenant
  来自登录 principal，不读 header/path）；board 关闭时和其他路由一样 404 `board_disabled`。
- `TaskView.moves[]` 是 UI 的唯一动作来源。挂载层按 board 状态、owner/for/claim、当前 actor
  和频道关系推导，不写 `permission.denied`：
  - `ready`：`claim`（`for` 为空或匹配当前 actor，需 `board.write`+频道 editor）；owner/manage
    另有 `block`/`assign`/`needs`/`cancel`。
  - `claimed`（租约有效）：holder 有 `renew`/`release`/`complete`/`fail`/`block`；owner/manage
    有 `assign`/`cancel`（board 的 claim 围栏拒绝 owner 在活 claim 上 `block`）。
  - `blocked`：owner/manage 有 `unblock`/`assign`/`needs`/`cancel`；`failed`：owner/manage 有
    `reopen`/`cancel`；`waiting`：owner/manage 有 `assign`/`needs`/`cancel`。
  - 任何非归档、可写频道都有 `reply`（需频道 editor）。租约过期的 claim 按 `ready` 处理，
    不再提供 token 动作。
  - `archived=true`：`moves=[]`。命令桥已在 change keel-plugin-split 删除，board 不再把
    动作回呼 supervisor；superagent 的 ticket 是唯一真值，board 任务由 `keel.superagent`
    插件的只写投影维护。
  - `takeover`、`release.force`、`answer` 在当前 board v0.2.0/keel 没有后端端点，**不**谎报。
- `archived` 来自 `board.archived=true` 标签（客户端不能写 `board.*`）；归档 Ticket
  导入为只读历史任务。`copies` 暂不提供：board v0.2.0 的 message view 只有
  `undelivered`，没有 task-level 成功副本列表，mount 层不伪造空数组。
- `/v1/board/sync/entries|status` 保留 board 形状，合并 keel 的凭据状态
  （`configured`→`valid`，`missing`/`invalid`→`invalid`，keel 无该 entry→`unknown`）；
  board v0.2.0 的 sync status 提供 `targets[].lag`/`oldestPendingAgeSeconds`/`failures24h`，
  缺失字段保留 `null`（明确未知），不伪造 0 或空数组。
- 改写只作用于上述路由的 2xx JSON 响应；SSE、错误状态/错误体、内容类型保持不变。
  SSE 帧按 board 事件契约**不带** `moves`；客户端合并任务事件时需保留已有 `moves` 或重新读取
  任务，否则事件后的卡片会退回只读。

**tenant 开关与 sync entries**

```json
// tenant 配置文档（keel admin 的 config，或 st.SetTenantConfig）
{"board":{"enabled":true,"sync":{"enabled":true}}}
```

- **route 前置条件（fail closed）**：`routes` 里每个 board channel 必须已经存在，并且
  在自身或任一祖先路径上有至少一条 `resource_type=board_channel` 的关系（与 board 的
  最近祖先继承一致）；否则
  `POST/PATCH /v1/board/sync/entries` 返回 400，提示先 `POST /v1/board/channels`
  （创建者自动成为 owner）或走孤儿频道认领。boot 时历史 entry 也做同一校验：不合格的
  entry 在 board sync store 停用、日志给出原因、不启动 worker，进程继续启动。
- `board.enabled=false`：`/v1/board/*` 全部 404 `board_disabled`；`/webhooks/*` 同样 404 且
  不读 body、不写 inbox。`board.sync.enabled=false`：核心 board 可用；`GET /v1/board/sync/status`
  与 `POST /v1/board/sync/enabled` 保持可用，其余 sync/sources/webhook/bridge 返回 404 `sync_disabled`。
- 开关按请求读取（5s 缓存）。`POST /v1/board/sync/enabled` 需 `board.manage`，body 严格为 `{"enabled":true|false}`
  （未知字段/尾随 JSON 400），幂等写入并失效缓存，不重启生效；structurally pending 的 entry 仍按其修复/重启语义恢复。
- sync entry 固定属于部署租户（`[server].tenant`）：`/webhooks/{key}` 没有 tenant 段，
  其他租户的 manage 调用在管理路由上返回 404，避免存下永远收不到平台事件的 entry。
- entry 只存 `secret_ref`（role → tenant secret 名称）；secret 值用
  `PUT /v1/settings/secrets/{name}`（需 `secret.write`）或 `tenant_secrets` 存储，绝不写入
  entry 行、日志、响应、指标或审计。

```json
// POST /v1/board/sync/entries（board.manage + secret.write）
{
  "key": "slack", "platform": "slack", "enabled": true,
  "secretRef": {"signingSecret": "SLACK_SIGNING", "botToken": "SLACK_BOT_TOKEN"},
  "settings": {"botUserId": "U123", "botId": "B123", "apiBaseUrl": "https://slack.com/api"},
  "routes": {"C0123": "support"},
  "startChannels": ["C0123"]
}
```

- PATCH `/v1/board/sync/entries/{key}` 接受 `enabled` / `secretRef` / `settings` / `routes` /
  `startChannels`。`enabled:false` 永远允许（即使 route 频道已被删除/撤权）；
  `enabled:true` 或 `routes` 变化会重新校验 route。凭据/settings/platform 变更可先保存，
  但 entry 保持 pending/disabled 直到重启，boot 会再次校验 route。启停即时生效；创建、凭据
  轮换、settings/routes/startChannels 变更需要重启，变更期间 entry 在 board sync store 中
  停用（安全失败，旧凭据不会继续服务），响应 `restartRequired:true`。
- `enabled:false` 的 entry 可作为安全 staging，允许 `routes` 指向尚未创建的频道；启用时
  （`enabled:true`）再返回 400 要求先创建/授权频道。
- `GET /v1/board/sync/credentials`（board.manage）返回每个 entry 的
  `configured|missing|invalid`；`GET /metrics` 的 `board_sync_credential_status{key,status}`
  同口径。凭据只报状态，不含值或密文。entry 同时返回 `restartRequired`：凭据本身可能已是
  configured，但本进程仍持有旧 provider 时它明确标为待重启，而不是假装已生效。
- `platform` 支持 `slack` / `github` / `linear` / `chatsdk`；GitHub 需 `repos`（入站）与
  `writeRepos`（出站，空=不写），Linear 需 `botUserId` + `teamKeys`，chatsdk 需
  `settings.platform`、`bridgeUrl`、`selfIds` 与 `secretRef.bridgeSecret`。

**权限**

- `board.read` → 频道 viewer；`board.write` → 频道 editor；`board.manage` → tenant 级管理
  （sync entries/audit/projection；`channel="*"`）。频道 owner 关系允许任务 owner 操作。
- 最近祖先继承：先查精确路径，再逐级向上；某一层对调用者有任意关系即生效（显式 viewer
  可收窄父级 editor）。
- 创建频道（`POST /v1/board/channels`）成功 201 后，adapter 立即写创建者的 `owner` 关系；
  隐式子频道（父频道 editor 下 `POST /messages`/`/tasks` 首次出现）也在 201 后写。
- **孤儿频道认领**：对已存在但**自身、整条祖先路径和所有后代路径都零 relation** 的频道，
  `board.manage`（tenant/all scope）调用 `POST /v1/board/channels` 返回 200，并补写调用者
  owner；自身/祖先/后代已有 relation 时保持现状，不会借该路径夺取继承 ACL，也不会让父频道
  owner 通过祖先继承覆盖已有精确 relation 的子频道。board.write 调用者对无关系频道仍 404
  （不能探测存在性）。
  **正式偏离 design §11.2 的“同一事务”**：board 模块与 keel 关系表不能共享事务，因此
  owner 写入是非原子的；启动与周期扫描按 `channel.created` 和每个频道最早的
  `message.posted` root 补偿（崩溃窗口可用测试复现）。
- 已知风险：未来 Phase 2 的频道 ACL 撤销后，上述 reconciler 会按历史创建事件重新补授
  owner；Phase 2 必须增加 revocation marker（或改为显式 owner 管理），否则撤销不持久。
- 权限拒绝写 `auth_events`（`permission.denied`），detail 只有 key/relation/scope，不含正文；
  私有频道的未授权读/写同样先记审计，再向调用者返回 404。

**API / SSE**

- Base `/v1/board`；沿用 keel 登录 bearer 与 Bot key；没有 CSRF 头。
- `GET /v1/board/events`：SSE；`Last-Event-ID` 优先于 `after`；adapter 每 15s 发 `: ping`，
  55s 主动断开由客户端带游标重连；无权事件不下发内容。
- 同步：`GET /v1/board/sync/entries|entries/{key}/status|status|inbox|outbox/failures|threads`
  与 `GET /v1/board/sources/{key}/read|join` 需要 `board.manage`；entry 创建/启停/轮换见上。
  平台 webhook `POST /webhooks/{key}` 不走会话认证，由 provider 验签；未配置 entry 时
  不读取 body、不落库（pre-auth unknown key）。Chat SDK bridge
  `POST /v1/board/sync/bridge/{key}/events` 同样绕过会话，用 HMAC v1 + 5 分钟 nonce 窗口。
- 时间线：`keel serve` 启动时固定每个 owned entry 的 board cursor（`PrepareSync`），然后启动
  board 事件订阅、每 entry 的 inbound/outbound worker、watcher/schedule worker；worker 全在
  serve context 下，退出时停止并等待。

**superagent 镜像 / 命令桥（Phase 1 11.x）**

```jsonc
// tenant 文档（PUT /v1/tenants/{id}/config 的 config 字段）
{
  "board": {
    "superagent": {
      "mirror": true,          // 默认 false：关闭时完全 no-op
      "bridge": true,          // 默认 false：board 动作先调 supervisor
      "channel": "superagent"  // 默认 superagent；非法路径导致该 adapter fail closed
    }
  }
}
```

```bash
export KEEL_SECRET_KEY='…'     # 必填；缺失时 board 投影 fail closed（不写、不 claim）
```

- superagent storage namespace：默认跟随 core mount。SQLite mount 内使用
  `<control>.superagent.db`，PostgreSQL mount 内默认 schema `keel_superagent`；接管旧
  schema/文件时用 `[storage.mounts.namespaces] superagent = "..."`，需要独立 mount 时用
  `keel storage bind superagent <mount>` 改绑。同一 mount 内
  superagent 不能与 core/board 指向同一文件/schema；PostgreSQL schema 不能是
  public/pg_catalog/information_schema/pg_toast（<=63 字节）。备份/授权同样要覆盖该
  schema；`disable_rls = true` 时跳过策略安装。`[modules.superagent] schema/sqlite_path`
  是破坏性删除的旧键，不再读取。
- 插件边界：`keel.board` 拥有 task/channel/thread 与 board 存储，暴露
  `boardplugin.Service`；`keel.superagent` 声明 `requires: [board]`，自有 storage
  namespace 承载 `superagent_*` 表与 `superagent_board_links`（不再借用宿主
  `ControlDB()`），board 缺失/禁用时 `PENDING`。旧镜像/命令桥已删除
  （破坏性变更），互不 import 由 `internal/architecture` 门禁守住。
- 方向：superagent → board 只写投影 + board task → ticket 导入。Ticket→任务线程、
  Assignment→claim（lease 900s，按 assignment 心跳续期）、Attention→blocked
  （`needs_input`/`awaiting_approval`）、report→回复；可执行的 board 任务经 board 服务导入为
  ticket，再由常规 dispatch 创建带 worker session 的 assignment（不写无 session 的 open
  assignment）。superagent namespace 中的 `superagent_*` 始终是真值，适配器只追加
  board 事件。
- 幂等：`superagent_board_links` 的 `(tenant, source, source_id, kind)` 唯一；重复同步/重启
  复用同一 task/回复；report_id / attention_id 是回复幂等键；claim token 由
  `HMAC-SHA256(KEEL_SECRET_KEY, "board-claim:v1:<tenant>:<assignment>:<session>")` 派生，服务端只存 hash。
- 只读：投影线程/消息写 `noSync`，统一 GitHub sync 不会二次回写；旧 `/superagent` 看板与
  `/v1/superagent` 只读/运营 API 已删除（破坏性变更，旧脚本归档在
  `scripts/archive/retired-superagent/`），board 队列/线程是唯一任务面。
- 命令桥已删除：board 上的 claim/complete/fail/block/unblock/assign/cancel 只改 board，
  不再回呼 supervisor；superagent 运营 API（resume/stop/answer）仍走 `task.write` 授权。
- 运营组：投影对 `tenant-admin` 与 `bot-operator` 写 channel 的 `owner` 关系；
  `bot-operator` 预设同时带 `board.read`/`board.write`（team scope），因此默认运营组成员
  可以 claim/complete/block；没有该频道关系的 board.write 用户仍 404。`board.manage`
  （sync entries 等）不在 `bot-operator` 预设内。
- 验收：`KEEL_TEST_DSN='postgres://…' go test ./internal/superagentplugin/ ./internal/superagentstore/ ./internal/boardplugin/ -v` 与
  `go test ./internal/pluginruntime/ ./internal/pluginstore/...`。

**验收 / 排障**

```bash
# board 适配 + sync/secret 管理（真实 PG；KEEL_TEST_DSN 指向专用库）
KEEL_TEST_DSN='postgres://…' go test ./internal/boardintegration/ -v
KEEL_TEST_DSN='postgres://…' go test -race ./internal/boardintegration/
KEEL_TEST_DSN='postgres://…' go test ./internal/boardintegration/ -run TestBoardStoreRLSUsesTenantSetting -v
# Phase 2 契约：/me、moves 矩阵、归档导入、sync 凭据合并
KEEL_TEST_DSN='postgres://…' go test ./internal/boardintegration/ -run 'TestBoardMe|TestTaskMoves|TestBoardJSON|TestSyncEntriesMerge' -v
KEEL_TEST_DSN='postgres://…' go test ./internal/superagentplugin/ -run TestBoardTaskToTicketToBoardWriteback -v
go test ./internal/access/ ./internal/accessgate/ ./cmd/keel/
scripts/binary-size.sh --base 6ee7fe3

# 全量 + E2E（fake Slack/GitHub/Linear/Chat SDK bridge + superagent 命令桥；
# 生成 HTML 报告；含 fresh-channel 400/201/导入、board_disabled、supervisor
# timeout/5xx/retry、频道级授权拒绝等步骤）
# 插件 E2E 是 internal/superagentplugin 的 PG 测试（两轮 Writer SyncOnce + Import）。
KEEL_TEST_DSN='postgres://…' go test ./internal/superagentplugin/ -run TestBoardTaskToTicketToBoardWriteback -v

# Phase 2 最终门禁：独占全量 TUI、全量 Go、UI 截图/五态 HTML、文件覆盖表；
# 需要干净 tracked worktree，输出 evidence/phase-2-gates.md + phase-2-pin.txt。
KEEL_TEST_DSN='postgres://…' scripts/board-phase2-gates.sh
```

- **Phase 2 任务面 UI**：nsh `/board`（web/TUI 同源）是唯一任务面；旧 `/superagent` 页面、
  只读数据源与 `/v1/superagent` 只读/运营 API 已删除，旧脚本在
  `scripts/archive/retired-superagent/`。`targets`/可测量 lag/24h 失败计数由 board v0.2.0
  提供；字段缺失时 UI 显示“未知”（见 change 的 `DISPOSITION.md`），不伪造成功。

- `GET /metrics` 同时输出 `board_*`（事件数、append 延迟、live claims、SSE 连接/滞后、
  sync 深度/失败、`board_sync_credential_status`）；标签只有 kind/key/platform/status，
  不含 tenant/消息 ID/secret。
- `GET /v1/board/admin/audit?limit=`（`board.manage`）读最近运维审计；领域审计在
  `board_events`，两者都不含 secret/正文。entry 生命周期另写
  `sync.entry.created|updated`（仅 key/platform/status/revision）。
- v0.2.0 SSE 对不可见事件写 `id:` 空帧（游标前进、不泄露内容），`Last-Event-ID` 优先于
  `after`；`last` 只重放可见事件。
- 已知接口缺口（v0.2.0）：board 无 `GET /me`（用 `/actors` 或消息 author 投影）；
  board 模块没有 entry POST/PATCH（keel 在挂载层补齐，未改 board 仓库）。
- 轮换/创建/路由变更的运行期语义是“持久化 + 停用 + 重启装载”，不是热替换：本进程的
  provider 仍持有旧凭据，keel 主动停用 board sync row 使 webhook 无副作用；重启后按新
  `secret_ref` 重建 provider。启停是即时的；禁用时已排队的 outbox 在重启/重新启用后继续。
- 自定义 `apiBaseUrl`/`bridgeUrl` 只接受 loopback、平台官方 host 或
  `modules.board.provider_hosts` 中的 HTTPS host；请求体不能把平台 token 指向任意公网地址。
- 每个进程每 5s（`SyncMonitorInterval`）读取 tenant flags、durable entry 和凭据指纹：
  `board.enabled`/`board.sync.enabled` 关闭、entry 被停用、配置 revision 文档变化、或同名
  secret 被改写/删除时，inbound/outbound worker、board root-start 和 automation watcher
  都会暂停；重新打开 flags 后恢复。多副本共享同一 durable row，因此任一副本做出的停用/
  轮换会在一个监控周期内被其他副本观察，不依赖请求落在哪台。
- webhook、Chat SDK bridge、`POST /sync/threads`（attach）与 `GET /sources/{key}/read|join`
  在进入 board 处理前都做同一 durable 检查：disabled/缺失返回 404 `sync_disabled`，配置或
  凭据与启动快照不一致返回 503 `sync_pending_restart`；旧 provider 不可能通过这些路径
  继续工作。

## 遥测导出插件（`keel.telemetry`）

遥测是**默认关闭**的可选插件；配置 OTLP endpoint 不会自动出网。

```yaml
# tenant 文档（stored admin document；config.toml 不覆盖 telemetry）
telemetry:
  adapter: otlp                 # memory | none | otlp
  endpoint: https://collector.example:4318
  headers: { Authorization: "secret:OTLP_TOKEN" }  # 只允许 secret: 引用
  serviceName: keel
  signals: [traces, metrics]    # 省略=traces+metrics；logs 需显式开启
  sampleRatio: 1.0              # 0 只停 traces
  logRatio: 1.0                 # error 日志不受比例影响
  logMinLevel: info
```

启用（必须走 durable 审批；问题文本会展示 exporter/signals/endpoint host/采样/header 名）：

```bash
# 1) 打开审批问题
curl -sS -X POST "$KEEL_URL/v1/plugins/keel.telemetry/enable" \
  -H "X-Tenant-ID: $TENANT" -H "X-Keel-Actor: $USER" | tee /tmp/ask.json
# 2) 由持 plugin.lifecycle.enable 的人回答 allow（走 /v1/plugins/approvals/{decisionId}）
# 3) 带 decisionId 重放 enable
curl -sS -X POST "$KEEL_URL/v1/plugins/keel.telemetry/enable" \
  -H "X-Tenant-ID: $TENANT" -H 'Content-Type: application/json' \
  -d "{\"decisionId\":\"$(jq -r .decision.decisionId /tmp/ask.json)\"}"
# 状态（plugin.read）
curl -sS "$KEEL_URL/v1/telemetry/status" -H "X-Tenant-ID: $TENANT" | jq .
```

排障口径：

- `state=plugin_disabled`：插件未启用，配置是惰性的，零出网。
- `state=inactive`：插件已启用但 adapter 为 none/memory，无 exporter（合法）。
- `state=failed`：endpoint 非法、header 不是 `secret:` 引用或 secret 缺失；修复配置后重新
  enable，无需重启进程。`reason` 是字段级原因（不含 header 值/secret 名称）。明文 `http`
  endpoint 只接受 `localhost`、回环或私网 IP 字面量（内网 DNS 名请用 https）；redirect 不跟随。
- `state=degraded` + `lastErrorClass=http_5xx|http_429|timeout|network`：collector 不可用，
  队列满会丢最旧并在 `dropped` 计数；run/tool 不受影响。恢复后熔断半开自动探测。
- `metricSeriesDropped`：指标名未注册或 series 超过每族 1,000 / 全局 5,000；不是进程故障。
- 停用：`POST /v1/plugins/keel.telemetry/disable`，先注销 exporter 再 5s 有界 flush；
  bundled 插件不可卸载（409 `ErrPluginBundled`）。
- 关机：5s flush 期限内尽力导出；超时记录 `dropped` 后退出。没有持久队列：进程被 `kill -9`
  时未确认/未发出的批次直接丢失，重启不会重放；同一存活 exporter 的“已发送但响应丢失”重试
  可能让 collector 收到同一批次两次，collector 侧应按 (traceId, spanId) 幂等。
  这不是跨重启的 at-least-once（重启不补发），文档按 at-most-once across restart 执行。
- 配置变更审计：telemetry 配置从 tenant 文档读取，在下一次插件 Start（enable/重启）应用并写
  `configure` 审计；`PUT /v1/tenants/{id}/config` 本身是管理员文档写入，不逐字段写 telemetry
  审计。`configured=false` 表示租户完全没有 telemetry 段。
- 旧 `KEEL_TELEMETRY=memory` 仍只启用内存 recorder；OTLP 是否出网只取决于插件是否启用。

## 租户 provisioning

`POST /v1/tenants` 是管理员操作，必须带 `Authorization: Bearer <KEEL_ADMIN_KEY>`。
未配置 `KEEL_ADMIN_KEY` 时管理员 API 整体关闭（503）；缺少/错误 key 返回 401。
`X-Tenant-ID` 只指定新租户的 id，不是身份凭证。

```bash
export KEEL_ADMIN_KEY='<admin key>'
TENANT=$(uuidgen | tr '[:upper:]' '[:lower:]')
curl -sf -X POST http://127.0.0.1:13740/v1/tenants \
  -H "Authorization: Bearer $KEEL_ADMIN_KEY" \
  -H "X-Tenant-ID: $TENANT" -H 'Content-Type: application/json' \
  -d '{"name":"tenant-a"}'
```

## 准入额度归还的已知取舍（陈旧释放可能瞬时超额）

`internal/kernel/lease.go` 的 `Finish` 与 `Release` 都用 `defer k.releaseAdmission(...)`
**无条件**归还租户 run 并发槽位（`internal/quota/limits.go` 的 `ReleaseRun`，计数钳在 0）。
这是「宁可瞬时超额，不永久饿死」的既定取舍，不是 bug：

- **现象**：旧 owner 的租约已被接管（过期/换班），新 owner 已持租并占用槽位；旧 owner
  此时才 Finish/Release，会给同一租户的 `active` 再减一。若紧接着有新 claim，`active`
  会低于真实在跑 run 数，`runConcurrency` 可被瞬时突破——上限＝在途陈旧 attempt 数
  （每个 attempt 只归还一次，`ReleaseRun` 在 0 处钳住，不会负溢出）。
- **取舍理由**：归还不能依赖 store 结果。陈旧、被 fencing 拒绝、store 报错的结算也必须
  释放本进程占用的槽位；否则崩溃重试/接管/放弃路径会把租户额度永久占死，后续 run 饿死
  （`internal/agent/worker.go` 的 abandon 路径也依赖这一点）。
- **影响面**：配额是**进程内**计数（重启归零），只影响本 runtime 的准入瞬时值；不影响
  租约/fencing/事件账本的持久正确性。要严格不超额得把租约计数放到数据库侧（跨进程
  权威），属后续加固，不在当前实现内。

运维口径：同租户短时在跑 run 数高于 `runConcurrency` 属预期窗口；真正的泄漏特征是
`active` 长期不回落且没有对应的在跑 run。

## MCP OAuth

MCP `oauth` 配置项的交互式授权、刷新与凭据存储。**fail-closed**：缺少必需配置时
相关功能直接关闭/返回 503，不会落明文，也不会回退到隐式共享租户。

```bash
export KEEL_SECRET_KEY='<32 字节 key 的 base64 或 hex>'   # 必填；不接受裸 32 字符口令
export KEEL_MCP_OAUTH_TENANT='<tenant uuid>'              # 必填；缺失则整个 OAuth 关闭
export KEEL_MCP_OAUTH_CALLBACK_URL='https://<host>/v1/mcp/callback'  # 必填；sign-in 端点开关
export KEEL_ADMIN_KEY='<admin key>'                       # 必填；sign-in 起点鉴权
# 可选
export KEEL_MCP_OAUTH_METADATA_BASE_URL='https://<host>/oauth'  # CIMD 文档基址；不设则 auto→DCR
export KEEL_MCP_OAUTH_ALLOWED_HOSTS='app.example,app2.example' # 仅在未设 CALLBACK_URL 时用于派生 Host
export KEEL_MCP_OAUTH_ALLOW_LOOPBACK=1                    # 仅本地 CLI helper；生产勿开
```

接口：

- `POST /v1/mcp/servers/{name}/signin`：`X-Tenant-ID` + `X-Admin-Key`（或
  `Authorization: Bearer`）；返回 `authorizationUrl` / `state` / `expiresAt`；
  已有可刷新 grant 时返回 `kind=authorized`。
- `GET /v1/mcp/callback`：浏览器回调（tenant/server/state 编码在 redirect URI 查询中，
  state 为 capability）；成功后自动重连目标 server。
- `POST /v1/mcp/callback`：宿主用 `{server, code, state, iss}` 或
  `{server, redirectUrl}`（粘贴地址）完成；重复回调幂等，进行中返回 409。

安全约束：凭据 AES-256-GCM（AAD=tenant+server，信封含版本与 key id），日志/错误对
token/verifier/client_secret 脱敏；OAuth 模式要求 MCP URL 为 https（仅 loopback 允许
http）；发现/注册/令牌请求走拒绝私网/回环的 SSRF 客户端；刷新锁使用独立连接池上的
PostgreSQL advisory lock（主池再小也不会死锁）。

运维口径：

- **pending 清理**：runtime 启动时立即清理一次 `mcp_oauth_pending`，之后每 10 分钟
  清理「已消费（终态）」与「已过期」且超过 1 小时保留窗口的行；未过期且未消费的浏览器
  步骤保留（回调仍需 `state` capability）。
- **锁池预算**：刷新锁池与主池物理隔离、按需建连（`MinConns=0`）、上限
  `store.Config.MCPOAuthLockConns`（默认 4）；锁连接 `statement_timeout=0`，等待由
  `lock_timeout`（默认 30s）约束。主池默认 24，连接总预算 = 主池 + 锁池。
- **challenge 可见性**：MCP server 返回 401 challenge 时 runtime 记录
  `mcp oauth challenge` 日志（server/error/scope/resource metadata URL），不记录 token。

## 测试

```bash
export KEEL_TEST_DSN='postgres://postgres:runtime@127.0.0.1:13741/runtime?sslmode=disable'
go test ./...
```

集成测试（blob/HTTP）在 `KEEL_TEST_DSN` 未设置时自动 skip。

## 无状态 E2E（真 SIGKILL）

```bash
go build -o /tmp/keel-e2e ./cmd/e2e
KEEL_DSN='sqlite:/tmp/keel-e2e/runtime.db' /tmp/keel-e2e -bin /tmp/keel-runtime -port 13745
```

七个场景：requestId 幂等、SSE 游标、blob wire-offset 续传、agent 回复、模型调用中
SIGKILL、工具执行中 SIGKILL、100 会话 2000 事件无缺口。`cmd/runtime` 的内核只绑定
liustack/sqlite，DSN 必须是 `sqlite:<path>`（`postgres://` 会被 typed 拒绝）；E2E 默认先
删除该 SQLite 控制文件与租户目录（`-reset=false` 关闭），所以只能指向文件名含 e2e/test 的
专用库（或 `-reset-confirm`）。

## 压测

```bash
go build -o /tmp/keel-loadtest ./cmd/loadtest
/tmp/keel-loadtest -base http://127.0.0.1:13740 \
  -sessions 1000 -duration 60s \
  -text-every 10s -image-every 60s -image-size 1048576 -images 20 \
  -client-rate 51200 -out /tmp/bench.json
```

- `-client-rate` 是每流客户端读取上限；它决定延迟下界（1.4MB ÷ 50KB/s ≈ 27.3s）。
- 服务端必须用 `-streams 2000` 才能同时容纳 1000 条 SSE 与 800 条 Medium 图片流。
- 429 是预期反压：loadtest 会按 Retry-After 重试；60000ms 单轮只有 800 条 Medium
  容量，剩余 200 条会在 6 次退避后记为失败（这是容量上限，不是流错误）。
- 2026-11-06 历史基线：800/1000 图片完成、0 SSE 错误、18.6MB/s、2GB cgroup 峰值 544MB。
- 2026-11-08 终轮（`scripts/acceptance-perf.sh`，fail-closed 口径）：998/1000 图片完成
  （该轮 1853 张按尺寸分池 429 后退避重试）、0 硬错误、23.2MB/s、2GB cgroup 峰值 **640MB
  （29.8%）**；双进程 handoff（`scripts/acceptance-handoff-rss.sh`）峰值 656MB（32.0%）。
  单进程峰值各轮 485–640MB（随负载完成度浮动，均 ≤2GiB 的 32%），上限门 1.5GB。
- 结果 JSON 含 p50/p95/p99、吞吐、429 计数、RSS 采样。

## VmRSS 进程树内存门（`scripts/acceptance-rss.sh`）

口径（`openspec/changes/keel-harness-v2/acceptance.md` §0）：**后端进程树的
`VmRSS` 求和**，采样间隔 ≤10s，不含 page cache。判据：**>500MB 失败；300–500MB
通过但记「未达目标」（`withinTarget:false`）；≤300MB 达标**。cgroup
`memory.peak`（含 page cache）单列，只用于与 v1 基线对比，**不与 RSS 直接比较**。

```bash
# attach：给已在跑的后端采样（端口经 /v1/health 取 pid，并用 lsof 校验监听者）
scripts/acceptance-rss.sh --port 13740
scripts/acceptance-rss.sh --pid 12345 --duration 10s --out /tmp/keel-rss/attach.json

# profile：起一个原生 SQLite runtime 并跑 1000 会话 / 64 并发 run / 1MiB 图片通道，
# 采样窗口覆盖负载；RSS 与 workload 都真实才 PASS（约 2 分钟 + 独立 SQLite 文件，
# 落在 --dir 下并在退出时回收，无需 PostgreSQL）
scripts/acceptance-rss.sh --profile
```

- 退出码：`0` PASS（含 300–500MB 的 above-target 档）、`1` 越限或负载无效、
  `2` 不可测（无 procfs 且无 ps、目标消失、身份不匹配）。**没有「静默通过」路径**：
  取不到样本就是 2，不是 0。
- 平台：Linux 读 `/proc/<pid>/status:VmRSS`（进程表用 `ps` 建树，`ps` 缺失时仅在
  所有 `/proc` 行可读时降级为 proc-only，否则 fail-closed）；**macOS 无 procfs/
  `VmRSS`，用 `ps` 常驻集（KiB）作为平台等价读数**，summary 的 `source` 字段写明
  （`ps-rss` vs `proc-status`），不会把 ps 读数冒充 Linux VmRSS。
- 目标识别：`--port` 走后端自己的 `/v1/health` 取 pid，再用 `lsof` 交叉校验端口
  监听者；容器端口代理/外来进程不一致时直接 exit 2（容器内请用 `--pid`）。只对
  该 pid 及其后代求和，绝不把无关进程算进总量。
- `profile` 模式使用独立的 SQLite 控制文件（`$KEEL_RSS_WORK` 或 `mktemp` 目录，退出时
  回收），不需要 PostgreSQL；端口被占用或 runtime 无法启动会立即失败（探针带超时，不会
  挂住），退出时回收 runtime、采样器与数据库文件，并核对端口已释放。`--cgroup <container>`
  可把 `memory.peak` 作为**独立指标**附到 summary。
- 采样器自身子树（`processTree.excludedOverhead`，如 `python3` 采样器与 `ps`）不计入
  总量；采样节奏用绝对截止时间，慢 `ps` 不会累积漂移，实际间距报在
  `sampling.observedIntervalSec`。
- 机读 summary（`--out`，默认 `/tmp/keel-rss/summary.json`）：`verdict`、
  `exitCode`、`source`、`sampling`（间隔/实际间距/样本数/窗口/`stopReason`）、
  `processes`（每个成员的 pid/comm/RSS）、`processTree`（zombie/中途退出/被排除的
  采样器自身进程）、`totals`（peak/steady/p50）、`thresholds`
  （`ceilingMB`/`targetMB`/`withinTarget`）、`workloadCheck`（profile 模式）。
  W11 G4 报告直接引用其中的 `totals.peakMB`、`source` 与 `sampling`。
- 自测（无进程、无网络，喂合成 `/proc` 与 `ps` 表）：`scripts/acceptance-rss.sh --self-test`；
  CI 直接跑这条命令。
- `scripts/acceptance-all.sh` 里是**opt-in** 门：`KEEL_ACCEPTANCE_RSS=1` 跑 profile，
  `KEEL_ACCEPTANCE_RSS=attach`（配 `KEEL_RSS_PORT`/`KEEL_RSS_PID`）只采样已有进程；
  默认 SKIP，避免每次本地全量验收都多背一个 1000 会话负载。

## 验收脚本（一条命令复跑）

**推荐入口**：`scripts/acceptance-all.sh` —— 串行跑完全部验收门（build/vet、全仓
`-race`、conformance、R1（含同 dump 负控）、空库 E2E、排水、in-flight、网关冒烟、
chaos kill/handoff、2GB/1000 与双进程内存门），每个门的工件先截断再写、失败即停，
全部证据落在 `$KEEL_EVIDENCE_DIR`：

```bash
KEEL_TEST_DSN='postgres://…' KEEL_EVIDENCE_DIR=/tmp/keel-evidence \
  scripts/acceptance-all.sh

# 加上 VmRSS 进程树门（默认 SKIP；=1 跑 1000 会话 profile，=attach 只采已有进程）
KEEL_TEST_DSN='postgres://…' KEEL_EVIDENCE_DIR=/tmp/keel-evidence \
  KEEL_ACCEPTANCE_RSS=1 scripts/acceptance-all.sh
```

改内核/装配/handoff 之后，也可以按下面顺序手工复跑；这些脚本都自己建/删**隔离库**
（库/文件名必须含 e2e/test/smoke/perf/accept，含防呆），跑完不留进程。runtime 侧一律用
SQLite DSN（`sqlite:<path>`；内核只绑定 liustack/sqlite，`postgres://` 会被 typed 拒绝）：

```bash
# 1) 重构平价：基线二进制 vs 候选二进制，同剧本规范化逐字比对
#    固定基线 e7361f8 早于 SQLite 适配器，只跑 PostgreSQL（-old-dsn）；候选侧走 SQLite（-new-dsn）
go build -o /tmp/keel-r1-cand ./cmd/runtime
go run ./cmd/r1diff -old-bin /tmp/keel-r1-base -new-bin /tmp/keel-r1-cand \
  -old-dsn 'postgres://...@127.0.0.1:13741/keel_r1diff?sslmode=disable' \
  -new-dsn 'sqlite:/tmp/keel_r1diff/runtime.db' \
  -out /tmp/r1 -port-old 13782 -port-new 13783 \
  -allow openspec/changes/archive/keel-service-graph/r1-allow.json
# 2) SIGTERM 排水：健康探针可达 → 新写 503 → SSE drain 帧 → 进程退出 → 重启恰好一条回复
KEEL_DRAIN_BIN=/tmp/keel-runtime scripts/acceptance-drain.sh
# 3) claim 已发生后落账的输入必须被真正回答（工具调用恰好一次）
KEEL_INFLIGHT_BIN=/tmp/keel-runtime scripts/acceptance-inflight.sh
# 4) 2GB/1000 会话（隔离 SQLite 数据目录 + --memory=2g + 峰值断言；429 是准入反压，hard error 必须 0）
bash scripts/acceptance-perf.sh 1000 60s
# 5) handoff 双进程并存（两 runtime + 1000 SSE + 中途换班；峰值上限断言）
bash scripts/acceptance-handoff-rss.sh
# 6) 10 分钟混沌（随机 SIGKILL / 接班即崩；每条输入必须被真正回答一次）
go build -o /tmp/keel-chaos ./cmd/chaos && go build -o /tmp/keel-runtime ./cmd/runtime
/tmp/keel-chaos -bin /tmp/keel-runtime -dsn 'sqlite:/tmp/keel_chaos_e2e/runtime.db' \
  -port 13795 -sessions 8 -duration 10m -kill-every 20s -mode kill
# R1 基线二进制由固定 commit 构建（不是 main：合并后 main 会移动）
bash scripts/build-r1-baseline.sh e7361f8 /tmp/keel-r1-base
```

**共享测试库纪律**：并发开发/测试期间**禁止**把会 TRUNCATE/DROP 的工具指向共享库
（`cmd/e2e -reset` 已加专用库防呆；`r1diff` 要求库名含 r1diff）。一条旧版 schema 的
迁移打到共享库上就足以删掉别的线程正在使用的行（实证：submissions 反向迁移事故）。
SQLite 运行时门同理：`cmd/e2e -reset`、`cmd/chaos`、`r1diff` 会删除控制文件与租户目录，
文件名须含 e2e/test/chaos/r1diff 才允许重置。

## 升级与迁移

- 迁移在启动时自动执行，事务内 `SET LOCAL statement_timeout=0`（DDL 成本由数据量决定），
  锁等待由 `lock_timeout=30s` 兜底并在 55P03 上自动重试。
- **首次带 kernel 索引的升级**会在大 `events` 表上 `CREATE INDEX`（持 SHARE 锁，期间
  append 阻塞；200k 行实测约 1s，量级线性）——请按维护窗口执行，先停旧进程再启新二进制
  （跨版本并存写者不被 fence，见 `docs/HANDOFF.md` 的割接纪律）。
- 迁移是增量的、幂等的；列的历史状态由迁移自身归一（DEFAULT + NOT NULL + 回填）。

### 桌面就地升级（下载新二进制 → 运行）

单机桌面（`keel start`、双击）的升级是**就地替换同一 `KEEL_HOME` 的运行时**，与应用内
「下载完成 → 确认 → 关闭 → 安装 → 重启」同一条序列：

1. **探测**：新二进制先读运行实例自己的 `GET /v1/health`（含 `pid`、桌面实例的 `homeId`
   与 `version`），不先动 `$KEEL_HOME/runtime/<version>`。没有第二套事实源。
2. **同版本复用**：本二进制运行时已安装（`.ready`/`.client-ready` 匹配）时只报告运行中并
   打开现有界面，不安装、不改名。
3. **确认**：终端交互是 y/N（默认 No）；`--yes` 免问；双击/无终端且无 `--yes` 时**拒绝**
   并打印「托盘「退出 Keel」后重跑，或加 `--yes`」，原生窗口用原生对话框显示同一文案。
4. **停止并等待**：确认后经 `POST /v1/runtime/stop`（shutdown 排水：SSE 冲刷、新写 503）
   关闭；等待上限 30s，要求 health 不再应答、pid 已死、端口拒绝连接三者同时成立。没有该
   路由的旧实例按 health 报告的 pid 停止。
5. **安装**：旧树改名到 `<dir>.previous`（保留一代可回滚），改名遇到文件占用时有限次重试；
   最终失败打印 `keel start: failed-retryable: …`，带目录、目标名与 `pid <n> (<image>)`，
   旧树保持不动，关掉占用进程后重跑同一命令即续做。
6. **重启**：安装后直接进入本版本启动，`/v1/health` 报告新 `version`。

```bash
# 非交互升级（脚本/CI 桌面环境）
./keel start --yes
# 只停止，不安装（排障）
./keel stop --addr 127.0.0.1:13750
# 拒绝升级（默认行为，不破坏运行中的实例）
./keel            # 无终端 + 无 --yes → failed-retryable 与手动指引
```

回滚：升级后上一代在 `$KEEL_HOME/runtime/<version>.previous`；关闭 Keel，把当前
`<version>` 树挪开、把 `.previous` 换回原名，再用那一版二进制启动（只保留一代）。

Windows 实机口径：状态机（占位锁重试、拒绝不破坏、同版本复用、异 home 拒绝）在任意 OS 的
测试覆盖；真实 `Keel.exe` 占用下的改名仍待 Windows 真机验证（issue #74 的 task 8）。

## 2GB 硬限复跑

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /tmp/runtime-linux ./cmd/runtime
# 指南：用 scripts/acceptance-perf.sh（隔离 SQLite 数据目录 + 峰值断言 + 库名防呆）。
# 若手工复跑，请指向专用 SQLite 数据目录（名含 e2e/test），不要用共享 runtime 库：
docker run -d --name runtime-2g --memory=2g --memory-swap=2g --cpus=4 \
  -v /tmp/runtime-linux:/runtime:ro -v /tmp/cas:/cas -v /tmp/keel-perf-data:/data \
  -e KEEL_DSN='sqlite:/data/runtime.db' \
  -e GOMEMLIMIT=1610612736 \
  alpine:3.20 /runtime -addr 127.0.0.1:13750 -cas /cas -streams 2000

# 同 netns 的旁车跑压测，避开 Docker Desktop 端口转发的千连接限制
docker run --rm --network container:runtime-2g \
  -v /tmp/loadtest-linux:/loadtest:ro -v /tmp/out:/out alpine:3.20 \
  /loadtest -base http://127.0.0.1:13750 -sessions 1000 -duration 60s \
  -client-rate 51200 -image-size 1048576
```

`docker exec runtime-2g cat /sys/fs/cgroup/memory.peak` 读 cgroup 峰值（`memory.current` 是末次读数，会低估）。

## 清理

```bash
docker rm -f runtime-2g keel-runtime-pg
pkill -f /tmp/keel-runtime
```

## Prometheus 指标（GET /metrics）

`/metrics` 是抓取面（Prometheus text 0.0.4），`/v1/metrics` 的 JSON 保持给人和
既有客户端使用，两者并存。

```bash
curl -s http://127.0.0.1:13740/metrics | head
# 文本头：Content-Type: text/plain; version=0.0.4; charset=utf-8
```

固定基数指标（标签只有 `status`/`outcome` 等有限取值，**禁止** tenant/session/run 标签）：

| 指标 | 类型 | 说明 |
| --- | --- | --- |
| `keel_runs_started_total` | counter | 本进程认领的 run attempt 数（每次执行 +1） |
| `keel_runs_finished_total{status}` | counter | **终态** run：仅 FinishRun 成功提交 `done`/`failed` 后计数；失败但回到 pending 的重试不计入 |
| `keel_runs_failed_total` | counter | **终态** failed run（不含仍会重试的失败 attempt） |
| `keel_run_attempts_total{outcome}` | counter | 每次尝试的结局：`done`/`failed`/`pending`/`finish_error`/`abandoned`/`other` |
| `keel_run_attempt_duration_seconds` | histogram | 单次 attempt 墙钟耗时（含 pending/abandoned） |
| `keel_run_finish_errors_total` | counter | FinishRun 写库失败的次数（该 attempt 未计入终态） |
| `keel_runs_active` | gauge | 当前执行中的 run attempt |
| `keel_runs_pending` | gauge | `runs` 表 pending 队列深度（抓取时查库） |
| `keel_leases_expired_total` | counter | 过期租约被回收次数 |
| `keel_compactions_total` | counter | 已提交的 compaction 事件数 |
| `keel_checkpoint_created_total` | counter | 成功写入的 checkpoint 投影数（自动+手动） |
| `keel_checkpoint_recovered_total` | counter | 从有效 checkpoint + tail 重建模型上下文的次数 |
| `keel_checkpoint_failed_total{reason}` | counter | checkpoint 失败/降级；reason 固定为 `save`/`summary`/`load`/`corrupt`/`anchor`/`prune`/`conflict`/`policy`/`other` |
| `keel_checkpoint_pruned_total` | counter | 保留清理删除的 checkpoint 投影数（事件永不删除） |
| `keel_streams_active` | gauge | 当前 SSE/文件流数 |
| `keel_draining` | gauge | SIGTERM 排水期为 1 |
| `go_goroutines` / `go_memstats_heap_alloc_bytes` / `go_memstats_heap_sys_bytes` | gauge | Go 运行时 |
| `pgxpool_*` | gauge/counter | 连接池占用与累计统计（可选） |
| `sqlite_wal_bytes{db_kind}` | gauge | 最近一次 PASSIVE 实测的 SQLite WAL 活跃字节数（非文件大小估算；未超过 `wal_limit` 的文件不采样）；`db_kind` 固定为 `control`/`tenant`/`board`/`plugin` |
| `sqlite_checkpoint_total{db_kind,result}` | counter | SQLite checkpoint 尝试；`result` 固定为 `ok`/`busy`/`error`/`timeout` |
| `sqlite_sync_failures_total` | counter | 检测到的 SQLite sync/I-O 失败次数 |

僵尸 attempt（租约被接管或终态已提交）会被 FinishRun 的
`status='running'` + `attempts` 守卫拒绝（`ErrStaleRun`），worker 记
`abandoned` 且**不写终态**。

## Checkpoint（压缩存档点）

事件日志是唯一真值；checkpoint 只是压缩后的投影行，删除/清理它**永远不会删除
事件**。恢复路径是「最近有效 checkpoint 的 summary + `kept_from_seq` 之后的事件」，
重启、handoff 和 worker 恢复走同一条路径。

### 策略（tenant 文档 `compaction` 段）

| 字段 | 含义 | 0 值 |
| --- | --- | --- |
| `enabled` | 自动压缩开关（指针，显式 false 覆盖默认） | 继承 |
| `threshold` | 窗口占比阈值 (0,1] | 继承 |
| `keepRecentTokens` | 压缩后保留的近似 tail token | 默认 20000 |
| `thresholdTokens` | 绝对 token 阈值（优先于窗口占比） | 用窗口−reserve |
| `maxCheckpoints` | 单会话最多保留的 checkpoint 投影数 | 不限制 |
| `ttlHours` | 旧 checkpoint 投影过期小时数 | 不过期 |
| `manualCompact` | 是否允许手动压缩 | 允许 |

session 级只能**收窄** tenant 上限：不能开启 tenant 关闭的能力，不能超过
`maxCheckpoints`/`ttlHours`/`keepRecentTokens` 上限，不能比 tenant 更早触发压缩。
收窄由 `compaction.NarrowCheckpointPolicy` 计算并返回 `PolicyNarrowing`（仅字段名与
原因，不含正文）；设置页（`web/src/screens/settings-checkpoints.tsx`）已接线并直接呈现。

### 切点与失败

- 切点永远不落在 toolResult 上；最后一条尚未被模型看到的 user（其后再无可见
  assistant 回答）不会被压缩，必要时切点回退到该 user 或本次不压缩。
- 摘要请求失败或取消：当前上下文（事件日志）不变，不写 compaction 事件、
  不写 checkpoint，可直接重试。
- 成功时先提交 `compaction` 事件（owner-scoped，需要 run lease），再写
  `checkpoints` 投影。投影写失败只记 WARN，事件保留，回放退化为全量日志。

### 恢复与损坏

回放前会校验投影：`upto_seq` 必须指向一条已提交的 `compaction` 事件、
`kept_from_seq` 必须是已提交事件的 seq、summary 非空、锚点小于 `upto_seq`。
任一不满足即 fail closed：忽略该投影并**回退全量事件重建**，日志记录
`checkpoint unusable; rebuilding from the full event log`（只有 ids/原因，不含正文）。

### 保留清理

`maxCheckpoints`/`ttlHours` 清理只删 `checkpoints` 行，**最近一个 checkpoint
永远保留**（它是当前会话唯一恢复锚点），直到被更新的 checkpoint 取代；事件与
历史全文始终可按 seq 读取。清理失败只记 WARN，不影响 run。

### 手动压缩 API

```
POST /v1/sessions/{id}/compact
X-Tenant-ID: <tenant>
{"requestId": "compact-2026-11-25-1"}
```

- 需要 session 写权限（`session.write`），否则 403 且不读取上下文；
- `requestId` 幂等：重复请求返回同一个 `checkpointId`（`replayed=true`），不再调用模型；
- 返回 `checkpointId`（compaction 事件 seq）、`tokensBefore/tokensAfter`、
  `keptFromSeq`、`policyVersion`、`performed/replayed`；
- 与自动压缩共用切点/失败语义：未读输入按自动路径重排到最后，切点若会覆盖任何
  未读输入、落在 fork 前缀内或无法锚定到子会话事件，返回 409 `conflict` 且不写事件；
  悬空 assistant tool call 同样 409 `conflict`（交给正常 attempt 收尾）。
- 摘要请求使用本次 attempt 解析出的模型（selection/binding、provider stream、动态
  key、thinking、context window、request patch）；解析失败 fail closed，不落假摘要。
- 摘要失败或取消时不写任何东西。
- 生产 `keel serve` 已接线：适配器先取得 session 的 run lease（无 run 行时入队一次），
  摘要期间续租，成功后 finish（未读输入照常重新入队），失败则 release；
  活动 run 持有租约时返回 409 `busy`，租户并发配额拒绝时返回 429。
- 策略 `manualCompact=false` 时返回 409 `disabled`；`enabled` 只控制自动压缩。

### session 级策略 API

```
GET /v1/sessions/{id}/checkpoint-policy
PUT /v1/sessions/{id}/checkpoint-policy
X-Tenant-ID: <tenant>
{"maxCheckpoints": 1, "ttlHours": 12, "retainTokens": 5000,
 "thresholdTokens": 80000, "enabled": true, "manualCompact": false}
```

- GET 需要 `session.read`，PUT 需要 `session.write`；
- 返回 `tenant`（tenant 上限）、`effective`（收窄后的生效值）、`override`（已存
  的 session 文档，可省略）、`narrowed`（被 tenant 收窄的字段与原因）、`revision`
  和 `source`（tenant|session）；
- session 只能收窄：超过 tenant 的 `maxCheckpoints`/`ttlHours`/`retainTokens` 会被
  夹到 tenant 值并在 `narrowed` 中说明；tenant 关闭的能力不能被 session 打开；
  tenant 设了绝对 `thresholdTokens` 时 session 不能回退到更早的窗口触发；
- PUT `{}` 清除 override；负数返回 400；响应与日志都不含对话正文。
- 设置页 UI 已接线（`web/src/screens/settings-checkpoints.tsx`）：读取 GET 投影、
  呈现 `narrowed` 收窄，并支持 PUT 覆盖与 `{}` 清除。

MCP 工具指标当前**不暴露**：`internal/mcp` 尚无调用计数，注册空 family 只会产生
没有样本的 `# HELP`/`# TYPE`。接入计数后按 `tool`/`status` 重新加入。

抓取示例（Prometheus）：

```yaml
scrape_configs:
  - job_name: keel
    scrape_interval: 15s
    static_configs:
      - targets: ["127.0.0.1:13740"]
```

队列/连接池指标在抓取时求值（分别带 500ms 超时）；单条采集失败只会跳过该
样本并打一条 `metrics collect` 警告，不影响其余指标。series 数与会话数无关。

**安全**：`/metrics`（以及 `/v1/health`、`/v1/ready`）**没有鉴权**，会泄露运行
规模与队列深度；只应绑定内网/回环，公网入口需在反向代理层限制来源。

## 就绪探针（GET /v1/ready）

| 端点 | 语义 | 依赖 | 失败怎么办 |
| --- | --- | --- | --- |
| `GET /v1/health` | 进程存活 + goroutine/heap，恒 200 | 无 | 进程应重启（行为不变） |
| `GET /v1/live` | liveness：只证明进程与 HTTP 栈存活，恒 200 | 无 | 同上；容器/LB 的 liveness 用它或 health |
| `GET /v1/ready` | store 可达 + 运行 schema 已应用 | store | 摘除实例，**不重启** |

- `GET /v1/ready`：core store `Ping`（SQLite 控制库）+ 运行 schema 检查
  （表与迁移列），未就绪返回
  **503 + Retry-After**；排水期间也返回 503（`"draining": true`）且 `ready_state="draining"`，
  让 LB 摘实例。
  检查覆盖 store 基础表、kernel 0001/0003/0004/0005 列（lease/fencing、loadout pin、
  pending_input/read_watermark、loadout_generation/loadout_owner_epoch）、sessions 的
  external 标记列，以及 handoff 的 `runtime_instances`/`handoffs` 表；旧库缺任一列/表即
  503，不会误报 ready。
  响应体不包含内部主机/表名，细节只进日志。
- 就绪结果缓存：成功 1.5s、失败最多 0.2s；同一时刻至多一个真实探针在飞，并发请求共享它。
  响应体固定含 `ready_state`（`ping`|`schema`|`migration`|`ok`|`starting`|`draining`|
  `internal`）与 `durations_ms`（`ping`/`schema`/`migration`/`total`，单位 ms）。PostgreSQL
  的合并目录查询不单独计时 migration，因此该字段为 `null`；SQLite 的版本 PRAGMA 独立计时。
- 探针自身 panic 时 `ready_state="internal"`：这是检查器缺陷（不是库故障），进程继续服务，
  下一次请求（失败窗口过后）重新探测。

```bash
curl -i http://127.0.0.1:13740/v1/ready
# 503 响应形状（细节只在日志）：{"ready":false,"draining":false,"ready_state":"schema",
#   "durations_ms":{"ping":3,"schema":12,"migration":null,"total":13}}
```

Kubernetes 探针建议：liveness → `/v1/health` 或 `/v1/live`（initialDelay 10s），readiness →
`/v1/ready`（period 5s，timeout 3s，failureThreshold 3）。

## SIGTERM 排水

- **SIGINT**：保持旧行为，立即取消并关闭。
- **SIGTERM**：先进入 draining（新 API 请求一律 `503 + Retry-After`，`/v1/health`、
  `/v1/live`、`/v1/ready`、`/metrics` 例外），worker 停止认领新 run；每条已建立的 SSE 连接先
  补发未读事件，再收到：

  ```
  event: drain
  data: {"retry_after_ms":3000}
  ```

  客户端应按该提示重连（配合 `Last-Event-ID` 续传，事件不丢）。连接随后按速率
  上限关闭；排水总时长约为
  `max(-drain-window, active_streams / -drain-close-rate) + Shutdown(≤10s)`。
  被拦截的新请求会以结构化日志记录（`route="draining"`、`draining=true`、status 503）。

  排水只覆盖 SSE：**长文件下载不参与 drain**，会继续传输并在 window 用尽后随
  Shutdown 断开；客户端用 Range / base64 offset 续传。在途 run 在排水开始时停止
  认领并被取消，租约到期后由其他实例（或重启后的本进程）回收，事件日志不丢。

参数（flag / 环境变量）：

| flag | env | 默认 | 含义 |
| --- | --- | --- | --- |
| `-drain-retry-ms` | `KEEL_DRAIN_RETRY_MS` | 3000 | drain 事件里的重连提示 |
| `-drain-close-rate` | `KEEL_DRAIN_CLOSE_RATE` | 200 | 每秒关闭的流数 |
| `-drain-window` | `KEEL_DRAIN_WINDOW` | 5s | 排水等待上限 |

1000 条 SSE 在默认 200/s 下约 5s 关闭；编排平台应给 `stop_grace_period` ≥ 20s
（compose 文件已设为 20s）。

## 容器镜像与 compose

```bash
# 构建（distroless static、非 root、内置 HEALTHCHECK）
docker build -t keel:local .

# SQLite 容器 + Keel（默认只绑回环：Keel 127.0.0.1:13740）
docker compose up -d --build
docker compose ps
curl -sf http://127.0.0.1:13740/v1/ready && echo ready

# 查看健康检查与排水
docker inspect --format '{{.State.Health.Status}}' keel-keel-1
docker stop keel-keel-1   # SIGTERM -> drain -> 关闭
```

- 镜像内以 `nonroot` 运行，CAS 使用 `/data/cas` 命名卷（镜像预创建该目录并带
  ownership，新卷继承后可写）；容器根文件系统只读，`/tmp` 为 64MB tmpfs。
- `HEALTHCHECK` 调用二进制自带的 `-healthcheck`（探测 `-healthcheck-addr`，否则
  `KEEL_HEALTH_ADDR`，否则由 `-addr` 推导），不依赖 shell/curl。它是**liveness**：
  只证明进程 HTTP 还活着，**不反映存储/迁移状态**；依赖就绪请用 `/v1/ready`。
- compose 默认未设 `KEEL_MODEL`，即使用确定性 **fake provider**（无需凭据）；
  接真实模型时注入 `KEEL_MODEL`/`KEEL_BASE_URL`/`KEEL_API_KEY`。
- DSN 由 compose 通过 `KEEL_DSN` 注入（SQLite `/data/runtime.db`；PostgreSQL DSN 被拒绝）。

## CI

`.github/workflows/ci.yml`：

- `gofmt -l .` 零输出、`go vet ./...`、`go test -race ./...`（GitHub Actions
  由显式步骤启动 `postgres:18` 容器（缓存 tar 或带重试的多镜像回退，见 #596），注入 `KEEL_TEST_DSN`）、
  `go build ./...`、`scripts/acceptance-rss.sh --self-test`（VmRSS 解析/求和/阈值
  夹具，不启动进程）；
- `gates` 内的 `docker build -t keel:ci .`（#434 把原 `image` job 折入 `gates`）；
- `chaos-nightly`：在 `.github/workflows/chaos.yml` 的 schedule/workflow_dispatch
  触发，`scripts/acceptance-g5-chaos.sh` 跑 600s、每 30s SIGKILL 一次并审计 ledger
  不变量；证据作为 artifact 上传。

本地等价门：

```bash
gofmt -l .
go vet ./...
KEEL_TEST_DSN="$KEEL_TEST_DSN" go test -race ./...
go build ./...
```

## Web Push（`KEEL_WEBPUSH_*`，通知设备订阅）

Web Push 是**可选**通道：没有 VAPID 三件套时部署照常启动，其余通知面不变，
`GET /v1/notifications/vapid` 答 503 `push_unconfigured`，到点的 webpush 尝试在投递摘要里记
同名 gap。配齐后浏览器订阅、离线设备推送、410 自动停用全部生效。

### 配置

| 变量 | 必需 | 含义 |
| --- | --- | --- |
| `KEEL_WEBPUSH_VAPID_PUBLIC_KEY` | 三件套全有或全无 | 65 字节未压缩 P-256 点（base64url）；浏览器 `pushManager.subscribe` 的 `applicationServerKey` |
| `KEEL_WEBPUSH_VAPID_PRIVATE_KEY` | 同上 | 32 字节 P-256 标量（base64url）；**只在进程内存里**，不落库、不进日志、无接口可读 |
| `KEEL_WEBPUSH_VAPID_SUBJECT` | 同上 | `mailto:` 地址或 `https://` URL；push 服务的联系方 |
| `KEEL_WEBPUSH_TTL` | 否 | push 服务保存时长（秒，默认 43200） |
| `KEEL_WEBPUSH_URGENCY` | 否 | `very-low\|low\|normal\|high`（默认 `normal`） |

三件套部分配置或形状不合法是**启动失败**，错误只点名变量、不带值：宁可起不来，也不让每条
投递都以 401 失败。生成一对密钥（一条命令，标准库之外无依赖）：

```bash
node -e '
const {generateKeyPairSync} = require("node:crypto");
const pair = generateKeyPairSync("ec", {namedCurve: "prime256v1"});
const pub = pair.publicKey.export({format: "jwk"}), priv = pair.privateKey.export({format: "jwk"});
const point = Buffer.concat([Buffer.from([4]), Buffer.from(pub.x,"base64url"), Buffer.from(pub.y,"base64url")]);
console.log("KEEL_WEBPUSH_VAPID_PUBLIC_KEY=" + point.toString("base64url"));
console.log("KEEL_WEBPUSH_VAPID_PRIVATE_KEY=" + priv.d);'
```

启动确认（日志与探针）：

```bash
# 已配置：启动日志出现 web push sender enabled 且 ttl/urgency 合理
# 未配置：web push channel unconfigured … /v1/notifications/vapid answers 503 push_unconfigured
curl -s -H 'X-Tenant-ID: <tenant>' -H 'Authorization: Bearer <session-or-bot-key>' \
  http://127.0.0.1:13750/v1/notifications/vapid
# 200 {"publicKey":"…","subject":"mailto:…"}；503 {"code":"push_unconfigured"}
```

### 轮换

私钥是 VAPID 身份本身，换 key 后旧订阅的 `applicationServerKey` 与新公钥不再匹配：push
服务对这些旧订阅回 **401/403**（`targets[].status=unauthorized`），而**只有 404/410 会自动
停用设备**（`disabledReason=push_gone`）；401/403 **不会**自动停用，旧行会留在 active 列表里
按 at-most-once 继续失败（同下「401/403 不会自动停用」）。轮换步骤：

1. 停服务，换上新三件套（公钥必须与新私钥配对，否则启动直接失败）；起服务；
2. 浏览器侧用新公钥重新订阅（`pushManager.subscribe` → `POST /v1/notifications/devices`）：
   同 endpoint 会重绑/重新启用该行（`disabled_at` 清空），新订阅生效；换了 endpoint 则是
   新增一行；
3. 不再使用的旧订阅行要手动收尾：`POST /v1/notifications/devices/{deviceId}/disable`
   （`disabledReason=user`）。`GET /v1/notifications/devices?includeDisabled=1` 看全部，
   `activeOnly=1` 只看有效目标；`disabledReason=push_gone` 的自动停用只来自 404/410。

### 观察 410 与投递结果

```bash
# 设备：online 是 hub 实时读数，disabledReason 说明停用原因（user / push_gone）
curl -s -H 'X-Tenant-ID: <tenant>' -H 'Authorization: Bearer <key>' \
  'http://127.0.0.1:13750/v1/notifications/devices?activeOnly=1&limit=20'

# 通知：delivery 摘要是读方，push 是原始记录（两条都应先看）
curl -s -H 'X-Tenant-ID: <tenant>' -H 'Authorization: Bearer <key>' \
  'http://127.0.0.1:13750/v1/notifications?sessionId=<session>&limit=20'
```

- `delivery.status`：`pending`（窗口未到）/`sent`/`skipped`（所有活跃设备都在这条 session 的
  在线流上，没有发 HTTP）/`degraded`（看 `gap`）/`consumed`（窗口内被 ack）。
- `targets[].status` 逐设备：`gone`(404/410)、`unauthorized`(401/403)、`rate_limited`(429)、
  `too_large`(413)、`failed`、`not_attempted`（扇出预算用尽未触达）、`vapid_sign_failed`
  （本地签名失败，不是 push 服务的答复）。
- 常见 gap：`webpush_unconfigured`（本部署没配 VAPID）、`webpush_no_devices`
  （账号没有活跃设备）、`webpush_account_unresolved`（session 归属解析不到账号）、
  `webpush_all_gone`、`webpush_failed`、`push_result_unknown`（认领后还没有记录：进程在记录前
  被杀，**或 claim 仍在途**——`DeliveryTimeout` 最长 45s，期间短暂显示 `degraded/unknown`，
  落库后自愈）。
- **at-most-once 边界**：一条通知最多一次回退推送，一次 `ClaimPush`。`push_result_unknown`
  **不要**当成"再推一次"的信号——部分设备可能已收到；正确做法是让设备重连 SSE 或在通知面
  ack。410/404 之外的失败不重试。
- **跨副本限制**：在线免推的在线表是**进程内**缓存。多副本部署下，同一条通知的扇出可能把
  某设备判为离线而多发一次（多推优于漏推），并且一轮 fan-out 属于单进程；A 副本发的推不会被
  B 副本补发（认领是持久的，这点仍然 at-most-once）。

### 排障

| 现象 | 先看什么 |
| --- | --- |
| 客户端始终拿不到 200 公钥 | 部署是否配齐三件套；`/v1/notifications/vapid` 的 503 码；启动日志那两行之一 |
| 订阅 400 | 端点必须是 HTTPS、443 端口、公网、无 userinfo/fragment；`p256dh` 65 字节在曲线上、`auth` 16–64 字节 |
| 设备一直 `online:true` 却不推送 | 不推是**预期**：这条 session 有活流；让它 ack，或关掉 SSE 后等下一次窗口 |
| 设备全被停用 | 查 `disabledReason=push_gone` 的时间点与当时的 `targets`；401/403 不会自动停用 |
| `delivery.gap=push_result_unknown` | 认领后还没有记录：进程在认领与记录之间退出（含关闭 drain 超时），**或 claim 仍在途**（最长 45s，落库后自愈）；稍后重读 `push` 记录确认，再按 at-most-once 处理 |


## Chaos harness 收敛等待（issue #673）

`cmd/chaos` 在写入停止后不再用固定 20s 静默窗直接审计，而是先等待（有界，
`-converge-wait`，默认 5m）每个会话的持久 run 状态收敛：无 queued/pending/
running/canceling Run、无 queued `session_run_queue` 行、最新 Run 无
`pending_input`、read watermark 覆盖最新 `user.message`；`-settle`（默认 20s）
仍作为静默窗下限。等待超时是显式失败（`convergeTimedOut` 字段 + failure
行，带未收敛会话的计数与最后一次持久观测；ctx 已过期或读取报错也仍带会话名
与计数），不会掩盖真卡死的 run。**行为变化**：`pending` 不再算“已收敛”——
永久卡在 admission/quota（head Run 一直 `pending`）的会话会让等待超时失败，
而旧审计接受 `pending` head。审计读取走独立的 `-verify-timeout`（默认 5m），
不再消耗 soak 的故障阶段 context 截止时间；逐输入终答统计每个 assistant
payload 只解析一次并按 seq 二分查找、只统计输入 seq 之后的终答（子串比较
仍是 O(inputs × finals) 最坏情况，但旧代码「每个输入重新解码全部 assistant
payload」的开销已去除）。`convergeWaitMs` 永远写入结果 JSON（含 0）。

## SQLite 多进程 orphan 窗口（已知设计限制，issue #696）

崩溃遗留的 cdc watch 清理只在 `Store.Open`（`openSQLite`）时跑一次
（`internal/store/cdc_orphan.go`）。受支持的 profile 是**每个 SQLite 文件一个进程**：
进程崩溃后重启，新进程的 `Store.Open` 会清理孤儿 watch。
**已知限制**：若两个进程共享同一个 SQLite 文件（非受支持 profile），而其中一个在另一个
长存活 `Store` 已打开、且该租户没有活跃订阅者时崩溃，幸存进程不会再跑清理，该租户的
cdc 触发器与 `_liustack_queue` 行会留到某个新进程打开该文件时才清掉。此窗口不修代码，
仅在文档记录；多进程共享一套数据请用外部 `postgres` mount（仅非 core），不要把同一
SQLite mount 交给多个进程。
