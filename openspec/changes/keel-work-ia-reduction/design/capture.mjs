#!/usr/bin/env node
// Screenshot + assertion capture for the keel-work-ia-reduction design board.
//
// It drives design/index.html in headless Chrome, asserts the IA decisions the
// board claims (roster first level is every employee, the draft page makes no
// session, the detail has the five top tabs and no spine, the rail has three
// chapters, the retired chapter is gone, no horizontal overflow anywhere), takes
// every frame's screenshot at 2x, and writes report.json + report.html bound to
// the design commit.
//
// This is design evidence: it reads a static design board. It makes no claim
// about product code, which this change does not touch.
//
// Usage:
//   PLAYWRIGHT_MODULE=/path/to/playwright-core \
//   CHROMIUM_PATH="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
//   node openspec/changes/keel-work-ia-reduction/design/capture.mjs
//
// Environment:
//   PLAYWRIGHT_MODULE  playwright / playwright-core module path (default: resolve "playwright-core")
//   CHROMIUM_PATH      Chrome/Chromium binary (default: the macOS Google Chrome path)

import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join, relative, resolve } from "node:path";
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
/** The change's own directory. A report is generated before its commit, so
 * every file under it is "new" in `git status`; that is the change, not dirt.
 * Everything outside it must be clean — a stray edit elsewhere is the one
 * thing this flag has to catch. */
const CHANGE_DIR = "openspec/changes/keel-work-ia-reduction/";
const statusLines = git(["status", "--porcelain"]).split("\n").filter((line) => line.trim() !== "");
const statusPaths = statusLines.map((line) => line.slice(3).trim());
const outsideChange = statusPaths.filter((path) => !path.startsWith(CHANGE_DIR));
const boardSha = sha256File(BOARD);

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const checks = [];
const shots = [];
function check(name, ok, detail = "") {
  checks.push({ name, ok: !!ok, detail });
  if (!ok) console.error(`FAIL  ${name}${detail ? " — " + detail : ""}`);
}
function eq(name, actual, expected) {
  check(name, Object.is(actual, expected), `expected ${JSON.stringify(expected)}, got ${JSON.stringify(actual)}`);
}
function noOverflow(name, el) {
  check(name, !!el && el.scrollWidth <= el.clientWidth, el ? `${el.scrollWidth}/${el.clientWidth}` : "missing");
}

/** Every frame is captured; a frame with no data-shot is a board bug, because
 * the report's coverage table is built from these names. */
const EXPECTED_SHOTS = [
  "roster-1280-dark", "roster-1280-light", "roster-390-dark", "roster-390-light",
  "draft-1280-dark", "draft-1280-light", "draft-390-dark", "draft-390-light",
  "sessions-390-dark", "sessions-390-light",
  "detail-1280-dark-identity", "detail-1280-light-identity",
  "detail-1280-dark-behavior", "detail-1280-light-behavior",
  "detail-1280-dark-capabilities", "detail-1280-dark-keys", "detail-1280-dark-sessions",
  "detail-1280-light-sessions", "detail-390-dark", "detail-390-light",
  "before-1280-dark", "after-1280-dark", "before-1280-light", "after-1280-light",
  "rail-before", "rail-after", "mtab-before", "mtab-after"
];

