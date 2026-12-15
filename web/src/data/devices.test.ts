// Device wire parsing (issue #252).
//
// The parsers are the GUI's side of the one-list contract: the dialog must
// render exactly what the server sent, keep an unknown reason token verbatim,
// and fail closed on a malformed plan. The delete helper's force query is pinned
// because the confirm button is the only caller: it must carry the plan hash,
// never a frontend-assembled list.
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

const plan = {
  deviceId: "local",
  blocking: true,
  planHash: "hash-1",
  sandboxes: [
    { sandboxId: "device://local", role: "root", reason: "device_root", parentAddress: "" },
    { sandboxId: "sandbox://local/support", role: "child", reason: "child_sandbox", parentAddress: "device://local" },
  ],
  sessions: [{ sessionId: "s-1", sandboxId: "device://local", reason: "session_uses_sandbox" }],
  projectGrants: [{ projectId: "p-1", sandboxId: "device://local", access: "read", reason: "project_grant" }],
  botGrants: [{ botId: "b-1", sandboxId: "sandbox://local/support", access: "read,write", reason: "bot_grant" }],
};

test("parseDeviceDependencies reads the read and the refusal wrappers", () => {
  for (const body of [{ dependencies: plan }, { code: "device_dependencies_changed", dependencies: plan }]) {
    const parsed = parseDeviceDependencies(body);
    expect(parsed).not.toBeNull();
    expect(parsed?.blocking).toBe(true);
    expect(parsed?.planHash).toBe("hash-1");
    expect(parsed?.sandboxes.map((sandbox) => sandbox.sandboxId)).toEqual([
      "device://local",
      "sandbox://local/support",
    ]);
    expect(parsed?.sessions[0].sessionId).toBe("s-1");
    expect(parsed?.projectGrants[0].projectId).toBe("p-1");
    expect(parsed?.botGrants[0].botId).toBe("b-1");
  }
});

test("parseDeviceDependencies keeps an unknown reason token verbatim", () => {
  const parsed = parseDeviceDependencies({
    dependencies: {
      ...plan,
      sandboxes: [{ sandboxId: "device://local", role: "root", reason: "future_reason" }],
      sessions: [],
      projectGrants: [],
      botGrants: [],
    },
  });
  expect(parsed?.sandboxes[0].reason).toBe("future_reason");
  expect(parsed?.sessions).toEqual([]);
  expect(parsed?.projectGrants).toEqual([]);
  expect(parsed?.botGrants).toEqual([]);
});

test("parseDeviceDependencies fails closed instead of inventing an empty plan", () => {
  // The dialog only confirms with a non-null plan; every one of these used to
  // become an empty non-blocking plan, which would have let confirm erase the
  // device without showing a dependency.
  const malformed = [
    {},
    null,
    "nope",
    { dependencies: null },
    { dependencies: {} },
    { dependencies: { ...plan, planHash: "" } },
    { dependencies: { ...plan, deviceId: "" } },
    { dependencies: { ...plan, blocking: "false" } },
    { dependencies: { ...plan, sandboxes: [{ role: "root", reason: "device_root" }] } },
    { dependencies: { ...plan, sessions: [{ sandboxId: "device://local", reason: "session_uses_sandbox" }] } },
    { dependencies: { ...plan, projectGrants: [{ sandboxId: "device://local", reason: "project_grant" }] } },
    { dependencies: { ...plan, botGrants: [{ sandboxId: "device://local", reason: "bot_grant" }] } },
    { dependencies: { ...plan, sandboxes: [{ sandboxId: "device://local", role: "future", reason: "device_root" }] } },
  ];
  for (const body of malformed) {
    expect(parseDeviceDependencies(body)).toBeNull();
  }
});

test("removeDevice sends force only with the rendered plan hash", async () => {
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
  await removeDevice(http, "local", true, "hash-1");
  expect(calls.map((call) => call.url)).toEqual([
    "http://keel.test/v1/devices/local",
    "http://keel.test/v1/devices/local?force=true&planHash=hash-1",
  ]);
  expect(calls.every((call) => call.method === "DELETE")).toBe(true);

  // A force without a hash is refused before it reaches the wire: it cannot
  // prove the list it would delete.
  let threw = false;
  try {
    await removeDevice(http, "local", true, "");
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
  expect(calls).toHaveLength(2);
});

test("loadDeviceDependencies reads the endpoint and rejects a malformed plan", async () => {
  let body: unknown = { dependencies: plan };
  const stub: FetchLike = async (input) => {
    expect(String(input)).toBe("http://keel.test/v1/devices/local/dependencies");
    return new Response(JSON.stringify(body), { status: 200, headers: { "content-type": "application/json" } });
  };
  const http = new KeelHttp("http://keel.test", stub);
  const loaded = await loadDeviceDependencies(http, "local");
  expect(loaded.blocking).toBe(true);
  expect(loaded.planHash).toBe("hash-1");

  body = { dependencies: { ...plan, sandboxes: [] } };
  let threw = false;
  try {
    await loadDeviceDependencies(http, "local");
  } catch {
    threw = true;
  }
  expect(threw).toBe(false); // an empty sandbox list is valid only if the server says so
  body = {};
  try {
    await loadDeviceDependencies(http, "local");
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
});
