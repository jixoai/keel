# Design: keel-ui-doctrine-gate

> Issue #609. PR base `origin/main` @ `fa8cca5db` (branch parent/head base
> `c903cb240`); fde2e truth @ `8def71331`.
> The inventory (§2) is generated from `node scripts/ui-doctrine-lint.mjs --web web
> --json` / `scripts/ui-doctrine-baseline.json`, not hand-counted.

## 1. Rule adaptation (fde2e 10 → Keel 11)

Keel's product UI is NSH + Solid Glass React: inline `style` objects with
`color.*`/`space.*`/`typeScale.*` tokens, string icon names (`icon="sparkles"`),
`font.mono` instead of `font-mono`, no Tailwind class names. fde2e's
class-based regexes (e.g. `className="uppercase"`, `animate-ping`,
`border-l-<color>`) have no Keel call site; the same doctrine rules are
rewritten against Keel's syntax:

| fde2e rule | Keel rule | Keel form checked |
|---|---|---|
| `no-sparkles-icon` | `no-sparkles-icon` | `icon`/`name` `: "sparkles"` or template `` {`sparkles`} ``, `icon="sparkles"`, `<Sparkles/>`, wand names |
| `no-flashing-dot` | `no-flashing-dot` | `animationName: "pulse"/"bounce"/"ping"` on a style object whose `width`/`height` are equal and whose `borderRadius` is half / `pill` / `50%` (a pulsing rounded rect or the streaming caret is not a dot) |
| `no-colored-left-border` | `no-colored-left-border` | inline `borderLeftColor` with a non-neutral `color.*` token or raw colour, or the RN shorthand `borderLeftWidth` + `borderColor` in one style object (hairlines `color.border`/`headerBorder`/`sidebarBorder`/`popoverEdge`/`fieldEdge`/`glass*` pass); CSS `border-left` colour; `transparent` passes |
| `no-zero-padded-number` | `no-zero-padded-number` | `num="01"`, `num="04 / 02"`, `` num={`03 / …`} ``, JSX text `>01<`, locale values `NN / …` |
| `no-eyebrow-uppercase` | `no-eyebrow-uppercase` | `textTransform: "uppercase"`, CSS `text-transform: uppercase` |
| `no-middot-separator` | `no-middot-separator` | JS string / nested / multiline template literals with ` · ` or ` | `, raw JSX text incl. expression joins (`{a} · {b}`, `{a} · text`, standalone `·` Text) and locale JSON values |
| `no-mono-in-menu-item` | `no-mono-in-menu-item` | `fontFamily: font.mono` inside a `<MenuItem>`/`<DropdownMenuItem>`/`<ListboxItem>`/`<SelectItem>`/`<CommandItem>`/`<ContextMenuItem>`/`<MenuAction>` JSX row |
| `no-generic-submit-button` | `no-generic-submit-button` | `<Button>` `label`/children literal/template `提交/确定/确认/Submit/OK/Confirm`, or `t("key")` resolving to one in the bundled locales |
| `no-selected-weight-change` | `no-selected-weight-change` | `fontWeight: <cond with active/selected/current/chosen> ? …` or a selected-state `{ … fontWeight: … }` branch |
| `no-decorative-gradient` (doctrine §2 glow/gradient) | `no-decorative-gradient` | `backgroundImage: …gradient(…)` except a scroll-fade mask (`pointerEvents: "none"` + fully transparent stop) and the Solid Glass material token module |
| `no-nested-modal` | `no-nested-modal` | a modal element (Dialog/AlertDialog/Sheet/Drawer/Modal/ConfirmDialog) with any modal ancestor in the parsed JSX tree (not a lexical stack: a modal in a `footer` prop is a child) |

Two fde2e rules have no static Keel form and are documented, not invented:

