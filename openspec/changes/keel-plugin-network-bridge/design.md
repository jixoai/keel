# Design: keel-plugin-network-bridge

> 2026-12-05 · Owner 裁决：Keel 是平台/OS，插件只绑回环；公网转发、TLS、Host/Origin、
> 升级与限流由 Keel 提供。本文回答「接口长什么样、边界在哪、为什么这么取舍」。

## 0. 一句话模型

```
插件:  bind 127.0.0.1:<port>            (只此一种监听)
       GET  http://127.0.0.1:<port>/link/xxx
Keel:  分配 <port>、注入环境、登记 run id
       公网 GET https://<KEEL_PUBLIC_BASE_URL>/plugin/<id>/link/xxx
            → 反代 http://127.0.0.1:<port>/link/xxx
插件上下文: ctx.networkBridge({port}).resolve({path:'link/xxx'})
            => https://<public>/plugin/<id>/link/xxx   （路径原样透传，不改写）
```

- **不做 per-plugin vhost / 证书**：公网 origin 只有部署自己的一个；新增的只是同一个
  vhost 里一条 `location /plugin/`（转发给 Keel），不是每个插件一个 server 块。
- **路径不改写**：插件内部路由保持 `/link/…`、`/api/executor/…`、`/executor`；Keel 只
  去掉 `/plugin/<id>` 前缀。插件代码不需要知道自己被挂在哪。
- **插件不获得公网监听能力**：清单无法声明公网地址/域名；端口由平台从回环分配；`OMNI_BU_HOST`
  之类的非回环绑定仍由插件自己 fail-closed（Keel 不替它放开）。

## D1 · 端口从哪来（取舍）

候选：

| 方案 | 优点 | 缺点 |
|---|---|---|
| A. 插件 bind :0，把实际端口报回宿主 | 无竞态 | 需要扩展 sidecar 协议（MCP `initialize` 形状），破坏 PI 对齐 |
| B. 宿主先 bind :0 取空闲端口，关掉后把端口传给插件 | 无协议改动 | 有 TOCTOU 窗口（插件启动到 bind 之间端口可能被抢） |
| C. 宿主持有 listener，把 fd 传给子进程 | 完全无竞态 | 跨平台 fd 传递复杂（Windows 无 SCM_RIGHTS），Node 侧不通用 |

**选 B**。理由：sidecar 协议（`internal/gateway`，MCP 形状）是与 PI 对齐的冻结契约，不为
一个 IO 面扩协议；窗口只有「插件进程 spawn → 其 `start()` bind」几毫秒，且后果可观测：
插件 bind 失败会打印自己的结构化错误（如 BU 的 `E_BIND`），Keel 侧对已登记但 dial 失败的
请求回答 502 `E_BRIDGE_UPSTREAM`。重新 enable 会重新分配端口（run id 变化）。

端口只在 `kind: sidecar`（含带 sidecar 后端的 webview）且清单声明 `provides.network_bridge`
时分配；未声明＝没有端口、没有登记、`/plugin/<id>/…` 404。

## D2 · 插件如何拿到「公开 URL」（取舍）

Owner 的 `ctx.networkBridge({port}).resolve({path})` 是伪代码。落成两条腿：

