// Navigation and disclosure: tabs, accordion, collapsible, pagination,
// toolbar, navigation menu and tree. Behavior comes from nsh/base.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import type { TreeItem } from "nsh/base";
import { signal, Text, View } from "nsh";
import {
  Tabs as NativeTabs,
  Tab as NativeTab,
  Accordion as NativeAccordion,
  AccordionItem as NativeAccordionItem,
  AccordionHeader as NativeAccordionHeader,
  AccordionTrigger as NativeAccordionTrigger,
  AccordionPanel as NativeAccordionPanel,
  Collapsible as NativeCollapsible,
  Pagination as NativePagination,
  Toolbar as NativeToolbar,
  ToolbarGroup as NativeToolbarGroup,
  ToolbarSeparator as NativeToolbarSeparator,
  Popover as NativePopover,
  Tree as NativeTree,
} from "nsh/base";
import { Icon, type IconName } from "./icons";
import { Button, IconButton, Separator } from "./primitives";
import { color, iconSize, radius, space, typeScale, weight } from "./tokens";
import { glassStateFill, glassTabsActive, glassTabsTray } from "./styles";

// ---------------------------------------------------------------------------
// Tabs

export type TabItem = { value: string; label: string; icon?: IconName; disabled?: boolean };

export function Tabs(props: {
  tabs: TabItem[];
  value?: string;
  defaultValue?: string;
  onChange?: (value: string) => void;
  variant?: "default" | "line";
  label?: string;
  panels?: Record<string, JSX.Element>;
  children?: JSX.Element;
  style?: StyleProp<ViewStyle>;
}) {
  const internal = signal(props.defaultValue ?? props.tabs[0]?.value ?? "");
  const current = () => props.value ?? internal();
  const select = (value: string) => {
    if (props.value === undefined) internal.set(value);
    props.onChange?.(value);
  };
  const line = () => (props.variant ?? "default") === "line";
  return (
    <View style={[{ flexDirection: "column", gap: space.lg }, props.style ?? null]}>
      <NativeTabs
        accessibilityLabel={props.label}
        indicatorStyle={
          line()
            ? { height: 2, bottom: 0, borderRadius: radius.pill, backgroundColor: color.foreground }
            : { ...glassTabsActive(), top: 2, bottom: 2, borderRadius: radius.sm }
        }
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: line() ? space.md : space.xxs,
          padding: line() ? 0 : 3,
          borderRadius: line() ? 0 : radius.lg,
          ...(line()
            ? { backgroundColor: "transparent", borderBottomWidth: 1, borderBottomColor: color.border }
            : glassTabsTray()),
        }}
      >
        {props.tabs.map((tab) => (
          <NativeTab
            selected={current() === tab.value}
            disabled={tab.disabled}
            onPress={() => select(tab.value)}
            accessibilityLabel={tab.label}
            selectedStyle={line() ? undefined : { backgroundColor: color.glassControl }}
            hoverStyle={current() === tab.value ? undefined : { backgroundColor: color.hover }}
            style={{
              flexDirection: "row",
              alignItems: "center",
              justifyContent: "center",
              gap: space.xs,
              height: line() ? 34 : 26,
              paddingHorizontal: space.lg,
              borderRadius: line() ? 0 : radius.md,
            }}
          >
            {tab.icon !== undefined ? <Icon name={tab.icon} size={14} tint={current() === tab.value ? color.foreground : color.mutedForeground} /> : null}
            <Text
              style={{
                fontSize: typeScale.sm,
                fontWeight: current() === tab.value ? weight.semibold : weight.regular,
                color: current() === tab.value ? color.foreground : color.mutedForeground,
              }}
            >
              {tab.label}
            </Text>
          </NativeTab>
        ))}
      </NativeTabs>
      {props.panels !== undefined ? props.panels[current()] ?? null : props.children}
    </View>
  );
}

// ---------------------------------------------------------------------------
// Accordion

export type AccordionEntry = { value: string; title: string; content: JSX.Element; disabled?: boolean };

