#!/usr/bin/env node
// Language-purity check for the English page tree (one rule, two inputs).
//
// The site ships two parallel trees: English at the root, Chinese under /zh/.
// A Chinese citation that leaks into an English page is a defect, so this
// script counts CJK characters with one rule over two inputs:
//
//   · the built English pages (default): `scripts/build.mjs` runs it after
//     vitepress wrote dist/, so the deploy path and the pull-request CI job
//     share one rule (the job runs the source form below plus this form's unit
//     tests; it does not build the site). It extracts each page's rendered
//     text (and, separately, the text with <pre>/<code> removed so code
//     samples and inline identifiers can be attributed) and counts CJK
//     characters. Any hit is a failure; the output is the per-page count list.
//
//   · the English markdown sources (`--source`): a scan that needs no build
//     and names `docs/<page>.md:<line>` directly, so a pull request author
//     lands on the line instead of a generated page name. It reads front
//     matter too — a Chinese page title is a defect in the browser tab even
//     though the rendered <main> does not contain it — and blanks HTML
//     comments, which the rendered form never sees.
//
// The rendered form stays authoritative: it sees what readers see, including
// anything a theme injects. The source scan catches a leak in the page text
// itself before vitepress runs, and reports it with a source line.
//
// Usage:
//   node scripts/check-en-cjk.mjs                   (run `pnpm build` first)
//   node scripts/check-en-cjk.mjs /tmp/before-dist  (check another build)
//   node scripts/check-en-cjk.mjs --source          (scan site/docs markdown)
//   node scripts/check-en-cjk.mjs --source docs     (scan another docs root)
//
// The character classes are CJK ideographs plus CJK-only punctuation
// (U+3000–U+303F, U+3400–U+4DBF, U+4E00–U+9FFF, U+FF00–U+FFEF). Typographic
// characters that English prose also uses — em dash, ellipsis, guillemets — are
// deliberately not counted.
import { readFileSync, readdirSync, statSync, existsSync } from 'node:fs'
import { join, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'

const siteRoot = fileURLToPath(new URL('..', import.meta.url))
const CJK_SOURCE = String.raw`[\u3000-\u303f\u3400-\u4dbf\u4e00-\u9fff\uff00-\uffef]`
const CJK = new RegExp(CJK_SOURCE, 'g')

function walk(dir, out = []) {
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry)
    if (statSync(full).isDirectory()) walk(full, out)
    else out.push(full)
  }
  return out
}

function countCjk(text) {
  return (text.match(CJK) ?? []).length
}

const ENTITIES = {
  '&quot;': '"',
  '&#39;': "'",
  '&amp;': '&',
  '&lt;': '<',
  '&gt;': '>',
  '&nbsp;': ' '
}

