// Rendering gate for the chat Markdown surface (change
// keel-chat-markdown-streaming). The harness mounts the production
// `MessageResponse`, `ReasoningBlock` and `TurnRow`; the tests read what the
// terminal or web host actually shows. Hover-only chrome (the code block's
// copy button, link presses) is asserted on the web target; the terminal
// branch checks the text face.
import { expect, open, test } from "nsh/test";
import type { AccessibilityNode } from "nsh/test";
import { FENCE_PREFIX, FULL_PREFIX, RICH, TABLE_PREFIX } from "./chat-markdown-fixture";
import { isExternalUrl } from "./message-markdown";

const harness = (params: Record<string, unknown>, width = 760) =>
  open("./message-markdown.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width,
    host: { params },
  });

const screenOf = (app: { texts: () => string[] }) => app.texts().join("\n");

/** Reveal a code block's built-in action. Touch idioms show it always; a
 * pointer idiom needs a hover, and a terminal may have neither (then the
 * caller skips the copy assertion). */
const revealCodeAction = async (app: Awaited<ReturnType<typeof harness>>, snippet: string): Promise<boolean> => {
  if (app.shows("label:复制代码")) return true;
  try {
    await app.hover(`text:/${snippet}/`);
  } catch {
    // A phone has no pointer; the action is already visible on touch.
  }
  return app.shows("label:复制代码");
};

test("streamed fence: the open code block keeps its code and text", async () => {
  const app = await harness({ scenario: "response", chars: FENCE_PREFIX, streaming: true });
  const screen = screenOf(app);
  expect(screen).toContain("const ready = true;");
  expect(screen).toContain("console");
  // The heading and the paragraph before the fence are still there.
  expect(screen).toContain("发布检查");
});

test("streamed table: a half table keeps its recognized cells", async () => {
  const app = await harness({ scenario: "response", chars: TABLE_PREFIX, streaming: true });
  const screen = screenOf(app);
  expect(screen).toContain("签名");
  expect(screen).toContain("构建");
  expect(screen).toContain("通过");
});

test("completed response keeps single line breaks and every block", async () => {
  const app = await harness({ scenario: "response", chars: FULL_PREFIX, streaming: false });
  const screen = screenOf(app);
  expect(screen).toContain("第一行说明。\nsecond line");
  expect(screen).toContain("嵌套列表");
  expect(screen).toContain("引用一行");
  expect(screen).toContain("文档");
});

test("reasoning is folded while streaming and expands after completion", async () => {
  const app = await harness({ scenario: "reasoning", streaming: true });
  await app.waitFor("id:reasoning-harness-turn-segment-a");
  const screen = screenOf(app);
  // One live summary line, the body is not in the tree. sg Reasoning: the
  // title is the localized streaming word; the live last line is the detail.
  expect(screen).toContain("正在思考");
  expect(screen).not.toContain("先检查发布清单");
  // Expanding the first segment shows its body; the second stays folded.
  // (sg Reasoning puts testID on its disclosure line; the summary text is
  // inside the line, the settled duration detail is below it.)
  await app.press("id:reasoning-harness-turn-segment-a");
  await app.waitFor("text:/先检查发布清单/");
  expect(screenOf(app)).not.toContain("第二段思考");
  // The settled segment carries its own localized title + duration detail
  // (`conversation.thinking.title` / `.settled`), not sg's English duration.
  expect(screenOf(app)).toContain("推理");
  expect(screenOf(app)).toContain("思考 · 持续了 2 秒");
  // The second segment expands independently, pressed on its own line.
  await app.press("id:reasoning-harness-turn-segment-b");
  await app.waitFor("text:/第二段思考/");
  // Collapsing the first leaves the second open: keys are per segment.
  await app.press("id:reasoning-harness-turn-segment-a");
  await app.waitFor("text:/先检查发布清单/", { state: "gone" });
  await app.waitFor("text:/第二段思考/");
  expect(screenOf(app)).toContain("第二段思考");
});

