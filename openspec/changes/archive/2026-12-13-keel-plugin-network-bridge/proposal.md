# Proposal: keel-plugin-network-bridge

> 立项：2026-12-05（Owner 在 `jixoai/fde2e#48` 的架构裁决）。
> 「把 Keel 当做一个操作系统/平台：文件、网络等 IO 能力都由 Keel 直接提供，插件使用接口享用。」

## Why

现状的链路把「公网出口」做成了插件自己的事：FDE2E Omni v2 给 BU sidecar 单独开了一个
`bu-omni2.fde2e.com` vhost，再由一份插件/产品侧配置文件把公网域名注入 sidecar，让它把
`http://127.0.0.1:<port>/link/<token>` 改写成 `https://bu-omni2.fde2e.com/link/<token>`。

Owner 判定这是架构错误：**插件没有权限自己创造一个公网面**。插件应只监听回环端口并产出
回环链接；公网入口、TLS、Host/Origin 校验、升级（WebSocket/WebRTC）与限流是平台（Keel）
的 IO 能力，插件通过接口享用。否则每个插件都要自建域名、证书与网关，安全边界和可观测性
都会被复制 N 份。

## What Changes

- **清单声明**：`plugin.yaml` 新增可选块 `provides.network_bridge`，声明该插件要对外提供的
  路径前缀（`prefix`）、方法集合、授权模式（v1 只有 `token`：插件自己的 capability token
  是唯一授权）与是否允许 WebSocket 升级，以及可选 `max_body_bytes`（只能收紧）。
- **端口由平台分配**：`kind: sidecar` 且声明了 `network_bridge` 的插件，在装配时由 Keel
  从回环随机端口分配一个端口，作为宿主注入变量交给子进程（`KEEL_PLUGIN_NETWORK_BRIDGE_PORT`、
  回环基址、公网基址、run id）。**插件仍只能绑回环**；清单不能声明公网监听，也不能声明自己的
  公网域名。
- **统一转发**：产品边缘新增 `/plugin/<plugin-id>/<path>`，把请求反代到已注册 sidecar 的回环
  端口；不做 per-plugin vhost、不新签证书，公网面只有部署自己的 `KEEL_PUBLIC_BASE_URL` 一个
  origin。
- **插件上下文等价物**：宿主为插件提供 `resolve(path) = <public base>/plugin/<id>/<path>` 的
  同源结果（环境变量 + `internal/netbridge` 的同一算法），Node 侧 helper 读环境变量实现
  `networkBridge({port}).resolve({path})`；运行时 RPC resolve 与 WebRTC/媒体转发列为后续
  increment（本 change 只定边界，不实现）。
- **边界硬化**：路径 allowlist（段感知最长前缀）、方法白名单、请求体上限、每插件限流与并发
  上限、响应头净化（去 `Set-Cookie`、加 `nosniff`/CSP）、剥离 Keel 身份与凭据头、回环目标
  校验、部署级开关（`KEEL_PLUGIN_NETWORK_BRIDGE=off`）。
- **旧形态退场**：per-plugin 公网域名/vhost、插件侧「公网地址配置」不再是平台内受支持的形态；
  消费方（BU 链接）改为直接读平台注入的公网基址。产品仓的旧实现在各自 change 里删除，本仓
  不做兼容垫片（Alpha 零兼容）。

## Capabilities

### New Capabilities

- `plugin-network-bridge`：清单声明、平台端口分配与注入、`/plugin/<id>/<path>` 转发语义、
  授权与边界、WebSocket 升级、部署开关与可观测性。

### Modified Capabilities

None。既有插件协议（stdio line-JSON-RPC）、`/plugins/<id>/` 资源托管、`/v1/plugins/*`
生命周期面都不变；新能力是并列的一套 IO 面。

## Impact

- `internal/pluginpkg`：`Provides.NetworkBridge` 与字段级校验（未知字段仍拒绝）。
- 新增 `internal/netbridge`：端口分配、注册表（插件 id → 回环端口 + 声明 + run id）、
  allowlist 匹配、反代 Handler（HTTP + WS 升级、限流、并发上限、头净化）。
- `internal/harnessext`：sidecar 装配时分配端口、发布/撤销注册、注入四个环境变量。
- `cmd/keel`：产品边缘挂载 `/plugin/`（在静态站之前），auth 中间件把该命名空间当 capability
  面放行但剥离客户端身份头；启动日志记录 bridge 是否启用。
- 文档：`docs/PLUGIN-EXTENSIBILITY.md` 增补字段与插件侧 helper 契约。
- 不做：per-plugin 证书、插件自建域名、WebRTC/媒体转发、运行时 RPC resolve、跨租户共享
  端口（`keel serve` 单租户，与 `/plugins/` 同口径）。
