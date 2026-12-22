# Plugin Extensibility — 契约冻结（keel-harness-v2 / W0.5）

> 状态：**frozen 2026-11-22**。本文件是 W0.5 契约切片的一部分，冻结三个格式：
> `plugin.yaml` 的扩展字段、`extensibility.json`（机读）与槽位/贡献语义。
> 实现校验器：`internal/pluginpkg`（`manifest.go`、`extensibility.go`）；
> 规格来源：`openspec/changes/keel-harness-v2/specs/plugin-architecture/spec.md`、
> `specs/plugin-ui-extension/spec.md`、`specs/plugin-system/spec.md`。
>
> 原则：**Harness 不内置任何具体槽位**。Harness 只提供注册/注销、贡献装载、schema 校验与
> 目标降级；槽位 id 由插件声明，并以声明者的插件 id 为命名空间。

## 1. 词汇与正交关系

| 词 | 取值 | 含义 |
|---|---|---|
| `kind` | `in-process` / `sidecar` / `webview` | **承载方式**（闭集；三者之外不解析） |
| `layer` | `kernel` / `harness` / `provider` / `ui` / `service` | **架构角色**（闭集；可选，缺省由 kind 推导） |
| `form` | `chunk` / `package` / `iframe` / `data` | 贡献的**运行形态**（闭集） |
| `arity` | `single` / `multi` / `ordered` | 槽位的**数量语义**（闭集，声明槽位时必填） |
| `target` | `web` / `native` / `tui` | 槽位可用的**客户端目标**（闭集） |

`kind` 与 `layer` 正交：kind 说「怎么装」，layer 说「契约住在哪」。缺省推导：

```
webview     → layer: ui
sidecar     → layer: provider
in-process  → layer: harness
```

显式 `layer` 覆盖推导，但必须满足承载约束（见 §2.2）。

## 2. `plugin.yaml` 扩展字段

```yaml
id: vendor.panel                 # ^[a-z][a-z0-9._-]{1,63}$
version: 1.0.0                   # semver
kind: webview                    # in-process | sidecar | webview
layer: ui                        # kernel | harness | provider | ui | service（可选）
description: One line.
metadata:                        # 可选：产品命名空间 -> 不透明 JSON，Keel 不解释
  lens.fde2e.com/apps:
    - { id: geo, label: GEO, order: 20 }

provides:
  tools: [panel_refresh]         # 安装期显式扩展工具面
  slots:                         # 本插件声明的槽位
    - id: vendor.panel.card      # 必须带本插件命名空间
      forms: [chunk, data]
      arity: multi
      targets: [web, native, tui]
      schema: { type: object }   # forms 含 data 时必填
  backends:                      # 只挂既有聚合 action，不新增 action 名
    - { tool: skills, action: view, impl: view }

network_bridge:                  # 可选：平台转发的回环 HTTP 面（仅 sidecar/webview 后端）
  prefixes: ["/link", "/api/executor"]   # 1..8 条，段感知前缀；未声明路径 404
  methods: [GET, POST, DELETE]           # 闭集；GET 自动含 HEAD，OPTIONS 恒放行
  auth: token                            # 闭集 v1 仅 token（插件自己的 capability token 是唯一授权）
  websocket: true                        # 布尔；true 要求 methods 含 GET
  max_body_bytes: 262144                 # 可选，1KiB..4MiB，只能收紧部署上限

trusted_context:                 # 可选：需要宿主签名的调用上下文（仅 sidecar/webview）
  tools: [panel_refresh]         # 必须已在 provides.tools 声明
  permissions: [session.read]    # 只能来自宿主封闭权限 registry；插件只能收窄

contributes:                     # 向槽位投出的贡献
  - { slot: vendor.panel.card, form: chunk, entry: ui/card.js }
  - { slot: vendor.panel.card, form: data, payload: { title: Card } }
  - { slot: keel.ui.settings-section, form: chunk, entry: ui/settings.js }

extensibility:                   # 官方插件必填；第三方可选
  doc: EXTENSIBILITY.md
  schema: extensibility.json
```

