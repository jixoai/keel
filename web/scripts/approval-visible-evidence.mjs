#!/usr/bin/env node
// Browser evidence for change keel-approval-visible (issue #116).
//
// Serves one packaged `web/` build plus a stub Harness API on the same origin,
// then drives the real client with playwright-core:
//
//   1. boot: /v1/auth/session, /v1/capabilities, /v1/auth/whoami, /v1/sessions;
//   2. open the one session (title 发布审批): the transcript already holds the
//      committed `user.message` and the assistant message with an UNFINISHED
//      `approve` tool call — the run is parked on the human;
//   3. the decision journal is empty at the open-time read and opens the
//      question 1.5s later — exactly what the real harness API does when the
//      `approve` tool opens a decision inside the blocked turn (decisions are
//      not kernel event kinds, so the SSE stream never carries one);
//   4. wait for the card, screenshot at 1280 and 390, and record whether the
//      card was visible plus the journal reads the client made.
//
// Usage:
//   node web/scripts/approval-visible-evidence.mjs \
//     --dist web/dist/web/keel/Keel --label after \
//     --out openspec/changes/keel-approval-visible/evidence
//
// The same script against a v0.12.0 build records the before state (no card):
// the old client reads the journal once, at open, and never again.
import { createReadStream, existsSync, mkdirSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";

const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const at = args.indexOf(`--${name}`);
  return at >= 0 && args[at + 1] ? args[at + 1] : fallback;
};
const ROOT = resolve(new URL("../..", import.meta.url).pathname);
const DIST = resolve(arg("dist", join(ROOT, "web/dist/web/keel/Keel")));
const LABEL = arg("label", "after");
const OUT = resolve(arg("out", join(ROOT, "openspec/changes/keel-approval-visible/evidence")));
const PORT = Number(arg("port", process.env.E2E_PORT || 13697));
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
// A path (a local playwright-core checkout) or the bare package name.
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const SESSION = "11111111-1111-4111-8111-111111111111";
const TENANT = "22222222-2222-4222-8222-222222222222";
const ACCOUNT = "33333333-3333-4333-8333-333333333333";
// The journal opens this long after the open-time read: the tool is already
// blocked, so the client must keep looking.
const DECISION_DELAY_MS = 1500;
const SHOT_WAIT_MS = 6000;

if (!existsSync(join(DIST, "index.html"))) {
  console.error(`no packaged build at ${DIST}`);
  process.exit(2);
}
const SHOTS = join(OUT, "screens");
mkdirSync(SHOTS, { recursive: true });

const now = () => new Date().toISOString();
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

const journal = {
  openedAt: 0,
  reads: 0,
  served: 0,
};
const requests = [];
const sseClients = new Set();

const transcript = [
  {
    seq: 1,
    kind: "user.message",
    payload: {
      text: "把发布包推到生产环境，并附上截图。",
      requestId: "req-approve-1",
      delivery: "queue",
      timestamp: Date.now() - 20000,
    },
  },
  {
    seq: 2,
    kind: "assistant.message",
    payload: {
      role: "assistant",
      content: [
        { type: "text", text: "发布包已构建并签名。这一步不可逆，需要你确认。" },
        {
          type: "toolCall",
          id: "call-approve-1",
          name: "approve",
          arguments: { action: "confirm", prompt: "发布 Keel 0.12.0 到生产环境？", timeoutMs: 300000 },
        },
      ],
      inputSeqs: [1],
      stopReason: "tool_use",
      timestamp: Date.now() - 18000,
    },
  },
];

const decisionRow = () => ({
  decisionId: "dec-approve-1",
  sessionId: SESSION,
  requestId: "approve:run-1:deadbeef",
  kind: "approval.confirm",
  prompt: "发布 Keel 0.12.0 到生产环境？",
  options: [
    { id: "yes", label: "Yes" },
    { id: "no", label: "No" },
  ],
  allowFreeText: false,
  status: "open",
  createdAt: new Date().toISOString(),
  deadline: new Date(Date.now() + 300000).toISOString(),
  seq: 1,
  events: [{ seq: 1, decisionId: "dec-approve-1", type: "opened", at: new Date().toISOString() }],
});

