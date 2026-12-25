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
    // sg owns the palette face; the Command root's testID is the panel box
    // (the old `-card` part is gone with the Keel frame).
    const card = app.layout("id:command-palette");
    // The terminal host draws the command's rows as terminal cells (its own
    // row height), so the pixel heights (32/44) are the browser evidence's
    // gates. Here the panel must fit the viewport and the long-title row must
    // be on screen and unclipped at both widths.
    // sg Command rows carry their label as the accessible name/text, not a
    // per-row testID (B0 selector contract: migrate to text/role).
    const row = app.layout("text:角色：设计（产品研发团队）。任务：为「鹈鹕骑自行车」单一 HTML 页面出发布视觉与造型规格。硬约束：不得引入外部依赖。");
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
  await app.waitFor("text:没有匹配的命令");

  // First Escape clears the query: the full list returns and the field keeps
  // the focus (the native command's own Escape binding).
  await app.keyboard.press("escape");
  await app.waitFor("text:没有匹配的命令", { state: "gone" });
  expect(app.value("id:command-palette")).toBe("");
  expect(app.shows("text:角色：设计（产品研发团队）。任务：为「鹈鹕骑自行车」单一 HTML 页面出发布视觉与造型规格。硬约束：不得引入外部依赖。")).toBe(true);

  // Second stage: with the query already empty, Escape is reported through
  // pinned sg-v2.1.0 `Command.onCancel` (shipped in v1.11.1), which closes the palette.
  await app.keyboard.press("escape");
  await app.waitFor("id:command-palette", { state: "gone", timeout: 10_000 });
  expect(app.shows("id:command-palette")).toBe(false);
});

test("TUI: 命令面板——输入过滤保留，行仍可点选", async () => {
  const app = await openPalette(1440);
  await app.type("id:command-palette", "发布准备");
  await app.waitFor("text:发布准备周报");
  // A row is still a press target after the one-line change.
  await app.press("text:发布准备周报");
  await app.waitFor("text:/本周发布准备已基本就绪/", { timeout: 10_000 });
});