### 2.1 产品元数据

`metadata` 是产品自己的显示数据，Key 形如 `<reverse-domain>/<name>`（例如
`lens.fde2e.com/apps`），Value 必须是 JSON 兼容文档。Keel 只校验命名空间语法、JSON 兼容性、
总大小（64 KiB）、单值（16 KiB）、深度（8）和命名空间数量（128），不校验产品内部 schema。
未知命名空间原样保留，经 `GET /v1/plugins` 的 `metadata` 字段返回；它不参与调度、工具发现、
权限或执行，产品必须按不可信展示数据校验和渲染。

### 2.2 严格性

- 未知字段、重复键、第二个 YAML 文档：一律字段级拒绝（`KnownFields(true)`，无未知字段回退）。
- `provides.slots[].id`：必须匹配 `^[a-z][a-z0-9._-]{2,127}$`、含 `.`、且前缀等于本插件 id。
  裸名 `route` 被拒绝（提示使用 `keel.ui.route`）。
- `forms` / `targets` 非空、闭集、去重；`arity` 必填且闭集。
- 槽位声明必须自洽：某个 target 上至少要有一个 form 可渲染。`package`/`iframe` 需要图形面，
  因此「只收 iframe、只声明 tui」是非法槽位。
- `contributes[].slot` 必须命名空间化；`chunk`/`package`/`iframe` 必须带 `entry`（包内相对路径，
  不得 `..` 或绝对路径）且不得带 `payload`；`data` 必须带非空 `payload` 且不得带 `entry`。
- 贡献到**本清单声明的槽位**时，form 必须在槽位允许集内；贡献到**外部槽位**时，装配期用
  `Environment.KnownSlot` 校验「槽位存在 + form 被接受」，未知槽位 fail-closed。
- `iframe` 贡献要求 `provides.ui.entry`（`/plugins/<id>/` 的 HTML 面）。
- `kind: webview` 允许**纯 chunk 包**省略 `provides.ui`：只要至少有一个 `contributes` 条目。
- `entry` 指向的文件必须真实存在于包内（`LoadDir` 的树校验）。
- `trusted_context.tools` 只能列 `provides.tools` 已声明的工具；`trusted_context.permissions`
  只能列宿主封闭权限 registry（`access.Keys()`）中的 key，安装期逐项校验，未知 key 字段级拒绝。
  只有 `sidecar` / `webview` 可以声明（`in-process` 拒绝）。

### 2.3 网络桥（`provides.network_bridge`，change `keel-plugin-network-bridge`）

平台模型（Owner 2026-12-05）：**插件只绑回环，公网面归 Keel（当 OS）**。

- 插件 MUST 只监听回环（`127.0.0.1`/`::1`/`localhost`）。清单 MUST NOT 声明公网域名、证书或
  公网监听地址；per-plugin 公网 vhost MUST NOT 被视为平台能力。
- 声明后，Keel 在装配时从回环分配一个端口，作为宿主生成变量注入（只在 `entry.env` 点名时）：

  | 变量 | 值 |
  |---|---|
  | `KEEL_NETWORK_BRIDGE_PORT` | 分配的整数端口（插件据此 bind） |
  | `KEEL_NETWORK_BRIDGE_LOOPBACK` | `http://127.0.0.1:<port>` |
  | `KEEL_NETWORK_BRIDGE_PUBLIC` | `<部署公网基址>/plugin/<插件id>`（未配置公网基址时为空串） |
  | `KEEL_NETWORK_BRIDGE_RUN_ID` | 本次分配 run id（重启后变化，可作陈旧值检测） |

