#!/usr/bin/env node
// Script-generated driver for the five state faces of Settings › Storage.
//
// The states are captured by `nsh test --target web` running the repo's own
// evidence template (web/evidence/settings-storage-states.template.tsx), which
// mounts the real `StorageSection` over the real `KeelHttp` and the real store
// state machine, with an in-memory transport that answers the documented
// statuses. That makes it valid for STATE VISUALS (loading / empty / error /
// permission / not wired / probe failure) — the section's own state handling is
// what is under test — while the SUCCESS face in this report is the real
// deployment flow from e2e.mjs, never a fixture.
//
// Usage: node states.mjs
//   E2E_EVIDENCE, E2E_WEB (repo web/ dir), E2E_WEB_DIR (packaged build) env.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

import { saveJson, Steps } from './lib.mjs';

const EVIDENCE = process.env.E2E_EVIDENCE || '';
const WEB = process.env.E2E_WEB || '';
if (!EVIDENCE || !WEB) {
  console.error('missing E2E_EVIDENCE/E2E_WEB');
  process.exit(2);
}

const SHOTS = path.join(EVIDENCE, 'shots', 'states');
fs.mkdirSync(SHOTS, { recursive: true });
const steps = new Steps(EVIDENCE);

const template = path.join(WEB, 'evidence/settings-storage-states.template.tsx');
const discovered = path.join(WEB, 'storage-states-capture.test.tsx');
const logPath = path.join(EVIDENCE, 'logs', 'nsh-storage-states.log');

/** The six fixture states the harness answers (the section's own faces). */
const STATES = [
  { scenario: 'loading', face: 'loading', testID: 'settings-storage-loading', name: '01-loading' },
  { scenario: 'empty', face: 'empty', testID: 'settings-storage-mounts-empty', name: '02-empty' },
  { scenario: 'error', face: 'error', testID: 'settings-storage-error', name: '03-error' },
  { scenario: 'permission', face: 'permission', testID: 'settings-storage-read-only', name: '04-permission' },
  { scenario: 'notwired', face: 'not-wired', testID: 'settings-storage-error', name: '05-not-wired' },
  { scenario: 'probe-fail', face: 'probe-fail', testID: 'mount-probe-error-archive', name: '06-probe-fail' },
];

const source = fs
  .readFileSync(template, 'utf8')
  .replaceAll('__REPORT_DIR__', SHOTS.replaceAll('\\', '/'));
fs.writeFileSync(discovered, source);

let code = 0;
let output = '';
try {
  output = execFileSync('nsh', ['test', '--target', 'web', 'storage-states-capture.test.tsx'], {
    cwd: WEB,
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'pipe'],
    // `.nsh/bin` is deliberately absent (#222 P2): the release setup action
    // installs nsh into that directory, so prepending it here could resolve a
    // different `nsh` than the one run.sh pinned out of the caller's PATH.
    env: { ...process.env, PATH: `${process.env.HOME}/.cargo/bin:${process.env.PATH}` },
    timeout: 8 * 60_000,
    maxBuffer: 64 * 1024 * 1024,
  });
} catch (error) {
  code = typeof error.status === 'number' ? error.status : 1;
  output = `${error.stdout ?? ''}\n${error.stderr ?? ''}`;
} finally {
  fs.rmSync(discovered, { force: true });
  fs.mkdirSync(path.dirname(logPath), { recursive: true });
  fs.writeFileSync(logPath, output);
}

await steps.run('S1-five-states', 'the five state faces are captured from the real section', async () => {
  steps.check('the capture run succeeded', code === 0, code, 0);
  for (const state of STATES) {
    const file = path.join(SHOTS, `${state.name}.png`);
    const exists = fs.existsSync(file);
    const size = exists ? fs.statSync(file).size : 0;
    steps.check(`${state.face}: screenshot written and non-empty`, exists && size > 8_000, `${exists} ${size}B`, 'exists, > 8KB');
    if (exists) steps.shot(file);
  }
  steps.detail('authority', 'harness transport (fixture answers) — valid for state visuals, not for the success flow');
  steps.detail('successFace', 'real deployment flow: steps 02–10 of this report');
  steps.detail('log', path.relative(EVIDENCE, logPath));
});

const meta = {
  lane: 'keel-storage-e2e-states',
  command: 'nsh test --target web storage-states-capture.test.tsx',
  browser: 'nsh web host (in-process, 1440x900)',
  web: 'repo web/ (branch commit)',
  failures: steps.failures,
};
const written = steps.write(meta, 'states-steps.json');
fs.writeFileSync(
  path.join(EVIDENCE, 'states.json'),
  `${JSON.stringify({ states: STATES, failures: written.failures, shots: SHOTS.replaceAll('\\', '/') }, null, 2)}\n`,
);
saveJson(EVIDENCE, 'states', STATES);
console.log(`\nstates: ${STATES.length}, failures: ${written.failures}`);
process.exitCode = written.failures === 0 ? 0 : 1;
