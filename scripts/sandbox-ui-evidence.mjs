#!/usr/bin/env node
// Sandbox/Device read surfaces evidence (change keel-work-ia C.4) — script
// generated, never hand written.
//
// Two phases, one report:
//
//   before  the base commit's packaged web build (origin/main at the branch
//           point): the Settings › 设备 list and the Work row menus as they
//           were — the surfaces this change extends.
//   after   this branch's packaged web build: the same surfaces plus the
//           Sandbox tab, the sandbox detail panel, the project authorization
//           group, the Bot effective-set panel and the Session Bash panel.
//
// Each phase drives a packaged web build at 1280×900 and 390×844 in dark and
// light, over the development fixture transport (`?fixture=1`) with the
// device/sandbox HTTP routes answered by a small scripted service this script
// serves itself (the fixture transport does not model devices). Every step is
// a screenshot plus the facts the surface must show; the report pairs each
// changed file with its before/after evidence and fails with UNCOVERED>0 when a
// file has none.
//
// Provenance is measured, never assumed: `--source` names the checkout the
// packaged build came from, and the phase records that checkout's real HEAD,
// whether it was dirty, and the package's sha256. A before build made in a
// sibling worktree therefore records the base commit, not whatever this
// checkout happens to point at, and the report refuses a before head that is
// not an ancestor of the after head.
//
// Appearance is read from the app's own storage: NSH's `Storage` writes under
// the app's prefix (`nsh:com.fde2e.keel:`), so the stored preference is
// `nsh:com.fde2e.keel:keel:appearance`. Writing the bare `keel:appearance`
// leaves the app on its launch appearance (dark) and produces byte-identical
// "light" shots; the report now asserts a pixel difference for every pair.
//
// Usage:
//   node scripts/sandbox-ui-evidence.mjs --phase before --dist <dir> --source <checkout>
//   node scripts/sandbox-ui-evidence.mjs --phase after  --dist <dir> --source <checkout>
//   node scripts/sandbox-ui-evidence.mjs --report        (merge the two phases)
//
// Environment:
//   SANDBOX_EVIDENCE_OUT     the change's evidence directory
//                            (default openspec/changes/keel-work-ia/evidence/sandbox-ui)
//   SANDBOX_EVIDENCE_CHROME  Chrome/Chromium executable
//   SANDBOX_EVIDENCE_PORT    first loopback port to try (default 13730)
//
// Port range: 13730–13799, the project's keel-ui slice; loopback only, closed in
// the finally block.
import { createReadStream, existsSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createHash } from "node:crypto";
import { dirname, extname, join, resolve } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { inflateSync } from "node:zlib";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const OUT = process.env.SANDBOX_EVIDENCE_OUT
  || join(ROOT, "openspec/changes/keel-work-ia/evidence/sandbox-ui");
const CHROME = process.env.SANDBOX_EVIDENCE_CHROME
  || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const SHOTS = join(OUT, "screens");
const args = process.argv.slice(2);
const argValue = (name) => {
  const index = args.indexOf(name);
  return index >= 0 ? args[index + 1] : undefined;
};
const PHASE = argValue("--phase") === "before" ? "before" : argValue("--phase") === "after" ? "after" : null;
const REPORT_ONLY = args.includes("--report");
const THEMES = ["dark", "light"];
const VIEWPORTS = [
  { width: 1280, height: 900 },
  { width: 390, height: 844 },
];

/** The storage key the app's appearance preference lives under. NSH's `Storage`
 * writes through the app's prefix (`nsh:com.fde2e.keel:`): the bare
 * `keel:appearance` a browser-side `localStorage.setItem` writes is never read
 * by the app, which then stays on its launch appearance (dark). */
const APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
/** The locale seed the app reads at boot (same prefix). */
const LOCALE_KEY = "nsh:com.fde2e.keel:keel:locale";

/** One row per changed file: the surfaces it owns and the evidence that covers
 * it. `before` is the base-surfaces shot the phase captures (or "absent" for a
 * file that adds a surface the base did not have); `after` is a shot or a named
 * test. UNCOVERED counts rows whose after evidence is missing. The table is
 * checked against the real diff below: a row for a file this branch does not
 * change, or a changed file with no row, fails the report. */
const CHANGED_FILES = [
  { file: "web/src/data/sandboxes.ts", before: "absent", after: "test:src/data/sandboxes.test.ts" },
  { file: "web/src/data/sandboxes.test.ts", before: "absent", after: "test:src/data/sandboxes.test.ts" },
  { file: "web/src/data/devices.ts", before: "shot:settings-devices", after: "shot:settings-devices" },
  { file: "web/src/data/fixture-identity.ts", before: "absent", after: "shot:settings-sandboxes" },
  { file: "web/src/data/store.ts", before: "absent", after: "shot:settings-sandboxes-permission" },
  { file: "web/src/screens/settings-devices.tsx", before: "shot:settings-devices", after: "shot:settings-devices" },
  { file: "web/src/weights/settings/devices-panel.tsx", before: "shot:settings-devices", after: "shot:settings-devices" },
  { file: "web/src/screens/sandbox-tree.tsx", before: "absent", after: "shot:settings-sandboxes + test:src/screens/settings-devices.tui.test.tsx" },
  { file: "web/src/screens/sandbox-grants.tsx", before: "absent", after: "shot:project-sandboxes + test:src/screens/sandbox-grants.tui.test.tsx" },
  { file: "web/src/screens/work-navigation.tsx", before: "shot:work-session-menu", after: "shot:session-sandboxes" },
  { file: "web/src/screens/settings-devices.harness.tsx", before: "absent", after: "test:src/screens/settings-devices.tui.test.tsx" },
  { file: "web/src/screens/sandbox-grants.harness.tsx", before: "absent", after: "test:src/screens/sandbox-grants.tui.test.tsx" },
  { file: "web/src/screens/settings-devices.tui.test.tsx", before: "test:src/screens/settings-devices.tui.test.tsx", after: "test:src/screens/settings-devices.tui.test.tsx" },
  { file: "web/src/screens/sandbox-grants.tui.test.tsx", before: "absent", after: "test:src/screens/sandbox-grants.tui.test.tsx" },
  { file: "web/locales/zh-CN.json", before: "absent", after: "shot:settings-sandboxes" },
  { file: "web/locales/en.json", before: "absent", after: "shot:settings-sandboxes" },
  { file: "scripts/web-tests-shards.json", before: "N/A", after: "test:src/data/sandboxes.test.ts" },
  { file: "scripts/sandbox-ui-evidence.mjs", before: "N/A", after: "N/A（生成这份报告的脚本本身）" },
  { file: "design/work-ia/DESIGN.md", before: "N/A", after: "N/A（文档：权限键对表）" },
  { file: "openspec/changes/keel-work-ia/tasks.md", before: "N/A", after: "N/A（文档：任务清单）" },
  { file: "openspec/changes/keel-work-ia/tasks-addendum.md", before: "N/A", after: "N/A（文档：交付与残余缺口）" },
  { file: "openspec/changes/keel-work-ia/specs/device-sandbox/spec.md", before: "N/A", after: "N/A（规范增量）" },
];
// Two typos in the table above would hide coverage; the report normalizes the
// path shape before it compares anything.
const normalizeFile = (file) => file.replace(/^web\/web\//, "web/");

/** The files this branch changes against the base commit, from git itself. A
 * hand-maintained table drifts; this is the list the report checks it against. */
const changedAgainstBase = (base) => {
  const result = spawnSync("git", ["diff", "--name-only", `${base}..HEAD`], { cwd: ROOT, encoding: "utf8" });
  return (result.stdout ?? "")
    .split("\n")
    .map((line) => line.trim())
    .filter((line) => line !== "")
    // The report's own output is not a source change.
    .filter((line) => !line.startsWith("openspec/changes/keel-work-ia/evidence/"));
};

/** The checkout a packaged build came from: `--source` (absolute or relative to
 * this repo) when given, this checkout otherwise. A before build lives in a
 * worktree of its own, so its provenance must be that worktree's, not this one's. */
const sourceCheckout = () => {
  const argument = argValue("--source");
  return argument ? resolve(ROOT, argument) : ROOT;
};
const gitValue = (cwd, gitArgs) => {
  const result = spawnSync("git", gitArgs, { cwd, encoding: "utf8" });
  return (result.stdout ?? "").trim();
};
const sourceHead = (cwd) => gitValue(cwd, ["rev-parse", "HEAD"]) || "unknown";
/** Is `clean` true when the checkout carries no source change? The script's own
 * output directory is not source: a run refreshes it, and the files it writes
 * next are the evidence the report is about. A before build in a sibling
 * worktree has its own evidence path, which this filters against that checkout. */
const treeDirty = (cwd) => {
  const result = spawnSync("git", ["status", "--porcelain"], { cwd, encoding: "utf8" });
  const evidence = OUT.startsWith(cwd) ? OUT.slice(cwd.length + 1) : null;
  return (result.stdout ?? "")
    .split("\n")
    .map((line) => line.slice(3).trim())
    .filter((path) => path !== "" && (evidence === null || !path.startsWith(evidence)))
    .length > 0;
};
/** The worktree root's commit: what `-C <worktree>` reports. */
const sourceSubject = (cwd) => gitValue(cwd, ["log", "-1", "--format=%h %s"]);

function resolveBuild(argument) {
  if (!argument) return undefined;
  const absolute = resolve(argument);
  if (existsSync(join(absolute, "index.html"))) return absolute;
  if (!existsSync(absolute)) return undefined;
  const app = readdirSync(absolute).find((name) => existsSync(join(absolute, name, "index.html")));
  return app ? join(absolute, app) : undefined;
}

function packageSha(site) {
  const hash = createHash("sha256");
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const path = join(dir, entry.name);
      if (entry.isDirectory()) walk(path);
      else {
        hash.update(path.slice(site.length));
        hash.update(readFileSync(path));
      }
    }
  };
  walk(site);
  return hash.digest("hex");
}

