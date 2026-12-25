#!/usr/bin/env node
// Citation gate.
//
// Requirement: every technical claim that names a code location carries a
// `path:line` anchor that still points at the line the claim was written
// against. A file/line-range check is not enough: when a refactor moves or
// rewrites the cited line, the old number often lands on a different non-blank
// line and silently keeps passing. This gate therefore pins the normalized text
// of every target line in `site/citations.lock.json`:
//
//   - the multiset of citations in the pages must equal the lock's per-document
//     lists (adding, removing or repointing a citation fails);
//   - every target line must exist, be non-blank, and hash to the value in the
//     lock (moving or editing the source line fails).
//
// `node site/scripts/check-citations.mjs --update` rewrites the lock. Run it
// only after confirming each changed anchor supports its claim; it refuses to
// lock missing, out-of-range or blank lines. The lock is deterministic: no
// timestamps, no absolute paths, stable sorted order.
import { createHash } from 'node:crypto'
import { existsSync, readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs'
import { join, relative, sep } from 'node:path'
import { fileURLToPath } from 'node:url'

const defaultSiteRoot = fileURLToPath(new URL('..', import.meta.url))

const ROOTS = ['internal', 'cmd', 'docs', 'scripts', 'openspec', 'web', 'packages']
const EXT = ['go', 'sql', 'md', 'json', 'yml', 'yaml', 'ts', 'tsx', 'mjs']
const PATTERN = new RegExp(
  String.raw`\b((?:${ROOTS.join('|')})/[\w./-]+\.(?:${EXT.join('|')})):(\d+)\b`,
  'g'
)
const LOCK_VERSION = 1

/** The exact text a citation is pinned to: trimmed, but otherwise byte-exact. */
export function normalizeLine(line) {
  return line.trim()
}

export function lineHash(line) {
  return createHash('sha256').update(normalizeLine(line), 'utf8').digest('hex')
}

function walk(dir, out = []) {
  for (const entry of readdirSync(dir).sort()) {
    const full = join(dir, entry)
    const st = statSync(full)
    if (st.isDirectory()) walk(full, out)
    else out.push(full)
  }
  return out
}

/** All citations in the site pages, with page paths relative to the site root. */
export function extractCitations({ siteRoot = defaultSiteRoot } = {}) {
  const docsRoot = join(siteRoot, 'docs')
  const citations = []
  for (const file of walk(docsRoot)) {
    if (!file.endsWith('.md')) continue
    const text = readFileSync(file, 'utf8')
    const doc = relative(siteRoot, file).split(sep).join('/')
    for (const match of text.matchAll(PATTERN)) {
      citations.push({ doc, path: match[1], line: Number(match[2]) })
    }
  }
  return citations
}

function keyOf(citation) {
  return `${citation.path}:${citation.line}`
}

function compareCitations(a, b) {
  if (a.path !== b.path) return a.path < b.path ? -1 : 1
  return a.line - b.line
}

function compareCitationKeys(a, b) {
  const ai = a.lastIndexOf(':')
  const bi = b.lastIndexOf(':')
  const ap = a.slice(0, ai)
  const bp = b.slice(0, bi)
  if (ap !== bp) return ap < bp ? -1 : 1
  return Number(a.slice(ai + 1)) - Number(b.slice(bi + 1))
}

function groupByDoc(citations) {
  const grouped = new Map()
  for (const citation of citations) {
    if (!grouped.has(citation.doc)) grouped.set(citation.doc, [])
    grouped.get(citation.doc).push(citation)
  }
  for (const list of grouped.values()) list.sort(compareCitations)
  return grouped
}

function readTarget(repoRoot, citation) {
  const target = join(repoRoot, citation.path)
  if (!existsSync(target)) {
    return { problem: `file does not exist: ${citation.path}` }
  }
  const lines = readFileSync(target, 'utf8').split('\n')
  if (citation.line < 1 || citation.line > lines.length) {
    return { problem: `file has only ${lines.length} lines: ${keyOf(citation)}` }
  }
  const text = normalizeLine(lines[citation.line - 1])
  if (text === '') {
    return { problem: `cites a blank line (anchor drifted?): ${keyOf(citation)}` }
  }
  return { text, sha256: lineHash(text) }
}

/**
 * Build the deterministic lock document and report anchors that cannot be
 * pinned (missing file, line out of range, blank line).
 */
export function buildLock({ siteRoot = defaultSiteRoot, log = () => {} } = {}) {
  const repoRoot = join(siteRoot, '..')
  const citations = extractCitations({ siteRoot })
  const problems = []
  const targets = new Map()
  for (const citation of citations) {
    const key = keyOf(citation)
    if (targets.get(citation.path)?.has(citation.line)) continue
    const target = readTarget(repoRoot, citation)
    if (target.problem) {
      problems.push(target.problem)
      continue
    }
    if (!targets.has(citation.path)) targets.set(citation.path, new Map())
    targets.get(citation.path).set(citation.line, target.sha256)
  }

  const grouped = groupByDoc(citations)
  const lock = { version: LOCK_VERSION, targets: {}, documents: {} }
  for (const path of [...targets.keys()].sort()) {
    const lines = targets.get(path)
    const block = {}
    for (const line of [...lines.keys()].sort((a, b) => a - b)) block[String(line)] = lines.get(line)
    lock.targets[path] = block
  }
  for (const doc of [...grouped.keys()].sort()) {
    lock.documents[doc] = grouped.get(doc).map(keyOf)
  }
  log(`citation lock built: ${citations.length} citations, ${[...targets.values()].reduce((n, m) => n + m.size, 0)} targets, ${grouped.size} documents`)
  return { lock, problems, citations }
}

export function writeLock(lock, lockPath) {
  writeFileSync(lockPath, `${JSON.stringify(lock, null, 2)}\n`)
}

/**
 * Compare the pages against the lock and each locked line against the source.
 * Returns the same shape build.mjs consumes: { ok, checked, problems }.
 */
export function validateCitations({ siteRoot = defaultSiteRoot, lockPath = join(siteRoot, 'citations.lock.json'), log = console.log } = {}) {
  const repoRoot = join(siteRoot, '..')
  const problems = []
  const citations = extractCitations({ siteRoot })
  const checked = citations.length

  if (!existsSync(lockPath)) {
    problems.push(
      `citation lock is missing: ${relative(repoRoot, lockPath).split(sep).join('/')} ` +
        '(run `node site/scripts/check-citations.mjs --update` after verifying the anchors)'
    )
    log(`citations checked: ${checked}`)
    for (const problem of problems) log(`STALE ${problem}`)
    return { ok: false, checked, problems }
  }

  let lock
  try {
    lock = JSON.parse(readFileSync(lockPath, 'utf8'))
  } catch (error) {
    problems.push(`citation lock is not valid JSON: ${error.message}`)
    log(`citations checked: ${checked}`)
    for (const problem of problems) log(`STALE ${problem}`)
    return { ok: false, checked, problems }
  }
  if (lock.version !== LOCK_VERSION) {
    problems.push(`citation lock version ${JSON.stringify(lock.version)} is not ${LOCK_VERSION}`)
  }

  const isPlainObject = (value) => value !== null && typeof value === 'object' && !Array.isArray(value)
  const targets = isPlainObject(lock.targets) ? lock.targets : null
  const documents = isPlainObject(lock.documents) ? lock.documents : null
  if (!targets) problems.push('citation lock has no targets map')
  if (!documents) problems.push('citation lock has no documents map')

  // Integrity: every citation key in documents must resolve to a 64-hex target,
  // and every target must be referenced by at least one document. This catches
  // a lock that was hand-trimmed until the page comparison trivially passes.
  const SHA256 = /^[0-9a-f]{64}$/
  const referenced = new Set()
  if (documents) {
    for (const [doc, keys] of Object.entries(documents)) {
      if (!Array.isArray(keys)) {
        problems.push(`${doc}: lock document entry is not an array`)
        continue
      }
      for (const key of keys) {
        const match = typeof key === 'string' ? /^(.+):(\d+)$/.exec(key) : null
        const line = match ? String(Number(match[2])) : ''
        if (!match || match[2] !== line || Number(line) < 1) {
          problems.push(`citation lock documents entry ${JSON.stringify(key)} is not a path:line key`)
          continue
        }
        const path = match[1]
        referenced.add(`${path}:${line}`)
        if (targets && (typeof targets[path] !== 'object' || typeof targets[path]?.[line] !== 'string')) {
          problems.push(`${doc}: citation '${key}' has no target entry (targets has no such entry)`)
        }
      }
    }
  }
  if (targets) {
    for (const [path, lines] of Object.entries(targets)) {
      if (!isPlainObject(lines)) {
        problems.push(`lock target '${path}' is not a line map`)
        continue
      }
      for (const [lineRaw, hash] of Object.entries(lines)) {
        if (!/^\d+$/.test(lineRaw) || Number(lineRaw) < 1) {
          problems.push(`lock target '${path}:${lineRaw}' is not a positive line number`)
          continue
        }
        if (typeof hash !== 'string' || !SHA256.test(hash)) {
          problems.push(`lock target '${path}:${lineRaw}' hash is not 64 lowercase hex`)
        }
        if (documents && !referenced.has(`${path}:${lineRaw}`)) {
          problems.push(`lock target '${path}:${lineRaw}' is not referenced by any document`)
        }
      }
    }
  }

  const actualByDoc = groupByDoc(citations)
  const expectedDocs = new Set(Object.keys(documents ?? {}))
  const actualDocs = new Set(actualByDoc.keys())
  if (documents) {
    for (const doc of [...actualDocs].sort()) {
      const expected = documents[doc]
      if (!Array.isArray(expected)) {
        problems.push(`${doc}: ${actualByDoc.get(doc).length} citation(s) are not in the lock; run --update after verifying them`)
        continue
      }
      // A citation list is a multiset: sort both sides and compare element by
      // element. `includes` plus a length check would accept [A,A,B] vs [A,B,B].
      const actualKeys = actualByDoc.get(doc).map(keyOf).sort(compareCitationKeys)
      const expectedKeys = [...expected].sort(compareCitationKeys)
      const same =
        actualKeys.length === expectedKeys.length && actualKeys.every((key, index) => key === expectedKeys[index])
      if (!same) {
        const counts = new Map()
        for (const key of expectedKeys) counts.set(key, (counts.get(key) ?? 0) + 1)
        for (const key of actualKeys) counts.set(key, (counts.get(key) ?? 0) - 1)
        const added = [...counts].filter(([, n]) => n < 0).map(([key, n]) => `${key} x${-n}`)
        const removed = [...counts].filter(([, n]) => n > 0).map(([key, n]) => `${key} x${n}`)
        const detail = [
          added.length ? `added: ${added.join(', ')}` : '',
          removed.length ? `removed: ${removed.join(', ')}` : ''
        ].filter(Boolean).join('; ')
        problems.push(`${doc}: citation set differs from the lock (${detail}); run --update after verifying the anchors`)
      }
    }
    for (const doc of [...expectedDocs].sort()) {
      if (!actualDocs.has(doc)) {
        problems.push(`${doc}: locked citations no longer appear in the page (run --update after verifying the removal)`)
      }
    }
  }

  if (targets) {
    for (const [path, lines] of Object.entries(targets)) {
      for (const [lineRaw, expectedHash] of Object.entries(lines)) {
        const citation = { path, line: Number(lineRaw) }
        const target = readTarget(repoRoot, citation)
        if (target.problem) {
          problems.push(`${target.problem}`)
          continue
        }
        if (target.sha256 !== expectedHash) {
          const lineText = readFileSync(join(repoRoot, path), 'utf8').split('\n')[citation.line - 1].trim()
          problems.push(
            `${path}:${lineRaw} — target line changed since the lock ` +
              `(${JSON.stringify(lineText.slice(0, 100))}); move the source fact or refresh the citation`
          )
        }
      }
    }
  }

  log(`citations checked: ${checked}`)
  for (const problem of problems) log(`STALE ${problem}`)
  return { ok: problems.length === 0, checked, problems }
}

export function checkCitations(options = {}) {
  return validateCitations(options)
}

const isDirectRun = process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]
if (isDirectRun) {
  const siteRoot = defaultSiteRoot
  const lockPath = join(siteRoot, 'citations.lock.json')
  if (process.argv.includes('--update')) {
    const { lock, problems, citations } = buildLock({ siteRoot, log: console.log })
    if (problems.length) {
      for (const problem of problems) console.error(`REFUSED ${problem}`)
      console.error('citation lock not written: every anchor must resolve to a non-blank line')
      process.exit(1)
    }
    writeLock(lock, lockPath)
    console.log(`CITATION LOCK UPDATED (${citations.length})`)
    process.exit(0)
  }
  const { ok, checked } = checkCitations({ siteRoot, lockPath })
  console.log(ok ? `CITATIONS OK (${checked})` : 'CITATIONS FAILED')
  process.exit(ok ? 0 : 1)
}
