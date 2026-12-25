// The memory tool: add / patch / remove / batch, ambiguity refusal, budget
// atomicity and the structured error bodies. Every test talks to a real sidecar
// child process over stdio, so the surface is the one a model sees.

import test from "node:test";
import assert from "node:assert/strict";
import path from "node:path";
import { Sidecar, tempDir, removeDir, journalLines } from "./harness.mjs";

// withSidecar runs body against a fresh sidecar and always cleans up.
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

test("add writes one journal line and reports usage", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    const { structured, isError } = await sidecar.memory(2, {
      target: "memory",
      action: "add",
      content: "The release train leaves on Thursday.",
      tags: ["release", "Process"],
    });
    assert.equal(isError, false);
    assert.equal(structured.success, true);
    assert.equal(structured.target, "memory");
    assert.equal(structured.entries.length, 1);
    assert.equal(structured.total, 1);
    assert.deepEqual(structured.usage, { chars: 37, limit: 2200, percent: 1.7 });
    assert.equal(structured.entries[0].content, "The release train leaves on Thursday.");
    assert.deepEqual(structured.entries[0].tags, ["release", "process"]);
    assert.match(structured.entries[0].id, /^mem_/);
    assert.equal(journalLines(dir, "memory").length, 1);
    assert.equal(journalLines(dir, "user").length, 0);
  });
});

test("user target goes to user.ndjson and keeps its own budget", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    const { structured } = await sidecar.memory(2, {
      target: "user",
      action: "add",
      content: "Prefers terse answers and metric units.",
    });
    assert.equal(structured.usage.limit, 1375);
    assert.match(structured.entries[0].id, /^usr_/);
    assert.equal(journalLines(dir, "user").length, 1);
    assert.equal(journalLines(dir, "memory").length, 0);
  });
});

test("patch replaces exactly one span and keeps id/createdAt", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    const added = await sidecar.memory(2, { target: "memory", action: "add", content: "Deploy target is staging-east.", tags: ["infra"] });
    const id = added.structured.entries[0].id;
    const patched = await sidecar.memory(3, { target: "memory", action: "patch", old_text: "staging-east", content: "prod-west" });
    assert.equal(patched.isError, false);
    assert.deepEqual(patched.structured.applied, [{ action: "patch", id }]);
    assert.equal(patched.structured.entries[0].content, "Deploy target is prod-west.");
    assert.equal(patched.structured.entries[0].id, id);
    assert.equal(patched.structured.entries[0].createdAt, added.structured.entries[0].createdAt);
    assert.ok(patched.structured.entries[0].updatedAt >= patched.structured.entries[0].createdAt);
    assert.deepEqual(patched.structured.entries[0].tags, ["infra"]);
    // The rewrite leaves one line per entry, not an append-only history of the edit.
    assert.equal(journalLines(dir, "memory").length, 1);
  });
});

test("patch can replace tags", async () => {
  await withSidecar({}, async (sidecar) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "Use pnpm for JS.", tags: ["js"] });
    const patched = await sidecar.memory(3, { target: "memory", action: "patch", old_text: "pnpm", content: "bun", tags: ["tooling", "js"] });
    assert.deepEqual(patched.structured.entries[0].tags, ["tooling", "js"]);
  });
});

test("remove deletes the whole entry that contains old_text", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "first fact about alpha", tags: ["a"] });
    await sidecar.memory(3, { target: "memory", action: "add", content: "second fact about beta", tags: ["b"] });
    const removed = await sidecar.memory(4, { target: "memory", action: "remove", old_text: "about alpha" });
    assert.equal(removed.isError, false);
    assert.deepEqual(removed.structured.applied[0].action, "remove");
    assert.equal(removed.structured.total, 1);
    assert.equal(removed.structured.entries[0].content, "second fact about beta");
    assert.equal(journalLines(dir, "memory").length, 1);
    assert.match(journalLines(dir, "memory")[0], /about beta/);
  });
});

test("ambiguous old_text (two entries) is refused with current entries and no write", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "alpha one shared token", tags: ["a"] });
    await sidecar.memory(3, { target: "memory", action: "add", content: "beta one shared token", tags: ["b"] });
    const before = journalLines(dir, "memory").length;
    const attempt = await sidecar.memory(4, { target: "memory", action: "patch", old_text: "shared token", content: "replaced" });
    assert.equal(attempt.isError, true);
    assert.equal(attempt.structured.success, false);
    assert.equal(attempt.structured.error.code, "ambiguous_old_text");
    assert.equal(attempt.structured.entries, undefined);
    assert.equal(attempt.structured.current_entries.length, 2);
    assert.equal(attempt.structured.usage.chars, 43);
    assert.equal(attempt.structured.usage.limit, 2200);
    assert.equal(attempt.structured.matches.length, 2);
    assert.match(attempt.result.content[0].text, /ambiguous_old_text/);
    assert.equal(journalLines(dir, "memory").length, before, "a refused patch must not write");
  });
});

