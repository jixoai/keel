# Design: keel-i18n-lint

> Issue #671. Baseline generated with
> `node scripts/i18n-lint.mjs --web web --json` /
> `scripts/i18n-baseline.json`; numbers below are from the gate output, not
> hand-counted.

## 1. Detection rules (what is checked and why)

Keel's product UI is NSH + TSX: user-visible copy is either a JSX text node, a
text-bearing prop (`label`, `title`, `description`, `placeholder`,
`accessibilityLabel`, …), an object field with one of those names
(`store.flash({ text: "…" })`, data rows), a string returned by a label helper
or a label map (`CARD_STATUS_LABEL`, `runStatusLabel`, `tokensText`), a string
passed to a helper that renders text (`flash` / `toast` / `notify` /
`copyText`). Template literals and ternary branches carry copy too.

| check | rule id | triggers | fails? |
|---|---|---|---|
| catalog parity | `catalog-missing-in-en` / `catalog-missing-in-zh` | key exists in only one catalog (file:line:col + key) | yes, never baselined |
| duplicate key | `catalog-duplicate` | key repeated in one JSON file (source position of the duplicate) | yes |
| empty value | `catalog-empty` | empty / whitespace-only value in either locale | yes |
| placeholders | `catalog-placeholder` | `%{name}` set differs between locales | yes |
| untranslated | `catalog-identical` | identical value in both locales and still contains ASCII words (warning) | no (allowlist-able warning) |
| missing `t()` key | `unknown-key` | literal `t("k")`, `tCount("k", "oneKey")`, static template key missing from a catalog | yes, never baselined |
| missing key field | `key-field-unknown` | `labelKey: "…"`, `descriptionKey: "…"` etc. names a key missing from a catalog (empty-string reset sentinels skipped) | yes, never baselined |
| hardcoded Chinese | `hardcoded-zh` | any CJK ideograph (`U+3400–U+4DBF`, `U+4E00–U+9FFF`) in a string/template literal or a raw JSX text node in product source | yes, baselined (only exemption-able rule) |
| hardcoded English | `hardcoded-en` | natural-language English in a text position (below) | yes, baselined (only exemption-able rule) |
| marker without reason | `exemption-without-reason` | `i18n-lint-ignore` / `i18n-lint-dynamic-key` with no text after it | yes |
| allowlist entry invalid | `allowlist-entry-without-reason` / `allowlist-entry-invalid` | allowlist entry missing `reason`, bad regex, unknown rule | yes |

**Exemption scope.** Inline `i18n-lint-ignore` markers and allowlist entries
apply only to `hardcoded-zh` / `hardcoded-en` findings (and the non-failing
`catalog-identical` warning). Catalog parity (`catalog-missing-in-*`,
`catalog-duplicate`, `catalog-empty`, `catalog-placeholder`), `unknown-key`,
`key-field-unknown` and marker errors are NEVER exemptable and NEVER baselined;
an allowlist entry naming any other rule is rejected as
`allowlist-entry-invalid`.

### `hardcoded-en` text positions and structural exclusions

Text positions: JSX text nodes; JSX props and object fields in `TEXT_PROPS`
(`label`, `title`, `description`, `placeholder`, `accessibilityLabel`,
`ariaLabel`, `hint`, `error`, `closeLabel`, `confirmLabel`, `cancelLabel`,
`message`, `subtitle`, `caption`, `tooltip`, `alt`, `detail`, `summary`,
`emptyTitle`, `emptyBody`, `heading`, `actionLabel`, `emptyLabel`, `notice`,
`body`, `helper`, `helperText`, `errorText`, `okLabel`, `emptyMessage`,
`emptyDescription`, `question`, `prompt`, `note`, `keyHint`,
`searchPlaceholder`, `primaryLabel`, `terminalLabel`, `text`, `content`,
`fullLabel`, `shortLabel`, `tinyLabel`, `rowLabel`, `valueLabel`,
`headerTitle`, `dialogTitle`, `toast`); literals in JSX child expressions
(`{cond ? "…" : "…"}`); string arguments of `flash`, `toast`, `notify`,
`copyText`, `announce`, `showToast`, `setNotice`; string literals inside a
label-shaped declaration/function (`*_LABEL`, `*Label`, `*_TEXT`, `*Text`,
`*_MESSAGE`, `*_TITLE`, `*Copy`, `*Hint`, `*Note`, `*Subtitle`,
`*Description`, `*Placeholder`, `*Reason`, `*Prompt`, `*Words`, `*Caption`).

