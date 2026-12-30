// The settings navigation tree (issue #672).
//
// One two-level menu over the pinned Solid Glass `Tree`: the six groups of
// `settings-nav.ts` are the folder rows and their sections are the children
// nested directly under them. The navigation list itself carries the second
// level at every width — there is no page-internal tab strip and no flat
// `NativeShell.secondaryNav` group column.
//
// What this module owns:
//   · expansion (groups open/close; the open section's owning group is
//     revealed on deep link / route entry; the set is remembered per device in
//     `Storage` under `keel:settings:nav-expanded-groups`);
//   · the keyboard cursor (`selected` in sg `Tree`: Up/Down move it, Enter
//     opens a section or toggles a group, Left/Right collapse/expand and move,
//     Space toggles a group);
//   · the active destination marker (the open section keeps a full-row
//     selected surface, a leading jade rail and ink even while the cursor is
//     elsewhere; a locked section shows its lock mark but stays pressable so
//     the page-level permission face can answer);
//   · a direct-section group (团队与权限) is one destination row, never a
//     folder with a same-name child (#713).
//
// sg `Tree` supplies the accessibility contract: one tab stop (`role=tree` /
// `treeitem`), `aria-level`, `aria-expanded`, `aria-selected`, the
// focus-visible ring, the selected glass pane and the panel frame. This module
// draws only the row content (`renderItem`, sg's documented extension point)
// and sets the row height to the 44px touch floor (`rowHeight.base`).
import { effect, Storage, Text, View, type StyleProp, type ViewStyle } from "nsh";
import { t } from "nsh/i18n";
import { Tree, type TreeEntry, type TreeItem } from "../../ui/solid-glass";
import { box, color, corners, iconSize, radius, rowHeight, space, typeScale, weight } from "../../ui/kit";
import { Icon } from "../../ui/icons";
import { createCell } from "./runtime";
import { createWeightController } from "../runtime";
import { machine as navExpandedMachine, type NavExpandedEvent, type NavExpandedState } from "./nav-expanded.machine";
import { can, permissionsLoaded } from "../../data/permissions";
import {
  mergeExpandedGroups,
  normalizeExpandedGroups,
  parseSettingsExpandedGroups,
  parseSettingsTreeId,
  serializeSettingsExpandedGroups,
  SETTINGS_NAV_EXPANDED_STORAGE_KEY,
  settingsGroupDirectSection,
  settingsGroupEntry,
  settingsGroupOf,
  settingsSectionEntry,
  settingsTreeNodeRows,
  settingsTreeGroupId,
  settingsTreeSectionId,
  type SettingsGroup,
  type SettingsSection,
} from "./nav";

/** The height of one tree row: the 44px touch floor, so a finger and a
 * pointer hit the same band. */
export const SETTINGS_NAV_ROW_HEIGHT_PX = rowHeight.base;

/** The padding sg's panel/list puts around the rows (6 + 6 in `data.tsx`). */
const TREE_FRAME_PADDING_PX = space.lg;

/** The expanded groups (open folders in the tree). `expanded` is the
 * `settings.nav-expanded` machine's off/on state; the group list is the
 * controller input payload beside it. Module-level, so leaving the settings
 * page and returning keeps the tree as the reader left it. */
const expandedPayload = createCell<SettingsGroup[]>(["models"]);
const expandedController = createWeightController<NavExpandedState, NavExpandedEvent>(navExpandedMachine);
expandedController.dispatch({ type: "facts", count: expandedPayload().length });
export const settingsExpandedGroups = Object.assign(
  () => {
    expandedController.state();
    return expandedPayload();
  },
  {
    set: (groups: SettingsGroup[]) => {
      expandedPayload.set([...groups]);
      expandedController.dispatch({ type: "set", count: groups.length });
    },
  },
);

/** The tree's keyboard cursor (sg `Tree`'s `selected`): a controller input cell
 * (the payload is a tree id string). */
export const settingsNavCursor = createCell<string | null>(null);

let storageReadStarted = false;
let storageSettled = false;
let storageToken = 0;

/** The destination whose owning group was last revealed by a route entry
 * (module scope, not component-local: the drawer Sheet remounts its children
 * on every open, and a remount must not force-reopen a group the reader just
 * collapsed). */
