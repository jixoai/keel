// TUI harness · the three Sandbox grant panels (change keel-work-ia C.4): a
// project's authorization group, a Bot's effective set and a Session's Bash
// set. The real `KeelHttp` parsing and the panels' rendering run; only `fetch`
// is stubbed.
//
// Scenarios (host.params.scenario):
//   project              a project with one grant, a candidate list and writes
//   project-empty        no grants
//   project-error        the list answers 500
//   project-permission   the account lacks project.read
//   project-readonly     project.read only (add/remove disabled)
//   project-grant-only   project.read + project.manage, but no sandbox.read: the
//                        group lists, while Add states the missing key instead
//                        of offering an empty picker
//   bot                  the effective set: project + bot + owner rows
//   bot-empty            no grants
//   bot-error            500
//   bot-permission       lacks sandbox.read
//   bot-readonly         sandbox.read only (ows/owner rows read, no writes)
//   session              one selection; candidates are the Bot's effective set
//   session-empty        no selection
//   session-error        500
//   session-permission   lacks sandbox.read
//   session-readonly     sandbox.read only
//   session-unauthorized add refuses with sandbox_not_authorized
//   bot-sheet            the real Bot grant Sheet host (SandboxGrantSheets);
//                        the readout counts bot/device list reads so the sg
//                        overlay single-construction contract stays pinned
import { host, mount, signal, Text, View } from "nsh";
import { Button } from "../ui/kit";
import { setLocale } from "nsh/i18n";
import type { FetchLike } from "../data/http";
import { setEffectivePermissions } from "../data/permissions";
import { setSandboxFetch } from "../data/sandboxes";
import {
  BotSandboxesPanel,
  ProjectSandboxesSection,
  SandboxGrantSheets,
  SessionSandboxesPanel,
  openBotSandboxes,
  resetSandboxPanelsForTest,
} from "./sandbox-grants";

const scenario = (): string => String(host.params.scenario ?? "project");
const family = (): "project" | "bot" | "session" =>
  scenario().startsWith("bot") ? "bot" : scenario().startsWith("session") ? "session" : "project";
const sheetProbe = (): boolean => scenario() === "bot-sheet";
const botReads = signal(0);
const deviceReads = signal(0);

setLocale("en");
resetSandboxPanelsForTest();

const permissionSets: Record<string, Record<string, "all">> = {
  "project-permission": {},
  "project-readonly": { "project.read": "all" },
  "project-grant-only": { "project.read": "all", "project.manage": "all" },
  "bot-permission": {},
  "bot-readonly": { "sandbox.read": "all" },
  "session-permission": {},
  "session-readonly": { "sandbox.read": "all" },
};
setEffectivePermissions(
  permissionSets[scenario()] ?? {
    "project.read": "all",
    "project.manage": "all",
    "sandbox.read": "all",
    "sandbox.manage": "all",
  },
  false,
);

const respond = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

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
    createdAt: "",
    updatedAt: "",
  },
  {
    sandboxId: "sandbox://local/support",
    deviceId: "local",
    parentAddress: "device://local",
    ownerBotId: "owner",
    access: "read,write",
    allowPaths: [],
    denyPaths: [],
    allowCommands: [],
    denyCommands: [],
    createdAt: "",
    updatedAt: "",
  },
  {
    sandboxId: "sandbox://local/kb",
    deviceId: "local",
    parentAddress: "device://local",
    ownerBotId: "owner",
    access: "read",
    allowPaths: [],
    denyPaths: [],
    allowCommands: [],
    denyCommands: [],
    createdAt: "",
    updatedAt: "",
  },
];

let projectGrants = [
  { sandboxId: "sandbox://local/support", access: "read,write", deviceId: "local", parentAddress: "device://local", ownerBotId: "owner", createdAt: "" },
];
let botGrants = [
  { sandboxId: "device://local", access: "read,write,delete", deviceId: "local", parentAddress: "", ownerBotId: "owner", sources: ["owner_bot"] },
  { sandboxId: "sandbox://local/support", access: "read,write", deviceId: "local", parentAddress: "device://local", ownerBotId: "owner", sources: ["project"] },
  { sandboxId: "sandbox://local/kb", access: "read", deviceId: "local", parentAddress: "device://local", ownerBotId: "owner", sources: ["bot"] },
];
let sessionGrants = [
  { sandboxId: "sandbox://local/support", deviceId: "local", parentAddress: "device://local", ownerBotId: "owner", access: "read,write", sources: ["project"], createdAt: "" },
];

