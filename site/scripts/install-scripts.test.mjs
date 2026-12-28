import { test } from 'node:test'
import assert from 'node:assert/strict'
import { spawn, spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import {
  chmodSync,
  existsSync,
  lstatSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  readlinkSync,
  rmSync,
  statSync,
  symlinkSync,
  writeFileSync
} from 'node:fs'
import { createServer } from 'node:http'
import { dirname, join } from 'node:path'
import { tmpdir } from 'node:os'
import { fileURLToPath } from 'node:url'
import { checkRootInstallScripts } from './check-root-scripts.mjs'
import { gzipSync } from 'node:zlib'

const siteRoot = fileURLToPath(new URL('..', import.meta.url))
const installSh = join(siteRoot, 'docs', 'public', 'install.sh')
const installPs1 = join(siteRoot, 'docs', 'public', 'install.ps1')

// ---------------------------------------------------------------------------
// Fixtures: tiny fake keel binaries + real tar.gz / zip archives built by hand
// so no external archiver is required (tar, zip, unzip may be absent).
// ---------------------------------------------------------------------------

function sha256Hex(buffer) {
  return createHash('sha256').update(buffer).digest('hex')
}

function writeUInt16LE(buffer, value, offset) {
  buffer.writeUInt16LE(value, offset)
  return offset + 2
}

function writeUInt32LE(buffer, value, offset) {
  buffer.writeUInt32LE(value, offset)
  return offset + 4
}

function fakeKeel(version, os = 'linux', extra = '') {
  const script = `#!/bin/sh
# fake keel binary for the install script tests
if [ "$1" = "version" ]; then
  echo "keel ${version}"
  echo "  go: fake"
  exit 0
fi
if [ "$1" = "install" ]; then
  ${extra}
  echo "fake keel install $*"
  exit 0
fi
echo "fake keel: unsupported command $*" >&2
exit 2
`
  return Buffer.from(script, 'utf8')
}

function tarHeader(name, size, mode = 0o755, typeflag = '0', linkname = '') {
  const header = Buffer.alloc(512, 0)
  header.write(name, 0, 100, 'utf8')
  header.write(mode.toString(8).padStart(7, '0') + '\0', 100, 8, 'utf8')
  header.write('0000000\0', 108, 8, 'utf8')
  header.write('0000000\0', 116, 8, 'utf8')
  header.write(size.toString(8).padStart(11, '0') + '\0', 124, 12, 'utf8')
  header.write('00000000000\0', 136, 12, 'utf8')
  header.write('        ', 148, 8, 'utf8')
  header.write(typeflag, 156, 1, 'utf8')
  if (linkname) header.write(linkname, 157, 100, 'utf8')
  header.write('ustar\0', 257, 6, 'utf8')
  header.write('00', 263, 2, 'utf8')
  let sum = 0
  for (const byte of header) sum += byte
  header.write(sum.toString(8).padStart(6, '0') + '\0 ', 148, 8, 'utf8')
  return header
}

function makeTarGz(members) {
  const chunks = []
  for (const member of members) {
    const data = member.data
    chunks.push(tarHeader(member.name, member.typeflag === '2' ? 0 : data.length, member.mode ?? 0o755, member.typeflag ?? '0', member.linkname ?? ''))
    chunks.push(data)
    const pad = (512 - (data.length % 512)) % 512
    if (pad) chunks.push(Buffer.alloc(pad, 0))
  }
  chunks.push(Buffer.alloc(1024, 0))
  return gzipSync(Buffer.concat(chunks))
}

const CRC_TABLE = (() => {
  const table = new Int32Array(256)
  for (let n = 0; n < 256; n += 1) {
    let c = n
    for (let k = 0; k < 8; k += 1) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
    table[n] = c
  }
  return table
})()

function crc32(buffer) {
  let crc = 0xffffffff
  for (const byte of buffer) crc = CRC_TABLE[(crc ^ byte) & 0xff] ^ (crc >>> 8)
  return (crc ^ 0xffffffff) >>> 0
}

function makeZip(members) {
  const localParts = []
  const centralParts = []
  let offset = 0
  for (const member of members) {
    const name = Buffer.from(member.name, 'utf8')
    const data = member.data
    const crc = crc32(data)
    const local = Buffer.alloc(30 + name.length)
    let at = 0
    at = writeUInt32LE(local, 0x04034b50, at)
    at = writeUInt16LE(local, 20, at)
    at = writeUInt16LE(local, 0, at)
    at = writeUInt16LE(local, 0, at)
    at = writeUInt16LE(local, 0, at)
    at = writeUInt16LE(local, 0, at)
    at = writeUInt32LE(local, crc, at)
    at = writeUInt32LE(local, data.length, at)
    at = writeUInt32LE(local, data.length, at)
    at = writeUInt16LE(local, name.length, at)
    at = writeUInt16LE(local, 0, at)
    name.copy(local, at)
    localParts.push(local, data)

    const central = Buffer.alloc(46 + name.length)
    at = 0
    at = writeUInt32LE(central, 0x02014b50, at)
    at = writeUInt16LE(central, 20, at)
    at = writeUInt16LE(central, 20, at)
    at = writeUInt16LE(central, 0, at)
    at = writeUInt16LE(central, 0, at)
    at = writeUInt16LE(central, 0, at)
    at = writeUInt16LE(central, 0, at)
    at = writeUInt32LE(central, crc, at)
    at = writeUInt32LE(central, data.length, at)
    at = writeUInt32LE(central, data.length, at)
    at = writeUInt16LE(central, name.length, at)
    at = writeUInt16LE(central, 0, at)
    at = writeUInt16LE(central, 0, at)
    at = writeUInt16LE(central, 0, at)
    at = writeUInt16LE(central, 0, at)
    at = writeUInt32LE(central, 0, at)
    at = writeUInt32LE(central, offset, at)
    name.copy(central, at)
    centralParts.push(central)
    offset += local.length + data.length
  }
  const centralDir = Buffer.concat(centralParts)
  const end = Buffer.alloc(22)
  let at = 0
  at = writeUInt32LE(end, 0x06054b50, at)
  at = writeUInt16LE(end, 0, at)
  at = writeUInt16LE(end, 0, at)
  at = writeUInt16LE(end, members.length, at)
  at = writeUInt16LE(end, members.length, at)
  at = writeUInt32LE(end, centralDir.length, at)
  at = writeUInt32LE(end, offset, at)
  at = writeUInt16LE(end, 0, at)
  return Buffer.concat([...localParts, centralDir, end])
}

// ---------------------------------------------------------------------------
// Mock release server: serves /jixoai/keel/releases/... for one or more tags.
// ---------------------------------------------------------------------------

function startMockRelease({ tags = {}, latestMode = 'redirect', latestTag = null } = {}) {
  const requests = []
  const state = { tags, latestMode, latestTag, sumsOverride: null, archiveOverride: null, extraFiles: {} }
  const server = createServer((req, res) => {
    try {
      handleMockRequest(req, res, state, requests)
    } catch (error) {
      if (!res.headersSent) res.writeHead(500, { 'Content-Type': 'text/plain' })
      if (!res.writableEnded) res.end('mock server error: ' + error.message)
    }
  })
  return new Promise((resolve) => {
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address()
      resolve({
        url: `http://127.0.0.1:${port}`,
        requests,
        state,
        close: () => new Promise((done) => server.close(() => done()))
      })
    })
  })
}

function releaseForTag(state, tag) {
  // A release manifest may use a v-less tag ("1.2.3") while the GitHub
  // download path is v-prefixed (/releases/download/v1.2.3/). Resolve either.
  const candidates = [tag, 'v' + tag, String(tag).replace(/^v/, '')]
  for (const candidate of candidates) {
    if (state.tags[candidate]) return state.tags[candidate]
  }
  return null
}