const json = (response, status, body) => {
  response.writeHead(status, { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" });
  response.end(JSON.stringify(body));
};

const api = (request, response, path, method) => {
  if (method === "GET" && path === "/v1/auth/session") {
    return json(response, 200, {
      authenticated: true,
      mode: "session",
      bootstrapRequired: false,
      mustChangePassword: false,
      tenantId: TENANT,
      account: { id: ACCOUNT, username: "owner", displayName: "Owner", kind: "human", isSuperAdmin: true },
      sessionId: "sess-evidence",
      expiresAt: new Date(Date.now() + 3600000).toISOString(),
      csrfToken: "csrf-evidence",
      csrfHeader: "X-CSRF-Token",
      csrfCookie: "keel_csrf",
    });
  }
  if (method === "GET" && path === "/v1/capabilities") {
    return json(response, 200, {
      apiVersion: "v1",
      serviceVersion: "evidence",
      features: {
        "sessions.list": true,
        decisions: true,
        partials: true,
        commands: true,
        "settings.models": true,
      },
      limits: {},
    });
  }
  if (method === "GET" && path === "/v1/auth/whoami") {
    return json(response, 200, {
      tenantId: TENANT,
      account: { id: ACCOUNT, username: "owner", displayName: "Owner", kind: "human", isSuperAdmin: true, disabled: false },
      permissions: {},
    });
  }
  if (method === "GET" && path === "/v1/sessions") {
    return json(response, 200, {
      sessions: [
        {
          sessionId: SESSION,
          title: "发布审批",
          runStatus: "running",
          lastSeq: 2,
          createdAt: new Date(Date.now() - 60000).toISOString(),
          updatedAt: new Date().toISOString(),
          lastMessageAt: new Date().toISOString(),
        },
      ],
    });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/events`) {
    return json(response, 200, { events: transcript });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/decisions`) {
    journal.reads += 1;
    if (journal.openedAt === 0) journal.openedAt = Date.now();
    const open = Date.now() - journal.openedAt >= DECISION_DELAY_MS;
    if (open) journal.served += 1;
    return json(response, 200, { decisions: open ? [decisionRow()] : [] });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/run`) {
    return json(response, 200, { status: "running" });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/commands`) {
    return json(response, 200, { commands: [], truncated: false, generation: 1 });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/events/stream`) {
    response.writeHead(200, {
      "Content-Type": "text/event-stream; charset=utf-8",
      "Cache-Control": "no-store",
      Connection: "keep-alive",
      "X-Accel-Buffering": "no",
    });
    response.write(": open\n\n");
    sseClients.add(response);
    request.on("close", () => sseClients.delete(response));
    return;
  }
  return json(response, 404, { error: "not found" });
};

const server = createServer((request, response) => {
  const parsed = new URL(request.url || "/", `http://127.0.0.1:${PORT}`);
  const path = decodeURIComponent(parsed.pathname);
  const method = (request.method || "GET").toUpperCase();
  if (path.startsWith("/v1/")) {
    requests.push({ at: now(), method, path, query: parsed.search });
    return api(request, response, path, method);
  }
  let file = join(DIST, path);
  if (path.endsWith("/")) file = join(file, "index.html");
  try {
    if (!statSync(file).isFile()) throw new Error("not a file");
  } catch {
    if (!path.includes(".")) file = join(DIST, "index.html");
    else {
      response.writeHead(404, { "Content-Type": "text/plain" });
      response.end("not found");
      return;
    }
  }
  response.writeHead(200, {
    "Content-Type": mime[file.slice(file.lastIndexOf("."))] || "application/octet-stream",
    "Cache-Control": "no-store",
  });
  createReadStream(file).pipe(response);
});
await new Promise((resolveListen, reject) => {
  server.once("error", reject);
  server.listen(PORT, "127.0.0.1", resolveListen);
});
const BASE = `http://127.0.0.1:${PORT}`;

const loadPlaywright = async () => {
  if (PLAYWRIGHT.includes("/")) return import(pathToFileURL(PLAYWRIGHT).href);
  return import(PLAYWRIGHT);
};
const { chromium } = await loadPlaywright();
const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const steps = [];
const checks = [];

const capture = async (width, height, tag) => {
  // Each viewport is its own opening: the journal is empty at the open-time
  // read and opens the question afterwards, as a real parked turn does.
  journal.openedAt = 0;
  journal.reads = 0;
  journal.served = 0;
  const context = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 2 });
  const page = await context.newPage();
  const pageErrors = [];
  page.on("pageerror", (error) => pageErrors.push(String(error)));
  await page.goto(BASE, { waitUntil: "domcontentloaded" });
  // The session list is the app's first real surface after the auth probe.
  await page.getByLabel("打开会话 发布审批").first().waitFor({ timeout: 20000 });
  await page.getByLabel("打开会话 发布审批").first().click();
  await page.getByTestId("conversation-panel").first().waitFor({ timeout: 20000 });
  // The committed approve call is the state the reader sees while blocked.
  await page.getByText("approve", { exact: true }).first().waitFor({ timeout: 20000 });
  // The card itself: `ApprovalCard`'s accessibility label. The question text
  // also appears in the tool arguments, so only this label proves the card.
  const card = page.getByLabel("审批 发布 Keel 0.12.0 到生产环境？").first();
  let cardVisible = false;
  try {
    await card.waitFor({ timeout: SHOT_WAIT_MS });
    cardVisible = true;
    await card.scrollIntoViewIfNeeded().catch(() => {});
  } catch {
    /* the before state: the journal is never re-read while the turn is parked */
  }
  await page.waitForTimeout(400);
  const shot = join(SHOTS, `${LABEL}-${tag}-${width}.png`);
  await page.screenshot({ path: shot, fullPage: false });
  const state = await page.evaluate(() => document.body.innerText.slice(0, 4000));
  checks.push({
    label: LABEL,
    viewport: `${width}x${height}`,
    cardVisible,
    journalReads: journal.reads,
    screenshot: shot,
    pageErrors,
  });
  steps.push({ label: LABEL, viewport: `${width}x${height}`, state });
  await context.close();
  return shot;
};

try {
  await capture(1280, 900, "desktop");
  await capture(390, 844, "mobile");
} finally {
  await browser.close();
  for (const client of sseClients) client.end();
  server.close();
  writeFileSync(
    join(OUT, `evidence-${LABEL}.json`),
    JSON.stringify(
      {
        label: LABEL,
        dist: DIST,
        base: BASE,
        decisionDelayMs: DECISION_DELAY_MS,
        transcriptKinds: transcript.map((event) => event.kind),
        journal: { reads: journal.reads, served: journal.served },
        requests,
        checks,
        steps,
      },
      null,
      2,
    ),
  );
}
const failed = checks.some((check) => check.cardVisible !== (LABEL === "after"));
console.log(JSON.stringify({ label: LABEL, checks, journal }, null, 2));
process.exit(failed ? 1 : 0);
