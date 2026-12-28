#!/usr/bin/env node
// Build entry point for the site (`pnpm build`).
//
// Steps, in order:
//   1. English-source purity — a Chinese character in the English markdown tree
//                             fails with `docs/<page>.md:<line>`, before the
//                             (slower) vitepress build pays for a doomed run
//   2. vitepress build      — fails on dead links (verified: VitePress 1.6
//                             turns internal dead links into build errors)
//   3. bilingual parity     — EN and ZH page sets must be identical
//   4. link gate            — every internal link and fragment resolves
//   5. citation gate        — every `path:line` anchor must resolve
//   6. EN page purity       — the rendered English pages carry no CJK either
//                             (the authoritative form: it sees what readers see)
// An error in any step fails the build; GitHub Pages then keeps the previous
// revision (the deploy job never runs).
import { spawn } from 'node:child_process'
import { existsSync, statSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { join } from 'node:path'
import { checkParity } from './parity.mjs'
import { checkCitations } from './check-citations.mjs'
import { checkLinks } from './check-links.mjs'
import { checkEnglishPages, checkEnglishSources } from './check-en-cjk.mjs'

const siteRoot = fileURLToPath(new URL('..', import.meta.url))
const vitepressBin = join(siteRoot, 'node_modules', 'vitepress', 'bin', 'vitepress.js')

// The root-level one-line installers are public assets copied from docs/public.
// A missing or mis-copied script would leave the documented curl/irm URLs
// pointing at nothing, so the build fails instead of deploying.
const ROOT_INSTALL_SCRIPTS = ['install.sh', 'install.ps1']
function checkRootInstallScripts() {
  const distRoot = join(siteRoot, 'dist')
  const missing = ROOT_INSTALL_SCRIPTS.filter((name) => {
    const file = join(distRoot, name)
    return !existsSync(file) || !statSync(file).isFile()
  })
  if (missing.length) {
    console.error(`ROOT INSTALL SCRIPTS MISSING from dist/: ${missing.join(', ')}`)
    return false
  }
  return true
}

function runVitepress() {
  return new Promise((resolve) => {
    // No positional argument: `vitepress build <dir>` takes a ROOT, not an
    // output directory. The root is the site itself and the output directory
    // comes from `outDir` in .vitepress/config.mts (site/dist).
    const child = spawn(process.execPath, [vitepressBin, 'build'], {
      cwd: siteRoot,
      stdio: ['ignore', 'pipe', 'pipe']
    })
    const chunks = []
    const pipe = (stream, sink) => {
      stream.on('data', (buf) => {
        sink.write(buf)
        chunks.push(buf)
      })
    }
    pipe(child.stdout, process.stdout)
    pipe(child.stderr, process.stderr)
    child.on('close', (code) => {
      const output = Buffer.concat(chunks).toString('utf8')
      resolve({ code, output })
    })
  })
}

console.log('== EN source purity (no CJK in the English markdown tree) ==')
const enSources = checkEnglishSources({ log: (line) => console.log(line) })
if (!enSources.ok) {
  if (enSources.error) console.error(enSources.error)
  console.error('EN source purity failed: a Chinese character is in an English page source')
  process.exit(1)
}

console.log('\n== vitepress build ==')
const built = await runVitepress()
if (built.code !== 0) {
  console.error(`vitepress build failed with exit code ${built.code}`)
  if (/dead link/i.test(built.output)) {
    console.error('dead links are build failures: fix the link or the page')
  }
  process.exit(1)
}

console.log('\n== bilingual parity ==')
const parity = checkParity({ log: (line) => console.log(line) })
if (!parity.ok) {
  console.error('parity check failed: EN/ZH page sets must be identical')
  process.exit(1)
}

console.log('\n== link gate (pages + fragments) ==')
const links = checkLinks({ log: (line) => console.log(line) })
if (!links.ok) {
  console.error('link check failed: a link or fragment points at nothing')
  process.exit(1)
}

console.log('\n== citation gate ==')
const citations = checkCitations({ log: (line) => console.log(line) })
if (!citations.ok) {
  console.error('citation check failed: stale path:line anchors in site pages')
  process.exit(1)
}

console.log('\n== EN page purity (no CJK in the built English tree) ==')
const enPages = checkEnglishPages({ log: (line) => console.log(line) })
if (!enPages.ok) {
  if (enPages.error) console.error(enPages.error)
  console.error('EN page purity failed: a Chinese character leaked into an English page')
  process.exit(1)
}

console.log('\n== root install scripts (install.sh + install.ps1 at the output root) ==')
if (!checkRootInstallScripts()) {
  console.error('root install scripts failed: dist/install.sh and dist/install.ps1 must be published')
  process.exit(1)
}

console.log(
  `\nSITE BUILD OK — ${parity.en.length} page pairs, ${links.checked} links, ${citations.checked} citations verified`
)
console.log(`output: ${join(siteRoot, 'dist')}`)