test("the turn row streams the same Markdown surface", async () => {
  const live = await harness({ scenario: "turn", chars: FENCE_PREFIX, streaming: true });
  const liveScreen = screenOf(live);
  expect(liveScreen).toContain("工作中");
  expect(liveScreen).toContain("const ready = true;");
  // The settled turn replaces the preview in place with the complete answer.
  const settled = await harness({ scenario: "turn", chars: FULL_PREFIX, streaming: false });
  const settledScreen = screenOf(settled);
  expect(settledScreen).toContain("复制回答");
  expect(settledScreen).toContain("嵌套列表");
  expect(settledScreen).not.toContain("工作中");
});

test("code block copy is the renderer's built-in action", async () => {
  const app = await harness({ scenario: "response", chars: FULL_PREFIX, streaming: false });
  if (!(await revealCodeAction(app, "const ready"))) return;
  await app.press("label:复制代码");
  expect(app.clipboard()).toBe("const ready = true;\nconsole.log(ready);");
});

test("container code copies exactly its code, without chat hard breaks", async () => {
  // The list item's paragraph may gain a chat hard break; the fenced,
  // indented or HTML `<pre>` code must reach the clipboard byte for byte in
  // every container, including CRLF input.
  const fixtures: Array<[string, string]> = [
    ["1. run:\n    ```ts\n    const a = 1;\n    const b = 2;\n    ```", "const a = 1;\nconst b = 2;"],
    ["> ```ts\n> const a = 1;\n> const b = 2;\n> ```", "const a = 1;\nconst b = 2;"],
    ["说明\n\n    const a = 1;\n    const b = 2;", "const a = 1;\nconst b = 2;"],
    ["<pre>\nconst a = 1;\nconst b = 2;\n</pre>", "const a = 1;\nconst b = 2;"],
    ["<pre/>\nconst a = 1;\nconst b = 2;", "const a = 1;\nconst b = 2;"],
    ["<div><pre>\nconst a = 1;\nconst b = 2;\n</pre>\n</div>", "const a = 1;\nconst b = 2;"],
    ["<pre>\nconst a = 1;\n</pre/>\nb\nc", "const a = 1;"],
    ["```ts\r\nconst a = 1;\r\nconst b = 2;\r\n```", "const a = 1;\nconst b = 2;"],
  ];
  for (const [text, expected] of fixtures) {
    const app = await harness({ scenario: "response", text });
    await app.waitFor("text:/const a = 1/");
    if (!(await revealCodeAction(app, "const a = 1"))) continue;
    await app.press("label:复制代码");
    expect(app.clipboard()).toBe(expected);
  }
});

test("the partial is replaced by the committed answer in the same row", async () => {
  const app = await harness({ scenario: "transition", chars: FENCE_PREFIX });
  await app.waitFor("text:/工作中/");
  // One live code block while streaming.
  expect(screenOf(app).match(/const ready = true;/g)?.length).toBe(1);
  // The harness commits in place: the partial stops, the committed answer
  // and the settled action line appear, without a second answer row.
  await app.press("id:commit-answer");
  await app.waitFor("text:/复制回答/");
  await app.waitFor("text:/嵌套列表/");
  await app.waitFor("text:/工作中/", { state: "gone" });
  expect(screenOf(app).match(/const ready = true;/g)?.length).toBe(1);
});