function handleMockRequest(req, res, state, requests) {
    const path = decodeURIComponent(new URL(req.url, 'http://127.0.0.1').pathname)
    requests.push(path)
    const notFound = () => {
      res.writeHead(404, { 'Content-Type': 'text/plain' })
      res.end('not found')
    }
    const extra = (state.extraFiles ?? {})[path]
    if (extra) {
      res.writeHead(200, { 'Content-Type': extra.contentType ?? 'text/plain; charset=utf-8' })
      res.end(extra.body)
      return
    }
    const repo = '/jixoai/keel/releases/'
    if (state.latestMode === 'manifest' && path === repo + 'latest.json') {
      const tag = state.latestTag
      const release = releaseForTag(state, tag)
      const assets = Object.entries(release?.assets ?? {}).map(([name]) => ({ name }))
      res.writeHead(200, { 'Content-Type': 'application/json' })
      res.end(JSON.stringify({ tag, assets }))
      return
    }
    if (path === repo + 'latest' || path === repo + 'latest.json' || path === '/releases/latest') {
      if (state.latestTag === null) return notFound()
      if (state.latestMode === 'redirect' || state.latestMode === 'manifest') {
        if (state.latestMode === 'manifest') return notFound()
        res.writeHead(302, { Location: '/jixoai/keel/releases/tag/' + state.latestTag })
        res.end()
        return
      }
      if (state.latestMode === 'inline') {
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
        res.end(
          `<html><head><link rel="canonical" href="/jixoai/keel/releases/tag/${state.latestTag}"></head><body>release</body></html>`
        )
        return
      }
      if (state.latestMode === 'inline-og') {
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
        res.end(
          `<html><head><meta property="og:url" content="https://github.com/jixoai/keel/releases/tag/${state.latestTag}"></head><body>release</body></html>`
        )
        return
      }
      if (state.latestMode === 'bad-inline') {
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
        res.end(
          `<html><head><link rel="canonical" href="https://github.com/other/repo/releases/tag/v1.2.3"></head><body>release</body></html>`
        )
        return
      }
      if (state.latestMode === 'redirect-bad-host') {
        res.writeHead(302, { Location: 'http://example.com/jixoai/keel/releases/tag/v1.2.3' })
        res.end()
        return
      }
      if (state.latestMode === 'timeout') {
        // Never answer; the client timeout path is not exercised here.
        return
      }
    }
    const tagMatch = path.match(/^\/jixoai\/keel\/releases\/tag\/([^/]+)(?:\/)?$/)
    if (tagMatch) {
      const tag = tagMatch[1]
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
      res.end(
        `<html><head><title>${tag}</title><link rel="canonical" href="https://github.com/jixoai/keel/releases/tag/${tag}"></head><body>release ${tag}</body></html>`
      )
      return
    }
    const assetMatch = path.match(/^\/jixoai\/keel\/releases\/download\/([^/]+)\/(.+)$/)
    if (assetMatch) {
      const [, tag, name] = assetMatch
      const release = releaseForTag(state, tag)
      if (!release) return notFound()
      if (name === 'SHA256SUMS.txt') {
        const sums = state.sumsOverride ?? release.sums
        if (sums === null) return notFound()
        res.writeHead(200, { 'Content-Type': 'text/plain' })
        res.end(sums)
        return
      }
      const archive = state.archiveOverride?.[name] ?? release.assets[name]
      if (!archive) return notFound()
      res.writeHead(200, { 'Content-Type': 'application/octet-stream' })
      res.end(archive)
      return
    }
    notFound()
}

function makeRelease(version, { os = 'linux', arch = 'amd64', extraMembers = [], corruptSums = false, omitSum = false, overrideVersion = null } = {}) {
  const tag = `v${version}`
  const binary = fakeKeel(overrideVersion ?? version)
  const members = [
    { name: 'keel', data: binary },
    { name: 'README.md', data: Buffer.from('keel readme\n') },
    ...extraMembers
  ]
  const assetName = `keel-${version}-${os}-${arch}.tar.gz`
  const archive = makeTarGz(members)
  const digest = sha256Hex(archive)
  const sums = omitSum
    ? `0000000000000000000000000000000000000000000000000000000000000000  keel-${version}-other-other.tar.gz\n`
    : `${corruptSums ? '0'.repeat(64) : digest}  ${assetName}\n`
  return { tag, assetName, archive, digest, sums, binary, assets: { [assetName]: archive } }
}

function runProcess(command, args, options) {
  return new Promise((resolve) => {
    const child = spawn(command, args, {
      cwd: options.cwd,
      env: options.env,
      stdio: [options.input === undefined ? 'ignore' : 'pipe', 'pipe', 'pipe']
    })
    if (options.input !== undefined) {
      child.stdin.on('error', () => {})
      child.stdin.end(options.input)
    }
    let stdout = ''
    let stderr = ''
    child.stdout.on('data', (chunk) => {
      stdout += chunk.toString('utf8')
    })
    child.stderr.on('data', (chunk) => {
      stderr += chunk.toString('utf8')
    })
    const timer = setTimeout(() => {
      child.kill('SIGKILL')
    }, options.timeout ?? 60000)
    child.on('close', (status, signal) => {
      clearTimeout(timer)
      resolve({ status: status ?? (signal ? 128 : 1), stdout, stderr })
    })
    child.on('error', (error) => {
      clearTimeout(timer)
      resolve({ status: 1, stdout, stderr: `${stderr}${error.message}` })
    })
  })
}

function runSh(script, env, args = []) {
  return runProcess('/bin/sh', [script, ...args], {
    // cwd is the script directory, never the extracted tree.
    cwd: dirname(script),
    env: {
      PATH: process.env.PATH ?? '/usr/bin:/bin',
      ...env
    },
    timeout: 60000
  })
}

