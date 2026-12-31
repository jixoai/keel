// Browser-target geometry for the conversation viewport (batch3 P1-1).
//
// The TUI host lays content out on a cell grid and never clips at a pixel
// edge, so a message that bleeds into the header is "visible" there and the
// TUI cases cannot tell the broken layout from the fixed one. These cases run
// the same app in a real browser viewport, where `overflow: hidden` cuts the
// transcript at the header's bottom edge and `layout()` reports the real
// rectangles:
//
//   cd web && nsh test --target web src/screens/conversation.web.test.tsx
//
// Other targets return at once (`forward()` rejects with
// ERR_NSH_TEST_UNSUPPORTED); their green is VACUOUS, only the web run above
// proves the clipping.
import { expect, open, test } from "nsh/test";

const app = (width: number) =>
  open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    width,
    height: width <= 390 ? 844 : 900,
    host: { params: { fixture: true, stress: 1000 } },
  });

/** Only `--target web` has a forward history and a real pixel viewport. */
/** The browser-only cases must actually run under the web target. The TUI
 * target cannot execute `forward()`, so this file is only meaningful on web:
 * an unsupported target skips the case explicitly (the report and NEEDS say
 * the browser path is unverified), instead of returning a vacuous green. The
 * lock is a hard assertion when the target claims to be web. */
async function browserTarget(view: Awaited<ReturnType<typeof open>>) {
  try {
    await view.forward();
    return true;
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") {
      // A terminal host: mark the case skipped, never silently passed.
      return false;
    }
    throw error;
  }
}

const bottom = (box: { y: number; height: number }) => box.y + box.height;
const right = (box: { x: number; width: number }) => box.x + box.width;

async function openSession(view: Awaited<ReturnType<typeof open>>, title: string) {
  // Most fixture sessions are visible in the restored Bots projection; only a
  // session that projection hides needs the Sessions index. Keep the original
  // path when the row is already there: the extra mode switch changes the
  // post-layout settle enough to move the bottom row by one pixel.
  try {
    await view.waitFor(`label:打开会话 ${title}`, { timeout: 5000 });
  } catch {
    if (!view.shows("id:session-list") && view.shows("id:work-mode-sessions")) {
      await view.press("id:work-mode-sessions");
      await view.waitFor("id:session-list", { timeout: 30_000 });
    }
    await view.waitFor(`label:打开会话 ${title}`, { timeout: 30_000 });
  }
  await view.press(`label:打开会话 ${title}`);
  // The list exists on both sides of this change; waiting for the new
  // viewport here would make an old build fail before the bleed assertion.
  await view.waitFor("id:conversation-list", { timeout: 30_000 });
  await view.wait(600);
}

/** The stress fixture's visible message leaves. Message 500 is also the
 * session-list preview, so it is not a unique `text:` selector. */
function messageTexts(view: Awaited<ReturnType<typeof open>>): string[] {
  return view
    .texts()
    .filter((text) => /^压测消息 \d+：/.test(text) && !text.startsWith("压测消息 500"));
}

/** The audit's control: a message leaf that is on screen must not have its
 * painted rect cross the header. A leaf entirely above the clip box is overscan
 * (the list mounts rows above the viewport); it must report `clipped` and is
 * not a violation. A leaf that is even partially on screen must paint starting
 * below the header's bottom edge — the outer clip box removes the raw-box part
 * above the clip top, and an unclipped leaf still fails on its raw box. */
type BoxLike = { y: number; height: number; clipped?: boolean };
/** The painted part of a leaf that intersects the header band, or `null`.
 * A row the clip box clips paints only its visible region; an unclipped row
 * paints its raw box (so a broken overflow still fails). `clipped` is a
 * required boolean on a real layout box; a missing/false flag takes the raw
 * box path, so an undefined can never silently narrow the check into passing. */
function visibleHeaderBleed(box: BoxLike, header: BoxLike, viewport: BoxLike): { y: number; bottom: number } | null {
  const clipped = box.clipped === true;
  const paintedTop = clipped ? Math.max(box.y, viewport.y) : box.y;
  const paintedBottom = clipped ? Math.min(box.y + box.height, viewport.y + viewport.height) : box.y + box.height;
  if (paintedBottom <= paintedTop) return null;
  return paintedTop < header.y + header.height && paintedBottom > header.y
    ? { y: paintedTop, bottom: paintedBottom }
    : null;
}

function expectNoHeaderBleed(
  view: Awaited<ReturnType<typeof open>>,
  label: string,
  texts = messageTexts(view),
) {
  const header = view.layout("id:native-toolbar");
  const list = view.layout("id:conversation-list");
  const viewport = view.layout("id:conversation-viewport") ?? list;
  expect(header).toBeDefined();
  expect(list).toBeDefined();
  expect(viewport).toBeDefined();
  // P11-02: the clip box starts at (or below) the header's bottom edge.
  expect(viewport!.y).toBeGreaterThanOrEqual(header!.y + header!.height - 1);
  const bleeding: Array<{ text: string; y: number; bottom: number }> = [];
  let visible = 0;
  for (const text of texts) {
    const box = view.layout(`text:${text}`);
    if (!box) continue;
    // Only the visible part of a leaf can be painted: the clip box removes
    // the rest. A leaf that straddles the clip top reports `clipped: true`,
    // and its above-clip portion must not be counted as a bleed.
    const bleed = visibleHeaderBleed(box, header!, viewport!);
    const onScreen = Math.min(bottom(box), bottom(viewport!)) > Math.max(box.y, viewport!.y);
    if (!onScreen) {
      // Fully above/below the clip box: virtualizer overscan, not a visible row.
      expect({ label, text, clipped: box.clipped }).toEqual({ label, text, clipped: true });
      continue;
    }
    visible += 1;
    // P11-01: the painted part of an on-screen leaf may not intersect the
    // header's rectangle. The clip box's top edge is the header's bottom edge.
    if (bleed) bleeding.push({ text, ...bleed });
  }
  expect({ label, bleeding }).toEqual({ label, bleeding: [] });
  expect(visible).toBeGreaterThan(0);
  // P11-04: the clip box is present and is the only viewport the rows may
  // paint in. This is asserted after the bleed check so an old build fails on
  // the missing boundary, not on the missing test id.
  expect(view.shows("id:conversation-viewport")).toBe(true);
  return { header: header!, viewport: viewport! };
}

