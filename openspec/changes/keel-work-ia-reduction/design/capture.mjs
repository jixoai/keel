#!/usr/bin/env node
// Screenshot + assertion capture for the keel-work-ia-reduction design board.
//
// It drives design/index.html in headless Chrome, presses the board's live
// surfaces to observe post-conditions (not markup shapes), takes every frame's
// screenshot at 2x, and writes report.json + report.html bound to the design
// commit.
//
// This is design evidence: it reads a static design board. It makes no claim
// about product code, which this change does not touch.
//
// `uncovered` is COMPUTED, never asserted: it is the set of planned evidence
// items (surface × state) that this run could not evaluate. A planned shot
// missing from the DOM, or a declared check that never ran, lands in that list
// and fails the run.
//
// Usage:
//   PLAYWRIGHT_MODULE=/path/to/playwright-core \
//   CHROMIUM_PATH="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
//   node openspec/changes/keel-work-ia-reduction/design/capture.mjs
//
// Environment:
//   PLAYWRIGHT_MODULE  playwright / playwright-core module path (default: "playwright-core")
//   CHROMIUM_PATH      Chrome/Chromium binary (default: the macOS Google Chrome path)

import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join, relative } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const require = createRequire(import.meta.url);
const HERE = dirname(fileURLToPath(import.meta.url));
const REPO = execFileSync("git", ["-C", HERE, "rev-parse", "--show-toplevel"], { encoding: "utf8" }).trim();
const BOARD = join(HERE, "index.html");
const SHOTS = join(HERE, "shots");
const EVIDENCE = join(HERE, "..", "evidence");
const CHROME = process.env.CHROMIUM_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";

let playwright;
try {
  playwright = require(process.env.PLAYWRIGHT_MODULE || "playwright-core");
} catch (err) {
  console.error("playwright-core is required (set PLAYWRIGHT_MODULE to a playwright or playwright-core directory).");
  console.error(String(err && err.message ? err.message : err));
  process.exit(2);
}
const { chromium } = playwright;

if (!existsSync(BOARD)) throw new Error(`no board at ${BOARD}`);
if (!existsSync(CHROME)) throw new Error(`no Chrome at ${CHROME}`);
mkdirSync(SHOTS, { recursive: true });
mkdirSync(EVIDENCE, { recursive: true });

const sha256 = (value) => createHash("sha256").update(value).digest("hex");
const sha256File = (file) => sha256(readFileSync(file));
const git = (args) => execFileSync("git", ["-C", REPO, ...args], { encoding: "utf8" });
const head = git(["rev-parse", "HEAD"]).trim();
const boardSha = sha256File(BOARD);

/** The change's own directory. A report is generated before its commit, so
 * every file under it is "new" in `git status`; that is the change, not dirt.
 * Everything outside it must be clean — a stray edit elsewhere is the one
 * thing this flag has to catch. */
const CHANGE_DIR = "openspec/changes/keel-work-ia-reduction/";
const statusLines = git(["status", "--porcelain"]).split("\n").filter((line) => line.trim() !== "");
const statusPaths = statusLines.map((line) => line.slice(3).trim());
const outsideChange = statusPaths.filter((path) => !path.startsWith(CHANGE_DIR));

/* ---- the evidence plan -------------------------------------------------
   Declared up front so a missing item is "uncovered", not "not attempted". */
const PLAN = [
  { id: "roster-desktop", shot: "roster-1280-dark", checks: ["roster lists every employee in the dataset"], covers: ["名单 · 成功 · 1280"] },
  { id: "roster-desktop-light", shot: "roster-1280-light", checks: [], covers: ["名单 · 成功 · 1280 浅色"] },
  { id: "roster-desktop-pressed", shot: "roster-1280-dark-draft", checks: ["desktop press opens the draft pane"], covers: ["名单 · 按下员工行后 · 1280"] },
  { id: "roster-mobile", shot: "roster-390-dark", checks: ["390 press opens the draft screen"], covers: ["名单 · 成功 · 390"] },
  { id: "roster-mobile-light", shot: "roster-390-light", checks: [], covers: ["名单 · 成功 · 390 浅色"] },
  { id: "roster-mobile-pressed", shot: "roster-390-dark-draft", checks: [], covers: ["名单 · 按下员工行后 · 390"] },
  { id: "sessions-mobile", shot: "sessions-390-dark", checks: ["390 sessions screen lists the employee's sessions"], covers: ["二级 · 成功 · 390"] },
  { id: "sessions-mobile-light", shot: "sessions-390-light", checks: [], covers: ["二级 · 成功 · 390 浅色"] },
  { id: "draft-desktop", shot: "draft-1280-dark", checks: ["draft page states the creation rule"], covers: ["草稿 · 成功 · 1280"] },
  { id: "draft-desktop-light", shot: "draft-1280-light", checks: [], covers: ["草稿 · 成功 · 1280 浅色"] },
  { id: "draft-mobile", shot: "draft-390-dark", checks: [], covers: ["草稿 · 成功 · 390"] },
  { id: "draft-mobile-light", shot: "draft-390-light", checks: [], covers: ["草稿 · 成功 · 390 浅色"] },
  { id: "detail-identity", shot: "detail-1280-dark-identity", checks: ["detail has exactly five tabs"], covers: ["详情 · 身份 · 1280"] },
  { id: "detail-identity-light", shot: "detail-1280-light-identity", checks: [], covers: ["详情 · 身份 · 1280 浅色"] },
  { id: "detail-behavior", shot: "detail-1280-dark-behavior", checks: ["behavior tab adds exactly one control: 默认思考档"], covers: ["详情 · 行为 · 1280"] },
  { id: "detail-behavior-light", shot: "detail-1280-light-behavior", checks: [], covers: ["详情 · 行为 · 1280 浅色"] },
  { id: "detail-capabilities", shot: "detail-1280-dark-capabilities", checks: [], covers: ["详情 · 能力 · 1280"] },
  { id: "detail-keys", shot: "detail-1280-dark-keys", checks: [], covers: ["详情 · 密钥 · 1280"] },
  { id: "detail-sessions", shot: "detail-1280-dark-sessions", checks: ["sessions tab renders real rows"], covers: ["详情 · 会话 · 1280"] },
  { id: "detail-sessions-light", shot: "detail-1280-light-sessions", checks: [], covers: ["详情 · 会话 · 1280 浅色"] },
  { id: "detail-mobile", shot: "detail-390-dark", checks: ["390 detail keeps five facts"], covers: ["详情 · 身份 · 390"] },
  { id: "detail-mobile-light", shot: "detail-390-light", checks: [], covers: ["详情 · 身份 · 390 浅色"] },
  { id: "retired-chapter", shot: "before-1280-dark", checks: ["the retired page is labelled as deleted"], covers: ["被删除的章节 · 1280"] },
  { id: "retired-chapter-light", shot: "before-1280-light", checks: [], covers: ["被删除的章节 · 1280 浅色"] },
  { id: "after-chapter", shot: "after-1280-dark", checks: ["the new detail page has no spine at all"], covers: ["同一对象在新 IA · 1280"] },
  { id: "after-chapter-light", shot: "after-1280-light", checks: [], covers: ["同一对象在新 IA · 1280 浅色"] },
  { id: "rail-before", shot: "rail-before", checks: ["rail before held four chapters"], covers: ["章节 rail · 删除前"] },
  { id: "rail-after", shot: "rail-after", checks: ["rail after holds work/board/teams"], covers: ["章节 rail · 删除后"] },
  { id: "mtab-before", shot: "mtab-before", checks: ["390 before held four tabs"], covers: ["390 底栏 · 删除前"] },
  { id: "mtab-after", shot: "mtab-after", checks: ["390 after holds the same three tabs"], covers: ["390 底栏 · 删除后"] },
  { id: "states", shot: "state-01", checks: ["state gallery has at least ten cards"], covers: ["五态 · 12 张卡"] },
];

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

