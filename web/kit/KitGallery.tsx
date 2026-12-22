// KitGallery — the door every kit component passes before a screen may use it
// (Owner decision 2026-11-10: 组件必须先在 gallery 过门才允许进产品).
//
// One card per entry of `kit-manifest.tsx` (the spec's component list plus the
// layout blocks), three states each (default/disabled/error-or-empty), the
// component's public name in plain text so the gate and a screenshot reader can
// assert coverage. The page is one list, responsive to the window width: the
// gate photographs it at 390/768/1280.
//
// The components come from `kit-registry.generated.tsx`, which
// `gen-registry.mjs` writes from web/src/ui/kit — that is how the gallery keeps
// running while the kit lands in parallel: a name with no export yet renders as
// a "missing: <name>" card instead of failing the build. The gallery is a
// review entry only: it is not part of the product shell (web/App.tsx), and
// nothing in web/src imports it.
//
// S2-D (#528): the gallery owns the pinned Solid Glass `AppShell` as-is — its
// rail carries the six `KIT_GROUPS`, its bar carries the page title and the
// `/kit` return action, its built-in appearance toggle flips the scheme and its
// status dock carries the inventory counts. No Keel style is passed to the
// shell; the gallery cards below are Keel content and keep reading the kit's
// tokens (`web/src/ui/kit/tokens.ts`).
import { Scroll, Text, View, signal, windowSize } from "nsh";
import { applyAppearance } from "../src/ui/appearance";
import { alpha, color, radius, space, typeScale, weight } from "../src/ui/kit/tokens";
import {
  AppShell,
  Button as ShellButton,
  DOCK_HEIGHT,
  DOCK_RAMP_HEIGHT,
  Dot,
  type IconName,
  type ShellItem,
  type ShellLabels,
} from "../src/ui/solid-glass";
import {
  kitBarrelPresent,
  kitComponentSources,
  kitComponentVia,
  kitPublicInventory,
  kitComponents,
  kitDetected,
  kitUnlisted,
} from "./kit-registry.generated";
import { KIT_GROUPS, KIT_MANIFEST, type KitEntry, type KitGroupId, type KitNode, type KitState } from "./kit-manifest";

type AnyComponent = KitNode;

/** The shell's own control labels, complete (design §4.3). The gallery copy is
 * Chinese, so the shell controls speak the same language. */
export const KIT_SHELL_LABELS: ShellLabels = {
  collapseSidebar: "收起侧栏",
  expandSidebar: "展开侧栏",
  openMenu: "打开菜单",
  closeMenu: "关闭菜单",
  light: "浅色",
  dark: "深色",
  switchToLight: "切换到浅色外观",
  switchToDark: "切换到深色外观",
  more: "更多",
  moreToolbarActions: "更多工具栏操作",
  allPages: "全部页面",
  close: "关闭",
  // Frameless Windows caption names (sg-v2.1.0): the gallery is web-only, so
  // they are never drawn, but ShellLabels is a complete type.
  minimizeWindow: "最小化窗口",
  maximizeWindow: "最大化窗口",
  restoreWindow: "还原窗口",
  closeWindow: "关闭窗口",
};

/** One rail icon per kit group; all are names the pinned sg icon table draws. */
const GROUP_ICONS: Record<KitGroupId, IconName> = {
  base: "layers",
  form: "text-cursor-input",
  container: "panel",
  overlay: "panel-top",
  layout: "panel-left",
  block: "blocks",
};

/** The rail contract: the six manifest groups, in manifest order. */
const SHELL_ITEMS: ShellItem[] = KIT_GROUPS.map((group) => ({
  id: group.id,
  title: group.label,
  icon: GROUP_ICONS[group.id],
  group: "Kit",
  detail: `${KIT_MANIFEST.filter((entry) => entry.group === group.id).length} 件`,
}));

/** Sub-components for composite demos: what the registry has, or a visible
 * placeholder that keeps the card renderable while the piece is unlanded. */
