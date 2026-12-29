# Proposal: keel-ui-composition (#717)

> Owner 2026-12-29（issue #717 原文）：页面必须由「组合组件（Keel-Weight）」搭建；
> 每个组合组件有显式状态机；ComponentsPreview 展示每个组合组件的全部状态与模拟数据绑定；
> 布局 Layout 归 NSH-Solid-Glass 官方 Shell/路由/响应式基础。

## Why

- 现有屏幕 137 个、`signal(` 调用 229 处，状态散落在屏幕组件与 `store.ts`，没有
  「原子组件 → 组合组件 → Page-Content」层级约束。
- ComponentsPreview 只有 3 个页面/复合条目，其余 UNCOVERED（#464/#361）。
- Owner 反馈「各种组合组件和流程巨难用」「必须用状态机来管理这些界面的状态」。

## Grammar（Owner 原文）

```
Keel-Weight = NSH-Solid-Glass-Component + NSH-Solid-Glass-Component|Keel-Weight
Keel-Page-Content = Keel-Weight + Keel-Weight|NSH-Solid-Glass-Component
```

即：一个页面/图层的内容只能是 Weight（或 Weight 与 sg 原子组件的组合），不能出现游离的
零散组件或游离状态机。布局（Shell/路由/响应式）使用 sg 官方基础（AppShell / NativeShell /
UnifiedShell 及布局原语），Keel 侧不自造布局。

## What Changes

1. **ui-composition spec**（新增 capability）：Weight 语法、状态机契约（states/events/
   transitions；单一纯模块，组件只消费状态与事件）、Page-Content 组装规则、违规判定与门禁。
2. **全应用拆解**：按域把全部页面拆成 Weight / Page-Content（workspace 导航与聊天、settings、
   board、books/identity/teams/records/plugins、embed）。每个 Weight 产出：
   - 纯状态机模块（`web/src/data/*` 或 `web/src/weights/<name>/machine.ts`）+ 单测；
   - 组件实现（`web/src/weights/<Name>.tsx`，仅用 sg 原子组件或子 Weight 组装）；
   - 状态矩阵（每个状态的真实 UI 变体）。
3. **ComponentsPreview 全状态面板**：`web/kit/ComponentsPreview.tsx` 使用 sg `PreviewPanel`
   展示所有 Weight 的每个状态，带模拟数据绑定（真实 fixture，不伪造）；页面/复合覆盖清单
   `web/kit/preview/pages-coverage.md` 全部有 preview entry 或明确 UNCOVERED=0。
4. **违规检测**：新增静态门禁 `scripts/ui-composition-lint.mjs`（扫描 `web/src/screens` 与
   `web/src/weights`：屏幕里出现散落 sg 原子组件拼装/裸 signal 状态而没有对应 Weight 时
   报告；存量 baseline ratchet，与 `scripts/ui-doctrine-lint.mjs` 同形态）。
5. **布局归 sg**：Shell/路由/响应式布局沿用 sg 官方；布局缺口开 jixoai/nsh-solid-glass
   issue/PR（会话 `sess_c254ed9a-7011-4725-b9ad-91f074abb92f`），不在 Keel 自造。

## Capabilities

### New Capabilities

- `ui-composition`: Weight / Page-Content 语法、状态机契约、预览全状态与门禁。
