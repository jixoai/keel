#!/usr/bin/env node
// Render steps.json + local-start.json + the screenshots into one HTML report.
//
//   node report.mjs <evidence-dir>
//
// The report is generated, never hand-written: every step, assertion, command
// output, API body, database fact and screenshot comes from the files the lanes
// wrote. The UNCOVERED list is derived from the acceptance requirement table
// below against what the step log actually recorded, so a silent gap fails the
// build instead of hiding in prose.
import fs from 'node:fs';
import path from 'node:path';

const DIR = process.argv[2];
if (!DIR) {
  console.error('usage: report.mjs <evidence-dir>');
  process.exit(2);
}
const readJson = (file, fallback = null) => {
  try {
    return JSON.parse(fs.readFileSync(path.join(DIR, file), 'utf8'));
  } catch {
    return fallback;
  }
};
const readText = (file) => {
  try {
    return fs.readFileSync(path.join(DIR, file), 'utf8');
  } catch {
    return '';
  }
};

const main = readJson('steps.json');
const local = readJson('local-start.json');
const states = readJson('states-steps.json');
const statesMeta = readJson('states.json', { states: [] });
const cleanupFile = readJson('cleanup.json', null);

/**
 * The acceptance matrix: one row per requirement in the change's task list.
 * `covered` is true only when the lane recorded the named step and every
 * screenshot the step promised exists on disk.
 */
