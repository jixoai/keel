// The partial side channel's incremental contract (issue #117 and its review).
//
// `keel serve` publishes token frames as `event: partial` with the real
// upstream shape `{"type":"assistant.delta","delta":"<suffix>","at":…}`
// (internal/harnessext/streamtee.go `publishDelta`). The renderer's contract is
// different: `onPartial({text})` is the *whole* text so far
// (packages/chat-surface/src/types.ts `EventSource.stream`). This test drives
// the real SSE parser with the real frame shape and asserts the seam converts
// one into the other: every frame carries the earlier blocks plus the new
// delta, so `AssistantText` never shows only the newest fragment.
//
// On v0.12.0 the transport copied `delta` into `text` verbatim, so the first
// assertion saw `"第一行说明。\nsecond line\n\n"` alone and failed.
//
// Every subscription is cancelled before the test ends: the transport
// reschedules a reconnect after a normal stream end (400ms, doubling), and a
// leaked subscription would keep a timer alive for the rest of the run.
import { expect, test } from "nsh/test";
import { KeelHttp, type FetchLike } from "./http";
import { createCoreEngine } from "./core";

const encoder = new TextEncoder();

/** One SSE frame, exactly as `internal/harnessapi/partials.go` writes it. */
const partialFrame = (payload: unknown) =>
  `event: partial\ndata: ${JSON.stringify(payload)}\n\n`;

const assistantDelta = (delta: string) =>
  partialFrame({ type: "assistant.delta", delta, at: "2026-12-09T00:00:00Z" });

/** A provider rewrite: the whole current text, marked `replace`. */
const assistantReplace = (text: string) =>
  partialFrame({ type: "assistant.delta", delta: text, replace: true, at: "2026-12-09T00:00:00Z" });

/** A body whose `read()` answers the given chunks, so a frame can also be
 * split across two network reads (the parser buffers across them). */
const bodyOf = (chunks: string[]) => {
  let at = 0;
  return {
    getReader: () => ({
      read: async () => {
        if (at >= chunks.length) return { done: true, value: undefined };
        const value = encoder.encode(chunks[at]!);
        at += 1;
        return { done: false, value };
      },
      cancel: async () => {},
      releaseLock: () => {},
    }),
  };
};

const json = (body: unknown): Response =>
  new Response(JSON.stringify(body), { status: 200, headers: { "content-type": "application/json" } });

/** The real transport over a sequence of scripted responses: one response per
 * connection. `served` counts them, so a reconnect gets the next one (and an
 * empty body after they run out — no replayed deltas). */
const sourceWith = (responses: string[][]) => {
  let served = 0;
  const fetchImpl: FetchLike = async (input) => {
    const url = String(input);
    if (url.includes("/events/stream")) {
      const chunks = responses[served] ?? [];
      served += 1;
      return { ok: true, status: 200, body: bodyOf(chunks), text: async () => "" } as unknown as Response;
    }
    if (url.includes("/events?")) return json({ events: [] });
    return json({});
  };
  return new KeelHttp("", fetchImpl).source("s-1");
};

/** Wait for the stream to consume the scripted frames (the transport is async). */
const settle = async (until: () => boolean, budget = 3000) => {
  const start = Date.now();
  while (!until() && Date.now() - start < budget) await new Promise((r) => setTimeout(r, 10));
};

/** Collect the frames one subscription delivers, then cancel it. The cancel
 * runs before the assertions so a failing expectation still tears the stream
 * down (no reconnect timer survives the test). */
const collect = async (responses: string[][], stop: (texts: string[]) => boolean) => {
  const texts: string[] = [];
  const cancel = sourceWith(responses).stream({
    after: 0,
    partials: true,
    onEvent: () => {},
    onPartial: (p) => texts.push(p.text),
    onState: () => {},
  });
  try {
    await settle(() => stop(texts));
    return texts;
  } finally {
    cancel();
  }
};

test("上游 delta 帧累积成一份增长的整段文本（旧行为只剩最后一片）", async () => {
  const deltas = [
    "## 发布检查\n\n",
    "第一行说明。\nsecond line\n\n",
    "- 中文与 English 混排\n",
    "```ts\nconst ready = true;\n",
    "console.log(ready);\n```\n",
  ];
  const texts = await collect(
    [deltas.map(assistantDelta)],
    (seen) => seen.length === deltas.length,
  );
  // One frame per delta, and each one is the whole reply so far: the earlier
  // paragraph, the list and the open fence stay on screen while the next
  // delta arrives.
  const expected = deltas.map((_, index) => deltas.slice(0, index + 1).join(""));
  expect(texts).toEqual(expected);
  // The regression the Owner saw: the last frame is not the last fragment.
  expect(texts[texts.length - 1]!.startsWith("## 发布检查")).toBe(true);
});

test("thinking.delta 与 mcp.progress 帧不会替换或清空回答正文", async () => {
  const texts = await collect(
    [
      [
        assistantDelta("你好"),
        partialFrame({ type: "thinking.delta", delta: "先检查发布清单。" }),
        partialFrame({ type: "mcp.progress", messageId: "call-1", progress: 1, total: 3, at: "2026-12-09T00:00:00Z" }),
        assistantDelta("，世界"),
      ],
    ],
    (seen) => seen.length > 0 && seen[seen.length - 1] === "你好，世界",
  );
  expect(texts).toEqual(["你好", "你好，世界"]);
});

