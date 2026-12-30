// The gallery's manifest: one entry per item of the kit spec (proposal §1's
// component list and §2's layout blocks), the group it is rendered in, and the
// demo each state passes.
//
// Two consumers read this file:
//   - KitGallery.tsx renders exactly these entries;
//   - web/kit/gen-registry.mjs parses the `name: "<Name>"` and `aliases: [...]`
//     lines here as the coverage list (keep one entry per block, and do not
//     rename those two keys). A name with no export in web/src/ui/kit renders
//     as a "missing: <name>" card and fails the gate.
//
// Recipes follow the kit's own shapes — shadcn/ui composition, never invented
// data props: composite pieces get their sub-components through `compose`, which
// KitGallery resolves against the same generated registry (a sub-component that
// has not landed renders as "missing child: <Name>" instead of breaking the
// build). The kit's `harness-*.tsx` files are the usage reference.
import { Text, View, type JSX } from "nsh";
import { createNavStack, NavPage, PageHeader } from "../src/ui/kit";
import { alpha, color, radius, space, typeScale, weight } from "../src/ui/kit/tokens";

// sg NavStack owns its routes in a `createNavStack` state (no initialRoutes prop).
const demoNavState = createNavStack<string>(["工作区", "任务详情"]);
const demoNavRoot = createNavStack<string>(["工作区"]);

export type KitGroupId = "base" | "form" | "container" | "overlay" | "layout" | "block";

export const PREVIEW_STATES = ["default", "loading", "empty", "error", "permission-denied", "disabled", "expired", "success", "press"] as const;
export type KitStateId = typeof PREVIEW_STATES[number];
export type KitState = { id: KitStateId; props?: Record<string, unknown> };

/** A component the gallery renders dynamically (see the generated registry). */
export type KitNode = (props: any) => any;

/** Sub-components for a composite demo, resolved by name at render time. */
export type KitCompose = (need: (name: string) => KitNode) => Record<string, unknown>;

export type KitEntry = {
  /** The export the gallery looks for in web/src/ui/kit. */
  name: string;
  /** Other exports that satisfy this line (e.g. the compound group of Resizable). */
  aliases?: string[];
  group: KitGroupId;
  /** Props every state shares (the demo content). */
  base?: Record<string, unknown>;
  /** Composition for composite pieces: the sub-components as props. */
  compose?: KitCompose;
  /** A full-row card: the layout blocks decide by their own width, so a narrow
   * card would hide their real (wide) form behind an auto-collapse. */
  wide?: boolean;
  /** The states rendered for this entry; the default is default/disabled/error. */
  states?: KitState[];
  /** One line under the title: what this entry is for. */
  note?: string;
};

export const KIT_GROUPS: ReadonlyArray<{ id: KitGroupId; label: string }> = [
  { id: "base", label: "C1 · 基础件" },
  { id: "form", label: "C2 · 表单件" },
  { id: "container", label: "C3 · 容器件" },
  { id: "overlay", label: "C4 · 浮层与导航" },
  { id: "layout", label: "C5 · 布局原语" },
  { id: "block", label: "L · 布局块" },
];

const text = (value: string) => <Text style={{ color: color.foreground }}>{` ${value} `}</Text>;

const demoHeading = (value: string) => <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{value}</Text>;
/** sg MenuItem custom children: the caller owns the row content, so the ink
 * must be the popover token (nsh's default Text ink is black, unreadable on the
 * dark glass popup). */
const menuText = (value: string) => <Text style={{ color: color.popoverForeground }}>{value}</Text>;
const demoMuted = (value: string) => <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{value}</Text>;
const demoConversation = () => (
  <View style={{ gap: space.md }}>
    <View style={{ alignSelf: "flex-end", maxWidth: 280, padding: space.md, borderRadius: radius.lg, backgroundColor: color.primary }}>
      <Text style={{ fontSize: typeScale.sm, color: color.primaryForeground }}>Select 弹层锚定修好了吗？</Text>
    </View>
    <View style={{ alignSelf: "flex-start", maxWidth: 360, padding: space.md, borderRadius: radius.lg, borderWidth: 1, borderColor: alpha(color.border, 0.8), backgroundColor: color.card }}>
      <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>已经用三 Player 架构校准，并可在 Presentation World 检查全部变体。</Text>
    </View>
  </View>
);
const demoStatusRail = () => (
  <View style={{ padding: space.md, gap: space.xs }}>
    {demoHeading("运行中")}
    {demoMuted("3 个工作项 · 2 个待确认")}
  </View>
);
const demoComposer = () => (
  <View style={{ padding: space.md, gap: space.xs }}>
    {demoMuted("回复消息…")}
    <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.primary }}>发送 ↵</Text>
  </View>
);

