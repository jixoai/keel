# keel.browser-use

官方 FDE2E **Browser Use（BU）** 插件（`kind: sidecar`, `layer: provider`）。
一个聚合工具 `browser`，把模型动作转成 FDE2E Omni 的文档化命令面；不新增
第二套执行器协议，不接收执行器入站连接。

## 模型看到什么

| 本地工具名 | 发布名 | action 闭集 |
|---|---|---|
| `browser` | `keel_browser-use_browser` | `bind` / `status` / `targets` / `run` / `stop` / `resume` |

发布名规则见 `internal/pluginpkg/manifest.go`：`<plugin id>.<local>` 后把所有
非 `[A-Za-z0-9_-]` 归一为 `_`，所以 `keel.browser-use` + `browser` →
`keel_browser-use_browser`。

### action 语义

| action | 输入 | 行为 |
|---|---|---|
| `bind` | 无 | `GET /api/bridge/status`，返回绑定 profile 与执行器真相；不创建绑定 |
| `status` | 无 | 同 `bind`（只读） |
| `targets` | 无 | 经 `/api/cmd` 发 `windowList`，返回窗口列表 |
| `run` | `{command, targetTabId?, taskCardId?, stepId?}` | 白名单校验后原样转发 `/api/cmd`；`targetTabId` 的 schema 是非负整数；sidecar 也接受十进制字符串（桥调用）；Omni 负责归属/审批 |
| `stop` | `{reason, windowIds?, note?, taskId?}` | `POST /api/freeze`；无 session key 时必须给 `windowIds`；`taskId` 是 Omni 任务归属 |
| `resume` | `{windowIds?}` | `POST /api/unfreeze`；目标规则同 `stop` |

`run` 的浏览器命令白名单（24 条，云端可执行面）：

```
open read snapshot click fill paste insertText press scroll upload waitFor
screenshot getState batch windowList windowCreate windowClose
readNotifications waitNotifications getNotifications
handleDialog watchDom unwatchDom listWatches
```

7 条 BU 保留命令（`windowFocus`、`windowBounds`、`windowUpdateMeta`、
`mailboxSend/Poll/Clear/MarkRead`）与全部 CU 命令在本地即拒绝
（`E_INVALID_COMMAND`），不会打到 Omni。

## 配置（宿主环境）

```bash
# 必填
KEEL_FDE2E_PROFILE_ID=omp-xxxxxxxx
KEEL_FDE2E_INTERNAL_TOKEN=<secret>          # 只放 .env.team/.env.personal 或部署 secret
# 常用
KEEL_FDE2E_OMNI_URL=http://127.0.0.1:8788   # 只允许 loopback（Keel 与 Omni 同机）
KEEL_FDE2E_SESSION_KEY=<secret>              # 机密；stop/resume 的缺省冻结目标
KEEL_FDE2E_BOUND_PROFILE_ID=                # 缺省=profile id；不一致会被本地拒绝
KEEL_FDE2E_TIMEOUT_MS=30000                 # 最大 305000；宿主 tools/call 预算 320s
```

`entry.env` 只声明**变量名**；值由宿主提供。内部 token 与会话 key 永远不会从
工具参数读取，也不会出现在工具结果、日志或错误消息中。

host 只允许 **IPv4 loopback**（`127.0.0.1` / `localhost`；字面量 `::1`/`[::1]` 不接受）。其它 host → `E_POLICY`，
且不会发送 token。原因是 Omni 的内部令牌认证只在回环来源生效、反向代理会
剥离 `x-omni-internal`；**Keel 与 Omni 必须共享回环**。远程部署需要真正的
service-auth 模式（本插件尚未实现）。

## 权限

| 层 | 要求 |
|---|---|
| 租户权限键 | `browser.use`（高风险，tenant/all）+ `plugin.invoke` |
| 插件安装 | durable 审批（既有 `plugin.lifecycle.install` 链） |
| 插件声明 | `permissions.net: [127.0.0.1, localhost]`、`permissions.secrets: [KEEL_FDE2E_INTERNAL_TOKEN, KEEL_FDE2E_SESSION_KEY]` |

`browser.use` 为独立键：撤销设备控制不需要卸载插件，也不会影响其他插件工具。
`bot-operator` 预设持有该键；自定义权限组必须显式授予。

## 错误语义

