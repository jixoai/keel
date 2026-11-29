# keel.computer-use

官方 FDE2E **Computer Use（CU / CUA）** 插件（`kind: sidecar`, `layer: provider`）。
一个聚合工具 `computer`，把模型动作转成 FDE2E Omni 的文档化命令面，并在受控机
本地提供 `stopctl` 急停。不新增第二套执行器协议，不接收执行器入站连接。

## 模型看到什么

| 本地工具名 | 发布名 | action 闭集 |
|---|---|---|
| `computer` | `keel_computer-use_computer` | `bind` / `status` / `targets` / `run` / `stop` |

### action 语义

| action | 输入 | 行为 |
|---|---|---|
| `bind` | 无 | `GET /api/bridge/status`，返回绑定 profile、执行器真相与 stopctl 是否配置；不创建绑定 |
| `status` | 无 | 同 `bind`；若配置了 stopctl，再跑 `stopctl status` 并附 `stopState` |
| `targets` | 无 | 经 `/api/cmd` 发 `meta.capabilities`，并读 `GET /api/cu/scope?profileId=`；scope 失败只记 `scopeError`，不掩盖能力矩阵 |
| `run` | `{command, taskCardId?, stepId?}` | 白名单校验后原样转发 `/api/cmd`；Omni 负责归属/审批 |
| `stop` | `{reason?}` | 本地执行 `stopctl stop --reason=<reason> --wait=0`；无包装器则 `E_NOT_CONFIGURED`；先解析回执：exit 1 但带 `STOPPED_UNCONFIRMED` 回执 → `E_STOP_UNCONFIRMED`（带 residuals），无有效回执的非零退出 → `E_STOP_FAILED`；绝不装作 `ok:true` |

CU 命令白名单（19 条封闭集）：

```
observe.capture observe.ax_read observe.ax_poll observe.ax_query
observe.diff_start observe.diff_stop
act.ax.click act.ax.set_text act.ax.perform
act.vision.click act.vision.type act.vision.key act.vision.drag act.vision.scroll
fde2e.request_control fde2e.release_control
meta.wait meta.capabilities batch_run
```

`intent_run`（第 20 条，决策内核）故意不在本 change 的面内；浏览器命令在本地
即拒绝（`E_INVALID_COMMAND`）。

## 配置（宿主环境）

```bash
# 必填
KEEL_FDE2E_PROFILE_ID=omp-xxxxxxxx
KEEL_FDE2E_INTERNAL_TOKEN=<secret>          # 只放 .env.team/.env.personal 或部署 secret
# stop（急停）必填
KEEL_FDE2E_CU_STOPCTL=/usr/local/bin/fde2e-cu-stopctl
# 常用
KEEL_FDE2E_OMNI_URL=http://127.0.0.1:8788   # 只允许 loopback（Keel 与 Omni 同机）
KEEL_FDE2E_SESSION_KEY=<secret>              # 机密；x-omni-session
KEEL_FDE2E_TIMEOUT_MS=30000                 # 最大 305000；宿主 tools/call 预算 320s
KEEL_FDE2E_CU_STOP_TIMEOUT_MS=35000
```

host 只允许 **IPv4 loopback**（`127.0.0.1` / `localhost`；字面量 `::1`/`[::1]` 不接受），否则 `E_POLICY` 且不发送
token；**Keel 与 Omni 必须共享回环**（Omni 内部认证只在 loopback 生效，反代
会剥离 `x-omni-internal`）。token 与会话 key 不进入工具参数、结果或日志。

### stopctl 包装器契约

`KEEL_FDE2E_CU_STOPCTL` 必须是**绝对路径**、可直接执行（`spawn` 无 shell）。
插件只会用固定参数调用：

```text
<wrapper> stop --reason=<≤300 chars> --wait=0
<wrapper> status
```

包装器负责进入与 CUA 相同的 Python 环境/用户，并把标准输出写成 JSON。最小
示例（POSIX）：

```sh
#!/bin/sh
# /usr/local/bin/fde2e-cu-stopctl
exec /Users/operator/fde2e-cu-v0/.venv/bin/python \
  -m fde2e_cu.safety.stopctl "$@"
```

Windows 上包装器必须是可直接执行的 `.exe`；`.cmd`/`.bat` 需要 shell，而插件
刻意不使用 shell，因此不支持。

`stop` 的最终回执必须含字符串 `result`（`STOPPED_CONFIRMED` 或
`STOPPED_UNCONFIRMED`）；`status` 的最终对象建议含 `stopped`/`epoch`/
`residuals`。插件解析整个 stdout 中的顶层 JSON 对象（允许停机的多行 JSON +
前置 step 行），退出码非 0 → `E_STOP_FAILED`，超时 → `E_TIMEOUT`。

**部署边界**：急停是本机动作。Keel 必须运行在受控机上，或包装器自己负责安全
地触达受控机（例如受审计的 SSH 封装）。`computer.use` 权限不等于远程机器访问
权限；包装器路径与执行身份由操作者负责。

## 权限

| 层 | 要求 |
|---|---|
| 租户权限键 | `computer.use`（高风险，tenant/all）+ `plugin.invoke` |
| 插件安装 | durable 审批（既有 `plugin.lifecycle.install` 链） |
| 插件声明 | `permissions.net: [127.0.0.1, localhost]`、`permissions.secrets: [KEEL_FDE2E_INTERNAL_TOKEN, KEEL_FDE2E_SESSION_KEY]` |

