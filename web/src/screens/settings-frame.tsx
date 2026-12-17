// The settings frame (issues #145/#161): groups → sections → one page.
//
// The frame is the navigation, not the content: the left column is the six
// groups, the middle column is the sections of the open group, and the card on
// the right is the one open section. The three columns are the #147
// `ResizablePane` (drag, keyboard steps, double-click reset, persisted width)
// at ≥1280; 768–1279 drops to the group rail plus a section tab strip, and
// 390 is one column where a section page has a back path to the settings home.
// No screen writes its own splitter.
//
// NSH components run once: every prop that changes is a getter, and every
// reactive read sits inside JSX.
import type { JSX } from "nsh";
import { Scroll, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import {
  box,
  color,
  focusRing,
  glassBlur,
  glassState,
  lineHeight,
  paneWidth,
  PANE_BREAKPOINT_WIDE_PX,
  PANE_BREAKPOINT_TABLET_PX,
  radius,
  ResizablePane,
  rowHeight,
  touchTarget,
  SETTINGS_BREADCRUMB_HEIGHT_PX,
  SETTINGS_CONTENT_MAX_WIDTH_PX,
  space,
  typeScale,
  weight,
  workshop,
} from "../ui/kit";
import { Icon, type IconName } from "../ui/icons";
import {
  defaultSectionOfGroup,
  SETTINGS_GROUPS,
  settingsGroupEntry,
  settingsSectionEntry,
  settingsSectionsOfGroup,
  type SettingsGroup,
  type SettingsGroupEntry,
  type SettingsSection,
  type SettingsSectionEntry,
} from "./settings-nav";

/** The phone band: one column, master–detail with a back path. */
export const SETTINGS_PHONE_MAX_WINDOW_PX = PANE_BREAKPOINT_TABLET_PX;

export function settingsPhoneLayout(viewportWidthPx: number): boolean {
  return viewportWidthPx < SETTINGS_PHONE_MAX_WINDOW_PX;
}

/** The three-column band is the reference's wide breakpoint (1280): at 1024
 * the group rail plus the section rail would leave the model rows less width
 * than their wide layout needs, so 1024–1279 keeps the group rail + content
 * card with the section tab strip. */
export function settingsThreeColumnLayout(viewportWidthPx: number): boolean {
  return viewportWidthPx >= PANE_BREAKPOINT_WIDE_PX;
}

export interface SettingsFrameProps {
  /** The open section, or null for the settings home. */
  activeSection: () => SettingsSection | null;
  /** The group whose sections the middle column lists (the open section's
   * group, or the last group the reader visited on the home). */
  activeGroup: () => SettingsGroup;
  onSelectGroup: (group: SettingsGroup) => void;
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
  const threeColumn = () => settingsThreeColumnLayout(windowSize().width);

  const content = () => (
    <SettingsContentCard
      phone={phone}
      threeColumn={threeColumn}
      activeSection={props.activeSection}
      activeGroup={props.activeGroup}
      breadcrumb={props.breadcrumb}
      onSelectSection={props.onSelectSection}
      onHome={props.onHome}
      onBack={props.onBack}
    >
      {props.children}
    </SettingsContentCard>
  );

  return (
    <View
      testID={props.testID ?? "settings-page"}
      style={{ flex: 1, minWidth: 0, flexDirection: "row", backgroundColor: color.background }}
    >
      <If
        when={phone()}
        else={
          <If
            when={threeColumn()}
            else={
              <View style={{ flex: 1, minWidth: 0, flexDirection: "row" }}>
                <View
                  testID="settings-groups"
                  style={{
                    width: paneWidth.leftNav.default,
                    flexShrink: 0,
                    borderRightWidth: 1,
                    borderColor: color.border,
                    backgroundColor: color.sidebar,
                  }}
                >
                  <GroupRail
                    activeGroup={props.activeGroup}
                    onSelectGroup={props.onSelectGroup}
                    onBack={props.onBack}
                  />
                </View>
                {content()}
              </View>
            }
          >
            {/* The settings home has no open section, so a second section rail
                would only repeat the home's own group cards (a three-layer
                duplicate at 1280). The home is group rail + content; opening
                any section restores the full three-column split. */}
            <If
              when={props.activeSection() === null}
              else={
                <ResizablePane
                  testID="settings-split"
                  mainTestID="settings-main"
                  mainMinWidthPx={320}
                  leftNav={{
                    testID: "settings-groups",
                    children: (
                      <GroupRail
                        activeGroup={props.activeGroup}
                        onSelectGroup={props.onSelectGroup}
                        onBack={props.onBack}
                      />
                    ),
                  }}
                  secondaryNav={{
                    testID: "settings-sections",
                    children: (
                      <SectionRail
                        activeGroup={props.activeGroup}
                        activeSection={props.activeSection}
                        onSelectSection={props.onSelectSection}
                      />
                    ),
                  }}
                  main={content()}
                />
              }
            >
              <View style={{ flex: 1, minWidth: 0, flexDirection: "row" }}>
                <View
                  testID="settings-groups"
                  style={{
                    width: paneWidth.leftNav.default,
                    flexShrink: 0,
                    borderRightWidth: 1,
                    borderColor: color.border,
                    backgroundColor: color.sidebar,
                  }}
                >
                  <GroupRail
                    activeGroup={props.activeGroup}
                    onSelectGroup={props.onSelectGroup}
                    onBack={props.onBack}
                  />
                </View>
                {content()}
              </View>
            </If>
          </If>
        }
      >
        <View style={{ flex: 1, minWidth: 0 }}>{content()}</View>
      </If>
    </View>
  );
}

function GroupRail(props: {
  activeGroup: () => SettingsGroup;
  onSelectGroup: (group: SettingsGroup) => void;
  onBack: () => void;
}) {
  return (
    <View
      testID="settings-group-rail"
      style={{
        flex: 1,
        minWidth: 0,
        flexDirection: "column",
        backgroundColor: color.sidebar,
        backdropFilter: glassBlur(),
        borderRightWidth: 1,
        borderColor: color.sidebarBorder,
        boxShadow: `inset -1px 0 0 ${color.glassEdge}, inset 0 1px 0 ${color.glassInner}`,
      }}
    >
      <View style={{ paddingHorizontal: space.sm, paddingTop: space.sm, paddingBottom: space.xs }}>
        <NavButton
          testID="settings-back"
          icon="chevron-left"
          label={t("settings.backToWorkspace")}
          onPress={props.onBack}
        />
      </View>
      <Scroll style={{ flex: 1, minHeight: 0 }}>
        <View style={{ paddingHorizontal: space.sm, paddingBottom: space.md, gap: space.xxs }}>
          <Each of={SETTINGS_GROUPS} key={(group) => group.id}>
            {(group) => (
              <NavButton
                testID={`settings-group-${group().id}`}
                icon={group().icon}
                label={t(group().labelKey as Parameters<typeof t>[0])}
                selected={props.activeGroup() === group().id}
                onPress={() => props.onSelectGroup(group().id)}
              />
            )}
          </Each>
        </View>
      </Scroll>
    </View>
  );
}

function SectionRail(props: {
  activeGroup: () => SettingsGroup;
  activeSection: () => SettingsSection | null;
  onSelectSection: (section: SettingsSection) => void;
}) {
  return (
    <View
      testID="settings-section-rail"
      style={{
        flex: 1,
        minWidth: 0,
        flexDirection: "column",
        backgroundColor: color.panel,
        backdropFilter: glassBlur(),
        borderRightWidth: 1,
        borderColor: color.border,
      }}
    >
      <View style={{ paddingHorizontal: space.md, paddingTop: space.md, paddingBottom: space.xs, gap: space.xxs }}>
        <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>
          {t(settingsGroupEntry(props.activeGroup()).labelKey as Parameters<typeof t>[0])}
        </Text>
        <Text
          style={{
            fontSize: typeScale.xs,
            color: color.mutedForeground,
            lineHeight: Math.round(typeScale.xs * lineHeight.normal),
          }}
        >
          {t(settingsGroupEntry(props.activeGroup()).descriptionKey as Parameters<typeof t>[0])}
        </Text>
      </View>
      <Scroll style={{ flex: 1, minHeight: 0 }}>
        <View style={{ paddingHorizontal: space.sm, paddingBottom: space.md, gap: space.xxs }}>
          <Each of={settingsSectionsOfGroup(props.activeGroup())} key={(section) => section.id}>
            {(section) => (
              <NavButton
                testID={`settings-section-${section().id}`}
                icon={section().icon}
                label={t(section().labelKey as Parameters<typeof t>[0])}
                selected={props.activeSection() === section().id}
                onPress={() => props.onSelectSection(section().id)}
              />
            )}
          </Each>
        </View>
      </Scroll>
    </View>
  );
}

function SettingsContentCard(props: {
  phone: () => boolean;
  threeColumn: () => boolean;
  activeSection: () => SettingsSection | null;
  activeGroup: () => SettingsGroup;
  breadcrumb: () => string[];
  onSelectSection: (section: SettingsSection) => void;
  onHome: () => void;
  onBack: () => void;
  children: JSX.Element;
}) {
  return (
    <View
      testID="settings-content-card"
      style={{
        flex: 1,
        minHeight: 0,
        minWidth: 0,
        borderWidth: 1,
        borderColor: color.glassEdge,
        borderRadius: radius.lg,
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
          paddingHorizontal: space.lg,
          gap: space.xs,
        }}
      >
        <If when={props.phone() && props.activeSection() !== null}>
          <IconButton
            testID="settings-back-section"
            icon="chevron-left"
            label={t("settings.back")}
            onPress={props.onHome}
          />
        </If>
        <Each of={props.breadcrumb()} key={(crumb) => crumb}>
          {(crumb, index) => (
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, minWidth: 0 }}>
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
                }}
              >
                {crumb()}
              </Text>
            </View>
          )}
        </Each>
        <View style={{ flex: 1 }} />
        <If when={!props.phone() && props.activeSection() !== null}>
          <IconButton
            testID="settings-home-button"
            icon="panel"
            label={t("settings.home")}
            onPress={props.onHome}
          />
        </If>
        <If when={props.phone() && props.activeSection() === null}>
          <IconButton
            testID="settings-back-workspace"
            icon="chevron-left"
            label={t("settings.backToWorkspace")}
            onPress={props.onBack}
          />
        </If>
      </View>

      <If when={!props.threeColumn() && props.activeSection() !== null}>
        <SectionTabs
          sections={settingsSectionsOfGroup(props.activeGroup())}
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
            paddingHorizontal: props.phone() ? workshop.mobileGutter : space["3xl"],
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

