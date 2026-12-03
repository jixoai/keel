# localization Specification

## Purpose

Define the app's localization foundation and the contract for the identity
surfaces this change touches.

## ADDED Requirements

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
