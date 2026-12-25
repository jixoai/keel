#!/usr/bin/env node
// ui-doctrine-lint.mjs — the UI design doctrine gate (issue #609, change keel-ui-doctrine-gate).
//
// The doctrine source is fde2e `.agents/skills/fde2e-frontend-standards/
// references/ui-doctrine.md` (Owner 2026-12-23). fde2e's own
// `tools/lint-ui-doctrine.mjs` scans class-based React stacks; Keel's product
// UI is NSH + Solid Glass React with inline style objects, `font.mono` /
// `color.*` tokens and string icon names, so the rules are adapted here:
//
//   1.  no-sparkles-icon           — a Sparkles / wand decorative icon name
//                                    (`icon="sparkles"`, `name="sparkles"`,
//                                    `icon: "sparkles"`, `<Sparkles/>`).
//   2.  no-flashing-dot            — a pulsing/bouncing/flashing animation on
//                                    a circle (equal width/height + rounded
//                                    radius): the doctrine bans flashing dots;
//                                    a pulsing rect/caret is not a dot.
//   3.  no-colored-left-border     — an inline `borderLeftColor` (or CSS
//                                    `border-left`) with a non-neutral colour
//                                    token or raw colour: left-edge accent bars
//                                    are banned; `color.border` hairlines are
//                                    separators and pass.
//   4.  no-zero-padded-number      — `num="01"` / `num="04 / 02"` /
//                                    `num={`03 / …`}` section labels, `>01<`
//                                    JSX text, and locale kickers starting
//                                    `NN / `.
//   5.  no-eyebrow-uppercase       — `textTransform: "uppercase"` (or CSS
//                                    `text-transform: uppercase`): all-caps
//                                    eyebrows are banned.
//   6.  no-middot-separator        — visible text joining words with ` · ` or
//                                    ` | `: string / (nested, multiline) template
//                                    literals, JSX text nodes, JSX expression
//                                    joins (`{a} · {b}`, `{a} · text`), standalone
//                                    `·` Text and locale values. A bare `|`
//                                    machine join (`a|b`, markdown table) and a
//                                    glued name (`Alpha·Beta`) are not joins; a
//                                    config snippet's comment (`# a | b`) is a
//                                    TOML/config exemption.
//   7.  no-mono-in-menu-item       — a menu item (DropdownMenu/MenuItem/Listbox/
//                                    Select/Command row) whose content uses the
//                                    mono font: menu rows read in body type.
//   8.  no-generic-submit-button   — a `<Button>` whose label/children resolves
//                                    (directly or through `t("key")` in the
//                                    bundled locales) to 提交 / 确定 / 确认 /
//                                    Submit / OK / Confirm.
//   9.  no-selected-weight-change  — `fontWeight` changing in a conditional on
//                                    active/selected/current/chosen state.
//  10.  no-decorative-gradient     — a `backgroundImage` gradient. A scroll
//                                    fade mask (`pointerEvents: "none"` plus a
//                                    fully transparent stop) is an exempt
//                                    fade; the shell material module
//                                    `web/src/ui/kit/layout/materials.ts` is
//                                    the Solid Glass material token source and
//                                    is allowlisted. Other gradients fail.
//  11.  no-nested-modal            — a modal (Dialog / AlertDialog / Sheet /
//                                    Drawer / Modal / ConfirmDialog) rendered
//                                    inside another modal's JSX tree.
//
// Keel does not use Tailwind class names, so fde2e's `className` variants
// (uppercase, animate-ping, font-mono in menus) do not exist here; the rules
// read Keel's inline style objects and JSX structure instead. Mono in menu
// items is checked on the JSX rows (sg `MenuItem` children or kit list/select
// rows); sg `items` data arrays carry no font slot, so a row that passes mono
// through JSX is the only static form. Keel's `no-multiple-primary-buttons`
// check is deliberately not static: Keel gates mutually exclusive form stages
// with `<If>`/ternary branches, renders component demos with several variants
// (the open-intelligent catalog), and a lexical sibling check cannot tell
// those apart from a real double CTA; that judgement stays in
// ui-experience-gate / visual review (design.md §D2).
//
// Scan surface: `web/src/**` and `web/kit/**` `.tsx`/`.ts` plus the bundled
// product locales `web/locales/*.json`, and `web/App.tsx`. Excluded (and why):
//   - tests/specs/harnesses/fixtures: `*.test.*`, `*.spec.*`, `*.fixture.*`,
//     `*.harness.*`, `harness.tsx`, `harness-*.tsx`, `*Harness.tsx`,
//     `-harness.tsx/harness.tsx` entries, `fixtures/**` dirs, `web/src/data/
//     fixture*.ts`, `*-fixture.ts` — not shipped product surfaces.
//   - evidence/preview hosts: `web/Evidence*.tsx`, `web/evidence-*.tsx`,
//     `web/evidence/**`, `web/evidence-nav/**`, `web/BoardStates.tsx`,
//     `web/preview-app.tsx`, `web/realtime-harness.tsx`,
//     `web/speech-harness.tsx`, `web/src/screens/evidence-chrome.ts` (imported
//     only by `.harness.tsx` roots), `web/kit/preview/**`,
//     `web/kit/ComponentsPreview.tsx`, `web/kit/App.tsx` and generated
//     `web/kit/*.generated.*` — screenshot/canvas review tooling only.
//   - `web/src/open-intelligent/ui/**` — vendored upstream library
//     (open-intelligent-nsh, pinned c728eba, MIT) kept as-is; the Keel-owned
//     catalog under `web/src/open-intelligent/catalog/**` IS scanned (it is a
//     real product route). Upstream residuals are recorded in the change.
//   - `node_modules`, `.git`, `.nsh`, `dist`, `test`, `tests`, `__tests__`.
//
// Exemptions:
//   - An inline marker `ui-doctrine: allow-<rule> <reason>` on the violating
//     line or the line above exempts that finding. A marker without a reason
//     is its own finding (`exemption-without-reason`), like ui-alignment.
//   - A structural scroll-fade mask is exempt from no-decorative-gradient.
//   - A file+rule allowlist (`ALLOWLIST`) carries a mandatory reason.
//
// Baseline ratchet: `scripts/ui-doctrine-baseline.json` holds the current
// findings keyed by file+rule+fingerprint (fingerprint hashes the normalized
// detail, never the line; identical details in one file get a `-2`, `-3`…
// ordinal suffix in source order so two identical hits still count twice).
// Existing entries do not fail; a NEW finding fails exit 1.
// `--update-baseline` rewrites the baseline and prints +/- entries.
//
// Usage (cwd-independent):
//   node <repo>/scripts/ui-doctrine-lint.mjs --self-test
//   node <repo>/scripts/ui-doctrine-lint.mjs --web <repo>/web
//   node <repo>/scripts/ui-doctrine-lint.mjs --self-test --web <repo>/web
//   node <repo>/scripts/ui-doctrine-lint.mjs --update-baseline [--web <dir>]
//   node <repo>/scripts/ui-doctrine-lint.mjs --json [--web <dir>]
//
// Exit codes: 0 clean / self-test pass, 1 fresh violations or self-test
// failure, 2 usage/setup error.
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_WEB = path.resolve(HERE, "../web");
const DEFAULT_BASELINE = path.resolve(HERE, "ui-doctrine-baseline.json");

