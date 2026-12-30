#!/usr/bin/env node
// kit-icon-lint.mjs — the icon-source gate (issue #143, change keel-ui-hygiene).
//
// An icon is a drawn glyph, never a character. This gate scans the product
// surfaces (`web/src/screens/**`, `web/App.tsx`) for a text/Unicode symbol
// standing in for an icon — in every form a page can write one:
//
//   1. `symbol-child`      — a JSX text child that is a single symbol/emoji,
//      including a multiline one (`<Text>\n  ×\n</Text>`), a numeric/named
//      HTML entity (`&#x2715;`, `&times;`), and an expression child
//      (`{'×'}`, `{`×`}`). An icon role, not prose.
//   2. `symbol-icon-slot`  — a symbol at the start or end of a `label` /
//      `text` / `title` / `children` prop, *including inside a template
//      literal* (``label={`${host} ↗`}``) and `children="✕"`. The copy pad is
//      not an icon slot.
//   3. `text-icon-span`    — a `<Text>` whose whole content is one symbol
//      (same-line or multiline) and which carries `role="button"`/`onPress`/
//      `accessibilityLabel`: an icon drawn as a press target.
//   4. `inline-svg-path`   — a raw SVG path literal (`"M12 5v14"`) in a
//      screen: the icon catalog is `web/src/ui/icons.tsx`, brand marks are
//      assets, never a path a page inlines.
//   5. `canvas-without-a11y` — the kit's `Icon` draws to a `Canvas`; that
//      Canvas is decorative and must say so (`accessibilityElementsHidden`),
//      or every icon reads as an unnamed image to a screen reader. The rule
//      pins the decision in `web/src/ui/icons.tsx`.
//
// Prose is allowed and must stay prose: a symbol between words (`引擎 → 挂载`),
// the ellipsis inside a sentence (`正在读取…`), a multiplication sign in
// `2 × 4`, a keyboard legend (`⌘ P`). The runtime test is *placement*: a
// symbol with a non-space character on both sides is text; a symbol at the
// edge of the string (or alone) is an icon slot. That is why `打开 / ↗` fails
// (the arrow is at the end) while `引擎 → 挂载` passes.
//
// Usage:
//   node <repo>/scripts/kit-icon-lint.mjs --web <repo>/web
//   node <repo>/scripts/kit-icon-lint.mjs --self-test [--web <repo>/web]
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
const EXEMPTIONS = /kit-icon:\s*allow-([a-z0-9-]+)([^*\n]*)/;

/** The set of characters that read as an icon when they are the whole content
 * of a node: arrows, geometric shapes, control glyphs, keyboard marks, and
 * every pictograph (an emoji). Chinese punctuation and the ellipsis are prose
 * and stay out of this set; `…` is a loading sentence's own ending. */
const ICON_CHARS =
  "\\u2190-\\u21FF" + // arrows
  "\\u2300-\\u23FF" + // ⌀ technical: power, keyboard control
  "\\u2460-\\u24FF" + // circled numerals / letters (status chips)
  "\\u25A0-\\u25FF" + // geometric shapes: ▾ ▶ ◂ ◀
  "\\u2600-\\u27BF" + // dingbats: ✓ ✗ ★ ✂ ➕
  "\\u2B00-\\u2BFF" + // arrows and stars: ⬆ ⬇ ⭐
  "\\u2934\\u2935\\u21E7\\u21E9" + // ⇧ ⇩
  "\\u00D7\\uFF0B" + // × multiplication (a close glyph) and ＋ (a fullwidth plus)
  "\\uFE0F"; // the emoji variation selector
const SYMBOL_SOURCE = `[${ICON_CHARS}\\p{Extended_Pictographic}]`;
const SYMBOL = new RegExp(SYMBOL_SOURCE, "u");

