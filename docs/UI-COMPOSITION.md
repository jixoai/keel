# UI Composition — Keel-Weight 规范

> 来源：issue #717（Owner 2026-12-29）· OpenSpec change `keel-ui-composition`。
> 本文件是组合组件的唯一规范；执行门禁是 `scripts/ui-composition-lint.mjs`。
> 相关：`design/UI-V3.md`（数值/方向）、`docs/UI-ALIGNMENT.md`（字段控件几何）、
> `openspec/specs/ui-craft/spec.md`（呈现层）、`openspec/specs/ui-kit/spec.md`（原子组件）。

## 1. 语法（Owner 原文）

```
Keel-Weight       = NSH-Solid-Glass-Component + NSH-Solid-Glass-Component|Keel-Weight
Keel-Page-Content = Keel-Weight + Keel-Weight|NSH-Solid-Glass-Component
```

- **Keel-Weight** 是组合组件：由 NSH-Solid-Glass（sg）/ kit 原子组件，或其它 Weight 组装，
  且自带**一个**显式状态机。
- **Keel-Page-Content** 是页面/图层内容：由 Weight（必要时加少量 sg 原子）搭建。
- 页面里**不得**出现游离的零散组件拼装或游离状态机（`signal` 拼出来的局部状态）。
- **布局（Layout）归 NSH-Solid-Glass 官方**：Shell / 路由 / 响应式布局使用 sg 官方
  `AppShell` / `NativeShell` / `UnifiedShell` 与布局原语；Keel 侧不自造布局壳。
  缺能力走 jixoai/nsh-solid-glass issue/PR，不在 Keel 兜底。

## 2. 目录与命名

```
web/src/weights/
├── types.ts                 # WeightMachine / WeightEffect / WeightMeta 契约（本仓）
├── runtime.ts               # createWeightController / foldWeight / runWeightEffects
├── registry.ts              # weightRegistry() / weightMetaById()（读生成表）
├── registry.generated.ts    # 由 scripts/gen-weight-registry.mjs 生成，勿手改
└── <domain>/                # 一个域一个目录（如 workspace / settings / board / books）
    ├── manifest.ts          # export const domainWeights: WeightMeta[]
    ├── <weight>.machine.ts  # export const machine: WeightMachine<State, Event>
    ├── <weight>.tsx         # 组件：只组装 kit/sg 原子与子 Weight
    └── <weight>.machine.test.ts  # 表驱动状态机单测
```

- **Weight id**：`<domain>.<kebab-name>`（例如 `example.status-card`），全局唯一、稳定，
  同时作为 ComponentsPreview catalog 的 entry id 前缀。
- **文件命名**：状态机一律 `*.machine.ts`，组件 `<weight>.tsx`；manifest 固定名 `manifest.ts`。
- **状态名**：`ready` / `loading` / `empty` / `error` / `disabled` / `submitting` /
  `confirmed` / `failed` 等英文小写稳定词汇（meta 再显式映射到 sg `PreviewStateId`）。

## 3. 状态机契约

纯状态机模块（`*.machine.ts`）**只允许 `import type`**（不得 import `nsh`、kit、store 或任何值）：

```ts
// types.ts 契约
export type WeightEffect<Type extends string = string> = { readonly type: Type; readonly detail?: string };
export type WeightStep<State> = { readonly state: State; readonly effects?: readonly WeightEffect[]; readonly error?: string };
export type WeightMachine<State extends string, Event> = {
  readonly id: string;
  readonly initial: State;
  readonly states: readonly State[];            // 可枚举、包含 initial
  readonly transition: (state: State, event: Event) => WeightStep<State>;
};
```

- `transition` 必须**全量、确定**：每个 `(state, event)` 都返回 `WeightStep`。
- 被拒绝/非法事件保持原 state，并给出机器码 `error`（如 `already-submitting`、`disabled`、
  `not-submitting`）；`error` 是机器码，不是 UI 文案。
- 副作用是纯数据 `WeightEffect`，由**注入的 port** 在运行时执行；机器内不做 I/O、不读时钟、
  不调 store。组件通过 `createWeightController(machine, port)` 读取 `state()`、
  `dispatch(event)`、`error()`；组件内**不得**再声明 `signal` 或平行布尔标志。
- 单测：表驱动覆盖每个 `(state, event)`、可达性、拒绝/错误路径、meta 映射与 port 转发。

## 4. 元数据与预览注册

每个域的 `manifest.ts`：

```ts
import type { WeightMeta } from "../types";
export const domainWeights: WeightMeta[] = [
  {
    id: "example.status-card",     // <domain>.<kebab>
    domain: "example",              // 与目录名一致
    title: "StatusCard",            // 预览 catalog 标签
    states: {                       // 状态机每个 state -> sg PreviewStateId
      ready: "default", disabled: "disabled", submitting: "loading",
      confirmed: "default", failed: "error",
    },
    machine: "./status-card.machine", // 相对 manifest 的模块（导出 machine）
  },
];
```

- `states` 必须非空，且与状态机 `states` 一一对应（双向：不多不少），每个值必须是
  sg `PreviewStateId` 之一：`default` / `hover` / `focus` / `disabled` / `loading` /
  `empty` / `error`。
- 新增域后运行 `node scripts/gen-weight-registry.mjs` 重新生成
  `web/src/weights/registry.generated.ts`（提交生成文件）；`registry.ts` 的
  `weightRegistry()` / `weightRegistryForDomain()` / `weightMetaById()` 是统一入口。
