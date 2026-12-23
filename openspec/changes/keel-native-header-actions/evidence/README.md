# Evidence — keel-native-header-actions (#603)

Pinned environment at capture: nsh 0.10.1 (`b799cb0`), `third_party/nsh-solid-glass`
`sg-v2.2.0` (`731782b`). **Resolution (2026-12-23):** `sg-v2.3.0` (`eaa9a67`) + nsh
0.11.0 (`02c8f4f`) ship the upstream fix (sg#141 / PR #144); on the
`chore/sg-v2.3.0-bump` pin the same command is green (`exit 0`, `1 passed, 0 failed`,
test line 13.2 s, log 15.7 s). The committed PNGs/logs belong to the red/green
evidence run at `sg-v2.2.0`; the resolution run re-captured the six panel screenshots
byte-differently (`2048×...` window state) and those were not committed here (the
test rewrites these files in place, so a native run on the new pin dirties them).

Provenance: branch `fix/603-header-buttons` was cut from `origin/main` `4b2d5efcb`.
The command logs below were captured on branch commit `65b90831e` (pre-rebase; the
`before`/`after` snapshots were taken there). The branch was then rebased onto
`origin/main` (`358424064`, later `4c127d8d9`) without content change to the relevant
tree; subsequent commits only touched change docs, `scripts/web-tests-shards.json` and
a 3-line comment in the native test:

```
git diff 4b2d5efcb 65b90831e -- web/src/screens third_party/nsh-solid-glass web/nsh.json
git diff 4c127d8d9 HEAD  -- web/src/screens third_party/nsh-solid-glass web/nsh.json
```

The only difference between the two patches is the 3-line archive-note comment added to
`web/src/screens/native-header.test.tsx` after review (the base `web/nsh.json` release
version bump `0.32.0`→`0.32.1` is not part of this branch's diff). The native test body
and the pinned sg (`third_party/nsh-solid-glass`, `731782b`) are the same tree that
produced the committed logs.

## Commands and exit codes

### Red on base (pinned sg + nsh 0.10.1)

```
cd web
KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-header.test.tsx
```

`exit=1` — `id:notifications-panel` never appeared in 8 s. Full log:
`before-native-header.txt`.

### Green with candidate sg fix (snapshot barHeight once, NOT in this PR)

Change (temporary, reverted before commit):

```diff
-  const barHeight = () =>
-    platform.idiom === "terminal" ? APP_BAR_HEIGHT : windowBarHeight(platform.desktop, titleBar().height, insets().top);
+  const barHeightInitial = platform.idiom === "terminal" ? APP_BAR_HEIGHT : windowBarHeight(platform.desktop, titleBar().height, insets().top);
+  const barHeight = () => barHeightInitial;
```

same command → `exit=0`, `1 passed, 0 failed` (test line 12.2 s; log total 13.3 s). Full log:
`after-snapshot-workaround-native-header.txt`. Screenshots in this directory:
- `native-header-notifications.png` — notifications panel opened
- `native-header-command.png` — command palette opened
- `native-header-sound-menu.png` — sound menu opened
- `native-header-model-picker.png` — model picker dialog opened
- `native-header-share.png` — share dialog opened
- `native-header-side-pane.png` — right session status pane opened

### TUI target is not evidence

```
cd web
env -u KEEL_AGENT_URL nsh test --target tui src/screens/native-header.test.tsx
```

`exit=0`, `1 skipped` (489 ms) — the native suite is registered skipped off the macOS
target (`evidence/tui-native-header.txt`).

## Evidence path and archive note

`web/src/screens/native-header.test.tsx` writes its screenshots to
`../openspec/changes/keel-native-header-actions/evidence` (this unarchived change
directory). When the change is archived, that `EVIDENCE` constant must be updated to
the archived evidence path (the test carries a matching comment).
