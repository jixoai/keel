// Fixture gate for the chat Markdown pipeline (change
// keel-chat-markdown-streaming). The parser is `TextView`'s (nsh 0.8.1), so the
// assertions are on the document it produces from each streamed prefix, not on
// a second Markdown implementation. The reference for normalization is
// huacnlee/noop@b0b46c7 app/markdown.test.ts (MIT).
import { expect, test } from "nsh/test";
import { TextView, type TextViewBlock } from "nsh/base";
import { chatMarkdown } from "./chat-markdown";

const options = { html: true, streaming: true } as const;

const parse = (text: string) => TextView.parse(chatMarkdown(text, { streaming: true }), options);
const types = (text: string): string[] => parse(text).blocks.map((block) => block.type);

/** Every code block, in document order, including code inside quotes/lists. */
const codeBlocks = (blocks: TextViewBlock[]): Extract<TextViewBlock, { type: "codeBlock" }>[] => {
  const found: Extract<TextViewBlock, { type: "codeBlock" }>[] = [];
  const walk = (items: TextViewBlock[]) => {
    for (const block of items) {
      if (block.type === "codeBlock") found.push(block);
      else if (block.type === "blockquote") walk(block.children);
      else if (block.type === "list") for (const item of block.items) walk(item.children);
      else if (block.type === "details") walk(block.children);
    }
  };
  walk(blocks);
  return found;
};

const codeTexts = (text: string, streaming = false): string[] =>
  codeBlocks(TextView.parse(chatMarkdown(text, { streaming }), { html: true, streaming }).blocks).map(
    (block) => block.code,
  );

const FENCE = "说明：\n\n```ts\nconst a = 1;\nconst b = 2;\n```\n\n完成。";
const TABLE = "对照表：\n\n| 项目 | 状态 |\n|---|---|\n| 构建 | 通过 |\n| 签名 | 通过 |\n\n完成。";
const LIST = "步骤：\n\n1. 构建\n2. 签名\n3. 发布\n\n完成。";
const NESTED = "- 一级\n  - 二级\n  - 另一个二级\n- 收尾";
const QUOTE = "引用：\n\n> 第一行\n> 第二行\n\n完成。";
const LINK = "见 https://example.com/a/very/long/path?q=1&lang=zh-CN 与 [文档](https://example.com/docs)。";
const MIXED =
  '**重点**：\n\n- 中文与 English 混排，链接 https://example.com/a/very/long/path?q=1\n- `code` 与 **粗体**\n\n```json\n{"a":1}\n```';

// The code the container fixtures below hold. Every scanner assertion compares
// the parser's own `code`, which is also what the copy action writes.
const CODE = "const a = 1;\nconst b = 2;";
const LIST_FENCE = "1. run:\n    ```ts\n    const a = 1;\n    const b = 2;\n    ```";
const STAR_FENCE = "* run:\n  ```ts\n  const a = 1;\n  const b = 2;\n  ```";
const QUOTE_FENCE = "> ```ts\n> const a = 1;\n> const b = 2;\n> ```";
const NESTED_QUOTE_FENCE = "> > ```ts\n> > const a = 1;\n> > const b = 2;\n> > ```";
const QUOTE_LIST_FENCE = "> - ```ts\n>   const a = 1;\n>   const b = 2;\n>   ```";
const LIST_INDENTED = "- 步骤\n\n      const a = 1;\n      const b = 2;";
const QUOTE_INDENTED = "> 说明\n>\n>     const a = 1;\n>     const b = 2;";
const INDENTED = "说明\n\n    const a = 1;\n    const b = 2;";
const INFO_FENCE = '```ts title="run"\nconst a = 1;\nconst b = 2;\n```';
const INNER_INFO = "```md\n```ts\nconst a = 1;\n```\n```";
const CLOSING_INFO = "```ts\nconst a = 1;\n```js\nconst b = 2;\n```";

