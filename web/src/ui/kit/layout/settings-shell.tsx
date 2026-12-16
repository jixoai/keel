// L · SettingsShell — the settings page's rail + content card.
//
// Parameters from the zcode reference (`SettingsPage.tsx`), item by item:
//
//   | item                    | value                                        |
//   |-------------------------|----------------------------------------------|
//   | icon rail               | 68px, and 268px from lg (≥1024px viewport)   |
//   | rail header strip       | h-12 (48px, the window-drag/title band)      |
//   | content card            | rounded-xl (12px) + 1px border               |
//   | breadcrumb / toolbar    | h-12 (48px) above the scrolling content      |
//   | content column          | max-w-4xl (896px), centered; px-4 / lg:px-8  |
//   | section memory          | `zcode-settings-last-section`, read on mount |
//
// The section memory is the async `Storage` (NSH's device storage), where the
// reference uses `localStorage`: the read lands after the first paint, so the
// rail may switch its active section once, right after mount — the previous
// section then stays put for the rest of the session.
//
// Platform notes:
//   · terminal: 68px/896px are laid out on the cell grid (widths near a few
//     cells); a terminal keeps the icon square in the narrow rail (its rows
//     are too tall for eight labelled entries), so it reads the wide rail's
//     labelled form on wider windows.
//   · web/desktop: as the reference, except that the narrow rail stacks a
//     label under each icon — an icon-only rail asks the reader to guess seven
//     glyphs, and semantic icons alone are not an accessible label.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { effect, platform, Scroll, Storage, signal, Text, View, windowSize } from "nsh";
import { Icon, type IconName } from "../../icons";
import { color, motion, radius as kitRadius, typeScale } from "../tokens";
import { focusRing, glassBlur, glassState } from "../components/styles";

/** The rail's two widths (zcode's `grid-cols-[68px…] lg:grid-cols-[268px…]`). */
export const SETTINGS_RAIL_WIDTH_PX = 68;
export const SETTINGS_RAIL_WIDE_WIDTH_PX = 268;
/** Tailwind's `lg`, the breakpoint the reference widens the rail at. */
export const SETTINGS_RAIL_WIDE_MIN_WINDOW_PX = 1024;
/** The h-12 breadcrumb row. */
export const SETTINGS_BREADCRUMB_HEIGHT_PX = 48;
/** `max-w-4xl`: the content column's ceiling. */
export const SETTINGS_CONTENT_MAX_WIDTH_PX = 896;
/** The section the rail remembers (`SETTINGS_LAST_SECTION_STORAGE_KEY`). */
export const SETTINGS_SECTION_STORAGE_KEY = "zcode-settings-last-section";

export interface SettingsSectionEntry {
  id: string;
  label: string;
  icon?: IconName;
  /** A group label above the section, in the wide rail. */
  group?: string;
}

export interface SettingsShellProps {
  sections: SettingsSectionEntry[];
  /** The controlled section; without it the shell owns it and remembers it. */
  section?: string;
  /** Where it opens when nothing is remembered yet. */
  initialSection?: string;
  onSectionChange?: (sectionId: string) => void;
  /** The path shown in the h-12 row: section, then the page. */
  breadcrumb: string[];
  backLabel?: string;
  onBack?: () => void;
  children: JSX.Element;
  style?: StyleProp<ViewStyle>;
  testID?: string;
  /** Preview-only: keep sections interactive without reading/writing device storage. */
  persist?: boolean;
}

