# Tasks: keel-update-dual-channel

> Owner 2027-01-01：「应用升级 应该支持 双 channel：stable channel 和 alpha channel」。
> Base: `origin/main` @ `718dc3771`。Branch `feat/update-dual-channel`（worktree
> `/private/tmp/keel-update-dual-channel`）。Evidence head: `05ab53563`（复核修复后
> 的代码+测试树；`d791e4d34` 起的后续 evidence/文档提交仅改 `openspec/` 下的证据与
> tasks/README（见 `git log`），故 `web/` 树与 capture 绑定一致；上一轮交付的 PR
> head `dd54f3141` 相对首轮代码 head `aa77824ac` 仅 docs/tests）。

## 1. OpenSpec

- [x] 1.1 Create `openspec/changes/keel-update-dual-channel/` (proposal,
      tasks, `app-updater` delta). — commit `e45ec53d8`.
- [x] 1.2 `pnpm exec openspec validate keel-update-dual-channel --strict` passes.
      — 实跑 `/Users/admin/Development/GitHub/jixoai/fde2e/node_modules/.bin/openspec validate keel-update-dual-channel --strict`
      → `Change 'keel-update-dual-channel' is valid`（exit 0）。

## 2. Visible channel control (update card)

- [x] 2.1 `web/src/weights/settings/update-panel.tsx`: show the active channel
      and a Stable/Alpha control in the card body (outside the advanced
      `Collapsible`), gated by `update.manage`; read-only accounts see the
      active channel without a switch. — `settings-update-channel-row` + badge
      `settings-update-channel-current`（「当前通道：%{channel}」）+ kit
      `Segmented`（`testID="settings-update-channel"`，两段
      `settings-update-channel-stable/alpha`）。只读：渲染徽标 + `channelHint` +
      `settings-update-channel-readonly` 提示，**不渲染** `Segmented`。
- [x] 2.2 Switching the channel persists `channel` and re-checks immediately
      through the existing `save-settings` machine event / port. — `Segmented.onChange`
      写 `updateChannelDraft.set(value)` 后 `props.onSave()`（dispatch `save-mirror`
      → `saveUpdateCardSettings` → `saveUpdateSettings`（`PUT channel`）+ `checkForUpdates`，
      `setUpdateStatus` 再把 draft 同步为服务器/适配器返回的 channel）。失败回滚 draft
      （`restoreChannelDraft`）。
- [x] 2.3 Keep the advanced disclosure (`settings-update-advanced`, bare
      `Collapsible`) for mirror/manifest with one source of truth for the
      channel draft; no duplicate channel field. — 折叠区只剩镜像/清单/保存；旧
      `Select testID="settings-update-channel"` 移除；`settings-ia.tui.test.tsx`
      4 个 bare 折叠断言通过。
- [x] 2.4 Locales: add the visible-channel copy keys in both `zh-CN.json` and
      `en.json`; no new hardcoded Chinese/English product strings (i18n-lint). — 新增
      `settings.update.channelCurrent`、`settings.update.channelReadOnly` 各 2 条；
      `node scripts/i18n-lint.mjs --web web` → `keys 3323 (en 3323, zh-CN 3323), violations 2879 (baseline 2879, fresh 0, resolved 0), warnings 16`（exit 0，零新增）。

## 3. Native adapter, fixture and data model

- [x] 3.1 `web/src/data/update-nsh.ts`: `checkForUpdate` accepts `channel`;
      `baseStatus(current, channel)` no longer hardcodes stable; `prerelease`
      derived from the returned version; `nshCheckForUpdate(channel)` /
      `nshUpdateStatus(channel)` forward it. — `UpdateCheckOptions.channel?: string | null`
      （对齐 `web/.nsh/types/nsh/updater.d.ts`）；`nshBaseStatus(current, channel)`、
      `nshStatusForCheck` 用 `isPrereleaseVersion`（`-` after optional leading `v`，同 Go
      `isPrereleaseTag`）；`nshCheckForUpdate(channel = "stable")` 传
      `{ locale: "zh-CN", channel }`。`nsh.json` 没有 `updater` 块 → 真实宿主
      `loadNshUpdater()` 返回 null（`nshUpdaterAvailable()` false），web 回退不变；
      未声明的通道在 `nsh/updater` 抛错（不静默成 stable），测试用
      `setNshUpdaterForTest` 验证抛错与回退。
