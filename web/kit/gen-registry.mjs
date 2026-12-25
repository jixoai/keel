#!/usr/bin/env node
// gen-registry.mjs — the gallery's optional imports, resolved at build time.
//
// The gallery must run in both states of this change's parallel work: before
// web/src/ui/kit exists (every component a "missing: <name>" card) and after it
// lands (the real components rendered). A TSX app cannot conditionally import,
// so this script does the probing: it scans web/src/ui/kit, imports what it
// finds into web/kit/kit-registry.generated.tsx, and leaves what it does not to
// the gallery's placeholder cards.
//
//   node web/kit/gen-registry.mjs                 # regenerate the registry
//   node web/kit/gen-registry.mjs --emit-eval <file>          # the page probe
//   node web/kit/gen-registry.mjs --assert-page <file> [...]  # coverage gate
//
// The coverage gate is the second half of scripts/kit-gate.sh. The probe
// (--emit-eval) is piped into `agent-browser eval --stdin` at each viewport;
// it returns the page text plus, per manifest entry, the title label's box and
// whether a hard-clipping ancestor cuts it. The assertion reads those JSON
// dumps and fails when a name is missing from the kit, absent from the page,
// clipped, pushed outside the viewport horizontally, or missing its box.
//
// 使用工作区已有 TypeScript compiler API，按语义解析公开出口与 manifest。
import fs from "node:fs";
import os from "node:os";
import { createRequire } from "node:module";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const require = createRequire(import.meta.url);
// OpenSpec 的既有 pnpm 工具链提供 compiler API；普通 node_modules 安装优先。
const ts = (() => {
  try { return require("typescript"); } catch {
    try { return createRequire(require.resolve("@fission-ai/openspec"))("typescript"); }
    catch { throw new Error("gen-registry requires the workspace TypeScript parser (typescript or the installed OpenSpec toolchain)"); }
  }
})();

const HERE = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_KIT = path.resolve(HERE, "../src/ui/kit");
const DEFAULT_MANIFEST = path.resolve(HERE, "kit-manifest.tsx");
const DEFAULT_OUT = path.resolve(HERE, "kit-registry.generated.tsx");
const DEFAULT_PREVIEW = path.resolve(HERE, "preview");
const DEFAULT_PREVIEW_OUT = path.resolve(DEFAULT_PREVIEW, "preview-registry.generated.tsx");
const DEFAULT_PAGES_OUT = path.resolve(DEFAULT_PREVIEW, "pages-registry.generated.tsx");

const SKIP_DIRS = new Set([".nsh", "node_modules", "dist", ".git", "__tests__", "test", "tests"]);
const SKIP_FILE = /\.(test|spec)\.[jt]sx?$|\.d\.ts$/;

function parseArgs(argv) {
  const args = {
    kit: DEFAULT_KIT,
    manifest: DEFAULT_MANIFEST,
    out: DEFAULT_OUT,
    preview: DEFAULT_PREVIEW,
    previewOut: DEFAULT_PREVIEW_OUT,
    pagesOut: DEFAULT_PAGES_OUT,
    pages: [],
    emitEval: null,
    emitSections: null,
    emitSection: null,
    check: false,
    selfTestClassification: false,
  };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--assert-page") {
      // one or more dump files follow, until the next flag
      let next = argv[i + 1];
      if (!next || next.startsWith("--")) throw new Error("--assert-page needs a file");
      while (next && !next.startsWith("--")) {
        args.pages.push(next);
        i++;
        next = argv[i + 1];
      }
    } else if (arg === "--emit-eval") {
      args.emitEval = argv[++i];
      if (!args.emitEval) throw new Error("--emit-eval needs a file");
    } else if (arg === "--emit-section") {
      // `--emit-section <label> <file>`: the scroll snippet for one section.
      const label = argv[++i];
      const file = argv[++i];
      if (!label || !file) throw new Error("--emit-section needs a label and a file");
      args.emitSection = { label, file };
    } else if (arg === "--emit-sections") {
      args.emitSections = argv[++i];
      if (!args.emitSections) throw new Error("--emit-sections needs a file");
    } else if (arg === "--kit") args.kit = path.resolve(argv[++i]);
    else if (arg === "--manifest") args.manifest = path.resolve(argv[++i]);
    else if (arg === "--out") args.out = path.resolve(argv[++i]);
    else if (arg === "--preview") args.preview = path.resolve(argv[++i]);
    else if (arg === "--preview-out") args.previewOut = path.resolve(argv[++i]);
    else if (arg === "--pages-out") args.pagesOut = path.resolve(argv[++i]);
    else if (arg === "--check") args.check = true;
    else if (arg === "--self-test-classification") args.selfTestClassification = true;
    else throw new Error(`unknown argument: ${arg}`);
  }
  return args;
}

// ---------------------------------------------------------------------------
// Scanning web/src/ui/kit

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
    } else if (/\.(ts|tsx)$/.test(entry.name) && !SKIP_FILE.test(entry.name)) {
      files.push(full);
    }
  }
  return files;
}

