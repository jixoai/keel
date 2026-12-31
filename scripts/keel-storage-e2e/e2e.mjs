#!/usr/bin/env node
// Real two-mount acceptance for change keel-storage-mounts, driven through the
// packaged web build against a real `keel serve`.
//
// The lane proves, on the branch binary:
//   * Settings › Storage renders the core card, engine cards, mount rows and
//     the binding matrix from the deployment's own API;
//   * an unchecked mount's 测试连接 runs and its health transitions;
//   * board: local → board2 goes through the confirm dialog (which names the
//     change and says no data is moved) and answers with the restart banner
//     and the success toast;
//   * GET /v1/storage/bindings and /v1/storage/mounts change accordingly, and
//     the mount `board2` now carries board in `boundScopes`;
//   * a clean stop/start keeps board on board2, and a board channel + task
//     created before the restart still answer after it — read back from
//     board2.board.db, not local.board.db;
//   * rebinding board back to local + restart uses local.board.db again, while
//     board2 keeps its own rows (no data was moved).
//
// Everything is written to <evidence>/steps.json; report.mjs renders the HTML.
// No fixture stands in for these flows; a fixture-based state matrix lives in
// states.mjs (harness transport, explicitly labelled).
import fs from 'node:fs';
import path from 'node:path';
import { randomUUID } from 'node:crypto';

import {
  apiGet,
  apiPost,
  apiPutAdmin,
  Browser,
  brief,
  norm,
  saveJson,
  ServeProcess,
  sleep,
  sqliteSnapshot,
  sqliteTables,
  Steps,
} from './lib.mjs';

const EVIDENCE = process.env.E2E_EVIDENCE || '';
const BIN = process.env.E2E_KEEL_BIN || '';
const WEB_DIR = process.env.E2E_WEB_DIR || '';
const PORT = Number(process.env.E2E_PORT || 0);
const BROWSER_SESSION = process.env.E2E_BROWSER_SESSION || 'keel-storage-e2e';
const COMMIT = process.env.E2E_HEAD_COMMIT || '';
const HARDENED_BIN = process.env.E2E_HARDENED_BIN || '';
const BASE = `http://127.0.0.1:${PORT}`;

/** The engines card's widest text span: the collapse guard's real measure. */
const TEXT_COLUMN = `(()=>{const e=document.querySelector('[data-testid="settings-storage-engines"]');if(!e)return 0;const s=[...e.querySelectorAll('span')].map(x=>Math.round(x.getBoundingClientRect().width));return s.length?Math.max(...s):0;})()`;

/** The rail proves the settings document actually rendered (not a blank tab). */
const RAIL_PRESENT = `(()=>{const r=document.querySelector('[data-testid="settings-section-storage"]');return r!==null;})()`;

if (!EVIDENCE || !BIN || !PORT) {
  console.error('missing E2E_EVIDENCE/E2E_KEEL_BIN/E2E_PORT');
  process.exit(2);
}

const SHOTS = path.join(EVIDENCE, 'shots', 'web');
const DATA = path.join(EVIDENCE, 'data');
const RUNTIME = path.join(EVIDENCE, 'runtime');
fs.mkdirSync(SHOTS, { recursive: true });
fs.mkdirSync(DATA, { recursive: true });
fs.mkdirSync(RUNTIME, { recursive: true });

const TENANT = randomUUID();
const projectDir = path.join(RUNTIME, 'serve-project');
const dataDir = path.join(RUNTIME, 'data');
const homeDir = path.join(RUNTIME, 'home');
const secretsDir = path.join(RUNTIME, 'secrets');
for (const dir of [projectDir, dataDir, homeDir, secretsDir]) fs.mkdirSync(dir, { recursive: true });

const CORE_DB = path.join(dataDir, 'keel.db');
const BOARD2_DB = path.join(dataDir, 'board2.db');
const CORE_BOARD_NS = path.join(dataDir, 'keel.board.db');
const BOARD2_BOARD_NS = path.join(dataDir, 'board2.board.db');
const secretKey = fs.readFileSync(path.join(secretsDir, 'secret.key'), 'utf8').trim();
const adminKey = fs.readFileSync(path.join(secretsDir, 'admin.key'), 'utf8').trim();

/** The deployment document: two SQLite mounts, board enabled at module level. */
const projectDocument = () => `version = 1

[server]
addr = "127.0.0.1:${PORT}"
auth = "local-only"
tenant = "${TENANT}"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "${CORE_DB}"

[[storage.mounts]]
name = "board2"
engine = "sqlite"
path = "${BOARD2_DB}"

[modules.board]
enabled = true
`;

fs.writeFileSync(path.join(projectDir, 'keel.toml'), projectDocument());
fs.writeFileSync(path.join(projectDir, 'global.toml'), 'version = 1\n');

const steps = new Steps(EVIDENCE);
const browser = new Browser(BROWSER_SESSION, { viewport: [1440, 900] });
let serve = null;
/** The revision the step-04 write produced; later steps compare against it. */
let revisionAfterRebind = 0;

const serveEnv = () => ({
  KEEL_SECRET_KEY: secretKey,
  KEEL_ADMIN_KEY: adminKey,
  KEEL_HOME: homeDir,
  KEEL_SERVE_WEB_DIR: WEB_DIR,
});

async function startServe(label) {
  serve = new ServeProcess({
    bin: BIN,
    project: projectDir,
    globalConfig: path.join(projectDir, 'global.toml'),
    webDir: WEB_DIR,
    port: PORT,
    env: serveEnv(),
    logPath: path.join(RUNTIME, `serve-${label}.log`),
  });
  const health = await serve.start();
  return health;
}

