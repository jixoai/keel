# UI 字段控件对齐标准

> 本文件是 keel 字段控件的高度、外壳与对齐唯一标准。改 `web/src/ui/kit/components/**`
> 或写表单前先读；`scripts/ui-alignment.mjs` 把偏离做成门禁（CI 与 `scripts/kit-gate.sh`）。
> 变更来源：`openspec/changes/archive/2026-12-07-keel-ui-alignment`。

## 1. 单位高度阶梯

唯一高度来源是 `web/src/ui/kit/components/styles.tsx` 的 `controlHeight(size)`：

| size | 高度 | 用途 |
|---|---:|---|
| `sm` | 24px | dense chrome：菜单行、图标按钮、紧凑工具条 |
| `default` | 28px | kit 的默认密度；不属于表单字段 |
| `lg` | 32px | 较大的 dense 控件 |
| `field` | 34px | **表单 / 字段控件**：Input、Select、Combobox、InputGroup、Segmented |
| touch | 44px | 手机触屏下限，只能经 `fieldHeight()` / `fieldHeightProp()` / `touchStyle()` 进入 |

- `controlFieldHeight(size, height)` 是组件内部的解析器：显式 `height`（触屏）优先，
  否则回落到 `size` 阶梯。`Combobox`、`Segmented` 等新组件都用它。
- 页面和 kit 组件都不得再写 24/26/28/30/32/34/44 这类控制高度字面量。
- 复合控件只有一个外壳高度：外壳 34px 时，内部输入的内容盒是 32px
  （34 − 上下各 1px 边框），由 `controlFieldHeight(...) - 2` 派生，不再写 30/28。

## 2. 一个复合字段，一个外壳

### Field / FieldGroup

- `Field` 负责 label → control → hint/error 的垂直节奏；`FieldGroup` 只负责 Field 间距。
- 字段内**不要**用数字 `marginTop` / `paddingTop` / `top` 去“顶”基线。
  对齐靠控件固定高度 + `alignItems: "center"` + token gap。
- `position: "absolute" | "fixed" | "sticky"` 的 `top` 是定位，不是对齐补丁；lint 不拦它。

### InputGroup

- 外层 `InputGroup` 画唯一的填充、边框与 focus ring；内部 `InputGroupInput` 透明、
  无边框、无自己的 focus ring。
- 直接子节点只能是：
  `InputGroupInput`、`InputGroupTextarea`、`InputGroupAddon`、`InputGroupButton`、
  `InputGroupText`。
- 不要直接塞完整的 `Input` / `Select` / `Combobox`：那会叠出第二套外壳。
- 需要前置/后置控件时用 `InputGroupAddon` 包住，而不是把控件当兄弟节点摆进去。

### Combobox

- Combobox 的外层 `style` 是唯一外壳（填充、边框、focus ring、34px 高度）；
  原生输入在 `inputStyle` 里透明、无边框、`height = shell − 2`。
- `prefix` / `suffix` / 原生 chevron 都在同一个外壳内；prefix 里的 `Select` 必须
  `variant="ghost"`（无填充、无边框、无 radius、无自己的 focus ring），由外壳的
  `focusWithinStyle` 承担唯一焦点环。
- 不要给 Combobox 内部再套一个完整 `Select`/`Input`；需要复合输入时复用
  `InputGroup` 的词汇。

### Segmented

- 托盘高度 = `controlFieldHeight(size, height)`；1px 边用 inset `box-shadow` 画，
  不占布局高度。
- 选项没有自己的数值高度：`alignSelf: "stretch"` 撑满托盘。
- 宽度二选一，禁止“全宽托盘 + 内容宽选项”留空尾：
  - 默认：托盘内容宽（`alignSelf: "flex-start"`）；
  - `fullWidth`：托盘 `stretch`，每个选项 `flexGrow: 1, flexBasis: 0`。
- 文本单行 + `textOverflow: "ellipsis"`，窄列不换行、不溢出。

## 3. 左边缘与中心轴

凭据控件的实测结论：

- label、Segmented、下排复合控件的**左边缘本来已对齐**，不要加 margin 去“修左对齐”。
- 真正的问题是 34 / 30 / 24 / 28 四套高度、下排双层边框、prefix 顶对齐而输入居中、
  chevron 浮在内框外。
