// Device-bound Sandbox read/management wire (change keel-work-ia C.4).
//
// The routes this module speaks (all under /v1; the device-bound model is
// /v1/device-sandboxes because /v1/sandboxes is the older keel-sandbox
// definition surface):
//
//   GET    /v1/device-sandboxes[?device=&parent=]   the tree rows
//   GET    /v1/device-sandboxes/{address}           identity + profile + grants
//   POST   /v1/device-sandboxes                     create (sandbox.manage)
//   DELETE /v1/device-sandboxes/{address}           delete (sandbox.manage)
//   GET/POST/DELETE /v1/projects/{id}/sandboxes      project authorization group
//   GET/POST/DELETE /v1/bots/{id}/sandboxes          Bot extra grants (effective list)
//   GET/POST/DELETE /v1/sessions/{id}/sandboxes      Session Bash set
//
// Two rules the parsers keep:
//
//   1. A show answer is either the server's document or nothing. A malformed
//      body is not degraded to a half-filled row: the caller shows the same
//      "not found" face a 404 draws, because a sandbox detail that cannot be
//      proven must not be rendered as if it were.
//   2. The show document carries a REDACTED profile (mount points, rule counts,
//      command names, ENV *keys*, quota) and never an absolute host path or an
//      ENV value. The parser keeps exactly those fields and drops anything else,
//      so a future server field cannot leak a value through this client.
//
// Access is canonical read/write/delete. `normalizeSandboxAccess` is the UI's
// own canonicalizer for a draft (the server normalizes again); an unknown
// server token is kept verbatim on the read side so a newer vocabulary is
// visible instead of silently dropped.
import type { FetchLike } from "./http";
import { KeelHttp } from "./http";
import { apiBase } from "./native-origin";

export const SANDBOX_ACCESS_TOKENS = ["read", "write", "delete"] as const;
export type SandboxAccessToken = (typeof SANDBOX_ACCESS_TOKENS)[number];

/** One row of `GET /v1/device-sandboxes`: the address row's identity and policy
 * inputs. `sandboxId` is the product address (`device://<id>` for a root,
 * `sandbox://<id>/<name>` otherwise). */
export interface SandboxView {
  sandboxId: string;
  deviceId: string;
  /** Empty on a device root; the address of another sandbox on the same device
   * otherwise. */
  parentAddress: string;
  ownerBotId: string;
  access: string;
  allowPaths: string[];
  denyPaths: string[];
  allowCommands: string[];
  denyCommands: string[];
  createdAt: string;
  updatedAt: string;
}

/** The redacted profile summary. `envKeys` are key NAMES; the wire carries no
 * value, and this type has no field a value could travel in. */
export interface SandboxProfileView {
  kind: string;
  mountPoints: string[];
  fileDefault: string;
  fileRules: number;
  commandDefault: string;
  commands: string[];
  envKeys: string[];
  quota: Record<string, unknown>;
  guardianTimeoutMs: number;
  revision: number;
}

export interface SandboxProjectGrant {
  projectId: string;
  access: string;
}

export interface SandboxBotGrant {
  botId: string;
  access: string;
}

export interface SandboxSessionGrant {
  sessionId: string;
}

/** The three independent authorization groups on one address. A Session
 * selection carries no access of its own: it is a selection, not a grant. */
export interface SandboxGrants {
  projects: SandboxProjectGrant[];
  bots: SandboxBotGrant[];
  sessions: SandboxSessionGrant[];
}

/** `GET /v1/device-sandboxes/{address}`: the identity fields, the redacted
 * profile (null while no address→profile binding exists), every grant and the
 * caller's effective access. `effectiveAccess` is empty for an account with no
 * Bot principal — an administrator administers a row but has no Bot access to
 * union, so the field states that instead of inventing owner access. */
export interface SandboxDetail {
  sandboxId: string;
  deviceId: string;
  parentAddress: string;
  ownerBotId: string;
  access: string;
  profile: SandboxProfileView | null;
  grants: SandboxGrants;
  effectiveAccess: string;
  createdAt: string;
  updatedAt: string;
}

/** `GET /v1/projects/{id}/sandboxes` row: the grant's access plus the sandbox
 * row it authorizes, so a panel renders one row without a second query. */
