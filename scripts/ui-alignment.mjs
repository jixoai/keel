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
//   8. combobox-prefix-ghost — a `prefix` slot holding a <Select> must use
//      `variant="ghost"` and must not carry its own height: the Combobox shell
//      owns the fill, edge, focus ring and the band the prefix text sits on.
//   9. field-segmented-size — a <Segmented> inside a <Field> is a form control:
//      it passes `size="field"` (a dense `sm`/`default`/`lg` tray would sit on
//      a different ladder step than the field beside it).
//  10. field-shell-consistency — inside one <Field>, the composite controls
//      (Input/Select/Combobox/InputGroup/Segmented) declare the same height
//      contract: all take the touch helper or none does. Mixing a
//      `fieldHeight()`/`fieldHeightProp()` control with a ladder-only one makes
//      the shells diverge on a phone.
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
/** The controls that each paint a field shell: what field-shell-consistency
 * compares. A nested ghost Select is a slot of another shell, not a shell —
 * `isOwnShell` filters it out. */
const SHELL_CONTROLS = FIELD_CONTROLS;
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
  {
    id: "combobox-prefix-ghost",
    reason: "a Combobox prefix Select must be variant=\"ghost\" with no height of its own — the Combobox shell owns the fill, edge, ring and the band the prefix shares with the input",
  },
  {
    id: "field-segmented-size",
    reason: "inside <Field> a Segmented is a form control — pass size=\"field\" so its tray is the same field height as the control beside it",
  },
  {
    id: "field-shell-consistency",
    reason: "one Field's field controls disagree on the touch helper — every shell in the row takes fieldHeight()/fieldHeightProp()/touchStyle(), or none does, so they cannot diverge on a phone",
  },
];

/** The reason a rule id carries, for the diagnostics. Looked up by id so a new
 * rule can be inserted anywhere in RULES without renumbering call sites. */
const ruleReason = (id) => (RULES.find((rule) => rule.id === id) ?? { reason: id }).reason;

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

/** The innermost <Field> around `element`, or null outside one. */
function nearestField(element) {
  let node = element.parent;
  while (node) {
    if (node.name === "Field") return node;
    node = node.parent;
  }
  return null;
}

/** A Select written as a Combobox's `prefix` prop and not anywhere else inside
 * it: the slot is an inline-start part of the one shell. (A Select the prefix
 * renders as a child is a different composition and is left to rule 6.) */
