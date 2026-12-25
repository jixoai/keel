// P1 follow-up (sg-v2.1.0): the LedgerSheet diff ScrollArea keeps the pinned
// ScrollArea root layout (flexDirection row: viewport + 12 pt scroll gutter
// bar). A caller `style={{ flexDirection: "column" }}` would turn the root into
// a column and push the `-bar` track under the viewport (v1.11.1's bar was
// absolutely positioned, so the override was harmless then). This browser case
// opens the real fixture ledger and proves the row geometry, visibility and
// containment of the diff list (the sg Sheet body `${testID}-body` carries the
// title row and the content; its geometry is checked for containment). Wrapped
// `-sheet` visibility is covered by the TUI ledger case.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { openSettings } from "../shell-test-helpers";
import { openSettingsSection } from "../settings-test-helpers";

// `platform` inside the test file is always the headless engine; probe the
// opened app's target facts instead. The TUI grid (`idiom === "terminal"`) has
// no `-bar` gutter layout, so skip there rather than fail vacuously.
async function isTerminalTarget(): Promise<boolean> {
  const probe = await open("../native-target-probe.harness.tsx");
  await probe.waitFor("id:native-target-probe");
  return (JSON.parse(probe.texts().join("\n")) as { idiom?: string }).idiom === "terminal";
}

const app = (width = 1440) =>
  open("../../../App.tsx", {
    width,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });

test("HEADLESS: LedgerSheet diff ScrollArea keeps the row root (viewport + gutter bar beside it) and stays inside the sheet", async () => {
  setLocale("zh-CN");
  if (await isTerminalTarget()) return;
  const view = await app();
  await openSettings(view);
  await view.waitFor("id:settings-page");
  await openSettingsSection(view, "team");
  await view.waitFor("id:settings-chapters");
  await view.press("id:settings-open-identity");
  await view.waitFor("id:identity-index");
  await view.press("id:identity-segment-groups");
  await view.waitFor("label:打开权限组 客服组");
  await view.press("label:打开权限组 客服组");
  await view.waitFor("id:group-matrix");
  await view.press("id:capability-scope-session.delete");
  await view.waitFor("text:选择这个组在这项能力上的范围。");
  await view.press("id:scope-choice-team");
  await view.waitFor("text:1 项未保存");
  await view.press("id:group-save");
  await view.waitFor("text:确认 1 项变更");
  await view.wait(500);

  const diff = view.layout("id:group-ledger-diff");
  const viewport = view.layout("id:group-ledger-diff-viewport");
  const bar = view.layout("id:group-ledger-diff-bar");
  // sg Sheet renders the root testID and a `${testID}-body` content View (no
  // legacy Keel `-panel`); the diff ScrollArea sits inside that body.
  const panel = view.layout("id:group-ledger-sheet-body");
  expect(diff !== null && viewport !== null && bar !== null && panel !== null).toBe(true);
  // The root row puts the gutter bar directly to the right of the viewport,
  // aligned to the same top and height (no column override squashing it below).
  expect(viewport!.y).toBe(diff!.y);
  expect(bar!.y).toBe(diff!.y);
  expect(bar!.height).toBe(viewport!.height);
  expect(bar!.x).toBeGreaterThanOrEqual(viewport!.x + viewport!.width - 1);
  expect(bar!.x + bar!.width).toBeLessThanOrEqual(diff!.x + diff!.width + 1);
  expect(diff!.x).toBeGreaterThanOrEqual(panel!.x);
  expect(diff!.x + diff!.width).toBeLessThanOrEqual(panel!.x + panel!.width + 1);
  expect(diff!.y).toBeGreaterThanOrEqual(panel!.y);
  expect(diff!.y + diff!.height).toBeLessThanOrEqual(panel!.y + panel!.height + 1);
  // The diff rows are visible, unclipped, and include the changed capability.
  expect(view.shows("id:group-ledger-diff")).toBe(true);
  expect(view.shows("id:group-ledger-diff-bar")).toBe(true);
  const texts = view.texts().join("\n");
  expect(texts).toContain("授予账号权限");
  expect(texts).toContain("account.permission.grant");
  expect(texts).toContain("删除会话");
  expect(texts).toContain("session.delete");
  expect(texts).toContain("未授予 → 本团队");
});
