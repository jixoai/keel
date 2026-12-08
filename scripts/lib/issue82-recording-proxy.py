"""Recording proxy in front of the real upstream (issue #82 evidence).

Records one JSON line per request: path, model, max_tokens, stream, hasTools,
authPresent (boolean only — the credential value is never read or written).
Forwards every header except Host/Connection to the real upstream.

AUTH_INJECT_ENV, when set, names an environment variable whose value replaces
the client's Authorization header. That is the UI-evidence mode: a screenshot
must not carry even a masked prefix of the account's real key, so the browser
types a dummy value (stored as the provider's reference) and this proxy attaches
the real credential upstream. The value is read from the environment and never
logged.
"""
import json, os, sys, urllib.error, urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORT = int(os.environ['PROXY_PORT'])
LOG = os.environ['PROXY_LOG']
UPSTREAM = os.environ['KEEL_AITEST_BASE_URL'].rstrip('/')

def log(entry):
    with open(LOG, 'a', encoding='utf-8') as fh:
        fh.write(json.dumps(entry, ensure_ascii=False) + '\n')

def upstream_url(path):
    return UPSTREAM + path

class Handler(BaseHTTPRequestHandler):
    protocol_version = 'HTTP/1.1'

    def _forward(self):
        length = int(self.headers.get('Content-Length') or 0)
        raw = self.rfile.read(length) if length else b''
        doc = {}
        if raw:
            try: doc = json.loads(raw)
            except Exception: doc = {}
        entry = {
            'method': self.command,
            'path': self.path,
            'model': doc.get('model'),
            'maxTokens': doc.get('max_tokens'),
            'stream': doc.get('stream'),
            'hasTools': bool(doc.get('tools')),
            'authPresent': bool(self.headers.get('Authorization')),
        }
        log(entry)
        inject_env = os.environ.get('AUTH_INJECT_ENV', '')
        inject = os.environ.get(inject_env, '') if inject_env else ''
        req = urllib.request.Request(upstream_url(self.path), data=raw if raw else None, method=self.command)
        for key, value in self.headers.items():
            if key.lower() in ('host', 'connection', 'content-length', 'transfer-encoding', 'authorization'):
                continue
            req.add_header(key, value)
        if inject:
            req.add_header('Authorization', 'Bearer ' + inject)
        elif self.headers.get('Authorization'):
            req.add_header('Authorization', self.headers['Authorization'])
        try:
            try:
                resp = urllib.request.urlopen(req, timeout=300)
                status = resp.status
            except urllib.error.HTTPError as exc:
                resp, status = exc, exc.code
            self.send_response(status)
            for key in ('Content-Type', 'Content-Encoding'):
                value = resp.headers.get(key)
                if value: self.send_header(key, value)
            self.send_header('Connection', 'close')
            self.end_headers()
            while True:
                chunk = resp.read(4096)
                if not chunk: break
                self.wfile.write(chunk); self.wfile.flush()
            resp.close()
        except (BrokenPipeError, ConnectionResetError):
            pass
        except Exception as exc:  # noqa: BLE001
            log({'method': self.command, 'path': self.path, 'error': type(exc).__name__})

    do_GET = _forward
    do_POST = _forward

    def log_message(self, *args):
        pass

ThreadingHTTPServer(('127.0.0.1', PORT), Handler).serve_forever()