/** A 8-bit, non-interlaced RGB/RGBA PNG as width/height/channels/samples.
 * Chrome's `Page.captureScreenshot` writes exactly that shape. */
function decodePng(buffer) {
  if (buffer.readUInt32BE(0) !== 0x89504e47) throw new Error("not a PNG");
  let position = 8;
  let width = 0;
  let height = 0;
  let colorType = 0;
  let bitDepth = 0;
  let interlace = 0;
  const idat = [];
  while (position < buffer.length) {
    const length = buffer.readUInt32BE(position);
    const type = buffer.toString("ascii", position + 4, position + 8);
    const data = buffer.subarray(position + 8, position + 8 + length);
    if (type === "IHDR") {
      width = data.readUInt32BE(0);
      height = data.readUInt32BE(4);
      bitDepth = data[8];
      colorType = data[9];
      interlace = data[12];
    } else if (type === "IDAT") idat.push(data);
    else if (type === "IEND") break;
    position += 12 + length;
  }
  if (bitDepth !== 8 || interlace !== 0 || (colorType !== 2 && colorType !== 6)) {
    throw new Error(`unsupported PNG: depth=${bitDepth} color=${colorType} interlace=${interlace}`);
  }
  const channels = colorType === 6 ? 4 : 3;
  const stride = width * channels;
  const raw = inflateSync(Buffer.concat(idat));
  const out = Buffer.alloc(height * stride);
  let cursor = 0;
  let previous = Buffer.alloc(stride);
  for (let y = 0; y < height; y += 1) {
    const filter = raw[cursor];
    cursor += 1;
    const row = raw.subarray(cursor, cursor + stride);
    cursor += stride;
    const current = Buffer.alloc(stride);
    for (let x = 0; x < stride; x += 1) {
      const left = x >= channels ? current[x - channels] : 0;
      const up = previous[x];
      const upLeft = x >= channels ? previous[x - channels] : 0;
      let value = row[x];
      if (filter === 1) value += left;
      else if (filter === 2) value += up;
      else if (filter === 3) value += (left + up) >> 1;
      else if (filter === 4) {
        const p = left + up - upLeft;
        const pa = Math.abs(p - left);
        const pb = Math.abs(p - up);
        const pc = Math.abs(p - upLeft);
        value += pa <= pb && pa <= pc ? left : pb <= pc ? up : upLeft;
      }
      current[x] = value & 0xff;
    }
    current.copy(out, y * stride);
    previous = current;
  }
  return { width, height, channels, samples: out };
}

/** How two same-size PNGs differ, in decoded pixels (a byte-identical pair
 * reports 0). `changedRatio` counts pixels whose RGB differs; `meanLuma` is the
 * whole-image luma mean, so a light/dark pair is a measured claim. */
function pixelDiff(fileA, fileB) {
  const a = decodePng(readFileSync(fileA));
  const b = decodePng(readFileSync(fileB));
  if (a.width !== b.width || a.height !== b.height) {
    return { same: false, reason: `different size ${a.width}x${a.height} vs ${b.width}x${b.height}` };
  }
  const luma = (image, pixel) => {
    const at = pixel * image.channels;
    return 0.2126 * image.samples[at] + 0.7152 * image.samples[at + 1] + 0.0722 * image.samples[at + 2];
  };
  let changed = 0;
  let maxDelta = 0;
  for (let pixel = 0; pixel < a.width * a.height; pixel += 1) {
    const atA = pixel * a.channels;
    const atB = pixel * b.channels;
    const delta = Math.max(
      Math.abs(a.samples[atA] - b.samples[atB]),
      Math.abs(a.samples[atA + 1] - b.samples[atB + 1]),
      Math.abs(a.samples[atA + 2] - b.samples[atB + 2]),
    );
    if (delta > 0) changed += 1;
    if (delta > maxDelta) maxDelta = delta;
  }
  let meanA = 0;
  let meanB = 0;
  for (let pixel = 0; pixel < a.width * a.height; pixel += 1) {
    meanA += luma(a, pixel);
    meanB += luma(b, pixel);
  }
  const total = a.width * a.height;
  return {
    same: changed === 0,
    width: a.width,
    height: a.height,
    changedPixels: changed,
    changedRatio: Number((changed / total).toFixed(4)),
    maxDelta,
    meanLuma: { a: Number((meanA / total).toFixed(2)), b: Number((meanB / total).toFixed(2)) },
  };
}

const fileSha = (file) => createHash("sha256").update(readFileSync(file)).digest("hex");

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".wasm": "application/wasm",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
  ".bin": "application/octet-stream",
  ".txt": "text/plain; charset=utf-8",
};

