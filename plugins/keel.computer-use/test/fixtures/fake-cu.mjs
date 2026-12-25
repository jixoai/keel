#!/usr/bin/env node
// Fake `fde2e-cu` CLI used by the sidecar tests. It never touches a desktop:
// it reads the one JSON command from stdin, records it, and prints a reply
// chosen by environment variables, so each test drives one documented branch.
//
// Two faces, mirroring the real CLI:
//
// 1. `exec -` (or any argv ending in `exec -`): one command JSON on stdin, one
//    ActionReply on stdout.
// 2. Read-only probes (`status --json`, `grant <resource> --json`): no stdin
//    payload, one JSON document on stdout. `FAKE_CU_READONLY_MODE` picks the
//    branch so a test can prove "unknown subcommand" and "missing CLI" behave.
//
//   FAKE_CU_MODE   ok (default) | fail | denied | multiline-fail | garbage |
//                  huge | slow | exit-nonzero | empty
//   FAKE_CU_ECHO   file path: the exact stdin payload is written there
//   FAKE_CU_ENV_DUMP file path: the child's environment is written there
//   FAKE_CU_SIZE   bytes of filler for MODE=huge
//   FAKE_CU_SLEEP_MS how long MODE=slow waits
//   FAKE_CU_EXIT   exit code override
//   FAKE_CU_STDERR extra stderr text
//   FAKE_CU_READONLY_MODE  ok (default) | unsupported | garbage | slow | exit-nonzero
//   FAKE_CU_STATUS  JSON string replacing the default `status --json` document
//   FAKE_CU_GRANT_SHOW / _REQUESTS / _APPS  JSON string per resource
//   FAKE_CU_DETAIL  JSON string merged into the ok receipt's `detail` (drives
//                   the two app_scope carriers without inventing a new mode)

import fs from "node:fs";

const MODE = process.env.FAKE_CU_MODE || "ok";
const ECHO = process.env.FAKE_CU_ECHO || "";
const ENV_DUMP = process.env.FAKE_CU_ENV_DUMP || "";
const STDERR_NOTE = process.env.FAKE_CU_STDERR || "";
const READONLY_MODE = process.env.FAKE_CU_READONLY_MODE || "ok";

// finish writes, waits for the pipe to flush, then sets the exit code and lets
// the process end naturally. Calling process.exit() right after a write can
// truncate a piped stdout, which would make the tests lie.
async function finish(text, code = 0) {
  if (text) await new Promise((resolve) => process.stdout.write(text, resolve));
  process.exitCode = code;
}

function readStdin() {
  return new Promise((resolve) => {
    const chunks = [];
    process.stdin.on("data", (chunk) => chunks.push(chunk));
    process.stdin.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")));
  });
}

/* ------------------------------------------------------------------------- */
/* Read-only face                                                             */
/* ------------------------------------------------------------------------- */

/** Default `status --json` document — the shape `safety/status.py::full_status` emits. */
function defaultStatus() {
  return {
    binding: { bound: true, status: "bound", profile_id: "prof-fake", endpoint: "wss://cu.example/executor", bound_at: "2026-12-01T00:00:00+00:00" },
    tcc: {
      platform: "darwin",
      items: [
        { id: "accessibility", state: "ok" },
        { id: "screen_recording", state: "ok" },
        { id: "input_monitoring", state: "ok" },
      ],
      blocking_missing: [],
      unproven: false,
    },
    stopped: { stopped: false, epoch: 3, residuals: 0, active_intents: [] },
    version: { package: "0.1.0", protocol: "computer-adapter/0.1" },
    ts: 1764800000.0,
  };
}

function defaultGrantShow() {
  return {
    bindings: [
      {
        profile_id: "prof-fake",
        profile_name: "Fake CUA",
        base_url: "https://cu.example",
        app_scope: null,
        list_view: { granted: false, entries: null, updated_at: "", cause: "" },
        pending_requests: 1,
      },
    ],
  };
}

function defaultGrantRequests() {
  return {
    requests: [
      {
        id: "req-fake-1",
        profile_id: "prof-fake",
        category: "app-list-view",
        reason: "需要看到装了哪些应用才能选",
        target: null,
        requested_at: "2026-12-01T08:00:00+00:00",
        status: "pending",
        decided_at: null,
        decided_by: null,
        applied: false,
      },
    ],
  };
}