export function Accordion(props: {
  items: AccordionEntry[];
  value?: string[];
  defaultValue?: string[];
  multiple?: boolean;
  onChange?: (value: string[]) => void;
  style?: StyleProp<ViewStyle>;
}) {
  const internal = signal(props.defaultValue ?? []);
  const open = () => props.value ?? internal();
  return (
    <NativeAccordion
      value={open()}
      multiple={props.multiple}
      onChange={(event: { value: string[] }) => {
        if (props.value === undefined) internal.set(event.value);
        props.onChange?.(event.value);
      }}
      style={[
        {
          flexDirection: "column",
          borderRadius: radius.lg,
          ...glassStateFill(),
          overflow: "hidden",
        },
        props.style ?? null,
      ]}
    >
      {props.items.map((item, index) => {
        const expanded = () => open().includes(item.value);
        return (
          <NativeAccordionItem value={item.value} disabled={item.disabled}>
            {index > 0 ? <View style={{ height: 1, backgroundColor: color.border }} /> : null}
            <NativeAccordionHeader>
              <NativeAccordionTrigger
                style={{
                  flexDirection: "row",
                  alignItems: "center",
                  gap: space.md,
                  paddingHorizontal: space.lg,
                  paddingVertical: space.md,
                }}
                hoverStyle={{ backgroundColor: color.hoverFaint }}
              >
                <Text style={{ flex: 1, fontSize: typeScale.base, fontWeight: weight.medium, color: item.disabled ? color.mutedForeground : color.foreground }}>
                  {item.title}
                </Text>
                <Icon name={expanded() ? "chevron-up" : "chevron-down"} size={14} tint={color.mutedForeground} />
              </NativeAccordionTrigger>
            </NativeAccordionHeader>
            <NativeAccordionPanel reveal keepMounted>
              <View style={{ paddingHorizontal: space.lg, paddingBottom: space.lg, paddingTop: space.xxs }}>
                {item.content}
              </View>
            </NativeAccordionPanel>
          </NativeAccordionItem>
        );
      })}
    </NativeAccordion>
  );
}

// ---------------------------------------------------------------------------
// Collapsible

export function Collapsible(props: {
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  trigger: string;
  children: JSX.Element;
  style?: StyleProp<ViewStyle>;
}) {
  const internal = signal(props.defaultOpen ?? false);
  const open = () => props.open ?? internal();
  const toggle = () => {
    const next = !open();
    if (props.open === undefined) internal.set(next);
    props.onOpenChange?.(next);
  };
  return (
    <NativeCollapsible
      open={open()}
      reveal
      content={props.children}
      style={[{ flexDirection: "column", gap: space.sm }, props.style ?? null]}
    >
      <View
        role="button"
        onPress={toggle}
        accessibilityState={{ expanded: open() }}
        hoverStyle={{ backgroundColor: color.hoverFaint }}
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: space.sm,
          paddingVertical: space.sm,
          paddingHorizontal: space.md,
          borderRadius: radius.sm,
        }}
      >
        <Icon name={open() ? "chevron-down" : "chevron-right"} size={14} tint={color.mutedForeground} />
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground }}>{props.trigger}</Text>
      </View>
    </NativeCollapsible>
  );
}

// ---------------------------------------------------------------------------
// Pagination

export function Pagination(props: {
  page: number;
  totalPages: number;
  onChange?: (page: number) => void;
  visiblePages?: number;
  disabled?: boolean;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <NativePagination
      page={props.page}
      totalPages={props.totalPages}
      visiblePages={props.visiblePages}
      disabled={props.disabled}
      accessibilityLabel={props.label}
      previousAccessibilityLabel="Previous page"
      nextAccessibilityLabel="Next page"
      onChange={(event: { page: number }) => props.onChange?.(event.page)}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.xxs,
          padding: 3,
          borderRadius: radius.lg,
          ...glassTabsTray(),
        },
        props.style ?? null,
      ]}
      renderItem={(state: { kind: string; page: number; current: boolean; disabled: boolean }) => {
        if (state.kind === "ellipsis") {
          return <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, paddingHorizontal: space.xs }}>…</Text>;
        }
        const isArrow = state.kind === "previous" || state.kind === "next";
        return (
          <View
            style={{
              minWidth: 26,
              height: 24,
              paddingHorizontal: space.sm,
              borderRadius: radius.sm,
              alignItems: "center",
              justifyContent: "center",
              backgroundColor: state.current ? color.glassControl : "transparent",
              borderWidth: state.current ? 1 : 0,
              borderColor: color.glassEdge,
              opacity: state.disabled ? 0.4 : 1,
              flexDirection: "row",
              gap: 2,
            }}
          >
            {isArrow ? (
              <Icon name={state.kind === "previous" ? "chevron-left" : "chevron-right"} size={13} tint={color.foreground} />
            ) : null}
            {isArrow ? null : (
              <Text style={{ fontSize: typeScale.sm, fontWeight: state.current ? weight.semibold : weight.regular, color: color.foreground }}>
                {state.page}
              </Text>
            )}
          </View>
        );
      }}
    />
  );
}

