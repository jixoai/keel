// Protocol conformance: the stdio line JSON-RPC surface of keel.memory.
//
// These tests do not care about the memory semantics; they pin the wire
// behaviour the gateway relies on: initialize negotiates a supported revision
// and declares tool_provider, tools/list offers exactly the manifest's tools,
// ping answers, unknown methods are -32601, a bad frame on stdin does not kill
// the process, `close` exits 0 and stdin EOF exits 0.

import test from "node:test";
import assert from "node:assert/strict";
import { Sidecar, runOnce, tempDir, removeDir } from "./harness.mjs";

test("initialize negotiates 2026-11-29 and declares a stateless tool_provider", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    const handshake = await sidecar.initialize(1, "2026-11-29");
    assert.equal(handshake.protocolVersion, "2026-11-29");
    assert.deepEqual(handshake.capabilities, { tools: { listChanged: false } });
    assert.equal(handshake.provider.type, "tool_provider");
    assert.equal(typeof handshake.serverInfo.name, "string");
    assert.equal(typeof handshake.serverInfo.version, "string");
    // A tool provider must not declare session marks (the gateway refuses it).
    assert.equal(handshake.provider.stateOwner, undefined);
    assert.equal(handshake.provider.recovery, undefined);
    assert.equal(handshake.provider.metering, undefined);
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("initialize echoes the legacy revision when the host asks for it", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    const handshake = await sidecar.initialize(1, "2026-11-07");
    assert.equal(handshake.protocolVersion, "2026-11-07");
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("initialize answers an unknown revision with the latest one (never a false claim)", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    const handshake = await sidecar.initialize(1, "1999-01-01");
    assert.equal(handshake.protocolVersion, "2026-11-29");
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("tools/list offers exactly memory and recall", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    await sidecar.initialize();
    const frame = await sidecar.request(2, "tools/list");
    const tools = frame.result.tools;
    assert.deepEqual(tools.map((tool) => tool.name).sort(), ["memory", "recall"]);
    for (const tool of tools) {
      assert.equal(tool.inputSchema.type, "object");
      assert.equal(tool.inputSchema.additionalProperties, false);
      assert.ok(tool.description.length > 40, `${tool.name} description must be usable by a model`);
    }
    const memory = tools.find((tool) => tool.name === "memory");
    assert.deepEqual(memory.inputSchema.required, ["target"]);
    assert.deepEqual(memory.inputSchema.properties.target.enum, ["memory", "user"]);
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("ping answers an empty result", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    const frame = await sidecar.request(7, "ping");
    assert.deepEqual(frame.result, {});
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("an unknown method is a JSON-RPC -32601 error", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    const frame = await sidecar.request(8, "resources/list");
    assert.equal(frame.error.code, -32601);
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("tools/call with a missing name is -32602", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    const frame = await sidecar.request(9, "tools/call", { arguments: { target: "memory" } });
    assert.equal(frame.error.code, -32602);
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("tools/call with an unknown tool is -32602", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    const frame = await sidecar.request(10, "tools/call", { name: "remember", arguments: {} });
    assert.equal(frame.error.code, -32602);
    assert.match(frame.error.message, /no such tool/);
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("invalid arguments are -32602 (protocol error, not a tool result)", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    const missingTarget = await sidecar.request(11, "tools/call", { name: "memory", arguments: { action: "add", content: "x" } });
    assert.equal(missingTarget.error.code, -32602);
    assert.match(missingTarget.error.message, /target is required/);

    const bothShapes = await sidecar.request(12, "tools/call", {
      name: "memory",
      arguments: { target: "memory", action: "add", content: "x", operations: [{ action: "add", content: "y" }] },
    });
    assert.equal(bothShapes.error.code, -32602);

    const emptyBatch = await sidecar.request(13, "tools/call", { name: "memory", arguments: { target: "memory", operations: [] } });
    assert.equal(emptyBatch.error.code, -32602);

    const badLimit = await sidecar.request(14, "tools/call", { name: "recall", arguments: { limit: 0 } });
    assert.equal(badLimit.error.code, -32602);

    const absurdLimit = await sidecar.request(15, "tools/call", { name: "recall", arguments: { limit: 51 } });
    assert.equal(absurdLimit.error.code, -32602);
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("a non-JSON stdin line is discarded, the process keeps serving", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    sidecar.child.stdin.write("this is not json\n");
    const frame = await sidecar.request(16, "ping");
    assert.deepEqual(frame.result, {});
    assert.ok(sidecar.stderr.includes("discarding a non-JSON frame"));
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("stdout carries protocol frames only", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    await sidecar.initialize();
    await sidecar.request(2, "tools/list");
    await sidecar.memory(3, { target: "memory", action: "add", content: "stdout stays clean" });
    // Everything parsed above came off stdout; any diagnostic there would
    // already have thrown in onStdout. Diagnostics must be on stderr.
    assert.match(sidecar.stderr, /memory ready:/);
    assert.equal(sidecar.buffer.trim(), "");
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("the close notification exits 0", async () => {
  const dir = tempDir();
  const result = await runOnce([
    { jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2026-11-29" } },
    { jsonrpc: "2.0", method: "close" },
  ], { KEEL_MEMORY_DIR: dir });
  assert.equal(result.code, 0);
  // The initialize answer is unmatched (runOnce does not pair ids); nothing is
  // written after `close`.
  assert.equal(result.frames.length, 1);
  assert.equal(result.frames[0].id, 1);
  removeDir(dir);
  removeDir(result.dir);
});

test("stdin EOF exits 0 after answering the queued requests", async () => {
  const dir = tempDir();
  const result = await runOnce([
    { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "memory", arguments: { target: "memory", action: "add", content: "EOF still commits" } } },
    { jsonrpc: "2.0", id: 2, method: "tools/call", params: { name: "recall", arguments: { query: "EOF" } } },
  ], { KEEL_MEMORY_DIR: dir });
  assert.equal(result.code, 0);
  removeDir(dir);
  removeDir(result.dir);
});

test("a cancelled queued request answers -32002", async () => {
  const dir = tempDir();
  const sidecar = new Sidecar(dir);
  try {
    // Cancel a far-future id before it is sent: the sidecar marks it cancelled.
    sidecar.notify("notifications/cancelled", { requestId: 99 });
    const frame = await sidecar.request(99, "ping");
    assert.equal(frame.error.code, -32002);
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
});

test("the startup banner reports both journals' counts and the data dir", async () => {
  const dir = tempDir();
  const result = await runOnce([
    { jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2026-11-29" } },
  ], { KEEL_MEMORY_DIR: dir });
  assert.equal(result.code, 0);
  const banner = result.stderr.split("\n").find((line) => line.includes("memory ready:"));
  assert.ok(banner, "startup banner must report readiness on stderr");
  assert.match(banner, /memory 0 entries/);
  assert.match(banner, /user 0 entries/);
  assert.ok(banner.includes(`dir=${dir}`));
  removeDir(result.dir);
});