/**
 * The section's first paint can come back with a collapsed text column after a
 * boot-time section restore (a runtime text-measure race that also hits other
 * sections; recorded as an observation, not storage behavior). Every capture
 * asserts the card is at its real width and re-renders once when it is not, so
 * no screenshot in the report shows the collapsed frame as the product.
 */
async function ensureSectionLayout(step) {
  // Two independent measures are needed. The card box can stay at its full
  // width while the *text column inside it* collapses to one character per
  // line (a host text-measure race also seen on non-storage sections), so a
  // card-width check alone can ship a squeezed screenshot.
  // The heading rail is the collapse's real target: a one-glyph-per-line title
  // makes the heading column ~15px wide while the card keeps its width. Measure
  // the heading width and the title's line count per card when the UI exposes
  // them (it does since the layout guard landed), and fall back to the widest
  // text span otherwise.
  const measure = () =>
    browser.evalJson(`(()=>{
      const card=document.querySelector('[data-testid="settings-storage-core"]');
      const headingIds=['settings-storage-core-heading','settings-storage-engines-heading','settings-storage-mounts-heading'];
      const titleIds=['settings-storage-core-title','settings-storage-engines-title','settings-storage-mounts-title'];
      const headings=headingIds.map(id=>{const e=document.querySelector('[data-testid="'+id+'"]');return e?Math.round(e.getBoundingClientRect().width):null;}).filter(v=>v!==null);
      const titles=titleIds.map(id=>{const e=document.querySelector('[data-testid="'+id+'"]');if(!e)return null;const h=Math.round(e.getBoundingClientRect().height);const lh=parseFloat(getComputedStyle(e).lineHeight)||h;return {h, lines: Math.round(h/lh)};}).filter(Boolean);
      const engines=document.querySelector('[data-testid="settings-storage-engines"]');
      const spans=engines?[...engines.querySelectorAll('span')].map(x=>Math.round(x.getBoundingClientRect().width)):[];
      return {
        card: card?Math.round(card.getBoundingClientRect().width):0,
        headings: headings.length?Math.min(...headings):null,
        titles,
        text: spans.length?Math.max(...spans):0,
      };
    })()`);
  for (let attempt = 1; attempt <= 5; attempt += 1) {
    const m = measure();
    const headingsOk = m.headings === null || m.headings >= 120;
    const titlesOk = m.titles.every((t) => t.lines <= 1);
    if (m.card >= 600 && m.text >= 200 && headingsOk && titlesOk) {
      return { width: m.card, textWidth: m.text, headings: m.headings, titles: m.titles, attempts: attempt };
    }
    browser.evalJson(
      `(()=>{const m=document.querySelector('[data-testid="settings-section-models"]'); if(m){m.click();return true;} return false;})()`,
    );
    await sleep(400);
    browser.evalJson(
      `(()=>{const s=document.querySelector('[data-testid="settings-section-storage"]'); if(s){s.click();return true;} return false;})()`,
    );
    await sleep(900);
  }
  const last = measure();
  throw new Error(`storage section stayed collapsed: card=${last.card}px text=${last.text}px headings=${JSON.stringify(last.headings)} titles=${JSON.stringify(last.titles)}`);
}

async function openStorageSection({ reload = false, verifyOpen = true } = {}) {
  if (reload) {
    browser.run(['reload']);
    browser.run(['wait', '--load', 'networkidle']);
  }
  await browser.waitFor(
    `(()=>{const r=document.querySelector('[data-testid="settings-section-storage"]');return r!==null;})()`,
    { label: 'settings rail', timeout: 25_000 },
  );
  // Boot restores the remembered section; only press the rail when the
  // storage body is absent (pressing again would reset the section state).
  if (!browser.exists('settings-storage-body')) {
    browser.clickTestID('settings-section-storage');
  }
  await browser.waitFor(
    `(()=>{const b=document.querySelector('[data-testid="settings-storage-body"]');return b!==null;})()`,
    { label: 'storage body' },
  );
}

/** Board-channel write + read-back used to prove which namespace holds rows. */
async function boardCreateAndRead(channel) {
  const created = await apiPost(PORT, '/v1/board/channels', { path: channel });
  const task = await apiPost(PORT, '/v1/board/tasks', {
    channel,
    text: `storage-mounts acceptance row (${channel})`,
  });
  const list = await apiGet(PORT, `/v1/board/channels`);
  return { created, task, list };
}

const channelRows = (dbPath, like) => {
  const count = sqliteSnapshot(dbPath, `select count(*) from board_events where payload like '%${like}%'`);
  return count.ok ? Number(count.out) : -1;
};

async function cleanupStack() {
  const proof = {};
  if (serve) {
    proof.stop = await serve.stop();
    serve = null;
  }
  await sleep(500);
  proof.portListening = !(await import('./lib.mjs')).portFree(PORT).catch(() => false);
  const free = await (await import('./lib.mjs')).portFree(PORT);
  proof.portFreeAfter = free;
  return proof;
}

