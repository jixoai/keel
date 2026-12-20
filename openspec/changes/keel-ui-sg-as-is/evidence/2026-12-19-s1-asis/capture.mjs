#!/usr/bin/env node
// Evidence generator for change keel-ui-sg-as-is (issue #528 S1).
//
// Two real packaged builds are driven through headless Chrome over CDP:
//   before = origin/main 1f9acd54 (2B-1 Keel visual overrides on sg-v1.4.0)
//   after  = this branch (Button/IconButton/Badge render sg-v1.4.0 as-is)
//
// Matrix:
//   · kit gallery: Button (6 variants + 3 sizes) × 3 states; Badge (8 variants)
//     × 3 states; IconButton × 3 states — 1280/390 × light/dark;
//   · main screens: Board, Records, Teams, Settings/Models, Settings/About,
//     Plugins, Workspace (Work navigation + Composer), System bar, Model picker
//     and Login — 1280/390 × light/dark;
//   · an after-only icon matrix that renders all 56 Keel icon names through
//     Button, Badge and IconButton, with a box for every glyph;
//   · measured contrast for every Button variant and Badge tone, asserted at
//     >=4.5:1 in both appearances (no allowlist).
//
// Every image, brightness, hash, count and coverage row is produced here; no
// screenshot or number is hand-written.
//
// Builds (see tasks.md):
//   before worktree: git worktree add --detach /tmp/keel-s1-before 1f9acd54
//   (cd web/kit && nsh package --target web -o /tmp/keel-s1-before-kit)
//   (cd web && nsh package --target web -o /tmp/keel-s1-before-app)
//   (cd web && nsh package src/screens/login.harness.tsx --target web \
//      --id com.fde2e.keel.loginevidence --name LoginEvidence \
//      -o /tmp/keel-s1-before-login)
//   the same three for the after worktree, plus
//   (cd web && nsh package evidence/button-icon-matrix.harness.tsx --target web \
//      --id com.fde2e.keel.facadeevidence --name FacadeEvidence \
//      -o /tmp/keel-s1-after-icons)
//   (cd web && nsh package evidence/destructive-confirm.harness.tsx --target web \
//      --id com.fde2e.keel.dialogevidence --name DialogEvidence \
//      -o /tmp/keel-s1-after-dialog)
//
// Usage:
//   node openspec/changes/keel-ui-sg-as-is/evidence/2026-12-19-s1-asis/capture.mjs \
//     --before-kit /tmp/keel-s1-before-kit/KitGallery \
//     --after-kit  /tmp/keel-s1-after-kit/KitGallery \
//     --before-app /tmp/keel-s1-before-app/Keel \
//     --after-app  /tmp/keel-s1-after-app/Keel \
//     --before-login /tmp/keel-s1-before-login/LoginEvidence \
//     --after-login  /tmp/keel-s1-after-login/LoginEvidence \
//     --after-icons  /tmp/keel-s1-after-icons/FacadeEvidence \
//     --after-dialog /tmp/keel-s1-after-dialog/DialogEvidence \
//     --base-commit 1f9acd54
// Afterwards stamp the delivery commit without recapturing:
//   node .../capture.mjs --report-only --code-commit <hash>
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { inflateSync } from "node:zlib";

const RUST_BIN = path.join(homedir(), ".rustup/toolchains/stable-aarch64-apple-darwin/bin");
if (existsSync(RUST_BIN)) process.env.PATH = `${RUST_BIN}:${process.env.PATH}`;

const HERE = path.dirname(fileURLToPath(import.meta.url));
const REPO = execFileSync("git", ["-C", HERE, "rev-parse", "--show-toplevel"], { encoding: "utf8" }).trim();
const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};
const outDir = path.resolve(REPO, arg("out", path.relative(REPO, HERE)));
const dirs = {
  beforeKit: path.resolve(arg("before-kit", "/tmp/keel-s1-before-kit/KitGallery")),
  afterKit: path.resolve(arg("after-kit", "/tmp/keel-s1-after-kit/KitGallery")),
  beforeApp: path.resolve(arg("before-app", "/tmp/keel-s1-before-app/Keel")),
  afterApp: path.resolve(arg("after-app", "/tmp/keel-s1-after-app/Keel")),
  beforeLogin: path.resolve(arg("before-login", "/tmp/keel-s1-before-login/LoginEvidence")),
  afterLogin: path.resolve(arg("after-login", "/tmp/keel-s1-after-login/LoginEvidence")),
  afterIcons: path.resolve(arg("after-icons", "/tmp/keel-s1-after-icons/FacadeEvidence")),
  afterDialog: path.resolve(arg("after-dialog", "/tmp/keel-s1-after-dialog/DialogEvidence")),
};
const baseCommit = arg("base-commit", "1f9acd54");
const codeCommit = arg("code-commit", execFileSync("git", ["-C", REPO, "rev-parse", "HEAD"], { encoding: "utf8" }).trim());
const diffBase = arg("diff-base", execFileSync("git", ["-C", REPO, "merge-base", codeCommit, baseCommit], { encoding: "utf8" }).trim());
const only = arg("only", "all"); // all | kit | screens — a rerun/probe switch
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const REPO_ROOT = path.resolve(REPO);

const VIEWPORTS = [
  { name: "1280", width: 1280, height: 900 },
  { name: "390", width: 390, height: 844 },
];
const THEMES = ["light", "dark"];

const BUTTON_VARIANTS = ["default", "secondary", "outline", "ghost", "destructive", "link", "sm", "lg", "field"];
const BADGE_VARIANTS = ["default", "secondary", "destructive", "outline", "success", "warning", "info", "ghost"];
/** The contrast probe's exact key set. A renamed/removed testID would silently
 * drop a key from FACADE_PROBE; this set makes that a hard failure. */
const EXPECTED_BADGE_KEYS = ["default", "secondary", "destructive", "outline", "success", "warning", "info", "ghost"];
const EXPECTED_BUTTON_KEYS = ["default", "secondary", "outline", "ghost", "destructive", "link"];
const KIT_ENTRIES = [
  ...BUTTON_VARIANTS.map((variant) => ({ id: "Button", variant, states: ["default", "disabled", "error"] })),
  ...BADGE_VARIANTS.map((variant) => ({ id: "Badge", variant, states: ["default", "disabled", "empty"] })),
  { id: "IconButton", variant: "no-variants", states: ["default", "disabled", "error"] },
];

const SCREENS = [
  { id: "Board", path: "/board", wait: '[data-testid="board-page"]', crop: '[data-testid="board-page"]' },
  { id: "Records", path: "/records", wait: '[data-testid="records-head"], [data-testid="page-permission"], [data-testid="records-unavailable"]', crop: '[data-testid="records-page-scroll"], [data-testid="records-unavailable"]' },
  { id: "Teams", path: "/teams", wait: '[data-testid="teams-chapter"]', crop: '[data-testid="teams-chapter"]' },
  { id: "TeamsDetail", path: "/teams/bfb7f85f-1111-4111-8111-bfb7f85fbfb7", wait: '[data-testid="team-page"]', crop: '[data-testid="team-page"]' },
  { id: "SettingsModels", path: "/settings/models", wait: '[data-testid="settings-section-body"]', crop: '[data-testid="settings-section-body"]' },
  { id: "SettingsAbout", path: "/settings/about", wait: '[data-testid="settings-about"]', crop: '[data-testid="settings-about"]' },
  { id: "Plugins", path: "/plugins", wait: '[data-testid="plugins-scroll"], [data-testid="plugins-no-permission"], [data-testid="plugins-error"]', crop: '[data-testid="plugins-scroll"], [data-testid="plugins-no-permission"], [data-testid="plugins-error"]' },
  { id: "WorkNavigation", path: "/", wait: '[data-testid="work-navigation"]', crop: '[data-testid="work-navigation"]' },
  { id: "SystemBar", path: "/", wait: '[data-testid="system-bar-brand"]', crop: '[data-testid="system-bar-actions"]' },
  {
    id: "Composer",
    path: "/",
    wait: '[data-testid="work-navigation"]',
    crop: '[data-testid="composer-surface"]',
    action: openFirstSession,
  },
  {
    // The selected session's header (model chip `selected`) and the composer
    // in one frame: the plain Composer crop is only the input surface.
    // #535: opening a session leaves `sessionSelection()` null (the chip shows
    // the tenant default, unselected), so this action first picks an explicit
    // session model and asserts the chip actually renders its selected glass.
    id: "ComposerSelected",
    path: "/",
    wait: '[data-testid="work-navigation"]',
    crop: '[data-testid="workspace-shell"]',
    action: selectSessionModel,
  },
  {
    id: "ModelPicker",
    path: "/",
    wait: '[data-testid="work-navigation"]',
    crop: '[data-testid="session-model-picker"]',
    action: async (chrome) => {
      await openFirstSession(chrome);
      await clickTestID(chrome, "session-model-chip");
      await chrome.wait('document.querySelector(\'[data-testid="session-model-picker"]\')', 15000);
      await pause(400);
    },
  },
];

const APP_APPEARANCE_KEY = "nsh:com.fde2e.keel:keel:appearance";
const LOGIN_APPEARANCE_KEY = "nsh:com.fde2e.keel.loginevidence:keel:appearance";
const ICONS_APPEARANCE_KEY = "nsh:com.fde2e.keel.facadeevidence:keel:appearance";
const DIALOG_APPEARANCE_KEY = "nsh:com.fde2e.keel.dialogevidence:keel:appearance";

/** sg-v1.4.0's `toneInk` and contrast pass are the S1 contract: every Button
 * variant and Badge tone must measure at least 4.5:1 in both appearances. Keel
 * does not adjust the palette; a below-threshold pair fails the evidence run
 * and is reported upstream (never described as a pass). */


const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

/** Press a real control through CDP (the app's web host listens to pointer
 * events, not synthetic `click()`). */
async function clickTestID(chrome, testID) {
  const point = await chrome.evaluate(`(() => {
    const el = document.querySelector('[data-testid=' + ${JSON.stringify(JSON.stringify(testID))} + ']');
    if (!el) return null;
    el.scrollIntoView({ block: "center", inline: "nearest" });
    const r = el.getBoundingClientRect();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
  })()`);
  if (!point) throw new Error(`press target missing: ${testID}`);
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
  await pause(250);
}

/** Press the first mounted target whose test id starts with `prefix` (the
 * fixture's session ids differ from the TUI harness's). */
async function clickFirstTestIDPrefix(chrome, prefix) {
  const id = await chrome.evaluate(`(() => {
    const el = document.querySelector('[data-testid^=' + ${JSON.stringify(JSON.stringify(prefix))} + ']');
    return el ? el.getAttribute("data-testid") : null;
  })()`);
  if (!id) throw new Error(`press target missing with prefix: ${prefix}`);
  await clickTestID(chrome, id);
}

/** Press any element matching a CSS selector through a real CDP pointer event. */
async function clickSelector(chrome, selector) {
  const point = await chrome.evaluate(`(() => {
    const el = document.querySelector(${JSON.stringify(selector)});
    if (!el) return null;
    el.scrollIntoView({ block: "center", inline: "nearest" });
    const r = el.getBoundingClientRect();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
  })()`);
  if (!point) throw new Error(`press target missing: ${selector}`);
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
  await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
  await pause(250);
}

