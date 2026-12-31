# Proposal: keel-settings-nav-tree-selected-face

> 立项：2026-12-31。Issue：jixoai/keel#748（Owner 2026-12-29「图 2，这个左侧导航栏的样式怎么还没修复？？」）。
> 基线：`origin/main` @ `3987b5fd6`（#741 已合并：`weights/settings/nav-tree.tsx`、fold registry）。
> 分支：`task/owner-748-settings-nav-tree`；工作区 `/private/tmp/keel-748-settings-nav-tree`。

## Why

Owner 2026-12-29 截图（设置 › 部署与诊断 › 关于）仍然看到：当前子项「关于」没有整行选中面、
分组行「部署与诊断」却带大块圆角高亮、子项左侧浮着短竖线、竖条与图标/文字错位。
原因（按当前 main `3987b5fd6` 逐条验证）：

1. **双选中层 / 组行误高亮**：`weights/settings/nav-tree.tsx:235` 只在目的地变化时写
   `settingsNavCursor`；sg `Tree` 的指针按下会自己把 `selected` 移到被按的行
   （`onSelectedChange` 回写 `settingsNavCursor`）。所以点一下分组行（展开或收起）
   就把「选中」从当前分区移到分组行；收起时 `marked()` 又让组行自绘底色，看起来
   是组行高亮；再点一次展开后组行仍保持 sg selected pane，而「关于」只剩一条竖线
   → Owner 图里「部署与诊断」大块高亮、「关于」几乎无高亮。
2. **renderItem 自绘第二层选中面**：`nav-tree.tsx:291/345` 在行内容上再画
   `backgroundColor: color.selected`，叠在 sg `selected:bg-glass-state` pane 上两次。
3. **渲染内容只有 16/18px 高**：`renderItem` 根 View 没有 `height: 100%`，sg `Tree`
   的 flex 行把内容顶在 44px 行盒的顶部（测量：row y=550 h=44，inner y=550 h=16），
   竖条/图标/文字全部偏上，与居中的 pane 错位。
4. **rail 条件插入导致 icon 位移**：`settings-nav-current-*` 竖条只在选中时出现，
   未占位的行选中后 icon 向右跳 8-11px（Owner 图「竖条与图标/文字错位」）。
5. **缩进竖线只画 16/18px**：子项左侧 1px 线跟着内容高度，只在行上半截浮着，不贯穿行。

规则（#528 方向）：sg `Tree` 原样消费，选中面只能由 sg `Tree` 自己的 selected pane
（`itemClass` `selected:bg-glass-state`）提供，或经 sg 官方 `renderItem` 扩展点 + 令牌；
不得在 renderItem 内再画第二层底色。当前 sg-v2.12.0 的 `Tree` 已通过
`group-selected:` / `selected:` 类暴露选中态（nsh 0.11.1 支持 `group-selected:`）；
现有 `renderItem` 扩展点足够，不需要上游 API 变更。

## What Changes

- `web/src/weights/settings/nav-tree.tsx`：
  - `renderItem` 行内容不再自绘 `backgroundColor`（唯一选中面 = sg `Tree` selected pane），
    根 View 取满 `SETTINGS_NAV_ROW_HEIGHT_PX`（44px）并与行盒垂直居中；
  - 固定前导槽位：3px rail 槽（选中显示 `color.primary`、未选中透明——选中不位移）；
    分组行再加固定 12px disclosure 槽；子项行加 24px 缩进槽，1px `color.border` 贯穿
    行高并居中于分组 chevron 下方（与 rail/图标/文字同一中心线）；
  - `settingsNavCursor` 的语义收敛到「目的地」：新增纯函数
    `settingsDestinationTreeId(section, group)`；指针按下折叠分组行后（sg 已切换
    expand/selected），把 cursor 复位到当前目的地行，组行不再佩戴选中面；
    折叠态分组仍由 `settings-nav-current-group-*` rail 做「当前分区在此组内」提示，
    不做第二层底色；
  - 键盘 cursor 移动仍由 sg `Tree` 处理（Up/Down/Home/End）；Enter 打开分区、
    Return/Space/Left/Right 切换分组照旧。
- 测试：
  - `web/src/screens/settings-nav.test.ts`：`settingsDestinationTreeId` 纯表；
  - `web/src/screens/settings-ia.tui.test.tsx`：新增「组行展开/收起后唯一选中面在
    当前分区」「折叠组只有 rail 提示、无自绘底色」「行高=44/内容满行高」「rail 槽固定」；
  - `web/src/screens/settings-nav-floating.web.test.tsx`：测量行内容高度=行盒高、
    当前行唯一 selected、组行未选中；
- 证据：`openspec/changes/keel-settings-nav-tree-selected-face/evidence/`（脚本生成
  before/after 1280/390 × dark/light 截图、DOM 断言、report.json/html、README）。

## Capabilities

### Modified Capabilities

- `app-shell`: MODIFY 设置面 — 当前分区唯一整行选中面（sg Tree selected pane），
  组行不佩戴选中面（仅折叠组 rail 提示），行内容满行高、前导槽位固定、缩进线贯穿行。

## Impact

- Affected code: `web/src/weights/settings/nav-tree.tsx`（唯一产品代码改动）、
  相关测试与 evidence 脚本。
- 无上游 sg 变更需求（sgs-v2.12.0 已有 `selected:`/`group-selected:` 能力）；
  `third_party/nsh-solid-glass` pointer 保持 `fd32d9d7f`。
- 无后端/API/CLI 改动；无 nsh/version 变更。
