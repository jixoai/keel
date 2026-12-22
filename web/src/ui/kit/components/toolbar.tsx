// C3 · Toolbar — shadcn-nsh v0.20.0 `Toolbar` / `ToolbarGroup` /
// `ToolbarSeparator` / `ToolbarItem` / `ToolbarOverflow` extracted onto NSH's
// native `nsh/base` Toolbar, ToolbarGroup and ToolbarSeparator (one toolbar
// for screen readers, the arrow-key roving focus and disabled propagation are
// native; the kit carries the inset track, the groups, the folding of tools
// into the overflow menu and the separator rule).
//
// Props — Toolbar
// | prop | type | default | notes |
// |---|---|---|---|
// | axis | "horizontal" \| "vertical" | "horizontal" | layout and arrow axis |
// | disabled | boolean? | false | every tool is disabled |
// | accessibilityLabel | string? | – | what screen readers call the bar |
// | children | JSX.Element? | – | groups / separators / items / overflow |
// | testID / style / onLayout | – | – | standard selectors, overrides and the bar's layout event |
//
// Props — ToolbarGroup
// | prop | type | default | notes |
// |---|---|---|---|
// | priority | number? | 0 | higher values stay on the bar longer |
// | fold | "unit" \| "none" | "unit" | fold the whole group / its items one by one |
// | disabled | boolean? | false | every item in the group is disabled |
// | accessibilityLabel | string? | – | what screen readers call the run |
//
// Props — ToolbarSeparator
// | prop | type | default | notes |
// |---|---|---|---|
// | testID / style | – | – | a hairline; never a tab stop |
//
// Props — ToolbarItem
// | prop | type | default | notes |
// |---|---|---|---|
// | menu | JSX.Element? | – | the tool's row in `ToolbarOverflow` while folded; a tool without one never folds (the bar keeps it visible) |
// | priority | number? | group's | higher values stay visible longer |
// | foldable | boolean? | Boolean(menu) | whether the tool may fold; folding also needs a `menu` row |
// | children | JSX.Element? | – | the tool (Button, Toggle, Link, a menu trigger) |
// | testID / style / …view props | – | – | every `View` prop passes through its box |
//
// Props — ToolbarOverflow
// | prop | type | default | notes |
// |---|---|---|---|
// | open / defaultOpen / onOpenChange | – | – | controlled / first / reported menu state |
// | accessibilityLabel | string? | "更多操作" | what screen readers call the "⋯" trigger |
// | label | string? | – | heading at the top of the overflow menu |
// | tooltip | JSX.Element? | – | hint for the "⋯" trigger |
// | disabled | boolean? | false | the trigger takes no press (also when the bar is disabled) |
// | side / align / sideOffset | – | – | popup anchor (the legacy `margin` was removed; `offset` stays 6) |
// | testID / style | – | – | selector on the trigger and its overrides |
// | children | JSX.Element? | – | permanent rows appended after the folded tools |
//
// States: default · disabled (bar/group/item) · folded (low-priority tools
// move into the overflow menu as the bar narrows) · vertical (a column; no
// folding) · empty (no tools). A phone layout (window under 768 points) puts
// the overflow trigger, each tool box and the `Button`/`Toggle` a tool wraps on
// the kit's 44px touch floor. When folding cannot make the kept tools fit (a
// bar of no-menu tools, for example), the bar and its groups wrap their rows
// instead of growing past their width, so the "⋯" trigger stays inside the bar
// and every kept tool stays visible and pressable. TUI: the bar is one toolbar,
// its buttons and toggles are its items, and folding is off (the terminal is a
// fixed grid).
import type { Bounds, JSX, StyleProp, ViewProps, ViewStyle } from "nsh";
import { cleanup, computed, context, platform, signal, split, Text, View, windowSize } from "nsh";
import {
  Toolbar as BaseToolbar,
  ToolbarGroup as BaseToolbarGroup,
  ToolbarSeparator as BaseToolbarSeparator,
  type OpenChangeReason,
} from "nsh/base";
import { text as sgText } from "../../solid-glass";
import { color, space, touchTarget } from "../tokens";
import {
  controlHeight,
  controlRadius,
  corners,
  glassTabsTray,
  touchTargetStyle,
} from "./styles";
import { TouchTargetContext } from "./touch-target";
import { DropdownMenu, MenuSeparator } from "./dropdown-menu";
import { IconButton } from "./button";

