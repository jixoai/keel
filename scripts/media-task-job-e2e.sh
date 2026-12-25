#!/usr/bin/env bash
# Real-provider E2E for the asynchronous task-job media wire (jixoai/keel#133
# follow-up). This script exercises the *actual adapter*, not a curl transcript:
# it builds a small Go harness from THIS worktree, points a TaskJobImageProvider
# and a TaskJobVideoProvider at the real base, and runs exactly one image and
# one video generation.
#
# Credentials come from the environment only:
#   KEEL_AITEST_MEDIA_BASE_URL   e.g. https://apib.ai/v1
#   KEEL_AITEST_MEDIA_API_KEY    the provider key
#   KEEL_AITEST_MEDIA_IMAGE_MODEL / KEEL_AITEST_MEDIA_VIDEO_MODEL (optional;
#   default muse-image-ext / kling-v2-6)
# They are never printed, never written to a file and never appear in evidence.
#
# Cost discipline: the run submits AT MOST one image and AT MOST one video. A
# timeout/transport failure is reported as-is and never retried by this script.
# The providers themselves never retry a submit.
#
# Usage:
#   scripts/media-task-job-e2e.sh --check    # resolve configuration only
#   scripts/media-task-job-e2e.sh            # run one image + one video
#
# Exit codes: 0 pass; 1 assertion/runtime failure; 2 blocked (credentials or
# toolchain missing).
#
# Evidence (raw, /tmp only, never committed): $KEEL_E2E_EVIDENCE_DIR/
#   image.json, video.json, harness.log
# Set KEEL_E2E_SUMMARY_DIR to also copy the redacted summaries into the
# OpenSpec change's evidence directory.
set -euo pipefail
umask 077
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

MODE=run
for arg in "$@"; do
  case "$arg" in
    --check) MODE=check ;;
    -h|--help) sed -n '2,32p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "unknown argument: $arg" >&2; exit 2 ;;
  esac
done

say() { printf '%s\n' "$*"; }
info() { printf '[media-task-job] %s\n' "$*" >&2; }
die() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }
blocked() { printf 'BLOCKED: %s\n' "$*" >&2; exit 2; }

[ -n "${KEEL_AITEST_MEDIA_BASE_URL:-}" ] || blocked "KEEL_AITEST_MEDIA_BASE_URL is not set (keel/.env or the deployment secret store; the value is never printed)"
[ -n "${KEEL_AITEST_MEDIA_API_KEY:-}" ] || blocked "KEEL_AITEST_MEDIA_API_KEY is not set (keel/.env or the deployment secret store; the value is never printed)"
case "$KEEL_AITEST_MEDIA_BASE_URL" in
  https://*) ;;
  http://*)
    # Plain http is only the local-smoke path (a loopback fake server); a real
    # run requires https.
    [ "${KEEL_E2E_ALLOW_PRIVATE_HOSTS:-0}" = "1" ]       || blocked "KEEL_AITEST_MEDIA_BASE_URL must be https (http is only allowed with KEEL_E2E_ALLOW_PRIVATE_HOSTS=1 for a loopback smoke)"
    ;;
  *) blocked "KEEL_AITEST_MEDIA_BASE_URL must be an https URL (got ${#KEEL_AITEST_MEDIA_BASE_URL} chars)" ;;
esac
[ "$MODE" = "check" ] && { say "configuration resolved: base URL and key are set (values withheld)"; exit 0; }

for tool in go python3 file shasum; do
  command -v "$tool" >/dev/null 2>&1 || blocked "$tool is not on PATH (required by this run)"
done

HEAD_SHA="$(git rev-parse --verify HEAD 2>/dev/null)" || blocked "this worktree has no HEAD commit to record"
GO_VERSION="$(go env GOVERSION 2>/dev/null || true)"
[ -n "$GO_VERSION" ] || blocked "go env GOVERSION answered nothing"

