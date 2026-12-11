#!/usr/bin/env bash
# Live HTTP capture for keel-bot-reasoning-avatar (review round 3).
# Every request writes the verbatim body and the curl status code.
set -eu
BASE=${BASE:?set BASE to the keel serve URL}
RAW=${RAW:-$(cd "$(dirname "$0")" && pwd)/raw/live-http-2026-12-11}
BOT=reasoning-bot
mkdir -p "$RAW"
ASSETS=${ASSETS:-$(mktemp -d)}
printf 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/p9sAAAAASUVORK5CYII=' | base64 -d > "$ASSETS/dot.png"
printf 'plain text, not an image\n' > "$ASSETS/not-image.txt"

req() {
  local name=$1; shift
  local status
  status=$(curl -sS -o "$RAW/$name.json" -w '%{http_code}' "$@")
  printf '%s' "$status" > "$RAW/$name.status"
  printf '%-30s %s\n' "$name" "$status"
}

send() {
  local name=$1 method=$2 path=$3 body=$4
  req "$name" -X "$method" -H 'Content-Type: application/json' --data-binary "$body" "$BASE$path"
}

wait_run_finished() {
  local sid=$1 name=$2 i code
  for i in $(seq 1 150); do
    code=$(curl -sS -o "$RAW/$name.json" -w '%{http_code}' "$BASE/v1/sessions/$sid/events")
    printf '%s' "$code" > "$RAW/$name.status"
    if [ "$code" = 200 ] && jq -e '.events[]? | select(.kind == "run.finished")' "$RAW/$name.json" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.2
  done
  printf 'no run.finished for %s\n' "$name" >&2
  return 1
}

session_case() {
  local name=$1 sid=$2 input=$3
  send "session-$name" POST /v1/sessions "{\"sessionId\":\"$sid\",\"botId\":\"$BOT\"}"
  send "input-$name" POST "/v1/sessions/$sid/input" "$input"
  wait_run_finished "$sid" "events-$name"
}

# 1. Tenant model document and Bot default reasoning.
send put-settings PUT /v1/settings/models '{"schemaVersion":1,"selection":{"providerId":"demo","modelId":"demo-llm"}}'
send bot-create-no-level POST /v1/bots '{"botId":"reasoning-bot","name":"Reasoning Bot","modelKind":"text","defaultModel":{"providerId":"demo","modelId":"demo-llm"},"harness":{"tools":[],"context":{"permissions":["session.read"]}},"account":{"username":"reasoning-bot-66","displayName":"Reasoning Bot"},"persona":{"name":"Reasoning","instruction":"You are the issue 66 live-evidence bot."}}'
send bot-padded-model PATCH "/v1/bots/$BOT" '{"defaultModel":{"providerId":" demo ","modelId":" demo-llm "},"defaultReasoning":"high"}'
send bot-patch-high PATCH "/v1/bots/$BOT" '{"defaultReasoning":"high"}'
req bot-get-after-patch "$BASE/v1/bots/$BOT"
send bot-null-reasoning PATCH "/v1/bots/$BOT" '{"defaultReasoning":null}'
send bot-empty-reasoning PATCH "/v1/bots/$BOT" '{"defaultReasoning":""}'
send bot-restore-high PATCH "/v1/bots/$BOT" '{"defaultReasoning":"high"}'
send bot-invalid-xhigh PATCH "/v1/bots/$BOT" '{"defaultReasoning":"xhigh"}'

# 2. New-session resolution, one session per case.
session_case default 11111111-1111-4111-8111-111111111111 '{"text":"go"}'
session_case input-top 22222222-2222-4222-8222-222222222222 '{"text":"go","selection":{"reasoningLevel":"low"}}'
session_case input-alias 33333333-3333-4333-8333-333333333333 '{"text":"go","selection":{"options":{"reasoningLevel":"low"}}}'
session_case input-model-none 44444444-4444-4444-8444-444444444444 '{"text":"go","selection":{"providerId":"demo","modelId":"demo-llm"}}'

# 3. Avatar round trip and refusals.
req upload -X POST -H 'Content-Type: image/png' --data-binary @"$ASSETS/dot.png" "$BASE/v1/files"
FILE_ID=$(jq -r '.fileId' "$RAW/upload.json")
send bot-avatar-image PATCH "/v1/bots/$BOT" "{\"avatar\":{\"kind\":\"image\",\"fileId\":\"$FILE_ID\"}}"
req bot-avatar-get "$BASE/v1/bots/$BOT"
req bot-avatar-list "$BASE/v1/bots"
send bot-avatar-text PATCH "/v1/bots/$BOT" '{"avatar":{"kind":"text","text":"K","preset":0}}'
send bot-avatar-mascot PATCH "/v1/bots/$BOT" '{"avatar":{"kind":"mascot","nonce":0}}'
send bot-avatar-image-again PATCH "/v1/bots/$BOT" "{\"avatar\":{\"kind\":\"image\",\"fileId\":\"$FILE_ID\"}}"
send bot-avatar-unknown PATCH "/v1/bots/$BOT" '{"avatar":{"kind":"image","fileId":"00000000-0000-4000-8000-000000000066"}}'
req upload-text -X POST -H 'Content-Type: text/plain' --data-binary @"$ASSETS/not-image.txt" "$BASE/v1/files"
TEXT_ID=$(jq -r '.fileId' "$RAW/upload-text.json")
send bot-avatar-nonimage PATCH "/v1/bots/$BOT" "{\"avatar\":{\"kind\":\"image\",\"fileId\":\"$TEXT_ID\"}}"
send bot-avatar-unknownkey PATCH "/v1/bots/$BOT" '{"avatar":{"kind":"text","text":"K","bogus":1}}'
send bot-avatar-crosskind PATCH "/v1/bots/$BOT" "{\"avatar\":{\"kind\":\"text\",\"text\":\"K\",\"fileId\":\"$FILE_ID\"}}"

# 4. P1-N1: an avatar document without a kind is a malformed write.
send bot-avatar-empty-before PATCH "/v1/bots/$BOT" '{"avatar":{}}'
req bot-avatar-empty-before-get "$BASE/v1/bots/$BOT"
send bot-avatar-image-for-empty PATCH "/v1/bots/$BOT" "{\"avatar\":{\"kind\":\"image\",\"fileId\":\"$FILE_ID\"}}"
send bot-avatar-empty PATCH "/v1/bots/$BOT" '{"avatar":{}}'
req bot-avatar-after-empty "$BASE/v1/bots/$BOT"
send bot-avatar-blank PATCH "/v1/bots/$BOT" '{"avatar":{"kind":"   "}}'
req bot-avatar-after-blank "$BASE/v1/bots/$BOT"
send bot-create-avatar-empty POST /v1/bots '{"botId":"kindless-create","name":"Kindless","modelKind":"text","defaultModel":{"providerId":"demo","modelId":"demo-llm"},"harness":{"tools":[],"context":{"permissions":["session.read"]}},"account":{"username":"kindless-create","displayName":"Kindless"},"persona":{"name":"Kindless","instruction":"kindless create probe"},"avatar":{}}'
req bot-create-avatar-empty-get "$BASE/v1/bots/kindless-create"

# 5. Clear and read back.
send bot-avatar-clear PATCH "/v1/bots/$BOT" '{"avatar":null}'
req bot-after-clear "$BASE/v1/bots/$BOT"

echo "FILE_ID=$FILE_ID TEXT_ID=$TEXT_ID"
