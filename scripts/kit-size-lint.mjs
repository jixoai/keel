#!/usr/bin/env node
// kit-size-lint.mjs — the page sizing gate (issue #142, change keel-ui-hygiene).
//
// A page picks a component and its role; the kit owns the numbers. This gate
// scans `web/src/screens/**` and `web/App.tsx` (not tests, harnesses or
// fixtures) for a size value written *as a number* at a call site and fails it,
// unless the value is structural or comes from an explicit named role.
//
// The rule is a rule, not a snapshot of today's tree: a page never writes a
// magnitude. `space.md` is a name; `8` at the same spot is a page choosing a
// number, and the gate fails it — whatever value it is. There is deliberately
// no value allowlist: 720 is a token value (overlay.form) *and* the exact
// number a copied screen must not write, and no set of numbers can tell the
// two apart. Only names are legal, so the gate reads no list at all:
//
//   · a number at a size site is a violation (style object or JSX prop);
//   · `0`/`1` (grow/shrink factors, structural zeros) and string values
//     (`"100%"`, `"50%"`) are not magnitudes;
//   · the one component whose numbers are *content stand-ins* rather than box
//     sizes is `Skeleton` (a loading bar approximates the width of the text it
//     replaces); its `width`/`height` props are exempt as a component
//     contract, named here and in docs/UI-ALIGNMENT.md §8.
//
//   1. `one-off-dimension`   — a numeric `width`/`height`/`minWidth`/
//      `maxWidth`/`minHeight`/`maxHeight`/`flexBasis`/`basis` that is not on the
//      token vocabulary (as a style object literal *or* a JSX prop:
//      `maxHeight={720}`).
//   2. `off-ladder-gap`      — a numeric `gap`/`rowGap`/`columnGap`/`padding*`/
//      `margin*` that is not on the `space` ladder.
//   3. `raw-font-size`       — a numeric `fontSize`/`lineHeight` outside
//      `typeScale`/`lineHeight`.
//   4. `raw-radius`          — a numeric `borderRadius` outside `radius`.
//   5. `raw-window-width`    — a numeric comparison with `windowSize().width`
//      (`width >= 1024`): breakpoints live in a named constant.
//   6. `touch-literal`       — the 44px touch floor written as a number on a
//      press target's height (`height: 44`, `minHeight={44}`): it must come
//      through `touchStyle()`/`touchTargetStyle()`/`touchHeightProp()`.
//   7. `rounded-without-curve` — a rounded surface (kit component *or* screen)
//      that sets `borderRadius` but never `borderCurve: "continuous"`. The
//      check is per surface, and a comment cannot satisfy it.
//
// Legitimate sizing is *named*, not excused:
//   · `0`, `1` (grow/shrink factors) and string values (`"100%"`, `"50%"`)
//     are not magnitudes; they are structural.
//   · a line may carry `kit-size: allow-<rule> <reason>`; the reason is
//     required, and an empty one is its own violation.
//
// Usage (cwd-independent):
//   node <repo>/scripts/kit-size-lint.mjs --web <repo>/web
//   node <repo>/scripts/kit-size-lint.mjs --self-test [--web <repo>/web]
//
// Exit codes: 0 clean, 1 violations (or a failed --self-test), 2 usage/setup.
// Violations print `path:line <rule> <value> — <reason>` on stdout.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_WEB = path.resolve(HERE, "../web");
const SKIP_DIRS = new Set([".nsh", "node_modules", "dist", ".git"]);
// `kit-size: allow-<rule> <reason>` — the reason runs to the comment's end
// (`*/` or the line's end), so a trailing `*/}` is not read as a reason.
const EXEMPTIONS = /kit-size:\s*allow-([a-z0-9-]+)([^*\n]*)/;

const RULES = {
  dimension: {
    id: "one-off-dimension",
    reason:
      "writes a one-off dimension — use a component default, a named role (column/box/rowHeight/overlay/iconSize) or a named shell constant",
  },
  spacing: {
    id: "off-ladder-gap",
    reason: "writes a gap/padding off the space ladder — read space.xxs..space.4xl",
  },
  font: {
    id: "raw-font-size",
    reason: "writes a raw font size — read typeScale/lineHeight",
  },
  radius: {
    id: "raw-radius",
    reason: "writes a raw border radius — read radius",
  },
  touch: {
    id: "touch-literal",
    reason:
      "writes the 44px touch floor — pass touchStyle()/touchTargetStyle()/touchHeightProp() from the kit",
  },
  escapedName: {
    id: "escaped-name",
    reason:
      "writes a property name with unicode escapes — a property is spelled plainly; only a plain name can be reviewed",
  },
  hairline: {
    id: "raw-hairline",
    reason: "writes a border/outline width — a hairline is 0, 1 or 2; read the kit's hairline/outline helpers",
  },
};

// The property vocabulary is *derived*, not hand-listed: SIZE_KIND comes from
// NSH's own ViewStyle/LayoutStyle/TextStyle typings via
// `scripts/kit-size-vocabulary.mjs` (committed as .generated.mjs), so a new or
// renamed length property (`marginStart`, `inset*`, `translateX`) is guarded
// without editing this file. Unknown members are classified `dimension` at
// generation time (fail closed).
import { SIZE_KIND } from "./kit-size-vocabulary.generated.mjs";
import { deriveVocabulary } from "./kit-size-vocabulary.mjs";

/** The properties the gate scans: every generated dimension/spacing/font/
 * radius/hairline member, plus `basis` (NSH's shorthand alias). */
const SIZE_PROPERTIES = Object.keys(SIZE_KIND).sort();

/** The kind of a property: the generated table first, then a small explicit
 * fallback so an ungenerated alias (`basis`) still resolves. */
function kindOf(property) {
  const kind = SIZE_KIND[property];
  if (kind === "dimension" || kind === "spacing" || kind === "font" || kind === "radius" || kind === "hairline") return kind;
  return "other";
}

/** The one component whose size props are content stand-ins: a loading bar
 * approximates the text it replaces, so its numbers are the *shape of a
 * placeholder*, not a box the page chose. Every other size site must read a
 * name. The exception is stated in docs/UI-ALIGNMENT.md §8. */
const CONTENT_PLACEHOLDER_COMPONENT = "Skeleton";

/** `line` without a trailing `//` comment (quotes respected), literals intact. */
function stripComment(line) {
  let quote = null;
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (quote) {
      if (ch === "\\") i++;
      else if (ch === quote) quote = null;
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      quote = ch;
      continue;
    }
    if (ch === "/" && line[i + 1] === "/") return line.slice(0, i);
  }
  return line;
}

/** The code of `line`: no comment and no string-literal contents, so a size
 * rule never fires on prose or on a quoted percentage. */
function codeOnly(line) {
  const stripped = stripComment(line);
  let out = "";
  let quote = null;
  for (let i = 0; i < stripped.length; i++) {
    const ch = stripped[i];
    if (quote) {
      if (ch === "\\") i++;
      else if (ch === quote) quote = null;
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      quote = ch;
      continue;
    }
    out += ch;
  }
  return out;
}

/** A size property and the start of its value: `width: …` or `width={…}`. The
 * alternation is longest-first so `marginStart` is not read as `margin`. */
const SIZE_PROPERTY = new RegExp(`\\b(${[...SIZE_PROPERTIES].sort((a, b) => b.length - a.length).join("|")})\\s*(?::|=)\\s*`, "g");

/** The rule a (kind, property, value) belongs to: the touch floor wins for a
 * dimension at 44 so the message names the helper. */
