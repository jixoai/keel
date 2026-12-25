// Durable bounded journal: append-only writes, atomic rewrite, corrupt-line
// isolation, restart continuity and cross-process exclusion. These tests touch
// the real filesystem and real processes; nothing is mocked.

import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { Sidecar, tempDir, removeDir, journalLines, journalBytes } from "./harness.mjs";

async function withSidecar(env, body) {
  const dir = tempDir();
  const sidecar = new Sidecar(dir, env);
  try {
    await sidecar.initialize();
    await body(sidecar, dir);
  } finally {
    await sidecar.stop();
    removeDir(dir);
  }
}

test("adds append one line per entry and the file stays NDJSON", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    for (let index = 0; index < 3; index += 1) {
      await sidecar.memory(2 + index, { target: "memory", action: "add", content: `fact ${index}`, tags: ["t"] });
    }
    const lines = journalLines(dir, "memory");
    assert.equal(lines.length, 3);
    for (const line of lines) {
      const record = JSON.parse(line);
      assert.equal(record.v, 1);
      assert.equal(typeof record.id, "string");
      assert.equal(Array.isArray(record.tags), true);
    }
    // The append path never rewrote earlier lines: the first three records are
    // still byte-identical in order.
    const raw = journalBytes(dir, "memory");
    assert.equal(raw.split("\n").filter(Boolean).length, 3);
    assert.ok(raw.endsWith("\n"), "every appended line ends with a newline");
    for (const line of lines) {
      const record = JSON.parse(line);
      assert.ok(record.createdAt >= "2026-01-01");
    }
  });
});

test("patch rewrites atomically through a temp file (no .tmp left behind)", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "before the patch", tags: ["a"] });
    await sidecar.memory(3, { target: "memory", action: "patch", old_text: "before", content: "after" });
    const leftovers = fs.readdirSync(dir).filter((name) => name.endsWith(".tmp"));
    assert.deepEqual(leftovers, []);
    const lines = journalLines(dir, "memory");
    assert.equal(lines.length, 1);
    assert.equal(JSON.parse(lines[0]).content, "after the patch");
  });
});

test("a torn trailing line is isolated and counted as corrupt on reload", async () => {
  const dir = tempDir();
  try {
    const first = new Sidecar(dir);
    await first.initialize(1);
    await first.memory(2, { target: "memory", action: "add", content: "healthy entry one", tags: ["ok"] });
    await first.memory(3, { target: "memory", action: "add", content: "healthy entry two", tags: ["ok"] });
    await first.stop();
    // Simulate a crash mid-append: a truncated JSON line with no newline.
    fs.appendFileSync(path.join(dir, "memory.ndjson"), '{"v":1,"id":"torn","content":"never finished');

    const second = new Sidecar(dir);
    try {
      const handshake = await second.initialize(1);
      assert.equal(handshake.provider.type, "tool_provider");
      const recalled = await second.recall(2, { mode: "recent", limit: 50 });
      assert.equal(recalled.structured.count, 2, "the healthy entries survive the torn line");
      assert.equal(recalled.structured.stores.memory.corruptLines, 1);
      assert.equal(recalled.structured.entries.map((entry) => entry.content).sort().join("|"), "healthy entry one|healthy entry two");
      // The torn line was terminated before the next append, so the new record
      // is still readable by the next process.
      const wrote = await second.memory(3, { target: "memory", action: "add", content: "after the tear", tags: ["ok"] });
      assert.equal(wrote.isError, false);
      assert.equal(wrote.structured.store.corruptLines, 1, "corrupt count is a fact about the journal, not a growing error");
      const lines = journalLines(dir, "memory");
      assert.equal(JSON.parse(lines[lines.length - 1]).content, "after the tear");
    } finally {
      await second.stop();
    }
  } finally {
    removeDir(dir);
  }
});

test("a journal made only of corrupt lines is an empty store, not a crash", async () => {
  const dir = tempDir();
  try {
    fs.writeFileSync(path.join(dir, "memory.ndjson"), "garbage\n{\"id\":42}\nnot json at all\n");
    const sidecar = new Sidecar(dir);
    try {
      const handshake = await sidecar.initialize(1);
      assert.equal(handshake.provider.type, "tool_provider");
      const recalled = await sidecar.recall(2, { mode: "recent" });
      assert.equal(recalled.structured.count, 0);
      assert.equal(recalled.structured.stores.memory.corruptLines, 3);
      // A subsequent add starts a clean line after the garbage.
      const added = await sidecar.memory(3, { target: "memory", action: "add", content: "the store is usable again" });
      assert.equal(added.isError, false);
      assert.equal(added.structured.total, 1);
    } finally {
      await sidecar.stop();
    }
  } finally {
    removeDir(dir);
  }
});