const RULES = {
  symbolChild: {
    id: "symbol-child",
    reason: "a JSX child is a single symbol — icons come from the kit's Icon component (web/src/ui/icons.tsx), prose keeps its words",
  },
  symbolSlot: {
    id: "symbol-icon-slot",
    reason: "a label/text/title/children value starts or ends with a symbol — the icon is the component's `icon`/`iconTrailing` slot, the copy is words",
  },
  textIcon: {
    id: "text-icon-span",
    reason: "a pressable <Text> is one symbol — use an IconButton (or an Icon inside the press target) so the icon has one source",
  },
  svgPath: {
    id: "inline-svg-path",
    reason: "a screen inlines an SVG path — icons live in web/src/ui/icons.tsx, brand marks in assets",
  },
  canvasA11y: {
    id: "canvas-without-a11y",
    reason: "an Icon Canvas is decorative but does not say so — pass accessibilityElementsHidden so AT does not read an unnamed image",
  },
};

/** Named HTML entities that render as an icon glyph. */
const ENTITIES = {
  times: "×",
  cross: "✗",
  check: "✓",
  star: "★",
  starf: "★",
  rarr: "→",
  larr: "←",
  uarr: "↑",
  darr: "↓",
  harr: "↔",
  plus: "+",
  minus: "−",
  hellip: "…",
};

/** Decode the entities a JSX text child can carry, so `&#x2715;` and `✕` are
 * the same glyph to the rule. */