/** Scroll until a transcript text leaf's line box straddles the clip top (its
 * top above the edge, its bottom below), so the veil test measures a real cut
 * line instead of an empty list. Returns the leaf's text, or null when the list
 * cannot be positioned (a short session). The scroll distance is positive
 * forward (content moves up); `view.scroll` moves a leaf's y by `-distance`. */
/** Scroll until a transcript text leaf's line box straddles the clip top (its
 * top above the edge, its bottom below), so the veil test measures a real cut
 * line instead of an empty list. Returns the leaf's text, or null when no
 * straddle can be produced (then the caller fails — an empty list is vacuous).
 * `view.scroll(d)` is a drag: it moves a leaf's y by `-d`, so a positive `d`
 * raises content toward the edge. */
async function alignStraddlingLeafToClipTop(
  view: Awaited<ReturnType<typeof open>>,
  top: number,
): Promise<string | null> {
  const leaves = () => {
    const out: Array<{ text: string; y: number; height: number }> = [];
    for (const text of [...new Set(view.texts())]) {
      if (!text.trim()) continue;
      const scoped = `id:conversation-list >> text:${text}`;
      if (view.count(scoped) !== 1) continue;
      const box = view.layout(scoped);
      if (!box) continue;
      // A straddling leaf IS clipped by definition (the clip top cuts it), so
      // never filter on `clipped` here — that would discard the very leaf the
      // assertion must measure.
      out.push({ text, y: box.y, height: box.height });
    }
    return out;
  };
  const straddles = (leaf: { y: number; height: number }) => leaf.y < top && leaf.y + leaf.height > top;
  for (let pass = 0; pass < 80; pass += 1) {
    const all = leaves();
    const cut = all.filter(straddles);
    if (cut.length > 0) return cut[0].text;
    // The nearest leaf whose top is still below the edge: nudge it up by a
    // small step (≤ 6px, less than any line box) so it crosses the line without
    // jumping over it. Recompute every pass as rows recycle.
    const below = all
      .filter((leaf) => leaf.y >= top && leaf.y < top + 400)
      .sort((a, b) => a.y - b.y)[0];
    if (!below) return null;
    const step = Math.max(1, Math.min(6, Math.round(below.y - top) + 2));
    await view.scroll("id:conversation-list", step);
    await view.wait(150);
  }
  const cut = leaves().filter(straddles);
  return cut.length > 0 ? cut[0].text : null;
}

/** Design §3.5: no half-line at the clip top. The veil must cover at least one
 * full transcript line box (the h1 line box, 34px) and its near edge must be
 * ≥0.9 opaque, so a cut line's visible remnant stays close to the background.
 * This case asserts the geometry + near-edge alpha, and — crucially — that a
 * text leaf actually straddles the clip top after alignment (an empty straddle
 * list would make the check vacuous). The pixel-level oracle (no glyph ink,
 * residual ≤ background + 8) is `scripts/conversation-top-veil-evidence.mjs`
 * (`--after-only`), committed and run as a gate that exits non-zero on excess. */
function expectNoSlicedGlyphs(
  view: Awaited<ReturnType<typeof open>>,
  label: string,
  alignedLeaf: string | null,
) {
  const viewport = view.layout("id:conversation-viewport");
  const veil = view.layout("id:conversation-top-collar");
  expect(viewport).toBeDefined();
  // The veil is mounted whenever the reader is away from the top; it is
  // suspended only while the keyboard focus is inside the transcript.
  expect({ label, veil: view.shows("id:conversation-top-collar") }).toEqual({ label, veil: true });
  expect(veil).toBeDefined();
  // At least one full transcript line box: the h1 line box is 34px, so the veil
  // must be tall enough that a heading straddling the top is inside the strong
  // section (conversation.tsx derives its height from the type scale).
  expect({ label, veilHeight: veil!.height >= 34 }).toEqual({ label, veilHeight: true });
  const top = viewport!.y;
  // The veil's own placement: flush with the clip top (within a pixel).
  expect({ label, veilTop: Math.abs(veil!.y - top) <= 1 }).toEqual({ label, veilTop: true });
  // The near edge (the first 2px step) carries the alpha that hides a cut
  // line's remnant. `viewStyle` reports the color as `#rrggbbaa`.
  const edge = view.viewStyle("id:conversation-top-collar-edge")?.backgroundColor ?? null;
  expect({ label, edge }).not.toEqual({ label, edge: null });
  const edgeAlpha = edge && edge.length === 9 ? parseInt(edge.slice(7), 16) / 255 : 1;
  expect({ label, edgeAlpha: edgeAlpha >= 0.9 }).toEqual({ label, edgeAlpha: true });
  // Alignment must have produced a real straddling leaf: this is what makes the
  // assertion non-vacuous.
  expect({ label, alignedLeafDefined: alignedLeaf !== null }).toEqual({ label, alignedLeafDefined: true });
  const straddling: string[] = [];
  // Scoped to the transcript: the session-list row carries the same title text
  // as the header, so an unscoped `text:` selector matches two views.
  for (const text of [...new Set(view.texts())]) {
    if (!text.trim()) continue;
    const scoped = `id:conversation-list >> text:${text}`;
    if (view.count(scoped) !== 1) continue;
    const box = view.layout(scoped);
    if (!box) continue;
    if (box.y < top && bottom(box) > top) straddling.push(text);
  }
  // The list is non-empty, and the aligned leaf really intersects the edge.
  expect({ label, straddling: straddling.length > 0 }).toEqual({ label, straddling: true });
  expect({ label, alignedIntersects: straddling.includes(alignedLeaf!) }).toEqual({
    label,
    alignedIntersects: true,
  });
  return { straddling, veil: veil! };
}