- **`no-multiple-primary-buttons`** — Keel puts mutually exclusive form stages
  under `<If when={stage() === …}>` (login), and `open-intelligent/catalog` is a
  component-demo page with every variant shown at once. A lexical sibling check
  flagged 7 false positives (`login.tsx:277/341/396`, catalog demos, two
  dialogs' mutually-exclusive `created() ?`/`done() ?` footers). The judgement
  stays in `ui-experience-gate` / visual review (design.md §D2).
- **`no-mono-in-menu-item` data arrays** — Solid Glass `items: MenuAction[]`
  rows carry no font slot (`dropdown-menu.tsx` / `command.tsx` map `icon` only),
  so mono cannot be passed through the data API; the JSX row form is checked.

`no-middot-separator` reads visible text, not code: a string scanner with
`${}` nesting reads nested/multiline templates whole and records their static
text segments (a nested literal inside an expression is its own literal); the
same pass blanks strings/templates/regex/comments into a mask, and any raw `·`
left outside them is JSX text (`{a} · {b}`, `待审批 · {n}`, `<Text>·</Text>`) —
one finding per line. A bare `|` machine join (`a|b`, `a|b|c` key encoding, a
template `${x}|${y}`) is not a join; a glued name (`Alpha·Beta`, `path·with`)
is not a join; a TOML/config snippet's comment (`profile = "cluster" # single
| cluster`) is exempt. The first rule revision missed JSX-expression joins,
standalone `·` Text and multiline/nested templates; that is why the baseline
increased from 546 to 587 (+49 added, -8 removed, net +41; see §D3).

## §D1 Scan surface (and why each exclusion)

- **Included**: `web/src/**` + `web/kit/**` `.tsx`/`.ts`/`.css`, `web/App.tsx`,
  and the two bundled product locale files `web/locales/{zh-CN,en}.json`.
  The scanner reports `scannedFiles: 264` (262 TS/TSX + 2 locales).
- **Excluded** (predicate `isProductSurface`):
  - tests/specs/fixtures: `*.test.*`, `*.spec.*`, `*.fixture.*`, `*.harness.*`,
    `harness.tsx` / `harness-*.tsx`, `*Harness.tsx`, `-harness.tsx`,
    `fixtures/**`, `web/src/data/fixture*.ts`, `*-fixture.ts` — not shipped.
  - evidence/preview hosts: `web/Evidence*.tsx`, `web/evidence-*.tsx`,
    `web/evidence/**`, `web/evidence-nav/**`, `web/BoardStates.tsx`,
    `web/preview-app.tsx`, `web/realtime-harness.tsx`, `web/speech-harness.tsx`,
    and `web/src/screens/evidence-chrome.ts` (harness-only seed, imported only by
    `.harness.tsx` roots; "Not part of a product launch") — screenshot roots only.
  - `web/kit/preview/**`, `web/kit/ComponentsPreview.tsx`, `web/kit/App.tsx`,
    `web/kit/*.generated.*` — the review canvas/preview harness, not product
    chrome. `web/kit/KitGallery.tsx` and `web/kit/kit-manifest.tsx` **are**
    included: the gallery is the kit's door and its labels are the kit's own
    copy.
  - `web/src/open-intelligent/ui/**` — **vendored upstream** library
    (`open-intelligent-nsh`, pinned `c728eba`, MIT, recorded in
    `UPSTREAM.md`), consumed as-is per keel#528; a Keel-side edit would be
    overwritten by the next re-vendor. Residuals found there are recorded below
    rather than gated.
  - `node_modules`, `.git`, `.nsh`, `dist`, `test`, `tests`, `__tests__`,
    hidden dirs.

**Classification of `web/src/open-intelligent/`**: the directory is one
built-in plugin (`keel.open-intelligent`, registered in
`web/src/plugins/open-intelligent.ts` and `web/src/plugins/index.ts`, bundled in
`web/src/plugins/bundled.ts`) with two halves:
- `ui/**` = vendored upstream library source (excluded, above);
- `catalog/**` = Keel-owned product route (`keel-ui.route` chunk rendered at the
  Plugins screen, with a TUI reduced view) — **product surface**, scanned. It
  is not a separate experimental page: it is reachable from the product's
  Plugins route and ships in every web/native/TUI build. Its 15 middot hits,
  3 sparkles hits, 1 gradient and 1 selected-weight hit below are therefore
  real product-UI violations (not demo-only noise); the sparkles/gradient sit in
  the catalog's header/brand tile, which is a catalog page, not the Keel brand.

## §D2 Exemptions

1. **Structural scroll-fade mask** (`model-picker.tsx:625`): `pointerEvents:
   "none"` + `linear-gradient(to top, alpha(popover, 1), alpha(popover, 0))` —
   the doctrine's §2 exemption explicitly allows scroll-fade masks. Detection is
   structural (not a file allowlist); reported as an exemption, not a finding.
2. **Solid Glass shell material** (`web/src/ui/kit/layout/materials.ts:172`,
   `linear-gradient(180deg, sidebar 0%, popover 100%)`): the shell material token
   source, allowlisted with reason (doctrine §2: Solid Glass material and
   transparent-window light/shade are not decorative gradients).
3. **Provider display names** (`web/src/data/provider-presets.ts:157/187`,
   `provider-logos.ts:95/103`: `Moonshot · Kimi`, `Zhipu · GLM`): a proper brand
   name containing `·`, not a UI separator; file+rule+match allowlisted.
4. **DAG edge stroke** (`web/src/screens/books/run.tsx:779`, run topology
   diagram): `borderLeftWidth` + `borderStyle: "dashed"` + `borderColor: ink()`
   is the vertical connector between run nodes; the colour encodes the edge
   kind (danger refused / muted invoke / border default), not a card accent bar.
   File+rule+match (`ink()`) allowlisted with that reason.
5. **Config-snippet comment** (`web/src/data/storage-admin.ts:509`, TOML
   `'profile = "cluster" # single | cluster'`): the `|` is a comment note in a
   copyable config literal, not a UI label join. Exempt in the literal scanner
   by the config-comment shape (`key = value ... # ... | ...`); removed from the
   baseline.
6. **Neutral left border** (`color.border` hairlines) passes `no-colored-left-border`;
   only non-neutral tokens (`color.primary`, `color.foreground` as an active
   accent, raw colours) fail — including the old RN shorthand
   `borderLeftWidth` + `borderStyle` + `borderColor` inside one style object.
   The two baseline hits are `books/records.tsx:608` (`3px color.primary`
   selected-row accent) and `books/common.tsx:562` (2px
   `active() ? color.foreground : "transparent"` row accent).
7. **Row inline marker** `ui-doctrine: allow-<rule> <reason>` (line or line
   above) exempts a single finding; a marker without a reason is its own
   `exemption-without-reason` failure. Same contract as `ui-alignment`.

## §D3 Baseline ratchet

`scripts/ui-doctrine-baseline.json` lists `{file, rule, fingerprint, line,
message}` for the current 587 hits. `fingerprint = rule|file|sha1(normalized
detail)[0..12]` — **no line number**, so moving/rewrapping code keeps the entry;
identical details in one file get a `-2`, `-3`… ordinal suffix in source order
so two identical hits (`messages.tsx` approval submit at 1502 and 2075) still
count as two entries. `ratchet()` is pure: existing keys pass, a new key is
`fresh` (exit 1), a missing baseline key is `resolved` (informational;
`--update-baseline` shrinks the baseline and prints `+/-`). The self-test runs
a negative ratchet case (baseline `{A}` vs current `{A,B}` → `B` fresh; same
fingerprint on another line → not fresh; baseline entry removed → resolved).

Second revision (P2/P3), after rebasing on `fa8cca5db` (#611/#612 landed):
the extended `no-middot-separator` raised the middot baseline from 493 to 534
lines (total 546 → **587**; net +41): **+49 added, -8 removed** (multiset by
detail): 44 new `file:line` findings across 20 files (43 product, 1 oi catalog
`sections-files.tsx:188`), 5 existing lines whose detail changed to the full
JSX text (`catalog/screen.tsx:179`, `catalog/section-layout.tsx:181`,
`oar-run.tsx:210/455`, `cli-capability.tsx:106`), and 8 old detail strings
removed (3 truly gone lines: the TOML snippet `storage-admin.ts:509` and the
two doc-comment examples `wire.ts:318/369`, now read as comments, not strings).
`kit-manifest.tsx:580/606` describe the same two middot hits as `:625/663` on
`c903cb240` (#611 moved the manifest lines). Added files:
`books/accounts.tsx` (8), `books/run.tsx` (6), `settings.tsx` (6),
`books/task-panel.tsx` (4), `books/groups.tsx` (3), `books/teams.tsx` (2),
`work-navigation.tsx` (2), and 13 single-line files. The scan is 264 files
(`evidence-chrome.ts` excluded); #611 had already dropped `KitGallery.tsx`'s
old `inventory-only · …` note.

## 2. Inventory (derived from the scanner; exact baseline counts)

Scan: `node scripts/ui-doctrine-lint.mjs --web web` → `scanned 264`, baseline
**587**, fresh **0**, exemptions **7** (2 fade/material + 4 brand names + 1 DAG
edge; the TOML snippet is a scanner-level exemption, not a finding).
`--self-test` PASS.

### 2.1 Counts by rule

| rule | total | locale | product | kit gallery | oi catalog | classification |
|---|---:|---:|---:|---:|---:|---|
| `no-middot-separator` | 534 | 298 | 205 | 16 | 15 | true violations; mostly copy/data composition + JSX expression joins |
| `no-zero-padded-number` | 39 | 18 | 21 | — | — | true violations (numbered sections/kickers) |
| `no-generic-submit-button` | 3 | — | 2 | 1 | — | true violations (generic approval submit ×2, kit demo) |
| `no-sparkles-icon` | 3 | — | — | — | 3 | true violations (catalog header/brand/demo data) |
| `no-flashing-dot` | 2 | — | 2 | — | — | true violations (pulsing status dots; judge P1 vs intent, §2.4) |
| `no-selected-weight-change` | 2 | — | 1 | — | 1 | true violations |
| `no-colored-left-border` | 2 | — | 2 | — | — | true violations (records selected row; books section row) |
| `no-eyebrow-uppercase` | 1 | — | 1 | — | — | true violation (`plugins/slots.tsx:320` sidebar slot header) |
| `no-decorative-gradient` | 1 | — | — | — | 1 | true violation (catalog brand tile) |
| `no-mono-in-menu-item` | 0 | — | — | — | — | no current hit (rule kept with self-test fixture) |

Exemptions (not counted): `model-picker.tsx:625` scroll fade (legit),
`materials.ts:172` SG shell material (legit), `provider-presets.ts:157/187` +
`provider-logos.ts:95/103` brand names (legit), `books/run.tsx:779` DAG edge
stroke (legit); `storage-admin.ts:509` TOML snippet is exempt at the literal
scanner and not a finding.

### 2.2 True violations — evidence

**`no-middot-separator` (534; 60 files)** — the dominant pattern, in two
families:
- *Locale copy (298: zh-CN 148, en 150)* — visible labels join words with ` · `:
  `web/locales/zh-CN.json:1983` `正在思考 · %{line}`, `:1985` `思考 · 持续了
  %{seconds} 秒`, `:1986` `思考 · 持续了几秒`, `:213` `身份 · 账号`, `:454`
  `04 / 身份 · 账号`, `:1942` `输入 %{input} · 输出 %{output}`, `:608` etc. The
  issue's cited `messages.tsx:274/277/376` anchors are stale against current
  main: those lines are no longer the `·` joins; the text now lives in locale
  keys (`conversation.thinking.running/settled/unknown`), which have existed
  since `8693a066a` (2026-12-18, before the issue's `358424064` measurement
  commit), and `messages.tsx` now has 4 remaining hits (`:368` `formatArgs`
  join, `:418` tool duration, `:602`, `:605` run summary) plus the locale keys.
- *Product TS/TSX (205, 53 files)* — `settings.tsx` 24 (e.g. `:1248`
  `{transport()} · 租户 本部署`, `:1390/1395` capability/price/unit fact
  pieces, `:2198` `${protocol} · ${provider.baseUrl}`, `:4147`
  `第 ${index()} / 4 步 · ${label()}`, `:4870` `模型参数 · ${modelId()}`),
  `books/run.tsx` 17 (`:213` `运行 · …`, `:382` `团队 · 运行`, `:394`
  `{shortSpan(…)} · {formatRunDuration(…)} · {tokensText(…)}`, `:1002`
  `使命 · 队长 …`, `:1496` `{edgeLabel(node())} · {node().name}`),
  `data/bots.ts` 16 (e.g. `:235` `depth 0 · 主`), `books/accounts.tsx` 11
  (`:189/519/570` `{row().username} · {accountKindLabel(…)}`, `:854/858`
  standalone `<Text>·</Text>`, `:939` model kind · model id, `:1392/1491`
  key prefix · date/name), `books/bots.tsx` 10, `plugins.tsx` 9,
  `plugins/chunks/oar-run.tsx` 8, `books/task-panel.tsx` 7, `sandbox-tree.tsx`
  6, `data/model-catalog.ts` 5 (`:442` `${output} · ${priceSummary(…)}`),
  `data/wire.ts` 5 (`:324` `${id} · ${reasoningLabel(…)}`),
  `work-navigation.tsx` 5, `ui/run-state.ts:76/79` (`排队中 · 第 N 位`),
  `ui/session-title.ts:20` (`新会话 · ${time}`), `system-bar.tsx:132`
  (`待审批 · {pendingApprovals().length}`), `session-status-pane.tsx:221`
  (`{deliverableSize(…)} · {shortDeliverableHash(…)} · {matchLabel()}`),
  `settings-devices.tsx:494` (`{props.title} · {props.count}`),
  `data/store.ts:2393` (`配置版本 ${saved.revision} · 可执行 Provider … · 可选
  模型 …`), `surfaces/realtime/components/live-waveform.tsx:34`, etc.
- *Kit gallery (16)*: `web/kit/kit-manifest.tsx:57-62` (`C1 · 基础件` …),
  `:86` (`3 个工作项 · 2 个待确认`), `:271` (`上一项 · 下一项`), `:580/606`
  (`本地推理已启用 · 2 个任务运行中`), `KitGallery.tsx:195/313/354/418/419/427`
  status lines (at base `fa8cca5db`; #611 moved the manifest lines).
- *Open Intelligent catalog (15)*: `catalog/screen.tsx:179/182/197/199/416`
  (`内置 · 默认启用`, `NSH 0.8 · MIT · 0ab5d27`), `section-layout.tsx:181`
  (`Production · main · three replicas…`), `sections-files.tsx:188`
  (`{files().length} / 5 files · {formatFileSize(…)} total`),
  `sections-foundations.tsx:17` etc.

**`no-zero-padded-number` (39)** — `books/accounts.tsx:101-105`,
`books/bots.tsx:136-140`, `books/teams.tsx:119-122/653`, `books/run.tsx:226-229`,
`books/groups.tsx:648/1248` (`num="04 / 02"` and `num="04 / 03"`), plus the matching
locale kickers `zh-CN/en.json:454/602/851/1368-1371/2394/3025` (`04 / 身份 ·
账号`, `02 / 任务 · 队列`, …). Rendered by `books/common.tsx:342` (`BandHead
num`) and `:565` (section-row `item().num`). The zero-pad is a deliberate
Editorial-Workshop device; the doctrine now bans it — a repair slice must
change the table + kickers together.

**`no-generic-submit-button` (3)** — `screens/messages.tsx:1502` and `:2075`
(`t("approval.submit")` = `提交` / `Submit`, the approval answer submit: a
generic label, could read `提交审批回答`/`记录审批答案`), and
`web/kit/kit-manifest.tsx:527` (`<Button label="确认" />` in the Card demo).
Note `approval.submitA11y` already says `提交审批回答` — the visible label is
the gap.

**`no-sparkles-icon` (3)** — `open-intelligent/catalog/inventory.ts:51`
(`icon: "sparkles"` for the Foundations section), `catalog/screen.tsx:119`
(the catalog rail's 28px brand tile), `catalog/sections-menus.tsx:90`
(Listbox demo option `basil`). The issue also cited
`open-intelligent/ui/icons.tsx:112` and `ui/media.tsx:90` — those are in the
**vendored upstream** tree (excluded per §D1; upstream residual, not a Keel
edit).

**`no-decorative-gradient` (1)** — `open-intelligent/catalog/screen.tsx:112`
(the same catalog rail brand tile: `linear-gradient(140deg, brand, chart3)`);
exempt `model-picker.tsx:625` fade is the issue's `model-picker.tsx:633`
(pre-shift). `materials.ts:172` is the SG material allowlist.

**`no-selected-weight-change` (2)** — `screens/settings-frame.tsx:384`
(`fontWeight: activeSection() === section().id ? weight.semibold :
weight.regular` in the section tabs; the selected fill already reads
`glassState()`), `open-intelligent/catalog/screen.tsx:163` (`selected() ?
weight.medium : weight.regular` in the catalog rail). Both keep selected space
via color/fill; the weight jump is the violation.

**`no-colored-left-border` (2)** — `books/records.tsx:608` selected row
`borderLeftWidth: 3, borderLeftColor: color.primary`; `books/common.tsx:562`
section row `borderLeftWidth: 2, borderLeftColor: active() ? color.foreground :
"transparent"`. Both are selected-row accents (doctrine §2 bans coloured left
borders).

**`no-eyebrow-uppercase` (1)** — `plugins/slots.tsx:320`
`textTransform: "uppercase"` on the plugin sidebar slot header. The issue's
cited anchor `web/src/ui/kit/layout/settings-shell.tsx:240` is stale against
current main: that file is already absent at current main (and at the issue's
`358424064` measurement commit); no uppercase remains anywhere else in the
scanned tree.

**`no-flashing-dot` (2)** — `ui/primitives.tsx:98` (`StatusDot`,
`tone === "running"/"brand"/"warning"` → `animationName: "pulse"` on a circle)
and `surfaces/realtime/components/status-strip.tsx:157` (`PhaseDot`,
`live() ? "pulse" : "none"`). Both are the "running" indicator; see §2.3
(judgement) — the static rule flags them, the doctrine bans flashing dots in
product UI, so they are listed as true violations but the repair decision
(steady dot vs reduced-motion-only pulse) belongs to the slice that owns chat
surfaces (#604).

### 2.3 Legitimate exemptions (judged)

| site | pattern | verdict |
|---|---|---|
| `screens/model-picker.tsx:625` | `linear-gradient(to top, popover 1→0)` + `pointerEvents: "none"` | **exempt**: scroll-fade mask (doctrine §2 allows scroll fade; matches issue's `:633`) |
| `ui/kit/layout/materials.ts:172` | `linear-gradient(180deg, sidebar→popover)` | **exempt**: Solid Glass shell material token (doctrine §2 material exception) |
| `data/provider-presets.ts:157/187`, `provider-logos.ts:95/103` | `Moonshot · Kimi`, `Zhipu · GLM` | **exempt**: provider proper names, not UI separators |
| `ui/kit/components/*` (sg re-exports) | sg faces / Solid Glass materials | **exempt**: consumed as-is per keel#528; not scanned for paint |
| `books/run.tsx:779` | `borderLeftWidth` + `borderColor: ink()` DAG connector | **exempt**: topology edge stroke whose colour encodes edge kind, not a card accent |
| `data/storage-admin.ts:509` | TOML `profile = "cluster" # single \| cluster` | **exempt**: config-comment note in copyable literal, not a UI join |
| `open-intelligent/ui/**` | 5 middot lines: `cropper.tsx:819`, `files.tsx:495,496`, `preferences.tsx:188,270` (no other file) + upstream `sparkles` (`icons.tsx:112`, `media.tsx:90`) | **exempt**: vendored upstream pinned c728eba, kept as-is; record upstream or patch upstream, do not edit Keel's copy |

### 2.4 Repair-slice recommendation (follow-ups; NOT in this PR)

High value, low risk, grouped so one slice can fix table + locales together:
1. **Approval/committed copy (`no-generic-submit-button`)**: `messages.tsx`
   `approval.submit` visible label → concrete wording (`提交审批回答` /
   `Submit answer`); kit `kit-manifest.tsx:527` demo label → `创建卡片` or
   similar. Touches `web/locales` + `messages.tsx` (shared with #604 chat
   surface — sequence with #604 or do in #604's slice).
2. **Numbered kickers (`no-zero-padded-number`, 39)**: drop the `NN / ` prefix
   in `books/{accounts,bots,teams,run,groups}` data tables + the 9 locale
   kickers + `BandHead` `num`. A single editorial slice in `books` + locales.
   (Note: `books/common.tsx` is also the `no-colored-left-border` site — same
   slice can fix both.)
3. **Books selected-row accents (`no-colored-left-border`, 2)**:
   `records.tsx:608` and `books/common.tsx:562` — use fill/ink (already has
   `glassState`/`rowFill`) rather than a left border. Same slice as (2).
4. **Plugin sidebar slot header (`no-eyebrow-uppercase`, 1)**:
   `plugins/slots.tsx:320` remove `textTransform: "uppercase"` (and
   `letterSpacing` if it was only for the caps). Tiny standalone or with (2).
5. **Open Intelligent catalog brand tile** (`no-sparkles-icon` ×3,
   `no-decorative-gradient` ×1, `no-selected-weight-change` ×1): the catalog
   rail uses a sparkles tile + brand gradient and a weight-jumping selected
   row. Fixing it (a semantic icon, flat fill, selected fill instead of weight)
   cleans 5 hits; the catalog demo option `icon: "sparkles"` in
   `sections-menus.tsx:90` and `inventory.ts:51` are demo-data names too. Own
   catalog slice or `#602` shell-adjacent work (no overlap with the catalog
   content).
6. **Selected weight in settings tabs** (`settings-frame.tsx:384`): drop the
   `fontWeight` ternary; the tab's `glassState()` fill already marks selection.
   Can ride the settings polish slice.
7. **Middot separators (534)** — the largest by far, mostly `settings.tsx`
   (24), `books/run.tsx` (17), `data/bots.ts` (16), `books/accounts.tsx` (11),
   `books/bots.tsx` (10), `plugins.tsx` (9), locale copy (298). Not one slice: scope per surface (settings rows, run ledger,
   plugins facts, model catalog facts) and convert each `a · b` to a layout
   (columns / two-line label + value / separate facts) rather than a single
   mega-edit. Keep the baseline shrinking slice by slice with
   `--update-baseline`.
8. **Flashing/pulsing dots (2)** — `primitives.tsx:98` `StatusDot` and
   `status-strip.tsx:157` `PhaseDot`: decide in the #604 chat-surface migration
   (sg AI-Elements `StatusGlyph`/`DotLoader` likely replace them); if kept,
   make running a steady semantic dot and leave motion only under
   reduced-motion-off. Not trivially a crash, but a visible doctrine breach;
   listed for #604 / #602 alignment.
9. **Vendored `open-intelligent/ui/**` residuals** (5 middot lines:
   `cropper.tsx:819`, `files.tsx:495,496`, `preferences.tsx:188,270`; upstream
   `sparkles` in `icons.tsx:112` / `media.tsx:90`): upstream request or leave;
   no Keel edit (keel#528).

No P0/P1 crash-like bugs were found by this scan (the two flashing dots are
visual doctrine, not data loss/blocking; reported, not edited).

## 3. Gate behavior

- `node scripts/ui-doctrine-lint.mjs --self-test` — bad fixture: all 11 rules
  fire (3 generic buttons: literal + template + `t()`; 2 colored left borders:
  `borderLeftColor` + `borderColor` shorthand; 2 sparkles: name + template;
  JSX expression joins `{a} · {b}` / `{a} · text` + standalone `·` Text +
  multiline/nested templates), clean fixture 0 findings (glued `Alpha·Beta`,
  URL middots, neutral shorthand border, TOML comment literal, body-font menu
  row), a scroll-fade mask is reported exempt and not a finding, pulsing circle
  vs pulsing rect distinguish, nested Dialog hits once while sibling/conditional
  dialogs do not, a reasoned inline exemption passes and a reasonless one fails,
  ratchet negative case fails a new hit.
- `node scripts/ui-doctrine-lint.mjs --web web` — scan 264 files, compare to
  baseline; exit 0 when only baseline entries (587), exit 1 on any fresh hit
  (proved with a temp `web/src/screens/__doctrine_probe__/probe.tsx`:
  `probe exit=1`, `❌ web/src/screens/__doctrine_probe__/probe.tsx:2
  [no-eyebrow-uppercase] 全大写（眉标/标签）`; after removal `exit=0`).
- `node scripts/ui-doctrine-lint.mjs --update-baseline --web web` — prints each
  `+`/`-` entry and writes `scripts/ui-doctrine-baseline.json` (deterministic
  except `generatedAt`, which is date-only).
- `--json` — machine-readable `{scanned, counts, baseline, fresh, resolved,
  freshFindings, exemptions, findings}`; two runs byte-identical. The script
  sets `process.exitCode = main()` instead of `process.exit(main())`, so stdout
  drains fully through a pipe (`node … --json | jq` parses the complete
  147 KB+ document; before the fix a pipe truncated at the 131072-byte buffer).
- Deterministic ordering: findings sorted by `file|rule|fingerprint`, entries
  by file+source order for ordinal suffixes, exemptions by file:line.
- Node compatibility: no dependencies, ESM (`.mjs`), only `node:fs`,
  `node:path`, `node:crypto`, `node:process`, `node:url`; runs on Node 26 used
  by the `gates` job and on the local v26.15.1.