/** AST 只读解析；语法错误不可静默缩减 inventory。 */
function sourceFile(file) {
  const source = ts.createSourceFile(file, fs.readFileSync(file, "utf8"), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  if (source.parseDiagnostics.length) throw new Error(`${file}: ${ts.flattenDiagnosticMessageText(source.parseDiagnostics[0].messageText, " ")}`);
  return source;
}

function unalias(checker, symbol) {
  return symbol && symbol.flags & ts.SymbolFlags.Alias ? checker.getAliasedSymbol(symbol) : symbol;
}

function typeOnly(symbol) {
  return symbol.declarations?.some((node) =>
    ts.isExportSpecifier(node) && (node.isTypeOnly || node.parent.parent.isTypeOnly) ||
    ts.isImportSpecifier(node) && (node.isTypeOnly || node.parent.parent.isTypeOnly));
}

/** 编译器遍历真实模块图：多行、local/import aliases、星号、循环与任意深度。 */
function scanKit(root) {
  const files = walk(root);
  const config = ts.findConfigFile(root, ts.sys.fileExists);
  const options = config
    ? ts.parseJsonConfigFileContent(ts.readConfigFile(config, ts.sys.readFile).config, ts.sys, path.dirname(config)).options
    : { moduleResolution: ts.ModuleResolutionKind.Bundler, module: ts.ModuleKind.ESNext, jsx: ts.JsxEmit.Preserve };
  const program = ts.createProgram(files, { ...options, noEmit: true });
  const checker = program.getTypeChecker();
  const modules = new Map();
  for (const file of files) {
    const source = program.getSourceFile(file);
    if (source.parseDiagnostics.length) throw new Error(`invalid kit source: ${file}`);
    const module = checker.getSymbolAtLocation(source);
    const found = new Map();
    const typeExports = new Map();
    for (const symbol of module ? checker.getExportsOfModule(module) : []) {
      const target = unalias(checker, symbol);
      if (!(target.flags & ts.SymbolFlags.Value)) {
        typeExports.set(symbol.name, { symbol: target, flags: target.flags, declarations: target.declarations ?? [] });
        continue;
      }
      found.set(symbol.name, { symbol: target, definition: true, from: null });
    }
    modules.set(file, { found, typeExports, source });
  }
  modules.checker = checker;
  return modules;
}

function findBarrel(root) {
  for (const name of ["index.ts", "index.tsx", "mod.ts", "mod.tsx"]) {
    const file = path.join(root, name);
    if (fs.existsSync(file)) return file;
  }
  throw new Error(`public kit barrel missing: ${root}`);
}

function variable(source, name) {
  for (const statement of source.statements) if (ts.isVariableStatement(statement)) {
    for (const declaration of statement.declarationList.declarations) if (declaration.name.getText(source) === name) {
      let value = declaration.initializer;
      while (value && (ts.isAsExpression(value) || ts.isSatisfiesExpression(value) || ts.isParenthesizedExpression(value))) value = value.expression;
      return value;
    }
  }
  throw new Error(`${source.fileName}: missing static ${name}`);
}

function property(node, name) {
  return node.properties?.find((item) => ts.isPropertyAssignment(item) && item.name.getText().replace(/^["']|["']$/g, "") === name)?.initializer;
}
function literal(node) {
  if (!node || !ts.isStringLiteralLike(node)) throw new Error("inventory requires a static string literal");
  return node.text;
}
function visit(node, callback) {
  callback(node);
  ts.forEachChild(node, (child) => visit(child, callback));
}

/** Every need() child must render in a returned slot that the parent actually consumes. */
function compositionChildren(compose) {
  const children = [];
  if (!compose) return children;
  const parameter = compose.parameters?.[0]?.name.getText();
  if (!parameter) {
    // A zero-argument compose factory has no need() child resolver; only an
    // unbound need() call is malformed.
    visit(compose.body, (node) => {
      if (ts.isCallExpression(node) && node.expression.getText() === "need") throw new Error("compose needs a named resolver parameter");
    });
    return children;
  }
  const returnedObjects = [];
  visit(compose.body, (node) => {
    if (ts.isReturnStatement(node) && node.expression && ts.isObjectLiteralExpression(node.expression)) returnedObjects.push(node.expression);
  });
  if (ts.isObjectLiteralExpression(compose.body)) returnedObjects.push(compose.body);
  visit(compose.body, (node) => {
    if (!ts.isVariableDeclaration(node) || !node.initializer || !ts.isCallExpression(node.initializer) || node.initializer.expression.getText() !== parameter) return;
    const name = literal(node.initializer.arguments[0]);
    const local = node.name.getText();
    const slots = [];
    for (const object of returnedObjects) for (const propertyNode of object.properties) {
      if (!ts.isPropertyAssignment(propertyNode)) continue;
      let used = false;
      visit(propertyNode.initializer, (reference) => {
        if ((ts.isJsxSelfClosingElement(reference) || ts.isJsxOpeningElement(reference)) && reference.tagName.getText() === local) used = true;
        if (ts.isCallExpression(reference) && reference.expression.getText() === local) used = true;
      });
      if (used) slots.push(propertyNode.name.getText().replace(/^['\"]|['\"]$/g, ""));
    }
    if (slots.length !== 1) throw new Error(`composite dependency ${name} must render in exactly one returned prop slot; found ${slots.join(",") || "none"}`);
    children.push({ name, slot: slots[0] });
  });
  return children;
}

function parseManifest(file) {
  const source = sourceFile(file);
  const list = variable(source, "KIT_MANIFEST");
  if (!ts.isArrayLiteralExpression(list)) throw new Error("KIT_MANIFEST must be a static array");
  const relations = [];
  const entries = list.elements.map((node) => {
    const name = literal(property(node, "name"));
    const aliases = property(node, "aliases")?.elements.map(literal) ?? [];
    for (const { name: child, slot } of compositionChildren(property(node, "compose"))) relations.push({ child, parent: name, slot, via: "compose" });
    return { name, aliases };
  });
  const groups = variable(source, "KIT_GROUPS").elements.map((node) => ({ id: literal(property(node, "id")), label: literal(property(node, "label")) }));
  return { entries, relations, subNames: [...new Set(relations.map(({ child }) => child))].sort(), groups };
}

/** The scroll snippet the gate runs before each per-group screenshot: it finds
 * the group heading in the page and scrolls the gallery's scroller to it.
 *
 * S2-D (#528): the gallery's sg AppShell rail carries the same KIT_GROUPS
 * labels, and the rail's own nav Scroll comes first in DOM order. Scope the
 * heading lookup to the shell's fill content region when that exists so
 * the group shots scroll the gallery, not the rail; the before (no AppShell)
 * build keeps the old whole-document lookup. */
function scrollScript(label) {
  return `(() => {
  const label = ${JSON.stringify(label)};
  // sg-v2.0.0 renamed AppShell contentMode "fullBleed" to "fill" and the
  // fill container testID to sg-shell-fill (the old sg-shell-fullbleed is gone).
  const surface = document.querySelector('[data-testid="sg-shell-fill"]');
  const scope = surface || document;
  const el = [...scope.querySelectorAll("div,span,p")].find((e) => (e.textContent || "").trim() === label)
    || [...document.querySelectorAll("div,span,p")].find((e) => (e.textContent || "").trim() === label);
  if (!el) return "no-section: " + label;
  const scroller = (surface ? surface.querySelector(".nsh-scroll") : null) || el.closest(".nsh-scroll") || document.querySelector(".nsh-scroll");
  if (!scroller) return "no-scroller";
  const r = el.getBoundingClientRect();
  const sr = scroller.getBoundingClientRect();
  scroller.scrollTop += Math.round(r.top - sr.top) - 12;
  return String(scroller.scrollTop);
})()`;
}

// ---------------------------------------------------------------------------
// Writing kit-registry.generated.tsx

function importSpecifier(modulePath) {
  const relative = path.relative(HERE, modulePath).split(path.sep).join("/");
  return relative.replace(/\.tsx?$/, "");
}

function validRationale(value) {
  return typeof value === "string" && value.trim().length > 0;
}

function parseExcludedExports(manifest) {
  const source = sourceFile(manifest);
  const manifestNode = variable(source, "COMPONENTS_PREVIEW_MANIFEST");
  const entriesNode = property(manifestNode, "entries");
  if (!ts.isIdentifier(entriesNode) || entriesNode.text !== "COMPONENTS_MANIFEST") throw new Error("COMPONENTS_PREVIEW_MANIFEST.entries must reference COMPONENTS_MANIFEST");
  const componentEntries = variable(source, "COMPONENTS_MANIFEST");
  if (!ts.isArrayLiteralExpression(componentEntries)) throw new Error("COMPONENTS_MANIFEST must be a static array expression");
  const includesKitEntries = componentEntries.elements.some((entry) => ts.isSpreadElement(entry) && ts.isCallExpression(entry.expression) && ts.isPropertyAccessExpression(entry.expression.expression) && ts.isIdentifier(entry.expression.expression.expression) && entry.expression.expression.expression.text === "KIT_MANIFEST" && entry.expression.expression.name.text === "map");
  const includesPreviewEntries = componentEntries.elements.some((entry) => ts.isSpreadElement(entry) && ts.isIdentifier(entry.expression) && entry.expression.text === "PREVIEW_MANIFEST");
  if (!includesKitEntries || !includesPreviewEntries) throw new Error("COMPONENTS_MANIFEST must combine KIT_MANIFEST and PREVIEW_MANIFEST entries");
  let excludedNode = property(manifestNode, "excludedExports");
  if (ts.isIdentifier(excludedNode)) excludedNode = variable(source, excludedNode.text);
  if (!ts.isObjectLiteralExpression(excludedNode)) throw new Error("COMPONENTS_PREVIEW_MANIFEST.excludedExports must be a static object");
  const exclusions = new Map();
  for (const node of excludedNode.properties) {
    const name = node.name.getText().replace(/^["']|["']$/g, "");
    if (exclusions.has(name)) throw new Error(`duplicate exclusion: ${name}`);
    exclusions.set(name, literal(node.initializer));
  }
  // 显式 renderer 关系还必须通过真实运行时引用验证；平铺名称不能证明覆盖。
  const childrenNode = variable(source, "KIT_COMPOSITE_CHILDREN");
  if (!ts.isArrayLiteralExpression(childrenNode)) throw new Error("KIT_COMPOSITE_CHILDREN must be an array");
  const children = childrenNode.elements.map((node) => ({ parent: literal(property(node, "parent")), child: literal(property(node, "child")), via: "renderer" }));
  return { exclusions, children };
}

/** 只走运行时引用；类型注解、import 声明和说明文字不能证明 child 可达。 */
function runtimeReferences(symbol, checker) {
  const references = new Set();
  for (const declaration of symbol?.declarations ?? []) {
    const body = declaration.body ?? declaration.initializer;
    if (!body) continue;
    const walk = (node) => {
      if (ts.isTypeNode(node)) return;
      if (ts.isIdentifier(node) && !(node.parent.name === node && (ts.isPropertyAssignment(node.parent) || ts.isVariableDeclaration(node.parent)))) {
        const target = unalias(checker, checker.getSymbolAtLocation(node));
        if (target && target !== symbol) references.add(target);
      }
      ts.forEachChild(node, walk);
    };
    walk(body);
  }
  return references;
}
function consumesProp(symbol, propName) {
  let consumed = false;
  for (const declaration of symbol?.declarations ?? []) {
    const body = declaration.body ?? declaration.initializer;
    if (!body) continue;
    visit(body, (node) => {
      if (ts.isPropertyAccessExpression(node) && node.name.text === propName && ts.isIdentifier(node.expression) && node.expression.text === "props") consumed = true;
      if (ts.isElementAccessExpression(node) && ts.isIdentifier(node.expression) && node.expression.text === "props" && ts.isStringLiteralLike(node.argumentExpression) && node.argumentExpression.text === propName) consumed = true;
    });
  }
  return consumed;
}

function runtimeReaches(parent, child, checker, seen = new Set()) {
  if (!parent || !child || seen.has(parent)) return false;
  seen.add(parent);
  for (const reference of runtimeReferences(parent, checker)) {
    if (reference === child || runtimeReaches(reference, child, checker, seen)) return true;
  }
  return false;
}

function renderable(symbol, checker, seen = new Set()) {
  if (!symbol || seen.has(symbol)) return false;
  seen.add(symbol);
  for (const declaration of symbol.declarations ?? []) {
    const type = declaration.type?.getText() ?? "";
    if (/\bJSX\.Element\b/.test(type)) return true;
    let jsx = false;
    const body = declaration.body ?? declaration.initializer;
    if (body) visit(body, (node) => { if (ts.isJsxElement(node) || ts.isJsxSelfClosingElement(node) || ts.isJsxFragment(node)) jsx = true; });
    if (jsx) return true;
  }
  // 包装函数返回别的组件也不可伪装成 utility exclusion。
  for (const reference of runtimeReferences(symbol, checker)) {
    if (renderable(reference, checker, seen)) return true;
  }
  return false;
}

function inventory(modules, barrel, manifest, previewManifest) {
  const publicExports = modules.get(barrel).found;
  const { entries, relations, groups } = parseManifest(manifest);
  const { exclusions, children } = parseExcludedExports(previewManifest);
  const typeOnlyPublic = modules.get(barrel).typeExports;
  const typeOnlyAudit = [...typeOnlyPublic].map(([name, info]) => ({ name, targetIsValue: Boolean(info.flags & ts.SymbolFlags.Value), targetFlags: info.flags, declarations: info.declarations.map((node) => ({ file: node.getSourceFile().fileName, text: node.getText() })) }));
  console.log(`kit-type-only-audit: count=${typeOnlyPublic.size} names=${JSON.stringify(typeOnlyAudit)}`);
  const entryNames = new Set();
  const aliasNames = new Set();
  for (const entry of entries) {
    for (const name of [entry.name, ...entry.aliases]) {
      // Resizable 是非公开逻辑名称；它的真实公开 alias 单独计数。
      if (!publicExports.has(name)) {
        if (name !== entry.name || !entry.aliases.some((alias) => publicExports.has(alias))) throw new Error(`manifest name is not public: ${name}`);
        continue;
      }
      if (entryNames.has(name) || aliasNames.has(name)) throw new Error(`duplicate manifest name: ${name}`);
      if (!renderable(publicExports.get(name).symbol, modules.checker)) throw new Error(`non-renderable public export cannot be a preview entry or alias: ${name}`);
      (name === entry.name ? entryNames : aliasNames).add(name);
    }
  }
  const manifestNames = new Set([...entryNames, ...aliasNames]);
  const childNames = new Set();
  const reachableRelations = [];
  const pending = [...relations, ...children];
  const reachable = new Set(manifestNames);
  for (const entry of entries) if (entry.aliases.some((alias) => reachable.has(alias))) reachable.add(entry.name);
  while (pending.length) {
    const index = pending.findIndex(({ parent }) => reachable.has(parent));
    if (index < 0) throw new Error(`unreachable composite parents: ${JSON.stringify(pending)}`);
    const [relation] = pending.splice(index, 1);
    const { child, parent, via } = relation;
    if (!publicExports.has(child)) throw new Error(`composite child is not public: ${child}`);
    if (!renderable(publicExports.get(child).symbol, modules.checker)) throw new Error(`non-renderable export cannot be a composite child: ${child}`);
    if (via === "compose") {
      const entry = entries.find((candidate) => candidate.name === parent);
      const parentSymbol = publicExports.get(parent)?.symbol ?? entry?.aliases.map((alias) => publicExports.get(alias)?.symbol).find(Boolean);
      if (!consumesProp(parentSymbol, relation.slot)) throw new Error(`composite child slot is not consumed by renderer: ${parent}.${relation.slot} -> ${child}`);
    }
    if (via === "renderer") {
      const entry = entries.find((entry) => entry.name === parent);
      const parentSymbol = publicExports.get(parent)?.symbol ?? entry?.aliases.map((alias) => publicExports.get(alias)?.symbol).find(Boolean);
      if (!runtimeReaches(parentSymbol, publicExports.get(child).symbol, modules.checker)) throw new Error(`composite child not used by renderer: ${parent} -> ${child}`);
    }
    reachable.add(child);
    reachableRelations.push(relation);
    // entry 同时用作另一个 demo 的内容不是第二个分类。
    if (!manifestNames.has(child)) childNames.add(child);
  }
  const publicExclusions = new Map();
  const publicTypeOnly = new Map();
  const rationalePathRoot = path.resolve(HERE, "../..");
  for (const [name, rationale] of exclusions) {
    if (typeOnlyPublic.has(name)) {
      const info = typeOnlyPublic.get(name);
      if (info.flags & ts.SymbolFlags.Value) throw new Error(`type-only exclusion resolves to a runtime value: ${name}`);
      if (!validRationale(rationale)) throw new Error(`empty type-only exclusion rationale: ${name}`);
      const declarations = info.declarations.map((node) => { const sourceFile = node.getSourceFile().fileName; const relative = path.relative(rationalePathRoot, sourceFile); return { file: relative.startsWith("..") ? path.basename(sourceFile) : relative.split(path.sep).join("/"), kind: ts.SyntaxKind[node.kind] }; });
      const expectedKinds = new Set(declarations.map(({ kind }) => kind === "InterfaceDeclaration" ? "interface" : kind === "TypeAliasDeclaration" ? "type alias" : "unsupported"));
      if (expectedKinds.size !== 1 || expectedKinds.has("unsupported")) throw new Error(`unsupported type-only declaration kind: ${name} (${[...expectedKinds].join(",")})`);
      const kind = [...expectedKinds][0];
      for (const declaration of declarations) if (!(rationale.toLowerCase().includes(kind) && rationale.includes(`declared by ${declaration.file}`))) throw new Error(`type-only exclusion rationale disagrees with declaration kind/file: ${name} expected ${kind} declared by ${declaration.file}`);
      publicTypeOnly.set(name, { rationale, declarations });
      continue;
    }
    if (!publicExports.has(name)) throw new Error(`stale or non-public exclusion: ${name}`);
    if (renderable(publicExports.get(name).symbol, modules.checker)) throw new Error(`renderable export cannot be excluded: ${name}`);
    publicExclusions.set(name, rationale);
  }
  for (const name of typeOnlyPublic.keys()) if (!publicTypeOnly.has(name)) throw new Error(`unclassified public type-only export: ${name}`);
  console.log(`kit-classification-audit: public=${publicExports.size} entries=${entryNames.size} aliases=${aliasNames.size} children=${childNames.size} exclusions=${publicExclusions.size} relations=${reachableRelations.length}`);
  const audit = { public: publicExports.size, publicNames: [...publicExports.keys()].sort(), entries: [...entryNames].sort(), aliases: [...aliasNames].sort(), children: [...childNames].sort(), exclusions: Object.fromEntries([...publicExclusions].sort()), relations: reachableRelations };
  console.log(`kit-classification: ${JSON.stringify(audit)}`);
  validateClassification([...publicExports.keys()], manifestNames, childNames, publicExclusions);
  for (const name of aliasNames) if (!renderable(publicExports.get(name).symbol, modules.checker)) throw new Error(`public alias is not a renderer: ${name}`);
  return { entries, manifestNames, subNames: [...new Set(relations.map(({ child }) => child))].sort(), groups, audit, typeOnlyAudit: Object.fromEntries([...publicTypeOnly].sort(([a], [b]) => a.localeCompare(b))) };
}

function validateClassification(publicNames, manifestNames, childNames, exclusions) {
  const buckets = [manifestNames, childNames, new Set(exclusions.keys())];
  const overlap = [];
  for (let i = 0; i < buckets.length; i++) for (let j = i + 1; j < buckets.length; j++) {
    for (const name of buckets[i]) if (buckets[j].has(name)) overlap.push(name);
  }
  if (overlap.length) throw new Error(`overlapping export classifications: ${[...new Set(overlap)].sort().join(", ")}`);
  for (const [name, rationale] of exclusions) if (!validRationale(rationale)) throw new Error(`empty exclusion rationale: ${name}`);
  const classified = new Set([...manifestNames, ...childNames, ...exclusions.keys()]);
  const unclassified = unclassifiedExports(publicNames, classified);
  if (unclassified.length) throw new Error(`unclassified public kit exports (${unclassified.length}): ${unclassified.join(", ")}`);
  return classified;
}

function unclassifiedExports(publicNames, classified) {
  return publicNames.filter((name) => !classified.has(name));
}

function classificationSelfTest() {
  const fixture = fs.mkdtempSync(path.join(os.tmpdir(), "kit-classification-"));
  try {
    const write = (name, value) => fs.writeFileSync(path.join(fixture, name), value);
    write("parts.tsx", 'export const Child = () => <span />; export const Parent = (props: { children?: JSX.Element; menu?: JSX.Element }) => <section>{props.children}{props.menu}</section>; export const InlineParent = () => <RendererChild />; export const RendererChild = () => <small />; export const ContextMenu = (props: { menu?: JSX.Element }) => <div>{props.menu}</div>; export const DropdownMenu = (props: { children?: JSX.Element }) => <div>{props.children}</div>; export const token = 1; export const color = {}; export const WORKSPACE_SIDEBAR_MAX_RATIO = 0.5; export const clampWorkspaceSidebarWidth = (value: number) => value; export type OnlyType = { value: string };');
    write("private.tsx", 'export const PrivateLocal = () => <aside />;');
    write("star.ts", 'export * from "./parts";');
    write("index.ts", 'export * from "./star"; import { Parent as Local } from "./parts"; export { Local as Alias }; export {\n Child as Multiline\n} from "./parts"; export type { OnlyType } from "./parts";');
    const manifest = path.join(fixture, "manifest.tsx");
    const preview = path.join(fixture, "inventory.ts");
    const base = 'export const KIT_GROUPS = []; export const KIT_MANIFEST = [{ name: "Parent", aliases: ["Alias", "Multiline"], compose: (need) => { const Child = need("Child"); return { children: <Child /> }; } }, { name: "InlineParent" }, { name: "ContextMenu", compose: (need) => { const Child = need("Child"); return { menu: <Child /> }; } }, { name: "DropdownMenu", compose: (need) => { const Child = need("Child"); return { children: <Child /> }; } }];';
    const componentManifest = 'export const COMPONENTS_MANIFEST = [...KIT_MANIFEST.map((entry) => entry), ...PREVIEW_MANIFEST]; export const COMPONENTS_PREVIEW_MANIFEST = { entries: COMPONENTS_MANIFEST, excludedExports: EXCLUDED_KIT_EXPORTS };';
    const typeRationale = "Type alias declared by parts.tsx; no runtime value or renderer.";
    const exclusions = (reason = "Static numeric token.", children = [{ parent: "InlineParent", child: "RendererChild" }], onlyTypeReason = typeRationale) => `export const KIT_COMPOSITE_CHILDREN = ${JSON.stringify(children)}; export const EXCLUDED_KIT_EXPORTS = { token: ${JSON.stringify(reason)}, color: "design token map", WORKSPACE_SIDEBAR_MAX_RATIO: "layout ratio constant", clampWorkspaceSidebarWidth: "layout helper function", OnlyType: ${JSON.stringify(onlyTypeReason)} }; ${componentManifest}`;
    write("manifest.tsx", base);
    write("inventory.ts", exclusions());
    const run = () => { const modules = scanKit(fixture); return inventory(modules, findBarrel(fixture), manifest, preview); };
    const result = run();
    if (JSON.stringify(result.audit.publicNames) !== JSON.stringify(["Alias", "Child", "ContextMenu", "DropdownMenu", "InlineParent", "Multiline", "Parent", "RendererChild", "WORKSPACE_SIDEBAR_MAX_RATIO", "clampWorkspaceSidebarWidth", "color", "token"])) throw new Error("compiler fixture public graph mismatch");
    const relationResult = run();
    if (!relationResult.audit.relations.some(({ parent, child, slot }) => parent === "Parent" && child === "Child" && slot === "children")) throw new Error("composition slot fixture failed to accept a consumed child");
    write("inventory.ts", exclusions("Static numeric token.", [{ parent: "InlineParent", child: "RendererChild" }]));
    const rendererRelationResult = run();
    if (!rendererRelationResult.audit.relations.some(({ parent, child }) => parent === "InlineParent" && child === "RendererChild")) throw new Error("renderer relation fixture failed to accept a used child");
    const rejects = (label, expected, mutate, restore) => {
      mutate();
      try {
        let error;
        try { run(); } catch (caught) { error = caught; }
        if (!error || !expected.test(error.message)) throw new Error(`${label}: wrong failure: ${error?.message ?? "accepted"}`);
        console.log(`compiler-fixture: PASS ${label} (${error.message})`);
      } finally { restore(); }
    };
    rejects("ContextMenu menu slot removed", /composite child slot is not consumed by renderer: ContextMenu.menu/, () => write("parts.tsx", fs.readFileSync(path.join(fixture, "parts.tsx"), "utf8").replace("export const ContextMenu = (props: { menu?: JSX.Element }) => <div>{props.menu}</div>", "export const ContextMenu = (_props: { menu?: JSX.Element }) => <div />")), () => write("parts.tsx", 'export const Child = () => <span />; export const Parent = (props: { children?: JSX.Element; menu?: JSX.Element }) => <section>{props.children}{props.menu}</section>; export const InlineParent = () => <RendererChild />; export const RendererChild = () => <small />; export const ContextMenu = (props: { menu?: JSX.Element }) => <div>{props.menu}</div>; export const DropdownMenu = (props: { children?: JSX.Element }) => <div>{props.children}</div>; export const token = 1; export const color = {}; export const WORKSPACE_SIDEBAR_MAX_RATIO = 0.5; export const clampWorkspaceSidebarWidth = (value: number) => value; export type OnlyType = { value: string };'));
    rejects("DropdownMenu children slot removed", /composite child slot is not consumed by renderer: DropdownMenu.children/, () => write("parts.tsx", fs.readFileSync(path.join(fixture, "parts.tsx"), "utf8").replace("export const DropdownMenu = (props: { children?: JSX.Element }) => <div>{props.children}</div>", "export const DropdownMenu = (_props: { children?: JSX.Element }) => <div />")), () => write("parts.tsx", 'export const Child = () => <span />; export const Parent = (props: { children?: JSX.Element; menu?: JSX.Element }) => <section>{props.children}{props.menu}</section>; export const InlineParent = () => <RendererChild />; export const RendererChild = () => <small />; export const ContextMenu = (props: { menu?: JSX.Element }) => <div>{props.menu}</div>; export const DropdownMenu = (props: { children?: JSX.Element }) => <div>{props.children}</div>; export const token = 1; export const color = {}; export const WORKSPACE_SIDEBAR_MAX_RATIO = 0.5; export const clampWorkspaceSidebarWidth = (value: number) => value; export type OnlyType = { value: string };'));
    for (const name of ["color", "WORKSPACE_SIDEBAR_MAX_RATIO", "clampWorkspaceSidebarWidth"]) {
      rejects(`non-renderable entry ${name}`, new RegExp(`non-renderable public export cannot be a preview entry or alias: ${name}`), () => write("manifest.tsx", base.replace('{ name: "InlineParent" }', `{ name: "${name}" }`)), () => write("manifest.tsx", base));
      rejects(`non-renderable composite child ${name}`, new RegExp(`non-renderable export cannot be a composite child: ${name}`), () => write("inventory.ts", exclusions("Static numeric token.", [{ parent: "InlineParent", child: name }])), () => write("inventory.ts", exclusions()));
    }
    write("manifest.tsx", base);
    write("inventory.ts", exclusions());
    rejects("new renderable", /unclassified.*Added/, () => write("parts.tsx", fs.readFileSync(path.join(fixture, "parts.tsx"), "utf8") + ' export const Added = () => <div />;'), () => write("parts.tsx", 'export const Child = () => <span />; export const Parent = (props: { children?: JSX.Element; menu?: JSX.Element }) => <section>{props.children}{props.menu}</section>; export const InlineParent = () => <RendererChild />; export const RendererChild = () => <small />; export const ContextMenu = (props: { menu?: JSX.Element }) => <div>{props.menu}</div>; export const DropdownMenu = (props: { children?: JSX.Element }) => <div>{props.children}</div>; export const token = 1; export const color = {}; export const WORKSPACE_SIDEBAR_MAX_RATIO = 0.5; export const clampWorkspaceSidebarWidth = (value: number) => value; export type OnlyType = { value: string };'));
    rejects("missing child relation", /unclassified.*Child/, () => write("manifest.tsx", 'export const KIT_GROUPS = []; export const KIT_MANIFEST = [{ name: "Parent", aliases: ["Alias", "Multiline"] }, { name: "InlineParent" }];'), () => write("manifest.tsx", base));
    rejects("type-only rationale kind mismatch", /rationale disagrees with declaration kind\/file.*OnlyType/, () => write("inventory.ts", exclusions("Static numeric token.", [], typeRationale.replace("Type alias declared by", "Interface declared by"))), () => write("inventory.ts", exclusions()));
    rejects("type-only rationale source mismatch", /rationale disagrees with declaration kind\/file.*OnlyType/, () => write("inventory.ts", exclusions("Static numeric token.", [], typeRationale.replace("parts.tsx", "other.tsx"))), () => write("inventory.ts", exclusions()));
    rejects("empty exclusion", /empty exclusion/, () => write("inventory.ts", exclusions(" ")), () => write("inventory.ts", exclusions()));
    rejects("overlap", /duplicate manifest name|overlapping/, () => write("manifest.tsx", base.replace('{ name: "InlineParent" }', '{ name: "InlineParent", aliases: ["Parent"] }')), () => write("manifest.tsx", base));
    rejects("renderable exclusion", /renderable export cannot be excluded/, () => write("inventory.ts", exclusions().replace('token:', 'Child: "not allowed", token:')), () => write("inventory.ts", exclusions()));
    rejects("manifest entries not canonical", /entries must reference COMPONENTS_MANIFEST/, () => write("inventory.ts", exclusions().replace('entries: COMPONENTS_MANIFEST', 'entries: []')), () => write("inventory.ts", exclusions()));
    console.log("compiler-fixture: PASS export-star, local alias, multiline re-export, type-only ignored, nonpublic local ignored");
  } finally { fs.rmSync(fixture, { recursive: true, force: true }); }
  const publicNames = ["Button", "CardHeader", "color"];
  validateClassification(publicNames, new Set(["Button"]), new Set(["CardHeader"]), new Map([["color", "Design token map; not a renderable component."]]));
  for (const [label, run] of [
    ["unclassified public renderable", () => validateClassification([...publicNames, "AddedPublicExport"], new Set(["Button"]), new Set(["CardHeader"]), new Map([["color", "Design token map; not a renderable component."]]))],
    ["overlapping classifications", () => validateClassification(publicNames, new Set(["Button"]), new Set(["Button", "CardHeader"]), new Map([["color", "Design token map; not a renderable component."]]))],
    ["empty exclusion rationale", () => validateClassification(publicNames, new Set(["Button"]), new Set(["CardHeader"]), new Map([["color", " "]]))],
  ]) {
    let failed = false;
    try { run(); } catch { failed = true; }
    if (!failed) throw new Error(`${label} negative control failed`);
  }
  console.log("kit-classification-self-test: PASS (generation gate accepts exact partition and rejects unknown, overlap, empty rationale)");
}

function generate({ kit, manifest, out, preview = DEFAULT_PREVIEW }) {
  // The preview manifest is an input to the kit inventory too (exclusions and
  // composite children are declared there). Name the missing file here rather
  // than letting an ENOENT surface from deep inside the parser.
  if (!fs.existsSync(path.join(preview, "preview-manifest.tsx"))) {
    throw new Error(`preview manifest is missing: ${path.relative(HERE, path.join(preview, "preview-manifest.tsx"))}`);
  }
  const modules = scanKit(kit);
  const barrel = findBarrel(kit);
  const resolution = new Map(); // name -> { file, via, ambiguous: string[] }
  const all = new Map(); // name -> [files that mention it]

  for (const [file, exports] of modules) {
    for (const [name] of exports.found) {
      if (!all.has(name)) all.set(name, []);
      all.get(name).push(file);
    }
  }

  for (const [name, files] of all) {
    const viaBarrel = modules.get(barrel).found.has(name);
    const sorted = [...files].sort((a, b) => a.length - b.length || a.localeCompare(b));
    resolution.set(name, { file: viaBarrel ? barrel : sorted[0], via: viaBarrel ? "barrel" : "direct", ambiguous: [] });
  }
  const names = [...resolution.keys()].sort((a, b) => a.localeCompare(b));
  const { entries: manifestEntries, manifestNames, subNames, groups, audit, typeOnlyAudit } = inventory(modules, barrel, manifest, path.join(preview, "preview-manifest.tsx"));

  // Only what the manifest (an alias, or a composite's `need("..."))
  // render is imported: a kit module nothing here needs must not be able to
  // break the gallery's build.
  const needed = new Set([...manifestNames, ...subNames]);
  const imported = names.filter((name) => needed.has(name));
  const unlisted = names.filter((name) => !needed.has(name));
  const missingSubs = subNames.filter((name) => !resolution.has(name));

  const body = [];
  body.push("// GENERATED by web/kit/gen-registry.mjs — do not edit by hand.");
  body.push("// Re-run: node web/kit/gen-registry.mjs");
  body.push("//");
  body.push("// The kit exports the gallery's manifest can render, imported here. A");
  body.push('// manifest name this file does not carry renders as "missing: <name>" — that');
  body.push("// is the kit's door, not a gallery bug: land the component, re-run the gate.");
  body.push("// Every other export the kit has is only listed (kitUnlisted), not imported:");
  body.push("// a module no manifest entry needs cannot break the gallery's build.");
  body.push(`// kit:      ${path.relative(HERE, kit).split(path.sep).join("/")}`);
  body.push(`// barrel:   ${barrel ? `${importSpecifier(barrel)} (public exit)` : "none (no index.ts)"}`);
  body.push(`// public runtime exports: ${audit.public}; scanned module value names: ${names.length} (imported ${imported.length}, unlisted ${unlisted.length})`);
  if (subNames.length > 0) body.push(`// composite sub-components: ${subNames.length}${missingSubs.length ? ` (missing ${missingSubs.join(", ")})` : ""}`);
  const ambiguous = imported.filter((name) => resolution.get(name).ambiguous.length > 0);
  if (ambiguous.length > 0) {
    body.push(`// defined in more than one module (the shortest path wins, others listed):`);
    for (const name of ambiguous.slice(0, 12)) {
      const others = resolution.get(name).ambiguous.map((file) => importSpecifier(file)).join(", ");
      body.push(`//   ${name}: also in ${others}`);
    }
    if (ambiguous.length > 12) body.push(`//   … and ${ambiguous.length - 12} more`);
  }
  body.push("");
  imported.forEach((name, index) => {
    const { file, via } = resolution.get(name);
    body.push(`import { ${name} as kit${index} } from "${importSpecifier(file)}";${via === "direct" && barrel ? " // direct (not re-exported by the barrel)" : ""}`);
  });
  body.push("");
  body.push("/** name -> the export, for the gallery's dynamic render. */");
  body.push("export const kitComponents: Record<string, unknown> = {");
  imported.forEach((name, index) => body.push(`  ${JSON.stringify(name)}: kit${index},`));
  body.push("};");
  body.push("");
  body.push("/** name -> the module it came from (shown in the gallery's source line). */");
  body.push("export const kitComponentSources: Record<string, string> = {");
  for (const name of imported) body.push(`  ${JSON.stringify(name)}: ${JSON.stringify(importSpecifier(resolution.get(name).file))},`);
  body.push("};");
  body.push("");
  body.push("/** Exact public-barrel inventory: runtime values and compiler-only type exports. */");
  body.push(`export const kitPublicInventory = ${JSON.stringify({ runtime: audit.public, typeOnly: typeOnlyAudit })} as const;`);
  body.push("");
  body.push("/** name -> whether it came from the public exit or a module directly. */");
  body.push("export const kitComponentVia: Record<string, string> = {");
  for (const name of imported) body.push(`  ${JSON.stringify(name)}: ${JSON.stringify(resolution.get(name).via)},`);
  body.push("};");
  body.push("");
  body.push(`export const kitBarrelPresent: boolean = ${barrel ? "true" : "false"};`);
  body.push("");
  body.push("/** Every value name the kit exports (imported or not). */");
  body.push("export const kitDetected: string[] = [");
  for (const name of names) body.push(`  ${JSON.stringify(name)},`);
  body.push("];");
  body.push("");
  body.push("/** Detected exports no manifest entry (or alias) names. */");
  body.push("export const kitUnlisted: string[] = [");
  for (const name of unlisted) body.push(`  ${JSON.stringify(name)},`);
  body.push("];");
  body.push("");
  body.push("/** The sub-components the manifest's composite demos ask for. */");
  body.push("export const kitSubComponents: string[] = [");
  for (const name of subNames) body.push(`  ${JSON.stringify(name)},`);
  body.push("];");

  fs.writeFileSync(out, `${body.join("\n")}\n`);

  const resolvedManifest = manifestEntries.filter((entry) =>
    [entry.name, ...entry.aliases].some((candidate) => resolution.has(candidate)),
  );
  const missing = manifestEntries
    .filter((entry) => !resolvedManifest.includes(entry))
    .map((entry) => entry.name);

  return {
    audit,
    resolution,
    groups,
    names,
    imported,
    manifestEntries,
    missing,
    missingSubs,
    unlisted,
    subNames,
    barrel,
    kitPresent: modules.size > 0,
  };
}

// ---------------------------------------------------------------------------
// The page probe (agent-browser eval --stdin) and its assertion

/** The probe runs in the page: it returns the page text and, per manifest
 * entry, its title label's box and whether a hard-clipping ancestor cuts it. */
function probeScript(manifest) {
  const names = manifest.map((entry) => entry.name);
  return `(() => {
  const names = ${JSON.stringify(names)};
  const inspect = (el) => {
    const rect = el.getBoundingClientRect();
    let cutX = false;
    let cutY = false;
    let scrollableX = false;
    let scrollableY = false;
    for (let a = el.parentElement; a; a = a.parentElement) {
      // A scroller anywhere around the label can bring it into view: a cut by
      // an outer clipper (the app root clips, the inner Scroll scrolls) is not
      // a layout defect.
      if (a.scrollWidth > a.clientWidth + 1) scrollableX = true;
      if (a.scrollHeight > a.clientHeight + 1) scrollableY = true;
      const s = getComputedStyle(a);
      const hides = (v) => v === "hidden" || v === "clip";
      if (hides(s.overflow) || hides(s.overflowX) || hides(s.overflowY)) {
        const r = a.getBoundingClientRect();
        if (rect.left < r.left - 1 || rect.right > r.right + 1) cutX = true;
        if (rect.top < r.top - 1 || rect.bottom > r.bottom + 1) cutY = true;
      }
    }
    // Clipped: a hard cut with nothing to scroll, or the label's own text
    // truncated inside its box.
    const clipped = (cutX && !scrollableX) || (cutY && !scrollableY) || el.scrollWidth > el.clientWidth + 1;
    return { w: Math.round(rect.width), h: Math.round(rect.height), x: Math.round(rect.left), y: Math.round(rect.top), clipped };
  };
  const labelFor = (name) => {
    const all = document.querySelectorAll("div, span, p, button, h1, h2, h3, h4, li, td, th, label, a");
    for (const el of all) {
      if ((el.textContent || "").trim() !== name) continue;
      let nested = false;
      for (const child of el.children) {
        if ((child.textContent || "").trim() === name) { nested = true; break; }
      }
      if (!nested) return el;
    }
    return null;
  };
  const labels = {};
  for (const name of names) {
    const el = labelFor(name);
    labels[name] = el ? inspect(el) : null;
  }
  const doc = document.documentElement;
  const body = document.body;
  return JSON.stringify({
    innerWidth: window.innerWidth,
    innerHeight: window.innerHeight,
    scrollWidth: Math.max(doc ? doc.scrollWidth : 0, body ? body.scrollWidth : 0),
    scrollHeight: Math.max(doc ? doc.scrollHeight : 0, body ? body.scrollHeight : 0),
    innerText: body ? body.innerText : "",
    labels,
  });
})()`;
}

/** `agent-browser eval` prints the probe's JSON string, quoted; unwrap it. */
function parseDump(raw) {
  let value = JSON.parse(raw);
  if (typeof value === "string") value = JSON.parse(value);
  return value;
}

/** The gate's coverage assertion over the probe dumps (one per viewport). */
function assertPages(files, manifest, subNames = []) {
  const problems = [];
  const lines = [];
  for (const file of files) {
    let page;
    try {
      page = parseDump(fs.readFileSync(file, "utf8"));
    } catch (error) {
      problems.push(`${path.basename(file)}: unreadable probe dump (${error.message})`);
      continue;
    }
    const text = String(page.innerText ?? "");
    if (!text.includes("Keel UI Kit Gallery")) problems.push(`${path.basename(file)}: the gallery page did not render`);
    for (const name of subNames) {
      if (text.includes(`missing child: ${name}`)) {
        problems.push(`${path.basename(file)}: composite sub-component ${name} — web/src/ui/kit does not export it (card: "missing child: ${name}")`);
      }
    }
    const overflow = Number(page.scrollWidth ?? 0) - Number(page.innerWidth ?? 0);
    if (overflow > 2) problems.push(`${path.basename(file)}: page overflows horizontally by ${overflow}px (scrollWidth ${page.scrollWidth} > innerWidth ${page.innerWidth})`);
    let absent = 0;
    let missing = 0;
    let clipped = 0;
    let outside = 0;
    let compound = 0;
    for (const entry of manifest) {
      const candidates = [entry.name, ...entry.aliases];
      if (!candidates.some((candidate) => text.includes(candidate))) {
        absent++;
        problems.push(`${path.basename(file)}: ${entry.name} — no text on the page`);
        continue;
      }
      if (text.includes(`missing: ${entry.name}`)) {
        missing++;
        problems.push(`${path.basename(file)}: ${entry.name} — missing from web/src/ui/kit (card: "missing: ${entry.name}")`);
        continue;
      }
      if (text.includes(`compound: ${entry.name}`)) compound++;
      const box = (page.labels ?? {})[entry.name];
      if (!box) {
        problems.push(`${path.basename(file)}: ${entry.name} — its title label has no element in the DOM`);
        continue;
      }
      if (box.w < 1 || box.h < 1) {
        clipped++;
        problems.push(`${path.basename(file)}: ${entry.name} — the title label measures ${box.w}x${box.h}`);
        continue;
      }
      if (box.x < -1 || box.x + box.w > Number(page.innerWidth ?? 0) + 1) {
        outside++;
        problems.push(`${path.basename(file)}: ${entry.name} — the title label sits outside the viewport horizontally (x ${box.x}..${box.x + box.w}, innerWidth ${page.innerWidth})`);
        continue;
      }
      if (box.clipped) {
        clipped++;
        problems.push(`${path.basename(file)}: ${entry.name} — the title label is cut by a clipping ancestor`);
      }
    }
    lines.push(
      `kit-coverage: ${path.basename(file)} ${page.innerWidth}x${page.innerHeight} labels=${manifest.length - absent}/${manifest.length} missing=${missing} clipped=${clipped} outside=${outside} compound=${compound} h-overflow=${overflow > 2 ? `${overflow}px` : "none"}`,
    );
  }
  return { problems, lines };
}

// ---------------------------------------------------------------------------

function generatePreview({ preview, manifest, previewOut, pagesOut = DEFAULT_PAGES_OUT }) {
  const previewManifest = path.join(preview, "preview-manifest.tsx");
  // No fallback to the kit manifest: `PREVIEW_MANIFEST` lives only in the
  // preview manifest, so reading the kit file here would parse it as the preview
  // inventory and emit a registry of the wrong entries (and hide the real
  // problem). A missing preview manifest is a hard error naming the path.
  if (!fs.existsSync(previewManifest)) throw new Error(`preview manifest is missing: ${path.relative(HERE, previewManifest)}`);
  const declaration = variable(sourceFile(previewManifest), "PREVIEW_MANIFEST");
  const names = [];
  visit(declaration, (node) => { if (ts.isPropertyAssignment(node) && node.name.getText() === "name") names.push(literal(node.initializer)); });
  const modules = scanKit(preview);
  const resolved = [];
  const missing = [];
  for (const name of names) {
    const candidates = [...modules].filter(([, value]) => value.found.has(name));
    if (candidates.length !== 1) {
      // A preview name with no single renderer export is a missing registry
      // entry, not a silent omission: the summary reports it and the exit is
      // non-zero.
      missing.push(name);
      continue;
    }
    const [file] = candidates[0];
    const specifier = `./${path.relative(preview, file).replace(/\.tsx?$/, "").split(path.sep).join("/")}`;
    resolved.push({ name, specifier });
  }
  // Page wrappers import production screens (and therefore the store); keeping
  // them in their own generated registry is what lets the kit-only host and the
  // kit gate stay free of product assets while the full preview host imports
  // both registries.
  const core = resolved.filter((item) => !item.specifier.startsWith("./pages/"));
  const pages = resolved.filter((item) => item.specifier.startsWith("./pages/"));
  const emit = (items, componentName, sourceName) => {
    const lines = ["// GENERATED by web/kit/gen-registry.mjs — do not edit by hand."];
    items.forEach((item, index) => {
      item.symbol = `${componentName}${index}`;
      lines.push(`import { ${item.name} as ${item.symbol} } from ${JSON.stringify(item.specifier)};`);
    });
    lines.push(`export const ${componentName}: Record<string, unknown> = {`);
    for (const item of items) lines.push(`  ${JSON.stringify(item.name)}: ${item.symbol},`);
    lines.push("};", `export const ${sourceName}: Record<string, string> = {`);
    for (const item of items) lines.push(`  ${JSON.stringify(item.name)}: ${JSON.stringify(item.specifier)},`);
    lines.push("};");
    return `${lines.join("\n")}\n`;
  };
  fs.mkdirSync(path.dirname(previewOut), { recursive: true });
  fs.writeFileSync(previewOut, emit(core, "previewComponents", "previewComponentSources"));
  fs.mkdirSync(path.dirname(pagesOut), { recursive: true });
  fs.writeFileSync(pagesOut, emit(pages, "pageComponents", "pageComponentSources"));
  return { names, resolved, missing, out: previewOut, pagesOut, core, pages };
}

// ---------------------------------------------------------------------------
// The machine-readable summary. `--check` and a plain generate print the same
// field names, so a gate reads one contract instead of two dialects; only
// freshness differs (a generate writes the files, a check compares them).

/** Kit registry summary lines, identical in check and generate mode. */
function kitSummary(generated) {
  const { names, imported, manifestEntries, missing, missingSubs, subNames, unlisted, barrel, kitPresent } = generated;
  return [
    `kit-registry: kit=${kitPresent ? "present" : "absent"} barrel=${barrel ? "yes" : "no"} exported=${names.length} imported=${imported.length}`,
    `kit-registry: manifest=${manifestEntries.length} missing=${missing.length} unlisted=${unlisted.length} sub=${subNames.length} sub-missing=${missingSubs.length}`,
  ];
}

/** Preview registry summary lines, identical in check and generate mode. */
function previewSummary(figures) {
  return `preview-registry: manifest=${figures.names.length} resolved=${figures.resolved.length} core=${figures.core.length} pages=${figures.pages.length} missing=${figures.missing.length}`;
}

/**
 * One freshness line naming all three generated registries. `stale` is the
 * NUMBER of stale registries (0..3), not a boolean collapsed to 1: a gate
 * reading the count can tell one from three.
 */
function freshnessSummary(kitFresh, previewFresh, pagesFresh) {
  const stale = (kitFresh ? 0 : 1) + (previewFresh ? 0 : 1) + (pagesFresh ? 0 : 1);
  return `registry-freshness: kit=${kitFresh ? "PASS" : "STALE"} preview=${previewFresh ? "PASS" : "STALE"} pages=${pagesFresh ? "PASS" : "STALE"} stale=${stale} check=isolated-temp`;
}

function main() {
  const args = parseArgs(process.argv.slice(2));
  if (args.selfTestClassification) {
    classificationSelfTest();
    return 0;
  }

  if (args.emitSection) {
    fs.writeFileSync(args.emitSection.file, `${scrollScript(args.emitSection.label)}\n`);
    console.log(`kit-scroll: wrote ${args.emitSection.file} for ${args.emitSection.label}`);
    return 0;
  }

  if (args.check) {
    const temp = fs.mkdtempSync(path.join(os.tmpdir(), "kit-registry-check-"));
    try {
      const tempKit = path.join(temp, "kit-registry.generated.tsx");
      const tempPreview = path.join(temp, "preview-registry.generated.tsx");
      const tempPages = path.join(temp, "pages-registry.generated.tsx");
      const generated = generate({ ...args, out: tempKit });
      const previewGenerated = generatePreview({ preview: args.preview, manifest: args.manifest, previewOut: tempPreview, pagesOut: tempPages });
      // 摘要先行：即使文件陈旧，门禁也先拿到同一份机器读数。
      for (const line of kitSummary(generated)) console.log(line);
      console.log(previewSummary(previewGenerated));
      const comparisons = [
        { label: "kit", actual: args.out, expected: tempKit },
        { label: "preview", actual: args.previewOut, expected: tempPreview },
        { label: "pages", actual: args.pagesOut, expected: tempPages },
      ];
      const stale = comparisons
        .map((comparison) => ({ ...comparison, fresh: fs.existsSync(comparison.actual) && fs.readFileSync(comparison.actual).equals(fs.readFileSync(comparison.expected)) }))
        .filter((comparison) => !comparison.fresh);
      console.log(freshnessSummary(!stale.some(({ label }) => label === "kit"), !stale.some(({ label }) => label === "preview"), !stale.some(({ label }) => label === "pages")));
      // 两类失败分开报：缺少 kit/preview 条目与生成文件陈旧都不是“新鲜”。
      const missing = previewGenerated.missing.length;
      if (missing) console.error(`preview-registry: missing renderers (${missing}): ${previewGenerated.missing.join(", ")}`);
      if (generated.missing.length) console.error(`kit-registry: manifest entries with no kit export (${generated.missing.length}): ${generated.missing.join(", ")}`);
      if (stale.length) console.error(`registry stale: ${stale.map(({ label, actual }) => `${label} (${path.relative(HERE, actual)})`).join(", ")}`);
      if (missing || generated.missing.length || stale.length) return 1;
      console.log("registry freshness: PASS (kit + preview + pages byte-identical; check generated in isolated temporary files)");
      return 0;
    } finally {
      fs.rmSync(temp, { recursive: true, force: true });
    }
  }
  const generated = generate(args);
  const previewGenerated = generatePreview({ preview: args.preview, manifest: args.manifest, previewOut: args.previewOut, pagesOut: args.pagesOut });

  if (args.emitSections) {
    fs.writeFileSync(args.emitSections, `${JSON.stringify(generated.groups, null, 2)}\n`);
    console.log(`kit-sections: wrote ${args.emitSections} (${generated.groups.length} groups)`);
    return 0;
  }

  if (args.emitEval) {
    fs.writeFileSync(args.emitEval, `${probeScript(generated.manifestEntries)}\n`);
    console.log(`kit-probe: wrote ${args.emitEval} (${generated.manifestEntries.length} names)`);
    return 0;
  }

  if (args.pages.length > 0) {
    const { problems, lines } = assertPages(args.pages, generated.manifestEntries, generated.subNames);
    for (const line of lines) console.log(line);
    const missingNames = generated.manifestEntries
      .filter((entry) => !generated.resolution.has(entry.name) && !entry.aliases.some((alias) => generated.resolution.has(alias)))
      .map((entry) => entry.name);
    if (missingNames.length) console.log(`kit-coverage: missing from the kit (${missingNames.length}): ${missingNames.join(", ")}`);
    if (problems.length) {
      console.error(`kit-coverage: FAIL — ${problems.length} problem(s) over ${args.pages.length} viewport(s)`);
      for (const problem of problems) console.error(`  ${problem}`);
      return 1;
    }
    console.log(`kit-coverage: PASS — ${generated.manifestEntries.length} manifest entries over ${args.pages.length} viewport(s)`);
    return 0;
  }

  const { names, imported, manifestEntries, missing, missingSubs, subNames, unlisted, barrel, kitPresent } = generated;
  // 与 --check 共用同一套字段：门禁只读一种契约。
  for (const line of kitSummary(generated)) console.log(line);
  console.log(previewSummary(previewGenerated));
  console.log(freshnessSummary(true, true, true).replace("check=isolated-temp", "check=written"));
  if (missing.length) console.log(`missing: ${missing.join(", ")}`);
  if (previewGenerated.missing.length) console.log(`preview missing: ${previewGenerated.missing.join(", ")}`);
  if (missingSubs.length) console.log(`missing sub-components: ${missingSubs.join(", ")}`);
  if (unlisted.length) console.log(`unlisted: ${unlisted.join(", ")}`);
  return missing.length > 0 || previewGenerated.missing.length > 0 ? 1 : 0;
}

process.exit(main());