const REQUIREMENTS = [
  {
    id: 'R1',
    text: 'A real `keel serve --project` deployment declares two SQLite mounts (core `local`, second `board2`) with `[modules.board] enabled` and `auth = "local-only"` on a 13600-13799 port.',
    steps: ['01-serve-two-mounts'],
    shots: [],
    evidence: ['data/01-mounts-first-start.json', 'runtime/serve-project/keel.toml'],
  },
  {
    id: 'R2',
    text: 'The binary is built with `-tags "sqlite keel_board_sqlite"` and the web bundle is the `nsh package --target web` output, served as `--web-dir`.',
    steps: ['01-serve-two-mounts', '02-storage-section'],
    shots: [],
    // The build logs exist only when the runner rebuilt in this run; a reuse run
    // says so in build.json, and the deployment step records which binary served.
    optionalEvidence: ['logs/go-build.log', 'logs/nsh-package.log'],
  },
  {
    id: 'R3',
    text: 'Settings › Storage shows the core card, both engine cards, the mount rows and the binding matrix, and the screenshot is at the section’s real width.',
    steps: ['02-storage-section'],
    shots: ['shots/web/01-storage-section-1440.png', 'shots/web/02-core-card.png', 'shots/web/03-engine-cards.png', 'shots/web/04-mount-rows.png', 'shots/web/05-binding-matrix.png'],
    evidence: [],
  },
  {
    id: 'R4',
    text: 'Per-mount 测试连接 on the unchecked `board2` runs, its health transition is captured, and the probe does not create the unopened control file.',
    steps: ['03-probe-board2'],
    shots: ['shots/web/06-probe-board2.png', 'shots/web/07-probe-board2-full.png'],
    evidence: ['data/03-mounts-after-probe.json'],
  },
  {
    id: 'R5',
    text: 'Changing `board` from `local` to `board2` shows a confirm dialog that names the change and says no data is moved; confirming raises the restart banner and the success toast.',
    steps: ['04-rebind-board'],
    shots: ['shots/web/08-draft-board2.png', 'shots/web/09-confirm-dialog.png', 'shots/web/10-restart-banner.png', 'shots/web/11-restart-banner-element.png'],
    evidence: ['data/04-bindings-before.json', 'data/04-bindings-after.json', 'data/04-mounts-after-rebind.json'],
  },
  {
    id: 'R6',
    text: 'GET /v1/storage/bindings and GET /v1/storage/mounts are recorded before/after: revision bumps, board mount changes, board lands in board2’s `boundScopes`.',
    steps: ['04-rebind-board'],
    shots: [],
    evidence: ['data/04-bindings-before.json', 'data/04-bindings-after.json', 'data/04-mounts-after-rebind.json'],
  },
  {
    id: 'R7',
    text: 'A board channel + task created on `board2` is written to `board2.board.db` (not `local.board.db`) and persists across a further restart that keeps board on `board2`.',
    steps: ['05-restart-board2', '06-board-row-on-board2'],
    shots: [],
    evidence: ['data/05-bindings-after-restart.json', 'data/05-mounts-after-restart.json', 'data/06-board-on-board2.json', 'data/06-board-after-board2-restart.json'],
  },
  {
    id: 'R7b',
    text: 'The storage page tails `GET /v1/storage/events`: the 实时 badge shows and a `PUT /v1/storage/bindings` committed through the API moves the visible revision without a page reload (the section is pushed to, not polled).',
    steps: ['06b-live-tail'],
    shots: ['shots/web/12b-live-tail-badge.png'],
    evidence: ['data/06b-live-tail.json'],
  },
  {
    id: 'R8',
    text: 'Re-opening /settings and the Storage section after the restart shows board still on `board2` with no stale error or stale restart banner.',
    steps: ['07-ui-after-restart'],
    shots: ['shots/web/12-after-restart-storage.png', 'shots/web/13-after-restart-mounts.png', 'shots/web/14-after-restart-bindings.png'],
    evidence: [],
  },
  {
    id: 'R9',
    text: 'Rebinding `board` back to `local` + restarting again uses `local.board.db`, and `board2.board.db` keeps its own rows (the rebind moved no data).',
    steps: ['08-rebind-back-local', '09-restart-local'],
    shots: ['shots/web/15-confirm-rebind-back.png', 'shots/web/16-rebind-back-banner.png', 'shots/web/17-after-second-restart-storage.png', 'shots/web/18-after-second-restart-mounts.png'],
    evidence: ['data/08-bindings-rebind-back.json', 'data/09-bindings-local.json', 'data/09-board-local.json'],
  },
  {
    id: 'R10',
    text: 'Five states are captured: loading, empty, error, permission/read-only, and success (the real flow). The harness transport covers loading/empty/error/permission/not-wired/probe-fail and is labelled as such.',
    steps: ['S1-five-states', '04-rebind-board'],
    shots: [
      'shots/states/01-loading.png',
      'shots/states/02-empty.png',
      'shots/states/03-error.png',
      'shots/states/04-permission.png',
      'shots/states/05-not-wired.png',
      'shots/states/06-probe-fail.png',
      'shots/web/01-storage-section-1440.png',
    ],
    evidence: ['states.json'],
  },
  {
    id: 'R11',
    text: 'macOS local path: `KEEL_HOME=<tmp> keel start --no-open` writes `$KEEL_HOME/config.toml`, `$KEEL_HOME/data/keel.db` and `$KEEL_HOME/storage-identity.json`, serves the single `local` mount in the UI, and `keel storage mounts --config` mints no `$KEEL_HOME/.keel/` anchor.',
    steps: ['L1-local-start', 'L2-local-ui', 'L3-anchor-single'],
    shots: ['shots/local/01-local-storage-1440.png', 'shots/local/02-local-mounts.png', 'shots/local/03-local-engines.png', 'shots/local/04-local-binding-matrix.png'],
    evidence: ['local-start.json', 'data/L1-local-config-document.json', 'data/L1-local-mounts.json', 'data/L3-storage-mounts-cli.json'],
  },
  {
    id: 'R12',
    text: 'Every process started is stopped and the ports are proven no longer listening.',
    steps: ['L4-cleanup', '05-restart-board2', '06-board-row-on-board2', '09-restart-local'],
    shots: [],
    evidence: ['steps.json', 'local-start.json'],
  },
];