/** The settings page: icon rail (68 → 268 from lg) + one content card. */
export function SettingsShell(props: SettingsShellProps) {
  const ownSection = signal(props.initialSection ?? props.sections[0]?.id ?? "general");
  const activeSection = () => props.section ?? ownSection();
  const wideRail = () => windowSize().width >= SETTINGS_RAIL_WIDE_MIN_WINDOW_PX;
  /** The narrow rail stacks a label under each glyph on pointer-driven hosts:
   * 68px holds four Chinese characters at `typeScale.sm`, so every section is
   * named, not guessed. */
  const stackedRail = () => !wideRail() && platform.idiom !== "terminal";

  // The remembered section, read once on mount (async storage).
  effect(() => {
    if (props.initialSection !== undefined || props.persist === false) return;
    void (async () => {
      const stored = await Storage.getItem(SETTINGS_SECTION_STORAGE_KEY);
      if (stored === null || stored.length === 0) return;
      if (!props.sections.some((entry) => entry.id === stored)) return;
      ownSection.set(stored);
    })();
  });

  const selectSection = (sectionId: string) => {
    if (props.section === undefined) {
      ownSection.set(sectionId);
      if (props.persist !== false) void Storage.setItem(SETTINGS_SECTION_STORAGE_KEY, sectionId);
    }
    props.onSectionChange?.(sectionId);
  };

  return (
    <View
      testID={props.testID}
      style={[
        { flex: 1, minWidth: 0, flexDirection: "row", backgroundColor: color.background },
        props.style ?? null,
      ]}
    >
      <View
        testID="settings-rail"
        style={{
          width: wideRail() ? SETTINGS_RAIL_WIDE_WIDTH_PX : SETTINGS_RAIL_WIDTH_PX,
          flexShrink: 0,
          flexDirection: "column",
          backgroundColor: color.sidebar,
          backdropFilter: glassBlur(),
          borderRightWidth: 1,
          borderColor: color.sidebarBorder,
          boxShadow: `inset -1px 0 0 ${color.glassEdge}, inset 0 1px 0 ${color.glassInner}`,
        }}
      >
        {/* The global system bar is the window-drag/title band; this rail
            starts at the page's top edge instead of reserving a second one. */}
        <Scroll style={{ flex: 1, minHeight: 0 }}>
          <View style={{ paddingHorizontal: 8, paddingBottom: 12, gap: 4 }}>
            <If when={props.onBack}>
              <SettingsRailButton
                icon="chevron-left"
                label={props.backLabel ?? "返回工作区"}
                testID="settings-back"
                wide={wideRail()}
                stacked={stackedRail()}
                onPress={() => props.onBack?.()}
              />
            </If>
            <Each of={props.sections} key={(entry) => entry.id}>
              {(entry) => (
                <SettingsRailEntry
                  entry={entry()}
                  wide={wideRail()}
                  stacked={stackedRail()}
                  selected={activeSection() === entry().id}
                  onSelect={selectSection}
                />
              )}
            </Each>
          </View>
        </Scroll>
      </View>

      <View style={{ flex: 1, minWidth: 0, flexDirection: "column" }}>
        <View
          testID="settings-content-card"
          style={{
            flex: 1,
            minHeight: 0,
            borderWidth: 1,
            borderColor: color.glassEdge,
            // rounded-xl on the web, rounded-md on Windows (the reference's
            // panel-radius branch).
            borderRadius: kitRadius.lg,
            borderCurve: "continuous",
            backgroundColor: color.card,
            backdropFilter: glassBlur(),
            boxShadow: `inset 0 1px 0 ${color.glassRim}, inset 0 0 0 1px ${color.glassInner}`,
            overflow: "hidden",
          }}
        >
          <View
            testID="settings-breadcrumb"
            style={{
              height: SETTINGS_BREADCRUMB_HEIGHT_PX,
              flexShrink: 0,
              flexDirection: "row",
              alignItems: "center",
              paddingHorizontal: 16,
              gap: 6,
            }}
          >
            <Each of={props.breadcrumb} key="index">
              {(crumb, index) => (
                <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
                  <If when={index() > 0}>
                    <Icon name="chevron-right" size={12} tint={color.mutedForeground} />
                  </If>
                  <Text
                    style={{
                      fontSize: typeScale.sm,
                      fontWeight: index() === props.breadcrumb.length - 1 ? 600 : 400,
                      color:
                        index() === props.breadcrumb.length - 1
                          ? color.foreground
                          : color.mutedForeground,
                    }}
                  >
                    {crumb()}
                  </Text>
                </View>
              )}
            </Each>
          </View>
          <Scroll testID="settings-content" style={{ flex: 1, minHeight: 0 }}>
            <View
              style={{
                width: "100%",
                maxWidth: SETTINGS_CONTENT_MAX_WIDTH_PX,
                marginHorizontal: "auto",
                paddingHorizontal: wideRail() ? 32 : 16,
                paddingBottom: 40,
                gap: 32,
              }}
            >
              {props.children}
            </View>
          </Scroll>
        </View>
      </View>
    </View>
  );
}