/** How a `ToolbarGroup` folds when space runs out: `"unit"` folds the whole
 * group at once; `"none"` lets its `ToolbarItem`s fold individually. */
export type ToolbarGroupFold = "unit" | "none";

/** A hairline between runs of tools: its ink and its geometry. */
export interface ToolbarRule {
  /** The rule's geometry and ink. */
  style: ViewStyle;
}

/** The bar's props. */
export type ToolbarProps = {
  /** The direction its items run (default `"horizontal"`): the arrow keys that
   * move along it, its layout and the orientation screen readers hear. */
  axis?: "horizontal" | "vertical";
  /** Every item of the bar is disabled, whatever its own `disabled`. */
  disabled?: boolean;
  /** What screen readers call the bar ("Formatting"). */
  accessibilityLabel?: string;
  children?: JSX.Element;
  testID?: string;
  style?: StyleProp<ViewStyle>;
  /** The bar's own layout event; the kit reads the width (row) or height
   * (column) from the same event to fold its tools. */
  onLayout?: (event: { bounds: Bounds }) => void;
};

/** A named run of items along the bar's axis. */
export type ToolbarGroupProps = {
  /** Higher values stay visible on the bar longer (default 0). */
  priority?: number;
  /** `"unit"` (default): the whole group folds at once; `"none"`: its
   * `ToolbarItem`s fold individually by their own priority. */
  fold?: ToolbarGroupFold;
  /** Every item of the group is disabled. */
  disabled?: boolean;
  /** What screen readers call the run ("History", "Alignment"). */
  accessibilityLabel?: string;
  children?: JSX.Element;
  testID?: string;
  style?: StyleProp<ViewStyle>;
};

/** A hairline between runs; never a tab stop. */
export type ToolbarSeparatorProps = {
  testID?: string;
  style?: StyleProp<ViewStyle>;
};

/** A tool the bar can measure and fold, plus every view prop on its box. */
export type ToolbarItemProps = Omit<ViewProps, "children"> & {
  /** How this tool appears in `ToolbarOverflow` when folded (a
   * `DropdownMenuItem`, a menu checkbox/item, …). A tool without a `menu`
   * row never folds: it has nothing to draw in the overflow menu, so the bar
   * keeps it visible instead of dropping the action. */
  menu?: JSX.Element;
  /** Higher values stay visible on the bar longer; defaults to the enclosing
   * `ToolbarGroup`'s priority (0 outside a group). */
  priority?: number;
  /** Whether this tool may fold into `ToolbarOverflow` (default true when a
   * `menu` row is provided, false otherwise). A tool with no `menu` row
   * cannot fold even when this is `true`. */
  foldable?: boolean;
  /** The tool itself (a `Button`, `Toggle`, `Link`, or a menu trigger). */
  children?: JSX.Element;
};

/** The "⋯" trigger and menu holding the tools folded out of the bar, plus any
 * trailing rows passed as `children`. */
