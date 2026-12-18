# solid-glass-adoption Specification

## Purpose

Keel consumes `jixoai/nsh-solid-glass` from one pinned, versioned surface. This
capability defines that surface and the gates that keep it single: the submodule
pin, the one barrel, stock theme consumption, the import gate, CI/release
submodule fetch and the smoke proof. Issue #485, slice 1 / issue #488.

## ADDED Requirements

### Requirement: A pinned vendored layer

Keel MUST vendor `https://github.com/jixoai/nsh-solid-glass.git` as a git
submodule at `third_party/nsh-solid-glass`, pinned to a public `sg-v1.x` tag and
recorded by the committed gitlink. `git submodule update --init` MUST reproduce
exactly that commit.

#### Scenario: a clean clone reproduces the pin

- **WHEN** a reviewer clones Keel and runs `git submodule update --init`
- **THEN** `third_party/nsh-solid-glass` is at the tag's commit
- **AND** `git submodule status` names that commit without a `-` prefix

### Requirement: The public layer stays outside the app and vendor roots

The submodule MUST sit at `third_party/nsh-solid-glass`, outside the nsh app
root (`web/`), because `nsh test` discovers every `*.test.ts(x)` under an app
root regardless of tsconfig or `.gitignore`; a copy under `web/` would run the
upstream demo tests in Keel's suite and break the shard manifest. It MUST NOT be
a root `vendor/` directory: Go treats that as a vendored module tree and fails
`go vet`/`go build` without `modules.txt`.

#### Scenario: the Go toolchain is unaffected

- **WHEN** `go vet ./...` runs in the Keel module
- **THEN** it exits 0 with no `vendor/modules.txt` requirement

### Requirement: The public layer is compiled through the barrel

The public `src/sg/**` MUST be compiled by `nsh check`, which follows the barrel
import. The demo `src/pages/**`, `src/shell/**`, `src/preview/**` and demo
`App.tsx` MUST not be imported by the product.

#### Scenario: the public layer is type-checked

- **WHEN** `cd web && nsh check` runs
- **THEN** the vendored `src/sg/**` is compiled through the barrel
- **AND** demo pages, the demo shell and the preview gallery are not compiled
  into the product check

### Requirement: One import door

Exactly one file, `web/src/ui/solid-glass.ts`, MUST import the vendored public
layer, and it MUST re-export `third_party/nsh-solid-glass/src/sg/index` only.
No other file under `web/src` (or `web/App.tsx`) may import
`third_party/nsh-solid-glass/src/sg/**`, directly or dynamically.

#### Scenario: a direct submodule import fails the gate

- **WHEN** a screen imports `../../../third_party/nsh-solid-glass/src/sg/ui`
- **THEN** `node scripts/solid-glass-imports.mjs --web web` exits 1 and prints
  the file and line

#### Scenario: a drifted barrel fails the gate

- **WHEN** the barrel exports `src/sg/ui` instead of `src/sg/index`
- **THEN** the import gate exits 1 with the barrel's path and line

#### Scenario: the gate's own control

- **WHEN** `node scripts/solid-glass-imports.mjs --self-test` runs
- **THEN** its violating fixture is rejected, its clean twin passes, and the
  command exits 0 only if both happened

### Requirement: The stock Solid Glass theme, plus technical tokens only

`web/theme.solid-glass.json` MUST copy the pinned tag's
`theme/solid-glass.json` `cssVars` verbatim. It MUST NOT override any color
token and MUST NOT add a Keel-only color key. `cssVars.theme` MAY add only the
non-color technical tokens `radius-card`, `radius-pill`, `font-sans` and
`font-mono`. `glass-*` values and the 14/11 radii MUST remain upstream.

#### Scenario: the stock brand is live

- **WHEN** the app renders with the default appearance
- **THEN** `token("brand")` resolves to the upstream oklch value
  (`oklch(0.68 0.13 165)` light / `oklch(0.78 0.13 166)` dark), nsh-normalized
  to `#2eb184` / `#54d2a4`
- **AND** no Keel brand override remains in the theme

#### Scenario: only technical tokens are added

- **WHEN** the theme is diffed against the pinned tag's file
- **THEN** `cssVars.light` and `cssVars.dark` are identical to upstream
- **AND** the only added `cssVars.theme` keys are `radius-card`, `radius-pill`,
  `font-sans` and `font-mono`