A literal is natural-language-like when it has: ≥2 words with a lowercase
letter (e.g. `Save changes`, `Provider ID`, `k tokens`, `Don't click here`,
`Save changes (optional)`, `Sign in (SSO)` — words may be parenthesized or
carry an internal contraction apostrophe; a parenthesized bare numeric count
like `(3 of 5)` is not a word), sentence punctuation (`. ! ? , ; :`), a
contraction (`Don't`), or a capitalized word (`Slack`, `Keel`). Structural tokens
are not copy: identifiers (camelCase, snake_case, kebab-case, `SCREAMING_CASE`,
single lowercase word), dotted translation keys and key fragments (`board.`),
URLs/paths/MIME types, `%{name}` / `%s` placeholders, CSS values
(`inset 0 1px …`, `rgba(…)`), SVG path data (icon glyphs), JSON/config sample
payloads, `testID` and style values. Markdown/HTML/JSON/config/code snippets in
a text position are recorded as **structural exemptions** (counted, printed;
none currently survive `naturalEnglish`, e.g. the JSON `placeholder` payloads in
`settings.tsx` are filtered by the JSON-payload rule). `console.*` log messages
in either language are structural exemptions too — all 5 current structural
exemptions are console logs (`data/store.ts:1350/1391/1468/1496`,
`surfaces/mcp-app/view.tsx:415`).

### `hardcoded-zh` scope

Every CJK literal outside catalogs and console logs is flagged, regardless of
container. This is deliberately broader than the English rule: a Chinese string
in a data helper or a function call is exactly as zh-only as a literal prop, and
a narrow prop-only scan missed dozens of them (the first probe found only 2760
prop-ish literals while the full lexical scan finds 2895 after excluding
punctuation-only separators). Punctuation-only literals (`join("、")`, the
closing-punctuation wrap table in `ui/text.ts`) are excluded: CJK punctuation
alone is a split/join separator, not copy.

## §D1 Scan surface

Included: `web/src/**` and `web/App.tsx` (`.ts`/`.tsx`) — 262 files scanned.
Excluded: tests/specs/harnesses/fixtures/evidence/preview hosts (the same
`isProductSurface` predicate as `scripts/ui-doctrine-lint.mjs`),
`web/src/ui/kit/test/**` (kit test-support data), `*-test-helpers.ts` (test
selector strings), vendored `web/src/open-intelligent/ui/**`, all of `web/kit/**`
and `packages/**` (the standalone gallery app / core package are not the product
web client). `web/src/open-intelligent/catalog/**` IS scanned but allowlisted
for both hardcoded rules (§D2).

## §D2 Exemptions

1. Inline: `// i18n-lint-ignore <reason>` on the line or the line above
   exempts every finding on that line; `// i18n-lint-dynamic-key <reason>`
   marks a dynamic `t()` call. A marker without a reason is
   `exemption-without-reason` and the finding stays.
2. `scripts/i18n-allowlist.json` entries `{file, rule, match?, key?, reason}`.
   `file` may be a path or directory glob; `match` is a regex over the literal
   text. Every exemption is counted and printed (`allowlist N`) and appears in
   `--json`.
