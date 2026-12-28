// Root-level one-line installer gate.
//
// The site document says curl/irm fetch install.sh and install.ps1 from the
// output root. VitePress copies site/docs/public/** to dist/, so a missing or
// mis-permissioned script is a broken documented URL. This module is shared by
// build.mjs (deploy gate) and the install script unit tests.
import { existsSync, statSync } from 'node:fs'
import { join } from 'node:path'

// install.sh is executed through `sh` (or piped to `sh`) and kept executable by
// git mode 100755; install.ps1 is read as text by PowerShell and needs no bit.
const REQUIRED = [
  { name: 'install.sh', executable: true },
  { name: 'install.ps1', executable: false }
]

export function checkRootInstallScripts({ distRoot, log = console.log } = {}) {
  const problems = []
  for (const { name, executable } of REQUIRED) {
    const file = join(distRoot, name)
    if (!existsSync(file)) {
      problems.push(`${name}: missing from dist/`)
      continue
    }
    const st = statSync(file)
    if (!st.isFile()) {
      problems.push(`${name}: not a regular file`)
      continue
    }
    // Windows has no executable mode bit; the POSIX deploy lane enforces it.
    if (executable && process.platform !== 'win32' && (st.mode & 0o111) === 0) {
      problems.push(`${name}: not executable (mode 0${(st.mode & 0o777).toString(8)})`)
    }
  }
  for (const problem of problems) log(`ROOT INSTALL SCRIPT PROBLEM ${problem}`)
  return { ok: problems.length === 0, problems }
}
