#!/usr/bin/env node
// ui-alignment.mjs — the field-control geometry gate (change keel-ui-alignment).
//
// The one height ladder is `controlHeight(size)` (field 34 / sm 24 / default 28
// / lg 32); the 44px touch floor enters through `fieldHeight()`,
// `fieldHeightProp()` or `touchStyle()`. A composite field draws one shell.
// This gate scans the product screens and the app root, not test fixtures:
//
//   1. no-raw-field-height  — <Input|Select|Combobox|InputGroup|Segmented>
//      carries a numeric height/minHeight (direct prop or style object).
//   2. segmented-size — every <Segmented> passes an explicit `size`.
//   3. combobox-size  — every <Combobox> passes an explicit `size`.
//   4. field-control-size — inside <Field>, Input/Select/Combobox/InputGroup
//      must not pass sm/default/lg; a form field is `field`.
//   5. field-manual-offset — inside <Field>, numeric marginTop/paddingTop/top
//      used to fake vertical alignment.
//   6. no-nested-field-chrome — inside <InputGroup> or <Combobox>, a nested
//      Input/Select/Combobox/InputGroup would draw a second full shell; a
//      Select is allowed only with `variant="ghost"`.
//   7. input-group-composition — an <InputGroup>'s direct component children
//      are InputGroupAddon / InputGroupInput / InputGroupTextarea /
//      InputGroupButton / InputGroupText.
//
// The kit's own components are scanned for rules 1 and 6 (the token source
// `styles.tsx` and the kit's test/harness fixtures are not), so re-hard-coding
// a field height inside the kit is caught too.
//
// Exemption: `ui-alignment: allow-<rule> <reason>` on the violating line or the
// line above. The reason is required; an empty reason is its own violation.
//
// Usage (cwd-independent):
//   node <repo>/scripts/ui-alignment.mjs --self-test
//   node <repo>/scripts/ui-alignment.mjs --web <repo>/web
//   node <repo>/scripts/ui-alignment.mjs --self-test --web <repo>/web
//
// Exit codes: 0 clean, 1 violations (or a failed --self-test), 2 usage/setup
// error. Violations are `path:line <rule> <reason>` on stdout.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_WEB = path.resolve(HERE, "../web");

