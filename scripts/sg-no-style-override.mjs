#!/usr/bin/env node
// sg-no-style-override.mjs — the S3 no-style-override guard (B0.2).
//
// The Owner's 2026-12-19 as-is rule (openspec/changes/keel-sg-component-migration):
// a migrated kit module renders pinned Solid Glass components and MUST NOT pass
// Keel surface/ink/geometry/typography/motion helpers or raw paint keys to sg
// components. Layout-only wrappers may carry layout (width/flex/gap/margin/
// padding) and a11y/testID attributes, but no paint.
//
// Scope: every component module in web/src/ui/kit/components that imports the
// Solid Glass barrel (../../solid-glass). The 8 S1/S2-A modules already
// consuming sg predate S3 and carry recorded adapter exceptions (bottom of this
// file) — they are still scanned for the forbidden paint-helper table with only
// their recorded helper allowed; any module that migrates in B1–B4 gets the
// strict check (paint helpers + raw style/class/state-style overrides on sg
// JSX elements).
//
// Limits (static lexical scan, no TS parser): a style passed through a variable
// or a JSX spread is not resolved; the strict check covers literal style-like
// JSX props and direct helper calls. Dynamic/style-indirected overrides remain a
// review item (design §7.5).
//
// Usage (cwd-independent):
//   node scripts/sg-no-style-override.mjs --web <repo>/web
//   node scripts/sg-no-style-override.mjs --self-test [--web <repo>/web]
//
// Exit codes: 0 clean (or self-test pass), 1 violations, 2 usage/setup.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_WEB = path.resolve(HERE, "../web");
const SOLID_GLASS_SPECIFIER = "../../solid-glass";

/** Keel paint/geometry helpers that must never appear in a migrated module. */
const PAINT_HELPERS = [
  "glassCard",
  "glassPanel",
  "glassPopover",
  "glassControl",
  "glassField",
  "glassState",
  "glassStateFill",
  "glassPrimary",
  "glassGroove",
  "glassKnob",
  "glassTabsTray",
  "glassTabsActive",
  "popupSurface",
  "menuRow",
  "fieldShell",
  "hairline",
  "focusRing",
  "focusRingInset",
  "invalidRing",
  "glassBlur",
  "glassBlurFor",
  "disabledOpacity",
];

/** Keel token/style helpers that count as paint/geometry when they appear in
 * an sg component's style-like prop on a strictly checked (migrated) module. */
const SG_STYLE_HELPERS = [
  ...PAINT_HELPERS,
  "corners",
  "mergeStyle",
  "controlHeight",
  "controlFieldHeight",
  "controlRadius",
  "controlPadding",
  "touchStyle",
  "touchTargetStyle",
  "touchHeightProp",
];

/** Raw paint/geometry keys forbidden inside an sg component's style-like prop. */
const RAW_PAINT_KEYS = [
  "backgroundColor",
  "backgroundImage",
  "borderColor",
  "borderTopColor",
  "borderRightColor",
  "borderBottomColor",
  "borderLeftColor",
  "borderWidth",
  "borderTopWidth",
  "borderRightWidth",
  "borderBottomWidth",
  "borderLeftWidth",
  "boxShadow",
  "borderRadius",
  "borderTopLeftRadius",
  "borderTopRightRadius",
  "borderBottomLeftRadius",
  "borderBottomRightRadius",
  "borderCurve",
  "color",
  "fontSize",
  "fontWeight",
  "fontFamily",
  "lineHeight",
  "letterSpacing",
  "height",
  "minHeight",
  "maxHeight",
  "opacity",
  "outlineColor",
  "outlineWidth",
  "outlineOffset",
  "placeholderColor",
  "caretColor",
  "textDecorationLine",
];

const SG_STYLE_PROPS = [
  "style",
  "popupStyle",
  "backdropStyle",
  "trackStyle",
  "indicatorStyle",
  "inputStyle",
  "listStyle",
  "itemStyle",
  "contentStyle",
  "triggerStyle",
  "hoverStyle",
  "activeStyle",
  "focusStyle",
  "focusWithinStyle",
  "focusVisibleStyle",
  "disabledStyle",
  "pressedStyle",
];

const SG_CLASS_PROPS = ["class", "className", "classList"];

