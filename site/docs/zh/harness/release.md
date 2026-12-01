---
title: 发布与升级
---

# 发布与升级

一次 keel 发布＝一个被打上 tag 的提交、每个平台三个二进制变体、每个平台一份
PostgreSQL 运行时归档、一份网页客户端 zip、一份校验和文件，以及给运行中进程的一套
交接口径。没有任何东西在笔记本上构建，所以公布出来的 SHA 才有意义。

## 1. 一个版本常量，两个版本号

`keel` 有产品版本与协议版本，两者不是一回事：

| 版本号 | 位置 | 含义 |
|---|---|---|
| 产品版本 | `cmd/keel/main.go:30` | 发版号（`0.8.0`）；`keel version` 输出的就是它 |
| HarnessAPI 版本 | `harnessapi.APIVersion` | `/v1` 契约；客户端只锁 major 并查 `/v1/capabilities` |

常量上方的注释写明了这个区分（`cmd/keel/main.go:27`），`printVersion` 渲染 `keel <version>`
以及构建信息（`cmd/keel/main.go:158`）。改产品版本是一次源码变更：像其他改动一样提交、评审、打 tag。

## 2. tag 是触发器，门禁先跑

发布工作流由 `v*` tag（或显式指定 tag 的手工 dispatch）触发。在构建任何东西之前，它先把 tag 与
二进制自己的报告比对：

```bash
# 门禁在本地做的事
go run ./cmd/keel version          # 输出：keel 0.8.0
# tag 必须是 v + 这个数字，否则在发布前失败
```

门禁在 `.github/workflows/release.yml:42`：解析 `go run ./cmd/keel version` 的输出，tag 与报告版本不一致即中止，
并提示「先 bump 版本常量再打 tag」（`.github/workflows/release.yml:50`）。一个对二进制撒谎的 tag
比一次红色构建更糟。

## 3. 一个 tag 发布什么

每个 tag 为每个平台发布三个归档，外加每个平台一份 PostgreSQL 运行时归档：

| 产物 | 构建 | 内容 | PostgreSQL |
|---|---|---|---|
| `keel-<ver>-<os>-<arch>`（`.tar.gz`；Windows 为 `.zip`） | `-tags keel_thin` | `keel` + `README.md`；内嵌 `web.tar.gz` | 首次 `start`/`install` 下载，SHA-256 校验 |
| `keel-full-<ver>-<os>-<arch>`（`.tar.gz`；Windows 为 `.zip`） | `-tags keel_pg_embedded` | `keel-full` + `README.md`；网页客户端与 PostgreSQL 运行时内嵌 | 内嵌，可完全离线 |
| `keel-lite-<ver>-<os>-<arch>`（`.tar.gz`；Windows 为 `.zip`） | `-tags 'sqlite keel_board_sqlite keel_lite'` | `keel-lite` + `README.md`；SQLite 核心、board 适配器与网页客户端 | 无（从不内嵌、从不下载） |
| `keel-pg-<pg-version>-<os>-<arch>.txz` | — | 精简版默认使用的 PostgreSQL 18 运行时 | 运行时资产 |
| `keel-web-<ver>.zip` | — | 打包的网页客户端（可选，供 `serve -web-dir`） | — |
| `SHA256SUMS.txt` | — | 排序后每个产物一行 | — |

`cmd/keel/runtime_variant.go` 定义三个变体；发布构建只差 build tag。默认产物刻意做成
**精简版**：二进制带压缩网页客户端与 README，不带 PostgreSQL 运行时。首次 `start`、`install`
或本地库启动时，它从同一 Release 取 `SHA256SUMS.txt` 与
`keel-pg-<pg-version>-<os>-<arch>.txz`，校验 SHA-256，把归档流式写入临时文件（绝不进内存），
解到 `$KEEL_HOME/runtime/<version>/pg` 并写 `.pg-ready` 标记；之后的启动只读标记。
`keel-full` 改为解内嵌副本，不需要网络。网页负载是一个约 18.6 MB 的 `web.tar.gz`（原始树
约 28 MB），所有变体都在启动时解到 `$KEEL_HOME/runtime/<version>/web`。

macOS arm64 + PostgreSQL 18.7.0 实测（方法记录在 `docs/RELEASE.md`）：