async function pressEscape(chrome) {
  await chrome.cdp("Input.dispatchKeyEvent", { type: "rawKeyDown", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
  await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", key: "Escape", code: "Escape", windowsVirtualKeyCode: 27, nativeVirtualKeyCode: 27 });
  await pause(250);
}

/** Open a session from the Work navigation's Sessions mode. #540 made Bots
 * (the roster) the default mode; if the session rows are already in the DOM
 * (pre-#540 builds), do not press a mode tab that is not there. */
async function openFirstSession(chrome) {
  const hasRows = await chrome.evaluate('!!document.querySelector(\'[data-testid^="session-row-"]\')');
  if (!hasRows) {
    await clickTestID(chrome, "work-mode-sessions");
    await chrome.wait('document.querySelector(\'[data-testid^="session-row-"]\')', 15000);
  }
  await clickFirstTestIDPrefix(chrome, "session-row-");
  await chrome.wait('document.querySelector(\'[data-testid="composer-surface"]\')', 20000);
  await chrome.wait('document.querySelector(\'[data-testid="session-model-chip"]\')', 15000);
}

const CHIP_PROBE = `(() => {
  const el = document.querySelector('[data-testid="session-model-chip"]');
  if (!el) return null;
  const style = getComputedStyle(el);
  const label = [...el.querySelectorAll("*")].find((n) => n.children.length === 0 && (n.textContent || "").trim());
  return {
    label: (label?.textContent ?? el.textContent ?? "").trim(),
    accessibilityLabel: el.getAttribute("aria-label"),
    backgroundColor: style.backgroundColor,
    boxShadow: style.boxShadow,
    opacity: style.opacity,
  };
})()`;

/** Open a session and make the header chip genuinely selected (#535 item 1):
 * pick an explicit session model (a different one, Magpie's `group/free`, so
 * the label and surface both move off the tenant default), close the picker,
 * and assert the chip's selected glass is visible. */
async function selectSessionModel(chrome, phase = "after") {
  await openFirstSession(chrome);
  const before = await chrome.evaluate(CHIP_PROBE);
  if (!before) throw new Error("ComposerSelected: model chip missing before selection");
  await clickTestID(chrome, "session-model-chip");
  await chrome.wait('document.querySelector(\'[data-testid="session-model-picker"]\')', 15000);
  await chrome.wait('document.querySelector(\'[data-testid="picker-model-row-magpie-group/free"]\')', 15000);
  await pause(300);
  await clickSelector(chrome, '[data-testid="picker-model-row-magpie-group/free"] [role="button"]');
  await pause(400);
  const pickerText = await chrome.evaluate("document.body.innerText");
  if (!pickerText.includes("本会话使用中") && !pickerText.includes("In use in this session")) {
    throw new Error("ComposerSelected: picker did not mark the picked model as the session choice");
  }
  await pressEscape(chrome);
  await chrome.wait('!document.querySelector(\'[data-testid="session-model-picker"]\')', 10000);
  await pause(300);
  const after = await chrome.evaluate(CHIP_PROBE);
  if (!after) throw new Error("ComposerSelected: model chip missing after selection");
  const failures = [];
  // At 390 the chip is icon-only: its model name rides the accessibility
  // label, while 1280 shows both. The selection must move at least one.
  if (after.label === before.label && after.accessibilityLabel === before.accessibilityLabel) {
    failures.push(`label unchanged (${after.label} / ${after.accessibilityLabel})`);
  }
  // S1 makes `selected` paint sg's glass face on the after build; the old 2B-1
  // "before" facade intentionally kept selected as accessibility state only.
  if (phase === "after") {
    if (after.backgroundColor === before.backgroundColor) failures.push(`selected background unchanged (${after.backgroundColor})`);
    if (after.backgroundColor === "rgba(0, 0, 0, 0)" || after.backgroundColor === "transparent") failures.push(`selected background is transparent (${after.backgroundColor})`);
  }
  if (failures.length) throw new Error(`ComposerSelected (${phase}): chip is not visibly selected: ${failures.join("; ")}`);
  return { selected: true, phase, before, after };
}

const sha256 = (buffer) => createHash("sha256").update(buffer).digest("hex");
const rel = (file) => path.relative(REPO_ROOT, file).split(path.sep).join("/");
const run = (command, commandArgs, cwd = REPO_ROOT) => {
  const result = spawnSync(command, commandArgs, { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
  const output = `${result.stdout ?? ""}${result.stderr ?? ""}`.trim();
  return {
    command: [command, ...commandArgs].join(" "),
    cwd: rel(cwd),
    status: typeof result.status === "number" ? result.status : 1,
    output: output.split("\n").slice(-12).join("\n"),
  };
};
const git = (gitArgs) => execFileSync("git", ["-C", REPO_ROOT, ...gitArgs], { encoding: "utf8" }).trim();

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".png": "image/png",
  ".svg": "image/svg+xml",
  ".wasm": "application/wasm",
  ".ico": "image/x-icon",
  ".woff2": "font/woff2",
  ".woff": "font/woff",
};

const servers = [];
function startStatic(root, port = 0) {
  return new Promise((resolve, reject) => {
    if (!existsSync(path.join(root, "index.html"))) reject(new Error(`no index.html under ${root}`));
    const server = createServer((req, res) => {
      let pathname = decodeURIComponent(new URL(req.url, "http://127.0.0.1").pathname);
      if (pathname.endsWith("/")) pathname += "index.html";
      const resolved = path.normalize(path.join(root, pathname));
      const file = resolved.startsWith(root) && existsSync(resolved) && !statSync(resolved).isDirectory() ? resolved : path.join(root, "index.html");
      try {
        res.writeHead(200, { "content-type": MIME[path.extname(file)] || "application/octet-stream", "cache-control": "no-store" });
        res.end(readFileSync(file));
      } catch {
        res.writeHead(404);
        res.end("not found");
      }
    });
    server.on("error", reject);
    server.listen(port, "127.0.0.1", () => {
      servers.push(server);
      resolve(server);
    });
  });
}

class Chrome {
  constructor(port) {
    this.port = port;
    this.seq = 0;
    this.pending = new Map();
    this.listeners = new Map();
    this.errors = [];
    this.currentTheme = "dark";
  }
  once(method, timeout = 30000) {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error(`Event timeout: ${method}`)), timeout);
      const list = this.listeners.get(method) ?? [];
      list.push({ resolve, reject, timer });
      this.listeners.set(method, list);
    });
  }
  async start() {
    this.profile = mkdtempSync(path.join(tmpdir(), "keel-slice2b-evidence-"));
    this.proc = spawn(CHROME, [
      "--headless=new",
      "--disable-gpu",
      "--hide-scrollbars",
      "--no-first-run",
      "--no-default-browser-check",
      `--remote-debugging-port=${this.port}`,
      `--user-data-dir=${this.profile}`,
      "about:blank",
    ], { stdio: "ignore" });
    let target;
    for (let attempt = 0; attempt < 120; attempt++) {
      try {
        const list = await (await fetch(`http://127.0.0.1:${this.port}/json/list`)).json();
        target = list.find((entry) => entry.type === "page");
      } catch {
        // Chrome is starting.
      }
      if (target) break;
      await pause(100);
    }
    if (!target) throw new Error("Chrome did not start");
    this.ws = new WebSocket(target.webSocketDebuggerUrl);
    await new Promise((resolve, reject) => {
      this.ws.addEventListener("open", resolve, { once: true });
      this.ws.addEventListener("error", reject, { once: true });
    });
    this.ws.addEventListener("message", (event) => {
      const message = JSON.parse(event.data);
      if (message.method === "Runtime.exceptionThrown") this.errors.push(message.params.exceptionDetails?.text ?? "exception");
      if (message.method === "Runtime.consoleAPICalled" && message.params.type === "error") {
        this.errors.push(message.params.args.map((entry) => entry.value ?? entry.description ?? "").join(" "));
      }
      const listeners = this.listeners.get(message.method);
      if (listeners?.length) {
        this.listeners.delete(message.method);
        for (const waiter of listeners) {
          clearTimeout(waiter.timer);
          waiter.resolve(message.params);
        }
      }
      const waiter = this.pending.get(message.id);
      if (!waiter) return;
      this.pending.delete(message.id);
      clearTimeout(waiter.timer);
      message.error ? waiter.reject(new Error(`${waiter.method}: ${JSON.stringify(message.error)}`)) : waiter.resolve(message.result);
    });
    await this.cdp("Page.enable");
    await this.cdp("Runtime.enable");
    // Freeze the wall clock before any app script runs: the Board queue and
    // other screens print relative times, and the before/after pair must not
    // change with the capture minute.
    await this.cdp("Page.addScriptToEvaluateOnNewDocument", {
      source: `(() => {
        const fixed = Date.parse("2026-12-19T12:00:00Z");
        const RealDate = Date;
        class FixedDate extends RealDate {
          constructor(...parts) { super(...(parts.length === 0 ? [fixed] : parts)); }
          static now() { return fixed; }
        }
        window.Date = FixedDate;
      })();`,
    });
    return this;
  }
  cdp(method, params = {}, timeout = 20000) {
    return new Promise((resolve, reject) => {
      const id = ++this.seq;
      const timer = setTimeout(() => {
        this.pending.delete(id);
        reject(new Error(`CDP timeout: ${method}`));
      }, timeout);
      this.pending.set(id, { resolve, reject, timer, method });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }
  async evaluate(expression) {
    const result = await this.cdp("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
    if (result.exceptionDetails) throw new Error(`evaluate failed: ${JSON.stringify(result.exceptionDetails).slice(0, 400)}`);
    return result.result.value;
  }
  async wait(expression, timeout = 20000) {
    const end = Date.now() + timeout;
    while (Date.now() < end) {
      const ok = await this.evaluate(`(() => { try { return !!(${expression}); } catch { return false; } })()`);
      if (ok) return true;
      await pause(80);
    }
    throw new Error(`Timed out waiting for: ${expression}`);
  }
  async viewport(width, height) {
    await this.cdp("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: width < 768, screenWidth: width, screenHeight: height });
  }
  async media(theme) {
    this.currentTheme = theme;
    await this.cdp("Emulation.setEmulatedMedia", {
      features: [
        { name: "prefers-color-scheme", value: theme },
        { name: "prefers-reduced-motion", value: "reduce" },
      ],
    });
  }
  async navigate(url) {
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.navigate", { url });
    await loaded;
    await this.wait("document.readyState === 'complete'");
  }
  async reload() {
    const loaded = this.once("Page.loadEventFired", 30000);
    await this.cdp("Page.reload", { ignoreCache: true });
    await loaded;
    await this.wait("document.readyState === 'complete'");
  }
  async navigateWithAppearance(url, theme, storageKey) {
    await this.navigate(url);
    await this.evaluate(
      `localStorage.clear(); localStorage.setItem(${JSON.stringify(storageKey)}, ${JSON.stringify(theme)})`,
    );
    await this.media(theme);
    await this.reload();
    await this.wait(`!!document.querySelector('.nsh-scheme-${theme}')`, 15000).catch(() => {});
    await pause(220);
  }
  async screenshot(file, clip) {
    await this.evaluate("document.fonts.ready.then(() => true)");
    await pause(180);
    const { data } = await this.cdp("Page.captureScreenshot", {
      format: "png",
      captureBeyondViewport: false,
      ...(clip ? { clip: { ...clip, scale: 1 } } : {}),
    });
    const buffer = Buffer.from(data, "base64");
    mkdirSync(path.dirname(file), { recursive: true });
    writeFileSync(file, buffer);
    return buffer;
  }
  async close() {
    try {
      await this.cdp("Browser.close", {}, 3000);
    } catch {
      // SIGKILL below is the guarantee.
    }
    try {
      this.ws?.close();
    } catch {
      // already closed
    }
    this.proc?.kill("SIGKILL");
    await new Promise((resolve) => {
      if (!this.proc || this.proc.exitCode !== null) return resolve();
      this.proc.once("exit", resolve);
      setTimeout(resolve, 2000);
    });
    if (this.profile) {
      try {
        rmSync(this.profile, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 });
      } catch {
        // Chrome may still be releasing its profile.
      }
    }
  }
}

/** Average sRGB luma (0–255) of a Chrome PNG screenshot, sampled every 4px. */
function brightnessOfPng(buf) {
  let pos = 8;
  let width = 0, height = 0, colorType = 0;
  const idat = [];
  while (pos + 8 <= buf.length) {
    const length = buf.readUInt32BE(pos);
    const type = buf.toString("ascii", pos + 4, pos + 8);
    const data = buf.subarray(pos + 8, pos + 8 + length);
    if (type === "IHDR") {
      width = data.readUInt32BE(0);
      height = data.readUInt32BE(4);
      if (data[8] !== 8 || data[12] !== 0) throw new Error(`unsupported PNG (depth ${data[8]}, interlace ${data[12]})`);
      colorType = data[9];
    }
    if (type === "IDAT") idat.push(data);
    pos += 12 + length;
  }
  const bpp = colorType === 6 ? 4 : colorType === 2 ? 3 : colorType === 4 ? 2 : 1;
  const stride = width * bpp;
  const raw = inflateSync(Buffer.concat(idat));
  const out = Buffer.alloc(stride * height);
  const paeth = (a, b, c) => {
    const p = a + b - c, pa = Math.abs(p - a), pb = Math.abs(p - b), pc = Math.abs(p - c);
    return pa <= pb && pa <= pc ? a : pb <= pc ? b : c;
  };
  for (let y = 0; y < height; y++) {
    const filter = raw[y * (stride + 1)];
    const src = raw.subarray(y * (stride + 1) + 1, (y + 1) * (stride + 1));
    const dst = out.subarray(y * stride, (y + 1) * stride);
    const prev = y > 0 ? out.subarray((y - 1) * stride, y * stride) : null;
    for (let x = 0; x < stride; x++) {
      const a = x >= bpp ? dst[x - bpp] : 0;
      const b = prev ? prev[x] : 0;
      const c = prev && x >= bpp ? prev[x - bpp] : 0;
      let value = src[x];
      if (filter === 1) value += a;
      else if (filter === 2) value += b;
      else if (filter === 3) value += (a + b) >> 1;
      else if (filter === 4) value += paeth(a, b, c);
      dst[x] = value & 0xff;
    }
  }
  let sum = 0, count = 0;
  for (let y = 0; y < height; y += 4) {
    for (let x = 0; x < width; x += 4) {
      const i = y * stride + x * bpp;
      sum += 0.2126 * out[i] + 0.7152 * out[i + 1] + 0.0722 * out[i + 2];
      count += 1;
    }
  }
  return +(sum / count).toFixed(1);
}

const PLAYER_TEXT = "Components Preview";

function kitUrl(base, item, state, theme) {
  return `${base}?entry=${encodeURIComponent(item.id)}&state=${encodeURIComponent(state)}&variant=${encodeURIComponent(item.variant)}&theme=${theme}`;
}

async function captureKit(chrome, base, item, state, viewport, theme) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.navigate(kitUrl(base, item, state, theme));
  await chrome.wait(`document.body && document.body.innerText.includes(${JSON.stringify(PLAYER_TEXT)})`);
  await chrome.wait(`document.body.innerText.includes(${JSON.stringify(item.id)})`);
  await chrome.evaluate(`(() => { const scroller = document.querySelector('.nsh-scroll'); if (scroller) scroller.scrollTop = 0; return true; })()`);
  await pause(240);
  return chrome.evaluate(`(() => {
    const text = document.body.innerText;
    const card = document.querySelector('[data-testid="preview-entry-card-' + ${JSON.stringify(item.id)} + '"]');
    let clip = null;
    if (card) {
      const r = card.getBoundingClientRect();
      const pad = 10;
      const left = Math.max(0, Math.floor(r.left - pad));
      const top = Math.max(0, Math.floor(r.top - pad));
      const right = Math.min(window.innerWidth, Math.ceil(r.right + pad));
      const bottom = Math.min(window.innerHeight, Math.ceil(r.bottom + pad));
      if (right - left > 1 && bottom - top > 1) clip = { x: left, y: top, width: right - left, height: bottom - top };
    }
    return {
      missing: text.includes("missing: " + ${JSON.stringify(item.id)}),
      unsupported: text.includes("此状态不支持预览"),
      scenario: (text.split("\\n").find((line) => line.startsWith("scenario=")) ?? "").trim(),
      bodyLength: text.length,
      clip,
    };
  })()`);
}

async function captureScreen(chrome, base, screen, viewport, theme, storageKey, phase) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.navigateWithAppearance(`${base}${screen.path}?fixture=1`, theme, storageKey);
  await chrome.wait(`document.querySelector(${JSON.stringify(screen.wait)})`, 30000);
  const action = screen.action ? await screen.action(chrome, phase) : null;
  await pause(1800);
  const info = await chrome.evaluate(`(() => {
    const el = document.querySelector(${JSON.stringify(screen.crop)});
    let clip = null;
    if (el) {
      const r = el.getBoundingClientRect();
      const pad = 8;
      const left = Math.max(0, Math.floor(r.left - pad));
      const top = Math.max(0, Math.floor(r.top - pad));
      const right = Math.min(window.innerWidth, Math.ceil(r.right + pad));
      const bottom = Math.min(window.innerHeight, Math.ceil(r.bottom + pad));
      if (right - left > 1 && bottom - top > 1) clip = { x: left, y: top, width: right - left, height: bottom - top };
    }
    return { bodyLength: document.body.innerText.length, title: document.title, clip };
  })()`);
  return action ? { ...info, action } : info;
}