function defaultGrantApps() {
  return {
    platform: "mac",
    apps: [
      { source: "installed", kind: "bundle", locator: "bundle:com.apple.Safari", display: "Safari" },
      { source: "installed", kind: "bundle", locator: "bundle:com.tencent.xinWeChat", display: "WeChat" },
    ],
    windows: [
      { source: "window", kind: "window", window_id: 17, display: "fa…(8字)", owner: "Fake CUA", pid: 42, locator: "bundle:dev.fde2e.cu" },
    ],
  };
}

/** One read-only invocation: argv after KEEL_CU_ARGS decides which document. */
async function runReadonly(argv) {
  // argv = ["status","--json"] or ["grant","<resource>","--json"]
  const head = argv[0] || "";
  const isStatus = head === "status";
  const isGrant = head === "grant" && ["show", "requests", "apps"].includes(argv[1] || "");
  if (!isStatus && !isGrant) {
    // Exactly what the real typer CLI does for an unknown command: a structured
    // INVALID_ARGS receipt and exit code 2.
    await finish(
      JSON.stringify({
        id: "cli-fake01",
        protocol: "computer-adapter/0.1",
        ok: false,
        action: "",
        message: "No such command 'nonexistent'.",
        code: "INVALID_ARGS",
        retryable: false,
        disposition: { delivery: "not_delivered", retry: "safe" },
      }) + "\n",
      2,
    );
    return;
  }
  if (READONLY_MODE === "slow") {
    await new Promise((resolve) => setTimeout(resolve, Number(process.env.FAKE_CU_SLEEP_MS || 5_000)));
  }
  if (READONLY_MODE === "garbage") {
    await finish("Traceback (most recent call last):\n  File \"x\", line 1\nValueError: boom\n", 0);
    return;
  }
  if (READONLY_MODE === "exit-nonzero") {
    await finish("{}\n", Number(process.env.FAKE_CU_EXIT || 1));
    return;
  }
  if (READONLY_MODE === "unsupported") {
    // A CLI that knows `status` in its help text but refuses the JSON face.
    await finish(
      JSON.stringify({
        id: "cli-fake02",
        protocol: "computer-adapter/0.1",
        ok: false,
        action: "",
        message: "No such command 'status'.",
        code: "INVALID_ARGS",
        retryable: false,
        disposition: { delivery: "not_delivered", retry: "safe" },
      }) + "\n",
      2,
    );
    return;
  }
  const envPick = isStatus
    ? process.env.FAKE_CU_STATUS || ""
    : { show: process.env.FAKE_CU_GRANT_SHOW || "", requests: process.env.FAKE_CU_GRANT_REQUESTS || "", apps: process.env.FAKE_CU_GRANT_APPS || "" }[argv[1]] || "";
  const body = envPick !== ""
    ? envPick
    : JSON.stringify(isStatus ? defaultStatus() : (argv[1] === "show" ? defaultGrantShow() : argv[1] === "requests" ? defaultGrantRequests() : defaultGrantApps()));
  await finish(body + "\n", Number(process.env.FAKE_CU_EXIT || 0));
}

/* ------------------------------------------------------------------------- */
/* exec face                                                                  */
/* ------------------------------------------------------------------------- */

function receipt(command, extra = {}) {
  return {
    id: "exec-fake01",
    protocol: "computer-adapter/0.1",
    ok: true,
    action: command?.name || "",
    message: "done",
    verified: false,
    effect: "unverifiable",
    escalation: null,
    path: "ax",
    retryable: false,
    disposition: { delivery: "delivered_unverified", retry: "unsafe" },
    ...extra,
  };
}

// Read-only probes carry no stdin payload: argv decides the document. Detect
// them before touching stdin so the fixture mirrors the real CLI (which never
// reads stdin for `status` / `grant`).
const readOnlyArgv = process.argv.slice(2);
if (readOnlyArgv[0] === "status" || readOnlyArgv[0] === "grant") {
  if (ENV_DUMP) fs.writeFileSync(ENV_DUMP, JSON.stringify(process.env, null, 2));
  if (STDERR_NOTE) process.stderr.write(`${STDERR_NOTE}\n`);
  await runReadonly(readOnlyArgv);
} else {
  const raw = await readStdin();
  if (ECHO) fs.writeFileSync(ECHO, raw);
  if (ENV_DUMP) fs.writeFileSync(ENV_DUMP, JSON.stringify(process.env, null, 2));
  if (STDERR_NOTE) process.stderr.write(`${STDERR_NOTE}\n`);

  let command = null;
  try {
    command = JSON.parse(raw);
  } catch {
    /* the fake still answers; the sidecar's stdin contract is asserted via ECHO */
  }
  await runExec(command);
}

