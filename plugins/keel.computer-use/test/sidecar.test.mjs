// keel.computer-use sidecar: protocol + CU bridge behaviour.
// Every test uses the fake CLI fixture; nothing here touches a desktop.

import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { pathToFileURL } from "node:url";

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

async function waitFor(predicate, { timeoutMs = 5_000, label = "condition" } = {}) {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    if (await predicate()) return;
    if (Date.now() > deadline) throw new Error(`timed out waiting for ${label}`);
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
}

// waitForReap proves a CU child no longer runs. A SIGKILLed orphan can linger
// briefly as a zombie until launchd/init reaps it; a zombie executes nothing,
// so it satisfies "the child is gone" without making the test flaky.
async function waitForReap(pid, timeoutMs = 5_000) {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    let alive = true;
    try {
      process.kill(pid, 0);
    } catch (error) {
      if (error.code !== "ESRCH") throw error;
      alive = false;
    }
    if (!alive) return true;
    if (process.platform !== "win32") {
      const ps = spawnSync("ps", ["-p", String(pid), "-o", "stat="], { encoding: "utf8" });
      if (ps.status !== 0 || ps.stdout.trim().startsWith("Z")) return true;
    }
    if (Date.now() > deadline) return false;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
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
  // The model-visible description stays vendor-neutral: the reference core's
  // own namespace is not advertised as part of the generic plugin contract.
  assert.equal(use.description.includes("fde2e."), false, "the command description must not hard-code fde2e.*");
  assert.match(caps.description, /E_CU_CLI_UNAVAILABLE/, "the capabilities probe names its launch-failure code");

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

test("the sidecar does not re-sanitize caller-identity keys (the host strips them first)", async () => {
  // The host removes caller-identity keys at every object depth before a
  // sidecar sees the arguments (internal/plugincontext/arguments.go). This
  // plugin must not do a second pass: whatever survives the host is forwarded
  // verbatim, so a legitimate core field with a similar name is not dropped a
  // second time (and the documented host-stripping list is the only one).
  const dir = tempDir();
  const echo = path.join(dir, "stdin.json");
  const command = {
    name: "meta.capabilities",
    request_id: "r-1",
    runId: "run-1",
    nested: { session_id: "s-1", "tenant-id": "t-1", principalId: "p-1" },
  };
  const { frame } = await runOne({ env: { FAKE_CU_ECHO: echo }, name: "computer_use", args: { command } });
  assert.equal(frame.result.structuredContent.ok, true);
  assert.equal(fs.readFileSync(echo, "utf8"), `${JSON.stringify(command)}\n`);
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
  // Bounded tail, never the whole 20k; the model-visible slice is 1 KiB even
  // though the sidecar retains 4 KiB internally.
  assert.ok(reply.detail.stderr.length <= 1_024, `stderr tail was ${reply.detail.stderr.length} chars`);
});

test("model-visible stderr is capped at 1 KiB and scrubs credential-shaped values", async () => {
  // A CLI printing a token in its diagnostics must not hand that token to the
  // model through detail.stderr. Padding first keeps the secret lines inside
  // the retained tail.
  const stderrNote = [
    "x".repeat(8_000),
    "Authorization: Bearer sk-live-auth-secret",
    "token=plain-token-secret",
    "api_key: key-secret-value",
  ].join(" ");
  const { frame } = await runOne({
    env: { FAKE_CU_MODE: "exit-nonzero", FAKE_CU_EXIT: "3", FAKE_CU_STDERR: stderrNote },
    name: "computer_use",
    args: { command: { name: "observe.capture", mode: "vision" } },
  });
  const stderr = frame.result.structuredContent.detail.stderr;
  assert.ok(stderr.length <= 1_024, `stderr detail was ${stderr.length} chars`);
  for (const secret of ["sk-live-auth-secret", "plain-token-secret", "key-secret-value"]) {
    assert.equal(stderr.includes(secret), false, `${secret} leaked into the model-visible stderr`);
  }
  assert.ok(stderr.includes("[redacted]"), "the credential value must be replaced, not just truncated");
});

test("model-visible stdout head is scrubbed of credential-shaped values and capped at 512 chars", async () => {
  // A CLI that fails without a receipt still exposes a stdout head in
  // detail.stdoutHead; credentials it printed there must be scrubbed just like
  // the stderr tail, because the head is model-visible too. Redaction lengthens
  // text ("token=a" -> "token=[redacted]"), so the implementation must redact
  // before truncating to keep its documented 512-character cap.
  const dir = tempDir();
  const fake = path.join(dir, "leaky-stdout.mjs");
  fs.writeFileSync(
    fake,
    `#!/usr/bin/env node\nprocess.stdin.resume();\nprocess.stdin.on("end", () => {\n  process.stdout.write("Authorization: Bearer sk-live-stdout-secret\\ntoken=plain-token-secret\\n" + "token=a ".repeat(400));\n  process.exitCode = 1;\n});\n`,
  );
  fs.chmodSync(fake, 0o755);
  const { frame } = await runOne({
    env: { KEEL_CU_BIN: process.execPath, KEEL_CU_ARGS: JSON.stringify([fake]), KEEL_CU_ENV_ALLOW: "" },
    name: "computer_use",
    args: { command: { name: "observe.capture", mode: "vision" } },
  });
  const reply = frame.result.structuredContent;
  assert.equal(reply.code, "E_BRIDGE_EXIT");
  assert.ok(reply.detail.stdoutHead.length <= 512, `stdoutHead was ${reply.detail.stdoutHead.length} chars`);
  assert.match(reply.detail.stdoutHead, /\[redacted\]/, "the credential value must be replaced in stdoutHead");
  for (const secret of ["sk-live-stdout-secret", "plain-token-secret"]) {
    assert.equal(reply.detail.stdoutHead.includes(secret), false, `${secret} leaked into the model-visible stdoutHead`);
  }
  assert.equal(reply.detail.stdoutHead.includes("token=a"), false, "the raw token spelling must not survive");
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

test("a bridge-internal exception is E_BRIDGE_INTERNAL, never a mislabelled CLI-output failure", async () => {
  // Fault injection: the preload replaces StringDecoder, so the shared
  // transport's promise executor throws as soon as a CU call starts. That is a
  // defect in the bridge, not a bad ActionReply, and must not send anyone
  // looking at the CLI's stdout.
  const dir = tempDir();
  const preload = path.join(dir, "fault.mjs");
  fs.writeFileSync(
    preload,
    [
      'import { syncBuiltinESMExports } from "node:module";',
      'import stringDecoder from "node:string_decoder";',
      "stringDecoder.StringDecoder = class InjectedStringDecoder {",
      '  constructor() { throw new Error("injected transport fault"); }',
      "};",
      "syncBuiltinESMExports();",
      "",
    ].join("\n"),
  );
  const sidecar = startSidecar({
    env: baseEnv({ NODE_OPTIONS: `--import ${pathToFileURL(preload).href}` }),
  });
  await sidecar.request("initialize", {}, 1);
  const frame = await sidecar.request("tools/call", { name: "computer_capabilities", arguments: {} }, 2);
  const exit = await sidecar.closeStdin();
  assert.equal(exit.code, 0);
  assert.equal(frame.result.isError, true);
  const reply = frame.result.structuredContent;
  assert.equal(reply.code, "E_BRIDGE_INTERNAL");
  assert.match(reply.message, /^bridge internal error: /);
  assert.equal(reply.source, "keel.computer-use-bridge");
  assert.deepEqual(reply.disposition, { delivery: "delivery_uncertain", retry: "unsafe" });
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
  const tokenFile = path.join(dir, "keel-token");
  const secretName = "KEEL_TEST_HOST_SECRET";
  const { frame } = await runOne({
    env: {
      [secretName]: "super-secret-value",
      KEEL_PLUGIN_ID: "keel.computer-use",
      DATABASE_URL: "postgres://user:password@host/db",
      // The shared contract's own adapter configuration: an endpoint, the
      // token *file path*, task identity and the adapter timeout. None of these
      // is the token value, so they cross the CU boundary by default.
      DESK_CU_ENDPOINT: "http://127.0.0.1:51342",
      DESK_CU_TOKEN_FILE: tokenFile,
      DESK_CU_TASK_ID: "task-20261219-001/wechat",
      DESK_CU_REQUEST_TIMEOUT_MS: "65000",
      // The adapter discovers endpoint.json under these directories.
      XDG_STATE_HOME: path.join(dir, "state"),
      XDG_CONFIG_HOME: path.join(dir, "config"),
      // The direct token form is test-only and must stay opt-in.
      DESK_CU_TOKEN: "dcu1_direct_secret_must_not_arrive",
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
  // Desk adapter configuration reaches the child...
  assert.equal(childEnv.DESK_CU_ENDPOINT, "http://127.0.0.1:51342");
  assert.equal(childEnv.DESK_CU_TOKEN_FILE, tokenFile);
  assert.equal(childEnv.DESK_CU_TASK_ID, "task-20261219-001/wechat");
  assert.equal(childEnv.DESK_CU_REQUEST_TIMEOUT_MS, "65000");
  assert.equal(childEnv.XDG_STATE_HOME, path.join(dir, "state"));
  assert.equal(childEnv.XDG_CONFIG_HOME, path.join(dir, "config"));
  // ...but the direct token never does without an explicit allowlist opt-in.
  assert.equal(childEnv.DESK_CU_TOKEN, undefined);
  assert.equal(
    JSON.stringify(childEnv).includes("dcu1_direct_secret_must_not_arrive"),
    false,
    "the direct token value reached the CU child",
  );
  // KEEL_* identity is host-injected; the bridge does not echo it by default.
  assert.equal(childEnv.KEEL_PLUGIN_ID, undefined);
});

test("DESK_CU_TOKEN is forwarded only when KEEL_CU_ENV_ALLOW names it (direct sidecar test)", async () => {
  const dir = tempDir();
  const dump = path.join(dir, "env.json");
  const { frame } = await runOne({
    env: {
      KEEL_CU_ENV_ALLOW: `${FAKE_ALLOW},DESK_CU_TOKEN`,
      DESK_CU_TOKEN: "explicit-test-token",
      FAKE_CU_ENV_DUMP: dump,
    },
    name: "computer_use",
    args: { command: { name: "meta.capabilities" } },
  });
  assert.equal(frame.result.structuredContent.ok, true);
  const childEnv = JSON.parse(fs.readFileSync(dump, "utf8"));
  assert.equal(childEnv.DESK_CU_TOKEN, "explicit-test-token");
});

test("a bad KEEL_CU_ARGS degrades to a structured spawn failure, not a crash", async () => {
  const sidecar = startSidecar({ env: { KEEL_CU_ARGS: "not-json" } });
  const init = await sidecar.request("initialize", {}, 1);
  assert.equal(init.result.protocolVersion, "2026-11-07");
  const frame = await sidecar.request(
    "tools/call",
    { name: "computer_use", arguments: { command: { name: "meta.capabilities" } } },
    2,
  );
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

test("the ready line reports the argument count, never the argument values", async () => {
  // KEEL_CU_ARGS may carry a profile selector or a token; it is configuration,
  // not a public log line.
  const sidecar = startSidecar({
    env: baseEnv({ KEEL_CU_ARGS: JSON.stringify([FAKE_CU, "--api-token", "sk-ready-line-secret"]) }),
  });
  await waitFor(() => sidecar.stderrLines.some((line) => line.includes("ready: bin=")), { label: "the ready line" });
  await sidecar.closeStdin();
  const ready = sidecar.stderrLines.find((line) => line.includes("ready: bin="));
  assert.match(ready, /args=3 item\(s\)/);
  assert.equal(ready.includes("sk-ready-line-secret"), false, "a configured argv value must not be logged");
  assert.equal(ready.includes("--api-token"), false, "the argv itself must not be logged");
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

test("close kills an in-flight CU child instead of orphaning its process group", async () => {
  // The CU child is spawned detached and leads its own process group; the
  // host's CloseNoticeGrace ladder cannot see that group once the sidecar is
  // gone, so `close` itself must kill the children before exiting.
  const dir = tempDir();
  const pidFile = path.join(dir, "cu.pid");
  const sleeper = path.join(dir, "sleeper-cu.mjs");
  fs.writeFileSync(
    sleeper,
    `#!/usr/bin/env node\nimport fs from "node:fs";\nfs.writeFileSync(${JSON.stringify(pidFile)}, String(process.pid));\nprocess.stdin.resume();\nsetInterval(() => {}, 1000);\n`,
  );
  fs.chmodSync(sleeper, 0o755);
  const sidecar = startSidecar({
    env: { KEEL_CU_BIN: process.execPath, KEEL_CU_ARGS: JSON.stringify([sleeper]), KEEL_CU_ENV_ALLOW: "" },
  });
  await sidecar.request("initialize", {}, 1);
  // Write the call frame directly: the sidecar exits on `close`, so no reply
  // for this id will ever arrive and a harness waiter would only time out.
  sidecar.child.stdin.write(
    `${JSON.stringify({
      jsonrpc: "2.0",
      id: 2,
      method: "tools/call",
      params: { name: "computer_use", arguments: { command: { name: "meta.wait", seconds: 1 } } },
    })}\n`,
  );
  await waitFor(() => fs.existsSync(pidFile), { label: "the CU child to write its pid" });
  const pid = Number(fs.readFileSync(pidFile, "utf8"));
  assert.ok(Number.isInteger(pid) && pid > 0, `bad child pid: ${pid}`);

  sidecar.notify("close");
  const exit = await sidecar.exited;
  assert.equal(exit.code, 0, "close must still exit 0");
  assert.ok(await waitForReap(pid), `CU child ${pid} survived the sidecar's close`);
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

test("all three read-only probes report a missing CLI with the same code", async () => {
  // computer_capabilities travels through `exec -` (so its answer stays an
  // ActionReply), but it is still a read-only probe: a launch failure is
  // "this machine has no CU CLI", never "the core refused a command".
  const calls = [
    ["computer_capabilities", {}],
    ["computer_status", {}],
    ["computer_grant", { resource: "show" }],
  ];
  for (const [name, args] of calls) {
    const { frame } = await runOne({ env: { KEEL_CU_BIN: "/definitely/not/here/fde2e-cu" }, name, args });
    const reply = frame.result.structuredContent;
    assert.equal(reply.code, "E_CU_CLI_UNAVAILABLE", `${name} must name a missing CLI as E_CU_CLI_UNAVAILABLE`);
    assert.equal(reply.source, "keel.computer-use-bridge");
    assert.equal(reply.detail.bin, "/definitely/not/here/fde2e-cu");
    assert.equal(reply.detail.argv[0], "/definitely/not/here/fde2e-cu");
  }
});

test("an unset KEEL_CU_BIN explains that fde2e-cu is only the reference default", async () => {
  // No KEEL_CU_BIN: the bridge falls back to its reference implementation.
  // The first failure must say that, so "ENOENT" is not read as a broken plugin.
  const emptyPath = tempDir();
  const sidecar = startSidecar({ env: { PATH: emptyPath } });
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
  assert.equal(reply.detail.bin, "fde2e-cu");
  assert.match(reply.message, /KEEL_CU_BIN is unset/);
  assert.match(reply.message, /reference implementation/);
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
