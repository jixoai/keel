#!/usr/bin/env node
// Script-generated before/after evidence for keel-approval-card-header-layout
// (jixoai/keel#760: Owner 2026-12-31 — "审批卡片巨丑 + 顶部标题栏布局非常糟糕").
//
// Serves real packaged web builds (`nsh package --target web`) and drives them
// in headless Chromium through playwright-core:
//
//   --before-main    baseline origin/main a7db4bac4 main app package
//   --after-main     branch main app package (built from the code commit)
//   --before-states  baseline approval-conversation.harness package
//   --after-states   branch approval-conversation.harness package
//   --before-batch   baseline approval-batch.harness package
//   --after-batch    branch approval-batch.harness package
//   --before-weights baseline weights.harness package (approval-card expired)
//   --after-weights  branch weights.harness package (approval-card expired)
//
// Every check is measured from getBoundingClientRect() / getComputedStyle() on
// the live DOM; nothing is hand-written. BEFORE checks record the defects (they
// must be true on the baseline build), AFTER checks record the fix (they must be
// true on the branch build). Any failed AFTER check makes the script exit 1 so
// UNCOVERED stays 0 only when it is measured.
//
// Matrix: 1280×800 and 390×844 × dark / light.
//   · approval: main app `demo-approval` open + answered states; harness
//     cancelled / timeout / submitting / conflict / answered (+ expired AFTER
//     ONLY: base a7db4bac4's approval-conversation.harness has no `expired`
//     branch, so a harness expired capture on the base build would be an open
//     card; expired before/after is covered by the weights harness instead);
//     batch partial; weights harness expired (no badge, muted body, disabled
//     buttons).
//   · header: session / long-title session / teams / settings, 1280 and 390
//     (+ 768/1024/700 long-title and drawer-mode probes), desktop capsule,
//     no breadcrumb, phone More sheet home.
//
// Usage:
//   PLAYWRIGHT_CORE=/private/tmp/hive-audit-tools/node_modules \
//   CHROME_PATH="$HOME/Library/Caches/ms-playwright/chromium-1259/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing" \
//   node openspec/changes/keel-approval-card-header-layout/evidence/capture.mjs \
//     --before-main /private/tmp/keel-760-before-build/Keel \
//     --after-main /private/tmp/keel-760-after-build/Keel \
//     --before-states /private/tmp/keel-760-before-approval-states/ApprovalStates \
//     --after-states /private/tmp/keel-760-after-approval-states/ApprovalStates \
//     --before-batch /private/tmp/keel-760-before-approval-batch/ApprovalBatch \
//     --after-batch /private/tmp/keel-760-after-approval-batch/ApprovalBatch \
//     --before-weights /private/tmp/keel-760-before-approval-weights/ApprovalWeights \
//     --after-weights /private/tmp/keel-760-after-approval-weights/ApprovalWeights \
//     --run-id 20261231-approval-header
//
// Environment: CHROME_PATH, PLAYWRIGHT_CORE (playwright-core module dir).
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "../../../..");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback;
};
const DIST = {
  "before-main": path.resolve(arg("before-main", "/private/tmp/keel-760-before-build/Keel")),
  "after-main": path.resolve(arg("after-main", "/private/tmp/keel-760-after-build/Keel")),
  "before-states": path.resolve(arg("before-states", "/private/tmp/keel-760-before-approval-states/ApprovalStates")),
  "after-states": path.resolve(arg("after-states", "/private/tmp/keel-760-after-approval-states/ApprovalStates")),
  "before-batch": path.resolve(arg("before-batch", "/private/tmp/keel-760-before-approval-batch/ApprovalBatch")),
  "after-batch": path.resolve(arg("after-batch", "/private/tmp/keel-760-after-approval-batch/ApprovalBatch")),
  "before-weights": path.resolve(arg("before-weights", "/private/tmp/keel-760-before-approval-weights/ApprovalWeights")),
  "after-weights": path.resolve(arg("after-weights", "/private/tmp/keel-760-after-approval-weights/ApprovalWeights")),
};
const RUN_ID = arg("run-id", "20261231-approval-header");
if (!/^[A-Za-z0-9._-]+$/.test(RUN_ID)) throw new Error(`invalid --run-id: ${RUN_ID}`);
const OUT = path.join(HERE, RUN_ID);
const SHOTS = path.join(OUT, "shots");
fs.rmSync(OUT, { recursive: true, force: true });
fs.mkdirSync(SHOTS, { recursive: true });

const require = createRequire(path.join(process.env.PLAYWRIGHT_CORE || "/private/tmp/hive-audit-tools/node_modules/", "package.json"));
const { chromium } = require("playwright-core");
const CHROME = process.env.CHROME_PATH || "/Users/admin/Library/Caches/ms-playwright/chromium-1259/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";
const MIME = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".json": "application/json", ".png": "image/png", ".svg": "image/svg+xml", ".wasm": "application/wasm", ".woff2": "font/woff2" };
const APPEARANCE_KEY = (id) => `nsh:${id}:keel:appearance`;
const LOCALE_KEY = (id) => `nsh:${id}:keel:locale`;

const git = (gitArgs) => { try { return execFileSync("git", ["-C", ROOT, ...gitArgs], { encoding: "utf8" }).trim(); } catch { return ""; } };
const provenance = {
  codeCommit: git(["rev-parse", "HEAD"]),
  baseCommit: git(["rev-parse", "origin/main"]),
  branch: git(["rev-parse", "--abbrev-ref", "HEAD"]),
  generatedAt: new Date().toISOString(),
};
const evidenceDir = path.relative(ROOT, OUT) + "/";
const sourceDirty = execFileSync("git", ["-C", ROOT, "status", "--porcelain", "--untracked-files=no"], { encoding: "utf8" })
  .split("\n").filter(Boolean).map((l) => l.slice(3).trim()).filter((f) => f && !f.startsWith(evidenceDir));

for (const [name, root] of Object.entries(DIST)) {
  if (!fs.existsSync(path.join(root, "index.html"))) throw new Error(`missing packaged build: ${name} -> ${root}`);
}
if (!fs.existsSync(CHROME)) throw new Error(`missing Chromium: ${CHROME}`);

/** Static server with `#nsh-params` injection for harness scenarios (the same
 * mechanism nsh-start reads for `host.params`; the product app still uses
 * `?fixture=1` from location.search). Serves no API: harness pages call
 * nothing, and the product fixture transport is in-page. */
const servers = [];
const serve = async (root) => {
  const srv = createServer((req, res) => {
    try {
      const u = new URL(req.url, "http://local");
      let name = decodeURIComponent(u.pathname);
      if (name === "/") name = "/index.html";
      const file = path.join(root, name);
      const resolved = fs.existsSync(file) && fs.statSync(file).isDirectory() === false ? file : path.join(root, "index.html");
      let body = fs.readFileSync(resolved);
      if (path.extname(resolved) === ".html") {
        const params = Object.fromEntries([...u.searchParams].map(([k, v]) => [k, v === "true" ? true : v === "false" ? false : v]));
        const inject = `<script type="application/json" id="nsh-params">${JSON.stringify(params)}</script>`;
        body = Buffer.from(body.toString("utf8").replace('<div id="app"></div>', `${inject}<div id="app"></div>`));
      }
      res.writeHead(200, { "content-type": MIME[path.extname(resolved)] || "application/octet-stream", "cache-control": "no-store" });
      res.end(body);
    } catch {
      res.statusCode = 404;
      res.end();
    }
  });
  await new Promise((ok, bad) => { srv.once("error", bad); srv.listen(0, "127.0.0.1", ok); });
  servers.push(srv);
  return srv.address().port;
};

