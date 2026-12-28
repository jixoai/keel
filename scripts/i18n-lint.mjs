#!/usr/bin/env node
// i18n-lint.mjs — the localization gate (issue #671, change keel-i18n-lint).
//
// The Owner's complaint (2026-12-28) was concrete: the UI still has places
// that exist only in one language — strings hardcoded in Chinese, strings
// hardcoded in English, and catalog keys present in only one locale. This gate
// makes those facts visible and stops the set from growing.
//
// Four checks:
//
//   1. Catalog parity (`web/locales/en.json` vs `zh-CN.json`):
//        catalog-missing-in-en / catalog-missing-in-zh — key set differs
//        catalog-duplicate     — duplicate key in one file (JSON.parse silently
//                                keeps the last value)
//        catalog-empty         — empty or whitespace-only value
//        catalog-placeholder   — `%{name}` parameter set differs between locales
//        catalog-identical     — WARNING: the value is byte-identical in both
//                                languages and still looks like untranslated
//                                English (allowlist-able; never fails the gate)
//
//   2. Literal `t("key")` / `tCount("key", "oneKey", …)` usage:
//        unknown-key           — literal key is missing from a catalog
//        key-field-unknown     — a translation-key field (`labelKey: "…"`,
//                                `descriptionKey: "…"`, …) names a missing key
//      Template/expression keys (`t(\`x.\${k}\`)`, `t(key)`) cannot be checked
//      statically: they are skipped as a counted exemption (listed in the text
//      and JSON output). An explicit `// i18n-lint-dynamic-key <reason>` marker
//      records a reason; an unmarked dynamic call is still counted and listed.
//
//   3. Hardcoded user-visible Chinese:
//        hardcoded-zh — any CJK string literal in product source, except
//                       i18n keys, console log messages and inline-exempted
//                       lines. This is deliberately broad: Chinese in a helper
//                       table, a `store.flash({ text })`, a returned label, a
//                       template segment or a JSX text node is just as
//                       zh-only as a literal prop, and a narrower prop-only
//                       check would miss the string passed to a function that
//                       renders text. CJK stands out from identifiers, URLs and
//                       code, so the rule has very few false positives.
//      Raw JSX text nodes (outside strings) are scanned for CJK too.
//
//   4. Hardcoded user-visible English:
//        hardcoded-en — natural-language English in a text position:
//                       · JSX text nodes
//                       · text-bearing JSX props (label, title, description,
//                         placeholder, accessibilityLabel, hint, error,
//                         closeLabel, confirmLabel, cancelLabel, message,
//                         subtitle, caption, tooltip, alt, detail, summary,
//                         emptyTitle, emptyBody, heading, actionLabel,
//                         emptyLabel, notice, body, helper, helperText,
//                         errorText, okLabel, emptyMessage, emptyDescription,
//                         question, prompt, note, keyHint, searchPlaceholder,
//                         primaryLabel, terminalLabel, text, content)
//                       · object fields with the same names (e.g.
//                         `store.flash({ text: "…" })`, data rows, props)
//                       · literals in a JSX child expression (`{cond ? "…" : …}`)
//                       · string arguments of text-emitting calls (`flash`,
//                         `toast`, `notify`, `copyText`, `new Error`)
//                       · literals inside a label-ish declaration/function
//                         (`*_LABEL`, `*Label`, `*_TEXT`, `*Text`, `*_MESSAGE`,
//                         `*_TITLE`, `*Copy`, `*Hint`, `*Note`, `*Subtitle`,
//                         `*Description`, `*Placeholder`, `*Reason`, `*Prompt`,
//                         `*Words`)
//                       A literal is "natural-language-like" when it contains
//                       a multi-word phrase, sentence punctuation or a
//                       capitalized word; identifiers (camelCase, snake_case,
//                       kebab-case, SCREAMING_CASE), dotted keys, URLs/paths,
//                       percentages, `%{…}` placeholders, CSS values and
//                       markdown/HTML/config/code snippets are structural and
//                       not flagged (snippets are counted as exemptions).
//
// Scan surface (`isProductSurface`): `web/src/**` and `web/App.tsx`, minus
// tests/specs/harnesses/fixtures/evidence/preview hosts, the kit's test-support
// folder (`web/src/ui/kit/test/**`), test helpers (`*-test-helpers.ts`) and the
// vendored upstream library `web/src/open-intelligent/ui/**`. `web/kit/**` (the
// standalone kit gallery app) and `packages/**` are not the product web client.
// `web/src/open-intelligent/catalog/**` is the built-in component demo route:
// it is allowlisted for the hardcoded-string rules in `scripts/i18n-allowlist.json`
// with its reason (upstream demo copy, not localized product chrome).
//
// Exemptions:
//   · Inline `i18n-lint-ignore <reason>` on the violating line or the line
//     above exempts every finding on that line. A marker without a reason is
//     itself a finding (`exemption-without-reason`).
//   · `i18n-lint-dynamic-key <reason>` marks a dynamic `t()` call's reason.
//   · `scripts/i18n-allowlist.json` carries per-entry reasons:
//       { "file": "web/src/…" | "web/src/dir/**" (glob),
//         "rule": "hardcoded-zh" | "hardcoded-en" | "catalog-identical" | …,
//         "match": "<JS regex over the literal text>",   // optional
//         "key": "<catalog key>",                        // optional (warnings)
//         "reason": "…" }
//     Every allowlist and inline exemption is counted and printed.
//
// Baseline ratchet (`scripts/i18n-baseline.json`):
//   Only `hardcoded-zh` / `hardcoded-en` findings are baselined; catalog
//   parity, unknown keys and exemption errors are NEVER baselined and always
//   fail. Entries are `[fingerprint, detail]` pairs; the fingerprint is
//   rule|file|sha1(normalized literal)[0..12] (no line number, so moving code
//   keeps an entry; identical literals in one file get `-2`, `-3` ordinals in
//   source order). Any fingerprint not in the baseline is `fresh` and fails
//   exit 1. `--update-baseline` rewrites the baseline and prints +/- entries.
//   The baseline also records `maxViolations` = entries.length. `--max-violations
//   N` may tighten the bound but REFUSES to raise it above the checked-in
//   `maxViolations` (exit 2): raising the ratchet requires a visible
//   `--update-baseline` diff.
//
// Usage (cwd-independent):
//   node <repo>/scripts/i18n-lint.mjs --self-test
//   node <repo>/scripts/i18n-lint.mjs --web <repo>/web
//   node <repo>/scripts/i18n-lint.mjs --self-test --web <repo>/web
//   node <repo>/scripts/i18n-lint.mjs --update-baseline [--web <dir>]
//   node <repo>/scripts/i18n-lint.mjs --max-violations <N> [--web <dir>]
//   node <repo>/scripts/i18n-lint.mjs --json [--web <dir>]
//
// Exit codes: 0 clean / self-test pass, 1 violations or self-test failure,
// 2 usage/setup error.
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_WEB = path.resolve(HERE, "../web");
const DEFAULT_BASELINE = path.resolve(HERE, "i18n-baseline.json");
const DEFAULT_ALLOWLIST = path.resolve(HERE, "i18n-allowlist.json");

const SKIP_DIRS = new Set(["node_modules", ".git", ".nsh", "dist", "__tests__", "test", "tests", "fixtures"]);

const CATALOGS = { en: "web/locales/en.json", zh: "web/locales/zh-CN.json" };

/** CJK ideographs: the characters a Chinese sentence is made of. CJK-only
 * punctuation (，。、：；！？「」…) is excluded from the hardcoded-zh rule on its
 * own: a punctuation-only literal is a join/split separator (`join("、")`, a
 * closing-punctuation wrap table), not zh-only copy. */
const CJK = /[\u3400-\u4dbf\u4e00-\u9fff]/;

const RULES = [
  { id: "catalog-missing-in-en", reason: "key exists in en or zh-CN only", baselined: false },
  { id: "catalog-missing-in-zh", reason: "key exists in en or zh-CN only", baselined: false },
  { id: "catalog-duplicate", reason: "duplicate key in a catalog", baselined: false },
  { id: "catalog-empty", reason: "empty translation value", baselined: false },
  { id: "catalog-placeholder", reason: "%{name} placeholder set differs between locales", baselined: false },
  { id: "catalog-invalid", reason: "catalog is not valid JSON / not a string map", baselined: false },
  { id: "catalog-identical", reason: "identical value in both locales (warning)", baselined: false },
  { id: "unknown-key", reason: "literal t()/tCount() key missing from a catalog", baselined: false },
  { id: "key-field-unknown", reason: "translation key field names a missing key", baselined: false },
  { id: "hardcoded-zh", reason: "hardcoded Chinese literal in product source", baselined: true },
  { id: "hardcoded-en", reason: "hardcoded English literal in a text position", baselined: true },
  { id: "exemption-without-reason", reason: "exemption marker needs a reason", baselined: false },
  { id: "allowlist-entry-without-reason", reason: "allowlist entry needs a reason", baselined: false },
  { id: "allowlist-entry-invalid", reason: "allowlist entry is malformed", baselined: false },
];
const BASELINED_RULES = new Set(RULES.filter((rule) => rule.baselined).map((rule) => rule.id));
const RULE_IDS = new Set(RULES.map((rule) => rule.id));
/** Only hardcoded-zh / hardcoded-en findings are exemptable through inline
 * markers or the allowlist (plus the non-failing catalog-identical warning).
 * Catalog parity, unknown keys and marker errors are never masked. */
const EXEMPTABLE_RULES = new Set([...BASELINED_RULES, "catalog-identical"]);

/** Text-bearing JSX props and object fields. Anything listed here is rendered
 * (or handed to something that renders/hashes it); a literal there is copy. */
const TEXT_PROPS = new Set([
  "label",
  "title",
  "description",
  "placeholder",
  "accessibilityLabel",
  "ariaLabel",
  "hint",
  "error",
  "closeLabel",
  "confirmLabel",
  "cancelLabel",
  "message",
  "subtitle",
  "caption",
  "tooltip",
  "alt",
  "detail",
  "summary",
  "emptyTitle",
  "emptyBody",
  "heading",
  "actionLabel",
  "emptyLabel",
  "notice",
  "body",
  "helper",
  "helperText",
  "errorText",
  "okLabel",
  "emptyMessage",
  "emptyDescription",
  "question",
  "prompt",
  "note",
  "keyHint",
  "searchPlaceholder",
  "primaryLabel",
  "terminalLabel",
  "text",
  "content",
  "fullLabel",
  "shortLabel",
  "tinyLabel",
  "rowLabel",
  "valueLabel",
  "headerTitle",
  "dialogTitle",
  "toast",
]);
const TEXT_ATTRS = TEXT_PROPS;
const TEXT_FIELDS = TEXT_PROPS;

/** Calls whose string arguments are rendered copy (or user-facing errors). */
const TEXT_CALLS = new Set([
  "flash",
  "toast",
  "notify",
  "copyText",
  "announce",
  "showToast",
  "setNotice",
]);

/** Translation-key fields whose literal values must exist in both catalogs. */
const KEY_FIELDS = [
  "labelKey",
  "descriptionKey",
  "groupKey",
  "titleKey",
  "subtitleKey",
  "hintKey",
  "noteKey",
  "messageKey",
  "textKey",
  "emptyKey",
  "promptKey",
  "actionKey",
  "placeholderKey",
  "errorKey",
  "reasonKey",
];

