#!/usr/bin/env bash
# kit-gate.sh — the keel UI kit's door.
#
# A kit component ships only if it passes this script. It runs in two phases,
# and the split matters:
#
#   deterministic (always runs, needs no browser)
#     registry + freshness (gen-registry.mjs --check), the classification
#     self-test, the preview-boundary rules (graph/manifest/bundle) with their
#     negative controls, the preview-manifest contract test, both apps
#     type-checking, the TUI suite, field-control / table-column / size / icon
#     / imports gates.
#
#   browser (needs agent-browser; this is the only advisory-tier phase)
#     the packaged gallery photographed at 390 / 768 / 1280 with the
#     manifest-driven coverage assertion (`web/kit/gen-registry.mjs
#     --assert-page`): every name of the kit's manifest is on the page,
#     unclipped, and backed by a real export.
#
# Why the phases: the deterministic checks are the ones that can prove a
# regression without a browser, so they must run even when agent-browser is
# missing. A missing browser is `BLOCKED` (exit 2) recorded AFTER those checks,
# never a preflight that skips them.
#
# Usage (from anywhere):
#   bash scripts/kit-gate.sh
#
# Deterministic aggregation control (used by
# scripts/kit-gate-aggregate.test.sh; runs no gate step, no port and no log):
#   bash scripts/kit-gate.sh --aggregate-only tui-web=TIMEOUT package-kit=PASS
# It feeds the synthetic verdict tokens to the exact final aggregator and exits
# with that aggregator's code.
#
# Environment:
#   KIT_SHOTS_DIR            where the screenshots, probe dumps and step logs
#                            land (default /tmp/kit-shots)
#   KIT_GATE_PORT_FIRST      first port to try (default 13784)
#   KIT_GATE_PORT_LAST       last port to try (default 13789)
#   KIT_GATE_SESSION         agent-browser session name (default keel-kit-gate-$$)
#   KIT_GATE_WEB_SUITE_SECONDS  bound for the full web TUI suite (default 1500)
#   KIT_GATE_PRODUCT_PACKAGE product package dir to scan for preview code.
#                            Default: web/dist-preview-regression/Keel when it
#                            exists. A missing/unreadable package is recorded as
#                            UNCOVERED (the gate then cannot report PASS).
#
# Port rule: the kit gate serves the packaged gallery on 127.0.0.1 from the
# keel-ui-kit slice of the project's 13610–13799 range (13784–13789), taking
# the first free port and never binding anything else. It is a loopback-only
# HTTP dev server, which the project exempts from PORT.md registration
# (Owner decision 2026-11-03); nothing is exposed through frp.
#
# Exit code: 0 only when every deterministic and browser step passed and the
# gallery covers the whole manifest; 1 when any step failed, any rule is
# UNCOVERED (the gate refuses to call an unmeasured rule a pass), or any bounded
# step TIMED OUT (a distinct non-pass outcome, reported as
# `kit-gate: INCOMPLETE — timed out: …`); 2 when a required tool is missing
# (BLOCKED). A missing component is the expected failure of a kit that has not
# landed yet: the script still runs to the end and prints the missing list.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WEB="$ROOT/web"
KIT="$WEB/kit"
SHOTS="${KIT_SHOTS_DIR:-/tmp/kit-shots}"
PORT_FIRST="${KIT_GATE_PORT_FIRST:-13784}"
PORT_LAST="${KIT_GATE_PORT_LAST:-13789}"
SESSION="${KIT_GATE_SESSION:-keel-kit-gate-$$}"
VIEWPORTS=(390 768 1280)
VIEWPORT_HEIGHTS=(844 1024 800)

VERDICTS=()
SERVER_PID=""
PORT=""

say() { printf '%s\n' "$*"; }