// ---- the scripted service --------------------------------------------------

/** What the API answers for the current step. The script sets `state` before
 * navigating; the page's own fetches hit the same server, so the screens read
 * a real HTTP answer through their real transport. */
const state = {
  scenario: "success",
  denied: null,
  slowMs: 0,
};

const devices = [
  {
    deviceId: "local",
    name: "本机",
    sshAddress: "ssh://deploy@127.0.0.1:22",
    rootAddress: "device://local",
    probed: true,
    status: "online",
    source: "local",
    createdAt: "2026-12-15T00:00:00Z",
  },
  {
    deviceId: "prod-1",
    name: "prod-1",
    sshAddress: "ssh://deploy@10.0.4.21:22",
    rootAddress: "device://prod-1",
    probed: false,
    status: "unverified",
    createdAt: "2026-12-15T00:00:00Z",
  },
];

const sandboxes = [
  {
    sandboxId: "device://local",
    deviceId: "local",
    parentAddress: "",
    ownerBotId: "owner-bot",
    access: "read,write,delete",
    allowPaths: [],
    denyPaths: [],
    allowCommands: [],
    denyCommands: [],
    createdAt: "2026-12-15T00:00:00Z",
    updatedAt: "2026-12-15T00:00:00Z",
  },
  {
    sandboxId: "sandbox://local/support",
    deviceId: "local",
    parentAddress: "device://local",
    ownerBotId: "owner-bot",
    access: "read,write",
    allowPaths: ["/srv/keel/support"],
    denyPaths: [],
    allowCommands: ["git"],
    denyCommands: [],
    createdAt: "2026-12-15T00:00:00Z",
    updatedAt: "2026-12-15T00:00:00Z",
  },
  {
    sandboxId: "sandbox://local/kb",
    deviceId: "local",
    parentAddress: "device://local",
    ownerBotId: "owner-bot",
    access: "read",
    allowPaths: [],
    denyPaths: [],
    allowCommands: [],
    denyCommands: [],
    createdAt: "2026-12-15T00:00:00Z",
    updatedAt: "2026-12-15T00:00:00Z",
  },
  {
    sandboxId: "device://prod-1",
    deviceId: "prod-1",
    parentAddress: "",
    ownerBotId: "owner-bot",
    access: "read,write,delete",
    allowPaths: [],
    denyPaths: [],
    allowCommands: [],
    denyCommands: [],
    createdAt: "2026-12-15T00:00:00Z",
    updatedAt: "2026-12-15T00:00:00Z",
  },
];

const sandboxDetail = (address) => ({
  sandboxId: address,
  deviceId: address.startsWith("device://prod-1") ? "prod-1" : "local",
  parentAddress: address.startsWith("device://") ? "" : "device://local",
  ownerBotId: "owner-bot",
  access: address.endsWith("/kb") ? "read" : "read,write",
  profile: null,
  grants: {
    projects: [{ projectId: "project-release", access: "read,write" }],
    bots: [{ botId: "bot-release", access: "read" }],
    sessions: [{ sessionId: "demo-chat" }],
  },
  effectiveAccess: "",
  createdAt: "2026-12-15T00:00:00Z",
  updatedAt: "2026-12-15T00:00:00Z",
});

const projectGrants = [
  { sandboxId: "sandbox://local/support", access: "read,write", deviceId: "local", parentAddress: "device://local", ownerBotId: "owner-bot", createdAt: "" },
];
const botGrants = [
  { sandboxId: "device://local", access: "read,write,delete", deviceId: "local", parentAddress: "", ownerBotId: "owner-bot", sources: ["owner_bot"] },
  { sandboxId: "sandbox://local/support", access: "read,write", deviceId: "local", parentAddress: "device://local", ownerBotId: "owner-bot", sources: ["project"] },
  { sandboxId: "sandbox://local/kb", access: "read", deviceId: "local", parentAddress: "device://local", ownerBotId: "owner-bot", sources: ["bot"] },
];
const sessionGrants = [
  { sandboxId: "sandbox://local/support", deviceId: "local", parentAddress: "device://local", ownerBotId: "owner-bot", access: "read,write", sources: ["project"], createdAt: "" },
];

const json = (response, status, body) => {
  response.writeHead(status, { "content-type": "application/json; charset=utf-8" });
  response.end(JSON.stringify(body));
};

async function api(request, response, pathname) {
  if (state.slowMs > 0 && pathname === "/v1/devices") {
    await new Promise((done) => setTimeout(done, state.slowMs));
  }
  if (state.scenario === "error" && (pathname === "/v1/devices" || pathname === "/v1/device-sandboxes")) {
    return json(response, 500, { error: "the store is unavailable" });
  }
  if (state.scenario === "permission" && pathname === "/v1/device-sandboxes") {
    return json(response, 403, { error: "forbidden", code: "forbidden", requiredKey: "sandbox.read" });
  }
  if (pathname === "/v1/devices") {
    return json(response, 200, { devices: state.scenario === "empty" ? [] : devices });
  }
  if (pathname === "/v1/device-sandboxes") {
    return json(response, 200, {
      sandboxes: state.scenario === "empty" || state.scenario === "sandboxes-empty" ? [] : sandboxes,
    });
  }
  if (pathname.startsWith("/v1/device-sandboxes/")) {
    const address = decodeURIComponent(pathname.slice("/v1/device-sandboxes/".length));
    if (state.scenario === "detail-missing") return json(response, 404, { error: "sandbox not found", code: "sandbox_not_found" });
    if (state.scenario === "detail-error") return json(response, 500, { error: "the store is unavailable" });
    return json(response, 200, { sandbox: sandboxDetail(address) });
  }
  if (pathname.startsWith("/v1/projects/") && pathname.endsWith("/sandboxes")) {
    if (state.scenario === "permission") return json(response, 403, { error: "forbidden", code: "forbidden", requiredKey: "project.read" });
    if (state.scenario === "error") return json(response, 500, { error: "the store is unavailable" });
    return json(response, 200, { sandboxes: state.scenario === "empty" ? [] : projectGrants });
  }
  if (pathname.startsWith("/v1/bots/") && pathname.endsWith("/sandboxes")) {
    if (state.scenario === "permission") return json(response, 403, { error: "forbidden", code: "forbidden", requiredKey: "sandbox.read" });
    if (state.scenario === "error") return json(response, 500, { error: "the store is unavailable" });
    return json(response, 200, { sandboxes: state.scenario === "empty" ? [] : botGrants });
  }
  if (pathname.startsWith("/v1/sessions/") && pathname.endsWith("/sandboxes")) {
    if (state.scenario === "permission") return json(response, 403, { error: "forbidden", code: "forbidden", requiredKey: "sandbox.read" });
    if (state.scenario === "error") return json(response, 500, { error: "the store is unavailable" });
    return json(response, 200, { sandboxes: state.scenario === "empty" ? [] : sessionGrants });
  }
  if (pathname.startsWith("/v1/devices/") && pathname.endsWith("/probe")) {
    return json(response, 422, { error: "device_probe_failed: the host did not answer", code: "device_probe_failed" });
  }
  if (pathname.startsWith("/v1/devices/") && pathname.endsWith("/dependencies")) {
    return json(response, 200, {
      dependencies: { deviceId: "local", blocking: false, planHash: "plan-hash", sandboxes: [], sessions: [], projectGrants: [], botGrants: [] },
    });
  }
  return json(response, 404, { error: `unexpected ${request.method} ${pathname}` });
}

