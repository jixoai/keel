# Live HTTP evidence (2026-12-10)

Deployment: local `keel serve --project` on `127.0.0.1` (ephemeral port), SQLite mount,
`auth = "local-only"` (loopback requests are the built-in local admin; no credential is used
or printed), `KEEL_DEMO_PROVIDER=1`. The tenant model document is
`{"schemaVersion":1,"selection":{"providerId":"demo","modelId":"demo-llm"}}`; demo-llm declares
`options.reasoningLevel.values = ["off","low","medium","high"]`.

The full request/response excerpts are in `live-http-2026-12-10.json`. Reproduction commands:

```bash
# 0. start: keel.toml with [server] addr="127.0.0.1:0", auth="local-only";
#    [storage] core_mount="local", one sqlite mount. Then read the actual
#    address from the "keel serve listening" log line.
BASE=http://127.0.0.1:<port>

# 1. give the tenant an executable demo model
curl -s -X PUT -H 'Content-Type: application/json' \
  -d '{"schemaVersion":1,"selection":{"providerId":"demo","modelId":"demo-llm"}}' \
  $BASE/v1/settings/models

# 2. create the Bot (inline account + persona) with a Bot-level default level
curl -s -X POST -H 'Content-Type: application/json' -d '{
  "botId":"reasoning-bot","name":"Reasoning Bot","modelKind":"text",
  "defaultModel":{"providerId":"demo","modelId":"demo-llm"},"defaultReasoning":"high",
  "harness":{"tools":[],"context":{"permissions":["session.read"]}},
  "account":{"username":"reasoning-bot-66","displayName":"Reasoning Bot"},
  "persona":{"name":"Reasoning","instruction":"You are the issue 66 live-evidence bot."}
}' $BASE/v1/bots

# 3. write / read / refusal / no-clobber
curl -s -X PATCH -H 'Content-Type: application/json' -d '{"defaultReasoning":"high"}' $BASE/v1/bots/reasoning-bot
curl -s $BASE/v1/bots/reasoning-bot
curl -s -X PATCH -H 'Content-Type: application/json' -d '{"defaultModel":{"providerId":"demo","modelId":"demo-llm"}}' $BASE/v1/bots/reasoning-bot
curl -s -o /dev/null -w '%{http_code}\n' -X PATCH -H 'Content-Type: application/json' -d '{"defaultReasoning":"extreme"}' $BASE/v1/bots/reasoning-bot       # 400
curl -s -o /dev/null -w '%{http_code}\n' -X PATCH -H 'Content-Type: application/json' -d '{"defaultReasoning":"xhigh"}' $BASE/v1/bots/reasoning-bot        # 400: vocabulary valid, demo-llm does not declare it

# 4. a new session resolves the Bot default (input carries no selection)
SID=$(uuidgen | tr '[:upper:]' '[:lower:]')
curl -s -X POST -H 'Content-Type: application/json' -d "{\"sessionId\":\"$SID\",\"botId\":\"reasoning-bot\"}" $BASE/v1/sessions
curl -s -X POST -H 'Content-Type: application/json' -d '{"text":"hello default reasoning"}' $BASE/v1/sessions/$SID/input
curl -s "$BASE/v1/sessions/$SID/events?after=0&limit=400"   # run.finished.reasoningLevel == "high"

# 5. an explicit input level wins
curl -s -X POST -H 'Content-Type: application/json' \
  -d '{"text":"override to low","selection":{"reasoningLevel":"low"}}' \
  $BASE/v1/sessions/$SID/input
curl -s "$BASE/v1/sessions/$SID/events?after=0&limit=400"   # second run.finished.reasoningLevel == "low"

# 6. avatar: upload a PNG, then image / text(preset 0) / mascot(nonce 0) / null
curl -s -X POST -H 'Content-Type: image/png' --data-binary @avatar.png $BASE/v1/files
curl -s -X PATCH -H 'Content-Type: application/json' -d '{"avatar":{"kind":"image","fileId":"<fileId>"}}' $BASE/v1/bots/reasoning-bot
curl -s $BASE/v1/bots/reasoning-bot
curl -s -X PATCH -H 'Content-Type: application/json' -d '{"avatar":{"kind":"text","text":"K","preset":0}}' $BASE/v1/bots/reasoning-bot
curl -s -X PATCH -H 'Content-Type: application/json' -d '{"avatar":{"kind":"mascot","nonce":0}}' $BASE/v1/bots/reasoning-bot
curl -s -o /dev/null -w '%{http_code}\n' -X PATCH -H 'Content-Type: application/json' -d '{"avatar":{"kind":"image","fileId":"00000000-0000-0000-0000-000000000066"}}' $BASE/v1/bots/reasoning-bot  # 400
curl -s -X PATCH -H 'Content-Type: application/json' -d '{"avatar":null}' $BASE/v1/bots/reasoning-bot
```

Observed: every write above returned the documented status; the Bot detail and list projected the
same `defaultReasoning`/`avatar`; the two `run.finished` events recorded `high` (Bot default) and
`low` (input override); both refused writes left the stored value unchanged.
