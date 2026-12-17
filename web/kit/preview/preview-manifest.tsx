import { KIT_MANIFEST, PREVIEW_STATES, type KitEntry } from "../kit-manifest";
export type KitStateId = typeof PREVIEW_STATES[number];
export type PreviewSource = "kit" | "preview";
export type PreviewTag = "primitive" | "form" | "overlay" | "navigation" | "container" | "feedback" | "layout" | "shell" | "data-display";
export type PreviewVariant = { id: string; props?: Record<string, unknown> };
export type PreviewScenario = { id: string; containerWidth?: 320 | 720; note: string };
export type PreviewSupport = { supported: true; props?: Record<string, unknown> } | { supported: false; explanation: string };
export type PreviewEntry = KitEntry & {
  id: string;
  source: PreviewSource;
  category: "primitive" | "composite";
  tags: readonly PreviewTag[];
  variants: readonly PreviewVariant[];
  scenarios: readonly PreviewScenario[];
  containerSensitivity: "container-sensitive" | "container-insensitive";
  support: Record<KitStateId, PreviewSupport>;
};
export type ComponentsPreviewManifest = { entries: PreviewEntry[]; excludedExports: Record<string, string> };

/** 真实组件 API 支持的视觉变体；未声明的组件仍保持单一形态，不凭空造变体。 */
const PREVIEW_VARIANTS: Partial<Record<string, readonly PreviewVariant[]>> = {
  Button: [
    { id: "default", props: { variant: "default" } },
    { id: "secondary", props: { variant: "secondary" } },
    { id: "outline", props: { variant: "outline" } },
    { id: "ghost", props: { variant: "ghost" } },
    { id: "destructive", props: { variant: "destructive" } },
    { id: "link", props: { variant: "link" } },
    { id: "sm", props: { size: "sm" } },
    { id: "lg", props: { size: "lg" } },
    { id: "field", props: { size: "field" } },
  ],
  Badge: [
    { id: "default", props: { variant: "default" } },
    { id: "secondary", props: { variant: "secondary" } },
    { id: "destructive", props: { variant: "destructive" } },
    { id: "outline", props: { variant: "outline" } },
    { id: "success", props: { variant: "success" } },
    { id: "warning", props: { variant: "warning" } },
    { id: "info", props: { variant: "info" } },
    { id: "ghost", props: { variant: "ghost" } },
  ],
  Alert: [
    { id: "default", props: { variant: "default" } },
    { id: "destructive", props: { variant: "destructive" } },
  ],
  AlertDialog: [
    { id: "destructive", props: { destructive: true } },
    { id: "default", props: { destructive: false } },
  ],
  Progress: [
    { id: "default", props: { tone: "default" } },
    { id: "danger", props: { tone: "danger" } },
  ],
  Tabs: [
    { id: "default", props: { variant: "default" } },
    { id: "line", props: { variant: "line" } },
  ],
  Select: [
    { id: "default", props: { variant: "default" } },
    { id: "ghost", props: { variant: "ghost" } },
    { id: "sm", props: { size: "sm" } },
    { id: "lg", props: { size: "lg" } },
    { id: "field", props: { size: "field" } },
  ],
  Segmented: [
    { id: "sm", props: { size: "sm" } },
    { id: "default", props: { size: "default" } },
    { id: "lg", props: { size: "lg" } },
    { id: "field", props: { size: "field" } },
  ],
  InputGroup: [
    { id: "sm", props: { size: "sm" } },
    { id: "default", props: { size: "default" } },
    { id: "lg", props: { size: "lg" } },
    { id: "field", props: { size: "field" } },
  ],
  Combobox: [
    { id: "sm", props: { size: "sm" } },
    { id: "default", props: { size: "default" } },
    { id: "lg", props: { size: "lg" } },
    { id: "field", props: { size: "field" } },
  ],
  Popover: [
    { id: "bottom", props: { placement: "bottom" } },
    { id: "top", props: { placement: "top" } },
    { id: "left", props: { placement: "left" } },
    { id: "right", props: { placement: "right" } },
  ],
  DropdownMenu: [
    { id: "bottom", props: { placement: "bottom" } },
    { id: "top", props: { placement: "top" } },
    { id: "left", props: { placement: "left" } },
    { id: "right", props: { placement: "right" } },
  ],
  Avatar: [
    { id: "sm", props: { size: "sm" } },
    { id: "default", props: { size: "default" } },
    { id: "lg", props: { size: "lg" } },
  ],
  Card: [
    { id: "default", props: { size: "default" } },
    { id: "sm", props: { size: "sm" } },
  ],
  Dialog: [
    { id: "sm", props: { size: "sm" } },
    { id: "default", props: { size: "default" } },
    { id: "lg", props: { size: "lg" } },
  ],
  Field: [
    { id: "vertical", props: { orientation: "vertical" } },
    { id: "horizontal", props: { orientation: "horizontal" } },
  ],
  Input: [
    { id: "sm", props: { size: "sm" } },
    { id: "default", props: { size: "default" } },
    { id: "lg", props: { size: "lg" } },
    { id: "field", props: { size: "field" } },
  ],
  RadioGroup: [
    { id: "vertical", props: { orientation: "vertical" } },
    { id: "horizontal", props: { orientation: "horizontal" } },
  ],
  Separator: [
    { id: "horizontal", props: { orientation: "horizontal" } },
    { id: "vertical", props: { orientation: "vertical" } },
  ],
  Sheet: [
    { id: "right", props: { side: "right" } },
    { id: "left", props: { side: "left" } },
    { id: "top", props: { side: "top" } },
    { id: "bottom", props: { side: "bottom" } },
  ],
  Switch: [
    { id: "sm", props: { size: "sm" } },
    { id: "default", props: { size: "default" } },
  ],
  Toggle: [
    { id: "default" },
    { id: "outline", props: { variant: "outline" } },
    { id: "tint", props: { variant: "tint" } },
    { id: "sm", props: { size: "sm" } },
    { id: "lg", props: { size: "lg" } },
    { id: "icon", props: { label: "", icon: "check", accessibilityLabel: "已完成" } },
  ],
  ToggleGroup: [
    { id: "horizontal", props: { orientation: "horizontal" } },
    { id: "vertical", props: { orientation: "vertical" } },
    { id: "multiple", props: { multiple: true, defaultValue: ["bold", "italic"] } },
  ],
  NumberInput: [
    { id: "pair", props: { steps: "pair" } },
    { id: "split", props: { steps: "split" } },
  ],
  PasswordInput: [
    { id: "masked", props: { defaultVisible: false } },
    { id: "visible", props: { defaultVisible: true } },
  ],
  Status: [
    { id: "neutral", props: { tone: "neutral", label: "空闲" } },
    { id: "primary", props: { tone: "primary", label: "同步中" } },
    { id: "success", props: { tone: "success", label: "运行中" } },
    { id: "warning", props: { tone: "warning", label: "降级" } },
    { id: "destructive", props: { tone: "destructive", label: "失败" } },
    { id: "info", props: { tone: "info", label: "说明" } },
  ],
  Toolbar: [
    { id: "horizontal", props: { axis: "horizontal" } },
    { id: "vertical", props: { axis: "vertical" } },
    { id: "folded", props: { axis: "horizontal", style: { width: 180 } } },
  ],
  Item: [
    { id: "default", props: { variant: "default" } },
    { id: "outline", props: { variant: "outline" } },
    { id: "muted", props: { variant: "muted" } },
    { id: "sm", props: { variant: "default", size: "sm" } },
  ],
  Link: [
    { id: "default" },
    { id: "quiet", props: { quiet: true } },
    { id: "current", props: { current: true } },
    { id: "visited", props: { visited: true } },
    { id: "external", props: { icon: true } },
  ],
  NavStack: [
    { id: "stacked", props: { initialRoutes: ["工作区", "任务详情"] } },
    { id: "deep", props: { initialRoutes: ["工作区", "任务详情", "任务日志"] } },
    { id: "root", props: { initialRoutes: ["工作区"] } },
  ],
  Toast: [
    { id: "default", props: { tone: "default" } },
    { id: "success", props: { tone: "success" } },
    { id: "warning", props: { tone: "warning" } },
    { id: "danger", props: { tone: "danger" } },
  ],
  Tooltip: [
    { id: "top", props: { placement: "top" } },
    { id: "bottom", props: { placement: "bottom" } },
    { id: "left", props: { placement: "left" } },
    { id: "right", props: { placement: "right" } },
  ],
  ContainerProof: [
    { id: "720", props: { width: 720 } },
    { id: "320", props: { width: 320 } },
  ],
  ListPreview: [
    { id: "comfortable", props: { density: "comfortable" } },
    { id: "compact", props: { density: "compact" } },
  ],
  ShellPreview: [
    { id: "auto", props: { layout: "auto" } },
    { id: "desktop", props: { layout: "desktop" } },
    { id: "mobile", props: { layout: "mobile" } },
  ],
};

