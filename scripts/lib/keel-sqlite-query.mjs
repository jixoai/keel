#!/usr/bin/env node
// Read-only SQLite query helper for E2E lanes whose core mount is SQLite.
//
// The kernel binds only github.com/liustack/sqlite, so core control tables
// (tenants, plugins, plugin_audit, runtime_instances, handoffs) live in the
// control file and tenant ledger tables (checkpoints, command_invocations,
// model_settings, events, ...) live in <control>.tenants/<tenant>.db.
//
// Usage:
//   node keel-sqlite-query.mjs --control PATH [--tenant UUID] [--tenant-dir DIR] SQL
// Prints rows as `|`-joined columns (psql -Atc compatible) and nothing for an
// empty result. A table named in CONTROL_TABLES is read from the control file;
// every other table is read from the tenant file (requires --tenant).
import { DatabaseSync } from 'node:sqlite';
import path from 'node:path';

const CONTROL_TABLES = new Set(['tenants', 'tenant_databases', 'plugins', 'plugin_audit', 'runtime_instances', 'handoffs', 'schema_migrations']);

function parseArgs(argv) {
  const out = { control: '', tenant: '', tenantDir: '', sql: '' };
  const rest = [];
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === '--control') out.control = argv[++i] ?? '';
    else if (a === '--tenant') out.tenant = argv[++i] ?? '';
    else if (a === '--tenant-dir') out.tenantDir = argv[++i] ?? '';
    else rest.push(a);
  }
  out.sql = rest.join(' ');
  return out;
}

const args = parseArgs(process.argv.slice(2));
if (!args.control || !args.sql) {
  console.error('usage: keel-sqlite-query.mjs --control PATH [--tenant UUID] [--tenant-dir DIR] SQL');
  process.exit(2);
}
// A query may touch a control table or a tenant table; pick by the first
// FROM/JOIN/INTO/UPDATE table name it mentions. A query with no table (for
// example `select sqlite_version()`) reads the control file: it names no
// tenant table, and opening the tenant file would fail for a tenant with no
// file yet.
const tableMatch = /\b(?:from|join|update|into)\s+"?([A-Za-z_][A-Za-z0-9_]*)"?/i.exec(args.sql);
const table = tableMatch ? tableMatch[1].toLowerCase() : '';
const tenantDir = args.tenantDir || `${args.control}.tenants`;
const target = !table || CONTROL_TABLES.has(table) || !args.tenant
  ? args.control
  : path.join(tenantDir, `${args.tenant}.db`);
let db;
try {
  db = new DatabaseSync(target, { readOnly: true });
  const stmt = db.prepare(args.sql);
  for (const row of stmt.all()) {
    const values = Object.values(row).map((v) => (v === null || v === undefined ? '' : String(v)));
    process.stdout.write(values.join('|') + '\n');
  }
} catch (error) {
  console.error(`sqlite query failed (${target}): ${error.message}`);
  process.exit(1);
} finally {
  db?.close();
}
