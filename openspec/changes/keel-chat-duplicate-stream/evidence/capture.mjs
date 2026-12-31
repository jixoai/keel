#!/usr/bin/env node
// Visual evidence for change keel-chat-duplicate-stream (issue #759).
//
// Serves two packaged web builds of the SAME evidence entry
// (`web/EvidenceChatDuplicate.tsx`, which mounts the real
// `src/screens/message-markdown.harness.tsx` → production `TurnRow` /
// `MessageResponse` / `ToolGroup`):
//
//   before: origin/main 983849172 (packaged from a clean worktree archive;
//           only the evidence entry + harness phases were copied in, the
//           product code is the base commit's);
//   after:  the branch head (clean tree; the package was built at --build-commit).
//
// Scenes (each with `#nsh-params` = host.params):
//   streaming-committed  the Owner #759 shape: a running turn with a tool card,
//                        committed segment text and an EQUAL streaming preview
//                        (the server's resume snapshot replaying the committed
//                        body on base);
//   completed            the settled turn with a full Markdown answer.
//
// Viewports: 1280×900 dark/light and 390×844 dark/light.
//
// Assertions (report.json checks; any failure exits non-zero):
//   after streaming-committed: the paragraph appears ONCE (count 1), the tool
//     card summary stays, exactly one 复制回答 action, NO user 复制, and the
//     fold caption does not repeat the paragraph;
//   before streaming-committed: the same paragraph appears TWICE and BOTH 复制
//     and 复制回答 are present (the reported defect, reproduced);
//   after completed: the paragraph appears once, one 复制回答 + one 复制;
//   no console/page errors, no horizontal overflow.
//
// Usage:
//   cd web && nsh package --target web EvidenceChatDuplicate.tsx -o /tmp/keel-759-before
//   cd web && nsh package --target web EvidenceChatDuplicate.tsx -o /tmp/keel-759-after
//   node openspec/changes/keel-chat-duplicate-stream/evidence/capture.mjs \
//     --before /tmp/keel-759-before/Keel --after /tmp/keel-759-after/Keel \
//     --build-commit <branch head sha>
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { createReadStream, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createServer as createNetServer } from "node:net";
import { dirname, extname, join, normalize, relative, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const at = args.indexOf(`--${name}`);
  return at >= 0 && args[at + 1] && !args[at + 1].startsWith("--") ? args[at + 1] : fallback;
};
const BEFORE = arg("before", "/tmp/keel-759-before/Keel");
const AFTER = arg("after", "/tmp/keel-759-after/Keel");
const PORT = Number(arg("port", "13618"));
const CHROME = process.env.CHROME_PATH || "/Users/admin/Library/Caches/ms-playwright/chromium-1259/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "/private/tmp/hive-audit-tools/node_modules/playwright-core/index.mjs";
const SHOTS = join(HERE, "shots");
const REPO = join(HERE, "../../../..");
const BUILD_COMMIT = arg("build-commit", "");
const BEFORE_COMMIT = arg("before-commit", "983849172ff2ec66c10fb33365af80c25898d84b");
const EVIDENCE_PREFIX = "openspec/changes/keel-chat-duplicate-stream/evidence/";
// Streaming scene markers. The 390 px column wraps the sentence after the
// comma, so counting the whole sentence with `split` breaks at narrow widths;
// count an unbreakable token inside the paragraph instead (`S1–S7` at U+2013).
const STREAM_MARKER = /S1\u2013S7/g;
const STREAM_LEAD = /我来把这条视频交给/g;
// Settled scene (full Markdown answer): a line only the committed answer has.
const SETTLED_MARKER_A = /第一行说明。/g;
const SETTLED_MARKER_B = /嵌套列表/g;

for (const [label, dir] of [["before", BEFORE], ["after", AFTER]]) {
  if (!existsSync(join(dir, "index.html"))) {
    console.error(`no packaged build (${label}) at ${dir}`);
    process.exit(2);
  }
}
if (!existsSync(CHROME)) {
  console.error(`no Chrome at ${CHROME}`);
  process.exit(2);
}

const sleep = (ms) => new Promise((done) => setTimeout(done, ms));
const sha256File = (file) => createHash("sha256").update(readFileSync(file)).digest("hex");
const esc = (value) =>
  String(value).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");
