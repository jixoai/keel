// The settings page's content (issues #145/#161; S2-B #528; #672 tree nav).
//
// The navigation is a two-level menu tree: the six groups of `settings-nav.ts`
// are the first level and their sections are nested directly under them
// (`SettingsNavTree` over the pinned Solid Glass `Tree`). There is one tree at
// every width — the page-internal section tabs and the shell's flat
// `secondaryNav` group column are gone (alpha zero compatibility):
//
//   ≥1280   one row: the docked `settings-nav` column (280 px) with the tree
//           and the reading column `settings-content` beside it, all inside
//           NativeShell's `contentMode="fill"` floating card. `/settings`
//           keeps the group map (`SettingsHomeGroups`) as its landing.
//   768–1279 and <768
//           the reading column owns the card width; `/settings` is the tree
//           itself (single-column home); a section page opens the same tree
//           from the breadcrumb band's navigation action in a left `Sheet`.
//
// The breadcrumb band keeps its back/home actions and the section-page title;
// the reading column keeps the h-12 band + max-w-4xl measure. URL deep links
// (`/settings/<section>`), the device's remembered section, the page-level
// permission gate and the fixture data paths are unchanged.
//
// NSH components run once: every prop that changes is a getter, and every
// reactive read sits inside JSX.
import type { JSX } from "nsh";
import { Scroll, signal, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import {
  box,
  Button,
  color,
  focusRing,
  glassState,
  overlayHeight,
  PANE_BREAKPOINT_DESKTOP_PX,
  PANE_BREAKPOINT_TABLET_PX,
  PANE_BREAKPOINT_WIDE_PX,
  radius,
  rowHeight,
  SETTINGS_BREADCRUMB_HEIGHT_PX,
  SETTINGS_CONTENT_MAX_WIDTH_PX,
  SETTINGS_NAV_WIDTH_PX,
  Sheet,
  space,
  typeScale,
  weight,
} from "../ui/kit";
import { Icon, type IconName } from "../ui/icons";
import {
  defaultSectionOfGroup,
  SETTINGS_GROUPS,
  settingsSectionsOfGroup,
  type SettingsGroup,
  type SettingsSection,
} from "./settings-nav";
import {
  settingsExpandedGroups,
  settingsNavContentHeight,
  SettingsNavTree,
} from "./settings-nav-tree";

/** The phone band: one content column, master–detail with a back path. */
export const SETTINGS_PHONE_MAX_WINDOW_PX = PANE_BREAKPOINT_TABLET_PX;

export function settingsPhoneLayout(viewportWidthPx: number): boolean {
  return viewportWidthPx < SETTINGS_PHONE_MAX_WINDOW_PX;
}

/** The band that docks the navigation tree as the page's leading column:
 * ≥1280 keeps the three-column experience (shell rail + tree + content); a
 * 768–1279 card is too narrow for a 280 px tree beside the reading floor
 * (768 card content = 560 px), so the same tree opens as a drawer there. */
export function settingsNavDocked(viewportWidthPx: number): boolean {
  return viewportWidthPx >= PANE_BREAKPOINT_WIDE_PX;
}

/** The settings tree drawer's open state (<1280 section pages). */
export const settingsNavSheetOpen = signal(false);

/** The sheet header + body padding the tree's bounded height leaves to the
 * sheet chrome (3 × space["4xl"] = 120 pt). */
const SHEET_CHROME_HEIGHT_PX = space["4xl"] * 3;

/** The tallest the drawer's tree may be on a viewport `viewportHeightPx`
 * tall: the content height capped to the sheet's remaining body height and to
 * the kit's tall-sheet cap (`overlayHeight.full`). Past it sg `Tree` scrolls
 * its rows, so an all-expanded tree never pushes the bottom sections out of
 * reach. */
export function settingsNavSheetMaxHeight(viewportHeightPx: number, contentHeightPx: number): number {
  const room = viewportHeightPx - SHEET_CHROME_HEIGHT_PX;
  return Math.max(rowHeight.base, Math.min(contentHeightPx, overlayHeight.full, room));
}

export interface SettingsFrameProps {
  /** The open section, or null for the settings home. */
  activeSection: () => SettingsSection | null;
  /** The group whose sections the content shows (the open section's group, or
   * the last group the reader visited on the home). */
  activeGroup: () => SettingsGroup;
  onSelectSection: (section: SettingsSection) => void;
  /** Back to the settings home (`/settings`). */
  onHome: () => void;
  /** Back to the workspace. */
  onBack: () => void;
  breadcrumb: () => string[];
  /** The open section's body. */
  children: JSX.Element;
  testID?: string;
}

export function SettingsFrame(props: SettingsFrameProps) {
  const phone = () => settingsPhoneLayout(windowSize().width);
  const compact = () => !phone() && windowSize().width < PANE_BREAKPOINT_DESKTOP_PX;
  const docked = () => settingsNavDocked(windowSize().width);

  const tree = (height?: () => number | undefined) => (
    <SettingsNavTree
      activeSection={props.activeSection}
      activeGroup={props.activeGroup}
      onSelectSection={(section) => {
        settingsNavSheetOpen.set(false);
        props.onSelectSection(section);
      }}
      height={height}
      testID="settings-nav-tree"
    />
  );

  return (
    <View
      testID={props.testID ?? "settings-page"}
      style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "row" }}
    >
      <If when={docked()}>
        <View
          testID="settings-nav"
          style={{
            width: SETTINGS_NAV_WIDTH_PX,
            flexShrink: 0,
            minHeight: 0,
            flexDirection: "column",
            paddingLeft: space.lg,
            paddingTop: space.sm,
            paddingBottom: space.sm,
            borderRightWidth: 1,
            borderRightColor: color.border,
          }}
        >
          <Text
            role="header"
            style={{
              fontSize: typeScale.xs,
              fontWeight: weight.semibold,
              color: color.mutedForeground,
              paddingHorizontal: space.sm,
              paddingBottom: space.xs,
              numberOfLines: 1,
            }}
          >
            {t("settings.title")}
          </Text>
          {tree()}
        </View>
      </If>

      <View style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
        <View
          testID="settings-breadcrumb"
          style={{
            height: SETTINGS_BREADCRUMB_HEIGHT_PX,
            flexShrink: 0,
            flexDirection: "row",
            alignItems: "center",
            paddingHorizontal: phone() || compact() || !docked() ? space["2xl"] : space["3xl"],
          }}
        >
          <View
            style={{
              width: "100%",
              maxWidth: SETTINGS_CONTENT_MAX_WIDTH_PX,
              marginHorizontal: "auto",
              flexDirection: "row",
              alignItems: "center",
              gap: space.xs,
            }}
          >
            <If when={!phone() && !compact()}>
              <Button
                testID="settings-back-workspace"
                variant="ghost"
                size="sm"
                icon="chevron-left"
                label={t("settings.backToWorkspace")}
                onPress={props.onBack}
              />
              <View style={{ width: 1, height: space.xl, backgroundColor: color.border, flexShrink: 0 }} />
            </If>
            <If when={compact()}>
              <IconButton
                testID="settings-back-workspace"
                icon="chevron-left"
                label={t("settings.backToWorkspace")}
                onPress={props.onBack}
              />
            </If>
            <If when={phone() && props.activeSection() !== null}>
              <IconButton
                testID="settings-back-section"
                icon="chevron-left"
                label={t("settings.back")}
                onPress={props.onHome}
              />
            </If>
            <If when={!docked() && props.activeSection() !== null}>
              <IconButton
                testID="settings-nav-button"
                icon="layers"
                label={t("settings.nav.open")}
                onPress={() => settingsNavSheetOpen.set(true)}
              />
            </If>
            <View style={{ flex: 1, minWidth: 0, flexDirection: "row", alignItems: "center", gap: space.xs }}>
              <Each of={props.breadcrumb()} key={(crumb) => crumb}>
                {(crumb, index) => (
                  <If when={!compact() || index() !== 1}>
                    <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, minWidth: 0, flexShrink: 1 }}>
                      <If when={index() > 0}>
                        <Icon name="chevron-right" size={12} tint={color.mutedForeground} />
                      </If>
                      <Text
                        style={{
                          fontSize: typeScale.sm,
                          fontWeight: index() === props.breadcrumb().length - 1 ? 600 : 400,
                          color:
                            index() === props.breadcrumb().length - 1
                              ? color.foreground
                              : color.mutedForeground,
                          numberOfLines: 1,
                          flexShrink: 1,
                          minWidth: 0,
                        }}
                      >
                        {crumb()}
                      </Text>
                    </View>
                  </If>
                )}
              </Each>
            </View>
            <If when={!phone() && props.activeSection() !== null}>
              <IconButton
                testID="settings-home-button"
                icon="panel"
                label={t("settings.home")}
                onPress={props.onHome}
              />
            </If>
            <If when={phone() && props.activeSection() === null}>
              <IconButton
                testID="settings-back-workspace"
                icon="chevron-left"
                label={t("settings.backToWorkspace")}
                onPress={props.onBack}
              />
            </If>
          </View>
        </View>

        <Scroll testID="settings-content" style={{ flex: 1, minHeight: 0 }}>
          <If
            when={!docked() && props.activeSection() === null}
            else={
              <View
                style={{
                  width: "100%",
                  maxWidth: SETTINGS_CONTENT_MAX_WIDTH_PX,
                  marginHorizontal: "auto",
                  paddingHorizontal: phone() ? space["2xl"] : space["3xl"],
                  paddingTop: space.xl,
                  paddingBottom: space["4xl"],
                  gap: space["3xl"],
                }}
              >
                <If when={props.activeSection() === null}>
                  <SettingsHomeGroups
                    activeGroup={props.activeGroup}
                    activeSection={props.activeSection}
                    onSelectGroup={(group) => props.onSelectSection(defaultSectionOfGroup(group))}
                    onSelectSection={props.onSelectSection}
                  />
                </If>
                <If when={props.activeSection() !== null}>{props.children}</If>
              </View>
            }
          >
            <View
              testID="settings-home"
              style={{
                width: "100%",
                maxWidth: SETTINGS_CONTENT_MAX_WIDTH_PX,
                marginHorizontal: "auto",
                paddingHorizontal: phone() ? space["2xl"] : space["3xl"],
                paddingTop: space.xl,
                paddingBottom: space["4xl"],
              }}
            >
              <SettingsHomeNav
                activeSection={props.activeSection}
                activeGroup={props.activeGroup}
                onSelectSection={props.onSelectSection}
              />
            </View>
          </If>
        </Scroll>
      </View>

      <Sheet
        open={settingsNavSheetOpen()}
        side="left"
        width={SETTINGS_NAV_WIDTH_PX}
        title={t("settings.title")}
        closeLabel={t("common.close")}
        accessibilityLabel={t("settings.nav.open")}
        onOpenChange={(open) => settingsNavSheetOpen.set(open)}
        testID="settings-nav-sheet"
      >
        {tree(() =>
          settingsNavSheetMaxHeight(
            windowSize().height,
            settingsNavContentHeight(settingsExpandedGroups()),
          ),
        )}
      </Sheet>
    </View>
  );
}

