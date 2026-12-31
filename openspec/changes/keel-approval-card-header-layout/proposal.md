# Proposal: keel-approval-card-header-layout

> 立项：2026-12-31。Issue：jixoai/keel#760（Owner 2026-12-31 截图：「审批卡片巨丑 +
> 顶部标题栏布局非常糟糕」）。
> 基线：`origin/main` @ `a7db4bac4`（原基线 866e182e3 → d91fefb2a → 983849172 → ecda93b55 → a7db4bac4，最终 rebase 后按 a7db4bac4 打包取证）。
> 分支：`task/owner-760-approval-header`；工作区 `/private/tmp/keel-760-approval-header`。
> 钉死的 sg：`third_party/nsh-solid-glass` @ `989bed52c`（sg-v2.13.1），无上游改动。

## Why

Owner 2026-12-31 在桌面客户端（dark，1280 宽级）截图点名两处：

**A. 审批卡片（ApprovalCard）**
在基线 `983849172` / `a7db4bac4` 的打包 web 构建上用真实 fixture 会话（`demo-approval` 等）与
`approval-conversation.harness` 复现并测量到：

1. **整段问题正文是 20px semibold 标题**：`approval-question` 用
   `typeScale.section`(20) + `lineHeight.snug` + `weight.semibold`，在已取消/只读态也
   不降级；长问题在 285–390px 列里折成多行巨字，状态标题 `caption`(13) 与正文倒挂
   （根因：`messages-weight.tsx` 旧 `ApprovalCard` 没有 sg Card 结构）。
2. **卡片内边距为 0 / 内容贴边**：旧 `<Card>` 只传 `gap: space.md` 和
   `marginHorizontal`，没有任何 `CardHeader`/`CardContent` 分区，所有子项直接铺在
   `Card` 内（实测 card x=517，question x=517，inset=0）；与相邻消息/输入 dock 的 16px
   内缩不一致。
3. **状态色外溢**：风险说明整段 `color.warning`；已取消行用 warning 族（`timedOut`/
   `cancelled` 都进 `waiting()` 的 warning 分支），已取消是中性事实却染成告警色。
4. **暂停控件与说明垂直堆叠**：旧注释说「Stacked, not a squeezed row」，控件一行、
   说明另起一行 11px muted，读起来像两个无关块。
5. **选项是手写仿制 Button**：旧代码在 kit `Button` 上传 `borderWidth/borderColor/
   backgroundColor` 三项覆盖，绕过 sg 的 `default`/`outline` variant 表面与 focus/hover。
6. **批问无分隔、已取消/超时正文太小**：`typeScale.sm`(12) 贴底；批问多题之间无
   `Separator`。

**B. 顶部标题栏布局**
同一构建、1280×800 / 390×844 实测：

1. **标题重复 + 无意义截断**：工具条 `native-shell-title` 已是会话标题，
   `headerMeta` 里的 `DesktopLocation` 又渲染 `工作台 › <会话标题>`（`app-chrome-location`，
   13→11px）。长标题 fixture（`?longTitles=1`）1280 下 title 宽仅 140px 被截成
   「协作实验·第 1 环（…」，面包屑 524px 占掉主标题宽度；1024/768 下 title 宽 0px
   （只剩「…」），面包屑 444/188px — 主标题实际消失。
2. **右侧动作散在多个槽位**：`books-top`（连接/插件/位置/全局动作）与
   `workspace-header-actions`（分享/右栏）并排在 `headerActions` 槽位，全局图标
   （声音/通知/命令）不在 sg 的 action capsule 内，与标题/胶囊没有视觉分组；
   1280 下 `books-top` 197px + headerActions 278px 连续占位。
3. **根因在 Keel 侧而非 sg**：sg `NativeShell` 已有官方 `toolbarActions` 槽位
   （`src/sg/native-shell.tsx:860`，桌面渲染为胶囊 `capsule(props.toolbarActions)`，
   手机不渲染并归入 More）与 `headerMeta`；Keel 把全局动作塞进 `headerMeta` 当普通行
   内元素，且在桌面额外拼了一段面包屑。无需上游 API 变更，不需要任何样式覆盖。

## What Changes