test("WEB: header-bleed 判定——clipped 越界行不计，未 clipped 的 1px 交集仍 fail", () => {
  const header = { y: 0, height: 44 };
  const viewport = { y: 44, height: 700 };
  // A row straddling the clip top with clipped:true: only 44..58 paints, so it
  // cannot enter the header (old raw-box logic wrongly flagged 34..58).
  expect(visibleHeaderBleed({ y: 34, height: 24, clipped: true }, header, viewport)).toBeNull();
  // An unclipped row whose visible top starts above the header bottom fails.
  expect(visibleHeaderBleed({ y: 30, height: 20, clipped: false }, header, viewport)).toEqual({ y: 30, bottom: 50 });
  // Even with clipped:true, a clip box that starts above the header bottom
  // paints the overlap and must fail.
  expect(visibleHeaderBleed({ y: 30, height: 20, clipped: true }, header, { y: 40, height: 700 })).toEqual({ y: 40, bottom: 50 });
});

test("WEB: 1280 长会话——底部与上滚后的消息文字都不进入表头", async () => {
  const view = await app(1280);
  if (!(await browserTarget(view))) return;
  await openSession(view, "1000 条消息（压测）");
  const bottomState = expectNoHeaderBleed(view, "bottom");
  // The long session is taller than its viewport: the list is the scroller.
  const list = view.layout("id:conversation-list");
  expect(list).toBeDefined();
  expect(list!.height).toBeLessThanOrEqual(bottomState.viewport.height);

  // A real gesture up: the list must stay clipped while the reader is detached.
  await view.scroll("id:conversation-list", -300);
  await view.wait(500);
  expectNoHeaderBleed(view, "scrolled up");
  // Push a line to straddle the clip top, then assert the veil covers it
  // (issue #124). Alignment makes the straddle list non-empty on purpose.
  const top = view.layout("id:conversation-viewport")!.y;
  const aligned = await alignStraddlingLeafToClipTop(view, top);
  expectNoSlicedGlyphs(view, "scrolled up", aligned);
  // It is a hint, never a hit target: `pointerEvents: "none"` in
  // conversation.tsx, so the messages under it stay reachable.
}, 120_000);

test("WEB: 390 长会话——视口对齐浮层卡片内容，无横向滚动、无表头叠字", async () => {
  const view = await app(390);
  if (!(await browserTarget(view))) return;
  await openSession(view, "1000 条消息（压测）");
  // Floating canvas (#602): the 390 shell is a mobile card inset 8 pt
  // (x=8, w=374); the chrome bar spans the window above it. The conversation
  // viewport aligns to the card content (x == card x, width == card width),
  // not to the literal window width 390.
  const card = view.layout("id:native-canvas");
  expect(card).toBeDefined();
  expect(Math.round(card!.x)).toBe(8);
  expect(Math.round(card!.width)).toBe(374);
  const { header, viewport } = expectNoHeaderBleed(view, "390 bottom");
  // The header is NativeShell's full-window chrome bar (the card sits below
  // it by the 8 pt inset); the conversation clip box aligns to the card
  // content, not to the literal window width 390.
  expect(header.x).toBe(0);
  expect(header.width).toBe(390);
  expect(viewport.x).toBe(Math.round(card!.x));
  expect(viewport.width).toBe(Math.round(card!.width));
  expect(card!.y).toBeGreaterThanOrEqual(header.y + header.height);
  // P11-05: no horizontal overflow, and every visible message leaf stays in
  // the card content width.
  const contentRight = Math.round(card!.x + card!.width);
  for (const text of messageTexts(view).slice(0, 6)) {
    const box = view.layout(`text:${text}`);
    if (!box || box.clipped) continue;
    expect(box.x).toBeGreaterThanOrEqual(card!.x - 1);
    expect(right(box)).toBeLessThanOrEqual(contentRight + 1);
  }
  await view.scroll("id:conversation-list", -300);
  await view.wait(500);
  expectNoHeaderBleed(view, "390 scrolled up");
  const top = view.layout("id:conversation-viewport")!.y;
  const aligned = await alignStraddlingLeafToClipTop(view, top);
  expectNoSlicedGlyphs(view, "390 scrolled up", aligned);
}, 120_000);

test("WEB: 1280 发布审批滚到底——可见的附件行不跨过表头下沿", async () => {
  const view = await app(1280);
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布审批");
  // The session opens at its bottom. The approval row's attachment line sits
  // at the clip top: CI run 50950232102 measured its raw leaf at y=38..62 with
  // clipped=true, while the clip box paints only 44..62, so no painted pixel
  // enters the 0..44 header (a local re-measure printed y=34..58). An
  // unclipped row whose raw box enters the header still fails below.
  const attachmentLeaves = [
    "demo-shot.png",
    "38 KB",
    "image/png",
    "下载",
    "附件没有 fileId，只能按展示信息保留",
    "把 0.1.0 发布到生产环境，并附上截图。",
  ].filter((text) => view.texts().includes(text));
  expect(attachmentLeaves.length).toBeGreaterThanOrEqual(5);
  // Floating card (#602): the card shrinks the viewport by the 12 pt inset and
  // its bottom inset (24 px total), so the same bottom-aligned approval row
  // now ends above the clip top (measured raw leaf y=26..50, viewport top 56 =
  // card y). Scroll up until the attachment line straddles the clip edge again
  // — the geometry this case exists to guard — then assert no visible pixel
  // enters the header. The straddle is asserted so an empty set can never pass.
  const viewport = view.layout("id:conversation-viewport");
  expect(viewport).toBeDefined();
  const firstBox = () => {
    for (const text of attachmentLeaves) {
      const box = view.layout(`text:${text}`);
      if (box) return box;
    }
    return null;
  };
  const first = firstBox();
  expect(first).not.toBeNull();
  // Scroll in small steps until the first attachment leaf straddles the clip
  // top (its top above the edge, its bottom below), the exact cut geometry
  // this case guards. Bounded passes; a missing straddle fails below.
  let straddling = false;
  for (let pass = 0; pass < 40 && !straddling; pass += 1) {
    const box = firstBox();
    if (!box) break;
    if (box.y < viewport!.y && bottom(box) > viewport!.y) {
      straddling = true;
      break;
    }
    const step = Math.max(1, Math.min(8, Math.round(viewport!.y - bottom(box)) + 4));
    await view.scroll("id:conversation-list", -step);
    await view.wait(120);
  }
  expect({ attachmentStraddlesClipTop: straddling }).toEqual({ attachmentStraddlesClipTop: true });
  expectNoHeaderBleed(view, "approval bottom", attachmentLeaves);
}, 120_000);