// HTML `<pre>` is a code block to TextView too, so it is under the same
// byte contract as fenced/indented code.
const HTML_PRE = "<pre>\nconst a = 1;\nconst b = 2;\n</pre>";
const HTML_PRE_INLINE_START = "<pre>const a = 1;\nconst b = 2;</pre>";
const HTML_PRE_BLANK = "<pre>\nkept\n\n  as written\n</pre>";
const HTML_PRE_QUOTE = "> <pre>\n> first\n> second\n> </pre>";
const HTML_PRE_LIST = "- <pre>\n  first\n  second\n  </pre>";
// `TextView` also parses a `<pre>` element that does not start its line: a
// self-closing tag (a type-7 block) and a `<pre>` inside a div/details block.
const HTML_PRE_SELF_CLOSING = "<pre/>\nconst a = 1;\nconst b = 2;";
const HTML_PRE_DIV = "<div><pre>\nconst a = 1;\nconst b = 2;\n</pre>\n</div>";
const HTML_PRE_DETAILS = "<details><summary>more</summary><pre>\nconst a = 1;\nconst b = 2;\n</pre></details>";
// The closing tag forms HTML5 reads as `</pre>`: slash, space-slash, case,
// whitespace, and a line that ends right after the name.
const HTML_PRE_CLOSE_SLASH = "<pre>\na\n</pre/>\nb\nc";
const HTML_PRE_CLOSE_SPACE_SLASH = "<pre>\na\n</pre />\nb\nc";
const HTML_PRE_CLOSE_CASE = "<pre>\na\n</PRE/>\nb\nc";
const HTML_PRE_CLOSE_TAB = "<pre>\na\n</pre\t>\nb\nc";
const HTML_PRE_CLOSE_EOL = "<pre>\na\n</pre\nb\nc";
const HTML_DIV = "<div>\n第一行\nsecond line\n</div>";
const HTML_PRE_TEXT = "text <pre>a\nb</pre> end";

// CRLF source: TextView parses it as LF, so the scanner must too.
const CRLF_FENCE = "说明：\r\n\r\n```ts\r\nconst a = 1;\r\nconst b = 2;\r\n```\r\n\r\n完成。";
const CRLF_FENCE_LF = "说明：\n\n```ts\nconst a = 1;\nconst b = 2;\n```\n\n完成。";

// A long outer fence holding a shorter inner fence: the inner lines are code.
const LONG_OUTER = "````md\n```\nconst a = 1;\n```\n````";
const LONG_OUTER_CODE = "```\nconst a = 1;\n```";

/** Code blocks of `text` parsed as written (no chat normalization). */
const rawCodeTexts = (text: string, streaming = false): string[] =>
  codeBlocks(TextView.parse(text, { html: true, streaming }).blocks).map((block) => block.code);

/** Every prefix of `fixture`: whenever the raw parser already has a code
 * block, the normalized streaming parse MUST have exactly the same complete
 * `code` values, in order. Every normalized code value MUST be an exact
 * prefix of `finalCode` (no injected spaces, no dropped bytes), and once a
 * prefix has a code block every later prefix MUST keep one. */
const expectCodePrefixes = (fixture: string, finalCode: string) => {
  let sawCode = false;
  let sawRaw = false;
  for (let i = 1; i <= fixture.length; i += 1) {
    const prefix = fixture.slice(0, i);
    const raw = rawCodeTexts(prefix, true);
    const found = codeBlocks(parse(prefix).blocks).map((block) => block.code);
    if (raw.length > 0) {
      sawRaw = true;
      expect(found).toEqual(raw);
    }
    if (found.length > 0) {
      sawCode = true;
      for (const code of found) {
        // No injected byte: the streamed code is an exact prefix of the
        // fixture's final code. (The raw/normalized equality above is the
        // stronger check; a code line may legitimately end in two spaces.)
        expect(finalCode.startsWith(code)).toBe(true);
      }
    }
    if (sawCode) expect(found.length).toBeGreaterThan(0);
  }
  expect(sawCode).toBe(true);
  expect(sawRaw).toBe(true);
};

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
  const doc = TextView.parse(chatMarkdown(TABLE), { html: true });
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
  expect(chatMarkdown(open, { streaming: true })).toBe(open);
  const doc = parse(open);
  const block = doc.blocks.find((item) => item.type === "codeBlock");
  expect(block?.type).toBe("codeBlock");
  if (block?.type === "codeBlock") {
    expect(block.language).toBe("ts");
    // no chat hard-break spaces injected into the code
    expect(block.code).toBe(CODE);
  }
});

test("fences in lists and blockquotes keep their code byte-exact", () => {
  for (const fixture of [LIST_FENCE, STAR_FENCE, QUOTE_FENCE, NESTED_QUOTE_FENCE, QUOTE_LIST_FENCE]) {
    expect(codeTexts(fixture, false)).toEqual([CODE]);
    expect(codeTexts(fixture, true)).toEqual([CODE]);
  }
  // The paragraph before a list fence may gain its chat hard break; the fence
  // and its code must not.
  expect(chatMarkdown(LIST_FENCE)).toContain("    const a = 1;\n    const b = 2;\n    ```");
});

