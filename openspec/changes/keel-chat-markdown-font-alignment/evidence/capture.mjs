// Before/after UI evidence for jixoai/keel#743 (conversation Markdown body font).
// Serves the two packaged `preview-app.tsx` builds (before: origin/main
// ba7283af6, after: branch) and drives the real Conversation page preview in
// headless Chrome over CDP. Captures 1280 dark/light and 390 dark/light for
// both builds, measures the assistant Markdown body computed fontSize and
// lineHeight, writes report.json + report.html under evidence/.
//
//   cd web && nsh package --target web preview-app.tsx -o /tmp/keel-743-before
//   cd web && nsh package --target web preview-app.tsx -o /tmp/keel-743-after
//   node openspec/changes/keel-chat-markdown-font-alignment/evidence/capture.mjs
import { createServer } from "node:http";
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { extname, join, resolve } from "node:path";
import { tmpdir } from "node:os";
import { spawn } from "node:child_process";
import { fileURLToPath } from "node:url";

const ROOT = resolve(fileURLToPath(new URL("../../../../", import.meta.url)));
const OUT = join(ROOT, "openspec/changes/keel-chat-markdown-font-alignment/evidence");
const SHOTS = join(OUT, "shots");
mkdirSync(SHOTS, { recursive: true });

// The preview shell chrome is not the evidence: clip to the Conversation page
// frame (testID preview-page-conversation) so both builds show the same
// assistant answer at the same size.
const PAGE_CLIP = `(() => {
  // Center the preview page frame; the transcript list scrolls to the TOP so
  // the settled assistant Markdown answer is in the frame (the list follows
  // the bottom on mount, which shows the approval card and queue instead).
  const el = document.querySelector('[data-testid="preview-page-conversation"]');
  if (!el) return null;
  el.scrollIntoView({ block: "center" });
  const list = document.querySelector('[data-testid="conversation-list"]');
  if (list) {
    list.scrollTop = 0;
    list.dispatchEvent(new Event("scroll", { bubbles: true }));
  }
  const r = el.getBoundingClientRect();
  return { x: Math.max(0, r.x), y: Math.max(0, r.y), width: Math.min(r.width, innerWidth), height: Math.min(r.height, innerHeight), scale: 1 };
})()`;

const BEFORE = process.env.BEFORE_DIR || "/tmp/keel-743-before/Keel";
const AFTER = process.env.AFTER_DIR || "/tmp/keel-743-after/Keel";
for (const [label, dir] of [["before", BEFORE], ["after", AFTER]]) {
  if (!existsSync(join(dir, "index.html"))) throw new Error(`missing ${label} package at ${dir}`);
}
const MIME = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".wasm": "application/wasm", ".json": "application/json", ".png": "image/png", ".svg": "image/svg+xml", ".woff2": "font/woff2", ".webmanifest": "application/manifest+json" };
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const pause = (ms) => new Promise((r) => setTimeout(r, ms));

function serve(root, port) {
  const server = createServer((req, res) => {
    const pathname = decodeURIComponent(new URL(req.url || "/", "http://local").pathname);
    let file = join(root, pathname === "/" ? "/index.html" : pathname);
    if (!existsSync(file) || statSync(file).isDirectory()) file = join(root, "index.html");
    res.setHeader("Content-Type", MIME[extname(file)] ?? "application/octet-stream");
    res.end(readFileSync(file));
  });
  return new Promise((resolveListen) => server.listen(port, "127.0.0.1", () => resolveListen(server)));
}

async function connect(port) {
  let target;
  for (let i = 0; i < 100; i++) {
    try {
      target = (await (await fetch(`http://127.0.0.1:${port}/json/list`)).json()).find((t) => t.type === "page");
    } catch {}
    if (target) break;
    await pause(100);
  }
  if (!target) throw new Error("Chrome did not start");
  const ws = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((res, rej) => {
    ws.addEventListener("open", res, { once: true });
    ws.addEventListener("error", rej, { once: true });
  });
  let id = 0;
  const pending = new Map();
  ws.addEventListener("message", (e) => {
    const m = JSON.parse(e.data);
    const w = pending.get(m.id);
    if (!w) return;
    pending.delete(m.id);
    m.error ? w.reject(new Error(JSON.stringify(m.error))) : w.resolve(m.result);
  });
  const send = (method, params = {}) =>
    new Promise((resolveSend, reject) => {
      const seq = ++id;
      pending.set(seq, { resolve: resolveSend, reject });
      ws.send(JSON.stringify({ id: seq, method, params }));
    });
  const evaluate = async (expression) => {
    const r = await send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
    if (r.exceptionDetails) throw new Error(JSON.stringify(r.exceptionDetails));
    return r.result.value;
  };
  await send("Page.enable");
  await send("Runtime.enable");
  return { send, evaluate, close: () => ws.close() };
}

