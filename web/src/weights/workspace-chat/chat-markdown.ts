// Chat Markdown normalization — a streaming-safe port of noop's
// `hubMarkdown` (`huacnlee/noop@b0b46c7`, app/markdown.ts, MIT).
//
// noop's renderer works on a complete message: it adds a hard break for every
// single newline and protects GFM tables from those breaks. Keel renders the
// same text while it is still arriving, so two things differ:
//
//   1. code is code, wherever its fence lives. A reply can start a fence at
//      the top level, inside a blockquote (`> ``` `), inside a list item
//      (`1. step` + an indented fence) or inside both (`> - ``` `), and a
//      CommonMark indented code block (four spaces after its container) is
//      code too. An HTML `<pre>` block is code as well: `TextView` parses it
//      into a `codeBlock`, so its lines are the code the copy action copies.
//      Normalizing any of those lines would add trailing double spaces to the
//      code the model is still writing, and the code block's copy action
//      would copy those bytes. The line scanner below mirrors the containers
//      `TextView` parses, so every code line reaches the renderer byte-exact;
//   2. a reply can end at an opening fence line, a bare list marker or a bare
//      quote marker. `TextView`'s streaming parser hides that incomplete block
//      and would return an empty document for a frame; a synthetic newline
//      keeps an empty block (and the caret) in place until the next token. A
//      fence can also hold a shorter fence as code; when a frame ends on that
//      shorter run before the fence has any content, `TextView`'s repair holds
//      it back, then holds the opening fence too, and the whole reply would
//      disappear; the same synthetic newline keeps the code block and caret.
//
// Everything is a pure function of the current text: the streaming and the
// committed renders run the same normalization, and a later frame recomputes
// it from the raw text (so a table discovered mid-stream also loses the
// provisional hard break that preceded its header).

/** Normalize the line endings the renderer itself normalizes: `TextView`
 * reads `\r\n` and a lone `\r` as `\n` before parsing, so the scanner and the
 * document see the same lines. This does not change code semantics (a line
 * ending is a line ending; the copied code is `TextView`'s own) and it keeps
 * a trailing `\r` from making a closing fence unrecognizable. */
function normalizeNewlines(text: string): string {
  return text.includes("\r") ? text.replace(/\r\n?/g, "\n") : text;
}

/** A GFM table's delimiter row (`|---|:--:|`, `--- | ---`): dashes with
 * optional colons, cells split by pipes. */
const TABLE_DELIMITER = /^\s*\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)*\|?\s*$/;

/** An HTML `<pre>` block's opening tag at the start of a line, as CommonMark
 * reads one: up to three spaces of indent, the tag name (case-insensitive),
 * then whitespace, `>` or the end of the line. `<pre/>` is not this form: the
 * parser reads it as a complete HTML block (type 7), whose `<pre>` element
 * starts at the slash. */
const PRE_OPEN = /^[ \t]{0,3}<pre(?:[\s>]|$)/i;

/** The `</pre>` that ends an HTML `<pre>` block, on any line of it. HTML5
 * ends the element at `</pre>`, `</pre/>`, `</pre />`, `</pre\t>` and a
 * `</pre` the line ends after; only a different tag name (`</prex>`) does
 * not. */
const PRE_CLOSE = /<\/pre(?=[\s/>]|$)/i;

/** The HTML flow starts that are not a `<pre>` block: a raw-text element
 * (`script`, `style`, `textarea`), a comment, CDATA, a declaration or an
 * instruction. Their content is not HTML elements, so a `<pre>` inside them
 * is text and must not turn the block into code. */
