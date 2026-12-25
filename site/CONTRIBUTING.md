# Site contributor guide

## Citation gate

Every technical claim in `site/docs/**/*.md` that names a code location carries a
`path:line` anchor (for example `internal/harnessapi/api.go:483`). The site build
checks two layers:

1. the target file exists, the line is in range, and the line is not blank;
2. `site/citations.lock.json` pins the SHA-256 of that line's trimmed text and the
   multiset of citations per page.

The second layer exists because a source refactor usually moves a cited line to a
different number that is still non-blank. A number-only check cannot see that;
the lock can. If a source line moves or its text changes, the build fails until
the page anchor and the lock are refreshed together.

## When you change source code

If your change moves or edits a line that a page cites:

1. Read the claim in **both** the English page and its `zh/` counterpart. They are
   a pair; update both or neither.
2. Find the line in the current source that actually supports the claim. Prefer
   the symbol, route, field or constant the sentence names; do not pick a nearby
   non-blank line just because it is close to the old number. `rg` for the
   identifier, and use `git log -S` / `git blame` when the old text moved.
3. Update the `path:line` anchors in both pages.
4. Refresh the lock only after step 2 is done:
   `pnpm --dir site citations:update`
5. Review the lock diff (below), then run `pnpm --dir site build`.

If the supporting fact moved to another file, the page anchor must change to the
new file; the lock will follow automatically in step 4.

## When the gate fails

The failing line says what happened:

- `target line changed since the lock` — the cited source line was edited or
  moved. Decide whether the page should point at the new location or whether the
  new line is no longer the supporting fact. Fix the page first; do not run
  `--update` to silence this.
- `citation set differs from the lock` — a page added, removed or repointed a
  citation. The message lists the added and removed anchors.
- `cites a blank line` / `file has only N lines` / `file does not exist` — the
  anchor drifted or the target was deleted. Find the current location of the fact.
- `citation lock is missing` — run the refresh command after verifying the anchors.

`--update` refuses to write a lock when any anchor is missing, out of range or
blank, so it cannot enshrine an obviously broken anchor. It cannot tell whether a
non-blank line is semantically right; that judgment is the reviewer's.

## Reviewing the lock diff

`site/citations.lock.json` is deterministic: no timestamps, no absolute paths, and
every list is sorted, so a clean change produces a small diff.

- `targets` maps each source file to `line → sha256`. A hash-only change means the
  cited line's text changed; a line-number change means the source moved. Check
  that the new line still supports the claim.
- `documents` maps each page to its sorted citation multiset. A change here must be
  mirrored by a page edit in the same PR.
- Do not hand-edit the lock. Regenerate it with `pnpm --dir site citations:update`
  after the page anchors are correct.

## Known limits of the lock

The lock proves that the target line's **text is unchanged**, not that the line is
semantically related to the claim. Be explicit about these gaps when reviewing:

- A line that moves together with its page anchor (same text at a new line) cannot
  be detected by the hash alone; the source move only fails if the page still cites
  the old number.
- Duplicate or identical lines can be swapped without a hash change.
- `--update` cannot judge semantics. It only refuses missing, out-of-range and blank
  anchors; a non-blank but wrong line will be locked if a human asks it to.
- A review audit identified 23 anchors in the current lock that point at
  punctuation- or comment-level targets. They are intentionally left in place (not
  failed) as a known boundary for a future semantic pass; treat them as review
  candidates, not as passing proof of meaning.

## Commands

```bash
pnpm --dir site build               # full build: EN source+page purity, vitepress, parity, links, citations
pnpm --dir site citations           # citation gate only
pnpm --dir site citations:update    # regenerate site/citations.lock.json
pnpm --dir site purity              # EN CJK gate only, rendered pages (needs a prior build)
pnpm --dir site purity:source       # EN CJK gate only, English markdown sources (no build)
pnpm --dir site test                # site gate unit tests (citations + EN purity)
```

The EN/ZH page sets are checked by the parity gate; the citation gate checks every
page independently, so a missing refresh in either language fails the build.

## English-page purity

The English tree is English: no CJK character may appear in its pages. The
`site/scripts/check-en-cjk.mjs` rule runs on two inputs.

- **Sources** (`--source`; `pnpm --dir site purity:source`): the English
  markdown under `site/docs/`, excluding `zh/` and `public/`. A hit fails with
  `docs/<page>.md:<line>`, the offending characters and that source line. Front
  matter values count (a Chinese `title` becomes the browser tab), while YAML
  comments in front matter and HTML comments outside fenced code blocks are
  blanked because readers never see them. Inside a fenced code block
  `<!-- … -->` is literal code text and counts, as the rendered form counts it.
- **Rendered pages** (no argument; `pnpm --dir site purity`): the built English
  HTML, page body only (chrome, scripts, styles and the bilingual `/reports/`
  bundles are excluded by design). This is the authoritative form because it
  sees what readers see.

A citation to a Chinese section title is the usual way a leak lands: an English
sentence quoting `docs/RUNBOOK.md` § `<a Chinese heading>` is still Chinese text
in an English page. Name the section in English instead, for example "the
decisions (approvals and questions) operational constraints in
`docs/RUNBOOK.md`"; the pointer stays locatable and the page stays English.

CI runs the source form in `ci.yml`'s `citations` job on every pull request, so
a leak fails the PR, not the main-branch deploy. Details live in
`site/scripts/check-en-cjk.mjs` and its unit tests.

## Scope

Citations are extracted only from `site/docs/**/*.md` and only for paths under
`internal/`, `cmd/`, `docs/`, `scripts/`, `openspec/`, `web/` and `packages/` with
a known extension. Prose references without a line number are ignored on purpose.