3. Current allowlist:
   - `web/src/open-intelligent/catalog/**` with two explicit rules —
     `hardcoded-zh` (69) and `hardcoded-en` (452) — 521 matches total: the
     built-in Open Intelligent component catalogue demo route renders upstream
     demo copy and sample data verbatim in both languages by section; it is a
     documented component showcase, not localized product chrome. Recorded
     residual. Wildcard rules are rejected by the loader as
     `allowlist-entry-invalid` (only `hardcoded-zh` / `hardcoded-en` /
     `catalog-identical` are exemptable), so parity/unknown-key findings in that
     directory still fail.
   - brand/product names: `Slack` / `Linear` / `Chat SDK` (`data/board.ts`),
     `Keel` (`desktop/shell.ts`, `surfaces/realtime/components/transcript-row.tsx`),
     `Open Intelligent` / `Stat` (`plugins/chunks/open-intelligent-render.tsx`) —
     7 matches, identical in both languages.
4. Structural exemptions: `console.*` messages only — 5 total,
   `data/store.ts:1350/1391/1468/1496` and `surfaces/mcp-app/view.tsx:415` —
   counted in `structural 5`. JSON placeholder payloads in `screens/settings.tsx`
   are filtered by the naturalEnglish JSON-payload exclusion and are not
   counted as exemptions.
5. Dynamic `t()` calls: 47 skipped, 0 marked; they are counted, printed and in
   `--json` `dynamicCalls`. This includes the `tCount` declaration at
   `web/src/ui/locale.ts:106` (its `tCount(key, oneKey, …)` signature is not a
   call with literal keys). Removing any by using literal keys or adding
   `i18n-lint-dynamic-key` markers shrinks this list.

## §D3 Baseline ratchet

