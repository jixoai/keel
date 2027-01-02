# chat-search-citations delta (keel-search-citations-render)

## ADDED Requirements

### Requirement: Native web search activity and citations render

An assistant turn carrying provider-native web search MUST render its search
activity and sources in the conversation: the durable `webSearch` content block
(queries, results with title/url/pageAge, or provider error) and text-block
citations MUST be projected by the chat-surface core into additive optional
view fields and shown by the message renderer with clickable source links; a
turn without them MUST render unchanged.

#### Scenario: search turn shows sources

- **WHEN** an `assistant.message` payload carries a `webSearch` block with
  queries, results and a text block with citations
- **THEN** the projected `WorkSegment` carries the queries, results and
  citations, and the conversation row renders the query and source titles/links
  with the links opening the url and no `replay` block visible

#### Scenario: provider search error is shown, not faked

- **WHEN** the `webSearch` block carries an error and no results
- **THEN** the row shows the failure text and does not list invented sources

#### Scenario: ordinary answer is unchanged

- **WHEN** an assistant message has no `webSearch` block and no citations
- **THEN** the segment carries no search view data and the rendered row is the
  same as before this change

#### Scenario: replay is idempotent

- **WHEN** the same assistant event is applied twice (snapshot replay + live
  frame)
- **THEN** the segment lists each search once, not duplicated