const SKIP_DIRS = new Set(["node_modules", ".git", ".nsh", "dist", "__tests__", "test", "tests", "fixtures"]);
const MODAL_COMPONENTS = new Set(["Dialog", "AlertDialog", "Sheet", "Drawer", "Modal", "ConfirmDialog"]);
const SPARKLES_TAG = /^(?:Sparkles|SparklesIcon|IconSparkles|WandSparkles|WandSparklesIcon|Wand2|Wand2Icon|Wand|WandIcon)$/;
const SPARKLES_FIELD = /\b(?:icon|name)\s*[:=]\s*["'](?:sparkles|wand-sparkles|wand2?)["']/g;
const GENERIC_BUTTON = /^(?:提交|确定|确认|Submit|OK|Confirm)$/i;
const NEUTRAL_BORDER_TOKENS = new Set([
  "border",
  "headerBorder",
  "sidebarBorder",
  "popoverEdge",
  "fieldEdge",
  "glassEdge",
  "glassRim",
  "glassInner",
  "glassStateEdge",
  "glassStateRim",
  "glassState",
  "field",
  "input",
]);
const SELECTION_CONDITION = /\b(?:active|selected|chosen|current|isSelected|isActive|activeSection|activeNav|activeId|selectedId|isCurrent)\b/i;
const ALLOW = /ui-doctrine:\s*allow-([a-z0-9-]+)\b(.*)$/;

const RULES = [
  {
    id: "no-sparkles-icon",
    reason: "decorative Sparkles/wand icon — use a meaningful semantic icon instead (ui-doctrine §2)",
  },
  {
    id: "no-flashing-dot",
    reason: "pulsing/bouncing/flashing circle dot — product UI has no flashing dots (ui-doctrine §2)",
  },
  {
    id: "no-colored-left-border",
    reason: "colored left-border accent — use a neutral hairline or a different emphasis (ui-doctrine §2)",
  },
  {
    id: "no-zero-padded-number",
    reason: "zero-padded section number (01/02) — omit numbered eyebrows (ui-doctrine §1)",
  },
  {
    id: "no-eyebrow-uppercase",
    reason: "all-caps eyebrow via textTransform — drop uppercase (ui-doctrine §1)",
  },
  {
    id: "no-middot-separator",
    reason: "visible text joins words with · or | — use layout (rows/columns) instead (ui-doctrine §1)",
  },
  {
    id: "no-generic-submit-button",
    reason: "button label is a generic 提交/确定/确认/Submit — name the concrete action (ui-doctrine §1)",
  },
  {
    id: "no-selected-weight-change",
    reason: "selected/active state changes font weight — reserve layout space and use fill/ink (ui-doctrine §3)",
  },
  {
    id: "no-decorative-gradient",
    reason: "decorative background gradient — use a Solid Glass material or a scroll-fade mask (ui-doctrine §2)",
  },
  {
    id: "no-mono-in-menu-item",
    reason: "menu item uses the mono font — menu/dropdown rows read in body type; mono is for machine text only (ui-doctrine §1)",
  },
  {
    id: "no-nested-modal",
    reason: "modal rendered inside another modal — use inline expansion, page switch or a single modal (ui-doctrine §4)",
  },
  {
    id: "exemption-without-reason",
    reason: "a ui-doctrine exemption marker needs a reason after the rule name",
  },
];

/** File+rule (+optional message match) allowlist for legitimate exemptions
 * that are not structural. Each entry needs a reason; the exemption is
 * reported in `--json` and is not a baseline finding. */
const ALLOWLIST = [
  {
    file: "web/src/ui/kit/layout/materials.ts",
    rule: "no-decorative-gradient",
    reason:
      "Solid Glass shell material token source: the sidebar→popover window gradient is the shell material (ui-doctrine §2 material exemption), not decoration",
  },
  {
    file: "web/src/data/provider-presets.ts",
    rule: "no-middot-separator",
    match: /(?:Moonshot · Kimi|Zhipu · GLM)/,
    reason:
      "provider display brand names (Moonshot · Kimi, Zhipu · GLM): a proper name, not a separator joining two UI labels",
  },
  {
    file: "web/src/data/provider-logos.ts",
    rule: "no-middot-separator",
    match: /(?:Moonshot · Kimi|Zhipu · GLM)/,
    reason:
      "provider display brand names (Moonshot · Kimi, Zhipu · GLM): a proper name, not a separator joining two UI labels",
  },
  {
    file: "web/src/screens/books/run.tsx",
    rule: "no-colored-left-border",
    match: /ink\(\)/,
    reason:
      "DAG edge stroke (vertical connector between run nodes): the colour encodes the edge kind (danger refused / muted invoke / border default), not a card accent bar",
  },
];

// ---------------------------------------------------------------------------
// A small JSX tokenizer, adapted from scripts/ui-alignment.mjs: it records
// every capitalised tag, its parent, its own attribute text (nested JSX in a
// prop stays a child element of the owner so a Dialog in a footer counts as
// nesting) and its content span for Button children. The annotations are
// nested JSX inside attributes, so they are not lost as parents.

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
    if (code[i] === "<") skipAngles();

    const attrStart = i;
    const element = {
      name,
      line: startLine,
      start,
      attrStart,
      attrs: "",
      contentStart: -1,
      contentEnd: -1,
      parent,
      children: [],
      selfClosing: false,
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

    element.selfClosing = code[i - 1] === "/";
    i++; // >
    element.contentStart = i;
    if (!element.selfClosing) parseChildren(element, name);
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
          const closeStart = i;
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
          if (parent && name === parent.name) {
            parent.contentEnd = closeStart;
            return;
          }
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

/** Attribute value: unwraps quotes / one brace layer; null when absent. */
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

// ---------------------------------------------------------------------------
// Helpers shared by the scanners.

/** Strip JS comments while blanking (not deleting) them so line numbers and
 * literal scanning positions stay exact. Strings are preserved. */
function stripComments(source) {
  const out = source.split("");
  let i = 0;
  while (i < source.length) {
    const c = source[i];
    if (c === '"' || c === "'") {
      i++;
      while (i < source.length) {
        if (source[i] === "\\") {
          i += 2;
          continue;
        }
        if (source[i] === c) {
          i++;
          break;
        }
        i++;
      }
      continue;
    }
    if (c === "`") {
      i++;
      while (i < source.length) {
        if (source[i] === "\\") {
          i += 2;
          continue;
        }
        if (source[i] === "`") {
          i++;
          break;
        }
        i++;
      }
      continue;
    }
    if (c === "/" && source[i + 1] !== "*" && source[i + 1] !== "/" && source[i + 1] !== "\n" && isRegexStart(source, i)) {
      // Skip a regex literal so a quote inside `/["']/` is not read as a
      // string start that would swallow the comments after it.
      i++;
      let inClass = false;
      while (i < source.length) {
        const d = source[i];
        if (d === "\\") {
          i += 2;
          continue;
        }
        if (d === "[") inClass = true;
        else if (d === "]") inClass = false;
        else if (d === "/" && !inClass) {
          i++;
          break;
        } else if (d === "\n") break;
        i++;
      }
      continue;
    }
    if (c === "/" && source[i + 1] === "/") {
      while (i < source.length && source[i] !== "\n") {
        out[i] = " ";
        i++;
      }
      continue;
    }
    if (c === "/" && source[i + 1] === "*") {
      out[i] = " ";
      out[i + 1] = " ";
      i += 2;
      while (i < source.length && !(source[i] === "*" && source[i + 1] === "/")) {
        if (source[i] !== "\n") out[i] = " ";
        i++;
      }
      if (i < source.length) {
        out[i] = " ";
        if (i + 1 < source.length) out[i + 1] = " ";
        i += 2;
      }
      continue;
    }
    i++;
  }
  return out.join("");
}

/** Whether a `/` at `index` starts a regex literal (not a division slash). */
function isRegexStart(source, index) {
  let p = index - 1;
  while (p >= 0 && /\s/.test(source[p])) p--;
  if (p < 0) return true;
  const c = source[p];
  if ("(,[=:;!&|?{}>+-*%^~".includes(c)) return true;
  if (/[A-Za-z0-9_$]/.test(c)) {
    let s = p;
    while (s >= 0 && /[A-Za-z0-9_$]/.test(source[s])) s--;
    const word = source.slice(s + 1, p + 1);
    return /^(return|case|throw|typeof|instanceof|in|of|delete|void|yield|await|else|do)$/.test(word);
  }
  return false;
}

/** Scan JS string/template literals with proper `${}` nesting so a nested or
 * multiline template is read whole (the old flat scanner stopped at the inner
 * backtick and dropped any literal containing a raw newline). Returns:
 *   - literals: quote and template records, each with its static text
 *     `segments` (template expressions are not static text; nested literals in
 *     expressions are recorded separately);
 *   - mask: the source with every string/template/regex character blanked
 *     (newlines kept) so raw JSX text nodes remain visible for `·` scanning.
 * Approximate lexical scan (no TS parser); regex starts are detected
 * heuristically and an apostrophe after a word character is prose, not a quote. */
function scanJsLiterals(source) {
  const mask = source.split("");
  const literals = [];
  const blankRange = (a, b) => {
    for (let k = a; k < b; k++) if (source[k] !== "\n") mask[k] = " ";
  };
  const scanString = (start) => {
    const quote = source[start];
    let j = start + 1;
    let value = "";
    let closed = false;
    while (j < source.length) {
      const d = source[j];
      if (d === "\\") {
        value += source.slice(j, j + 2);
        j += 2;
        continue;
      }
      if (d === quote) {
        closed = true;
        j++;
        break;
      }
      if (d === "\n") return start + 1;
      value += d;
      j++;
    }
    if (!closed) return start + 1;
    blankRange(start, j);
    literals.push({ index: start, kind: "quote", rawText: value, segments: [{ index: start + 1, text: value }] });
    return j;
  };
  const scanRegex = (start) => {
    let j = start + 1;
    let inClass = false;
    let closed = false;
    while (j < source.length) {
      const d = source[j];
      if (d === "\\") {
        j += 2;
        continue;
      }
      if (d === "[") inClass = true;
      else if (d === "]") inClass = false;
      else if (d === "/" && !inClass) {
        closed = true;
        j++;
        break;
      } else if (d === "\n") break;
      j++;
    }
    if (closed) blankRange(start, j);
    return j;
  };
  const scanTemplate = (start) => {
    const segments = [];
    let segStart = start + 1;
    let segText = "";
    let i = start + 1;
    let closed = false;
    blankRange(start, start + 1);
    const pushSeg = () => {
      if (segText.length) segments.push({ index: segStart, text: segText });
      segText = "";
    };
    while (i < source.length) {
      const c = source[i];
      if (c === "\\") {
        segText += source.slice(i, i + 2);
        blankRange(i, Math.min(i + 2, source.length));
        i += 2;
        continue;
      }
      if (c === "`") {
        pushSeg();
        blankRange(i, i + 1);
        i++;
        closed = true;
        break;
      }
      if (c === "$" && source[i + 1] === "{") {
        pushSeg();
        blankRange(i, i + 2);
        i += 2;
        let depth = 1;
        while (i < source.length && depth > 0) {
          const e = source[i];
          if (e === '"' || e === "'") {
            const prev = source[i - 1] ?? "";
            if (!/[A-Za-z0-9]/.test(prev)) {
              const next = scanString(i);
              if (next > i) {
                i = next;
                continue;
              }
            }
            i++;
            continue;
          }
          if (e === "`") {
            i = scanTemplate(i);
            continue;
          }
          if (e === "/" && isRegexStart(source, i)) {
            i = scanRegex(i);
            continue;
          }
          if (e === "{") depth++;
          else if (e === "}") {
            depth--;
            if (depth === 0) {
              blankRange(i, i + 1);
              i++;
              break;
            }
          }
          i++;
        }
        segStart = i;
        continue;
      }
      if (c !== "\n") mask[i] = " ";
      segText += c;
      i++;
    }
    if (closed) {
      literals.push({
        index: start,
        kind: "template",
        rawText: source.slice(start + 1, i - 1),
        segments,
      });
    }
    return i;
  };
  let i = 0;
  while (i < source.length) {
    const c = source[i];
    if (c === '"' || c === "'") {
      const prev = source[i - 1] ?? "";
      if (/[A-Za-z0-9]/.test(prev)) {
        i++;
        continue;
      }
      const next = scanString(i);
      i = next > i ? next : i + 1;
      continue;
    }
    if (c === "`") {
      i = scanTemplate(i);
      continue;
    }
    if (c === "/" && source[i + 1] !== " " && isRegexStart(source, i)) {
      i = scanRegex(i);
      continue;
    }
    i++;
  }
  return { literals, mask: mask.join("") };
}

const normalize = (value) => value.replace(/\s+/g, " ").trim();
const short = (value, max = 80) => {
  const text = normalize(value);
  return text.length > max ? `${text.slice(0, max - 1)}…` : text;
};
const lineAt = (source, index) => {
  let line = 1;
  for (let k = 0; k < index && k < source.length; k++) if (source[k] === "\n") line++;
  return line;
};

/** The `{...}` object literal around `index`, or null when it is not inside
 * a bare object literal (call arguments etc.). */
function enclosingObject(source, index) {
  let depth = 0;
  let start = -1;
  for (let k = index; k >= 0; k--) {
    const c = source[k];
    if (c === "}") depth++;
    else if (c === "{") {
      if (depth === 0) {
        start = k;
        break;
      }
      depth--;
    }
  }
  if (start < 0) return null;
  let braces = 0;
  let end = -1;
  for (let k = start; k < source.length; k++) {
    if (source[k] === "{") braces++;
    else if (source[k] === "}") {
      braces--;
      if (braces === 0) {
        end = k;
        break;
      }
    }
  }
  return end < 0 ? null : { text: source.slice(start, end + 1), start, end };
}

function fingerprint(file, rule, detail) {
  const hash = crypto.createHash("sha1").update(normalize(detail)).digest("hex").slice(0, 12);
  return `${rule}|${file}|${hash}`;
}

// ---------------------------------------------------------------------------
// Per-rule scans. Each returns findings/exemptions for one file.

function scanTs(file, rawSource, locales) {
  const findings = [];
  const exemptions = [];
  const push = (rule, index, detail, message, lineOverride) => {
    findings.push({
      file,
      rule,
      fingerprint: fingerprint(file, rule, detail),
      line: lineOverride ?? lineAt(rawSource, index),
      message,
    });
  };
  const source = stripComments(rawSource);
  const code = source;

  // 1. Sparkles / wand icons (field names and JSX tags).
  {
    let m;
    SPARKLES_FIELD.lastIndex = 0;
    while ((m = SPARKLES_FIELD.exec(source))) {
      push("no-sparkles-icon", m.index, m[0].trim(), `禁止装饰性图标 ${m[0].trim()}`);
    }
    // Template-literal form: name={`sparkles`} / icon={`sparkles`}.
    const sparkleTemplate = /\b(?:icon|name)\s*[:=]\s*\{?\s*`\s*(?:sparkles|wand-sparkles|wand2?)\s*`/g;
    while ((m = sparkleTemplate.exec(source))) {
      push("no-sparkles-icon", m.index, m[0].trim(), `禁止装饰性图标 ${m[0].trim()}`);
    }
    const tag = /<\s*([A-Za-z0-9_$]+)/g;
    while ((m = tag.exec(source))) {
      if (SPARKLES_TAG.test(m[1])) push("no-sparkles-icon", m.index, `<${m[1]}>`, `禁止装饰性图标 <${m[1]}>`);
    }
  }

  // 2. Flashing dot: animation pulse/bounce/ping on a circle style object.
  {
    const re = /\banimationName\s*:\s*([^,\n}]+)/g;
    let m;
    while ((m = re.exec(code))) {
      const obj = enclosingObject(code, m.index);
      if (!obj) continue;
      if (!/["'](?:pulse|bounce|ping)["']/.test(obj.text)) continue;
      const width = /(?:^|[,{\s])width\s*:\s*([^,\n}]+)/.exec(obj.text);
      const height = /(?:^|[,{\s])height\s*:\s*([^,\n}]+)/.exec(obj.text);
      const radius = /(?:^|[,{\s])borderRadius\s*:\s*([^,\n}]+)/.exec(obj.text);
      if (!width || !height || !radius) continue;
      const wv = width[1].trim();
      const hv = height[1].trim();
      const rv = radius[1].trim();
      const equal = wv === hv || (Number(wv) > 0 && Number(wv) === Number(hv));
      if (!equal) continue;
      const halfExpr = /\/\s*2\b/.test(rv);
      const pill = /radius\.pill\b|\bpill\b|50%/.test(rv);
      const numericHalf = Number(wv) > 0 && Number(rv) * 2 === Number(wv);
      if (!(halfExpr || pill || numericHalf)) continue;
      const detail = `animation pulse on dot ${wv}x${hv} radius ${rv}`;
      push("no-flashing-dot", m.index, detail, `闪烁圆点动画（${short(detail, 60)}）`);
    }
  }

  // 3. Colored left border (inline style), including the old RN shorthand
  // `borderLeftWidth` + `borderColor` + `borderStyle` in one style object.
  {
    const re = /(?:^|[,{\s])borderLeftColor\s*:\s*([^,\n}]+)/g;
    let m;
    while ((m = re.exec(code))) {
      const expr = m[1].trim();
      const tokens = [...expr.matchAll(/color\.([A-Za-z0-9_]+)/g)].map((x) => x[1]);
      const rawColor = /#[0-9a-fA-F]{3,8}\b|\brgba?\(|\bhsla?\(/.test(expr);
      const nonNeutral = tokens.some((token) => !NEUTRAL_BORDER_TOKENS.has(token));
      if (!nonNeutral && !rawColor) continue;
      const detail = `borderLeftColor: ${short(expr, 60)}`;
      push("no-colored-left-border", m.index, detail, `彩色左边框强调 ${short(expr, 60)}`);
    }
    const reLeftWidth = /(?:^|[,{\s])borderLeftWidth\s*:/g;
    while ((m = reLeftWidth.exec(code))) {
      const obj = enclosingObject(code, m.index);
      if (!obj) continue;
      if (/\bborderLeftColor\s*:/.test(obj.text)) continue;
      const shorthand = /(?:^|[,{\s])borderColor\s*:\s*([^,\n}]+)/.exec(obj.text);
      if (!shorthand) continue;
      const expr = shorthand[1].trim();
      const tokens = [...expr.matchAll(/color\.([A-Za-z0-9_]+)/g)].map((x) => x[1]);
      const rawColor = /#[0-9a-fA-F]{3,8}\b|\brgba?\(|\bhsla?\(/.test(expr);
      const neutral = tokens.length > 0 && tokens.every((token) => NEUTRAL_BORDER_TOKENS.has(token));
      if (neutral && !rawColor) continue;
      if (!tokens.length && !rawColor && !/[A-Za-z]/.test(expr)) continue;
      const detail = `borderLeftWidth+borderColor: ${short(expr, 60)}`;
      push("no-colored-left-border", m.index, detail, `彩色左边框强调 ${short(expr, 60)}`);
    }
  }

  // 4. Zero-padded section numbers (num prop/field + JSX text).
  {
    const reNum = /\bnum\s*[:=]\s*(?:\{\s*)?["'`]\s*0[1-9](?=\s*(?:\/|["'`]))/g;
    let m;
    while ((m = reNum.exec(source))) {
      const value = m[0].replace(/\s+/g, " ");
      push("no-zero-padded-number", m.index, value, `补零编号 ${short(value, 50)}`);
    }
    const reText = />(\s*)(0[1-9])(\s*)</g;
    while ((m = reText.exec(source))) {
      push("no-zero-padded-number", m.index, `jsx text ${m[2]}`, `补零编号 ${m[2]}`);
    }
  }

  // 5. All-caps eyebrow.
  {
    const re = /textTransform\s*:\s*["']uppercase["']/g;
    let m;
    while ((m = re.exec(source))) push("no-eyebrow-uppercase", m.index, "textTransform uppercase", "全大写（眉标/标签）");
    const reCss = /text-transform\s*:\s*uppercase/gi;
    while ((m = reCss.exec(source))) push("no-eyebrow-uppercase", m.index, "css text-transform uppercase", "全大写（眉标/标签）");
  }

  // 6. Middot/pipe separators in visible text: string and (nested, multiline)
  // template literals, raw JSX text (including `{a} · {b}`, `{a} · text`,
  // standalone `·` Text) and expressions inside JSX as raw middots. A middot
  // with no whitespace/edge context (`a·b`, URL path) is not a join.
  {
    // ` · ` or ` | ` with word/edge context; a bare `"|"` or `a|b` is a
    // machine join (markdown table, key encoding, join("|")) and not visible
    // text. A `·` at a template edge (` · ${x}`) is still a visible join.
    const SEP_MIDDOT = /(?:^|[ \t])·(?:[ \t]|$)/;
    const SEP_PIPE = /[ \t]\|[ \t]/;
    const { literals, mask } = scanJsLiterals(source);
    for (const literal of literals) {
      let firstHit = null;
      for (const segment of literal.segments) {
        const probe = segment.text;
        if (SEP_MIDDOT.test(probe) || SEP_PIPE.test(probe)) {
          firstHit = segment;
          break;
        }
      }
      if (firstHit) {
        // A TOML/config snippet shown as copyable text (e.g.
        // `profile = "cluster" # single | cluster`): the `|` is a comment
        // note in a config literal, not a UI label join.
        const configComment = /^\s*[A-Za-z_][A-Za-z0-9_-]*\s*=\s*\S[^\n]*#\s*[^\n]*\|[^\n]*$/m;
        if (configComment.test(literal.rawText)) continue;
        const text = short(literal.rawText, 60);
        push("no-middot-separator", firstHit.index, text, `分隔符连词：${text}`);
      }
    }
    // Raw JSX text middots survive the string/template/regex/comment mask: a
    // raw `·` outside a string is JSX text (`{a} · {b}`, `待审批 · {n}`,
    // `<Text>·</Text>`). One finding per line covers repeated separators.
    const rawByLine = new Map();
    for (let i = 0; i < source.length; i++) {
      if (source[i] !== "·" || mask[i] !== "·") continue;
      // A raw middot is a join only at a word edge / whitespace: `{a} · {b}`,
      // `待审批 · {n}`, `<Text>·</Text>`. `Alpha·Beta` (a glued name) is not.
      const left = i > 0 ? source[i - 1] : "\n";
      const right = i + 1 < source.length ? source[i + 1] : "\n";
      const edge = (c) => /\s/.test(c) || c === "{" || c === "}" || c === "<" || c === ">" || c === "(" || c === ")";
      if (!edge(left) && !edge(right)) continue;
      const line = lineAt(source, i);
      if (rawByLine.has(line)) continue;
      const lineStart = source.lastIndexOf("\n", i - 1) + 1;
      const lineEndIdx = source.indexOf("\n", i);
      const lineEnd = lineEndIdx < 0 ? source.length : lineEndIdx;
      const excerpt = short(source.slice(lineStart, lineEnd), 60);
      rawByLine.set(line, { index: i, excerpt });
    }
    for (const [, entry] of rawByLine) {
      push("no-middot-separator", entry.index, `jsx:${entry.excerpt}`, `分隔符连词：${entry.excerpt}`);
    }
  }

  // 7. Mono in a menu item (JSX rows; parseJsx spans).
  if (/\.(?:tsx|jsx)$/.test(file)) {
    const MENU_ITEM_COMPONENTS = new Set([
      "MenuItem",
      "DropdownMenuItem",
      "ListboxItem",
      "SelectItem",
      "CommandItem",
      "ContextMenuItem",
      "MenuAction",
    ]);
    const { elements: menuElements } = parseJsx(rawSource);
    for (const element of menuElements) {
      if (!MENU_ITEM_COMPONENTS.has(element.name)) continue;
      const span =
        element.contentEnd > element.contentStart
          ? rawSource.slice(element.attrStart, element.contentEnd)
          : rawSource.slice(element.attrStart, element.attrStart + element.attrs.length);
      if (!/fontFamily\s*:\s*(?:font\.mono|["']monospace["']|["']mono["']|font\.mono)/.test(span)) continue;
      const detail = `<${element.name}> font.mono`;
      push("no-mono-in-menu-item", element.start, detail, `菜单项使用等宽字体 <${element.name}>`, element.line);
    }
  }

  // 8. Generic submit button (needs JSX parsing: label attr / children, t()).
  {
    const { elements } = parseJsx(rawSource);
    const resolve = (expr) => {
      if (expr === null) return null;
      const trimmed = expr.trim();
      const tMatch = /^t\(\s*["']([^"']+)["']/.exec(trimmed);
      if (tMatch) {
        const key = tMatch[1];
        const values = locales.filter((entry) => typeof entry[key] === "string").map((entry) => entry[key]);
        const hit = values.find((value) => GENERIC_BUTTON.test(value.trim()));
        return hit === undefined ? null : { value: hit.trim(), key };
      }
      const literal = /^["'`]([^"'`]*)[`"']$/.exec(trimmed);
      const bare = literal ? literal[1] : trimmed;
      if (GENERIC_BUTTON.test(bare.trim())) {
        const keyMatch = /^t\(\s*["']([^"']+)["']/.exec(trimmed);
        return { value: bare.trim(), key: keyMatch?.[1] };
      }
      return null;
    };
    for (const element of elements) {
      if (element.name !== "Button") continue;
      let resolved = resolve(attribute(element, "label"));
      let from = "label";
      if (!resolved && element.contentStart >= 0 && element.contentEnd > element.contentStart) {
        const inner = rawSource.slice(element.contentStart, element.contentEnd).trim();
        if (inner && !inner.includes("<")) {
          const text = inner.startsWith("{") && inner.endsWith("}")
            ? inner.slice(1, -1).trim()
            : inner;
          resolved = resolve(text) ?? resolve(`"${text}"`);
          from = "children";
        }
      }
      if (!resolved) continue;
      const testId = attribute(element, "testID") ?? "";
      const detail = `${from === "label" ? resolved.key ?? resolved.value : resolved.key ?? resolved.value}:${resolved.key ? resolved.key : testId}`;
      push(
        "no-generic-submit-button",
        element.start,
        detail,
        `按钮写具体操作（当前「${resolved.value}」${resolved.key ? `，${resolved.key}` : ""}）`,
        element.line,
      );
    }
  }

  // 9. Selected-state weight change.
  {
    const re = /fontWeight\s*:\s*([^,\n}]+)/g;
    let m;
    while ((m = re.exec(code))) {
      const expr = m[1];
      if (!expr.includes("?")) continue;
      const condition = expr.slice(0, expr.indexOf("?"));
      if (!SELECTION_CONDITION.test(condition)) continue;
      const detail = short(`fontWeight: ${expr}`, 70);
      push("no-selected-weight-change", m.index, detail, `选中态改变字重（${short(expr, 50)}）`);
    }
    const reStyle = /\b(active|selected|chosen|current|isSelected|isActive|activeSection|activeNav)\w*\s*(?:\(\))?[^;{}\n]*\?\s*\{[^{}]*fontWeight\s*:/g;
    while ((m = reStyle.exec(code))) {
      const detail = short(m[0], 70);
      push("no-selected-weight-change", m.index, detail, `选中态改变字重（${short(m[0], 50)}）`);
    }
  }

  // 10. Decorative gradient (scroll-fade masks + material allowlist exempt).
  {
    const re = /background(?:Image)?\s*:\s*([^\n]+)/g;
    let m;
    while ((m = re.exec(code))) {
      const value = m[1];
      if (!/gradient\(/.test(value)) continue;
      const obj = enclosingObject(code, m.index);
      const objectText = obj?.text ?? "";
      const fade =
        /pointerEvents\s*:\s*["']none["']/.test(objectText) &&
        (/(?:alpha\([^)]*,\s*0(?:\.0+)?\))/.test(value) || /transparent["']?\s*\)|,\s*0\)/.test(value));
      const gradientCall = /(?:linear|radial|conic)-gradient\((?:[^()]|\([^()]*\))*\)/.exec(value);
      const detail = short(gradientCall ? gradientCall[0] : value, 80);
      if (fade) {
        exemptions.push({
          file,
          rule: "no-decorative-gradient",
          line: lineAt(rawSource, m.index),
          reason: "scroll-fade mask: pointerEvents none + fully transparent stop (ui-doctrine §2 scroll fade)",
          detail,
        });
        continue;
      }
      push("no-decorative-gradient", m.index, detail, `装饰性渐变：${detail}`);
    }
  }

  // 11. Nested modal (accurate JSX tree, not a lexical stack).
  if (/\.(?:tsx|jsx)$/.test(file)) {
    const { elements } = parseJsx(rawSource);
    for (const element of elements) {
      if (!MODAL_COMPONENTS.has(element.name)) continue;
      let ancestor = element.parent;
      while (ancestor) {
        if (MODAL_COMPONENTS.has(ancestor.name)) {
          const detail = `${ancestor.name}>${element.name}`;
          push("no-nested-modal", element.start, detail, `嵌套模态：<${ancestor.name}> 内开 <${element.name}>`, element.line);
          break;
        }
        ancestor = ancestor.parent;
      }
    }
  }

  return { findings, exemptions };
}

function scanCss(file, rawSource) {
  const source = stripComments(rawSource);
  const findings = [];
  let m;
  const re = /border-left\s*:\s*([^;]+);/gi;
  while ((m = re.exec(source))) {
    const value = m[1].trim();
    if (/transparent/i.test(value)) continue;
    if (/var\(--(?:color-)?(?:border|line|ring|input|glass)\b/i.test(value)) continue;
    if (/#[0-9a-f]{3,8}\b|\brgba?\(|\bhsla?\(|\b(?:red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|primary|secondary|accent|destructive|success|warning|danger|info)\b/i.test(value)) {
      findings.push({
        file,
        rule: "no-colored-left-border",
        fingerprint: fingerprint(file, "no-colored-left-border", value),
        line: lineAt(source, m.index),
        message: `彩色左边框强调 ${short(value, 60)}`,
      });
    }
  }
  const up = /text-transform\s*:\s*uppercase/gi;
  while ((m = up.exec(source))) {
    findings.push({
      file,
      rule: "no-eyebrow-uppercase",
      fingerprint: fingerprint(file, "no-eyebrow-uppercase", "css text-transform uppercase"),
      line: lineAt(source, m.index),
      message: "全大写（眉标/标签）",
    });
  }
  return { findings, exemptions: [] };
}

/** Locale JSON: zero-padded kicker values and middot joins. */
function scanLocale(file, rawSource) {
  const findings = [];
  let data;
  try {
    data = JSON.parse(rawSource);
  } catch {
    return { findings, exemptions: [] };
  }
  const lines = rawSource.split("\n");
  const lineOfKey = (key) => {
    const needle = `"${key}"`;
    const index = lines.findIndex((line) => line.trimStart().startsWith(needle));
    return index < 0 ? 1 : index + 1;
  };
  for (const [key, value] of Object.entries(data)) {
    if (typeof value !== "string") continue;
    const line = lineOfKey(key);
    if (/(?:^|\s)0[1-9]\s*\/\s/.test(value)) {
      const detail = `${key}:${short(value, 50)}`;
      findings.push({
        file,
        rule: "no-zero-padded-number",
        fingerprint: fingerprint(file, "no-zero-padded-number", detail),
        line,
        message: `补零编号 ${short(value, 50)}`,
      });
    }
    if (/[ \t](?:·|\|)[ \t]/.test(value)) {
      const detail = `${key}:${short(value, 50)}`;
      findings.push({
        file,
        rule: "no-middot-separator",
        fingerprint: fingerprint(file, "no-middot-separator", detail),
        line,
        message: `分隔符连词：${short(value, 50)}`,
      });
    }
  }
  return { findings, exemptions: [] };
}

// ---------------------------------------------------------------------------
// Scan surface.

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
    } else if (/\.(?:tsx|ts|css)$/.test(entry.name)) {
      files.push(full);
    }
  }
  return files;
}

/** Product surface predicate on a repo-relative POSIX path (`web/...`). */
function isProductSurface(rel) {
  if (/\.(?:test|spec|fixture)\.(?:tsx|ts)$/.test(rel)) return false;
  if (/\.(?:test|spec)\.(?:tsx|ts)$/.test(rel)) return false;
  if (/\.(?:tui|web)\.test\.(?:tsx|ts)$/.test(rel)) return false;
  if (/\.harness\.tsx$/.test(rel) || /(?:^|\/)harness(?:-[^/]*)?\.(?:tsx|ts)$/.test(rel)) return false;
  if (/Harness\.tsx$/.test(rel) || /-harness\.tsx$/.test(rel)) return false;
  if (/[-.]fixture\.(?:tsx|ts)$/.test(rel)) return false;
  if (/\/fixtures\//.test(rel)) return false;
  if (/^web\/src\/data\/fixture[^/]*\.ts$/.test(rel)) return false;
  if (/^web\/Evidence[^/]*\.tsx$/.test(rel) || /^web\/evidence-[^/]*\.tsx$/.test(rel)) return false;
  if (/^web\/evidence(?:\/|$)/.test(rel) || /^web\/evidence-nav(?:\/|$)/.test(rel)) return false;
  if (/^web\/(?:BoardStates\.tsx|preview-app\.tsx|realtime-harness\.tsx|speech-harness\.tsx)$/.test(rel)) return false;
  if (/^web\/src\/screens\/evidence-chrome\.ts$/.test(rel)) return false;
  if (/^web\/kit\/preview(?:\/|$)/.test(rel)) return false;
  if (/^web\/kit\/(?:ComponentsPreview\.tsx|App\.tsx)$/.test(rel)) return false;
  if (/^web\/kit\/[^/]*\.generated\.[^/]+$/.test(rel)) return false;
  if (/^web\/src\/open-intelligent\/ui(?:\/|$)/.test(rel)) return false;
  return true;
}

/** Collect `ui-doctrine: allow-<rule> <reason>` markers per file (1-based line). */
function collectAllowMarkers(fileLines) {
  const allowByFile = new Map();
  for (const { file, lines } of fileLines) {
    for (let index = 0; index < lines.length; index++) {
      const match = ALLOW.exec(lines[index]);
      if (!match) continue;
      const reason = match[2]
        .replace(/^[\s:—-]+/, "")
        .replace(/\s*\*\/\}?\s*$/, "")
        .trim();
      const entries = allowByFile.get(file) ?? [];
      entries.push({ rule: match[1], reason, line: index + 1 });
      allowByFile.set(file, entries);
    }
  }
  return allowByFile;
}

/** Resolve findings against inline markers; a reasoned marker exempts, a
 * reasonless marker is its own finding, and everything else stays. */
function applyExemptions(findings, allowByFile, exemptions) {
  const kept = [];
  for (const finding of findings) {
    const markers = allowByFile.get(finding.file) ?? [];
    const marker = markers.find(
      (entry) => (entry.line === finding.line || entry.line === finding.line - 1) && entry.rule === finding.rule,
    );
    if (marker) {
      if (marker.reason) {
        exemptions.push({
          file: finding.file,
          rule: finding.rule,
          line: marker.line,
          reason: marker.reason,
          detail: finding.message,
        });
        continue;
      }
      kept.push({
        file: finding.file,
        rule: "exemption-without-reason",
        fingerprint: fingerprint(finding.file, "exemption-without-reason", `${finding.rule}@${marker.line}`),
        line: marker.line,
        message: `ui-doctrine exemption for ${finding.rule} needs a reason`,
      });
      continue;
    }
    kept.push(finding);
  }
  return kept;
}

function scanTree(webDir) {
  if (!fs.existsSync(path.join(webDir, "src"))) {
    throw new Error(`no src directory at ${path.join(webDir, "src")} (pass --web <dir>)`);
  }
  const parent = path.dirname(webDir);
  const localesDir = path.join(webDir, "locales");
  const locales = fs.existsSync(localesDir)
    ? fs
        .readdirSync(localesDir)
        .filter((name) => name.endsWith(".json"))
        .sort()
        .map((name) => {
          try {
            return JSON.parse(fs.readFileSync(path.join(localesDir, name), "utf8"));
          } catch {
            return {};
          }
        })
    : [];

  const candidates = [];
  if (fs.existsSync(path.join(webDir, "App.tsx"))) candidates.push(path.join(webDir, "App.tsx"));
  candidates.push(...walk(path.join(webDir, "src")));
  candidates.push(...walk(path.join(webDir, "kit")));

  const files = candidates
    .map((file) => path.relative(parent, file).split(path.sep).join("/"))
    .filter((rel) => isProductSurface(rel))
    .sort();

  const localeFiles = fs.existsSync(localesDir)
    ? fs
        .readdirSync(localesDir)
        .filter((name) => name.endsWith(".json"))
        .sort()
        .map((name) => path.relative(parent, path.join(localesDir, name)).split(path.sep).join("/"))
    : [];

  const findings = [];
  const exemptions = [];
  let scanned = 0;
  for (const rel of files) {
    const full = path.join(parent, rel);
    if (!fs.existsSync(full)) continue;
    scanned += 1;
    const raw = fs.readFileSync(full, "utf8");
    const result = /\.(?:tsx|ts)$/.test(rel)
      ? scanTs(rel, raw, locales)
      : scanCss(rel, raw);
    findings.push(...result.findings);
    exemptions.push(...result.exemptions);
  }
  for (const rel of localeFiles) {
    const full = path.join(parent, rel);
    if (!fs.existsSync(full)) continue;
    scanned += 1;
    const raw = fs.readFileSync(full, "utf8");
    const result = scanLocale(rel, raw);
    findings.push(...result.findings);
    exemptions.push(...result.exemptions);
  }

  // Inline exemption markers (line or line above); read from raw sources.
  const allowByFile = collectAllowMarkers(
    files.map((rel) => ({ file: rel, lines: fs.existsSync(path.join(parent, rel)) ? fs.readFileSync(path.join(parent, rel), "utf8").split("\n") : [] })),
  );
  const kept = [];
  for (const finding of applyExemptions(findings, allowByFile, exemptions)) {
    const allow = ALLOWLIST.find(
      (entry) =>
        entry.file === finding.file &&
        entry.rule === finding.rule &&
        (entry.match === undefined || entry.match.test(finding.message)),
    );
    if (allow) {
      exemptions.push({
        file: finding.file,
        rule: finding.rule,
        line: finding.line,
        reason: allow.reason,
        detail: finding.message,
      });
      continue;
    }
    kept.push(finding);
  }

  // Identical detail in the same file (e.g. two `join(" · ")` rows) must
  // count as two findings, not one: ordinal them within the file+rule+detail
  // group in source order (`#2`, `#3`…). The ordinal is line-independent and
  // shifts only when an earlier identical hit is fixed (entry then resolves).
  const ordered = [...kept].sort((a, b) => (a.file === b.file ? a.line - b.line : a.file.localeCompare(b.file)));
  const ordinal = new Map();
  const entries = ordered.map((finding) => {
    const base = finding.fingerprint;
    const seen = (ordinal.get(base) ?? 0) + 1;
    ordinal.set(base, seen);
    if (seen === 1) return finding;
    const [rule, file, hash] = base.split("|");
    return { ...finding, fingerprint: `${rule}|${file}|${hash}-${seen}` };
  });
  const counts = {};
  for (const finding of entries) counts[finding.rule] = (counts[finding.rule] ?? 0) + 1;
  exemptions.sort((a, b) => `${a.file}:${a.line}`.localeCompare(`${b.file}:${b.line}`));
  return { scanned, entries, exemptions, counts, files, localeFiles };
}

// ---------------------------------------------------------------------------
// Baseline / ratchet.

function loadBaseline(file) {
  try {
    return JSON.parse(fs.readFileSync(file, "utf8"));
  } catch {
    return { entries: [] };
  }
}

const findingKey = (entry) => `${entry.file}|${entry.rule}|${entry.fingerprint}`;

/** Pure ratchet: existing baseline keys pass; any new key is fresh. */
function ratchet(entries, baselineEntries) {
  const baseKeys = new Set((baselineEntries ?? []).map(findingKey));
  const currentKeys = new Set(entries.map(findingKey));
  const fresh = entries.filter((entry) => !baseKeys.has(findingKey(entry)));
  const resolved = (baselineEntries ?? []).filter((entry) => !currentKeys.has(findingKey(entry)));
  return { fresh, resolved };
}

function writeBaseline(file, scanned, entries, counts, fresh, resolved) {
  const next = {
    $comment:
      "UI 设计圣杯静态 lint 存量基线（issue #609 / change keel-ui-doctrine-gate）。只降不升：新增违例失败，修复后跑 --update-baseline 收紧。fingerprint 不含行号（file+rule+detail hash）。",
    generatedAt: new Date().toISOString().slice(0, 10),
    scannedFiles: scanned,
    counts: { total: entries.length, byRule: Object.fromEntries(Object.entries(counts).sort((a, b) => a[0].localeCompare(b[0]))) },
    entries: entries.map(({ file: f, rule, fingerprint: fp, line, message }) => ({ file: f, rule, fingerprint: fp, line, message })),
  };
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, `${JSON.stringify(next, null, 2)}\n`);
}

// ---------------------------------------------------------------------------
// Self-test: bad fixture per rule, clean fixture, reasonless exemption, and
// the ratchet negative case (existing baseline passes, one new finding fails).

const BAD_TSX = `import { Sparkles } from "lucide-react";
export function Bad(props: { active: boolean }) {
  const multi = \`first line
  · second line join\`;
  const nested = \`\${props.active ? \`inner · join\` : "plain"}\`;
  return (
    <View>
      <Icon name="sparkles" />
      <Icon name={\`sparkles\`} />
      <View style={{ width: 8, height: 8, borderRadius: 4, animationName: "pulse" }} />
      <View style={{ borderLeftWidth: 3, borderLeftColor: color.primary }} />
      <View style={{ borderLeftWidth: 1, borderStyle: "dashed", borderColor: color.danger }} />
      <BandHead num="04 / 02" />
      <Text style={{ textTransform: "uppercase" }}>Section</Text>
      <Text>Alpha · Beta</Text>
      <Text>{props.a} · {props.b}</Text>
      <Text>{props.a} · text</Text>
      <Text>·</Text>
      <MenuItem><Text style={{ fontFamily: font.mono }}>Copy</Text></MenuItem>
      <Button label="确认" />
      <Button label={\`提交\`} />
      <Button>{t("approval.submit")}</Button>
      <Text style={{ fontWeight: props.active ? weight.semibold : weight.regular }}>One</Text>
      <View style={{ backgroundImage: "linear-gradient(140deg, #ff0000, #0000ff)" }} />
      <Dialog><Dialog>inner</Dialog></Dialog>
    </View>
  );
}
`;

const CLEAN_TSX = `export function Good(props: { active: boolean }) {
  const cleanMulti = \`line one
  without separator\`;
  const cleanPipes = \`\${props.a || props.b}\`;
  const cleanUrl = "https://example.com/path·with·middots";
  const cleanToml = 'profile = "cluster"         # single | cluster';
  return (
    <View>
      <Icon name="settings" />
      <View style={{ width: "100%", height: 12, borderRadius: 4, animationName: "pulse" }} />
      <View style={{ borderLeftWidth: 1, borderLeftColor: color.border }} />
      <View style={{ borderLeftWidth: 1, borderStyle: "dashed", borderColor: color.border }} />
      <BandHead num="4" />
      <Text>Team members</Text>
      <Text>Alpha</Text><Text>Beta</Text>
      <Text>Alpha·Beta</Text>
      <Text>{props.url}</Text>
      <MenuItem><Text style={{ color: color.popoverForeground }}>Copy</Text></MenuItem>
      <Button label="创建团队" />
      <Text style={{ fontWeight: weight.regular }}>One</Text>
      <View style={{ pointerEvents: "none", backgroundImage: "linear-gradient(to top, rgba(0,0,0,1), rgba(0,0,0,0))" }} />
      <If when={props.active}><Dialog>one</Dialog></If>
      <If when={!props.active}><Dialog>two</Dialog></If>
    </View>
  );
}
`;

const BAD_CSS = `.note { border-left: 3px solid #ff0000; }\n.up { text-transform: uppercase; }`;
const CLEAN_CSS = `.note { border-left: 1px solid var(--color-line); }`;

function runSelfTest() {
  const locales = [
    { "approval.submit": "提交", "other.label": "取消" },
    { "approval.submit": "Submit", "other.label": "Cancel" },
  ];
  const bad = scanTs("<self-test-bad>.tsx", BAD_TSX, locales);
  const clean = scanTs("<self-test-clean>.tsx", CLEAN_TSX, locales);
  const cssBad = scanCss("<self-test-bad>.css", BAD_CSS);
  const cssClean = scanCss("<self-test-clean>.css", CLEAN_CSS);
  const localeBad = scanLocale(
    "web/locales/zh-CN.json",
    JSON.stringify({ "identity.accounts.kicker": "04 / 身份 · 账号", ok: "身份 · 账号", "approval.submit": "提交" }, null, 2),
  );
  const problems = [];
  const rules = RULES.map((r) => r.id).filter((id) => id !== "exemption-without-reason");

  const missing = rules.filter(
    (rule) =>
      !bad.findings.some((f) => f.rule === rule) &&
      !cssBad.findings.some((f) => f.rule === rule) &&
      !localeBad.findings.some((f) => f.rule === rule),
  );
  if (missing.length) problems.push(`rules without a bad-fixture hit: ${missing.join(", ")}`);

  // Clean fixture must be silent (fade mask exemption is not a finding).
  if (clean.findings.length) problems.push(`clean TSX fixture reports ${clean.findings.length}: ${clean.findings.map((f) => f.rule).join(", ")}`);
  if (cssClean.findings.length) problems.push(`clean CSS fixture reports ${cssClean.findings.length}`);
  if (!bad.exemptions.some((e) => e.rule === "no-decorative-gradient")) {
    // BAD_TSX's gradient has no pointerEvents:none, so it must be a finding.
  }
  if (!clean.exemptions.some((e) => e.rule === "no-decorative-gradient")) {
    problems.push("a scroll-fade mask was not reported as an exempt fade");
  }
  if (bad.findings.filter((f) => f.rule === "no-flashing-dot").length !== 1) {
    problems.push("the pulsing circle dot fixture did not hit exactly once");
  }
  if (clean.findings.some((f) => f.rule === "no-flashing-dot")) {
    problems.push("a pulsing rounded rect was misread as a flashing dot");
  }
  if (bad.findings.filter((f) => f.rule === "no-mono-in-menu-item").length !== 1) {
    problems.push("the menu-item mono fixture did not hit exactly once");
  }
  if (clean.findings.some((f) => f.rule === "no-mono-in-menu-item")) {
    problems.push("a body-font menu item was misread as mono");
  }
  if (bad.findings.filter((f) => f.rule === "no-generic-submit-button").length !== 3) {
    problems.push("literal + template + t() generic button fixtures did not all hit");
  }
  if (bad.findings.filter((f) => f.rule === "no-nested-modal").length !== 1) {
    problems.push("the nested Dialog fixture did not hit exactly once");
  }
  if (clean.findings.some((f) => f.rule === "no-nested-modal")) {
    problems.push("sibling/conditional dialogs were misread as nested");
  }
  if (!localeBad.findings.some((f) => f.rule === "no-zero-padded-number") || !localeBad.findings.some((f) => f.rule === "no-middot-separator")) {
    problems.push("the locale kicker/middot fixtures did not hit");
  }

  // Inline exemption: reasoned marker passes, reasonless marker fails.
  const reasonedSource =
    `export function Fine() {\n  return <Text>{/* ui-doctrine: allow-no-eyebrow-uppercase a legacy dense label */}<Text style={{ textTransform: "uppercase" }}>X</Text></Text>;\n}\n`;
  const reasonedScan = scanTs("<self-test-reasoned>.tsx", reasonedSource, locales);
  const reasonedExempt = [];
  const reasonedKept = applyExemptions(
    reasonedScan.findings,
    collectAllowMarkers([{ file: "<self-test-reasoned>.tsx", lines: reasonedSource.split("\n") }]),
    reasonedExempt,
  );
  if (reasonedKept.length) problems.push("a reasoned inline exemption did not excuse the finding");
  if (!reasonedExempt.length) problems.push("a reasoned inline exemption was not reported as exempt");
  const reasonlessSource =
    `export function Bad() {\n  {/* ui-doctrine: allow-no-eyebrow-uppercase */}\n  return <Text style={{ textTransform: "uppercase" }}>X</Text>;\n}\n`;
  const reasonlessScan = scanTs("<self-test-reasonless>.tsx", reasonlessSource, locales);
  const reasonlessExempt = [];
  const reasonlessKept = applyExemptions(
    reasonlessScan.findings,
    collectAllowMarkers([{ file: "<self-test-reasonless>.tsx", lines: reasonlessSource.split("\n") }]),
    reasonlessExempt,
  );
  if (!reasonlessKept.some((f) => f.rule === "exemption-without-reason")) {
    problems.push("a reasonless exemption did not fail");
  }

  // Ratchet negative case: baseline covers A; A+B => B is fresh and fails.
  const a = { file: "web/src/a.tsx", rule: "no-middot-separator", fingerprint: "fp-a", line: 10, message: "A" };
  const b = { file: "web/src/b.tsx", rule: "no-eyebrow-uppercase", fingerprint: "fp-b", line: 20, message: "B" };
  const same = ratchet([a], [a]);
  if (same.fresh.length !== 0 || same.resolved.length !== 0) problems.push("ratchet: an unchanged baseline did not pass");
  const added = ratchet([a, b], [a]);
  if (added.fresh.length !== 1 || added.fresh[0].fingerprint !== "fp-b") problems.push("ratchet: a new finding was not fresh");
  if (added.resolved.length !== 0) problems.push("ratchet: adding a finding marked an existing entry resolved");
  // Line independence: same fingerprint on another line is the same entry.
  const moved = ratchet([{ ...a, line: 99 }], [a]);
  if (moved.fresh.length !== 0) problems.push("ratchet: a line number change produced a fresh violation");
  // Removal: a baseline entry missing from current is resolved (not fresh).
  const removed = ratchet([], [a]);
  if (removed.fresh.length !== 0 || removed.resolved.length !== 1) problems.push("ratchet: removing a baseline entry did not report resolved");

  if (problems.length) {
    console.error("ui-doctrine-lint: self-test FAIL");
    for (const problem of problems) console.error(`  ${problem}`);
    return { ok: false, problems };
  }
  return {
    ok: true,
    rules: Object.fromEntries(rules.map((rule) => [rule, bad.findings.some((f) => f.rule === rule) || cssBad.findings.some((f) => f.rule === rule) || localeBad.findings.some((f) => f.rule === rule)])),
    cleanFindings: clean.findings.length,
    cssBad: cssBad.findings.length,
    cssClean: cssClean.findings.length,
    exemptions: bad.exemptions.length + clean.exemptions.length,
  };
}

// ---------------------------------------------------------------------------
// CLI.

function parseArgs(argv) {
  const args = {
    web: DEFAULT_WEB,
    baseline: DEFAULT_BASELINE,
    selfTest: false,
    updateBaseline: false,
    json: false,
    help: false,
  };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--web") {
      const next = argv[++i];
      if (!next) throw new Error("--web needs a directory");
      args.web = path.resolve(next);
    } else if (arg === "--baseline") {
      const next = argv[++i];
      if (!next) throw new Error("--baseline needs a file");
      args.baseline = path.resolve(next);
    } else if (arg === "--self-test") args.selfTest = true;
    else if (arg === "--update-baseline") args.updateBaseline = true;
    else if (arg === "--json") args.json = true;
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
    console.error(`ui-doctrine-lint: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log("usage: node scripts/ui-doctrine-lint.mjs [--web <dir>] [--baseline <file>] [--self-test] [--update-baseline] [--json]");
    return 0;
  }

  let selfOk = true;
  let self = null;
  if (args.selfTest || args.json) {
    self = runSelfTest();
    selfOk = self.ok;
  }
  if (args.selfTest && !args.json) {
    if (!selfOk) return 1;
    console.log(
      `ui-doctrine-lint: self-test PASS — ${RULES.length - 1} rules hit their bad fixture (${self.cleanFindings} clean findings, css ${self.cssBad}/${self.cssClean}), a fade mask is exempt, and the ratchet negative case fails a new hit`,
    );
    if (process.argv.slice(2).every((arg) => arg === "--self-test")) return 0;
  }
  if (!selfOk) {
    console.error(`ui-doctrine-lint: self-test FAIL — ${self.problems.join("; ")}`);
    return 1;
  }

  let scan;
  try {
    scan = scanTree(args.web);
  } catch (error) {
    console.error(`ui-doctrine-lint: ${error.message}`);
    return 2;
  }
  const baseline = loadBaseline(args.baseline);
  const baselineEntries = baseline.entries ?? [];
  const { fresh, resolved } = ratchet(scan.entries, baselineEntries);

  if (args.updateBaseline) {
    writeBaseline(args.baseline, scan.scanned, scan.entries, scan.counts, fresh, resolved);
    if (args.json) {
      console.log(
        JSON.stringify(
          {
            updated: true,
            scanned: scan.scanned,
            total: scan.entries.length,
            byRule: scan.counts,
            added: fresh.length,
            resolved: resolved.length,
            addedEntries: fresh,
            resolvedEntries: resolved,
          },
          null,
          2,
        ),
      );
    } else {
      for (const entry of fresh) console.log(`  + ${entry.file}:${entry.line} [${entry.rule}] ${entry.message}`);
      for (const entry of resolved) console.log(`  - ${entry.file}:${entry.line} [${entry.rule}] ${entry.message}`);
      console.log(`✅ baseline 已更新：${scan.entries.length} 条（+${fresh.length} / -${resolved.length}），扫描 ${scan.scanned} 文件`);
    }
    return 0;
  }

  if (args.json) {
    console.log(
      JSON.stringify(
        {
          selfTest: self,
          scanned: scan.scanned,
          counts: scan.counts,
          baseline: baselineEntries.length,
          fresh: fresh.length,
          resolved: resolved.length,
          freshFindings: fresh,
          exemptions: scan.exemptions,
          findings: scan.entries,
        },
        null,
        2,
      ),
    );
  } else {
    for (const entry of fresh) console.log(`  ❌ ${entry.file}:${entry.line} [${entry.rule}] ${entry.message}`);
    if (resolved.length) console.log(`  ℹ️  已修复 ${resolved.length} 条基线条目，可运行 --update-baseline 收紧`);
    if (!fresh.length) {
      console.log(
        `✅ 0 新增违例（基线 ${baselineEntries.length} 条，扫描 ${scan.scanned} 文件；说明豁免 ${scan.exemptions.length} 条：滚动渐隐/材质/品牌名/DAG 边）`,
      );
    }
  }
  return fresh.length ? 1 : 0;
}

process.exitCode = main();
