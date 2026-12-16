#!/usr/bin/env node
// Evidence for change keel-decision-live-client (issue #299).
//
// Serves one packaged `web/` build plus a stub Harness API on the same origin,
// then drives the REAL client with playwright:
//
//   · boot: /v1/auth/session, /v1/capabilities, /v1/auth/whoami, /v1/sessions;
//   · one session (审批直播) with an open free-text decision;
//   · GET /v1/sessions/{id}/decisions/stream serves a real
//     `decisions.snapshot` frame and named `decision.*` frames with
//     `id: <epoch>:<seq>`;
//   · POST /v1/sessions/{id}/decisions/{id}/deadline implements pause/resume/
//     extend exactly as the server does (pause keeps the durable deadline and
//     sets pausedAt; resume re-arms from the remaining time);
//   · the script drives typing, explicit pause, resume, timeout and a
//     reconnect-snapshot (new epoch + new deadline while disconnected).
//
// Every scenario is captured at 1280×900 and 390×844, dark and light. The
// script writes the screenshots plus a generated HTML report and run.json; it
// exits non-zero when a scenario's product-state assertion fails, so
// UNCOVERED cannot be papered over.
//
// Usage:
//   node web/scripts/decision-live-evidence.mjs \
//     --dist web/dist/web/keel/Keel \
//     --out openspec/changes/keel-decision-live-client/evidence
//
// Port 13697 (keel evidence range 13600–13799); the server and the browser are
// closed in `finally`.
import { createReadStream, existsSync, mkdirSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { execFileSync } from "node:child_process";

const args = process.argv.slice(2);
const arg = (name, fallback) => {
  const at = args.indexOf(`--${name}`);
  return at >= 0 && args[at + 1] ? args[at + 1] : fallback;
};
const ROOT = resolve(new URL("../..", import.meta.url).pathname);
const DIST = resolve(arg("dist", join(ROOT, "web/dist/web/keel/Keel")));
const OUT = resolve(arg("out", join(ROOT, "openspec/changes/keel-decision-live-client/evidence")));
const PORT = Number(arg("port", process.env.E2E_PORT || 13697));
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT =
  process.env.PLAYWRIGHT_CORE ||
  "/Users/admin/Development/GitHub/jixoai/open-intelligent-nsh/node_modules/playwright-core/index.mjs";
const SESSION = "44444444-4444-4444-8444-444444444444";
const TENANT = "55555555-5555-4555-8555-555555555555";
const ACCOUNT = "66666666-6666-4666-8666-666666666666";
const QUESTION = "发布窗口需要值班团队备注，确认现在发布吗？";

if (!existsSync(join(DIST, "index.html"))) {
  console.error(`no packaged build at ${DIST}`);
  process.exit(2);
}
if (!existsSync(DIST)) {
  console.error(`no build at ${DIST}`);
  process.exit(2);
}
const SHOTS = join(OUT, "screens");
mkdirSync(SHOTS, { recursive: true });

const nowIso = () => new Date().toISOString();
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

// ---- the stub server's decision state --------------------------------------
let decision = null;
/** While set, `GET /decisions` answers this stale row. The reconnect scenario
 * uses it to prove the card changed through the STREAM snapshot, not the
 * journal fallback poll. */
let journalOverride = null;
let epoch = "";
let epochGeneration = 0;
let streamSeq = 0;
let streamConnections = 0;
let pauseCalls = 0;
let resumeCalls = 0;
let deadlineCalls = [];
let sseClients = new Set();
const requests = [];

const openDecision = () => ({
  decisionId: "dec-live-1",
  sessionId: SESSION,
  requestId: "approve:run-299:evidence",
  kind: "approval.prompt",
  prompt: QUESTION,
  question: QUESTION,
  options: [
    { id: "allow", optionId: "allow", label: "立即发布", description: "进入 22:00–23:00 窗口" },
    { id: "hold", optionId: "hold", label: "暂缓", description: "保持当前版本" },
  ],
  allowFreeText: true,
  status: "open",
  createdAt: nowIso(),
  deadline: new Date(Date.now() + 120_000).toISOString(),
  paused: false,
  seq: 1,
  events: [{ seq: 1, decisionId: "dec-live-1", type: "opened", at: nowIso() }],
});

const resetDecision = () => {
  for (const client of sseClients) {
    try {
      client.end();
    } catch {
      /* already closed */
    }
  }
  sseClients = new Set();
  decision = openDecision();
  journalOverride = null;
  epochGeneration += 1;
  epoch = `epoch-${epochGeneration}`;
  streamSeq = 0;
  streamConnections = 0;
  pauseCalls = 0;
  resumeCalls = 0;
  deadlineCalls = [];
};

const decisionWire = () => {
  const { events: _events, ...wire } = decision;
  return wire;
};

const broadcast = (type) => {
  streamSeq += 1;
  // The journal sequence advances on every transition, exactly like
  // harnessext: open=1, paused=2, resumed=3... A snapshot row and the first
  // event must not share a seq, or the client's status:seq dedupe skips it.
  decision.seq += 1;
  const frame = `id: ${epoch}:${streamSeq}\nevent: decision.${type}\ndata: ${JSON.stringify({
    type,
    seq: streamSeq,
    decisionId: decision.decisionId,
    status: decision.status,
    paused: decision.paused,
    deadline: decision.deadline,
    pausedAt: decision.pausedAt,
    kind: decision.kind,
    prompt: decision.question,
    options: decision.options,
    allowFreeText: decision.allowFreeText,
    decision: decisionWire(),
  })}\n\n`;
  for (const client of sseClients) {
    try {
      client.write(frame);
    } catch {
      /* the connection is gone; a reconnect gets a snapshot */
    }
  }
};

const snapshotFrame = () =>
  `event: decisions.snapshot\ndata: ${JSON.stringify({
    decisions: [decisionWire()],
    epoch,
  })}\n\n`;

const remainingMs = () => {
  if (decision.paused) {
    return Math.max(0, Date.parse(decision.deadline) - Date.parse(decision.pausedAt));
  }
  return Math.max(0, Date.parse(decision.deadline) - Date.now());
};

const adjust = (mode, seconds, requestId) => {
  if (decision.status !== "open") return { error: 409, body: { error: "decision is already terminal" } };
  if (mode === "pause") {
    if (decision.paused) return { body: { decision: decisionWire(), duplicate: true, status: decision.status } };
    decision.paused = true;
    decision.pausedAt = nowIso();
    broadcast("paused");
  } else if (mode === "resume") {
    if (!decision.paused) return { body: { decision: decisionWire(), duplicate: true, status: decision.status } };
    const remaining = Math.max(0, Date.parse(decision.deadline) - Date.parse(decision.pausedAt));
    decision.paused = false;
    delete decision.pausedAt;
    decision.deadline = new Date(Date.now() + remaining).toISOString();
    broadcast("resumed");
  } else if (mode === "extend") {
    const remaining = remainingMs() + Math.max(0, seconds) * 1000;
    decision.deadline = new Date(Date.now() + remaining).toISOString();
    broadcast("extended");
  } else {
    return { error: 400, body: { error: "mode must be pause, resume or extend" } };
  }
  return { body: { decision: decisionWire(), duplicate: false, status: decision.status, requestId } };
};

const timeOut = () => {
  if (decision.status !== "open") return;
  decision.status = "timed_out";
  decision.paused = false;
  delete decision.pausedAt;
  broadcast("timed_out");
};

/** Change the server state while no stream is connected, then break the
 * connection: the client's reconnect must take the new epoch's snapshot. */
const reconnectWithNewSnapshot = () => {
  // Freeze the journal at the pre-reconnect state: only the new epoch's
  // snapshot can move the card to the 10-minute window.
  journalOverride = decisionWire();
  // A fixed 10-minute window after the reconnect makes the replacement state
  // visibly different from the ~2-minute window the page had before.
  decision.deadline = new Date(Date.now() + 600_000).toISOString();
  decision.paused = false;
  delete decision.pausedAt;
  decision.seq += 1;
  epochGeneration += 1;
  epoch = `epoch-${epochGeneration}`;
  streamSeq = 0;
  for (const client of sseClients) {
    try {
      // A normal end can look like an idle proxy hold to the client; destroy
      // the socket so the stream's reconnect path is exercised for real.
      client.destroy();
    } catch {
      /* already closed */
    }
  }
  sseClients = new Set();
};

const json = (response, status, body, headers = {}) => {
  response.writeHead(status, {
    "Content-Type": "application/json; charset=utf-8",
    "Cache-Control": "no-store",
    ...headers,
  });
  response.end(JSON.stringify(body));
};

const transcript = () => {
  const base = Date.now();
  return [
    {
      seq: 1,
      kind: "user.message",
      payload: {
        text: "把 0.20.0 发布到生产环境，发布前请值班团队确认。",
        requestId: "req-evidence-1",
        delivery: "queue",
        timestamp: base - 30_000,
      },
    },
    {
      seq: 2,
      kind: "assistant.message",
      payload: {
        role: "assistant",
        content: [
          { type: "text", text: "发布包已构建并签名。需要你确认发布窗口并补充值班备注。" },
          {
            type: "toolCall",
            id: "call-approve-299",
            name: "approve",
            arguments: { action: "confirm", prompt: QUESTION, timeoutMs: 120_000 },
          },
        ],
        inputSeqs: [1],
        stopReason: "tool_use",
        timestamp: base - 28_000,
      },
    },
  ];
};

const readBody = (request) =>
  new Promise((resolveBody) => {
    let raw = "";
    request.on("data", (chunk) => {
      raw += chunk;
    });
    request.on("end", () => {
      try {
        resolveBody(raw ? JSON.parse(raw) : {});
      } catch {
        resolveBody({});
      }
    });
  });

const api = async (request, response, path, method) => {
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
        "decisions.stream": true,
        "decisions.deadline": true,
        "decision.batchClarify": true,
        "decision.skip": true,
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
  // The shell's background reads: empty lists are the honest answer for a
  // single-session evidence workspace, and they keep console 404 noise out of
  // the screenshots/report.
  if (method === "GET" && path === "/v1/plugins") {
    return json(response, 200, { plugins: [], revision: 1, hooks: [] });
  }
  if (method === "GET" && path === "/v1/triggers") {
    return json(response, 200, { triggers: [] });
  }
  if (method === "GET" && path === "/v1/bots") {
    return json(response, 200, { bots: [] });
  }
  if (method === "GET" && path === "/v1/accounts") {
    return json(response, 200, { accounts: [] });
  }
  if (method === "GET" && path === "/v1/team-bots") {
    return json(response, 200, { teamBots: [] });
  }
  if (method === "GET" && path === "/v1/projects") {
    return json(response, 200, { projects: [] });
  }
  if (method === "GET" && path === "/v1/session-pins") {
    return json(response, 200, { pins: [], sortVersion: 0 });
  }
  if (method === "GET" && path === "/v1/settings/models") {
    return json(response, 200, { revision: 0, source: "deployment", document: {}, issues: [] });
  }
  if (method === "GET" && path === "/v1/identity/events") {
    response.writeHead(200, {
      "Content-Type": "text/event-stream; charset=utf-8",
      "Cache-Control": "no-store",
      Connection: "keep-alive",
      "X-Accel-Buffering": "no",
    });
    response.write("retry: 5000\n\n");
    request.on("close", () => {
      try {
        response.end();
      } catch {
        /* already closed */
      }
    });
    return;
  }
  if (method === "GET" && path === "/v1/sessions") {
    return json(response, 200, {
      sessions: [
        {
          sessionId: SESSION,
          title: "审批直播",
          runStatus: "running",
          lastSeq: 2,
          createdAt: new Date(Date.now() - 60_000).toISOString(),
          updatedAt: new Date().toISOString(),
          lastMessageAt: new Date().toISOString(),
        },
      ],
    });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}`) {
    return json(response, 200, { sessionId: SESSION, pendingInputs: [], frozen: false });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/events`) {
    return json(response, 200, { events: transcript() });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/events/stream`) {
    response.writeHead(200, {
      "Content-Type": "text/event-stream; charset=utf-8",
      "Cache-Control": "no-store",
      Connection: "keep-alive",
      "X-Accel-Buffering": "no",
    });
    response.write(": open\n\n");
    request.on("close", () => {
      try {
        response.end();
      } catch {
        /* already closed */
      }
    });
    return;
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/decisions`) {
    return json(response, 200, { decisions: journalOverride ? [journalOverride] : decision ? [decisionWire()] : [] });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/decisions/stream`) {
    streamConnections += 1;
    response.writeHead(200, {
      "Content-Type": "text/event-stream; charset=utf-8",
      "Cache-Control": "no-store",
      Connection: "keep-alive",
      "X-Accel-Buffering": "no",
    });
    response.write("retry: 2000\n\n");
    response.write(snapshotFrame());
    sseClients.add(response);
    request.on("close", () => sseClients.delete(response));
    return;
  }
  const deadlineMatch = new RegExp(`^/v1/sessions/${SESSION}/decisions/([^/]+)/deadline$`).exec(path);
  if (method === "POST" && deadlineMatch) {
    const body = await readBody(request);
    const mode = typeof body.mode === "string" ? body.mode : "";
    const seconds = typeof body.seconds === "number" ? body.seconds : 0;
    const result = adjust(mode, seconds, body.requestId);
    if (mode === "pause") pauseCalls += 1;
    if (mode === "resume") resumeCalls += 1;
    deadlineCalls.push({
      at: nowIso(),
      mode,
      seconds,
      requestId: body.requestId ?? null,
      deadline: decision.deadline,
      paused: decision.paused,
      status: decision.status,
    });
    if (result.error) return json(response, result.error, result.body);
    return json(response, 200, result.body);
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/run`) {
    return json(response, 200, { status: "running" });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/commands`) {
    return json(response, 200, { commands: [], truncated: false, generation: 1 });
  }
  return json(response, 404, { error: "not found" });
};

const server = createServer((request, response) => {
  const parsed = new URL(request.url || "/", `http://127.0.0.1:${PORT}`);
  const path = decodeURIComponent(parsed.pathname);
  const method = (request.method || "GET").toUpperCase();
  if (path.startsWith("/v1/")) {
    requests.push({ at: nowIso(), method, path, query: parsed.search });
    void api(request, response, path, method).catch((error) => {
      json(response, 500, { error: String(error) });
    });
    return;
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

const head = (() => {
  try {
    return execFileSync("git", ["rev-parse", "HEAD"], { cwd: ROOT, encoding: "utf8" }).trim();
  } catch {
    return "unknown";
  }
})();

const openSession = async (page) => {
  await page.goto(BASE, { waitUntil: "domcontentloaded" });
  await page.getByLabel("打开会话 审批直播").first().waitFor({ timeout: 20000 });
  await page.getByLabel("打开会话 审批直播").first().click();
  await page.getByTestId("conversation-panel").first().waitFor({ timeout: 20000 });
  const card = page.getByLabel(`审批 ${QUESTION}`).first();
  await card.waitFor({ timeout: 15000 });
  await page.getByText(/剩余 \d+:\d{2}/).first().waitFor({ timeout: 15000 });
  return card;
};

const badgeText = async (page) => {
  const texts = await page.getByText(/剩余 \d+:\d{2}|已暂停 · 剩余 \d+:\d{2}/).allTextContents();
  return texts[0] ?? "";
};

const waitUntil = async (predicate, timeoutMs, label) => {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  throw new Error(`${label} did not settle in ${timeoutMs}ms`);
};

const scenarios = [
  {
    id: "typing",
    title: "输入中：首个编辑暂停倒计时",
    async run(page) {
      const input = page.getByTestId("approval-prompt-input").first();
      await input.waitFor({ timeout: 10000 });
      // NSH's web input is a contenteditable shell (not an <input>): focus it
      // and type like a reader. The first keystroke is the pause trigger.
      await input.click();
      await page.keyboard.type("值班团队已知晓发布窗口，可以发布。", { delay: 25 });
      await page.getByText(/已暂停 · 剩余 \d+:\d{2}/).first().waitFor({ timeout: 10000 });
      const badge = await badgeText(page);
      return {
        badge,
        assertion: /已暂停 · 剩余 \d+:\d{2}/.test(badge) && pauseCalls >= 1 && decision.paused === true,
        facts: { pauseCalls, deadline: decision.deadline, pausedAt: decision.pausedAt },
      };
    },
  },
  {
    id: "paused",
    title: "显式暂停：按钮映射服务端 pause，审批仍可作答",
    async run(page) {
      await page.getByTestId("approval-deadline-pause").first().click();
      await page.getByText(/已暂停 · 剩余 \d+:\d{2}/).first().waitFor({ timeout: 10000 });
      const badge = await badgeText(page);
      return {
        badge,
        assertion: /已暂停 · 剩余 \d+:\d{2}/.test(badge) && pauseCalls >= 1 && decision.status === "open",
        facts: { pauseCalls, deadline: decision.deadline, paused: decision.paused },
      };
    },
  },
  {
    id: "resumed",
    title: "继续：按剩余时间重新排定 deadline 并按秒走表",
    async run(page) {
      await page.getByTestId("approval-deadline-pause").first().click();
      await page.getByText(/已暂停 · 剩余 \d+:\d{2}/).first().waitFor({ timeout: 10000 });
      const pausedDeadline = decision.deadline;
      await page.getByTestId("approval-deadline-resume").first().click();
      await page.getByText(/^剩余 \d+:\d{2}$/).first().waitFor({ timeout: 10000 });
      const badge = await badgeText(page);
      return {
        badge,
        assertion: /^剩余 \d+:\d{2}$/.test(badge) && resumeCalls >= 1 && decision.paused === false,
        facts: { pauseCalls, resumeCalls, pausedDeadline, deadline: decision.deadline },
      };
    },
  },
  {
    id: "timed_out",
    title: "超时：服务端帧到达，选项不再可用",
    async run(page) {
      timeOut();
      await page.getByText("已超时，选项不再可用。").first().waitFor({ timeout: 10000 });
      return {
        badge: "已超时",
        assertion: decision.status === "timed_out",
        facts: { status: decision.status },
      };
    },
  },
  {
    id: "reconnect",
    title: "重连快照：新 epoch 的替换状态生效",
    async run(page) {
      const before = await badgeText(page);
      reconnectWithNewSnapshot();
      try {
        // The journal is frozen at the old row: the card can only move when the
        // client reconnects and applies the new epoch's snapshot.
        await waitUntil(() => streamConnections >= 2, 10000, "stream reconnect");
        await page.getByText(/剩余 (9|10):\d{2}/).first().waitFor({ timeout: 15000 });
      } catch (error) {
        const body = await page.evaluate(() => document.body.innerText);
        throw new Error(`${error}\nBODY: ${body.slice(0, 1600)}`);
      }
      const after = await badgeText(page);
      return {
        badge: after,
        assertion: streamConnections >= 2 && after !== before && /剩余 (9|10):\d{2}/.test(after),
        facts: {
          before,
          after,
          streamConnections,
          epoch,
          deadline: decision.deadline,
        },
      };
    },
  },
];

const checks = [];
const pageFailures = [];
try {
  for (const theme of ["dark", "light"]) {
    for (const [width, height] of [
      [1280, 900],
      [390, 844],
    ]) {
      for (const scenario of scenarios) {
        resetDecision();
        const context = await browser.newContext({
          viewport: { width, height },
          deviceScaleFactor: 2,
          colorScheme: theme,
        });
        if (theme === "light") {
          await context.addInitScript(() => {
            try {
              // nsh namespaces app storage as `nsh:<app id>:<key>` (the engine
              // derives it from nsh.json's id); write the key the app's
              // restoreAppearance actually reads, plus the bare form.
              localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", "light");
              localStorage.setItem("keel:appearance", "light");
            } catch {
              /* storage denied */
            }
          });
        }
        const page = await context.newPage();
        const errors = [];
        page.on("pageerror", (error) => errors.push(`pageerror: ${error}`));
        page.on("console", (message) => {
          if (message.type() !== "error") return;
          // The reconnect scenario deliberately breaks the SSE socket; the
          // browser reports the incomplete chunk, which is the scenario's
          // precondition, not a product error.
          if (message.text().includes("ERR_INCOMPLETE_CHUNKED_ENCODING")) return;
          errors.push(`console: ${message.text()}`);
        });
        const shot = join(SHOTS, `${theme}-${width}-${scenario.id}.png`);
        try {
          await openSession(page);
          const scheme = await page.evaluate(() => {
            const panel = document.querySelector('[data-testid="conversation-panel"]');
            return {
              colorScheme: getComputedStyle(document.documentElement).colorScheme,
              panelBackground: panel ? getComputedStyle(panel).backgroundColor : "",
              stored: localStorage.getItem("keel:appearance"),
              prefixedStored: localStorage.getItem("nsh:com.fde2e.keel:keel:appearance"),
              appearanceKeys: Object.keys(localStorage).filter((key) => key.includes("appearance")),
            };
          });
          const panelRgb = (scheme.panelBackground.match(/\d+/g) ?? []).map(Number);
          const lightPanel =
            panelRgb.length >= 3 && (panelRgb[0] + panelRgb[1] + panelRgb[2]) / 3 > 160;
          const result = await scenario.run(page);
          await page.waitForTimeout(250);
          await page.screenshot({ path: shot, fullPage: false });
          checks.push({
            theme,
            width,
            height,
            scenario: scenario.id,
            title: scenario.title,
            screenshot: shot,
            scheme,
            ...result,
            pageErrors: errors,
          });
          if (!result.assertion) pageFailures.push(`${theme}/${width}/${scenario.id}: assertion failed`);
          if ((theme === "light") !== lightPanel) {
            pageFailures.push(
              `${theme}/${width}/${scenario.id}: appearance is ${scheme.panelBackground || "unreadable"} (expected ${theme})`,
            );
          }
          if (errors.length) pageFailures.push(`${theme}/${width}/${scenario.id}: ${errors.join("; ")}`);
        } catch (error) {
          pageFailures.push(`${theme}/${width}/${scenario.id}: ${String(error)}`);
          checks.push({
            theme,
            width,
            height,
            scenario: scenario.id,
            title: scenario.title,
            screenshot: null,
            assertion: false,
            pageErrors: errors,
            error: String(error),
            facts: {
              streamConnections,
              epoch,
              deadline: decision?.deadline,
              paused: decision?.paused,
              status: decision?.status,
              pauseCalls,
              resumeCalls,
            },
          });
        } finally {
          await context.close();
        }
      }
    }
  }
} finally {
  await browser.close();
  for (const client of sseClients) {
    try {
      client.end();
    } catch {
      /* already closed */
    }
  }
  server.close();
  const total = scenarios.length * 2 * 2;
  const passed = checks.filter((check) => check.assertion && check.screenshot).length;
  const facts = {
    head,
    dist: DIST,
    base: BASE,
    scenarioCount: scenarios.length,
    matrix: { widths: [1280, 390], themes: ["dark", "light"], total, passed, uncovered: total - passed },
    browser: { executable: CHROME, headless: true },
    checks,
    requests,
    pageFailures,
    generatedAt: nowIso(),
  };
  writeFileSync(join(OUT, "run.json"), JSON.stringify(facts, null, 2));
  writeFileSync(join(OUT, "report.html"), renderReport(facts));
  console.log(JSON.stringify({ head, total, passed, uncovered: total - passed, pageFailures }, null, 2));
  process.exit(pageFailures.length || passed !== total ? 1 : 0);
}

function renderReport(facts) {
  const rows = facts.checks
    .map(
      (check) => `<tr>
  <td>${check.scenario}</td>
  <td>${check.theme}</td>
  <td>${check.width}×${check.height}</td>
  <td>${check.assertion ? "PASS" : "FAIL"}</td>
  <td>${escapeHtml(check.badge ?? "")}</td>
  <td><code>${escapeHtml(JSON.stringify(check.facts ?? {}))}</code></td>
</tr>`,
    )
    .join("\n");
  const cards = facts.checks
    .map(
      (check) => `<figure>
  <img src="${relativeShot(check.screenshot)}" alt="${check.scenario} ${check.theme} ${check.width}" loading="lazy" />
  <figcaption><strong>${check.title}</strong><br />${check.theme} · ${check.width}×${check.height} · ${check.assertion ? "PASS" : "FAIL"} · <code>${check.badge ?? ""}</code></figcaption>
</figure>`,
    )
    .join("\n");
  return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>keel-decision-live-client · evidence</title>
<style>
  body { font: 14px/1.55 -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; margin: 32px auto; max-width: 1180px; color: #17181c; background: #fafafa; padding: 0 20px; }
  h1 { font-size: 24px; margin-bottom: 4px; }
  .meta { color: #5f6470; margin-bottom: 24px; }
  .banner { padding: 12px 16px; border-radius: 8px; background: ${facts.pageFailures.length ? "#fff1f0" : "#effaf3"}; border: 1px solid ${facts.pageFailures.length ? "#ffccc7" : "#b7ebc6"}; margin-bottom: 20px; }
  table { border-collapse: collapse; width: 100%; margin-bottom: 28px; background: #fff; }
  th, td { text-align: left; padding: 8px 10px; border-bottom: 1px solid #eceef2; vertical-align: top; }
  th { background: #f5f6f8; font-size: 12px; text-transform: uppercase; letter-spacing: .04em; color: #5f6470; }
  figure { margin: 0 0 24px; background: #fff; border: 1px solid #eceef2; border-radius: 10px; overflow: hidden; }
  figure img { display: block; width: 100%; height: auto; }
  figcaption { padding: 10px 14px; color: #3f4450; border-top: 1px solid #eceef2; }
  code { font-size: 12px; color: #5f6470; word-break: break-all; }
  h2 { margin-top: 30px; font-size: 18px; }
</style>
</head>
<body>
<h1>keel-decision-live-client · 产品态证据</h1>
<div class="meta">head <code>${escapeHtml(facts.head)}</code> · build <code>${escapeHtml(facts.dist)}</code> · generated ${escapeHtml(facts.generatedAt)}</div>
<div class="banner">Coverage: <strong>${facts.matrix.passed}/${facts.matrix.total}</strong> (UNCOVERED=${facts.matrix.uncovered}) · scenarios ${facts.scenarioCount} · widths 1280/390 · themes dark/light. Screenshots come from the packaged product build driven through the real client; the API is a stub serving the real wire shapes.</div>
<h2>Checks</h2>
<table>
<thead><tr><th>Scenario</th><th>Theme</th><th>Viewport</th><th>Result</th><th>Visible badge</th><th>Facts</th></tr></thead>
<tbody>
${rows}
</tbody>
</table>
<h2>Screenshots</h2>
${cards}
</body>
</html>
`;
}

function escapeHtml(value) {
  return String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function relativeShot(path) {
  if (!path) return "";
  return path.startsWith(OUT) ? path.slice(OUT.length + 1) : path;
}