const stub: FetchLike = async (input, init) => {
  const path = String(input);
  const method = (init?.method ?? "GET").toUpperCase();
  if (method === "GET" && path === "/v1/device-sandboxes") {
    deviceReads.update((n) => n + 1);
    return respond(200, { sandboxes: sandboxRows });
  }
  if (method === "GET" && path === "/v1/projects/project-1/sandboxes") {
    if (scenario() === "project-permission") return respond(403, { error: "forbidden", code: "forbidden", requiredKey: "project.read" });
    if (scenario() === "project-error") return respond(500, { error: "store unavailable" });
    return respond(200, { sandboxes: scenario() === "project-empty" ? [] : projectGrants });
  }
  if (method === "POST" && path === "/v1/projects/project-1/sandboxes") {
    const body = JSON.parse(String(init?.body ?? "{}")) as { sandboxId?: string; access?: string };
    projectGrants = [
      ...projectGrants,
      { sandboxId: body.sandboxId ?? "", access: body.access ?? "read,write", deviceId: "local", parentAddress: "device://local", ownerBotId: "owner", createdAt: "" },
    ];
    return respond(201, { projectId: "project-1", sandboxId: body.sandboxId, access: body.access, created: true });
  }
  if (method === "DELETE" && path.startsWith("/v1/projects/project-1/sandboxes/")) {
    const sandboxId = decodeURIComponent(path.slice("/v1/projects/project-1/sandboxes/".length));
    projectGrants = projectGrants.filter((grant) => grant.sandboxId !== sandboxId);
    return respond(200, { projectId: "project-1", sandboxId, removed: true });
  }
  if (method === "GET" && path === "/v1/bots/bot-1/sandboxes") {
    botReads.update((n) => n + 1);
    if (scenario() === "bot-permission") return respond(403, { error: "forbidden", code: "forbidden", requiredKey: "sandbox.read" });
    if (scenario() === "bot-error") return respond(500, { error: "store unavailable" });
    return respond(200, { sandboxes: scenario() === "bot-empty" || sheetProbe() ? [] : botGrants });
  }
  if (method === "POST" && path === "/v1/bots/bot-1/sandboxes") {
    const body = JSON.parse(String(init?.body ?? "{}")) as { sandboxId?: string; access?: string };
    botGrants = [
      ...botGrants.filter((grant) => grant.sandboxId !== body.sandboxId),
      { sandboxId: body.sandboxId ?? "", access: body.access ?? "read", deviceId: "local", parentAddress: "", ownerBotId: "owner", sources: ["bot"] },
    ];
    return respond(201, { botId: "bot-1", sandboxId: body.sandboxId, access: body.access, created: true });
  }
  if (method === "DELETE" && path.startsWith("/v1/bots/bot-1/sandboxes/")) {
    const sandboxId = decodeURIComponent(path.slice("/v1/bots/bot-1/sandboxes/".length));
    botGrants = botGrants.filter((grant) => grant.sandboxId !== sandboxId || !grant.sources.includes("bot"))
      .map((grant) => (grant.sandboxId === sandboxId ? { ...grant, sources: grant.sources.filter((source) => source !== "bot") } : grant));
    return respond(200, { botId: "bot-1", sandboxId, removed: true });
  }
  if (method === "GET" && path === "/v1/sessions/session-1/sandboxes") {
    if (scenario() === "session-permission") return respond(403, { error: "forbidden", code: "forbidden", requiredKey: "sandbox.read" });
    if (scenario() === "session-error") return respond(500, { error: "store unavailable" });
    return respond(200, { sandboxes: scenario() === "session-empty" ? [] : sessionGrants });
  }
  if (method === "POST" && path === "/v1/sessions/session-1/sandboxes") {
    if (scenario() === "session-unauthorized") {
      return respond(403, {
        error: "sandbox is outside the bot's effective authorization",
        code: "sandbox_not_authorized",
      });
    }
    const body = JSON.parse(String(init?.body ?? "{}")) as { sandboxId?: string };
    sessionGrants = [
      ...sessionGrants,
      {
        sandboxId: body.sandboxId ?? "",
        deviceId: "local",
        parentAddress: "device://local",
        ownerBotId: "owner",
        access: "read",
        sources: ["bot"],
        createdAt: "",
      },
    ];
    return respond(201, { sessionId: "session-1", sandboxId: body.sandboxId, created: true });
  }
  if (method === "DELETE" && path.startsWith("/v1/sessions/session-1/sandboxes/")) {
    const sandboxId = decodeURIComponent(path.slice("/v1/sessions/session-1/sandboxes/".length));
    sessionGrants = sessionGrants.filter((grant) => grant.sandboxId !== sandboxId);
    return respond(200, { sessionId: "session-1", sandboxId, removed: true });
  }
  return respond(404, { error: `unexpected ${method} ${path}` });
};

setSandboxFetch(stub);

function Harness() {
  if (sheetProbe()) {
    return (
      <View style={{ flex: 1, flexDirection: "column", padding: 8, gap: 8 }}>
        <Button testID="open-bot-sheet" label="open bot sheet" onPress={() => openBotSandboxes("bot-1", "Support")} />
        <Text testID="sheet-probe-reads">{`bot=${botReads()} device=${deviceReads()}`}</Text>
        <SandboxGrantSheets />
      </View>
    );
  }
  const kind = family();
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8 }}>
      {kind === "project" ? <ProjectSandboxesSection projectId="project-1" /> : null}
      {kind === "bot" ? <BotSandboxesPanel botId="bot-1" botName="Support" /> : null}
      {kind === "session" ? (
        <SessionSandboxesPanel sessionId="session-1" botId="bot-1" sessionTitle="发布准备" />
      ) : null}
    </View>
  );
}

mount(Harness);
