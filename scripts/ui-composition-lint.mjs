#!/usr/bin/env node
// ui-composition-lint.mjs — the Keel-Weight composition gate (issue #717,
// change keel-ui-composition; Owner 2026-12-29).
//
// The grammar (Owner 原文):
//   Keel-Weight       = NSH-Solid-Glass-Component + NSH-Solid-Glass-Component|Keel-Weight
//   Keel-Page-Content = Keel-Weight + Keel-Weight|NSH-Solid-Glass-Component
//
// A screen/page is assembled from Weights; a Weight is a composite component
// with one pure state machine (`web/src/weights/`). The gate is Node-only (no
// NSH, no browser) and runs in the `gates` CI job beside the other UI lints.
//
// Rules (``baselined`` ones allow the checked-in stock baseline; structural
// ones always fail):
//
//   1. `bare-signal` (baselined) — a screen surface (`web/src/screens/**`,
//      `web/App.tsx`) declares a local `signal(...)` state: an ad-hoc state
//      machine outside a Weight. Emits one finding per `signal` declaration.
//   2. `scattered-atoms` (baselined) — a screen surface renders >= 8 distinct
//      kit / Solid-Glass atoms directly and imports no Weight component: a
//      screen built from loose atoms instead of Weight(s).
//   3. `weights-reverse-import` — a file under `web/src/weights/**` imports a
//      screen (`web/src/screens/**`), the app root or the standalone gallery;
//      a Weight is built from sg atoms or other Weights, never from a screen.
//   4. `weights-raw-atom-import` — a Weight imports the pre-kit primitives or
//      reaches `third_party/nsh-solid-glass` directly instead of the one
//      Solid-Glass barrel (`web/src/ui/solid-glass.ts`) / kit.
//   5. `weight-machine-impure` — a `*.machine.ts` module carries a value import
//      (a state machine is a pure module; only `import type` is allowed).
//   6. `weight-meta-invalid` — a domain manifest's `WeightMeta` is malformed:
//      missing id/domain/title/machine, duplicate id, wrong domain directory,
//      empty/invalid `states`, or a machine export with an invalid shape.
//   7. `weight-machine-missing` — the `machine` a WeightMeta names does not
//      exist or does not export `machine`.
//   8. `weight-state-unmapped` — the machine's `states` and the meta's
//      `states` mapping disagree, or a mapped value is not a sg PreviewStateId
//      (`default`/`hover`/`focus`/`disabled`/`loading`/`empty`/`error`).
//   9. `weight-registry-stale` — a domain manifest exists that
//      `web/src/weights/registry.generated.ts` does not import (or the file
//      differs from `node scripts/gen-weight-registry.mjs` output).
//  10. `exemption-without-reason` — `ui-composition: allow-<rule>` marker with
//      no reason.
//  11. `screen-weight-input` — a screen surface calls the runtime seam's
//      `createWeightInput(...)` directly: controller inputs belong to a domain
//      state module/Weight component, not to a screen (a screen composes
//      Weights/faces). An inline `ui-composition: allow-screen-weight-input
//      <reason>` exempts a deliberate migration case.
//
// Exemption: an inline `ui-composition: allow-<rule> <reason>` on the
// violating line or the line above exempts a finding; a reason is mandatory.
// The structural rules (3–11) are never baselined; only `bare-signal` and
// `scattered-atoms` are.
//
// Baseline ratchet (`scripts/ui-composition-baseline.json`): entries are
// file+rule+fingerprint (fingerprint hashes the normalized detail, never the
// line; identical details in one file get `-2`, `-3`… ordinals in source
// order). Existing entries pass; a NEW finding fails exit 1.
// `--update-baseline` rewrites the baseline and prints +/- entries.
//
// Usage (cwd-independent):
//   node <repo>/scripts/ui-composition-lint.mjs --self-test
//   node <repo>/scripts/ui-composition-lint.mjs --web <repo>/web
//   node <repo>/scripts/ui-composition-lint.mjs --self-test --web <repo>/web
//   node <repo>/scripts/ui-composition-lint.mjs --update-baseline [--web <dir>]
//   node <repo>/scripts/ui-composition-lint.mjs --json [--web <dir>]
//
// Exit codes: 0 clean / self-test pass, 1 fresh or structural violations or
// self-test failure, 2 usage/setup error.
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath, pathToFileURL } from "node:url";
import { listWeightDomains, renderWeightRegistry, weightRegistryPath } from "./gen-weight-registry.mjs";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_WEB = path.resolve(HERE, "../web");
const DEFAULT_BASELINE = path.resolve(HERE, "ui-composition-baseline.json");

const SKIP_DIRS = new Set(["node_modules", ".git", ".nsh", "dist", "__tests__", "test", "tests", "fixtures", "fixture"]);
const SCATTERED_ATOM_THRESHOLD = 8;
const PREVIEW_STATES = new Set(["default", "hover", "focus", "disabled", "loading", "empty", "error"]);
const ALLOW = /ui-composition:\s*allow-([a-z0-9-]+)\b(.*)$/;
const WEIGHT_ID = /^[a-z0-9][a-z0-9-]*\.[a-z0-9][a-z0-9-]*$/;

