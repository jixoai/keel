// recall: keyword scoring (tag hits above body hits), tag filters, time
// windows, recent mode, limit bounds and the "zero matches is not an error"
// rule. Each test seeds a fresh pair of journals through the real sidecar.

import test from "node:test";
import assert from "node:assert/strict";
import { Sidecar, tempDir, removeDir } from "./harness.mjs";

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

test("tag hits score above body-only hits", async () => {
  await withSidecar({}, async (sidecar) => {
    // Three shapes of hit: body only (1), tag only (3), tag and body (4).
    await sidecar.memory(2, { target: "memory", action: "add", content: "keel is mentioned in this body", tags: ["release"] });
    await sidecar.memory(3, { target: "memory", action: "add", content: "a body about something else", tags: ["keel"] });
    await sidecar.memory(4, { target: "memory", action: "add", content: "the tag and the body both say keel", tags: ["keel"] });
    const recalled = await sidecar.recall(5, { query: "keel", target: "memory" });
    assert.equal(recalled.isError, false);
    assert.equal(recalled.structured.count, 3);
    const scores = recalled.structured.entries.map((entry) => entry.score);
    assert.deepEqual(scores, [4, 3, 1], "tag+body > tag only > body only");
    const texts = recalled.structured.entries.map((entry) => entry.content);
    assert.equal(texts[0], "the tag and the body both say keel");
  });
});

test("both targets are searched by default and tagged by target", async () => {
  await withSidecar({}, async (sidecar) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "keel runs the sidecar", tags: ["keel"] });
    await sidecar.memory(3, { target: "user", action: "add", content: "the user works on keel", tags: ["keel"] });
    const all = await sidecar.recall(4, { query: "keel" });
    assert.equal(all.structured.count, 2);
    assert.deepEqual(all.structured.entries.map((entry) => entry.target).sort(), ["memory", "user"]);
    assert.equal(all.structured.filters.target, "all");

    const userOnly = await sidecar.recall(5, { query: "keel", target: "user" });
    assert.equal(userOnly.structured.count, 1);
    assert.equal(userOnly.structured.entries[0].target, "user");
  });
});

test("tags filter requires every listed tag (AND)", async () => {
  await withSidecar({}, async (sidecar) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "one", tags: ["a", "b"] });
    await sidecar.memory(3, { target: "memory", action: "add", content: "two", tags: ["a"] });
    await sidecar.memory(4, { target: "memory", action: "add", content: "three", tags: ["b"] });
    const both = await sidecar.recall(5, { tags: ["a", "b"], target: "memory" });
    assert.equal(both.structured.count, 1);
    assert.equal(both.structured.entries[0].content, "one");
    const justA = await sidecar.recall(6, { tags: ["a"], target: "memory", mode: "recent" });
    assert.equal(justA.structured.count, 2);
  });
});

test("a keyword query and tags combine (AND)", async () => {
  await withSidecar({}, async (sidecar) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "alpha release notes", tags: ["release"] });
    await sidecar.memory(3, { target: "memory", action: "add", content: "beta build notes", tags: ["build"] });
    const queryAndTag = await sidecar.recall(4, { query: "notes", tags: ["release"] });
    assert.equal(queryAndTag.structured.count, 1);
    assert.equal(queryAndTag.structured.entries[0].content, "alpha release notes");
  });
});

test("since and until are inclusive ISO/epoch bounds", async () => {
  await withSidecar({}, async (sidecar) => {
    const added = await sidecar.memory(2, { target: "memory", action: "add", content: "boundary fact", tags: ["time"] });
    const createdAt = added.structured.entries[0].createdAt;
    const before = new Date(Date.parse(createdAt) - 1000).toISOString();
    const after = new Date(Date.parse(createdAt) + 1000).toISOString();

    const inside = await sidecar.recall(3, { since: before, until: after, target: "memory" });
    assert.equal(inside.structured.count, 1, "a window containing the entry matches");

    const tooLate = await sidecar.recall(4, { since: after, target: "memory" });
    assert.equal(tooLate.structured.count, 0, "since after the entry excludes it");

    const tooEarly = await sidecar.recall(5, { until: before, target: "memory" });
    assert.equal(tooEarly.structured.count, 0, "until before the entry excludes it");

    // Epoch milliseconds are accepted too.
    const epoch = await sidecar.recall(6, { since: Date.parse(before), until: Date.parse(after), target: "memory" });
    assert.equal(epoch.structured.count, 1);
  });
});