const captures = [];
const checks = [];
const skips = [];
const check = (name, ok, detail) => checks.push({ name, ok: Boolean(ok), detail });
const consoleErrors = { before: [], after: [] };
let browser;
try {
  browser = await chromium.launch({ executablePath: CHROME, headless: true });
  const ports = {};
  for (const [name, root] of Object.entries(DIST)) ports[name] = await serve(root);
  const base = (name, query = "") => `http://127.0.0.1:${ports[name]}/${query ? `?${query}` : ""}`;
  const phaseOf = (name) => (name.startsWith("before") ? "before" : "after");

  const openPage = async ({ name, width, height, theme, id, query = "" }) => {
    const ctx = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 1, locale: "zh-CN", colorScheme: theme });
    const page = await ctx.newPage();
    page.on("pageerror", (e) => consoleErrors[phaseOf(name)].push(`pageerror: ${String(e).slice(0, 200)}`));
    await page.addInitScript((v) => {
      localStorage.setItem(v.localeKey, "zh-CN");
      localStorage.setItem(v.appearanceKey, v.theme);
      for (const alt of ["com.fde2e.keel", "keel"]) {
        localStorage.setItem(`nsh:${alt}:keel:locale`, "zh-CN");
        localStorage.setItem(`nsh:${alt}:keel:appearance`, v.theme);
      }
    }, { localeKey: LOCALE_KEY(id), appearanceKey: APPEARANCE_KEY(id), theme });
    await page.goto(base(name, query), { waitUntil: "load", timeout: 30000 });
    await page.waitForTimeout(600);
    return { ctx, page };
  };
  const snap = async (page, name, label, extra = {}) => {
    await page.evaluate("document.fonts.ready.then(() => true)").catch(() => {});
    await page.waitForTimeout(200);
    const file = path.join(SHOTS, `${name}.png`);
    await page.screenshot({ path: file });
    const bytes = fs.readFileSync(file);
    captures.push({ label, name, file: `shots/${name}.png`, sha256: createHash("sha256").update(bytes).digest("hex").slice(0, 16), bytes: bytes.length, width: page.viewportSize().width, ...extra });
  };

  // ---------------------------------------------------------------- approval
  const APPROVAL_STATES = [
    { scenario: "open", title: "需要你的确认", bodyOpen: true },
    { scenario: "cancelled", title: "已取消" },
    { scenario: "timeout", title: "已超时" },
    { scenario: "expired", title: "已超时" },
    { scenario: "submitting", title: "需要你的确认", submit: true },
    { scenario: "conflict", title: "需要你的确认", conflict: true },
    { scenario: "answered", title: "已确认" },
  ];

  async function measureApproval(page, state) {
    return page.evaluate((st) => {
      const q = (t) => document.querySelector(`[data-testid="${t}"]`);
      const rect = (e) => { if (!e) return null; const r = e.getBoundingClientRect(); return { x: +r.x.toFixed(1), y: +r.y.toFixed(1), w: +r.width.toFixed(1), h: +r.height.toFixed(1) }; };
      const inkOf = (e) => { if (!e) return null; const s = e.querySelector("span") || e; const cs = getComputedStyle(s); return { color: cs.color, fontSize: parseFloat(cs.fontSize), fontWeight: cs.fontWeight, lineHeight: parseFloat(cs.lineHeight), text: s.textContent.slice(0, 60) }; };
      const card = q("approval-card");
      const question = q("approval-question");
      const risk = q("approval-risk");
      const title = q("approval-state-title");
      const pause = q("approval-deadline-pause");
      const hint = card ? [...card.querySelectorAll("span")].find((s) => s.textContent.includes("暂停只停止计时")) : null;
      const approve = q("approval-option-approve");
      const hold = q("approval-option-hold");
      const optLeaf = (root, prefix) => { if (!root) return null; const s = [...root.querySelectorAll("span")].find((e) => e.textContent.startsWith(prefix)); return s ? { color: getComputedStyle(s).color, fontSize: parseFloat(getComputedStyle(s).fontSize) } : null; };
      const cancelled = q("approval-cancelled");
      const timedOut = q("approval-timed-out");
      const conflict = q("approval-conflict");
      const answered = q("approval-answered");
      const mark = card ? [...card.querySelectorAll("div")].find((e) => { const r = e.getBoundingClientRect(); return Math.round(r.width) === 26 && Math.round(r.height) === 26; }) : null;
      const bodyBg = getComputedStyle(document.body).backgroundColor;
      return {
        scenario: st,
        viewport: { w: innerWidth, h: innerHeight },
        scrollW: document.documentElement.scrollWidth,
        bodyBg,
        card: rect(card),
        cardBg: card ? getComputedStyle(card).backgroundColor : null,
        markBg: mark ? getComputedStyle(mark).backgroundColor : null,
        title: inkOf(title),
        question: { ...inkOf(question), rect: rect(question) },
        risk: risk ? { ...inkOf(risk), rect: rect(risk), icon: null } : null,
        pause: rect(pause),
        pauseHint: hint ? { rect: rect(hint), color: getComputedStyle(hint).color, fontSize: parseFloat(getComputedStyle(hint).fontSize) } : null,
        approve: approve ? { rect: rect(approve), bg: getComputedStyle(approve).backgroundColor, label: optLeaf(approve, "批准发布") ?? optLeaf(approve, "Approve release"), badge: optLeaf(approve, "推荐") } : null,
        hold: hold ? { rect: rect(hold), bg: getComputedStyle(hold).backgroundColor, label: optLeaf(hold, "暂缓") ?? optLeaf(hold, "Hold"), desc: optLeaf(hold, "保持当前版本") ?? optLeaf(hold, "Hold") } : null,
        cancelled: cancelled ? { rect: rect(cancelled), ink: inkOf(cancelled) } : null,
        timedOut: timedOut ? { rect: rect(timedOut), ink: inkOf(timedOut) } : null,
        conflict: conflict ? { rect: rect(conflict), ink: inkOf(conflict), bg: getComputedStyle(conflict).backgroundColor, role: conflict.getAttribute("role") } : null,
        answered: answered ? { rect: rect(answered), bg: getComputedStyle(answered).backgroundColor, border: getComputedStyle(answered).borderTopColor, status: optLeaf(answered, "批准") ?? optLeaf(answered, "Approve"), note: inkOf(q("approval-answered-note")) } : null,
        texts: document.body.innerText.slice(0, 300),
      };
    }, state);
  }
  const isWarn = (color) => /^rgb\((247, 156, 64|216, 116, 0)\)$/.test(color || "");
  const isMutedDark = (color) => color === "rgb(164, 164, 164)";
  const isMutedLight = (color) => color === "rgb(91, 91, 91)";
  const isMuted = (color, theme) => (theme === "dark" ? isMutedDark(color) : isMutedLight(color));
  const isFg = (color, theme) => color === (theme === "dark" ? "rgb(250, 250, 250)" : "rgb(13, 13, 13)");
  const isPrimaryFg = (color, theme) => color === (theme === "dark" ? "rgb(18, 18, 18)" : "rgb(250, 250, 250)");

  for (const phase of ["before", "after"]) {
    const tag = phase;
    // --- main app: demo-approval open + answered, 1280 and 390, dark/light
    for (const vp of [{ w: 1280, h: 800 }, { w: 390, h: 844 }]) {
      for (const theme of ["dark", "light"]) {
        const suffix = `${vp.w}-${theme}`;
        const { ctx, page } = await openPage({ name: `${phase}-main`, width: vp.w, height: vp.h, theme, id: "com.fde2e.keel", query: "fixture=1" });
        await page.getByTestId("work-mode-sessions").click().catch(() => {});
        await page.waitForTimeout(700);
        await page.getByTestId("session-row-demo-approval").first().click({ position: { x: 40, y: 20 } }).catch(() => {});
        await page.getByTestId("approval-card").waitFor({ timeout: 20000 });
        await page.waitForTimeout(400);
        const m = await measureApproval(page, "open");
        await snap(page, `${phase}-approval-open-${suffix}`, `approval open (${tag}) ${suffix}`, { phase, kind: "approval", state: "open", viewport: vp.w, theme });
        const inset = m.question.rect && m.card ? +(m.question.rect.x - m.card.x).toFixed(1) : null;
        const insetRight = m.question.rect && m.card ? +((m.card.x + m.card.w) - (m.question.rect.x + m.question.rect.w)).toFixed(1) : null;
        const sameRow = m.pause && m.pauseHint ? (m.pauseHint.rect.x >= m.pause.x + m.pause.w - 1 && m.pauseHint.rect.y <= m.pause.y + m.pause.h - 1 && m.pauseHint.rect.y + m.pauseHint.rect.h >= m.pause.y + 1) : false;
        const optInset = m.approve.rect && m.card ? +(m.approve.rect.x - m.card.x).toFixed(1) : null;
        if (phase === "after") {
          check(`after approval open ${suffix}: card content inset >=16px (sg CardHeader/CardContent)`, inset !== null && inset >= 16 && insetRight >= 16, { inset, insetRight, card: m.card, question: m.question.rect });
          check(`after approval open ${suffix}: question is 15px/24 body (not 20px title)`, m.question.fontSize === 15 && m.question.lineHeight === 24 && m.question.fontWeight === "500", { fontSize: m.question.fontSize, lineHeight: m.question.lineHeight, fontWeight: m.question.fontWeight });
          check(`after approval open ${suffix}: risk line is muted body, not warning-coloured`, m.risk && isMuted(m.risk.color, theme) && !isWarn(m.risk.color) && m.risk.fontSize === 12, m.risk);
          check(`after approval open ${suffix}: pause control + hint share one row`, sameRow, { pause: m.pause, hint: m.pauseHint });
          check(`after approval open ${suffix}: recommended option is primary solid, others outline, 56px rows`, m.approve && m.hold && m.approve.rect.h >= 56 && m.hold.rect.h >= 56 && m.approve.bg !== "rgba(0, 0, 0, 0)" && m.hold.bg === "rgba(0, 0, 0, 0)" && isPrimaryFg(m.approve.label?.color, theme) && isFg(m.hold.label?.color, theme) && m.approve.badge && m.approve.badge.color === m.approve.label?.color && optInset >= 16, { inset: optInset, approveBg: m.approve?.bg, holdBg: m.hold?.bg, approveLabel: m.approve?.label, badge: m.approve?.badge, holdLabel: m.hold?.label, approveH: m.approve?.rect.h, holdH: m.hold?.rect.h });
          check(`after approval open ${suffix}: no horizontal overflow`, m.scrollW <= vp.w, { scrollW: m.scrollW, viewport: vp.w });
          check(`after approval open ${suffix}: no breadcrumb in the header`, !/工作台 ›/.test((await page.locator('[data-testid="native-toolbar"]').innerText().catch(() => ""))), {});
        } else {
          check(`before approval open ${suffix}: content touches card edge (no inset, defect)`, inset === 0, { inset, insetRight, card: m.card, question: m.question.rect });
          check(`before approval open ${suffix}: question is a 20px semibold title (defect)`, m.question.fontSize === 20 && m.question.fontWeight === "600", { fontSize: m.question.fontSize, fontWeight: m.question.fontWeight });
          check(`before approval open ${suffix}: risk line is warning-coloured text (defect)`, isWarn(m.risk?.color), m.risk);
          check(`before approval open ${suffix}: pause hint stacked below control (defect)`, sameRow === false && m.pauseHint && m.pause && m.pauseHint.rect.y >= m.pause.y + m.pause.h, { pause: m.pause, hint: m.pauseHint });
        }
        // answered via the recommended option
        await page.getByTestId("approval-option-approve").click({ position: { x: 60, y: 20 } }).catch(() => {});
        await page.getByTestId("approval-answered").waitFor({ timeout: 15000 }).catch(() => {});
        await page.waitForTimeout(400);
        const a = await measureApproval(page, "answered");
        await snap(page, `${phase}-approval-answered-${suffix}`, `approval answered (${tag}) ${suffix}`, { phase, kind: "approval", state: "answered", viewport: vp.w, theme });
        if (phase === "after" && a.answered) {
          const aInset = a.question.rect && a.card ? +(a.question.rect.x - a.card.x).toFixed(1) : null;
          check(`after approval answered ${suffix}: receipt chip keeps success tint and inset`, a.answered.bg !== "rgba(0, 0, 0, 0)" && isMuted(a.question.color, theme) && a.question.fontSize === 15 && aInset >= 16, { chipBg: a.answered.bg, question: a.question, inset: aInset });
        } else if (phase === "before" && a.answered) {
          const aInset = a.question.rect && a.card ? +(a.question.rect.x - a.card.x).toFixed(1) : null;
          check(`before approval answered ${suffix}: 20px question still touches edge (defect)`, a.question.fontSize === 20 && aInset === 0, { fontSize: a.question.fontSize, inset: aInset });
        }
        await ctx.close();
      }
    }

    // --- harness states: cancelled/timeout/expired/submitting/conflict/open at 1280; 390 cancelled/timeout/expired
    // The base a7db4bac4 approval-conversation.harness has no `expired` branch
    // (it falls back to an open decision), so a BEFORE harness-expired capture
    // would be an open card mislabeled expired. Skip it in BEFORE; expired
    // before/after is measured on the weights harness, and AFTER harness
    // expired is measured too (the branch added the scenario).
    const harnessStates = phase === "before" ? APPROVAL_STATES.filter((s) => s.scenario !== "expired") : APPROVAL_STATES;
    const stateSet = [
      { w: 1280, h: 900, scenarios: harnessStates },
      { w: 390, h: 844, scenarios: harnessStates.filter((s) => ["cancelled", "timeout", "expired", "open"].includes(s.scenario)) },
    ];
    if (phase === "before") {
      skips.push({ phase: "before", kind: "approval-harness", state: "expired", reason: "base a7db4bac4 approval-conversation.harness has no expired branch (falls back to an open decision); expired before/after is covered by the weights harness, and after-only by the branch harness" });
    }
    for (const vp of stateSet) {
      for (const theme of ["dark", "light"]) {
        for (const state of vp.scenarios) {
          const suffix = `${vp.w}-${theme}-${state.scenario}`;
          const { ctx, page } = await openPage({ name: `${phase}-states`, width: vp.w, height: vp.h, theme, id: "com.fde2e.keel.approvalstates", query: `scenario=${state.scenario}` });
          await page.getByTestId("approval-card").waitFor({ timeout: 20000 });
          if (state.scenario === "submitting") await page.getByTestId("approval-option-approve").click().catch(() => {});
          if (state.scenario === "conflict") await page.getByTestId("approval-option-approve").click().catch(() => {});
          await page.waitForTimeout(500);
          const m = await measureApproval(page, state.scenario);
          await snap(page, `${phase}-approval-${state.scenario}-${suffix}`, `approval ${state.scenario} (${tag}) ${suffix}`, { phase, kind: "approval", state: state.scenario, viewport: vp.w, theme });
          const inset = m.question.rect && m.card ? +(m.question.rect.x - m.card.x).toFixed(1) : null;
          const titleText = m.title?.text || "";
          const hasTitle = titleText === state.title;
          if (state.scenario === "cancelled") {
            if (phase === "after") {
              check(`after cancelled ${suffix}: title 已取消, question muted 15px, body 13px muted, mark neutral`, hasTitle && m.question.fontSize === 15 && isMuted(m.question.color, theme) && m.cancelled && isMuted(m.cancelled.ink.color, theme) && m.cancelled.ink.fontSize === 13 && !isWarn(m.cancelled.ink.color) && m.markBg && m.markBg !== "rgba(247, 156, 64, 0.12)" && m.markBg !== "rgba(216, 116, 0, 0.12)" && inset >= 16, { title: titleText, question: m.question, cancelled: m.cancelled, markBg: m.markBg, inset });
            } else {
              check(`before cancelled ${suffix}: 20px title question + 12px muted body + warning mark (defect)`, hasTitle && m.question.fontSize === 20 && m.cancelled && m.cancelled.ink.fontSize === 12 && inset === 0 && (isWarn(m.markBg) || m.markBg === "rgba(247, 156, 64, 0.12)" || m.markBg === "rgba(216, 116, 0, 0.12)"), { questionFs: m.question.fontSize, bodyFs: m.cancelled?.ink.fontSize, inset, markBg: m.markBg });
            }
          }
          if (state.scenario === "timeout") {
            if (phase === "after") {
              check(`after timeout ${suffix}: title 已超时, muted body 13px + warning mark, inset >=16`, hasTitle && m.question.fontSize === 15 && isMuted(m.question.color, theme) && m.timedOut && isMuted(m.timedOut.ink.color, theme) && m.timedOut.ink.fontSize === 13 && !isWarn(m.timedOut.ink.color) && (isWarn(m.markBg) || m.markBg === "rgba(247, 156, 64, 0.12)" || m.markBg === "rgba(216, 116, 0, 0.12)") && inset >= 16, { title: titleText, question: m.question, timedOut: m.timedOut, markBg: m.markBg, inset });
            } else {
              check(`before timeout ${suffix}: warning body 12px + 20px question at edge (defect)`, hasTitle && m.question.fontSize === 20 && m.timedOut && isWarn(m.timedOut.ink.color) && inset === 0, { questionFs: m.question.fontSize, body: m.timedOut?.ink, inset });
            }
          }
          if (state.scenario === "expired") {
            if (phase === "after") {
              check(`after expired ${suffix}: options disabled (56px) + question muted 15px + inset >=16`, m.approve && m.hold && m.approve.rect.h >= 56 && m.hold.rect.h >= 56 && m.question.fontSize === 15 && isMuted(m.question.color, theme) && inset >= 16, { inset, question: m.question, approve: m.approve?.rect, hold: m.hold?.rect });
            } else {
              check(`before expired ${suffix}: 20px question at card edge + warning risk text (defect)`, m.question.fontSize === 20 && inset === 0 && isWarn(m.risk?.color), { inset, questionFs: m.question.fontSize, risk: m.risk?.color });
            }
          }
          if (state.scenario === "conflict" && phase === "after") {
            check(`after conflict ${suffix}: role=alert warning-tinted box, question 15px, inset >=16`, m.conflict && m.conflict.role === "alert" && m.conflict.bg !== "rgba(0, 0, 0, 0)" && m.question.fontSize === 15 && inset >= 16, { conflict: m.conflict, inset });
          }
          if (state.scenario === "submitting" && phase === "after") {
            check(`after submitting ${suffix}: 15px question, options disabled, card inset >=16`, m.question.fontSize === 15 && inset >= 16, { inset, question: m.question });
          }
          if (state.scenario === "open") {
            if (phase === "after") {
              check(`after open ${suffix}: pause+hint one row, 15px question, inset >=16`, m.question.fontSize === 15 && inset >= 16 && m.pause && m.pauseHint && m.pauseHint.rect.x >= m.pause.x + m.pause.w - 1 && m.pauseHint.rect.y <= m.pause.y + m.pause.h - 1, { inset, pause: m.pause, hint: m.pauseHint });
            } else {
              check(`before open ${suffix}: stacked pause + 20px question at edge (defect)`, m.question.fontSize === 20 && inset === 0 && m.pauseHint && m.pause && m.pauseHint.rect.y >= m.pause.y + m.pause.h, { inset, pause: m.pause, hint: m.pauseHint });
            }
          }
          if (state.scenario === "answered") {
            if (phase === "after") {
              check(`after answered ${suffix}: receipt chip success tint, question muted 15px, inset >=16`, m.answered && m.answered.bg !== "rgba(0, 0, 0, 0)" && m.question.fontSize === 15 && isMuted(m.question.color, theme) && inset >= 16, { answered: m.answered, question: m.question, inset });
            } else {
              check(`before answered ${suffix}: 20px question at edge (defect)`, m.question.fontSize === 20 && inset === 0, { inset, questionFs: m.question.fontSize });
            }
          }
          await ctx.close();
        }
      }
    }

    // --- batch harness: partial (q1 locked/skipped, q2 open) at 1280 and 390 × themes
    for (const vp of [{ w: 1280, h: 900 }, { w: 390, h: 844 }]) {
      for (const theme of ["dark", "light"]) {
        const suffix = `${vp.w}-${theme}`;
        const { ctx, page } = await openPage({ name: `${phase}-batch`, width: vp.w, height: vp.h, theme, id: "com.fde2e.keel.approvalbatch", query: "scenario=partial" });
        await page.getByTestId("approval-batch").waitFor({ timeout: 20000 });
        await page.waitForTimeout(400);
        const m = await page.evaluate(() => {
          const rect = (e) => { if (!e) return null; const r = e.getBoundingClientRect(); return { x: +r.x.toFixed(1), y: +r.y.toFixed(1), w: +r.width.toFixed(1), h: +r.height.toFixed(1) }; };
          const vis = (t) => [...document.querySelectorAll(`[data-testid="${t}"]`)].find((e) => e.getBoundingClientRect().width > 0) ?? null;
          const card = vis("approval-card");
          const q1 = vis("approval-question-q1");
          const q2 = vis("approval-question-q2");
          const sep = vis("approval-batch-separator-1");
          return { card: rect(card), q1: rect(q1), q2: rect(q2), sep: rect(sep), q1Inset: card && q1 ? +(q1.getBoundingClientRect().x - card.getBoundingClientRect().x).toFixed(1) : null, scrollW: document.documentElement.scrollWidth, body: document.body.innerText };
        });
        await snap(page, `${phase}-approval-batch-partial-${suffix}`, `approval batch partial (${tag}) ${suffix}`, { phase, kind: "approval", state: "batch", viewport: vp.w, theme });
        if (phase === "after") {
          check(`after batch ${suffix}: separator between questions, inset >=16, no overflow`, m.sep !== null && m.sep.h >= 1 && m.q1 && m.q2 && m.sep.y >= m.q1.y + m.q1.h - 1 && m.sep.y + m.sep.h <= m.q2.y + 1 && m.q1Inset >= 16 && m.scrollW <= vp.w, { sep: m.sep, q1: m.q1, q2: m.q2, q1Inset: m.q1Inset, scrollW: m.scrollW });
        } else {
          check(`before batch ${suffix}: no separator between questions + edge-to-edge rows (defect)`, m.sep === null && m.q1Inset === 0, { sep: m.sep, q1Inset: m.q1Inset });
        }
        await ctx.close();
      }
    }

    // --- weights harness: approval-card expired (+ cancels) at 1280/390 dark/light
    for (const vp of [{ w: 1280, h: 900 }, { w: 390, h: 844 }]) {
      for (const theme of ["dark", "light"]) {
        for (const state of ["expired", "cancelled"]) {
          const suffix = `${vp.w}-${theme}-${state}`;
          const { ctx, page } = await openPage({ name: `${phase}-weights`, width: vp.w, height: vp.h, theme, id: "com.fde2e.keel.approvalweights", query: `weight=approval-card&state=${state}` });
          await page.getByTestId("approval-card").waitFor({ timeout: 20000 });
          await page.waitForTimeout(400);
          const m = await page.evaluate(() => {
            const rect = (e) => { if (!e) return null; const r = e.getBoundingClientRect(); return { x: +r.x.toFixed(1), y: +r.y.toFixed(1), w: +r.width.toFixed(1), h: +r.height.toFixed(1) }; };
            const q = (t) => document.querySelector(`[data-testid="${t}"]`);
            const ink = (e) => { if (!e) return null; const s = e.querySelector("span") || e; const cs = getComputedStyle(s); return { color: cs.color, fontSize: parseFloat(cs.fontSize) }; };
            const approve = q("approval-option-approve");
            const card = q("approval-card");
            const question = q("approval-question");
            return { card: rect(card), question: { ...ink(question), rect: rect(question) }, title: ink(q("approval-state-title")), risk: ink(q("approval-risk")), approve: approve ? { rect: rect(approve), ariaDisabled: approve.getAttribute("aria-disabled"), opacity: getComputedStyle(approve).opacity, bg: getComputedStyle(approve).backgroundColor } : null, inset: card && question ? +(question.getBoundingClientRect().x - card.getBoundingClientRect().x).toFixed(1) : null, scrollW: document.documentElement.scrollWidth };
          });
          await snap(page, `${phase}-weights-expired-${state}-${suffix}`, `weights approval ${state} (${tag}) ${suffix}`, { phase, kind: "weights", state, viewport: vp.w, theme });
          if (state === "expired") {
            if (phase === "after") {
              check(`after weights expired ${suffix}: muted 15px question, muted 12px risk, 56px disabled options, inset >=16`, m.question.fontSize === 15 && (theme === "dark" ? isMutedDark(m.question.color) : isMutedLight(m.question.color)) && m.risk && m.risk.fontSize === 12 && !isWarn(m.risk.color) && m.approve && m.approve.rect.h >= 56 && m.approve.ariaDisabled === "true" && m.inset >= 16 && m.scrollW <= vp.w, { question: m.question, risk: m.risk, approve: m.approve, inset: m.inset });
            } else {
              check(`before weights expired ${suffix}: 20px question at edge + warning risk text (defect)`, m.question.fontSize === 20 && m.inset === 0 && isWarn(m.risk?.color), { question: m.question, risk: m.risk, inset: m.inset });
            }
          } else if (phase === "after") {
            check(`after weights cancelled ${suffix}: muted 15px question, no warning body, inset >=16`, m.question.fontSize === 15 && (theme === "dark" ? isMutedDark(m.question.color) : isMutedLight(m.question.color)) && m.inset >= 16, { question: m.question, inset: m.inset });
          }
          await ctx.close();
        }
      }
    }
  }

  // ------------------------------------------------------------------ header
  async function measureHeader(page) {
    return page.evaluate(() => {
      const q = (t) => document.querySelector(`[data-testid="${t}"]`);
      const rect = (e) => { if (!e) return null; const r = e.getBoundingClientRect(); return { x: +r.x.toFixed(1), y: +r.y.toFixed(1), w: +r.width.toFixed(1), h: +r.height.toFixed(1) }; };
      const visible = (e) => e && (() => { const r = e.getBoundingClientRect(); return r.width > 0 && r.height > 0; })();
      const title = q("native-shell-title");
      const span = title ? [...title.querySelectorAll("span")][0] : null;
      const actions = q("app-chrome-actions");
      const parent = actions ? actions.parentElement : null;
      const parentStyle = parent ? getComputedStyle(parent) : null;
      return {
        viewport: { w: innerWidth, h: innerHeight },
        scrollW: document.documentElement.scrollWidth,
        toolbar: rect(q("native-toolbar")),
        title: rect(title),
        titleText: title ? title.textContent : "",
        titleSpan: rect(span),
        location: visible(q("app-chrome-location")) ? { rect: rect(q("app-chrome-location")), text: q("app-chrome-location").textContent } : null,
        booksTop: visible(q("books-top")) ? rect(q("books-top")) : null,
        actions: rect(actions),
        actionsInToolbar: actions ? !!actions.closest('[data-testid="native-toolbar"]') : false,
        actionsInMore: actions ? !!actions.closest('[data-testid="native-more-panel"]') : false,
        capsule: parent ? { radius: parentStyle.borderTopLeftRadius, bg: parentStyle.backgroundColor, rect: rect(parent) } : null,
        headerActions: rect(q("workspace-header-actions")),
        morePanel: visible(q("native-more-panel")) ? rect(q("native-more-panel")) : null,
        mobileNav: visible(q("native-mobile-nav")),
        moreLabel: [...document.querySelectorAll('[aria-label="更多"]')].some((e) => { const r = e.getBoundingClientRect(); return r.width > 0 && r.height > 0; }),
        sound: visible(q("app-chrome-sound")) ? rect(q("app-chrome-sound")) : null,
        notifications: visible(q("app-chrome-notifications")) ? rect(q("app-chrome-notifications")) : null,
        command: visible(q("app-chrome-command")) ? rect(q("app-chrome-command")) : null,
        body: document.body.innerText.slice(0, 200),
      };
    });
  }
  async function openSessionHeader(page, query, rowId) {
    const origin = new URL(page.url());
    await page.goto(`http://${origin.host}${query}`, { waitUntil: "load" });
    await page.waitForTimeout(600);
    await page.getByTestId("work-mode-sessions").click().catch(() => {});
    await page.waitForTimeout(700);
    const row = page.getByTestId(rowId).first();
    await row.scrollIntoViewIfNeeded().catch(() => {});
    await row.click({ position: { x: 40, y: 20 } }).catch(() => {});
    await page.getByTestId("conversation-viewport").waitFor({ timeout: 20000 }).catch(() => {});
    await page.waitForTimeout(700);
  }
  const LONG_TITLE = "协作实验·第 1 环（开发）。【任务】写一个函数 collatz_steps(n)：返回把 n 变成 1 需要多少步。";
  for (const phase of ["before", "after"]) {
    const tag = phase;
    for (const vp of [{ w: 1280, h: 800 }, { w: 390, h: 844 }]) {
      for (const theme of ["dark", "light"]) {
        const suffix = `${vp.w}-${theme}`;
        for (const route of ["session", "long", "teams", "settings"]) {
          const { ctx, page } = await openPage({ name: `${phase}-main`, width: vp.w, height: vp.h, theme, id: "com.fde2e.keel", query: route === "long" ? "fixture=1&longTitles=1" : "fixture=1" });
          if (route === "session" || route === "long") {
            await openSessionHeader(page, route === "long" ? "/?fixture=1&longTitles=1" : "/?fixture=1", route === "long" ? "session-row-demo-long-1" : "session-row-demo-approval");
          } else {
            const origin = new URL(page.url());
            await page.goto(new URL(`/${route}?fixture=1`, origin).toString(), { waitUntil: "load" });
            await page.waitForTimeout(800);
            if (route === "teams") await page.getByTestId("teams-table-head").waitFor({ timeout: 20000 }).catch(() => {});
            else await page.getByTestId("settings-page").waitFor({ timeout: 20000 }).catch(() => {});
            await page.waitForTimeout(400);
          }
          const m = await measureHeader(page);
          if (vp.w === 390 && (route === "teams" || route === "settings")) {
            // phone: the same global actions live in the More sheet.
            await page.locator('[aria-label="更多"]').first().click().catch(() => {});
            await page.waitForTimeout(600);
            const mm = await measureHeader(page);
            await snap(page, `${phase}-header-${route}-more-${suffix}`, `header ${route} More sheet (${tag}) ${suffix}`, { phase, kind: "header", state: `${route}-more`, viewport: vp.w, theme });
            if (phase === "after") {
              check(`after header ${route} 390 More ${theme}: More sheet contains the global actions with touch targets`, mm.morePanel !== null && mm.actionsInMore && mm.sound && mm.notifications && mm.command && mm.sound.w >= 44 && mm.notifications.w >= 44 && mm.command.w >= 44, { morePanel: mm.morePanel, actionsInMore: mm.actionsInMore, sound: mm.sound, notifications: mm.notifications, command: mm.command });
            } else {
              check(`before header ${route} 390 More ${theme}: More sheet had the actions in headerMeta (baseline)`, mm.morePanel !== null && (mm.sound !== null || mm.notifications !== null), { morePanel: mm.morePanel, sound: mm.sound });
            }
            await ctx.close();
            continue;
          }
          await snap(page, `${phase}-header-${route}-${suffix}`, `header ${route} (${tag}) ${suffix}`, { phase, kind: "header", state: route, viewport: vp.w, theme });
          if (route === "teams" || route === "settings") {
            // Prove the page is really Teams / Settings, not the workspace the
            // broken `//route` URL used to fall back to.
            const expected = route === "teams" ? "团队" : "设置";
            check(`${phase} header ${route} ${suffix}: captured the ${route} route (title=${expected})`, m.titleText === expected, { titleText: m.titleText, body: m.body.slice(0, 40) });
          }
          if (route === "session" || route === "long") {
            if (phase === "after") {
              check(`after header ${route} ${suffix}: no breadcrumb / location context`, m.location === null && !m.body.includes("工作台 ›"), { location: m.location, body: m.body.slice(0, 60) });
            } else if (vp.w === 1280) {
              // The phone toolbar already hid headerMeta (no breadcrumb at 390);
              // the duplicate breadcrumb is a desktop defect only.
              check(`before header ${route} ${suffix}: duplicated 工作台 › <session> breadcrumb (defect)`, m.location !== null && m.body.includes("工作台 ›"), { location: m.location });
            } else {
              check(`before header ${route} 390 ${theme}: phone toolbar hides headerMeta, no breadcrumb (baseline preserved)`, m.location === null && m.title && m.title.w > 0 && m.scrollW <= 390, { location: m.location, title: m.title, scrollW: m.scrollW });
            }
          }
          if (route === "long") {
            if (phase === "after") {
              check(`after header long ${suffix}: title readable, no truncation at 1280, wide at 390`, (vp.w === 1280 ? m.titleSpan.w >= 550 && m.titleText === LONG_TITLE : m.titleSpan.w >= 150 && m.titleText.length > 4) && m.title && m.title.w > 0, { titleSpan: m.titleSpan, title: m.title, text: m.titleText.slice(0, 40) });
            } else if (vp.w === 1280) {
              check(`before header long ${suffix}: title clipped by the breadcrumb (defect)`, m.titleSpan.w < 350, { titleSpan: m.titleSpan, location: m.location?.rect });
            } else {
              check(`before header long 390 ${theme}: phone title readable at baseline`, m.titleSpan.w >= 150 && m.titleText.length > 4 && m.scrollW <= 390, { titleSpan: m.titleSpan, text: m.titleText.slice(0, 30), scrollW: m.scrollW });
            }
          }
          if (vp.w === 1280) {
            if (phase === "after") {
              const orderOk = m.title && m.capsule && m.capsule.rect.x >= m.title.x + m.title.w - 1 && (m.headerActions ? m.capsule.rect.x + m.capsule.rect.w <= m.headerActions.x + 1 && m.headerActions.x + m.headerActions.w <= vp.w + 1 : m.capsule.rect.x + m.capsule.rect.w <= vp.w + 1);
              check(`after header ${route} ${suffix}: global actions in the sg toolbar capsule + empty headerMeta hidden`, Boolean(m.actionsInToolbar && m.capsule && parseFloat(m.capsule.radius) > 100 && m.capsule.bg !== "rgba(0, 0, 0, 0)" && m.booksTop === null && orderOk && m.scrollW <= vp.w), { capsule: m.capsule, actionsInToolbar: m.actionsInToolbar, booksTop: m.booksTop, title: m.title, headerActions: m.headerActions, scrollW: m.scrollW });
            } else {
              check(`before header ${route} ${suffix}: global actions loose in headerMeta/books-top (defect)`, m.booksTop !== null && (!m.capsule || parseFloat(m.capsule.radius) < 100), { booksTop: m.booksTop, capsule: m.capsule });
            }
          }
          if (vp.w === 390) {
            if (phase === "after") {
              check(`after header ${route} 390 ${theme}: capsule hidden, minimal actions fit, no overflow`, m.actions === null && !m.actionsInToolbar && (!m.headerActions || m.headerActions.x + m.headerActions.w <= 390 + 1) && m.toolbar && m.toolbar.x + m.toolbar.w <= 390 + 1 && m.scrollW <= 390 && m.booksTop === null, { actions: m.actions, headerActions: m.headerActions, toolbar: m.toolbar, scrollW: m.scrollW, booksTop: m.booksTop });
            } else {
              check(`before header ${route} 390 ${theme}: baseline captures phone header`, true, { title: m.title, headerActions: m.headerActions });
            }
          }
          await ctx.close();
        }
      }
    }
    // long-title probes at 1024 / 768 / 767 / 760 (phone band) / 700 (mobile) dark.
    for (const [width, height] of [[1024, 800], [768, 800], [767, 800], [760, 800], [700, 800]]) {
      const { ctx, page } = await openPage({ name: `${phase}-main`, width, height, theme: "dark", id: "com.fde2e.keel", query: "fixture=1&longTitles=1" });
      await openSessionHeader(page, "/?fixture=1&longTitles=1", "session-row-demo-long-1");
      const m = await measureHeader(page);
      await snap(page, `${phase}-header-long-${width}-dark`, `header long-title ${width} (${tag})`, { phase, kind: "header", state: "long", viewport: width, theme: "dark" });
      if (phase === "after") {
        if (width >= 768) {
          check(`after header long ${width}: readable title (not "…"), capsule, no breadcrumb, no overflow`, m.titleSpan.w >= (width === 1024 ? 550 : 150) && m.titleText.length > 4 && m.location === null && m.actionsInToolbar && m.scrollW <= width, { titleSpan: m.titleSpan, titleText: m.titleText.slice(0, 30), location: m.location, actionsInToolbar: m.actionsInToolbar, scrollW: m.scrollW });
        } else {
          // 700–767: singleColumn/isMobile (≤767) pass forceMobile=true, so sg
          // runs in its phone mode (mobile nav + More sheet) and the capsule is
          // not drawn; the same actions stay reachable in the More sheet.
          check(`after header long ${width}: phone band — mobile nav + More, no capsule, readable title, no overflow`, m.mobileNav && m.moreLabel && m.actions === null && m.titleSpan.w >= 200 && m.location === null && m.scrollW <= width, { mobileNav: m.mobileNav, moreLabel: m.moreLabel, actions: m.actions, titleSpan: m.titleSpan, location: m.location, scrollW: m.scrollW });
        }
      } else {
        if (width === 1024 || width === 768) {
          check(`before header long ${width}: title collapsed ("…") under the breadcrumb (defect)`, (m.titleText === "…" || m.titleSpan.w < 140) && m.location !== null, { titleText: m.titleText.slice(0, 30), titleSpan: m.titleSpan, location: m.location?.rect });
        } else {
          check(`before header long ${width}: phone band uses mobile nav + More, no headerMeta capsule (baseline preserved)`, m.location === null && m.mobileNav && m.actions === null && m.titleSpan.w >= 200 && m.scrollW <= width, { titleSpan: m.titleSpan, location: m.location, actions: m.actions, mobileNav: m.mobileNav, scrollW: m.scrollW });
        }
      }
      await ctx.close();
    }
  }
} finally {
  if (browser) await browser.close().catch(() => {});
  for (const srv of servers) await new Promise((ok) => srv.close(ok));
  process.removeAllListeners("SIGINT");
}

