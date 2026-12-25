#!/usr/bin/env python3
"""A local stand-in for a provider's model-catalog endpoint (issue #55 E2E).

The UI's probe does one GET <base>/models. This answers the OpenAI-shaped list
with two model ids so the add-provider flow has a live line-up to select from.
This server itself ignores credentials, but the E2E provider is declared
`access.type=api-key` with `ref: secret:provider_magpie` — the keel process
resolves that stored secret and sends it; anything else is refused by the
provider credential gate before the probe gets here.
"""
import json
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

MODELS = ["deepseek-v4.1-flash", "deepseek-v4.1-pro"]


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):  # noqa: N802 (http.server API)
        path = self.path.split("?", 1)[0].rstrip("/")
        if path not in ("/v1/models", "/models"):
            self.send_error(404, "not a model catalog")
            return
        body = json.dumps(
            {"object": "list", "data": [{"id": model, "object": "model"} for model in MODELS]}
        ).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
        sys.stderr.write("fake-provider: GET %s -> 200 (%d models)\n" % (self.path, len(MODELS)))
        sys.stderr.flush()

    def log_message(self, fmt, *args):
        sys.stderr.write("fake-provider: " + fmt % args + "\n")
        sys.stderr.flush()


if __name__ == "__main__":
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 13792
    server = ThreadingHTTPServer(("127.0.0.1", port), Handler)
    sys.stderr.write("fake-provider: listening on http://127.0.0.1:%d\n" % port)
    sys.stderr.flush()
    server.serve_forever()
