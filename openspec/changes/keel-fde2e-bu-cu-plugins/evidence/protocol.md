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

- `x-omni-internal: <KEEL_FDE2E_INTERNAL_TOKEN>` — secret; loopback only
  (Keel and Omni must share loopback; a reverse proxy strips this header).
- `x-omni-bound-profile: <KEEL_FDE2E_BOUND_PROFILE_ID or PROFILE_ID>` — Omni
  rejects a cross-profile internal command with `E_BOUND_MISMATCH`.
- `x-omni-session: <KEEL_FDE2E_SESSION_KEY>` — secret caller session for
  freeze ownership and audit; never logged or returned.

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
- Any non-loopback host (including fde2e.com or HTTPS): `E_POLICY`, token not
  sent (Node test). Keel and Omni must share loopback.
- Token and session key only from env, never from tool args; never logged or
  returned (streamed result redaction; tests assert headers and redaction).
- stopctl child environment removes `KEEL_FDE2E_INTERNAL_TOKEN` and
  `KEEL_FDE2E_SESSION_KEY`, and uses fixed argv with `shell:false`.
- Redirects are refused (`redirect:"manual"` + `E_POLICY`) so the token cannot
  move to another origin.
- A post-send mutation connection failure is `E_OFFLINE` with
  `retryable:false`; read-only observations remain retryable.
- CUA non-`E_` codes survive; `ACTION_OUTCOME_UNKNOWN` is always non-retryable.
- `stopctl` `STOPPED_UNCONFIRMED` is `E_STOP_UNCONFIRMED`, never `ok:true`;
  a non-zero exit with a valid receipt is parsed before the exit code (exit 1
  accepted), and a non-zero exit without a receipt is `E_STOP_FAILED`.
- `KEEL_FDE2E_TIMEOUT_MS`/command budgets are clamped to 305000ms under the
  host's 320s `tools/call` deadline.
- Only IPv4 loopback is accepted; literal `::1`/`[::1]` is refused.
- CI installs Node 20 before the Go test steps that spawn sidecars.
- Node < 20 is a typed `E_RUNTIME_UNSUPPORTED` preflight.
- Upstream response >8 MiB refused before JSON parsing; result >256 KiB becomes
  a preview; image/base64 >4 KiB elided.
