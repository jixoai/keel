// Device management wire (change keel-work-ia C.3b; issue #252).
//
// Two reads and one write:
//   GET    /v1/devices                          the device list
//   GET    /v1/devices/{id}/dependencies        the removal plan (pure read)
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
 * conservative default refuses. */
export interface DeviceDependencies {
  deviceId: string;
  blocking: boolean;
  sandboxes: DeviceSandboxDependency[];
  sessions: DeviceSessionDependency[];
  projectGrants: DeviceProjectGrantDependency[];
  botGrants: DeviceBotGrantDependency[];
}

const asRecord = (value: unknown): Record<string, unknown> =>
  value !== null && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};

const asText = (value: unknown): string => (typeof value === "string" ? value : "");
const asBool = (value: unknown): boolean => value === true;
const listOf = (value: unknown): unknown[] => (Array.isArray(value) ? value : []);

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
  };
}

/** GET /v1/devices → the list, in the server's order. */
export function parseDeviceList(value: unknown): DeviceView[] {
  return listOf(asRecord(value).devices).map(parseDevice).filter((device) => device.deviceId !== "");
}

function parseSandboxDependency(value: unknown): DeviceSandboxDependency {
  const row = asRecord(value);
  return {
    sandboxId: asText(row.sandboxId),
    parentAddress: asText(row.parentAddress),
    ownerBotId: asText(row.ownerBotId),
    access: asText(row.access),
    role: asText(row.role) === "root" ? "root" : "child",
    reason: asText(row.reason),
  };
}

function parseSessionDependency(value: unknown): DeviceSessionDependency {
  const row = asRecord(value);
  return {
    sessionId: asText(row.sessionId),
    sandboxId: asText(row.sandboxId),
    reason: asText(row.reason),
  };
}

function parseProjectGrantDependency(value: unknown): DeviceProjectGrantDependency {
  const row = asRecord(value);
  return {
    projectId: asText(row.projectId),
    sandboxId: asText(row.sandboxId),
    access: asText(row.access),
    reason: asText(row.reason),
  };
}

function parseBotGrantDependency(value: unknown): DeviceBotGrantDependency {
  const row = asRecord(value);
  return {
    botId: asText(row.botId),
    sandboxId: asText(row.sandboxId),
    access: asText(row.access),
    reason: asText(row.reason),
  };
}

/** GET /v1/devices/{id}/dependencies → the plan. */
export function parseDeviceDependencies(value: unknown): DeviceDependencies {
  // Both endpoints wrap the plan: the read as {dependencies}, the refusal as
  // {code, dependencies}. Accept either wrapper so one parser serves both.
  const wrapper = asRecord(value);
  const row = asRecord(wrapper.dependencies !== undefined ? wrapper.dependencies : value);
  return {
    deviceId: asText(row.deviceId),
    blocking: asBool(row.blocking),
    sandboxes: listOf(row.sandboxes).map(parseSandboxDependency).filter((sandbox) => sandbox.sandboxId !== ""),
    sessions: listOf(row.sessions).map(parseSessionDependency).filter((session) => session.sessionId !== ""),
    projectGrants: listOf(row.projectGrants)
      .map(parseProjectGrantDependency)
      .filter((grant) => grant.projectId !== ""),
    botGrants: listOf(row.botGrants).map(parseBotGrantDependency).filter((grant) => grant.botId !== ""),
  };
}

export async function loadDevices(http: KeelHttp): Promise<DeviceView[]> {
  const response = await http.request("/v1/devices");
  return parseDeviceList(await response.json());
}

export async function loadDeviceDependencies(http: KeelHttp, deviceID: string): Promise<DeviceDependencies> {
  const response = await http.request(`/v1/devices/${encodeURIComponent(deviceID)}/dependencies`);
  return parseDeviceDependencies(await response.json());
}

/** Delete one device. force=true is the confirmation the AlertDialog owns; the
 * server removes the listed dependencies in the same transaction. */
export async function removeDevice(http: KeelHttp, deviceID: string, force: boolean): Promise<void> {
  const path = `/v1/devices/${encodeURIComponent(deviceID)}${force ? "?force=true" : ""}`;
  await http.request(path, { method: "DELETE" });
}
