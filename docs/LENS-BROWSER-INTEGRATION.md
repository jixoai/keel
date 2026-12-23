# Lens × Keel BrowserPort 集成说明

> 状态：Keel 侧 BrowserPort v1 契约、loopback wire、journal HTTP 读路由、单 profile 租约、
> unknown_outcome journal、审计与 in-process mock 已交付（change `keel-browser-port`，
> 任务 1.x–4.x 及 journal 路由）。
> **BU adapter（任务 5.1/5.2）尚未交付**：它依赖本仓库之外现有的 loopback Omni bridge，
> 本说明只记录边界，不声称 adapter 可用。Lens 领域内的账号/profile 规则、离线队列与
> 平台变更检测由 Lens 拥有（issue #4 处置见 §7）。
>
> 本文是 Lens 团队的集成契约说明；Keel 侧的实现细节见
> [`site/docs/harness/browser-port.md`](../site/docs/harness/browser-port.md)。

## 1. 交付边界

| 能力 | 状态 | 归属 |
| --- | --- | --- |
| 提供方无关的页面命令/控制操作词表 | 已交付 | Keel |
| `POST /v1/browser-port/v1/commands` loopback wire | 已交付（命令路由） | Keel |
| 可信 `keel.invocation` 信封 + 每进程 service secret | 已交付 | Keel |
| 单 profile 租约、heartbeat、`profile_busy`/`lease_lost` | 已交付 | Keel |
| `needs_human` + `resume`（无凭据捕获） | 已交付 | Keel |
| 类型化 timeout/cancelled/unknown_outcome | 已交付 | Keel |
| 证据哈希、脱敏、adapter 本地 blob 引用 | 已交付 | Keel |
| `browser_port_journal`（PG/SQLite）+ caller/operator 服务读 | 已交付 | Keel |
| `auth_events` 审计行（command/lease/journal） | 已交付 | Keel |
| in-process mock + 导出 conformance 套件 | 已交付 | Keel |
| BU adapter（Omni bridge 映射） | **未交付**（任务 5.1/5.2 open） | Keel 后续 + 仓库外 bridge |
| journal HTTP 读路由（caller + operator） | 已交付（`GET /v1/browser-port/v1/journal/{journalId}` / `GET /v1/admin/browser-port/journal/{journalId}`） | Keel |
| 账号/profile 归属与「一账号一 profile」 | Lens 领域规则 | Lens |
| 离线工作队列、平台/选择器变更检测 | Lens Core | Lens |
| bid pack（含 CA/USB 限制声明） | Lens 交付物 | Lens |

## 2. 分工原则

Keel 只定义**端口**：谁在调用、能做什么、结果如何分类、证据/审计边界在哪里。Lens 定义
**领域**：SourceAccount、profile 归属、一个账号允许几个 profile、哪些动作可以排队、平台
变化如何发现和修复。

- Keel 的租约键是 `(tenant, accountRef, profileRef)`，只保证「一个 profile 同时最多一个
  活跃租约」。Keel **不**强制「一个账号一个 profile」——这是 Lens 的产品规则。
- `accountRef`/`profileRef` 是 Lens 从可信主体与自己的领域存储派生的不透明字符串；Keel
  不解析。模型参数里出现的身份/引用一律不得成为调用依据。
- 宿主的审计/证据只回答「哪个 Bot/account/session 用了哪个 profile、命令与结果是什么」，
  不保存页面正文、表单值、cookie 或凭据。

## 3. 调用方式

### 3.1 Sidecar 清单

BrowserPort 只把两个宿主生成变量注入**一个** sidecar：该清单必须在 `entry.env` 同时声明
两个名字，并恰好声明一个 `trusted_context` 工具。只声明一个名字会在激活时失败并指出缺失
的名字；两个名字都不声明则一个也拿不到，wire 路由保持不武装。

```yaml
id: lens.browser
version: 0.1.0
description: Lens browser sidecar over BrowserPort.
kind: sidecar
provides:
  tools: [browser_call]
trusted_context:
  tools: [browser_call]      # 必须且只能有一个 trusted tool 作为 wire audience
entry:
  command: [lens-browser-sidecar]
  env:
    - KEEL_BROWSER_PORT_URL      # 宿主注入 http://127.0.0.1:<port>/v1/browser-port/v1/commands
    - KEEL_BROWSER_PORT_SECRET   # 宿主注入每进程随机 secret
```

