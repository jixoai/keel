# localization Specification

## Purpose

The app's localization foundation. This delta adds the window-loading strings.

## ADDED Requirements

### Requirement: Window loading copy is localized in both catalogs

The sentinel loading rows and window-loading notices MUST be rendered through
`t(key)` with keys present in both `web/locales/en.json` and
`web/locales/zh-CN.json` with identical `%{name}` placeholder sets.

#### Scenario: both locales show the loading rows
- **WHEN** the conversation list shows the head or tail sentinel in en or
  zh-CN
- **THEN** the loading copy resolves from the matching catalog and no key is
  hardcoded