test("indented code blocks are not rewritten", () => {
  for (const fixture of [INDENTED, QUOTE_INDENTED, LIST_INDENTED]) {
    expect(codeTexts(fixture, false)).toEqual([CODE]);
    expect(codeTexts(fixture, true)).toEqual([CODE]);
  }
  // Nothing inside an indented block gets the two-space chat break.
  expect(codeTexts(INDENTED, false)[0]).toBe(CODE);
});

test("info strings open fences, and an info string never closes one", () => {
  expect(chatMarkdown(INFO_FENCE)).toBe(INFO_FENCE);
  expect(codeTexts(INFO_FENCE, false)).toEqual([CODE]);
  // A ` ```js ` line inside a ```ts fence is code, not a close: the lines
  // after it must keep their bytes too.
  expect(chatMarkdown(CLOSING_INFO)).toBe(CLOSING_INFO);
  expect(codeTexts(CLOSING_INFO, false)).toEqual(["const a = 1;\n```js\nconst b = 2;"]);
  // An outer ```md fence's inner ` ```ts ` line is code (an info-string line
  // cannot close the outer fence); the trailing ` ``` ` opens an empty fence.
  expect(chatMarkdown(INNER_INFO)).toBe(INNER_INFO);
  expect(codeTexts(INNER_INFO, false)).toEqual(["```ts\nconst a = 1;", ""]);
  // While streaming, the empty trailing fence is padded so it stays visible
  // instead of disappearing until the next token.
  expect(codeTexts(INNER_INFO, true)).toEqual(["```ts\nconst a = 1;", ""]);
});

test("HTML <pre> blocks keep their code bytes, in any container", () => {
  for (const [fixture, expected] of [
    [HTML_PRE, CODE],
    [HTML_PRE_INLINE_START, CODE],
    [HTML_PRE_SELF_CLOSING, CODE],
    [HTML_PRE_DIV, CODE],
    [HTML_PRE_DETAILS, CODE],
    [HTML_PRE_BLANK, "kept\n\n  as written"],
    [HTML_PRE_QUOTE, "first\nsecond"],
    [HTML_PRE_LIST, "first\nsecond"],
  ] as const) {
    // Neither the committed nor the streaming normalization rewrites the
    // block (no hard-break spaces on its opening line, blank lines or end).
    expect(chatMarkdown(fixture, {})).toBe(fixture);
    expect(chatMarkdown(fixture, { streaming: true })).toBe(fixture);
    expect(codeTexts(fixture, false)).toEqual([expected]);
    expect(codeTexts(fixture, true)).toEqual([expected]);
  }
});

test("HTML </pre> closing forms end the block and let prose keep chat breaks", () => {
  for (const fixture of [
    HTML_PRE_CLOSE_SLASH,
    HTML_PRE_CLOSE_SPACE_SLASH,
    HTML_PRE_CLOSE_CASE,
    HTML_PRE_CLOSE_TAB,
    HTML_PRE_CLOSE_EOL,
  ]) {
    // The paragraph after the closing tag is prose: its newline is a chat
    // break, while the code keeps exactly `a`.
    expect(chatMarkdown(fixture)).toContain("b  \nc");
    expect(chatMarkdown(fixture, { streaming: true })).toContain("b  \nc");
    expect(codeTexts(fixture, false)).toEqual(["a"]);
    expect(codeTexts(fixture, true)).toEqual(["a"]);
  }
  // `</pre` at the end of its line is a close too (HTML5 ends the tag there).
  const eol = "<pre>\na\n</pre";
  expect(chatMarkdown(eol)).toBe(eol);
  expect(codeTexts(eol, false)).toEqual(["a"]);
});

test("a blank line ends an embedded <pre> where TextView ends the HTML block", () => {
  // `<div><pre>` is HTML block type 6, which stops at the blank line: only
  // `kept` is code, and the lines after the blank line are Markdown again.
  const fixture = "<div><pre>\nkept\n\n  as written\n</pre>";
  expect(codeTexts(fixture, false)).toEqual(["kept"]);
  expect(codeTexts(fixture, true)).toEqual(["kept"]);
  expect(chatMarkdown(fixture)).toContain("as written  \n</pre>");
});

