// Preview-only Shell / MultiLayers composition. It composes real kit
// primitives into the fixed semantic layer contract (system, primary, context,
// action, overlay), with desktop parallel surfaces and a mobile focused context
// layer. It never replaces a production shell and never writes storage.
// The chrome surfaces read the production material plan (#381/#388/#396):
// macOS Liquid Glass / Vibrancy, Windows Mica, web gradient fallback. The
// primary navigation follows the macOS sidebar baseline: a 208px labelled list
// with a section kicker and selected glass pill on desktop, four bottom tabs on
// the phone; no production file is modified.
import { Scroll, Text, View, effect, host, platform, signal, windowSize, type ViewRef } from "nsh";
import { Avatar } from "../../src/ui/kit/components/avatar";
import { Badge } from "../../src/ui/kit/components/badge";
import { Button } from "../../src/ui/kit/components/button";
import { Separator } from "../../src/ui/kit/components/separator";
import { glassState } from "../../src/ui/kit/components/styles";
import { Icon } from "../../src/ui/icons";
import { alpha, color, column, font, paneWidth, radius, rowHeight, space, tracking, typeScale, weight, workshop, zIndex } from "../../src/ui/kit/tokens";
import { currentShellHost, resolveShellMaterial, shellSurfaceStyle } from "../../src/ui/kit/layout/materials";
import { ListPreview } from "./list-preview";
import { shellLayerModel } from "./shell-layers";

type ShellLayout = "auto" | "desktop" | "mobile";
type ShellState = "default" | "loading" | "empty" | "error" | "permission-denied";

const NAV_ITEMS: ReadonlyArray<{ id: string; label: string; icon: "panel" | "message" | "file" | "settings" }> = [
  { id: "workbench", label: "工作台", icon: "panel" },
  { id: "sessions", label: "会话", icon: "message" },
  { id: "files", label: "文件", icon: "file" },
  { id: "settings", label: "设置", icon: "settings" },
];

const ACTIVITY_ROWS: readonly string[] = [
  "09:40 · 复核 Select 锚定弹层的坐标",
  "09:12 · 更新 Presentation World 展示布局",
  "08:55 · 验收 ListPreview 加载骨架",
  "08:31 · 同步 Shell 层模型到预览",
  "昨天 · 新增多标签筛选与 Inspector",
  "昨天 · 修正浅色模式对比度",
  "周一 · 拆出三 Player 画布架构",
  "周一 · 完成无缩放浮层展示",
  "周日 · 补齐复合列表空态与错误态",
  "周日 · 验证移动端底部 Inspector 布局",
  "周六 · 统一 4px 间距令牌",
  "周六 · 修复深色模式文字对比度",
  "周五 · 补充 Button 尺寸变体",
  "周五 · 接入 Overlay URL 控制",
  "周四 · 建立预览清单多标签",
  "周四 · 验证组件容器宽度场景",
  "周三 · 核对浮层 URL 参数格式",
  "周三 · 修复弹出层锚定定位",
  "周二 · 补齐 Tooltip 变体展示",
  "周二 · 添加 Segmented 尺寸切换",
  "周一 · 完善 InputGroup 尺寸示例",
  "周一 · 整理预览构建脚本",
  "周日 · 记录 OpenSpec 原话与任务",
  "周六 · 检查 Shell 层模型声明",
  "周五 · 验证移动端聚焦层返回",
  "周四 · 验证阻断遮罩焦点恢复",
  "周三 · 校准主工作区滚动归属",
];

const STATE_LABEL: Record<ShellState, string> = {
  default: "正常",
  loading: "加载中",
  empty: "空列表",
  error: "错误",
  "permission-denied": "权限不足",
};

const post = (name: string, data: unknown) => {
  if (host.available()) host.post(name, data as any);
};

function FocusableButton(props: { testID: string; label: string; variant?: "outline" | "default"; accessibilityLabel?: string; onPress: () => void; assignRef: (node: ViewRef) => void }) {
  return <View
    testID={props.testID}
    ref={(node) => { props.assignRef(node); }}
    focusable
    role="button"
    accessibilityLabel={props.accessibilityLabel ?? props.label}
    onPress={props.onPress}
    onKeyDown={(event) => { if (event.key === "Enter" || event.key === " ") props.onPress(); }}
    focusStyle={{ borderRadius: radius.md, outlineStyle: "solid", outlineWidth: 2, outlineColor: color.ring, outlineOffset: 2 }}
    style={{ alignSelf: "flex-start", borderRadius: radius.md }}
  >
    <Button variant={props.variant} size="sm" label={props.label} accessibilityLabel={props.accessibilityLabel ?? props.label} onPress={props.onPress} />
  </View>;
}