/** One rail entry: icon always, label beside it in the wide rail and under it
 * in the narrow (pointer-driven) rail. */
function SettingsRailEntry(props: {
  entry: SettingsSectionEntry;
  wide: boolean;
  stacked: boolean;
  selected: boolean;
  onSelect: (sectionId: string) => void;
}) {
  return (
    <View style={{ gap: 4 }}>
      <If when={props.wide && (props.entry.group ?? "") !== ""}>
        <Text
          style={{
            paddingHorizontal: 10,
            paddingBottom: 2,
            fontSize: typeScale.xs,
            fontWeight: 500,
            color: color.mutedForeground,
            textTransform: "uppercase",
          }}
        >
          {props.entry.group ?? ""}
        </Text>
      </If>
      <SettingsRailButton
        icon={props.entry.icon ?? "panel"}
        label={props.entry.label}
        testID={`settings-section-${props.entry.id}`}
        wide={props.wide}
        stacked={props.stacked}
        selected={props.selected}
        onPress={() => props.onSelect(props.entry.id)}
      />
    </View>
  );
}

/** A rail row: 40px tall in the wide rail, a 40px square in the icon rail, and
 * icon-over-label in the narrow rail of a pointer-driven host. */
function SettingsRailButton(props: {
  icon: IconName;
  label: string;
  testID: string;
  wide: boolean;
  stacked: boolean;
  selected?: boolean;
  onPress: () => void;
}) {
  return (
    <View
      testID={props.testID}
      focusable
      role="button"
      accessibilityLabel={props.label}
      accessibilityState={{ selected: props.selected ?? false }}
      onPress={props.onPress}
      hoverStyle={{ backgroundColor: color.hover }}
      activeStyle={{ backgroundColor: color.glassStateArmed }}
      // The rail is the settings page's primary navigation and it is a `View`
      // with `role="button"`, so the host draws no ring of its own: without
      // this a keyboard reader cannot tell which section Tab is on (2.4.7).
      // Same ring as every other control (`components/styles.tsx`).
      focusStyle={focusRing()}
      style={{
        height: props.stacked ? 56 : 40,
        flexDirection: props.stacked ? "column" : "row",
        alignItems: "center",
        justifyContent: props.wide ? "flex-start" : "center",
        gap: props.stacked ? 4 : 8,
        paddingHorizontal: props.wide ? 10 : 0,
        borderRadius: kitRadius.md,
        borderCurve: "continuous",
        ...(props.selected ? glassState() : {}),
        transitionProperty: "background-color",
        transitionDuration: motion.fast,
      }}
    >
      <Icon
        name={props.icon}
        size={16}
        tint={props.selected ? color.foreground : color.mutedForeground}
      />
      <If when={props.wide || props.stacked}>
        <Text
          style={{
            fontSize: props.stacked ? typeScale.sm : typeScale.base,
            fontWeight: props.selected ? 600 : 400,
            color: props.selected ? color.foreground : color.mutedForeground,
            numberOfLines: 1,
            textAlign: "center",
          }}
        >
          {props.label}
        </Text>
      </If>
    </View>
  );
}
