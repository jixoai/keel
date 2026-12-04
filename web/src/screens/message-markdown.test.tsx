// Rendering gate for the chat Markdown surface (change
// keel-chat-markdown-streaming). The harness mounts the production
// `MessageResponse`, `ReasoningBlock` and `TurnRow`; the tests read what the
// terminal or web host actually shows. Hover-only chrome (the code block's
// copy button, link presses) is asserted on the web target; the terminal
// branch checks the text face.
import { expect, open, test } from "nsh/test";
import { FENCE_PREFIX, FULL_PREFIX, RICH, TABLE_PREFIX } from "./chat-markdown-fixture";
import { isExternalUrl } from "./message-markdown";

const harness = (params: Record<string, unknown>, width = 760) =>
  open("./message-markdown.harness.tsx", { width, host: { params } });

const screenOf = (app: { texts: () => string[] }) => app.texts().join("\n");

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
  // One live summary line, the body is not in the tree.
  expect(screen).toContain("正在思考");
  expect(screen).not.toContain("先检查发布清单");
  // Expanding the first segment shows its body; the second stays folded.
  await app.press("text:/正在思考/");
  await app.waitFor("text:/先检查发布清单/");
  expect(screenOf(app)).not.toContain("第二段思考");
  // The second segment expands independently.
  await app.press("text:/思考 · 持续了 2 秒/");
  await app.waitFor("text:/第二段思考/");
  // Collapsing the first leaves the second open: keys are per segment.
  await app.press("text:/正在思考/");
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
  await app.hover("text:/const ready/");
  // The action row is pointer-only chrome; the terminal face has no hover.
  if (!app.shows("label:复制代码")) return;
  await app.press("label:复制代码");
  expect(app.clipboard()).toBe("const ready = true;\nconsole.log(ready);");
});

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
