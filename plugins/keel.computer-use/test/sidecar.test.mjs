// keel.computer-use sidecar: protocol + CU bridge behaviour.
// Every test uses the fake CLI fixture; nothing here touches a desktop.

import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";

import { FAKE_CU, startSidecar, tempDir } from "./helpers/harness.mjs";

// The CU child only inherits the process basics, so the fake CLI's own
// switches must be allowlisted explicitly -- the same mechanism a real
// deployment uses for (say) CU_RUNS_ROOT. This is also the test that proves
// the allowlist is honored.
const FAKE_ALLOW =
  "FAKE_CU_MODE,FAKE_CU_ECHO,FAKE_CU_ENV_DUMP,FAKE_CU_SIZE,FAKE_CU_SLEEP_MS,FAKE_CU_EXIT,FAKE_CU_STDERR," +
  "FAKE_CU_READONLY_MODE,FAKE_CU_STATUS,FAKE_CU_GRANT_SHOW,FAKE_CU_GRANT_REQUESTS,FAKE_CU_GRANT_APPS,FAKE_CU_DETAIL";

function baseEnv(extra = {}) {
  return {
    KEEL_CU_BIN: process.execPath,
    KEEL_CU_ARGS: JSON.stringify([FAKE_CU]),
    KEEL_CU_ENV_ALLOW: FAKE_ALLOW,
    ...extra,
  };
}

// runOne sends one tools/call and closes stdin, returning the JSON-RPC frame
// plus the sidecar's exit status. Every call gets its own process so a test
// cannot inherit a previous test's in-process queue.
async function runOne({ env = {}, name, args, callId = 7 }) {
  const sidecar = startSidecar({ env: baseEnv(env) });
  await sidecar.request("initialize", { protocolVersion: "2026-11-07" }, 1);
  const frame = await sidecar.request("tools/call", { name, arguments: args }, callId);
  const exit = await sidecar.closeStdin();
  return { frame, exit, stderr: sidecar.stderrLines };
}

function assertJsonRpcError(frame, code) {
  assert.equal(frame.jsonrpc, "2.0");
  assert.ok(frame.error, `expected a JSON-RPC error, got: ${JSON.stringify(frame)}`);
  assert.equal(frame.error.code, code);
}

// --- handshake and catalogue ------------------------------------------------

test("initialize advertises the tool_provider contract the Keel gateway validates", async () => {
  const sidecar = startSidecar({ env: baseEnv() });
  const frame = await sidecar.request("initialize", { protocolVersion: "2026-11-07" }, 1);
  const result = frame.result;
  assert.equal(result.protocolVersion, "2026-11-07");
  assert.deepEqual(result.capabilities, { tools: { listChanged: false } });
  assert.equal(result.provider.type, "tool_provider");
  assert.equal(result.serverInfo.name, "keel-computer-use-sidecar");
  assert.equal(result.serverInfo.version, "1.0.0");
  assert.match(result.instructions, /verified/);
  await sidecar.closeStdin();
});

test("tools/list exposes the command tool plus the three read-only probes", async () => {
  const sidecar = startSidecar({ env: baseEnv() });
  await sidecar.request("initialize", {}, 1);
  const frame = await sidecar.request("tools/list", undefined, 2);
  const names = frame.result.tools.map((tool) => tool.name);
  assert.deepEqual(names, ["computer_use", "computer_capabilities", "computer_status", "computer_grant"]);

  const use = frame.result.tools[0];
  assert.equal(use.inputSchema.type, "object");
  assert.deepEqual(use.inputSchema.required, ["command"]);
  assert.equal(use.inputSchema.additionalProperties, false);
  // The command object itself is opaque: the sidecar must not copy the CU
  // command union into a second schema.
  assert.equal(use.inputSchema.properties.command.type, "object");
  assert.equal(use.inputSchema.properties.command.additionalProperties, true);
  assert.equal(typeof use.inputSchema.properties.command.properties, "undefined");
  assert.equal(use.inputSchema.properties.timeoutMs.maximum, 300_000);
  assert.equal(use.inputSchema.properties.timeoutMs.minimum, 1);

  const caps = frame.result.tools[1];
  assert.deepEqual(caps.inputSchema.properties, {});

  // Read-only probes take no free-form input: `status` is argument-free and
  // `grant` only accepts a closed resource set, so neither can become an
  // arbitrary `fde2e-cu` invocation.
  const status = frame.result.tools[2];
  assert.deepEqual(status.inputSchema.properties, {});
  const grant = frame.result.tools[3];
  assert.deepEqual(grant.inputSchema.required, ["resource"]);
  assert.deepEqual(grant.inputSchema.properties.resource.enum, ["show", "requests", "apps"]);
  assert.equal(grant.inputSchema.additionalProperties, false);
  await sidecar.closeStdin();
});