/** The 8 modules S1 (#533) and S2-A (#547) already moved onto sg before S3.
 * Their adapter exceptions are recorded in the S1 spec / S1 change; only the
 * paint helper(s) each actually needs are allowed here, and their wrapper
 * style split (layout wrapper's own paint) is documented rather than hidden.
 * Any module NOT listed here is held to the strict no-override rule. */
export const BASELINE_CONSUMED = new Map([
  ["accordion", { allowedHelpers: [], note: "S2-A direct re-export; no style" }],
  ["badge", { allowedHelpers: [], note: "S1 adapter: interactive outer View, truncate layout/visual split recorded in S1 spec; no paint helper from the forbidden table" }],
  ["button", { allowedHelpers: ["invalidRing"], note: "S1 adapter: keeps hoverStyle/activeStyle wrapper Views, invalidRing and 44px touch floor recorded in S1 spec" }],
  ["link", { allowedHelpers: [], note: "S2-A direct re-export; no style" }],
  ["pagination", { allowedHelpers: [], note: "S2-A direct re-export; no style" }],
  ["popover", { allowedHelpers: [], note: "S2-A direct re-export; no style" }],
  ["toast", { allowedHelpers: [], note: "S2-A adapter: Toast direct; ToastViewport forwards caller props/style only" }],
  ["toggle", { allowedHelpers: [], note: "S2-A adapter: uncontrolled + touch-floor wrapper + outline/tint variants recorded in slice-2 spec" }],
  // B4 consumes only toolbar's bounded overflow-menu dependency (sg DropdownMenu
  // + sg text roles for the section heading). The Toolbar family's own tray
  // paint is pre-existing and untouched by B4; the family migration follows the
  // sg pin (design §2/§3.1), so the one recorded helper stays until then.
  ["toolbar", { allowedHelpers: ["glassTabsTray"], note: "B4 overflow-menu consume only; the Toolbar family's own tray paint is pre-existing (family migration follows the sg pin)" }],
]);

function stripComments(source) {
  let out = "";
  let quote = null;
  let i = 0;
  while (i < source.length) {
    const ch = source[i];
    if (quote) {
      out += ch;
      if (ch === "\\") {
        out += source[i + 1] ?? "";
        i += 2;
        continue;
      }
      if (ch === quote) quote = null;
      i++;
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      quote = ch;
      out += ch;
      i++;
      continue;
    }
    if (ch === "/" && source[i + 1] === "*") {
      i += 2;
      while (i < source.length && !(source[i] === "*" && source[i + 1] === "/")) {
        out += source[i] === "\n" ? "\n" : " ";
        i++;
      }
      if (i < source.length) i += 2;
      continue;
    }
    if (ch === "/" && source[i + 1] === "/") {
      while (i < source.length && source[i] !== "\n") i++;
      continue;
    }
    out += ch;
    i++;
  }
  return out;
}

const lineOf = (source, index) => source.slice(0, index).split("\n").length;

/** The local names bound from the Solid Glass barrel (import + re-export). */
export function solidGlassBindings(source) {
  const code = stripComments(source);
  const names = new Set();
  const spec = SOLID_GLASS_SPECIFIER.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const importRe = new RegExp(`import\\s*(?:type\\s*)?\\{([^}]*)\\}\\s*from\\s*["']${spec}["']`, "gs");
  let match;
  while ((match = importRe.exec(code))) {
    for (const raw of match[1].split(",")) {
      const part = raw.trim();
      if (!part || part.startsWith("type ")) continue;
      const asMatch = /^([A-Za-z_$][\w$]*)\s+as\s+([A-Za-z_$][\w$]*)$/.exec(part);
      names.add(asMatch ? asMatch[2] : part);
    }
  }
  const exportRe = new RegExp(`export\\s*\\{([^}]*)\\}\\s*from\\s*["']${spec}["']`, "gs");
  while ((match = exportRe.exec(code))) {
    for (const raw of match[1].split(",")) {
      const part = raw.trim();
      if (!part || part.startsWith("type ")) continue;
      const asMatch = /^([A-Za-z_$][\w$]*)\s+as\s+([A-Za-z_$][\w$]*)$/.exec(part);
      names.add(asMatch ? asMatch[2] : part);
    }
  }
  // Namespace imports/re-exports are consumers too: record `*SG` so
  // lintModule scans `<SG.Component ...>` and analyze discovers the module.
  const namespaceRe = new RegExp(`import\\s*(?:type\\s*)?\\*\\s*as\\s+([A-Za-z_$][\\w$]*)\\s*from\\s*["']${spec}["']`, "gs");
  while ((match = namespaceRe.exec(code))) names.add(`*${match[1]}`);
  const reexportNamespaceRe = new RegExp(`export\\s*\\*\\s*as\\s+([A-Za-z_$][\\w$]*)\\s*from\\s*["']${spec}["']`, "gs");
  while ((match = reexportNamespaceRe.exec(code))) names.add(`*${match[1]}`);
  return names;
}

