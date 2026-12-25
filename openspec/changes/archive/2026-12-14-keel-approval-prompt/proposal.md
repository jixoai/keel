# Approval prompt input and deadline controls

## Why
Approval decisions with `AllowFreeText=true` are projected into `DecisionView` as a question but the card only renders options, making prompt decisions impossible to answer. The server decision primitive stores `Kind`, `Options`, `AllowFreeText`, `Deadline`, and answers as `DecisionAnswer{OptionID, Text}`; HTTP accepts exactly `optionId` and/or `text` at `internal/harnessapi/decisions.go:126-201`. The web projection currently loses `kind`, free-text permission, and answer shape (`web/src/data/store.ts:4021-4035`; `packages/chat-surface/src/types.ts:117-125`).

## Scope
Add protocol-faithful prompt rendering and answer submission, terminal/error/disabled states, and server-deadline display. Automatic sensitive-input masking is deferred until the server sensitivity contract (#307) exists; this change does not claim masking. Pause/stop deadline controls are deferred to the server deadline API change (#300). Preserve existing option behavior.

## Non-goals
No unrelated typography, polling, board, navigation, or other UI changes.