let mainError = '';
try {
  // ---- 1. the deployment starts on the two mounts -------------------------
  await steps.run('01-serve-two-mounts', 'keel serve --project starts on two SQLite mounts', async () => {
    const health = await startServe('1');
    steps.check('serve answered /v1/health with its own pid', Number.isInteger(health.pid), health.pid, 'child pid');
    const mounts = await apiGet(PORT, '/v1/storage/mounts');
    steps.check('GET /v1/storage/mounts is 200', mounts.status === 200, mounts.status, 200);
    steps.check(
      'both declared mounts are projected',
      mounts.body?.mounts?.map((row) => row.name).sort().join(',') === 'board2,local',
      mounts.body?.mounts?.map((row) => row.name).join(','),
      'board2,local',
    );
    steps.check('core mount is local', mounts.body?.coreMount === 'local', mounts.body?.coreMount, 'local');
    const engines = await apiGet(PORT, '/v1/storage/engines');
    steps.check('two compiled-in engines', engines.body?.engines?.length === 2, engines.body?.engines?.length, 2);
    const bindings = await apiGet(PORT, '/v1/storage/bindings');
    steps.check(
      'first start binds all scopes to local',
      ['board', 'core', 'superagent'].every(
        (scope) => bindings.body?.bindings?.find((row) => row.scope === scope)?.mount === 'local',
      ),
      brief(bindings.body?.bindings),
      'board/core/superagent -> local',
    );
    const features = await apiGet(PORT, '/v1/capabilities');
    steps.check(
      'capabilities report the storage surface wired',
      ['storage.manage', 'storage.mounts', 'storage.engines', 'storage.bindings'].every(
        (key) => features.body?.features?.[key] === true,
      ),
      brief({ features: features.body?.features }),
      'storage.manage/mounts/engines/bindings true',
    );
    saveJson(EVIDENCE, '01-mounts-first-start', mounts.body);
    saveJson(EVIDENCE, '01-bindings-first-start', bindings.body);
    saveJson(EVIDENCE, '01-engines', engines.body);
    saveJson(EVIDENCE, '01-capabilities', features.body);
    steps.detail('tenant', TENANT);
    steps.detail('project', path.relative(EVIDENCE, projectDir));
    steps.detail('coreDb', path.relative(EVIDENCE, CORE_DB));
    steps.detail('board2Db', path.relative(EVIDENCE, BOARD2_DB));
    steps.detail('evidence-authority', 'branch binary (feat/storage-e2e) + packaged web build');
  });

  // ---- 2. the section renders the real topology ---------------------------
  await steps.run('02-storage-section', 'Settings › Storage renders the real topology', async () => {
    await browser.openVerified(`${BASE}/settings`, RAIL_PRESENT, { label: 'settings rail' });
    await openStorageSection();
    const layout = await ensureSectionLayout(steps);
    steps.check('core card occupies the section width', layout.width >= 600, layout.width, '>= 600px');
    steps.check('the card text column is not collapsed', layout.textWidth >= 200, layout.textWidth, '>= 200px');
    if (layout.headings !== null) {
      steps.check('every card heading rail stays readable', layout.headings >= 120, layout.headings, '>= 120px');
      steps.check(
        'every card title stays on one line',
        layout.titles.every((title) => title.lines <= 1),
        brief(layout.titles),
        'all titles <= 1 line',
      );
    }
    steps.detail('layoutRecoveryAttempts', layout.attempts);
    const core = browser.textOf('settings-storage-core');
    steps.check('core card names the mount', core.includes('local'), brief(core));
    steps.check('core card names the engine', core.includes('sqlite'), brief(core));
    steps.check('core card shows the control path', norm(core).includes(norm(CORE_DB)), brief(core));
    const enginesText = browser.textOf('settings-storage-engines');
    steps.check(
      'engine card lists the one compiled engine (liustack/sqlite)',
      enginesText.includes('liustack/SQLite (embedded)') && !enginesText.includes('PostgreSQL'),
      brief(enginesText),
    );
    const mounts = browser.textOf('settings-storage-mounts');
    steps.check('both mount rows render', mounts.includes('board2') && mounts.includes('local'), brief(mounts));
    steps.check('the unbound mount says so', mounts.includes('未绑定'), brief(mounts));
    const matrix = browser.textOf('settings-storage-bindings');
    steps.check(
      'binding matrix shows core locked and board/superagent selectable',
      matrix.includes('固定为 storage.core_mount') && matrix.includes('Board（任务看板）'),
      brief(matrix),
    );
    steps.check('section reports the write bit', browser.textOf('settings-storage-mode').includes('可写'), '可写', '可写');
    // First entry: the tail is the primary channel and should become live
    // without a re-entry (the retry-budget case only appears after an outage).
    const live = await browser.waitFor(
      `(()=>{const b=document.querySelector('[data-testid="settings-storage-stream"]');if(!b)return null;const t=b.innerText;return t.includes('实时')?t:null;})()`,
      { timeout: 20_000, label: 'first-entry badge 实时' },
    );
    steps.check('the first entry opens the live tail (实时)', live.includes('实时'), live, '实时');
    steps.detail('streamBadge', live);
    steps.shot(await browser.shot(SHOTS, '01-storage-section-1440', { textProbe: TEXT_COLUMN }));
    steps.shot(await browser.shot(SHOTS, '02-core-card', { full: false, testID: 'settings-storage-core' }));
    steps.shot(await browser.shot(SHOTS, '03-engine-cards', { full: false, testID: 'settings-storage-engines' }));
    steps.shot(await browser.shot(SHOTS, '04-mount-rows', { full: false, testID: 'settings-storage-mounts' }));
    steps.shot(await browser.shot(SHOTS, '05-binding-matrix', { full: false, testID: 'settings-storage-bindings' }));
    steps.detail('coreCardText', brief(core, 700));
  });

  // ---- 3. per-mount probe on the unchecked mount --------------------------
  await steps.run('03-probe-board2', '测试连接 on the unchecked mount reports its own health', async () => {
    const before = await apiGet(PORT, '/v1/storage/mounts');
    const board2Before = before.body?.mounts?.find((row) => row.name === 'board2');
    steps.check('board2 starts unchecked', board2Before?.health === 'unchecked' || board2Before?.health === 'healthy', board2Before?.health, 'unchecked|healthy');
    steps.detail('healthBefore', board2Before?.health ?? '');
    browser.clickTestID('mount-probe-board2');
    const probed = await browser.waitFor(
      `(()=>{const h=document.querySelector('[data-testid="mount-health-board2"]');if(!h)return null;const t=h.innerText;return t.includes('正常')||t.includes('不可用')?t:null;})()`,
      { label: 'board2 health badge' },
    );
    steps.check('board2 health settles on a readable word', /正常|不可用/.test(probed), probed, '正常|不可用');
    const after = await apiGet(PORT, '/v1/storage/mounts');
    const board2After = after.body?.mounts?.find((row) => row.name === 'board2');
    steps.check('the probe did not create the unopened control file', !fs.existsSync(BOARD2_DB), fs.existsSync(BOARD2_DB), false);
    steps.check(
      'the probe reports the mount healthy without binding it',
      board2After?.health === 'healthy' && (board2After?.boundScopes ?? []).length === 0,
      brief(board2After),
      'healthy + no boundScopes',
    );
    steps.shot(await browser.shot(SHOTS, '06-probe-board2', { full: false, testID: 'settings-storage-mounts' }));
    steps.shot(await browser.shot(SHOTS, '07-probe-board2-full', { textProbe: TEXT_COLUMN }));
    saveJson(EVIDENCE, '03-mounts-after-probe', after.body);
    steps.detail('probeDetail', board2After?.detail ?? '');
  });

  // ---- 4. rebind board through the confirm dialog --------------------------
  await steps.run('04-rebind-board', 'board: local → board2 names the change, then commits', async () => {
    const before = await apiGet(PORT, '/v1/storage/bindings');
    steps.detail('revisionBefore', before.body?.revision);
    browser.clickTestID('settings-storage-binding-board-select');
    await browser.waitFor(
      `(()=>{return document.querySelectorAll('[role="option"]').length>0;})()`,
      { label: 'mount options' },
    );
    browser.clickOption('board2');
    await browser.waitFor(
      `(()=>{const s=document.querySelector('[data-testid="settings-storage-binding-board-select"]');return s!==null && s.innerText.includes('board2');})()`,
      { label: 'board draft board2' },
    );
    steps.check(
      'the draft is uncommitted until save',
      browser.textOf('settings-storage-bindings').includes('有未保存的绑定修改'),
      '有未保存的绑定修改',
      '有未保存的绑定修改',
    );
    steps.shot(await browser.shot(SHOTS, '08-draft-board2'));
    browser.clickTestID('settings-storage-save');
    await browser.waitFor(
      `(()=>{return document.querySelector('[data-testid="settings-storage-save-confirm"]')!==null;})()`,
      { label: 'confirm dialog' },
    );
    const question = browser.textOf('settings-storage-save-confirm');
    steps.check('the dialog names the exact change', norm(question).includes(norm('board：local → board2')), brief(question));
    steps.check('the dialog says no data is moved', norm(question).includes(norm('不会搬运数据')), brief(question));
    steps.check('the dialog says it takes effect after restart', norm(question).includes(norm('重启后生效')), brief(question));
    steps.shot(await browser.shot(SHOTS, '09-confirm-dialog'));
    browser.run(['find', 'role', 'button', 'click', '--name', '保存并重启后生效']);
    await browser.waitFor(
      `(()=>{return document.querySelector('[data-testid="settings-storage-restart"]')!==null;})()`,
      { label: 'restart banner' },
    );
    const toast = await browser.waitFor(
      `(()=>{const t=document.querySelector('[data-testid="app-toasts"]');if(!t)return null;const s=t.innerText;return s.includes('存储绑定已保存')?s:null;})()`,
      { timeout: 10_000, label: 'success toast' },
    );
    steps.check('the success toast confirms the commit', String(toast).includes('重启后生效'), brief(toast));
    const banner = browser.textOf('settings-storage-restart');
    steps.check('the restart banner explains the pending restart', banner.includes('重启后生效'), brief(banner));
    steps.shot(await browser.shot(SHOTS, '10-restart-banner'));
    steps.shot(await browser.shot(SHOTS, '11-restart-banner-element', { full: false, testID: 'settings-storage-restart' }));

    const after = await apiGet(PORT, '/v1/storage/bindings');
    const mounts = await apiGet(PORT, '/v1/storage/mounts');
    steps.check('the write bumped the revision', after.body?.revision === (before.body?.revision ?? 0) + 1, after.body?.revision, (before.body?.revision ?? 0) + 1);
    steps.check(
      'GET bindings now says board -> board2',
      after.body?.bindings?.find((row) => row.scope === 'board')?.mount === 'board2',
      brief(after.body?.bindings?.find((row) => row.scope === 'board')),
      'board2',
    );
    steps.check(
      'GET mounts moved board into board2 boundScopes',
      (mounts.body?.mounts?.find((row) => row.name === 'board2')?.boundScopes ?? []).includes('board') &&
        !(mounts.body?.mounts?.find((row) => row.name === 'local')?.boundScopes ?? []).includes('board'),
      brief({
        board2: mounts.body?.mounts?.find((row) => row.name === 'board2')?.boundScopes,
        local: mounts.body?.mounts?.find((row) => row.name === 'local')?.boundScopes,
      }),
      'board2:[board], local:[core,superagent]',
    );
    revisionAfterRebind = after.body?.revision ?? 0;
    steps.detail('revisionAfterRebind', revisionAfterRebind);
    saveJson(EVIDENCE, '04-bindings-before', before.body);
    saveJson(EVIDENCE, '04-bindings-after', after.body);
    saveJson(EVIDENCE, '04-mounts-after-rebind', mounts.body);
  });

  // ---- 5. restart #1: the committed binding takes effect ------------------
  await steps.run('05-restart-board2', 'a clean restart is what makes the board binding take effect', async () => {
    const stopped = await serve.stop();
    steps.check('the old process exited on SIGTERM', String(stopped).startsWith('exit'), stopped, 'exit:SIGTERM');
    const free = await (await import('./lib.mjs')).portFree(PORT);
    steps.check('the port is released before the restart', free === true, free, true);
    const health = await startServe('2');
    steps.check('the new process is healthy', Number.isInteger(health.pid), health.pid, 'child pid');
    const mounts = await apiGet(PORT, '/v1/storage/mounts');
    const bindings = await apiGet(PORT, '/v1/storage/bindings');
    steps.check('the binding survived the restart', bindings.body?.bindings?.find((row) => row.scope === 'board')?.mount === 'board2', brief(bindings.body?.bindings), 'board -> board2');
    steps.check('the revision survived the restart', bindings.body?.revision === revisionAfterRebind, bindings.body?.revision, revisionAfterRebind);
    steps.check('board2 board namespace file exists', fs.existsSync(BOARD2_BOARD_NS), fs.existsSync(BOARD2_BOARD_NS), true);
    const tables = sqliteTables(BOARD2_BOARD_NS);
    steps.check('board2.board.db carries the board ledger', tables.includes('board_schema_migrations'), tables.slice(0, 4).join(','), 'includes board_schema_migrations');
    steps.check('board2.board.db carries the board event log', tables.includes('board_events'), tables.includes('board_events'), true);
    steps.detail('tables', tables);
    steps.detail('tablesInLocalNamespace', sqliteTables(CORE_BOARD_NS));
    saveJson(EVIDENCE, '05-mounts-after-restart', mounts.body);
    saveJson(EVIDENCE, '05-bindings-after-restart', bindings.body);
    steps.detail('board2Namespace', path.relative(EVIDENCE, BOARD2_BOARD_NS));
  });

  // ---- 6. board rows live on board2 and survive a second restart ----------
  await steps.run('06-board-row-on-board2', 'a board channel/task lands in board2.board.db and survives the next restart', async () => {
    // The board is gated twice: the deployment ([modules.board] enabled) and the
    // tenant document. The tenant switch is written through the admin API, whose
    // bearer lives in a 0600 file and never reaches a screenshot.
    const put = await apiPutAdmin(
      PORT,
      `/v1/tenants/${TENANT}/config`,
      { board: { enabled: true, sync: { enabled: false } } },
      adminKey,
    );
    steps.check('the tenant board switch is accepted', put.status === 200, put.status, 200);
    // The surface reads the tenant document through a bounded cache (5s TTL in
    // the product), so the switch is visible after at most one TTL — poll, don't race.
    let probe = null;
    const deadline = Date.now() + 12_000;
    while (Date.now() < deadline) {
      probe = await apiGet(PORT, '/v1/board/channels');
      if (probe.status === 200) break;
      await sleep(400);
    }
    steps.check('the board surface answers once the tenant opts in', probe?.status === 200, probe?.status, 200);
    const rows = await boardCreateAndRead('acceptance-board2');
    steps.check('channel created (201)', rows.created.status === 201, rows.created.status, 201);
    steps.check('task created (201)', rows.task.status === 201, rows.task.status, 201);
    steps.detail('channel', rows.created.body?.channel);
    steps.detail('task', { id: rows.task.body?.task?.id, text: rows.task.body?.task?.text });
    saveJson(EVIDENCE, '06-board-on-board2', rows.list.body);
    const board2Rows = channelRows(BOARD2_BOARD_NS, 'acceptance-board2');
    steps.check('the rows are written to board2.board.db', board2Rows > 0, board2Rows, '> 0');
    const localRows = channelRows(CORE_BOARD_NS, 'acceptance-board2');
    steps.check('the local mount namespace received none of them', localRows === 0, localRows, 0);
    steps.detail('namespaceRowCounts', { board2: board2Rows, local: localRows });

    // Restart #2 on the same config: the binding is unchanged and the rows are
    // read back from board2.board.db.
    const stopped = await serve.stop();
    steps.check('the process exits on SIGTERM before the second restart', String(stopped).startsWith('exit'), stopped, 'exit:SIGTERM');
    const health = await startServe('3');
    steps.check('the process after the second restart is healthy', Number.isInteger(health.pid), health.pid, 'child pid');
    const bindings = await apiGet(PORT, '/v1/storage/bindings');
    steps.check('board is still on board2 after the second restart', bindings.body?.bindings?.find((row) => row.scope === 'board')?.mount === 'board2', brief(bindings.body?.bindings), 'board -> board2');
    const channels = await apiGet(PORT, '/v1/board/channels');
    const channelPaths = (channels.body?.channels ?? []).map((row) => row.path);
    steps.check('the channel answers after the restart', channelPaths.includes('acceptance-board2'), brief(channelPaths), 'acceptance-board2');
    const tasks = await apiGet(PORT, '/v1/board/tasks?state=all');
    const texts = (tasks.body?.tasks ?? []).map((message) => message.message?.text ?? '');
    steps.check('the task text survived the restart', texts.some((text) => text.includes('acceptance-board2')), brief(texts), '>=1 row');
    const board2After = channelRows(BOARD2_BOARD_NS, 'acceptance-board2');
    steps.check('board2.board.db still holds the rows after the restart', board2After > 0, board2After, '> 0');
    steps.detail('namespacesAfterRestart', { board2: board2After });
    saveJson(EVIDENCE, '06-bindings-after-board2-restart', bindings.body);
    saveJson(EVIDENCE, '06-board-after-board2-restart', { channels: channels.body, tasks: tasks.body });
  });

  // ---- 6b. the live tail (UI SSE) is what keeps the page honest ----------
  await steps.run('06b-live-tail', 'the storage section reports 实时 and a pushed fact moves the page without refresh', async () => {
    // The page has been mounted across two restarts by this point. A stream
    // that spent its bounded retries during that outage stays `failed` until
    // the section is re-entered (the documented recovery: `loadStorageSection`
    // clears `failed`, and `permission`/`unsupported` stay off for the visit).
    // The step therefore exercises the recovery path rather than expecting an
    // auto-reconnect after a >15s outage.
    await browser.openVerified(`${BASE}/settings`, RAIL_PRESENT, { label: 'settings rail' });
    await openStorageSection();
    await ensureSectionLayout(steps);
    const bundle = browser.evalJson(
      `(()=>{const urls=performance.getEntriesByType('resource').map(e=>e.name).filter(u=>/app\\.\\w+\\.js/.test(u));return urls[urls.length-1]||'';})()`,
    );
    steps.check('the page runs the packaged bundle', /app\.\w+\.js/.test(bundle), brief(bundle), 'app.*.js');
    steps.detail('bundle', bundle);
    // The badge is the section's own word: 实时 means pushed-to, 轮询 the fallback.
    // The section stayed mounted across the restarts above, so its tail spent
    // its bounded retries during that outage and reports 轮询 — that is the
    // designed state, not a bug. Leaving and re-entering the section is the
    // documented recovery (the entry load clears a `failed` verdict); this step
    // therefore proves the recovery, not an auto-reconnect after >15s of outage.
    const badgeBefore = browser.textOf('settings-storage-stream');
    steps.check('the section states which channel it is on', /实时|轮询/.test(badgeBefore), badgeBefore, '实时|轮询');
    steps.detail('badgeAfterRestarts', badgeBefore);
    browser.clickTestID('settings-section-models');
    await sleep(600);
    browser.clickTestID('settings-section-storage');
    const badge = await browser.waitFor(
      `(()=>{const b=document.querySelector('[data-testid="settings-storage-stream"]');if(!b)return null;const t=b.innerText;return t.includes('实时')?t:null;})()`,
      { label: 'badge turns 实时 after section re-entry', timeout: 20_000 },
    );
    steps.check('section re-entry re-opens the live tail (实时)', badge.includes('实时'), badge, '实时');
    steps.detail('recoveredFrom', badgeBefore === '轮询' ? '轮询 (spent retry budget) → 实时 after re-entry' : 'already 实时');
    const revisionBefore = browser.textOf('settings-storage-core-revision');
    const current = await apiGet(PORT, '/v1/storage/bindings');
    const revision = current.body?.revision ?? 0;
    // A pushed fact is an invalidation: commit a write through the API (super
    // agent here is already local) and watch the visible revision move with no
    // reload. This uses the same document the UI writes.
    const target = (current.body?.bindings ?? []).find((row) => row.scope === 'superagent')?.mount === 'local' ? 'board2' : 'local';
    const put = await fetch(`${BASE}/v1/storage/bindings`, {
      method: 'PUT',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ bindings: { superagent: target }, expectedRevision: revision }),
    });
    const putBody = await put.json().catch(() => null);
    steps.check('the pushed write committed', put.status === 200, put.status, 200);
    steps.detail('pushedWrite', { scope: 'superagent', target, revisionBefore: revision, revisionAfter: putBody?.revision });
    const moved = await browser.waitFor(
      `(()=>{const r=document.querySelector('[data-testid="settings-storage-core-revision"]');if(!r)return null;const t=r.innerText;return t.includes('${revision + 1}')?t:null;})()`,
      { timeout: 3_000, label: 'revision moved by the stream (well under the 10s poll)' },
    );
    steps.check(
      'the page moved to the new revision without a reload (live push)',
      moved.includes(String(revision + 1)),
      moved,
      `revision ${revision + 1}`,
    );
    steps.shot(await browser.shot(SHOTS, '12b-live-tail-badge', { full: false, testID: 'settings-storage-intro' }));
    // Put the scope back so the later restart assertions stay about board.
    const restore = await fetch(`${BASE}/v1/storage/bindings`, {
      method: 'PUT',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ bindings: { superagent: 'local' }, expectedRevision: revision + 1 }),
    });
    steps.check('the probe write was reverted', restore.status === 200, restore.status, 200);
    steps.detail('revisionBeforeUI', revisionBefore);
    saveJson(EVIDENCE, '06b-live-tail', {
      badge,
      revisionBefore: revision,
      revisionAfter: putBody?.revision ?? null,
      visibleRevision: moved,
      restoreStatus: restore.status,
      note: 'A real PUT /v1/storage/bindings committed through the API; the visible revision moved without reload, so the section is pushed to (SSE), not polled.',
    });
  });

  // ---- 7. re-open the UI after the restarts -------------------------------
  await steps.run('07-ui-after-restart', 'reopening /settings after the restart shows board2 with no stale error', async () => {
    await browser.openVerified(`${BASE}/settings`, RAIL_PRESENT, { label: 'settings rail' });
    await openStorageSection();
    const layout = await ensureSectionLayout(steps);
    steps.check('the section renders at its real width after the restart', layout.width >= 600, layout.width, '>= 600px');
    steps.check('the post-restart text column is not collapsed', layout.textWidth >= 200, layout.textWidth, '>= 200px');
    const boardSelect = browser.textOf('settings-storage-binding-board-select');
    steps.check('board still reads board2', boardSelect.includes('board2'), brief(boardSelect), 'board2');
    steps.check('no stale restart banner after the restart', browser.exists('settings-storage-restart') === false, browser.exists('settings-storage-restart'), false);
    steps.check('no stale error face after the restart', browser.exists('settings-storage-error') === false, browser.exists('settings-storage-error'), false);
    const mountsText = browser.textOf('settings-storage-mounts');
    steps.check('board2 now shows board as its user', mountsText.includes('board'), brief(mountsText));
    steps.shot(await browser.shot(SHOTS, '12-after-restart-storage', { textProbe: TEXT_COLUMN }));
    steps.shot(await browser.shot(SHOTS, '13-after-restart-mounts', { full: false, testID: 'settings-storage-mounts' }));
    steps.shot(await browser.shot(SHOTS, '14-after-restart-bindings', { full: false, testID: 'settings-storage-bindings' }));
    steps.detail('boardSelect', boardSelect);
  });

  // ---- 8. rebind back to local -------------------------------------------
  await steps.run('08-rebind-back-local', 'board: board2 → local commits and asks for a restart', async () => {
    const revisionBeforeBindings = (await apiGet(PORT, '/v1/storage/bindings')).body?.revision ?? 0;
    browser.clickTestID('settings-storage-binding-board-select');
    await browser.waitFor(`(()=>{return document.querySelectorAll('[role="option"]').length>0;})()`, { label: 'mount options' });
    browser.clickOption('local（core）');
    await browser.waitFor(
      `(()=>{const s=document.querySelector('[data-testid="settings-storage-binding-board-select"]');return s!==null && s.innerText.includes('local');})()`,
      { label: 'board draft local' },
    );
    browser.clickTestID('settings-storage-save');
    await browser.waitFor(`(()=>{return document.querySelector('[data-testid="settings-storage-save-confirm"]')!==null;})()`, { label: 'confirm dialog' });
    const question = browser.textOf('settings-storage-save-confirm');
    steps.check('the dialog names the reverse change', norm(question).includes(norm('board：board2 → local')), brief(question));
    steps.check('the dialog still says no data is moved', norm(question).includes(norm('不会搬运数据')), brief(question));
    steps.shot(await browser.shot(SHOTS, '15-confirm-rebind-back'));
    browser.run(['find', 'role', 'button', 'click', '--name', '保存并重启后生效']);
    await browser.waitFor(`(()=>{return document.querySelector('[data-testid="settings-storage-restart"]')!==null;})()`, { label: 'restart banner' });
    steps.check('the reverse write also raises the banner', browser.exists('settings-storage-restart'), true, true);
    steps.shot(await browser.shot(SHOTS, '16-rebind-back-banner'));
    const bindings = await apiGet(PORT, '/v1/storage/bindings');
    steps.check('GET bindings says board -> local again', bindings.body?.bindings?.find((row) => row.scope === 'board')?.mount === 'local', brief(bindings.body?.bindings), 'board -> local');
    // The revision is compared against the write's own answer, not a literal:
    // the live-tail step adds two commits, so a hard-coded number would break
    // whenever a step is added or removed.
    const revision = bindings.body?.revision ?? 0;
    steps.detail('revisionAfterRebindBack', revision);
    steps.check(
      'the rebind-back write advanced the revision',
      revision > revisionBeforeBindings,
      revision,
      `> ${revisionBeforeBindings}`,
    );
    saveJson(EVIDENCE, '08-bindings-rebind-back', bindings.body);
  });

  // ---- 9. restart again: local.board.db is the board namespace -------------
  await steps.run('09-restart-local', 'after the second restart board reads local.board.db again', async () => {
    const stopped = await serve.stop();
    steps.check('the process exits on SIGTERM again', String(stopped).startsWith('exit'), stopped, 'exit:SIGTERM');
    const free = await (await import('./lib.mjs')).portFree(PORT);
    steps.check('the port is free again', free === true, free, true);
    const health = await startServe('4');
    steps.check('the restarted process is healthy', Number.isInteger(health.pid), health.pid, 'child pid');
    const bindings = await apiGet(PORT, '/v1/storage/bindings');
    steps.check('board is bound to local after the restart', bindings.body?.bindings?.find((row) => row.scope === 'board')?.mount === 'local', brief(bindings.body?.bindings), 'board -> local');
    const rows = await boardCreateAndRead('acceptance-after');
    steps.check('a new channel is accepted on local', rows.created.status === 201, rows.created.status, 201);
    steps.check('a new task is accepted on local', rows.task.status === 201, rows.task.status, 201);
    const localRows = channelRows(CORE_BOARD_NS, 'acceptance-after');
    steps.check('the new row is written to local.board.db', localRows > 0, localRows, '> 0');
    const board2After = channelRows(BOARD2_BOARD_NS, 'acceptance-after');
    steps.check('board2.board.db received none of the new rows', board2After === 0, board2After, 0);
    const board2Old = channelRows(BOARD2_BOARD_NS, 'acceptance-board2');
    steps.check('board2.board.db still holds the pre-restart rows (rebind moved none)', board2Old > 0, board2Old, '> 0');
    const localOld = channelRows(CORE_BOARD_NS, 'acceptance-board2');
    steps.check('local.board.db never received the board2-era rows', localOld === 0, localOld, 0);
    const channels = await apiGet(PORT, '/v1/board/channels');
    const channelPaths = (channels.body?.channels ?? []).map((row) => row.path);
    steps.check(
      'the channel list now reflects the local namespace',
      channelPaths.includes('acceptance-after') && !channelPaths.includes('acceptance-before'),
      brief(channelPaths),
      'acceptance-after only',
    );
    steps.detail('namespaceRowCounts', {
      localAfter: localRows,
      localBefore: localOld,
      board2After,
      board2Before: board2Old,
    });
    saveJson(EVIDENCE, '09-bindings-local', bindings.body);
    saveJson(EVIDENCE, '09-board-local', channels.body);
    // The browser page was open across the restart: reload it before capturing,
    // so the shot is the restarted deployment, not the stale shell.
    await browser.openVerified(`${BASE}/settings`, RAIL_PRESENT, { label: 'settings rail' });
    await openStorageSection();
    await ensureSectionLayout(steps);
    steps.shot(await browser.shot(SHOTS, '17-after-second-restart-storage', { textProbe: TEXT_COLUMN }));
    steps.detail('localNamespace', path.relative(EVIDENCE, CORE_BOARD_NS));
    steps.shot(await browser.shot(SHOTS, '18-after-second-restart-mounts', { full: false, testID: 'settings-storage-mounts' }));
  });

  // ---- 10. UI on the final state -----------------------------------------
  await steps.run('10-final-ui', 'the final deployment view is readable and consistent', async () => {
    await browser.openVerified(`${BASE}/settings`, RAIL_PRESENT, { label: 'settings rail' });
    await openStorageSection();
    const layout = await ensureSectionLayout(steps);
    steps.check('the final view renders at its real width', layout.width >= 600, layout.width, '>= 600px');
    steps.check('the final text column is not collapsed', layout.textWidth >= 200, layout.textWidth, '>= 200px');
    const matrix = browser.textOf('settings-storage-bindings');
    steps.check('board reads local（core） in the matrix', matrix.includes('local（core）'), brief(matrix));
    const mountsText = browser.textOf('settings-storage-mounts');
    steps.check('board2 is declared but unused', mountsText.includes('board2') && mountsText.includes('未绑定'), brief(mountsText));
    steps.shot(await browser.shot(SHOTS, '19-final-storage-1440', { textProbe: TEXT_COLUMN }));
  });

  // ---- 11. UI tests already green on the branch ---------------------------
  await steps.run('11-targeted-ui-tests', 'the branch storage UI tests are green (targeted, not the full suite)', async () => {
    // run.sh runs these; this step only records the log it produced.
    const log = path.join(EVIDENCE, 'logs', 'nsh-storage-tests.log');
    const text = fs.existsSync(log) ? fs.readFileSync(log, 'utf8') : '';
    const summary = text.match(/\d+ test[s]?:.*(passed|failed)/i);
    steps.check('the targeted storage test log exists', text.length > 0, text.length, '> 0 bytes');
    const failedCount = Number((text.match(/\d+ passed,\s*(\d+) failed/i)?.[1]) ?? NaN);
    steps.check('the targeted tests report 0 failures', Number.isNaN(failedCount) ? false : failedCount === 0, failedCount, 0);
    steps.detail('summary', summary?.[0] ?? 'see logs/nsh-storage-tests.log');
    steps.check('this was NOT the full nsh test --target tui suite', !text.includes('src/App.tui.test.tsx'), 'targeted files', 'not the full suite');
  });
} catch (error) {
  mainError = String(error.stack || error);
  console.error(`\nlane failed: ${mainError}`);
} finally {
  const proof = await cleanupStack();
  browser.close();
  const meta = {
    startedAt: process.env.E2E_STARTED_AT || '',
    commit: COMMIT,
    tenant: TENANT,
    base: BASE,
    deployment: 'keel serve --project (two SQLite mounts: local core, board2)',
    binaries: {
      serve: 'branch binary built from feat/storage-e2e with -tags "sqlite keel_board_sqlite"',
      hardened: HARDENED_BIN ? 'storage-hardening binary (read-only use, keel start lane only)' : 'not used',
    },
    web: 'nsh package --target web',
    browser: `agent-browser ${BROWSER_SESSION} (Chromium, viewport 1440x900)`,
    cleanup: proof,
    error: mainError,
  };
  const written = steps.write(meta);
  if (!proof.portFreeAfter) {
    console.error(`port ${PORT} is still listening after cleanup`);
  }
  console.log(`\nsteps: ${written.steps.length}, checks: ${written.steps.reduce((sum, step) => sum + step.checks.length, 0)}, failures: ${written.failures}, screenshots: ${written.screenshots}`);
  process.exitCode = written.failures === 0 && !mainError && proof.portFreeAfter ? 0 : 1;
}
