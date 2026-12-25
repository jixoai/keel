# books typography Specification

## ADDED Requirements

### Requirement: Management page H1s use the title role

Every `SheetHead` H1 MUST render at the kit's `title` scale — 28px font with a
34px line box on desktop, built from `typeScale["2xl"]` and `lineHeight.tight` —
MUST NOT use the 40/48 `display` role reserved for welcome and empty-state
sentences. A phone H1 MAY keep the existing 20/24 responsive exception. Explicit
title-scale requests (the board header) MUST remain 28/34 on a phone as well.

#### Scenario: Desktop management route

- **WHEN** bots, teams, accounts, groups, or records renders at 1280×900
- **THEN** its H1 computed style is 28px/34px and the page has no horizontal overflow

#### Scenario: Phone management route

- **WHEN** bots renders at 390×844
- **THEN** its H1 stays 20px/24px and the page has no horizontal overflow

#### Scenario: Board header regression

- **WHEN** the board renders at 1280×900 or 390×844
- **THEN** its H1 computed style remains 28px/34px