function ruleFor(kind, property, value) {
  if (kind === "hairline") {
    // A hairline is 0 (none), 1 (a pixel) or 2 (a ring stroke); any other
    // border width is a page-chosen magnitude. `null` means "legal".
    return [0, 1, 2].includes(value) ? null : RULES.hairline;
  }
  if (kind === "dimension" && value === 44 && ["height", "minHeight", "width", "minWidth"].includes(property)) return RULES.touch;
  if (kind === "dimension" && value === 44) return RULES.touch;
  return RULES[kind];
}

/** The value expression starting at `from`, to the top-level comma / closing
 * brace / end of line. A JSX prop is wrapped in `{…}`; a style object property
 * runs to the next `,`. Quotes and bracket depth are respected, so a ternary's
 * object literal or a call's arguments stay inside the expression. */
function sizeExpression(code, from) {
  let i = from;
  let depth = 0;
  let quote = null;
  let started = false;
  // A JSX prop starts just after `={`, so the first character is inside the
  // braces: walk out to the matching `}`.
  if (code[i] === "{") {
    i++;
    depth = 1;
    started = true;
  }
  // A quoted attribute value (`width="100%"`) is one token: it ends at its own
  // closing quote, not at the next comma or tag.
  if (!started && (code[i] === '"' || code[i] === "'" || code[i] === "`")) {
    const quoteChar = code[i];
    let j = i + 1;
    while (j < code.length) {
      if (code[j] === "\\") {
        j += 2;
        continue;
      }
      if (code[j] === quoteChar) {
        j++;
        break;
      }
      j++;
    }
    return code.slice(i, j);
  }
  let out = "";
  for (; i < code.length; i++) {
    const ch = code[i];
    if (quote) {
      out += ch;
      if (ch === "\\") {
        out += code[++i] ?? "";
      } else if (ch === quote) quote = null;
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      quote = ch;
      out += ch;
      continue;
    }
    if (ch === "(" || ch === "[" || ch === "{") {
      depth++;
      out += ch;
      continue;
    }
    if (ch === ")" || ch === "]" || ch === "}") {
      // The value's own closing bracket at its own level ends it; for a JSX
      // prop that is the `}` matched by `started`, for a style property it is
      // the containing object's `}` (or a `)`/`]` in a scalar expression).
      if (depth === 0) break;
      depth--;
      if (started && depth === 0) break;
      out += ch;
      continue;
    }
    // A comma ends the value only at its own level: a call's arguments
    // (`Math.max(1040, 200)`) stay part of the expression.
    if (ch === "," && depth === (started ? 1 : 0)) break;
    out += ch;
  }
  const expression = out.trim();
  return expression === "" ? null : expression;
}

/** Every numeric literal in an expression, with string literals blanked
 * (`"100%"` is structural). The grammar covers decimal, exponent, hex, binary
 * and octal forms and a unary sign, so `+820`, `1e3` and `0x340` are the same
 * magnitude as `820`. `0` and `1` are structural (a zero, a grow factor); any
 * other number is a page-chosen size. Identifiers/member chains have no
 * literal to find, and a step is named (`step.depth`), never a product. */
const NUMERIC_LITERAL = /(?<![\w$.])(?:0[xX][0-9a-fA-F_]+|0[bB][01_]+|0[oO][0-7_]+|(?:\d[\d_]*(?:\.\d[\d_]*)?|\.\d[\d_]*)(?:[eE][+-]?\d[\d_]*)?)(?![\w.])/g;
function numericLiterals(expression) {
  const literals = [];
  for (const match of expression.matchAll(NUMERIC_LITERAL)) {
    // `8_20` is the numeric separator: the same magnitude as 820. Number()
    // rejects it, so strip the separators before judging; the reported text
    // keeps them so the violation is recognisable.
    const value = Number(match[0].replace(/_/g, ""));
    if (value === 0 || value === 1) continue;
    literals.push(match[0]);
  }
  return literals;
}

/** The spellings of an escaped property key, each including its colon: a
 * computed key `["…"]:`, a quoted key `"…":`, a bare bracket key
 * `[\u0068eight]:`, and a bare name `\u0068eight:`. Each is matched against
 * the masked text, where a string value's content is blanks and a comment is
 * gone. */
const ESCAPE_ATOM = "\\\\u(?:[0-9a-fA-F]{4}|\\{[0-9a-fA-F]+\\})";
const ESCAPED_KEY_FORMS = [
  new RegExp(`\\[\\s*(["'\`])(?:[^"'\`\\n]*${ESCAPE_ATOM}[^"'\`\\n]*)\\1\\s*\\]\\s*:`, "g"),
  new RegExp(`\\[\\s*((?:[\\w$]|${ESCAPE_ATOM})+)\\s*\\]\\s*:`, "g"),
  new RegExp(`(["'\`])(?:[^"'\`\\n]*${ESCAPE_ATOM}[^"'\`\\n]*)\\1\\s*:`, "g"),
  new RegExp(`(?<![\\w$.])(?:[\\w$]|${ESCAPE_ATOM})+\\s*:`, "g"),
];

/** The `<Skeleton …>` tags' attribute ranges in a source text: `[start, end]`
 * between the tag's `<` and its closing `>`. A size property is exempt only
 * when its own offset lies inside one of these ranges — a placeholder's
 * numbers are the shape of the text it replaces, not a box the page chose. A
 * property *before* the tag, or in a sibling after it, is not excused. */
function placeholderTags(text) {
  const ranges = [];
  for (const match of text.matchAll(new RegExp(`<${CONTENT_PLACEHOLDER_COMPONENT}\\b`, "g"))) {
    ranges.push([match.index, tagEnd(text, match.index + match[0].length)]);
  }
  return ranges;
}

/** The end of an opening tag's attribute text, walking quotes and braces from
 * `from`. Returns the index of the tag's `>` (or `/>`). */
function tagEnd(code, from) {
  let brace = 0;
  let quote = null;
  for (let i = from; i < code.length; i++) {
    const ch = code[i];
    if (quote) {
      if (ch === "\\") i++;
      else if (ch === quote) quote = null;
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      quote = ch;
      continue;
    }
    if (ch === "{") brace++;
    else if (ch === "}") brace--;
    else if (ch === ">" && brace <= 0) return i;
  }
  return code.length;
}

function walk(dir, files = []) {
  let entries;
  try {
    entries = fs.readdirSync(dir, { withFileTypes: true });
  } catch {
    return files;
  }
  for (const entry of entries) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (!SKIP_DIRS.has(entry.name) && !entry.name.startsWith(".")) walk(full, files);
    } else if (/\.tsx$/.test(entry.name) && !/\.(test|spec|fixture)\.|\.tui\.test\.|\.web\.test\.|\.harness\..*|harness\./.test(entry.name)) {
      files.push(full);
    }
  }
  return files;
}

/** The scan surface: the screens and Weight components (minus
 * tests/harnesses/fixtures) and the app root. */
function surfaces(webDir) {
  const screens = path.join(webDir, "src", "screens");
  const weights = path.join(webDir, "src", "weights");
  const files = [...(fs.existsSync(screens) ? walk(screens) : []), ...(fs.existsSync(weights) ? walk(weights) : [])];
  const app = path.join(webDir, "App.tsx");
  if (fs.existsSync(app)) files.push(app);
  return files;
}

/** Every surface that draws a rounded box: the kit's components and layout,
 * and the screens. Per-surface, not per-file: a rounded profile is rounded
 * because it writes a non-zero `borderRadius` in its own style object, and it
 * carries the curve when that same object (or a spread into it) supplies
 * `borderCurve`. Comments are stripped first, so a doc line cannot satisfy it. */
/** The corner-radius property names, from the generated vocabulary: every
 * member of SIZE_KIND whose kind is `radius`. */
const CORNER_PROPERTY = new RegExp(`\\b(${Object.keys(SIZE_KIND).filter((name) => SIZE_KIND[name] === "radius").sort((a, b) => b.length - a.length).join("|")})\\s*:\\s*([^,}]+)`, "g");

