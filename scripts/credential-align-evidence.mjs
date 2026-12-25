#!/usr/bin/env node
// Browser evidence for keel-credential-prefix-align (issue #77): the credential
// row's `secret ▾` prefix and the `provider_aiweb` input on one center axis.
//
//   cd web && nsh package --target web -o /tmp/keel-credential-after
//   node scripts/credential-align-evidence.mjs after
//   E2E_DIST=/tmp/keel-credential-before/Keel \
//     node scripts/credential-align-evidence.mjs before
//
// The script serves the packaged build itself (a loopback port from the
// project's 13610–13799 range, chosen free and released on exit), drives the
// real Settings › 模型接入 › Provider 配置 › 凭据 row through the demo fixture
// transport (`?fixture=1`, no real key), and writes, per viewport:
//   · one PNG of the provider dialog at the credential row,
//   · the prefix / input boxes plus their top, height and centerY,
//   · the pass/fail of the one contract (same centerY, heights within 1px).
// It writes geometry.json and report.json, never an HTML report.
import { createReadStream, existsSync, mkdirSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { join } from "node:path";
import { createRequire } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";

const REPO = fileURLToPath(new URL("../", import.meta.url));
const PHASE = process.argv[2] === "before" ? "before" : "after";
const CHANGE = "keel-credential-prefix-align";
/** The change's evidence directory: the live change while it is open, its
 * archive entry once it is archived. The command in docs/UI-ALIGNMENT.md stays
 * the same either way. */
const evidenceRoot = () => {
  const live = join(REPO, "openspec/changes", CHANGE);
  if (existsSync(live)) return join(live, "evidence");
  const archive = join(REPO, "openspec/changes/archive");
  const entry = existsSync(archive)
    ? readdirSync(archive).find((name) => name.endsWith(`-${CHANGE}`))
    : undefined;
  return entry ? join(archive, entry, "evidence") : join(REPO, "openspec/changes", CHANGE, "evidence");
};
const OUT = process.env.E2E_EVIDENCE || join(evidenceRoot(), PHASE);
mkdirSync(OUT, { recursive: true });
for (const file of readdirSync(OUT)) if (file.endsWith(".png") || file.endsWith(".json")) rmSync(join(OUT, file), { force: true });

const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const requireFromHere = createRequire(import.meta.url);
const loadPlaywright = async () => {
  if (PLAYWRIGHT.endsWith(".mjs") || PLAYWRIGHT.endsWith(".js")) return import(pathToFileURL(PLAYWRIGHT).href);
  try {
    return requireFromHere(requireFromHere.resolve("playwright-core"));
  } catch {
    return requireFromHere(PLAYWRIGHT);
  }
};

const dist = process.env.E2E_DIST || join(REPO, "web/dist/web/keel/Keel");
if (!existsSync(join(dist, "index.html"))) {
  throw new Error(`no packaged build at ${dist}; run: cd web && nsh package --target web -o web/dist/web/keel`);
}

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".webmanifest": "application/manifest+json",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
  ".bin": "application/octet-stream",
  ".txt": "text/plain; charset=utf-8",
};

// The port is chosen free inside the project's range and the server is closed
// in the finally block: no daemon outlives this run.
const pickPort = () => {
  for (let port = Number(process.env.E2E_PORT || 13661); port <= 13679; port++) {
    try {
      const probe = createServer();
      probe.listen(port, "127.0.0.1");
      probe.close();
      return port;
    } catch {
      // in use; try the next one
    }
  }
  throw new Error("no free loopback port in 13661..13679");
};

const serve = (port, root) =>
  new Promise((resolve, reject) => {
    const server = createServer((request, response) => {
      const parsed = new URL(request.url || "/", `http://127.0.0.1:${port}`);
      let path = decodeURIComponent(parsed.pathname);
      let file = join(root, path);
      if (path.endsWith("/")) file = join(file, "index.html");
      try {
        if (!statSync(file).isFile()) throw new Error("not a file");
      } catch {
        if (!path.includes(".")) file = join(root, "index.html");
        else {
          response.writeHead(404, { "Content-Type": "text/plain" });
          response.end("not found");
          return;
        }
      }
      response.writeHead(200, {
        "Content-Type": MIME[file.slice(file.lastIndexOf("."))] || "application/octet-stream",
        "Cache-Control": "no-store",
      });
      createReadStream(file).pipe(response);
    });
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => resolve(server));
  });