| 产物 | 二进制 | 归档 |
|---|---:|---:|
| `keel`（默认精简） | 57,800,978 B（55.1 MiB） | 33,255,514 B（31.7 MiB） |
| `keel-full`（自包含） | 129,578,658 B（123.6 MiB） | 105,037,683 B（100.2 MiB） |
| `keel-lite`（SQLite） | 62,626,002 B（59.7 MiB） | 35,273,896 B（33.6 MiB） |
| `keel-pg-18.7.0-darwin-arm64.txz` | — | 71,220,732 B（67.9 MiB） |

下载页与发布说明把这些四舍五入为 58 MB / 33.2 MB、130 MB / 105 MB、63 MB / 35.2 MB
和 67.9 MB。精简版首次启动按发布标签约 **101 MB**（33.2 MB 归档 + 67.9 MB 运行时），
接近旧的自包含下载。已有运行时树或使用 `keel-full` 的用户不会下载它。归档超过体积门禁
时发布直接失败：默认 `keel` 与 `keel-lite` 60 MB，`keel-full` 140 MB，`keel-pg-*`
100 MB（`.github/workflows/release.yml`）。

**v0.8.0 是第一个带变体矩阵的版本。** v0.7.1 是历史版本：它早于拆分，每个平台归档包含
自包含的 `keel`（角色等同今天的 `keel-full`）与 `keel-lite`，没有 `keel-full` 或
`keel-pg-*` 资产。

macOS 的 `keel install` 用同一个二进制生成 ad-hoc 签名的 `.app`。**下载的二进制没有代码
签名**；macOS 先清一次隔离标记：`xattr -dr com.apple.quarantine ./keel`。

尺寸只在 macOS arm64 实测；其他平台为交叉构建，**Windows 对 thin/full 拆分的实机验收仍待
完成**。v0.6.2 的 Windows 验收覆盖旧的自包含布局，不能用来认证这些新产物。不要仅凭交叉
编译绿灯宣称 Windows 已验证。

TUI 不是打包产物：`nsh package` 没有 `tui` target，所以 `keel tui` 只能跑在开发宿主
（`nsh run --target tui`）或嵌入的 `nsh-platform-tui` 上。

## 4. 流水线顺序

1. **版本门**——tag ↔ 二进制（`go run ./cmd/keel version`）。
2. **网页客户端**——安装固定版本的 NSH 并打包站点（`scripts/package-web.sh`）；NSH 固定到
   release，不用滚动 nightly——nightly 漂移已经弄坏过这个构建一次。打包结果发布为
   `keel-web-<ver>.zip`，并重新打包成单个 `web.tar.gz` 供内嵌。
3. **三个变体**——对每个 `GOOS/GOARCH`，用 `-tags keel_thin` 构建默认精简版，用
   `-tags 'sqlite keel_board_sqlite keel_lite'` 构建 lite，并发布 PostgreSQL 运行时
   `keel-pg-<pg-version>-<os>-<arch>.txz`；再用 `-tags keel_pg_embedded` 构建
   `keel-full`。全部使用 `CGO_ENABLED=0`、`-trimpath`、`-buildvcs=false`、`-s -w`；
   每个变体单独一个归档，只含自己的二进制与 `README.md`。
4. **体积门禁**——打印每个产物大小，并按 §3 的每类上限失败
   （`.github/workflows/release.yml`）。
5. **校验和**——对 `dist` 内全部产物 `sha256sum`，按排序输出（`SHA256SUMS.txt`）。
6. **发布**——在本仓创建 release；重试时上传到同一条。

发布只发生在本仓：没有聚合仓、没有跨仓镜像、没有跨仓 token。tag 对应的 GitHub Release 是
唯一分发出口，不存在第二份会漂移的发布页。

网页构建刻意 fail-closed：v0.2.0 曾因该步骤是 `continue-on-error` 而漏发 zip，而「半个发布」比一次
可修复的红色构建更糟（`.github/workflows/release.yml:59`）。

可复现是意图，不是保证：`-trimpath` 与 `-buildvcs=false` 加固定工具链让同一份源码重跑产出
同样字节（`.github/workflows/release.yml:123`）；换了 Go 补丁版本或换了 NSH pin，就是换了输入。

## 5. 站点切版

站点是静态的 VitePress 构建；版本字符串活在页面里，而不是某个配置常量。因此一次发版切版＝版本 bump、
页面修改，再加门禁：