const RULES = [
  {
    id: "bare-signal",
    baselined: true,
    reason:
      "a screen holds a local signal() state machine — move the state into a Keel-Weight machine and consume it through the Weight component",
  },
  {
    id: "scattered-atoms",
    baselined: true,
    reason:
      "a screen assembles loose kit/sg atoms directly without importing a Keel-Weight — assemble a Weight (or Page-Content over Weights) instead",
  },
  {
    id: "weights-reverse-import",
    baselined: false,
    reason:
      "a Keel-Weight imports a screen/app-root/gallery module — a Weight composes sg atoms or other Weights, never screens",
  },
  {
    id: "weights-raw-atom-import",
    baselined: false,
    reason:
      "a Keel-Weight imports pre-kit primitives or reaches third_party/nsh-solid-glass directly — use web/src/ui/kit or web/src/ui/solid-glass",
  },
  {
    id: "weight-bare-signal",
    baselined: false,
    reason:
      "a Weight component declares a local signal() — the Weight's state lives in its pure machine and is read through createWeightController()",
  },
  {
    id: "weight-machine-impure",
    baselined: false,
    reason:
      "a *.machine.ts module has a value import — a state machine is pure data and transitions; only `import type` is allowed",
  },
  {
    id: "weight-meta-invalid",
    baselined: false,
    reason:
      "a WeightMeta is malformed (id/domain/title/states/machine) — see docs/UI-COMPOSITION.md for the manifest contract",
  },
  {
    id: "weight-machine-missing",
    baselined: false,
    reason: "a WeightMeta names a machine module/file/export that does not exist — export `machine` from the named module",
  },
  {
    id: "weight-state-unmapped",
    baselined: false,
    reason:
      "machine states and WeightMeta.states disagree or a mapped value is not a sg PreviewStateId (default/hover/focus/disabled/loading/empty/error)",
  },
  {
    id: "weight-registry-stale",
    baselined: false,
    reason: "a domain manifest is not in web/src/weights/registry.generated.ts — run `node scripts/gen-weight-registry.mjs`",
  },
  {
    id: "screen-weight-input",
    baselined: false,
    reason:
      "a screen calls createWeightInput() directly — controller inputs belong to a domain state module or Weight component; render from a Weight face/machine",
  },
  {
    id: "exemption-without-reason",
    baselined: false,
    reason: "a ui-composition exemption marker needs a reason after the rule name",
  },
];

const BASELINED_RULES = new Set(RULES.filter((rule) => rule.baselined).map((rule) => rule.id));

// ---------------------------------------------------------------------------
// Source masking / helpers

/** Blank block comments, line comments and string/template contents with spaces
 * (newlines kept) so a prose mention or a literal never looks like code and
 * line numbers stay true. Returns the masked source. */
function maskSource(source) {
  let out = "";
  let i = 0;
  while (i < source.length) {
    const ch = source[i];
    if (ch === "/" && source[i + 1] === "*") {
      i += 2;
      while (i < source.length && !(source[i] === "*" && source[i + 1] === "/")) {
        out += source[i] === "\n" ? "\n" : " ";
        i++;
      }
      if (i < source.length) {
        out += "  ";
        i += 2;
      }
      continue;
    }
    if (ch === "/" && source[i + 1] === "/") {
      while (i < source.length && source[i] !== "\n") {
        out += " ";
        i++;
      }
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      const quote = ch;
      out += quote;
      i++;
      while (i < source.length) {
        const c = source[i];
        if (c === "\\") {
          out += source[i + 1] === "\n" ? " \n" : "  ";
          i += 2;
          continue;
        }
        if (c === quote) {
          out += quote;
          i++;
          break;
        }
        out += c === "\n" ? "\n" : " ";
        i++;
      }
      continue;
    }
    out += ch;
    i++;
  }
  return out;
}

