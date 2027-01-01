# Proposal: keel-update-dual-channel

> Owner 2027-01-01（聊天原文：「应用升级 应该支持 双 channel：stable channel 和 alpha channel」）。
> 基线 `origin/main` @ `718dc3771`。分支 `feat/update-dual-channel`，worktree `/private/tmp/keel-update-dual-channel`。

## Why

Owner 要求应用升级真正支持双通道（stable / alpha）。`#765`（`keel-alpha-release-channel`）已把引擎侧做齐：`internal/selfupdate` 的 `Channel`、`keel update --channel`、`update.json` `channel`、`GET/PUT /v1/settings/update*`，以及 Settings → 关于的通道选择器。但产品面还差最后一公里，用户看不到也切不动：

1. **选择器被埋在折叠区**：`web/src/weights/settings/update-panel.tsx` 把 `settings-update-channel` 放在 `Collapsible`「镜像与自定义清单」里，默认收起；卡片首屏只有「检查更新 / 安装」与一个 prerelease 徽标，没有任何通道入口。Owner 打开「关于 → 更新」看不到双通道。
2. **切通道不会重新检查**：`updateChannelDraft` 只改了草稿信号，必须再打开折叠区点「保存并重新检查」；切完通道后版本行 / prerelease 徽标 / 安装按钮仍停在旧通道的状态。
3. **没有当前通道的可见事实**：状态里有 `channel`，但卡片不显示当前走在哪个通道（只有 `prerelease` 徽标，stable 通道无任何标识）。
4. **原生 NSH 适配器不支持通道**：`web/src/data/update-nsh.ts` 的 `baseStatus` 写死 `channel: "stable"`，`checkForUpdate({ locale })` 不传 `channel`（`nsh/updater` 的类型支持 `channel?: string`），`nshApplyUpdate` 的错误文案也不提通道。
5. **fixture / 契约不对称**：`web/src/data/fixture.ts` 的 `saveUpdateSettings` 签名缺 `channel`，fixture 永远回答 `channel: "stable"`，演示环境无法验证通道切换。
6. **权限分层**：只读账号（仅 `update.read`）应能看到当前通道与通道说明，但不能切换（切换 = 修改更新设置，属于 `update.manage`）。

## What changes

- **`UpdatePanel`（`web/src/weights/settings/update-panel.tsx`）**：
  - 在主卡片首屏（版本行/状态徽标下方）新增一行「更新通道」：可见的当前通道（Stable / Alpha）+ `Segmented` 或 `Select` 选择器（`testID="settings-update-channel"` 保留），`can("update.manage")` 才可改；只读账号看到当前通道的文字/徽标但不渲染可交互选择器（或 `disabled` + 提示 `update.manage`）。
  - 切换通道时立即 `saveUpdateSettings` + `checkForUpdates`（复用现有 `save-settings` 机器事件 / `saveUpdateCardSettings`），不再要求打开折叠区；折叠区里保留镜像/清单输入与「保存并重新检查」按钮，去掉重复的通道字段或让折叠区的通道字段与首屏同步（单源 `updateChannelDraft`）。
  - 显示当前通道事实（`status().channel`）：stable 时显示「Stable 稳定版」，alpha 时显示「Alpha 预发布」+ `prereleaseBadge`。
  - 保留 `settings-update-advanced` 折叠（`Collapsible variant="bare"`），`settings-ia.tui.test.tsx` 的 4 个 bare 折叠断言保持成立。
- **通道文案（`web/locales/{zh-CN,en}.json`）**：新增 `settings.update.channelCurrent`（如「当前通道：%{channel}」）或类似 key；已有 `channelStable` / `channelAlpha` / `channelLabel` / `channelHint` / `channelA11y` / `prereleaseBadge` 复用。英文文案同步。硬编码中文一律不新增（i18n-lint）。
- **原生适配器（`web/src/data/update-nsh.ts`）**：
  - `NshUpdaterModule.checkForUpdate` 选项类型加 `channel?: string | null`（对齐 `web/.nsh/types/nsh/updater.d.ts` 的 `UpdateCheckOptions`）。
  - `nshCheckForUpdate(channel)` / `nshUpdateStatus(channel)` / `nshApplyUpdate`（用最近一次 check 的结果）接受当前通道（`"stable" | "alpha"`），`baseStatus(current, channel)` 不再写死 stable；`prerelease` 由返回的 update.version 是否含 `-` 推导。
  - `update-card.ts` 的 `loadUpdateCard` / `checkUpdateCard` / `saveUpdateCardSettings`: 原生宿主下保存通道时把当前 `updateChannelDraft()` 传给 `nshCheckForUpdate(channel)` 并刷新状态（不再 `if (native.get()) return;` 直接吞掉通道变更）；镜像/清单字段在原生下仍不可用（保持现状并注明）。
- **fixture（`web/src/data/fixture.ts`）**：`fixtureUpdateStatus(channel)` 接受当前通道并写入 `channel`；`saveUpdateSettings(settings)` 接受 `channel` 并记住选择（供 `?fixture=1` 演示与 UI 测试）；`checkUpdate` 返回带当前通道的状态。
- **测试**：
  - `web/src/data/update.test.ts`：已有 channel 用例保持；补 `saveUpdateSettings` 的 channel 写入断言（已覆盖）。
  - `web/src/weights/settings/weights.tui.test.tsx`（或新增 `update-panel` 专项 TUI 测试）：首屏可见 `settings-update-channel`（不展开折叠区），只读权限下不可交互且显示当前通道，切换通道触发保存并重新检查；旧 `settings-update-advanced` 折叠仍只有 4 个 bare。
  - `web/src/screens/settings-ia.tui.test.tsx`：检查「展开 4 个 bare Collapsible」断言不回归（首屏新增通道控件不新增 Collapsible）。
  - `update-nsh.ts` 纯逻辑（若可单测）或 `update.test.ts` 覆盖原生路径的 channel 传递（可以用函数级注入/shim，若 `nsh/updater` 在测试环境不可导入则按现有测试方式覆盖可测的纯部分，并在 PR 注明）。
- **OpenSpec**：本 change `keel-update-dual-channel`（proposal + tasks + `app-updater` delta：一个 requirement ≤500 字符 + 两个 scenario）。

## Non-goals

- 不改 `internal/selfupdate` 引擎、`keel update --channel`、`release.yml`、`scripts/release-*`。
- 不改安装器（`install.sh` / `install.ps1` 保持稳定通道）。
- 不重做关于/更新卡片的整体视觉风格（沿用现有 kit 组件与 tokens，不手写仿制组件）。
- 不改 `PUT /v1/settings/update/settings` 契约（`channel` 已支持，非法值 400，省略保留）。

## Impact

- 用户面：关于 → 更新首屏即可看见并在 Stable / Alpha 间切换，切换后立即检查并显示对应版本与 prerelease 徽标。
- 兼容性：`update.json` 现有 `channel` 字段不变；无后端/DB/契约破坏。
- Specs touched: `app-updater`（通道选择器可见 + 切换即生效 + 原生适配器传递通道）。
