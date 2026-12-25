#!/usr/bin/env node
// Visual evidence for change keel-answered-chip-390 (issue #314).
//
// Serves two REAL packaged Keel builds (`nsh package --target web`) with a
// static server and drives them with Playwright + Chromium in `?fixture=1`
// mode:
//
//   before  origin/main (609b83b3) — the one-row answered chip clips at 390;
//   after   this branch — the chip caps at the column and the status wraps.
//
// For each package, viewport (1280×900, 390×844) and theme (dark, light) the
// script opens the 审批输入 free-text fixture, types a long answer, submits,
// captures the answered card, reopens the session from the in-app journal and
// captures it again. The measured rectangles come from the live DOM
// (`getBoundingClientRect`), so a screenshot cannot hide a clipped leaf.
//
// Assertions:
//   · after, 390: status text + chip are inside id:conversation-viewport, the
//     full status text is present, and the status is taller than one line
//     (it wrapped; the body is not clipped);
//   · after, 1280: one status line, compact shrink-to-fit chip; its geometry
//     matches the before build within 1px (desktop unchanged);
//   · before, 390: the defect is recorded (status/chip straddle the viewport
//     or the status is a single line pushed off the column).
//
// Writes shots/, summary.json and a generated report.html under this
// directory; exits non-zero when an "after" check fails, so UNCOVERED=0 in
// the report is measured, never declared.
//
// Usage (one nsh process at a time):
//   node openspec/changes/keel-answered-chip-390/evidence/capture.mjs \
//     --before /tmp/keel-314-before/Keel --after /tmp/keel-314-after/Keel
//
// Ports 13695 (before) and 13696 (after); both servers are closed in finally
// and the script records pid + port-free-after evidence.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import { createReadStream, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createServer as createNetServer } from "node:net";
import { dirname, extname, join, normalize, relative, resolve, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const ROOT = resolve(HERE, "../../../..");
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const at = args.indexOf(`--${name}`);
  return at >= 0 && args[at + 1] && !args[at + 1].startsWith("--") ? args[at + 1] : fallback;
};
const flag = (name) => args.includes(`--${name}`);

const PACKAGES = {
  before: resolve(arg("before", "/tmp/keel-314-before-clean/Keel")),
  after: resolve(arg("after", "/tmp/keel-314-after-clean/Keel")),
};
/** The reviewed code commit this evidence must bind to. The after package was
 * built from a clean worktree at this head; the before package was built from a
 * detached worktree at origin/main 609b83b3. */
