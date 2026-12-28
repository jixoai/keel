#!/usr/bin/env bash
# Real-payload E2E for the provider probe (issue #82): the shapes a real
# OpenAI-compatible gateway publishes — object modalities, the `tool_call`
# boolean and display-name-vs-id — proven against the real upstream end to end.
#
# Phases:
#   1. store the credential through the Settings API (server-side secret, never
#      in the document, never in the log);
#   2. probe the real upstream through POST /v1/providers/{id}/test and assert
#      365 models, 294 image-capable rows, 365 tool-capable rows and
#      group/free's ctx/output/image/tools/reasoning/levels/source;
#   3. save the document with the discovered wire id and run a real completion
#      (group/free) through an owned session, asserting a non-empty answer;
#   4. (optional) the recording proxy proves the wire body carries the model id.
#
# Credentials come from the environment only:
#   KEEL_AITEST_BASE_URL / KEEL_AITEST_MODEL / KEEL_AITEST_API_KEY
# They are never printed, never written to a file and never appear in the
# evidence. The models document names the credential by reference
# (`secret:provider_<id>...`), and the value is stored once through the API.
#
# Storage: core storage is SQLite (the kernel binds only github.com/liustack/sqlite;
# a postgres core is refused at config load). The flow needs a fork-capable
# backend (the runner reads a session's fork prefix on every run); SQLite
# implements the session fork fact (tenant schema v19). Pass an existing
# dedicated SQLite control path whose file name contains `e2e`:
#   KEEL_E2E_DSN=sqlite:/tmp/keel_e2e_issue82/runtime.db
# The caller owns that database and its freshness: the flow writes a provider, a
# session and events into it, and it neither drops nor inspects the schema.
#
# Usage:
#   scripts/provider-real-payload-e2e.sh            # API phase
#   scripts/provider-real-payload-e2e.sh --wire     # + recording proxy
#   scripts/provider-real-payload-e2e.sh --check    # resolve configuration only
#
# Exit codes: 0 pass; 1 assertion/runtime failure; 2 blocked (credentials, DSN
# or the Go toolchain missing).
#
# Evidence (raw, /tmp only, never committed): $KEEL_E2E_EVIDENCE_DIR/
#   server.log, probe.json, completion.json, settings-final.json, wire.json
#   (with --wire). Set KEEL_E2E_SUMMARY_DIR to also copy those four redacted
#   summaries into the OpenSpec change's evidence directory.
set -euo pipefail
umask 077
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

WIRE=0
MODE=run
for arg in "$@"; do
  case "$arg" in
    --wire) WIRE=1 ;;
    --check) MODE=check ;;
    -h|--help) sed -n '2,45p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "unknown argument: $arg" >&2; exit 2 ;;
  esac
done

say() { printf '%s\n' "$*"; }
info() { printf '[issue82] %s\n' "$*" >&2; }
die() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }
blocked() { printf 'BLOCKED: %s\n' "$*" >&2; exit 2; }

for name in KEEL_AITEST_BASE_URL KEEL_AITEST_MODEL KEEL_AITEST_API_KEY; do
  [ -n "${!name:-}" ] || blocked "$name is not set (read the test account's env file into this shell; the value is never printed)"
done
BASE_URL="${KEEL_AITEST_BASE_URL%/}"
MODEL_REF="$KEEL_AITEST_MODEL"
[ "$MODE" = "check" ] && { say "configuration resolved: model reference and endpoint are set (values withheld)"; exit 0; }

# The run touches a real endpoint, a Postgres database and the local shell
# tooling. Name every missing tool up front, before any state is written.
for tool in go python3 curl openssl uuidgen git; do
  command -v "$tool" >/dev/null 2>&1 || blocked "$tool is not on PATH (required by this run)"
done

DSN="${KEEL_E2E_DSN:-}"
[ -n "$DSN" ] || blocked "KEEL_E2E_DSN is not set: this flow needs a fresh dedicated SQLite control file (sqlite:<path>, file name contains e2e)"
case "$DSN" in
  sqlite:*) ;;
  postgres://*|postgresql://*) blocked "KEEL_E2E_DSN must be a sqlite:<path> DSN: the kernel binds only github.com/liustack/sqlite; a postgres core is refused at config load" ;;
  *) blocked "KEEL_E2E_DSN must be a sqlite:<path> DSN" ;;
esac
case "$DSN" in *e2e*) ;; *) blocked "KEEL_E2E_DSN must name a dedicated e2e database file" ;; esac
SQLITE_PATH="${DSN#sqlite:}"
case "$SQLITE_PATH" in
  ///*) SQLITE_PATH="${SQLITE_PATH:2}" ;;
  //*) SQLITE_PATH="${SQLITE_PATH#//}" ;;