// ---------------------------------------------------------------------------
// Toolbar

export function Toolbar(props: {
  children?: JSX.Element;
  label?: string;
  disabled?: boolean;
  vertical?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <NativeToolbar
      axis={props.vertical ? "vertical" : "horizontal"}
      disabled={props.disabled}
      accessibilityLabel={props.label}
      style={[
        {
          flexDirection: props.vertical ? "column" : "row",
          alignItems: "center",
          gap: space.xxs,
          padding: space.xs,
          borderRadius: radius.md,
          ...glassStateFill(),
        },
        props.style ?? null,
      ]}
    >
      {props.children}
    </NativeToolbar>
  );
}

export function ToolbarButton(props: {
  icon?: IconName;
  label?: string;
  onPress?: () => void;
  disabled?: boolean;
  selected?: boolean;
  accessibilityLabel?: string;
}) {
  return (
    <IconButton
      icon={props.icon ?? "circle"}
      label={props.accessibilityLabel ?? props.label ?? "Tool"}
      variant={props.selected ? "secondary" : "ghost"}
      size="sm"
      onPress={props.onPress}
      disabled={props.disabled}
      selected={props.selected}
    />
  );
}

export function ToolbarSeparator() {
  return <NativeToolbarSeparator style={{ width: 1, height: 18, backgroundColor: color.border, marginHorizontal: space.xs }} />;
}

export function ToolbarGroup(props: { children?: JSX.Element; label?: string }) {
  return (
    <NativeToolbarGroup accessibilityLabel={props.label} style={{ flexDirection: "row", alignItems: "center", gap: space.xxs }}>
      {props.children}
    </NativeToolbarGroup>
  );
}

// ---------------------------------------------------------------------------
// Navigation menu

export type NavMenuEntry = {
  value: string;
  label: string;
  items: { label: string; description?: string; icon?: IconName; href?: string }[];
};

export function NavigationMenu(props: {
  items: NavMenuEntry[];
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      role="navigation"
      accessibilityLabel={props.label ?? "Main"}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.xxs,
          padding: 3,
          borderRadius: radius.lg,
          ...glassTabsTray(),
        },
        props.style ?? null,
      ]}
    >
      {props.items.map((entry) => (
        <NativePopover
          placement="bottom"
          trigger={
            <View
              role="button"
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: space.xs,
                height: 30,
                paddingHorizontal: space.md,
                borderRadius: radius.md,
              }}
              hoverStyle={{ backgroundColor: color.hover }}
            >
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{entry.label}</Text>
              <Icon name="chevron-down" size={12} tint={color.mutedForeground} />
            </View>
          }
          popupStyle={{
            ...glassStateFill(),
            borderRadius: radius.lg,
            padding: space.sm,
            width: 300,
            gap: space.xxs,
            flexDirection: "column",
            backgroundColor: color.popover,
          }}
        >
          {entry.items.map((item) => (
            <View
              role="link"
              style={{
                flexDirection: "row",
                alignItems: "flex-start",
                gap: space.md,
                padding: space.sm,
                borderRadius: radius.sm,
              }}
              hoverStyle={{ backgroundColor: color.hover }}
            >
              {item.icon !== undefined ? (
                <View
                  style={{
                    width: 28,
                    height: 28,
                    borderRadius: radius.sm,
                    ...glassStateFill(),
                    alignItems: "center",
                    justifyContent: "center",
                  }}
                >
                  <Icon name={item.icon} size={14} tint={color.foreground} />
                </View>
              ) : null}
              <View style={{ flex: 1, flexDirection: "column", gap: 1 }}>
                <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{item.label}</Text>
                {item.description !== undefined ? (
                  <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{item.description}</Text>
                ) : null}
              </View>
            </View>
          ))}
        </NativePopover>
      ))}
    </View>
  );
}

