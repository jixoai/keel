# Design: keel-notify-devices

## Context

See `proposal.md` for the issue and the current-state evidence. This design keeps the
existing notification primitive and adds a delivery-target plane around it:

```text
agent / notify tool
        │  PushRequest (tenant, session, consumers)
        ▼
internal/notify.Service ── ClaimPush ──► notifications.push_attempted_at
        │                                  │
        │  due after window                │ one pusher call
        ▼                                  ▼
   Pusher (composite) ── channel=web ──► internal/webpush.Pusher
                                             │
                     ┌───────────────────────┼───────────────────────┐
                     ▼                       ▼                       ▼
              notification_devices     Hub presence            push service
              (PG / SQLite v28)        (in-process)            (RFC 8291/8292)
```

The notification row remains the durable truth for "one fallback push was attempted".
The device table is the durable truth for "where can this account be reached". The hub
registry is a cache of live connections, never durable state.

## Goals / Non-Goals

- Goal: durable, tenant/account-scoped Web Push subscriptions with an explicit lifecycle
  (subscribe → active → disabled; 410/404 auto-disable; re-subscribe re-enables).
- Goal: online status derived from real SSE connections, scoped so a device connected to
  another session does not suppress this session's push.
- Goal: one webpush sender that reuses `ClaimPush` and records per-device outcomes.
- Goal: a management read face and a single-device disable action with the existing
  permission model.
- Non-goal: native APNs/FCM, a UI, a per-device retry ledger, cross-replica presence,
  VAPID rotation tooling. These are recorded in `proposal.md` and the open questions.

## 1. Data model

### 1.1 Table

New table `notification_devices` (not the existing `devices` table, which is the SSH
transport target for sandboxes; reusing it would conflate two unrelated identities).

| Column | Type (PG / SQLite) | Notes |
|---|---|---|
| `tenant_id` | `uuid` / `TEXT` | tenant guard / RLS |
| `account_id` | `uuid` / `TEXT` | current owner; the recipient account resolved from the session |
| `device_id` | `text` / `TEXT` | client-generated stable id, 1–128 bytes |
| `platform` | `text` / `TEXT` | closed set: `web`, `macos`, `windows`, `ios`, `android`, `other` |
| `endpoint` | `text` / `TEXT` | push service URL; capability material, never returned |
| `p256dh` | `text` / `TEXT` | base64url uncompressed P-256 point, 65 bytes |
| `auth` | `text` / `TEXT` | base64url shared secret, 16–64 bytes; never returned |
| `user_agent` | `text` / `TEXT` | bounded 512 chars, display only |
| `label` | `text` / `TEXT` | optional user-facing label, ≤120 chars |
| `created_at` | `timestamptz` / `INTEGER` | preserved across re-subscribe |
| `last_seen_at` | `timestamptz` / `INTEGER` | subscribe + throttled presence touch |
| `disabled_at` | `timestamptz` / `INTEGER` | NULL = active |
| `disabled_reason` | `text` / `TEXT` | non-empty when disabled (current values: `user` or `push_gone`); empty when active |

PostgreSQL DDL (append beside the `notifications` DDL in `internal/store/schema.sql`;
the file is applied idempotently, so `IF NOT EXISTS` is the migration):

```sql
CREATE TABLE IF NOT EXISTS notification_devices (
    tenant_id       uuid NOT NULL,
    account_id      uuid NOT NULL,
    device_id       text NOT NULL,
    platform        text NOT NULL DEFAULT 'web',
    endpoint        text NOT NULL,
    p256dh          text NOT NULL,
    auth            text NOT NULL,
    user_agent      text NOT NULL DEFAULT '',
    label           text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_seen_at    timestamptz NOT NULL DEFAULT now(),
    disabled_at     timestamptz,
    disabled_reason text NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, device_id),
    CONSTRAINT notification_devices_platform_check
        CHECK (platform IN ('web','macos','windows','ios','android','other')),
    CONSTRAINT notification_devices_disabled_check
        CHECK ((disabled_at IS NULL) = (disabled_reason = ''))
);

CREATE UNIQUE INDEX IF NOT EXISTS notification_devices_by_endpoint
    ON notification_devices (tenant_id, endpoint);
CREATE INDEX IF NOT EXISTS notification_devices_by_account
    ON notification_devices (tenant_id, account_id, created_at DESC, device_id DESC);
CREATE INDEX IF NOT EXISTS notification_devices_active
    ON notification_devices (tenant_id, account_id)
    WHERE disabled_at IS NULL;
```

SQLite tenant schema v28 (`internal/store/sqliteadapter/schema.go`, current latest v27)
mirrors the columns with `TEXT` ids/keys and `INTEGER` Unix microseconds. The same
constraints/indexes are created. `notification_devices` is added to
`sqliteadapter.requiredTables`, to the tenant-guard discovery (automatic for a non-null
`tenant_id`), and to `rlsTenantTables` in `internal/store/rls.go`. A v27→v28 upgrade test
opens a synthetic v27 file, applies v28, and asserts the table and columns survive.

No foreign key to `accounts`: `accounts` is declared later in the same PostgreSQL
schema file, and the existing product tables keep tenant/account as logical
relationships. The application validates the principal; the index is the query boundary.