- ComponentsPreview 侧（preview lane）：每个 Weight 用 `PreviewPanel` 的
  `PreviewCatalogEntry` 注册，entry id = Weight id，`states` = meta 映射出的
  PreviewStateId 集合，renderer 按 `(variantId, state)` 用真实 fixture 驱动该 Weight
  的状态机到对应 state 并渲染——不做伪造位图/假壳；未声明状态拒绝而非回退默认外观。
- 机器状态与 meta 不一致时 `weightMetaMissingStates()` 暴露缺失项，预览宿主必须显式报错。
- `registry.ts` 还导出 `weightMetaUnmapped(meta, machine)`：列出该 `WeightMeta.states`
  未映射到的机器状态（空数组 = 一致）；预览宿主与契约测试用它把「状态没配预览」变成显式失败，
  而不是静默丢一个状态。

## 5. 如何新增一个 Weight

1. 在 `web/src/weights/<domain>/` 写 `<weight>.machine.ts`（纯类型+状态表）。
2. 写 `<weight>.machine.test.ts`（表驱动 + 可达性 + 拒绝路径 + meta 映射）。
3. 写 `<weight>.tsx`：只从 `web/src/ui/kit` / `web/src/ui/solid-glass` / 其它 Weight 导入
   组件；用 `createWeightController`，不写 `signal`。
4. 在 `manifest.ts` 追加 `WeightMeta`（或新建 manifest 导出 `domainWeights`）。
5. 运行 `node scripts/gen-weight-registry.mjs` 更新 registry；`cd web && nsh check`。
6. 在 ComponentsPreview（preview lane）注册 catalog entry + renderer。
7. 跑门禁：`node scripts/ui-composition-lint.mjs --web web`（新增违例必须为 0；修复存量后
   `--update-baseline` 收紧）。

## 6. 违规判定（`scripts/ui-composition-lint.mjs`）

| 规则 | 基线化 | 判定 |
|---|---|---|
| `bare-signal` | ✅ | 屏幕（`web/src/screens/**`、`web/App.tsx`）里声明 `signal(...)` 局部状态 |
| `scattered-atoms` | ✅ | 屏幕直接渲染 ≥8 个不同 kit/sg 原子组件，且未导入任何 Weight |
| `weights-reverse-import` | ❌ | `web/src/weights/**` 导入 screen / `web/App.tsx` / `web/kit/**` |
| `weights-raw-atom-import` | ❌ | Weight 导入 `ui/primitives` 或直连 `third_party/**`（应走 `ui/solid-glass`） |
| `weight-bare-signal` | ❌ | Weight 组件（非 `runtime.ts`）声明 `signal(...)` |
| `weight-machine-impure` | ❌ | `*.machine.ts` 含值导入（只允许 `import type`） |
| `weight-meta-invalid` | ❌ | `WeightMeta` 缺字段 / id 重复或格式错 / domain 不符 / states 为空 |
| `weight-machine-missing` | ❌ | `machine` 指向的文件不存在或未导出合法 `machine` |
| `weight-state-unmapped` | ❌ | 状态机 states 与 meta.states 不一致，或映射值不是 `PreviewStateId` |
| `weight-registry-stale` | ❌ | 存在未进 `registry.generated.ts` 的 manifest（或生成文件过期） |
| `screen-weight-input` | ❌ | 屏幕直接调用 `createWeightInput(...)`（控制器输入应归属领域 state 模块 / Weight 组件） |
| `exemption-without-reason` | ❌ | `ui-composition: allow-<rule>` 标记缺理由 |

- **基线段（只降不升）**：`bare-signal` 与 `scattered-atoms` 的存量写入
  `scripts/ui-composition-baseline.json`（`file+rule+fingerprint`，fingerprint 不含行号；
  同文件同细节按源码顺序加 `-2`/`-3` 序号）。新增命中 exit 1；修复后 `--update-baseline` 收紧。
  结构规则永不进基线。
- **豁免**：行内或上一行写 `ui-composition: allow-<rule> <理由>`（理由必填，无理由本身违规）。
- **存量**：当前基线 **435 条**（`bare-signal` 409 + `scattered-atoms` 26，扫描 76 文件 =
  69 屏幕 + 7 Weight 文件，已注册 1 个 Weight）。存量由各 domain lane 逐步迁移消除，不要求一次清零。

## 7. 门禁命令

```bash
node scripts/gen-weight-registry.mjs --check
node scripts/ui-composition-lint.mjs --self-test
node scripts/ui-composition-lint.mjs --web web
node scripts/ui-composition-lint.mjs --web web --update-baseline   # 仅修复存量后收紧
node scripts/ui-composition-lint.mjs --web web --json
cd web && nsh check
```

CI：`.github/workflows/ci.yml` 的 `gates` job，紧邻 `ui-doctrine lint`（self-test 先行）。
要求 Node ≥ 26（原生剥离 TS 类型，lint 以动态 import 校验 manifest/状态机）。

## 8. 示范 Weight

`web/src/weights/example/`：`status-card.machine.ts`（5 状态 / 6 事件 / 拒绝码）、
`status-card.tsx`（仅 kit 原子 + `createWeightController`）、`status-card.machine.test.ts`
（表驱动单测）、`manifest.ts`（meta 映射）。可作为新域 Weight 的模板。
