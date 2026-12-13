#!/usr/bin/env node
// Browser evidence for change keel-session-freeze (issue #243).
//
// Serves one packaged `web/` build plus a stub Harness API on the same origin,
// then drives the real client with playwright-core:
//
//   frozen — the open read projects the durable lock (actor, reason, time); the
//            transcript stays scrollable, the composer is gone and the lock
//            banner names who froze it and why;
//   denied — a 409 session_frozen send during the freeze flips the same open
//            surface to read-only (the lock, never the permission face);
//   unfreeze — a lower-authority 403 keeps the readable frozen surface and
//            shows the failure inline; a same-scope unfreeze reopens the
//            composer without a reload.
//
// Usage:
//   PLAYWRIGHT_CORE=/path/to/playwright-core node web/scripts/session-freeze-evidence.mjs \
//     --dist web/dist/web/keel/Keel --label after \
//     --out openspec/changes/keel-session-freeze/evidence --port 13698
import { createReadStream, existsSync, mkdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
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
const OUT = resolve(arg("out", join(ROOT, "openspec/changes/keel-session-freeze/evidence")));
const PORT = Number(arg("port", process.env.E2E_PORT || 13698));
const CHROME = process.env.CHROME_PATH || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const PLAYWRIGHT = process.env.PLAYWRIGHT_CORE || "playwright-core";
const SESSION = "11111111-1111-4111-8111-111111111111";
const OTHER = "44444444-4444-4444-8444-444444444444";
const TENANT = "22222222-2222-4222-8222-222222222222";
const ACCOUNT = "33333333-3333-4333-8333-333333333333";
const ADMIN = "55555555-5555-4555-8555-555555555555";
const wait = (ms) => new Promise((done) => setTimeout(done, ms));

if (!existsSync(join(DIST, "index.html"))) {
  console.error(`no packaged build at ${DIST}`);
  process.exit(2);
}
const SHOTS = join(OUT, "screens");
mkdirSync(SHOTS, { recursive: true });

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

// The stub's mutable fact set: the server is authoritative for every freeze
// transition, exactly as the durable row is in production.
const state = {
  frozen: true,
  // Evidence self-check (--sabotage-permission-face): answer the session list
  // with a 403 so SessionListError renders. The denied-view assertion must then
  // FAIL, proving it can distinguish the permission face from the frozen lock.
  sabotagePermissionFace: arg("sabotage-permission-face", "") === "1",
  sabotageArmed: false,
  actor: "安全管理员",
  reason: "移交安全评审，暂停写入",
  deniedUnfreeze: false,
  requests: [],
};
const sseClients = new Set();
// One wire frame, written to every open stream. Frame shape matches
// `http.ts` `pump`: `id` is the seq, `event` is the kind, `data` is the JSON.
const emitSse = (kind, payload, seq) => {
  for (const client of sseClients) {
    client.write(`id: ${seq}\nevent: ${kind}\ndata: ${JSON.stringify(payload)}\n\n`);
  }
};
const transcript = [
  {
    seq: 1,
    kind: "user.message",
    payload: { text: "把这个会话交给安全组复核。", requestId: "req-freeze-1", delivery: "queue", timestamp: Date.now() - 30000 },
  },
  {
    seq: 2,
    kind: "assistant.message",
    payload: {
      role: "assistant",
      content: [{ type: "text", text: "已整理交接清单；历史保留，写入已锁。" }],
      inputSeqs: [1],
      stopReason: "end_turn",
      timestamp: Date.now() - 28000,
    },
  },
];
const freezeFields = () =>
  state.frozen
    ? {
        frozen: true,
        frozenAt: "2026-12-13T10:00:00.000Z",
        frozenByAccountId: ADMIN,
        frozenByDisplayName: state.actor,
        freezeReason: state.reason,
      }
    : { frozen: false };

// Every request is recorded with the status the stub actually answered and,
// for a JSON body, its stable `code`. The report must state wire truth, not
// only pixels.
let currentRequest = null;
const json = (response, status, body) => {
  if (currentRequest) {
    currentRequest.status = status;
    if (body && typeof body === "object" && typeof body.code === "string") currentRequest.code = body.code;
  }
  response.writeHead(status, { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store" });
  response.end(JSON.stringify(body));
};

const api = (request, response, path, method) => {
  currentRequest = { at: new Date().toISOString(), method, path };
  state.requests.push(currentRequest);
  if (method === "GET" && path === "/v1/auth/session") {
    return json(response, 200, {
      authenticated: true,
      mode: "session",
      bootstrapRequired: false,
      mustChangePassword: false,
      tenantId: TENANT,
      account: { id: ACCOUNT, username: "owner", displayName: "Owner", kind: "human", isSuperAdmin: false },
      sessionId: "sess-freeze-evidence",
      expiresAt: new Date(Date.now() + 3600000).toISOString(),
    });
  }
  if (method === "GET" && path === "/v1/capabilities") {
    return json(response, 200, {
      apiVersion: "v1",
      serviceVersion: "evidence",
      features: { "sessions.list": true, decisions: true, commands: true, partials: true },
      limits: {},
    });
  }
  if (method === "GET" && path === "/v1/auth/whoami") {
    return json(response, 200, {
      tenantId: TENANT,
      account: { id: ACCOUNT, username: "owner", displayName: "Owner", kind: "human", isSuperAdmin: false, disabled: false },
      // The owner holds the high-risk key at own scope: the freeze/unfreeze
      // action is offered, never an implicit tenant-wide authority.
      permissions: { "session.read": "own", "session.write": "own", "session.freeze": "own" },
    });
  }
  if (method === "GET" && path === "/v1/sessions") {
    if (state.sabotagePermissionFace && state.sabotageArmed) {
      // Evidence self-check: once armed (the session is already open), every
      // list read is a 403. The sidebar (SessionListError, session-list.tsx:403)
      // then renders the permission face while the conversation stays open with
      // its lock — both faces on the page the `denied` check inspects. The
      // check must FAIL there, which is what proves it distinguishes the two
      // faces instead of passing on a string nothing renders.
      return json(response, 403, {
        error: "session.read is not held", code: "missing_grant",
        reason: "missing_grant", requiredKey: "session.read",
      });
    }
    return json(response, 200, {
      sessions: [
        {
          sessionId: SESSION,
          title: "安全评审交接",
          runStatus: "idle",
          lastSeq: 2,
          ownerAccountId: ACCOUNT,
          createdAt: new Date(Date.now() - 120000).toISOString(),
          updatedAt: new Date().toISOString(),
          lastMessageAt: new Date().toISOString(),
          ...freezeFields(),
        },
      ],
    });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}`) {
    return json(response, 200, {
      sessionId: SESSION,
      pendingInputs: [],
      frozenRequestIds: [],
      runStatus: "idle",
      ...freezeFields(),
    });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/events`) {
    return json(response, 200, { events: transcript });
  }
  if (method === "GET" && path === `/v1/sessions/${SESSION}/decisions`) {
    return json(response, 200, { decisions: [] });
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
  if (method === "POST" && path === `/v1/sessions/${SESSION}/input`) {
    if (state.frozen) {
      return json(response, 409, { error: "session is frozen; it is read-only", code: "session_frozen" });
    }
    return json(response, 200, { created: true, seq: 3, requestId: "req-after" });
  }
  if (method === "POST" && (path === `/v1/sessions/${SESSION}/freeze` || path === `/v1/sessions/${SESSION}/unfreeze`)) {
    const freeze = path.endsWith("/freeze");
    if (!freeze && state.deniedUnfreeze) {
      // One-shot: the stub models one lower-authority attempt, so the next
      // same-scope call from the same principal succeeds (spec's recovery case).
      state.deniedUnfreeze = false;
      return json(response, 403, { error: "unfreeze requires a session.freeze scope at least as wide as the recorded lock", code: "freeze_authority_insufficient" });
    }
    state.frozen = freeze;
    if (freeze) {
      state.actor = "Owner";
      state.reason = "重新冻结";
    }
    return json(response, 200, { sessionId: SESSION, ...freezeFields(), changed: true });
  }
  return json(response, 404, { error: "not found", path });
};

const server = createServer((request, response) => {
  const parsed = new URL(request.url || "/", `http://127.0.0.1:${PORT}`);
  const path = decodeURIComponent(parsed.pathname);
  const method = (request.method || "GET").toUpperCase();
  if (path.startsWith("/v1/")) return api(request, response, path, method);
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

// A frozen transcript is longer than the viewport: the reader must be able to
// scroll it while the composer is absent.
for (let seq = 3; seq <= 24; seq += 1) {
  transcript.push(
    seq % 2 === 1
      ? { seq, kind: "user.message", payload: { text: `交接材料 ${seq}`, requestId: `req-${seq}`, delivery: "queue", timestamp: Date.now() - 20000 + seq } }
      : {
          seq,
          kind: "assistant.message",
          payload: { role: "assistant", content: [{ type: "text", text: `材料 ${seq} 已归档。` }], inputSeqs: [seq - 1], stopReason: "end_turn", timestamp: Date.now() - 19000 + seq },
        },
  );
}

const loadPlaywright = async () => {
  if (PLAYWRIGHT.includes("/")) return import(pathToFileURL(PLAYWRIGHT).href);
  return import(PLAYWRIGHT);
};
const { chromium } = await loadPlaywright();
const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const checks = [];

const typeInto = async (page, testID, text) => {
  const wrapper = page.getByTestId(testID).first();
  const inner = wrapper.locator("input, textarea, [contenteditable]").first();
  if (await inner.count()) {
    await inner.click();
    await inner.fill(text).catch(async () => {
      await inner.click();
      await page.keyboard.type(text);
    });
    return;
  }
  await wrapper.click();
  await page.keyboard.type(text);
};

const openSession = async (page) => {
  await page.goto(BASE, { waitUntil: "domcontentloaded" });
  await page.getByText("安全评审交接", { exact: true }).first().waitFor({ timeout: 20000 });
  await page.getByText("安全评审交接", { exact: true }).first().click();
  await page.getByTestId("conversation-viewport").first().waitFor({ timeout: 20000 });
  await page.waitForTimeout(500);
};

const capture = async (width, height, rawTag, scheme = "dark") => {
  const tag = scheme === "light" ? `${rawTag}-light` : rawTag;
  const context = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 2, colorScheme: scheme });
  // The app's launch appearance is stored (`dark`); a light capture is the
  // explicit light variant the acceptance asks for, so the choice is written
  // before boot exactly as Settings → 外观 writes it.
  await context.addInitScript((value) => {
    try {
      // nsh's Storage namespaces app keys under the app id; both spellings are
      // written so the launch read finds the choice whichever host prefix it uses.
      localStorage.setItem("keel:appearance", value);
      localStorage.setItem("nsh:com.fde2e.keel:keel:appearance", value);
    } catch {
      /* no storage */
    }
  }, scheme);
  const page = await context.newPage();
  const pageErrors = [];
  page.on("pageerror", (error) => pageErrors.push(String(error)));
  // Each capture starts from a readable list: sabotage is armed only after
  // this capture's session is open, so the previous viewport's arm cannot
  // leak into this one.
  state.sabotageArmed = false;
  await openSession(page);
  if (state.sabotagePermissionFace) {
    // Self-check, run on the REAL page: the conversation is already open with
    // its lock, and a live `session.frozen` frame makes the store re-read the
    // list, which now answers 403. The sidebar therefore renders the
    // permission face (SessionListError, session-list.tsx:403) while the lock
    // is still on the conversation — both faces on one screen. The `denied`
    // check below must FAIL here; that is what proves it is measuring the page
    // and not passing on a string nothing renders.
    state.sabotageArmed = true;
    emitSse("session.frozen", { at: new Date().toISOString(), actorAccountId: ACCOUNT, reason: "sabotage" }, 99);
    await page.getByTestId("session-list-error").first().waitFor({ timeout: 20000 }).catch(() => {});
    checks.push({
      label: LABEL,
      view: "denied",
      viewport: `${width}x${height}`,
      hasPermissionFace: (await page.getByTestId("session-list-error").count()) > 0,
      hasLock: (await page.getByTestId("session-frozen-banner").count()) > 0,
      hasReadOnlyBadge: (await page.getByTestId("conversation-readonly").count()) > 0,
      sabotage: true,
    });
    await context.close();
    return;
  }
  const shot = join(SHOTS, `${LABEL}-${tag}-${width}.png`);
  const bodyText = async () => page.evaluate(() => document.body.innerText.slice(0, 3000));
  const checksBefore = checks.length;

  // Wire truth first: the same origin the page talks to, so the statuses below
  // are the ones the product client receives. The session starts frozen, so
  // the first send is the 409 refusal the UI's lock stands for. The order
  // ends frozen (the UI steps below expect the lock to be in force).
  state.deniedUnfreeze = true;
  const wire = await page.evaluate(async (sessionId) => {
    const post = async (path, body) => {
      const response = await fetch(`/v1/sessions/${sessionId}/${path}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      let parsed = null;
      try { parsed = await response.json(); } catch { /* non-JSON */ }
      return { status: response.status, code: parsed?.code ?? null, frozen: parsed?.frozen ?? null };
    };
    return {
      sendDuringFreeze: await post("input", { text: "不应写入", requestId: "wire-1", delivery: "queue" }),
      unfreezeDenied: await post("unfreeze", { reason: "wire unfreeze denied" }),
      unfreeze: await post("unfreeze", { reason: "wire unfreeze ok" }),
      freeze: await post("freeze", { reason: "wire freeze" }),
    };
  }, SESSION);
  state.deniedUnfreeze = false;

  // 1) Frozen open: composer absent, lock names actor+reason, history scrolls.
  const lock = page.getByTestId("session-frozen-banner").first();
  const lockPresent = (await lock.count()) > 0;
  if (lockPresent) await lock.waitFor({ timeout: 15000 }).catch(() => {});
  const composerGone = (await page.getByTestId("composer-input").count()) === 0;
  const banner = lockPresent ? await lock.innerText() : "";
  // Scroll inside the transcript and assert new rows became readable (the
  // lock must never freeze the reader's history).
  const scrolled = await page.evaluate(() => {
    const frozenLock = document.querySelector('[data-testid="session-frozen-banner"]');
    if (!frozenLock) return true; // the before build has no lock state to scroll under
    const list = document.querySelector('[data-testid="conversation-list"]') ?? document.querySelector('[data-testid="conversation-viewport"]');
    if (!list) return false;
    const before = list.scrollTop;
    list.scrollTop = Math.max(0, list.scrollHeight - list.clientHeight - 120);
    return list.scrollTop !== before || list.scrollHeight > list.clientHeight;
  });
  await page.waitForTimeout(300);
  await page.screenshot({ path: shot, fullPage: false });
  await page.screenshot({ path: join(SHOTS, `${LABEL}-frozen-${tag}-${width}.png`), fullPage: false });
  checks.push({
    label: LABEL,
    view: "wire",
    viewport: `${width}x${height}`,
    sendDuringFreezeStatus: wire.sendDuringFreeze.status,
    sendDuringFreezeCode: wire.sendDuringFreeze.code,
    unfreezeDeniedStatus: wire.unfreezeDenied.status,
    unfreezeDeniedCode: wire.unfreezeDenied.code,
    unfreezeStatus: wire.unfreeze.status,
    unfreezeFrozen: wire.unfreeze.frozen,
    freezeStatus: wire.freeze.status,
    freezeFrozen: wire.freeze.frozen,
  });
  checks.push({ label: LABEL, view: "frozen", viewport: `${width}x${height}`, composerGone, banner, scrolled, screenshot: join(SHOTS, `${LABEL}-frozen-${tag}-${width}.png`), pageErrors: [...pageErrors] });

  // The wire sequence ended frozen (unfreeze 200 → freeze 200), so the UI
  // steps below run against the lock the wire itself wrote.
  checks.push({
    label: LABEL,
    view: "denied",
    viewport: `${width}x${height}`,
    // The permission face is `SessionListError` (session-list.tsx:403,
    // testID `session-list-error`) — the surface that actually renders the
    // store's 403 wording. It is asserted by testID, not by a string: an earlier
    // version checked `无权限读取会话`, which only session-list.tsx prints
    // (SessionListError), so the check could never fail in the conversation.
    hasPermissionFace: (await page.getByTestId("session-list-error").count()) > 0,
    hasLock: (await page.getByTestId("session-frozen-banner").count()) > 0,
    hasReadOnlyBadge: (await page.getByTestId("conversation-readonly").count()) > 0,
    body: (await bodyText()).slice(0, 600),
  });
  // 2) A frozen session is not a permission face: the store's own 403 wording
  // ("无权限读取会话（缺少 …）") must be ABSENT while the lock (a testID only the
  // frozen surface has) is PRESENT. A screenshot alone cannot catch a
  // regression that swaps the two faces, so both directions are asserted.
  // 3) Lower-authority unfreeze: inline 403 keeps the readable frozen view.
  //    The UI's own POST is read back from the request log so the JSON carries
  //    the status the product client actually received.
  state.deniedUnfreeze = true;
  const unfreeze = page.getByTestId("session-unfreeze").first();
  const beforeUITry = state.requests.length;
  if (await unfreeze.count()) {
    await unfreeze.click();
    await page.getByTestId("session-freeze-dialog").first().waitFor({ timeout: 8000 });
    await typeInto(page, "session-freeze-reason", "尝试解除");
    await page.getByTestId("session-freeze-confirm").first().click();
    await page.waitForTimeout(400);
    const uiTry = state.requests.slice(beforeUITry).filter((row) => row.path.endsWith("/unfreeze")).at(-1) ?? {};
    const inlineError = page.getByTestId("session-freeze-error").first();
    const inlineText = (await inlineError.count()) ? await inlineError.innerText() : "";
    await page.screenshot({ path: join(SHOTS, `${LABEL}-unfreeze-denied-${tag}-${width}.png`), fullPage: false });
    checks.push({ label: LABEL, view: "unfreeze-denied", viewport: `${width}x${height}`, inlineText, uiUnfreezeStatus: uiTry.status ?? null, uiUnfreezeCode: uiTry.code ?? null, frozenStillVisible: (await page.getByTestId("session-frozen-banner").count()) > 0, screenshot: join(SHOTS, `${LABEL}-unfreeze-denied-${tag}-${width}.png`) });
    await page.getByTestId("session-freeze-cancel").first().click().catch(() => {});
    await page.waitForTimeout(300);
  } else {
    checks.push({ label: LABEL, view: "unfreeze-denied", viewport: `${width}x${height}`, inlineText: "", frozenStillVisible: true, note: "unfreeze affordance absent" });
  }

  // 4) Same-scope unfreeze: the composer returns without a reload.
  state.deniedUnfreeze = false;
  const beforeUIOK = state.requests.length;
  if (await page.getByTestId("session-unfreeze").count()) {
    await page.getByTestId("session-unfreeze").first().click();
    await typeInto(page, "session-freeze-reason", "复核完成");
    await page.getByTestId("session-freeze-confirm").first().click();
    await page.getByTestId("composer-input").first().waitFor({ timeout: 8000 });
    await page.waitForTimeout(300);
    const uiOK = state.requests.slice(beforeUIOK).filter((row) => row.path.endsWith("/unfreeze")).at(-1) ?? {};
    await page.screenshot({ path: join(SHOTS, `${LABEL}-unfrozen-${tag}-${width}.png`), fullPage: false });
    checks.push({ label: LABEL, view: "unfrozen", viewport: `${width}x${height}`, composerBack: true, uiUnfreezeStatus: uiOK.status ?? null, frozenBannerGone: (await page.getByTestId("session-frozen-banner").count()) === 0, screenshot: join(SHOTS, `${LABEL}-unfrozen-${tag}-${width}.png`) });
  }
  // Restore the frozen state for the next viewport's opening.
  state.frozen = true;
  checks.splice(checksBefore, 0, { label: LABEL, view: "shot", viewport: `${width}x${height}`, screenshot: shot });

  await context.close();
};

/** The HTML report is generated from evidence-{before,after}.json only: every
 * cell below is a measured value, so the page cannot claim a face the run did
 * not observe. It also prints the screenshot inventory, because a hand-tallied
 * count disagreed with the files. */
const renderReport = () => {
  const read = (label) => JSON.parse(readFileSync(join(OUT, `evidence-${label}.json`), "utf8"));
  const reports = ["before", "after"].filter((label) => existsSync(join(OUT, `evidence-${label}.json`))).map(read);
  const yes = (value) => (value ? "True" : "False");
  const cell = (check) => {
    if (check.view === "frozen") return `composerGone=${yes(check.composerGone)}; lock=${yes(check.banner)}; scrollable=${yes(check.scrolled)}`;
    if (check.view === "denied") return `permissionFace(testID)=${yes(check.hasPermissionFace)}; lockTestID=${yes(check.hasLock)}`;
    if (check.view === "wire") {
      return `send=${check.sendDuringFreezeStatus}/${check.sendDuringFreezeCode}; unfreezeDenied=${check.unfreezeDeniedStatus}/${check.unfreezeDeniedCode}; unfreeze=${check.unfreezeStatus}; freeze=${check.freezeStatus}`;
    }
    if (check.view === "unfreeze-denied") {
      return `inline403=${yes(!!check.inlineText)}; wire=${check.uiUnfreezeStatus ?? "—"}/${check.uiUnfreezeCode ?? "—"}; frozenVisible=${yes(check.frozenStillVisible)}`;
    }
    if (check.view === "unfrozen") {
      return `composerBack=${yes(check.composerBack)}; wire=${check.uiUnfreezeStatus ?? "—"}; lockGone=${yes(check.frozenBannerGone)}`;
    }
    return check.note ?? "";
  };
  const name = (file) => file.slice(file.lastIndexOf("/") + 1);
  const shotOf = (check) => (check.screenshot ? `<a href="screens/${name(check.screenshot)}"><img src="screens/${name(check.screenshot)}" alt="${check.label} ${check.view} ${check.viewport}"></a>` : "—");
  const section = (label) => {
    const report = reports.find((row) => row.label === label);
    if (!report) return "";
    const rows = report.checks.map((check) => `<tr><td>${check.viewport}</td><td>${check.view}</td><td>${cell(check)}</td><td>${shotOf(check)}</td></tr>`).join("");
    return `<h2 id="${label}">${label}</h2><table><thead><tr><th>viewport</th><th>state</th><th>checks</th><th>screenshot</th></tr></thead><tbody>${rows}</tbody></table>`;
  };
  const inventory = reports.map((report) => {
    const shots = report.checks.filter((check) => check.screenshot);
    return `<li><code>${report.label}</code>: ${shots.length} screenshots over ${report.checks.length} checks — ${shots.map((check) => `${check.view}@${check.viewport}`).join(", ")}</li>`;
  }).join("");
  return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>keel-session-freeze · UI evidence</title>
<style>
body{background:#111;color:#eee;font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:24px}
h1{font-size:20px;margin:0 0 8px} h2{font-size:16px;margin:28px 0 8px}
table{border-collapse:collapse;width:100%} th,td{border:1px solid #333;padding:6px;vertical-align:top;text-align:left}
img{max-width:min(680px, 100%);display:block} a{color:#8cf}
p,li{color:#aaa}
</style></head><body>
<h1>keel-session-freeze — 冻结只读界面证据</h1>
<p>命令：<code>node web/scripts/session-freeze-evidence.mjs --dist &lt;packaged web build&gt; --label &lt;before|after&gt;</code>。
before = <code>4362a68c</code> 的打包 web；after = 本 change 的打包 web。截图来自真实客户端（playwright-core 驱动打包后的 Keel 页面）+ 桩 Harness API，不是手写；本页由脚本从两份 JSON 生成，不做手工计数。</p>
<ul>
<li><code>wire</code>：页面同源的真实状态码 —— 冻结期间发送 <code>409/session_frozen</code>、低权限解冻 <code>403/freeze_authority_insufficient</code>、同级解冻 <code>200</code>、重新冻结 <code>200</code> 且回包 <code>frozen=true</code>。</li>
<li><code>frozen</code>：composer 消失（<code>composerGone</code>）、锁横幅存在且文本含 actor+reason（<code>lock</code>）、历史可滚动（<code>scrollable</code>）。</li>
<li><code>denied</code>：权限面 testID <code>session-list-error</code>（<code>session-list.tsx:403</code>）必须不存在，且只读锁 testID <code>session-frozen-banner</code> 必须存在。只靠截图无法发现两个面被对调；before 的 <code>lockTestID=False</code> 正是旧版没有锁事实的证据。</li>
<li><code>unfreeze-denied</code>：低权限解冻的 403 以 action-level 文案内联显示（<code>inline403</code>），wire 状态由真实请求记录；冻结 transcript 仍可读（<code>frozenVisible</code>）。</li>
<li><code>unfrozen</code>：同级解冻（UI 的请求记录为 <code>200</code>）后 composer 回归（<code>composerBack</code>）、锁横幅消失（<code>lockGone</code>）。</li>
</ul>
<p>截图清单（由 JSON 统计）：</p><ul>${inventory}</ul>
${section("before")}
${section("after")}
</body></html>`;
};

try {
  await capture(1280, 900, "desktop");
  await capture(390, 844, "mobile");
  await capture(1280, 900, "desktop", "light");
  // Each scheme writes its own file names: light's tag is suffixed below.
} finally {
  await browser.close();
  for (const client of sseClients) client.end();
  server.close();
  // Sabotage mode is a self-check of the assertion, not evidence: it must
  // never overwrite the real report or screenshots.
  if (!state.sabotagePermissionFace) {
    writeFileSync(
      join(OUT, `evidence-${LABEL}.json`),
      JSON.stringify({ label: LABEL, dist: DIST, base: BASE, transcriptKinds: transcript.map((event) => event.kind), requests: state.requests, checks }, null, 2),
    );
  }
}
const failed = checks.some((check) => {
  if (check.view === "frozen") return !(check.composerGone && check.banner && check.scrolled);
  if (check.view === "denied") return check.hasPermissionFace || !check.hasLock;
  if (check.view === "wire") {
    // Spec expectations, not observed values: a mismatch is a real finding.
    return !(
      check.freezeStatus === 200 &&
      check.freezeFrozen === true &&
      check.sendDuringFreezeStatus === 409 &&
      check.sendDuringFreezeCode === "session_frozen" &&
      check.unfreezeDeniedStatus === 403 &&
      check.unfreezeDeniedCode === "freeze_authority_insufficient" &&
      check.unfreezeStatus === 200
    );
  }
  if (check.view === "unfreeze-denied") return !(check.inlineText && check.frozenStillVisible) || (LABEL === "after" && check.uiUnfreezeStatus !== 403);
  if (check.view === "unfrozen") return !(check.composerBack && check.frozenBannerGone) || (LABEL === "after" && check.uiUnfreezeStatus !== 200);
  return false;
});
console.log(JSON.stringify({ label: LABEL, checks }, null, 2));
// Sabotage mode: the permission face is forced onto the list, so the denied
// check is EXPECTED to fail. Exit 0 means "it failed exactly as it must".
if (state.sabotagePermissionFace) {
  const permissionFaceRendered = checks.some((check) => check.view === "denied" && check.hasPermissionFace);
  console.log(JSON.stringify({ sabotage: true, permissionFaceRendered, checkFailed: failed }));
  process.exit(permissionFaceRendered && failed ? 0 : 1);
}
if (!failed) {
  // The report is DERIVED from both JSON files: a hand-edited index.html drifts
  // from the measured facts, so it is rebuilt on every successful run.
  writeFileSync(join(OUT, "index.html"), renderReport());
}
process.exit(LABEL === "after" && failed ? 1 : 0);