const allSteps = [
  ...(main?.steps ?? []),
  ...(local?.steps ?? []),
  ...(states?.steps ?? []),
];
const stepById = new Map(allSteps.map((step) => [step.id, step]));
const localById = stepById;
const stepAnchor = (id) => `#step-${id}`;

const missingShots = (files) => files.filter((file) => !fs.existsSync(path.join(DIR, file)));
const buildInfo = readJson('build.json', { rebuilt: false, reason: 'no build manifest' });

const uncovered = [];
for (const requirement of REQUIREMENTS) {
  const missingSteps = requirement.steps.filter((id) => {
    const step = stepById.get(id) ?? localById.get(id);
    return !step || step.status !== 'passed';
  });
  const missingFiles = missingShots([...requirement.shots, ...(requirement.evidence ?? [])]);
  // Optional evidence is required only when the manifest says it should exist.
  const optionalGap =
    requirement.optionalEvidence && buildInfo.rebuilt
      ? missingShots(requirement.optionalEvidence)
      : [];
  const failedChecks = requirement.steps
    .map((id) => stepById.get(id) ?? localById.get(id))
    .filter(Boolean)
    .flatMap((step) => (step.checks ?? []).filter((check) => !check.ok));
  if (missingSteps.length || missingFiles.length || optionalGap.length || failedChecks.length) {
    uncovered.push({ requirement, missingSteps, missingFiles: [...missingFiles, ...optionalGap], failedChecks });
  }
}