const FIELD_CONTROLS = new Set(["Input", "Select", "Combobox", "InputGroup", "Segmented"]);
const GROUP_PARTS = new Set([
  "InputGroupAddon",
  "InputGroupInput",
  "InputGroupTextarea",
  "InputGroupButton",
  "InputGroupText",
]);
const EXEMPT_HEIGHT = /\b(?:fieldHeight|fieldHeightProp|touchStyle|controlHeight|controlFieldHeight)\s*\(/;
const ALLOW = /ui-alignment:\s*allow-([a-z0-9-]+)\b(.*)$/;
const SKIP_DIRS = new Set([".nsh", "node_modules", "dist", ".git"]);

const RULES = [
  {
    id: "no-raw-field-height",
    reason:
      "writes a numeric field height — derive it from controlHeight(size); the 44px touch floor goes through fieldHeight()/fieldHeightProp()/touchStyle()",
  },
  {
    id: "segmented-size",
    reason: "Segmented has no explicit size — pass size=\"sm\" for dense chrome or size=\"field\" for a form/toolbar control",
  },
  {
    id: "combobox-size",
    reason: "Combobox has no explicit size — pass size=\"sm\" for dense chrome or size=\"field\" for a form/toolbar control",
  },
  {
    id: "field-control-size",
    reason: "a form field uses a dense size — inside <Field> every Input/Select/Combobox/InputGroup must be size=\"field\"",
  },
  {
    id: "field-manual-offset",
    reason: "inside <Field> a numeric marginTop/paddingTop/top fakes the baseline — use the control's height, alignItems: \"center\" and a token gap",
  },
  {
    id: "no-nested-field-chrome",
    reason: "draws a second field shell inside InputGroup/Combobox — use the group parts, or Select variant=\"ghost\"",
  },
  {
    id: "input-group-composition",
    reason: "an InputGroup's direct child is not a group part — use InputGroupAddon/InputGroupInput/InputGroupTextarea/InputGroupButton",
  },
];

// ---------------------------------------------------------------------------
// A small JSX tokenizer. It records every capitalised tag, its parent and its
// own attribute text (nested JSX inside a prop is blanked so `size=` on a
// prefix Select cannot satisfy a Combobox's own size rule).

function parseJsx(code) {
  const elements = [];
  const lineStarts = [0];
  for (let k = 0; k < code.length; k++) if (code[k] === "\n") lineStarts.push(k + 1);
  const lineOf = (index) => {
    let low = 0;
    let high = lineStarts.length - 1;
    while (low < high) {
      const mid = (low + high + 1) >> 1;
      if (lineStarts[mid] <= index) low = mid;
      else high = mid - 1;
    }
    return low + 1;
  };

  let i = 0;
  let line = 1;

  const skipString = (quote) => {
    i++;
    while (i < code.length) {
      const c = code[i];
      if (c === "\\") {
        i += 2;
        continue;
      }
      if (c === quote) {
        i++;
        return;
      }
      if (c === "\n") line++;
      i++;
    }
  };
  const skipTemplate = () => {
    i++;
    while (i < code.length) {
      const c = code[i];
      if (c === "\\") {
        i += 2;
        continue;
      }
      if (c === "`") {
        i++;
        return;
      }
      if (c === "\n") line++;
      i++;
    }
  };
  const skipLineComment = () => {
    while (i < code.length && code[i] !== "\n") i++;
  };
  const skipBlockComment = () => {
    i += 2;
    while (i < code.length && !(code[i] === "*" && code[i + 1] === "/")) {
      if (code[i] === "\n") line++;
      i++;
    }
    i += 2;
  };
  const previousSignificant = (index) => {
    let p = index - 1;
    while (p >= 0 && /\s/.test(code[p])) p--;
    return p;
  };
  const isJsxPosition = (index) => {
    const p = previousSignificant(index);
    if (p < 0) return true;
    const c = code[p];
    if ("=({[,:?&|!;>".includes(c)) return true;
    if (/[A-Za-z0-9_$]/.test(c)) {
      let s = p;
      while (s >= 0 && /[A-Za-z0-9_$]/.test(code[s])) s--;
      const word = code.slice(s + 1, p + 1);
      return /^(return|yield|else|await|case|default|do|throw|new)$/.test(word);
    }
    return false;
  };
  const readName = () => {
    let name = "";
    while (/[A-Za-z0-9_.]/.test(code[i] || "")) {
      name += code[i];
      i++;
    }
    return name;
  };
  const skipAngles = () => {
    let depth = 0;
    while (i < code.length) {
      const c = code[i];
      if (c === "<") depth++;
      else if (c === ">") {
        depth--;
        if (depth === 0) {
          i++;
          return;
        }
      } else if (c === "\n") line++;
      i++;
    }
  };

  const parseElement = (parent) => {
    const startLine = line;
    const start = i;
    i++; // <
    const name = readName();
    // <Segmented<CredentialMode>: skip the tag's generic arguments.
    if (code[i] === "<") skipAngles();

    const attrStart = i;
    const element = {
      name,
      line: startLine,
      start,
      attrStart,
      attrs: "",
      parent,
      children: [],
    };
    if (parent) parent.children.push(element);
    elements.push(element);

    const nested = [];
    let brace = 0;
    while (i < code.length) {
      const c = code[i];
      if (c === '"' || c === "'") {
        skipString(c);
        continue;
      }
      if (c === "`") {
        skipTemplate();
        continue;
      }
      if (c === "/" && code[i + 1] === "/") {
        skipLineComment();
        continue;
      }
      if (c === "/" && code[i + 1] === "*") {
        skipBlockComment();
        continue;
      }
      if (brace > 0 && c === "<" && /[A-Z]/.test(code[i + 1] || "")) {
        const begin = i;
        parseElement(element);
        nested.push([begin, i]);
        continue;
      }
      if (c === "{") {
        brace++;
        i++;
        continue;
      }
      if (c === "}") {
        brace--;
        i++;
        continue;
      }
      if (c === ">" && brace === 0) break;
      if (c === "\n") line++;
      i++;
    }

    const rawAttrs = code.slice(attrStart, i);
    const masked = rawAttrs.split("");
    for (const [begin, end] of nested) {
      for (let k = Math.max(begin, attrStart); k < Math.min(end, attrStart + rawAttrs.length); k++) {
        if (masked[k - attrStart] !== "\n") masked[k - attrStart] = " ";
      }
    }
    element.attrs = masked.join("");

    const selfClosing = code[i - 1] === "/";
    i++; // >
    if (!selfClosing) parseChildren(element, name);
  };

  const parseChildren = (parent, stopName) => {
    while (i < code.length) {
      const c = code[i];
      if (c === '"' || c === "'") {
        skipString(c);
        continue;
      }
      if (c === "`") {
        skipTemplate();
        continue;
      }
      if (c === "/" && code[i + 1] === "/") {
        skipLineComment();
        continue;
      }
      if (c === "/" && code[i + 1] === "*") {
        skipBlockComment();
        continue;
      }
      if (c === "<") {
        if (code[i + 1] === "/") {
          let j = i + 2;
          let name = "";
          while (/[A-Za-z0-9_.]/.test(code[j] || "")) {
            name += code[j];
            j++;
          }
          while (j < code.length && code[j] !== ">") {
            if (code[j] === "\n") line++;
            j++;
          }
          i = j + 1;
          if (parent && name === parent.name) return;
          continue;
        }
        if (code[i + 1] === ">") {
          i += 2;
          continue;
        }
        if (/[A-Z]/.test(code[i + 1] || "") && isJsxPosition(i)) {
          parseElement(parent);
          continue;
        }
      }
      if (c === "\n") line++;
      i++;
    }
  };

  parseChildren(null, null);
  return { elements, lineOf };
}

// ---------------------------------------------------------------------------
// Attribute helpers. `attrs` is the tag's own (nested JSX blanked) attribute
// text; an attribute stated on a prop's nested element is checked on that
// element instead.

function attribute(element, name) {
  const pattern = new RegExp(`(?:^|\\s)${name}\\s*=\\s*(\\{[^{}]*(?:\\{[^{}]*\\}[^{}]*)*\\}|"[^"]*"|'[^']*')`);
  const match = pattern.exec(element.attrs);
  if (!match) return null;
  let value = match[1].trim();
  if (value.startsWith("{")) value = value.slice(1, -1).trim();
  if (
    (value.startsWith('"') && value.endsWith('"')) ||
    (value.startsWith("'") && value.endsWith("'"))
  ) {
    value = value.slice(1, -1);
  }
  return value;
}

function hasAncestor(element, names) {
  let node = element.parent;
  while (node) {
    if (names.has(node.name)) return true;
    node = node.parent;
  }
  return false;
}

function numericAttribute(element, names) {
  const findings = [];
  for (const match of element.attrs.matchAll(
    new RegExp(`(?:^|\\s)(${names.join("|")})\\s*=\\s*(\\{[^{}]*(?:\\{[^{}]*\\}[^{}]*)*\\}|"[^"]*"|'[^']*')`, "g"),
  )) {
    const value = match[2];
    if (!/\b\d+(?:\.\d+)?\b/.test(value)) continue;
    if (EXEMPT_HEIGHT.test(value)) continue;
    findings.push(match.index);
  }
  return findings;
}

function numericStyle(element, names, allowPositionedTop = false) {
  const findings = [];
  const positioned = allowPositionedTop && /\bposition\s*[:=]\s*["']?(?:absolute|fixed|sticky)\b/.test(element.attrs);
  for (const match of element.attrs.matchAll(new RegExp(`\\b(${names.join("|")})\\s*:\\s*([^,}\\n]+)`, "g"))) {
    // `position: "absolute"; top: 0` is placement, not a vertical-alignment
    // patch. Only `top` gets this exception; marginTop/paddingTop stay gated.
    if (match[1] === "top" && positioned) continue;
    const value = match[2];
    if (!/\b\d+(?:\.\d+)?\b/.test(value)) continue;
    if (EXEMPT_HEIGHT.test(value)) continue;
    findings.push(match.index);
  }
  return findings;
}

function onlyRules(only) {
  return only ? new Set(only) : null;
}

// ---------------------------------------------------------------------------

function scanSource(file, display, only = null) {
  const source = fs.readFileSync(file, "utf8");
  const { elements, lineOf } = parseJsx(source);
  const lines = source.split("\n");

  // The exemption comments are read from the raw source: the tokenizer skips
  // them, but a caller still writes the reason on the line or the line above.
  const allowances = new Map();
  for (let index = 0; index < lines.length; index++) {
    const match = ALLOW.exec(lines[index]);
    if (!match) continue;
    const reason = match[2]
      .replace(/^[\s:—-]+/, "")
      .replace(/\s*\*\/\}?\s*$/, "")
      .trim();
    const entries = allowances.get(index + 1) ?? [];
    entries.push({ rule: match[1], reason });
    allowances.set(index + 1, entries);
  }

  const violations = [];
  const seen = new Set();
  const add = (line, rule, reason) => {
    if (only && !only.has(rule)) return;
    const key = `${rule}:${line}`;
    if (seen.has(key)) return;
    seen.add(key);
    for (const candidate of [line, line - 1]) {
      const entries = allowances.get(candidate) ?? [];
      const allowance = entries.find((entry) => entry.rule === rule);
      if (!allowance) continue;
      if (allowance.reason) return;
      violations.push({
        file: display,
        line: candidate,
        rule: "exemption-without-reason",
        reason: `the ui-alignment exemption for ${rule} needs a reason after the rule name`,
      });
      return;
    }
    violations.push({ file: display, line, rule, reason });
  };

  for (const element of elements) {
    const line = element.line;

    if (FIELD_CONTROLS.has(element.name)) {
      for (const offset of numericAttribute(element, ["height", "minHeight"])) {
        add(lineOf(element.attrStart + offset), "no-raw-field-height", RULES[0].reason);
      }
      for (const offset of numericStyle(element, ["height", "minHeight"])) {
        add(lineOf(element.attrStart + offset), "no-raw-field-height", RULES[0].reason);
      }
    }

    if (element.name === "Segmented" && attribute(element, "size") === null) {
      add(line, "segmented-size", RULES[1].reason);
    }
    if (element.name === "Combobox" && attribute(element, "size") === null) {
      add(line, "combobox-size", RULES[2].reason);
    }

    if (["Input", "Select", "Combobox", "InputGroup"].includes(element.name) && hasAncestor(element, new Set(["Field"]))) {
      const size = attribute(element, "size");
      if (size === "sm" || size === "default" || size === "lg") {
        add(line, "field-control-size", RULES[3].reason);
      }
    }

    if (hasAncestor(element, new Set(["Field"]))) {
      for (const offset of numericAttribute(element, ["marginTop", "paddingTop", "top"])) {
        add(lineOf(element.attrStart + offset), "field-manual-offset", RULES[4].reason);
      }
      for (const offset of numericStyle(element, ["marginTop", "paddingTop", "top"], true)) {
        add(lineOf(element.attrStart + offset), "field-manual-offset", RULES[4].reason);
      }
    }

    if (
      ["Input", "Select", "Combobox", "InputGroup"].includes(element.name) &&
      hasAncestor(element, new Set(["InputGroup", "Combobox"]))
    ) {
      const ghost = element.name === "Select" && attribute(element, "variant") === "ghost";
      if (!ghost) add(line, "no-nested-field-chrome", RULES[5].reason);
    }

    if (element.name === "InputGroup") {
      for (const child of element.children) {
        if (!GROUP_PARTS.has(child.name)) {
          add(child.line, "input-group-composition", RULES[6].reason);
        }
      }
    }
  }

  return violations;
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
    } else if (
      /\.tsx$/.test(entry.name) &&
      !/\.(test|spec)\.tsx$/.test(entry.name) &&
      !/\.harness\.tsx$/.test(entry.name) &&
      !/\.fixture\.tsx$/.test(entry.name) &&
      entry.name !== "harness.tsx" &&
      !entry.name.startsWith("harness-")
    ) {
      files.push(full);
    }
  }
  return files;
}

