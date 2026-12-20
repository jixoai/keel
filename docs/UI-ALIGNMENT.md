# UI 字段控件对齐标准

> 本文件是 keel 字段控件的高度、外壳与对齐唯一标准。改 `web/src/ui/kit/components/**`
> 或写表单前先读；`scripts/ui-alignment.mjs` 把偏离做成门禁（CI 与 `scripts/kit-gate.sh`）。
> 变更来源：`openspec/changes/archive/2026-12-07-keel-ui-alignment`（高度阶梯与单一外壳）、
> `openspec/changes/archive/2026-12-08-keel-credential-prefix-align`（ghost 槽位撑满
> 与三条组合 lint；issue #77）。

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
- **ghost trigger 必须显式撑满外壳**：`nsh/base` 把 Select 的 trigger 放在自己的
  band 里、对其绝对定位，因此 `alignSelf: "stretch"` **不生效**——只写它，trigger
  会按文字行（14px）落在 band 顶部，与 32px 的输入形成两套基线（issue #77）。
  kit 的 ghost 分支因此写 `height: "100%"`，并用
  `minHeight: controlFieldHeight(size, height) - 2` 保证单独使用时仍有 field 级
  按压目标。新增复合槽位时照抄这两条，不要用页面 padding 补。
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
- 判定用**像素盒子**：prefix 的按压行（`role="combobox"` 那一行，不是它的外层盒）
  与输入的 centerY 差必须是 0、高度差 ≤1px。凭据行的浏览器证据由
  `scripts/credential-align-evidence.mjs` 生成（截图 + `geometry.json`）：

  ```bash
  cd web && nsh package --target web -o /tmp/keel-credential-after
  node scripts/credential-align-evidence.mjs after
  E2E_DIST=/path/to/baseline/Keel node scripts/credential-align-evidence.mjs before
  ```

  它自己起 loopback 服务（13661–13679 的空闲端口，退出即关），不要另起常驻服务。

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

kit 侧的 helper（`web/src/ui/kit/components/styles.tsx`，change `keel-ui-hygiene`）
是触屏下限的唯一入口，页面把“是不是手机”作为布尔传给它们，不自己比较窗口宽度：

```tsx
import { touchHeightProp, touchStyle, touchTargetStyle } from "../ui/kit";

<Input size="field" height={touchHeightProp(isCompact())} />
<Button style={touchStyle(isCompact())} />
<IconButton icon="plus" label="新建会话" style={touchTargetStyle(isCompact())} />
```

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
| `combobox-prefix-ghost` | Combobox 的 `prefix` 槽里是 `Select` 但不是 `variant="ghost"`，或该 Select 自带数字 `height`/`minHeight` |
| `field-segmented-size` | `<Field>` 内的 `<Segmented>` 用了 `sm/default/lg`（表单里的托盘必须 `size="field"`） |
| `field-shell-consistency` | 同一个 `<Field>` 内多个外壳控件的触屏契约不一致：有人走 `fieldHeight()`/`fieldHeightProp()`/`touchStyle()`、有人不走 |

- `field-shell-consistency` 只报**跳过 helper** 的那些控件（它们是 44px 行里塌回 34px
  的一侧）；两个以上外壳控件才判，ghost 槽不算独立外壳。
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
6. 平台把子项绝对定位时（`nsh/base` 的 Select trigger），槽位自己写
   `height: "100%"` + ladder 派生的 `minHeight`；`alignSelf` 不解决这种情况。
7. 在 `<Field>` 内不写数字 `marginTop`/`paddingTop`/`top`；同一 Field 的外壳控件
   触屏契约必须一致。
8. 加 TUI 结构断言（单一外壳、中心轴）与浏览器几何断言：prefix 与输入的
   centerY 差 0、高度差 ≤1px，1280 与 390 各一次。
9. 跑 `node scripts/ui-alignment.mjs --self-test` 与 `--web web`，并跑相关
   `nsh test`（headless / `--target tui`；几何用例再跑 `--target web`）。

## 8. 尺寸卫生门（issue #142）

字段对齐之外，页面还不得自带尺寸数字。两道 Node 门禁（change
`keel-ui-sizing`，CI 的 `kit hygiene lint` 步骤与 `scripts/kit-gate.sh` 都跑）：

