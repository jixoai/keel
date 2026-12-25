# Proposal: keel-desktop-exit

> 立项：2026-12-09。基线：`main` @ `9b8a3f05`（0.11.0）。修复 GitHub issue #75。

## Why

Owner 在 Windows 真机验收（issue #8）发现：托盘「退出 Keel」后 Keel 仍在后台运行，
`tasklist`/`netstat` 仍能看到 `keel.exe` 与 13750 端口，任务管理器里有残留。

用户以为已经退出，实际 supervisor/server/native client 仍存活。这不是一个 UI 问题，
而是退出语义的缺失：托盘退出只结束了窗口进程，产品并没有结束。

### 现状链条（Windows）

```
keel.exe start                    ← 前台进程（安装后的入口）
 ├─ 同进程：storage / kernel / HTTP server / worker / recovery supervisor
 └─ 子进程：client\Keel.exe（NSH 托盘）   ← desktopLaunchFor → exec.Command,未 Wait
```

`launchNativeClient` 是 fire-and-forget：`cmd.Start()` 之后没有 `Wait`，没有观察子进程退出，
也没有任何退出回调。端到端依次是：

1. 托盘「退出 Keel」是 NSH 的 `{ role: "quit" }`。NSH 在显式 quit 模式下结束客户端进程，
   **只结束客户端自己**；
2. Windows 没有 SIGTERM/Ctrl-C 之类的可用信号，`keel.exe` 的 `runServe` 只监听
   `os.Interrupt`/`syscall.SIGTERM`（`signal.NotifyContext`），客户端退出不会触发它；
3. `runServe` 继续阻塞在 `ctx.Done()`/`restartRequested` 上，HTTP server、worker、
   recovery supervisor、blob sweeper 全部继续运行；13750 仍在监听；
4. 用户再次启动时，`Keel.exe` 单实例把新启动的客户端当 secondary instance 唤醒并与旧
   server 连上——于是「残留」会被误认为是「正常第一次启动」，更掩盖问题。

2026-12-08 的 `keel-native-windows` 只解决了「Windows 有没有原生窗口」（launch 与解压），
没有定义「窗口退出后产品如何结束」。macOS 同样存在该缺口（`Keel.app` 退出只结束 .app），
只是 Owner 先在 Windows 上观察到。

### 期望（issue #75）

- 托盘退出 = 产品完全退出：server/worker/supervisor 按序停止，端口释放，托盘图标消失；
- 不留下孤儿进程（`Keel.exe`、`keel.exe`、派生 shell/agent 子进程）与残留监听；
- 退出后立即重启可正常进入，无残留实例/锁冲突；
- 不改变托盘的交互设计（退出项、快捷键语义不变）。

## What Changes

### 1. 显式退出协议：native → host

`keel start` 在启动 native client 前生成本次启动的随机能力值
`KEEL_DESKTOP_EXIT_TOKEN`（32 字节 hex，经子进程环境传入；`nsh.json` 的
`capabilities.process.env` 授予读取），客户端在托盘退出时先发：

```
POST /v1/runtime/shutdown
X-Keel-Desktop-Token: <per-launch token>
```

host 处理器（`internal/httpapi/desktop.go`）的三重边界：

- **token 是权威**：与本次启动的 token 常量时间比较；缺失/错误 401，且不触发任何 teardown；
- **只接受 loopback 传输对端**：DNS rebinding/代理过的请求即使拿到 token 也 403；
- **只有桌面启动才 wire 这个 seam**：`serve`/`daemon`/浏览器回退为 nil，路由返回 503，
  tenant key/normal session 永远不能结束别人部署的进程。

路由在 accessgate 矩阵里声明为 `ModePublic` + Note（token 权威），并且
`runtimeControlPath` 把它列为 drain 期间仍可达：退出请求与 teardown 竞争时是幂等重复，
不能被排水闸门 503 掉。

### 2. host 侧退出状态机（单入口、有界、可观测）

`cmd/keel/desktop_shutdown.go` 的 `desktopExit` 有两条汇聚的触发：

1. `native-request`：客户端 HTTP 请求；
2. `native-exit`：host 观察到 native 子进程退出（托盘退出、崩溃，或请求与退出竞争）。

（`keel start` 在 `runServe` 因任何原因返回时也会补发 `serve-returned`，反方向保证：
host 走了客户端不能留下。）

顺序停走既有 teardown，不新造一套：

```
请求/观察到退出
 → cancelServe（serve ctx 取消）
 → runServe: drainer.Begin() → rt.StopWorker() → 3s SSE 排水 → http.Server.Shutdown(10s)
   → 逆向 closers（store/plugins/blob sweeper）
 → ServeReturned 唤醒 supervisor
 → native 自行退出则只释放进程树；超时则 terminateChild（Unix 进程组）/ Job Object 整体
```

