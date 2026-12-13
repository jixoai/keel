# plugin-network-bridge Specification

## Purpose
Keel 作为平台直接提供的 HTTP/WebSocket IO 能力：插件只绑定回环端口，由 Keel 在部署自己的
公网 origin 下以 `/plugin/<plugin-id>/<path>` 统一转发，并把同一结果以环境变量交给插件，
使插件无需、也无法自建公网域名或证书。

## Requirements

### Requirement: 插件只绑回环，公网面归平台

插件 MUST 只监听回环地址（`127.0.0.1` / `::1` / `localhost`）。清单 MUST NOT 声明公网域名、
证书或公网监听地址；为插件创建 per-plugin 公网 vhost 或公网端口 MUST NOT 被视为平台能力。
平台 MUST 在部署自己的公网 origin 上以 `/plugin/<plugin-id>/<path>` 暴露插件声明的路径。

#### Scenario: 插件试图声明公网监听
- **WHEN** `plugin.yaml` 出现公网域名、`listen` 地址或证书字段
- **THEN** 清单校验失败并给出字段错误；插件不获得任何公网面

#### Scenario: 公网入口只有一个 origin
- **WHEN** 两个插件都声明了 `network_bridge`
- **THEN** 两者的公网入口都形如 `<deploy base>/plugin/<id>/<path>`，不产生第二个域名或证书

### Requirement: 清单声明是唯一的能力面

`provides.network_bridge` MUST 声明 `prefixes`（1..8 条，以 `/` 开头且非 `/`，无 `..`、无
query/hash，≤128 字节，互不重复）、`methods`（闭集 `GET|POST|PUT|PATCH|DELETE|OPTIONS|HEAD`）、
`auth`（v1 只有 `token`）、`websocket`（布尔）与可选 `max_body_bytes`（1KiB..4MiB）。
未声明 `network_bridge` 的插件 MUST NOT 获得端口或 `/plugin/<id>/` 转发。

#### Scenario: 未声明
- **WHEN** 访问 `/plugin/<id>/link/x` 而该插件清单没有 `network_bridge`
- **THEN** 平台回答 404 `E_NO_BRIDGE`，不尝试任何上游连接

#### Scenario: 非法前缀
- **WHEN** 清单声明 `prefixes: ["../etc"]` 或 `prefixes: ["/"]`
- **THEN** 安装校验失败并给出 `provides.network_bridge.prefixes[n]` 字段错误

### Requirement: 平台分配回环端口并注入宿主生成的环境

对声明了 `network_bridge` 的 sidecar，Keel MUST 在进程 spawn 之前分配一个回环端口，并在清单
`entry.env` 点名时注入 `KEEL_NETWORK_BRIDGE_PORT`、`KEEL_NETWORK_BRIDGE_LOOPBACK`、
`KEEL_NETWORK_BRIDGE_PUBLIC`、`KEEL_NETWORK_BRIDGE_RUN_ID`。值 MUST 只来自宿主；清单
MUST NOT 提供这些变量的值。登记 MUST 带自增序号，释放按序号归属，重复 enable 不得删掉
新实例的登记。

#### Scenario: 端口注入
- **WHEN** 一个声明了 `network_bridge` 且 `entry.env` 点名四个变量的 sidecar 启动
- **THEN** 它收到整数端口、回环基址、`<public>/plugin/<id>` 与本次 run id

#### Scenario: 重新启用
- **WHEN** 插件 disable 后再次 enable
- **THEN** 旧实例的停止流程不会移除新实例的端口登记，`/plugin/<id>/…` 继续可达

### Requirement: 转发只覆盖声明面

`/plugin/<plugin-id>/<path>` MUST 只在以下条件同时满足时转发：插件已登记且 enabled、路径命中
声明前缀（段感知匹配）、方法已声明（`GET` 自动含 `HEAD`，`OPTIONS` 恒放行）。拒绝文案 MUST
对「插件不存在/未启用」与「路径在前缀之外」保持一致，不得成为探测插件存在性的 oracle。

#### Scenario: 未声明路径
- **WHEN** 请求 `/plugin/<id>/admin/secret` 而清单只声明了 `/link`
- **THEN** 平台回答 404，不对上游发起请求

### Requirement: 剥离身份与凭据

平台 MUST 剥离 `Cookie`、`X-Tenant-ID`、`X-Bot-ID`、`X-Account-ID`、`X-API-Key`、形如 Keel
凭据的 `Authorization`（`keel_bot_`/`keel_svc_`/`keel_tenant_`/`keel_admin_`/`keel_setup_`）以及
部署自身的凭据值（`KEEL_ADMIN_KEY`/`KEEL_BOOTSTRAP_TOKEN`）。插件自己的
`Bearer <capability token>` MUST 原样转发。

#### Scenario: 平台凭据不外泄
- **WHEN** 客户端带 `Authorization: Bearer keel_bot_…` 访问 `/plugin/<id>/…`
- **THEN** 该头不出现在上游请求里，请求仍按插件自己的 token 语义被处理

#### Scenario: 部署凭据不外泄
- **WHEN** 客户端把 `KEEL_ADMIN_KEY`（或 `KEEL_BOOTSTRAP_TOKEN`）的值作为 Bearer 访问 `/plugin/<id>/…`
- **THEN** 该值不出现在上游请求里（它没有可识别前缀，靠部署值比对剥离）