```bash
node scripts/kit-size-lint.mjs --self-test && node scripts/kit-size-lint.mjs --web web
node scripts/kit-imports.mjs --self-test && node scripts/kit-imports.mjs --web web
```

- **属性词表是推导出来的**：`scripts/kit-size-vocabulary.mjs` 从 NSH 的
  `ViewStyle`/`LayoutStyle`/`TextStyle` 类型（`web/.nsh/types`）推导每个可带数字的
  属性及其类别（dimension/spacing/font/radius/hairline），写入
  `kit-size-vocabulary.generated.mjs`（入库）；不认识的成员按 dimension 兜底（fail
  closed）。`--check` 在 CI/`kit-gate.sh` 里防止词表过期，self-test 另有一条完整性
  用例（typings 里每个数字属性都必须在表内且被扫描）。
- **转义只在键位置解码**：注释、字符串值、JSX 文本里的同名拼写是正文，不解码也
  不报；`escaped-name` 只落在对象字面量键位置（`{`/`,` 之后、`{` 开的是对象而非
  JSX 子表达式）。键位置在**原始偏移的掩码文本**（注释/字符串内容清空、偏移不移
  动）上判定：注释或字符串里的花括号、逗号是正文，不会让一个词看起来像键；模板
  字面量同理。
- **属性名写法归一化**：分词前先**解码**标识符里的 `\uXXXX`/`\u{…}`，再把
  计算键（`["height"]:`）、裸括号键（`[height]:`，绑定到同名标识符）、引号键
  （`"height":`/`'width':`）与裸名折叠成 `name:`——名字与冒号留在原位，字节长度
  与偏移不变。落在键位置、却带转义的属性名本身报 `escaped-name`（转义把真实属性
  藏起来，且解码后不一定还是尺寸角色）。
  `— follow-up: `<Text>height: 760</Text>`（正文里出现 `name: 数值`）目前会被
  尺寸规则误报，是既有精度问题，另行处理，本轮不改。
- **尺寸**：屏幕只读令牌或具名角色——`space` 阶梯、`typeScale`、`radius`、
  `iconSize`、`touchTarget`、`rowHeight`、`bandHeight`、`column`、`box`、`overlay`、
  `offset`（绝对定位的角色：tick/edge/lane…）、`tracking`（字距角色）、
  `overlayHeight`；断点是一个具名常量（`isMobile()`、`MODELS_COMPACT_MAX_WINDOW_PX`），
  不在 JSX 里比较窗口宽度。**没有数值白名单**：`width: 720`、`maxHeight={720}`、
  `maxHeight={isMobile() ? 520 : 600}`、`props.maxWidth ?? 1040`、
  `Math.max(1040, 200)`、`windowSize().width - 32`、`width: 240 * 2`、`+820`、
  `1e3`、`0x340` 一律失败——扫描读**整份文件**（注释/字符串按位清空，偏移保留），
  取尺寸属性的**整个值表达式**，表达式里任何数字都算，跨行也算。因为同一个数字
  既可能是 `overlay.form` 的值，也可能是被复制的债；只有**名字**能区分两者。
  `0`/`1`（grow/shrink、结构零）与字符串（`"100%"`）不是量级；乘法步长必须自己
  有名字（`depth * step.depth`），不能写因子数字。
- **唯一例外**是 `Skeleton`：占位条模拟被替换文字的形状，它的 `width`/`height`
  是内容的替身，不是页面选的盒子。例外只覆盖尺寸属性**落在 `<Skeleton …>` 标签
  自身属性区间内**（`<Skeleton` 之后、闭合 `>` 之前）；标签之前的尺寸、同一行其它
  组件都不豁免。
- **hairline**：`border*Width`/`outlineWidth`/`strokeWidth` 只允许 0/1/2，其余报
  `raw-hairline`。
- **圆角几何**：非零、非胶囊的 `borderRadius` 必须和 `borderCurve: "continuous"`
  在**同一个 style 对象**里（kit 用 `corners()`，屏幕直接写该属性或 spread
  `corners()`）。注释里的 `borderCurve` 不算；胶囊（`radius.pill`/9999）本来就是
  圆，不需要曲面。kit 与 screens 同一规则。
- `kit-size: allow-<rule> <理由>` 是唯一的行内豁免，理由必填。

## 9. 图标来源门（issue #143）

```bash
node scripts/kit-icon-lint.mjs --self-test && node scripts/kit-icon-lint.mjs --web web
```

- 图标只来自 `web/src/ui/icons.tsx`（`Icon` 组件）或品牌资产；页面不得内联 SVG path。
- 一个符号**单独**出现就是图标，会被拦下——同行的 `<Text>×</Text>`、跨行的
  `<Text>\n×\n</Text>`、表达式 `{'×'}`、HTML 实体 `&#x2715;`、`children="✕"`、
  `label={`${host} ↗`}` 模板字面量都算。
