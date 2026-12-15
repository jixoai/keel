// Issue #381 item 2: the primary navigation's table, the phone's 4 + 更多
// partition and the collapsed-state gates. Pure, so every host runs them.
import { expect, test } from "nsh/test";
import {
  MOBILE_PRIMARY_MAX,
  PRIMARY_NAV,
  PRIMARY_NAV_NARROW_BELOW_PX,
  mobilePrimaryPartition,
  primaryNavNarrow,
  primaryNavRoute,
  primaryNavToggleVisible,
  visiblePrimaryNav,
} from "./nav-model";
import { primaryNavCollapsedNow, primaryNavPreference } from "./nav-state";

test("one table holds every first-level entry, settings pinned to the footer", () => {
  expect(PRIMARY_NAV.map((entry) => entry.id)).toEqual([
    "workspace",
    "board",
    "bots",
    "teams",
    "settings",
  ]);
  expect(PRIMARY_NAV.filter((entry) => entry.footer === true).map((entry) => entry.id)).toEqual([
    "settings",
  ]);
});

test("the gate filters without reordering", () => {
  const visible = visiblePrimaryNav((entry) => entry.id !== "board");
  expect(visible.map((entry) => entry.id)).toEqual(["workspace", "bots", "teams", "settings"]);
  expect(visiblePrimaryNav(() => false)).toEqual([]);
});

test("a phone shows four entries and overflows the rest into 更多", () => {
  const five = primaryNavPartitionFor(5);
  expect(five.tabs.length).toBe(MOBILE_PRIMARY_MAX);
  expect(five.overflow.length).toBe(1);
  expect(five.overflow[0].id).toBe("settings");

  const four = primaryNavPartitionFor(4);
  expect(four.tabs.length).toBe(4);
  expect(four.overflow.length).toBe(0);

  const six = mobilePrimaryPartition([
    ...PRIMARY_NAV.slice(0, 5),
    { id: "identity", labelKey: "shell.chapter.teams", icon: "users" },
  ]);
  expect(six.tabs.map((entry) => entry.id)).toEqual(["workspace", "board", "bots", "teams"]);
  expect(six.overflow.length).toBe(2);
});

test("the phone never needs the desktop toggle", () => {
  expect(primaryNavToggleVisible(true)).toBe(false);
  expect(primaryNavToggleVisible(false)).toBe(true);
});

test("a narrow desktop keeps the list open at its floor width", () => {
  expect(primaryNavNarrow(PRIMARY_NAV_NARROW_BELOW_PX - 1)).toBe(true);
  expect(primaryNavNarrow(PRIMARY_NAV_NARROW_BELOW_PX)).toBe(false);
});

test("the list is expanded until the reader collapses it", () => {
  primaryNavPreference.set(null);
  expect(primaryNavCollapsedNow()).toBe(false);
  primaryNavPreference.set(true);
  expect(primaryNavCollapsedNow()).toBe(true);
  primaryNavPreference.set(false);
  expect(primaryNavCollapsedNow()).toBe(false);
  primaryNavPreference.set(null);
});

test("only chapter routes carry the primary list", () => {
  for (const route of ["workspace", "board", "bots", "teams", "identity", "records"]) {
    expect(primaryNavRoute(route)).toBe(true);
  }
  for (const route of ["settings", "plugins", "kit", "gone"]) {
    expect(primaryNavRoute(route)).toBe(false);
  }
});

/** The table's first `count` entries, as the component sees them after its
 * capability filter. */
function primaryNavPartitionFor(count: number) {
  return mobilePrimaryPartition(PRIMARY_NAV.slice(0, count));
}