- 公网入口：`<部署公网基址>/plugin/<插件id>/<path>`，路径**原样透传**（插件内部路由无需感知
  前缀）。插件侧 helper 必须与宿主同算法（无公网基址回 loopback；路径拒绝 `.`/`..` 段、
  query 与 fragment，再做前导斜杠归一与重复斜杠折叠）。**唯一参考实现**见
  [`docs/examples/plugin-network-bridge/network-bridge.mjs`](examples/plugin-network-bridge/network-bridge.mjs)；
  `internal/netbridge/helper_contract_test.go` 会用 `node` 跑该文件逐例对比
  `netbridge.Resolve`，所以不要在文档里另写一份可能漂移的内联版本。

- 边界（Keel 守）：路径前缀 allowlist（段感知：`/link` 不覆盖 `/linkx`）、方法 allowlist、
  请求体上限（所有方法都计，含升级请求）、每插件令牌桶 + 并发上限 + 更小的升级子闸
  （升级只允许 `GET` 且只允许 `websocket` token，任何升级都不得绕过配额；`Connection`/`Upgrade`
  按**所有头值**判定，重复同名头不会把升级读成普通请求）、响应删
  `Set-Cookie` / `Service-Worker-Allowed` / `Clear-Site-Data` / CSP 系列并补 `nosniff`
  ——**非终结 1xx（`100`/`103`）的动态头块同样净化**（stdlib 在 `ModifyResponse` 之前就直接转发它），
  合法 `Link` 预加载提示保留；**trailer 同策**（正文之后的 trailer 值由响应体包装层在 EOF 前清扫，
  `Trailer` 宣告一并去掉被拒名字）、
  剥离 `Cookie` / `X-Tenant-ID` / `X-Bot-ID` / `X-Account-ID` / `X-API-Key` / `X-Keel-Ticket`、
  只转发**非 `keel_` 前缀的 Bearer**（deny-by-default，Keel 的任何凭据形状都不进插件）、
  剥 `?ticket=`；上游 `Host` 改写为 `127.0.0.1:<port>`，原始 Host 进 `X-Forwarded-Host`。
- 授权：v1 只有 `auth: token`——**插件自己的 capability token 是唯一授权**，Keel 不持有插件凭据、
  也不为 `/plugin/` 要求 Keel 会话。平台拒绝时回 `{code,error,gateway:"keel-plugin-network-bridge"}`，
  与插件自身 404 可区分。
- 部署开关 `KEEL_PLUGIN_NETWORK_BRIDGE=off`：关闭时 `/plugin/` 一律 404、不分配端口；清单声明
  了该块却跑在关闭部署的插件**拒绝激活**（不假装成功）。
- WebRTC/媒体中继、per-plugin 自定义域名、运行时变更路径：不在本期（proposal/design 有路线边界）。

### 2.4 layer 与承载约束

| layer | 允许 kind | 理由 |
|---|---|---|
| `kernel` | `in-process` | loop seam 编译进内核进程 |
| `harness` | 任意 | 工具/服务在 Harness 装配 |
| `provider` | `sidecar` / `webview` | provider 在独立进程；webview 可带 sidecar 后端 |
| `ui` | `webview` | 客户端资源包 |
| `service` | `sidecar` / `in-process` | 独立服务（gRPC）；in-process 只承载客户端/注册配置，`webview` 不允许；gRPC 传输见 §8 defer |

`provides.provider.layer: provider` 仍是 provider 类型的专属声明；顶层 `layer` 是架构角色，
两者都出现时应当一致。

## 3. 槽位 id

### 3.1 第一方冻结集

以下 id 由第一方插件声明，**不是 Harness 内置清单**；`keel.ui` 卸载时它们与贡献一并撤销。

| 槽位 id | 声明者 | 允许形态 | 典型用途 |
|---|---|---|---|
| `keel.ui.route` | `keel.ui` | chunk / package / iframe | 页面/路由 |
| `keel.ui.nav` | `keel.ui` | data | 导航项 |
| `keel.ui.action` | `keel.ui` | data | 工具条动作 |
| `keel.ui.tool-renderer` | `keel.ui` | chunk | 工具调用渲染 |
| `keel.ui.message-part` | `keel.ui` | chunk | 消息部件 |
| `keel.ui.sidebar` | `keel.ui` | chunk / iframe | 侧栏面板 |
| `keel.ui.settings-section` | `keel.ui` | chunk | 设置分区 |
| `keel.ui.surface` | `keel.ui` | package / iframe | 独立表面/重型工具 |
| `keel.tasks.widget` | `keel.tasks` | chunk | 任务卡部件 |