/** Parse the opening tag at `start` (`<Name`), respecting quotes and `{}`. */
function tagBody(source, start) {
  let i = start + 1;
  let depth = 0;
  let quote = null;
  for (; i < source.length; i++) {
    const ch = source[i];
    if (quote) {
      if (ch === "\\") {
        i++;
        continue;
      }
      if (ch === quote) quote = null;
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      quote = ch;
      continue;
    }
    if (ch === "{") depth++;
    else if (ch === "}") depth--;
    else if (ch === ">" && depth === 0) return source.slice(start, i + 1);
  }
  return null;
}

/** Attribute expressions of an opening-tag body: [{ name, value, offset }]. */
function attributesOf(body) {
  const attrs = [];
  const start = body.indexOf(" ");
  if (start < 0) return attrs;
  let i = start + 1;
  while (i < body.length) {
    while (i < body.length && /\s/.test(body[i])) i++;
    if (i >= body.length) break;
    if (body[i] === ">") break;
    if (body[i] === "/" && body[i + 1] === ">") break;
    if (body[i] === "{") {
      // Spread attribute: skip balanced braces.
      let depth = 0;
      for (; i < body.length; i++) {
        if (body[i] === "{") depth++;
        else if (body[i] === "}") {
          depth--;
          if (depth === 0) break;
        }
      }
      i++;
      continue;
    }
    let j = i;
    while (j < body.length && !/[\s=/>]/.test(body[j])) j++;
    const name = body.slice(i, j);
    if (!name) {
      i++;
      continue;
    }
    i = j;
    while (i < body.length && /\s/.test(body[i])) i++;
    let value = "";
    let valueOffset = i;
    if (body[i] === "=") {
      i++;
      while (i < body.length && /\s/.test(body[i])) i++;
      valueOffset = i;
      if (body[i] === '"' || body[i] === "'") {
        const quote = body[i];
        j = i + 1;
        while (j < body.length && body[j] !== quote) {
          if (body[j] === "\\") j++;
          j++;
        }
        value = body.slice(i + 1, j);
        i = j + 1;
      } else if (body[i] === "{") {
        let depth = 0;
        j = i;
        for (; j < body.length; j++) {
          if (body[j] === '"' || body[j] === "'" || body[j] === "`") {
            const quote = body[j];
            j++;
            while (j < body.length && body[j] !== quote) {
              if (body[j] === "\\") j++;
              j++;
            }
          } else if (body[j] === "{") depth++;
          else if (body[j] === "}") {
            depth--;
            if (depth === 0) break;
          }
        }
        value = body.slice(i + 1, j);
        i = j + 1;
      } else {
        j = i;
        while (j < body.length && !/\s/.test(body[j])) j++;
        value = body.slice(i, j);
        i = j;
      }
    }
    attrs.push({ name, value, offset: valueOffset });
  }
  return attrs;
}

