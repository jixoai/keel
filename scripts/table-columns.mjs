#!/usr/bin/env node
// table-columns.mjs — the table column-template gate (issue #94 / #103).
//
// The TUI engine lays every cell out at an equal track width, so a flex table
// and a template table both look aligned there; the packaged web page is where
// issue #94's 221px drift appears. This gate pins the *mechanism* in source:
//
//   1. table-layout.ts — the row receives `gridTemplateColumns: columns`, the
//      template cell carries no `flex`/`width`, and `columns`+`width` throws.
//   2. table.tsx — both row components call `tableRowLayout(columns)`, both
//      cell components call `tableCellLayout(...)`, and Table provides
//      `props.columns`.
//   3. the five screens — every table declares `columns`; no `Th`/`Td`
//      `width` survives in template mode; the track count equals the header
//      `Th` count and the body `Td` count; the employee status track is wide
//      enough for the two-badge state.
//
// `--self-test` mutates a copy of the real tree into the known regressions
// (flex row, cell width, missing columns, track/cell mismatch, narrow status)
// and requires each rule to fire, then the untouched copy to pass.
//
// Usage:
//   node scripts/table-columns.mjs --self-test
//   node scripts/table-columns.mjs --web <repo>/web
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_WEB = path.resolve(HERE, "../web");
const TABLE_LAYOUT = "src/ui/kit/components/table-layout.ts";
const TABLE = "src/ui/kit/components/table.tsx";
const SCREENS = [
  { file: "src/screens/books/bots.tsx", name: "bots" },
  { file: "src/screens/books/teams.tsx", name: "teams" },
  { file: "src/screens/books/accounts.tsx", name: "accounts" },
  { file: "src/screens/books/groups.tsx", name: "groups" },
  { file: "src/screens/books/records.tsx", name: "records" },
];
/** The widest employee status state is 24 padding + 38「可用」+ 4 gap +
 * 60「已共享 1」= 126; 136 keeps 10px slack. Anything under 126 clips into the
 * 最近活动 column (issue #94 P0-2). */
const MIN_STATUS_TRACK = 126;

const lineOf = (source, index) => source.slice(0, index).split("\n").length;

const functionBlock = (source, name) => {
  const start = source.indexOf(`function ${name}(`);
  if (start < 0) return null;
  const end = source.indexOf("\n}\n", start);
  return end < 0 ? null : source.slice(start, end + 2);
};

const constBlock = (source, name) => {
  const start = source.indexOf(`export const ${name} =`);
  if (start < 0) return null;
  const end = source.indexOf("\n\n", start);
  return end < 0 ? source.slice(start) : source.slice(start, end);
};

const splitTracks = (template) => {
  const tokens = [];
  let depth = 0;
  let start = 0;
  for (let index = 0; index < template.length; index += 1) {
    const char = template[index];
    if (char === "(" || char === "[") depth += 1;
    else if (char === ")" || char === "]") depth -= 1;
    else if (depth === 0 && /\s/.test(char)) {
      if (index > start) tokens.push(template.slice(start, index));
      start = index + 1;
    }
  }
  if (start < template.length) tokens.push(template.slice(start));
  return depth === 0 ? tokens : null;
};

const trackCount = (template) => {
  const tokens = splitTracks(template);
  if (tokens === null) return null;
  let count = 0;
  for (const token of tokens) {
    if (token.startsWith("[")) return null;
    if (token.startsWith("repeat(")) {
      const repeat = /^repeat\(\s*(\d+)\s*,([\s\S]*)\)$/.exec(token);
      if (!repeat) return null;
      const inner = trackCount(repeat[2]);
      if (inner === null) return null;
      count += Number(repeat[1]) * inner;
    } else count += 1;
  }
  return count;
};

const resolveColumns = (source, tag, index) => {
  const direct = /\bcolumns="([^"]+)"/.exec(tag);
  if (direct) return direct[1];
  const named = /\bcolumns=\{([A-Za-z_$][\w$]*)\}/.exec(tag);
  if (!named) return null;
  const name = named[1];
  const constString = new RegExp(`const ${name} = "([^"]+)"`).exec(source);
  if (constString) return constString[1];
  const constTemplate = new RegExp(`const ${name} = \`([^\`$]+)\``).exec(source);
  return constTemplate ? constTemplate[1] : null;
};

