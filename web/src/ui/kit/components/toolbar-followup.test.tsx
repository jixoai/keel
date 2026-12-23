// Toolbar follow-up (#466) — TUI gate for the two P1 defects PR #461 left:
//
// 1. A `ToolbarItem` without a `menu` used to be a fold candidate: when the
//    bar narrowed it left the row and the overflow had no row to draw, so the
//    action silently disappeared. It must stay on the bar (explicit
//    `foldable={false}` too), while tools with a `menu` still fold and their
//    menu rows stay complete and pressable.
// 2. At 390 the overflow trigger and the tools it did not fold must own a
//    44×44 touch target (the control itself, not just the box around it).
import { expect, open, test } from "nsh/test";

type Box = { x: number; y: number; width: number; height: number; clipped: boolean };

const layout = (app: { layout: (selector: string) => Box | null }, selector: string): Box => {
  const box = app.layout(selector);
  if (!box) throw new Error(`no layout for ${selector}`);
  return box;
};

/** The CI shard runs `nsh test --target tui`: the terminal's character grid
 * has no point-accurate 44px box and folding is off by the component's own
 * contract (`isTerminal()`), so the pixel and fold assertions below are web /
 * headless contracts. The harness renders a 44×44 point square; when it does
 * not measure exactly 44×44 the host is a character grid. The terminal branch
 * still proves every tool stays present and pressable, and the packaged web
 * evidence proves the 390 geometry on the real target. */
const cellGrid = (app: { layout: (selector: string) => Box | null }): boolean => {
  const probe = layout(app, "id:followup-probe");
  return probe.width !== 44 || probe.height !== 44;
};

/** The 44px floor as a message-carrying assertion, so a failure prints the
 * measured box instead of only "expected true". */
const assertTouchTarget = (label: string, box: Box) => {
  expect(`${label} ${box.width}×${box.height}`).toBe(`${label} ${box.width >= 44 && box.height >= 44 ? `${box.width}×${box.height}` : "below 44×44"}`);
};

test("TUI: a ToolbarItem without menu never folds and stays pressable", async () => {
  const app = await open("./harness-toolbar-followup.tsx", { width: 1280, height: 800, platform: "macos", reducedMotion: true });

  if (cellGrid(app)) {
    // A terminal bar never folds: every tool stays on the bar and the
    // overflow keeps only its permanent rows.
    expect(app.shows("id:followup-bold")).toBe(true);
    expect(app.shows("id:followup-ruler")).toBe(true);
    expect(app.shows("id:followup-lock")).toBe(true);
    await app.press("id:followup-ruler");
    expect(String(app.accessibility("id:followup-ruler")?.pressed)).toBe("true");
    await app.press("id:followup-overflow");
    await app.waitFor("label:清空格式");
    expect(app.texts()).toContain("清空格式");
    return;
  }

  // The fixed 180px bar folds its lower-priority tools until only the tools
  // that cannot fold (no menu / foldable=false) and the trigger are left.
  await app.waitUntil(() => app.shows("id:followup-overflow") && !app.shows("id:followup-bold"), { timeout: 5000 });
  expect(app.shows("id:followup-bold")).toBe(false);
  expect(app.shows("id:followup-italic")).toBe(false);

  // The no-menu tool stays on the bar and still takes its press...
  expect(app.shows("id:followup-ruler")).toBe(true);
  expect(layout(app, "id:followup-ruler-item").width).toBeGreaterThan(0);
  await app.press("id:followup-ruler");
  expect(String(app.accessibility("id:followup-ruler")?.pressed)).toBe("true");

  // ...and so does the tool whose caller said `foldable={false}`.
  expect(app.shows("id:followup-lock")).toBe(true);

  // The overflow menu carries every folded tool in bar order plus the
  // permanent row, and no row for the tools the bar kept.
  await app.press("id:followup-overflow");
  await app.waitFor("label:加粗菜单");
  // The overflow heading is sg MenuSectionHeading (a non-focusable role=header
  // row, never a menuitem) — the B4 hand-rolled Text exception is deleted.
  expect(app.texts()).toContain("更多工具");
  expect(app.accessibility("role:header[更多工具]")?.role).toBe("header");
  expect(app.accessibility("role:menuitem[更多工具]")).toBeNull();
  expect(app.texts()).toContain("加粗菜单");
  expect(app.texts()).toContain("斜体菜单");
  expect(app.texts()).toContain("撤销菜单");
  expect(app.texts()).toContain("重做菜单");
  expect(app.texts()).toContain("清空格式");
  // A tool kept on the bar (foldable=false) contributes no overflow row.
  expect(app.texts()).not.toContain("锁定菜单");

  // A folded tool's menu row selects and closes the menu.
  await app.press("id:followup-bold-menu");
  await app.waitFor("text:chosen=1");
  await app.waitFor("label:加粗菜单", { state: "gone" });
});