```bash
# 1. 版本常量（一个文件一行）
sed -n '30p' cmd/keel/main.go

# 2. 站点里引用当前版本号的地方（今天是 v0.8.0）
rg -n 'v0\.8\.0' site/docs/index.md site/docs/zh/index.md site/docs/downloads.md \
  site/docs/zh/downloads.md site/docs/harness/release.md site/docs/zh/harness/release.md

# 3. 提交 bump，再打下一个版本的 tag 并推送
git tag vX.Y.Z && git push origin vX.Y.Z

# 4. 发布绿了之后，把页面指向新 tag 并重建站点
cd site && pnpm build
```

`site/scripts/build.mjs` 是构建契约：死链会让构建失败，EN/ZH 页面集必须一致，每条 `path:line`
引用都必须能解析（`sed -n '1,10p' site/scripts/build.mjs`）。任何一步失败都保留先前已部署的版本
（`sed -n '9,10p' site/scripts/build.mjs`），所以坏掉的切版是「没有部署」，而不是「站点坏了」。

切版的规矩：

- **校验和只能照抄，不能手打。** 页面的 SHA 块与 `SHA256SUMS.txt` 必须是同一批字符串；从 release
  复制，不要重敲。
- **六个语言面一起动**：`site/docs/` 与 `site/docs/zh/` 下的 `index.md`、`downloads.md`、
  `harness/release.md`。parity 门不会发现陈旧的版本号——grep 才是检查。
- **写清三变体布局。** 切版必须让默认精简版、`keel-full`、`keel-lite`、`keel-pg-*`、
  `keel-web-<ver>.zip` 与 `SHA256SUMS.txt` 保持同步；只写一个归档的页面就是陈旧页面。
- **不要为了让页面匹配而重建已发布的版本。** 如果 SHA 变了，那是一个新的补丁版本。

## 6. 镜像

GitHub 是源站；慢网络下同一路径后缀由镜像提供：

```bash
VER=0.8.0
BASE=https://github.com/jixoai/keel/releases/download/v$VER
MIRROR=https://gh.fde2e.tweb.xin/jixoai/keel/releases/download/v$VER

# 1. 镜像的校验和文件必须与源站逐字节一致
curl -fsSL "$BASE/SHA256SUMS.txt" -o sums.origin
curl -fsSL "$MIRROR/SHA256SUMS.txt" -o sums.mirror
cmp sums.origin sums.mirror

# 2. 产物必须对得上这份校验和文件（v0.8.0 精简归档）
curl -fsSL "$MIRROR/keel-$VER-linux-amd64.tar.gz" -o "keel-$VER-linux-amd64.tar.gz"
shasum -a 256 -c sums.mirror --ignore-missing
```

二进制还会读取镜像设置，用于精简版运行时下载与 `keel update`。优先级从高到低：

1. `keel update --mirror`
2. `$KEEL_HOME/update.json`（由 **设置 → 关于 → 更新** 写入，0600）
3. `KEEL_UPDATE_MIRROR`
4. `KEEL_DOWNLOAD_MIRROR`
5. `KEEL_GH_PROXY`

值可以是前缀或含 `{url}` 的模板；模板里的目标会做 URL 转义：

```bash
KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/ ./keel start
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel start
./keel update --mirror https://ghproxy.example/
```

只有 GitHub host 会被改写；本地/自建 URL 原样通过。明文 HTTP 只允许回环地址
（`localhost`、`127.0.0.1`、`::1`）；其他运行时或更新 URL 必须是 HTTPS。校验和文件与
运行时归档都走配置的镜像，所以镜像是受信传输：请用你控制的镜像。`keel-full` 完全不需要
下载运行时。

“关于”卡片调用 `/v1/settings/update/*`（`update.read` / `update.manage` 权限门），显示
当前/最新版本、Release notes、下载进度与 staged/installing/restart-required/error 状态，
并把镜像与可选清单保存在 `$KEEL_HOME/update.json`。在声明了 `updater` 块的原生 NSH 宿主
上，卡片改用 `nsh/updater`：该路径校验签名清单，清单源站由应用包（`nsh.json`）固定，因此
没有运行时镜像字段，Keel 的镜像设置也不适用。Keel 的 Go `.app` 没有这个块，始终走 Keel
更新 API。

- `https://gh.fde2e.tweb.xin/`——自建镜像，国内首选；把 GitHub 域名换掉，路径其余部分不变。
- `https://ghfast.top/https://github.com/…`——公共代理兜底；规则相同。

两个镜像都是 GitHub 代理：指向同一份 `jixoai/keel` Release 路径，不是聚合仓。

校验过的用户即使在镜像上也是安全的：文件按哈希校验，而不是按信任。

## 7. 升级运行中的部署

