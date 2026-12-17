#!/usr/bin/env bash
# kit-gate-aggregate.test.sh — deterministic controls for scripts/kit-gate.sh's
# final verdict aggregation.
#
# Each case calls `bash scripts/kit-gate.sh --aggregate-only …`, which invokes
# the exact aggregate_verdicts function the real gate calls after all phases.
# No gate step, port, browser or log file is touched here. Every case asserts
# the exit code and the explicit receipt text:
#
#   TIMEOUT  -> distinct non-pass, exit 1, `kit-gate: INCOMPLETE — timed out: …`
#   UNCOVERED -> distinct non-pass, exit 1, `kit-gate: INCOMPLETE — UNCOVERED: …`
#   FAIL     -> exit 1, `kit-gate: FAIL — failed: …`
#   all PASS -> exit 0, `kit-gate: PASS`
#   malformed verdict token -> fail closed, exit 1
#
# Exit codes: 0 every control met its expectation, 1 any control failed.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GATE="$ROOT/scripts/kit-gate.sh"
failures=0
cases=0

run_case() {
  local label="$1" expected="$2" expect_receipt="$3" forbid_receipt="$4"
  shift 4
  cases=$((cases + 1))
  local out code ok=1
  out="$(bash "$GATE" --aggregate-only "$@" 2>&1)"
  code=$?
  if [ "$code" != "$expected" ]; then
    ok=0
    printf 'FAIL %s: exit %s, expected %s\n' "$label" "$code" "$expected"
  fi
  if [ -n "$expect_receipt" ] && ! printf '%s\n' "$out" | grep -Fq -- "$expect_receipt"; then
    ok=0
    printf 'FAIL %s: missing receipt: %s\n' "$label" "$expect_receipt"
  fi
  if [ -n "$forbid_receipt" ] && printf '%s\n' "$out" | grep -Fq -- "$forbid_receipt"; then
    ok=0
    printf 'FAIL %s: forbidden receipt present: %s\n' "$label" "$forbid_receipt"
  fi
  if [ "$ok" = 1 ]; then
    printf 'PASS %s: exit=%s\n' "$label" "$code"
    printf '%s\n' "$out" | sed 's/^/  /'
  else
    printf '  output:\n%s\n' "$out" | sed 's/^/  /'
    failures=$((failures + 1))
  fi
}

# The reported B4 P1: a TIMEOUT plus a PASS must never aggregate to PASS.
run_case "timeout-cannot-pass" 1 \
  "kit-gate: INCOMPLETE — timed out: tui-web (a bounded step did not finish; never promoted to PASS)" \
  "kit-gate: PASS" \
  tui-web=TIMEOUT package-kit=PASS

# UNCOVERED stays a non-pass INCOMPLETE with exit 1.
run_case "uncovered-nonzero" 1 \
  "kit-gate: INCOMPLETE — UNCOVERED: package-product (not measured; never promoted to PASS)" \
  "kit-gate: PASS" \
  package-product=UNCOVERED package-kit=PASS

# Normal all-PASS run stays exit 0.
run_case "all-pass" 0 \
  "kit-gate: PASS" \
  "kit-gate: INCOMPLETE" \
  registry=PASS tui-kit=PASS tui-web=PASS package-kit=PASS

# FAIL stays exit 1 and names the failed step.
run_case "fail-nonzero" 1 \
  "kit-gate: FAIL — failed: tui-kit" \
  "kit-gate: PASS" \
  tui-kit=FAIL package-kit=PASS

# TIMEOUT is still explicitly received when a FAIL is also present.
run_case "fail-and-timeout-receipt" 1 \
  "kit-gate: INCOMPLETE — timed out: tui-web" \
  "kit-gate: PASS" \
  tui-kit=FAIL tui-web=TIMEOUT package-kit=PASS

# Every timed-out step is named, not just the first.
run_case "multiple-timeouts" 1 \
  "kit-gate: INCOMPLETE — timed out: tui-web check-web" \
  "kit-gate: PASS" \
  tui-web=TIMEOUT check-web=TIMEOUT package-kit=PASS

# TIMEOUT and UNCOVERED receipts coexist distinctly.
run_case "timeout-and-uncovered-receipts" 1 \
  "kit-gate: INCOMPLETE — UNCOVERED: package-product" \
  "kit-gate: PASS" \
  tui-web=TIMEOUT package-product=UNCOVERED package-kit=PASS

# A token outside the four verdicts fails closed instead of being ignored.
run_case "malformed-token" 1 \
  "kit-gate: FAIL — malformed verdict: package-kit=OK" \
  "kit-gate: PASS" \
  package-kit=OK

# --aggregate-only without verdict tokens is a usage error (exit 2), never PASS.
run_case "aggregate-only-needs-tokens" 2 \
  "kit-gate: --aggregate-only needs at least one name=PASS|FAIL|UNCOVERED|TIMEOUT token" \
  "kit-gate: PASS"

if [ "$failures" != 0 ]; then
  printf 'kit-gate-aggregate-test: FAIL — %d/%d controls failed\n' "$failures" "$cases"
  exit 1
fi
printf 'kit-gate-aggregate-test: PASS — %d/%d controls\n' "$cases" "$cases"
exit 0