async function withTempHome(fn) {
  const root = mkdtempSync(join(tmpdir(), 'keel-install-test-'))
  const home = join(root, 'home')
  const tmp = join(root, 'tmp')
  mkdirSync(home, { recursive: true })
  mkdirSync(tmp, { recursive: true })
  try {
    return await fn({ root, home, tmp })
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
}

function baseEnv({ home, tmp, mock, extra = {} }) {
  return {
    HOME: home,
    TMPDIR: tmp,
    KEEL_INSTALL_OS: 'linux',
    KEEL_INSTALL_ARCH: 'amd64',
    KEEL_INSTALL_BASE: mock.url + '/jixoai/keel',
    KEEL_INSTALL_MANIFEST: '',
    KEEL_UPDATE_MANIFEST: '',
    KEEL_DOWNLOAD_MIRROR: '',
    KEEL_GH_PROXY: '',
    KEEL_UPDATE_MIRROR: '',
    KEEL_INSTALL_MIRROR: '',
    KEEL_INSTALL_DRY_RUN: '',
    ...extra
  }
}

// ---------------------------------------------------------------------------
// Static checks
// ---------------------------------------------------------------------------

test('root install script gate requires both files and an executable install.sh', () => {
  const root = mkdtempSync(join(tmpdir(), 'keel-root-scripts-'))
  try {
    const dist = join(root, 'dist')
    mkdirSync(dist, { recursive: true })
    writeFileSync(join(dist, 'install.sh'), '#!/bin/sh\n')
    writeFileSync(join(dist, 'install.ps1'), 'Write-Output hi\n')
    chmodSync(join(dist, 'install.sh'), 0o755)
    chmodSync(join(dist, 'install.ps1'), 0o644)
    let result = checkRootInstallScripts({ distRoot: dist, log: () => {} })
    assert.equal(result.ok, true, JSON.stringify(result.problems))

    // Missing script fails with a named problem.
    rmSync(join(dist, 'install.ps1'))
    result = checkRootInstallScripts({ distRoot: dist, log: () => {} })
    assert.equal(result.ok, false)
    assert.match(result.problems.join('\n'), /install\.ps1: missing from dist\//)

    if (process.platform !== 'win32') {
      // A non-executable install.sh fails the gate (POSIX mode bits).
      writeFileSync(join(dist, 'install.ps1'), 'Write-Output hi\n')
      chmodSync(join(dist, 'install.sh'), 0o644)
      result = checkRootInstallScripts({ distRoot: dist, log: () => {} })
      assert.equal(result.ok, false)
      assert.match(result.problems.join('\n'), /install\.sh: not executable/)
    }
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test('install.sh parses under sh and dash without bash-isms', () => {
  for (const shell of ['/bin/sh', '/bin/dash']) {
    if (!existsSync(shell)) continue
    const parsed = spawnSync(shell, ['-n', installSh], { encoding: 'utf8' })
    assert.equal(parsed.status, 0, `${shell} -n failed: ${parsed.stderr}`)
  }
  const source = readFileSync(installSh, 'utf8')
  assert.match(source, /^#!\/bin\/sh\n/)
  assert.match(source, /\nset -eu\n/)
  assert.doesNotMatch(source, /\bpipefail\b/)
  assert.doesNotMatch(source, /\blocal\s/)
  assert.doesNotMatch(source, /\[\[\s/)
  assert.doesNotMatch(source, /<<</)
  assert.match(source, /trap cleanup EXIT/)
})

test('install.ps1 is ASCII-only and parses under PowerShell when available', () => {
  const raw = readFileSync(installPs1)
  const nonAscii = []
  for (let i = 0; i < raw.length; i += 1) if (raw[i] > 127) nonAscii.push(i)
  assert.deepEqual(nonAscii, [], 'install.ps1 must be ASCII so Windows PowerShell 5.1 reads it identically')
  const source = raw.toString('utf8')
  assert.match(source, /KEEL_DOWNLOAD_MIRROR/)
  assert.match(source, /KEEL_INSTALL_BASE/)
  assert.match(source, /SHA256SUMS\.txt/)
  assert.match(source, /install --no-open --force/)
  assert.doesNotMatch(source, /\bexit\b\s+\$?[0-9]/i, 'the script must throw rather than exit so irm | iex keeps the session')
  assert.match(source, /^& \{$/m, 'install.ps1 must scope its executable body in & { ... } so iex leaks nothing')
  assert.doesNotMatch(source, /\$script:/, 'install.ps1 must not create session-scoped $script: globals')

  const probe = spawnSync('pwsh', ['-NoLogo', '-NoProfile', '-NonInteractive', '-Command', '$PSVersionTable.PSVersion.ToString()'], {
    encoding: 'utf8'
  })
  if (probe.status !== 0 || !probe.stdout.trim()) {
    // Local machines without pwsh skip the parse check; CI runs it (pwsh is
    // preinstalled on GitHub ubuntu runners and the test gate requires it).
    return
  }
  const parse = spawnSync(
    'pwsh',
    [
      '-NoLogo',
      '-NoProfile',
      '-NonInteractive',
      '-Command',
      `$tokens = $null; $errors = $null; [void][System.Management.Automation.Language.Parser]::ParseFile('${installPs1.replace(/'/g, "''")}', [ref]$tokens, [ref]$errors); if ($errors.Count -gt 0) { $errors | ForEach-Object { Write-Error $_.Message }; exit 1 }`
    ],
    { encoding: 'utf8' }
  )
  assert.equal(parse.status, 0, `install.ps1 failed to parse: ${parse.stdout}\n${parse.stderr}`)
})

// ---------------------------------------------------------------------------
// Linux happy path, idempotency, hints
// ---------------------------------------------------------------------------

test('install.sh linux happy path installs a verified binary, is idempotent, and prints hints', async () => {
  const release = makeRelease('1.2.3')
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const env = baseEnv({ home, tmp, mock })
      const first = await runSh(installSh, env)
      assert.equal(first.status, 0, `first run failed:\n${first.stdout}\n${first.stderr}`)
      const target = join(home, '.local', 'bin', 'keel')
      assert.ok(existsSync(target), 'install target missing')
      assert.equal(readFileSync(target).toString('utf8'), release.binary.toString('utf8'))
      assert.equal(statSync(target).mode & 0o777, 0o755)
      assert.match(first.stdout, /installed: .*\.local\/bin\/keel \(keel 1\.2\.3\)/)
      assert.match(first.stdout, /next steps:/)
      assert.match(first.stdout, /keel start/)
      assert.match(first.stdout, /uninstall/)
      assert.match(first.stderr, /resolved latest release: v1\.2\.3/)

      // Second run (idempotent; replaces the regular file) with a newer release.
      const release2 = makeRelease('1.2.4')
      mock.state.tags[release2.tag] = release2
      mock.state.latestTag = release2.tag
      const second = await runSh(installSh, env)
      assert.equal(second.status, 0, `second run failed:\n${second.stdout}\n${second.stderr}`)
      assert.equal(readFileSync(target).toString('utf8'), release2.binary.toString('utf8'))
      assert.equal(statSync(target).mode & 0o777, 0o755)

      // PATH hint appears only when ~/.local/bin is not on PATH.
      const withPath = await runSh(installSh, {
        ...env,
        PATH: `${home}/.local/bin:${process.env.PATH ?? '/usr/bin:/bin'}`,
        KEEL_INSTALL_MANIFEST: '',
      })
      assert.equal(withPath.status, 0, withPath.stderr)
      assert.doesNotMatch(withPath.stdout, /is not on PATH/)
    })
  } finally {
    await mock.close()
  }
})

test('install.sh refuses to replace a symlink or non-regular file at ~/.local/bin/keel', async () => {
  const release = makeRelease('1.2.3')
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const binDir = join(home, '.local', 'bin')
      mkdirSync(binDir, { recursive: true })
      const target = join(binDir, 'keel')
      symlinkSync('/bin/sh', target)
      const env = baseEnv({ home, tmp, mock })
      const before = readlinkSync(target)

      const symlinkRun = await runSh(installSh, env)
      assert.notEqual(symlinkRun.status, 0)
      assert.match(symlinkRun.stderr, /refusing to replace symlink/)
      assert.equal(lstatSync(target).isSymbolicLink(), true)
      assert.equal(readlinkSync(target), before)

      rmSync(target)
      mkdirSync(target)
      const dirRun = await runSh(installSh, env)
      assert.notEqual(dirRun.status, 0)
      assert.match(dirRun.stderr, /refusing to replace non-regular file/)
      assert.equal(lstatSync(target).isDirectory(), true)
    })
  } finally {
    await mock.close()
  }
})

// ---------------------------------------------------------------------------
// Checksum / failure atomicity
// ---------------------------------------------------------------------------

test('install.sh checksum mismatch fails without touching an existing binary', async () => {
  const release = makeRelease('1.2.3', { corruptSums: true })
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const binDir = join(home, '.local', 'bin')
      mkdirSync(binDir, { recursive: true })
      const target = join(binDir, 'keel')
      writeFileSync(target, 'PREVIOUS-INSTALL\n')
      const before = statSync(target).mtimeMs

      const result = await runSh(installSh, baseEnv({ home, tmp, mock }))
      assert.notEqual(result.status, 0)
      assert.match(result.stderr, /SHA-256 mismatch/)
      assert.equal(readFileSync(target, 'utf8'), 'PREVIOUS-INSTALL\n')
      assert.equal(statSync(target).mtimeMs, before)
    })
  } finally {
    await mock.close()
  }
})

test('install.sh fails closed when SHA256SUMS.txt is missing or lacks the asset entry', async () => {
  const missingSums = makeRelease('1.2.3')
  const omitEntry = makeRelease('1.2.3', { omitSum: true })
  const mock = await startMockRelease({ tags: { [missingSums.tag]: missingSums }, latestMode: 'redirect', latestTag: missingSums.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const binDir = join(home, '.local', 'bin')
      mkdirSync(binDir, { recursive: true })
      const target = join(binDir, 'keel')
      writeFileSync(target, 'PREVIOUS-INSTALL\n')

      mock.state.sumsOverride = null
      mock.state.tags[missingSums.tag].sums = null
      const noSums = await runSh(installSh, baseEnv({ home, tmp, mock }))
      assert.notEqual(noSums.status, 0)
      assert.match(noSums.stderr, /HTTP 404/)
      assert.equal(readFileSync(target, 'utf8'), 'PREVIOUS-INSTALL\n')

      mock.state.tags[missingSums.tag] = omitEntry
      const noEntry = await runSh(installSh, baseEnv({ home, tmp, mock }))
      assert.notEqual(noEntry.status, 0)
      assert.match(noEntry.stderr, /no valid SHA-256 entry/)
      assert.equal(readFileSync(target, 'utf8'), 'PREVIOUS-INSTALL\n')
    })
  } finally {
    await mock.close()
  }
})

test('install.sh fails when the release or asset is missing', async () => {
  const missingRelease = await startMockRelease({ tags: {}, latestMode: 'redirect', latestTag: null })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const result = await runSh(installSh, baseEnv({ home, tmp, mock: missingRelease }))
      assert.notEqual(result.status, 0)
      assert.match(result.stderr, /HTTP 404/)
      assert.equal(existsSync(join(home, '.local', 'bin', 'keel')), false)
    })
  } finally {
    await missingRelease.close()
  }

  const release = makeRelease('1.2.3')
  const missingAsset = await startMockRelease({ tags: { [release.tag]: { ...release, archive: null, assets: {} } }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const result = await runSh(installSh, baseEnv({ home, tmp, mock: missingAsset }))
      assert.notEqual(result.status, 0)
      assert.match(result.stderr, /HTTP 404/)
      assert.equal(existsSync(join(home, '.local', 'bin', 'keel')), false)
    })
  } finally {
    await missingAsset.close()
  }
})

test('install.sh rejects an archive with unexpected members before extraction', async () => {
  const release = makeRelease('1.2.3', { extraMembers: [{ name: '../evil', data: Buffer.from('x') }] })
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const binDir = join(home, '.local', 'bin')
      mkdirSync(binDir, { recursive: true })
      writeFileSync(join(binDir, 'keel'), 'PREVIOUS-INSTALL\n')
      const result = await runSh(installSh, baseEnv({ home, tmp, mock }))
      assert.notEqual(result.status, 0)
      assert.match(result.stderr, /unexpected archive member/)
      assert.equal(readFileSync(join(binDir, 'keel'), 'utf8'), 'PREVIOUS-INSTALL\n')
    })
  } finally {
    await mock.close()
  }
})

test('install.sh refuses a binary whose version does not match the release tag', async () => {
  const release = makeRelease('1.2.3', { overrideVersion: '9.9.9' })
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const result = await runSh(installSh, baseEnv({ home, tmp, mock }))
      assert.notEqual(result.status, 0)
      assert.match(result.stderr, /reports 9\.9\.9, release is 1\.2\.3/)
      assert.equal(existsSync(join(home, '.local', 'bin', 'keel')), false)
    })
  } finally {
    await mock.close()
  }
})