test("ping answers without touching the CU CLI", async () => {
  const sidecar = startSidecar({ env: { KEEL_CU_BIN: "/nonexistent/fde2e-cu" } });
  await sidecar.request("initialize", {}, 1);
  const frame = await sidecar.request("ping", undefined, 2);
  assert.equal(frame.result.pong, true);
  assert.equal(frame.result.plugin, "keel.computer-use");
  await sidecar.closeStdin();
});

test("unknown method and unknown tool are JSON-RPC errors, not silent no-ops", async () => {
  const sidecar = startSidecar({ env: baseEnv() });
  await sidecar.request("initialize", {}, 1);
  assertJsonRpcError(await sidecar.request("resources/list", {}, 2), -32601);
  assertJsonRpcError(await sidecar.request("tools/call", { name: "shell_exec", arguments: {} }, 3), -32602);
  assertJsonRpcError(await sidecar.request("tools/call", {}, 4), -32602);
  await sidecar.closeStdin();
});

// --- the transparent success path ------------------------------------------

test("a successful receipt is returned verbatim in structuredContent", async () => {
  const { frame, exit } = await runOne({
    name: "computer_use",
    args: { command: { name: "observe.capture", mode: "vision" } },
  });
  assert.equal(exit.code, 0, "stdin EOF must exit 0");
  const reply = frame.result.structuredContent;
  assert.equal(reply.id, "exec-fake01");
  assert.equal(reply.protocol, "computer-adapter/0.1");
  assert.equal(reply.ok, true);
  assert.equal(reply.action, "observe.capture");
  // The core said verified:false / unverifiable; the bridge must not upgrade it.
  assert.equal(reply.verified, false);
  assert.equal(reply.effect, "unverifiable");
  assert.deepEqual(reply.disposition, { delivery: "delivered_unverified", retry: "unsafe" });
  assert.equal(frame.result.isError, undefined);

  // Screenshots stay paths, never inline bytes.
  assert.equal(reply.capture.image.path, "/tmp/fake-runs/exec-fake01/shot.png");
  assert.equal(reply.capture.image.width_px, 1280);

  // The model-facing text is the same envelope, not a re-description.
  const text = JSON.parse(frame.result.content[0].text);
  assert.deepEqual(text, reply);
});

test("the command object reaches the CLI as one JSON document on stdin", async () => {
  const dir = tempDir();
  const echo = path.join(dir, "stdin.json");
  const { frame, exit } = await runOne({
    env: { FAKE_CU_ECHO: echo },
    name: "computer_use",
    args: {
      command: {
        name: "act.vision.click",
        point: { snapshot_id: "snap-1", space: "screen", x: 128.5, y: 64 },
        delivery: "background",
      },
      timeoutMs: 5_000,
    },
  });
  assert.equal(exit.code, 0);
  assert.equal(frame.result.structuredContent.action, "act.vision.click");

  const written = fs.readFileSync(echo, "utf8");
  // Exactly one document, one trailing newline, no shell quoting artifacts.
  assert.equal(written, `${JSON.stringify({ name: "act.vision.click", point: { snapshot_id: "snap-1", space: "screen", x: 128.5, y: 64 }, delivery: "background" })}\n`);
  // `timeoutMs` is a bridge parameter, not part of the CU command.
  assert.equal(JSON.parse(written).timeoutMs, undefined);
  assert.equal(written.includes("timeoutMs"), false);
});

test("computer_capabilities runs meta.capabilities with no caller arguments", async () => {
  const dir = tempDir();
  const echo = path.join(dir, "stdin.json");
  const { frame, exit } = await runOne({
    env: { FAKE_CU_ECHO: echo },
    name: "computer_capabilities",
    args: {},
    callId: 11,
  });
  assert.equal(exit.code, 0);
  assert.equal(frame.result.structuredContent.action, "meta.capabilities");
  assert.equal(fs.readFileSync(echo, "utf8"), '{"name":"meta.capabilities"}\n');
});