# aggregate_verdicts: the single final verdict aggregation. The real run calls
# it after every step (deterministic + browser), and `--aggregate-only` calls
# it with synthetic VERDICTS so the control fixture exercises this exact code.
# PASS is only possible when every token is PASS; FAIL, TIMEOUT and UNCOVERED
# are distinct non-pass outcomes and each prints its own receipt before exit 1.
aggregate_verdicts() {
  local failed=() uncovered=() timed_out=() malformed=() verdict
  for verdict in "${VERDICTS[@]}"; do
    case "$verdict" in
      *=PASS) ;;
      *=FAIL) failed+=("${verdict%=FAIL}") ;;
      *=UNCOVERED) uncovered+=("${verdict%=UNCOVERED}") ;;
      *=TIMEOUT) timed_out+=("${verdict%=TIMEOUT}") ;;
      *) malformed+=("$verdict") ;;
    esac
  done
  if [ "${#malformed[@]}" -gt 0 ]; then
    say "kit-gate: FAIL — malformed verdict: ${malformed[*]}"
  fi
  if [ "${#failed[@]}" -gt 0 ]; then
    say "kit-gate: FAIL — failed: ${failed[*]}"
  fi
  if [ "${#timed_out[@]}" -gt 0 ]; then
    say "kit-gate: INCOMPLETE — timed out: ${timed_out[*]} (a bounded step did not finish; never promoted to PASS)"
  fi
  if [ "${#uncovered[@]}" -gt 0 ]; then
    say "kit-gate: INCOMPLETE — UNCOVERED: ${uncovered[*]} (not measured; never promoted to PASS)"
  fi
  if [ "${#failed[@]}" -gt 0 ] || [ "${#timed_out[@]}" -gt 0 ] \
    || [ "${#uncovered[@]}" -gt 0 ] || [ "${#malformed[@]}" -gt 0 ]; then
    return 1
  fi
  say "kit-gate: PASS"
  return 0
}

# The aggregation control path: synthetic VERDICTS exercise the exact final
# aggregator without running any step, binding a port or touching logs. Reject
# it as the only argument because a real run always needs the full deterministic
# phase behind it.
if [ "${1:-}" = "--aggregate-only" ]; then
  if [ "$#" -lt 2 ]; then
    say "kit-gate: --aggregate-only needs at least one name=PASS|FAIL|UNCOVERED|TIMEOUT token"
    exit 2
  fi
  shift
  VERDICTS=("$@")
  aggregate_verdicts
  exit $?
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