test("streaming: 同一段正文只渲染一次——流式预览不重复已提交文本（Owner #759）", async () => {
  // Owner #759: the running turn carried BOTH the committed segment text and
  // a partial preview equal to it (the server's resume snapshot replayed the
  // committed body); the paragraph appeared twice — plain, then with a
  // streaming caret — and the bottom row showed a second copy action. The
  // committed paragraph renders once; the duplicate preview is suppressed.
  const app = await runningHarness("streaming-committed");
  await app.waitFor("text:/Keel/");
  const screen = screenOf(app);
  const paragraph = "我来把这条视频交给 video-knowledge-miner，让它按 skill 中的 S1–S7 流程处理。";
  expect(screen.split(paragraph).length - 1).toBe(1);
  // The tool card stays in the same turn (the running segment's fold): its
  // summary line is present above the answer.
  expect(screen.split("1 个工具，全部完成").length - 1).toBe(1);
  // The running turn's pinned bottom row carries the answer copy (复制回答, the
  // clipboard is the merged answer); the user message's own copy line is
  // suppressed while that answer exists, so exactly ONE copy action is on
  // screen (Owner #759: an isolated 「复制」 above the reply + 「复制回答」).
  // TUI shows actions always; the web case in conversation.web.test.tsx pins
  // the per-message hover reveal.
  expect(app.shows("label:复制回答")).toBe(true);
  expect(app.shows("label:复制")).toBe(false);
  // The tool card stays in the turn: its summary line is present above the
  // answer, and the caption does not repeat the paragraph below it.
  expect(screen.split("1 个工具，全部完成").length - 1).toBe(1);
  expect(screen.split("我来把这条视频交给 video-knowledge-miner").length - 1).toBe(1);
}, 60_000);

test("streaming: 续写已提交正文时只渲染扩展后的流式正文，不重复前缀（Owner #759）", async () => {
  const app = await runningHarness("streaming-extend");
  await app.waitFor("text:/Keel/");
  const screen = screenOf(app);
  const committed = "我来把这条视频交给 video-knowledge-miner，让它按 skill 中的 S1–S7 流程处理。";
  // The streaming preview contains the committed prefix plus the continuation;
  // the committed block itself is not rendered alongside it.
  expect(screen.split("按 skill 中的 S1–S7 流程处理。").length - 1).toBe(1);
  expect(screen).toContain("继续");
  expect(screen.split(committed).length - 1).toBe(1);
}, 60_000);

test("streaming: 流式预览只是已提交正文的严格前缀时，保留完整已提交正文、不渲染截断预览（#759 复核 P1-1）", async () => {
  // Review P1-1: a partial that is only a STRICT PREFIX of the committed text
  // (a new step's first tokens sharing the old prefix) must not replace the
  // longer committed paragraph. The committed body renders in full; the
  // truncated partial is not painted beside it.
  const app = await runningHarness("streaming-prefix");
  await app.waitFor("text:/Keel/");
  const screen = screenOf(app);
  const committed = "我来把这条视频交给 video-knowledge-miner，让它按 skill 中的 S1–S7 流程处理。";
  // The full committed paragraph is on screen exactly once.
  expect(screen.split(committed).length - 1).toBe(1);
  // The partial prefix is not on screen as its own block (on the broken
  // classification it rendered instead of the committed paragraph, or beside
  // it as a second block).
  expect(screen.split("我来把这条视频交给").length - 1).toBe(1);
  // The partial adds nothing to the committed text, so no streaming caret
  // preview block renders.
  expect(screen.split("我来把").length - 1).toBe(1);
}, 60_000);

test("only external schemes leave the app", () => {
  expect(isExternalUrl("https://example.com/docs")).toBe(true);
  expect(isExternalUrl("http://example.com")).toBe(true);
  expect(isExternalUrl("mailto:dev@example.com")).toBe(true);
  expect(isExternalUrl("#section")).toBe(false);
  expect(isExternalUrl("keel://session/abc")).toBe(false);
});

// Keep the fixture pointed at the exact text the harness renders, so a drift
// in this file is a compile-time import problem rather than a silent mismatch.
test("fixture is the harness fixture", () => {
  expect(RICH.startsWith("## 发布检查")).toBe(true);
  expect(FENCE_PREFIX).toBeGreaterThan(TABLE_PREFIX);
  expect(TABLE_PREFIX).toBeGreaterThan(0);
});

// ---- running-turn loading indicator and the timeline labels (issue #601) ----

