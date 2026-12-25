# Tasks: keel-plugin-network-bridge

> 本 change 只做 Keel 平台侧（清单 + 端口分配 + `/plugin/` 转发 + 插件 helper 契约 + 测试）。
> 产品侧改造（omni-v2 删除 bu-omni2 vhost/public-addresses、BU 消费、BFF 透传）在
> `jixoai/fde2e-omni-v2` 的同名集成 change 里；`fde2e-bu-v1` 的链接形状放宽是阻塞式后续。

## 1. 清单声明（internal/pluginpkg）

- [x] 1.1 `Provides` 增 `network_bridge`（`prefixes` / `methods` / `auth` / `websocket` /
      `max_body_bytes`）；`NetworkBridgeDecl` 类型 + `Empty()`。
- [x] 1.2 字段级校验：prefixes 1..8 条、必须以 `/` 开头且非 `/`、无 `..`、无 query/hash、
      长度 ≤128、重复拒绝；methods 来自闭集 `GET/POST/PUT/PATCH/DELETE/OPTIONS/HEAD`；
      `auth` 必须在 `{token}`；`max_body_bytes` ∈ [1KiB, 4MiB]；未声明的 `websocket` 不允许
      （显式 bool 默认 false）。错误字段名 `provides.network_bridge.*`。
- [x] 1.3 单测：合法清单通过；每类非法值给出期望字段；`network_bridge` 与 `kind` 无关但与
      sidecar 后端绑定（in-process 声明 → `entry` 不允许 command 时仍能解析，装配层不分配端口）。
- [x] 1.4 文档 `docs/PLUGIN-EXTENSIBILITY.md`：字段表 + 「插件只能绑回环」红线。
      Evidence: §2 network_bridge block, §2.3 网络桥 (env table, helper, boundary, switch).

## 2. 平台能力（internal/netbridge）

- [x] 2.1 `Registry`：`Allocate(id, decl, publicBase)` → `{Port, RunID, Seq}`；`Release(id, seq)`；
      `Lookup(id)`；`Len()`。端口从 `net.Listen("tcp","127.0.0.1:0")` 取空闲后关闭（D1-B）。
      并发安全；同 id 二次 Allocate 先释放旧登记。
- [x] 2.2 `Resolve(publicBase, pluginID, port, path)`：路径规范化（去前导 `/`、拒绝 `..`），
      无 publicBase 时回 `http://127.0.0.1:<port>/<path>`，否则 `<publicBase>/plugin/<id>/<path>`。
- [x] 2.3 `Wrap(decl, port)` → `http.Handler`：段感知前缀匹配、方法判定（`GET`⊃`HEAD`、
      `OPTIONS` 恒放行）、`MaxBytesReader`、每插件令牌桶（`golang.org/x/time/rate`，既有依赖）
      + 信号量并发上限、`httputil.ReverseProxy`（`Rewrite` 剥身份头/回环 Host/`X-Forwarded-*`，
      `ModifyResponse` 删 `Set-Cookie` + `nosniff`，`ErrorHandler` 502）。
- [x] 2.4 错误响应形状 `{"code","error","gateway":"keel-plugin-network-bridge"}`；
      405 带 `Allow`；429 带 `Retry-After`。
- [x] 2.5 单测（`internal/netbridge`）："go test ./internal/netbridge" 14 pass（体上限用例锁 413）。前缀段边界（`/linkx` 不匹配 `/link`）、`..` 穿越拒绝、
      方法 405、体上限 413、令牌桶 429、并发上限 503、上游 502、头净化（`Set-Cookie` 被删、
      `Authorization: Bearer <token>` 透传、`keel_bot_*` 被删、`X-Tenant-ID` 被删）、
      `Host` 改写为回环、`X-Forwarded-Host` 保留原始。**WS 升级**：真 `coder/websocket`
      客户端经 Keel handler 与回环上游 echo 服务握手 + 收发一帧。

## 3. 装配与注入（internal/harnessext + cmd/keel）

- [x] 3.1 `ManagerOptions` / `SidecarOptions` 增 `NetworkBridge`（接口：`Allocate/Release/PublicBase`），
      仅当清单声明 `network_bridge` 时在 spawn 前分配、在 `Stop`/`Effect` 里按 seq 释放。
- [x] 3.2 注入环境变量（宿主生成，只给清单点名的名字）：`KEEL_NETWORK_BRIDGE_PORT`、
      `_LOOPBACK`、`_PUBLIC`、`_RUN_ID`；`plugin.yaml` 的 `entry.env` 未点名则不注入。
- [x] 3.3 `cmd/keel/serve.go`：构造 `netbridge.Registry`（开关 `KEEL_PLUGIN_NETWORK_BRIDGE=off`
      关闭）；`dispatch` 增 `strings.HasPrefix(path, "/plugin/")` 分支（**在** `/plugins/` 之前，
      两者命名空间不同不冲突）；`auth.go` 把 `/plugin/` 当 capability 面放行（与 `/plugins/`
      的会话要求**不同**，需显式注释原因：capability URL；同时剥离身份头）。
