# keel.browser-use — 可扩展面

> 官方插件（`kind: sidecar`, `layer: provider`）。机读契约见
> [`extensibility.json`](extensibility.json)；本文件是同一事实的人读版本。
> 变更走 OpenSpec change，不得只改实现。

## 贡献

| 面 | 内容 |
|---|---|
| 模型工具 | `browser`（发布名 `keel_browser-use_browser`） |
| action 闭集 | `bind` / `status` / `targets` / `run` / `stop` / `resume` |
| 槽位 | 无 |
| hook | 无 |
| provider port | 无（这是工具桥，不是模型/搜索 provider） |

## 配置

全部来自宿主环境；工具参数不能设置 URL、token 或 profile（防注入）。

| 变量 | 默认 | 必填 | 机密 | 说明 |
|---|---|---|---|---|
| `KEEL_FDE2E_OMNI_URL` | `http://127.0.0.1:8788` | 否 | 否 | Omni 基地址；host 必须是 loopback、`fde2e.com` 或其子域，除非显式 `KEEL_FDE2E_ALLOW_ANY_HOST=1` |
| `KEEL_FDE2E_PROFILE_ID` | — | 是 | 否 | BU 执行器绑定的 Omni profile |
| `KEEL_FDE2E_BOUND_PROFILE_ID` | `KEEL_FDE2E_PROFILE_ID` | 否 | 否 | 会话绑定头；必须与 profile 相同 |
| `KEEL_FDE2E_INTERNAL_TOKEN` | — | 是 | **是** | 只经 `x-omni-internal` 发送到允许的 host |
| `KEEL_FDE2E_SESSION_KEY` | — | 否 | 否 | `x-omni-session`；也是 `stop` 的缺省冻结目标 |
| `KEEL_FDE2E_TIMEOUT_MS` | `30000` | 否 | 否 | 普通命令预算 |
| `KEEL_FDE2E_ALLOW_ANY_HOST` | `0` | 否 | 否 | 自定义 Omni host 的显式放行 |

## 权限

- `permissions.net`：`127.0.0.1`、`localhost`、`fde2e.com`、`*.fde2e.com`。
- `permissions.secrets`：`KEEL_FDE2E_INTERNAL_TOKEN`。
- 无 `permissions.tools`（不调用其他插件）。
- 工具调用另需租户权限 `browser.use` + `plugin.invoke`（见 README §权限）。

## 限制

- `run` 只接受 README 列出的浏览器命令白名单；CU 命令与 7 条 BU 保留命令
  在本地就被拒绝（`E_INVALID_COMMAND`），不会打到 Omni。
- 单条图片/base64 超过 4 KiB 被省略；单字符串超过 32 KiB 截断；整体回执
  超过 256 KiB 只返回预览。
- 冻结/解冻依赖 Omni 的窗口归属模型；没有 session key 且没有 `windowIds`
  时 `stop`/`resume` 拒绝执行。

## 示例

```json
{"action":"bind"}
{"action":"status"}
{"action":"targets"}
{"action":"run","command":{"cmd":"open","url":"https://example.com"}}
{"action":"stop","reason":"compliance red line","windowIds":["win-1"]}
{"action":"resume","windowIds":["win-1"]}
```

## 不做

- 不建立 Omni 绑定（绑定向导/一次性链接在 Omni 与 BU 执行器侧完成）。
- 不代理执行器 WebSocket、不维护第二个执行器注册表。
- 不暴露 `windowFocus` / `windowBounds` / `windowUpdateMeta` / `mailbox*`
  （Omni 云端恒拒）。
