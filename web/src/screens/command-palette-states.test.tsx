import { expect, open, test } from "nsh/test";
import type { AccessibilityNode } from "nsh/test";

/** The TUI exposes the suffix spinner as an accessible progressbar; the whole
 * tree is walked because `shows()` only matches layout-backed views. */
const nodes = (app: { accessibility(): AccessibilityNode | null }): AccessibilityNode[] => {
  const out: AccessibilityNode[] = [];
  const walk = (node: AccessibilityNode | null) => {
    if (!node) return;
    out.push(node);
    for (const child of node.children) walk(child);
  };
  walk(app.accessibility());
  return out;
};
const hasSpinner = (app: { accessibility(): AccessibilityNode | null }, label: string) =>
  nodes(app).some((node) => node.role === "progressbar" && (node.label ?? "") === label);
const listBusy = (app: { accessibility(): AccessibilityNode | null }) =>
  nodes(app).find((node) => node.role === "listbox")?.busy ?? false;

const openPalette = (scenario: string) =>
  open("./command-palette-states.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });

test("TUI: 命令面板 loading——隐藏空态、显示 spinner 与目录读取中的行", async () => {
  const app = await openPalette("loading");
  await app.waitFor("id:command-palette");
  // The catalog read is in flight: the 命令 group's status row says so, the
  // list reports busy, and the palette's suffix spinner sits in the search bar.
  await app.waitFor("text:命令：正在读取…");
  expect(listBusy(app)).toBe(true);
  expect(hasSpinner(app, "正在读取命令目录")).toBe(true);
  // A query that matches nothing while loading: sg hides its no-match row.
  await app.type("id:command-palette", "zzzzzz");
  await app.wait(150);
  expect(app.shows("text:没有匹配的命令")).toBe(false);
});

test("TUI: 命令面板 ready——目录就绪后 spinner 消失", async () => {
  const app = await openPalette("ready");
  await app.waitFor("id:command-palette");
  await app.waitFor("text:/\/compact/");
  expect(hasSpinner(app, "正在读取命令目录")).toBe(false);
  expect(listBusy(app)).toBe(false);
  await app.type("id:command-palette", "zzzzzz");
  await app.waitFor("text:没有匹配的命令");
});
