---
layout: home

hero:
  name: Keel
  text: 事件账本内核，加上一层 Harness
  tagline: 开源的 Go 智能体运行时。无状态、多租户，2GB 预算内跑 1000 个持续会话——杀掉进程，会话继续。
  actions:
    - theme: brand
      text: 下载
      link: /zh/downloads
    - theme: alt
      text: Core —— 原理
      link: /zh/core/
    - theme: alt
      text: Harness —— 插件与运维
      link: /zh/harness/
    - theme: alt
      text: 30 秒快速开始
      link: /zh/core/#快速开始

features:
  - title: 账本是唯一真值
    details: 每次状态变化都是 core 存储里一行 append-only 事件——core/内核只使用 SQLite；PostgreSQL 只是 board/superagent 等非 core 命名空间的外部 mount。checkpoint 与转录都是投影；run 只是会话上的一把租约，不是内存里的对象。
    link: /zh/core/architecture
  - title: 无状态执行
    details: 任意 await 点 kill -9 都安全。新 owner 以更高的 fencing epoch 接管租约，从账本重建后继续——不丢事件，不重复最终回复。
    link: /zh/core/events
  - title: 真正的流式反压
    details: 图片从存储到 base64 再到 HTTP 全程流式，绝不整图进内存。按尺寸分池、全局令牌桶、逐次写超时，让带宽成为显式上限。
    link: /zh/core/storage
  - title: 数十年长会话的有界内存
    details: 当存在可用的 anchored checkpoint 时，一次运行只读取该 checkpoint 摘要与保留尾部并逐页流式解码（原始页解码后释放）；provider 请求体经管道流式发出，整日志事实判定走索引查询。约 190 MiB 日志在一次 attempt 中峰值堆增长约 1.9 MiB（上限 32 MiB）。
    link: /zh/core/storage
  - title: 两组扩展面
    details: Core 把服务、loop、provider 与外部 backend 做成可替换的接缝；其上的 Harness 再加一套插件标准，覆盖工具、hooks、触发器与 UI。
    link: /zh/core/extend/
---

## Keel 是什么

Keel 是通用的、无状态的、多租户**智能体运行时**。它回答一个工程问题：当你同时跑上千个持续会话
（每个都可能带图片、工具调用与长上下文）时，执行、存储、流式与反压应该长什么样——而且不能让进程内存随
会话数增长，也不能在重启时丢掉会话。

仓库同时交付两条主线：

| 主线 | 它是什么 | 入口 |
|---|---|---|
| **Core** | 账本、内核、服务图、存储与运行时门禁 | `./cmd/runtime`，文档 `/zh/core/` |
| **Harness** | Core 之上的产品层：会话、审批、插件、触发器、子代理、TUI 与 Web UI | `./cmd/keel`（`keel serve`），文档 `/zh/harness/` |

Keel 是 [PI](https://github.com/earendil-works/pi) 的 Go 重构：接口、事件语义与生态产物
（`SKILL.md`、MCP、压缩、遥测）以 PI 为唯一参照；只替换运行时（SQLite 默认 + 外部 PostgreSQL
mount / SSE / 多租户 / 2GB）。
loop 本体由 [pigo](https://github.com/smallnest/pigo)（MIT）搬运最小必要代码后改造，保留原始版权头。

## 30 秒快速开始

以下命令在本站所述修订上实际跑过；回复形状也是实际返回。

```bash
# 一行命令安装（macOS / Linux）：下载、校验 SHA-256、安装
curl -fsSL https://keel.jixoai.com/install.sh | sh

# Windows PowerShell 5.1/7（text/plain 源）：
# irm https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1 | iex

# 或手动：从 /downloads 下载对应平台的归档，然后：
chmod +x keel

# 2. macOS：生成 ~/Applications/Keel.app（本机 ad-hoc 签名）
./keel install

# 或者任意平台原地启动（macOS 原生窗口；其他平台自动打开浏览器）
./keel start
```

每个平台只发布一个 `keel` 归档：内嵌网页客户端、平台原生客户端（有则内嵌）与
**SQLite 引擎**，没有 PostgreSQL 运行时需要下载，也没有 `keel-full`/`keel-lite` 变体。
不需要 Docker、不需要 `KEEL_DSN`、不需要 `createdb`、不需要 setup token：`keel start`
会在 `$KEEL_HOME/data/keel.db` 建本地 SQLite mount，以 `auth=local-only` 起 Harness，
并打开 `http://127.0.0.1:13750`（打包的 macOS 客户端在该源上打开原生窗口）。
`keel uninstall` 移除应用但保留数据（`--purge` 才删）。需要 PostgreSQL 时显式声明外部
`[[storage.mounts]] engine = "postgres"` mount；见
[存储 mount](https://github.com/jixoai/keel/blob/main/docs/STORAGE-MOUNTS.md)。

单一归档、镜像与更新设置见[下载](/zh/downloads)。

源码构建（`git clone`、`go build`）同样可用，并且也走 `keel start`；见仓库 README。
Docker compose 变体是在 `/data` 卷上运行自包含的 SQLite 运行时（无 PostgreSQL service），
二进制从不内嵌 PostgreSQL。

打开 `http://127.0.0.1:13750`，输入 setup token 与首个超管的用户名/密码，设置即完成并直接进入应用。
没有口令，也没有“第一个访问者自动成为超管”的路径。机器客户端用绑定到 Bot 的 key
（`keel_bot_...`），不走浏览器登录。登录/CSRF 请求与每个端点的形状见
[AgentAPI 参考](/zh/core/agentapi)。

没有配置模型时，运行时会使用确定性的 **fake provider**，所以回答是预置文本，但整条路径——edge 提交、
claim、loop、提交、投影——都真实跑过。要真实回答，把 `KEEL_MODEL`（配合 `KEEL_BASE_URL`/`KEEL_API_KEY`）
指向真实 provider。完整运行手册（测试、压测、2GB cgroup 复跑）见
[`docs/RUNBOOK.md`](https://github.com/jixoai/keel/blob/main/docs/RUNBOOK.md)。

## 接下来读什么

- **Core** —— 从 [Keel 是什么](/zh/core/) 开始，然后是[架构](/zh/core/architecture)、
  [事件与协议](/zh/core/events)、[Harness API](/zh/core/agentapi)、[存储与运行](/zh/core/storage)，
  以及[扩展地图](/zh/core/extend/)。
- **Harness** —— 从 [Harness 是什么](/zh/harness/) 与[插件](/zh/harness/plugins/)开始。
- **术语表** —— 两条主线共用的词汇：[术语表](/zh/glossary)。

## 仓库与许可

- 源码：`https://github.com/jixoai/keel`（Go module `github.com/jixoai/keel`，Go 1.27.3，见
  `go.mod:3`）
- 许可：Apache-2.0（[`LICENSE`](https://github.com/jixoai/keel/blob/main/LICENSE)）；自 pigo
  搬运的文件保留 MIT 版权声明
  （[`third_party/pigo-LICENSE`](https://github.com/jixoai/keel/blob/main/third_party/pigo-LICENSE)，
  归属说明见 [`NOTICE`](https://github.com/jixoai/keel/blob/main/NOTICE)）。
- 成熟度：每个能力按 G0–G5 分级，见
  [`docs/MATURITY.md`](https://github.com/jixoai/keel/blob/main/docs/MATURITY.md)；GA 的定义是
  全部能力达到 G5。
