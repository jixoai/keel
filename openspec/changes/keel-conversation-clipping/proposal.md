# Proposal: keel-conversation-clipping

> 立项：2026-12-09。基线：`origin/main` @ `4c20f065`。
> 来源：batch3 设计 §3（P1-1）、`/tmp/keel-ui-audit/REPORT.md` P1-1。

## Why

会话详情滚到 `scrollTop=236` 时，消息行（附件条 `demo-shot.png`、`附件没有 fileId…`、
用户气泡）被绘制在表头矩形 `48..96` 内：`workspace-header` 只有 4.3% 白的玻璃面，
正文透出后与标题、模型 chip 叠字。审计几何（1280×900）：

- 会话滚动容器 `y=96 h=691`，表头 `y=48 h=48`；
- `demo-shot.png` 量到 `y=70..85`、`附件没有 fileId…` 量到 `y=95..107`——都在滚动容器顶边以上；
- `elementFromPoint(1110,71)` 命中模型 chip，证明是正文从表头下方透出，不是表头自带内容；
- 390×844 同样存在（`band-390.png`）。

根因是**裁剪盒不在视口边界**：`List` 的虚拟化行是绝对定位子层，滚动容器自身的
`overflow` 没有在表头下沿形成可靠的裁剪面，半透明表头再把越界内容显示成字。
仅加渐变遮罩是盖住症状；必须让正文的绘制盒严格止于表头下沿，同时让表头在
1px 反锯齿/回弹时也能承字。

## What Changes

- `web/src/screens/conversation.tsx`：在 `ConversationColumn` 的内容列里新增
  `conversation-viewport` 裁剪盒（`flex:1; minHeight:0; position:relative; overflow:hidden`），
  `List`、加载骨架与空态都在盒内；`List` 仍是唯一纵向滚动。盒顶新增 12px
  `pointer-events:none` 的 `top-collar` 三段渐隐（仅长会话且 `scrollTop>0` 时显示）。
  列表内容 `paddingTop` 16 → 24；`paddingBottom` 16 → 8（16 会在 max 滚动时把最上方可见行
  抬高 8px，`发布审批` 仍跨过 96px 裁剪线；8 让该行完整落在裁剪线以下）。
- `web/src/ui/kit/layout/workspace-shell.tsx`：`workspace-header` 外层改为
  `color.background` 实底（100% 不透明），内层保留 `color.panel` 色偏 + 玻璃高光 +
  `header-border` 下沿（`pointer-events:none`），表头内容在色偏层之上。玻璃感来自
  色偏与高光，不再来自让正文透出。
- `web/src/ui/kit/layout/composer-dock.tsx`：不改结构；确认 dock 仍在流内、位于
  视口之外，横幅/输入框变高只压缩视口，`maintainVisibleContentPosition` 继续补偿阅读位置。
- 焦点环内缩：`focusRingInset()`（`outline-offset: -2px`）通过 `Button`/`IconButton`/
  `CollapsibleTrigger` 的 `focusStyle` 应用到 transcript 内可聚焦控件（消息操作、
  思考/工具组折叠触发器、附件下载/重试、命令卡展开/复制），避免 2px 外扩 outline
  被视口裁掉。
- 表头不再保留 `backdrop-filter`：实底之上无可模糊内容，去掉 26px blur 的合成成本，
  只留 `color.panel` 色偏与高光。
- 不改 store 契约、`ToolCallView`、`TurnErrorState`；不改后端；不引入新的滚动写者。

## Capabilities

### New Capabilities

（无。）

### Modified Capabilities

- `ui-kit`：新增「会话视口是唯一裁剪盒」与「工作区表头实底承字」两条要求，并明确
  `ComposerDock` 在视口之外。
- `ui-craft`：新增 P1-1 的呈现层验收（消息文本与表头矩形零交集、焦点环不被裁、
  返回会话滚动位置 ±1px、短会话贴底、只读会话滚动不变）。

## Impact

- `web/src/screens/conversation.tsx`
- `web/src/ui/kit/layout/workspace-shell.tsx`
- `web/src/screens/conversation.web.test.tsx`（新增，真实浏览器视口 + 只读截图）
- `web/src/screens/conversation.tui.test.tsx`（TUI 结构/短会话/只读）
- `web/src/screens/messages.tsx`、`web/src/screens/attachment-row.tsx`、
  `web/src/screens/command-invocation.tsx`、`web/src/ui/kit/components/{button,styles}.tsx`
  （焦点环内缩）
- `scripts/conversation-clipping-evidence.mjs`（几何 JSON + 截图 + 报告）
- 不改：`web/src/data/store.ts`、`web/src/screens/messages.tsx`（`ToolCallView` /
  `TurnErrorState` 的契约与实现）、Go 侧任何文件。