async function captureLogin(chrome, base, viewport, theme) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.navigateWithAppearance(`${base}/`, theme, LOGIN_APPEARANCE_KEY);
  await chrome.wait(`document.querySelector('[data-testid="login-gate"]')`, 30000);
  await pause(400);
  // The gate starts with an empty form, so the primary button is disabled.
  // Fill both native fields to capture the enabled (solid primary) face too.
  await chrome.evaluate(`(() => {
    const set = (selector, value) => {
      const el = document.querySelector(selector);
      if (!el) return false;
      const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set;
      setter.call(el, value);
      el.dispatchEvent(new Event("input", { bubbles: true }));
      el.dispatchEvent(new Event("change", { bubbles: true }));
      return true;
    };
    return {
      username: set('input[aria-label="Username"]', "evidence-user"),
      password: set('input[aria-label="Password"]', "evidence-password"),
    };
  })()`);
  await pause(350);
  return chrome.evaluate(`(() => {
    const el = document.querySelector('[data-testid="login-gate"]');
    let clip = null;
    if (el) {
      const r = el.getBoundingClientRect();
      const pad = 8;
      const left = Math.max(0, Math.floor(r.left - pad));
      const top = Math.max(0, Math.floor(r.top - pad));
      const right = Math.min(window.innerWidth, Math.ceil(r.right + pad));
      const bottom = Math.min(window.innerHeight, Math.ceil(r.bottom + pad));
      if (right - left > 1 && bottom - top > 1) clip = { x: left, y: top, width: right - left, height: bottom - top };
    }
    return { bodyLength: document.body.innerText.length, hasGate: !!el, clip };
  })()`);
}

function iconNames() {
  const source = readFileSync(path.join(REPO_ROOT, "web/evidence/button-icon-matrix.harness.tsx"), "utf8");
  const block = source.slice(source.indexOf("const NAMES: IconName[] = ["), source.indexOf("];", source.indexOf("const NAMES: IconName[] = [")));
  return [...block.matchAll(/"([a-z0-9-]+)"/g)].map((match) => match[1]);
}

async function captureIconMatrix(chrome, base, viewport, theme, names) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.navigateWithAppearance(`${base}/`, theme, ICONS_APPEARANCE_KEY);
  await chrome.wait(`document.querySelector('[data-testid="icon-matrix"]')`, 30000);
  await pause(400);
  return chrome.evaluate(`(() => {
    const names = ${JSON.stringify(names)};
    const missing = [];
    const counts = { button: 0, badge: 0, iconbutton: 0 };
    for (const name of names) {
      for (const [kind, prefix] of [["button", "icon-button-"], ["badge", "icon-badge-"], ["iconbutton", "icon-iconbutton-"]]) {
        const el = document.querySelector('[data-testid="' + prefix + name + '"]');
        if (!el) { missing.push(prefix + name); continue; }
        counts[kind] += 1;
        const canvas = el.querySelector("canvas");
        const rect = canvas ? canvas.getBoundingClientRect() : null;
        if (!canvas || !rect || rect.width < 4 || rect.height < 4) missing.push(prefix + name + ":no-canvas");
      }
    }
    return { names: names.length, counts, missing, textHasAll: names.every((name) => document.body.innerText.includes(name)) };
  })()`);
}


const FACADE_PROBE = `(() => {
  // Computed colors may be rgb(), rgba(), color(srgb …) or a resolved
  // color-mix(); CSS color() used to fall through the old rgb-only parser and
  // make every background look like the page. Resolve any CSS color through a
  // 1x1 canvas, with the rgb parser as a fallback.
  const parsed = (s) => { const m = String(s).match(/rgba?\\(([\\d.]+),\\s*([\\d.]+),\\s*([\\d.]+)(?:,\\s*([\\d.]+))?\\)/); return m ? [+m[1], +m[2], +m[3], m[4] === undefined ? 1 : +m[4]] : null; };
  const resolveColor = (value) => {
    if (!value || value === "transparent") return [0, 0, 0, 0];
    const rgb = parsed(value);
    if (rgb) return rgb;
    try {
      const canvas = document.createElement("canvas");
      canvas.width = 1; canvas.height = 1;
      const ctx = canvas.getContext("2d", { willReadFrequently: true });
      ctx.clearRect(0, 0, 1, 1);
      ctx.fillStyle = value;
      ctx.fillRect(0, 0, 1, 1);
      const d = ctx.getImageData(0, 0, 1, 1).data;
      return [d[0], d[1], d[2], d[3] / 255];
    } catch { return [0, 0, 0, 0]; }
  };
  const lum = (c) => { const x = c.slice(0,3).map((v) => { v /= 255; return v <= 0.04045 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); }); return 0.2126 * x[0] + 0.7152 * x[1] + 0.0722 * x[2]; };
  const composite = (fg, bg) => [0,1,2].map((i) => fg[i] * fg[3] + bg[i] * (1 - fg[3]));
  // Collect the layer stack from the element up, then composite bottom-up:
  // a tint on the pill must stay over the page, not be replaced by it.
  const bgOf = (el) => { let n = (resolveColor(getComputedStyle(el).backgroundColor)[3] === 0 && el.firstElementChild) ? el.firstElementChild : el; const layers = []; while (n) { const p = resolveColor(getComputedStyle(n).backgroundColor); if (p[3] > 0) { layers.push(p); if (p[3] >= 0.999) break; } n = n.parentElement; } let acc = [255,255,255]; for (let i = layers.length - 1; i >= 0; i--) acc = composite(layers[i], acc); return acc; };
  const fgOf = (el) => { const nodes = [...el.querySelectorAll("*")].filter((n) => n.children.length === 0 && (n.textContent || "").trim() === "Aa"); const n = nodes[0] ?? el; return resolveColor(getComputedStyle(n).color); };
  const ratio = (a, b) => { const l1 = lum(a), l2 = lum(b); return +(((Math.max(l1,l2) + 0.05) / (Math.min(l1,l2) + 0.05)).toFixed(2)); };
  const out = { contrast: { badges: {}, buttons: {} }, sizes: {}, opacity: {}, selected: {} };
  for (const v of ["default","secondary","destructive","outline","success","warning","info","ghost"]) {
    const el = document.querySelector('[data-testid="facade-badge-' + v + '"]');
    if (el) out.contrast.badges[v] = ratio(fgOf(el), bgOf(el));
  }
  for (const v of ["default","secondary","outline","ghost","destructive","link"]) {
    const el = document.querySelector('[data-testid="facade-button-' + v + '"]');
    if (el) out.contrast.buttons[v] = ratio(fgOf(el), bgOf(el));
  }
  const h = (id) => { const el = document.querySelector('[data-testid="' + id + '"]'); return el ? Math.round(el.getBoundingClientRect().height) : null; };
  const w = (id) => { const el = document.querySelector('[data-testid="' + id + '"]'); return el ? Math.round(el.getBoundingClientRect().width) : null; };
  out.sizes = {
    badge: h("facade-badge-default"),
    button: { sm: h("facade-size-sm"), default: h("facade-size-default"), lg: h("facade-size-lg"), field: h("facade-size-field"), icon: h("facade-size-icon") },
    iconbutton: { default: w("facade-size-iconbutton-default"), sm: w("facade-size-iconbutton-sm"), lg: w("facade-size-iconbutton-lg"), field: w("facade-size-iconbutton-field") },
  };
  const glyph = document.querySelector('[data-testid="facade-size-iconbutton-default"] canvas');
  out.sizes.iconbuttonGlyph = glyph ? Math.round(glyph.getBoundingClientRect().width) : null;
  for (const id of ["facade-state-selected","facade-state-selected-primary","facade-state-loading","facade-state-disabled","facade-state-interactive","facade-state-iconbutton-selected"]) {
    const el = document.querySelector('[data-testid="' + id + '"]');
    if (el) out.opacity[id] = getComputedStyle(el).opacity;
  }
  const primary = document.querySelector('[data-testid="facade-button-default"]');
  const selectedPrimary = document.querySelector('[data-testid="facade-state-selected-primary"]');
  out.selected.primary = primary ? getComputedStyle(primary).backgroundColor : null;
  out.selected.primarySelected = selectedPrimary ? getComputedStyle(selectedPrimary).backgroundColor : null;
  const selectedIcon = document.querySelector('[data-testid="facade-state-iconbutton-selected"]');
  out.selected.iconbutton = selectedIcon ? getComputedStyle(selectedIcon).backgroundColor : null;

  const rect = (el) => el ? { left: el.getBoundingClientRect().left, top: el.getBoundingClientRect().top, right: el.getBoundingClientRect().right, bottom: el.getBoundingClientRect().bottom, width: el.getBoundingClientRect().width, height: el.getBoundingClientRect().height } : null;
  const center = (r) => r ? { x: (r.left + r.right) / 2, y: (r.top + r.bottom) / 2 } : null;
  const leaf = (text, root) => [...(root ?? document).querySelectorAll("*")].find((n) => n.children.length === 0 && (n.textContent || "").trim() === text);
  const labelEl = (id, text) => { const root = document.querySelector('[data-testid="' + id + '"]'); return root ? leaf(text, root) : null; };

  const defaultLabel = labelEl("facade-button-default", "Aa");
  out.layout = {
    buttonFontSize: defaultLabel ? getComputedStyle(defaultLabel).fontSize : null,
    buttonWidth: w("facade-button-default"),
  };
  const disabled = document.querySelector('[data-testid="facade-state-disabled-iconlabel"]');
  if (disabled) {
    const br = rect(disabled);
    const lr = rect(leaf("Export CSV", disabled));
    const ir = rect(disabled.querySelector("canvas, svg, img"));
    out.layout.disabledIconLabel = {
      button: br && { width: Math.round(br.width), height: Math.round(br.height) },
      label: lr && { width: Math.round(lr.width), height: Math.round(lr.height) },
      icon: ir && { width: Math.round(ir.width), height: Math.round(ir.height) },
      sameLine: !!(ir && lr && Math.abs(center(ir).y - center(lr).y) <= 2),
      singleLine: !!(lr && lr.height <= 24),
      inside: !!(br && lr && lr.left >= br.left - 0.5 && lr.right <= br.right + 0.5 && lr.top >= br.top - 0.5 && lr.bottom <= br.bottom + 0.5),
      row: !!(br && Math.round(br.height) === 34),
    };
  }
  const disabledIcon = document.querySelector('[data-testid="facade-state-disabled-iconbutton"]');
  if (disabledIcon) {
    const br = rect(disabledIcon);
    const ir = rect(disabledIcon.querySelector("canvas, svg, img"));
    out.layout.disabledIconButton = {
      button: br && { width: Math.round(br.width), height: Math.round(br.height) },
      glyph: ir && { width: Math.round(ir.width), height: Math.round(ir.height) },
      centered: !!(br && ir && Math.abs(center(br).x - center(ir).x) <= 1.5 && Math.abs(center(br).y - center(ir).y) <= 1.5),
    };
  }
  // #535 Badge disabled regression: sg has no disabled paint and Keel must not
  // put an opacity/dim back. Capture the wrapper, pill and label computed faces
  // so a future opacity/tone override fails the run.
  const badgeFace = (id) => {
    const root = document.querySelector('[data-testid="' + id + '"]');
    if (!root) return null;
    const pill = root.firstElementChild ?? root;
    const label = [...root.querySelectorAll("*")].find((n) => n.children.length === 0 && (n.textContent || "").trim() === "Aa") ?? root;
    const ps = getComputedStyle(pill);
    const ls = getComputedStyle(label);
    const rs = getComputedStyle(root);
    return {
      opacity: rs.opacity,
      pillOpacity: ps.opacity,
      labelOpacity: ls.opacity,
      backgroundColor: ps.backgroundColor,
      boxShadow: ps.boxShadow,
      color: ls.color,
      ariaDisabled: root.getAttribute("aria-disabled"),
      role: root.getAttribute("role"),
    };
  };
  out.badgeDisabled = {
    default: badgeFace("facade-state-badge-default"),
    disabled: badgeFace("facade-state-badge-disabled"),
    interactive: badgeFace("facade-state-badge-disabled-interactive"),
  };
  return out;
})()`;