export type ToolbarOverflowProps = {
  /** Controlled open state of the overflow menu. */
  open?: boolean | null;
  /** Uncontrolled initial open state. */
  defaultOpen?: boolean;
  /** Called when the overflow menu opens or closes. */
  onOpenChange?: (open: boolean, details: { reason: OpenChangeReason }) => void;
  /** Screen-reader name of the "⋯" trigger (default "更多操作"). */
  accessibilityLabel?: string;
  /** Optional heading shown at the top of the overflow menu. */
  label?: string;
  /** Hint shown for the "⋯" trigger. */
  tooltip?: JSX.Element;
  /** Test identifier forwarded to the "⋯" trigger. */
  testID?: string;
  /** Disables the "⋯" trigger (also disabled while the bar is). */
  disabled?: boolean;
  /** The side of the trigger the overflow menu opens on (default "bottom"). */
  side?: "top" | "bottom" | "left" | "right";
  /** Alignment of the overflow menu relative to the trigger (default "end"). */
  align?: "start" | "center" | "end";
  /** Gap between the trigger and the menu popup (default 6). */
  sideOffset?: number;
  /** Extra style for the "⋯" trigger. */
  style?: StyleProp<ViewStyle>;
  /** Permanent menu rows appended after any folded tools. */
  children?: JSX.Element;
};

/** Whether the app runs on the terminal's fixed character grid. */
const isTerminal = (): boolean => platform.idiom === "terminal";

/** The phone band the kit reads for its touch floor: below 768 points the
 * toolbar's boxes and controls take the 44px target (`Command` uses the same
 * breakpoint). */
const PHONE_MAX_WIDTH = 768;
const compactLayout = (): boolean => !isTerminal() && windowSize().width < PHONE_MAX_WIDTH;

/** The track's inset and inner gaps, matching the kit's 4px ladder. */
const TRACK_PAD = 3;
const TRACK_GAP = space.xs;
const RULE_WIDTH = 1;
const RULE_MARGIN_HORIZONTAL = space.xs;

/** A hairline between runs of tools: 18 points tall in a row, across a column. */
export function toolbarRule(vertical = false): ToolbarRule {
  return {
    style: {
      backgroundColor: color.border,
      ...(vertical
        ? { height: RULE_WIDTH, alignSelf: "stretch", marginVertical: space.xs, marginHorizontal: space.sm }
        : { width: RULE_WIDTH, height: 18, marginHorizontal: RULE_MARGIN_HORIZONTAL }),
    } as ViewStyle,
  };
}

type UnitRecord = {
  id: number;
  order: number;
  isGroup: boolean;
  priority: () => number;
  fold: () => ToolbarGroupFold;
  label: () => string | undefined;
};

type ItemRecord = {
  id: number;
  unitId: number;
  order: number;
  priority: () => number;
  foldable: () => boolean;
  renderMenu: () => JSX.Element | undefined;
  width: number;
};

/** What one `ToolbarItem` instance registers once it has laid out. A tool that
 * never lays out (a discarded first pass of the host's two-pass render) never
 * enters the fold list, so it cannot split its group into foldable halves. */
type ItemHandle = {
  /** Whether the bar folded this tool out of the row. */
  isFolded: () => boolean;
  /** Reports the tool box's width (its own layout event). */
  measure: (width: number) => void;
  /** Forgets the tool (unmount). */
  dispose: () => void;
};

type FoldedSection = {
  key: number;
  label?: string;
  items: ItemRecord[];
};

type ToolbarContextValue = {
  /** The bar's axis now, read where it is used: a turned bar folds and rules as a column. */
  vertical: () => boolean;
  disabled: () => boolean;
  hasOverflow: () => boolean;
  ready: () => boolean;
  enableOverflow: (alwaysShown: boolean) => void;
  registerUnit: (unit: Omit<UnitRecord, "id">) => number;
  unregisterUnit: (id: number) => void;
  trackItem: (item: Omit<ItemRecord, "id" | "order" | "width">) => ItemHandle;
  folded: () => ReadonlySet<number>;
  foldedSections: () => FoldedSection[];
  unitHasItems: (unitId: number) => boolean;
  unitVisible: (unitId: number) => boolean;
  unitHasLeadingRule: (unitId: number) => boolean;
};

const ToolbarContext = context<ToolbarContextValue | null>(null);

type GroupContextValue = {
  unitId: number;
  priority: () => number;
};

const GroupContext = context<GroupContextValue | null>(null);