- [x] 3.2 `web/src/data/update-card.ts`: native path forwards the selected
      channel on load/check/save instead of swallowing channel changes. — native
      `loadUpdateCard` → `nshUpdateStatus(updateChannelDraft())`；`checkUpdateCard` →
      `nshCheckForUpdate(channel)`；`saveUpdateCardSettings(native)` 不再直接 return，
      用 draft channel 调 `nshCheckForUpdate(channel)` 并 `setUpdateStatus`，返回 null
      时回退 Keel API（`saveUpdateSettings` + `checkForUpdates`）并 `native.set(false)`。
- [x] 3.3 `web/src/data/fixture.ts`: channel-aware `fixtureUpdateStatus(channel)`
      and `saveUpdateSettings(settings)` accepting `channel` so the demo answers
      the selected lane. — 实例字段 `updateChannel`（默认 `stable`）；
      `saveUpdateSettings({ mirrorUrl?, manifestUrl?, channel? })` 记住了 channel（省略保留，
      同 PUT 语义）；`updateStatus/checkUpdate/applyUpdate` 返回带当前 channel 的 status；
      `prerelease:false`（演示没有待更新）。
- [x] 3.4 `web/src/data/update.ts`: keep `updateChannelDraft` / parse shape; the
      native path records the persisted channel in `setUpdateStatus`. — 新增
      `UpdateChannel`、`isPrereleaseVersion`；`setUpdateStatus` 已把 `parsed.channel`
      写回 `updateChannelDraft`（既有行为保持）。

## 4. Tests

- [x] 4.1 `web/src/data/update.test.ts`: channel parse/save/draft assertions
      stay green; cover the fixture channel behavior if added there. — 复核后 23 tests
      passed（原 9 + 首轮新增 8 + 复核 P2-2/P2-3/P2-4 新增 6：web save 的
      `[save, check]` 与 PUT payload channel、`restoreChannelDraft` 的 save/check/native
      reject 三条失败路径、native `nsh` manifest sentinel 在 fallback 时发空、
      `loadUpdateCard` 对 native null 的对称清 flag）。`cd web && nsh test src/data/update.test.ts`
      → `23 tests: 23 passed, 0 failed`。
- [x] 4.2 TUI test: the channel control is visible without expanding the
      advanced disclosure; switching persists + rechecks; read-only shows the
      active channel without a switch; the 4 bare `Collapsible` assertions in
      `settings-ia.tui.test.tsx` still hold. — 新增
      `web/src/weights/settings/update-panel.tui.test.tsx`（+ harness
      `update-panel.harness.tsx`）复核后 6 tests passed：首屏可见/布局在卡片内、切 Alpha
      同步徽标且折叠区无重复控件、readonly 无控件、manage 有控件、切 Alpha 走
      save-settings 端口（spy 断言 `save:alpha|check:alpha`，删 `props.onSave()` 会让
      该用例与切换用例失败，已实测负向对照）、静态审计不在折叠块内。
      `settings-ia.tui.test.tsx`: 22 passed / 2 failed — 失败的两条（树键盘、键盘光标）
      在 `718dc3771` 基线同样失败（已用 stash 还原旧面板/基线实测复现），不是本 change 回归；
      其中「四个 Card 内折叠行使用 Collapsible variant=bare」用例通过。
- [x] 4.3 Negative control: the old collapsed-only placement (or wrong channel
      wiring) fails the new assertion. — 旧面板（stash 仅 `update-panel.tsx`）实跑：
      「首屏可见」用例失败（`id:settings-update-channel-current showing never happened`，
      屏上只有旧折叠行「镜像与自定义清单」），静态审计失败（`expected true to be false`，
      旧 `<Select testID="settings-update-channel">` 在 `<Collapsible>` 内）；浏览器
      before 构建也测量到首屏 `channelVisible=false`、展开后才出现（见 evidence）。