// --- structured failure pass-through ---------------------------------------

test("ok:false is a tool error with the CU envelope intact (exit 1 is not re-judged)", async () => {
  const { frame, exit } = await runOne({
    env: { FAKE_CU_MODE: "fail" },
    name: "computer_use",
    args: { command: { name: "act.vision.click", point: { snapshot_id: "snap-1", space: "screen", x: 10, y: 10 } } },
  });
  assert.equal(exit.code, 0, "the sidecar itself exits 0; the failure is in the receipt");
  assert.equal(frame.result.isError, true);
  const reply = frame.result.structuredContent;
  // The bridge invents nothing: no `source`, no rewritten code, no changed retry.
  assert.equal(reply.source, undefined);
  assert.equal(reply.code, "E_STOPPED");
  assert.equal(reply.ok, false);
  assert.equal(reply.action, "act.vision.click");
  assert.equal(reply.retryable, false);
  assert.deepEqual(reply.disposition, { delivery: "not_delivered", retry: "safe" });
  assert.deepEqual(reply.detail, { intent: "intent-fake" });
});

test("a permission refusal is the core's receipt, never re-labelled as a bridge failure", async () => {
  // TCC/AX denial is the execution core's judgement. The bridge must return the
  // receipt verbatim and must NOT invent `source`, upgrade `retryable`, or turn
  // it into a retryable transport error.
  const { frame, exit } = await runOne({
    env: { FAKE_CU_MODE: "denied" },
    name: "computer_use",
    args: { command: { name: "observe.capture", mode: "vision" } },
  });
  assert.equal(exit.code, 0);
  assert.equal(frame.result.isError, true);
  const reply = frame.result.structuredContent;
  assert.equal(reply.source, undefined);
  assert.equal(reply.code, "E_PERMISSION_MISSING");
  assert.equal(reply.ok, false);
  assert.equal(reply.action, "observe.capture");
  assert.equal(reply.retryable, false, "a denied action must not invite a blind retry");
  assert.deepEqual(reply.disposition, { delivery: "not_delivered", retry: "safe" });
  assert.deepEqual(reply.detail, { permission: "screen-recording" });
});

test("multi-line pretty-printed receipts are parsed, not treated as garbage", async () => {
  const { frame } = await runOne({
    env: { FAKE_CU_MODE: "multiline-fail" },
    name: "computer_use",
    args: { command: { name: "observe.capture", mode: "ax" } },
  });
  assert.equal(frame.result.isError, true);
  const reply = frame.result.structuredContent;
  assert.equal(reply.code, "E_PERMISSION_MISSING");
  assert.match(reply.message, /TCC 屏幕录制未授权/);
  assert.deepEqual(reply.detail, { permission: "screen-recording" });
});

test("an unrelated banner around the receipt does not hide it", async () => {
  // A CU CLI can be wrapped by a launcher that prints a line first; the
  // bridge extracts the outermost JSON object rather than failing the call.
  const dir = tempDir();
  const wrapper = path.join(dir, "wrap-cu.mjs");
  fs.writeFileSync(
    wrapper,
    `#!/usr/bin/env node\nprocess.stdin.resume();\nprocess.stdin.on("end", () => {\n  process.stdout.write("notice: about to run\\n");\n  process.stdout.write(JSON.stringify({ id: "exec-wrapped", protocol: "computer-adapter/0.1", ok: true, action: "meta.wait", verified: null }) + "\\n");\n  process.stdout.write("notice: done\\n");\n});\n`,
  );
  fs.chmodSync(wrapper, 0o755);
  const { frame } = await runOne({
    env: { KEEL_CU_BIN: process.execPath, KEEL_CU_ARGS: JSON.stringify([wrapper]), KEEL_CU_ENV_ALLOW: "" },
    name: "computer_use",
    args: { command: { name: "meta.wait", seconds: 0.1 } },
  });
  assert.equal(frame.result.isError, undefined);
  assert.equal(frame.result.structuredContent.id, "exec-wrapped");
});

// --- bridge failures -------------------------------------------------------