`computer.use` 为独立键：撤销设备控制不需要卸载插件。`bot-operator` 预设持有
该键；自定义权限组必须显式授予。

## 错误语义

| code | 含义 |
|---|---|
| `E_NOT_CONFIGURED` | 缺 profile/token/stopctl；带 `missing[]`，零网络/零进程 |
| `E_POLICY` | Omni host 不在 allowlist；token 不发送 |
| `E_INVALID_ARGUMENT` | 参数形状错误 |
| `E_INVALID_COMMAND` | 命令不在 CU 白名单（含 `intent_run` 与浏览器命令）；零网络请求 |
| `E_OFFLINE` | Omni 不可达；只读动作可重试，`run`/`stop` 等已发出写动作不可重试（结果未知） |
| `E_TIMEOUT` | 等待回执/stopctl 超时；结果未知，不自动重试 |
| `E_CANCELLED` | 宿主取消 |
| `E_STOP_FAILED` | stopctl 非 0 退出；带 stdout/stderr 摘录 |
| `E_STOPCTL_FAILED` | stopctl 输出不含可解析回执 |
| `E_STOP_UNCONFIRMED` | stopctl 报 `STOPPED_UNCONFIRMED`（通常 exit 1）；stop 标志可能已置位但取消未收敛；`detail.residuals`/`detail.state` 原样返回 |
| `E_STOP_FAILED` | stopctl 非零退出且没有有效回执（stderr 摘录在 `detail`） |
| `E_RUNTIME_UNSUPPORTED` | Node < 20；sidecar 的 typed preflight，零网络 |
| `E_PROTOCOL` | Omni 返回非 JSON/不识别包络、重定向被拒绝，或上游错误码不在 BU/CUA 码表 |
| 上游码 | `E_OWNERSHIP_DENIED` / `E_STOPPED` / `E_APPROVE_REQUIRED` / `STALE_TARGET` / `GEOMETRY_CHANGED` / `INPUT_REFUSED` / `FOREGROUND_TAKEOVER_REQUIRED` / `ACTION_OUTCOME_UNKNOWN` / `UNSUPPORTED_CAPABILITY` 原样返回；`ACTION_OUTCOME_UNKNOWN` 永不可重试 |

所有失败都是 `ok:false` + `isError:true`；不会把上游失败包装成空成功。

## 输出边界

- 图片/base64 字段 > 4 KiB → `{elided:true, bytes:N}`（截图 URL 保留）；
- 单字符串 > 32 KiB → 截断并标记；
- 整体 JSON > 256 KiB → 顶层 `truncated:true` + `byteLength` + 预览；
- Omni 响应体 > 8 MiB → `E_PROTOCOL`（拒绝解析，避免无界内存）；
- stopctl stdout/stderr 各最多保留 128 KiB，回执摘录最多 2 KiB。

## 手工验证（不装宿主也能跑）

```bash
cd plugins/keel.computer-use

# 1) 协议面
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-11-07"}}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
  | node sidecar.mjs

# 2) stop 未配置 stopctl → E_NOT_CONFIGURED（零进程）
printf '%s\n' \
  '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"computer","arguments":{"action":"stop"}}}' \
  | env -u KEEL_FDE2E_CU_STOPCTL -u KEEL_FDE2E_INTERNAL_TOKEN node sidecar.mjs
```

## 运维 Runbook

1. **装包并启用**：确认 `GET /v1/plugins` 的 `tools` 含
   `keel_computer-use_computer`。
2. **绑执行器**：在 Omni 侧生成绑定链接，由受控机的 FDE2E CU 兑换并连接
   （`hello kind=cu`）。绑定是执行器动作，不是 Keel 工具动作。
3. **配桥**：设置 `KEEL_FDE2E_PROFILE_ID`、`KEEL_FDE2E_INTERNAL_TOKEN`，按需
   `KEEL_FDE2E_SESSION_KEY`。
4. **配急停**：在受控机创建 `KEEL_FDE2E_CU_STOPCTL` 包装器（见上），用运行
   CUA 的同一用户/环境执行一次 `status` 与（在维护窗）`stop` 验证 JSON 回执；
   `chmod 0755`。不要把 token 写进包装器。
5. **授权**：给执行会话授予 `computer.use`（`bot-operator` 已含）。缺键时
   授权层直接拒绝，sidecar 不会收到调用。
6. **验活**：`{"action":"bind"}`；`executor.online=true` 且 `executor.kind="cu"`
   表示 CU 域在线。Omni 对 BU/CU 按域路由；发错域返回上游 `E_INVALID_COMMAND`。
7. **急停**：`{"action":"stop","reason":"…"}`。`confirmed:true` 表示
   `STOPPED_CONFIRMED`；`confirmed:false` 表示标志已置位但仍有取消未收敛，按
   `state.residuals` 排查。恢复必须在受控机人工执行 `stopctl resume`，插件不
   暴露远程恢复。
8. **轮换 token**：同 BU；重启 Keel 使新环境生效。

## 已知边界 / 后续

- Omni 无远程急停；`stop` 的可用性完全取决于本地包装器。包装器不存在时
  返回 `E_NOT_CONFIGURED`，不会降级成“已停”。
- 不代理执行器 WSS、不做 MUX/principal 仲裁、不暴露 `intent_run`。
- `targets` 的 app scope 是只读投影；scope 变更走 CUA 端审批，不在本插件。
- 图片以 base64 返回时超过 4 KiB 被省略（保留字节数）；截图本体由 CUA/Omni
  的工件通道承载，不回灌模型上下文。
