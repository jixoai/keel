// The primary navigation's one table, adapted to the pinned Solid Glass
// `NativeShell` contract (S2-A, #528).
//
// The sidebar, the Windows horizontal strip, the phone bottom bar and the
// phone More sheet all read this one table through `primaryNavItems()`. A new
// first-level entry is added once, keeps its capability gate and navigation
// result, and overflows into More on a phone by itself. The table stays the
// single source for labels, icons, groups and gates.
import { t, type TranslationKey } from "nsh/i18n";
import type { ShellItem } from "../../ui/solid-glass";
import type { IconName } from "../../ui/icons";
import { store } from "../../data/store";
import { canAny } from "../../data/permissions";
import { can } from "../../data/capabilities";
import { MANAGEMENT_KEYS, TASK_KEYS } from "./management";

/** Every chapter route, including the management faces that are entered from
 * settings rather than the daily navigation. */
export type ChapterId = "workspace" | "board" | "teams" | "identity" | "records";

/** The first-level ids: the chapters and the settings door. */
export type PrimaryNavId = ChapterId | "settings";

export interface PrimaryNavEntry {
  id: PrimaryNavId;
  labelKey: TranslationKey;
  icon: IconName;
  /** The shell's group heading key (`ShellItem.group` is required). Settings
   * stays the last group/item; `railFooter` is a content slot only, not a
   * selectable nav footer row. */
  groupKey: TranslationKey;
  /** Any of these permissions opens the entry (`canAny`). */
  keys?: string[];
  /** The deployment feature that must be on (`can`). */
  feature?: string;
}

/** The complete first-level navigation, in reading order. */
export const PRIMARY_NAV: readonly PrimaryNavEntry[] = [
  { id: "workspace", labelKey: "shell.chapter.workspace", icon: "message", groupKey: "shell.nav.group.main" },
  {
    id: "board",
    labelKey: "shell.chapter.board",
    icon: "inbox",
    groupKey: "shell.nav.group.main",
    keys: TASK_KEYS,
    feature: "board",
  },
  {
    id: "teams",
    labelKey: "shell.chapter.teams",
    icon: "users",
    groupKey: "shell.nav.group.main",
    keys: MANAGEMENT_KEYS.teams,
  },
  { id: "settings", labelKey: "shell.settings", icon: "settings", groupKey: "shell.nav.group.settings" },
];

/** The phone's slots before 「更多」: at most three entries, then 更多 (Settings
 * lives in the complete sheet). */
export const MOBILE_PRIMARY_MAX = 3;

/** How many tabs the phone shows for `count` visible entries. NativeShell draws
 * More only when `items.length > mobileNavMax`; with the minimum two entries
 * (workspace + settings) a fixed 3 would drop More, and the phone toolbar hides
 * `headerMeta`, so notifications/sound/command/plugin top-band would have no
 * phone-reachable home. Reserving one slot for More keeps the shell's own
 * overflow door in every permission state while still capping tabs at 3.
 * (Upstream request recorded: `showMore() || Boolean(headerMeta)`.)
 */
export function mobilePrimaryMax(count: number): number {
  return Math.max(1, Math.min(MOBILE_PRIMARY_MAX, Math.trunc(count) - 1));
}

/** The entries whose gate passes, in table order. */
export function visiblePrimaryNav(visible: (entry: PrimaryNavEntry) => boolean): PrimaryNavEntry[] {
  return PRIMARY_NAV.filter((entry) => visible(entry));
}

/** The capability predicate: a chapter's keys/feature, and the settings door
 * (ungated, as before). No page reads a role name. */
export const primaryNavEntryVisible = (entry: PrimaryNavEntry): boolean =>
  (!entry.keys || canAny(entry.keys)) && (!entry.feature || can(entry.feature));

/** The visible primary navigation as `NativeShell` items. `title` and `group`
 * come from the localized table; icons map one-to-one onto sg's IconName. */
export function primaryNavItems(): ShellItem[] {
  return visiblePrimaryNav(primaryNavEntryVisible).map((entry) => ({
    id: entry.id,
    title: t(entry.labelKey),
    icon: entry.icon,
    group: t(entry.groupKey),
  }));
}

/** The one navigation result per entry: chapters open their route, settings
 * opens the settings page. */
export const openPrimaryNavEntry = (entry: PrimaryNavEntry): void => {
  if (entry.id === "settings") {
    store.openSettings();
    return;
  }
  store.openChapter(entry.id);
};

/** NativeShell reports a pressed item by id; resolve it through the one table
 * so the result never drifts from the rendered rows. Re-check the capability
 * gate at dispatch: a stale row in a sheet must not open a chapter this account
 * cannot read after a permission change. */
export function navigatePrimaryNav(id: string): void {
  const entry = PRIMARY_NAV.find((candidate) => candidate.id === id);
  if (entry && primaryNavEntryVisible(entry)) openPrimaryNavEntry(entry);
}
