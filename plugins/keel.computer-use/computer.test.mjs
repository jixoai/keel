// Unit/integration tests for the keel.computer-use sidecar core.
//
// A local fake Omni server supplies the status/cmd/scope responses and a local
// fake stopctl wrapper exercises the emergency-stop path without a CUA install.
import assert from "node:assert/strict";
import fs from "node:fs/promises";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { spawn } from "node:child_process";
import { fileURLToPath } from "node:url";
import { test } from "node:test";

import {
  COMPUTER_ACTIONS,
  CUA_NON_ERROR_CODES,
  BridgeError,
  bridgeStatus,
  createComputerHandlers,
  dispatchCommand,
  normalizeUpstreamCode,
  readConfig,
  runStopctl,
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
    KEEL_FDE2E_PROFILE_ID: "omp-cu",
    KEEL_FDE2E_INTERNAL_TOKEN: "cu-token",
    KEEL_FDE2E_SESSION_KEY: "session-cu",
    KEEL_FDE2E_TIMEOUT_MS: "5000",
    KEEL_FDE2E_BOUND_PROFILE_ID: undefined,
    KEEL_FDE2E_CU_STOPCTL: undefined,
    KEEL_FDE2E_CU_STOP_TIMEOUT_MS: "5000",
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

async function writeStopctl(source) {
  const dir = await fs.mkdtemp(path.join(os.tmpdir(), "keel-cu-stopctl-"));
  const script = path.join(dir, "stopctl.cjs");
  await fs.writeFile(script, source, { mode: 0o755 });
  return script;
}

const STOPCTL_OK = `#!/usr/bin/env node
const fs = require("node:fs");
const args = process.argv.slice(2);
if (process.env.FAKE_ARGS_FILE) fs.writeFileSync(process.env.FAKE_ARGS_FILE, args.join(" "));
if (args[0] === "stop") {
  console.log(JSON.stringify({ step: "stop_set", epoch: 2 }));
  console.log(JSON.stringify({ result: "STOPPED_CONFIRMED", residuals: 0, stopped_at: 1 }, null, 2));
  process.exit(0);
}
if (args[0] === "status") {
  console.log(JSON.stringify({ stopped: true, epoch: 2, residuals: 0 }, null, 2));
  process.exit(0);
}
console.error("unknown command");
process.exit(2);
`;

const STOPCTL_FAIL = `#!/usr/bin/env node
console.error("permission denied");
process.exit(3);
`;

const STOPCTL_UNCONFIRMED = `#!/usr/bin/env node
console.log(JSON.stringify({ step: "stop_set", epoch: 3 }));
console.log(JSON.stringify({ result: "STOPPED_UNCONFIRMED", residuals: 2 }, null, 2));
process.exit(1);
`;

test("bind reports the CU domain and stopctl configuration", async () => {
  const fake = await startFakeOmni(() => ({
    body: { ok: true, bound: { profileId: "omp-cu" }, executor: { online: true, kind: "cu" }, totalExecutors: 1 },
  }));
  const restore = withEnv(baseEnv(fake.base));
  try {
    const result = await createComputerHandlers().bind({ config: readConfig(process.env), args: {} });
    assert.equal(result.ok, true);
    assert.equal(result.executor.kind, "cu");
    assert.equal(result.stopctlConfigured, false);
    assert.equal(fake.requests[0].headers["x-omni-internal"], "cu-token");
  } finally {
    restore();
    await fake.close();
  }
});

test("run forwards a CU command and preserves routing fields", async () => {
  const fake = await startFakeOmni(() => ({
    body: { ok: true, action: "observe.capture", verified: true, effect: "observed" },
  }));
  const restore = withEnv(baseEnv(fake.base));
  try {
    const result = await createComputerHandlers().run({
      config: readConfig(process.env),
      args: {
        action: "run",
        command: { cmd: "observe.capture", mode: "ax" },
        taskCardId: "card-cu",
        stepId: "step-cu",
      },
    });
    assert.equal(result.ok, true);
    assert.equal(result.reply.verified, true);
    assert.deepEqual(fake.requests[0].body, {
      profileId: "omp-cu",
      command: { cmd: "observe.capture", mode: "ax" },
      taskCardId: "card-cu",
      stepId: "step-cu",
    });
  } finally {
    restore();
    await fake.close();
  }
});

test("run rejects intent_run and browser commands before any request", async () => {
  const fake = await startFakeOmni(() => ({ body: { ok: true } }));
  const restore = withEnv(baseEnv(fake.base));
  try {
    const handlers = createComputerHandlers();
    for (const cmd of ["intent_run", "open", "windowList", "click"]) {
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

test("targets combines meta.capabilities with the CU scope projection", async () => {
  const fake = await startFakeOmni((request) => {
    if (request.url.startsWith("/api/cu/scope")) {
      return {
        body: {
          scopes: [{ profileId: "omp-cu", role: "user", entries: [{ kind: "bundle", locator: "bundle:com.example" }] }],
        },
      };
    }
    return {
      body: { ok: true, action: "meta.capabilities", detail: { advertised: ["observe.capture"], unproven: [] } },
    };
  });
  const restore = withEnv(baseEnv(fake.base));
  try {
    const result = await createComputerHandlers().targets({ config: readConfig(process.env), args: {} });
    assert.equal(result.ok, true);
    assert.deepEqual(result.capabilities.detail.advertised, ["observe.capture"]);
    assert.equal(result.appScope.role, "user");
    assert.equal(result.scopeError, undefined);
    assert.equal(fake.requests.length, 2);
    assert.equal(fake.requests[1].url, "/api/cu/scope?profileId=omp-cu");
  } finally {
    restore();
    await fake.close();
  }
});

test("targets keeps the capability matrix when scope is refused", async () => {
  const fake = await startFakeOmni((request) => {
    if (request.url.startsWith("/api/cu/scope")) {
      return { status: 403, body: { ok: false, code: "E_FORBIDDEN", message: "admin only" } };
    }
    return { body: { ok: true, action: "meta.capabilities", detail: {} } };
  });
  const restore = withEnv(baseEnv(fake.base));
  try {
    const result = await createComputerHandlers().targets({ config: readConfig(process.env), args: {} });
    assert.equal(result.ok, true);
    assert.equal(result.appScope, null);
    assert.equal(result.scopeError.code, "E_FORBIDDEN");
  } finally {
    restore();
    await fake.close();
  }
});

test("stop without a stopctl wrapper fails closed", async () => {
  const restore = withEnv(baseEnv("http://127.0.0.1:1"));
  try {
    await assert.rejects(
      () => createComputerHandlers().stop({ config: readConfig(process.env), args: { action: "stop" } }),
      (error) => {
        assert.equal(error.code, "E_NOT_CONFIGURED");
        assert.deepEqual(error.missing, ["KEEL_FDE2E_CU_STOPCTL"]);
        return true;
      },
    );
  } finally {
    restore();
  }
});

test("stop runs the fixed local stopctl command and reports confirmation", async () => {
  const argsFile = path.join(await fs.mkdtemp(path.join(os.tmpdir(), "keel-cu-args-")), "args.txt");
  const script = await writeStopctl(STOPCTL_OK);
  const env = baseEnv("http://127.0.0.1:1");
  env.KEEL_FDE2E_CU_STOPCTL = script;
  env.FAKE_ARGS_FILE = argsFile;
  const restore = withEnv(env);
  try {
    const result = await createComputerHandlers().stop({
      config: readConfig(process.env),
      args: { action: "stop", reason: "unexpected window" },
    });
    assert.equal(result.ok, true);
    assert.equal(result.confirmed, true);
    assert.equal(result.result, "STOPPED_CONFIRMED");
    assert.equal(result.state.residuals, 0);
    const args = await fs.readFile(argsFile, "utf8");
    assert.equal(args, "stop --reason=unexpected window --wait=0");
  } finally {
    restore();
  }
});

test("CUA non-E error codes survive and ACTION_OUTCOME_UNKNOWN is never retryable", async () => {
  assert.deepEqual([...CUA_NON_ERROR_CODES], [
    "STALE_TARGET", "GEOMETRY_CHANGED", "INPUT_REFUSED",
    "FOREGROUND_TAKEOVER_REQUIRED", "ACTION_OUTCOME_UNKNOWN", "UNSUPPORTED_CAPABILITY",
  ]);
  assert.equal(normalizeUpstreamCode("STALE_TARGET"), "STALE_TARGET");
  assert.equal(normalizeUpstreamCode("ACTION_OUTCOME_UNKNOWN"), "ACTION_OUTCOME_UNKNOWN");
  assert.equal(normalizeUpstreamCode("not-a-code"), "E_PROTOCOL");

  const stale = await startFakeOmni(() => ({
    body: { ok: false, code: "STALE_TARGET", message: "snapshot expired", retryable: false },
  }));
  const unknown = await startFakeOmni(() => ({
    body: { ok: false, code: "ACTION_OUTCOME_UNKNOWN", message: "outcome unknown", retryable: true },
  }));
  const restoreStale = withEnv(baseEnv(stale.base));
  try {
    await assert.rejects(
      () => createComputerHandlers().run({ config: readConfig(process.env), args: { action: "run", command: { cmd: "observe.ax_read" } } }),
      (error) => {
        assert.equal(error.code, "STALE_TARGET");
        assert.equal(error.retryable, false);
        return true;
      },
    );
  } finally {
    restoreStale();
    await stale.close();
  }
  const restoreUnknown = withEnv(baseEnv(unknown.base));
  try {
    await assert.rejects(
      () => createComputerHandlers().run({ config: readConfig(process.env), args: { action: "run", command: { cmd: "act.ax.click" } } }),
      (error) => {
        assert.equal(error.code, "ACTION_OUTCOME_UNKNOWN");
        assert.equal(error.retryable, false, "outcome unknown must not invite replay");
        return true;
      },
    );
  } finally {
    restoreUnknown();
    await unknown.close();
  }
});

test("an unconfirmed stop is an error, never ok:true", async () => {
  const script = await writeStopctl(STOPCTL_UNCONFIRMED);
  const env = baseEnv("http://127.0.0.1:1");
  env.KEEL_FDE2E_CU_STOPCTL = script;
  const restore = withEnv(env);
  try {
    await assert.rejects(
      () => createComputerHandlers().stop({ config: readConfig(process.env), args: { action: "stop" } }),
      (error) => {
        assert.equal(error.code, "E_STOP_UNCONFIRMED");
        assert.equal(error.retryable, false);
        assert.equal(error.detail.result, "STOPPED_UNCONFIRMED");
        assert.equal(error.detail.residuals, 2);
        assert.equal(error.detail.state.residuals, 2);
        assert.equal(error.detail.exitCode, 1);
        return true;
      },
    );
  } finally {
    restore();
  }
});

test("a stopctl exit without a receipt is E_STOP_FAILED, not unconfirmed", async () => {
  const script = await writeStopctl(STOPCTL_FAIL);
  const env = baseEnv("http://127.0.0.1:1");
  env.KEEL_FDE2E_CU_STOPCTL = script;
  const restore = withEnv(env);
  try {
    await assert.rejects(
      () => runStopctl(readConfig(process.env), "stop", ["--reason", "x", "--wait=0"]),
      (error) => {
        assert.equal(error.code, "E_STOP_FAILED");
        assert.equal(error.retryable, false);
        return true;
      },
    );
  } finally {
    restore();
  }
});

test("a failing stopctl wrapper is a typed failure", async () => {
  const script = await writeStopctl(STOPCTL_FAIL);
  const env = baseEnv("http://127.0.0.1:1");
  env.KEEL_FDE2E_CU_STOPCTL = script;
  const restore = withEnv(env);
  try {
    await assert.rejects(
      () => runStopctl(readConfig(process.env), "stop", ["--reason", "x", "--wait", "0"]),
      (error) => {
        assert.equal(error.code, "E_STOP_FAILED");
        assert.match(error.detail.stderr, /permission denied/);
        return true;
      },
    );
  } finally {
    restore();
  }
});

test("status adds the local stop state when the wrapper is configured", async () => {
  const fake = await startFakeOmni(() => ({
    body: { ok: true, bound: { profileId: "omp-cu" }, executor: { online: true, kind: "cu" } },
  }));
  const script = await writeStopctl(STOPCTL_OK);
  const env = baseEnv(fake.base);
  env.KEEL_FDE2E_CU_STOPCTL = script;
  const restore = withEnv(env);
  try {
    const result = await createComputerHandlers().status({ config: readConfig(process.env), args: {} });
    assert.equal(result.ok, true);
    assert.equal(result.stopState.stopped, true);
    assert.equal(result.stopctlConfigured, true);
  } finally {
    restore();
    await fake.close();
  }
});

test("status fails closed without the Omni configuration", async () => {
  const env = baseEnv("http://127.0.0.1:1");
  env.KEEL_FDE2E_PROFILE_ID = undefined;
  env.KEEL_FDE2E_INTERNAL_TOKEN = undefined;
  const restore = withEnv(env);
  try {
    await assert.rejects(
      () => bridgeStatus(readConfig(process.env)),
      (error) => error.code === "E_NOT_CONFIGURED",
    );
  } finally {
    restore();
  }
});

test("the real sidecar speaks JSON-RPC with the computer tool", async () => {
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
      params: { name: "computer", arguments: { action: "stop" } },
    },
  ];
  const responses = await runSidecarProcess(PLUGIN_DIR, env, frames);
  assert.equal(responses.length, 3);
  assert.equal(responses[0].result.provider.type, "tool_provider");
  assert.deepEqual(responses[1].result.tools.map((tool) => tool.name), ["computer"]);
  assert.equal(responses[2].result.isError, true);
  assert.equal(responses[2].result.structuredContent.code, "E_NOT_CONFIGURED");
  assert.deepEqual(responses[2].result.structuredContent.missing, ["KEEL_FDE2E_CU_STOPCTL"]);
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

test("COMPUTER_ACTIONS is the declared closed set", () => {
  assert.deepEqual([...COMPUTER_ACTIONS], ["bind", "status", "targets", "run", "stop"]);
});