第三方插件可以声明自己的槽位（如 `acme.analytics.panel`），命名空间必须等于其插件 id；
其他插件向该槽位投贡献时**不需要改 Harness**。

### 3.2 形态 × 目标

| form | 运行方式 | web | native | tui |
|---|---|---|---|---|
| `chunk` | NSH 动态导入，宿主树内组件 | ✅ | ✅ | ✅（ratatui 原生视图） |
| `package` | NSH 签名包，独立 surface + HostLimits | ✅ | ✅ | ❌ 显式不可用 |
| `iframe` | iframe / WebView | ✅ | ✅ | ❌ 显式不可用 |
| `data` | 宿主消费的 JSON | ✅ | ✅ | ✅ |

TUI 上的不可用必须**显式降级**：入口隐藏或显示「此面板在终端中不可用（需要图形界面）」，
并提供在浏览器中打开的入口；不得静默消失或渲染空白。

## 4. 能力与权限边界

- UI 只消费投影，不直写领域真值。读自身状态、调自身工具、请求审批、订阅事件一律经宿主桥
  （NSH `host.call` / `host.on`，命名空间 `keel.*`）。
- 宿主按插件 `permissions` 与声明裁剪可授予的 name 前缀；越权调用以 `ERR_ACCESS_DENIED`
  类型化失败并写审计。桥不暴露宿主密钥、凭据或跨租户数据。
- `chunk` 与宿主同 VM：只允许已安装并通过审批的插件；不为每个 chunk 新建 VM。
- `package` 由宿主设置 `HostLimits`（堆、加载时限、单次调用时限、节点上限），关闭即卸载 VM。
- `iframe` 是兜底形态：界面必须显式标注「非原生主题」，TUI 不可用。
- 主题令牌由宿主提供（solid-glass + shadcn 令牌）；插件不得硬编码颜色、字体、圆角、阴影或图标族。

### 4.1 可信调用上下文（`keel.invocation`，change `plugin-trusted-context`）

sidecar 只收到 `arguments` 时无法区分调用者：模型可以在参数里伪造 `botId`/`accountId`。
本契约把调用者身份从模型手里拿走：

- **信封**：每个 trusted 工具调用的 `tools/call` 带 MCP `_meta["keel.invocation"]`，字段固定为
  `v/tenantId/botId/accountId/sessionId/runId/toolCallId/requestId/pluginId/tool/permissions/
  scopes/issuedAt/exp/nonce/sig`。`issuedAt`/`exp` 是 Unix 毫秒；默认 TTL 30s，且不超过工具调用
  deadline；`nonce` 一次性；`sig` 是 HMAC-SHA256 对规范化 JSON（固定键序、权限排序、前缀
  `keel.invocation.v1\n`）的签名。签名密钥由部署密钥 `KEEL_SECRET_KEY` 经 HKDF-SHA256
  域分离派生，sidecar 永远拿不到主密钥。
- **只由宿主组装**：宿主在 `toolauth` 解析出 Session 主体之后才签名。模型参数里的 `_meta`
  （大小写变体）或 `keel.invocation`（`_`/`-`/`.` 分隔符变体，任意对象深度）一律类型化拒绝；
  结构嵌套超过 32 层时整棵参数 fail closed。`tenantId/botId/accountId/sessionId/...` 等身份键
  在**任意对象深度**被移除（路径写入审计）。裸 `meta` 不是协议元数据，参数与结果里都按普通
  字段保留；只有 `_meta` 是保留拼写。不存在 args-only 身份回退（alpha 阶段无兼容层）。