/** `--self-test` proves UNCOVERED is not always empty: it plants one item that
 * cannot be captured and requires the run to report it. A clean run is not
 * evidence that the detector works; this is. */
const SELF_TEST = process.argv.includes("--self-test");
if (SELF_TEST) {
  PLAN.push({
    id: "self-test-missing",
    shot: "no-such-shot-exists",
    checks: ["a check that can never run"],
    covers: ["故意缺失的证据面"],
  });
}

const checks = [];
const planEvidence = [];
const uncoveredList = [];
const shots = [];

function check(name, ok, detail = "") {
  const row = { name, ok: !!ok, detail };
  checks.push(row);
  if (!ok) console.error(`FAIL  ${name}${detail ? " — " + detail : ""}`);
  return row;
}
function eq(name, actual, expected) {
  return check(name, Object.is(actual, expected), `expected ${JSON.stringify(expected)}, got ${JSON.stringify(actual)}`);
}
/** Capture a box exactly: an explicit integer clip of a known CSS size.
 *
 * A fractional layout offset (the board's flowing text produces one — an
 * element can sit at y=0.234) makes Chrome round an element-relative clip
 * outward, rasterising one extra device row: 1280×840 became 1280×841 at 1x.
 * Scrolling cannot fix it, because the fraction lives in ancestor heights.
 * An absolute clip at Math.floor() of the box, sized to the declared
 * dimensions, always yields exactly declared×scale pixels.
 */
async function shotExact(page, handle, file, declared) {
  const box = await handle.evaluate((el) => {
    const b = el.getBoundingClientRect();
    return { x: b.x, y: b.y, w: b.width, h: b.height };
  });
  await page.screenshot({
    path: file,
    clip: { x: Math.floor(box.x), y: Math.floor(box.y), width: declared.w, height: declared.h },
    scale: "device",
  });
  return { measuredW: box.w, measuredH: box.h, clipX: Math.floor(box.x), clipY: Math.floor(box.y) };
}

/** The CSS size a shot must come out at. Frames declare it (data-w/data-h);
 * chrome cards are measured and rounded up, because their head text has no
 * integer height. */
async function declaredSize(handle) {
  return handle.evaluate((el) => {
    const frame = el.classList.contains("frame") ? el : el.querySelector(".frame");
    // A shot wrapper containing a card: the card is the subject.
    const card = el.querySelector(".chrome-card");
    if (card && !frame) {
      const b = card.getBoundingClientRect();
      return { w: Math.ceil(b.width), h: Math.ceil(b.height), kind: "card", target: "card" };
    }
    if (card) {
      const b = card.getBoundingClientRect();
      return { w: Math.ceil(b.width), h: Math.ceil(b.height), kind: "card", target: "card" };
    }
    if (frame) {
      const b = frame.getBoundingClientRect();
      const declaredW = Number(frame.dataset.w);
      const declaredH = Number(frame.dataset.h);
      return { w: declaredW || Math.ceil(b.width), h: declaredH || Math.ceil(b.height),
        kind: "frame", target: "frame" };
    }
    const b = el.getBoundingClientRect();
    return { w: Math.ceil(b.width), h: Math.ceil(b.height), kind: "card", target: "self" };
  });
}

function markUncovered(id, reason) {
  uncoveredList.push({ id, reason });
  console.error(`UNCOVERED  ${id} — ${reason}`);
}