| code | 含义 |
|---|---|
| `E_NOT_CONFIGURED` | 缺 profile/token，或 bound profile 不一致；带 `missing[]`，零网络请求 |
| `E_POLICY` | Omni host 不在 allowlist；token 不发送 |
| `E_INVALID_ARGUMENT` | 参数形状错误、`targetTabId` 不是非负整数，或 `stop`/`resume` 无冻结目标 |
| `E_INVALID_COMMAND` | 命令不在浏览器白名单（含 CU 命令与 BU 保留命令）；零网络请求 |
| `E_OFFLINE` | Omni 不可达；只读动作可重试，`run`/`stop`/`resume` 等已发出写动作不可重试（结果未知） |
| `E_TIMEOUT` | 等待回执超时；结果未知，不自动重试 |
| `E_CANCELLED` | 宿主取消 |
| `E_PROTOCOL` | Omni 返回非 JSON/不识别包络、重定向被拒绝，或上游错误码不在 BU/CUA 码表 |
| `E_RUNTIME_UNSUPPORTED` | Node < 20；sidecar 的 typed preflight，零网络 |
| 上游码 | `E_BOUND_MISMATCH` / `E_OWNERSHIP_DENIED` / `E_APPROVE_REQUIRED` … 原样返回 |

所有失败都是 `ok:false` + `isError:true`；不会把上游失败包装成空成功。

## 输出边界

- 图片/base64 字段 > 4 KiB → `{elided:true, bytes:N}`（截图 URL 保留）；
- 单字符串 > 32 KiB → 截断并标记；
- 整体 JSON > 256 KiB → 顶层 `truncated:true` + `byteLength` + 预览；
- Omni 响应体 > 8 MiB → `E_PROTOCOL`（拒绝解析，避免无界内存）。

## 手工验证（不装宿主也能跑）

```bash
cd plugins/keel.browser-use

# 1) 协议面：tools/list 必须回一个 browser 工具
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-11-07"}}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
  | node sidecar.mjs

# 2) 未配置时 fail closed（零网络）
printf '%s\n' \
  '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"browser","arguments":{"action":"bind"}}}' \
  | env -u KEEL_FDE2E_PROFILE_ID -u KEEL_FDE2E_INTERNAL_TOKEN node sidecar.mjs
# 预期：result.structuredContent.code = "E_NOT_CONFIGURED"，isError=true
```

## 运维 Runbook

1. **装包**：把本目录作为本地/受管插件包安装并启用；确认
   `GET /v1/plugins` 的 `tools` 含 `keel_browser-use_browser`。
2. **绑执行器**：在 Omni 侧生成绑定链接，由 FDE2E BU 插件兑换并连接。绑定是
   执行器动作，不是 Keel 工具动作；本插件只验证绑定结果。
3. **配宿主环境**：设置 `KEEL_FDE2E_PROFILE_ID` 与
   `KEEL_FDE2E_INTERNAL_TOKEN`（写入部署 secret / `.env.team`，不入库），按需
   设置 `KEEL_FDE2E_SESSION_KEY`。重启 Keel 使 sidecar 环境生效。
4. **授权**：给执行会话的 Bot/Harness 授予 `browser.use`（`bot-operator` 预设
   已含）。缺键时工具调用在授权层被拒，sidecar 不会收到调用。
5. **验活**：模型调用 `{"action":"bind"}`；`executor.online=true` 且
   `executor.kind` 为 `bu`（或省略）表示链路可用。`responsive=false` 表示在线
   但命令泵不回执，先不要发 `run`。
6. **冻结**：命中合规红线时调用
   `{"action":"stop","reason":"…","windowIds":["…"]}`；没有 session key 时必须
   给 `windowIds`。返回 `freeze` 与 `snapshot`；截图若带 base64 会被省略，使用
   `snapshot.screenshot.url` 取图。确认后 `resume` 同一目标。
7. **轮换 token**：在 Omni 更新内部令牌 → 更新 Keel 部署 secret → 重启 Keel。
   旧 token 不写入日志；轮换期间 `bind` 返回 401/403 上游码，不会自动重试。

## 已知边界 / 后续

- `bind` 不创建绑定；绑定链接兑换在 BU 执行器侧。
- 不代理执行器 WSS、不做执行器注册表、不做 MUX 多 principal。
- `run` 只做命令名白名单；参数 schema 单源在 Omni/执行器（跨仓契约要求，不在
  Keel 复制第二份）。
- UI 卡片、插件命令、`download`/`film_inject` 等扩展面后续 change。