function scanKit(webDir) {
  const root = path.join(webDir, "src", "ui", "kit", "components");
  if (!fs.existsSync(root)) return [];
  const displayRoot = path.join(path.basename(webDir), "src", "ui", "kit", "components");
  const violations = [];
  for (const file of walk(root)) {
    // `styles.tsx` is the one token source: controlHeight lives there.
    if (path.basename(file) === "styles.tsx") continue;
    violations.push(
      ...scanSource(file, path.join(displayRoot, path.relative(root, file)), new Set(["no-raw-field-height", "no-nested-field-chrome"])),
    );
  }
  return violations;
}

function scanWeb(webDir) {
  const screens = path.join(webDir, "src", "screens");
  if (!fs.existsSync(screens)) throw new Error(`no screens directory at ${screens} (pass --web <dir>)`);
  const displayRoot = path.join(path.basename(webDir), "src", "screens");
  const violations = [];
  for (const file of walk(screens)) {
    violations.push(...scanSource(file, path.join(displayRoot, path.relative(screens, file))));
  }
  const appEntry = path.join(webDir, "App.tsx");
  if (fs.existsSync(appEntry)) {
    violations.push(...scanSource(appEntry, path.join(path.basename(webDir), "App.tsx")));
  }
  violations.push(...scanKit(webDir));
  return violations;
}

