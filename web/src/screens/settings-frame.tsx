// The settings page's content (issues #145/#161; S2-B #528).
//
// The navigation now lives in the shell: the pinned Solid Glass NativeShell's
// secondary column lists the six groups (`App.tsx` builds it from
// `SETTINGS_GROUPS`; `settings-nav.ts` stays the one table). This frame is
// inside NativeShell's `contentMode="fill"` content column and draws only what
// belongs to the page:
//
//   breadcrumb/back band   「设置 › 分组 › 分区」, back to the workspace and the
//                          home button; a phone section gets the back icon
//   section tabs           the open group's sections (existing Keel tabs until
//                          the sg Tabs slice), one tab per section
//   one scrolling content  the group home (`SettingsHomeGroups`) or the open
//                          section body, a max-w-4xl reading column
//
// S2-B replaces the old group rail + section rail + glass content card at
// every desktop band: 1280+ shows the global primary sidebar + the shell's
// settings-groups secondary column + tabbed content; 1024-1279 keeps the same
// structure with the labelled breadcrumb; 768-1023 compacts the breadcrumb to
// an icon back action and drops the redundant group crumb (the group is already
// selected in the secondary column). The phone layout (≤767) hides the shell
// secondary column and keeps the group home, its section rows and the back
// paths in the content. Data, URL deep links, permission faces and the
// remembered section are unchanged.
//
// NSH components run once: every prop that changes is a getter, and every
// reactive read sits inside JSX.
import type { JSX } from "nsh";
import { Scroll, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import {
  box,
  Button,
  color,
  focusRing,
  glassState,
  PANE_BREAKPOINT_DESKTOP_PX,
  PANE_BREAKPOINT_TABLET_PX,
  radius,
  rowHeight,
  SETTINGS_BREADCRUMB_HEIGHT_PX,
  SETTINGS_CONTENT_MAX_WIDTH_PX,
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
  type SettingsSectionEntry,
} from "./settings-nav";

/** The phone band: one content column, master–detail with a back path. */
export const SETTINGS_PHONE_MAX_WINDOW_PX = PANE_BREAKPOINT_TABLET_PX;

export function settingsPhoneLayout(viewportWidthPx: number): boolean {
  return viewportWidthPx < SETTINGS_PHONE_MAX_WINDOW_PX;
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
  const sections = () => settingsSectionsOfGroup(props.activeGroup());
  // A one-section group needs no tab row at any width: the breadcrumb and the
  // page title already name the section, and a single pill adds a third copy.
  // Multi-section groups keep the content tabs (existing Keel tabs until S3).
  const showTabs = () =>
    props.activeSection() !== null && sections().length > 1;

  return (
    <View
      testID={props.testID ?? "settings-page"}
      style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}
    >
      <View
        testID="settings-breadcrumb"
        style={{
          height: SETTINGS_BREADCRUMB_HEIGHT_PX,
          flexShrink: 0,
          flexDirection: "row",
          alignItems: "center",
          paddingHorizontal: phone() || compact() ? space["2xl"] : space["3xl"],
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

      <If when={showTabs()}>
        <SectionTabs
          sections={sections()}
          activeSection={props.activeSection}
          onSelect={props.onSelectSection}
        />
      </If>

      <Scroll testID="settings-content" style={{ flex: 1, minHeight: 0 }}>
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
      </Scroll>
    </View>
  );
}

/** The settings home: the six groups, each naming its sections. The home is
 * the group map at the page level; a group opens its first section, and every
 * section keeps its own address. On a phone this is the only group navigation
 * (the shell hides its secondary column); on desktop it stays the landing
 * content beside the shell's group column. */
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

function SectionTabs(props: {
  sections: SettingsSectionEntry[];
  activeSection: () => SettingsSection | null;
  onSelect: (section: SettingsSection) => void;
}) {
  const phone = () => settingsPhoneLayout(windowSize().width);
  return (
    <View testID="settings-section-tabs" style={{ flexShrink: 0, borderBottomWidth: 1, borderColor: color.border }}>
      <View
        style={{
          width: "100%",
          maxWidth: SETTINGS_CONTENT_MAX_WIDTH_PX,
          marginHorizontal: "auto",
          flexDirection: "row",
          flexWrap: "wrap",
          gap: space.xxs,
          paddingHorizontal: phone() ? space["2xl"] : space["3xl"],
          paddingVertical: space.xs,
        }}
      >
        <Each of={props.sections} key={(section) => section.id}>
          {(section) => (
            <View
              testID={`settings-section-${section().id}`}
              role="button"
              focusable
              accessibilityLabel={t(section().labelKey as Parameters<typeof t>[0])}
              accessibilityState={{ selected: props.activeSection() === section().id }}
              onPress={() => props.onSelect(section().id)}
              hoverStyle={{ backgroundColor: color.hover }}
              focusStyle={focusRing()}
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: space.xs,
                paddingHorizontal: space.sm,
                paddingVertical: space.xs,
                borderRadius: radius.md,
                borderCurve: "continuous",
                ...(props.activeSection() === section().id ? glassState() : {}),
              }}
            >
              <Text
                style={{
                  fontSize: typeScale.sm,
                  fontWeight: props.activeSection() === section().id ? weight.semibold : weight.regular,
                  color:
                    props.activeSection() === section().id
                      ? color.foreground
                      : color.mutedForeground,
                  numberOfLines: 1,
                }}
              >
                {t(section().labelKey as Parameters<typeof t>[0])}
              </Text>
            </View>
          )}
        </Each>
      </View>
    </View>
  );
}

/** A compact square icon action for the breadcrumb band (back/home). */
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
