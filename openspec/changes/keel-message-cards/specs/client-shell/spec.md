# client-shell delta: keel-message-cards

## ADDED Requirements

### Requirement: Pending messages are editable cards with server-truth state

The input area MUST present every unconsumed user message **not yet admitted into a turn** as a card
in one stack and each card MUST be editable in place. All clients MUST read the server projection
`pendingInputs[]` and MUST NOT invent card state locally.

#### Scenario: the input of the running turn is not a card
- **WHEN** a user message has opened or joined a turn
- **THEN** it appears only as the conversation bubble, and the card stack excludes it on every client
  (the server's `pendingInputs[]` is "unconsumed", so it still lists the running turn's input until the
  assistant's `inputSeqs` consumes it)

#### Scenario: queued message reopens for editing
- **WHEN** a reader opens a queued (unconsumed) card in place
- **THEN** the same card's text and attachments become editable, its delivery stays visible, and no
  duplicate card is created

#### Scenario: same state across clients
- **WHEN** the same account is open in web and TUI
- **THEN** both show the same pending cards, the same delivery choice and the same frozen/editing state

### Requirement: Editing a card freezes later cards

A card being edited MUST freeze itself and every later pending card. A frozen card MUST NOT be sent
until the edit commits or is cancelled; cancelling MUST unfreeze without losing text.

#### Scenario: editing freezes later cards
- **WHEN** a reader is editing card A
- **THEN** cards A and every later pending card are marked frozen and their send is refused
- **AND** cancelling the edit unfreezes them without losing their text

#### Scenario: withdraw an unconsumed input
- **WHEN** a reader withdraws a queued card
- **THEN** it disappears from `pendingInputs[]` for every client and is never consumed by a later run

### Requirement: Stop and send have fixed ownership

`停止` MUST be a session action, never a card action. `发送` MUST create a card. Queue/guide MUST be
the card's own delivery choice, not a separate toolbar mode.

#### Scenario: stop is not a card action
- **WHEN** a run is in progress
- **THEN** the stop control belongs to the session action area, and the cards only offer
  send/edit/withdraw