/** One group card on the settings home: the group's identity plus every
 * section it owns as a direct, clickable entry. */
function SettingsHomeCard(props: {
  group: SettingsGroupEntry;
  activeGroup: () => SettingsGroup;
  activeSection: () => SettingsSection | null;
  onSelectGroup: (group: SettingsGroup) => void;
  onSelectSection: (section: SettingsSection) => void;
}) {
  const group = () => props.group;
  const sections = () => settingsSectionsOfGroup(group().id);
  const phone = () => settingsPhoneLayout(windowSize().width);
  return (
    <View
      testID={phone() ? `settings-group-${group().id}` : `settings-home-group-${group().id}`}
      accessibilityLabel={t(group().labelKey as Parameters<typeof t>[0])}
      role="button"
      focusable
      onPress={() => props.onSelectGroup(group().id)}
      hoverStyle={{ backgroundColor: color.hover }}
      focusStyle={focusRing()}
      style={{
        flexDirection: "row",
        alignItems: "flex-start",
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
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>
          {t(group().labelKey as Parameters<typeof t>[0])}
        </Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t(group().descriptionKey as Parameters<typeof t>[0])}
        </Text>
        {/* Every section stays a direct, visible entry on the home at every
            width (Owner signal on #381: settings must not hide features).
            The group press still opens its first section. */}
        <View style={{ gap: space.xxs, paddingTop: space.xxs }}>
          <Each of={sections()} key={(section) => section.id}>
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
                  minHeight: phone() ? touchTarget : rowHeight.compact,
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
}

/** The settings home: the six groups, each naming its sections. Wide desktop
 * lays them out in two columns so every group and all 14 section entries fit
 * the first 1280×900 screen without scrolling; narrower layouts keep one
 * column. The group opens its first section; every section keeps its own
 * address. */
export function SettingsHomeGroups(props: {
  activeGroup: () => SettingsGroup;
  activeSection: () => SettingsSection | null;
  onSelectGroup: (group: SettingsGroup) => void;
  onSelectSection: (section: SettingsSection) => void;
}) {
  const wideGrid = () => settingsThreeColumnLayout(windowSize().width);
  const rows = () => {
    const out: SettingsGroupEntry[][] = [];
    for (let index = 0; index < SETTINGS_GROUPS.length; index += 2) {
      out.push(SETTINGS_GROUPS.slice(index, index + 2));
    }
    return out;
  };
  const card = (group: SettingsGroupEntry) => (
    <SettingsHomeCard
      group={group}
      activeGroup={props.activeGroup}
      activeSection={props.activeSection}
      onSelectGroup={props.onSelectGroup}
      onSelectSection={props.onSelectSection}
    />
  );
  return (
    <View testID="settings-home" style={{ flexDirection: "column", gap: space.md }}>
      <If
        when={wideGrid()}
        else={
          <Each of={SETTINGS_GROUPS} key={(group) => group.id}>
            {(group) => card(group())}
          </Each>
        }
      >
        <Each of={rows()} key={(row) => row.map((group) => group.id).join("|")}>
          {(row) => (
            <View style={{ flexDirection: "row", alignItems: "stretch", gap: space.md }}>
              <Each of={row()} key={(group) => group.id}>
                {(group) => (
                  <View style={{ flex: 1, minWidth: 0, flexDirection: "column" }}>{card(group())}</View>
                )}
              </Each>
            </View>
          )}
        </Each>
      </If>
    </View>
  );
}

function SectionTabs(props: {
  sections: SettingsSectionEntry[];
  activeSection: () => SettingsSection | null;
  onSelect: (section: SettingsSection) => void;
}) {
  return (
    <View testID="settings-section-tabs" style={{ flexShrink: 0, borderBottomWidth: 1, borderColor: color.border }}>
      <View
        style={{
          flexDirection: "row",
          flexWrap: "wrap",
          gap: space.xxs,
          paddingHorizontal: space.lg,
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

function NavButton(props: {
  testID: string;
  icon: IconName;
  label: string;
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
      focusStyle={focusRing()}
      style={{
        height: rowHeight.head,
        flexDirection: "row",
        alignItems: "center",
        gap: space.sm,
        paddingHorizontal: space.sm,
        borderRadius: radius.md,
        borderCurve: "continuous",
        ...(props.selected ? glassState() : {}),
      }}
    >
      <Icon name={props.icon} size={16} tint={props.selected ? color.foreground : color.mutedForeground} />
      <Text
        style={{
          fontSize: typeScale.base,
          fontWeight: props.selected ? 600 : 400,
          color: props.selected ? color.foreground : color.mutedForeground,
          numberOfLines: 1,
        }}
      >
        {props.label}
      </Text>
    </View>
  );
}

/** A compact square icon action for the breadcrumb row (back/home). */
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
      }}
    >
      <Icon name={props.icon} size={16} tint={color.mutedForeground} />
    </View>
  );
}
