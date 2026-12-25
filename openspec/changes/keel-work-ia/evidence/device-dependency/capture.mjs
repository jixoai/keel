#!/usr/bin/env node
// Evidence for issue #252 — device → sandbox dependency refusal / force cascade.
//
// What runs:
//   · a real `keel serve` (SQLite project, auth off, packaged web build) on a
//     loopback port from the 136xx allocation;
//   · the real settings › 设备 section and its AlertDialog in Chrome, at
//     1280×900 and 390×844, dark and light;
//   · the server dependency plan via HTTP and the SQLite rows after the forced
//     removal.
//
// What is asserted:
//   · each of the four viewport/theme combinations shows the dialog with the
//     server's list (root sandbox, child sandbox, the session selection) — the
//     screenshots are the four required dialog shots, UNCOVERED=0;
//   · the dialog's three object counts equal GET /v1/devices/local/dependencies;
//   · a dependency added after the plan was read forces a stale-hash DELETE to
//     answer 409 device_dependencies_changed with the fresh plan and delete
//     nothing; the dialog then shows the refreshed two-session list;
//   · confirming the dialog sends the refreshed planHash and force deletes: the
//     device disappears, its sandboxes and session selections are gone, and the
//     session rows survive;
//   · no page error, no unexpected failed request.
//
// Writes screens/, report.json, report.html and package-manifest.json beside
// this script. The report binds the source head (git ls-tree hash) and the
// packaged index/manifest hashes.
//
// Usage:
//   node openspec/changes/keel-work-ia/evidence/device-dependency/capture.mjs \
//     --keel /tmp/keel-252-bin --web-dir /tmp/keel-252-web/Keel
import { createHash } from "node:crypto";
import { execFileSync, spawn } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:net";
import { dirname, join, relative, resolve, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const REPO = (() => {
  let current = HERE;
  for (let depth = 0; depth < 8; depth++) {
    if (existsSync(join(current, "go.mod")) && existsSync(join(current, "web"))) return current;
    current = dirname(current);
  }
  throw new Error("repo root not found");
})();

const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const at = args.indexOf(`--${name}`);
  return at >= 0 && args[at + 1] && !args[at + 1].startsWith("--") ? args[at + 1] : fallback;
};
const KEEL = resolve(arg("keel", "/tmp/keel-252-bin"));
const WEB_DIR = resolve(arg("web-dir", "/tmp/keel-252-web/Keel"));
const PORT = Number(arg("port", "13690"));
const OUT = HERE;
const SHOTS = join(OUT, "screens");
mkdirSync(SHOTS, { recursive: true });
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT =
  process.env.PLAYWRIGHT_CORE ||
  "/Users/admin/Development/GitHub/jixoai/open-intelligent-nsh/node_modules/playwright-core/index.mjs";
const PACKAGE_COMMAND =
  process.env.E2E_PACKAGE_COMMAND || "cd web && nsh package --target web -o /tmp/keel-252-web";
const SESSION_ID = "11111111-2222-4333-8444-555555555555";

const VIEWPORTS = [
  { name: "1280", width: 1280, height: 900 },
  { name: "390", width: 390, height: 844 },
];
const THEMES = ["dark", "light"];

if (!existsSync(KEEL)) throw new Error(`no keel binary at ${KEEL}`);
if (!existsSync(join(WEB_DIR, "index.html"))) throw new Error(`no packaged web build at ${WEB_DIR}`);
if (!existsSync(CHROME)) throw new Error(`no Chrome at ${CHROME}`);

const sha256 = (value) => createHash("sha256").update(value).digest("hex");
const sha256File = (file) => sha256(readFileSync(file));
const head = execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim();
const status = execFileSync("git", ["-C", REPO, "status", "--porcelain"], { encoding: "utf8" }).trim();
const sourceHash = sha256(execFileSync("git", ["-C", REPO, "ls-tree", "-r", head], { encoding: "utf8" }));
const sourceTree = execFileSync("git", ["-C", REPO, "rev-parse", `${head}^{tree}`], { encoding: "utf8" }).trim();