- **模型路径限定**：trusted 工具目前只在模型 run 的工具执行路径可用——那里由 runner 盖上
  `ToolRunScope`。插件 UI 桥、聊天命令等 `Manager.InvokePluginTool` 调用不会盖 scope，
  trusted 工具会以 `no_principal` 拒绝；legacy 工具在这些路径继续工作。
- **能力协商**：sidecar 在 `initialize` 结果声明 `capabilities.trusted_context`
  （`{envelope:"keel.invocation", verify:true|false}`）。声明了 trusted 工具的插件在没有该能力
  的 sidecar 上**拒绝激活**（`ErrPluginTrustedContext`，HTTP 409），不会发出不带信封的调用。
  未声明 trusted 工具的 legacy 工具继续工作。
- **权限边界**：宿主强制权限仍是封闭 registry（`access.Keys()`）。插件清单只能收窄它收到的
  有效 key/scope；**运行时不允许注册全局 key**。Lens `SourceAccount`、BU profile 归属等领域
  ACL 留在插件内，插件用信封里的可信 tenant/Bot/account/session 判定，不得相信模型参数。
- **审计**：每次 sidecar 调用/拒绝写一行 `plugin_audit`（`action=invoke`），detail 含
  tenant/Bot/account/session/toolCallId/tool/trusted/reason（及被剥离的参数键名），
  **不写信封、nonce 或签名**。sidecar 拒绝返回带同一 `toolCallId` 的类型化 denial
  （`gateway.CodeUnavailable` + `error.data` 里的 `{code,message,pluginId,tool,toolCallId}`）；
  宿主用自己发起的调用覆盖 sidecar 回报的 plugin/tool/toolCallId，拒绝不可伪造关联 id。
  回调审计（`action=verify`）只在签名/audience 验证通过后才把行归到真实 plugin；此前
  （非 loopback、错 service secret、坏 body/token、重放、签名/audience 失败）的行归到保留
  subject `keel.plugin-context`，token/请求的 claimed audience 只作为 detail 记录。
- **可选校验回调**：不持有宿主密钥的 sidecar 可调用宿主校验 seam（`POST
  /v1/plugin-context/verify`，body `{token,pluginId,tool,toolCallId}`，`Authorization: Bearer
  <service secret>`）。token 一次性：校验成功即消费 nonce，重放 409，过期/签名不符 401，
  audience 不符 403。服务只接受 loopback 对端；它由 `internal/plugincontext.VerificationService`
  实现，`keel serve` 在插件启动前绑定一个独立的 `127.0.0.1:<ephemeral>` 监听器并在产品层关闭时
  一起关闭（不挂到产品 mux：产品面要求 edge 用户主体）。回调审计写真实 `plugin_audit`
  （`action=verify`，含 tokenId/plugin/tool/toolCallId/principal/result/reason，不含 token/信封/
  签名）。sidecar 在清单里声明想要的两个宿主变量名即可收到值：

  ```yaml
  entry:
    env:
      - KEEL_PLUGIN_CONTEXT_URL       # 宿主注入 http://127.0.0.1:<port>/v1/plugin-context/verify
      - KEEL_PLUGIN_CONTEXT_SECRET    # 宿主注入每进程随机 service secret
  ```

  宿主只为清单声明的名字注入这两个值（清单不能自选 URL 或 secret），并且**只在清单声明了
  `trusted_context.tools` 时注入**：legacy sidecar 不会拿到共享的 service secret。签名密钥
  `KEEL_SECRET_KEY` 及派生 key 永远不进 sidecar。

### 4.2 BrowserPort sidecar（`keel-browser-port`）

BrowserPort v1 复用同一份 `keel.invocation` 信封，但它是**独立的一条 loopback wire**
（`POST /v1/browser-port/v1/commands`），不是插件工具调用路径：