let revealedDestination = "";

/** Write the expanded set in memory and (once the initial read settled, or
 * after any user change) to the device's storage. */
function persistExpanded(groups: readonly SettingsGroup[]): void {
  const next = normalizeExpandedGroups(groups);
  const current = settingsExpandedGroups();
  if (next.length !== current.length || next.some((id, index) => id !== current[index])) {
    settingsExpandedGroups.set(next);
  }
  storageSettled = true;
  void Storage.setItem(SETTINGS_NAV_EXPANDED_STORAGE_KEY, serializeSettingsExpandedGroups(next)).catch(() => {
    /* a host without storage just forgets the choice */
  });
}

/** A user toggle reported by the tree (press, Return/Space, Right/Left): it
 * wins over an in-flight storage read (token bump) and is persisted. */
function onUserExpanded(treeIds: readonly string[]): void {
  storageToken += 1;
  const groups: string[] = [];
  for (const id of treeIds) {
    const target = parseSettingsTreeId(id);
    if (target?.kind === "group") groups.push(target.group);
  }
  persistExpanded(normalizeExpandedGroups(groups));
}

/** Reveal the group that owns the open section (a deep link must show its
 * section). Runs once per destination (tracked at module scope, so a drawer
 * remount of the same destination does not reopen a group the reader
 * collapsed). The home (no section) never reveals: there the highlighted group
 * is only the last visit, not a destination that has to be opened. Before the
 * storage read settles the reveal is memory-only: the read merges with it
 * instead of being clobbered. */
function revealGroup(section: SettingsSection | null): void {
  if (section === null) return;
  const owner = settingsGroupOf(section);
  if (settingsExpandedGroups().includes(owner)) return;
  const next = normalizeExpandedGroups([...settingsExpandedGroups(), owner]);
  settingsExpandedGroups.set(next);
  if (storageSettled) {
    void Storage.setItem(SETTINGS_NAV_EXPANDED_STORAGE_KEY, serializeSettingsExpandedGroups(next)).catch(() => {
      /* a host without storage just forgets the choice */
    });
  }
}

/** Read the device's remembered expanded set once per session. `null` (absent
 * or invalid) keeps the in-memory default (which already includes the revealed
 * owner); a stored `[]` is an explicit all-collapsed choice and is honoured
 * (merged with the route's revealed owner so a deep link still shows its
 * section). A late answer never overrides a toggle made in flight. */
function restoreExpanded(revealedOwner: SettingsGroup | null): void {
  if (storageReadStarted) return;
  storageReadStarted = true;
  const token = ++storageToken;
  void (async () => {
    let raw: string | null = null;
    try {
      raw = await Storage.getItem(SETTINGS_NAV_EXPANDED_STORAGE_KEY);
    } catch {
      return;
    }
    if (token !== storageToken) return;
    storageSettled = true;
    const stored = parseSettingsExpandedGroups(raw);
    if (stored === null) return;
    const next = mergeExpandedGroups(stored, revealedOwner);
    settingsExpandedGroups.set(next);
  })();
}

/** The tree items from the one IA table: each group is a folder with its
 * sections nested. `Tree` shows a folder's children only while it is open. */
export function settingsNavTreeItems(): TreeItem[] {
  return settingsTreeNodeRows().map((row) => ({
    id: settingsTreeGroupId(row.group.id),
    label: t(row.group.labelKey as Parameters<typeof t>[0]),
    children: row.directSection
      ? []
      : row.sections.map((section) => ({
          id: settingsTreeSectionId(section.id),
          label: t(section.labelKey as Parameters<typeof t>[0]),
        })),
  }));
}

/** The tree's content height for an inline placement (home / sheet): one row
 * per visible group or section plus the frame padding. A pure helper so the
 * home and the sheet size the same tree the same way. `maxHeightPx` caps the
 * result to the space a bounded container (the sheet) can give the tree; the
 * caller wraps the tree in a scroll when the rows exceed it. */
export function settingsNavContentHeight(expanded: readonly SettingsGroup[], maxHeightPx?: number): number {
  let rows = 0;
  for (const row of settingsTreeNodeRows()) {
    rows += 1;
    if (row.directSection === undefined && expanded.includes(row.group.id)) rows += row.sections.length;
  }
  const raw = rows * SETTINGS_NAV_ROW_HEIGHT_PX + TREE_FRAME_PADDING_PX;
  return maxHeightPx === undefined ? raw : Math.min(raw, maxHeightPx);
}