const HTML_RAW_OTHER = /^[ \t]{0,3}<(script|style|textarea)(?=[\s>]|$)/i;
const HTML_COMMENT_START = /^[ \t]{0,3}<!--/;
const HTML_CDATA_START = /^[ \t]{0,3}<!\[CDATA\[/i;
const HTML_DECLARATION_START = /^[ \t]{0,3}<![A-Za-z]/;
const HTML_INSTRUCTION_START = /^[ \t]{0,3}<\?/;

/** The tag names of CommonMark's HTML block type 6 (the basic production):
 * a line starting with one opens an HTML block that runs to the next blank
 * line. `<pre>` itself is type 1 (and `<pre/>` type 7), so it is absent. */
const HTML_BLOCK_TAGS = new Set([
  "address",
  "article",
  "aside",
  "base",
  "basefont",
  "blockquote",
  "body",
  "caption",
  "center",
  "col",
  "colgroup",
  "dd",
  "details",
  "dialog",
  "dir",
  "div",
  "dl",
  "dt",
  "fieldset",
  "figcaption",
  "figure",
  "footer",
  "form",
  "frame",
  "frameset",
  "h1",
  "h2",
  "h3",
  "h4",
  "h5",
  "h6",
  "head",
  "header",
  "hr",
  "html",
  "iframe",
  "legend",
  "li",
  "link",
  "main",
  "menu",
  "menuitem",
  "nav",
  "noframes",
  "ol",
  "optgroup",
  "option",
  "p",
  "param",
  "search",
  "section",
  "summary",
  "table",
  "tbody",
  "td",
  "tfoot",
  "th",
  "thead",
  "title",
  "tr",
  "track",
  "ul",
]);

/** A block tag's opening or closing tag at the start of a line, up to three
 * spaces of indent. */
const HTML_BLOCK_START = /^[ \t]{0,3}<\/?([A-Za-z][A-Za-z0-9-]*)(?=[\s/>]|$)/;

/** Elements whose content is raw text (or RCDATA): a `<pre>` written inside
 * one is text, not a `<pre>` element. */
const HTML_RAW_TAGS = new Set(["script", "style", "textarea", "title", "xmp", "iframe", "noembed", "noframes"]);

/** A complete HTML tag alone on a line (CommonMark's type 7), such as
 * `<pre/>`, `<pre class="x"/>`, `<span>` or `</span>`: an opening or closing
 * tag followed only by whitespace. Its block runs to the next blank line,
 * and it cannot interrupt a paragraph. */
function completeTagAt(rest: string): boolean {
  const lead = indentAt(rest, 0);
  if (lead.columns > 3) return false;
  const text = rest.slice(lead.chars);
  if (text[0] !== "<") return false;
  let at = 1;
  if (text[at] === "/") at += 1;
  if (!/[A-Za-z]/.test(text[at] ?? "")) return false;
  at += 1;
  while (/[A-Za-z0-9-]/.test(text[at] ?? "")) at += 1;
  let quote: string | null = null;
  for (; at < text.length; at += 1) {
    const char = text[at]!;
    if (quote !== null) {
      if (char === quote) quote = null;
      continue;
    }
    if (char === '"' || char === "'") {
      quote = char;
      continue;
    }
    if (char === "<") return false;
    if (char === ">") return text.slice(at + 1).trim() === "";
  }
  return false;
}

/** `line` without the quote/list markers the streaming repair's own scan
 * strips (`strip_containers` in TextView), whatever its indentation: the
 * repair sees a closer there even inside a list item or deeper indent. */
function stripHtmlContainers(line: string): string {
  let rest = line;
  for (;;) {
    const trimmed = rest.replace(/^[ \t]+/, "");
    if (trimmed.startsWith(">")) {
      rest = trimmed.slice(1);
      continue;
    }
    const bullet = /^(?:[-*+]|\d{1,9}[.)])[ \t]+/.exec(trimmed);
    if (bullet !== null) {
      rest = trimmed.slice(bullet[0].length);
      continue;
    }
    return trimmed;
  }
}

/** Whether `line` is the start of a closing fence of `fence`: the same
 * character, shorter than its run, and nothing else after the containers
 * (the rule `closer_typed` in TextView applies to a frame's last line). */
function closerTyped(line: string, fence: { char: string; length: number }): boolean {
  const rest = stripHtmlContainers(line).trimEnd();
  return (
    rest.length > 0 &&
    rest.length < fence.length &&
    [...rest].every((char) => char === fence.char)
  );
}

/** The end (`>` included) of the tag starting at `at` of `line`, respecting
 * quoted attribute values; the line's end when the tag does not finish. */
function tagEndAt(line: string, at: number): number {
  let quote: string | null = null;
  for (let i = at + 1; i < line.length; i += 1) {
    const char = line[i]!;
    if (quote !== null) {
      if (char === quote) quote = null;
      continue;
    }
    if (char === '"' || char === "'") {
      quote = char;
    } else if (char === ">") {
      return i + 1;
    }
  }
  return line.length;
}

/** Where the closing tag `</name` ends in `line` (after its `>`), or `-1`:
 * HTML5 reads `</name>`, `</name/>`, `</name >` and a `</name` at the line's
 * end as the end tag. */
function closingTagEnd(line: string, from: number, name: string): number {
  const lower = line.toLowerCase();
  const needle = `</${name}`;
  let at = lower.indexOf(needle, from);
  while (at >= 0) {
    const after = line[at + needle.length] ?? "";
    if (after === "" || /[\s/>]/.test(after)) return tagEndAt(line, at);
    at = lower.indexOf(needle, at + needle.length);
  }
  return -1;
}

/** An open HTML flow block beyond a `<pre>` type-1 block: a type 6/7 block
 * (whose `<pre>` elements are code) or an opaque one (a comment, CDATA,
 * declaration, instruction or raw-text element, whose `<pre>` text is not). */
interface HtmlBlock {
  /** The containers its lines still have. */
  stack: Container[];
  /** Inside a `<pre>` element: its lines are code. */
  pre: boolean;
  /** Inside an HTML comment: a `<pre>` there is comment text. */
  comment: boolean;
  /** Inside a raw-text element (`script`, ...): a `<pre>` there is text. */
  raw: string | null;
  /** An opaque block that is not scanned for elements. */
  opaque: "comment" | "cdata" | "declaration" | "instruction" | "raw" | null;
  /** The raw-text tag of an opaque block. */
  tag: string | null;
}

/** Whether opaque block `block` ends within `line`. */
function opaqueEnds(line: string, block: HtmlBlock): boolean {
  switch (block.opaque) {
    case "comment":
      return line.includes("-->");
    case "cdata":
      return line.includes("]]>");
    case "declaration":
    case "instruction":
      return line.includes(">");
    case "raw":
      return block.tag !== null && closingTagEnd(line, 0, block.tag) >= 0;
    default:
      return false;
  }
}

/** Scan one line of an HTML type 6/7 block for its `<pre>` elements, updating
 * `block` for tags/comment/raw text that continue on the next line. Returns
 * whether any part of the line belongs to a `<pre>` element (so the line must
 * not be rewritten). */
function scanHtmlLine(line: string, block: HtmlBlock): boolean {
  let touched = block.pre;
  let at = 0;
  for (;;) {
    if (block.comment) {
      const end = line.indexOf("-->", at);
      if (end < 0) return touched;
      block.comment = false;
      at = end + 3;
      continue;
    }
    if (block.raw !== null) {
      const end = closingTagEnd(line, at, block.raw);
      if (end < 0) return touched;
      block.raw = null;
      at = end;
      continue;
    }
    const open = line.indexOf("<", at);
    if (open < 0) return touched;
    at = open;
    if (line.startsWith("<!--", at)) {
      block.comment = true;
      at += 4;
      continue;
    }
    if (line.startsWith("<!", at) || line.startsWith("<?", at)) {
      const end = line.indexOf(">", at + 2);
      at = end < 0 ? line.length : end + 1;
      continue;
    }
    if (line.startsWith("</", at)) {
      const match = /^<\/[A-Za-z][A-Za-z0-9-]*/.exec(line.slice(at));
      if (match === null) {
        at += 2;
        continue;
      }
      const name = match[0].slice(2).toLowerCase();
      const after = line[at + match[0].length] ?? "";
      if (name === "pre" && (after === "" || /[\s/>]/.test(after))) {
        if (block.pre) touched = true;
        block.pre = false;
      }
      at = tagEndAt(line, at);
      continue;
    }
    if (/[A-Za-z]/.test(line[at + 1] ?? "")) {
      const match = /^<([A-Za-z][A-Za-z0-9-]*)/.exec(line.slice(at));
      if (match === null) {
        at += 1;
        continue;
      }
      const name = match[1]!.toLowerCase();
      const after = line[at + match[0].length] ?? "";
      const valid = after === "" || /[\s/>]/.test(after);
      if (valid && name === "pre") {
        touched = true;
        block.pre = true;
      } else if (valid && HTML_RAW_TAGS.has(name)) {
        block.raw = name;
      }
      at = tagEndAt(line, at);
      continue;
    }
    at += 1;
  }
}

/**
 * The offsets of the newlines that must stay plain because of a GFM table:
 * the ones ending its lines (header row and delimiter row, both with a pipe,
 * then the body rows up to the first blank line) and the one before its
 * header, which the table interrupts the paragraph at.
 */
function tableNewlines(text: string): Set<number> {
  const keep = new Set<number>();
  const lines = text.split("\n");
  const starts: number[] = [];
  for (let at = 0, i = 0; i < lines.length; at += lines[i]!.length + 1, i += 1) {
    starts.push(at);
  }
  for (let i = 0; i + 1 < lines.length; i += 1) {
    const header = lines[i]!;
    const delimiter = lines[i + 1]!;
    if (!header.includes("|") || !delimiter.includes("|") || !TABLE_DELIMITER.test(delimiter)) {
      continue;
    }
    let end = i + 1;
    // Body rows run to the first blank line.
    while (end + 1 < lines.length && lines[end + 1]!.trim() !== "") end += 1;
    if (i > 0) keep.add(starts[i]! - 1);
    for (let k = i; k <= end; k += 1) keep.add(starts[k]! + lines[k]!.length);
    i = end;
  }
  return keep;
}

/** Single newlines become hard breaks, except inside a table or before a list
 * item. A line that already ends in a hard break (`\` or two spaces) is left
 * as written. */
function hardBreaks(text: string): string {
  if (!text.includes("\n")) return text;
  const table = tableNewlines(text);
  return text.replace(
    /([^\n])\n(?!\n|\s*(?:[-*+]|\d+[.)])\s)/g,
    (match: string, last: string, offset: number, whole: string) => {
      // A table's row line (and the line before its header) keeps its newline.
      if (table.has(offset + 1)) return match;
      // Already a hard break: a backslash or two trailing spaces.
      if (last === "\\") return match;
      if (whole.slice(Math.max(0, offset - 1), offset + 1) === "  ") return match;
      return `${last}  \n`;
    },
  );
}

