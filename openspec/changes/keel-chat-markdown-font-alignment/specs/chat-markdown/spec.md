# chat-markdown Specification

## ADDED Requirements

### Requirement: Conversation Markdown body aligns to the standard body scale

The conversation's assistant Markdown body (non-compact `MessageResponse`) MUST
render at `typeScale.base` (15px) with rounded leading
`Math.round(typeScale.base * lineHeight.normal)` (24px), and MUST NOT use the
17px `typeScale.prose` editorial role. Reasoning (`compact`) MUST stay at
`typeScale.caption` (13px) with relaxed leading.

#### Scenario: Settled assistant answer

- **WHEN** a settled assistant turn renders Markdown prose in the conversation
- **THEN** the paragraph computed font size is 15px and line height is 24px

#### Scenario: Streaming assistant answer

- **WHEN** the same answer is still streaming
- **THEN** the paragraph font size and line height are identical to the settled
  answer (same renderer, no re-wrap at commit)

#### Scenario: Reasoning body

- **WHEN** an expanded reasoning segment renders through `MessageResponse`
  with `compact`
- **THEN** its body is 13px with relaxed leading, not the 15px body scale

#### Scenario: Typography helper is the single source

- **WHEN** the body scale and leading are requested for compact or prose modes
- **THEN** one pure exported helper returns both values, consumed by the root
  and paragraph styles, and a revert to 17px fails an automated assertion

### Requirement: Other Markdown block ranks keep their existing scale

This change MUST NOT alter the heading, table, or code styles of
`MessageResponse`. Headings keep the existing ladder (h1 28, h2 20, h3 18,
h4/h5 15, h6 13); table cells and fenced code blocks keep
`typeScale.caption` (13px); inline code stays 13px monospace. Inline code
inherits the body line height (line box 29px → 24px).

#### Scenario: Existing block styles are preserved

- **WHEN** an answer contains headings, a table, inline code and a fenced code
  block
- **THEN** the headings compute to 28/20/18/15/15/13px (h4/h5 equal the body,
  h6 below it; hierarchy is carried by h1–h3), table cells and code blocks to
  13px, and inline code stays 13px mono with its line box inheriting the 24px
  body leading
- **AND** the heading/table/code style block equals the base commit's
  (`ba7283af6`) unchanged; only root and paragraph use the 15px body helper