export interface SettingsNavTreeProps {
  /** The open section, or null for the settings home. */
  activeSection: () => SettingsSection | null;
  /** The group the active path highlights (the open section's group, or the
   * last visited group on the home). */
  activeGroup: () => SettingsGroup;
  /** Open a section (URL, store, device memory and the permission gate stay
   * with the caller). */
  onSelectSection: (section: SettingsSection) => void;
  /** A placement with its own bounded height (the inline home tree, or the
   * sheet's capped scroll) passes a getter; a placement that fills its column
   * (the docked tree column) leaves it undefined and gets `flex: 1`. */
  height?: () => number | undefined;
  style?: StyleProp<ViewStyle>;
  testID?: string;
  accessibilityLabel?: string;
}

/** The two-level settings navigation tree. */
export function SettingsNavTree(props: SettingsNavTreeProps) {
  // The reveal and cursor effects key on the destination, not on the expanded
  // set or the cursor: after the reader collapses the owning group or moves
  // the cursor, the same destination stays as they left it (also across a
  // drawer remount of the tree, because the key lives at module scope).
  effect(() => {
    const section = props.activeSection();
    const group = props.activeGroup();
    const key = `${section ?? "home"}:${group}`;
    if (key === revealedDestination) return;
    revealedDestination = key;
    // A direct group's row IS its section's destination (#713): the tree
    // cursor/aria-selected names the group row, never a child that does not
    // exist.
    const directGroup =
      section === null ? null : (() => {
        const owner = settingsGroupOf(section);
        return settingsGroupDirectSection(owner) === section ? owner : null;
      })();
    settingsNavCursor.set(
      section === null
        ? settingsTreeGroupId(group)
        : directGroup !== null
          ? settingsTreeGroupId(directGroup)
          : settingsTreeSectionId(section),
    );
    revealGroup(section);
  });

  // Load the device's remembered set once; the reveal above may already have
  // run, so the stored set merges with the revealed owner.
  let started = false;
  effect(() => {
    const section = props.activeSection();
    // Read the expanded signal so a pre-read reveal is included in the merge.
    settingsExpandedGroups();
    if (started) return;
    started = true;
    restoreExpanded(section === null ? null : settingsGroupOf(section));
  });

  const openDirectGroup = (group: SettingsGroup) => {
    const direct = settingsGroupDirectSection(group);
    if (direct !== null) props.onSelectSection(direct);
  };
  const row = (entry: TreeEntry) => {
    const target = parseSettingsTreeId(entry.id);
    if (target === null) return <View />;
    if (target.kind === "group") {
      const group = settingsGroupEntry(target.group);
      const direct = settingsGroupDirectSection(target.group);
      const expanded = () => !direct && settingsExpandedGroups().includes(target.group);
      const activePath = () => props.activeGroup() === target.group;
      // A direct group is the destination itself (no same-name child): it is
      // active when its section is open, or on the home when its group is the
      // remembered last visit. A folder row is marked when the home is active
      // or its active section is hidden under it.
      const marked = () =>
        direct !== null
          ? activePath() && (props.activeSection() === null || props.activeSection() === direct)
          : activePath() && (props.activeSection() === null || !expanded());
      return (
        <View
          testID={`settings-nav-group-${target.group}`}
          style={{
            flex: 1,
            minWidth: 0,
            alignSelf: "stretch",
            flexDirection: "row",
            alignItems: "center",
            gap: space.sm,
            paddingRight: space.sm,
            paddingLeft: space.xs,
            borderRadius: radius.sm,
            ...corners(),
            ...(marked() ? { backgroundColor: color.selected } : null),
          }}
        >
          <If when={direct === null}>
            <Icon name={expanded() ? "chevron-down" : "chevron-right"} size={iconSize.xs} tint={color.mutedForeground} />
          </If>
          <If when={marked()}>
            <View
              testID={`settings-nav-current-group-${target.group}`}
              style={{
                width: box.selectionRail,
                height: space.xl,
                borderRadius: radius.pill,
                backgroundColor: color.primary,
                flexShrink: 0,
              }}
            />
          </If>
          <Icon name={group.icon} size={iconSize.sm} tint={activePath() ? color.foreground : color.mutedForeground} />
          <Text
            style={{
              flex: 1,
              minWidth: 0,
              fontSize: typeScale.base,
              fontWeight: weight.semibold,
              color: activePath() ? color.foreground : color.mutedForeground,
              numberOfLines: 1,
            }}
          >
            {t(group.labelKey as Parameters<typeof t>[0])}
          </Text>
        </View>
      );
    }
    const section = target.section;
    const entryInfo = settingsSectionEntry(section);
    const active = () => props.activeSection() === section;
    const locked = () => {
      const key = entryInfo.permission;
      return key !== undefined && permissionsLoaded() && !can(key);
    };
    return (
      <View
        testID={`settings-nav-section-${section}`}
        style={{
          flex: 1,
          minWidth: 0,
          alignSelf: "stretch",
          flexDirection: "row",
          alignItems: "center",
          gap: space.sm,
          paddingRight: space.sm,
          borderRadius: radius.sm,
          ...corners(),
          ...(active() ? { backgroundColor: color.selected } : null),
        }}
      >
        <View style={{ width: space["2xl"], alignSelf: "stretch", flexDirection: "row" }}>
          <View style={{ width: 1, alignSelf: "stretch", backgroundColor: color.border, marginLeft: space.md }} />
        </View>
        <If when={active()}>
          <View
            testID={`settings-nav-current-section-${section}`}
            style={{
              width: box.selectionRail,
              height: space.xl,
              borderRadius: radius.pill,
              backgroundColor: color.primary,
              flexShrink: 0,
            }}
          />
        </If>
        <Icon name={entryInfo.icon} size={iconSize.sm} tint={active() ? color.foreground : color.mutedForeground} />
        <Text
          style={{
            flex: 1,
            minWidth: 0,
            fontSize: typeScale.caption,
            fontWeight: weight.regular,
            color: active() ? color.foreground : color.mutedForeground,
            numberOfLines: 1,
          }}
        >
          {t(entryInfo.labelKey as Parameters<typeof t>[0])}
        </Text>
        <If when={locked()}>
          <View testID={`settings-nav-locked-${section}`} style={{ alignItems: "center", justifyContent: "center" }}>
            <Icon name="lock" size={iconSize.xs} tint={color.mutedForeground} />
          </View>
        </If>
      </View>
    );
  };

  return (
    <Tree
      testID={props.testID ?? "settings-nav-tree"}
      accessibilityLabel={props.accessibilityLabel ?? t("settings.nav.tree")}
      items={settingsNavTreeItems()}
      expanded={settingsExpandedGroups().map(settingsTreeGroupId)}
      selected={settingsNavCursor()}
      reveal
      itemStyle={{ height: SETTINGS_NAV_ROW_HEIGHT_PX }}
      style={[
        settingsNavTreeStyle(props),
        props.style ?? null,
      ]}
      onExpandedChange={(event) => onUserExpanded(event.expanded)}
      onSelectedChange={(event) => settingsNavCursor.set(event.selected)}
      onItemPress={(event) => {
        const target = parseSettingsTreeId(event.id);
        if (target?.kind === "section") props.onSelectSection(target.section);
        else if (target?.kind === "group") openDirectGroup(target.group);
      }}
      onAction={(event) => {
        const target = parseSettingsTreeId(event.id);
        if (target?.kind === "section") props.onSelectSection(target.section);
        else if (target?.kind === "group") openDirectGroup(target.group);
      }}
      renderItem={row}
    />
  );
}

/** The tree's sizing: a placement that passes a height gets exactly that
 * height (inline home / capped drawer scroll); otherwise it fills its column
 * (`flex: 1, minHeight: 0`) and sg `Tree`'s own list scrolls its rows. The
 * height getter is read here, inside the style prop, so an expanded-set change
 * re-evaluates it. */
function settingsNavTreeStyle(props: SettingsNavTreeProps): StyleProp<ViewStyle> {
  const height = props.height?.();
  return height !== undefined ? { height } : { flex: 1, minHeight: 0 };
}