export interface ProjectSandboxGrantView {
  sandboxId: string;
  access: string;
  deviceId: string;
  parentAddress: string;
  ownerBotId: string;
  createdAt: string;
}

/** `GET /v1/bots/{id}/sandboxes` row: one Sandbox in the Bot's EFFECTIVE set.
 * `sources` names why it is there (`project` / `bot` / `owner_bot`). Only a
 * `bot` row is editable from the Bot panel; project and owner rows are read. */
export interface BotSandboxView {
  sandboxId: string;
  access: string;
  deviceId: string;
  parentAddress: string;
  ownerBotId: string;
  sources: string[];
}

/** `GET /v1/sessions/{id}/sandboxes` row: one explicit selection, with the
 * effective access that made it selectable. */
export interface SessionSandboxView {
  sandboxId: string;
  deviceId: string;
  parentAddress: string;
  ownerBotId: string;
  access: string;
  sources: string[];
  createdAt: string;
}

/** Effective-access source labels, as the store reports them. */
export const SANDBOX_SOURCE_PROJECT = "project";
export const SANDBOX_SOURCE_BOT = "bot";
export const SANDBOX_SOURCE_OWNER_BOT = "owner_bot";

// ---- parse helpers ---------------------------------------------------------

const asRecord = (value: unknown): Record<string, unknown> =>
  value !== null && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};
const asText = (value: unknown): string => (typeof value === "string" ? value : "");
const asNumber = (value: unknown): number => (typeof value === "number" && Number.isFinite(value) ? value : 0);
const listOf = (value: unknown): unknown[] => (Array.isArray(value) ? value : []);
const stringsOf = (value: unknown): string[] => listOf(value).filter((item): item is string => typeof item === "string");

/** A malformed document is an error, never an empty success: an "empty" grants
 * list and an unreadable one must not look the same to the reader. */
class MalformedSandboxDocument extends Error {}

const requiredText = (row: Record<string, unknown>, key: string): string => {
  const value = row[key];
  if (typeof value !== "string" || value.trim() === "") throw new MalformedSandboxDocument(key);
  return value;
};

function parseSandbox(value: unknown): SandboxView {
  const row = asRecord(value);
  return {
    sandboxId: asText(row.sandboxId),
    deviceId: asText(row.deviceId),
    parentAddress: asText(row.parentAddress),
    ownerBotId: asText(row.ownerBotId),
    access: asText(row.access),
    allowPaths: stringsOf(row.allowPaths),
    denyPaths: stringsOf(row.denyPaths),
    allowCommands: stringsOf(row.allowCommands),
    denyCommands: stringsOf(row.denyCommands),
    createdAt: asText(row.createdAt),
    updatedAt: asText(row.updatedAt),
  };
}

/** `GET /v1/device-sandboxes` → the rows, in the server's tree order. A row
 * without an address is dropped: it cannot be addressed, so it cannot be a
 * tree node. */
export function parseSandboxList(value: unknown): SandboxView[] {
  return listOf(asRecord(value).sandboxes)
    .map(parseSandbox)
    .filter((sandbox) => sandbox.sandboxId !== "");
}

function parseProfile(value: unknown): SandboxProfileView | null {
  if (value === null || value === undefined) return null;
  const row = asRecord(value);
  if (Object.keys(row).length === 0) return null;
  return {
    kind: asText(row.kind),
    mountPoints: stringsOf(row.mountPoints),
    fileDefault: asText(row.fileDefault),
    fileRules: asNumber(row.fileRules),
    commandDefault: asText(row.commandDefault),
    commands: stringsOf(row.commands),
    envKeys: stringsOf(row.envKeys),
    // The quota block is a summary (counts/limits), not a value: it is copied
    // as-is and only rendered as numbers.
    quota: asRecord(row.quota),
    guardianTimeoutMs: asNumber(row.guardianTimeoutMs),
    revision: asNumber(row.revision),
  };
}

