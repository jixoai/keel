// TUI harness · settings「设备与 Sandbox」(issues #252, keel-work-ia C.4). The
// section alone, with its device and device-bound sandbox requests answered in
// memory. The real `KeelHttp` parsing and the section's rendering run; only
// `fetch` is stubbed.
//
// Scenarios (host.params.scenario):
//   blocking (default)  two devices; local has a child sandbox and a session
//   nonblocking         local has only its root
//   empty               no devices and no sandboxes
//   error               the device list answers 500
//   permission          the account lacks device.read (and sandbox.read)
//   readonly            device.read + sandbox.read only (writes disabled)
//   sandbox-error       the sandbox list answers 500
//   sandbox-empty       devices exist, no sandboxes
//   detail              the sandbox tree with the detail panel opened
//   detail-notfound     the detail read answers 404 (missing or invisible)
//   detail-error        the detail read answers 500
//   detail-unreadable   the detail read answers 200 with a non-document body
//   probe-failure       the probe answers 422 with device_probe_failed
//   add                 the add dialog, and an admitted device after submit
//   dialog-error        the dependency read answers 500
//   refused             the forced delete answers 409
//   slow                the device list resolves after a short delay
import { host, mount, View } from "nsh";
import { setLocale } from "nsh/i18n";
import type { FetchLike } from "../data/http";
import { setEffectivePermissions } from "../data/permissions";
import { DevicesSection, resetDevicesSectionForTest, setDevicesFetch } from "./settings-devices";
import { setSandboxFetch } from "../data/sandboxes";
import { closeSandboxDetail, openSandboxDetail } from "./sandbox-tree";

const scenario = (): string => String(host.params.scenario ?? "blocking");

setLocale("en");

resetDevicesSectionForTest();

const readOnly = scenario() === "permission" || scenario() === "readonly";
const sandboxReadOnly = scenario() === "readonly";
setEffectivePermissions(
  readOnly
    ? { "device.read": "all" }
    : sandboxReadOnly
      ? { "device.read": "all", "device.manage": "all", "sandbox.read": "all" }
      : { "device.read": "all", "device.manage": "all", "sandbox.read": "all", "sandbox.manage": "all" },
  false,
);

const respond = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const localDevice = {
  deviceId: "local",
  name: "Local",
  sshAddress: "ssh://deploy@10.0.4.21:22",
  rootAddress: "device://local",
  probed: true,
  status: "online",
  source: "local",
  createdAt: "2026-12-15T00:00:00Z",
};

const prodDevice = {
  deviceId: "prod",
  name: "Prod",
  sshAddress: "ssh://deploy@10.0.4.31:22",
  rootAddress: "device://prod",
  probed: false,
  status: "unverified",
  createdAt: "2026-12-15T00:00:00Z",
};

let devices = scenario() === "empty" ? [] : [localDevice, prodDevice];

const sandboxRows = [
  {
    sandboxId: "device://local",
    deviceId: "local",
    parentAddress: "",
    ownerBotId: "owner",
    access: "read,write,delete",
    allowPaths: [],
    denyPaths: [],
    allowCommands: [],
    denyCommands: [],
    createdAt: "2026-12-15T00:00:00Z",
    updatedAt: "2026-12-15T00:00:00Z",
  },
  {
    sandboxId: "sandbox://local/support",
    deviceId: "local",
    parentAddress: "device://local",
    ownerBotId: "owner",
    access: "read,write",
    allowPaths: ["/srv/keel/support"],
    denyPaths: [],
    allowCommands: ["git"],
    denyCommands: [],
    createdAt: "2026-12-15T00:00:00Z",
    updatedAt: "2026-12-15T00:00:00Z",
  },
  {
    sandboxId: "device://prod",
    deviceId: "prod",
    parentAddress: "",
    ownerBotId: "owner",
    access: "read,write,delete",
    allowPaths: [],
    denyPaths: [],
    allowCommands: [],
    denyCommands: [],
    createdAt: "2026-12-15T00:00:00Z",
    updatedAt: "2026-12-15T00:00:00Z",
  },
];

let sandboxes = scenario() === "empty" || scenario() === "sandbox-empty" ? [] : sandboxRows;

const detail = {
  sandboxId: "sandbox://local/support",
  deviceId: "local",
  parentAddress: "device://local",
  ownerBotId: "owner",
  access: "read,write",
  profile: null,
  grants: {
    projects: [{ projectId: "project-2222", access: "read" }],
    bots: [{ botId: "bot-3333", access: "read,write" }],
    sessions: [{ sessionId: "sess-1111" }],
  },
  effectiveAccess: "",
  createdAt: "2026-12-15T00:00:00Z",
  updatedAt: "2026-12-15T00:00:00Z",
};

const blockingPlan = {
  deviceId: "local",
  blocking: true,
  planHash: "hash-with-session",
  sandboxes: [
    { sandboxId: "device://local", parentAddress: "", ownerBotId: "owner", access: "read,write", role: "root", reason: "device_root" },
    {
      sandboxId: "sandbox://local/support",
      parentAddress: "device://local",
      ownerBotId: "owner",
      access: "read,write",
      role: "child",
      reason: "child_sandbox",
    },
  ],
  sessions: [
    { sessionId: "sess-1111", sandboxId: "sandbox://local/support", reason: "session_uses_sandbox" },
  ],
  projectGrants: [
    { projectId: "project-2222", sandboxId: "device://local", access: "read", reason: "project_grant" },
  ],
  botGrants: [
    { botId: "bot-3333", sandboxId: "sandbox://local/support", access: "read,write", reason: "bot_grant" },
  ],
};