/** Blank comments only, keeping string literals (for import specifiers). */
function stripComments(source) {
  return source
    .replace(/\/\*[\s\S]*?\*\//g, (comment) => comment.replace(/[^\n]/g, " "))
    .replace(/(^|[^:\\])\/\/[^\n]*/g, (match, prefix) => prefix + " ".repeat(match.length - prefix.length));
}

/** 1-based line of a character index. */
function lineAt(source, index) {
  let line = 1;
  for (let k = 0; k < index && k < source.length; k++) if (source[k] === "\n") line++;
  return line;
}

const normalize = (value) => value.replace(/\s+/g, " ").trim();

function fingerprint(file, rule, detail) {
  const hash = crypto.createHash("sha1").update(normalize(detail)).digest("hex").slice(0, 12);
  return `${rule}|${file}|${hash}`;
}

/** Static import/export-from specifiers with their character indices. */
function importsOf(source) {
  const out = [];
  const pattern = /\b(?:import|export)\s+(?:type\s+)?[^;\n]*?\bfrom\s*["']([^"']+)["']|\bimport\s*["']([^"']+)["']/g;
  for (const match of source.matchAll(pattern)) {
    out.push({ specifier: match[1] ?? match[2], index: match.index });
  }
  return out;
}

/** Every import block with its clause text, for the machine-purity check. */
function importStatements(source) {
  const out = [];
  const pattern = /\bimport\s+([^;]+?)\s+from\s+["']([^"']+)["']|\bimport\s+["']([^"']+)["']/g;
  for (const match of source.matchAll(pattern)) {
    out.push({ clause: match[1] ?? "", specifier: match[2] ?? match[3], index: match.index });
  }
  return out;
}

/** Re-export blocks (`export ... from "..."`) also form a static dependency:
 * a Weight must not re-export a screen/app-root/gallery module either. */
function exportFromStatements(source) {
  const out = [];
  const pattern = /\bexport\s+(?:type\s+)?(?:\{[^{}]*\}|\*(?:\s+as\s+[A-Za-z_$][\w$]*)?)\s*from\s*["']([^"']+)["']/g;
  for (const match of source.matchAll(pattern)) {
    out.push({ specifier: match[1], index: match.index });
  }
  return out;
}

/** Resolve a relative specifier from `file` (a `web/...` repo-relative POSIX
 * path) to a repo-relative POSIX path; bare specifiers return null. */
function resolveSpecifier(relFile, specifier) {
  if (!specifier.startsWith(".")) return null;
  const dir = path.posix.dirname(relFile);
  const resolved = path.posix.normalize(path.posix.join(dir, specifier));
  return resolved;
}

function isScreenSurface(rel) {
  if (/\.(?:test|spec|fixture)\.(?:tsx|ts)$/.test(rel)) return false;
  if (/\.harness\.(?:tsx|ts)$/.test(rel) || /-harness\.(?:tsx|ts)$/.test(rel) || /Harness\.tsx$/.test(rel)) return false;
  if (/\/fixtures\//.test(rel)) return false;
  if (/^web\/src\/screens\/(?:evidence-chrome|books\/nav-model|books\/management)\.ts$/.test(rel)) return false;
  return /^web\/src\/screens\/.+\.(?:tsx|ts)$/.test(rel) || rel === "web/App.tsx";
}

function isWeightSurface(rel) {
  if (/\.(?:test|spec|fixture)\.(?:tsx|ts)$/.test(rel)) return false;
  if (/\.harness\.(?:tsx|ts)$/.test(rel) || /-harness\.(?:tsx|ts)$/.test(rel)) return false;
  if (/\/fixtures\//.test(rel)) return false;
  return /^web\/src\/weights\/.+\.(?:tsx|ts)$/.test(rel);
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
    } else if (/\.(?:tsx|ts)$/.test(entry.name)) {
      files.push(full);
    }
  }
  return files;
}

// ---------------------------------------------------------------------------
// Rule scans over one source file.

/** Named value imports from `ui/kit` or `ui/solid-glass` (any relative form). */
function kitAtomImports(source, relFile) {
  const names = new Set();
  for (const { clause, specifier } of importStatements(source)) {
    const resolved = resolveSpecifier(relFile, specifier);
    if (!resolved) continue;
    if (!/^web\/src\/ui\/(?:kit|solid-glass)(?:\/|\.ts$|$)/.test(resolved)) continue;
    const brace = /\{([\s\S]*)\}/.exec(clause);
    if (!brace) continue;
    for (const raw of brace[1].split(",")) {
      const part = raw.trim();
      if (!part || part.startsWith("type ")) continue;
      const name = part.split(/\s+as\s+/)[0].trim();
      if (/^[A-Z]/.test(name)) names.add(name);
    }
  }
  return names;
}

/** Whether the file imports a Keel-Weight component module (not types/runtime/
 * registry). */
function usesWeight(source, relFile) {
  for (const { specifier } of importStatements(source)) {
    const resolved = resolveSpecifier(relFile, specifier);
    if (!resolved) continue;
    if (!/^web\/src\/weights\//.test(resolved)) continue;
    const base = path.posix.basename(resolved);
    if (/^(?:types|runtime|registry|registry\.generated)(?:\.ts)?$/.test(base)) continue;
    return true;
  }
  return false;
}

/** Call sites of `callee`, with a balanced `<...>` generic argument list
 * (nested generics like `Record<string, boolean>` or `Array<string>` included)
 * before the opening `(`. */
function callSites(masked, callee) {
  const out = [];
  const nameRe = new RegExp(`\\b${callee}\\b`, "g");
  let match;
  while ((match = nameRe.exec(masked))) {
    let i = match.index + match[0].length;
    while (i < masked.length && /\s/.test(masked[i])) i++;
    if (masked[i] === "<") {
      let angle = 0;
      let paren = 0;
      let ok = false;
      for (let j = i; j < masked.length; j++) {
        const ch = masked[j];
        if (ch === "<") angle++;
        else if (ch === ">" && paren === 0) {
          angle--;
          if (angle === 0) {
            i = j + 1;
            ok = true;
            break;
          }
        } else if (ch === "(") paren++;
        else if (ch === ")") {
          paren--;
          if (paren < 0) break;
        } else if (ch === ";" && paren === 0) break;
      }
      if (!ok) continue;
      while (i < masked.length && /\s/.test(masked[i])) i++;
    }
    if (masked[i] === "(") out.push(match.index);
  }
  return out;
}

/** Findings for one screen surface. */
function scanScreen(rel, rawSource) {
  const findings = [];
  const masked = maskSource(rawSource);
  const push = (rule, index, detail, message) => {
    findings.push({
      file: rel,
      rule,
      fingerprint: fingerprint(rel, rule, detail),
      line: lineAt(rawSource, index),
      message,
    });
  };

  // 1. bare signal declarations.
  const signalRe = /\bsignal\s*(?:<[^<>()]*>)?\s*\(/g;
  let match;
  while ((match = signalRe.exec(masked))) {
    const before = masked.slice(Math.max(0, match.index - 200), match.index);
    const decl = /\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=;\n]*)?=\s*$/.exec(before);
    const name = decl ? decl[1] : "anonymous";
    const at = decl ? match.index - name.length : match.index;
    push("bare-signal", match.index, `signal:${name}`, `屏幕内裸状态 signal「${name}」不属于任何 Weight 状态机`);
  }

  // 1b. screen-side weight-runtime input creation bypass (balanced generic
  // arguments so nested `Record<string, ...>` / `Array<...>` are caught too).
  for (const index of callSites(masked, "createWeightInput")) {
    push(
      "screen-weight-input",
      index,
      `createWeightInput:${rel}`,
      "屏幕直接调用 createWeightInput()——控制器输入应归属领域 state 模块或 Weight 组件",
    );
  }

  // 2. scattered atoms without a Weight.
  if (!usesWeight(rawSource, rel)) {
    const imported = kitAtomImports(rawSource, rel);
    const used = [...imported].filter((name) => new RegExp(`<${name}\\b`).test(masked));
    if (used.length >= SCATTERED_ATOM_THRESHOLD) {
      const index = masked.search(new RegExp(`<${used[0]}\\b`));
      const detail = used.slice().sort().join(",");
      push(
        "scattered-atoms",
        Math.max(0, index),
        `atoms:${detail}`,
        `屏幕直接拼装 ${used.length} 个原子组件且未导入任何 Keel-Weight（${detail}）`,
      );
    }
  }
  return findings;
}

/** Findings for one file under `web/src/weights/`. */
function scanWeightFile(rel, rawSource) {
  const findings = [];
  const source = stripComments(rawSource);
  const push = (rule, index, detail, message) => {
    findings.push({
      file: rel,
      rule,
      fingerprint: fingerprint(rel, rule, detail),
      line: lineAt(rawSource, index),
      message,
    });
  };

  for (const stmt of [...importStatements(source), ...exportFromStatements(source)]) {
    const resolved = resolveSpecifier(rel, stmt.specifier);
    if (resolved && (/^web\/src\/screens\//.test(resolved) || resolved === "web/App.tsx" || /^web\/kit\//.test(resolved))) {
      push(
        "weights-reverse-import",
        stmt.index,
        `reverse:${resolved}`,
        `Weight 反向导入屏幕/应用根/gallery：${stmt.specifier}`,
      );
    }
    if (resolved && /^web\/src\/ui\/primitives(?:\.tsx?|$)/.test(resolved)) {
      push("weights-raw-atom-import", stmt.index, `primitives:${resolved}`, `Weight 导入 pre-kit primitives：${stmt.specifier}`);
    }
    if (/third_party\//.test(stmt.specifier) && resolved) {
      push("weights-raw-atom-import", stmt.index, `third_party:${stmt.specifier}`, `Weight 直连 third_party：${stmt.specifier}`);
    }
  }

  // Weight components hold no local signal: the machine + runtime own state.
  if (!/\/runtime\.ts$/.test(rel)) {
    const masked = maskSource(rawSource);
    const signalRe = /\bsignal\s*(?:<[^<>()]*>)?\s*\(/g;
    let match;
    while ((match = signalRe.exec(masked))) {
      const before = masked.slice(Math.max(0, match.index - 200), match.index);
      const decl = /\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=;\n]*)?=\s*$/.exec(before);
      const name = decl ? decl[1] : "anonymous";
      push("weight-bare-signal", match.index, `signal:${name}`, `Weight 组件内裸 state signal「${name}」——状态必须来自状态机`);
    }
  }

  // Machine purity: a *.machine.ts module may only type-import.
  if (/\.machine\.ts$/.test(rel)) {
    const sourceNoComments = stripComments(rawSource);
    for (const stmt of importStatements(sourceNoComments)) {
      const clause = stmt.clause.trim();
      if (clause === "") {
        // A side-effect import executes module code at load: a value import too.
        findings.push({
          file: rel,
          rule: "weight-machine-impure",
          fingerprint: fingerprint(rel, "weight-machine-impure", `import:${stmt.specifier}`),
          line: lineAt(rawSource, stmt.index),
          message: `状态机模块含 side-effect 值导入：${stmt.specifier}`,
        });
        continue;
      }
      if (clause.startsWith("type ")) continue;
      const brace = /^\{([\s\S]*)\}$/.exec(clause);
      const pureNamed =
        brace !== null &&
        brace[1]
          .split(",")
          .map((part) => part.trim())
          .filter(Boolean)
          .every((part) => part.startsWith("type "));
      if (!pureNamed) {
        findings.push({
          file: rel,
          rule: "weight-machine-impure",
          fingerprint: fingerprint(rel, "weight-machine-impure", `import:${stmt.specifier}`),
          line: lineAt(rawSource, stmt.index),
          message: `状态机模块含值导入：${stmt.clause.trim() || stmt.specifier}`,
        });
      }
    }
  }
  return findings;
}

// ---------------------------------------------------------------------------
// Weight manifest / machine validation (dynamic import of the TS modules; Node
// strips types natively). Manifests and machines are pure modules by contract
// (`import type` only), so importing them in Node is safe.

let importSeq = 0;
async function importTs(file) {
  const url = `${pathToFileURL(file).href}?ui-composition-lint=${process.pid}-${importSeq++}`;
  return await import(url);
}

/** Validate the Weight registry side: manifests, WeightMeta, machines, mapping
 * and registry freshness. */
async function scanWeights(webDir) {
  const findings = [];
  const push = (file, rule, index, line, detail, message) => {
    findings.push({
      file,
      rule,
      fingerprint: fingerprint(file, rule, detail),
      ...(line !== undefined ? { line } : {}),
      message,
    });
  };
  const weightsRoot = path.join(webDir, "src", "weights");
  if (!fs.existsSync(weightsRoot)) {
    return { findings, weights: [] };
  }
  const domains = listWeightDomains(webDir);
  const seenIds = new Set();
  const weights = [];

  for (const domain of domains) {
    const manifestRel = `web/src/weights/${domain}/manifest.ts`;
    const manifestAbs = path.join(weightsRoot, domain, "manifest.ts");
    let module;
    try {
      module = await importTs(manifestAbs);
    } catch (error) {
      push(manifestRel, "weight-meta-invalid", undefined, 1, `unreadable:${error.message}`, `manifest 无法读取：${error.message}`);
      continue;
    }
    const entries = module.domainWeights;
    if (!Array.isArray(entries)) {
      push(manifestRel, "weight-meta-invalid", undefined, 1, "domainWeights:not-array", "manifest 必须导出 domainWeights: WeightMeta[]");
      continue;
    }
    for (const meta of entries) {
      const id = typeof meta?.id === "string" ? meta.id : "<missing>";
      const validId = typeof meta?.id === "string" && WEIGHT_ID.test(meta.id);
      if (!validId) {
        push(manifestRel, "weight-meta-invalid", undefined, 1, `id:${id}`, `WeightMeta.id 非法（须为 <domain>.<kebab>）：${String(meta?.id)}`);
      } else if (seenIds.has(meta.id)) {
        push(manifestRel, "weight-meta-invalid", undefined, 1, `duplicate:${meta.id}`, `WeightMeta.id 重复：${meta.id}`);
      }
      if (validId) seenIds.add(meta.id);
      if (meta?.domain !== domain) {
        push(manifestRel, "weight-meta-invalid", undefined, 1, `domain:${id}`, `WeightMeta.domain「${meta?.domain}」与目录「${domain}」不一致`);
      }
      if (typeof meta?.title !== "string" || meta.title.trim() === "") {
        push(manifestRel, "weight-meta-invalid", undefined, 1, `title:${id}`, `WeightMeta.title 为空（${id}）`);
      }
      const states = meta?.states;
      const statesOk = states && typeof states === "object" && !Array.isArray(states);
      const stateKeys = statesOk ? Object.keys(states) : [];
      if (!statesOk || stateKeys.length === 0) {
        push(manifestRel, "weight-meta-invalid", undefined, 1, `states-empty:${id}`, `WeightMeta.states 为空（${id}）`);
      } else {
        for (const [state, preview] of Object.entries(states)) {
          if (typeof preview !== "string" || !PREVIEW_STATES.has(preview)) {
            push(
              manifestRel,
              "weight-state-unmapped",
              undefined,
              1,
              `preview:${id}:${state}:${preview}`,
              `WeightMeta.states.${state} 不是 sg PreviewStateId：${String(preview)}（${id}）`,
            );
          }
        }
      }
      if (typeof meta?.machine !== "string" || !meta.machine.startsWith("./")) {
        push(manifestRel, "weight-meta-invalid", undefined, 1, `machine-ref:${id}`, `WeightMeta.machine 必须是相对 manifest 的 ./ 路径（${id}）`);
        weights.push({ id, domain, meta, statesOk, stateKeys });
        continue;
      }
      const machineBase = path.join(weightsRoot, domain, meta.machine);
      const candidates = [`${machineBase}.ts`, `${machineBase}.tsx`, machineBase];
      const machineAbs = candidates.find((file) => fs.existsSync(file));
      if (!machineAbs) {
        push(manifestRel, "weight-machine-missing", undefined, 1, `missing-file:${id}:${meta.machine}`, `找不到状态机模块 ${meta.machine}（${id}）`);
        weights.push({ id, domain, meta, statesOk, stateKeys });
        continue;
      }
      let machine;
      try {
        machine = (await importTs(machineAbs)).machine;
      } catch (error) {
        push(manifestRel, "weight-machine-missing", undefined, 1, `unreadable:${id}:${error.message}`, `状态机模块无法读取 ${meta.machine}（${id}）：${error.message}`);
        weights.push({ id, domain, meta, statesOk, stateKeys });
        continue;
      }
      const machineOk =
        machine &&
        typeof machine === "object" &&
        typeof machine.id === "string" &&
        Array.isArray(machine.states) &&
        machine.states.length > 0 &&
        typeof machine.transition === "function" &&
        machine.states.includes(machine.initial);
      if (!machineOk) {
        push(manifestRel, "weight-machine-missing", undefined, 1, `missing-export:${id}:${meta.machine}`, `状态机模块未导出合法 machine（${id}）`);
        weights.push({ id, domain, meta, statesOk, stateKeys });
        continue;
      }
      // Machine states <-> meta mapping.
      const machineStates = machine.states.filter((state) => typeof state === "string");
      for (const state of machineStates) {
        if (!stateKeys.includes(state)) {
          push(manifestRel, "weight-state-unmapped", undefined, 1, `unmapped:${id}:${state}`, `状态机状态「${state}」未在 WeightMeta.states 中映射预览态（${id}）`);
        }
      }
      for (const state of stateKeys) {
        if (!machineStates.includes(state)) {
          push(manifestRel, "weight-state-unmapped", undefined, 1, `unknown:${id}:${state}`, `WeightMeta.states 声明的「${state}」不在状态机 states 中（${id}）`);
        }
      }
      weights.push({ id, domain, meta, statesOk, stateKeys });
    }
  }

  // Registry freshness.
  const registryAbs = weightRegistryPath(webDir);
  const expected = renderWeightRegistry(domains);
  const current = fs.existsSync(registryAbs) ? fs.readFileSync(registryAbs, "utf8") : "";
  if (current !== expected) {
    const registryRel = `web/src/weights/registry.generated.ts`;
    push(
      registryRel,
      "weight-registry-stale",
      undefined,
      1,
      `stale:${domains.join(",")}`,
      `registry.generated.ts 与 manifests 不一致（${domains.length} 个 domain）——运行 node scripts/gen-weight-registry.mjs`,
    );
  }
  return { findings, weights };
}

// ---------------------------------------------------------------------------
// Tree scan

async function scanTree(webDir) {
  if (!fs.existsSync(path.join(webDir, "src"))) {
    throw new Error(`no src directory at ${path.join(webDir, "src")} (pass --web <dir>)`);
  }
  const parent = path.dirname(webDir);
  const relOf = (abs) => path.relative(parent, abs).split(path.sep).join("/");
  const candidates = [];
  if (fs.existsSync(path.join(webDir, "App.tsx"))) candidates.push(path.join(webDir, "App.tsx"));
  candidates.push(...walk(path.join(webDir, "src", "screens")));
  candidates.push(...walk(path.join(webDir, "src", "weights")));
  const files = candidates
    .map(relOf)
    .filter((rel) => isScreenSurface(rel) || isWeightSurface(rel))
    .sort();

  const findings = [];
  let scanned = 0;
  let screenFiles = 0;
  let weightFiles = 0;
  for (const rel of files) {
    const raw = fs.readFileSync(path.join(parent, rel), "utf8");
    scanned += 1;
    if (isScreenSurface(rel)) {
      screenFiles += 1;
      findings.push(...scanScreen(rel, raw));
    } else {
      weightFiles += 1;
      findings.push(...scanWeightFile(rel, raw));
    }
  }

  // Inline exemption markers (`ui-composition: allow-<rule> <reason>`).
  const allowByFile = new Map();
  for (const rel of files) {
    const lines = fs.readFileSync(path.join(parent, rel), "utf8").split("\n");
    for (let index = 0; index < lines.length; index++) {
      const match = ALLOW.exec(lines[index]);
      if (!match) continue;
      const reason = match[2].replace(/^[\s:—-]+/, "").replace(/\s*\*\/\}?\s*$/, "").trim();
      const entries = allowByFile.get(rel) ?? [];
      entries.push({ rule: match[1], reason, line: index + 1 });
      allowByFile.set(rel, entries);
    }
  }
  const exemptions = [];
  const kept = [];
  for (const finding of findings) {
    if (finding.file && finding.line === undefined) {
      kept.push(finding);
      continue;
    }
    const markers = allowByFile.get(finding.file) ?? [];
    const marker = markers.find(
      (entry) => (entry.line === finding.line || entry.line === finding.line - 1) && entry.rule === finding.rule,
    );
    if (!marker) {
      kept.push(finding);
      continue;
    }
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
      message: `ui-composition exemption for ${finding.rule} needs a reason`,
    });
  }

  // Weight validation (manifests/machines/registry).
  const weightScan = await scanWeights(webDir);
  kept.push(...weightScan.findings);

  // Deterministic ordering + duplicate ordinals per file+rule+detail base.
  const sorted = [...kept].sort((a, b) => {
    if (a.file !== b.file) return a.file.localeCompare(b.file);
    return (a.line ?? 0) - (b.line ?? 0);
  });
  const ordinal = new Map();
  const entries = sorted.map((finding) => {
    const base = finding.fingerprint;
    const seen = (ordinal.get(base) ?? 0) + 1;
    ordinal.set(base, seen);
    if (seen === 1) return finding;
    const [rule, file, hash] = base.split("|");
    return { ...finding, fingerprint: `${rule}|${file}|${hash}-${seen}` };
  });
  const baselineable = entries.filter((entry) => BASELINED_RULES.has(entry.rule));
  const structural = entries.filter((entry) => !BASELINED_RULES.has(entry.rule));
  const counts = {};
  for (const finding of baselineable) counts[finding.rule] = (counts[finding.rule] ?? 0) + 1;
  exemptions.sort((a, b) => `${a.file}:${a.line}`.localeCompare(`${b.file}:${b.line}`));
  return {
    scanned,
    screenFiles,
    weightFiles,
    entries,
    baselineable,
    structural,
    counts,
    exemptions,
    files,
    weights: weightScan.weights,
  };
}