- 修复方式是统一 `field` 高度、单一外壳、`alignItems: "center"` 与一条垂直中心轴；
  不是继续加偏移。

## 4. 触屏例外

44px 只允许通过现有 helper 进入：

```tsx
import { fieldHeight, fieldHeightProp, touchStyle } from "./books/common";

<Input size="field" height={fieldHeightProp()} />
<Select size="field" height={fieldHeightProp()} />
<InputGroup size="field" height={fieldHeightProp()} />
<Segmented size="field" height={fieldHeight()} />
<Button style={touchStyle()} />
```

`fieldHeight()` 返回 34（桌面）/ 44（≤767），`fieldHeightProp()` 返回 `undefined`（桌面）
/ 44（触屏），`touchStyle()` 返回同样的高度样式。页面不得手写 `height: 44`。

## 5. Dense 例外

`sm` / `default` / `lg` 只用于 dense chrome：菜单行、命令面板、图标按钮、表格工具条、
紧凑筛选条。表单字段（`<Field>` 内）一律 `size="field"`；Segmented 在 dense 工具条里
显式 `size="sm"`，不靠默认值猜。

## 6. Lint 规则与豁免

```bash
node scripts/ui-alignment.mjs --self-test
node scripts/ui-alignment.mjs --web web
```

| rule | 拦截内容 |
|---|---|
| `no-raw-field-height` | Input/Select/Combobox/InputGroup/Segmented 上的数字 `height`/`minHeight`（含 style 对象） |
| `segmented-size` | `<Segmented>` 未显式传 `size` |
| `combobox-size` | `<Combobox>` 未显式传 `size` |
| `field-control-size` | `<Field>` 内 Input/Select/Combobox/InputGroup 使用 `sm/default/lg` |
| `field-manual-offset` | `<Field>` 内用数字 `marginTop`/`paddingTop`/`top` 做垂直对齐（absolute/fixed/sticky 的 `top` 除外） |
| `no-nested-field-chrome` | InputGroup/Combobox 内再出现完整 Input/Select/Combobox/InputGroup（`Select variant="ghost"` 例外） |
| `input-group-composition` | InputGroup 直接子节点超出 group 词汇 |

- 扫描面：`web/src/screens/**`、`web/App.tsx`、`web/src/ui/kit/components/**`。
  kit 只跑 `no-raw-field-height` 与 `no-nested-field-chrome`；`styles.tsx` 是唯一令牌源，
  不扫；测试（`*.test.*`/`*.spec.*`）、harness（`*.harness.tsx`、`harness.tsx`、
  `harness-*.tsx`）与 fixture（`*.fixture.tsx`）不扫。
- 历史合法用法用**行内豁免**，必须写理由：

```tsx
{/* ui-alignment: allow-field-control-size 这是一个 legacy dense 工具条，待单独迁移 */}
<Select size="sm" />
```

```tsx
<Select size="sm" /> {/* ui-alignment: allow-field-control-size legacy dense 工具条 */}
```

豁免写在违规行或上一行；没有理由的豁免本身会以 `exemption-without-reason` 失败。
不要用大范围豁免掩盖误报：先修规则精度。

## 7. 新增字段控件 checklist

1. 高度只从 `controlHeight(size)` / `controlFieldHeight(size, height)` 派生。
2. 新组件接受 `size?: ControlSize`；表单场景显式 `size="field"`。
3. 触屏 44 只经 `fieldHeight()` / `fieldHeightProp()` / `touchStyle()`。
4. 复合控件只画一个外壳；内部控件透明、无边框、无自己的 focus ring。
5. 文本、图标、chevron 用 `alignItems: "center"` + 单行 `lineHeight` 对齐中心轴。
6. 在 `<Field>` 内不写数字 `marginTop`/`paddingTop`/`top`。
7. 加 TUI 结构断言（单一外壳、中心轴）与浏览器几何断言（同高、同 top/bottom）。
8. 跑 `node scripts/ui-alignment.mjs --self-test` 与 `--web web`，并跑相关 `nsh test --target tui`。