esac

PORT="${KEEL_E2E_PORT:-13649}"
case "$PORT" in ''|*[!0-9]*) blocked "KEEL_E2E_PORT=$PORT is not a numeric port" ;; esac
if [ "$PORT" -lt 13610 ] || [ "$PORT" -gt 13799 ]; then
  blocked "KEEL_E2E_PORT=$PORT outside the project's 13610-13799 range"
fi

HEAD_SHA="$(git rev-parse --verify HEAD 2>/dev/null)" || blocked "this worktree has no HEAD commit to record"
GO_VERSION="$(go env GOVERSION 2>/dev/null || true)"
[ -n "$GO_VERSION" ] || blocked "go env GOVERSION answered nothing"
BUILD_FLAGS="-trimpath -buildvcs=false"

EVIDENCE_DIR="${KEEL_E2E_EVIDENCE_DIR:-$(mktemp -d /tmp/keel-issue82.XXXXXX)}"
mkdir -p "$EVIDENCE_DIR"
EVIDENCE_DIR="$(cd "$EVIDENCE_DIR" && pwd)"
if [ -e "$EVIDENCE_DIR/serve-project/.keel/storage-identity.json" ]; then
  blocked "the evidence directory carries a previous run's storage anchor; point KEEL_E2E_EVIDENCE_DIR at a fresh directory"
fi
SUMMARY_DIR="${KEEL_E2E_SUMMARY_DIR:-}"
if [ -n "$SUMMARY_DIR" ]; then
  mkdir -p "$SUMMARY_DIR"
  SUMMARY_DIR="$(cd "$SUMMARY_DIR" && pwd)"
fi
info "evidence directory: $EVIDENCE_DIR (raw, never committed)"

# The binary is rebuilt from THIS worktree on every run: a reused build could
# serve an older parser while the evidence claims the current head. The commit,
# toolchain and exact build flags are recorded beside the results; binarySha256
# identifies the artifact but cannot by itself pin source (Go builds are not
# byte-reproducible), so headSha is the source authority.
BIN="$EVIDENCE_DIR/keel"
info "building ./cmd/keel from the current source ($HEAD_SHA, $GO_VERSION, $BUILD_FLAGS)"
go build -trimpath -buildvcs=false -o "$BIN" ./cmd/keel || die "go build ./cmd/keel failed"
if command -v shasum >/dev/null 2>&1; then
  BIN_SHA="$(shasum -a 256 "$BIN" | awk '{print $1}')"
else
  BIN_SHA="$(sha256sum "$BIN" | awk '{print $1}')"
fi
printf '%s  %s\n' "$BIN_SHA" "keel" > "$EVIDENCE_DIR/binary.sha256"
info "binary sha256: $BIN_SHA"

HOME_DIR="$EVIDENCE_DIR/keel-home"
mkdir -p "$HOME_DIR"
TENANT="$(uuidgen | tr 'A-Z' 'a-z')"
PROJECT="$EVIDENCE_DIR/serve-project"
# shellcheck source=lib/keel-project-config.sh
source "$ROOT/scripts/lib/keel-project-config.sh"
keel_write_serve_project "$PROJECT" --addr "127.0.0.1:$PORT" --auth local-only \
  --tenant "$TENANT" --sqlite-path "$SQLITE_PATH" >/dev/null || die "could not write $PROJECT/keel.toml"
printf 'version = 1\n' > "$PROJECT/global.toml"

SERVE_PID=""
stop_serve() {
  [ -n "$SERVE_PID" ] || return 0
  kill -TERM "$SERVE_PID" 2>/dev/null || true
  for _ in $(seq 1 120); do kill -0 "$SERVE_PID" 2>/dev/null || break; sleep 0.1; done
  kill -KILL "$SERVE_PID" 2>/dev/null || true
  wait "$SERVE_PID" 2>/dev/null || true
  SERVE_PID=""
}
PROXY_PID=""
stop_proxy() { [ -n "$PROXY_PID" ] && { kill -TERM "$PROXY_PID" 2>/dev/null || true; wait "$PROXY_PID" 2>/dev/null || true; PROXY_PID=""; }; }
trap 'stop_proxy; stop_serve' EXIT

info "storage: the DSN names an e2e database (its value is never printed)"