const VIEWPORTS = [
  { width: 1280, height: 900 },
  { width: 390, height: 844 },
];

const round = (value) => Math.round(value * 100) / 100;

/** The prefix text row and the input inside the credential reference field,
 * plus the shell that holds them. `[data-testid]` is stable: the kit writes
 * `testID` to the DOM testid, and the ghost Select's trigger row is
 * `role="combobox"` inside the prefix's own view. */
const measure = (page) =>
  page.evaluate(() => {
    const pick = (element) => {
      if (!element) return null;
      const rect = element.getBoundingClientRect();
      return {
        top: Math.round(rect.top * 100) / 100,
        height: Math.round(rect.height * 100) / 100,
        left: Math.round(rect.left * 100) / 100,
        width: Math.round(rect.width * 100) / 100,
        centerY: Math.round((rect.top + rect.height / 2) * 100) / 100,
        bottom: Math.round(rect.bottom * 100) / 100,
      };
    };
    const shell = document.querySelector('[data-testid="provider-config-credential-reference"]');
    if (!shell) return { missing: "provider-config-credential-reference" };
    const prefix = document.querySelector('[data-testid="provider-config-credential-kind"]');
    const prefixRow = prefix?.querySelector('[role="combobox"]') ?? null;
    const input = shell.querySelector("input");
    const text = prefix ? [...prefix.querySelectorAll("span")].find((span) => span.textContent?.trim()) ?? null : null;
    return {
      shell: pick(shell),
      prefix: pick(prefix),
      prefixRow: pick(prefixRow),
      prefixText: pick(text),
      input: pick(input),
      shellStyle: shell ? { display: getComputedStyle(shell).display, height: getComputedStyle(shell).height } : null,
    };
  });

const report = {
  change: CHANGE,
  issue: 77,
  phase: PHASE,
  generatedAt: new Date().toISOString(),
  dist,
  distIndex: statSync(join(dist, "index.html")).mtime.toISOString(),
  // The contract (issue #77): the prefix's text row and the input share one
  // centerY, and their heights differ by at most 1px (the shell's edges).
  contract: { maxCenterDelta: 0, maxHeightDelta: 1 },
  viewports: [],
  pass: false,
};

const { chromium } = await loadPlaywright();
const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const port = pickPort();
const server = await serve(port, dist);
const base = `http://127.0.0.1:${port}`;
report.base = base;
report.port = port;