1. **环境注入（本 change 实现）**：宿主为声明了 `network_bridge` 的 sidecar 注入四个
   **宿主生成**变量（只注入清单 `entry.env` 里点名的名字，与 `plugincontext` 的
   `KEEL_PLUGIN_CONTEXT_URL` 同一纪律：值只能来自宿主）：

   | 变量 | 值 |
   |---|---|
   | `KEEL_NETWORK_BRIDGE_PORT` | 分配的整数端口（必填声明） |
   | `KEEL_NETWORK_BRIDGE_LOOPBACK` | `http://127.0.0.1:<port>` |
   | `KEEL_NETWORK_BRIDGE_PUBLIC` | `<public base>/plugin/<id>`，无公网基址时为空串 |
   | `KEEL_NETWORK_BRIDGE_RUN_ID` | 本次分配的非随 run id（重启后变化，检测陈旧值） |

   插件侧 helper 就是纯函数：
   ```js
   networkBridge({ port }).resolve({ path }) =>
     publicBase === '' ? `http://127.0.0.1:${port}/${path}` : `${publicBase}/${path}`
   ```
   与 Keel 内部 `netbridge.Resolve(public, id, port, path)` **同一算法**，两侧各有单测钉住。

2. **运行时 RPC resolve（后续 increment，不在本 change）**：当插件需要在运行中枚举/变更
   路径或需要 WebRTC/媒体转发时，再在 sidecar 协议之外加一条宿主 → 插件能力回调（与
   `plugincontext` 回调同型的 loopback 服务），输入 `{port, path}` 出 `{url}`。现在加会
   迫使协议分叉，收益不足。

**为什么不把公开 URL 塞进工具回执由产品层拼**：那就又把「平台地址知识」复制到每个产品；
`resolve` 的唯一真值必须在平台。产品（BFF/BU）只消费插件回执里已经解析好的 URL。

## D3 · 鉴权模型（诚实边界）

`provides.network_bridge.auth` v1 只有 `token`：**授权属于插件**。理由：

- BU 的绑定链接是一次性 capability URL，`redeem` 用 body 里的 linkToken，`DELETE` 用
  `Authorization: Bearer <executorToken>`，WS `hello` 用帧内 token——**Keel 没有这些
  token 的副本，也不该有**（有＝平台持有了插件凭据）。
- 因此 `/plugin/` **不要求 Keel 会话**（用户浏览器扩展没有 Keel cookie），也**不做**
  Keel 身份注入。它和 `/webhooks`、`/v1/board/sync/bridge/*` 同属「capability 面」，
  auth 中间件对非 `/v1` 路径本来就放行；边界由转发器自己守。

Keel 守的是**能力边界**（不是身份）：

1. 只转发给**已登记且 enabled** 的插件；
2. 只转发清单声明的 `prefixes`（段感知，未声明前缀一律 404，防止插件内部管理面被顺手暴露）；
3. 只转发声明的方法（`OPTIONS` 恒放行，供浏览器预检；`GET` 声明自动允许 `HEAD`）；
4. 请求体上限（清单 `max_body_bytes` ≤ 部署上限，默认 1 MiB，硬顶 4 MiB）；
5. 每插件令牌桶（默认 10 rps / burst 20）+ 并发上限（默认 64），超限 429/503；
6. **剥离客户端身份与凭据**：`Cookie`、`X-Tenant-ID`、`X-Bot-ID`、`X-Account-ID`、
   `X-API-Key` 一律删除；`Authorization` 只在形如 Keel 凭据时删除
   （`keel_bot_`/`keel_svc_`/`keel_tenant_`/`keel_admin_`/`keel_setup_`），另外按**部署值比对**
   剥掉 `KEEL_ADMIN_KEY`/`KEEL_BOOTSTRAP_TOKEN`（这两个没有可识别前缀，形状判断覆盖不到），
   `Bearer <插件 token>` 原样转发——否则把平台的 bot key 或运维凭据泄给插件；
7. **响应净化**：删 `Set-Cookie`（插件绝不能往平台 origin 写 cookie，否则可覆盖 Keel 会话
   语义）、`Service-Worker-Allowed`（否则 `/plugin/` 的脚本可注册整 origin 的 Service Worker，
   反过来代收 `/v1` 流量）、`Clear-Site-Data`、CSP 系列与 `Strict-Transport-Security`
   （原点级策略归平台），加 `X-Content-Type-Options: nosniff`；不改插件的 `Access-Control-*`
   （CORS 由插件按自己的扩展源白名单回显，平台不叠加 `*`）；
8. **上游目标恒为回环**：登记的 `127.0.0.1:<port>`；`Host` 改写为 `127.0.0.1:<port>`
   （插件自己的 DNS-rebinding 守卫只认回环 Host，这正是旧 nginx vhost 手工做的事，现在由
   平台做）；原始 Host 放 `X-Forwarded-Host`；
9. **错误不泄漏内部**：Keel 自己的拒绝用 `{"code":"E_*","error":"…","gateway":"keel-plugin-network-bridge"}`
   （带 `gateway` 标记，便于和插件自己的 404 区分）；上游协议错误统一 502，不把内部端口/栈
   回给客户端。

## D4 · 转发实现

用 `net/http/httputil.ReverseProxy`（标准库，无新依赖）：

- 自带 hop-by-hop 头剥离与 **`101 Switching Protocols` 升级桥接**（WebSocket 不需要手写
  hijack 拼字节）；`FlushInterval: -1` 让 SSE/流式立即刷出。
- `Rewrite`（非 deprecated 的 `Director`）：`r.Out.URL` 指向回环、`r.Out.Host` 回环、
  剥身份头、`X-Forwarded-For`/`-Host`/`-Proto` 由我们显式设置（不盲目信任客户端传入）。
- `ErrorHandler` 写 502 JSON；`ModifyResponse` 删 `Set-Cookie`/`Service-Worker-Allowed` 等
  原点级头、加 `nosniff`。
- 专用 Transport（`Proxy: nil` + `ResponseHeaderTimeout: 30s`）：目标恒为字面 `127.0.0.1`，系统
  代理环境变量 MUST NOT 参与；慢插件导致的无响应窗口有界（101 之后的流式阶段不受此限）。
- 前缀/方法/限流/上限在 Handler 层先判，**不合格的请求根本不会到达 ReverseProxy**。
- **升级是一等受限请求**：只允许 `GET` + 清单声明 `websocket` 时的 `websocket` token；stdlib
  对任意 Upgrade token 都做 101 桥接，所以平台必须显式拒绝其余 token（`h2c` 等）。升级同样
  计入令牌桶、体上限与并发，并另占一个 `DefaultConcurrent/4` 的子闸——否则一条免配额的隧道
  就能占满 in-flight 预算，使正常调用全部 503。

## D5 · 生命周期与释放

`netbridge.Registry` 记录 `{PluginID, Port, Decl, RunID, Seq}`：

- `Allocate` 在 sidecar 装配前调用（spawn 之前）；失败/未激活时 `Release(id, seq)`。
- 释放带 **seq**（自增分配号）：插件先 disable 再 enable 时，旧实例的 Stop 不会删掉新实例
  的登记（同 run id 归属校验）。
- 卸载/禁用 → 登记消失 → `/plugin/<id>/…` 立刻 404（不留悬挂公网面）。
- 进程崩溃：sidecar 监督者停止即 Release；Keel 自身崩溃重启后登记表为空，插件重新装配时
  重新分配（无持久化，符合「无状态是宪法」：登记是进程内投影，真值是插件是否 enabled）。

## D6 · 部署形态（FDE2E Omni v2 侧，另一个 change）

- 公网 origin（`https://omni2.fde2e.com`）仍由 OpenResty 终止 TLS，全部转给 BFF；
  **新增一条** `location /plugin/ { proxy_pass http://127.0.0.1:13760; }`（含 WS upgrade、
  关缓冲），即人话「/plugin/ 是 Keel 的，其余是 BFF 的」。
- `KEEL_PUBLIC_BASE_URL=https://omni2.fde2e.com` 写进 `.env`（Keel 已用该变量给图片/通知
  拼绝对 URL，这里复用同一个，不新增配置项）。
- `bu-omni2.fde2e.com` vhost、`data/public-addresses.json`、BFF 设置面、web 设置面板、
  BU sidecar 的 `OMNI_BU_PUBLIC_ADDRESSES_FILE` 读取路径**全部删除**（Alpha 零兼容）。
- BU 链接从此由插件按 `KEEL_NETWORK_BRIDGE_PUBLIC` 解析：`<public>/plugin/omni.browser-use/link/<token>`。
  **已知跨仓约束**：`fde2e-bu-v1` 的 `BINDING_LINK_RE` 目前只接受
  `https://<host>/link/<token>`（根路径）。需同步放宽为「origin 后允许一个路径前缀」，
  否则扩展不认带 `/plugin/<id>` 的链接。这是本 change 的**阻塞式后续**，不在 Keel 侧绕过
  （绕过＝再次把公网路径知识塞回平台之外）。

## D7 · 非目标（路线只写边界）

| 能力 | 本期 | 后续形态 |
|---|---|---|
| WebRTC 信令/TURN | 不做 | Keel 提供信令面与媒体中继登记，插件只声明需要；不引入 per-plugin 公共 UDP 端口 |
| 媒体上传/下载代理 | 不做 | 复用 `/plugin/<id>/…` 前缀 + 平台 blob 通道，不新开数据面域名 |
| 每插件自定义域名/证书 | **永不做** | 公网 origin 是部署事实，插件不能创造 |
| 跨租户共享端口 | 不做 | `keel serve` 单租户；与 `/plugins/` 托管同口径，多租户部署＝多进程 |
| 运行中变更路径 | 不做 | D2 的第 2 条 RPC increment |

## D8 · 失败语义（客户端可见）

| 情形 | 状态 | code |
|---|---|---|
| 插件 id 非法 / 未登记 / 未 enabled | 404 | `E_NO_BRIDGE` |
| 路径不在声明前缀 / 段穿越 | 404 / 400 | `E_NO_BRIDGE` / `E_BAD_PATH` |
| 方法未声明 | 405 + `Allow` | `E_METHOD` |
| 请求体超限 | 413 | `E_BODY_TOO_LARGE` |
| 令牌桶/并发超限 | 429（`Retry-After`）/ 503 | `E_RATE_LIMITED` / `E_BUSY` |
| 上游 dial 失败/协议错误 | 502 | `E_BRIDGE_UPSTREAM` |
| 部署开关关闭 | 404 | `E_NO_BRIDGE` |

## D9 · 可观测性

- 装配：`log.Info("plugin network bridge registered", "plugin", id, "port", port, "public", bool)`
- 释放：`log.Info("plugin network bridge released", ...)`
- 拒绝：debug 级一条（plugin/prefix/method/status），不记录查询串（可能含 capability token）。
- 不把端口/公开 URL 加进 `GET /v1/plugins` 响应形状（避免改冻结的投影契约）；
  `GET /v1/capabilities` 是否披露 bridge 开关留待产品层需要时再加。