# One ephemeral deployment key per run: the credential reaches the encrypted
# tenant store and the models document only holds its reference. The key is
# generated in-process and never written anywhere.
KEEL_SECRET_KEY="$(openssl rand -hex 32)"
KEEL_HOME="$HOME_DIR" KEEL_SECRET_KEY="$KEEL_SECRET_KEY" \
  KEEL_SERVE_WEB_DIR="${KEEL_SERVE_WEB_DIR:-$ROOT/web/dist/web/keel/Keel}" \
  "$BIN" serve --project "$PROJECT" --config "$PROJECT/global.toml" -cas "$EVIDENCE_DIR/cas" \
  >>"$EVIDENCE_DIR/server.log" 2>&1 &
SERVE_PID=$!

for _ in $(seq 1 150); do
  body="$(curl -fsS -m 2 "http://127.0.0.1:$PORT/v1/health" 2>/dev/null || true)"
  if [ -n "$body" ]; then
    pid="$(printf '%s' "$body" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("pid"))')"
    [ "$pid" = "$SERVE_PID" ] || die "port $PORT answers with pid $pid, not $SERVE_PID"
    info "keel serve healthy (pid $SERVE_PID)"
    break
  fi
  kill -0 "$SERVE_PID" 2>/dev/null || die "keel serve exited during startup; see $EVIDENCE_DIR/server.log"
  sleep 0.2
done

PROXY_LOG="$EVIDENCE_DIR/wire.log"
if [ "$WIRE" = "1" ]; then
  PROXY_PORT="$(python3 - <<'PYF'
import socket
for port in range(13660, 13799):
    with socket.socket() as sock:
        try:
            sock.bind(('127.0.0.1', port))
        except OSError:
            continue
        print(port)
        break
PYF
)"
  [ -n "$PROXY_PORT" ] || blocked "no free port in 13660-13798 for the recording proxy"
  KEEL_AITEST_BASE_URL="$BASE_URL" PROXY_PORT=$PROXY_PORT PROXY_LOG="$PROXY_LOG" \
    python3 -I "$ROOT/scripts/lib/issue82-recording-proxy.py" >>"$EVIDENCE_DIR/proxy.out" 2>&1 &
  PROXY_PID=$!
  sleep 0.5
  kill -0 "$PROXY_PID" 2>/dev/null || die "recording proxy did not start"
  PROVIDER_BASE="http://127.0.0.1:$PROXY_PORT/v1"
else
  PROVIDER_BASE="$BASE_URL/v1"
fi

BASE="http://127.0.0.1:$PORT" EVIDENCE="$EVIDENCE_DIR" PROVIDER_BASE="$PROVIDER_BASE" \
  MODEL_REF="$MODEL_REF" PROVIDER_KEY="$KEEL_AITEST_API_KEY" BINARY_SHA="$BIN_SHA" \
  HEAD_SHA="$HEAD_SHA" GO_VERSION="$GO_VERSION" BUILD_FLAGS="$BUILD_FLAGS" \
  python3 -I - <<'PY'
import json, os, time, urllib.error, urllib.request

base = os.environ['BASE']
out = os.environ['EVIDENCE']
provider_base = os.environ['PROVIDER_BASE']
model_ref = os.environ['MODEL_REF']
key = os.environ['PROVIDER_KEY']
checks = []

def add(label, ok, detail=None):
    checks.append({'label': label, 'ok': bool(ok), 'detail': detail})
    print(('ok   ' if ok else 'FAIL ') + label, flush=True)
    if not ok:
        raise SystemExit('assertion failed: ' + label)

def call(method, path, body=None, timeout=30):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base + path, data=data, method=method,
                                 headers={'Content-Type': 'application/json'})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return r.status, json.loads(r.read() or b'{}')
    except urllib.error.HTTPError as e:
        try:
            return e.code, json.loads(e.read() or b'{}')
        except Exception:
            return e.code, {}

provider_id = 'magpie-issue82'

# 1. credential through the Settings API: a value goes to the encrypted tenant
#    secret store; the document only ever gets its reference.
status, credential = call('PUT', f'/v1/settings/providers/{provider_id}/credential', {'value': key})
add('PUT credential stores a reference (no value in the response)', status == 200 and
    credential.get('secretRef', '').startswith('secret:'), {'status': status})

