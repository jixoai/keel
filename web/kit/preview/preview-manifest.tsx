import { KIT_MANIFEST, type KitEntry } from "../kit-manifest";
type KitStateId = typeof PREVIEW_STATES[number];
export const PREVIEW_STATES = ["default", "loading", "empty", "error", "permission-denied", "disabled", "expired", "success", "press"] as const;
export type PreviewSource = "kit" | "preview";
export type PreviewVariant = { id: string; props?: Record<string, unknown> };
export type PreviewScenario = { id: string; containerWidth?: 320 | 720; note: string };
export type PreviewSupport = { supported: true; props?: Record<string, unknown> } | { supported: false; explanation: string };
export type PreviewEntry = KitEntry & {
  id: string;
  source: PreviewSource;
  category: "primitive" | "composite";
  variants: readonly PreviewVariant[];
  scenarios: readonly PreviewScenario[];
  containerSensitivity: "container-sensitive" | "container-insensitive";
  support: Record<KitStateId, PreviewSupport>;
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
    variants: [{ id: "no-variants" }],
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
];

export const EXCLUDED_KIT_EXPORTS: Record<string, string> = {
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
  ContextMenuSeparator: "Covered as a composite child of ContextMenu.",
  IconButton: "Public icon action component; renderable preview is required.",
  FieldGroup: "Covered as a public composite child of form field composition.",
  InputGroup: "Covered as a public composite child of form input composition.",
  InputGroupAddon: "Covered as a public composite child of form input composition.",
  InputGroupButton: "Covered as a public composite child of form input composition.",
  InputGroupInput: "Covered as a public composite child of form input composition.",
  InputGroupText: "Covered as a public composite child of form input composition.",
  InputGroupTextarea: "Covered as a public composite child of form input composition.",
  ToastViewport: "Covered as a public composite child of Toast.",
  TooltipText: "Covered as a public composite child of Tooltip.",
  PANE_SEPARATOR_LAYOUT_PX: "Pane measurement constant; not a renderable component.",
  step: "Progress helper type/function; not a renderable component.",
  TableHeader: "Public table structural component; covered as child of Table.",
  AccordionHeader: "Accordion structural composition helper; covered as a child of AccordionItem.",
  AccordionPanel: "Accordion structural composition helper; covered as a child of AccordionItem.",
  AccordionTrigger: "Accordion structural composition helper; covered as a child of AccordionItem.",
  alpha: "Token opacity utility; not a renderable component.",
  assertCellWidth: "Table layout assertion helper; not a renderable component.",
  assertTemplateFitsRow: "Table layout assertion helper; not a renderable component.",
  autoCollapseDecision: "Workspace layout decision function; not a renderable component.",
  bandHeight: "Resize geometry helper; not a renderable component.", box: "Token geometry helper; not a renderable component.",
  BreadcrumbEllipsis: "No public renderable export is declared; confirm scan classification.", buttonFace: "Button style helper; not a renderable component.",
  ButtonGroup: "Covered as a public composite child through the manifest child inventory.",
  clampMaxSize: "Resize math helper; not a renderable component.", clampPaneWidth: "Pane math helper; not a renderable component.",
  clampWorkspaceSidebarWidth: "Sidebar math helper; not a renderable component.", color: "Design token map; not a renderable component.", column: "Table layout helper; not a renderable component.",
  COMPOSER_BACK_TO_BOTTOM_GAP_PX: "Layout measurement constant; not a renderable component.", COMPOSER_BACK_TO_BOTTOM_SIZE_PX: "Layout measurement constant; not a renderable component.",
  COMPOSER_DOCK_INSET_PX: "Layout measurement constant; not a renderable component.", COMPOSER_SHELL_PADDING_PX: "Layout measurement constant; not a renderable component.",
  COMPOSER_SHELL_RADIUS_PX: "Layout measurement constant; not a renderable component.", ComposerBackToBottomButton: "Covered as a public composite child through the manifest child inventory.",
  ComposerSurface: "Covered as a public composite child through the manifest child inventory.",
  controlFieldHeight: "Control token helper; not a renderable component.", controlHeight: "Control token helper; not a renderable component.", controlIconSize: "Control token helper; not a renderable component.",
  controlPadding: "Control token helper; not a renderable component.", controlRadius: "Control token helper; not a renderable component.", corners: "Token map; not a renderable component.",
  defaultPaneWidth: "Pane math helper; not a renderable component.", disabledOpacity: "Token opacity helper; not a renderable component.", fieldShell: "Field style helper; not a renderable component.",
  focusRing: "Style helper; not a renderable component.", focusRingInset: "Style helper; not a renderable component.", font: "Token map; not a renderable component.",
  GLASS_BLUR: "Style constant; not a renderable component.", GLASS_BLUR_CONTROL: "Style constant; not a renderable component.", glassBlur: "Style helper; not a renderable component.",
  glassBlurFor: "Style helper; not a renderable component.", glassCard: "Style helper; not a renderable component.", glassControl: "Style helper; not a renderable component.",
  glassField: "Style helper; not a renderable component.", glassGroove: "Style helper; not a renderable component.", glassKnob: "Style helper; not a renderable component.",
  glassPanel: "Style helper; not a renderable component.", glassPopover: "Style helper; not a renderable component.", glassPrimary: "Style helper; not a renderable component.",
  glassState: "Style helper; not a renderable component.", glassStateFill: "Style helper; not a renderable component.", glassTabsActive: "Style helper; not a renderable component.",
  glassTabsTray: "Style helper; not a renderable component.", hairline: "Style helper; not a renderable component.", handleDragJustEnded: "Resize interaction helper; not renderable.",
  iconSize: "Token map; not a renderable component.", initialsOf: "Avatar text helper; not a renderable component.", invalidRing: "Style helper; not a renderable component.",
  KbdCap: "Covered as a public composite child through the manifest child inventory.", lineHeight: "Token map; not a renderable component.", menuRow: "Style helper; not a renderable component.",
  motion: "Token map; not a renderable component.", offset: "Token map; not a renderable component.", overlay: "Token map; not a renderable component.", overlayHeight: "Layout token; not a renderable component.",
  PANE_BREAKPOINT_DESKTOP_PX: "Pane threshold constant; not a renderable component.", PANE_BREAKPOINT_PHONE_PX: "Pane threshold constant; not a renderable component.",
  PANE_BREAKPOINT_TABLET_PX: "Pane threshold constant; not a renderable component.", PANE_BREAKPOINT_WIDE_PX: "Pane threshold constant; not a renderable component.",
  PANE_HANDLE_LABELS: "Pane metadata; not a renderable component.", PANE_WIDTH_STORAGE_KEYS: "Storage key map; not a renderable component.",
  paneCollapseBelowPx: "Pane math helper; not a renderable component.", paneFloor: "Pane math helper; not a renderable component.", paneMaxRatio: "Token map; not a renderable component.", paneRange: "Pane math helper; not a renderable component.",
  paneStep: "Pane math helper; not a renderable component.", paneTokenMax: "Pane math helper; not a renderable component.", paneVisible: "Pane math helper; not a renderable component.", paneWidth: "Token map; not a renderable component.",
  popupSurface: "Style helper; not a renderable component.", radius: "Token map; not a renderable component.", ResizableFocusedHandle: "Internal focus context; not a renderable component.",
  ResizableGroupWidth: "Internal width context; not a renderable component.", RESIZE_HANDLE_BAND_PX: "Resize geometry constant; not a renderable component.", RESIZE_HANDLE_GRIP_HIT_SLOP_PX: "Resize geometry constant; not a renderable component.",
  RESIZE_HANDLE_GRIP_INSET_PX: "Resize geometry constant; not a renderable component.", RESIZE_HANDLE_GRIP_PX: "Resize geometry constant; not a renderable component.", RESIZE_HANDLE_INDICATOR_PX: "Resize geometry constant; not a renderable component.",
  RESIZE_HANDLE_KEYBOARD_COARSE_STEP_PX: "Resize geometry constant; not a renderable component.", RESIZE_HANDLE_KEYBOARD_FINE_STEP_PX: "Resize geometry constant; not a renderable component.", RESIZE_HANDLE_KEYBOARD_STEP_PX: "Resize geometry constant; not a renderable component.",
  ResizeHandleKeyBindings: "Covered as a public composite child through the manifest child inventory.", ResizePaneGrip: "Covered as a public composite child through the manifest child inventory.", resizeHandleStepPx: "Resize interaction helper; not renderable.",
  row: "Table layout helper; not a renderable component.", rowHeight: "Table layout token; not renderable.", SETTINGS_BREADCRUMB_HEIGHT_PX: "Layout measurement constant; not a renderable component.",
  SETTINGS_CONTENT_MAX_WIDTH_PX: "Layout measurement constant; not a renderable component.", SETTINGS_RAIL_WIDE_MIN_WINDOW_PX: "Layout threshold; not a renderable component.", SETTINGS_RAIL_WIDE_WIDTH_PX: "Layout measurement constant; not a renderable component.", SETTINGS_RAIL_WIDTH_PX: "Layout measurement constant; not a renderable component.",
  SETTINGS_SECTION_STORAGE_KEY: "Production settings persistence key; not a renderable component.", SIDE_PANE_EXPANDED_RATIO: "Layout ratio constant; not a renderable component.", SIDE_PANE_MAX_RATIO: "Layout ratio constant; not a renderable component.",
  SIDE_PANE_MIN_WIDTH_PX: "Layout measurement constant; not a renderable component.", SIDEBAR_HANDLE_INDEX: "Layout index constant; not a renderable component.", SidebarCollapseStrip: "Covered as a public composite child through the manifest child inventory.",
  space: "Token map; not a renderable component.", stepPaneWidth: "Pane math helper; not a renderable component.", tableCellCount: "Table layout helper; not a renderable component.", tableCellLayout: "Table layout helper; not a renderable component.",
  tableRowLayout: "Table layout helper; not a renderable component.", tableTrackCount: "Table layout helper; not a renderable component.", TableCaption: "Covered as a public composite child through the manifest child inventory.", TableCell: "Covered as a public composite child through the manifest child inventory.",
  TableFooter: "Covered as a public composite child through the manifest child inventory.", TableHead: "Covered as a public composite child through the manifest child inventory.", TableRow: "Covered as a public composite child through the manifest child inventory.",
  tokenPaneWidth: "Pane math helper; not a renderable component.", tracking: "Token map; not a renderable component.", touchFloor: "Touch target helper; not a renderable component.", touchHeightProp: "Touch target helper; not a renderable component.", touchStyle: "Touch target helper; not a renderable component.", touchTarget: "Touch target helper; not a renderable component.", touchTargetStyle: "Touch target helper; not a renderable component.", typeScale: "Token map; not a renderable component.", useMotion: "Motion hook; not a renderable component.", weight: "Token map; not a renderable component.", withoutUndefined: "Props helper; not a renderable component.", workshop: "Layout token map; not a renderable component.",
  WORKSPACE_SHELL_DRAWER_MAX_WIDTH_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SHELL_HEADER_HEIGHT_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX: "Layout breakpoint; not a renderable component.", WORKSPACE_SIDEBAR_COLLAPSE_TRANSITION_MS: "Motion constant; not a renderable component.", WORKSPACE_SIDEBAR_COLLAPSED_WIDTH_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SIDEBAR_COLLAPSED_WIDTH_WINDOWS_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SIDEBAR_DEFAULT_WIDTH_PX: "Layout measurement constant; not a renderable component.", WORKSPACE_SIDEBAR_MAX_RATIO: "Layout ratio; not a renderable component.", WORKSPACE_SIDEBAR_MIN_WIDTH_PX: "Layout measurement constant; not a renderable component.", workspacePanelRadiusPx: "Layout style helper; not a renderable component.", workspaceResizeHandleInsetPx: "Layout style helper; not a renderable component.", workspaceSidebarCollapsedWidthPx: "Layout math helper; not a renderable component.", zIndex: "Token map; not a renderable component.",
};

export const COMPONENTS_MANIFEST: PreviewEntry[] = [...KIT_MANIFEST.map((entry) => previewEntry(entry)), ...PREVIEW_MANIFEST];