function useToolbar(): ToolbarContextValue {
  const ctx = ToolbarContext();
  if (!ctx) throw new Error("Toolbar parts must be used within <Toolbar>");
  return ctx;
}

/** The inset track every toolbar sits in: its tools in a row (a column when
 * vertical) one step apart, inside a hairline edge on the muted tray. */
function trackStyle(vertical: boolean): ViewStyle {
  return {
    flexDirection: vertical ? "column" : "row",
    alignItems: "center",
    gap: TRACK_GAP,
    padding: TRACK_PAD,
    borderRadius: controlRadius("default"),
    ...corners(),
    ...(glassTabsTray() as ViewStyle),
  };
}

/** A run's direction and gap, matching the track's tools. */
function groupStyle(vertical: boolean): ViewStyle {
  return {
    flexDirection: vertical ? "column" : "row",
    alignItems: "center",
    gap: TRACK_GAP,
  };
}

/** Resolves a deferred `children` function where the bar's provider is
 * already mounted, so a composed demo (a manifest `compose` that returns
 * `children: () => …`) still sees the toolbar context. */
function ToolbarChildren(props: { render: () => JSX.Element }) {
  return props.render();
}

/** Resolves a deferred `children` function where the group's provider is
 * already mounted, as `ToolbarChildren` does for the bar. */
function GroupChildren(props: { render: () => JSX.Element }) {
  return props.render();
}

/**
 * The bar: one toolbar for screen readers, arrow keys along `axis`.
 *
 * When a `ToolbarOverflow` is present inside a horizontal non-terminal bar,
 * the tools wrapped in `ToolbarItem` measure themselves with `onLayout`,
 * lower-priority tools (or whole `fold="unit"` groups) fold into the overflow
 * menu as the bar narrows, and the bar draws the rules between visible units
 * while staying hidden until its first measurements arrive. If tools that
 * cannot fold (no `menu`, or `foldable={false}`) still exceed the bar, the
 * track and its groups wrap their rows, keeping the trigger and every kept
 * tool inside the bar's width.
 */
export function Toolbar(props: ToolbarProps) {
  const vertical = () => props.axis === "vertical";
  const ctx = createToolbarState(vertical, () => Boolean(props.disabled));
  cleanup(ctx.dispose);
  return (
    <ToolbarContext.Provider value={ctx}>
      <BaseToolbar
        axis={props.axis}
        disabled={props.disabled}
        accessibilityLabel={props.accessibilityLabel}
        testID={props.testID}
        onLayout={(event) => {
          ctx.onBarLayout(vertical() ? event.bounds.size.height : event.bounds.size.width);
          props.onLayout?.(event);
        }}
        style={[
          trackStyle(vertical()),
          ctx.hasOverflow() && !vertical() && !isTerminal() ? { maxWidth: "100%", minWidth: 0, flexWrap: "wrap" } : null,
          props.style ?? null,
          !ctx.ready() ? { opacity: 0 } : null,
        ]}
      >
        {typeof props.children === "function" ? <ToolbarChildren render={props.children} /> : props.children}
      </BaseToolbar>
    </ToolbarContext.Provider>
  );
}