- **ApprovalCard（`web/src/weights/workspace-chat/messages-weight.tsx`）**
  - 构框换为 kit 暴露的 sg `Card` + `CardHeader`（`leading` = `box.mark` 状态标记 +
    图标、`title` = `approval-state-title`、`action` = 批问/期限徽标）+ `CardContent`
    （由 sg 承担唯一 16px 内边距与表面/边框，桌面 `marginHorizontal: space.xl`、
    窄卡 `space.md`）。
  - 状态语义拆分为 `waiting`（warning 族）/`answered`（success 族）/`cancelled`
    （中性 muted，`x` 图标）/`timedOut`·`expired`（warning 但正文 muted）。
  - 问题正文 `typeScale.base`(15) / 24 行高 / `weight.medium`，已结束态降为
    muted；风险说明改为 `alert` warning 图标 + muted 正文行；暂停控件与说明同一行；
    已取消/超时改为 muted 中性行（图标 + `caption` 正文）；批问行间 `Separator`。
  - 选项消费 kit `Button` variant（推荐 `default`、其余 `outline`），只保留布局/间距/
    圆角样式（行高 56、拉伸、内边距/圆角令牌），移除手写 `border*/backgroundColor` 覆盖；
    推荐项 `selected` 仅在非 primary 选项上体现（避免 primary + selected 表面反转）。
  - 保留全部 `approval-*` testID、`approval-card` 无障碍名、终端 ↑↓/Enter 与暂停/继续
    契约（`overFocused: "pointer"` 不变）。
- **顶部标题栏（`web/App.tsx`、`web/src/screens/app-chrome.tsx`、`web/src/screens/board/harness.tsx`）**
  - 删除 `DesktopLocation` / `app-chrome-location` 面包屑（工具条只留一处主标题）。
  - 非关键全局动作（声音/通知/命令/插件页设置门）改由 `NativeShell` 官方
    `toolbarActions` 槽位承载（桌面 = sg 胶囊，紧邻标题，与右侧关键动作分组）；
    手机仍由 `headerMeta` 在「更多」sheet 内提供同一组动作。
  - `AppHeaderMeta` 只保留插件 top-band 与连接提示；桌面无内容时不渲染空 `books-top`。
  - 不改 sg 任何组件样式（`sg-no-style-override` 零命中）。
- **测试**
  - 更新受影响的 TUI 断言：`conversation.tui.test.tsx`（问题 15px、推荐徽标墨色与
    主选项一致）、`app-shell-s2a.tui.test.tsx` / `books/books.tui.test.tsx`（无
    `app-chrome-location`，`app-chrome-actions` 位于 `native-toolbar` 胶囊内，桌面
    `books-top` 为空时不渲染）。
  - 新增 `web/src/screens/approval-card-geometry.test.tsx`（headless 像素目标，TUI 上
    自动 skip）：卡片内容内缩 ≥16px、问题 15px/24 行高、已取消/超时正文 muted 且
    非 warning、暂停控件与说明同一行基线、选项 56px 且推荐项 primary 表面、批问
    分隔行、390 无溢出；以及 `web/src/screens/header-layout.test.tsx` 及配套
    web 几何断言。
- **证据**：`openspec/changes/keel-approval-card-header-layout/evidence/`（脚本生成
  before/after 1280×800 / 390×844 × dark/light 截图、DOM/样式量测、report.json/html、
  README），绑定最终干净代码提交。

## Capabilities

### Modified Capabilities

- `app-shell`: MODIFY「应用外壳与信息架构」（工具条只留一处主标题、桌面全局动作走
  `toolbarActions` 胶囊、无面包屑）；MODIFY「工作列与 390 顶栏」（手机经「更多」的
  `headerMeta` 达非关键动作，无桌面位置上下文）。
- `client-shell`: MODIFY「NativeShell 全局壳与日常导航」（`App.tsx` 槽位映射加入
  `toolbarActions`，`headerMeta` 不再承载桌面面包屑，手机「更多」保留同一组非关键动作）。

### Added Capabilities

- `approval`: ADD「审批卡排版层级与状态呈现」（sg Card 构框、15px body 正文、克制状态色、
  kit Button 选项、Separator 批问、保留 `approval-*` 契约与键盘行为）。

## Impact

- 代码：`web/App.tsx`、`web/src/screens/app-chrome.tsx`、
  `web/src/screens/board/harness.tsx`、`web/src/weights/workspace-chat/messages-weight.tsx`、
  测试若干（见 tasks）。
- 不触碰：复制按钮与流式消息正文区域（#759 lane）、审批状态机
  `approval-card.machine.ts` 语义、后端/API/CLI、sg pin、`web/nsh.lock`。
- 无上游 sg 缺口：`toolbarActions`、`CardHeader`/`CardContent`/`Separator` 均为当前
  pin `sg-v2.13.1` 既有官方能力。
