# Tasks: keel-browser-port

> Contract + mock slice delivered in PR #9/#10 (merged `1a73d1b4`): `internal/browserport`
> defines the closed command/outcome/error/evidence vocabulary, the trusted-invocation
> binding, the lease registry and the in-process mock, and the exported conformance suite
> runs against it. The wire handler (1.2), its host-side tests (4.2) and the edge-route
> registration (1.3) landed with `wire.go`/`wire_test.go` and
> `cmd/keel/browser_port*.go`; the host journal (3.3) landed with the PG/SQLite
> `browser_port_journal`, the `Journal` service and its store adapter. Sidecar env (1.6)
> and audit (3.5) are delivered: the wire writes one terminal `auth_events` row per
> command/lease/journal operation, journals `unknown_outcome` before releasing it and
> returns the host `journalId`; BU adapter implementation (5.1/5.2), test-gate 6.1 and
> review 6.3 remain open. Docs 5.3/6.2 are delivered (site contract page, Lens integration
> note, bid-pack limitation note); they record the BU adapter as not delivered and do not
> expose Omni names. The 1.3 edge route covers `POST /v1/browser-port/v1/commands`, and
> the design §1 journal read routes are wired: caller
> `GET /v1/browser-port/v1/journal/{journalId}` on the same edge-bypass secret + envelope
> surface and operator `GET /v1/admin/browser-port/journal/{journalId}` on the admin
> surface (see 3.6). The journal itself is not model-facing.

## 1. Contract and wire surface

- [x] 1.1 Add `internal/browserport` with the closed command set, control operations,
      request/result types, `accountRef`/`profileRef`/`leaseId`, `journalId`, evidence
      shape and the typed outcome/error vocabulary.
- [x] 1.2 Add the versioned loopback wire handler `POST /v1/browser-port/v1/commands` with
      the JSON schema, version/argument validation, request-size/deadline bounds and
      language-neutral error mapping.
      Evidence: `internal/browserport/wire.go` (`NewWire`, strict v1 JSON, 1 MiB body cap,
      1–300 s deadline bounds, closed per-command args matrix, 256-byte refs, loopback
      check, required plugin/tool audience, `heartbeat` mapped to `Port.Heartbeat`, HTTP
      status per typed code) and `wire_test.go`. The requestId idempotency cache remains
      host work (design §2).
- [x] 1.3 Authenticate the wire surface as an explicit edge-bypass route evaluated before
      `machinePrincipal`, in the same shape as the board bridge: constant-time per-process
      service secret plus a verified `keel.invocation` envelope (archived
      `plugin-trusted-context`). Never accept identity from arguments, a human session, a
      bot key or CSRF; fail closed without both factors.
      Evidence: `cmd/keel/browser_port.go` builds the v1 handler with
      `plugincontext.NewServiceSecret` (generated at boot, held in memory, never logged)
      and the sidecar verifier; the audience is derived at boot from the one sidecar
      manifest declaring both env names and exactly one trusted tool (no match leaves the
      route unarmed; ambiguity is a startup error), and production binds the fail-closed
      `adapter_unavailable` port while the in-process mock is an explicit
      `KEEL_BROWSER_PORT_MOCK` dev/test opt-in. `cmd/keel/serve.go` shares the signer's
      nonce registry, mounts the handler on the API mux beside the board routes, and
      owns the callback listener before any later constructor can fail.
      `cmd/keel/auth.go` forwards the command `POST /v1/browser-port/v1/commands` and
      the caller journal `GET` before `machinePrincipal` (task 3.6); both the edge and `internal/browserport/wire.go` require a
      loopback Host and peer. `cmd/keel/browser_port_auth_test.go` covers the mock and
      fail-closed adapters, manifest audience derivation, wrong secret/missing or foreign
      plugin/tool envelope, session/bot-key refusal, non-loopback Host/peer, non-edge
      path/method, unarmed host, per-process secret uniqueness and cross callback/wire
      envelope single use. The sidecar env injection is 1.6.
- [x] 1.4 Define bounded HTML/text limits, SHA-256 evidence hashing and flat
      screenshot/download fields with `htmlRef`/`textRef` truncation; evidence bytes are
      adapter-local and lease-scoped, never host-persisted or retrievable over the wire.
- [x] 1.5 Do not add a model-facing `browser` tool in v1. A future model surface requires a
      separate change with a closed schema and a default-profile binding, not an argument
      sanitizer.