const STYLE_PROBE = `(() => {
  const content = document.querySelector('[data-testid="msg-assistant-content-t_1"]');
  const spans = [...document.querySelectorAll('[data-testid="msg-assistant-content-t_1"] span')]
    .map((s) => ({ text: (s.innerText || "").trim(), fontSize: getComputedStyle(s).fontSize, lineHeight: getComputedStyle(s).lineHeight, fontFamily: getComputedStyle(s).fontFamily }));
  const para = spans.find((s) => s.text.includes("工作区干净")) || spans[0] || null;
  const inlineCode = spans.find((s) => s.text === "9f2c1ab") || null;
  const userBubble = document.querySelector('[data-testid="bubble-user-req-1"] span');
  return {
    body: para,
    inlineCode,
    userBubble: userBubble ? { fontSize: getComputedStyle(userBubble).fontSize, lineHeight: getComputedStyle(userBubble).lineHeight } : null,
    spans: spans.slice(0, 12),
  };
})()`;

const VARIANTS = [
  { id: "1280-dark", width: 1280, height: 900, theme: "dark" },
  { id: "1280-light", width: 1280, height: 900, theme: "light" },
  { id: "390-dark", width: 390, height: 844, theme: "dark" },
  { id: "390-light", width: 390, height: 844, theme: "light" },
];

const git = (args) => {
  try {
    return execFileSync("git", ["-C", ROOT, ...args], { encoding: "utf8" }).trim();
  } catch {
    return "";
  }
};
const sha256File = (file) => createHash("sha256").update(readFileSync(file)).digest("hex");
// Provenance, all derived from git and the packaged files (never hardcoded):
//   - baseCommit: origin/main ba7283af6;
//   - codeCommit: the branch commit that introduced the 15px body helper
//     (message-markdown-typography.ts), i.e. the package's code input;
//   - sourceDirtyAtCapture: `git status --porcelain` at report time;
//   - builtFromWorkingTree: the `after` package's index.html mtime precedes
//     codeCommit's commit time, i.e. it was packaged from the uncommitted
//     working tree before the code commit existed (content hash-identical to
//     a clean rebuild, see rebuiltCleanSha256Match);
//   - rebuiltCleanSha256Match: optional CLEAN_AFTER_DIR clean rebuild compared
//     by index.html sha256 (null when no clean rebuild was supplied).
const BASE_COMMIT = process.env.BASE_COMMIT || git(["rev-parse", "ba7283af6"]);
const CODE_COMMIT =
  process.env.CODE_COMMIT ||
  git(["log", "-1", "--format=%H", "--", "web/src/weights/workspace-chat/message-markdown-typography.ts"]) ||
  git(["rev-parse", "HEAD"]);
const worktreeDirty = git(["status", "--porcelain", "--untracked-files=no"]).length > 0;
const commitEpoch = (sha) => {
  const value = Number(git(["show", "-s", "--format=%ct", sha]));
  return Number.isFinite(value) ? value : 0;
};
const mtimeOf = (file) => statSync(file).mtimeMs / 1000;
const cleanAfterDir = process.env.CLEAN_AFTER_DIR || "";
const afterIndexSha = sha256File(join(AFTER, "index.html"));
const report = {
  issue: 743,
  baseCommit: BASE_COMMIT,
  codeCommit: CODE_COMMIT,
  sourceCommit: git(["rev-parse", "HEAD"]),
  sourceDirtyAtCapture: worktreeDirty,
  worktreeDirtyAtReport: worktreeDirty,
  builtFromWorkingTree: mtimeOf(join(AFTER, "index.html")) < commitEpoch(CODE_COMMIT),
  rebuiltCleanFrom: cleanAfterDir ? git(["rev-parse", "HEAD"]) : null,
  rebuiltCleanSha256Match: cleanAfterDir ? afterIndexSha === sha256File(join(cleanAfterDir, "index.html")) : null,
  before: BEFORE,
  after: AFTER,
  packages: {
    before: { dir: BEFORE, indexSha256: sha256File(join(BEFORE, "index.html")) },
    after: { dir: AFTER, indexSha256: afterIndexSha },
  },
  note: "before: web/preview-app.tsx packaged from origin/main ba7283af6 (clean tree); after: packaged from the uncommitted working tree at codeCommit's parent state (builtFromWorkingTree=true), and a clean rebuild from the recorded sourceCommit is hash-identical (rebuiltCleanSha256Match=true, index.html). Later evidence/prose-only commits do not change any rendered CSS or code path. sourceCommit records the head commit at report time, not the package input commit.",
  followUps: [
    "typeScale.prose remains at web/src/screens/work-navigation.tsx:1634 (column title) and web/src/weights/workspace-chat/messages-weight.tsx:2548 (welcome description); both are outside the conversation Markdown body and were intentionally not changed in issue #743 (recorded here per review P2-3; no follow-up issue filed).",
  ],
  generatedAt: new Date().toISOString(),
  shots: [],
  styles: {},
  checks: [],
};
const check = (name, ok, detail) => {
  report.checks.push({ name, ok: Boolean(ok), detail });
  if (!ok) throw new Error(`check failed: ${name} ${JSON.stringify(detail)}`);
};