// ---------------------------------------------------------------------------
// Tree

export type TreeEntryData = { id: string; label: string; icon?: IconName; children?: TreeEntryData[]; disabled?: boolean };

export function Tree(props: {
  items: TreeEntryData[];
  expanded?: string[];
  defaultExpanded?: string[];
  selected?: string | null;
  defaultSelected?: string;
  onExpandedChange?: (expanded: string[]) => void;
  onSelectedChange?: (selected: string) => void;
  onAction?: (id: string) => void;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const internalExpanded = signal(props.defaultExpanded ?? []);
  const internalSelected = signal<string | null>(props.defaultSelected ?? null);
  const expanded = () => props.expanded ?? internalExpanded();
  const selected = () => props.selected !== undefined ? props.selected : internalSelected();
  const items = () => props.items.map(toNativeTreeItem);
  return (
    <NativeTree
      items={items()}
      expanded={expanded()}
      selected={selected()}
      accessibilityLabel={props.label}
      onExpandedChange={(event: { expanded: string[] }) => {
        if (props.expanded === undefined) internalExpanded.set(event.expanded);
        props.onExpandedChange?.(event.expanded);
      }}
      onSelectedChange={(event: { selected: string }) => {
        if (props.selected === undefined) internalSelected.set(event.selected);
        props.onSelectedChange?.(event.selected);
      }}
      onAction={(event: { id: string }) => props.onAction?.(event.id)}
      itemStyle={{ fontSize: typeScale.base, color: color.foreground }}
      itemClass="rounded-md selected:bg-secondary hover:bg-accent"
      style={[
        {
          minHeight: 220,
          borderRadius: radius.lg,
          ...glassStateFill(),
          padding: space.xs,
        },
        props.style ?? null,
      ]}
      renderItem={(entry: { id: string; label: string; depth: number; folder: boolean; disabled: boolean }) => {
        const isOpen = () => expanded().includes(entry.id);
        return (
          <View
            style={{
              flexDirection: "row",
              alignItems: "center",
              gap: space.sm,
              height: 28,
              paddingLeft: space.sm + entry.depth * 16,
              paddingRight: space.sm,
              borderRadius: radius.sm,
            }}
          >
            {entry.folder ? (
              <Icon name={isOpen() ? "chevron-down" : "chevron-right"} size={12} tint={color.mutedForeground} />
            ) : (
              <View style={{ width: 12 }} />
            )}
            <Icon
              name={entry.folder ? (isOpen() ? "folder-open" : "folder") : "file-text"}
              size={14}
              tint={entry.folder ? color.brand : color.mutedForeground}
            />
            <Text
              style={{
                fontSize: typeScale.sm,
                color: entry.disabled ? color.mutedForeground : color.foreground,
                fontWeight: selected() === entry.id ? weight.semibold : weight.regular,
              }}
            >
              {entry.label}
            </Text>
          </View>
        );
      }}
    />
  );
}

function toNativeTreeItem(item: TreeEntryData): TreeItem {
  return {
    id: item.id,
    label: item.label,
    disabled: item.disabled,
    children: item.children?.map(toNativeTreeItem),
  };
}

// ---------------------------------------------------------------------------
// Breadcrumb helper (not in the source inventory; used by the demo shell)

export function Breadcrumb(props: { items: string[]; style?: StyleProp<ViewStyle> }) {
  return (
    <View style={[{ flexDirection: "row", alignItems: "center", gap: space.xs }, props.style ?? null]}>
      {props.items.map((item, index) => (
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
          {index > 0 ? <Icon name="chevron-right" size={12} tint={color.mutedForeground} /> : null}
          <Text
            style={{
              fontSize: typeScale.sm,
              color: index === props.items.length - 1 ? color.foreground : color.mutedForeground,
              fontWeight: index === props.items.length - 1 ? weight.medium : weight.regular,
            }}
          >
            {item}
          </Text>
        </View>
      ))}
    </View>
  );
}
