#!/usr/bin/env node
// Script-generated HTML report for the #349 notify evidence lane (change
// keel-notify-evidence). It never hand-writes a result: every step's verdict is
// the one the lane wrote, every screenshot is a file the run captured, and the
// generation fails loudly instead of producing a report that references a
// missing image.
//
// Inputs (all beside the report directory):
//   steps.json            the browser + HTTP lane's steps/checks/exemptions
//   delivery/*.json       the delivery lane's per-scenario results
//   grep.json             the secret grep
//   pg-dual-implementation.txt   the PostgreSQL suite output (optional)
//   receipt.json          the process/port cleanup facts
//
// Usage:
//   node scripts/keel-notify-e2e/report.mjs <run-dir>
//
// A PNG under shots/ must decode (signature + IHDR + IEND), or generation
// fails: a report with a 404 image is worse than no report.
import fs from "node:fs";
import path from "node:path";

const dir = path.resolve(process.argv[2] ?? ".");
const stepsPath = path.join(dir, "steps.json");
if (!fs.existsSync(stepsPath)) {
  console.error(`missing ${stepsPath}`);
  process.exit(1);
}
const steps = JSON.parse(fs.readFileSync(stepsPath, "utf8"));
const PNG_SIG = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);

const readJSON = (file) => (fs.existsSync(file) ? JSON.parse(fs.readFileSync(file, "utf8")) : null);
const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[ch]);

// A screenshot must be a decodable PNG inside the run directory.
for (const step of steps.steps ?? []) {
  if (step.kind !== "screenshot" || !step.file) continue;
  const file = path.join(dir, step.file);
  if (!fs.existsSync(file)) throw new Error(`screenshot missing: ${file}`);
  const buf = fs.readFileSync(file);
  if (buf.length < 33 || !buf.subarray(0, 8).equals(PNG_SIG)) throw new Error(`not a PNG: ${file}`);
  if (buf.toString("ascii", 12, 16) !== "IHDR") throw new Error(`PNG has no IHDR: ${file}`);
  if (!buf.subarray(buf.length - 8, buf.length - 4).equals(Buffer.from("IEND", "ascii"))) {
    throw new Error(`PNG truncated (no IEND): ${file}`);
  }
}
// A report that shows the same pixels under two labels is a lying report.
const shotShas = new Map((steps.screenshots ?? []).map((entry) => [entry.file, entry.sha256]));
const openingSha = shotShas.get("shots/03-notifications-panel.png");
const settledSha = shotShas.get("shots/04-notifications-live.png");
if (openingSha && settledSha && openingSha === settledSha) {
  throw new Error("shots/03-notifications-panel.png and shots/04-notifications-live.png are the same frame");
}

// Delivery scenarios, PostgreSQL output, grep and receipt.
const deliveryDir = path.join(dir, "delivery");
const delivery = fs.existsSync(deliveryDir)
  ? fs.readdirSync(deliveryDir)
      .filter((name) => name.endsWith(".json") && !name.endsWith(".material.json"))
      .sort()
      .map((name) => ({ name, doc: readJSON(path.join(deliveryDir, name)) }))
      .filter((entry) => entry.doc)
  : [];
const grep = readJSON(path.join(dir, "grep.json"));
const receipt = readJSON(path.join(dir, "receipt.json"));
const pgText = fs.existsSync(path.join(dir, "pg-dual-implementation.txt"))
  ? fs.readFileSync(path.join(dir, "pg-dual-implementation.txt"), "utf8")
  : null;