/** A container a line is inside, as the block parser reads its prefix: a
 * blockquote marker (`> `, nested by repetition) or a list item's content
 * indent (the columns after its marker, relative to the container above). */
type Container = { kind: "quote" } | { kind: "list"; indent: number };

interface ContainerMatch {
  /** The containers this line still has. */
  matched: Container[];
  /** Where its content starts. */
  pos: number;
  /** Whether every container matched (otherwise the rest ended). */
  ok: boolean;
}

/** Whitespace from `pos`, measured in columns (a tab advances to the next
 * four-column stop). */
function indentAt(line: string, pos: number): { columns: number; chars: number } {
  let columns = 0;
  let chars = 0;
  while (pos + chars < line.length) {
    const char = line[pos + chars]!;
    if (char === " ") {
      columns += 1;
    } else if (char === "\t") {
      columns += 4 - (columns % 4);
    } else {
      break;
    }
    chars += 1;
  }
  return { columns, chars };
}

/** How much of `line` the open containers cover. A blank line continues a
 * list item without indentation but ends a blockquote unless it writes `>`
 * (CommonMark's own rule; `TextView` follows it). */
function matchContainers(line: string, stack: Container[]): ContainerMatch {
  const blank = line.trim() === "";
  let pos = 0;
  for (let i = 0; i < stack.length; i += 1) {
    const container = stack[i]!;
    if (container.kind === "quote") {
      const lead = indentAt(line, pos);
      if (lead.columns > 3 || line[pos + lead.chars] !== ">") {
        return { matched: stack.slice(0, i), pos, ok: false };
      }
      pos += lead.chars + 1;
      if (line[pos] === " " || line[pos] === "\t") pos += 1;
    } else if (!blank) {
      const lead = indentAt(line, pos);
      if (lead.columns < container.indent) {
        return { matched: stack.slice(0, i), pos, ok: false };
      }
      let columns = 0;
      let chars = 0;
      while (pos + chars < line.length && columns < container.indent) {
        const char = line[pos + chars]!;
        columns += char === "\t" ? 4 - (columns % 4) : 1;
        chars += 1;
      }
      pos += chars;
    }
  }
  return { matched: stack.slice(), pos, ok: true };
}