function subComponent(name: string): AnyComponent {
  const value = kitComponents[name];
  if (typeof value === "function") return value as AnyComponent;
  const Missing = () => (
    <Text style={{ fontSize: typeScale["2xs"], color: color.danger }}>{`missing child: ${name}`}</Text>
  );
  return Missing as unknown as AnyComponent;
}


type Resolution =
  | { kind: "component"; name: string; component: AnyComponent }
  | { kind: "object"; name: string; keys: string[] }
  | { kind: "missing" };

/** The export behind an entry: its own name first, then its aliases. */
function resolveEntry(entry: KitEntry): Resolution {
  for (const candidate of [entry.name, ...(entry.aliases ?? [])]) {
    if (!Object.prototype.hasOwnProperty.call(kitComponents, candidate)) continue;
    const value = kitComponents[candidate];
    if (typeof value === "function") return { kind: "component", name: candidate, component: value as AnyComponent };
    const keys = typeof value === "object" && value !== null ? Object.keys(value as object).slice(0, 12) : [];
    return { kind: "object", name: candidate, keys };
  }
  return { kind: "missing" };
}

const TRIO: KitState[] = [
  { id: "default" },
  { id: "disabled", props: { disabled: true } },
  { id: "error", props: { error: "示例错误", invalid: true } },
];

const statesOf = (entry: KitEntry): KitState[] => entry.states ?? TRIO;

const cellProps = (entry: KitEntry, state: KitState): Record<string, unknown> => ({
  ...(entry.base ?? {}),
  // InputGroup's compound children require lexical provider ownership. The
  // standalone preview supplies its provider-safe adapter; the historical kit
  // gallery keeps this entry renderable with its safe base text only.
  ...(entry.name !== "InputGroup" && entry.compose ? entry.compose(subComponent) : {}),
  ...(state.props ?? {}),
});

// --- the responsive grid ----------------------------------------------------

const PAD = space["2xl"];
const GAP = space.lg;

/** The content column's measured width. AppShell's rail (232 pt full / 64 pt
 * compact / drawer) takes space away from the window, so the grid and the
 * wide block cards must read the actual content region, not `windowSize()`.
 * The initial render falls back to the window width until `onLayout` reports. */
const contentWidth = signal(0);
const pageWidth = () => contentWidth() || windowSize().width;
/** The terminal's grid is a few dozen cells wide: keep its padding tiny so a
 * card still fits (the TUI only has to render, the gate photographs the web). */
const pad = () => (pageWidth() < 300 ? space.xs : PAD);
const columns = (width: number) => (width < 620 ? 1 : width < 1000 ? 2 : 3);
const cardWidth = (width: number) => {
  const available = Math.max(0, width - pad() * 2);
  if (available <= 0) return Math.max(0, width);
  const columns_ = columns(width);
  const raw = Math.floor((available - GAP * (columns_ - 1)) / columns_);
  return Math.max(Math.min(180, available), Math.min(raw, available));
};

// --- the parts --------------------------------------------------------------

function Chip(props: { label: string; tone: "quiet" | "brand" | "warn" | "danger" | "ok" }) {
  const face = () =>
    props.tone === "brand"
      ? color.brand
      : props.tone === "warn"
        ? color.warning
        : props.tone === "danger"
          ? color.danger
          : props.tone === "ok"
            ? color.success
            : color.mutedForeground;
  return (
    <View
      style={{
        paddingHorizontal: space.sm,
        height: 16,
        borderRadius: radius.sm,
        justifyContent: "center",
        backgroundColor: alpha(face(), 0.16),
      }}
    >
      <Text style={{ fontSize: typeScale["2xs"], fontWeight: weight.semibold, color: face() }}>{props.label}</Text>
    </View>
  );
}