- 符号在文案里是正文，判据是**位置**：符号两侧都有非空字符（`引擎 → 挂载`、
  `2 × 4`、`j / ↓ 下一行`）才放行；符号在字符串首/尾（`获取密钥 ↗`、`打开 / ↗`）
  就是图标槽。`/` 分隔符不能让边缘符号过关，`⌘` 也不例外。
- `Icon` 的 `Canvas` 是装饰：`accessibilityElementsHidden` 必须打开，可访问名由
  `IconButton label` / 文案承担（`canvas-without-a11y` 规则）。
- `kit-icon: allow-<rule> <理由>` 是唯一的行内豁免，理由必填。

## 10. Provider 品牌 Logo（issue #144）

```bash
node scripts/provider-logos-evidence.mjs --self-test
```

- Provider 列表、模型卡片、Bot 模型选择器只经 `ProviderLogo`
  （`web/src/ui/provider-logo.tsx`）画厂商 mark；页面不得自行 import
  `web/assets/provider-logos/**` 或维护第二张映射。
- 品牌资产是 SVG 图片资产，不是 icon glyph：Path 留在 `web/assets/`，页面不内联；
  `kit-icon-lint` 的 `inline-svg-path` 因此无需豁免。
- 尺寸只传角色 `sm|md|lg`（16/20/26，来自 `iconSize`/`box`）；加载失败与未知
  provider 都落回同一个中性占位，盒子不变。
- 资产来源、许可与厂商商标说明见 `docs/PROVIDER-LOGOS.md`；`zcode` 的
  `app.asar` 素材因许可不明未复制。
## 11. 三栏容器 `ResizablePane`（issue #147）

```bash
nsh check                                  # web/
nsh test --target tui                      # App/kit 的既有门（含长会话守门）
nsh test src/ui/kit/layout/resizable-pane.test.tsx
node scripts/pane-resize-evidence.mjs --self-test
```

`web/src/ui/kit/layout/resizable-pane.tsx` 是可复用的导航层三栏容器（左导航 /
二级导航 / 主列 / 右扩展栏）。账簿章节栏在宽屏带（≥1280px，参考稿显示带文字标签的宽栏）是它的 `leftNav`
列；`#145` 的设置二级导航与 `#144` 的 Provider 页面复用同一个容器，不得再写
第四种栏位。**收窄后的既定契约**：章节栏只在宽屏带（≥1280）可拖拽；1025–1279
保留参考稿的 60px 紧凑栏（无握把），把宽度留给会话列。容器本身在 1025 也支持
左栏（kit gallery / 测试覆盖），是应用选择不在这里挂载它。

工作区的会话列表与状态栏留在 `WorkspaceShell` 自己的原生 split 上：NSH 0.9.0
在会话视口正上方再套一层通用 group 会让长会话 TUI 守门从 ~3s 退化到 ~36s
（本次已在 36.9s 复现；容器放在 `BooksChrome` 外层时 ~6s）。两栏因此走**同一套
kit 语义**——同一个 `ResizePaneGrip`、同一组 `resizeHandleStepPx` 命令、同一个
拖拽结束闩锁与相同的 `keel:pane:*` 键——只是宿主还是 shell 的 group。

