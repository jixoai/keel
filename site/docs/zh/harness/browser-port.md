# BrowserPort（浏览器自动化契约）

> **状态。** 本仓库交付的是提供方无关的 BrowserPort v1 契约：封闭的命令/结果/错误词表、loopback wire 命令路由、单 profile 租约注册表、PostgreSQL 与 SQLite 上的持久 unknown_outcome journal、复用既有 `auth_events` 账本的审计行、进程内 mock adapter 与其导出的 conformance 套件，以及基于共享宿主执行器的模型侧 `browser` 产品扩展工具（`browser.use`）。**本次未交付：** BU adapter（change 任务 5.1/5.2，依赖本仓库之外现有的 loopback Omni bridge）。journal 的 HTTP 读路由已接线：caller `GET /v1/browser-port/v1/journal/{journalId}` 与 operator `GET /v1/admin/browser-port/journal/{journalId}`。未绑定真实 adapter 时，生产仍以 `adapter_unavailable` fail-closed。

BrowserPort 是 Keel 与一个浏览器 adapter 之间的契约。它不是浏览器引擎，不是新的模型原语，也不是队列。Keel 定义 wire、身份、租约、类型化结果、证据、journal 与审计边界；真正执行浏览的是 adapter。v1 的调用方是 loopback wire 上的可信 sidecar，以及自 `keel-model-browser-tool` 起的模型侧 `browser` 产品扩展工具（见 §10）。

```
Lens 领域（账号、SourceAccount ACL）               由 Lens 拥有
        │  从可信上下文派生的不透明引用
        ▼
BrowserPort v1 wire（Keel 宿主，loopback）  ──►  mock adapter（进程内，开发用）
        │                    └──►  BU adapter（后续；本仓库之外的 loopback Omni bridge）
        ▼
可信 sidecar
```

## 1. Wire

wire 是一条带版本的、语言中立的 HTTP 路由（`internal/browserport/wire.go:27`）：

```http
POST /v1/browser-port/v1/commands
Authorization: Bearer <KEEL_BROWSER_PORT_SECRET>
Content-Type: application/json
```

- **仅 loopback。** `Host` 头与传输层对端都必须是 loopback；空值或非 loopback 值在读取 secret 之前就被拒绝（`internal/browserport/wire.go:358`）。
- **有界。** 请求体上限 1 MiB，`deadlineMs` 限定在 1–300 秒（默认 30 秒）（`internal/browserport/wire.go:32`, `internal/browserport/wire.go:33`、`internal/browserport/wire.go:396`）。
- **严格 JSON。** 未知字段、错误的 `v`、该命令不允许的参数、畸形请求体都是 `invalid_request`；校验阶段不会运行任何 adapter。
- **只有一种请求形状。** 不存在第二套进程内形状：wire 把 JSON 直接映射到 `browserport.Args`。

请求：

```json
{
  "v": 1,
  "requestId": "req_01",
  "command": "open",
  "leaseId": "",
  "accountRef": "lens-acct:acme",
  "profileRef": "lens-profile:acme-main",
  "deadlineMs": 30000,
  "invocation": {
    "keel.invocation": {
      "v": 1,
      "tenantId": "…",
      "botId": "…",
      "accountId": "…",
      "sessionId": "…",
      "toolCallId": "…",
      "pluginId": "lens.browser",
      "tool": "browser_call",
      "issuedAt": 1790000000000,
      "exp": 1790000030000,
      "nonce": "…",
      "sig": "…"
    }
  },
  "args": { "url": "https://example.test/" }
}
```

命令集是封闭的（`internal/browserport/errors.go:11`）：

| 页面命令 | 控制操作 |
| --- | --- |
| `open`、`read`、`snapshot`、`click`、`fill`、`press`、`scroll`、`waitFor`、`upload`、`download`、`screenshot`、`getState` | `resume`、`release`、`close` |

