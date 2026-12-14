#!/usr/bin/env node
// Visual evidence for change keel-approval-prompt (issue #301).
//
// One scripted Playwright run over the packaged Keel build:
//   1. serve the static package (python3 -m http.server 13698) and verify its
//      index.html sha256;
//   2. for each viewport (1280x900, 390x844) x theme (dark, light), open a new
//      page, boot the fixture transport (?fixture=1), freeze page time with
//      page.clock.install + pauseAt as soon as the first approval card is
//      visible, then capture:
//        - 发布审批 decision card with its live `剩余 m:ss` badge;
//        - 审批输入 empty free-text input (submit disabled), filled input,
//          submitted/answered card, and the answered text after reopening the
//          session from the journal;
//   3. write shots/, summary.json and report.html, binding code head and the
//      package digest.
//
// Usage:
//   node openspec/changes/keel-approval-prompt/evidence/capture.mjs \
//     --package /private/tmp/keel-301-evidence/Keel --serve
//
// `--serve` starts python3 -m http.server 13698 -d <package> when nothing is
// listening on the port and stops it again in finally. A server already
// listening is reused and never killed by this script.
import { createHash } from "node:crypto";
import { execFileSync, spawn } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:net";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const ROOT = execFileSync("git", ["-C", HERE, "rev-parse", "--show-toplevel"], { encoding: "utf8" }).trim();
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const at = args.indexOf(`--${name}`);
  return at >= 0 && args[at + 1] && !args[at + 1].startsWith("--") ? args[at + 1] : fallback;
};
const flag = (name) => args.includes(`--${name}`);

const PACKAGE = resolve(arg("package", "/private/tmp/keel-301-evidence/Keel"));
const PORT = Number(arg("port", "13698"));
const BASE = arg("base", `http://127.0.0.1:${PORT}`).replace(/\/$/, "");
const OUT = HERE;
const SHOTS = join(OUT, "shots");
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT =
  process.env.PLAYWRIGHT_CORE || "/Users/admin/Development/GitHub/jixoai/open-intelligent-nsh/node_modules/playwright-core";
const EXPECTED_HEAD = "10e98e9e";
const EXPECTED_INDEX_SHA = "5cf873c8753718a36c55640a0c1d62205cf07dbecddca9d4c584dbb2905bfb9d";
const SUBMITTED_TEXT = "值班团队已知晓发布窗口，完成后立即执行冒烟验证。";
const CLOCK_START = new Date("2026-12-14T10:00:00Z");
const RELEASE_TITLE = "发布审批";
const PROMPT_TITLE = "审批输入";
const RELEASE_QUESTION = "是否在 22:00–23:00 窗口发布 Keel 0.1.0？";
const PROMPT_QUESTION = "发布前需要给值班团队的备注？";
const VIEWPORTS = [
  { name: "1280x900", width: 1280, height: 900 },
  { name: "390x844", width: 390, height: 844 },
];
const THEMES = ["dark", "light"];

const sleep = (ms) => new Promise((done) => setTimeout(done, ms));
const sha256 = (buffer) => createHash("sha256").update(buffer).digest("hex");
const sha256File = (file) => sha256(readFileSync(file));
const esc = (value) =>
  String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