EVIDENCE_DIR="${KEEL_E2E_EVIDENCE_DIR:-$(mktemp -d /tmp/keel-media-task-job.XXXXXX)}"
mkdir -p "$EVIDENCE_DIR"
EVIDENCE_DIR="$(cd "$EVIDENCE_DIR" && pwd)"
info "evidence directory: $EVIDENCE_DIR (raw, never committed)"

# The harness lives in this module (./scripts/media-task-job-e2e) so it builds
# against the same package versions and pinned toolchain as the server.
BIN="$EVIDENCE_DIR/e2e"
info "building the E2E harness from this worktree ($HEAD_SHA, $GO_VERSION)"
GOFLAGS= go build -trimpath -buildvcs=false -o "$BIN" ./scripts/media-task-job-e2e \
  || die "the harness build failed"

IMAGE_MODEL="${KEEL_AITEST_MEDIA_IMAGE_MODEL:-muse-image-ext}"
VIDEO_MODEL="${KEEL_AITEST_MEDIA_VIDEO_MODEL:-kling-v2-6}"

IMAGE_PROMPT="${KEEL_E2E_IMAGE_PROMPT:-a red paper lantern on a wooden windowsill at dusk, warm soft light, photorealistic}"
VIDEO_PROMPT="${KEEL_E2E_VIDEO_PROMPT:-a paper boat drifting on a calm pond at sunrise, gentle ripples, cinematic}"

info "running one image generation (model $IMAGE_MODEL, one submit, no retry)"
KEEL_E2E_BASE_URL="$KEEL_AITEST_MEDIA_BASE_URL" \
KEEL_E2E_API_KEY="$KEEL_AITEST_MEDIA_API_KEY" \
KEEL_E2E_IMAGE_MODEL="$IMAGE_MODEL" \
KEEL_E2E_VIDEO_MODEL="$VIDEO_MODEL" \
KEEL_E2E_IMAGE_PROMPT="$IMAGE_PROMPT" \
KEEL_E2E_VIDEO_PROMPT="$VIDEO_PROMPT" \
KEEL_E2E_EVIDENCE="$EVIDENCE_DIR" \
"$BIN" --image >"$EVIDENCE_DIR/image.json" 2>"$EVIDENCE_DIR/harness.log" \
  || die "the image run failed (see $EVIDENCE_DIR/image.json)"

info "running one video generation (model $VIDEO_MODEL, one submit, no retry)"
KEEL_E2E_BASE_URL="$KEEL_AITEST_MEDIA_BASE_URL" \
KEEL_E2E_API_KEY="$KEEL_AITEST_MEDIA_API_KEY" \
KEEL_E2E_IMAGE_MODEL="$IMAGE_MODEL" \
KEEL_E2E_VIDEO_MODEL="$VIDEO_MODEL" \
KEEL_E2E_IMAGE_PROMPT="$IMAGE_PROMPT" \
KEEL_E2E_VIDEO_PROMPT="$VIDEO_PROMPT" \
KEEL_E2E_EVIDENCE="$EVIDENCE_DIR" \
"$BIN" --video >"$EVIDENCE_DIR/video.json" 2>>"$EVIDENCE_DIR/harness.log" \
  || die "the video run failed (see $EVIDENCE_DIR/video.json)"

python3 - "$EVIDENCE_DIR" <<'PY'
import json, pathlib, sys
evidence = pathlib.Path(sys.argv[1])
for name in ("image.json", "video.json"):
    path = evidence / name
    data = json.loads(path.read_text())
    print(json.dumps(data, ensure_ascii=False, indent=2))
PY

SUMMARY_DIR="${KEEL_E2E_SUMMARY_DIR:-}"
if [ -n "$SUMMARY_DIR" ]; then
  mkdir -p "$SUMMARY_DIR"
  SUMMARY_DIR="$(cd "$SUMMARY_DIR" && pwd)"
  for name in image.json video.json harness.log; do
    [ -f "$EVIDENCE_DIR/$name" ] && cp "$EVIDENCE_DIR/$name" "$SUMMARY_DIR/$name"
  done
  info "summaries copied to $SUMMARY_DIR"
fi

say "PASS: one image and one video generation completed against the real task-job base"