function parseGrants(value: unknown): SandboxGrants {
  const row = asRecord(value);
  return {
    projects: listOf(row.projects)
      .map((item) => {
        const grant = asRecord(item);
        return { projectId: asText(grant.projectId), access: asText(grant.access) };
      })
      .filter((grant) => grant.projectId !== ""),
    bots: listOf(row.bots)
      .map((item) => {
        const grant = asRecord(item);
        return { botId: asText(grant.botId), access: asText(grant.access) };
      })
      .filter((grant) => grant.botId !== ""),
    sessions: listOf(row.sessions)
      .map((item) => ({ sessionId: asText(asRecord(item).sessionId) }))
      .filter((grant) => grant.sessionId !== ""),
  };
}

/** `GET /v1/device-sandboxes/{address}` → the show document, or null when the
 * body is not one. The caller draws the share "not found" face for null,
 * because an unprovable detail and an invisible address must read the same:
 * neither confirms the address exists. */
export function parseSandboxDetail(value: unknown): SandboxDetail | null {
  try {
    if (value === null || typeof value !== "object" || Array.isArray(value)) return null;
    const wrapper = value as Record<string, unknown>;
    const row = asRecord(wrapper.sandbox);
    if (Object.keys(row).length === 0) return null;
    return {
      sandboxId: requiredText(row, "sandboxId"),
      deviceId: asText(row.deviceId),
      parentAddress: asText(row.parentAddress),
      ownerBotId: asText(row.ownerBotId),
      access: asText(row.access),
      profile: parseProfile(row.profile),
      grants: parseGrants(row.grants),
      effectiveAccess: asText(row.effectiveAccess),
      createdAt: asText(row.createdAt),
      updatedAt: asText(row.updatedAt),
    };
  } catch {
    return null;
  }
}

function parseProjectSandbox(value: unknown): ProjectSandboxGrantView {
  const row = asRecord(value);
  return {
    sandboxId: asText(row.sandboxId),
    access: asText(row.access),
    deviceId: asText(row.deviceId),
    parentAddress: asText(row.parentAddress),
    ownerBotId: asText(row.ownerBotId),
    createdAt: asText(row.createdAt),
  };
}

export function parseProjectSandboxList(value: unknown): ProjectSandboxGrantView[] {
  return listOf(asRecord(value).sandboxes)
    .map(parseProjectSandbox)
    .filter((grant) => grant.sandboxId !== "");
}

function parseBotSandbox(value: unknown): BotSandboxView {
  const row = asRecord(value);
  return {
    sandboxId: asText(row.sandboxId),
    access: asText(row.access),
    deviceId: asText(row.deviceId),
    parentAddress: asText(row.parentAddress),
    ownerBotId: asText(row.ownerBotId),
    sources: stringsOf(row.sources),
  };
}

export function parseBotSandboxList(value: unknown): BotSandboxView[] {
  return listOf(asRecord(value).sandboxes)
    .map(parseBotSandbox)
    .filter((grant) => grant.sandboxId !== "");
}

function parseSessionSandbox(value: unknown): SessionSandboxView {
  const row = asRecord(value);
  return {
    sandboxId: asText(row.sandboxId),
    deviceId: asText(row.deviceId),
    parentAddress: asText(row.parentAddress),
    ownerBotId: asText(row.ownerBotId),
    access: asText(row.access),
    sources: stringsOf(row.sources),
    createdAt: asText(row.createdAt),
  };
}

export function parseSessionSandboxList(value: unknown): SessionSandboxView[] {
  return listOf(asRecord(value).sandboxes)
    .map(parseSessionSandbox)
    .filter((grant) => grant.sandboxId !== "");
}

// ---- access ----------------------------------------------------------------

/** The canonical form of an access string: known tokens only, in
 * read/write/delete order. An empty draft is the server's default
 * (read,write). Unknown tokens are dropped here (a write draft is the app's
 * own, not the server's answer). */
export function normalizeSandboxAccess(access: string): string {
  const seen = new Set<string>();
  for (const raw of access.split(",")) {
    const token = raw.trim().toLowerCase();
    if ((SANDBOX_ACCESS_TOKENS as readonly string[]).includes(token)) seen.add(token);
  }
  if (seen.size === 0) return `${SANDBOX_ACCESS_TOKENS[0]},${SANDBOX_ACCESS_TOKENS[1]}`;
  return SANDBOX_ACCESS_TOKENS.filter((token) => seen.has(token)).join(",");
}