// ---------------------------------------------------------------------------
// --self-test: one fixture per rule, positive and negative controls.

const BAD_FIXTURE = `import { Combobox, Field, Input, InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput, Segmented, Select, View } from "../ui/kit";

export function Bad() {
  return (
    <View>
      <Input height={44} />
      <Input style={{ minHeight: 32 }} />
      <Segmented items={[{ id: "a", label: "A" }]} value="a" onSelect={() => {}} />
      <Combobox items={[]} />
      <Field label="dense">
        <Select size="sm" />
      </Field>
      <Field label="offset">
        <View style={{ marginTop: 4 }} />
      </Field>
      <Field label="offset">
        <View style={{ top: 4 }} />
      </Field>
      <Combobox size="field" prefix={<Select size="field" />} />
      <InputGroup size="field">
        <Select size="field" />
      </InputGroup>
    </View>
  );
}
`;

const GOOD_FIXTURE = `import { Combobox, Field, Input, InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput, InputGroupText, Segmented, Select, View } from "../ui/kit";
import { fieldHeight, fieldHeightProp, touchStyle } from "./books/common";

export function Good() {
  return (
    <View>
      <Input height={fieldHeightProp()} size="field" />
      <Input style={{ height: touchStyle() }} size="field" />
      <Input height={controlHeight("field")} size="field" />
      <Segmented items={[{ id: "a", label: "A" }]} value="a" onSelect={() => {}} size="field" height={fieldHeight()} />
      <Combobox items={[]} size="field" height={fieldHeightProp()} />
      <Field label="field">
        <Select size="field" />
      </Field>
      <Field label="field">
        <Combobox
          size="field"
          prefix={<Select size="field" variant="ghost" />}
        />
      </Field>
      <InputGroup size="field">
        <InputGroupInput />
        <InputGroupAddon align="inline-start">
          <InputGroupText>搜</InputGroupText>
        </InputGroupAddon>
        <InputGroupAddon align="inline-end">
          <InputGroupButton label="保存" />
        </InputGroupAddon>
      </InputGroup>
      <Field label="positioned, not an alignment patch">
        <View style={{ position: "absolute", top: 0 }} />
      </Field>
      <Field label="documented exception">
        {/* ui-alignment: allow-field-control-size a dense legacy toolbar row */}
        <Select size="sm" />
      </Field>
      <Field label="documented exception">
        <Select size="sm" /> {/* ui-alignment: allow-field-control-size a dense legacy toolbar row */}
      </Field>
    </View>
  );
}
`;