test("ordinary HTML and inline <pre> content still get chat line breaks", () => {
  // A non-`pre` HTML container is prose to chat normalization: its single
  // newlines still read as chat line breaks.
  expect(chatMarkdown(HTML_DIV)).toContain("第一行  \nsecond line");
  expect(rawCodeTexts(HTML_DIV)).toEqual([]);
  // An inline `<pre>` does not start a block, so it is not marked as code.
  expect(chatMarkdown(HTML_PRE_TEXT)).toBe("text <pre>a  \nb</pre> end");
  expect(rawCodeTexts(HTML_PRE_TEXT)).toEqual([]);
  // A `<pre>` in an attribute, a comment or a raw-text element is text, not
  // an element: its lines keep chat breaks and produce no code block.
  for (const fixture of [
    '<div title="<pre>">\ntext\nsecond line',
    "<!--\n<pre>\na\n</pre>\n-->",
    "<script>\n<pre>\na\n</pre>\n</script>",
  ]) {
    expect(rawCodeTexts(fixture)).toEqual([]);
    expect(codeTexts(fixture)).toEqual([]);
    expect(chatMarkdown(fixture)).toContain("  \n");
  }
  // A `<pre/>` after a paragraph cannot start a type-7 block: TextView keeps
  // the whole reply a paragraph, and no code bytes exist to protect.
  expect(rawCodeTexts("text\n<pre/>\na\nb")).toEqual([]);
  expect(codeTexts("text\n<pre/>\na\nb")).toEqual([]);
});

test("CRLF is normalized to the lines TextView parses", () => {
  expect(chatMarkdown("第一行\r\nsecond line")).toBe("第一行  \nsecond line");
  expect(chatMarkdown("第一行\rsecond line")).toBe("第一行  \nsecond line");
  // The closing fence is recognized, prose keeps its chat breaks, and no
  // `\r` (or `\r  `) reaches the renderer.
  expect(chatMarkdown(CRLF_FENCE)).toBe(CRLF_FENCE_LF);
  expect(chatMarkdown(CRLF_FENCE, { streaming: true })).toBe(CRLF_FENCE_LF);
  expect(codeTexts(CRLF_FENCE, false)).toEqual([CODE]);
  expect(codeTexts(CRLF_FENCE, true)).toEqual([CODE]);
  for (const fixture of [CRLF_FENCE, "```ts\r\nconst a = 1;\r\nconst b = 2;\r\n```"]) {
    expect(chatMarkdown(fixture)).not.toContain("\r");
    expect(codeTexts(fixture)).toEqual([CODE]);
  }
});

test("a shorter fence inside a long outer fence keeps a block while streaming", () => {
  // Committed text is never padded and its code is the inner fences exactly.
  expect(chatMarkdown(LONG_OUTER)).toBe(LONG_OUTER);
  expect(chatMarkdown(LONG_OUTER, { streaming: true })).toBe(LONG_OUTER);
  expect(codeTexts(LONG_OUTER, false)).toEqual([LONG_OUTER_CODE]);
  // The frame that ends on the inner fence with no code content yet:
  // TextView's repair would drop the document; the synthetic newline keeps
  // the outer block and the caret. Once the fence has content, the frame is
  // not padded and parses exactly as written.
  expect(chatMarkdown("````md\n```", { streaming: true })).toBe("````md\n```\n");
  expect(chatMarkdown("````md\n```", {})).toBe("````md\n```");
  const frame = parse("````md\n```");
  expect(frame.blocks.length).toBeGreaterThan(0);
  expect(codeBlocks(frame.blocks)[0]?.code).toBe("```");
  expect(chatMarkdown("````md\n```\nc", { streaming: true })).toBe("````md\n```\nc");
  expect(chatMarkdown("````md\n```\nconst a = 1;\n```\n`", { streaming: true })).toBe(
    "````md\n```\nconst a = 1;\n```\n`",
  );
  // Every prefix: the raw and normalized complete code arrays are equal
  // whenever the raw parse has a code block, and no byte is injected.
  expectCodePrefixes(LONG_OUTER, LONG_OUTER_CODE);
});

test("a short fence run at a frame's end keeps a block for standard fences too", () => {
  const cases: Array<[string, string]> = [
    ["```\n``", "``"],
    ["```\n`", "`"],
    ["```\n`` ", "`` "],
    ["~~~\n~~", "~~"],
    ["````\n``", "``"],
    ["````md\n```", "```"],
    ["```\n    ``", "    ``"],
    ["```\n- ``", "- ``"],
    ["```\n> ``", "> ``"],
    ["- ```\n  ``", "``"],
    ["> ```\n> ``", "``"],
    ["```\n\n``", "\n``"],
  ];
  for (const [text, expected] of cases) {
    // The raw parse drops the whole document, and committed text is unchanged.
    expect(rawCodeTexts(text, true)).toEqual([]);
    expect(chatMarkdown(text, {})).toBe(text);
    const padded = chatMarkdown(text, { streaming: true });
    expect(padded).toBe(`${text}\n`);
    // The padded frame shows the code block, byte for byte (its marker/indent
    // included), not an empty document.
    expect(parse(text).blocks.length).toBeGreaterThan(0);
    expect(codeTexts(text, true)).toEqual([expected]);
  }
});

