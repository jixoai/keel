// TUI gate for Settings › 关于 › 更新's dual channel (change
// keel-update-dual-channel, issue #784).
//
// The channel choice is a first-screen fact: the active channel and the
// Stable/Alpha control sit in the card body, never inside the collapsed
// `settings-update-advanced` disclosure. An `update.manage` holder can switch
// (PUT channel + immediate re-check through the existing save-settings port);
// a read-only account (`update.read` only) sees the channel named but no
// switch. The negative control pins the old collapsed placement and the
// disclosure content being hidden, so these assertions would fail on it.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { openSettings } from "../../screens/shell-test-helpers";
import { openSettingsSection } from "../../screens/settings-test-helpers";
import updatePanelSourceUrl from "./update-panel.tsx?url";

type OpenApp = Awaited<ReturnType<typeof open>>;

/** Count the layout-tree nodes carrying a testID (a zero-size marker may not
 * be a press target, so `shows()` misses it; presence is what this counts). */
const countNodes = (app: OpenApp, testID: string): number => {
  type Node = { testID?: string; children?: Node[] };
  const walk = (nodes: Node[]): number =>
    nodes.reduce(
      (total, node) => total + (node.testID === testID ? 1 : 0) + walk(node.children ?? []),
      0,
    );
  return walk(app.layoutTree() as unknown as Node[]);
};

const hasNode = (app: OpenApp, testID: string): boolean => countNodes(app, testID) > 0;

/** The real shell with no embedding handlers; fixture launch params carry the
 * state switches (`setLocale("zh-CN")` so the copy is the product's zh-CN). */
const openShellAt = async (section: "about", width: number) => {
  setLocale("zh-CN");
  const app = await open("../../../App.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell");
  await openSettings(app);
  await openSettingsSection(app, section);
  return app;
};

const openUpdateHarness = async (scenario2: "manage" | "readonly") => {
  setLocale("zh-CN");
  return open("./update-panel.harness.tsx", {
    width: 1280,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: scenario2 } },
  });
};

/** The harness's recorded save/check calls (see `update-panel-calls`). */
const callsOf = (app: OpenApp): string[] => {
  const line = app.texts().find((text) => text.startsWith("calls=")) ?? "";
  const body = line.slice("calls=".length);
  return body === "" ? [] : body.split("|");
};

test("TUI: 关于→更新——首屏可见当前通道与 Stable/Alpha 切换（不展开折叠区）", async () => {
  const app = await openShellAt("about", 1280);
  await app.waitFor("id:settings-about");
  await app.waitFor("id:settings-update");
  await app.waitFor("id:settings-update-channel-current");
  // The channel row is in the card body: visible with the disclosure closed.
  expect(app.shows("id:settings-update-advanced")).toBe(true);
  expect(app.accessibility("label:更新镜像设置")?.expanded).toBe(false);
  expect(hasNode(app, "settings-update-advanced")).toBe(true);
  expect(app.shows("id:settings-update-channel")).toBe(true);
  expect(app.shows("id:settings-update-channel-stable")).toBe(true);
  expect(app.shows("id:settings-update-channel-alpha")).toBe(true);
  // The active channel names the stable lane, and the segmented control's
  // stable segment is checked.
  const text = app.texts().join("\n");
  expect(text).toContain("当前通道：Stable 稳定版");
  expect(app.accessibility("id:settings-update-channel-stable")?.checked).toBe("true");
  expect(app.accessibility("id:settings-update-channel-alpha")?.checked).toBe("false");
  // The channel control is inside the update card's rectangle.
  const card = app.layout("id:settings-update");
  const control = app.layout("id:settings-update-channel");
  expect(card).not.toBeNull();
  expect(control).not.toBeNull();
  expect(control!.x).toBeGreaterThanOrEqual(card!.x);
  expect(control!.x + control!.width).toBeLessThanOrEqual(card!.x + card!.width + 0.5);
  expect(control!.y).toBeGreaterThanOrEqual(card!.y);
  expect(control!.y + control!.height).toBeLessThanOrEqual(card!.y + card!.height + 0.5);
  // Negative control: the disclosure's own fields are hidden while collapsed,
  // so a selector buried there (the old placement) is not a visible control.
  expect(app.shows("id:settings-update-mirror")).toBe(false);
  expect(app.shows("id:settings-update-manifest")).toBe(false);
  expect(app.shows("id:settings-update-save")).toBe(false);
}, 60_000);