`heartbeat` 是独立的 wire 控制操作，映射到 `Port.Heartbeat`，不是页面命令。集合之外的任何命令都返回 `unsupported`，不执行任何浏览器动作。

命令参数是封闭矩阵；不在该命令行内的字段返回 `invalid_request`，不会被忽略：

| 命令 | `args` |
| --- | --- |
| `open` | `url`（绝对 http/https）、可选 `authMethod`、`timeoutMs` |
| `read` | 可选 `selector`、`format: text\|html`、`timeoutMs` |
| `snapshot` | `timeoutMs` |
| `click` | `selector` 或 `ref`、`timeoutMs` |
| `fill` | `selector`、`value`、`timeoutMs`（value 会被脱敏） |
| `press` | `key`、可选 `selector`、`timeoutMs` |
| `scroll` | `dx`/`dy`、`timeoutMs` |
| `waitFor` | `selector`/`text`/`url` 至少一个、`timeoutMs` |
| `upload` | `selector` 与 Keel 文件引用 `fileRef`；不接受任意宿主路径 |
| `download` | `selector` 或 `ref`、`timeoutMs` |
| `screenshot` | 可选 `fullPage`、`timeoutMs` |
| `getState`、`resume`、`release`、`close` | `timeoutMs` |

`accountRef` 与 `profileRef` 是必填的不透明 token，最长 256 字节。除 `open` 外每个命令都必填 `leaseId`；`open` 不得携带 `leaseId`。`requestId` 是审计与 journal 行的关联键。设计中的、随租约存活的 `requestId` 幂等缓存尚未进入已交付的 wire；不要把重复的有副作用 `requestId` 当作确定的回放。

adapter 结果通常是 HTTP 200，并携带语义结果：

```json
{
  "v": 1,
  "requestId": "req_01",
  "command": "open",
  "outcome": "ok",
  "leaseId": "lease-…",
  "lease": {
    "leaseId": "lease-…",
    "accountRef": "lens-acct:acme",
    "profileRef": "lens-profile:acme-main",
    "state": "active",
    "expiresAt": "…"
  },
  "evidence": { "url": "https://example.test/", "title": "Example", "capturedAt": "…" }
}
```

lease 对象会回显它绑定的不透明引用；它绝不会包含页面、cookie 或凭据。分发前失败的请求
（错误 secret、错误信封、非 loopback 调用方、非法形状）返回类型化错误与对应 HTTP 状态；
审计写入失败会以 `adapter_unavailable`（HTTP 503）扣住结果。其余 adapter `Result` 保持
HTTP 200，由 `outcome`/`error.code` 承载语义。错误词表是封闭的
（`internal/browserport/errors.go:113`）：`invalid_request`、`not_found`、
`profile_busy`、`lease_lost`、`needs_human`、`timeout`、`cancelled`、`unknown_outcome`、
`unsupported`、`adapter_unavailable`、`policy_denied`。

## 2. 身份与调用信封

每个命令都从校验通过的 `keel.invocation` 信封（已归档的 `plugin-trusted-context` 契约）绑定 **tenant、Bot、account、session 与 tool-call id**。五项全部必填，任何请求字段或参数都不得提供或覆盖它们（`internal/browserport/identity.go:10`）。这条路由没有 args-only 回退、没有匿名 profile、没有人类会话调用方，也不接受 bot key 替代。

该路由是在 `machinePrincipal` 之前求值的显式 edge-bypass，形状与 board bridge 相同。它要求两个因素同时成立：

1. `Authorization: Bearer <KEEL_BROWSER_PORT_SECRET>`——启动时生成的每进程随机 secret，只驻留内存，常量时间比较，绝不持久化或写日志。
2. 有效的 `keel.invocation` 信封——签名、过期时间与权限都由宿主签名器验证，audience 必须是唯一声明方 sidecar 的。命令 `POST` 还会消耗一次性 nonce（`VerifyAndConsume`），使重放无法两次触达 adapter；幂等的 caller journal `GET` 只以只读方式校验同样的信封因素，不要求也不消耗 nonce 活跃性，因此 sidecar 能读到它自己的工具调用刚产生的 `journalId`。