wire audience 在 boot 时从这一份清单派生为 `{manifest.ID, trusted tool}`。两个清单同时
声明会导致启动失败（歧义不是可运行状态）。

### 3.2 请求

sidecar 把模型工具调用里收到的 `_meta["keel.invocation"]` 原样放进请求的
`invocation` 包装，并带上 `Authorization: Bearer <KEEL_BROWSER_PORT_SECRET>`：

```http
POST /v1/browser-port/v1/commands
Authorization: Bearer <KEEL_BROWSER_PORT_SECRET>
Content-Type: application/json
```

```json
{
  "v": 1,
  "requestId": "req_01",
  "command": "open",
  "leaseId": "",
  "accountRef": "lens-acct:acme",
  "profileRef": "lens-profile:acme-main",
  "deadlineMs": 30000,
  "invocation": { "keel.invocation": { "…": "工具调用 _meta 里的信封" } },
  "args": { "url": "https://example.test/" }
}
```

约束：

- 路由只接受 loopback（`Host` 头与传输对端都是）；请求体 ≤1 MiB；`deadlineMs` 1–300 秒，
  默认 30 秒。`args.timeoutMs > 0` 且大于 `deadlineMs` 时会被夹到 `deadlineMs`。
- `requestId` 最长 128 字节，是审计/journal 关联键；`accountRef`/`profileRef` 最长 256
  字节；`leaseId` 在 wire 结构上最长 256 字节，但租约注册表只接受 ≤128 字节的 id，更长或为
  空时返回 `lease_lost`。除 `open` 外必须带 `leaseId`；`open` 不得带。
- 命令参数是封闭矩阵，命令不允许的字段会得到 `invalid_request`，不是被忽略。
- `requestId` 的随租约幂等缓存尚未实现；有副作用的重复请求仍是一条新命令，不要依赖它去重。

### 3.3 结果