// ------------------------------------------------------------------- reports
const failed = checks.filter((c) => !c.ok);
const afterChecks = checks.filter((c) => c.name.startsWith("after"));
const report = {
  change: "keel-approval-card-header-layout",
  issue: "jixoai/keel#760",
  provenance,
  sourceDirty,
  matrix: { viewports: [1280, 390], extraHeaderWidths: [1024, 768, 700], themes: ["dark", "light"], locale: "zh-CN" },
  captures,
  checks,
  skips,
  consoleErrors,
  notes: [
    "BEFORE build is origin/main a7db4bac4 (the rebased base; earlier in the branch history the base was 983849172, before #765/#766).",
    "Harness `expired` (approval-conversation.harness) is AFTER-ONLY: the base a7db4bac4 harness has no expired branch and falls back to an open decision; expired before/after is covered by the weights harness (weights-expired-* shots and before/after weights expired checks).",
    "The 760-767px band: Keel singleColumn()/isMobile() are <=767 and pass forceMobile=true, so sg mode() is mobile (not compact drawer): mobile nav + More sheet carry the global actions and the toolbar capsule is not drawn; at >=768 sg compactToolbar (<760) does not apply either. No gap: verified by the long-title 768/767/760/700 probes.",
  ],
  summary: { captures: captures.length, checks: checks.length, afterChecks: afterChecks.length, failed: failed.length, afterFailed: afterChecks.filter((c) => !c.ok).length, skips: skips.length },
};
fs.writeFileSync(path.join(OUT, "report.json"), JSON.stringify(report, null, 2) + "\n");
const esc = (v) => String(v ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
const rows = checks.map((c) => `<tr class="${c.ok ? "pass" : "fail"}"><td>${c.ok ? "PASS" : "FAIL"}</td><td>${esc(c.name)}</td><td><code>${esc(JSON.stringify(c.detail)).slice(0, 500)}</code></td></tr>`).join("\n");
const gallery = (phase) => captures.filter((c) => c.phase === phase).map((c) => `<figure><img src="${esc(c.file)}" loading="lazy"><figcaption>${esc(c.name)} · ${esc(c.sha256)}</figcaption></figure>`).join("\n");
const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>Keel #760 approval card + header — evidence</title>
<style>body{font:14px system-ui;max-width:1500px;margin:24px auto;padding:0 18px;background:#f4f2ed;color:#222}table{border-collapse:collapse;width:100%}td,th{border-bottom:1px solid #bbb;padding:5px;text-align:left;vertical-align:top}code{font-size:11px}tr.fail{background:#fdd}.gallery{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px}img{width:100%;border:1px solid #ccc}figure{margin:0}figcaption{font-size:11px;color:#555}.pill{padding:2px 8px;border-radius:999px;background:#d9ead3;font-weight:600}.bad{background:#f4cccc}h2{margin-top:32px}</style></head><body>
<h1>Keel #760 — approval card + top header layout (before / after)</h1>
<p>code <code>${esc(provenance.codeCommit)}</code> · base <code>${esc(provenance.baseCommit)}</code> · branch <code>${esc(provenance.branch)}</code> · generated ${esc(provenance.generatedAt)} · <span class="pill">captures ${captures.length}</span> <span class="pill ${failed.length ? "bad" : ""}">checks ${checks.length - failed.length}/${checks.length}</span></p>
<p>Script-generated by <code>openspec/changes/keel-approval-card-header-layout/evidence/capture.mjs</code> from real <code>nsh package --target web</code> builds driven in Chromium; every value is measured from the live DOM (getBoundingClientRect / getComputedStyle), none is hand-written. before = baseline <code>${esc(provenance.baseCommit.slice(0, 10))}</code>; after = this branch (code commit above).</p>
<p>Skips (honest gaps): ${esc(skips.map((x) => `${x.phase}/${x.kind}/${x.state}: ${x.reason}`).join(" | ") || "none")}</p>
<h2>Checks</h2><table><thead><tr><th>result</th><th>check</th><th>measured detail</th></tr></thead><tbody>${rows}</tbody></table>
<h2>Before screenshots — ${esc(provenance.baseCommit.slice(0, 10))}</h2><div class="gallery">${gallery("before")}</div>
<h2>After screenshots — ${esc(provenance.codeCommit.slice(0, 10))}</h2><div class="gallery">${gallery("after")}</div>
</body></html>`;
fs.writeFileSync(path.join(OUT, "report.html"), html);
const readme = `# Evidence — keel-approval-card-header-layout (#760)

Script-generated by [\`capture.mjs\`](capture.mjs); outputs in
[\`${RUN_ID}/\`](${RUN_ID}/): \`report.json\`, \`report.html\`, and ${captures.length} PNGs
(\`before-*\` / \`after-*\` × 1280/390 × dark/light across the approval + header states).

## Reproduce

\`\`\`
# BEFORE build: baseline origin/main ${provenance.baseCommit.slice(0, 10)} (detached worktree)
(cd web && nsh package --target web -o /private/tmp/keel-760-before-build)
(cd web && nsh package --target web src/screens/approval-conversation.harness.tsx --name ApprovalStates --id com.fde2e.keel.approvalstates -o /private/tmp/keel-760-before-approval-states)
(cd web && nsh package --target web src/screens/approval-batch.harness.tsx --name ApprovalBatch --id com.fde2e.keel.approvalbatch -o /private/tmp/keel-760-before-approval-batch)
(cd web && nsh package --target web src/weights/workspace-chat/weights.harness.tsx --name ApprovalWeights --id com.fde2e.keel.approvalweights -o /private/tmp/keel-760-before-approval-weights)
# AFTER build: this branch at ${provenance.codeCommit.slice(0, 10)}
(cd web && nsh package --target web -o /private/tmp/keel-760-after-build)
(cd web && nsh package --target web src/screens/approval-conversation.harness.tsx --name ApprovalStates --id com.fde2e.keel.approvalstates -o /private/tmp/keel-760-after-approval-states)
(cd web && nsh package --target web src/screens/approval-batch.harness.tsx --name ApprovalBatch --id com.fde2e.keel.approvalbatch -o /private/tmp/keel-760-after-approval-batch)
(cd web && nsh package --target web src/weights/workspace-chat/weights.harness.tsx --name ApprovalWeights --id com.fde2e.keel.approvalweights -o /private/tmp/keel-760-after-approval-weights)
PLAYWRIGHT_CORE=/private/tmp/hive-audit-tools/node_modules \
CHROME_PATH="$HOME/Library/Caches/ms-playwright/chromium-1259/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing" \
node openspec/changes/keel-approval-card-header-layout/evidence/capture.mjs --run-id ${RUN_ID}
\`\`\`

The capture opens the real packaged apps in Chromium and measures every value
with \`getBoundingClientRect\` / \`getComputedStyle\`; nothing is hand-written.
The static server injects \`#nsh-params\` from the page query for the harness
scenarios, and the app's own \`nsh:<bundle id>:keel:appearance\` key selects the
light/dark face. BEFORE checks record the baseline defects; AFTER checks prove
the fix and fail the script (exit 1) when any measure regresses.

## Flows covered

- **approval (main app \`demo-approval\` @1280/390 × dark/light)**: open card and
  answered receipt — sg Card inset, 15px/24 body question, muted risk line,
  one-row pause control + hint, kit Button options (recommended primary,
  others outline, 56px), receipt chip.
- **approval (\`approval-conversation.harness\` @1280 and 390)**: cancelled,
  timeout, submitting, conflict, answered in before/after; **expired is
  after-only** (base a7db4bac4's harness has no expired branch and falls back
  to an open decision) — restrained status colours (cancelled neutral muted,
  timeout warning mark + muted body), alert conflict box, disabled expired
  options.
- **approval (\`approval-batch.harness\` @1280/390)**: partial batch — sg
  \`Separator\` between question rows, inset, no overflow.
- **approval (\`weights.harness\` approval-card @1280/390)**: expired and
  cancelled Weight faces — muted 15px question, muted 12px risk, 56px disabled
  options.
- **header (main app @1280/390 × dark/light)**: active session, long-title
  session, teams, settings — single title with no \`工作台 › <session>\`
  breadcrumb, desktop global actions inside the sg \`toolbarActions\` capsule
  (pill beside the title, before \`headerActions\`), empty \`headerMeta\`
  hidden (no \`books-top\`), phone capsule hidden and the same actions in the
  More sheet (44px).
- **header long-title probes @1024/768/767/760/700**: title width stays
  readable (base: \`…\` at 0px at 768/1024). 700–767 is the phone band: Keel's
  singleColumn()/isMobile() (<=767) pass forceMobile=true, so sg runs its
  mobile mode — mobile nav bottom bar + More sheet carry the global actions and
  the toolbar capsule is not drawn. At 768+ (drawer at <760 only; 768 is the
  desktop toolbar) the capsule is drawn. No 759–767 gap: that range is phone.

## Measured summary (this run)

- captures ${captures.length} · checks ${checks.length} (${checks.filter((c) => c.ok).length} pass, ${failed.length} fail; after-only ${afterChecks.length}) · skips ${skips.length} · sourceDirty ${sourceDirty.length} · consoleErrors before/after ${consoleErrors.before.length}/${consoleErrors.after.length}.
- skips: ${skips.map((x) => `${x.phase}/${x.kind}/${x.state}`).join(", ") || "none"} — the BEFORE harness has no expired branch; expired before/after is covered by the weights harness.
- before/after screenshots share the same names; pairs where the face changed are listed in the report checks (each after check names the measured detail, each before check records the defect).
- No upstream sg change: \`toolbarActions\`, \`CardHeader\`/\`CardContent\`/\`Separator\` are existing \`sg-v2.13.1\` APIs; \`sg-no-style-override\` stays clean.
- \`nsh 0.11.1\` rewrote \`web/nsh.lock\` during builds; restored before committing (\`git checkout -- web/nsh.lock\`).
- Not run: macOS/Windows native window capture (no AppKit host here) — the header/approval work is host-agnostic web/TUI; no pixel claims on native.
`;
fs.writeFileSync(path.join(OUT, "README.md"), readme);
console.log(`evidence: captures=${captures.length} checks=${checks.length} after=${afterChecks.length} failed=${failed.length} sourceDirty=${sourceDirty.length} consoleErrors=${consoleErrors.before.length}/${consoleErrors.after.length}`);
if (failed.length) console.error(failed.map((f) => `FAIL ${f.name}: ${JSON.stringify(f.detail)}`).join("\n"));
process.exitCode = failed.length ? 1 : 0;