预算：`desktopStopGrace = 15s`（覆盖 3s 排水 + 10s HTTP shutdown），
`desktopNativeExitGrace = 2s`（serve 停止后等 native 自行退出）。`Request` 幂等，
重复触发只记日志（`desktop exit duplicate`），不会二次 teardown。

### 3. Windows：Job Object 保证子进程随父退出

`cmd/keel/desktop_exit_windows.go`：每次启动创建一个 Job Object，
`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` + `AssignProcessToJobObject`（客户端 Start 后立即绑定）。
关闭最后一个 job handle（host 因任何原因退出）即终止 job 内全部进程——包括
host 看不到的 WebView2/renderer 孙进程。强制路径先 `TerminateJobObject` 再按进程组 kill。

有意**不**把 host 自身与 detached 自更新 helper 放进 job：helper 必须比 host 活得久才能替换
二进制（#74）。

非 Windows：`platformDesktopTree()` 返回 nil，沿用 `prepareChildProcess` 的进程组，
`terminateChild`/`forceKillChild` 已按组收发。

### 4. 托盘交互不变

`web/src/desktop/shell.ts` 只新增一个 `installDesktopExit()`：
`Application.on("quitRequest")`（显式 quit 模式下 quit 项、quit 键、Dock Quit 都会到这里）
→ 有界请求 host（1.5s 超时）→ `Application.quit()`。菜单项、图标、快捷键、隐藏窗口行为不变。
请求失败也照常退出：host 的 `native-exit` watch 是兜底，不是请求唯一路径。

### 5. 可观测日志

host（JSON slog，`logsafe` 清洗）：

- `desktop exit requested` source=native-request|native-exit|serve-returned；
- `desktop exit step` 1/3 cancel-serve-context、2/3 serve-stopped（含 elapsed_ms）、
  3/3 native-exited / native-terminated；
- `desktop exit timeout`（含 waited_ms/grace_ms 与 action=force-terminate-process-tree）；
- `desktop exit duplicate`（含 first_source）；
- `desktop exit complete`（含 elapsed_ms）。

这些行是下次诊断「谁没收到退出」的唯一入口。

## Impact

- `cmd/keel/desktop_shutdown.go`（新）：状态机、native 观察、token、预算。
- `cmd/keel/desktop_tree.go`、`desktop_exit_windows.go`、`desktop_exit_other.go`（新）：
  Job Object / 进程组平台差异。
- `cmd/keel/start.go`：桌面分支改走状态机（`DesktopExit` 注入、native 观察、
  `serve-returned` 兜底、token 传 env）；浏览器回退路径不变。
- `cmd/keel/serve.go`：`serveOptions.DesktopExit` 与 `httpapi.Config.DesktopExit` 接线。
- `internal/httpapi/desktop.go`（新）：`POST /v1/runtime/shutdown` 处理器与 seam。
- `internal/httpapi/server.go`、`runtime.go`：路由注册、drain 例外。
- `internal/accessgate/matrix.go`：矩阵声明。
- `cmd/keel/auth.go`：token 权威路由在 auth 边缘直接放行（native 是子进程，没有 session）。
- `web/src/desktop/exit.ts`（新）、`shell.ts`、`web/nsh.json`（grant）、
  `web/src/desktop/exit.test.ts`（新）。
- `docs/RUNBOOK.md`、`docs/RELEASE.md`：桌面退出语义。
- `openspec/specs/desktop-exit`（新 spec）。

## 非目标

- 不改变托盘交互设计（菜单项、图标、快捷键、隐藏窗口）。
- 不改升级/自更新流程（#74）；helper 仍 detached 且不在 job 内。
- 不引入常驻守护/外部 supervisor（systemd/launchd 不在本 change 范围）。
- 不解决 `kill -9` host 之后 agent/shell 孙进程的回收（无状态宪法允许重启续传；
  Windows 上由 Job Object 顺带覆盖，Unix 不在本 change 承诺）。

## 验收

- Go：状态机单测覆盖「正常顺序退出 / serve 超时强制 / 幂等 / 观察到 native 退出 /
  迟到 attach / 浏览器回退 / token 新鲜性 / token 不落 argv」；
  HTTP 路由单测覆盖「202+seam 只调一次 / 401 不触发 / 未接线 503 / drain 期间仍 202 /
  非 loopback 403 / source 标签」。
- Web：`desktopExitPlan` 纯函数单测（原生/页面/TUI/无 token）与请求失败不抛。
- 现有 `start`/`stop` 测试不放宽：`cmd/keel`、`internal/httpapi`、`internal/accessgate`
  全包绿；`nsh check` 0 错。
- Windows 真机验收（Owner/CI）：托盘退出 → `tasklist` 无 `Keel.exe`/`keel.exe`，
  `netstat -ano | findstr 13750` 为空；退出后立即重启正常。**本 change 交付前只能标注
  「真机待验」**，不以 macOS 结果冒充 Windows 结论。