/** A state cell: the label first (it is the gate's text), then the render. */
function DemoCell(props: { entry: KitEntry; state: KitState; component: AnyComponent }) {
  const props_ = cellProps(props.entry, props.state);
  const C = props.component;
  return (
    <View style={{ gap: space.xs }}>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`${props.entry.name} · ${props.state.id}`}</Text>
      <View
        style={{
          minHeight: 30,
          padding: space.md,
          gap: space.sm,
          borderRadius: radius.md,
          borderWidth: 1,
          borderColor: alpha(color.border, 0.7),
          backgroundColor: alpha(color.card, 0.5),
        }}
      >
        <C {...props_} />
      </View>
    </View>
  );
}

function PlaceholderCard(props: { entry: KitEntry }) {
  const resolution = resolveEntry(props.entry);
  const marker = () =>
    resolution.kind === "missing"
      ? `missing: ${props.entry.name}`
      : `compound: ${props.entry.name}（导出为对象，键：${resolution.kind === "object" ? resolution.keys.join(", ") : ""}）`;
  const face = () => (resolution.kind === "missing" ? color.danger : color.warning);
  return (
    <View
      style={{
        minHeight: 56,
        padding: space.md,
        gap: space.xs,
        borderRadius: radius.md,
        borderWidth: 1,
        borderColor: alpha(face(), 0.55),
        backgroundColor: alpha(face(), 0.08),
        justifyContent: "center",
      }}
    >
      <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: face() }}>{marker()}</Text>
      <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>
        {resolution.kind === "missing"
          ? "web/src/ui/kit 还没有这个导出；落盘后跑 scripts/kit-gate.sh 重新生成 registry"
          : "gallery 只渲染函数导出，对象（复合件）请在 kit 单测里覆盖；此处列出成员名"}
      </Text>
    </View>
  );
}