function serve(site, port) {
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? "/", "http://127.0.0.1");
    if (url.pathname.startsWith("/v1/")) {
      void api(request, response, url.pathname);
      return;
    }
    let path = join(site, decodeURIComponent(url.pathname));
    if (!existsSync(path) || statSync(path).isDirectory()) path = join(site, "index.html");
    response.writeHead(200, { "content-type": MIME[extname(path)] ?? "application/octet-stream" });
    createReadStream(path).pipe(response);
  });
  return new Promise((resolveServe) => server.listen(port, "127.0.0.1", () => resolveServe(server)));
}

function pickPort(start = Number(process.env.SANDBOX_EVIDENCE_PORT || 13730)) {
  return new Promise((resolvePort, reject) => {
    const attempt = (port) => {
      if (port > 13799) return reject(new Error("no free port in 13730..13799"));
      const probe = createServer();
      probe.once("error", () => attempt(port + 1));
      probe.listen(port, "127.0.0.1", () => probe.close(() => resolvePort(port)));
    };
    attempt(start);
  });
}

// ---- CDP -------------------------------------------------------------------

const pause = (ms) => new Promise((done) => setTimeout(done, ms));

async function startChrome(profile) {
  const chrome = (await import("node:child_process")).spawn(
    CHROME,
    [
      "--headless=new",
      "--disable-gpu",
      "--hide-scrollbars",
      "--no-first-run",
      "--no-default-browser-check",
      "--no-sandbox",
      "--remote-debugging-port=9371",
      `--user-data-dir=${profile}`,
      "about:blank",
    ],
    { stdio: "ignore" },
  );
  let target;
  for (let index = 0; index < 100 && !target; index += 1) {
    try {
      target = (await (await fetch("http://127.0.0.1:9371/json/list")).json()).find((entry) => entry.type === "page");
    } catch {
      // not up yet
    }
    if (!target) await pause(100);
  }
  if (!target) throw new Error("Chrome did not start");
  const socket = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => {
    socket.addEventListener("open", resolve, { once: true });
    socket.addEventListener("error", reject, { once: true });
  });
  let id = 0;
  const pending = new Map();
  socket.addEventListener("message", (event) => {
    const message = JSON.parse(event.data);
    const waiter = pending.get(message.id);
    if (!waiter) return;
    pending.delete(message.id);
    clearTimeout(waiter.timer);
    message.error ? waiter.reject(new Error(JSON.stringify(message.error))) : waiter.resolve(message.result);
  });
  const send = (method, params = {}) =>
    new Promise((resolve, reject) => {
      const seq = ++id;
      const timer = setTimeout(() => {
        pending.delete(seq);
        reject(new Error(`CDP timeout: ${method}`));
      }, 30000);
      pending.set(seq, { resolve, reject, timer });
      socket.send(JSON.stringify({ id: seq, method, params }));
    });
  return { chrome, socket, send };
}

/** Find an element by text (a native menu item has no stable selector) and
 * press it at its center. */
const clickTextExpression = (text) => `(() => {
  const wanted = ${JSON.stringify(text)};
  const nodes = [...document.querySelectorAll('[role=menuitem], [role=button], button, [data-testid]')];
  const hit = nodes.find((node) => (node.innerText ?? '').trim().includes(wanted));
  if (!hit) return null;
  hit.scrollIntoView({ block: 'center' });
  const rect = hit.getBoundingClientRect();
  return { x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 };
})()`;

