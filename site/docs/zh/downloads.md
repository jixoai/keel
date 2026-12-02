---
title: 下载
---

# 下载 keel

keel 0.9.2 每个平台交付**三种变体**，都内嵌压缩后的网页客户端与 README：

- **`keel`**（默认，推荐）——精简版：不含 PostgreSQL 字节。首次 `start`/`install`
  从同一 Release 下载 PostgreSQL 18 运行时，校验 SHA-256 后解到
  `$KEEL_HOME/runtime/<version>`。
- **`keel-full`**——自包含：同一个应用内嵌 PostgreSQL 18 运行时，不需要下载，
  可完全离线运行。
- **`keel-lite`**——SQLite 核心 + board 适配器与网页客户端；从不内嵌也从不下载
  PostgreSQL，用 `keel.toml` 选择 SQLite 项目。

> **Windows 用户请使用 v0.6.2 或更高版本。** v0.6.0 的首次启动会在 PostgreSQL
> ready 后卡住；v0.6.1 修复了这一点，但 `KEEL_HOME` 含中文时仍会失败。v0.6.2
> 把内嵌 runtime 解到 ASCII 缓存，数据库仍留在 `KEEL_HOME`。

**当前版本：`v0.9.2`**（1.0 之前；小版本之间可能有不兼容变更。）v0.9.2 每个平台
都有下面的完整矩阵：精简 `keel`、自包含 `keel-full`、SQLite `keel-lite`，外加独立的
PostgreSQL 运行时与网页客户端产物。

v0.7.1 是历史版本：它早于这套矩阵，其平台归档包含自包含的 `keel`（角色等同今天的
`keel-full`）与 `keel-lite`；没有独立的 `keel-full` 或 `keel-pg-*` 资产。v0.7.1
二进制没有变体标记，`keel update` 会按旧的精简资产名更新；要继续保持自包含，请显式
下载 `keel-full`。

## v0.9.2 发布形态

| 产物 | 变体 / 内容 | PostgreSQL |
|---|---|---|
| `keel-<version>-<os>-<arch>`（`.tar.gz`；Windows 为 `.zip`） | `keel`——默认精简版，内嵌网页客户端与 README | 首次 `start`/`install` 下载，SHA-256 校验 |
| `keel-full-<version>-<os>-<arch>`（`.tar.gz`；Windows 为 `.zip`） | `keel-full`——自包含 | 内嵌，可完全离线 |
| `keel-lite-<version>-<os>-<arch>`（`.tar.gz`；Windows 为 `.zip`） | `keel-lite`——SQLite 核心 + board 适配器与网页客户端 | 无（从不内嵌、从不下载） |
| `keel-pg-<pg-version>-<os>-<arch>.txz` | 精简版首次启动下载的 PostgreSQL 18 运行时 | 运行时资产 |
| `keel-web-<version>.zip` | 打包的网页客户端（可选，供 `serve -web-dir`） | — |
| `SHA256SUMS.txt` | 每个产物一行 SHA-256 | — |

macOS arm64 + PostgreSQL 18.7.0 对 v0.9.2 实测；归档字节会随 tar 时间戳轻微变化：

| 产物 | 二进制 | 归档 |
|---|---:|---:|
| `keel`（默认精简） | 74.1 MB | 49.4 MB |
| `keel-full`（自包含） | 145.8 MB | 121.2 MB |
| `keel-lite`（SQLite） | 78.9 MB | 51.4 MB |
| `keel-pg-18.7.0-darwin-arm64.txz` | — | 67.9 MB |
| `web.tar.gz`（所有变体内嵌） | — | 15.8 MB |

精简版首次启动总计约 **117.3 MB**（49.4 MB 归档 + 67.9 MB 运行时）；已有运行时或使用
`keel-full` 的用户不会下载它。内嵌网页负载是一个约 15.8 MB 的 `web.tar.gz`，所有变体
都在启动时解到 `$KEEL_HOME/runtime/<version>/web`。