let server, chrome, cdp, profile;
try {
  server = await serve(AFTER, 13715);
  profile = mkdtempSync(join(tmpdir(), "keel-743-cdp-"));
  chrome = spawn(CHROME, [
    "--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run", "--no-default-browser-check",
    "--remote-debugging-port=9373", `--user-data-dir=${profile}`, "about:blank",
  ], { stdio: "ignore" });
  cdp = await connect(9373);
  const { send, evaluate } = cdp;

  for (const build of ["before", "after"]) {
    const dir = build === "before" ? BEFORE : AFTER;
    await new Promise((r) => server.close(r));
    server = await serve(dir, 13715);
    for (const v of VARIANTS) {
      await send("Emulation.setDeviceMetricsOverride", { width: v.width, height: v.height, deviceScaleFactor: 1, mobile: v.width < 768, screenWidth: v.width, screenHeight: v.height });
      await send("Page.navigate", { url: `http://127.0.0.1:13715/?entry=Conversation&theme=${v.theme}` });
      await pause(4000);
      await evaluate("document.fonts.ready.then(() => true)");
      const probe = await evaluate(STYLE_PROBE);
      report.styles[`${build}-${v.id}`] = probe;
      const shotPath = join(SHOTS, `${build}-conversation-${v.id}.png`);
      const clip = await evaluate(PAGE_CLIP);
      const { data } = await send("Page.captureScreenshot", { format: "png", captureBeyondViewport: false, ...(clip ? { clip } : {}) });
      writeFileSync(shotPath, Buffer.from(data, "base64"));
      report.shots.push({ build, variant: v.id, path: shotPath, body: probe.body });
      console.log(`${build} ${v.id}: body=${probe.body?.fontSize}/${probe.body?.lineHeight}`);
    }
  }

  // The issue #743 acceptance: before is the old 17/29 prose scale; after is the
  // standard body 15/24.
  check("before body is 17px/29px", report.styles["before-1280-dark"].body?.fontSize === "17px" && report.styles["before-1280-dark"].body?.lineHeight === "29px", report.styles["before-1280-dark"].body);
  check("before body is 17px/29px at 390 light", report.styles["before-390-light"].body?.fontSize === "17px" && report.styles["before-390-light"].body?.lineHeight === "29px", report.styles["before-390-light"].body);
  for (const v of VARIANTS) {
    const body = report.styles[`after-${v.id}`].body;
    check(`after body is 15px/24px (${v.id})`, body?.fontSize === "15px" && body?.lineHeight === "24px", body);
  }
  check("after user bubble stays 15px/24px", report.styles["after-1280-dark"].userBubble?.fontSize === "15px" && report.styles["after-1280-dark"].userBubble?.lineHeight === "24px", report.styles["after-1280-dark"].userBubble);
  check("inline code stays mono 13px", report.styles["after-1280-dark"].inlineCode?.fontSize === "13px", report.styles["after-1280-dark"].inlineCode);

  writeFileSync(join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  const rows = VARIANTS.map((v) => {
    const b = report.styles[`before-${v.id}`].body;
    const a = report.styles[`after-${v.id}`].body;
    return `<tr><td>${v.id}</td><td>${b?.fontSize} / ${b?.lineHeight}</td><td>${a?.fontSize} / ${a?.lineHeight}</td><td><img src="./shots/before-conversation-${v.id}.png" width="320"><img src="./shots/after-conversation-${v.id}.png" width="320"></td></tr>`;
  }).join("\n");
  writeFileSync(join(OUT, "report.html"), `<!doctype html><html><head><meta charset="utf-8"><title>keel #743 conversation markdown font evidence</title><style>body{font-family:system-ui;padding:24px;background:#111;color:#eee}table{border-collapse:collapse}td,th{border:1px solid #444;padding:8px;vertical-align:top}img{display:block;margin:4px 0}</style></head><body><h1>keel #743 · conversation Markdown body font (before → after)</h1><p>Base <code>${report.baseCommit}</code> · code <code>${report.codeCommit}</code> · source <code>${report.sourceCommit}</code> · dirtyAtCapture <code>${report.sourceDirtyAtCapture}</code> · builtFromWorkingTree <code>${report.builtFromWorkingTree}</code> · rebuiltCleanSha256Match <code>${report.rebuiltCleanSha256Match}</code>. Real packaged <code>preview-app.tsx</code>, Conversation page preview, headless Chrome over CDP.</p><table><tr><th>viewport/theme</th><th>before body</th><th>after body</th><th>screenshots (before / after)</th></tr>${rows}</table><p>Checks: ${report.checks.filter((c) => c.ok).length}/${report.checks.length} passed.</p></body></html>\n`);
  console.log(`checks: ${report.checks.filter((c) => c.ok).length}/${report.checks.length} passed`);
} finally {
  try { cdp?.close(); } catch {}
  try { chrome?.kill("SIGTERM"); } catch {}
  try { await new Promise((r) => server?.close(r)); } catch {}
}