const pgSummary = pgText
  ? {
      pass: (pgText.match(/^--- PASS:/gm) ?? []).length,
      fail: (pgText.match(/^--- FAIL:/gm) ?? []).length,
      skips: (pgText.match(/^--- SKIP:/gm) ?? []).length,
      dsnSkips: (pgText.match(/KEEL_TEST_DSN not set/g) ?? []).length,
      packages: [...pgText.matchAll(/^ok\s+([^\t]+)\t/gm)].map((match) => match[1]),
      deviceWrappers: [
        "TestPGNotificationDeviceUpsertBranches",
        "TestPGNotificationDeviceListPagination",
        "TestPGNotificationDeviceDisableIdempotence",
        "TestPGNotificationDeviceTouchThrottle",
        "TestPGNotificationDeviceConcurrentUpsert",
        "TestPGNotificationDeviceActiveAndGone",
        "TestPGNotificationDeviceSchemaAndRLS",
      ].map((name) => ({ name, passed: new RegExp(`^--- PASS: ${name} `, "m").test(pgText) })),
    }
  : null;

const deliveryTotal = delivery.reduce((sum, entry) => sum + (entry.doc.assertions?.length ?? 0), 0);
const deliveryFailed = delivery.reduce(
  (sum, entry) => sum + (entry.doc.assertions ?? []).filter((a) => !a.ok).length,
  0,
);
const browserChecks = steps.assertions ?? { total: 0, passed: 0 };
const pgFailed = pgSummary ? pgSummary.fail + pgSummary.dsnSkips : 0;
const pgMissing = pgSummary
  ? pgSummary.deviceWrappers.filter((wrapper) => !wrapper.passed).length
  : 0;
const grepLeaks = (grep?.leaks?.length ?? 0) + (grep?.endpointPathLeaks?.length ?? 0);
const verdict =
  deliveryFailed === 0 &&
  browserChecks.passed === browserChecks.total &&
  grepLeaks === 0 &&
  (!pgSummary || (pgFailed === 0 && pgMissing === 0))
    ? "PASS"
    : "FAIL";

const shotFor = (file) => `<figure><img src="${esc(file)}" alt="${esc(file)}" loading="lazy" /><figcaption>${esc(file)}</figcaption></figure>`;
const badge = (ok) => `<span class="badge ${ok ? "ok" : "fail"}">${ok ? "PASS" : "FAIL"}</span>`;

const browserRows = (steps.checks ?? [])
  .map(
    (check) => `<tr>
      <td>${badge(check.ok)}</td>
      <td>${esc(check.label)}</td>
      <td><code>${esc(check.detail ? JSON.stringify(check.detail) : "")}</code></td>
    </tr>`,
  )
  .join("");

const deliverySections = delivery
  .map((entry) => {
    const doc = entry.doc;
    const rows = (doc.assertions ?? [])
      .map(
        (a) => `<tr><td>${badge(a.ok)}</td><td>${esc(a.label)}</td><td><code>${esc(a.detail ?? "")}</code></td></tr>`,
      )
      .join("");
    const extra = doc.extra
      ? `<pre>${esc(JSON.stringify(doc.extra, null, 2))}</pre>`
      : "";
    return `<section class="card">
      <h3>${esc(doc.name)} ${badge(doc.passed)}</h3>
      <table><thead><tr><th>Result</th><th>Assertion</th><th>Detail</th></tr></thead><tbody>${rows}</tbody></table>
      ${extra}
    </section>`;
  })
  .join("");

const exemptions = (steps.exemptions ?? [])
  .map((entry) => `<li><strong>${esc(entry.label)}</strong><br /><span>${esc(entry.reason)}</span></li>`)
  .join("");

const shots = (steps.steps ?? []).filter((step) => step.kind === "screenshot");
const shotGrid = shots.map((step) => shotFor(step.file)).join("");
const shotMeta = (steps.screenshots ?? []).length
  ? `<section class="card"><h3>Distinct captured frames</h3>
     <table><thead><tr><th>File</th><th>sha256</th><th>Bytes</th><th>Badge state</th></tr></thead><tbody>
     ${(steps.screenshots ?? []).map((entry) => `<tr><td><code>${esc(entry.file)}</code></td>
       <td><code>${esc(entry.sha256)}</code></td><td>${esc(entry.bytes)}</td>
       <td><code>${esc(JSON.stringify(entry.state))}</code></td></tr>`).join("")}
     </tbody></table></section>`
  : "";