// Text of the rendered document, optionally with code blocks and inline code
// removed. Only the page body counts: the chrome (nav, language switcher,
// sidebar, footer) and the embedded site data legitimately carry Chinese
// strings, and scripts/styles never count at all.
function pageText(html, { keepCode }) {
  const main = html.match(/<main[\s\S]*?<\/main>/)
  let text = main ? main[0] : html
  if (!main) {
    // The home layout has no <main>: drop the chrome by tag instead.
    text = text.replace(/<header[\s\S]*?<\/header>/gi, '')
    text = text.replace(/<aside[\s\S]*?<\/aside>/gi, '')
    text = text.replace(/<footer[\s\S]*?<\/footer>/gi, '')
  }
  text = text.replace(/<script[\s\S]*?<\/script>/gi, '')
    .replace(/<style[\s\S]*?<\/style>/gi, '')
  if (!keepCode) text = text.replace(/<pre[\s\S]*?<\/pre>/gi, '').replace(/<code[\s\S]*?<\/code>/gi, '')
  text = text.replace(/<[^>]+>/g, ' ')
  text = text.replace(/&[a-z#0-9]+;/gi, (m) => ENTITIES[m] ?? ' ')
  return text
}

/**
 * Check the built English pages. Returns `{ ok, pages, failures, report }` (or
 * `{ ok: false, error }` when dist/ is missing); `log` receives the report
 * lines, exactly as `pnpm build` has always printed them.
 */
export function checkEnglishPages({ distRoot = join(siteRoot, 'dist'), log = console.log } = {}) {
  if (!existsSync(distRoot)) {
    return { ok: false, pages: 0, failures: 0, report: [], error: 'dist/ is missing: run `pnpm build` first' }
  }

  let failures = 0
  let pages = 0
  const report = []
  for (const file of walk(distRoot).filter((f) => f.endsWith('.html'))) {
    const rel = relative(distRoot, file).split(sep).join('/')
    // Generated evidence bundles under /reports/ are bilingual artifacts copied
    // verbatim from the run (Chinese task labels included); they are not English
    // documentation pages and must not be rewritten for this gate.
    if (rel.startsWith('zh/') || rel.startsWith('reports/') || rel === '404.html') continue
    pages += 1
    const html = readFileSync(file, 'utf8')
    const prose = countCjk(pageText(html, { keepCode: false }))
    const withCode = countCjk(pageText(html, { keepCode: true }))
    report.push(`${rel}: prose=${prose} incl. code=${withCode}`)
    if (prose > 0 || withCode > 0) {
      failures += 1
      const hits = [...new Set(pageText(html, { keepCode: false }).match(CJK) ?? [])]
      if (hits.length) report.push(`  CJK characters in prose: ${hits.join(' ')}`)
    }
  }

  for (const line of report) log(`  ${line}`)
  log(`\nEN pages checked: ${pages}`)
  log(`pages with CJK text: ${failures}`)
  return { ok: failures === 0, pages, failures, report }
}

// Directories under docs/ that are not English documentation pages: the zh/
// tree is the Chinese counterpart (checked by its own parity requirement),
// and public/ holds copied assets (the bilingual /reports/ bundles).
const SOURCE_SKIP_PREFIXES = ['zh/', 'public/']

// Blank HTML comments but keep their newlines, so reported line numbers still
// address the source file. The rendered check never sees comment text.
function blankComments(text) {
  return text.replace(/<!--[\s\S]*?-->/g, (comment) => comment.replace(/[^\n]/g, ' '))
}

/**
 * Check the English markdown sources. Returns `{ ok, pages, failures, report }`
 * (or `{ ok: false, error }` when docs/ is missing). Every hit is reported as
 * `<page>:<line>` followed by the offending characters and the line text.
 */
export function checkEnglishSources({ docsRoot = join(siteRoot, 'docs'), log = console.log } = {}) {
  if (!existsSync(docsRoot)) {
    return { ok: false, pages: 0, failures: 0, report: [], error: 'docs/ is missing' }
  }

  const badPages = new Set()
  let pages = 0
  const report = []
  for (const file of walk(docsRoot)) {
    if (!file.endsWith('.md')) continue
    const rel = relative(docsRoot, file).split(sep).join('/')
    if (SOURCE_SKIP_PREFIXES.some((prefix) => rel.startsWith(prefix))) continue
    pages += 1
    const lines = blankComments(readFileSync(file, 'utf8')).split('\n')
    lines.forEach((line, index) => {
      const hits = line.match(CJK) ?? []
      if (!hits.length) return
      badPages.add(rel)
      const chars = [...new Set(hits)].join(' ')
      const text = line.trim().slice(0, 120)
      report.push(`${rel}:${index + 1}: CJK characters ${chars}${text ? ` — ${text}` : ''}`)
    })
  }

  for (const line of report) log(`  ${line}`)
  log(`\nEN source pages checked: ${pages}`)
  log(`pages with CJK text: ${badPages.size}`)
  return { ok: badPages.size === 0, pages, failures: badPages.size, report }
}

const isDirectRun = process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]
if (isDirectRun) {
  const args = process.argv.slice(2)
  const source = args.includes('--source')
  const positional = args.find((arg) => !arg.startsWith('--'))
  // Optional argument: check another root (used to compare against an older
  // artifact, e.g. `node scripts/check-en-cjk.mjs /tmp/before-dist`).
  const result = source
    ? checkEnglishSources(positional ? { docsRoot: resolve(process.cwd(), positional) } : {})
    : checkEnglishPages(positional ? { distRoot: resolve(process.cwd(), positional) } : {})
  if (result.error) console.error(result.error)
  process.exit(result.ok ? 0 : 1)
}
