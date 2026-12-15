// The primary navigation's one table (issue #381 item 2).
//
// The rail, the phone tab bar and the phone's 「更多」 sheet all read this
// table, so a new first-level entry is added once and overflows into the sheet
// by itself. Navigation results and capability gates stay where they were: the
// table names each entry's capability keys and deployment feature, and the
// screen supplies the one visibility predicate.
import type { TranslationKey } from "nsh/i18n";
import type { IconName } from "../../ui/icons";
import { MANAGEMENT_KEYS, TASK_KEYS } from "./management";

/** Every chapter route, including the management faces that are entered from
 * settings rather than the daily rail. */
export type ChapterId = "workspace" | "board" | "bots" | "teams" | "identity" | "records";

/** The first-level ids: the chapters and the settings door. */
export type PrimaryNavId = ChapterId | "settings";

export interface PrimaryNavEntry {
  id: PrimaryNavId;
  labelKey: TranslationKey;
  icon: IconName;
  /** Any of these permissions opens the entry (`canAny`). */
  keys?: string[];
  /** The deployment feature that must be on (`can`). */
  feature?: string;
  /** Pinned below the scrolling list (desktop) rather than listed with the
   * chapters. Still one of the complete nav entries: on a phone it overflows
   * into 「更多」 with everything else past the fourth slot. */
  footer?: boolean;
}

/** The complete first-level navigation, in reading order. */
export const PRIMARY_NAV: readonly PrimaryNavEntry[] = [
  { id: "workspace", labelKey: "shell.chapter.workspace", icon: "message" },
  { id: "board", labelKey: "shell.chapter.board", icon: "inbox", keys: TASK_KEYS, feature: "board" },
  { id: "bots", labelKey: "shell.chapter.bots", icon: "bot", keys: MANAGEMENT_KEYS.bots },
  { id: "teams", labelKey: "shell.chapter.teams", icon: "users", keys: MANAGEMENT_KEYS.teams },
  { id: "settings", labelKey: "shell.settings", icon: "settings", footer: true },
];

/** The phone's slots before 「更多」: four entries, then the sheet. */
export const MOBILE_PRIMARY_MAX = 4;

/** Desktop viewports narrower than this give the list its 168px floor
 * (`paneWidth.leftNav.min`) so the session column and the 320px main floor
 * still fit; the list itself stays open (every entry stays reachable). */
export const PRIMARY_NAV_NARROW_BELOW_PX = 1024;

/** The routes on which the primary list exists (and the system bar's toggle
 * makes sense). Settings, plugins and the gallery render their own frames. */
const PRIMARY_NAV_ROUTES: readonly string[] = ["workspace", "board", "bots", "teams", "identity", "records"];

export function primaryNavRoute(route: string): boolean {
  return PRIMARY_NAV_ROUTES.includes(route);
}

/** The entries whose gate passes, in table order. */
export function visiblePrimaryNav(visible: (entry: PrimaryNavEntry) => boolean): PrimaryNavEntry[] {
  return PRIMARY_NAV.filter((entry) => visible(entry));
}

/** The phone's four slots and the 「更多」 overflow, with 「更多」 shown only
 * when something overflows. */
export function mobilePrimaryPartition(entries: readonly PrimaryNavEntry[]): {
  tabs: PrimaryNavEntry[];
  overflow: PrimaryNavEntry[];
} {
  if (entries.length <= MOBILE_PRIMARY_MAX) {
    return { tabs: [...entries], overflow: [] };
  }
  return {
    tabs: entries.slice(0, MOBILE_PRIMARY_MAX),
    overflow: entries.slice(MOBILE_PRIMARY_MAX),
  };
}

/** Whether the desktop toggle is offered: a pointer layout always offers it.
 * A phone's primary navigation is the bottom bar, which has no toggle. */
export function primaryNavToggleVisible(mobile: boolean): boolean {
  return !mobile;
}

/** Below this width the list takes its 168px floor instead of 208px. */
export function primaryNavNarrow(viewportWidthPx: number): boolean {
  return viewportWidthPx < PRIMARY_NAV_NARROW_BELOW_PX;
}
