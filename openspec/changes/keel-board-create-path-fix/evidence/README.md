# Issue #747 证据（真实 `keel serve` + 真实浏览器）

复现环境：
- 二进制：`go build -o /private/tmp/keel-747-bin/keel ./cmd/keel`（BEFORE 为 main @ `ba7283af6`，rebase 到 `0a3822eab` 后复采；AFTER 为修复包）
- 项目：隔离目录 `keel.toml`，`auth = "local-only"`，`tenant = 11111111-…`，
  端口 `127.0.0.1:13633`，SQLite 控制库 `./data/keel.db`，`KEEL_HOME` 独立临时目录
- web 包：`cd web && nsh package --target web -o …`；经 `KEEL_SERVE_WEB_DIR` 由
  真实 `keel serve` 挂到 `/`（`web_ready: true` 见 server 日志）
- 浏览器：Chromium 1259（Playwright core），1280×900，脚本 `/private/tmp/keel-747-scripts/clean-matrix.cjs`
- 每次运行前删除 `keel.db` + `KEEL_HOME`（fresh install：0 频道、0 任务）

流程（两侧相同）：`/board` fresh → 点「新建任务」（零频道 → 进「创建频道」sheet）
→ 输入 `inbox` → 提交（201，创建者成为 owner）→ 在新建任务 sheet 里逐键输入
`Reply` → 勾选「创建后立即认领」→ 提交。

## BEFORE（`before/matrix.txt`，main 包）

> 日志随仓库以 `.txt` 形式提交（`.gitignore` 忽略 `*.log`）；本节表格与 `matrix.txt` 的 `STEP`/`REQ`/`RES` 行一一对应。

| 步骤 | 结果 |
|---|---|
| fresh | `queueState=empty-no-channels`，零频道空态「还没有任务频道」 |
| 创建频道后 | **`emptyChannels:true`（仍显示「还没有任务频道」），`emptyQueue:false`** — 队列未离开零频道空态（根因 B） |
| 键入第 1 键 `R` | sheet 节点数变为 2（旧的离开动画节点 + 新重建节点）；焦点 `active: "DIV:"`（掉到 `board-page`，不再在 textarea） |
| 后续键 `e p l y` | 值停留在 `"R"`（`sheet:2` 持续，焦点不在输入框，键落到 `board-page` 被忽略；`sameTextarea:true` 只因旧离开节点里的首个 textarea 仍在 DOM）（根因 A） |
| 提交 | POST `{"channel":"inbox","text":"R","claim":true,"lease":900,"token":"Jxk1HvHpfrbs4-Rys3z1XZp0Gs8RXrPB"}`（32 字符；此 token 为复采日志里的值）→ **400 `invalid_request`: token: a claim token is 32 bytes in base64url: 43 characters**（根因 C） |
| 禁用原因 | 无 `board-new-task-reason`（静默 disabled，验收缺口） |

截图：`01-fresh-board.png`、`02-create-channel-sheet.png`、`03-after-channel.png`（背后仍「还没有任务频道」）、
`04-after-typing.png`（sheet 开着重挂后的新节点，值只有 `R`）、`05-after-submit.png`。

## AFTER（`after/matrix.txt`，修复包）

> 同上；两次运行的 token 与任务号不同，以对应 `matrix.txt` 为准。

| 步骤 | 结果 |
|---|---|
| fresh | 同上（零频道空态） |
| 创建频道后 | `emptyChannels:false`，`emptyQueue:true`，队列文案「The queue is empty / No open tasks.」**无需刷新即切换**（根因 B 修复） |
| 键入 `R e p l y` | 每键后 `sheet:1`、`value` 依次 `R → Re → Rep → Repl → Reply`、`active: "TEXTAREA:"`、`sameTextarea:true`（根因 A 修复） |
| 空文本时 | `reason: "Write one sentence describing the task to enable Create."`（禁用原因可见，验收修复） |
| 提交 | POST 携带 43 字符 token `vC4LYfkqAaTbQxFjtIeLMg6hFiR46QIbciIP2TAMUXs` → **201**，任务 #3 `Claimed`、`Held by this tab`、租约倒计时，进入任务页（根因 C 修复） |

截图：`01-fresh-board.png`、`02-create-channel-sheet.png`、`03-after-channel.png`、`04-after-typing.png`（sheet 保持打开、`Reply` 完整）、`05-after-submit.png`（任务 #3 已认领）。

## 其它证据（历史运行，`/private/tmp/keel-747-evidence/before/`）

- `typing-real.log`：修复前逐键输入 `Reply to customer about invoice` 时 sheet 在
  第 11 键被关闭（`SHEET CLOSED at index 10`）的字符轨迹（含 0.36.1 客户端复现；
  0.36.1 在 `NewTaskSheet` 未用派生 state 作 `open`，该 bug 为 0.39.0 #717 Weight
  重构引入的回归）。

## 运行手册（本地复现）

```bash
# 1) binary + web
go build -o /tmp/keel-747-bin/keel ./cmd/keel
cd web && nsh package --target web -o /tmp/keel-747-web/Keel && cd ..

# 2) isolated project
mkdir -p /tmp/keel-747/proj /tmp/keel-747/home
cat > /tmp/keel-747/proj/keel.toml <<'TOML'
version = 1
[server]
addr = "127.0.0.1:13633"
auth = "local-only"
tenant = "11111111-2222-3333-4444-555555555555"
[storage]
core_mount = "local"
[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/keel.db"
TOML
KEEL_HOME=/tmp/keel-747/home KEEL_SERVE_WEB_DIR=/tmp/keel-747-web/Keel \
  /tmp/keel-747-bin/keel serve --project /tmp/keel-747/proj

# 3) browser (playwright-core + cached Chromium 1259)
OUT=/tmp/keel-747-evidence node /private/tmp/keel-747-scripts/clean-matrix.cjs
```
