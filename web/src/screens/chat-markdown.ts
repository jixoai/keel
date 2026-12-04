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
//      code too. Normalizing any of those lines would add trailing double
//      spaces to the code the model is still writing, and the code block's
//      copy action would copy those bytes. The line scanner below mirrors the
//      containers `TextView` parses, so every code line reaches the renderer
//      byte-exact;
//   2. a reply can end at an opening fence line, a bare list marker or a bare
//      quote marker. `TextView`'s streaming parser hides that incomplete block
//      and would return an empty document for a frame; a synthetic newline
//      keeps an empty block (and the caret) in place until the next token.
//
// Everything is a pure function of the current text: the streaming and the
// committed renders run the same normalization, and a later frame recomputes
// it from the raw text (so a table discovered mid-stream also loses the
// provisional hard break that preceded its header).

/** A GFM table's delimiter row (`|---|:--:|`, `--- | ---`): dashes with
 * optional colons, cells split by pipes. */
const TABLE_DELIMITER = /^\s*\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)*\|?\s*$/;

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
  const result: Scan = { code, opensFenceAtEnd: false, bareMarkerAtEnd: false };
  type Leaf = "start" | "paragraph" | "blank" | "other" | "fence" | "indented";
  let leaf: Leaf = "start";
  let containers: Container[] = [];
  // Held in one object because the leaf parser assigns them from inside a
  // closure; a plain `let` would be narrowed to `null` at the loop's reads.
  const open: {
    fence: { char: string; length: number; stack: Container[] } | null;
    indented: { stack: Container[] } | null;
  } = { fence: null, indented: null };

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
      const nextFence = fenceAt(rest);
      if (nextFence !== undefined) {
        code[index] = true;
        open.fence = { ...nextFence, stack: containers.slice() };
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
      }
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
 * - single newlines read as line breaks (chat, not CommonMark prose);
 * - complete tables and list items keep their own newlines;
 * - code — fenced (closed or still open) or indented, at the top level or in
 *   blockquotes/list items — is never rewritten;
 * - while streaming, an incomplete block (an opening fence line, a bare list
 *   or quote marker) is padded just enough to keep a visible block and caret.
 */
export function chatMarkdown(text: string, options: { streaming?: boolean } = {}): string {
  const scan = scanLines(text);
  const normalized = splitFences(text)
    .map((segment) => (segment.code ? segment.text : hardBreaks(segment.text)))
    .join("");
  if (!options.streaming || !text) return normalized;
  return scan.opensFenceAtEnd || scan.bareMarkerAtEnd ? `${normalized}\n` : normalized;
}