audience 在启动时从**唯一**一个在 `entry.env` 中同时声明 `KEEL_BROWSER_PORT_URL` 与 `KEEL_BROWSER_PORT_SECRET`、且恰好声明一个 `trusted_context` 工具的 sidecar 清单派生（`cmd/keel/browser_port.go:36`）。没有匹配清单时路由不武装（路径留在普通 session/bot-key 边界并 fail closed）；两个匹配清单或 trusted-tool 声明有歧义则启动失败。

宿主在 `manager.Boot` **之前**生成 loopback wire URL 与 secret，因此声明方 sidecar 的第一个进程拿到的就是 handler 校验的同一个值（`cmd/keel/serve.go:3707`）。只声明一个名字的清单会在激活时失败，诊断里带出缺失的名字；两个名字都不声明的清单两个值都拿不到。boot 后 host-env consumer 会冻结到唯一 audience 插件，之后安装的插件无法取得 secret，除非重启并重新派生路由。

`accountRef` 与 `profileRef` 是不透明的：调用方插件从可信主体与自己的领域存储派生它们。Keel 从不解析，只绑定与比较。跨 tenant/account 出示的 ref 返回 `policy_denied`；外来租约返回 `policy_denied`/`lease_lost`。

## 3. 租约

一个 profile 最多一个活跃租约。注册表键是 `(tenant, accountRef, profileRef)`（`internal/browserport/lease.go:34`）；调用方身份会被记录并在查找时校验，但不属于单活跃键。第二次 `open` 得到带 `retryAfterMs` 的 `profile_busy`，绝不会在调用方背后再开一个浏览器上下文。宿主**不**强制全局「一个账号一个 profile」规则；一个账号能有多少 profile 是 Lens 的领域决定。

- 空闲 TTL 默认 5 分钟，总生命周期默认 60 分钟（`internal/browserport/lease.go:14`）；`heartbeat` 在两个边界内续期。
- `release` 与 `close` 幂等，并移除租约。
- 租约是临时的：不持久化、不跨 adapter 重启存活，重启后也绝不自动重放进行中的副作用。重启后的 `getState` 报告 `lease_lost`，而不是伪造成功。
- 持有租约的 adapter 必须暴露 expiry/lost 事件供审计；宿主拒绝绑定未实现 drainer 的有状态 adapter。

## 4. 类型化结果

每个结果恰好携带封闭集合中的一个 outcome（`internal/browserport/errors.go:81`）：

| Outcome | 含义 | 自动重试？ |
| --- | --- | --- |
| `ok` | 命令完成。 | 只读命令可在 deadline 内重试。 |
| `needs_human` | 登录、2FA、CAPTCHA 或 consent 需要可见窗口。带 `reason`、`windowVisible`、`expiresAt`。 | 否；人类操作后调用 `resume`。 |
| `timeout` | deadline 到期。带 `phase`（`connect`、`dispatch`、`observe`、`human`、`download`）与 `attempted`。 | 仅当 `attempted` 为 false 且命令只读。 |
| `cancelled` | 取消幂等。 | 否。 |
| `unknown_outcome` | adapter 无法证明副作用是否发生。对自动化是终态。 | **绝不**自动重试；用 `getState`、journal 或人类对账。 |
| `failed` | 普通类型化失败。 | 按 `error.code`；有副作用的命令绝不自动重试。 |

`profile_busy` 与 `adapter_unavailable` 可以携带 `retryAfterMs`；宿主租约注册表返回持有者
剩余 TTL，并夹在 1–30000 毫秒之间。其他错误不带重试提示。只读命令（`read`、`snapshot`、`getState`、`screenshot`）可在 deadline 内安全重试。`click`、`fill`、`press`、`upload`、`download`、导航型 `open` 与有副作用的 `waitFor` 不行。

