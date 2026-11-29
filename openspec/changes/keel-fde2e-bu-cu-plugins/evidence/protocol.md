# Evidence: protocol mapping (Omni reference → Keel sidecar)

This note records what was implemented and what was deliberately left out, with
the authoritative reference for each row.

## Endpoints used

| Keel action | Omni endpoint | Reference |
|---|---|---|
| `bind` / `status` | `GET /api/bridge/status` | `fde2e-omni-v1/apps/server/src/index.ts` (internal-token-only binding self-check; bound/executor/responsive shape) |
| `run` (browser/CU), `targets` | `POST /api/cmd` | `docs/executor-contract.md` (21 browser commands + 7 reserved; one active executor per profile/kind) and `docs/cu-executor-contract.md` (19 CU commands, `hello kind=cu`, domain routing) |
| `stop` / `resume` (BU) | `POST /api/freeze` / `POST /api/unfreeze` | `fde2e-omni-v1/apps/server/src/index.ts` freeze route; `hermes-agent-plugins/plugins/fde2e_omni/client.py` `browser_freeze`/`browser_unfreeze` |
| `targets` (CU scope) | `GET /api/cu/scope?profileId=…` | `fde2e-omni-v1/apps/server/src/index.ts` CU scope read projection |
| `stop` (CU) | local stopctl wrapper | `fde2e-cu-v0/src/fde2e_cu/safety/stopctl.py`; `docs/cu-executor-contract.md` §8 (Omni has no remote stop) |

## Headers

- `x-omni-internal: <KEEL_FDE2E_INTERNAL_TOKEN>` — secret; loopback/*.fde2e.com
  only.
- `x-omni-bound-profile: <KEEL_FDE2E_BOUND_PROFILE_ID or PROFILE_ID>` — Omni
  rejects a cross-profile internal command with `E_BOUND_MISMATCH`.
- `x-omni-session: <KEEL_FDE2E_SESSION_KEY>` — caller session for freeze
  ownership and audit.

## Command allowlists and exclusions

- Browser MVP: 24 commands. Excluded: `windowFocus`, `windowBounds`,
  `windowUpdateMeta`, `mailboxSend`, `mailboxPoll`, `mailboxClear`,
  `mailboxMarkRead` — the Omni cloud surface rejects these with
  `E_INVALID_COMMAND` (BU-local roles; `docs/executor-contract.md` §云端白名单边界).
- CU MVP: 19-command closed set. Excluded: `intent_run` (20th command; requires
  a decision model and a long-running loop, explicit follow-up).
- Cross-domain commands are rejected locally (`E_INVALID_COMMAND`) before any
  HTTP request; Omni would also reject them, so this is defense in depth.

## Deliberate non-goals

- No executor WSS listener or registry in Keel. BU/CU executors connect outbound
  to Omni; copying the Omni registry into Keel would create a second routing
  authority.
- No remote CU stop/resume. Omni's contract exposes `stopped-events` read-only
  and states stop is a machine-local right. The local wrapper is the honest
  boundary; `resume` is not exposed.
- No full BrowserAdapter schema mirror. The command name is validated; arguments
  are forwarded unchanged because the cross-repo contracts keep one schema
  source (Omni/CUA), not two.
- No MUX/principal semantics. `cua-omni-integration-analysis.md` documents that
  Omni's binding path currently bypasses MUX; Keel does not invent a second
  arbitration layer.

## Security properties tested

- Unconfigured bridge: typed `E_NOT_CONFIGURED` with `missing[]`, zero network
  request (Node test + Go sidecar test).
- Custom host: `E_POLICY`, token not sent (Node test).
- Token only from env, never from tool args; never logged or returned (code
  review + tests assert request headers and no token in results).
- stopctl child environment removes `KEEL_FDE2E_INTERNAL_TOKEN` and uses fixed
  argv with `shell:false`.
- Upstream response >8 MiB refused before JSON parsing; result >256 KiB becomes
  a preview; image/base64 >4 KiB elided.
