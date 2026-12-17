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
import { alpha, color, radius, space, typeScale, weight } from "../src/ui/kit/tokens";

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
const demoMuted = (value: string) => <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{value}</Text>;
const demoNavRow = (label: string, active = false) => (
  <View style={{ paddingHorizontal: space.sm, paddingVertical: space.xs, borderRadius: radius.sm, backgroundColor: active ? alpha(color.primary, 0.14) : "transparent" }}>
    <Text style={{ fontSize: typeScale.xs, fontWeight: active ? weight.semibold : weight.regular, color: active ? color.primary : color.foreground }}>{label}</Text>
  </View>
);
const demoCard = (children: JSX.Element) => (
  <View style={{ padding: space.md, gap: space.xs, borderWidth: 1, borderColor: alpha(color.border, 0.8), borderRadius: radius.lg, backgroundColor: color.card }}>{children}</View>
);

const demoNav = () => (
  <View style={{ padding: space.md, gap: space.xs }}>
    <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.mutedForeground }}>会话</Text>
    {demoNavRow("修复 Select 弹层锚定", true)}
    {demoNavRow("复核 Presentation World")}
    {demoNavRow("更新预览构建脚本")}
  </View>
);
const demoList = () => (
  <View style={{ padding: space.md, gap: space.xs }}>
    <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.mutedForeground }}>工作项</Text>
    {demoNavRow("设计评审 · 2 个变体", true)}
    {demoNavRow("浮层结果图层 · 键盘关闭")}
    {demoNavRow("三 Player 无 iframe 画布")}
  </View>
);
const demoMain = () => (
  <View style={{ padding: space.lg, gap: space.md }}>
    <View style={{ gap: space.xxs }}>
      {demoHeading("修复 Select 弹层锚定")}
      {demoMuted("C2 · 表单件 · 2 个变体待确认")}
    </View>
    {demoCard(demoMuted("画布中的 Select 弹层已按真实锚点展开；Presentation World 展示全部变体与状态。"))}
    <View style={{ flexDirection: "row", gap: space.xs }}>
      {["#form", "#overlay"].map((tag) => <View style={{ paddingHorizontal: space.sm, paddingVertical: space.xxs, borderRadius: radius.pill, backgroundColor: alpha(color.primary, 0.12) }}><Text style={{ fontSize: typeScale.xs, color: color.primary }}>{tag}</Text></View>)}
    </View>
  </View>
);
const demoContext = () => (
  <View style={{ padding: space.md, gap: space.sm }}>
    {demoHeading("上下文")}
    {demoMuted("状态 · 进行中")}
    {demoMuted("标签 · form / overlay")}
    <View style={{ height: 1, backgroundColor: alpha(color.border, 0.8) }} />
    {demoMuted("浮层锚定已校准，关闭后焦点回到触发按钮。")}
  </View>
);
const demoHeader = () => (
  <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flex: 1 }}>
    {demoHeading("工作区")}
    {demoMuted("主区 min 320")}
  </View>
);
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
    states: defaultThenEmpty({ label: "", children: null }),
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
    base: { size: 24 },
    states: defaultThenEmpty({ size: 8 }),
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
      { id: "error", props: { value: 1, tone: "danger" } },
      { id: "empty", props: { value: 0 } },
    ],
    note: "进度条：凹槽轨道 + 实心墨面填充。",
  },

  // C2 · 表单件
  {
    name: "Input",
    group: "form",
    base: { placeholder: "示例输入", defaultValue: "示例" },
    states: TRIO,
  },
  {
    name: "Textarea",
    group: "form",
    base: { placeholder: "示例文本", defaultValue: "示例文本", rows: 3 },
    states: TRIO,
  },
  {
    name: "InputGroup",
    wide: true,
    group: "form",
    base: { accessibilityLabel: "搜索", children: text("过滤条件") },
    compose: (need) => {
      const Input = need("InputGroupInput");
      const Addon = need("InputGroupAddon");
      const AddonText = need("InputGroupText");
      const Button = need("InputGroupButton");
      const TextInput = need("InputGroupTextarea");
      return { children: <><Addon><AddonText>https://</AddonText></Addon><Input placeholder="api.example.test" /><Button label="检查" /><TextInput rows={2} placeholder="多行" /></> };
    },
    states: defaultThenEmpty({ children: null }),
  },
  {
    name: "NumberInput",
    group: "form",
    base: { defaultValue: 3, min: 0, max: 10, step: 1, placeholder: "数量", accessibilityLabel: "数量" },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "error", props: { invalid: true } },
      { id: "empty", props: { defaultValue: null, placeholder: "输入数量" } },
    ],
    note: "数字字段：min/max/step、pair/split 步进按钮与 invalid/disabled/空态。",
  },
  {
    name: "PasswordInput",
    group: "form",
    // The preview page renders without a change handler; a controlled value
    // makes the masked text (not the placeholder) visible in every variant.
    base: { value: "keel-2026", placeholder: "输入密码", accessibilityLabel: "密码" },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "error", props: { invalid: true } },
      { id: "empty", props: { value: "" } },
    ],
    note: "密码字段：InputGroup 外框 + 掩码控制 + 显隐眼睛；invalid/disabled 与空态。",
  },
  {
    name: "Status",
    group: "base",
    base: { label: "运行中", tone: "success" },
    states: [
      { id: "default" },
      { id: "empty", props: { label: "" } },
    ],
    note: "状态标记：圆点 + 单词，按 tone 着色；neutral 保持安静。",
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
    name: "TooltipText",
    group: "overlay",
    base: { label: "快捷提示" },
    states: defaultThenEmpty({ label: "" }),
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
      onSelect: () => {},
      size: "field",
      fullWidth: true,
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      {
        id: "empty",
        props: {
          items: [{ id: "one", label: "仅一项", count: "3" }],
          value: "one",
        },
      },
    ],
  },
  {
    name: "Label",
    group: "form",
    base: { label: "示例标签", required: true },
    states: TRIO,
  },
  {
    name: "Field",
    group: "form",
    base: { label: "字段", hint: "辅助说明", children: text("示例控件") },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "error", props: { error: "必填字段" } },
    ],
  },
  {
    name: "Switch",
    group: "form",
    base: { label: "开关" },
    states: TRIO,
  },
  {
    name: "Checkbox",
    group: "form",
    base: { label: "复选" },
    states: TRIO,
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
    base: { defaultValue: ["bold"], multiple: true, accessibilityLabel: "文本样式" },
    compose: (need) => {
      const ToggleItem = need("Toggle");
      return {
        children: () => (
          <>
            <ToggleItem value="bold" label="加粗" />
            <ToggleItem value="italic" label="斜体" />
          </>
        ),
      };
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { children: null } },
    ],
    note: "开关组：单/多选、可反选、水平/垂直与内嵌托盘。",
  },
  {
    name: "RadioGroup",
    group: "form",
    base: {
      options: [{ value: "a", label: "选项 A" }, { value: "b", label: "选项 B" }],
      value: "a",
      accessibilityLabel: "选项",
    },
    states: TRIO,
  },
  {
    name: "Select",
    group: "form",
    base: {
      items: [{ value: "a", title: "选项 A" }, { value: "b", title: "选项 B" }],
      defaultValue: "a",
      placeholder: "请选择",
    },
    states: TRIO,
    note: "下拉选择：items 数据驱动；兼具表单与浮层角色。",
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
    base: { testID: "listbox-demo", accessibilityLabel: "排序方式" },
    compose: (need) => {
      const Group = need("ListboxGroup");
      const Label = need("ListboxGroupLabel");
      const Separator = need("ListboxSeparator");
      const Item = need("ListboxItem");
      const Indicator = need("ListboxItemIndicator");
      const Content = need("ItemContent");
      const Title = need("ItemTitle");
      return {
        // Deferred: the list's and each section's providers mount before these
        // children resolve, so every composed part sees its context.
        children: () => (
          <>
            <Group testID="listbox-group-sort">
              {() => (
                <>
                  <Label>排序</Label>
                  <Item value="recent" testID="listbox-item-recent">
                    {() => (
                      <>
                        <Content>
                          <Title>最近</Title>
                        </Content>
                        <Indicator testID="listbox-indicator-recent" />
                      </>
                    )}
                  </Item>
                  <Item value="unread" testID="listbox-item-unread">
                    {() => (
                      <>
                        <Content>
                          <Title>未读</Title>
                        </Content>
                        <Indicator testID="listbox-indicator-unread" />
                      </>
                    )}
                  </Item>
                </>
              )}
            </Group>
            <Separator testID="listbox-group-separator" />
            <Group testID="listbox-group-filter">
              {() => (
                <>
                  <Label>筛选</Label>
                  <Item value="archive" testID="listbox-item-archive">
                    {() => (
                      <>
                        <Content>
                          <Title>归档</Title>
                        </Content>
                        <Indicator testID="listbox-indicator-archive" />
                      </>
                    )}
                  </Item>
                </>
              )}
            </Group>
          </>
        ),
      };
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { children: null } },
    ],
    note: "列表选择：ListboxGroup/Label/Separator 分区；单一/多选、automatic/manual、横向与纵向。",
  },

  // C3 · 容器件
  {
    name: "Alert",
    group: "container",
    compose: (need) => {
      const Title = need("AlertTitle");
      const Description = need("AlertDescription");
      return {
        title: undefined,
        icon: "info",
        children: (
          <>
            <Title label="连接已恢复" />
            <Description label="断线期间的事件已按顺序补齐。" />
          </>
        ),
      };
    },
    states: [
      { id: "default" },
      { id: "error", props: { variant: "destructive", icon: "alert", children: null } },
      { id: "empty", props: { title: "", description: "", children: null } },
    ],
    note: "内联提示：中性与失败两种语气。",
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
          hoverStyle: { borderColor: color.ring },
          activeStyle: { opacity: 0.92 },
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
      const MenuItem = need("DropdownMenuItem");
      return {
        // A function child defers the groups until the bar's provider is
        // mounted; the gallery's compose runs before any component mounts.
        children: () => (
          <>
            <Group accessibilityLabel="文本样式" priority={2}>
              <Item priority={2} testID="toolbar-bold-item" menu={<MenuItem label="加粗" />}>
                <Toggle testID="toolbar-bold" label="加粗" />
              </Item>
              <Item priority={2} testID="toolbar-italic-item" menu={<MenuItem label="斜体" />}>
                <Toggle testID="toolbar-italic" label="斜体" />
              </Item>
            </Group>
            <Separator />
            <Group accessibilityLabel="历史" priority={1}>
              <Item priority={1} testID="toolbar-undo-item" menu={<MenuItem label="撤销" />}>
                <Button testID="toolbar-undo" label="撤销" size="sm" />
              </Item>
              <Item priority={0} testID="toolbar-redo-item" menu={<MenuItem label="重做" />}>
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
              <MenuItem label="清空格式" />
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
    compose: (need) => {
      const Media = need("ItemMedia");
      const Content = need("ItemContent");
      const Title = need("ItemTitle");
      const Description = need("ItemDescription");
      const Actions = need("ItemActions");
      const Header = need("ItemHeader");
      const Footer = need("ItemFooter");
      const Toggle = need("Toggle");
      const Badge = need("Badge");
      return {
        children: (
          <>
            <Header>
              {text("今日")}
              {text("2 项")}
            </Header>
            <Media variant="icon">{text("K")}</Media>
            <Content>
              <Title>龙骨运行时</Title>
              <Description>本地推理已启用 · 2 个任务运行中</Description>
            </Content>
            <Actions>
              <Badge label="运行中" variant="success" />
              <Toggle label="关注" />
            </Actions>
            <Footer>{text("更新于 09:41")}</Footer>
          </>
        ),
      };
    },
    states: [
      { id: "default" },
      { id: "empty", props: { children: null } },
    ],
    note: "条目行：媒体、标题/描述与末尾操作；variant 与 size 由预览变体切换。",
  },
  {
    name: "ItemGroup",
    group: "container",
    compose: (need) => {
      const Group = need("ItemGroup");
      const Item = need("Item");
      const Separator = need("ItemSeparator");
      const Media = need("ItemMedia");
      const Content = need("ItemContent");
      const Title = need("ItemTitle");
      const Description = need("ItemDescription");
      const Actions = need("ItemActions");
      const Toggle = need("Toggle");
      const Badge = need("Badge");
      return {
        children: (
          <Group>
            <Item variant="outline">
              <Media variant="icon">{text("K")}</Media>
              <Content>
                <Title>龙骨运行时</Title>
                <Description>本地推理已启用 · 2 个任务运行中</Description>
              </Content>
              <Actions>
                <Badge label="运行中" variant="success" />
                <Toggle label="关注" testID="item-group-toggle" />
              </Actions>
            </Item>
            <Separator />
            <Item size="sm">
              <Media variant="icon">{text("W")}</Media>
              <Content>
                <Title>工作区同步</Title>
                <Description>事件日志已追平</Description>
              </Content>
              <Actions>
                <Badge label="空闲" variant="outline" />
              </Actions>
            </Item>
          </Group>
        ),
      };
    },
    states: [
      { id: "default" },
      { id: "empty", props: { children: null } },
    ],
    note: "条目列表：ItemGroup + Item + ItemSeparator，列表语义 role=list。",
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
    base: { open: true, content: text("折叠内容") },
    compose: (need) => {
      const Trigger = need("CollapsibleTrigger");
      return { children: <Trigger label="折叠标题" expanded={true} /> };
    },
    states: [
      { id: "default" },
      { id: "disabled", props: { open: true } },
      { id: "empty", props: { open: false } },
    ],
    note: "可折叠区域：收起后内容不占高度。",
  },
  {
    name: "Accordion",
    group: "container",
    base: { value: ["a"], multiple: true },
    compose: (need) => {
      const Item = need("AccordionItem");
      return {
        children: (
          <>
            <Item value="a" title="问题 A">
              {text("答案 A")}
            </Item>
            <Item value="b" title="问题 B">
              {text("答案 B")}
            </Item>
          </>
        ),
      };
    },
    states: defaultThenEmpty({ children: null }),
  },
  {
    name: "Tabs",
    group: "container",
    base: { accessibilityLabel: "标签" },
    compose: (need) => {
      const Tab = need("Tab");
      const Content = need("TabsContent");
      return {
        children: (
          <View>
            <>
              <Tab label="标签 A" selected={true} />
              <Tab label="标签 B" />
              <Content value="a" current="a">
                {text("标签内容")}
              </Content>
            </>
          </View>
        ),
      };
    },
    states: defaultThenEmpty({ children: null }),
    note: "标签页：Tab 列表 + TabsContent 面板。",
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
    note: "窗口层对话框：主画布展示结果图层，可在“展示”中查看真实交互。",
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
    note: "确认型窗口浮层：destructive 确认与取消操作。",
  },
  {
    name: "Sheet",
    group: "overlay",
    base: { open: false, side: "right", title: "筛选", children: text("抽屉内容") },
    states: closedStates({}),
    note: "边界抽屉：支持 top / bottom / left / right 方位。",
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
    base: { label: "保存并继续" },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { label: "", children: text("") } },
    ],
    note: "轻量提示气泡：由宿主元素的 tooltip 槽承载。",
  },
  {
    name: "DropdownMenu",
    group: "overlay",
    base: { trigger: text("操作菜单") },
    compose: (need) => {
      const Label = need("DropdownMenuLabel");
      const Item = need("DropdownMenuItem");
      const Separator = need("DropdownMenuSeparator");
      return {
        children: (
          <>
            <Label label="会话" />
            <Item label="重命名" />
            <Separator />
            <Item label="删除" danger />
          </>
        ),
      };
    },
    states: defaultThenEmpty({ children: null }),
    note: "下拉菜单：trigger + Label / Item / Separator。",
  },
  {
    name: "ContextMenu",
    group: "overlay",
    base: { trigger: text("右键区域") },
    compose: (need) => {
      const Item = need("ContextMenuItem");
      const Separator = need("ContextMenuSeparator");
      return { menu: <><Item label="复制路径" /><Separator /></> };
    },
    states: defaultThenEmpty({ menu: null }),
    note: "右键菜单：trigger + menu 子元素。",
  },
  {
    name: "Toast",
    group: "overlay",
    base: { title: "已保存", description: "模型配置", tone: "success" },
    states: [
      { id: "default" },
      { id: "error", props: { tone: "danger", title: "保存失败", description: "网络不可达" } },
      { id: "empty", props: { title: "", description: "", children: null } },
    ],
    note: "轻量提示条：支持 default / success / warning / danger 色调。",
  },
  {
    name: "Empty",
    group: "overlay",
    compose: (need) => {
      const Media = need("EmptyMedia");
      const Title = need("EmptyTitle");
      const Description = need("EmptyDescription");
      const Content = need("EmptyContent");
      const Button = need("Button");
      return {
        children: (
          <>
            <Media icon="message" tone="neutral" />
            <Title label="还没有消息" />
            <Description label="发送一条消息，Keel 会在这里开始工作。" />
            <Content>
              <Button label="新建会话" />
            </Content>
          </>
        ),
      };
    },
    states: defaultThenEmpty({ children: null }),
  },
  {
    name: "Breadcrumb",
    group: "overlay",
    compose: (need) => {
      const List = need("BreadcrumbList");
      const Ellipsis = need("BreadcrumbEllipsis");
      const Item = need("BreadcrumbItem");
      const Link = need("BreadcrumbLink");
      const Page = need("BreadcrumbPage");
      const Separator = need("BreadcrumbSeparator");
      return {
        children: (
          <List>
            <>
              <Item>
                <Link label="首页" />
              </Item>
              <Separator />
              <Ellipsis />
              <Item>
                <Page label="设置" />
              </Item>
            </>
          </List>
        ),
      };
    },
    states: defaultThenEmpty({ children: null }),
    note: "层级路径：列表 / 项 / 链接 / 分隔符 / 当前页。",
  },
  {
    name: "Link",
    group: "overlay",
    base: { href: "https://keel.dev/docs", openWith: "app", onOpen: () => {}, label: "文档" },
    states: [
      { id: "default" },
      { id: "disabled", props: { disabled: true } },
      { id: "empty", props: { label: "" } },
    ],
    note: "文本链接：default / quiet / current / visited / external 与禁用态。",
  },
  {
    name: "NavStack",
    group: "overlay",
    base: {
      initialRoutes: ["工作区", "任务详情"],
      style: { height: 220, borderWidth: 1, borderColor: color.border, borderRadius: radius.lg, borderCurve: "continuous", overflow: "hidden" },
    },
    compose: (need) => {
      const Page = need("NavPage");
      return {
        children: (route: string) => (
          <Page title={route}>
            <View style={{ padding: space.lg }}>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                {route === "工作区" ? "选择一项任务查看详情。" : `当前页面：${route}`}
              </Text>
            </View>
          </Page>
        ),
      };
    },
    states: [
      { id: "default" },
      { id: "empty", props: { initialRoutes: ["工作区"] } },
    ],
    note: "页面导航栈：原生 NavStack/NavPage + 桌面/Web 页头与返回按钮。",
  },

  {
    name: "Pagination",
    group: "overlay",
    compose: (need) => {
      const Content = need("PaginationContent");
      const Item = need("PaginationItem");
      const Link = need("PaginationLink");
      const Previous = need("PaginationPrevious");
      const Next = need("PaginationNext");
      const Ellipsis = need("PaginationEllipsis");
      return {
        children: (
          <Content>
            <>
              <Item>
                <Previous />
              </Item>
              <Item>
                <Link label="1" active />
              </Item>
              <Item>
                <Link label="2" />
              </Item>
              <Item>
                <Ellipsis />
              </Item>
              <Item>
                <Link label="9" />
              </Item>
              <Item>
                <Next />
              </Item>
            </>
          </Content>
        ),
      };
    },
    states: defaultThenEmpty({ children: null }),
    note: "分页导航：当前页实心、其余清玻璃。",
  },

  // C5 · 布局原语
  {
    name: "Resizable",
    aliases: ["ResizablePanelGroup"],
    group: "layout",
    base: { axis: "horizontal", handleAccessibilityLabel: "调整面板宽度" },
    compose: (need) => {
      const Panel = need("ResizablePanel");
      return {
        children: (
          <>
            <Panel size={140}>{text("左面板")}</Panel>
            <Panel>{text("右面板")}</Panel>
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
  {
    name: "ResizablePane",
    wide: true,
    group: "layout",
    base: {
      testID: "gallery-resizable-pane",
      persist: false,
      mainMinWidthPx: 320,
    },
    compose: () => ({
      leftNav: { children: demoNav() },
      secondaryNav: { children: demoList() },
      extensionRail: { children: demoContext() },
      main: demoMain(),
    }),
    states: [
      { id: "default" },
      { id: "empty", props: { secondaryNav: null, extensionRail: null } },
      { id: "error", props: { leftNav: { children: text("左导航"), collapsed: true } } },
    ],
    note: "三栏容器：拖拽 / 键盘调整 / 双击复位，支持窄屏折叠。",
  },
  {
    name: "Sidebar",
    group: "layout",
    base: { collapsed: false, persist: false },
    compose: () => ({ children: demoNav() }),
    states: [
      { id: "default" },
      { id: "empty", props: { collapsed: true, children: null } },
      { id: "error", props: { collapsed: false, children: null } },
    ],
    note: "侧边栏：可折叠为 4px 条并支持拖拽调整宽度。",
  },
  {
    name: "SidePane",
    group: "layout",
    base: { open: true, persist: false },
    compose: () => ({ children: demoContext() }),
    states: [
      { id: "default" },
      { id: "empty", props: { open: false, children: null } },
      { id: "error", props: { open: true, children: null } },
    ],
    note: "右侧扩展栏：默认 45%，最小 240px，最大 65%。",
  },

  // L · 布局块
  {
    name: "WorkspaceShell",
    wide: true,
    group: "block",
    base: {
      defaultSidePaneOpen: true,
      persist: false,
    },
    compose: () => ({
      header: demoHeader(),
      sidebar: demoNav(),
      main: demoMain(),
      sidePane: demoContext(),
    }),
    states: [
      { id: "default" },
      { id: "empty", props: { sidebar: null, sidePane: null } },
      { id: "error", props: { defaultSidebarCollapsed: true } },
    ],
    note: "工作区壳层：标题栏 + 侧栏 + 主区 + 右侧上下文。",
  },
  {
    name: "SettingsShell",
    wide: true,
    group: "block",
    base: {
      sections: [
        { id: "general", label: "通用", icon: "settings" },
        { id: "model", label: "模型", icon: "spark" },
      ],
      breadcrumb: ["设置", "通用"],
      persist: false,
      children: text("内容列 max-w-4xl"),
    },
    states: [
      { id: "default" },
      { id: "empty", props: { children: null } },
      { id: "error", props: { section: "model" } },
    ],
    note: "设置壳层：图标栏（68→268）+ 内容卡 + 面包屑。",
  },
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