test('install.sh refuses unsupported OS and architectures before any request', async () => {
  await withTempHome(async ({ home, tmp }) => {
    const env = baseEnv({ home, tmp, mock: { url: 'http://127.0.0.1:1' } })
    const badOs = await runSh(installSh, { ...env, KEEL_INSTALL_OS: 'freebsd' })
    assert.notEqual(badOs.status, 0)
    assert.match(badOs.stderr, /unsupported operating system: freebsd/)

    const windows = await runSh(installSh, { ...env, KEEL_INSTALL_OS: 'MINGW64_NT-10.0' })
    assert.notEqual(windows.status, 0)
    assert.match(windows.stderr, /use PowerShell instead/)

    const badArch = await runSh(installSh, { ...env, KEEL_INSTALL_ARCH: 'riscv64' })
    assert.notEqual(badArch.status, 0)
    assert.match(badArch.stderr, /unsupported CPU architecture: riscv64/)

    const archMap = ['x86_64:amd64', 'amd64:amd64', 'arm64:arm64', 'aarch64:arm64']
    for (const pair of archMap) {
      const [raw, want] = pair.split(':')
      const dry = await runSh(installSh, {
        ...env,
        KEEL_INSTALL_OS: 'Linux',
        KEEL_INSTALL_ARCH: raw,
        KEEL_INSTALL_MANIFEST: 'http://127.0.0.1:1/releases/latest',
        KEEL_INSTALL_DRY_RUN: '1'
      })
      assert.notEqual(dry.status, 0)
      assert.match(dry.stdout, new RegExp(`keel-install: detected linux/${want}`))
    }
  })
})

// ---------------------------------------------------------------------------
// Discovery modes and mirrors
// ---------------------------------------------------------------------------

test('install.sh discovers the latest tag from a redirect, manifest, and inline canonical/og:url', async () => {
  const modes = [
    ['redirect', 'redirect'],
    ['manifest', 'manifest'],
    ['inline', 'inline'],
    ['inline-og', 'inline-og']
  ]
  for (const [mode, latestMode] of modes) {
    const release = makeRelease('2.0.1')
    const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode, latestTag: release.tag })
    try {
      await withTempHome(async ({ home, tmp }) => {
        const result = await runSh(installSh, baseEnv({ home, tmp, mock }))
        assert.equal(result.status, 0, `${mode} discovery failed:\n${result.stdout}\n${result.stderr}`)
        assert.match(result.stderr, /resolved latest release: v2\.0\.1/)
        assert.ok(existsSync(join(home, '.local', 'bin', 'keel')))
      })
    } finally {
      await mock.close()
    }
  }
})

test('install.sh rejects an inline page that advertises another repository tag', async () => {
  const release = makeRelease('2.0.1')
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'bad-inline', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const result = await runSh(installSh, baseEnv({ home, tmp, mock }))
      assert.notEqual(result.status, 0)
      assert.match(result.stderr, /cannot read a release tag/)
    })
  } finally {
    await mock.close()
  }
})

test('install.sh applies prefix and {url} template mirrors to GitHub URLs only', async () => {
  // The manifest is the real GitHub URL; the mirror is the local mock server.
  // Prefix form: /prefix/<full github url>; template form: /tpl/<encoded url>.
  const release = makeRelease('3.1.0')
  const seen = []
  const serveTarget = (req, res, target) => {
    const targetUrl = new URL(target)
    const targetPath = targetUrl.pathname
    seen.push({ target, reqUrl: req.url })
    if (targetPath.endsWith('/releases/latest.json')) {
      res.writeHead(404, { 'Content-Type': 'text/plain' })
      res.end('not found')
      return
    }
    if (targetPath.endsWith('/releases/latest')) {
      res.writeHead(302, { Location: '/tag/' + release.tag })
      res.end()
      return
    }
    if (targetPath.endsWith('/releases/tag/' + release.tag)) {
      res.writeHead(200, { 'Content-Type': 'text/html' })
      res.end('<html><head></head><body>release</body></html>')
      return
    }
    if (targetPath.endsWith('/SHA256SUMS.txt')) {
      res.writeHead(200, { 'Content-Type': 'text/plain' })
      res.end(release.sums)
      return
    }
    if (targetPath.endsWith('/' + release.assetName)) {
      res.writeHead(200, { 'Content-Type': 'application/octet-stream' })
      res.end(release.archive)
      return
    }
    res.writeHead(404)
    res.end('not found')
  }
  const server = createServer((req, res) => {
    const path = new URL(req.url, 'http://127.0.0.1').pathname
    if (path.startsWith('/prefix/')) {
      const target = path.slice('/prefix/'.length)
      if (target.startsWith('https://')) {
        const r = new URL(target)
        if (r.pathname.endsWith('/releases/latest')) {
          // A real gh-proxy follows the redirect itself; emulate it by
          // redirecting to the mirrored tag URL under the same prefix.
          seen.push({ target, reqUrl: req.url })
          res.writeHead(302, { Location: '/prefix/https://github.com/jixoai/keel/releases/tag/' + release.tag })
          res.end()
          return
        }
        if (r.pathname.endsWith('/releases/tag/' + release.tag)) {
          seen.push({ target, reqUrl: req.url })
          res.writeHead(200, { 'Content-Type': 'text/html' })
          res.end(`<html><head><link rel="canonical" href="https://github.com/jixoai/keel/releases/tag/${release.tag}"></head><body>release</body></html>`)
          return
        }
        serveTarget(req, res, target)
        return
      }
      if (target.includes('/releases/latest') || target.includes('/releases/tag/')) {
        serveTarget(req, res, target.startsWith('http') ? target : 'https://github.com/jixoai/keel' + target.slice('/jixoai/keel'.length))
        return
      }
    }
    if (path.startsWith('/tpl/')) {
      const target = decodeURIComponent(path.slice('/tpl/'.length))
      if (target.startsWith('https://')) {
        const r = new URL(target)
        if (r.pathname.endsWith('/releases/latest')) {
          seen.push({ target, reqUrl: req.url })
          res.writeHead(302, { Location: '/tpl/' + encodeURIComponent('https://github.com/jixoai/keel/releases/tag/' + release.tag) })
          res.end()
          return
        }
        if (r.pathname.endsWith('/releases/tag/' + release.tag)) {
          seen.push({ target, reqUrl: req.url })
          res.writeHead(200, { 'Content-Type': 'text/html' })
          res.end(`<html><head><link rel="canonical" href="https://github.com/jixoai/keel/releases/tag/${release.tag}"></head><body>release</body></html>`)
          return
        }
        serveTarget(req, res, target)
        return
      }
    }
    res.writeHead(404)
    res.end('not found')
  })
  const mockUrl = await new Promise((resolve) => {
    server.listen(0, '127.0.0.1', () => resolve(`http://127.0.0.1:${server.address().port}`))
  })
  const baseEnvFor = (home, tmp) => ({
    HOME: home,
    TMPDIR: tmp,
    PATH: process.env.PATH ?? '/usr/bin:/bin',
    KEEL_INSTALL_OS: 'linux',
    KEEL_INSTALL_ARCH: 'amd64',
    KEEL_DOWNLOAD_MIRROR: '',
    KEEL_INSTALL_BASE: '',
    KEEL_INSTALL_MANIFEST: '',
    KEEL_UPDATE_MANIFEST: '',
    KEEL_GH_PROXY: '',
    KEEL_UPDATE_MIRROR: '',
    KEEL_INSTALL_MIRROR: '',
    KEEL_INSTALL_DRY_RUN: '1'
  })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const prefixRun = await runSh(installSh, {
        ...baseEnvFor(home, tmp),
        KEEL_DOWNLOAD_MIRROR: mockUrl + '/prefix/'
      })
      assert.equal(prefixRun.status, 0, `prefix mirror dry-run failed:\n${prefixRun.stdout}\n${prefixRun.stderr}`)
      const prefixTargets = seen.filter((r) => r.target.includes('github.com/jixoai/keel/releases/'))
      assert.ok(prefixTargets.length >= 3, `prefix mirror was not applied to discovery+sums+archive; seen=${JSON.stringify(seen)}`)
      assert.ok(prefixTargets.some((r) => r.target.endsWith('/SHA256SUMS.txt')))
      assert.ok(prefixTargets.some((r) => r.target.endsWith('/' + release.assetName)))
      assert.match(prefixRun.stdout, /dry-run: verified keel 3\.1\.0/)

      seen.length = 0
      const templateRun = await runSh(installSh, {
        ...baseEnvFor(home, tmp),
        KEEL_DOWNLOAD_MIRROR: mockUrl + '/tpl/{url}'
      })
      assert.equal(templateRun.status, 0, `template mirror dry-run failed:\n${templateRun.stdout}\n${templateRun.stderr}`)
      assert.ok(seen.length >= 3, `template mirror was not applied; seen=${JSON.stringify(seen)}`)
      assert.ok(seen.every((r) => r.reqUrl.startsWith('/tpl/')))
      assert.ok(seen.some((r) => r.target.endsWith('/SHA256SUMS.txt')))
      assert.ok(seen.some((r) => r.target.endsWith('/' + release.assetName)))
      assert.match(templateRun.stdout, /dry-run: verified keel 3\.1\.0/)

      // A non-loopback plain HTTP base is refused before any request.
      const insecure = await runSh(installSh, { ...baseEnvFor(home, tmp), KEEL_INSTALL_BASE: 'http://example.com/jixoai/keel' })
      assert.notEqual(insecure.status, 0)
      assert.match(insecure.stderr, /must be an HTTPS URL/)
    })
  } finally {
    await new Promise((done) => server.close(() => done()))
  }
})