const git = (...cmd) => {
  try {
    return execFileSync("git", ["-C", REPO, ...cmd], { encoding: "utf8" }).trim();
  } catch {
    return "";
  }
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
  ".bin": "application/octet-stream",
};
const portIsFree = (port) =>
  new Promise((done) => {
    const probe = createNetServer();
    probe.once("error", () => done(false));
    probe.once("listening", () => probe.close(() => done(true)));
    probe.listen(port, "127.0.0.1");
  });

function startServer(root, port, params) {
  const state = { pid: process.pid, port, owned: false, stopped: false, portFreeAfter: null, log: [] };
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
      if (file.endsWith("index.html") && params) {
        const html = readFileSync(file, "utf8").replace(
          "</body>",
          `<script type="application/json" id="nsh-params">${JSON.stringify(params)}</script></body>`,
        );
        response.writeHead(200, { "content-type": "text/html; charset=utf-8", "cache-control": "no-store" });
        response.end(html);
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
      done({ server, state });
    });
  });
}

const buildFiles = (dir) =>
  readdirSync(dir)
    .filter((name) => /^(index\.html|app\..+\.js)$/.test(name))
    .sort()
    .map((name) => ({ name, sha256: sha256File(join(dir, name)) }));
// Dirty means "the packaged code differs from the bound commit". The evidence
// directory itself is written by this script, so its own untracked files are
// filtered out (status -uall lists them individually, so the filter is exact).
const dirtyOf = () => {
  const status = git("status", "--porcelain", "--untracked-files=all");
  if (!status) return [];
  return status
    .split("\n")
    .filter((line) => {
      // porcelain v1: two status columns then a space (" M path" for an
      // unstaged-only change, "M  path" when staged). The git helper trims the
      // whole output, which drops the leading space of the first line, so the
      // status prefix is stripped by a 1-2 char class + space.
      const path = line.replace(/^[ MADRCU?!]{1,2} /, "").trim().replace(/^"|"$/g, "");
      return path !== "" && !path.startsWith(EVIDENCE_PREFIX);
    });
};

const SUMMARY = {
  change: "keel-chat-duplicate-stream",
  issue: 759,
  baseCommit: BEFORE_COMMIT,
  code: {
    commit: BUILD_COMMIT || git("rev-parse", "HEAD"),
    head: git("rev-parse", "HEAD"),
    dirty: dirtyOf(),
    cleanAtCapture: dirtyOf().length === 0,
    capturedAt: new Date().toISOString(),
  },
  packages: {
    before: { path: BEFORE, indexSha256: sha256File(join(BEFORE, "index.html")), assets: buildFiles(BEFORE) },
    after: { path: AFTER, indexSha256: sha256File(join(AFTER, "index.html")), assets: buildFiles(AFTER) },
  },
  runs: [],
  checks: [],
  failures: [],
  console: [],
  harnessNoise: [],
  network: [],
};
const failures = [];
const addCheck = (name, ok, detail, run = "") => {
  const check = { name, ok: !!ok, detail, run };
  SUMMARY.checks.push(check);
  if (!ok) failures.push(check);
  return check;
};
const shaFile = (file) => sha256File(file);
const sleepMs = sleep;

const SCENE_PARAGRAPH = {
  streaming: "我来把这条视频交给",
  prefix: "我来把这条视频交给",
  settled: "第一行说明。",
};
const SCENES = [
  { id: "streaming", phase: "streaming-committed" },
  { id: "prefix", phase: "streaming-prefix" },
  { id: "settled", phase: "completed" },
];
const VARIANTS = [
  { id: "1280-dark", width: 1280, height: 900, theme: "dark" },
  { id: "1280-light", width: 1280, height: 900, theme: "light" },
  { id: "390-dark", width: 390, height: 844, theme: "dark" },
  { id: "390-light", width: 390, height: 844, theme: "light" },
];

const headCommit = git("rev-parse", "HEAD");
if (!BUILD_COMMIT) {
  console.error("--build-commit <sha> is required: the after package is built from this commit");
  process.exit(2);
}
// The bound code commit is HEAD itself or an ancestor of it (a later
// evidence-only commit does not change the packaged web tree). Anything the
// app or server changed after the build invalidates the binding.
try {
  execFileSync("git", ["-C", REPO, "merge-base", "--is-ancestor", BUILD_COMMIT, headCommit], { stdio: "ignore" });
} catch {
  console.error(`--build-commit ${BUILD_COMMIT} is not an ancestor of HEAD ${headCommit}`);
  process.exit(2);
}
const sinceBuild = git("diff", "--name-only", BUILD_COMMIT, headCommit);
if (sinceBuild) {
  const touched = sinceBuild.split("\n").filter((path) => path && !path.startsWith(EVIDENCE_PREFIX));
  if (touched.length > 0) {
    console.error(`--build-commit ${BUILD_COMMIT} is stale: files changed since the build:\n${touched.join("\n")}`);
    process.exit(2);
  }
}
if (dirtyOf().length > 0) {
  console.error(`refusing to bind evidence: tree is dirty outside the evidence directory:\n${dirtyOf().join("\n")}`);
  process.exit(2);
}