# 2. the provider document: the account's documented reference is the display
#    name (`free` on the real catalog); this phase saves it first and asserts the
#    probe names the wire id on an issue (the P2 resolution), then saves the id.
status, current = call('GET', '/v1/settings/models')
document = current['document']
providers = [p for p in document.get('providers', []) if p.get('id') != provider_id]
providers.append({
    'id': provider_id, 'name': 'Magpie (issue #82 E2E)',
    'api': {'type': 'openai-chat-completions', 'baseUrl': provider_base},
    'access': {'type': 'api-key', 'ref': credential['secretRef']},
    'modelIds': [model_ref], 'visibility': 'visible',
})
document['providers'] = providers
document['expectedRevision'] = current['revision']
status, saved = call('PUT', '/v1/settings/models', document)
add('save provider with the account\'s model reference', status == 200, {'status': status})

status, probe = call('POST', f'/v1/providers/{provider_id}/test', timeout=120)
add('probe answers ready', status == 200 and probe.get('ok') and probe.get('status') == 'ready',
    {'status': status, 'probe': probe.get('status'), 'error': probe.get('error')})
add('probe answers 365 models', probe.get('modelCount') == 365 and len(probe.get('models') or []) == 365)
add('probe answers 365 modelDetails', len(probe.get('modelDetails') or []) == 365)
rows = probe['modelDetails']
free = next(r for r in rows if r['modelId'] == 'group/free')
add('group/free context 983040', free['contextWindow'] == 983040, free['contextWindow'])
add('group/free output 65536', free['maxOutputTokens'] == 65536, free['maxOutputTokens'])
add('group/free image input (object modalities)', free['supportsImage'] is True)
add('group/free tools (tool_call boolean)', free['supportsTools'] is True)
add('group/free reasoning high', free['supportsReasoning'] is True and free['reasoningLevels'] == ['high'], free['reasoningLevels'])
add('group/free source upstream', free['source'] == 'upstream', free['source'])
add('294 image-capable rows', sum(1 for r in rows if r['supportsImage']) == 294)
add('365 tool-capable rows', sum(1 for r in rows if r['supportsTools']) == 365)
add('the label vs id mismatch is reported on the provider',
    any('display name' in i.get('message', '') and 'group/free' in i.get('message', '')
        for i in (probe.get('issues') or [])), probe.get('issues'))

# 3. save what the UI saves after the probe (the wire id) and run for real.
document['providers'] = [dict(p, modelIds=['group/free'], access={'type': 'api-key', 'ref': credential['secretRef']},
                              api={'type': 'openai-chat-completions', 'baseUrl': provider_base})
                         if p['id'] == provider_id else p for p in document['providers']]
document['selection'] = {'providerId': provider_id, 'modelId': 'group/free', 'reasoningLevel': 'high'}
status, current = call('GET', '/v1/settings/models')
document['expectedRevision'] = current['revision']
status, saved = call('PUT', '/v1/settings/models', document)
add('save the discovered wire id', status == 200 and saved.get('selection', {}).get('modelId') == 'group/free',
    saved.get('selection'))

status, session = call('POST', '/v1/sessions', {'botId': 'owner'})
add('create an owned session', status == 201, {'status': status})
sid = session['sessionId']
status, receipt = call('POST', f'/v1/sessions/{sid}/input', {
    'text': 'Reply with exactly: ok', 'requestId': 'issue82-real-payload-e2e',
    'selection': {'providerId': provider_id, 'modelId': 'group/free', 'reasoningLevel': 'high'},
})
add('commit the input', status == 201, {'status': status, 'seq': receipt.get('seq')})

deadline = time.monotonic() + 180
final = None
finished = None
while time.monotonic() < deadline:
    status, body = call('GET', f'/v1/sessions/{sid}/events?limit=500')
    final = None
    for ev in body.get('events') or []:
        payload = ev.get('payload')
        if isinstance(payload, str):
            try: payload = json.loads(payload)
            except Exception: payload = {}
        if not isinstance(payload, dict): payload = {}
        if ev.get('kind') == 'assistant.message' and payload.get('stopReason') == 'end_turn':
            final = ''.join(b.get('text', '') for b in (payload.get('content') or [])
                            if isinstance(b, dict) and b.get('type') == 'text')
        if ev.get('kind') == 'run.finished':
            finished = payload
    # The assistant's end_turn commits before the run's settle (and its
    # run.finished summary with the turn count), so wait for both rather than
    # stopping at the first answer and recording turns:null.
    if final is not None and finished is not None:
        break
    time.sleep(2)
add('real completion returns content', bool(final and final.strip()), {'content': final})
# The assistant's end_turn commits before the run's settle does: poll the run
# until it reaches a terminal status (a still-running read is not a failure).
run = {}
for _ in range(60):
    status, run = call('GET', f'/v1/sessions/{sid}/run')
    if run.get('status') in ('done', 'failed', 'cancelled'):
        break
    time.sleep(0.5)