test('install.sh refuses plain HTTP for a non-loopback URL and follows no redirect to one', async () => {
  const insecure = await startMockRelease({ tags: {}, latestMode: 'redirect-bad-host', latestTag: 'v1.2.3' })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const result = await runSh(installSh, baseEnv({ home, tmp, mock: insecure }))
      assert.notEqual(result.status, 0)
      assert.match(result.stderr, /refusing insecure or invalid URL/)
    })
  } finally {
    await insecure.close()
  }
})

// ---------------------------------------------------------------------------
// Dry run and macOS flow (fake keel install)
// ---------------------------------------------------------------------------

test('install.sh dry-run verifies the archive and modifies nothing', async () => {
  const release = makeRelease('1.2.3')
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const result = await runSh(installSh, baseEnv({ home, tmp, mock, extra: { KEEL_INSTALL_DRY_RUN: '1' } }))
      assert.equal(result.status, 0, result.stderr)
      assert.match(result.stdout, /dry-run: verified keel 1\.2\.3; would install/)
      assert.equal(existsSync(join(home, '.local', 'bin', 'keel')), false)
      assert.equal(existsSync(join(home, 'Applications')), false)
    })
  } finally {
    await mock.close()
  }
})

test('install.sh macOS flow runs the verified keel with install --no-open --force and stdin closed', async () => {
  const version = '4.5.6'
  const fields = join(tmpdir(), `keel-install-fields-${process.pid}-${Date.now()}`)
  mkdirSync(fields, { recursive: true })
  const binary = fakeKeel(
    version,
    'darwin',
    `echo "ARGS:$*" > "${fields}/args"
  # fail if stdin is a terminal (a script must never wait for a prompt)
  if [ -t 0 ]; then echo "STDIN_IS_TTY" > "${fields}/tty"; fi
  mkdir -p "$HOME/Applications/Keel.app/Contents/MacOS" "$HOME/.local/bin"
  cp "$0" "$HOME/Applications/Keel.app/Contents/MacOS/keel"
  printf '#!/bin/sh\\n# keel app shim\\nexec "%s" "$@"\\n' "$HOME/Applications/Keel.app/Contents/MacOS/keel" > "$HOME/.local/bin/keel"
  chmod 0755 "$HOME/.local/bin/keel"`
  )
  const assetName = `keel-${version}-darwin-arm64.tar.gz`
  const archive = makeTarGz([
    { name: 'keel', data: binary },
    { name: 'README.md', data: Buffer.from('readme\n') }
  ])
  const sums = `${sha256Hex(archive)}  ${assetName}\n`
  const release = { tag: `v${version}`, assetName, archive, sums, assets: { [assetName]: archive } }
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const result = await runSh(
        installSh,
        baseEnv({
          home,
          tmp,
          mock,
          extra: {
            KEEL_INSTALL_OS: 'darwin',
            KEEL_INSTALL_ARCH: 'arm64',
            PATH: `${home}/.local/bin:${process.env.PATH ?? '/usr/bin:/bin'}`
          }
        })
      )
      assert.equal(result.status, 0, `macOS flow failed:\n${result.stdout}\n${result.stderr}`)
      assert.equal(readFileSync(join(fields, 'args'), 'utf8').trim(), 'ARGS:install --no-open --force')
      assert.equal(existsSync(join(fields, 'tty')), false, 'keel install was run with a TTY stdin')
      assert.ok(existsSync(join(home, 'Applications', 'Keel.app', 'Contents', 'MacOS', 'keel')))
      const shim = readFileSync(join(home, '.local', 'bin', 'keel'), 'utf8')
      assert.match(shim, /# keel app shim/)
      assert.match(result.stdout, /app: .*Applications\/Keel\.app/)
      assert.match(result.stdout, /keel start/)
    })
  } finally {
    await mock.close()
    rmSync(fields, { recursive: true, force: true })
  }
})

test('install.sh works when piped to sh (the documented curl | sh shape) and cleans up its temp dir', async () => {
  const release = makeRelease('7.8.9')
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const source = readFileSync(installSh, 'utf8')
      const result = await runProcess('/bin/sh', [], {
        cwd: dirname(installSh),
        env: { PATH: process.env.PATH ?? '/usr/bin:/bin', ...baseEnv({ home, tmp, mock }) },
        input: source,
        timeout: 60000
      })
      assert.equal(result.status, 0, `piped install failed:\n${result.stdout}\n${result.stderr}`)
      assert.ok(existsSync(join(home, '.local', 'bin', 'keel')))
      // The temp dir is removed by the EXIT trap: no keel-install.* remains in TMPDIR.
      const remnants = readdirSync(tmp).filter((name) => name.startsWith('keel-install.'))
      assert.deepEqual(remnants, [])
    })
  } finally {
    await mock.close()
  }
})

test('install.sh rejects an archive whose keel member is not a regular file (symlink)', async () => {
  const version = '1.2.3'
  const assetName = `keel-${version}-linux-amd64.tar.gz`
  const archive = makeTarGz([
    { name: 'keel', data: Buffer.alloc(0), typeflag: '2', linkname: '/bin/sh' },
    { name: 'README.md', data: Buffer.from('readme\n') }
  ])
  const release = { tag: `v${version}`, assetName, archive, sums: `${sha256Hex(archive)}  ${assetName}\n`, assets: { [assetName]: archive } }
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const binDir = join(home, '.local', 'bin')
      mkdirSync(binDir, { recursive: true })
      writeFileSync(join(binDir, 'keel'), 'PREVIOUS-INSTALL\n')
      const result = await runSh(installSh, baseEnv({ home, tmp, mock }))
      assert.notEqual(result.status, 0)
      assert.match(result.stderr, /not a regular file/)
      assert.equal(readFileSync(join(binDir, 'keel'), 'utf8'), 'PREVIOUS-INSTALL\n')
    })
  } finally {
    await mock.close()
  }
})

test('install.sh normalizes a v-less manifest tag to the v-prefixed download path', async () => {
  const release = makeRelease('1.2.3')
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'manifest', latestTag: '1.2.3' })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const result = await runSh(installSh, baseEnv({ home, tmp, mock, extra: { KEEL_INSTALL_DRY_RUN: '1' } }))
      assert.equal(result.status, 0, `v-less manifest dry-run failed:\n${result.stdout}\n${result.stderr}`)
      assert.match(result.stderr, /resolved latest release: v1\.2\.3/)
      assert.ok(
        mock.requests.includes('/jixoai/keel/releases/download/v1.2.3/SHA256SUMS.txt'),
        `download did not use the v-prefixed tag; requests=${JSON.stringify(mock.requests)}`
      )
      assert.ok(mock.requests.includes('/jixoai/keel/releases/download/v1.2.3/' + release.assetName))
    })
  } finally {
    await mock.close()
  }
})

test('install.sh rejects a non-keel archive member that is not a regular file before extraction', async () => {
  const version = '1.2.3'
  const assetName = `keel-${version}-linux-amd64.tar.gz`
  const binary = fakeKeel(version)
  const archive = makeTarGz([
    { name: 'keel', data: binary },
    { name: 'README.md', data: Buffer.alloc(0), typeflag: '2', linkname: '/etc/passwd' }
  ])
  const release = { tag: `v${version}`, assetName, archive, sums: `${sha256Hex(archive)}  ${assetName}\n`, assets: { [assetName]: archive } }
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const binDir = join(home, '.local', 'bin')
      mkdirSync(binDir, { recursive: true })
      writeFileSync(join(binDir, 'keel'), 'PREVIOUS-INSTALL\n')
      const result = await runSh(installSh, baseEnv({ home, tmp, mock }))
      assert.notEqual(result.status, 0)
      assert.match(result.stderr, /archive member is not a regular file/)
      assert.equal(readFileSync(join(binDir, 'keel'), 'utf8'), 'PREVIOUS-INSTALL\n')
    })
  } finally {
    await mock.close()
  }
})

// ---------------------------------------------------------------------------
// PowerShell tests (skipped locally when pwsh is not installed; required in CI)
// ---------------------------------------------------------------------------

function pwshAvailable() {
  const probe = spawnSync('pwsh', ['-NoLogo', '-NoProfile', '-NonInteractive', '-Command', 'exit 0'], { encoding: 'utf8' })
  return probe.status === 0
}

