# Proposal: keel-motion-batch2

> #149「组件级共享元素动画：随时间持续打磨，每版合并一批」的第 2 批路线。
> 本 change 只登记范围与验收口径，**不实现**；批次 1 已归档于
> `openspec/changes/archive/2026-12-11-keel-motion-batch1`（PR #154 + fix-forward #164）。

## Why

批次 1 交付了 `useMotion()` 基座、按压/悬停反馈与 Dialog/AlertDialog 的统一入口，
但把三类工作留在了外面：

1. **列表增删/排序与跨元素延续**（任务卡、会话项、成员）：目前没有 FLIP/共享元素，
   增删仍会跳变——这是 #149 路线 2 的第三条，也是唯一完全没碰的组件级项。
2. **既有手写过渡的收编**：`openspec/changes/archive/2026-12-11-keel-motion-batch1/design.md`
   §D8 列出的 8 处 `transitionProperty` 字面量（switch、composer-dock、
   settings-shell、resizable、sidebar、primitives、messages、open-intelligent
   selection）都不满足 `useMotion()` 契约；侧栏的 `width` 过渡还需要先扩
   `MotionProperty`。
3. **其余覆盖层与页面级**：Popover / DropdownMenu 开合；首页↔会话、设置二级页的
   跨页延续（#149 路线 3）。`Sheet` 若上游给出 `animation` 入口，也应接到
   `overlayAnimation()`。

不做会怎样：`useMotion()` 只是「新代码的约定」，仓库里继续并存两套过渡语言；
列表增删的跳变是 #149 明确点名要消除的体验缺陷。

## What Changes

### 1. 列表增删/排序（组件级）

任务卡、会话项、成员行在增删/排序时用共享元素或 FLIP 从旧位到新位，MUST NOT 整帧
跳变；动画只走 `transform`/`opacity`，布局盒在动画结束后与直接布局一致。

### 2. 既有过渡收编（8 处）

§D8 的每一处改为 `useMotion()` 片段；侧栏 `width` 过渡要么扩展
`MotionProperty`（新增 `"width"` 并只允许折叠/展开使用），要么写进豁免表并说明
为何不能走 opacity/transform。收编后，kit 目录内 MUST NOT 再出现
`transitionProperty` 字面量（`switch.tsx` 等的例外需逐条记录）。

### 3. 其余覆盖层与页面级

- Popover / DropdownMenu 开合统一到原生入口（若 `nsh/base` 提供）。
- 页面级（首页↔会话、设置二级页）使用 NSH shared-element；这一项排在 1、2 之后。
- 无长任务验收：`PerformanceObserver` 长任务测量或等价的状态证据（批次 1 的玻璃卡
  结论已把 transform 过渡去掉，本批不重开该决定）。

## Capabilities

### Modified Capabilities

- `ui-kit`：列表增删/排序的位移契约、既有过渡收编、覆盖层入口补齐。

## Impact

- 代码：`board/task.tsx`、`session-list.tsx`、books 成员/队列行、§D8 的 8 个文件、
  `tokens.ts` 的 `MotionProperty`。
- 证据：`design/motion-evidence/batch2/`（新目录，脚本生成）。
- 不改布局/尺寸/图标/文案；不改 store/契约。

## Reference

- #149（长期路线）。
- `openspec/changes/archive/2026-12-11-keel-motion-batch1`（批次 1，含 §D8 债务表）。