function isPrefixSlot(child, combobox) {
  if (child.parent !== combobox) return false;
  return /\bprefix\s*=\s*\{/.test(combobox.attrs);
}

/** Whether `element` is a shell of its own (not a slot inside another shell):
 * the controls nearest its Field that actually paint the field. */
function isOwnShell(element) {
  let node = element.parent;
  while (node) {
    if (SHELL_CONTROLS.has(node.name)) return false;
    node = node.parent;
  }
  return true;
}

/** The parsed attributes a shell control declares its touch height through:
 * `height={fieldHeightProp()}` / `height={fieldHeight()}` / `style={touchStyle()}`.
 * The bare height ladder is the other contract. */
function usesTouchHeight(element) {
  const height = attribute(element, "height");
  if (height !== null && /(?:fieldHeight|fieldHeightProp|touchStyle|controlFieldHeight)\s*\(/.test(height)) {
    return true;
  }
  const style = attribute(element, "style");
  return style !== null && /(?:fieldHeight|fieldHeightProp|touchStyle|controlFieldHeight)\s*\(/.test(style);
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
        add(lineOf(element.attrStart + offset), "no-raw-field-height", ruleReason("no-raw-field-height"));
      }
      for (const offset of numericStyle(element, ["height", "minHeight"])) {
        add(lineOf(element.attrStart + offset), "no-raw-field-height", ruleReason("no-raw-field-height"));
      }
    }

    if (element.name === "Segmented" && attribute(element, "size") === null) {
      add(line, "segmented-size", ruleReason("segmented-size"));
    }
    if (element.name === "Combobox" && attribute(element, "size") === null) {
      add(line, "combobox-size", ruleReason("combobox-size"));
    }

    if (["Input", "Select", "Combobox", "InputGroup", "Segmented"].includes(element.name) && hasAncestor(element, new Set(["Field"]))) {
      const size = attribute(element, "size");
      if (size === "sm" || size === "default" || size === "lg") {
        add(line, "field-control-size", ruleReason("field-control-size"));
        // A Segmented in a form field is the same contract: a dense tray
        // beside a 34px shell sits on a different ladder step.
        if (element.name === "Segmented") add(line, "field-segmented-size", ruleReason("field-segmented-size"));
      }
    }

    if (hasAncestor(element, new Set(["Field"]))) {
      for (const offset of numericAttribute(element, ["marginTop", "paddingTop", "top"])) {
        add(lineOf(element.attrStart + offset), "field-manual-offset", ruleReason("field-manual-offset"));
      }
      for (const offset of numericStyle(element, ["marginTop", "paddingTop", "top"], true)) {
        add(lineOf(element.attrStart + offset), "field-manual-offset", ruleReason("field-manual-offset"));
      }
    }

    if (
      ["Input", "Select", "Combobox", "InputGroup"].includes(element.name) &&
      hasAncestor(element, new Set(["InputGroup", "Combobox"]))
    ) {
      const ghost = element.name === "Select" && attribute(element, "variant") === "ghost";
      // A prefix-slot Select is the composite's inline part, judged by
      // combobox-prefix-ghost below; the second-shell rule speaks for the
      // controls that are not that slot.
      const prefixSlot = element.name === "Select" && element.parent?.name === "Combobox" && isPrefixSlot(element, element.parent);
      if (!ghost && !prefixSlot) add(line, "no-nested-field-chrome", ruleReason("no-nested-field-chrome"));
    }

    if (element.name === "InputGroup") {
      for (const child of element.children) {
        if (!GROUP_PARTS.has(child.name)) {
          add(child.line, "input-group-composition", ruleReason("input-group-composition"));
        }
      }
    }

    // A Combobox prefix holding a Select: that Select is the shell's inline
    // slot, so the shell — not the Select — paints the field. Anything but
    // `variant="ghost"` draws the second border the composite contract bans,
    // and a height of its own fights the shell's band (issue #77: the prefix
    // text row sat 9px above the input's center).
    if (element.name === "Combobox") {
      for (const child of element.children) {
        if (child.name !== "Select") continue;
        if (!isPrefixSlot(child, element)) continue;
        if (attribute(child, "variant") !== "ghost") {
          add(child.line, "combobox-prefix-ghost", ruleReason("combobox-prefix-ghost"));
        }
        for (const offset of numericAttribute(child, ["height", "minHeight"])) {
          add(lineOf(child.attrStart + offset), "combobox-prefix-ghost", ruleReason("combobox-prefix-ghost"));
        }
        for (const offset of numericStyle(child, ["height", "minHeight"])) {
          add(lineOf(child.attrStart + offset), "combobox-prefix-ghost", ruleReason("combobox-prefix-ghost"));
        }
      }
    }
  }

  // One Field, one height contract among its composite shells. A row that
  // mixes a touch-helper control with a ladder-only one is 44px next to 34px
  // on a phone: the row has two baselines, which is the drift this gate exists
  // to stop. The controls that skip the helper are the ones reported.
  for (const field of elements.filter((element) => element.name === "Field")) {
    const direct = elements.filter(
      (element) => SHELL_CONTROLS.has(element.name) && nearestField(element) === field && isOwnShell(element),
    );
    if (direct.length < 2) continue;
    const touch = direct.filter((element) => usesTouchHeight(element));
    if (touch.length > 0 && touch.length !== direct.length) {
      for (const element of direct) {
        if (!usesTouchHeight(element)) {
          add(element.line, "field-shell-consistency", ruleReason("field-shell-consistency"));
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
      <Combobox size="field" prefix={<Select size="field" variant="ghost" height={32} />} />
      <Combobox size="field" style={{ height: 34 }} prefix={<Select size="field" variant="ghost" />} />
      <Field label="dense tray beside a field shell">
        <Segmented items={[{ id: "a", label: "A" }]} value="a" onSelect={() => {}} size="sm" />
        <Combobox size="field" height={fieldHeightProp()} />
      </Field>
      <Field label="mixed touch contract">
        <Combobox size="field" height={fieldHeightProp()} />
        <Input size="field" />
      </Field>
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
          height={fieldHeightProp()}
          prefix={<Select size="field" variant="ghost" />}
        />
      </Field>
      <Field label="two shells, one touch contract">
        <Combobox size="field" height={fieldHeightProp()} prefix={<Select size="field" variant="ghost" />} />
        <Segmented items={[{ id: "a", label: "A" }]} value="a" onSelect={() => {}} size="field" height={fieldHeight()} />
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
    "combobox-prefix-ghost",
    "field-segmented-size",
    "field-shell-consistency",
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

  // The composite rules are named for their exact failure, at the line the
  // fixture writes the offending attribute on.
  const fixtureLine = (needle) => {
    const index = BAD_FIXTURE.split("\n").findIndex((text) => text.includes(needle));
    return index + 1;
  };
  const atLine = (rule, needle) =>
    bad.some(
      (violation) => violation.rule === rule && violation.file.endsWith("bad.tsx") && violation.line === fixtureLine(needle),
    );
  if (!atLine("combobox-prefix-ghost", 'prefix={<Select size="field" />}')) {
    problems.push("a non-ghost prefix Select was not caught at its line");
  }
  if (!atLine("combobox-prefix-ghost", 'variant="ghost" height={32}')) {
    problems.push("a numeric height on a ghost prefix Select was not caught at its line");
  }
  if (!atLine("field-segmented-size", 'value="a" onSelect={() => {}} size="sm"')) {
    problems.push("a dense Segmented in a Field was not caught at its line");
  }
  if (!atLine("field-shell-consistency", '<Input size="field" />')) {
    problems.push("a Field mixing the touch helper was not caught at its line");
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