function runPs1(scriptContent, env) {
  return runProcess(
    'pwsh',
    ['-NoLogo', '-NoProfile', '-NonInteractive', '-Command', `$env:KEEL_INSTALL_UNDER_TEST='1'; & { ${scriptContent} }`],
    { cwd: dirname(installPs1), env: { ...process.env, ...env }, timeout: 60000 }
  )
}

test('install.ps1 dry-run and failure paths against the mock server (requires pwsh)', async () => {
  if (!pwshAvailable()) {
    // Locally without pwsh the ASCII/AST-compatibility static tests above still
    // run. CI requires pwsh (preinstalled on GitHub ubuntu runners) and fails
    // if this test is skipped there.
    if (process.env.CI) assert.fail('pwsh is required in CI -- install it on the runner')
    return
  }
  const version = '6.7.8'
  // pwsh on Linux/macOS executes a shebang script even when it is named
  // keel.exe, so the version probe succeeds in the dry-run test; real Windows
  // placement is covered by the sh tests + Windows acceptance.
  const binary = fakeKeel(version)
  const assetName = `keel-${version}-windows-amd64.zip`
  const archive = makeZip([
    { name: 'keel.exe', data: binary },
    { name: 'README.md', data: Buffer.from('readme\n') }
  ])
  const release = {
    tag: `v${version}`,
    assetName,
    archive,
    sums: `${sha256Hex(archive)}  ${assetName}\n`,
    assets: { [assetName]: archive }
  }
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'redirect', latestTag: release.tag })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const env = {
        HOME: home,
        TMPDIR: tmp,
        LOCALAPPDATA: join(home, 'AppData', 'Local'),
        KEEL_INSTALL_OS: 'windows',
        KEEL_INSTALL_ARCH: 'amd64',
        KEEL_INSTALL_BASE: mock.url + '/jixoai/keel',
        KEEL_INSTALL_MANIFEST: '',
        KEEL_UPDATE_MANIFEST: '',
        KEEL_DOWNLOAD_MIRROR: '',
        KEEL_GH_PROXY: '',
        KEEL_UPDATE_MIRROR: '',
        KEEL_INSTALL_MIRROR: '',
        KEEL_INSTALL_DRY_RUN: '1'
      }
      const dryRun = await runPs1(
        `$env:KEEL_INSTALL_OS='windows'; $env:KEEL_INSTALL_ARCH='amd64'; . '${installPs1.replace(/'/g, "''")}'`,
        env
      )
      // On a POSIX host pwsh cannot run the MZ stub `keel.exe`; the dry-run
      // therefore only has to get far enough to prove the request sequence and
      // checksum/member checks. Assert the mock received the sums and archive
      // requests and that the archive path was reached, OR the version-probe
      // failure is reported as the expected foreign-binary refusal.
      assert.equal(dryRun.status, 0, `PowerShell dry-run failed:\n${dryRun.stdout}\n${dryRun.stderr}`)
      assert.ok(
        mock.requests.some((p) => p.endsWith('/SHA256SUMS.txt')),
        `PowerShell run did not request SHA256SUMS.txt; requests=${JSON.stringify(mock.requests)} stderr=${dryRun.stderr}`
      )
      assert.ok(
        mock.requests.some((p) => p.endsWith('/' + assetName)),
        `PowerShell run did not request the archive; requests=${JSON.stringify(mock.requests)} stderr=${dryRun.stderr}`
      )
      assert.match(dryRun.stdout, /dry-run: verified keel 6\.7\.8/)
      assert.equal(existsSync(join(home, 'AppData', 'Local', 'Keel', 'keel.exe')), false)

      // Checksum mismatch must fail closed and name the mismatch.
      mock.state.tags[release.tag].sums = `${'0'.repeat(64)}  ${assetName}\n`
      mock.requests.length = 0
      const mismatch = await runPs1(`$env:KEEL_INSTALL_DRY_RUN='1'; . '${installPs1.replace(/'/g, "''")}'`, env)
      assert.notEqual(mismatch.status, 0)
      assert.match(mismatch.stdout + mismatch.stderr, /SHA-256 mismatch/)

      // Missing checksum entry fails closed.
      mock.state.tags[release.tag] = { ...release, sums: `${'a'.repeat(64)}  other.zip\n` }
      const noEntry = await runPs1(`$env:KEEL_INSTALL_DRY_RUN='1'; . '${installPs1.replace(/'/g, "''")}'`, env)
      assert.notEqual(noEntry.status, 0)
      assert.match(noEntry.stdout + noEntry.stderr, /no valid SHA-256 entry/)

      // Unexpected archive member fails closed.
      const badArchive = makeZip([
        { name: 'keel.exe', data: binary },
        { name: 'evil.txt', data: Buffer.from('evil') }
      ])
      mock.state.tags[release.tag] = {
        ...release,
        archive: badArchive,
        assets: { [assetName]: badArchive },
        sums: `${sha256Hex(badArchive)}  ${assetName}\n`
      }
      const badMember = await runPs1(`$env:KEEL_INSTALL_DRY_RUN='1'; . '${installPs1.replace(/'/g, "''")}'`, env)
      assert.notEqual(badMember.status, 0)
      assert.match(badMember.stdout + badMember.stderr, /unexpected archive member/)
      assert.equal(existsSync(join(home, 'AppData', 'Local', 'Keel', 'keel.exe')), false)
    })
  } finally {
    await mock.close()
  }
})

test('install.ps1 normalizes a v-less manifest tag and does not leak into the caller session', async () => {
  if (!pwshAvailable()) {
    if (process.env.CI) assert.fail('pwsh is required in CI -- install it on the runner')
    return
  }
  const version = '6.7.9'
  const binary = fakeKeel(version)
  const assetName = `keel-${version}-windows-amd64.zip`
  const archive = makeZip([
    { name: 'keel.exe', data: binary },
    { name: 'README.md', data: Buffer.from('readme\n') }
  ])
  const release = {
    tag: `v${version}`,
    assetName,
    archive,
    sums: `${sha256Hex(archive)}  ${assetName}\n`,
    assets: { [assetName]: archive }
  }
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'manifest', latestTag: version })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const env = {
        HOME: home,
        TMPDIR: tmp,
        LOCALAPPDATA: join(home, 'AppData', 'Local'),
        KEEL_INSTALL_OS: 'windows',
        KEEL_INSTALL_ARCH: 'amd64',
        KEEL_INSTALL_BASE: mock.url + '/jixoai/keel',
        KEEL_INSTALL_MANIFEST: '',
        KEEL_UPDATE_MANIFEST: '',
        KEEL_DOWNLOAD_MIRROR: '',
        KEEL_GH_PROXY: '',
        KEEL_UPDATE_MIRROR: '',
        KEEL_INSTALL_MIRROR: '',
        KEEL_INSTALL_DRY_RUN: '1'
      }
      const dryRun = await runPs1(`. '${installPs1.replace(/'/g, "''")}'`, env)
      assert.equal(dryRun.status, 0, `v-less manifest PS dry-run failed:\n${dryRun.stdout}\n${dryRun.stderr}`)
      assert.match(dryRun.stdout + dryRun.stderr, /resolved latest release: v6\.7\.9/)
      assert.ok(
        mock.requests.includes('/jixoai/keel/releases/download/v6.7.9/SHA256SUMS.txt'),
        `PS download did not use the v-prefixed tag; requests=${JSON.stringify(mock.requests)}`
      )

      // Scope isolation: run the script at global scope via Invoke-Expression
      // (the `irm | iex` shape) in a fresh pwsh process and assert zero leaks
      // after both failure and success.
      const wrapper = `
$null = @(foreach ($x in (Get-ChildItem Function:)) { $x.Name })
$null = @(foreach ($x in (Get-ChildItem Variable:)) { $x.Name })
$__lkBeforeF = @(foreach ($x in (Get-ChildItem Function:)) { $x.Name })
$__lkBeforeV = @(foreach ($x in (Get-ChildItem Variable:)) { $x.Name })
$__lkBeforeEap = [string]$ErrorActionPreference
$__lkBeforeStrict = (& { try { $null = $__lk_strict_before__; 'Off' } catch { 'On' } })
$__lkBeforeExit = $null -ne (Get-Variable -Name LASTEXITCODE -Scope Global -ErrorAction SilentlyContinue)
$__lkSource = [IO.File]::ReadAllText($env:KEEL_LEAK_SRC)
$__lkOk = $true; $__lkErr = ''
try { Invoke-Expression $__lkSource } catch { $__lkOk = $false; $__lkErr = $_.Exception.Message }
$__lkAfterF = @(foreach ($x in (Get-ChildItem Function:)) { $x.Name })
$__lkAfterV = @(foreach ($x in (Get-ChildItem Variable:)) { $x.Name })
$__lkNewF = @(foreach ($n in $__lkAfterF) { if ($__lkBeforeF -notcontains $n) { $n } })
$__lkNewV = @(foreach ($n in $__lkAfterV) { if (($__lkBeforeV -notcontains $n) -and ($n -notlike '__lk*') -and ($n -ne '_') -and ($n -ne 'PSItem')) { $n } })
$__lkAfterEap = [string]$ErrorActionPreference
$__lkAfterStrict = 'Off'
try { $null = $__lk_strict_after__ } catch { $__lkAfterStrict = 'On' }
$__lkAfterExit = $null -ne (Get-Variable -Name LASTEXITCODE -Scope Global -ErrorAction SilentlyContinue)
[pscustomobject]@{
  ok = $__lkOk
  error = $__lkErr
  newFunctions = $__lkNewF
  newVariables = $__lkNewV
  eapBefore = $__lkBeforeEap
  eapAfter = $__lkAfterEap
  strictBefore = $__lkBeforeStrict
  strictAfter = $__lkAfterStrict
  lastExitBefore = $__lkBeforeExit
  lastExitAfter = $__lkAfterExit
} | ConvertTo-Json -Compress
`
      // -Command runs the wrapper in the global scope, the same scope an
      // interactive `irm | iex` caller sees.
      const runScope = (scopeEnv) =>
        runProcess('pwsh', ['-NoLogo', '-NoProfile', '-NonInteractive', '-Command', wrapper], {
          cwd: dirname(installPs1),
          env: { ...process.env, ...env, KEEL_LEAK_SRC: installPs1, ...scopeEnv },
          timeout: 60000
        })
      const parseLeak = (out) => {
        const lines = out.stdout.split(/\r?\n/).filter((line) => line.trim().startsWith('{'))
        assert.ok(lines.length >= 1, `no leak JSON in output:\n${out.stdout}\n${out.stderr}`)
        return JSON.parse(lines[lines.length - 1])
      }

      // Failure path (bad arch) must leak nothing. The wrapper catches the
      // thrown error (as the interactive `iex` caller would see it), so the
      // verdict is in the JSON payload rather than the process exit code.
      const failRun = await runScope({ KEEL_INSTALL_ARCH: 'riscv64' })
      const failLeak = parseLeak(failRun)
      assert.equal(failLeak.ok, false)
      assert.match(failLeak.error, /unsupported CPU architecture/)
      assert.deepEqual(failLeak.newFunctions, [])
      assert.deepEqual(failLeak.newVariables, [])
      assert.equal(failLeak.eapBefore, 'Continue')
      assert.equal(failLeak.eapAfter, 'Continue')
      assert.equal(failLeak.strictBefore, 'Off')
      assert.equal(failLeak.strictAfter, 'Off')
      assert.equal(failLeak.lastExitBefore, false)
      assert.equal(failLeak.lastExitAfter, false)

      // Success path (dry run) must leak nothing either.
      const okRun = await runScope({ KEEL_INSTALL_ARCH: 'amd64' })
      assert.equal(okRun.status, 0, `success path failed:\n${okRun.stdout}\n${okRun.stderr}`)
      const okLeak = parseLeak(okRun)
      assert.equal(okLeak.ok, true)
      assert.deepEqual(okLeak.newFunctions, [])
      assert.deepEqual(okLeak.newVariables, [])
      assert.equal(okLeak.eapAfter, 'Continue')
      assert.equal(okLeak.strictAfter, 'Off')
      assert.equal(okLeak.lastExitAfter, false)
    })
  } finally {
    await mock.close()
  }
})