export const ALL_PREVIEW_TAGS: readonly PreviewTag[] = ["primitive", "form", "overlay", "navigation", "container", "feedback", "layout", "shell", "data-display"];

const DEFAULT_TAGS: Record<KitEntry["group"], readonly PreviewTag[]> = {
  base: ["primitive"],
  form: ["form"],
  container: ["container"],
  overlay: ["overlay"],
  layout: ["layout"],
  block: ["layout", "shell"],
};

/** 组件可以同时拥有多个语义标签；Select/Combobox 同时是表单控件与浮层。 */
const PREVIEW_TAGS: Partial<Record<string, readonly PreviewTag[]>> = {
  Alert: ["feedback", "container"],
  AlertDialog: ["overlay", "feedback"],
  Toast: ["overlay", "feedback"],
  ToastViewport: ["overlay", "feedback"],
  Select: ["form", "overlay"],
  Combobox: ["form", "overlay"],
  Command: ["form", "overlay"],
  Tabs: ["container", "navigation"],
  Accordion: ["container", "navigation"],
  Collapsible: ["container", "navigation"],
  Breadcrumb: ["navigation"],
  Link: ["navigation"],
  NavStack: ["navigation", "container"],
  Pagination: ["navigation"],
  Toggle: ["form", "primitive"],
  ToggleGroup: ["form"],
  NumberInput: ["form"],
  PasswordInput: ["form"],
  Status: ["data-display", "feedback"],
  Toolbar: ["navigation", "container"],
  Item: ["container", "data-display"],
  ItemGroup: ["container", "data-display"],
  Table: ["container", "data-display"],
  Empty: ["container", "feedback"],
  Card: ["container"],
  ScrollArea: ["container"],
  Sidebar: ["layout", "shell", "navigation"],
  SidePane: ["layout", "shell"],
  WorkspaceShell: ["layout", "shell"],
  SettingsShell: ["layout", "shell"],
  Resizable: ["layout"],
  ResizablePane: ["layout", "shell"],
  ConversationColumn: ["layout", "shell"],
  ConversationStatusRail: ["layout", "shell"],
  ComposerDock: ["layout", "shell"],
  ContainerProof: ["container", "layout"],
  ListPreview: ["container", "data-display", "feedback"],
  ShellPreview: ["layout", "shell", "navigation", "container"],
};