| 项 | 值 | 来源 |
|---|---|---|
| 左导航默认 / 下限 / 上限 | 208 / 168 / 320 | `paneWidth.leftNav` |
| 二级导航默认 / 下限 / 上限 | 264 / 264 / 400 | `paneWidth.secondaryNav` |
| 右扩展栏下限 / 上限 | 240 / 560 | `paneWidth.extensionRail` |
| 右扩展栏开合比例 | 展开 45% / 上限 65% | `paneMaxRatio` |
| 二级导航上限比例 | 50% | `paneMaxRatio.secondaryNav` |
| 拖拽 | NSH 原生 group 在核内逐帧移动；绘制带只用 opacity/transform 反馈 | `useMotion()` |
| 键盘（握把聚焦） | ←/→ 16px；⇧ ←/→ 64px；⌥ ←/→ 4px；Home/End = 下限/上限；右栏方向反转（← 变宽） | `RESIZE_HANDLE_KEYBOARD_*` |
| 双击握把中心 | 恢复默认宽度并持久化（握把中心在原生 9pt 带之外：inner inset 5px） | — |
| 持久化 | 每条栏 `keel:pane:<column>-width-px`（`Storage`，web 即 localStorage）；Alpha 零兼容：不读旧的 `zcode:workspace-shell:*` | `PANE_WIDTH_STORAGE_KEYS` |
| 断点常量 | 1280 / 1024 / 768 / 390 | `PANE_BREAKPOINT_*` |
| 应用右栏门 | 严格 >1024px（1025 起）；<1280 时左栏是 60px 紧凑栏，四列下限足够，右栏按 room 夹紧 | `sidePaneFits`（App.tsx） |
| 容器自身折叠规则 | 右栏 >1024 成栏；二级导航 ≥768；左导航不消失 | `paneVisible` |

约束：

- 握把是 `role="adjustable"`，web 上映射为 ARIA 范围角色，`accessibilityValue`
  输出 `aria-valuemin/max/now`；`now` 必须是**画出来的宽度**，因此 Home/End/
  reset 的提交都按“其他栏 + 1px 分割线 + 主列 320 下限”留出的 room 夹紧。
  NSH 的原生把手同带一个范围角色（每边界两个 range 控件）——原生把手是拖拽
  目标，握把是键盘/复位/读值控件；这是 0.9.0 的已知限制，不隐藏。
- NSH 0.9.0 的 `ResizableGroupWidth` context 在首个值后冻结，shell 用自己
  `onLayout` 测到的宽度（`groupWidthPx` prop）计算 50%/65% 与 room；容器用
  `windowSize()`（它横跨整个视口）。
- 拖拽结束用非消费式闩锁（`handleDragJustEnded`）+ 自身宽度变化判断：组内被
  固定栏也会收到同一次报告，消费式闩锁会让先到的固定栏吞掉它，造成宽度不落库。
- 命中尺寸是精度控件的例外（WCAG 2.5.5）：NSH 原生带 9pt（触屏更宽），握把
  本体 8px + 两侧各 8px `hitSlop` = 24px。合计仍不到 44px；可访问路径是聚焦
  握把后的键盘操作。
- 持久化能力中性：不过 `can()`、不读服务端；断点 trip 引起的 group squeeze
  绝不写回。右栏宽度在 mount 自动折叠策略判断前先恢复（否则 trip 回来后策略
  读 45% 默认值，把右栏与会话列表一起关掉）。
- 会话列（`main`）不是拖拽目标；会话组件树原样传入。容器放在 `BooksChrome`
  外层，不进入会话视口。
- 视口 trip：跨 1280 会挂载/卸载账簿容器；分割条计数与栏宽必须回到原值
  （trip 前 3 条 → 1023 时 1 条 → 回 1280 仍 3 条）。高度断言覆盖三对：右栏对
  `workspace-shell`、会话列表对 `workspace-shell`、章节栏对 `books-shell`。
- 通用容器（gallery）的组件级 trip 受 NSH 0.9.0 残留分割条影响（1440→1023
  探针 6 → 4）；本 PR 只保证并断言集成应用路径（容器在 1280 门槛重新挂载，
  evidence 的 3→1→3）。组件级 trip 不在保证范围。
- shell 的自动折叠策略（参考值：会话 <480 关右栏、<360 收会话列表）仍在
  resize idle 与 mount 时运行。1280 下右栏 45% 默认值让会话只剩 323px，下一次
  idle 会关右栏；evidence 的 trip 先把右栏降到 240px 下限。改参考阈值是产品
  决策，不在 #147 内（已在 PR 中披露）。