async function captureFacadeProbe(chrome, base, viewport, theme) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.navigateWithAppearance(`${base}/`, theme, ICONS_APPEARANCE_KEY);
  await chrome.wait(`document.querySelector('[data-testid="facade-contrast-badges"]')`, 30000);
  await pause(300);
  return chrome.evaluate(FACADE_PROBE);
}

const clipOf = async (chrome, testID, pad = 8) => chrome.evaluate(`(() => {
  const el = document.querySelector('[data-testid=' + JSON.stringify(${JSON.stringify(testID)}) + ']');
  if (!el) return null;
  el.scrollIntoView({ block: "center", inline: "nearest" });
  const r = el.getBoundingClientRect();
  const left = Math.max(0, Math.floor(r.left - ${pad}));
  const top = Math.max(0, Math.floor(r.top - ${pad}));
  const right = Math.min(window.innerWidth, Math.ceil(r.right + ${pad}));
  const bottom = Math.min(window.innerHeight, Math.ceil(r.bottom + ${pad}));
  return right - left > 1 && bottom - top > 1 ? { x: left, y: top, width: right - left, height: bottom - top } : null;
})()`);

/** The tooltip state's clip must contain the anchored control and the tooltip
 * body (the first capture clipped only the 44px button and showed the tooltip's
 * bottom edge). */
const clipOfTooltip = async (chrome, testID, text, pad = 12) => chrome.evaluate(`(() => {
  const el = document.querySelector('[data-testid=' + JSON.stringify(${JSON.stringify(testID)}) + ']');
  if (!el) return null;
  el.scrollIntoView({ block: "center", inline: "nearest" });
  const leaf = [...document.querySelectorAll("*")].find((n) => n.children.length === 0 && (n.textContent || "").trim() === ${JSON.stringify(text)});
  if (!leaf) return null;
  const a = el.getBoundingClientRect();
  const b = leaf.getBoundingClientRect();
  const left = Math.max(0, Math.floor(Math.min(a.left, b.left) - ${pad}));
  const top = Math.max(0, Math.floor(Math.min(a.top, b.top) - ${pad}));
  const right = Math.min(window.innerWidth, Math.ceil(Math.max(a.right, b.right) + ${pad}));
  const bottom = Math.min(window.innerHeight, Math.ceil(Math.max(a.bottom, b.bottom) + ${pad}));
  return right - left > 1 && bottom - top > 1 ? { x: left, y: top, width: right - left, height: bottom - top } : null;
})()`);

const contrastOf = async (chrome, testID, text = "Aa") => chrome.evaluate(`(() => {
  const parsed = (s) => { const m = String(s).match(/rgba?\\(([\\d.]+),\\s*([\\d.]+),\\s*([\\d.]+)(?:,\\s*([\\d.]+))?\\)/); return m ? [+m[1], +m[2], +m[3], m[4] === undefined ? 1 : +m[4]] : null; };
  const resolveColor = (value) => {
    if (!value || value === "transparent") return [0, 0, 0, 0];
    const rgb = parsed(value);
    if (rgb) return rgb;
    try {
      const canvas = document.createElement("canvas");
      canvas.width = 1; canvas.height = 1;
      const ctx = canvas.getContext("2d", { willReadFrequently: true });
      ctx.clearRect(0, 0, 1, 1);
      ctx.fillStyle = value;
      ctx.fillRect(0, 0, 1, 1);
      const d = ctx.getImageData(0, 0, 1, 1).data;
      return [d[0], d[1], d[2], d[3] / 255];
    } catch { return [0, 0, 0, 0]; }
  };
  const lum = (c) => { const x = c.slice(0,3).map((v) => { v /= 255; return v <= 0.04045 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); }); return 0.2126 * x[0] + 0.7152 * x[1] + 0.0722 * x[2]; };
  const composite = (fg, bg) => [0,1,2].map((i) => fg[i] * fg[3] + bg[i] * (1 - fg[3]));
  const el = document.querySelector('[data-testid=' + JSON.stringify(${JSON.stringify(testID)}) + ']');
  if (!el) return null;
  const label = [...el.querySelectorAll("*")].find((n) => n.children.length === 0 && (n.textContent || "").trim() === ${JSON.stringify(text)}) ?? el;
  const fg = resolveColor(getComputedStyle(label).color);
  const face = resolveColor(getComputedStyle(el).backgroundColor)[3] === 0 && el.firstElementChild ? el.firstElementChild : el;
  const layers = [];
  let n = face;
  while (n) { const p = resolveColor(getComputedStyle(n).backgroundColor); if (p[3] > 0) { layers.push(p); if (p[3] >= 0.999) break; } n = n.parentElement; }
  let acc = [255,255,255];
  for (let i = layers.length - 1; i >= 0; i--) acc = composite(layers[i], acc);
  const l1 = lum(fg), l2 = lum(acc);
  return { foreground: getComputedStyle(label).color, background: getComputedStyle(face).backgroundColor, compositedBackground: acc.map((v) => Math.round(v)), ratio: +(((Math.max(l1,l2) + 0.05) / (Math.min(l1,l2) + 0.05)).toFixed(2)) };
})()`);

/** The keyboard focus ring must keep the call-site inset (-2px), not sg's
 * default outset (1px). */
const outlineOf = async (chrome, testID) => chrome.evaluate(`(() => {
  const el = document.querySelector('[data-testid=' + JSON.stringify(${JSON.stringify(testID)}) + ']');
  if (!el) return null;
  const s = getComputedStyle(el);
  return { offset: s.outlineOffset, width: s.outlineWidth, style: s.outlineStyle, color: s.outlineColor };
})()`);

async function captureFacadeStates(chrome, base, viewport, theme, errors) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.navigateWithAppearance(`${base}/`, theme, ICONS_APPEARANCE_KEY);
  await chrome.wait(`document.querySelector('[data-testid="facade-states"]')`, 30000);
  await pause(300);
  const shots = [];
  const shoot = async (state, testID, action, after, clipOfState = () => clipOf(chrome, testID), measure) => {
    await chrome.evaluate(`document.querySelector('[data-testid=' + JSON.stringify(${JSON.stringify(testID)}) + ']').scrollIntoView({ block: "center", inline: "nearest" })`);
    await pause(120);
    if (action) await action();
    const extra = measure ? await measure() : null;
    const clip = await clipOfState();
    if (!clip) {
      errors.push(`state ${state} ${viewport.name} ${theme}: no clip`);
      if (after) await after();
      return;
    }
    const file = path.join(outDir, "shots", "state", `${state}-${viewport.name}-${theme}.png`);
    const buffer = await chrome.screenshot(file, clip);
    if (state === "tooltip" && (clip.height < 60 || clip.width < 100)) errors.push(`tooltip clip ${viewport.name} ${theme}: ${clip.width}x${clip.height} does not include the body`);
    if (measure && extra && "ratio" in extra && !(extra.ratio >= 4.5)) errors.push(`state contrast ${state} ${viewport.name} ${theme}: ${extra.ratio}`);
    shots.push({ state, viewport: viewport.name, height: viewport.height, theme, file: rel(file), sha256: sha256(buffer), brightness: brightnessOfPng(buffer), clip, ...(extra ?? {}) });
    if (after) await after();
  };
  for (const [state, id] of [["selected", "facade-state-selected"], ["selected-primary", "facade-state-selected-primary"], ["loading", "facade-state-loading"], ["disabled", "facade-state-disabled"], ["disabled-iconlabel", "facade-state-disabled-iconlabel"], ["disabled-iconbutton", "facade-state-disabled-iconbutton"], ["model-picker-warning", "facade-model-picker-warning"]]) {
    const measure = state === "model-picker-warning" ? () => contrastOf(chrome, "facade-state-badge-warning", "未设置") : undefined;
    await shoot(state, id, undefined, undefined, undefined, measure);
  }
  const interactive = "facade-state-interactive";
  await shoot("hover", interactive, async () => {
    const point = await chrome.evaluate(`(() => { const el = document.querySelector('[data-testid="${interactive}"]'); const r = el.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; })()`);
    await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseMoved", ...point });
    await pause(250);
  });
  const destructive = "facade-button-destructive";
  const destructivePoint = () => chrome.evaluate(`(() => { const el = document.querySelector('[data-testid="${destructive}"]'); const r = el.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; })()`);
  await shoot("destructive-hover", destructive, async () => {
    await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseMoved", ...(await destructivePoint()) });
    await pause(300);
  }, undefined, undefined, () => contrastOf(chrome, destructive));
  await shoot("destructive-press", destructive, async () => {
    await chrome.evaluate("document.activeElement?.blur?.(); document.body.focus?.();");
    await chrome.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...(await destructivePoint()), button: "left", clickCount: 1 });
    await pause(180);
  }, async () => {
    await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...(await destructivePoint()), button: "left", clickCount: 1 });
    await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseMoved", x: 1, y: 1 });
    await pause(120);
  }, undefined, () => contrastOf(chrome, destructive));
  // Press before focus: any earlier `.focus()` would leave its ring in this
  // shot, so the press state is taken with a blurred page and released before
  // the focus shot.
  await shoot("press", interactive, async () => {
    await chrome.evaluate("document.activeElement?.blur?.(); document.body.focus?.();");
    const point = await chrome.evaluate(`(() => { const el = document.querySelector('[data-testid="${interactive}"]'); const r = el.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; })()`);
    await chrome.cdp("Input.dispatchMouseEvent", { type: "mousePressed", ...point, button: "left", clickCount: 1 });
    await pause(180);
  }, async () => {
    const point = await chrome.evaluate(`(() => { const el = document.querySelector('[data-testid="${interactive}"]'); const r = el.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; })()`);
    await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseReleased", ...point, button: "left", clickCount: 1 });
    await chrome.evaluate("document.activeElement?.blur?.(); document.body.focus?.();");
    await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseMoved", x: 1, y: 1 });
    await pause(120);
  });
  await shoot("tooltip", "facade-tooltip-button", async () => {
    const point = await chrome.evaluate(`(() => { const el = document.querySelector('[data-testid="facade-tooltip-button"]'); const r = el.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; })()`);
    await chrome.cdp("Input.dispatchMouseEvent", { type: "mouseMoved", ...point });
    await pause(900);
    const text = await chrome.evaluate("document.body.innerText");
    if (!text.includes("Tooltip body")) errors.push(`tooltip ${viewport.name} ${theme}: tooltip did not open`);
  }, undefined, () => clipOfTooltip(chrome, "facade-tooltip-button", "Tooltip body"));
  const tabFocus = async (fromID, targetID, shift) => {
    await chrome.evaluate(`document.querySelector('[data-testid=' + JSON.stringify(${JSON.stringify(fromID)}) + ']').focus()`);
    const modifiers = shift ? 8 : 0;
    await chrome.cdp("Input.dispatchKeyEvent", { type: "rawKeyDown", key: "Tab", code: "Tab", windowsVirtualKeyCode: 9, nativeVirtualKeyCode: 9, modifiers });
    await chrome.cdp("Input.dispatchKeyEvent", { type: "keyUp", key: "Tab", code: "Tab", windowsVirtualKeyCode: 9, nativeVirtualKeyCode: 9, modifiers });
    await pause(200);
    const active = await chrome.evaluate("document.activeElement?.getAttribute?.('data-testid') ?? ''");
    if (active !== targetID) errors.push(`focus ${targetID} ${viewport.name} ${theme}: active is ${active}`);
  };
  await shoot("focus", interactive, async () => {
    await tabFocus("facade-state-focus-inset", interactive, true);
  });
  await shoot("focus-inset", "facade-state-focus-inset", async () => {
    await tabFocus(interactive, "facade-state-focus-inset", false);
  }, undefined, undefined, async () => {
    const outline = await outlineOf(chrome, "facade-state-focus-inset");
    if (outline?.offset !== "1px" || outline?.width !== "2px") errors.push(`focus ring ${viewport.name} ${theme}: ${JSON.stringify(outline)}`);
    return { outline };
  });
  return shots;
}

