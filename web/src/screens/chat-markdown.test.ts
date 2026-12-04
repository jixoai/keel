// Fixture gate for the chat Markdown pipeline (change
// keel-chat-markdown-streaming). The parser is `TextView`'s (nsh 0.8), so the
// assertions are on the document it produces from each streamed prefix, not on
// a second Markdown implementation. The reference for normalization is
// huacnlee/noop@b0b46c7 app/markdown.test.ts (MIT).
import { expect, test } from "nsh/test";
import { TextView, type TextViewBlock } from "nsh/base";
import { chatMarkdown } from "./chat-markdown";

const options = { math: false, html: true, streaming: true } as const;

const parse = (text: string) => TextView.parse(chatMarkdown(text, true), options);
const types = (text: string): string[] => parse(text).blocks.map((block) => block.type);

const FENCE = "说明：\n\n```ts\nconst a = 1;\nconst b = 2;\n```\n\n完成。";
const TABLE = "对照表：\n\n| 项目 | 状态 |\n|---|---|\n| 构建 | 通过 |\n| 签名 | 通过 |\n\n完成。";
const LIST = "步骤：\n\n1. 构建\n2. 签名\n3. 发布\n\n完成。";
const NESTED = "- 一级\n  - 二级\n  - 另一个二级\n- 收尾";
const QUOTE = "引用：\n\n> 第一行\n> 第二行\n\n完成。";
const LINK = "见 https://example.com/a/very/long/path?q=1&lang=zh-CN 与 [文档](https://example.com/docs)。";
const MIXED =
  '**重点**：\n\n- 中文与 English 混排，链接 https://example.com/a/very/long/path?q=1\n- `code` 与 **粗体**\n\n```json\n{"a":1}\n```';

test("single newlines become hard breaks in chat", () => {
  expect(chatMarkdown("第一行\nsecond line")).toBe("第一行  \nsecond line");
  expect(chatMarkdown("one\ntwo\n\nthree")).toBe("one  \ntwo\n\nthree");
  // An explicit hard break is left as written, never doubled.
  expect(chatMarkdown("one  \ntwo")).toBe("one  \ntwo");
  expect(chatMarkdown("one\\\ntwo")).toBe("one\\\ntwo");
});

test("table rows keep plain newlines, so the table still parses", () => {
  expect(chatMarkdown(TABLE)).toBe(TABLE);
  // A table interrupting a paragraph keeps the newline before its header.
  const tight = "Summary:\n| a | b |\n|---|---|\n| 1 | 2 |";
  expect(chatMarkdown(tight)).toBe(tight);
  const doc = TextView.parse(chatMarkdown(TABLE), { math: false, html: true });
  expect(doc.blocks[1]?.type).toBe("table");
});

test("lists keep their own line structure", () => {
  expect(chatMarkdown(NESTED)).toBe(NESTED);
  expect(chatMarkdown("1. 构建\n2. 签名")).toBe("1. 构建\n2. 签名");
  const doc = TextView.parse(chatMarkdown(NESTED), options);
  const list = doc.blocks[0] as Extract<TextViewBlock, { type: "list" }>;
  expect(list.type).toBe("list");
  expect(list.items).toHaveLength(2);
  expect(list.items[0]?.children[0]?.type).toBe("paragraph");
});

test("a closed fence is byte-exact, and an unclosed fence is code while it streams", () => {
  expect(chatMarkdown(FENCE)).toBe(FENCE);
  const open = "说明：\n\n```ts\nconst a = 1;\nconst b = 2;";
  expect(chatMarkdown(open, true)).toBe(open);
  const doc = parse(open);
  const block = doc.blocks.find((item) => item.type === "codeBlock");
  expect(block?.type).toBe("codeBlock");
  if (block?.type === "codeBlock") {
    expect(block.language).toBe("ts");
    // no chat hard-break spaces injected into the code
    expect(block.code).toBe("const a = 1;\nconst b = 2;");
  }
});

test("streaming edge frames keep a block instead of an empty document", () => {
  expect(chatMarkdown("```ts", true)).toBe("```ts\n");
  expect(chatMarkdown("- ", true)).toBe("- \n");
  expect(chatMarkdown("1. ", true)).toBe("1. \n");
  expect(chatMarkdown("> ", true)).toBe("> \n");
  // Committed text is never padded.
  expect(chatMarkdown("```ts", false)).toBe("```ts");
  expect(chatMarkdown("- ", false)).toBe("- ");
});

test("a streamed table never regresses from table to paragraph", () => {
  let sawTable = false;
  for (let i = 1; i <= TABLE.length; i += 1) {
    const current = types(TABLE.slice(0, i));
    if (current.includes("table")) sawTable = true;
    if (sawTable) expect(current).toContain("table");
  }
});

test("a streamed fence never regresses from code to plain text", () => {
  let sawCode = false;
  for (let i = 1; i <= FENCE.length; i += 1) {
    const current = types(FENCE.slice(0, i));
    if (current.includes("codeBlock")) sawCode = true;
    if (sawCode) expect(current).toContain("codeBlock");
  }
});

test("streamed lists and quotes never regress", () => {
  for (const [fixture, expected] of [
    [LIST, "list"],
    [NESTED, "list"],
    [QUOTE, "blockquote"],
  ] as const) {
    let saw = false;
    for (let i = 1; i <= fixture.length; i += 1) {
      const current = types(fixture.slice(0, i));
      if (current.includes(expected)) saw = true;
      if (saw) expect(current).toContain(expected);
    }
  }
});

test("the document never collapses once the reply has content", () => {
  for (const fixture of [FENCE, TABLE, LIST, NESTED, QUOTE, LINK, MIXED]) {
    let sawContent = false;
    for (let i = 1; i <= fixture.length; i += 1) {
      const current = parse(fixture.slice(0, i));
      if (current.blocks.length > 0) sawContent = true;
      if (sawContent) expect(current.blocks.length).toBeGreaterThan(0);
    }
  }
});

test("long links and mixed zh/en stay visible through every prefix", () => {
  let sawLink = false;
  let sawChinese = false;
  let sawEnglish = false;
  for (let i = 1; i <= LINK.length; i += 1) {
    const prefix = LINK.slice(0, i);
    const current = parse(prefix);
    const text = TextView.plainText(current);
    if (text.includes("文档")) sawChinese = true;
    if (text.includes("example.com")) sawEnglish = true;
    for (const block of current.blocks) {
      if (block.type === "paragraph") {
        for (const inline of block.content) if (inline.type === "link") sawLink = true;
      }
    }
    if (sawChinese) expect(TextView.plainText(current)).toContain("文档");
  }
  expect(sawChinese).toBe(true);
  expect(sawEnglish).toBe(true);
  expect(sawLink).toBe(true);
});