adapter 结果通常 HTTP 200，由 `outcome` 与 `error.code` 承载语义；dispatch 前的失败
（secret/信封/形状）使用 HTTP 状态码。审计写入失败会扣住结果并返回
`adapter_unavailable`（503）。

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
  "evidence": {
    "url": "https://example.test/",
    "title": "Example",
    "capturedAt": "2026-11-29T10:00:00Z",
    "html": "…bounded/redacted prefix…",
    "htmlSha256": "…",
    "htmlRef": "blob:sha256:…"
  }
}
```

lease 对象会回显绑定的 `accountRef`/`profileRef`，但不含页面、cookie 或凭据。证据字节留在
adapter 本地，按租约存活；v1 没有 wire 读路由，租约结束后 ref 解析为 `not_found`。

### 3.4 Journal 读路由

`unknown_outcome` 返回的 `journalId` 可通过两条宿主路由读取（响应是完整 `JournalEntry`：
标识符、不透明的 `accountRef`/`profileRef`、五个证据 SHA-256 摘要与时间戳，不含页面正文、
表单值、blob ref、cookie 或凭据）：

- **caller**：`GET /v1/browser-port/v1/journal/{journalId}`，与命令同一条 loopback
  edge-bypass 面——`Authorization: Bearer <KEEL_BROWSER_PORT_SECRET>`，并由于 GET 无请求体，
  把工具调用里收到的 `keel.invocation` 信封对象放进 `X-Keel-Invocation` 请求头。只有校验过的
  tenant/Bot/account/session/tool-call 五项绑定与存储行完全匹配才返回；不匹配或不存在一律
  `404 not_found`。该 GET 以只读方式校验信封（结构、签名、有效期、audience、权限与五项绑定），
  **不要求也不消耗 nonce**：同一可信工具调用的命令 `POST` 已消耗该信封 nonce，因此提交命令后
  立即用同一信封读取它刚产生的 `journalId` 是正常且受支持的流程；命令 `POST` 本身仍单次使用。
- **operator**：`GET /v1/admin/browser-port/journal/{journalId}`，走宿主 admin 面，凭据为
  `KEEL_ADMIN_KEY` Bearer，tenant 取 `X-Tenant-ID` 或 `?tenantId=`；跨 tenant 返回
  `404 not_found`。

每次读取都写一条 `browser_port.journal` 审计行；审计或存储失败返回 `503 adapter_unavailable`
且不释放任何行数据。

## 4. 身份映射

| Lens 概念 | BrowserPort 字段 | 规则 |
| --- | --- | --- |
| 可信 tenant/Bot/account/session/tool-call | `Invocation` 五字段 | 只来自校验过的 `keel.invocation`；全部必填 |
| Lens `SourceAccount` | `accountRef` | 不透明、≤256 字节；由 Lens 从可信主体派生 |
| 浏览器 profile | `profileRef` | 不透明、≤256 字节；归属与数量规则在 Lens |
| 一次调用 | `requestId` / `toolCallId` | `toolCallId` 来自信封；`requestId` 由调用方生成 |

`accountRef`/`profileRef` 绝不能来自模型参数。跨 tenant/account 出示的 ref 返回
`policy_denied`；宿主不会为它新开 profile。

## 5. 租约生命周期

1. `open` 成功 → 返回 `leaseId`、`lease.expiresAt`、证据。
2. 后续命令带 `leaseId`；空闲 TTL 默认 5 分钟，总生命周期默认 60 分钟。
3. 需要保活时调用 `heartbeat`（wire 控制操作，不是页面命令），在 TTL/总生命周期内续期。
4. `release` 或 `close` 幂等释放；进程重启后租约丢失，`getState` 返回 `lease_lost`。

错误处理：

- `profile_busy`：另一个活跃租约持有同一 `profileRef`；带 `retryAfterMs`，**不要**另开
  第二个浏览器上下文。
- `lease_lost`：租约过期/重启/被释放；重新 `open` 并重新观察，不要重放进行中的副作用。
- `unknown_outcome`：终态，禁止自动重试；用 `getState`、journal 或人工对账。

## 6. 结果与重试矩阵

| 结果 | Lens 应该做什么 | 自动重试 |
| --- | --- | --- |
| `ok` | 消费证据/引用。 | 只读命令可在 deadline 内重试。 |
| `needs_human` | 展示/聚焦可见窗口（`windowVisible`）；人类完成后 `resume`。 | 否 |
| `timeout` + `attempted=false` | 只读命令可重试；有副作用命令交给 Lens 队列策略。 | 只读 |
| `timeout` + `attempted=true` | 当作可能已发生；按 `unknown_outcome` 的路径对账。 | 否 |
| `cancelled` | 幂等；无需补偿。 | 否 |
| `unknown_outcome` | 记录 `journalId`（若有）；`getState`/journal/人工对账。 | **绝不** |
| `failed` | 按 `error.code` 分支；`unsupported` 表示契约不支持（如 CA/USB）。 | 按码 |

`profile_busy`/`adapter_unavailable` 可能带 `retryAfterMs`；宿主租约注册表返回持有者剩余
TTL，并夹在 1–30000 毫秒之间；其他错误没有重试提示。只读命令是
`read`、`snapshot`、`getState`、`screenshot`。

## 7. Issue #4 处置

| issue #4 诉求 | 处置 | 归属 |
| --- | --- | --- |
| 提供方无关的浏览器契约 | BrowserPort v1（封闭命令/结果/证据/审计）已交付 | Keel |
| 人类在环（登录/2FA/captcha/consent） | `needs_human` + `resume`，可见窗口，无凭据捕获 | Keel |
| 证据与可归因审计 | 证据哈希/脱敏；`auth_events` 三类审计行 | Keel |
| 未知结果不静默重试 | `unknown_outcome` + 持久 journal + 人工/`getState` 对账 | Keel |
| 「一个账号一个 profile」 | Keel 只保证一 profile 一活跃租约；账号↔profile 数量规则由 Lens 执行 | Lens |
| 离线工作队列 | **不在 Keel v1**；Lens Core 在 `unknown_outcome` journal、`retryAfterMs`、证据与 `lease_lost` 之上实现 | Lens Core |
| 平台/选择器变更检测 | **不在 Keel v1**；Lens Core 基于证据与结果自行检测/修复 | Lens Core |
| CA 证书 / USB key | **显式 unsupported**；adapter 返回 `unsupported`，不启动部分流程 | Keel 契约 + Lens bid pack 声明 |

Issue #4 的剩余两项（离线队列、平台变更检测）是**有意的范围决定**，不是遗漏：Keel 不排队、
不重放、不检测选择器漂移；它只提供 Lens 所需信号。Lens 必须在自己的 Core 中实现这两项，
并在产品文案/bid pack 中按此口径表述。

## 8. 开发与联调

- **Mock**：设置 `KEEL_BROWSER_PORT_MOCK=1` 后，宿主绑定进程内确定性 mock；它覆盖全部
  命令、类型化结果、证据/脱敏与跨账号拒绝。mock 是开发/测试开关，生产默认 fail-closed
  （每个命令 `adapter_unavailable`），有效 secret+信封也不能让生产出现 mock 成功。
- **Conformance**：任何真实 adapter（包括未来 BU adapter）在绑定前必须通过
  `internal/browserport/browserporttest` 的导出套件；它只驱动公开契约，不 import adapter
  内部。
- **路由武装**：只有当唯一 sidecar 同时声明两个 env 名与一个 trusted tool 时才挂载；没有
  匹配时不武装，路径留在普通 session/bot-key 边界并 fail closed。

## 9. BU adapter 与 Omni 边界（未交付）

- 任务 5.1/5.2 仍然 open：把现有 loopback Omni bridge 映射到 BrowserPort，复用已归档的
  `plugin-trusted-context` 信封；没有 args-only 回退。
- **bridge 的实现位于本仓库之外**，本 change 不包含它，也不声称 BU adapter 已经可用。
- Omni 命令名、profile id 与错误字符串必须留在 adapter 内部；契约、证据、审计与 Lens
  领域模型都不得暴露或依赖它们。adapter 必须通过同一 conformance 套件。
- 在真实 adapter 绑定之前，生产 BrowserPort 保持 fail-closed。

## 10. 当前实现边界

1. **Journal HTTP 读路由已接线。** caller 用 `GET /v1/browser-port/v1/journal/{journalId}`
   （同一 loopback secret + 请求头 `X-Keel-Invocation` 携带宿主签名 `keel.invocation` 信封，
   只读校验签名/有效期/audience/权限/绑定而不消耗 nonce，使提交命令后的同一工具调用能读取
   刚产生的 `journalId`；只有校验过的 tenant/Bot/account/session/tool-call 五项绑定与存储行
   完全匹配才返回，否则一律 `not_found`）；operator 用
   `GET /v1/admin/browser-port/journal/{journalId}`（`KEEL_ADMIN_KEY` + tenant `X-Tenant-ID`
   或 `?tenantId=`）。两者返回完整 `JournalEntry`（标识符、不透明 `accountRef`/`profileRef`、
   证据哈希与时间戳），不返回页面正文、表单值、blob ref、cookie 或凭据。
2. **`requestId` 幂等缓存未实现。** 当前是关联键，不是去重保证。
3. **模型侧 `browser` 工具是宿主产品扩展，不是 sidecar。** 模型不能直接触达 wire（它需要
   每进程 secret 与可信信封）；模型可调用宿主注册的产品扩展工具 `browser`（`browser.use`，
   封闭的 15 个 BrowserPort 动作、可信身份与默认 profile 绑定、`needs_human`/`resume`、
   `unknown_outcome`/`journalId`），与 wire 共享同一宿主执行器、审计与租约。未绑定真实
   adapter 时，该工具每个动作都返回类型化、不可重试的 `adapter_unavailable`（fail-closed）。
   API key 与信封仍只属于可信 sidecar。见 `site/docs/harness/browser-port.md` §10。
4. **CA/USB 不支持**，CAPTCHA 求解是人的动作；bid pack 必须声明这些限制，见
   [`docs/LENS-BID-PACK-LIMITATIONS.md`](LENS-BID-PACK-LIMITATIONS.md)。

## 11. 参考

- 站点契约页：[`site/docs/harness/browser-port.md`](../site/docs/harness/browser-port.md)
- bid pack 限制：[`docs/LENS-BID-PACK-LIMITATIONS.md`](LENS-BID-PACK-LIMITATIONS.md)
- OpenSpec change：`openspec/changes/keel-browser-port/`
- 契约源码：`internal/browserport/`（v1 wire、租约、journal、审计、mock）
- 宿主装配：`cmd/keel/browser_port.go`、`cmd/keel/browser_tool.go`、`cmd/keel/serve.go`
