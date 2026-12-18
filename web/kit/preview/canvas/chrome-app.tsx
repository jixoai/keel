import { batch, effect, host, Scroll, Text, UrlScheme, View, setColorScheme, signal, windowSize, type ViewRef } from "nsh";
import { Button } from "../../../src/ui/kit/components/button";
import { Input } from "../../../src/ui/kit/components/input";
import { Select } from "../../../src/ui/kit/components/select";
import { alpha, color, column, paneWidth, radius, space, typeScale, weight } from "../../../src/ui/kit/tokens";
import { ALL_PREVIEW_TAGS, COMPONENTS_MANIFEST, PREVIEW_SOURCE_LABELS, type PreviewEntry } from "../preview-manifest";
import { PREVIEW_STATES } from "../../kit-manifest";
import { CANVAS_GROUPS, canvasGroupLabel, entryGroup } from "../components-canvas";
import { cardStepIndex } from "../canvas-card-step";
import { ThemeToggle } from "../theme-toggle";
import { isPresentationLayerOnly } from "./presentation-targets";
import {
  PREVIEW_OVERLAY_NAMES,
  PREVIEW_OVERLAY_QUERY_PARAM,
  isPreviewOverlayName,
  overlayControlState,
  overlayUrlFor,
  parseOverlayControl,
  setOverlayControlState,
  type PreviewOverlayControl,
  type PreviewOverlayName,
  type PreviewOverlayState,
} from "../overlay-control";

export type CameraState = {
  scale: number;
  panX: number;
  panY: number;
  fitMode: boolean;
  focusHint: { requiresHorizontalPan: boolean; requiresVerticalPan: boolean } | null;
};

export type SyncState = {
  theme: "dark" | "light";
  focusId: string | null;
  stateId: string;
  variantId: string;
  overlayControl: PreviewOverlayControl;
};

const post = (name: string, data: unknown) => {
  if (host.available()) host.post(name, data as any);
};

const LEFT_PANEL_WIDTH = paneWidth.leftNav.default;
const RIGHT_PANEL_WIDTH = column.index;