/** The tokens an access string carries, in ladder order. Unknown server tokens
 * are appended verbatim so a newer vocabulary stays visible. */
export function sandboxAccessTokens(access: string): string[] {
  const known: string[] = [];
  const unknown: string[] = [];
  for (const raw of access.split(",")) {
    const token = raw.trim().toLowerCase();
    if (!token) continue;
    if ((SANDBOX_ACCESS_TOKENS as readonly string[]).includes(token)) {
      if (!known.includes(token)) known.push(token);
    } else if (!unknown.includes(token)) {
      unknown.push(token);
    }
  }
  return [
    ...SANDBOX_ACCESS_TOKENS.filter((token) => known.includes(token)),
    ...unknown,
  ];
}

/** Does the access string include one token? */
export function sandboxAccessHas(access: string, token: SandboxAccessToken): boolean {
  return sandboxAccessTokens(access).includes(token);
}

/** The three ordered access choices a picker offers. */
export const SANDBOX_ACCESS_OPTIONS: readonly { value: string; labelKey: string }[] = [
  { value: "read", labelKey: "sandbox.access.read" },
  { value: "read,write", labelKey: "sandbox.access.write" },
  { value: "read,write,delete", labelKey: "sandbox.access.delete" },
];

/** One row of a device group: the sandbox and its depth under the device root. */
export interface TreeNode {
  sandbox: SandboxView;
  depth: number;
}

/** Depth of one row inside its device's tree. A root is depth 0; a child is
 * one past its parent. A cycle or a parent outside the page is depth 0 with a
 * marked parent, never an infinite walk: the page is the server's answer, and
 * a truncated page may legitimately miss an ancestor. */
const depthOf = (sandbox: SandboxView, byAddress: Map<string, SandboxView>): number => {
  let depth = 0;
  let cursor = sandbox.parentAddress;
  const seen = new Set<string>([sandbox.sandboxId]);
  while (cursor !== "" && depth < 16) {
    if (seen.has(cursor)) break;
    seen.add(cursor);
    const parent = byAddress.get(cursor);
    if (!parent) break;
    depth += 1;
    cursor = parent.parentAddress;
  }
  return depth;
};

/** Group the flat list into per-device trees, in the server's order. */
export function sandboxTree(rows: SandboxView[]): { deviceId: string; nodes: TreeNode[] }[] {
  const byAddress = new Map(rows.map((row) => [row.sandboxId, row]));
  const groups: { deviceId: string; nodes: TreeNode[] }[] = [];
  for (const row of rows) {
    let group = groups.find((candidate) => candidate.deviceId === row.deviceId);
    if (!group) {
      group = { deviceId: row.deviceId, nodes: [] };
      groups.push(group);
    }
    group.nodes.push({ sandbox: row, depth: depthOf(row, byAddress) });
  }
  for (const group of groups) {
    group.nodes.sort((a, b) => a.depth - b.depth || a.sandbox.sandboxId.localeCompare(b.sandbox.sandboxId));
  }
  return groups;
}

// ---- reads -----------------------------------------------------------------

/** `GET /v1/device-sandboxes` (optionally one device / one parent). The filters
 * are server-side: a truncated page must not hide a matching row. */
export async function loadDeviceSandboxes(
  http: KeelHttp,
  filter: { deviceId?: string; parentAddress?: string } = {},
): Promise<SandboxView[]> {
  const query = new URLSearchParams();
  if (filter.deviceId) query.set("device", filter.deviceId);
  if (filter.parentAddress) query.set("parent", filter.parentAddress);
  const search = query.toString();
  const response = await http.request(`/v1/device-sandboxes${search ? `?${search}` : ""}`);
  return parseSandboxList(await response.json());
}

/** A 200 whose body is not a sandbox document. The caller draws the same
 * "not found" face a 404 draws (rule 1 above): a detail that cannot be proven
 * must not be reported as a transient read failure either, or a reader would
 * retry an answer that will never arrive. */