/** 将已有 gallery 场景转成显式支持矩阵；未声明状态不冒充可渲染。 */
export function previewEntry(entry: KitEntry, source: PreviewSource = "kit"): PreviewEntry {
  const states = entry.states ?? [{ id: "default" }, { id: "disabled", props: { disabled: true } }, { id: "error", props: { error: "示例错误", invalid: true } }];
  const support = Object.fromEntries(PREVIEW_STATES.map((id) => {
    const state = states.find((candidate) => candidate.id === id);
    return [id, state
      ? { supported: true, props: state.props }
      : { supported: false, explanation: `${entry.name} 未声明 ${id} 场景；不渲染替代状态。` }];
  })) as Record<KitStateId, PreviewSupport>;
  return {
    ...entry,
    id: entry.name,
    source,
    category: entry.compose || entry.group === "block" ? "composite" : "primitive",
    tags: PREVIEW_TAGS[entry.name] ?? DEFAULT_TAGS[entry.group],
    variants: PREVIEW_VARIANTS[entry.name] ?? [{ id: "no-variants" }],
    scenarios: [{ id: "default", note: "复用 manifest 声明的真实组件场景" }],
    containerSensitivity: "container-insensitive",
    support,
  };
}

/** 唯一 preview 清单只声明名称和元数据，绝不 import renderer。 */
export const PREVIEW_MANIFEST: PreviewEntry[] = [
  {
    ...previewEntry({
      name: "ContainerProof",
      group: "block",
      wide: true,
      states: [{ id: "default" }],
      note: "固定窗口内改变容器宽度；320px 一列，720px 两列。",
    }, "preview"),
    category: "composite",
    containerSensitivity: "container-sensitive",
    scenarios: [
      { id: "narrow", containerWidth: 320, note: "一列" },
      { id: "wide", containerWidth: 720, note: "两列" },
    ],
  },
  {
    ...previewEntry({
      name: "ListPreview",
      group: "container",
      wide: true,
      base: { density: "comfortable" },
      states: [
        { id: "default" },
        { id: "loading", props: { state: "loading" } },
        { id: "empty", props: { state: "empty" } },
        { id: "error", props: { state: "error" } },
        { id: "permission-denied", props: { state: "permission-denied" } },
      ],
      note: "复合页面主体：真实数据行与选择；状态覆盖列表、加载骨架、空列表、错误重试与权限不足。",
    }, "preview"),
    category: "composite",
  },
  {
    ...previewEntry({
      name: "ShellPreview",
      group: "block",
      wide: true,
      base: { layout: "auto" },
      states: [
        { id: "default" },
        { id: "loading", props: { state: "loading" } },
        { id: "empty", props: { state: "empty" } },
        { id: "error", props: { state: "error" } },
        { id: "permission-denied", props: { state: "permission-denied" } },
      ],
      note: "预览专用 Shell / MultiLayers：system / primary / context / action / overlay 五层；桌面并行与移动端聚焦上下文层，含滚动归属、焦点返回、阻断遮罩与主工作区状态。",
    }, "preview"),
    category: "composite",
  },
];