const scanWeb = (web) => {
  const violations = [];
  const fail = (file, source, index, rule, message) =>
    violations.push({ file: path.join(web, file), line: lineOf(source, index), rule, message });

  const layoutPath = path.join(web, TABLE_LAYOUT);
  const layout = fs.readFileSync(layoutPath, "utf8");
  const rowLayout = constBlock(layout, "tableRowLayout");
  if (rowLayout === null || !rowLayout.includes("gridTemplateColumns: columns")) {
    fail(TABLE_LAYOUT, layout, layout.indexOf("tableRowLayout"), "row-template", "tableRowLayout no longer returns gridTemplateColumns: columns");
  }
  const cellLayout = constBlock(layout, "tableCellLayout");
  const templateCell = /return columns === null \?[^;]*: \{\};/.test(layout);
  if (cellLayout === null || !templateCell) {
    fail(TABLE_LAYOUT, layout, layout.indexOf("tableCellLayout"), "cell-template", "template cells no longer resolve to {} (no flex/width)");
  } else {
    // The template branch must not impose a width or flex of its own.
    const gridBranch = cellLayout.slice(cellLayout.lastIndexOf(": {}"));
    if (/\bflex\s*:|\bwidth\s*:/.test(gridBranch)) {
      fail(TABLE_LAYOUT, layout, layout.indexOf("tableCellLayout"), "cell-template", "a template cell still carries flex/width");
    }
  }
  const cellWidth = constBlock(layout, "assertCellWidth");
  if (cellWidth === null || !cellWidth.includes("columns !== null && width !== undefined") || !cellWidth.includes("throw new Error")) {
    fail(TABLE_LAYOUT, layout, layout.indexOf("assertCellWidth"), "width-conflict", "a cell width beside columns is not rejected");
  }
  const rowFits = constBlock(layout, "assertTemplateFitsRow");
  if (rowFits === null || !rowFits.includes("tracks !== cells") || !rowFits.includes("throw new Error")) {
    fail(TABLE_LAYOUT, layout, layout.indexOf("assertTemplateFitsRow"), "track-count", "a track/cell-count mismatch is not rejected");
  }

  const tablePath = path.join(web, TABLE);
  const table = fs.readFileSync(tablePath, "utf8");
  const tableBody = functionBlock(table, "Table");
  if (tableBody === null || !tableBody.includes("value={props.columns ?? null}")) {
    fail(TABLE, table, table.indexOf("export function Table("), "table-provider", "Table does not provide props.columns to its rows");
  }
  const headerRow = functionBlock(table, "TableHeaderRow");
  if (headerRow === null || !headerRow.includes("...tableRowLayout(columns)")) {
    fail(TABLE, table, table.indexOf("export function TableHeaderRow("), "row-template", "TableHeaderRow does not use tableRowLayout(columns)");
  }
  const bodyRow = functionBlock(table, "TableBodyRow");
  if (bodyRow === null || !bodyRow.includes("...tableRowLayout(columns)")) {
    fail(TABLE, table, table.indexOf("export function TableBodyRow("), "row-template", "TableBodyRow does not use tableRowLayout(columns)");
  }
  const th = functionBlock(table, "Th");
  if (th === null || !th.includes('tableCellLayout(columns, props.width, "Th")')) {
    fail(TABLE, table, table.indexOf("export function Th("), "cell-template", "Th does not use tableCellLayout");
  }
  const td = functionBlock(table, "Td");
  if (td === null || !td.includes('tableCellLayout(columns, props.width, "Td")')) {
    fail(TABLE, table, table.indexOf("export function Td("), "cell-template", "Td does not use tableCellLayout");
  }

  for (const screen of SCREENS) {
    const filePath = path.join(web, screen.file);
    const source = fs.readFileSync(filePath, "utf8");
    const tableTag = /<Table\b([\s\S]*?)>/.exec(source);
    if (!tableTag) {
      fail(screen.file, source, 0, "screen-template", `${screen.name}: no <Table> found`);
      continue;
    }
    const columns = resolveColumns(source, tableTag[0], tableTag.index);
    if (columns === null) {
      fail(screen.file, source, tableTag.index, "screen-template", `${screen.name}: <Table> does not declare columns`);
      continue;
    }
    const tracks = trackCount(columns);
    if (tracks === null) {
      fail(screen.file, source, tableTag.index, "screen-template", `${screen.name}: columns template is not countable: ${columns}`);
      continue;
    }
    const thCount = (source.match(/<Th\b/g) ?? []).length;
    const tdCount = (source.match(/<Td\b/g) ?? []).length;
    if (thCount !== tracks || tdCount !== tracks) {
      fail(
        screen.file,
        source,
        tableTag.index,
        "track-count",
        `${screen.name}: ${tracks} track(s), ${thCount} Th, ${tdCount} Td`,
      );
    }
    const cellWidth = /<(?:Th|Td)\b[^>]*\bwidth=/.exec(source);
    if (cellWidth) {
      fail(screen.file, source, cellWidth.index, "cell-width", `${screen.name}: a template cell still passes width=`);
    }
    if (screen.name === "bots") {
      const tokens = splitTracks(columns);
      // Bots dropped the Model kind column (Slice 4): the status track is the
      // last one, not a fixed fifth slot.
      const status = tokens?.[tokens.length - 1] ?? "";
      const pixels = /^(\d+(?:\.\d+)?)px$/.exec(status);
      if (!pixels || Number(pixels[1]) < MIN_STATUS_TRACK) {
        fail(
          screen.file,
          source,
          tableTag.index,
          "status-width",
          `bots: status track ${status} is under ${MIN_STATUS_TRACK}px (two badges clip into 最近活动)`,
        );
      }
    }
  }
  return violations;
};

