# interface-language Specification

## Purpose

The language the interface actually shows is also the language the web page
reports (`<html lang>`), so screen readers, font shaping and the browser's own
language rules follow the copy. Found as P2 a11y issue #506 while recapturing
the stock-theme evidence.

## ADDED Requirements

### Requirement: The page language follows the translation actually shown

`<html lang>` MUST be `zh-CN` only when the copy comes from the bundled
`zh-CN` translations, and `en` when `t` falls back to English. With only `en`
and `zh-CN` bundled, `zh-TW`, `zh-Hant`, `zh` and `zh-Hans` have no table and
MUST report `en`, matching the English copy they render. Native and TUI hosts
have no page and MUST be no-ops.

#### Scenario: an explicit Chinese choice

- **WHEN** the interface preference is `zh-CN`
- **THEN** `document.documentElement.lang` is `zh-CN`
- **AND** the copy is Chinese

#### Scenario: a Chinese tag without a translation table

- **WHEN** the system language is `zh-TW` (or `zh-Hant`/`zh`) and only `en` and
  `zh-CN` are bundled
- **THEN** the copy falls back to English
- **AND** `<html lang>` is `en`

#### Scenario: a later preferred language matches

- **WHEN** the preferred languages are `["de-DE", "zh-CN"]`
- **THEN** the first language with a table is `zh-CN`
- **AND** `<html lang>` is `zh-CN`

#### Scenario: no preferred language matches

- **WHEN** the preferred languages are `["zh-Hant", "en-US"]`
- **THEN** the first language with a table is `en-US` (matched table `en`)
- **AND** `<html lang>` is `en`
