# Tasks: keel-native-target-skip (issue #207)

> 切片：① target 探针与 suite 注册；② 证据写入守卫；③ P3 清理；④ 文档；⑤ 门禁与证据。
> 提交标记 `🤖jixoai/keel@quarry49⌨️`。不合并、不打 tag。

## 1. target 探针与 suite 注册

- [x] 1.1 调查 nsh 0.9.0：`nsh/test` 导出面无 target；测试文件在 `--target`
      tui/macos/headless 下均为 `platform.os === "ios"`、`host.available() ===
      false`；`process.env` 无 `NSH_TARGET`。app 侧可区分：`platform.idiom`
      `terminal`/`desktop`，`app.windowIds()` `[]`/`["main"]`（headless 抛错）。
- [x] 1.2 新增 `web/src/screens/native-target.ts` +
      `native-target-probe.harness.tsx`：一次 `open` 读 target 事实；
      `macos = os === "macos" && idiom === "desktop"`，`nativeWindow` 要求
      `windowIds` 非空。
- [x] 1.3 `native-shell.test.tsx`：native/Web-fallback suite 按 `target.macos`
      互斥注册；macOS 无 env 时 native 用例显式抛错；非 macOS 误导出 env 时
      Web 回退给出 `env -u` 提示。
- [x] 1.4 `native-settings.test.tsx`：native suite 按 `target.macos` 注册；
      macOS 无 env 时显式失败，不再 `0 passed, 1 skipped` exit 0。

## 2. 归档证据守卫

- [x] 2.1 `writeNativeEvidence(app, path, target)`：`!target.macos ||
      !target.nativeWindow` 时拒绝写；`native-settings.test.tsx` 的截图改走它。
- [x] 2.2 验证：TUI + `KEEL_AGENT_URL` 跑 native-settings 前后 archived PNG
      md5 不变；native 运行仍写出 `1 passed`。

## 3. P3 清理

- [x] 3.1 `store.local-admin.test.ts`：20ms 睡眠改为 `captureTimers` +
      `flushMicrotasks`，触发所有已调度定时器后断言 claim 仍为 1。
- [x] 3.2 `store.local-admin.test.ts`：network-error 用例补恢复路径
      （claim 第 2 次、进入、无密码登录、error 清空）。
- [x] 3.3 `auth-gate.harness.tsx`：每次 open 复位 `claimAttempts`。

## 4. 文档

- [x] 4.1 `docs/WEBUI.md` §8：TUI 命令 `env -u KEEL_AGENT_URL`，native 命令
      内联 env；native 证据必须 `1 passed`；macOS 无 env 明确失败。
- [x] 4.2 「TUI/headless 没有 native 信号」限定为「未导出 `KEEL_AGENT_URL` 时」；
      注明 native 测试会弄脏归档截图路径。
- [x] 4.3 CI 清单补全：`citations`、`image needs: [gates, race]`、
      `chaos-nightly` 触发条件。

## 5. 门禁与证据

- [x] 5.1 `cd web && nsh check`：exit 0。
- [x] 5.2 TUI 全量 `env -u KEEL_AGENT_URL nsh test --target tui`：恰好 2 个
      native skip，无 0ms 假绿（`evidence/tui-full.txt`）。
- [x] 5.3 两个边缘命令输出留证：TUI + env native-shell（native skipped、
      Web 回退明确失败）、native-settings（skipped 且 PNG md5 不变）；
      macOS 无 env native-settings / native-shell（各 1 failed、exit 1）。
- [x] 5.4 native 目标 `KEEL_AGENT_URL=... nsh test --target macos`：
      native-shell `1 passed, 1 skipped`；native-settings `1 passed`。
- [x] 5.5 `store.local-admin.test.ts` 13/13、`auth-gate.test.tsx` 4/4。