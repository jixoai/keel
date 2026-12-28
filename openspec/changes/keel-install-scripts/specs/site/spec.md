# site delta (keel-install-scripts)

## ADDED Requirements

### Requirement: Install scripts are published at the site root

The site MUST publish `install.sh` and `install.ps1` as root-level static
assets from `site/docs/public/`, and the build MUST fail when either is missing
from `dist/` so the previous Pages revision stays online.

#### Scenario: Build output contains root scripts
- **WHEN** `pnpm --dir site build` completes
- **THEN** `site/dist/install.sh` and `site/dist/install.ps1` exist as files at
  the output root
- **AND** a missing script fails the build

### Requirement: Both locale download pages document the one-line installers

The English and Chinese download pages MUST show the one-line commands at the
top, the explicit root URLs and the static-host `User-Agent` limitation,
install locations, mirror/override variables, dry-run and uninstall notes.

#### Scenario: Bilingual download pages
- **WHEN** the English (`/downloads`) and Chinese (`/zh/downloads`) pages are
  built
- **THEN** both show `curl -fsSL https://keel.jixoai.com/install.sh | sh` and
  `irm https://keel.jixoai.com/install.ps1 | iex`
- **AND** both state that `/install.sh` and `/install.ps1` are explicit because
  GitHub Pages cannot route by `User-Agent`
- **AND** parity, dead-link, citation and English-purity gates still pass
