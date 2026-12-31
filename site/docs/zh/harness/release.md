---
title: 发布与升级
---

# 发布与升级

一次 keel 发布＝一个被打上 tag 的提交、每个平台一个二进制归档、一份网页客户端 zip、
一份校验和文件，以及给运行中进程的一套交接口径。没有任何东西在笔记本上构建，所以公布出来的
SHA 才有意义。

## 1. 一个版本常量，两个版本号

`keel` 有产品版本与协议版本，两者不是一回事：

| 版本号 | 位置 | 含义 |
|---|---|---|
| 产品版本 | `cmd/keel/main.go:28` | 发版号；`keel version` 输出的就是它 |
| HarnessAPI 版本 | `harnessapi.APIVersion` | `/v1` 契约；客户端只锁 major 并查 `/v1/capabilities` |

常量上方的注释写明了这个区分（`cmd/keel/main.go:29`），`printVersion` 渲染 `keel <version>`
以及构建信息（`cmd/keel/main.go:194`）。改产品版本是一次源码变更：像其他改动一样提交、评审、打 tag。

## 2. tag 是触发器，门禁先跑

发布工作流由 `v*` tag（或显式指定 tag 的手工 dispatch）触发。构建之前先由 `plan` job 分类
tag（`scripts/release-plan.sh`）：
- **稳定 `vX.Y.Z`**：五个目标，必须提供 `docs/releases/<tag>.md`；门禁把 tag 与二进制自己的
  报告比对：

```bash
# 门禁在本地做的事
go run ./cmd/keel version          # 输出：keel 0.12.0
# tag 必须是 v + 这个数字，否则在发布前失败
```

- **alpha `vX.Y.Z-alpha.N`**（issue #763）：只构建 darwin/arm64 与 windows/amd64；不需要 release-prep
  PR、不 bump 版本常量、不需要 notes 文件。tag 提交必须是 main 的 HEAD 或 main 的祖先；源码常量必须
  等于 base `X.Y.Z`；用完整 `X.Y.Z-alpha.N` 版本打出来的二进制必须报告这个完整版本（`keel version`、
  更新器和归档名都用完整版本）。GitHub Release 标为 prerelease（`--prerelease`）、标题
  `keel <version> (alpha)`、notes 自动取自上一版本以来的 commit 列表；它永远不会成为
  `releases/latest`。`scripts/release-alpha.sh [N]` 给 origin/main 打 tag 并推送。

稳定门禁在 `.github/workflows/release.yml` 的 `version gate (tag ↔ keel version)` 步骤：解析
`go run ./cmd/keel version` 的输出，tag 与报告版本不一致即中止，
并提示「先 bump 版本常量再打 tag」（同一步骤）。一个对二进制撒谎的 tag
比一次红色构建更糟。

## 3. 一个 tag 发布什么

稳定 tag 发布每个平台一个归档、一份网页客户端 zip 与一份校验和文件；alpha tag 只发布
darwin/arm64 与 windows/amd64 两个归档加 `SHA256SUMS.txt`：

| 产物 | 构建 | 内容 |
|---|---|---|---|
| `keel-<ver>-<os>-<arch>`（`.tar.gz`；Windows 为 `.zip`） | `go build ./cmd/keel`（无 tag） | `keel` + `README.md`；网页客户端、平台原生客户端（有则）、liustack/SQLite 与 board SQLite 内嵌 |
| `keel-web-<ver>.zip` | — | 打包的网页客户端（可选，供 `serve --web-dir`） |
| `SHA256SUMS.txt` | — | 排序后每个产物一行 |

没有存储 build tag：SQLite 与 board SQLite 适配器无条件编入每个构建，所以发布构建就是
普通的 `go build ./cmd/keel`。没有 `keel-full`、`keel-lite` 或 `keel-pg-*` 资产，也没有
首次运行时下载。每个归档只含 `keel` 与
`README.md`。内嵌网页负载是 raw-only 的 `web.tar.gz`（约 6.1 MiB 压缩后）；
独立 `keel-web-<ver>.zip` 仍带 raw + `.gz` + `.br`。启动时解到
`$KEEL_HOME/runtime/<version>/web`。

