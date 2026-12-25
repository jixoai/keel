# Proposal: keel-native-target-skip

> 立项：2026-12-13。Issue：jixoai/keel#207（#206 独立复核的 P2/P3）。
> 基线：`origin/main` @ `4362a68c`。

## Why

#198 让 native-only 用例在非 native 启动下显式 skipped，但 skip 仍只由
`isNativeShell()` 决定，而它只读 env + host 信号、不看测试 target。留下两个假绿：

- TUI 下导出 `KEEL_AGENT_URL` 时，native 套件真的运行并通过；
  `native-settings.test.tsx` 还会在 TUI 下改写已归档的
  `native-settings-after.png`。
- `nsh test --target macos` 漏掉 `KEEL_AGENT_URL` 时，native-settings 报
  `0 passed, 1 skipped`、exit 0：一个什么都没执行的 native 证据命令也是绿的。

## What Changes

- nsh 0.9.0 的 `nsh/test` 不向测试文件暴露 `--target`（测试文件始终跑在 headless
  engine，`platform.os === "ios"`、`host.available() === false`；导出面没有 target）。
  因此新增测试侧探针 `web/src/screens/native-target.ts`：打开一个极小 harness，读
  app 的 `platform.os` / `platform.idiom` 与 `app.windowIds()`。AppKit 是
  `macos` + `desktop` + `["main"]`，TUI 是 `macos` + `terminal` + `[]`，headless
  没有 window API。
- `native-shell.test.tsx` / `native-settings.test.tsx` 按探针得到的 target 注册
  suite：TUI/headless 即使误导出 `KEEL_AGENT_URL` 也跳过 native；`--target macos`
  无 env 时 native suite 照常注册并明确失败，不再 `0 passed` 绿。
- `writeNativeEvidence` 在截图写入前拒绝非 macOS native target，TUI 运行不再弄脏
  归档 PNG。
- `docs/WEBUI.md`：TUI 命令显式 `env -u KEEL_AGENT_URL`，native 命令内联 env；
  「TUI/headless 没有 native 信号」限定为「未导出 `KEEL_AGENT_URL` 时」；native
  证据必须 `1 passed`；补全 CI job 清单；注明 native 测试会弄脏归档截图。
- P3：`store.local-admin.test.ts` 的 20ms 重试窗口改为捕获并触发定时器（确定性）；
  network-error 用例补恢复路径；`auth-gate.harness.tsx` 每次 open 重置
  `claimAttempts`。

## Capabilities

### New Capabilities

（无。）

### Modified Capabilities

- `native-shell`：native-only 用例按测试 target 而非仅 env 注册；macOS native
  证据命令执行零用例时必须非零退出；归档截图只能由 macOS native target 写入。

## Impact

- 测试：`web/src/screens/native-target.ts`（新）、
  `native-target-probe.harness.tsx`（新）、`native-shell.test.tsx`、
  `native-settings.test.tsx`、`web/src/data/store.local-admin.test.ts`、
  `web/src/screens/auth-gate.harness.tsx`。
- 文档：`docs/WEBUI.md`；本 change 的 `tasks.md` 与 `evidence/`。
- 不改：`web/src/data/native-origin.ts` 的产品判定（TUI 启动器仍靠
  `KEEL_AGENT_URL` 寻址 Harness API）、`.github/workflows/ci.yml`、
  `web/nsh.json`、`nsh.lock`。