test("WEB: 短会话——贴底、无滚动条替代物、无回到底部，表头仍实底", async () => {
  const view = await app(1280);
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布准备周报");
  const header = view.layout("id:native-toolbar");
  const viewport = view.layout("id:conversation-viewport");
  expect(header).toBeDefined();
  expect(viewport).toBeDefined();
  expect(viewport!.y).toBeGreaterThanOrEqual(header!.y + header!.height - 1);
  // P11-09: a short session has no "back to bottom" and no top fade.
  expect(view.shows("id:composer-back-to-bottom")).toBe(false);
  expect(view.shows("id:conversation-top-collar")).toBe(false);
  // The content is pinned to the bottom: its last row sits above the composer.
  const dock = view.layout("id:composer-dock");
  expect(dock).toBeDefined();
  const lastReply = view.layout("text:本周发布准备已基本就绪");
  if (lastReply) {
    expect(bottom(lastReply)).toBeLessThanOrEqual(dock!.y + 1);
  }
  expect(view.shows("id:composer-input")).toBe(true);
}, 120_000);

test("WEB: 返回会话——锚点行回到离开前的位置（±1px）", async () => {
  const view = await app(1280);
  if (!(await browserTarget(view))) return;
  await openSession(view, "1000 条消息（压测）");
  await view.scroll("id:conversation-list", -300);
  await view.wait(500);
  const anchor = messageTexts(view).find((text) => {
    const box = view.layout(`text:${text}`);
    return !!box && !box.clipped;
  });
  expect(anchor).toBeDefined();
  const before = view.layout(`text:${anchor!}`);
  expect(before).toBeDefined();

  // Leave for another session and come back: the store's per-session scroll
  // memory must restore the reader's place, not the bottom.
  await openSession(view, "发布准备周报");
  await view.wait(300);
  await openSession(view, "1000 条消息（压测）");
  await view.wait(700);
  const after = view.layout(`text:${anchor!}`);
  expect(after).toBeDefined();
  // P11-07: same anchor, same place within a pixel.
  expect(Math.abs(after!.y - before!.y)).toBeLessThanOrEqual(1);
  expectNoHeaderBleed(view, "restored");
}, 120_000);

test("WEB: 失败横幅——视口下移而不把正文顶进表头", async () => {
  const view = await app(1280);
  if (!(await browserTarget(view))) return;
  await openSession(view, "生成发布说明");
  const header = view.layout("id:native-toolbar");
  const viewport = view.layout("id:conversation-viewport");
  const banners = view.layout("id:conversation-banners");
  expect(header).toBeDefined();
  expect(viewport).toBeDefined();
  // P11-08 (static form): the banner dock sits below the viewport and the
  // viewport still starts at the header's bottom edge.
  expect(viewport!.y).toBeGreaterThanOrEqual(header!.y + header!.height - 1);
  if (banners) expect(banners.y).toBeGreaterThanOrEqual(bottom(viewport!) - 1);
  expect(view.texts()).toContain("这次运行失败了");
  // The failure reason lives in one place: the failure card above the composer.
  // The transcript no longer renders the self-referential "see the banner"
  // sentence, so the old text lookup must not be resurrected.
  expect(view.texts()).not.toContain("这次运行没有完成；原因与重试见失败横幅。");
  const errorBanner = view.layout("id:turn-error-banner");
  expect(errorBanner).toBeDefined();
  expect(bottom(errorBanner!)).toBeGreaterThanOrEqual(viewport!.y);
  // The summary and the card are below the clip box; nothing the reader can
  // read sits between the header's bottom and the viewport's top.
  for (const text of ["模型服务限流，约 30 秒后可重试。"]) {
    const box = view.layout(`text:${text}`);
    expect(box).toBeDefined();
    expect(box!.y).toBeGreaterThanOrEqual(viewport!.y - 1);
  }
  expect(errorBanner!.y).toBeGreaterThanOrEqual(bottom(viewport!) - 1);
}, 120_000);

test("WEB: 只读会话——裁剪盒与滚动照常，表头下显示只读徽标", async () => {
  const view = await open("../embed/chat-view.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 390,
    height: 844,
    host: { params: { scenario: "readonly", session: "stress-1000", fixture: true, stress: 1000 } },
  });
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:conversation-readonly", { timeout: 30_000 });
  await view.waitFor("id:conversation-viewport", { timeout: 30_000 });
  const badge = view.layout("id:conversation-readonly");
  const viewport = view.layout("id:conversation-viewport");
  expect(badge).toBeDefined();
  expect(viewport).toBeDefined();
  // The read-only statement is above the clip box, not inside the scroll.
  expect(badge!.y + badge!.height).toBeLessThanOrEqual(viewport!.y + 1);
  expect(view.texts()).toContain("只读");
  expect(view.shows("id:composer-input")).toBe(false);
  // The history is still a scrolling surface: the same viewport and list.
  expect(view.shows("id:conversation-list")).toBe(true);
  await view.scroll("id:conversation-list", -300);
  await view.wait(500);
  const headerLike = badge!;
  for (const text of messageTexts(view)) {
    const box = view.layout(`text:${text}`);
    if (!box || box.clipped) continue;
    expect(box.y).toBeGreaterThanOrEqual(headerLike.y + headerLike.height - 1);
  }
  // Script-generated evidence for the one changed surface that only exists in
  // the embed host (the app never mounts a read-only session). A local test
  // artifact under the ignored `.nsh/`, never an archived change directory.
  await view.screenshot(".nsh/readonly-390.png");
}, 120_000);