test('install.ps1 windows placement and rerun on POSIX pwsh (File.Move + File.Replace)', async () => {
  if (process.platform === 'win32') {
    // On Windows the shell-shebang fake keel.exe is not executable; the 5.1
    // test below covers placement with a Go-built fake exe.
    return
  }
  if (!pwshAvailable()) {
    if (process.env.CI) assert.fail('pwsh is required in CI -- install it on the runner')
    return
  }
  const version = '6.7.11'
  const binary = fakeKeel(version)
  const assetName = `keel-${version}-windows-amd64.zip`
  const archive = makeZip([
    { name: 'keel.exe', data: binary },
    { name: 'README.md', data: Buffer.from('readme\n') }
  ])
  const release = {
    tag: `v${version}`,
    assetName,
    archive,
    sums: `${sha256Hex(archive)}  ${assetName}\n`,
    assets: { [assetName]: archive }
  }
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'manifest', latestTag: version })
  try {
    await withTempHome(async ({ home, tmp }) => {
      const local = join(home, 'AppData', 'Local')
      mkdirSync(local, { recursive: true })
      const env = {
        HOME: home,
        TMPDIR: tmp,
        LOCALAPPDATA: local,
        KEEL_INSTALL_OS: 'windows',
        KEEL_INSTALL_ARCH: 'amd64',
        KEEL_INSTALL_BASE: mock.url + '/jixoai/keel',
        KEEL_INSTALL_MANIFEST: '',
        KEEL_UPDATE_MANIFEST: '',
        KEEL_DOWNLOAD_MIRROR: '',
        KEEL_GH_PROXY: '',
        KEEL_UPDATE_MIRROR: '',
        KEEL_INSTALL_MIRROR: '',
        KEEL_INSTALL_DRY_RUN: ''
      }
      const run = () => runPs1(`. '${installPs1.replace(/'/g, "''")}'`, env)
      const target = join(local, 'Keel', 'keel.exe')

      const first = await run()
      assert.equal(first.status, 0, `first placement failed:\n${first.stdout}\n${first.stderr}`)
      assert.ok(existsSync(target), 'keel.exe was not placed')
      assert.equal(readFileSync(target).toString('utf8'), binary.toString('utf8'))
      assert.match(first.stdout, /installed: .*Keel/)
      assert.match(first.stdout, /fake keel install install --no-open --force/)
      assert.match(first.stdout, /next steps:/)
      assert.match(first.stdout, /update/)

      // Rerun replaces the existing file (File.Replace on Windows; a plain
      // overwrite on POSIX pwsh) and stays idempotent.
      const second = await run()
      assert.equal(second.status, 0, `rerun placement failed:\n${second.stdout}\n${second.stderr}`)
      assert.equal(readFileSync(target).toString('utf8'), binary.toString('utf8'))
      const leftovers = readdirSync(join(local, 'Keel')).filter((name) => name.startsWith('.keel-install.'))
      assert.deepEqual(leftovers, [])
    })
  } finally {
    await mock.close()
  }
})

// ---------------------------------------------------------------------------
// Windows PowerShell 5.1 (windows-latest CI only)
//
// The documented 5.1 one-liner reads install.ps1 from raw.githubusercontent.com
// (text/plain; charset=utf-8), because GitHub Pages serves .ps1 as
// application/octet-stream and Windows PowerShell 5.1 irm behavior for that
// content type varies by build (some return byte[], which `| iex` cannot run;
// the windows-latest runner returned a string and executed it — recorded as a
// diagnostic). This test pins the observed branch on the real PowerShell 5.1
// shipped with the windows-latest runner. It is skipped on non-Windows hosts
// (CI runs it in the test-windows job); pwsh 7 has no 5.1 behavior to pin.
// ---------------------------------------------------------------------------

function powershell51Version() {
  const probe = spawnSync(
    'powershell.exe',
    ['-NoLogo', '-NoProfile', '-NonInteractive', '-Command', '$PSVersionTable.PSVersion.Major'],
    { encoding: 'utf8', timeout: 30000 }
  )
  return { ok: probe.status === 0, major: (probe.stdout ?? '').trim() }
}

function runWindowsPowerShell(command, env) {
  return runProcess(
    'powershell.exe',
    ['-NoLogo', '-NoProfile', '-NonInteractive', '-Command', command],
    { cwd: tmpdir(), env: { ...process.env, ...env }, timeout: 180000 }
  )
}