`scripts/i18n-baseline.json` holds `entries: [[fingerprint, detail], …]`,
`maxViolations: 2911`, `counts.byRule`, `scannedFiles: 262`, date-only
`generatedAt`. `fingerprint = rule|file|sha1(normalized detail)[0..12]`;
identical details in one file get `-2`, `-3`… in source order. Moving code to
another line keeps the entry; a new literal is `fresh` and fails exit 1;
`--update-baseline` rewrites the file, prints `+`/`-`, and sets
`maxViolations = entries.length`. `loadBaseline` fails closed (exit 2) when
`maxViolations` is missing, non-integer, or differs from `entries.length`;
`--max-violations N` refuses to raise above `maxViolations` (exit 2) and can
only assert a tighter bound (exit 1 when current > N). When `--web <dir>` is
given without `--baseline`/`--allowlist`, both default to
`<dir>/../scripts/i18n-baseline.json` and `<dir>/../scripts/i18n-allowlist.json`
(so scanning another checkout never reads or rewrites this repo's baseline). Structural findings
(catalog parity, unknown keys, marker errors) are never baselined:
`--update-baseline` writes the hardcoded entries and still exits 1 when any
structural finding exists.

## 2. Baseline inventory (2026-12-28, `origin/main` @ `e31f57613`)

`node scripts/i18n-lint.mjs --web web` →
`keys 3218 (en 3218, zh-CN 3218), scanned 262 files, violations 2911
(baseline 2911, fresh 0, resolved 0, structural 0), warnings 15, exemptions:
inline 0, allowlist 528, dynamic t() skipped 47 (marked 0), structural 5`.

- **hardcoded-zh: 2895** (after allowlist; pre-allowlist hardcoded-zh is 2964 =
  2895 baseline + 69 allowlisted in the Open Intelligent catalogue, with 50
  punctuation-only separators already excluded at the scanner level). Top files
  by baselined count: `screens/settings.tsx` 516 (511 zh + 5 en),
  `books/run.tsx` 179 (178 zh + 1 en), `data/bots.ts` 170,
  `surfaces/image/index.tsx` 123 (121 zh + 2 en), `data/permission-catalog.ts`
  111 (110 zh + 1 en), `data/store.ts` 110, `screens/settings-checkpoints.tsx`
  107, `screens/settings-skills.tsx` 103, `surfaces/speech/index.tsx` 92,
  `screens/settings-storage.tsx` 79, `screens/work-navigation.tsx` 79 (74 zh +
  5 en), `surfaces/realtime/index.tsx` 74,
  `screens/books/task-panel.tsx` 60, `data/provider-presets.ts` 45,
  `data/storage-admin.ts` 45, `screens/session-list.tsx` 45,
  `plugins/validation.ts` 44, `screens/books/bots.tsx` 42,
  `plugins/slots.tsx` 40, `data/tasks.ts` 38,
  `surfaces/realtime/components/status-strip.tsx` 36, `data/model-availability.ts`
  35, `plugins/chunks/oar-run.tsx` 35, `screens/share-dialog.tsx` 35 and more
  (105 files total).
  Representative samples: `data/bots.ts:220 "运行中"`, `screens/settings.tsx:876
  title="通用"`, `data/permission-catalog.ts:219 "会话"` (domain table),
  `ui/run-state.ts:20-28` `runStateLabel` table, `ui/session-title.ts:18
  "新会话"`, `ui/text.ts:55 "… 仍在输入"`, `screens/settings-storage.tsx:507`
  TOML copy, `data/provider-presets.ts:72` preset titles/notes.
- **hardcoded-en: 16** (after allowlist; pre-allowlist 475 = 16 baseline + 452
  allowlisted in the catalogue + 7 brand allowlist matches):
  `data/mcp-apps.ts:310 "MCP app request failed"`,
  `data/permission-catalog.ts:221` label `"Bot"`, `screens/books/run.tsx:138
  "k tokens"`, `screens/cli-capability.tsx:58 "Bot"`, `screens/settings.tsx:2210
  accessibilityLabel "Provider"`, `:2796/:2803/:4501/:4508 "Provider ID"`,
  `screens/work-navigation.tsx:785/786/789/797/1703 "Bot"`,
  `surfaces/image/index.tsx:195/969 "Provider"`.
- Pre-allowlist totals: 3439 findings = 2964 `hardcoded-zh` + 475 `hardcoded-en`
  (the raw scanner run with an empty allowlist prints
  `violations 3439 … fresh 528`; the 528 are 521 catalogue + 7 brand matches).
- **catalog-identical warnings: 15** — brand/product names identical in both
  catalogs (`English`, `Logo`, `ID`, `Sandbox`, `Bot`, `Bash Sandbox…`,
  `Provider`, `OpenAI Responses`, `Anthropic Messages`, `PNG`, `Sandbox` CLI
  sample, etc.). None fails; a reviewer may allowlist deliberate cases.
- Catalog key parity: 3218 keys each, 0 missing in either direction, 0
  duplicates, 0 empty values, 0 placeholder mismatches.
- `t()` literal keys: all 3,560 literal calls resolve; 47 dynamic calls skipped
  (listed).
- The Open Intelligent catalogue allowlist account for 521 of the 528 allowlist
  matches (69 zh + 452 en).

### `--web` default baseline and allowlist

When `--web <dir>` is passed without `--baseline` / `--allowlist`, the gate
derives them from the scanned tree: `<dir>/../scripts/i18n-baseline.json` and
`<dir>/../scripts/i18n-allowlist.json` (with the default `--web` this is the
repo's own `scripts/`). A scan of another checkout therefore never reads or
rewrites this repository's baseline; `--baseline`/`--allowlist` still override.

### Representative residual (follow-up slices, not this PR)

The 2911 hits are a real backlog; fixing them is deliberately out of scope here
(the Owner asked for the lint + baseline, not a mass translation). Suggested
order: (1) `permission-catalog.ts` `displayName` / `DOMAIN_ORDER` / `run-state.ts`
tables already have localized `capabilityLabel`/`domainLabel`/`runStateText`
siblings — dead literal tables can be deleted; (2) `provider-presets.ts`
`note`/`title`/`hint` (45); (3) settings/skills/storage/checkpoints Chinese copy
(>800); (4) `data/bots.ts` and `books/run.tsx`; (5) the 16 English stragglers
(`Provider ID`, `Bot`, `Provider`, `k tokens`).