/** A blockquote marker at the start of `rest` (up to three spaces of indent,
 * then `>`, then one optional space or tab). */
function quoteMarkerAt(rest: string): number | undefined {
  const lead = indentAt(rest, 0);
  if (lead.columns > 3 || rest[lead.chars] !== ">") return undefined;
  let length = lead.chars + 1;
  if (rest[length] === " " || rest[length] === "\t") length += 1;
  return length;
}

/** A list item marker at the start of `rest`: its text length that belongs to
 * the marker, and the content columns the item's following lines need. */
function listMarkerAt(rest: string): { length: number; indent: number } | undefined {
  const lead = indentAt(rest, 0);
  if (lead.columns > 3) return undefined;
  const match = /^((?:[-*+]|\d{1,9}[.)]))([ \t]*)/.exec(rest.slice(lead.chars));
  if (!match) return undefined;
  const markerWidth = match[1]!.length;
  const spacing = indentAt(match[0]!, markerWidth);
  const empty = spacing.chars === 0;
  // One to four spaces after the marker set the content indent; more than
  // four leaves the extra spaces as content (CommonMark: at most one space is
  // the marker's, so the rest can start an indented code block).
  const spaces = empty ? 1 : spacing.columns > 4 ? 1 : spacing.columns;
  const consumed = empty ? 0 : spacing.columns > 4 ? 1 : spacing.chars;
  return { length: lead.chars + markerWidth + consumed, indent: lead.columns + markerWidth + spaces };
}