单一二进制比旧精简版大，因为它链接了 SQLite；已退役的 `keel-lite` 归档
（macOS arm64 51.4 MB）是最接近的历史参照。`keel-*` 归档超过 64 MiB 时发布失败
（`.github/workflows/release.yml`）。

**Alpha 发布**（`vX.Y.Z-alpha.N`，issue #763）只发布
`keel-<version>-darwin-arm64.tar.gz`、`keel-<version>-windows-amd64.zip` 与
`SHA256SUMS.txt`——没有 Linux、没有 darwin/amd64、没有独立网页 zip；网页客户端仍会构建并内嵌进
两个二进制。它们是 GitHub prerelease，`releases/latest`、一行安装脚本与稳定更新通道都会跳过；
`keel update --channel alpha`（或 `KEEL_UPDATE_CHANNEL=alpha`）跟随仓库的 Atom release feed。

**v0.9.2 及更早是多变体发布。** 它们的 `keel-full`、`keel-lite`、`keel-pg-*` 资产仍
留在旧 Release 页，但不再构建或更新。任何这类安装都必须从单一 `keel` 归档重装；更新器
拒绝原地转换。

macOS 的 `keel install` 用同一个二进制生成 ad-hoc 签名的 `.app`。**下载的二进制没有代码
签名**；macOS 先清一次隔离标记：`xattr -dr com.apple.quarantine ./keel`。

尺寸只在 macOS arm64 实测；其他平台为交叉构建，**Windows 实机验收仍待
完成**。v0.6.2 的 Windows 验收覆盖旧的自包含布局，不能用来认证这个新产物。不要仅凭交叉
编译绿灯宣称 Windows 已验证。

`keel tui` 跑在开发宿主（`nsh run --target tui`）或嵌入的 `nsh-platform-tui` 上
（`web/README.md:298`）。NSH 0.9 起 `nsh package --target tui` 可打包终端产物，但 keel 的
发布流水线目前仍不带 TUI 产物。

## 4. 流水线顺序

1. **版本门**——tag ↔ 二进制（`go run ./cmd/keel version`）。
2. **网页客户端**——安装固定版本的 NSH 并打包站点（`scripts/package-web.sh`）；NSH 固定到
   release，不用滚动 nightly——nightly 漂移已经弄坏过这个构建一次。打包结果发布为
   `keel-web-<ver>.zip`（raw + `.gz` + `.br`），并重新打包成 raw-only 的单个
   `web.tar.gz` 供内嵌。
3. **发布二进制**——对每个 `GOOS/GOARCH` 构建无 tag 的单一 `keel`，每个平台只发布一个
   归档。没有数据库运行时 job，也没有变体矩阵。全部使用
   `CGO_ENABLED=0`、`-trimpath`、`-buildvcs=false`、`-s -w`；每个归档只含 `keel` 与
   `README.md`。
4. **体积门禁**——打印每个产物大小，并按 §3 的每类上限失败
   （`.github/workflows/release.yml`）。
5. **校验和**——对 `dist` 内全部产物 `sha256sum`，按排序输出（`SHA256SUMS.txt`）。
6. **发布**——在本仓创建 release；重试时上传到同一条。

发布只发生在本仓：没有聚合仓、没有跨仓镜像、没有跨仓 token。tag 对应的 GitHub Release 是
唯一分发出口，不存在第二份会漂移的发布页。

网页构建刻意 fail-closed：v0.2.0 曾因该步骤是 `continue-on-error` 而漏发 zip，而「半个发布」比一次
可修复的红色构建更糟（`web-client` job）。

