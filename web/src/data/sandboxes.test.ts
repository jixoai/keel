// Device-bound Sandbox wire parsing (change keel-work-ia C.4).
//
// The parsers are the read surfaces' only source of truth: a show document that
// cannot be proven is null (the panel draws the same face as an invisible
// address), the redacted profile keeps mount points / rule counts / command
// names / ENV KEYS and drops every other field (no value can travel through
// this client), and access canonicalization is pinned because a write sends it
// to the server. The tree builder is pinned too: depth follows the parent chain
// and a truncated page (a parent outside it) never loops.
import { expect, test } from "nsh/test";
import {
  loadSandboxDetail,
  normalizeSandboxAccess,
  parseBotSandboxList,
  parseProjectSandboxList,
  parseSandboxDetail,
  parseSandboxList,
  parseSessionSandboxList,
  sandboxAccessHas,
  sandboxAccessTokens,
  sandboxTransport,
  sandboxTree,
  setSandboxFetch,
  UnreadableSandboxDocument,
} from "./sandboxes";

const sandbox = (overrides: Record<string, unknown> = {}) => ({
  sandboxId: "sandbox://local/support",
  deviceId: "local",
  parentAddress: "device://local",
  ownerBotId: "bot-support",
  access: "read,write",
  allowPaths: ["/srv/keel"],
  denyPaths: [],
  allowCommands: ["git"],
  denyCommands: [],
  createdAt: "2026-12-15T00:00:00Z",
  updatedAt: "2026-12-15T00:00:00Z",
  ...overrides,
});

const detailBody = (overrides: Record<string, unknown> = {}) => ({
  sandbox: {
    sandboxId: "sandbox://local/support",
    deviceId: "local",
    parentAddress: "device://local",
    ownerBotId: "bot-support",
    access: "read,write",
    profile: null,
    grants: {
      projects: [{ projectId: "prj-release", access: "read,write" }],
      bots: [{ botId: "bot-release", access: "read" }],
      sessions: [{ sessionId: "demo-chat" }],
    },
    effectiveAccess: "read,write",
    createdAt: "2026-12-15T00:00:00Z",
    updatedAt: "2026-12-15T00:00:00Z",
    ...overrides,
  },
});

test("parseSandboxList keeps address rows and drops an address-less row", () => {
  const rows = parseSandboxList({
    sandboxes: [
      sandbox(),
      sandbox({ sandboxId: "device://local", parentAddress: "", access: "read,write,delete" }),
      sandbox({ sandboxId: "" }),
    ],
  });
  expect(rows).toHaveLength(2);
  expect(rows[0].sandboxId).toBe("sandbox://local/support");
  expect(rows[1].parentAddress).toBe("");
  expect(rows[0].allowCommands).toEqual(["git"]);
  expect(parseSandboxList(null)).toEqual([]);
});

test("parseSandboxDetail reads identity, grants and effective access", () => {
  const detail = parseSandboxDetail(detailBody());
  expect(detail).not.toBeNull();
  expect(detail?.sandboxId).toBe("sandbox://local/support");
  expect(detail?.parentAddress).toBe("device://local");
  expect(detail?.grants.projects).toEqual([{ projectId: "prj-release", access: "read,write" }]);
  expect(detail?.grants.bots).toEqual([{ botId: "bot-release", access: "read" }]);
  expect(detail?.grants.sessions).toEqual([{ sessionId: "demo-chat" }]);
  expect(detail?.effectiveAccess).toBe("read,write");
  expect(detail?.profile).toBeNull();
});

test("parseSandboxDetail fails closed on a malformed or address-less document", () => {
  expect(parseSandboxDetail(null)).toBeNull();
  expect(parseSandboxDetail({})).toBeNull();
  expect(parseSandboxDetail({ sandbox: null })).toBeNull();
  expect(parseSandboxDetail({ sandbox: { deviceId: "local" } })).toBeNull();
  // An unreadable grants section is an empty grants section, not a crash; the
  // identity is what makes the document usable.
  expect(parseSandboxDetail(detailBody({ grants: "nope" }))?.grants.projects).toEqual([]);
});

test("loadSandboxDetail reports a 200 with an unreadable body as UnreadableSandboxDocument", async () => {
  // The tree's one-face rule: a malformed show answer must draw the same
  // "not found" face a 404 draws, so it cannot be a generic Error (that face is
  // the retryable read failure, which would invite a retry that never helps).
  setSandboxFetch(async () =>
    new Response(JSON.stringify({ sandbox: { deviceId: "local" } }), {
      status: 200,
      headers: { "content-type": "application/json" },
    }),
  );
  let caught: unknown = null;
  try {
    await loadSandboxDetail(sandboxTransport(), "sandbox://local/support");
  } catch (error) {
    caught = error;
  } finally {
    setSandboxFetch(null);
  }
  expect(caught instanceof UnreadableSandboxDocument).toBe(true);
});