/** A fence line at the start of `rest` (up to three spaces of indent): its
 * character, run length and info string. A backtick fence's info string may
 * not hold a backtick (CommonMark), so a line such as "```ts` bad" is prose. */
function fenceAt(rest: string): { char: string; length: number; info: string } | undefined {
  const lead = indentAt(rest, 0);
  if (lead.columns > 3) return undefined;
  const match = /^(`{3,}|~{3,})(.*)$/.exec(rest.slice(lead.chars));
  if (!match) return undefined;
  const run = match[1]!;
  const info = match[2]!;
  if (run[0] === "`" && info.includes("`")) return undefined;
  return { char: run[0]!, length: run.length, info };
}

/** Whether `rest` closes the open fence: the same character, at least as long
 * as its opening run, and nothing after it but whitespace. An info string (or
 * any other text) keeps a longer-looking line inside the code. */
function closesFence(rest: string, fence: { char: string; length: number }): boolean {
  const lead = indentAt(rest, 0);
  if (lead.columns > 3) return false;
  const match = /^(`+|~+)[ \t]*$/.exec(rest.slice(lead.chars));
  return match !== null && match[1]![0] === fence.char && match[1]!.length >= fence.length;
}

const HEADING = /^[ \t]{0,3}#{1,6}(?:[ \t]|$)/;
const RULE = /^[ \t]{0,3}(?:(?:\*[ \t]*){3,}|(?:-[ \t]*){3,}|(?:_[ \t]*){3,})$/;
const SETEXT = /^[ \t]{0,3}(?:=+|-+)[ \t]*$/;