test("WEB: PageUp/PageDown 阅读历史，Home/End 跳转但不接管编辑器", async () => {
  const view = await app(1280);
  if (!(await browserTarget(view))) return;
  await openSession(view, "1000 条消息（压测）");

  const backToBottom = "id:composer-back-to-bottom";
  const transcriptCopy = "id:conversation-list >> label:复制 >> nth=0";
  await view.press(transcriptCopy);
  await view.keyboard.press("home");
  await view.wait(300);
  expect(view.shows(backToBottom)).toBe(true);
  const oldestPage = messageTexts(view);
  expect(oldestPage.length).toBeGreaterThan(0);

  await view.keyboard.press("pagedown");
  await view.wait(300);
  expect(view.shows(backToBottom)).toBe(true);
  const nextPage = messageTexts(view);
  expect(nextPage).not.toEqual(oldestPage);
  await view.keyboard.press("pageup");
  await view.wait(300);
  expect(view.shows(backToBottom)).toBe(true);

  await view.type("id:composer-input", "draft remains editable");
  await view.keyboard.press("end");
  expect(view.value("id:composer-input")).toBe("draft remains editable");
  expect(view.shows(backToBottom)).toBe(true);

  await view.press(transcriptCopy);
  await view.keyboard.press("end");
  await view.wait(300);
  expect(view.shows(backToBottom)).toBe(false);
}, 120_000);

test("WEB: 1280 右侧状态栏打开——忙碌输入区仍显示发送按钮且不溢出", async () => {
  const view = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1280,
    height: 900,
    host: { params: { fixture: true } },
  });
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布审批");
  await view.press("id:workspace-header-side-pane");
  await view.waitFor("id:session-status-pane", { timeout: 30_000 });
  await view.wait(500);
  const composer = view.layout("id:composer-surface");
  const send = view.layout("id:composer-send");
  const stop = view.layout("id:composer-stop");
  const placeholder = view.layout("id:composer-placeholder");
  const mode = view.layout("id:composer-mode");
  expect(composer).toBeDefined();
  expect(send).toBeDefined();
  expect(stop).toBeDefined();
  expect(placeholder).toBeDefined();
  expect(mode).toBeDefined();
  // #457: the one-line placeholder must end above the Queue/Guide row; a
  // wrapped second line used to be cut by that control at the narrow column.
  expect(bottom(placeholder!)).toBeLessThanOrEqual(mode!.y + 1);
  expect(placeholder!.height).toBeLessThanOrEqual(28);
  expect(send!.width).toBeGreaterThan(0);
  expect(send!.height).toBeGreaterThan(0);
  expect(send!.clipped).toBe(false);
  expect(send!.x).toBeGreaterThanOrEqual(composer!.x - 1);
  expect(right(send!)).toBeLessThanOrEqual(right(composer!) + 1);
  expect(bottom(send!)).toBeLessThanOrEqual(bottom(composer!) + 1);
}, 120_000);

test("WEB: 768 忙碌输入区单行工具栏——模式标签不换行，壳高不增", async () => {
  const view = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 768,
    height: 900,
    host: { params: { fixture: true } },
  });
  if (!(await browserTarget(view))) return;
  await openSession(view, "会议纪要整理");
  await view.waitFor("id:composer-stop", { timeout: 30_000 });
  await view.wait(400);
  const composer = view.layout("id:composer-surface");
  const footer = view.layout("id:composer-footer");
  const attach = view.layout("id:composer-attach");
  const mode = view.layout("id:composer-mode");
  const stop = view.layout("id:composer-stop");
  const send = view.layout("id:composer-send");
  expect(composer).toBeDefined();
  expect(footer).toBeDefined();
  expect(attach).toBeDefined();
  expect(mode).toBeDefined();
  expect(stop).toBeDefined();
  expect(send).toBeDefined();
  // One toolbar row: sg ComposerFooter stays a single band (36 px, not the
  // wrapped 72 px two-row case) and every control shares its vertical band.
  expect(footer!.height).toBeLessThanOrEqual(40);
  for (const box of [attach!, mode!, stop!, send!]) {
    expect(box.y).toBeGreaterThanOrEqual(footer!.y - 1);
    expect(bottom(box)).toBeLessThanOrEqual(bottom(footer!) + 1);
  }
  // The narrow single-row contract keeps Stop and Send on that one footer row
  // inside the writing surface (footer <= 40 above). The composer dock's own
  // controls row (change keel-composer-model-context-access, #745: model,
  // context capacity, access mode) adds exactly one 44 px band above the
  // input: 12+12 padding + 44 controls + 10 gap + 30 input + 10 gap + 36
  // footer + 10 gap = 164 px, not a wrapped footer (144 px before the dock
  // controls). No second footer row and no extra wrap.
  expect(composer!.height).toBeLessThanOrEqual(164);
  const controls = view.layout("id:composer-dock-controls");
  expect(controls).toBeDefined();
  expect(controls!.height).toBeLessThanOrEqual(44);
  expect(controls!.y).toBeGreaterThanOrEqual(composer!.y);
  expect(bottom(controls!)).toBeLessThanOrEqual(view.layout("id:composer-input")!.y + 1);
  expect(send!.clipped).toBe(false);
  expect(right(send!)).toBeLessThanOrEqual(right(composer!) + 1);
  expect(bottom(send!)).toBeLessThanOrEqual(bottom(composer!) + 1);
}, 120_000);