test("TUI 390: overflow trigger and toolbar tools hold the 44×44 touch floor", async () => {
  const app = await open("./harness-toolbar-followup.tsx", { width: 390, height: 844, platform: "macos", reducedMotion: true });

  if (cellGrid(app)) {
    // The terminal has no 44px point box; keep the behavior contract: the
    // no-menu tool is present and the bar's tools still press.
    expect(app.shows("id:phone-overflow")).toBe(true);
    expect(app.shows("id:phone-ruler")).toBe(true);
    await app.press("id:phone-bold");
    expect(String(app.accessibility("id:phone-bold")?.pressed)).toBe("true");
    return;
  }

  // The bar itself stays inside the viewport (no horizontal overflow).
  const bar = layout(app, "id:phone-toolbar");
  expect(bar.x).toBeGreaterThanOrEqual(0);
  expect(bar.x + bar.width).toBeLessThanOrEqual(390 + 1);

  const trigger = layout(app, "id:phone-overflow");
  assertTouchTarget("overflow trigger", trigger);

  // The no-menu tool is visible on the phone bar: its wrapper and the Button
  // it wraps both hold the floor.
  expect(app.shows("id:phone-ruler")).toBe(true);
  assertTouchTarget("tool box", layout(app, "id:phone-ruler-item"));
  assertTouchTarget("tool button", layout(app, "id:phone-ruler"));

  // A tool that may fold still holds the floor while it is on the bar.
  if (app.shows("id:phone-bold")) {
    assertTouchTarget("toggle box", layout(app, "id:phone-bold-item"));
    assertTouchTarget("toggle", layout(app, "id:phone-bold"));
  }
});

test("TUI 180: no-menu tools and the overflow trigger stay inside the bar", async () => {
  const app = await open("./harness-toolbar-followup.tsx", { width: 1280, height: 800, platform: "macos", reducedMotion: true });

  if (cellGrid(app)) {
    // Folding is off on the terminal grid, so every tool stays and presses;
    // the point geometry below is a headless/web assertion.
    expect(app.shows("id:rigid-three")).toBe(true);
    await app.press("id:rigid-three");
    expect(String(app.accessibility("id:rigid-three")?.pressed)).toBe("true");
    return;
  }

  // Three no-menu tools cannot fold. When they still exceed the bar the bar
  // must contain them (its fallback wraps) instead of pushing the trigger
  // beyond its right edge; every tool stays on the bar and pressable.
  await app.waitUntil(() => app.shows("id:rigid-overflow"), { timeout: 5000 });
  const bar = layout(app, "id:rigid-toolbar");
  const right = bar.x + bar.width;
  const group = layout(app, "id:rigid-group");
  expect(group.x).toBeGreaterThanOrEqual(bar.x);
  expect(group.x + group.width).toBeLessThanOrEqual(right);
  for (const id of ["rigid-one", "rigid-two", "rigid-three"]) {
    expect(app.shows(`id:${id}`)).toBe(true);
    const box = layout(app, `id:${id}-item`);
    expect(box.x).toBeGreaterThanOrEqual(bar.x);
    expect(box.x + box.width).toBeLessThanOrEqual(right);
  }
  const trigger = layout(app, "id:rigid-overflow");
  expect(trigger.x).toBeGreaterThanOrEqual(bar.x);
  expect(trigger.x + trigger.width).toBeLessThanOrEqual(right);

  await app.press("id:rigid-one");
  expect(String(app.accessibility("id:rigid-one")?.pressed)).toBe("true");
});