`keel update` 跟随当前运行变体：`keel` 从最新 Release 的 `keel-<ver>-<os>-<arch>` 更新，
`keel-full` 从 `keel-full-<ver>-<os>-<arch>`，`keel-lite` 从
`keel-lite-<ver>-<os>-<arch>`（`cmd/keel/runtime_variant.go`）。它不会把自包含或
SQLite 安装悄悄换成精简默认版。

**过渡注意：** v0.7.1 二进制没有变体标记，其更新器仍按旧的
`keel-<ver>-<os>-<arch>` 名字取资产——自 v0.8.0 起这是精简默认版。需要保持自包含的安装请
显式下载 `keel-full`；带变体标记的二进制后续更新会保持自己的变体。

服务器部署的升级原语是**换班**，不是热拔插：先把旧进程排水，再启动新二进制。新旧写者绝不能
并存，因为旧写路径不经过 fencing 检查（`docs/HANDOFF.md:24`）。

```bash
# 1. 用同一个 DSN 启动新 runtime（KEEL_RUNTIME_ID 必填）
# 2. 让旧进程进入 handoff 排水
curl -sS -X POST "$OLD/v1/runtime/drain" \
  -H "Authorization: Bearer $KEEL_ADMIN_KEY" \
  -d '{"mode":"handoff","deadlineMs":30000}'

# 3. 观察它停止领取、在途 run 排空
curl -sS "$OLD/v1/runtime/status" -H "Authorization: Bearer $KEEL_ADMIN_KEY"
```

handoff 期间旧进程停止领取新 run，但继续接受 edge 输入；在途 run 排水到提交边界，未提交的 partial
（半条流式消息、执行中的工具）在截止时丢弃（`docs/HANDOFF.md:78`）。新 owner 以 `epoch+1` 接班并
从账本重建；SSE 客户端带 `Last-Event-ID` 重连，首帧 = 游标+1。

SIGTERM 是 **shutdown** 排水，不是 handoff：它拒绝新写、放弃在途 run（不 Finish 也不 release），
因此新进程可能等一个有界租约 TTL（`docs/HANDOFF.md:83`）。

### Daemon 所有的监听器

对 `keel daemon` 中 `isolate = true` 的项目，Unix 上可以完全跳过重新 bind：daemon 拥有项目
监听器，把 socket descriptor 交给每个 child，所以被杀或空闲重启的 child 在同一端口不到一秒
内恢复服务。Windows 没有可移植的 descriptor 传递，保留文档化的 bounded-rebind 降级：
daemon 释放监听器，successor 在有界窗口内重试对同一地址 `net.Listen`，窗口内新连接被拒绝。

## 8. 回滚

回滚是同一套协议的逆过程（`docs/HANDOFF.md:39`）：

1. **先排水**——handoff 模式或 SIGTERM；确认 `claiming=false` 且 `inFlightRuns=0`，或等截止。
2. **停新进程、起旧二进制**，同一个 DSN。旧二进制能容忍新列，因为迁移是增量的。
3. **绝不让两个写者并存。** 回滚与升级遵守同一条铁律。
4. **不回滚数据。** 账本只追加；旧读取器会跳过未知事件 kind，客户端可能要自行过滤。
5. **预期一个有界窗口**：旧式 `Finish` 不清 `sessions.lease_until`，某会话可能一个 TTL 内领不到；
   `KEEL_LEASE_MS` 可调小（`docs/HANDOFF.md:51`）。

至于发布本身：已公布的 tag 是不可变的。工作流的上传步骤用 `--clobber`，那是修复一次半途失败的
重跑，不是用来改用户已经校验过的字节。修复请发新的补丁版本。

## 9. 校验一次下载

v0.8.0 的校验：

```bash
VER=0.8.0
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/SHA256SUMS.txt"
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/keel-$VER-linux-amd64.tar.gz"
shasum -a 256 -c SHA256SUMS.txt --ignore-missing
tar -xzf "keel-$VER-linux-amd64.tar.gz" && ./keel version
```

用同一份 `SHA256SUMS.txt` 校验你下载的变体（`keel`、`keel-full` 或 `keel-lite`）；精简
默认版还会在首次启动时校验 `keel-pg-<pg-version>-<os>-<arch>.txz`。每个归档只带一个
二进制，它必须打印 tag 所指的版本——这就是版本门的不变式，在用户机器上再验一次。

历史说明：v0.7.1 归档是合并布局，同一归档同时带自包含 `keel` 与 `keel-lite`，所以
`./keel-lite version` 可以从那个归档里运行。