/** A named run of items. Its direction follows the toolbar's. */
export function ToolbarGroup(props: ToolbarGroupProps) {
  const bar = useToolbar();
  const unitId = bar.registerUnit({
    order: 0,
    isGroup: true,
    priority: () => props.priority ?? 0,
    fold: () => props.fold ?? "unit",
    label: () => props.accessibilityLabel ?? undefined,
  });
  cleanup(() => bar.unregisterUnit(unitId));

  const groupValue: GroupContextValue = {
    unitId,
    priority: () => props.priority ?? 0,
  };

  // When a bar uses `ToolbarOverflow` and every measured `ToolbarItem` in this
  // group folded, hide the group container with `display: "none"` (rather than
  // unmounting it) so its items stay registered.
  const groupHidden = () =>
    bar.hasOverflow() &&
    !bar.vertical() &&
    !isTerminal() &&
    bar.unitHasItems(unitId) &&
    !bar.unitVisible(unitId);

  return (
    <GroupContext.Provider value={groupValue}>
      <If when={bar.unitHasLeadingRule(unitId)}>
        <BarRule />
      </If>
      <BaseToolbarGroup
        disabled={props.disabled}
        accessibilityLabel={props.accessibilityLabel}
        testID={props.testID}
        style={[
          groupStyle(bar.vertical()),
          props.style ?? null,
          bar.hasOverflow() && !bar.vertical() && !isTerminal() ? { maxWidth: "100%", minWidth: 0, flexWrap: "wrap" } : null,
          groupHidden() ? { display: "none" } : null,
        ]}
      >
        {typeof props.children === "function" ? <GroupChildren render={props.children} /> : props.children}
      </BaseToolbarGroup>
    </GroupContext.Provider>
  );
}

/** A hairline between runs. Not a stop of the keyboard focus. */
export function ToolbarSeparator(props: ToolbarSeparatorProps) {
  const bar = useToolbar();
  const rule = () => toolbarRule(bar.vertical());
  // When `ToolbarOverflow` is present, the bar owns the rules between visible units.
  return (
    <If when={!(bar.hasOverflow() && !bar.vertical() && !isTerminal())}>
      <BaseToolbarSeparator testID={props.testID} style={[rule().style, props.style ?? null]} />
    </If>
  );
}

/** A tool wrapped so a bar with `ToolbarOverflow` can measure and fold it. It
 * draws the box, not the control: the tool goes in `children`. */
export function ToolbarItem(props: ToolbarItemProps) {
  const [own, rest] = split(props, ["menu", "priority", "foldable", "class", "classList", "style", "children"]);
  const bar = useToolbar();
  const group = GroupContext();
  const ownUnitId = group
    ? group.unitId
    : bar.registerUnit({
        order: 0,
        isGroup: false,
        priority: () => own.priority ?? 0,
        fold: () => "none",
        label: () => undefined,
      });
  if (!group) cleanup(() => bar.unregisterUnit(ownUnitId));

  const item = bar.trackItem({
    unitId: ownUnitId,
    priority: () => own.priority ?? group?.priority() ?? 0,
    // Folding is only possible when there is a row to draw in the overflow:
    // an item without `menu` stays on the bar even when the budget runs out
    // (folding it would silently drop the action).
    foldable: () => (own.foldable ?? true) && drawsMenu(own.menu),
    renderMenu: () => own.menu,
  });
  cleanup(() => item.dispose());

  return (
    <>
      <If when={!group && bar.unitHasLeadingRule(ownUnitId)}>
        <BarRule />
      </If>
      <If when={!item.isFolded()}>
        <TouchTargetContext.Provider value={compactLayout}>
          <View
            {...rest}
            class={own.class}
            classList={own.classList}
            style={[
              { flexDirection: bar.vertical() ? "column" : "row", alignItems: "center" },
              own.style ?? null,
              touchTargetStyle(compactLayout()),
            ]}
            onLayout={({ bounds }) => item.measure(bounds.size.width)}
          >
            {own.children}
          </View>
        </TouchTargetContext.Provider>
      </If>
    </>
  );
}

/** The "⋯" trigger and menu holding tools folded out of the bar, in bar order
 * and grouped by their `ToolbarGroup` label. */