const escapeRe = (value) => value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** Scan one module's source. `baseline` is the BASELINE_CONSUMED entry or null. */
export function lintModule(source, baseline) {
  const code = stripComments(source);
  const violations = [];
  const bindings = solidGlassBindings(source);
  if (bindings.size === 0) return { violations, consumed: false, bindings: [] };

  const allowed = new Set(baseline?.allowedHelpers ?? []);
  for (const helper of PAINT_HELPERS) {
    if (allowed.has(helper)) continue;
    // Only a real call site counts: a bare identifier in prose or a type is
    // not paint. Comments are already blanked; `helper(` is the call shape
    // (and a JSX prop `{glass...}` reference to a call's result is caught by
    // the call expression itself).
    const callRe = new RegExp(`\\b${escapeRe(helper)}\\s*\\(`, "g");
    const match = callRe.exec(code);
    if (!match) continue;
    violations.push({
      line: lineOf(code, match.index),
      rule: "keel-paint-helper",
      message: `calls Keel paint helper "${helper}()" in a Solid Glass-consuming module; migrated components render sg as-is (layout-only wrappers add no paint)`,
    });
  }

  // Strict JSX check for modules migrated by S3 (the baseline 8 have their
  // recorded adapter exceptions and are not re-litigated here).
  if (!baseline) {
    const checkTag = (tagName, tagStart) => {
      const body = tagBody(code, tagStart);
      if (!body) return;
      for (const attr of attributesOf(body)) {
        const line = lineOf(code, tagStart + Math.max(0, body.indexOf(attr.name)));
        if (SG_STYLE_PROPS.includes(attr.name)) {
          const discovered = [];
          const helperHit = SG_STYLE_HELPERS.find((helper) => new RegExp(`\\b${escapeRe(helper)}\\b`).test(attr.value));
          if (helperHit) discovered.push(`Keel style helper "${helperHit}"`);
          const tokenMatch = /\b(color|radius|typeScale|weight|lineHeight|tracking|font|motion|space|alpha)\b/.exec(attr.value);
          if (tokenMatch) discovered.push(`Keel token table "${tokenMatch[1]}"`);
          const rawKey = RAW_PAINT_KEYS.find((key) => new RegExp(`\\b${escapeRe(key)}\\s*:`).test(attr.value));
          if (rawKey) discovered.push(`raw paint key "${rawKey}"`);
          if (attr.value.trim() && (rawKey || helperHit || tokenMatch)) {
            violations.push({
              line,
              rule: "sg-style-override",
              message: `passes ${discovered.join(", ")} to <${tagName} ${attr.name}>; sg components take layout-only wrapper style, never Keel paint/geometry`,
            });
          }
        }
        if (SG_CLASS_PROPS.includes(attr.name) && attr.value.trim()) {
          violations.push({
            line,
            rule: "sg-class-override",
            message: `passes "${attr.name}" to <${tagName}>; style classes on an sg component bypass its design-system tokens`,
          });
        }
      }
    };
    for (const name of bindings) {
      if (name.startsWith("*")) continue;
      const tagRe = new RegExp(`<${escapeRe(name)}(?=[\\s/>])`, "g");
      let match;
      while ((match = tagRe.exec(code))) checkTag(name, match.index);
    }
    for (const binding of bindings) {
      if (!binding.startsWith("*")) continue;
      const namespace = binding.slice(1);
      const tagRe = new RegExp(`<${escapeRe(namespace)}\\.([A-Za-z_$][\\w$]*)(?=[\\s/>])`, "g");
      let match;
      while ((match = tagRe.exec(code))) checkTag(`${namespace}.${match[1]}`, match.index);
    }
  }

  return { violations, consumed: true, bindings: [...bindings] };
}

/** Component-module files under the kit (recursive, like kit-disposition):
 * tests, harnesses, fixtures, index and the test-support dirs are not
 * components. A nested component directory still gets scanned. */
const SKIP_DIRS = new Set(["node_modules", ".git", "__tests__", "test", "tests"]);
function componentModuleFiles(dir) {
  const files = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (!SKIP_DIRS.has(entry.name)) files.push(...componentModuleFiles(path.join(dir, entry.name)));
      continue;
    }
    const name = entry.name;
    if (!name.endsWith(".tsx")) continue;
    if (name === "styles.tsx" || name === "index.tsx") continue;
    if (/\.(test|spec|harness|fixture)\.tsx$/.test(name) || name.startsWith("harness-")) continue;
    files.push(path.join(dir, name));
  }
  return files;
}