漂移在 tag 存在之前就会被拦下：CI 的 `keel version drift gate` step 在每个 PR 上运行
`node scripts/inject-web-version.mjs --check`，复用打包步骤自己的读取函数。`cmd/keel/main.go`
与 `web/nsh.json` 不一致时失败（点名两个文件与两个值）；清单 `build` 不是正整数时也失败
（点名 `web/nsh.json` 与读到的值）——混合版本的 PR 到不了下面的 tag 阶段 `version gate`。

可复现是意图，不是保证：`-trimpath` 与 `-buildvcs=false` 加固定工具链让同一份源码重跑产出
同样字节（`build release binaries` 步骤）；换了 Go 补丁版本或换了 NSH pin，就是换了输入。

## 5. 站点切版

站点是静态的 VitePress 构建；版本字符串活在页面里，而不是某个配置常量。因此一次发版切版＝版本 bump、
页面修改，再加门禁：

```bash
# 1. 版本常量（一个文件一行）
sed -n '30p' cmd/keel/main.go

# 2. 站点里引用当前版本号或资产名的地方
rg -n 'VER=|keel-full|keel-lite|keel-pg-' site/docs/index.md site/docs/zh/index.md \
  site/docs/downloads.md site/docs/zh/downloads.md site/docs/harness/release.md \
  site/docs/zh/harness/release.md

# 3. 提交 bump，再打下一个版本的 tag 并推送
git tag vX.Y.Z && git push origin vX.Y.Z

# 4. 发布绿了之后，把页面指向新 tag 并重建站点
cd site && pnpm build
```

`site/scripts/build.mjs` 是构建契约：死链会让构建失败，EN/ZH 页面集必须一致，每条 `path:line`
引用都必须能解析，并且英文 markdown 源与构建出的英文页面都不允许出现汉字
（`sed -n '1,16p' site/scripts/build.mjs`）。任何一步失败都保留先前已部署的版本
（`sed -n '15,16p' site/scripts/build.mjs`），所以坏掉的切版是「没有部署」，而不是「站点坏了」。

切版的规矩：

- **校验和只能照抄，不能手打。** 页面的 SHA 块与 `SHA256SUMS.txt` 必须是同一批字符串；从 release
  复制，不要重敲。
- **六个语言面一起动**：`site/docs/` 与 `site/docs/zh/` 下的 `index.md`、`downloads.md`、
  `harness/release.md`。parity 门不会发现陈旧的版本号——grep 才是检查。
- **写清单资产布局。** 切版必须让 `keel-<ver>-<os>-<arch>`、`keel-web-<ver>.zip` 与
  `SHA256SUMS.txt` 保持同步；还写着已退役 `keel-full`/`keel-lite`/`keel-pg-*` 的页面就是
  陈旧页面。
- **不要为了让页面匹配而重建已发布的版本。** 如果 SHA 变了，那是一个新的补丁版本。

## 6. 镜像

GitHub 是源站；自建镜像把完整 GitHub URL 放进路径，所以手动下载就是把 GitHub 地址原样接在镜像域名后面：

```bash
VER=<version>
BASE=https://github.com/jixoai/keel/releases/download/v$VER
MIRROR=https://gh.fde2e.tweb.xin/https://github.com/jixoai/keel/releases/download/v$VER

# 1. 镜像的校验和文件必须与源站逐字节一致
curl -fsSL "$BASE/SHA256SUMS.txt" -o sums.origin
curl -fsSL "$MIRROR/SHA256SUMS.txt" -o sums.mirror
cmp sums.origin sums.mirror

# 2. 产物必须对得上这份校验和文件
curl -fsSL "$MIRROR/keel-$VER-linux-amd64.tar.gz" -o "keel-$VER-linux-amd64.tar.gz"
shasum -a 256 -c sums.mirror --ignore-missing
```

