# Proposal: keel-notify-evidence

> Follow-up of [keel-notify-devices](../keel-notify-devices/proposal.md) ·
> Issue: [jixoai/keel#349](https://github.com/jixoai/keel/issues/349) ·
> Baseline: `main` @ `f0798098` (stage 4) · Date: 2026-12-16

## Why

All four delivery stages of `keel-notify-devices` are merged (stage 4 =
`f0798098`, PR #397). Three acceptance tasks were left open because they need
environment the earlier PRs did not have:

- **6.2 PG dual implementation**: the `internal/store` / `internal/notify` /
  `internal/harnessapi` PostgreSQL suites skip without `KEEL_TEST_DSN`, and no
  prior run recorded a real database output for the device table.
- **6.3 E2E browser/client evidence**: the delivered UI is the settings page and
  the SSE path, but the script-generated HTML report was explicitly deferred
  ("E2E 浏览器 HTML 报告（6.3）留给下一步").
- **6.4 security negative controls**: the unit tests cover the policy, but no
  run recorded the negative controls *over the real HTTP surface* with a log and
  response grep for `p256dh` / `auth` / full endpoint / private key.
- **7.2 archival**: the change cannot be archived until 6.2-6.4 are settled, and
  the delivered requirements are still only a delta under `changes/`.

## What Changes

No production code and no behavior change. This change produces the missing
acceptance evidence and performs the archival:

1. **A real PostgreSQL run** against a throwaway cluster under the project's
   13600-13799 window: `KEEL_TEST_DSN=... go test -count=1 ./internal/store
   ./internal/notify ./internal/harnessapi`, with the device suites actually
   executing (not `SKIP`), the cluster stopped and dropped afterwards, and the
   port/host released and recorded.
2. **A script-generated E2E report** (`scripts/keel-notify-e2e/`) that drives a
   real `keel serve` build and the real packaged web client:
   - two subscriptions through the real management API and the real settings
     devices page (online device keeps its session SSE stream open, offline
     device has none);
   - a due notification: the online device receives only SSE, the offline device
     receives exactly one push;
   - a 410 answer leaves the device `disabledReason=push_gone` and the
     management page renders it disabled;
   - `kill -9` then a restart produces no second push (`push_result_unknown`).
   The push destination is a **test-process fake push service** reached through
   the product's own `webpush.NewPusher` resolver seam. No production test back
   door is added; the browser lane drives only UI/SSE real paths and the push
   arrival is evidenced by the fake service's request log.
3. **Security negative controls over the real HTTP surface** and a byte-for-byte
   grep of every response body and the server log for the exact material values
   the run generated (`p256dh`, `auth`, the private VAPID key, full endpoints;
   the VAPID public key is public only in its own route and is recorded
   separately).
4. **Archive `keel-notify-devices`** into `openspec/specs/harness-core/spec.md`
   with `openspec archive`, tick the evidence tasks with their paths, and update
   the `openspec/changes/MAINLINE.md` board.

## Impact

- Affected specs: none (the delta already lives in `keel-notify-devices` and is
  merged into `harness-core` by this change's archive step).
- Affected code: `scripts/keel-notify-e2e/**` (new evidence lane),
  `.agents/reports/keel/2026-12-16/notify/**` (generated report, at the main
  repo's report root), and `openspec/**`.
- Risk: none to the runtime. The one thing that could hide a defect is a test
  seam that bypasses the product's own delivery path; the lane therefore calls
  `webpush.NewPusher` with only `Resolver`/`Sender` replaced, which is exactly
  the seam `internal/webpush/transport_test.go` already documents.

## Environment note (why the browser lane's push leg is a process-level fake)

This machine resolves every public hostname to a `198.18.0.0/15` address (a
transparent proxy's fake-IP range). `198.18.0.0/15` is in the product's push
endpoint deny table (`internal/notify/devices.go:375`), so a real `keel serve`
here correctly refuses any public-looking endpoint at subscribe time and would
refuse to dial it at delivery time. That is the designed SSRF policy working,
not a defect. The lane therefore splits the evidence honestly:

- the **subscription and management** legs use the real HTTP surface against
  endpoints the product accepts (loopback-literal subscription requires the
  delivery-time policy bypass, so the fake service is addressed by the injected
  resolver rather than by a real public host);
- the **push delivery** leg runs the product's real `notify.Service` +
  `webpush.Pusher` in-process with an injected resolver standing in for DNS, and
  the fake service's request log is the evidence;
- the **browser** leg drives the real web client for the UI/SSE facts only.
  A real service-worker `push` event in the browser is **explicitly exempted**
  with its reason (no FCM/VAPID credential and no `nsh` public/service-worker
  entry), and the exemption is printed in the report.

The report records all of this, so a reviewer sees which leg is real and which
is exempted instead of reading a script that pretends.