#### Scenario: radii and materials stay Solid Glass

- **WHEN** the theme is read
- **THEN** `token("radius")` is 14 and `token("radius-control")` is 11
- **AND** every `glass-*` value equals the pinned tag's value

### Requirement: Static brand assets derive from the stock theme

`scripts/keel-brand.mjs` MUST read `web/theme.solid-glass.json` and regenerate
the brand SVGs, PNGs, tray mark and `web/icon.png` from stock mint. The assets
and the packaged build MUST NOT contain the old Keel palette (`#286247`,
`#b5d8bf`, `#303c32`); `keel-mono.svg` MUST stay monochrome.

#### Scenario: logo pixels are stock mint

- **WHEN** the brand PNGs and `web/icon.png` are sampled
- **THEN** they contain the stock mint pixel (`#2eb184` light / `#54d2a4` dark)
  and no old-palette pixel
- **AND** `node scripts/keel-brand.mjs --check` exits 0

### Requirement: One theme pointer and one published document

`web/nsh.json` and the independent `web/kit/nsh.json` gallery MUST point at
`web/theme.solid-glass.json`; `web/theme.json` MUST be retained as the rollback
reference. `scripts/package-web.sh` MUST publish the same file as the runtime
`Keel/theme.json` that `loadHostTheme` reads, so plugins cannot disagree with
the app.

#### Scenario: plugins receive the same theme

- **WHEN** `scripts/package-web.sh` builds the web root
- **THEN** the published `Keel/theme.json` is a copy of
  `web/theme.solid-glass.json`
- **AND** plugin UIs cannot see a different brand or radius than the app

#### Scenario: the kit gallery reads the product theme

- **WHEN** `cd web/kit && nsh check` runs
- **THEN** the gallery resolves its tokens from `../theme.solid-glass.json`

### Requirement: Legacy readers map onto stock tokens

The old kit's legacy token getters MUST read stock Solid Glass token names; the
consumer theme MUST NOT carry a Keel-only color key. The exact mapping is the
scenario below.

#### Scenario: the old kit still type-checks against the stock theme

- **WHEN** `cd web && nsh check` compiles the existing screens and kit
- **THEN** every token key they read exists in `web/theme.solid-glass.json`
- **AND** the legacy getters map as follows: `brand-tint`→`brand-muted`,
  `danger`→`destructive`, `destructive-foreground`→`primary-foreground`,
  `header-border`→`border`, `info`→`link`, `mark`→`brand-muted`,
  `mark-foreground`→`foreground`, `selected`→`accent`,
  `warning`→`status-interrupted`, shell stops → `sidebar`/`popover`; the
  semantic tints use `alpha()` color-mix over `destructive`/`link`/`success`/
  `status-interrupted`

### Requirement: CI and release fetch the pin

Every CI or release job that type-checks, tests or packages the web app MUST
check out submodules. The kit-hygiene gate MUST run the Solid Glass import gate
including its self-test.

#### Scenario: CI compiles the vendored layer

- **WHEN** the gates job runs `cd web && nsh check`
- **THEN** the checkout has `third_party/nsh-solid-glass` populated
- **AND** the import gate's self-test and scan both run in the same job

### Requirement: A barrel smoke proof

A headless smoke test MUST render at least one vendored primitive (`Btn` and
`Panel`) through the barrel and assert visible text plus the live theme facts
(stock Solid Glass brand, 14/11 radii). When the pinned tag exports a layout
entry from `src/sg/index`, the smoke MAY additionally assert that the export
exists, but MUST NOT duplicate or render a replacement app shell in this slice.

#### Scenario: the smoke renders through the barrel

- **WHEN** `cd web && nsh test src/ui/solid-glass.smoke.test.tsx` runs
- **THEN** the rendered text contains the button label and the panel marker
- **AND** the brand and radius assertions pass

### Requirement: No component replacement in slice 1

Slice 1 MUST NOT delete or migrate old kit components, rewrite business pages,
or hand-write a shell. The old kit remains the rendering layer until slices 2–5.
Slice 1b's token-getter remapping is a theme-consumption change, not a component
replacement.

#### Scenario: the old layer is untouched

- **WHEN** slice 1 is reviewed
- **THEN** no `web/src/ui/kit/**` component implementation is replaced
- **AND** no business screen changes its rendering path
- **AND** the only kit changes are token getters and the shell material's stock
  token names
