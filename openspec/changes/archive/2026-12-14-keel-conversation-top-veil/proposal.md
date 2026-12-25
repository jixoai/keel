# Proposal: keel-conversation-top-veil

> 立项：2026-12-09。基线：`origin/main` @ `bd49d9dc`（#115 已合并）。来源：issue #124
> 的 post-merge vision review，batch3 设计 §3.5。

## Why

#115 把正文止于表头下沿（clip box），但视口顶部仍有一条**被切掉一半的字行**：

- `after/stress-scroll236-1280.png`：上一回合的 footer（`完成 · 800ms · ↑120 ↓40
  DeepSeek V4.1 Flash`）在 `y=96..100` 被切；该状态在 #115 之前是干净的（24px 间距）——
  `paddingTop 24 + paddingBottom 8` 把它推进了窗口。
- `after/stress-max-390.png`：footer 仍被切在 `y=96..103`（8 行墨、峰值 luma 94；修复前
  4 行、181）。

根因：collar 的最强一档只有 `alpha(background, 0.55)`，满对比字形仍会画出约 52% luma；
12px 渐隐无法遮住任意高度的半行。裁剪盒只保证「不进入表头」，不保证「顶边不出现半个字形」。

## What Changes

- `web/src/screens/conversation.tsx`：把 12px 三段 collar 换成 24px（≥ 一行）的顶部薄纱：
  12 段 2px、近边 alpha 0.96 → 0.08 平滑递减；`pointerEvents:"none"`，仍只在长会话离开
  顶部时出现。任何半行字形在顶边的残影被压到接近背景，而不是硬切。
- 键盘焦点进入 transcript 时挂起薄纱（`onFocusIn/onFocusOut` 驱动）：`outline-offset:-2px`
  的焦点环以全对比绘制。读者此时在主动导航，环可见性优先；鼠标阅读时薄纱照常。
- 断言升级：`conversation.web.test.tsx` 不再把 footer/发送者/时间戳排除在顶边检查之外；
  对每条与 clip 顶边相交的消息叶子做**像素级**检查（顶边 N 行内不得有高对比字形墨）。
  该断言在旧 head `7d1eeb13` 上必须红，在本分支上绿。
- 证据脚本：stress-scroll236 / stress-max 的 1280/390 before/after，含「半行正好落在
  边界」的状态；1x 截图，不只放大图。

## Capabilities

### Modified Capabilities

- `ui-kit`：会话视口顶边 MUST 是一条被薄纱覆盖的边界，MUST NOT 出现被硬切的半个字形；
  薄纱 MUST 至少覆盖一行行高（24px），近边 alpha ≥ 0.9，且 MUST NOT 拦截命中测试。
- `ui-craft`：顶部残留字形的验收从「不进入表头」升级为「顶边不保留高对比字形墨」，
  并给出像素判据。

## Impact

- `web/src/screens/conversation.tsx`
- `web/src/screens/conversation.web.test.tsx`
- `scripts/conversation-top-veil-evidence.mjs`
- 不改 store 契约、`ToolCallView`、`TurnErrorState`、后端。
