// Device management wire (change keel-work-ia C.3b; issue #252).
//
// Three reads and two writes:
//   GET    /v1/devices                          the device list
//   GET    /v1/devices/{id}/dependencies        the removal plan (pure read)
//   POST   /v1/devices/{id}/probe               re-run the reachability check
//   DELETE /v1/devices/{id}[?force=true]        conservative or forced removal
//
// The dependency plan is the ONE list the GUI dialog and the force path use:
// the dialog renders exactly what this module parsed, and the confirm sends
// force against the same server-side plan. The browser never assembles its own
// list from the device list, because a second assembly is a second truth.
//
// The parsers are tolerant on optional fields but never invent a dependency:
// an unknown reason token is kept verbatim so the screen can show it as-is.
import type { KeelHttp } from "./http";

export interface DeviceView {
  deviceId: string;
  name: string;
  sshAddress: string;
  rootAddress: string;
  /** False means the reachability probe never ran (an explicit --no-probe). */
  probed: boolean;
  /** online | offline | unverified; kept as text so a newer server value is
   * visible rather than silently dropped. */
  status: string;
  createdAt: string;
  /** Where the row came from (本机 / SSH 配置 / 手动). The merged device
   * projection does not send it yet, so it stays optional and the screen says
   * 未记录 rather than inventing a source. */
  source?: string;
}

export type DeviceDependencyRole = "root" | "child";

export interface DeviceSandboxDependency {
  sandboxId: string;
  parentAddress: string;
  ownerBotId: string;
  access: string;
  role: DeviceDependencyRole;
  reason: string;
}

export interface DeviceSessionDependency {
  sessionId: string;
  sandboxId: string;
  reason: string;
}

export interface DeviceProjectGrantDependency {
  projectId: string;
  sandboxId: string;
  access: string;
  reason: string;
}

export interface DeviceBotGrantDependency {
  botId: string;
  sandboxId: string;
  access: string;
  reason: string;
}

/** The server's removal plan: everything force would change, plus whether the
 * conservative default refuses. `planHash` pins the exact list. */
export interface DeviceDependencies {
  deviceId: string;
  blocking: boolean;
  sandboxes: DeviceSandboxDependency[];
  sessions: DeviceSessionDependency[];
  projectGrants: DeviceProjectGrantDependency[];
  botGrants: DeviceBotGrantDependency[];
  planHash: string;
}

const asRecord = (value: unknown): Record<string, unknown> =>
  value !== null && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};

const asText = (value: unknown): string => (typeof value === "string" ? value : "");
const asBool = (value: unknown): boolean => value === true;
const listOf = (value: unknown): unknown[] => (Array.isArray(value) ? value : []);

/** A malformed plan is never downgraded to an empty one: an empty non-blocking
 * plan would let the dialog confirm a force delete with nothing shown. */
class MalformedPlan extends Error {}

const requiredText = (row: Record<string, unknown>, key: string): string => {
  const value = row[key];
  if (typeof value !== "string" || value.trim() === "") throw new MalformedPlan(key);
  return value;
};

const requiredList = (row: Record<string, unknown>, key: string): unknown[] => {
  const value = row[key];
  if (!Array.isArray(value)) throw new MalformedPlan(key);
  return value;
};

function parseDevice(value: unknown): DeviceView {
  const row = asRecord(value);
  return {
    deviceId: asText(row.deviceId),
    name: asText(row.name),
    sshAddress: asText(row.sshAddress),
    rootAddress: asText(row.rootAddress),
    probed: asBool(row.probed),
    status: asText(row.status) || "unverified",
    createdAt: asText(row.createdAt),
    ...(asText(row.source) !== "" ? { source: asText(row.source) } : {}),
  };
}

/** GET /v1/devices → the list, in the server's order. */
export function parseDeviceList(value: unknown): DeviceView[] {
  return listOf(asRecord(value).devices).map(parseDevice).filter((device) => device.deviceId !== "");
}

function parseSandboxDependency(value: unknown): DeviceSandboxDependency {
  const row = asRecord(value);
  const role = requiredText(row, "role");
  if (role !== "root" && role !== "child") throw new MalformedPlan("role");
  return {
    sandboxId: requiredText(row, "sandboxId"),
    parentAddress: asText(row.parentAddress),
    ownerBotId: asText(row.ownerBotId),
    access: asText(row.access),
    role,
    reason: requiredText(row, "reason"),
  };
}

function parseSessionDependency(value: unknown): DeviceSessionDependency {
  const row = asRecord(value);
  return {
    sessionId: requiredText(row, "sessionId"),
    sandboxId: requiredText(row, "sandboxId"),
    reason: requiredText(row, "reason"),
  };
}