// ---------------------------------------------------------------------------
// Baseline / ratchet

function loadBaseline(file) {
  try {
    const parsed = JSON.parse(fs.readFileSync(file, "utf8"));
    return parsed && Array.isArray(parsed.entries) ? parsed : { entries: [] };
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

function writeBaseline(file, scan, entries, counts, fresh, resolved) {
  const next = {
    $comment:
      "Keel-Weight 组合规范 lint 存量基线（issue #717 / change keel-ui-composition）。只降不升：新增违例失败，修复后跑 --update-baseline 收紧。fingerprint 不含行号（file+rule+detail hash）。只收录 bare-signal / scattered-atoms；结构规则永不入基线。",
    generatedAt: new Date().toISOString().slice(0, 10),
    scannedFiles: scan.scanned,
    counts: {
      total: entries.length,
      byRule: Object.fromEntries(Object.entries(counts).sort((a, b) => a[0].localeCompare(b[0]))),
    },
    entries: entries.map(({ file, rule, fingerprint: fp, line, message }) => ({ file, rule, fingerprint: fp, line, message })),
  };
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, `${JSON.stringify(next, null, 2)}\n`);
}

// ---------------------------------------------------------------------------
// Self-test: fixture trees under os.tmpdir; bad fixtures MUST trip each rule,
// clean twins MUST stay silent, and the ratchet negative case MUST fail.

const BAD_SCREEN = `import { signal, Text, View } from "nsh";
import { Alert, Badge, Button, Card, CardContent, CardHeader, Empty, Field, Input, Spinner } from "../ui/kit";

const open = signal(false);
const query = signal("");
const draft = createWeightInput("");
const flags = createWeightInput<Record<string, boolean>>({});
const list = createWeightInput<Array<string>>([]);

export function BadScreen() {
  return (
    <Card>
      <CardHeader title="x" />
      <CardContent>
        <Badge label="b" />
        <Button label="ok" onPress={() => open.set(true)} />
        <Empty title="e" />
        <Field><Input value={query()} /></Field>
        <Spinner />
        <Alert title="a" />
        <Text>{open() ? query() : ""}</Text>
        <View />
      </CardContent>
    </Card>
  );
}
`;

const CLEAN_SCREEN = `import { View } from "nsh";
import { StatusCard } from "../weights/sample/ok-card";
import { Button } from "../ui/kit";

export function GoodScreen() {
  return (
    <View>
      <StatusCard title="ok" />
      <Button label="more" />
    </View>
  );
}
`;

const GOOD_MACHINE = `import type { WeightMachine } from "../types";

export type OkState = "idle" | "busy";
export type OkEvent = { readonly type: "start" };

export const machine: WeightMachine<OkState, OkEvent> = {
  id: "sample.ok-card",
  initial: "idle",
  states: ["idle", "busy"],
  transition(state, event) {
    if (event.type === "start" && state === "idle") return { state: "busy", effects: [{ type: "start-request" }] };
    return { state };
  },
};
`;

const GOOD_MANIFEST = `import type { WeightMeta } from "../types";

export const domainWeights: WeightMeta[] = [
  {
    id: "sample.ok-card",
    domain: "sample",
    title: "OkCard",
    states: { idle: "default", busy: "loading" },
    machine: "./ok-card.machine",
  },
];
`;

const GOOD_WEIGHT_COMPONENT = `import { View } from "nsh";
import { Button } from "../../ui/kit";
import { createWeightController } from "../runtime";
import { machine } from "./ok-card.machine";

export function OkCard(props: { port?: Record<string, (effect: { type: string }) => void> }) {
  const controller = createWeightController(machine, props.port);
  return (
    <View>
      <Button label={controller.state()} onPress={() => controller.dispatch({ type: "start" })} />
    </View>
  );
}
`;

function writeFixtureTree(dir, files) {
  for (const [rel, content] of Object.entries(files)) {
    const full = path.join(dir, rel);
    fs.mkdirSync(path.dirname(full), { recursive: true });
    fs.writeFileSync(full, content);
  }
}

async function runSelfTest() {
  const problems = [];
  const mk = (files) => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "ui-composition-"));
    fs.mkdirSync(path.join(dir, "web", "src"), { recursive: true });
    writeFixtureTree(dir, files);
    return dir;
  };
  const tmpDirs = [];
  try {
    // --- Bad fixture: every rule must hit.
    const badWeb = path.join(mk({}), "web");
    tmpDirs.push(path.dirname(badWeb));
    writeFixtureTree(path.dirname(badWeb), {
      "web/src/screens/bad.tsx": BAD_SCREEN,
      "web/src/weights/types.ts": "export type WeightMeta = { id: string };\n",
      "web/src/weights/bad/manifest.ts": `import type { WeightMeta } from "../types";

export const domainWeights: WeightMeta[] = [
  {
    id: "bad.no-states",
    domain: "bad",
    title: "NoStates",
    states: {},
    machine: "./missing.machine",
  },
  {
    id: "bad.unmapped",
    domain: "bad",
    title: "Unmapped",
    states: { idle: "default" },
    machine: "./ok.machine",
  },
  {
    id: "bad.impure",
    domain: "bad",
    title: "Impure",
    states: { idle: "default", busy: "loading" },
    machine: "./impure.machine",
  },
  {
    id: "bad.reverse",
    domain: "bad",
    title: "Reverse",
    states: { idle: "default", busy: "loading" },
    machine: "./reverse.machine",
  },
  {
    id: "bad.reverse",
    domain: "other",
    title: "",
    states: { idle: "default", busy: "loading" },
    machine: "./missing.machine",
  },
];
`,
      "web/src/weights/bad/ok.machine.ts": GOOD_MACHINE,
      "web/src/weights/bad/impure.machine.ts": `import { signal } from "nsh";
import { machine as base } from "./ok.machine";

export const machine = { ...base, states: ["idle", "busy"], transition: () => ({ state: "idle" }) };
`,
      "web/src/weights/bad/reverse.machine.ts": GOOD_MACHINE,
      "web/src/weights/bad/signal.tsx": `import { signal } from "nsh";
import { Button } from "../../ui/kit";

const open = signal(false);
export function SignalWeight() {
  return <Button label="x" onPress={() => open.set(!open())} />;
}
`,
      "web/src/weights/bad/reverse.tsx": `import { BadScreen } from "../../screens/bad";
import { Button } from "../../../third_party/nsh-solid-glass/src/sg/index";
import { primitive } from "../../ui/primitives";

export function Reverse() {
  return <Button label="x" />;
}
`,
      "web/src/weights/bad/reverse-export.tsx": `export { BadScreen } from "../../screens/bad";
export * from "../../screens/bad";
`,
      "web/src/weights/registry.generated.ts": renderWeightRegistry(["bad"]),
    });
    const bad = await scanTree(badWeb);
    const badRules = new Set(bad.entries.map((entry) => entry.rule));
    const requiredRules = RULES.map((rule) => rule.id).filter((id) => id !== "weight-registry-stale" && id !== "exemption-without-reason");
    const missing = requiredRules.filter((rule) => !badRules.has(rule));
    if (missing.length) problems.push(`rules without a bad-fixture hit: ${missing.join(", ")}`);
    if (bad.entries.filter((f) => f.rule === "bare-signal").length !== 2) {
      problems.push(`bad screen: expected 2 bare-signal findings, got ${bad.entries.filter((f) => f.rule === "bare-signal").length}`);
    }
    if (!bad.entries.some((f) => f.rule === "scattered-atoms")) problems.push("bad screen: scattered-atoms did not fire");
    if (bad.entries.filter((f) => f.rule === "screen-weight-input").length !== 3) {
      problems.push(
        `bad screen: expected 3 screen-weight-input findings (flat + nested generics), got ${bad.entries.filter((f) => f.rule === "screen-weight-input").length}`,
      );
    }
    if (!bad.entries.some((f) => f.rule === "weights-reverse-import")) problems.push("bad weight: reverse import did not fire");
    if (!bad.entries.some((f) => f.rule === "weights-reverse-import" && f.file === "web/src/weights/bad/reverse-export.tsx")) {
      problems.push("bad weight: export-from reverse import did not fire");
    }
    if (!bad.entries.some((f) => f.rule === "weights-raw-atom-import")) problems.push("bad weight: raw atom import did not fire");
    if (!bad.entries.some((f) => f.rule === "weight-bare-signal")) problems.push("bad weight: weight-bare-signal did not fire");
    if (!bad.entries.some((f) => f.rule === "weight-machine-impure")) problems.push("bad weight: impure machine did not fire");
    if (!bad.entries.some((f) => f.rule === "weight-meta-invalid")) problems.push("bad weight: invalid meta did not fire");
    if (!bad.entries.some((f) => f.rule === "weight-machine-missing")) problems.push("bad weight: missing machine did not fire");
    if (!bad.entries.some((f) => f.rule === "weight-state-unmapped")) problems.push("bad weight: unmapped state did not fire");

    // --- Clean fixture: good Weight + screen that composes it, registry current.
    const cleanWeb = path.join(mk({}), "web");
    tmpDirs.push(path.dirname(cleanWeb));
    writeFixtureTree(path.dirname(cleanWeb), {
      "web/src/screens/good.tsx": CLEAN_SCREEN,
      "web/src/weights/sample/manifest.ts": GOOD_MANIFEST,
      "web/src/weights/sample/ok-card.machine.ts": GOOD_MACHINE,
      "web/src/weights/sample/ok-card.tsx": GOOD_WEIGHT_COMPONENT,
      "web/src/weights/registry.generated.ts": renderWeightRegistry(["sample"]),
      "web/src/weights/types.ts": "export type WeightMeta = { id: string };\n",
    });
    const clean = await scanTree(cleanWeb);
    if (clean.entries.length) {
      problems.push(`clean fixture reports ${clean.entries.length}: ${clean.entries.map((f) => `${f.rule}@${f.file}`).join(", ")}`);
    }
    if (clean.weights.length !== 1) problems.push(`clean fixture: expected 1 valid weight, got ${clean.weights.length}`);

    // --- Registry stale: manifest exists but generated registry is missing/old.
    const staleWeb = path.join(mk({}), "web");
    tmpDirs.push(path.dirname(staleWeb));
    writeFixtureTree(path.dirname(staleWeb), {
      "web/src/weights/sample/manifest.ts": GOOD_MANIFEST,
      "web/src/weights/sample/ok-card.machine.ts": GOOD_MACHINE,
      "web/src/weights/registry.generated.ts": renderWeightRegistry([]),
    });
    const stale = await scanTree(staleWeb);
    if (!stale.entries.some((f) => f.rule === "weight-registry-stale")) problems.push("stale registry did not fire");

    // --- Machine purity: a side-effect import is a value import and must fail.
    const sideEffectWeb = path.join(mk({}), "web");
    tmpDirs.push(path.dirname(sideEffectWeb));
    writeFixtureTree(path.dirname(sideEffectWeb), {
      "web/src/weights/sample/manifest.ts": GOOD_MANIFEST,
      "web/src/weights/sample/ok-card.machine.ts": `import "./side.ts";\n${GOOD_MACHINE}`,
      "web/src/weights/sample/side.ts": "export const touched = true;\n",
      "web/src/weights/registry.generated.ts": renderWeightRegistry(["sample"]),
    });
    const sideEffect = await scanTree(sideEffectWeb);
    if (!sideEffect.entries.some((f) => f.rule === "weight-machine-impure" && f.file.endsWith("ok-card.machine.ts"))) {
      problems.push("side-effect import in a machine module did not fail weight-machine-impure");
    }

    // --- Inline exemptions: reasoned passes, reasonless fails.
    const exemptWeb = path.join(mk({}), "web");
    tmpDirs.push(path.dirname(exemptWeb));
    writeFixtureTree(path.dirname(exemptWeb), {
      "web/src/screens/exempt.tsx": `import { signal } from "nsh";\n// ui-composition: allow-bare-signal legacy screen under migration\nconst open = signal(false);\nexport const X = open;\n`,
      "web/src/weights/registry.generated.ts": renderWeightRegistry([]),
    });
    const exempt = await scanTree(exemptWeb);
    if (exempt.entries.length || !exempt.exemptions.some((e) => e.rule === "bare-signal")) {
      problems.push("reasoned inline exemption did not excuse the bare-signal finding");
    }
    const reasonlessWeb = path.join(mk({}), "web");
    tmpDirs.push(path.dirname(reasonlessWeb));
    writeFixtureTree(path.dirname(reasonlessWeb), {
      "web/src/screens/reasonless.tsx": `import { signal } from "nsh";\n// ui-composition: allow-bare-signal\nconst open = signal(false);\nexport const X = open;\n`,
      "web/src/weights/registry.generated.ts": renderWeightRegistry([]),
    });
    const reasonless = await scanTree(reasonlessWeb);
    if (!reasonless.entries.some((f) => f.rule === "exemption-without-reason")) {
      problems.push("reasonless exemption did not fail");
    }

    // --- Ratchet: unchanged passes; new fails; line move is same; removal resolves.
    const a = { file: "web/src/screens/a.tsx", rule: "bare-signal", fingerprint: "fp-a", line: 10, message: "A" };
    const b = { file: "web/src/screens/b.tsx", rule: "scattered-atoms", fingerprint: "fp-b", line: 20, message: "B" };
    const same = ratchet([a], [a]);
    if (same.fresh.length !== 0 || same.resolved.length !== 0) problems.push("ratchet: an unchanged baseline did not pass");
    const added = ratchet([a, b], [a]);
    if (added.fresh.length !== 1 || added.fresh[0].fingerprint !== "fp-b") problems.push("ratchet: a new finding was not fresh");
    if (added.resolved.length !== 0) problems.push("ratchet: adding a finding marked an existing entry resolved");
    const moved = ratchet([{ ...a, line: 99 }], [a]);
    if (moved.fresh.length !== 0) problems.push("ratchet: a line number change produced a fresh violation");
    const removed = ratchet([], [a]);
    if (removed.fresh.length !== 0 || removed.resolved.length !== 1) problems.push("ratchet: removing a baseline entry did not report resolved");

    if (problems.length) return { ok: false, problems };
    return {
      ok: true,
      rules: Object.fromEntries(
        RULES.map((rule) => [
          rule.id,
          bad.entries.some((f) => f.rule === rule.id) || stale.entries.some((f) => f.rule === rule.id) || reasonless.entries.some((f) => f.rule === rule.id),
        ]),
      ),
      cleanFindings: clean.entries.length,
      badFindings: bad.entries.length,
      exemptions: exempt.exemptions.length,
    };
  } finally {
    for (const dir of tmpDirs) fs.rmSync(dir, { recursive: true, force: true });
  }
}