- [x] 3.4 生命周期单测（`harnessext` 侧，用假 registry）：启用声明插件 → registry 有登记；
      禁用 → 无登记；重复 enable 后旧 Stop 不删新登记（seq 归属）；未声明插件 → 无端口、`/plugin/` 404。
      Evidence: `internal/harnessext/plugin_network_bridge_test.go` — allocate before spawn, release
      exact seq on Stop, refusal without a platform, declared-name-only injection.
- [x] 3.5 集成测（`cmd/keel` + `internal/netbridge`，httptest）：真回环上游（HTTP echo + WS echo）
      → 经 `/plugin/<id>/link/x` 200；未声明前缀 404；未登记/开关关闭 404；WS 101 收发一帧。
      Evidence: `netbridge_test.go` TestRegistryHandlerForwardsWithCleanHeaders /
      TestWebSocketUpgradeIsBridged; `cmd/keel/plugin_network_bridge_test.go` 三个用例。

## 4. 插件侧 helper（仓内示例 + 契约）

- [x] 4.1 `docs/PLUGIN-DEVELOPMENT.md`（或 EXTENSIBILITY 增节）：helper 参考实现（Node/Go），
      读四个环境变量、`resolve({path})`，与 `netbridge.Resolve` 同算法。
- [x] 4.2 单测：helper 在无 public 时回 loopback、有 public 时回 `/plugin/<id>/<path>`、
      路径带前导 `/` 与不带结果一致。

## 5. 门禁

- [x] 5.1 `go build ./...`、`go vet ./...`
- [x] 5.2 `go test ./internal/pluginpkg ./internal/netbridge ./internal/harnessext ./cmd/keel`（相关包），
      另有真机端到端：`keel serve`(sqlite)+真 BU sidecar 安装/启用 → `/plugin/<id>/…` 转发、WS 101、
      disable 即 404（证据见 omni-v2 change 的 7.6）。
- [x] 5.3 `openspec validate keel-plugin-network-bridge --strict`
- [x] 5.4 安全评审复核（路径穿越/头注入/凭据泄漏/SSRF 回环限制/升级隧道/1xx 绕过）。
      Evidence: 三轮评审的 P0/P1/P2 全部修复并留回归；本轮（1xx + 多值 Connection）见 6.1/6.2。

## 6. 安全复审修复（2026-12-05，PR #37）

- [x] 6.1 `internal/netbridge`：非终结 1xx（`100`/`103`）头块净化。stdlib `ReverseProxy` 自带的
      `Got1xxResponse` 在 `ModifyResponse` **之前**就把 1xx 头块写给客户端，插件可借
      `103` 携带 `Set-Cookie`/`Clear-Site-Data` 绕过最终响应净化。修法：`upstreamTransport`
      包一层 `interimSanitizingTransport`，在 `RoundTrip` 里挂 `Got1xxResponse`（trace 组合把新
      handler 排在最前），对非 101 的 1xx 就地套用与 `ModifyResponse` 相同的删除集（合法 `Link`
      提示保留）；101 仍走 `ModifyResponse`。回归：`TestInterimResponsesAreSanitizedToo`
      （100 与 103 两子例，断言客户端在线上收不到禁用头、`Link` 仍在）。
- [x] 6.2 `internal/netbridge`：升级判定按**所有** `Connection` 值取并集
      （`headerValuesContainToken`），与 stdlib `HeaderValuesContainsToken` 同口径。此前
      `Header.Get` 只看首值，`keep-alive` + `Upgrade` 两值可让门读成普通请求而 stdlib 仍桥接
      101（未声明 websocket 的插件因此可被建隧道）。回归：
      `TestDuplicateConnectionValuesCannotHideAnUpgrade`（未声明 → 403）、
      `TestDuplicateConnectionValuesStillCountAsAnUpgrade`（已声明 → 占用升级子闸，503）。
- [x] 6.3 自审补漏（同一类：stdout 之外还有哪些头绕过 `ModifyResponse`）：**trailer**。
      stdlib 在正文之后才把 `res.Trailer` 拷给客户端，`ModifyResponse` 时 trailer **值**尚未填充
      （EOF 才填），故值清扫放在响应体包装层（`trailerSanitizingBody`，EOF 前调用），名字与
      `Trailer` 宣告在 `ModifyResponse` 就删；101 不包装（其 body 即升级连接，stdlib 断言
      `io.ReadWriteCloser`，包装会破坏桥接）。回归：`TestTrailerSmugglingIsSanitized`
      （Set-Cookie/Clear-Site-Data trailer 被删、合法 trailer 保留、宣告不点名被拒头）、
      `TestStreamingSurvivesTheTrailerWrapper`（包装层不得缓冲 SSE）。