/** Label-ish declaration / function names for the English label-map rule. */
const LABEL_NAME =
  /(?:LABEL|TEXT|MESSAGE|TITLE|COPY|HINT|NOTE|SUBTITLE|DESCRIPTION|PLACEHOLDER|REASON|PROMPT|WORDS|CAPTION)$/i;

const INLINE_IGNORE = /i18n-lint-ignore\b(.*)$/;
const INLINE_DYNAMIC = /i18n-lint-dynamic-key\b(.*)$/;

// ---------------------------------------------------------------------------
// Lexical helpers (adapted from scripts/ui-doctrine-lint.mjs).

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

/** Blank JS comments (preserving line breaks and offsets). Strings, templates
 * and regex literals are left intact. */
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

/** Scan JS string/template/regex literals. Returns the literals (each with
 * static `segments`, template expressions excluded) and `mask` — the source
 * with strings/templates/regex characters blanked (newlines kept) so raw JSX
 * text and code structure remain visible. */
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
      literals.push({ index: start, kind: "template", rawText: source.slice(start + 1, i - 1), segments });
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

// ---------------------------------------------------------------------------
// JSX scanner: elements with attribute value ranges, child text nodes and
// child-expression ranges. Positions are absolute offsets into `source`
// (comments already blanked, lengths unchanged).

function skipStringAt(source, i) {
  const quote = source[i];
  let j = i + 1;
  while (j < source.length) {
    if (source[j] === "\\") {
      j += 2;
      continue;
    }
    if (source[j] === quote) return j + 1;
    if (source[j] === "\n") return j + 1;
    j++;
  }
  return j;
}

function skipTemplateAt(source, i) {
  let j = i + 1;
  while (j < source.length) {
    if (source[j] === "\\") {
      j += 2;
      continue;
    }
    if (source[j] === "`") return j + 1;
    if (source[j] === "$" && source[j + 1] === "{") {
      j = skipBalanced(source, j + 1);
      continue;
    }
    j++;
  }
  return j;
}

function skipRegexAt(source, i) {
  let j = i + 1;
  let inClass = false;
  while (j < source.length) {
    const d = source[j];
    if (d === "\\") {
      j += 2;
      continue;
    }
    if (d === "[") inClass = true;
    else if (d === "]") inClass = false;
    else if (d === "/" && !inClass) return j + 1;
    else if (d === "\n") return j;
    j++;
  }
  return j;
}

/** `source[open]` is `{`; returns the index AFTER its matching `}`. Skips JS
 * strings/templates/comments/regex inside. */
function skipBalanced(source, open) {
  let depth = 0;
  let j = open;
  while (j < source.length) {
    const c = source[j];
    if (c === '"' || c === "'") {
      j = skipStringAt(source, j);
      continue;
    }
    if (c === "`") {
      j = skipTemplateAt(source, j);
      continue;
    }
    if (c === "/" && source[j + 1] === "/") {
      while (j < source.length && source[j] !== "\n") j++;
      continue;
    }
    if (c === "/" && source[j + 1] === "*") {
      j += 2;
      while (j < source.length && !(source[j] === "*" && source[j + 1] === "/")) j++;
      j += 2;
      continue;
    }
    if (c === "/" && source[j + 1] === ">") {
      j += 2;
      continue;
    }
    if (c === "/" && isRegexStart(source, j)) {
      j = skipRegexAt(source, j);
      continue;
    }
    if (c === "{") depth++;
    else if (c === "}") {
      depth--;
      if (depth === 0) return j + 1;
    }
    j++;
  }
  return j;
}

function previousSignificant(source, index) {
  let p = index - 1;
  while (p >= 0 && /\s/.test(source[p])) p--;
  return p;
}

function isJsxPosition(source, index) {
  const p = previousSignificant(source, index);
  if (p < 0) return true;
  const c = source[p];
  if ("=({[,:?&|!;>".includes(c)) return true;
  if (/[A-Za-z0-9_$]/.test(c)) {
    let s = p;
    while (s >= 0 && /[A-Za-z0-9_$]/.test(source[s])) s--;
    const word = source.slice(s + 1, p + 1);
    return /^(return|yield|else|await|case|default|do|throw|new)$/.test(word);
  }
  return false;
}

function isJsxTagAt(source, index) {
  const next = source[index + 1] ?? "";
  if (next === ">") return true;
  if (!/[A-Za-z_$]/.test(next)) return false;
  if (!isJsxPosition(source, index)) return false;
  // TS generic type parameter list: `<T extends X>` / `<T, U>`.
  if (/^<[A-Za-z_$][\w$]*\s*(?:extends\b|,)/.test(source.slice(index, index + 60))) return false;
  return true;
}

function scanJsx(source) {
  const elements = [];
  const textNodes = [];
  const attrRanges = [];
  const childExprRanges = [];
  const pendingRanges = [];
  const scannedStarts = new Set();

  const readName = (at) => {
    let j = at;
    let name = "";
    while (j < source.length && /[A-Za-z0-9_.$]/.test(source[j])) {
      name += source[j];
      j++;
    }
    return { name, next: j };
  };

  const scanAttributes = (start, end, element) => {
    let j = start;
    while (j < end) {
      const c = source[j];
      if (/\s/.test(c) || c === "/") {
        j++;
        continue;
      }
      if (c === "{") {
        const next = skipBalanced(source, j);
        pendingRanges.push({ start: j + 1, end: next - 1 });
        j = next;
        continue;
      }
      let k = j;
      let name = "";
      while (k < end && /[A-Za-z0-9_$:-]/.test(source[k])) {
        name += source[k];
        k++;
      }
      if (!name) {
        j++;
        continue;
      }
      let p = k;
      while (p < end && /\s/.test(source[p])) p++;
      if (source[p] !== "=") {
        j = k;
        continue;
      }
      p++;
      while (p < end && /\s/.test(source[p])) p++;
      if (source[p] === '"' || source[p] === "'") {
        const next = skipStringAt(source, p);
        attrRanges.push({ name, kind: "string", start: p, end: next, element });
        j = next;
        continue;
      }
      if (source[p] === "{") {
        const next = skipBalanced(source, p);
        attrRanges.push({ name, kind: "expr", start: p, end: next, element });
        pendingRanges.push({ start: p + 1, end: next - 1 });
        j = next;
        continue;
      }
      if (source[p] === "`") {
        const next = skipTemplateAt(source, p);
        attrRanges.push({ name, kind: "expr", start: p, end: next, element });
        j = next;
        continue;
      }
      while (j < end && !/\s/.test(source[j])) j++;
    }
  };

  const parseChildren = (parent, stopName, contentStart) => {
    let i = contentStart;
    let textStart = -1;
    const flushText = (end) => {
      if (textStart >= 0 && end > textStart) {
        textNodes.push({ start: textStart, text: source.slice(textStart, end), parent });
      }
      textStart = -1;
    };
    while (i < source.length) {
      const c = source[i];
      if (c === "<") {
        flushText(i);
        if (source[i + 1] === "/") {
          const { name, next } = readName(i + 2);
          let j = next;
          while (j < source.length && source[j] !== ">") j++;
          const closeStart = i;
          i = j + 1;
          if (name === stopName) {
            parent.contentEnd = closeStart;
            parent.closeEnd = i;
            return i;
          }
          continue;
        }
        if (source[i + 1] === ">") {
          const fragment = {
            name: "Fragment",
            start: i,
            parent,
            attrs: [],
            contentStart: i + 2,
            contentEnd: -1,
            closeEnd: -1,
            selfClosing: false,
          };
          elements.push(fragment);
          if (parent) (parent.children ??= []).push(fragment);
          i = parseChildren(fragment, "", i + 2);
          continue;
        }
        if (source[i + 1] === ">" || /[A-Za-z_$]/.test(source[i + 1] ?? "")) {
          if (source[i + 1] === ">") {
            const fragment = {
              name: "Fragment",
              start: i,
              parent,
              attrs: [],
              contentStart: i + 2,
              contentEnd: -1,
              closeEnd: -1,
              selfClosing: false,
            };
            elements.push(fragment);
            parent.children.push(fragment);
            i = parseChildren(fragment, "", i + 2);
            continue;
          }
          i = parseElement(i, parent);
          continue;
        }
        i++;
        continue;
      }
      if (c === "{") {
        flushText(i);
        const open = i;
        const next = skipBalanced(source, i);
        childExprRanges.push({ start: open, end: next, element: parent });
        pendingRanges.push({ start: open + 1, end: next - 1 });
        i = next;
        continue;
      }
      if (textStart < 0) textStart = i;
      i++;
    }
    flushText(i);
    parent.contentEnd = i;
    parent.closeEnd = i;
    return i;
  };

  const parseElement = (start, parent) => {
    let i = start + 1;
    const { name, next } = readName(i);
    i = next;
    const element = {
      name,
      start,
      parent,
      attrs: [],
      contentStart: -1,
      contentEnd: -1,
      closeEnd: -1,
      selfClosing: false,
    };
    elements.push(element);
    if (parent) (parent.children ??= []).push(element);
    // Find tag end and self-closing slash with a brace/paren-aware scan.
    let j = i;
    let brace = 0;
    while (j < source.length) {
      const c = source[j];
      if (c === '"' || c === "'") {
        j = skipStringAt(source, j);
        continue;
      }
      if (c === "`") {
        j = skipTemplateAt(source, j);
        continue;
      }
      if (c === "/" && source[j + 1] === "/") {
        while (j < source.length && source[j] !== "\n") j++;
        continue;
      }
      if (c === "/" && source[j + 1] === "*") {
        j += 2;
        while (j < source.length && !(source[j] === "*" && source[j + 1] === "/")) j++;
        j += 2;
        continue;
      }
      if (c === "{") {
        brace++;
        j++;
        continue;
      }
      if (c === "}") {
        brace--;
        j++;
        continue;
      }
      if (c === ">" && brace === 0) break;
      j++;
    }
    const tagEnd = j;
    const beforeClose = previousSignificant(source, tagEnd);
    element.selfClosing = beforeClose >= i && source[beforeClose] === "/";
    scanAttributes(i, tagEnd, element);
    element.contentStart = tagEnd + 1;
    if (element.selfClosing) {
      element.contentEnd = element.contentStart;
      element.closeEnd = element.contentStart;
      return element.contentStart;
    }
    return parseChildren(element, name, element.contentStart);
  };

  const scanRange = (start, end) => {
    let j = start;
    while (j < end) {
      const c = source[j];
      if (c === '"' || c === "'") {
        j = Math.min(end, skipStringAt(source, j));
        continue;
      }
      if (c === "`") {
        j = Math.min(end, skipTemplateAt(source, j));
        continue;
      }
      if (c === "/" && source[j + 1] === "/") {
        while (j < end && source[j] !== "\n") j++;
        continue;
      }
      if (c === "/" && source[j + 1] === "*") {
        j += 2;
        while (j < end && !(source[j] === "*" && source[j + 1] === "/")) j++;
        j += 2;
        continue;
      }
      if (c === "/" && source[j + 1] !== ">" && isRegexStart(source, j)) {
        j = Math.min(end, skipRegexAt(source, j));
        continue;
      }
      if (c === "<" && isJsxTagAt(source, j)) {
        if (source[j + 1] === ">") {
          const fragment = {
            name: "Fragment",
            start: j,
            parent: null,
            attrs: [],
            contentStart: j + 2,
            contentEnd: -1,
            closeEnd: -1,
            selfClosing: false,
          };
          elements.push(fragment);
          j = parseChildren(fragment, "", j + 2);
          continue;
        }
        const before = j;
        j = parseElement(j, null);
        if (j <= before) j = before + 1;
        continue;
      }
      j++;
    }
  };

  // Top-level scan first, then nested expression ranges (attribute values and
  // JSX child expressions) not already covered by an earlier parse.
  scanRange(0, source.length);
  let guard = 0;
  while (pendingRanges.length && guard++ < 20000) {
    const range = pendingRanges.pop();
    if (range.end <= range.start) continue;
    const key = `${range.start}:${range.end}`;
    if (scannedStarts.has(key)) continue;
    scannedStarts.add(key);
    scanRange(range.start, range.end);
  }
  return { elements, textNodes, attrRanges, childExprRanges };
}