/* ------------------------------------------------------------------------- */
/* exec branches                                                              */
/* ------------------------------------------------------------------------- */

async function runExec(command) {
if (MODE === "ok") {
  const detailRaw = process.env.FAKE_CU_DETAIL || "";
  let detail;
  try {
    detail = detailRaw === "" ? undefined : JSON.parse(detailRaw);
  } catch {
    detail = { unparsable: detailRaw };
  }
  await finish(
    `${JSON.stringify(
      receipt(command, {
        ...(detail === undefined ? {} : { detail }),
        capture: {
          snapshot_id: "snap-fake",
          mode: "vision",
          window_id: 42,
          n_elements: 0,
          image: { path: "/tmp/fake-runs/exec-fake01/shot.png", width_px: 1280, height_px: 832 },
          complete: true,
          truncated: false,
          subtree_truncated: false,
          nodes_observed: null,
        },
      }),
    )}\n`,
    Number(process.env.FAKE_CU_EXIT || 0),
  );
} else if (MODE === "fail") {
  // Exactly what `fde2e-cu exec` does for a structured ok:false receipt:
  // the full envelope on stdout, exit code 1.
  await finish(
    `${JSON.stringify(
      {
        id: "exec-fake02",
        protocol: "computer-adapter/0.1",
        ok: false,
        action: "act.vision.click",
        code: "E_STOPPED",
        message: "STOPPED：全局闸门已置位，零注入",
        retryable: false,
        disposition: { delivery: "not_delivered", retry: "safe" },
        detail: { intent: "intent-fake" },
      },
      null,
      2,
    )}\n`,
    1,
  );
} else if (MODE === "denied") {
  // A permission/ownership refusal is the execution core's own verdict, not a
  // bridge failure: the full envelope on stdout with exit code 1.
  await finish(
    `${JSON.stringify({
      id: "exec-fake04",
      protocol: "computer-adapter/0.1",
      ok: false,
      action: "observe.capture",
      code: "E_PERMISSION_MISSING",
      message: "TCC 屏幕录制未授权：请到 系统设置 > 隐私与安全性 > 屏幕录制",
      retryable: false,
      disposition: { delivery: "not_delivered", retry: "safe" },
      detail: { permission: "screen-recording" },
    })}\n`,
    1,
  );
} else if (MODE === "multiline-fail") {
  // Pretty-printed receipt whose message carries spaces, a colon and CJK text:
  // proves the bridge parses multi-line stdout rather than one-line JSON only.
  await finish(
    `{\n  "id": "exec-fake03",\n  "protocol": "computer-adapter/0.1",\n  "ok": false,\n  "action": "observe.capture",\n  "code": "E_PERMISSION_MISSING",\n  "message": "TCC 屏幕录制未授权：请到 系统设置 > 隐私与安全性 > 屏幕录制",\n  "retryable": false,\n  "disposition": { "delivery": "not_delivered", "retry": "safe" },\n  "detail": { "permission": "screen-recording" }\n}\n`,
    1,
  );
} else if (MODE === "garbage") {
  await finish("Traceback (most recent call last):\n  File \"x\", line 1\nValueError: boom\n", 0);
} else if (MODE === "huge") {
  const blob = "x".repeat(Number(process.env.FAKE_CU_SIZE || 64 * 1024));
  await finish(
    `{"id":"exec-huge","protocol":"computer-adapter/0.1","ok":true,"action":"observe.capture","blob":"${blob}"}\n`,
    0,
  );
} else if (MODE === "slow") {
  await new Promise((resolve) => setTimeout(resolve, Number(process.env.FAKE_CU_SLEEP_MS || 5_000)));
  await finish(`${JSON.stringify(receipt(command))}\n`, 0);
} else if (MODE === "exit-nonzero") {
  process.stderr.write("fde2e-cu: engine import failed\n");
  await finish("", Number(process.env.FAKE_CU_EXIT || 3));
} else if (MODE === "empty") {
  await finish("", Number(process.env.FAKE_CU_EXIT || 0));
} else {
  process.stderr.write(`fake-cu: unknown FAKE_CU_MODE ${MODE}\n`);
  process.exitCode = 64;
}
}