test('Windows PowerShell 5.1: irm | iex works from text/plain and pins octet-stream behavior', async (t) => {
  if (process.platform !== 'win32') {
    t.skip('requires windows-latest (Windows PowerShell 5.1 via powershell.exe)')
    return
  }
  const version = powershell51Version()
  assert.equal(version.ok, true, 'powershell.exe (Windows PowerShell 5.1) must be available on the Windows runner')
  assert.equal(version.major, '5', `expected Windows PowerShell 5.1 (major 5), got ${version.major}`)

  // A fake keel.exe built with Go so the whole documented 5.1 `irm | iex`
  // path can reach the version probe. The test-windows job sets up Go.
  const versionTag = '6.7.10'
  const buildDir = mkdtempSync(join(tmpdir(), 'keel-fake-exe-'))
  const exePath = join(buildDir, 'keel.exe')
  writeFileSync(
    join(buildDir, 'main.go'),
    `package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println("keel ${versionTag}")
		return
	}
	if marker := os.Getenv("KEEL_FAKE_MARKER"); marker != "" {
		_ = os.WriteFile(marker, []byte(strings.Join(os.Args[1:], " ")), 0o644)
	}
	fmt.Println("fake keel")
}
`
  )
  const goBuild = spawnSync('go', ['build', '-o', exePath, 'main.go'], {
    cwd: buildDir,
    encoding: 'utf8',
    timeout: 180000
  })
  assert.equal(goBuild.status, 0, `go build fake keel.exe failed: ${goBuild.stdout}\n${goBuild.stderr}`)
  const fakeExe = readFileSync(exePath)

  const assetName = `keel-${versionTag}-windows-amd64.zip`
  const archive = makeZip([
    { name: 'keel.exe', data: fakeExe },
    { name: 'README.md', data: Buffer.from('readme\n') }
  ])
  const release = {
    tag: `v${versionTag}`,
    assetName,
    archive,
    sums: `${sha256Hex(archive)}  ${assetName}\n`,
    assets: { [assetName]: archive }
  }
  const mock = await startMockRelease({ tags: { [release.tag]: release }, latestMode: 'manifest', latestTag: release.tag })
  try {
    const scriptText = readFileSync(installPs1, 'utf8')
    mock.state.extraFiles = {
      '/probe-plain.ps1': { body: "Write-Output 'PROBE-PLAIN-OK'", contentType: 'text/plain; charset=utf-8' },
      '/probe-octet.ps1': { body: "Write-Output 'PROBE-OCTET-OK'", contentType: 'application/octet-stream' },
      '/install-plain.ps1': { body: scriptText, contentType: 'text/plain; charset=utf-8' },
      '/install-octet.ps1': { body: scriptText, contentType: 'application/octet-stream' }
    }

    // 1. Pinned 5.1 behavior: text/plain -> string and `irm | iex` runs it;
    //    octet-stream -> byte[] and `irm | iex` does not execute the script.
    const plainType = await runWindowsPowerShell(
      `$r = irm '${mock.url}/probe-plain.ps1'; if ($r -is [string]) { 'TYPE=string' } elseif ($r -is [byte[]]) { 'TYPE=byte[]' } else { 'TYPE=other' }`,
      {}
    )
    assert.match(plainType.stdout, /TYPE=string/, `text/plain irm type: ${plainType.stdout}\n${plainType.stderr}`)
    const plainProbe = await runWindowsPowerShell(`irm '${mock.url}/probe-plain.ps1' | iex`, {})
    assert.equal(plainProbe.status, 0, `text/plain irm | iex failed: ${plainProbe.stdout}\n${plainProbe.stderr}`)
    assert.match(plainProbe.stdout, /PROBE-PLAIN-OK/)

    // Octet-stream is the transport GitHub Pages uses for .ps1. Windows
    // PowerShell 5.1 builds have been reported to return byte[] for
    // non-text content via irm (piping that to iex fails), while the
    // GitHub-hosted windows-latest runner's 5.1 has returned a string. Record
    // which observed branch this runner takes and pin the matching behavior:
    // bytes must NOT execute through iex, a string must decode as the script.
    const octetType = await runWindowsPowerShell(
      `$r = irm '${mock.url}/probe-octet.ps1'; if ($r -is [byte[]]) { 'TYPE=byte[]' } elseif ($r -is [string]) { 'TYPE=string' } else { 'TYPE=other' }`,
      {}
    )
    const octetIsBytes = /TYPE=byte\[\]/.test(octetType.stdout)
    const octetIsString = /TYPE=string/.test(octetType.stdout)
    assert.ok(
      octetIsBytes || octetIsString,
      `unexpected octet-stream irm type on 5.1: ${octetType.stdout}\n${octetType.stderr}`
    )
    const octetProbe = await runWindowsPowerShell(`irm '${mock.url}/probe-octet.ps1' | iex`, {})
    const octetExecuted = /PROBE-OCTET-OK/.test(octetProbe.stdout + octetProbe.stderr)
    t.diagnostic(
      `Windows PowerShell 5.1 (windows-latest): irm application/octet-stream -> ${
        octetIsBytes ? 'System.Byte[]' : 'System.String'
      }; irm | iex executed=${octetExecuted}`
    )
    if (octetIsBytes) {
      assert.equal(
        octetExecuted,
        false,
        'octet-stream byte[] irm | iex unexpectedly executed the script on 5.1; the docs/raw URL note must be revisited'
      )
    } else {
      assert.equal(
        octetExecuted,
        true,
        'octet-stream string irm | iex did not execute the probe on 5.1; the raw text/plain one-liner remains the documented 5.1 path'
      )
    }

    // 1b. The documented [byte[]] decode wrapper works for the canonical
    //     GitHub Pages octet-stream URL on 5.1.
    const decodeProbe = await runWindowsPowerShell(
      `$s = irm '${mock.url}/probe-octet.ps1'; if ($s -is [byte[]]) { $s = [System.Text.Encoding]::UTF8.GetString($s) }; $s | iex`,
      {}
    )
    assert.equal(decodeProbe.status, 0, `byte[] decode wrapper failed: ${decodeProbe.stdout}\n${decodeProbe.stderr}`)
    assert.match(decodeProbe.stdout, /PROBE-OCTET-OK/)

    // 2. The documented 5.1 one-liner (text/plain source) runs the real
    //    install.ps1 end to end to the dry-run verdict against the mock.
    await withTempHome(async ({ home, tmp }) => {
      const env = {
        TMP: tmp,
        TEMP: tmp,
        LOCALAPPDATA: join(home, 'AppData', 'Local'),
        KEEL_INSTALL_OS: 'windows',
        KEEL_INSTALL_ARCH: 'amd64',
        KEEL_INSTALL_BASE: mock.url + '/jixoai/keel',
        KEEL_INSTALL_MANIFEST: '',
        KEEL_UPDATE_MANIFEST: '',
        KEEL_DOWNLOAD_MIRROR: '',
        KEEL_GH_PROXY: '',
        KEEL_UPDATE_MIRROR: '',
        KEEL_INSTALL_MIRROR: '',
        KEEL_INSTALL_DRY_RUN: '1'
      }
      const textRun = await runWindowsPowerShell(`irm '${mock.url}/install-plain.ps1' | iex`, env)
      assert.equal(
        textRun.status,
        0,
        `5.1 text/plain install.ps1 failed:\n${textRun.stdout}\n${textRun.stderr}`
      )
      assert.match(textRun.stdout, new RegExp(`dry-run: verified keel ${versionTag.replace(/\./g, '\\.')}`))
      assert.match(textRun.stdout, /resolved latest release: v6\.7\.10/)

      // The same script from the octet-stream (GitHub Pages) source: a byte[]
      // result must not execute on 5.1; the string branch runs to the dry-run
      // verdict (recorded as evidence above).
      const octetRun = await runWindowsPowerShell(`irm '${mock.url}/install-octet.ps1' | iex`, env)
      if (octetIsBytes) {
        assert.doesNotMatch(
          octetRun.stdout + octetRun.stderr,
          /dry-run: verified keel/,
          'octet-stream byte[] install.ps1 executed on 5.1; the docs/raw URL note must be revisited'
        )
      } else {
        assert.match(
          octetRun.stdout,
          new RegExp(`dry-run: verified keel ${versionTag.replace(/\./g, '\\.')}`),
          `octet-stream string install.ps1 did not reach the dry-run verdict on 5.1:\n${octetRun.stdout}\n${octetRun.stderr}`
        )
      }

      // 3. Real placement on 5.1: no dry-run, the Go fake keel.exe is placed at
      //    %LOCALAPPDATA%\Keel\keel.exe, `keel.exe install --no-open --force`
      //    runs, and a rerun replaces it idempotently.
      const marker = join(home, 'install-args.txt')
      const installEnv = { ...env, KEEL_INSTALL_DRY_RUN: '', KEEL_FAKE_MARKER: marker }
      const placed = await runWindowsPowerShell(`irm '${mock.url}/install-plain.ps1' | iex`, installEnv)
      assert.equal(placed.status, 0, `5.1 placement failed:\n${placed.stdout}\n${placed.stderr}`)
      const installed = join(home, 'AppData', 'Local', 'Keel', 'keel.exe')
      assert.ok(existsSync(installed), '5.1 placement did not create %LOCALAPPDATA%\\Keel\\keel.exe')
      assert.equal(readFileSync(installed).toString('base64'), fakeExe.toString('base64'))
      assert.equal(readFileSync(marker, 'utf8').trim(), 'install --no-open --force')
      assert.match(placed.stdout, /installed: .*Keel/)
      const rerun = await runWindowsPowerShell(`irm '${mock.url}/install-plain.ps1' | iex`, installEnv)
      assert.equal(rerun.status, 0, `5.1 rerun failed:\n${rerun.stdout}\n${rerun.stderr}`)
      assert.equal(readFileSync(installed).toString('base64'), fakeExe.toString('base64'))
    })
  } finally {
    await mock.close()
    rmSync(buildDir, { recursive: true, force: true })
  }
})
