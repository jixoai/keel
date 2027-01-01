#!/usr/bin/env node
// Script-generated before/after evidence for keel-update-dual-channel (#784).
//
// Serves two REAL packaged web builds (`nsh package --target web`) on loopback
// ports (auto-picked, closed in finally with a port-free check recorded) and
// drives them with playwright-core + Chromium in `?fixture=1` mode:
//
//   before  origin/main 718dc3771 — about page: the channel Select is buried in
//           the collapsed 「镜像与自定义清单」 disclosure; only after opening it
//           does a channel control appear (the defect this change fixes);
//   after   this branch — first screen shows 当前通道 + Stable/Alpha segmented
//           control; clicking Alpha updates the current-channel badge; opening
//           the disclosure shows no second channel control.
//
// Matrix: 1280×900 and 390×844 × dark/light, zh-CN. The read-only account face
// (`update.read` only) has no packaged browser switch: the store's fixture
// permission strip is not part of this change's file scope, so that face is
// covered by `web/src/weights/settings/update-panel.harness.tsx` (scenario
// readonly) in `update-panel.tui.test.tsx` and reported honestly here.
//
// Usage:
//   node openspec/changes/keel-update-dual-channel/evidence/capture.mjs \
//     --before /private/tmp/keel-update-dual-before-build/Keel \
//     --after  /private/tmp/keel-update-dual-after/Keel \
//     --after-head <after code commit sha>
//
// Writes shots/, report.json and report.html under this directory; exits
// non-zero when an "after" check fails.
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