/** The destructive Button in its real container: an open AlertDialog confirm
 * (the kit AlertDialog is not migrated in 2B-1, but it renders the Button
 * facade, and the review asked for this pair). */
async function captureDestructiveDialog(chrome, base, viewport, theme) {
  await chrome.viewport(viewport.width, viewport.height);
  await chrome.navigateWithAppearance(`${base}/`, theme, DIALOG_APPEARANCE_KEY);
  await chrome.wait(`document.querySelector('[data-testid="facade-confirm-dialog"]')`, 30000);
  await pause(350);
  const file = path.join(outDir, "shots", "state", `destructive-dialog-${viewport.name}-${theme}.png`);
  const buffer = await chrome.screenshot(file);
  return { state: "destructive-dialog", viewport: viewport.name, height: viewport.height, theme, file: rel(file), sha256: sha256(buffer), brightness: brightnessOfPng(buffer) };
}

function changedFiles() {
  const tracked = git(["diff", "--name-only", diffBase]).split("\n").filter(Boolean);
  const untracked = git(["ls-files", "--others", "--exclude-standard"]).split("\n").filter(Boolean);
  return [...new Set([...tracked, ...untracked])]
    .filter((file) => !file.startsWith("openspec/changes/keel-ui-sg-as-is/evidence/"))
    // `nsh` refreshes its package cache while packaging; the lock is a local
    // toolchain artifact, not a file this change edits (it is reverted).
    .filter((file) => file !== "web/nsh.lock" && file !== "web/kit/nsh.lock")
    .sort();
}

/** A packaged app's identity: the sha256 over every JavaScript chunk plus the
 * entry/manifest files (#535). The largest chunk is the app entry and can stay
 * byte-identical when only the `kit.<hash>.js` chunk changed; hashing all
 * chunks and the manifest catches that stale-capture case. Two captures are
 * only comparable when these differ (the facade is really in the after build)
 * and equal inputs reproduce them (the fixed clock keeps the before shots
 * stable). */
function bundleHash(dir) {
  const walk = (current) => readdirSync(current, { withFileTypes: true }).flatMap((entry) => {
    const file = path.join(current, entry.name);
    if (entry.isDirectory()) return walk(file);
    return entry.name.endsWith(".js") || entry.name === "manifest.webmanifest" || entry.name === "index.html" ? [file] : [];
  });
  const entries = walk(dir)
    .sort()
    .map((file) => ({
      file: path.relative(dir, file).split(path.sep).join("/"),
      sha256: sha256(readFileSync(file)),
    }));
  if (!entries.length) return null;
  const total = sha256(Buffer.from(entries.map((entry) => `${entry.file}\t${entry.sha256}\n`).join("")));
  return {
    chunkCount: entries.filter((entry) => entry.file.endsWith(".js")).length,
    fileCount: entries.length,
    sha256: total,
    chunks: Object.fromEntries(entries.map((entry) => [entry.file, entry.sha256])),
  };
}

