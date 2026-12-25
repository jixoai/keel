# Lens bid pack：BrowserPort 限制清单

> 状态：Keel `keel-browser-port` change 交付的 BrowserPort v1 能力边界。**这份文件是给
> Lens bid pack 引用的事实来源；bid pack 本身是 Lens 的交付物，Keel 不编写、不校验、不
> 强制执行它。** Lens 对外表述必须与本清单一致，不得把「未交付」写成「已支持」。
>
> 当前实现与后续任务边界以 `openspec/changes/keel-browser-port/tasks.md` 为准；集成方式见
> [`docs/LENS-BROWSER-INTEGRATION.md`](LENS-BROWSER-INTEGRATION.md)。

## 1. 认证限制（必须披露）

| 项目 | 结论 | 说明 |
| --- | --- | --- |
| CA 证书认证 | **不支持**（`unsupported`） | `authMethod=ca_certificate` 只做语法接受；adapter 返回类型化 `unsupported`，不启动任何部分流程。未来支持必须是独立 change。 |
| USB key 认证 | **不支持**（`unsupported`） | 同上；`authMethod=usb_key` 不会进入浏览器流程。 |
| 密码登录 | 支持，但由人在可见窗口完成 | `needs_human(reason=login)` + `resume`；Keel 不接收、不保存、不返回凭据。 |
| 2FA / captcha / consent | 人类动作 | 以 `needs_human` 的 `2fa`/`captcha`/`consent` 返回；CAPTCHA 求解不是 adapter 功能。 |
| Cookie / session / 凭据持久化 | Keel 不持久化 | 只留在 adapter 的宿主本地 profile store；结果、证据、审计、日志都不含 cookie/密码/auth header。 |

**bid pack 必须写明：CA 证书与 USB key 在本版本明确不支持。** 不得用「规划中」「部分支持」
等措辞暗示已交付；如需承诺，只能写成未来独立契约。

## 2. 自动化范围限制（必须披露）

| 项目 | 结论 | 说明 |
| --- | --- | --- |
| 离线工作队列 | **不在 Keel v1** | Keel 不对浏览器动作排队、不延迟重放、不在离线时缓存动作。Lens Core 必须基于 `unknown_outcome` journal、`retryAfterMs`、证据与 `lease_lost` 自行实现。 |
| 平台/选择器变更检测 | **不在 Keel v1** | Keel 不检测页面结构/平台漂移，也不自动修复选择器。由 Lens Core 基于证据与失败类型实现。 |
| 未知结果自动重试 | **禁止** | `unknown_outcome` 是自动化终态；有副作用命令不得自动重试。必须 `getState`、journal 或人工对账。 |
| 多 profile 并发租约 | **不支持** | 一个 `profileRef` 同时最多一个活跃租约；第二次 `open` 得到 `profile_busy` + `retryAfterMs`。 |
| 持久浏览器会话 | **不支持** | 租约不持久化、不跨 adapter 重启存活；重启后 `lease_lost`。 |
| 「一个账号一个 profile」 | **Lens 规则** | Keel 只保证单 profile 单租约；账号↔profile 数量由 Lens 领域层强制。 |
| 模型直接调用浏览器 | **不支持** | v1 没有模型侧 `browser` 工具；调用必须来自可信 sidecar（service secret + `keel.invocation` 信封）。 |

## 3. Adapter 可用性限制（必须披露）

| 项目 | 结论 | 说明 |
| --- | --- | --- |
| BU / Omni adapter | **未交付**（任务 5.1/5.2 open） | 依赖本仓库之外现有的 loopback Omni bridge；本次 change 只交付契约、wire、mock、journal/audit。生产在真实 adapter 绑定前 fail-closed（每个命令 `adapter_unavailable`）。 |
| Omni 名称暴露 | **契约不暴露** | Omni 命令名、profile id、错误字符串必须留在 adapter 内部；Lens 不得依赖它们。 |
| 生产默认 adapter | **fail-closed** | 没有真实 adapter 时不会产生 mock 成功；mock 仅在 `KEEL_BROWSER_PORT_MOCK` 开发/测试开关下绑定。 |
| Adapter 验收 | 必须通过同一 conformance 套件 | `internal/browserport/browserporttest` 只驱动公开契约；真实 adapter 绑定前必须通过。 |

**bid pack 不得声称 BU adapter 已可用。** 可写「BrowserPort 契约与 mock 已交付；真实 BU
adapter 为后续工作，当前生产 fail-closed」。