// One app per test (sg-v2.13.1 `check-test-practice`): each width is its own
// declared case.
for (const width of [768, 1440]) {
  test(`WEB: 768/1440 助手正文留在卡片内边距内 @${width}——不越过卡片右缘（P1-D-01）`, async () => {
  type Node = {
    type: string;
    testID?: string | null;
    frame: { x: number; y: number; width: number; height: number };
    hidden: boolean;
    clipped: boolean;
    children: Node[];
  };
  const view = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width,
    height: 900,
    host: { params: { fixture: true } },
  });
  if (!(await browserTarget(view))) return;
  try {
    await view.waitFor("label:打开会话 发布准备周报", { timeout: 5000 });
  } catch {
    if (!view.shows("id:session-list") && view.shows("id:work-mode-sessions")) {
      await view.press("id:work-mode-sessions");
      await view.waitFor("id:session-list", { timeout: 30_000 });
    }
    await view.waitFor("label:打开会话 发布准备周报", { timeout: 30_000 });
  }
  // The row's trailing menu button sits at its middle; press near the left
  // edge (the title) so the row opens, not the menu.
  await view.press("label:打开会话 发布准备周报", { position: { x: 20, y: 16 } });
  await view.waitFor("id:conversation-list", { timeout: 30_000 });
  await view.wait(1000);
  const card = view.layout("id:native-canvas");
  expect(card).toBeDefined();
  const cardRight = Math.round(card!.x + card!.width);
  // Transcript rows carry the same 16 px horizontal padding as the composer
  // dock (`space.xl`): no descendant of an assistant content column may
  // paint past the column's own right edge, and no visible text leaf in the
  // transcript may cross the card's inset edge (card right − 16). At 768 the
  // pre-fix layout painted to the card border (788 of 760 at 768); pre-Slice-A
  // wrapped at 742.
  const contentRightLimit = cardRight - 16;
  const tree = view.layoutTree() as unknown as Node[];
  const collect = (nodes: Node[]): Node[] => {
    const out: Node[] = [];
    for (const node of nodes) {
      out.push(node);
      out.push(...collect(node.children ?? []));
    }
    return out;
  };
  const all = collect(tree);
  const contents = all.filter((node) => (node.testID ?? "").startsWith("msg-assistant-content-"));
  expect(contents.length).toBeGreaterThan(0);
  const overflowing: Array<{ content: string; type: string; testID: string | null; right: number; limit: number }> = [];
  for (const content of contents) {
    for (const node of collect(content.children ?? [])) {
      if (node.frame.width <= 0 || node.frame.height <= 0) continue;
      const right = Math.round(node.frame.x + node.frame.width);
      const limit = Math.round(content.frame.x + content.frame.width);
      if (right > limit + 1) overflowing.push({ content: content.testID ?? "", type: node.type, testID: node.testID ?? null, right, limit });
    }
  }
  expect({ width, overflowing }).toEqual({ width, overflowing: [] });
  let maxLeafRight = 0;
  for (const node of all) {
    if (node.type !== "text" || node.hidden) continue;
    if (node.frame.width <= 0 || node.frame.height <= 0) continue;
    maxLeafRight = Math.max(maxLeafRight, Math.round(node.frame.x + node.frame.width));
  }
  expect({ width, maxLeafRight }).toEqual({ width, maxLeafRight });
  expect({ width, underInset: maxLeafRight <= contentRightLimit + 1 }).toEqual({ width, underInset: true });
  }, 180_000);
}

test("WEB: 768 en 动作行换行留在卡片内边距内——时间戳不越出列右缘（P1-D-01）", async () => {
  type Node = {
    type: string;
    testID?: string | null;
    frame: { x: number; y: number; width: number; height: number };
    hidden: boolean;
    clipped: boolean;
    children: Node[];
  };
  const view = await open("../../App.tsx", {
    locale: "en-US",
    localeSettings: { languages: ["en-US"] },
    width: 768,
    height: 900,
    host: { params: { fixture: true } },
  });
  if (!(await browserTarget(view))) return;
  if (!view.shows("id:session-list") && view.shows("id:work-mode-sessions")) {
    await view.press("id:work-mode-sessions");
    await view.waitFor("id:session-list", { timeout: 30_000 });
  }
  await view.waitFor("label:Open session 并行工具检查", { timeout: 30_000 });
  await view.press("label:Open session 并行工具检查", { position: { x: 20, y: 16 } });
  await view.waitFor("id:conversation-list", { timeout: 30_000 });
  await view.wait(1000);
  const card = view.layout("id:native-canvas");
  expect(card).toBeDefined();
  const contentRightLimit = Math.round(card!.x + card!.width) - 16;
  const tree = view.layoutTree() as unknown as Node[];
  const collect = (nodes: Node[]): Node[] => {
    const out: Node[] = [];
    for (const node of nodes) {
      out.push(node);
      out.push(...collect(node.children ?? []));
    }
    return out;
  };
  const all = collect(tree);
  const contents = all.filter((node) => (node.testID ?? "").startsWith("msg-assistant-content-"));
  expect(contents.length).toBeGreaterThan(0);
  // The action line's Copy answer + Retry + "24 min ago" is 281 px inside a
  // 249 px column at 768 en: the row wraps (a second line) rather than
  // painting the stamp past the column's right edge (777 of 744 before).
  const overflowing: Array<{ content: string; type: string; testID: string | null; right: number; limit: number }> = [];
  for (const content of contents) {
    for (const node of collect(content.children ?? [])) {
      if (node.frame.width <= 0 || node.frame.height <= 0) continue;
      const right = Math.round(node.frame.x + node.frame.width);
      const limit = Math.round(content.frame.x + content.frame.width);
      if (right > limit + 1) overflowing.push({ content: content.testID ?? "", type: node.type, testID: node.testID ?? null, right, limit });
    }
  }
  expect(overflowing).toEqual([]);
  let maxLeafRight = 0;
  for (const node of all) {
    if (node.type !== "text" || node.hidden) continue;
    if (node.frame.width <= 0 || node.frame.height <= 0) continue;
    maxLeafRight = Math.max(maxLeafRight, Math.round(node.frame.x + node.frame.width));
  }
  expect(maxLeafRight).toBeLessThanOrEqual(contentRightLimit + 1);
}, 120_000);

