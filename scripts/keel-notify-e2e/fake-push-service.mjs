#!/usr/bin/env node
// Local fake push service for the #349 E2E lane (change keel-notify-evidence).
//
// It is the destination the product's real webpush.Pusher sends real HTTP POSTs
// to in shared mode (scripts/keel-notify-e2e/delivery --push-url). It answers by
// path so the lane can exercise every status code the Pusher classifies:
//
//   POST /push/online   201 (sent)
//   POST /push/offline  201 (sent)
//   POST /push/gone     410 (gone; the product disables the device)
//   POST /push/denied   403 (unauthorized; the product keeps the device)
//   POST /push/slow     429 (rate limited)
//   POST /push/large    413 (too large)
//   POST /push/error    503 (failed)
//
// Every request is appended to PUSH_LOG as one JSON line (path, method, the
// header NAMES — never an Authorization value — and the body byte length). It
// never stores the body, and it never echoes a header value: the encrypted body
// and the VAPID token are capability material.
//
// Usage:
//   node scripts/keel-notify-e2e/fake-push-service.mjs \
//     --port 13799 --log /abs/run/push-service.jsonl
import fs from "node:fs";
import http from "node:http";
import path from "node:path";

const args = process.argv.slice(2);
const value = (name, fallback) => {
  const index = args.indexOf(name);
  return index >= 0 && args[index + 1] ? args[index + 1] : fallback;
};

const PORT = Number(value("--port", "13799"));
const LOG = value("--log", "");
const HOST = value("--host", "127.0.0.1");

const ANSWERS = new Map([
  ["/push/online", 201],
  ["/push/offline", 201],
  ["/push/gone", 410],
  ["/push/denied", 403],
  ["/push/slow", 429],
  ["/push/large", 413],
  ["/push/error", 503],
]);

if (!LOG) {
  console.error("fake-push-service: --log is required (one JSON line per request)");
  process.exit(2);
}
fs.mkdirSync(path.dirname(LOG), { recursive: true });

const append = (entry) => {
  fs.appendFileSync(LOG, JSON.stringify(entry) + "\n");
};

const server = http.createServer((req, res) => {
  // The readiness probe is not a delivery: /healthz answers 200 and is never
  // logged, so the request log stays exactly the product's push attempts.
  if (req.url === "/healthz") {
    res.writeHead(200, { "content-type": "text/plain" });
    res.end("ok");
    return;
  }
  const chunks = [];
  let bytes = 0;
  req.on("data", (chunk) => {
    bytes += chunk.length;
    chunks.push(chunk);
  });
  req.on("end", () => {
    const answer = ANSWERS.get(req.url) ?? 410;
    // Header names only: the Authorization header is a signed VAPID JWT and the
    // body is the encrypted payload; neither is evidence this lane needs.
    append({
      at: new Date().toISOString(),
      method: req.method,
      path: req.url,
      status: answer,
      bodyBytes: bytes,
      headerNames: Object.keys(req.headers).sort(),
    });
    res.writeHead(answer, { "content-type": "text/plain" });
    res.end(String(answer));
  });
});

server.on("error", (error) => {
  console.error(`fake-push-service: ${error.message}`);
  process.exit(1);
});

server.listen(PORT, HOST, () => {
  // One line on stdout is the readiness signal run.sh waits for.
  console.log(JSON.stringify({ ready: true, host: HOST, port: PORT, log: LOG }));
});

const stop = () => server.close(() => process.exit(0));
process.on("SIGTERM", stop);
process.on("SIGINT", stop);