站点的一行安装脚本（`https://keel.jixoai.com/install.sh` 与规范地址 `/install.ps1`）不带版本号，
同样遵循 `KEEL_INSTALL_MIRROR` / `KEEL_UPDATE_MIRROR` / `KEEL_DOWNLOAD_MIRROR` /
`KEEL_GH_PROXY` 的前缀或 `{url}` 模板，并支持
`KEEL_INSTALL_BASE`（使用 GitHub releases 布局的自建仓库基址）与
`KEEL_INSTALL_MANIFEST`；见[下载](/zh/downloads#一行命令安装)。GitHub Pages 以
`application/octet-stream` 提供 `.ps1`，所以文档里的 Windows PowerShell 5.1 一行命令
使用 `raw.githubusercontent.com` 上的同一文件（`text/plain; charset=utf-8`），避免
5.1 的内容类型歧义（windows-latest CI 记录实际 5.1 `irm` 行为）。

二进制还会读取镜像设置，用于 `keel update`。优先级从高到低：

1. `keel update --mirror`
2. `$KEEL_HOME/update.json`（由 **设置 → 关于 → 更新** 写入，0600）
3. `KEEL_UPDATE_MIRROR`
4. `KEEL_DOWNLOAD_MIRROR`
5. `KEEL_GH_PROXY`

值可以是前缀或含 `{url}` 的模板；模板里的目标会做 URL 转义：

```bash
KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/ ./keel update
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel update
./keel update --mirror https://ghproxy.example/
```

只有 GitHub host 会被改写；本地/自建 URL 原样通过。明文 HTTP 只允许回环地址
（`localhost`、`127.0.0.1`、`::1`）；其他更新 URL 必须是 HTTPS。校验和文件与
归档都走配置的镜像，所以镜像是受信传输：请用你控制的镜像。

“关于”卡片调用 `/v1/settings/update/*`（`update.read` / `update.manage` 权限门），显示
当前/最新版本、Release notes、下载进度与 staged/installing/restart-required/error 状态，
并把镜像与可选清单保存在 `$KEEL_HOME/update.json`。在声明了 `updater` 块的原生 NSH 宿主
上，卡片改用 `nsh/updater`：该路径校验签名清单，清单源站由应用包（`nsh.json`）固定，因此
没有运行时镜像字段，Keel 的镜像设置也不适用。Keel 的 Go `.app` 没有这个块，始终走 Keel
更新 API。

- `https://gh.fde2e.tweb.xin/`——自建镜像，国内首选；路径里带完整 GitHub URL
  （`https://gh.fde2e.tweb.xin/https://github.com/jixoai/keel/...`）。`keel update` 可经它工作：
  `/releases/latest` 返回 200 内联页而不跳转到 `/releases/tag/<tag>`，发现回退会从该页的
  canonical 链接或 `og:url` 读取 tag（严格匹配 `jixoai/keel` 与 `vX.Y.Z`）。若镜像在页面旁
  提供 `latest.json` 清单，则优先用清单回答——见
  [下载](/zh/downloads#镜像怎么回答「最新是哪个版本」)。
- `https://ghfast.top/https://github.com/…`——公共代理兜底，同样是完整 URL 形式；
  仅用于手动下载，`keel update` 尚未验证可经它工作。

两个镜像都是 GitHub 代理：指向同一份 `jixoai/keel` Release 路径，不是聚合仓。

校验过的用户即使在镜像上也是安全的：文件按哈希校验，而不是按信任。

## 7. 升级运行中的部署

`keel update` 只选择单一 `keel` 资产（`cmd/keel/update.go`）。它不会转换已退役的
`keel-full`/`keel-lite` 安装；那些安装会收到明确错误，要求从 `keel` 归档重装。

**过渡注意：** 早于 mount 模型的二进制（v0.9.2 及更早）可能仍按旧变体资产名更新。先从
单一 `keel` 归档重装一次；之后更新跟随 `keel-<ver>-<os>-<arch>`，保持单一二进制。

对 `cmd/runtime` 部署，升级原语是**换班**，不是热拔插：两个 `cmd/runtime` 进程共享同一个
**SQLite** 控制库（`cmd/runtime/main.go:231` 从 `st.ControlDB()` 构建 handoff 注册表），协调器
作为 HTTP 控制面接线（`cmd/runtime/main.go:690`）。先把旧进程排水，再启动新进程。新旧写者绝不能
并存，因为旧写路径不经过 fencing 检查（`docs/HANDOFF.md:30`）。`keel serve` 从不设置
`httpapi.Config.Control`（`cmd/keel/serve.go:1969`），因此那里 `/v1/runtime/drain` 与
`/v1/runtime/status` 答 503：用 `keel serve` 或桌面产品时，停掉旧进程、替换二进制后再启动；
绝不要让两个写者指向同一组 SQLite 文件。

```bash
# 1. 用同一个 SQLite 控制库启动新 cmd/runtime（KEEL_RUNTIME_ID 必填）
# 2. 让旧进程进入 handoff 排水（cmd/runtime 管理员 key）
curl -sS -X POST "$OLD/v1/runtime/drain" \
  -H "Authorization: Bearer $KEEL_ADMIN_KEY" \
  -d '{"mode":"handoff","deadlineMs":30000}'

# 3. 观察它停止领取、在途 run 排空
curl -sS "$OLD/v1/runtime/status" -H "Authorization: Bearer $KEEL_ADMIN_KEY"
```

handoff 期间旧进程停止领取新 run，但继续接受 edge 输入；在途 run 排水到提交边界，未提交的 partial
（半条流式消息、执行中的工具）在截止时丢弃（`docs/HANDOFF.md:84`）。新 owner 以 `epoch+1` 接班并
从账本重建；SSE 客户端带 `Last-Event-ID` 重连，首帧 = 游标+1。

SIGTERM 是 **shutdown** 排水，不是 handoff：它拒绝新写、放弃在途 run（不 Finish 也不 release），
因此新进程可能等一个有界租约 TTL（`docs/HANDOFF.md:89`）。

### Daemon 所有的监听器

对 `keel daemon` 中 `isolate = true` 的项目，Unix 上可以完全跳过重新 bind：daemon 拥有项目
监听器，把 socket descriptor 交给每个 child，所以被杀或空闲重启的 child 在同一端口不到一秒
内恢复服务。Windows 没有可移植的 descriptor 传递，保留文档化的 bounded-rebind 降级：
daemon 释放监听器，successor 在有界窗口内重试对同一地址 `net.Listen`，窗口内新连接被拒绝。

## 8. 回滚

回滚是同一套协议的逆过程（`docs/HANDOFF.md:45`）：

1. **先排水**——handoff 模式或 SIGTERM；确认 `claiming=false` 且 `inFlightRuns=0`，或等截止。
2. **停新进程、起旧二进制**，同一个 SQLite 控制库。旧二进制能容忍新列，因为迁移是增量的。
3. **绝不让两个写者并存。** 回滚与升级遵守同一条铁律。
4. **不回滚数据。** 账本只追加；旧读取器会跳过未知事件 kind，客户端可能要自行过滤。
5. **预期一个有界窗口**：旧式 `Finish` 不清 `sessions.lease_until`，某会话可能一个 TTL 内领不到；
   `KEEL_LEASE_MS` 可调小（`docs/HANDOFF.md:57`）。

至于发布本身：已公布的 tag 是不可变的。工作流的上传步骤用 `--clobber`，那是修复一次半途失败的
重跑，不是用来改用户已经校验过的字节。修复请发新的补丁版本。

## 9. 校验一次下载

```bash
VER=<version>
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/SHA256SUMS.txt"
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/keel-$VER-linux-amd64.tar.gz"
shasum -a 256 -c SHA256SUMS.txt --ignore-missing
tar -xzf "keel-$VER-linux-amd64.tar.gz" && ./keel version
```

只需要校验 `keel` 资产；没有单独的数据库运行时归档。每个归档只带一个
二进制，它必须打印 tag 所指的版本——这就是版本门的不变式，在用户机器上再验一次。

历史说明：v0.9.2 及更早使用多变体布局（`keel`、`keel-full`、`keel-lite`、
`keel-pg-*`）；那些资产仍留在旧 Release 页，但不属于当前发布线。