### 1.2 Identity and upsert

- `(tenant_id, device_id)` is the primary key: one row per browser installation per tenant.
- `(tenant_id, endpoint)` is unique: the browser push subscription is the physical delivery
  channel. If a different account logs in on the same browser profile, the row is
  **rebound** to the newest account and device id. A browser profile therefore has one
  owner at a time; this prevents account A's notifications from being pushed to a browser
  now owned by account B. This is the proposed v1 rule; the alternative (reject with 409
  and require unsubscribe first) is an open question.
- Subscribe is one transaction. Read both keys first, then apply exactly one branch:
  1. Both `(tenant, device_id)` and `(tenant, endpoint)` match different rows: the
     endpoint row is the browser's current physical subscription, the device row is the
     stable identity. Delete the endpoint row first (the unique index requires it), then
     update the device row with the request's endpoint/keys/platform/label/UA/account,
     clear `disabled_at/disabled_reason`, and keep the device row's `created_at`.
  2. Only `(tenant, endpoint)` matches: re-key that row to the presented `device_id`,
     update the same fields, keep `created_at`.
  3. Only `(tenant, device_id)` matches: update endpoint/keys/platform/label/UA/account,
     clear `disabled_at/disabled_reason`, bump `last_seen_at`.
  4. Neither matches: insert.
- The both-rows branch exists because a browser can rotate its `device_id` while the push
  service keeps the same endpoint; without the merge, updating the device row would
  violate the endpoint unique index. The store method is `UpsertNotificationDevice` and
  must be idempotent for a repeated identical request.
- `device_id` is client-generated (localStorage/cookie in the web client). It is opaque;
  the server validates length and rejects control characters, not a specific format.

### 1.3 Redaction

`endpoint`, `p256dh`, and `auth` are capability material. No API returns them:

- `GET /v1/notifications/devices` returns `endpointHost` (URL host only), never the path
  or query.
- `POST /v1/notifications/devices` returns the same view, so the client cannot use the
  response to exfiltrate another device's keys.
- The notification `View` never includes device keys; `PushRecord.targets` only carries
  device ids and classifications.

The DB stores them because delivery needs them. At-rest encryption with the tenant secret
box is a possible follow-up; v1 treats the database as the same trust boundary as the
existing `notifications.consumers` JSON (which already carries capability token hashes).

## 2. Online presence

### 2.1 Hub registry

`internal/httpapi/hub.go` already owns per-session subscriber wakeups. Add a separate
presence map to the same `Hub`:

```go
type presenceKey struct {
    tenantID  uuid.UUID
    accountID uuid.UUID
    deviceID  string
    sessionID uuid.UUID
}

// refcount; register returns release.
func (h *Hub) RegisterDevice(tenantID, accountID, sessionID uuid.UUID, deviceID string) func()
func (h *Hub) DeviceOnline(tenantID, accountID uuid.UUID, deviceID string) bool
func (h *Hub) DeviceOnlineForSession(tenantID, accountID, sessionID uuid.UUID, deviceID string) bool
```

- `RegisterDevice` increments the refcount and returns a release closure; the closure
  decrements and deletes the key at zero. A device with two open streams is online until
  the last release.
- `DeviceOnline` answers the management view: any live session for this device/account.
  `notify.Service.ListDevices` injects this reading through its `Presence` seam, so the
  HTTP `online` field is computed per read and is never written to the device row.
- `DeviceOnlineForSession` answers delivery: only a live stream for **this notification's
  session**. A device connected to a different session is not "online for this
  notification"; skipping its push would lose the notification.

### 2.2 SSE registration

`internal/httpapi/server.go` `streamEvents` already has the tenant, session, and the
authenticated principal in `r.Context()` (`auth.PrincipalFromContext`). After the stream
is admitted, passes the `http.Flusher` probe, and before the backlog loop:

1. Read `X-Keel-Device-ID`; if empty, read `?deviceId=`. (Native `EventSource` cannot set
   headers; the query form exists for that case. The value is an opaque id, not a secret.)
   An id that fails the subscription rules (1–128 bytes, valid UTF-8, no control
   characters) is treated as absent and logged; presence must not break the stream.
2. If present and the principal has an `AccountID`, call
   `release := hub.RegisterDevice(tenant, account, session, deviceID)` and `defer release()`.
3. Fire-and-forget `Store.TouchNotificationDeviceLastSeen(tenant, account, deviceID, now)`;
   the SQL updates `last_seen_at` only when the stored value is older than five minutes, so
   a reconnect storm does not write per connection. The account predicate keeps a
   connection authenticated as one account from moving a row rebound to another account.
   A missing row is not an error (the device may not have subscribed yet).

No device id → no presence registration. Such a connection cannot prove which subscription
it corresponds to, so the pusher treats its devices as offline. This is the conservative
direction: a duplicate push is preferable to silently dropping an offline one.

### 2.3 Multi-replica boundary

