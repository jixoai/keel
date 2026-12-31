# Release notes

Every stable `vX.Y.Z` release MUST add `docs/releases/v<version>.md` to the
release commit (for example `docs/releases/v0.13.0.md`). The file is the
changelog users read to accept that version on its own.

An **alpha** release (`v<base>-alpha.<N>`, issue #763) is a GitHub prerelease
and does not require this file: its notes are generated from the commit list
since the previous release (`scripts/release-alpha-notes.sh`), never a
placeholder. See `docs/RELEASE.md` → "Alpha channel".

The release workflow publishes the GitHub Release for tag `v<version>` with the
contents of this file as the release body. If the file is absent from the
tagged tree the workflow fails with

```
::error::missing docs/releases/v<version>.md — every release must ship its changelog
```

so a release cannot be published without its changelog. Re-publishing an old
tag therefore requires adding that tag's notes file first.

## 产品变更清单（必填）

Every new release from v0.15.0 onward MUST open with `## 产品变更清单` before the
technical changelog. This is the acceptance surface: a human must be able to
verify every item through an observable, verifiable outcome, without reading
code or internal documents. The technical changelog below only explains how
those product changes are made (Owner decision 2026-12-11, #178/#190).

v0.13.0 and v0.14.0 predate this rule. The v0.15.0 list was added after the tag
as an archival retrofit: it is not part of the tagged commit or the originally
published release body (the published body is updated separately).

Format:

- The first line is `keel <version>`.
- Use circled numbers `⒈ ⒉ ⒊ ⒋ ⒌ ⒍ ⒎ ⒏ ⒐ ⒑ ⒒ ⒓ ⒔ ⒕ ⒖ ⒗ ⒘ ⒙ ⒚ ⒛`
  (U+2488–U+249B), never ASCII `1.`–`20.` and never a markdown ordered list
  (which renumbers and renders ASCII digits).
- Follow each number with one tone emoji:
  - `✨` new capability
  - `🔧` fix
  - `⚡` performance or reliability
  - `🎨` UI or visual polish
  - `🔒` security or sandbox boundary
  - `🧩` integration or contract
  - `⬆️` upgrade note
- Each item is one line and one observable, verifiable claim about a shipped
  outcome, written in product language (what a user sees, does, or can check).
  Do not mention internal file names, packages, endpoints, schema names or
  other implementation identifiers.
- Separate items with a blank line so each circled number stays on its own line
  when rendered.
- At most 20 items. Merge related changes into one product claim if needed;
  never invent a number past `⒛`.
- The technical section (`## 自 <previous> 以来的变更`) follows the product list
  with topical subsections, then `## 升级说明` and `## 安装`. Every technical
  bullet that changes behaviour MUST reference the product item it implements,
  e.g. `（⒒）`. Internal-only work (CI plumbing, refactors with no visible
  change) MUST be marked `（内部）`. When every bullet in a subsection belongs to
  the same product item, the reference on the subsection heading covers them.
- Reference issue or pull-request numbers where applicable.
- The notes MUST be part of the tagged commit; a release branch that only
  bumps `cmd/keel/main.go` is incomplete.

### Skeleton

```markdown
keel <version>

## 产品变更清单

⒈ ✨ <one observable, verifiable new capability>

⒉ 🔧 <one observable, verifiable fix>

⒊ ⬆️ <one upgrade action or compatibility note>

## 自 <previous> 以来的变更

### <technical topic>（⒈）
- <what changed> (#123).

### <technical topic>（⒉）
- <what changed> (#124).

### <technical topic>（内部）
- <internal-only change with no user-visible behaviour>.

## 升级说明

- <upgrade note>（⒊）

## 安装

<install instructions copied from the previous release>
```