/** 仅列真实 renderer 内部使用的子组件；生成器逐条验证运行时引用可达。 */
export const KIT_COMPOSITE_CHILDREN = [
  { parent: "AccordionItem", child: "AccordionHeader" },
  { parent: "AccordionItem", child: "AccordionTrigger" },
  { parent: "AccordionItem", child: "AccordionPanel" },
  { parent: "Kbd", child: "KbdCap" },
  { parent: "Td", child: "TableCell" },
  { parent: "Th", child: "TableHead" },
  { parent: "TableHeaderRow", child: "TableHeader" },
  { parent: "TableHeaderRow", child: "TableRow" },
  { parent: "Sidebar", child: "ResizeHandleKeyBindings" },
  { parent: "Sidebar", child: "ResizePaneGrip" },
  { parent: "WorkspaceShell", child: "ResizeHandleKeyBindings" },
  { parent: "WorkspaceShell", child: "ResizePaneGrip" },
  { parent: "ResizablePane", child: "ResizeHandleKeyBindings" },
  { parent: "ResizablePane", child: "ResizePaneGrip" },
  { parent: "WorkspaceShell", child: "SidebarCollapseStrip" },
  { parent: "ComposerDock", child: "ComposerBackToBottomButton" },
  { parent: "NavPage", child: "PageHeader" },
  { parent: "PasswordInput", child: "PasswordInputToggle" },
] as const;