interface Scan {
  /** Per line: whether it belongs to a code block and must not be rewritten. */
  code: boolean[];
  /** The final line opens a fence and has no newline yet. */
  opensFenceAtEnd: boolean;
  /** The final line is a bare container marker (`> `, `- `, `1. `, `> - `). */
  bareMarkerAtEnd: boolean;
  /** The final line is a shorter fence inside an open fence that has no
   * content yet: code `TextView`'s repair would hold back, then hold the
   * opening fence too and drop the document. */
  shortFenceAtEnd: boolean;
}

/**
 * Classify every line as code or prose by following CommonMark's containers:
 * blockquotes (nested), list content indents, fenced code (open, closing or
 * unclosed), and indented code blocks. The scan is intentionally limited to
 * what decides whether a line may be rewritten — it does not build blocks.
 */
function scanLines(text: string): Scan {
  const lines = text.split("\n");
  const code = new Array<boolean>(lines.length).fill(false);
  const result: Scan = { code, opensFenceAtEnd: false, bareMarkerAtEnd: false, shortFenceAtEnd: false };
  type Leaf = "start" | "paragraph" | "blank" | "other" | "fence" | "indented" | "pre" | "html";
  let leaf: Leaf = "start";
  let containers: Container[] = [];
  // Held in one object because the leaf parser assigns them from inside a
  // closure; a plain `let` would be narrowed to `null` at the loop's reads.
  const open: {
    fence: { char: string; length: number; stack: Container[]; content: boolean } | null;
    indented: { stack: Container[] } | null;
    pre: { stack: Container[] } | null;
    html: HtmlBlock | null;
  } = { fence: null, indented: null, pre: null, html: null };

  /**
   * Consume the containers and the leaf syntax of a line whose outer
   * containers already matched. Returns whether the line ends as a bare
   * container marker (only `>`/list markers, no content).
   */
  const parseAt = (line: string, start: number, index: number): boolean => {
    let pos = start;
    for (;;) {
      const rest = line.slice(pos);
      if (rest.trim() === "") {
        leaf = "blank";
        // Only a marker this line wrote itself is a streaming edge frame;
        // whitespace after an already open item (`  `) is not.
        return pos > start;
      }
      if (RULE.test(rest)) {
        leaf = "other";
        return false;
      }
      const quote = quoteMarkerAt(rest);
      if (quote !== undefined) {
        containers.push({ kind: "quote" });
        pos += quote;
        continue;
      }
      const list = listMarkerAt(rest);
      if (list !== undefined) {
        containers.push({ kind: "list", indent: list.indent });
        pos += list.length;
        continue;
      }
      const lead = indentAt(rest, 0);
      if (lead.columns >= 4) {
        // An indented code block may follow a blank line (or start a block),
        // never interrupt a paragraph: `text` + four spaces is a lazy line.
        if (leaf !== "paragraph") {
          code[index] = true;
          open.indented = { stack: containers.slice() };
          leaf = "indented";
          return false;
        }
        leaf = "paragraph";
        return false;
      }
      if (PRE_OPEN.test(rest)) {
        // An HTML `<pre>` block is code to `TextView` (its text is the copy
        // action's bytes). It runs to the line with `</pre>` or to the end of
        // the reply, across blank lines; every line is code.
        code[index] = true;
        leaf = "pre";
        if (!PRE_CLOSE.test(rest)) {
          open.pre = { stack: containers.slice() };
        }
        return false;
      }
      const rawOther = HTML_RAW_OTHER.exec(rest);
      const opaque =
        HTML_COMMENT_START.test(rest)
          ? "comment"
          : HTML_CDATA_START.test(rest)
            ? "cdata"
            : HTML_DECLARATION_START.test(rest)
              ? "declaration"
              : HTML_INSTRUCTION_START.test(rest)
                ? "instruction"
                : rawOther !== null
                  ? "raw"
                  : null;
      if (opaque !== null) {
        // A comment, CDATA, declaration, instruction or raw-text element:
        // `<pre>` text inside it is not an element and must not mark code.
        const block: HtmlBlock = {
          stack: containers.slice(),
          pre: false,
          comment: false,
          raw: null,
          opaque,
          tag: rawOther !== null ? rawOther[1]!.toLowerCase() : null,
        };
        if (!opaqueEnds(rest, block)) {
          open.html = block;
          leaf = "html";
        } else {
          leaf = "other";
        }
        return false;
      }
      const blockTag = HTML_BLOCK_START.exec(rest);
      if (blockTag !== null && HTML_BLOCK_TAGS.has(blockTag[1]!.toLowerCase())) {
        // A type 6 HTML block (`<div>`, `<details>`, `<ul>`, `<pre/>` is type
        // 7 below): it runs to the next blank line, and any `<pre>` element
        // in it — including one after another tag on its opening line — is
        // code to `TextView`.
        const block: HtmlBlock = {
          stack: containers.slice(),
          pre: false,
          comment: false,
          raw: null,
          opaque: null,
          tag: null,
        };
        open.html = block;
        if (scanHtmlLine(rest, block)) code[index] = true;
        leaf = "html";
        return false;
      }
      if (leaf !== "paragraph" && completeTagAt(rest)) {
        // A type 7 complete tag alone on its line (`<pre/>`, `<pre class="x">`,
        // `<span>`): it runs to the next blank line, and its `<pre>` elements
        // are code. It cannot interrupt a paragraph.
        const block: HtmlBlock = {
          stack: containers.slice(),
          pre: false,
          comment: false,
          raw: null,
          opaque: null,
          tag: null,
        };
        open.html = block;
        if (scanHtmlLine(rest, block)) code[index] = true;
        leaf = "html";
        return false;
      }
      const nextFence = fenceAt(rest);
      if (nextFence !== undefined) {
        code[index] = true;
        open.fence = { ...nextFence, stack: containers.slice(), content: false };
        leaf = "fence";
        if (index === lines.length - 1) result.opensFenceAtEnd = true;
        return false;
      }
      const content = rest.slice(lead.chars);
      if (HEADING.test(content) || SETEXT.test(content)) {
        leaf = "other";
        return false;
      }
      leaf = "paragraph";
      return false;
    }
  };

  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index]!;
    if (open.fence !== null) {
      const match = matchContainers(line, open.fence.stack);
      if (!match.ok) {
        // The container ended: so did its unclosed fence. The rest of this
        // line is parsed again at the outer level.
        open.fence = null;
        containers = match.matched;
        leaf = "other";
        const bare = parseAt(line, match.pos, index);
        if (bare && index === lines.length - 1) result.bareMarkerAtEnd = true;
        continue;
      }
      if (closesFence(line.slice(match.pos), open.fence)) {
        code[index] = true;
        open.fence = null;
        containers = match.matched;
        leaf = "other";
      } else {
        code[index] = true;
        // A short fence run at the frame's end is what `TextView`'s repair
        // takes for a closing fence still being typed and holds back (any
        // run shorter than the opening one, in any container or indent). When
        // the fence has no content yet, holding the opening line too makes
        // the whole document disappear; marking it pads that one frame.
        if (index === lines.length - 1 && closerTyped(line, open.fence)) {
          if (!open.fence.content) result.shortFenceAtEnd = true;
        } else if (stripHtmlContainers(line).trim() !== "") {
          open.fence.content = true;
        }
      }
      continue;
    }
    if (open.pre !== null) {
      const match = matchContainers(line, open.pre.stack);
      if (!match.ok) {
        // The container (and with it the HTML block) ended: the rest of this
        // line is parsed again at the outer level.
        open.pre = null;
        containers = match.matched;
        leaf = "other";
        const bare = parseAt(line, match.pos, index);
        if (bare && index === lines.length - 1) result.bareMarkerAtEnd = true;
        continue;
      }
      code[index] = true;
      if (PRE_CLOSE.test(line.slice(match.pos))) {
        open.pre = null;
        containers = match.matched;
        leaf = "other";
      }
      continue;
    }
    if (open.html !== null) {
      const match = matchContainers(line, open.html.stack);
      if (!match.ok) {
        // The container (and with it the HTML block) ended: the rest of this
        // line is parsed again at the outer level.
        open.html = null;
        containers = match.matched;
        leaf = "other";
        const bare = parseAt(line, match.pos, index);
        if (bare && index === lines.length - 1) result.bareMarkerAtEnd = true;
        continue;
      }
      const rest = line.slice(match.pos);
      if (open.html.opaque !== null) {
        // Comments, declarations and raw-text elements run to their own
        // terminator, across blank lines.
        if (opaqueEnds(rest, open.html)) {
          open.html = null;
          leaf = "other";
        }
        continue;
      }
      if (rest.trim() === "") {
        // A blank line ends a type 6/7 block; it is not one of its lines.
        open.html = null;
        leaf = "blank";
        continue;
      }
      if (scanHtmlLine(rest, open.html)) code[index] = true;
      continue;
    }
    if (open.indented !== null) {
      const match = matchContainers(line, open.indented.stack);
      const rest = line.slice(match.pos);
      if (match.ok && (rest.trim() === "" || indentAt(rest, 0).columns >= 4)) {
        code[index] = true;
        continue;
      }
      open.indented = null;
      containers = match.matched;
      leaf = "other";
      const bare = parseAt(line, match.pos, index);
      if (bare && index === lines.length - 1) result.bareMarkerAtEnd = true;
      continue;
    }
    const match = matchContainers(line, containers);
    containers = match.matched;
    const bare = parseAt(line, match.pos, index);
    if (bare && index === lines.length - 1) result.bareMarkerAtEnd = true;
  }
  return result;
}