const nonBlockingPlan = {
  deviceId: "local",
  blocking: false,
  planHash: "hash-root",
  sandboxes: [{ sandboxId: "device://local", parentAddress: "", ownerBotId: "owner", access: "read,write", role: "root", reason: "device_root" }],
  sessions: [],
  projectGrants: [],
  botGrants: [],
};

/** The list after a dependency appeared while the dialog was open. */
const changedPlan = {
  ...blockingPlan,
  planHash: "hash-with-second-session",
  sessions: [
    ...blockingPlan.sessions,
    { sessionId: "sess-9999", sandboxId: "device://local", reason: "session_uses_sandbox" },
  ],
};

let currentPlan = scenario() === "nonblocking" ? nonBlockingPlan : blockingPlan;
let refusedOnce = false;

const stub: FetchLike = async (input, init) => {
  const path = String(input);
  const method = (init?.method ?? "GET").toUpperCase();
  if (scenario() === "slow" && method === "GET" && path === "/v1/devices") {
    await new Promise((resolve) => setTimeout(resolve, 400));
  }
  if (method === "GET" && path === "/v1/devices") {
    if (scenario() === "permission") return respond(403, { error: "forbidden", code: "forbidden", requiredKey: "device.read" });
    if (scenario() === "error") return respond(500, { error: "store unavailable" });
    return respond(200, { devices });
  }
  if (method === "POST" && path === "/v1/devices") {
    const body = JSON.parse(String(init?.body ?? "{}")) as { name?: string; sshAddress?: string; skipProbe?: boolean };
    if (!body.name || !body.sshAddress) return respond(400, { error: "name is required", code: "invalid_request" });
    const added = {
      deviceId: String(body.name).toLowerCase().replace(/[^a-z0-9]+/g, "-"),
      name: body.name,
      sshAddress: body.sshAddress,
      rootAddress: `device://${String(body.name).toLowerCase().replace(/[^a-z0-9]+/g, "-")}`,
      probed: body.skipProbe !== true,
      status: body.skipProbe === true ? "unverified" : "online",
      createdAt: "2026-12-15T00:00:00Z",
    };
    devices = [...devices, added];
    sandboxes = [
      ...sandboxes,
      {
        sandboxId: added.rootAddress,
        deviceId: added.deviceId,
        parentAddress: "",
        ownerBotId: "owner",
        access: "read,write,delete",
        allowPaths: [],
        denyPaths: [],
        allowCommands: [],
        denyCommands: [],
        createdAt: "2026-12-15T00:00:00Z",
        updatedAt: "2026-12-15T00:00:00Z",
      },
    ];
    return respond(201, { device: added });
  }
  if (method === "POST" && path === "/v1/devices/local/probe") {
    if (scenario() === "probe-failure") {
      return respond(422, { error: "device_probe_failed: the host did not answer", code: "device_probe_failed" });
    }
    return respond(200, { device: { ...localDevice, status: "online", probed: true } });
  }
  if (method === "GET" && path === "/v1/devices/local/dependencies") {
    if (scenario() === "dialog-error") return respond(500, { error: "store unavailable" });
    return respond(200, { dependencies: currentPlan });
  }
  if (method === "DELETE" && path.startsWith("/v1/devices/local")) {
    const provided = new URL(path, "http://keel.test").searchParams.get("planHash") ?? "";
    if (scenario() === "refused" && !refusedOnce) {
      // The dependency list moved after the dialog read it: the server refuses
      // the stale hash with the fresh plan.
      refusedOnce = true;
      currentPlan = changedPlan;
      return respond(409, {
        error: "device dependencies changed since they were read",
        code: "device_dependencies_changed",
        dependencies: currentPlan,
      });
    }
    if (provided !== currentPlan.planHash) {
      return respond(409, {
        error: "device dependencies changed since they were read",
        code: "device_dependencies_changed",
        dependencies: currentPlan,
      });
    }
    devices = devices.filter((device) => device.deviceId !== "local");
    return respond(200, { deviceId: "local", removed: true, dependencies: currentPlan });
  }
  if (method === "GET" && path === "/v1/device-sandboxes") {
    if (scenario() === "permission") return respond(403, { error: "forbidden", code: "forbidden", requiredKey: "sandbox.read" });
    if (scenario() === "sandbox-error") return respond(500, { error: "sandbox store unavailable" });
    return respond(200, { sandboxes });
  }
  if (method === "GET" && path.startsWith("/v1/device-sandboxes/")) {
    const address = decodeURIComponent(path.slice("/v1/device-sandboxes/".length));
    if (scenario() === "detail-notfound" || address !== "sandbox://local/support") {
      return respond(404, { error: "sandbox not found", code: "sandbox_not_found" });
    }
    if (scenario() === "detail-error") return respond(500, { error: "sandbox store unavailable" });
    // A 200 whose body is not a sandbox document: the shared not-found face,
    // not the retryable error face (the one-face rule in `sandboxes.ts`).
    if (scenario() === "detail-unreadable") return respond(200, { sandbox: { deviceId: "local" } });
    return respond(200, { sandbox: detail });
  }
  return respond(404, { error: `unexpected ${method} ${path}` });
};

setDevicesFetch(stub);
setSandboxFetch(stub);

function Harness() {
  // The detail scenarios open the panel after the tree lands; the panel reads
  // the same stub, so this is the real open path.
  if (
    scenario() === "detail" ||
    scenario() === "detail-notfound" ||
    scenario() === "detail-error" ||
    scenario() === "detail-unreadable"
  ) {
    setTimeout(() => void openSandboxDetail("sandbox://local/support"), 0);
  } else {
    closeSandboxDetail();
  }
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8 }}>
      <DevicesSection />
    </View>
  );
}

mount(Harness);