function scanRounded(webDir) {
  const violations = [];
  const roots = [path.join(webDir, "src", "ui", "kit"), path.join(webDir, "src", "screens"), path.join(webDir, "src", "weights"), path.join(webDir, "App.tsx")];
  const files = [];
  for (const root of roots) {
    if (!fs.existsSync(root)) continue;
    if (fs.statSync(root).isFile()) files.push(root);
    else files.push(...walk(root));
  }
  for (const file of files) {
    if (file.endsWith("styles.tsx") || file.endsWith("tokens.ts")) continue;
    const display = path.relative(path.dirname(webDir), file);
    const { text } = tokenize(fs.readFileSync(file, "utf8"));
    const { spans } = braceSpans(text);
    // The radius names are derived from SIZE_KIND (kind === "radius"), not
    // hand-listed: the logical four (`borderTopStartRadius`,
    // `borderBottomEndRadius`, …) are the same contract as the physical four.
    for (const match of text.matchAll(CORNER_PROPERTY)) {
      const value = match[2].trim();
      // A zero radius is a square corner and has no curve to ease; a pill is
      // circular by definition. Both are outside the contract; every other
      // rounded surface carries the curve in the same style object.
      if (/^(0|"0")$/.test(value) || /pill|9999|999\b/.test(value)) continue;
      // The surface is the style *prop*, not the style object: a composite
      // style is an array (`style={[a, {…}, x]}`) or a spread, and the curve
      // may sit beside the object that holds the radius in the same prop.
      const prop_span = propSpan(text, spans, match.index);
      const window_text = text.slice(prop_span ? prop_span[0] : Math.max(0, match.index - 400), prop_span ? prop_span[1] : match.index + 400);
      if (/borderCurve\s*:|corners\(\)/.test(window_text)) continue;
      violations.push({
        file: display,
        line: text.slice(0, match.index).split("\n").length,
        rule: "rounded-without-curve",
        value: "borderRadius without borderCurve",
        reason: "a rounded surface has no borderCurve — spread corners() (components/styles) into its style",
      });
    }
  }
  return violations;
}

/** The balanced `{…}` spans of a file, as character offsets. A `borderRadius`
 * belongs to the innermost span that contains it, and the curve must appear in
 * that same span: per style object, not per file. A comment or a sibling
 * object's curve cannot satisfy it. */
function braceSpans(text) {
  const spans = [];
  const stack = [];
  for (let i = 0; i < text.length; i++) {
    if (text[i] === "{") stack.push(i);
    else if (text[i] === "}") {
      const open = stack.pop();
      if (open !== undefined) spans.push([open, i]);
    }
  }
  return { spans };
}

/** The innermost span containing `offset`. */
function innermostSpan(spans, offset) {
  let best;
  for (const span of spans) {
    if (span[0] < offset && offset < span[1] && (!best || span[0] > best[0])) best = span;
  }
  return best;
}

/** The style-expression span around `offset`: the innermost `{…}` that
 * contains a style array (`[a, {…}, x]`) enclosing the offset — so a curve in
 * a sibling array entry counts — otherwise the innermost object. */