test("every prefix of a short fence run keeps the document once it has content", () => {
  for (const fixture of ["```\n``", "~~~\n~~", "````\n```", "```\n- ``", "```\n    ``"]) {
    let sawContent = false;
    for (let i = 1; i <= fixture.length; i += 1) {
      const current = parse(fixture.slice(0, i));
      if (current.blocks.length > 0) sawContent = true;
      if (sawContent) expect(current.blocks.length).toBeGreaterThan(0);
    }
    expect(sawContent).toBe(true);
  }
});

test("streaming edge frames in containers keep a block instead of an empty document", () => {
  expect(chatMarkdown("```ts", { streaming: true })).toBe("```ts\n");
  expect(chatMarkdown("- ", { streaming: true })).toBe("- \n");
  expect(chatMarkdown("1. ", { streaming: true })).toBe("1. \n");
  expect(chatMarkdown("> ", { streaming: true })).toBe("> \n");
  expect(chatMarkdown("> > ", { streaming: true })).toBe("> > \n");
  expect(chatMarkdown("> - ", { streaming: true })).toBe("> - \n");
  expect(chatMarkdown("> ```ts", { streaming: true })).toBe("> ```ts\n");
  expect(chatMarkdown("> > ```ts", { streaming: true })).toBe("> > ```ts\n");
  expect(chatMarkdown("> - ```ts", { streaming: true })).toBe("> - ```ts\n");
  expect(chatMarkdown("1. item\n    ```ts", { streaming: true })).toBe("1. item  \n    ```ts\n");
  // Each padded frame parses to a visible block (not an empty document).
  for (const fixture of [
    "```ts",
    "> ",
    "> > ",
    "> - ",
    "> ```ts",
    "> > ```ts",
    "> - ```ts",
    "1. item\n    ```ts",
  ]) {
    expect(parse(fixture).blocks.length).toBeGreaterThan(0);
  }
  // Committed text is never padded.
  expect(chatMarkdown("```ts", {})).toBe("```ts");
  expect(chatMarkdown("- ", {})).toBe("- ");
});

test("math keeps TextView's default (formulas do not regress to literal text)", () => {
  const doc = TextView.parse(chatMarkdown("质能方程 $E=mc^2$。"), { html: true });
  const paragraph = doc.blocks[0];
  expect(paragraph?.type).toBe("paragraph");
  if (paragraph?.type === "paragraph") {
    expect(paragraph.content.some((inline) => inline.type === "math")).toBe(true);
  }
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

test("container, HTML and CRLF prefixes keep the parser's complete code", () => {
  const fixtures: Array<[string, string]> = [
    [LIST_FENCE, CODE],
    [STAR_FENCE, CODE],
    [QUOTE_FENCE, CODE],
    [NESTED_QUOTE_FENCE, CODE],
    [QUOTE_LIST_FENCE, CODE],
    [INDENTED, CODE],
    [QUOTE_INDENTED, CODE],
    [LIST_INDENTED, CODE],
    [HTML_PRE, CODE],
    [HTML_PRE_INLINE_START, CODE],
    [HTML_PRE_SELF_CLOSING, CODE],
    [HTML_PRE_DIV, CODE],
    [HTML_PRE_DETAILS, CODE],
    [HTML_PRE_BLANK, "kept\n\n  as written"],
    [HTML_PRE_QUOTE, "first\nsecond"],
    [HTML_PRE_LIST, "first\nsecond"],
    [HTML_PRE_CLOSE_SLASH, "a"],
    [CRLF_FENCE, CODE],
    [LONG_OUTER, LONG_OUTER_CODE],
  ];
  for (const [fixture, finalCode] of fixtures) expectCodePrefixes(fixture, finalCode);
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
  // `QUOTE_FENCE` alone starts on a quote marker; a lone inline marker frame
  // (`> \``) is the parser's own streaming edge, outside this change. A real
  // reply has prose before the quote, and then no frame may collapse.
  const QUOTE_REPLY = `引用：\n\n${QUOTE_FENCE}`;
  for (const fixture of [FENCE, TABLE, LIST, NESTED, QUOTE, LINK, MIXED, LIST_FENCE, QUOTE_REPLY]) {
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
