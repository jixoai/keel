import { KIT_MANIFEST, PREVIEW_STATES, type KitEntry, type KitGroupId, type KitState } from "../kit-manifest";
export type KitStateId = typeof PREVIEW_STATES[number];
/** Where an entry's renderer comes from: the kit registry, a preview-only
 * composite, or a production page / page-level composite wrapper. */
export type PreviewSource = "kit" | "preview" | "page" | "composite";
export type PreviewCategory = "primitive" | "composite" | "page";
export type PreviewSection = "pages" | "composites" | "components";
export type PreviewTag = "primitive" | "form" | "overlay" | "navigation" | "container" | "feedback" | "layout" | "shell" | "data-display";
export type PreviewVariant = { id: string; props?: Record<string, unknown> };
export type PreviewScenario = { id: string; containerWidth?: 320 | 720; note: string };
export type PreviewSupport = { supported: true; props?: Record<string, unknown> } | { supported: false; explanation: string };
export type PreviewEntry = KitEntry & {
  id: string;
  source: PreviewSource;
  category: PreviewCategory;
  /** The Pages / Composites / Components review group, derived from the real
   * source: page sources are pages, preview/page-level composites are
   * composites, and every kit entry stays a component (including compound
   * kit components). */
  section: PreviewSection;
  tags: readonly PreviewTag[];
  variants: readonly PreviewVariant[];
  scenarios: readonly PreviewScenario[];
  containerSensitivity: "container-sensitive" | "container-insensitive";
  support: Record<KitStateId, PreviewSupport>;
};
export type ComponentsPreviewManifest = { entries: PreviewEntry[]; excludedExports: Record<string, string> };

export const PREVIEW_SECTIONS: ReadonlyArray<{ id: PreviewSection; label: string }> = [
  { id: "pages", label: "Pages · 页面" },
  { id: "composites", label: "Composites · 复合组件" },
  { id: "components", label: "Components · 组件" },
];

export const PREVIEW_SOURCE_LABELS: Record<PreviewSource, string> = {
  kit: "Kit",
  preview: "Preview",
  page: "Page",
  composite: "Composite",
};

/** The one section rule; the manifest, the selector and both canvases read it
 * so an entry can never appear under two review groups. */
export const sectionOf = (source: PreviewSource): PreviewSection =>
  source === "page" ? "pages" : source === "preview" || source === "composite" ? "composites" : "components";

/** What ComponentsPreview groups/counts by; the kit's six component groups are
 * the contents of the final section, not a fourth section. */