- 只有**一个** sidecar 能收到宿主生成的 `KEEL_BROWSER_PORT_URL` /
  `KEEL_BROWSER_PORT_SECRET`；该清单必须在 `entry.env` 同时声明两个名字，并恰好声明一个
  `trusted_context` 工具（wire audience 由它派生）。只声明一个名字会在激活时失败；两个清单
  同时声明会让启动失败。
- 生产默认绑定 fail-closed port（每个命令 `adapter_unavailable`）；in-process mock 只在
  `KEEL_BROWSER_PORT_MOCK` 开发/测试开关下绑定。真实 adapter 是静态装配的，没有动态
  browser-adapter 插件加载；BU adapter 是后续工作，契约不暴露 Omni 命令名。
- 模型侧的 `browser` 工具是**宿主运行时的产品扩展**（`ExtraTools` 中与 `owner`、`sandbox`
  并列，受 `browser.use` 与 Bot Harness 白名单门控），不是 sidecar 提供的插件工具；它走宿主
  共享执行器与可信会话 principal，不依赖 BrowserPort sidecar 清单。`keel.browser-use` 仍是
  未合并且不是模型面，in-process 插件发布名为 `browser` 的工具会在装配时与产品扩展重名而
  被拒绝（fail closed）。
- 命令/结果/租约/journal/审计的完整契约见站点
  [`site/docs/harness/browser-port.md`](../site/docs/harness/browser-port.md)；Lens 集成与
  issue #4 处置见 [`docs/LENS-BROWSER-INTEGRATION.md`](LENS-BROWSER-INTEGRATION.md)，bid pack
  限制见 [`docs/LENS-BID-PACK-LIMITATIONS.md`](LENS-BID-PACK-LIMITATIONS.md)。

## 5. `extensibility.json`（机读）

`extensibility.json` 是创造模式的聚合输入；`EXTENSIBILITY.md` 是人读版本。
契约版本：`keel.plugin-extensibility/1`。所有数组键**必须出现**（空用 `[]`），未知字段拒绝。

```json
{
  "schema": "keel.plugin-extensibility/1",
  "plugin": "keel.web-search",
  "version": "1.0.0",
  "summary": "One tool that searches the live web through a fallback chain.",
  "slots": [],
  "contributes": [],
  "configuration": [
    { "key": "KEEL_WEB_SEARCH_LIMIT", "type": "integer", "description": "Default result count (1–10)." }
  ],
  "hooks": [],
  "providers": [
    { "port": "web.search", "description": "Search provider consumed by the web plugin." }
  ],
  "examples": [
    { "title": "Search the web", "description": "Call the search tool with a query.", "snippet": "{\"query\":\"keel harness\"}" }
  ],
  "limits": [
    { "name": "total_budget_ms", "value": "30000", "description": "Whole fallback chain budget." }
  ]
}
```

字段规则：

| 字段 | 规则 |
|---|---|
| `schema` | 必须等于 `keel.plugin-extensibility/1` |
| `plugin` / `version` | 必须与 `plugin.yaml` 的 `id` / `version` 完全一致 |
| `slots` / `contributes` | 与 `plugin.yaml` 的 `provides.slots` / `contributes` 按**基础面**（slot/form/entry/payload）逐项一致；`part`/`mime` 是文档侧的认领字段，不写进 `plugin.yaml`（装配期比对） |
| `configuration[].key` | `^[A-Z][A-Z0-9_]{0,63}$`；唯一；`type ∈ string\|integer\|number\|boolean\|string_list\|object` |
| `hooks[].event` | 闭集 hook 事件名（与 `provides.hooks` 同语法） |
| `providers[].port` | 小写 feature port（与 `modelprovider.ValidFeaturePort` 同规则） |
| `examples[]` | `title` + `description` 必填 |
| `limits[]` | `name` + `value` + `description` 必填；`value` 是展示字符串（如 `30000`、`10 MB`） |

### 5.1 附件预览认领（change `keel-plugin-attachment`）

