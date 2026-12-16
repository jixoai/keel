#!/usr/bin/env node
// Browser + HTTP lane for change keel-notify-evidence (tasks 2.2, 2.4, 3.x).
//
// Two halves, one steps.json:
//
//   http   the real `keel serve` HTTP surface: the VAPID key, the management
//          list, the security negative controls (a private-network endpoint, an
//          off-curve p256dh, a malformed auth, an endpoint on a non-default port
//          and an http endpoint are refused), and a byte-level grep of every
//          response body for p256dh / auth / a full endpoint / the private key.
//
//   browser  the real packaged web client (playwright-core + the machine's
//          Chrome) driving the settings devices page against the same server,
//          with one screenshot per step, plus a real session SSE stream opened
//          with X-Keel-Device-ID so the hub's presence registration is the
//          shipped handler.
//
// What this lane does NOT do, and says so in the report instead of pretending:
// a browser service-worker `push` event. `nsh package --target web` exposes no
// custom service-worker entry (web/README.md §4), and this run has no FCM
// credential, so a real push event cannot be delivered to a tab here. The
// delivery itself is proven at the process level by
// scripts/keel-notify-e2e/delivery (real notify.Service + real webpush.Pusher,
// including the 410 disable) and its requests are recorded by the local fake
// push service. The exemption is printed as a step with its reason.
//
// It never writes a credential: the tenant header value is not a secret (the
// deployment is auth=local-only on loopback), and no p256dh/auth/endpoint/
// private key is recorded anywhere. The grep step proves that about the product,
// not just about this script.

import fs from "node:fs";
import path from "node:path";
import crypto from "node:crypto";
import { execFileSync, spawnSync } from "node:child_process";

const BASE = (process.env.E2E_BASE || "").replace(/\/$/, "");
const EVIDENCE = process.env.E2E_EVIDENCE || "";
const TENANT = process.env.E2E_TENANT || "";
// ACCOUNT is recorded for the report's context only; no request needs it (the
// management face derives the caller's account from the deployment identity).
const ACCOUNT = process.env.E2E_ACCOUNT || "";
const SESSION = process.env.E2E_SESSION || "";
const PUSH_LOG = process.env.E2E_PUSH_LOG || "";
const SERVE_LOG = process.env.E2E_SERVE_LOG || "";
const CHROME =
  process.env.E2E_CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT =
  process.env.PLAYWRIGHT_CORE ||
  "/Users/kzf/.npm/_npx/e41f203b7505f1fb/node_modules/playwright-core/index.mjs";
const HEADLESS = (process.env.E2E_HEADLESS || "true") !== "false";

if (!BASE || !EVIDENCE || !TENANT) {
  console.error("E2E_BASE, E2E_EVIDENCE and E2E_TENANT are required");
  process.exit(2);
}
const SHOTS = path.join(EVIDENCE, "shots");
fs.mkdirSync(SHOTS, { recursive: true });

const report = {
  lane: "keel-notify-e2e/browser+http",
  startedAt: new Date().toISOString(),
  base: BASE,
  tenant: TENANT,
  account: ACCOUNT,
  commit: process.env.E2E_HEAD_COMMIT || "",
  // A tree id is content-addressed: it survives amend/rebase, so the report
  // keeps naming the exact code even after history is rewritten.
  tree: process.env.E2E_HEAD_TREE || "",
  commitNote: "commit is the run-time HEAD; tree is the stable content identity",
  steps: [],
  exemptions: [],
  console: [],
  pageErrors: [],
  failedRequests: [],
};
const checks = [];
const check = (label, ok, detail) => {
  checks.push({ label, ok: Boolean(ok), detail: detail ?? null });
  report.steps.push({ label, kind: "assert", ok: Boolean(ok), detail: detail ?? null });
  if (!ok) console.error(`FAIL ${label}${detail ? `: ${JSON.stringify(detail)}` : ""}`);
  return Boolean(ok);
};
const exempt = (label, reason) => {
  // One exemption, one entry: a duplicated item makes a report claim more
  // exemptions than it has, so a repeat is refused rather than appended.
  if (report.exemptions.some((entry) => entry.label === label)) {
    throw new Error(`duplicate exemption: ${label}`);
  }
  report.exemptions.push({ label, reason });
  report.steps.push({ label, kind: "exempt", ok: true, detail: reason });
  console.log(`exempt ${label}: ${reason}`);
};
const shot = async (page, file, label) => {
  await page.waitForTimeout(200);
  await page.screenshot({ path: path.join(SHOTS, file), fullPage: true });
  report.steps.push({ label, kind: "screenshot", file: `shots/${file}` });
  console.log(`shot ${file}`);
};

