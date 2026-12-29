# localization Specification

## Purpose
Define the app's localization foundation and the contract for the identity
surfaces this change touches.

## Requirements

### Requirement: The app loads English and Chinese translations

The app MUST provide `web/locales/en.json` and `web/locales/zh-CN.json` through
NSH's `locales/` mechanism and MUST use `t(key)` from `nsh/i18n` for displayed
text. Every key used by the touched identity, account, Bot, permission and
settings surfaces MUST exist in both files with the same `%{name}` parameters.

#### Scenario: both languages resolve
- **WHEN** the app is opened with `locale: "zh-CN"` or `locale: "en"`
- **THEN** every touched identity string resolves from the matching file
- **AND** a missing key is visible as `<locale>.<key>`, never silently blank

#### Scenario: fallback
- **WHEN** the requested locale has no translation for a key
- **THEN** NSH falls back through the shorter tags and then English
- **AND** the app does not crash or render an empty control

### Requirement: Locale defaults to the system and can be switched

The app MUST follow the user's preferred language by default. Settings → 外观
MUST offer system / 中文 / English; a choice MUST apply immediately through
`setLocale`, MUST persist under `keel:locale`, and MUST be restored at boot.
Choosing system MUST call `setLocale(null)`.

#### Scenario: system default
- **WHEN** no preference is stored
- **THEN** the app shows the first preferred language it has translations for
- **AND** an unsupported preferred language falls back to English

#### Scenario: switch and restart
- **WHEN** the reader chooses English
- **THEN** the touched identity surfaces render English without a reload
- **AND** the next launch restores English from storage

### Requirement: New strings are keyed, not hardcoded

Every new identity/account/Bot/permission string MUST be added as a translation
key in both locales. Untouched legacy screens MAY remain hardcoded for this
change, but the remaining migration MUST be documented in the change tasks so a
later change can finish it without re-discovering the gap.

#### Scenario: review a new string
- **WHEN** a new identity string is added
- **THEN** the same key exists in `en.json` and `zh-CN.json`
- **AND** the component calls `t` at render time, so a language switch updates it

#### Scenario: documented remainder
- **WHEN** the change closes
- **THEN** `tasks.md` lists the surfaces still hardcoded
- **AND** the list is honest about what this change did not migrate

### Requirement: 工作区与外壳文案双语一致

本次改动的外壳、工作列默认视图（Sessions/Bots/权限态等）、欢迎页、输入区、右侧状态栏事实文案、
`reasoningLabel` 与错误面文案 MUST 经 `t(key)` 渲染并在 `en`/`zh-CN` 同时存在同参数 key；
中文保持既有字面，英文完整。fixture 用户内容可保持原文；错误原因 MUST 走 locale 且不得
出现 `fixture` 等内部词。模型选择器对话框、对话正文/审批卡、Projects 深层与 Project 表单
留待 Slice 2/4，MUST 在 tasks.md 与 PR 列明。

#### Scenario: 英文环境工作区
- **WHEN** 以 `locale: "en"`（或英文系统）打开 `/?fixture=1`
- **THEN** NativeShell 工具条/标题/分组、完整 `labels`、一级导航、工作列头/模式/搜索/空态/欢迎页/输入面占位、右侧状态栏事实与模型思考档均为英文
- **AND** 除 fixture 用户内容外，无中文硬编码标签；错误面不含 `fixture` 内部词

#### Scenario: 中文环境不回归
- **WHEN** 以 `locale: "zh-CN"` 打开同一路由
- **THEN** 工作区关键文案保持既有中文字面（工作、新建、新建项目、搜索工作等）
- **AND** 切换语言后无需刷新即生效

#### Scenario: 390 顶栏不截断
- **WHEN** 390 宽度打开会话
- **THEN** NativeShell 手机工具条隐藏 `headerMeta`；桌面上下文按 `!isMobile()` 不进入「更多」sheet
- **AND** 标题/返回与最小关键动作按当前语言渲染，不出现被截断的会话标题单字

### Requirement: Localization catalog parity gate

`scripts/i18n-lint.mjs` MUST check `web/locales/en.json` and
`web/locales/zh-CN.json` for keys present in only one file
(`catalog-missing-in-en` / `catalog-missing-in-zh`), duplicate keys
(`catalog-duplicate`), empty values (`catalog-empty`), differing `%{name}`
placeholder sets (`catalog-placeholder`) and identical values (`catalog-identical`,
warning only). Catalog parity findings MUST NOT be baselined.