test("an inverted window is invalid arguments", async () => {
  await withSidecar({}, async (sidecar) => {
    const frame = await sidecar.request(2, "tools/call", {
      name: "recall",
      arguments: { since: "2026-12-02T00:00:00.000Z", until: "2026-12-01T00:00:00.000Z" },
    });
    assert.equal(frame.error.code, -32602);
  });
});

test("recent mode returns newest first regardless of query", async () => {
  await withSidecar({}, async (sidecar) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "first written" });
    await new Promise((resolve) => setTimeout(resolve, 5));
    await sidecar.memory(3, { target: "memory", action: "add", content: "second written" });
    await new Promise((resolve) => setTimeout(resolve, 5));
    await sidecar.memory(4, { target: "memory", action: "add", content: "third written" });
    const recent = await sidecar.recall(5, { mode: "recent", target: "memory" });
    assert.deepEqual(recent.structured.entries.map((entry) => entry.content), ["third written", "second written", "first written"]);
    assert.equal(recent.structured.tokens.length, 0, "recent mode ignores the query tokens");
  });
});

test("limit is applied after scoring and reported with totalMatches", async () => {
  await withSidecar({}, async (sidecar) => {
    for (let index = 0; index < 5; index += 1) {
      await sidecar.memory(2 + index, { target: "memory", action: "add", content: `note ${index} about keel` });
    }
    const limited = await sidecar.recall(10, { query: "keel", target: "memory", limit: 2 });
    assert.equal(limited.structured.count, 2);
    assert.equal(limited.structured.totalMatches, 5);
    const defaulted = await sidecar.recall(11, { query: "keel", target: "memory" });
    assert.equal(defaulted.structured.count, 5, "the default limit of 10 covers five entries");
  });
});

test("zero matches is count 0 without isError", async () => {
  await withSidecar({}, async (sidecar) => {
    await sidecar.memory(2, { target: "memory", action: "add", content: "only a note about deploy" });
    const recalled = await sidecar.recall(3, { query: "kubernetes operator", target: "memory" });
    assert.equal(recalled.isError, false, "no match must not be an error");
    assert.equal(recalled.structured.count, 0);
    assert.equal(recalled.structured.totalMatches, 0);
    assert.equal(recalled.structured.totalEntries, 1);
    assert.match(recalled.result.content[0].text, /no memory matched/);
  });
});

test("recall reports per-store usage, corrupt counts and paths", async () => {
  await withSidecar({}, async (sidecar, dir) => {
    await sidecar.memory(2, { target: "user", action: "add", content: "profile fact" });
    const recalled = await sidecar.recall(3, { target: "user" });
    assert.deepEqual(recalled.structured.stores.user.usage, { chars: 12, limit: 1375, percent: 0.9 });
    assert.equal(recalled.structured.stores.user.corruptLines, 0);
    assert.ok(recalled.structured.stores.user.path.startsWith(dir));
    assert.equal(recalled.structured.stores.memory.entries, 0);
  });
});

test("non-ASCII content is measured in code points, not UTF-16 units", async () => {
  await withSidecar({ KEEL_MEMORY_MAX_CHARS: "12" }, async (sidecar) => {
    // Four emoji are four code points (eight UTF-16 units). The content
    // "😀😀😀😀 1234" is 9 code points but would be 13 UTF-16 units, so a
    // UTF-16-based budget would have refused it. The add must succeed and
    // report 9.
    const content = "😀😀😀😀 1234";
    const added = await sidecar.memory(2, { target: "memory", action: "add", content });
    assert.equal(added.isError, false);
    assert.equal(added.structured.usage.chars, 9);
    assert.equal([...content].length, 9);
    assert.equal(content.length, 13);
    // Fill to exactly 12, then one more code point must overflow.
    const exactly = await sidecar.memory(3, { target: "memory", action: "add", content: "abc" });
    assert.equal(exactly.isError, false);
    assert.equal(exactly.structured.usage.chars, 12);
    const overflow = await sidecar.memory(4, { target: "memory", action: "add", content: "x" });
    assert.equal(overflow.isError, true);
    assert.equal(overflow.structured.error.code, "budget_exceeded");
    assert.equal(overflow.structured.projected_usage.chars, 13);
  });
});