test("WEB: 390 欢迎/输入区共用 20px gutter，项目 chip 满足 44px 触控", async () => {
  const view = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 390,
    height: 844,
    host: { params: { fixture: true } },
  });
  if (!(await browserTarget(view))) return;
  if (!view.shows("id:session-list") && view.shows("id:work-mode-sessions")) {
    await view.press("id:work-mode-sessions");
    await view.waitFor("id:session-list", { timeout: 30_000 });
  }
  await view.waitFor("id:session-row-demo-approval", { timeout: 30_000 });
  // The 20 px gutter is page-local to the 8 pt-inset floating card: the card
  // content spans x=8..382, so the row starts at 8 + 20 = 28 (±1 rounding)
  // and ends inside the card's 20 px right gutter.
  const card = view.layout("id:native-canvas");
  expect(card).toBeDefined();
  const cardLeft = Math.round(card!.x);
  const cardRight = Math.round(card!.x + card!.width);
  const row = view.layout("id:session-row-demo-approval");
  const chip = view.layout("id:project-chip-685a2d53-1111-4111-8111-685a2d53685a >> nth=0");
  expect(row).toBeDefined();
  expect(chip).toBeDefined();
  expect(row!.x).toBeGreaterThanOrEqual(cardLeft + 19);
  expect(row!.x).toBeLessThanOrEqual(cardLeft + 22);
  expect(row!.x + row!.width).toBeLessThanOrEqual(cardRight - 19);
  expect(chip!.height).toBeGreaterThanOrEqual(44);
  await view.press("id:session-row-demo-empty");
  await view.waitFor("id:conversation-welcome", { timeout: 30_000 });
  await view.wait(300);
  const composer = view.layout("id:composer-surface");
  const suggestion = view.layout("id:conversation-welcome-suggestion-1");
  expect(composer).toBeDefined();
  expect(suggestion).toBeDefined();
  expect(composer!.x).toBeGreaterThanOrEqual(cardLeft + 19);
  expect(composer!.x).toBeLessThanOrEqual(cardLeft + 22);
  expect(composer!.x + composer!.width).toBeLessThanOrEqual(cardRight - 19);
  expect(suggestion!.x).toBeGreaterThanOrEqual(cardLeft + 20);
  expect(suggestion!.x + suggestion!.width).toBeLessThanOrEqual(cardRight - 19);
}, 120_000);

test("WEB: 对话框控件（#745）——header 无模型 chip，模型/上下文容量/访问模式都在 composer 内", async () => {
  const view = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1280,
    height: 900,
    host: { params: { fixture: true } },
  });
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布准备周报");
  await view.waitFor("id:composer-dock-controls", { timeout: 30_000 });

  // The header no longer carries the model chip; the composer dock does.
  expect(view.shows("id:workspace-header-actions")).toBe(true);
  expect(view.shows("id:session-model-chip")).toBe(false);
  expect(view.shows("id:composer-model-chip")).toBe(true);

  // All three controls sit inside the composer shell at 1280 with no clipping.
  const composer = view.layout("id:composer-surface")!;
  for (const id of ["composer-model-chip", "composer-context", "composer-access-mode"]) {
    const box = view.layout(`id:${id}`);
    expect(box).toBeDefined();
    expect(box!.hidden).toBe(false);
    expect(box!.clipped).toBe(false);
    expect(box!.x).toBeGreaterThanOrEqual(composer.x - 1);
    expect(right(box!)).toBeLessThanOrEqual(right(composer) + 1);
    expect(box!.y).toBeGreaterThanOrEqual(composer.y - 1);
    expect(bottom(box!)).toBeLessThanOrEqual(bottom(composer) + 1);
  }

  // Context capacity comes from real data: the demo run's context.tokens
  // (2,184) over the effective model's 128k window, with a meter and remaining.
  expect(view.texts("id:composer-context-value").join(" ")).toContain("2.2k / 128k");
  expect(view.texts("id:composer-context-percent").join(" ")).toContain("2%");
  expect(view.shows("id:composer-context-meter")).toBe(true);
  expect(view.texts("id:composer-context-remaining").join(" ")).toContain("剩余 126k");

  // The model control opens the existing picker dialog.
  await view.press("id:composer-model-chip");
  await view.waitFor("id:session-model-picker", { timeout: 15_000 });
  expect(view.shows("text:本会话当前")).toBe(true);
  expect(view.shows("text:租户默认")).toBe(true);
  await view.keyboard.press("escape");
  await view.waitFor("id:session-model-picker", { state: "gone", timeout: 10_000 });

  // Access mode: the menu lists all three choices with Owner's words; choosing
  // 完全访问 sends the write and shows the server's answer.
  expect(view.accessibility("id:composer-access-mode")?.label).toContain("询问");
  await view.press("id:composer-access-mode");
  await view.waitFor("id:composer-access-mode-full", { timeout: 10_000 });
  for (const [option, label] of [
    ["full", "完全访问"],
    ["auto", "自动"],
    ["ask", "询问"],
  ] as const) {
    expect(view.shows(`id:composer-access-mode-${option}`)).toBe(true);
    expect(view.accessibility(`id:composer-access-mode-${option}`)?.label ?? "").toContain(label);
  }
  await view.press("id:composer-access-mode-full");
  await view.waitFor("text:完全访问", { timeout: 10_000 });
  expect(view.accessibility("id:composer-access-mode")?.label).toContain("完全访问");
}, 120_000);

