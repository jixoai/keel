// Issue #186: the search panel (global command palette) is a one-line surface.
//
// The live service derives a session title from its first user message and
// cuts it at 60 runes (`internal/sessiontitle.Limit`). The fixture's
// `longTitles` launch seeds four sessions at exactly that shape, so these
// tests read the same row a real deployment shows instead of short fixture
// names. Geometry is the assertion: a row is 32px on a pointer layout and the
// 44px touch floor on a phone, it is not clipped by its scroll view, and it
// stays inside the palette card. The empty state and Escape's two stages are
// behavior; the kit's browser evidence owns the pixels.
import { expect, open, test } from "nsh/test";

const openAt = (width: number) =>
  open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width,
    height: 900,
    host: { params: { fixture: true, longTitles: true } },
  });

const openPalette = async (width: number) => {
  const app = await openAt(width);
  await app.waitFor("id:native-shell-fill");
  await app.keyboard.press("mod+k");
  await app.waitFor("id:command-palette");
  return app;
};

test("TUI: 命令面板——面板落在视口内，长标题行存在且不裁切", async () => {
  for (const width of [1440, 390]) {
    const app = await openPalette(width);
    const card = app.layout("id:command-palette-card");
    // The terminal host draws the command's rows as terminal cells (its own
    // row height), so the pixel heights (32/44) are the browser evidence's
    // gates. Here the panel must fit the viewport and the long-title row must
    // be on screen and unclipped at both widths.
    const row = app.layout("id:command-row-session:demo-long-4");
    expect(card).not.toBeNull();
    expect(row).not.toBeNull();
    expect(row?.clipped).toBe(false);
    expect((card?.x ?? -1) >= 0).toBe(true);
    expect((card?.x ?? 0) + (card?.width ?? 0) <= width + 1).toBe(true);
    expect((row?.x ?? 0) >= (card?.x ?? 0)).toBe(true);
    expect((row?.x ?? 0) + (row?.width ?? 0) <= (card?.x ?? 0) + (card?.width ?? 0) + 1).toBe(true);
    expect(app.texts().some((text) => text.includes("角色：设计（产品研发团队）"))).toBe(true);
  }
});

test("TUI: 命令面板——空态与两段 Esc", async () => {
  const app = await openPalette(1440);
  await app.type("id:command-palette", "zzzz");
  await app.waitFor("id:command-palette-empty");
  expect(app.texts()).toContain("没有匹配的命令");

  // First Escape clears the query: the full list returns and the field keeps
  // the focus (the native command's own Escape binding).
  await app.keyboard.press("escape");
  await app.waitFor("id:command-palette-empty", { state: "gone" });
  expect(app.value("id:command-palette")).toBe("");
  expect(app.shows("id:command-row-session:demo-long-4")).toBe(true);

  // The second Escape reports cancel and the palette goes.
  await app.keyboard.press("escape");
  await app.wait(500);
  expect(app.shows("id:command-palette")).toBe(false);
});

test("TUI: 命令面板——输入过滤保留，行仍可点选", async () => {
  const app = await openPalette(1440);
  await app.type("id:command-palette", "发布准备");
  await app.waitFor("id:command-row-session:demo-chat");
  expect(app.texts()).toContain("发布准备周报");
  // A row is still a press target after the one-line change.
  await app.press("id:command-row-session:demo-chat");
  await app.waitFor("text:/本周发布准备已基本就绪/", { timeout: 10_000 });
});