The registry is process-local. In a multi-replica PostgreSQL deployment, a device may be
connected to replica B while replica A claims the push; A cannot see B's connection and
will push. This is a duplicate-delivery risk, not a loss. V1 documents the limitation here;
the `presence_scope: "local"` metric/log field ships with the delivery metrics in stage 4.
A shared presence channel (PG heartbeat table or a dedicated NOTIFY channel) is a
follow-up. SQLite/single-process deployments are exact.

## 3. Web Push sender (`internal/webpush`)

### 3.1 VAPID configuration boundary

Resolved once at boot from the environment:

| Variable | Required | Meaning |
|---|---|---|
| `KEEL_WEBPUSH_VAPID_PUBLIC_KEY` | with the other two | base64url uncompressed P-256 public key (65 bytes, first byte `0x04`) |
| `KEEL_WEBPUSH_VAPID_PRIVATE_KEY` | with the other two | base64url 32-byte P-256 scalar |
| `KEEL_WEBPUSH_VAPID_SUBJECT` | with the other two | `mailto:` or `https://` subject per RFC 8292 |
| `KEEL_WEBPUSH_TTL` | optional | seconds, default `43200` (12h) |
| `KEEL_WEBPUSH_URGENCY` | optional | `very-low|low|normal|high`, default `normal` |

Rules:

- All three required variables, or none. None means the channel is **unconfigured**, not
  unimplemented: `GET /v1/notifications/vapid` answers 503 `push_unconfigured`, and a due
  webpush attempt records `degraded` with gap `webpush_unconfigured`. A partial or
  malformed set fails startup with a typed error that names the variable, not its value.
  At boot, derive the public key from the private scalar and require it to equal the
  configured public key; a mismatch fails startup rather than failing every delivery with
  401/403.
- The private key lives only in the pusher's memory. It is never written to the store,
  the tenant document, `config.toml`, logs, metrics, or any HTTP response. The public-key
  endpoint returns the public key and subject only.
- No key-generation or rotation endpoint. Rotation invalidates existing subscriptions at
  the push service; operators re-subscribe clients. Documented in `docs/RUNBOOK.md`.
- The JWT is ES256 with `aud` = endpoint origin, `exp` ≤ 1h, `sub` = subject; tokens are
  cached per origin until shortly before expiry (bounded map, e.g. 32 origins).
- The cache is `maxVAPIDOrigins = 32`; when it is full the sender first drops
  expired entries and then one arbitrary entry, so it never grows past the cap.

### 3.2 Subscription validation

`POST /v1/notifications/devices` validates before touching the store:

- `deviceId`: 1–128 UTF-8 bytes, no control characters.
- `platform`: closed set above; absent means `web`.
- `label` ≤120 chars; `userAgent` ≤512 chars (server falls back to the `User-Agent` header).
- `endpoint`:
  - absolute `https://`, host present, no userinfo, no fragment, and only the
    default https port (443; an absent port means 443 — every other explicit port is
    rejected to keep the SSRF surface narrow);
  - length ≤2048;
  - every resolved IP is public unicast (reject loopback, private, link-local, multicast,
    unspecified, special-use ranges, and every IPv4-embedding IPv6 transition form).
    Literal private IPs are rejected without a lookup.
- `keys.p256dh`: strict base64url, decoded length 65, first byte `0x04`, point on P-256
  (`y² = x³ - 3x + b mod p`). Shape-valid but off-curve points are rejected at subscribe,
    not left to fail at delivery.
- `keys.auth`: strict base64url, decoded length 16–64 bytes.

Delivery repeats the endpoint check before every HTTP request and the dialer validates the
address it actually connects to (closing the DNS-rebinding TOCTOU). Redirects are refused.
A subscription whose endpoint later fails validation is not auto-disabled; the push records
`endpoint_unreachable`/`failed` so an operator can see it.

### 3.3 Payload and encryption

- Plaintext JSON: `{notificationId, sessionId, title, text, url?, truncated?}`.
  `url` is the existing URL-consumer click-through when one exists; otherwise the client
  deep-links by `sessionId`.
- Cap plaintext at 3072 bytes so the encrypted body stays under the 4 KiB push-service
  limit. Truncate `text` at a UTF-8 rune boundary and set `truncated: true`; never split a
  rune or emit invalid UTF-8.
- RFC 8291 `aes128gcm`:
  - ephemeral P-256 key pair, ECDH with the subscription `p256dh`;
  - HKDF-SHA256 with the subscription `auth` secret, per RFC 8291 §3.4;
  - AES-128-GCM record: `salt(16) | rs(4, 4096) | idlen(1, 65) | as_public(65) | ciphertext`;
  - headers `Content-Encoding: aes128gcm`, `Content-Type: application/octet-stream`,
    `TTL`, `Urgency`, `Authorization: vapid t=<JWT>, k=<public key>`.
- Standard library only (`crypto/ecdh`, `crypto/ecdsa`, `crypto/hkdf`, `crypto/aes`,
  `crypto/cipher`). RFC 8291 Appendix A is a required test vector. No new module
  dependency; if the implementation proves too risky in review, the fallback is a pinned
  vetted library, recorded as an open question.

### 3.4 Result classification