export class UnreadableSandboxDocument extends Error {
  constructor(address: string) {
    super(`the server returned an unreadable sandbox document for ${address}`);
    this.name = "UnreadableSandboxDocument";
  }
}

/** `GET /v1/device-sandboxes/{address}`. The address contains `://` and `/`,
 * so it is one escaped path segment. A 404 and an address the caller cannot
 * see are the same answer. */
export async function loadSandboxDetail(http: KeelHttp, address: string): Promise<SandboxDetail> {
  const response = await http.request(`/v1/device-sandboxes/${encodeURIComponent(address)}`);
  const detail = parseSandboxDetail(await response.json());
  if (!detail) throw new UnreadableSandboxDocument(address);
  return detail;
}

export async function loadProjectSandboxes(http: KeelHttp, projectId: string): Promise<ProjectSandboxGrantView[]> {
  const response = await http.request(`/v1/projects/${encodeURIComponent(projectId)}/sandboxes`);
  return parseProjectSandboxList(await response.json());
}

export async function loadBotSandboxes(http: KeelHttp, botId: string): Promise<BotSandboxView[]> {
  const response = await http.request(`/v1/bots/${encodeURIComponent(botId)}/sandboxes`);
  return parseBotSandboxList(await response.json());
}

export async function loadSessionSandboxes(http: KeelHttp, sessionId: string): Promise<SessionSandboxView[]> {
  const response = await http.request(`/v1/sessions/${encodeURIComponent(sessionId)}/sandboxes`);
  return parseSessionSandboxList(await response.json());
}

// ---- writes ----------------------------------------------------------------

export async function addProjectSandbox(http: KeelHttp, projectId: string, sandboxId: string, access: string): Promise<void> {
  await http.request(`/v1/projects/${encodeURIComponent(projectId)}/sandboxes`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ sandboxId, access: normalizeSandboxAccess(access) }),
  });
}

export async function removeProjectSandbox(http: KeelHttp, projectId: string, sandboxId: string): Promise<void> {
  await http.request(
    `/v1/projects/${encodeURIComponent(projectId)}/sandboxes/${encodeURIComponent(sandboxId)}`,
    { method: "DELETE" },
  );
}

export async function addBotSandbox(http: KeelHttp, botId: string, sandboxId: string, access: string): Promise<void> {
  await http.request(`/v1/bots/${encodeURIComponent(botId)}/sandboxes`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ sandboxId, access: normalizeSandboxAccess(access) }),
  });
}

export async function removeBotSandbox(http: KeelHttp, botId: string, sandboxId: string): Promise<void> {
  await http.request(`/v1/bots/${encodeURIComponent(botId)}/sandboxes/${encodeURIComponent(sandboxId)}`, {
    method: "DELETE",
  });
}

/** A Session selection carries no access: the server derives it from the Bot's
 * effective authorization and refuses a selection outside it. */
export async function addSessionSandbox(http: KeelHttp, sessionId: string, sandboxId: string): Promise<void> {
  await http.request(`/v1/sessions/${encodeURIComponent(sessionId)}/sandboxes`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ sandboxId }),
  });
}

export async function removeSessionSandbox(http: KeelHttp, sessionId: string, sandboxId: string): Promise<void> {
  await http.request(
    `/v1/sessions/${encodeURIComponent(sessionId)}/sandboxes/${encodeURIComponent(sandboxId)}`,
    { method: "DELETE" },
  );
}

/** A test/host seam type, re-exported so a screen can build a transport without
 * importing `http` twice. */
export type { FetchLike };

// ---- transport seam --------------------------------------------------------

let sandboxClient: KeelHttp | null = null;
let sandboxFetch: FetchLike | null = null;

/** Test/host seam. The product never calls it: a real run uses the platform's
 * same-origin fetch (absolute on the native shell). A TUI harness has no origin
 * for a relative URL, so it installs a stub here. */
export const setSandboxFetch = (fetchImpl: FetchLike | null): void => {
  sandboxFetch = fetchImpl;
  sandboxClient = null;
};

/** The transport every sandbox surface shares. */
export const sandboxTransport = (): KeelHttp =>
  (sandboxClient ??= new KeelHttp(apiBase(), sandboxFetch ?? undefined));