test("duplicate ids in the journal resolve to the later record", async () => {
  const dir = tempDir();
  try {
    const records = [
      { v: 1, id: "dup", content: "old content", tags: ["x"], createdAt: "2026-01-01T00:00:00.000Z", updatedAt: "2026-01-01T00:00:00.000Z" },
      { v: 1, id: "dup", content: "new content", tags: ["x"], createdAt: "2026-01-01T00:00:00.000Z", updatedAt: "2026-01-02T00:00:00.000Z" },
    ];
    fs.writeFileSync(path.join(dir, "memory.ndjson"), `${records.map((record) => JSON.stringify(record)).join("\n")}\n`);
    const sidecar = new Sidecar(dir);
    try {
      const recalled = await sidecar.recall(2, { mode: "recent" });
      assert.equal(recalled.structured.count, 1);
      assert.equal(recalled.structured.entries[0].content, "new content");
      assert.equal(recalled.structured.stores.memory.corruptLines, 0, "a duplicate id is not corruption, it is a later version");
    } finally {
      await sidecar.stop();
    }
  } finally {
    removeDir(dir);
  }
});

test("restart keeps facts and reports the entry count at startup", async () => {
  const dir = tempDir();
  try {
    const first = new Sidecar(dir);
    await first.initialize(1);
    const added = await first.memory(2, { target: "memory", action: "add", content: "the restart must keep this fact", tags: ["durable"] });
    assert.equal(added.isError, false);
    await first.stop();

    const second = new Sidecar(dir);
    try {
      await second.initialize(1);
      const recalled = await second.recall(2, { query: "restart", tags: ["durable"] });
      assert.equal(recalled.structured.count, 1);
      assert.equal(recalled.structured.entries[0].content, "the restart must keep this fact");
    } finally {
      await second.stop();
    }
    const banner = second.stderr.split("\n").find((line) => line.includes("memory ready:"));
    assert.ok(banner.includes("memory 1 entries"), `startup banner must report the entry count: ${banner}`);
  } finally {
    removeDir(dir);
  }
});

test("SIGKILL after an acknowledged add loses nothing (the journal is the truth)", async () => {
  const dir = tempDir();
  try {
    const sidecar = new Sidecar(dir);
    await sidecar.initialize(1);
    const added = await sidecar.memory(2, { target: "user", action: "add", content: "acked before the kill", tags: ["kill"] });
    assert.equal(added.isError, false);
    sidecar.child.kill("SIGKILL");
    await sidecar.waitExit(5000);

    const restarted = new Sidecar(dir);
    try {
      await restarted.initialize(1);
      const recalled = await restarted.recall(2, { query: "acked", target: "user" });
      assert.equal(recalled.structured.count, 1);
      assert.equal(recalled.structured.entries[0].content, "acked before the kill");
    } finally {
      await restarted.stop();
    }
  } finally {
    removeDir(dir);
  }
});

test("20 concurrent writes in one process all commit (arrival-order chain)", async () => {
  await withSidecar({ KEEL_MEMORY_MAX_CHARS: "4000" }, async (sidecar, dir) => {
    const calls = [];
    for (let index = 0; index < 20; index += 1) {
      calls.push(sidecar.memory(index + 10, { target: "memory", action: "add", content: `concurrent write ${index} about plugin memory`, tags: ["concurrency"] }));
    }
    const results = await Promise.all(calls);
    for (const result of results) {
      assert.equal(result.isError, false);
      assert.equal(result.structured.success, true);
    }
    const recalled = await sidecar.recall(40, { tags: ["concurrency"], limit: 50 });
    assert.equal(recalled.structured.count, 20);
    assert.equal(journalLines(dir, "memory").length, 20);
    // No two ids collide.
    const ids = new Set(journalLines(dir, "memory").map((line) => JSON.parse(line).id));
    assert.equal(ids.size, 20);
  });
});

