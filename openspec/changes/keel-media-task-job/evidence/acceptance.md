# acceptance: keel-media-task-job

## Contract tests (automated, green)

| Suite | Tests |
|---|---|
| `internal/mediaadapter` `TestTaskJob*` | submit/poll/complete, processing, failed, cancelled, timeout-retains-task-id, submit-never-retried, transient-poll-retry, poll-401/404-reporting, result-expiry, adapter download+persist, reference streaming, reference-without-store fail-closed, bounded status body, submit/status envelope variants, video submit/poll, video replay resume, video journal required, video terminal failure |
| `internal/mediawiring` `TestTaskJobWire*`, `TestLegacyWires*` | wire selected from provider config, artifact MIME from the download, task-route-missing fail-closed with task id, reference streamed into `image_urls`, schema has no wire/model argument, legacy document unchanged (sync image + openai-videos job path) |
| `internal/modelcfg` `TestAPIMediaWire*` | token vocabulary accepted/refused, non-media family refused at resolution, `ProviderView.API.Wire` carries the fact |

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
