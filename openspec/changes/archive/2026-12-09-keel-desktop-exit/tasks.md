# Tasks: keel-desktop-exit

> 修复 issue #75。顺序：梳理链条 → 协议与状态机 → Windows 进程树 → 客户端 →
> 测试 → 文档 → 归档。Windows 真机留给 Owner/CI，交付口径标注「真机待验」。

## 1. 现状梳理

- [x] 1.1 记录 Windows 启动链：`keel.exe start` 在**单进程**内装配 storage/kernel/
      HTTP/worker/recovery supervisor，再把 `client/Keel.exe` 作为子进程启动；
      `launchNativeClient` 只 `Start()`、不 `Wait`、无退出回调。
- [x] 1.2 确认托盘退出的现状路径：NSH `{role:"quit"}` 只结束客户端进程；
      Windows 无 SIGTERM 等效信号，`runServe` 的 `signal.NotifyContext` 收不到任何事件，
      server/worker/13750 监听继续存活；再次启动时单实例把新客户端连到旧 server，
      进一步掩盖残留。
- [x] 1.3 定位缺口：退出职责无人持有——客户端不知道要通知 host，host 不观察子进程，
      serve teardown 只挂在信号上。证据写入 proposal.md §Why。

## 2. 退出协议（native → host）

- [x] 2.1 启动器为每次启动生成 32 字节随机 `KEEL_DESKTOP_EXIT_TOKEN`，经子进程环境
      传入（不入 argv/URL/磁盘、不写日志），`web/nsh.json` 的
      `capabilities.process.env` 授予读取。
- [x] 2.2 `POST /v1/runtime/shutdown` + `X-Keel-Desktop-Token`（`internal/httpapi/desktop.go`）：
      token 常量时间比较（401 且不触发 teardown）、仅 loopback 传输对端（403）、
      未接线部署 503；202 先于 teardown 回包。
- [x] 2.3 `httpapi.Config.DesktopExit` 与 `serveOptions.DesktopExit` 接线；
      `registerDesktopExit` 始终注册，矩阵声明 `ModePublic` + Note，auth 边缘
      `desktopExitRoute` 放行（native 是子进程，没有 session）。
- [x] 2.4 `runtimeControlPath` 把该路由列为 drain 期间可达：请求与 teardown 竞争是
      幂等重复，不能被排水闸门 503。

## 3. host 退出状态机

- [x] 3.1 `cmd/keel/desktop_shutdown.go`：`desktopExit` 单入口幂等（`Request`，
      重复触发只记 `desktop exit duplicate` + `first_source`），三来源
      `native-request` / `native-exit` / `serve-returned`。
- [x] 3.2 顺序停走既有 teardown：`cancelServe` → `runServe` 的
      drain → `rt.StopWorker` → `http.Server.Shutdown` → 逆向 closers；
      supervisor 只做预算与收尾，不复制 teardown。
- [x] 3.3 有界：`desktopStopGrace=15s`（覆盖 3s SSE 排水 + 10s HTTP shutdown）；
      超时日志 `desktop exit timeout action=force-terminate-process-tree`，
      随后终止进程树并以退出码 1 结束 host（否则挂住的 teardown 会把 host 留在
      `runServe` 里，窗口死了 server 还活着）。
- [x] 3.4 native 观察：`startDesktopNative` 用唯一 `cmd.Wait` goroutine 提供退出观测；
      `AttachNative` 安装 watcher，子进程退出即触发同一退出；`serve-returned`（host 信号/
      更新重启/启动失败）反方向终止客户端，不留「没有服务端的窗口」。
- [x] 3.5 迟到 attach：退出已开始后才启动好的客户端直接终止，不挂到正在停止的 host。
- [x] 3.6 预算：`desktopNativeExitGrace=2s`（serve 停止后等客户端自行退出，再强杀）。

## 4. Windows 进程树

- [x] 4.1 `cmd/keel/desktop_exit_windows.go`：Job Object +
      `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`，客户端 `Start()` 后立即
      `AssignProcessToJobObject`；强制路径先 `TerminateJobObject` 再按进程组 kill；
      关闭 handle 即终止 job 内全部进程（含 host 看不到的 WebView2 孙进程）。
- [x] 4.2 有意排除 host 自身与 detached 自更新 helper：helper 必须比 host 活得久
      才能替换二进制（#74）。
- [x] 4.3 非 Windows：`platformDesktopTree()` 返回 nil，沿用 `prepareChildProcess` 的
      进程组 + `terminateChild`/`forceKillChild`；`GOOS=windows go build/vet/test -c` 通过。

## 5. 客户端

- [x] 5.1 `web/src/desktop/exit.ts`：纯函数 `desktopExitPlan`（原生 / 页面 / TUI /
      无 token 判定）、`requestDesktopExit`（1.5s AbortController 预算、非 202 视为未确认、
      从不抛进退出路径）、`installDesktopExit`（`Application.on("quitRequest")` →
      请求 → `Application.quit()`）。
- [x] 5.2 `shell.ts` 安装该协议并随 cleanup 卸载；托盘菜单/图标/快捷键/隐藏窗口行为不变。
- [x] 5.3 请求失败也照常退出：host 的 `native-exit` watch 是兜底而不是唯一路径。

## 6. 测试

- [x] 6.1 状态机单测（假进程/等待/超时）：正常顺序退出、serve 超时强制 + host 退出、
      幂等、观察到 native 退出、迟到 attach、浏览器回退、nil supervisor、token 新鲜性、
      token 不进 argv。
- [x] 6.2 HTTP 路由单测：202 + seam 只调一次、401 不触发 seam、未接线 503、
      drain 期间仍 202、非 loopback 403、source 标签。
- [x] 6.3 端到端：真实 `runServe`（lite SQLite 项目）+ 真实路由 + 真实状态机，
      退出后端口可重新 bind；错误 token 不触发退出。
- [x] 6.4 现有 start/stop 测试不放宽：`cmd/keel`、`internal/httpapi`、
      `internal/accessgate`、`internal/harnessapi` 全绿；`start_test` 仅 seam 签名适配
      （`launchNativeClientFunc` 返回观测），断言不变。
- [x] 6.5 客户端单测：`nsh test src/desktop/exit.test.ts` 6/6；`nsh check` 0 错。
- [x] 6.6 Web 全量回归：`nsh test .` 770 项中 20 项失败，与基线 `9b8a3f05` 的
      20 项失败逐条一致（TUI/harness 预存在失败），本 change 无新增失败。
- [ ] 6.7 **Windows 真机验收（待 Owner/CI）**：托盘退出 → `tasklist` 无
      `Keel.exe`/`keel.exe`、`netstat -ano` 无 13750；立即重启正常进入。本 change
      不以 macOS 结果冒充该结论。

## 7. 文档与归档

- [x] 7.1 `docs/RUNBOOK.md`：桌面退出语义、诊断日志字段、真机验收命令。
- [x] 7.2 `docs/RELEASE.md`：Desktop exit semantics 小节、构建/发布约束、
      「Windows 真机待验」口径。
- [x] 7.3 `web/README.md`：桌面壳托盘退出协议。
- [x] 7.4 `openspec validate keel-desktop-exit --strict` 通过；交付后归档。