macOS 归档还内嵌 **NSH 原生客户端**（18.7 MB arm64 / 20.5 MB x86_64）：
`keel install` 生成 `~/Applications/Keel.app`，双击打开原生 AppKit 窗口，不再打开浏览器。
Linux / Windows 继续使用网页客户端，原生打包为后续平台。macOS arm64 为实测；其他平台为
交叉构建，Windows 实机验收仍待完成——不要把交叉编译绿灯当成 Windows 验收。

## 下载 v0.9.2

每个归档只含自己的二进制与 `README.md`。

| 平台 | `keel`（精简，推荐） | `keel-full`（离线） | `keel-lite`（SQLite） |
|---|---|---|---|
| macOS · Apple 芯片 | [keel-0.9.2-darwin-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-darwin-arm64.tar.gz) | [keel-full-0.9.2-darwin-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-full-0.9.2-darwin-arm64.tar.gz) | [keel-lite-0.9.2-darwin-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-lite-0.9.2-darwin-arm64.tar.gz) |
| macOS · Intel | [keel-0.9.2-darwin-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-darwin-amd64.tar.gz) | [keel-full-0.9.2-darwin-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-full-0.9.2-darwin-amd64.tar.gz) | [keel-lite-0.9.2-darwin-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-lite-0.9.2-darwin-amd64.tar.gz) |
| Linux · x86-64 | [keel-0.9.2-linux-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-linux-amd64.tar.gz) | [keel-full-0.9.2-linux-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-full-0.9.2-linux-amd64.tar.gz) | [keel-lite-0.9.2-linux-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-lite-0.9.2-linux-amd64.tar.gz) |
| Linux · arm64 | [keel-0.9.2-linux-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-linux-arm64.tar.gz) | [keel-full-0.9.2-linux-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-full-0.9.2-linux-arm64.tar.gz) | [keel-lite-0.9.2-linux-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-lite-0.9.2-linux-arm64.tar.gz) |
| Windows · x86-64 | [keel-0.9.2-windows-amd64.zip](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-windows-amd64.zip) | [keel-full-0.9.2-windows-amd64.zip](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-full-0.9.2-windows-amd64.zip) | [keel-lite-0.9.2-windows-amd64.zip](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-lite-0.9.2-windows-amd64.zip) |

PostgreSQL 运行时（精简版首次启动自动选择对应资产）：

| 平台 | 运行时 |
|---|---|
| macOS · Apple 芯片 | [keel-pg-18.7.0-darwin-arm64.txz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-pg-18.7.0-darwin-arm64.txz) |
| macOS · Intel | [keel-pg-18.7.0-darwin-amd64.txz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-pg-18.7.0-darwin-amd64.txz) |
| Linux · x86-64 | [keel-pg-18.7.0-linux-amd64.txz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-pg-18.7.0-linux-amd64.txz) |
| Linux · arm64 | [keel-pg-18.7.0-linux-arm64.txz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-pg-18.7.0-linux-arm64.txz) |
| Windows · x86-64 | [keel-pg-18.7.0-windows-amd64.txz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-pg-18.7.0-windows-amd64.txz) |