export const EXCLUDED_KIT_EXPORTS: Record<string, string> = {
  AlertVariant: "Type alias declared by web/src/ui/kit/components/alert.tsx; no runtime value or renderer.",
  AvatarSize: "Type alias declared by web/src/ui/kit/components/avatar.tsx; no runtime value or renderer.",
  BadgeVariant: "Type alias declared by web/src/ui/kit/components/badge.tsx; no runtime value or renderer.",
  ButtonVariant: "Type alias declared by web/src/ui/kit/components/button.tsx; no runtime value or renderer.",
  ButtonSize: "Type alias declared by web/src/ui/kit/components/button.tsx; no runtime value or renderer.",
  CardSize: "Type alias declared by web/src/ui/kit/components/card.tsx; no runtime value or renderer.",
  CommandEntry: "Interface declared by web/.nsh/types/nsh/base.d.ts; no runtime value or renderer.",
  CommandGroup: "Interface declared by web/.nsh/types/nsh/base.d.ts; no runtime value or renderer.",
  CommandItem: "Interface declared by web/.nsh/types/nsh/base.d.ts; no runtime value or renderer.",
  DialogSize: "Type alias declared by web/src/ui/kit/components/dialog.tsx; no runtime value or renderer.",
  InputGroupAddonAlign: "Type alias declared by web/src/ui/kit/components/input-group.tsx; no runtime value or renderer.",
  InputGroupButtonSize: "Type alias declared by web/src/ui/kit/components/input-group.tsx; no runtime value or renderer.",
  NumberInputSteps: "Type alias declared by web/src/ui/kit/components/number-input.tsx; no runtime value or renderer.",
  StatusTone: "Type alias declared by web/src/ui/kit/components/status.tsx; no runtime value or renderer.",
  ToolbarGroupFold: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarRule: "Interface declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarProps: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarGroupProps: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarSeparatorProps: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarItemProps: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarOverflowProps: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  toolbarRule: "Toolbar separator style helper; not a renderable component.",
  ItemVariant: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemSize: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemMediaVariant: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemGroupProps: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemSeparatorProps: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemProps: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemMediaProps: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemContentProps: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemTitleProps: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemDescriptionProps: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemActionsProps: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemHeaderProps: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  ItemFooterProps: "Type alias declared by web/src/ui/kit/components/item.tsx; no runtime value or renderer.",
  SelectItem: "Interface declared by web/.nsh/types/nsh/base.d.ts; no runtime value or renderer.",
  SheetSide: "Type alias declared by web/src/ui/kit/components/sheet.tsx; no runtime value or renderer.",
  ControlSize: "Type alias declared by web/src/ui/kit/components/styles.tsx; no runtime value or renderer.",
  SwitchSize: "Type alias declared by web/src/ui/kit/components/switch.tsx; no runtime value or renderer.",
  ToggleSize: "Type alias declared by web/src/ui/kit/components/toggle.tsx; no runtime value or renderer.",
  ToggleVariant: "Type alias declared by web/src/ui/kit/components/toggle.tsx; no runtime value or renderer.",
  NavPageSlot: "Type alias declared by web/src/ui/kit/components/nav-stack.tsx; no runtime value or renderer.",
  NavStackProps: "Type alias declared by web/src/ui/kit/components/nav-stack.tsx; no runtime value or renderer.",
  NavPageHeader: "Type alias declared by web/src/ui/kit/components/nav-stack.tsx; no runtime value or renderer.",
  NavPageProps: "Type alias declared by web/src/ui/kit/components/nav-stack.tsx; no runtime value or renderer.",
  PageHeaderProps: "Type alias declared by web/src/ui/kit/components/nav-stack.tsx; no runtime value or renderer.",
  NavStackState: "Interface declared by web/.nsh/types/nsh/base.d.ts; no runtime value or renderer.",
  NavStackChangeEvent: "Interface declared by web/.nsh/types/nsh/base.d.ts; no runtime value or renderer.",
  createNavStack: "Navigation state factory; not a renderable component.",
  CellAlign: "Type alias declared by web/src/ui/kit/components/table.tsx; no runtime value or renderer.",
  TabsVariant: "Type alias declared by web/src/ui/kit/components/tabs.tsx; no runtime value or renderer.",
  ToastTone: "Type alias declared by web/src/ui/kit/components/toast.tsx; no runtime value or renderer.",
  ToastItem: "Interface declared by web/src/ui/kit/components/toast.tsx; no runtime value or renderer.",
  KitResizablePanelGroupProps: "Interface declared by web/src/ui/kit/layout/resizable.tsx; no runtime value or renderer.",
  KitResizablePanelProps: "Interface declared by web/src/ui/kit/layout/resizable.tsx; no runtime value or renderer.",
  ResizeHandleCommand: "Type alias declared by web/src/ui/kit/layout/resizable.tsx; no runtime value or renderer.",
  ResizeHandleValue: "Interface declared by web/src/ui/kit/layout/resizable.tsx; no runtime value or renderer.",
  PaneRange: "Interface declared by web/src/ui/kit/layout/resizable-pane.tsx; no runtime value or renderer.",
  PaneRole: "Type alias declared by web/src/ui/kit/layout/resizable-pane.tsx; no runtime value or renderer.",
  PaneStep: "Type alias declared by web/src/ui/kit/layout/resizable-pane.tsx; no runtime value or renderer.",
  ResizablePaneColumn: "Interface declared by web/src/ui/kit/layout/resizable-pane.tsx; no runtime value or renderer.",
  ResizablePaneProps: "Interface declared by web/src/ui/kit/layout/resizable-pane.tsx; no runtime value or renderer.",
  SidebarProps: "Interface declared by web/src/ui/kit/layout/sidebar.tsx; no runtime value or renderer.",
  ShellHost: "Type alias declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  ShellMacosBackdrop: "Interface declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  ShellMaterialKind: "Type alias declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  ShellMaterialPlan: "Interface declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  ShellSurface: "Type alias declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  ShellWindowBackdrop: "Interface declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  SidePaneProps: "Interface declared by web/src/ui/kit/layout/workspace-shell.tsx; no runtime value or renderer.",
  WorkspaceShellLayoutEvent: "Interface declared by web/src/ui/kit/layout/workspace-shell.tsx; no runtime value or renderer.",
  WorkspaceShellProps: "Interface declared by web/src/ui/kit/layout/workspace-shell.tsx; no runtime value or renderer.",
  ConversationColumnProps: "Interface declared by web/src/ui/kit/layout/conversation-column.tsx; no runtime value or renderer.",
  ConversationStatusRailProps: "Interface declared by web/src/ui/kit/layout/conversation-column.tsx; no runtime value or renderer.",
  ComposerDockProps: "Interface declared by web/src/ui/kit/layout/composer-dock.tsx; no runtime value or renderer.",
  ComposerSurfaceProps: "Interface declared by web/src/ui/kit/layout/composer-dock.tsx; no runtime value or renderer.",
  SettingsSectionEntry: "Interface declared by web/src/ui/kit/layout/settings-shell.tsx; no runtime value or renderer.",
  SettingsShellProps: "Interface declared by web/src/ui/kit/layout/settings-shell.tsx; no runtime value or renderer.",
  MotionProperty: "Type alias declared by web/src/ui/kit/tokens.ts; no runtime value or renderer.",
  CONVERSATION_AUTO_COLLAPSE_RESIZE_IDLE_MS: "Layout timing constant; not a renderable component.",
  CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX: "Layout threshold; not a renderable component.",
  CONVERSATION_AUTO_COLLAPSE_SIDEBAR_WIDTH_PX: "Layout threshold; not a renderable component.",
  CONVERSATION_DRAFT_MAX_WIDTH_PX: "Layout measurement constant; not a renderable component.",
  CONVERSATION_MEDIUM_MAX_WIDTH_PX: "Layout measurement constant; not a renderable component.",
  CONVERSATION_MEDIUM_MIN_VIEWPORT_PX: "Layout breakpoint; not a renderable component.",
  CONVERSATION_STATUS_RAIL_INSET_PX: "Layout measurement constant; not a renderable component.",
  CONVERSATION_STATUS_RAIL_MAX_HEIGHT_PX: "Layout measurement constant; not a renderable component.",
  CONVERSATION_STATUS_RAIL_WIDTH_PX: "Layout measurement constant; not a renderable component.",
  CONVERSATION_WIDE_MAX_WIDTH_PX: "Layout measurement constant; not a renderable component.",
  CONVERSATION_WIDE_MIN_VIEWPORT_PX: "Layout breakpoint; not a renderable component.",
  CONVERSATION_WIDE_OFFSET_PX: "Layout measurement constant; not a renderable component.",
  conversationColumnInsetPx: "Layout calculation helper; not a renderable component.",
  conversationColumnMaxWidthPx: "Layout calculation helper; not a renderable component.",
  conversationColumnOffsetPx: "Layout calculation helper; not a renderable component.",
  PANE_SEPARATOR_LAYOUT_PX: "Pane measurement constant; not a renderable component.",
  step: "Indentation/token map declared in web/src/ui/kit/tokens.ts; not a renderable component.",
  alpha: "Token opacity utility; not a renderable component.",
  contrastRatio: "Material contrast helper; not a renderable component.",
  currentShellHost: "Shell material host helper; not a renderable component.",
  majorVersion: "Shell material version helper; not a renderable component.",
  materialHost: "Shell material host predicate; not a renderable component.",
  relativeLuminance: "Material contrast helper; not a renderable component.",
  resolveShellMaterial: "Shell material plan helper; not a renderable component.",
  shellHost: "Shell material host helper; not a renderable component.",
  shellSurfaceStyle: "Shell material style helper; not a renderable component.",
  shellWindowBackdrop: "Shell material plan helper; not a renderable component.",
  shellWindowSurface: "Shell material plan helper; not a renderable component.",
  autoCollapseDecision: "Workspace layout decision function; not a renderable component.",
  bandHeight: "Resize geometry helper; not a renderable component.", box: "Token geometry helper; not a renderable component.",
buttonFace: "Button style helper; not a renderable component.",
  clampMaxSize: "Resize math helper; not a renderable component.", clampPaneWidth: "Pane math helper; not a renderable component.",
  clampWorkspaceSidebarWidth: "Sidebar math helper; not a renderable component.", color: "Design token map; not a renderable component.", column: "Table layout helper; not a renderable component.",
  COMPOSER_BACK_TO_BOTTOM_GAP_PX: "Layout measurement constant; not a renderable component.", COMPOSER_BACK_TO_BOTTOM_SIZE_PX: "Layout measurement constant; not a renderable component.",
  COMPOSER_DOCK_INSET_PX: "Layout measurement constant; not a renderable component.", COMPOSER_SHELL_PADDING_PX: "Layout measurement constant; not a renderable component.",
  COMPOSER_SHELL_RADIUS_PX: "Layout measurement constant; not a renderable component.",   controlFieldHeight: "Control token helper; not a renderable component.", controlHeight: "Control token helper; not a renderable component.", controlIconSize: "Control token helper; not a renderable component.",
  controlPadding: "Control token helper; not a renderable component.", controlRadius: "Control token helper; not a renderable component.", corners: "Style helper function declared in web/src/ui/kit/components/styles.tsx; not a renderable component.",
  defaultPaneWidth: "Pane math helper; not a renderable component.", disabledOpacity: "Token opacity helper; not a renderable component.", fieldShell: "Field style helper; not a renderable component.",
  focusRing: "Style helper; not a renderable component.", focusRingInset: "Style helper; not a renderable component.", font: "Token map; not a renderable component.",
  GLASS_BLUR: "Style constant; not a renderable component.", GLASS_BLUR_CONTROL: "Style constant; not a renderable component.", glassBlur: "Style helper; not a renderable component.",
  glassBlurFor: "Style helper; not a renderable component.", glassCard: "Style helper; not a renderable component.", glassControl: "Style helper; not a renderable component.",
  glassField: "Style helper; not a renderable component.", glassGroove: "Style helper; not a renderable component.", glassKnob: "Style helper; not a renderable component.",
  glassPanel: "Style helper; not a renderable component.", glassPopover: "Style helper; not a renderable component.", glassPrimary: "Style helper; not a renderable component.",
  glassState: "Style helper; not a renderable component.", glassStateFill: "Style helper; not a renderable component.", glassTabsActive: "Style helper; not a renderable component.",
  glassTabsTray: "Style helper; not a renderable component.", hairline: "Style helper; not a renderable component.", handleDragJustEnded: "Resize interaction helper; not renderable.",
  iconSize: "Token map; not a renderable component.", initialsOf: "Avatar text helper; not a renderable component.", invalidRing: "Style helper; not a renderable component.", lineHeight: "Token map; not a renderable component.", menuRow: "Style helper; not a renderable component.",
  motion: "Token map; not a renderable component.", offset: "Token map; not a renderable component.", overlay: "Token map; not a renderable component.", overlayHeight: "Layout token; not a renderable component.",
  PANE_BREAKPOINT_DESKTOP_PX: "Pane threshold constant; not a renderable component.", PANE_BREAKPOINT_PHONE_PX: "Pane threshold constant; not a renderable component.",
  PANE_BREAKPOINT_TABLET_PX: "Pane threshold constant; not a renderable component.", PANE_BREAKPOINT_WIDE_PX: "Pane threshold constant; not a renderable component.",
  PANE_HANDLE_LABELS: "Pane metadata; not a renderable component.", PANE_WIDTH_STORAGE_KEYS: "Storage key map; not a renderable component.",
  paneCollapseBelowPx: "Pane math helper; not a renderable component.", paneMaxRatio: "Token map; not a renderable component.", paneRange: "Pane math helper; not a renderable component.",
  paneStep: "Pane math helper; not a renderable component.", paneVisible: "Pane math helper; not a renderable component.", paneWidth: "Token map; not a renderable component.",
  popupSurface: "Style helper; not a renderable component.", radius: "Token map; not a renderable component.", ResizableFocusedHandle: "Internal focus context; not a renderable component.",
  ResizableGroupWidth: "Internal width context; not a renderable component.", RESIZE_HANDLE_BAND_PX: "Resize geometry constant; not a renderable component.", RESIZE_HANDLE_GRIP_HIT_SLOP_PX: "Resize geometry constant; not a renderable component.",
  RESIZE_HANDLE_GRIP_INSET_PX: "Resize geometry constant; not a renderable component.", RESIZE_HANDLE_GRIP_PX: "Resize geometry constant; not a renderable component.", RESIZE_HANDLE_INDICATOR_PX: "Resize geometry constant; not a renderable component.",
  RESIZE_HANDLE_KEYBOARD_COARSE_STEP_PX: "Resize geometry constant; not a renderable component.", RESIZE_HANDLE_KEYBOARD_FINE_STEP_PX: "Resize geometry constant; not a renderable component.", RESIZE_HANDLE_KEYBOARD_STEP_PX: "Resize geometry constant; not a renderable component.", resizeHandleStepPx: "Resize interaction helper; not renderable.",
  row: "Table layout helper; not a renderable component.", rowHeight: "Table layout token; not renderable.", SETTINGS_BREADCRUMB_HEIGHT_PX: "Layout measurement constant; not a renderable component.",
  SETTINGS_CONTENT_MAX_WIDTH_PX: "Layout measurement constant; not a renderable component.", SETTINGS_RAIL_WIDE_MIN_WINDOW_PX: "Layout threshold; not a renderable component.", SETTINGS_RAIL_WIDE_WIDTH_PX: "Layout measurement constant; not a renderable component.", SETTINGS_RAIL_WIDTH_PX: "Layout measurement constant; not a renderable component.",
  SETTINGS_SECTION_STORAGE_KEY: "Production settings persistence key; not a renderable component.", SIDE_PANE_EXPANDED_RATIO: "Layout ratio constant; not a renderable component.", SIDE_PANE_MAX_RATIO: "Layout ratio constant; not a renderable component.",
  SIDE_PANE_MIN_WIDTH_PX: "Layout measurement constant; not a renderable component.", SIDEBAR_HANDLE_INDEX: "Layout index constant; not a renderable component.",
  space: "Token map; not a renderable component.", stepPaneWidth: "Pane math helper; not a renderable component.", tracking: "Token map; not a renderable component.", touchFloor: "Touch target helper; not a renderable component.", touchHeightProp: "Touch target helper; not a renderable component.", touchStyle: "Touch target helper; not a renderable component.", touchTarget: "Touch target helper; not a renderable component.", touchTargetStyle: "Touch target helper; not a renderable component.", typeScale: "Token map; not a renderable component.", useMotion: "Motion hook; not a renderable component.", weight: "Token map; not a renderable component.", withoutUndefined: "Props helper; not a renderable component.", workshop: "Layout token map; not a renderable component.",
  WORKSPACE_SHELL_DRAWER_MAX_WIDTH_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SHELL_HEADER_HEIGHT_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX: "Layout breakpoint; not a renderable component.", WORKSPACE_SIDEBAR_COLLAPSE_TRANSITION_MS: "Motion constant; not a renderable component.", WORKSPACE_SIDEBAR_COLLAPSED_WIDTH_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SIDEBAR_COLLAPSED_WIDTH_WINDOWS_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SIDEBAR_DEFAULT_WIDTH_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SIDEBAR_MAX_RATIO: "Layout ratio; not a renderable component.", WORKSPACE_SIDEBAR_MIN_WIDTH_PX: "Layout measurement constant; not a renderable component.", workspacePanelRadiusPx: "Layout style helper; not a renderable component.", workspaceResizeHandleInsetPx: "Layout style helper; not a renderable component.", workspaceSidebarCollapsedWidthPx: "Layout math helper; not a renderable component.", zIndex: "Token map; not a renderable component.",
};

export const COMPONENTS_MANIFEST: PreviewEntry[] = [...KIT_MANIFEST.map((entry) => previewEntry(entry)), ...PREVIEW_MANIFEST];

/** Canonical preview manifest contract consumed by the registry generator. */
export const COMPONENTS_PREVIEW_MANIFEST: ComponentsPreviewManifest = { entries: COMPONENTS_MANIFEST, excludedExports: EXCLUDED_KIT_EXPORTS };