export function analyze(webDir, baseline = BASELINE_CONSUMED, { requireBaseline = true } = {}) {
  const componentsDir = path.join(webDir, "src", "ui", "kit", "components");
  const violations = [];
  const scanned = [];
  if (!fs.existsSync(componentsDir)) throw new Error(`missing kit components directory: ${componentsDir}`);
  for (const full of componentModuleFiles(componentsDir).sort()) {
    const slug = path.basename(full).replace(/\.tsx$/, "");
    const display = `web/${path.relative(webDir, full).split(path.sep).join("/")}`;
    const source = fs.readFileSync(full, "utf8");
    const result = lintModule(source, baseline.get(slug) ?? null);
    if (!result.consumed) continue;
    scanned.push(slug);
    for (const violation of result.violations) {
      violations.push({
        file: display,
        line: violation.line,
        rule: violation.rule,
        message: violation.message,
      });
    }
  }
  // A baseline consumer disappearing (barrel/path change, deleted module, or a
  // namespace import the detector missed) would silently make the guard
  // vacuous; fail loudly instead.
  if (requireBaseline) {
    for (const slug of baseline.keys()) {
      if (!scanned.includes(slug)) {
        violations.push({
          file: "scripts/sg-no-style-override.mjs",
          line: 1,
          rule: "baseline-missing",
          message: `baseline Solid Glass consumer "${slug}" was not discovered; the barrel specifier/guard is stale`,
        });
      }
    }
  }
  return { scanned, violations };
}