- [x] 1.6 Inject `KEEL_BROWSER_PORT_URL`/`KEEL_BROWSER_PORT_SECRET` only into a sidecar
      whose manifest lists both names in `entry.env`; fail activation when only one is
      listed. No args-only identity and no anonymous profile; fail closed when the port is
      not configured.
      Evidence: `cmd/keel/browser_port.go` derives the loopback wire URL from the bound API
      listener and generates the per-process secret before `manager.Boot`;
      `cmd/keel/serve.go` puts both values in the sidecar `HostEnv` and configures a
      host-env group, so only a manifest declaring both receives them and a partial
      declaration fails activation (the manager records `failed` + diagnostics + audit).
      The audience is still derived from the one declaring manifest after Boot and the
      handler is built with the same secret, closing the 1.3 review P2 ordering gap
      without a sidecar restart. Tests: `cmd/keel/browser_port_env_test.go` (boot-time
      injection, later activation/restart path with the same secret, partial-declaration
      failure, undeclared values stripped and route unarmed, secret absent from logs) and
      `internal/harnessext/plugin_sidecar_test.go` (all-or-nothing host-env group, error
      names the missing name and never carries a value). The wire protocol and 3.5/5.x
      are unchanged.
      Post-review hardening (PR #41 P2): only `kind: sidecar` manifests may consume the
      group (a webview backend is refused at activation), the loader verifies the actual
      `HostEnv` values exist before spawn (a fully declaring manifest fails when a boot
      has no generated value), the URL derives from the bound listener address, and
      duplicate `entry.env` names are a manifest error. Residual:
      `HostEnvGroupConsumer` is still one global predicate; multiple value groups with
      different consumers would need an API extension (this change has one group).

## 2. Identity and lease

- [x] 2.1 Bind tenant/Bot/account/session/tool-call id from the envelope; all five are
      mandatory; reject supplied identity/ref overrides with `policy_denied`.
- [x] 2.2 Implement opaque `accountRef`/`profileRef` handling and the lease registry keyed
      by tenant/account/profile; caller identity is checked on lookup but is not part of
      the key; refuse a ref under another tenant/account.
- [x] 2.3 Enforce one active lease per profile, bounded TTL plus the separate
      `Port.Heartbeat` control, `profile_busy` with `retryAfterMs`, `lease_lost` on
      expiry/restart and idempotent release/close.
- [x] 2.4 Ensure leases are ephemeral and no in-flight side effect is replayed after an
      adapter restart.
- [ ] 2.5 Do not implement or enforce a global one-account-one-profile rule; document that
      the rule belongs to Lens's domain.

## 3. Human, outcomes, journal and evidence

- [x] 3.1 Implement `needs_human` (login/2fa/captcha/consent) with `windowVisible`, expiry
      and `resume` re-observation; no credential capture; headless returns `unsupported`.
      Focus is a non-contract adapter behavior, not a result field.
- [x] 3.2 Implement `timeout` with `phase` + `attempted`, idempotent `cancelled` and
      terminal `unknown_outcome`; block automatic retry of side-effecting commands.
- [x] 3.3 Add the `browser_port_journal` table (PostgreSQL and SQLite), write only
      `unknown_outcome`/reconciliation rows with a host-assigned `journalId`, add the
      trusted caller/operator read path and a 30-day default purge (7–90 configurable);
      never store page bodies, form values, blob refs or credentials.
      Evidence: `internal/store/browser_port_journal.go` (row/validation, PG SQL,
      `RecordBrowserPortJournal`, caller/operator reads, `ReconcileBrowserPortJournal`,
      `PurgeBrowserPortJournal`), `sqlite_browser_port_journal.go` (parity, tenant-file
      writes), PG `schema.sql` + SQLite tenant schema v16 (`browser_port_journal`, the
      `outcome = 'unknown_outcome'` CHECK, purge/created indexes), `rls.go` registration,
      `internal/browserport/journal.go` (host-assigned `bpj_...`, unknown-only,
      7–90-day retention validation, caller binding, operator reads, reconciliation) and
      `internal/browserport/storeadapter` (the only store binding; business layer builds
      no SQL). Tests: `browser_port_journal_test.go` (PG schema/RLS/reads/purge),
      `browser_port_journal_sqlite_test.go` (SQLite schema/guard/reads/purge),
      `sqliteadapter/schema_v16_test.go` (v15 → v16 upgrade), `journal_test.go` (business
      rules, sensitive-field absence) and `storeadapter/storeadapter_test.go` (SQLite
      round-trip). The HTTP read routes are task 3.6; 3.5 owns command audit. The journal
      itself is not model-facing.
- [x] 3.4 Implement evidence capture, bounded text/HTML, redaction of password/cookie/
      auth/CSRF-shaped values and fail-closed redaction.
- [x] 3.5 Audit every command/resume/lease/journal operation with the required fields and
      evidence hashes.
      Evidence: `internal/browserport/audit.go` defines the closed `browser_port.command`,
      `browser_port.lease` and `browser_port.journal` kinds, the identifier-only
      `AuditEvent` (tenant/Bot/account/session/tool-call, plugin/adapter,
      accountRef/profileRef, command/outcome/error code/phase/attempted, duration,
      leaseId/journalId/requestId, reconciliation/purge counters and the five evidence
      SHA-256 digests), validation and the fail-closed `Auditor`.
      `internal/browserport/storeadapter/audit.go` is the only binding: it appends one
      `auth_events` row per event (no parallel table) with a fixed detail whitelist and the
      existing tenant-scoped audit reads. `wire.go` writes the terminal command row and
      the acquire/release/close rows (acquire falls back to `result.Lease.LeaseID`), writes
      heartbeat rows, and journals `unknown_outcome` before releasing it and returning the
      host `journalId`; terminal audit/journal writes use a detached bounded context
      (`context.WithoutCancel` + 5 s) so a canceled request/deadline cannot suppress them,
      and any real audit write failure withholds the result as a non-retryable
      `adapter_unavailable`. Lease expiry/lost transitions are peeked and each event is
      acknowledged only after its audit row is durable, so a ledger failure retains the
      failed and later events for retry and logs their identity; the host runs a 30 s idle
      sweep and every command/heartbeat drains, so natural expiry is audited without a
      later command. `journal.go` audits record/caller-read/operator-read/list/reconcile/
      purge including failed attempts (not_found/policy_denied/invalid_request/
      adapter_unavailable) and refuses the operation when its audit row fails; joined
      errors never hide the original reason. The design §6 audit paragraph and the spec's
      attributable-action requirement pin the detached/fail-closed/retained-event rules.
      Tests: `internal/browserport/wire_audit_test.go` drives every command plus
      heartbeat/release/close/expiry, needs_human/timeout/cancelled, unknown-outcome
      journalling, tenant attribution, no-page-content, max-lifetime and expired-release
      paths; `wire_persist_test.go` proves canceled-request journal/audit writes,
      multi-event partial drain retention and natural-expiry sweep; `journal_audit_test.go`
      covers every journal operation and its failure path; `lease_audit_test.go` covers
      registry expiry/loss and mock peek/ack; `internal/browserport/storeadapter/audit_test.go`
      pins the field mapping and failure propagation; `storeadapter/audit_sqlite_test.go`
      proves SQLite auth_events persistence, tenant isolation and the operator read
      projection; `cmd/keel/browser_port_auth_test.go` covers the host wiring and its
      fail-closed behaviour; `cmd/keel/browser_port_sqlite_test.go` exercises the
      production auditor/journal constructors over a real SQLite store. Sensitive page
      bodies, form values, cookies and credentials never enter the event or the detail map.

- [x] 3.6 Wire the journal HTTP read routes from design §1/§5: caller
      `GET /v1/browser-port/v1/journal/{journalId}` (same loopback edge-bypass secret and
      verified caller binding; foreign/missing row is `not_found`) and operator
      `GET /v1/admin/browser-port/journal/{journalId}` (operator credential + tenant
      scoping). Every read writes the `browser_port.journal` audit row and fails closed
      when it cannot.
      Evidence: `internal/browserport/journal_http.go` (`WireJournalPrefix`,
      `WireInvocationHeader`, `Wire.ServeJournalHTTP`, header-envelope verification through
      the read-only wire authentication path (`VerifyReadOnly`: structure, signature,
      expiry, audience, permissions, Bot id and the five-field binding without consuming or
      requiring nonce liveness so a sidecar can read the row its own command just
      journalled; the command POST keeps `VerifyAndConsume` and refuses replay),
      `ForCaller` call, error mapping not_found/invalid_request/
      adapter_unavailable), `internal/browserport/wire.go` (`authenticateReadOnly`),
      `internal/plugincontext/verify.go` (`VerifyReadOnly`/`verifyFactors` shared factor
      checks), `cmd/keel/browser_port.go` (`browserPortRoute` GET journal
      arm, `browserJournalHandler`), `cmd/keel/auth.go` edge bypass (existing
      `browserPortRoute` branch covers both routes) and `cmd/keel/serve.go` mounts the
      journal handler beside the command wire; `internal/harnessapi/browser_port_journal.go`
      (`GET /v1/admin/browser-port/journal/{journalId}` with `requireAdminCredential`, tenant
      from `X-Tenant-ID`/`?tenantId=`, `ForOperator`), `internal/harnessapi/api.go`
      `BrowserPortJournal` config seam, `internal/harnessapi/tenancy.go` route registration
      and `internal/accessgate/matrix.go` `ModeOperator` declaration. Store adapter maps
      SQLite `ErrNoTenant` to `ErrJournalNotFound` for foreign tenants
      (`storeadapter/storeadapter.go`). Tests: `internal/browserport/journal_http_test.go`
      (secret/envelope/loopback/method/path contract, binding mismatch fail-closed,
      command POST → journal GET with the same envelope (the real sidecar flow; exact
      `unknown_outcome` journalId read), command POST replay still refused, opaque
      `accountRef`/`profileRef` present and identifiers-only audit rows, audit/journal
      failure, error mapping), `internal/plugincontext/envelope_test.go` (`VerifyReadOnly`
      factor checks and non-consumption), `cmd/keel/browser_port_journal_test.go` (edge bypass on/off,
      wrong binding/factors, loopback, route scope) and
      `internal/harnessapi/browser_port_journal_test.go` (operator credential, tenant
      scoping, audit rows, unwired fail-closed, SQLite round-trip). Docs updated
      (`site/docs/harness/browser-port.md` §6.1, zh mirror, harness index EN/zh,
      `docs/LENS-BROWSER-INTEGRATION.md`, `docs/LENS-BID-PACK-LIMITATIONS.md`).

## 4. Mock and conformance

- [x] 4.1 Implement the in-process mock adapter with scripted pages, human states, every
      command and every typed outcome.
- [x] 4.2 Add the host-side wire handler tests for the edge-bypass secret and envelope; the
      in-process mock is not a wire server.
      Evidence: `wire_test.go` covers missing/wrong secret, missing/tampered envelope,
      replay consumption, open/read/heartbeat against the mock, version/command/lease/
      args/deadline validation, identity-in-args rejection and the body cap.
- [x] 4.3 Add a conformance suite reusable by a real adapter and the in-process mock;
      include cross-account, lease, human, timeout/cancel/unknown, evidence and redaction
      cases. Journal persistence is host-side, not an adapter responsibility.

## 5. BU adapter boundary (follow-up)

- [ ] 5.1 Map the existing loopback BU bridge to BrowserPort using the archived
      `plugin-trusted-context` envelope (already landed); no args-only fallback.
- [ ] 5.2 Keep Omni commands/profile ids/errors internal to the adapter; pass the same
      conformance suite and wire contract.
- [x] 5.3 Document that CA certificates/USB keys are unsupported and record the limitation
      for the Lens bid pack; the bid-pack deliverable remains Lens-owned.
      Evidence: `docs/LENS-BID-PACK-LIMITATIONS.md` records CA/USB as explicit
      `unsupported` with no partial flow (`internal/browserport/contract.go:169` accepts the
      value syntactically; `internal/browserport/mock.go:695` returns the typed refusal),
      the Lens-owned "one account, one profile" rule, and the offline
      queue/platform-change-detection scope as Lens Core. `docs/LENS-BROWSER-INTEGRATION.md`
      carries the same issue #4 disposition for the integration contract. Neither note
      claims the BU adapter is delivered.

## 6. Verification and docs

- [ ] 6.1 Unit/integration tests: wire schema/version, identity binding, lease contention,
      human focus/resume, timeout/cancel/unknown, journal read, evidence hashing/redaction
      and audit fields.
- [x] 6.2 Update the BrowserPort section of `site/docs/harness/`, the Lens browser
      integration note (including the issue #4 offline-queue/platform-change disposition)
      and the bid-pack limitation note.
      Evidence: `site/docs/harness/browser-port.md` (+ the `zh` mirror required by the
      parity gate) documents the wire, identity/envelope, lease, typed outcomes, evidence,
      journal/audit, mock adapter, static assembly, the absent model-facing tool and the
      CA/USB/offline-queue limits; the harness sidebars and index link it in both
      languages. `docs/LENS-BROWSER-INTEGRATION.md` is the integration note (calling
      convention, identity mapping, retry matrix, issue #4 disposition, BU adapter
      boundary); `docs/LENS-BID-PACK-LIMITATIONS.md` is the bid-pack limitation note.
      `docs/PLUGIN-EXTENSIBILITY.md` §4.2 cross-references the same contract. All notes
      state that 5.1/5.2 depend on the existing loopback Omni bridge outside this
      repository, that the contract exposes no Omni names, and that the BU adapter is not
      delivered. Verified with `pnpm --dir site build` (Vitepress + parity + link + citation
      + EN-CJK gates) in this change; tasks 6.1/6.3 remain open.
- [ ] 6.3 Run `go test` affected packages, `go vet`, `openspec validate keel-browser-port
      --strict`; independent review P0/P1=0.
