// Shared writer for the layered serve config used by the browser E2E lanes.
//
// `keel serve` reads deployment topology only from
// global < <project>/keel.toml < <project>/keel.local.toml; the old
// --addr/--dsn/--tenant/--auth/--config-file flags and KEEL_DSN/
// KEEL_SERVE_TENANT/KEEL_CONFIG_FILE topology are gone. A lane that starts its
// own server writes a throw-away project layer and an empty global layer, then
// spawns `keel serve --project DIR --config DIR/global.toml`.
//
// The generated keel.toml never contains a DSN or a secret. SQLite is the only
// engine (issue #749 removed PostgreSQL and its mount keys). `sqlitePath` (and
// optional `sqliteTenants`) locates the SQLite core. `assembly` is the tenant
// assembly document (the old --config-file role); `mcp` is the old --mcp
// document.
import fs from 'node:fs';
import path from 'node:path';

function tomlString(value, label) {
  const text = String(value ?? '');
  if (/[\n\r\t]/.test(text)) {
    throw new Error(`${label} cannot contain a control character`);
  }
  // JSON string escaping is a valid TOML basic string for the values here
  // (addresses, UUIDs, enum names and absolute paths).
  return JSON.stringify(text);
}

/**
 * Write DIR/keel.toml + DIR/global.toml and return DIR.
 *
 * @param {string} dir
 * @param {{addr: string, auth?: string, tenant?: string,
 *          sqlitePath: string, sqliteTenants?: string,
 *          assembly?: string, mcp?: string,
 *          insecure?: boolean}} options
 */
export function writeServeProject(dir, options) {
  const {
    addr,
    auth = 'required',
    tenant = '',
    sqlitePath: sqlitePathOption = '',
    sqliteTenants = '',
    assembly = '',
    mcp = '',
    insecure = false,
  } = options || {};
  const sqlitePath = sqlitePathOption;
  if (!addr) throw new Error('writeServeProject: addr is required');
  if (!['required', 'local-only', 'off'].includes(auth)) {
    throw new Error(`writeServeProject: auth must be required|local-only|off (got ${auth})`);
  }
  if (!sqlitePath) {
    throw new Error('writeServeProject: sqlitePath is required (SQLite is the only engine)');
  }
  if (sqliteTenants && !sqlitePath) {
    throw new Error('writeServeProject: sqliteTenants requires sqlitePath');
  }
  if (auth === 'off' && !insecure) {
    throw new Error('writeServeProject: auth=off requires insecure: true');
  }

  const lines = ['version = 1', '', '[server]', `addr = ${tomlString(addr, 'addr')}`, `auth = ${tomlString(auth, 'auth')}`];
  if (tenant) lines.push(`tenant = ${tomlString(tenant, 'tenant')}`);
  if (insecure) lines.push('insecure = true');
  lines.push('', '[storage]', 'core_mount = "local"', '', '[[storage.mounts]]', 'name = "local"',
    'engine = "sqlite"', `path = ${tomlString(path.resolve(sqlitePath), 'sqlitePath')}`);
  if (sqliteTenants) lines.push(`tenants = ${tomlString(path.resolve(sqliteTenants), 'sqliteTenants')}`);
  if (assembly) {
    lines.push('', '[assembly]', `file = ${tomlString(path.resolve(assembly), 'assembly')}`);
  }
  if (mcp) {
    lines.push('', '[mcp]', `config = ${tomlString(path.resolve(mcp), 'mcp')}`);
  }

  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, 'keel.toml'), lines.join('\n') + '\n');
  // An explicit empty global layer keeps the lane independent of the
  // developer's ~/.keel/config.toml.
  fs.writeFileSync(path.join(dir, 'global.toml'), 'version = 1\n');
  return dir;
}

/** The `keel serve` argv tail for a project written by writeServeProject. */
export function serveArgs(dir) {
  return ['serve', '--project', dir, '--config', path.join(dir, 'global.toml')];
}
