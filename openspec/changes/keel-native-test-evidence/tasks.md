# Tasks: keel-native-test-evidence (issue #198)

> 切片：① native-only 用例显式 skip；② claim 失败路径；③ 文档；④ 门禁与证据。
> 提交标记 `🤖jixoai/keel@quarry49⌨️`。不修改 `.github/workflows/ci.yml`（#199）。

## 1. native-only 用例的 skip 语义

- [x] 1.1 `web/src/screens/native-settings.test.tsx`：native 用例用
      `describe`/`describe.skip` 按 `isNativeShell()` 条件注册；TUI/headless 显示
      skipped，不再 0ms 通过。验证：`nsh test --target tui
      src/screens/native-settings.test.tsx` 输出 `○ ... skipped` 且无
      `✓ ... (0ms)`（`evidence/tests-tui-native-skip.txt`）。
- [x] 1.2 `web/src/screens/native-shell.test.tsx`：拆 native 套件与 Web 回退套件；
      native 套件只在 `isNativeShell()` 时注册，Web 回退用例改名，保留原有断言。
      验证：TUI 下 native skipped、Web 回退通过；`--target macos` 下 native 通过、
      Web 回退 skipped（`evidence/tests-tui-native-skip.txt`、
      `evidence/tests-native-macos.txt`）。
- [x] 1.3 skip 使用 NSH 0.9 的 `describe.skip`/`test.skip`（`nsh-testing` 的
      `TestStatus::Skipped`），没有「直接 return」；runner 输出 `○ ... skipped`，
      JUnit 写 `<skipped/>`。

## 2. claimNativeAdmin 失败路径

- [x] 2.1 `web/src/data/store.local-admin.test.ts`：stub 增加可切换的
      `POST /v1/auth/local-session` 失败（500 / 网络错误）；新增「500 落到 native
      重试面」「网络错误同样」「恢复后重试进入」用例。
      验证：`nsh test --target tui src/data/store.local-admin.test.ts` 13/13 通过。
- [x] 2.2 断言覆盖：`nativeShell()` 仍为 true、`auth()=required`、`identity()=null`、
      `localAdmin()=false`、claim 只 1 次（等待 20ms 后仍为 1）、`loginCalls=0`、
      `authError` 含重试提示；恢复后 claim 第 2 次成功、无密码登录。
- [x] 2.3 `web/src/screens/auth-gate.harness.tsx` 增加 `native-claim-fails` 场景
      （首次 POST 500，重试成功）。`web/src/screens/auth-gate.test.tsx` 断言
      `native-admin-unavailable`/`native-admin-retry` 可见、登录表单不可见；按重试后进入。
      验证：`nsh test --target tui src/screens/auth-gate.test.tsx` 4/4 通过。

## 3. 文档

- [x] 3.1 `docs/WEBUI.md` §8 新增 native 证据小节：精确命令（`nsh test` 一次只接受
      一个 PATH）、各自证明什么、TUI 下 native 用例显示 skipped、native 截图证据；
      写明 CI 目前不跑 `nsh test`（#199），绿清单不能当 native 验收。
- [x] 3.2 文档标注 native 测试的运行前提：真实 AppKit 宿主（`--target macos`）与
      `KEEL_AGENT_URL`；TUI/headless 无 native 信号。

## 4. 门禁与证据

- [x] 4.1 `cd web && nsh check`：exit 0，无诊断（`evidence/gates.txt`）。
- [x] 4.2 逐文件跑 TUI 必验套件，全绿：
      `nsh test --target tui src/data/store.local-admin.test.ts`（13/13）、
      `nsh test --target tui src/screens/auth-gate.test.tsx`（4/4）、
      `nsh test --target tui src/screens/settings-account.test.tsx`（3/3）
      （`evidence/tests-tui-*.txt`）。
- [x] 4.3 `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos` 逐文件跑
      `native-shell.test.tsx`（native 1/1，Web 回退 skipped）与
      `native-settings.test.tsx`（1/1），全绿（`evidence/tests-native-macos.txt`）。
- [x] 4.4 `openspec validate keel-native-test-evidence --strict`：valid。
- [x] 4.5 证据：原始输出归档到 `evidence/`；PR 贴命令与输出。
- [x] 4.6 额外记录一次 TUI 全量：native 两文件在全量里显示 `skipped`（全量另有 20 个
      与本 change 无关、可单跑复现的既有失败；见 `evidence/README.md`）。