function runSelfTest() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "ui-alignment-"));
  const web = path.join(dir, "web");
  const screens = path.join(web, "src", "screens");
  fs.mkdirSync(screens, { recursive: true });
  const badFile = path.join(screens, "bad.tsx");
  const goodFile = path.join(screens, "good.tsx");
  fs.writeFileSync(badFile, BAD_FIXTURE);
  fs.writeFileSync(goodFile, GOOD_FIXTURE);

  // The kit's own components are a scanned surface for the height/chrome
  // rules: a re-hard-coded 26px inside the kit must fail too.
  const kitDir = path.join(web, "src", "ui", "kit", "components");
  fs.mkdirSync(kitDir, { recursive: true });
  const kitFile = path.join(kitDir, "bad-kit.tsx");
  fs.writeFileSync(kitFile, `export function Bad() {\n  return <Input style={{ height: 26 }} />;\n}\n`);

  const bad = scanWeb(web);
  const expected = [
    "no-raw-field-height",
    "segmented-size",
    "combobox-size",
    "field-control-size",
    "field-manual-offset",
    "no-nested-field-chrome",
    "input-group-composition",
  ];
  const problems = [];
  const seen = new Set(bad.map((violation) => violation.rule));
  for (const rule of expected) {
    if (!seen.has(rule)) problems.push(`no violation for rule ${rule}`);
  }
  if (
    !bad.every(
      (violation) =>
        violation.line > 0 &&
        (violation.file.includes("web/src/screens/") || violation.file.includes("web/src/ui/kit/components/")),
    )
  ) {
    problems.push("violations lack a file:line");
  }
  if (
    !bad.some(
      (violation) =>
        violation.rule === "no-raw-field-height" && violation.file.includes("web/src/ui/kit/components/") && violation.line === 2,
    )
  ) {
    problems.push("a hard-coded height in a kit component was not caught");
  }

  fs.rmSync(badFile);
  fs.rmSync(kitFile);
  const clean = scanWeb(web);
  if (clean.length > 0) {
    problems.push(`the clean fixture still reports ${clean.length} violation(s): ${clean.map((v) => `${v.rule}@${v.line}`).join(", ")}`);
  }

  // An exemption without a reason must not excuse the violation.
  fs.writeFileSync(
    goodFile,
    `export function Bad() {\n  {/* ui-alignment: allow-field-control-size */}\n  return <Field><Select size="sm" /></Field>;\n}\n`,
  );
  const noReason = scanWeb(web);
  if (!noReason.some((violation) => violation.rule === "exemption-without-reason")) {
    problems.push("an exemption without a reason did not fail");
  }

  fs.rmSync(dir, { recursive: true, force: true });

  if (problems.length > 0) {
    console.error("ui-alignment: self-test FAIL");
    for (const problem of problems) console.error(`  ${problem}`);
    return 1;
  }
  console.log(
    `ui-alignment: self-test PASS — ${expected.length} rules fire on the bad fixture (${bad.length} violation(s)), the documented/positive fixture exits 0, and a reasonless exemption fails`,
  );
  return 0;
}

// ---------------------------------------------------------------------------

function parseArgs(argv) {
  const args = { web: DEFAULT_WEB, webExplicit: false, selfTest: false, help: false };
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
    console.error(`ui-alignment: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log("usage: node scripts/ui-alignment.mjs [--web <dir>] [--self-test]");
    return 0;
  }

  let failed = 0;
  if (args.selfTest) failed = runSelfTest() || failed;
  if (args.selfTest && !args.webExplicit) return failed;

  let violations;
  try {
    violations = scanWeb(args.web);
  } catch (error) {
    console.error(`ui-alignment: ${error.message}`);
    return 2;
  }

  for (const violation of violations) {
    console.log(`${violation.file}:${violation.line} ${violation.rule} ${violation.reason}`);
  }
  if (violations.length > 0) {
    console.log(`ui-alignment: ${violations.length} violation(s) in ${path.join(path.basename(args.web), "src", "screens")} and ${path.join(path.basename(args.web), "App.tsx")}`);
    return 1;
  }
  console.log("ui-alignment: clean — field controls derive one height, composites draw one shell, and form fields use size=\"field\"");
  return failed;
}

process.exit(main());
