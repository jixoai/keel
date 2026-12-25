# Proposal: keel-native-test-evidence

> 立项：2026-12-11。Issue：jixoai/keel#198（#193 独立复核的 P2 测试债）。
> 基线：`origin/main` @ `684c4b3d`（#189 native local admin 已合并，change 已归档）。

## Why

#189 的 native 验收依赖 `nsh test --target macos`，但 TUI 全量套件把 native-only
用例当成通过：

- `web/src/screens/native-settings.test.tsx:13` 在 `isNativeShell()` 为 false 时直接
  `return`，TUI 下 0 断言、0ms，仍显示 `✓ ... (0ms)`；
- `web/src/screens/native-shell.test.tsx:18` 在 TUI 下回退到 Web 断言，测试名却声称
  native 冒烟；
- `web/src/data/store.ts:1183-1200` 的 `claimNativeAdmin` 失败路径没有用例（已有的是
  「服务端没有本地入口」，不是 `POST /v1/auth/local-session` 失败）。

后果：一份绿色的 TUI 清单会被误读成 native 已验收；native 入口失败时的重试面也没有
回归保护。#193 复核结论已合并（非阻塞），本条只清测试债，不改产品行为。

## What Changes

- `native-settings.test.tsx` 的 native 用例改为条件注册：非 native 目标（TUI/headless）
  用 `describe.skip` / `test.skip` 显式报告 skipped，不再 0ms 假绿；native 目标
  （`--target macos` + `KEEL_AGENT_URL`）照常执行并截图。
- `native-shell.test.tsx` 拆成 native 套件与 Web 回退套件：native 套件只在
  `isNativeShell()` 为 true 时注册；Web 回退断言保留，但改用「Web 回退」命名，不再
  声称 native 覆盖。两个套件互为条件 skip，任何目标都不会把未执行的用例算成通过。
- `store.local-admin.test.ts` 增加 `claimNativeAdmin` 失败用例：`POST local-session`
  返回 500 与网络错误两种；断言 `auth=required`、native flag 保持 true、identity 不发明、
  只 claim 一次、不调用密码登录；服务端恢复后重试可进入。
- `auth-gate.test.tsx` + `auth-gate.harness.tsx` 增加 `native-claim-fails` 场景：真实
  `AuthGate` 渲染 native 重试面，不渲染登录表单；按「重试」后恢复进入。
- `docs/WEBUI.md` 新增 native 证据小节：精确命令、每个用例证明什么、TUI 下如何显示
  skipped，并写明 CI 尚未运行 native 测试（#199）。
- **不改** `.github/workflows/ci.yml`（由 #199 负责）。

## Capabilities

### New Capabilities

（无。）

### Modified Capabilities

- `native-shell`: 新增「native-only 测试不得在非 native 目标下报告通过」与
  「本机管理员 claim 失败必须落到可重试的 native 面，而不是密码登录」两条行为契约。

## Impact

- 测试：`web/src/screens/native-settings.test.tsx`、`web/src/screens/native-shell.test.tsx`、
  `web/src/screens/auth-gate.test.tsx`、`web/src/screens/auth-gate.harness.tsx`、
  `web/src/data/store.local-admin.test.ts`。
- 文档：`docs/WEBUI.md`；本 change 的 `tasks.md` 与 `evidence/`。
- 不改：`web/src/data/store.ts` 等产品代码（失败路径已存在，只补测试）、
  `.github/workflows/ci.yml`、`web/nsh.json`、`nsh.lock`。