export const isPreviewSection = (value: string | null): value is PreviewSection =>
  value === "pages" || value === "composites" || value === "components";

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
  Tabs: [
    { id: "default", props: { variant: "default" } },
    { id: "line", props: { variant: "line" } },
  ],
  Select: [
    { id: "default", props: { size: "default" } },
    { id: "sm", props: { size: "sm" } },
  ],
  Segmented: [
    { id: "sm", props: { size: "sm" } },
    { id: "default", props: { size: "default" } },
    { id: "lg", props: { size: "lg" } },
    { id: "field", props: { size: "field" } },
  ],
  InputGroup: [
    { id: "inline", props: { orientation: "inline" } },
    { id: "stacked", props: { orientation: "stacked" } },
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
  Dialog: [
    { id: "sm", props: { size: "sm" } },
    { id: "default", props: { size: "default" } },
    { id: "lg", props: { size: "lg" } },
  ],
  Input: [
    { id: "sm", props: { size: "sm" } },
    { id: "default", props: { size: "default" } },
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
  Toggle: [
    { id: "default" },
    { id: "outline", props: { variant: "outline" } },
    { id: "tint", props: { variant: "tint" } },
    { id: "sm", props: { size: "sm" } },
    { id: "lg", props: { size: "lg" } },
    { id: "icon", props: { label: "", icon: "check", accessibilityLabel: "已完成" } },
  ],
  ToggleGroup: [
    { id: "horizontal", props: { axis: "horizontal" } },
    { id: "vertical", props: { axis: "vertical" } },
  ],
  PasswordInput: [
    { id: "masked", props: { labels: { reveal: "显示密码", hide: "隐藏密码" } } },
    { id: "sm", props: { size: "sm" } },
  ],
  Status: [
    { id: "muted", props: { tone: "muted", label: "空闲" } },
    { id: "ok", props: { tone: "ok", label: "运行中" } },
    { id: "warn", props: { tone: "warn", label: "降级" } },
    { id: "bad", props: { tone: "bad", label: "失败" } },
    { id: "busy", props: { tone: "busy", label: "同步中" } },
  ],
  Toolbar: [
    { id: "horizontal", props: { axis: "horizontal" } },
    { id: "vertical", props: { axis: "vertical" } },
    { id: "folded", props: { axis: "horizontal", style: { width: 180 } } },
  ],
  Item: [
    { id: "group", props: { title: "设置", description: "模型与工作区", icon: "layers" } },
    { id: "flat", props: { title: "设置", description: "模型与工作区" } },
    { id: "selected", props: { title: "设置", description: "模型与工作区", selected: true } },
  ],
  Link: [
    { id: "default" },
    { id: "muted", props: { tone: "muted" } },
    { id: "brand", props: { tone: "brand" } },
    { id: "current", props: { current: true } },
    { id: "disabled", props: { disabled: true } },
  ],
  PageHeader: [
    { id: "wide", props: { eyebrow: "概览", title: "发布流水线", description: "每次运行、产物与审批都在一处。" } },
    { id: "narrow", props: { eyebrow: "工作区", title: "较窄的页头标题", description: "容器低于 520pt 时 actions 换行。" } },
  ],
  Listbox: [
    { id: "single", props: { multiple: false, value: "recent" } },
    { id: "multiple", props: { multiple: true, value: ["recent", "unread"] } },
    { id: "disabled", props: { disabled: true } },
  ],
  Toast: [
    { id: "info", props: { tone: "info" } },
    { id: "success", props: { tone: "success" } },
    { id: "warning", props: { tone: "warning" } },
    { id: "error", props: { tone: "error" } },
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
  PageHeader: ["navigation", "container"],
  Pagination: ["navigation"],
  Toggle: ["form", "primitive"],
  ToggleGroup: ["form"],
  NumberInput: ["form"],
  PasswordInput: ["form"],
  Status: ["data-display", "feedback"],
  Toolbar: ["navigation", "container"],
  Item: ["container", "data-display"],
  ItemGroup: ["container", "data-display"],
  Listbox: ["form", "data-display"],
  Table: ["container", "data-display"],
  Empty: ["container", "feedback"],
  Card: ["container"],
  ScrollArea: ["container"],
  Resizable: ["layout"],
  ConversationColumn: ["layout", "shell"],
  ConversationStatusRail: ["layout", "shell"],
  ComposerDock: ["layout", "shell"],
  ContainerProof: ["container", "layout"],
  ListPreview: ["container", "data-display", "feedback"],
  ShellPreview: ["layout", "shell", "navigation", "container"],
};

/** 将已有 gallery 场景转成显式支持矩阵；未声明状态不冒充可渲染。 */
export function previewEntry(entry: KitEntry, source: PreviewSource = "kit", options: { category?: PreviewCategory; variants?: readonly PreviewVariant[]; scenarios?: readonly PreviewScenario[]; section?: PreviewSection } = {}): PreviewEntry {
  const states = entry.states ?? [{ id: "default" }, { id: "disabled", props: { disabled: true } }, { id: "error", props: { error: "示例错误", invalid: true } }];
  const support = Object.fromEntries(PREVIEW_STATES.map((id) => {
    const state = states.find((candidate) => candidate.id === id);
    return [id, state
      ? { supported: true, props: state.props }
      : { supported: false, explanation: `${entry.name} 未声明 ${id} 场景；不渲染替代状态。` }];
  })) as Record<KitStateId, PreviewSupport>;
  const category = options.category ?? (entry.compose || entry.group === "block" ? "composite" : "primitive");
  return {
    ...entry,
    id: entry.name,
    source,
    category,
    section: options.section ?? sectionOf(source),
    tags: PREVIEW_TAGS[entry.name] ?? DEFAULT_TAGS[entry.group],
    variants: options.variants ?? PREVIEW_VARIANTS[entry.name] ?? [{ id: "no-variants" }],
    scenarios: options.scenarios ?? [{ id: "default", note: "复用 manifest 声明的真实组件场景" }],
    containerSensitivity: "container-insensitive",
    support,
  };
}

type PagePreviewConfig = {
  name: string;
  /** Page-level composites still live in the kit's block group for the
   * Components section's own group labels; the section is what the review
   * surface groups by. */
  group?: KitGroupId;
  source: "page" | "composite";
  wide?: boolean;
  note: string;
  variants: readonly PreviewVariant[];
  states: readonly KitState[];
  /** States the real screen cannot enter: the explanation is shown instead of
   * mounting a substitute. Every key here must also be a PREVIEW_STATES id. */
  unsupported: Partial<Record<KitStateId, string>>;
};

/** A production page/page-level composite preview. Its renderer is resolved by
 * the generated preview registry from the wrapper exporting `name`; this
 * manifest stays metadata-only. */
export function pagePreview(config: PagePreviewConfig): PreviewEntry {
  const support = Object.fromEntries(PREVIEW_STATES.map((id) => {
    const state = config.states.find((candidate) => candidate.id === id);
    return [id, state
      ? { supported: true, props: { ...(state.props ?? {}), state: id } }
      : { supported: false, explanation: config.unsupported[id] ?? `${config.name} 未声明 ${id} 场景；不渲染替代状态。` }];
  })) as Record<KitStateId, PreviewSupport>;
  const source = config.source;
  return {
    name: config.name,
    group: config.group ?? "block",
    wide: config.wide ?? true,
    note: config.note,
    states: [...config.states],
    id: config.name,
    source,
    category: source === "page" ? "page" : "composite",
    section: sectionOf(source),
    tags: source === "page" ? ["layout", "shell", "navigation"] : ["container", "layout", "data-display"],
    variants: config.variants,
    scenarios: [{ id: "default", note: "真实生产屏幕 + 真实 fixture 状态" }],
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
  {
    ...pagePreview({
      name: "Conversation",
      source: "page",
      wide: true,
      note: "真实 Conversation 页面：Messages / TurnRow / 工具行 / ApprovalCard / Composer，由真实 ConversationView fixture 驱动。",
      variants: [
        { id: "wide", props: { wide: true } },
        { id: "compact", props: { wide: false } },
      ],
      states: [
        { id: "default" },
        { id: "loading" },
        { id: "empty" },
        { id: "error" },
        { id: "disabled" },
        { id: "success" },
      ],
      unsupported: {
        "permission-denied": "permission-denied: Conversation 自身没有权限面：session.read 在 App/Workspace 外层决定显示哪个屏幕，本页面不伪造权限拒绝。",
        expired: "expired: Conversation 没有过期场景；过期登录由 AuthGate 处理（P-3）。",
        press: "press: 页面级预览不声明按下状态：没有单一可按下控件代表整页。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "WorkNavigation",
      source: "composite",
      wide: true,
      note: "真实 WorkNavigation 页面级复合：Bots/Projects/Sessions 三种模式、Pin、搜索与加载/空/错误/权限面。",
      variants: [
        { id: "sessions", props: { mode: "sessions" } },
        { id: "bots", props: { mode: "bots" } },
        { id: "projects", props: { mode: "projects" } },
      ],
      states: [
        { id: "default" },
        { id: "loading" },
        { id: "empty" },
        { id: "error" },
        { id: "permission-denied" },
        { id: "success" },
      ],
      unsupported: {
        disabled: "disabled: WorkNavigation 没有整体禁用形态；单个菜单项禁用不构成页面状态。",
        expired: "expired: WorkNavigation 没有过期场景；登录过期由 AuthGate 处理（P-3）。",
        press: "press: 页面级预览不声明按下状态：没有单一可按下控件代表整页。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "SessionList",
      source: "composite",
      wide: true,
      note: "真实 SessionList 页面级复合：真实行、来源筛选、搜索、加载/空/错误/权限面。",
      variants: [
        { id: "wide", props: { wide: true } },
        { id: "compact", props: { wide: false } },
      ],
      states: [
        { id: "default" },
        { id: "loading" },
        { id: "empty" },
        { id: "error" },
        { id: "permission-denied" },
        { id: "success" },
      ],
      unsupported: {
        disabled: "disabled: SessionList 没有整体禁用形态；搜索/筛选是本地可用控件。",
        expired: "expired: SessionList 没有过期场景；登录过期由 AuthGate 处理（P-3）。",
        press: "press: 页面级预览不声明按下状态：没有单一可按下控件代表整页。",
      },
    }),
  },  {
    ...pagePreview({
      name: "SettingsScreen",
      source: "page",
      wide: true,
      note: "真实 SettingsScreen：模型接入 section + 两级导航树 + fixture 存储；状态由真实 store 信号驱动（loading / empty providers / error / permission）。",
      variants: [{ id: "models", props: { section: "models" } }, { id: "secrets", props: { section: "secrets" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "permission-denied" }],
      unsupported: {
        disabled: "disabled: SettingsScreen 没有整页禁用态；单个 section 的权限由 permission-denied 呈现。",
        expired: "expired: SettingsScreen 没有过期场景；登录过期由 AuthGate 处理。",
        success: "success: 设置页没有整页成功态；保存反馈由 section 的 inline notice 呈现。",
        press: "press: 页面级预览不声明按下状态：没有单一可按下控件代表整页。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "SettingsFrame",
      source: "composite",
      wide: true,
      note: "真实 SettingsFrame：设置内容框架 + 两级导航树（≥1280 停靠，<1280 首页树/左抽屉）+ 首页分组卡片。",
      variants: [{ id: "home", props: { section: null } }, { id: "section", props: { section: "models" } }],
      states: [{ id: "default" }],
      unsupported: {
        disabled: "disabled: SettingsFrame 是布局框架，没有禁用态。",
        loading: "loading: 框架本身不加载；读取面由 section/页面状态呈现。",
        empty: "empty: 首页六组与树始终存在，不声明空态。",
        error: "error: 框架没有错误态；错误在 section 内容里。",
        "permission-denied": "permission-denied: 权限面由 section gate 呈现，不在框架。",
        expired: "expired: 无过期场景。",
        success: "success: 框架没有成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "BoardPage",
      source: "page",
      wide: true,
      note: "真实 BoardPage / BoardSurface：queue / task / sync / automation 四个视图；状态由真实 boardStore + FixtureBoard 驱动。",
      variants: [
        { id: "queue", props: { boardView: "queue" } },
        { id: "task", props: { boardView: "queue", boardTask: "798" } },
        { id: "sync", props: { boardView: "sync" } },
        { id: "automation", props: { boardView: "automation" } },
      ],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "permission-denied" }, { id: "disabled" }],
      unsupported: {
        expired: "expired: BoardPage 没有过期场景。",
        success: "success: BoardPage 没有整页成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "GonePage",
      source: "page",
      wide: true,
      note: "真实 GonePage：已退役 /superagent 地址的 404 占位页（无独立数据读取）。",
      variants: [{ id: "no-variants" }],
      states: [{ id: "default" }],
      unsupported: {
        disabled: "disabled: GonePage 没有禁用态。",
        loading: "loading: GonePage 不加载数据。",
        empty: "empty: GonePage 是固定的 404 语义页。",
        error: "error: GonePage 本身即 404 占位，没有第二错误态。",
        "permission-denied": "permission-denied: GonePage 不做权限门。",
        expired: "expired: 无过期场景。",
        success: "success: 无成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "PluginsScreen",
      source: "page",
      wide: true,
      note: "真实 PluginsScreen：插件清单、详情折叠、触发器；状态由真实 store.loadPlugins + fixture 传输驱动（loading / empty / error / 403 permission）。",
      variants: [{ id: "aggregate", props: { pluginView: "aggregate" } }, { id: "single", props: { pluginView: "single" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "permission-denied" }],
      unsupported: {
        disabled: "disabled: PluginsScreen 没有整页禁用态；不可写由卡片按权限隐藏。",
        expired: "expired: 无过期场景。",
        success: "success: 清单即成功态，不另设整页 success。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "IdentityChapter",
      source: "page",
      wide: true,
      note: "真实 IdentityChapter：账号/权限组索引列 + 对象详情纸面；状态由真实 identityAccess + fixture 身份传输驱动。",
      variants: [{ id: "accounts", props: { section: "accounts" } }, { id: "groups", props: { section: "groups" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "permission-denied" }],
      unsupported: {
        disabled: "disabled: IdentityChapter 没有整页禁用态；写操作按权限隐藏。",
        expired: "expired: 无过期场景。",
        success: "success: 索引即成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "RecordsChapter",
      source: "page",
      wide: true,
      note: "真实 RecordsChapter：审计台账列表 + 详情；状态由真实 identityAccess + fixture 身份传输驱动（loading / empty / error / 403 / unavailable）。",
      variants: [{ id: "ledger", props: { recordsView: "ledger" } }, { id: "record", props: { recordsView: "record" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "permission-denied" }, { id: "disabled" }],
      unsupported: {
        expired: "expired: 无过期场景。",
        success: "success: 台账即成功态。",
        press: "press: 页面级预览不声明按下状态。",
        disabled: "disabled: RecordsChapter 的不可用面（404/405/501 待接入）以 disabled 呈现。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "TeamsChapter",
      source: "page",
      wide: true,
      note: "真实 TeamsChapter：团队索引 + 团队页 + 运行页；状态由真实 botAccess + fixture 身份传输驱动。",
      variants: [{ id: "index", props: { teamView: "index" } }, { id: "team", props: { teamView: "team" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "permission-denied" }],
      unsupported: {
        disabled: "disabled: TeamsChapter 没有整页禁用态。",
        expired: "expired: 无过期场景。",
        success: "success: 索引即成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "BooksChapterRoute",
      source: "composite",
      wide: true,
      note: "真实 BooksChapterRoute：按 store.route 路由到身份/记录/团队/运行/任务/退役页；无独立数据读取。",
      variants: [
        { id: "identity", props: { chapter: "identity" } },
        { id: "records", props: { chapter: "records" } },
        { id: "teams", props: { chapter: "teams" } },
        { id: "board", props: { chapter: "board" } },
        { id: "gone", props: { chapter: "gone" } },
      ],
      states: [{ id: "default" }],
      unsupported: {
        disabled: "disabled: 章路由是分支选择，没有禁用态。",
        loading: "loading: 路由本身不加载；各章有各自的加载态。",
        empty: "empty: 路由总会命中一个章；未知路由落到 fallback。",
        error: "error: 路由没有错误态；章节错误由章节状态呈现。",
        "permission-denied": "permission-denied: 权限面由各章 gate 呈现。",
        expired: "expired: 无过期场景。",
        success: "success: 无整页成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "EmployeeDetailPanel",
      source: "composite",
      wide: true,
      note: "真实 EmployeeDetailPanel：工作区主列的 Bot 详情（身份/能力/密钥/会话 tab）；状态由真实 botAccess + fixture 身份传输驱动。",
      variants: [{ id: "identity", props: { variant: "identity" } }, { id: "capabilities", props: { variant: "capabilities" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "error" }, { id: "permission-denied" }],
      unsupported: {
        disabled: "disabled: 详情面板没有整页禁用态；归档 Bot 的写操作按权限隐藏。",
        empty: "empty: Bot 详情不做空态（缺失回答 404/错误面）。",
        expired: "expired: 无过期场景。",
        success: "success: 详情即成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "TeamRunPage",
      source: "composite",
      wide: true,
      note: "真实 TeamRunPage：团队运行拓扑（队长/成员/事件/任务面板）；状态由真实 botAccess + fixture 运行投影驱动（loading=账本读取未决，empty=无摘要/事件/任务/子会话，error=500 账本读取）。",
      variants: [{ id: "run", props: { variant: "run" } }, { id: "task", props: { variant: "task" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }],
      unsupported: {
        "permission-denied": "permission-denied: 运行页把被拒的关系降级为 gaps（显示已读部分），没有独立的整页权限态；403 权限面由团队/员工章节呈现。",
        disabled: "disabled: 运行页没有整页禁用态。",
        expired: "expired: 无过期场景。",
        success: "success: 运行投影即成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "SessionStatusPane",
      source: "composite",
      wide: true,
      note: "真实 SessionStatusPane：打开会话的模型/用量/连接/工具/插件/交付物；状态由真实 store + fixture 驱动。",
      variants: [{ id: "ready", props: { runView: "ready" } }, { id: "streaming", props: { runView: "streaming" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }],
      unsupported: {
        disabled: "disabled: 状态栏没有整页禁用态；插件/交付物 403 以资源行错误呈现。",
        "permission-denied": "permission-denied: 状态栏跟随会话权限门（App/Workspace 外层的 session.read）。",
        expired: "expired: 无过期场景。",
        success: "success: 就绪即成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "SystemBarOverlays",
      source: "composite",
      wide: true,
      note: "真实 SystemBarOverlays：应用根层通知面板与声音设置浮层；默认关闭。",
      variants: [{ id: "closed", props: { overlayView: "closed" } }, { id: "warning", props: { overlayView: "warning" } }],
      states: [{ id: "default" }],
      unsupported: {
        disabled: "disabled: 浮层宿主没有禁用态。",
        loading: "loading: 宿主不加载。",
        empty: "empty: 宿主无空态。",
        error: "error: 宿主无错误态。",
        "permission-denied": "permission-denied: 宿主无权限面。",
        expired: "expired: 无过期场景。",
        success: "success: 无成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "CommandPalette",
      source: "composite",
      wide: true,
      note: "真实 CommandPalette：Mod+K 全局命令面板（会话/任务/命令/模型/设置/插件）；状态由真实 store.commandCatalog + fixture 传输驱动。",
      variants: [{ id: "default", props: { variant: "default" } }, { id: "results", props: { variant: "results" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "disabled" }],
      unsupported: {
        "permission-denied": "permission-denied: 命令可用性按行标注原因，不做整面板权限拒绝。",
        expired: "expired: 无过期场景。",
        success: "success: 结果列表即成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "SessionModelPicker",
      source: "composite",
      wide: true,
      note: "真实 SessionModelPicker：会话模型选择 Dialog（当前选择 / 租户默认 / 可执行模型列表）；状态由真实 registry + fixture 驱动。",
      variants: [{ id: "open", props: { variant: "open" } }, { id: "edit", props: { variant: "edit" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "disabled" }],
      unsupported: {
        "permission-denied": "permission-denied: 选择器读取失败以 error 呈现；model.read 权限门在设置页。",
        expired: "expired: 无过期场景。",
        success: "success: 可执行列表即成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "ShareDialog",
      source: "composite",
      wide: true,
      note: "真实 ShareDialog：资源共享 Dialog（共享列表 + 添加候选 + 撤销确认）；状态由真实 shares store + fixture 身份传输驱动。",
      variants: [{ id: "session", props: { shareTarget: "session" } }, { id: "bot", props: { shareTarget: "bot" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "permission-denied" }],
      unsupported: {
        disabled: "disabled: ShareDialog 没有整页禁用态；添加区在缺目录权限时降级说明。",
        expired: "expired: 无过期场景。",
        success: "success: 列表即成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "FreezeDialog",
      source: "composite",
      wide: true,
      note: "真实 FreezeDialog：会话冻结/解除冻结原因 Dialog；状态由生产 openSessionFreeze 打开。",
      variants: [{ id: "freeze", props: { variant: "freeze" } }, { id: "unfreeze", props: { variant: "unfreeze" } }],
      states: [{ id: "default" }],
      unsupported: {
        disabled: "disabled: 对话框没有整页禁用态；提交中由按钮 loading 呈现。",
        loading: "loading: 打开闸前无独立加载面。",
        empty: "empty: 无空态。",
        error: "error: 提交失败在对话框内 inline 错误呈现，不切整页状态。",
        "permission-denied": "permission-denied: 权限由打开入口门控，对话框内不重复权限面。",
        expired: "expired: 无过期场景。",
        success: "success: 成功即关闭，不画成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "DeleteDialog",
      source: "composite",
      wide: true,
      note: "真实 DeleteDialog：删除会话确认（kit AlertDialog）；由生产 requestDelete 打开。",
      variants: [{ id: "no-variants" }],
      states: [{ id: "default" }],
      unsupported: {
        disabled: "disabled: 确认框没有整页禁用态。",
        loading: "loading: 无加载态。",
        empty: "empty: 无空态。",
        error: "error: 删除失败以 store notice 呈现，确认框不切换状态。",
        "permission-denied": "permission-denied: 删除入口由 canDeleteSession 门控。",
        expired: "expired: 无过期场景。",
        success: "success: 确认即关闭。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "SandboxesSection",
      source: "composite",
      wide: true,
      note: "真实 SandboxesSection：设备 Sandbox 树 + 详情面板；状态由真实 store + sandbox 传输 stub 驱动（loading/empty/error/403）。",
      variants: [{ id: "tree", props: { sandboxView: "tree" } }, { id: "detail", props: { sandboxView: "detail" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "permission-denied" }],
      unsupported: {
        disabled: "disabled: Sandbox 树没有整页禁用态；写操作按 sandbox.manage 隐藏。",
        expired: "expired: 无过期场景。",
        success: "success: 树即成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "AttachmentRow",
      source: "composite",
      wide: true,
      note: "真实 AttachmentRow：附件行（缩略图生命周期 + 事实行 + 预览槽）；状态通过真实 source 注入。",
      variants: [{ id: "image", props: { attachmentKind: "image" } }, { id: "file", props: { attachmentKind: "file" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "permission-denied" }, { id: "disabled" }],
      unsupported: {
        expired: "expired: 附件行没有过期场景。",
        success: "success: 就绪行即成功态。",
        press: "press: 附件行预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "ChatViewEmbed",
      source: "composite",
      wide: true,
      note: "真实 KeelHarnessChatView：可嵌入聊天视图（Conversation + 可选导航/协作栏）；由真实 store + fixture 驱动。",
      variants: [{ id: "default", props: {} }, { id: "readonly", props: { readOnly: true } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "disabled" }],
      unsupported: {
        "permission-denied": "permission-denied: 嵌入视图自身不画权限面（宿主决定显示哪个界面）。",
        expired: "expired: 无过期场景。",
        success: "success: 可交互视图即成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "WorkspacePage",
      source: "page",
      wide: true,
      note: "真实工作区内容列：WorkspaceColumns（WorkNavigation + KeelHarnessChatView + SessionStatusPane）；由真实 store + fixture 驱动。",
      variants: [{ id: "workspace", props: { workspaceView: "workspace" } }, { id: "grouped", props: { workspaceView: "grouped" } }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "permission-denied" }],
      unsupported: {
        disabled: "disabled: 工作区没有整页禁用态；冻结会话由 Conversation 的 disabled 态呈现。",
        expired: "expired: 无过期场景。",
        success: "success: 工作区即成功态。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
  {
    ...pagePreview({
      name: "AuthGate",
      source: "page",
      wide: true,
      note: "真实 AuthGate / LoginScreen：required / bootstrap / must-change / 检查中 / 离线 / 403 权限 / 成功提示；只用真实 store 状态渲染，不提交假登录。",
      variants: [{ id: "no-variants" }],
      states: [{ id: "default" }, { id: "loading" }, { id: "empty" }, { id: "error" }, { id: "permission-denied" }, { id: "disabled" }],
      unsupported: {
        expired: "expired: 会话过期提示由同时到达的 login gate 状态呈现（authNotice），不单独设 expired。",
        success: "success: 登录成功的门内状态以 authNotice 呈现，不另设整页 success。",
        press: "press: 页面级预览不声明按下状态。",
      },
    }),
  },
];

/** 仅列真实 renderer 内部使用的子组件；生成器逐条验证运行时引用可达。 */
export const KIT_COMPOSITE_CHILDREN = [
  { parent: "Td", child: "TableCell" },
  { parent: "Th", child: "TableHead" },
  { parent: "TableHeaderRow", child: "TableHeader" },
  { parent: "TableHeaderRow", child: "TableRow" },
  { parent: "ComposerDock", child: "ComposerBackToBottomButton" },

] as const;

export const EXCLUDED_KIT_EXPORTS: Record<string, string> = {
  AlertVariant: "Type alias declared by web/src/ui/kit/components/alert.tsx; no runtime value or renderer.",
  AvatarSize: "Type alias declared by web/src/ui/kit/components/avatar.tsx; no runtime value or renderer.",
  BadgeVariant: "Type alias declared by web/src/ui/kit/components/badge.tsx; no runtime value or renderer.",
  ButtonVariant: "Type alias declared by web/src/ui/kit/components/button.tsx; no runtime value or renderer.",
  ButtonSize: "Type alias declared by web/src/ui/kit/components/button.tsx; no runtime value or renderer.",
  CommandAction: "Type alias declared by web/src/ui/kit/components/command.tsx; no runtime value or renderer.",
  DialogSize: "Type alias declared by web/src/ui/kit/components/dialog.tsx; no runtime value or renderer.",
  InputGroupAddonAlign: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/ai.tsx; no runtime value or renderer.",
  InputGroupAddonProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/ai.tsx; no runtime value or renderer.",
  InputGroupButtonProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/ai.tsx; no runtime value or renderer.",
  InputGroupInputProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/ai.tsx; no runtime value or renderer.",
  InputGroupOrientation: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/ai.tsx; no runtime value or renderer.",
  InputGroupProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/ai.tsx; no runtime value or renderer.",
  InputGroupTextareaProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/ai.tsx; no runtime value or renderer.",
  SpinnerSize: "Type alias declared by web/src/ui/kit/components/spinner.tsx; no runtime value or renderer.",
  ItemGroupProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/consumer.tsx; no runtime value or renderer.",
  ItemProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/consumer.tsx; no runtime value or renderer.",
  ItemSeparatorProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/consumer.tsx; no runtime value or renderer.",
  ListboxItem: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/consumer.tsx; no runtime value or renderer.",
  ListboxProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/consumer.tsx; no runtime value or renderer.",
  StatusTone: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/consumer.tsx; no runtime value or renderer.",
  StatusProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/consumer.tsx; no runtime value or renderer.",
  PasswordInputLabels: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/consumer.tsx; no runtime value or renderer.",
  PasswordInputProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/consumer.tsx; no runtime value or renderer.",
  ToolbarGroupFold: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarRule: "Interface declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarProps: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarGroupProps: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarSeparatorProps: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarItemProps: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  ToolbarOverflowProps: "Type alias declared by web/src/ui/kit/components/toolbar.tsx; no runtime value or renderer.",
  toolbarRule: "Toolbar separator style helper; not a renderable component.",
  SelectItem: "Type alias declared by web/src/ui/kit/components/select.tsx; no runtime value or renderer.",
  SheetSide: "Type alias declared by web/src/ui/kit/components/sheet.tsx; no runtime value or renderer.",
  MenuAction: "Type alias declared by web/src/ui/kit/components/dropdown-menu.tsx; no runtime value or renderer.",
  ControlSize: "Type alias declared by web/src/ui/kit/components/styles.tsx; no runtime value or renderer.",
  ToggleSize: "Type alias declared by web/src/ui/kit/components/toggle.tsx; no runtime value or renderer.",
  ToggleVariant: "Type alias declared by web/src/ui/kit/components/toggle.tsx; no runtime value or renderer.",
  NavStackProps: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/layout.tsx; no runtime value or renderer.",
  NavPageProps: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/layout.tsx; no runtime value or renderer.",
  PageHeaderProps: "Interface declared by third_party/nsh-solid-glass/src/sg/kit/consumer.tsx; no runtime value or renderer.",
  NavStackState: "Interface declared by web/.nsh/types/nsh/base.d.ts; no runtime value or renderer.",
  NavStackChangeEvent: "Interface declared by web/.nsh/types/nsh/base.d.ts; no runtime value or renderer.",
  createNavStack: "Navigation state factory; not a renderable component.",
  CellAlign: "Type alias declared by web/src/ui/kit/components/table.tsx; no runtime value or renderer.",
  BreadcrumbItem: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/navigation.tsx; no runtime value or renderer.",
  BreadcrumbProps: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/navigation.tsx; no runtime value or renderer.",
  CollapsibleProps: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/navigation.tsx; no runtime value or renderer.",
  CollapsibleVariant: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/navigation.tsx; no runtime value or renderer.",
  ScrollAreaProps: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/navigation.tsx; no runtime value or renderer.",
  SegmentedProps: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/navigation.tsx; no runtime value or renderer.",
  TabsProps: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/navigation.tsx; no runtime value or renderer.",
  NavItem: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/navigation.tsx; no runtime value or renderer.",
  TabOrientation: "Type alias declared by third_party/nsh-solid-glass/src/sg/kit/navigation.tsx; no runtime value or renderer.",
  ToastTone: "Type alias declared by web/src/ui/kit/components/toast.tsx; no runtime value or renderer.",
  ToastItem: "Interface declared by web/src/ui/kit/components/toast.tsx; no runtime value or renderer.",
  glassToastTone: "Toast tone mapping helper; not a renderable component.",
  KitResizablePanelGroupProps: "Interface declared by web/src/ui/kit/layout/resizable.tsx; no runtime value or renderer.",
  KitResizablePanelProps: "Interface declared by web/src/ui/kit/layout/resizable.tsx; no runtime value or renderer.",
  ResizeHandleCommand: "Type alias declared by web/src/ui/kit/layout/resizable.tsx; no runtime value or renderer.",
  ResizeHandleValue: "Interface declared by web/src/ui/kit/layout/resizable.tsx; no runtime value or renderer.",
  PaneRange: "Interface declared by web/src/ui/kit/layout/resizable-pane.tsx; no runtime value or renderer.",
  PaneRole: "Type alias declared by web/src/ui/kit/layout/resizable-pane.tsx; no runtime value or renderer.",
  PaneStep: "Type alias declared by web/src/ui/kit/layout/resizable-pane.tsx; no runtime value or renderer.",
  ShellHost: "Type alias declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  ShellMacosBackdrop: "Interface declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  ShellMaterialKind: "Type alias declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  ShellMaterialPlan: "Interface declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  ShellSurface: "Type alias declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  ShellWindowBackdrop: "Interface declared by web/src/ui/kit/layout/materials.ts; no runtime value or renderer.",
  ConversationColumnProps: "Interface declared by web/src/ui/kit/layout/conversation-column.tsx; no runtime value or renderer.",
  ConversationStatusRailProps: "Interface declared by web/src/ui/kit/layout/conversation-column.tsx; no runtime value or renderer.",
  ComposerDockProps: "Interface declared by web/src/ui/kit/layout/composer-dock.tsx; no runtime value or renderer.",
  ComposerSurfaceProps: "Interface declared by web/src/ui/kit/layout/composer-dock.tsx; no runtime value or renderer.",
  MotionProperty: "Type alias declared by web/src/ui/kit/tokens.ts; no runtime value or renderer.",
  CONVERSATION_AUTO_COLLAPSE_RESIZE_IDLE_MS: "Layout timing constant; not a renderable component.",
  CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX: "Layout threshold; not a renderable component.",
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
  sidePaneFitWidthPx: "Workspace layout decision function; not a renderable component.",
  sidePaneFitsWidth: "Workspace layout decision function; not a renderable component.",
  sidePaneRangeWithinConversationFloor: "Pane math helper; not a renderable component.",
  bandHeight: "Resize geometry helper; not a renderable component.", box: "Token geometry helper; not a renderable component.",
  mergeStyle: "Style helper; not a renderable component.",
  clampMaxSize: "Resize math helper; not a renderable component.", clampPaneWidth: "Pane math helper; not a renderable component.",
  color: "Design token map; not a renderable component.", column: "Table layout helper; not a renderable component.",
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
  iconSize: "Token map; not a renderable component.", invalidRing: "Style helper; not a renderable component.", lineHeight: "Token map; not a renderable component.", menuRow: "Style helper; not a renderable component.",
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
  SETTINGS_CONTENT_MAX_WIDTH_PX: "Layout measurement constant; not a renderable component.",
  SETTINGS_NAV_WIDTH_PX: "Layout measurement constant; not a renderable component.",
  providerLogoPadding: "Provider logo safe-padding token map (base #713); not a renderable component.",

  space: "Token map; not a renderable component.", stepPaneWidth: "Pane math helper; not a renderable component.", tracking: "Token map; not a renderable component.", touchFloor: "Touch target helper; not a renderable component.", touchHeightProp: "Touch target helper; not a renderable component.", touchStyle: "Touch target helper; not a renderable component.", touchTarget: "Touch target helper; not a renderable component.", touchTargetStyle: "Touch target helper; not a renderable component.", typeScale: "Token map; not a renderable component.", useMotion: "Motion hook; not a renderable component.", weight: "Token map; not a renderable component.", withoutUndefined: "Props helper; not a renderable component.", workshop: "Layout token map; not a renderable component.",
  WORKSPACE_SHELL_HEADER_HEIGHT_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX: "Layout breakpoint; not a renderable component.", zIndex: "Token map; not a renderable component.",
};

export const COMPONENTS_MANIFEST: PreviewEntry[] = [...KIT_MANIFEST.map((entry) => previewEntry(entry)), ...PREVIEW_MANIFEST];

/** Canonical preview manifest contract consumed by the registry generator. */
export const COMPONENTS_PREVIEW_MANIFEST: ComponentsPreviewManifest = { entries: COMPONENTS_MANIFEST, excludedExports: EXCLUDED_KIT_EXPORTS };