/** Chrome player: owns the review UI state, never transformed by the camera. */
export function CanvasChromeApp() {
  const initialUrl = UrlScheme.url() ?? "/";
  const initialParsed = new URL(initialUrl, "http://local");
  const initialControl = parseOverlayControl(initialParsed.search);
  const theme = signal<"dark" | "light">(initialParsed.searchParams.get("theme") === "light" ? "light" : "dark");
  setColorScheme(theme());

  const overlayControl = signal<PreviewOverlayControl>(initialControl);
  const overlayTarget = signal<PreviewOverlayName>(PREVIEW_OVERLAY_NAMES.find((name) => initialControl[name] !== undefined) ?? "Dialog");
  const overlayUrlBase = signal(initialUrl);
  const overlayUrlText = signal(`${initialParsed.pathname}${initialParsed.search}${initialParsed.hash}` || "/");
  const overlayCopied = signal(false);

  const query = signal("");
  const tagFilter = signal<string | null>(null);
  const requestedFocus = COMPONENTS_MANIFEST.find((entry) => entry.id === (initialParsed.searchParams.get("entry") ?? initialParsed.searchParams.get("focus"))) ?? null;
  const requestedState = initialParsed.searchParams.get("state");
  const requestedVariant = initialParsed.searchParams.get("variant");
  const focusId = signal<string | null>(requestedFocus?.id ?? null);
  const stateId = signal(requestedState && (PREVIEW_STATES as readonly string[]).includes(requestedState) ? requestedState : "default");
  const variantId = signal(requestedFocus?.variants.find((variant) => variant.id === requestedVariant)?.id ?? requestedFocus?.variants[0]?.id ?? "no-variants");
  const scale = signal(0.75);
  const focusHint = signal<CameraState["focusHint"]>(null);
  const topbarHeight = signal(56);
  const layersOpen = signal(false);
  const focusItemRefs: Record<string, ViewRef | null> = {};
  let lastRevealKey = "";

  const compact = () => windowSize().width < 900;
  const mobileInspectorHeight = () => Math.min(360, Math.max(260, Math.round(windowSize().height * 0.4)));
  const themeLabel = () => theme() === "dark" ? "深色" : "浅色";
  const groupLabel = canvasGroupLabel;

  const updateUrlForFocus = (id: string | null) => {
    if (!UrlScheme.url()) return;
    const parsed = new URL(UrlScheme.url() ?? "/", "http://local");
    if (id) parsed.searchParams.set("entry", id);
    else parsed.searchParams.delete("entry");
    parsed.searchParams.delete("state");
    parsed.searchParams.delete("variant");
    const readableSearch = parsed.searchParams.toString().replace(/%3A/g, ":").replace(/%2C/g, ",");
    const next = `${parsed.pathname}${readableSearch ? `?${readableSearch}` : ""}${parsed.hash}` || "/";
    UrlScheme.setUrl(next, { history: "replace" });
    overlayUrlBase.set(next);
    overlayUrlText.set(next);
    overlayCopied.set(false);
  };

  const setFocus = (id: string) => {
    const entry = COMPONENTS_MANIFEST.find((candidate) => candidate.id === id);
    batch(() => {
      focusId.set(id);
      stateId.set("default");
      variantId.set(entry?.variants[0]?.id ?? "no-variants");
      query.set("");
      layersOpen.set(false);
      if (isPreviewOverlayName(id)) overlayTarget.set(id);
    });
    updateUrlForFocus(id);
    post("preview.command", { type: "focus", id });
  };

  const stepCard = (direction: -1 | 1) => {
    const index = COMPONENTS_MANIFEST.findIndex((entry) => entry.id === focusId());
    const next = COMPONENTS_MANIFEST[cardStepIndex(index, direction, COMPONENTS_MANIFEST.length)];
    if (next) setFocus(next.id);
  };

  const fit = () => {
    batch(() => {
      focusId.set(null);
      focusHint.set(null);
      query.set("");
      layersOpen.set(false);
    });
    updateUrlForFocus(null);
    post("preview.command", { type: "fit" });
  };

  const reset = () => {
    const first = COMPONENTS_MANIFEST[0];
    if (first) setFocus(first.id);
  };

  const zoomTo = (next: number) => post("preview.command", { type: "setScale", value: next });
  const openShellPreview = () => post("preview.openShell", { theme: theme() });
  const openApplePreview = () => post("preview.openApple", { theme: theme() });
  const toggleTheme = () => {
    const next = theme() === "dark" ? "light" : "dark";
    theme.set(next);
    setColorScheme(next);
  };

  const applyOverlayState = (state: PreviewOverlayState, target: PreviewOverlayName = overlayTarget()) => {
    if (state === "open" && isPresentationLayerOnly(target)) {
      post("preview.presentRequest", { entryId: target, open: true });
      return;
    }
    overlayTarget.set(target);
    overlayControl.set(setOverlayControlState(overlayControl(), target, state));
    const nextUrl = overlayUrlFor(overlayUrlBase(), target, state);
    overlayUrlBase.set(nextUrl.url);
    overlayUrlText.set(nextUrl.display);
    if (UrlScheme.url()) UrlScheme.setUrl(nextUrl.url, { history: "replace" });
    overlayCopied.set(false);
  };

  const copyOverlayUrl = () => {
    overlayCopied.set(true);
    post("preview.copyOverlayUrl", { url: overlayUrlText() });
  };

  const tagFiltered = () => {
    const tag = tagFilter();
    return tag ? COMPONENTS_MANIFEST.filter((entry) => entry.tags.includes(tag as never)) : COMPONENTS_MANIFEST;
  };
  const matches = () => {
    const needle = query().trim().toLowerCase();
    const entries = tagFiltered();
    if (!needle) return entries;
    return entries.filter((entry) => entry.id.toLowerCase().includes(needle) || (entry.aliases ?? []).some((alias) => alias.toLowerCase().includes(needle)) || entry.tags.some((tag) => tag.toLowerCase().includes(needle)));
  };
  const submitSearch = () => { const first = matches()[0]; if (first) setFocus(first.id); };
  const clearSearch = () => query.set("");
  const searching = () => query().trim() !== "";
  const activeGroup = () => {
    const id = focusId();
    const entry = id ? COMPONENTS_MANIFEST.find((candidate) => candidate.id === id) : null;
    return entry ? entryGroup(entry) : null;
  };
  const entriesByGroup = (group: string) => tagFiltered().filter((entry) => entryGroup(entry) === group);
  const focusedEntry = () => {
    const id = focusId();
    return id ? COMPONENTS_MANIFEST.find((entry) => entry.id === id) ?? null : null;
  };
  const supportedStates = () => {
    const entry = focusedEntry();
    return entry ? PREVIEW_STATES.filter((id) => entry.support[id].supported) : [];
  };
  const overlayTargetState = () => overlayControlState(overlayControl(), overlayTarget());
  const status = () => {
    const needle = query().trim();
    if (needle) {
      const count = matches().length;
      return count === 0 ? `搜索 “${needle}” · 0 个匹配` : `搜索 “${needle}” · ${count} 个匹配 · Enter 跳到首个结果`;
    }
    const entry = focusedEntry();
    if (entry) {
      const hint = focusHint();
      const hintText = `${hint?.requiresHorizontalPan ? " · 横向拖动查看右侧" : ""}${hint?.requiresVerticalPan ? " · 纵向拖动查看下方" : ""}`;
      return `已聚焦 · ${entry.id} · ${groupLabel(entryGroup(entry))} · ${Math.round(scale() * 100)}%${hintText}`;
    }
    return `浏览 · ${COMPONENTS_MANIFEST.length} 个组件 · ${CANVAS_GROUPS.length} 组 · 拖拽画布、搜索或按组浏览`;
  };

  if (host.available()) {
    host.on("preview.camera", (raw) => {
      const data = raw as Partial<CameraState> | null;
      if (!data) return;
      if (typeof data.scale === "number") scale.set(data.scale);
      focusHint.set(data.focusHint ?? null);
    });
    host.on("preview.focusRequest", (raw) => {
      const data = raw as { id?: string } | null;
      if (data?.id) setFocus(data.id);
    });
    host.on("preview.setTheme", (raw) => {
      const data = raw as { theme?: "dark" | "light" } | null;
      if (data?.theme === "light" || data?.theme === "dark") {
        theme.set(data.theme);
        setColorScheme(data.theme);
      }
    });
  }

  const initialPresentHandled = signal(false);
  effect(() => {
    if (initialPresentHandled()) return;
    initialPresentHandled.set(true);
    const openLayer = PREVIEW_OVERLAY_NAMES.find((name) => initialControl[name] === true && isPresentationLayerOnly(name));
    if (openLayer) post("preview.presentRequest", { entryId: openLayer, open: true });
  });

  effect(() => {
    const sync: SyncState = {
      theme: theme(),
      focusId: focusId(),
      stateId: stateId(),
      variantId: variantId(),
      overlayControl: overlayControl(),
    };
    post("preview.sync", sync);
  });

  effect(() => {
    post("preview.layout", {
      left: compact() ? 0 : LEFT_PANEL_WIDTH,
      top: topbarHeight(),
      right: compact() || !focusedEntry() ? 0 : RIGHT_PANEL_WIDTH,
      bottom: compact() && focusedEntry() ? mobileInspectorHeight() : 0,
    });
  });

  effect(() => {
    const id = focusId();
    const key = `${id ?? ""}:${query()}:${tagFilter() ?? ""}:${layersOpen()}:${compact()}`;
    if (!id || key === lastRevealKey) return;
    const node = focusItemRefs[id];
    if (!node) return;
    lastRevealKey = key;
    node.reveal({ vertical: "nearest", horizontal: "nearest", animated: false });
  });

  const totalCount = COMPONENTS_MANIFEST.length;
  const previousControl = <Button testID="canvas-nav-previous" size="sm" variant="ghost" icon="chevron-left" accessibilityLabel="上一张卡" onPress={() => stepCard(-1)} />;
  const nextControl = <Button testID="canvas-nav-next" size="sm" variant="ghost" icon="chevron-right" accessibilityLabel="下一张卡" onPress={() => stepCard(1)} />;

  const themeControl = <ThemeToggle testID="canvas-theme-toggle" theme={theme()} onToggle={toggleTheme} />;
  const shellControl = <Button testID="canvas-open-shell" size="sm" variant="outline" label="Shell" accessibilityLabel="打开 Shell / MultiLayers 全屏预览" onPress={openShellPreview} />;
  const appleControl = <Button testID="canvas-open-apple" size="sm" variant="outline" label="Apple" accessibilityLabel="打开 shadcn-nsh Apple Theme 组件目录" onPress={openApplePreview} />;
  const zoomControls = <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
    <Button size="sm" variant="ghost" label="−" accessibilityLabel="缩小" onPress={() => zoomTo(scale() / 1.2)} />
    <Button size="sm" variant="ghost" label={`${Math.round(scale() * 100)}%`} accessibilityLabel="缩放到 100%" onPress={() => zoomTo(1)} />
    <Button size="sm" variant="ghost" label="+" accessibilityLabel="放大" onPress={() => zoomTo(scale() * 1.2)} />
    <Button size="sm" variant="outline" label="Fit" onPress={fit} />
    <Button size="sm" variant="outline" label="Reset" onPress={reset} />
    {previousControl}{nextControl}
  </View>;

  const searchControl = <View style={compact() ? { width: "100%", flexDirection: "row", alignItems: "center", gap: space.xs } : { width: 248, flexDirection: "row", alignItems: "center", gap: space.xs }}>
    <Input testID="canvas-focus-search" size="sm" placeholder="搜索组件…" accessibilityLabel="搜索组件并居中 · Enter 跳到首个匹配" value={query()} submitBehavior="submit" onChange={(value) => query.set(value)} onSubmit={submitSearch} style={{ flex: 1, minWidth: 0 }} />
    <If when={searching()}>
      <Button testID="canvas-focus-clear" size="sm" variant="outline" label="清空" accessibilityLabel="清空搜索" onPress={clearSearch} />
    </If>
  </View>;

  return <View testID="canvas-chrome-root" style={{ flex: 1, pointerEvents: "box-none" }}>
    <If when={!compact() || layersOpen()}>
      <View testID="canvas-layers-panel" style={compact() ? {
        position: "absolute",
        left: space.md,
        right: space.md,
        top: topbarHeight() + space.sm,
        bottom: space.md,
        zIndex: 30,
        pointerEvents: "auto",
        borderWidth: 1,
        borderColor: color.border,
        borderRadius: radius.xl,
        backgroundColor: color.panel,
        boxShadow: `0 18px 48px ${alpha(color.foreground, 0.18)}`,
      } : {
        position: "absolute",
        left: 0,
        top: 0,
        bottom: 0,
        width: LEFT_PANEL_WIDTH,
        zIndex: 2,
        pointerEvents: "auto",
        borderRightWidth: 1,
        borderColor: color.border,
        backgroundColor: color.panel,
      }}>
        <View style={{ paddingHorizontal: space.md, paddingTop: space.md, paddingBottom: space.sm, gap: space.xxs, flexDirection: compact() ? "row" : "column", alignItems: compact() ? "center" : "flex-start" }}>
          <If when={!compact()}>
            <Text style={{ fontSize: typeScale.brand, fontWeight: weight.bold, color: color.foreground }}>Components</Text>
          </If>
          <If when={compact()}>
            <Text style={{ flex: 1, fontSize: typeScale.lg, fontWeight: weight.bold, color: color.foreground }}>组件索引</Text>
          </If>
          <Text testID="canvas-summary" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`${totalCount} 个组件 · ${CANVAS_GROUPS.length} 组`}</Text>
          <If when={compact()}>
            <Button testID="canvas-layers-close" size="sm" variant="ghost" label="收起" accessibilityLabel="收起组件索引" onPress={() => layersOpen.set(false)} />
          </If>
        </View>
        <Scroll testID="canvas-focus-index" style={{ flex: 1 }} contentStyle={{ paddingHorizontal: space.md, paddingBottom: space.md, gap: space.md }}>
          <View testID="canvas-tag-filter" style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.xs }}>
            <Button testID="canvas-tag-all" size="sm" variant={tagFilter() === null ? "secondary" : "ghost"} label={`全部 ${COMPONENTS_MANIFEST.length}`} accessibilityLabel="显示全部标签" onPress={() => tagFilter.set(null)} />
            {ALL_PREVIEW_TAGS.map((tag) => <Button testID={`canvas-tag-${tag}`} size="sm" variant={tagFilter() === tag ? "secondary" : "ghost"} label={`#${tag}`} accessibilityLabel={`按标签 ${tag} 过滤 · ${COMPONENTS_MANIFEST.filter((entry) => entry.tags.includes(tag)).length} 个组件`} onPress={() => tagFilter.set(tagFilter() === tag ? null : tag)} />)}
          </View>
          <Text testID="canvas-tag-summary" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{tagFilter() ? `标签过滤 · #${tagFilter()} · ${tagFiltered().length} 个组件` : "多标签：Select / Combobox 兼具 form 与 overlay"}</Text>
          <If when={matches().length === 0}>
            <Text testID="canvas-focus-empty" style={{ fontSize: typeScale.sm, color: color.warning }}>{`无匹配 · ${totalCount} 个组件保持挂载 · 清空搜索或标签可继续浏览`}</Text>
          </If>
          {CANVAS_GROUPS.map((group) => <If when={matches().filter((entry) => entryGroup(entry) === group.id).length > 0}>
            <View style={{ gap: space.xs }}>
              <Button testID={`canvas-group-jump-${group.id}`} size="sm" variant={activeGroup() === group.id ? "secondary" : "ghost"} label={`${group.label} · ${entriesByGroup(group.id).length}`} accessibilityLabel={`跳到 ${group.label}`} onPress={() => { const first = entriesByGroup(group.id)[0]; if (first) setFocus(first.id); }} style={{ justifyContent: "flex-start", width: "100%" }} />
              <Each of={matches().filter((entry) => entryGroup(entry) === group.id)} key={(entry) => entry.id}>
                {(entry) => <View ref={(node) => { focusItemRefs[entry().id] = node; }} style={{ width: "100%" }}>
                  <Button testID={`canvas-focus-item-${entry().id}`} size="sm" variant={focusId() === entry().id ? "secondary" : "ghost"} label={entry().id} accessibilityLabel={`居中 ${entry().id}`} onPress={() => setFocus(entry().id)} style={{ justifyContent: "flex-start", width: "100%" }} />
                </View>}
              </Each>
            </View>
          </If>)}
        </Scroll>
        <View testID="canvas-overlay-control" style={{ pointerEvents: "auto", padding: space.md, gap: space.xs, borderTopWidth: 1, borderColor: alpha(color.border, 0.8), backgroundColor: color.panel }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
            <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>浮层状态</Text>
            <Button testID="canvas-overlay-copy" size="sm" variant="ghost" label={overlayCopied() ? "已复制 URL" : "复制 URL"} accessibilityLabel="复制浮层预览 URL" onPress={copyOverlayUrl} />
          </View>
          <Select testID="canvas-overlay-target" accessibilityLabel="选择浮层组件" size="sm" items={PREVIEW_OVERLAY_NAMES.map((name) => ({ value: name, title: name }))} value={overlayTarget()} onChange={(value) => { if (value && isPreviewOverlayName(value)) { overlayTarget.set(value); if (COMPONENTS_MANIFEST.some((entry) => entry.id === value)) setFocus(value); } }} style={{ width: "100%" }} />
          <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.xs }}>
            {(["default", "open", "closed"] as const).map((state) => <Button testID={`canvas-overlay-state-${state}`} size="sm" variant={overlayTargetState() === state ? "default" : "outline"} label={state === "default" ? "默认关闭" : state === "open" ? "打开" : "关闭"} accessibilityLabel={`${overlayTarget()} ${state === "default" ? "默认关闭" : state === "open" ? "强制打开" : "强制关闭"}`} onPress={() => applyOverlayState(state)} />)}
          </View>
          <Text testID="canvas-overlay-url" style={{ fontSize: typeScale.xs, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>{`URL · ${overlayUrlText()}`}</Text>
          <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>{`?${PREVIEW_OVERLAY_QUERY_PARAM}=Name:open|closed · 逗号分隔`}</Text>
        </View>
      </View>
    </If>

    <View testID="canvas-toolbar" onLayout={(event) => {
      const height = event.bounds.size.height;
      if (height > 0 && Math.abs(height - topbarHeight()) > 0.5) topbarHeight.set(height);
    }} style={compact() ? {
      position: "absolute",
      left: 0,
      right: 0,
      top: 0,
      zIndex: 4,
      pointerEvents: "auto",
      flexDirection: "row",
      alignItems: "center",
      flexWrap: "wrap",
      gap: space.xs,
      paddingHorizontal: space.sm,
      paddingVertical: space.sm,
      borderBottomWidth: 1,
      borderColor: color.border,
      backgroundColor: color.panel,
    } : {
      position: "absolute",
      left: LEFT_PANEL_WIDTH,
      right: focusedEntry() ? RIGHT_PANEL_WIDTH : 0,
      top: 0,
      zIndex: 4,
      pointerEvents: "auto",
      flexDirection: "row",
      alignItems: "center",
      flexWrap: "wrap",
      gap: space.sm,
      paddingHorizontal: space.lg,
      paddingVertical: space.sm,
      borderBottomWidth: 1,
      borderColor: color.border,
      backgroundColor: color.panel,
    }}>
      <If when={compact()}>
        <View style={{ width: "100%", flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Button testID="canvas-layers-toggle" size="sm" variant="outline" label="索引" accessibilityLabel="打开组件索引" onPress={() => layersOpen.set(!layersOpen())} />
          <Text style={{ flex: 1, fontSize: typeScale.brand, fontWeight: weight.bold, color: color.foreground }}>Components Preview</Text>
          {themeControl}
        </View>
      </If>
      <If when={!compact()}>
        <Text testID="canvas-focus-status" style={{ flex: 1, minWidth: 160, fontSize: typeScale.sm, color: color.mutedForeground }}>{status()}</Text>
      </If>
      {searchControl}
      <View style={{ flexDirection: "row", alignItems: "center", flexWrap: "wrap", gap: space.xs }}>
        {zoomControls}
        {appleControl}
        {shellControl}
        <If when={!compact()}>{themeControl}</If>
      </View>
      <If when={compact()}>
        <Text testID="canvas-focus-status" style={{ width: "100%", fontSize: typeScale.xs, color: color.mutedForeground }}>{status()}</Text>
      </If>
    </View>

    <If when={focusedEntry() !== null}>
      <View testID="canvas-inspector" style={compact() ? {
        position: "absolute",
        left: space.md,
        right: space.md,
        bottom: space.md,
        zIndex: 20,
        pointerEvents: "auto",
        height: mobileInspectorHeight(),
        borderWidth: 1,
        borderColor: color.border,
        borderRadius: radius.xl,
        backgroundColor: color.panel,
        boxShadow: `0 18px 48px ${alpha(color.foreground, 0.22)}`,
      } : {
        position: "absolute",
        right: 0,
        top: 0,
        bottom: 0,
        width: RIGHT_PANEL_WIDTH,
        zIndex: 2,
        pointerEvents: "auto",
        borderLeftWidth: 1,
        borderColor: color.border,
        backgroundColor: color.panel,
      }}>
        <View style={{ padding: space.lg, gap: space.sm, borderBottomWidth: 1, borderColor: alpha(color.border, 0.8) }}>
          <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.sm }}>
            <View style={{ flex: 1, gap: space.xxs }}>
              <Text testID="canvas-inspector-title" style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{focusedEntry()?.id}</Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`${PREVIEW_SOURCE_LABELS[focusedEntry()?.source ?? "kit"]} · ${groupLabel(focusedEntry() ? entryGroup(focusedEntry() as PreviewEntry) : "")}`}</Text>
            </View>
            <Button testID="canvas-inspector-close" size="sm" variant="ghost" label="关闭" accessibilityLabel="关闭详情并返回总览" onPress={fit} />
          </View>
          <Button testID="canvas-present" size="sm" variant="outline" label="展示" accessibilityLabel="打开 playground 展示" onPress={() => { const entry = focusedEntry(); if (entry) post("preview.presentRequest", { entryId: entry.id }); }} style={{ alignSelf: "flex-start" }} />
        </View>
        <Scroll testID="canvas-inspector-body" style={{ flex: 1 }} contentStyle={{ padding: space.lg, gap: space.md }}>
          <If when={Boolean(focusedEntry()?.note)}><Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{focusedEntry()?.note}</Text></If>
          <If when={(focusedEntry()?.variants.length ?? 0) > 1}>
            <View style={{ gap: space.xs }}>
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{`变体 · ${focusedEntry()?.variants.length ?? 0}`}</Text>
              <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
                <Each of={focusedEntry()?.variants ?? []} key={(variant) => variant.id}>
                  {(variant) => <Button testID={`canvas-variant-${variant().id}`} size="sm" variant={variantId() === variant().id ? "default" : "outline"} label={variant().id} onPress={() => variantId.set(variant().id)} />}
                </Each>
              </View>
            </View>
          </If>
          <View style={{ gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{`状态 · ${supportedStates().length}`}</Text>
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
              <Each of={supportedStates()} key={(id) => id}>
                {(id) => <Button testID={`canvas-state-${id()}`} size="sm" variant={stateId() === id() ? "default" : "outline"} label={id()} onPress={() => stateId.set(id())} />}
              </Each>
            </View>
          </View>
          <View style={{ gap: space.xxs, paddingTop: space.sm, borderTopWidth: 1, borderColor: alpha(color.border, 0.6) }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`来源 · ${focusedEntry()?.source === "preview" ? "preview" : "kit"}`}</Text>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`所属分组 · ${groupLabel(focusedEntry() ? entryGroup(focusedEntry() as PreviewEntry) : "")}`}</Text>
            <Text testID="canvas-inspector-tags" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`标签 · ${(focusedEntry()?.tags ?? []).join(" / ")}`}</Text>
            <If when={focusedEntry()?.id === "ContainerProof"}><Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>容器宽度 · 320 / 720</Text></If>
            <If when={isPreviewOverlayName(focusedEntry()?.id ?? "")}><Text testID="canvas-inspector-overlay" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`浮层状态 · ${overlayControlState(overlayControl(), (focusedEntry()?.id ?? "Dialog") as PreviewOverlayName)}`}</Text></If>
          </View>
        </Scroll>
      </View>
    </If>
  </View>;
}