test("provider 改写（replace 帧）替换累积，而不是把两份草稿拼起来", async () => {
  // The server marks a non-prefix provider partial with `replace`; appending
  // it would render `draftcorrected full`.
  const texts = await collect(
    [[assistantDelta("draft"), assistantReplace("corrected full"), assistantDelta("!")]],
    (seen) => seen.length === 3,
  );
  expect(texts).toEqual(["draft", "corrected full", "corrected full!"]);
});

test("改写为空（replace + 空文本）清空草稿，后续 delta 从头累积", async () => {
  // The provider withdrew its draft. Dropping the empty frame would make the
  // next delta append to text that no longer exists.
  const texts = await collect(
    [[assistantDelta("draft"), assistantReplace(""), assistantDelta("fresh")]],
    (seen) => seen.length === 3,
  );
  expect(texts).toEqual(["draft", "", "fresh"]);
});

test("run.failed 也重置累积（与 run.finished 同一契约）", async () => {
  const texts = await collect(
    [
      [
        assistantDelta("失败回合的草稿"),
        `id: 9\nevent: run.failed\ndata: ${JSON.stringify({ stopReason: "error", errorMessage: "upstream timeout" })}\n\n`,
        assistantDelta("下一回合"),
      ],
    ],
    (seen) => seen.length > 0 && seen[seen.length - 1] === "下一回合",
  );
  expect(texts).toEqual(["失败回合的草稿", "下一回合"]);
});

test("committed assistant.message 之后重新开始累积（多步工具回合）", async () => {
  const texts = await collect(
    [
      [
        assistantDelta("第一步"),
        `id: 7\nevent: assistant.message\ndata: ${JSON.stringify({
          content: [{ type: "text", text: "第一步" }],
          stopReason: "tool_use",
        })}\n\n`,
        assistantDelta("第二步"),
      ],
    ],
    (seen) => seen.length > 0 && seen[seen.length - 1] === "第二步",
  );
  expect(texts).toEqual(["第一步", "第二步"]);
});

test("帧跨网络读取边界时仍按一个 delta 累积", async () => {
  const whole = assistantDelta("```ts\nconst a = 1;\n");
  const cut = Math.floor(whole.length / 2);
  const texts = await collect(
    [[assistantDelta("说明\n\n"), whole.slice(0, cut), whole.slice(cut)]],
    (seen) => seen.length === 2,
  );
  expect(texts).toEqual(["说明\n\n", "说明\n\n```ts\nconst a = 1;\n"]);
});

test("断线重连：服务端 resume 快照补回断线期间的增量，再续接后续 delta", async () => {
  // Connection 1 delivers the first delta and then ends (a proxy cut). One
  // delta is published while the client is disconnected: frame by frame it is
  // unreplayable, but the server folds it into the resume snapshot that opens
  // connection 2. The client must adopt that snapshot (Replace) and then append
  // the live suffix, so the preview resumes as one text.
  const first = [[assistantDelta("段落一。")]];
  const second = [[assistantReplace("段落一。断线期间的增量。"), assistantDelta("续接。")]];
  const texts: string[] = [];
  const source = sourceWith([...first, ...second]);
  const cancel = source.stream({
    after: 0,
    partials: true,
    onEvent: () => {},
    onPartial: (p) => texts.push(p.text),
    onState: () => {},
  });
  try {
    await settle(() => texts.length > 0 && texts[texts.length - 1] === "段落一。续接。" || texts.length >= 3, 6000);
  } finally {
    cancel();
  }
  // The first delta, then the resumed whole text, then the live suffix.
  expect(texts.slice(0, 1)).toEqual(["段落一。"]);
  expect(texts).toContain("段落一。断线期间的增量。");
  expect(texts[texts.length - 1]).toBe("段落一。断线期间的增量。续接。");
});

test("断线重连遇到空改写：resume 空 replace 清掉草稿，不会拼成 draftfresh", async () => {
  // Connection 1 saw "draft"; the provider then withdrew it (an empty rewrite
  // arrived while the client was disconnected). The server resumes with an
  // empty Replace frame; adopting it clears the accumulator, so the next live
  // suffix produces "fresh", not "draftfresh".
  const texts: string[] = [];
  const source = sourceWith([
    [assistantDelta("draft")],
    [assistantReplace(""), assistantDelta("fresh")],
  ]);
  const cancel = source.stream({
    after: 0,
    partials: true,
    onEvent: () => {},
    onPartial: (p) => texts.push(p.text),
    onState: () => {},
  });
  try {
    await settle(() => texts.length === 3, 6000);
  } finally {
    cancel();
  }
  expect(texts).toEqual(["draft", "", "fresh"]);
});

test("引擎消费同一份累积文本：partial() 是整段而不是最后一片", async () => {
  const deltas = ["段落一。\n\n", "段落二。\n\n", "```ts\nopen fence\n"];
  const engine = createCoreEngine("s-1");
  await engine.attach(sourceWith([deltas.map(assistantDelta)]), true);
  try {
    const whole = deltas.join("");
    await settle(() => engine.partialText() === whole);
    expect(engine.partialText()).toBe(whole);
    expect(engine.partialText()?.includes("段落一。")).toBe(true);
  } finally {
    engine.detach();
  }
});