test("a non-zero exit without a receipt becomes E_BRIDGE_EXIT with bounded stderr", async () => {
  const { frame } = await runOne({
    env: { FAKE_CU_MODE: "exit-nonzero", FAKE_CU_STDERR: "x".repeat(20_000) },
    name: "computer_use",
    args: { command: { name: "observe.capture", mode: "vision" } },
  });
  assert.equal(frame.result.isError, true);
  const reply = frame.result.structuredContent;
  assert.equal(reply.code, "E_BRIDGE_EXIT");
  assert.equal(reply.ok, false);
  assert.equal(reply.source, "keel.computer-use-bridge");
  assert.equal(reply.retryable, false);
  assert.equal(reply.detail.exitCode, 3);
  assert.match(reply.detail.stderr, /engine import failed/);
  // Bounded tail, never the whole 20k.
  assert.ok(reply.detail.stderr.length <= 4_096, `stderr tail was ${reply.detail.stderr.length} chars`);
});

test("non-JSON stdout is E_BRIDGE_INVALID_OUTPUT, not a fabricated success", async () => {
  const { frame } = await runOne({
    env: { FAKE_CU_MODE: "garbage" },
    name: "computer_use",
    args: { command: { name: "meta.capabilities" } },
  });
  assert.equal(frame.result.isError, true);
  const reply = frame.result.structuredContent;
  assert.equal(reply.code, "E_BRIDGE_INVALID_OUTPUT");
  assert.equal(reply.source, "keel.computer-use-bridge");
  assert.match(reply.detail.stdoutHead, /Traceback/);
});

test("JSON that is not an ActionReply is rejected instead of guessed", async () => {
  const dir = tempDir();
  const fake = path.join(dir, "not-a-receipt.mjs");
  fs.writeFileSync(
    fake,
    `#!/usr/bin/env node\nprocess.stdin.resume();\nprocess.stdin.on("end", () => {\n  process.stdout.write(JSON.stringify({ status: "fine", data: [] }) + "\\n");\n});\n`,
  );
  fs.chmodSync(fake, 0o755);
  const { frame } = await runOne({
    env: { KEEL_CU_BIN: process.execPath, KEEL_CU_ARGS: JSON.stringify([fake]), KEEL_CU_ENV_ALLOW: "" },
    name: "computer_use",
    args: { command: { name: "meta.capabilities" } },
  });
  assert.equal(frame.result.structuredContent.code, "E_BRIDGE_INVALID_OUTPUT");
  assert.match(frame.result.structuredContent.detail.parseReason, /not an ActionReply/);
});

test("stdout over the byte ceiling kills the process and returns E_BRIDGE_OUTPUT_LIMIT", async () => {
  const { frame } = await runOne({
    env: {
      FAKE_CU_MODE: "huge",
      FAKE_CU_SIZE: String(8 * 1024 * 1024),
      KEEL_CU_MAX_OUTPUT_BYTES: "65536",
    },
    name: "computer_use",
    args: { command: { name: "observe.capture", mode: "vision" } },
  });
  assert.equal(frame.result.isError, true);
  const reply = frame.result.structuredContent;
  assert.equal(reply.code, "E_BRIDGE_OUTPUT_LIMIT");
  assert.equal(reply.source, "keel.computer-use-bridge");
  assert.equal(reply.detail.maxOutputBytes, 65_536);
  assert.ok(reply.detail.stdoutBytes > 65_536);
  assert.equal(reply.retryable, false);
});

test("a slow CLI is killed on the deadline and returns a non-retryable E_TIMEOUT", async () => {
  const started = Date.now();
  const { frame, exit } = await runOne({
    env: { FAKE_CU_MODE: "slow", FAKE_CU_SLEEP_MS: "30000" },
    name: "computer_use",
    args: { command: { name: "observe.capture", mode: "vision" }, timeoutMs: 400 },
  });
  const elapsed = Date.now() - started;
  assert.equal(exit.code, 0);
  const reply = frame.result.structuredContent;
  assert.equal(reply.code, "E_TIMEOUT");
  assert.equal(reply.ok, false);
  assert.equal(reply.retryable, false, "E_TIMEOUT must never invite a blind replay");
  assert.equal(reply.source, "keel.computer-use-bridge");
  assert.deepEqual(reply.disposition, { delivery: "delivery_uncertain", retry: "unsafe" });
  assert.equal(reply.detail.timeoutMs, 400);
  assert.ok(elapsed < 5_000, `the deadline must not wait for the child; took ${elapsed}ms`);
});