/** The narrow/phone home: the tree itself is the single-column navigation
 * (the shell hides its own secondary column there and the card owns the
 * width), so the first and second levels are both on screen at the landing. */
function SettingsHomeNav(props: {
  activeSection: () => SettingsSection | null;
  activeGroup: () => SettingsGroup;
  onSelectSection: (section: SettingsSection) => void;
}) {
  return (
    <View testID="settings-home-nav" style={{ flexDirection: "column", gap: space.md }}>
      <SettingsNavTree
        activeSection={props.activeSection}
        activeGroup={props.activeGroup}
        onSelectSection={props.onSelectSection}
        height={() => settingsNavContentHeight(settingsExpandedGroups())}
      />
    </View>
  );
}

/** The settings home: the six groups, each naming its sections. The home is
 * the group map at the page level; a group opens its first section, and every
 * section keeps its own address. At ≥1280 it is the landing beside the docked
 * tree; at <1280 the tree itself is the home. */
export function SettingsHomeGroups(props: {
  activeGroup: () => SettingsGroup;
  activeSection: () => SettingsSection | null;
  onSelectGroup: (group: SettingsGroup) => void;
  onSelectSection: (section: SettingsSection) => void;
}) {
  return (
    <View testID="settings-home" style={{ flexDirection: "column", gap: space.md }}>
      <Each of={SETTINGS_GROUPS} key={(group) => group.id}>
        {(group) => {
          const sections = settingsSectionsOfGroup(group().id);
          return (
            <View
              testID={`settings-group-${group().id}`}
              accessibilityLabel={t(group().labelKey as Parameters<typeof t>[0])}
              role="button"
              focusable
              onPress={() => props.onSelectGroup(group().id)}
              hoverStyle={{ backgroundColor: color.hover }}
              focusStyle={focusRing()}
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: space.md,
                padding: space.md,
                borderRadius: radius.lg,
                borderCurve: "continuous",
                borderWidth: 1,
                borderColor: color.border,
                backgroundColor: color.muted,
                ...(props.activeGroup() === group().id ? glassState() : {}),
              }}
            >
              <View
                style={{
                  width: box.avatar,
                  height: box.avatar,
                  borderRadius: radius.md,
                  borderCurve: "continuous",
                  alignItems: "center",
                  justifyContent: "center",
                  backgroundColor: color.brandTint,
                  flexShrink: 0,
                }}
              >
                <Icon name={group().icon} size={16} tint={color.brand} />
              </View>
              <View style={{ flex: 1, minWidth: 0, gap: space.xxs }}>
                <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
                  {t(group().labelKey as Parameters<typeof t>[0])}
                </Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                  {t(group().descriptionKey as Parameters<typeof t>[0])}
                </Text>
                <View style={{ gap: space.xxs, paddingTop: space.xxs }}>
                  <Each of={sections} key={(section) => section.id}>
                    {(section) => (
                      <View
                        testID={`settings-section-${section().id}`}
                        role="button"
                        focusable
                        accessibilityLabel={t(section().labelKey as Parameters<typeof t>[0])}
                        onPress={() => props.onSelectSection(section().id)}
                        hoverStyle={{ backgroundColor: color.hover }}
                        focusStyle={focusRing()}
                        style={{
                          flexDirection: "row",
                          alignItems: "center",
                          gap: space.xs,
                          minHeight: rowHeight.compact,
                          paddingHorizontal: space.xs,
                          borderRadius: radius.sm,
                          borderCurve: "continuous",
                        }}
                      >
                        <Icon
                          name={section().icon}
                          size={14}
                          tint={
                            props.activeSection() === section().id
                              ? color.foreground
                              : color.mutedForeground
                          }
                        />
                        <Text
                          style={{
                            fontSize: typeScale.sm,
                            color:
                              props.activeSection() === section().id
                                ? color.foreground
                                : color.mutedForeground,
                          }}
                        >
                          {t(section().labelKey as Parameters<typeof t>[0])}
                        </Text>
                      </View>
                    )}
                  </Each>
                </View>
              </View>
              <Icon name="chevron-right" size={16} tint={color.mutedForeground} />
            </View>
          );
        }}
      </Each>
    </View>
  );
}

/** A compact square icon action for the breadcrumb band (back/home/nav). */
function IconButton(props: { testID: string; icon: IconName; label: string; onPress: () => void }) {
  return (
    <View
      testID={props.testID}
      focusable
      role="button"
      accessibilityLabel={props.label}
      onPress={props.onPress}
      hoverStyle={{ backgroundColor: color.hover }}
      focusStyle={focusRing()}
      style={{
        width: rowHeight.compact,
        height: rowHeight.compact,
        alignItems: "center",
        justifyContent: "center",
        borderRadius: radius.sm,
        borderCurve: "continuous",
        flexShrink: 0,
      }}
    >
      <Icon name={props.icon} size={16} tint={color.mutedForeground} />
    </View>
  );
}
