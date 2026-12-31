#!/usr/bin/env node
// macOS-first local acceptance for the single-mount product path:
// `KEEL_HOME=<tmp> keel start --addr 127.0.0.1:<136xx> --no-open`.
//
// What it proves, on a throwaway home (the user's install is never touched):
//   * $KEEL_HOME/config.toml is written and is the deployment document;
//   * $KEEL_HOME/data/keel.db (+ tenants) is the one local SQLite mount;
//   * $KEEL_HOME/storage-identity.json is the identity anchor;
//   * Settings › Storage in the served UI shows the single `local` mount and
//     both engine descriptors;
//   * `keel storage mounts --config $KEEL_HOME/config.toml` does NOT mint a
//     second anchor under $KEEL_HOME/.keel/.
//
// Binary note: the anchor unification (one identity anchor for the deployment
// document) lands on `feat/storage-hardening` and is NOT in this branch's base.
// The `--config` anchor assertion therefore runs the hardened binary (read-only
// use of that worktree); everything else in this report runs the branch binary.
// The same step must be re-run with the branch binary once the hardening branch
// merges.
import { execFileSync, spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

import { apiGet, brief, Browser, portFree, requirePortFree, saveJson, sleep, sqlite, Steps, waitHealthy } from './lib.mjs';

const EVIDENCE = process.env.E2E_EVIDENCE || '';
const BIN = process.env.E2E_LOCAL_BIN || '';
const HARDENED = process.env.E2E_HARDENED_BIN || '';
const WEB_DIR = process.env.E2E_WEB_DIR || '';
const PORT = Number(process.env.E2E_LOCAL_PORT || 0);
const BROWSER_SESSION = `${process.env.E2E_BROWSER_SESSION || 'keel-storage-e2e'}-local`;
if (!EVIDENCE || !BIN || !PORT) {
  console.error('missing E2E_EVIDENCE/E2E_LOCAL_BIN/E2E_LOCAL_PORT');
  process.exit(2);
}

const SHOTS = path.join(EVIDENCE, 'shots', 'local');
const RUNTIME = path.join(EVIDENCE, 'runtime', 'local-start');
fs.mkdirSync(SHOTS, { recursive: true });
fs.mkdirSync(RUNTIME, { recursive: true });
const home = path.join(RUNTIME, 'home');
fs.mkdirSync(home, { recursive: true });

const steps = new Steps(EVIDENCE);
const browser = new Browser(BROWSER_SESSION, { viewport: [1440, 900] });
let proc = null;
let logFd = null;

/** `keel start` has no --web-dir; the packaged build is named by the env the
 * serve defaults read (KEEL_SERVE_WEB_DIR), exactly as a thin binary behaves. */
const startEnv = () => ({ KEEL_HOME: home, KEEL_SERVE_WEB_DIR: WEB_DIR });

async function startLocal(label) {
  const logPath = path.join(RUNTIME, `start-${label}.log`);
  fs.appendFileSync(logPath, `\n--- start ${new Date().toISOString()} ---\n`);
  logFd = fs.openSync(logPath, 'a');
  proc = spawn(BIN, ['start', '--addr', `127.0.0.1:${PORT}`, '--no-open'], {
    env: { ...process.env, ...startEnv() },
    stdio: ['ignore', logFd, logFd],
  });
  fs.closeSync(logFd);
  logFd = null;
  const health = await waitHealthy(PORT, proc.pid, 60_000);
  return health;
}

async function stopLocal() {
  if (!proc || proc.exitCode !== null) return 'already exited';
  const pid = proc.pid;
  const exited = new Promise((resolve) => proc.once('exit', resolve));
  try {
    process.kill(pid, 'SIGTERM');
  } catch {
    /* gone */
  }
  const timer = setTimeout(() => {
    try {
      process.kill(pid, 'SIGKILL');
    } catch {
      /* gone */
    }
  }, 15_000);
  const outcome = await Promise.race([exited, sleep(16_000).then(() => 'timeout')]);
  clearTimeout(timer);
  const out = outcome === 'timeout' ? 'sigkill' : `exit:${String(outcome)}`;
  proc = null;
  return out;
}

/** Run a `keel storage` CLI read against the same home; never opens a namespace. */
function cli(bin, args) {
  try {
    return execFileSync(bin, args, {
      encoding: 'utf8',
      env: { ...process.env, KEEL_HOME: home },
      stdio: ['ignore', 'pipe', 'pipe'],
      timeout: 40_000,
    }).trim();
  } catch (error) {
    return `${error.stdout ?? ''}${error.stderr ?? ''}`.trim();
  }
}

/** Read a JSON evidence file, or null. */
function readJson(file) {
  try {
    return JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch {
    return null;
  }
}

let mainError = '';
try {
  await steps.run('L1-local-start', 'keel start on a throwaway KEEL_HOME writes config, database and anchor', async () => {
    await requirePortFree(PORT);
    const health = await startLocal('1');
    steps.check('the local product is healthy on the requested port', Number.isInteger(health.pid), health.pid, 'pid');
    const config = path.join(home, 'config.toml');
    steps.check('$KEEL_HOME/config.toml was written', fs.existsSync(config), fs.existsSync(config), true);
    const document = fs.readFileSync(config, 'utf8');
    steps.check('the document declares the local mount', document.includes('core_mount = "local"'), document.includes('core_mount = "local"'), true);
    steps.check('the document pins the requested port', document.includes(`127.0.0.1:${PORT}`), document.includes(`127.0.0.1:${PORT}`), true);
    steps.check('the document uses local-only auth', document.includes('auth = "local-only"'), document.includes('auth = "local-only"'), true);
    const control = path.join(home, 'data', 'keel.db');
    const tenants = path.join(home, 'data', 'tenants');
    steps.check('$KEEL_HOME/data/keel.db exists', fs.existsSync(control), fs.existsSync(control), true);
    steps.check('the tenant directory exists beside the control file', fs.existsSync(tenants), fs.existsSync(tenants), true);
    const tables = sqlite(control, "select name from sqlite_master where type='table' and name in ('storage_meta','storage_bindings') order by name");
    steps.check('the control file carries the storage registry tables', tables.out === 'storage_bindings\nstorage_meta', tables.out.replace(/\n/g, ','), 'storage_bindings,storage_meta');
    const anchor = path.join(home, 'storage-identity.json');
    steps.check('$KEEL_HOME/storage-identity.json is the anchor', fs.existsSync(anchor), fs.existsSync(anchor), true);
    const duplicate = path.join(home, '.keel', 'storage-identity.json');
    steps.check('no $KEEL_HOME/.keel anchor was created', !fs.existsSync(duplicate), fs.existsSync(duplicate), false);
    const mounts = await apiGet(PORT, '/v1/storage/mounts');
    steps.check('the served API reports exactly one mount', mounts.body?.mounts?.length === 1, mounts.body?.mounts?.length, 1);
    steps.check(
      'the one mount is the core `local`',
      mounts.body?.mounts?.[0]?.name === 'local' && mounts.body?.coreMount === 'local',
      `${mounts.body?.coreMount}/${mounts.body?.mounts?.[0]?.name}`,
      'local/local',
    );
    steps.check(
      'the served control path is the KEEL_HOME database',
      String(mounts.body?.mounts?.[0]?.location ?? '').endsWith(path.join('data', 'keel.db')),
      mounts.body?.mounts?.[0]?.location,
      '.../data/keel.db',
    );
    const engines = await apiGet(PORT, '/v1/storage/engines');
    steps.check('both engine descriptors are served', engines.body?.engines?.length === 2, engines.body?.engines?.length, 2);
    saveJson(EVIDENCE, 'L1-local-config-document', { document });
    saveJson(EVIDENCE, 'L1-local-mounts', mounts.body);
    saveJson(EVIDENCE, 'L1-local-engines', engines.body);
    saveJson(EVIDENCE, 'L1-local-anchor', {
      anchor: readJson(anchor),
      duplicateAnchorExists: fs.existsSync(duplicate),
    });
    steps.detail('home', path.relative(EVIDENCE, home));
    steps.detail('binary', 'branch binary (feat/storage-e2e), built with -tags "sqlite keel_board_sqlite"');
  });

  await steps.run('L2-local-ui', 'the served UI shows the single local mount and the engine cards', async () => {
    await browser.openVerified(
      `http://127.0.0.1:${PORT}/settings`,
      `(()=>{const r=document.querySelector('[data-testid="settings-section-storage"]');return r!==null;})()`,
      { label: 'settings rail', timeout: 30_000 },
    );
    if (!browser.exists('settings-storage-body')) browser.clickTestID('settings-section-storage');
    await browser.waitFor(
      `(()=>{return document.querySelector('[data-testid="settings-storage-body"]')!==null;})()`,
      { label: 'storage body' },
    );
    // Same first-paint race guard as the two-mount lane: assert real width.
    let width = 0;
    let textWidth = 0;
    let attempts = 0;
    for (let attempt = 1; attempt <= 5; attempt += 1) {
      attempts = attempt;
      const measured = browser.evalJson(`(()=>{
        const card=document.querySelector('[data-testid="settings-storage-core"]');
        const engines=document.querySelector('[data-testid="settings-storage-engines"]');
        const spans=engines?[...engines.querySelectorAll('span')].map(s=>Math.round(s.getBoundingClientRect().width)):[];
        return { card: card?Math.round(card.getBoundingClientRect().width):0, text: spans.length?Math.max(...spans):0 };
      })()`);
      width = measured.card;
      textWidth = measured.text;
      if (width >= 600 && textWidth >= 200) break;
      browser.evalJson(`(()=>{const m=document.querySelector('[data-testid="settings-section-models"]');if(m){m.click();return true;}return false;})()`);
      await sleep(400);
      browser.evalJson(`(()=>{const s=document.querySelector('[data-testid="settings-section-storage"]');if(s){s.click();return true;}return false;})()`);
      await sleep(900);
    }
    steps.check('the local storage section renders at its real width', width >= 600, width, '>= 600px');
    steps.check('the local text column is not collapsed', textWidth >= 200, textWidth, '>= 200px');
    steps.detail('layoutRecoveryAttempts', attempts);
    const mountsText = browser.textOf('settings-storage-mounts');
    steps.check('the mount list shows only `local`', mountsText.includes('local') && !mountsText.includes('board2'), brief(mountsText));
    steps.check('the core card marks it core', mountsText.includes('core'), brief(mountsText));
    const enginesText = browser.textOf('settings-storage-engines');
    steps.check(
      'the one compiled engine (liustack/sqlite) is described',
      enginesText.includes('liustack/SQLite (embedded)') && !enginesText.includes('PostgreSQL'),
      brief(enginesText),
    );
    const matrix = browser.textOf('settings-storage-bindings');
    steps.check('the matrix binds board/superagent to local', matrix.includes('local（core）'), brief(matrix));
    steps.shot(await browser.shot(SHOTS, '01-local-storage-1440'));
    steps.shot(await browser.shot(SHOTS, '02-local-mounts', { full: false, testID: 'settings-storage-mounts' }));
    steps.shot(await browser.shot(SHOTS, '03-local-engines', { full: false, testID: 'settings-storage-engines' }));
    steps.shot(await browser.shot(SHOTS, '04-local-binding-matrix', { full: false, testID: 'settings-storage-bindings' }));
  });

  await steps.run('L3-anchor-single', 'keel storage mounts --config does not mint a second anchor', async () => {
    // The read is safe against a live server: it opens the core mount only.
    // The branch head carries the anchor unification (GlobalOnly), so the
    // --config read runs the same binary as the deployment. HARDENED is only an
    // escape hatch for a base that predates it.
    const cliBin = BIN;
    const json = cli(cliBin, ['storage', 'mounts', '--config', path.join(home, 'config.toml'), '--json']);
    steps.check('the CLI read succeeded', !json.toLowerCase().includes('"error"') && !json.toLowerCase().includes('mismatch'), brief(json), 'mounts JSON');
    let parsed = null;
    try {
      parsed = JSON.parse(json);
    } catch {
      parsed = null;
    }
    steps.check(
      'the CLI reports the single local mount',
      Array.isArray(parsed?.mounts) && parsed.mounts.length === 1 && parsed.mounts[0].name === 'local',
      brief(parsed?.mounts),
      'one local mount',
    );
    const duplicate = path.join(home, '.keel', 'storage-identity.json');
    steps.check('no $KEEL_HOME/.keel anchor appeared after the --config read', !fs.existsSync(duplicate), fs.existsSync(duplicate), false);
    const anchor = readJson(path.join(home, 'storage-identity.json'));
    steps.check('the root anchor still names this deployment', !!anchor?.deployment_id, brief(anchor), 'deployment_id');
    steps.detail('cliBinary', 'branch build (the head carries the anchor unification; no second binary was needed)');
    steps.detail('cliOutput', brief(json, 900));
    saveJson(EVIDENCE, 'L3-storage-mounts-cli', {
      binary: 'branch (same head as the deployment)',
      json: brief(json, 2000),
      duplicateAnchorExists: fs.existsSync(duplicate),
    });
  });

  await steps.run('L4-cleanup', 'the local process exits cleanly and the port is released', async () => {
    const stopped = await stopLocal();
    steps.check('keel start exited on SIGTERM', String(stopped).startsWith('exit'), stopped, 'exit:…');
    const free = await portFree(PORT);
    steps.check('the local port is free after cleanup', free === true, free, true);
    steps.detail('home', path.relative(EVIDENCE, home));
  });
} catch (error) {
  mainError = String(error.stack || error);
  console.error(`\nlocal lane failed: ${mainError}`);
} finally {
  try {
    await stopLocal();
  } catch {
    /* already gone */
  }
  browser.close();
  const free = await portFree(PORT);
  const meta = {
    lane: 'keel-storage-e2e-local',
    command: `KEEL_HOME=<evidence>/runtime/local-start/home ${BIN} start --addr 127.0.0.1:${PORT} --no-open`,
    binary: 'branch binary (feat/storage-e2e) with -tags "sqlite keel_board_sqlite"',
    anchorCliBinary: 'branch binary (same head as the deployment)',
    error: mainError,
    cleanup: { portFreeAfter: free },
  };
  const written = steps.write(meta, 'local-start-steps.json');
  fs.writeFileSync(path.join(EVIDENCE, 'local-start.json'), `${JSON.stringify(written, null, 2)}\n`);
  console.log(`\nlocal steps: ${written.steps.length}, failures: ${written.failures}`);
  process.exitCode = written.failures === 0 && !mainError && free ? 0 : 1;
}