function EntryCard(props: { entry: KitEntry }) {
  // The registry is generated at build time and never changes at runtime, so
  // resolving once per instance is enough; the styles below still read
  // windowSize() reactively for the grid.
  const resolved = resolveEntry(props.entry);
  return (
    <View
      style={{
        width: props.entry.wide ? Math.max(0, pageWidth() - pad() * 2) : cardWidth(pageWidth()),
        padding: space.lg,
        gap: space.lg,
        borderRadius: radius.lg,
        borderWidth: 1,
        borderColor: alpha(color.border, 0.5),
        backgroundColor: alpha(color.card, 0.55),
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>{props.entry.name}</Text>
        {props.entry.aliases && props.entry.aliases.length > 0 ? (
          <Chip label={`别名 ${props.entry.aliases.join(" / ")}`} tone="quiet" />
        ) : null}
        {resolved.kind === "component" ? <Chip label="gallery 已渲染" tone="ok" /> : null}
        {resolved.kind === "component" && kitComponentVia[resolved.name] === "direct" && kitBarrelPresent ? (
          <Chip label="未走 index 公共出口" tone="warn" />
        ) : null}
        {resolved.kind === "missing" ? <Chip label="缺件" tone="danger" /> : null}
      </View>

      {props.entry.note ? (
        <Text style={{ fontSize: typeScale["2xs"], color: color.mutedForeground }}>{props.entry.note}</Text>
      ) : null}
      {props.entry.name === "InputGroup" ? <Text style={{ fontSize: typeScale["2xs"], color: color.warning }}>inventory-only · provider-safe compound unavailable in legacy gallery; base content only (not a full compound demo)</Text> : null}

      {resolved.kind === "component" ? (
        <View style={{ gap: space.lg }}>
          {statesOf(props.entry).map((state) => (
            <DemoCell entry={props.entry} state={state} component={resolved.component} />
          ))}
          <Text style={{ fontSize: typeScale["2xs"], color: alpha(color.mutedForeground, 0.8) }}>
            {`来源 ${kitComponentSources[resolved.name] ?? "?"}（${kitComponentVia[resolved.name] ?? "?"}）`}
          </Text>
        </View>
      ) : (
        <PlaceholderCard entry={props.entry} />
      )}
    </View>
  );
}

/** The inventory summary that used to be the gallery's custom header. It is
 * page content now (the AppShell bar owns the title), and the AppShell status
 * dock carries the always-visible counts. */
function GallerySummary(props: { rendered: number; objects: number; missing: string[] }) {
  return (
    <View
      testID="kit-gallery-summary"
      style={{
        padding: space.lg,
        gap: space.sm,
        borderRadius: radius.lg,
        borderWidth: 1,
        borderColor: alpha(color.border, 0.5),
        backgroundColor: alpha(color.card, 0.55),
      }}
    >
      <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
        {`组件清单 ${KIT_MANIFEST.length} 件 · 已渲染 ${props.rendered} · 复合对象 ${props.objects} · 缺件 ${props.missing.length}`}
      </Text>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        {`公开 runtime 出口 ${kitPublicInventory.runtime} 件 · 扫描到的模块值 ${kitDetected.length} 件（含公开出口；清单引用 ${kitDetected.length - kitUnlisted.length} · 未引用 ${kitUnlisted.length}）`}
      </Text>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        {kitBarrelPresent
          ? "公共出口：web/src/ui/kit（index）"
          : "公共出口：web/src/ui/kit 尚无 index 桶文件（registry 逐模块直引）"}
        {" · 状态：每组 default / disabled / error（显示件为 default / empty）"}
      </Text>
      {props.missing.length > 0 ? (
        <Text style={{ fontSize: typeScale.xs, color: color.danger }}>
          {`缺件名单（${props.missing.length}）：${props.missing.join("、")}`}
        </Text>
      ) : null}
    </View>
  );
}

type LayoutEvent = { bounds: { origin: { x: number; y: number }; size: { width: number; height: number } } };

function Group(props: { id: KitGroupId; label: string; entries: KitEntry[]; onLayout: (event: LayoutEvent) => void }) {
  return (
    <View testID={`kit-group-${props.id}`} onLayout={props.onLayout} style={{ gap: space.md }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.bold, color: color.foreground }}>{props.label}</Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`${props.entries.length} 件`}</Text>
        <View style={{ flex: 1, height: 1, backgroundColor: alpha(color.border, 0.5) }} />
      </View>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: GAP }}>
        {props.entries.map((entry) => (
          <EntryCard entry={entry} />
        ))}
      </View>
    </View>
  );
}

/** kit 里存在、但清单（或别名）没要求的导出：只列名，不 import——一个没有被
 * 清单使用的模块坏掉时不该拖垮 gallery 的 build（`nsh check` 仍全量把关）。 */
function Unlisted(props: { names: string[] }) {
  return (
    <View style={{ gap: space.sm }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.bold, color: color.foreground }}>kit 其它导出（未列入清单）</Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`${props.names.length} 件`}</Text>
        <View style={{ flex: 1, height: 1, backgroundColor: alpha(color.border, 0.5) }} />
      </View>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        {props.names.length > 0 ? props.names.join(" · ") : "（无）"}
      </Text>
    </View>
  );
}

/** Every entry the gallery renders. */
const ENTRIES = KIT_MANIFEST;

/**
 * S2-D: KitGallery owns the gallery's sg `AppShell` (one shell, no NativeShell
 * around `/kit`). The rail selects a group and scroll-focuses its section; the
 * page body keeps every group mounted so `KitGallery.test.tsx` and the kit
 * gate's manifest probe still see every entry, and the page's own `Scroll` is
 * the only vertical owner (`contentMode="fill"` leaves no outer scroll; sg-v2.0.0
 * renamed `fullBleed` to `fill`).
 */
