# Tasks: keel-notify-evidence

> Follow-up of `keel-notify-devices` (#349): the three acceptance tasks that
> needed environment the stage PRs did not have (6.2/6.3/6.4), plus its archival
> (7.2). No production code and no spec delta (`.openspec.yaml` sets
> `skip_specs: true`). Every step below records the real command output and the
> path of the evidence it produced.

## 1. PostgreSQL dual implementation (keel-notify-devices task 6.2)

- [ ] 1.1 Start a throwaway PostgreSQL cluster under the project port window
      (13600-13799), register the port in the fde2e `PORT.md` board first, and
      record the cluster's `data` directory, port and PID.
- [ ] 1.2 Run the dual-implementation suites against it:
      `KEEL_TEST_DSN=... go test -count=1 -v ./internal/store ./internal/notify
      ./internal/harnessapi` and keep the raw output. The notification-device PG
      wrappers and the notification PG conformance must appear as `PASS` (a
      `SKIP` is a failure for this task, not a pass).
- [ ] 1.3 Stop the cluster, drop its data directory, and prove the port is
      released (`lsof` empty) and the process is gone. Record all of it in the
      report.

## 2. End-to-end browser/client evidence (keel-notify-devices task 6.3)

- [ ] 2.1 `scripts/keel-notify-e2e/run.sh`: build the pinned `cmd/keel`, package
      the web client (`nsh package --target web`), write a throw-away layered
      serve project (SQLite + `auth=local-only` on a 13600-13799 port), and start
      a real `keel serve`.
- [ ] 2.2 `scripts/keel-notify-e2e/e2e.mjs`: through the real HTTP surface,
      subscribe two devices (one that keeps a session SSE stream open, one that
      stays offline), read the VAPID key, list the devices and disable one.
- [ ] 2.3 The push delivery leg: drive the product's real `notify.Service` +
      `webpush.Pusher` with an injected resolver pointed at a fake push service
      (the seam `internal/webpush/transport_test.go` already documents). Assert
      the online device receives no HTTP request (skipped_online) and the
      offline device receives exactly one; a 410 disables the device
      (`disabledReason=push_gone`); `kill -9` + restart produces no second
      push (`push_result_unknown`).
- [ ] 2.4 The browser leg: drive the real settings devices page in the packaged
      web client against the real `keel serve` (a screenshot per step) and the
      real session SSE stream. Record the explicit exemption for a browser
      service-worker `push` event (no FCM/VAPID credential, no `nsh` public
      service-worker entry) instead of pretending it ran.
- [ ] 2.5 Generate `report.html` + `steps.json` from the script (never
      hand-written), with `UNCOVERED=0` or a per-item written exemption, plus a
      `receipt.json` naming the commit, the ports, the PIDs and the cleanup
      assertions.

## 3. Security negative controls (keel-notify-devices task 6.4)

- [ ] 3.1 Over the real HTTP surface: a private-network endpoint, an off-curve
      `p256dh`, a malformed `auth`, and a wrong VAPID key pair must be refused
      (400 at subscribe; 401/403 classification at delivery; the boot refusal for
      a mismatched triple).
- [ ] 3.2 Grep every response body the lane saw and the whole server log for
      `p256dh`, `auth`, the full endpoint path and the private VAPID key. Record
      zero hits, with the exact grep expression and the byte counts.

## 4. Archival (keel-notify-devices task 7.2)

- [ ] 4.1 Tick the completed items in `keel-notify-devices/tasks.md`
      (6.2/6.3/6.4/7.1/7.2) and cite this change's evidence paths.
- [ ] 4.2 `openspec archive keel-notify-devices` into
      `openspec/changes/archive/2026-12-16-keel-notify-devices/` and merge its
      delta into `openspec/specs/harness-core/spec.md`; confirm the merged
      requirements are byte-equal to the deltas.
- [ ] 4.3 Update `openspec/changes/MAINLINE.md` with the delivered/archived
      entry and this follow-up's anchor.
