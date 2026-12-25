# Tasks: keel-credential-prefix-align

> 修复 issue #77：凭据 prefix Select 与输入不在同一基线；并把该组合纳入 lint 门禁。
> 基线 `main` @ `9b8a3f05`（v0.11.0）。页面组合零改动。

## 1. 复现与 before 数据

- [x] 1.1 用 v0.11.0 打包（`nsh package --target web -o /tmp/keel-credential-before`），
      走 Settings › 模型接入 › Provider 配置 › 凭据、`凭据引用` 模式、prefix=`secret`、
      输入 `provider_aiweb`，量 prefix/input 的 top/height/centerY。
      证据：`evidence/before/geometry.json` +
      `evidence/before/credential-1280x900.png` / `credential-390x844.png`。
- [x] 1.2 记录 before 几何：1280 prefix row 14px centerY 634 vs input 32px centerY 643
      （Δ9 / Δ18）；390 prefix row 14px centerY 669 vs input 42px centerY 683
      （Δ14 / Δ28）。根因：`nsh/base` 对 trigger 绝对定位，`alignSelf: "stretch"` 不生效。
      证据：`evidence/before/report.json`。

## 2. 组件修（不是页面补）

- [x] 2.1 `web/src/ui/kit/components/select.tsx` ghost trigger：`height: "100%"` 撑满
      band；`minHeight: controlFieldHeight(size, height) - 2` 保证单独用时仍有 field 级
      按压目标。文字/chevron 保持 `alignItems: "center"`。
      证据：`web/src/ui/kit/components/select.tsx`；after 几何 Δcenter 0 / Δheight 0。
- [x] 2.2 确认 Combobox 外壳无需改动：`flexDirection: "row"` + `alignItems: "center"` +
      `height: fieldHeight()` 已是唯一外壳；prefix 槽由组件居中，不由页面补 padding。
      证据：after 截图里 `secret` 与 `provider_aiweb` 同基线。
- [x] 2.3 页面 `settings-credential.tsx` 零改动（无新 margin/padding）。
      证据：`git diff` 不含该文件。

## 3. Lint 扩组合规则

- [x] 3.1 `combobox-prefix-ghost`：`prefix` 槽的 `Select` 必须 ghost 且无数字 height。
- [x] 3.2 `field-segmented-size`：`Field` 内 `Segmented` 必须 `size="field"`。
- [x] 3.3 `field-shell-consistency`：同一 Field 内壳控件触屏 helper 一致（只报跳过 helper 的）。
- [x] 3.4 正/反 fixture 自测：bad fixture 触发 10 条规则 18 处违规，good fixture 退出 0；
      并为三条新规则各加按属性 needle 定位的行号断言。
      证据：`node scripts/ui-alignment.mjs --self-test` PASS；`--web web` clean。
- [x] 3.5 `docs/UI-ALIGNMENT.md` 补三条规则、组合契约与豁免示例。
      证据：`docs/UI-ALIGNMENT.md` §6 规则表。

## 4. 测试

- [x] 4.1 `alignment.test.tsx`：1280 + 390 两档断言 prefix 盒 / prefix 按行 / input 的
      centerY 差为 0、高度差 ≤1px。
      证据：`nsh test src/ui/kit/components/alignment.test.tsx` 4/4。
- [x] 4.2 44px 触屏用例：外壳 44、内框 42，prefix 同轴同高。
- [x] 4.3 反向对照：撤掉组件修复后 4 个用例全部失败（Δcenter 9/14、14px 行）；
      恢复后全绿。证据见本文件 §4.1 与 §1.2。
- [x] 4.4 目标矩阵：headless / `--target tui` / `--target web` 三档全绿
      （TUI 按字符格上报，绝对高度断言按「壳高≠34 即格子」自动跳过，centerY 断言始终执行）。
      证据：`evidence/logs/alignment-tui.log`、`evidence/logs/alignment-web.log`。
- [x] 4.5 回归：`settings-models.test.tsx` 18/18、`settings-provider-add.test.tsx` 28/28、
      `input-group.test.tsx` 7/7、`settings-credential.test.ts` 2/2、`nsh check` 通过。
      证据：`evidence/logs/*`。

## 5. 浏览器证据（before / after）

- [x] 5.1 `scripts/credential-align-evidence.mjs`：脚本自起静态服务（13661–13679 空闲端口，
      `finally` 关闭），驱动真实页面，输出截图 + `geometry.json`；不写 HTML。
- [x] 5.2 before（v0.11.0）跑 FAIL（Δcenter 9 / 14）；after（本分支）跑 PASS（Δcenter 0、
      Δheight 0），两档 1280+390 各一张凭据行截图。
      证据：`evidence/before/` 与 `evidence/after/`。
- [x] 5.3 端口与进程回收留证：脚本端口在 13661–13679、服务在 finally 关闭；
      运行后 `lsof` 无残留监听。证据：`evidence/logs/ports.txt`。

## 6. 收尾

- [x] 6.1 `docs/UI-ALIGNMENT.md` 已更新（新增规则 + 组合契约 + 证据脚本用法）。
- [x] 6.2 OpenSpec change 归档（`openspec/changes/archive/2026-12-08-keel-credential-prefix-align/`）
      并同步 `openspec/specs/ui-alignment/spec.md`。
- [x] 6.3 提交（commit message 带 🤖）与 PR 到 `main`；不合并、不打 tag。

## 7. 全量 TUI 套件的既有失败（不属于本 change）

- [x] 7.1 `nsh test --target tui` 全量 767 项里 15 项失败，集中在 8 个文件；同一批测试在
      基线 `9b8a3f05` 的独立 worktree 上同样失败，证明不是本 change 引入：
      `src/data/identity-access.test.ts`（范围上限文案 `Team` vs `本团队`）、
      `src/data/shares.test.ts`（`Shared 2` vs `已共享 2`）、
      `src/open-intelligent/catalog/inventory.test.ts`（计数 101 vs 104）、
      `src/plugins/slots.tui.test.tsx`（终端不可用文案）、
      `src/screens/books/i18n-english.tui.test.tsx` 3 项（既有中文字面量与英文界面断言冲突）、
      `src/screens/open-intelligent.tui.test.tsx` 1 项（`FileInput (blocked)` 文案与当前清单不符）、
      `src/screens/share.tui.test.tsx` 1 项（Bot 共享徽标，基线复跑同样失败）、
      `src/screens/system-bar.test.tsx` 6 项（全量运行时 0ms 失败，单跑在本分支与基线
      均 7/7 通过：既有全量并发/隔离抖动，与本 change 无关）。
      证据：本 change 相关的 alignment / input-group / settings-* 测试全绿；
      基线 worktree 上逐个复跑这 5 个文件，结果与全量运行一致。