const pgSection = pgSummary
  ? `<section class="card">
      <h3>PostgreSQL dual implementation ${badge(pgFailed === 0 && pgMissing === 0)}</h3>
      <p class="stats">PASS <b>${pgSummary.pass}</b> · FAIL <b>${pgSummary.fail}</b> · SKIP <b>${pgSummary.skips}</b> · DSN-gated skips <b>${pgSummary.dsnSkips}</b></p>
      <p>Packages: <code>${esc(pgSummary.packages.join(", "))}</code></p>
      <table><thead><tr><th>Result</th><th>Notification-device PostgreSQL wrapper</th></tr></thead><tbody>
      ${pgSummary.deviceWrappers.map((w) => `<tr><td>${badge(w.passed)}</td><td><code>${esc(w.name)}</code></td></tr>`).join("")}
      </tbody></table>
    </section>`
  : `<section class="card"><h3>PostgreSQL dual implementation</h3>
      <p class="warn">Not run in this pass (no local PostgreSQL). The suites skip without KEEL_TEST_DSN; a skip is not a pass.</p></section>`;

const grepCounts = Object.entries(grep?.materialCounts ?? {})
  .map(([kind, count]) => `${kind}=${count}`)
  .join(", ");
const grepMat = Object.values(grep?.materialCounts ?? {}).reduce((sum, count) => sum + count, 0);
const grepSection = grep
  ? `<section class="card">
      <h3>Secret grep ${badge((grep.leaks?.length ?? 0) === 0 && (grep.endpointPathLeaks?.length ?? 0) === 0)}</h3>
      <p class="stats">Inspected <b>${grep.inspectedBodies}</b> response bodies + <b>${grep.inspectedLogBytes}</b> log bytes
       · run-generated material values <b>${grepMat}</b> (${esc(grepCounts)}) · leaks <b>${grep.leaks?.length ?? 0}</b>
       · endpoint-path leaks <b>${grep.endpointPathLeaks?.length ?? 0}</b>
       · public-key exposure by contract <b>${grep.allowedPublicKeyExposure?.length ?? 0}</b></p>
      <pre>${esc(JSON.stringify({
        method: grep.method,
        materialCounts: grep.materialCounts,
        inspected: grep.inspected,
        inspectedBytes: grep.inspectedBytes,
        allowedPublicKeyExposure: grep.allowedPublicKeyExposure,
        leaks: grep.leaks,
        endpointPathLeaks: grep.endpointPathLeaks,
      }, null, 2))}</pre>
    </section>`
  : "";

const receiptSection = receipt
  ? `<section class="card">
      <h3>Process and port cleanup ${badge(Object.values(receipt.portsReleased ?? {}).every((v) => v === "yes"))}</h3>
      <pre>${esc(JSON.stringify(receipt, null, 2))}</pre>
    </section>`
  : "";