test("the redacted profile keeps keys and counts, never a value", () => {
  const detail = parseSandboxDetail(
    detailBody({
      profile: {
        kind: "bash",
        mountPoints: ["support"],
        fileDefault: "deny",
        fileRules: 3,
        commandDefault: "allow",
        commands: ["git", "ls"],
        envKeys: ["API_TOKEN"],
        quota: { cpuMs: 1000 },
        guardianTimeoutMs: 30000,
        revision: 7,
        // A hostile extra field must not survive the parser: there is no field
        // a value could travel in.
        env: { API_TOKEN: "sk-live-should-never-render" },
        hostPath: "/Users/operator/private",
      },
    }),
  );
  expect(detail?.profile?.envKeys).toEqual(["API_TOKEN"]);
  expect(detail?.profile?.fileRules).toBe(3);
  expect(detail?.profile?.commands).toEqual(["git", "ls"]);
  expect(Object.keys(detail?.profile ?? {})).not.toContain("env");
  expect(Object.keys(detail?.profile ?? {})).not.toContain("hostPath");
  expect(JSON.stringify(detail)).not.toContain("sk-live-should-never-render");
  expect(JSON.stringify(detail)).not.toContain("/Users/operator/private");
});

test("parseProjectSandboxList / parseBotSandboxList / parseSessionSandboxList read their wrappers", () => {
  expect(
    parseProjectSandboxList({
      sandboxes: [{ sandboxId: "device://local", access: "read", deviceId: "local", parentAddress: "", ownerBotId: "b" }],
    }),
  ).toEqual([
    {
      sandboxId: "device://local",
      access: "read",
      deviceId: "local",
      parentAddress: "",
      ownerBotId: "b",
      createdAt: "",
    },
  ]);
  expect(
    parseBotSandboxList({ sandboxes: [{ sandboxId: "device://local", access: "read,write", sources: ["project", "bot"] }] }),
  ).toEqual([
    { sandboxId: "device://local", access: "read,write", deviceId: "", parentAddress: "", ownerBotId: "", sources: ["project", "bot"] },
  ]);
  expect(
    parseSessionSandboxList({ sandboxes: [{ sandboxId: "device://local", sources: ["owner_bot"], access: "read,write,delete" }] }),
  ).toEqual([
    {
      sandboxId: "device://local",
      deviceId: "",
      parentAddress: "",
      ownerBotId: "",
      access: "read,write,delete",
      sources: ["owner_bot"],
      createdAt: "",
    },
  ]);
  expect(parseProjectSandboxList({})).toEqual([]);
  expect(parseBotSandboxList(null)).toEqual([]);
  expect(parseSessionSandboxList({ sandboxes: [{}] })).toEqual([]);
});

test("access canonicalization is the default read,write and drops unknown tokens", () => {
  expect(normalizeSandboxAccess("")).toBe("read,write");
  expect(normalizeSandboxAccess("write")).toBe("write");
  expect(normalizeSandboxAccess("delete,read")).toBe("read,delete");
  expect(normalizeSandboxAccess("read,execute")).toBe("read");
  expect(sandboxAccessTokens("read,write,delete")).toEqual(["read", "write", "delete"]);
  expect(sandboxAccessTokens("write,read,execute")).toEqual(["read", "write", "execute"]);
  expect(sandboxAccessHas("read,write", "delete")).toBe(false);
  expect(sandboxAccessHas("read,write,delete", "delete")).toBe(true);
});

test("sandboxTree groups by device and nests children under their parent", () => {
  const rows = parseSandboxList({
    sandboxes: [
      sandbox({ sandboxId: "device://local", parentAddress: "" }),
      sandbox({ sandboxId: "sandbox://local/support", parentAddress: "device://local" }),
      sandbox({ sandboxId: "sandbox://local/support/deep", parentAddress: "sandbox://local/support" }),
      sandbox({ sandboxId: "device://prod", deviceId: "prod", parentAddress: "" }),
    ],
  });
  const groups = sandboxTree(rows);
  expect(groups.map((group) => group.deviceId)).toEqual(["local", "prod"]);
  expect(groups[0].nodes.map((node) => [node.sandbox.sandboxId, node.depth])).toEqual([
    ["device://local", 0],
    ["sandbox://local/support", 1],
    ["sandbox://local/support/deep", 2],
  ]);
  expect(groups[1].nodes.map((node) => node.depth)).toEqual([0]);
});

test("sandboxTree survives a cycle and a parent that is not on the page", () => {
  const rows = parseSandboxList({
    sandboxes: [
      sandbox({ sandboxId: "sandbox://local/a", parentAddress: "sandbox://local/b" }),
      sandbox({ sandboxId: "sandbox://local/b", parentAddress: "sandbox://local/a" }),
      sandbox({ sandboxId: "sandbox://local/c", parentAddress: "sandbox://local/missing" }),
    ],
  });
  const groups = sandboxTree(rows);
  expect(groups).toHaveLength(1);
  // The cycle stops at the repeated address (each row is 1 deep, not an
  // infinite walk); the row whose parent is off the page is a root here.
  expect(groups[0].nodes.map((node) => [node.sandbox.sandboxId, node.depth])).toEqual([
    ["sandbox://local/c", 0],
    ["sandbox://local/a", 1],
    ["sandbox://local/b", 1],
  ]);
});
