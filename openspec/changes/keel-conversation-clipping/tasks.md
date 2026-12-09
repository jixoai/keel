# Tasks: keel-conversation-clipping

> 只改呈现层。store 契约、`ToolCallView`、`TurnErrorState` 与后端一律不动。

## 1. 裁剪盒与表头实底

- [x] 1.1 `web/src/screens/conversation.tsx`：新增 `conversation-viewport`
      （`flex:1; minWidth:0; minHeight:0; position:relative; overflow:hidden`），
      `List`、`LoadingRows`、`EmptyConversation` 放入盒内；`List` 仍是唯一纵向滚动。
- [x] 1.2 `conversation.tsx`：盒顶新增 `conversation-top-collar`（12px，3×4px 渐隐，
      `alpha(color.background, 0.55/0.30/0.12)`，`pointerEvents:"none"`，`zIndex.sticky`），
      仅 `overflowing() && scroll().offset > 0` 时渲染。
- [x] 1.3 `conversation.tsx`：`List` 内容 `paddingTop: space["2xl"]`（24）、
      `paddingBottom: space.md`（8）；保留 `maintainVisibleContentPosition` 阈值 48。
- [x] 1.4 `web/src/ui/kit/layout/workspace-shell.tsx`：`workspace-header` 外层
      `backgroundColor: color.background` 实底；内层 `workspace-header-glass`
      保留 `color.panel` 色偏、`glassInner` 高光与 `headerBorder` 下沿（不保留
      `backdrop-filter`；见 5.4），`pointerEvents:"none"`；内容层 `position:"relative"`
      + `zIndex.content` 压在色偏层上。
- [x] 1.5 清点 `ComposerDock`：确认其仍在视口之外、在流内，不改结构；若需要只补注释。

## 2. 真实浏览器视口测试

- [x] 2.1 新增 `web/src/screens/conversation.web.test.tsx`：
      `nsh test --target web src/screens/conversation.web.test.tsx`
      在 1280 与 390 上打开长会话（`fixture=1&stress=1000`）与 `发布审批`，断言
      `conversation-viewport.top >= workspace-header.bottom - 1`；对每条 on-screen
      消息文本叶子断言 raw rect 与表头零交集（不再跳过 `clipped`）；完全在裁剪盒上方的
      overscan 叶子必须 `clipped`。
- [x] 2.2 同文件：显式断言 `conversation-viewport` 存在且其顶边不低于表头底边；
      `conversation-list` 是唯一纵向滚动；overscan 叶子 `clipped === true`。
- [x] 2.3 同文件：390 无横向溢出；短会话（`发布准备周报`）无 `composer-back-to-bottom`
      且内容贴底；只读会话保留滚动与只读徽标。
- [x] 2.4 同文件：detached 位置返回会话后锚点文本 `y` 与离开前差 ≤1px；失败横幅
      位于视口下方，历史与横幅文本都不进入表头（静态几何；动态行 `y` 补偿由
      `maintainVisibleContentPosition` 承担，证据脚本记录变化前后状态）。

## 3. TUI 与键盘

- [x] 3.1 新增 `web/src/screens/conversation.tui.test.tsx`：
      长会话（`stress=1000`）视口在表头下沿、dock 在视口外、列表是唯一滚动且底部
      不出现 `回到底部`；短会话不出现 `回到底部`。
- [x] 3.2 TUI：`conversation-viewport` 与 `workspace-header` 的 `layout()` 不重叠，
      `composer-dock` 在视口下方；`List` 仍是唯一滚动。
- [x] 3.3 键盘：`focusRingInset()` 通过 `focusStyle` 应用到消息操作、思考/工具组
      `CollapsibleTrigger`、附件下载/重试、命令卡展开/复制的 `Button`/`IconButton`/
      `CollapsibleTrigger`；`geometry.json` 的 `focusRing` 段在附件下载按钮上断言 computed
      `outline-offset: -2px`（base 0px），并直接量按钮水平中点顶部 2px 行的环像素
      （after 81 vs blur 32；base 中点 45 vs 45，无顶部笔画），附 `focus-ring-top-*` 截图。
- [x] 3.4 相关 TUI 套件通过：`App.tui.test.tsx` 16/16、`src/embed/chat-view.tui.test.tsx`
      11/11、`src/screens/conversation.tui.test.tsx` 3/3（与另一并行任务的全量 TUI 冲突，
      未抢占式跑全量；本改动触及的三套件均绿）。

## 4. 证据与门禁

- [x] 4.1 证据截图：`conversation.web.test.tsx` 产出只读会话 390 截图；
      `scripts/conversation-clipping-evidence.mjs` 产出 390/1280 的 `scrollTop=236`、
      `max`、短会话、键盘焦点与表头带截图（before/after 两套）。
- [x] 4.2 `scripts/conversation-clipping-evidence.mjs`：驱动 Playwright 生成
      `openspec/changes/keel-conversation-clipping/evidence/geometry.json`，对
      **on-screen 消息文本叶子**断言 raw rect ∩ 表头 rect = ∅；overscan 叶子单独报告
      raw/painted 计数；焦点环做像素断言。脚本自起/关闭 loopback 服务，`lsof` 进报告。
- [x] 4.3 `openspec validate keel-conversation-clipping --strict` 通过。
- [x] 4.4 `nsh check`（web）0 错；`node scripts/ui-alignment.mjs --self-test` 与
      `--web web` 通过。`node scripts/kit-imports.mjs --web web` 仍有 4 条与本次无关的
      既有违规（`attachment-row.tsx`、`books/groups.tsx`、`system-bar.harness.tsx`、
      `kit/components/styles.tsx`；在 base `4c20f065` 上同样 4 条，本次改动文件 0 条）。
- [x] 4.5 报告记录每条门禁的原始输出；UNCOVERED=0（每个改动文件都有对应证据）。

## 5. 独立复核跟进（PR #115）

- [x] 5.1 中央 web 测试不再 `if (box.clipped) continue`：`expectNoHeaderBleed` 对
      on-screen 叶子断言 raw rect 与表头零交集；overscan（完全在裁剪盒上方）叶子必须
      `clipped`。新增 `发布审批` 滚到底用例：base 量到 `附件没有 fileId…` `y=95..107`
      穿过表头下沿、head `y=103..115` 通过。
      base 上 7 条的失败原因分开计：1 条（发布审批滚到底）是 bleed 断言；3 条
      （1280 长会话、390 长会话、返回会话）是缺 `conversation-viewport`；2 条
      （短会话、失败横幅）是 `viewport` layout 为 null；1 条（只读）是缺只读徽标。
      不把 7/7 都算作 bleed。
- [x] 5.2 `measureFocusRing` 以附件下载按钮为靶，断言 `outline-offset: -2px` 与顶部
      2px band 的环像素；base offset 0 → fail，head -2 + 环像素 → pass。
- [x] 5.3 列表 `paddingBottom` 16 → 8：max 滚动时把最上方可见行下移 8px，`发布审批`
      底部不再有可见行跨过 96px 裁剪线；`scrollTop=236` 仍由 `paddingTop:24` 保证。
- [x] 5.4 移除表头 `backdrop-filter`（实底之上无可模糊内容）；保留 tint/highlight。