export function ToolbarOverflow(props: ToolbarOverflowProps) {
  const bar = useToolbar();
  const internalOpen = signal(props.defaultOpen ?? false);
  const setOpen = (next: boolean, reason: OpenChangeReason) => {
    if (props.open == null) internalOpen.set(next);
    props.onOpenChange?.(next, { reason });
  };
  // One read for whether there are permanent rows; the menu draws a re-read value.
  const readExtra = () => props.children;
  const extra = readExtra();
  const hasExtra = drawsExtra(extra);
  bar.enableOverflow(hasExtra);

  const foldedSections = () => bar.foldedSections();
  const showTrigger = () => hasExtra || foldedSections().length > 0;
  const disabled = () => Boolean(props.disabled || bar.disabled());

  return (
    <If when={showTrigger()}>
      <DropdownMenu
        open={props.open == null ? internalOpen() : props.open}
        // sg reports a boolean; the toolbar's public `onOpenChange` keeps its
        // `{ reason }` detail, in this block only (design §3.1's accepted
        // residual: escape/outside/selection cannot be recovered from a
        // boolean, so a close is `"cancel"` (the design's dismiss) and an open
        // is `"triggerPress"`).
        onOpenChange={(open) => setOpen(open, open ? "triggerPress" : "cancel")}
        trigger={
          <IconButton
            icon="dots"
            label={props.accessibilityLabel ?? "更多操作"}
            disabled={disabled()}
            testID={props.testID}
            tooltip={props.tooltip}
            style={[touchTargetStyle(compactLayout()), props.style ?? null]}
          />
        }
        placement={props.side ?? "bottom"}
        align={props.align ?? "end"}
        offset={props.sideOffset ?? 6}
      >
        <If when={props.label}>
          <OverflowHeading label={props.label ?? ""} />
          <If when={foldedSections().length > 0 || hasExtra}>
            <MenuSeparator />
          </If>
        </If>
        <Each of={foldedSections()} key={(section) => section.key}>
          {(section, index) => (
            <>
              <If when={index() > 0}>
                <MenuSeparator />
              </If>
              <If when={section().label}>
                {(label) => <OverflowHeading label={label()} />}
              </If>
              <Each of={section().items} key={(item) => item.id}>
                {(item) => {
                  const row = item().renderMenu();
                  return typeof row === "function" ? (row as () => JSX.Element)() : row;
                }}
              </Each>
            </>
          )}
        </Each>
        <If when={foldedSections().length > 0 && hasExtra}>
          <MenuSeparator />
        </If>
        {readExtra()}
      </DropdownMenu>
    </If>
  );
}

/** A section heading inside the overflow menu: non-interactive text, never a
 * `MenuItem` (a heading is not an action). It uses Solid Glass's muted text
 * role plus literal type values — design §3.1's explicit "sg text role +
 * literal values" no-paint composition exception (owner: B4 toolbar overflow).
 * Deletion condition: replace it with the upstream `MenuSectionHeading`
 * primitive once it ships and Keel pins that tag. */
function OverflowHeading(props: { label: string }) {
  return (
    <Text
      style={{
        fontSize: 11,
        fontWeight: "600",
        color: sgText.muted(),
        paddingHorizontal: 8,
        paddingTop: 8,
        paddingBottom: 3,
      }}
    >
      {props.label}
    </Text>
  );
}

// Shared toolbar primitives

/** The bar's rule between units, drawn where the bar draws it. */
function BarRule() {
  const bar = useToolbar();
  const rule = toolbarRule(bar.vertical());
  return <BaseToolbarSeparator style={rule.style} />;
}

/** Whether the permanent rows a parent appends draw anything: `null`,
 * `undefined` and `false` are none, and neither is an empty list. A getter
 * child draws. */
function drawsExtra(kids: JSX.Element): boolean {
  if (Array.isArray(kids)) return kids.some(drawsExtra);
  return kids !== null && kids !== undefined && kids !== false;
}

/** Whether a tool has an overflow row to draw when folded: `null`,
 * `undefined`, `false` and an empty list draw nothing, so such a tool can
 * never fold. */
function drawsMenu(kids: JSX.Element | undefined): boolean {
  if (kids === null || kids === undefined || kids === false) return false;
  if (Array.isArray(kids)) return kids.some(drawsMenu);
  return true;
}

/** Horizontal space a `toolbarRule` and its two gaps add between adjacent
 * visible units, over a single gap. */