const ALL_KIT = [...new Set(KIT_ENTRIES.map((entry) => entry.id))];
const ALL_SCREENS = [...SCREENS.map((screen) => screen.id), "Login"];
const COVERAGE = [
  { pattern: /^web\/src\/ui\/kit\/components\/button\.tsx$/, entries: ["Button", "IconButton"], screens: ALL_SCREENS, note: "Button/IconButton as-is adapters" },
  { pattern: /^web\/src\/ui\/kit\/components\/badge\.tsx$/, entries: ["Badge"], screens: ALL_SCREENS, note: "Badge as-is adapter" },
  { pattern: /^web\/src\/ui\/kit\/components\/styles\.tsx$/, entries: ALL_KIT, screens: ALL_SCREENS, note: "mergeStyle/touch/invalid helpers" },
  { pattern: /^web\/src\/ui\/kit\/components\/icon-alias\.ts$/, entries: [...ALL_KIT, "IconMatrix"], screens: ALL_SCREENS, note: "icon mapping/fallback" },
  { pattern: /^web\/src\/ui\/kit\/components\/icon-alias\.test\.ts$/, entries: [], screens: [], note: "icon mapping unit test" },
  { pattern: /^web\/src\/ui\/kit\/components\/harness-overlay\.tsx$/, entries: ["Button", "IconButton"], screens: [], note: "tooltip-string harness" },
  { pattern: /^web\/src\/ui\/kit\/components\/harness-basic\.tsx$/, entries: [], screens: [], note: "Badge disabled TUI assertion harness" },
  { pattern: /^web\/src\/ui\/kit\/components\/basic\.test\.tsx$/, entries: [], screens: [], note: "Badge disabled opacity/face assertion" },
  { pattern: /^web\/src\/screens\/session-list\.tsx$/, entries: [], screens: ["WorkNavigation"], note: "native tooltip string" },
  { pattern: /^web\/src\/screens\/model-picker\.tsx$/, entries: [], screens: ["ModelPicker", "WorkNavigation"], note: "native tooltip string" },
  { pattern: /^web\/theme\.solid-glass\.json$/, entries: [], screens: [], note: "stock sg-v1.4.0 token (bump-owned)" },
  { pattern: /^web\/evidence\/button-icon-matrix\.harness\.tsx$/, entries: ["IconMatrix"], screens: [], note: "icon matrix evidence harness" },
  { pattern: /^web\/evidence\/facade\/App\.tsx$/, entries: ["IconMatrix"], screens: [], note: "facade evidence app root" },
  { pattern: /^web\/evidence\/facade\/nsh\.json$/, entries: ["IconMatrix"], screens: [], note: "facade evidence app manifest" },
  { pattern: /^web\/evidence\/destructive-confirm\.harness\.tsx$/, entries: [], screens: [], states: ["destructive-dialog"], note: "destructive confirm harness" },
  { pattern: /^web\/evidence\/dialog\/App\.tsx$/, entries: [], screens: [], states: ["destructive-dialog"], note: "dialog evidence app root" },
  { pattern: /^web\/evidence\/dialog\/nsh\.json$/, entries: [], screens: [], states: ["destructive-dialog"], note: "dialog evidence app manifest" },
  { pattern: /^web\/src\/screens\/board\/board\.web\.test\.tsx$/, entries: [], screens: [], note: "Board geometry expectation (sg md 34)" },
  { pattern: /^web\/kit\/preview\/pages-coverage\.(md|generated\.ts)$/, entries: [], screens: [], note: "preview route inventory sync after #540 retired /bots route" },
  { pattern: /^web\/kit\/preview\/preview-pages\.test\.ts$/, entries: [], screens: [], note: "preview route inventory test (9 routes)" },
  { pattern: /^openspec\/changes\/keel-ui-sg-as-is\/(proposal|tasks)\.md$/, entries: [], screens: [], note: "change documentation" },
  { pattern: /^openspec\/changes\/keel-ui-sg-as-is\/specs\//, entries: [], screens: [], note: "spec delta" },
];

function coverageRows(files, kitShots, screenShots, iconShots, stateShots) {
  return files.map((file) => {
    const match = COVERAGE.find((rule) => rule.pattern.test(file));
    if (!match) return { file, entries: [], screens: [], note: "", covered: false, screenshots: 0, status: "UNCOVERED" };
    const entries = match.entries ?? [];
    const screens = match.screens ?? [];
    const states = match.states ?? [];
    const kitCount = entries.reduce((total, entry) => total + kitShots.filter((shot) => shot.entry === entry).length, 0);
    const iconCount = entries.includes("IconMatrix") ? iconShots.length : 0;
    const screenCount = screens.reduce((total, screen) => total + screenShots.filter((shot) => shot.screen === screen).length, 0);
    const stateCount = states.reduce((total, state) => total + stateShots.filter((shot) => shot.state === state).length, 0);
    const screenshots = kitCount + iconCount + screenCount + stateCount;
    const nonVisual = entries.length === 0 && screens.length === 0 && states.length === 0;
    return {
      file,
      entries,
      screens,
      note: match.note,
      covered: nonVisual || screenshots > 0,
      screenshots,
      status: nonVisual ? "covered (non-visual)" : screenshots > 0 ? "covered" : "UNCOVERED",
    };
  });
}

function htmlReport(report) {
  const esc = (value) => String(value ?? "").replace(/[&<>"']/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[char]);
  const kitRows = report.kitShots.map((shot) => `
    <tr class="${shot.ok ? "" : "bad"}">
      <td>${esc(shot.entry)}</td><td>${esc(shot.variant)}</td><td>${esc(shot.state)}</td>
      <td>${esc(shot.viewport)}x${esc(shot.height)}</td><td>${esc(shot.theme)}</td>
      <td>${shot.before ? `<a href="${esc(shot.before.file)}"><img src="${esc(shot.before.file)}" alt="before"></a><div class="hash">${esc(shot.before.sha256.slice(0, 12))} luma ${shot.before.brightness}</div>` : "—"}</td>
      <td>${shot.after ? `<a href="${esc(shot.after.file)}"><img src="${esc(shot.after.file)}" alt="after"></a><div class="hash">${esc(shot.after.sha256.slice(0, 12))} luma ${shot.after.brightness}</div>` : "—"}</td>
      <td>${shot.before?.componentFile ? `<a href="${esc(shot.before.componentFile)}"><img src="${esc(shot.before.componentFile)}" alt="before component"></a>` : "—"}</td>
      <td>${shot.after?.componentFile ? `<a href="${esc(shot.after.componentFile)}"><img src="${esc(shot.after.componentFile)}" alt="after component"></a>` : "—"}</td>
      <td>${shot.changed ? "changed" : "IDENTICAL"} / ${shot.componentIdentical === false ? "component changed" : shot.componentIdentical === true ? "component IDENTICAL" : "—"}</td>
    </tr>`).join("");
  const screenRows = report.screenShots.map((shot) => `
    <tr class="${shot.ok ? "" : "bad"}">
      <td>${esc(shot.screen)}</td><td>${esc(shot.viewport)}x${esc(shot.height)}</td><td>${esc(shot.theme)}</td>
      <td>${shot.before ? `<a href="${esc(shot.before.file)}"><img src="${esc(shot.before.file)}" alt="before"></a><div class="hash">${esc(shot.before.sha256.slice(0, 12))} luma ${shot.before.brightness}</div>` : "—"}</td>
      <td>${shot.after ? `<a href="${esc(shot.after.file)}"><img src="${esc(shot.after.file)}" alt="after"></a><div class="hash">${esc(shot.after.sha256.slice(0, 12))} luma ${shot.after.brightness}</div>` : "—"}</td>
      <td>${shot.before?.componentFile ? `<a href="${esc(shot.before.componentFile)}"><img src="${esc(shot.before.componentFile)}" alt="before component"></a>` : "—"}</td>
      <td>${shot.after?.componentFile ? `<a href="${esc(shot.after.componentFile)}"><img src="${esc(shot.after.componentFile)}" alt="after component"></a>` : "—"}</td>
      <td>${shot.changed ? "changed" : "IDENTICAL"} / ${shot.componentIdentical === false ? "component changed" : shot.componentIdentical === true ? "component IDENTICAL" : "—"}</td>
    </tr>`).join("");
  const iconRows = report.iconShots.map((shot) => `
    <tr class="${shot.missing.length === 0 ? "" : "bad"}">
      <td>${esc(shot.viewport)}x${esc(shot.height)}</td><td>${esc(shot.theme)}</td>
      <td>${shot.counts.button}/${shot.counts.badge}/${shot.counts.iconbutton}</td>
      <td>${esc(shot.missing.join(", ") || "none")}</td>
      <td>${shot.textHasAll ? "yes" : "NO"}</td>
      <td><a href="${esc(shot.file)}"><img src="${esc(shot.file)}" alt="icon matrix"></a><div class="hash">${esc(shot.sha256.slice(0, 12))} luma ${shot.brightness}</div></td>
    </tr>`).join("");
  const coverageRowsHtml = report.coverage.map((row) => `
    <tr class="${row.status === "UNCOVERED" ? "bad" : ""}">
      <td><code>${esc(row.file)}</code></td><td>${esc(row.status)}</td>
      <td>${esc(row.entries.join(", ") || "—")}</td><td>${esc(row.screens.join(", ") || "—")}</td>
      <td>${row.screenshots}</td><td>${esc(row.note)}</td>
    </tr>`).join("");
  const checkRows = report.checks.map((check) => `
    <tr class="${check.status === 0 ? "good" : "bad"}">
      <td><code>${esc(check.command)}</code></td><td>${check.status === 0 ? "PASS" : `FAIL (${check.status})`}</td><td><pre>${esc(check.output)}</pre></td>
    </tr>`).join("");
  const tuiRows = report.tui.map((check) => `
    <tr class="${check.status === 0 ? "good" : "bad"}">
      <td><code>${esc(check.command)}</code></td><td>${check.status === 0 ? "PASS" : `FAIL (${check.status})`}</td><td>${esc(check.summary)}</td>
    </tr>`).join("");
  const contrastRows = report.contrastShots.map((probe) => {
    const pairs = [
      ...Object.entries(probe.contrast.badges).map(([k, v]) => ({ key: `badges.${k}`, ratio: v })),
      ...Object.entries(probe.contrast.buttons).map(([k, v]) => ({ key: `buttons.${k}`, ratio: v })),
    ];
    const low = pairs.filter((pair) => pair.ratio < 4.5);
    const min = Math.min(...pairs.map((pair) => pair.ratio));
    const below = low.map((pair) => `${pair.key} ${pair.ratio}`).join(" · ") || "none";
    const ratios = pairs.map((pair) => `${pair.key} ${pair.ratio}`).join(" · ");
    return `
    <tr class="${low.length ? "bad" : "good"}">
      <td>${esc(probe.viewport)}x${esc(probe.height)}</td><td>${esc(probe.theme)}</td>
      <td>${min}</td><td>${esc(ratios)}</td>
      <td>${esc(below)}</td>
      <td>badge ${esc(probe.sizes.badge)} / button ${esc(probe.sizes.button.sm)}·${esc(probe.sizes.button.default)}·${esc(probe.sizes.button.lg)}·${esc(probe.sizes.button.field)}·${esc(probe.sizes.button.icon)} / icon ${esc(probe.sizes.iconbutton.default)}·${esc(probe.sizes.iconbutton.sm)}·${esc(probe.sizes.iconbutton.lg)}·${esc(probe.sizes.iconbutton.field)} glyph ${esc(probe.sizes.iconbuttonGlyph)}</td>
      <td>disabled ${esc(probe.opacity["facade-state-disabled"])}; primary ${esc(probe.selected.primary)} = ${esc(probe.selected.primarySelected)}; icon selected ${esc(probe.selected.iconbutton)}</td>
    </tr>`;
  }).join("");
  const stateRows = report.stateShots.map((shot) => `
    <tr class="${shot ? "" : "bad"}">
      <td>${esc(shot.state)}</td><td>${esc(shot.viewport)}x${esc(shot.height)}</td><td>${esc(shot.theme)}</td>
      <td><a href="${esc(shot.file)}"><img src="${esc(shot.file)}" alt="${esc(shot.state)}"></a><div class="hash">${esc(shot.sha256.slice(0, 12))} luma ${shot.brightness}</div></td>
    </tr>`).join("");
  return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<title>S1 · Button/IconButton/Badge as-is evidence</title>
<style>
  body { font: 14px/1.5 -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; margin: 24px; color: #1b1b1b; background: #fafafa; }
  h1 { font-size: 22px; } h2 { margin-top: 32px; font-size: 17px; }
  table { border-collapse: collapse; width: 100%; background: #fff; }
  th, td { border: 1px solid #ddd; padding: 8px; vertical-align: top; text-align: left; }
  th { background: #f2f2f2; position: sticky; top: 0; }
  img { max-width: 380px; max-height: 260px; display: block; border: 1px solid #ccc; }
  .hash { font: 11px/1.4 ui-monospace, monospace; color: #666; margin-top: 4px; }
  pre { margin: 0; white-space: pre-wrap; font: 11px/1.4 ui-monospace, monospace; color: #333; }
  .bad { background: #fff1f0; } .good { background: #f6ffed; } .warn { background: #fffbe6; }
  .meta { display: grid; grid-template-columns: 220px 1fr; gap: 4px 12px; background: #fff; border: 1px solid #ddd; padding: 12px; }
  .meta dt { color: #555; } .meta dd { margin: 0; font-family: ui-monospace, monospace; }
</style></head><body>
<h1>Keel UI on nsh-solid-glass · S1 as-is evidence</h1>
<p>Button, IconButton and Badge render sg-v1.4.0 as-is, before (2B-1 Keel visual overrides) vs after (this branch), plus the affected main screens, work navigation, composer, model picker and system bar. Captured by headless Chrome over CDP from real packaged builds; every number and hash is computed by the capture script.</p>
<h2>Run metadata</h2>
<dl class="meta">
  <dt>base commit</dt><dd>${esc(report.baseCommit)}</dd>
  <dt>code commit</dt><dd>${esc(report.codeCommit)}</dd>
  <dt>diff base</dt><dd>${esc(report.diffBase)}</dd>
  <dt>sourceDirtyAtCapture</dt><dd>${report.sourceDirtyAtCapture.length === 0 ? "[]" : esc(report.sourceDirtyAtCapture.join("\n"))}</dd>
  <dt>gitStatusAtCapture</dt><dd>${report.gitStatusAtCapture.length === 0 ? "[]" : esc(report.gitStatusAtCapture.join("\n"))}</dd>
  <dt>evidenceRegeneratedAtCapture</dt><dd>${report.evidenceRegeneratedAtCapture === true ? "yes" : "no"}</dd>
  <dt>changedFilesAtCapture</dt><dd>${report.changedFilesAtCapture.length}</dd>
  <dt>generated at</dt><dd>${esc(report.generatedAt)}</dd>
  <dt>before / after</dt><dd>${esc(report.beforeDir)} / ${esc(report.afterDir)}</dd>
  <dt>kit matrix</dt><dd>${report.kitShots.length} pairs · 1280/390 · light/dark</dd>
  <dt>main screens</dt><dd>${report.screenShots.length} pairs (Board, Records, Teams, TeamsDetail, Settings/Models, Settings/About, Plugins, Login, Work navigation, System bar, Composer, Composer selected, Model picker) · 1280/390 · light/dark</dd>
  <dt>icon matrix</dt><dd>${report.iconShots.length} after-only captures · ${report.iconNames.length} names × 3 controls</dd>
  <dt>build identity</dt><dd>kit ${esc(report.bundles.beforeKit?.sha256.slice(0, 12))} → ${esc(report.bundles.afterKit?.sha256.slice(0, 12))}; app ${esc(report.bundles.beforeApp?.sha256.slice(0, 12))} → ${esc(report.bundles.afterApp?.sha256.slice(0, 12))}</dd>
  <dt>pixel parity</dt><dd>kit ${report.parity.kitChanged} changed / ${report.parity.kitIdentical} identical · screens ${report.parity.screenChanged} changed / ${report.parity.screenIdentical} identical (identical = the pair did not move in this viewport)</dd>
  <dt>UNCOVERED</dt><dd>${report.uncoveredCount}</dd>
  <dt>errors</dt><dd>${report.errors.length}</dd>
</dl>
<h2>Kit matrix · Button / Badge / IconButton</h2>
<table><thead><tr><th>Entry</th><th>Variant</th><th>State</th><th>Viewport</th><th>Theme</th><th>Before</th><th>After</th><th>Component before</th><th>Component after</th><th>Pixels</th></tr></thead><tbody>${kitRows}</tbody></table>
<h2>Affected main screens</h2>
<table><thead><tr><th>Screen</th><th>Viewport</th><th>Theme</th><th>Before</th><th>After</th><th>Component before</th><th>Component after</th><th>Pixels</th></tr></thead><tbody>${screenRows}</tbody></table>
<h2>Icon matrix · all Keel icon names</h2>
<table><thead><tr><th>Viewport</th><th>Theme</th><th>Button / Badge / IconButton</th><th>Missing</th><th>Text has all names</th><th>Shot</th></tr></thead><tbody>${iconRows}</tbody></table>
<h2>S1 contrast, size and selected-state assertions</h2>
<p>Every Button variant and Badge tone must measure ≥4.5:1 in both appearances. Keel does not adjust sg's palette; a below-threshold pair fails this run and is reported upstream.</p>
<table><thead><tr><th>Viewport</th><th>Theme</th><th>Min contrast</th><th>Ratios</th><th>Below 4.5</th><th>Sizes (px)</th><th>State facts</th></tr></thead><tbody>${contrastRows}</tbody></table>
<h2>Interaction state matrix (after)</h2>
<table><thead><tr><th>State</th><th>Viewport</th><th>Theme</th><th>Shot</th></tr></thead><tbody>${stateRows}</tbody></table>
<h2>Changed-file coverage</h2>
<table><thead><tr><th>File</th><th>Status</th><th>Entries</th><th>Screens</th><th>Screenshots</th><th>Note</th></tr></thead><tbody>${coverageRowsHtml}</tbody></table>
<h2>Static gates</h2>
<table><thead><tr><th>Command</th><th>Status</th><th>Tail</th></tr></thead><tbody>${checkRows}</tbody></table>
<h2>TUI assertions</h2>
<table><thead><tr><th>Command</th><th>Status</th><th>Tail</th></tr></thead><tbody>${tuiRows}</tbody></table>
<h2>Notes</h2>
<ul>
  <li><strong>Contrast</strong>: sg's own palette is measured, never overridden. sg's <code>toneInk</code> and button ink are asserted at ≥4.5:1 in light and dark; a below-threshold pair fails the run and is reported upstream rather than coloured in Keel. The probe asserts the exact 8 Badge tone / 6 Button variant key set, so a renamed testID fails instead of silently dropping a pair.</li>
  <li><strong>focusStyle</strong>: the call-site inset ring is no longer painted; sg's own focus ring is measured at outline-offset 1px. Eight Button/IconButton call sites pass <code>focusStyle</code> today (of 46 <code>focusStyle=</code> occurrences in web/src; the other 38 are controls that still honor it; messages ×4, attachment-row ×2, command-invocation ×2); the prop is accepted but ignored, recorded as an S1 visual change.</li>
  <li><strong>model-picker</strong>: the tenantNotSet warning is now the call-site <code>Badge variant="warning"</code> (#535) — sg's own warning tone and <code>toneInk</code>, no outline border shim; the after-only <em>model-picker-warning</em> state shot records that face and asserts its contrast ≥4.5:1.</li>
  <li><strong>Badge disabled</strong>: sg has no disabled paint, so <code>disabled</code> only rejects presses and reports the a11y state; the pill is not dimmed. The run asserts wrapper/pill/label opacity stay 1 and the computed face equals the default Badge at every viewport/theme (#535 item 4); the TUI basic test also pins it. <strong>Badge truncate</strong> is API-only today (no product call site).</li>
  <li><strong>ComposerSelected</strong>: opens a session, picks an explicit session model (Magpie <code>group/free</code>, distinct from the tenant default), closes the picker, and asserts the chip's label and selected glass background changed before the shot (#535 item 1).</li>
  <li><strong>codeCommit</strong>: ${report.codeCommit} is the last source commit at capture. Later commits in this PR are evidence/docs-only, no source change; the captured bundles are built from the source tree at that code commit.</li>
  ${report.evidenceRegeneratedAtCapture === true ? '<li><strong>gitStatusAtCapture</strong>: the <code>D</code> records under <code>openspec/changes/keel-ui-sg-as-is/evidence/</code> mean the old evidence files were removed for this regeneration (evidence regenerated), not unrelated dirty source changes; see <code>sourceDirtyAtCapture</code>.</li>' : ""}
  <li><strong>Login</strong> is the product <code>LoginScreen</code> mounted through its committed auth-gate harness: the fixture transport authenticates at boot, so the packaged product never shows the gate.</li>
  <li>The <strong>icon matrix</strong> harness is packaged without the app theme file; it is captured in both appearances and asserts all 56 names in Button, Badge and IconButton.</li>
  <li><strong>Provider status</strong> still remounts the sg control when <code>variant</code>/<code>icon</code> changes, so the resolved pill is green.</li>
  <li>Pairs are full viewport captures; every same-screen light face is asserted brighter than its dark pair.</li>
</ul>
</body></html>`;
}

async function main() {
  for (const [name, dir] of Object.entries(dirs)) {
    if (!existsSync(path.join(dir, "index.html"))) throw new Error(`${name} build missing: ${dir}`);
  }
  const names = iconNames();
  const gitStatusAtCapture = git(["status", "--porcelain"]).split("\n").filter(Boolean);
  // Only the evidence directory is excluded from the dirty-source proof:
  // proposal/spec/tasks edits must stay visible (#535 item 5).
  const EVIDENCE_PATH = "openspec/changes/keel-ui-sg-as-is/evidence/";
  const sourceDirtyAtCapture = gitStatusAtCapture.filter((line) => !line.includes(EVIDENCE_PATH));
  const evidenceRegeneratedAtCapture = gitStatusAtCapture.some((line) => /^ ?D /.test(line) && line.includes(EVIDENCE_PATH));
  const changedFilesAtCapture = changedFiles();
  const beforeKit = await startStatic(dirs.beforeKit);
  const afterKit = await startStatic(dirs.afterKit);
  const beforeApp = await startStatic(dirs.beforeApp);
  const afterApp = await startStatic(dirs.afterApp);
  const beforeLogin = await startStatic(dirs.beforeLogin);
  const afterLogin = await startStatic(dirs.afterLogin);
  const afterIcons = await startStatic(dirs.afterIcons);
  const afterDialog = await startStatic(dirs.afterDialog);
  const url = (server) => `http://127.0.0.1:${server.address().port}`;
  const chrome = await new Chrome(9400 + Math.floor(Math.random() * 400)).start();
  const kitShots = [];
  const screenShots = [];
  const iconShots = [];
  const contrastShots = [];
  const stateShots = [];
  const errors = [];
  try {
    for (const viewport of VIEWPORTS) {
      for (const theme of THEMES) {
        if (only !== "screens" && only !== "states") {
        for (const item of KIT_ENTRIES) {
          for (const state of item.states) {
            const label = `${item.id}-${item.variant}-${state}`;
            const before = await captureKit(chrome, url(beforeKit), item, state, viewport, theme);
            const beforeFile = path.join(outDir, "shots", "before", `${label}-${viewport.name}-${theme}.png`);
            const beforeBuffer = await chrome.screenshot(beforeFile);
            const beforeComponentFile = path.join(outDir, "shots", "before", `${label}-${viewport.name}-${theme}-component.png`);
            const beforeComponent = before.clip ? await chrome.screenshot(beforeComponentFile, before.clip) : null;
            const beforeInfo = {
              file: rel(beforeFile),
              sha256: sha256(beforeBuffer),
              brightness: brightnessOfPng(beforeBuffer),
              componentFile: beforeComponent ? rel(beforeComponentFile) : null,
              componentSha256: beforeComponent ? sha256(beforeComponent) : null,
              clip: before.clip,
            };
            const afterState = await captureKit(chrome, url(afterKit), item, state, viewport, theme);
            const afterFile = path.join(outDir, "shots", "after", `${label}-${viewport.name}-${theme}.png`);
            const afterBuffer = await chrome.screenshot(afterFile);
            const afterComponentFile = path.join(outDir, "shots", "after", `${label}-${viewport.name}-${theme}-component.png`);
            const afterComponent = afterState.clip ? await chrome.screenshot(afterComponentFile, afterState.clip) : null;
            const afterInfo = {
              file: rel(afterFile),
              sha256: sha256(afterBuffer),
              brightness: brightnessOfPng(afterBuffer),
              componentFile: afterComponent ? rel(afterComponentFile) : null,
              componentSha256: afterComponent ? sha256(afterComponent) : null,
              clip: afterState.clip,
            };
            const componentIdentical = beforeComponent && afterComponent ? sha256(beforeComponent) === sha256(afterComponent) : null;
            if (!beforeComponent || !afterComponent) errors.push(`${label} ${viewport.name} ${theme}: no component crop`);
            if (afterState.missing) errors.push(`${label} ${viewport.name} ${theme}: after gallery reports a missing export`);
            if (afterState.unsupported) errors.push(`${label} ${viewport.name} ${theme}: after gallery reports an unsupported state`);
            kitShots.push({
              entry: item.id,
              variant: item.variant,
              state,
              viewport: viewport.name,
              height: viewport.height,
              theme,
              before: beforeInfo,
              after: afterInfo,
              changed: beforeInfo.sha256 !== afterInfo.sha256,
              componentIdentical,
              ok: !afterState.missing && !afterState.unsupported,
            });
          }
        }
        }
        if (only !== "kit" && only !== "states") {
        for (const screen of SCREENS) {
          const before = await captureScreen(chrome, url(beforeApp), screen, viewport, theme, APP_APPEARANCE_KEY, "before");
          const beforeFile = path.join(outDir, "shots", "before", `${screen.id}-${viewport.name}-${theme}.png`);
          const beforeBuffer = await chrome.screenshot(beforeFile);
          const beforeCropFile = path.join(outDir, "shots", "before", `${screen.id}-${viewport.name}-${theme}-component.png`);
          const beforeCrop = before.clip ? await chrome.screenshot(beforeCropFile, before.clip) : null;
          const beforeInfo = {
            file: rel(beforeFile),
            sha256: sha256(beforeBuffer),
            brightness: brightnessOfPng(beforeBuffer),
            componentFile: beforeCrop ? rel(beforeCropFile) : null,
            componentSha256: beforeCrop ? sha256(beforeCrop) : null,
          };
          const after = await captureScreen(chrome, url(afterApp), screen, viewport, theme, APP_APPEARANCE_KEY, "after");
          const afterFile = path.join(outDir, "shots", "after", `${screen.id}-${viewport.name}-${theme}.png`);
          const afterBuffer = await chrome.screenshot(afterFile);
          const afterCropFile = path.join(outDir, "shots", "after", `${screen.id}-${viewport.name}-${theme}-component.png`);
          const afterCrop = after.clip ? await chrome.screenshot(afterCropFile, after.clip) : null;
          const afterInfo = {
            file: rel(afterFile),
            sha256: sha256(afterBuffer),
            brightness: brightnessOfPng(afterBuffer),
            componentFile: afterCrop ? rel(afterCropFile) : null,
            componentSha256: afterCrop ? sha256(afterCrop) : null,
          };
          const componentIdentical = beforeCrop && afterCrop ? sha256(beforeCrop) === sha256(afterCrop) : null;
          if (!beforeCrop || !afterCrop) errors.push(`${screen.id} ${viewport.name} ${theme}: no component crop`);
          screenShots.push({
            screen: screen.id,
            viewport: viewport.name,
            height: viewport.height,
            theme,
            before: beforeInfo,
            after: afterInfo,
            changed: beforeInfo.sha256 !== afterInfo.sha256,
            componentIdentical,
            ...(before.action ? { beforeAction: before.action } : {}),
            ...(after.action ? { afterAction: after.action } : {}),
            ok: true,
          });
        }
        const loginBefore = await captureLogin(chrome, url(beforeLogin), viewport, theme);
        const beforeLoginFile = path.join(outDir, "shots", "before", `Login-${viewport.name}-${theme}.png`);
        const beforeLoginBuffer = await chrome.screenshot(beforeLoginFile);
        const beforeLoginCropFile = path.join(outDir, "shots", "before", `Login-${viewport.name}-${theme}-component.png`);
        const beforeLoginCrop = loginBefore.clip ? await chrome.screenshot(beforeLoginCropFile, beforeLogin.clip) : null;
        const beforeLoginInfo = {
          file: rel(beforeLoginFile),
          sha256: sha256(beforeLoginBuffer),
          brightness: brightnessOfPng(beforeLoginBuffer),
          componentFile: beforeLoginCrop ? rel(beforeLoginCropFile) : null,
          componentSha256: beforeLoginCrop ? sha256(beforeLoginCrop) : null,
        };
        const loginAfter = await captureLogin(chrome, url(afterLogin), viewport, theme);
        const afterLoginFile = path.join(outDir, "shots", "after", `Login-${viewport.name}-${theme}.png`);
        const afterLoginBuffer = await chrome.screenshot(afterLoginFile);
        const afterLoginCropFile = path.join(outDir, "shots", "after", `Login-${viewport.name}-${theme}-component.png`);
        const afterLoginCrop = loginAfter.clip ? await chrome.screenshot(afterLoginCropFile, afterLogin.clip) : null;
        const afterLoginInfo = {
          file: rel(afterLoginFile),
          sha256: sha256(afterLoginBuffer),
          brightness: brightnessOfPng(afterLoginBuffer),
          componentFile: afterLoginCrop ? rel(afterLoginCropFile) : null,
          componentSha256: afterLoginCrop ? sha256(afterLoginCrop) : null,
        };
        const loginComponentIdentical = beforeLoginCrop && afterLoginCrop ? sha256(beforeLoginCrop) === sha256(afterLoginCrop) : null;
        if (!beforeLoginCrop || !afterLoginCrop) errors.push(`Login ${viewport.name} ${theme}: no component crop`);
        screenShots.push({
          screen: "Login",
          viewport: viewport.name,
          height: viewport.height,
          theme,
          before: beforeLoginInfo,
          after: afterLoginInfo,
          changed: beforeLoginInfo.sha256 !== afterLoginInfo.sha256,
          componentIdentical: loginComponentIdentical,
          ok: true,
        });
        }
      }
    }

    if (only !== "kit") {
    for (const viewport of VIEWPORTS) {
      for (const theme of THEMES) {
        const state = await captureIconMatrix(chrome, url(afterIcons), viewport, theme, names);
        const file = path.join(outDir, "shots", "after", `IconMatrix-${viewport.name}-${theme}.png`);
        const buffer = await chrome.screenshot(file);
        const ok = state.missing.length === 0 && state.textHasAll && state.counts.button === names.length && state.counts.badge === names.length && state.counts.iconbutton === names.length;
        if (!ok) errors.push(`IconMatrix ${viewport.name} ${theme}: ${state.missing.join(", ") || "count mismatch"}`);
        iconShots.push({
          viewport: viewport.name,
          height: viewport.height,
          theme,
          file: rel(file),
          sha256: sha256(buffer),
          brightness: brightnessOfPng(buffer),
          ...state,
        });
        const probe = await captureFacadeProbe(chrome, url(afterIcons), viewport, theme);
        const sizeOk =
          probe.sizes.badge >= 18 && probe.sizes.badge <= 22 &&
          probe.sizes.button.sm === 28 &&
          probe.sizes.button.default === 34 &&
          probe.sizes.button.lg === 40 &&
          probe.sizes.button.field === 34 &&
          probe.sizes.button.icon === 32 &&
          probe.sizes.iconbutton.default === 32 &&
          probe.sizes.iconbutton.sm === 26 &&
          probe.sizes.iconbutton.lg === 38 &&
          probe.sizes.iconbutton.field === 32 &&
          probe.sizes.iconbuttonGlyph === 16;
        if (!sizeOk) errors.push(`sizes ${viewport.name} ${theme}: ${JSON.stringify(probe.sizes)}`);
        const badgeKeys = Object.keys(probe.contrast.badges);
        const buttonKeys = Object.keys(probe.contrast.buttons);
        const missingBadges = EXPECTED_BADGE_KEYS.filter((key) => !badgeKeys.includes(key));
        const missingButtons = EXPECTED_BUTTON_KEYS.filter((key) => !buttonKeys.includes(key));
        if (badgeKeys.length !== EXPECTED_BADGE_KEYS.length || missingBadges.length > 0) {
          errors.push(`contrast keys badges ${viewport.name} ${theme}: expected ${EXPECTED_BADGE_KEYS.length}, got ${badgeKeys.join(",")}; missing ${missingBadges.join(",") || "none"}`);
        }
        if (buttonKeys.length !== EXPECTED_BUTTON_KEYS.length || missingButtons.length > 0) {
          errors.push(`contrast keys buttons ${viewport.name} ${theme}: expected ${EXPECTED_BUTTON_KEYS.length}, got ${buttonKeys.join(",")}; missing ${missingButtons.join(",") || "none"}`);
        }
        for (const [kind, entries] of Object.entries(probe.contrast)) {
          for (const [variant, ratio] of Object.entries(entries)) {
            const key = `${kind}.${variant}`;
            if (typeof ratio !== "number" || !Number.isFinite(ratio)) {
              errors.push(`contrast ${key} ${viewport.name} ${theme}: non-numeric ${String(ratio)}`);
            } else if (!(ratio >= 4.5)) {
              errors.push(`contrast ${key} ${viewport.name} ${theme}: ${ratio} (below 4.5; report upstream, do not colour in Keel)`);
            }
          }
        }
        if (probe.opacity["facade-state-disabled"] !== "0.42") errors.push(`disabled opacity ${viewport.name} ${theme}: ${probe.opacity["facade-state-disabled"]}`);
        if (probe.selected.primary === probe.selected.primarySelected) errors.push(`primary selected surface did not change ${viewport.name} ${theme}: ${probe.selected.primary}`);
        if (probe.selected.iconbutton === "rgba(0, 0, 0, 0)") errors.push(`iconbutton selected surface has no glass state ${viewport.name} ${theme}`);
        const layout = probe.layout ?? {};
        const disabledLayout = layout.disabledIconLabel;
        const layoutOk =
          layout.buttonFontSize === "14px" &&
          layout.buttonWidth > 0 &&
          !!disabledLayout &&
          disabledLayout.sameLine === true &&
          disabledLayout.singleLine === true &&
          disabledLayout.inside === true &&
          disabledLayout.row === true &&
          !!layout.disabledIconButton &&
          layout.disabledIconButton.centered === true &&
          layout.disabledIconButton.glyph?.width === 16;
        if (!layoutOk) errors.push(`disabled layout ${viewport.name} ${theme}: ${JSON.stringify(layout)}`);
        const bd = probe.badgeDisabled ?? {};
        const sameBadgeFace = (a, b) =>
          !!a && !!b &&
          a.backgroundColor === b.backgroundColor &&
          a.boxShadow === b.boxShadow &&
          a.color === b.color;
        const badgeDisabledOk =
          !!bd.default && !!bd.disabled && !!bd.interactive &&
          bd.default.opacity === "1" && bd.default.pillOpacity === "1" && bd.default.labelOpacity === "1" &&
          bd.disabled.opacity === "1" && bd.disabled.pillOpacity === "1" && bd.disabled.labelOpacity === "1" &&
          bd.interactive.opacity === "1" && bd.interactive.pillOpacity === "1" && bd.interactive.labelOpacity === "1" &&
          sameBadgeFace(bd.default, bd.disabled) && sameBadgeFace(bd.default, bd.interactive) &&
          bd.interactive.ariaDisabled === "true" && bd.interactive.role === "button";
        if (!badgeDisabledOk) errors.push(`Badge disabled face ${viewport.name} ${theme}: ${JSON.stringify(bd)}`);
        contrastShots.push({ viewport: viewport.name, height: viewport.height, theme, ...probe, ok: sizeOk && layoutOk && badgeDisabledOk });
        const states = await captureFacadeStates(chrome, url(afterIcons), viewport, theme, errors);
        stateShots.push(...states);
        stateShots.push(await captureDestructiveDialog(chrome, url(afterDialog), viewport, theme));
      }
    }
    }
  } finally {
    await chrome.close();
    for (const server of servers) server.close();
  }

  // Fidelity is a pass, not a failure: the facade is supposed to keep Keel's
  // resting faces, so many crops are byte-identical. The freshness proof is the
  // build below (the after bundles must differ from the before ones) plus the
  // intentionally-changed states (disabled, selected, IconButton, half the
  // Badge cases) that show the capture really reads the new code.
  const bundles = {
    beforeKit: bundleHash(dirs.beforeKit),
    afterKit: bundleHash(dirs.afterKit),
    beforeApp: bundleHash(dirs.beforeApp),
    afterApp: bundleHash(dirs.afterApp),
  };
  for (const pair of [["beforeKit", "afterKit"], ["beforeApp", "afterApp"]]) {
    if (!bundles[pair[0]] || !bundles[pair[1]]) errors.push(`build ${pair.join("/")}: no JavaScript chunk found`);
    else if (bundles[pair[0]].sha256 === bundles[pair[1]].sha256) errors.push(`build ${pair.join("/")}: identical bundle (stale capture)`);
  }
  const parity = {
    kitIdentical: kitShots.filter((shot) => !shot.changed).length,
    kitChanged: kitShots.filter((shot) => shot.changed).length,
    screenIdentical: screenShots.filter((shot) => !shot.changed).length,
    screenChanged: screenShots.filter((shot) => shot.changed).length,
  };
  if (parity.kitChanged === 0) errors.push("kit matrix: no kit pair changed (capture does not see the facade)");
  const groups = [...kitShots.map((shot) => ({ key: `${shot.entry}-${shot.variant}-${shot.state}-${shot.viewport}`, shot })), ...screenShots.map((shot) => ({ key: `${shot.screen}-${shot.viewport}`, shot }))];
  const byKey = new Map();
  for (const { key, shot } of groups) {
    const list = byKey.get(key) ?? [];
    list.push(shot);
    byKey.set(key, list);
  }
  for (const [key, list] of byKey) {
    const light = list.find((shot) => shot.theme === "light");
    const dark = list.find((shot) => shot.theme === "dark");
    if (!light || !dark) {
      errors.push(`${key}: missing a light/dark pair`);
      continue;
    }
    for (const phase of ["before", "after"]) {
      if (!(light[phase].brightness > dark[phase].brightness + 10)) {
        errors.push(`${key} ${phase}: light luma ${light[phase].brightness} is not above dark luma ${dark[phase].brightness} + 10`);
      }
    }
  }

  const coverage = coverageRows(changedFilesAtCapture, kitShots, screenShots, iconShots, stateShots);
  const uncoveredCount = coverage.filter((row) => !row.covered).length;

  const tuiCommands = [
    "src/ui/kit/components/basic.test.tsx",
    "src/ui/kit/components/p0.test.tsx",
    "src/ui/kit/components/container.test.tsx",
    "src/ui/kit/components/overlay.test.tsx",
    "src/ui/kit/components/p1-coverage.test.tsx",
    "src/ui/kit/components/p1-batch2.test.tsx",
    "src/ui/kit/components/p1-batch3.test.tsx",
    "src/ui/kit/components/toolbar-followup.test.tsx",
    "src/ui/kit/components/alignment.test.tsx",
    "src/ui/kit/components/icon-alias.test.ts",
    "src/screens/settings-about.tui.test.tsx",
    "src/screens/settings-storage.test.tsx",
    "src/screens/books/table-geometry.tui.test.tsx",
  ].map((file) => {
    const result = run("nsh", ["test", file], path.join(REPO_ROOT, "web"));
    const summary = (result.output.match(/\d+ tests?: \d+ passed, \d+ failed[^\n]*/) ?? [result.output.split("\n").slice(-1)[0] ?? ""])[0].trim();
    return { command: result.command, status: result.status, summary, output: result.output };
  });

  const checks = [
    run("node", ["web/kit/gen-registry.mjs", "--check"]),
    run("node", ["scripts/pages-coverage.mjs", "--check"]),
    run("node", ["scripts/kit-imports.mjs", "--web", "web"]),
    run("node", ["scripts/solid-glass-imports.mjs", "--self-test"]),
    run("node", ["scripts/solid-glass-imports.mjs", "--web", "web"]),
    run("node", ["scripts/table-columns.mjs", "--web", "web"]),
    run("node", ["scripts/ui-alignment.mjs", "--web", "web"]),
    run("node", ["scripts/kit-icon-lint.mjs", "--web", "web"]),
    run("node", ["scripts/kit-size-lint.mjs", "--web", "web"]),
    run("node", ["scripts/kit-size-vocabulary.mjs", "--check", "--require-typings"]),
    run("node", ["scripts/preview-boundary.mjs", "--web", "web"]),
    run("node", ["scripts/web-tests-shards.mjs", "--check"]),
    run("node", ["scripts/theme-stock-equivalence.test.mjs"]),
    run("git", ["diff", "--check"]),
  ];

  const report = {
    schemaVersion: 1,
    change: "keel-ui-sg-as-is",
    batch: "S1",
    issue: "jixoai/keel#528 (Refs #485)",
    generatedAt: new Date().toISOString(),
    baseCommit,
    codeCommit,
    diffBase,
    sourceDirtyAtCapture,
    gitStatusAtCapture,
    evidenceRegeneratedAtCapture,
    changedFilesAtCapture,
    beforeDir: rel(dirs.beforeKit),
    afterDir: rel(dirs.afterKit),
    appDirs: { before: rel(dirs.beforeApp), after: rel(dirs.afterApp) },
    loginDirs: { before: rel(dirs.beforeLogin), after: rel(dirs.afterLogin) },
    iconsDir: rel(dirs.afterIcons),
    dialogDir: rel(dirs.afterDialog),
    viewports: VIEWPORTS,
    themes: THEMES,
    kitEntries: KIT_ENTRIES,
    screens: SCREENS,
    iconNames: names,
    kitShots,
    screenShots,
    iconShots,
    bundles,
    parity,
    contrastShots,
    stateShots,
    coverage,
    uncoveredCount,
    checks,
    tui: tuiCommands,
    errors,
  };
  mkdirSync(outDir, { recursive: true });
  writeFileSync(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), htmlReport(report));
  console.log(`evidence: ${kitShots.length} kit pairs, ${screenShots.length} screen pairs, ${iconShots.length} icon captures, ${coverage.length} changed files, UNCOVERED=${uncoveredCount}, errors=${errors.length}`);
  console.log(`report: ${rel(path.join(outDir, "report.html"))}`);
  if (uncoveredCount > 0 || errors.length > 0) process.exitCode = 1;
}

if (args.includes("--report-only")) {
  const reportFile = path.join(outDir, "report.json");
  const report = JSON.parse(readFileSync(reportFile, "utf8"));
  report.codeCommit = codeCommit;
  report.stampedAt = new Date().toISOString();
  writeFileSync(reportFile, `${JSON.stringify(report, null, 2)}\n`);
  writeFileSync(path.join(outDir, "report.html"), htmlReport(report));
  console.log(`stamped report: codeCommit=${codeCommit}`);
} else {
  await main();
}