#### Scenario: a key removed from one catalog fails
- **WHEN** `common.cancel` exists in `zh-CN.json` but was deleted from `en.json`
- **THEN** `node scripts/i18n-lint.mjs --web web` prints
  `web/locales/zh-CN.json:2:3 [catalog-missing-in-en] key "common.cancel" exists
  in zh-CN.json but not en.json` and exits 1

#### Scenario: duplicate key is caught before JSON.parse hides it
- **WHEN** `en.json` contains the same key twice
- **THEN** the gate reports `catalog-duplicate` at the duplicate's line and exits 1

#### Scenario: placeholder mismatch fails, identical value warns
- **WHEN** `en.json` uses `%{n}` and `zh-CN.json` uses `%{count}`
- **THEN** `catalog-placeholder` fails with both placeholder sets named
- **AND** a byte-identical value with English words (`Keel`) is only a
  `catalog-identical` warning and the gate exits 0

### Requirement: Translation key usage gate

Every literal key passed to `t("key")` or `tCount("key", "oneKey", …)`, and
every literal value of a translation-key field (`labelKey`, `descriptionKey`,
`groupKey`, `titleKey`, `subtitleKey`, `hintKey`, `noteKey`, `messageKey`,
`textKey`, `emptyKey`, `promptKey`, `actionKey`, `placeholderKey`, `errorKey`,
`reasonKey`), MUST exist in both catalogs. Template/expression keys MUST be
counted and listed as skipped exemptions. Unknown-key findings MUST NOT be
baselined.

#### Scenario: a literal key missing from the catalogs fails
- **WHEN** a source file calls `t("common.missing")`
- **THEN** the gate prints `file:line:col [unknown-key]` naming the key and exits 1

#### Scenario: a key field missing from the catalogs fails
- **WHEN** a table row declares `labelKey: "nav.ghost"`
- **THEN** the gate prints `[key-field-unknown]` naming the key and exits 1

#### Scenario: dynamic keys are visible, not silent
- **WHEN** the tree contains `t(key)` or a template key
- **THEN** the summary reports `dynamic t() skipped N`, the JSON lists each
  `dynamicCalls` entry, and a marked call appears as a counted exemption

### Requirement: Hardcoded user-visible Chinese gate

Any CJK ideograph in a string, template literal or raw JSX text node in product
source (`web/src/**`, `web/App.tsx`) MUST be reported as `hardcoded-zh`. Non-copy
literals (punctuation-only separators, `console.*` messages) and non-product
trees (tests, harnesses, fixtures, kit test helpers, vendored `open-intelligent/ui/**`,
`web/kit/**`) are excluded.

#### Scenario: a Chinese JSX string fails
- **WHEN** a screen renders `<Text>保存更改</Text>` or `<Button label="保存" />`
- **THEN** the gate prints `file:line:col [hardcoded-zh]` and exits 1

#### Scenario: Chinese passed to a helper that renders text fails
- **WHEN** code calls `store.flash({ tone: "warn", text: "保存失败" })` or a
  helper returns `"成功"` / `"失败"` / a template `` `队长：${name}` ``
- **THEN** each literal is reported as `hardcoded-zh` and the gate exits 1

#### Scenario: punctuation-only separators are not copy
- **WHEN** a file calls `join("、")` or lists CJK closing punctuation in a wrap table
- **THEN** no `hardcoded-zh` finding is reported for those literals

### Requirement: Hardcoded user-visible English gate

Natural-language English in a text position MUST be reported as `hardcoded-en`:
JSX text, text-bearing props/fields (`TEXT_PROPS`), JSX child expressions,
text-emitting call arguments (`flash`, `toast`, `notify`, `copyText`, …) and
label-shaped maps/functions (`*_LABEL`, `*Label`, `*Text`, …). Structural tokens
and non-text fields MUST NOT be reported; snippet copy is a counted exemption.

#### Scenario: a hardcoded English sentence fails
- **WHEN** a screen renders `<Text>Save changes now.</Text>`, `<Button label="Save changes" />`
  or `<Empty title={on ? "Loading items" : "Nothing to show"} />`
- **THEN** the gate prints `file:line:col [hardcoded-en]` and exits 1

#### Scenario: contractions and parenthesized copy fail
- **WHEN** a screen renders `Don't click here`, `Can't save`,
  `Save changes (optional)` or `Sign in (SSO)` — in JSX text or a text prop
