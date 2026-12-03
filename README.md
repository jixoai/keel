# Keel · Harness

> **Keel（龙骨）**——船体最承重的结构。Keel 是智能体集群的龙骨：
> 一个**通用、无状态、多租户**的运行时底座：契约内核（Core）+ 产品层（**Harness**：
> Bot / TeamBot / Account / Role / Profile）。
>
> **Keel 是 [PI](https://github.com/earendil-works/pi) 的 Go 重构**：接口、事件语义与
> 生态产物（SKILL.md / MCP / 压缩 / 遥测）以 PI 为唯一参照；只替换运行时
> （PostgreSQL / SSE / 多租户 / 2GB）。见 [docs/PI-PARITY.md](docs/PI-PARITY.md)。

Keel 解决一个具体问题：当你要同时跑很多持续会话（每个都可能带图片、工具调用、长上下文），
又不想让进程内存随会话数增长，也不想在重启时丢会话，底层的执行、存储、流式与反压应该长什么样。

## 下载与一键开始（推荐）

当前版本 **v0.9.2**（[发布页](https://github.com/jixoai/keel/releases/tag/v0.9.2)）。每个平台发布
**三种产物**（完整清单与体积门禁见 [`docs/RELEASE.md`](docs/RELEASE.md)）：

| 产物 | 内容 | 首次启动 |
|---|---|---|
| `keel`（默认，推荐） | 内嵌压缩网页客户端；**不含** PostgreSQL 字节 | 从同一 Release 下载 PostgreSQL 18 运行时，SHA-256 校验后解到 `$KEEL_HOME/runtime/<version>` |
| `keel-full` | 内嵌网页客户端 + PostgreSQL 18 运行时 | 完全离线，直接解压启动 |
| `keel-lite` | SQLite 内核 + board 适配器 + 网页客户端 | 不含也不下载 PostgreSQL；`keel-lite serve --project <dir>` |

macOS arm64 实测（v0.9.2 发布资产）：`keel` 归档 49.4 MB / 二进制 74.1 MB，`keel-full`
121.2 MB / 145.8 MB，`keel-lite` 51.4 MB / 78.9 MB，PostgreSQL 运行时资产 67.9 MB；
精简版首次启动总计约 117.3 MB。网页负载统一为约 15.8 MB 的 `web.tar.gz`，启动时解到
`$KEEL_HOME/runtime/<version>/web`。其他平台为交叉构建，Windows 实机验收仍待完成。

macOS 归档内嵌 **NSH 原生客户端**（arm64 / x86_64 各一份，约 18.7 / 20.5 MB）：
`keel install` 生成 `~/Applications/Keel.app`，双击后启动本地内核并打开原生 AppKit
窗口，不再打开浏览器。v0.9.2 发布态 Linux/Windows 仍用网页客户端；Windows 原生包已
实现并合入 main，随下一版发布并在真机验收。

v0.7.1 是历史版本：其平台归档同时包含自包含 `keel`（角色等同今天的 `keel-full`）与
`keel-lite`，没有独立的 `keel-full` 或 `keel-pg-*` 资产。v0.7.1 二进制没有变体标记，
`keel update` 会跟随旧的精简资产名；要继续自包含请显式改用 `keel-full`。

```bash
# 从 Releases 下载对应平台的归档（默认精简版）
chmod +x keel

# macOS：生成 ~/Applications/Keel.app（本机 ad-hoc 签名，不公证），双击即用
./keel install

# 或者不安装，直接启动（所有平台）
./keel start
```

`keel install` 还会写一个 `~/.local/bin/keel` 启动器（只覆盖自己生成的文件），
装了 `.app` 也能直接 `keel update` / `keel db`；该目录不在 PATH 时会打印提示。
`keel start` / `keel install` 首次会准备运行时：默认 `keel` 下载 PostgreSQL（可用
`KEEL_DOWNLOAD_MIRROR` 或 `KEEL_GH_PROXY` 配镜像/gh-proxy），`keel-full` 直接用
内嵌副本；随后解压内嵌 `web.tar.gz`、自动初始化本地库、以 local-only 模式起服务；
macOS 启动原生窗口，其他平台打开浏览器。`keel uninstall` 移除应用（默认保留数据，
`--purge` 才删）。需要完全
离线或受控内网时请下载 `keel-full`。Docker 用户仍可用 compose（PG 容器在 compose
里，二进制不内嵌）。

### Lite 构建（SQLite，不含 PostgreSQL）

`keel-lite` 是同一个 CLI，链接 SQLite 核心与 board 适配器。项目 `keel.toml`：

```toml
version = 1

[storage]
backend = "sqlite"
profile = "single"
sqlite_control = "./data/control.db"
sqlite_tenants = "./data/tenants"
```

```bash
./keel-lite serve --project . --config ~/.keel/config.toml
```

控制库是一个文件；每个租户在 `sqlite_tenants` 下有自己的文件，按需懒打开。不需要
PostgreSQL DSN、进程、运行时下载或 Docker。`keel-lite install` 按设计被拒绝（桌面应用
需要 PostgreSQL 来源）；`keel-lite start` 也不是 SQLite 路径——单项目用 `serve`，
多项目用 `daemon`。

### 首次下载镜像

`KEEL_DOWNLOAD_MIRROR`（别名 `KEEL_GH_PROXY`）接受前缀或 `{url}` 模板，同时作用于
精简版运行时下载与 `keel update`：

```bash
KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/ ./keel start
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel start
```

只有 GitHub host 会被改写；校验和与运行时归档都走镜像，请用 HTTPS 和你控制的镜像。
`keel-full` 完全不需要下载运行时。

### 多项目守护进程与监听器交接（`keel daemon`）

`keel daemon --config ~/.keel/config.toml` 按全局配置启动每个 `[[projects]]`：

```toml
[daemon]
restart = "on-failure"   # never | on-failure | always
log_dir = "~/.keel/logs"

[[projects]]
root = "/srv/keel/one"   # 含 keel.toml 的项目目录
isolate = true           # 受管子进程；省略/false = 进程内
```

- **Linux/macOS（`isolate = true`）**：daemon 只 bind 一次项目监听地址，通过带随机 token
  的 Unix control socket 用 SCM_RIGHTS 把 listening descriptor 交给每个 child；child
  崩溃或空闲重启不重新 bind、不丢端口，实测被杀后 0.184–0.195s 再次 ready（1s SLO）。
- **Windows / 无 fd 传递平台 = bounded rebind**：daemon 关闭自己的 listener，successor
  在有界窗口内重试 `net.Listen` 同一地址；窗口内新连接被拒绝。这是文档化降级，不是
  descriptor 交接。
- `isolate` 省略或 `false` 的项目在 daemon 进程内运行，各自 bind 自己的 `server.addr`；
  同一地址或同一存储身份的两个项目在启动前被拒绝。`keel-lite daemon` 使用同一套交接。

## 升级（无需签名）

桌面端的 **设置 → 关于 → 更新** 提供自定义升级界面：当前/最新版本、Release
notes、镜像地址、下载进度、错误/成功状态与安装重启；它与 CLI 共用
`internal/selfupdate`（SHA-256、原子替换、macOS 重签名）。界面调用
`/v1/settings/update/*`（`update.read` / `update.manage`），镜像与可选清单保存在
`$KEEL_HOME/update.json`（0600）。完整的界面与 NSH 边界说明见 `web/README.md`；
在声明 `updater` 块的原生 NSH 宿主上会改用 `nsh/updater` 的签名清单（源站由
`nsh.json` 固定，没有运行时镜像），Keel 的 Go `.app` 始终走 Keel 更新 API。

```bash
./keel update --check   # 只检查是否有新版本
./keel update           # 下载 → SHA-256 校验 → 原子替换
```

更新读取 GitHub Release 发布页（不走有 60 次/时限制的 API），按**当前运行变体**
（`keel` / `keel-full` / `keel-lite`）选择同名资产，用同版本 `SHA256SUMS.txt`
校验后替换。精简版保持精简，自包含版保持自包含，SQLite 版保持 SQLite。
镜像优先级：`--mirror` > `$KEEL_HOME/update.json` > `KEEL_UPDATE_MIRROR` >
`KEEL_DOWNLOAD_MIRROR` > `KEEL_GH_PROXY`；前缀与 `{url}` 模板都支持，thin
运行时的 PostgreSQL 下载共用同一套镜像规则。只有 GitHub host 会被改写；明文 HTTP
只允许回环地址（`localhost`、`127.0.0.1`、`::1`），其他更新/运行时 URL 必须 HTTPS。
不需要 Apple 公证或 Windows 代码签名：macOS `.app` 内替换后重新 ad-hoc 签名，
Windows 由退出后的小助手换掉运行中的 exe 再启动。`--force` 重装同版本，
`--manifest URL` 指向自建发布；`KEEL_UPDATE_MANIFEST` 可设默认值。
Windows 安装版未进 PATH 时用 `%LOCALAPPDATA%\Keel\keel.exe update`。

> v0.3.1 及更早的二进制没有 `update` 子命令，第一次升级需要手动下载；从 0.4.0 起可用。

## 设计目标

- **2GB 内存**装下 **100–200 个逻辑隔离租户**、每租户 5–10 并发、**1000 个持续会话**；
- **极致流式**：图片从存储 → base64 → HTTP 全程流式，绝不整图进内存；
- **无状态**：应用进程可任意 `kill -9`，重启后会话继续，不丢不重；
- **全链路反压**：网络带宽是首要上限，按请求尺寸分池，慢客户端可取消、可续传；
- **逻辑隔离**：单 PostgreSQL 库 + `tenant_id` + 复合索引（RLS 可选），不是每租户一个进程/库。

## 已实测

1000 个持续会话：每会话一条 SSE + 周期文本，单轮 1MiB 图片下载，客户端每流限速 50KB/s，
进程限制在 2GB cgroup（Linux/arm64）：

| 指标 | 结果 |
|---|---|
| 并发会话 | **1000**（1000 条 SSE 同时在线） |
| 图片 | 一轮内 **800 张 1MiB 图完成**（1.12GB base64 出站；另 200 张按尺寸分池返回 429，客户端重试） |
| SSE 稳定性 | **0 次硬错误**（429 准入反压由客户端按 `Retry-After` 重试，不计硬错误） |
| 吞吐 | 18.6 MB/s（客户端限速主导，非服务端上限） |
| 延迟 | p50 28.9s / p95 31.4s（= 1.4MB ÷ 50KB/s，服务端附加≈0） |
| 2GB cgroup 峰值 | **640MB（29.8%）**，未 OOM（`memory.peak` 口径，`GOMEMLIMIT=1.5GiB`；双进程 handoff 峰值 656MB/32.0%） |
| 反压 | 1761 次 429（Medium 档 40% 容量上限；快速拒绝并按 `Retry-After` 重试） |
| 无状态 E2E | **8/8**（`cmd/e2e/main.go:86-95`）：requestId 幂等、SSE 游标、blob 续传、重试追加、agent 回复、模型/工具执行中 `SIGKILL` 恢复、100 会话 2000 事件序列连续 |
| 服务图验收 | 全仓 `-race` 31 包 0 失败 · PI conformance **674**（0 失败/1 跳过）· R1 差分 102 路径/12 条规则全部命中 · SIGTERM 排水 8/8 与 in-flight 探针 4/4 · chaos：kill 10 次故障 + handoff 6 轮换代（接班由 `runtime_instances`/`handoffs`/`owner_epoch` 证明）——见 [docs/SERVICE-GRAPH.md](docs/SERVICE-GRAPH.md) |

## 架构

```
                    ┌──────────────────────────────────────┐
   HTTP/SSE  ──────▶│  Keel (Go, 1 process)                 │
   (1000 conn)      │  ┌─────────┐ ┌─────────┐ ┌────────┐  │
                    │  │ API/SSE │ │ Harness │ │ Blob   │  │
                    │  │  lane   │ │ loop    │ │ stream │  │
                    │  └─────────┘ └─────────┘ └────────┘  │
                    └───────┬───────────────┬──────────────┘
                            │               │
                   PostgreSQL (single DB)    local NVMe CAS
                   events/checkpoints/blobs  originals/large blobs
```

- **事件日志是唯一真值**：每次状态变化一行 append-only 事件，checkpoint 只是投影；
- **SSE 续传**：`Last-Event-ID`/`after` 游标 + `LISTEN/NOTIFY` 唤醒 + 心跳；
- **64KiB 分块 blob**：`base64.NewEncoder`/整块 `Encode` + `io.Copy`，4 个 base64 字符 ≡ 3 个源字节，
  所以任意 wire offset 都能无损续传；
- **反压三层**：阻塞 `Write` 提供天然背压，全局 token bucket 塑形总带宽，per-write deadline 杀慢客户端。

详细设计：[PI 对齐基线](docs/PI-PARITY.md) · [官方测试对齐矩阵](docs/PI-CONFORMANCE.md) · [架构与决策](docs/ARCHITECTURE.md) · [反压设计](docs/BACKPRESSURE.md) ·
[存储调研](docs/BLOB-STORAGE-RESEARCH.md) · [文件协议](docs/FILE-PROTOCOL.md) · [运行手册](docs/RUNBOOK.md) ·
[Harness 产品层](docs/HARNESS.md)（对外文档：<https://keel.jixoai.com>）

## 技术栈

| 层 | 选择 |
|---|---|
| 语言 | **Go 1.27.3** |
| 智能体引擎 | 从 [pigo](https://github.com/smallnest/pigo)（MIT）搬运最小必要代码后改造；不 fork |
| 状态存储 | **PostgreSQL 18**（单库 + `tenant_id`） |
| 接入 | `net/http`（SSE 与图片流）、pgx/v5 |
| 图片 | PG 64KiB 分块 `bytea`（≤1MiB）＋ 本地内容寻址存储（>1MiB） |
| 反压 | 全局带宽桶 + 三类分池 + 有界 worker + 慢客户端取消 + Range/offset 续传 |

## 从源码运行

```bash
git clone https://github.com/jixoai/keel.git && cd keel

# 1. 构建 CLI
go build -o keel ./cmd/keel

# 2. 一键本地产品（首次自动初始化本机 PostgreSQL 18，无 Docker）
./keel start

# 单项目模式使用分层配置（全局 < keel.toml < keel.local.toml）
cat > keel.toml <<'TOML'
version = 1

[server]
addr = "127.0.0.1:13750"
auth = "local-only"
tenant = "11111111-2222-3333-4444-555555555555"

[storage]
backend = "postgres"
dsn_env = "KEEL_DSN"
TOML
KEEL_DSN='postgres://…' ./keel serve --project .
```

`keel start` 会自动初始化本机 PostgreSQL 18 集群（默认 `$KEEL_HOME/dev-pg`，未设置时
`~/.keel/dev-pg`；仅回环、随机 0600 密码），不需要 Docker，也不需要先执行建库命令。
`keel serve` / `keel daemon` 只从分层配置读取存储、监听、认证与模块拓扑，不再读取
`KEEL_DSN` 等旧拓扑变量；`KEEL_NO_AUTO_DB=1` 只影响 `keel start`/`keel admin`。
`keel db status|stop|reset --yes` 用于管理本地集群，`keel db start` 仍可显式启动。

**已有 PG 或偏好容器**：`keel` 只认一个 PostgreSQL 18 DSN，任选其一——

```bash
# 已有本机实例
createdb keel && export KEEL_DSN='postgres://<user>@127.0.0.1:5432/keel?sslmode=disable'

# 或一次性容器（与 dev-pg 同为 13741，不要同时开）
docker run -d --name keel-pg -e POSTGRES_PASSWORD=runtime -e POSTGRES_DB=runtime \
  -p 13741:5432 --memory=2g postgres:18
export KEEL_DSN='postgres://postgres:runtime@127.0.0.1:13741/runtime?sslmode=disable'
```

少数验收脚本默认找名为 `keel-pg` 的容器，但都可用 `KEEL_DSN`/`KEEL_TEST_DSN` 指向本机库；
只有 `scripts/acceptance-perf.sh` 的 2GB cgroup 电池确实需要 Docker/Linux——这是 E0 容器电池
标「平台受限」的原因，原生电池（conformance/mcp-apps/external/core）不依赖它。

完整命令（测试、E2E、压测、2GB cgroup 复跑）见 [docs/RUNBOOK.md](docs/RUNBOOK.md)。

### 本地评审服务器（账号登录 / Bot key）

`scripts/serve-local.sh` 从**个人 env 文件**读取 `KEEL_DSN` / `KEEL_SERVE_TENANT` /
`KEEL_SECRET_KEY` / `KEEL_SERVE_ADDR`，再启动 `keel serve`。会话 token/租户密钥签名密钥与 DSN
因此不出现在命令行、shell 历史或 `ps` 输出里。

```bash
scripts/serve-local.sh --build   # 编译并前台启动
scripts/serve-local.sh --stop    # 停止
```

- **人类**用账号用户名 + 密码登录（`KEEL_ACCOUNT_USERNAME` / `KEEL_ACCOUNT_PASSWORD`，或
  `--password-file`）；第一次用 CLI/TUI 前先登录，登录后每个请求带 `Authorization: Bearer`。
- **机器客户端**用绑定到具体 Bot 的 key（`KEEL_AGENT_TOKEN`，`keel_bot_...`），不走浏览器登录。
- 空库首次启动：运行 `keel admin bootstrap`（或设置 `KEEL_BOOTSTRAP_TOKEN`），在浏览器用一次性
  setup token 设置首个超管；密码设置即完成，直接进入应用。脚本只提示，不打印令牌。
- 旧的 `KEEL_SERVE_PASSWORD` 已删除且不被脚本读取；旧 cookie、旧 API key、
  旧 `agents`/`agent_teams` schema 均不兼容，升级即重新初始化账号（alpha 零兼容）。

env 文件路径：`FDE2E_ENV_PERSONAL`，默认取主仓根目录的 `.env.personal`（gitignored）；
本 worktree 会自动向上解析三层。需要新增变量时只改那个文件，脚本本身不保存任何凭据。
术语与旧词对表见 [docs/PRODUCT-TERMS.md](docs/PRODUCT-TERMS.md)。

### Board（keel-board v0.2.0）

`keel.toml` 的 `[modules.board] enabled = true` 时，`keel serve` 挂载
`github.com/jixoai/keel-board@v0.2.0`（commit
`7813e4da67234920fb710f60fec76b5221513d7a`，Apache-2.0；见 `NOTICE`）：

- **API**：`/v1/board/*`（频道/消息/线程/任务/claim/needs/SSE/审计/sync 管理）；沿用 keel
  登录与 Bot key，不新增认证方式。
- **权限**：`board.read` / `board.write` / `board.manage` 三个权限键 + 频道
  `resource_relations`（`resource_type=board_channel`，viewer/editor/owner，最近祖先继承）。
  镜像任务动作按频道关系校验；默认运营组 `tenant-admin`/`bot-operator` 获得 mirrored
  channel 的 owner（`bot-operator` 预设含 `board.read/write`，不含 `board.manage`）。
  创建频道者自动成为 owner；不可读频道返回 404，可读但无写权限返回 403。
- **存储**：board 自己的迁移（`board_*`）在启动时幂等执行；RLS 读 `keel.tenant_id`，与 keel
  既有的 `app.tenant_id` 策略互不覆盖。**board 默认 disabled：只有 `[modules.board]
  enabled = true` 才启用；backend/dsn_env/schema/sqlite_path 都来自同一张表，绝不继承
  core `[storage]` 来源**。`modules.board.backend` 可省略并只按 dsn/sqlite_path 推断，未知或
  混合来源直接报错。PostgreSQL board 必须显式设 `modules.board.schema`，且不能是
  `public`/`pg_catalog`/`information_schema`/`pg_toast`（大小写不敏感，长度 ≤63）；board 配置行与 board 表同 schema。
  `backend = "sqlite"` + `profile = "single"` + `sqlite_path = "…"`
  可把 board 数据放进独立 SQLite 文件：board 适配器自建 schema、WAL/`synchronous=FULL`、
  0600 文件，每条语句带 `tenant_id`（SQLite 无 RLS）；board 不共享 core 的 PG 池，也不用 pgx
  打开该文件。普通 SQLite path 不允许 `=`/空白/`?`/`#`；`sqlite:`/`file:` 可保留 `=`/空白，
  但仍拒绝 `?`/`#`（query/fragment 一律不支持）。SQLite driver 只在
  `-tags keel_board_sqlite` 构建中链接；cluster profile 会在创建文件前以
  `storage.ErrUnsupported` 拒绝。
  SQLite 承载 board 域数据（log、sync 队列、audit、automation）与 board 自有的配置表
  （`board_tenant_sync_entries` / `board_tenant_blob_keys`，由 board storage namespace 管理）；
  **附件字节仍走 keel blob store，凭据仍在 keel 的 `tenant_secrets`**。
- **实时**：`GET /v1/board/events`（Last-Event-ID、频道/标签过滤、15s 心跳、55s 重连）。
- **观测**：board 指标并入 `GET /metrics`（`board_*`）；拒绝写 `auth_events`
  （`permission.denied`）；sync 运维审计写 `board_audit`，均不含正文/secret。
- **开关**：三层默认关闭。部署级 `[modules.board] enabled = true` 是前置开关；tenant 配置
  `board.enabled` 与 `board.sync.enabled` 再逐租户开启（`{"board":{"enabled":true,
  "sync":{"enabled":true}}}`）。关闭时 `/v1/board/*` 返回 404 `board_disabled`，
  sync/source/webhook 返回 404 `sync_disabled`，webhook 在任何读取/写入前拒绝。
- **平台 webhook**：`POST /webhooks/{key}` 不走 board 会话认证，由对应 provider 验签；
  未配置 entry 时 fail closed。
  Chat SDK bridge `POST /v1/board/sync/bridge/{key}/events` 用 HMAC v1 + nonce，不经会话。
- **Sync**：tenant 配置只存 `secret_ref`（tenant secret 名称），凭据在 keel 的
  `tenant_secrets`（`KEEL_SECRET_KEY`）加密存储。`POST/PATCH /v1/board/sync/entries`
  （`board.manage` + `secret.write`）创建/启停/轮换/路由；`routes` 目标频道必须已存在且
  自身或祖先至少有一条 `board_channel` relation，否则 400（先 `POST /v1/board/channels`
  创建/认领；认领要求自身/祖先/后代均无 relation；`enabled:false` 可先 staging）；
  启停即时生效，创建/轮换/路由变更在重启后装载（变更期间 entry 在 board sync store 中停用，
  旧凭据不会继续服务）。
  inbox/outbox、board 事件订阅、watcher/schedule worker 随 `keel serve` 启动；
  每 5s 跟随 tenant flags、durable entry 与凭据指纹，关闭/停用/轮换即暂停，多副本由同一
  durable row 收敛。board 附件的字节走 keel blob store（真实读写，不再 501）。
- **部署入口**：Dockerfile/`cmd/runtime` 不含 board；board 只在 `keel serve` 中启用。
- **Phase 2 契约（keel 挂载层，board 模块未改）**：`GET /v1/board/me` 返回当前 actor /
  account / bot、tenant、`can.board.*` 与可读频道的 can 映射（未认证 401，跨租户只看到本租户）。
  所有含 task 的 JSON 响应（`/tasks`、`/messages*`、`/threads*`、任务动作、batch）补
  `moves[]`（唯一动作来源）、`archived`、`mirror{source,readOnly,bridge}`、`origin`；
  `/sync/entries|status` 合并 keel 的凭据状态，无法测量的 lag 明确为 `null`。SSE 事件、
  状态码、内容类型与错误体保持原样；`moves` 由频道关系与 board 状态推导，不伪造权限。
- **任务面 UI**：nsh 的 `/board`（web 与 TUI 同源）是唯一任务面：队列（状态/频道/标签/
  owner/for/归档）、任务卡（只渲染服务端 `moves`）、线程与 Composer、租约倒计时/丢失提示、
  SSE live、sync 状态与 watcher/schedule 启停；五态、390/768/1024/1440、键盘可达。
  旧 `/superagent` web/TUI 页面、只读数据源与 `/v1/superagent` 只读/运营 API 已删除；
  旧脚本归档在 `scripts/archive/retired-superagent/`，旧地址返回 404 历史页。
- **superagent 插件**：`keel.superagent` 声明 `requires: [board]`，自有 storage namespace
  （独立文件/schema + 迁移账本）承载 `superagent_*` 表
  （ticket/assignment/attention/outbox/subscription/cursor/report/lease）与
  `superagent_board_links` 身份映射；board 缺失/禁用时插件是 `PENDING`，不会半装载。
  tenant 文档 `board.superagent.{mirror,channel}`（默认 `false/"superagent"`）只控制
  Ticket→board 投影：Ticket/Assignment/Attention/report 单向写为 board 任务/claim/blocked/
  回复（`KEEL_SECRET_KEY` 派生确定性 claim token，缺失即 fail closed），board 任务也会经
  board 服务导入为 ticket，再由正常 dispatch 创建带 worker session 的 assignment。旧 `superagentboard` 镜像/命令桥已删除
  （破坏性变更）：board 动作不再回呼 supervisor，superagent 的 ticket 仍是真值，
  `/v1/superagent` 运营 API 保留在 superagent 插件服务上；board 是唯一任务面。

运行细节（DSN 角色、迁移、tenant 开关、entry/secret 配置、验收与 E2E 命令）见
[docs/RUNBOOK.md](docs/RUNBOOK.md#boardkeel-board-v020)。Phase 2 最终验收：
`KEEL_TEST_DSN=… scripts/board-phase2-gates.sh`（独占全量 TUI + Go + UI 证据 + 文件覆盖）。

## 状态与路线

**可运行底座 + PI 对齐**（2026-11-06）。已实现：PG schema、64KiB 分块 blob、流式 base64、
SSE 续传、三类分池与全局带宽；**Harness 执行**——事件溯源上下文、持久 run（租约 +
`FOR UPDATE SKIP LOCKED`）、工具执行、崩溃恢复（模型调用中 / 工具执行中 kill 均可续跑）；
以及 **PI 能力的宿主装配**——system prompt sections、Skills（`SKILL.md` + 按需加载）、
Hooks（扩展事件 + 命令钩子）、Compaction（PI policy + checkpoint 事件）、MCP（stdio /
Streamable HTTP / `mcp.json` / OAuth provider 接口）、Durable tasks（提交/生成/嵌套工具/
结构化输出）、Telemetry（span/metric/store）。
正在补：MCP 交互式 OAuth 登录（discovery/loopback/PKCE）、durable 存储投影（PG 只落
tasks/submissions，inbox/live/nested docs 仍由宿主存储承担）、租户配额/RLS、缩略图与 TTL 回收、CI/部署。

路线与「做到什么程度算好」以 **[docs/MATURITY.md](docs/MATURITY.md)** 为准：
每个能力按 G0（规格）→ G1（单机）→ G2（崩溃一致）→ G3（可观测）→ G4（生态兼容）→
G5（规模与运维）六级验收，**GA = 六项能力全部 G5**。规划见
[openspec/changes/keel-ecosystem](openspec/changes/keel-ecosystem/proposal.md) 与
[openspec/changes/keel-ga](openspec/changes/keel-ga/proposal.md)。

## 与 pigo 的关系

pigo 是 MIT 许可的 Go 版 pi Agent。Keel **不 fork**，只搬运并改造以下模块（保留原始版权头）：

- `provider`（OpenAI/Anthropic/OpenRouter/Ollama 协议与流式）
- `runtime` 的 agent loop（两层循环、工具轮、停止原因）
- `agenttool` 的工具执行器（并行/流式/结果裁剪）
- `compaction`（上下文压缩）
- `agentcore` 的内容类型（text/thinking/toolCall/toolResult/image）

不搬：CLI/TUI/REPL、session JSONL、trust、plugin/pkgmgr、pigo 的 selfupdate（Keel 的更新器另行实现）、内置 coding 工具。
pigo 的 `Session` 是有状态、非并发安全的，且 SDK 没有历史注入/图片输入——这些由 Keel 重做。
来源与 pin commit 见 [docs/UPSTREAM.md](docs/UPSTREAM.md)。

## License

[Apache-2.0](LICENSE)。从 pigo 搬运的文件保留 MIT 版权声明，全文见
[third_party/pigo-LICENSE](third_party/pigo-LICENSE)；归属说明见 [NOTICE](NOTICE)。