#### Scenario: 拒绝文案不可区分
- **WHEN** 分别请求「不存在插件」与「存在插件但路径未声明」
- **THEN** 两者的状态码与 `error` 文案一致（仅 `gateway` 标记相同）

#### Scenario: 路径穿越
- **WHEN** 请求 `/plugin/<id>/link/../../etc/passwd`
- **THEN** 平台拒绝（400/404），上游收不到该请求

### Requirement: 升级请求是一等受限请求

Upgrade MUST 只允许 `GET` 且 MUST 只允许清单声明 `websocket` 时的 `websocket` token；任何其它
Upgrade token（`h2c` 等）与任何非 GET 的升级请求 MUST 被拒绝（403）。升级请求 MUST 与普通请求
一样计入令牌桶、请求体上限与并发上限，并额外占用一个更小的升级子闸，使已建立的连接不能占满
普通请求的并发预算。

#### Scenario: 升级头不绕过体上限
- **WHEN** 对一个声明了 websocket 的插件发 `POST` 且带 `Upgrade: websocket`/`Connection: upgrade`
- **THEN** 平台回答 403，请求不进入上游

#### Scenario: 非 websocket token
- **WHEN** 请求带 `Upgrade: h2c`
- **THEN** 平台回答 403，不建立任何隧道

#### Scenario: 升级子闸满
- **WHEN** 打开的升级已达子闸上限而普通请求仍在预算内
- **THEN** 升级得到 503 `E_BUSY`，普通请求正常转发

### Requirement: 浏览器不能借平台 origin 写状态

平台 MUST NOT 让 `/plugin/` 响应写入平台 origin 的 cookie，也 MUST NOT 覆盖插件自己给出的
`Access-Control-*` 头（CORS 由插件按自己的来源白名单回显）。

#### Scenario: 插件试图注册整 origin 的 Service Worker
- **WHEN** 上游响应含 `Service-Worker-Allowed: /`、`Clear-Site-Data` 或 CSP 系列头
- **THEN** 客户端收到的响应不含这些头（`nosniff` 保留）

#### Scenario: 插件试图种 cookie
- **WHEN** 上游响应含 `Set-Cookie`
- **THEN** 客户端收到的响应不含该头

#### Scenario: 插件把禁用头放进非终结 1xx
- **WHEN** 上游的 `100 Continue` 或 `103 Early Hints` 头块含 `Set-Cookie`、`Clear-Site-Data`、
  `Service-Worker-Allowed` 或 CSP 系列头
- **THEN** 客户端在该 1xx 块里也收不到它们（合法 `Link` 预加载提示照常透传），
  因为浏览器会立即应用 1xx 的头块，而 `103` 先于终结响应到达

#### Scenario: 同一头出现两次
- **WHEN** 请求带 `Connection: keep-alive` 与 `Connection: Upgrade` 两值
- **THEN** 升级判定按所有值的并集进行（与 stdlib 的 `HeaderValuesContainsToken` 同口径）：
  未声明 websocket 仍是 403，已声明则照常占用升级子闸

#### Scenario: 插件把禁用头放进 trailer
- **WHEN** 上游把 `Set-Cookie` / `Clear-Site-Data` 等作为 trailer（正文之后）发送
- **THEN** 客户端在 trailer 里也收不到它们，`Trailer` 宣告也不再点名这些头；合法 trailer 保留

### Requirement: 有界资源与可观测失败

转发 MUST 有请求体上限（清单可收紧）、每插件令牌桶限流、每插件并发上限；超限分别回答 413、
429（带 `Retry-After`）与 503。平台自身的拒绝 MUST 用
`{"code","error","gateway":"keel-plugin-network-bridge"}` 形状，以区别于插件自己的 404；
上游 dial/协议失败 MUST 回答 502 `E_BRIDGE_UPSTREAM`，不得回传内部端口或堆栈。

#### Scenario: 超限
- **WHEN** 一个插件在 1 秒内被请求 100 次而限流是 10 rps
- **THEN** 超出预算的请求得到 429（或 503），上游不被压垮

#### Scenario: 上游未监听
- **WHEN** 插件登记了端口但进程尚未 bind
- **THEN** 平台回答 502 `E_BRIDGE_UPSTREAM`，响应体不含内部地址

#### Scenario: 请求体超限
- **WHEN** 请求体超过清单声明的 `max_body_bytes`
- **THEN** 平台回答 413 `E_BODY_TOO_LARGE`（不是 502）

### Requirement: 部署开关与释放语义

平台 MUST 支持部署级关闭（`KEEL_PLUGIN_NETWORK_BRIDGE=off`）：关闭时 `/plugin/` 一律 404 且
不分配端口。插件被禁用、卸载或进程停止时登记 MUST 立即移除，`/plugin/<id>/…` 随之 404；
登记 MUST NOT 持久化（进程重启后由装配重新分配）。

#### Scenario: 关闭开关
- **WHEN** 部署设置 `KEEL_PLUGIN_NETWORK_BRIDGE=off`
- **THEN** 启动日志记录 bridge 未启用，任何 `/plugin/` 请求 404，sidecar 不收到端口变量

#### Scenario: 禁用即摘除公网面
- **WHEN** 操作者禁用某插件
- **THEN** 该插件的 `/plugin/<id>/…` 立即 404，无悬挂公网入口