## 5. Evidence and gates

- [x] 5.1 `cd web && nsh check` (clean); `cd web && nsh test src/data/update.test.ts`
      and the settings TUI tests pass; `node scripts/i18n-lint.mjs --web web`
      no new findings; `check-test-practice.mjs --root .` clean;
      `web-tests-shards --check` up to date (if test files added).
      - `cd web && nsh check` → `✓ No type errors in .`（exit 0；nsh.lock 已还原未提交）。
      - `nsh test src/data/update.test.ts` → `23 tests: 23 passed, 0 failed`。
      - `nsh test src/weights/settings/update-panel.tui.test.tsx` → `6 tests: 6 passed, 0 failed`。
      - `nsh test src/screens/settings-about.tui.test.tsx src/weights/settings/weights.tui.test.tsx`
        → `9 tests: 8 passed, 1 failed`（about 3/3；weights 5/6——失败的是
        `weight-settings-models-state-error`，在 `718dc3771` 基线同样失败，非本 change 回归）。
      - `node scripts/i18n-lint.mjs --web web` → fresh 0（keys 3323）。
      - `node third_party/nsh-solid-glass/scripts/check-test-practice.mjs --root .` →
        `test practice: clean — 269 test files ... one app per test`。
      - `node scripts/web-tests-shards.mjs --check` → `258 files (a=89, b=84, c=85);
        union matches git ls-files and the tree; no duplicates`（新增测试文件声明在 shard b）。
      - `node scripts/ui-doctrine-lint.mjs --web web` → `0 新增违例（基线 570 条）`。
      - `node scripts/kit-imports.mjs --web web` → `kit-imports: clean`。
      - `node site/scripts/check-citations.mjs` → `CITATIONS OK (1664)`。
- [x] 5.2 Packaged web build (`nsh package --target web`) + Playwright
      screenshots (1280/390 × dark/light) of Settings › 关于 › 更新 showing the
      visible channel control, alpha selected state with prerelease badge, and
      the read-only account face; before/after committed under
      `openspec/changes/keel-update-dual-channel/evidence/` with a README.
      — 复核后重打包：after = `05ab53563` 干净树
      `/private/tmp/keel-update-dual-after`；before = `718dc3771` 的
      `/private/tmp/keel-update-dual-before-build` 复用。经 `evidence/capture.mjs`
      实测：**24 runs / 24 个独立截图文件（4 个 observation 与 alpha-selected 同画面）/ 72 checks / 0 failed**（`alpha-prerelease-observation`
      有独立截图文件，`report.json.matrix.states` 含 4 个状态）。截图展示的是：当前通道
      徽标 + Alpha 选中态分段；**prerelease badge 不由截图展示**（fixture 两条通道都无
      待更新版本），其推导由 `nshStatusForCheck` 单测覆盖。只读账号面由 TUI harness
      `update-panel.harness.tsx` 的 `readonly` 场景覆盖。静态 server 端口 13711/13712，
      pid 48286，关闭后 `portFreeAfter=true`（`report.json.servers`）。
- [x] 5.3 `pnpm exec openspec validate keel-update-dual-channel --strict` valid;
      `git diff --check` clean; `node site/scripts/check-citations.mjs` OK if
      any cited doc lines moved. — validate valid；`git diff --check` exit 0；
      citations OK 1664。

## 6. 未做 / 交给后续

- **native 通道跨重载不持久化**：`updateChannelDraft` 是内存 signal，`nsh/updater`
  无持久化通道 API，native 重载回到 `stable`（Keel API 路径持久化在 `update.json`）；
  已在 `web/src/data/update.ts` 注释与 evidence README「已知限制」记录，不实现存储。
- 只读账号的打包浏览器截图（需要在 `web/src/data/store.ts` 加 `denyUpdateManage`
  dev 标志，超出本 change 文件范围）——由 TUI harness 覆盖。
- `settings-ia` / `weights` 基线已存在的 3 条失败（2 条树键盘 + 1 条 weights models
  error 状态）与本 change 无关，未在本次修复；已实测确认基线同样失败。
- 不推送、不开 PR、不打 tag（由主代理统筹合入）。