export function KitGallery(props: { onExit?: () => void; onAppearanceChange?: (scheme: "light" | "dark") => void } = {}) {
  const missing = () => ENTRIES.filter((entry) => resolveEntry(entry).kind === "missing").map((entry) => entry.name);
  const objects = () => ENTRIES.filter((entry) => resolveEntry(entry).kind === "object").length;
  const rendered = () => ENTRIES.filter((entry) => resolveEntry(entry).kind === "component").length;

  // Rail selection and scroll-focus. `activeId` changes remount the PageStack
  // page, so a nav press records its target and scrolls once the remounted
  // group reports its layout.
  const activeGroup = signal<KitGroupId>(KIT_GROUPS[0].id);
  const groupOffsets: Partial<Record<KitGroupId, number>> = {};
  let pendingGroup: KitGroupId | null = null;
  let scroller: { scrollTo(options: { x?: number; y?: number; animated?: boolean }): void } | null = null;
  const scrollToGroup = (id: KitGroupId) => {
    const y = groupOffsets[id];
    if (y === undefined) return;
    scroller?.scrollTo({ y: Math.max(0, y - space.md), animated: false });
  };
  const goGroup = (id: string) => {
    const group = KIT_GROUPS.find((candidate) => candidate.id === id);
    if (!group) return;
    if (activeGroup() === group.id) {
      scrollToGroup(group.id);
      return;
    }
    pendingGroup = group.id;
    activeGroup.set(group.id);
  };
  const groupLayout = (id: KitGroupId) => (event: LayoutEvent) => {
    groupOffsets[id] = event.bounds.origin.y;
    if (pendingGroup !== id) return;
    pendingGroup = null;
    setTimeout(() => scrollToGroup(id), 0);
  };

  const statusLeft = (
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
      <Dot tone={missing().length > 0 ? "warn" : "ok"} />
      <Text testID="kit-status-counts" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
        {windowSize().width < 600
          ? `组件 ${KIT_MANIFEST.length} · 缺件 ${missing().length}`
          : `组件清单 ${KIT_MANIFEST.length} 件 · 已渲染 ${rendered()} · 复合对象 ${objects()} · 缺件 ${missing().length}`}
      </Text>
    </View>
  );
  const statusRight = (
    <Text testID="kit-status-runtime" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
      {windowSize().width < 900
        ? `未引用 ${kitUnlisted.length}`
        : `公开 runtime ${kitPublicInventory.runtime} 件 · 扫描模块 ${kitDetected.length} 件 · 未引用 ${kitUnlisted.length}`}
    </Text>
  );

  return (
    <AppShell
      items={SHELL_ITEMS}
      activeId={activeGroup()}
      onNavigate={goGroup}
      brand={{ name: "Keel UI Kit", subtitle: "Solid Glass 组件门禁" }}
      title="Keel UI Kit Gallery"
      labels={KIT_SHELL_LABELS}
      contentMode="fill"
      nativeGlass={false}
      appearanceToggle={true}
      onAppearanceChange={props.onAppearanceChange ?? applyAppearance}
      headerActions={
        props.onExit
          ? <ShellButton testID="kit-exit" variant="ghost" size="sm" icon="chevron-left" label="返回工作台" accessibilityLabel="返回工作台" onPress={props.onExit} />
          : undefined
      }
      statusLeft={statusLeft}
      statusRight={statusRight}
    >
      <Scroll
        testID="kit-gallery-scroll"
        ref={(node) => { scroller = node as unknown as typeof scroller; }}
        onLayout={(event) => {
          const width = Math.round(event.bounds.size.width);
          if (width !== contentWidth()) contentWidth.set(width);
        }}
        style={{ flex: 1 }}
        contentStyle={{ padding: pad(), paddingBottom: pad() + DOCK_HEIGHT + DOCK_RAMP_HEIGHT, gap: space["2xl"] }}
      >
        <GallerySummary rendered={rendered()} objects={objects()} missing={missing()} />
        {KIT_GROUPS.map((group) => (
          <Group
            id={group.id}
            label={group.label}
            entries={ENTRIES.filter((entry) => entry.group === group.id)}
            onLayout={groupLayout(group.id)}
          />
        ))}
        <Unlisted names={kitUnlisted} />
      </Scroll>
    </AppShell>
  );
}