附件预览复用 `keel.ui.message-part`（该槽位仍是通用消息部件槽位，不归附件专属）。
认领信息随 `extensibility.json` 的同一条贡献下发：

```json
{
  "slot": "keel.ui.message-part",
  "form": "chunk",
  "entry": "ui/pdf-preview.js",
  "part": "attachment",
  "mime": ["application/pdf", "image/*"]
}
```

规则：

- `part` 只允许 `attachment`，且只在 `slot=keel.ui.message-part` 上合法；`mime` 必须与
  `part=attachment` 同时出现。
- `mime` 每项是 `type/subtype` 或 `type/*`：小写、无参数、无空项、无 `*/subtype`；
  单条贡献最多 32 项、每项 ≤128 字节。超过 128 字节或含大写/参数/非法通配位置即字段拒绝。
- 同一插件内**同一 MIME 模式不得重复**（`contributes[i].mime[j]` 字段路径报错）；
  跨插件不做全局唯一。
- 未提供 `extensibility.json` 的包不能被识别为附件渲染器；它仍可向
  `keel.ui.message-part` 投普通消息部件。
- 宿主按插件声明顺序选择第一个 ready、target 可用且 MIME 匹配的贡献：**先声明先匹配**。
  多个插件声明同一模式是合法竞争，不是一个需要宿主去重/合并的配置错误；顺序就是结果。
  跨插件的顺序就是 `GET /v1/plugins` 的 inventory 顺序（当前按 plugin id 排序；插件内按
  `contributes[]` 声明顺序），UI 不得自行重排。
- 安装/启用审批展示将认领的槽位、form、`part=attachment` 与 MIME 列表；停用/卸载在同一
  generation 撤销贡献。渲染器 MUST 保留文件名、大小与下载/打开入口。
- `part`/`mime` 只属于 `extensibility.json`：写进 `plugin.yaml` 的 `contributes` 是字段级拒绝。

### 5.2 官方发布门禁

- 官方插件 MUST 在 `plugin.yaml` 声明 `extensibility.doc` + `extensibility.schema`，两个文件
  MUST 存在；缺任一字段或文件即拒绝发布（`Environment.RequireExtensibility`）。
- 第三方插件 MAY 省略：安装不受影响，但在市场与创造模式目录中标记「不可被创造模式利用」。
- `extensibility.json` 与 `plugin.yaml` 漂移（插件 id/版本/槽位/贡献不一致）即拒绝装载。

### 5.3 创造模式聚合协议

`keel.creation` 聚合本机**所有已安装插件**（含第三方）的上述文档，形成机器可读目录，经只读
发现工具交给 AI。目录与装配事实同源：插件启停后目录同步更新；卸载即从目录消失。
聚合口径与 `plugins/keel.plugin-market/catalog.json` 同源（单一真值）。

## 6. 四层装配与 row id overlay

装配是**四层叠加**，不是代码里的 if/else 分支：

```
base bundle        （默认装配：内核 seam + 记忆卫生 + 产品件）
   ↓ row id 覆盖
mode bundle        （serve / headless / tui / sdk）
   ↓ row id 覆盖
preset             （工具/提示/技能的行为覆盖）
   ↓ row id 覆盖
config.toml        （用户配置；可轮转）
```

- 每一行有稳定 **row id**（`<plugin-id>#<row>`，如 `keel.shell#bash-local`）。覆盖按 row id
  进行，**last write wins**；没有 row id 的行不参与覆盖。
- 覆盖只替换该 row 的实现/参数，不重排其他 row；启动顺序由「服务可用性」驱动，不手写。
- 例：`headless` 只把 `keel.ui#shell` 覆盖为 absent，base 的其余 row 原样保留；preset 关闭
  `bash` 只影响该会话的工具清单，不改写 base/bundle 定义。
- `config.toml` 轮转是**不可变版本 + 账本锚点**：写 `config.toml.new` → fsync → `rename()`
  原子覆盖；旧版按事件序号锚定。一次 run 固定使用一个版本（`configHash` + `anchorEventSeq`），
  中途轮转只影响下一次 run。
