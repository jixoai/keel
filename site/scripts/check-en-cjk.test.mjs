import { test } from 'node:test'
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { tmpdir } from 'node:os'
import { fileURLToPath } from 'node:url'
import { checkEnglishPages, checkEnglishSources } from './check-en-cjk.mjs'

const script = fileURLToPath(new URL('./check-en-cjk.mjs', import.meta.url))

function fixture(fn) {
  const root = mkdtempSync(join(tmpdir(), 'keel-en-cjk-'))
  try {
    return fn(root)
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
}

function page(dir, path, html) {
  const full = join(dir, path)
  mkdirSync(join(full, '..'), { recursive: true })
  writeFileSync(full, html)
}

function doc(dir, path, text) {
  const full = join(dir, path)
  mkdirSync(join(full, '..'), { recursive: true })
  writeFileSync(full, text)
}

const EN_PAGE = '<html><body><header>导航</header><main><h1>Approvals</h1><p>Plain English.</p></main></body></html>'

test('rendered pages: a clean English tree passes and is counted', () => {
  fixture((root) => {
    const dist = join(root, 'dist')
    page(dist, 'index.html', EN_PAGE)
    page(dist, 'harness/page.html', EN_PAGE)
    const log = []
    const result = checkEnglishPages({ distRoot: dist, log: (line) => log.push(line) })
    assert.equal(result.ok, true)
    assert.equal(result.pages, 2)
    assert.equal(result.failures, 0)
    assert.deepEqual([...result.report].sort(), ['harness/page.html: prose=0 incl. code=0', 'index.html: prose=0 incl. code=0'])
  })
})

test('rendered pages: a Chinese character in the page body fails and is named', () => {
  fixture((root) => {
    const dist = join(root, 'dist')
    page(dist, 'harness/approvals.html', '<main><p>see the 决策面 section</p></main>')
    const log = []
    const result = checkEnglishPages({ distRoot: dist, log: (line) => log.push(line) })
    assert.equal(result.ok, false)
    assert.equal(result.failures, 1)
    assert.match(log.join('\n'), /harness\/approvals\.html: prose=3/)
    assert.match(log.join('\n'), /CJK characters in prose: 决 策 面/)
  })
})

test('rendered pages: Chinese only inside a code block still fails (code counts)', () => {
  fixture((root) => {
    const dist = join(root, 'dist')
    page(dist, 'page.html', '<main><pre>决策面</pre></main>')
    const result = checkEnglishPages({ distRoot: dist, log: () => {} })
    assert.equal(result.ok, false)
    assert.equal(result.failures, 1)
  })
})

test('rendered pages: the zh/ tree, reports/ bundles and 404 are not English pages', () => {
  fixture((root) => {
    const dist = join(root, 'dist')
    page(dist, 'index.html', EN_PAGE)
    page(dist, 'zh/index.html', '<main>决策面</main>')
    page(dist, 'reports/run/index.html', '<main>决策面</main>')
    page(dist, '404.html', '<main>决策面</main>')
    const result = checkEnglishPages({ distRoot: dist, log: () => {} })
    assert.equal(result.ok, true)
    assert.equal(result.pages, 1)
  })
})

test('rendered pages: a missing dist/ is a failure with the build command', () => {
  fixture((root) => {
    const result = checkEnglishPages({ distRoot: join(root, 'dist'), log: () => {} })
    assert.equal(result.ok, false)
    assert.match(result.error, /run `pnpm build` first/)
  })
})

test('sources: a clean English tree passes and skips zh/ and public/', () => {
  fixture((root) => {
    const docs = join(root, 'docs')
    doc(docs, 'index.md', '# Keel\n\nPlain English.\n')
    doc(docs, 'harness/page.md', '---\ntitle: Approvals\n---\n\nText.\n')
    doc(docs, 'zh/index.md', '# Keel\n\n决策面\n')
    doc(docs, 'public/reports/run/README.md', '决策面\n')
    const log = []
    const result = checkEnglishSources({ docsRoot: docs, log: (line) => log.push(line) })
    assert.equal(result.ok, true)
    assert.equal(result.pages, 2)
    assert.equal(result.failures, 0)
  })
})

test('sources: a Chinese citation fails with the page and source line', () => {
  fixture((root) => {
    const docs = join(root, 'docs')
    doc(docs, 'harness/approvals-and-questions.md', '# Approvals\n\nsee `docs/RUNBOOK.md` § 决策面 and `docs/MATURITY.md`\n')
    const log = []
    const result = checkEnglishSources({ docsRoot: docs, log: (line) => log.push(line) })
    assert.equal(result.ok, false)
    assert.equal(result.failures, 1)
    assert.equal(log[0], '  docs/harness/approvals-and-questions.md:3: CJK characters 决 策 面 — see `docs/RUNBOOK.md` § 决策面 and `docs/MATURITY.md`')
  })
})

test('sources: a Chinese page title in front matter fails (it reaches the browser tab)', () => {
  fixture((root) => {
    const docs = join(root, 'docs')
    doc(docs, 'page.md', '---\ntitle: 概览\n---\n\nEnglish body.\n')
    const result = checkEnglishSources({ docsRoot: docs, log: () => {} })
    assert.equal(result.ok, false)
  })
})

test('sources: Chinese inside an HTML comment passes (readers never see it)', () => {
  fixture((root) => {
    const docs = join(root, 'docs')
    doc(docs, 'page.md', '# Page\n\n<!-- 决策面 (approvals and questions) -->\n\nEnglish.\n')
    const result = checkEnglishSources({ docsRoot: docs, log: () => {} })
    assert.equal(result.ok, true)
  })
})

test('sources: YAML comments in front matter pass (readers never see them)', () => {
  fixture((root) => {
    const docs = join(root, 'docs')
    doc(
      docs,
      'page.md',
      '---\ntitle: Approvals\n# 决策面 (approvals and questions)\ndescription: English # 概览\n---\n\nEnglish.\n'
    )
    const result = checkEnglishSources({ docsRoot: docs, log: () => {} })
    assert.equal(result.ok, true)
  })
})

test('sources: an HTML comment inside a fenced code block is literal code and fails', () => {
  fixture((root) => {
    const docs = join(root, 'docs')
    doc(docs, 'page.md', '# Page\n\n```html\n<!-- 决策面 -->\n```\n')
    const log = []
    const result = checkEnglishSources({ docsRoot: docs, log: (line) => log.push(line) })
    assert.equal(result.ok, false)
    assert.equal(result.failures, 1)
    assert.match(log[0], /docs\/page\.md:4: CJK characters 决 策 面/)
  })
})

test('CLI: exit 1 on a planted line, exit 0 on the clean fixture', () => {
  fixture((root) => {
    const bad = join(root, 'bad')
    doc(bad, 'page.md', '# Page\n\nthe 决策面 section\n')
    const clean = join(root, 'clean')
    doc(clean, 'page.md', '# Page\n\nthe decisions (approvals and questions) section\n')

    const badRun = spawnSync(process.execPath, [script, '--source', bad], { encoding: 'utf8' })
    assert.equal(badRun.status, 1)
    assert.match(badRun.stdout, /docs\/page\.md:3: CJK characters 决 策 面/)

    const cleanRun = spawnSync(process.execPath, [script, '--source', clean], { encoding: 'utf8' })
    assert.equal(cleanRun.status, 0)
    assert.match(cleanRun.stdout, /pages with CJK text: 0/)
  })
})
