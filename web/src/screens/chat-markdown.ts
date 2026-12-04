// Chat Markdown normalization — a streaming-safe port of noop's
// `hubMarkdown` (`huacnlee/noop@b0b46c7`, app/markdown.ts, MIT).
//
// noop's renderer works on a complete message: it adds a hard break for every
// single newline and protects GFM tables from those breaks. Keel renders the
// same text while it is still arriving, so two things differ:
//
//   1. an unclosed fence is code, not prose. Normalizing its lines would add
//      trailing double spaces to the code the model is still writing, so the
//      fence splitter keeps the open segment byte-exact;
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

interface Segment {
  /** A fenced code segment (closed or still open at the end of the text). */
  code: boolean;
  text: string;
}

/**
 * Split `text` into prose and fenced-code segments, preserving every byte.
 * A fence that never closes is still a code segment: that is the normal state
 * of a streamed reply, and the reason this splitter exists instead of noop's
 * closed-fence regex.
 */
export function splitFences(text: string): Segment[] {
  const segments: Segment[] = [];
  const lines = text.split("\n");
  let current = "";
  let inFence = false;
  let fenceChar = "";
  let fenceLength = 0;
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i]!;
    const chunk = i < lines.length - 1 ? `${line}\n` : line;
    const fence = /^[ \t]{0,3}(`{3,}|~{3,})/.exec(line);
    if (fence && !inFence) {
      if (current) segments.push({ code: false, text: current });
      current = chunk;
      inFence = true;
      fenceChar = fence[1]![0]!;
      fenceLength = fence[1]!.length;
    } else if (fence && inFence && fence[1]![0] === fenceChar && fence[1]!.length >= fenceLength) {
      current += chunk;
      segments.push({ code: true, text: current });
      current = "";
      inFence = false;
    } else {
      current += chunk;
    }
  }
  if (current) segments.push({ code: inFence, text: current });
  return segments;
}

// A fence line at the very end (` ``` ` or ` ```ts `) has no newline yet: the
// streaming parser sees no code block and returns an empty document.
const OPEN_FENCE_AT_END = /(?:^|\n)[ \t]{0,3}(?:`{3,}|~{3,})[^\n]*$/;
// A list item or quote whose content has not arrived (`- `, `1. `, `> `).
const BARE_LIST_MARKER = /(?:^|\n)[ \t]*(?:[-*+]|\d+[.)])[ \t]*$/;
const BARE_QUOTE_MARKER = /(?:^|\n)[ \t]*(?:>[ \t]*)+$/;

/** Give the parser an empty block when the stream stops exactly on block
 * syntax that needs a following line. Only the streaming render calls this;
 * committed text is rendered as written. */
function stabilizeStreaming(text: string): string {
  if (!text) return text;
  if (OPEN_FENCE_AT_END.test(text) || BARE_LIST_MARKER.test(text) || BARE_QUOTE_MARKER.test(text)) {
    return `${text}\n`;
  }
  return text;
}

/**
 * Normalize a chat message for `TextView`:
 * - single newlines read as line breaks (chat, not CommonMark prose);
 * - complete tables and list items keep their own newlines;
 * - fenced code (closed or still open) is never rewritten;
 * - while streaming, incomplete block syntax is padded just enough to keep a
 *   visible block and its caret.
 */
export function chatMarkdown(text: string, streaming = false): string {
  const normalized = splitFences(text)
    .map((segment) => (segment.code ? segment.text : hardBreaks(segment.text)))
    .join("");
  return streaming ? stabilizeStreaming(normalized) : normalized;
}