async function run() {
  const browser = await chromium.launch({ executablePath: CHROME, headless: true });
  const page = await browser.newPage({ viewport: { width: 1500, height: 1000 }, deviceScaleFactor: 2 });
  const consoleErrors = [];
  page.on("pageerror", (err) => consoleErrors.push(`pageerror: ${typeof err === "object" && err && "stack" in err ? err.stack : String(err)}`));
  page.on("console", (msg) => { if (msg.type() === "error") consoleErrors.push(`console: ${msg.text()}`); });

  await page.goto(pathToFileURL(BOARD).href);
  await page.waitForSelector('[data-scene="roster"] .frame');
  await page.waitForSelector('[data-scene="draft"] .frame');
  await page.waitForSelector('[data-scene="detail"] .frame');
  await sleep(200);

  // ---- assertion 1: the roster's first level is the employee index -----
  const roster = await page.evaluate(() => {
    const panel = document.querySelector('[data-scene="roster"] [data-view="roster"]');
    const rows = [...panel.querySelectorAll(".rosterrow")].map((row) => ({
      name: row.querySelector(".rname")?.textContent || "",
      meta: row.querySelector(".rstate")?.textContent || "",
      selected: row.classList.contains("sel"),
    }));
    const second = panel.querySelector(".group .srow");
    return {
      rows,
      secondTitle: second?.querySelector(".stitle")?.textContent || "",
      groupCount: panel.querySelectorAll(".group").length,
      zeroSessions: rows.filter((row) => row.meta.includes("还没有会话")).length,
      emptyGroupNote: panel.querySelector(".emptygroup")?.textContent || "",
      noSession: panel.querySelector(".emptygroup") !== null,
    };
  });
  check("roster lists every employee", roster.rows.length === 5, `rows=${roster.rows.length}`);
  check("roster includes employees with zero sessions", roster.zeroSessions >= 1, `zero=${roster.zeroSessions}`);
  check("roster row with zero sessions says so", roster.rows.some((row) => row.meta === "还没有会话"), JSON.stringify(roster.rows.map((r) => r.math ?? r.meta)));
  check("selected employee expands its own session group", roster.groupCount === 1 && !!roster.secondTitle, `groups=${roster.groupCount}, second="${roster.secondTitle}"`);
  check("second level is a session row, not an employee row", /退款|物流/.test(roster.secondTitle), roster.secondTitle);

  // ---- assertion 1b: 390 list has two targets per row, no expansion -----
  const mobileRows = await page.evaluate(() => {
    const list = document.querySelector('.frame.mobile[data-view="roster"]');
    const shells = [...list.querySelectorAll(".mrow-shell")];
    const first = shells[0];
    const body = first?.querySelector(".mrow-body");
    const chev = first?.querySelector(".mchev");
    return {
      rows: shells.length,
      bodyWidth: body ? Math.round(body.getBoundingClientRect().width) : 0,
      chev: chev ? { w: Math.round(chev.getBoundingClientRect().width), h: Math.round(chev.getBoundingClientRect().height) } : null,
      buttonsPerRow: first ? first.querySelectorAll("button").length : 0,
      expandedGroups: list.querySelectorAll(".msrows").length,
    };
  });
  eq("390 list has one row per employee", mobileRows.rows, 5);
  eq("390 row carries exactly two controls", mobileRows.buttonsPerRow, 2);
  check("390 row body opens the draft", mobileRows.bodyWidth > 250, `body=${mobileRows.bodyWidth}`);
  check("390 chevron clears the 44px touch floor", mobileRows.chev && mobileRows.chev.w >= 44 && mobileRows.chev.h >= 44,
    JSON.stringify(mobileRows.chev));
  eq("390 list does not expand into a second list", mobileRows.expandedGroups, 0);

  // ---- assertion 2: the draft page creates nothing ---------------------
  const draft = await page.evaluate(() => {
    const pane = document.querySelector('[data-scene="draft"] [data-view="draft"]');
    const texts = pane.textContent || "";
    return {
      hasSentences: /会话会在你发出第一条消息时创建/.test(texts),
      composer: pane.querySelector(".composer .cbox") !== null,
      sendButton: pane.querySelector(".sendbtn") !== null,
      detailLink: /员工详情/.test(texts),
      welcome: /从一件事开始/.test(texts),
      noSessionRow: pane.querySelector(".timeline .bubble-me") === null,
      sessionIdMentions: (texts.match(/session [0-9a-f]{4}/g) || []).length,
      draftChip: /尚未创建会话/.test(texts),
    };
  });
  check("draft page states the creation rule", draft.hasSentences);
  check("draft page owns a real composer", draft.composer && draft.sendButton);
  check("draft page exposes the employee-detail link", draft.detailLink);
  check("draft page keeps the editorial welcome", draft.welcome);
  check("draft page has no transcript (nothing exists yet)", draft.noSessionRow);
  check("draft page names no session id", draft.sessionIdMentions === 0, `mentions=${draft.sessionIdMentions}`);
  check("draft page marks itself a draft", draft.draftChip);

  // ---- assertion 2b: the 390 sessions screen is a real list ------------
  const mSessions = await page.evaluate(() => {
    const pane = document.querySelector('.frame.mobile[data-view="sessions"]');
    const texts = pane?.textContent || "";
    return {
      rows: pane ? pane.querySelectorAll(".msrow").length : 0,
      draftEntry: /新建会话/.test(texts),
      detailEntry: /查看员工详情/.test(texts),
      back: pane?.querySelector(".mback .bt") !== null,
      noWelcome: !/从一件事开始/.test(texts),
    };
  });
  check("390 sessions screen lists the employee's sessions", mSessions.rows >= 2, `rows=${mSessions.rows}`);
  check("390 sessions screen keeps the draft entry", mSessions.draftEntry);
  check("390 sessions screen names the detail entry", mSessions.detailEntry);
  check("390 sessions screen has an explicit back", mSessions.back);
  check("390 sessions screen is a list, not the draft welcome", mSessions.noWelcome);

  // ---- assertion 3: the detail has five top tabs and no spine ----------
  const detail = await page.evaluate(() => {
    const pane = document.querySelector('[data-scene="detail"] [data-view="detail-identity"]');
    const tabs = [...pane.querySelectorAll(".tabbar .tab")].map((tab) => tab.firstChild?.textContent?.trim() || "");
    const store = document.querySelector('[data-scene="detail"] .frame');
    return {
      tabs,
      tabCount: tabs.length,
      active: tabs.length ? [...pane.querySelectorAll(".tabbar .tab")].findIndex((t) => t.classList.contains("active")) : -1,
      facts: pane.querySelectorAll(".facts .fact").length,
      hasSpine: pane.querySelector(".spine, [data-spine]") !== null,
      saveBand: pane.querySelector(".saveband") !== null,
      railWidth: store ? store.querySelector(".rail")?.getBoundingClientRect().width : null,
      workPanelWidth: store ? store.querySelector(".workpanel")?.getBoundingClientRect().width : null,
    };
  });
  eq("detail has exactly five tabs", detail.tabCount, 5);
  check("detail tabs are identity/behavior/capabilities/keys/sessions",
    JSON.stringify(detail.tabs) === JSON.stringify(["身份", "行为", "能力", "密钥", "会话"]), JSON.stringify(detail.tabs));
  eq("detail opens on identity", detail.active, 0);
  eq("detail keeps five facts in the strip", detail.facts, 5);
  check("detail has no left/bottom narrow spine", !detail.hasSpine);

  // The spine is not "nowhere" — it existed and was 226px wide. Proving the
  // removal means measuring both sides, not only asserting an absence.
  const spineCompare = await page.evaluate(() => {
    const before = document.querySelector('[data-view="old-bots"] [data-spine]');
    const after = document.querySelector('[data-view="after-bots"] [data-spine]');
    return {
      beforeWidth: before ? Math.round(before.getBoundingClientRect().width) : null,
      afterExists: after !== null,
      beforeTabs: before ? before.querySelectorAll("[data-shell-tab]").length : 0,
    };
  });
  eq("the retired page carried a 226px spine", spineCompare.beforeWidth, 226);
  check("the new detail page has no spine at all", !spineCompare.afterExists);
  check("detail keeps the save band", detail.saveBand);
  eq("rail is 80px", Math.round(detail.railWidth), 80);
  eq("work panel is 320px", Math.round(detail.workPanelWidth), 320);

  // ---- assertion 4: the sessions tab is a real list ---------------------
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

  // ---- assertion 5: the rail has three chapters ------------------------
  const rails = await page.evaluate(() => {
    const now = [...document.querySelectorAll('[data-shot="rail-after"] .railentry[data-chapter]')]
      .map((el) => el.dataset.chapter);
    const before = [...document.querySelectorAll('[data-shot="rail-before"] .railentry[data-chapter]')]
      .map((el) => el.dataset.chapter);
    const mNow = [...document.querySelectorAll('[data-shot="mtab-after"] .railentry[data-chapter]')]
      .map((el) => el.dataset.chapter);
    const mBefore = [...document.querySelectorAll('[data-shot="mtab-before"] .railentry[data-chapter]')]
      .map((el) => el.dataset.chapter);
    return { now, before, mNow, mBefore };
  });
  check("rail before held four chapters", rails.before.length === 4, JSON.stringify(rails.before));
  check("rail after holds work/board/teams", JSON.stringify(rails.now) === JSON.stringify(["work", "board", "teams"]), JSON.stringify(rails.now));
  check("the employee chapter is gone from the rail", !rails.now.includes("bots"));
  check("390 before held four tabs", rails.mBefore.length === 4, JSON.stringify(rails.mBefore));
  check("390 after holds the same three tabs", JSON.stringify(rails.mNow) === JSON.stringify(rails.now), JSON.stringify(rails.mNow));

  // ---- assertion 6: the retired chapter is named as retired ------------
  const retired = await page.evaluate(() => {
    const pane = document.querySelector('[data-view="old-bots"]');
    const texts = pane ? pane.textContent : "";
    return {
      chapter: pane ? !!pane.querySelector('[data-chapter="bots"].active') : false,
      spine: pane ? pane.querySelectorAll(".rail").length : 0,
      sprite: !!(pane && pane.querySelector("[data-sprite]")),
      spriteLabel: /新建精灵账号/.test(texts),
      claimsDeleted: /这一页被删除/.test(texts),
      indexTable: pane ? pane.querySelectorAll(".mrow").length : 0,
    };
  });
  check("the retired page is labelled as deleted", retired.claimsDeleted);
  check("the retired page renders the sprite action it deletes", retired.sprite && retired.spriteLabel, `el=${retired.sprite}, label=${retired.spriteLabel}`);
  check("the retired page keeps the employee chapter active", retired.chapter);
  check("the retired page shows the index table it deletes", retired.indexTable >= 5, `rows=${retired.indexTable}`);

  // ---- assertion 7: the five-state gallery covers four surfaces --------
  const states = await page.evaluate(() => {
    const cards = [...document.querySelectorAll(".statecard")];
    return {
      count: cards.length,
      titles: cards.map((card) => card.querySelector(".sc-t")?.textContent || ""),
      emptyCards: cards.filter((card) => !card.querySelector(".frame")).length,
      notes: cards.filter((card) => (card.querySelector(".sc-d")?.textContent || "").length < 8).length,
    };
  });
  check("state gallery has at least ten cards", states.count >= 10, `count=${states.count}`);
  check("every state card mounts a frame", states.emptyCards === 0, `empty=${states.emptyCards}`);
  check("every state card carries an explanation", states.notes === 0, `thin=${states.notes}`);
  for (const surface of ["名单", "二级", "草稿", "员工"]) {
    check(`state gallery covers ${surface}`, states.titles.some((title) => title.startsWith(surface)), states.titles.join(" | "));
  }

  // ---- assertion 8: no horizontal overflow at any frame ---------------
  const overflows = await page.evaluate(() => {
    const bad = [];
    for (const frame of document.querySelectorAll(".frame")) {
      const id = frame.dataset.view || frame.closest("[data-shot]")?.dataset.shot || "frame";
      if (frame.scrollWidth > frame.clientWidth + 1) bad.push(`${id}:${frame.scrollWidth}/${frame.clientWidth}`);
    }
    for (const tabbar of document.querySelectorAll(".tabbar, .mtabs")) {
      if (tabbar.scrollWidth > tabbar.clientWidth + 1) {
        bad.push(`tabs:${tabbar.scrollWidth}/${tabbar.clientWidth}`);
      }
    }
    return bad;
  });
  check("no frame overflows horizontally", overflows.length === 0, overflows.join(", "));

  // A mini frame clips its own content by design (it is a crop), so the check
  // is not "no overflow" but "nothing important is cut": no horizontal scroll
  // inside a card's frame and no text box narrower than its own glyph run.
  const miniClips = await page.evaluate(() => {
    const bad = [];
    for (const mini of document.querySelectorAll(".frame.mini")) {
      const view = mini.dataset.view || "mini";
      if (mini.scrollWidth > mini.clientWidth + 1) bad.push(`scroll:${view}:${mini.scrollWidth}/${mini.clientWidth}`);
      for (const row of mini.querySelectorAll(".rosterrow, .mrow, .msrow")) {
        if (row.scrollWidth > row.clientWidth + 1) bad.push(`row:${view}:${row.scrollWidth}/${row.clientWidth}`);
      }
    }
    return bad;
  });
  check("no state card clips its own content", miniClips.length === 0, miniClips.join(", "));

  // ---- assertion 9: no emoji, no missing icon -------------------------
  const textHygiene = await page.evaluate(() => {
    const body = document.body.textContent || "";
    const emoji = [...body].filter((ch) => /[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}]/u.test(ch));
    const emptySvg = [...document.querySelectorAll(".frame svg")].filter((svg) => !svg.innerHTML.trim()).length;
    return { emoji: emoji.length, emptySvg };
  });
  check("the board uses no emoji", textHygiene.emoji === 0, `count=${textHygiene.emoji}`);
  check("every svg icon has a path", textHygiene.emptySvg === 0, `empty=${textHygiene.emptySvg}`);

  // ---- assertion 10: the doc header names the change and the issue ----
  const docMeta = await page.evaluate(() => ({
    title: document.title,
    change: /keel-work-ia-reduction/.test(document.body.textContent || ""),
    issue: /#371/.test(document.body.textContent || ""),
    designSample: /设计样例/.test(document.body.textContent || ""),
    sections: document.querySelectorAll("section.section").length,
  }));
  check("the title names the change", /keel-work-ia-reduction/.test(docMeta.title));
  check("the board names issue 371", docMeta.issue);
  check("the board marks itself a design sample", docMeta.designSample);
  check("the board has eight sections", docMeta.sections === 8, `sections=${docMeta.sections}`);

  // ---- screenshots: every declared frame, 2x -------------------------
  for (const name of EXPECTED_SHOTS) {
    const selector = `[data-shot="${name}"]`;
    const wrap = page.locator(selector).first();
    if ((await wrap.count()) === 0) {
      check(`shot ${name} exists`, false, "no data-shot element");
      continue;
    }
    await wrap.scrollIntoViewIfNeeded();
    await sleep(60);
    const file = join(SHOTS, `${name}.png`);
    await wrap.screenshot({ path: file });
    check(`shot ${name} exists`, true);
    const size = statSync(file).size;
    shots.push({ name, path: relative(HERE, file), bytes: size, sha256: sha256File(file) });
    check(`shot ${name} is a real png`, size > 4000 && readPngHeader(file), `bytes=${size}`);
  }
  check("every shot in the manifest was written", shots.length === EXPECTED_SHOTS.length, `${shots.length}/${EXPECTED_SHOTS.length}`);

  // ---- full-page captures for the reading order ----------------------
  // The twelve five-state cards are the only surfaces without a named frame
  // above (each card is a 560×392 mini frame). Capturing them by index keeps
  // the evidence table one row per surface instead of one row per section.
  const stateCards = page.locator('[data-scene="states"] .statecard');
  const stateCount = await stateCards.count();
  for (let i = 0; i < stateCount; i += 1) {
    const file = join(SHOTS, `state-${String(i + 1).padStart(2, "0")}.png`);
    await stateCards.nth(i).scrollIntoViewIfNeeded();
    await sleep(40);
    await stateCards.nth(i).screenshot({ path: file });
    check(`state card ${i + 1} is a real png`, readPngHeader(file), `bytes=${statSync(file).size}`);
    shots.push({ name: `state-${i + 1}`, path: relative(HERE, file), bytes: statSync(file).size, sha256: sha256File(file) });
  }
  eq("all twelve state cards were captured", stateCount, 12);

  check("no console errors", consoleErrors.length === 0, consoleErrors.slice(0, 3).join(" | "));
  await browser.close();

  const failures = checks.filter((check) => !check.ok);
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
    viewports: ["1280×840", "390×844"],
    themes: ["dark", "light"],
    checks,
    pass: failures.length === 0,
    failures,
    shots,
    uncovered: [],
  };
  writeFileSync(join(EVIDENCE, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(join(EVIDENCE, "report.html"), renderHtml(report));

  console.log(`${failures.length === 0 ? "PASS" : "FAIL"}  ${checks.length - failures.length}/${checks.length} checks; ` +
    `${shots.length} screenshots at ${relative(REPO, SHOTS)}`);
  if (failures.length) {
    for (const failure of failures) console.error(`  ✗ ${failure.name} — ${failure.detail}`);
    process.exit(1);
  }
}

/** A real PNG: signature + a non-zero IHDR width. A truncated or blank file
 * fails here rather than being counted as coverage. */
function readPngHeader(file) {
  const bytes = readFileSync(file);
  if (bytes.length < 24) return false;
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
  const groups = new Map();
  for (const shot of report.shots) {
    const base = shot.name.replace(/-(1280|390)(-|$)/, "-$1·");
    groups.set(shot.name, shot);
  }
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
<span class="mono">${esc(report.boardSha256)}</span>; worktree dirty:
<span class="mono">${esc(report.worktreeDirty)}</span> (paths outside the change:
<span class="mono">${esc(report.worktreeDirtyPaths.length)}</span>).
This change touches no product code; these screenshots prove the design board's claims, not a running app.</p>
<div class="summary">
  <div><b>${pass}/${report.checks.length}</b>checks passed</div>
  <div><b>${report.shots.length}</b>screenshots at 2x</div>
  <div><b>${Array.from(new Set(report.shots.map((s) => s.name.match(/-(1280|390)/)?.[1]).filter(Boolean))).join(" / ") || "rail"}</b>viewport widths</div>
  <div><b>${report.uncovered.length}</b>uncovered</div>
</div>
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
  process.exit(1);
});