人机协同从不捕获凭据：人类在可见浏览器窗口里输入，Keel 不接收。无法显示窗口的 headless adapter 必须返回 `unsupported`，而不是 `needs_human`。CAPTCHA 求解是人的动作，不是 adapter 功能。

## 5. 证据

每个观察到页面的结果都携带不可变证据：URL、标题、观察时间、有界内联 HTML（≤256 KiB）、文本（≤64 KiB）与 snapshot（≤64 KiB）、SHA-256 哈希，以及扁平的 screenshot/download 元数据：

```json
{
  "evidence": {
    "url": "https://example.test/",
    "title": "Example",
    "capturedAt": "2026-11-29T10:00:00Z",
    "html": "…bounded prefix…",
    "htmlTruncated": true,
    "htmlSha256": "…",
    "htmlRef": "blob:sha256:…",
    "screenshotSha256": "…",
    "screenshotRef": "blob:sha256:…",
    "screenshotWidth": 1280,
    "screenshotHeight": 800,
    "downloadSha256": "…",
    "downloadRef": "blob:sha256:…",
    "downloadFilename": "report.pdf",
    "downloadBytes": 5678
  }
}
```

截断必须带引用；没有引用的截断会使命令失败。screenshot 与 download 字节从不内联，也不会 base64 编码进上下文。证据字节是 adapter 本地、租约范围的；**不**在宿主持久化，v1 也没有 wire 读路由。租约结束后 ref 解析为 `not_found`。有界内联证据加哈希是 v1 的持久产物。

脱敏会从 HTML、文本、标题与 URL 中移除密码值、cookie/`Set-Cookie` 值、`Authorization` 头、CSRF token 以及其他凭据形状字段。脱敏失败会让命令失败，而不是返回秘密。

## 6. Journal 与审计

### 6.1 unknown_outcome journal

只有 `unknown_outcome` 及其后续对账会被 journal 记录。`journalId`（`bpj_…`）由宿主分配；adapter 与模型永远不分配。行里存身份（tenant/Bot/account/session/tool-call）、引用、命令、outcome、timeout phase、attempted、租约、五个证据 SHA-256 摘要，以及 created/purge/reconciled 时间戳。它**不**存页面正文、表单值、blob ref、cookie 或凭据——根本没有这些列。

表是 `browser_port_journal`（`internal/store/sqliteadapter/schema.go:1742`）；SQLite 是唯一引擎。数据库 CHECK 重复 unknown-only 规则。宿主写入 `purge_at = created_at + retention`；保留期默认 30 天，限定 7–90 天（`internal/browserport/journal.go:39`）。purge 按 tenant 与时间范围执行。对账更新同一行，绝不插入第二条命令行。

读是宿主面，不是模型工具（`internal/browserport/journal.go:5`）：可信调用方只有在其校验过的 tenant/Bot/account/session/tool-call 绑定与存储行完全匹配时才能读；operator 按 tenant + `journalId` 或 tenant 时间范围读。caller 路由是 `GET /v1/browser-port/v1/journal/{journalId}`，走同一 loopback edge-bypass 面（同一每进程 secret + `X-Keel-Invocation` 头携带的宿主签名 `keel.invocation` 信封，`internal/browserport/journal_http.go:30`）。该 GET 以只读方式校验信封（签名、过期、audience、权限与绑定；不消耗 nonce），因为同一工具调用的命令 POST 已消耗 nonce；命令路由保持一次性。行响应是完整的 `JournalEntry`：标识符、不透明 `accountRef`/`profileRef`（绝不含 blob ref）、五个证据 SHA-256 摘要与时间戳——不含页面正文、表单值、cookie 或凭据。operator 路由是 `GET /v1/admin/browser-port/journal/{journalId}`，走宿主 admin 面（operator 凭证 `KEEL_ADMIN_KEY`，tenant 取自 `X-Tenant-ID` 或 `?tenantId=`）。

### 6.2 审计