| Push-service answer | Target status | Device action |
|---|---|---|
| 200/201/202/204 | `sent` | none |
| 404/410 | `gone` | `disabled_at=now`, `disabled_reason=push_gone` |
| 401/403 | `unauthorized` | keep active (likely VAPID misconfig or rotation) |
| 413 | `too_large` | keep active |
| 429 | `rate_limited` | keep active |
| 5xx / network / timeout | `failed` | keep active |
| not reached before the context deadline | `not_attempted` | keep active |
| local VAPID signing failure | `vapid_sign_failed` | keep active |
| malformed notification tenant/session id | (no target) gap `webpush_invalid_target` | keep active |

`vapid_sign_failed` is deliberately distinct from `unauthorized`: the latter stays
reserved for a push service's own 401/403 answer, which is the signal for a key
rotation. A local signing failure is a defect of this deployment's key material and
must be distinguishable in the record.

Each device gets one HTTP attempt. There is no per-device retry in v1; retrying belongs to
a future delivery ledger with its own idempotency key. The pusher runs devices with a
bounded concurrency (e.g. 8), a per-request timeout (e.g. 10s), and a total fan-out
deadline (e.g. 30s) taken from its own detached context (§4.2a), **not** from the caller's
request. Devices not reached before the deadline are recorded `not_attempted`, never
silently dropped.

## 4. Delivery semantics

### 4.1 Truth table mapping

The existing truth table is unchanged at the notification level:

1. An online ack-capable consumer acks inside the window → notification consumed, no push.
2. An online ack-capable consumer does not ack → after the window, one fallback attempt.
3. No ack-capable online consumer → after the window, one fallback attempt.

The webpush channel refines **who** receives the one attempt. Eligibility is still
declared by the notification's consumers: only a `client` consumer with
`serviceWorker:true` makes `pushPlan` select `web`; without it the existing in-page
degradation applies and no webpush fan-out runs. The device registry supplies the actual
targets and does not override the plan.

