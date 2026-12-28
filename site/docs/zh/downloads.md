---
title: 下载
---

# 下载 keel

发布线每个平台只交付**一个 `keel` 归档**。二进制内嵌压缩后的网页客户端、平台原生客户端
（有则内嵌）、README 与 **SQLite 存储引擎**；`keel start` 不需要数据库进程、DSN 或
Docker。PostgreSQL 是可选的**外部** `[[storage.mounts]] engine = "postgres"` mount，
不内嵌也不下载。

没有 `keel-full`、`keel-lite` 或 `keel-pg-*` 资产，也没有 PostgreSQL 运行时需要下载。
旧变体不会被原地更新；请从 `keel` 归档重装，并删除旧二进制。

当前版本见 [GitHub Releases](https://github.com/jixoai/keel/releases/latest)（1.0 之前；
小版本之间可能有不兼容变更）。

## 一行命令安装

```bash
# macOS / Linux
curl -fsSL https://keel.jixoai.com/install.sh | sh

# Windows PowerShell 5.1 与 7（raw.githubusercontent.com 以 text/plain 提供）
irm https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1 | iex
```

脚本**不带版本号**，运行时解析最新 GitHub Release（不走 GitHub API）。它识别
OS 与 CPU 架构，通过与 `keel update` 相同的可选镜像下载对应 `keel` 归档与同一版本的
`SHA256SUMS.txt`，解包前校验 SHA-256，再确认二进制报告的版本与解析到的版本一致，
最后才改动安装位置：

| 平台 | 安装位置 | 行为 |
|---|---|---|
| macOS | `~/Applications/Keel.app` + `~/.local/bin/keel` shim | 用校验后的二进制执行 `keel install --no-open --force`（本机 ad-hoc 签名，不公证） |
| Linux | `~/.local/bin/keel` | 原子替换；拒绝覆盖符号链接或非普通文件 |
| Windows | `%LOCALAPPDATA%\Keel\keel.exe` | 执行 `keel.exe install --no-open --force`，注册当前用户 `keel` scheme 与开始菜单快捷方式 |

不用 `sudo`，不写系统目录，不需要交互输入。重复运行是幂等的；校验和、版本发现、下载、
归档成员或版本检查任一步失败，旧安装都保持原样。`KEEL_INSTALL_DRY_RUN=1` 会跑完所有
检查并打印计划安装位置，但不改任何文件。

shell 脚本位于显式根路径 `/install.sh`；PowerShell 脚本的规范下载地址是
`https://keel.jixoai.com/install.ps1`。GitHub Pages 是静态托管，不能像 vite.plus
那样按 `User-Agent` 分发 `/` 或 `/ps1`，请使用这些显式路径而不是裸域名。GitHub Pages 以
`application/octet-stream` 提供 `.ps1`。PowerShell 7 对两种地址都能解码；在
GitHub 托管的 windows-latest runner 上，Windows PowerShell 5.1 的 `irm` 对该内容类型
返回字符串（CI 测试记录了这一事实），但部分 5.1 构建可能返回 `byte[]`（直接 `| iex`
会失败）；因此 5.1 的文档一行命令从 `raw.githubusercontent.com` 读取同一文件
（`text/plain; charset=utf-8`），在 5.1 上无歧义。若要在 Windows PowerShell 5.1 上使用
站点地址，需显式解码：

```powershell
$s = irm https://keel.jixoai.com/install.ps1
if ($s -is [byte[]]) { $s = [System.Text.Encoding]::UTF8.GetString($s) }
$s | iex
```

Windows PowerShell 5.1 安装 2025 年 12 月安全更新（KB5074596 / CVE-2025-54100）后，
`Invoke-WebRequest`（在 5.1 中也是 `curl` 别名）在未传 `-UseBasicParsing` 时会弹出
“Script Execution Risk” 确认提示（该提示针对 `Invoke-WebRequest`）。文档一行命令使用的是
`irm`（`Invoke-RestMethod`）；若更想用 `iwr`，请加开关并使用 text/plain 源：
`iex (iwr -UseBasicParsing https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1).Content`。

Windows 只发布 `amd64` 资产；Windows `arm64`/`x86` 会收到明确拒绝信息。

镜像规则与 `keel update` 相同：`KEEL_DOWNLOAD_MIRROR`（别名 `KEEL_GH_PROXY`；也接受
`KEEL_UPDATE_MIRROR` 与 `KEEL_INSTALL_MIRROR`，优先级 `KEEL_INSTALL_MIRROR` →
`KEEL_UPDATE_MIRROR` → `KEEL_DOWNLOAD_MIRROR` → `KEEL_GH_PROXY`）是改写 GitHub host
的前缀或 `{url}` 模板；`KEEL_INSTALL_BASE` 指向使用
`.../releases/latest` 与 `.../releases/download/<tag>/<asset>` 布局的自建仓库基址；
`KEEL_INSTALL_MANIFEST`（或 `KEEL_UPDATE_MANIFEST`）指定显式发布页或 `latest.json`
清单。除回环地址（`localhost`、`127.0.0.1`、`::1`）外必须 HTTPS。

卸载：macOS 用 `keel uninstall` 移除应用并保留数据（`--purge` 才删）；Linux 删除
`~/.local/bin/keel`（数据留在 `$KEEL_HOME`，默认 `~/.keel`）；Windows 用
`%LOCALAPPDATA%\Keel\keel.exe uninstall`。

## 发布形态

| 产物 | 内容 | PostgreSQL |
|---|---|---|
| `keel-<version>-<os>-<arch>`（`.tar.gz`；Windows 为 `.zip`） | `keel` + `README.md`；网页客户端与平台原生客户端（有则）内嵌 | 无 |
| `keel-web-<version>.zip` | 打包的网页客户端（可选，供 `serve --web-dir`） | — |
| `SHA256SUMS.txt` | 每个产物一行 SHA-256 | — |

构建无 tag：SQLite、board SQLite 适配器与 SQLite kernel/placement 图无条件编入每个二进制。
发布工作流对 `keel-*` 归档设 64 MiB 上限。
单一归档比旧精简版大，因为它链接了 SQLite；已退役的 `keel-lite` 归档
（macOS arm64 51.4 MB）是最接近的历史参照。

macOS 归档还内嵌 **NSH 原生客户端**（18.7 MB arm64 / 20.5 MB x86_64）：
`keel install` 生成 `~/Applications/Keel.app`，双击打开原生 AppKit 窗口，不再打开浏览器。
Linux 使用网页客户端；Windows 在构建产物存在时内嵌原生客户端。macOS arm64 为实测；
其他平台为交叉构建，Windows 实机验收仍待完成——不要把交叉编译绿灯当成 Windows 验收。

## 下载

从[最新 Release](https://github.com/jixoai/keel/releases/latest) 选择对应平台的归档：

| 平台 | 资产 |
|---|---|
| macOS · Apple 芯片 | `keel-<version>-darwin-arm64.tar.gz` |
| macOS · Intel | `keel-<version>-darwin-amd64.tar.gz` |
| Linux · x86-64 | `keel-<version>-linux-amd64.tar.gz` |
| Linux · arm64 | `keel-<version>-linux-arm64.tar.gz` |
| Windows · x86-64 | `keel-<version>-windows-amd64.zip` |

同一 Release 还包含 `keel-web-<version>.zip` 与
[`SHA256SUMS.txt`](https://github.com/jixoai/keel/releases/latest)。

## 启动

```bash
chmod +x keel
./keel install        # macOS：生成 ~/Applications/Keel.app（本机 ad-hoc 签名，不公证）
./keel start          # 任意平台：原地启动（Windows 首次运行会注册）
```

`keel start` 在 `$KEEL_HOME/data/keel.db` 建本地 SQLite mount（控制库 + 每租户文件），
以 local-only 模式在 `http://127.0.0.1:13750` 起 Harness，并打开浏览器或原生窗口。
它不会下载 PostgreSQL 运行时。`keel install` 还会写一个 `~/.local/bin/keel` 启动器
（只覆盖自己生成的文件），装了 `.app` 也能直接 `keel update`；该目录不在 PATH 时
会打印提示。`keel uninstall` 移除应用但保留数据，`--purge` 才删。`keel db` 与
`keel start --dsn` 已删除。

### 存储 mount

默认本地 mount 不需要配置。需要显式 mount 或外部 PostgreSQL 时：

```toml
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "/var/lib/keel/keel.db"

[[storage.mounts]]
name = "team-pg"
engine = "postgres"
dsn_env = "KEEL_TEAM_DSN"      # 外部 PostgreSQL 18；只写变量名
schema = "keel"
profile = "cluster"
```

`keel storage bind board <mount>` / `keel storage bind superagent <mount>` 改变模块命名
空间下次启动打开的 mount；绑定存在 core 库的 `storage_bindings` 表，不搬数据。
`keel storage engines|mounts|status|test|bind|bindings|reset-core` 与 `/v1/storage/*`
API 已实现于单一 `keel` 二进制。完整规则、命名空间、身份防误指与迁移
矩阵见 [docs/STORAGE-MOUNTS.md](https://github.com/jixoai/keel/blob/main/docs/STORAGE-MOUNTS.md)。

### 镜像与更新设置

镜像设置作用于 `keel update`。桌面产品的 **设置 → 关于 → 更新** 卡片
（`update.read` / `update.manage`）把镜像与可选清单写入
`$KEEL_HOME/update.json`（0600），并调用 `/v1/settings/update/*`。

镜像优先级从高到低：

1. `keel update --mirror`
2. `$KEEL_HOME/update.json`
3. `KEEL_UPDATE_MIRROR`
4. `KEEL_DOWNLOAD_MIRROR`
5. `KEEL_GH_PROXY`

值是 gh-proxy 前缀或含 `{url}` 的模板；模板目标会 URL 转义：

```bash
./keel update --mirror https://ghproxy.example/
KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/ ./keel update
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel update
```

只有 GitHub host 会被改写；本地/自建 URL 原样通过。校验和文件与归档都走镜像，请用你
控制的镜像。明文 HTTP 只允许回环地址（`localhost`、`127.0.0.1`、`::1`）；其他更新
URL 必须 HTTPS。校验和只能发现截断、损坏或错配资产，不能证明镜像或发布账号未被攻陷。

#### 镜像怎么回答「最新是哪个版本」

一次检查按顺序尝试三个来源：

1. **JSON 清单**，位于发布页的 `.json` 兄弟路径，即
   `https://github.com/jixoai/keel/releases/latest.json`，经前缀镜像为
   `https://mirror.example/https://github.com/jixoai/keel/releases/latest.json`。
   当它返回带 `tag` 的对象时，该清单就是权威事实：不再请求发布页；清单声明了
   校验和时也不再请求 `SHA256SUMS.txt`。
2. **发布页的跳转**到 `/releases/tag/<tag>`，GitHub 的行为。
3. **发布页内联**，用于直接返回 `200` 而不跳转的代理。只读取页面的 canonical 链接
   或 `og:url`，且必须是 `vX.Y.Z` 形式的 `/jixoai/keel/releases/tag/<tag>`；
   不从页面读取任何要下载的 URL。

镜像提供清单即可让 `keel update` 工作：

```json
{
  "tag": "v0.21.0",
  "notes": "release notes（可选）",
  "assets": [
    {
      "name": "keel-0.21.0-darwin-arm64.tar.gz",
      "url": "https://github.com/jixoai/keel/releases/download/v0.21.0/keel-0.21.0-darwin-arm64.tar.gz",
      "size": 55000000,
      "sha256": "0123…cdef"
    },
    { "name": "SHA256SUMS.txt", "url": "https://github.com/jixoai/keel/releases/download/v0.21.0/SHA256SUMS.txt" }
  ]
}
```

`tag` 必填，且必须是不带预发布后缀的 `X.Y.Z`（可带 `v`）；`assets` 必填且至少一项；
`name` 必须是纯文件名。资产 `url` 可以是绝对地址或相对清单的地址，且必须指向 GitHub
host 或清单自身 host——清单不能把下载引到别处。顶层
`"sha256": {"<资产名>": "<摘要>"}` 可替代逐资产摘要。未知字段、未声明的摘要名、坏摘要
或空 tag 都会让检查失败并报出清单路径；更新器不会转去猜 HTML。既没有摘要、也没有
`SHA256SUMS.txt` 资产的清单会被报告为不可安装，而不是下载未校验的字节。

内联页面（第 3 个来源）是过渡能力，保留给今天仍然内联该页面的代理；它不能改变下载
地址：资产 URL 仍来自配置的清单，并在请求前通过 URL 校验。


在声明 `updater` 块的原生 NSH 宿主上，关于卡片改用 `nsh/updater`：该路径校验由 app
包（`nsh.json`）固定源站的签名清单，因此没有运行时镜像字段，Keel 镜像不适用。Keel
的 Go `.app` 没有该块，始终走 Keel 更新 API。

## 守护进程与监听器交接

`keel daemon` 按全局配置（`~/.keel/config.toml` 或 `--config <path>`）启动每个
`[[projects]]`：

```toml
[daemon]
restart = "on-failure"   # never | on-failure | always
log_dir = "~/.keel/logs" # 每项目日志；空 = 继承 stdio

[[projects]]
root = "/srv/keel/one"   # 含 keel.toml 的项目目录
isolate = true           # 受管子进程
```

Linux/macOS 上 `isolate = true` 时，daemon 只 bind 一次项目监听地址，通过带认证的
Unix socket（SCM_RIGHTS）把 listening descriptor 交给每个 child；child 被杀或空闲重启
后在同一端口上 1 秒内恢复服务，不重新 bind。Windows 没有可移植的 descriptor 传递，使用
有界 **bounded rebind**：daemon 关闭 listener，successor 在有界窗口内重试
`net.Listen`，窗口内新连接被拒绝。进程内项目（省略或 `false`）各自 bind，不使用交接。

## 更新

```bash
./keel update --check   # 检查是否有新版本
./keel update           # 下载 → SHA-256 校验 → 替换当前二进制
```

更新器读取公开 Release 页面（不走每小时 60 次限制的 GitHub API），只选择单一 `keel`
资产，并用同版本 `SHA256SUMS.txt` 校验。旧 `keel-full` / `keel-lite` 安装会收到明确的
重装提示，不会被静默转换成其他变体。

桌面产品在 **设置 → 关于 → 更新** 提供同一路径：当前/最新版本、release notes、下载
进度与 `staged` / `installing` / `restart-required` / `error` 状态，并把镜像与可选清单
保存在 `$KEEL_HOME/update.json`。镜像优先级与 NSH 适配边界见
[镜像与更新设置](#镜像与更新设置)。`--mirror` 与 `--manifest` 对单次 CLI 运行覆盖持久设置。

不涉及代码签名或公证：生成的 `.app` 在替换后本机 ad-hoc 重签，Windows 由退出后的小助手
替换运行中的 `.exe` 并重启。`--force` 重装同版本；`--manifest URL` 指向自建发布。
Windows 安装版位于 `%LOCALAPPDATA%\Keel\keel.exe`。0.4.0 之前的二进制需要先手动升级一次。

## Docker 变体

镜像与 compose 运行 `cmd/runtime`，它是自包含的 SQLite 运行时（内核只绑定
github.com/liustack/sqlite），不使用 mount 模型；不再需要 PostgreSQL service。镜像把状态放在
`/data` 卷（`KEEL_DSN=sqlite:/data/runtime.db`）：

```bash
docker compose up -d --build
```

原生二进制与 Docker 变体共享 server 与网页客户端；Docker 变体不是 `keel serve` 产品壳。

## 校验下载

```bash
VER=<version>
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/SHA256SUMS.txt"
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/keel-$VER-linux-amd64.tar.gz"
shasum -a 256 -c SHA256SUMS.txt --ignore-missing
```

只需要校验 `keel` 资产；没有单独的数据库运行时归档。

## 说明与诚实边界

- **下载的二进制没有代码签名。** macOS 可能隔离它；执行一次
  `xattr -dr com.apple.quarantine ./keel`。`keel install` 生成的 `.app` 只在本机
  ad-hoc 签名，未公证。
- **一个二进制，一个默认存储。** `keel` 内嵌 SQLite，默认在本地 mount 启动。
  PostgreSQL 是可选的 external mount；旧的 `keel-full`/`keel-lite` 拆分与首次运行时
  下载已删除。
- **从退役变体升级。** 从 `keel` 归档重装；`keel update` 拒绝转换旧 full/lite 安装。
  旧的 `$KEEL_HOME/dev-pg` 或 `runtime/*/pg` 目录不再使用，可删除。
- **1.0 之前。** Harness API 有版本（`apiVersion: v1`），但产品面仍在移动；插件契约是
  稳定部分。
- **Alpha 零兼容。** 旧环境变量名、旧存储键与旧账号 schema 都已删除；旧数据库会拒绝
  启动并打印重建指引。
- **镜像。** GitHub 慢时可设 `KEEL_UPDATE_MIRROR`、`KEEL_DOWNLOAD_MIRROR` 或
  `KEEL_GH_PROXY`，或在 **设置 → 关于 → 更新** 保存镜像（`$KEEL_HOME/update.json`）。
  优先级与 HTTPS/回环规则见上。通用 GitHub 代理
  `https://gh.fde2e.tweb.xin/` 与 `https://ghfast.top/https://github.com/…` 遵循同一
  路径规则。`keel update` 可经 `https://gh.fde2e.tweb.xin/` 工作：它对
  `/releases/latest` 返回 200 内联页而不跳转，发现回退会从该页 canonical 链接读取
  tag。自控镜像优先提供上文描述的清单来源。`ghfast.top` 代理尚未验证可用于
  `keel update`。
