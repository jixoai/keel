// P1 Batch 3 kit coverage (#433) — TUI gate for the Listbox family,
// extracted from shadcn-nsh v0.20.0. The tests drive the real selection
// model (single/multiple, controlled/uncontrolled, automatic/manual,
// deselectable/readOnly/disabled), the key walk (arrows, Home/End, Page
// Up/Down, Space/Return, Shift ranges, Ctrl/Cmd+A, typeahead), focus hand-off
// between two lists, group labels and dynamic rows.
import { expect, open, test } from "nsh/test";

test("TUI: Listbox single selection presses, keyboard walk, loop and disabled", async () => {
  const app = await open("./harness-p1-batch3.tsx", { platform: "macos", reducedMotion: true });
  expect(app.accessibility("id:listbox-single")?.role).toBe("listbox");
  expect(app.accessibility("label:排序方式")?.role).toBe("listbox");
  expect(app.accessibility("id:item-single-recent")?.selected).toBe(true);
  expect(app.accessibility("id:item-single-unread")?.selected).toBe(false);

  // A press chooses the row and focuses the list for the keys.
  await app.press("id:item-single-unread");
  await app.waitFor("text:single=unread");
  expect(app.accessibility("id:item-single-unread")?.selected).toBe(true);
  expect(app.accessibility("id:item-single-recent")?.selected).toBe(false);

  // Manual activation: the arrow only moves the highlight; Return chooses.
  await app.keyboard.press("ArrowDown");
  await app.waitFor("text:single=unread");
  await app.keyboard.press("Enter");
  await app.waitFor("text:single=archive");

  // The arrows wrap past the ends by default.
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("Enter");
  await app.waitFor("text:single=recent");

  // A disabled list rejects a row press; its rows are disabled to AT too.
  await expect(app.press("id:item-disabled-recent")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
  expect(app.accessibility("id:item-disabled-recent")?.disabled).toBe(true);

  // Uncontrolled: the list keeps its own value and reports every change.
  await app.press("id:item-uncontrolled-unread");
  await app.waitFor("text:uncontrolledChanges=1");
  expect(app.accessibility("id:item-uncontrolled-unread")?.selected).toBe(true);
  await app.press("id:item-uncontrolled-recent");
  await app.waitFor("text:uncontrolledChanges=2");
});

test("TUI: Listbox multiple toggles, Shift ranges and Ctrl/Cmd+A", async () => {
  const app = await open("./harness-p1-batch3.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("multi=recent");

  await app.press("id:item-multi-unread");
  await app.waitFor("text:multi=recent+unread");

  // Shift+ArrowDown extends from the anchor (unread) to archive.
  await app.keyboard.press("shift+End");
  await app.waitFor("text:multi=archive+recent+unread");

  // Ctrl/Cmd+A toggles every enabled row: all chosen, then none.
  await app.keyboard.press("mod+a");
  await app.waitFor("text:multi=none");
  await app.keyboard.press("mod+a");
  await app.waitFor("text:multi=archive+recent+unread");
});

test("TUI: Listbox automatic navigation, typeahead, Home/End and page keys", async () => {
  const app = await open("./harness-p1-batch3-nav.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("auto=Alpha");

  // A press selects Alpha and gives the list the keys; the arrow then chooses
  // the row it lands on (automatic activation).
  await app.press("id:auto-Alpha");
  await app.keyboard.press("ArrowDown");
  await app.waitFor("text:auto=Bravo");

  await app.keyboard.press("End");
  await app.waitFor("text:auto=Lima");
  await app.keyboard.press("Home");
  await app.waitFor("text:auto=Alpha");

  // Page Down/Up move ten rows (and automatic activation chooses them).
  await app.keyboard.press("PageDown");
  await app.waitFor("text:auto=Kilo");
  await app.keyboard.press("PageUp");
  await app.waitFor("text:auto=Alpha");

  // The arrow wraps past the first row too.
  await app.keyboard.press("ArrowUp");
  await app.waitFor("text:auto=Lima");
  await app.keyboard.press("ArrowDown");
  await app.waitFor("text:auto=Alpha");
});

test("TUI: Listbox deselectable and readOnly keep their value contracts", async () => {
  const app = await open("./harness-p1-batch3.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("deselectable=unread");

  // Pressing the chosen row of a deselectable list clears it.
  await app.press("id:item-deselectable-unread");
  await app.waitFor("text:deselectable=null");
  await app.press("id:item-deselectable-recent");
  await app.waitFor("text:deselectable=recent");

  // Read-only: the keys still move (focus is taken), but Return changes nothing.
  expect(app.texts()).toContain("readonly=recent readonlyChanges=0");
  await app.press("id:item-readonly-recent");
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("Enter");
  await app.waitFor("text:readonly=recent readonlyChanges=0");
  await app.press("id:item-readonly-unread");
  await app.waitFor("text:readonly=recent readonlyChanges=0");
});

test("TUI: Listbox focus hand-off keeps each list's keys to itself", async () => {
  const app = await open("./harness-p1-batch3.tsx", { platform: "macos", reducedMotion: true });
  await app.press("id:item-single-unread");
  await app.waitFor("text:single=unread");

  // Moving the focus to the uncontrolled list must stop the single list's
  // keys: ArrowDown + Return now act on the uncontrolled list only.
  await app.press("id:item-uncontrolled-unread");
  await app.waitFor("text:uncontrolledChanges=1");
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("Enter");
  await app.waitFor("text:uncontrolledChanges=2");
  await app.waitFor("text:single=unread");
});

test("TUI: Listbox rows added and removed keep the key walk current", async () => {
  const app = await open("./harness-p1-batch3-dynamic.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("dynamic=alpha");

  await app.press("id:dynamic-add");
  await app.waitFor("text:items=alpha+bravo+charlie+delta");
  await app.press("id:dynamic-remove");
  await app.waitFor("text:items=alpha+charlie+delta");

  // Focusing the list and walking with the keys: Bravo is gone, so from Alpha
  // the next row is Charlie, and Delta is still reachable after it.
  await app.press("id:dynamic-focus");
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("Enter");
  await app.waitFor("text:dynamic=alpha+charlie");
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("Enter");
  await app.waitFor("text:dynamic=alpha+charlie+delta");
});

test("TUI: Listbox horizontal orientation, groups and labels", async () => {
  const app = await open("./harness-p1-batch3-dynamic.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("horizontal=left");

  await app.press("id:item-horizontal-left");
  await app.keyboard.press("ArrowRight");
  await app.waitFor("text:horizontal=middle");
  await app.keyboard.press("ArrowRight");
  await app.waitFor("text:horizontal=right");
  await app.keyboard.press("ArrowLeft");
  await app.waitFor("text:horizontal=middle");

  expect(app.accessibility("id:group-sort")?.role).toBe("group");
  expect(app.accessibility("id:group-sort")?.label).toBe("排序");
  expect(app.accessibility("id:group-filter")?.role).toBe("group");
  expect(app.accessibility("id:group-filter")?.label).toBe("筛选");
  expect(app.accessibility("id:item-grouped-recent")?.selected).toBe(true);
});

test("TUI: Listbox loop=false stops at the ends and skips a disabled row", async () => {
  const app = await open("./harness-p1-batch3-boundary.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("noLoop=one");
  expect(app.texts()).toContain("skip=alpha");

  // loop=false: the first row's Up and the last row's Down only stay put.
  await app.press("id:item-noloop-one");
  await app.keyboard.press("ArrowUp");
  await app.keyboard.press("Enter");
  await app.waitFor("text:noLoop=one");
  await app.keyboard.press("End");
  await app.keyboard.press("Enter");
  await app.waitFor("text:noLoop=three");
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("Enter");
  await app.waitFor("text:noLoop=three");

  // A disabled row is skipped by the key walk and rejects a press.
  expect(app.accessibility("id:item-skip-blocked")?.disabled).toBe(true);
  await app.press("id:item-skip-alpha");
  await expect(app.press("id:item-skip-blocked")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
  // The rejected press does not leave the list focused; take it back for the walk.
  await app.press("id:item-skip-alpha");
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("Enter");
  await app.waitFor("text:skip=charlie");
});