// ---------------------------------------------------------------------------
// Small text helpers.

const normalize = (value) => value.replace(/\s+/g, " ").trim();

const clip = (value, max = 80) => {
  const text = normalize(value);
  return text.length > max ? `${text.slice(0, max - 1)}…` : text;
};

function lineIndex(source) {
  const starts = [0];
  for (let i = 0; i < source.length; i++) {
    if (source[i] === "\n") starts.push(i + 1);
  }
  return (index) => {
    let low = 0;
    let high = starts.length - 1;
    while (low < high) {
      const mid = (low + high + 1) >> 1;
      if (starts[mid] <= index) low = mid;
      else high = mid - 1;
    }
    return { line: low + 1, col: index - starts[low] + 1 };
  };
}

function fingerprint(file, rule, detail) {
  const hash = crypto.createHash("sha1").update(normalize(detail)).digest("hex").slice(0, 12);
  return `${rule}|${file}|${hash}`;
}

/** Deterministic form of a literal's static text: template expressions become
 * `%{}` so `${x}` and `${y}` keep the same fingerprint. */
function staticDetail(literal) {
  if (literal.kind === "quote") return normalize(literal.rawText);
  const staticText = literal.segments.map((segment) => segment.text).join("");
  return normalize(staticText.replace(/\s+/g, " "));
}

function allSegmentText(literal) {
  if (literal.kind === "quote") return literal.rawText;
  return literal.segments.map((segment) => segment.text).join("");
}

/** First segment carrying visible text; position of the finding. */
function activeSegments(literal) {
  if (literal.kind === "quote") return [{ index: literal.index + 1, text: literal.rawText }];
  return literal.segments;
}

/** Natural-language-like English predicate. Structural tokens (identifiers,
 * keys, URLs, paths, CSS, format placeholders, snippets) are rejected. */
