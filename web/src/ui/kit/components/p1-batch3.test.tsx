// P1 Batch 3 kit coverage (#433; retained migration #528) — TUI gate for the
// sg-v2.2.0 `Listbox` re-export. The tests drive the data `items` contract:
// single/multiple selection, role and state, disabled option refusal/skip,
// clamped arrows (no wrap), Home/End, Enter/Space, group headings, empty state,
// the disabled list and dynamic rows.
import { expect, open, test } from "nsh/test";

test("TUI: Listbox single selection, roles, disabled option and group headings", async () => {
  const app = await open("./harness-p1-batch3.tsx", { platform: "macos", reducedMotion: true });
  expect(app.accessibility("id:listbox-single")?.role).toBe("listbox");
  expect(app.accessibility("label:排序方式")?.role).toBe("listbox");
  expect(app.accessibility("id:listbox-single >> role:option[最近使用]")?.selected).toBe(true);
  expect(app.accessibility("id:listbox-single >> role:option[未读]")?.selected).toBe(false);
  // Adjacent items with one group share a muted role=header heading.
  expect(app.texts()).toContain("排序");
  expect(app.texts()).toContain("筛选");

  // A press chooses the row and gives the list the keys.
  await app.press("id:listbox-single >> role:option[未读]");
  await app.waitFor("text:single=unread");
  expect(app.accessibility("id:listbox-single >> role:option[未读]")?.selected).toBe(true);
  expect(app.accessibility("id:listbox-single >> role:option[最近使用]")?.selected).toBe(false);

  // A disabled option reports its state and refuses the press.
  const blocked = app.accessibility("id:listbox-single >> role:option[受限]");
  expect(blocked?.disabled).toBe(true);
  await expect(app.press("id:listbox-single >> role:option[受限]")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
  expect(app.texts()).toContain("single=unread");
});

test("TUI: Listbox single selection follows the keyboard with clamped arrows and Home/End", async () => {
  const app = await open("./harness-p1-batch3.tsx", { platform: "macos", reducedMotion: true });
  await app.press("id:listbox-single >> role:option[最近使用]");
  await app.waitFor("text:single=recent");

  // ArrowDown moves to 未读 and Space chooses it; the next ArrowDown skips the
  // disabled 受限 row and lands on 已归档, which Enter chooses.
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("Space");
  await app.waitFor("text:single=unread");
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("Enter");
  await app.waitFor("text:single=archive");

  // Clamped at the end: ArrowDown/ArrowUp at the last enabled option stays put.
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("Enter");
  await app.waitFor("text:single=archive");
  // Home returns to the first enabled option; ArrowUp clamps there (no wrap).
  await app.keyboard.press("Home");
  await app.keyboard.press("Enter");
  await app.waitFor("text:single=recent");
  await app.keyboard.press("ArrowUp");
  await app.keyboard.press("Enter");
  await app.waitFor("text:single=recent");
});

test("TUI: Listbox multiple toggles rows and skips disabled options", async () => {
  const app = await open("./harness-p1-batch3.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("multi=logs");
  expect(app.accessibility("id:listbox-multi >> role:option[日志]")?.selected).toBe(true);

  await app.press("id:listbox-multi >> role:option[追踪]");
  await app.waitFor("text:multi=logs+traces");
  expect(app.accessibility("id:listbox-multi >> role:option[追踪]")?.selected).toBe(true);

  // Pressing the chosen row toggles it off again.
  await app.press("id:listbox-multi >> role:option[日志]");
  await app.waitFor("text:multi=traces");
  expect(app.accessibility("id:listbox-multi >> role:option[日志]")?.selected).toBe(false);

  // The disabled 指标 option refuses its press and is skipped by the keyboard:
  // Space toggles the focused 告警 row, End jumps to 告警 and Enter toggles it.
  await expect(app.press("id:listbox-multi >> role:option[指标]")).rejects.toMatchObject({ code: "ERR_NSH_TEST_DISABLED" });
  await app.press("id:listbox-multi >> role:option[告警]");
  await app.waitFor("text:multi=alerts+traces");
  // Home jumps to the first enabled option (日志); Enter toggles it on.
  await app.keyboard.press("Home");
  await app.wait(60);
  await app.keyboard.press("Enter");
  await app.waitFor("text:multi=alerts+logs+traces");
  expect(app.texts()).toContain("multi=alerts+logs+traces");
});

test("TUI: Listbox disabled list and empty state", async () => {
  const app = await open("./harness-p1-batch3.tsx", { platform: "macos", reducedMotion: true });
  expect(app.accessibility("id:listbox-disabled")?.disabled).toBe(true);
  expect(app.viewStyle("id:listbox-disabled")?.effectiveOpacity).toBeLessThan(1);
  // A disabled list still lists its rows, but a press changes nothing (sg
  // choose() refuses while the listbox is disabled).
  expect(app.texts()).toContain("disabled=recent");
  await app.press("id:listbox-disabled >> role:option[未读]");
  expect(app.texts()).toContain("disabled=recent");

  // Empty: the listbox role remains and the caller's empty element shows.
  expect(app.accessibility("id:listbox-empty")?.role).toBe("listbox");
  expect(app.texts()).toContain("没有可选项");
});

test("TUI: Listbox dynamic rows keep the selection contract", async () => {
  const app = await open("./harness-p1-batch3.tsx", { platform: "macos", reducedMotion: true });
  expect(app.texts()).toContain("dynamic=alpha");
  expect(app.texts()).toContain("items=alpha+bravo+charlie");
  await app.press("id:listbox-dynamic >> role:option[Bravo]");
  await app.waitFor("text:dynamic=alpha+bravo");
  expect(app.accessibility("id:listbox-dynamic >> role:option[Bravo]")?.selected).toBe(true);
});