function runSelfTest() {
  const problems = [];
  const withFixture = (label, files, expected, check, options = {}) => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "sg-no-style-override-"));
    const components = path.join(dir, "src", "ui", "kit", "components");
    fs.mkdirSync(components, { recursive: true });
    for (const [name, text] of Object.entries(files)) fs.writeFileSync(path.join(components, name), `${text}\n`);
    let result;
    try {
      result = analyze(dir, options.baseline ?? BASELINE_CONSUMED, { requireBaseline: options.requireBaseline ?? false });
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
    const byRule = {};
    for (const violation of result.violations) byRule[violation.rule] = (byRule[violation.rule] ?? 0) + 1;
    for (const [rule, count] of Object.entries(expected)) {
      if (rule === "__total") continue;
      if ((byRule[rule] ?? 0) !== count) problems.push(`${label}: expected ${count} ${rule} violation(s), got ${JSON.stringify(result.violations)}`);
    }
    const total = expected.__total ?? Object.entries(expected).reduce((sum, [rule, count]) => (rule === "__total" ? sum : sum + count), 0);
    if (result.violations.length !== total) problems.push(`${label}: expected ${total} violation(s), got ${JSON.stringify(result.violations)}`);
    if (check) check(result);
  };

  // 1. Clean migrated adapter (layout-only wrapper style, forwarded props) and
  //    a direct re-export pass; a non-consumed legacy module is out of scope.
  withFixture(
    "clean fixture",
    {
      "clean-adapter.tsx": `import { Card as GlassCard, CardContent as GlassCardContent } from "../../solid-glass";
export function Card(props: { children?: JSX.Element; testID?: string }) {
  return <GlassCard testID={props.testID} style={{ width: "100%" }}><GlassCardContent>{props.children}</GlassCardContent></GlassCard>;
}`,
      "clean-reexport.tsx": 'export { Button } from "../../solid-glass";',
      "namespace-adapter.tsx": 'import * as SG from "../../solid-glass";\nexport function NamespaceCard() { return <SG.Card style={{ width: "100%" }} />; }',
      "not-migrated.tsx": 'import { View } from "nsh";\nimport { glassCard } from "./styles";\nexport function Legacy() { return <View style={glassCard()} />; }',
    },
    { __total: 0 },
    (result) => {
      if (result.scanned.sort().join(",") !== "clean-adapter,clean-reexport,namespace-adapter") problems.push(`clean fixture scanned ${result.scanned.join(",")}`);
    },
  );

  // 2. A Solid Glass-consuming module calling a Keel paint helper is rejected.
  withFixture(
    "paint helper",
    {
      "bad-helper.tsx": 'import { Accordion } from "../../solid-glass";\nimport { glassCard } from "./styles";\nexport function Painted(props: { children?: JSX.Element }) { return <Accordion style={glassCard()} items={[]} open={[]} onOpenChange={() => {}} />; }',
    },
    { "keel-paint-helper": 1, "sg-style-override": 1 },
  );

  // 3. A migrated module passing Keel token paint into an sg style prop is rejected.
  withFixture(
    "style override",
    {
      "bad-style.tsx": 'import { Badge as GlassBadge } from "../../solid-glass";\nimport { color } from "../tokens";\nexport function Badge() { return <GlassBadge tone="default" label="x" style={{ backgroundColor: color.primary }} />; }',
    },
    { "sg-style-override": 1 },
  );

  // 4. A style class on an sg component is rejected.
  withFixture(
    "class override",
    {
      "bad-class.tsx": 'import { Button as GlassButton } from "../../solid-glass";\nexport function B() { return <GlassButton class="bg-red-500" label="x" />; }',
    },
    { "sg-class-override": 1 },
  );

  // 5. Geometry keys (height/minHeight/maxHeight) are not layout-only: the
  //    44px contract must not be bypassed through a raw style prop.
  withFixture(
    "height override",
    {
      "bad-height.tsx": 'import { Input as GlassInput } from "../../solid-glass";\nexport function I() { return <GlassInput style={{ height: 44, minHeight: 44 }} />; }',
    },
    { "sg-style-override": 1 },
  );

  // 6. Namespace imports are consumers and their JSX members are checked.
  withFixture(
    "namespace override",
    {
      "bad-namespace.tsx": 'import * as SG from "../../solid-glass";\nexport function I() { return <SG.Input style={{ height: 44 }} />; }',
    },
    { "sg-style-override": 1 },
  );

  // 7. Baseline discovery is not vacuous: a registered baseline consumer that
  //    disappears is a failure, so a barrel/path change cannot silently stop
  //    the scan.
  withFixture(
    "baseline discovery",
    {
      "clean-adapter.tsx": 'import { Card as GlassCard } from "../../solid-glass";\nexport function C() { return <GlassCard style={{ width: "100%" }} />; }',
    },
    { "baseline-missing": 1 },
    (result) => {
      if (!result.violations.some((violation) => violation.rule === "baseline-missing" && violation.message.includes("button"))) {
        problems.push("baseline discovery: missing-baseline message does not name button");
      }
    },
    { baseline: new Map([["button", { allowedHelpers: [] }]]), requireBaseline: true },
  );

  // 8. Baseline registry: the recorded invalidRing helper is allowed for
  //    button, while glassCard stays forbidden even in a baseline module.
  withFixture(
    "baseline button",
    {
      "button.tsx": 'import { Button as GlassButton } from "../../solid-glass";\nimport { invalidRing } from "./styles";\nexport function B() { return <GlassButton label="x" style={invalidRing()} />; }',
    },
    { __total: 0 },
  );
  withFixture(
    "baseline module with forbidden paint",
    {
      "accordion.tsx": 'import { Accordion as GlassAccordion } from "../../solid-glass";\nimport { glassCard } from "./styles";\nexport function A() { return <GlassAccordion style={glassCard()} items={[]} open={[]} onOpenChange={() => {}} />; }',
    },
    { "keel-paint-helper": 1 },
  );

  if (problems.length > 0) {
    console.error("sg-no-style-override: self-test FAIL");
    for (const problem of problems) console.error(`  ${problem}`);
    return 1;
  }
  console.log("sg-no-style-override: self-test PASS — clean adapter/re-export/namespace accepted; paint helper, Keel token style, height/geometry and style-class overrides rejected; baseline allowance and baseline-discovery completeness behave");
  return 0;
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
    console.error(`sg-no-style-override: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log("usage: node scripts/sg-no-style-override.mjs [--web <dir>] [--self-test]");
    return 0;
  }
  let failed = 0;
  if (args.selfTest) failed = runSelfTest() || failed;
  if (args.selfTest && !args.webExplicit) return failed;
  let result;
  try {
    result = analyze(args.web);
  } catch (error) {
    console.error(`sg-no-style-override: ${error.message}`);
    return 2;
  }
  for (const violation of result.violations) {
    console.log(`${violation.file}:${violation.line} [${violation.rule}] ${violation.message}`);
  }
  if (result.violations.length > 0) {
    console.log(`sg-no-style-override: ${result.violations.length} violation(s) in ${result.scanned.length} Solid Glass-consuming module(s)`);
    return 1;
  }
  console.log(`sg-no-style-override: clean — ${result.scanned.length} Solid Glass-consuming module(s) (${result.scanned.join(", ")}); no Keel paint override on sg components`);
  return failed;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) process.exit(main());