不存在并行的 browser-port 日志表：每个操作都通过 `internal/browserport/storeadapter` 写入既有 `auth_events` 账本（`internal/browserport/audit.go:7`）。三种 kind 是封闭的：

| Kind | 行 |
| --- | --- |
| `browser_port.command` | 每个命令/控制调用一行终态行，包括 `resume`、`release` 与 `close`。 |
| `browser_port.lease` | acquire、heartbeat、release、close、expiry 与 lost 状态迁移。 |
| `browser_port.journal` | record、caller/operator read、list、reconcile、purge，包括失败尝试。 |

调用方行携带 tenant/Bot/account/session/tool-call id、plugin/adapter、`accountRef`、`profileRef`、command/operation、outcome、错误码、timeout phase 与 attempted 标志、duration、`leaseId`、`journalId`、`requestId` 与五个证据摘要。operator/system journal 行携带 tenant、scope、`journalId`、对账/purge 字段及其类型化结果，而不是可信调用方身份。任何行都不存页面内容、表单值、blob ref、cookie 或凭据。

写入是 fail-closed 且脱离请求的：终态审计或 unknown-outcome journal 写入运行在有界上下文上，请求取消与 wire deadline 都不能压制它；审计失败会以不可重试的 `adapter_unavailable` 扣住结果（既不返回成功，也不返回证据）。租约过期没有可拒绝的调用方，因此事件会排队，只有审计行持久化后才确认；宿主还运行 30 秒空闲 sweep，使自然过期的租约无需等待后续命令也能被审计。跨账号问题（「哪个 Bot/account/session 用了哪个 profile」）由 tenant 范围的审计读回答，且不含页面内容。

## 7. Mock adapter 与 conformance

进程内 mock 是确定性的，不需要浏览器二进制（`internal/browserport/mock.go:164`）。它针对脚本化的角色页面实现每个页面命令与控制操作、每种类型化结果（`needs_human`、`timeout`、`cancelled`、`unknown_outcome`）以及证据/脱敏形状。它既是 Lens 的开发参照，也是真实 adapter 的 conformance 参照。

`internal/browserport/browserporttest` 中导出的套件只驱动公开契约（`internal/browserport/browserporttest/conformance.go:49`）；任何真实 adapter 在绑定前都必须通过它。用例覆盖封闭命令集、跨账号拒绝、租约争用/TTL/重启、人类 resume、timeout/cancel/unknown、证据哈希与脱敏、screenshot/download 字段、凭据缺席，以及不含 Omni 名称的不透明引用 Lens 流程。

mock 是显式的开发/测试开关（`KEEL_BROWSER_PORT_MOCK`），永远不是生产默认。生产绑定 fail-closed port，在真实 adapter 于装配时替换之前，每个命令都返回 `adapter_unavailable`（`cmd/keel/browser_port.go:207`）；有效的 secret 与信封绝不可能在真实部署中产生 mock 成功。

## 8. 静态 adapter 装配

每个部署只绑定一个 adapter，注册发生在静态/装配阶段：没有动态浏览器 adapter 插件加载器，也没有厂商命令名的兼容垫片。宿主把 wire 挂在 board bridge 旁边，而不是放进 httpapi accessgate 矩阵，因为这里没有需要 scope 的 Keel 主体。sidecar 的两个环境变量与信封 audience 来自同一份清单声明，因此签名器与 wire 不会漂移成静默 401。

## 9. 范围决定与限制