function propSpan(text, spans, offset) {
  const inner = innermostSpan(spans, offset);
  if (!inner) return undefined;
  let best = inner;
  for (const span of spans) {
    if (span[0] < offset && offset < span[1] && span[0] < best[0]) {
      const slice = text.slice(span[0], span[1]);
      // A style array starts with `[` right after the brace: `{[…], …}`.
      if (/^\{\s*\[/.test(slice)) best = span;
    }
  }
  return best;
}

/** The whole file with comments and string/template contents blanked out,
 * offsets and line breaks preserved. Every rule then runs over the real code
 * text, so a value split across lines is still one expression. Exemption
 * comments are read from the original source by line. */
function stripCommentsAndStrings(source) {
  let out = "";
  let quote = null;
  for (let i = 0; i < source.length; i++) {
    const ch = source[i];
    if (quote) {
      if (ch === "\\") {
        out += " ";
        if (i + 1 < source.length) out += source[i + 1] === "\n" ? "\n" : " ";
        i++;
        continue;
      }
      if (ch === quote) {
        quote = null;
        out += ch;
        continue;
      }
      out += ch === "\n" ? "\n" : " ";
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      quote = ch;
      out += ch;
      continue;
    }
    if (ch === "/" && source[i + 1] === "/") {
      while (i < source.length && source[i] !== "\n") {
        out += " ";
        i++;
      }
      out += "\n";
      continue;
    }
    if (ch === "/" && source[i + 1] === "*") {
      out += "  ";
      i += 2;
      while (i < source.length && !(source[i] === "*" && source[i + 1] === "/")) {
        out += source[i] === "\n" ? "\n" : " ";
        i++;
      }
      if (i < source.length) {
        out += "  ";
        i++;
      }
      continue;
    }
    out += ch;
  }
  return out;
}

/** A file's scan surface: its original lines (for exemption comments and
 * report lines) and its code text (comments and string/template contents
 * blanked, offsets and line breaks preserved). Every rule reads `text`, never
 * a line: a newline can then not hide a value, a comparison or an attribute. */
/** Property-name spellings that are the same property as `name:`, folded to a
 * plain name *before* any rule runs. Every replacement keeps the region's byte
 * length (the name sits where it was, padding before the colon), so offsets
 * and line numbers stay true.
 *
 *   1. computed keys with a literal name — `["height"]:`, `['width']:`,
 *      ``[`gap`]:``;
 *   2. quoted keys — `"height":`, `'width':`;
 *   3. identifiers written with unicode escapes — `ma\u0072ginStart:`;
 *   4. bare bracket keys — `[height]:` (a bound identifier), which compile to
 *      the same property as the quoted form once the binding resolves.
 *
 * A computed key whose expression is not a literal (`[k]:`), or a name that
 * decodes to something not identifier-like, stays as written: the lint cannot
 * judge a name it cannot see.
 */
const NAME_CHARS = "[A-Za-z_$][\\w$]*";
const COMPUTED_KEY = new RegExp(`\\[\\s*(["'\`])(${NAME_CHARS})\\1\\s*\\]\\s*:`, "g");
const BARE_COMPUTED_KEY = new RegExp(`\\[\\s*(${NAME_CHARS})\\s*\\]\\s*:`, "g");
const QUOTED_KEY = new RegExp(`(["'])(${NAME_CHARS})\\1:`, "g");
const ESCAPED_NAME = /\\u(?:([0-9a-fA-F]{4})|\{([0-9a-fA-F]+)\})/g;

/** Fold one match to `name` + padding, keeping its total length and its colon
 * at the same offset. */
function foldName(whole, name, colon) {
  const chars = [...whole].map(() => " ");
  for (let i = 0; i < name.length && i < whole.length - 1; i++) chars[i] = name[i];
  chars[chars.length - 1] = colon;
  return chars.join("");
}

/** Decode a `\uXXXX` escape sequence to the character it names. */
function decodeEscape(whole, four, braced) {
  const code = four ?? braced;
  const point = Number.parseInt(code, 16);
  const ch = String.fromCodePoint(point);
  // A decoded non-identifier character cannot be a property name; leave the
  // source as written (the gate must not invent a name).
  return /^[\w$]$/.test(ch) ? ch : whole;
}

/** Is `offset` the start of a *property key*? A key sits in an object
 * literal: the nearest structural character before the token (skipping its
 * own quote/bracket and whitespace) is `{` or `,`, and the `{` that opens the
 * key list must be an object rather than a JSX child expression. JSX `{...}`
 * follows `>` (`<Text>{"x"}</Text>`), so text or a string there is prose. */
function isPropertyKey(source, offset, token) {
  // `source` is the masked text (comments and string contents blanked; a quoted
  // key's delimiters and its colon survive, its content does not).
  //
  // A token that begins inside a comment or a string is blanked at its own
  // offset: the mask holds a space where the token's first structural
  // character (its bracket, quote or name) should be. That is prose whatever
  // the braces around it look like. Everywhere a key can live, that first
  // character is real code and survives the mask.
  if (token !== undefined && source[offset] !== token[0]) return false;
  let before = offset - 1;
  // The token's own opening `[`/quote is not structure: skip it.
  if (before >= 0 && (source[before] === "[" || source[before] === '"' || source[before] === "'" || source[before] === "`")) before--;
  while (before >= 0 && /[\s"'`[]/.test(source[before])) before--;
  if (before < 0) return false;
  if (source[before] !== "{" && source[before] !== ",") return false;
  let depth = 0;
  let open = -1;
  for (let i = offset - 1; i >= 0; i--) {
    const ch = source[i];
    if (ch === "}" || ch === "]" || ch === ")") depth++;
    else if (ch === "{" || ch === "[" || ch === "(") {
      if (depth === 0) {
        if (ch !== "{") return false;
        open = i;
        break;
      }
      depth--;
    }
  }
  if (open < 0) return false;
  let prev = open - 1;
  while (prev >= 0 && /\s/.test(source[prev])) prev--;
  if (prev < 0) return false;
  // A JSX child expression opens right after a tag's `>`: prose, not a key.
  return source[prev] !== ">";
}

/** A property-name token: an identifier shape that may contain `\u` escapes,
 * optionally wrapped by a quote or a computed-key bracket. `KEY_TOKEN` finds
 * the token; `isPropertyKey` decides whether it is a key at all. */
const KEY_TOKEN = new RegExp(`(?:["'\`[])?(?:[\\w$]|\\\\u(?:[0-9a-fA-F]{4}|\\{[0-9a-fA-F]+\\}))+(?:["'\`\\]])?`, "g");

function unescapeIdentifiers(source) {
  // Only a key's name is decoded: text, comments and string values keep their
  // spelling, so a comment that mentions `\u0068eight` stays prose and never
  // turns into a `height:` property the size rules could read. The key test
  // reads the masked text (strings/comments blanked), so a string's own colon
  // cannot make its content look like a key. Every rewrite is in place, so
  // offsets and byte lengths do not move.
  const masked = stripCommentsAndStrings(source);
  let out = "";
  let cursor = 0;
  for (const match of source.matchAll(KEY_TOKEN)) {
    const token = match[0];
    const at = match.index;
    if (!token.includes("\\u") || !isPropertyKey(masked, at, token)) continue;
    const decoded = token.replace(ESCAPED_NAME, (seq, four, braced) => decodeEscape(seq, four, braced));
    if (new RegExp(`^${NAME_CHARS}$`).test(decoded)) {
      out += source.slice(cursor, at) + decoded;
      cursor = at + token.length;
    }
  }
  return out + source.slice(cursor);
}

/** Every property-name spelling folded to `name:`, offsets preserved. Runs on
 * the already-unescaped source, so the name patterns only ever see plain
 * names. */
function normalizePropertyNames(source) {
  let text = unescapeIdentifiers(source).replace(COMPUTED_KEY, (whole, quote, name) => foldName(whole, name, ":"));
  // A bare bracket key (`[height]:`) is the same property as `height:` once the
  // binding resolves. It only counts in key position (right after `{`/`,`).
  text = text.replace(BARE_COMPUTED_KEY, (whole, name, offset, full) => {
    let before = offset - 1;
    while (before >= 0 && /\s/.test(full[before])) before--;
    if (before < 0 || !(full[before] === "{" || full[before] === ",")) return whole;
    return foldName(whole, name, ":");
  });
  // A quoted key only counts in key position: right after `{` or `,`.
  text = text.replace(QUOTED_KEY, (whole, quote, name, offset, full) => {
    let before = offset - 1;
    while (before >= 0 && /\s/.test(full[before])) before--;
    if (before < 0 || !(full[before] === "{" || full[before] === ",")) return whole;
    return foldName(whole, name, ":");
  });
  // An identifier carrying escapes (`ma\u0072ginStart:`) is the same property
  // once decoded. Only a token that sits in key position (after `{`/`,`) and is
  // followed by a colon is a name; the rewritten token keeps its length and
  // its colon offset.
  return text.replace(/([A-Za-z_$][\w$]*(?:\\u(?:[0-9a-fA-F]{4}|\{[0-9a-fA-F]+\})[\w$]*)+)\s*:/g, (whole, token, offset, full) => {
    let before = offset - 1;
    while (before >= 0 && /\s/.test(full[before])) before--;
    if (before >= 0 && full[before] !== "{" && full[before] !== ",") return whole;
    const colon = whole.lastIndexOf(":");
    const decoded = token.replace(ESCAPED_NAME, (seq, four, braced) => decodeEscape(seq, four, braced));
    if (decoded === token || !new RegExp(`^${NAME_CHARS}$`).test(decoded)) return whole;
    return foldName(token + colon, decoded, ":");
  });
}

function tokenize(source) {
  const normalized = normalizePropertyNames(source);
  return { source, lines: source.split("\n"), text: stripCommentsAndStrings(normalized) };
}

const lineAt = (text, offset) => text.slice(0, offset).split("\n").length;

function scanFile(file, display) {
  const violations = [];
  const source = fs.readFileSync(file, "utf8");
  const { lines, text } = tokenize(source);
  // A mask at the *raw* offsets: comments and string contents blanked, nothing
  // decoded or folded, so a match index from `source` points at the same
  // character here. (`text` is normalised and may be shorter, which is why the
  // key test cannot use it.)
  const masked = stripCommentsAndStrings(source);
  const placeholders = placeholderTags(text);

  // An exemption comment without a reason is its own violation.
  for (const [index, lineText] of lines.entries()) {
    const exemption = lineText.match(EXEMPTIONS);
    if (exemption && exemption[2].trim() === "") {
      violations.push({ file: display, line: index + 1, rule: "exemption-without-reason", value: "", reason: "an allow-* exemption needs a reason after it" });
    }
  }
  const exempt = (rule, offset) => {
    const line = lineAt(text, offset);
    for (let look = line - 1; look >= line - 2 && look >= 0; look--) {
      const match = lines[look].match(EXEMPTIONS);
      if (match && match[1] === rule && match[2].trim() !== "") return true;
    }
    return false;
  };

  // An escaped property name in key position (`\u0068eight:`, `"he\u0068ght":`,
  // `["\u0068eight"]:`) is refused outright: escapes hide the real property
  // from review, and a decoded name may not even be a size role.
  //
  // The rule reads the *masked* text: a comment or a string value is blanked
  // there, so its content can never look like a key. The three forms are
  // tried separately — computed key, quoted key, bare name — and each must be
  // followed by its colon and sit in key position.
  for (const form of ESCAPED_KEY_FORMS) {
    for (const match of source.matchAll(form)) {
      const token = match[0];
      if (!token.includes("\\u")) continue;
      // Key position is judged on the *masked* text at the same offset: braces
      // and commas inside a comment or a string are prose, not structure, and
      // must not make the token look like a key.
      if (!isPropertyKey(masked, match.index, token)) continue;
      if (exempt("escaped-name", match.index)) continue;
      violations.push({
        file: display,
        line: lineAt(text, match.index),
        rule: "escaped-name",
        value: token.replace(/\s+/g, " ").trim().slice(0, 40),
        reason: RULES.escapedName.reason,
      });
    }
  }

  // 1-4, 6: a size property and its whole value expression, over the whole
  // file. A number anywhere in the expression fails unless it is 0 or 1.
  for (const match of text.matchAll(SIZE_PROPERTY)) {
    const property = match[1];
    const kind = kindOf(property);
    if (kind === "other") continue;
    const before = text.slice(Math.max(0, match.index - 24), match.index);
    if (/\b(?:const|let|var|function)\s+$/.test(before) || /\.\s*$/.test(before)) continue;
    const expression = sizeExpression(text, match.index + match[0].length);
    if (expression === null) continue;
    if (placeholders.some(([start, end]) => start < match.index && match.index + match[0].length + expression.length <= end)) continue;
    for (const literal of numericLiterals(expression)) {
      const rule = ruleFor(kind, property, Number(literal.replace(/_/g, "")));
      if (rule === null) continue;
      if (exempt(rule.id, match.index)) continue;
      violations.push({ file: display, line: lineAt(text, match.index), rule: rule.id, value: `${property}: ${literal}`, reason: rule.reason });
    }
  }

  // 5: a window breakpoint in a page, over the whole file (a newline between
  // the comparison and its number does not make it a named constant).
  //
  // The one legal place is a named constant's own initializer:
  //   const MODELS_COMPACT_MAX_WINDOW_PX = windowSize().width < 560;
  // A comparison anywhere else — inside JSX, an argument, a ternary branch —
  // is a page's inline breakpoint. The test is the *statement* the match sits
  // in: it must end with `=` and start with const/let/var.
  for (const match of text.matchAll(/\bwindowSize\(\)\.width\s*(?:<|<=|>|>=|===|!==|==)?\s*[0-9_]+/g)) {
    let boundary = 0;
    for (let i = match.index - 1; i >= 0; i--) {
      if (";{}".includes(text[i])) {
        boundary = i + 1;
        break;
      }
    }
    const statementHead = text.slice(boundary, match.index);
    // Legal: the comparison is a named constant's own value —
    //   const X = windowSize().width < 560;
    //   export const isNarrow = (): boolean => windowSize().width < 1024;
    // Anything else (JSX, an argument, a ternary branch) is a page's inline
    // breakpoint. A comparison against an identifier (a named breakpoint
    // token) never matches this rule at all.
    if (/^\s*(?:export\s+)?(?:const|let|var)\s+[\w$]+\s*=\s*(?:\([^)]*\)\s*(?::\s*[\w$<>|\[\]]+\s*)?=>\s*)?$/.test(statementHead)) continue;
    if (/^\s*(?:export\s+)?function\s+[\w$]+\s*\([^)]*\)\s*\{\s*return\s*$/.test(statementHead)) continue;
    if (exempt("raw-window-width", match.index)) continue;
    violations.push({
      file: display,
      line: lineAt(text, match.index),
      rule: "raw-window-width",
      value: "windowSize().width comparison",
      reason: "compares a window width in a page — a breakpoint belongs in a named constant (books/common or the kit)",
    });
  }
  return violations;
}

// ---------------------------------------------------------------------------
// --self-test: the negative controls that matter. A fixture that *copies
// today's debt* (values the old allowlist carried) must fail; the JSX-prop form
// must fail; a comment cannot satisfy the corner rule; the clean fixture passes.

function runSelfTest() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "kit-size-lint-"));
  const web = path.join(dir, "web");
  const screens = path.join(web, "src", "screens");
  const kit = path.join(web, "src", "ui", "kit");
  fs.mkdirSync(screens, { recursive: true });
  fs.mkdirSync(kit, { recursive: true });
  // The vocabulary is read from the real tokens file, so the fixture carries a
  // copy: the gate is tested against the same source the product uses.
  fs.copyFileSync(path.join(DEFAULT_WEB, "src", "ui", "kit", "tokens.ts"), path.join(kit, "tokens.ts"));
  fs.mkdirSync(path.join(screens, "books"), { recursive: true });
  fs.writeFileSync(
    path.join(screens, "books", "common.tsx"),
    `export const FIXTURE_BAND_HEIGHT_PX = 56;\nexport const FIXTURE_INDEX_WIDTH_PX = 280;\n`,
  );
  const write = (name, text) => fs.writeFileSync(path.join(screens, name), `${text}\n`);
  const displayRoot = path.join("web", "src", "screens");

  // 1. The debt-copy screen: exactly the values the review planted, out of
  //    today's allowlist, must fail — they are not tokens.
  write(
    "debt.tsx",
    [
      `import { View } from "nsh";`,
      `export function Debt() {`,
      `  return (`,
      `    <View style={{ width: 820, maxWidth: 1040, height: 760, minHeight: 150, borderWidth: 1 }}>`,
      `      <View style={{ width: 280, height: 64, maxWidth: 880, minWidth: 96 }} />`,
      `    </View>`,
      `  );`,
      `}`,
    ].join("\n"),
  );
  const debt = scanFile(path.join(screens, "debt.tsx"), path.join(displayRoot, "debt.tsx"));
  if (!debt.some((violation) => violation.rule === "one-off-dimension")) {
    throw new Error("the debt-copy screen (820/1040/760/150/280/64/880/96) did not fail");
  }

  // 2. The JSX-prop form: `maxHeight={720}` is a call-site number too.
  write("jsx.tsx", `import { Dialog } from "nsh";\nexport const X = <Dialog maxHeight={720} />;`);
  const jsx = scanFile(path.join(screens, "jsx.tsx"), path.join(displayRoot, "jsx.tsx"));
  if (!jsx.some((violation) => violation.rule === "one-off-dimension" && violation.value.includes("720"))) {
    throw new Error("a JSX numeric prop (maxHeight={720}) did not fail");
  }
  //    and a JSX prop that *reads the token* passes: the same number is legal
  //    when it is a name, and illegal when it is a literal — that is the rule.
  write("jsx-ok.tsx", `import { Dialog } from "nsh";\nimport { overlay } from "../ui/kit";\nexport const X = <Dialog maxHeight={overlay.tall} />;`);
  const jsxOk = scanFile(path.join(screens, "jsx-ok.tsx"), path.join(displayRoot, "jsx-ok.tsx"));
  if (jsxOk.length > 0) throw new Error(`a token-reading JSX prop reported ${jsxOk.length} violation(s)`);

  // 2b. (a) A number anywhere in a size *expression*: a ternary branch, a
  //     `??` fallback, a `Math.max(...)` argument — not only right after `:`.
  write(
    "expressions.tsx",
    [
      `import { Dialog, Sheet, View } from "nsh";`,
      `export const A = <Dialog maxHeight={isMobile() ? 520 : 600} />;`,
      `export const B = <Sheet maxHeight={cond ? 820 : 1040} />;`,
      `export const C = <View style={{ maxWidth: Math.max(1040, 200) }} />;`,
      `export const D = <View style={{ maxWidth: props.maxWidth ?? 1040 }} />;`,
      `export const E = <View style={{ width: isMobile() ? "100%" : 140 }} />;`,
      `export const F = <View style={{ paddingLeft: (depth - 1) * 14 }} />;`,
      `export const G = <View style={{ width: windowSize().width - 32, height: 48 }} />;`,
    ].join("\n"),
  );
  const expressions = scanFile(path.join(screens, "expressions.tsx"), path.join(displayRoot, "expressions.tsx"));
  for (const value of ["520", "600", "820", "1040", "200", "140", "48", "32"]) {
    if (!expressions.some((violation) => violation.rule === "one-off-dimension" && violation.value.includes(value))) {
      throw new Error(`the expression-valued ${value} (ternary/??/Math.max/subtraction) did not fail`);
    }
  }
  //      and a factor (`depth * 14`, `Math.round(x * 1.45)`) is a step, not a
  //      box: the step is named, the multiplication is not a magnitude.
  write("factor.tsx", `export const H = <View style={{ paddingLeft: depth * step.depth, lineHeight: Math.round(typeScale.sm * lineHeight.snug) }} />;`);
  if (scanFile(path.join(screens, "factor.tsx"), path.join(displayRoot, "factor.tsx")).length > 0) {
    throw new Error("a named step multiplication was reported as a size literal");
  }

  // 2c. Multiline values and arithmetic/encoded literals are the same
  //     magnitude: the scan reads the whole expression, not one line.
  write(
    "multiline.tsx",
    [
      `import { Dialog, View } from "nsh";`,
      `export const A = <Dialog`,
      `  maxHeight={isMobile()`,
      `    ? 520`,
      `    : 600}`,
      `/>;`,
      `export const B = <View style={{`,
      `  width: 820,`,
      `  flex: 1,`,
      `}} />;`,
    ].join("\n"),
  );
  const multiline = scanFile(path.join(screens, "multiline.tsx"), path.join(displayRoot, "multiline.tsx"));
  for (const value of ["520", "600", "820"]) {
    if (!multiline.some((violation) => violation.rule === "one-off-dimension" && violation.value.includes(value))) {
      throw new Error(`a multiline size (${value}) did not fail`);
    }
  }
  write(
    "arithmetic.tsx",
    [
      `export const A = <View style={{ width: 240 * 2 }} />;`,
      `export const B = <View style={{ width: +820 }} />;`,
      `export const C = <View style={{ width: 1e3 }} />;`,
      `export const D = <View style={{ width: 0x340 }} />;`,
      `export const E = <View style={{ width: 2 * 260 }} />;`,
    ].join("\n"),
  );
  const arithmetic = scanFile(path.join(screens, "arithmetic.tsx"), path.join(displayRoot, "arithmetic.tsx"));
  if (arithmetic.filter((violation) => violation.rule === "one-off-dimension").length < 5) {
    throw new Error("the arithmetic/encoded size fixtures did not all fail");
  }

  // 2d. The Skeleton exception is the tag's own attribute range: a size
  //     *before* the tag is not the placeholder's.
  write("skel-before.tsx", `export const A = <View style={{ height: 48, flex: 1 }}><Skeleton /></View>;`);
  if (!scanFile(path.join(screens, "skel-before.tsx"), path.join(displayRoot, "skel-before.tsx")).some((violation) => violation.value === "height: 48")) {
    throw new Error("a size before the <Skeleton> tag was excused");
  }

  // 3. The touch floor as a literal, in both forms.
  write("touch.tsx", `export const A = <View style={{ height: 44 }} />;\nexport const B = <View minHeight={44} />;`);
  const touch = scanFile(path.join(screens, "touch.tsx"), path.join(displayRoot, "touch.tsx"));
  if (!touch.some((violation) => violation.rule === "touch-literal")) throw new Error("the 44 touch literal did not fail");
  // 44 is also a token (rowHeight.base / touchTarget); the touch rule must
  // still claim it, because a page must not write the floor directly.
  if (!touch.every((violation) => violation.rule === "touch-literal")) throw new Error("44 was excused as a token on a touch property");

  // 4. The corner rule: a comment cannot satisfy it, and a curve in a
  //    sibling object does not count for this object.
  const kitDir = path.join(web, "src", "ui", "kit", "components");
  fs.mkdirSync(kitDir, { recursive: true });
  const rounded = path.join(kitDir, "rounded.tsx");
  fs.writeFileSync(rounded, `// borderCurve: "continuous" in a comment must not count\nexport function Rounded() {\n  return <View style={{ borderRadius: 8 }} />;\n}\n`);
  const kitBad = scanRounded(web);
  if (!kitBad.some((violation) => violation.rule === "rounded-without-curve")) {
    throw new Error("a rounded kit component whose only curve is in a comment did not fail");
  }
  fs.writeFileSync(rounded, `export function Rounded() {\n  return <View style={{ borderRadius: 8, borderCurve: "continuous" }} />;\n}\n`);
  const kitClean = scanRounded(web);
  if (kitClean.length > 0) throw new Error(`a curved kit component still reports ${kitClean.length} violation(s)`);
  fs.rmSync(rounded);

  // 4c. (b) A trailing `//` comment cannot satisfy the corner rule: the curve
  //     must be a real property of the style object.
  fs.writeFileSync(rounded, `export function Rounded() {\n  return <View style={{ borderRadius: 8 }} />; // borderCurve: "continuous"\n}\n`);
  const slashBad = scanRounded(web);
  if (!slashBad.some((violation) => violation.rule === "rounded-without-curve")) {
    throw new Error("a // comment satisfied the corner rule");
  }
  fs.rmSync(rounded);

  // 4d. (f) A sibling array entry's `corners()` counts: the style prop is one
  //     surface, so `style={[corners(), { borderRadius: radius.md }]}` passes.
  write("array.tsx", `export const A = <View style={[corners(), { borderRadius: radius.md }]} />;`);
  const arrayClean = scanRounded(web);
  if (arrayClean.some((violation) => violation.file.includes("array.tsx"))) {
    throw new Error("a sibling corners() in the style array was falsely flagged");
  }
  write("array.tsx", `export const A = <View style={[{ opacity: 0.5 }, { borderRadius: radius.md }]} />;`);
  if (!scanRounded(web).some((violation) => violation.file.includes("array.tsx"))) {
    throw new Error("a style array with no curve at all was not flagged");
  }
  fs.rmSync(path.join(screens, "array.tsx"));

  //    and a rounded *screen* surface without the curve fails too (the kit is
  //    not the only surface the spec names).
  write("rounded-screen.tsx", `export const R = <View style={{ borderRadius: 8 }} />;`);
  const screenBad = scanRounded(web);
  if (!screenBad.some((violation) => violation.rule === "rounded-without-curve" && violation.file.includes("screens/rounded-screen"))) {
    throw new Error("a rounded screen surface without borderCurve did not fail");
  }
  fs.rmSync(path.join(screens, "rounded-screen.tsx"));

  // 4b. (c) The Skeleton exception covers the placeholder tag's own attributes
  //     only: a number elsewhere on the same line is still a page's box.
  write(
    "placeholder.tsx",
    `export const A = <View><Skeleton width={48} height={12} /><View style={{ height: 48 }} /></View>;`,
  );
  const placeholder = scanFile(path.join(screens, "placeholder.tsx"), path.join(displayRoot, "placeholder.tsx"));
  if (!placeholder.some((violation) => violation.rule === "one-off-dimension" && violation.value === "height: 48")) {
    throw new Error("a dimension beside a <Skeleton> on the same line was excused");
  }
  write("placeholder.tsx", `export const A = <Skeleton width={48} height={12} />;`);
  if (scanFile(path.join(screens, "placeholder.tsx"), path.join(displayRoot, "placeholder.tsx")).length > 0) {
    throw new Error("the Skeleton's own placeholder props were reported");
  }

  // 5. The exemption: without a reason it fails as its own violation; with one
  //    it excuses exactly the named rule.
  write("exempt.tsx", `export const X = <View style={{ width: 275 }} />; {/* kit-size: allow-one-off-dimension */}`);
  if (!scanFile(path.join(screens, "exempt.tsx"), path.join(displayRoot, "exempt.tsx")).some((violation) => violation.rule === "exemption-without-reason")) {
    throw new Error("an allow-* without a reason did not fail");
  }
  write("exempt.tsx", `export const X = <View style={{ width: 275 }} />; {/* kit-size: allow-one-off-dimension a preview tile's width */}`);
  if (scanFile(path.join(screens, "exempt.tsx"), path.join(displayRoot, "exempt.tsx")).some((violation) => violation.rule === "one-off-dimension")) {
    throw new Error("a reasoned exemption did not excuse the rule");
  }

  // 6. The ladders still fire.
  write("ladders.tsx", `export const G = <View style={{ gap: 5, fontSize: 15, borderRadius: 13 }} />;`);
  const ladders = scanFile(path.join(screens, "ladders.tsx"), path.join(displayRoot, "ladders.tsx"));
  for (const rule of ["off-ladder-gap", "raw-font-size", "raw-radius"]) {
    if (!ladders.some((violation) => violation.rule === rule)) throw new Error(`no violation for rule ${rule}`);
  }

  // 7. The clean fixture: tokens only, in both forms, scans clean.
  write(
    "good.tsx",
    [
      `import { View } from "nsh";`,
      `import { space, typeScale, radius, column, box, rowHeight, overlay } from "../ui/kit";`,
      `import { touchStyle } from "../ui/kit";`,
      `export function Good() {`,
      `  return (`,
      `    <View style={{ gap: space.md, paddingHorizontal: space.lg, width: column.wide, height: box.row, borderRadius: radius.md, borderCurve: "continuous" }}>`,
      `      <Text style={{ fontSize: typeScale.base }}>ok</Text>`,
      `      <View style={touchStyle(true)} />`,
      `      <Dialog maxHeight={overlay.form} />`,
      `    </View>`,
      `  );`,
      `}`,
    ].join("\n"),
  );
  // 7b. Completeness: every number-bearing member of the installed typings is
  //     in the generated vocabulary with a size kind. A NSH rename or a new
  //     length property that the generator missed fails here, not in review.
  const vocabularyProblems = [];
  try {
    const types = path.resolve(DEFAULT_WEB, ".nsh/types/nsh/types.d.ts");
    if (fs.existsSync(types)) {
      const derived = deriveVocabulary(fs.readFileSync(types, "utf8"));
      for (const [property] of derived) {
        if (!(property in SIZE_KIND)) vocabularyProblems.push(`ties: ${property} is number-bearing but not in SIZE_KIND`);
      }
    }
  } catch (error) {
    vocabularyProblems.push(`vocabulary check failed: ${error.message}`);
  }
  //    and the gate's own scan regex must name each guarded property, so a
  //    property cannot be in the table yet invisible to the scan.
  for (const property of Object.keys(SIZE_KIND)) {
    if (!new RegExp(`\\b${property}\\b`).test(SIZE_PROPERTIES.join(" "))) vocabularyProblems.push(`scan: ${property} is in SIZE_KIND but not scanned`);
  }
  //    Corner radii: every radius member of SIZE_KIND must be in the corner
  //    scan's name list, so a logical radius (`borderTopStartRadius`) cannot
  //    fall outside the curve contract.
  for (const property of Object.keys(SIZE_KIND)) {
    if (SIZE_KIND[property] === "radius" && !CORNER_PROPERTY.test(`${property}: 8`)) vocabularyProblems.push(`corner: ${property} is a radius but the corner scan does not name it`);
    CORNER_PROPERTY.lastIndex = 0;
  }
  if (vocabularyProblems.length > 0) throw new Error(`vocabulary: ${vocabularyProblems.join("; ")}`);

  // 7c. Escaped-name false positives: the same spelling in a comment, a string
  //     value and JSX text is prose. It must pass — and must not decode into a
  //     phantom `height:` size either.
  const PROSE = [
    ["comment", `// a note about ${"\\"}u0068eight: 760\nexport const A = 1;`],
    ["string value", `export const A = <Text>{"${"\\"}u0068eight: 760"}</Text>;`],
    ["jsx text", `export const A = <Text>note ${"\\"}u0068eight: 760</Text>;`],
    ["attribute label", `export const A = <View accessibilityLabel="${"\\"}u0068eight: 760" />;`],
    ["comment with braces", `// e.g. { ${"\\"}u0068eight: 760 }\nexport const A = 1;`],
    ["block comment with a comma", `/* a, { ${"\\"}u0068eight: 760 } */\nexport const A = 1;`],
    ["string value with braces", `export const A = <Text>{"{ ${"\\"}u0068eight: 760 }"}</Text>;`],
    ["label with braces", `export const A = <View accessibilityLabel="{ ${"\\"}u0068eight: 760 }" />;`],
    ["javascript string in JSX", `export const A = <Text>{'{ ${"\\"}u0068eight: 760 }'}</Text>;`],
    ["template literal in JSX", `export const A = <Text>{\`note { ${"\\"}u0068eight: 760 }\`}</Text>;`],
    ["template literal label", `export const A = <View accessibilityLabel={\`{ ${"\\"}u0068eight: 760 }\`} />;`],
    ["template literal value", `export const A = { label: \`x { ${"\\"}u0068eight: 760 }\` };`],
  ];
  const proseProblems = [];
  for (const [label, fixture] of PROSE) {
    write("prose.tsx", fixture);
    const hits = scanFile(path.join(screens, "prose.tsx"), path.join(displayRoot, "prose.tsx"));
    fs.rmSync(path.join(screens, "prose.tsx"));
    if (hits.length > 0) proseProblems.push(`${label} reported ${hits.length} violation(s): ${hits.map((v) => v.rule).join(",")}`);
  }
  if (proseProblems.length > 0) throw new Error(`escaped-name prose controls: ${proseProblems.join("; ")}`);

  // 8. The adversarial matrix: every rule gets a multiline variant and an
  //    encoded/separator variant; both must fail. This is the structural
  //    control — a future line-scoped regex or a new literal spelling surfaces
  //    here as a matrix row, not as a review finding.
  const MATRIX = [
    ["one-off-dimension", "multiline", `export const A = <View style={{ width:\n  820,\n}} />;`, "820"],
    ["one-off-dimension", "separator", `export const A = <View style={{ width: 8_20 }} />;`, "8_20"],
    ["one-off-dimension", "encoded", `export const A = <View style={{ width: 0x3_40 }} />;`, "0x3_40"],
    ["off-ladder-gap", "multiline", `export const A = <View style={{ gap:\n  5,\n}} />;`, "5"],
    ["off-ladder-gap", "separator", `export const A = <View style={{ gap: 5_0 }} />;`, "5_0"],
    ["raw-font-size", "multiline", `export const A = <View style={{ fontSize:\n  15,\n}} />;`, "15"],
    ["raw-font-size", "separator", `export const A = <View style={{ fontSize: 1_5 }} />;`, "1_5"],
    ["raw-radius", "multiline", `export const A = <View style={{ borderRadius:\n  13,\n}} />;`, "13"],
    ["raw-radius", "separator", `export const A = <View style={{ borderRadius: 1_3 }} />;`, "1_3"],
    ["touch-literal", "multiline", `export const A = <View style={{ height:\n  44,\n}} />;`, "44"],
    ["touch-literal", "separator", `export const A = <View style={{ height: 4_4 }} />;`, "4_4"],
    ["raw-window-width", "multiline", `export const A = <View when={windowSize().width\n  < 1024}>x</View>;`, "windowSize().width comparison"],
    ["raw-window-width", "separator", `export const A = <View when={windowSize().width < 1_024}>x</View>;`, "windowSize().width comparison"],
    ["rounded-without-curve", "multiline", `export const A = <View style={{\n  borderRadius:\n    8,\n}} />;`, "borderRadius without borderCurve"],
    ["rounded-without-curve", "separator", `export const A = <View style={{ borderRadius: 1_2 }} />;`, "borderRadius without borderCurve"],
    ["rounded-without-curve", "computed", `export const A = <View style={{ ["borderRadius"]: 13 }} />;`, "borderRadius without borderCurve"],
    ["off-ladder-gap", "logical", `export const A = <View style={{ marginStart: 24 }} />;`, "marginStart: 24"],
    ["off-ladder-gap", "computed", `export const A = <View style={{ ["gap"]: 5 }} />;`, "gap: 5"],
    ["one-off-dimension", "computed", `export const A = <View style={{ ["height"]: 760 }} />;`, "height: 760"],
    ["one-off-dimension", "inset", `export const A = <View style={{ inset: 8 }} />;`, "inset: 8"],
    ["one-off-dimension", "start", `export const A = <View style={{ start: 40 }} />;`, "start: 40"],
    ["one-off-dimension", "quoted-key", `export const A = <View style={{ "height": 760 }} />;`, "height: 760"],
    ["off-ladder-gap", "quoted-key", `export const A = <View style={{ 'marginStart': 24 }} />;`, "marginStart: 24"],
    ["off-ladder-gap", "escaped-name", "export const A = <View style={{ ma" + "\\" + "u0072ginStart: 24 }} />;", "marginStart: 24"],
    ["rounded-without-curve", "logical-radius", `export const A = <View style={{ borderTopStartRadius: radius.md }} />;`, "borderRadius without borderCurve"],
    ["rounded-without-curve", "logical-radius-end", `export const A = <View style={{ borderBottomEndRadius: radius.lg }} />;`, "borderRadius without borderCurve"],
    ["one-off-dimension", "leading-escape", "export const A = <View style={{ \\u0068eight: 760 }} />;", "height: 760"],
    ["escaped-name", "quoted-escape", "export const A = <View style={{ \"he\\u0068ght\": 760 }} />;", "he\\u0068ght"],
    ["escaped-name", "computed-escape", "export const A = <View style={{ [\"\\u0068eight\"]: 760 }} />;", "\\u0068eight"],
    ["one-off-dimension", "bare-computed", "export const A = <View style={{ [height]: 760 }} />;", "height: 760"],
    ["escaped-name", "bare-computed-escape", "export const A = <View style={{ [\\u0068eight]: 760 }} />;", "\\u0068eight"],
  ];
  const matrixProblems = [];
  for (const [rule, variant, fixture, expected] of MATRIX) {
    write("matrix.tsx", fixture);
    const hits = rule === "rounded-without-curve"
      ? scanRounded(web).filter((violation) => violation.rule === rule && violation.file.includes("matrix.tsx"))
      : scanFile(path.join(screens, "matrix.tsx"), path.join(displayRoot, "matrix.tsx")).filter((violation) => violation.rule === rule && violation.value.includes(expected));
    fs.rmSync(path.join(screens, "matrix.tsx"));
    if (hits.length === 0) matrixProblems.push(`${rule}/${variant} was not caught`);
  }
  // The computed-key corner case runs through scanRounded, which reads the
  // same normalized text.
  // The Skeleton range control: the placeholder's own numbers pass, a number
  // before the tag fails (its multiline form too).
  write("matrix.tsx", `export const A = <Skeleton width={48} height={12} />;\nexport const B = <View style={{ height:\n  48,\n}}><Skeleton /></View>;`);
  const skelHits = scanFile(path.join(screens, "matrix.tsx"), path.join(displayRoot, "matrix.tsx"));
  fs.rmSync(path.join(screens, "matrix.tsx"));
  if (!skelHits.some((violation) => violation.rule === "one-off-dimension" && violation.value === "height: 48")) {
    matrixProblems.push("Skeleton-range/multiline-before-tag was not caught");
  }
  if (skelHits.length !== 1) matrixProblems.push(`Skeleton-range control reported ${skelHits.length} violation(s) (expected exactly the before-tag size)`);
  // A clean control per rule: named reads pass.
  write(
    "matrix-clean.tsx",
    [
      `import { View } from "nsh";`,
      `export const A = <View style={{ gap: space.md, fontSize: typeScale.base, borderRadius: radius.md, borderCurve: "continuous", height: touchStyle(true) }} />;`,
    ].join("\n"),
  );
  const cleanMatrix = scanFile(path.join(screens, "matrix-clean.tsx"), path.join(displayRoot, "matrix-clean.tsx"));
  fs.rmSync(path.join(screens, "matrix-clean.tsx"));
  if (cleanMatrix.length > 0) matrixProblems.push(`the clean control reported ${cleanMatrix.length} violation(s)`);
  if (matrixProblems.length > 0) throw new Error(`adversarial matrix: ${matrixProblems.join("; ")}`);

  for (const file of ["debt.tsx", "jsx.tsx", "jsx-ok.tsx", "touch.tsx", "exempt.tsx", "ladders.tsx", "multiline.tsx", "arithmetic.tsx", "skel-before.tsx", "factor.tsx", "placeholder.tsx"]) fs.rmSync(path.join(screens, file), { force: true });
  const clean = scanFile(path.join(screens, "good.tsx"), path.join(displayRoot, "good.tsx"));
  if (clean.length > 0) {
    throw new Error(`the clean fixture still reports ${clean.length} violation(s): ${clean.map((v) => `${v.line}:${v.rule}`).join(", ")}`);
  }

  fs.rmSync(dir, { recursive: true, force: true });
  console.log("kit-size-lint: self-test PASS — debt-copy, JSX-prop, multiline, arithmetic/encoded, numeric separators, Skeleton-range, //-comment-curve, sibling-array-curve, vocabulary completeness, escaped-name prose controls (comment/string/JSX text/attribute/template pass, braces and commas included), and the per-rule adversarial matrix (multiline/encoded/separator/computed/logical/escaped variants) all behave");
  return 0;
}