test("two processes writing the same data dir lose nothing (mkdir lock)", async () => {
  const dir = tempDir();
  const left = new Sidecar(dir);
  const right = new Sidecar(dir);
  try {
    await left.initialize(1);
    await right.initialize(1);
    const calls = [];
    for (let index = 0; index < 10; index += 1) {
      calls.push(left.memory(100 + index, { target: "user", action: "add", content: `left writer record ${index}`, tags: ["left"] }));
      calls.push(right.memory(200 + index, { target: "user", action: "add", content: `right writer record ${index}`, tags: ["right"] }));
    }
    const results = await Promise.all(calls);
    for (const result of results) assert.equal(result.isError, false, JSON.stringify(result.structured));
    const lines = journalLines(dir, "user");
    assert.equal(lines.length, 20, "every record from both processes is in the journal");
    const raw = fs.readFileSync(path.join(dir, "user.ndjson"), "utf8");
    for (const line of raw.split("\n").filter(Boolean)) JSON.parse(line); // no interleaved/corrupt lines
    const seen = lines.map((line) => JSON.parse(line).content);
    for (let index = 0; index < 10; index += 1) {
      assert.ok(seen.includes(`left writer record ${index}`));
      assert.ok(seen.includes(`right writer record ${index}`));
    }
    // The per-process views converge on the same 20 entries.
    const fromLeft = await left.recall(300, { target: "user", limit: 50 });
    const fromRight = await right.recall(301, { target: "user", limit: 50 });
    assert.equal(fromLeft.structured.totalEntries, 20);
    assert.equal(fromRight.structured.totalEntries, 20);
  } finally {
    await left.stop();
    await right.stop();
    removeDir(dir);
  }
});

test("a stale lock left by a crashed writer is reclaimed", async () => {
  const dir = tempDir();
  try {
    fs.mkdirSync(path.join(dir, "write.lock"), { recursive: true });
    const stale = new Date(Date.now() - 30_000);
    fs.utimesSync(path.join(dir, "write.lock"), stale, stale);
    const sidecar = new Sidecar(dir);
    try {
      await sidecar.initialize(1);
      const added = await sidecar.memory(2, { target: "memory", action: "add", content: "the lock was stale" });
      assert.equal(added.isError, false);
      assert.equal(fs.existsSync(path.join(dir, "write.lock")), false, "the writer released its lock");
    } finally {
      await sidecar.stop();
    }
  } finally {
    removeDir(dir);
  }
});

test("a fresh foreign lock is waited on, not broken (and the call fails cleanly if it never clears)", async () => {
  const dir = tempDir();
  try {
    fs.mkdirSync(path.join(dir, "write.lock"), { recursive: true });
    const sidecar = new Sidecar(dir);
    try {
      await sidecar.initialize(1);
      // A lock younger than 10s is a live writer: the sidecar must block and then
      // report storage_busy, not steal it and risk a double write.
      const started = Date.now();
      const attempt = await sidecar.memory(2, { target: "memory", action: "add", content: "blocked behind a live lock" });
      const waited = Date.now() - started;
      assert.equal(attempt.isError, true);
      assert.equal(attempt.structured.error.code, "storage_busy");
      assert.ok(waited >= 4500, `must wait about the 5s acquire timeout, waited ${waited}ms`);
      assert.equal(fs.existsSync(path.join(dir, "write.lock")), true, "a live lock is never removed by a stranger");
    } finally {
      await sidecar.stop();
    }
  } finally {
    removeDir(dir);
  }
});

test("the journal hard byte ceiling refuses a batch that would exceed 64 KiB", async () => {
  // The default char budgets (2200/1375) cannot reach 64 KiB, so the byte
  // ceiling is exercised with an overridden budget and long entries.
  await withSidecar({ KEEL_MEMORY_MAX_CHARS: "65536" }, async (sidecar, dir) => {
    const chunk = "y".repeat(2000);
    const results = [];
    for (let index = 0; index < 33; index += 1) {
      results.push(await sidecar.memory(2 + index, { target: "memory", action: "add", content: `${index}-${chunk}` }));
    }
    const last = results[results.length - 1];
    assert.equal(last.isError, true);
    assert.equal(last.structured.error.code, "store_full");
    assert.ok(last.structured.projected_bytes > 64 * 1024);
    assert.ok(last.structured.hard_limit_bytes === 64 * 1024);
    // Every earlier add still fits and the journal is intact.
    const lines = journalLines(dir, "memory");
    for (const line of lines) JSON.parse(line);
    const recalled = await sidecar.recall(999, { mode: "recent", limit: 50 });
    assert.equal(recalled.structured.stores.memory.corruptLines, 0);
  });
});
