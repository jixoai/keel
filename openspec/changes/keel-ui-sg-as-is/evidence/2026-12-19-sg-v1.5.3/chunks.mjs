#!/usr/bin/env node
// Record the before/after chunk hashes used by the evidence report.
// Usage (see BUILD.md):
//   BEFORE_APP=... AFTER_APP=... BEFORE_KIT=... AFTER_KIT=... \
//   BEFORE_ICONS=... AFTER_ICONS=... node chunks.mjs > chunks.json
import { createHash } from 'node:crypto'
import { readdirSync, readFileSync } from 'node:fs'
import path from 'node:path'

const requireEnv = (name) => {
  const value = process.env[name]
  if (!value) throw new Error(`chunks: ${name} is required (see BUILD.md)`)
  return value
}
const sha = (file) => createHash('sha256').update(readFileSync(file)).digest('hex')
const info = (root) => {
  const files = readdirSync(root).filter((name) => name.endsWith('.js')).sort()
  const app = files.find((name) => name.startsWith('app.'))
  const kit = files.find((name) => name.startsWith('kit.'))
  return {
    chunkCount: files.length,
    appEntry: app ? { file: app, sha256: sha(path.join(root, app)) } : null,
    kitChunk: kit ? { file: kit, sha256: sha(path.join(root, kit)) } : null,
    manifest: Object.fromEntries(files.map((name) => [name, sha(path.join(root, name))])),
  }
}

const beforeApp = info(requireEnv('BEFORE_APP'))
const afterApp = info(requireEnv('AFTER_APP'))
const beforeKit = info(requireEnv('BEFORE_KIT'))
const afterKit = info(requireEnv('AFTER_KIT'))
const beforeIcons = info(requireEnv('BEFORE_ICONS'))
const afterIcons = info(requireEnv('AFTER_ICONS'))
const changed = [...new Set([...Object.keys(beforeApp.manifest), ...Object.keys(afterApp.manifest)])]
  .filter((name) => beforeApp.manifest[name] !== afterApp.manifest[name])
  .sort()
console.log(JSON.stringify({
  app: { before: beforeApp, after: afterApp, changed },
  kitGallery: { before: beforeKit, after: afterKit },
  iconMatrix: { before: beforeIcons, after: afterIcons },
}, null, 2))