const EXPECTED_AFTER_HEAD = "202a635d716a6fecd99ec39639b4d24fdaa07327";
const BEFORE_HEAD = "609b83b333b17974268dfc90b633e40c19c896e0";
const currentHead = execFileSync("git", ["-C", ROOT, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
const AFTER_HEAD = arg("after-head", EXPECTED_AFTER_HEAD);
try {
  // The app code this evidence binds to must be the reviewed commit itself or
  // an ancestor of the checked-out head (the shard/evidence commits follow it
  // and do not change the packaged web tree).
  execFileSync("git", ["-C", ROOT, "merge-base", "--is-ancestor", AFTER_HEAD, currentHead]);
} catch {
  console.error(`after head ${AFTER_HEAD} is not an ancestor of the checked-out head ${currentHead}`);
  process.exit(2);
}
const webStatus = execFileSync("git", ["-C", ROOT, "status", "--porcelain", "--", "web"], { encoding: "utf8" }).trim();
if (webStatus) {
  console.error(`refusing to bind evidence: the app tree is dirty:\n${webStatus}`);
  process.exit(2);
}
const PORTS = { before: Number(arg("before-port", "13695")), after: Number(arg("after-port", "13696")) };
const OUT = HERE;
const SHOTS = join(OUT, "shots");
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT =
  process.env.PLAYWRIGHT_CORE ||
  "/Users/admin/Development/GitHub/jixoai/open-intelligent-nsh/node_modules/playwright-core/index.mjs";
const VIEWPORTS = [
  { name: "1280x900", width: 1280, height: 900 },
  { name: "390x844", width: 390, height: 844 },
];
const THEMES = ["dark", "light"];
const RELEASE_TITLE = "发布审批";
const PROMPT_TITLE = "审批输入";
const LONG_ANSWER =
  "我批准在 22:00–23:00 窗口发布 0.1.0，请值班团队在发布完成后立即执行冒烟验证并回报结果。";
const STATUS_TEXT = `${LONG_ANSWER} · 已记录你的选择`;
const one = (value) => Math.round(value * 10) / 10;

for (const [name, root] of Object.entries(PACKAGES)) {
  if (!existsSync(join(root, "index.html"))) {
    console.error(`no packaged build for ${name} at ${root}`);
    process.exit(2);
  }
}
if (!existsSync(CHROME)) {
  console.error(`no Chrome at ${CHROME}`);
  process.exit(2);
}
rmSync(SHOTS, { recursive: true, force: true });
mkdirSync(SHOTS, { recursive: true });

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
const luminanceOf = (color) => {
  const match = /rgba?\((\d+),\s*(\d+),\s*(\d+)/.exec(color || "");
  if (!match) return null;
  const [r, g, b] = [Number(match[1]), Number(match[2]), Number(match[3])];
  return Number(((0.2126 * r + 0.7152 * g + 0.0722 * b) / 255).toFixed(3));
};

/** A deterministic digest of every file in a packaged site. */
function hashPackage(root) {
  const files = [];
  const walk = (directory) => {
    for (const entry of readdirSync(directory, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const absolute = join(directory, entry.name);
      if (entry.isDirectory()) walk(absolute);
      else if (entry.isFile()) files.push(absolute);
    }
  };
  walk(root);
  files.sort();
  const manifest = files.map((file) => `${sha256File(file)}  ${relative(root, file).split(sep).join("/")}`).join("\n") + "\n";
  return {
    path: root,
    files: files.length,
    indexSha256: sha256File(join(root, "index.html")),
    packageSha256: sha256(Buffer.from(manifest)),
    manifestLine: `${sha256(Buffer.from(manifest))}  ${root}`,
  };
}

const packages = Object.fromEntries(Object.entries(PACKAGES).map(([name, root]) => [name, hashPackage(root)]));
const codeHead = AFTER_HEAD;
for (const [name, pkg] of Object.entries(packages)) {
  pkg.codeHead = name === "before" ? BEFORE_HEAD : AFTER_HEAD;
}

const mime = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".webmanifest": "application/manifest+json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".ico": "image/x-icon",
  ".woff2": "font/woff2",
};

const portIsFree = (port) =>
  new Promise((done) => {
    const probe = createNetServer();
    probe.once("error", () => done(false));
    probe.once("listening", () => probe.close(() => done(true)));
    probe.listen(port, "127.0.0.1");
  });

function startServer(root, port) {
  const state = {
    root,
    port,
    pid: process.pid,
    owned: false,
    stopped: false,
    portFreeAfter: null,
    log: [],
  };
  const server = createServer((request, response) => {
    try {
      const url = new URL(request.url ?? "/", `http://127.0.0.1:${port}`);
      const requested = normalize(decodeURIComponent(url.pathname));
      const relativePath = requested === "/" ? "index.html" : requested.replace(/^\/+/, "");
      const file = join(root, relativePath);
      if (!file.startsWith(root + sep) && file !== root) {
        response.writeHead(403);
        response.end("forbidden");
        return;
      }
      const target = statSync(file, { throwIfNoEntry: false });
      if (!target || !target.isFile()) {
        response.writeHead(404);
        response.end("not found");
        return;
      }
      response.writeHead(200, {
        "content-type": mime[extname(file)] ?? "application/octet-stream",
        "cache-control": "no-store",
      });
      createReadStream(file).pipe(response);
    } catch (error) {
      state.log.push(String(error));
      response.writeHead(500);
      response.end("error");
    }
  });
  return new Promise((done, fail) => {
    server.once("error", fail);
    server.listen(port, "127.0.0.1", () => {
      state.owned = true;
      state.stopped = false;
      done({ server, state });
    });
  });
}

const loadPlaywright = async () => {
  if (PLAYWRIGHT.startsWith("/")) {
    const entry = statSync(PLAYWRIGHT).isDirectory() ? join(PLAYWRIGHT, "index.mjs") : PLAYWRIGHT;
    return import(pathToFileURL(entry).href);
  }
  return import(PLAYWRIGHT);
};

const servers = new Map();
const browser = await (async () => {
  const { chromium } = await loadPlaywright();
  return chromium.launch({ executablePath: CHROME, headless: true });
})();

const summaryRuns = [];
const summaryChecks = [];
const comboSummaries = [];
const failures = [];
const measured = { before: {}, after: {} };

const addCheck = (combo, name, ok, detail) => {
  const check = { package: combo.package, viewport: combo.viewport, theme: combo.theme, name, ok: !!ok, detail };
  summaryChecks.push(check);
  if (!ok) failures.push(check);
  return check;
};
const addRun = (combo, state, screenshot, metrics) => {
  const run = {
    package: combo.package,
    viewport: combo.viewport,
    theme: combo.theme,
    state,
    screenshot: relative(OUT, screenshot),
    metrics,
  };
  summaryRuns.push(run);
  return run;
};

/** Read the live DOM rectangles for the answered chip and its status leaf. */
async function readAnswered(page) {
  return page
    .getByText(STATUS_TEXT, { exact: true })
    .first()
    .evaluate((element) => {
      const rectOf = (node) => {
        const rect = node?.getBoundingClientRect();
        if (!rect) return null;
        return {
          x: rect.x,
          y: rect.y,
          width: rect.width,
          height: rect.height,
          right: rect.right,
          bottom: rect.bottom,
        };
      };
      const viewport = document.querySelector('[data-testid="conversation-viewport"]');
      // The chip is the nearest ancestor with a painted background; the
      // before build has no chip test id, so this works for both packages.
      let chip = element.parentElement;
      while (chip) {
        const background = getComputedStyle(chip).backgroundColor;
        if (background && background !== "rgba(0, 0, 0, 0)" && background !== "transparent") break;
        chip = chip.parentElement;
      }
      return {
        text: element.textContent,
        status: rectOf(element),
        chip: rectOf(chip),
        viewport: rectOf(viewport),
        chipBackground: chip ? getComputedStyle(chip).backgroundColor : null,
        chipRadius: chip ? getComputedStyle(chip).borderTopRightRadius : null,
        statusLineHeight: getComputedStyle(element).lineHeight,
        statusScrollWidth: element.scrollWidth,
        statusClientWidth: element.clientWidth,
        pageWidth: document.documentElement.clientWidth,
        bodyScrollWidth: document.body.scrollWidth,
      };
    });
}

const isInside = (box, viewport, tolerance = 1) =>
  !!box &&
  !!viewport &&
  box.x >= viewport.x - tolerance &&
  box.right <= viewport.right + tolerance &&
  box.y >= viewport.y - tolerance &&
  box.bottom <= viewport.bottom + tolerance;
const clippingDetail = (data) => ({
  status: data.status,
  chip: data.chip,
  viewport: data.viewport,
  statusInside: isInside(data.status, data.viewport),
  chipInside: isInside(data.chip, data.viewport),
  statusText: data.text,
  statusHeight: data.status?.height,
  statusScrollWidth: data.statusScrollWidth,
  statusClientWidth: data.statusClientWidth,
  chipBackground: data.chipBackground,
  chipRadius: data.chipRadius,
});

for (const variant of ["before", "after"]) {
  const { server, state } = await startServer(PACKAGES[variant], PORTS[variant]);
  servers.set(variant, { server, state });
}

try {
  for (const variant of ["before", "after"]) {
    const serverState = servers.get(variant).state;
    const base = `http://127.0.0.1:${PORTS[variant]}`;
    const served = await fetch(`${base}/index.html`, { cache: "no-store" });
    if (!served.ok) throw new Error(`GET ${base}/index.html -> ${served.status}`);
    const servedSha = sha256(Buffer.from(await served.arrayBuffer()));
    if (servedSha !== packages[variant].indexSha256) {
      throw new Error(`served index.html does not match ${variant} package: ${servedSha}`);
    }
    serverState.servedIndexSha = servedSha;
    serverState.servedHttpStatus = served.status;
    serverState.servedUrl = `${base}/?fixture=1`;
    serverState.codeHead = packages[variant].codeHead;
    addCheck(
      { package: variant, viewport: "served", theme: "-" },
      `served ${variant} index.html matches the package (HTTP ${served.status})`,
      served.status === 200 && servedSha === packages[variant].indexSha256,
      {
        url: `${base}/?fixture=1`,
        httpStatus: served.status,
        servedIndexSha256: servedSha,
        packageIndexSha256: packages[variant].indexSha256,
        codeHead: packages[variant].codeHead,
      },
    );

    for (const viewport of VIEWPORTS) {
      for (const theme of THEMES) {
        const combo = {
          package: variant,
          viewport: viewport.name,
          width: viewport.width,
          height: viewport.height,
          theme,
        };
        const comboName = `${variant}/${combo.viewport}/${theme}`;
        const context = await browser.newContext({
          viewport: { width: viewport.width, height: viewport.height },
          deviceScaleFactor: 2,
          colorScheme: theme,
        });
        await context.addInitScript((value) => {
          try {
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
        const comboSummary = { ...combo, themeProbe: null, runs: [], errors: null, error: null };
        const settle = async (ms = 450) => {
          await page.waitForTimeout(ms);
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
          const path = join(SHOTS, `${variant}-${combo.viewport}-${theme}-${slug}.png`);
          await page.screenshot({ path, fullPage: false });
          return path;
        };

        try {
          await page.goto(`${base}/?fixture=1`, { waitUntil: "domcontentloaded", timeout: 30_000 });
          await page.getByLabel(`打开会话 ${PROMPT_TITLE}`).first().waitFor({ state: "visible", timeout: 20_000 });
          await openSession(PROMPT_TITLE, 500);
          const inputWrap = page.getByTestId("approval-prompt-input").first();
          await inputWrap.waitFor({ state: "visible", timeout: 10_000 });

          // Theme truth: the app's own preference and the rendered panel token.
          const themeProbe = await page.evaluate(() => {
            const panel = document.querySelector('[data-testid="conversation-panel"]');
            return {
              panelBackground: panel ? getComputedStyle(panel).backgroundColor : null,
              storedPreference: localStorage.getItem("nsh:com.fde2e.keel:keel:appearance"),
              rootColorScheme: getComputedStyle(document.documentElement).colorScheme,
            };
          });
          themeProbe.panelLuminance = luminanceOf(themeProbe.panelBackground);
          comboSummary.themeProbe = themeProbe;
          addCheck(
            comboName,
            `theme ${theme} applied by the app (panel bg ${themeProbe.panelBackground})`,
            themeProbe.storedPreference === theme &&
              themeProbe.panelLuminance !== null &&
              (theme === "dark" ? themeProbe.panelLuminance < 0.25 : themeProbe.panelLuminance > 0.75),
            themeProbe,
          );

          const inner = inputWrap.locator("input, textarea, [contenteditable]").first();
          await inner.click();
          await page.keyboard.type(LONG_ANSWER);
          const typedValue = await inner.evaluate((element) => element.value ?? element.textContent ?? "");
          addCheck(
            comboName,
            "prompt input holds the long answer",
            String(typedValue).trim() === LONG_ANSWER,
            { typedValue, expected: LONG_ANSWER },
          );
          const submit = page.getByTestId("approval-prompt-submit").first();
          addCheck(comboName, "prompt submit enabled after filling", (await submit.isDisabled()) === false, {});
          await submit.click();

          const answeredTitle = page.getByText("已确认", { exact: true }).first();
          await answeredTitle.waitFor({ state: "visible", timeout: 10_000 });
          const statusLocator = page.getByText(STATUS_TEXT, { exact: true }).first();
          await statusLocator.waitFor({ state: "visible", timeout: 10_000 });
          await settle(500);
          const answered = await readAnswered(page);
          measured[variant][`${combo.viewport}-${theme}-answered`] = answered;

          // The status leaf and chip must be fully on the conversation column
          // after the fix; the before build records the defect instead.
          if (variant === "after") {
            addCheck(
              comboName,
              "answered status text is the full answer + 已记录你的选择",
              answered.text === STATUS_TEXT,
              { text: answered.text },
            );
            addCheck(comboName, "answered status leaf is inside the conversation viewport", isInside(answered.status, answered.viewport), clippingDetail(answered));
            addCheck(comboName, "answered chip (with its right corner) is inside the conversation viewport", isInside(answered.chip, answered.viewport), clippingDetail(answered));
            if (combo.viewport === "390x844") {
              addCheck(
                comboName,
                "answered status wrapped to more than one line at 390",
                (answered.status?.height ?? 0) > 20,
                { statusHeight: answered.status?.height, statusLineHeight: answered.statusLineHeight },
              );
              addCheck(
                comboName,
                "answered status does not overflow its own line box",
                answered.statusScrollWidth <= answered.statusClientWidth + 1,
                { scrollWidth: answered.statusScrollWidth, clientWidth: answered.statusClientWidth },
              );
            } else {
              addCheck(
                comboName,
                "answered status stays one line at 1280",
                (answered.status?.height ?? 99) <= 20,
                { statusHeight: answered.status?.height, statusLineHeight: answered.statusLineHeight },
              );
              addCheck(
                comboName,
                "answered chip stays compact (shrink-to-fit) at 1280",
                !!answered.chip && !!answered.viewport && answered.chip.width < answered.viewport.width - 40,
                { chip: answered.chip, viewport: answered.viewport },
              );
            }
            addCheck(comboName, "no page horizontal overflow", answered.bodyScrollWidth <= answered.pageWidth + 1, {
              bodyScrollWidth: answered.bodyScrollWidth,
              pageWidth: answered.pageWidth,
            });
          } else if (combo.viewport === "390x844") {
            // The defect the change fixes: the chip/status is not fully inside
            // the column, or the whole line is a single clipped row.
            const defect =
              !isInside(answered.status, answered.viewport) ||
              !isInside(answered.chip, answered.viewport) ||
              (answered.status?.height ?? 0) <= 20;
            addCheck(comboName, "before: 390 answered chip clips the status/corner (defect reproduced)", defect, clippingDetail(answered));
          } else {
            addCheck(comboName, "before: 1280 answered chip is a compact single line", (answered.status?.height ?? 99) <= 20 && !!answered.chip && !!answered.viewport && answered.chip.width < answered.viewport.width - 40, clippingDetail(answered));
          }

          const answeredShot = await shot("answered", statusLocator);
          addRun(combo, "answered", answeredShot, answered);

          // Reopen the session from the in-app journal: leave to 发布审批,
          // come back to 审批输入; the answered decision must survive.
          await openSession(RELEASE_TITLE, 500);
          await page.getByText("是否在 22:00–23:00 窗口发布 Keel 0.1.0？", { exact: true }).first().waitFor({ state: "visible", timeout: 10_000 });
          await openSession(PROMPT_TITLE, 1_200);
          await page.getByText("已确认", { exact: true }).first().waitFor({ state: "visible", timeout: 10_000 });
          const reopenedStatus = page.getByText(STATUS_TEXT, { exact: true }).first();
          await reopenedStatus.waitFor({ state: "visible", timeout: 10_000 });
          const reopened = await readAnswered(page);
          measured[variant][`${combo.viewport}-${theme}-reopened`] = reopened;
          addCheck(comboName, "answered text survives reopening the session", reopened.text === STATUS_TEXT, { text: reopened.text });
          if (variant === "after") {
            addCheck(comboName, "reopened status leaf is inside the conversation viewport", isInside(reopened.status, reopened.viewport), clippingDetail(reopened));
            addCheck(comboName, "reopened chip is inside the conversation viewport", isInside(reopened.chip, reopened.viewport), clippingDetail(reopened));
          }
          const inputAfterAnswer = await page.getByTestId("approval-prompt-input").count();
          addCheck(comboName, "answered state renders no free-text input", inputAfterAnswer === 0, { inputCount: inputAfterAnswer });
          const reopenedShot = await shot("reopened", reopenedStatus);
          addRun(combo, "reopened", reopenedShot, reopened);

          await settle(250);
          addCheck(comboName, "no page errors", pageErrors.length === 0, pageErrors);
          addCheck(comboName, "no console errors", consoleErrors.length === 0, consoleErrors);
          addCheck(comboName, "no failed requests", failedRequests.length === 0, failedRequests);
        } catch (error) {
          comboSummary.error = String(error);
          addCheck(comboName, "capture completed", false, String(error));
          await shot("error").catch(() => {});
        } finally {
          comboSummary.runs = summaryRuns.filter(
            (run) => run.package === variant && run.viewport === combo.viewport && run.theme === theme,
          );
          comboSummary.errors = { pageErrors, consoleErrors, failedRequests };
          comboSummaries.push(comboSummary);
          await context.close().catch(() => {});
        }
      }
    }
  }

  // Desktop unchanged: compare the before/after chip + status geometry at
  // 1280 in both themes. The fix only binds at the phone width.
  for (const theme of THEMES) {
    for (const state of ["answered", "reopened"]) {
      const before = measured.before[`1280x900-${theme}-${state}`];
      const after = measured.after[`1280x900-${theme}-${state}`];
      const same = (a, b) => !!a && !!b && Math.abs(a.width - b.width) <= 1 && Math.abs(a.height - b.height) <= 1 && Math.abs(a.x - b.x) <= 1;
      addCheck(
        `desktop/${theme}/${state}`,
        "1280 chip and status geometry unchanged between before and after",
        !!before && !!after && same(before.chip, after.chip) && same(before.status, after.status),
        {
          before: { chip: before?.chip, status: before?.status },
          after: { chip: after?.chip, status: after?.status },
        },
      );
    }
  }
} finally {
  await browser.close().catch(() => {});
  for (const [variant, entry] of servers) {
    await new Promise((done) => entry.server.close(done));
    entry.state.stopped = true;
    entry.state.portFreeAfter = await portIsFree(PORTS[variant]);
  }
}

const uncovered = failures.map(
  (failure) => `${failure.package}/${failure.viewport}/${failure.theme}: ${failure.name} — ${JSON.stringify(failure.detail)}`,
);
const summary = {
  issue: 314,
  change: "keel-answered-chip-390",
  generatedAt: new Date().toISOString(),
  /** The real code head this evidence binds to (the app tree the after
   * package was built from). Never the base commit. */
  codeHead,
  beforeCodeHead: BEFORE_HEAD,
  afterCodeHead: AFTER_HEAD,
  longAnswer: LONG_ANSWER,
  statusText: STATUS_TEXT,
  packages,
  provenance: {
    headCommand: "git -C ROOT rev-parse HEAD at capture time",
    headAtCapture: currentHead,
    codeHead,
    codeHeadIsAncestorOfHead: true,
    beforeCodeHead: BEFORE_HEAD,
    afterCodeHead: AFTER_HEAD,
    webTreeCleanAtCapture: webStatus === "",
    afterPackageBuiltFrom: `${AFTER_HEAD} (clean worktree, nsh package --target web -o /tmp/keel-314-after-clean)`,
    beforePackageBuiltFrom: `${BEFORE_HEAD} (detached worktree, nsh package --target web -o /tmp/keel-314-before-clean)`,
  },
  served: Object.fromEntries(
    [...servers.entries()].map(([variant, entry]) => [
      variant,
      {
        base: `http://127.0.0.1:${PORTS[variant]}`,
        fixtureUrl: `http://127.0.0.1:${PORTS[variant]}/?fixture=1`,
        url: entry.state.servedUrl,
        httpStatus: entry.state.servedHttpStatus,
        codeHead: entry.state.codeHead,
        indexSha256: entry.state.servedIndexSha,
        pid: entry.state.pid,
        stopped: entry.state.stopped,
        portFreeAfter: entry.state.portFreeAfter,
      },
    ]),
  ),
  runs: summaryRuns,
  checks: summaryChecks,
  failures,
  uncovered,
  limitations: [
    "The development fixture transport is in-memory; a full browser reload rebuilds its journal. Persistence is evidenced by reopening the session inside the SPA, which is the journal read path; durable server persistence remains covered by the Go/store tests.",
    "Before is origin/main 609b83b3 (detached worktree build); after is the reviewed code head 202a635d (clean worktree build). The 1280 invariant is a before/after DOM geometry comparison, not a pixel diff of unrelated regions.",
  ],
};
writeFileSync(join(OUT, "summary.json"), JSON.stringify(summary, null, 2) + "\n");

const runRows = summaryRuns
  .map(
    (run) => `<tr>
      <td>${esc(run.package)}</td><td>${esc(run.viewport)}</td><td>${esc(run.theme)}</td><td>${esc(run.state)}</td>
      <td><code>${run.metrics.status ? esc(`${one(run.metrics.status.width)}×${one(run.metrics.status.height)} @ ${one(run.metrics.status.x)},${one(run.metrics.status.y)}`) : "—"}</code></td>
      <td><code>${run.metrics.chip ? esc(`${one(run.metrics.chip.width)}×${one(run.metrics.chip.height)}`) : "—"}</code></td>
      <td><a href="${esc(run.screenshot)}">${esc(run.screenshot.split("/").pop())}</a></td>
    </tr>`,
  )
  .join("\n");
const figure = (run) => `<figure>
  <a href="${esc(run.screenshot)}"><img src="${esc(run.screenshot)}" alt="${esc(`${run.package} ${run.viewport} ${run.theme} ${run.state}`)}"></a>
  <figcaption><b>${esc(run.package)}</b> · ${esc(run.viewport)} · ${esc(run.theme)} · ${esc(run.state)}<br>
  status <code>${run.metrics.status ? esc(`${one(run.metrics.status.width)}×${one(run.metrics.status.height)}`) : "—"}</code>,
  chip <code>${run.metrics.chip ? esc(`${one(run.metrics.chip.width)}×${one(run.metrics.chip.height)}`) : "—"}</code>,
  radius <code>${esc(run.metrics.chipRadius ?? "—")}</code></figcaption>
</figure>`;
const comparisonBlocks = VIEWPORTS.map((viewport) => {
  const rows = [];
  for (const theme of THEMES) {
    for (const state of ["answered", "reopened"]) {
      const before = summaryRuns.find((run) => run.package === "before" && run.viewport === viewport.name && run.theme === theme && run.state === state);
      const after = summaryRuns.find((run) => run.package === "after" && run.viewport === viewport.name && run.theme === theme && run.state === state);
      if (before && after) {
        rows.push(`<div class="pair"><h3>${esc(viewport.name)} · ${esc(theme)} · ${esc(state)}</h3><div class="grid">${figure(before)}${figure(after)}</div></div>`);
      }
    }
  }
  return `<section class="combo"><h2>${esc(viewport.name)} · before / after</h2>${rows.join("\n")}</section>`;
}).join("\n");
const checkBlocks = comboSummaries
  .map((combo) => {
    const checks = summaryChecks
      .filter((check) => check.package === combo.package && check.viewport === combo.viewport && check.theme === combo.theme)
      .map(
        (check) => `<li class="${check.ok ? "pass" : "fail"}">${check.ok ? "PASS" : "FAIL"} ${esc(check.name)}${
          check.detail === undefined ? "" : `<br><code>${esc(JSON.stringify(check.detail))}</code>`
        }</li>`,
      )
      .join("\n");
    return `<section class="combo"><h2>${esc(combo.package)} · ${esc(combo.viewport)} · ${esc(combo.theme)}</h2>
      <p>theme probe: <code>${esc(JSON.stringify(combo.themeProbe))}</code></p>
      <ul class="checks">${checks}</ul></section>`;
  })
  .join("\n");

const report = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>#314 answered chip at 390 visual evidence</title>
<style>
  :root { color-scheme: dark; }
  body { margin: 0 auto; max-width: 1440px; padding: 32px; font: 15px/1.6 ui-sans-serif, system-ui, -apple-system, "PingFang SC", sans-serif; background: #0e1110; color: #e8ece9; }
  h1 { font-size: 28px; margin: 0 0 8px; }
  h2 { border-top: 1px solid #38413c; padding-top: 24px; margin-top: 40px; }
  h3 { margin-top: 18px; }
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
<h1>#314 answered chip at 390 — before / after</h1>
<p class="meta">change <code>keel-answered-chip-390</code> · <b>code head <code>${esc(codeHead)}</code></b> · generated ${esc(summary.generatedAt)}</p>
<p class="meta">before package <code>${esc(packages.before.path)}</code> · <b>before code head <code>${esc(BEFORE_HEAD)}</code></b> · index sha256 <code>${esc(packages.before.indexSha256)}</code> · digest <code>${esc(packages.before.packageSha256)}</code></p>
<p class="meta">after package <code>${esc(packages.after.path)}</code> · <b>after code head <code>${esc(AFTER_HEAD)}</code></b> · index sha256 <code>${esc(packages.after.indexSha256)}</code> · digest <code>${esc(packages.after.packageSha256)}</code></p>
<p class="meta">served before <code>${esc(summary.served.before.fixtureUrl)}</code> · HTTP ${esc(summary.served.before.httpStatus)} · pid ${esc(summary.served.before.pid)} · stopped=${esc(summary.served.before.stopped)} · portFreeAfter=${esc(summary.served.before.portFreeAfter)}</p>
<p class="meta">served after <code>${esc(summary.served.after.fixtureUrl)}</code> · HTTP ${esc(summary.served.after.httpStatus)} · pid ${esc(summary.served.after.pid)} · stopped=${esc(summary.served.after.stopped)} · portFreeAfter=${esc(summary.served.after.portFreeAfter)}</p>
<p class="meta">provenance: web tree clean at capture=${esc(summary.provenance.webTreeCleanAtCapture)} · after built from <code>${esc(AFTER_HEAD)}</code> clean worktree · before built from <code>${esc(BEFORE_HEAD)}</code> detached worktree</p>
<p><span class="pill">long answer: ${esc(LONG_ANSWER)}</span></p>
<p class="${failures.length ? "bad" : "ok"}">${failures.length ? `FAIL · ${failures.length} check(s)` : "PASS · UNCOVERED=0"}</p>
<p class="sub">Every shot is a live DOM render of a real <code>nsh package --target web</code> build in <code>?fixture=1</code>. Clipping is measured with <code>getBoundingClientRect</code> against <code>id:conversation-viewport</code>; the before build records the defect, the after build must pass. 1280 is guarded by a before/after geometry comparison (≤1px) in both themes.</p>
<h2>Evidence matrix</h2>
<table><thead><tr><th>package</th><th>viewport</th><th>theme</th><th>state</th><th>status box</th><th>chip box</th><th>shot</th></tr></thead><tbody>${runRows}</tbody></table>
${uncovered.length ? `<h2>UNCOVERED</h2><ul>${uncovered.map((item) => `<li class="bad">${esc(item)}</li>`).join("")}</ul>` : `<h2>UNCOVERED</h2><p class="ok">UNCOVERED=0</p>`}
<h2>Limitations</h2><ul>${summary.limitations.map((item) => `<li>${esc(item)}</li>`).join("")}</ul>
${comparisonBlocks}
${checkBlocks}
</body>
</html>
`;
writeFileSync(join(OUT, "report.html"), report);

console.log(
  JSON.stringify(
    {
      codeHead,
      beforeCodeHead: BEFORE_HEAD,
      afterCodeHead: AFTER_HEAD,
      packages,
      servers: Object.fromEntries(
        [...servers.entries()].map(([variant, entry]) => [variant, { port: PORTS[variant], pid: entry.state.pid, httpStatus: entry.state.servedHttpStatus, stopped: entry.state.stopped, portFreeAfter: entry.state.portFreeAfter }]),
      ),
      shots: summaryRuns.map((run) => run.screenshot),
      measurements: measured,
      checks: { total: summaryChecks.length, failed: failures.length },
      uncovered,
    },
    null,
    2,
  ),
);
process.exit(failures.length ? 1 : 0);