function parseProjectGrantDependency(value: unknown): DeviceProjectGrantDependency {
  const row = asRecord(value);
  return {
    projectId: requiredText(row, "projectId"),
    sandboxId: requiredText(row, "sandboxId"),
    access: asText(row.access),
    reason: requiredText(row, "reason"),
  };
}

function parseBotGrantDependency(value: unknown): DeviceBotGrantDependency {
  const row = asRecord(value);
  return {
    botId: requiredText(row, "botId"),
    sandboxId: requiredText(row, "sandboxId"),
    access: asText(row.access),
    reason: requiredText(row, "reason"),
  };
}

/** GET /v1/devices/{id}/dependencies → the plan, or null when the document is
 * malformed. The caller must show the error face and keep confirm disabled;
 * `{}`, a missing wrapper, an id-less row and a missing plan hash all fail
 * closed rather than becoming an empty non-blocking plan. */
export function parseDeviceDependencies(value: unknown): DeviceDependencies | null {
  try {
    // Both endpoints wrap the plan: the read as {dependencies}, the refusal as
    // {code, dependencies}. The wrapper is required; a bare object is not a
    // plan this client can prove.
    if (value === null || typeof value !== "object" || Array.isArray(value)) return null;
    const wrapper = value as Record<string, unknown>;
    if (wrapper.dependencies === null || typeof wrapper.dependencies !== "object" || Array.isArray(wrapper.dependencies)) {
      return null;
    }
    const row = wrapper.dependencies as Record<string, unknown>;
    if (typeof row.blocking !== "boolean") return null;
    return {
      deviceId: requiredText(row, "deviceId"),
      blocking: row.blocking,
      sandboxes: requiredList(row, "sandboxes").map(parseSandboxDependency),
      sessions: requiredList(row, "sessions").map(parseSessionDependency),
      projectGrants: requiredList(row, "projectGrants").map(parseProjectGrantDependency),
      botGrants: requiredList(row, "botGrants").map(parseBotGrantDependency),
      planHash: requiredText(row, "planHash"),
    };
  } catch {
    // Any malformed row (missing id, unknown role, missing reason) is one
    // answer: this is not a plan. The dialog shows "could not read" and cannot
    // confirm, instead of silently deleting with an empty list.
    return null;
  }
}

export async function loadDevices(http: KeelHttp): Promise<DeviceView[]> {
  const response = await http.request("/v1/devices");
  return parseDeviceList(await response.json());
}

/** `POST /v1/devices/{id}/probe`: the server re-runs the reachability check and
 * records the fact. The answer is the updated row; a failed probe answers a
 * typed code (`device_probe_failed`) and the row keeps the status the server
 * recorded (offline), so the caller re-reads instead of guessing. */
export async function probeDevice(http: KeelHttp, deviceID: string): Promise<DeviceView> {
  const response = await http.request(`/v1/devices/${encodeURIComponent(deviceID)}/probe`, { method: "POST" });
  const body = asRecord(await response.json());
  const row = asRecord(body.device);
  if (asText(row.deviceId) === "") throw new Error("the server returned no probed device");
  return parseDevice(row);
}

/** `POST /v1/devices`: admission. The server probes by default and writes the
 * row (plus its `device://<id>` root sandbox) only when the probe passed; a
 * skipped probe stores `probed=false, status=unverified` and the answer says
 * so. The id is derived from the name, exactly as the CLI does. */
export async function addDevice(
  http: KeelHttp,
  input: { name: string; sshAddress: string; skipProbe: boolean },
): Promise<DeviceView> {
  const response = await http.request("/v1/devices", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      name: input.name,
      sshAddress: input.sshAddress,
      ...(input.skipProbe ? { skipProbe: true } : {}),
    }),
  });
  const body = asRecord(await response.json());
  const row = asRecord(body.device);
  if (asText(row.deviceId) === "") throw new Error("the server returned no admitted device");
  return parseDevice(row);
}

export async function loadDeviceDependencies(http: KeelHttp, deviceID: string): Promise<DeviceDependencies> {
  const response = await http.request(`/v1/devices/${encodeURIComponent(deviceID)}/dependencies`);
  const plan = parseDeviceDependencies(await response.json());
  if (!plan) throw new Error("the server returned a malformed dependency plan");
  return plan;
}

/** Delete one device. force=true is the confirmation the AlertDialog owns; it
 * MUST carry the plan hash the dialog rendered. The server recomputes the plan
 * and refuses a changed list, so the force path never acts on a different set. */
export async function removeDevice(
  http: KeelHttp,
  deviceID: string,
  force: boolean,
  planHash = "",
): Promise<void> {
  if (force && planHash.trim() === "") {
    throw new Error("force removal requires the plan hash the dialog rendered");
  }
  const path = `/v1/devices/${encodeURIComponent(deviceID)}${
    force ? `?force=true&planHash=${encodeURIComponent(planHash)}` : ""
  }`;
  await http.request(path, { method: "DELETE" });
}
