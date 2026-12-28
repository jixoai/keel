// Shared writer for the layered serve config used by the browser E2E lanes.
//
// `keel serve` reads deployment topology only from
// global < <project>/keel.toml < <project>/keel.local.toml; the old
// --addr/--dsn/--tenant/--auth/--config-file flags and KEEL_DSN/
// KEEL_SERVE_TENANT/KEEL_CONFIG_FILE topology are gone. A lane that starts its
// own server writes a throw-away project layer and an empty global layer, then
// spawns `keel serve --project DIR --config DIR/global.toml`.
//
// The generated keel.toml never contains a DSN or a secret: a postgres mount's
// dsn_env names the environment variable the child process must carry. The core
// mount is ALWAYS SQLite (the kernel binds only github.com/liustack/sqlite; a
// postgres core is refused at config load). `sqlitePath` (and optional
// `sqliteTenants`) locates the SQLite core; `dsnEnv` is a legacy alias that
// declares a NON-CORE postgres mount for board/superagent, with the core still
// SQLite (default <dir>/runtime.db). `assembly` is the tenant assembly document
// (the old --config-file role); `mcp` is the old --mcp document.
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
 * @param {{addr: string, auth?: string, tenant?: string, dsnEnv?: string,
 *          sqlitePath?: string, sqliteTenants?: string,
 *          externalPgName?: string, externalPgSchema?: string,
 *          assembly?: string, mcp?: string, disableRls?: boolean,
 *          insecure?: boolean}} options
 */
export function writeServeProject(dir, options) {
  const {
    addr,
    auth = 'required',
    tenant = '',
    dsnEnv = '',
    sqlitePath: sqlitePathOption = '',
    sqliteTenants = '',
    externalPgName = 'external-pg',
    externalPgSchema = '',
    assembly = '',
    mcp = '',
    disableRls = false,
    insecure = false,
  } = options || {};
  let sqlitePath = sqlitePathOption;
  if (!addr) throw new Error('writeServeProject: addr is required');
  if (!['required', 'local-only', 'off'].includes(auth)) {
    throw new Error(`writeServeProject: auth must be required|local-only|off (got ${auth})`);
  }
  if (!sqlitePath) {
    if (dsnEnv) {
      // Legacy callers pass only dsnEnv (a postgres DSN): keep the core SQLite
      // and declare the postgres DSN as a non-core mount for board/superagent.
      sqlitePath = path.join(dir, 'runtime.db');
    } else {
      throw new Error('writeServeProject: sqlitePath is required (the core mount is SQLite-only; dsnEnv declares a non-core postgres mount)');
    }
  }
  if (sqliteTenants && !sqlitePath) {
    throw new Error('writeServeProject: sqliteTenants requires sqlitePath');
  }
  if (dsnEnv && !/^[A-Za-z_][A-Za-z0-9_]*$/.test(dsnEnv)) {
    throw new Error(`writeServeProject: dsnEnv is not an environment variable name: ${dsnEnv}`);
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
  if (dsnEnv) {
    lines.push('', '[[storage.mounts]]', `name = ${tomlString(externalPgName, 'externalPgName')}`,
      'engine = "postgres"', `dsn_env = ${tomlString(dsnEnv, 'dsnEnv')}`);
    if (externalPgSchema) lines.push(`schema = ${tomlString(externalPgSchema, 'externalPgSchema')}`);
    if (disableRls) lines.push('disable_rls = true');
  }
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