add('the run finished done', run.get('status') == 'done',
    {'status': run.get('status'), 'lastError': run.get('lastError'), 'finished': finished})

summary = {
    'headSha': os.environ.get('HEAD_SHA', ''),
    'goVersion': os.environ.get('GO_VERSION', ''),
    'buildFlags': os.environ.get('BUILD_FLAGS', ''),
    'binarySha256': os.environ.get('BINARY_SHA', ''),
    'apiChecks': len(checks),
    'providerId': provider_id, 'modelReference': model_ref, 'modelId': 'group/free',
    'modelCount': probe.get('modelCount'), 'latencyMs': probe.get('latencyMs'),
    'imageRows': sum(1 for r in rows if r['supportsImage']),
    'toolRows': sum(1 for r in rows if r['supportsTools']),
    'groupFree': {k: free[k] for k in ('modelId', 'displayName', 'contextWindow', 'maxOutputTokens',
                                       'supportsImage', 'supportsTools', 'supportsReasoning',
                                       'reasoningLevels', 'source')},
    'documentSelection': saved.get('selection'),
    'completion': {'content': final, 'runStatus': run.get('status'), 'turns': (finished or {}).get('turns')},
    'checks': checks,
}
probe_evidence = {
    'headSha': summary['headSha'],
    'goVersion': summary['goVersion'],
    'buildFlags': summary['buildFlags'],
    'binarySha256': summary['binarySha256'],
    'apiChecks': summary['apiChecks'],
    'probe': {k: summary[k] for k in ('modelCount', 'latencyMs', 'imageRows', 'toolRows', 'groupFree')},
    'documentSelection': summary['documentSelection'],
    'completion': summary['completion'],
    'checks': summary['checks'],
}
with open(os.path.join(out, 'probe.json'), 'w', encoding='utf-8') as fh:
    json.dump(probe_evidence, fh, ensure_ascii=False, indent=2)
with open(os.path.join(out, 'completion.json'), 'w', encoding='utf-8') as fh:
    json.dump(summary['completion'], fh, ensure_ascii=False, indent=2)
with open(os.path.join(out, 'settings-final.json'), 'w', encoding='utf-8') as fh:
    json.dump(summary['documentSelection'], fh, ensure_ascii=False, indent=2)
print(json.dumps(summary['completion'], ensure_ascii=False))
print('%d/%d API checks passed' % (len(checks), len(checks)))
PY

if [ "$WIRE" = "1" ]; then
  python3 -I - "$PROXY_LOG" "$EVIDENCE_DIR/wire.json" <<'PY'
import json, sys
entries = [json.loads(line) for line in open(sys.argv[1], encoding='utf-8') if line.strip()]
requests = [e for e in entries if e.get('method') == 'POST' and e.get('path', '').endswith('/chat/completions')]
assert requests, 'the recording proxy saw no chat completion'
wire = requests[-1]
assert wire.get('model') == 'group/free', wire
assert (wire.get('maxTokens') or 0) >= 600, wire
assert wire.get('authPresent') is True, wire
assert 'error' not in wire, wire
json.dump({'wire': {k: wire[k] for k in ('path', 'model', 'maxTokens', 'stream', 'hasTools', 'authPresent')},
           'wireChecks': 5},
          open(sys.argv[2], 'w', encoding='utf-8'), indent=2)
print('wire evidence:', json.dumps(wire))
print('5/5 wire assertions passed')
PY
  # probe.json carries the same nested wire block as wire.json, so the
  # committed summary is exactly the shape the script writes.
  python3 -I - "$EVIDENCE_DIR/probe.json" "$EVIDENCE_DIR/wire.json" <<'PY'
import json, sys
probe = json.load(open(sys.argv[1], encoding='utf-8'))
wire = json.load(open(sys.argv[2], encoding='utf-8'))
probe['wire'] = wire
json.dump(probe, open(sys.argv[1], 'w', encoding='utf-8'), ensure_ascii=False, indent=2)
PY
  info "the recording proxy saw: $(cat "$EVIDENCE_DIR/wire.json")"
fi

if [ -n "$SUMMARY_DIR" ]; then
  for name in probe.json completion.json settings-final.json; do
    cp "$EVIDENCE_DIR/$name" "$SUMMARY_DIR/$name"
  done
  if [ "$WIRE" = "1" ]; then
    cp "$EVIDENCE_DIR/wire.json" "$SUMMARY_DIR/wire.json"
  fi
  info "redacted summaries copied to $SUMMARY_DIR"
fi

info "PASS: probe + completion against the real upstream (evidence: $EVIDENCE_DIR)"