test("timeoutMs above the ceiling is clamped to 300s (never honored as-is)", async () => {
  // Asking for 10 million ms must not buy a longer wait: the sidecar clamps to
  // the 300s ceiling and logs it. The call is then cancelled, which both proves
  // the clamp happened and exercises request cancellation.
  const sidecar = startSidecar({ env: baseEnv({ FAKE_CU_MODE: "slow", FAKE_CU_SLEEP_MS: "600000" }) });
  await sidecar.request("initialize", {}, 1);
  const call = sidecar.request(
    "tools/call",
    { name: "computer_use", arguments: { command: { name: "meta.wait", seconds: 1 }, timeoutMs: 10_000_000 } },
    2,
  );
  while (!sidecar.stderrLines.some((line) => line.includes("exceeds the 300000ms ceiling"))) {
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  sidecar.notify("notifications/cancelled", { requestId: 2 });
  const frame = await call;
  const exit = await sidecar.closeStdin();
  assert.equal(exit.code, 0);
  assert.equal(frame.result.structuredContent.code, "E_BRIDGE_CANCELED");
  assert.ok(sidecar.stderrLines.some((line) => line.includes("timeoutMs 10000000 exceeds the 300000ms ceiling; clamped")));
});

test("a missing CLI is a structured E_BRIDGE_SPAWN with the attempted argv", async () => {
  const sidecar = startSidecar({ env: { KEEL_CU_BIN: "/definitely/not/here/fde2e-cu" } });
  await sidecar.request("initialize", {}, 1);
  const frame = await sidecar.request(
    "tools/call",
    { name: "computer_use", arguments: { command: { name: "meta.capabilities" } } },
    2,
  );
  await sidecar.closeStdin();
  assert.equal(frame.result.isError, true);
  const reply = frame.result.structuredContent;
  assert.equal(reply.code, "E_BRIDGE_SPAWN");
  assert.equal(reply.source, "keel.computer-use-bridge");
  assert.equal(reply.detail.bin, "/definitely/not/here/fde2e-cu");
  assert.deepEqual(reply.detail.argv, ["/definitely/not/here/fde2e-cu", "exec", "-"]);
  assert.equal(reply.retryable, false);
});

// --- argument validation ---------------------------------------------------

test("argument validation is the bridge's own 32602, never the CU core's", async () => {
  const sidecar = startSidecar({ env: baseEnv() });
  await sidecar.request("initialize", {}, 1);
  assertJsonRpcError(await sidecar.request("tools/call", { name: "computer_use", arguments: {} }, 2), -32602);
  assertJsonRpcError(
    await sidecar.request("tools/call", { name: "computer_use", arguments: { command: "observe.capture" } }, 3),
    -32602,
  );
  assertJsonRpcError(
    await sidecar.request("tools/call", { name: "computer_use", arguments: { command: { name: "meta.wait" }, shell: "rm -rf /" } }, 4),
    -32602,
  );
  assertJsonRpcError(
    await sidecar.request("tools/call", { name: "computer_use", arguments: { command: { name: "meta.wait" }, timeoutMs: 0 } }, 5),
    -32602,
  );
  assertJsonRpcError(
    await sidecar.request("tools/call", { name: "computer_use", arguments: { command: { name: "meta.wait" }, timeoutMs: 1.5 } }, 6),
    -32602,
  );
  assertJsonRpcError(
    await sidecar.request("tools/call", { name: "computer_capabilities", arguments: { command: { name: "x" } } }, 7),
    -32602,
  );
  await sidecar.closeStdin();
});

// --- process hygiene -------------------------------------------------------

test("the CU child receives only the process basics, never the host environment", async () => {
  const dir = tempDir();
  const dump = path.join(dir, "env.json");
  const secretName = "KEEL_TEST_HOST_SECRET";
  const { frame } = await runOne({
    env: {
      [secretName]: "super-secret-value",
      KEEL_PLUGIN_ID: "keel.computer-use",
      DATABASE_URL: "postgres://user:password@host/db",
      FAKE_CU_ENV_DUMP: dump,
    },
    name: "computer_use",
    args: { command: { name: "meta.capabilities" } },
  });
  assert.equal(frame.result.structuredContent.ok, true);
  const childEnv = JSON.parse(fs.readFileSync(dump, "utf8"));
  assert.equal(childEnv[secretName], undefined, "a host secret must not reach the CU child");
  assert.equal(childEnv.DATABASE_URL, undefined, "a host database URL must not reach the CU child");
  assert.equal(childEnv.KEEL_PLUGIN_ID, undefined, "host identity is forwarded by the host, not by this bridge");
  assert.equal(childEnv.PATH !== undefined, true, "PATH is required to resolve the CLI");
  // The allowlisted name is passed through; its value came from the host.
  assert.equal(childEnv.FAKE_CU_ENV_DUMP, dump);
  // KEEL_* identity is host-injected; the bridge does not echo it by default.
  assert.equal(childEnv.KEEL_PLUGIN_ID, undefined);
});

test("a bad KEEL_CU_ARGS degrades to a structured spawn failure, not a crash", async () => {
  const sidecar = startSidecar({ env: { KEEL_CU_ARGS: "not-json" } });
  const init = await sidecar.request("initialize", {}, 1);
  assert.equal(init.result.protocolVersion, "2026-11-07");
  const frame = await sidecar.request("tools/call", { name: "computer_capabilities", arguments: {} }, 2);
  const exit = await sidecar.closeStdin();
  assert.equal(exit.code, 0);
  assert.equal(frame.result.structuredContent.code, "E_BRIDGE_SPAWN");
  assert.match(frame.result.structuredContent.detail.configurationError, /KEEL_CU_ARGS/);
});

test("stdout carries protocol frames only; diagnostics go to stderr", async () => {
  const { frame, stderr } = await runOne({
    name: "computer_use",
    args: { command: { name: "meta.capabilities" } },
  });
  assert.deepEqual(Object.keys(frame).sort(), ["id", "jsonrpc", "result"]);
  assert.ok(stderr.some((line) => line.includes("ready: bin=")), "the ready line belongs on stderr");
});

test("stdin EOF exits 0", async () => {
  const sidecar = startSidecar({ env: baseEnv() });
  await sidecar.request("initialize", {}, 1);
  const exit = await sidecar.closeStdin();
  assert.equal(exit.code, 0);
  assert.equal(exit.signal, null);
});

test("close notification exits 0 without waiting for the host's teardown", async () => {
  const sidecar = startSidecar({ env: baseEnv() });
  await sidecar.request("initialize", {}, 1);
  sidecar.notify("close");
  const exit = await sidecar.exited;
  assert.equal(exit.code, 0);
});

test("a CLI that ignores its stdin is still killed at the deadline (process-group kill)", async () => {
  // A wedged CU core must not leak: this fixture never reads stdin, never
  // writes, and never exits on its own.
  const dir = tempDir();
  const stuck = path.join(dir, "stuck-cu.mjs");
  fs.writeFileSync(
    stuck,
    `#!/usr/bin/env node\nprocess.stdin.pause();\nsetInterval(() => {}, 1000);\n`,
  );
  fs.chmodSync(stuck, 0o755);
  const started = Date.now();
  const { frame, exit } = await runOne({
    env: { KEEL_CU_BIN: process.execPath, KEEL_CU_ARGS: JSON.stringify([stuck]), KEEL_CU_ENV_ALLOW: "" },
    name: "computer_use",
    args: { command: { name: "meta.capabilities" }, timeoutMs: 300 },
  });
  assert.equal(exit.code, 0);
  assert.equal(frame.result.structuredContent.code, "E_TIMEOUT");
  assert.ok(Date.now() - started < 5_000, "the sidecar must not wait for a wedged child");
});

test("notifications/cancelled kills an in-flight CU child and answers the call", async () => {
  const sidecar = startSidecar({ env: baseEnv({ FAKE_CU_MODE: "slow", FAKE_CU_SLEEP_MS: "600000" }) });
  await sidecar.request("initialize", {}, 1);
  const call = sidecar.request(
    "tools/call",
    { name: "computer_use", arguments: { command: { name: "observe.capture", mode: "vision" } } },
    2,
  );
  while (!sidecar.stderrLines.some((line) => line.includes("ready:"))) {
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
  await new Promise((resolve) => setTimeout(resolve, 150));
  sidecar.notify("notifications/cancelled", { requestId: 2 });
  const frame = await call;
  const exit = await sidecar.closeStdin();
  assert.equal(exit.code, 0);
  assert.equal(frame.result.isError, true);
  assert.equal(frame.result.structuredContent.code, "E_BRIDGE_CANCELED");
  assert.deepEqual(frame.result.structuredContent.disposition, { delivery: "delivery_uncertain", retry: "unsafe" });
});

test("concurrent calls are serialized onto one CU execution core", async () => {
  const sidecar = startSidecar({ env: baseEnv({ FAKE_CU_MODE: "slow", FAKE_CU_SLEEP_MS: "250" }) });
  await sidecar.request("initialize", {}, 1);
  const started = Date.now();
  const [first, second] = await Promise.all([
    sidecar.request("tools/call", { name: "computer_capabilities", arguments: {} }, 2),
    sidecar.request("tools/call", { name: "computer_use", arguments: { command: { name: "meta.wait", seconds: 0.1 } } }, 3),
  ]);
  const elapsed = Date.now() - started;
  await sidecar.closeStdin();
  assert.equal(first.result.structuredContent.ok, true);
  assert.equal(second.result.structuredContent.ok, true);
  // Serialized: ~2 x 250ms, not one 250ms window with interleaved payloads.
  assert.ok(elapsed >= 450, `calls overlapped: ${elapsed}ms`);
});

/* ------------------------------------------------------------------------- */
/* read-only probes                                                          */
/* ------------------------------------------------------------------------- */

// A status document in the exact shape `safety/status.py::full_status` prints,
// including the stop flag and the TCC blocking list.
const STATUS_DOC = JSON.stringify({
  binding: { bound: true, status: "bound", profile_id: "prof-fake", endpoint: "wss://cu.example/executor", bound_at: "2026-12-01T00:00:00+00:00" },
  tcc: { platform: "darwin", items: [{ id: "accessibility", state: "ok" }], blocking_missing: [], unproven: false },
  stopped: { stopped: false, epoch: 3, residuals: 0, active_intents: [] },
  version: { package: "0.1.0", protocol: "computer-adapter/0.1" },
  ts: 1764800000,
});

test("computer_status returns the CLI's own status JSON, not a bridge envelope", async () => {
  const { frame } = await runOne({ env: { FAKE_CU_STATUS: STATUS_DOC }, name: "computer_status", args: {} });
  const result = frame.result;
  assert.equal(result.isError, undefined, "a read-only answer is not a tool error");
  // The document is carried verbatim: no `ok`, no synthesized `source`.
  assert.equal(result.structuredContent.binding.profile_id, "prof-fake");
  assert.equal(result.structuredContent.stopped.stopped, false);
  // Version probing is the status document's own version pair, carried verbatim.
  assert.equal(result.structuredContent.version.package, "0.1.0");
  assert.equal(result.structuredContent.version.protocol, "computer-adapter/0.1");
  assert.equal("ok" in result.structuredContent, false);
  assert.equal("source" in result.structuredContent, false);
});

test("computer_grant forwards only the closed resource set", async () => {
  const { frame } = await runOne({ env: {}, name: "computer_grant", args: { resource: "requests" } });
  assert.equal(frame.result.isError, undefined);
  assert.equal(frame.result.structuredContent.requests[0].id, "req-fake-1");
  assert.equal(frame.result.structuredContent.requests[0].category, "app-list-view");
});

test("computer_grant rejects a resource outside the closed set with -32602", async () => {
  const sidecar = startSidecar({ env: baseEnv() });
  await sidecar.request("initialize", {}, 1);
  for (const [id, resource] of [[2, "status"], [3, "decide"], [4, "../../../etc/passwd"]]) {
    const frame = await sidecar.request("tools/call", { name: "computer_grant", arguments: { resource } }, id);
    assertJsonRpcError(frame, -32602);
  }
  await sidecar.closeStdin();
});

test("computer_status and computer_grant take no extra arguments", async () => {
  const sidecar = startSidecar({ env: baseEnv() });
  await sidecar.request("initialize", {}, 1);
  assertJsonRpcError(await sidecar.request("tools/call", { name: "computer_status", arguments: { bin: "/bin/sh" } }, 2), -32602);
  assertJsonRpcError(await sidecar.request("tools/call", { name: "computer_grant", arguments: { resource: "show", shell: "x" } }, 3), -32602);
  await sidecar.closeStdin();
});

test("a missing CLI is E_CU_CLI_UNAVAILABLE for read-only probes", async () => {
  const { frame } = await runOne({ env: { KEEL_CU_BIN: "/definitely/not/here/fde2e-cu" }, name: "computer_status", args: {} });
  assert.equal(frame.result.isError, true);
  const reply = frame.result.structuredContent;
  assert.equal(reply.code, "E_CU_CLI_UNAVAILABLE");
  assert.equal(reply.source, "keel.computer-use-bridge");
  const argv = reply.detail.argv;
  assert.equal(argv[0], "/definitely/not/here/fde2e-cu");
  assert.deepEqual(argv.slice(-2), ["status", "--json"]);
});

test("a CLI that does not implement status is E_CU_CLI_UNSUPPORTED, never an empty object", async () => {
  const { frame } = await runOne({ env: { FAKE_CU_READONLY_MODE: "unsupported" }, name: "computer_status", args: {} });
  assert.equal(frame.result.isError, true);
  const reply = frame.result.structuredContent;
  assert.equal(reply.code, "E_CU_CLI_UNSUPPORTED");
  assert.equal(reply.detail.cliCode, "INVALID_ARGS");
  assert.match(reply.message, /not implemented/);
});

test("read-only stdout that is not JSON is E_CU_CLI_OUTPUT", async () => {
  const { frame } = await runOne({ env: { FAKE_CU_READONLY_MODE: "garbage" }, name: "computer_grant", args: { resource: "apps" } });
  const reply = frame.result.structuredContent;
  assert.equal(reply.ok, false);
  assert.equal(reply.code, "E_CU_CLI_OUTPUT");
  assert.match(reply.detail.parseReason, /not a JSON document/i);
});

test("a wedged read-only probe is killed instead of holding the sidecar", async () => {
  // `computer_status` takes no timeoutMs argument (default budget applies), so
  // this proves the shared transport's deadline covers the read-only path too:
  // the fixture sleeps far past EOF's drain window and stdin closes behind it.
  const sidecar = startSidecar({ env: baseEnv({ FAKE_CU_READONLY_MODE: "slow", FAKE_CU_SLEEP_MS: "600000" }) });
  await sidecar.request("initialize", {}, 1);
  const started = Date.now();
  const call = sidecar.request("tools/call", { name: "computer_status", arguments: {} }, 2);
  while (!sidecar.stderrLines.some((line) => line.includes("ready:"))) {
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
  await new Promise((resolve) => setTimeout(resolve, 150));
  sidecar.notify("notifications/cancelled", { requestId: 2 });
  const frame = await call;
  const exit = await sidecar.closeStdin();
  assert.equal(exit.code, 0);
  const reply = frame.result.structuredContent;
  assert.equal(reply.ok, false);
  assert.equal(reply.code, "E_BRIDGE_CANCELED");
  assert.ok(Date.now() - started < 30_000, "the cancel path must settle promptly");
});

test("the two app_scope carriers are forwarded verbatim (no invented mark)", async () => {
  // Carrier A — the serve bridge's authoritative mark lives at
  // `detail.mux.app_scope` (binding/client.py::_enrich_capabilities).
  const mux = await runOne({
    env: { FAKE_CU_DETAIL: JSON.stringify({ mux: { principal: true, maxPrincipals: 8, app_scope: { supported: true, maxEntries: 32 } } }) },
    name: "computer_capabilities",
    args: {},
  });
  assert.deepEqual(mux.frame.result.structuredContent.detail.mux.app_scope, { supported: true, maxEntries: 32 });

  // Carrier B — a historical `meta.capabilities.app_scope`. The sidecar forwards
  // whatever the core printed; it never moves or renames the field.
  const meta = await runOne({
    env: { FAKE_CU_DETAIL: JSON.stringify({ capabilities: { app_scope: { supported: false } } }) },
    name: "computer_capabilities",
    args: {},
  });
  assert.deepEqual(meta.frame.result.structuredContent.detail.capabilities.app_scope, { supported: false });

  // No carrier at all (the real local `exec meta.capabilities`): the reply has
  // no detail marks, so the BFF derives `unverified`, never `unsupported`.
  const bare = await runOne({ env: { FAKE_CU_DETAIL: "" }, name: "computer_capabilities", args: {} });
  assert.equal(bare.frame.result.structuredContent.ok, true);
  assert.equal(bare.frame.result.structuredContent.detail, undefined);
});