cleanup() {
  local code=$?
  if [ -n "$SERVER_PID" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    sleep 0.3
    kill -9 "$SERVER_PID" 2>/dev/null || true
    say "kit-gate: killed static server pid $SERVER_PID (port $PORT)"
  fi
  if command -v agent-browser >/dev/null 2>&1; then
    agent-browser close --session "$SESSION" >/dev/null 2>&1 || true
    say "kit-gate: closed agent-browser session $SESSION"
  fi
  if [ -n "$PORT" ] && lsof -nP -iTCP:"$PORT" -sTCP:LISTEN >/dev/null 2>&1; then
    say "kit-gate: WARNING port $PORT is still listening after cleanup:"
    lsof -nP -iTCP:"$PORT" -sTCP:LISTEN | sed 's/^/    /'
  fi
  return $code
}
trap cleanup EXIT INT TERM

# step <name> <cmd...>: run a gate step, keep its log, record the verdict.
# A failing step records its verdict in VERDICTS (the array is what fails the
# gate at the end) and the script has no `set -e`, so one failed step neither
# aborts the run early nor disappears. Nothing is `|| true`-swallowed: a
# non-zero exit becomes FAIL unless it is the documented UNCOVERED (3) or
# `timeout` (124) code, both of which are recorded as their own non-pass verdict.
step() {
  local name="$1"
  shift
  local log="$SHOTS/$name.log"
  local code
  say "-- $name: $*"
  # Status must be captured from the command itself. `local code=$?` placed
  # AFTER an `if` would read the if-statement's status (0 when it has no else),
  # which silently turned an UNCOVERED (exit 3) into FAIL and every failure
  # into "FAIL (exit 0)".
  "$@" >"$log" 2>&1
  code=$?
  if [ "$code" = 0 ]; then
    VERDICTS+=("$name=PASS")
    tail -n 2 "$log" | sed 's/^/   /'
    return 0
  fi
  # preview-boundary exits 3 for UNCOVERED: the rule is clean but unmeasured.
  if [ "$code" = 3 ]; then
    VERDICTS+=("$name=UNCOVERED")
    say "   UNCOVERED (exit 3) — tail of $log:"
    tail -n 8 "$log" | sed 's/^/   /'
    return 3
  fi
  # `timeout` exits 124 when the bound is hit. That is neither a pass nor a
  # violation: it is a run that did not finish, and the verdict says so instead
  # of being folded into FAIL.
  if [ "$code" = 124 ]; then
    VERDICTS+=("$name=TIMEOUT")
    say "   TIMEOUT (exit 124, bounded step) — tail of $log:"
    tail -n 8 "$log" | sed 's/^/   /'
    return 1
  fi
  VERDICTS+=("$name=FAIL")
  say "   FAIL (exit $code) — tail of $log:"
  tail -n 15 "$log" | sed 's/^/   /'
  return 1
}

in_dir() {
  local dir="$1"
  shift
  ( cd "$dir" && "$@" )
}

pick_port() {
  local port
  for ((port = PORT_FIRST; port <= PORT_LAST; port++)); do
    if ! lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1; then
      printf '%s' "$port"
      return 0
    fi
  done
  return 1
}

# The generated registries and the inputs they are derived from. A generated
# file may be dirty only when something it reads is also dirty: otherwise the
# difference is a hand edit that the next generate would erase, and `--check`
# would have called it fresh against an unreproducible state.
REGISTRY_OUTPUTS=(web/kit/kit-registry.generated.tsx web/kit/preview/preview-registry.generated.tsx web/kit/preview/pages-registry.generated.tsx)
REGISTRY_INPUTS=(web/src/ui/kit web/kit/kit-manifest.tsx web/kit/preview/preview-manifest.tsx web/kit/preview/pages web/kit/gen-registry.mjs)

registry_regeneration_explained() {
  local dirty_inputs dirty_outputs
  dirty_inputs="$(git -C "$ROOT" status --porcelain -- "${REGISTRY_INPUTS[@]}" | wc -l | tr -d ' ')"
  dirty_outputs="$(git -C "$ROOT" status --porcelain -- "${REGISTRY_OUTPUTS[@]}" | wc -l | tr -d ' ')"
  # Outputs clean: nothing to explain. Outputs dirty with an input dirty: the
  # regenerate call below is the proof, and --check already compared bytes.
  [ "$dirty_outputs" = 0 ] && return 0
  [ "$dirty_inputs" != 0 ] && return 0
  return 1
}

# Phase 0: tools. `agent-browser` is NOT in this list — the deterministic phase
# must run without it, and its absence is recorded after those checks as
# BLOCKED (exit 2), not as a preflight that throws the run away.
for tool in nsh node python3 curl; do
  command -v "$tool" >/dev/null 2>&1 || {
    say "kit-gate: missing tool: $tool"
    say "kit-gate: BLOCKED (exit 2) — a deterministic dependency is missing"
    exit 2
  }
done

mkdir -p "$SHOTS"
# A stale artifact is a lying artifact: this run owns the directory's outputs.
rm -f "$SHOTS"/*.png "$SHOTS"/*.json "$SHOTS"/*.log "$SHOTS"/probe.js

say "kit-gate: root=$ROOT shots=$SHOTS"
say "kit-gate: phase=deterministic (no browser)"

# 1. The registry: the gallery's optional imports, resolved against what the
#    kit exports right now (see web/kit/gen-registry.mjs).
#
#    gen-registry --check prints one machine-readable row per registry and one
#    freshness row naming all three, so this gate reads the same field names a
#    plain generate prints:
#
#      kit-registry:     manifest=<n> missing=0 unlisted=… sub=<n> sub-missing=0
#      preview-registry: manifest=<n> resolved=<n> missing=0
#      registry-freshness: kit=PASS preview=PASS pages=PASS stale=0 check=isolated-temp
#
#    The rows are asserted separately: a kit row with `missing=0` does not
#    excuse a stale/missing preview or pages row. Field boundaries matter —
#    `sub-missing=0` must not satisfy the kit check:
#      printf 'kit-registry: manifest=45 missing=1 sub-missing=0\n' \
#        | grep -Eq '^kit-registry: .*manifest=[1-9][0-9]* missing=0 .*sub-missing=0([[:space:]]|$)'   # must exit 1
say "-- registry: node web/kit/gen-registry.mjs --check"
if node "$KIT/gen-registry.mjs" --check >"$SHOTS/registry.log" 2>&1; then
  registry_ok=1
  grep -Eq '^kit-registry: .*manifest=[1-9][0-9]* missing=0 .*sub-missing=0([[:space:]]|$)' "$SHOTS/registry.log" || registry_ok=0
  # Preview: EVERY `preview-registry:` row must have manifest>0, resolved ==
  # manifest, missing=0, and at least one row must exist. The earlier version
  # accepted on "any row matched" (`ok = 1`), so a second stale/partial row could
  # ride along on the first one's PASS. Per-row means one bad row fails the gate.
  awk '/^preview-registry: /{ rows++
        m = ""; r = ""; z = 0
        for (i = 1; i <= NF; i++) {
          if ($i ~ /^manifest=/) { split($i, a, "="); m = a[2] }
          if ($i ~ /^resolved=/) { split($i, a, "="); r = a[2] }
          if ($i == "missing=0") { z = 1 }
        }
        if (!(z && m + 0 > 0 && m + 0 == r + 0)) bad++ }
      END { exit (rows > 0 && bad == 0) ? 0 : 1 }' "$SHOTS/registry.log" || registry_ok=0
  grep -Eq '^registry-freshness: kit=PASS preview=PASS pages=PASS stale=0([[:space:]]|$)' "$SHOTS/registry.log" || registry_ok=0
  if [ "$registry_ok" != 1 ]; then
    VERDICTS+=("registry=FAIL")
    say "   FAIL — the registry rows did not report a covered, fresh kit+preview+pages trio:"
    grep -E '^(kit-registry|preview-registry|registry-freshness):' "$SHOTS/registry.log" | sed 's/^/   /'
  elif ! registry_regeneration_explained; then
    VERDICTS+=("registry=FAIL")
    say "   FAIL — a generated registry differs from its committed copy while none of its inputs changed (hand-edited generated file):"
    git -C "$ROOT" status --porcelain -- "${REGISTRY_OUTPUTS[@]}" | sed 's/^/   /'
  else
    VERDICTS+=("registry=PASS")
    sed 's/^/   /' "$SHOTS/registry.log"
  fi
else
  VERDICTS+=("registry=FAIL")
  tail -n 15 "$SHOTS/registry.log" | sed 's/^/   /'
fi

# 1a. Weight preview adapter freshness (#717): the generated per-domain map
#     (`web/kit/preview/weight-renderers.generated.tsx`) must match the
#     `web/src/weights/<domain>/preview.tsx` adapters on disk, so a domain that
#     ships an adapter without regenerating cannot silently fall back.
step weight-renderers-freshness node "$KIT/gen-weight-renderers.mjs" --check

# 1b. The export-classification negative control: the gate's own fixture must
#     reject an unclassified renderable export, overlapping classifications and
#     an empty exclusion rationale, and exit 0 only when every rejection
#     happened. A broken control (an accepted unclassified export) is a
#     non-zero gate step, never a silent pass.
step classification-self-test node "$KIT/gen-registry.mjs" --self-test-classification

# 1c. The preview boundary: the product graph must not reach web/kit/preview/**, the
#     preview manifest must stay metadata-only, and a product package must carry
#     no preview renderer. This is where B4's deterministic rules become gate
#     steps rather than a standalone script someone remembers to run.
#
#     Exit semantics (documented in scripts/preview-boundary.mjs): 0 PASS /
#     SOURCE-PASS, 1 FAIL, 3 UNCOVERED (source clean, artifact not read), 2 setup.
#     The self-test proves the controls reject; the source run must be clean; the
#     package run is a separate verdict because "not measured" is not "passed".
step preview-boundary-self-test node "$ROOT/scripts/preview-boundary.mjs" --self-test
step preview-boundary-source node "$ROOT/scripts/preview-boundary.mjs" --web "$WEB" --kit "$KIT"

# The product package the boundary is pointed at. A specific path or nothing:
# absence is reported as UNCOVERED, never silently satisfied by a stale dir.
#
# The build is ATTEMPTED first, so the UNCOVERED verdict rests on a real attempt
# with its exact failure rather than on a directory that merely happens to be
# missing. Two outcomes are distinguished by the log, not by the exit code
# alone:
#
#   the log names the pinned wasm-bindgen CLI requirement  -> UNCOVERED
#       (an environment block this change cannot fix; the artifact was not
#        produced, so the bundle boundary was never readable)
#   any other failure                                      -> FAIL
#       (a compile/pack error in this tree is a regression, not an excuse)
PRODUCT_PACKAGE="${KIT_GATE_PRODUCT_PACKAGE:-$WEB/dist-preview-regression/Keel}"
PRODUCT_LOG="$SHOTS/package-product.log"
say "-- package-product: in_dir $WEB nsh package --target web -o dist-preview-regression"
( cd "$WEB" && nsh package --target web -o dist-preview-regression ) >"$PRODUCT_LOG" 2>&1
product_code=$?
if [ "$product_code" = 0 ]; then
  VERDICTS+=("package-product=PASS")
  tail -n 2 "$PRODUCT_LOG" | sed 's/^/   /'
elif grep -Eq "needs the wasm-bindgen CLI of that version|they must be the same version" "$PRODUCT_LOG"; then
  VERDICTS+=("package-product=UNCOVERED")
  {
    say "   UNCOVERED (exit $product_code) — the build stopped at the wasm-bindgen requirement:"
    grep -E "needs the wasm-bindgen CLI of that version|they must be the same version" "$PRODUCT_LOG" | sed 's/^/   /'
  }
else
  VERDICTS+=("package-product=FAIL")
  say "   FAIL (exit $product_code) — not the wasm-bindgen requirement; tail of $PRODUCT_LOG:"
  tail -n 15 "$PRODUCT_LOG" | sed 's/^/   /'
fi

if [ -d "$PRODUCT_PACKAGE" ]; then
  step preview-boundary-package node "$ROOT/scripts/preview-boundary.mjs" --web "$WEB" --kit "$KIT" --package "$PRODUCT_PACKAGE"
else
  VERDICTS+=("preview-boundary-package=UNCOVERED")
  say "-- preview-boundary-package: $PRODUCT_PACKAGE"
  say "   UNCOVERED — the product package directory does not exist; the bundle boundary was not read"
fi

# 1d. The preview manifest contract test (7 assertions over the real manifest).
step preview-manifest-contract in_dir "$KIT" nsh test preview/preview-manifest.test.ts

# 1e. (removed, #517) `container-geometry-self-test` called
#     scripts/preview-container-measure.mjs, which never existed in the
#     repository's history (only as an untracked, stale local draft). The step
#     was always red; the container geometry rules remain covered by the
#     preview-manifest contract test and the preview-boundary steps above.

# 2. The field-control geometry gate: the same rules CI runs. The self-test's
#    fixture must fail, then the product screens must be clean.
step ui-alignment-self-test node "$ROOT/scripts/ui-alignment.mjs" --self-test
step ui-alignment-web node "$ROOT/scripts/ui-alignment.mjs" --web "$WEB"

# 2b. The table column template: a row back on flex, a cell width beside
#     `columns`, a missing/short template, or a status track too narrow for its
#     badges must fail the gate. The real tree must pass both runs.
step table-columns-self-test node "$ROOT/scripts/table-columns.mjs" --self-test
step table-columns-web node "$ROOT/scripts/table-columns.mjs" --web "$WEB"

# 2c. The page sizing and icon gates (issues #142/#143): a screen writes no
#     one-off size and draws no icon from a character; the property vocabulary
#     must match NSH's typings. The self-tests must fail their fixtures, then
#     the product screens must scan clean.
step kit-size-vocabulary node "$ROOT/scripts/kit-size-vocabulary.mjs" --check --require-typings
step kit-size-self-test node "$ROOT/scripts/kit-size-lint.mjs" --self-test
step kit-size-web node "$ROOT/scripts/kit-size-lint.mjs" --web "$WEB"
step kit-icon-self-test node "$ROOT/scripts/kit-icon-lint.mjs" --self-test
step kit-icon-web node "$ROOT/scripts/kit-icon-lint.mjs" --web "$WEB"
step kit-imports-self-test node "$ROOT/scripts/kit-imports.mjs" --self-test
step kit-imports-web node "$ROOT/scripts/kit-imports.mjs" --web "$WEB"
# Issue #573: the allow-layout-primitive marker is pinned by a negative
# fixture (removing it fails the gate).
step kit-imports-marker node "$ROOT/scripts/kit-imports.test.mjs"
# The vendored Solid Glass layer (issue #488): one barrel, one door. The
# self-test must reject a direct submodule import and a drifted barrel before
# the tree itself is allowed to pass.
step solid-glass-imports-self-test node "$ROOT/scripts/solid-glass-imports.mjs" --self-test
step solid-glass-imports-web node "$ROOT/scripts/solid-glass-imports.mjs" --web "$WEB"
# S3 B0 (keel-sg-component-migration): the 47-module disposition/dual-export
# guard and the no-style-override guard. Both are Node-only; the self-tests
# must prove their negative controls fire before the real tree scans clean.
step kit-disposition-self-test node "$ROOT/scripts/kit-disposition.mjs" --self-test
step kit-disposition-web node "$ROOT/scripts/kit-disposition.mjs" --web "$WEB"
step sg-no-style-override-self-test node "$ROOT/scripts/sg-no-style-override.mjs" --self-test
step sg-no-style-override-web node "$ROOT/scripts/sg-no-style-override.mjs" --web "$WEB"
# The consumer theme is the pinned submodule's cssVars plus only the four
# technical tokens; any Keel color override or missing/changed key fails.
step theme-stock-equivalence node "$ROOT/scripts/theme-stock-equivalence.test.mjs"

# 3. Both apps type-check, plus the Apple preview player. web/tsconfig.json
#    excludes kit/** so the production check never pulls kit-only dependencies;
#    the kit app is checked on its own (its preview Apple sub-app is excluded
#    there and checked with its own app deps, shadcn-nsh pinned in its
#    apple/nsh.json and lockfile).
step check-web in_dir "$WEB" nsh check
step check-kit in_dir "$KIT" nsh check
step check-apple in_dir "$KIT/preview/canvas/apple" nsh check

# 3b. Registry freshness with the generated typings present: `nsh check`
#     above wrote `web/.nsh/types`, which the kit registry's type-only audit
#     reads. Running it here keeps a stale generated registry from shipping
#     when the early registry step had no typings to audit.
step gen-registry-freshness node "$KIT/gen-registry.mjs" --check

# 4. The TUI suites. Two different runs, because they answer different questions:
#
#    4a. the kit-scoped suite — the B4 surface (gallery, preview manifest
#        contract, canvas, InputGroup). ~33 tests, a second. Enforced.
#
#    4b. the full web suite — every screen. Measured at 1104 tests / 1096 passed
#        / 8 skipped / 0 failed in 21m52s on this machine (2026-12-16). Enforced
#        but BOUNDED (KIT_GATE_WEB_SUITE_SECONDS, default 1500): `timeout` makes
#        an unfinished run exit 124, which the step records as TIMEOUT — a
#        verdict in its own right, never a test count invented from partial
#        output.
step tui-kit in_dir "$KIT" nsh test
step tui-web in_dir "$WEB" timeout "${KIT_GATE_WEB_SUITE_SECONDS:-1500}" nsh test --target tui

# 5. The gallery builds for the web.
if ! step package-kit in_dir "$KIT" nsh package --target web -o dist; then
  say ""
  say "kit-gate: the gallery did not build; skipping the browser half."
  say "kit-gate: verdicts: ${VERDICTS[*]}"
  exit 1
fi

# Phase boundary: the deterministic phase is complete and its verdicts are
# recorded. A missing agent-browser now blocks only the browser half.
say "kit-gate: deterministic phase complete"
if ! command -v agent-browser >/dev/null 2>&1; then
  say "kit-gate: BLOCKED — missing tool: agent-browser (browser phase did not run)"
  say "kit-gate: verdicts: ${VERDICTS[*]}"
  say "kit-gate: exit 2 (blocked at the browser preflight; the deterministic checks above ran)"
  exit 2
fi
say "kit-gate: phase=browser (agent-browser present)"

SITE="$(find "$KIT/dist" -maxdepth 2 -name index.html -print -quit | xargs -I{} dirname {})"
if [ -z "$SITE" ] || [ ! -d "$SITE" ]; then
  say "kit-gate: no packaged site under $KIT/dist"
  say "kit-gate: verdicts: ${VERDICTS[*]}"
  exit 1
fi
say "-- serve: $SITE"

PORT="$(pick_port)" || {
  say "kit-gate: no free port in $PORT_FIRST..$PORT_LAST"
  say "kit-gate: verdicts: ${VERDICTS[*]}"
  exit 1
}

python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$SITE" >"$SHOTS/server.log" 2>&1 &
SERVER_PID=$!
say "kit-gate: static server pid $SERVER_PID on http://127.0.0.1:$PORT/"

ready=0
for _ in $(seq 1 50); do
  if curl -fs -o /dev/null "http://127.0.0.1:$PORT/"; then
    ready=1
    break
  fi
  sleep 0.2
done
if [ "$ready" != 1 ]; then
  say "kit-gate: the static server never answered"
  exit 1
fi

# 5. The probe: the manifest's names, embedded by gen-registry.mjs, piped into
#    the browser. Each viewport gets a screenshot and a probe dump.
node "$KIT/gen-registry.mjs" --emit-eval "$SHOTS/probe.js" >"$SHOTS/probe.log" 2>&1 || {
  say "kit-gate: could not emit the page probe"
  tail -n 10 "$SHOTS/probe.log" | sed 's/^/   /'
  exit 1
}

ab() { agent-browser --session "$SESSION" "$@"; }

if ! ab open "http://127.0.0.1:$PORT/?mode=kit" >"$SHOTS/browser-open.log" 2>&1; then
  say "kit-gate: agent-browser could not open the gallery"
  tail -n 10 "$SHOTS/browser-open.log" | sed 's/^/   /'
  exit 1
fi
if ! ab wait --text "Keel UI Kit Gallery" >"$SHOTS/browser-wait.log" 2>&1; then
  say "kit-gate: the gallery page never rendered its title"
  tail -n 10 "$SHOTS/browser-wait.log" | sed 's/^/   /'
  exit 1
fi
say "kit-gate: agent-browser session $SESSION opened the gallery"

PROBE_DUMPS=()
SHOT_FILES=()
for index in "${!VIEWPORTS[@]}"; do
  width="${VIEWPORTS[$index]}"
  height="${VIEWPORT_HEIGHTS[$index]}"
  shot="$SHOTS/kit-${width}x${height}.png"
  dump="$SHOTS/probe-${width}x${height}.json"
  step "viewport-${width}" ab set viewport "$width" "$height"
  ab wait 600 >/dev/null 2>&1 || true
  step "shot-${width}" ab screenshot "$shot"
  if ab eval --stdin <"$SHOTS/probe.js" >"$dump" 2>"$SHOTS/eval-${width}.log"; then
    VERDICTS+=("probe-${width}=PASS")
    say "   probe-${width}: $dump ($(wc -c <"$dump" | tr -d ' ') bytes)"
    PROBE_DUMPS+=("$dump")
  else
    VERDICTS+=("probe-${width}=FAIL")
    say "   FAIL — tail of $SHOTS/eval-${width}.log:"
    tail -n 10 "$SHOTS/eval-${width}.log" | sed 's/^/   /'
  fi
  SHOT_FILES+=("$shot")
done

# The review copy: one screenshot per manifest group at 1280, scrolled to the
# group's heading (NSH scrolls an inner element, so the document has no full
# height to capture: the group shots are the readable evidence that every card
# rendered, and the probe files above are the machine-checkable one).
if node "$KIT/gen-registry.mjs" --emit-sections "$SHOTS/sections.json" >"$SHOTS/sections.log" 2>&1; then
  index=0
  while read -r label; do
    index=$((index + 1))
    slug=$(printf '%02d' "$index")
    scroll="$SHOTS/scroll-${slug}.js"
    node "$KIT/gen-registry.mjs" --emit-section "$label" "$scroll" >/dev/null 2>&1 || continue
    ab set viewport 1280 800 >/dev/null 2>&1 || true
    if ! ab eval --stdin <"$scroll" >"$SHOTS/scroll-${slug}.out" 2>&1; then
      say "   group ${slug} (${label}): could not scroll"
      continue
    fi
    ab wait 300 >/dev/null 2>&1 || true
    if ab screenshot "$SHOTS/kit-1280-group-${slug}.png" >/dev/null 2>&1; then
      say "   group ${slug} (${label}) → $SHOTS/kit-1280-group-${slug}.png"
    else
      say "   group ${slug} (${label}): screenshot failed"
    fi
  done < <(node -e 'const fs=require("fs");const rows=JSON.parse(fs.readFileSync(process.argv[1],"utf8"));for(const row of rows)console.log(row.label);' "$SHOTS/sections.json")
else
  say "   could not emit the group list"
fi

# 6. Coverage and geometry: names, missing markers, label boxes, clipping,
#    horizontal overflow — all from the probe dumps, all manifest-driven.
if [ "${#PROBE_DUMPS[@]}" -gt 0 ]; then
  step coverage node "$KIT/gen-registry.mjs" --assert-page "${PROBE_DUMPS[@]}"
else
  VERDICTS+=("coverage=FAIL")
  say "kit-gate: no probe dump to assert on"
fi

say ""
say "kit-gate: screenshots:"
for shot in "${SHOT_FILES[@]}"; do
  [ -f "$shot" ] && say "  $shot"
done
for shot in "$SHOTS"/kit-1280-group-*.png; do
  [ -f "$shot" ] && say "  $shot"
done
say "kit-gate: verdicts: ${VERDICTS[*]}"
if [ -f "$SHOTS/coverage.log" ] && grep -q "kit-coverage: missing from the kit" "$SHOTS/coverage.log"; then
  grep "kit-coverage: missing from the kit" "$SHOTS/coverage.log" | sed 's/^/kit-gate: /'
fi

if ! aggregate_verdicts; then
  exit 1
fi
exit 0