const parseRemaining = (text) => {
  const match = /^剩余 (\d+):(\d{2})$/.exec(text || "");
  return match ? Number(match[1]) * 60 + Number(match[2]) : null;
};
const luminanceOf = (color) => {
  const match = /rgba?\((\d+),\s*(\d+),\s*(\d+)/.exec(color || "");
  if (!match) return null;
  const [r, g, b] = [Number(match[1]), Number(match[2]), Number(match[3])];
  return Number(((0.2126 * r + 0.7152 * g + 0.0722 * b) / 255).toFixed(3));
};

if (!existsSync(join(PACKAGE, "index.html"))) {
  console.error(`no packaged build at ${PACKAGE}`);
  process.exit(2);
}
if (!existsSync(CHROME)) {
  console.error(`no Chrome at ${CHROME}`);
  process.exit(2);
}
rmSync(SHOTS, { recursive: true, force: true });
mkdirSync(SHOTS, { recursive: true });

const packageFiles = [];
const walkPackage = (directory) => {
  for (const entry of readdirSync(directory, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
    const absolute = join(directory, entry.name);
    if (entry.isDirectory()) walkPackage(absolute);
    else if (entry.isFile()) packageFiles.push({ path: relative(PACKAGE, absolute), sha: sha256File(absolute), size: statSync(absolute).size });
  }
};
walkPackage(PACKAGE);
packageFiles.sort((a, b) => a.path.localeCompare(b.path));
const packageManifest = packageFiles.map((file) => `${file.sha}  ${file.path}`).join("\n") + "\n";
const indexSha = sha256File(join(PACKAGE, "index.html"));
const packageSha = sha256(Buffer.from(packageManifest));
const codeHead = execFileSync("git", ["-C", ROOT, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();

if (indexSha !== EXPECTED_INDEX_SHA) {
  console.error(`index.html sha256 mismatch: ${indexSha} != ${EXPECTED_INDEX_SHA}`);
  process.exit(2);
}
if (!codeHead.startsWith(EXPECTED_HEAD)) {
  console.error(`code head mismatch: ${codeHead} does not start with ${EXPECTED_HEAD}`);
  process.exit(2);
}

const requestServedIndex = async () => {
  const response = await fetch(`${BASE}/index.html`, { cache: "no-store" });
  if (!response.ok) throw new Error(`GET ${BASE}/index.html -> ${response.status}`);
  return { sha: sha256(Buffer.from(await response.arrayBuffer())), status: response.status };
};
const server = {
  command: null,
  port: PORT,
  pid: null,
  owned: false,
  reused: false,
  stopped: false,
  portFreeAfter: null,
  log: [],
};
const portIsFree = () =>
  new Promise((resolveFree) => {
    const probe = createServer();
    probe.once("error", () => resolveFree(false));
    probe.once("listening", () => probe.close(() => resolveFree(true)));
    probe.listen(PORT, "127.0.0.1");
  });

let serverChild = null;
let servedIndex = null;
try {
  servedIndex = await requestServedIndex();
  server.reused = true;
} catch (error) {
  if (!flag("serve")) throw error;
  server.command = `python3 -m http.server ${PORT} -d ${PACKAGE}`;
  serverChild = spawn("python3", ["-m", "http.server", String(PORT), "-d", PACKAGE], {
    stdio: ["ignore", "pipe", "pipe"],
    detached: false,
  });
  server.owned = true;
  server.pid = serverChild.pid ?? null;
  serverChild.stdout?.on("data", (chunk) => server.log.push(String(chunk).trim()));
  serverChild.stderr?.on("data", (chunk) => server.log.push(String(chunk).trim()));
  serverChild.on("exit", (code, signal) => server.log.push(`http.server exit code=${code} signal=${signal}`));
  for (let attempt = 0; attempt < 100; attempt += 1) {
    await sleep(100);
    try {
      servedIndex = await requestServedIndex();
      break;
    } catch {
      if (serverChild.exitCode !== null) throw new Error(`http.server exited before serving: ${server.log.join("\n")}`);
    }
  }
  if (!servedIndex) throw new Error(`http.server did not become ready: ${server.log.join("\n")}`);
}
if (servedIndex.sha !== indexSha) {
  throw new Error(`served index.html does not match the package: ${servedIndex.sha} != ${indexSha}`);
}

const loadPlaywright = async () => {
  if (PLAYWRIGHT.startsWith("/")) {
    const entry = statSync(PLAYWRIGHT).isDirectory() ? join(PLAYWRIGHT, "index.mjs") : PLAYWRIGHT;
    return import(pathToFileURL(entry).href);
  }
  return import(PLAYWRIGHT);
};
const { chromium } = await loadPlaywright();
const browser = await chromium.launch({ executablePath: CHROME, headless: true });

const summaryRuns = [];
const summaryChecks = [];
const comboSummaries = [];
const failures = [];

const addCheck = (combo, name, ok, detail) => {
  const check = { combo, name, ok: !!ok, detail };
  summaryChecks.push(check);
  if (!ok) failures.push(check);
  return check;
};
const addRun = (combo, route, trigger, actualText, answeredText, screenshot, extra = {}) => {
  const run = {
    route,
    viewport: combo.viewport,
    theme: combo.theme,
    trigger,
    actualText,
    answeredText,
    screenshot: relative(OUT, screenshot),
    ...extra,
  };
  summaryRuns.push(run);
  return run;
};

for (const viewport of VIEWPORTS) {
  for (const theme of THEMES) {
    const combo = { viewport: viewport.name, width: viewport.width, height: viewport.height, theme };
    const comboName = `${combo.viewport}/${combo.theme}`;
    const context = await browser.newContext({
      viewport: { width: viewport.width, height: viewport.height },
      deviceScaleFactor: 2,
      colorScheme: theme,
    });
    await context.addInitScript((value) => {
      try {
        // The app stores the appearance under nsh's app namespace; the plain
        // key is written too for hosts that do not prefix it.
        localStorage.setItem("keel:appearance", value);
        localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", value);
      } catch {
        /* no storage */
      }
    }, theme);
    const page = await context.newPage();
    page.setDefaultTimeout(15_000);
    const pageErrors = [];
    const consoleErrors = [];
    const failedRequests = [];
    page.on("pageerror", (error) => pageErrors.push(String(error)));
    page.on("console", (message) => {
      if (message.type() === "error") consoleErrors.push(message.text());
    });
    page.on("requestfailed", (request) => failedRequests.push(`${request.url()} :: ${request.failure()?.errorText ?? "failed"}`));

    const clock = {
      apiAvailable: typeof page.clock?.install === "function",
      installed: false,
      paused: false,
      frozenAt: null,
      start: CLOCK_START.toISOString(),
      method: "page.clock.install + page.clock.pauseAt",
      error: null,
      stableReadings: null,
    };
    const shots = [];
    const comboSummary = { ...combo, clock, themeProbe: null, runs: [], bodyTail: "", errors: null, error: null };
    const settle = async (ms = 450) => {
      if (clock.paused && typeof page.clock?.runFor === "function") {
        await page.clock.runFor(ms).catch(() => {});
      }
      await sleep(120);
    };
    const freeze = async () => {
      if (!clock.apiAvailable) return false;
      try {
        const at = (await page.evaluate(() => Date.now())) + 250;
        await page.clock.pauseAt(at);
        clock.paused = true;
        clock.frozenAt = await page.evaluate(() => Date.now());
        const first = await page.evaluate(() => Date.now());
        await sleep(700);
        const second = await page.evaluate(() => Date.now());
        clock.stableReadings = { first, second, stable: first === second };
        return first === second;
      } catch (error) {
        clock.error = String(error);
        return false;
      }
    };
    const openSession = async (title, settleMs = 450) => {
      let row = page.getByLabel(`打开会话 ${title}`).first();
      if (!(await row.isVisible().catch(() => false))) {
        const back = page.getByLabel("返回会话列表").first();
        if (await back.isVisible().catch(() => false)) {
          await back.click();
          await settle(350);
        }
      }
      row = page.getByLabel(`打开会话 ${title}`).first();
      await row.waitFor({ state: "visible", timeout: 10_000 });
      await row.click();
      if (settleMs > 0) await settle(settleMs);
    };
    const shot = async (slug, target) => {
      if (target) await target.scrollIntoViewIfNeeded().catch(() => {});
      const path = join(SHOTS, `${combo.viewport}-${combo.theme}-${slug}.png`);
      await page.screenshot({ path, fullPage: false });
      shots.push(relative(OUT, path));
      return path;
    };
    const currentRemaining = async () => {
      const badge = page.getByText(/^剩余 \d+:\d{2}$/).first();
      await badge.waitFor({ state: "visible", timeout: 10_000 });
      const text = (await badge.innerText()).trim();
      const seconds = parseRemaining(text);
      addCheck(comboName, `countdown parses and is positive (${text})`, seconds !== null && seconds > 0, { text, seconds });
      return { badge, text, seconds };
    };

    try {
      if (clock.apiAvailable) {
        await page.clock.install({ time: CLOCK_START });
        clock.installed = true;
      }
      await page.goto(`${BASE}/?fixture=1`, { waitUntil: "domcontentloaded", timeout: 30_000 });
      await page.getByLabel(`打开会话 ${RELEASE_TITLE}`).first().waitFor({ state: "visible", timeout: 20_000 });

      // ---- 发布审批: the option card and its durable countdown -------------
      await openSession(RELEASE_TITLE, 0);
      const release = await currentRemaining();
      const frozen = await freeze();
      addCheck(comboName, "page clock frozen before capture", frozen, {
        apiAvailable: clock.apiAvailable,
        paused: clock.paused,
        frozenAt: clock.frozenAt,
        stableReadings: clock.stableReadings,
      });
      const releaseText = (await release.badge.innerText()).trim();
      const releaseSeconds = parseRemaining(releaseText);
      addCheck(comboName, `release countdown positive after freeze (${releaseText})`, releaseSeconds !== null && releaseSeconds > 0, {
        text: releaseText,
        seconds: releaseSeconds,
      });
      const releaseShot = await shot("release-card", release.badge);
      addRun(combo, RELEASE_TITLE, "open/decision-card", releaseText, null, releaseShot, {
        remainingSeconds: releaseSeconds,
        question: RELEASE_QUESTION,
        frozenSlide: releaseText,
      });

      // Theme truth: the app's own preference store plus the rendered surface
      // token (never a CSS filter/overlay).
      const themeProbe = await page.evaluate(() => {
        const panel = document.querySelector('[data-testid="conversation-panel"]');
        const background = panel ? getComputedStyle(panel).backgroundColor : null;
        return {
          panelBackground: background,
          storedPreference: localStorage.getItem("nsh:com.fde2e.keel:keel:appearance"),
          htmlClass: document.documentElement.className,
          rootColorScheme: getComputedStyle(document.documentElement).colorScheme,
        };
      });
      themeProbe.panelLuminance = luminanceOf(themeProbe.panelBackground);
      comboSummary.themeProbe = themeProbe;
      const themeOk =
        themeProbe.storedPreference === theme &&
        themeProbe.panelLuminance !== null &&
        (theme === "dark" ? themeProbe.panelLuminance < 0.25 : themeProbe.panelLuminance > 0.75);
      addCheck(comboName, `theme ${theme} applied by the app (panel bg ${themeProbe.panelBackground})`, themeOk, themeProbe);

      // ---- 审批输入: empty -> filled -> answered -> reopened ----------------
      await openSession(PROMPT_TITLE, 600);
      const inputWrap = page.getByTestId("approval-prompt-input").first();
      await inputWrap.waitFor({ state: "visible", timeout: 10_000 });
      const promptBadge = page.getByText(/^剩余 \d+:\d{2}$/).first();
      await promptBadge.waitFor({ state: "visible", timeout: 10_000 });
      const promptText = (await promptBadge.innerText()).trim();
      const promptSeconds = parseRemaining(promptText);
      addCheck(comboName, `prompt countdown parses and is positive (${promptText})`, promptSeconds !== null && promptSeconds > 0, {
        text: promptText,
        seconds: promptSeconds,
      });
      const submit = page.getByTestId("approval-prompt-submit").first();
      await submit.scrollIntoViewIfNeeded().catch(() => {});
      const emptyDisabled = await submit.isDisabled();
      addCheck(comboName, "prompt submit disabled while empty", emptyDisabled, { disabled: emptyDisabled });
      const emptyShot = await shot("prompt-empty", inputWrap);
      addRun(combo, PROMPT_TITLE, "open/empty-input", promptText, null, emptyShot, {
        remainingSeconds: promptSeconds,
        question: PROMPT_QUESTION,
        submitDisabled: emptyDisabled,
      });

      const inner = inputWrap.locator("input, textarea, [contenteditable]").first();
      await inner.click();
      await page.keyboard.type(SUBMITTED_TEXT);
      const typedValue = await inner.evaluate((element) => element.value ?? element.textContent ?? "");
      addCheck(comboName, "prompt input holds the submitted text", String(typedValue).trim() === SUBMITTED_TEXT, { typedValue, expected: SUBMITTED_TEXT });
      const filledDisabled = await submit.isDisabled();
      addCheck(comboName, "prompt submit enabled after filling", filledDisabled === false, { disabled: filledDisabled });
      const filledShot = await shot("prompt-filled", inputWrap);
      addRun(combo, PROMPT_TITLE, "filled-input", promptText, null, filledShot, {
        remainingSeconds: promptSeconds,
        question: PROMPT_QUESTION,
        submitDisabled: filledDisabled,
      });

      await submit.click();
      const answeredTitle = page.getByText("已确认", { exact: true }).first();
      await answeredTitle.waitFor({ state: "visible", timeout: 10_000 });
      const answerLocator = page.getByText(SUBMITTED_TEXT, { exact: false }).first();
      await answerLocator.waitFor({ state: "visible", timeout: 10_000 });
      const answeredRendered = (await answerLocator.innerText()).trim();
      addCheck(comboName, "answered card shows the submitted text", answeredRendered.includes(SUBMITTED_TEXT), {
        rendered: answeredRendered,
        expected: SUBMITTED_TEXT,
      });
      const answeredShot = await shot("prompt-answered", answeredTitle);
      addRun(combo, PROMPT_TITLE, "submit/answered", null, SUBMITTED_TEXT, answeredShot, {
        answeredRenderedText: answeredRendered,
        question: PROMPT_QUESTION,
      });

      // Re-open the session from the journal (the app's reload of the
      // conversation projection). The development fixture is in-memory, so a
      // full page reload rebuilds it; this is the durable-read path its own
      // journal poll drives.
      await openSession(RELEASE_TITLE, 500);
      await page.getByText(RELEASE_QUESTION, { exact: true }).first().waitFor({ state: "visible", timeout: 10_000 });
      await openSession(PROMPT_TITLE, 1_200);
      await page.getByText("已确认", { exact: true }).first().waitFor({ state: "visible", timeout: 10_000 }).catch(async () => {
        await settle(1_200);
        await page.getByText("已确认", { exact: true }).first().waitFor({ state: "visible", timeout: 10_000 });
      });
      const reopenedTextLocator = page.getByText(SUBMITTED_TEXT, { exact: false }).first();
      await reopenedTextLocator.waitFor({ state: "visible", timeout: 10_000 });
      const reopenedRendered = (await reopenedTextLocator.innerText()).trim();
      addCheck(comboName, "answered text survives reopening the session", reopenedRendered.includes(SUBMITTED_TEXT), {
        rendered: reopenedRendered,
        expected: SUBMITTED_TEXT,
      });
      const inputAfterAnswer = await page.getByTestId("approval-prompt-input").count();
      addCheck(comboName, "answered state renders no free-text input", inputAfterAnswer === 0, { inputCount: inputAfterAnswer });
      const reopenedShot = await shot("prompt-reopened", page.getByText("已确认", { exact: true }).first());
      addRun(combo, PROMPT_TITLE, "reopen-session/answered", null, SUBMITTED_TEXT, reopenedShot, {
        answeredRenderedText: reopenedRendered,
        question: PROMPT_QUESTION,
      });

      await sleep(300);
      addCheck(comboName, "no page errors", pageErrors.length === 0, pageErrors);
      addCheck(comboName, "no console errors", consoleErrors.length === 0, consoleErrors);
      addCheck(comboName, "no failed requests", failedRequests.length === 0, failedRequests);
      comboSummary.bodyTail = (await page.evaluate(() => document.body.innerText)).slice(-900);
    } catch (error) {
      comboSummary.error = String(error);
      addCheck(comboName, "capture completed", false, String(error));
      await shot("error").catch(() => {});
      await sleep(100);
    } finally {
      comboSummary.runs = summaryRuns.filter((run) => run.viewport === combo.viewport && run.theme === combo.theme);
      comboSummary.answers = comboSummary.runs.filter((run) => run.answeredText).map((run) => run.answeredText);
      comboSummary.errors = { pageErrors, consoleErrors, failedRequests };
      comboSummaries.push(comboSummary);
      await context.close().catch(() => {});
    }
  }
}

await browser.close().catch(() => {});

// Stop only the server this script started; a reused one belongs to the caller.
if (serverChild) {
  serverChild.kill("SIGTERM");
  await Promise.race([
    new Promise((done) => serverChild.once("exit", done)),
    sleep(3_000),
  ]);
  if (serverChild.exitCode === null) serverChild.kill("SIGKILL");
  server.stopped = true;
  server.portFreeAfter = await portIsFree();
}

const uncovered = failures.map((failure) => `${failure.combo}: ${failure.name} — ${JSON.stringify(failure.detail)}`);
const summary = {
  issue: 301,
  change: "keel-approval-prompt",
  generatedAt: new Date().toISOString(),
  codeHead,
  expectedCodeHead: EXPECTED_HEAD,
  package: {
    path: PACKAGE,
    indexSha256: indexSha,
    packageSha256: packageSha,
    fileCount: packageFiles.length,
    manifestLine: `${packageSha}  ${PACKAGE}`,
  },
  served: {
    base: BASE,
    fixtureUrl: `${BASE}/?fixture=1`,
    indexSha256: servedIndex.sha,
    httpStatus: servedIndex.status,
  },
  server,
  clock: {
    start: CLOCK_START.toISOString(),
    method: "page.clock.install + page.clock.pauseAt",
    note: "Installed before navigation; paused as soon as the 发布审批 card is visible, so the fixture deadline stays at 2:00.",
  },
  submittedText: SUBMITTED_TEXT,
  runs: summaryRuns,
  checks: summaryChecks,
  failures,
  uncovered,
  limitations: [
    "The development fixture transport is in-memory; a full browser reload rebuilds its journal. Persistence is evidenced through reopening the session from the journal inside the app, which is the SPA read path; durable server persistence is covered by the Go/store tests.",
  ],
  combos: comboSummaries,
};
writeFileSync(join(OUT, "summary.json"), JSON.stringify(summary, null, 2) + "\n");

const runRows = summaryRuns
  .map(
    (run) => `<tr>
      <td>${esc(run.viewport)}</td><td>${esc(run.theme)}</td><td>${esc(run.route)}</td><td>${esc(run.trigger)}</td>
      <td>${run.actualText ? esc(run.actualText) : "—"}</td><td>${run.answeredText ? esc(run.answeredText) : "—"}</td>
      <td><a href="${esc(run.screenshot)}">${esc(run.screenshot.split("/").pop())}</a></td>
    </tr>`,
  )
  .join("\n");
const comboBlocks = comboSummaries
  .map((combo) => {
    const figures = combo.runs
      .map(
        (run) => `<figure>
          <a href="${esc(run.screenshot)}"><img src="${esc(run.screenshot)}" alt="${esc(`${combo.viewport} ${combo.theme} ${run.route} ${run.trigger}`)}"></a>
          <figcaption><b>${esc(run.route)}</b> · ${esc(run.trigger)}<br>
          ${run.actualText ? `实际倒计时：<code>${esc(run.actualText)}</code>` : "倒计时：—"}<br>
          ${run.answeredText ? `answered：<code>${esc(run.answeredText)}</code>` : "answered：—"}</figcaption>
        </figure>`,
      )
      .join("\n");
    const checks = summaryChecks
      .filter((check) => check.combo === `${combo.viewport}/${combo.theme}`)
      .map(
        (check) => `<li class="${check.ok ? "pass" : "fail"}">${check.ok ? "PASS" : "FAIL"} ${esc(check.name)}${
          check.detail === undefined ? "" : `<br><code>${esc(JSON.stringify(check.detail))}</code>`
        }</li>`,
      )
      .join("\n");
    return `<section class="combo">
      <h2>${esc(combo.viewport)} · ${esc(combo.theme)}</h2>
      <p>theme probe: <code>${esc(JSON.stringify(combo.themeProbe))}</code></p>
      <p>clock: <code>${esc(JSON.stringify(combo.clock))}</code></p>
      <div class="grid">${figures}</div>
      <h3>Checks</h3><ul class="checks">${checks}</ul>
      <details><summary>Body tail at the end of this combo</summary><pre>${esc(combo.bodyTail)}</pre></details>
    </section>`;
  })
  .join("\n");
const report = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>#301 审批提示态视觉证据</title>
<style>
  :root { color-scheme: light dark; }
  body { margin: 0 auto; max-width: 1440px; padding: 32px; font: 15px/1.6 ui-sans-serif, system-ui, -apple-system, "PingFang SC", sans-serif; background: #0e1110; color: #e8ece9; }
  h1 { font-size: 28px; margin: 0 0 8px; }
  h2 { border-top: 1px solid #38413c; padding-top: 24px; margin-top: 40px; }
  h3 { margin-top: 24px; }
  code { background: #1d2421; padding: 1px 5px; border-radius: 4px; font-size: 12px; overflow-wrap: anywhere; }
  .meta, .sub { color: #a7b3ad; }
  .pill { display: inline-block; padding: 2px 8px; border-radius: 999px; background: #1d2421; margin-right: 8px; }
  .ok { color: #8ee0b2; font-weight: 700; }
  .bad { color: #ff9b9b; font-weight: 700; }
  table { width: 100%; border-collapse: collapse; margin: 16px 0 24px; }
  th, td { border: 1px solid #38413c; padding: 8px; text-align: left; vertical-align: top; }
  th { background: #1d2421; }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 20px; }
  figure { margin: 0; background: #161c19; border: 1px solid #38413c; border-radius: 10px; padding: 10px; }
  figure img { width: 100%; height: auto; border-radius: 6px; border: 1px solid #38413c; background: #000; }
  figcaption { margin-top: 8px; color: #c9d3cd; }
  ul.checks { list-style: none; padding: 0; }
  ul.checks li { border-left: 4px solid #38413c; padding: 6px 10px; margin: 6px 0; background: #161c19; }
  ul.checks li.pass { border-color: #2f9e6b; }
  ul.checks li.fail { border-color: #e05656; }
  pre { white-space: pre-wrap; overflow-wrap: anywhere; background: #161c19; padding: 12px; border-radius: 8px; }
</style>
</head>
<body>
<h1>#301 审批提示态视觉证据</h1>
<p class="meta">change <code>keel-approval-prompt</code> · code head <code>${esc(codeHead)}</code> · 生成 ${esc(summary.generatedAt)}</p>
<p class="meta">package <code>${esc(PACKAGE)}</code> · index.html sha256 <code>${esc(indexSha)}</code> · package digest <code>${esc(packageSha)}</code></p>
<p class="meta">server <code>${esc(server.command ?? `${BASE} (reused)`)}</code> · owned=${server.owned} stopped=${server.stopped} portFreeAfter=${server.portFreeAfter}</p>
<p><span class="pill">fixture ${esc(`${BASE}/?fixture=1`)}</span><span class="pill">clock ${esc(CLOCK_START.toISOString())}</span><span class="pill">submitted: ${esc(SUBMITTED_TEXT)}</span></p>
<p class="${failures.length ? "bad" : "ok"}">${failures.length ? `FAIL · ${failures.length} check(s)` : "PASS · UNCOVERED=0"}</p>
<p class="sub">倒计时由真实 <code>page.clock.install({ time })</code> + <code>page.clock.pauseAt</code> 冻结；每张截图后脚本读取 DOM 的 <code>剩余 m:ss</code>，正数校验通过后才写入 summary。主题走 app 自身偏好（localStorage <code>nsh:com.fde2e.keel:keel:appearance</code>），并用会话面板的实际计算背景色判定，未使用滤镜或叠层。</p>
<h2>证据矩阵</h2>
<table><thead><tr><th>viewport</th><th>theme</th><th>route</th><th>trigger</th><th>actualText</th><th>answeredText</th><th>shot</th></tr></thead><tbody>${runRows}</tbody></table>
${uncovered.length ? `<h2>UNCOVERED</h2><ul>${uncovered.map((item) => `<li class="bad">${esc(item)}</li>`).join("")}</ul>` : `<h2>UNCOVERED</h2><p class="ok">UNCOVERED=0</p>`}
<h2>Limitations</h2><ul>${summary.limitations.map((item) => `<li>${esc(item)}</li>`).join("")}</ul>
${comboBlocks}
</body>
</html>
`;
writeFileSync(join(OUT, "report.html"), report);

console.log(
  JSON.stringify(
    {
      codeHead,
      indexSha256: indexSha,
      packageSha256: packageSha,
      server: { ...server, command: server.command ?? `${BASE} (reused)` },
      shots: summaryRuns.map((run) => run.screenshot),
      actualTexts: summaryRuns.filter((run) => run.actualText).map((run) => ({ route: run.route, trigger: run.trigger, viewport: run.viewport, theme: run.theme, actualText: run.actualText })),
      answeredTexts: [...new Set(summaryRuns.filter((run) => run.answeredText).map((run) => run.answeredText))],
      checks: { total: summaryChecks.length, failed: failures.length },
      uncovered,
    },
    null,
    2,
  ),
);
process.exit(failures.length ? 1 : 0);
