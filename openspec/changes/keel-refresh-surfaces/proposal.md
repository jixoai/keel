# Refresh surfaces

## Why
Page-level refresh controls imply manual polling despite automatic data reads; copy should distinguish live updates, fallback reads, and explicit recovery.

## What changes
Remove obsolete page-level refresh affordances and describe storage stream state accurately, while retaining explicit error recovery reads and operation-level retries.

## Non-goals
Do not change decision journal polling, storage fallback intervals, operation-level retries, approval UI, or page layout.
