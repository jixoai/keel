# Evidence index — keel-bot-reasoning-avatar

- `live-http-2026-12-11.md` — the review-round live HTTP matrix (Bot default reasoning including the
  padded-model, `null` and `""` cases; new-session resolution including the `options` alias; avatar
  round trip, refusals and clear) with exact reproduction commands. Each row names the raw response
  file it was read from.
- `raw/live-http-2026-12-11/` — verbatim response bodies and `curl -w '%{http_code}'` status files.
  Bodies are not trimmed or edited; absent JSON keys are recorded as absent, never as `null`.