- **CA 证书与 USB key 不受支持。** `authMethod` 在语法上接受 `password`、`ca_certificate` 与 `usb_key`（`internal/browserport/contract.go:169`），但 CA/USB 请求返回类型化 `unsupported`，不启动任何部分流程（`internal/browserport/mock.go:695`）。该限制会记录给 Lens bid pack；bid-pack 交付物由 Lens 拥有。未来若支持必须是独立 change。
- **模型侧 `browser` 工具是产品扩展，不走 wire。** 模型无法调用 wire：它需要每进程 secret 与可信信封。`browser` 工具是在共享宿主执行器上由宿主注册的产品扩展，带封闭 schema、可信身份与默认 profile 绑定（§10）。
- **离线工作队列与平台/选择器漂移检测属于 Lens Core。** Keel v1 不对浏览器动作排队，也不检测平台变更。它提供 Lens 构建其上的信号：持久 `unknown_outcome` journal、`retryAfterMs`、证据哈希与 `lease_lost`。这是对 Lens issue #4 的有意处置，不是遗漏。
- **每个 profile 一个活跃租约，没有持久会话。** 并发多租约与跨 adapter 重启的浏览器会话是非目标。
- **BU adapter 是后续工作。** 任务 5.1/5.2（把现有 loopback Omni bridge 映射到 BrowserPort，并把 Omni 命令名/profile id/错误保持为 adapter 内部）**不在本 change 交付**。bridge 实现位于本仓库之外。契约不暴露 Omni 名称，adapter 必须通过同一 conformance 套件；在它绑定之前，生产保持 fail-closed。
- **Journal HTTP 读路由已接线。** caller `GET /v1/browser-port/v1/journal/{journalId}`（同一 loopback secret + `X-Keel-Invocation` 信封，只读校验，使同一可信工具调用信封能读取其命令 POST 产生的行）与 operator `GET /v1/admin/browser-port/journal/{journalId}`（operator 凭证 + tenant）返回带不透明 `accountRef`/`profileRef` 的标识符/哈希条目；对账与 purge 仍是服务方法，任何路由都不暴露证据字节。
- **设计中的随租约 `requestId` 回放缓存尚未实现。** `requestId` 目前只关联审计与 journal 行；有副作用的重复请求仍是一条新命令。

## 10. 模型侧 `browser` 工具

模型面只有一个名字为 `browser` 的产品扩展聚合工具（不属于 11 个 builtin；`BuiltinNames()` 仍为 11）。它由产品层在宿主 `ExtraTools` 中与 `owner`、`sandbox` 并列注册，每次调用都需要高风险 tenant 级权限 key `browser.use`（`super-admin`、`tenant-admin`、`bot-operator` 持有；`viewer`/`auditor` 默认拒绝）。Bot 还必须在其 Harness 工具白名单中列出 `browser` 才能看到它。由于 `browser` 是没有可推导 builtin key 的产品扩展，Owner 的 `create_bot`/`update_bot` 在 `tools` 中列出 `browser` 却省略 `permissions` 时会被拒绝（`invalid_arguments`）：调用方必须显式传入 `browser.use`（并且自己持有该 key）。