## 4. 证据、journal 与审计限制（必须披露）

| 项目 | 结论 | 说明 |
| --- | --- | --- |
| 证据字节持久化 | **不持久化** | 证据字节是 adapter 本地、租约范围；v1 没有 wire 读路由，租约结束后 ref 解析为 `not_found`。持久产物是有界内联证据 + SHA-256 哈希。 |
| Journal 读取 | **已接线（受限于身份绑定）** | caller：`GET /v1/browser-port/v1/journal/{journalId}`（同 loopback secret + `X-Keel-Invocation` 信封，只读校验不消耗 nonce，绑定不匹配一律 `not_found`）；operator：`GET /v1/admin/browser-port/journal/{journalId}`（admin 凭证 + tenant）。响应含标识符、不透明 `accountRef`/`profileRef` 与证据哈希。 |
| Journal 内容 | 仅 `unknown_outcome` | 只存身份、命令、结果、phase/attempted、租约、证据哈希与时间戳；没有页面正文、表单值、blob ref、cookie 或凭据列。 |
| Journal 保留期 | 默认 30 天，7–90 天可配 | 按 tenant + 时间 purge；对账更新同一行，不新增命令行。 |
| 审计 | 复用 `auth_events` | 每个命令/租约/journal 操作一行（含失败尝试）；审计写失败会扣住结果（`adapter_unavailable`），不会未审计就返回成功。 |
| `requestId` 幂等 | **未实现** | 当前只做审计/journal 关联；重复的有副作用请求仍是一条新命令。 |

## 5. 结果语义限制（必须披露）

- 结果类型是封闭集合：`ok`、`needs_human`、`timeout`、`cancelled`、`unknown_outcome`、
  `failed`。调用方必须处理全部类型，不能把非 `ok` 一律当普通失败。
- `timeout` 带 `phase`（`connect`/`dispatch`/`observe`/`human`/`download`）与 `attempted`；
  `attempted=true` 不得自动重试。
- `profile_busy`/`adapter_unavailable` 可能带 `retryAfterMs`；宿主租约注册表返回持有者剩余
  TTL，并夹在 1–30000 毫秒之间；其他错误没有重试提示。
- 只读命令（`read`、`snapshot`、`getState`、`screenshot`）可在 deadline 内重试；其他命令
  不保证幂等。

## 6. 可以写进 bid pack 的正面表述

以下表述有实现依据：

- 提供方无关的 BrowserPort v1 契约，封闭命令集与类型化结果，不绑定任何厂商命令名。
- loopback-only wire，可信 `keel.invocation` 信封 + 每进程随机 service secret，无匿名/
  session/bot-key 回退。
- 单 profile 租约、`profile_busy`/`lease_lost`、`needs_human` + `resume`。
- 有界证据（HTML ≤256 KiB、文本/snapshot ≤64 KiB）、SHA-256、脱敏、fail-closed redaction。
- `unknown_outcome` 持久 journal（PG/SQLite），30 天默认保留（7–90 可配），不自动重试。
- `auth_events` 三类审计行，含失败尝试；审计失败扣住结果。
- in-process mock 与可复用 conformance 套件；生产默认 fail-closed。
- CA/USB 明确 `unsupported`，CAPTCHA 由人完成，凭据不进入 Keel。

## 7. 不得写进 bid pack 的表述

- 「支持 CA 证书 / USB key」或「即将支持」——当前是显式非目标。
- 「Keel 提供离线队列 / 平台变更检测」——属于 Lens Core。
- 「BU adapter 已交付」——任务 5.1/5.2 仍 open，且依赖仓库外 loopback Omni bridge。
- 「证据可长期回放 / 可通过 HTTP 读取」——证据字节 adapter 本地、租约范围；journal 有
  caller/operator HTTP 读路由，但其中只有哈希与元数据，没有证据字节。
- 「自动重试有副作用命令」——`unknown_outcome` 是自动化终态。
- 「一个账号可以有多个并发 profile 租约」——同一 profile 同时最多一个活跃租约。
- 「requestId 保证幂等」——随租约幂等缓存未实现。

## 8. 归属

- 本清单由 Keel 维护，随 `keel-browser-port` change 更新。
- bid pack 的编写、审批与对外承诺由 Lens 拥有；Keel 不校验 bid pack 文本。
- 任何与本清单冲突的 bid pack 表述，以本清单与 `openspec/changes/keel-browser-port/`
  的 spec/design 为准。