- 子代理 fork 继承父 run 的配置版本，随后可写自己的 `config.toml`。

当前 `internal/assembly` + `internal/loadout` + `internal/servicegraph` 表达「服务图」这一层；
base/mode/preset 的 row id 覆盖由 `internal/assembly` 实现，`config.toml` 的严格解析与
`config.toml.new → fsync → rename()` 原子轮转由 `internal/assembly` +
`internal/configfile` 实现（W3.config）。生产 base 目前只携带 service rows，非 service row
的覆盖进入服务图仍留 W8/W9。

## 7. layer 边界与架构测试

依赖方向只能向下：

```
ui (web/**)  ──→  harness / kernel（经 HTTP/SSE 与宿主桥，不 import）
harness      ──→  provider / service / kernel
provider     ──→  kernel（seam 结构体/接口）
service      ──→  自身存储；不得 import harness/product
kernel       ──→  只依赖自身 + 标准库/第三方（不 import 任何上层）
```

`internal/architecture` 用 `go list -deps` 断言：

- kernel 包不得 import harness/provider/service/product（含 `layerfs`、`tasklog`、`fileplugin`、
  `placement`、`toolsurface`、`notify`、`gateway` 等）；
- harness 包不得 import `cmd/keel` / `cmd/runtime`（装配是命令的职责）；
- service（`layerfs`、`blob`）不得 import harness/product；
- provider 边界的 Go 侧是 `internal/gateway`（sidecar 协议），不得 import harness/product。
  **注意**：`internal/provider` 是内核 loop 使用的**进程内 LLM adapter**，属于 kernel seam，
  不是插件 provider 层；`internal/modelprovider` 是清单/设置共用的 provider 类型 schema，
  不是进程边界；
- 没有任何 Go 包 import `web/**`（UI 是独立客户端，只经协议通信）。

已登记的 Phase A 例外：`layerfs` 目前是进程内 Go CAS（`internal/layerfs`），Harness 直接
import；Rust + gRPC 传输与「service 只经 gRPC」的强约束见 §8 defer。架构测试只断言方向，
不把 Phase A 的进程内实现伪装成已完成的 gRPC 边界。

## 8. 明确不在本契约内（defer）

以下项**不在 W0.5 实现**，已登记到 `openspec/changes/keel-harness-v2/evidence/w05-contract.md`
的 backlog；不要用半成品代码冒充：

- macOS native target 产物（NSH 多平台构建直接产出，本切片不做）。
- NSH 0.5 升级（Window API / 媒体 grant / `focus-visible` / `activationPolicy`）。
- 桌面壳：托盘、全局快捷键、自更新/OTA。
- RSS 采样器（`scripts/acceptance-rss.sh`，≤500MB 协议）。
  （W0 RSS 切片已交付：`scripts/acceptance-rss.sh` + `scripts/lib/rss_sampler.py`，
  证据 `openspec/changes/keel-harness-v2/evidence/w0-rss.md`；本 W0.5 契约文本不再变更。）
- layerfs Rust + gRPC（含 proto、健康检查、端口、SIGKILL sweep）。

已由后续 change `keel-creation` 落地、不再属于 defer：plugin install/state/audit 的
`tenant_id` 过滤（`plugins(tenant_id,id)`、`plugin_audit.tenant_id NOT NULL`，manager 绑定一个
tenant，跨租户 404；单租户部署仍是一个 tenant，无第二套代码路径）。

## 9. 校验入口

```bash
go test ./internal/pluginpkg                 # 字段级校验器 + 官方文档门禁
go run ./plugins/tools/verifypkg             # manifest + 真 sidecar 握手 + 扩展面文档
node scripts/plugin-catalog.mjs --check      # catalog 唯一真源与 COVERAGE 对账
```

字段级错误路径示例：`provides.slots[0].forms[1]`、`contributes[2].form`、
`extensibility.schema: contributes[0].slot`。