- Resolve the session's recipient account via `store.GetSessionOwnership`
  (`internal/store/session_ownership.go:317`): use `CreatedByAccountID` when non-zero
  (the human/trigger that started the run), else `AccountID` (the Bot's owner). A human
  chat must push to the human's devices, not the Bot account's. A sessionless
  notification or an ownership row with no account records gap
  `webpush_account_unresolved` and does not fan out.
- List active devices for `(tenant, account)`.
- For each device, ask `DeviceOnlineForSession(tenant, account, session, device)`:
  - online → `skipped_online`, no HTTP;
  - offline → one encrypted push.
- A device disabled by 410/404 earlier is not in the active list; it is not retried.
- If every active target is online → the push record status is `skipped` (new) and
  `degraded=false`. The notification was already delivered over the live channel.
- If at least one target is `sent` → status `sent`; other target statuses remain visible in
  `targets`.
- If no target is `sent` and none is only `skipped_online` → status `degraded` with a gap
  (`webpush_no_devices`, `webpush_all_gone`, `webpush_failed`, `webpush_unconfigured`,
  `webpush_account_unresolved`, ...).

This is a deliberate interpretation of "online 免推": the one fallback attempt still
happens (and is claimed), but an online device is not pushed twice. The device is expected
to ack through the existing `POST /v1/notifications/{id}/ack` route; if it does not ack,
the push record shows that the attempt was made and skipped online.

### 4.1a Implementation notes (stage 3)

Where the shipped code differs from this section in detail, the code is the truth:

- `PushResult` gained `Targets []PushTarget` (`internal/notify/notify.go:281`). The
  notification-level status is derived in `mergePushResult` (`internal/notify/notify.go:992`): any `sent` target
  means `sent`; all-`skipped_online` means `skipped`; any other non-empty target set is
  `degraded` with the sender's gap (or `webpush_failed` when the sender names none). A
  sender that reports no targets (the native seam) keeps the pre-stage-3 status logic,
  so the extension cannot change an existing pusher's semantics.
- `pushPlan` keeps returning `web` for a service-worker client consumer; the webpush
  sender reports `webpush`, so the record's channel is the sender that handled it.
- The composite dispatcher lives in `internal/notify/composite.go`: `web` goes to the
  Web Push sender, `native`/`in_page` to the deployment's existing pusher, and an unrouted
  channel reports `pusher_unavailable`. A deployment with no VAPID triple passes
  `notify.ErrWebPushUnconfigured` and the web channel records `webpush_unconfigured`.
- The sender's account resolution is injected as `webpush.Options.AccountOfSession`
  (serve passes `GetSessionOwnership`, `CreatedByAccountID` first). `webpush_account_unresolved`
  covers both a resolver error and a zero account.
- The store gains two methods for the delivery path:
  `ListActiveNotificationDevices` (account-scoped, active only) and
  `MarkNotificationDeviceGone` (tenant+device scoped, writes only when still active, so a
  later operator disable keeps its `user` reason). Both run on PostgreSQL and SQLite.
- The 3072-byte cap truncates by whole runes and appends `…`, so the receiver can see a
  shortened text even without `truncated`; identifiers are never cut.
- The delivery-time endpoint check and the dial-time address check share stage 1's
  tables through `notify.ValidateDeliveryEndpoint` / `notify.ValidatePublicEndpointIP`.
  A rebind at delivery is a `failed` target, not a disable (only 404/410 disable).

### 4.2a Delivery lifecycle (review fix, PR #380)

The first stage-3 draft ran the whole fan-out inside `evaluate` under the caller's
request context while holding the per-notification lock. That was wrong in two ways,
both fixed here:

- **Context ownership.** `evaluate` (`internal/notify/notify.go:849`) now takes the claim in a short, lock-held phase
  and then fans out under `context.WithTimeout(context.WithoutCancel(ctx),
  Options.DeliveryTimeout)` (default `DefaultDeliveryTimeout`, 45s). The read path
  (`List`/`Get`) only triggers `SweepAsync` (`internal/notify/notify.go:799`), which starts one detached pass bounded by
  the same budget and returns immediately (`sweepBestEffort`). A `GET
  /v1/notifications` whose client disconnects therefore cannot consume a claim and
  drop the push; a slow push service cannot stretch a LIST response.
- **No network IO under the row lock.** `Ack`, `OpenURL` and `TrackDelivery` take the
  same per-notification mutex, so the lock now covers only the read plus the CAS
  claim. The fan-out is guarded by a separate per-process single-flight slot
  (`beginDelivery`/`endDelivery`, `internal/notify/notify.go:908`), which is what keeps a slow fan-out from being
  mistaken for a crashed process (and keeps a concurrent sweep from double-sending).
  `finishPush` (`internal/notify/notify.go:1059`) re-reads the row under the lock and merges the record, so an Ack that
  landed during the fan-out keeps `status=consumed` instead of being overwritten by
  the stale pre-fan-out copy.
- A pass the ticker or the background sweep starts is bounded by its context: rows it
  did not reach keep their unclaimed deadline and are picked up by the next pass.
  At-most-once is unchanged: one `ClaimPush`, one `Push` call per notification.

### 4.2 ClaimPush and crash semantics

- `evaluate` (`internal/notify/notify.go:688`) still calls `Store.ClaimPush` before the
  pusher. Concurrent sweepers and restarts are already serialized by the CAS.
- The webpush fan-out is inside that one claim (§4.2a for its context and lock
  discipline). If the process is `kill -9`ed after the
  claim and before `finishPush`, the successor's `ListDue` sees the claimed-but-unrecorded
  row and `deliverPush` writes `push_result_unknown` without calling the pusher. Some
  devices may have received the push; none is retried. This is at-most-once per
  notification, exactly the existing restart contract.
- A device 410 write and the push record are separate writes. If the process dies after
  disabling a device but before recording the push, the device stays disabled (correct)
  and the record becomes `push_result_unknown` (honest).
- No new notification-level state machine. `ClaimPush` remains the only claim.

### 4.3 Push record extensions

`internal/notify` gains additive fields, stored in the existing `notifications.push` JSON
(no new delivery table):

```go
type PushTarget struct {
    Kind       string    `json:"kind"`       // "device"
    ID         string    `json:"id"`         // device id
    Status     string    `json:"status"`     // sent|skipped_online|gone|unauthorized|...
    StatusCode int       `json:"statusCode,omitempty"`
    At         time.Time `json:"at"`
}

type PushResult struct {
    Channel  string
    Degraded bool
    Gap      string
    Targets  []PushTarget // new
}

type PushRecord struct {
    // existing Status/Channel/Degraded/Gap/Consumers/At
    Targets []PushTarget `json:"targets,omitempty"`
}
```

`finishPush` includes `targets` in the durable `notification.push_sent` event payload and
in the row. The plan channel from `pushPlan` stays `web`; when the webpush sender handles
it, it reports `Channel: "webpush"` and `deliverPush` records that. This is the only
visible channel-value change; alpha stage keeps no compatibility alias.

`View` gains a derived `Delivery` summary:

```json
"delivery": {
  "status": "pending|sent|degraded|skipped|consumed",
  "channel": "webpush",
  "gap": "",
  "attemptedAt": "2026-12-15T...",
  "counts": {"sent": 1, "skippedOnline": 1, "gone": 0, "failed": 0},
  "targets": [{"deviceId": "...", "status": "sent", "statusCode": 201}]
}
```

`delivery` is `pending` before the window and `consumed` when an ack consumed the
notification before a push was attempted; `push` remains for callers that read the raw
record. The list endpoint thus gets a stable summary without a second query.

### 4.3a Delivery summary (stage 4 implementation notes)

Shipped in `internal/notify/notify.go` (`deriveDelivery`, `View.Delivery`). Where the code
refines this section, the code is the truth:

- `delivery` is `pending` whenever the row has no record **and** no attempt; a claimed row
  with no record (the process died mid-push) is `degraded` with gap `push_result_unknown`,
  so the summary never disagrees with the record the successor writes.
- A recorded status is copied verbatim, so a crash row that already has
  `push_result_unknown` keeps it. `channel`, `gap` and `attemptedAt` come from the record;
  `attemptedAt` falls back to the row's `pushAttemptedAt` when the record's own `at` is zero.
- `targets` is always an array (never `null`) and carries only `deviceId`, `status` and
  `statusCode`. `counts` buckets every target: `sent`, `skippedOnline`, `gone` (404/410) and
  the residual `failed` (everything else, including `unauthorized`/`rate_limited`/
  `not_attempted`/`vapid_sign_failed`), so the four buckets always sum to `len(targets)`.
- An unset `counts` object is still serialized (`{"sent":0,…}`), as are `channel` and `gap`
  (empty strings), because every notification carries a fixed-shape summary; only
  `attemptedAt` is omitted until an attempt exists.
- Stage 1 redaction holds: no endpoint, `p256dh` or `auth` appears in the view; the
  stage-4 HTTP test asserts that over the raw response bytes.

### 4.4 Shutdown drain of detached sweeps (stage 4)

`WaitForSweeps` (unbounded, no drain) is a test seam only. The serve teardown calls
`WaitForSweepsContext(ctx)` after the HTTP shutdown and before the closers close the
store: `cmd/keel/serve.go` `drainNotificationSweeps` caps the wait at
`serveSweepDrainWindow` (5s), which is its own term in `serveTeardownBudget`
(`serveDrainWindow + serveSweepDrainWindow + serveShutdownTimeout + serveCloserBudget`),
so a slow drain cannot eat `serveStoreCloseReserve`. A pass that outlives the bound logs
one warning and is left to its own `DeliveryTimeout`; because the claim is durable, the
successor records `push_result_unknown` instead of re-pushing (at-most-once survives a
truncated drain). A completed drain logs `notification sweeps drained`.

`WaitForSweepsContext` first sets `draining` under `sweepMu`, then snapshots the active
pass counter: `SweepAsync` and the `Run` ticker loop check the flag under the same mutex
and refuse to start a new pass, so no pass can begin after the drain and no WaitGroup
Add-after-Wait race exists. Active passes (read-triggered async and ticker-driven) share
one counter; the last finish closes the idle channel the drain waits on.

The detached `SweepAsync` goroutine installs a `recover()` (review P3): a panic in the
store or the sender is logged (`notify background sweep panicked`, with the stack) and
kills only that pass. The in-flight guard is released by the deferred cleanup, so the next
read starts a fresh pass; the panicked row stays claimed-but-unrecorded and is recorded as
`push_result_unknown` by the next pass, never re-pushed.

## 5. HTTP read/write face

All routes live beside the existing notification routes in
`internal/harnessapi/notifications.go`; the access matrix is declarative in
`internal/accessgate/matrix.go`.

### 5.1 Subscribe

`POST /v1/notifications/devices` (`notification.write`)

```json
{
  "deviceId": "b7d1...",
  "platform": "web",
  "label": "Chrome on macOS",
  "endpoint": "https://fcm.googleapis.com/fcm/send/...",
  "keys": {"p256dh": "...", "auth": "..."}
}
```

The account is always `principal.AccountID`; the body cannot name another account.
Response `200 {"device": <DeviceView>}`. Repeated identical calls are idempotent; a call
with the same endpoint and a new device id re-keys the row (1.2).

### 5.2 List

`GET /v1/notifications/devices` (`notification.read`)

Query: `limit` (1–100, default 20), `cursor` (opaque keyset cursor over
`created_at DESC, device_id DESC`), `includeDisabled` (default `true`; `false` is the
old "active only" view), `activeOnly` as an accepted alias, `accountId` (requires
`account.read` or super admin), `all=1` (requires `account.read` or super admin).

The cursor sorts on immutable `created_at`, not mutable `last_seen_at`: a presence touch
during pagination must not move a row from page 1 to page 2. `last_seen_at` is still
returned for display.

Response:

```json
{
  "count": 2,
  "devices": [{
    "deviceId": "...",
    "accountId": "...",
    "platform": "web",
    "label": "...",
    "endpointHost": "fcm.googleapis.com",
    "userAgent": "...",
    "createdAt": "...",
    "lastSeenAt": "...",
    "online": true,
    "disabledAt": null,
    "disabledReason": ""
  }],
  "nextCursor": "..."
}
```

- Default scope is the caller's own account. A caller without `account.read` cannot widen
  it; `accountId` naming another account answers 403 (not 404, because the permission is
  the denial).
- `online` is `Hub.DeviceOnline`, i.e. any live session for that device, not necessarily
  the notification's session.
- Disabled devices remain visible so a 410 auto-disable is observable; `activeOnly=1`
  hides them for a delivery-target view.
- `endpointHost` is extracted server-side; `endpoint` and keys are never serialized.
- A malformed cursor answers 400; an unknown device id in the disable route answers 404
  within the caller's visible account scope.

### 5.3 Disable

`POST /v1/notifications/devices/{deviceId}/disable` (`notification.write`)

- Own account: allowed. Cross-account: additionally requires `account.manage` (or super
  admin); otherwise 403.
- Idempotent: already disabled returns 200 with the current row.
- Response `200 {"device": <DeviceView>}`; `disabledReason` is `user`.
- There is no hard delete in v1. A disabled row is the audit fact that the subscription
  existed and why it stopped; re-subscribe clears it. Account deletion cleanup is a
  follow-up.

### 5.4 VAPID public key

`GET /v1/notifications/vapid` (`notification.read`)

- Configured: `200 {"publicKey":"...","subject":"mailto:..."}`.
- Not configured: `503 {"code":"push_unconfigured", ...}`. This is a deployment fact, not
  "not implemented"; a client can show "this deployment has no push channel".

### 5.5 Notification delivery summary

`GET /v1/notifications` keeps its existing session-visibility filtering and adds the
derived `delivery` object (4.3) to each `View`. No new query parameters are required. The
raw `push` record remains so existing consumers are not broken.

## 6. Store interfaces and wiring

`internal/store` owns the SQL and dialect seam:

```go
type NotificationDeviceRecord struct {
    TenantID uuid.UUID; AccountID uuid.UUID
    DeviceID, Platform, Endpoint, P256DH, Auth, UserAgent, Label string
    CreatedAt, LastSeenAt time.Time
    DisabledAt *time.Time
    DisabledReason string
}

func (s *Store) UpsertNotificationDevice(ctx, record) (NotificationDeviceRecord, error)
func (s *Store) ListNotificationDevices(ctx, tenant, account uuid.UUID,
        includeDisabled bool, after *DeviceCursor, limit int) ([]NotificationDeviceRecord, string, error)
func (s *Store) ListActiveNotificationDevices(ctx, tenant, account uuid.UUID) ([]NotificationDeviceRecord, error)
func (s *Store) GetNotificationDevice(ctx, tenant, account uuid.UUID, deviceID string) (NotificationDeviceRecord, error)
func (s *Store) DisableNotificationDevice(ctx, tenant, account uuid.UUID, deviceID string, at time.Time, reason string) (NotificationDeviceRecord, error)
func (s *Store) MarkNotificationDeviceGone(ctx, tenant uuid.UUID, deviceID string, at time.Time) error
func (s *Store) TouchNotificationDevice(ctx, tenant, account uuid.UUID, deviceID string, at time.Time) error
```

- PostgreSQL statements live in `internal/store/notification_devices.go`; SQLite mirrors
  them in `sqlite_notification_devices.go` through `withTenantWrite`/`tenantDB`, exactly
  like `notifications`.
- `ListNotificationDevices` keyset: `WHERE tenant_id=? AND account_id=?` plus optional
  `disabled_at IS NULL`, `AND (created_at < ? OR (created_at = ? AND device_id < ?))`,
  `ORDER BY created_at DESC, device_id DESC LIMIT ?`; the cursor is base64url of the two
  values. The expanded predicate is used instead of a row-value comparison so PostgreSQL
  and SQLite run the same shape. The `includeDisabled`/`all` variants keep the ordering.
- `MarkNotificationDeviceGone` is idempotent and only writes when `disabled_at IS NULL`;
  a missing row is not an error (the device may have been deleted by an operator).
- `TouchNotificationDevice` is `UPDATE ... SET last_seen_at=? WHERE ... AND last_seen_at <
  ? - 5 minutes`; zero rows is success.
- The `notify.Store` interface is not widened: the device store is a separate seam on
  `notify.Service` (`Options.Devices`), so the existing notification store conformance
  suite stays valid. A nil device store answers 503 on the device routes and records
  `webpush_devices_unwired`/`webpush_no_devices` in delivery.

Wiring in `cmd/keel/serve.go`:

- `notify.NewService(Options{ ..., Devices: notifyDevices, Pusher: compositePusher })`.
- `webpush.NewPusher(webpush.Options{Devices: notifyDevices, Presence: hub,
  AccountOfSession: func(ctx, tenant, session) (uuid.UUID, error) {
      o, err := st.GetSessionOwnership(ctx, tenant, session)
      if err != nil { return uuid.Nil, err }
      if o.CreatedByAccountID != uuid.Nil { return o.CreatedByAccountID, nil }
      return o.AccountID, nil
  }, VAPID: vapidFromEnv(), Sender: httpSender})`.
- `compositePusher` dispatches `req.Channel == "web"` to the webpush pusher and `"native"`
  to the existing native pusher (if any). A channel with no implementation returns
  `degraded` with a named gap, never a fake success.
- `harnessapi.Config` gains the device service and the VAPID status seam; `httpapi.Config`
  already has the Hub for presence, and `streamEvents` uses it.

## 7. Migration and rollout

1. PostgreSQL: `schema.sql` is applied on boot; adding the table/indexes is additive. RLS
   is applied to `notification_devices` through `rlsTenantTables`; no data backfill.
2. SQLite: bump `tenantSpec.version` 27 → 28, add `{version: 28, statements:
   tenantSchemaV28}`, add the table to `requiredTables`, and extend the upgrade test that
   opens the last released schema. Existing rows are untouched.
3. Wire the feature behind the presence of VAPID config: without keys, the rest of the
   notification surface still works and the webpush route answers 503.
4. Rollback: stop serving the new routes and remove the pusher wiring; the table is inert
   and can stay (no destructive migration). Re-subscribing after rollback is idempotent.

## 8. Security

- Endpoint SSRF: HTTPS + public-address validation at subscribe, delivery, and dial time;
  no redirects; no userinfo; port 443 only. This is the same class of defense as the
  product BFF's `push-endpoint.mjs`, moved to the durable server.
- Secret handling: VAPID private key from env only; `p256dh`/`auth` never serialized;
  `endpoint` redacted to host. Logs include device id/status codes, never keys or full URLs.
- Permission boundary: `notification.write` gates subscription and disable; a viewer can
  manage its own devices, not another account's. Cross-account reads require
  `account.read`; cross-account disables require `account.manage`. Every query carries
  `tenant_id` and the account predicate; a foreign device is a 404 inside the visible
  account scope, and a forbidden cross-account action is a 403.
- Token routes (`open`/`pixel`) remain anonymous and unchanged; the new `/devices` and
  `/vapid` routes are not added to `notificationTokenRoute`.
- Payload integrity: AES-128-GCM with per-message salt; VAPID JWT `aud` bound to the
  endpoint origin. A 401/403 does not auto-disable devices (avoid a mass disable on a
  misconfigured key); it is visible in `targets`.

## 9. Tests

- Store (PG + SQLite, conformance-style):
  - upsert by device id, upsert by endpoint rebind, idempotent repeat, unique endpoint,
    tenant/account isolation, cursor pagination with mixed active/disabled rows,
    disable idempotence, gone idempotence, touch throttle.
  - SQLite v27→v28 upgrade; required table; tenant guard rejects a cross-tenant insert.
  - PG RLS: a foreign-tenant read returns zero rows (skipped when the test cluster cannot
    create roles, per the existing convention).
- Presence:
  - register/release refcount; two streams keep online; release one stays online;
    `DeviceOnline` = any session, `DeviceOnlineForSession` = only that session; no device
    id registers nothing; close releases.
- Webpush:
  - endpoint validator: https only, private/loopback/link-local/multicast rejected,
    public accepted, DNS rebinding dial check; redirect refused.
  - key validator: base64url strictness, 65-byte uncompressed point, off-curve rejected,
    auth length bounds.
  - RFC 8291 Appendix A vector; VAPID ES256 JWT claims/verification; payload truncation.
  - fake push service: 201, 410, 404, 401, 403, 413, 429, 500, timeout; per-device
    statuses; 410 writes `disabled_at`; online device `skipped_online`; two devices one
    online one offline.
- Notify service:
  - due notification with devices: one online one offline → one HTTP push, record `sent`
    + `skipped_online`; all online → `skipped`; no devices → degraded
    `webpush_no_devices`; unconfigured → `webpush_unconfigured`.
  - existing `TestRestartDoesNotRepush` and `TestCrashBetweenClaimAndRecordIsHonest`
    extended with a webpush target set; no pusher call after the claim.
  - duplicate `requestId` does not create a second notification.
- HTTP:
  - subscribe validation/redaction; list pagination/permissions/account scoping/disabled
    visibility; disable idempotence and cross-account 403; VAPID 200/503; notification
    list `delivery` summary; auth edge 401 for unauthenticated `/devices`.
  - accessgate route matrix covers the new routes; freeze/route coverage tests updated.
- Environment gates:
  - `gofmt -l .`, `go vet ./...`.
  - `go test ./internal/notify ./internal/webpush ./internal/store ./internal/harnessapi ./internal/httpapi ./internal/accessgate ./cmd/keel`.
  - `openspec validate keel-notify-devices --strict`.

## 10. Risks / trade-offs

- [Single browser profile, two accounts] → endpoint uniqueness rebinds the row to the last
  subscriber. The old account loses that delivery target; its other devices still work.
  The alternative is a 409 that requires explicit unsubscribe; open question 1.
- [Multi-replica presence is local] → a push may duplicate a live delivery on another
  replica. We prefer duplicate over loss; open question 2.
- [Crash after partial fan-out] → some devices may have received the push, some not; the
  record says `push_result_unknown`, no retry. This is the existing at-most-once contract,
  now visible per target.
- [Stdlib crypto] → implementation risk is contained by RFC vectors, negative tests, and
  review; a vetted library is the fallback; open question 3.
- [Session owner only] → shared-session viewers do not receive device pushes for a session
  they can read but do not own. Recipient fan-out by visibility is a follow-up.
- [401/403 does not disable] → a VAPID rotation leaves stale devices active until they
  re-subscribe or 410. The management read shows `unauthorized` targets so the operator can
  act.
- [Account deletion] → device rows have no FK cascade; v1 leaves them inert and requires a
  cleanup by account when account deletion lands. This is a data-retention follow-up, not
  a delivery-correctness issue.
- [`notification.write` semantic expansion] → the key now also manages delivery devices.
  The backend display name and the web permission catalog/locales are updated in the same
  change; grants are unchanged, and the risk stays high because a subscription controls
  where notification text is sent.

## 11. Open questions

1. Shared browser profile across accounts: rebind to the newest subscriber (proposed) or
   reject with 409 and require an explicit unsubscribe?
2. Multi-replica presence: accept local-only presence in v1 (duplicate risk), or require a
   shared presence channel before enabling webpush on PostgreSQL multi-replica?
3. Web Push crypto: standard-library RFC 8291/8292 implementation (proposed) or a pinned
   vetted third-party library?