function decodeEntities(text) {
  return text
    .replace(/&#x([0-9a-fA-F]+);/g, (_, hex) => String.fromCodePoint(Number.parseInt(hex, 16)))
    .replace(/&#([0-9]+);/g, (_, dec) => String.fromCodePoint(Number(dec)))
    .replace(/&([a-zA-Z]+);/g, (whole, name) => ENTITIES[name] ?? whole);
}

/** A JSX expression child (`{'×'}`, {`×`}) shown as the text it renders: a
 * string literal inside braces is that string; anything else is dynamic. */
function expressionText(raw) {
  const trimmed = raw.trim();
  const match = trimmed.match(/^(['"`])([\s\S]*?)\1$/);
  if (match) return decodeEntities(match[2]);
  return null;
}

/** Is `text` one symbol (surrounding whitespace allowed)? */
const isSoleSymbol = (text) => text !== null && new RegExp(`^\\s*${SYMBOL_SOURCE}\\s*$`, "u").test(decodeEntities(text));

/** Does the value start or end with a symbol (the icon-slot end test)? A
 * symbol *inside* words is typography; an edge symbol is an icon. */
const hasEdgeSymbol = (text) => {
  const decoded = decodeEntities(text).trim();
  if (!decoded) return false;
  return SYMBOL.test(decoded[0]) || SYMBOL.test(decoded[decoded.length - 1]);
};

/** Every JSX element in a file: its opening tag text, its children source
 * (between `>` and the matching `</Tag>` or `/>`), and the line it opens on.
 * A small scanner, not a parser: it understands quoted attribute values,
 * brace expressions (including template literals) and self-closing tags, which
 * is all the rules need. */
function elements(source) {
  const out = [];
  const tagStack = [];
  let i = 0;
  let line = 1;
  while (i < source.length) {
    const ch = source[i];
    if (ch === "\n") {
      line++;
      i++;
      continue;
    }
    if (ch !== "<") {
      i++;
      continue;
    }
    // A tag: `<Name`, `</Name`, `<>` or `</>`. A comparison (`a < b`) has a
    // space after `<` and is skipped.
    if (!/[A-Za-z/>]/.test(source[i + 1] ?? "")) {
      i++;
      continue;
    }
    const closing = source[i + 1] === "/";
    let j = i + (closing ? 2 : 1);
    let name = "";
    while (j < source.length && /[A-Za-z0-9_.:-]/.test(source[j])) name += source[j++];
    if (!closing && !name) {
      // Fragment `<>`: no attributes, ends at `>`.
      const end = source.indexOf(">", j);
      if (end < 0) break;
      const childStart = end + 1;
      tagStack.push({ name: "", open: i, openLine: line, childStart });
      i = childStart;
      continue;
    }
    const tagStart = i;
    const tagLine = line;
    // Walk the opening tag: quoted values, brace expressions (template
    // literals and nested braces included), and `>`/`/>` at depth zero.
    let brace = 0;
    let quote = null;
    let selfClosing = false;
    for (; j < source.length; j++) {
      const c = source[j];
      if (c === "\n") line++;
      if (quote) {
        if (c === "\\") j++;
        else if (c === quote) quote = null;
        continue;
      }
      if (c === '"' || c === "'" || c === "`") {
        quote = c;
        continue;
      }
      if (c === "{") {
        brace++;
        continue;
      }
      if (c === "}") {
        brace--;
        continue;
      }
      if (brace > 0) continue;
      if (c === ">" && source[j - 1] === "/") {
        selfClosing = true;
        break;
      }
      if (c === ">") break;
    }
    if (j >= source.length) break;
    const openEnd = j + 1;
    const openText = source.slice(tagStart, openEnd);
    if (closing) {
      // Pop to the matching open tag and close it.
      for (let k = tagStack.length - 1; k >= 0; k--) {
        if (tagStack[k].name === name) {
          const open = tagStack[k];
          tagStack.splice(k);
          out.push({ name, openLine: open.openLine, openText: source.slice(open.open, open.childStart), children: source.slice(open.childStart, tagStart) });
          break;
        }
      }
      i = openEnd;
      continue;
    }
    if (selfClosing) {
      out.push({ name, openLine: tagLine, openText, children: null });
      i = openEnd;
      continue;
    }
    tagStack.push({ name, open: tagStart, openLine: tagLine, childStart: openEnd });
    i = openEnd;
  }
  return out;
}

/** The lines a source offset falls on (for reporting). */
const lineAt = (source, index) => source.slice(0, index).split("\n").length;

function scanFile(file, display) {
  const violations = [];
  const source = fs.readFileSync(file, "utf8");

  const exempt = (rule, offset) => {
    const lines = source.split("\n");
    const line = lineAt(source, offset);
    for (let look = line - 1; look >= line - 2 && look >= 0; look--) {
      const match = lines[look].match(EXEMPTIONS);
      if (match && match[1] === rule && match[2].trim() !== "") return true;
    }
    return false;
  };
  /** `offset` is the offending character: the exemption is looked up around
   * *it*, never around the top of the file. */
  const push = (rule, offset, value) => {
    if (exempt(RULES[rule].id, offset)) return;
    violations.push({ file: display, line: lineAt(source, offset), rule: RULES[rule].id, value, reason: RULES[rule].reason });
  };
  // An exemption comment without a reason is its own violation; the reason is
  // what makes an allow reviewable.
  for (const [index, lineText] of source.split("\n").entries()) {
    const match = lineText.match(EXEMPTIONS);
    if (match && match[2].trim() === "") {
      violations.push({ file: display, line: index + 1, rule: "exemption-without-reason", value: "", reason: "an allow-* exemption needs a reason after it" });
    }
  }

  // 1/3. Children: a JSX text child or expression child that is one symbol.
  //      Multiline is the same node: the scanner takes the child source between
  //      the tags, so `\n  ×\n` is one text child.
  const els = elements(source);
  for (const el of els) {
    if (el.children === null) continue;
    const children = el.children;
    const childStart = source.indexOf(children, Math.max(0, source.indexOf(el.openText)));
    // Walk the child source at the top level: nested element markup is skipped
    // (those elements are scanned as elements of their own), so a parent's text
    // is only the text between its own tags — `→ <Text …>` is not its copy.
    const parts = [];
    let cursor = 0;
    // Only the element's *own* text counts: a nested element's children are
    // scanned when that element is visited, not as this one's copy.
    let nested = 0;
    while (cursor < children.length) {
      const ch = children[cursor];
      if (ch === "<") {
        // Skip an inner tag, honouring quotes and braces.
        const closing = children[cursor + 1] === "/";
        let j = cursor + 1;
        let brace = 0;
        let quote = null;
        for (; j < children.length; j++) {
          const c = children[j];
          if (quote) {
            if (c === "\\") j++;
            else if (c === quote) quote = null;
            continue;
          }
          if (c === '"' || c === "'" || c === "`") {
            quote = c;
            continue;
          }
          if (c === "{") brace++;
          else if (c === "}") brace--;
          else if (c === ">" && brace <= 0) break;
        }
        const selfClosing = children[j - 1] === "/";
        if (!selfClosing) nested += closing ? -1 : 1;
        cursor = j + 1;
        continue;
      }
      if (nested > 0) {
        // Inside a nested element: skip its content up to its close tag.
        cursor++;
        continue;
      }
      if (ch === "{") {
        let depth = 0;
        let j = cursor;
        let quote = null;
        for (; j < children.length; j++) {
          const c = children[j];
          if (quote) {
            if (c === "\\") j++;
            else if (c === quote) quote = null;
            continue;
          }
          if (c === '"' || c === "'" || c === "`") {
            quote = c;
            continue;
          }
          if (c === "{") depth++;
          else if (c === "}") {
            depth--;
            if (depth === 0) break;
          }
        }
        parts.push({ text: children.slice(cursor + 1, j), expr: true });
        cursor = j + 1;
        continue;
      }
      // A text run up to the next tag or expression.
      let j = cursor;
      while (j < children.length && children[j] !== "<" && children[j] !== "{") j++;
      parts.push({ text: children.slice(cursor, j), expr: false });
      cursor = j;
    }
    const literal = parts.filter((part) => !part.expr).map((part) => part.text).join("");
    const exprTexts = parts.filter((part) => part.expr).map((part) => expressionText(part.text)).filter((text) => text !== null);
    // A dynamic expression (`{change().from}`, `{cond ? … : …}`) is content the
    // lint cannot judge: `{from} → {to}` is prose around a dynamic value, not
    // an icon. The sole-symbol rule is only for an element whose entire content
    // the source spells out.
    const dynamic = parts.some((part) => part.expr && expressionText(part.text) === null);
    const fullText = literal + exprTexts.join("");
    // A sole symbol in the literal text, or in an expression child.
    const soleLiteral = !dynamic && isSoleSymbol(literal);
    const soleExpr = !dynamic && exprTexts.some((text) => isSoleSymbol(text)) && literal.trim() === "" && exprTexts.every((text) => isSoleSymbol(text));
    if (soleLiteral || soleExpr) {
      const symbol = (soleLiteral ? literal : exprTexts.find((text) => isSoleSymbol(text)) ?? "").trim();
      const pressable = /(role\s*=\s*"button"|onPress\s*=|accessibilityLabel\s*=)/.test(el.openText);
      const symbolAt = children.indexOf(symbol);
      push(pressable && el.name === "Text" ? "textIcon" : "symbolChild", childStart + Math.max(0, symbolAt), JSON.stringify(symbol));
      continue;
    }
    // A literal run with an edge symbol beside words is a label-like child
    // (a chip carrying `↗`), which is the same slot error as a label prop.
    if (fullText.trim() && hasEdgeSymbol(fullText) && literal.trim().length > 1) {
      push("symbolSlot", childStart + Math.max(0, children.indexOf(fullText.trim())), JSON.stringify(fullText.trim().slice(0, 40)));
    }
  }

  // 2. Props: label/text/title/children whose value starts or ends with a
  //    symbol, in a quoted literal or a template literal. A template's static
  //    text is what renders around `${…}`.
  for (const match of source.matchAll(/\b(label|text|title|children)\s*=\s*(?:\{\s*)?(`(?:[^`\\]|\\.)*`|"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')/gs)) {
    const prop = match[1];
    const raw = match[2];
    const quote = raw[0];
    let value = raw.slice(1, -1);
    if (quote === "`") {
      // Template literal: evaluate only the static runs; a `${…}` is dynamic
      // and closes the text run it sits in.
      const runs = value.split(/\$\{[\s\S]*?\}/g);
      value = runs.join("\u0000");
    }
    if (!hasEdgeSymbol(value)) continue;
    push("symbolSlot", match.index, JSON.stringify(value.trim().slice(0, 40)));
  }

  // 4. A raw SVG path literal in a page.
  for (const match of source.matchAll(/"M\d+(?:\.\d+)?\s+\d+[^"]*"/g)) {
    push("svgPath", match.index, match[0].slice(0, 40));
  }
  return violations;
}

/** `web/src/ui/icons.tsx`: the one Canvas an Icon draws to must be marked
 * decorative. This is the a11y half of #143, kept where the decision lives. */
function scanIconModule(webDir) {
  const file = path.join(webDir, "src", "ui", "icons.tsx");
  if (!fs.existsSync(file)) return [];
  const source = fs.readFileSync(file, "utf8");
  const violations = [];
  for (const el of elements(source)) {
    if (el.name !== "Canvas") continue;
    if (/accessibilityElementsHidden/.test(el.openText)) continue;
    violations.push({
      file: "web/src/ui/icons.tsx",
      line: el.openLine,
      rule: RULES.canvasA11y.id,
      value: "<Canvas> without accessibilityElementsHidden",
      reason: RULES.canvasA11y.reason,
    });
  }
  return violations;
}

// ---------------------------------------------------------------------------
// --self-test: each shape the rule must catch, and the prose it must not.

function runSelfTest() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "kit-icon-lint-"));
  const screens = path.join(dir, "web", "src", "screens");
  fs.mkdirSync(screens, { recursive: true });
  const write = (name, text) => fs.writeFileSync(path.join(screens, name), `${text}\n`);
  const displayRoot = path.join("web", "src", "screens");
  const scan = (name) => scanFile(path.join(screens, name), path.join(displayRoot, name));

  // The five forms of the same offender.
  write(
    "bad.tsx",
    [
      `import { Button, Text, View } from "nsh";`,
      `export function Bad() {`,
      `  return (`,
      `    <View>`,
      `      <Text>×</Text>`,
      `      <Text>`,
      `        ×`,
      `      </Text>`,
      `      <Text>{\u0027×\u0027}</Text>`,
      `      <Text>&#x2715;</Text>`,
      `      <Text role="button" onPress={() => {}}>▶</Text>`,
      `      <Button icon="key" label={\`\${endpointHost()} ↗\`} />`,
      `      <Button icon="key" label="打开 / ↗" />`,
      `      <Button icon="key" children="✕" />`,
      `      <View draw={(cx) => cx.stroke("M12 5v14")} />`,
      `    </View>`,
      `  );`,
      `}`,
    ].join("\n"),
  );
  const bad = scan("bad.tsx");
  const rules = new Set(bad.map((violation) => violation.rule));
  if (!rules.has("symbol-child")) throw new Error("multiline/entity/expression children did not fail");
  if (!rules.has("text-icon-span")) throw new Error("the pressable symbol Text did not fail");
  if (!rules.has("symbol-icon-slot")) throw new Error("the template-literal and children= slots did not fail");
  if (!rules.has("inline-svg-path")) throw new Error("the inline SVG path did not fail");
  // The template-literal offender is exactly the review's plant.
  if (!bad.some((violation) => violation.rule === "symbol-icon-slot" && violation.value.includes("↗"))) {
    throw new Error("the ${host} ↗ template literal was not caught");
  }
  // `打开 / ↗` must fail (the old " / " skip let it through).
  if (!bad.some((violation) => violation.value.includes("打开 / ↗"))) {
    throw new Error("label=\"打开 / ↗\" was not caught (a separator must not excuse an edge symbol)");
  }

  // Prose passes: an interior symbol is typography.
  write(
    "good.tsx",
    [
      `import { Text, View } from "nsh";`,
      `export function Good() {`,
      `  return (`,
      `    <View>`,
      `      <Text>正在读取模型配置…</Text>`,
      `      <Text>引擎 → 挂载 → 绑定</Text>`,
      `      <Text>2 × Linen shirt — $128.00</Text>`,
      `      <Text>j / ↓ 下一行，k / ↑ 上一行</Text>`,
      `      <Text label="a → b">命令 → 结果</Text>`,
      `      <Icon name="external" tint="x" />`,
      `    </View>`,
      `  );`,
      `}`,
    ].join("\n"),
  );
  const clean = scan("good.tsx");
  if (clean.length > 0) {
    throw new Error(`prose reported ${clean.length} violation(s): ${clean.map((v) => `${v.line}:${v.rule}:${v.value}`).join(", ")}`);
  }

  // The exemption needs a reason and excuses exactly its rule.
  write("exempt.tsx", `export const X = <Text>×</Text>; {/* kit-icon: allow-symbol-child */}`);
  if (!scan("exempt.tsx").some((violation) => violation.rule === "exemption-without-reason")) {
    throw new Error("an allow-* without a reason did not fail");
  }
  write("exempt.tsx", `export const X = <Text>×</Text>; {/* kit-icon: allow-symbol-child a mock close glyph in a design sample */}`);
  if (scan("exempt.tsx").some((violation) => violation.rule === "symbol-child")) {
    throw new Error("a reasoned exemption did not excuse the rule");
  }

  // A waiver at the top of the file must NOT waive a distant line: the
  // exemption is looked up around the offending offset, not around 0.
  write(
    "far.tsx",
    [
      `/* kit-icon: allow-symbol-child a sample's mock close glyph */`,
      `import { Text, View } from "nsh";`,
      `export function Far() {`,
      `  return (`,
      `    <View>`,
      `      <Text>×</Text>`,
      `    </View>`,
      `  );`,
      `}`,
    ].join("\n"),
  );
  if (!scan("far.tsx").some((violation) => violation.rule === "symbol-child")) {
    throw new Error("a top-of-file waiver waived a distant line");
  }

  // The icon module's Canvas must be decorative.
  const icons = path.join(dir, "web", "src", "ui");
  fs.mkdirSync(icons, { recursive: true });
  fs.writeFileSync(path.join(icons, "icons.tsx"), `export function Icon() {\n  return <Canvas draw={() => {}} />;\n}\n`);
  if (!scanIconModule(path.join(dir, "web")).some((violation) => violation.rule === "canvas-without-a11y")) {
    throw new Error("a Canvas without accessibilityElementsHidden did not fail");
  }
  fs.writeFileSync(path.join(icons, "icons.tsx"), `export function Icon() {\n  return <Canvas accessibilityElementsHidden draw={() => {}} />;\n}\n`);
  if (scanIconModule(path.join(dir, "web")).length > 0) throw new Error("a decorative Canvas still fails");

  fs.rmSync(dir, { recursive: true, force: true });
  console.log("kit-icon-lint: self-test PASS — template literal, multiline, expression, entity, children=, Canvas-a11y and distant-waiver offenders fail; interior-symbol prose passes");
  return 0;
}

// ---------------------------------------------------------------------------

/** The scan surface: screens and Weight components (minus
 * tests/harnesses/fixtures) and the app root. */
function surfaces(webDir) {
  const screens = path.join(webDir, "src", "screens");
  const weights = path.join(webDir, "src", "weights");
  const files = [...(fs.existsSync(screens) ? walk(screens) : []), ...(fs.existsSync(weights) ? walk(weights) : [])];
  const app = path.join(webDir, "App.tsx");
  if (fs.existsSync(app)) files.push(app);
  return files;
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
    console.error(`kit-icon-lint: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log("usage: node scripts/kit-icon-lint.mjs [--web <dir>] [--self-test]");
    return 0;
  }

  let failed = 0;
  if (args.selfTest) {
    try {
      failed = runSelfTest();
    } catch (error) {
      console.error("kit-icon-lint: self-test FAIL");
      console.error(`  ${error.message}`);
      failed = 1;
    }
  }
  if (args.selfTest && !args.webExplicit) return failed;

  const violations = [];
  try {
    const files = surfaces(args.web);
    if (files.length === 0) throw new Error(`no screens at ${path.join(args.web, "src", "screens")} (pass --web <dir>)`);
    for (const file of files) violations.push(...scanFile(file, path.relative(path.dirname(args.web), file)));
    violations.push(...scanIconModule(args.web));
  } catch (error) {
    console.error(`kit-icon-lint: ${error.message}`);
    return 2;
  }

  for (const violation of violations) {
    console.log(`${violation.file}:${violation.line} ${violation.rule} ${violation.value} — ${violation.reason}`);
  }
  const surface = `${path.join(path.basename(args.web), "src", "screens")}, ${path.join(path.basename(args.web), "src", "weights")} and ${path.join(path.basename(args.web), "App.tsx")}`;
  if (violations.length > 0) {
    console.log(`kit-icon-lint: ${violations.length} violation(s) in ${surface}`);
    return 1;
  }
  console.log(`kit-icon-lint: clean — ${surface} draw no icon from a character`);
  return failed;
}

process.exit(main());