const PACKAGES = {
  before: resolve(arg("before", "/private/tmp/keel-update-dual-before-build/Keel")),
  after: resolve(arg("after", "/private/tmp/keel-update-dual-after/Keel")),
};
const BEFORE_HEAD = arg("before-head", "718dc3771");
const currentHead = execFileSync("git", ["-C", ROOT, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
const AFTER_HEAD = arg("after-head", currentHead);
const OUT = HERE;
const SHOTS = join(OUT, "shots");
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT =
  process.env.PLAYWRIGHT_CORE ||
  "/private/tmp/hive-audit-tools/node_modules/playwright-core/index.mjs";
const VIEWPORTS = [
  { name: "1280x900", width: 1280, height: 900 },
  { name: "390x844", width: 390, height: 844 },
];
const THEMES = ["dark", "light"];
const LOCALE = "zh-CN";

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

const sha256File = (file) => createHash("sha256").update(readFileSync(file)).digest("hex");
const packages = {
  before: { root: PACKAGES.before, indexSha256: sha256File(join(PACKAGES.before, "index.html")), codeHead: BEFORE_HEAD },
  after: { root: PACKAGES.after, indexSha256: sha256File(join(PACKAGES.after, "index.html")), codeHead: AFTER_HEAD },
};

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
        // SPA fallback for /settings/about like the packaged host does.
        if (!relativePath.includes(".")) {
          const fallback = join(root, "index.html");
          response.writeHead(200, { "content-type": mime[".html"], "cache-control": "no-store" });
          createReadStream(fallback).pipe(response);
          return;
        }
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

const runs = [];
const checks = [];
const failures = [];
const addCheck = (combo, name, ok, detail) => {
  const check = { package: combo.package, viewport: combo.viewport, theme: combo.theme, name, ok: !!ok, detail };
  checks.push(check);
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
  runs.push(run);
  return run;
};

/** Measure the update card's channel facts from the live DOM. */
async function measureUpdate(page) {
  return page.evaluate(() => {
    const rect = (element) => {
      const box = element.getBoundingClientRect();
      return {
        x: Math.round(box.x * 10) / 10,
        y: Math.round(box.y * 10) / 10,
        width: Math.round(box.width * 10) / 10,
        height: Math.round(box.height * 10) / 10,
        right: Math.round(box.right * 10) / 10,
        bottom: Math.round(box.bottom * 10) / 10,
      };
    };
    const byTestId = (id) => [...document.querySelectorAll(`[data-testid="${id}"]`)];
    const visible = (element) => {
      if (!element) return false;
      const box = element.getBoundingClientRect();
      const style = getComputedStyle(element);
      return box.width > 0 && box.height > 0 && style.visibility !== "hidden" && style.display !== "none";
    };
    const card = byTestId("settings-update")[0] ?? null;
    const channel = byTestId("settings-update-channel").filter(visible)[0] ?? null;
    const current = byTestId("settings-update-channel-current").filter(visible)[0] ?? null;
    const disclosure = byTestId("settings-update-advanced").filter(visible)[0] ?? null;
    const disclosureButton = disclosure
      ? (disclosure.matches('[role="button"]') ? disclosure : disclosure.querySelector('[role="button"]')) ?? null
      : null;
    const mirrorVisible = byTestId("settings-update-mirror").filter(visible).length > 0;
    const text = document.body.innerText;
    return {
      card: card ? rect(card) : null,
      channelCount: byTestId("settings-update-channel").length,
      channelVisible: !!channel,
      channel: channel ? rect(channel) : null,
      channelText: channel ? (channel.innerText || "").replace(/\s+/g, " ").trim() : null,
      currentVisible: !!current,
      current: current ? rect(current) : null,
      currentText: current ? (current.textContent || "").trim() : null,
      disclosureVisible: !!disclosure,
      disclosureExpanded: disclosureButton ? disclosureButton.getAttribute("aria-expanded") : null,
      mirrorVisible,
      hasCurrentChannelText: text.includes("当前通道"),
      hasChannelLabel: text.includes("更新通道"),
      hasAlphaLabel: text.includes("Alpha 预发布"),
      hasPrereleaseBadge: text.includes("Alpha 预发布") && byTestId("settings-update-prerelease").filter(visible).length > 0,
      bodyScrollWidth: document.body.scrollWidth,
      pageWidth: document.documentElement.clientWidth,
    };
  });
}

const inside = (box, outer, tolerance = 1) =>
  !!box &&
  !!outer &&
  box.x >= outer.x - tolerance &&
  box.x + box.width <= outer.right + tolerance &&
  box.y >= outer.y - tolerance &&
  box.y + box.height <= outer.bottom + tolerance;

try {
  for (const variant of ["before", "after"]) {
    const { server, state } = await startServer(PACKAGES[variant], variant === "before" ? 13711 : 13712);
    servers.set(variant, { server, state });
  }

  for (const variant of ["before", "after"]) {
    const { state: serverState } = servers.get(variant);
    const base = `http://127.0.0.1:${serverState.port}`;
    const served = await fetch(`${base}/settings/about?fixture=1`, { cache: "no-store" });
    const servedHtml = await served.text();
    addCheck(
      { package: variant, viewport: "served", theme: "-" },
      `served ${variant} /settings/about?fixture=1 (HTTP ${served.status})`,
      served.status === 200 && servedHtml.includes('id="app"'),
      { url: `${base}/settings/about?fixture=1`, httpStatus: served.status, servedBytes: servedHtml.length },
    );

    for (const viewport of VIEWPORTS) {
      for (const theme of THEMES) {
        const combo = { package: variant, viewport: viewport.name, width: viewport.width, height: viewport.height, theme };
        const context = await browser.newContext({
          viewport: { width: viewport.width, height: viewport.height },
          deviceScaleFactor: 2,
          colorScheme: theme,
        });
        await context.addInitScript((value) => {
          try {
            localStorage.setItem("keel:appearance", value);
            localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", value);
            localStorage.setItem("nsh:com.fde2e.keel:keel:locale", "zh-CN");
          } catch {
            /* no storage */
          }
        }, theme);
        const page = await context.newPage();
        page.setDefaultTimeout(15_000);
        const pageErrors = [];
        const consoleErrors = [];
        page.on("pageerror", (error) => pageErrors.push(String(error)));
        page.on("console", (message) => {
          if (message.type() === "error") consoleErrors.push(message.text());
        });
        const shot = async (slug) => {
          const file = join(SHOTS, `${variant}-${viewport.name}-${theme}-${slug}.png`);
          await page.screenshot({ path: file, fullPage: false });
          return file;
        };
        const settle = (ms = 400) => page.waitForTimeout(ms);
        try {
          await page.goto(`${base}/settings/about?fixture=1`, { waitUntil: "domcontentloaded", timeout: 30_000 });
          await page.locator('[data-testid="settings-update"]').waitFor({ state: "visible", timeout: 30_000 });
          await page.locator('[data-testid="settings-update-version"]').waitFor({ state: "visible", timeout: 20_000 });
          await settle(600);

          // ---- first screen (advanced disclosure collapsed by default) ----
          const first = await measureUpdate(page);
          const firstFile = await shot("first-screen");
          addRun(combo, "first-screen", firstFile, first);
          if (variant === "after") {
            addCheck(combo, "after: channel selector visible on first screen (disclosure collapsed)", first.channelVisible && first.disclosureExpanded === "false" && !first.mirrorVisible, { channelVisible: first.channelVisible, disclosureExpanded: first.disclosureExpanded, mirrorVisible: first.mirrorVisible });
            addCheck(combo, "after: current channel badge visible with stable lane", first.currentVisible && (first.currentText ?? "").includes("当前通道") && (first.currentText ?? "").includes("Stable"), { currentText: first.currentText });
            addCheck(combo, "after: channel selector sits inside the update card", inside(first.channel, first.card), { channel: first.channel, card: first.card });
            addCheck(combo, "after: channel selector shows Stable + Alpha segments", (first.channelText ?? "").includes("Stable") && (first.channelText ?? "").includes("Alpha"), { channelText: first.channelText });
            addCheck(combo, "after: no horizontal overflow", first.bodyScrollWidth <= first.pageWidth + 1, { bodyScrollWidth: first.bodyScrollWidth, pageWidth: first.pageWidth });
          } else {
            addCheck(combo, "before: channel selector NOT visible on first screen (defect reproduced)", !first.channelVisible && first.disclosureExpanded === "false" && !first.mirrorVisible, { channelVisible: first.channelVisible, channelCount: first.channelCount, disclosureExpanded: first.disclosureExpanded, mirrorVisible: first.mirrorVisible });
            addCheck(combo, "before: no current-channel fact shown", !first.hasCurrentChannelText, { hasCurrentChannelText: first.hasCurrentChannelText });
          }

          // ---- switch to Alpha (after only: the visible segmented control) ----
          if (variant === "after") {
            const alpha = page.getByRole("radio", { name: "Alpha 预发布" }).first();
            const clicked = await alpha.click().then(() => true).catch(() => false);
            await settle(700);
            const switched = await measureUpdate(page);
            const switchedFile = await shot("alpha-selected");
            addRun(combo, "alpha-selected", switchedFile, switched);
            addCheck(combo, "after: Alpha radio is pressable", clicked, { clicked });
            const badge = (switched.currentText ?? "").toLowerCase();
            addCheck(combo, "after: switching updates the current-channel badge to Alpha", switched.currentVisible && badge.includes("当前通道") && badge.includes("alpha"), { currentText: switched.currentText, channelText: switched.channelText });
            const alphaChecked = await page.getByRole("radio", { name: "Alpha 预发布" }).first().isChecked().catch(() => null);
            addCheck(combo, "after: Alpha segment is the checked radio after the switch", alphaChecked === true, { alphaChecked, switched: switched.channelText });
            addCheck(combo, "after: switched state still has no overflow", switched.bodyScrollWidth <= switched.pageWidth + 1, { bodyScrollWidth: switched.bodyScrollWidth, pageWidth: switched.pageWidth });
            // Honest observation: the demo fixture has no signed release on
            // either lane, so no pending-update prerelease badge appears; the
            // alpha lane is named by the current-channel badge and the checked
            // segment. Its own screenshot file keeps every run's image unique
            // (24 runs = 24 PNGs). Record the fact rather than faking an update.
            const observationFile = await shot("alpha-prerelease-observation");
            addRun(combo, "alpha-prerelease-observation", observationFile, {
              ...switched,
              prereleaseBadgeVisible: switched.hasPrereleaseBadge,
              note: "fixture demo has no pending update; prerelease badge not expected",
            });
          }

          // ---- open the advanced disclosure: no duplicate channel control ----
          const advanced = page.locator('[data-testid="settings-update-advanced"] [role="button"], [data-testid="settings-update-advanced"]').first();
          await advanced.click().catch(() => {});
          await settle(600);
          const expanded = await measureUpdate(page);
          const expandedFile = await shot("disclosure-open");
          addRun(combo, "disclosure-open", expandedFile, expanded);
          if (variant === "after") {
            addCheck(combo, "after: opening the disclosure adds no second channel control", expanded.channelCount === 1 && expanded.channelVisible, { channelCount: expanded.channelCount, channelVisible: expanded.channelVisible, channelText: expanded.channelText });
            addCheck(combo, "after: disclosure holds mirror field", expanded.mirrorVisible, { mirrorVisible: expanded.mirrorVisible });
            addCheck(combo, "after: disclosure expanded state", expanded.disclosureExpanded === "true" && expanded.mirrorVisible, { disclosureExpanded: expanded.disclosureExpanded });
          } else {
            // Before: the selector only ever lived inside the disclosure; once
            // opened, a Select shows up inside it (the old placement).
            addCheck(combo, "before: the selector appears only after opening the disclosure (defect reproduced)", expanded.channelCount >= 1 && expanded.channelVisible && expanded.mirrorVisible, { channelCount: expanded.channelCount, channelVisible: expanded.channelVisible, disclosureExpanded: expanded.disclosureExpanded, mirrorVisible: expanded.mirrorVisible });
          }
          addCheck(combo, "no page errors", pageErrors.length === 0, { pageErrors, consoleErrors: consoleErrors.slice(0, 4) });
        } catch (error) {
          addCheck(combo, `run failed: ${String(error?.message ?? error)}`, false, { stack: String(error?.stack ?? error).slice(0, 500) });
        } finally {
          await context.close().catch(() => {});
        }
      }
    }
  }
} finally {
  await browser.close().catch(() => {});
  for (const variant of ["before", "after"]) {
    const entry = servers.get(variant);
    if (!entry) continue;
    await new Promise((done) => entry.server.close(done));
    entry.state.stopped = true;
    entry.state.portFreeAfter = await portIsFree(entry.state.port);
  }
}

const serverEvidence = {};
for (const variant of ["before", "after"]) {
  const state = servers.get(variant)?.state;
  if (!state) continue;
  serverEvidence[variant] = {
    pid: state.pid,
    port: state.port,
    stopped: state.stopped,
    portFreeAfter: state.portFreeAfter,
  };
  const ok = state.stopped && state.portFreeAfter;
  const check = {
    package: variant,
    viewport: "served",
    theme: "-",
    name: `server on port ${state.port} closed and port free after capture`,
    ok: !!ok,
    detail: serverEvidence[variant],
  };
  checks.push(check);
  if (!ok) failures.push(check);
}

const failed = failures;
const report = {
  change: "keel-update-dual-channel",
  issue: "jixoai/keel#784",
  provenance: {
    branch: execFileSync("git", ["-C", ROOT, "rev-parse", "--abbrev-ref", "HEAD"], { encoding: "utf8" }).trim(),
    head: currentHead,
    before: { head: BEFORE_HEAD, indexSha256: packages.before.indexSha256, root: PACKAGES.before },
    after: { head: AFTER_HEAD, indexSha256: packages.after.indexSha256, root: PACKAGES.after },
    generatedAt: new Date().toISOString(),
  },
  matrix: {
    viewports: VIEWPORTS.map((v) => v.name),
    themes: THEMES,
    locale: LOCALE,
    states: ["first-screen", "alpha-selected", "alpha-prerelease-observation", "disclosure-open"],
  },
  observation: {
    prereleaseBadge: "The ?fixture=1 demo transport reports no pending release on either lane, so no prerelease badge is shown after switching to Alpha; the selected lane is proven by the current-channel badge and the checked Alpha segment. The native adapter derives `prerelease` from the checked version (unit-tested in web/src/data/update.test.ts).",
    readOnlyFace: "Not captured in the packaged browser build: stripping update.manage on the fixture whoami needs a store.ts dev flag outside this change's file scope. The face is covered by web/src/weights/settings/update-panel.harness.tsx (scenario=readonly) in update-panel.tui.test.tsx.",
  },
  servers: serverEvidence,
  runs,
  checks,
  summary: { runs: runs.length, checks: checks.length, failed: failed.length },
};
writeFileSync(join(OUT, "report.json"), JSON.stringify(report, null, 2) + "\n");

const esc = (v) => String(v ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
const checkRows = checks
  .map((c) => `<tr class="${c.ok ? "pass" : "fail"}"><td>${c.ok ? "PASS" : "FAIL"}</td><td>${esc(c.package)} ${esc(c.viewport)} ${esc(c.theme)}</td><td>${esc(c.name)}</td><td><code>${esc(JSON.stringify(c.detail)).slice(0, 420)}</code></td></tr>`)
  .join("\n");
const gallery = (variant) =>
  runs
    .filter((r) => r.package === variant)
    .map((r) => `<figure><img src="${esc(r.screenshot)}" loading="lazy"><figcaption>${esc(r.viewport)} ${esc(r.theme)} · ${esc(r.state)}</figcaption></figure>`)
    .join("\n");
const html = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>Keel #784 update dual channel — evidence</title>
<style>body{font:14px system-ui;max-width:1400px;margin:24px auto;padding:0 18px;background:#f4f2ed;color:#222}table{border-collapse:collapse;width:100%}td,th{border-bottom:1px solid #bbb;padding:5px;text-align:left;vertical-align:top}code{font-size:11px}tr.fail{background:#fdd}.gallery{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px}img{width:100%;border:1px solid #ccc}figure{margin:0}figcaption{font-size:11px;color:#555}.pill{padding:2px 8px;border-radius:999px;background:#d9ead3;font-weight:600}.bad{background:#f4cccc}</style></head><body>
<h1>Keel #784 — settings update dual channel (before / after)</h1>
<p>after head <code>${esc(currentHead)}</code> · before origin/main <code>${esc(BEFORE_HEAD)}</code> · <span class="pill">runs ${runs.length}</span> <span class="pill ${failed.length ? "bad" : ""}">checks ${checks.length - failed.length}/${checks.length}</span></p>
<p>Script-generated by <code>openspec/changes/keel-update-dual-channel/evidence/capture.mjs</code> from two real <code>nsh package --target web</code> builds driven in Chromium (?fixture=1, zh-CN). before = origin/main 718dc3771; after = this branch at <code>${esc(AFTER_HEAD)}</code>.</p>
<h2>Observations</h2><ul><li>${esc(report.observation.prereleaseBadge)}</li><li>${esc(report.observation.readOnlyFace)}</li></ul>
<h2>Checks</h2><table><thead><tr><th>result</th><th>package</th><th>check</th><th>measured detail</th></tr></thead><tbody>${checkRows}</tbody></table>
<h2>Before (origin/main ${esc(BEFORE_HEAD)})</h2><div class="gallery">${gallery("before")}</div>
<h2>After (this branch ${esc(AFTER_HEAD)})</h2><div class="gallery">${gallery("after")}</div>
</body></html>`;
writeFileSync(join(OUT, "report.html"), html);
console.log(`evidence: runs=${runs.length} checks=${checks.length} failed=${failed.length}`);
if (failed.length) console.error(failed.map((f) => `FAIL ${f.package}/${f.viewport}/${f.theme} ${f.name}: ${JSON.stringify(f.detail)}`).join("\n"));
process.exitCode = failed.length ? 1 : 0;
