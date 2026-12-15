# settings-ia Specification

## Purpose

The settings page is a navigation-first surface: six groups, one section per
page, one resizable frame across widths, and five honest states per data page.
Issues #145/#161.

## Requirements

### Requirement: Group → section navigation

The settings page MUST present the six groups from one table
(`web/src/screens/settings-nav.ts`), and every section MUST belong to exactly
one group. Selecting a group MUST open its first section. No component pile
MUST remain as a first-level page.

#### Scenario: the settings home

- **WHEN** the reader opens `/settings`
- **THEN** the six group cards are the secondary navigation
- **AND** 能力 is not a first-level entry

#### Scenario: one section per page

- **WHEN** the reader selects a group
- **THEN** the section rail lists only that group's sections
- **AND** selecting a section mounts only that section's body

### Requirement: Every section is addressable

Every section MUST have its own URL (`/settings/<section>`) and a back path to
the settings home. A deep link and the browser back button MUST land on the
page they name; an unknown segment MUST render the home, never a guessed
section.

#### Scenario: deep link and back

- **WHEN** the page opens at `/settings/about`
- **THEN** the about section renders inside 部署与诊断
- **AND** the back path returns to `/settings`

### Requirement: 能力 is deployment diagnostics

「能力」 MUST NOT be a first-level settings destination. It MUST live under
部署与诊断 as a read-only page, gated by `model.read`, showing availability,
environment variable NAMES and provider reasons — never URLs, keys or raw
runtime errors.

### Requirement: A resizable, responsive frame

At ≥1280 the page MUST use the #147 `ResizablePane` (group rail · section rail ·
content) with drag, keyboard steps, double-click reset and device persistence
under the `keel:pane:*` keys. 768–1279 MUST keep the group rail and a section
tab strip; <768 MUST be one column. The splitter's idle hairline MUST be
visible and its hover/press/drag line high-contrast with the `ew-resize` cursor.

#### Scenario: width survives a reload

- **GIVEN** the reader moved the group rail's boundary
- **WHEN** the page reloads
- **THEN** the rail mounts at the committed width

#### Scenario: keyboard alternative

- **GIVEN** the splitter grip has the focus
- **WHEN** the reader presses an arrow key
- **THEN** the column moves by the kit's step and persists it

### Requirement: Provider custom logo

A reader MUST be able to upload one raster image (PNG/JPEG/WebP/GIF, ≤ 2 MB)
for a provider through the identity-image pipeline. The provider document MUST
persist only `logo: { fileId }`. A preview MUST read the same reference; a
missing or failed mark MUST fall back to the builtin vendor mark. The terminal
host MUST say file selection is unavailable.

The settings write path MUST refuse a `logo.fileId` that is not the tenant's
complete raster upload (foreign, incomplete, unknown, malformed or SVG) with a
400 field issue and no store write or apply, using the same blob-metadata and
`identityRasterMime` check as a project logo / Bot avatar.

### Requirement: Five states

Every moved data-backed page MUST draw loading, empty, error, permission and
success. The page-level permission face MUST name the missing key and MUST NOT
mount the section body. The face MUST be a real gate: while the permission
answer is pending, or the section's declared key is not held, the page MUST
send no read of its own.

#### Scenario: the page gate holds the page's reads

- **WHEN** `/settings/checkpoints` opens on an account without `session.read`
- **THEN** the page-level permission face names `session.read`, the section
  body is unmounted, and no checkpoint-policy read is sent
- **AND** with `session.read` held the body mounts and its read is sent

### Requirement: A page's state belongs to the principal

A settings page that remembers "its reads are already requested" MUST key that
memory on the signed-in principal (the session teardown generation), the
permission answer and the doors the account holds, not on a module flag that
outlives a logout. The session teardown MUST unload the permission answer
before any chapter clearer bumps the read generation, so a mounted page woken
synchronously by the bump requests nothing with the ending account's keys. A
logout/login — a same-account re-sign-in included — MUST re-read for the new
principal instead of drawing the previous account's cleared rows as a false
empty. A same-session account change that grants a read door MUST request that
door's read. An error face MUST reflect only this page's own read outcomes,
recorded under the guard key that produced them: neither a key the account
does not hold, an error another surface wrote to the shared store, nor a
previous principal's failure (visible even when the successor's ensure is a
no-op) becomes this page's failure.

#### Scenario: principal switch on 团队与权限

- **GIVEN** account A's page requested the Bot and TeamBot reads
- **WHEN** A signs out and B signs in while the section is unmounted
- **THEN** the remounted page sends both reads again and shows B's own rows
- **AND** an account holding `bot.read` but not `team_bot.read` shows neither a
  team read nor a team error face

#### Scenario: a teardown while the page is mounted

- **GIVEN** account A's 团队与权限 page is mounted with both reads landed
- **WHEN** the session tears down (401/logout) and B signs in with the same doors
- **THEN** the teardown unloads the permission answer before the generation
  bump, the page requests nothing with A's doors, and B's page sends both reads
  again

#### Scenario: a failure must not survive its principal

- **GIVEN** A's page read failed and A's error face is on screen
- **WHEN** A signs out, B signs in, and another surface has already settled B's
  index (so the page's ensure is a no-op that writes nothing)
- **THEN** B's page shows its own body, not A's failure, because the record is
  readable only under the guard key that wrote it

#### Scenario: a grant change inside the session

- **GIVEN** the page requested only Bots because the account held `bot.read`
- **WHEN** a same-session whoami adds `team_bot.read`
- **THEN** the page requests the TeamBot read and shows the queue it produced
- **AND** an error another surface wrote to the shared store is not this page's
  failure face