/** default / disabled / error — the three states every kit component owes. */
const TRIO: KitState[] = [
  { id: "default" },
  { id: "disabled", props: { disabled: true } },
  { id: "error", props: { error: "示例错误", invalid: true } },
];

/** Text/choice controls whose sg surface paints an error edge but has no error
 * text row in the component itself (FormField renders the message). */
const TRIO_EDGE: KitState[] = [
  { id: "default" },
  { id: "disabled", props: { disabled: true } },
  { id: "error", props: { invalid: true } },
];

/** Display pieces have no disabled state: the second cell is empty. */
const defaultThenEmpty = (empty: Record<string, unknown>): KitState[] => [
  { id: "default" },
  { id: "empty", props: empty },
];

/** Window-layer pieces (NSH presents them over the whole window): the gallery
 * keeps them closed and still registers their three state cells. */
const closedStates = (extra: Record<string, unknown>): KitState[] => [
  { id: "default" },
  { id: "disabled", props: { open: false, ...extra } },
  { id: "error", props: { open: false, ...extra } },
];

export const KIT_MANIFEST: KitEntry[] = [
  // C1 · 基础件
  {
    name: "Button",
    group: "base",
    base: { label: "按钮" },
    states: TRIO,
  },
  {
    name: "Badge",
    group: "base",
    base: { label: "徽标" },
    states: [
      { id: "default" },
      { id: "disabled", props: { onPress: () => {}, disabled: true } },
      { id: "empty", props: { label: "", children: null } },
    ],
  },
  {
    name: "Separator",
    group: "base",
    base: { label: "分隔" },
    states: defaultThenEmpty({ label: "" }),
  },
  {
    name: "Kbd",
    group: "base",
    base: { keys: ["⌘", "K"] },
    states: defaultThenEmpty({ keys: [] }),
  },
  {
    name: "Spinner",
    group: "base",
    base: { size: "lg" },
    states: defaultThenEmpty({ size: "sm" }),
  },
  {
    name: "Avatar",
    group: "base",
    base: { name: "Keel" },
    states: defaultThenEmpty({ name: "" }),
  },
  {
    name: "Skeleton",
    group: "base",
    base: { width: 160, height: 14, lines: 2 },
    states: defaultThenEmpty({ width: 0, height: 0 }),
  },
  {
    name: "Progress",
    group: "base",
    base: { value: 0.4 },
    states: [
      { id: "default" },
      { id: "error", props: { value: 1 } },
      { id: "empty", props: { value: 0 } },
    ],
    note: "进度条：sg 凹槽轨道 + ink 指示条；value 仍按调用方的 0–1 分数传入。",
  },

  // C2 · 表单件
  {
    name: "Input",
    group: "form",
    base: { placeholder: "示例输入", defaultValue: "示例", accessibilityLabel: "示例输入" },
    states: TRIO_EDGE,
  },
  {
    name: "Textarea",
    group: "form",
    base: { placeholder: "示例文本", defaultValue: "示例文本", rows: 3, accessibilityLabel: "示例文本" },
    states: TRIO_EDGE,
  },
  {
    name: "InputGroup",
    wide: true,
    group: "form",
    base: { orientation: "stacked" },
    compose: (need) => {
      const Input = need("InputGroupInput");
      const Addon = need("InputGroupAddon");
      const AddonText = need("InputGroupText");
      const Button = need("InputGroupButton");
      const Textarea = need("InputGroupTextarea");
      return {
        children: (
          <>
            <Addon align="block-start">
              <AddonText>https://</AddonText>
            </Addon>
            <Input value="api.example.test" onChange={() => {}} placeholder="api.example.test" accessibilityLabel="API 地址" />
            <Textarea value="" onChange={() => {}} placeholder="说明（可选）" accessibilityLabel="说明" />
            <Addon align="block-end">
              <Button icon="search" label="检查" variant="ghost" />
              <AddonText>最多 200 字</AddonText>
            </Addon>
          </>
        ),
      };
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { children: null } },
    ],
    note: "输入组（sg InputGroup）：orientation inline 为 36pt 单行框，stacked 为 composer 框；输入严格受控，按钮为图标按钮。",
  },
  {
    name: "NumberInput",
    group: "form",
    base: { value: 3, onChange: () => {}, min: 0, max: 10, step: 1, label: "数量" },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { value: null } },
    ],
    note: "数字字段（sg 直出）：一个 36pt 框内减号/数字/加号，min/max/step 与禁用/空态；sg 无 invalid/placeholder（表单错误文字由外层 Field 呈现）。",
  },
  {
    name: "PasswordInput",
    group: "form",
    // The preview page renders without a change handler; a controlled value
    // makes the masked text (not the placeholder) visible in every variant.
    base: { value: "keel-2026", placeholder: "输入密码", accessibilityLabel: "密码", labels: { reveal: "显示密码", hide: "隐藏密码" } },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "error", props: { invalid: true, error: "密码太短" } },
      { id: "empty", props: { value: "" } },
    ],
    note: "密码字段（sg PasswordInput）：掩码控件 + 显隐眼睛；reveal 为组件自身状态，invalid/error/disabled 与空态。",
  },
  {
    name: "Status",
    group: "base",
    base: { label: "运行中", tone: "ok", detail: "刚刚检查" },
    states: [
      { id: "default" },
      { id: "loading", props: { tone: "busy", label: "同步中" } },
      { id: "empty", props: { label: "" } },
    ],
    note: "状态标记（sg Status）：装饰圆点 + 标签 + 可选 detail，role=status；ok/warn/bad/muted/busy。",
  },
  {
    name: "ButtonGroup",
    group: "base",
    base: { children: text("上一项 · 下一项"), accessibilityLabel: "分页操作" },
    states: defaultThenEmpty({ children: null }),
  },
  {
    name: "ToastViewport",
    group: "overlay",
    base: { toasts: [{ id: "preview-toast", title: "已保存", tone: "success" }] },
    states: defaultThenEmpty({ toasts: [] }),
  },
  {
    name: "ComposerSurface",
    group: "container",
    base: { children: text("输入内容") },
    states: defaultThenEmpty({ children: null }),
  },
  {
    name: "FieldGroup",
    group: "form",
    base: { children: text("字段组") },
    states: defaultThenEmpty({ children: null }),
  },
  {
    name: "Segmented",
    group: "form",
    base: {
      items: [
        { id: "one", label: "选项一" },
        { id: "two", label: "选项二" },
      ],
      value: "one",
      onChange: () => {},
    },
    states: [
      { id: "default" },
      {
        id: "disabled",
        props: {
          items: [
            { id: "one", label: "选项一", disabled: true },
            { id: "two", label: "选项二", disabled: true },
          ],
        },
      },
      {
        id: "empty",
        props: {
          items: [{ id: "one", label: "仅一项", count: 3 }],
          value: "one",
        },
      },
    ],
  },
  {
    name: "Label",
    group: "form",
    base: { label: "示例标签", required: true },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "error", props: { invalid: true } },
    ],
  },
  {
    name: "Field",
    group: "form",
    base: { label: "字段", hint: "辅助说明", children: text("示例控件") },
    note: "表单字段（sg FormField）：标签/必填/说明/错误/禁用；sg 为纵向布局，横向行改由控件自己的行承担。",
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "error", props: { error: "必填字段" } },
    ],
  },
  {
    name: "Switch",
    group: "form",
    base: { label: "开关", checked: false, onChange: () => {} },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "error", props: { checked: true } },
    ],
    note: "开关行（sg Switch）：标签+详情+右侧 34×20 轨道；sg 无 error/尺寸变体，error 格展示选中态。",
  },
  {
    name: "Checkbox",
    group: "form",
    base: { label: "复选", checked: false, onChange: () => {} },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "error", props: { checked: true } },
    ],
    note: "复选行（sg Checkbox）：17pt 指示器+标签+详情；sg 无 error，error 格展示选中态。",
  },
  {
    name: "Toggle",
    group: "form",
    base: { label: "加粗" },
    states: [
      { id: "default" },
      { id: "press", props: { pressed: true } },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { label: "" } },
    ],
    note: "开关按钮：off / on / outline / tint / sm / lg / icon。",
  },
  {
    name: "ToggleGroup",
    group: "form",
    // Slice 2A: sg's data API (`options`, single `value`, `onChange`) replaces
    // the old child-toggle/multiple-selection shape; the kit had zero callers.
    base: {
      options: [{ value: "bold", label: "加粗" }, { value: "italic", label: "斜体" }],
      value: "bold",
      onChange: () => {},
      accessibilityLabel: "文本样式",
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { options: [], value: null } },
    ],
    note: "开关组（sg 数据 API）：单值选择、水平/垂直轴与禁用态。",
  },
  {
    name: "RadioGroup",
    group: "form",
    base: {
      options: [{ value: "a", label: "选项 A" }, { value: "b", label: "选项 B" }],
      value: "a",
      accessibilityLabel: "选项",
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "error", props: { value: "b" } },
    ],
    note: "单选组（sg RadioGroup+Radio 组合）：选项/受控值/禁用/水平垂直轴。",
  },
  {
    name: "Select",
    group: "form",
    base: {
      items: [{ value: "a", title: "选项 A" }, { value: "b", title: "选项 B" }],
      value: "a",
      onChange: () => {},
      placeholder: "请选择",
      accessibilityLabel: "选项",
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "error", props: { error: "示例错误", invalid: true } },
    ],
    note: "下拉选择（sg Select）：items 数据驱动、受控值、30/36 两档；兼具表单与浮层角色。",
  },
  {
    name: "Command",
    group: "form",
    base: {
      items: [{ id: "open", label: "打开" }, { id: "close", label: "关闭" }],
      placeholder: "输入命令…",
    },
    states: TRIO,
  },
  {
    name: "Combobox",
    group: "form",
    base: {
      items: [{ value: "a", title: "选项 A" }, { value: "b", title: "选项 B" }],
      value: ["a"],
      multiple: true,
      placeholder: "搜索…",
    },
    states: TRIO,
  },
  {
    name: "Listbox",
    group: "form",
    base: {
      items: [
        { id: "recent", label: "最近", description: "按最后活动时间排序", group: "排序" },
        { id: "unread", label: "未读", group: "排序" },
        { id: "archive", label: "归档", group: "筛选" },
      ],
      value: "recent",
      onChange: () => {},
      accessibilityLabel: "排序方式",
      testID: "listbox-demo",
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { items: [], value: null } },
    ],
    note: "列表选择（sg Listbox 数据 API）：items 数组、分区标题（group）、单一/多选、键盘钳制与空态。",
  },

  // C3 · 容器件
  {
    name: "Alert",
    group: "container",
    base: {
      title: "连接已恢复",
      description: "断线期间的事件已按顺序补齐。",
      icon: "info",
    },
    states: [
      { id: "default" },
      { id: "error", props: { variant: "destructive", icon: "alert", title: "连接失败", description: "请检查网络后重试。" } },
      { id: "empty", props: { title: "", description: "" } },
    ],
    note: "内联提示：variant 映射 sg tone（default/destructive，sg 另有 info/success/warning）。",
  },
  {
    name: "Card",
    group: "container",
    compose: (need) => {
      const Header = need("CardHeader");
      const Content = need("CardContent");
      const Footer = need("CardFooter");
      const Button = need("Button");
      return {
        children: (
          <>
            <Header title="卡片标题" description="说明行" />
            <Content>{text("卡片内容")}</Content>
            <Footer>
              <Button label="确认" />
            </Footer>
          </>
        ),
      };
    },
    // A "press" cell is the live proof of Card's interactive API (onPress +
    // hover/active faces): the gallery is the only packaged page that renders
    // it, so the motion evidence can measure its transition without inventing
    // a product screen. A plain container keeps `defaultThenEmpty`.
    states: [
      {
        id: "press",
        props: {
          testID: "gallery-card-press",
          onPress: () => {},
        },
      },
      ...defaultThenEmpty({ children: null }),
    ],
  },
  {
    name: "Toolbar",
    group: "container",
    base: { accessibilityLabel: "编辑器工具栏" },
    compose: (need) => {
      const Group = need("ToolbarGroup");
      const Item = need("ToolbarItem");
      const Separator = need("ToolbarSeparator");
      const Overflow = need("ToolbarOverflow");
      const Toggle = need("Toggle");
      const Button = need("Button");
      const MenuItem = need("MenuItem");
      return {
        // A function child defers the groups until the bar's provider is
        // mounted; the gallery's compose runs before any component mounts.
        children: () => (
          <>
            <Group accessibilityLabel="文本样式" priority={2}>
              <Item priority={2} testID="toolbar-bold-item" menu={<MenuItem accessibilityLabel="加粗">{menuText("加粗")}</MenuItem>}>
                <Toggle testID="toolbar-bold" label="加粗" />
              </Item>
              <Item priority={2} testID="toolbar-italic-item" menu={<MenuItem accessibilityLabel="斜体">{menuText("斜体")}</MenuItem>}>
                <Toggle testID="toolbar-italic" label="斜体" />
              </Item>
            </Group>
            <Separator />
            <Group accessibilityLabel="历史" priority={1}>
              <Item priority={1} testID="toolbar-undo-item" menu={<MenuItem accessibilityLabel="撤销">{menuText("撤销")}</MenuItem>}>
                <Button testID="toolbar-undo" label="撤销" size="sm" />
              </Item>
              <Item priority={0} testID="toolbar-redo-item" menu={<MenuItem accessibilityLabel="重做">{menuText("重做")}</MenuItem>}>
                <Button testID="toolbar-redo" label="重做" size="sm" />
              </Item>
            </Group>
            {/* No `menu`: folding it would drop the action, so the bar keeps
                it visible however narrow it gets (#466). Priority 0 makes it
                the first fold candidate the bar must refuse. */}
            <Item priority={0} testID="toolbar-ruler-item">
              <Toggle testID="toolbar-ruler" label="标尺" />
            </Item>
            <Overflow testID="toolbar-overflow" accessibilityLabel="更多操作" label="更多工具">
              <MenuItem accessibilityLabel="清空格式">{menuText("清空格式")}</MenuItem>
            </Overflow>
          </>
        ),
      };
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { children: null } },
    ],
    note: "工具条：native Toolbar + 分组/分隔线 + ToolbarItem 折叠 + ToolbarOverflow。",
  },
  {
    name: "Item",
    group: "container",
    base: {
      title: "龙骨运行时",
      description: "本地推理已启用 · 2 个任务运行中",
      icon: "layers",
      selected: true,
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { title: "", description: "", icon: undefined, selected: false } },
    ],
    note: "条目行（sg Item）：可按下 role=button，标题/描述/图标/leading/trailing，选中与禁用态。",
  },
  {
    name: "ItemGroup",
    group: "container",
    compose: (need) => {
      const Group = need("ItemGroup");
      const Item = need("Item");
      const Separator = need("ItemSeparator");
      const Toggle = need("Toggle");
      const Badge = need("Badge");
      return {
        children: (
          <Group title="今日">
            <Item
              icon="layers"
              title="龙骨运行时"
              description="本地推理已启用 · 2 个任务运行中"
              trailing={<Badge label="运行中" variant="success" />}
            />
            <Separator />
            <Item
              icon="panel"
              title="工作区同步"
              description="事件日志已追平"
              trailing={<Toggle label="关注" testID="item-group-toggle" />}
            />
          </Group>
        ),
      };
    },
    states: [
      { id: "default" },
      { id: "empty", props: { children: null } },
    ],
    note: "条目列表（sg ItemGroup）：可选 muted 标题（role=header）+ Item 行 + ItemSeparator 细线。",
  },
  {
    name: "ScrollArea",
    group: "container",
    base: { maxHeight: 96, children: text("滚动内容") },
    states: defaultThenEmpty({ children: null }),
  },
  {
    name: "Collapsible",
    group: "container",
    base: {
      open: true,
      title: "折叠标题",
      description: "一行说明",
      icon: "settings",
      onOpenChange: () => {},
      children: text("折叠内容"),
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { open: true, disabled: true } },
      { id: "empty", props: { open: false } },
    ],
    note: "可折叠区域（sg 数据 API）：标题/说明/图标 + 内容，收起后内容不占高度。",
  },
  {
    name: "Accordion",
    group: "container",
    // Slice 2A: sg's data API (`items`, `open`, `onOpenChange`) replaces the
    // old compound AccordionItem children; the kit had zero callers.
    base: {
      items: [
        { value: "a", title: "问题 A", content: text("答案 A") },
        { value: "b", title: "问题 B", content: text("答案 B") },
      ],
      open: ["a"],
      multiple: true,
      onOpenChange: () => {},
    },
    states: [
      { id: "default" },
      { id: "empty", props: { items: [], open: [] } },
    ],
    note: "手风琴（sg 数据 API）：问题/答案列表、单开/多开与原生展开动画。",
  },
  {
    name: "Tabs",
    group: "container",
    base: {
      accessibilityLabel: "标签",
      value: "a",
      onChange: () => {},
      items: [
        { id: "a", label: "标签 A" },
        { id: "b", label: "标签 B" },
      ],
    },
    states: [
      { id: "default" },
      { id: "empty", props: { items: [] } },
    ],
    note: "标签页（sg 数据 API）：标签列表 + 调用方按 value 渲染当前面板。",
  },
  {
    name: "Table",
    group: "container",
    compose: (need) => {
      const HeaderRow = need("TableHeaderRow");
      const Th = need("Th");
      const Body = need("TableBody");
      const BodyRow = need("TableBodyRow");
      const Td = need("Td");
      const Caption = need("TableCaption");
      const Footer = need("TableFooter");
      return {
        children: (
          <>
              <HeaderRow>
                <>
                  <Th>{text("会话")}</Th>
                  <Th>{text("状态")}</Th>
                </>
              </HeaderRow>
              <Body>
                <BodyRow>
                  <>
                    <Td>{text("发布周报")}</Td>
                    <Td>{text("完成")}</Td>
                  </>
                </BodyRow>
              </Body>
              <Footer>{text("共 1 条记录")}</Footer>
              <Caption>{text("最近运行记录")}</Caption>
          </>
        ),
      };
    },
    states: defaultThenEmpty({ children: null }),
    note: "数据表格：表头、内容行、页脚与说明。",
  },

  // C4 · 浮层与导航
  {
    name: "Dialog",
    group: "overlay",
    base: { open: false, title: "对话框", description: "说明文字", children: text("对话框内容") },
    states: closedStates({}),
    note: "对话框：主画布卡片用容器层（layer=container）渲染真实组件，展示页为独立窗口层展示。",
  },
  {
    name: "AlertDialog",
    group: "overlay",
    base: {
      open: false,
      title: "删除这个会话？",
      description: "删除后无法恢复",
      confirmLabel: "删除",
      cancelLabel: "取消",
      destructive: true,
    },
    states: closedStates({}),
    note: "确认型浮层：主画布卡片用容器层（layer=container）渲染真实 AlertDialog；展示页可体验窗口层。",
  },
  {
    name: "Sheet",
    group: "overlay",
    base: { open: false, side: "right", title: "筛选", children: text("抽屉内容") },
    states: closedStates({}),
    note: "边界抽屉：主画布卡片用容器层（layer=container）渲染真实 Sheet；支持 top / bottom / left / right。",
  },
  {
    name: "Popover",
    group: "overlay",
    base: { trigger: text("气泡触发"), children: text("气泡内容") },
    states: defaultThenEmpty({ children: null }),
    note: "锚定气泡：trigger + 内容子元素。",
  },
  {
    name: "Tooltip",
    group: "overlay",
    // sg's Tooltip is the anchor form: it wraps the element it describes.
    base: { content: "保存并继续", children: text("悬停或聚焦查看提示") },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { content: "", children: null } },
    ],
    note: "轻量提示气泡：锚点形式（Tooltip 包裹触发元素），sg 原生气泡。",
  },
  {
    name: "DropdownMenu",
    group: "overlay",
    base: {
      trigger: text("操作菜单"),
      // sg rows are data (`MenuAction[]`); a section heading is a plain Text
      // child and a break is `separatorBefore` (no legacy row/Label exports).
      items: [
        { id: "rename", label: "重命名" },
        { id: "delete", label: "删除", destructive: true, separatorBefore: true },
      ],
    },
    states: defaultThenEmpty({ items: [] }),
    note: "下拉菜单：trigger + MenuAction[] 行（sg 行面）。",
  },
  {
    name: "MenuSeparator",
    group: "overlay",
    base: {},
    states: [{ id: "default" }],
    note: "菜单分隔线（sg MenuSeparator）：行组之间的真实分隔，不是行的边框。",
  },
  {
    name: "ContextMenu",
    group: "overlay",
    base: {
      trigger: text("右键区域"),
      items: [{ id: "copy-path", label: "复制路径" }],
    },
    states: defaultThenEmpty({ items: [] }),
    note: "右键菜单：trigger + MenuAction[] 行（sg 行面）。",
  },
  {
    name: "Toast",
    group: "overlay",
    base: { title: "已保存", description: "模型配置", tone: "success" },
    states: [
      { id: "default" },
      { id: "error", props: { tone: "error", title: "保存失败", description: "网络不可达" } },
      { id: "empty", props: { title: "", description: "" } },
    ],
    note: "sg 提示条：success / info / warning / error 色调与关闭入口。",
  },
  {
    name: "Empty",
    group: "overlay",
    compose: (need) => {
      const Button = need("Button");
      return {
        icon: "message",
        title: "还没有消息",
        description: "发送一条消息，Keel 会在这里开始工作。",
        action: <Button label="新建会话" />,
      };
    },
    states: defaultThenEmpty({ title: "", description: "", action: null }),
  },
  {
    name: "Breadcrumb",
    group: "overlay",
    base: {
      accessibilityLabel: "面包屑",
      items: [
        { label: "首页", onPress: () => {} },
        { label: "组件" },
        { label: "设置" },
      ],
    },
    states: [
      { id: "default" },
      { id: "empty", props: { items: [] } },
    ],
    note: "层级路径（sg 数据 API）：items 列表，最后一项是当前页。",
  },
  {
    name: "Link",
    group: "overlay",
    base: { href: "https://keel.dev/docs", onPress: () => {}, label: "文档" },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { label: "" } },
    ],
    note: "sg 文本链接：default / muted / brand 墨色、current 与禁用态。",
  },
  {
    name: "NavStack",
    group: "overlay",
    base: {
      state: demoNavState,
      style: { height: 220, borderWidth: 1, borderColor: color.border, borderRadius: radius.lg, borderCurve: "continuous", overflow: "hidden" },
      // sg NavStack renders its children callback at the runtime, so the demo
      // supplies the page + explicit sg PageHeader header directly (no compose
      // child relation is needed for a direct re-export).
      children: (route: string) => (
        <NavPage header={<PageHeader title={route} description={route === "工作区" ? "选择一项任务查看详情。" : `当前页面：${route}`} />}>
          <View style={{ padding: space.lg }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              {route === "工作区" ? "选择一项任务查看详情。" : `当前页面：${route}`}
            </Text>
          </View>
        </NavPage>
      ),
    },
    states: [
      { id: "default" },
      { id: "empty", props: { state: demoNavRoot } },
    ],
    note: "页面导航栈（sg NavStack/NavPage + PageHeader）：state=createNavStack 路由栈，页面显式传 header。",
  },
  {
    name: "NavPage",
    group: "overlay",
    base: {
      header: <PageHeader title="页面标题" description="页面说明" eyebrow="概览" />,
      children: text("页面内容"),
    },
    states: [
      { id: "default" },
      { id: "empty", props: { header: undefined, children: null } },
    ],
    note: "导航页（sg NavPage）：桌面/Web 由调用方传 header（sg PageHeader），内容区由页面拥有。",
  },
  {
    name: "PageHeader",
    group: "overlay",
    wide: true,
    base: {
      eyebrow: "概览",
      title: "发布流水线",
      description: "每次运行、产物与审批都在一处。",
      actions: text("查看日志"),
    },
    states: [
      { id: "default" },
      { id: "empty", props: { title: "", description: "", eyebrow: undefined, actions: undefined } },
    ],
    note: "页头（sg PageHeader）：eyebrow/标题/说明/leading/actions，容器低于 520pt 时 actions 换行到标题下方。",
  },
  {
    name: "Pagination",
    group: "overlay",
    // Slice 2A: sg's data API (`page`, `pageCount`, `onPageChange`,
    // `previousLabel`, `nextLabel`) replaces the old compound pager; the kit
    // had zero callers.
    base: { page: 3, pageCount: 12, previousLabel: "上一页", nextLabel: "下一页", onPageChange: () => {} },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { page: 1, pageCount: 1 } },
    ],
    note: "sg 分页导航：当前页实心、其余清玻璃，省略号折叠远端页。",
  },

  // C5 · 布局原语
  {
    name: "Resizable",
    aliases: ["ResizablePanelGroup"],
    group: "layout",
    base: { axis: "horizontal", handleAccessibilityLabel: "调整面板宽度" },
    compose: (need) => {
      const Panel = need("ResizablePanel");
      // S2-C (#528): the grip + keyboard bindings are part of the resizable
      // family, classified through this composite now that the deleted
      // WorkspaceShell/Sidebar children no longer claim them.
      const Grip = need("ResizePaneGrip");
      const Bindings = need("ResizeHandleKeyBindings");
      return {
        children: (
          <>
            <Panel size={140}>{text("左面板")}</Panel>
            <Panel>
              <Grip
                handleIndex={0}
                side="start"
                label="调整面板宽度"
                value={{ min: 240, max: 560, now: 320 }}
                onReset={() => {}}
              />
              <Bindings handleIndex={0} onCommand={() => {}} />
              {text("右面板")}
            </Panel>
          </>
        ),
      };
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { children: null } },
    ],
    note: "可拖拽面板组：4px 分割条 + 16px 键盘步长。",
  },
  {
    name: "IconButton",
    group: "base",
    base: { icon: "x", label: "关闭" },
    states: TRIO,
  },
  // L · 布局块
  {
    name: "ConversationColumn",
    group: "block",
    base: {},
    compose: () => ({ children: demoConversation() }),
    states: [
      { id: "default" },
      { id: "empty", props: { draft: true } },
      { id: "error", props: { children: null } },
    ],
    note: "对话列：按窗口适配 2xl / 4xl / 6xl 内容宽度。",
  },
  {
    name: "ConversationStatusRail",
    group: "block",
    base: { variant: "inline" },
    compose: () => ({ children: demoStatusRail() }),
    note: "会话状态栏：行内 / mini 两种形态。",
    states: [
      { id: "default" },
      { id: "empty", props: { variant: "mini", label: "状态", children: null } },
      { id: "error", props: { variant: "inline", children: null } },
    ],
  },
  {
    name: "ComposerDock",
    group: "block",
    base: { backToBottomVisible: true, onBackToBottom: () => {} },
    compose: () => ({ children: demoComposer() }),
    note: "输入区停靠栏：圆角浮岛 + 回到底部按钮。",
    states: [
      { id: "default" },
      { id: "empty", props: { draft: true } },
      { id: "error", props: { children: null } },
    ],
  },
];

/** Preview renderer names only; renderer modules are resolved by gen-registry.mjs. */
