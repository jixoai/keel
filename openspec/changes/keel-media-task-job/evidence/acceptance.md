# acceptance: keel-media-task-job

## Contract tests (automated, green)

| Suite | Tests |
|---|---|
| `internal/mediaadapter` `TestTaskJob*` | submit/poll/complete, processing, failed, cancelled, timeout-retains-task-id, submit-never-retried, transient-poll-retry, poll-401/404-reporting, result-expiry, adapter download+persist, reference streaming, reference-without-store fail-closed, bounded status body, submit/status envelope variants, video/image submit/poll, journal replay+concurrent resume, journal/call-id/session required, validation-before-reserve, failed/cancelled/code/nested submit envelope key redaction, 32 MiB streamed result `TotalAlloc`, 4 MiB reference streaming `TotalAlloc`, slow-submit lease handshake, production-default wait, no-lease short-budget refusal, empty-result refusal |
| `internal/mediawiring` `TestTaskJobWire*`, `TestLegacyWires*` | wire selected from provider config, artifact MIME from the download, task-route-missing fail-closed with task id, reference streamed into `image_urls`, schema has no wire/model argument, legacy document unchanged (sync image + openai-videos job path) |
| `internal/modelcfg` `TestAPIMediaWire*` | token vocabulary accepted/refused, non-media family refused at resolution, `ProviderView.API.Wire` carries the fact |

## Independent review follow-up (PR #232)

The first review result was **需修，0 P0 / 3 P1 / 2 P2**. The branch now covers:

- **P1-1 image replay billing guard**: `ImageTool.Execute` forwards the durable
  tool call id; `TaskJobImageProvider` validates inputs, reserves the journal,
  submits once, writes the task id, then polls. Sequential and concurrent replay
  tests assert exactly one submit.
- **P1-2 key redaction**: failed/cancelled `error.code`+`message`, submit error
  envelopes (including nested `data.error`) are sanitized with the provider key.
- **P1-3 streamed result persistence**: `HTTPFetcher.FetchTo` feeds
  `LayerFSStore.PutStream`; a 32 MiB result URL is persisted through the
  production fetch/store types while `TotalAlloc` stays below half the asset.
- **P2-1 validation before reserve**: a rejected reference set leaves no journal
  record, and the same tool identity succeeds after correction.
- **P2-2 allocation regressions**: a 4 MiB reference image must stream through
  `writeMediaInputJSON`; the no-journal test now uses a valid identity and
  asserts `KindConfig` plus the journal reason.

### Mutation checks (each must turn the named regression red)

| Mutation | Expected failing regression |
|---|---|
| bypass image journal reservation | `TestTaskJobImageReplayResumesWithoutResubmitting` (2 submits), `TestTaskJobImageConcurrentReplaySubmitsOnce` (6 submits) |
| force the old whole-file download path | `TestTaskJobResultStreamsToLayerFSWithoutWholeFileBuffer` (67,355,816 bytes allocated for a 33,554,432-byte asset) |
| remove the API key from task-job sanitizers | `TestTaskJobFailureSecretsAreSanitized`, `TestTaskJobSubmitEnvelopeSecretsAreSanitized` (raw key in message) |
| replace streamed reference encoding with `io.ReadAll` + `EncodeToString` | `TestTaskJobReferenceEncodingDoesNotBufferWholeBlob` (26,787,440 bytes allocated for a 4 MiB blob) |
| remove the submit lease | `TestTaskJobImageConcurrentReplaySlowSubmitResumes` (50 ms budget + 150 ms submit must resume) |
| remove the reservation-time lease | `TestTaskJobImageReplayWaitsWhenReservationPrecedesSubmit`, `TestOpenAIVideoJobConcurrentReplayWaitsOutReservationWindow` (winner gated between Reserve and BeginSubmit) |
| treat an unreadable lease as missing | `TestTaskJobJournalUnreadableLeaseKeepsWaiting` |
| restore the old 5s default reserve wait | `TestTaskJobJournalDefaultWaitFollowsContextDeadline` (fake clock sees 5s instead of the 10s context deadline) |
| let `PutStream` accept an empty body | `TestLayerFSPutStreamRejectsEmptyObject`, `TestTaskJobImageEmptyResultIsRejected` |

All mutations were applied locally, observed red, and reverted; the working
tree was re-run green after restoration.

## Second independent review follow-up (PR #232)

The second review result was **需修，0 P0 / 1 P1 / 1 P2**:

- **P1 reserve-wait window**: `LayerFSVideoJobJournal` now uses the caller's
  job-context deadline (15-minute fallback) instead of a 5s default. The
  task-job (and legacy video-job) winner writes a `VideoJobSubmitLease` marker
  for its submit budget; a concurrent waiter with a shorter `ReserveWait`
  keeps polling while that lease is live, then resumes the journaled task id.
  The lease is published at reservation time (before the reservation fsync),
  because a Windows `FlushFileBuffers` can take seconds; `BeginSubmit` then
  refreshes it for the actual submit window. A creating record with no lease
  still fails closed at the configured budget and never submits. Regressions:
  50ms budget + 150ms blocked submit, a 5.5s
  submit under the production default, a fake-clock assertion that the default
  follows a 10s context deadline instead of the old 5s, a no-lease 20ms
  budget that fails closed without a second submit, and a winner gated between
  Reserve and BeginSubmit on both the task-job and legacy video wires. Windows
  CI also showed a second failure mode at a 5s test `JobTimeout`: six callers
  polling the journal every 1ms starved the winner's fsyncs. The concurrency
  tests now use a 30s budget and a 5ms journal poll (still far below the
  production 15-minute/25ms), so they exercise the handshake rather than
  Windows I/O throughput. Windows also raised a transient-sharing violation
  while the lease was atomically renamed; the lease read is now tri-state and
  only a definitive `fs.ErrNotExist` counts as "no lease".
- **P2 empty artifacts**: `PutStream` now rejects a zero-byte body before
  spooling (and keeps a post-spool `size == 0` guard), matching `Put`'s
  `artifact bytes are empty` semantics. Both the direct store path and the
  task-job adapter path are covered.

## Real provider E2E

**BLOCKED (credential not on disk).** See `provider-real-facts.md`. The Owner-attested
real results are recorded there and explicitly marked as not produced by this change.
No fake or fabricated artifact is presented as a real generation.

## Gates

Recorded at the end of the branch; see the commit body / PR.

## Harness self-test (fake loopback provider, not real)

`scripts/media-task-job-e2e.sh` was smoke-tested against a local loopback fake
that answers the documented submit/poll shapes (`/images/generations`,
`/videos/generations`, `/tasks/{id}`, `/out.png`, `/out.mp4`):

- exactly 2 submits total (one image, one video), 4 polls, both terminal;
- image evidence: 1024×1024 PNG, sha256 and byte size computed from the layerfs
  artifact;
- video evidence: MP4 container probe read 1280×720 and 5000 ms from the
  synthetic `mvhd`/`tkhd`; sha256 and byte size from the artifact.

This proves the harness wiring (provider construction, artifact persistence,
hash/dimension/duration probing) but is **not** a real-provider result and is
not presented as one.