// ---------------------------------------------------------------------------

function parseArgs(argv) {
  const args = { web: DEFAULT_WEB, webExplicit: false, selfTest: false };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--web") {
      const next = argv[++i];
      if (!next) throw new Error("--web needs a directory");
      args.web = path.resolve(next);
      args.webExplicit = true;
    } else if (arg === "--self-test") args.selfTest = true;
    else if (arg === "--help" || arg === "-h") args.help = true;
    else throw new Error(`unknown argument: ${arg}`);
  }
  return args;
}

function main() {
  let args;
  try {
    args = parseArgs(process.argv.slice(2));
  } catch (error) {
    console.error(`kit-size-lint: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log("usage: node scripts/kit-size-lint.mjs [--web <dir>] [--self-test]");
    return 0;
  }

  let failed = 0;
  if (args.selfTest) {
    try {
      failed = runSelfTest();
    } catch (error) {
      console.error("kit-size-lint: self-test FAIL");
      console.error(`  ${error.message}`);
      failed = 1;
    }
  }
  if (args.selfTest && !args.webExplicit) return failed;

  const violations = [];
  let vocabulary;
  try {

    const files = surfaces(args.web);
    if (files.length === 0) throw new Error(`no screens at ${path.join(args.web, "src", "screens")} (pass --web <dir>)`);
    for (const file of files) {
      violations.push(...scanFile(file, path.relative(path.dirname(args.web), file)));
    }
    violations.push(...scanRounded(args.web));
  } catch (error) {
    console.error(`kit-size-lint: ${error.message}`);
    return 2;
  }

  for (const violation of violations) {
    console.log(`${violation.file}:${violation.line} ${violation.rule} ${violation.value} — ${violation.reason}`);
  }
  const screens = path.join(path.basename(args.web), "src", "screens");
  const weights = path.join(path.basename(args.web), "src", "weights");
  if (violations.length > 0) {
    console.log(`kit-size-lint: ${violations.length} violation(s) in ${screens}, ${weights} and ${path.join(path.basename(args.web), "App.tsx")}`);
    return 1;
  }
  console.log(`kit-size-lint: clean — ${screens}, ${weights} and ${path.join(path.basename(args.web), "App.tsx")} write no one-off sizes`);
  return failed;
}

process.exit(main());