// ---------------------------------------------------------------------------
// CLI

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

async function main() {
  let args;
  try {
    args = parseArgs(process.argv.slice(2));
  } catch (error) {
    console.error(`ui-composition-lint: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log("usage: node scripts/ui-composition-lint.mjs [--web <dir>] [--baseline <file>] [--self-test] [--update-baseline] [--json]");
    return 0;
  }

  let selfOk = true;
  let self = null;
  if (args.selfTest || args.json) {
    self = await runSelfTest();
    selfOk = self.ok;
  }
  if (args.selfTest && !args.json) {
    if (!selfOk) {
      console.error(`ui-composition-lint: self-test FAIL — ${self.problems.join("; ")}`);
      return 1;
    }
    console.log(
      `ui-composition-lint: self-test PASS — ${RULES.length} rules proven on bad/clean/stale/exemption fixtures (${self.badFindings} bad findings, ${self.cleanFindings} clean findings), a reasoned exemption passes, and the ratchet negative case fails a new hit`,
    );
    if (process.argv.slice(2).every((arg) => arg === "--self-test")) return 0;
  }
  if (!selfOk) {
    console.error(`ui-composition-lint: self-test FAIL — ${self.problems.join("; ")}`);
    return 1;
  }

  let scan;
  try {
    scan = await scanTree(args.web);
  } catch (error) {
    console.error(`ui-composition-lint: ${error.message}`);
    return 2;
  }
  const baseline = loadBaseline(args.baseline);
  const baselineEntries = baseline.entries ?? [];
  const { fresh, resolved } = ratchet(scan.baselineable, baselineEntries);

  if (args.updateBaseline) {
    if (scan.structural.length) {
      // Structural findings are never baselined; report them and fail.
      for (const entry of scan.structural) console.log(`  ❌ ${entry.file}:${entry.line ?? 1} [${entry.rule}] ${entry.message}`);
      console.error(`ui-composition-lint: ${scan.structural.length} structural finding(s) cannot be baselined — fix them, then re-run --update-baseline`);
      return 1;
    }
    writeBaseline(args.baseline, scan, scan.baselineable, scan.counts, fresh, resolved);
    if (args.json) {
      console.log(
        JSON.stringify(
          {
            updated: true,
            scanned: scan.scanned,
            total: scan.baselineable.length,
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
      console.log(`✅ baseline 已更新：${scan.baselineable.length} 条（+${fresh.length} / -${resolved.length}），扫描 ${scan.scanned} 文件`);
    }
    return 0;
  }

  if (args.json) {
    console.log(
      JSON.stringify(
        {
          selfTest: self,
          scanned: scan.scanned,
          screenFiles: scan.screenFiles,
          weightFiles: scan.weightFiles,
          counts: scan.counts,
          weights: scan.weights.map((entry) => ({ id: entry.id, domain: entry.domain })),
          baseline: baselineEntries.length,
          fresh: fresh.length,
          resolved: resolved.length,
          structural: scan.structural,
          freshFindings: fresh,
          exemptions: scan.exemptions,
          findings: scan.baselineable,
        },
        null,
        2,
      ),
    );
  } else {
    for (const entry of fresh) console.log(`  ❌ ${entry.file}:${entry.line} [${entry.rule}] ${entry.message}`);
    for (const entry of scan.structural) console.log(`  ❌ ${entry.file}:${entry.line ?? 1} [${entry.rule}] ${entry.message}`);
    if (resolved.length) console.log(`  ℹ️  已修复 ${resolved.length} 条基线条目，可运行 --update-baseline 收紧`);
    if (!fresh.length && !scan.structural.length) {
      console.log(
        `✅ 0 新增违例（基线 ${baselineEntries.length} 条，扫描 ${scan.scanned} 文件 = ${scan.screenFiles} 屏幕 + ${scan.weightFiles} Weight 文件；已注册 ${scan.weights.length} 个 Weight；说明豁免 ${scan.exemptions.length} 条）`,
      );
    }
  }
  return fresh.length || scan.structural.length ? 1 : 0;
}

process.exitCode = await main();
