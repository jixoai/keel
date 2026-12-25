// S2-A #528: the primary navigation's one table adapted to NativeShell.
// Pure/capability cases, so every host runs them.
import { afterEach, expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { resetPermissions, setEffectivePermissions } from "../../data/permissions";
import { setClientCapabilities, setDeploymentCapabilities } from "../../data/capabilities";
import { store } from "../../data/store";
import { MOBILE_PRIMARY_MAX, PRIMARY_NAV, mobilePrimaryMax, navigatePrimaryNav, primaryNavItems, visiblePrimaryNav } from "./nav-model";
import { primaryNavCollapsedNow, primaryNavPreference } from "./nav-state";

afterEach(() => {
  setLocale(null);
  resetPermissions();
  store.route.set("workspace");
});

test("one table holds every first-level entry; settings is the last group/item", () => {
  expect(PRIMARY_NAV.map((entry) => entry.id)).toEqual([
    "workspace",
    "board",
    "teams",
    "settings",
  ]);
  expect(PRIMARY_NAV.map((entry) => entry.groupKey)).toEqual([
    "shell.nav.group.main",
    "shell.nav.group.main",
    "shell.nav.group.main",
    "shell.nav.group.settings",
  ]);
});

test("the gate filters without reordering", () => {
  const visible = visiblePrimaryNav((entry) => entry.id !== "board");
  expect(visible.map((entry) => entry.id)).toEqual(["workspace", "teams", "settings"]);
  expect(visiblePrimaryNav(() => false)).toEqual([]);
});

test("the phone reserves one slot for More in every permission state (max three tabs)", () => {
  expect(MOBILE_PRIMARY_MAX).toBe(3);
  // NativeShell draws More only when items.length > mobileNavMax. With the
  // minimum two visible entries (workspace + settings) a fixed 3 would hide
  // More, and with it the only phone home for headerMeta (notifications,
  // sound, command, plugin top-band, connection notice).
  expect([2, 3, 4, 5, 8].map((count) => mobilePrimaryMax(count))).toEqual([1, 2, 3, 3, 3]);
  for (const count of [2, 3, 4, 5]) {
    const tabs = mobilePrimaryMax(count);
    expect(tabs).toBeGreaterThanOrEqual(1);
    expect(tabs).toBeLessThanOrEqual(MOBILE_PRIMARY_MAX);
    expect(count - tabs).toBeGreaterThanOrEqual(1);
  }
  expect(mobilePrimaryMax(0)).toBe(1);
});

test("navigatePrimaryNav re-checks the capability gate before dispatch", () => {
  setClientCapabilities({ board: false });
  setDeploymentCapabilities({ features: { board: false } });
  setEffectivePermissions({ "session.read": "team" }, false);
  store.route.set("workspace");
  navigatePrimaryNav("board");
  expect(store.route()).toBe("workspace");

  setClientCapabilities({ board: true });
  setDeploymentCapabilities({ features: { board: true } });
  setEffectivePermissions({ "session.read": "team", "board.read": "team" }, false);
  navigatePrimaryNav("board");
  expect(store.route()).toBe("board");
});

test("primaryNavItems maps the visible table to localized NativeShell items", () => {
  setLocale("zh-CN");
  setEffectivePermissions({}, true);
  setClientCapabilities({ board: true });
  setDeploymentCapabilities({ features: { board: true } });
  const items = primaryNavItems();
  expect(items.map((item) => item.id)).toEqual(["workspace", "board", "teams", "settings"]);
  expect(items[0]).toEqual({ id: "workspace", title: "工作", icon: "message", group: "导航" });
  expect(items[3]).toEqual({ id: "settings", title: "设置", icon: "settings", group: "系统" });
});

test("primaryNavItems omits a capability-gated entry without reordering", () => {
  setLocale("zh-CN");
  setEffectivePermissions({ "session.read": "team" }, false);
  setClientCapabilities({ board: false });
  setDeploymentCapabilities({ features: { board: false } });
  expect(primaryNavItems().map((item) => item.id)).toEqual(["workspace", "settings"]);
});

test("the stored preference is expanded until the reader chose collapsed", () => {
  primaryNavPreference.set(null);
  expect(primaryNavCollapsedNow()).toBe(false);
  primaryNavPreference.set(true);
  expect(primaryNavCollapsedNow()).toBe(true);
  primaryNavPreference.set(false);
  expect(primaryNavCollapsedNow()).toBe(false);
  primaryNavPreference.set(null);
});