test("ambiguous old_text (twice inside one entry) is refused", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "twice twice appears here", tags: ["a"] });
    const before = journalLines(dir, "memory").length;
    const attempt = await sidecar.memory(3, { target: "memory", action: "patch", old_text: "twice", content: "once" });
    assert.equal(attempt.isError, true);
    assert.equal(attempt.structured.error.code, "ambiguous_old_text");
    assert.equal(attempt.structured.matches.length, 1);
    assert.equal(attempt.structured.matches[0].occurrences, 2);
    assert.equal(journalLines(dir, "memory").length, before);
  });
});

test("missing old_text is a structured not-found error with the current entries", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "only this fact", tags: ["a"] });
    const before = journalLines(dir, "memory").length;
    const attempt = await sidecar.memory(3, { target: "memory", action: "remove", old_text: "not present" });
    assert.equal(attempt.isError, true);
    assert.equal(attempt.structured.error.code, "old_text_not_found");
    assert.equal(attempt.structured.current_entries.length, 1);
    assert.equal(journalLines(dir, "memory").length, before);
  });
});

test("a batch prunes and adds in one atomic call checked on the final result", async () => {
  await withSidecar({ KEEL_MEMORY_MAX_CHARS: "80" }, async (sidecar, dir) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "obsolete fact that must go", tags: ["old"] });
    await sidecar.memory(3, { target: "memory", action: "add", content: "keeper fact", tags: ["keep"] });
    // 26 + 11 = 37 of 80 chars are used before the call. The batch removes 26
    // and adds 32, so the final size is 43 and fits; a per-operation check that
    // ran the add first would have refused it at 26 + 11 + 32 = 69 only after
    // the remove — the point is that only the final result is checked.
    const batch = await sidecar.memory(4, {
      target: "memory",
      operations: [
        { action: "remove", old_text: "obsolete fact" },
        { action: "add", content: "brand new fact of thirty chars!!", tags: ["new"] },
      ],
    });
    assert.equal(batch.isError, false);
    assert.deepEqual(batch.structured.applied.map((item) => item.action), ["remove", "add"]);
    assert.equal(batch.structured.total, 2);
    assert.deepEqual(batch.structured.entries.map((entry) => entry.content), ["keeper fact", "brand new fact of thirty chars!!"]);
    assert.equal(batch.structured.usage.chars, 43);
    assert.equal(journalLines(dir, "memory").length, 2, "a batch persists once, as the final set");
  });
});

test("a batch sees its own earlier operations (add then patch)", async () => {
  await withSidecar({}, async (sidecar) => {
    const batch = await sidecar.memory(2, {
      target: "memory",
      operations: [
        { action: "add", content: "draft value is 10", tags: ["draft"] },
        { action: "patch", old_text: "10", content: "20" },
      ],
    });
    assert.equal(batch.isError, false);
    assert.equal(batch.structured.entries.length, 1);
    assert.equal(batch.structured.entries[0].content, "draft value is 20");
  });
});

test("a batch that fails on its second operation writes nothing (all-or-nothing)", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "alpha shared token", tags: ["a"] });
    await sidecar.memory(3, { target: "memory", action: "add", content: "beta shared token", tags: ["b"] });
    const before = journalLines(dir, "memory").length;
    // The first add changes memory, the second patch cannot pin anything: the
    // whole call must roll back, and the error body must show the pre-call store.
    const batch = await sidecar.memory(4, {
      target: "memory",
      operations: [
        { action: "add", content: "a fresh entry the call would keep", tags: ["new"] },
        { action: "patch", old_text: "nowhere in the store", content: "nope" },
      ],
    });
    assert.equal(batch.isError, true);
    assert.equal(batch.structured.error.code, "old_text_not_found");
    assert.equal(batch.structured.current_entries.length, 2, "the error shows the pre-call store, not the half-applied one");
    assert.deepEqual(batch.structured.current_entries.map((entry) => entry.content), ["alpha shared token", "beta shared token"]);
    assert.equal(journalLines(dir, "memory").length, before);
  });
});

test("a batch may resolve a collision it introduces itself (remove then patch)", async () => {
  await withSidecar({}, async (sidecar) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "alpha shared token", tags: ["a"] });
    await sidecar.memory(3, { target: "memory", action: "add", content: "beta shared token", tags: ["b"] });
    const batch = await sidecar.memory(4, {
      target: "memory",
      operations: [
        { action: "remove", old_text: "alpha" },
        { action: "patch", old_text: "shared token", content: "unique token" },
      ],
    });
    assert.equal(batch.isError, false);
    assert.equal(batch.structured.total, 1);
    assert.equal(batch.structured.entries[0].content, "beta unique token");
  });
});