- **THEN** each is reported as `hardcoded-en` and the gate exits 1

#### Scenario: structural English passes
- **WHEN** a file contains `testID="save-changes-panel"`, inline styles,
  `"https://example.com/save-changes"`, `"application/json"`, `"slack"`, or
  `%{count} items`
- **THEN** the gate reports no `hardcoded-en` finding for them

#### Scenario: non-text English is not copy
- **WHEN** a file contains `new Error("board.me unavailable")`, a console log,
  a label-map key on a non-text property, or an SVG path literal
- **THEN** the gate reports no `hardcoded-en` finding for them

### Requirement: Localization exemptions are explicit and counted

Only `hardcoded-zh` / `hardcoded-en` findings (and the non-failing
`catalog-identical` warning) MUST be exemptable, via inline
`// i18n-lint-ignore <reason>` or `scripts/i18n-allowlist.json` entry
`{file, rule, match?, key?, reason}`. Catalog parity, unknown keys and marker
errors MUST NEVER be exemptable. A marker/entry without a reason MUST fail; a
malformed, unknown or non-exemptable rule entry MUST fail
(`allowlist-entry-invalid`). Every exemption MUST be counted and printed.

#### Scenario: parity and unknown keys cannot be masked
- **WHEN** an inline marker or allowlist entry targets a `catalog-missing-in-zh`
  finding, the allowlist uses a `*` rule, or a catalog file calls
  `t("nope.nope")`
- **THEN** the parity/unknown-key finding still fails the gate (exit 1) and the
  blanket allowlist entry is reported as `allowlist-entry-invalid`

#### Scenario: an inline marker after earlier findings does not duplicate them
- **WHEN** a file carrying a valid inline marker sorts after other files with
  findings
- **THEN** the earlier findings are reported once (no `-2` ordinals) and the
  total equals the unmarked count minus the exempted finding

#### Scenario: a reasonless exemption fails
- **WHEN** a source line carries `// i18n-lint-ignore` with no reason
- **THEN** the gate reports `exemption-without-reason` and the underlying finding
  is not exempted

#### Scenario: a reasoned exemption is counted
- **WHEN** `scripts/i18n-allowlist.json` has an entry with a `reason`
- **THEN** matching findings are not violations, and the summary prints
  `allowlist N` with the reason and match count

#### Scenario: allowlist entries need a reason
- **WHEN** an allowlist entry omits `reason`
- **THEN** the gate reports `allowlist-entry-without-reason` and exits 1

### Requirement: Localization baseline ratchet only shrinks

`scripts/i18n-baseline.json` MUST record the current `hardcoded-zh` /
`hardcoded-en` findings as `[fingerprint, detail]` pairs without line numbers,
and `maxViolations` equal to `entries.length`. Existing fingerprints MUST pass;
a new fingerprint MUST fail exit 1; `--update-baseline` MUST rewrite the
baseline, print `+`/`-` entries and keep `maxViolations` in sync.
`--max-violations N` MUST NOT be able to raise the bound (exit 2).

#### Scenario: a new hardcoded string fails
- **WHEN** a pull request adds `<Text>New copy</Text>` or a new Chinese literal
  not present in the baseline
- **THEN** the gate reports it as fresh and exits 1

#### Scenario: moving code does not create a violation
- **WHEN** a baselined literal moves to another line in the same file
- **THEN** its fingerprint still matches and the gate exits 0

#### Scenario: raising the bound is refused
- **WHEN** `--max-violations 3000` is passed against `maxViolations: 2911`
- **THEN** the gate exits 2 with `refusing to raise the ratchet`

#### Scenario: a foreign --web uses its own baseline
- **WHEN** `--web <other>/web --update-baseline` runs without `--baseline`
- **THEN** the baseline is written to `<other>/scripts/i18n-baseline.json`, not
  the script's default baseline

#### Scenario: a hand-edited bound fails closed
- **WHEN** `maxViolations` in the baseline disagrees with `entries.length`
- **THEN** the gate exits 2 saying the bound does not match the entries

### Requirement: Window loading copy is localized in both catalogs

The sentinel loading rows and window-loading notices MUST be rendered through
`t(key)` with keys present in both `web/locales/en.json` and
`web/locales/zh-CN.json` with identical `%{name}` placeholder sets.

#### Scenario: both locales show the loading rows
- **WHEN** the conversation list shows the head or tail sentinel in en or
  zh-CN
- **THEN** the loading copy resolves from the matching catalog and no key is
  hardcoded
