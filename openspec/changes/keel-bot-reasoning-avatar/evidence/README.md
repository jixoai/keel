# Evidence index — keel-bot-reasoning-avatar

- `live-http-2026-12-11.md` — the review-round live HTTP matrix: Bot default reasoning (including the
  padded-model, `null` and `""` cases), new-session resolution (including the `options` alias), avatar
  round trip and refusals, and the P1-N1 kind-less avatar refusals on both create and PATCH. Each row
  names the raw response file it was read from.
- `live-http-2026-12-11.sh` — the capture script that produced the matrix: one `curl` per row against a
  fresh `keel serve`, writing the verbatim body and its status next to the script.
- `raw/live-http-2026-12-11/` — 44 response bodies plus 44 same-named `.status` files
  (`curl -w '%{http_code}'`). Bodies are not trimmed or edited; absent JSON keys are recorded as
  absent, never as `null`.