test("overflow is rejected on the final result with entries, usage and projected usage", async () => {
  await withSidecar({ KEEL_MEMORY_MAX_CHARS: "60" }, async (sidecar, dir) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "012345678901234567890123456789012345678901234567890123456789" });
    const before = journalLines(dir, "memory").length;
    const attempt = await sidecar.memory(3, { target: "memory", action: "add", content: "short one" });
    assert.equal(attempt.isError, true);
    assert.equal(attempt.structured.error.code, "budget_exceeded");
    assert.equal(attempt.structured.current_entries.length, 1);
    assert.deepEqual(attempt.structured.usage, { chars: 60, limit: 60, percent: 100 });
    assert.deepEqual(attempt.structured.projected_usage, { chars: 69, limit: 60, percent: 115 });
    assert.equal(journalLines(dir, "memory").length, before, "a rejected add must not write");
  });
});

test("overflow is computed on the batch's final size, not per operation", async () => {
  await withSidecar({ KEEL_MEMORY_MAX_CHARS: "40" }, async (sidecar) => {
    // One add alone (40 chars) plus the store's 5 would exceed 40; the batch
    // removes the 5-char entry first, so the final size is exactly 40 and fits.
    await sidecar.memory(2, { target: "memory", action: "add", content: "12345" });
    const batch = await sidecar.memory(3, {
      target: "memory",
      operations: [
        { action: "remove", old_text: "12345" },
        { action: "add", content: "0123456789012345678901234567890123456789" },
      ],
    });
    assert.equal(batch.isError, false);
    assert.deepEqual(batch.structured.usage, { chars: 40, limit: 40, percent: 100 });
  });
});

test("the env budget override clamps at the 64 KiB hard ceiling", async () => {
  await withSidecar({ KEEL_MEMORY_MAX_CHARS: "999999" }, async (sidecar) => {
    const { structured } = await sidecar.memory(2, { target: "memory", action: "add", content: "x" });
    assert.equal(structured.usage.limit, 64 * 1024);
  });
});

test("a single content larger than the hard ceiling is refused as invalid arguments", async () => {
  await withSidecar({}, async (sidecar) => {
    const frame = await sidecar.request(2, "tools/call", {
      name: "memory",
      arguments: { target: "memory", action: "add", content: "x".repeat(64 * 1024 + 1) },
    });
    assert.equal(frame.error.code, -32602);
  });
});

test("remove rejects content and tags (they belong to add/patch)", async () => {
  await withSidecar({}, async (sidecar) => {
    const frame = await sidecar.request(2, "tools/call", {
      name: "memory",
      arguments: { target: "memory", action: "remove", old_text: "x", content: "y" },
    });
    assert.equal(frame.error.code, -32602);
  });
});

test("a batch of 32 operations applies (the documented maximum)", async () => {
  await withSidecar({ KEEL_MEMORY_MAX_CHARS: "2000" }, async (sidecar, dir) => {
    const operations = [];
    for (let index = 0; index < 32; index += 1) operations.push({ action: "add", content: `fact number ${index}`, tags: ["bulk"] });
    const batch = await sidecar.memory(2, { target: "memory", operations });
    assert.equal(batch.isError, false);
    assert.equal(batch.structured.total, 32);
    assert.equal(journalLines(dir, "memory").length, 32);
  });
});

test("33 operations is refused before any work (documented maximum)", async () => {
  await withSidecar({ KEEL_MEMORY_MAX_CHARS: "4000" }, async (sidecar, dir) => {
    const operations = [];
    for (let index = 0; index < 33; index += 1) operations.push({ action: "add", content: `fact ${index}` });
    const frame = await sidecar.request(2, "tools/call", { name: "memory", arguments: { target: "memory", operations } });
    assert.equal(frame.error.code, -32602);
    assert.equal(journalLines(dir, "memory").length, 0);
  });
});

test("the two targets never leak into each other", async () => {
  await withSidecar({}, async (sidecar) => {
    await sidecar.memory(2, { target: "user", action: "add", content: "user-only fact about keel" });
    await sidecar.memory(3, { target: "memory", action: "add", content: "agent-only fact about keel" });
    const userScoped = await sidecar.recall(4, { target: "user", query: "keel" });
    assert.equal(userScoped.structured.count, 1);
    assert.equal(userScoped.structured.entries[0].target, "user");
    assert.equal(userScoped.structured.entries[0].content, "user-only fact about keel");
    // A patch scoped to the wrong target cannot reach the other journal.
    const wrongTarget = await sidecar.memory(5, { target: "memory", action: "remove", old_text: "user-only fact" });
    assert.equal(wrongTarget.isError, true);
    assert.equal(wrongTarget.structured.error.code, "old_text_not_found");
  });
});

test("the journal file is created with owner-only permissions", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "permissions check" });
    const { statSync } = await import("node:fs");
    const mode = statSync(path.join(dir, "memory.ndjson")).mode & 0o777;
    assert.equal(mode, 0o600);
  });
});