async function runPhase() {
  if (!PHASE) throw new Error("usage: --phase before|after --dist <dir> --source <checkout>");
  const site = resolveBuild(argValue("--dist"));
  if (!site) throw new Error("a packaged web build is required: --dist <dir>");
  // Provenance comes from the checkout the build came from, never from this
  // checkout's HEAD: a before build in a sibling worktree would otherwise claim
  // a commit it was not built at.
  const source = sourceCheckout();
  if (!existsSync(source)) throw new Error(`--source checkout not found: ${source}`);
  mkdirSync(SHOTS, { recursive: true });
  const sha = packageSha(site);
  const head = sourceHead(source);
  const dirty = treeDirty(source);
  const subject = sourceSubject(source);
  const { mkdtempSync } = await import("node:fs");
  const { tmpdir } = await import("node:os");
  const profile = mkdtempSync(join(tmpdir(), "keel-sandbox-evidence-"));
  const port = await pickPort();
  const server = await serve(site, port);
  const base = `http://127.0.0.1:${port}`;
  const { chrome, socket, send } = await startChrome(profile);
  const shots = [];
  const checks = [];
  const failed = [];
  /** Every `open()` records whether the page applied the requested scheme; the
   * report summarizes it so a "light" shot can never be an unapplied duplicate. */
  const appliedChecks = [];
  /** Every `open()` records the path the page actually stayed on. */
  const routeChecks = [];
  const check = (name, ok, detail) => {
    checks.push({ name, ok: !!ok, detail });
    if (!ok) failed.push(`${name}: ${detail}`);
  };
  const evaluate = async (expression) => {
    const value = await send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
    if (value.exceptionDetails) throw new Error(`evaluate failed: ${JSON.stringify(value.exceptionDetails)}`);
    return value.result.value;
  };
  const waitFor = async (expression, timeout = 15000) => {
    const end = Date.now() + timeout;
    while (Date.now() < end) {
      if (await evaluate(expression)) return true;
      await pause(120);
    }
    return false;
  };
  const exists = (testID) => `!!document.querySelector('[data-testid=${JSON.stringify(testID)}]')`;
  const clickTestID = async (testID) => {
    const point = await evaluate(`(() => { const el = document.querySelector('[data-testid=${JSON.stringify(testID)}]'); if (!el) return null; el.scrollIntoView({block:'center'}); const r = el.getBoundingClientRect(); return {x:r.x+r.width/2,y:r.y+r.height/2}; })()`);
    if (!point) throw new Error(`missing control: ${testID}`);
    await send("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
  };
  const clickText = async (text) => {
    const point = await evaluate(clickTextExpression(text));
    if (!point) throw new Error(`missing text control: ${text}`);
    await send("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
    await send("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
  };
  const open = async ({ path = "/", theme = "dark", viewport, scenario = "success", denied = null, slowMs = 0 }) => {
    state.scenario = scenario;
    state.denied = denied;
    state.slowMs = slowMs;
    await send("Emulation.setDeviceMetricsOverride", {
      width: viewport.width,
      height: viewport.height,
      deviceScaleFactor: 1,
      mobile: viewport.width < 768,
      screenWidth: viewport.width,
      screenHeight: viewport.height,
    });
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
    const query = new URLSearchParams({ fixture: "1" });
    if (denied) query.set(denied, "1");
    const url = `${base}${path}?${query.toString()}`;
    await send("Page.navigate", { url });
    await waitFor("document.readyState === 'complete'");
    await pause(400);
    // Appearance follows the stored preference (the settings page writes it).
    // NSH's Storage is namespaced: the app reads `keel:appearance` under
    // `nsh:com.fde2e.keel:`, so a bare key would leave it on the launch
    // appearance (dark) and every "light" shot would be a dark duplicate.
    await evaluate(`localStorage.setItem(${JSON.stringify(APPEARANCE_KEY)}, ${JSON.stringify(theme)}); window.location.reload(); true`);
    await waitFor("document.readyState === 'complete'");
    await pause(500);
    // The reload can land on a different route: the app's boot effects open a
    // surface of their own, and a shot taken then photographs the wrong page.
    // Re-navigate to the requested path until the location agrees (bounded),
    // then say so in the report.
    let route = await evaluate("location.pathname");
    for (let attempt = 0; attempt < 3 && route !== path; attempt += 1) {
      await send("Page.navigate", { url });
      await waitFor("document.readyState === 'complete'");
      await pause(500);
      route = await evaluate("location.pathname");
    }
    routeChecks.push({ path, viewport: viewport.width, theme, route, ok: route === path });
    if (route !== path) failed.push(`route ${viewport.width}/${theme}: asked for ${path}, landed on ${route}`);
    // Prove the scheme actually reached the rendered root: a stored preference
    // the page never applied is the failure mode this check exists for.
    const applied = await evaluate(`(() => {
      const root = document.querySelector('.nsh-root');
      const stored = localStorage.getItem(${JSON.stringify(APPEARANCE_KEY)});
      return {
        light: !!root && root.classList.contains('nsh-scheme-light'),
        dark: !!root && root.classList.contains('nsh-scheme-dark'),
        stored,
        scheme: document.querySelector('meta[name="color-scheme"]')?.content ?? null,
      };
    })()`);
    const wantsLight = theme === "light";
    const appliedOk = wantsLight ? applied.light === true && applied.dark === false : applied.dark === true && applied.light === false;
    appliedChecks.push({ theme, viewport: viewport.width, appliedOk, detail: applied });
    if (!appliedOk) failed.push(`appearance ${viewport.width}/${theme}: the page did not apply the stored scheme (${JSON.stringify(applied)})`);
  };
  const shot = async (name, viewport, theme) => {
    const facts = await evaluate("({ text: document.body.innerText, width: innerWidth, bodyWidth: document.documentElement.scrollWidth, path: location.pathname })");
    check(`${name} ${viewport.width}/${theme}: no horizontal overflow`, facts.bodyWidth <= facts.width + 1, `${facts.width} vs ${facts.bodyWidth}`);
    // The screenshot's own moment of truth: a surface that navigated away
    // between `open()` and this capture would photograph the wrong page.
    const file = `${PHASE}-${theme}-${viewport.width}-${name}.png`;
    const path = join(SHOTS, file);
    const { data } = await send("Page.captureScreenshot", { format: "png", fromSurface: true });
    writeFileSync(path, Buffer.from(data, "base64"));
    shots.push({ name, file, theme, width: viewport.width, phase: PHASE, path: facts.path, sha256: fileSha(path) });
    return facts;
  };

  try {
    await send("Page.enable");
    await send("Runtime.enable");
    await send("Emulation.setLocaleOverride", { locale: "zh-CN" });
    await send("Page.addScriptToEvaluateOnNewDocument", {
      source: "try { localStorage.setItem('nsh:com.fde2e.keel:keel:locale', 'zh-CN'); localStorage.setItem('keel:locale', 'zh-CN'); } catch (error) {}",
    });

    for (const viewport of VIEWPORTS) {
      for (const theme of THEMES) {
        // 1. Settings › 设备 — the device tab. The anchor differs by phase: the
        // base build's device section is a plain card (only the settings rail's
        // `settings-section-devices` exists), while this branch gives the card
        // the `settings-devices` id. Waiting on an id the build never draws
        // burned 30 s per pass — long enough for the app to navigate away and
        // for a shot to photograph the wrong surface.
        await open({ path: "/settings/devices", theme, viewport });
        const ready = PHASE === "after"
          ? await waitFor(exists("settings-devices"), 30000)
          : await waitFor(exists("settings-section-devices"), 30000);
        if (!ready) failed.push(`settings-devices ${viewport.width}/${theme}: the device section never drew`);
        const devicesFacts = await shot("settings-devices", viewport, theme);
        if (PHASE === "after") {
          check(`settings-devices ${viewport.width}/${theme}: lists devices`, devicesFacts.text.includes("prod-1"), devicesFacts.text.slice(0, 200));
          check(`settings-devices ${viewport.width}/${theme}: names the SSH target`, devicesFacts.text.includes("ssh://deploy@10.0.4.21:22"), "ssh address");
        } else {
          // The base build's fixture tenant holds no device.read, so its
          // device section renders the permission face. The before state
          // this change extends is the section itself; the report says so.
          check(`settings-devices ${viewport.width}/${theme}: section rendered`, devicesFacts.text.includes("设备"), devicesFacts.text.slice(0, 120));
        }

        if (PHASE === "after") {
          // 2. Sandbox tab — success, empty, error, permission.
          await clickTestID("settings-devices-tabs-sandboxes");
          await waitFor(exists("settings-sandboxes-tree"), 20000);
          const treeFacts = await shot("settings-sandboxes", viewport, theme);
          check(`settings-sandboxes ${viewport.width}/${theme}: root and child`, treeFacts.text.includes("sandbox://local/support") && treeFacts.text.includes("device://local"), "addresses");
          check(`settings-sandboxes ${viewport.width}/${theme}: parent and owner`, treeFacts.text.includes("设备本机") || treeFacts.text.includes("所有者"), "meta");

          await open({ path: "/settings/devices", theme, viewport, scenario: "sandboxes-empty" });
          await waitFor(exists("settings-devices"), 30000);
          await clickTestID("settings-devices-tabs-sandboxes");
          await waitFor(exists("settings-sandboxes-empty"), 20000);
          await shot("settings-sandboxes-empty", viewport, theme);

          await open({ path: "/settings/devices", theme, viewport, scenario: "error" });
          await waitFor(exists("settings-devices"), 30000);
          await clickTestID("settings-devices-tabs-sandboxes");
          await waitFor(exists("settings-sandboxes-error"), 20000);
          await shot("settings-sandboxes-error", viewport, theme);

          await open({ path: "/settings/devices", theme, viewport, denied: "denySandboxRead" });
          await waitFor(exists("settings-devices"), 30000);
          await clickTestID("settings-devices-tabs-sandboxes");
          const permissionVisible = await waitFor(exists("settings-sandboxes-permission"), 20000);
          check(`settings-sandboxes permission ${viewport.width}/${theme}: face drawn`, permissionVisible, "sandbox.read");
          await shot("settings-sandboxes-permission", viewport, theme);

          // 3. Loading: the device read is slow, so the skeleton is on screen.
          await open({ path: "/settings/devices", theme, viewport, slowMs: 4000 });
          const loadingVisible = await waitFor(exists("settings-devices-loading"), 8000);
          check(`settings-devices loading ${viewport.width}/${theme}: skeleton drawn`, loadingVisible, "loading row");
          await shot("settings-devices-loading", viewport, theme);

          // 4. Device probe failure, inline.
          await open({ path: "/settings/devices", theme, viewport });
          await waitFor(exists("settings-device-probe-local"), 20000);
          await clickTestID("settings-device-probe-local");
          await waitFor(exists("settings-device-probe-failure-local"), 10000);
          await shot("settings-device-probe-failure", viewport, theme);

          // 5. Sandbox detail — success and the shared not-found face.
          await open({ path: "/settings/devices", theme, viewport });
          await waitFor(exists("settings-devices"), 30000);
          await clickTestID("settings-devices-tabs-sandboxes");
          await waitFor(exists("settings-sandbox-detail-sandbox://local/support"), 20000);
          await clickTestID("settings-sandbox-detail-sandbox://local/support");
          const detailVisible = await waitFor(exists("sandbox-detail"), 15000);
          check(`sandbox-detail ${viewport.width}/${theme}: document drawn`, detailVisible, "detail body");
          const detailFacts = await shot("sandbox-detail", viewport, theme);
          check(`sandbox-detail ${viewport.width}/${theme}: grants named`, detailFacts.text.includes("项目授权组") && detailFacts.text.includes("会话选用"), "grant groups");
          check(`sandbox-detail ${viewport.width}/${theme}: no host path`, !detailFacts.text.includes("/srv/keel/support"), "path leak");

          await open({ path: "/settings/devices", theme, viewport, scenario: "detail-missing" });
          await waitFor(exists("settings-devices"), 30000);
          await clickTestID("settings-devices-tabs-sandboxes");
          await waitFor(exists("settings-sandbox-detail-sandbox://local/support"), 20000);
          await clickTestID("settings-sandbox-detail-sandbox://local/support");
          await waitFor(exists("sandbox-detail-notfound"), 15000);
          await shot("sandbox-detail-missing", viewport, theme);

          // 6. Project Sandboxes sheet from the project menu.
          await open({ path: "/", theme, viewport });
          await waitFor(exists("work-mode-projects"), 30000);
          await clickTestID("work-mode-projects");
          await waitFor(`!!document.querySelector('[data-testid^="work-project-menu-"]')`, 20000);
          const projectMenu = await evaluate(`(() => { const el = document.querySelector('[data-testid^="work-project-menu-"]'); return el ? el.getAttribute('data-testid') : null; })()`);
          if (!projectMenu) throw new Error("no project row menu");
          await clickTestID(projectMenu);
          await clickText("Sandbox 授权");
          const projectPanel = await waitFor(exists("project-sandboxes-list"), 20000);
          check(`project-sandboxes ${viewport.width}/${theme}: list drawn`, projectPanel, "grant row");
          await shot("project-sandboxes", viewport, theme);

          // 7. Bot Sandboxes sheet from the Bot menu.
          await open({ path: "/", theme, viewport });
          await waitFor(exists("work-mode-bots"), 30000);
          // The view preference persists across reloads: the Bots tab must be
          // selected before its rows exist.
          await clickTestID("work-mode-bots");
          await waitFor(`!!document.querySelector('[data-testid^="work-bot-menu-"]')`, 20000);
          const botMenu = await evaluate(`(() => { const el = document.querySelector('[data-testid^="work-bot-menu-"]'); return el ? el.getAttribute('data-testid') : null; })()`);
          if (!botMenu) throw new Error("no bot row menu");
          await clickTestID(botMenu);
          await clickText("Sandbox 授权");
          const botPanel = await waitFor(exists("bot-sandboxes-list"), 20000);
          check(`bot-sandboxes ${viewport.width}/${theme}: effective set drawn`, botPanel, "grant row");
          await shot("bot-sandboxes", viewport, theme);

          // 8. Session Bash Sandbox sheet from the session row menu.
          await open({ path: "/", theme, viewport });
          await waitFor(exists("work-mode-sessions"), 30000);
          await clickTestID("work-mode-sessions");
          await waitFor(`!!document.querySelector('[data-testid^="session-row-menu-"]')`, 20000);
          const sessionMenu = await evaluate(`(() => { const el = document.querySelector('[data-testid^="session-row-menu-"]'); return el ? el.getAttribute('data-testid') : null; })()`);
          if (!sessionMenu) throw new Error("no session row menu");
          await clickTestID(sessionMenu);
          await clickText("Bash Sandbox");
          const sessionPanel = await waitFor(exists("session-sandboxes-list"), 20000);
          check(`session-sandboxes ${viewport.width}/${theme}: selection drawn`, sessionPanel, "grant row");
          await shot("session-sandboxes", viewport, theme);
        } else {
          // The base build's Work row menus: the entries this change adds are
          // absent, which is the before state of work-navigation.tsx.
          await open({ path: "/", theme, viewport });
          await waitFor(exists("work-mode-sessions"), 30000);
          await clickTestID("work-mode-sessions");
          await waitFor(`!!document.querySelector('[data-testid^="session-row-menu-"]')`, 20000);
          const sessionMenu = await evaluate(`(() => { const el = document.querySelector('[data-testid^="session-row-menu-"]'); return el ? el.getAttribute('data-testid') : null; })()`);
          if (sessionMenu) {
            await clickTestID(sessionMenu);
            await shot("work-session-menu", viewport, theme);
          }
        }
      }
    }
  } finally {
    try { socket?.close(); } catch { /* already closed */ }
    if (chrome && !chrome.killed) chrome.kill("SIGTERM");
    await new Promise((done) => server.close(done));
  }

  const phaseFile = join(OUT, `phase-${PHASE}.json`);
  writeFileSync(
    phaseFile,
    `${JSON.stringify(
      {
        phase: PHASE,
        generatedAt: new Date().toISOString(),
        // What this build actually was: the checkout it came from, its commit,
        // whether that checkout carried uncommitted source, and the package's
        // own sha256. Nothing here is inherited from another checkout.
        source: source,
        sourceHead: head,
        sourceSubject: subject,
        treeDirty: dirty,
        packageSha: sha,
        build: site,
        appliedAppearance: appliedChecks,
        routes: routeChecks,
        shots,
        checks,
        failed,
      },
      null,
      2,
    )}\n`,
  );
  if (failed.length) {
    for (const line of failed) console.error(`FAIL ${line}`);
    process.exit(1);
  }
  console.log(`${PHASE}: ${checks.length} checks, ${shots.length} screenshots → ${phaseFile}`);
}

// ---- report ----------------------------------------------------------------

const esc = (value) =>
  String(value).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

function writeReport() {
  const before = JSON.parse(readFileSync(join(OUT, "phase-before.json"), "utf8"));
  const after = JSON.parse(readFileSync(join(OUT, "phase-after.json"), "utf8"));
  const shots = [...before.shots, ...after.shots];
  const hasShot = (name) => shots.some((shot) => shot.name === name);
  // An evidence cell may name a shot AND a test ("shot:x + test:y"). Each
  // `shot:` token must resolve to a captured screenshot; a missing one is
  // UNCOVERED.
  const evidenceCell = (cell) => {
    if (cell === "absent") return "新增文件（基线无此面）";
    if (!cell.includes("shot:")) return cell;
    const tokens = cell.split("+").map((token) => token.trim());
    const resolved = tokens.map((token) =>
      token.startsWith("shot:")
        ? (hasShot(token.slice(5)) ? `截图 ${token.slice(5)}` : "UNCOVERED")
        : token.startsWith("test:")
          ? `测试 ${token.slice(5)}`
          : token,
    );
    return resolved.join(" · ");
  };
  const rows = CHANGED_FILES.map((row) => {
    const beforeEvidence = evidenceCell(row.before);
    const afterEvidence = evidenceCell(row.after);
    return {
      file: normalizeFile(row.file),
      before: beforeEvidence,
      after: afterEvidence,
      ok: !beforeEvidence.includes("UNCOVERED") && !afterEvidence.includes("UNCOVERED"),
    };
  });
  const uncovered = rows.filter((row) => !row.ok);
  // The hand-maintained table is checked against the real diff: a changed file
  // with no row, or a row for a file this branch does not change, is a gap in
  // the report's own coverage claim.
  const changed = changedAgainstBase(String(before.sourceHead ?? ""));
  const rowsFileSet = new Set(rows.map((row) => row.file));
  const changedSet = new Set(changed);
  const missingRows = changed.filter((file) => !rowsFileSet.has(file));
  const staleRows = [...rowsFileSet].filter((file) => !changedSet.has(file));
  const tableOk = missingRows.length === 0 && staleRows.length === 0;
  const checks = [...before.checks.map((c) => ({ ...c, phase: "before" })), ...after.checks.map((c) => ({ ...c, phase: "after" }))];
  const failed = checks.filter((check) => !check.ok);
  // Every dark/light pair must be a real pair: different bytes and a
  // measurable pixel difference. A pair that matches byte-for-byte means the
  // stored appearance never reached the page (the app reads the preference
  // under NSH's `nsh:com.fde2e.keel:` prefix), so the evidence would claim a
  // light theme nobody rendered.
  const pairs = [];
  for (const dark of shots.filter((shot) => shot.theme === "dark")) {
    const lightName = `${dark.phase}-light-${dark.width}-${dark.name}.png`;
    const light = shots.find((shot) => shot.file === lightName);
    if (!light) {
      pairs.push({ phase: dark.phase, name: dark.name, width: dark.width, ok: false, reason: "no light counterpart" });
      continue;
    }
    const darkPath = join(SHOTS, dark.file);
    const lightPath = join(SHOTS, light.file);
    const diff = pixelDiff(darkPath, lightPath);
    const differentBytes = fileSha(darkPath) !== fileSha(lightPath);
    const ok = differentBytes && diff.same === false;
    pairs.push({
      phase: dark.phase,
      name: dark.name,
      width: dark.width,
      dark: { file: dark.file, sha256: fileSha(darkPath) },
      light: { file: light.file, sha256: fileSha(lightPath) },
      differentBytes,
      pixelDiff: diff,
      ok,
      reason: ok ? "dark and light differ" : differentBytes ? "bytes differ but every pixel matches" : "byte-identical files",
    });
  }
  const identicalPairs = pairs.filter((pair) => !pair.ok);
  // The measured extremes of every pair, so a reader (or a reviewer quoting the
  // PR body) cites the data rather than a remembered number.
  const measured = {
    pairs: pairs.length,
    differing: pairs.length - identicalPairs.length,
    minChangedRatio: Math.min(...pairs.filter((pair) => pair.ok).map((pair) => pair.pixelDiff.changedRatio)),
    minChangedPixels: Math.min(...pairs.filter((pair) => pair.ok).map((pair) => pair.pixelDiff.changedPixels)),
    minMaxDelta: Math.min(...pairs.filter((pair) => pair.ok).map((pair) => pair.pixelDiff.maxDelta)),
    maxMaxDelta: Math.max(...pairs.filter((pair) => pair.ok).map((pair) => pair.pixelDiff.maxDelta)),
  };
  // The before build must be the base the branch was cut from: a descendant of
  // the after head cannot be a before.
  const ancestry = (() => {
    const base = String(before.sourceHead ?? "");
    const head = String(after.sourceHead ?? "");
    if (!base || !head) return { ok: false, base, head, detail: "a phase has no source head" };
    const baseShort = base.slice(0, 8);
    const headShort = head.slice(0, 8);
    const isAncestor = (ancestor, descendant) =>
      spawnSync("git", ["merge-base", "--is-ancestor", ancestor, descendant], { cwd: ROOT, encoding: "utf8" }).status === 0;
    if (isAncestor(base, head)) return { ok: true, base, head, baseShort, headShort, detail: `${baseShort} is an ancestor of ${headShort}` };
    if (isAncestor(head, base)) {
      return { ok: false, base, head, baseShort, headShort, detail: `${baseShort} is a DESCENDANT of ${headShort}: a before build cannot postdate its after` };
    }
    return { ok: false, base, head, baseShort, headShort, detail: `${baseShort} and ${headShort} are unrelated` };
  })();
  const appearanceApplied = [...(before.appliedAppearance ?? []), ...(after.appliedAppearance ?? [])];
  const routes = [...(before.routes ?? []), ...(after.routes ?? [])];
  const routeOk = routes.every((entry) => entry.ok !== false);
  const appearanceOk = appearanceApplied.every((entry) => entry.appliedOk !== false);
  const report = {
    generatedAt: new Date().toISOString(),
    baseHead: before.sourceHead,
    head: after.sourceHead,
    treeDirty: after.treeDirty,
    beforePackageSha: before.packageSha,
    afterPackageSha: after.packageSha,
    outcome: {
      ok: uncovered.length === 0 && failed.length === 0 && identicalPairs.length === 0 && ancestry.ok && appearanceOk && routeOk && tableOk,
      uncovered: uncovered.length,
      failedChecks: failed.length,
      identicalThemePairs: identicalPairs.length,
      ancestry: ancestry.ok,
      appearanceApplied: appearanceOk,
      routes: routeOk,
      changedFiles: { total: changed.length, missingRows, staleRows },
    },
    provenance: {
      before: {
        source: before.source,
        head: before.sourceHead,
        subject: before.sourceSubject,
        treeDirty: before.treeDirty,
        packageSha: before.packageSha,
        build: before.build,
      },
      after: {
        source: after.source,
        head: after.sourceHead,
        subject: after.sourceSubject,
        treeDirty: after.treeDirty,
        packageSha: after.packageSha,
        build: after.build,
      },
      ancestry,
    },
    widths: VIEWPORTS.map((viewport) => viewport.width),
    themes: THEMES,
    appearanceApplied,
    routes,
    themeMeasurement: measured,
    checks,
    shots,
    themePairs: pairs,
    identicalThemePairs: identicalPairs,
    files: rows,
    uncovered: uncovered.map((row) => row.file),
    failed,
  };
  writeFileSync(join(OUT, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  const groups = [];
  for (const viewport of VIEWPORTS) {
    for (const theme of THEMES) {
      const shotsHere = shots.filter((shot) => shot.width === viewport.width && shot.theme === theme);
      groups.push(
        `<h2>${viewport.width} × ${theme}</h2><div class="grid">${shotsHere
          .map(
            (shot) =>
              `<figure><img src="screens/${esc(shot.file)}" alt="${esc(shot.name)} ${shot.phase}" loading="lazy" /><figcaption><strong>${esc(shot.phase)}</strong> · ${esc(shot.name)} · ${viewport.width}px · ${esc(theme)}</figcaption></figure>`,
          )
          .join("")}</div>`,
      );
    }
  }
  const fileRows = rows
    .map(
      (row) =>
        `<tr class="${row.ok ? "ok" : "bad"}"><td class="mono">${esc(row.file)}</td><td>${esc(row.before)}</td><td>${esc(row.after)}</td></tr>`,
    )
    .join("\n");
  const checkRows = checks
    .map(
      (check) =>
        `<tr class="${check.ok ? "ok" : "bad"}"><td>${check.ok ? "PASS" : "FAIL"}</td><td>${esc(check.phase)}</td><td>${esc(check.name)}</td><td class="mono">${esc(check.detail)}</td></tr>`,
    )
    .join("\n");
  const pairRows = pairs
    .map(
      (pair) =>
        `<tr class="${pair.ok ? "ok" : "bad"}"><td>${pair.ok ? "PASS" : "FAIL"}</td><td>${esc(pair.phase)}</td><td class="mono">${esc(pair.name)} · ${pair.width}px</td><td class="mono">${esc(pair.reason)}${pair.pixelDiff && pair.pixelDiff.changedRatio !== undefined ? ` · 像素差 ${pair.pixelDiff.changedRatio} · maxΔ ${pair.pixelDiff.maxDelta}` : ""}</td></tr>`,
    )
    .join("\n");
  const html = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8" /><title>Sandbox/Device read surfaces · evidence</title>
<style>
body{font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:24px;background:#0d1117;color:#e6edf3}
h1{font-size:22px}h2{font-size:16px;margin-top:28px}
table{border-collapse:collapse;width:100%;margin:12px 0}th,td{border:1px solid #30363d;padding:6px 8px;text-align:left;vertical-align:top}
th{background:#161b22}tr.ok td:first-child{color:#3fb950}tr.bad td:first-child{color:#f85149}
.mono{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;overflow-wrap:anywhere;font-size:11px}
figure{margin:10px 0;background:#161b22;border:1px solid #30363d;border-radius:8px;overflow:hidden}
figure img{display:block;width:100%;height:auto}figcaption{padding:6px 10px;color:#8b949e;font-size:12px}
.grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:14px}
.grid figure{margin:0}
</style></head><body>
<h1>Sandbox / Device read surfaces · keel-work-ia C.4</h1>
<p>Generated ${esc(report.generatedAt)} by <span class="mono">scripts/sandbox-ui-evidence.mjs</span> from two packaged web builds.
Before: <span class="mono">${esc(report.provenance.before.head)}</span> built from <span class="mono">${esc(report.provenance.before.source)}</span>
(${report.provenance.before.treeDirty ? "working tree dirty" : "clean tree"}, package sha256 <span class="mono">${esc(report.beforePackageSha)}</span>).
After: <span class="mono">${esc(report.provenance.after.head)}</span> built from <span class="mono">${esc(report.provenance.after.source)}</span>
(${report.provenance.after.treeDirty ? "working tree dirty" : "clean tree"}, package sha256 <span class="mono">${esc(report.afterPackageSha)}</span>).
Ancestry: <span class="mono">${esc(report.provenance.ancestry.detail)}</span>.</p>
<p><strong>${checks.filter((c) => c.ok).length}/${checks.length}</strong> checks passed · <strong>${shots.length}</strong> screenshots at 1280 / 390 × dark / light · <strong>UNCOVERED=${uncovered.length}</strong> ·
<strong>theme pairs differing=${pairs.length - identicalPairs.length}/${pairs.length}</strong> · <strong>outcome=${report.outcome.ok ? "PASS" : "FAIL"}</strong>.</p>
<p>每个 dark/light 对都按解码后的像素断言：文件 sha256 不同，且至少一个像素的 RGB 不同（<span class="mono">report.json</span> 的 <span class="mono">themePairs</span> 记录 sha256、像素差比例与 maxΔ）。外观偏好写在 NSH 的命名空间键 <span class="mono">nsh:com.fde2e.keel:keel:appearance</span>，每次 open 都断言 <span class="mono">.nsh-root</span> 的 scheme class 真的换到了请求的主题。</p>
<h2>Changed files · before / after</h2>
<p>每次截图都是真实打包页面（<span class="mono">?fixture=1</span> 开发态身份 + 本脚本提供的设备/Sandbox HTTP 服务）。「新增文件」表示基线没有这个面，before 无可截图的对象。</p>
<table><thead><tr><th>file</th><th>before</th><th>after</th></tr></thead><tbody>${fileRows}</tbody></table>
<h2>Theme pairs</h2><table><thead><tr><th></th><th>phase</th><th>shot</th><th>measurement</th></tr></thead><tbody>${pairRows}</tbody></table>
<h2>Checks</h2><table><thead><tr><th></th><th>phase</th><th>check</th><th>detail</th></tr></thead><tbody>${checkRows}</tbody></table>
${groups.join("\n")}
</body></html>
`;
  writeFileSync(join(OUT, "report.html"), html);
  // The machine-readable summary: one line a reviewer (or a gate) can read
  // without opening the HTML.
  const summary = {
    script: "scripts/sandbox-ui-evidence.mjs",
    report: join(OUT, "report.json"),
    html: join(OUT, "report.html"),
    before: { head: report.provenance.before.head, source: report.provenance.before.source, treeDirty: report.provenance.before.treeDirty, packageSha: report.beforePackageSha },
    after: { head: report.provenance.after.head, source: report.provenance.after.source, treeDirty: report.provenance.after.treeDirty, packageSha: report.afterPackageSha },
    ancestry: report.provenance.ancestry,
    checks: { passed: checks.filter((c) => c.ok).length, total: checks.length, failed: failed.map((check) => check.name) },
    shots: { total: shots.length, widths: report.widths, themes: report.themes },
    themePairs: { total: pairs.length, differing: pairs.length - identicalPairs.length, identical: identicalPairs.map((pair) => `${pair.phase} ${pair.width} ${pair.name}`) },
    themeMeasurement: measured,
    appearanceApplied: appearanceApplied.filter((entry) => entry.appliedOk !== true).map((entry) => `${entry.viewport}/${entry.theme}`),
    routes: routes.filter((entry) => entry.ok !== true).map((entry) => `${entry.viewport}/${entry.theme} ${entry.path} → ${entry.route}`),
    uncovered: report.uncovered,
    outcome: report.outcome,
  };
  console.log(`report: ${join(OUT, "report.html")} — checks ${checks.filter((c) => c.ok).length}/${checks.length}, shots ${shots.length}, uncovered=${uncovered.length}, themePairs differing=${pairs.length - identicalPairs.length}/${pairs.length}, ancestry=${ancestry.ok ? "ok" : "FAIL"}`);
  console.log(`summary ${JSON.stringify(summary)}`);
  if (report.outcome.ok !== true) {
    for (const row of uncovered) console.error(`UNCOVERED ${row.file}`);
    for (const check of failed) console.error(`FAIL ${check.name}: ${check.detail}`);
    for (const pair of identicalPairs) console.error(`IDENTICAL THEME PAIR ${pair.phase} ${pair.width} ${pair.name}: ${pair.reason}`);
    for (const entry of routes.filter((item) => item.ok !== true)) console.error(`ROUTE ${entry.viewport}/${entry.theme}: ${entry.path} → ${entry.route}`);
    for (const entry of appearanceApplied.filter((item) => item.appliedOk !== true)) console.error(`APPEARANCE ${entry.viewport}/${entry.theme}: ${JSON.stringify(entry.detail)}`);
    if (!ancestry.ok) console.error(`ANCESTRY ${ancestry.detail}`);
    process.exit(1);
  }
}

if (REPORT_ONLY) {
  writeReport();
} else {
  runPhase().catch((error) => {
    console.error(error);
    process.exit(1);
  });
}
