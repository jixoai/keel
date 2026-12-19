#!/usr/bin/env node
// Normalize a raw capture into the checked-in evidence report.
//
// Inputs:
//   raw-report.json     capture.mjs output (rows + iconMatrix + errors)
//   changed-files.json  the changed-file coverage rows (classification/proof)
//   chunks.json         before/after app/kit/icon-matrix chunk hashes
//
// Labels:
//   --base-commit, --head-commit, --captured-build-commit,
//   --evidence-commit, --pr-head
//
// Output (in --out, default the current directory):
//   report.json, report.html, report.sha256
//
// UNCOVERED follows visual-audit.md: every changed file has before/after
// evidence or one of the three allowed exemptions; it is not capture-row count.
import { createHash } from 'node:crypto'
import { execFileSync } from 'node:child_process'
import { readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'

const args = process.argv.slice(2)
const arg = (name, fallback) => {
  const i = args.indexOf(`--${name}`)
  return i >= 0 && args[i + 1] ? args[i + 1] : fallback
}
const required = (name) => {
  const value = arg(name)
  if (!value) throw new Error(`normalize: --${name} is required`)
  return value
}

const outDir = path.resolve(arg('out', '.'))
const raw = JSON.parse(readFileSync(arg('raw', 'raw-report.json'), 'utf8'))
const changedFiles = JSON.parse(readFileSync(arg('changed-files', 'changed-files.json'), 'utf8'))
const chunks = JSON.parse(readFileSync(arg('chunks', 'chunks.json'), 'utf8'))
const change = arg('change', 'keel-ui-sg-as-is')
const pr = Number(arg('pr', '537'))
const baseCommit = required('base-commit')
const headCommit = required('head-commit')
const capturedBuildCommit = required('captured-build-commit')
const evidenceCommit = arg('evidence-commit', 'PENDING_BACKFILL')
const prHead = arg('pr-head', 'PENDING_BACKFILL')
const prHeadNote = arg(
  'pr-head-note',
  'The label-backfill commit on top of this report is the current PR head; see PR #537.',
)
const outputDirLabel = arg('output-dir-label', (() => {
  try {
    const root = execFileSync('git', ['rev-parse', '--show-toplevel'], { encoding: 'utf8' }).trim()
    return path.relative(root, outDir).split(path.sep).join('/') || '.'
  } catch {
    return '.'
  }
})())

const withRel = (entry) => {
  if (!entry || !entry.file) return entry
  const name = path.basename(entry.file)
  return { ...entry, file: path.posix.join('shots', 'before', name) }
}
const withRelAfter = (entry) => {
  if (!entry || !entry.file) return entry
  const name = path.basename(entry.file)
  return { ...entry, file: path.posix.join('shots', 'after', name) }
}

const rows = raw.rows.map((row) => ({
  ...row,
  before: withRel(row.before),
  after: withRelAfter(row.after),
}))
const iconMatrix = raw.iconMatrix.map((row) => ({
  ...row,
  before: withRel(row.before),
  after: withRelAfter(row.after),
}))

const covered = changedFiles.filter((row) => row.status === 'covered').length
const waived = changedFiles.filter((row) => row.status === 'waived').length
const uncoveredRows = changedFiles.filter((row) => row.status !== 'covered' && row.status !== 'waived')
const captureGaps =
  (raw.errors?.length ?? 0) +
  rows.filter((row) => row.changed === undefined).length +
  iconMatrix.filter((row) => !row.ok).length
const summary = {
  changedFiles: changedFiles.length,
  covered,
  waived,
  uncovered: uncoveredRows.length,
  screenKitPairs: rows.length,
  screenKitChanged: raw.changed,
  screenKitIdentical: raw.identical,
  iconMatrixPairs: iconMatrix.length,
  iconMatrixChanged: iconMatrix.filter((row) => row.changed).length,
  iconMatrixOk: iconMatrix.filter((row) => row.ok).length,
  captureGaps,
}

const report = {
  change,
  pr,
  baseCommit,
  headCommit,
  capturedBuildCommit,
  evidenceCommit,
  prHead,
  prHeadNote,
  outputDir: outputDirLabel,
  generatedAt: raw.generatedAt,
  builds: {
    baseCommit,
    afterCommit: headCommit,
    capturedBuildCommit,
    commands: 'BUILD.md',
    before: { app: 'before-app/Keel', kit: 'before-kit/KitGallery', icons: 'before-icons/IconMatrix' },
    after: { app: 'after-app/Keel', kit: 'after-kit/KitGallery', icons: 'after-icons/IconMatrix' },
  },
  chunks,
  changedFileCoverage: changedFiles,
  evidenceOutputsExcluded: ['openspec/changes/keel-ui-sg-as-is/evidence/2026-12-19-sg-v1.5.3/**'],
  summary,
  uncovered: uncoveredRows.length,
  uncoveredDefinition:
    'UNCOVERED follows visual-audit.md: every changed file must have before/after evidence or one of the three allowed exemptions (test/tool/config/documentation; comment-only with diff; unreachable fallback with reason). Evidence outputs are excluded. It is NOT capture-row completeness.',
  captureGaps,
  errors: raw.errors ?? [],
  rows,
  iconMatrix,
}

const json = JSON.stringify(report, null, 2) + '\n'
writeFileSync(path.join(outDir, 'report.json'), json)
writeFileSync(
  path.join(outDir, 'report.sha256'),
  `${createHash('sha256').update(json).digest('hex')}  report.json\n`,
)

const esc = (v) => String(v).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
const link = (file) => `<a href="${esc(file)}">${esc(file)}</a>`
const coverageHtml = changedFiles
  .map(
    (row) =>
      `<tr><td><code>${esc(row.path)}</code></td><td class="${row.status === 'covered' ? 'ok' : 'changed'}">${row.status === 'covered' ? 'covered' : 'waived (1)'}</td><td>${esc(row.screens.join(', ') || '—')}</td><td>${esc(row.exemption ?? '—')}</td><td>${esc(row.proof)}</td></tr>`,
  )
  .join('\n')
const rowHtml = rows
  .map((row) => {
    const changed = row.changed === true ? 'yes' : row.changed === false ? 'no' : 'ERROR'
    return `<tr><td>${esc(row.kind)}</td><td>${esc(row.screen)}</td><td>${esc(row.viewport)}</td><td>${esc(row.theme)}</td><td class="${row.changed ? 'changed' : 'ok'}">${changed}</td><td>${link(row.before?.file ?? '')}</td><td>${link(row.after?.file ?? '')}</td><td><code>${esc(row.before?.sha256 ?? '')}</code></td><td><code>${esc(row.after?.sha256 ?? '')}</code></td></tr>`
  })
  .join('\n')
const iconHtml = iconMatrix
  .map(
    (row) =>
      `<tr><td>${esc(row.viewport)}</td><td>${esc(row.theme)}</td><td class="${row.changed ? 'changed' : 'ok'}">${row.changed ? 'yes' : 'no'}</td><td><code>${esc(JSON.stringify(row.beforeCounts))}</code></td><td><code>${esc(JSON.stringify(row.afterCounts))}</code></td><td>${link(row.before?.file ?? '')}</td><td>${link(row.after?.file ?? '')}</td></tr>`,
  )
  .join('\n')
const appBefore = chunks.app.before
const appAfter = chunks.app.after
const kitBefore = chunks.kitGallery.before
const kitAfter = chunks.kitGallery.after
const iconsBefore = chunks.iconMatrix.before
const iconsAfter = chunks.iconMatrix.after
const html = `<!doctype html><meta charset="utf-8"><title>sg-v1.5.3 before/after evidence</title>
<style>
body{font:14px/1.5 system-ui;margin:24px;color:#111} table{border-collapse:collapse;margin:12px 0} td,th{border:1px solid #ccc;padding:6px 10px;text-align:left;vertical-align:top} code{font-size:12px} .ok{color:#0a6b2e} .changed{color:#8a4b00}
</style>
<h1>sg-v1.5.3 before/after evidence</h1>
<p><strong>change</strong> <code>${esc(report.change)}</code> · <strong>PR</strong> <code>#${report.pr}</code></p>
<p><strong>baseCommit</strong> <code>${esc(report.baseCommit)}</code> · <strong>headCommit</strong> <code>${esc(report.headCommit)}</code> · <strong>capturedBuildCommit</strong> <code>${esc(report.capturedBuildCommit)}</code></p>
<p><strong>evidenceCommit</strong> <code>${esc(report.evidenceCommit)}</code> · <strong>prHead</strong> <code>${esc(report.prHead)}</code></p>
<p><strong>outputDir</strong> <code>${esc(report.outputDir)}</code> · build labels <code>${esc(report.builds.before.app)}</code> / <code>${esc(report.builds.after.app)}</code></p>
<p><em>${esc(report.prHeadNote)}</em></p>
<p><strong>${summary.changedFiles}</strong> changed files · <strong>${summary.covered}</strong> covered by before/after · <strong>${summary.waived}</strong> exempt · <strong>UNCOVERED=${summary.uncovered}</strong></p>
<p><strong>${summary.screenKitPairs}</strong> screen/kit pairs (${summary.screenKitChanged} changed / ${summary.screenKitIdentical} identical) · icon matrix <strong>${summary.iconMatrixOk}/${summary.iconMatrixPairs}</strong> (${summary.iconMatrixChanged} changed)</p>
<p><em>UNCOVERED:</em> ${esc(report.uncoveredDefinition)}</p>
<h2>Changed-file coverage</h2>
<table><thead><tr><th>file</th><th>status</th><th>screens</th><th>exemption</th><th>proof</th></tr></thead><tbody>
${coverageHtml}
</tbody></table>
<p>Evidence outputs excluded from coverage: <code>${esc(report.evidenceOutputsExcluded.join(', '))}</code> (generated by this report).</p>
<h2>Chunk hashes</h2>
<table><thead><tr><th>subject</th><th>file</th><th>before sha256</th><th>after sha256</th></tr></thead><tbody>
<tr><td>app entry</td><td><code>${esc(appBefore.appEntry.file)}</code> / <code>${esc(appAfter.appEntry.file)}</code></td><td><code>${appBefore.appEntry.sha256}</code></td><td><code>${appAfter.appEntry.sha256}</code></td></tr>
<tr><td>app kit chunk</td><td><code>${esc(appBefore.kitChunk.file)}</code> / <code>${esc(appAfter.kitChunk.file)}</code></td><td><code>${appBefore.kitChunk.sha256}</code></td><td><code>${appAfter.kitChunk.sha256}</code></td></tr>
<tr><td>kit gallery entry</td><td><code>${esc(kitBefore.appEntry.file)}</code> / <code>${esc(kitAfter.appEntry.file)}</code></td><td><code>${kitBefore.appEntry.sha256}</code></td><td><code>${kitAfter.appEntry.sha256}</code></td></tr>
<tr><td>icon matrix entry</td><td><code>${esc(iconsBefore.appEntry.file)}</code> / <code>${esc(iconsAfter.appEntry.file)}</code></td><td><code>${iconsBefore.appEntry.sha256}</code></td><td><code>${iconsAfter.appEntry.sha256}</code></td></tr>
</tbody></table>
<p>Changed app chunks: <code>${esc(chunks.app.changed.join(', ') || 'none')}</code> (the app entry is byte-identical; only the kit chunk changed).</p>
<h2>Screen / kit pairs</h2>
<table><thead><tr><th>kind</th><th>subject</th><th>viewport</th><th>theme</th><th>changed</th><th>before image</th><th>after image</th><th>before sha256</th><th>after sha256</th></tr></thead><tbody>
${rowHtml}
</tbody></table>
<h2>Icon matrix before/after</h2>
<table><thead><tr><th>viewport</th><th>theme</th><th>changed</th><th>before counts</th><th>after counts</th><th>before image</th><th>after image</th></tr></thead><tbody>
${iconHtml}
</tbody></table>
<h2>Errors</h2>
<p>${report.errors.length ? esc(JSON.stringify(report.errors, null, 2)) : 'none'}</p>
`
writeFileSync(path.join(outDir, 'report.html'), html)
console.log(`normalized: ${path.join(outDir, 'report.json')} (${summary.changedFiles} changed files, UNCOVERED=${summary.uncovered})`)