interface Segment {
  /** A fenced or indented code segment. */
  code: boolean;
  text: string;
}

/** Split `text` into prose and code segments, preserving every byte. A fence
 * that never closes is still a code segment: that is the normal state of a
 * streamed reply, and the reason this splitter exists instead of noop's
 * closed-fence regex. */
export function splitFences(text: string): Segment[] {
  const scan = scanLines(text);
  const lines = text.split("\n");
  const segments: Segment[] = [];
  let start = 0;
  for (let i = 1; i <= lines.length; i += 1) {
    if (i < lines.length && scan.code[i] === scan.code[start]) continue;
    let chunk = lines.slice(start, i).join("\n");
    if (i < lines.length) chunk += "\n";
    segments.push({ code: scan.code[start] === true, text: chunk });
    start = i;
  }
  return segments;
}

/**
 * Normalize a chat message for `TextView`:
 * - line endings are `\n` (what `TextView` parses; `\r\n` and `\r` are the
 *   same line breaks, so code keeps its meaning and its bytes);
 * - single newlines read as line breaks (chat, not CommonMark prose);
 * - complete tables and list items keep their own newlines;
 * - code — fenced (closed or still open), indented, or an HTML `<pre>` block,
 *   at the top level or in blockquotes/list items — is never rewritten;
 * - while streaming, an incomplete block (an opening fence line, a bare list
 *   or quote marker, a shorter fence run inside an empty fence) is padded just
 *   enough to keep a visible block and caret.
 */
export function chatMarkdown(text: string, options: { streaming?: boolean } = {}): string {
  const source = normalizeNewlines(text);
  const scan = scanLines(source);
  const normalized = splitFences(source)
    .map((segment) => (segment.code ? segment.text : hardBreaks(segment.text)))
    .join("");
  if (!options.streaming || !source) return normalized;
  return scan.opensFenceAtEnd || scan.bareMarkerAtEnd || scan.shortFenceAtEnd
    ? `${normalized}\n`
    : normalized;
}
