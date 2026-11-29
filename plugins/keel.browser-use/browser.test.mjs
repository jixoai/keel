// Unit/integration tests for the keel.browser-use sidecar core.
//
// No external BU process is needed: a local fake Omni HTTP server supplies the
// documented status/cmd/freeze/unfreeze responses, and the real handlers,
// config, budget and output-bound code run unchanged. One test also spawns the
// real sidecar over stdio to pin the JSON-RPC surface.
import assert from "node:assert/strict";
import http from "node:http";
import { spawn } from "node:child_process";
import { fileURLToPath } from "node:url";
import path from "node:path";
import { test } from "node:test";

import {
  BROWSER_ACTIONS,
  BridgeError,
  boundValue,
  bridgeStatus,
  browserFreeze,
  browserUnfreeze,
  commandBudgetMs,
  createBrowserHandlers,
  dispatchCommand,
  isAllowedHost,
  parseJSONObjects,
  readConfig,
  redactSecret,
} from "./bridge-core.mjs";

const PLUGIN_DIR = path.dirname(fileURLToPath(import.meta.url));

function withEnv(values) {
  const saved = new Map();
  for (const [key, value] of Object.entries(values)) {
    saved.set(key, Object.prototype.hasOwnProperty.call(process.env, key) ? process.env[key] : undefined);
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  }
  return () => {
    for (const [key, value] of saved) {
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
  };
}

function baseEnv(url) {
  return {
    KEEL_FDE2E_OMNI_URL: url,
    KEEL_FDE2E_PROFILE_ID: "omp-test",
    KEEL_FDE2E_INTERNAL_TOKEN: "test-token",
    KEEL_FDE2E_SESSION_KEY: "session-1",
    KEEL_FDE2E_TIMEOUT_MS: "5000",
    KEEL_FDE2E_ALLOW_ANY_HOST: undefined,
    KEEL_FDE2E_BOUND_PROFILE_ID: undefined,
  };
}

async function startFakeOmni(handler) {
  const requests = [];
  const server = http.createServer(async (req, res) => {
    const chunks = [];
    for await (const chunk of req) chunks.push(chunk);
    const raw = Buffer.concat(chunks).toString("utf8");
    const record = {
      method: req.method,
      url: req.url,
      headers: req.headers,
      body: raw === "" ? null : JSON.parse(raw),
    };
    requests.push(record);
    const reply = await handler(record);
    res.statusCode = reply.status ?? 200;
    res.setHeader("content-type", "application/json");
    res.end(JSON.stringify(reply.body ?? {}));
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const address = server.address();
  return {
    base: `http://127.0.0.1:${address.port}`,
    requests,
    close: () => new Promise((resolve) => server.close(resolve)),
  };
}

function assertHeader(request, name, value) {
  assert.equal(request.headers[name], value, `header ${name}`);
}

test("readConfig defaults and host policy", () => {
  const restore = withEnv({
    KEEL_FDE2E_OMNI_URL: undefined,
    KEEL_FDE2E_PROFILE_ID: undefined,
    KEEL_FDE2E_INTERNAL_TOKEN: undefined,
    KEEL_FDE2E_ALLOW_ANY_HOST: undefined,
  });
  try {
    const config = readConfig(process.env);
    assert.equal(config.omniBase, "http://127.0.0.1:8788");
    assert.equal(config.profileId, "");
    assert.equal(config.boundProfileId, "");
    assert.equal(config.timeoutMs, 30000);
    assert.equal(isAllowedHost("127.0.0.1"), true);
    assert.equal(isAllowedHost("localhost"), true);
    assert.equal(isAllowedHost("host.fde2e.com"), true);
    assert.equal(isAllowedHost("example.com"), false);
    assert.equal(isAllowedHost("example.com", true), true);
  } finally {
    restore();
  }
});

test("bind sends the documented headers and returns executor truth", async () => {
  const fake = await startFakeOmni(() => ({
    body: { ok: true, bound: { profileId: "omp-test" }, executor: { online: true, kind: "bu" }, totalExecutors: 1 },
  }));
  const restore = withEnv(baseEnv(fake.base));
  try {
    const handlers = createBrowserHandlers();
    const result = await handlers.bind({ config: readConfig(process.env), args: {} });
    assert.equal(result.ok, true);
    assert.equal(result.bound.profileId, "omp-test");
    assert.equal(result.executor.online, true);
    assert.equal(fake.requests.length, 1);
    const request = fake.requests[0];
    assert.equal(request.method, "GET");
    assert.equal(request.url, "/api/bridge/status");
    assertHeader(request, "x-omni-internal", "test-token");
    assertHeader(request, "x-omni-bound-profile", "omp-test");
    assertHeader(request, "x-omni-session", "session-1");
  } finally {
    restore();
    await fake.close();
  }
});

test("status is a read-only alias of bind", async () => {
  const fake = await startFakeOmni(() => ({ body: { ok: true, bound: { profileId: "omp-test" }, executor: null } }));
  const restore = withEnv(baseEnv(fake.base));
  try {
    const result = await createBrowserHandlers().status({
      config: readConfig(process.env),
      args: {},
    });
    assert.equal(result.ok, true);
    assert.equal(result.source, "/api/bridge/status");
    assert.equal(fake.requests.length, 1);
  } finally {
    restore();
    await fake.close();
  }
});

test("run forwards a browser command with routing fields and returns the reply", async () => {
  const fake = await startFakeOmni(() => ({
    body: { ok: true, action: "open", verified: true, url: "https://example.com" },
  }));
  const restore = withEnv(baseEnv(fake.base));
  try {
    const result = await createBrowserHandlers().run({
      config: readConfig(process.env),
      args: {
        action: "run",
        command: { cmd: "open", url: "https://example.com" },
        targetTabId: 42,
        taskCardId: "card-1",
        stepId: "step-1",
      },
    });
    assert.equal(result.ok, true);
    assert.equal(result.reply.action, "open");
    const request = fake.requests[0];
    assert.equal(request.method, "POST");
    assert.equal(request.url, "/api/cmd");
    assert.deepEqual(request.body, {
      profileId: "omp-test",
      command: { cmd: "open", url: "https://example.com" },
      taskCardId: "card-1",
      stepId: "step-1",
      targetTabId: 42,
    });
  } finally {
    restore();
    await fake.close();
  }
});

test("run rejects CU and BU-reserved commands before any request", async () => {
  const fake = await startFakeOmni(() => ({ body: { ok: true } }));
  const restore = withEnv(baseEnv(fake.base));
  try {
    const handlers = createBrowserHandlers();
    for (const cmd of ["observe.capture", "windowFocus", "mailboxSend", "intent_run"]) {
      await assert.rejects(
        () => handlers.run({ config: readConfig(process.env), args: { action: "run", command: { cmd } } }),
        (error) => error instanceof BridgeError && error.code === "E_INVALID_COMMAND",
        cmd,
      );
    }
    assert.equal(fake.requests.length, 0);
  } finally {
    restore();
    await fake.close();
  }
});

test("targets sends windowList", async () => {
  const fake = await startFakeOmni(() => ({
    body: { ok: true, windows: [{ taskId: "win-1", title: "Example" }] },
  }));
  const restore = withEnv(baseEnv(fake.base));
  try {
    const result = await createBrowserHandlers().targets({
      config: readConfig(process.env),
      args: {},
    });
    assert.equal(result.ok, true);
    assert.deepEqual(result.windows, [{ taskId: "win-1", title: "Example" }]);
    assert.deepEqual(fake.requests[0].body, { profileId: "omp-test", command: { cmd: "windowList" } });
  } finally {
    restore();
    await fake.close();
  }
});

test("stop freezes the session windows and resume unfreezes", async () => {
  const fake = await startFakeOmni((request) => {
    if (request.url === "/api/freeze") {
      return {
        body: {
          ok: true,
          freeze: { id: "freeze-1" },
          snapshot: { screenshot: { url: "/api/freezes/freeze-1/screenshot" } },
          reused: false,
          snapshotFailed: false,
        },
      };
    }
    assert.equal(request.url, "/api/unfreeze");
    return { body: { ok: true, unfrozen: true, freezeId: "freeze-1" } };
  });
  const restore = withEnv(baseEnv(fake.base));
  try {
    const handlers = createBrowserHandlers();
    const stopped = await handlers.stop({
      config: readConfig(process.env),
      args: { action: "stop", reason: "red line", windowIds: ["win-1"], note: "note" },
    });
    assert.equal(stopped.ok, true);
    assert.equal(stopped.freeze.id, "freeze-1");
    assert.deepEqual(fake.requests[0].body, {
      profileId: "omp-test",
      reason: "red line",
      sessionId: "session-1",
      windowIds: ["win-1"],
      note: "note",
    });
    const resumed = await handlers.resume({
      config: readConfig(process.env),
      args: { action: "resume", windowIds: ["win-1"] },
    });
    assert.equal(resumed.ok, true);
    assert.equal(resumed.unfrozen, true);
    assert.deepEqual(fake.requests[1].body, {
      profileId: "omp-test",
      sessionId: "session-1",
      windowIds: ["win-1"],
    });
  } finally {
    restore();
    await fake.close();
  }
});

test("stop without session or windowIds fails closed", async () => {
  const fake = await startFakeOmni(() => ({ body: { ok: true } }));
  const env = baseEnv(fake.base);
  env.KEEL_FDE2E_SESSION_KEY = undefined;
  const restore = withEnv(env);
  try {
    await assert.rejects(
      () => createBrowserHandlers().stop({ config: readConfig(process.env), args: { action: "stop", reason: "x" } }),
      (error) => error instanceof BridgeError && error.code === "E_INVALID_ARGUMENT",
    );
    assert.equal(fake.requests.length, 0);
  } finally {
    restore();
    await fake.close();
  }
});

test("missing configuration fails closed without a request", async () => {
  const fake = await startFakeOmni(() => ({ body: { ok: true } }));
  const env = baseEnv(fake.base);
  env.KEEL_FDE2E_PROFILE_ID = undefined;
  env.KEEL_FDE2E_INTERNAL_TOKEN = undefined;
  const restore = withEnv(env);
  try {
    await assert.rejects(
      () => bridgeStatus(readConfig(process.env)),
      (error) => {
        assert.equal(error.code, "E_NOT_CONFIGURED");
        assert.deepEqual(error.missing, ["KEEL_FDE2E_PROFILE_ID", "KEEL_FDE2E_INTERNAL_TOKEN"]);
        return true;
      },
    );
    assert.equal(fake.requests.length, 0);
  } finally {
    restore();
    await fake.close();
  }
});

test("a custom host is refused before the token is sent", async () => {
  const restore = withEnv({
    ...baseEnv("http://example.com:8788"),
    KEEL_FDE2E_ALLOW_ANY_HOST: undefined,
  });
  try {
    const config = readConfig(process.env);
    await assert.rejects(
      () => bridgeStatus(config),
      (error) => error instanceof BridgeError && error.code === "E_POLICY",
    );
  } finally {
    restore();
  }
});

test("upstream failure codes are preserved", async () => {
  const fake = await startFakeOmni(() => ({
    status: 200,
    body: { ok: false, code: "E_OWNERSHIP_DENIED", message: "human denied", retryable: false },
  }));
  const restore = withEnv(baseEnv(fake.base));
  try {
    await assert.rejects(
      () => dispatchCommand(readConfig(process.env), "browser", { cmd: "click" }),
      (error) => error.code === "E_OWNERSHIP_DENIED" && error.message === "human denied",
    );
  } finally {
    restore();
    await fake.close();
  }
});

test("image and oversized strings are bounded", () => {
  const image = "A".repeat(5000);
  const text = "word-".repeat(8000);
  const bounded = boundValue({ image, dataBase64: image, text, nested: [{ text }] });
  assert.equal(bounded.image.elided, true);
  assert.equal(bounded.image.bytes, 5000);
  assert.equal(bounded.dataBase64.elided, true);
  assert.match(bounded.text, /truncated/);
  assert.match(bounded.nested[0].text, /truncated/);
});

test("parseJSONObjects keeps a pretty-printed final receipt", () => {
  const stdout = [
    '{"step":"stop_set","epoch":2}',
    '{"step":"orphan_cancel_receipt","intent":1}',
    JSON.stringify({ result: "STOPPED_CONFIRMED", residuals: 0 }, null, 2),
  ].join("\n");
  const objects = parseJSONObjects(stdout);
  assert.equal(objects.length, 3);
  assert.equal(objects[2].result, "STOPPED_CONFIRMED");
});

test("command budgets follow the Omni waiting lines", () => {
  const config = { timeoutMs: 30000 };
  assert.equal(commandBudgetMs(config, { cmd: "open" }), 32000);
  assert.equal(commandBudgetMs(config, { cmd: "batch" }), 305000);
  assert.equal(commandBudgetMs(config, { cmd: "batch", timeoutMs: 2000 }), 32000);
  assert.equal(commandBudgetMs(config, { cmd: "waitNotifications", timeout: 15000 }), 32000);
  assert.equal(commandBudgetMs(config, { cmd: "waitNotifications", timeout: 30000 }), 40000);
});

test("freeze and unfreeze reject failures without faking success", async () => {
  const fake = await startFakeOmni(() => ({
    status: 200,
    body: { ok: false, code: "E_NO_TARGET", message: "no target" },
  }));
  const restore = withEnv(baseEnv(fake.base));
  try {
    await assert.rejects(
      () => browserFreeze(readConfig(process.env), { reason: "x", windowIds: ["w"] }),
      (error) => error.code === "E_NO_TARGET",
    );
    await assert.rejects(
      () => browserUnfreeze(readConfig(process.env), { windowIds: ["w"] }),
      (error) => error.code === "E_NO_TARGET",
    );
  } finally {
    restore();
    await fake.close();
  }
});

test("the real sidecar speaks JSON-RPC and fails closed unconfigured", async () => {
  const env = {
    ...process.env,
    KEEL_FDE2E_PROFILE_ID: "",
    KEEL_FDE2E_INTERNAL_TOKEN: "",
    KEEL_FDE2E_OMNI_URL: "http://127.0.0.1:8788",
  };
  delete env.KEEL_FDE2E_PROFILE_ID;
  delete env.KEEL_FDE2E_INTERNAL_TOKEN;
  const frames = [
    { jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2026-11-07" } },
    { jsonrpc: "2.0", id: 2, method: "tools/list" },
    {
      jsonrpc: "2.0",
      id: 3,
      method: "tools/call",
      params: { name: "browser", arguments: { action: "bind" } },
    },
  ];
  const responses = await runSidecarProcess(PLUGIN_DIR, env, frames);
  assert.equal(responses.length, 3);
  assert.equal(responses[0].result.provider.type, "tool_provider");
  assert.deepEqual(responses[1].result.tools.map((tool) => tool.name), ["browser"]);
  assert.equal(responses[2].result.isError, true);
  assert.equal(responses[2].result.structuredContent.code, "E_NOT_CONFIGURED");
});

function runSidecarProcess(cwd, env, frames) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, ["sidecar.mjs"], {
      cwd,
      env,
      stdio: ["pipe", "pipe", "pipe"],
    });
    let stdout = "";
    let stderr = "";
    child.stdout.setEncoding("utf8");
    child.stderr.setEncoding("utf8");
    child.stdout.on("data", (chunk) => {
      stdout += chunk;
    });
    child.stderr.on("data", (chunk) => {
      stderr += chunk;
    });
    child.on("error", reject);
    child.on("exit", (code) => {
      const lines = stdout.split(/\r?\n/).filter((line) => line.trim() !== "");
      try {
        assert.equal(code, 0, `sidecar exited ${code}; stderr=${stderr}`);
        resolve(lines.map((line) => JSON.parse(line)));
      } catch (error) {
        reject(error);
      }
    });
    for (const frame of frames) child.stdin.write(`${JSON.stringify(frame)}\n`);
    child.stdin.end();
  });
}

test("a token echoed by an upstream result is redacted", () => {
  const redacted = redactSecret({ message: "echo test-token", nested: ["test-token"] }, "test-token");
  assert.equal(redacted.message, "echo [redacted]");
  assert.equal(redacted.nested[0], "[redacted]");
  assert.equal(redactSecret("short", "short"), "short");
});

test("BROWSER_ACTIONS is the declared closed set", () => {
  assert.deepEqual([...BROWSER_ACTIONS], ["bind", "status", "targets", "run", "stop", "resume"]);
});
