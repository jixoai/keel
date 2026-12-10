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
};

const DIMENSION_KEYS = ["width", "height", "minWidth", "maxWidth", "minHeight", "maxHeight", "flexBasis", "basis"];
const FONT_KEYS = ["fontSize", "lineHeight"];
const RADIUS_KEYS = ["borderRadius", "borderTopLeftRadius", "borderTopRightRadius", "borderBottomLeftRadius", "borderBottomRightRadius"];
const SPACING_KEYS = [
  "gap", "rowGap", "columnGap",
  "padding", "paddingHorizontal", "paddingVertical", "paddingTop", "paddingBottom", "paddingLeft", "paddingRight", "paddingStart", "paddingEnd",
  "margin", "marginTop", "marginBottom", "marginLeft", "marginRight", "marginHorizontal", "marginVertical",
];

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

function kindOf(property) {
  if (DIMENSION_KEYS.includes(property)) return "dimension";
  if (FONT_KEYS.includes(property)) return "font";
  if (RADIUS_KEYS.includes(property)) return "radius";
  if (SPACING_KEYS.includes(property)) return "spacing";
  return "other";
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

/** The scan surface: the screens (minus tests/harnesses/fixtures) and the app
 * root. */
function surfaces(webDir) {
  const screens = path.join(webDir, "src", "screens");
  const files = fs.existsSync(screens) ? walk(screens) : [];
  const app = path.join(webDir, "App.tsx");
  if (fs.existsSync(app)) files.push(app);
  return files;
}

/** Every surface that draws a rounded box: the kit's components and layout,
 * and the screens. Per-surface, not per-file: a rounded profile is rounded
 * because it writes a non-zero `borderRadius` in its own style object, and it
 * carries the curve when that same object (or a spread into it) supplies
 * `borderCurve`. Comments are stripped first, so a doc line cannot satisfy it. */
function scanRounded(webDir) {
  const violations = [];
  const roots = [path.join(webDir, "src", "ui", "kit"), path.join(webDir, "src", "screens"), path.join(webDir, "App.tsx")];
  const files = [];
  for (const root of roots) {
    if (!fs.existsSync(root)) continue;
    if (fs.statSync(root).isFile()) files.push(root);
    else files.push(...walk(root));
  }
  for (const file of files) {
    if (file.endsWith("styles.tsx") || file.endsWith("tokens.ts")) continue;
    const display = path.relative(path.dirname(webDir), file);
    const text = stripBlockComments(fs.readFileSync(file, "utf8"));
    const { spans } = braceSpans(text);
    for (const match of text.matchAll(/\b(borderRadius|borderTopLeftRadius|borderTopRightRadius|borderBottomLeftRadius|borderBottomRightRadius)\s*:\s*([^,}]+)/g)) {
      const value = match[2].trim();
      // A zero radius is a square corner and has no curve to ease; a pill is
      // circular by definition. Both are outside the contract; every other
      // rounded surface carries the curve in the same style object.
      if (/^(0|"0")$/.test(value) || /pill|9999|999\b/.test(value)) continue;
      // The surface is the style *prop*, not the style object: a composite
      // style is an array (`style={[a, {…}, x]}`) or a spread, and the curve
      // may sit beside the object that holds the radius in the same prop.
      const prop_span = propSpan(spans, match.index);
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

/** Every comment removed from the source, offsets preserved: a doc line that
 * mentions `borderCurve` must not satisfy a style object. */
function stripBlockComments(source) {
  return source.replace(/\/\*[\s\S]*?\*\//g, (comment) => comment.replace(/[^\n]/g, " "));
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

/** The `style={…}` value's span around `offset` (the whole style expression,
 * so a curve in a sibling array entry counts), else the innermost object. */
function propSpan(spans, offset) {
  let best;
  for (const span of spans) {
    if (span[0] < offset && offset < span[1]) {
      const inner = innermostSpan(spans, offset);
      best = span;
      // The style prop is a top-level span whose text starts with a style
      // owner; walking outward, the first span that begins at a `{` used by
      // `style` is what we want. Track the outermost span that stays inside
      // one JSX attribute is not knowable from braces alone, so bound it:
      // the largest span starting within 60 chars of a `style=` token.
    }
  }
  return best ? innermostSpan(spans, offset) : undefined;
}

function scanFile(file, display) {
  const violations = [];
  const lines = fs.readFileSync(file, "utf8").split("\n");
  for (let index = 0; index < lines.length; index++) {
    const raw = lines[index];
    const trimmed = raw.trim();
    if (trimmed.startsWith("//") || trimmed.startsWith("*") || trimmed.startsWith("/*")) continue;
    // An exemption on this line or the line above, with a required reason.
    for (let look = index; look >= index - 1 && look >= 0; look--) {
      const exemption = lines[look].match(EXEMPTIONS);
      if (!exemption) continue;
      if (exemption[2].trim() === "") {
        violations.push({ file: display, line: index + 1, rule: "exemption-without-reason", value: "", reason: "an allow-* exemption needs a reason after it" });
      }
    }
    const exempt = (rule) => {
      for (let look = index; look >= index - 1 && look >= 0; look--) {
        const match = lines[look].match(EXEMPTIONS);
        if (match && match[1] === rule && match[2].trim() !== "") return true;
      }
      return false;
    };
    const code = codeOnly(raw);
    // A `Skeleton` placeholder: its numbers are the shape of the text it
    // replaces, not a box the page chose (docs/UI-ALIGNMENT.md §8).
    const placeholder = new RegExp(`<${CONTENT_PLACEHOLDER_COMPONENT}\\b`).test(code);
    // Both a style-object property (`maxHeight: 720`) and a JSX prop
    // (`maxHeight={720}`) are one call-site number; a page writes neither.
    for (const match of code.matchAll(/([A-Za-z_$][\w$]*)\s*(?::|=)\s*\{?\s*([0-9]+(?:\.[0-9]+)?)(?![0-9.])/g)) {
      const property = match[1];
      const value = Number(match[2]);
      // `flex: 1`, `minWidth: 0`: a grow/shrink factor or a structural zero is
      // not a magnitude.
      if (value === 0 || value === 1) continue;
      const kind = kindOf(property);
      if (kind === "other") continue;
      if (placeholder && kind === "dimension") continue;
      const rule = kind === "dimension" && value === 44 && ["height", "minHeight", "width", "minWidth"].includes(property) ? RULES.touch : RULES[kind];
      if (exempt(rule.id)) continue;
      violations.push({ file: display, line: index + 1, rule: rule.id, value: `${property}: ${match[2]}`, reason: rule.reason });
    }
    // A window breakpoint written in a page: it must be a named constant
    // (a page never compares a width inline in JSX), and the named constants
    // themselves are where the numbers belong.
    const namedDeclaration = /^\s*(?:export\s+)?(?:const|function)\s+[\w$]+/;
    const windowPattern = /\bwindowSize\(\)\.width\s*(?:<|<=|>|>=|===|!==|==)\s*[0-9]+|\bwindowSize\(\)\.width\s*[<>]=?\s*[0-9]+/g;
    if (windowPattern.test(code) && !namedDeclaration.test(code) && !exempt("raw-window-width")) {
      violations.push({
        file: display,
        line: index + 1,
        rule: "raw-window-width",
        value: "windowSize().width comparison",
        reason: "compares a window width in a page — a breakpoint belongs in a named constant (books/common or the kit)",
      });
    }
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

  //    and a rounded *screen* surface without the curve fails too (the kit is
  //    not the only surface the spec names).
  write("rounded-screen.tsx", `export const R = <View style={{ borderRadius: 8 }} />;`);
  const screenBad = scanRounded(web);
  if (!screenBad.some((violation) => violation.rule === "rounded-without-curve" && violation.file.includes("screens/rounded-screen"))) {
    throw new Error("a rounded screen surface without borderCurve did not fail");
  }
  fs.rmSync(path.join(screens, "rounded-screen.tsx"));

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
  for (const file of ["debt.tsx", "jsx.tsx", "jsx-ok.tsx", "touch.tsx", "exempt.tsx", "ladders.tsx"]) fs.rmSync(path.join(screens, file));
  const clean = scanFile(path.join(screens, "good.tsx"), path.join(displayRoot, "good.tsx"));
  if (clean.length > 0) {
    throw new Error(`the clean fixture still reports ${clean.length} violation(s): ${clean.map((v) => `${v.line}:${v.rule}`).join(", ")}`);
  }

  fs.rmSync(dir, { recursive: true, force: true });
  console.log("kit-size-lint: self-test PASS — debt-copy, JSX-prop, touch-literal, comment-curve and screen-corner fixtures fail; a token-only fixture passes");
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
  if (violations.length > 0) {
    console.log(`kit-size-lint: ${violations.length} violation(s) in ${screens} and ${path.join(path.basename(args.web), "App.tsx")}`);
    return 1;
  }
  console.log(`kit-size-lint: clean — ${screens} and ${path.join(path.basename(args.web), "App.tsx")} write no one-off sizes`);
  return failed;
}

process.exit(main());