test("TUI: 关于→更新——切到 Alpha 立即保存并重新检查，折叠区没有重复的通道控件", async () => {
  const app = await openShellAt("about", 1280);
  await app.waitFor("id:settings-about");
  await app.waitFor("id:settings-update-channel-current");
  // Fixture starts on stable.
  expect(app.texts().join("\n")).toContain("当前通道：Stable 稳定版");
  // One press = draft + save-settings port (PUT channel) + re-check: the
  // fixture answers the selected lane and the card syncs back to it.
  await app.press("label:Alpha 预发布");
  await app.waitFor("text:/当前通道：Alpha 预发布/");
  expect(app.accessibility("id:settings-update-channel-alpha")?.checked).toBe("true");
  expect(app.accessibility("id:settings-update-channel-stable")?.checked).toBe("false");
  expect(app.shows("id:settings-update-channel-readonly")).toBe(false);

  // Open the mirror disclosure: the channel control is still the card body's
  // one source of truth; the disclosure carries mirror/manifest/save only.
  await app.press("label:更新镜像设置");
  await app.waitFor("id:settings-update-mirror");
  expect(hasNode(app, "settings-update-channel")).toBe(true);
  expect(countNodes(app, "settings-update-channel")).toBe(1);
  expect(hasNode(app, "settings-update-channel-current")).toBe(true);
  expect(app.shows("id:settings-update-save")).toBe(true);
}, 60_000);

test("TUI: 关于→更新——只读账号看到当前通道与说明，没有可切换控件", async () => {
  const app = await openUpdateHarness("readonly");
  await app.waitFor("id:update-panel-harness");
  await app.waitFor("id:weight-settings-update-state-idle");
  await app.waitFor("id:settings-update-channel-current");
  const text = app.texts().join("\n");
  expect(text).toContain("当前通道：Stable 稳定版");
  expect(text).toContain("只读账号：需要 update.manage 权限才能切换通道。");
  // No switch is offered or mounted at all.
  expect(app.shows("id:settings-update-channel")).toBe(false);
  expect(hasNode(app, "settings-update-channel")).toBe(false);
  expect(hasNode(app, "settings-update-channel-stable")).toBe(false);
  expect(hasNode(app, "settings-update-channel-alpha")).toBe(false);
}, 60_000);

test("TUI: 关于→更新——update.manage 持有者拿到可切换的通道控件", async () => {
  const app = await openUpdateHarness("manage");
  await app.waitFor("id:update-panel-harness");
  await app.waitFor("id:weight-settings-update-state-idle");
  await app.waitFor("id:settings-update-channel");
  expect(app.shows("id:settings-update-channel-stable")).toBe(true);
  expect(app.shows("id:settings-update-channel-alpha")).toBe(true);
  expect(app.shows("id:settings-update-channel-readonly")).toBe(false);
  expect(app.accessibility("id:settings-update-channel-stable")?.checked).toBe("true");
}, 60_000);

test("TUI: 关于→更新——切到 Alpha 走 save-settings 端口（PUT channel + 立即重新检查）", async () => {
  // The badge reads the draft, so the earlier switch case would stay green if
  // `props.onSave()` were deleted. This case pins the port: the harness spy
  // records the PUT and the re-check, and the fixture's remembered channel
  // proves the write landed (a second harness mount would answer alpha).
  const app = await openUpdateHarness("manage");
  await app.waitFor("id:update-panel-harness");
  await app.waitFor("id:weight-settings-update-state-idle");
  await app.waitFor("id:settings-update-channel");
  expect(callsOf(app)).toEqual([]);
  await app.press("label:Alpha 预发布");
  await app.waitFor("text:/calls=save:alpha\|check:alpha/");
  expect(callsOf(app)).toEqual(["save:alpha", "check:alpha"]);
  expect(app.texts().join("\n")).toContain("当前通道：Alpha 预发布");
  expect(app.accessibility("id:settings-update-channel-alpha")?.checked).toBe("true");
  // Switching back to stable is one more save + re-check pair, not a silent
  // draft edit.
  await app.press("label:Stable 稳定版");
  await app.waitFor("text:/calls=save:alpha\|check:alpha\|save:stable\|check:stable/");
  expect(callsOf(app)).toEqual(["save:alpha", "check:alpha", "save:stable", "check:stable"]);
}, 60_000);

test("TUI: 静态审计——通道控件不在 settings-update-advanced 折叠块内", async () => {
  const source = await (await fetch(updatePanelSourceUrl)).text();
  expect(source.length).toBeGreaterThan(1000);
  const collapsibleStart = source.indexOf('testID="settings-update-advanced"');
  expect(collapsibleStart).toBeGreaterThan(0);
  const openAt = source.lastIndexOf("<Collapsible", collapsibleStart);
  const closeAt = source.indexOf("</Collapsible>", collapsibleStart);
  expect(openAt).toBeGreaterThanOrEqual(0);
  expect(closeAt).toBeGreaterThan(collapsibleStart);
  const disclosure = source.slice(openAt, closeAt);
  // The old implementation mounted <Select testID="settings-update-channel">
  // inside this Collapsible; that would fail this audit (and the visibility
  // assertions above, since the disclosure is collapsed by default).
  expect(disclosure.includes("settings-update-channel")).toBe(false);
  // The one channel control lives in the card body, before the disclosure.
  const controlAt = source.indexOf('testID="settings-update-channel"');
  expect(controlAt).toBeGreaterThanOrEqual(0);
  expect(controlAt).toBeLessThan(openAt);
  // The disclosure's remaining fields are mirror/manifest/save only.
  expect(disclosure.includes("settings-update-mirror")).toBe(true);
  expect(disclosure.includes("settings-update-manifest")).toBe(true);
  expect(disclosure.includes("settings-update-save")).toBe(true);
}, 60_000);