网页客户端与校验和：[keel-web-0.9.2.zip](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-web-0.9.2.zip) ·
[`SHA256SUMS.txt`](https://github.com/jixoai/keel/releases/download/v0.9.2/SHA256SUMS.txt) ·
[v0.9.2 发布页](https://github.com/jixoai/keel/releases/tag/v0.9.2)

## 启动

```bash
# 默认精简版：首次运行会下载 PostgreSQL。
chmod +x keel
./keel install        # macOS：生成 ~/Applications/Keel.app（本机 ad-hoc 签名，不公证）
./keel start          # 任意平台原地启动（Windows 首次运行自动注册）

# 自包含 / 离线：改用 keel-full 归档
chmod +x keel-full
./keel-full start
```

`keel start` / `keel install` 只准备一次运行时：

- 精简 `keel` 从同一 Release 取 `SHA256SUMS.txt` 与
  `keel-pg-<pg-version>-<os>-<arch>.txz`，校验 SHA-256，把归档流式写入临时文件并解到
  `$KEEL_HOME/runtime/<version>/pg`（标记 `.pg-ready`）；
- `keel-full` 直接解内嵌副本，不访问网络；
- 两种情况都会把内嵌 `web.tar.gz`（约 15.8 MB）解到
  `$KEEL_HOME/runtime/<version>/web`。

随后初始化仅回环的本地 PostgreSQL 集群，以 local-only 模式在
`http://127.0.0.1:13750` 起 Harness 并打开浏览器。数据在 `$KEEL_HOME`（默认
`~/.keel`）；`keel db status|stop|reset --yes` 管理本地集群。`keel install` 还会写一个
`~/.local/bin/keel` 启动器（只覆盖自己生成的文件），所以装了 `.app` 也能直接
`keel update` / `keel db`；该目录不在 PATH 时会打印提示。`keel uninstall` 移除应用但
保留数据，`--purge` 才删。

### 镜像与更新设置

同一套镜像设置同时覆盖首次 PostgreSQL 下载与 `keel update`。桌面产品的
**设置 → 关于 → 更新** 卡片（受 `update.read` / `update.manage` 权限门保护）把镜像与
可选清单写入 `$KEEL_HOME/update.json`（0600），并调用 `/v1/settings/update/*` API。

镜像优先级，从高到低：

1. `keel update --mirror`
2. `$KEEL_HOME/update.json`
3. `KEEL_UPDATE_MIRROR`
4. `KEEL_DOWNLOAD_MIRROR`
5. `KEEL_GH_PROXY`

每个值可以是 gh-proxy 前缀或含 `{url}` 的模板；`{url}` 会做 URL 转义：

```bash
./keel update --mirror https://ghproxy.example/
./keel start   # 配合 KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel start
```

只有 GitHub host 会被改写；本地/自建 URL 原样通过。校验和文件与运行时归档都走镜像，
所以请用你控制的镜像。明文 HTTP 只允许回环地址（`localhost`、`127.0.0.1`、`::1`）；
其他更新或运行时 URL 必须是 HTTPS。校验和能发现截断、损坏或拿错资产，但不能替代对
镜像或发布账号的信任。`keel-full` 完全不需要下载运行时。

在声明了 `updater` 块的原生 NSH 宿主上，“关于”卡片会改用 `nsh/updater`：该路径校验
签名清单，清单源站由应用包（`nsh.json`）固定，因此没有运行时镜像字段，Keel 的镜像设置
也不适用。Keel 的桌面二进制是 Go `.app`，没有这个块，所以始终走 Keel 更新 API。

### Lite 构建（SQLite，不含 PostgreSQL）

`keel-lite` 是 SQLite 构建。让它指向一个在 `keel.toml` 里选择 SQLite 的项目：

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

控制库是一个文件；每个租户在 `sqlite_tenants` 下有自己的文件，按需懒打开。
不需要 PostgreSQL DSN、进程、运行时下载或 Docker。`keel-lite install` 按设计被拒绝
（桌面应用需要 PostgreSQL 来源）；`keel-lite start` 也不是 SQLite 路径——单项目用
`keel-lite serve`，多项目用下面的 `keel-lite daemon`。

## Daemon 与监听器交接

`keel daemon` 按全局配置（`~/.keel/config.toml`，或 `--config <path>`）启动每个
`[[projects]]`：

```toml
[daemon]
restart = "on-failure"   # never | on-failure | always
log_dir = "~/.keel/logs" # 每项目日志；空 = 继承 stdio

[[projects]]
root = "/srv/keel/one"   # 含 keel.toml 的项目目录
isolate = true           # 受管子进程
```

在 Linux 与 macOS 上，`isolate = true` 的项目由 daemon 只 bind 一次监听地址，
再通过带认证的 Unix socket（SCM_RIGHTS）把 listening descriptor 交给每个 child；
child 被杀或空闲重启后在同一端口不到一秒内恢复服务，不重新 bind。Windows 没有
可移植的 descriptor 传递，使用文档化的 **bounded rebind**：daemon 关闭自己的
listener，successor 在有界窗口内重试对同一地址 `net.Listen`，窗口内新连接被拒绝。
`isolate` 省略或 `false` 的项目在 daemon 进程内运行，各自 bind 自己的 listener，
不涉及交接。

同样的模式适用于 lite 构建：`keel-lite daemon` 监管 `keel-lite serve` 子进程，
并使用同一套监听器交接。

## 升级

```bash
./keel update --check   # 只检查有没有新版本
./keel update           # 下载 → SHA-256 校验 → 替换当前二进制
```

更新读取 GitHub Release 发布页（不走有 60 次/时限制的 API），按**当前运行变体**
（`keel` / `keel-full` / `keel-lite`）选择同名资产，用同版本 `SHA256SUMS.txt`
校验后替换。精简版保持精简，自包含版保持自包含，SQLite 版保持 SQLite。

桌面产品在 **设置 → 关于 → 更新** 提供同一条路径：当前/最新版本、Release notes、
下载进度，以及 `staged` / `installing` / `restart-required` / `error` 状态；镜像与
可选清单保存在 `$KEEL_HOME/update.json`。镜像优先级与 NSH 适配器边界见
[镜像与更新设置](#镜像与更新设置)。命令行 `--mirror` / `--manifest` 只覆盖本次运行。

不需要 Apple 公证或 Windows 代码签名：macOS `.app` 内替换后重新 ad-hoc 签名，
Windows 由退出后的小助手换掉运行中的 exe 再启动。`--force` 重装同版本，
`--manifest URL` 指向自建发布；`KEEL_UPDATE_MANIFEST` 可设默认值。
Windows 安装版未进 PATH 时用 `%LOCALAPPDATA%\Keel\keel.exe update`。

## Docker 变体

镜像与 compose 用 PostgreSQL service，不内嵌数据库：

```bash
docker compose up -d --build
```

原生二进制与 Docker 变体共用同一个服务端与网页客户端。

## 校验你下到的东西

```bash
curl -LO https://github.com/jixoai/keel/releases/download/v0.9.2/SHA256SUMS.txt
curl -LO https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-linux-amd64.tar.gz
shasum -a 256 -c SHA256SUMS.txt --ignore-missing
```

精简版的运行时资产同样校验：它的 SHA-256 在同一份 Release 的
`SHA256SUMS.txt` 里，`keel start` 拒绝解压不匹配的归档。

## 说明与边界

- **下载的二进制没有代码签名。** macOS 可能隔离它：先执行
  `xattr -dr com.apple.quarantine ./keel`。`keel install` 生成的 `.app` 在本机
  ad-hoc 签名，不走公证。
- **三种变体，同一个 CLI。** `keel` 是精简版，首次使用下载 PostgreSQL 运行时；
  `keel-full` 内嵌它，可离线；`keel-lite` 用 SQLite，从不接触 PostgreSQL。三者都在
  `$KEEL_HOME` 下使用仅回环集群或 SQLite 文件。
- **精简版首次运行需要网络。** 约 67.9 MB 的运行时下载经过 SHA-256 校验；失败会重来，
  不会续传半个归档。已有 `$KEEL_HOME/runtime/<version>/pg` 树会被直接复用。离线或受控
  内网请选 `keel-full`。
- **1.0 之前。** Harness API 有版本（`apiVersion: v1`），但产品面仍会变；插件契约是稳定部分。
- **Alpha 零兼容。** 旧环境变量与旧账号 schema 不再支持；旧库会拒绝启动并打印重建指引。
- **镜像。** GitHub 慢时设置 `KEEL_UPDATE_MIRROR`、`KEEL_DOWNLOAD_MIRROR` 或
  `KEEL_GH_PROXY`，或在 **设置 → 关于 → 更新** 里保存镜像
  （`$KEEL_HOME/update.json`）。优先级与 HTTPS/回环规则见上文。通用 GitHub 代理
  `https://gh.fde2e.tweb.xin/` 与 `https://ghfast.top/https://github.com/…` 遵循同一
  路径规则。