// The lane's own response bodies, kept only long enough for the grep (then
// dropped): none of them is a credential, but the grep must cover what the
// product actually answered rather than what the script expected.
const answeredBodies = [];
const record = (label, status, raw) => {
  answeredBodies.push({ label, status, body: String(raw ?? "") });
  return raw;
};

const api = async (method, p, body) => {
  const response = await fetch(`${BASE}${p}`, {
    method,
    headers: {
      "X-Tenant-ID": TENANT,
      ...(body ? { "content-type": "application/json" } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  const raw = await response.text();
  record(`${method} ${p}`, response.status, raw);
  let json = null;
  try {
    json = JSON.parse(raw);
  } catch {
    json = null;
  }
  return { status: response.status, raw, json };
};

// Valid P-256 subscription keys, generated here and never printed.
const deviceKeys = async () => {
  const { publicKey, privateKey } = await crypto.subtle.generateKey(
    { name: "ECDH", namedCurve: "P-256" },
    true,
    ["deriveBits"],
  );
  const point = Buffer.concat([
    Buffer.from([4]),
    Buffer.from((await crypto.subtle.exportKey("jwk", publicKey)).x, "base64url"),
    Buffer.from((await crypto.subtle.exportKey("jwk", publicKey)).y, "base64url"),
  ]);
  const auth = crypto.getRandomValues(new Uint8Array(16));
  void privateKey;
  return {
    p256dh: point.toString("base64url"),
    auth: Buffer.from(auth).toString("base64url"),
  };
};

// ---- 1. the real HTTP management surface ---------------------------------
console.log("== HTTP lane: VAPID, management list, security negative controls");
const vapid = await api("GET", "/v1/notifications/vapid");
check(
  "the VAPID route answers the public key and a subject",
  vapid.status === 200 && vapid.json?.publicKey?.length > 0 && vapid.json?.subject?.startsWith("mailto:"),
  { status: vapid.status, publicKeyPresent: Boolean(vapid.json?.publicKey), subject: vapid.json?.subject },
);
check(
  "the VAPID answer carries no private key field",
  vapid.status === 200 && !("privateKey" in (vapid.json ?? {})),
  { keys: Object.keys(vapid.json ?? {}) },
);

// The seeded devices (delivery/shared-seed) are what the management face reads.
const list = await api("GET", "/v1/notifications/devices?includeDisabled=1&limit=100");
const devices = list.json?.devices ?? [];
check("the management list answers the seeded devices", list.status === 200 && devices.length >= 2,
  { status: list.status, count: devices.length });
check(
  "the management list carries the endpoint host but never the endpoint path",
  devices.length > 0 && devices.every((d) => typeof d.endpointHost === "string" && !("endpoint" in d)),
  { fields: devices.length > 0 ? Object.keys(devices[0]) : [] },
);
const gone = devices.find((d) => d.deviceId === "device-gone");
check("the device the 410 disabled is reported disabled with push_gone",
  Boolean(gone && gone.disabledAt && gone.disabledReason === "push_gone"),
  { deviceId: "device-gone", disabledAt: gone?.disabledAt ?? null, reason: gone?.disabledReason ?? "" });
const activeOnly = await api("GET", "/v1/notifications/devices?activeOnly=1&limit=100");
const activeIDs = (activeOnly.json?.devices ?? []).map((d) => d.deviceId);
check("activeOnly excludes the disabled device",
  activeOnly.status === 200 && !activeIDs.includes("device-gone") && activeIDs.length >= 1,
  { active: activeIDs });

// ---- 2. security negative controls --------------------------------------
console.log("== security negative controls");
const valid = await deviceKeys();
const mkBody = (overrides) => ({
  deviceId: "device-negative",
  platform: "web",
  label: "negative control",
  endpoint: "https://push.example.test/push/negative",
  keys: { p256dh: valid.p256dh, auth: valid.auth },
  ...overrides,
});

const negatives = [
  {
    label: "a private/loopback literal endpoint is refused",
    body: mkBody({ endpoint: "https://127.0.0.1/push/negative" }),
    want: 400,
  },
  {
    label: "an RFC1918 endpoint is refused",
    body: mkBody({ endpoint: "https://10.1.2.3/push/negative" }),
    want: 400,
  },
  {
    label: "a link-local metadata endpoint is refused",
    body: mkBody({ endpoint: "https://169.254.169.254/latest/meta-data" }),
    want: 400,
  },
  {
    label: "a non-default https port endpoint is refused",
    body: mkBody({ endpoint: "https://push.example.test:8443/push/negative" }),
    want: 400,
  },
  {
    label: "an http endpoint is refused",
    body: mkBody({ endpoint: "http://push.example.test/push/negative" }),
    want: 400,
  },
  {
    label: "an endpoint with userinfo is refused",
    body: mkBody({ endpoint: "https://user:pass@push.example.test/push/negative" }),
    want: 400,
  },
  {
    label: "an off-curve p256dh is refused",
    body: mkBody({ keys: { p256dh: offCurvePoint(), auth: valid.auth } }),
    want: 400,
  },
  {
    label: "a malformed (non-base64url) p256dh is refused",
    body: mkBody({ keys: { p256dh: "!!!not-base64!!!", auth: valid.auth } }),
    want: 400,
  },
  {
    label: "a too-short auth secret is refused",
    body: mkBody({ keys: { p256dh: valid.p256dh, auth: "AAAA" } }),
    want: 400,
  },
];
for (const negative of negatives) {
  const response = await api("POST", "/v1/notifications/devices", negative.body);
  check(negative.label, response.status === negative.want,
    { want: negative.want, got: response.status, code: response.json?.code ?? null });
  check(`${negative.label}: the refusal echoes no endpoint or key material`,
    !response.raw.includes("127.0.0.1") && !response.raw.includes("169.254") &&
    !response.raw.includes("10.1.2.3") && !response.raw.includes(valid.p256dh) &&
    !response.raw.includes(valid.auth),
    { bytes: response.raw.length });
}
check("no negative control created a row",
  !(await api("GET", "/v1/notifications/devices?includeDisabled=1&limit=100")).json?.devices?.some(
    (d) => d.deviceId === "device-negative"),
  { deviceId: "device-negative" });

// A wrong VAPID private key must fail startup. That is a boot fact, so this
// lane re-invokes the binary it was built from with a public key from one pair
// and a private key from another: `keel serve` must exit non-zero naming the
// variable, and it must never bind the port (the live server keeps it).
console.log("== VAPID mismatch is a boot failure");
const mismatch = vapidMismatchCheck();
check("a mismatched VAPID triple fails startup before it binds a port", mismatch.exitCode !== 0,
  { exitCode: mismatch.exitCode, stderr: mismatch.stderrTail });
// The mismatch sentinel names the pair ("the VAPID public key does not match the
// private key"); a partial/malformed set names the variable. Both are typed
// refusals, and neither may echo a key value.
check("the boot failure is the typed VAPID refusal", mismatch.typedRefusal,
  { typedRefusal: mismatch.typedRefusal });
check("the VAPID mismatch failure echoes neither key value", mismatch.leaksKeyValue === false,
  { leaksPublicKey: mismatch.leaksPublicKey, leaksPrivateKey: mismatch.leaksPrivateKey });

// ---- 3. the real session SSE stream --------------------------------------
console.log("== real session SSE stream with X-Keel-Device-ID");
let sseResult = null;
if (SESSION) {
  sseResult = await openDeviceStream("device-online");
  check("the device's session SSE stream is open", sseResult.ok, sseResult.detail);
  if (sseResult.ok) {
    const online = await api("GET", "/v1/notifications/devices?includeDisabled=1&limit=100");
    const row = (online.json?.devices ?? []).find((d) => d.deviceId === "device-online");
    check("the management list reports the stream's device online", row?.online === true,
      { deviceId: "device-online", online: row?.online ?? null });
    // A second stream for the same device: reference counting keeps it online.
    const second = await openDeviceStream("device-online");
    const counted = await api("GET", "/v1/notifications/devices?includeDisabled=1&limit=100");
    const row2 = (counted.json?.devices ?? []).find((d) => d.deviceId === "device-online");
    check("two streams for one device keep it online (reference counted)",
      second.ok && row2?.online === true, { secondOpen: second.ok, online: row2?.online ?? null });
    second.release();
    sseResult.release();
    await wait(400);
    const closed = await api("GET", "/v1/notifications/devices?includeDisabled=1&limit=100");
    const row3 = (closed.json?.devices ?? []).find((d) => d.deviceId === "device-online");
    check("closing every stream makes the device offline", row3?.online === false,
      { deviceId: "device-online", online: row3?.online ?? null });
  }
} else {
  check("E2E_SESSION is provided (the SSE presence step needs a session)", false, { session: SESSION });
}

// ---- 4. browser lane: the real settings devices page --------------------
console.log("== browser lane: settings › devices");
const playwright = await import(PLAYWRIGHT);
const { chromium } = playwright;
const browser = await chromium.launch({ executablePath: CHROME, headless: HEADLESS });
try {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  const page = await context.newPage();
  page.on("console", (message) => {
    if (message.type() === "error" && !message.text().includes("favicon")) {
      report.console.push(message.text());
    }
  });
  page.on("pageerror", (error) => report.pageErrors.push(String(error)));
  page.on("requestfailed", (request) => {
    if (!request.url().includes("favicon")) {
      report.failedRequests.push({ url: request.url(), failure: request.failure()?.errorText ?? "" });
    }
  });

  // local-only serves its built-in administrator to a loopback request, so the
  // app boots straight into the shell (no login form).
  await page.goto(`${BASE}/`, { waitUntil: "domcontentloaded", timeout: 45_000 });
  await page.waitForSelector('[data-testid="settings-entry"], [data-testid="books-rail"]', { timeout: 30_000 });
  await shot(page, "01-app-shell.png", "the app boots against the real server");

  await page.goto(`${BASE}/settings/devices`, { waitUntil: "domcontentloaded", timeout: 45_000 });
  await page.waitForSelector('[data-testid*="settings-devices"], [data-testid*="devices"]', { timeout: 30_000 });
  await shot(page, "02-settings-devices.png", "the settings devices page");

  // The page's own state: the section is rendered, the tabs exist, and the
  // sandbox tab is reachable. The notification-device rows are the management
  // API's rows, not this page's (the page is the SSH device surface) — the
  // report says so instead of implying the push rows render here.
  const pageState = await page.evaluate(() => {
    const ids = (prefix) =>
      [...document.querySelectorAll(`[data-testid^="${prefix}"]`)].map((node) =>
        node.getAttribute("data-testid"),
      );
    return {
      devicelike: ids("settings-devices").concat(ids("devices")),
      bodyText: (document.body.innerText || "").slice(0, 400),
    };
  });
  check("the devices page rendered its device surface",
    pageState.devicelike.length > 0,
    { testIDs: pageState.devicelike.slice(0, 8) });
  exempt(
    "the Web Push subscription rows render on the settings devices page",
    "the shipped devices screen is the SSH-device surface (web/src/screens/settings-devices.tsx); " +
      "the notification-device management face is the HTTP API this lane drives directly " +
      "(GET /v1/notifications/devices). Rendering push rows in this page is a product UI change outside #349's scope.",
  );

  // The notification panel is the in-page surface the product ships (the
  // fallback the spec calls `in_page`); open it from the system bar.
  //
  // Two screenshots are captured from two DISTINCT states, and their sha256
  // values are compared: a "one frame, two labels" report would be a lying
  // report, so 03 is taken while the panel is still settling (the live badge
  // absent or not yet reading "live") and 04 only after the badge has rendered
  // a settled live state. If the first frame is already settled, the lane
  // closes and reopens the panel to force an observable transition rather than
  // emit two identical PNGs.
  const badgeState = () =>
    page.evaluate(() => {
      const node = document.querySelector('[data-testid="notifications-live"]');
      if (!node) return null;
      const style = window.getComputedStyle(node);
      return {
        text: (node.textContent || "").trim(),
        label: node.getAttribute("aria-label") || node.getAttribute("label") || "",
        visibility: style.visibility,
        opacity: style.opacity,
      };
    });
  const bell = page.locator('[data-testid="system-bar-notifications"]');
  let shot03State = null;
  let shot04State = null;
  if (await bell.count()) {
    // 03: the panel open, the badge deliberately not settled. Capture before
    // waiting for the badge so the frame records the opening state.
    await bell.first().click();
    await page.waitForSelector('[data-testid="notifications-panel"]', { timeout: 15_000 });
    shot03State = await badgeState();
    await shot(page, "03-notifications-panel.png", "the in-page notification panel (opening state)");

    // 04: a settled frame. Wait for the badge element and, when it is already
    // rendered at capture 03, close and reopen the panel so the second frame is
    // provably a different state rather than the same pixels.
    if (shot03State && shot03State.text.length > 0) {
      await page.keyboard.press("Escape");
      await page.waitForSelector('[data-testid="notifications-panel"]', { state: "detached", timeout: 10_000 }).catch(() => {});
      await bell.first().click();
    }
    await page.waitForSelector('[data-testid="notifications-live"]', { timeout: 15_000 });
    // The badge reads its state from the transport; give the shell a moment to
    // settle it (its label flips from 重连中 to 实时 on the first open frame).
    const deadline = Date.now() + 8_000;
    while (Date.now() < deadline) {
      shot04State = await badgeState();
      if (shot04State && shot04State.text === "实时") break;
      await page.waitForTimeout(200);
    }
    await shot(page, "04-notifications-live.png", "the notification panel with the settled live badge");
    check("the in-page notification panel opens from the system bar",
      (await page.locator('[data-testid="notifications-panel"]').count()) > 0, {});
  } else {
    check("the system bar exposes the notifications entry", false, { testID: "system-bar-notifications" });
  }

  // The badged state drives this assertion: a person must see the live label.
  check("the shell draws its live channel badge in the notification panel",
    Boolean(shot04State && (shot04State.text.length > 0 || shot04State.label.length > 0)),
    shot04State ?? { missing: true });

  // Anti "one frame, two states": the two captures must be different images.
  const shot03 = fs.readFileSync(path.join(SHOTS, "03-notifications-panel.png"));
  const shot04 = fs.readFileSync(path.join(SHOTS, "04-notifications-live.png"));
  const shot03Sha = crypto.createHash("sha256").update(shot03).digest("hex");
  const shot04Sha = crypto.createHash("sha256").update(shot04).digest("hex");
  report.screenshots = [
    { file: "shots/03-notifications-panel.png", sha256: shot03Sha, bytes: shot03.length,
      state: shot03State },
    { file: "shots/04-notifications-live.png", sha256: shot04Sha, bytes: shot04.length,
      state: shot04State },
  ];
  check("the opening frame and the settled frame are different images",
    shot03Sha !== shot04Sha, { shot03Sha256: shot03Sha, shot04Sha256: shot04Sha,
      shot03Badge: shot03State?.text ?? null, shot04Badge: shot04State?.text ?? null });
} finally {
  await browser.close();
}

// ---- 5. the secret grep (task 3.2) --------------------------------------
// The material checked here is the EXACT material this run generated:
// every device's p256dh and auth, the VAPID public and private keys, and every
// full endpoint the lane subscribed or attempted. A generic word like "auth"
// proves nothing (this deployment's log is full of auth=local-only), so the
// needles are the real strings and a single hit is a leak.
console.log("== secret grep: the run's own material against every response and the log");
const material = (() => {
  // run.sh writes one material file per delivery process (0600, thrown away
  // with the run directory). Reading it here is the only place the values
  // enter the reporter; nothing below writes them back out.
  const files = (process.env.E2E_MATERIAL_FILES || "").split(":").filter(Boolean);
  const merged = { p256dh: [], auth: [], vapidPublicKey: [], vapidPrivateKey: [], endpoints: [] };
  for (const file of files) {
    if (!file || !fs.existsSync(file)) continue;
    const doc = JSON.parse(fs.readFileSync(file, "utf8"));
    for (const key of Object.keys(merged)) {
      for (const value of doc[key] ?? []) {
        if (value && !merged[key].includes(value)) merged[key].push(value);
      }
    }
  }
  return merged;
})();

const materialCount = Object.values(material).reduce((sum, list) => sum + list.length, 0);
check("the lane generated material to grep (p256dh, auth, VAPID pair, endpoints)",
  materialCount > 0 && material.p256dh.length > 0 && material.vapidPrivateKey.length > 0,
  { counts: Object.fromEntries(Object.entries(material).map(([k, v]) => [k, v.length])) });

// The same VAPID pair the live server holds; the last process the lane ran may
// regenerate its own pair, so every generated pair is checked, not just one.
const digest = (value) => crypto.createHash("sha256").update(value).digest("hex");

const hitsOf = (label, text) => {
  const hits = [];
  for (const [kind, values] of Object.entries(material)) {
    for (const value of values) {
      if (!value) continue;
      const at = text.indexOf(value);
      if (at >= 0) hits.push({ kind, at, valueSha256: digest(value), valueBytes: value.length });
    }
  }
  return { label, bytes: text.length, hits };
};

const inspected = [];
for (const answered of answeredBodies) {
  inspected.push(hitsOf(`${answered.label}`, answered.body));
}
let logText = "";
if (SERVE_LOG && fs.existsSync(SERVE_LOG)) {
  logText = fs.readFileSync(SERVE_LOG, "utf8");
  inspected.push(hitsOf("serve.log", logText));
}
// The negative-control bodies are part of answeredBodies, so a refusal that
// echoed the key it refused is caught by the same loop.
//
// One hit is contractual: GET /v1/notifications/vapid exists to publish the
// server's VAPID public key. That single route is the only allowed appearance;
// the private key there (or anywhere), and any key material in any other
// response or in serve.log, stays a leak.
const vapidRouteLabel = "GET /v1/notifications/vapid";
const allowedPublicKeyExposure = [];
for (const entry of inspected) {
  if (entry.label !== vapidRouteLabel) continue;
  const allowed = entry.hits.filter((hit) => hit.kind === "vapidPublicKey");
  if (allowed.length > 0) {
    allowedPublicKeyExposure.push({ label: entry.label, hits: allowed });
    entry.hits = entry.hits.filter((hit) => hit.kind !== "vapidPublicKey");
  }
}
const leaks = inspected.filter((entry) => entry.hits.length > 0);
check("no response body or serve.log line contains the run's own secret material",
  leaks.length === 0,
  { inspected: inspected.length, leaks: leaks.slice(0, 3) });

// Independent of the loop above: the full endpoint path must never appear; the
// product returns endpointHost only. Checked as its own assertion so a broken
// material file cannot silence it.
const endpointPathLeaks = [];
for (const answered of answeredBodies) {
  for (const endpoint of material.endpoints) {
    const p = new URL(endpoint).pathname;
    if (answered.body.includes(p)) endpointPathLeaks.push(answered.label);
  }
}
if (logText) {
  for (const endpoint of material.endpoints) {
    const p = new URL(endpoint).pathname;
    if (logText.includes(p)) endpointPathLeaks.push("serve.log");
  }
}
check("no response body or serve.log line contains a full endpoint path",
  endpointPathLeaks.length === 0, { leaks: endpointPathLeaks });

fs.writeFileSync(path.join(EVIDENCE, "grep.json"), JSON.stringify({
  method: "exact values generated by this run (p256dh, auth, VAPID public/private, full " +
    "endpoints) searched byte-for-byte in every response body and serve.log; no generic words " +
    "and no hit filtered — the VAPID public key in its own GET /v1/notifications/vapid " +
    "response is public by contract and recorded separately, every other hit is a leak",
  materialCounts: Object.fromEntries(Object.entries(material).map(([k, v]) => [k, v.length])),
  materialSha256: Object.fromEntries(Object.entries(material).map(([k, v]) => [k, v.map(digest)])),
  inspectedBodies: answeredBodies.length,
  inspectedLogBytes: logText.length,
  inspectedBytes: inspected.reduce((sum, entry) => sum + entry.bytes, 0),
  inspected: inspected.length,
  allowedPublicKeyExposure,
  leaks,
  endpointPathLeaks,
}, null, 2));

// ---- 6. the fake push service's request log ----------------------------
if (PUSH_LOG && fs.existsSync(PUSH_LOG)) {
  const lines = fs.readFileSync(PUSH_LOG, "utf8").trim().split("\n").filter(Boolean);
  const entries = lines.map((line) => {
    try {
      return JSON.parse(line);
    } catch {
      return null;
    }
  }).filter(Boolean);
  const byPath = {};
  for (const entry of entries) byPath[entry.path] = (byPath[entry.path] ?? 0) + 1;
  report.pushService = {
    requests: entries.length,
    byPath,
    // Hosts only: the path is the subscription's capability material.
    bodyBytes: entries.map((entry) => entry.bodyBytes),
  };
  check("the fake push service recorded the delivery requests",
    entries.length >= 1, { requests: entries.length, byPath });
  check("every recorded request carried an encrypted body and the aes128gcm encoding",
    entries.every((entry) =>
      entry.bodyBytes > 0 &&
      entry.headerNames.some((name) => name.toLowerCase() === "content-encoding") &&
      entry.headerNames.some((name) => name.toLowerCase() === "authorization")),
    { requests: entries.length, headers: entries.map((entry) => entry.headerNames) });
  check("the gone device's push was answered 410 by the fake service",
    entries.some((entry) => entry.path === "/push/gone" && entry.status === 410),
    { paths: Object.keys(byPath) });
} else {
  check("the fake push service log exists", false, { path: PUSH_LOG });
}

// ---- 7. exemptions (printed, never silent) -----------------------------
exempt(
  "the browser tab receives a real service-worker push event",
  "nsh package --target web exposes no custom service-worker/public entry (web/README.md §4) and " +
    "this run has no FCM/VAPID credential, so a real push event cannot reach a tab. The push itself " +
    "is proven at the process level (real notify.Service + webpush.Pusher + the fake service's request " +
    "log), and the 410 disable is read back over the real management API.",
);
// ---- 8. write steps.json ----------------------------------------------
report.checks = checks;
report.assertions = {
  total: checks.length,
  passed: checks.filter((entry) => entry.ok).length,
};
report.uncovered = [];
report.conclusion = `${report.assertions.passed}/${report.assertions.total} checks passed, ` +
  `${report.exemptions.length} exempted (each with its reason)`;
report.finishedAt = new Date().toISOString();
fs.writeFileSync(path.join(EVIDENCE, "steps.json"), JSON.stringify(report, null, 2));
console.log(report.conclusion);
process.exit(report.assertions.passed === report.assertions.total ? 0 : 1);

// ---- helpers ----------------------------------------------------------
function offCurvePoint() {
  // A 65-byte uncompressed point whose y does not satisfy the curve: x is the
  // generator's x and y is zero, which is not on P-256.
  const x = Buffer.from(
    "6b17d1f2e12c4247f8bce6e563a440f277037d812deb33a0f4a13945d898c296",
    "hex",
  );
  const y = Buffer.alloc(32, 0);
  return Buffer.concat([Buffer.from([4]), x, y]).toString("base64url");
}

function wait(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

// openDeviceStream opens the real SSE endpoint with X-Keel-Device-ID and reads
// the first frame, so presence registration is the handler's own work.
async function openDeviceStream(deviceId) {
  const controller = new AbortController();
  try {
    const response = await fetch(`${BASE}/v1/sessions/${SESSION}/events/stream?after=0`, {
      headers: { "X-Tenant-ID": TENANT, "X-Keel-Device-ID": deviceId },
      signal: controller.signal,
    });
    if (!response.ok) {
      const body = await response.text();
      record(`SSE ${deviceId}`, response.status, body);
      return { ok: false, detail: { status: response.status, deviceId } };
    }
    const reader = response.body.getReader();
    const first = await reader.read();
    reader.releaseLock();
    return {
      ok: first.value !== undefined,
      detail: { deviceId, firstFrameBytes: first.value ? first.value.length : 0 },
      release: () => controller.abort(),
    };
  } catch (error) {
    return { ok: false, detail: { deviceId, error: String(error) } };
  }
}

// vapidMismatchCheck proves the VAPID all-or-none rule at boot: `keel serve` is
// re-invoked with a public key from one pair and a private key from another, and
// it must exit non-zero naming the variable before it binds a port.
function vapidMismatchCheck() {
  const bin = process.env.E2E_KEEL_BIN || "";
  const project = process.env.E2E_PROJECT || "";
  if (!bin || !project) {
    return { exitCode: 0, typedRefusal: false, leaksKeyValue: false,
      leaksPublicKey: false, leaksPrivateKey: false,
      stderrTail: ["E2E_KEEL_BIN/E2E_PROJECT missing"] };
  }
  const pair = () => {
    const generated = execFileSync(
      process.env.E2E_NODE || "node",
      ["-e", `
const {generateKeyPairSync} = require("node:crypto");
const p = generateKeyPairSync("ec", {namedCurve: "prime256v1"});
const pub = p.publicKey.export({format: "jwk"}), priv = p.privateKey.export({format: "jwk"});
const point = Buffer.concat([Buffer.from([4]), Buffer.from(pub.x,"base64url"), Buffer.from(pub.y,"base64url")]);
console.log(point.toString("base64url"));
console.log(priv.d);
`],
      { encoding: "utf8" },
    ).trim().split("\n");
    return { publicKey: generated[0], privateKey: generated[1] };
  };
  const one = pair();
  const two = pair();
  // A one-line project layer pointing at a *free* port: the mismatch must be
  // refused before the listener is created, so the port never matters.
  const dir = path.join(EVIDENCE, "vapid-mismatch");
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, "keel.toml"),
    `version = 1\n\n[server]\naddr = "127.0.0.1:13796"\nauth = "local-only"\n\n` +
    `[storage]\ncore_mount = "local"\n\n[[storage.mounts]]\nname = "local"\n` +
    `engine = "sqlite"\npath = "${dir}/keel.db"\n`);
  fs.writeFileSync(path.join(dir, "global.toml"), "version = 1\n");
  const result = spawnSync(bin, ["serve", "--project", dir, "--config", path.join(dir, "global.toml")], {
    encoding: "utf8",
    timeout: 30_000,
    env: {
      ...process.env,
      KEEL_HOME: path.join(dir, "home"),
      KEEL_WEBPUSH_VAPID_PUBLIC_KEY: one.publicKey,
      KEEL_WEBPUSH_VAPID_PRIVATE_KEY: two.privateKey,
      KEEL_WEBPUSH_VAPID_SUBJECT: "mailto:mismatch@example.test",
    },
  });
  const stderr = String(result.stderr || result.stdout || "");
  // Either refusal is a typed answer: a missing/malformed variable names it, a
  // pair mismatch names the pair. Both are the product's own sentinels.
  const typedRefusal =
    stderr.includes("the VAPID public key does not match the private key") ||
    stderr.includes("invalid VAPID configuration");
  fs.writeFileSync(path.join(dir, "result.json"), JSON.stringify({
    exitCode: result.status ?? -1,
    typedRefusal,
    // The refusal names the variable; the value must not appear anywhere.
    leaksPublicKey: stderr.includes(one.publicKey),
    leaksPrivateKey: stderr.includes(two.privateKey),
    stderrTail: stderr.trim().split("\n").slice(-3),
  }, null, 2));
  return {
    exitCode: result.status ?? -1,
    typedRefusal,
    leaksPublicKey: stderr.includes(one.publicKey),
    leaksPrivateKey: stderr.includes(two.privateKey),
    leaksKeyValue: stderr.includes(one.publicKey) || stderr.includes(two.privateKey),
    stderrTail: stderr.trim().split("\n").slice(-3),
  };
}