const TRACK_PAD_TOTAL = TRACK_PAD * 2;
const RULE_EXTRA = RULE_WIDTH + RULE_MARGIN_HORIZONTAL * 2 + TRACK_GAP;
/** The width the folding budget reserves for the "⋯" trigger: the icon
 * button's 28px box on a pointer layout, its 44px touch floor on a phone. */
const overflowTriggerWidth = (): number =>
  compactLayout() ? touchTarget : controlHeight("default");
/** One frame's grace before a tool that never lays out stops hiding the bar. */
const SETTLE_TIMEOUT_MS = 32;

/** Creates the reactive registration, measurement, folding and rules state
 * for a `Toolbar`. */
function createToolbarState(
  vertical: () => boolean,
  disabled: () => boolean,
): ToolbarContextValue & {
  onBarLayout: (extent: number) => void;
  dispose: () => void;
} {
  const barExtent = signal(0);
  const hasOverflow = signal(false);
  const overflowAlwaysShown = signal(false);
  const units = signal<UnitRecord[]>([]);
  const items = signal<ItemRecord[]>([]);
  const timedOut = signal(false);
  let settleTimer: ReturnType<typeof setTimeout> | undefined;
  let nextId = 1;
  let nextOrder = 1;

  const dispose = () => {
    if (settleTimer !== undefined) clearTimeout(settleTimer);
  };

  const scheduleSettleFallback = () => {
    if (settleTimer !== undefined || timedOut()) return;
    // A tool that never lays out must not leave the bar hidden at opacity 0 forever.
    settleTimer = setTimeout(() => {
      timedOut.set(true);
    }, SETTLE_TIMEOUT_MS);
  };

  const registerUnit = (unit: Omit<UnitRecord, "id">) => {
    const id = nextId++;
    const order = unit.order || nextOrder++;
    units.update((list) => [...list, { ...unit, id, order }]);
    return id;
  };

  const unregisterUnit = (id: number) => {
    units.update((list) => list.filter((unit) => unit.id !== id));
  };

  // Hide the bar on its first frame until its tools have measured (or the
  // one-frame fallback elapses for tools that never lay out).
  const ready = computed(() => {
    if (!hasOverflow() || vertical() || isTerminal()) return true;
    if (barExtent() <= 0) return false;
    return items().length > 0 || timedOut();
  });

  const orderedUnits = computed(() => [...units()].sort((a, b) => a.order - b.order));
  const orderedItems = computed(() => [...items()].sort((a, b) => a.order - b.order));

  const folded = computed<ReadonlySet<number>>(() => {
    const set = new Set<number>();
    if (!hasOverflow() || vertical() || isTerminal()) return set;
    const extent = barExtent();
    const budget = extent - (TRACK_PAD_TOTAL + 2);
    const allUnits = orderedUnits();
    const allItems = orderedItems();
    if (budget <= 0 || allItems.length === 0) return set;

    const itemsByUnit = new Map<number, ItemRecord[]>();
    for (const item of allItems) {
      const bucket = itemsByUnit.get(item.unitId);
      if (bucket) bucket.push(item);
      else itemsByUnit.set(item.unitId, [item]);
    }

    const alwaysOverflow = overflowAlwaysShown();
    const fits = () => {
      let visibleUnitCount = 0;
      let total = 0;
      for (const unit of allUnits) {
        const unitItems = itemsByUnit.get(unit.id);
        if (!unitItems) continue;
        const visible = unitItems.filter((entry) => !set.has(entry.id));
        if (visible.length === 0) continue;
        visibleUnitCount += 1;
        total += visible.reduce((sum, entry) => sum + entry.width, 0) + Math.max(0, visible.length - 1) * TRACK_GAP;
      }
      if (visibleUnitCount > 1) total += (visibleUnitCount - 1) * (TRACK_GAP + RULE_EXTRA);
      if (set.size > 0 || alwaysOverflow) total += (visibleUnitCount > 0 ? TRACK_GAP : 0) + overflowTriggerWidth();
      return total <= budget;
    };

    type Candidate = { priority: number; order: number; itemIds: number[] };

    while (!fits()) {
      const candidates: Candidate[] = [];
      for (const unit of allUnits) {
        const unitItems = itemsByUnit.get(unit.id);
        if (!unitItems || unitItems.length === 0) continue;
        if (unit.isGroup && unit.fold() === "unit") {
          // Fold the whole group together, and only if every item is foldable.
          const allUnfolded = unitItems.every((entry) => !set.has(entry.id));
          const allEligible = unitItems.every((entry) => entry.foldable());
          if (allUnfolded && allEligible) {
            candidates.push({ priority: unit.priority(), order: unit.order, itemIds: unitItems.map((entry) => entry.id) });
          }
        } else {
          for (const item of unitItems) {
            if (!set.has(item.id) && item.foldable()) {
              candidates.push({ priority: item.priority(), order: item.order, itemIds: [item.id] });
            }
          }
        }
      }
      if (candidates.length === 0) break;
      // Lowest priority folds first; on ties, the trailing tool/unit first.
      candidates.sort((a, b) => a.priority - b.priority || b.order - a.order);
      for (const id of candidates[0]!.itemIds) set.add(id);
    }

    return set;
  });

  const visibleUnitIds = computed(() => {
    const foldedSet = folded();
    const visible = new Set<number>();
    for (const item of items()) {
      if (!foldedSet.has(item.id)) visible.add(item.unitId);
    }
    return visible;
  });

  const foldedSections = computed<FoldedSection[]>(() => {
    const foldedSet = folded();
    if (foldedSet.size === 0) return [];
    const allUnits = orderedUnits();
    const allItems = orderedItems();
    const sections: FoldedSection[] = [];
    for (const unit of allUnits) {
      const foldedInUnit = allItems.filter((item) => item.unitId === unit.id && foldedSet.has(item.id));
      if (foldedInUnit.length === 0) continue;
      sections.push({
        key: unit.id,
        label: unit.isGroup ? unit.label() : undefined,
        items: foldedInUnit,
      });
    }
    return sections;
  });

  const trackItem = (item: Omit<ItemRecord, "id" | "order" | "width">): ItemHandle => {
    const id = nextId++;
    const order = nextOrder++;
    return {
      isFolded: () => folded().has(id),
      measure: (width) => {
        items.update((list) => {
          const at = list.findIndex((entry) => entry.id === id);
          if (at < 0) return [...list, { ...item, id, order, width }];
          if (list[at]!.width === width) return list;
          const next = list.slice();
          next[at] = { ...list[at]!, width };
          return next;
        });
      },
      dispose: () => {
        items.update((list) => list.filter((entry) => entry.id !== id));
      },
    };
  };

  const unitHasItems = (unitId: number) => items().some((item) => item.unitId === unitId);
  const unitVisible = (unitId: number) => visibleUnitIds().has(unitId);

  const unitHasLeadingRule = (unitId: number) => {
    if (!hasOverflow() || vertical() || isTerminal()) return false;
    const visible = visibleUnitIds();
    if (!visible.has(unitId)) return false;
    for (const unit of orderedUnits()) {
      if (unit.id === unitId) return false;
      if (visible.has(unit.id)) return true;
    }
    return false;
  };

  return {
    vertical,
    disabled,
    hasOverflow: () => hasOverflow(),
    ready: () => ready(),
    enableOverflow: (alwaysShown) => {
      hasOverflow.set(true);
      overflowAlwaysShown.set(alwaysShown);
    },
    registerUnit,
    unregisterUnit,
    trackItem,
    folded: () => folded(),
    foldedSections: () => foldedSections(),
    unitHasItems,
    unitVisible,
    unitHasLeadingRule,
    onBarLayout: (extent) => {
      if (extent !== barExtent()) barExtent.set(extent);
      if (extent > 0) scheduleSettleFallback();
    },
    dispose,
  };
}