const esc = (value) =>
  String(value ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');

const badge = (ok, okText = 'PASS', badText = 'FAIL') =>
  `<span class="badge ${ok ? 'ok' : 'bad'}">${ok ? okText : badText}</span>`;

const statusBadge = (status) => badge(status === 'passed', 'PASS', 'FAIL');

const checksTable = (checks) => {
  if (!checks?.length) return '<p class="muted">没有断言。</p>';
  const rows = checks
    .map(
      (check) => `<tr class="${check.ok ? '' : 'failed'}">
  <td>${esc(check.label)}</td>
  <td>${check.ok ? 'PASS' : 'FAIL'}</td>
  <td><code>${esc(check.actual ?? '')}</code></td>
  <td>${check.expected === undefined ? '' : `<code>${esc(JSON.stringify(check.expected))}</code>`}</td>
</tr>`,
    )
    .join('\n');
  return `<table><thead><tr><th>断言</th><th>结果</th><th>实际</th><th>期望</th></tr></thead><tbody>${rows}</tbody></table>`;
};

const shotGrid = (files, dir = DIR) => {
  if (!files?.length) return '<p class="muted">没有截图。</p>';
  return `<div class="shots">${files
    .map((file) => {
      const exists = fs.existsSync(path.join(dir, file));
      const src = esc(file);
      return exists
        ? `<figure><a href="${src}"><img src="${src}" loading="lazy" alt="${esc(file)}"></a><figcaption>${src}</figcaption></figure>`
        : `<figure class="missing"><div>missing<br><code>${src}</code></div><figcaption>${src}</figcaption></figure>`;
    })
    .join('\n')}</div>`;
};

const details = (value) => {
  if (!value || !Object.keys(value).length) return '';
  return `<details><summary>结构化细节</summary><pre>${esc(JSON.stringify(value, null, 2))}</pre></details>`;
};

const stepSection = (step, index, dir = DIR) => `<section class="step" id="step-${esc(step.id)}">
  <h3>${String(index + 1).padStart(2, '0')} · ${esc(step.title)} ${statusBadge(step.status)}</h3>
  <p class="meta">${esc(step.id)} · ${step.durationMs ?? 0} ms · ${(step.checks ?? []).length} 条断言 · ${(step.screenshots ?? []).length} 张图</p>
  ${step.details?.error ? `<pre class="error">${esc(step.details.error)}</pre>` : ''}
  ${checksTable(step.checks)}
  ${shotGrid(step.screenshots, dir)}
  ${details(step.details)}
</section>`;

const laneSection = (title, data, dir = DIR) => {
  if (!data || !Array.isArray(data.steps)) return `<section class="step"><h3>${esc(title)}</h3><p class="muted">该 lane 没有产出步骤记录。</p></section>`;
  return `<section class="lane">
  <h2>${esc(title)}</h2>
  <p class="meta">${esc(data.lane ?? '')} · ${data.steps.length} 步 · ${data.steps.reduce((sum, step) => sum + (step.checks ?? []).length, 0)} 条断言 · ${
    data.steps.reduce((sum, step) => sum + (step.checks ?? []).filter((check) => !check.ok).length, 0)
  } 条失败 · ${data.steps.reduce((sum, step) => sum + (step.screenshots ?? []).length, 0)} 张图</p>
  ${data.error ? `<pre class="error">${esc(data.error)}</pre>` : ''}
  ${data.steps.map((step, index) => stepSection(step, index, dir)).join('\n')}
</section>`;
};

// Requirement coverage table: each row links to its steps or names the gap.
const coverageRows = REQUIREMENTS.map((requirement) => {
  const gap = uncovered.find((entry) => entry.requirement.id === requirement.id);
  const links = requirement.steps
    .map((id) => {
      const step = stepById.get(id) ?? localById.get(id);
      const where = stepById.has(id) ? '#step-' + id : '#local-' + id;
      return `<a href="${where}">${esc(id)}</a>`;
    })
    .join(', ');
  const gapText = gap
    ? [
        gap.missingSteps.length ? `缺步骤：${gap.missingSteps.map(esc).join(', ')}` : '',
        gap.missingFiles.length ? `缺文件：${gap.missingFiles.map(esc).join(', ')}` : '',
        gap.failedChecks.length ? `失败断言：${gap.failedChecks.map((check) => esc(check.label)).join(', ')}` : '',
      ]
        .filter(Boolean)
        .join('；')
    : '';
  return `<tr class="${gap ? 'failed' : ''}">
  <td><code>${esc(requirement.id)}</code></td>
  <td>${esc(requirement.text)}</td>
  <td>${links}</td>
  <td>${gap ? `UNCOVERED：${gapText}` : badge(true, 'COVERED', '')}</td>
</tr>`;
}).join('\n');

// The command log: every lane's command plus the logs the runner kept.
const logs = fs
  .readdirSync(path.join(DIR, 'logs'))
  .filter((file) => file.endsWith('.log'))
  .sort();
const logBlocks = logs
  .map((file) => {
    const text = readText(path.join('logs', file));
    return `<details><summary><code>logs/${esc(file)}</code> (${text.length} bytes)</summary><pre>${esc(text.slice(0, 40_000))}</pre></details>`;
  })
  .join('\n');

const dataFiles = fs
  .readdirSync(path.join(DIR, 'data'))
  .filter((file) => file.endsWith('.json'))
  .sort();
const dataBlocks = dataFiles
  .map((file) => {
    const text = readText(path.join('data', file));
    return `<details><summary><code>data/${esc(file)}</code></summary><pre>${esc(text.slice(0, 30_000))}</pre></details>`;
  })
  .join('\n');

const totalSteps = (main?.steps ?? []).length + (local?.steps ?? []).length;
const mainChecks = (main?.steps ?? []).reduce((sum, step) => sum + (step.checks ?? []).length, 0);
const localChecks = (local?.steps ?? []).reduce((sum, step) => sum + (step.checks ?? []).length, 0);
const stateShotCount = (statesMeta.states ?? []).filter((state) => fs.existsSync(path.join(DIR, 'shots/states', `${state.name}.png`))).length;
const portProof = {
  twoMount: main?.cleanup ?? null,
  local: local?.cleanup ?? null,
};

const environmentRows = Object.entries({
  productHead: buildInfo.head ?? main?.commit ?? 'unknown',
  harnessCommit: buildInfo.harnessCommit ?? 'unknown',
  buildTags: Array.isArray(buildInfo.tags) ? (buildInfo.tags.length ? buildInfo.tags.join(' ') : '[] (no build tags)') : String(buildInfo.tags ?? 'unknown'),
  binarySize: buildInfo.binaryBytes ? `${(buildInfo.binaryBytes / 1024 / 1024).toFixed(1)} MB` : 'unknown',
  buildFlags: [buildInfo.trimpath ? '-trimpath' : '', buildInfo.ldflags ?? ''].filter(Boolean).join(' ') || 'unknown',
  rebuiltThisRun: buildInfo.rebuilt === true ? 'yes' : 'no (reused a binary built from the same head)',
  deployment: main?.deployment ?? '',
  serveBinary: main?.binaries?.serve ?? '',
  hardenedBinary: main?.binaries?.hardened ?? local?.anchorCliBinary ?? '',
  web: main?.web ?? '',
  browser: main?.browser ?? '',
  tenant: main?.tenant ?? '',
  evidence: DIR,
  generatedAt: new Date().toISOString(),
  note: '本报告是文件产物，没有公网链接；部署证据全部来自本机回环。',
})
  .map(([key, value]) => `<tr><th>${esc(key)}</th><td>${esc(value)}</td></tr>`)
  .join('\n');

const uncoveredBlock = uncovered.length
  ? `<section class="card bad-card"><h2>UNCOVERED：${uncovered.length} 条</h2>
  <table><thead><tr><th>需求</th><th>缺口</th></tr></thead><tbody>
  ${uncovered
    .map(
      (entry) => `<tr class="failed"><td><code>${esc(entry.requirement.id)}</code></td><td>${esc(
        [
          entry.missingSteps.length ? `缺步骤 ${entry.missingSteps.join(', ')}` : '',
          entry.missingFiles.length ? `缺文件 ${entry.missingFiles.join(', ')}` : '',
          entry.failedChecks.length ? `失败断言 ${entry.failedChecks.map((check) => check.label).join('; ')}` : '',
        ].join('；'),
      )}</td></tr>`,
    )
    .join('\n')}
  </tbody></table></section>`
  : `<section class="card ok-card"><h2>UNCOVERED：0</h2><p>验收矩阵的每一条都有一个通过的真实步骤和它承诺的截图/证据文件。</p></section>`;

const html = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>keel-storage-mounts E2E — ${esc(main?.commit ?? '')}</title>
<style>
:root { color-scheme: light dark; --bg:#f7f8fa; --card:#fff; --ink:#16181d; --muted:#626b7a; --line:#e3e6ec; --ok:#0a7a3d; --bad:#b42318; --warn:#8a5a00; --accent:#0b5ed7; }
@media (prefers-color-scheme: dark) { :root { --bg:#111318; --card:#181b22; --ink:#e8ebf1; --muted:#9aa4b2; --line:#2a2f39; --ok:#4ade80; --bad:#f87171; --warn:#fbbf24; --accent:#60a5fa; } }
* { box-sizing: border-box; }
body { margin:0; padding:28px; background:var(--bg); color:var(--ink); font:14px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI","Noto Sans SC",sans-serif; }
main { max-width:1240px; margin:0 auto; }
h1 { font-size:26px; margin:0 0 4px; }
h2 { font-size:18px; margin:26px 0 8px; }
h3 { font-size:15px; margin:0 0 6px; display:flex; gap:10px; align-items:center; flex-wrap:wrap; }
p { margin:8px 0; }
.muted { color:var(--muted); }
.meta { color:var(--muted); font-size:12px; }
.badge { display:inline-block; padding:2px 8px; border-radius:999px; font-size:11px; font-weight:700; letter-spacing:.04em; }
.badge.ok { background:rgba(10,122,61,.12); color:var(--ok); }
.badge.bad { background:rgba(180,35,24,.12); color:var(--bad); }
.card { background:var(--card); border:1px solid var(--line); border-radius:12px; padding:16px 20px; margin:16px 0; }
.ok-card { border-left:4px solid var(--ok); }
.bad-card { border-left:4px solid var(--bad); }
.grid { display:grid; grid-template-columns:repeat(auto-fit,minmax(160px,1fr)); gap:12px; margin:12px 0; }
.kpi { border:1px solid var(--line); border-radius:10px; padding:12px; }
.kpi b { display:block; font-size:22px; }
.banner { border-left:4px solid var(--warn); background:rgba(138,90,0,.08); padding:10px 14px; border-radius:6px; margin:12px 0; }
table { width:100%; border-collapse:collapse; margin:10px 0; font-size:13px; }
th, td { text-align:left; vertical-align:top; border-bottom:1px solid var(--line); padding:7px 8px; }
th { color:var(--muted); font-weight:600; }
tr.failed td { background:rgba(180,35,24,.06); }
code { font:12px/1.45 ui-monospace,SFMono-Regular,Menlo,monospace; background:rgba(127,127,127,.12); padding:1px 4px; border-radius:4px; word-break:break-word; }
pre { white-space:pre-wrap; word-break:break-word; background:rgba(127,127,127,.08); padding:10px; border-radius:8px; font:12px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace; max-height:520px; overflow:auto; }
pre.error { border-left:3px solid var(--bad); }
.step { border-top:1px solid var(--line); padding:14px 0; }
.shots { display:grid; grid-template-columns:repeat(auto-fit,minmax(320px,1fr)); gap:14px; margin:12px 0; }
figure { margin:0; border:1px solid var(--line); border-radius:10px; overflow:hidden; background:var(--bg); }
figure img { display:block; width:100%; height:auto; }
figure.missing { padding:18px; color:var(--bad); font-size:12px; }
figcaption { padding:6px 8px; font-size:11px; color:var(--muted); word-break:break-all; }
details { margin:10px 0; }
ul { margin:8px 0; }
.toc a { margin-right:12px; }
</style>
</head>
<body>
<main>
<h1>keel-storage-mounts · 存储挂载端到端验收</h1>
<p class="meta">commit <code>${esc(main?.commit ?? '')}</code> · 报告由 <code>scripts/keel-storage-e2e/report.mjs</code> 从 steps.json / local-start.json 生成</p>

<section class="card">
  <h2>结论</h2>
  <div class="grid">
    <div class="kpi"><b>${totalSteps}</b>验收步骤</div>
    <div class="kpi"><b>${mainChecks + localChecks}</b>断言</div>
    <div class="kpi"><b>${(main?.failures ?? 1) + (local?.failures ?? 1) + uncovered.length}</b>失败/缺口</div>
    <div class="kpi"><b>${(main?.screenshots ?? 0) + (local?.screenshots ?? 0) + stateShotCount}</b>截图</div>
    <div class="kpi"><b>${uncovered.length === 0 ? '0' : uncovered.length}</b>UNCOVERED</div>
  </div>
  ${badge(uncovered.length === 0 && (main?.failures ?? 1) === 0 && (local?.failures ?? 1) === 0, 'VERIFIED', 'NOT VERIFIED')}
  <p>两条 SQLite 挂载的真实部署（core <code>local</code> + 第二挂载 <code>board2</code>）在真实浏览器里改绑 board、重启、再改回；
  board 的行落在被绑定的命名空间文件里，改绑没有搬运任何数据。macOS 本地路径另用临时 <code>KEEL_HOME</code> 跑 <code>keel start</code>。</p>
  <div class="banner">二进制归属：两挂载 lane 用本分支（<code>feat/storage-e2e</code>）构建的二进制；<code>keel start</code> 的 UI/配置/数据库/锚点同样用本分支二进制；
  <code>keel storage mounts --config</code> 的“不产生第二个锚点”断言用 <code>storage-hardening</code> 构建（该修复尚未进入本分支 base），报告逐条标注。</div>
</section>

${uncoveredBlock}

<section class="card">
  <h2>验收矩阵</h2>
  <table><thead><tr><th>编号</th><th>需求</th><th>步骤</th><th>覆盖</th></tr></thead><tbody>
  ${coverageRows}
  </tbody></table>
</section>

<section class="card">
  <h2>环境与命令</h2>
  <table>${environmentRows}</table>
  <h3>启动的命令</h3>
  <pre>${esc(local?.command ?? '')}
# two-mount lane (spawned by run.sh)
$KEEL_BIN serve --project &lt;evidence&gt;/runtime/serve-project --config &lt;evidence&gt;/runtime/serve-project/global.toml --web-dir &lt;packaged web&gt;</pre>
  <h3>日志文件</h3>
  ${logBlocks || '<p class="muted">没有日志。</p>'}
  <h3>结构化证据</h3>
  ${dataBlocks || '<p class="muted">没有数据文件。</p>'}
</section>

<section class="card">
  <h2>进程与端口清理</h2>
  <table>
    <tr><th>两挂载 lane</th><td><code>${esc(JSON.stringify(portProof.twoMount ?? {}))}</code></td></tr>
    <tr><th>本地 lane</th><td><code>${esc(JSON.stringify(portProof.local ?? {}))}</code></td></tr>
  </table>
  <p class="muted">run.sh 在报告生成后再做一次 lsof 端口检查；退出码非 0 即表示仍有监听。</p>
</section>

<section class="lane" id="lane-two-mount">
  <h2>一、两挂载真实部署（浏览器 + API + 重启 + 数据库）</h2>
  ${(main?.steps ?? []).map((step, index) => stepSection(step, index)).join('\n')}
</section>

<section class="lane" id="lane-local">
  <h2>二、macOS 本地路径（临时 KEEL_HOME + keel start）</h2>
  ${(local?.steps ?? []).map((step, index) => stepSection(step, index, DIR)).join('\n').replace(/id="step-/g, 'id="local-step-')}
</section>

<section class="lane" id="lane-states">
  <h2>三、五种状态面（harness transport，仅用于状态视觉）</h2>
  <p class="muted">这些截图由 <code>web/evidence/settings-storage-states.template.tsx</code> 在真实 <code>StorageSection</code>/<code>KeelHttp</code>/store 状态机上、
  以内存 transport 指定状态码渲染：对“加载/空/错/权限/未接线/探针失败”的状态视觉有效；成功面来自上面的真实部署流程，不由 fixture 代劳。</p>
  ${(statesMeta.states ?? [])
    .map((state) => {
      const file = `shots/states/${state.name}.png`;
      return `<figure><a href="${esc(file)}"><img src="${esc(file)}" loading="lazy" alt="${esc(state.name)}"></a><figcaption>${esc(state.face)} · ${esc(file)}${state.note ? ` · ${esc(state.note)}` : ''}</figcaption></figure>`;
    })
    .join('\n')}
  <h2>截图总览</h2>
  ${shotGrid(
    fs
      .readdirSync(path.join(DIR, 'shots'), { withFileTypes: true })
      .filter((entry) => entry.isDirectory())
      .flatMap((entry) => fs.readdirSync(path.join(DIR, 'shots', entry.name)).map((file) => `shots/${entry.name}/${file}`))
      .filter((file) => file.endsWith('.png'))
      .sort(),
  )}
</section>
</main>
</body>
</html>
`;

fs.writeFileSync(path.join(DIR, 'report.html'), html);
console.log(`report: ${path.join(DIR, 'report.html')}`);
console.log(`uncovered: ${uncovered.length}`);
if (uncovered.length > 0) {
  for (const entry of uncovered) {
    console.log(`  UNCOVERED ${entry.requirement.id}: ${JSON.stringify({
      steps: entry.missingSteps,
      files: entry.missingFiles,
      checks: entry.failedChecks.map((check) => check.label),
    })}`);
  }
  process.exitCode = 1;
}
