// Device wire parsing (issue #252).
//
// The parsers are the GUI's side of the one-list contract: the dialog must
// render exactly what the server sent, keep an unknown reason token verbatim,
// and never invent a dependency row. The delete helper's force query is pinned
// because the confirm button is the only caller and a silent `false` would turn
// "confirm = force" into a refusal.
import { expect, test } from "nsh/test";
import { KeelHttp, type FetchLike } from "./http";
import {
  loadDeviceDependencies,
  parseDeviceDependencies,
  parseDeviceList,
  removeDevice,
} from "./devices";

test("parseDeviceList keeps the server rows and drops id-less junk", () => {
  const devices = parseDeviceList({
    devices: [
      {
        deviceId: "local",
        name: "Local",
        sshAddress: "ssh://deploy@10.0.4.21:22",
        rootAddress: "device://local",
        probed: true,
        status: "online",
        createdAt: "2026-12-15T00:00:00Z",
      },
      { name: "missing id" },
    ],
  });
  expect(devices).toHaveLength(1);
  expect(devices[0].deviceId).toBe("local");
  expect(devices[0].probed).toBe(true);
});

test("parseDeviceList defaults a missing device list to empty", () => {
  expect(parseDeviceList(null)).toEqual([]);
  expect(parseDeviceList({ devices: "nope" })).toEqual([]);
});

test("parseDeviceDependencies reads both the read and the refusal wrappers", () => {
  const plan = {
    deviceId: "local",
    blocking: true,
    sandboxes: [
      { sandboxId: "device://local", role: "root", reason: "device_root", parentAddress: "" },
      { sandboxId: "sandbox://local/support", role: "child", reason: "child_sandbox", parentAddress: "device://local" },
    ],
    sessions: [{ sessionId: "s-1", sandboxId: "device://local", reason: "session_uses_sandbox" }],
    projectGrants: [{ projectId: "p-1", sandboxId: "device://local", access: "read", reason: "project_grant" }],
    botGrants: [{ botId: "b-1", sandboxId: "sandbox://local/support", access: "read,write", reason: "bot_grant" }],
  };
  for (const body of [{ dependencies: plan }, { code: "device_has_dependencies", dependencies: plan }]) {
    const parsed = parseDeviceDependencies(body);
    expect(parsed.blocking).toBe(true);
    expect(parsed.sandboxes.map((sandbox) => sandbox.sandboxId)).toEqual([
      "device://local",
      "sandbox://local/support",
    ]);
    expect(parsed.sessions[0].sessionId).toBe("s-1");
    expect(parsed.projectGrants[0].projectId).toBe("p-1");
    expect(parsed.botGrants[0].botId).toBe("b-1");
  }
});

test("parseDeviceDependencies keeps an unknown reason token verbatim", () => {
  const parsed = parseDeviceDependencies({
    dependencies: {
      deviceId: "local",
      blocking: false,
      sandboxes: [{ sandboxId: "device://local", role: "root", reason: "future_reason" }],
    },
  });
  expect(parsed.sandboxes[0].reason).toBe("future_reason");
  expect(parsed.sessions).toEqual([]);
  expect(parsed.projectGrants).toEqual([]);
  expect(parsed.botGrants).toEqual([]);
});

test("removeDevice sends force only when confirmed", async () => {
  const calls: Array<{ url: string; method: string }> = [];
  const stub: FetchLike = async (input, init) => {
    calls.push({ url: String(input), method: (init?.method ?? "GET").toUpperCase() });
    return new Response(JSON.stringify({ deviceId: "local", removed: true }), {
      status: 200,
      headers: { "content-type": "application/json" },
    });
  };
  const http = new KeelHttp("http://keel.test", stub);
  await removeDevice(http, "local", false);
  await removeDevice(http, "local", true);
  expect(calls.map((call) => call.url)).toEqual([
    "http://keel.test/v1/devices/local",
    "http://keel.test/v1/devices/local?force=true",
  ]);
  expect(calls.every((call) => call.method === "DELETE")).toBe(true);
});

test("loadDeviceDependencies reads the endpoint and parses its wrapper", async () => {
  const stub: FetchLike = async (input) => {
    expect(String(input)).toBe("http://keel.test/v1/devices/local/dependencies");
    return new Response(
      JSON.stringify({
        dependencies: {
          deviceId: "local",
          blocking: false,
          sandboxes: [{ sandboxId: "device://local", role: "root", reason: "device_root" }],
        },
      }),
      { status: 200, headers: { "content-type": "application/json" } },
    );
  };
  const http = new KeelHttp("http://keel.test", stub);
  const plan = await loadDeviceDependencies(http, "local");
  expect(plan.blocking).toBe(false);
  expect(plan.sandboxes).toHaveLength(1);
});