function packageManifest(root) {
  const files = [];
  const walk = (dir, prefix) => {
    for (const entry of readdirSync(dir, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const rel = prefix ? `${prefix}/${entry.name}` : entry.name;
      const abs = join(dir, entry.name);
      if (entry.isDirectory()) walk(abs, rel);
      else files.push({ path: rel, size: statSync(abs).size, sha256: sha256File(abs) });
    }
  };
  walk(root, "");
  files.sort((a, b) => a.path.localeCompare(b.path));
  const manifest = {
    codeHead: head,
    buildCommand: PACKAGE_COMMAND,
    root: root.split(sep).pop(),
    fileCount: files.length,
    indexSha256: sha256File(join(root, "index.html")),
    files,
  };
  return manifest;
}

const manifest = packageManifest(WEB_DIR);
writeFileSync(join(OUT, "package-manifest.json"), `${JSON.stringify(manifest, null, 2)}\n`);
const manifestText = readFileSync(join(OUT, "package-manifest.json"));
const packageIndexSha = manifest.indexSha256;
const packageManifestSha = sha256(manifestText);

const sleep = (ms) => new Promise((done) => setTimeout(done, ms));
const portFree = (port) =>
  new Promise((done) => {
    const probe = createServer();
    probe.once("error", () => done(false));
    probe.once("listening", () => probe.close(() => done(true)));
    probe.listen(port, "127.0.0.1");
  });
if (!(await portFree(PORT))) throw new Error(`port ${PORT} is already in use`);

const work = `/tmp/keel-252-evidence-${process.pid}`;
rmSync(work, { recursive: true, force: true });
mkdirSync(join(work, "project/data/tenants"), { recursive: true });
writeFileSync(
  join(work, "project/keel.toml"),
  `version = 1

[project]
name = "device-dependency-evidence"

[server]
addr = "127.0.0.1:${PORT}"
auth = "off"
insecure = true

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "./data/control.db"
tenants = "./data/tenants"

[modules]
identity = true
placement = true
`,
);

const serverLog = join(work, "server.log");
const server = spawn(KEEL, ["serve", "--project", join(work, "project"), "--web-dir", WEB_DIR], {
  stdio: ["ignore", "pipe", "pipe"],
});
let serverOutput = "";
server.stdout.on("data", (chunk) => (serverOutput += chunk.toString()));
server.stderr.on("data", (chunk) => (serverOutput += chunk.toString()));
writeFileSync(serverLog, "");
const serverState = { pid: server.pid, port: PORT, stopped: false, portFreeAfter: null, exitCode: null };
server.on("exit", (code) => {
  serverState.exitCode = code;
});

const BASE = `http://127.0.0.1:${PORT}`;
const api = async (method, path, body) => {
  const response = await fetch(`${BASE}${path}`, {
    method,
    headers: body ? { "content-type": "application/json" } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await response.text();
  let parsed;
  try {
    parsed = JSON.parse(text);
  } catch {
    parsed = text;
  }
  return { status: response.status, body: parsed };
};

const failures = [];
const checks = [];
const shots = [];
const required = VIEWPORTS.flatMap((viewport) => THEMES.map((theme) => `${theme}-${viewport.name}-dialog.png`));
const check = (name, ok, detail) => {
  const row = { name, ok: !!ok, detail };
  checks.push(row);
  if (!ok) failures.push(row);
  return row;
};

const cleanup = async () => {
  if (!serverState.stopped) {
    server.kill("SIGTERM");
    for (let attempt = 0; attempt < 60; attempt++) {
      if (server.exitCode !== null || server.signalCode !== null) break;
      await sleep(100);
    }
    if (server.exitCode === null && server.signalCode === null) server.kill("SIGKILL");
    serverState.stopped = true;
  }
  await sleep(200);
  serverState.portFreeAfter = await portFree(PORT);
  writeFileSync(serverLog, serverOutput);
};

let browser;
try {
  for (let attempt = 0; attempt < 150; attempt++) {
    const health = await api("GET", "/v1/health").catch(() => null);
    if (health?.status === 200) break;
    if (attempt === 149) throw new Error(`keel serve did not answer /v1/health:\n${serverOutput}`);
    await sleep(100);
  }

  // --- seed through the product API (device + two sandboxes) ----------------
  const addDevice = await api("POST", "/v1/devices", {
    name: "local",
    sshAddress: "ssh://deploy@10.0.4.21:22",
    skipProbe: true,
  });
  check("seed device answers 201", addDevice.status === 201, { status: addDevice.status, body: addDevice.body });
  for (const address of ["sandbox://local/support", "sandbox://local/support/refunds"]) {
    const parent = address === "sandbox://local/support" ? "device://local" : "sandbox://local/support";
    const created = await api("POST", "/v1/device-sandboxes", {
      deviceId: "local",
      address,
      parentAddress: parent,
      ownerBotId: "owner",
    });
    check(`seed ${address} answers 201`, created.status === 201, { status: created.status, body: created.body });
  }

  // A Session and its selection are the derived usage the dialog must name.
  // The session API creates sessions but the selection has no UI yet, so seed
  // the two rows directly in the tenant file (the same statement shape the
  // store's tests use). `user_version` stays untouched.
  const tenantFile = join(work, "project/data/tenants/00000000-0000-0000-0000-00000000a001.db");
  const tenantID = "00000000-0000-0000-0000-00000000a001";
  execFileSync("sqlite3", [
    tenantFile,
    `INSERT INTO sessions (tenant_id, session_id) VALUES ('${tenantID}','${SESSION_ID}');
     INSERT INTO session_sandboxes (tenant_id, session_id, sandbox_id)
       VALUES ('${tenantID}','${SESSION_ID}','sandbox://local/support/refunds');`,
  ]);
  const planBefore = await api("GET", "/v1/devices/local/dependencies");
  check("dependency endpoint answers 200", planBefore.status === 200, { status: planBefore.status });
  const plan = planBefore.body?.dependencies ?? {};
  check(
    "server plan has three sandboxes and one session selection",
    plan.sandboxes?.length === 3 && plan.sessions?.length === 1 && plan.blocking === true,
    { blocking: plan.blocking, sandboxes: plan.sandboxes?.length, sessions: plan.sessions?.length },
  );
  check("server plan carries a plan hash", typeof plan.planHash === "string" && plan.planHash.length > 0, {
    planHash: plan.planHash,
  });

  // --- drive the real UI ----------------------------------------------------
  const { chromium } = await import(pathToFileURL(PLAYWRIGHT).href);
  browser = await chromium.launch({ executablePath: CHROME, headless: true });
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      const combo = `${viewport.name}-${theme}`;
      const context = await browser.newContext({
        viewport: { width: viewport.width, height: viewport.height },
        deviceScaleFactor: 2,
        colorScheme: theme,
      });
      await context.addInitScript((value) => {
        try {
          localStorage.setItem("keel:appearance", value);
          localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", value);
          localStorage.setItem("zcode-settings-last-section", "devices");
          localStorage.setItem("nsh:com.fde2e.keel:zcode-settings-last-section", "devices");
        } catch {
          /* no storage */
        }
      }, theme);
      const page = await context.newPage();
      page.setDefaultTimeout(20_000);
      const pageErrors = [];
      const failedRequests = [];
      page.on("pageerror", (error) => pageErrors.push(String(error)));
      page.on("response", (response) => {
        if (response.status() >= 400) failedRequests.push(`${response.status()} ${response.request().method()} ${response.url()}`);
      });
      try {
        await page.goto(`${BASE}/settings`, { waitUntil: "domcontentloaded", timeout: 30_000 });
        await page.waitForSelector('[data-testid="settings-devices-list"]', { timeout: 20_000 });
        await page.locator('[data-testid="settings-device-remove-local"]').click();
        await page.waitForSelector('[data-testid="settings-devices-dialog-plan"]', { timeout: 20_000 });
        const dialog = page.locator('[data-testid="settings-devices-dialog"]');
        const text = await dialog.innerText();
        const sandboxRows = await page.locator('[data-testid^="settings-devices-dialog-sandbox-"]').count();
        const sessionRows = await page.locator('[data-testid^="settings-devices-dialog-session-"]').count();
        // The native dialog fades its card in; a screenshot taken during the
        // animation records a ghost. Wait for the card to reach full opacity.
        await page
          .waitForFunction(
            () => {
              const card = document.querySelector('[data-testid="settings-devices-dialog-card"]');
              if (!card) return false;
              return Number(getComputedStyle(card).opacity) >= 0.99;
            },
            null,
            { timeout: 10_000 },
          )
          .catch(() => {});
        await page.waitForTimeout(700);
        const shot = join(SHOTS, `${theme}-${viewport.name}-dialog.png`);
        await page.screenshot({ path: shot });
        shots.push({ combo, theme, viewport: viewport.name, path: relative(OUT, shot) });
        check(`${combo}: dialog names the root sandbox`, text.includes("device://local"), { combo });
        check(`${combo}: dialog names the child sandbox`, text.includes("sandbox://local/support"), { combo });
        check(`${combo}: dialog names the session selection`, text.includes(SESSION_ID), { combo });
        check(`${combo}: dialog says the default refuses`, text.includes("refused by default"), { combo });
        check(`${combo}: dialog renders the server sandbox rows`, sandboxRows === 3, { combo, sandboxRows });
        check(`${combo}: dialog renders the server session row`, sessionRows === 1, { combo, sessionRows });
        check(`${combo}: no page error`, pageErrors.length === 0, { combo, pageErrors });
        check(`${combo}: no failed request`, failedRequests.length === 0, { combo, failedRequests });
      } finally {
        await context.close();
      }
    }
  }

  // --- the list changes after it was read: force must refuse, not replan ----
  const extraSessionID = "22222222-3333-4444-8555-666666666666";
  execFileSync("sqlite3", [
    tenantFile,
    `INSERT INTO sessions (tenant_id, session_id) VALUES ('${tenantID}','${extraSessionID}');
     INSERT INTO session_sandboxes (tenant_id, session_id, sandbox_id)
       VALUES ('${tenantID}','${extraSessionID}','sandbox://local/support');`,
  ]);
  const stale = await api(
    "DELETE",
    `/v1/devices/local?force=true&planHash=${encodeURIComponent(plan.planHash)}`,
  );
  const freshPlan = stale.body?.dependencies ?? {};
  const deviceAfterStale = await api("GET", "/v1/devices");
  const sandboxesAfterStale = execFileSync("sqlite3", [
    tenantFile,
    `SELECT COUNT(*) FROM sandboxes WHERE device_id = 'local';`,
  ]).toString().trim();
  const extraSelectionAfterStale = execFileSync("sqlite3", [
    tenantFile,
    `SELECT COUNT(*) FROM session_sandboxes WHERE session_id = '${extraSessionID}';`,
  ]).toString().trim();
  check("stale force answers 409", stale.status === 409, { status: stale.status, body: stale.body });
  check("stale force says the dependencies changed", stale.body?.code === "device_dependencies_changed", {
    code: stale.body?.code,
  });
  check(
    "stale refusal carries the fresh plan (two sessions)",
    freshPlan.sessions?.length === 2 && freshPlan.planHash && freshPlan.planHash !== plan.planHash,
    { sessions: freshPlan.sessions?.length, oldHash: plan.planHash, newHash: freshPlan.planHash },
  );
  check(
    "stale force deleted nothing",
    deviceAfterStale.body?.devices?.length === 1 && sandboxesAfterStale === "3" && extraSelectionAfterStale === "1",
    { devices: deviceAfterStale.body?.devices?.length, sandboxesAfterStale, extraSelectionAfterStale },
  );

  // --- confirm = force, on the desktop dark combo ---------------------------
  const context = await browser.newContext({
    viewport: { width: 1280, height: 900 },
    deviceScaleFactor: 2,
    colorScheme: "dark",
  });
  await context.addInitScript(() => {
    try {
      localStorage.setItem("keel:appearance", "dark");
      localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", "dark");
      localStorage.setItem("zcode-settings-last-section", "devices");
      localStorage.setItem("nsh:com.fde2e.keel:zcode-settings-last-section", "devices");
    } catch {
      /* no storage */
    }
  });
  const page = await context.newPage();
  page.setDefaultTimeout(20_000);
  const confirms = [];
  page.on("request", (request) => {
    if (request.method() === "DELETE" && request.url().includes("/v1/devices/")) confirms.push(request.url());
  });
  try {
    await page.goto(`${BASE}/settings`, { waitUntil: "domcontentloaded", timeout: 30_000 });
    await page.waitForSelector('[data-testid="settings-devices-list"]', { timeout: 20_000 });
    await page.locator('[data-testid="settings-device-remove-local"]').click();
    await page.waitForSelector('[data-testid="settings-devices-dialog-plan"]', { timeout: 20_000 });
    // The dialog reads the fresh plan (two sessions) after the stale refusal.
    await page.waitForFunction(
      () => document.querySelectorAll('[data-testid^="settings-devices-dialog-session-"]').length === 2,
      null,
      { timeout: 20_000 },
    );
    await page.waitForTimeout(700);
    const refreshedShot = join(SHOTS, "dark-1280-dialog-refreshed.png");
    await page.screenshot({ path: refreshedShot });
    shots.push({ combo: "1280-dark-refreshed", theme: "dark", viewport: "1280", path: relative(OUT, refreshedShot) });
    await page.locator('[data-testid="settings-devices-dialog-confirm"]').click();
    await page.waitForSelector('[data-testid="settings-devices-removed"]', { timeout: 20_000 });
    const successText = await page.locator('[data-testid="settings-devices-removed"]').innerText();
    const after = await api("GET", "/v1/devices");
    const removed = after.status === 200 && after.body?.devices?.length === 0;
    check("confirm removed the device", removed, { after: after.body });
    check(
      "confirm went through force with the refreshed plan hash",
      confirms.some((url) => url.includes("force=true") && url.includes(`planHash=${encodeURIComponent(freshPlan.planHash)}`)),
      { confirms, planHash: freshPlan.planHash },
    );
    check("success sentence names the removed device", successText.includes("local"), { successText });
  } finally {
    await context.close();
  }

  // The derived rows are gone; the session itself survived.
  const sandboxCount = execFileSync("sqlite3", [
    tenantFile,
    `SELECT COUNT(*) FROM sandboxes WHERE sandbox_id LIKE 'device://local%' OR sandbox_id LIKE 'sandbox://local/%';`,
  ]).toString().trim();
  const sessionCount = execFileSync("sqlite3", [
    tenantFile,
    `SELECT COUNT(*) FROM sessions WHERE session_id IN ('${SESSION_ID}','${extraSessionID}');`,
  ]).toString().trim();
  const selectionCount = execFileSync("sqlite3", [
    tenantFile,
    `SELECT COUNT(*) FROM session_sandboxes WHERE sandbox_id LIKE 'sandbox://local/%';`,
  ]).toString().trim();
  check("all device sandboxes removed", sandboxCount === "0", { sandboxCount });
  check("both session rows survived", sessionCount === "2", { sessionCount });
  check("session selections removed", selectionCount === "0", { selectionCount });
  check("device dependencies now 404", (await api("GET", "/v1/devices/local/dependencies")).status === 404, {});

  const covered = new Set(shots.map((shot) => shot.path.split("/").pop()));
  const uncovered = required.filter((name) => !covered.has(name));
  check("UNCOVERED=0", uncovered.length === 0, { required, uncovered });} catch (error) {
  failures.push({ name: "capture crashed", ok: false, detail: String(error?.stack || error) });
} finally {
  if (browser) await browser.close().catch(() => {});
  await cleanup();
  rmSync(work, { recursive: true, force: true });
}

const report = {
  change: "keel-work-ia",
  issue: 252,
  title: "Device → Sandbox dependency refusal, force cascade and shared GUI list",
  sourceHead: head,
  worktreeDirty: status.length > 0,
  worktreeStatus: status ? status.split("\n") : [],
  sourceHash,
  sourceHashCommand: "git ls-tree -r <sourceHead> | shasum -a 256",
  sourceTree,
  packageManifestSha256: packageManifestSha,
  packageIndexSha256: packageIndexSha,
  packageFileCount: manifest.fileCount,
  packageBuildCommand: PACKAGE_COMMAND,
  generatedAt: new Date().toISOString(),
  base: BASE,
  server: serverState,
  checks,
  shots,
  pass: failures.length === 0,
  failures,
  uncovered: checks.find((row) => row.name === "UNCOVERED=0")?.detail?.uncovered ?? required,
};
writeFileSync(join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
writeFileSync(join(OUT, "report.html"), renderHTML(report));
console.log(`report: ${join(OUT, "report.html")}`);
console.log(`${report.pass ? "PASS" : "FAIL"} — ${checks.length} checks, ${failures.length} failure(s), UNCOVERED=${report.uncovered.length}`);
if (!report.pass) process.exit(1);

function renderHTML(data) {
  const esc = (value) =>
    String(value)
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  const checks = data.checks
    .map((row) => `<tr class="${row.ok ? "ok" : "bad"}"><td>${row.ok ? "PASS" : "FAIL"}</td><td>${esc(row.name)}</td><td><code>${esc(JSON.stringify(row.detail ?? {}))}</code></td></tr>`)
    .join("\n");
  const shots = data.shots
    .map(
      (shot) => `<figure><img src="${esc(shot.path)}" alt="${esc(shot.combo)} dialog"><figcaption>${esc(shot.combo)}</figcaption></figure>`,
    )
    .join("\n");
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>#252 device dependency evidence</title>
<style>
body{font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:32px;color:#111;background:#fafafa}
h1{font-size:24px;margin:0 0 4px}h2{font-size:18px;margin:28px 0 8px}
code{font:12px/1.4 ui-monospace,SFMono-Regular,Menlo,monospace;word-break:break-word}
table{border-collapse:collapse;width:100%;background:#fff}td,th{border:1px solid #ddd;padding:6px 8px;vertical-align:top;text-align:left}
tr.bad td:first-child{color:#b00020;font-weight:700}tr.ok td:first-child{color:#0a6b2d;font-weight:700}
.facts{display:grid;grid-template-columns:max-content 1fr;gap:4px 16px;background:#fff;border:1px solid #ddd;padding:12px}
.facts dt{color:#555}.facts dd{margin:0;font-family:ui-monospace,Menlo,monospace;font-size:12px;word-break:break-all}
.gallery{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px}
figure{margin:0;background:#fff;border:1px solid #ddd;padding:8px}img{width:100%;display:block}
figcaption{font-size:12px;color:#555;margin-top:6px}
</style>
</head>
<body>
<h1>Issue #252 — device → sandbox dependency refusal / force cascade</h1>
<p><strong>${data.pass ? "PASS" : "FAIL"}</strong> · UNCOVERED=${data.uncovered.length} · ${esc(data.checks.length)} checks · generated ${esc(data.generatedAt)}</p>
<dl class="facts">
<dt>source head</dt><dd>${esc(data.sourceHead)}</dd>
<dt>source hash</dt><dd>${esc(data.sourceHash)} (${esc(data.sourceHashCommand)})</dd>
<dt>package index sha256</dt><dd>${esc(data.packageIndexSha256)}</dd>
<dt>package manifest sha256</dt><dd>${esc(data.packageManifestSha256)}</dd>
<dt>package files</dt><dd>${data.packageFileCount}</dd>
<dt>build</dt><dd>${esc(data.packageBuildCommand)}</dd>
<dt>server</dt><dd>pid ${esc(data.server.pid)} · port ${esc(data.server.port)} · stopped ${esc(data.server.stopped)} · port free after ${esc(data.server.portFreeAfter)}</dd>
<dt>worktree dirty</dt><dd>${esc(data.worktreeDirty)}</dd>
</dl>
<h2>Acceptance sentences → evidence</h2>
<ol>
<li><strong>Source unchanged ⇒ derived silent:</strong> the dependency endpoint is a pure read; the store test snapshots every device table + the event count before/after the read (SQLite and PostgreSQL). The dialog only reads the same endpoint.</li>
<li><strong>Default refuse with names and reasons:</strong> <code>keel device remove</code> answers 409 <code>device_has_dependencies</code> with the plan; the CLI test asserts the sandbox addresses, session id and reason text; the dialog screenshots show the same rows.</li>
<li><strong><code>--force</code> in one transaction, rollback on failure:</strong> store tests force-cascade and inject a failure after the derived deletes; both dialects keep every row. A stale plan hash answers <code>device_dependencies_changed</code> with the fresh plan and deletes nothing (SQLite/PG/CLI tests and the live probe above). The confirm screenshot run verifies the SQLite rows after the real HTTP path.</li>
<li><strong>GUI and force share one list:</strong> the dialog renders GET /v1/devices/{id}/dependencies and its <code>planHash</code> (the same plan the refusal/force answer carries); confirm sends that hash, and a 409 refreshes the list before re-confirming. The TUI test and the evidence stale-plan probe assert both.</li>
</ol>
<h2>Screenshots (dialog, 1280/390 × dark/light)</h2>
<div class="gallery">${shots}</div>
<h2>Checks</h2>
<table><thead><tr><th>result</th><th>check</th><th>detail</th></tr></thead><tbody>${checks}</tbody></table>
</body>
</html>
`;
}