// ---------------------------------------------------------------------------

const mutateCopies = (web, mutations) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "table-columns-"));
  const copy = path.join(dir, "web");
  for (const relative of [TABLE_LAYOUT, TABLE, ...SCREENS.map((screen) => screen.file)]) {
    const from = path.join(web, relative);
    const to = path.join(copy, relative);
    fs.mkdirSync(path.dirname(to), { recursive: true });
    fs.copyFileSync(from, to);
  }
  for (const { file, from, to } of mutations) {
    const target = path.join(copy, file);
    const source = fs.readFileSync(target, "utf8");
    if (!source.includes(from)) throw new Error(`self-test mutation not found in ${file}: ${from}`);
    fs.writeFileSync(target, source.replace(from, to));
  }
  return { dir, web: copy };
};

function runSelfTest() {
  const good = scanWeb(DEFAULT_WEB);
  if (good.length > 0) {
    console.error("table-columns: self-test FAIL — the real tree already reports:");
    for (const violation of good) console.error(`  ${violation.file}:${violation.line} ${violation.rule} ${violation.message}`);
    return 1;
  }

  const cases = [
    {
      rule: "row-template",
      label: "a header row back on flex",
      mutations: [{ file: TABLE, from: "...tableRowLayout(columns),", to: 'flexDirection: "row",' }],
    },
    {
      rule: "cell-width",
      label: "a Th width beside the template",
      mutations: [{ file: SCREENS[0].file, from: "<Th>", to: "<Th width={150}>" }],
    },
    {
      rule: "screen-template",
      label: "a table without columns",
      mutations: [
        { file: SCREENS[0].file, from: 'columns="minmax(0, 1fr) 150px minmax(0, 240px) 136px"', to: "" },
      ],
    },
    {
      rule: "track-count",
      label: "a track list with one cell too few",
      mutations: [
        { file: SCREENS[0].file, from: "150px minmax(0, 240px) 136px", to: "150px minmax(0, 240px)" },
      ],
    },
    {
      rule: "status-width",
      label: "the old 90px status track",
      mutations: [{ file: SCREENS[0].file, from: "minmax(0, 240px) 136px", to: "minmax(0, 240px) 90px" }],
    },
    {
      rule: "width-conflict",
      label: "a silent columns+width cell",
      mutations: [
        {
          file: TABLE_LAYOUT,
          from: "if (columns !== null && width !== undefined) {",
          to: "if (false) {",
        },
      ],
    },
    {
      rule: "track-count",
      label: "a runtime row-count check removed",
      mutations: [{ file: TABLE_LAYOUT, from: "if (tracks !== null && cells !== null && tracks !== cells) {", to: "if (false) {" }],
    },
  ];

  const problems = [];
  for (const testCase of cases) {
    const { dir, web } = mutateCopies(DEFAULT_WEB, testCase.mutations);
    try {
      const found = scanWeb(web);
      if (!found.some((violation) => violation.rule === testCase.rule)) {
        problems.push(`${testCase.label}: no ${testCase.rule} violation`);
      }
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  }

  if (problems.length > 0) {
    console.error("table-columns: self-test FAIL");
    for (const problem of problems) console.error(`  ${problem}`);
    return 1;
  }
  console.log(
    `table-columns: self-test PASS — ${cases.length} regressions fire (flex row, cell width, missing columns, track/cell mismatch, 90px status, silent width, missing count check), the real tree is clean`,
  );
  return 0;
}

function parseArgs(argv) {
  const args = { web: DEFAULT_WEB, webExplicit: false, selfTest: false, help: false };
  for (let index = 0; index < argv.length; index += 1) {
    const arg = argv[index];
    if (arg === "--web") {
      const next = argv[++index];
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
    console.error(`table-columns: ${error.message}`);
    return 2;
  }
  if (args.help) {
    console.log("usage: node scripts/table-columns.mjs [--web <dir>] [--self-test]");
    return 0;
  }
  let failed = 0;
  if (args.selfTest) failed = runSelfTest() || failed;
  if (args.selfTest && !args.webExplicit) return failed;

  let violations;
  try {
    violations = scanWeb(args.web);
  } catch (error) {
    console.error(`table-columns: ${error.message}`);
    return 2;
  }
  for (const violation of violations) {
    console.log(`${violation.file}:${violation.line} ${violation.rule} ${violation.message}`);
  }
  if (violations.length > 0) {
    console.log(`table-columns: ${violations.length} violation(s) in ${path.basename(args.web)}`);
    return 1;
  }
  console.log("table-columns: clean — every table row uses one declared template, cells carry no width, and the employee status track fits two badges");
  return failed;
}

process.exit(main());