try {
  for (const viewport of VIEWPORTS) {
    const context = await browser.newContext({ viewport, deviceScaleFactor: 2 });
    const page = await context.newPage();
    const failures = [];
    const entry = { viewport: `${viewport.width}x${viewport.height}`, failures, shots: [] };
    report.viewports.push(entry);
    const push = (label, detail) => {
      failures.push({ label, detail });
      console.error(`FAIL ${entry.viewport} ${label}${detail ? `: ${JSON.stringify(detail)}` : ""}`);
    };
    page.on("pageerror", (error) => push("page error", error.message));
    page.on("console", (message) => {
      if (message.type() === "error") push("console error", message.text().slice(0, 200));
    });

    try {
      await page.goto(`${base}/settings?fixture=1`, { waitUntil: "load" });
      const card = page.locator('[data-testid="provider-configure-s2api"]');
      await card.waitFor({ state: "visible", timeout: 30_000 });
      await card.scrollIntoViewIfNeeded();
      await card.click();
      await page.locator('[data-testid="provider-config-dialog"]').waitFor({ state: "visible", timeout: 30_000 });
      // The credential row is the issue's surface: reference mode, the secret
      // prefix and a typed `provider_aiweb` name.
      const reference = page.locator('[data-testid="provider-config-credential-reference"]');
      await reference.waitFor({ state: "visible", timeout: 30_000 });
      await page.getByText("凭据引用", { exact: true }).first().click();
      await reference.scrollIntoViewIfNeeded();
      // The prefix says `secret ▾` — the state the Owner's screenshot showed.
      // The kit Select's press target is the role="combobox" row inside the
      // prefix's view; the list's rows are role="option". The kind is chosen
      // before typing: choosing it resets the query by design.
      const kind = page.locator('[data-testid="provider-config-credential-kind"]');
      if ((await kind.innerText()).trim() !== "secret") {
        await kind.locator('[role="combobox"]').click();
        const option = page.locator('[role="option"]').filter({ hasText: /^secret$/ });
        await option.waitFor({ state: "visible", timeout: 10_000 });
        await option.click();
        await page.waitForTimeout(300);
      }
      // The one editable control in the shell: focus it and type the reference
      // name. This is the Owner's screenshot state — `secret ▾` before a typed
      // `provider_aiweb` (the list is open below the field, outside the crop).
      const field = reference.locator("input");
      await field.click();
      await field.type("provider_aiweb");
      await page.waitForTimeout(400);

      const geometry = await measure(page);
      entry.geometry = geometry;
      if (geometry.missing) throw new Error(`no credential reference shell: ${geometry.missing}`);
      const prefixRow = geometry.prefixRow;
      const input = geometry.input;
      if (!prefixRow || !input) throw new Error("the prefix row or the input was not measured");
      const centerDelta = round(Math.abs(prefixRow.centerY - input.centerY));
      const heightDelta = round(Math.abs(prefixRow.height - input.height));
      const verdict = {
        prefixRowCenterY: prefixRow.centerY,
        inputCenterY: input.centerY,
        centerDelta,
        prefixRowHeight: prefixRow.height,
        inputHeight: input.height,
        heightDelta,
        ok: centerDelta <= report.contract.maxCenterDelta && heightDelta <= report.contract.maxHeightDelta,
      };
      entry.verdict = verdict;
      if (!verdict.ok) push("prefix/input share one center axis", verdict);

      // The input is a name the reference grammar accepts: the typed value is
      // in the field, and the prefix reads `secret`.
      entry.inputValue = await page.evaluate(() => document.querySelector('[data-testid="provider-config-credential-reference"] input')?.value ?? null);
      if (entry.inputValue !== "provider_aiweb") push("typed reference is in the input", entry.inputValue);
      entry.prefixText = (await kind.innerText()).trim();
      if (entry.prefixText !== "secret") push("prefix reads the secret kind", entry.prefixText);

      const shot = join(OUT, `credential-${entry.viewport}.png`);
      // The credential field's own box is the reference shell plus its label;
      // the shell is the stable testID anchor.
      const shellBox = await reference.boundingBox();
      // A tight crop: the credential row (label, prefix, input) and nothing
      // that the open list would paint below it.
      const clip = shellBox
        ? { x: 0, y: Math.max(0, shellBox.y - 72), width: viewport.width, height: Math.min(viewport.height, shellBox.height + 84) }
        : undefined;
      await page.screenshot({ path: shot, clip });
      entry.shots.push(shot.replace(REPO, ""));
      await page.screenshot({ path: join(OUT, `dialog-${entry.viewport}.png`), fullPage: false });
      entry.shots.push(join(OUT, `dialog-${entry.viewport}.png`).replace(REPO, ""));
    } finally {
      await context.close();
    }
  }
  report.pass = report.viewports.every((entry) => entry.failures.length === 0 && entry.verdict?.ok);
} finally {
  await browser.close();
  await new Promise((resolve) => server.close(resolve));
}

const geometry = {
  change: CHANGE,
  issue: 77,
  phase: PHASE,
  generatedAt: report.generatedAt,
  distIndex: report.distIndex,
  contract: report.contract,
  viewports: report.viewports.map((entry) => ({ viewport: entry.viewport, geometry: entry.geometry, verdict: entry.verdict })),
  pass: report.pass,
};
writeFileSync(join(OUT, "geometry.json"), `${JSON.stringify(geometry, null, 2)}\n`);
writeFileSync(join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);

console.log(`credential-align: ${PHASE} — ${report.pass ? "PASS" : "FAIL"} (${OUT.replace(REPO, "")})`);
for (const entry of report.viewports) {
  const v = entry.verdict;
  console.log(
    `  ${entry.viewport} prefix row ${v?.prefixRowHeight}px centerY ${v?.prefixRowCenterY} · input ${v?.inputHeight}px centerY ${v?.inputCenterY} · Δcenter ${v?.centerDelta} Δheight ${v?.heightDelta} → ${v?.ok ? "ok" : "MISALIGNED"}`,
  );
  console.log(`    shots: ${entry.shots.join(", ")}`);
  for (const failure of entry.failures) console.log(`    FAIL ${failure.label}${failure.detail ? ` ${JSON.stringify(failure.detail)}` : ""}`);
}
console.log(`  geometry: ${join(OUT, "geometry.json").replace(REPO, "")}`);
process.exit(report.pass ? 0 : 1);
