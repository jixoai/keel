# P0 coverage evidence — computed fields (#449)

`capture.mjs` no longer emits constants for `coverage`, `uncovered` / `summary.uncovered`
or `cleanup`. This directory records how each value is derived and the red/green drills
that were run for jixoai/keel#449.

## Computed sources

- **coverage**: parsed from `web/kit/preview/shadcn-nsh-coverage.md` at run time — the 87
  inventory rows produce `covered` / `page-fitted` / `missing` / `total`; the P0/P1/P2
  list and the summary table are cross-checked (`summaryDrift`, `priorityDrift`); every
  cited `web/...` evidence path must exist; `toggle` / `link` / `nav-stack` must be
  `covered`. `coverage.consistent=false` fails the run.
- **uncovered**: expected shots/checks are the declared capture matrix (4 entries ×
  supported states × 2 viewports × 2 themes + 4 interaction checks); uncovered counts
  missing shots, missing screenshot files, invalid probes and missing checks vs what the
  run actually recorded. Missing evidence makes it nonzero even when every recorded check
  passes.
- **cleanup**: measured in `finally` — `browserClosed` from `browser.isConnected()`,
  `serverClosed` from `server.listening`, `portFreeAfter` by re-binding the original
  port after close. `cleanup.ok` requires all three.

Package used for the runs: `/tmp/keel449-preview/KitGallery`, rebuilt from the same
source; its directory hash (`32ed26af…c8ac76`) is byte-identical to the earlier
`/tmp/keel441-preview/KitGallery`, so the packaged app is unchanged.

## Green run (committed report)

```text
node openspec/changes/feat-components-preview-p0-coverage/evidence/capture.mjs \
  --dist /tmp/keel449-preview/KitGallery --run-id 20261217-p0
EXIT=0
{"ok":true,
 "checks":{"total":196,"passed":196,"failed":0,"shots":48,"uncovered":0},
 "coverage":{"p0":0,"p1":16,"p2":15,"covered":43,"pageFitted":13,"missing":31,
             "total":87,"consistent":true,"summaryDrift":[],"priorityDrift":[]},
 "cleanup":{"browserClosed":true,"serverClosed":true,"portFreeAfter":true,"ok":true},
 "evidence":{"expectedShots":48,"capturedShots":48,"missingShots":0,
             "missingShotFiles":0,"invalidProbes":0,"expectedChecks":196,
             "recordedChecks":196,"missingChecks":0,"uncovered":0}}
```

`report.json` records `sourceCommit` = the commit containing this capture script
(`10cccf5e…`) and `sourceDirty=false` (the evidence path is excluded from the dirty probe).

## Red path A — one state omitted

A temporary copy of `capture.mjs` (outside the committed evidence) skipped the
`Toggle` `press` state in the capture loop while the expected matrix stayed intact:

```text
EXIT=1
{"ok":false,
 "checks":{"total":180,"passed":180,"failed":0,"shots":44,"uncovered":20},
 "evidence":{"expectedShots":48,"capturedShots":44,"missingShots":4,
             "missingShotFiles":0,"invalidProbes":0,"expectedChecks":196,
             "recordedChecks":180,"missingChecks":16,"uncovered":20}}
```

## Red path B — one screenshot file omitted

A temporary copy skipped writing the `Link` `disabled` screenshot (probe/checks still
ran):

```text
EXIT=1
{"ok":false,
 "checks":{"total":196,"passed":196,"failed":0,"shots":48,"uncovered":4},
 "evidence":{"expectedShots":48,"capturedShots":48,"missingShots":0,
             "missingShotFiles":4,"invalidProbes":0,"expectedChecks":196,
             "recordedChecks":196,"missingChecks":0,"uncovered":4}}
```

Both temporary copies and their red reports were deleted after recording the output;
the committed `20261217-p0/report.json` and `report.html` are from the green run above.
