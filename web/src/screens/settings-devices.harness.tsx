// TUI harness · settings「设备」(issue #252). The section alone, with its three
// device requests answered in memory. The real `KeelHttp` parsing and the
// section's rendering run; only `fetch` is stubbed.
//
// Scenarios (host.params.scenario):
//   blocking (default)  two devices; local has a child sandbox and a session
//   nonblocking         local has only its root
//   empty               no devices
//   error               the list read answers 500
//   permission          the account lacks device.read
//   readonly            device.read only (remove disabled)
//   dialog-error        the dependency read answers 500
//   refused             the forced delete answers 409
//   slow                the list read resolves after a short delay
import { host, mount, View } from "nsh";
import { setLocale } from "nsh/i18n";
import type { FetchLike } from "../data/http";
import { setEffectivePermissions } from "../data/permissions";
import { DevicesSection, setDevicesFetch } from "./settings-devices";

const scenario = (): string => String(host.params.scenario ?? "blocking");

setLocale("en");

const readOnly = scenario() === "permission" || scenario() === "readonly";
setEffectivePermissions(readOnly ? { "device.read": "all" } : { "device.read": "all", "device.manage": "all" }, false);

const respond = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const localDevice = {
  deviceId: "local",
  name: "Local",
  sshAddress: "ssh://deploy@10.0.4.21:22",
  rootAddress: "device://local",
  probed: true,
  status: "online",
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

const blockingPlan = {
  deviceId: "local",
  blocking: true,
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
  sandboxes: [{ sandboxId: "device://local", parentAddress: "", ownerBotId: "owner", access: "read,write", role: "root", reason: "device_root" }],
  sessions: [],
  projectGrants: [],
  botGrants: [],
};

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
  if (method === "GET" && path === "/v1/devices/local/dependencies") {
    if (scenario() === "dialog-error") return respond(500, { error: "store unavailable" });
    return respond(200, { dependencies: scenario() === "nonblocking" ? nonBlockingPlan : blockingPlan });
  }
  if (method === "DELETE" && path.startsWith("/v1/devices/local")) {
    if (scenario() === "refused") {
      return respond(409, { error: "device has dependencies", code: "device_has_dependencies", dependencies: blockingPlan });
    }
    devices = devices.filter((device) => device.deviceId !== "local");
    return respond(200, { deviceId: "local", removed: true, dependencies: blockingPlan });  }
  return respond(404, { error: `unexpected ${method} ${path}` });
};

setDevicesFetch(stub);

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8 }}>
      <DevicesSection />
    </View>
  );
}

mount(Harness);