const html = `<!doctype html>
<html lang="zh">
<head>
<meta charset="utf-8" />
<title>keel-notify-devices #349 · evidence</title>
<style>
  :root { color-scheme: dark; }
  body { margin: 0; padding: 32px; background: #14161a; color: #e7e9ee;
         font: 14px/1.6 -apple-system, "Segoe UI", "PingFang SC", sans-serif; }
  h1 { font-size: 24px; margin: 0 0 4px; }
  h2 { font-size: 18px; margin: 32px 0 12px; border-bottom: 1px solid #2a2e36; padding-bottom: 8px; }
  h3 { font-size: 15px; margin: 0 0 10px; }
  .verdict { display: inline-block; padding: 4px 14px; border-radius: 999px; font-weight: 700;
             background: #15351f; color: #6ee7a0; border: 1px solid #2f6b45; }
  .verdict.bad { background: #3a1a1a; color: #f98b8b; border-color: #7a3434; }
  .sub { color: #98a0ae; margin: 0 0 24px; }
  .card { background: #1b1e24; border: 1px solid #2a2e36; border-radius: 10px; padding: 16px; margin: 0 0 16px; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; }
  th, td { text-align: left; padding: 6px 8px; border-bottom: 1px solid #262a32; vertical-align: top; }
  th { color: #98a0ae; font-weight: 600; }
  code, pre { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; }
  pre { background: #101318; border: 1px solid #262a32; border-radius: 8px; padding: 12px;
        overflow: auto; max-height: 360px; white-space: pre-wrap; }
  .badge { display: inline-block; padding: 1px 8px; border-radius: 6px; font-size: 11px;
           font-weight: 700; letter-spacing: .02em; }
  .badge.ok { background: #15351f; color: #6ee7a0; }
  .badge.fail { background: #3a1a1a; color: #f98b8b; }
  .stats b { color: #cbd3e1; }
  .warn { color: #f5c97b; }
  .shots { display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 14px; }
  figure { margin: 0; background: #101318; border: 1px solid #262a32; border-radius: 8px; overflow: hidden; }
  figure img { display: block; width: 100%; height: auto; }
  figcaption { padding: 6px 10px; color: #98a0ae; font-size: 11px; }
  ol.exemptions { margin: 0; padding-left: 20px; }
  ol.exemptions li { margin: 0 0 10px; }
</style>
</head>
<body>
<h1>keel-notify-devices (#349) · acceptance evidence</h1>
<p class="sub">Follow-up change <code>keel-notify-evidence</code> · base <code>${esc(steps.base)}</code>
 · commit <code>${esc(steps.commit ?? "(see receipt)")}</code> · tree <code>${esc(steps.tree ?? "")}</code> · generated by
 <code>scripts/keel-notify-e2e/report.mjs</code> at ${esc(new Date().toISOString())}</p>
<p><span class="verdict ${verdict === "PASS" ? "" : "bad"}">${verdict}</span>
 · delivery ${deliveryTotal - deliveryFailed}/${deliveryTotal} ·
 browser/HTTP ${browserChecks.passed}/${browserChecks.total} ·
 ${pgSummary ? `PostgreSQL ${pgSummary.pass} pass / ${pgFailed} fail` : "PostgreSQL skipped"} ·
 exemptions ${(steps.exemptions ?? []).length}</p>

<h2>1. Delivery lane (real notify.Service + real webpush.Pusher)</h2>
<p class="sub">Each scenario runs the product's real pipeline in-process. The only substituted
seams are the resolver (DNS) and the sender (the push service); the endpoint policy,
encryption, VAPID signing, per-device fan-out and the 410 handling are the shipped code.</p>
${deliverySections || "<p class=\"warn\">No delivery scenario ran.</p>"}

<h2>2. Browser + HTTP lane (real keel serve, real web client)</h2>
<section class="card">
<table><thead><tr><th>Result</th><th>Check</th><th>Detail</th></tr></thead><tbody>${browserRows}</tbody></table>
</section>
${shotGrid ? `<h3>Screenshots</h3><div class="shots">${shotGrid}</div>${shotMeta}` : ""}

<h2>3. Security negative controls and secret grep</h2>
${grepSection}

<h2>4. PostgreSQL dual implementation (keel-notify-devices 6.2)</h2>
${pgSection}

<h2>5. Exemptions (each printed with its reason)</h2>
${
  exemptions
    ? `<section class="card"><ol class="exemptions">${exemptions}</ol></section>`
    : "<p>None.</p>"
}

<h2>6. Process and port cleanup</h2>
${receiptSection}
</body>
</html>
`;

fs.writeFileSync(path.join(dir, "report.html"), html);
console.log(`report: ${path.join(dir, "report.html")}`);
console.log(`verdict: ${verdict} · delivery failed ${deliveryFailed} · browser failed ${
  browserChecks.total - browserChecks.passed
}${pgSummary ? ` · PostgreSQL failed ${pgFailed + pgMissing}` : ""}`);
if (verdict !== "PASS") process.exit(1);
