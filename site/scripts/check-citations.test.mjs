import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { tmpdir } from 'node:os'
import { buildLock, validateCitations, writeLock } from './check-citations.mjs'

function fixture({ docs = 'See `internal/x.go:1`.\n', source = 'package x\n\nvar Answer = 42\n' } = {}) {
  const root = mkdtempSync(join(tmpdir(), 'keel-citations-'))
  const siteRoot = join(root, 'site')
  mkdirSync(join(siteRoot, 'docs'), { recursive: true })
  mkdirSync(join(root, 'internal'), { recursive: true })
  writeFileSync(join(siteRoot, 'docs', 'page.md'), docs)
  writeFileSync(join(root, 'internal', 'x.go'), source)
  return { root, siteRoot, lockPath: join(siteRoot, 'citations.lock.json') }
}

function withFixture(fn, options) {
  const fx = fixture(options)
  try {
    return fn(fx)
  } finally {
    rmSync(fx.root, { recursive: true, force: true })
  }
}

test('a freshly built lock validates and is deterministic', () => {
  withFixture(({ siteRoot, lockPath }) => {
    const first = buildLock({ siteRoot })
    assert.deepEqual(first.problems, [])
    assert.equal(first.lock.documents['docs/page.md'][0], 'internal/x.go:1')
    assert.equal(first.lock.targets['internal/x.go']['1'].length, 64)
    writeLock(first.lock, lockPath)
    assert.equal(validateCitations({ siteRoot, lockPath }).ok, true)

    const second = buildLock({ siteRoot })
    assert.deepEqual(second.lock, first.lock)
  })
})

test('editing the cited source line fails the gate', () => {
  withFixture(({ root, siteRoot, lockPath }) => {
    writeLock(buildLock({ siteRoot }).lock, lockPath)
    writeFileSync(join(root, 'internal', 'x.go'), 'package x // changed\n\nvar Answer = 42\n')
    const result = validateCitations({ siteRoot, lockPath })
    assert.equal(result.ok, false)
    assert.match(result.problems.join('\n'), /target line changed since the lock/)
  })
})

test('moving a citation to another non-blank line fails the gate', () => {
  withFixture(({ siteRoot, lockPath }) => {
    writeLock(buildLock({ siteRoot }).lock, lockPath)
    writeFileSync(join(siteRoot, 'docs', 'page.md'), 'See `internal/x.go:2`.\n')
    const result = validateCitations({ siteRoot, lockPath })
    assert.equal(result.ok, false)
    assert.match(result.problems.join('\n'), /citation set differs from the lock/)
  })
})

test('--update refuses to lock a blank target line', () => {
  withFixture(({ siteRoot }) => {
    writeFileSync(join(siteRoot, 'docs', 'page.md'), 'See `internal/x.go:2`.\n')
    const result = buildLock({ siteRoot })
    assert.equal(result.problems.length, 1)
    assert.match(result.problems[0], /blank line/)
  })
})

test('a missing lock is a failure with the refresh command in the message', () => {
  withFixture(({ siteRoot, lockPath }) => {
    const result = validateCitations({ siteRoot, lockPath })
    assert.equal(result.ok, false)
    assert.match(result.problems[0], /--update/)
  })
})

test('swapping duplicate citations is rejected', () => {
  const docs = 'See `internal/x.go:2`, `internal/x.go:2`, and `internal/x.go:3`.\n'
  const source = 'package x\nvar A = 1\nvar B = 2\n'
  withFixture(({ siteRoot, lockPath }) => {
    writeLock(buildLock({ siteRoot }).lock, lockPath)
    writeFileSync(join(siteRoot, 'docs', 'page.md'), 'See `internal/x.go:2`, `internal/x.go:3`, and `internal/x.go:3`.\n')
    const result = validateCitations({ siteRoot, lockPath })
    assert.equal(result.ok, false)
    assert.match(result.problems.join('\n'), /citation set differs from the lock/)
  }, { docs, source })
})

test('a missing target entry is rejected', () => {
  withFixture(({ siteRoot, lockPath }) => {
    const lock = buildLock({ siteRoot }).lock
    delete lock.targets['internal/x.go']['1']
    writeLock(lock, lockPath)
    const result = validateCitations({ siteRoot, lockPath })
    assert.equal(result.ok, false)
    assert.match(result.problems.join('\n'), /targets has no such entry/)
  })
})

test('a missing targets map is rejected', () => {
  withFixture(({ siteRoot, lockPath }) => {
    const lock = buildLock({ siteRoot }).lock
    delete lock.targets
    writeLock(lock, lockPath)
    const result = validateCitations({ siteRoot, lockPath })
    assert.equal(result.ok, false)
    assert.match(result.problems.join('\n'), /targets/)
  })
})

test('a malformed target hash is rejected', () => {
  withFixture(({ siteRoot, lockPath }) => {
    const lock = buildLock({ siteRoot }).lock
    lock.targets['internal/x.go']['1'] = 'not-a-sha256'
    writeLock(lock, lockPath)
    const result = validateCitations({ siteRoot, lockPath })
    assert.equal(result.ok, false)
    assert.match(result.problems.join('\n'), /not 64 lowercase hex/)
  })
})

test('an orphan target not referenced by any document is rejected', () => {
  withFixture(({ siteRoot, lockPath }) => {
    const lock = buildLock({ siteRoot }).lock
    lock.targets['internal/x.go']['2'] = 'a'.repeat(64)
    writeLock(lock, lockPath)
    const result = validateCitations({ siteRoot, lockPath })
    assert.equal(result.ok, false)
    assert.match(result.problems.join('\n'), /not referenced by any document/)
  })
})