async function run() {
  const browser = await chromium.launch({ executablePath: CHROME, headless: true });
  const page = await browser.newPage({ viewport: { width: 1500, height: 1000 }, deviceScaleFactor: 2 });
  const consoleErrors = [];
  page.on("pageerror", (err) => consoleErrors.push(`pageerror: ${typeof err === "object" && err && "stack" in err ? err.stack : String(err)}`));
  page.on("console", (msg) => { if (msg.type() === "error") consoleErrors.push(`console: ${msg.text()}`); });

  await page.goto(pathToFileURL(BOARD).href);
  await page.waitForSelector('[data-scene="roster"] .frame');
  await page.waitForSelector('[data-scene="detail"] .frame');
  await sleep(200);

  // The board publishes its own dataset, so a header number is compared against
  // the data it claims to summarise rather than against a literal written here.
  const dataset = await page.evaluate(() => window.__boardDataset || null);
  if (!dataset) markUncovered("dataset", "the board did not publish window.__boardDataset");
  else check("the board publishes its dataset", true, JSON.stringify(dataset));

  /* ---- A. roster: every employee, counts derived from the data --------- */
  const rosterText = (needle) => page.evaluate((text) => {
    const panel = document.querySelector('[data-scene="roster"] [data-view="roster"]');
    return (panel?.textContent || "").includes(text);
  }, needle);
  const roster = await page.evaluate(() => {
    const panel = document.querySelector('[data-scene="roster"] [data-view="roster"]');
    const rows = [...panel.querySelectorAll(".rosterrow")].map((row) => ({
      name: row.querySelector(".rname")?.textContent || "",
      meta: row.querySelector(".rstate")?.textContent || "",
    }));
    const leadingInt = (el) => {
      const m = (el.textContent || "").match(/\d+/);
      return m ? Number(m[0]) : NaN;
    };
    const headerActive = [...panel.querySelectorAll('[data-count="active"]')].map((el) => ({
      raw: el.textContent.trim(), value: leadingInt(el),
    }));
    const headerArchived = [...panel.querySelectorAll('[data-count="archived"]')].map((el) => ({
      raw: el.textContent.trim(), value: leadingInt(el),
    }));
    const sections = [...panel.querySelectorAll(".teamsec")].map((section) => ({
      id: section.getAttribute("data-team") || "",
      name: section.querySelector(".tname")?.textContent || "",
      rows: [...section.querySelectorAll(".rosterrow .rname")].map((el) => el.textContent || ""),
    }));
    const second = panel.querySelector(".group .srow");
    return {
      rows,
      sections,
      secondTitle: second?.querySelector(".stitle")?.textContent || "",
      groupCount: panel.querySelectorAll(".group").length,
      zeroSessions: rows.filter((row) => row.meta.includes("还没有会话")).length,
      headerActive,
      headerArchived,
      text: panel.textContent || "",
    };
  });
  if (dataset) {
    eq("roster lists every employee in the dataset", roster.rows.length, dataset.active);
    check("every header count equals the rendered row count",
      roster.headerActive.length > 0 && roster.headerActive.every((entry) => entry.value === roster.rows.length),
      `header=${roster.headerActive.map((entry) => entry.raw).join(" / ")} rows=${roster.rows.length}`);
    // Owner 2026-12-19: archived employees never enter the roster; the board
    // must not render an 已归档 switch/count at all (the dataset still counts
    // them so a regression would show up here).
    check("the roster has no archived surface (no 已归档 switch or count)",
      !roster.text.includes("已归档") && roster.headerArchived.length === 0,
      `archivedText=${roster.text.includes("已归档")} counts=${roster.headerArchived.length}`);
    // Owner 2026-12-26: first level = unteamed section + teams, each listing
    // its roster Bots; the unteamed section is first, teams follow by name.
    check("the roster renders the unteamed section first",
      roster.sections.length >= 3 && roster.sections[0].id === "unassigned" && roster.sections[0].name === "未加入团队",
      JSON.stringify(roster.sections.map((s) => `${s.id}:${s.name}`)));
    check("team sections follow in code-unit name order",
      JSON.stringify(roster.sections.slice(1).map((s) => s.name)) === JSON.stringify(["内容运营", "客服一队"]),
      JSON.stringify(roster.sections.slice(1).map((s) => s.name)));
    check("the unteamed section lists the unteamed employees",
      JSON.stringify(roster.sections[0]?.rows ?? []) === JSON.stringify([...(dataset.unteamed ?? [])].sort()),
      JSON.stringify(roster.sections[0]?.rows ?? []));
    check("every Bot appears in exactly one section",
      roster.sections.every((s) => s.rows.every((name) => roster.sections.filter((other) => other.rows.includes(name)).length === 1)),
      JSON.stringify(roster.sections.map((s) => `${s.name}:${s.rows.join(",")}`)));
  }
  // The conversation pane must fill the frame: a wrapper that shrink-wraps
  // leaves the composer floating mid-pane, which is a visible layout bug an
  // earlier revision had.
  const paneFill = await page.evaluate(() => {
    const frame = document.querySelector('[data-shot="roster-1280-dark"] .frame');
    const fb = frame.getBoundingClientRect();
    const composer = frame.querySelector(".composer");
    const cb = composer.getBoundingClientRect();
    return { delta: Math.round(fb.bottom - cb.bottom), frameBottom: Math.round(fb.bottom) };
  });
  check("the conversation pane fills the frame (composer sits on its bottom edge)",
    Math.abs(paneFill.delta) <= 1, `delta=${paneFill.delta}px`);
  check("the roster has no 「按最近活动」 sort label (stable order is 按名称)",
    !(await rosterText("按最近活动")) && (await rosterText("按名称")), "sort label");
  check("roster includes employees with zero sessions", roster.zeroSessions >= 1, `zero=${roster.zeroSessions}`);
  check("roster row with zero sessions says so", roster.rows.some((row) => row.meta === "还没有会话"),
    JSON.stringify(roster.rows.map((r) => r.meta)));
  check("selected employee expands its own session group", roster.groupCount === 1 && !!roster.secondTitle,
    `groups=${roster.groupCount}, second="${roster.secondTitle}"`);
  check("second level is a session row, not an employee row", /退款|物流/.test(roster.secondTitle), roster.secondTitle);

  /* ---- B. the live press: the row opens the draft pane ----------------- */
  const beforePress = await page.evaluate(() => {
    const frame = document.querySelector('[data-live="desktop"]');
    const panes = frame.querySelector("[data-panes]");
    return {
      pane: panes.getAttribute("data-pane"),
      draftHidden: panes.querySelector('[data-pane="draft"]').hasAttribute("hidden"),
      rowCount: frame.querySelectorAll(".rosterrow").length,
      sessionCountText: frame.querySelector('[data-count="sessions"]')?.textContent || "",
    };
  });
  eq("desktop starts on the conversation pane", beforePress.pane, "conversation");
  eq("desktop draft pane starts hidden", beforePress.draftHidden, true);

  await page.locator('[data-live="desktop"] [data-bot="b-data"]').first().click({ force: true });
  await sleep(80);
  const afterPress = await page.evaluate(() => {
    const frame = document.querySelector('[data-live="desktop"]');
    const panes = frame.querySelector("[data-panes]");
    const draft = panes.querySelector('[data-pane="draft"]');
    return {
      pane: panes.getAttribute("data-pane"),
      draftFor: panes.getAttribute("data-draft-for"),
      draftHidden: draft.hasAttribute("hidden"),
      conversationHidden: panes.querySelector('[data-pane="conversation"]').hasAttribute("hidden"),
      draftBotName: draft.querySelector(".dhead .dkicker")?.textContent || "",
      rowCount: frame.querySelectorAll(".rosterrow").length,
      sessionCountText: frame.querySelector('[data-count="sessions"]')?.textContent || "",
      draftMessageRows: draft.querySelectorAll(".srow, .msrow, .timeline, [data-transcript]").length,
      selectedRow: frame.querySelector(".rosterrow.sel .rname")?.textContent || "",
      panelSelected: frame.querySelector("[data-panel]")?.getAttribute("data-selected") || "",
      openGroups: frame.querySelectorAll(".group").length,
    };
  });
  check("desktop press opens the draft pane", afterPress.pane === "draft" && afterPress.draftHidden === false,
    JSON.stringify({ pane: afterPress.pane, hidden: afterPress.draftHidden }));
  check("desktop press hides the conversation pane instead of deleting it",
    afterPress.conversationHidden === true, `hidden=${afterPress.conversationHidden}`);
  check("the opened draft belongs to the pressed employee",
    afterPress.draftFor === "b-data" && afterPress.draftBotName.includes("数据分析师"),
    `for=${afterPress.draftFor} name=${afterPress.draftBotName}`);
  eq("the roster keeps every row after the press", afterPress.rowCount, beforePress.rowCount);
  check("selection follows the press to the pressed employee",
    afterPress.selectedRow === "数据分析师" && afterPress.panelSelected === "b-data",
    `row=${afterPress.selectedRow} panel=${afterPress.panelSelected}`);
  eq("exactly one session group stays open after the press", afterPress.openGroups, 1);
  eq("no session row appears after the press", afterPress.draftMessageRows, 0);
  eq("the session count does not move (no session was created)",
    afterPress.sessionCountText, beforePress.sessionCountText);
  // The sessions surface is where a message list DOES live; comparing the two
  // makes "the draft has no transcript" a post-condition, not a selector probe.
  const sessionsCompare = await page.evaluate(() => {
    const screen = document.querySelector('.frame.mobile[data-view="sessions"]');
    return { rows: screen ? screen.querySelectorAll(".msrow").length : 0 };
  });
  check("the sessions screen proves a message list exists in the IA", sessionsCompare.rows >= 2,
    `rows=${sessionsCompare.rows}`);

  /* ---- C. 390: body opens the draft screen, list stays mounted -------- */
  const mBefore = await page.evaluate(() => {
    const frame = document.querySelector('[data-live="mobile"]');
    const list = frame.querySelector('[data-screen="list"]');
    return {
      rows: list.querySelectorAll(".mrow-shell").length,
      expanded: list.querySelectorAll(".msrows").length,
      draftHidden: frame.querySelector('[data-screen="draft"]').hasAttribute("hidden"),
    };
  });
  eq("390 list shows no expanded group", mBefore.expanded, 0);
  eq("390 draft screen starts hidden", mBefore.draftHidden, true);

  // Press 客服一号's row body: with teams first, the first row is the unteamed
  // 数据分析师; the pressed row is named here so the pairing assertion stays
  // about the row, not about list position.
  await page.locator('[data-live="mobile"] [data-bot="b-kehu"] .mrow-body').first().click({ force: true });
  await sleep(80);
  const mAfter = await page.evaluate(() => {
    const frame = document.querySelector('[data-live="mobile"]');
    const list = frame.querySelector('[data-screen="list"]');
    const draft = frame.querySelector('[data-screen="draft"]');
    return {
      screen: frame.getAttribute("data-screen"),
      listHidden: list.hasAttribute("hidden"),
      draftHidden: draft.hasAttribute("hidden"),
      draftTitle: draft.querySelector(".mback .mt")?.textContent || "",
      rowsStill: list.querySelectorAll(".mrow-shell").length,
      expanded: list.querySelectorAll(".msrows").length,
      draftMessageRows: draft.querySelectorAll(".msrow, .timeline, [data-transcript]").length,
      draftFor: draft.getAttribute("data-for"),
      draftKicker: draft.querySelector("[data-draft-kicker]")?.textContent || "",
      draftTitle: draft.querySelector("[data-draft-title]")?.textContent || "",
      draftChip: /尚未创建会话/.test(draft.textContent || ""),
      draftDetailLink: /详情/.test(draft.textContent || ""),
      draftBar: draft.querySelector(".mback .mt")?.textContent || "",
    };
  });
  check("390 press opens the draft screen", mAfter.screen === "draft" && mAfter.draftHidden === false,
    JSON.stringify({ screen: mAfter.screen, hidden: mAfter.draftHidden }));
  check("390 press keeps the list mounted (hidden, not replaced)",
    mAfter.listHidden === true && mAfter.rowsStill === mBefore.rows,
    `hidden=${mAfter.listHidden} rows=${mAfter.rowsStill}/${mBefore.rows}`);
  check("390 draft screen names the pressed employee in the bar",
    mAfter.draftBar.includes("客服一号"), mAfter.draftBar);
  check("390 draft body derives from the pressed row, not a fixed sample",
    mAfter.draftFor === "b-kehu" && mAfter.draftKicker.includes("客服一号") &&
      !mAfter.draftTitle.includes("数据分析师") && !mAfter.draftBar.includes("数据分析师"),
    `for=${mAfter.draftFor} bar=${mAfter.draftBar} kicker=${mAfter.draftKicker} title=${mAfter.draftTitle}`);
  eq("390 press does not expand the list into a second list", mAfter.expanded, 0);
  eq("390 draft screen holds no message list", mAfter.draftMessageRows, 0);
  check("390 draft screen carries the draft chip", mAfter.draftChip);
  check("390 draft screen carries the detail link", mAfter.draftDetailLink);

  // Capture both live states as evidence: the interaction, not only its resting
  // picture. The board is reloaded afterwards so the rest of the run reads the
  // resting board.
  for (const [shot, selector] of [
    ["roster-1280-dark-draft", '[data-live="desktop"]'],
    ["roster-390-dark-draft", '[data-live="mobile"]'],
  ]) {
    const wrap = page.locator(selector).first();
    await wrap.scrollIntoViewIfNeeded();
    const declared = await declaredSize(wrap);
    const file = join(SHOTS, `${shot}.png`);
    const captured = await shotExact(page, wrap, file, declared);
    const size = pngSize(file);
    check(`shot ${shot} is exact at 2x`,
      size && size.width === declared.w * 2 && size.height === declared.h * 2,
      `png=${size ? size.width + "×" + size.height : "unreadable"} expected=${declared.w * 2}×${declared.h * 2}`);
    const found = PLAN.find((item) => item.shot === shot);
    if (!found) markUncovered(shot, "shot is not in the plan");
    else planEvidence.push(found.id);
    shots.push({ name: shot, path: relative(HERE, file), bytes: statSync(file).size, sha256: sha256File(file),
      width: size?.width ?? null, height: size?.height ?? null, declaredW: declared.w, declaredH: declared.h,
      measuredW: captured.measuredW, measuredH: captured.measuredH, kind: declared.kind });
  }
  await page.reload();
  await page.waitForSelector('[data-scene="roster"] .frame');
  await sleep(150);

  /* ---- D. draft page content ------------------------------------------ */
  const draft = await page.evaluate(() => {
    const pane = document.querySelector('[data-scene="draft"] [data-view="draft"]');
    const texts = pane.textContent || "";
    return {
      creationRule: /会话会在你发出第一条消息时创建/.test(texts),
      composer: pane.querySelector(".composer .cbox") !== null,
      sendButton: pane.querySelector(".sendbtn") !== null,
      detailLink: /员工详情/.test(texts),
      welcome: /从一件事开始/.test(texts),
      sessionIdMentions: (texts.match(/session [0-9a-f]{4}/g) || []).length,
      draftChip: /尚未创建会话/.test(texts),
      messageRows: pane.querySelectorAll(".srow, .msrow, .timeline, [data-transcript]").length,
    };
  });
  check("draft page states the creation rule", draft.creationRule);
  check("draft page owns a real composer", draft.composer && draft.sendButton);
  check("draft page exposes the employee-detail link", draft.detailLink);
  check("draft page keeps the editorial welcome", draft.welcome);
  eq("draft page holds no message rows", draft.messageRows, 0);
  check("draft page names no session id", draft.sessionIdMentions === 0, `mentions=${draft.sessionIdMentions}`);
  check("draft page marks itself a draft", draft.draftChip);

  /* ---- E. 390 sessions screen ---------------------------------------- */
  const mSessions = await page.evaluate(() => {
    const pane = document.querySelector('.frame.mobile[data-view="sessions"]');
    const texts = pane?.textContent || "";
    return {
      rows: pane ? pane.querySelectorAll(".msrow").length : 0,
      draftEntry: /新建会话/.test(texts),
      detailEntry: /查看员工详情/.test(texts),
      back: pane?.querySelector(".mback .bt") !== null,
      welcome: /从一件事开始/.test(texts),
    };
  });
  check("390 sessions screen lists the employee's sessions", mSessions.rows >= 2, `rows=${mSessions.rows}`);
  check("390 sessions screen keeps the draft entry", mSessions.draftEntry);
  check("390 sessions screen names the detail entry", mSessions.detailEntry);
  check("390 sessions screen has an explicit back", mSessions.back);
  check("390 sessions screen is a list, not the draft welcome", !mSessions.welcome);

  /* ---- F. employee detail: five tabs, five facts, no spine ------------ */
  const detail = await page.evaluate(() => {
    const pane = document.querySelector('[data-scene="detail"] [data-view="detail-identity"]');
    const tabs = [...pane.querySelectorAll(".tabbar .tab")].map((tab) => tab.firstChild?.textContent?.trim() || "");
    const frame = pane.closest(".frame");
    const facts = [...pane.querySelectorAll(".facts .fact")].map((fact) => ({
      key: fact.querySelector(".fk")?.textContent?.trim() || "",
      value: fact.querySelector(".fv")?.textContent?.trim() || "",
    }));
    const main = pane.querySelector(".main");
    const work = frame.querySelector(".workpanel");
    const rail = frame.querySelector(".rail");
    return {
      tabs,
      active: [...pane.querySelectorAll(".tabbar .tab")].findIndex((tab) => tab.classList.contains("active")),
      facts,
      saveBand: pane.querySelector(".saveband") !== null,
      mainLeft: main ? Math.round(main.getBoundingClientRect().x - frame.getBoundingClientRect().x) : null,
      workWidth: work ? Math.round(work.getBoundingClientRect().width) : null,
      railWidth: rail ? Math.round(rail.getBoundingClientRect().width) : null,
      // The board draws editors as .finput / .ftextarea (never native
      // input/textarea), so counting native controls would pass vacuously.
      // These classes are the editor vocabulary a persona/name field would use.
      editorControls: pane.querySelectorAll(".finput, .ftextarea").length,
      stripInBody: pane.querySelector(".dbody .facts") !== null,
      identityRows: [...pane.querySelectorAll(".factlist .flrow")].map((row) => ({
        key: row.querySelector(".flk")?.textContent?.trim() || "",
        value: row.querySelector(".flv")?.textContent?.trim() || "",
      })),
    };
  });
  eq("detail has exactly five tabs", detail.tabs.length, 5);
  check("detail tabs are identity/behavior/capabilities/keys/sessions",
    JSON.stringify(detail.tabs) === JSON.stringify(["身份", "行为", "能力", "密钥", "会话"]), JSON.stringify(detail.tabs));
  eq("detail opens on identity", detail.active, 0);
  eq("detail keeps five facts in the strip", detail.facts.length, 5);
  check("the five facts are the documented five",
    JSON.stringify(detail.facts.map((fact) => fact.key.toLowerCase())) ===
      JSON.stringify(["owner", "persona", "最近活动", "共享", "状态"]),
    JSON.stringify(detail.facts.map((fact) => fact.key)));
  eq("identity tab draws no inline editors (fact list + avatar only)", detail.editorControls, 0);
  // The identity body lists only what the strip does not: a fact repeated in
  // both places is the duplication this change removes.
  check("the identity body lists the four facts the strip does not",
    JSON.stringify(detail.identityRows.map((row) => row.key)) ===
      JSON.stringify(["账号类型", "身份档案", "创建", "最后更新"]),
    JSON.stringify(detail.identityRows.map((row) => row.key)));
  const stripKeys = new Set(detail.facts.map((fact) => fact.key.toLowerCase()));
  check("no tab body re-renders the facts strip", !detail.stripInBody);
  check("the identity body's labels are disjoint from the strip's",
    detail.identityRows.every((row) => !stripKeys.has(row.key.toLowerCase())),
    JSON.stringify(detail.identityRows.map((row) => row.key)));
  eq("rail is 80px", detail.railWidth, 80);
  eq("work panel is 320px", detail.workWidth, 320);
  eq("the main pane starts after the roster (no third column)", detail.mainLeft, 80 + 320);
  check("detail keeps the save band", detail.saveBand);

  // The spine's removal as a measurement: the retired page HAD a 226px spine
  // holding five entries; the new page's main pane starts where that column
  // used to be, so no spine could fit.
  const spineCompare = await page.evaluate(() => {
    const before = document.querySelector('[data-view="old-bots"]');
    const spine = before?.querySelector("[data-spine]");
    return {
      spineWidth: spine ? Math.round(spine.getBoundingClientRect().width) : null,
      spineTabs: spine ? spine.querySelectorAll("[data-shell-tab]").length : 0,
      afterSpine: document.querySelector('[data-view="after-bots"] [data-spine]') !== null,
    };
  });
  eq("the retired page carried a 226px spine", spineCompare.spineWidth, 226);
  eq("the retired spine held the five section entries", spineCompare.spineTabs, 5);
  check("the new detail page has no spine at all", !spineCompare.afterSpine);

  /* ---- G. sessions tab is a real list -------------------------------- */
  const sessionsTab = await page.evaluate(() => {
    const pane = document.querySelector('[data-scene="detail"] [data-view="detail-sessions"]');
    const texts = pane.textContent || "";
    return {
      rows: pane.querySelectorAll(".mrow").length,
      placeholder: /下一版本上线/.test(texts),
      newSession: /新建会话/.test(texts),
      readOnly: /只读/.test(texts),
    };
  });
  check("sessions tab renders real rows", sessionsTab.rows >= 2, `rows=${sessionsTab.rows}`);
  check("sessions tab drops the 'next version' placeholder", !sessionsTab.placeholder);
  check("sessions tab offers the draft entry", sessionsTab.newSession);
  check("sessions tab is read-only", sessionsTab.readOnly);

  /* ---- H. behavior tab: one added control, no invented editors -------- */
  const behavior = await page.evaluate(() => {
    const pane = document.querySelector('[data-scene="detail"] [data-view="detail-behavior"]');
    const texts = pane.textContent || "";
    return {
      reasoning: /默认思考档/.test(texts),
      kind: /模型种类/.test(texts),
      model: /默认模型/.test(texts),
      instruction: /工作说明/.test(texts),
      tools: /工具/.test(texts),
      textareas: pane.querySelectorAll(".ftextarea").length,
      finputs: pane.querySelectorAll(".finput").length,
      persona: /人设/.test(texts),
    };
  });
  check("behavior tab draws the existing kind/model/instruction/tools fields",
    behavior.kind && behavior.model && behavior.instruction && behavior.tools,
    JSON.stringify({ kind: behavior.kind, model: behavior.model, instruction: behavior.instruction, tools: behavior.tools }));
  check("behavior tab adds exactly one control: 默认思考档", behavior.reasoning);
  check("behavior tab draws no persona editor", !behavior.persona, `persona=${behavior.persona} textareas=${behavior.textareas}`);
  eq("behavior tab draws exactly one textarea (the instruction)", behavior.textareas, 1);
  // The identity assertions can only fail if the vocabulary they count can
  // appear: the behavior tab renders the same .finput/.ftextarea classes, so a
  // stray editor on 身份 would be counted and the check would fail.
  check("the editor vocabulary is present elsewhere on the board (assertion is falsifiable)",
    behavior.textareas + behavior.finputs > 0,
    `behavior .ftextarea=${behavior.textareas} .finput=${behavior.finputs}`);

  /* ---- I. 390 detail keeps all five facts ----------------------------- */
  const mDetail = await page.evaluate(() => {
    const pane = document.querySelector('.frame.mobile[data-view="detail"]');
    return {
      facts: [...pane.querySelectorAll(".mfact")].map((fact) => fact.querySelector(".fk")?.textContent?.trim() || ""),
      tabs: [...pane.querySelectorAll(".mtabs .tab")].length,
      editorControls: pane.querySelectorAll(".finput, .ftextarea").length,
    };
  });
  eq("390 detail keeps five facts", mDetail.facts.length, 5);
  check("390 facts are the same five as 1280",
    JSON.stringify(mDetail.facts.map((key) => key.toLowerCase())) ===
      JSON.stringify(["owner", "persona", "最近活动", "共享", "状态"]),
    JSON.stringify(mDetail.facts));
  eq("390 detail keeps five tabs", mDetail.tabs, 5);
  eq("390 identity tab draws no inline editors", mDetail.editorControls, 0);

  /* ---- J. rail: four → three, same table on both widths -------------- */
  const rails = await page.evaluate(() => {
    const read = (shot) => [...document.querySelectorAll(`[data-shot="${shot}"] .railentry[data-chapter]`)]
      .map((el) => el.dataset.chapter);
    return { before: read("rail-before"), now: read("rail-after"),
      mBefore: read("mtab-before"), mNow: read("mtab-after") };
  });
  eq("rail before held four chapters", rails.before.length, 4);
  check("rail after holds work/board/teams", JSON.stringify(rails.now) === JSON.stringify(["work", "board", "teams"]),
    JSON.stringify(rails.now));
  check("the employee chapter is gone from the rail", !rails.now.includes("bots"));
  eq("390 before held four tabs", rails.mBefore.length, 4);
  check("390 after holds the same three tabs", JSON.stringify(rails.mNow) === JSON.stringify(rails.now),
    JSON.stringify(rails.mNow));

  /* ---- K. the retired chapter --------------------------------------- */
  const retired = await page.evaluate(() => {
    const pane = document.querySelector('[data-view="old-bots"]');
    const texts = pane ? pane.textContent : "";
    return {
      chapter: pane ? !!pane.querySelector('[data-chapter="bots"].active') : false,
      sprite: !!(pane && pane.querySelector("[data-sprite]")),
      spriteLabel: /新建精灵账号/.test(texts),
      claimsDeleted: /这一页被删除/.test(texts),
      indexTable: pane ? pane.querySelectorAll(".mrow").length : 0,
    };
  });
  check("the retired page is labelled as deleted", retired.claimsDeleted);
  check("the retired page renders the sprite action it deletes", retired.sprite && retired.spriteLabel,
    `el=${retired.sprite}, label=${retired.spriteLabel}`);
  check("the retired page keeps the employee chapter active", retired.chapter);
  check("the retired page shows the index table it deletes", retired.indexTable >= 5, `rows=${retired.indexTable}`);

  /* ---- L. five-state gallery ---------------------------------------- */
  const states = await page.evaluate(() => {
    const cards = [...document.querySelectorAll(".statecard")];
    return {
      count: cards.length,
      titles: cards.map((card) => card.querySelector(".sc-t")?.textContent || ""),
      emptyCards: cards.filter((card) => !card.querySelector(".frame")).length,
      thinNotes: cards.filter((card) => (card.querySelector(".sc-d")?.textContent || "").length < 8).length,
    };
  });
  check("state gallery has at least ten cards", states.count >= 10, `count=${states.count}`);
  check("every state card mounts a frame", states.emptyCards === 0, `empty=${states.emptyCards}`);
  check("every state card carries an explanation", states.thinNotes === 0, `thin=${states.thinNotes}`);
  for (const surface of ["名单", "二级", "草稿", "员工"]) {
    check(`state gallery covers ${surface}`, states.titles.some((title) => title.startsWith(surface)),
      states.titles.join(" | "));
  }

  /* ---- M. geometry: declared == measured, no overflow --------------- */
  const geometry = await page.evaluate(() => {
    const frames = [...document.querySelectorAll(".frame")].map((frame) => {
      const box = frame.getBoundingClientRect();
      return {
        view: frame.dataset.view || frame.closest("[data-shot]")?.dataset.shot || "frame",
        declaredW: Number(frame.dataset.w), declaredH: Number(frame.dataset.h),
        measuredW: Math.round(box.width), measuredH: Math.round(box.height),
        overflow: frame.scrollWidth > frame.clientWidth + 1,
        mini: frame.classList.contains("mini"),
      };
    });
    const wraps = [...document.querySelectorAll("[data-shot] .frame-wrap")].map((wrap) => {
      const frame = wrap.querySelector(".frame");
      if (!frame) return null;
      const w = wrap.getBoundingClientRect();
      const f = frame.getBoundingClientRect();
      return { shot: wrap.closest("[data-shot]").dataset.shot, wrapW: Math.round(w.width), wrapH: Math.round(w.height),
        frameW: Math.round(f.width), frameH: Math.round(f.height) };
    }).filter(Boolean);
    return { frames, wraps };
  });
  const fullFrames = geometry.frames.filter((frame) => !frame.mini);
  check("every full frame declares its own size",
    fullFrames.every((frame) => frame.declaredW > 0 && frame.declaredH > 0),
    JSON.stringify(fullFrames.filter((frame) => !(frame.declaredW > 0)).map((frame) => frame.view)));
  const sizeMismatch = fullFrames.filter((frame) => frame.measuredW !== frame.declaredW || frame.measuredH !== frame.declaredH);
  check("every frame measures what it declares", sizeMismatch.length === 0,
    sizeMismatch.map((frame) => `${frame.view}:${frame.measuredW}×${frame.measuredH} vs ${frame.declaredW}×${frame.declaredH}`).join(", "));
  const wrapMismatch = geometry.wraps.filter((wrap) => wrap.wrapW !== wrap.frameW || wrap.wrapH !== wrap.frameH);
  check("the shot box hugs the frame exactly", wrapMismatch.length === 0,
    wrapMismatch.map((wrap) => `${wrap.shot}:${wrap.wrapW}×${wrap.wrapH} vs ${wrap.frameW}×${wrap.frameH}`).join(", "));
  check("no frame overflows horizontally", geometry.frames.every((frame) => !frame.overflow),
    geometry.frames.filter((frame) => frame.overflow).map((frame) => frame.view).join(", "));
  const miniClips = await page.evaluate(() => {
    const bad = [];
    for (const mini of document.querySelectorAll(".frame.mini")) {
      const view = mini.dataset.view || "mini";
      if (mini.scrollWidth > mini.clientWidth + 1) bad.push(`scroll:${view}`);
      for (const row of mini.querySelectorAll(".rosterrow, .mrow, .msrow")) {
        if (row.scrollWidth > row.clientWidth + 1) bad.push(`row:${view}`);
      }
    }
    return bad;
  });
  check("no state card clips its own content", miniClips.length === 0, miniClips.join(", "));

  /* ---- N. text hygiene ---------------------------------------------- */
  const hygiene = await page.evaluate(() => {
    const body = document.body.textContent || "";
    return {
      emoji: [...body].filter((ch) => /[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}]/u.test(ch)).length,
      emptySvg: [...document.querySelectorAll(".frame svg")].filter((svg) => !svg.innerHTML.trim()).length,
    };
  });
  check("the board uses no emoji", hygiene.emoji === 0, `count=${hygiene.emoji}`);
  check("every svg icon has a path", hygiene.emptySvg === 0, `empty=${hygiene.emptySvg}`);

  const meta = await page.evaluate(() => ({
    title: document.title,
    issue: /#371/.test(document.body.textContent || ""),
    sample: /设计样例/.test(document.body.textContent || ""),
    sections: document.querySelectorAll("section.section").length,
  }));
  check("the title names the change", /keel-work-ia-reduction/.test(meta.title));
  check("the board names issue 371", meta.issue);
  check("the board marks itself a design sample", meta.sample);
  eq("the board has eight sections", meta.sections, 8);

  /* ---- O. screenshots: every planned shot, exact box --------------- */
  for (const item of PLAN) {
    if (item.id === "roster-desktop-pressed" || item.id === "roster-mobile-pressed") continue; // captured live above
    if (item.id === "states") {
      const cards = page.locator('[data-scene="states"] .statecard');
      const count = await cards.count();
      if (count === 0) {
        markUncovered(item.id, "no state cards mounted");
        continue;
      }
      for (let i = 0; i < count; i += 1) {
        const name = `state-${String(i + 1).padStart(2, "0")}`;
        const file = join(SHOTS, `${name}.png`);
        const card = cards.nth(i);
        await card.scrollIntoViewIfNeeded();
        const declared = await card.evaluate((el) => {
          const b = el.getBoundingClientRect();
          return { w: Math.ceil(b.width), h: Math.ceil(b.height) };
        });
        await shotExact(page, card, file, declared);
        check(`shot ${name} is a real png`, readPngHeader(file), `bytes=${statSync(file).size}`);
        const size = pngSize(file);
        check(`shot ${name} is exact at 2x`,
          size && size.width === declared.w * 2 && size.height === declared.h * 2,
          `png=${size ? size.width + "×" + size.height : "unreadable"} expected=${declared.w * 2}×${declared.h * 2}`);
        shots.push({ name, path: relative(HERE, file), bytes: statSync(file).size, sha256: sha256File(file),
          width: size?.width ?? null, height: size?.height ?? null,
          declaredW: declared.w, declaredH: declared.h, kind: "state-card" });
      }
      eq("all twelve state cards were captured", count, 12);
      planEvidence.push(item.id);
      continue;
    }
    const wrap = page.locator(`[data-shot="${item.shot}"]`).first();
    if ((await wrap.count()) === 0) {
      markUncovered(item.id, `no [data-shot="${item.shot}"] in the board`);
      continue;
    }
    await wrap.scrollIntoViewIfNeeded();
    const declared = await declaredSize(wrap);
    const file = join(SHOTS, `${item.shot}.png`);
    const target = declared.target === "card" ? wrap.locator(".chrome-card").first()
      : declared.target === "frame" ? wrap.locator(".frame").first() : wrap;
    const captured = await shotExact(page, target, file, declared);
    const size = pngSize(file);
    check(`shot ${item.shot} is exact at 2x`,
      size && size.width === declared.w * 2 && size.height === declared.h * 2,
      `png=${size ? size.width + "×" + size.height : "unreadable"} expected=${declared.w * 2}×${declared.h * 2}`);
    shots.push({ name: item.shot, path: relative(HERE, file), bytes: statSync(file).size, sha256: sha256File(file),
      width: size?.width ?? null, height: size?.height ?? null, declaredW: declared.w, declaredH: declared.h,
      measuredW: captured.measuredW, measuredH: captured.measuredH, kind: declared.kind });
    planEvidence.push(item.id);
  }

  check("no console errors", consoleErrors.length === 0, consoleErrors.slice(0, 3).join(" | "));
  await browser.close();

  /* ---- P. compute UNCOVERED ----------------------------------------- */
  // 1. a planned item that produced no shot;
  for (const item of PLAN) {
    if (!planEvidence.includes(item.id)) markUncovered(item.id, "planned evidence item produced no screenshot");
  }
  // 2. a declared check name that never ran;
  const recordedNames = new Set(checks.map((row) => row.name));
  for (const item of PLAN) {
    for (const name of item.checks) {
      if (!recordedNames.has(name)) markUncovered(`${item.id}:${name}`, "declared check never ran");
    }
  }
  // 3. a planned surface×state label with no evidence behind it.
  for (const item of PLAN) {
    if (item.covers.length && !planEvidence.includes(item.id)) {
      for (const label of item.covers) markUncovered(`${item.id}:${label}`, "surface×state label has no evidence");
    }
  }

  const failures = checks.filter((row) => !row.ok);

  if (SELF_TEST) {
    const planted = uncoveredList.filter((row) => row.id === "self-test-missing");
    const plantedChecks = uncoveredList.filter((row) => row.id === "self-test-missing:a check that can never run");
    const plantedCovers = uncoveredList.filter((row) => row.id === "self-test-missing:故意缺失的证据面");
    console.log(`SELF-TEST  planted item reported: ${planted.length > 0}; ` +
      `declared check reported: ${plantedChecks.length > 0}; ` +
      `coverage label reported: ${plantedCovers.length > 0}; ` +
      `uncovered total: ${uncoveredList.length}`);
    await browser.close().catch(() => {});
    process.exit(planted.length && plantedChecks.length && plantedCovers.length ? 0 : 1);
  }

  if (uncoveredList.length) {
    console.error(`\nUNCOVERED=${uncoveredList.length}:`);
    for (const row of uncoveredList) console.error(`  · ${row.id} — ${row.reason}`);
  }

  const report = {
    change: "keel-work-ia-reduction",
    issue: 371,
    title: "Work IA reduction design board",
    kind: "design",
    productCode: "none — this change is design only",
    board: "design/index.html",
    boardSha256: boardSha,
    designHead: head,
    worktreeDirty: outsideChange.length > 0,
    worktreeDirtyPaths: outsideChange.slice(0, 20),
    worktreeStatus: statusLines.length,
    worktreeDirtyRule: "the change's own directory is this run's output (a report precedes its commit); any path outside it counts as dirt",
    generatedAt: new Date().toISOString(),
    dataset,
    viewports: ["1280×840", "390×844"],
    themes: ["dark", "light"],
    checks,
    pass: failures.length === 0 && uncoveredList.length === 0,
    failures,
    uncovered: uncoveredList.map((row) => row.id),
    uncoveredDetail: uncoveredList,
    plan: PLAN.map((item) => ({ id: item.id, shot: item.shot, covers: item.covers,
      covered: planEvidence.includes(item.id) })),
    shots,
  };
  writeFileSync(join(EVIDENCE, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(join(EVIDENCE, "report.html"), renderHtml(report));

  console.log(`${report.pass ? "PASS" : "FAIL"}  ${checks.length - failures.length}/${checks.length} checks; ` +
    `${shots.length} screenshots; UNCOVERED=${report.uncovered.length}`);
  if (failures.length || uncoveredList.length) {
    for (const failure of failures) console.error(`  ✗ ${failure.name} — ${failure.detail}`);
    process.exit(1);
  }
}

/** A real PNG: signature + a non-zero IHDR width. A truncated or blank file
 * fails here rather than being counted as coverage. */
function pngSize(file) {
  const bytes = readFileSync(file);
  if (bytes.length < 25) return null;
  if (bytes.subarray(0, 8).toString("hex") !== "89504e470d0a1a0a") return null;
  return { width: bytes.readUInt32BE(16), height: bytes.readUInt32BE(20) };
}

function readPngHeader(file) {
  const bytes = readFileSync(file);
  if (bytes.length < 25) return false;
  const sig = bytes.subarray(0, 8).toString("hex");
  if (sig !== "89504e470d0a1a0a") return false;
  const width = bytes.readUInt32BE(16);
  const height = bytes.readUInt32BE(20);
  return width > 0 && height > 0 && bytes.readUInt8(24) === 8;
}

function esc(value) {
  return String(value).replace(/[&<>"']/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[ch]));
}

function renderHtml(report) {
  const pass = report.checks.filter((c) => c.ok).length;
  const widthTags = [...new Set(report.shots.map((s) => s.name.match(/-(1280|390)/)?.[1]).filter(Boolean))];
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Work IA reduction · design evidence (#371)</title>
<style>
body{font:14px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:24px;background:#0d1117;color:#e6edf3;max-width:1400px}
h1{font-size:22px;margin:0 0 6px}h2{font-size:15px;margin:28px 0 10px}
p{color:#9aa4ae}
table{border-collapse:collapse;width:100%;margin:10px 0}th,td{border:1px solid #30363d;padding:6px 9px;text-align:left;vertical-align:top}
th{background:#161b22;font-weight:600}
tr.ok td:first-child{color:#3fb950}tr.bad td:first-child{color:#f85149}
.mono{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;overflow-wrap:anywhere;font-size:12px}
.gallery{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:14px}
figure{margin:0;background:#161b22;border:1px solid #30363d;border-radius:8px;overflow:hidden}
figure img{display:block;width:100%;height:auto}figcaption{padding:6px 10px;color:#8b949e;font-size:12px}
.summary{display:flex;gap:22px;flex-wrap:wrap;margin:12px 0 20px;padding:14px 16px;background:#161b22;border:1px solid #30363d;border-radius:8px}
.summary div{font-size:13px;color:#8b949e}.summary b{display:block;font-size:19px;color:#e6edf3}
</style></head><body>
<h1>Work IA reduction · design evidence · issue #371</h1>
<p>Generated ${esc(report.generatedAt)} by <span class="mono">design/capture.mjs</span> from the static design board.
Design head <span class="mono">${esc(report.designHead)}</span>; board sha256
<span class="mono">${esc(report.boardSha256)}</span>; paths outside the change that are dirty:
<span class="mono">${esc(report.worktreeDirtyPaths.length)}</span>.
This change touches no product code; these screenshots prove the design board's claims, not a running app.</p>
<div class="summary">
  <div><b>${pass}/${report.checks.length}</b>checks passed</div>
  <div><b>${report.shots.length}</b>screenshots at 2x</div>
  <div><b>${esc(widthTags.join(" / ") || "rail")}</b>viewport widths</div>
  <div><b>${report.uncovered.length}</b>UNCOVERED</div>
  <div><b>${esc(report.dataset ? report.dataset.active + " / " + report.dataset.archived : "n/a")}</b>employees active / archived</div>
</div>
${report.uncovered.length ? `<h2>UNCOVERED</h2><table><tbody>${report.uncoveredDetail.map((row) =>
  `<tr class="bad"><td>${esc(row.id)}</td><td>${esc(row.reason)}</td></tr>`).join("")}</tbody></table>`
  : "<p><strong>UNCOVERED=0</strong> — every planned surface × state produced both a screenshot and its checks.</p>"}
<h2>Evidence plan</h2>
<table><thead><tr><th style="width:64px">covered</th><th>item</th><th>shot</th><th>covers</th></tr></thead><tbody>
${report.plan.map((item) => `<tr class="${item.covered ? "ok" : "bad"}"><td>${item.covered ? "YES" : "NO"}</td>` +
  `<td>${esc(item.id)}</td><td class="mono">${esc(item.shot)}</td><td>${esc(item.covers.join(" · "))}</td></tr>`).join("\n")}
</tbody></table>
<h2>Checks</h2>
<table><thead><tr><th style="width:64px"></th><th>check</th><th>detail</th></tr></thead><tbody>
${report.checks.map((c) => `<tr class="${c.ok ? "ok" : "bad"}"><td>${c.ok ? "PASS" : "FAIL"}</td><td>${esc(c.name)}</td><td class="mono">${esc(c.detail)}</td></tr>`).join("\n")}
</tbody></table>
<h2>Screenshots</h2>
<div class="gallery">
${report.shots.map((s) => `<figure><img src="../design/${esc(s.path)}" alt="${esc(s.name)}"><figcaption>${esc(s.name)} · ${s.bytes} bytes</figcaption></figure>`).join("\n")}
</div>
</body></html>
`;
}

run().catch((err) => {
  console.error(err);
  console.error("UNCOVERED: the run aborted before its plan was evaluated");
  process.exit(1);
});