function stateOf(raw: string | undefined): ShellState {
  if (raw === "loading" || raw === "empty" || raw === "error" || raw === "permission-denied") return raw;
  return "default";
}

export function ShellPreview(props: { state?: string; layout?: ShellLayout; fullscreen?: boolean }) {
  const state = () => stateOf(props.state);
  const isMobile = () => props.layout === "mobile" || (props.layout !== "desktop" && windowSize().width < 1024);
  const sidebarWidth = () => props.fullscreen ? paneWidth.leftNav.default : paneWidth.leftNav.min;
  const contextWidth = () => props.fullscreen ? column.index : column.rail;
  const topbarMaterial = resolveShellMaterial({ host: currentShellHost(), surface: "topbar", version: platform.version });
  const navMaterial = resolveShellMaterial({ host: currentShellHost(), surface: "nav", version: platform.version });

  const activeNav = signal("工作台");
  const contextOpen = signal(!isMobile());
  const overlayOpen = signal(false);
  const layerPanelOpen = signal(false);
  const focusContext = signal(false);
  const restoreContextFocus = signal(false);
  const focusOverlay = signal(false);
  const restoreOverlayFocus = signal(false);
  const createdCount = signal(0);
  const overlayConfirmed = signal(false);

  let openContextRef: ViewRef | null = null;
  let openOverlayRef: ViewRef | null = null;
  let contextRef: ViewRef | null = null;
  let overlayRef: ViewRef | null = null;

  let lastMobile = isMobile();
  effect(() => {
    const mobile = isMobile();
    if (mobile !== lastMobile) {
      lastMobile = mobile;
      contextOpen.set(!mobile);
    }
  });

  const openContext = () => {
    contextOpen.set(true);
    focusContext.set(true);
  };
  const closeContext = () => {
    if (!contextOpen()) return;
    contextOpen.set(false);
    restoreContextFocus.set(true);
  };
  const openOverlay = () => {
    overlayOpen.set(true);
    focusOverlay.set(true);
  };
  const closeOverlay = (confirmed = false) => {
    if (!overlayOpen()) return;
    if (confirmed) overlayConfirmed.set(true);
    overlayOpen.set(false);
    restoreOverlayFocus.set(true);
  };

  effect(() => {
    if (focusContext() && contextOpen()) {
      focusContext.set(false);
      contextRef?.focus();
    }
    if (!contextOpen() && restoreContextFocus()) {
      restoreContextFocus.set(false);
      openContextRef?.focus();
    }
  });

  effect(() => {
    if (focusOverlay() && overlayOpen()) {
      focusOverlay.set(false);
      overlayRef?.focus();
    }
    if (!overlayOpen() && restoreOverlayFocus()) {
      restoreOverlayFocus.set(false);
      openOverlayRef?.focus();
    }
  });

  const stateLabel = () => STATE_LABEL[state()];
  const stateBadgeVariant = () => state() === "error" ? "destructive" : state() === "permission-denied" ? "warning" : state() === "loading" ? "info" : state() === "empty" ? "secondary" : "success";
  const listState = () => state() === "default" ? "default" : state();

  const layerButton = (kind: string, stateValue: string) => stateValue === "blocking" ? "destructive" : stateValue === "focused" ? "default" : stateValue === "active" ? "success" : stateValue === "hidden" ? "ghost" : "secondary";

  const systemBar = <View testID="shell-system-layer" macos={topbarMaterial.macos} style={{ flexDirection: "row", alignItems: "center", gap: space.sm, height: workshop.systemBarHeight, paddingHorizontal: isMobile() ? space.md : space.lg, borderBottomWidth: 1, borderColor: alpha(color.headerBorder, 0.9), ...shellSurfaceStyle(topbarMaterial) }}>
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, minWidth: 0 }}>
      <View style={{ width: 24, height: 24, borderRadius: radius.sm, backgroundColor: color.primary, alignItems: "center", justifyContent: "center" }}>
        <Text style={{ fontSize: typeScale.xs, fontWeight: weight.bold, color: color.primaryForeground }}>K</Text>
      </View>
      <Text testID="shell-brand" style={{ fontSize: typeScale.brand, fontWeight: weight.bold, letterSpacing: tracking.brand, color: color.foreground }}>KEEL</Text>
      <Text testID="shell-breadcrumb" style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>{activeNav()}</Text>
    </View>
    <View style={{ flex: 1 }} />
    <Badge testID="shell-state-badge" variant={stateBadgeVariant()} label={stateLabel()} />
    <Button testID="shell-layers-toggle" size="sm" variant={layerPanelOpen() ? "secondary" : "ghost"} label="层" accessibilityLabel="查看层模型" onPress={() => layerPanelOpen.set(!layerPanelOpen())} />
    <If when={props.fullscreen === true}>
      <Button testID="shell-exit" size="sm" variant="outline" label="返回画布" onPress={() => post("preview.exitShell", null)} />
    </If>
    <If when={!isMobile()}>
      <Avatar name="你" size="sm" />
    </If>
  </View>;

  const sidebar = <If when={!isMobile()}>
    <View testID="shell-sidebar-layer" accessibilityLabel="一级导航" macos={navMaterial.macos} style={{ width: sidebarWidth(), flexShrink: 0, paddingHorizontal: space.sm, paddingTop: space.md, paddingBottom: space.md, gap: space.xxs, borderRightWidth: 1, borderColor: color.sidebarBorder, boxShadow: `inset -1px 0 0 ${color.glassEdge}`, ...shellSurfaceStyle(navMaterial) }}>
      <Text testID="shell-nav-kicker" style={{ fontFamily: font.mono, fontSize: typeScale.sm, letterSpacing: tracking.heading, color: color.shellMaterialMuted, paddingHorizontal: space.sm, paddingBottom: space.sm }}>导航</Text>
      <Each of={NAV_ITEMS} key={(item) => item.id}>
        {(item) => <Button testID={`shell-nav-${item().id}`} variant="ghost" accessibilityLabel={item().label} selected={activeNav() === item().label} onPress={() => activeNav.set(item().label)} hoverStyle={{ backgroundColor: color.hover }} activeStyle={{ backgroundColor: color.glassStateArmed }} style={{ width: "100%", height: rowHeight.line, justifyContent: "flex-start", alignItems: "center", gap: space.md, paddingHorizontal: space.md, borderRadius: radius.md, ...(activeNav() === item().label ? glassState() : {}) }}>
          <Icon name={item().icon} size={16} tint={activeNav() === item().label ? color.foreground : color.shellMaterialMuted} />
          <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.base, fontWeight: activeNav() === item().label ? weight.semibold : weight.regular, color: activeNav() === item().label ? color.foreground : color.shellMaterialMuted, numberOfLines: 1, textOverflow: "ellipsis" }}>{item().label}</Text>
        </Button>}
      </Each>
      <View style={{ flex: 1 }} />
      <Text style={{ fontSize: typeScale["2xs"], color: color.shellMaterialMuted, paddingHorizontal: space.sm }}>{`上下文层 · ${contextOpen() ? "并行展开" : "已收起"}`}</Text>
    </View>
  </If>;

  // The macOS mobile bar stays 65px: 48px tab + 2×space.md (8px) + 1px border.
  const mobileNav = <If when={isMobile()}>
    <View testID="shell-mobile-nav" accessibilityLabel="一级导航" macos={navMaterial.macos} style={{ flexDirection: "row", alignItems: "center", gap: space.xxs, paddingHorizontal: space.sm, paddingTop: space.md, paddingBottom: space.md, borderTopWidth: 1, borderColor: color.sidebarBorder, ...shellSurfaceStyle(navMaterial) }}>
      <Each of={NAV_ITEMS} key={(item) => item.id}>
        {(item) => <Button testID={`shell-mobile-tab-${item().id}`} variant="ghost" accessibilityLabel={item().label} selected={activeNav() === item().label} onPress={() => activeNav.set(item().label)} style={{ flex: 1, minWidth: 0, height: 48, flexDirection: "column", alignItems: "center", justifyContent: "center", gap: space.xs, paddingHorizontal: space.xs, borderRadius: radius.lg, ...(activeNav() === item().label ? { backgroundColor: color.sidebarAccent, borderWidth: 1, borderColor: color.glassEdge } : {}) }}>
          <Icon name={item().icon} size={20} tint={activeNav() === item().label ? color.brand : color.shellMaterialMuted} />
          <Text style={{ fontSize: typeScale.sm, fontWeight: activeNav() === item().label ? weight.semibold : weight.regular, color: activeNav() === item().label ? color.sidebarAccentForeground : color.shellMaterialMuted }}>{item().label}</Text>
        </Button>}
      </Each>
    </View>
  </If>;

  const buildContextBody = (rootOverlay: boolean) => <If when={contextOpen()}>
    <View testID={"shell-context-layer"} ref={(node) => { contextRef = node; }} focusable accessibilityLabel="上下文层" style={rootOverlay ? {
      position: "absolute",
      left: 0,
      right: 0,
      top: workshop.systemBarHeight,
      bottom: 0,
      zIndex: zIndex.sheet,
      backgroundColor: color.background,
    } : {
      width: contextWidth(),
      flexShrink: 0,
      borderLeftWidth: 1,
      borderColor: color.sidebarBorder,
      backgroundColor: color.panel,
    }}>
      <View style={{ minHeight: workshop.headerHeight, flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.lg, paddingVertical: space.sm, borderBottomWidth: 1, borderColor: alpha(color.border, 0.8) }}>
        <Button testID="shell-context-close" size="sm" variant="ghost" icon={isMobile() ? "chevron-left" : undefined} label={isMobile() ? "返回" : "关闭"} accessibilityLabel={isMobile() ? "返回主工作区" : "关闭上下文层"} onPress={closeContext} />
        <Text testID="shell-context-title" style={{ flex: 1, fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>上下文</Text>
      </View>
      <Scroll testID="shell-context-scroll" style={{ flex: 1 }} contentStyle={{ padding: space.lg, gap: space.lg }}>
        <View style={{ gap: space.sm, padding: space.lg, borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.card }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <Avatar name="林澈" />
            <View style={{ flex: 1, gap: space.xxs }}>
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>修复 Select 弹层锚定</Text>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>上下文详情 · 主层保持挂载</Text>
            </View>
          </View>
          <Badge testID="shell-context-state" variant={stateBadgeVariant()} label={`工作状态 · ${stateLabel()}`} style={{ alignSelf: "flex-start" }} />
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>打开上下文层时聚焦此层；返回或关闭后焦点回到触发它的「打开上下文」操作，主工作区滚动位置保持不变。</Text>
        </View>
        <View style={{ gap: space.sm }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>层规则</Text>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>桌面：主工作区与上下文层并行；移动端：上下文层覆盖主层成为焦点层，返回后恢复。</Text>
          <Separator />
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>滚动归属：仅主工作区或上下文层内部滚动，外层文档不滚动。</Text>
        </View>
      </Scroll>
    </View>
  </If>;

  const actionBar = <View testID="shell-action-layer" macos={topbarMaterial.macos} style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.lg, paddingVertical: space.md, borderTopWidth: 1, borderColor: alpha(color.headerBorder, 0.9), ...shellSurfaceStyle(topbarMaterial) }}>
    <View style={{ flex: 1, gap: space.xxs, minWidth: 0 }}>
      <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.foreground }}>主操作</Text>
      <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>{createdCount() > 0 ? `已新建 ${createdCount()} 个会话` : overlayConfirmed() ? "遮罩确认已提交" : "保持固定可达"}</Text>
    </View>
    <If when={overlayConfirmed()}>
      <Badge testID="shell-overlay-result" variant="success" label="已提交" />
    </If>
    <FocusableButton testID="shell-open-overlay" variant="outline" label="打开遮罩" accessibilityLabel="打开阻断遮罩层" onPress={openOverlay} assignRef={(node) => { openOverlayRef = node; }} />
    <Button testID="shell-primary-action" size="sm" label="新建会话" icon="plus" disabled={state() === "loading"} onPress={() => createdCount.set(createdCount() + 1)} />
  </View>;

  const layerPanel = <If when={layerPanelOpen()}>
    <View testID="shell-layer-model" style={{ position: "absolute", top: workshop.systemBarHeight + space.sm, right: space.md, width: 240, zIndex: zIndex.popover, padding: space.md, gap: space.sm, borderWidth: 1, borderColor: color.border, borderRadius: radius.lg, backgroundColor: color.popover, boxShadow: `0 12px 32px ${alpha(color.foreground, 0.14)}` }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>层模型</Text>
        <Button testID="shell-layer-model-close" size="sm" variant="ghost" label="关闭" onPress={() => layerPanelOpen.set(false)} />
      </View>
      <Each of={shellLayerModel({ mobile: isMobile(), contextOpen: contextOpen(), overlayOpen: overlayOpen() })} key={(entry) => entry.kind}>
        {(entry) => <View testID={`shell-layer-${entry().kind}`} style={{ gap: space.xxs }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
            <Text style={{ flex: 1, fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.foreground }}>{entry().kind}</Text>
            <Badge variant={layerButton(entry().kind, entry().state)} label={entry().state} />
          </View>
          <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>{`${entry().intendedClass} · ${entry().intendedStateClass}`}</Text>
        </View>}
      </Each>
      <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>仅模型声明；NSH 打包 DOM semantic class 传输仍为 BLOCKED / UNCOVERED。</Text>
    </View>
  </If>;

  const overlay = <If when={overlayOpen()}>
    <View testID="shell-overlay-layer" style={{ position: "absolute", top: 0, left: 0, right: 0, bottom: 0, zIndex: zIndex.dialog, padding: space.xl, alignItems: "center", justifyContent: "center", backgroundColor: alpha(color.background, 0.88) }}>
      <View testID="shell-overlay-dialog" ref={(node) => { overlayRef = node; }} focusable accessibilityLabel="确认提交遮罩" onKeyDown={(event) => { if (event.key === "Escape") closeOverlay(); }} style={{ width: "100%", maxWidth: 340, padding: space.xl, gap: space.md, borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.card, boxShadow: `0 18px 48px ${alpha(color.foreground, 0.22)}` }}>
        <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>确认提交更改？</Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>阻断遮罩会捕获指针与键盘交互，直到确认或取消；底层上下文保持不变。</Text>
        <View style={{ flexDirection: "row", justifyContent: "flex-end", gap: space.sm }}>
          <Button testID="shell-overlay-cancel" size="sm" variant="outline" label="取消" onPress={() => closeOverlay(false)} />
          <Button testID="shell-overlay-confirm" size="sm" label="确认" onPress={() => closeOverlay(true)} />
        </View>
      </View>
    </View>
  </If>;

  return <View testID="shell-preview" style={props.fullscreen ? {
    flex: 1,
    width: "100%",
    overflow: "hidden",
    backgroundColor: color.background,
  } : {
    width: props.layout === "mobile" ? Math.min(390, windowSize().width) : "100%",
    alignSelf: props.layout === "mobile" ? "center" : undefined,
    height: isMobile() ? 620 : 560,
    overflow: "hidden",
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: radius.xl,
    backgroundColor: color.background,
  }}>
    <View style={{ flex: 1, flexDirection: "column", minHeight: 0, pointerEvents: overlayOpen() ? "none" : "auto" }} accessibilityElementsHidden={overlayOpen()}>
      {systemBar}
      <View style={{ flex: 1, minHeight: 0, flexDirection: "row", position: "relative" }}>
        {sidebar}
        <View testID="shell-primary-layer" style={{ flex: 1, minWidth: 0, flexDirection: "column", backgroundColor: color.background }}>
          <View style={{ minHeight: workshop.headerHeight, flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.lg, paddingVertical: space.sm, borderBottomWidth: 1, borderColor: alpha(color.border, 0.7) }}>
            <View style={{ flex: 1, minWidth: 0, gap: space.xxs }}>
              <Text testID="shell-primary-title" style={{ fontSize: typeScale.section, fontWeight: weight.semibold, color: color.foreground }}>{activeNav()}</Text>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`主工作区 · ${stateLabel()}`}</Text>
            </View>
            <FocusableButton testID="shell-open-context" variant="outline" label={contextOpen() && !isMobile() ? "聚焦上下文" : "打开上下文"} accessibilityLabel="打开上下文层" onPress={openContext} assignRef={(node) => { openContextRef = node; }} />
          </View>
          <Scroll testID="shell-primary-scroll" style={{ flex: 1 }} contentStyle={{ padding: space.lg, gap: space.lg }}>
            <ListPreview state={listState()} density="compact" />
            <View testID="shell-activity" style={{ gap: space.sm }}>
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>最近活动</Text>
              <View style={{ borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.card }}>
                <Each of={ACTIVITY_ROWS} key={(row) => row}>
                  {(row) => <View style={{ paddingHorizontal: space.md, paddingVertical: space.sm, borderBottomWidth: 1, borderColor: alpha(color.border, 0.6) }}>
                    <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{row()}</Text>
                  </View>}
                </Each>
              </View>
            </View>
          </Scroll>
        </View>
        {!isMobile() ? buildContextBody(false) : null}
      </View>
      {actionBar}
      {mobileNav}
      {isMobile() ? buildContextBody(true) : null}
      {layerPanel}
    </View>
    {overlay}
  </View>;
}
