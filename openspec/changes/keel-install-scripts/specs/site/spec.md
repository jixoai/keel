# site delta (keel-install-scripts)

## ADDED Requirements

### Requirement: Install scripts are published at the site root

The site MUST publish `install.sh` and `install.ps1` as root-level static
assets from `site/docs/public/`, and the build MUST fail when either is missing
from `dist/` or `install.sh` is not executable, so the previous Pages revision
stays online.

#### Scenario: Build output contains root scripts
- **WHEN** `pnpm --dir site build` completes
- **THEN** `site/dist/install.sh` (executable) and `site/dist/install.ps1` exist
  as files at the output root
- **AND** a missing script or a non-executable `install.sh` fails the build

### Requirement: Both locale download pages document the one-line installers

The English and Chinese download pages MUST show the one-line commands at the
top, the explicit root URLs and the static-host `User-Agent` limitation,
install locations, mirror/override variables, dry-run and uninstall notes.

#### Scenario: Bilingual download pages
- **WHEN** the English (`/downloads`) and Chinese (`/zh/downloads`) pages are
  built
- **THEN** both show `curl -fsSL https://keel.jixoai.com/install.sh | sh` and
  the 5.1 one-liner
  `irm https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1 | iex`
- **AND** both state that `/install.sh` and `https://keel.jixoai.com/install.ps1` are explicit
  because GitHub Pages cannot route by `User-Agent`, and note that GitHub
  Pages serves `.ps1` as octet-stream (byte[]) on 5.1, hence the raw text/plain
  source
- **AND** parity, dead-link, citation and English-purity gates still pass