- 证据：`scripts/pane-resize-evidence.mjs` 在 1280/1025/1024/768/390 拍 before/
  after；断言 overflow、每个箱体在视口内、shell 列和、三栏全高（含章节栏对
  `books-shell`）、分割条计数、每个动作后的 aria-valuenow、握把中心可点、
  章节栏/会话列表/右栏三者的中心双击复位、会话列表的拖拽+持久化+刷新恢复、
  同页 trip 回归；报告记录真实 head SHA 并内嵌长会话 TUI 守门结果
  （`openspec/changes/keel-pane-resize/evidence/index.html`）。

## 8. 外壳材质与一级导航（issue #381；S2-A NativeShell 迁移后已被取代）

> **SUPERSEDED（S2-A #528，2026-12-20）**：本节记录的是 S2-A 之前的 Keel
> 自绘材质计划（`materials.ts`/`resolveShellMaterial`）与 208px 自绘一级导航/系统栏。
> S2-A 已用 pinned sg `NativeShell` 取代系统栏与一级导航（当前行为与规范以
> `openspec/specs/app-shell/spec.md`「NativeShell 外壳材质按宿主解析」「移动端一级导航的
> tab + 更多」及 `openspec/changes/keel-s2-sg-shell/` 为准）；`materials.ts` 仅作为
> S4 前的废弃代码保留。以下内容只作历史记录，**不再是当前实现约束**。

一级导航、二级导航与系统栏/工作区 header 不再绘制不透明底色。`web/src/ui/kit/layout/materials.ts`
把宿主解析为一个显式材质计划（纯函数，单测在 `src/ui/kit/layout/materials.test.ts`）：

| 宿主 | 材质 | 使用的运行时 API |
|---|---|---|
| macOS 26+ | Liquid Glass | `ViewStyle.glassEffect` + `ViewStyle.glassTintColor` |
| macOS < 26 | Vibrancy | `macos={{ backdrop: { material: "sidebar" \| "headerView", blending: "behindWindow", state: "followsWindowActiveState" } }}`（`NSVisualEffectView`） |
| Windows 11 | Mica 家族 | 窗口 `transparent` + `backdrop: "window"`（`nsh/desktop.currentWindow().set()`）；视图级 `windows={{ backdrop: { material: "blur" } }}` 是透明窗口模糊路径 |
| Web / Linux | 无系统材质 → 渐变回退 | `backgroundImage: linear-gradient(180deg, shell-surface-from, shell-surface-to)`；不冒充玻璃 |
| 终端 | 主题平色 | `color.sidebar` / `color.background`（终端不能绘制渐变） |

约束：

- 原生宿主不声明 `backdropFilter`：原生渲染器以窗口材质代替背景模糊，会产生灰化
  （见 `web/src/ui/kit/components/styles.tsx` 的 `glassBlurFor` 说明）。
- 回退渐变的两端是主题令牌 `shell-surface-from` / `shell-surface-to`；前景与次要前景对
  两端都必须 ≥ 4.5:1（WCAG AA），由 `materials.test.ts` 直接读主题令牌测量。
- 主区仍绘制 `color.background`；材质只属于外壳表面，不铺到会话正文上。
- 二级导航（会话索引）是原生 `ResizablePanel`：nsh 0.9.0 由面板自身绘制不透明表面，因此它只承载
  材质 tint，不能采样窗口材质；真正采样系统材质的是**一级导航列表**与**系统栏/工作区 header**。
  该缺口已在规范（`openspec/changes/keel-shell-nav-material/specs/app-shell/spec.md` 的
  「原生可调整面板」场景）要求如实标注，不得声称面板为 vibrancy。
- 一级导航是 208px 带文字列表（768–1023px 为 168px 下限），分节标题 + 图标/文字行 +
  单一选中 pill；系统栏按钮收起后整列隐藏（二级导航与主区保持原位），选择持久化。
- 手机（≤767px）一级导航在底部：最多 4 项 + 「更多」；「更多」是完整长列表的
  BottomSheet，与桌面端共用 `web/src/screens/books/nav-model.ts` 的一张表。
- macOS <26 的 Vibrancy 与 Windows Mica 只能由原生宿主验证；Web 证据覆盖渐变回退，
  不在报告中声称原生 Windows 截图。