/** Walk the accessible tree: the running indicator is sg `TurnStatus`, an
 * accessible `role="status"` node with the localized running word (the old
 * #601 spinner was a `progressbar` labelled 加载中; A.8 moved the selector to
 * sg's status line, the visibility gate and timestamps stay #601's). */
const a11yNodes = (app: { accessibility(): AccessibilityNode | null }): AccessibilityNode[] => {
  const out: AccessibilityNode[] = [];
  const walk = (node: AccessibilityNode | null) => {
    if (!node) return;
    out.push(node);
    for (const child of node.children) walk(child);
  };
  walk(app.accessibility());
  return out;
};
const hasRunningSpinner = (app: { accessibility(): AccessibilityNode | null }) =>
  a11yNodes(app).some((node) => node.role === "status" && (node.label ?? "") === "运行中");

const runningHarness = (phase: string, extra: Record<string, unknown> = {}) =>
  open("./message-markdown.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 760,
    host: { params: { scenario: "running", phase, ...extra } },
  });

test("running: 底部行在开字前 / 流式中 / 工具调用中都显示 loading 指示器", async () => {
  for (const phase of ["before", "streaming", "tools"]) {
    const app = await runningHarness(phase);
    await app.waitFor("text:/Keel/");
    expect(`${phase}:${hasRunningSpinner(app)}`).toBe(`${phase}:true`);
  }
});

test("running: 等待审批 / 已完成 / 已停止 / 失败时不显示 loading 指示器", async () => {
  for (const phase of ["waiting", "completed", "interrupted", "failed"]) {
    const app = await runningHarness(phase);
    await app.waitFor("text:/Keel/");
    expect(`${phase}:${hasRunningSpinner(app)}`).toBe(`${phase}:false`);
  }
});

test("running: 工作中显示真实经过时间，思考折叠标题是真实秒数", async () => {
  const app = await runningHarness("tools", { elapsedMs: 12_000 });
  await app.waitFor("text:/工作中/");
  const screen = screenOf(app);
  // The segment started when the user input was committed (12s before now).
  expect(screen).toContain("工作中 12 秒");
  expect(screen).not.toMatch(/工作中 2996/);
  // The real ledger order: input at T0, assistant MessageEnd at T0+2s, tool
  // result at T0+2.6s with durationMs 600 -> the tool started at T0+2s. The
  // segment was seeded from the input commit, so the thinking window is 2s.
  await app.waitFor("text:/思考 · 持续了 2 秒/");
  expect(screen).not.toContain("持续了几秒");
});

test("running: 没有账本时间戳的分段用本地时钟显示工作中秒数", async () => {
  // The projection only seeds startedAt from a plausible input stamp. A log
  // with an unstamped input (timestamp 0 -> seq fallback) has no segment
  // start, so TurnRow keeps its own started-at reference for the running turn
  // and shows the local elapsed instead of the bare 工作中.
  const app = await runningHarness("unstamped", { elapsedMs: 9_000 });
  await app.waitFor("text:/工作中/");
  const screen = screenOf(app);
  expect(screen).toContain("工作中 9 秒");
  expect(screen).not.toContain("工作中\n");
});

test("settled: 已完成回合显示已工作时间与真实思考秒数", async () => {
  const app = await runningHarness("completed");
  await app.waitFor("text:/复制回答/");
  const screen = screenOf(app);
  // Input at T0, first tool at T0+2s -> thinking 2s; the segment spans 6.4s.
  expect(screen).toContain("思考 · 持续了 2 秒");
  expect(screen).not.toContain("持续了几秒");
  expect(screen).toContain("完成, 6.4s");
  // Two work segments (a guide opened the second): the earlier segment's
  // settled header is labelled with its real elapsed span (T0 -> T0+6s).
  const guided = await runningHarness("completed-two");
  await guided.waitFor("text:/已工作/");
  expect(screenOf(guided)).toContain("已工作 6 秒");
});