- **封闭动作。** 动作枚举恰为按契约顺序排列的 15 个 BrowserPort 命令：`open`、`read`、`snapshot`、`click`、`fill`、`press`、`scroll`、`waitFor`、`upload`、`download`、`screenshot`、`getState`、`resume`、`release`、`close`。`heartbeat` 不是模型动作。未知动作返回带 `availableActions` 的类型化 `unknown_action`，不调用任何后端。调用顺序执行。
- **封闭参数。** 每个动作只接受其 BrowserPort 参数矩阵加宿主返回的 `leaseId`（`open` 不得携带 lease；其余动作必须携带）。`upload` 只接受 `selector`、`fileRef`、`timeoutMs`（无 `ref`）。边界：`url` ≤ 2048、`selector` ≤ 512、`value` ≤ 16 KiB、`key` ≤ 64、`text` ≤ 2048、`leaseId` ≤ 128、`timeoutMs` 1000–300000 ms（夹到宿主 deadline）、`dx`/`dy` ±100000。`selector`、`ref`、`leaseId` 是非空且不含空白的 token；`fileRef` 是 adapter 本地的无路径形状不透明 token（不含 `/`、`\`、`..`、`file:` 或盘符/UNC 前缀，不含空白），绝不是宿主路径。矩阵外字段以 `invalid_arguments` 拒绝。
- **可信身份。** 模型不得提供 `accountRef`、`profileRef`、`tenantId`、`botId`、`accountId`、`sessionId`、`toolCallId`、`pluginId`、`requestId` 或 `authMethod`；提供任一项都会在调度前以 `invalid_arguments` 拒绝。tenant/Bot/account/session/tool-call id 来自可信 run scope 与会话 principal。默认 profile 绑定是 profile key `default`、`accountRef = keel-account:<accountId>`、`profileRef = keel-profile:<accountId>:default`，通过宿主 `BrowserBindingResolver` 解析；adapter 负责不透明引用到 profile 的映射。没有 Bot principal 的人类会话 fail-closed。
- **结果投影。** 模型结果携带固定元组：`outcome`、`error`、`journalId`、页面身份（`leaseId`、`pageId`、`url`、`title`）、有界脱敏证据（哈希/引用；绝不内联 screenshot/download 字节）、`snapshotRefs`、`state`（lease 仅限 `{leaseId, state, expiresAt}`）、`human`、`timeout`、`attempted` 与反馈 hint。绝不回显 `accountRef`/`profileRef`/身份字段。`needs_human` 是非错误结果，带 `human.instructions` 与 `resume` 的 `next_action`；`unknown_outcome` 是终态，带宿主 `journalId` 与禁止重试 hint；`timeout`/`cancelled`/`failed` 与调度前拒绝是 toolsurface 错误信封（`profile_busy`/`lease_lost` → `conflict`；port `policy_denied` → `permission_denied`）。
- **宿主续约。** 宿主执行器用有界 30 秒 ticker 通过 `Port.Heartbeat` 续约待定 `needs_human` 租约（最长 60 分钟），并在 `resume`/`release`/`close`、`lease_lost`、timeout/cancel、run/会话终止或宿主关闭时停止。所有生产终止路径都会停止续约：会话取消 seam（`cancelFn`）、durable stop 路由（`POST /v1/sessions/{id}/stop`、`POST /v1/runs/{id}/stop`、`POST /v1/tenants/{id}/stop` 与 `/v1/subagents/{id}/cancel`，经 harnessapi `StopRenewals` seam；目标已终态时 targets 为空但仍会停止作用域内会话的续约，作用域内没有任何 Run 则是 no-op）、子代理取消/预算耗尽路径（`SubagentOptions.SessionStopped`）以及 superagent `CancelTree`。普通 open/页面命令/空闲租约不续约，因此被放弃的 `open` 在 5 分钟空闲 TTL 后过期并释放 profile。
- **Journal/审计。** 每条已调度（已执行）调用写一条 `browser_port.command` 审计行（以及 lease 行）；pre-dispatch 拒绝（参数/身份校验、缺少 run scope 或 principal、`not_wired`）不写审计行，也绝不触达 adapter。`unknown_outcome` 在释放前写入 journal 并带宿主 `journalId`。审计/journal 失败会以不可重试的 `adapter_unavailable` 扣住结果。工具不暴露任何 journal 读动作。
- **Fail-closed adapter。** 工具与 wire 共享同一个已选 adapter。未静态绑定真实 adapter（BU adapter 任务 5.1/5.2 仍 open）时，每个动作返回类型化 `adapter_unavailable`、不可重试、无证据无租约，并写入失败的命令审计行；`KEEL_BROWSER_PORT_MOCK` 仍只是开发/测试开关。宿主运行时独立于 sidecar wire audience/secret 构建，因此即使没有 BrowserPort sidecar，模型路径也可运行（fail-closed）。

Lens 的集成契约（含 issue #4 处置）见
[`docs/LENS-BROWSER-INTEGRATION.md`](https://github.com/jixoai/keel/blob/main/docs/LENS-BROWSER-INTEGRATION.md)。
Lens 必须写进其 bid pack 的限制见
[`docs/LENS-BID-PACK-LIMITATIONS.md`](https://github.com/jixoai/keel/blob/main/docs/LENS-BID-PACK-LIMITATIONS.md)。
