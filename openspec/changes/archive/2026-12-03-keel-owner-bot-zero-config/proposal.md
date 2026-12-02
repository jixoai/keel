# Proposal: keel-owner-bot-zero-config

## Why

A fresh local desktop (`keel start`) has no provider/model configured, so
`seedOwnerBotForBoot` defers the Owner Bot because the default selection is
incomplete. The Owner Bot is the first agent an operator can talk to; its
absence makes the zero-config product look broken even though the admin surface
is healthy. The deferred seed was intentional for `auth=required` deployments,
but it is the wrong behaviour for the built-in local admin.

## What Changes

- In local-only/off (`keel start`, installed macOS/Windows app), seed the Owner
  Bot with the zero-config placeholder model (`fake/fake`) when no complete
  default model exists.
- The existing reconcile path already replaces a fake model with the first
  complete default model on a later boot; keep that behaviour.
- `auth=required` deployments keep deferring until an operator selects a
  complete model.
- The bot is a normal identity (independent bot account, reserved role/profile,
  tenant-admin grants), so the UI lists it immediately.

## Impact

- `cmd/keel/owner_bot.go`, `cmd/keel/serve.go`, owner-bot tests.
- No schema change; existing deterministic IDs and reconcile rules are reused.