let browser = null;
const servers = [];
try {
  if (!(await portIsFree(PORT))) {
    console.error(`port ${PORT} is already in use`);
    process.exit(2);
  }
  const { chromium } = await import(pathToFileURL(PLAYWRIGHT).href);
  browser = await chromium.launch({ executablePath: CHROME, headless: true });

  for (const build of ["before", "after"]) {
    const root = build === "before" ? BEFORE : AFTER;
    for (const scene of SCENES) {
      const { server, state } = await startServer(root, PORT, { scenario: "running", phase: scene.phase });
      servers.push({ server, state });
      const base = `http://127.0.0.1:${PORT}`;
      for (const variant of VARIANTS) {
        const runName = `${build}/${scene.id}/${variant.id}`;
        const run = { name: runName, viewport: { width: variant.width, height: variant.height }, theme: variant.theme, scene: scene.id, shots: [] };
        const context = await browser.newContext({
          viewport: { width: variant.width, height: variant.height },
          deviceScaleFactor: 1,
          colorScheme: variant.theme,
          locale: "zh-CN",
        });
        await context.addInitScript((value) => {
          try {
            localStorage.setItem("keel:appearance", value);
            localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", value);
            localStorage.setItem("nsh:com.fde2e.keel:keel:locale", "zh-CN");
            localStorage.setItem("keel:locale", "zh-CN");
          } catch {
            /* no storage */
          }
        }, variant.theme);
        const page = await context.newPage();
        const badResponses = [];
        page.on("response", (response) => {
          if (response.status() >= 400) badResponses.push({ status: response.status(), url: response.url() });
        });
        page.on("console", (message) => {
          if (message.type() !== "error") return;
          // The harness mounts the app without an HTTP stub: its startup
          // `GET /v1/auth/session` probe 404s on the static evidence server.
          // That single harness-only 404 is recorded as noise, not an error.
          const onlyAuthProbe =
            /404/.test(message.text()) &&
            badResponses.length > 0 &&
            badResponses.every((r) => r.status === 404 && r.url.endsWith("/v1/auth/session"));
          if (onlyAuthProbe) {
            SUMMARY.harnessNoise.push({ text: message.text(), url: page.url(), run: runName });
            return;
          }
          SUMMARY.console.push({ text: message.text(), url: page.url(), run: runName });
        });
        page.on("pageerror", (error) => SUMMARY.console.push({ text: String(error), url: page.url(), run: runName }));
        page.on("requestfailed", (request) => {
          SUMMARY.network.push({ url: request.url(), error: request.failure()?.errorText ?? "", run: runName });
        });
        try {
          await page.goto(base, { waitUntil: "domcontentloaded", timeout: 30_000 });
          await page.waitForFunction(() => document.body && document.body.innerText.includes("Keel"), { timeout: 20_000 }).catch(() => {});
          await sleepMs(1200);
          const probe = await page.evaluate(() => {
            const text = document.body.innerText ?? "";
            const labeled = (label) =>
              document.querySelectorAll(`[role="button"][aria-label=${JSON.stringify(label)}]`).length;
            const root = document.querySelector("#app > *") ?? document.body;
            const schemeClass = [...root.classList].find((c) => c.startsWith("nsh-scheme-")) ?? "";
            // The harness root View paints `color.background`; find the first
            // painted surface under the app root (transparent wrappers skip).
            let bg = "rgba(0, 0, 0, 0)";
            for (const el of [root, ...root.querySelectorAll("*")]) {
              const value = getComputedStyle(el).backgroundColor;
              if (value && value !== "rgba(0, 0, 0, 0)" && value !== "transparent") {
                bg = value;
                break;
              }
            }
            const rgb = /^rgba?\((\d+),\s*(\d+),\s*(\d+)/.exec(bg);
            const luminance = rgb ? (0.2126 * Number(rgb[1]) + 0.7152 * Number(rgb[2]) + 0.0722 * Number(rgb[3])) / 255 : null;
            return {
              text,
              copyTexts: labeled("复制"),
              copyAnswers: labeled("复制回答"),
              copyCode: labeled("复制代码"),
              running: (text.match(/运行中/g) ?? []).length,
              schemeClass,
              background: bg,
              luminance,
              scrollWidth: document.body.scrollWidth,
              clientWidth: document.documentElement.clientWidth,
            };
          });
          const shot = join(SHOTS, `${build}-${scene.id}-${variant.id}.png`);
          await page.screenshot({ path: shot, fullPage: false });
          run.shots.push(relative(HERE, shot));
          const paragraphs = (probe.text.match(STREAM_MARKER) ?? []).length;
          const captionRepeats = (probe.text.match(STREAM_LEAD) ?? []).length;
          // Prefix scene (P1-1): the partial is ANSWER_TEXT.slice(0,4) =
          // "我来把这"; on base it renders as a second block beside the committed
          // paragraph, so "我来把" occurs twice; after the fix it is hidden and
          // occurs once (inside the committed paragraph).
          const prefixMarkers = (probe.text.match(/我来把/g) ?? []).length;
          const settledParagraphs = (probe.text.match(SETTLED_MARKER_A) ?? []).length;
          const settledNested = (probe.text.match(SETTLED_MARKER_B) ?? []).length;
          const sceneParagraph = SCENE_PARAGRAPH[scene.id] ?? "";
          const pointerShots = [];
          let hoverProbe = null;
          if (scene.id === "streaming") {
            // Pointer over the reply (the Owner's cursor rested on the answer):
            // only the reply's pinned action line stays — no second copy.
            const paragraph = page.getByText(sceneParagraph, { exact: false }).first();
            const paragraphBox = await paragraph.boundingBox();
            if (paragraphBox) {
              await page.mouse.move(paragraphBox.x + paragraphBox.width / 2, paragraphBox.y + paragraphBox.height / 2);
              await sleepMs(400);
              const hovered = await page.evaluate(() => {
                const visible = (el) => {
                  for (let node = el; node && node !== document.body; node = node.parentElement) {
                    const style = getComputedStyle(node);
                    if (Number(style.opacity) === 0 || style.visibility === "hidden" || style.display === "none") return false;
                  }
                  return true;
                };
                const labels = [...document.querySelectorAll('[role="button"][aria-label]')]
                  .filter(visible)
                  .map((node) => node.getAttribute("aria-label"));
                return {
                  labels,
                  copy: labels.filter((label) => label === "复制").length,
                  copyAnswer: labels.filter((label) => label === "复制回答").length,
                };
              });
              hoverProbe = hovered;
              const hoverShot = join(SHOTS, `${build}-${scene.id}-${variant.id}-hover-reply.png`);
              await page.screenshot({ path: hoverShot, fullPage: false });
              pointerShots.push(relative(HERE, hoverShot));
              await page.mouse.move(0, 0);
            }
          }
          run.probe = {
            schemeClass: probe.schemeClass,
            background: probe.background,
            luminance: probe.luminance,
            copyTexts: probe.copyTexts,
            copyAnswers: probe.copyAnswers,
            copyCode: probe.copyCode,
            paragraphs,
            captionRepeats,
            prefixMarkers,
            settledParagraphs,
            settledNested,
            running: probe.running,
            hover: hoverProbe,
            text: probe.text.slice(0, 400),
          };
          run.shots.push(...pointerShots);
          if (build === "after" && scene.id === "streaming") {
            addCheck("after streaming: paragraph renders once", paragraphs === 1, { paragraphs }, runName);
            addCheck("after streaming: hovering the reply reveals only the one 复制回答", hoverProbe?.copy === 0 && hoverProbe?.copyAnswer === 1, { hover: hoverProbe }, runName);
            addCheck("after streaming: tool card stays in the turn", probe.text.includes("1 个工具，全部完成"), { text: probe.text.slice(0, 240) }, runName);
            addCheck("after streaming: exactly one 复制回答", probe.copyAnswers === 1, { copyAnswers: probe.copyAnswers, copyTexts: probe.copyTexts }, runName);
            addCheck("after streaming: no user 复制 (suppressed while running with an answer)", probe.copyTexts === 0, { copyTexts: probe.copyTexts }, runName);
            addCheck("after streaming: caption does not repeat the paragraph", captionRepeats === 1, { captionRepeats }, runName);
          }
          if (build === "before" && scene.id === "streaming") {
            addCheck("before streaming: paragraph rendered twice (defect reproduced)", paragraphs === 2, { paragraphs }, runName);
            addCheck("before streaming: both 复制 and 复制回答 present (double copy)", probe.copyTexts === 1 && probe.copyAnswers === 1, { copyTexts: probe.copyTexts, copyAnswers: probe.copyAnswers }, runName);
            addCheck("before streaming: hovering the reply surfaces BOTH copies (defect reproduced)", hoverProbe?.copy === 1 && hoverProbe?.copyAnswer === 1, { hover: hoverProbe }, runName);
          }
          if (build === "after" && scene.id === "prefix") {
            addCheck("after prefix: full committed paragraph stays once (P1-1)", paragraphs === 1, { paragraphs, prefixMarkers }, runName);
            addCheck("after prefix: truncated partial is hidden (no second block)", prefixMarkers === 1, { prefixMarkers }, runName);
          }
          if (build === "before" && scene.id === "prefix") {
            addCheck("before prefix: base paints the truncated partial beside the committed paragraph (P1-1 defect reproduced)", paragraphs === 1 && prefixMarkers === 2, { paragraphs, prefixMarkers }, runName);
          }
          if (build === "after" && scene.id === "settled") {
            addCheck("after settled: paragraph renders once", settledParagraphs === 1 && settledNested === 1, { settledParagraphs, settledNested }, runName);
            addCheck("after settled: one 复制回答 + one 复制", probe.copyAnswers === 1 && probe.copyTexts === 1, { copyAnswers: probe.copyAnswers, copyTexts: probe.copyTexts }, runName);
            addCheck("after settled: caption does not repeat the answer", captionRepeats === 0, { captionRepeats }, runName);
          }
          if (build === "before" && scene.id === "settled") {
            addCheck("before settled: paragraph renders once", settledParagraphs === 1 && settledNested === 1, { settledParagraphs, settledNested }, runName);
            addCheck("before settled: one 复制回答 + one 复制", probe.copyAnswers === 1 && probe.copyTexts === 1, { copyAnswers: probe.copyAnswers, copyTexts: probe.copyTexts }, runName);
          }
          const expectedScheme = variant.theme === "dark" ? "nsh-scheme-dark" : "nsh-scheme-light";
          addCheck(`${runName}: app rendered the ${variant.theme} appearance`, probe.schemeClass === expectedScheme && (variant.theme === "dark" ? probe.luminance < 0.2 : probe.luminance > 0.8), { schemeClass: probe.schemeClass, background: probe.background, luminance: probe.luminance }, runName);
          addCheck(`${runName}: no horizontal overflow`, probe.scrollWidth <= probe.clientWidth + 1, { scrollWidth: probe.scrollWidth, clientWidth: probe.clientWidth }, runName);
        } finally {
          run.checks = SUMMARY.checks.filter((c) => c.run === runName);
          SUMMARY.runs.push(run);
          await context.close();
        }
      }
      await new Promise((done) => server.close(done));
      state.portFreeAfter = await portIsFree(PORT);
      servers.pop();
    }
  }
} finally {
  try {
    await browser?.close();
  } catch {
    /* already closed */
  }
  for (const { server, state } of servers) {
    try {
      await new Promise((done) => server.close(done));
    } catch {
      /* already closed */
    }
    state.portFreeAfter = await portIsFree(PORT);
  }
}

// The after package is bound to a code commit that is HEAD or an ancestor of
// it (a later evidence-only commit does not change the packaged tree), and
// the tree was clean at capture.
const buildIsAncestor = (() => {
  try {
    execFileSync("git", ["-C", REPO, "merge-base", "--is-ancestor", SUMMARY.code.commit, SUMMARY.code.head], { stdio: "ignore" });
    return true;
  } catch {
    return false;
  }
})();
const filesSinceBuild = git("diff", "--name-only", SUMMARY.code.commit, SUMMARY.code.head)
  .split("\n")
  .filter((path) => path && !path.startsWith(EVIDENCE_PREFIX));
addCheck(
  "provenance: after package bound to the code commit and tree clean at capture",
  buildIsAncestor && filesSinceBuild.length === 0 && SUMMARY.code.cleanAtCapture,
  { commit: SUMMARY.code.commit, head: SUMMARY.code.head, buildIsAncestor, filesSinceBuild, dirty: SUMMARY.code.dirty },
  "all",
);
addCheck("no unexpected console/page errors", SUMMARY.console.length === 0, { count: SUMMARY.console.length, sample: SUMMARY.console.slice(0, 3) }, "all");
addCheck("no failed network requests", SUMMARY.network.length === 0, { count: SUMMARY.network.length, sample: SUMMARY.network.slice(0, 3) }, "all");
SUMMARY.failures = failures;
SUMMARY.summary = {
  captures: SUMMARY.runs.length,
  checks: SUMMARY.checks.length,
  failed: failures.length,
  consoleErrors: SUMMARY.console.length,
  harnessNoise: SUMMARY.harnessNoise.length,
  networkFailures: SUMMARY.network.length,
};
createDirSafe(SHOTS);
writeFileSync(join(HERE, "report.json"), `${JSON.stringify(SUMMARY, null, 2)}\n`);
const rows = SUMMARY.runs
  .map(
    (run) =>
      `<tr><td>${esc(run.name)}</td><td>${esc(run.probe?.paragraphs ?? "")}</td><td>${esc(run.probe?.captionRepeats ?? "")}</td><td>${esc(run.probe?.copyTexts)}</td><td>${esc(run.probe?.copyAnswers)}</td><td>${esc(run.probe?.schemeClass)}<br><code>${esc(run.probe?.background)}</code></td><td>${run.shots
        .map((shot) => `<img src="./${esc(shot)}" width="320">`)
        .join("")}</td></tr>`,
  )
  .join("\n");
const checkRows = SUMMARY.checks
  .map(
    (check) =>
      `<tr><td>${check.ok ? "PASS" : "FAIL"}</td><td>${esc(check.run)}</td><td>${esc(check.name)}</td><td><code>${esc(JSON.stringify(check.detail))}</code></td></tr>`,
  )
  .join("\n");
writeFileSync(
  join(HERE, "report.html"),
  `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>keel #759 duplicate stream evidence</title><style>
body{font-family:system-ui;padding:24px;background:#111;color:#eee;max-width:1500px;margin:0 auto}
code{font-family:ui-monospace,Menlo,monospace;font-size:12px;background:#222;padding:1px 4px;border-radius:4px}
table{border-collapse:collapse;width:100%}td,th{border:1px solid #444;padding:8px;vertical-align:top;font-size:13px}
img{display:block;margin:4px 0;border:1px solid #333}
</style></head><body>
<h1>keel #759 · 流式回答只渲染一份正文 + 每消息一处复制（before → after）</h1>
<p>Issue: <a href="https://github.com/jixoai/keel/issues/759">#759</a> · base <code>${SUMMARY.baseCommit}</code> · after code commit <code>${SUMMARY.code.commit}</code> · clean tree at capture <code>${SUMMARY.code.cleanAtCapture}</code> (dirty <code>${JSON.stringify(SUMMARY.code.dirty)}</code>) · captured <code>${SUMMARY.code.capturedAt}</code></p>
<p>Before = <code>origin/main</code> packaged build with the same harness entry; after = branch head packaged build. Scenes: <code>streaming</code> = running turn with tool card + committed text + equal streaming preview (the Owner #759 state); <code>settled</code> = completed turn with the full Markdown answer. Viewports 1280×900 / 390×844, dark / light; each row also captures the pointer resting on the reply paragraph (<code>-hover-reply.png</code>).</p>
<h2>Runs</h2>
<table><tr><th>run</th><th>paragraph count</th><th>caption repeats</th><th>复制 (user)</th><th>复制回答</th><th>appearance</th><th>screenshots</th></tr>
${rows}</table>
<h2>Checks (${SUMMARY.checks.filter((c) => c.ok).length}/${SUMMARY.checks.length} passed, failures ${failures.length})</h2>
<table><tr><th>status</th><th>run</th><th>check</th><th>detail</th></tr>
${checkRows}</table>
<p>Console errors: ${SUMMARY.console.length} · harness-only 404 noise (GET /v1/auth/session, no stub on static evidence server): ${SUMMARY.harnessNoise.length} · network failures: ${SUMMARY.network.length}</p>
</body></html>
`,
);
console.log(`captures: ${SUMMARY.runs.length}, checks: ${SUMMARY.checks.filter((c) => c.ok).length}/${SUMMARY.checks.length}, failed: ${failures.length}`);
if (failures.length) {
  for (const failure of failures) console.error("FAIL", failure.name, JSON.stringify(failure.detail));
  process.exit(1);
}

function createDirSafe(dir) {
  mkdirSync(dir, { recursive: true });
}