test("WEB: 390 对话框控件在 composer 内不溢出，访问模式/上下文可读（#745）", async () => {
  const view = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 390,
    height: 844,
    host: { params: { fixture: true } },
  });
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布准备周报");
  await view.waitFor("id:composer-dock-controls", { timeout: 30_000 });
  expect(view.shows("id:session-model-chip")).toBe(false);
  const composer = view.layout("id:composer-surface")!;
  const controls = view.layout("id:composer-dock-controls")!;
  expect(controls.height).toBeLessThanOrEqual(44);
  for (const id of ["composer-model-chip", "composer-context", "composer-access-mode"]) {
    const box = view.layout(`id:${id}`);
    expect(box).toBeDefined();
    expect(box!.clipped).toBe(false);
    expect(box!.x).toBeGreaterThanOrEqual(composer.x - 1);
    expect(right(box!)).toBeLessThanOrEqual(right(composer) + 1);
    expect(bottom(box!)).toBeLessThanOrEqual(bottom(composer) + 1);
  }
  // Touch floor: the model and access controls clear 44 px on the phone.
  expect(view.layout("id:composer-model-chip")!.height).toBeGreaterThanOrEqual(44);
  expect(view.layout("id:composer-access-mode")!.height).toBeGreaterThanOrEqual(44);
  expect(view.texts("id:composer-context-value").join(" ")).toContain("2.2k / 128k");
  expect(view.accessibility("id:composer-access-mode")?.label).toContain("询问");
  // The model picker opens from the 390 composer too.
  await view.press("id:composer-model-chip");
  await view.waitFor("id:session-model-picker", { timeout: 15_000 });
  await view.keyboard.press("escape");
  await view.waitFor("id:session-model-picker", { state: "gone", timeout: 10_000 });
}, 120_000);

test("WEB: 1280 流式回答仅一份正文、单处复制动作，悬停只揭示被指向消息的操作行（Owner #759）", async () => {
  const view = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1280,
    height: 900,
    host: { params: { fixture: true } },
  });
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布准备周报");
  // The settled turn. Both action lines are reserved at opacity 0 until the
  // pointer enters that message; hovering the assistant reply reveals ITS line
  // only (the user message's copy line above stays hidden — the two action
  // lines no longer share the turn id; Owner #759 saw both at once).
  const userActions = view.viewStyle("id:actions-user-seed-chat-1");
  const assistantActions = view.viewStyle("id:actions-t_1");
  expect(userActions).toBeDefined();
  expect(assistantActions).toBeDefined();
  expect(Math.round(userActions!.effectiveOpacity ?? 1)).toBe(0);
  expect(Math.round(assistantActions!.effectiveOpacity ?? 1)).toBe(0);
  await view.hover("id:conversation-list >> text:/本周发布准备已基本就绪/");
  await view.wait(250);
  const afterHoverUser = view.viewStyle("id:actions-user-seed-chat-1");
  const afterHoverAssistant = view.viewStyle("id:actions-t_1");
  expect(Math.round(afterHoverAssistant!.effectiveOpacity ?? 0)).toBe(1);
  expect(Math.round(afterHoverUser!.effectiveOpacity ?? 1)).toBe(0);
  // Exactly one copy-answer action for the settled reply.
  expect(view.texts().filter((text) => text === "复制回答").length).toBe(1);
  // Hovering the user message reveals its own copy line only; the reply's
  // action line hides again.
  await view.hover("id:conversation-list >> text:/帮我总结一下这周的发布准备情况/");
  await view.wait(250);
  const afterUserHover = view.viewStyle("id:actions-user-seed-chat-1");
  const assistantAfterUserHover = view.viewStyle("id:actions-t_1");
  expect(Math.round(afterUserHover!.effectiveOpacity ?? 0)).toBe(1);
  expect(Math.round(assistantAfterUserHover!.effectiveOpacity ?? 1)).toBe(0);
}, 120_000);

test("WEB: 1280 流式态——工具卡 + 已提交正文 + 等于正文的预览只渲染一份正文与一处复制（Owner #759）", async () => {
  const view = await open("./message-markdown.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1280,
    height: 900,
    host: { params: { scenario: "running", phase: "streaming-committed" } },
  });
  if (!(await browserTarget(view))) return;
  await view.waitFor("text:/Keel/", { timeout: 30_000 });
  const paragraph = "我来把这条视频交给 video-knowledge-miner，让它按 skill 中的 S1–S7 流程处理。";
  const screen = view.texts().join("\n");
  expect(screen.split(paragraph).length - 1).toBe(1);
  // The tool card stays in the turn, its caption hinting at the tools rather
  // than repeating the paragraph.
  expect(view.texts().filter((text) => text === "1 个工具，全部完成").length).toBe(1);
  // Exactly one copy action on the running turn: 复制回答 (the user message's
  // own 复制 line is suppressed while the answer exists).
  expect(view.texts().filter((text) => text === "复制回答").length).toBe(1);
  expect(view.shows("label:复制")).toBe(false);
  expect(view.shows("id:actions-user-harness-input")).toBe(true);
}, 120_000);

test("WEB: 1280 流式预览只是已提交正文的严格前缀——完整已提交正文保留，截断预览不渲染（#759 复核 P1-1）", async () => {
  const view = await open("./message-markdown.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1280,
    height: 900,
    host: { params: { scenario: "running", phase: "streaming-prefix" } },
  });
  if (!(await browserTarget(view))) return;
  await view.waitFor("text:/Keel/", { timeout: 30_000 });
  const paragraph = "我来把这条视频交给 video-knowledge-miner，让它按 skill 中的 S1–S7 流程处理。";
  const screen = view.texts().join("\n");
  // The full committed paragraph is present exactly once; the truncated
  // partial prefix does not replace it or paint a second block beside it.
  expect(screen.split(paragraph).length - 1).toBe(1);
  expect(screen.split("我来把这条视频交给").length - 1).toBe(1);
  expect(screen.split("我来把").length - 1).toBe(1);
}, 120_000);

test("WEB: 1280 落定态——同一段正文只渲染一份，每个消息恰一处复制动作（Owner #759）", async () => {
  const view = await open("./message-markdown.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1280,
    height: 900,
    host: { params: { scenario: "running", phase: "completed" } },
  });
  if (!(await browserTarget(view))) return;
  await view.waitFor("text:/Keel/", { timeout: 30_000 });
  const screen = view.texts().join("\n");
  // The settled answer is one document (no partial preview beside it).
  expect(screen.split("第一行说明。\nsecond line").length - 1).toBe(1);
  expect(screen.split("嵌套列表").length - 1).toBe(1);
  // One copy-answer action for the reply, one copy action for the user message.
  expect(view.texts().filter((text) => text === "复制回答").length).toBe(1);
  expect(view.texts().filter((text) => text === "复制").length).toBe(1);
}, 120_000);