function naturalEnglish(text) {
  const v = normalize(text);
  if (!v || v.length < 2) return null;
  if (!/[A-Za-z]/.test(v)) return null;
  if (CJK.test(v)) return null;
  if (/^\s*(?:https?:\/\/|mailto:|#|\/|\.\/|\.\.\/|@)/.test(v)) return null;
  if (/^[A-Z0-9_]+$/.test(v)) return null; // ALLCAPS token
  if (/^[a-z][a-zA-Z0-9]*(?:\.[a-z][a-zA-Z0-9]*)+$/.test(v)) return null; // dotted key
  if (/^[a-z]+(?:-[a-z0-9]+)+$/.test(v)) return null; // kebab id
  if (/^[a-z]+(?:[A-Z][a-z0-9]*)+$/.test(v)) return null; // camelCase
  if (/^[a-z0-9]+(?:_[a-z0-9]+)+$/.test(v)) return null; // snake_case
  if (/^[A-Za-z0-9_$]+\/[A-Za-z0-9_.$/-]+$/.test(v) && !/\s/.test(v)) return null; // MIME/path
  if (/%(?:\{[^}]+\}|[sdif])/.test(v)) return null; // format placeholder
  if (/%\{/.test(v)) return null;
  if (/\b(?:px|rem|em|vh|vw|rgba?|hsla?|var\()\b/i.test(v)) return null; // CSS value
  if (/^\s*[A-Za-z_][\w-]*\s*=\s*\S/.test(v)) return null; // config assignment
  if (/^[a-z][\w.-]*\s*:\s*\S/.test(v) && /^\s*\S/.test(v)) return null; // css/object declaration
  // Structural snippets: HTML/JSX tags, markdown fences/headings, CLI flags.
  if (/<\/?[A-Za-z][^>]*>/.test(v)) return null;
  if (/^#{1,6}\s/.test(v) || v.includes("```")) return null;
  if (/^--[A-Za-z]/.test(v)) return null;
  // SVG path data (icon glyphs) and JSON/config sample payloads.
  if (/^[MmLlHhVvCcSsQqTtAaZz][0-9\s.,-]/.test(v)) return null;
  if (/^\{[\s\S]*\}$/.test(v) && /"[A-Za-z_][\w-]*"\s*:/.test(v)) return null;
  // Dotted key fragments (`board.`) and template-prefix fragments.
  if (/^[a-z][A-Za-z0-9]*(?:\.[A-Za-z0-9]+)*\.$/.test(v)) return null;
  const words = v.split(/\s+/).filter(Boolean);
  const hasLower = words.some((word) => /[a-z]/.test(word));
  if (!hasLower) return null;
  // A word is copy-like when its core (optionally parenthesized, with an
  // internal contraction apostrophe such as Don't / Can't) is a simple token.
  // A parenthesized token must carry a letter: `(optional)` / `(SSO)` are copy,
  // while a bare numeric parenthesized count (`(3 of 5)`) is a placeholder
  // count and keeps the allowlisted demo data unchanged.
  const wordCore = (word) => word.replace(/^[("'‘“]+/, "").replace(/[)"'’”.,;:!?]+$/, "");
  const parenthesized = (word) => /^[("'‘“]/.test(word) || /[)"'’”.,;:!?]+$/.test(word);
  const wordLike = (word) => {
    const core = wordCore(word);
    if (!(core !== "" && /^[A-Za-z0-9_.-]+(?:['’][A-Za-z]+)*$/.test(core))) return false;
    if (parenthesized(word) && !/[A-Za-z]/.test(core)) return false;
    return true;
  };
  if (words.length >= 2) {
    // "1 of 3" / "2 items" / "Save changes (optional)" / "Don't click here"
    // are still copy; identifiers with dots are not.
    if (words.every(wordLike) && words.some((word) => /[A-Za-z]/.test(wordCore(word)))) {
      return "multi-word";
    }
  }
  // A standalone contraction ("Don't") is copy too.
  if (/^[A-Za-z]+['’][A-Za-z]+[.!?]?$/.test(v)) return "contraction";
  if (/[.!?]$/.test(v)) return "sentence punctuation";
  if (/[,;:]/.test(v) && words.length >= 2) return "sentence punctuation";
  if (/^[A-Z][a-z]{2,}$/.test(v)) return "capitalized word";
  if (/^[A-Z][a-z]+(?:[-'][A-Za-z]+)+$/.test(v)) return "capitalized word";
  return null;
}

/** Strings that look like markdown/HTML/config/code snippets: snippet copy in
 * a text prop is exempt from hardcoded-en (still flagged if CJK). */
function isSnippet(text) {
  const v = normalize(text);
  if (/<\/?[A-Za-z][^>]*>/.test(v)) return true;
  if (/^#{1,6}\s/.test(v) || v.includes("```")) return true;
  if (/^\s*[A-Za-z_][\w.-]*\s*=\s*["'\[{]/.test(v)) return true;
  if (/^\s*[A-Za-z_][\w.-]*\s*=\s*\S/.test(v)) return true;
  if (/^\{[\s\S]*\}$/.test(v) && /"[A-Za-z_][\w-]*"\s*:/.test(v)) return true;
  return false;
}

// ---------------------------------------------------------------------------
// Context resolution for string literals.

function enclosingCall(source, mask, index) {
  let brace = 0;
  let bracket = 0;
  let paren = 0;
  for (let p = index - 1; p >= 0; p--) {
    const c = mask[p];
    if (c === ")") paren++;
    else if (c === "]") bracket++;
    else if (c === "}") brace++;
    else if (c === "(") {
      if (paren > 0) {
        paren--;
        continue;
      }
      if (brace > 0 || bracket > 0) continue;
      // Read callee before the paren.
      let q = p - 1;
      while (q >= 0 && /\s/.test(mask[q])) q--;
      let e = q;
      while (q >= 0 && /[A-Za-z0-9_$.]/.test(mask[q])) q--;
      let callee = mask.slice(q + 1, e + 1);
      if (!callee) return null;
      const last = callee.split(".").pop();
      const before = mask.slice(0, q + 1).trimEnd();
      const isNew = /(?:^|[^A-Za-z0-9_$])new$/.test(before);
      return { callee, last, isNew, open: p };
    } else if (c === "[") {
      if (bracket > 0) bracket--;
    } else if (c === "{") {
      if (brace > 0) brace--;
    }
  }
  return null;
}

/** The object property name whose value contains `index`, or null. */
function enclosingProperty(source, mask, index) {
  let brace = 0;
  let bracket = 0;
  let paren = 0;
  let delimiter = -1;
  for (let p = index - 1; p >= 0; p--) {
    const c = mask[p];
    if (c === ")") paren++;
    else if (c === "(") {
      if (paren > 0) paren--;
    } else if (c === "]") bracket++;
    else if (c === "[") {
      if (bracket > 0) bracket--;
    } else if (c === "}") brace++;
    else if (c === "{") {
      if (brace > 0) {
        brace--;
        continue;
      }
      if (bracket > 0 || paren > 0) continue;
      delimiter = p;
      break;
    } else if (c === "," && brace === 0 && bracket === 0 && paren === 0) {
      delimiter = p;
      break;
    } else if (c === ";" && brace === 0 && bracket === 0 && paren === 0) {
      return null;
    }
  }
  if (delimiter < 0) return null;
  const segment = source.slice(delimiter + 1, index);
  const match = /^\s*(?:(?:([A-Za-z_$][\w$]*))|"([^"]+)"|'([^']+)')\s*:/.exec(segment);
  if (!match) return null;
  return match[1] ?? match[2] ?? match[3];
}

/** Label-ish declaration / function ranges in a file: `const X_LABEL = …`,
 * `const cardStatusLabel = …`, `function runStatusLabel() { … }`. */
function collectLabelRanges(source, mask) {
  const ranges = [];
  const addNamed = (name, initializerStart) => {
    if (!LABEL_NAME.test(name)) return;
    let p = initializerStart;
    while (p < mask.length && /\s/.test(mask[p])) p++;
    if (mask.slice(p, p + 8) === "function") {
      while (p < mask.length && mask[p] !== "(") p++;
      p++;
      let depth = 1;
      while (p < mask.length && depth > 0) {
        if (mask[p] === "(") depth++;
        else if (mask[p] === ")") depth--;
        p++;
      }
      while (p < mask.length && mask[p] !== "{") p++;
      if (p >= mask.length) return;
      let depthBrace = 0;
      let q = p;
      while (q < mask.length) {
        if (mask[q] === "{") depthBrace++;
        else if (mask[q] === "}") {
          depthBrace--;
          if (depthBrace === 0) {
            ranges.push({ name, start: p, end: q + 1 });
            return;
          }
        }
        q++;
      }
      return;
    }
    if (mask[p] === "{") {
      let depth = 0;
      for (let q = p; q < mask.length; q++) {
        if (mask[q] === "{") depth++;
        else if (mask[q] === "}") {
          depth--;
          if (depth === 0) {
            ranges.push({ name, start: p, end: q + 1 });
            return;
          }
        }
      }
      return;
    }
    if (mask[p] === "[") {
      let depth = 0;
      for (let q = p; q < mask.length; q++) {
        if (mask[q] === "[") depth++;
        else if (mask[q] === "]") {
          depth--;
          if (depth === 0) {
            ranges.push({ name, start: p, end: q + 1 });
            return;
          }
        }
      }
      return;
    }
    // Arrow function: `(x) => …` / `x => …` / `async (x) => …`.
    let q = p;
    while (q < mask.length && mask[q] !== "\n" && mask[q] !== ";" && mask[q] !== "{" && !(mask[q] === "=" && mask[q + 1] === ">")) q++;
    if (mask[q] === "{" || mask[q] === "=") {
      const arrow = mask[q + 1] === ">" ? q + 2 : q;
      let r = arrow;
      while (r < mask.length && /\s/.test(mask[r])) r++;
      if (mask[r] === "{") {
        let depth = 0;
        for (let z = r; z < mask.length; z++) {
          if (mask[z] === "{") depth++;
          else if (mask[z] === "}") {
            depth--;
            if (depth === 0) {
              ranges.push({ name, start: r, end: z + 1 });
              return;
            }
          }
        }
        return;
      }
      // Expression-bodied arrow: to the end of the statement/newline.
      let end = r;
      let depth = 0;
      while (end < mask.length) {
        const c = mask[end];
        if (c === "(" || c === "[" || c === "{") depth++;
        else if (c === ")" || c === "]" || c === "}") {
          if (depth === 0) break;
          depth--;
        } else if (c === "\n" && depth === 0) break;
        else if (c === ";" && depth === 0) break;
        end++;
      }
      ranges.push({ name, start: r, end });
      return;
    }
    // Plain literal/expression initializer to end of line.
    let end = p;
    while (end < mask.length && mask[end] !== "\n" && mask[end] !== ";") end++;
    ranges.push({ name, start: p, end });
  };

  const declRe = /\b(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=;\n]+)?=/g;
  let match;
  while ((match = declRe.exec(mask))) addNamed(match[1], match.index + match[0].length);
  const fnRe = /\b(?:export\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*\(/g;
  while ((match = fnRe.exec(mask))) addNamed(match[1], match.index);
  return ranges;
}

// ---------------------------------------------------------------------------
// Catalog parsing and checks.

function parseCatalog(raw, rel) {
  const findings = [];
  const lineOf = lineIndex(raw);
  const keys = new Map();
  let parsed;
  try {
    parsed = JSON.parse(raw);
  } catch (error) {
    findings.push({
      file: rel,
      rule: "catalog-invalid",
      line: 1,
      col: 1,
      detail: `JSON parse error: ${error.message}`,
      message: `catalog is not valid JSON: ${error.message}`,
      key: "",
    });
    return { findings, keys, values: {} };
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    findings.push({ file: rel, rule: "catalog-invalid", line: 1, col: 1, detail: "not a JSON object", message: "catalog is not a JSON object", key: "" });
    return { findings, keys, values: {} };
  }
  for (const [key, value] of Object.entries(parsed)) {
    if (typeof value !== "string") {
      findings.push({
        file: rel,
        rule: "catalog-invalid",
        line: 1,
        col: 1,
        detail: `${key}: non-string value`,
        message: `catalog value for "${key}" is not a string`,
        key,
      });
    }
  }
  // Top-level key scan for duplicates and source positions.
  let i = 0;
  const skipWs = () => {
    while (i < raw.length && /\s/.test(raw[i])) i++;
  };
  const readJsonString = () => {
    if (raw[i] !== '"') return null;
    let j = i + 1;
    while (j < raw.length) {
      if (raw[j] === "\\") {
        j += 2;
        continue;
      }
      if (raw[j] === '"') {
        const token = raw.slice(i, j + 1);
        const start = i;
        i = j + 1;
        try {
          return { value: JSON.parse(token), index: start };
        } catch {
          return { value: null, index: start };
        }
      }
      j++;
    }
    return null;
  };
  const skipJsonValue = () => {
    let depth = 0;
    while (i < raw.length) {
      const c = raw[i];
      if (c === '"') {
        readJsonString();
        continue;
      }
      if (c === "{" || c === "[") {
        depth++;
        i++;
        continue;
      }
      if (c === "}" || c === "]") {
        if (depth === 0) return;
        depth--;
        i++;
        continue;
      }
      if (c === "," && depth === 0) return;
      i++;
    }
  };
  skipWs();
  if (raw[i] === "{") i++;
  while (i < raw.length) {
    skipWs();
    if (raw[i] === "}" || i >= raw.length) break;
    const keyStart = i;
    const token = readJsonString();
    if (!token) break;
    skipWs();
    if (raw[i] === ":") i++;
    const pos = lineOf(keyStart);
    const key = token.value;
    if (keys.has(key)) {
      findings.push({
        file: rel,
        rule: "catalog-duplicate",
        line: pos.line,
        col: pos.col,
        detail: `duplicate key "${key}"`,
        message: `duplicate key "${key}" (first at ${keys.get(key).line}:${keys.get(key).col}; JSON.parse keeps the last value)`,
        key,
      });
      keys.get(key).duplicate = true;
    } else {
      keys.set(key, { line: pos.line, col: pos.col });
    }
    skipJsonValue();
    skipWs();
    if (raw[i] === ",") i++;
    else if (raw[i] === "}") break;
    else if (i >= raw.length) break;
  }
  return { findings, keys, values: parsed };
}

function placeholderSet(value) {
  return [...String(value).matchAll(/%\{([^}]+)\}/g)].map((match) => match[1]).sort();
}

function checkCatalogs(enRaw, zhRaw, enRel = CATALOGS.en, zhRel = CATALOGS.zh) {
  const findings = [];
  const warnings = [];
  const en = parseCatalog(enRaw, enRel);
  const zh = parseCatalog(zhRaw, zhRel);
  findings.push(...en.findings, ...zh.findings);
  if (en.findings.some((f) => f.rule === "catalog-invalid") || zh.findings.some((f) => f.rule === "catalog-invalid")) {
    return { findings, warnings, en, zh };
  }
  const enKeys = en.keys;
  const zhKeys = zh.keys;
  for (const key of enKeys.keys()) {
    if (!zhKeys.has(key)) {
      const pos = enKeys.get(key);
      findings.push({
        file: enRel,
        rule: "catalog-missing-in-zh",
        line: pos.line,
        col: pos.col,
        detail: `key "${key}" missing in zh-CN`,
        message: `key "${key}" exists in en.json but not zh-CN.json`,
        key,
      });
    }
  }
  for (const key of zhKeys.keys()) {
    if (!enKeys.has(key)) {
      const pos = zhKeys.get(key);
      findings.push({
        file: zhRel,
        rule: "catalog-missing-in-en",
        line: pos.line,
        col: pos.col,
        detail: `key "${key}" missing in en`,
        message: `key "${key}" exists in zh-CN.json but not en.json`,
        key,
      });
    }
  }
  for (const [key, value] of Object.entries(en.values)) {
    if (typeof value !== "string") continue;
    const zhValue = zh.values[key];
    const pos = enKeys.get(key) ?? { line: 1, col: 1 };
    if (value.trim() === "") {
      findings.push({
        file: enRel,
        rule: "catalog-empty",
        line: pos.line,
        col: pos.col,
        detail: `empty value for "${key}" (en)`,
        message: `empty en.json value for "${key}"`,
        key,
      });
    }
    if (typeof zhValue === "string") {
      if (zhValue.trim() === "") {
        const zpos = zhKeys.get(key) ?? { line: 1, col: 1 };
        findings.push({
          file: zhRel,
          rule: "catalog-empty",
          line: zpos.line,
          col: zpos.col,
          detail: `empty value for "${key}" (zh-CN)`,
          message: `empty zh-CN.json value for "${key}"`,
          key,
        });
      }
      const enPh = placeholderSet(value);
      const zhPh = placeholderSet(zhValue);
      if (enPh.join("\u0000") !== zhPh.join("\u0000")) {
        findings.push({
          file: enRel,
          rule: "catalog-placeholder",
          line: pos.line,
          col: pos.col,
          detail: `placeholders differ for "${key}"`,
          message: `placeholder set differs for "${key}": en={${enPh.join(",")}} zh={${zhPh.join(",")}}`,
          key,
        });
      }
      if (value === zhValue) {
        const textual = value.replace(/%\{[^}]+\}/g, "").replace(/[^A-Za-z]+/g, "");
        if (/[A-Za-z]{2,}/.test(textual) && !CJK.test(value)) {
          warnings.push({
            file: enRel,
            rule: "catalog-identical",
            line: pos.line,
            col: pos.col,
            detail: value,
            message: `identical value in en/zh-CN for "${key}": "${clip(value, 60)}"`,
            key,
          });
        }
      }
    }
  }
  return { findings, warnings, en, zh };
}

// ---------------------------------------------------------------------------
// Source scanning.

function scanSourceFile(rel, raw, catalog) {
  const findings = [];
  const exemptions = [];
  const dynamicCalls = [];
  const stripped = stripComments(raw);
  const { literals, mask } = scanJsLiterals(stripped);
  const lineOf = lineIndex(stripped);
  const inCatalog = (key) => catalog.has(key);
  const pushFinding = (rule, index, detail, message, extra = {}) => {
    const pos = lineOf(index);
    findings.push({
      file: rel,
      rule,
      line: pos.line,
      col: pos.col,
      detail: normalize(detail),
      message,
      ...extra,
    });
  };
  const isTsx = /\.(?:tsx|jsx)$/.test(rel);
  const jsx = isTsx ? scanJsx(stripped) : { elements: [], textNodes: [], attrRanges: [], childExprRanges: [] };

  // ---- t() / tCount() calls and key literals.
  const keyLiteralIndexes = new Set();
  const readStringToken = (source, at) => {
    const quote = source[at];
    if (quote !== '"' && quote !== "'") return null;
    let j = at + 1;
    let value = "";
    while (j < source.length) {
      if (source[j] === "\\") {
        value += source.slice(j, j + 2);
        j += 2;
        continue;
      }
      if (source[j] === quote) return { value, end: j + 1, index: at };
      if (source[j] === "\n") return null;
      value += source[j];
      j++;
    }
    return null;
  };
  const callRe = /(?<![.\w$])(t|tCount)\s*\(/g;
  let callMatch;
  while ((callMatch = callRe.exec(mask))) {
    const callee = callMatch[1];
    const open = callMatch.index + callMatch[0].length - 1;
    let p = open + 1;
    while (p < stripped.length && /\s/.test(stripped[p])) p++;
    const pos = lineOf(callMatch.index);
    const firstChar = stripped[p];
    let dynamic = false;
    if (firstChar === '"' || firstChar === "'") {
      const token = readStringToken(stripped, p);
      if (token) {
        keyLiteralIndexes.add(token.index);
        if (!inCatalog(token.value)) {
          pushFinding(
            "unknown-key",
            token.index,
            `${callee}("${token.value}")`,
            `${callee}() key "${token.value}" is missing from the catalogs`,
            { key: token.value, sourceCallee: callee },
          );
        }
        if (callee === "tCount") {
          let q = token.end;
          while (q < stripped.length && /\s/.test(stripped[q])) q++;
          if (stripped[q] === ",") {
            q++;
            while (q < stripped.length && /\s/.test(stripped[q])) q++;
            if (stripped[q] === '"' || stripped[q] === "'") {
              const one = readStringToken(stripped, q);
              if (one) {
                keyLiteralIndexes.add(one.index);
                if (!inCatalog(one.value)) {
                  pushFinding(
                    "unknown-key",
                    one.index,
                    `tCount(oneKey "${one.value}")`,
                    `tCount() one-key "${one.value}" is missing from the catalogs`,
                    { key: one.value, sourceCallee: callee },
                  );
                }
              }
            } else if (stripped[q] !== ")" && stripped[q] !== ",") {
              dynamic = true;
            }
          }
        }
      } else {
        dynamic = true;
      }
    } else if (firstChar === "`") {
      // Static template literal without `${}` is a literal key.
      let j = p + 1;
      let hasExpr = false;
      let value = "";
      while (j < stripped.length && stripped[j] !== "`") {
        if (stripped[j] === "\\") {
          value += stripped.slice(j, j + 2);
          j += 2;
          continue;
        }
        if (stripped[j] === "$" && stripped[j + 1] === "{") {
          hasExpr = true;
          break;
        }
        value += stripped[j];
        j++;
      }
      if (!hasExpr && stripped[j] === "`") {
        keyLiteralIndexes.add(p);
        if (!inCatalog(value)) {
          pushFinding("unknown-key", p, `${callee}(\`${value}\`)`, `${callee}() key "${value}" is missing from the catalogs`, {
            key: value,
            sourceCallee: callee,
          });
        }
      } else {
        keyLiteralIndexes.add(p);
        dynamic = true;
      }
    } else if (firstChar !== ")" && firstChar !== ",") {
      dynamic = true;
    }
    if (dynamic) {
      dynamicCalls.push({
        file: rel,
        line: pos.line,
        col: pos.col,
        callee,
        snippet: clip(stripped.slice(callMatch.index, Math.min(stripped.length, callMatch.index + 80)), 80),
      });
    }
  }

  // ---- Key-field literals (`labelKey: "settings.nav.…"`).
  {
    const keyFieldRe = new RegExp(`\\b(${KEY_FIELDS.join("|")})\\s*:`, "g");
    let kf;
    while ((kf = keyFieldRe.exec(mask))) {
      const field = kf[1];
      let quoteAt = kf.index + kf[0].length;
      while (quoteAt < stripped.length && /\s/.test(stripped[quoteAt])) quoteAt++;
      if (stripped[quoteAt] !== '"' && stripped[quoteAt] !== "'") continue;
      const token = readStringToken(stripped, quoteAt);
      if (!token) continue;
      keyLiteralIndexes.add(token.index);
      if (token.value === "") continue;
      if (!inCatalog(token.value)) {
        pushFinding(
          "key-field-unknown",
          token.index,
          `${field}: "${token.value}"`,
          `translation key field ${field} names "${token.value}", which is missing from the catalogs`,
          { key: token.value, field },
        );
      }
    }
  }

  // ---- Context helpers for a literal position.
  const attrFor = (index) => {
    let best = null;
    for (const range of jsx.attrRanges) {
      if (index >= range.start && index < range.end) {
        if (!best || range.end - range.start < best.end - best.start) best = range;
      }
    }
    return best;
  };
  const inChildExpr = (index) => jsx.childExprRanges.some((range) => index >= range.start && index < range.end);
  const labelRanges = collectLabelRanges(stripped, mask);
  const labelFor = (index) => {
    for (const range of labelRanges) if (index >= range.start && index < range.end) return range;
    return null;
  };

  const describeContext = ({ attr, prop, call, childExpr, label }) => {
    if (attr) return `<${attr.element?.name || "JSX"} ${attr.name}=…>`;
    if (prop) return `property "${prop}"`;
    if (call) return `${call.isNew ? "new " : ""}${call.callee}()`;
    if (childExpr) return "JSX child expression";
    if (label) return `label map ${label.name}`;
    return "string literal";
  };

  // ---- Literal scanning for hardcoded strings.
  for (const literal of literals) {
    if (keyLiteralIndexes.has(literal.index)) continue;
    const segments = activeSegments(literal);
    if (!segments.length) continue;
    const fullStatic = staticDetail(literal);
    if (!fullStatic) continue;
    const call = enclosingCall(stripped, mask, literal.index);
    const isConsole = call && /^(?:console|logger)$/.test(call.callee.split(".")[0] ?? "") &&
      /^(?:log|warn|error|debug|info|dir|table|trace)$/.test(call.last);
    if (isConsole) {
      if (CJK.test(fullStatic) || naturalEnglish(fullStatic)) {
        const pos = lineOf(segments[0].index);
        exemptions.push({
          file: rel,
          rule: "hardcoded-zh",
          line: pos.line,
          col: pos.col,
          reason: "console log message: developer log, not rendered UI copy",
          detail: clip(fullStatic, 80),
          kind: "structural",
        });
      }
      continue;
    }
    const attr = attrFor(literal.index);
    const prop = attr ? null : enclosingProperty(stripped, mask, literal.index);
    const childExpr = !attr && inChildExpr(literal.index);
    const label = !attr && !prop && !childExpr ? labelFor(literal.index) : null;
    const ctx = { attr, prop, call, childExpr, label };

    // CJK: every literal outside i18n keys and console logs is a violation.
    let hasCjk = false;
    let firstCjkIndex = -1;
    for (const segment of segments) {
      if (CJK.test(segment.text)) {
        hasCjk = true;
        if (firstCjkIndex < 0) {
          const offset = segment.text.search(CJK);
          firstCjkIndex = segment.index + Math.max(0, offset);
        }
      }
    }
    if (hasCjk) {
      const posSource = firstCjkIndex >= 0 ? firstCjkIndex : segments[0].index;
      const detail = fullStatic;
      pushFinding(
        "hardcoded-zh",
        posSource,
        detail,
        `hardcoded Chinese literal in ${describeContext(ctx)}: "${clip(detail, 60)}"`,
        { context: describeContext(ctx) },
      );
      continue;
    }

    // English: only in a text position and only natural-language-like.
    const isTextPos =
      (attr && TEXT_ATTRS.has(attr.name)) ||
      (prop && TEXT_FIELDS.has(prop)) ||
      childExpr ||
      Boolean(label) ||
      (call && TEXT_CALLS.has(call.last));
    if (!isTextPos) continue;
    if (!naturalEnglish(fullStatic)) {
      continue;
    }
    if (isSnippet(fullStatic)) {
      const pos = lineOf(segments[0].index);
      exemptions.push({
        file: rel,
        rule: "hardcoded-en",
        line: pos.line,
        col: pos.col,
        reason: "markdown/HTML/config/code snippet in a text position (structural exemption)",
        detail: clip(fullStatic, 80),
        kind: "structural",
      });
      continue;
    }
    const firstLetter = segments.find((segment) => /[A-Za-z]/.test(segment.text));
    const anchor = firstLetter ? firstLetter.index : segments[0].index;
    pushFinding(
      "hardcoded-en",
      anchor,
      fullStatic,
      `hardcoded English literal in ${describeContext(ctx)}: "${clip(fullStatic, 60)}"`,
      { context: describeContext(ctx) },
    );
  }

  // ---- Raw JSX text nodes.
  for (const node of jsx.textNodes) {
    const text = normalize(node.text);
    if (!text) continue;
    const firstVisible = node.text.search(/\S/);
    const index = node.start + Math.max(0, firstVisible);
    if (CJK.test(text)) {
      pushFinding("hardcoded-zh", index, text, `hardcoded Chinese JSX text: "${clip(text, 60)}"`, { context: "JSX text" });
      continue;
    }
    if (!naturalEnglish(text)) continue;
    if (isSnippet(text)) {
      const pos = lineOf(index);
      exemptions.push({
        file: rel,
        rule: "hardcoded-en",
        line: pos.line,
        col: pos.col,
        reason: "markdown/HTML/config/code snippet in JSX text (structural exemption)",
        detail: clip(text, 80),
        kind: "structural",
      });
      continue;
    }
    pushFinding("hardcoded-en", index, text, `hardcoded English JSX text: "${clip(text, 60)}"`, { context: "JSX text" });
  }

  return { findings, exemptions, dynamicCalls };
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
    } else if (/\.(?:tsx|ts)$/.test(entry.name)) {
      files.push(full);
    }
  }
  return files;
}

/** Product source predicate on a repo-relative POSIX path (`web/...`). */
function isProductSurface(rel) {
  if (!/\.(?:tsx|ts)$/.test(rel)) return false;
  if (/\.(?:test|spec|fixture)\.(?:tsx|ts)$/.test(rel)) return false;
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
  if (/^web\/src\/ui\/kit\/test(?:\/|$)/.test(rel)) return false;
  if (/(?:^|\/)[^/]*test-helpers\.ts$/.test(rel)) return false;
  if (/^web\/kit\/preview(?:\/|$)/.test(rel)) return false;
  if (/^web\/kit\/(?:ComponentsPreview\.tsx|App\.tsx)$/.test(rel)) return false;
  if (/^web\/kit\/[^/]*\.generated\.[^/]+$/.test(rel)) return false;
  if (/^web\/src\/open-intelligent\/ui(?:\/|$)/.test(rel)) return false;
  return /^web\/src\//.test(rel) || rel === "web/App.tsx";
}

function globToRegExp(glob) {
  let re = "";
  for (let i = 0; i < glob.length; i++) {
    const c = glob[i];
    if (c === "*") {
      if (glob[i + 1] === "*") {
        re += ".*";
        i++;
      } else {
        re += "[^/]*";
      }
    } else if (c === "?") {
      re += "[^/]";
    } else {
      re += c.replace(/[.+^${}()|[\]\\]/g, "\\$&");
    }
  }
  return new RegExp(`^${re}$`);
}

// ---------------------------------------------------------------------------
// Exemption markers and allowlist.

function collectMarkers(rawLines) {
  const markers = [];
  for (let index = 0; index < rawLines.length; index++) {
    const line = rawLines[index];
    let m;
    if ((m = INLINE_IGNORE.exec(line))) {
      const reason = m[1].replace(/^[\s:—-]+/, "").replace(/\s*(?:\*\/\}|\*\/|-->)$/, "").trim();
      markers.push({ kind: "ignore", line: index + 1, reason });
    }
    if ((m = INLINE_DYNAMIC.exec(line))) {
      const reason = m[1].replace(/^[\s:—-]+/, "").replace(/\s*(?:\*\/\}|\*\/|-->)$/, "").trim();
      markers.push({ kind: "dynamic", line: index + 1, reason });
    }
  }
  return markers;
}

function applyInlineExemptions(findings, dynamicCalls, markers, rel) {
  const exemptions = [];
  const structural = [];
  for (const marker of markers) {
    if (!marker.reason) {
      structural.push({
        file: rel,
        rule: "exemption-without-reason",
        line: marker.line,
        col: 1,
        detail: `i18n-lint-${marker.kind === "ignore" ? "ignore" : "dynamic-key"} marker without reason`,
        message: `i18n-lint-${marker.kind === "ignore" ? "ignore" : "dynamic-key"} marker on line ${marker.line} needs a reason`,
      });
    }
  }
  const kept = [];
  for (const finding of findings) {
    // Only hardcoded-zh / hardcoded-en are exemptable; catalog parity, unknown
    // keys, marker errors and other structural findings are never masked.
    const marker = BASELINED_RULES.has(finding.rule)
      ? markers.find(
          (m) => m.kind === "ignore" && m.reason && (m.line === finding.line || m.line === finding.line - 1),
        )
      : null;
    if (marker) {
      exemptions.push({
        file: rel,
        rule: finding.rule,
        line: finding.line,
        col: finding.col,
        reason: marker.reason,
        detail: clip(finding.detail, 80),
        kind: "inline",
      });
      continue;
    }
    kept.push(finding);
  }
  const keptDynamic = [];
  for (const call of dynamicCalls) {
    const marker = markers.find(
      (m) => m.kind === "dynamic" && m.reason && (m.line === call.line || m.line === call.line - 1),
    );
    if (marker) {
      exemptions.push({
        file: rel,
        rule: "dynamic-key",
        line: call.line,
        col: call.col,
        reason: marker.reason,
        detail: call.snippet,
        kind: "dynamic-marked",
      });
      continue;
    }
    keptDynamic.push(call);
  }
  return { findings: kept, dynamicCalls: keptDynamic, exemptions, structural };
}

function loadAllowlist(file) {
  if (!fs.existsSync(file)) return { entries: [], problems: [] };
  let parsed;
  try {
    parsed = JSON.parse(fs.readFileSync(file, "utf8"));
  } catch (error) {
    return { entries: [], problems: [`allowlist is not valid JSON: ${error.message}`] };
  }
  const list = Array.isArray(parsed) ? parsed : Array.isArray(parsed?.entries) ? parsed.entries : null;
  if (!list) return { entries: [], problems: ["allowlist must be an array or { entries: [...] }"] };
  const entries = [];
  const problems = [];
  const rel = path.relative(path.dirname(path.dirname(file)), file).split(path.sep).join("/") || path.basename(file);
  list.forEach((entry, index) => {
    if (!entry || typeof entry !== "object") {
      problems.push({ index, reason: "entry is not an object", rel });
      return;
    }
    const problemsFor = [];
    if (typeof entry.reason !== "string" || !entry.reason.trim()) problemsFor.push("missing reason");
    if (typeof entry.file !== "string" || !entry.file.trim()) problemsFor.push("missing file");
    if (typeof entry.rule !== "string" || !entry.rule.trim()) problemsFor.push("missing rule");
    else if (entry.rule !== "*" && !EXEMPTABLE_RULES.has(entry.rule)) problemsFor.push(`rule "${entry.rule}" is not exemptable`);
    if (entry.match !== undefined) {
      if (typeof entry.match !== "string") problemsFor.push("match must be a regex string");
      else {
        try {
          new RegExp(entry.match);
        } catch (error) {
          problemsFor.push(`invalid match regex: ${error.message}`);
        }
      }
    }
    if (problemsFor.length) {
      problems.push({ index, reason: problemsFor.join("; "), rel });
      return;
    }
    entries.push({
      file: entry.file,
      fileRe: globToRegExp(entry.file),
      rule: entry.rule,
      match: entry.match !== undefined ? new RegExp(entry.match) : null,
      key: typeof entry.key === "string" ? entry.key : null,
      reason: entry.reason.trim(),
      index,
    });
  });
  return { entries, problems };
}

function entryMatches(entry, item) {
  if (entry.rule !== "*" && entry.rule !== item.rule) return false;
  if (!entry.fileRe.test(item.file)) return false;
  if (entry.key !== null && entry.key !== item.key) return false;
  if (entry.match !== null && !entry.match.test(item.detail ?? "")) return false;
  return true;
}

// ---------------------------------------------------------------------------
// Full scan orchestration.

function scanTree(webDir, allowlistPath) {
  if (!fs.existsSync(path.join(webDir, "src"))) {
    throw new Error(`no src directory at ${path.join(webDir, "src")} (pass --web <dir>)`);
  }
  const repoRoot = path.dirname(webDir);
  const enPath = path.join(webDir, "locales", "en.json");
  const zhPath = path.join(webDir, "locales", "zh-CN.json");
  if (!fs.existsSync(enPath) || !fs.existsSync(zhPath)) {
    throw new Error(`missing catalogs under ${path.join(webDir, "locales")}`);
  }
  const enRaw = fs.readFileSync(enPath, "utf8");
  const zhRaw = fs.readFileSync(zhPath, "utf8");
  const catalogResult = checkCatalogs(enRaw, zhRaw, "web/locales/en.json", "web/locales/zh-CN.json");
  const catalogKeys = new Set([...catalogResult.en.keys.keys(), ...catalogResult.zh.keys.keys()]);

  const candidates = [];
  if (fs.existsSync(path.join(webDir, "App.tsx"))) candidates.push(path.join(webDir, "App.tsx"));
  candidates.push(...walk(path.join(webDir, "src")));
  const files = candidates
    .map((file) => path.relative(repoRoot, file).split(path.sep).join("/"))
    .filter(isProductSurface)
    .sort();

  const rawFindings = [...catalogResult.findings];
  const rawWarnings = [...catalogResult.warnings];
  const rawExemptions = [];
  const dynamicCalls = [];
  let scanned = 0;
  for (const rel of files) {
    const full = path.join(repoRoot, rel);
    if (!fs.existsSync(full)) continue;
    scanned += 1;
    const raw = fs.readFileSync(full, "utf8");
    const result = scanSourceFile(rel, raw, catalogKeys);
    rawFindings.push(...result.findings);
    rawExemptions.push(...result.exemptions);
    for (const call of result.dynamicCalls) dynamicCalls.push({ ...call, file: rel });
    // Inline markers are read from the raw source (comments intact).
    const markers = collectMarkers(raw.split("\n"));
    if (markers.length) {
      const before = rawFindings.length - result.findings.length;
      const applied = applyInlineExemptions(
        rawFindings.slice(before).filter((f) => f.file === rel),
        result.dynamicCalls,
        markers,
        rel,
      );
      rawFindings.length = before;
      rawFindings.push(...applied.findings, ...applied.structural);
      rawExemptions.push(...applied.exemptions);
      // Replace the dynamic calls of this file with the unmarked ones.
      for (let k = dynamicCalls.length - 1; k >= 0; k--) {
        if (dynamicCalls[k].file === rel) dynamicCalls.splice(k, 1);
      }
      for (const call of applied.dynamicCalls) dynamicCalls.push({ ...call, file: rel });
    }
  }

  const allow = loadAllowlist(allowlistPath);
  const allowFileRel = path.relative(repoRoot, allowlistPath).split(path.sep).join("/");
  for (const problem of allow.problems) {
    rawFindings.push({
      file: allowFileRel,
      rule: typeof problem === "string" ? "allowlist-entry-invalid" : problem.reason === "missing reason" ? "allowlist-entry-without-reason" : "allowlist-entry-invalid",
      line: 1,
      col: 1,
      detail: typeof problem === "string" ? problem : `entry #${problem.index}: ${problem.reason}`,
      message: typeof problem === "string" ? problem : `allowlist entry #${problem.index + 1}: ${problem.reason}`,
    });
  }

  // Allowlist exemptions (findings, warnings, dynamic t() calls).
  const findings = [];
  const exemptions = [...rawExemptions];
  for (const finding of rawFindings) {
    if (finding.rule === "exemption-without-reason" || finding.rule === "allowlist-entry-without-reason" || finding.rule === "allowlist-entry-invalid") {
      findings.push(finding);
      continue;
    }
    const entry = BASELINED_RULES.has(finding.rule)
      ? allow.entries.find((candidate) => entryMatches(candidate, finding))
      : null;
    if (entry) {
      exemptions.push({
        file: finding.file,
        rule: finding.rule,
        line: finding.line,
        col: finding.col,
        reason: entry.reason,
        detail: clip(finding.detail, 80),
        kind: "allowlist",
        allowlistIndex: entry.index,
      });
      continue;
    }
    findings.push(finding);
  }
  const warnings = [];
  for (const warning of rawWarnings) {
    const entry = allow.entries.find((candidate) => entryMatches(candidate, warning));
    if (entry) {
      exemptions.push({
        file: warning.file,
        rule: warning.rule,
        line: warning.line,
        col: warning.col,
        reason: entry.reason,
        detail: clip(warning.detail, 80),
        kind: "allowlist",
        allowlistIndex: entry.index,
      });
      continue;
    }
    warnings.push(warning);
  }
  const dynamicSkipped = [];
  for (const call of dynamicCalls) {
    dynamicSkipped.push(call);
  }

  // Deterministic ordering and duplicate ordinals for baselineable findings.
  const sortKey = (a, b) => (a.file === b.file ? (a.line - b.line || a.col - b.col) : a.file.localeCompare(b.file));
  findings.sort(sortKey);
  warnings.sort(sortKey);
  exemptions.sort((a, b) => `${a.file}:${a.line}`.localeCompare(`${b.file}:${b.line}`));
  const ordered = [...findings];
  const ordinal = new Map();
  const entries = ordered.map((finding) => {
    if (!BASELINED_RULES.has(finding.rule)) return finding;
    const base = fingerprint(finding.file, finding.rule, finding.detail);
    const seen = (ordinal.get(base) ?? 0) + 1;
    ordinal.set(base, seen);
    const fp = seen === 1 ? base : `${base}-${seen}`;
    return { ...finding, fingerprint: fp };
  });

  // Structural findings are everything not baselined; baselineable are the rest.
  const structuralFindings = entries.filter((f) => !BASELINED_RULES.has(f.rule));
  const baselineable = entries.filter((f) => BASELINED_RULES.has(f.rule));
  return {
    repoRoot,
    scanned,
    catalogKeys: { en: catalogResult.en.keys.size, zh: catalogResult.zh.keys.size, union: catalogKeys.size },
    findings: entries,
    structuralFindings,
    baselineable,
    warnings,
    exemptions,
    dynamicCalls: dynamicSkipped,
  };
}

/** Pure scan over in-memory files (self-test). `files` = [{rel, raw}], `enRaw`,
 * `zhRaw` are catalog JSON text. Allowlist entries are pre-validated shape. */
function scanVirtual(files, enRaw, zhRaw, allowEntries = []) {
  const enRel = "web/locales/en.json";
  const zhRel = "web/locales/zh-CN.json";
  const catalogResult = checkCatalogs(enRaw, zhRaw, enRel, zhRel);
  const catalogKeys = new Set([...catalogResult.en.keys.keys(), ...catalogResult.zh.keys.keys()]);
  const rawFindings = [...catalogResult.findings];
  const rawWarnings = [...catalogResult.warnings];
  const rawExemptions = [];
  const dynamicCalls = [];
  for (const file of files) {
    const result = scanSourceFile(file.rel, file.raw, catalogKeys);
    rawFindings.push(...result.findings);
    rawExemptions.push(...result.exemptions);
    const markers = collectMarkers(file.raw.split("\n"));
    if (markers.length) {
      const before = rawFindings.length - result.findings.length;
      const applied = applyInlineExemptions(rawFindings.slice(before), result.dynamicCalls, markers, file.rel);
      rawFindings.length = before;
      rawFindings.push(...applied.findings, ...applied.structural);
      rawExemptions.push(...applied.exemptions);
      for (const call of applied.dynamicCalls) dynamicCalls.push({ ...call, file: file.rel });
    } else {
      for (const call of result.dynamicCalls) dynamicCalls.push({ ...call, file: file.rel });
    }
  }
  const entries = allowEntries.map((entry) => ({
    ...entry,
    fileRe: globToRegExp(entry.file),
    match: entry.match ? new RegExp(entry.match) : null,
    key: entry.key ?? null,
  }));
  const findings = [];
  const exemptions = [...rawExemptions];
  for (const finding of rawFindings) {
    const entry = BASELINED_RULES.has(finding.rule)
      ? entries.find((candidate) => entryMatches(candidate, finding))
      : null;
    if (entry) {
      exemptions.push({
        file: finding.file,
        rule: finding.rule,
        line: finding.line,
        col: finding.col,
        reason: entry.reason,
        detail: clip(finding.detail, 80),
        kind: "allowlist",
      });
      continue;
    }
    findings.push(finding);
  }
  const warnings = [];
  for (const warning of rawWarnings) {
    const entry = entries.find((candidate) => entryMatches(candidate, warning));
    if (entry) {
      exemptions.push({
        file: warning.file,
        rule: warning.rule,
        line: warning.line,
        col: warning.col,
        reason: entry.reason,
        detail: clip(warning.detail, 80),
        kind: "allowlist",
      });
      continue;
    }
    warnings.push(warning);
  }
  const baselineable = [];
  const structuralFindings = [];
  findings.forEach((finding) => {
    if (BASELINED_RULES.has(finding.rule)) baselineable.push(finding);
    else structuralFindings.push(finding);
  });
  return { findings, baselineable, structuralFindings, warnings, exemptions, dynamicCalls };
}

// ---------------------------------------------------------------------------
// Baseline / ratchet.

function loadBaseline(file) {
  if (!fs.existsSync(file)) return { exists: false, entries: [], maxViolations: 0 };
  let parsed;
  try {
    parsed = JSON.parse(fs.readFileSync(file, "utf8"));
  } catch (error) {
    throw new Error(`baseline is not valid JSON: ${error.message}`);
  }
  const rawEntries = Array.isArray(parsed?.entries) ? parsed.entries : null;
  if (!rawEntries) throw new Error("baseline must be an object with an entries array");
  const entries = rawEntries.map((entry, index) => {
    if (Array.isArray(entry) && typeof entry[0] === "string") return { fingerprint: entry[0], detail: typeof entry[1] === "string" ? entry[1] : "" };
    if (entry && typeof entry === "object" && typeof entry.fingerprint === "string") {
      return { fingerprint: entry.fingerprint, detail: typeof entry.detail === "string" ? entry.detail : "" };
    }
    throw new Error(`baseline entry #${index + 1} is malformed`);
  });
  const maxViolations = Number.isInteger(parsed.maxViolations) ? parsed.maxViolations : null;
  if (maxViolations === null) throw new Error("baseline is missing an integer maxViolations");
  if (maxViolations !== entries.length) {
    throw new Error(
      `baseline maxViolations (${maxViolations}) does not match its ${entries.length} entries; rewrite the baseline with --update-baseline instead of editing the bound by hand`,
    );
  }
  return { exists: true, entries, maxViolations };
}

function ratchet(baselineable, baselineEntries) {
  const baseMap = new Map(baselineEntries.map((entry) => [entry.fingerprint, entry]));
  const currentMap = new Map(baselineable.map((finding) => [finding.fingerprint, finding]));
  const fresh = baselineable.filter((finding) => !baseMap.has(finding.fingerprint));
  const baselined = baselineable.filter((finding) => baseMap.has(finding.fingerprint));
  const resolved = baselineEntries.filter((entry) => !currentMap.has(entry.fingerprint));
  return { fresh, baselined, resolved };
}

function writeBaseline(file, scan, baselineEntries) {
  const { fresh, resolved } = ratchet(scan.baselineable, baselineEntries);
  const entries = scan.baselineable.map((finding) => [finding.fingerprint, finding.detail]);
  const counts = {};
  for (const finding of scan.baselineable) counts[finding.rule] = (counts[finding.rule] ?? 0) + 1;
  const next = {
    $comment:
      "i18n lint baseline (issue #671 / change keel-i18n-lint). Only hardcoded-zh/hardcoded-en findings are baselined; catalog parity and unknown-key findings are never baselined. Ratchet only shrinks: a new fingerprint fails, fix and run --update-baseline to tighten. maxViolations equals entries.length and is the ceiling --max-violations cannot raise.",
    generatedAt: new Date().toISOString().slice(0, 10),
    scannedFiles: scan.scanned,
    maxViolations: entries.length,
    counts: { total: entries.length, byRule: Object.fromEntries(Object.entries(counts).sort((a, b) => a[0].localeCompare(b[0]))) },
    entries,
  };
  const { entries: _entries, ...meta } = next;
  const header = JSON.stringify(meta, null, 2).replace(/\n}\s*$/, ",\n");
  const body = entries.map((entry) => `    ${JSON.stringify(entry)}`).join(",\n");
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, `${header}  "entries": [\n${body}\n  ]\n}\n`);
  return { fresh, resolved, total: entries.length };
}

// ---------------------------------------------------------------------------
// Self-test (in-memory fixtures; the CLI-level tests live in
// scripts/i18n-lint.test.mjs).

function runSelfTest() {
  const problems = [];
  const assert = (condition, message) => {
    if (!condition) problems.push(message);
  };
  const catalog = JSON.stringify({
    "common.save": "Save",
    "common.cancel": "Cancel",
    "common.cancelLabel": "取消",
  });
  const catalogZh = JSON.stringify({
    "common.save": "保存",
    "common.cancel": "取消",
    "common.cancelLabel": "取消",
  });

  const badSource = `import { t } from "nsh/i18n";
export function Bad(props: { on: boolean; name: string }) {
  const label = "Save changes";
  const CARD_STATUS_LABEL: Record<string, string> = { open: "待处理" };
  store.flash({ tone: "warn", text: "保存失败" });
  console.warn("调试信息");
  return (
    <View testID="bad-node">
      <Text>保存</Text>
      <Text>Save changes now.</Text>
      <Button label="保存" accessibilityLabel="Save changes" />
      <Empty title={\`No items for \${props.name}\`} description={props.on ? "Check again" : "Try later"} />
    </View>
  );
}
`;
  const cleanSource = `import { t } from "nsh/i18n";
export function Good(props: { on: boolean; name: string }) {
  return (
    <View testID="good-node" style={{ flexDirection: "row", color: "red" }}>
      <Text>{t("common.save")}</Text>
      <Button label={t("common.cancel")} accessibilityLabel={t("common.cancel")} />
      <Text>{"https://example.com/path"}</Text>
      <Text>{props.on ? t("common.save") : t("common.cancel")}</Text>
      <Text>{"openai-chat-completions"}</Text>
    </View>
  );
}
`;
  const scan = (files) => scanVirtual(files, catalog, catalogZh);
  const bad = scan([{ rel: "web/src/screens/bad.tsx", raw: badSource }]);
  const clean = scan([{ rel: "web/src/screens/good.tsx", raw: cleanSource }]);
  const badRules = new Set(bad.findings.map((f) => f.rule));
  assert(badRules.has("hardcoded-zh"), "self-test: hardcoded Chinese JSX/props/object/helper literals did not hit");
  assert(badRules.has("hardcoded-en"), "self-test: hardcoded English sentence/prop label did not hit");
  assert(
    bad.findings.filter((f) => f.rule === "hardcoded-zh").length >= 4,
    "self-test: expected at least 4 hardcoded-zh findings (JSX text, label, object/helper, label map)",
  );
  assert(
    bad.findings.filter((f) => f.rule === "hardcoded-en").length >= 4,
    "self-test: expected at least 4 hardcoded-en findings (JSX text, attribute, template, ternary)",
  );
  assert(clean.findings.length === 0, `self-test: clean fixture reported ${clean.findings.length} findings: ${clean.findings.map((f) => `${f.rule}:${f.detail}`).join(", ")}`);
  assert(
    bad.exemptions.some((e) => e.kind === "structural" && e.reason.includes("console log")),
    "self-test: console log Chinese message was not recorded as a structural exemption",
  );

  // Catalog parity, duplicates, empty values and placeholders.
  const missing = scanVirtual([], JSON.stringify({ "a.one": "One" }), JSON.stringify({ "b.two": "二" }));
  assert(missing.findings.some((f) => f.rule === "catalog-missing-in-zh"), "self-test: key missing in zh-CN did not hit");
  assert(missing.findings.some((f) => f.rule === "catalog-missing-in-en"), "self-test: key missing in en did not hit");
  const dup = scanVirtual([], '{"a.one":"One","a.one":"One again"}', '{"a.one":"一"}');
  assert(dup.findings.some((f) => f.rule === "catalog-duplicate"), "self-test: duplicate key did not hit");
  const empty = scanVirtual([], '{"a.one":""}', '{"a.one":"\\u4e00"}');
  assert(empty.findings.some((f) => f.rule === "catalog-empty"), "self-test: empty value did not hit");
  const ph = scanVirtual([], '{"a.one":"%{n} items"}', '{"a.one":"%{count} 项"}');
  assert(ph.findings.some((f) => f.rule === "catalog-placeholder"), "self-test: placeholder mismatch did not hit");
  const identical = scanVirtual([], '{"a.one":"Save"}', '{"a.one":"Save"}');
  assert(identical.warnings.some((w) => w.rule === "catalog-identical"), "self-test: identical value warning did not hit");

  // Unknown literal keys + dynamic key exemption.
  const keySource = `import { t } from "nsh/i18n";
export const a = () => t("common.missing");
export const b = (k: string) => t(\`common.\${k}\`);
export const c = (k: string) => t(k);
`;
  const keyScan = scan([{ rel: "web/src/screens/keys.ts", raw: keySource }]);
  assert(keyScan.findings.some((f) => f.rule === "unknown-key" && f.key === "common.missing"), "self-test: unknown literal t() key did not hit");
  assert(keyScan.dynamicCalls.length === 2, `self-test: expected 2 dynamic t() calls, got ${keyScan.dynamicCalls.length}`);
  const markedDynamic = scan([
    {
      rel: "web/src/screens/keys.ts",
      raw: `import { t } from "nsh/i18n";
// i18n-lint-dynamic-key catalog prefix shared with the server enum
export const b = (k: string) => t(\`common.\${k}\`);
`,
    },
  ]);
  assert(markedDynamic.dynamicCalls.length === 0, "self-test: marked dynamic key was still counted as skipped");
  assert(
    markedDynamic.exemptions.some((e) => e.kind === "dynamic-marked" && e.reason.includes("server enum")),
    "self-test: marked dynamic key lost its reason",
  );
  const reasonless = scan([
    {
      rel: "web/src/screens/keys.ts",
      raw: `import { t } from "nsh/i18n";
// i18n-lint-ignore
export const a = () => t("common.save");
`,
    },
  ]);
  assert(reasonless.structuralFindings.some((f) => f.rule === "exemption-without-reason"), "self-test: reasonless inline marker did not fail");
  const ignored = scan([
    {
      rel: "web/src/screens/ignored.tsx",
      raw: `export function X() {
  // i18n-lint-ignore brand word kept verbatim
  return <Text>Keel</Text>;
}
`,
    },
  ]);
  assert(ignored.structuralFindings.every((f) => f.rule !== "hardcoded-en"), "self-test: reasoned inline marker did not exempt the finding");
  assert(ignored.exemptions.some((e) => e.kind === "inline" && e.reason.includes("brand word")), "self-test: inline exemption was not counted/printed");

  // Allowlist with reason suppresses; a file-level glob works.
  const allow = scanVirtual(
    [],
    catalog,
    catalogZh,
    [{ file: "web/src/screens/**", rule: "hardcoded-en", reason: "demo route" }],
  );
  assert(allow.findings.every((f) => f.rule !== "hardcoded-en"), "self-test: allowlist glob did not apply");
  const allowedSource = `export function X() {
  return <Text>Save changes</Text>;
}
`;
  const allowed = scanVirtual([{ rel: "web/src/screens/demo.tsx", raw: allowedSource }], catalog, catalogZh, [
    { file: "web/src/screens/**", rule: "hardcoded-en", reason: "demo route" },
  ]);
  assert(allowed.findings.length === 0, "self-test: allowlisted demo source still failed");
  assert(allowed.exemptions.some((e) => e.kind === "allowlist" && e.reason === "demo route"), "self-test: allowlist exemption was not reported");

  // Ratchet negative case.
  const a = { fingerprint: "hardcoded-en|web/src/a.tsx|fp-a", detail: "A" };
  const b = { fingerprint: "hardcoded-en|web/src/b.tsx|fp-b", detail: "B" };
  const same = ratchet([a], [a]);
  assert(same.fresh.length === 0 && same.resolved.length === 0, "self-test: unchanged baseline did not pass");
  const added = ratchet([a, b], [a]);
  assert(added.fresh.length === 1 && added.fresh[0].fingerprint === b.fingerprint, "self-test: a new finding was not fresh");
  const removed = ratchet([], [a]);
  assert(removed.resolved.length === 1, "self-test: a removed base entry was not reported resolved");

  if (problems.length) {
    console.error("i18n-lint: self-test FAIL");
    for (const problem of problems) console.error(`  ${problem}`);
    return { ok: false, problems };
  }
  return { ok: true, problems: [] };
}

// ---------------------------------------------------------------------------
// CLI.

function parseArgs(argv) {
  const args = {
    web: DEFAULT_WEB,
    baseline: DEFAULT_BASELINE,
    baselineExplicit: false,
    allowlist: DEFAULT_ALLOWLIST,
    allowlistExplicit: false,
    selfTest: false,
    updateBaseline: false,
    json: false,
    maxViolations: null,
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
      args.baselineExplicit = true;
    } else if (arg === "--allowlist") {
      const next = argv[++i];
      if (!next) throw new Error("--allowlist needs a file");
      args.allowlist = path.resolve(next);
      args.allowlistExplicit = true;
    } else if (arg === "--max-violations") {
      const next = argv[++i];
      const parsed = Number(next);
      if (!next || !Number.isInteger(parsed) || parsed < 0) throw new Error("--max-violations needs a non-negative integer");
      args.maxViolations = parsed;
    } else if (arg === "--self-test") args.selfTest = true;
    else if (arg === "--update-baseline") args.updateBaseline = true;
    else if (arg === "--json") args.json = true;
    else if (arg === "--help" || arg === "-h") args.help = true;
    else throw new Error(`unknown argument: ${arg}`);
  }
  // The baseline and allowlist belong to the tree being scanned: a --web
  // pointing at another checkout must never read or rewrite this script's
  // default baseline. With no --web (DEFAULT_WEB) the derived path is the
  // repo's own scripts/ directory.
  const webRoot = path.dirname(args.web);
  if (!args.baselineExplicit) args.baseline = path.join(webRoot, "scripts", "i18n-baseline.json");
  if (!args.allowlistExplicit) args.allowlist = path.join(webRoot, "scripts", "i18n-allowlist.json");
  return args;
}

function printFinding(finding) {
  const where = `${finding.file}:${finding.line}:${finding.col ?? 1}`;
  console.log(`  ❌ ${where} [${finding.rule}] ${finding.message}`);
}

function main() {
  let args;
  try {
    args = parseArgs(process.argv.slice(2));
  } catch (error) {
    console.error(`i18n-lint: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log(
      "usage: node scripts/i18n-lint.mjs [--web <dir>] [--baseline <file>] [--allowlist <file>] [--self-test] [--update-baseline] [--max-violations <N>] [--json]",
    );
    return 0;
  }

  let self = null;
  if (args.selfTest) {
    self = runSelfTest();
    if (!args.json) {
      if (!self.ok) {
        console.error(`i18n-lint: self-test FAIL — ${self.problems.join("; ")}`);
        return 1;
      }
      console.log("i18n-lint: self-test PASS — catalog parity, unknown keys, hardcoded zh/en, exemptions, allowlist and ratchet negative cases all hit");
      if (process.argv.slice(2).every((arg) => arg === "--self-test")) return 0;
    } else if (!self.ok) {
      return 1;
    }
  }

  let scan;
  let baseline;
  try {
    scan = scanTree(args.web, args.allowlist);
    baseline = loadBaseline(args.baseline);
  } catch (error) {
    console.error(`i18n-lint: ${error.message}`);
    return 2;
  }
  if (args.maxViolations !== null) {
    if (!baseline.exists || baseline.maxViolations === null) {
      console.error("i18n-lint: --max-violations requires a checked-in baseline with maxViolations");
      return 2;
    }
    if (args.maxViolations > baseline.maxViolations) {
      console.error(
        `i18n-lint: refusing to raise the ratchet: --max-violations ${args.maxViolations} exceeds checked-in maxViolations ${baseline.maxViolations} (update the baseline in a reviewed diff instead)`,
      );
      return 2;
    }
  }

  const baselineEntries = baseline.entries;
  const { fresh, baselined, resolved } = ratchet(scan.baselineable, baselineEntries);
  const structural = scan.structuralFindings;

  if (args.updateBaseline) {
    if (structural.length) {
      for (const finding of structural) printFinding(finding);
      console.error(`i18n-lint: ${structural.length} non-baselineable finding(s) — fix them; the baseline only covers hardcoded-zh/hardcoded-en`);
    }
    const written = writeBaseline(args.baseline, scan, baselineEntries);
    if (args.json) {
      console.log(
        JSON.stringify(
          {
            updated: true,
            scanned: scan.scanned,
            total: written.total,
            maxViolations: written.total,
            added: written.fresh.length,
            resolved: written.resolved.length,
            addedEntries: written.fresh,
            resolvedEntries: written.resolved,
            structural: structural.length,
          },
          null,
          2,
        ),
      );
    } else {
      for (const entry of written.fresh) console.log(`  + ${entry.file}:${entry.line}:${entry.col} [${entry.rule}] ${entry.message}`);
      for (const entry of written.resolved) console.log(`  - ${entry.fingerprint} (${clip(entry.detail, 60)})`);
      console.log(
        `✅ baseline updated: ${written.total} entries (maxViolations ${written.total}; +${written.fresh.length} / -${written.resolved.length}), scanned ${scan.scanned} files`,
      );
    }
    return structural.length ? 1 : 0;
  }

  const total = scan.baselineable.length;
  const failCount = structural.length + fresh.length;
  const allowlistExemptions = scan.exemptions.filter((e) => e.kind === "allowlist");
  const inlineExemptions = scan.exemptions.filter((e) => e.kind === "inline");
  const dynamicMarked = scan.exemptions.filter((e) => e.kind === "dynamic-marked");
  const structuralExemptions = scan.exemptions.filter((e) => e.kind === "structural");

  if (args.json) {
    console.log(
      JSON.stringify(
        {
          selfTest: self,
          scanned: scan.scanned,
          catalogKeys: scan.catalogKeys,
          baseline: baselineEntries.length,
          maxViolations: baseline.maxViolations,
          total,
          fresh: fresh.length,
          baselined: baselined.length,
          resolved: resolved.length,
          structural: structural.length,
          warnings: scan.warnings.length,
          exemptions: {
            inline: inlineExemptions.length,
            allowlist: allowlistExemptions.length,
            dynamicMarked: dynamicMarked.length,
            dynamicSkipped: scan.dynamicCalls.length,
            structural: structuralExemptions.length,
            entries: scan.exemptions,
          },
          dynamicCalls: scan.dynamicCalls,
          freshFindings: fresh,
          structuralFindings: structural,
          resolvedEntries: resolved,
          warningList: scan.warnings,
        },
        null,
        2,
      ),
    );
  } else {
    for (const finding of structural) printFinding(finding);
    for (const finding of fresh) printFinding(finding);
    for (const warning of scan.warnings) {
      console.log(`  ⚠️  ${warning.file}:${warning.line}:${warning.col ?? 1} [${warning.rule}] ${warning.message}`);
    }
    const allowGroups = new Map();
    for (const exemption of allowlistExemptions) {
      const key = exemption.allowlistIndex ?? `${exemption.file}|${exemption.rule}`;
      if (!allowGroups.has(key)) allowGroups.set(key, []);
      allowGroups.get(key).push(exemption);
    }
    for (const group of allowGroups.values()) {
      const first = group[0];
      console.log(
        `  ℹ️  allowlist [${first.rule}] ${group.length} match${group.length === 1 ? "" : "es"} (e.g. ${first.file}:${first.line}) — ${first.reason}`,
      );
    }
    for (const exemption of inlineExemptions) {
      console.log(`  ℹ️  inline ${exemption.file}:${exemption.line} [${exemption.rule}] ${exemption.reason}`);
    }
    for (const exemption of dynamicMarked) {
      console.log(`  ℹ️  dynamic-key ${exemption.file}:${exemption.line} ${exemption.reason}`);
    }
    if (scan.dynamicCalls.length) {
      for (const call of scan.dynamicCalls) {
        console.log(`  ℹ️  dynamic-key skipped ${call.file}:${call.line}:${call.col} ${clip(call.snippet, 72)} — unmarked, counted`);
      }
    }
    if (resolved.length) {
      console.log(`  ℹ️  ${resolved.length} baselined finding(s) are gone; run --update-baseline to tighten`);
    }
    const summary =
      `i18n-lint: keys ${scan.catalogKeys.union} (en ${scan.catalogKeys.en}, zh-CN ${scan.catalogKeys.zh}), ` +
      `scanned ${scan.scanned} files, violations ${total} (baseline ${baselineEntries.length}, fresh ${fresh.length}, resolved ${resolved.length}, structural ${structural.length}), ` +
      `warnings ${scan.warnings.length}, exemptions: inline ${inlineExemptions.length}, allowlist ${allowlistExemptions.length}, ` +
      `dynamic t() skipped ${scan.dynamicCalls.length} (marked ${dynamicMarked.length}), structural ${structuralExemptions.length}`;
    if (failCount === 0) {
      console.log(`✅ ${summary}`);
    } else {
      console.log(`❌ ${summary}`);
    }
  }

  if (failCount > 0) return 1;
  if (args.maxViolations !== null && total > args.maxViolations) {
    if (!args.json) console.error(`i18n-lint: ${total} violation(s) exceed --max-violations ${args.maxViolations}`);
    return 1;
  }
  return 0;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  process.exitCode = main();
}

export { scanJsx, scanJsLiterals, stripComments, scanSourceFile, checkCatalogs, scanTree, scanVirtual, ratchet, naturalEnglish, isProductSurface, runSelfTest };
