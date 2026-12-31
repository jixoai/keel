// The app's one store: sessions, the active conversation, the connection state
// and every command the screens issue. Screens read signals; nothing outside
// the data layer talks to fetch. The fixture transport exists for development
// only (`?fixture=1` on the page, `host.params.fixture` elsewhere): a failed
// connection is an offline face with a retry, never a demo standing in for it.
import { t } from "nsh/i18n";
import { UrlScheme, host, platform, signal } from "nsh";
import { resetFileTickets } from "./attachments";
import { createCoreEngine, type CoreEngine, type TapOrigin } from "./core";
import type { LoadPageResult, WindowState } from "../../../packages/chat-surface/src/engine";
import { FixtureClient } from "./fixture";
import {
  KeelApiError,
  KeelHttp,
  errorMessageOf,
  hydrateLocalLogoutPending,
  hydrateSessionToken,
  rememberLocalLogoutPending,
  type FetchLike,
} from "./http";
import { apiBase, isNativeShell } from "./native-origin";
import {
  applyTargetAvailability,
  commandFieldErrors,
  commandStatusLabel,
  commandTargetFor,
} from "./commands";
import { setEffectivePermissions, resetPermissions } from "./permissions";
import { boardStore } from "./board";
import { playApprovalCue } from "./sound";
import type { AuthSessionView, WhoAmI } from "./identity";
import type { IdentityApi } from "./identity-api";
import { selectionForSend } from "./selection";
import type {
  AttachmentPart,
  AttachmentRef,
  CheckpointPolicyUpdate,
  CheckpointPolicyView,
  CommandApi,
  CommandCatalogView,
  CommandExecutionView,
  CommandLocalOutcome,
  CommandRunOutcome,
  CommandTarget,
  ConnectionState,
  ConversationView,
  DecisionDeadlineAdjustment,
  DecisionStreamFrame,
  DecisionStreamHandlers,
  DecisionStreamSnapshot,
  DecisionStreamState,
  DecisionView,
  Delivery,
  EventSource,
  FireResultView,
  McpAppAuditEntry,
  McpAppCallToolResult,
  McpAppCatalogueView,
  McpAppMessageOutcome,
  McpAppOpenLinkOutcome,
  McpAppResourceReadResult,
  McpAppToolResult,
  ModelCatalogLookupResult,
  ModelsSettingsView,
  ModelSelection,
  ModelView,
  PluginsView,
  PendingInputCard,
  PendingInputPatch,
  PendingInputsResponse,
  ProviderCredentialSaved,
  ProviderProbeView,
  ProviderView,
  QueueFacts,
  QueueItemView,
  SecretMeta,
  ScrollState,
  SendOptions,
  SessionSummary,
  SessionAccessMode,
  SessionAccessModeResult,
  SessionFreezeResult,
  SessionFreezeState,
  SessionFilesQuery,
  SessionFilesView,
  SessionTasksView,
  SessionFileView,
  SessionTaskView,
  FilePreviewView,
  TaskPanelView,
  SettingsApi,
  SettingsIssue,
  SkillDetailView,
  SkillRecordView,
  SkillsSettingsView,
  TriggerStatusView,
  TriggersView,
  TurnErrorState,
  UiCommands,
  WireEvent,
} from "./contract";
import type { ExternalProjectionView } from "./oar-projection";
import type { UpdateApi } from "./update";
import { asString, instantOf, payloadOf, textOf, contentOf } from "./wire";
import { providerCredentialSecretName } from "./model-catalog";
import { catalogLookupKey } from "./model-catalog-lookup";
import { capabilityIsKnown, deploymentCan, refreshDeploymentCapabilities, setDeploymentCapabilities } from "./capabilities";
import type {
  StorageApi,
  StorageBindingsView,
  StorageBindingsWriteRequest,
  StorageBindingsWriteView,
  StorageEnginesView,
  StorageEventSnapshotView,
  StorageEventsApi,
  StorageFailure,
  StorageMountsView,
  StorageMountView,
  StorageProbeView,
  StorageStreamOfflineReason,
  StorageStreamState,
} from "./storage-admin";
import { storageFailureOf } from "./storage-admin";
import {
  mcpAppContextBody,
  mcpAppMessageBody,
  mcpAppOpenLinkBody,
  mcpAppResourceReadBody,
  mcpAppToolCallBody,
  type McpAppContextBody,
  type McpAppMessageBody,
  type McpAppOpenLinkBody,
  type McpAppResourceReadBody,
  type McpAppToolCallBody,
} from "./mcp-apps";

/** The connection state: probing, a live service, or nothing to talk to. There
 * is no demo state — the fixture is a development transport, not a mode the
 * product can present. */
export type Mode = "checking" | "http" | "offline";

/** The embeddable BoardView's dedicated transport lifecycle (change
 * keel-embeddable-board-view): no transport installed, whoami in flight,
 * identity/permissions applied, or whoami failed (permissions fail closed). */
export type BoardTransportPhase = "idle" | "loading" | "ready" | "error";

// The route model lives in `route.ts` (pure, no transport); the store holds its
// signals and re-exports the words the shell compares.
export type { IdentitySection, Route, RouteState, BoardView } from "./route";
export { resolveRoute } from "./route";
import {
  resolveRoute,
  routeState,
  routePath,
  type BoardView,
  type IdentitySection,
  type Route,
  type RouteState,
} from "./route";
import type { BoardApi } from "./board-wire";

export interface Notice {
  tone: "info" | "warn" | "danger" | "success";
  text: string;
}

export interface PendingAttachment {
  name: string;
  mime: string;
  size: number;
  /** A blob: URL for the local preview. */
  preview?: string;
  file?: Blob;
}

/** One durable command waiting on its destructive decision. The server keeps
 * the invocation row but never the arguments (audit rule), so the client that
 * issued it is the only holder of the argument document: it persists that
 * document for the decision window, and replays the same requestId when the
 * decision is answered/times out (including after a reload or another
 * client's answer). */
interface PendingCommandRecord {
  sessionId: string;
  requestId: string;
  name: string;
  args: Record<string, unknown>;
  /** Empty while a lost 202 is being resent; the decision id arrives with it. */
  decisionId: string;
  /** The server's decision window in ms (0 until the 202 tells us). */
  timeoutMs: number;
  /** Epoch ms after which the decision is settled server-side. */
  deadline: number;
  createdAt: number;
}

interface PendingCommandTimers {
  poll?: number;
  deadline?: number;
  resend?: number;
}

/** The slice of Storage this store needs; nsh's TS lib has no DOM globals. */
interface PendingStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

/** sessionStorage is a per-tab store: closing the tab drops the arguments.
 * The server has no argument document to resume from by design, so a closed
 * initiating tab is the one case that cannot self-heal. */
const COMMAND_PENDING_STORAGE_KEY = "keel.commands.pending.v1";
const COMMAND_PENDING_TTL_MS = 30 * 60 * 1000;
/** The decision journal poll (another client may answer). */
const COMMAND_DECISION_POLL_MS = 1_000;
/** The parked turn's journal poll: the approval card must arrive while the run
 * waits on the human, not after a reload (issue #116). */
const DECISION_JOURNAL_POLL_MS = 1_000;
/** One bounded retry for a transient resume-write failure (issue #324): a
 * lost packet must not leave a typing-paused countdown frozen until the next
 * blur/unmount/background recovery. */
const DECISION_RESUME_RETRY_MS = 500;

/** A countdown write failure worth one retry: a dropped connection (no HTTP
 * status) or a 408/5xx. A 4xx refusal (403/404/409/...) is final. */
const transientAdjustError = (error: unknown): boolean => {
  if (!(error instanceof KeelApiError)) return true;
  return error.status === 408 || error.status >= 500;
};
/** A lost/5xx command answer is replayed with the same requestId. */
const COMMAND_RESEND_MS = 1_500;
const COMMAND_MAX_RESEND_ATTEMPTS = 3;
const COMMAND_MAX_BUSY_RETRIES = 3;

/** Everything the store's transport must answer. The identity/access surface
 * (A4.3/A4.4a) is optional: a transport that predates it answers nothing, and
 * the identity pages say so instead of inventing rows. */
type Client = SettingsApi &
  Partial<IdentityApi> &
  Partial<BoardApi> & {
  probe(): Promise<"ok" | "auth" | "down">;
  capabilities(): Promise<Record<string, unknown>>;
  /** `GET /v1/mcp/apps`: the app catalogue. Optional because a transport that
   * predates the surface (or a fixture with no app documents) answers nothing;
   * the app host then shows its readable fallback instead of rows it did not
   * read. */
  mcpApps?(): Promise<McpAppCatalogueView>;
  /** `POST /v1/auth/webticket`: a short-lived browser-subresource credential.
   * Optional: a local-only transport (or a fixture) does not need one. */
  webTicket?(audience: string): Promise<string>;
  /** Best-effort audit write for an app protocol violation (P3.7 wires the
   * durable store; a transport without it returns false). */
  auditMcpApp?(entry: McpAppAuditEntry): Promise<boolean>;
  /** The View's outbound proxies (P3/P5). Optional: a transport without the
   * surface answers a readable refusal instead of a fake result. */
  mcpAppToolCall?(appId: string, body: McpAppToolCallBody): Promise<McpAppCallToolResult>;
  mcpAppReadResource?(appId: string, body: McpAppResourceReadBody): Promise<McpAppResourceReadResult>;
  mcpAppMessage?(appId: string, body: McpAppMessageBody): Promise<McpAppMessageOutcome>;
  mcpAppOpenLink?(appId: string, body: McpAppOpenLinkBody): Promise<McpAppOpenLinkOutcome>;
  mcpAppUpdateContext?(appId: string, body: McpAppContextBody): Promise<unknown>;
  listSessions(limit?: number): Promise<SessionSummary[]>;
  /** The composer `$` completion sources. Optional: a transport without the
   * projections leaves the file/task groups out instead of inventing rows. */
  sessionFiles?(sessionId: string, query?: SessionFilesQuery): Promise<SessionFilesView>;
  sessionTasks?(sessionId: string): Promise<SessionTasksView>;
  taskPanel?(sessionId: string, memberLimit?: number, eventLimit?: number): Promise<TaskPanelView>;
  filePreview?(sessionId: string, path: string, referenceHash?: string, offset?: number): Promise<FilePreviewView>;
  /** `GET /v1/sessions/{id}/attachments/{fileId}/part?seq=` — the canonical
   * attachment projection. Optional: a transport that predates the route (the
   * development fixture) degrades to the event payload's display facts. */
  attachmentPart?(sessionId: string, fileId: string, seq: number): Promise<AttachmentPart>;
  createSession(botId?: string): Promise<string>;
  deleteSession(sessionId: string): Promise<void>;
  source(sessionId: string): EventSource;
  commands(sessionId: string): UiCommands;
  /** `GET /v1/sessions/{id}/decisions` — the host synthesizes the decision
   * events the chat core consumes (the decision journal is not a kernel event
   * kind). Optional: a transport without it keeps only streamed decisions. */
  decisions?(sessionId: string): Promise<DecisionView[]>;
  /** `GET /v1/sessions/{id}/decisions/stream` — the decision push. Optional: a
   * transport without it keeps the journal poll as the live path. */
  decisionStream?(sessionId: string, handlers: DecisionStreamHandlers): () => void;
  /** `POST /v1/sessions/{id}/decisions/{decisionId}/deadline` — pause/resume/
   * extend the server-owned countdown. Optional: an older deployment hides the
   * control and the card keeps the plain countdown. */
  adjustDecisionDeadline?(
    sessionId: string,
    decisionId: string,
    adjustment: DecisionDeadlineAdjustment,
  ): Promise<DecisionView>;
  /** The chat command surface (change keel-plugin-commands). Optional: a
   * transport without it shows the catalog-error state instead of a fake row. */
  commandCatalog?(sessionId: string, target: CommandTarget): Promise<CommandCatalogView>;
  executeCommand?(
    sessionId: string,
    name: string,
    args: Record<string, unknown>,
    requestId: string,
  ): Promise<CommandExecutionView>;
  tail?(sessionId: string, lastSeq: number, count?: number): Promise<WireEvent[]>;
};

/** The command surface alone, for a test harness (`setCommandTransport`). */
type CommandTransport = CommandApi;

/** The plugin/trigger read seam (`GET /v1/plugins`, `GET /v1/triggers`). The
 * harness answers it so the plugins page's 403 face is exercised through the
 * real store error path instead of a hand-set message. */
type PluginTransport = {
  plugins(): Promise<PluginsView>;
  triggers(): Promise<TriggersView>;
};

const newRequestId = () => {
  const cryptoAny = globalThis.crypto as { randomUUID?: () => string } | undefined;
  if (cryptoAny?.randomUUID) return cryptoAny.randomUUID();
  return `req-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
};

/** A local notification when the platform has a host that grants it; web
 * builds answer `keel.notify` in host.js. Silently a no-op elsewhere. */
const notify = async (title: string, body: string) => {
  try {
    if (!host.available()) return;
    await host.call("keel.notify", { title, body, tag: "keel-approval" }, { timeout: 5000 });
  } catch {
    /* notifications are best-effort */
  }
};

const messageOf = (error: unknown): string => {
  if (error instanceof KeelApiError) return error.message;
  if (error instanceof Error) return error.message;
  return String(error);
};

/** A 429 says how long to wait; every other return is the shared sentence. */
const retrySentenceOf = (error: KeelApiError, fallback: string): string =>
  error.status === 429
    ? error.retryAfterSeconds !== undefined
      ? t("auth.error.rateLimitSeconds", { seconds: error.retryAfterSeconds })
      : fallback
    : fallback;

/** The login gate's error. A 401 is deliberately the *same* sentence for an
 * unknown account and a wrong password: the server does not distinguish them
 * and the UI must not either. */
const loginErrorOf = (error: unknown): string => {
  if (!(error instanceof KeelApiError)) return errorMessageOf(error);
  switch (error.code) {
    case "invalid_credentials":
      return t("auth.error.invalidCredentials");
    case "bootstrap_required":
      return t("auth.error.bootstrapRequired");
    case "tenant_not_configured":
    case "auth_unavailable":
      return t("auth.error.authUnavailable");
    case "rate_limited":
      return retrySentenceOf(error, t("auth.error.rateLimited"));
    default:
      return errorMessageOf(error);
  }
};

const bootstrapErrorOf = (error: unknown): string => {
  if (!(error instanceof KeelApiError)) return errorMessageOf(error);
  switch (error.code) {
    case "invalid_setup_token":
      return t("auth.error.invalidSetupToken");
    case "bootstrap_complete":
      return t("auth.error.bootstrapComplete");
    case "username_taken":
      return t("auth.error.usernameTaken");
    case "weak_password":
      return t("auth.error.weakPassword");
    case "tenant_not_configured":
      return t("auth.error.tenantMissing");
    default:
      return errorMessageOf(error);
  }
};

const passwordChangeErrorOf = (error: unknown): string => {
  if (!(error instanceof KeelApiError)) return errorMessageOf(error);
  switch (error.code) {
    case "invalid_credentials":
      return t("auth.error.currentPasswordWrong");
    case "weak_password":
      return t("auth.error.newPasswordWeak");
    case "password_reused":
      return t("auth.error.passwordReused");
    case "invalid_session":
      return "登录已失效，请重新登录后再改密码。";
    case "rate_limited":
      return retrySentenceOf(error, t("auth.error.rateLimited"));
    default:
      return errorMessageOf(error);
  }
};

/** The 12-character hash a skill row shows; the full hash stays available in
 * the detail dialog (a bundle identity is 64 hex characters). */
const shortHash = (hash: string): string => (hash.length > 12 ? hash.slice(0, 12) : hash);

/** A skill write failure with the server's code (pinned/untrusted_source/...),
 * so the page can name the state instead of a generic error. */
const actionErrorOf = (error: unknown): { code?: string; message: string } =>
  error instanceof KeelApiError
    ? { code: error.code, message: error.message }
    : { message: messageOf(error) };

/** Newest first by `lastMessageAt` — the same clock the row displays, so the
 * order and the "3 分钟前" beside it can never contradict each other (sorting by
 * `createdAt` while printing `lastMessageAt` put a session that moved five
 * seconds ago at the bottom). Ties keep the server's order. */
const sortNewestFirst = (rows: SessionSummary[]): SessionSummary[] => {
  const stamp = (row: SessionSummary) => {
    const raw = row.lastMessageAt ?? row.createdAt ?? "";
    const at = Date.parse(raw);
    return Number.isFinite(at) ? at : 0;
  };
  return [...rows]
    .map((row, index) => ({ row, index }))
    .sort((a, b) => stamp(b.row) - stamp(a.row) || a.index - b.index)
    .map((item) => item.row);
};

/** The freeze projection of one list row. Absent means writable, never a
 * half-known lock. */
const freezeOfSummary = (row: SessionSummary | undefined): SessionFreezeState => {
  if (!row?.frozen) return { frozen: false };
  return {
    frozen: true,
    ...(row.frozenAt !== undefined ? { frozenAt: row.frozenAt } : {}),
    ...(row.frozenByAccountId !== undefined ? { frozenByAccountId: row.frozenByAccountId } : {}),
    ...(row.frozenByDisplayName !== undefined ? { frozenByDisplayName: row.frozenByDisplayName } : {}),
    ...(row.freezeReason !== undefined ? { freezeReason: row.freezeReason } : {}),
  };
};

/** Shallow equality for the active session's freeze projection: nsh signal
 * writes compare by identity, so a freshly built equal object would notify
 * every reader (header/composer) on each list refresh. */
const sameFreeze = (a: SessionFreezeState, b: SessionFreezeState): boolean =>
  a.frozen === b.frozen &&
  a.frozenAt === b.frozenAt &&
  a.frozenByAccountId === b.frozenByAccountId &&
  a.frozenByDisplayName === b.frozenByDisplayName &&
  a.freezeReason === b.freezeReason;

/** Whether two timestamps name the same instant. The freeze event payload
 * carries RFC3339Nano of the commit clock while the session listing projects
 * the stored microsecond column (`time.UnixMicro`), so the same freeze can be
 * written two ways; comparing strings would read it as a change and rebuild
 * the row on every open. Millisecond precision (`instantOf`) is the UI's
 * display resolution. */
const sameInstant = (a: string | undefined, b: string | undefined): boolean => {
  if (a === b) return true;
  if (a === undefined || b === undefined) return false;
  const atA = instantOf(a);
  const atB = instantOf(b);
  return atA !== undefined && atB !== undefined && atA === atB;
};

/** Merge one freeze fact onto the existing projection before applying it.
 *
 * - An unfreeze clears everything (explicit undefined keys clear the actor,
 *   reason and time on the row).
 * - A freeze fact that omits the display name or reason keeps the existing
 *   projection's value ONLY while it names the same actor (or carries no
 *   actor): the event payload has no display name, but a stale listing frozen
 *   by A must not lend A's name or reason to a newer freeze by B.
 * - A frozenAt that names the same instant as the existing one keeps the
 *   existing spelling (the listing's microsecond string), so applying the
 *   snapshot fact is a no-op on an already-frozen row. */
const reconcileFreeze = (existing: SessionFreezeState, incoming: SessionFreezeState): SessionFreezeState => {
  if (!incoming.frozen) return { frozen: false };
  const frozenAt = sameInstant(existing.frozenAt, incoming.frozenAt) && existing.frozenAt !== undefined
    ? existing.frozenAt
    : incoming.frozenAt;
  const frozenByAccountId = incoming.frozenByAccountId ?? existing.frozenByAccountId;
  // The event carries the actor but no display name; the listing carries the
  // name. Inherit the name/reason only from the same actor (or when the fact
  // names no actor at all), never across an actor change: the stale listing's
  // actor name must not describe the new actor's freeze.
  const sameActor =
    incoming.frozenByAccountId === undefined ||
    existing.frozenByAccountId === undefined ||
    incoming.frozenByAccountId === existing.frozenByAccountId;
  const frozenByDisplayName = incoming.frozenByDisplayName ?? (sameActor ? existing.frozenByDisplayName : undefined);
  const freezeReason = incoming.freezeReason ?? (sameActor ? existing.freezeReason : undefined);
  return {
    frozen: true,
    ...(frozenAt !== undefined ? { frozenAt } : {}),
    ...(frozenByAccountId !== undefined ? { frozenByAccountId } : {}),
    ...(frozenByDisplayName !== undefined ? { frozenByDisplayName } : {}),
    ...(freezeReason !== undefined ? { freezeReason } : {}),
  };
};

/** The client-enriched fields a server listing omits: spreading a server row
 * over the current row must not wipe what `enrich()` filled from the tail.
 * A server row that explicitly carries the field wins (including a boolean). */
const CLIENT_ENRICHED_FIELDS = ["title", "lastMessage", "pendingDecision"] as const;

/** Deep equality for the plain JSON shapes a session row holds (`bot`,
 * `projectChips`, `queue` are re-parsed from every HTTP answer, so identity
 * differs even when the content is equal). Missing keys and `undefined` count
 * as equal; arrays compare element-wise; objects compare key sets. */
const sameRowContent = (a: unknown, b: unknown): boolean => {
  if (a === b) return true;
  if (a === null || b === null || typeof a !== "object" || typeof b !== "object") return false;
  const arrayA = Array.isArray(a);
  if (arrayA !== Array.isArray(b)) return false;
  if (arrayA) {
    const listA = a as unknown[];
    const listB = b as unknown[];
    if (listA.length !== listB.length) return false;
    for (let i = 0; i < listA.length; i += 1) if (!sameRowContent(listA[i], listB[i])) return false;
    return true;
  }
  const recordA = a as Record<string, unknown>;
  const recordB = b as Record<string, unknown>;
  for (const key of new Set([...Object.keys(recordA), ...Object.keys(recordB)])) {
    if (!sameRowContent(recordA[key], recordB[key])) return false;
  }
  return true;
};

/** Fold a server listing into the current list with structural sharing.
 *
 * Pure and exported for tests. Rules:
 * - A row already on screen keeps its object reference when its merged
 *   content is unchanged (deep-equal JSON fields; the parsed `bot` and
 *   `projectChips` are re-created by every HTTP answer); otherwise it is
 *   replaced by the merged object. Other rows keep their references.
 * - New rows are inserted at the top, newest first (`sortNewestFirst`).
 * - The client-only `queue` fact is dropped when the server row is not queued
 *   (the listing never carries position/ETA).
 * - A client-enriched field the server listing omits (`undefined`) keeps the
 *   current row's copy; a server value (defined, including `false`) wins.
 * - The returned array is the SAME reference when nothing was added, replaced
 *   or reordered, so the caller can skip the signal write.
 */
export function mergeSessionRows(current: SessionSummary[], incoming: SessionSummary[]): SessionSummary[] {
  const clean = (row: SessionSummary): SessionSummary =>
    queuedRunStatus(row.runStatus) ? row : { ...row, queue: undefined };
  if (current.length === 0) {
    // An empty account with an empty listing is unchanged: keep the same array
    // so the caller skips the signal write (the spec's no-op rule).
    if (incoming.length === 0) return current;
    return sortNewestFirst(incoming.map(clean));
  }
  const fresh = new Map(incoming.map((row) => [row.sessionId, clean(row)]));
  let replaced = false;
  let dropped = false;
  const next: SessionSummary[] = [];
  for (const row of current) {
    const update = fresh.get(row.sessionId);
    if (!update) {
      // A row the server no longer lists leaves the visible order.
      dropped = true;
      continue;
    }
    const merged: SessionSummary = { ...row, ...update };
    for (const field of CLIENT_ENRICHED_FIELDS) {
      if (update[field] === undefined && row[field] !== undefined) {
        (merged as unknown as Record<string, unknown>)[field] = row[field];
      }
    }
    // A parsed listing carries unset optional fields as own keys with
    // `undefined` (`sessionOf`) or omits optional properties the row itself
    // omits; `{ ...row, ...update }` would introduce the absent ones as own
    // keys with `undefined`, which is not a content change. `sameRowContent`
    // treats missing and `undefined` as equal, so the key set itself is kept.
    if (sameRowContent(row, merged)) {
      next.push(row);
    } else {
      next.push(merged);
      replaced = true;
    }
  }
  const known = new Set(current.map((row) => row.sessionId));
  const added = sortNewestFirst(incoming.filter((row) => !known.has(row.sessionId)).map(clean));
  if (!replaced && !dropped && added.length === 0) {
    // Every current row is still listed and unchanged: same array reference.
    return current;
  }
  return [...added, ...next];
}

/** The freeze projection of a freeze/unfreeze action answer. */
const freezeOfResult = (result: SessionFreezeResult): SessionFreezeState => ({
  frozen: result.frozen === true,
  ...(result.frozenAt !== undefined ? { frozenAt: result.frozenAt } : {}),
  ...(result.frozenByAccountId !== undefined ? { frozenByAccountId: result.frozenByAccountId } : {}),
  ...(result.frozenByDisplayName !== undefined ? { frozenByDisplayName: result.frozenByDisplayName } : {}),
  ...(result.freezeReason !== undefined ? { freezeReason: result.freezeReason } : {}),
});

/** A short label for a card in a notice: one line, bounded, never the whole
 * message in a toast. */
const noticeLabel = (text: string): string => {
  const trimmed = text.trim();
  if (!trimmed) return "（空消息）";
  return trimmed.length > 24 ? `${trimmed.slice(0, 23)}…` : trimmed;
};

/** A run status that may still be waiting on an answer: only those rows are
 * re-read for the pending-decision badge. */
const runningLike = (runStatus: string | undefined): boolean => {
  switch ((runStatus ?? "").toLowerCase()) {
    case "running":
    case "busy":
    case "stopping":
    case "cancelling":
    case "canceling":
      return true;
    default:
      return false;
  }
};

/** A server row that says the run is waiting in the placement queue. The
 * position/ETA is a client-side admission fact (the session listing never
 * carries it), so it is only valid while the server still says queued. */
const queuedRunStatus = (runStatus: string | undefined): boolean =>
  (runStatus ?? "").toLowerCase() === "queued";

/** The tail's newest decision, read for the list badge (C2): an open decision
 * parks the session on an answer; a settled one, or a tail that ends without
 * any decision, is not waiting. `undefined` = the tail says nothing either
 * way (keep what we had). */
const pendingDecisionIn = (events: WireEvent[]): boolean | undefined => {
  for (let index = events.length - 1; index >= 0; index -= 1) {
    const event = events[index];
    if (event.kind !== "decision") continue;
    const status = asString(payloadOf(event).status);
    if (status === undefined || status === "open") return true;
    return false;
  }
  const last = events[events.length - 1];
  if (last && (last.kind === "run.finished" || last.kind === "assistant.message")) return false;
  return undefined;
};

/** Does the open conversation wait on a human answer (C2)? A parked question is
 * not thinking, and it is not a reason for a spinner. */
const waitingIn = (view: ConversationView | null): boolean =>
  (view?.decisions ?? []).some((decision) => decision.status === "open");

/** Is the running turn inside a tool call? The `approve` tool and the MCP
 * approval gate both open a durable question and BLOCK the run on it, so no
 * `run.finished` arrives while the human is being asked. That window is the
 * one the journal poll exists for (issue #116); a decision event never reaches
 * the stream (decisions are not kernel event kinds). */
const toolCallInFlight = (view: ConversationView | null): boolean => {
  const turn = view?.turns[view.turns.length - 1];
  if (!turn || turn.status !== "running") return false;
  for (const segment of turn.workSegments) {
    for (const call of segment.toolCalls) {
      if (call.finishedAt === undefined && call.result === undefined && call.error === undefined) return true;
    }
  }
  return false;
};

class KeelStore {
  readonly mode = signal<Mode>("checking");
  /** The login gate's stage (change keel-bot-identity-access, A4.3):
   *   unknown      the boot probe has not answered yet
   *   ok           an authenticated session; the app renders
   *   required     username+password login
   *   bootstrap    no super admin: the one-time setup form
   *   must-change  logged in, but the server requires a new password first
   * A 401 anywhere turns this back to `required`; nothing renders the app
   * behind a dead session. */
  readonly auth = signal<"unknown" | "ok" | "required" | "bootstrap" | "must-change">("unknown");
  readonly authError = signal<string | null>(null);
  /** A sentence for the gate that is not an error (session expired, setup
   * finished, password changed). */
  readonly authNotice = signal<string | null>(null);
  /** A 429's Retry-After, so the gate can count the wait down. */
  readonly authRetryAfter = signal<number | null>(null);
  /** The last gate failure was a permission refusal (403, not CSRF): the
   * account is known but may not use this surface. */
  readonly authDenied = signal(false);
  /** The deployment is a local desktop (change keel-local-admin): either
   * auth=local-only or the explicitly-insecure off profile. It is a deployment
   * fact from the session document, not an account identity. */
  readonly localMode = signal(false);
  /** The current identity is the built-in local administrator. The session
   * document sets it; the UI labels the account and never derives it from a
   * username or account type. */
  readonly localAdmin = signal(false);
  /** The deployment offers the explicit local administrator entry
   * (POST /v1/auth/local-session). Only local modes set it. */
  readonly localEntryAvailable = signal(false);
  /** A logout could not reach the server, so the local entry may still be
   * enabled there. The next boot retries the opt-out before it may auto-claim. */
  readonly localLogoutPending = signal(false);
  /** True when this launch is the packaged NSH native app (issue #189).
   *
   * The native app runs as the operating-system user, who already owns the
   * machine and therefore the app: it enters as the built-in local
   * administrator, has no login gate and no logout/switch-account affordance.
   * The fact comes from the launch contract (`native-origin.ts`), never from a
   * query parameter, `host.params` or a request header. A browser page, a TUI
   * and a test host keep false and the Web behavior. */
  readonly nativeShell = signal(isNativeShell());
  /** The caller's identity and effective permissions (whoami); `null` until
   * the first successful read, and on the login gate. */
  readonly identity = signal<WhoAmI | null>(null);
  /** The embeddable BoardView's dedicated transport (change
   * keel-embeddable-board-view). Module singletons: the board transport is
   * independent of the chat transport, `store.auth` and `store.identity`. */
  readonly boardTransportPhase = signal<BoardTransportPhase>("idle");
  readonly boardTransportError = signal<string | null>(null);
  readonly sessions = signal<SessionSummary[]>([]);
  readonly sessionsLoading = signal(true);
  /** True once this signed-in account's session list was actually read. An
   * identity `all` fact refreshes the list only when it had been loaded; a
   * reader without `session.read`, or a projection never opened, must not
   * trigger a read the server would refuse. */
  readonly sessionsLoaded = signal(false);
  readonly sessionsError = signal<string | null>(null);
  readonly activeId = signal<string | null>(null);
  readonly conversation = signal<ConversationView | null>(null);
  /** The open session's pending card stack, read from `GET /v1/sessions/{id}`.
   * It is the single queue source (change keel-message-cards): the composer
   * paints `conversation().queue`, which the engine fills from this list, and
   * `frozenInputs` below is the server's own derivation. */
  readonly pendingInputCards = signal<PendingInputCard[]>([]);
  /** The server-derived frozen set: those requestIds must not be sent. */
  readonly frozenInputs = signal<string[]>([]);
  /** A card mutation is in flight (one at a time: the composer disables its
   * edit/withdraw affordance while it holds). */
  readonly pendingInputBusy = signal(false);
  /** The open session's durable read-only lock (change keel-session-freeze).
   * Kept separate from the per-card `frozenInputs`: this is the session-level
   * freeze that removes the composer and every write affordance. */
  readonly sessionFreeze = signal<SessionFreezeState>({ frozen: false });
  /** The open session's access mode (change keel-composer-model-context-access,
   * #745): the server's persisted `ask` | `auto` | `full`; `null` until the
   * open-session read lands (or when the deployment does not provide it). */
  readonly sessionAccessMode = signal<SessionAccessMode | null>(null);
  /** True while an access-mode write is in flight (the control disables while
   * it holds). */
  readonly sessionAccessModeSaving = signal(false);
  /** Whether the open-session read answered (with or without an `accessMode`
   * field): distinguishes still-loading from a deployment that has no route. */
  readonly sessionAccessModeLoaded = signal(false);
  /** The open-session read's failure message, when the read itself failed
   * (network / 5xx): distinguishes an honest error (with retry) from a
   * deployment that answered without the field (unsupported). */
  readonly sessionAccessModeLoadError = signal<string | null>(null);
  readonly partial = signal<string | undefined>(undefined);
  readonly notice = signal<Notice | null>(null);
  readonly showPartials = signal(true);
  readonly busy = signal(false);
  readonly stopping = signal(false);
  readonly connection = signal<ConnectionState>({ status: "closed", lastSeq: 0 });
  readonly decisionDeadlines = signal<Record<string, number>>({});
  /** Decisions whose countdown write is in flight, keyed by decision id; the
   * value is the mode (`pause`/`resume`/`extend`) the control shows. */
  readonly decisionAdjusting = signal<Record<string, string>>({});
  /** An inline refusal for one decision (404/409 on answer/adjust, or a
   * timeout discovered while controlling). Cleared when the row moves. */
  readonly decisionConflicts = signal<Record<string, string>>({});
  /** The composer's turn-level error banner (C6): the newest failure of the
   * open session, dismissible per turn, cleared by a retry. */
  readonly turnError = signal<TurnErrorState | null>(null);
  /** The turn whose retry is in flight (the retry button's pending state). */
  readonly retryingTurn = signal<string | null>(null);

  /** The top-level route: `/settings`, `/plugins` and the dev-only `/kit`
   * deep-link straight into their screens; the workspace stays otherwise
   * untouched. The books chapters (`/identity`, `/records`, `/bots`, `/teams`)
   * arrive in A4.4a. */
  readonly route = signal<Route>("workspace");
  /** The route's own parameters (the identity sub-page and the open object).
   * Kept apart from `route` so the chapter comparisons above stay one word. */
  readonly routeSection = signal<IdentitySection>("accounts");
  readonly routeObjectId = signal<string | null>(null);
  /** One pending 「员工名单」 intent from `/bots`, `openRoster()` or a Bot
   * address. The roster consumes it once, so a later generic 「返回工作」 keeps
   * the reader's persisted Projects/Sessions mode. */
  readonly workspaceRosterPending = signal(false);
  /** Front-end faces that must yield when a session opens from any entry. */
  private sessionEntryClearers: Array<() => void> = [];
  /** The open team run (the captain session id) below a team page. */
  readonly routeRunId = signal<string | null>(null);
  /** The board's view (`/board`, `/board/sync`, `/board/automation`). */
  readonly routeBoardView = signal<BoardView>("queue");
  /** The board's filter search, as the page URL carried it. */
  readonly routeSearch = signal("");
  /** The open settings section (`/settings/<section>`), or null for the
   * settings home. It is the URL's fact; the page's own `settingsSection`
   * signal is the device's remembered choice when the URL names none. */
  readonly routeSettingsSection = signal<string | null>(null);
  /** Where the workspace's settings entry lands: the section the reader last
   * chose, so opening settings keeps the previous behavior (it used to open
   * 模型接入) while the URL alone can still say "the home". */
  readonly settingsLandingSection = signal("models");

  // ---- settings face (change keel-model-settings) ------------------------

  /** The effective models document (`GET /v1/settings/models`). */
  readonly settings = signal<ModelsSettingsView | null>(null);
  readonly settingsLoading = signal(false);
  readonly settingsError = signal<string | null>(null);
  readonly settingsSaving = signal(false);
  /** The server's 400 field issues, verbatim. */
  readonly settingsIssues = signal<SettingsIssue[]>([]);

  // ---- checkpoint policy (change keel-checkpoint) ------------------------

  /** The session whose policy is open, the effective projection and the five
   * faces the section draws (loading/empty/error/configured/busy). */
  readonly checkpointPolicySessionId = signal("");
  readonly checkpointPolicy = signal<CheckpointPolicyView | null>(null);
  readonly checkpointPolicyLoading = signal(false);
  readonly checkpointPolicySaving = signal(false);
  readonly checkpointPolicyError = signal<string | null>(null);
  readonly checkpointPolicyErrorStatus = signal<number | null>(null);

  // ---- storage topology (change keel-storage-mounts, Slice 7 UI) ---------

  /** The three reads the Settings › Storage section draws. `null` before the
   * first answer; a failed read clears them so the error face is the whole
   * answer. The data layer is `storage-admin.ts`: this store owns the signals,
   * the one coalesced refresh and the write. */
  readonly storageMounts = signal<StorageMountsView | null>(null);
  readonly storageEngines = signal<StorageEnginesView | null>(null);
  readonly storageBindings = signal<StorageBindingsView | null>(null);
  readonly storageLoading = signal(false);
  /** True once a topology read has been attempted: before it, the section is
   * still waiting for its entry load (a skeleton), not "not wired". */
  readonly storageStarted = signal(false);
  /** The read's designed failure (permission / not-wired / network / error). */
  readonly storageFailure = signal<StorageFailure | null>(null);
  /** The write's failure, kept apart from the read's so a refused save leaves
   * the matrix on screen (and a 409 can re-read it). */
  readonly storageWriteFailure = signal<StorageFailure | null>(null);
  readonly storageSaving = signal(false);
  /** Mounts whose probe is in flight (the row's button state). */
  readonly storageProbing = signal<string[]>([]);
  /** Per-mount probe failure text: a failed check is a property of the row,
   * never the page's error face. */
  readonly storageProbeErrors = signal<Record<string, string>>({});
  /** A committed binding write always needs a restart; the banner stays until
   * the reader dismisses it or the session ends. */
  readonly storageRestartRequired = signal(false);
  // ---- storage realtime tail (change keel-storage-mounts, SSE) ------------

  /** The last stream state the transport reported (connecting/live/
   * reconnecting/offline). `live` is what the page's badge reads; `offline`
   * means the scheduler falls back to periodic reads. */
  readonly storageStreamState = signal<StorageStreamState>("connecting");
  /** Why the stream stopped retrying (`stopped` leaves this null). A
   * `permission`/`unsupported`/`failed` verdict keeps the stream closed for
   * the rest of the section's visit; periodic reads keep the view current. */
  readonly storageStreamOffline = signal<StorageStreamOfflineReason | null>(null);
  /** The open stream's stop function and the stream generation (a stop from a
   * previous mount must not clear the current one's signals). */
  private storageStreamStop: (() => void) | null = null;
  private storageStreamToken = 0;
  /** Test/host seam for the tail (the harness supplies a fake stream). `null`
   * uses the app's transport. */
  private storageEventsClient: StorageEventsApi | null = null;
  /** Test/host seam (the harness answers the routes in memory through a real
   * `KeelHttp`, like `setSkillsTransport`). `null` uses the app's transport. */
  private storageClient: StorageApi | null = null;
  /** One topology read at a time: the section's entry load, the poll and a
   * 409's re-read all share it, so they cannot race each other's signals. */
  private storageRefresh: Promise<boolean> | null = null;
  /** Bumped by every read and every reset; a late answer for a previous
   * session is dropped instead of drawing into the current one. */
  private storageToken = 0;

  /** The revision a 409 conflict reported (the one that won). */
  readonly settingsConflict = signal<number | null>(null);
  /** How many selectable models the last save reported. */
  readonly settingsSavedSummary = signal<string | null>(null);

  readonly providers = signal<ProviderView[]>([]);
  readonly providersIssues = signal<SettingsIssue[]>([]);
  readonly providersError = signal<string | null>(null);
  readonly models = signal<ModelView[]>([]);
  readonly modelIssues = signal<SettingsIssue[]>([]);
  readonly modelsError = signal<string | null>(null);
  readonly enforcement = signal<{ toolCall: boolean; media: boolean } | null>(null);
  readonly registryLoaded = signal(false);

  /** The models.csv catalog lookup cache (issue #669): keyed by
   * `catalogLookupKey(modelId, {providerId, kind})`; a matched result feeds the
   * match card and the explicit apply-defaults actions. Pending/error records
   * are keyed the same way so a miss or a failed read is visible per model. */
  readonly catalogLookups = signal<Record<string, ModelCatalogLookupResult>>({});
  readonly catalogLookupErrors = signal<Record<string, string>>({});
  readonly catalogLookupPending = signal<Record<string, boolean>>({});
  private catalogLookupInFlight = new Map<string, Promise<ModelCatalogLookupResult | null>>();

  /** The cached lookup for a model id (undefined before it returns or on a
   * miss — a miss is stored as matched=false). */
  catalogLookupFor(modelId: string, options?: { providerId?: string; kind?: string }): ModelCatalogLookupResult | undefined {
    const key = catalogLookupKey(modelId, options);
    const lookups = this.catalogLookups();
    return Object.hasOwn(lookups, key) ? lookups[key] : undefined;
  }

  catalogLookupErrorFor(modelId: string, options?: { providerId?: string; kind?: string }): string | undefined {
    const key = catalogLookupKey(modelId, options);
    const errors = this.catalogLookupErrors();
    return Object.hasOwn(errors, key) ? errors[key] : undefined;
  }

  catalogLookupPendingFor(modelId: string, options?: { providerId?: string; kind?: string }): boolean {
    const key = catalogLookupKey(modelId, options);
    const pending = this.catalogLookupPending();
    return Object.hasOwn(pending, key) && pending[key] === true;
  }

  /** `GET /v1/models/catalog` for one model id. The result is cached per
   * (modelId, providerId, kind); concurrent callers share one request, and a
   * failure is recorded without throwing (the card stays absent, the panel can
   * still be edited by hand). A `force` call (the card's 查询模型目录 action)
   * re-asks past a cached miss/error so a catalog-file change is visible. */
  async lookupModelCatalog(
    modelIds: readonly string[],
    options?: { providerId?: string; kind?: string; force?: boolean },
  ): Promise<ModelCatalogLookupResult | null> {
    const query = (modelIds[0] ?? "").trim();
    if (!query) return null;
    const key = catalogLookupKey(query, options);
    const cached = this.catalogLookupFor(query, options);
    if (cached && options?.force !== true) return cached;
    const inFlight = this.catalogLookupInFlight.get(key);
    if (inFlight && options?.force !== true) return inFlight;
    const request = (async (): Promise<ModelCatalogLookupResult | null> => {
      this.catalogLookupPending.set({ ...this.catalogLookupPending(), [key]: true });
      this.catalogLookupErrors.set((() => {
        const next = { ...this.catalogLookupErrors() };
        delete next[key];
        return next;
      })());
      try {
        const response = await this.client.lookupModelCatalog([query], options);
        const result = response.results[0];
        if (!result) {
          this.catalogLookupErrors.set({ ...this.catalogLookupErrors(), [key]: "the catalog returned no result" });
          return null;
        }
        this.catalogLookups.set({ ...this.catalogLookups(), [key]: result });
        return result;
      } catch (error) {
        this.catalogLookupErrors.set({ ...this.catalogLookupErrors(), [key]: messageOf(error) });
        return null;
      } finally {
        const pending = { ...this.catalogLookupPending() };
        delete pending[key];
        this.catalogLookupPending.set(pending);
      }
    })();
    this.catalogLookupInFlight.set(key, request);
    try {
      return await request;
    } finally {
      this.catalogLookupInFlight.delete(key);
    }
  }

  /** `GET /v1/models/catalog` for several model ids in ONE request (issue #710
   * review P3): the editor/add flow ask for every declared model at once
   * instead of one request per model. Ids already cached or in flight are
   * skipped; the batch is chunked to the server's 64-id cap. Returns the
   * cached-or-fetched result per requested id (undefined when a request
   * failed). A failure is recorded per id exactly like the single lookup. */
  async lookupModelCatalogBatch(
    modelIds: readonly string[],
    options?: { providerId?: string; kind?: string },
  ): Promise<Record<string, ModelCatalogLookupResult | undefined>> {
    const out: Record<string, ModelCatalogLookupResult | undefined> = {};
    const missing: string[] = [];
    const seen = new Set<string>();
    for (const raw of modelIds) {
      const id = raw.trim();
      if (!id) continue;
      const cached = this.catalogLookupFor(id, options);
      if (cached) { out[id] = cached; continue; }
      if (this.catalogLookupPendingFor(id, options)) { out[id] = undefined; continue; }
      if (seen.has(id)) continue;
      seen.add(id);
      missing.push(id);
    }
    for (let index = 0; index < missing.length; index += 64) {
      const chunk = missing.slice(index, index + 64);
      const keys = chunk.map((id) => catalogLookupKey(id, options));
      this.catalogLookupPending.set({
        ...this.catalogLookupPending(),
        ...Object.fromEntries(keys.map((key) => [key, true])),
      });
      this.catalogLookupErrors.set((() => {
        const next = { ...this.catalogLookupErrors() };
        for (const key of keys) delete next[key];
        return next;
      })());
      try {
        const response = await this.client.lookupModelCatalog(chunk, options);
        // The server answers in request order; an id that matched a catalog
        // row may report a different modelId, so match on the request index
        // first, then on the query/modelId fields.
        for (const [index, id] of chunk.entries()) {
          const byIndex = response.results[index];
          const result =
            byIndex && (byIndex.query === id || byIndex.modelId === id || response.results.length === chunk.length)
              ? byIndex
              : response.results.find((row) => row.query === id || row.modelId === id);
          if (!result) {
            this.catalogLookupErrors.set({
              ...this.catalogLookupErrors(),
              [catalogLookupKey(id, options)]: "the catalog returned no result",
            });
            out[id] = undefined;
            continue;
          }
          this.catalogLookups.set({
            ...this.catalogLookups(),
            [catalogLookupKey(id, options)]: result,
          });
          out[id] = result;
        }
      } catch (error) {
        const message = messageOf(error);
        this.catalogLookupErrors.set({
          ...this.catalogLookupErrors(),
          ...Object.fromEntries(keys.map((key) => [key, message])),
        });
        for (const id of chunk) out[id] = undefined;
      } finally {
        this.catalogLookupPending.set((() => {
          const next = { ...this.catalogLookupPending() };
          for (const key of keys) delete next[key];
          return next;
        })());
      }
    }
    return out;
  }

  readonly secrets = signal<SecretMeta[]>([]);
  readonly secretsAvailable = signal(true);
  readonly secretsReason = signal<string | null>(null);
  readonly secretsLoading = signal(false);
  readonly secretsError = signal<string | null>(null);
  readonly secretsBusy = signal(false);
  /** A write/delete failure, shown next to the form (never swallowed). */
  readonly secretsActionError = signal<string | null>(null);

  /** The provider probe's last measured answer, per provider id
   * (`POST /v1/providers/{id}/test`): the live line-up and the health state.
   * Absent = never probed this session. */
  readonly providerProbes = signal<Record<string, ProviderProbeView>>({});
  /** The provider whose probe is in flight, and the last probe that failed to
   * run at all (a 404/501/transport failure, distinct from a measured
   * `ok:false`). */
  readonly probingProvider = signal<string | null>(null);
  readonly probeError = signal<{ providerId: string; message: string } | null>(null);
  /** The provider whose direct credential write is in flight, and its last
   * failure. */
  readonly credentialSaving = signal<string | null>(null);
  readonly credentialError = signal<{ providerId: string; message: string } | null>(null);
  /** The in-flight secret-list read. A caller that must decide from a fresh
   * list (the add flow's created-vs-overwritten rule) awaits this instead of
   * racing the fire-and-forget load a dialog starts. */
  private secretsRequest: Promise<boolean> | null = null;

  // ---- skill library (change keel-harness-v2, W7 skills) ------------------

  readonly skills = signal<SkillsSettingsView | null>(null);
  readonly skillsLoading = signal(false);
  readonly skillsError = signal<string | null>(null);
  readonly skillsErrorCode = signal<string | null>(null);
  readonly skillsBusy = signal(false);
  /** A write failure with the server's stable code (`pinned`,
   * `untrusted_source`, ...), so the page renders the specific state. */
  readonly skillsActionError = signal<{ code?: string; message: string } | null>(null);
  readonly skillsDetail = signal<SkillDetailView | null>(null);
  readonly skillsDetailName = signal<string | null>(null);
  readonly skillsDetailLoading = signal(false);
  readonly skillsDetailError = signal<string | null>(null);
  /** The composer `$` menu's three groups. They are loaded lazily, keep the
   * last session's answer, and never invent a row when a source is absent. */
  readonly completionSkills = signal<SkillRecordView[]>([]);
  readonly completionFiles = signal<SessionFileView[]>([]);
  readonly completionTasks = signal<SessionTaskView[]>([]);
  readonly completionLoading = signal(false);
  readonly completionError = signal<string | null>(null);
  readonly completionSession = signal<string | null>(null);

  // ---- chat commands (change keel-plugin-commands) -----------------------

  /** The open session's catalog, the surface it was read for, and the five
   * faces the menu draws (loading/empty/error/permission/success). The catalog
   * is the only command list the client renders. */
  readonly commandCatalog = signal<CommandCatalogView | null>(null);
  readonly commandCatalogSession = signal<string | null>(null);
  readonly commandCatalogTarget = signal<CommandTarget>(
    commandTargetFor(platform.idiom, platform.os),
  );
  readonly commandCatalogLoading = signal(false);
  readonly commandCatalogError = signal<string | null>(null);
  readonly commandCatalogErrorStatus = signal<number | null>(null);
  /** The requestId of the invocation in flight (one at a time from this UI). */
  readonly commandExecuting = signal<string | null>(null);
  /** Local (non-durable) command failures by requestId: a request-phase 4xx
   * before a claim, a revoked permission/plugin, or an exhausted busy retry.
   * The row overlays its status with this outcome; it is never written to the
   * ledger. Cleared by a later successful replay or logout. */
  readonly commandLocalOutcomes = signal<Record<string, CommandLocalOutcome>>({});

  readonly plugins = signal<PluginsView | null>(null);
  readonly pluginsLoading = signal(false);
  readonly pluginsError = signal<string | null>(null);
  /** As `agentsErrorStatus`: the 403 face is driven by the response status,
   * not by matching a localized message. */
  readonly pluginsErrorStatus = signal<number | null>(null);
  readonly triggers = signal<TriggerStatusView[]>([]);
  /** Trigger status is a separate read (`trigger.read`); its failure is a
   * section face, never the plugins page's permission gate. */
  readonly triggersError = signal<string | null>(null);
  readonly firingTrigger = signal<string | null>(null);
  /** The last manual fire's outcome, per trigger id. */
  readonly fireOutcome = signal<{ triggerId: string; ok: boolean; text: string } | null>(null);

  /** The open session's model selection (an input fact, separate from the
   * tenant default in the settings document). */
  readonly sessionSelection = signal<ModelSelection | null>(null);

  /** The development-only transport; constructed only when a dev launch asked
   * for it, so a product run never seeds any demo state. */
  private fixture: FixtureClient | null = null;
  private http: KeelHttp | null = null;
  /** Test/host seam for the plugin reads; `null` uses the app's transport. */
  private pluginClient: PluginTransport | null = null;
  /** Test/host seam for the skill library (the settings harness answers it in
   * memory so the real `KeelHttp` parsing runs without a network). `null` uses
   * the app's transport. */
  private skillsClient: SettingsApi | null = null;
  /** Test/host seam for the board (a harness answers it in memory so the
   * page's five states and write feedback run through the real data layer).
   * `null` uses the app's transport. */
  private boardClient: BoardApi | null = null;
  /** Test/host seam for the command surface (the states harness answers the
   * catalog/execution in memory). `null` uses the app's transport. */
  private commandClient: CommandTransport | null = null;
  /** Destructive invocations whose decision is still open, keyed by
   * `<session>/<requestId>`. Persisted to sessionStorage (web) so a session
   * switch or a reload still executes the command exactly once after its
   * approval; dropped at terminal state or after the decision window. */
  private pendingCommands = new Map<string, PendingCommandRecord>();
  private pendingTimers = new Map<string, PendingCommandTimers>();
  private pendingReplayAttempts = new Map<string, number>();
  private pendingResendAttempts = new Map<string, number>();
  private pendingReplayInFlight = new Set<string>();
  /** The catalog read generation: a late answer for a previous session/target
   * must not draw into the current menu. */
  private commandCatalogToken = 0;
  /** Bumped per boot probe; a probe that loses the race must not overwrite a
   * stage a caller (a harness, a reconnect) has since decided. */
  private detectToken = 0;
  /** Test/host seam: the transport the boot probe reads. `null` builds the
   * real one, exactly as the product does. */
  private probeClient: KeelHttp | null = null;
  /** The transport every call goes through. A real HTTP client from the start:
   * before (and without) a live service its calls fail with the network's own
   * reason — the store never swaps in a fabricated one. */
  private client: Client = new KeelHttp(apiBase());
  /** The in-flight session list read. Concurrent refreshes share it; an
   * invalidation that arrives during the read sets sessionsTrailing so one
   * authorized re-read follows it (the change cannot be lost in the gap). */
  private sessionsLoad: Promise<void> | null = null;
  private sessionsTrailing = false;
  /** The store epoch the in-flight read was started under. A result may only
   * be applied while both its token and this epoch are still current: a
   * sign-in moves the epoch without necessarily starting a new read, so the
   * token alone cannot tell an old account's answer (or 401) apart. */
  private sessionsLoadEpoch = 0;
  /** Bumped when a read starts and on logout: a late answer for a previous
   * account must not merge into the current (or cleared) session list. */
  private sessionsToken = 0;
  /** Tail enrichment already performed: one entry per session, holding the
   * `lastSeq` it covered. An unchanged background refresh must not re-read the
   * same tail; a moved `lastSeq` replaces the entry (never accumulates). */
  private enrichedSeq = new Map<string, number>();
  /** Count of `sessions` signal writes (test/evidence seam). */
  private sessionsTick = 0;
  /** Count of scheduled background list refreshes (test/evidence seam). */
  private refreshScheduleCount = 0;
  /** The whoami generation (loadIdentity) and the plugin generation
   * (loadPlugins). clearSessionState bumps both, so a read that resolves after
   * logout/401 drops its write instead of repopulating the previous account's
   * identity, permissions, plugins or trigger state. */
  private identityReadToken = 0;
  private pluginsToken = 0;
  /** Test/host seam for the local self-update surface (Settings → About). */
  private updateClient: UpdateApi | null = null;
  /** Test/host seam for the identity/access surface (the identity harness
   * answers it in memory so the real parsing runs without a network). `null`
   * uses the app's own transport. */
  private identityClient: IdentityApi | null = null;
  /** The identity invalidation stream's lifecycle hooks (identity-stream.ts
   * installs them when it loads). The store owns the session: it starts the
   * stream after whoami answers (any route, not just the books shell) and closes
   * it on every path that ends a session — logout, a 401, an account switch —
   * without importing the stream module (which imports us). */
  private identityStreamCloser: (() => void) | null = null;
  private identityStreamStarter: (() => void) | null = null;
  /** transport-replacement restart: abort the connection but keep the queued
   * facts and force a full catch-up on the new transport (identity-stream.ts
   * installs it when it loads). */
  private identityStreamRestarter: (() => void) | null = null;
  /** The store's session epoch: bumped on every login/password answer and on
   * every teardown. A 401 carries the epoch of the request that produced it; a
   * stale one (from before this session, or from a transport the store has
   * since replaced) must not clear the session now in force. The store owns the
   * epoch, so it spans every client instance it ever installed. */
  private sessionEpoch = 0;
  /** Bumped whenever the store installs a different transport. Reads launched
   * under the previous origin are fenced by it (identity-access captures it per
   * load), so their answers cannot land in the replacement's pages. */
  private transportGeneration = 0;
  /** The BoardView transport generation (change keel-embeddable-board-view):
   * bumping it on install/uninstall fences a whoami answer from a previous
   * transport so it can never commit to the replacement. */
  private boardTransportToken = 0;
  /** Whether a board transport was actually installed; `uninstall` only
   * detaches a transport this seam attached, so a stray uninstall never flips
   * the board store's host-origin fallback. */
  private boardTransportInstalled = false;
  /** Per-module session teardown hooks (identity-access, bots and shares
   * register theirs at module load). clearSessionState runs them, so a
   * logout/401 drops every chapter's rows, drafts and tokens, not just the
   * chat's. Import direction: those modules import this one, so the store
   * cannot call them directly without a cycle. */
  private sessionClearers: Array<() => void> = [];
  private engine: CoreEngine | null = null;
  /** Reactive windowed-mode state of the open session (jixoai/keel#681):
   * updated on every engine notification so the sentinel rows know whether
   * older/newer pages exist. Null when no session is open. */
  readonly windowState = signal<WindowState | null>(null);
  private unsubscribeEngine: (() => void) | null = null;
  private unsubscribeStream: (() => void) | null = null;
  private openToken = 0;
  /** The decisions read generation: a late answer for a previous session must
   * not draw a card into the current one. */
  private decisionSyncToken = 0;
  /** The open session's parked-window journal poll. A blocking approval opens
   * while the run is inside a tool call, so nothing else re-reads the journal
   * until the tool settles; this timer is what draws the card in time. */
  private decisionPollTimer: number | undefined;
  private decisionPollSession: string | null = null;
  /** True while the poll's journal read is awaited. `applyDecision` notifies
   * the engine, which re-enters `syncDecisionPoll`; without this flag that
   * re-entry starts a second chain and the session is read twice per tick. */
  private decisionPollInFlight = false;
  /** Bumped on every stop (settle, close, switch). A tick captured under an
   * older generation must not reschedule, so a reopened session never inherits
   * the previous opening's chain. */
  private decisionPollGeneration = 0;
  /** Journal rows already applied to the engine, keyed by decision id. The
   * value is `status:seq`, so a terminal transition still applies while a
   * repeated open row does not re-render every poll tick. */
  private appliedDecisions = new Map<string, string>();
  /** The newest journal seq applied per decision. A slow journal read can
   * answer an older row after a newer stream frame; applying it would roll a
   * paused/answered card back to an armed one. Snapshots are replacement state
   * and reset this map. */
  private decisionSeqs = new Map<string, number>();
  /** The active session's decision stream (change keel-decision-live-client).
   * `decisionStreamToken` fences callbacks from a previous opening; the live
   * flag says whether the push path currently replaces the parked-window poll. */
  private decisionStreamStop: (() => void) | null = null;
  private decisionStreamToken = 0;
  private decisionStreamSession: string | null = null;
  private decisionStreamState: DecisionStreamState = "closed";
  private noticeTimer: number | undefined;
  private refreshTimer: number | undefined;
  private answered = new Set<string>();
  /** Per-session selections, kept while the session list lives in memory. */
  private sessionSelections = new Map<string, ModelSelection>();
  /** Per-session scroll memory (C4): intent plus the offset it was seen at. */
  private scrollStates = new Map<string, ScrollState>();
  /** The turn whose failure the reader closed (C6): dismissal hides the banner
   * for the open session view; re-opening the session shows the failure again,
   * because the turn is still the session's newest state. */
  private dismissedTurnError: string | null = null;
  /** Decisions already announced (C13): a reconnect replay must not re-notify. */
  private notifiedDecisions = new Set<string>();
  /** Set as soon as the user navigates by hand, so the boot route read never
   * overrides an explicit move. */
  private routeTouched = false;
  /** True once the host answered as the web page host (route plumbing on). */
  private routePlumbed = false;
  /** The page's route as the web host answered it (`keel.route`), read once and
   * shared by the route boot and the dev-launch read. `null` = not the web page
   * host (TUI, desktop, tests), where the route stays in-app. */
  private pageRouteRequest: Promise<{ path: string; search: string } | null> | null = null;
  /** A development launch (`?fixture=1` / `host.params.fixture`): the one way
   * the fixture transport is used. */
  private dev = false;
  /** The W12 slot fixture plugin is requested (`?plugins=1` /
   * `host.params.plugins`): only the slot tests and the browser evidence ask
   * for it; the default fixture stays the product-shaped sample. */
  private pluginFixtures = false;
  /** The OAR external-run sample is requested (`?oar=1` / `host.params.oar`):
   * one external session, its records and its projection. Same rule — the
   * default sample stays unchanged. */
  private oarFixtures = false;
  /** `?fixture=1&stress=N`: the long-list sample (development transport only). */
  private stressMessages = 0;
  /** `?fixture=1&headings=1`: one session whose tail is a Markdown h1, so the
   * transcript's largest line box (34px) is exercised — the top veil's height
   * bound (issue #124 P2). Development transport only. */
  private headingFixtures = false;
  /** `?fixture=1&longTitles=1`: sessions whose derived titles sit at the
   * server's 60-rune limit, so the command palette's one-line row is exercised
   * against the real title shape (issue #186). Development transport only. */
  private longTitleFixtures = false;
  /** Add-flow test/evidence knobs for the development fixture: a delayed
   * credential write and one chosen settings save that answers 409. They do not
   * exist in a product launch (the fixture is only constructed in a dev
   * launch). */
  private fixtureCredentialDelayMs = 0;
  private fixtureSettingsFailAt: number | undefined;
  /** Start the fixture tenant on a document with no default selection
   * (`fixtureNoSelection`): the fresh-deployment bootstrap path (issue #55). */
  private fixtureNoSelection = false;
  /** `?emptyProviders=1` / `fixtureEmptyProviders`: the settings page's
   * no-provider empty face (evidence/tests only). */
  private fixtureEmptyProviders = false;
  /** Fail the fixture's registry reads while the settings document answers
   * (`fixtureRegistryUnavailable`): cards render with no resolved row. */
  private fixtureRegistryUnavailable = false;
  /** Add a selectable realtime model for the cross-surface confirmation test. */
  private fixtureSurfaceSwitchModel = false;
  /** Fail the plugin inventory read (`fixturePluginsFailStatus`): 503 is
   * retryable, 403 is permission. Evidence/tests only. */
  private fixturePluginsFailStatus: number | undefined;
  /** Start the fixture document with an incomplete provider
   * (`fixtureIncompleteProvider`): its models are complete, it is not. */
  private fixtureIncompleteProvider = false;
  /** Start the fixture with an api-key provider that declares no env/ref
   * (`fixtureMissingCredentialSource`): the server's incomplete shape. */
  private fixtureMissingCredentialSource = false;
  /** Delay the fixture's countdown write (`fixtureDecisionDelayMs`): lets a
   * test observe the in-flight adjustment and the self-healing retry. */
  private fixtureDecisionDelayMs = 0;
  /** Evidence-only: force the audit read face without leaving the real App
   * shell (`?fixture=1&recordsState=error`). */
  private fixtureRecordsState: "loading" | "empty" | "error" | "forbidden" | "unavailable" | undefined;
  private fixtureNavigationDelayMs = 0;
  private fixtureNavigationFailOnce = false;
  private fixtureNavigationPermissions: Array<"session.read" | "project.read" | "project.manage" | "session.pin"> | undefined;
  /** The web page's query as read for the dev launch (`?fixture=1`). */
  private devSearch = "";
  private devRequest: Promise<boolean> | null = null;

  constructor() {
    void this.detect();
    void this.initRoute();
  }

  /** The page's route from the web host, read once: `keel.info` gates it so
   * only the real web host (which answers both) takes part — native hosts and
   * test hosts keep their routes fully in-app. */
  private pageRoute(): Promise<{ path: string; search: string } | null> {
    this.pageRouteRequest ??= this.readPageRoute();
    return this.pageRouteRequest;
  }

  private async readPageRoute(): Promise<{ path: string; search: string } | null> {
    try {
      const info = await host.call<{ origin?: string }>("keel.info", {}, { timeout: 1200 });
      if (typeof info?.origin !== "string" || !info.origin) return null;
    } catch {
      return null;
    }
    try {
      const answer = await host.call<{ path?: string; search?: string }>("keel.route", {}, { timeout: 1200 });
      return {
        path: typeof answer?.path === "string" ? answer.path : "/",
        search: typeof answer?.search === "string" ? answer.search : "",
      };
    } catch {
      return null;
    }
  }

  /** Did this launch ask for the development transport? The embedding app says
   * so in its launch parameters (`host.params.fixture === true` — the TUI host
   * and the tests); the web page says so in its own query string
   * (`?fixture=1`). Nothing else turns it on. */
  private devLaunch(): Promise<boolean> {
    this.devRequest ??= this.readDevLaunch();
    return this.devRequest;
  }

  private async readDevLaunch(): Promise<boolean> {
    if (host.params?.fixture === true) {
      this.dev = true;
      this.pluginFixtures = host.params?.plugins === true;
      this.oarFixtures = host.params?.oar === true;
      const stress = Number(host.params?.stress ?? 0);
      this.stressMessages = Number.isFinite(stress) && stress > 0 ? Math.floor(stress) : 0;
      this.headingFixtures = host.params?.headings === true;
      this.longTitleFixtures = host.params?.longTitles === true;
      const credentialDelay = Number(host.params?.fixtureCredentialDelayMs ?? 0);
      this.fixtureCredentialDelayMs =
        Number.isFinite(credentialDelay) && credentialDelay > 0 ? Math.floor(credentialDelay) : 0;
      const saveFailAt = Number(host.params?.fixtureFailSettingsSaveNumber ?? Number.NaN);
      this.fixtureSettingsFailAt =
        Number.isFinite(saveFailAt) && saveFailAt >= 1 ? Math.floor(saveFailAt) : undefined;
      this.fixtureNoSelection = host.params?.fixtureNoSelection === true;
      this.fixtureEmptyProviders = host.params?.fixtureEmptyProviders === true;
      this.fixtureRegistryUnavailable = host.params?.fixtureRegistryUnavailable === true;
      this.fixtureSurfaceSwitchModel = host.params?.fixtureSurfaceSwitchModel === true;
      this.fixturePluginsFailStatus = Number(host.params?.fixturePluginsFailStatus ?? Number.NaN);
      this.fixtureIncompleteProvider = host.params?.fixtureIncompleteProvider === true;
      this.fixtureMissingCredentialSource = host.params?.fixtureMissingCredentialSource === true;
      this.fixtureDecisionDelayMs = Math.max(0, Number(host.params?.fixtureDecisionDelayMs ?? 0) || 0);
      const recordsFace = host.params?.recordsState;
      this.fixtureRecordsState =
        recordsFace === "loading" || recordsFace === "empty" || recordsFace === "error" || recordsFace === "forbidden" || recordsFace === "unavailable"
          ? recordsFace
          : undefined;
      this.fixtureNavigationDelayMs = Math.max(0, Number(host.params?.fixtureNavigationDelayMs ?? 0) || 0);
      this.fixtureNavigationFailOnce = host.params?.fixtureNavigationFailOnce === true;
      const denied = host.params?.fixtureNavigationDeniedPermissions;
      this.fixtureNavigationPermissions = Array.isArray(denied) && denied.every((key) => typeof key === "string")
        ? denied as Array<"session.read" | "project.read" | "project.manage" | "session.pin">
        : undefined;
      return true;
    }
    const page = await this.pageRoute();
    const locationSearch = (globalThis as typeof globalThis & { location?: { search?: string } }).location?.search;
    this.devSearch = locationSearch || page?.search || "";
    const params = new URLSearchParams(this.devSearch);
    this.dev = params.get("fixture") === "1";
    this.pluginFixtures = params.get("plugins") === "1";
    this.oarFixtures = params.get("oar") === "1";
    const stress = Number(params.get("stress") ?? 0);
    this.stressMessages = Number.isFinite(stress) && stress > 0 ? Math.floor(stress) : 0;
    this.headingFixtures = params.get("headings") === "1";
    this.longTitleFixtures = params.get("longTitles") === "1";
    const credentialDelay = Number(params.get("fixtureCredentialDelayMs") ?? 0);
    this.fixtureCredentialDelayMs =
      Number.isFinite(credentialDelay) && credentialDelay > 0 ? Math.floor(credentialDelay) : 0;
    const saveFailAt = Number(params.get("fixtureFailSettingsSaveNumber") ?? Number.NaN);
    this.fixtureSettingsFailAt =
      Number.isFinite(saveFailAt) && saveFailAt >= 1 ? Math.floor(saveFailAt) : undefined;
    this.fixtureNoSelection = params.get("fixtureNoSelection") === "1";
    this.fixtureEmptyProviders = params.get("emptyProviders") === "1";
    this.fixtureRegistryUnavailable = params.get("fixtureRegistryUnavailable") === "1";
    this.fixtureSurfaceSwitchModel = params.get("fixtureSurfaceSwitchModel") === "1";
    const pluginsFailStatus = Number(params.get("fixturePluginsFailStatus") ?? Number.NaN);
    this.fixturePluginsFailStatus =
      Number.isFinite(pluginsFailStatus) && pluginsFailStatus >= 400 ? Math.floor(pluginsFailStatus) : undefined;
    this.fixtureIncompleteProvider = params.get("fixtureIncompleteProvider") === "1";
    this.fixtureMissingCredentialSource = params.get("fixtureMissingCredentialSource") === "1";
    this.fixtureDecisionDelayMs = Math.max(0, Number(params.get("fixtureDecisionDelayMs") ?? 0) || 0);
    const recordsFace = params.get("recordsState");
    this.fixtureRecordsState =
      recordsFace === "loading" || recordsFace === "empty" || recordsFace === "error" || recordsFace === "forbidden" || recordsFace === "unavailable"
        ? recordsFace
        : undefined;
    this.fixtureNavigationDelayMs = Math.max(0, Number(params.get("delay") ?? 0) || 0);
    this.fixtureNavigationFailOnce = params.get("fail") === "navigation";
    const permissionMode = params.get("permission");
    this.fixtureNavigationPermissions = permissionMode === "project-denied"
      ? ["project.read", "project.manage"]
      : permissionMode === "session-denied"
        ? ["session.read", "project.read", "project.manage", "session.pin"]
        : undefined;
    return this.dev;
  }

  /** A development launch switch (`?fixture=1` and friends): a TUI host and
   * the tests pass launch parameters; a browser page passes a query string.
   * Evidence/QA only — no product path reads these flags. */
  private devFlag(name: string): boolean {
    if (host.params?.[name] === true) return true;
    return new URLSearchParams(this.devSearch).get(name) === "1";
  }

  private async detect() {
    const token = ++this.detectToken;
    this.sessionsLoading.set(true);
    this.authError.set(null);
    this.authDenied.set(false);
    this.authNotice.set(null);
    this.authRetryAfter.set(null);
    // A logout that never reached the server left the local entry enabled
    // there; its retry state survives a browser reload (change keel-local-admin).
    this.localLogoutPending.set(await hydrateLocalLogoutPending());
    // The native shell has no logout/switch-account control (issue #189), so a
    // pending opt-out from an older build is stale: it must not suppress the
    // local-administrator entry, and there is no browser logout to retry.
    if (this.nativeShell()) {
      this.localLogoutPending.set(false);
      rememberLocalLogoutPending(false);
    }
    // Development only: the scripted transport stands in for a live service.
    // The product never reaches this branch — it is asked for at launch.
    if (await this.devLaunch()) {
      if (token !== this.detectToken) return;
      if (!this.fixture) {
        this.fixture = new FixtureClient(
          undefined,
          this.pluginFixtures,
          this.oarFixtures,
          this.stressMessages,
          {
            credentialDelayMs: this.fixtureCredentialDelayMs,
            settingsFailAt: this.fixtureSettingsFailAt,
            noDefaultSelection: this.fixtureNoSelection,
            emptyProviders: this.fixtureEmptyProviders,
            registryUnavailable: this.fixtureRegistryUnavailable,
            surfaceSwitchModel: this.fixtureSurfaceSwitchModel,
            ...(this.fixturePluginsFailStatus ? { pluginsFailStatus: this.fixturePluginsFailStatus } : {}),
            incompleteProvider: this.fixtureIncompleteProvider,
            missingCredentialSource: this.fixtureMissingCredentialSource,
            decisionDelayMs: this.fixtureDecisionDelayMs,
          },
          this.headingFixtures,
          this.longTitleFixtures,
          {
            navigationDelayMs: this.fixtureNavigationDelayMs,
            navigationFailOnce: this.fixtureNavigationFailOnce,
            ...(this.fixtureNavigationPermissions ? { deniedPermissions: this.fixtureNavigationPermissions } : {}),
            ...(this.fixtureRecordsState ? { recordsState: this.fixtureRecordsState } : {}),
          },
        );
      }
      this.http = null;
      this.client = this.fixture;
      resetPermissions();
      // The fixture also answers whoami, so the identity chapters, `can()` and
      // the ledger's signatory line are exercised on the development transport
      // exactly as they are against a live deployment. Nothing here is product
      // state: a product launch never reaches this branch.
      const me = await this.fixture.whoami().catch(() => null);
      if (me) {
        // `?denyModelRead=1` (fixture only) strips the key so the permission
        // face can be screenshotted inside the real app shell; the identity
        // stays the tenant's own account. The device/sandbox keys follow the
        // same rule (`denyDeviceRead`, `denySandboxRead`, `denySandboxManage`).
        const permissions = { ...me.permissions };
        if (this.devFlag("denyModelRead")) delete permissions["model.read"];
        if (this.devFlag("denyDeviceRead")) delete permissions["device.read"];
        if (this.devFlag("denySandboxRead")) delete permissions["sandbox.read"];
        if (this.devFlag("denySandboxManage")) delete permissions["sandbox.manage"];
        this.identity.set(me);
        setEffectivePermissions(permissions, me.isSuperAdmin);
      } else {
        this.identity.set(null);
      }
      this.auth.set("ok");
      this.mode.set("http");
      // The fixture answers the same discovery document shape a live server
      // does, so capability-gated UI is exercised (and can honestly say what
      // this development transport can do).
      setDeploymentCapabilities(await this.fixture.capabilities().catch(() => null));
      await this.refreshSessions();
      return;
    }
    if (!this.probeClient) await hydrateSessionToken();
    const http = this.probeClient ?? new KeelHttp(apiBase());
    this.installUnauthorized(http);
    this.http = http;
    this.client = http;
    if (this.localLogoutPending()) {
      // The previous logout failed: retry the server-side opt-out before any
      // probe may map an ambient local admin back into the app. A repeated
      // failure keeps the flag and suppresses the automatic claim below.
      try {
        await http.logout();
        if (token !== this.detectToken) return;
        this.localLogoutPending.set(false);
        rememberLocalLogoutPending(false);
      } catch {
        if (token !== this.detectToken) return;
      }
    }
    let session: AuthSessionView | null = null;
    try {
      // The session document is the one public read that says both "is there a
      // live service?" and "is this browser logged in / does the deployment
      // still need bootstrap?". A 401 from /v1/capabilities could not tell the
      // third state apart from an outage.
      session = await http.authSession();
    } catch (error) {
      if (token !== this.detectToken) return;
      // A stale/invalid bearer is not an outage: the server answered, and the
      // login form is the way forward.
      if (error instanceof KeelApiError && error.status === 401) {
        // Drop the stale bearer and re-probe anonymously once. In a local
        // deployment the server's entry state decides: the built-in local
        // administrator when the entry is enabled (an expired local session is
        // refreshed), or the gate after an explicit switch. The stale token
        // must never pin the local desktop at a credential form.
        http.clearAuth();
        try {
          session = await http.authSession();
        } catch {
          session = null;
        }
        if (token !== this.detectToken) return;
        if (!session) {
          this.mode.set("http");
          this.auth.set("required");
          this.authNotice.set(t("auth.notice.sessionExpired"));
          this.sessionsLoading.set(false);
          setDeploymentCapabilities(null);
          return;
        }
        if (!session.authenticated) {
          this.mode.set("http");
          this.localMode.set(session.mode === "local-only" || session.mode === "off");
          this.localEntryAvailable.set(session.localEntryAvailable === true);
          this.auth.set("required");
          this.authNotice.set(t("auth.notice.sessionExpired"));
          this.sessionsLoading.set(false);
          setDeploymentCapabilities(null);
          this.identity.set(null);
          this.localAdmin.set(false);
          resetPermissions();
          // No return: the common branch below lets the native shell re-enter
          // as the local administrator instead of stopping at a gate it must
          // never render.
        }
      } else {
        // An honest offline face: the transport stays a real one (its calls fail
        // with the network's own reason) and the reason stands with a retry.
        this.mode.set("offline");
        this.auth.set("unknown");
        this.identity.set(null);
        resetPermissions();
        setDeploymentCapabilities(null);
        this.sessionsError.set(`无法连接 Keel 服务：${errorMessageOf(error)}。确认服务已启动后重试。`);
        this.sessionsLoading.set(false);
        return;
      }
    }
    if (!session) return;
    this.mode.set("http");
    this.sessionsError.set(null);
    this.localMode.set(session.mode === "local-only" || session.mode === "off");
    this.localEntryAvailable.set(session.localEntryAvailable === true);
    if (session.authenticated) {
      // Native shell: the OS user is the local administrator. A leftover
      // password-account bearer (from an older build, or from the same browser
      // profile) is replaced by the local-admin entry rather than entered with;
      // the server revokes the previous session when the entry is claimed
      // (issue #189, POST /v1/auth/local-session). A native session that is
      // already the local admin with a session row enters as-is.
      if (
        this.nativeShell() &&
        this.localEntryAvailable() &&
        !(session.localAdmin === true && session.sessionId)
      ) {
        await this.claimNativeAdmin(http, token);
        return;
      }
      // Local mode, ambient local admin (no session row yet): claim the real
      // local-admin session before entering, so the identity is auditable,
      // revocable and carries a session id (change keel-local-admin). A failed
      // claim leaves the ambient identity usable, which is the pre-change
      // behavior — never a gate the local owner cannot pass.
      if (session.localAdmin && !session.sessionId && this.localEntryAvailable() && !this.localLogoutPending()) {
        try {
          const claimed = await http.localSession();
          if (token !== this.detectToken) return;
          await this.finishSignIn(http, claimed, token);
          return;
        } catch (error) {
          if (token !== this.detectToken) return;
          console.warn(`[keel] local administrator session unavailable: ${errorMessageOf(error)}`);
        }
      }
      await this.finishSignIn(http, session, token);
      return;
    }
    if (token !== this.detectToken) return;
    this.sessionsLoading.set(false);
    setDeploymentCapabilities(null);
    this.identity.set(null);
    this.localAdmin.set(false);
    resetPermissions();
    // Native shell with no session (a first launch, an expired local session,
    // or a stale opt-out): enter as the local administrator. This is the
    // explicit local-session entry the Web gate offers, applied automatically
    // because the OS user already owns the machine. There is no login form to
    // show; a failure lands on the native retry face (auth stays `required`).
    if (this.nativeShell() && this.localEntryAvailable()) {
      this.localLogoutPending.set(false);
      rememberLocalLogoutPending(false);
      await this.claimNativeAdmin(http, token);
      return;
    }
    if (session.bootstrapRequired) {
      this.auth.set("bootstrap");
      return;
    }
    this.auth.set("required");
  }

  /** Claim the built-in local administrator's real session and enter, for the
   * native shell (issue #189). The Web login gate keeps its explicit
   * "以本机管理员继续" action and is not affected. A failure records a native
   * retry sentence; the caller returns without rendering a credential form. */
  private async claimNativeAdmin(http: KeelHttp, token: number): Promise<void> {
    try {
      const claimed = await http.localSession();
      if (token !== this.detectToken) return;
      await this.finishSignIn(http, claimed, token);
    } catch (error) {
      if (token !== this.detectToken) return;
      console.warn(`[keel] native local administrator session unavailable: ${errorMessageOf(error)}`);
      this.mode.set("http");
      this.sessionsLoading.set(false);
      setDeploymentCapabilities(null);
      this.identity.set(null);
      this.localAdmin.set(false);
      resetPermissions();
      this.auth.set("required");
      this.authError.set(t("auth.error.localAdminFailed", { message: errorMessageOf(error) }));
    }
  }

  /** Record the session as the app's identity while whoami is still loading
   * (and behind the must-change gate). Permissions stay empty until whoami
   * answers; the gate is fail-closed. */
  private setSessionIdentity(session: AuthSessionView) {
    this.identity.set({
      tenantId: session.tenantId ?? "",
      accountId: session.accountId ?? "",
      username: session.username,
      displayName: session.displayName,
      kind: "human",
      disabled: false,
      isSuperAdmin: session.isSuperAdmin,
      botId: session.botId,
      permissions: {},
    });
  }

  /** A successful login/password answer: route the must-change gate, or load
   * the app (capabilities, whoami, the first session list). */
  private async finishSignIn(http: KeelHttp, session: AuthSessionView, token?: number) {
    if (token !== undefined && token !== this.detectToken) return;
    // A new session begins here. Bumping the store epoch makes every 401 from
    // the previous session (or from a client the store has since replaced)
    // stale, so it cannot clear what this sign-in opens.
    this.sessionEpoch += 1;
    // Any session-list read the previous session still holds is not this
    // session's first read: its answer (or 401) belongs to the ended account.
    // Drop it before the refreshSessions() below so B's read is a fresh
    // request instead of a coalesced A read. A read already started in the new
    // epoch is left alone.
    if (this.sessionsLoadEpoch !== this.sessionEpoch) {
      this.sessionsToken += 1;
      this.sessionsLoad = null;
      this.sessionsTrailing = false;
    }
    this.http = http;
    this.client = http;
    this.mode.set("http");
    this.sessionsError.set(null);
    this.authError.set(null);
    this.authDenied.set(false);
    this.authRetryAfter.set(null);
    this.localMode.set(session.mode === "local-only" || session.mode === "off");
    this.localAdmin.set(session.localAdmin === true);
    if (session.localEntryAvailable !== undefined) {
      this.localEntryAvailable.set(session.localEntryAvailable);
    }
    this.setSessionIdentity(session);
    if (session.mustChangePassword) {
      this.auth.set("must-change");
      this.sessionsLoading.set(false);
      resetPermissions();
      return;
    }
    this.authNotice.set(null);
    this.auth.set("ok");
    this.sessionsLoading.set(true);
    // The boot probe stopped at the login gate, so it never read
    // /v1/capabilities (401). Read it now, before the auth gate succeeds and
    // re-renders: an app-bearing tool result already in a session must mount
    // its View without a full page reload. A failed read keeps the previous
    // (fail-closed) snapshot and is recorded — it never pretends.
    const capabilities = await refreshDeploymentCapabilities(http);
    if (token !== undefined && token !== this.detectToken) return;
    if (!capabilities.ok) {
      console.warn(`[keel] deployment capabilities unavailable after login: ${capabilities.error}`);
      this.flash({ tone: "warn", text: "登录成功，但未能读取服务能力，交互界面暂以文本显示。" });
    }
    await this.loadIdentity();
    if (this.auth() !== "ok") return; // whoami said the session had ended
    if (token !== undefined && token !== this.detectToken) return;
    await this.refreshSessions();
  }

  /** Read whoami and record the effective permissions `can()` reads. A failed
   * read clears them (fail closed: no action is offered from a guess). */
  async loadIdentity(): Promise<void> {
    const http = this.http;
    if (!http) return;
    // This read owns a generation: logout/401 bumps it, so a whoami that
    // resolves afterwards cannot repopulate the previous account's identity
    // and permissions (or restart its stream).
    const token = ++this.identityReadToken;
    try {
      const me = await http.whoami();
      if (token !== this.identityReadToken) return;
      this.identity.set(me);
      setEffectivePermissions(me.permissions, me.isSuperAdmin);
    } catch (error) {
      if (token !== this.identityReadToken) return;
      this.identity.set(null);
      resetPermissions();
      if (!(error instanceof KeelApiError && error.status === 401)) {
        console.warn(`[keel] whoami unavailable: ${errorMessageOf(error)}`);
      }
    } finally {
      if (token === this.identityReadToken) {
        // whoami is the authoritative `app.read` answer: the stream starts once
        // it is held and stops if it was revoked (the stream's own flush calls
        // this too, through the same hook). A stale answer must not restart the
        // stream of an ended session.
        this.identityStreamStarter?.();
      }
    }
  }

  /** Exchange username+password for the server session (login gate). */
  async login(username: string, password: string): Promise<boolean> {
    const http = this.http ?? new KeelHttp(apiBase());
    this.installUnauthorized(http);
    this.http = http;
    this.client = http;
    this.authError.set(null);
    this.authDenied.set(false);
    this.authNotice.set(null);
    this.authRetryAfter.set(null);
    try {
      const session = await http.login(username.trim(), password);
      await this.finishSignIn(http, session);
      this.localLogoutPending.set(false);
      rememberLocalLogoutPending(false);
      return true;
    } catch (error) {
      this.authError.set(loginErrorOf(error));
      this.authDenied.set(error instanceof KeelApiError && error.status === 403);
      if (error instanceof KeelApiError) {
        if (error.status === 429) this.authRetryAfter.set(error.retryAfterSeconds ?? null);
        if (error.code === "bootstrap_required") this.auth.set("bootstrap");
      }
      return false;
    }
  }

  /** Redeem the one-time setup token and open the first super admin. The
   * password chosen here is final, so the immediate login lands in the app
   * (`auth=ok`); only a CLI/admin reset produces a must-change account. */
  async bootstrap(token: string, username: string, password: string, displayName?: string): Promise<boolean> {
    const http = this.http ?? new KeelHttp(apiBase());
    this.installUnauthorized(http);
    this.http = http;
    this.client = http;
    this.authError.set(null);
    this.authDenied.set(false);
    this.authNotice.set(null);
    this.authRetryAfter.set(null);
    try {
      await http.bootstrap(token.trim(), username.trim(), password, displayName);
    } catch (error) {
      this.authError.set(bootstrapErrorOf(error));
      this.authDenied.set(error instanceof KeelApiError && error.status === 403);
      if (error instanceof KeelApiError && error.code === "bootstrap_complete") this.auth.set("required");
      return false;
    }
    const signedIn = await this.login(username, password);
    if (!signedIn) {
      this.auth.set("required");
      this.authNotice.set("管理员已创建，但自动登录没有成功。请用刚设置的密码登录。");
      return true;
    }
    return true;
  }

  /** The must-change gate's one write. The server revokes the old session and
   * answers a fresh one, so the gate opens on the same response. A failure
   * leaves the stage at must-change: the way forward is a new password. */
  async changePassword(currentPassword: string, newPassword: string): Promise<boolean> {
    const http = this.http;
    if (!http) {
      this.authError.set(t("auth.error.offline"));
      return false;
    }
    this.authError.set(null);
    this.authDenied.set(false);
    this.authRetryAfter.set(null);
    try {
      const session = await http.changePassword(currentPassword, newPassword);
      await this.finishSignIn(http, session);
      this.flash({ tone: "success", text: "密码已更新。" });
      return true;
    } catch (error) {
      this.authError.set(passwordChangeErrorOf(error));
      this.authDenied.set(error instanceof KeelApiError && error.status === 403);
      if (error instanceof KeelApiError && error.status === 429) {
        this.authRetryAfter.set(error.retryAfterSeconds ?? null);
      }
      return false;
    }
  }

  /** Mint the local desktop's administrator session and enter (change
   * keel-local-admin). This is the explicit "continue as local administrator"
   * action of the login gate; it exists only where the server advertises
   * `localEntryAvailable`. */
  async enterLocalAdmin(): Promise<boolean> {
    const http = this.http ?? new KeelHttp(apiBase());
    this.installUnauthorized(http);
    this.http = http;
    this.client = http;
    this.authError.set(null);
    this.authDenied.set(false);
    this.authNotice.set(null);
    this.authRetryAfter.set(null);
    try {
      const session = await http.localSession();
      await this.finishSignIn(http, session);
      this.localLogoutPending.set(false);
      rememberLocalLogoutPending(false);
      return true;
    } catch (error) {
      this.authError.set(loginErrorOf(error));
      this.authDenied.set(error instanceof KeelApiError && error.status === 403);
      return false;
    }
  }

  /** Clear the server session and every local trace of it. The server owns the
   * cookies; the local state is cleared only after the request confirms. In
   * local mode the server also ends the local administrator entry, so a reload
   * shows the gate with the explicit local entry instead of silently
   * re-claiming the local admin. A failed request keeps the session (the
   * server still has it) and records a pending opt-out for the next boot.
   * Returns whether the server confirmed the logout. */
  async logout(): Promise<boolean> {
    const http = this.http;
    if (!http) {
      // Without a transport the server cannot confirm anything; never claim a
      // successful logout or close the local state on a request that was not
      // sent.
      this.authNotice.set(null);
      this.authError.set(t("auth.error.logoutOffline"));
      return false;
    }
    try {
      await http.logout();
    } catch (error) {
      this.localLogoutPending.set(true);
      rememberLocalLogoutPending(true);
      this.authNotice.set(null);
      this.authError.set(t("auth.error.logoutFailed", { message: errorMessageOf(error) }));
      return false;
    }
    this.localLogoutPending.set(false);
    rememberLocalLogoutPending(false);
    this.clearSessionState();
    this.authError.set(null);
    this.auth.set("required");
    this.authNotice.set(t("auth.notice.signedOut"));
    return true;
  }

  /** Drop everything scoped to the signed-in account, so a login page never
   * shows the previous account's rows behind it. */
  private clearSessionState() {
    this.clearPendingCommands();
    this.identityStreamCloser?.();
    this.closeStream();
    // The permission answer ends with the session, before any chapter clearer
    // runs. A clearer that bumps a read generation (BotAccessStore.clearSession)
    // wakes a mounted page's synchronous effect; if the ending account's answer
    // were still loaded, that effect would mark the new generation as already
    // requested with the old doors, and the next sign-in holding the same doors
    // would skip its reads and draw a false empty (issue #368 P1). Pending here
    // makes the wake-up request nothing.
    resetPermissions();
    // Every chapter that keeps rows, drafts or read tokens across a session
    // drops them here. The stream closer above bumps its own session, so a
    // flush already in flight cannot write into these cleared stores.
    for (const clear of this.sessionClearers) {
      try {
        clear();
      } catch {
        // A chapter's teardown must not stop the rest of the logout.
      }
    }
    resetFileTickets();
    this.sessions.set([]);
    this.enrichedSeq.clear();
    this.sessionsLoaded.set(false);
    this.activeId.set(null);
    this.conversation.set(null);
    this.identity.set(null);
    this.localAdmin.set(false);
    this.sessionsError.set(null);
    this.decisionDeadlines.set({});
    this.decisionAdjusting.set({});
    this.decisionConflicts.set({});
    this.sessionsLoading.set(false);
    this.sessionsLoad = null;
    this.sessionsTrailing = false;
    this.sessionsLoadEpoch = 0;
    this.sessionsToken += 1;
    this.identityReadToken += 1;
    this.pluginsToken += 1;
    this.sessionEpoch += 1;
    // The in-flight plugin read belongs to the ended session: its stale answer
    // will not clear the loading face (its finally is token-guarded), so the
    // teardown must. Otherwise the next account's loadPlugins early-returns on
    // pluginsLoading and the plugin page stays loading forever.
    this.pluginsLoading.set(false);
    this.resetSettingsState();
    this.http?.clearAuth();
  }

  /** Any 401 from a real endpoint is the session ending (expired, revoked,
   * disabled). The app returns to the login gate with a reason instead of
   * leaving a blank list behind. */
  private installUnauthorized(http: KeelHttp) {
    // The epoch is the store's, not this client's: a transport swap installs a
    // new client while the old one's handler (and requests) may still be live.
    http.setSessionEpoch(() => this.sessionEpoch);
    // A credential exchange advances the epoch before the new bearer is
    // installed (http.ts `beginSignIn`), so an old request's 401 that lands
    // while login()/changePassword() is still in flight cannot match the live
    // epoch. Trade-off: a failed credential exchange has already moved the
    // epoch, so stale 401s during that attempt are ignored — the form owns the
    // answer then, and the previous bearer was dropped when it began.
    http.setSignInStart(() => {
      this.sessionEpoch += 1;
    });
    http.onUnauthorized((error, _path, epoch) => {
      if (error.status !== 401) return;
      // A 401 belongs to the session the rejected request was sent under. The
      // transport already drops a request whose epoch moved on; this second
      // check covers a handler wired before the current login (a replaced
      // client's closure) so it cannot clear the session that login opened.
      if (epoch !== this.sessionEpoch) return;
      if (this.auth() === "unknown") return; // the boot probe owns that answer
      this.clearSessionState();
      this.auth.set("required");
      this.authNotice.set(t("auth.notice.sessionExpired"));
    });
  }

  /**
   * Probe the server again (the settings page's "重试连接", the list's 重试).
   * The answer decides where we land: a live server, the login gate, or the
   * offline face — never a silently fabricated one.
   */
  async reconnect() {
    if (this.mode() === "checking") return;
    this.closeStream();
    this.activeId.set(null);
    this.conversation.set(null);
    this.mode.set("checking");
    this.resetSettingsState();
    await this.detect();
  }

  // ---- route --------------------------------------------------------------

  /**
   * Read the route once at boot: a web page served at `/settings` (the SPA
   * fallback), `/plugins` or `/kit` (dev) starts there; every other host starts
   * on the workspace. The read is the host's (`keel.route` in host.js), because
   * the app's JS sandbox has no `location` of its own — `pageRoute` gates it on
   * `keel.info`, so only the real web host takes part.
   */
  private async initRoute() {
    const [page] = await Promise.all([this.pageRoute(), this.devLaunch()]);
    if (!page) return;
    this.routePlumbed = true;
    if (!this.routeTouched) this.applyRoute(page.path, page.search);
    try {
      // Browser back/forward: the URL is authoritative again.
      host.on<{ path?: string; search?: string }>("keel.route", (payload) => {
        const next = typeof payload?.path === "string" ? payload.path : "";
        const search = typeof payload?.search === "string" ? payload.search : "";
        this.applyRoute(next, search);
      });
    } catch {
      /* a host without events is fine: routes stay in-app */
    }
  }

  /** Land on a path: the chapter and its parameters move together, so a deep
   * link and the back button cannot leave a chapter showing another object. */
  private applyRoute(path: string, search = "") {
    const state = resolveRoute(path, this.dev);
    if (state.route === "workspace" && (path === "/bots" || path.startsWith("/bots/"))) {
      this.requestWorkspaceRoster();
    }
    this.routeTouched = true;
    this.route.set(state.route);
    this.routeSection.set(state.section);
    this.routeObjectId.set(state.objectId);
    this.routeRunId.set(state.runId);
    this.routeBoardView.set(state.boardView);
    this.routeSearch.set(state.route === "board" ? search.replace(/^\?/, "") : "");
    this.routeSettingsSection.set(state.route === "settings" ? state.settingsSection : null);
  }

  /** Move to a route in-app and keep the page URL in step. The state is set
   * before the host call: a host without a URL (TUI, desktop, tests) still
   * navigates, it just does not change an address bar. */
  private go(state: RouteState, search = "") {
    this.routeTouched = true;
    this.route.set(state.route);
    this.routeSection.set(state.section);
    this.routeObjectId.set(state.objectId);
    this.routeRunId.set(state.runId);
    this.routeBoardView.set(state.boardView);
    this.routeSearch.set(state.route === "board" ? search.replace(/^\?/, "") : "");
    this.routeSettingsSection.set(state.route === "settings" ? state.settingsSection : null);
    this.navigate(`${routePath(state)}${search ? `?${search.replace(/^\?/, "")}` : ""}`);
  }

  /** Keep the page URL in step with the shell (`/settings`, `/plugins` and the
   * dev-only `/kit` are real routes; a host without a URL — TUI, desktop,
   * tests — just ignores it). */
  private navigate(path: string) {
    if (!this.routePlumbed) return;
    // Use NSH's own address API, not a raw host pushState. NSH pushes one
    // history entry per open sheet/modal and removes it with a `history.go`
    // step when the overlay closes. An entry written behind its back is one
    // of the entries that close pops, so a channel switch made from a
    // Select/sheet reverted as soon as the overlay closed (review P1-B).
    // `UrlScheme.setUrl` lets NSH fold the address into the overlay's closing
    // turn: the entry the sheet leaves takes the new address instead of being
    // gone back over.
    try {
      UrlScheme.setUrl(path, { history: "push" });
      return;
    } catch {
      /* an older runtime without the address API: fall back to the host */
    }
    void host.call("keel.navigate", { path }, { timeout: 1200 }).catch(() => {
      /* the route is still correct in-app */
    });
  }

  openSettings() {
    this.routeTouched = true;
    if (this.route() === "settings") return;
    this.go(
      routeState("settings", "accounts", null, null, "queue", this.settingsLandingSection()),
    );
  }

  /** The settings page reports the section it opened, so the workspace's
   * settings entry returns there (the URL still names the page). */
  rememberSettingsSection(sectionId: string) {
    if (this.settingsLandingSection() !== sectionId) this.settingsLandingSection.set(sectionId);
  }

  /** One settings section (`/settings/<section>`): each is its own address, so
   * a deep link and the back button land on the page they name. */
  openSettingsSection(sectionId: string) {
    if (this.route() === "settings" && this.routeSettingsSection() === sectionId) return;
    this.go(routeState("settings", "accounts", null, null, "queue", sectionId));
  }

  /** The settings home (`/settings`): the group/section navigation without an
   * open section. Unlike the workspace entry, it always moves to the home. */
  openSettingsHome() {
    this.routeTouched = true;
    if (this.route() === "settings" && this.routeSettingsSection() === null) return;
    this.go(routeState("settings"));
  }

  /** The plugin page (`/plugins`), the same route the settings page's
   * 「打开插件页」 enters: the address bar and the back button follow it, and a
   * `/plugins` deep link opens it. */
  openPlugins() {
    this.routeTouched = true;
    if (this.route() === "plugins") return;
    this.go(routeState("plugins"));
  }

  /** Back to the workspace; the open session is preserved (the store keeps it
   * across the shell swap). Works from every non-workspace route. */
  closeSettings() {
    this.routeTouched = true;
    if (this.route() === "workspace") return;
    this.go(routeState("workspace"));
  }

  // ---- the books chapters (change keel-bot-identity-access, A4.4a/A4.4b) ---

  /** Enter a chapter. Identity keeps whichever sub-page the reader was on; the
   * object chapters open their index (a deep link keeps its own object). */
  openChapter(route: "workspace" | "board" | "teams" | "identity" | "records") {
    const section: IdentitySection = route === "identity" ? this.routeSection() : "accounts";
    this.go(routeState(route, section, null));
  }

  /** The employee roster's own entries (settings, an account's employee list,
   * a notification without a Bot): Work + Bots mode, even when Projects was
   * the persisted mode. A generic 「返回工作」 keeps the reader's mode. */
  openRoster() {
    this.openChapter("workspace");
    this.requestWorkspaceRoster();
  }

  requestWorkspaceRoster() {
    this.workspaceRosterPending.set(true);
  }

  consumeWorkspaceRoster(): boolean {
    if (!this.workspaceRosterPending()) return false;
    this.workspaceRosterPending.set(false);
    return true;
  }

  /** A draft/panel face registers here so every `openSession` (Cmd+K, a deep
   * link, records, a run link) closes it before the conversation appears. */
  registerSessionEntryClearer(clear: () => void) {
    this.sessionEntryClearers.push(clear);
  }

  /** The board's own navigation: `view` picks the queue/sync/automation face,
   * `taskId` opens one task's thread, `search` carries the queue's filters. */
  openBoard(view: BoardView = "queue", taskId: string | null = null, search = "") {
    this.go(routeState("board", "accounts", taskId, null, view), search);
  }

  /** One task's thread (`/board/<id>`); the queue's filters stay in the URL. */
  openBoardTask(taskId: string) {
    const search = this.routeSearch();
    this.go(routeState("board", "accounts", taskId), search);
  }

  /** Back from a task to the queue, keeping the filters. */
  closeBoardTask() {
    if (this.route() !== "board") return;
    this.go(routeState("board"), this.routeSearch());
  }

  /** Replace only the queue's filters (the address bar follows). */
  setBoardSearch(search: string) {
    this.routeSearch.set(search.replace(/^\?/, ""));
    this.navigate(`/board${search ? `?${search.replace(/^\?/, "")}` : ""}`);
  }

  /** The retired board address: `/superagent*` is a 404 page, not a redirect. */
  openGone(objectId: string | null = null) {
    this.go(routeState("gone", "accounts", objectId));
  }

  /** One employee's detail inside Work's main pane (`/bots/<id>`). */
  openBot(botId: string) {
    this.go(routeState("workspace", "accounts", botId));
    this.requestWorkspaceRoster();
  }

  /** Collapse the employee detail back to the conversation face. */
  closeBot() {
    this.go(routeState("workspace"));
  }

  /** One TeamBot page (`/teams/<id>`). */
  openTeam(teamId: string) {
    this.go(routeState("teams", "accounts", teamId));
  }

  /** One team run (`/teams/<id>/runs/<captainSessionId>`). The run id is the
   * captain session's id: it is the only stable name the server gives a run. */
  openTeamRun(teamId: string, runId: string) {
    this.go(routeState("teams", "accounts", teamId, runId));
  }

  /** Back from a run to the team page. */
  closeTeamRun() {
    if (this.route() !== "teams") return;
    this.go(routeState("teams", "accounts", this.routeObjectId(), null));
  }

  /** Back from a TeamBot page to the team index. */
  closeTeam() {
    this.go(routeState("teams"));
  }

  /** 账号 / 权限组 — the identity index column's segmented control. */
  openIdentitySection(section: IdentitySection) {
    if (this.route() === "identity" && this.routeSection() === section && this.routeObjectId() === null) return;
    this.go(routeState("identity", section, null));
  }

  /** One account/group page (`/identity/<section>/<id>`). */
  openIdentityObject(section: IdentitySection, objectId: string) {
    this.go(routeState("identity", section, objectId));
  }

  /** Back from an object page to its index (the chapter stays). */
  closeIdentityObject() {
    this.go(routeState("identity", this.routeSection(), null));
  }

  /** One record (`/records/<id>`). */
  openRecord(objectId: string | null) {
    this.go(routeState("records", "accounts", objectId));
  }

  // ---- model settings -----------------------------------------------------

  /** `GET /v1/settings/models` alone (the effective document + its issues). */
  async loadModelsSettings() {
    if (this.settingsLoading()) return;
    this.settingsLoading.set(true);
    this.settingsError.set(null);
    try {
      this.settings.set(await this.client.modelsSettings());
    } catch (error) {
      this.settingsError.set(messageOf(error));
    } finally {
      this.settingsLoading.set(false);
    }
  }

  /** Whether a concrete transport is installed (the live HTTP client after
   * boot, or the development fixture). A harness that only sets projections
   * (the preview fixtures) has neither: background auto-loads must skip it
   * instead of firing requests that can never be answered. */
  hasLiveTransport(): boolean {
    return this.http !== null || this.fixture !== null;
  }

  /** One in-flight registry read shared by every caller: the composer dock
   * effect mounts once per Conversation surface (the preview canvas renders
   * dozens of cards at once), so without this every mount would fire its own
   * `providers` + `models` request. */
  private registryLoad: Promise<void> | null = null;

  /** `GET /v1/providers` + `GET /v1/models` — the resolved registry views. */
  async loadRegistry() {
    if (this.registryLoad) return this.registryLoad;
    this.registryLoad = this.loadRegistryOnce().finally(() => {
      this.registryLoad = null;
    });
    return this.registryLoad;
  }

  private async loadRegistryOnce() {
    try {
      const [providers, models] = await Promise.all([this.client.providers(), this.client.models()]);
      this.providers.set(providers.providers ?? []);
      this.providersIssues.set(providers.issues ?? []);
      this.providersError.set(null);
      this.models.set(models.models ?? []);
      this.modelIssues.set(models.issues ?? []);
      this.enforcement.set(
        models.enforcement
          ? { toolCall: models.enforcement.toolCall === true, media: models.enforcement.media === true }
          : null,
      );
      this.modelsError.set(null);
      this.registryLoaded.set(true);
    } catch (error) {
      this.providersError.set(messageOf(error));
      this.modelsError.set(messageOf(error));
    }
  }

  /** The settings page's 模型 section: one refresh of all three resources. */
  async loadModelsPanel() {
    await Promise.all([this.loadModelsSettings(), this.loadRegistry()]);
  }

  // ---- storage topology (change keel-storage-mounts, Slice 7 UI) ---------

  /** The transport the storage routes call: the test seam or the live client.
   * A transport predating this surface answers none of the methods (the page
   * says "not wired" rather than inventing a topology). */
  private storageApi(): StorageApi | null {
    const client = (this.storageClient ?? this.client) as Partial<StorageApi>;
    if (
      typeof client.storageEngines !== "function" ||
      typeof client.storageMounts !== "function" ||
      typeof client.storageBindings !== "function" ||
      typeof client.saveStorageBindings !== "function"
    ) {
      return null;
    }
    return client as StorageApi;
  }

  /** Test/host seam: answer the storage topology without a network. `null`
   * restores the app's own transport. */
  setStorageTransport(client: StorageApi | null): void {
    this.storageClient = client;
  }

  /** Read the whole topology: mounts, engines and bindings in one pass. This is
   * the one function the section's entry load, its refresh (poll/focus) and a
   * 409's re-read call, so swapping the fallback schedule for an SSE push later touches the
   * caller, not the data layer.
   *
   * A 403 is the permission face and any other failure is the read's designed
   * error; either way the draws clear so a stale matrix cannot stand beside a
   * failure. Coalesced: a second call while one is in flight joins it. */
  async refreshStorage(): Promise<boolean> {
    if (this.storageRefresh) return this.storageRefresh;
    const token = ++this.storageToken;
    this.storageStarted.set(true);
    this.storageRefresh = this.runStorageRefresh(token);
    try {
      return await this.storageRefresh;
    } finally {
      if (token === this.storageToken) this.storageRefresh = null;
    }
  }

  private async runStorageRefresh(token: number): Promise<boolean> {
    const api = this.storageApi();
    if (!api) {
      this.storageFailure.set({
        kind: "not-wired",
        status: null,
        message: "这个部署没有接入存储管理接口。",
      });
      this.storageLoading.set(false);
      return false;
    }
    this.storageLoading.set(true);
    this.storageFailure.set(null);
    try {
      const [mounts, engines, bindings] = await Promise.all([
        api.storageMounts(),
        api.storageEngines(),
        api.storageBindings(),
      ]);
      if (token !== this.storageToken) return false;
      this.storageMounts.set(mounts);
      this.storageEngines.set(engines);
      this.storageBindings.set(bindings);
      // The mounts list starts `unchecked` for a mount this process has not
      // probed: a fresh check is the topology's first honest health. Each is
      // independent and a failure is the row's own note, never the page's.
      for (const mount of mounts.mounts) {
        if (mount.health === "unchecked") void this.probeStorageMount(mount.name);
      }
      return true;
    } catch (error) {
      if (token !== this.storageToken) return false;
      this.storageMounts.set(null);
      this.storageEngines.set(null);
      this.storageBindings.set(null);
      this.storageFailure.set(storageFailureOf(error));
      return false;
    } finally {
      if (token === this.storageToken) this.storageLoading.set(false);
    }
  }

  /** `POST /v1/storage/mounts/{name}/probe` — a read-only check. The answer's
   * mount replaces the row's projection; a failed check keeps the mount (the
   * body still carries it) and records the readable reason on that row only. */
  async probeStorageMount(name: string): Promise<StorageMountView | null> {
    const api = this.storageApi();
    if (!api || !name) return null;
    if (this.storageProbing().includes(name)) return null;
    this.storageProbing.update((names) => [...names, name]);
    this.storageProbeErrors.update((map) => {
      if (!(name in map)) return map;
      const next = { ...map };
      delete next[name];
      return next;
    });
    try {
      const probe: StorageProbeView = await api.storageProbeMount(name);
      const reported = probe.error ?? (probe.mount.health === "unavailable" ? "连接测试失败" : null);
      const mount: StorageMountView = reported
        ? { ...probe.mount, health: "unavailable", detail: probe.mount.detail ?? reported }
        : probe.mount;
      this.applyStorageMount(mount);
      if (reported) {
        this.storageProbeErrors.update((map) => ({ ...map, [name]: reported }));
      }
      return mount;
    } catch (error) {
      const failure = storageFailureOf(error);
      if (failure.kind === "permission") {
        this.storageFailure.set(failure);
        return null;
      }
      this.storageProbeErrors.update((map) => ({ ...map, [name]: failure.message }));
      return null;
    } finally {
      this.storageProbing.update((names) => names.filter((entry) => entry !== name));
    }
  }

  /** Replace one mount's row (from a probe) without re-reading the list. The
   * core flag and bound scopes are the list's facts: the probe does not repeat
   * them, so the current row's values win when the answer omits them. */
  private applyStorageMount(mount: StorageMountView) {
    const current = this.storageMounts();
    if (!current) return;
    const previous = current.mounts.find((row) => row.name === mount.name);
    const merged: StorageMountView = {
      ...mount,
      core: mount.core || previous?.core === true,
      boundScopes: mount.boundScopes.length > 0 ? mount.boundScopes : previous?.boundScopes ?? [],
    };
    this.storageMounts.set({
      ...current,
      mounts: current.mounts.map((row) => (row.name === merged.name ? merged : row)),
    });
  }

  /** `PUT /v1/storage/bindings` — compare-and-swap under `expectedRevision`.
   * The answer's matrix and revision replace the read's; `restartRequired`
   * raises the banner. A 409 reports the conflict and re-reads the matrix so
   * the reader sees the winner; a 400 names the refusal (core, unknown mount). */
  async saveStorageBindings(request: StorageBindingsWriteRequest): Promise<boolean> {
    const api = this.storageApi();
    if (!api || this.storageSaving()) return false;
    this.storageSaving.set(true);
    this.storageWriteFailure.set(null);
    try {
      const saved: StorageBindingsWriteView = await api.saveStorageBindings(request);
      this.storageBindings.set({ revision: saved.revision, bindings: saved.bindings });
      if (saved.restartRequired) this.storageRestartRequired.set(true);
      const mounts = this.storageMounts();
      if (mounts) this.storageMounts.set({ ...mounts, bindingsRevision: saved.revision });
      this.flash({ tone: "success", text: "存储绑定已保存；重启后生效。" });
      // The committed matrix moves `boundScopes` on the mounts; re-read them
      // from a fresh answer (never the read that was in flight before the write).
      this.storageRefresh = null;
      void this.refreshStorage();
      return true;
    } catch (error) {
      const failure = storageFailureOf(error);
      this.storageWriteFailure.set(failure);
      if (failure.kind === "conflict") {
        // The write changed nothing; re-read so the reader edits the winner.
        this.storageRefresh = null;
        void this.refreshStorage();
      }
      if (failure.kind === "permission") this.storageFailure.set(failure);
      return false;
    } finally {
      this.storageSaving.set(false);
    }
  }

  /** Dismiss the restart banner (the process has since restarted). */
  dismissStorageRestart(): void {
    this.storageRestartRequired.set(false);
  }

  /** Test/host seam: drive the topology tail without a network (the harness
   * supplies a fake stream). `null` restores the app's transport. */
  setStorageEventsTransport(client: StorageEventsApi | null): void {
    this.storageEventsClient = client;
  }

  /** The transport the tail uses: the seam or the app's client. A transport
   * without `storageStream` (an old one) reports "unsupported", so the page
   * polls exactly like an unwired deployment. */
  private storageEventsApi(): StorageEventsApi | null {
    const client = (this.storageEventsClient ?? this.client) as Partial<StorageEventsApi>;
    return typeof client.storageStream === "function" ? (client as StorageEventsApi) : null;
  }

  /** Is the tail live right now? The page's badge and the poll's skip rule. */
  storageLive(): boolean {
    return this.storageStreamState() === "live" && this.storageStreamOffline() === null;
  }

  /** Open the topology tail. One stream per section: a second call stops the
   * previous one (the scheduler is idempotent, so it may call this on every
   * render). The returned function stops it.
   *
   * The first frame (`snapshot`) applies straight to the projections — a
   * reconnect then renders without a second GET, and a probe/binding fact
   * arrives as a `storage` event that re-reads through `refreshStorage` (the
   * facts never carry rows). A 403/unwired stream settles on `offline` and the
   * scheduler keeps polling; a transient failure is retried by the transport
   * with its bounded backoff. */
  storageStream(): () => void {
    this.storageStreamStop?.();
    const api = this.storageEventsApi();
    const token = ++this.storageStreamToken;
    if (!api) {
      this.storageStreamOffline.set("unsupported");
      this.storageStreamState.set("offline");
      return () => {};
    }
    this.storageStreamOffline.set(null);
    this.storageStreamState.set("connecting");
    const stop = api.storageStream({
      onSnapshot: (snapshot) => {
        if (token !== this.storageStreamToken) return;
        this.applyStorageSnapshot(snapshot);
      },
      onEvent: () => {
        if (token !== this.storageStreamToken) return;
        // A fact is an invalidation hint: the row comes from the ordinary read.
        this.storageRefresh = null;
        void this.refreshStorage();
      },
      onState: (state, attempt, reason) => {
        if (token !== this.storageStreamToken) return;
        this.storageStreamState.set(state);
        if (state !== "offline") {
          void attempt;
          return;
        }
        // A stop by the caller is not an offline deployment: the scheduler may
        // open it again on re-entry.
        if (reason === undefined || reason === "stopped") return;
        this.storageStreamOffline.set(reason);
      },
    });
    this.storageStreamStop = () => {
      stop();
      if (token === this.storageStreamToken) {
        this.storageStreamStop = null;
        this.storageStreamState.set("offline");
      }
    };
    return this.storageStreamStop;
  }

  /** Apply a `snapshot` frame: the mounts, the bindings and the revision the
   * stream opened on. A later read (or a `storage` fact) replaces them; the
   * engine descriptors are not in the frame and are kept. */
  private applyStorageSnapshot(snapshot: StorageEventSnapshotView): void {
    this.storageStarted.set(true);
    this.storageLoading.set(false);
    this.storageFailure.set(null);
    this.storageMounts.set({
      coreMount: snapshot.coreMount,
      bindingsRevision: snapshot.bindingsRevision,
      mounts: snapshot.mounts,
    });
    this.storageBindings.set({ revision: snapshot.bindingsRevision, bindings: snapshot.bindings });
    // The snapshot is the same data the entry GET returns, so the section can
    // render without waiting for the read; probing unchecked mounts still goes
    // through the ordinary route (the stream never probes).
    for (const mount of snapshot.mounts) {
      if (mount.health === "unchecked") void this.probeStorageMount(mount.name);
    }
  }

  /** Reset the section's state on logout/session change, like every other
   * settings surface. The in-flight read's token makes its own answer stale. */
  private resetStorageState() {
    this.storageToken += 1;
    this.storageRefresh = null;
    // Stop the tail as well: its frames belong to the ended session.
    this.storageStreamStop?.();
    this.storageStreamStop = null;
    this.storageStreamToken += 1;
    this.storageStreamState.set("connecting");
    this.storageStreamOffline.set(null);
    this.storageMounts.set(null);
    this.storageEngines.set(null);
    this.storageBindings.set(null);
    this.storageLoading.set(false);
    this.storageStarted.set(false);
    this.storageFailure.set(null);
    this.storageWriteFailure.set(null);
    this.storageSaving.set(false);
    this.storageProbing.set([]);
    this.storageProbeErrors.set({});
    this.storageRestartRequired.set(false);
  }

  /** The settings page's 检查点 section. With no explicit id it uses the open
   * session, then the newest visible one; no sessions is an empty face. */
  async loadCheckpointPolicy(sessionId?: string) {
    const remembered = this.checkpointPolicySessionId();
    const chosen =
      sessionId ?? (remembered || this.activeId() || this.sessions()[0]?.sessionId || "");
    if (!chosen) {
      this.checkpointPolicySessionId.set("");
      this.checkpointPolicy.set(null);
      this.checkpointPolicyError.set(null);
      this.checkpointPolicyErrorStatus.set(null);
      return;
    }
    if (this.checkpointPolicyLoading()) return;
    this.checkpointPolicySessionId.set(chosen);
    this.checkpointPolicyLoading.set(true);
    this.checkpointPolicyError.set(null);
    this.checkpointPolicyErrorStatus.set(null);
    try {
      this.checkpointPolicy.set(await this.client.checkpointPolicy(chosen));
    } catch (error) {
      this.checkpointPolicy.set(null);
      this.checkpointPolicyError.set(messageOf(error));
      this.checkpointPolicyErrorStatus.set(error instanceof KeelApiError ? error.status : null);
    } finally {
      this.checkpointPolicyLoading.set(false);
    }
  }

  selectCheckpointPolicySession(sessionId: string) {
    this.checkpointPolicySessionId.set(sessionId);
    this.checkpointPolicy.set(null);
    void this.loadCheckpointPolicy(sessionId);
  }

  /** `PUT /v1/sessions/{id}/checkpoint-policy`: the session's narrowing
   * override. An empty object clears it. The response is the new effective
   * policy; on failure the current view stays so the reader can correct it. */
  async saveCheckpointPolicy(update: CheckpointPolicyUpdate): Promise<boolean> {
    const sessionId = this.checkpointPolicySessionId();
    if (!sessionId || this.checkpointPolicySaving()) return false;
    this.checkpointPolicySaving.set(true);
    this.checkpointPolicyError.set(null);
    this.checkpointPolicyErrorStatus.set(null);
    try {
      const view = await this.client.saveCheckpointPolicy(sessionId, update);
      this.checkpointPolicy.set(view);
      this.flash({
        tone: "success",
        text: view.source === "session" ? "会话检查点策略已保存（已按租户上限收窄）" : "会话检查点策略已恢复为租户默认",
      });
      return true;
    } catch (error) {
      this.checkpointPolicyError.set(messageOf(error));
      this.checkpointPolicyErrorStatus.set(error instanceof KeelApiError ? error.status : null);
      return false;
    } finally {
      this.checkpointPolicySaving.set(false);
    }
  }

  /** `PUT /v1/settings/models` — the server validates, stores and reloads.
   * 400 issues land in `settingsIssues` per field; a 409 lands in
   * `settingsConflict` with the revision that won. */
  async saveModelsSettings(document: Record<string, unknown>) {
    if (this.settingsSaving()) return;
    this.settingsSaving.set(true);
    this.settingsIssues.set([]);
    this.settingsConflict.set(null);
    this.settingsSavedSummary.set(null);
    try {
      const saved = await this.client.saveModelsSettings(document, this.settings()?.revision);
      this.settingsSavedSummary.set(
        `配置版本 ${saved.revision} · 可执行 Provider ${saved.providersExecutable ?? "-"} · 可选模型 ${
          saved.modelsSelectable ?? "-"
        }`,
      );
      this.flash({ tone: "success", text: `模型配置已保存并生效（配置版本 ${saved.revision}）` });
      await this.loadModelsPanel();
    } catch (error) {
      if (error instanceof KeelApiError) {
        if (error.status === 400) this.settingsIssues.set(error.issues);
        if (error.status === 409) this.settingsConflict.set(error.revision ?? null);
        this.flash({ tone: error.status === 409 ? "warn" : "danger", text: `保存失败：${error.message}` });
      } else {
        this.flash({ tone: "danger", text: `保存失败：${messageOf(error)}` });
      }
    } finally {
      this.settingsSaving.set(false);
    }
  }

  /** `DELETE /v1/settings/models` — back to the deployment document. */
  async resetModelsSettings() {
    if (this.settingsSaving()) return;
    this.settingsSaving.set(true);
    this.settingsIssues.set([]);
    this.settingsConflict.set(null);
    try {
      const reset = await this.client.resetModelsSettings(this.settings()?.revision);
      this.settingsSavedSummary.set(`配置版本 ${reset.revision} · 部署默认`);
      this.flash({ tone: "success", text: `已重置为部署默认（配置版本 ${reset.revision}）` });
      await this.loadModelsPanel();
    } catch (error) {
      if (error instanceof KeelApiError) {
        if (error.status === 409) this.settingsConflict.set(error.revision ?? null);
        this.flash({ tone: error.status === 409 ? "warn" : "danger", text: `重置失败：${error.message}` });
      } else {
        this.flash({ tone: "danger", text: `重置失败：${messageOf(error)}` });
      }
    } finally {
      this.settingsSaving.set(false);
    }
  }

  /** The tenant default selection (the effective document's `selection`),
   * shown next to the session's own selection. */
  tenantSelection(): ModelSelection | null {
    const document = this.settings()?.document;
    const row = document && typeof document === "object" ? (document as Record<string, unknown>).selection : undefined;
    if (!row || typeof row !== "object") return null;
    const selection = row as Record<string, unknown>;
    if (typeof selection.modelId !== "string" || !selection.modelId) return null;
    return {
      providerId: typeof selection.providerId === "string" ? selection.providerId : undefined,
      modelId: selection.modelId,
      reasoningLevel: typeof selection.reasoningLevel === "string" ? selection.reasoningLevel : undefined,
    };
  }

  // ---- session model selection -------------------------------------------

  /** Set (or clear) the open session's model selection. It is an input fact:
   * nothing here writes the tenant document. */
  setSessionSelection(selection: ModelSelection | null) {
    const sessionId = this.activeId();
    if (!sessionId) return;
    if (selection) this.sessionSelections.set(sessionId, selection);
    else this.sessionSelections.delete(sessionId);
    this.sessionSelection.set(selection);
  }

  // ---- secrets ------------------------------------------------------------

  /** Refresh the tenant secret names. Returns whether this read succeeded;
   * concurrent callers share the one request. `force` starts a read after any
   * in-flight one, which is what a caller needs immediately after a write
   * (the shared request may have been started before the write). */
  loadSecrets(force = false): Promise<boolean> {
    if (this.secretsRequest) {
      if (!force) return this.secretsRequest;
      return this.secretsRequest.then(() => this.loadSecrets());
    }
    this.secretsLoading.set(true);
    this.secretsError.set(null);
    const request = Promise.resolve()
      .then(() => this.client.secrets())
      .then((view) => {
        this.secrets.set(view.secrets ?? []);
        this.secretsAvailable.set(view.available !== false);
        this.secretsReason.set(view.reason ?? null);
        return true;
      })
      .catch((error: unknown) => {
        this.secretsError.set(messageOf(error));
        return false;
      });
    this.secretsRequest = request.then((ok) => {
      this.secretsLoading.set(false);
      this.secretsRequest = null;
      return ok;
    });
    return this.secretsRequest;
  }

  /** Write or overwrite a secret. The value goes one way only: it is never
   * kept, echoed or rendered again. */
  async saveSecret(name: string, value: string): Promise<boolean> {
    if (this.secretsBusy()) return false;
    this.secretsBusy.set(true);
    this.secretsActionError.set(null);
    try {
      const saved = await this.client.putSecret(name.trim(), value);
      await this.loadSecrets(true);
      this.flash({ tone: "success", text: `密钥已保存：${saved.name}（值不回显）` });
      return true;
    } catch (error) {
      this.secretsActionError.set(messageOf(error));
      return false;
    } finally {
      this.secretsBusy.set(false);
    }
  }

  /** Delete a secret. False means nothing was deleted (another secret action
   * is in flight, or the delete failed); the caller that must know — a draft
   * cleanup — can retry instead of assuming success. */
  async deleteSecret(name: string): Promise<boolean> {
    if (this.secretsBusy()) {
      this.secretsActionError.set("另一个密钥操作正在进行，请稍后重试");
      return false;
    }
    this.secretsBusy.set(true);
    this.secretsActionError.set(null);
    try {
      await this.client.deleteSecret(name);
      await this.loadSecrets(true);
      this.flash({ tone: "success", text: `密钥已删除：${name}` });
      return true;
    } catch (error) {
      this.secretsActionError.set(messageOf(error));
      return false;
    } finally {
      this.secretsBusy.set(false);
    }
  }

  // ---- provider probe + direct credential ---------------------------------

  /** `POST /v1/providers/{id}/test`: one measured probe. A provider that ran
   * and failed is a RESULT (`ok:false` with the measured status and issues),
   * not an error; a probe that could not run (404/501/transport) is recorded
   * in `probeError` so the dialog can say which. The credential never reaches
   * the client — the server resolves it. */
  async probeProvider(providerId: string): Promise<ProviderProbeView | null> {
    if (this.probingProvider()) return null;
    this.probingProvider.set(providerId);
    this.probeError.set(null);
    try {
      const probe = await this.client.testProvider(providerId);
      this.providerProbes.set({ ...this.providerProbes(), [providerId]: probe });
      return probe;
    } catch (error) {
      this.probeError.set({ providerId, message: messageOf(error) });
      return null;
    } finally {
      this.probingProvider.set(null);
    }
  }

  /** `PUT /v1/settings/providers/{id}/credential`: store a directly pasted
   * credential and get the reference back. The value is sent once and is never
   * kept in a signal, echoed or rendered; the returned reference is what the
   * editor puts into the document. */
  async saveProviderCredential(providerId: string, value: string): Promise<ProviderCredentialSaved | null> {
    if (this.credentialSaving()) return null;
    this.credentialSaving.set(providerId);
    this.credentialError.set(null);
    try {
      const saved = await this.client.saveProviderCredential(providerId, value);
      // The secrets list may now carry a new row (provider_<id>): refresh it
      // so the 密钥 section and the editor's preview agree. It starts after
      // the write, so the in-flight dialog load cannot answer stale.
      void this.loadSecrets(true);
      this.flash({ tone: "success", text: `凭据已保存：${saved.secretRef}（值不回显）` });
      return saved;
    } catch (error) {
      this.credentialError.set({ providerId, message: messageOf(error) });
      return null;
    } finally {
      this.credentialSaving.set(null);
    }
  }

  /** The stored preview of a provider's direct credential (the row the server
   * derives for the id: `provider_<id>`, with a digest suffix when the id had
   * to be sanitized), or undefined when nothing is stored under that name. */
  providerCredentialPreview(providerId: string): string | undefined {
    const expected = providerCredentialSecretName(providerId);
    return this.secrets().find((item) => item.name === expected)?.preview;
  }

  // ---- skill library ------------------------------------------------------

  /** `GET /v1/settings/skills`. `check` reads each source (the server's
   * default) and fills update/conflict state; false is the fast local read the
   * composer uses. */
  async loadSkillsPanel(check = true) {
    if (this.skillsLoading()) return;
    this.skillsLoading.set(true);
    this.skillsError.set(null);
    this.skillsErrorCode.set(null);
    try {
      this.skills.set(await this.skillsApi().skillsSettings(check));
    } catch (error) {
      // A failed read is not a stale list: clear it so the error face is the
      // whole answer.
      this.skills.set(null);
      this.skillsError.set(messageOf(error));
      if (error instanceof KeelApiError) this.skillsErrorCode.set(error.code ?? null);
    } finally {
      this.skillsLoading.set(false);
    }
  }

  /** One skill's body and manifest (`GET /v1/settings/skills/{name}`). */
  async openSkillDetail(name: string) {
    this.skillsDetailName.set(name);
    this.skillsDetailLoading.set(true);
    this.skillsDetailError.set(null);
    this.skillsDetail.set(null);
    try {
      this.skillsDetail.set(await this.skillsApi().showSkill(name));
    } catch (error) {
      this.skillsDetailError.set(messageOf(error));
    } finally {
      this.skillsDetailLoading.set(false);
    }
  }

  closeSkillDetail() {
    this.skillsDetail.set(null);
    this.skillsDetailName.set(null);
    this.skillsDetailError.set(null);
  }

  /** Install the convenience form (name/description/body). A bundle upload is
   * the CLI's `--dir`; the page's create form is the same skills.manage create
   * shape, so the two surfaces cannot drift. */
  async installSkillFromForm(name: string, description: string, body: string): Promise<boolean> {
    if (this.skillsBusy()) return false;
    this.skillsBusy.set(true);
    this.skillsActionError.set(null);
    try {
      const record = await this.skillsApi().installSkill({ name: name.trim(), description, body });
      this.flash({ tone: "success", text: `技能已保存：${record.name}（${shortHash(record.currentHash)}）` });
      await this.loadSkillsPanel(false);
      return true;
    } catch (error) {
      this.skillsActionError.set(actionErrorOf(error));
      return false;
    } finally {
      this.skillsBusy.set(false);
    }
  }

  /** Install a skill that already exists in a subscribed source. It is the
   * settings face of `keel skills install <name> --source <id>`; an untrusted
   * source still needs the explicit acknowledgement. */
  async installSkillFromSource(name: string, sourceId: string, allowUntrusted: boolean): Promise<boolean> {
    if (this.skillsBusy()) return false;
    this.skillsBusy.set(true);
    this.skillsActionError.set(null);
    try {
      const record = await this.skillsApi().installSkill({
        name: name.trim(),
        sourceId,
        allowUntrusted,
      });
      this.flash({ tone: "success", text: `已从 ${sourceId} 安装 ${record.name}` });
      await this.loadSkillsPanel(true);
      return true;
    } catch (error) {
      this.skillsActionError.set(actionErrorOf(error));
      return false;
    } finally {
      this.skillsBusy.set(false);
    }
  }

  /** Advance a skill to its source's current bundle. A pinned skill answers
   * 409 `pinned`: the page shows that code instead of a generic failure. */
  async updateSkill(name: string): Promise<boolean> {
    if (this.skillsBusy()) return false;
    this.skillsBusy.set(true);
    this.skillsActionError.set(null);
    try {
      const result = await this.skillsApi().updateSkill(name);
      const tone = result.status === "up_to_date" ? "info" : "success";
      const text =
        result.status === "up_to_date"
          ? `${name} 已是最新版本`
          : `${name} 已更新到 ${shortHash(result.record?.currentHash ?? "")}`;
      this.flash({ tone, text });
      await this.loadSkillsPanel(true);
      return true;
    } catch (error) {
      this.skillsActionError.set(actionErrorOf(error));
      return false;
    } finally {
      this.skillsBusy.set(false);
    }
  }

  async pinSkill(name: string, hash?: string): Promise<boolean> {
    if (this.skillsBusy()) return false;
    this.skillsBusy.set(true);
    this.skillsActionError.set(null);
    try {
      const record = await this.skillsApi().pinSkill(name, hash);
      this.flash({ tone: "success", text: `${name} 已固定在 ${shortHash(record.pinnedHash ?? "")}` });
      await this.loadSkillsPanel(false);
      return true;
    } catch (error) {
      this.skillsActionError.set(actionErrorOf(error));
      return false;
    } finally {
      this.skillsBusy.set(false);
    }
  }

  async unpinSkill(name: string): Promise<boolean> {
    if (this.skillsBusy()) return false;
    this.skillsBusy.set(true);
    this.skillsActionError.set(null);
    try {
      await this.skillsApi().unpinSkill(name);
      this.flash({ tone: "success", text: `${name} 已解除固定` });
      await this.loadSkillsPanel(false);
      return true;
    } catch (error) {
      this.skillsActionError.set(actionErrorOf(error));
      return false;
    } finally {
      this.skillsBusy.set(false);
    }
  }

  async removeSkill(name: string): Promise<boolean> {
    if (this.skillsBusy()) return false;
    this.skillsBusy.set(true);
    this.skillsActionError.set(null);
    try {
      await this.skillsApi().removeSkill(name);
      this.flash({ tone: "success", text: `技能已移除：${name}` });
      await this.loadSkillsPanel(false);
      return true;
    } catch (error) {
      this.skillsActionError.set(actionErrorOf(error));
      return false;
    } finally {
      this.skillsBusy.set(false);
    }
  }

  async subscribeSkillSource(id: string, url: string, trust: string): Promise<boolean> {
    if (this.skillsBusy()) return false;
    this.skillsBusy.set(true);
    this.skillsActionError.set(null);
    try {
      const source = await this.skillsApi().subscribeSkillSource({ id: id.trim(), kind: "local", url: url.trim(), trust });
      this.flash({ tone: "success", text: `已订阅 ${source.id}（${source.trust}）` });
      await this.loadSkillsPanel(true);
      return true;
    } catch (error) {
      this.skillsActionError.set(actionErrorOf(error));
      return false;
    } finally {
      this.skillsBusy.set(false);
    }
  }

  async unsubscribeSkillSource(id: string): Promise<boolean> {
    if (this.skillsBusy()) return false;
    this.skillsBusy.set(true);
    this.skillsActionError.set(null);
    try {
      await this.skillsApi().unsubscribeSkillSource(id);
      this.flash({ tone: "success", text: `已取消订阅 ${id}` });
      await this.loadSkillsPanel(true);
      return true;
    } catch (error) {
      this.skillsActionError.set(actionErrorOf(error));
      return false;
    } finally {
      this.skillsBusy.set(false);
    }
  }

  /** The composer `$` menu's data: skills (fast read), files and tasks of the
   * open session. A missing transport leaves that group out; a failed read is
   * recorded, never presented as "no rows". */
  async loadCompletion(sessionId: string) {
    if (!sessionId) return;
    this.completionLoading.set(true);
    this.completionError.set(null);
    this.completionSession.set(sessionId);
    try {
      const [skillsView, filesView, tasksView] = await Promise.all([
        this.skillsApi().skillsSettings(false).catch(() => null),
        this.client.sessionFiles ? this.client.sessionFiles(sessionId).catch(() => null) : Promise.resolve(null),
        this.client.sessionTasks ? this.client.sessionTasks(sessionId).catch(() => null) : Promise.resolve(null),
      ]);
      // A slow answer for a session the reader already left must not land: the
      // menu's rows are session-scoped, exactly like the transcript.
      if (this.completionSession() !== sessionId) return;
      this.completionSkills.set(skillsView?.skills ?? []);
      this.completionFiles.set(filesView?.files ?? []);
      this.completionTasks.set(tasksView?.tasks ?? []);
      if (!skillsView && !filesView && !tasksView) {
        this.completionError.set("补全数据不可用");
      }
    } finally {
      this.completionLoading.set(false);
    }
  }

  // ---- chat commands (change keel-plugin-commands) -----------------------

  /** The transport the command surface reads: the harness seam, or the app's
   * own client when it offers the methods. `null` = unsupported transport. */
  private commandApi(): CommandTransport | null {
    if (this.commandClient) return this.commandClient;
    const client = this.client;
    const catalog = client.commandCatalog?.bind(client);
    const execute = client.executeCommand?.bind(client);
    if (!catalog || !execute) return null;
    const decisions = client.decisions?.bind(client);
    return { commandCatalog: catalog, executeCommand: execute, ...(decisions ? { decisions } : {}) };
  }

  /** The target this client renders: web, terminal or a native host. */
  commandTarget(): CommandTarget {
    return commandTargetFor(platform.idiom, platform.os);
  }

  /** The local failure overlay for a requestId, when one exists. */
  commandLocalOutcome(requestId: string): CommandLocalOutcome | undefined {
    return this.commandLocalOutcomes()[requestId];
  }

  private setCommandLocalOutcome(requestId: string, outcome: CommandLocalOutcome): void {
    this.commandLocalOutcomes.update((map) => ({ ...map, [requestId]: outcome }));
  }

  private clearCommandLocalOutcome(requestId: string): void {
    const current = this.commandLocalOutcomes();
    if (!(requestId in current)) return;
    const next = { ...current };
    delete next[requestId];
    this.commandLocalOutcomes.set(next);
  }

  /** A failure that produced no durable command.invoked row. It must be
   * visible: forgetting it silently would make the UI claim a command simply
   * vanished. The event row (when a 202 had created one) renders this overlay.
   */
  private markCommandLocalFailure(
    record: PendingCommandRecord,
    error: unknown,
    status: number | undefined,
    code: string | undefined,
  ): void {
    this.setCommandLocalOutcome(record.requestId, {
      status: "error",
      ...(code ? { errorCode: code } : {}),
      error: this.commandErrorMessage(record.name, error, status, code, false),
      local: true,
    });
    if (this.activeId() === record.sessionId) {
      this.flash({ tone: "danger", text: this.commandErrorMessage(record.name, error, status, code, false) });
    }
  }

  private commandErrorIsDurable(error: unknown): boolean {
    return error instanceof KeelApiError && typeof error.eventSeq === "number" && error.eventSeq > 0;
  }

  /**
   * Read the open session's command catalog. Cached per (session, target);
   * `force` re-reads after a lifecycle change (a plugin installed/disabled,
   * a terminal failure that may have changed availability). A cached catalog
   * stays visible while a refresh is in flight, so the menu never flashes
   * empty on its own; a failed refresh keeps the last good rows beside the
   * error.
   */
  async loadCommands(options: { force?: boolean } = {}): Promise<void> {
    const sessionId = this.activeId();
    const target = this.commandTarget();
    if (!sessionId) {
      this.commandCatalog.set(null);
      this.commandCatalogSession.set(null);
      this.commandCatalogError.set(null);
      this.commandCatalogErrorStatus.set(null);
      return;
    }
    if (
      !options.force &&
      this.commandCatalogSession() === sessionId &&
      this.commandCatalogTarget() === target &&
      (this.commandCatalog() !== null || this.commandCatalogLoading())
    ) {
      return;
    }
    const token = ++this.commandCatalogToken;
    this.commandCatalogTarget.set(target);
    this.commandCatalogLoading.set(true);
    this.commandCatalogError.set(null);
    this.commandCatalogErrorStatus.set(null);
    const api = this.commandApi();
    if (!api) {
      this.commandCatalog.set(null);
      this.commandCatalogSession.set(sessionId);
      this.commandCatalogLoading.set(false);
      this.commandCatalogError.set("当前传输不支持命令目录");
      this.commandCatalogErrorStatus.set(501);
      return;
    }
    try {
      const catalog = await api.commandCatalog(sessionId, target);
      if (token !== this.commandCatalogToken || this.activeId() !== sessionId) return;
      this.commandCatalog.set(applyTargetAvailability(catalog, target));
      this.commandCatalogSession.set(sessionId);
    } catch (error) {
      if (token !== this.commandCatalogToken || this.activeId() !== sessionId) return;
      const status = error instanceof KeelApiError ? error.status : null;
      // A failed REFRESH keeps the last good catalog on screen (with the error
      // beside it); only a first load with nothing to show is the bare error
      // face. The menu never flashes empty because a retry failed.
      this.commandCatalogSession.set(sessionId);
      this.commandCatalogErrorStatus.set(status);
      this.commandCatalogError.set(
        status === 403
          ? errorMessageOf(error)
          : `命令目录读取失败：${errorMessageOf(error)}`,
      );
    } finally {
      if (token === this.commandCatalogToken) this.commandCatalogLoading.set(false);
    }
  }

  /** Reset the catalog when the session boundary moves. Pending destructive
   * commands survive: their arguments are the only copy and the decision may
   * still be answered after the reader switches sessions. */
  private resetCommands(): void {
    this.commandCatalogToken += 1;
    this.commandCatalog.set(null);
    this.commandCatalogSession.set(null);
    this.commandCatalogError.set(null);
    this.commandCatalogErrorStatus.set(null);
    this.commandCatalogLoading.set(false);
    this.commandExecuting.set(null);
  }

  // ---- pending destructive commands -------------------------------------

  private pendingKey(sessionId: string, requestId: string): string {
    return `${sessionId}/${requestId}`;
  }

  private pendingStorage(): PendingStorage | null {
    try {
      return (globalThis as { sessionStorage?: PendingStorage }).sessionStorage ?? null;
    } catch {
      return null;
    }
  }

  /** The persisted pending records, defensively parsed. A malformed row is
   * dropped rather than resuming a command with invented arguments. */
  private readPendingStorage(): PendingCommandRecord[] {
    const storage = this.pendingStorage();
    if (!storage) return [];
    try {
      const raw = storage.getItem(COMMAND_PENDING_STORAGE_KEY);
      if (!raw) return [];
      const parsed: unknown = JSON.parse(raw);
      if (!Array.isArray(parsed)) return [];
      const rows: PendingCommandRecord[] = [];
      for (const value of parsed) {
        if (!value || typeof value !== "object") continue;
        const row = value as Record<string, unknown>;
        const args = row.args;
        if (
          typeof row.sessionId !== "string" ||
          typeof row.requestId !== "string" ||
          typeof row.name !== "string" ||
          !args ||
          typeof args !== "object" ||
          Array.isArray(args)
        ) {
          continue;
        }
        rows.push({
          sessionId: row.sessionId,
          requestId: row.requestId,
          name: row.name,
          args: args as Record<string, unknown>,
          decisionId: typeof row.decisionId === "string" ? row.decisionId : "",
          timeoutMs: typeof row.timeoutMs === "number" && row.timeoutMs > 0 ? row.timeoutMs : 0,
          deadline: typeof row.deadline === "number" && row.deadline > 0 ? row.deadline : 0,
          createdAt: typeof row.createdAt === "number" ? row.createdAt : Date.now(),
        });
      }
      return rows;
    } catch {
      return [];
    }
  }

  /** Write every pending record (the argument document included) for this tab.
   * The server deliberately never stores args, so this per-tab copy is what
   * makes a reload able to replay the same requestId; it is cleared at the
   * terminal state and on logout. */
  private persistPending(): void {
    const storage = this.pendingStorage();
    if (!storage) return;
    try {
      if (this.pendingCommands.size === 0) {
        storage.removeItem(COMMAND_PENDING_STORAGE_KEY);
        return;
      }
      storage.setItem(
        COMMAND_PENDING_STORAGE_KEY,
        JSON.stringify([...this.pendingCommands.values()]),
      );
    } catch {
      /* storage full or denied: the in-memory copy still works */
    }
  }

  private rememberPending(record: PendingCommandRecord): void {
    this.clearCommandLocalOutcome(record.requestId);
    this.pendingCommands.set(this.pendingKey(record.sessionId, record.requestId), record);
    this.persistPending();
    this.watchPending(record);
  }

  /** Restore this tab's pending commands for a session (a reload, or a
   * session switched back to). Expired decision windows are dropped instead of
   * executing an old approval late. */
  private restorePendingCommands(sessionId: string): void {
    const rows = this.readPendingStorage();
    let dirtied = false;
    for (const row of rows) {
      if (row.sessionId !== sessionId) continue;
      const key = this.pendingKey(row.sessionId, row.requestId);
      if (this.pendingCommands.has(key)) continue;
      if (row.deadline > 0 && Date.now() > row.deadline + COMMAND_PENDING_TTL_MS) {
        dirtied = true;
        continue;
      }
      this.pendingCommands.set(key, row);
      this.watchPending(row);
    }
    if (dirtied) this.persistPending();
  }

  private findPending(decisionId: string): PendingCommandRecord | null {
    for (const record of this.pendingCommands.values()) {
      if (record.decisionId === decisionId) return record;
    }
    return null;
  }

  private stopPendingTimers(key: string): void {
    const timers = this.pendingTimers.get(key);
    if (!timers) return;
    if (timers.poll !== undefined) clearTimeout(timers.poll);
    if (timers.deadline !== undefined) clearTimeout(timers.deadline);
    if (timers.resend !== undefined) clearTimeout(timers.resend);
    this.pendingTimers.delete(key);
  }

  private forgetPending(record: PendingCommandRecord): void {
    const key = this.pendingKey(record.sessionId, record.requestId);
    this.stopPendingTimers(key);
    this.pendingCommands.delete(key);
    this.pendingReplayAttempts.delete(key);
    this.pendingResendAttempts.delete(key);
    this.pendingReplayInFlight.delete(key);
    this.persistPending();
  }

  private schedulePendingResend(record: PendingCommandRecord, delay: number): void {
    const key = this.pendingKey(record.sessionId, record.requestId);
    const timers = this.pendingTimers.get(key) ?? {};
    if (timers.resend !== undefined) clearTimeout(timers.resend);
    timers.resend = setTimeout(() => {
      timers.resend = undefined;
      const current = this.pendingCommands.get(key);
      if (current) void this.replayPending(current, "resend");
    }, delay) as unknown as number;
    this.pendingTimers.set(key, timers);
  }

  /**
   * Watch one pending destructive command:
   *   - poll the durable decision journal (another client may answer it; the
   *     approval card and the command row both update), and
   *   - replay at the decision deadline as a fallback (a lost poll must not
   *     leave the invocation pending forever; the server answers 408 for a
   *     timed-out decision and records the terminal state).
   * A record without a decision id (a lost 202) is resent with the same
   * requestId instead.
   *
   * This is Poll A and it deliberately stays after keel-decision-live-client:
   * the decision stream is per active session, while a pending command can
   * belong to a session the reader switched away from (and may never open in
   * this tab). Opening one stream per background command would consume the
   * per-session 8-subscriber budget and would still not be equivalent to a
   * journal read for a command issued before this tab's stream existed. The
   * poll is bounded to the decision window and stops at terminal state.
   */
  private watchPending(record: PendingCommandRecord): void {
    const key = this.pendingKey(record.sessionId, record.requestId);
    this.stopPendingTimers(key);
    const api = this.commandApi();
    const read = api?.decisions;
    if (!record.decisionId || !read) {
      if (!record.decisionId) this.schedulePendingResend(record, COMMAND_RESEND_MS);
      return;
    }
    const timers: PendingCommandTimers = {};
    const tick = async () => {
      if (!this.pendingCommands.has(key)) return;
      try {
        const rows = await read(record.sessionId);
        const decision = rows.find((row) => row.decisionId === record.decisionId);
        if (decision && decision.status !== "open") {
          void this.syncDecisions(record.sessionId);
          const current = this.pendingCommands.get(key);
          if (current) void this.replayPending(current, "decision");
          return;
        }
      } catch {
        /* a read failure is transient; the deadline timer still settles it */
      }
      if (!this.pendingCommands.has(key)) return;
      timers.poll = setTimeout(tick, COMMAND_DECISION_POLL_MS) as unknown as number;
      this.pendingTimers.set(key, timers);
    };
    timers.poll = setTimeout(tick, COMMAND_DECISION_POLL_MS) as unknown as number;
    const deadline = record.deadline > 0 ? record.deadline : Date.now() + (record.timeoutMs || 5 * 60 * 1000);
    timers.deadline = setTimeout(() => {
      timers.deadline = undefined;
      const current = this.pendingCommands.get(key);
      if (current) void this.replayPending(current, "deadline");
    }, Math.max(250, deadline - Date.now() + 750)) as unknown as number;
    this.pendingTimers.set(key, timers);
  }

  /** Replay one pending requestId exactly as the first call did. Background
   * safe: it never touches the foreground `commandExecuting` guard, so a
   * decision answered while another command runs still settles this one. */
  private async replayPending(record: PendingCommandRecord, reason: string): Promise<void> {
    const key = this.pendingKey(record.sessionId, record.requestId);
    if (!this.pendingCommands.has(key) || this.pendingReplayInFlight.has(key)) return;
    const api = this.commandApi();
    if (!api) return;
    this.pendingReplayInFlight.add(key);
    const attempts = (this.pendingReplayAttempts.get(key) ?? 0) + 1;
    this.pendingReplayAttempts.set(key, attempts);
    try {
      const result = await api.executeCommand(record.sessionId, record.name, record.args, record.requestId);
      if (!this.pendingCommands.has(key)) return;
      if (result.status === "pending_decision" || result.pending) {
        const updated: PendingCommandRecord = {
          ...record,
          decisionId: result.decisionId || record.decisionId,
          timeoutMs: result.timeoutMs || record.timeoutMs,
          deadline: Date.now() + (result.timeoutMs || record.timeoutMs || 5 * 60 * 1000),
        };
        this.pendingCommands.set(key, updated);
        this.persistPending();
        this.watchPending(updated);
        return;
      }
      this.forgetPending(record);
      this.clearCommandLocalOutcome(record.requestId);
      if (this.activeId() === record.sessionId) {
        // The durable command.invoked row is the feedback; a second toast would
        // outlive an approval and read as a second outcome.
        void this.loadCommands({ force: true });
      }
    } catch (error) {
      if (!this.pendingCommands.has(key)) return;
      const status = error instanceof KeelApiError ? error.status : undefined;
      const code = error instanceof KeelApiError ? error.code : undefined;
      const retryableTransport = status === undefined || status === 500 || status === 504;
      if (retryableTransport) {
        const resend = (this.pendingResendAttempts.get(key) ?? 0) + 1;
        if (resend <= COMMAND_MAX_RESEND_ATTEMPTS) {
          this.pendingResendAttempts.set(key, resend);
          this.schedulePendingResend(record, COMMAND_RESEND_MS);
          return;
        }
        // Retries exhausted with no answer: the command's outcome is unknown.
        // Do not claim a durable row; surface the local failure explicitly.
        this.forgetPending(record);
        this.setCommandLocalOutcome(record.requestId, {
          status: "error",
          errorCode: code ?? "transport_error",
          error: "连接中断，命令结果未知；请检查会话后重新执行。",
          local: true,
        });
        if (this.activeId() === record.sessionId) {
          this.flash({ tone: "danger", text: "连接中断，命令结果未知；请检查会话后重新执行。" });
        }
        return;
      }
      if (code === "session_busy" || code === "command_in_progress") {
        if (attempts <= COMMAND_MAX_BUSY_RETRIES) {
          this.schedulePendingResend(record, 1_000 * attempts);
          return;
        }
        this.forgetPending(record);
        this.setCommandLocalOutcome(record.requestId, {
          status: "error",
          errorCode: code,
          error: "会话持续繁忙，命令仍未执行；请稍后重新执行。",
          local: true,
        });
        if (this.activeId() === record.sessionId) {
          this.flash({ tone: "danger", text: "会话持续繁忙，命令仍未执行；请稍后重新执行。" });
        }
        return;
      }
      const durable = this.commandErrorIsDurable(error);
      this.forgetPending(record);
      if (durable) {
        // The server wrote a terminal command.invoked row; the transcript is
        // the feedback and no local overlay is needed.
        this.clearCommandLocalOutcome(record.requestId);
        if (this.activeId() === record.sessionId) void this.loadCommands({ force: true });
        return;
      }
      // A request-phase refusal (403/404/409 before ClaimCommandInvocation) has
      // no command.invoked row. Keep it visible and never pretend it is durable.
      this.markCommandLocalFailure(record, error, status, code);
      if (this.activeId() === record.sessionId) void this.loadCommands({ force: true });
    } finally {
      this.pendingReplayInFlight.delete(key);
    }
  }

  private replayPendingForDecision(decisionId: string): void {
    const record = this.findPending(decisionId);
    if (record) void this.replayPending(record, "answer");
  }

  /** Drop every pending command (logout / account switch). The server rows
   * stay as the audit truth; this client no longer holds their arguments. */
  private clearPendingCommands(): void {
    for (const key of [...this.pendingTimers.keys()]) this.stopPendingTimers(key);
    this.pendingCommands.clear();
    this.pendingReplayAttempts.clear();
    this.pendingResendAttempts.clear();
    this.pendingReplayInFlight.clear();
    this.commandLocalOutcomes.set({});
    this.persistPending();
  }

  /**
   * Execute one command. The requestId is the idempotency identity: a
   * destructive command's 202 is replayed with the SAME id after its decision
   * is answered (`replayPending`), which is what makes the host execute it
   * once. Field-level 400s are returned as `fields` for the form; a lost
   * answer is retried with the same id (the row, when it exists, replays its
   * first result instead of executing again).
   */
  async runCommand(
    name: string,
    args: Record<string, unknown> = {},
    options: { requestId?: string } = {},
  ): Promise<CommandRunOutcome> {
    const sessionId = this.activeId();
    const requestId = options.requestId ?? `cmd_${newRequestId()}`;
    if (!sessionId) {
      return { status: "error", requestId, message: "先选择一个会话再执行命令。" };
    }
    if (this.commandExecuting()) {
      return { status: "error", requestId, message: "另一个命令正在执行，等它完成后再试。" };
    }
    const api = this.commandApi();
    if (!api) {
      return { status: "error", requestId, message: "当前传输不支持命令执行。" };
    }
    this.commandExecuting.set(requestId);
    try {
      const result = await api.executeCommand(sessionId, name, args, requestId);
      if (result.status === "pending_decision" || result.pending) {
        const timeoutMs = result.timeoutMs || 5 * 60 * 1000;
        const record: PendingCommandRecord = {
          sessionId,
          requestId,
          name,
          args,
          decisionId: result.decisionId ?? "",
          timeoutMs,
          deadline: Date.now() + timeoutMs,
          createdAt: Date.now(),
        };
        this.rememberPending(record);
        // The durable journal is where the approval card comes from; the
        // command's own streamed row already says 等待审批.
        void this.syncDecisions(sessionId);
        return { status: "pending", requestId, result };
      }
      this.forgetPending(this.pendingCommands.get(this.pendingKey(sessionId, requestId)) ?? {
        sessionId, requestId, name, args, decisionId: "", timeoutMs: 0, deadline: 0, createdAt: 0,
      });
      this.clearCommandLocalOutcome(requestId);
      if (result.status !== "ok") {
        return {
          status: "error",
          requestId,
          result,
          message: result.error || `命令${commandStatusLabel(result.status)}`,
          code: result.errorCode,
        };
      }
      // A plugin command may have changed its availability; refresh lazily so
      // the next menu open tells the truth.
      void this.loadCommands({ force: true });
      return { status: "ok", requestId, result };
    } catch (error) {
      const status = error instanceof KeelApiError ? error.status : undefined;
      const issues = error instanceof KeelApiError ? error.issues : [];
      const fields = commandFieldErrors(issues);
      const code = error instanceof KeelApiError ? error.code : undefined;
      const message = this.commandErrorMessage(name, error, status, code, Object.keys(fields).length > 0);
      const retryableTransport = status === undefined || status === 500 || status === 504;
      if (retryableTransport) {
        // The answer (possibly a 202) was lost: keep the same requestId and
        // replay it. The server either opens the same decision or returns the
        // first result; it never executes a second time.
        const record: PendingCommandRecord = {
          sessionId,
          requestId,
          name,
          args,
          decisionId: "",
          timeoutMs: 0,
          deadline: 0,
          createdAt: Date.now(),
        };
        this.rememberPending(record);
        this.flash({ tone: "info", text: "命令响应中断，正在用同一 requestId 重试…" });
        return { status: "pending", requestId, message };
      }
      const pending = this.pendingCommands.get(this.pendingKey(sessionId, requestId));
      if (pending && (code === "session_busy" || code === "command_in_progress")) {
        this.schedulePendingResend(pending, 1_000);
        return { status: "error", requestId, message, code, fields, statusCode: status };
      }
      this.forgetPending(pending ?? {
        sessionId, requestId, name, args, decisionId: "", timeoutMs: 0, deadline: 0, createdAt: 0,
      });
      const durable = this.commandErrorIsDurable(error);
      if (durable) this.clearCommandLocalOutcome(requestId);
      else {
        this.setCommandLocalOutcome(requestId, {
          status: "error",
          ...(code ? { errorCode: code } : {}),
          error: message,
          local: true,
        });
      }
      if (code === "plugin_unavailable" || status === 502 || status === 503) {
        void this.loadCommands({ force: true });
      }
      return {
        status: "error",
        requestId,
        message,
        ...(code ? { code } : {}),
        ...(Object.keys(fields).length ? { fields } : {}),
        ...(status !== undefined ? { statusCode: status } : {}),
        ...(error instanceof KeelApiError && error.requiredKey
          ? { requiredKey: error.requiredKey }
          : {}),
      };
    } finally {
      if (this.commandExecuting() === requestId) this.commandExecuting.set(null);
    }
  }

  /** The sentence a failed invocation shows. Stable codes win over a generic
   * status sentence; the server's message is appended when it adds detail. */
  private commandErrorMessage(
    name: string,
    error: unknown,
    status: number | undefined,
    code: string | undefined,
    hasFields: boolean,
  ): string {
    if (hasFields) return "命令参数不合法，请按字段提示修改。";
    switch (code) {
      case "session_busy":
        return "会话正忙：当前任务结束后再执行命令。";
      case "unknown_command":
        return `命令 /${name} 不在当前目录中。`;
      case "permission_denied":
        return `没有执行 /${name} 的权限。`;
      case "decision_refused":
        return "审批被拒绝，命令没有执行。";
      case "decision_timeout":
        return "审批超时，命令没有执行。";
      case "decision_cancelled":
        return "审批已取消，命令没有执行。";
      case "plugin_unavailable":
        return "插件当前不可用，命令没有执行。";
      case "tool_error":
        return "命令执行失败（工具错误）。";
      case "not_wired":
        return "此部署未接通命令执行。";
      case "compaction_disabled":
        return "压缩策略已关闭，无法手动压缩。";
      case "compaction_conflict":
        return "当前上下文无法安全压缩。";
      case "quota_exceeded":
        return "运行配额已用尽，命令没有执行。";
      case "request_id_conflict":
        return "requestId 已用于另一条命令或参数。";
      case "command_in_progress":
        return "同一 requestId 的命令仍在执行。";
      default:
        break;
    }
    if (status === 403) {
      return error instanceof KeelApiError && error.requiredKey
        ? `权限不足：需要 ${error.requiredKey}`
        : `没有执行 /${name} 的权限。`;
    }
    if (status === 409) return `命令冲突：${errorMessageOf(error)}`;
    return `命令执行失败：${errorMessageOf(error)}`;
  }

  // ---- plugins & triggers -------------------------------------------------

  async loadPlugins() {
    if (this.pluginsLoading()) return;
    // This read owns a generation: clearSessionState bumps it, so a 200 that
    // resolves after logout/401 cannot restore the previous account's plugin
    // inventory or trigger status.
    const token = ++this.pluginsToken;
    this.pluginsLoading.set(true);
    this.pluginsError.set(null);
    this.pluginsErrorStatus.set(null);
    this.triggersError.set(null);
    try {
      const client = this.pluginClient ?? this.client;
      // The inventory is the page's data; trigger status is a separate read
      // with a different permission (trigger.read). A viewer holds plugin.read
      // but not trigger.read: the page must still show the inventory, with the
      // trigger section degraded, instead of claiming "no permission to read
      // plugins".
      const plugins = await client.plugins();
      if (token !== this.pluginsToken) return;
      this.plugins.set(plugins);
      try {
        const triggers = await client.triggers();
        if (token !== this.pluginsToken) return;
        this.triggers.set(triggers.triggers ?? []);
      } catch (error) {
        if (token !== this.pluginsToken) return;
        this.triggers.set([]);
        this.triggersError.set(messageOf(error));
      }
    } catch (error) {
      if (token !== this.pluginsToken) return;
      // A failed read must not leave the previous account's inventory on
      // screen: the pane would show stale counts while suppressing the error
      // (403) or its retry (503). Drop the cache with the failure.
      this.plugins.set(null);
      this.pluginsError.set(messageOf(error));
      this.pluginsErrorStatus.set(error instanceof KeelApiError ? error.status : null);
    } finally {
      // A stale answer must not clear the loading face of the current session's
      // read (or leave it set forever after logout).
      if (token === this.pluginsToken) this.pluginsLoading.set(false);
    }
  }

  /** `POST /v1/triggers/{id}/fire` — a manual fire; the audit result (or the
   * server's refusal) is shown in the trigger's row. */
  async fireTrigger(id: string) {
    if (this.firingTrigger()) return;
    this.firingTrigger.set(id);
    this.fireOutcome.set(null);
    try {
      const result: FireResultView = await this.client.fireTrigger(id, "manual");
      const parts = [
        result.status ? `状态 ${result.status}` : "",
        result.sessionId ? `会话 …${result.sessionId.slice(-8)}` : "",
        result.seq ? `seq ${result.seq}` : "",
        result.deduped ? "已去重" : "",
        result.error ? `错误 ${result.error}` : "",
      ].filter(Boolean);
      this.fireOutcome.set({ triggerId: id, ok: true, text: parts.join(" · ") || "已触发" });
      const refreshed = await this.client.triggers();
      this.triggers.set(refreshed.triggers ?? []);
    } catch (error) {
      this.fireOutcome.set({ triggerId: id, ok: false, text: messageOf(error) });
    } finally {
      this.firingTrigger.set(null);
    }
  }

  // ---- host seams ---------------------------------------------------------

  /** Host seam (change keel-embeddable-chat-view): install the transport an
   * embedded ChatView reads/writes, without the app's page-route boot.
   *
   * The host owns authentication: a native shell either shares the kernel's
   * session cookies or supplies a `fetch` that adds them. The store then reads
   * the session list through the same `KeelHttp` the app uses, so every chat
   * read/write (events, commands, decisions, team tasks, subagents) follows
   * the injected origin. No transport keeps the app's own.
   *
   * One ChatView per NSH engine: the store is a process singleton and an
   * embedded NSH view is its own engine. */
  installChatTransport(options: { baseUrl?: string; fetch?: FetchLike } = {}): void {
    this.detectToken += 1;
    // Every read already launched through the old origin is fenced off before
    // any new one starts: the transport generation (identity-access), whoami,
    // plugins and the session list each get bumped so their late answers drop
    // instead of committing the previous origin's facts on the replacement.
    this.transportGeneration += 1;
    // A request in flight on the old client carries the session epoch it was
    // sent under. Installing a replacement is a change of transport authority,
    // not a logout: advance the epoch *before* the new client can read, so the
    // old client's late 401 is fenced at both its own handler (http.ts captures
    // the epoch at send time) and the store handler below. Identity and
    // permissions stay untouched; the restarted stream captures this new epoch
    // for its next attempt and a 401 on the replacement still gates.
    this.sessionEpoch += 1;
    this.identityReadToken += 1;
    this.pluginsToken += 1;
    this.pluginsLoading.set(false);
    this.sessionsToken += 1;
    this.sessionsLoad = null;
    this.sessionsTrailing = false;
    const http = new KeelHttp(options.baseUrl ?? apiBase(), options.fetch);
    this.probeClient = http;
    this.http = http;
    this.client = http;
    this.mode.set("http");
    this.installUnauthorized(http);
    // The decision push speaks for the transport it was opened on too (its
    // fetch and bearer). Stop it and resubscribe on the replacement; the new
    // stream's snapshot replaces the projection without ending the session.
    this.stopDecisionStream();
    const decisionSession = this.activeId();
    if (decisionSession) {
      this.startDecisionStream(decisionSession);
      // The replacement's connecting window is a fallback window like any
      // other (same as openSession): if its fetch hangs before headers the
      // stream cannot report non-live again, so arm the journal poll from the
      // current view right away. The stream's first live frame stops it; a
      // deployment that cannot serve the stream keeps the poll armed.
      const view = this.conversation();
      if (view) this.syncDecisionPoll(decisionSession, view);
    }
    // The running stream speaks for the transport it was opened on (its fetch
    // and its bearer). Restart it on the replacement without ending its
    // session: queued facts are kept, the old connection is fenced by its own
    // epoch, and the first open runs one full catch-up for the gap. Without
    // the loaded module a close leaves the app consistent.
    if (this.identityStreamRestarter) this.identityStreamRestarter();
    else this.identityStreamCloser?.();
    // Resume the invalidation stream on the replacement transport when a
    // signed-in session already holds app.read; sync stops at the gate when it
    // does not, so an anonymous install stays quiet.
    this.identityStreamStarter?.();
    void this.refreshSessions();
  }

  /** Host seam (change keel-embeddable-board-view, slice B0): install the
   * dedicated transport an embedded BoardView reads/writes, without the app's
   * page-route boot or the chat transport.
   *
   * A native host supplies `baseUrl` and a `fetch` that adds its credentials.
   * The dedicated `KeelHttp` is attached only through `boardStore.setTransport`
   * so every `/v1/board/*` read, write and SSE stream follows the injected
   * origin; it is never `store.http`/`store.client`, never the chat transport's
   * generations/epoch, and never wires `installUnauthorized` — a board 401
   * stays board-local (the board shows its own error/auth face and `store.auth`
   * and the sibling ChatView session are untouched). Identity/permissions are
   * read through that same client (`whoami`): success applies identity and
   * effective permissions, failure fails closed (`resetPermissions()`) and sets
   * the error phase.
   *
   * One BoardView per NSH engine: the store is a process singleton and an
   * embedded NSH view is its own engine. */
  async installBoardTransport(options: { baseUrl?: string; fetch?: FetchLike } = {}): Promise<void> {
    const token = ++this.boardTransportToken;
    this.boardTransportPhase.set("loading");
    this.boardTransportError.set(null);
    const http = new KeelHttp(options.baseUrl ?? apiBase(), options.fetch, { ambientToken: false });
    this.boardTransportInstalled = true;
    boardStore.setTransport(http);
    boardStore.reset();
    try {
      const me = await http.whoami();
      if (token !== this.boardTransportToken) return;
      this.identity.set(me);
      setEffectivePermissions(me.permissions, me.isSuperAdmin);
      this.boardTransportPhase.set("ready");
    } catch (error) {
      if (token !== this.boardTransportToken) return;
      // Fail closed: a whoami answer is the only proof of what the caller may
      // see, so a network/5xx/401 failure clears identity/permissions rather
      // than leaving a previous account's set loaded.
      this.identity.set(null);
      resetPermissions();
      this.boardTransportError.set(messageOf(error));
      this.boardTransportPhase.set("error");
    }
  }

  /** Host seam (change keel-embeddable-board-view, slice B0): tear down the
   * BoardView transport. Bumping the generation drops a late whoami answer so
   * a stale `"ready"` can never survive an unmount/remount or prop removal. */
  uninstallBoardTransport(): void {
    const installed = this.boardTransportInstalled;
    this.boardTransportInstalled = false;
    this.boardTransportToken += 1;
    boardStore.stopLive();
    boardStore.closeThread();
    boardStore.reset();
    if (installed) boardStore.setTransport(null, { detach: true });
    this.boardTransportPhase.set("idle");
    this.boardTransportError.set(null);
  }

  // ---- test seams ---------------------------------------------------------

  /** Test/host seam: install the transport a harness answers in memory. The
   * real `KeelHttp` parsing runs (headers, CSRF, error mapping); only `fetch`
   * is stubbed. `null` restores a plain live client. */
  useHTTPForTest(http: KeelHttp | null): void {
    this.detectToken += 1; // the boot probe must not overwrite the harness state
    this.probeClient = http;
    this.http = http;
    this.client = http ?? new KeelHttp(apiBase());
    this.mode.set("http");
    if (http) this.installUnauthorized(http);
  }

  /** Test only: forget the auth/identity state so a case starts at the gate. */
  resetAuthForTest(): void {
    this.detectToken += 1;
    this.clearSessionState();
    this.auth.set("unknown");
    this.authError.set(null);
    this.authDenied.set(false);
    this.authNotice.set(null);
    this.authRetryAfter.set(null);
    this.localMode.set(false);
    this.localAdmin.set(false);
    this.localEntryAvailable.set(false);
    this.localLogoutPending.set(false);
    this.nativeShell.set(isNativeShell());
    rememberLocalLogoutPending(false);
    this.mode.set("http");
  }

  /** Test only: play a native-shell launch where no launcher environment is
   * present (headless/TUI tests). The product never calls this: the flag is
   * computed from `native-origin.ts` at construction and has no user input. */
  setNativeShellForTest(native: boolean): void {
    this.nativeShell.set(native);
  }

  /** Test only: cancel the boot probe and settle as a live service. A harness
   * owns its own transport and permissions; a late probe answer must not reset
   * them (the probe checks its token after every await). */
  skipBootForTest(): void {
    this.detectToken += 1;
    this.mode.set("http");
    this.sessionsLoading.set(false);
  }

  /** Test only: fold a listing through the real merge path (promotion, finish
   * and stale-position cases). */
  mergeSessionsForTest(rows: SessionSummary[]): void {
    this.mergeSessions(rows);
  }

  /** Test/evidence seam: how many list refresh timers were scheduled. A
   * snapshot control replay must not schedule one; a live event does. */
  refreshSchedulesForTest(): number {
    return this.refreshScheduleCount;
  }

  /** Test only: deliver one event through the opened session's live stream
   * path, exactly as the SSE tap does. attach() hydration is a snapshot
   * projection (`core.ts`) and forwards only its control facts here, so this
   * seam is the live path alone. */
  applyLiveEventForTest(event: WireEvent): void {
    this.onLiveEvent(event);
  }

  /** Test only: the decision announcements already made (`<session>:<id>`).
   * Both discovery paths (live event, journal projection) record here, so a
   * test can prove a journal-discovered question is announced exactly once. */
  announcedDecisionsForTest(): string[] {
    return [...this.notifiedDecisions];
  }

  /** Test only: the active decision stream's state ("live" means the journal
   * poll is not the live path). */
  decisionStreamStateForTest(): DecisionStreamState {
    return this.decisionStreamState;
  }

  /** Test only: cancel a scheduled list refresh so a case owns the merge. */
  clearRefreshTimerForTest(): void {
    if (this.refreshTimer !== undefined) {
      clearTimeout(this.refreshTimer);
      this.refreshTimer = undefined;
    }
  }

  /** Test/host seam: answer the identity/access surface without a network.
   * `null` restores the app's own transport. */
  setIdentityTransport(client: IdentityApi | null): void {
    this.identityClient = client;
  }

  /** The identity/access transport in force, or null when the transport does
   * not serve that surface (the pages then say so instead of inventing rows). */
  identityApi(): IdentityApi | null {
    const client = this.identityClient ?? this.client;
    return typeof client.listAccounts === "function" ? (client as IdentityApi) : null;
  }

  /** The live transport's streaming seam for GET /v1/identity/events. The
   * fixture and a hand-written test IdentityApi do not expose it, so the
   * stream module simply stays off there. */
  identityStreamTransport(): { url(path: string): string; transport(): FetchLike } | null {
    const client = this.identityClient ?? this.client;
    const candidate = client as unknown as { url?: unknown; transport?: unknown };
    if (typeof candidate.url !== "function" || typeof candidate.transport !== "function") return null;
    return candidate as { url(path: string): string; transport(): FetchLike };
  }

  /** The session manifest (`GET /v1/sessions/{id}/files`) or `null` when this
   * transport has none. The run surface's task panel reads it beside the task
   * projection, so a file's `lastTaskId` attribution and `hash` come from the
   * manifest the file plugin wrote — never from a guessed link or digest. The
   * query is the route's path-cursor page. It reads through the same identity
   * seam as the panel, so a harness/fixture transport answers it exactly like
   * the live one. */
  async sessionFileManifest(sessionId: string, query?: SessionFilesQuery): Promise<SessionFilesView | null> {
    const client = this.identityApi();
    if (!client?.sessionFiles) return null;
    return await client.sessionFiles(sessionId, query);
  }

  /** The external run projection (`GET
   * /v1/sessions/{id}/external/projection`) or `null` when this transport has
   * none. The once-per-record cache is `data/oar.ts`; the store only names the
   * seam, so a harness answers it exactly like the live one. A transport
   * without the surface is not an error path of its own: the conversation keeps
   * its text row. */
  async externalProjection(sessionId: string): Promise<ExternalProjectionView | null> {
    const client = this.identityApi();
    if (!client?.externalProjection) return null;
    return await client.externalProjection(sessionId);
  }

  /** identity-stream.ts installs its stop function here; `null` clears it. */
  setIdentityStreamCloser(closer: (() => void) | null): void {
    this.identityStreamCloser = closer;
  }

  /** identity-stream.ts installs its transport-replacement restart here. The
   * swap must not look like a logout: the queued facts stay queued and the
   * replacement performs one full catch-up on its first successful open. */
  setIdentityStreamRestarter(restarter: (() => void) | null): void {
    this.identityStreamRestarter = restarter;
  }

  /** The transport generation in force. A chapter that reads through
   * `identityApi()` captures it at load start; a transport swap bumps it, so a
   * read launched on the old origin drops its answer instead of committing it
   * on the replacement. */
  currentTransportGeneration(): number {
    return this.transportGeneration;
  }

  /** identity-stream.ts installs its sync function here; the store calls it
   * after every whoami answer, so a permission change starts/stops the stream
   * on any route (settings, plugins, workspace), not only inside the books
   * shell. */
  setIdentityStreamStarter(starter: (() => void) | null): void {
    this.identityStreamStarter = starter;
  }

  /** A chapter module registers its clearSession here. Registration is
   * idempotent per function, so a module can call it at load without a
   * duplicate teardown on the next logout. */
  registerSessionClearer(clearer: () => void): void {
    if (!this.sessionClearers.includes(clearer)) this.sessionClearers.push(clearer);
  }

  /** The session epoch every client compares against. The store owns it so it
   * spans transport replacements; the identity stream captures it when it opens
   * and reports its own 401 against that captured value. */
  currentSessionEpoch(): number {
    return this.sessionEpoch;
  }

  /** The invalidation stream answers a 401 outside KeelHttp's request path
   * (it streams a body), so it reports the expired session here: close every
   * local trace and return to the login gate, exactly like a 401 from a route.
   *
   * `epoch` is the session the stream was opened under. A 401 from a stream
   * whose epoch has since been superseded (an account switch, a transport
   * replacement that advanced the session, or a logout) describes a session
   * nobody holds anymore: it must be a no-op, or a held old stream would clear
   * the replacement session. A stream opened under the live epoch still clears
   * — that is the current session's own token being revoked. */
  identityStreamUnauthorized(epoch: number): void {
    if (epoch !== this.sessionEpoch) return;
    if (this.auth() === "unknown") return;
    this.clearSessionState();
    this.auth.set("required");
    this.authNotice.set(t("auth.notice.sessionExpired"));
  }

  /** Test/host seam: answer the local self-update surface without a network.
   * `null` restores the app's own transport. */
  setUpdateTransport(client: UpdateApi | null): void {
    this.updateClient = client;
  }

  /** The transport the update card calls: the test seam or the live client. */
  updateApi(): UpdateApi {
    return this.updateClient ?? this.client;
  }

  /** Test/host seam: answer the skill library without a network. `null`
   * restores the app's own transport. */
  setSkillsTransport(client: SettingsApi | null): void {
    this.skillsClient = client;
  }

  private skillsApi(): SettingsApi {
    return this.skillsClient ?? this.client;
  }

  /** Test/host seam: answer the plugin and trigger reads without a network.
   * `null` restores the app's own transport. */
  setPluginTransport(client: PluginTransport | null): void {
    this.pluginClient = client;
  }

  /** Test/host seam: answer the board without a network. `null` restores the
   * app's own transport. */
  setBoardTransport(client: BoardApi | null): void {
    this.boardClient = client;
  }

  /** Test/host seam: answer the command catalog/execution without a network.
   * `null` restores the app's own transport. */
  setCommandTransport(client: CommandTransport | null): void {
    this.commandClient = client;
  }

  /** Test/host seam: clear pending destructive commands and their timers
   * (sessionStorage included). */
  resetCommandStateForTest(): void {
    this.clearPendingCommands();
    this.commandExecuting.set(null);
  }

  /** Test/host seam: the reload path — drop the in-memory pending set and
   * timers, keep sessionStorage, restore this session from it. */
  simulateCommandReloadForTest(sessionId: string): void {
    for (const key of [...this.pendingTimers.keys()]) this.stopPendingTimers(key);
    this.pendingCommands.clear();
    this.pendingReplayAttempts.clear();
    this.pendingResendAttempts.clear();
    this.pendingReplayInFlight.clear();
    this.restorePendingCommands(sessionId);
  }

  /** The board transport in force, or null when this transport does not serve
   * the surface (the page then says so instead of rendering invented rows).
   * The fixture and `KeelHttp` both implement it. */
  boardApi(): BoardApi | null {
    const client = this.boardClient ?? this.client;
    return typeof client.boardTasks === "function" ? (client as BoardApi) : null;
  }

  private resetSettingsState() {
    this.settings.set(null);
    this.settingsError.set(null);
    this.settingsIssues.set([]);
    this.settingsConflict.set(null);
    this.settingsSavedSummary.set(null);
    this.providers.set([]);
    this.providersIssues.set([]);
    this.providersError.set(null);
    this.models.set([]);
    this.modelIssues.set([]);
    this.modelsError.set(null);
    this.enforcement.set(null);
    this.registryLoaded.set(false);
    this.secrets.set([]);
    this.secretsError.set(null);
    this.secretsActionError.set(null);
    this.checkpointPolicy.set(null);
    this.checkpointPolicySessionId.set("");
    this.checkpointPolicyError.set(null);
    this.checkpointPolicyErrorStatus.set(null);
    this.plugins.set(null);
    this.pluginsError.set(null);
    this.pluginsErrorStatus.set(null);
    this.triggers.set([]);
    this.fireOutcome.set(null);
    this.resetStorageState();
  }

  /** True while a session-list read is in flight. The identity stream counts
   * this as loaded: the fact is queued as a trailing re-read instead of being
   * dropped before the first load finishes. */
  sessionsReading(): boolean {
    return this.sessionsLoad !== null;
  }

  async refreshSessions() {
    if (this.mode() === "checking") return;
    if (this.mode() === "offline") {
      // The list's 重试 is a connection retry, not a re-read of nothing: probe
      // again, and read the list when the probe lands on a live service.
      await this.detect();
      return;
    }
    // Concurrent callers share one read: a coalesced `all` fact while the
    // initial list read is in flight must not start a second request, but it
    // must not be dropped either. It sets a trailing flag; the in-flight read
    // runs once more when it settles, so a change made during the first read
    // is still observed. A read started under another epoch is never shared:
    // its answer is fenced off, so this caller starts its own read instead.
    if (this.sessionsLoad) {
      if (this.sessionsLoadEpoch === this.sessionEpoch) {
        this.sessionsTrailing = true;
        return this.sessionsLoad;
      }
      this.sessionsToken += 1;
      this.sessionsLoad = null;
      this.sessionsTrailing = false;
    }
    const token = ++this.sessionsToken;
    const epoch = this.sessionEpoch;
    this.sessionsLoadEpoch = epoch;
    const read = this.doRefreshSessions(token, epoch);
    let wrapped: Promise<void>;
    wrapped = read.finally(() => {
      // A later account's read (or a logout) owns the fields now; this
      // settling promise must not clear or queue on its behalf.
      if (this.sessionsLoad !== wrapped) return;
      this.sessionsLoad = null;
      if (this.sessionsTrailing) {
        this.sessionsTrailing = false;
        void this.refreshSessions();
      }
    });
    this.sessionsLoad = wrapped;
    return wrapped;
  }

  private async doRefreshSessions(token: number, epoch: number): Promise<void> {
    // Both the read token and the session epoch must still be current when the
    // answer lands. The token alone is not enough: a sign-in bumps the epoch
    // without necessarily starting a new read, and an old account's 401 must
    // never gate the session that sign-in opened.
    const live = (): boolean => token === this.sessionsToken && epoch === this.sessionEpoch;
    try {
      // One server page is capped at 200 (`maxSessionsLimit`). The roster's
      // per-group paging slices that projection; a deployment with more than
      // one page needs the server's `after` cursor, which this client does not
      // yet surface (tracked in the change's follow-ups).
      const rows = await this.client.listSessions(200);
      if (!live()) return;
      this.mergeSessions(rows);
      this.sessionsLoaded.set(true);
      this.sessionsError.set(null);
      void this.enrich(rows);
    } catch (error) {
      if (!live()) return;
      if (error instanceof KeelApiError && error.status === 401) {
        // The session expired: back to the login gate instead of an error list.
        this.auth.set("required");
        this.sessionsError.set(null);
      } else if (error instanceof KeelApiError && error.status === 403) {
        // Authenticated but not allowed to read sessions. This is a permission
        // face, not an expired login: keep the account signed in and say what
        // is missing (`session.read`), with no attachment or session content.
        this.sessionsError.set(`无权限读取会话（缺少 ${error.requiredKey ?? "session.read"}）。`);
      } else {
        this.sessionsError.set(messageOf(error));
      }
    } finally {
      // A stale answer belongs to a previous account and must not clear the
      // current read's loading face.
      if (live()) this.sessionsLoading.set(false);
    }
  }

  /** Fold a server listing into the visible order without reshuffling it: a
   * refresh carries state changes, not a new sort. Rows already on screen keep
   * their place (updated in place) and their object reference when unchanged;
   * only rows never seen before are inserted, at the top, newest first (C5).
   * An unchanged answer writes nothing (no signal tick, no row re-render). */
  private mergeSessions(incoming: SessionSummary[]) {
    const current = this.sessions();
    const next = mergeSessionRows(current, incoming);
    if (next !== current) this.commitSessions(next);
    this.pruneEnrichedMemo(next);
    this.syncActiveFreezeFromList();
  }

  /** Drop memo entries for rows no longer in the listing or whose `lastSeq`
   * moved, so a row that leaves and later returns with the same lastSeq is
   * enriched again (its preview, title and badge are client-derived; the
   * listing carries none of them), and the memo never holds more than one
   * entry per listed session. */
  private pruneEnrichedMemo(rows: SessionSummary[]): void {
    if (this.enrichedSeq.size === 0) return;
    const live = new Map(rows.map((row) => [row.sessionId, row.lastSeq]));
    for (const [sessionId, seq] of [...this.enrichedSeq.entries()]) {
      if (!live.has(sessionId) || live.get(sessionId) !== seq) this.enrichedSeq.delete(sessionId);
    }
  }

  /** Test/evidence seam: number of live enrichment memo entries (one per listed
   * session at most). */
  enrichedMemoSizeForTest(): number {
    return this.enrichedSeq.size;
  }

  /** Write the sessions signal and count the tick for tests/evidence (the only
   * place list writes go through, so the count is the real signal-tick count). */
  private commitSessions(next: SessionSummary[]): void {
    this.sessionsTick += 1;
    this.sessions.set(next);
  }

  /** Test/evidence seam: how many `sessions` signal writes happened (a row
   * rebuild or a whole-list refresh bumps it; a merge that changed nothing
   * does not). */
  sessionsWritesForTest(): number {
    return this.sessionsTick;
  }

  /** Fill title/summary from the tail of the log when the list endpoint does
   * not carry them (the API spec only requires ids and timestamps). A row whose
   * enrichment input (its `lastSeq` and server fields) did not move since the
   * last tail read is skipped: an unchanged refresh issues no second read. */
  private async enrich(rows: SessionSummary[]) {
    const tail = this.client.tail?.bind(this.client);
    if (!tail) return;
    const token = this.sessionsToken;
    const epoch = this.sessionEpoch;
    const live = (): boolean => token === this.sessionsToken && epoch === this.sessionEpoch;
    for (const row of rows.slice(0, 12)) {
      // The tail read fills what the listing lacks and keeps the badge honest.
      // A row that is not running-like and already carries its title, preview
      // and badge answer is complete: reading its tail again would be a
      // request per refresh for nothing.
      if (row.title && row.lastMessage && row.pendingDecision !== undefined && !runningLike(row.runStatus)) continue;
      const memoKey = row.lastSeq !== undefined ? row.sessionId : null;
      if (memoKey !== null && this.enrichedSeq.get(memoKey) === row.lastSeq) continue;
      try {
        const events = await tail(row.sessionId, row.lastSeq ?? 0, 8);
        if (!live()) return;
        if (memoKey !== null && row.lastSeq !== undefined) this.enrichedSeq.set(memoKey, row.lastSeq);
        if (!events.length) continue;
        const firstUser = events.find((event) => event.kind === "user.message");
        const last = [...events].reverse().find((event) => event.kind !== "run.finished") ?? events[events.length - 1];
        const payload = payloadOf(last);
        const summary =
          asString(payload.text) ??
          textOf(contentOf(payload)) ??
          asString(payload.question) ??
          asString(payload.toolName) ??
          "";
        // Never a raw id as a title (C1): an unnamed session stays unnamed and
        // the list renders "新会话 + 时间" instead.
        const title = firstUser ? textOf(contentOf(payloadOf(firstUser))).slice(0, 32) : undefined;
        const pending = pendingDecisionIn(events);
        this.patchSession(row.sessionId, {
          ...(row.title ?? title ? { title: row.title ?? title } : {}),
          ...(row.lastMessage ?? summary ? { lastMessage: row.lastMessage ?? summary.slice(0, 90) } : {}),
          lastSeq: Math.max(row.lastSeq ?? 0, last.seq),
          ...(pending !== undefined ? { pendingDecision: pending } : {}),
        });
      } catch {
        /* enrichment is best-effort */
      }
    }
  }

  /** Replace only the patched row, and skip the write when every patched field
   * already equals the row's value. The open session's engine notifies on
   * every partial token and hydration step; without the equality guard each
   * notify rewrote the whole list array and re-ran every row's bindings.
   * `pendingDecision` is a boolean badge: `undefined` (never enriched) and
   * `false` are the same "not waiting" fact for that write. */
  private patchSession(sessionId: string, patch: Partial<SessionSummary>) {
    const current = this.sessions();
    const index = current.findIndex((row) => row.sessionId === sessionId);
    if (index < 0) return;
    const row = current[index];
    const keys = Object.keys(patch) as (keyof SessionSummary)[];
    const sameValue = (key: keyof SessionSummary): boolean =>
      key === "pendingDecision"
        ? Boolean(row[key]) === Boolean(patch[key])
        : row[key] === patch[key];
    if (keys.every(sameValue)) return;
    const next = current.slice();
    next[index] = { ...row, ...patch };
    this.commitSessions(next);
  }

  /** Keep the open session's lock in step with the list projection (the
   * identity `sessions` event refreshes the list; this transfers the row's
   * freeze metadata to the open surface without a second read). Skip the
   * signal write when the derived state equals the current one. */
  private syncActiveFreezeFromList(): void {
    const id = this.activeId();
    if (!id) return;
    const row = this.sessions().find((candidate) => candidate.sessionId === id);
    if (!row) return;
    const next = freezeOfSummary(row);
    if (!sameFreeze(this.sessionFreeze(), next)) this.sessionFreeze.set(next);
  }

  /** The open session's last queue fact (a 202 admission's position/ETA). The
   * header uses it to say 排队中 instead of projecting an idle conversation.
   * It is only reported while the row still says queued: a promoted run may
   * keep the old fact for a refresh tick, and the header must not prefer it
   * over the server's newer status. */
  activeQueue(): QueueFacts | undefined {
    const id = this.activeId();
    if (!id) return undefined;
    const row = this.sessions().find((candidate) => candidate.sessionId === id);
    return queuedRunStatus(row?.runStatus) ? row?.queue : undefined;
  }

  /** The open session's durable freeze projection. */
  activeFreeze(): SessionFreezeState {
    return this.sessionFreeze();
  }

  /** Is a session frozen? The open session uses its own authoritative read;
   * any other row uses the list projection. */
  sessionFrozen(sessionId?: string): boolean {
    const id = sessionId ?? this.activeId();
    if (!id) return false;
    if (id === this.activeId()) return this.sessionFreeze().frozen;
    return this.sessions().find((row) => row.sessionId === id)?.frozen === true;
  }

  private applySessionFreeze(sessionId: string, incoming: SessionFreezeState): void {
    const existing = this.activeId() === sessionId
      ? this.sessionFreeze()
      : freezeOfSummary(this.sessions().find((candidate) => candidate.sessionId === sessionId));
    const state = reconcileFreeze(existing, incoming);
    if (this.activeId() === sessionId && !sameFreeze(this.sessionFreeze(), state)) this.sessionFreeze.set(state);
    // Explicit keys (including undefined) so an unfreeze clears the old actor,
    // reason and time instead of leaving them on the row.
    this.patchSession(sessionId, {
      frozen: state.frozen,
      frozenAt: state.frozenAt,
      frozenByAccountId: state.frozenByAccountId,
      frozenByDisplayName: state.frozenByDisplayName,
      freezeReason: state.freezeReason,
    });
  }

  /** A 409 `session_frozen` is the read-only lock, not a permission denial.
   * Flip the open surface to frozen and re-read the actor/reason; the caller
   * must not replace the readable transcript with a permission face. */
  private handleFrozenRefusal(sessionId: string, error: unknown): boolean {
    if (!(error instanceof KeelApiError) || error.status !== 409 || error.code !== "session_frozen") {
      return false;
    }
    const current = this.activeId() === sessionId
      ? this.sessionFreeze()
      : freezeOfSummary(this.sessions().find((row) => row.sessionId === sessionId));
    this.applySessionFreeze(sessionId, { ...current, frozen: true });
    void this.loadPendingInputs(sessionId);
    return true;
  }

  /** Freeze one session. The server is authoritative; on success the open
   * surface and the list row flip immediately, and the identity stream will
   * reconcile every other client. */
  async freezeSession(sessionId: string, reason: string): Promise<SessionFreezeResult> {
    const write = this.client.freezeSession;
    if (!write) throw new Error("当前传输不支持冻结会话");
    const result = await write.call(this.client, sessionId, reason);
    this.applySessionFreeze(sessionId, freezeOfResult(result));
    void this.refreshSessions();
    return result;
  }

  /** Unfreeze one session. A lower-authority refusal rejects with the
   * server's KeelApiError; callers keep the frozen view and show it inline. */
  async unfreezeSession(sessionId: string, reason: string): Promise<SessionFreezeResult> {
    const write = this.client.unfreezeSession;
    if (!write) throw new Error("当前传输不支持解除冻结");
    const result = await write.call(this.client, sessionId, reason);
    this.applySessionFreeze(sessionId, freezeOfResult(result));
    void this.refreshSessions();
    return result;
  }

  /** The open session's access mode write (change
   * keel-composer-model-context-access, #745). The server is authoritative:
   * the signal only carries the persisted value the server echoed; a refusal
   * or failure rejects and leaves the previous value in place. */
  async setSessionAccessMode(accessMode: SessionAccessMode): Promise<SessionAccessMode> {
    const sessionId = this.activeId();
    if (!sessionId) throw new Error(t("composer.accessMode.error.noSession"));
    const write = this.client.setSessionAccessMode;
    if (!write) throw new Error(t("composer.accessMode.error.unsupported"));
    this.sessionAccessModeSaving.set(true);
    try {
      const result = await write.call(this.client, sessionId, accessMode);
      if (this.activeId() === sessionId) this.sessionAccessMode.set(result.accessMode);
      return result.accessMode;
    } finally {
      this.sessionAccessModeSaving.set(false);
    }
  }

  /** Test/host seam: install the access mode for a fixture transport (the
   * fixture has no HTTP route; the TUI/evidence transport calls this). */
  applySessionAccessModeForTest(sessionId: string, mode: SessionAccessMode | null): void {
    if (this.activeId() !== sessionId) return;
    this.sessionAccessModeLoadError.set(null);
    this.sessionAccessMode.set(mode);
    this.sessionAccessModeLoaded.set(true);
  }

  /** Test/host seam: install a failed open-session access-mode read (an
   * error face with retry, distinct from the unsupported face). */
  applySessionAccessModeLoadErrorForTest(sessionId: string, message: string | null): void {
    if (this.activeId() !== sessionId) return;
    this.sessionAccessMode.set(null);
    this.sessionAccessModeLoadError.set(message);
    this.sessionAccessModeLoaded.set(true);
  }

  async openSession(sessionId: string) {
    // Any entry that opens a session leaves the draft/detail faces first —
    // including an already-active session (they were covering it).
    for (const clear of this.sessionEntryClearers) clear();
    if (this.route() !== "workspace") this.openChapter("workspace");
    else if (this.routeObjectId() !== null) this.closeBot();
    if (this.activeId() === sessionId) return;
    const token = ++this.openToken;
    this.closeStream();
    this.resetCommands();
    this.activeId.set(sessionId);
    this.sessionFreeze.set(freezeOfSummary(this.sessions().find((row) => row.sessionId === sessionId)));
    this.sessionAccessMode.set(null);
    this.sessionAccessModeSaving.set(false);
    this.sessionAccessModeLoaded.set(false);
    this.sessionAccessModeLoadError.set(null);
    // A reload / a switch back to this session restores the destructive
    // commands this tab still owes an answer to (their args never reach the
    // server's audit row, so this copy is the only one able to replay).
    this.restorePendingCommands(sessionId);
    // The session's own model selection (kept in memory while the app runs).
    this.sessionSelection.set(this.sessionSelections.get(sessionId) ?? null);
    // The header's model chip shows the session's choice against the tenant
    // default: read the effective document once.
    if (!this.settings()) void this.loadModelsSettings();
    this.connection.set({ status: "connecting", lastSeq: 0 });
    this.partial.set(undefined);
    this.decisionDeadlines.set({});
    // The banner belongs to the session that produced it (C6); a dismissal is
    // per opening — coming back shows the session's newest state again.
    if (this.turnError()?.sessionId !== sessionId) this.turnError.set(null);
    this.dismissedTurnError = null;
    this.answered = new Set();
    // The journal projection belongs to this opening: the first read applies
    // every row, later polls only the rows that moved.
    this.appliedDecisions = new Map();
    this.decisionSeqs = new Map();
    const engine = createCoreEngine(sessionId);
    this.engine = engine;
    this.unsubscribeEngine = engine.subscribe(() => {
      const view = engine.view();
      this.windowState.set(engine.windowState());
      this.conversation.set(view);
      this.busy.set(view.busy);
      this.stopping.set(view.stopping);
      this.connection.set(view.connection);
      this.partial.set(engine.partialText());
      // The frozen set follows the projection: it is derived there from the
      // server's markers (and primed by the `pendingInputs[]` read), so a live
      // edit/withdraw cannot leave the store's set stale.
      this.frozenInputs.set(view.queue.filter((item) => item.frozen === true).map((item) => item.requestId));
      this.syncTurnError(sessionId, view);
      // The pre-hydrate `connecting` view has no decisions yet: patching its
      // empty `waitingIn` would flip the row's badge (derived from the listing
      // tail) to false and back on the next notify, rebuilding the row twice
      // on every open of a session whose snapshot holds an open decision. Keep
      // the existing badge until the view is hydrated.
      if (view.connection.status !== "connecting") {
        this.patchSession(sessionId, { pendingDecision: waitingIn(view) });
      }
      this.syncDecisionPoll(sessionId, view);
    });
    try {
      const detach = await engine.attach(
        this.client.source(sessionId),
        this.showPartials(),
        (event, origin) => {
          if (token === this.openToken) this.onLiveEvent(event, origin);
        },
      );
      if (token !== this.openToken) {
        detach();
        return;
      }
      this.unsubscribeStream = detach;
      this.windowState.set(engine.windowState());
      this.conversation.set(engine.view());
      // The live decision push starts only after history is hydrated (a
      // decision applied before hydrate() would be reset by it). The stream is
      // the primary source; the journal read below is both the older-deployment
      // path and the first fallback while the stream is still connecting.
      this.startDecisionStream(sessionId);
      // A session opened while a turn is already parked (a reload, a switch
      // back) starts the journal poll from the first view, not from the next
      // engine notification.
      this.syncDecisionPoll(sessionId, engine.view());
      void this.syncDecisions(sessionId);
      // The pending card stack is a server projection with no other committed
      // representation: read it once on open (and only for this opening). The
      // read is awaited so an open session already owns its queue (the card
      // stack is part of the opening, not a later enrichment).
      await this.loadPendingInputs(sessionId, token);
    } catch (error) {
      if (token !== this.openToken) return;
      this.notice.set({ tone: "danger", text: `打开会话失败：${messageOf(error)}` });
      this.connection.set({ status: "closed", lastSeq: 0 });
    }
  }

  /** Announce one open decision once (C13): the notification and the approval
   * cue, plus the session row's pending badge. Both discovery paths call it —
   * the live `decision` event and the journal projection — so a question the
   * host discovers in the journal is not silently drawn (issue #116 review).
   * `decisionId` may be empty on a legacy live event; the question is then the
   * dedupe key, exactly as before. */
  private announceDecision(sessionId: string, decisionId: string | undefined, question: string) {
    this.patchSession(sessionId, { pendingDecision: true });
    const key = `${sessionId}:${decisionId || question}`;
    if (this.notifiedDecisions.has(key)) return;
    this.notifiedDecisions.add(key);
    void notify("Keel · 需要你的审批", question);
    // The system bar's sound preference gates this cue; a silent host
    // (terminal, refused autoplay) simply answers false.
    void playApprovalCue();
  }

  private onLiveEvent(event: WireEvent, origin: TapOrigin = "live") {
    const sessionId = this.activeId();
    if (!sessionId) return;
    // History pages (loadOlder/loadNewer) are not the session's current state:
    // an older page's `session.frozen` is superseded by the tail's newer
    // `session.unfrozen`, and a historic open `decision` is already resolved.
    // Replaying either would freeze an unfrozen session or resurrect a dead
    // question; the tail snapshot and live frames carry the current facts.
    if (origin === "history") return;
    // A snapshot replay is the current tail state, not a new commit: apply its
    // control facts locally but never schedule a list refresh.
    const replay = origin === "snapshot";
    // Freeze events are control facts: they flip the read-only surface and
    // never enter the chat projection. The engine's own projection ignores
    // these kinds, and this handler must not treat them as turn activity.
    if (event.kind === "session.frozen" || event.kind === "session.unfrozen") {
      if (event.kind === "session.unfrozen") {
        this.applySessionFreeze(sessionId, { frozen: false });
      } else {
        const payload = payloadOf(event);
        const at = asString(payload.at);
        const actor = asString(payload.actorAccountId);
        const reason = asString(payload.reason);
        this.applySessionFreeze(sessionId, {
          frozen: true,
          ...(at !== undefined ? { frozenAt: at } : {}),
          ...(actor !== undefined ? { frozenByAccountId: actor } : {}),
          ...(reason !== undefined ? { freezeReason: reason } : {}),
        });
      }
      if (!replay) this.scheduleRefresh();
      return;
    }
    if (event.kind === "decision") {
      const payload = payloadOf(event);
      const status = asString(payload.status);
      const question = asString(payload.question) ?? asString(payload.prompt) ?? "需要你的确认";
      const decisionId = asString(payload.decisionId) ?? asString(payload.id);
      if (decisionId) this.clearDecisionConflict(decisionId);
      // `deadline` (RFC3339 on the product wire) wins; older/fixture payloads
      // name the same fact `timeoutAt`/`expiresAt`. Fall back PER FIELD, not on
      // presence: a payload whose `deadline` is present but unparseable must
      // still use a parseable `timeoutAt`, exactly like the HTTP projection and
      // the journal sync below.
      const projectedDeadline =
        instantOf(payload.deadline) ?? instantOf(payload.timeoutAt) ?? instantOf(payload.expiresAt);
      if (decisionId && projectedDeadline !== undefined) {
        this.decisionDeadlines.update((map) => ({ ...map, [decisionId]: projectedDeadline }));
      }
      if (status === "open" || status === undefined) {
        // One notification per decision (C13): a reconnect replay of the same
        // question must not pop it again.
        this.announceDecision(sessionId, decisionId, question);
      } else {
        this.patchSession(sessionId, { pendingDecision: false });
      }
    }
    if (event.kind === "run.finished") {
      // A creation approval opens inside the turn and is durable in the
      // decision journal, not an event kind. Re-read the journal once the turn
      // settles so the chat surface can draw the card (docs/CHAT-SURFACE.md).
      void this.syncDecisions(sessionId);
    }
    const row = this.sessions().find((candidate) => candidate.sessionId === sessionId);
    const stillQueued = queuedRunStatus(row?.runStatus);
    if (event.kind === "run.finished") {
      if (stillQueued) {
        // A queued run cannot have finished: this is a stale or replayed live
        // event (a stream resume can repeat one) and must not clear the queue
        // fact. The refresh scheduled below reconciles a real promotion.
        this.patchSession(sessionId, { lastSeq: Math.max(row?.lastSeq ?? 0, event.seq) });
      } else {
        this.patchSession(sessionId, {
          runStatus: String(payloadOf(event).stopReason ?? "done"),
          queue: undefined,
          lastSeq: event.seq,
          lastMessageAt: new Date().toISOString(),
          pendingDecision: false,
        });
      }
    } else if (event.kind === "user.message" || event.kind === "assistant.message") {
      if (stillQueued) {
        // A live user/message event can race the queueing input's 202.
        // Neither may pretend the run started or wipe the position/ETA
        // learned from the 202.
        this.patchSession(sessionId, { lastSeq: Math.max(row?.lastSeq ?? 0, event.seq) });
      } else {
        this.patchSession(sessionId, { runStatus: "running", queue: undefined, lastSeq: event.seq });
      }
    }
    if (!replay && event.kind !== "partial") {
      this.scheduleRefresh();
    }
  }

  private scheduleRefresh() {
    this.refreshScheduleCount += 1;
    if (this.refreshTimer !== undefined) clearTimeout(this.refreshTimer);
    this.refreshTimer = setTimeout(() => void this.refreshSessions(), 600) as unknown as number;
  }

  /** Synthesize the `decision` events the chat core consumes from the durable
   * decision journal. The journal is product-layer state (harnessext), not a
   * kernel event kind; the host owns this projection, and a failure only
   * leaves streamed cards in place. */
  private async syncDecisions(sessionId: string) {
    const read = this.client.decisions?.bind(this.client);
    const engine = this.engine;
    if (!read || !engine || this.activeId() !== sessionId) return;
    const token = ++this.decisionSyncToken;
    try {
      const rows = await read(sessionId);
      if (token !== this.decisionSyncToken || this.activeId() !== sessionId || this.engine !== engine) return;
      // The journal's `seq` counts one decision's own entries, not the session
      // ledger's sequence: using it as the row anchor would sort a question
      // opened late in a long session near the top (drawn off-screen). The
      // parked activity is the conversation's tail, so anchor there.
      const anchor = Math.max(1, this.connection().lastSeq);
      for (const row of rows) {
        // The http projection normalizes the deadline spellings into
        // `deadline`; another transport implementing this seam may pass the
        // raw `timeoutAt`/`expiresAt` (and seconds) through. Accept them all.
        const aliases = row as DecisionView & { timeoutAt?: unknown; expiresAt?: unknown };
        const rowDeadline =
          instantOf(aliases.deadline) ?? instantOf(aliases.timeoutAt) ?? instantOf(aliases.expiresAt);
        this.applyDecisionRow(sessionId, row, anchor, rowDeadline);
      }
    } catch {
      /* A decision read is an enhancement: the streamed conversation remains. */
    }
  }

  /** One decision row → the projection's `decision` event. Shared by the
   * journal read, the stream frames and a countdown write's answer, so all
   * three paths dedupe on `status:seq` and carry the same paused/deadline
   * facts. Returns whether the row moved (was applied). */
  private applyDecisionRow(
    sessionId: string,
    row: DecisionView,
    anchor: number,
    deadline: number | undefined = row.deadline,
  ): boolean {
    // A slow journal read must not roll a decision back. The stream's seq and
    // the journal's seq are the same per-decision journal sequence; a lower
    // value is an older state. seq 0 means a legacy writer omitted it, which
    // this guard cannot order — it is applied as before.
    const lastSeq = this.decisionSeqs.get(row.decisionId);
    if (row.seq > 0 && lastSeq !== undefined && row.seq < lastSeq) return false;
    // The deadline map always follows the server, including while paused: a
    // paused row keeps its durable deadline and freezes at `pausedAt`.
    if (deadline !== undefined) {
      this.decisionDeadlines.update((map) => ({ ...map, [row.decisionId]: deadline }));
    }
    const applied = `${row.status}:${row.seq}`;
    if (this.appliedDecisions.get(row.decisionId) === applied) return false;
    const engine = this.engine;
    if (!engine) return false;
    // The row's own transition wins (`question_answered` keeps the decision
    // open and names the locked question); a journal read has no frame type,
    // so the status-derived kind stays the fallback.
    const kind = row.transition
      ? `decision.${row.transition}`
      : row.status === "answered"
        ? "decision.answered"
        : row.status === "timeout"
          ? "decision.timeout"
          : row.status === "cancelled"
            ? "decision.cancelled"
            : "decision";
    engine.applyDecision({
      seq: anchor,
      kind,
      payload: {
        decisionId: row.decisionId,
        ...(row.kind ? { kind: row.kind } : {}),
        question: row.question,
        prompt: row.question,
        ...(row.allowFreeText !== undefined ? { allowFreeText: row.allowFreeText } : {}),
        ...(row.sensitive === true ? { sensitive: true } : {}),
        ...(deadline !== undefined ? { deadline } : {}),
        ...(row.paused !== undefined ? { paused: row.paused } : {}),
        ...(row.pausedAt !== undefined ? { pausedAt: row.pausedAt } : {}),
        options: row.options.map((option) => ({
          optionId: option.optionId,
          id: option.optionId,
          label: option.label,
          ...(option.description ? { description: option.description } : {}),
        })),
        ...(row.questions !== undefined ? { questions: row.questions } : {}),
        ...(row.answers !== undefined ? { answers: row.answers } : {}),
        ...(row.remaining !== undefined ? { remaining: row.remaining } : {}),
        ...(row.skipAllowed !== undefined ? { skipAllowed: row.skipAllowed } : {}),
        ...(row.transition !== undefined ? { transition: row.transition } : {}),
        ...(row.lockedQuestionId !== undefined ? { lockedQuestionId: row.lockedQuestionId } : {}),
        status: row.status,
        ...(row.answer !== undefined ? { answer: row.answer } : {}),
        ...(row.recommendation ? { recommendation: row.recommendation } : {}),
      },
    });
    this.appliedDecisions.set(row.decisionId, applied);
    if (row.seq > 0) this.decisionSeqs.set(row.decisionId, row.seq);
    // The row moved: any inline refusal for it is stale.
    this.clearDecisionConflict(row.decisionId);
    // A question discovered on any live path is announced exactly like a live
    // one (badge, notification, cue; once per decision id). The engine's own
    // notify already patches the row's pending badge.
    if (row.status === "open") {
      this.announceDecision(sessionId, row.decisionId, row.question);
    } else {
      // A terminal row no longer parks the session. Derive from the projection
      // instead of clearing blindly: another decision may still be open.
      this.patchSession(sessionId, { pendingDecision: waitingIn(engine.view()) });
    }
    return true;
  }

  /** Start the active session's decision push. The stream is the live path;
   * the journal poll stays as the fallback while it is not `live` (issue #299
   * item 4). A transport without it, or a deployment that explicitly reports
   * `decisions.stream=false`, keeps the poll. */
  private startDecisionStream(sessionId: string) {
    this.stopDecisionStream();
    const open = this.client.decisionStream?.bind(this.client);
    if (!open) return;
    if (capabilityIsKnown("decisions.stream") && !deploymentCan("decisions.stream")) return;
    const token = ++this.decisionStreamToken;
    this.decisionStreamSession = sessionId;
    this.decisionStreamState = "connecting";
    const current = () => token === this.decisionStreamToken && this.activeId() === sessionId;
    this.decisionStreamStop = open(sessionId, {
      onSnapshot: (snapshot) => {
        if (current()) this.applyDecisionSnapshot(sessionId, snapshot);
      },
      onEvent: (frame) => {
        if (current()) this.applyDecisionStreamFrame(sessionId, frame);
      },
      onState: (state) => {
        if (!current()) return;
        this.decisionStreamState = state;
        if (state === "live") {
          // The push path covers the parked window: the 1s journal poll stops.
          this.stopDecisionPoll();
          return;
        }
        const view = this.conversation();
        if (view) this.syncDecisionPoll(sessionId, view);
      },
    });
  }

  private stopDecisionStream() {
    this.decisionStreamToken += 1;
    const stop = this.decisionStreamStop;
    this.decisionStreamStop = null;
    this.decisionStreamSession = null;
    this.decisionStreamState = "closed";
    stop?.();
  }

  /** A snapshot is replacement state, not a cursor step. Rebuild the deadline
   * map from it and let every row apply once: an epoch change (a restarted
   * process, a recreated stream) or an evicted reconnect cursor can hide a
   * terminal transition from the client otherwise. */
  private applyDecisionSnapshot(sessionId: string, snapshot: DecisionStreamSnapshot) {
    if (this.activeId() !== sessionId) return;
    const deadlines: Record<string, number> = {};
    for (const row of snapshot.decisions) {
      if (row.deadline !== undefined) deadlines[row.decisionId] = row.deadline;
    }
    this.decisionDeadlines.set(deadlines);
    this.appliedDecisions = new Map();
    this.decisionSeqs = new Map();
    const anchor = Math.max(1, this.connection().lastSeq);
    for (const row of snapshot.decisions) this.applyDecisionRow(sessionId, row, anchor);
  }

  private applyDecisionStreamFrame(sessionId: string, frame: DecisionStreamFrame) {
    if (this.activeId() !== sessionId) return;
    const row = frame.decision;
    const moved = this.applyDecisionRow(sessionId, row, Math.max(1, this.connection().lastSeq));
    // A terminal frame settles a destructive command's replay earlier than its
    // own journal poll would. The replay itself is idempotent by requestId.
    if (moved && row.status !== "open") this.replayPendingForDecision(row.decisionId);
  }

  /** Start or stop the parked-window journal poll from the current view. The
   * run is parked when a tool call is still in flight (the approval question
   * opens there and blocks the run) or when a question is already open (the
   * answer may arrive from another client). A settled conversation stops the
   * poll; nothing is left behind.
   *
   * Since keel-decision-live-client this is the FALLBACK path: while the active
   * session's decision stream is live, no journal timer runs. It is still
   * required for the stream's connecting/reconnecting/503 windows and for
   * deployments that do not serve the stream. */
  private syncDecisionPoll(sessionId: string, view: ConversationView) {
    const parked = view.busy && (toolCallInFlight(view) || waitingIn(view));
    const streamCovers = this.decisionStreamSession === sessionId && this.decisionStreamState === "live";
    if (!parked || streamCovers || typeof this.client.decisions !== "function") {
      this.stopDecisionPoll();
      return;
    }
    this.startDecisionPoll(sessionId);
  }

  private startDecisionPoll(sessionId: string) {
    // One chain per session: a scheduled tick or an awaited read IS the chain.
    // A re-entrant notify (`applyDecision` -> engine subscribe) must not start
    // a second one.
    if (
      this.decisionPollSession === sessionId &&
      (this.decisionPollTimer !== undefined || this.decisionPollInFlight)
    ) {
      return;
    }
    this.stopDecisionPoll();
    this.decisionPollSession = sessionId;
    const generation = this.decisionPollGeneration;
    // The first read is immediate: the question is opened right after the tool
    // call is committed, so looking a full interval later is wasted time.
    this.decisionPollTimer = setTimeout(
      () => this.tickDecisionPoll(sessionId, generation),
      0,
    ) as unknown as number;
  }

  /** One poll step. The next tick is scheduled only after this read settles
   * (`single-flight`), and only while the opening that scheduled it is still
   * the current one (generation): a stale tick can neither overlap a read nor
   * reschedule across stop/reopen. */
  private tickDecisionPoll(sessionId: string, generation: number) {
    if (generation !== this.decisionPollGeneration) return;
    this.decisionPollTimer = undefined;
    if (this.activeId() !== sessionId || this.decisionPollSession !== sessionId) return;
    if (this.decisionPollInFlight) return;
    this.decisionPollInFlight = true;
    void this.syncDecisions(sessionId).finally(() => {
      if (generation !== this.decisionPollGeneration) return;
      this.decisionPollInFlight = false;
      if (this.activeId() !== sessionId || this.decisionPollSession !== sessionId) return;
      this.decisionPollTimer = setTimeout(
        () => this.tickDecisionPoll(sessionId, generation),
        DECISION_JOURNAL_POLL_MS,
      ) as unknown as number;
    });
  }

  private stopDecisionPoll() {
    if (this.decisionPollTimer !== undefined) clearTimeout(this.decisionPollTimer);
    this.decisionPollTimer = undefined;
    this.decisionPollSession = null;
    this.decisionPollInFlight = false;
    this.decisionPollGeneration += 1;
  }

  closeStream() {
    this.stopDecisionPoll();
    this.stopDecisionStream();
    this.unsubscribeStream?.();
    this.unsubscribeStream = null;
    this.unsubscribeEngine?.();
    this.unsubscribeEngine = null;
    this.engine?.detach();
    this.engine = null;
  }

  closeSession() {
    this.openToken += 1;
    this.closeStream();
    this.resetCommands();
    this.appliedDecisions = new Map();
    this.decisionSeqs = new Map();
    this.activeId.set(null);
    this.conversation.set(null);
    this.windowState.set(null);
    this.sessionFreeze.set({ frozen: false });
    this.sessionAccessMode.set(null);
    this.sessionAccessModeSaving.set(false);
    this.sessionAccessModeLoaded.set(false);
    this.sessionAccessModeLoadError.set(null);
    this.partial.set(undefined);
    this.busy.set(false);
    this.stopping.set(false);
    this.sessionSelection.set(null);
    this.connection.set({ status: "closed", lastSeq: 0 });
    this.decisionDeadlines.set({});
    this.decisionAdjusting.set({});
    this.decisionConflicts.set({});
  }

  attachmentsFor(requestId: string): AttachmentRef[] | undefined {
    return this.engine?.attachmentsFor(requestId);
  }

  /** Load the next older 100-turn page from the head sentinel. */
  async loadOlder(): Promise<LoadPageResult> {
    const engine = this.engine;
    if (!engine) return { loadedTurns: 0, skipped: true };
    const result = await engine.loadOlder();
    if (this.engine === engine) {
      this.windowState.set(engine.windowState());
      this.conversation.set(engine.view());
    }
    return result;
  }

  /** Load the next newer 100-turn page from the tail sentinel. */
  async loadNewer(): Promise<LoadPageResult> {
    const engine = this.engine;
    if (!engine) return { loadedTurns: 0, skipped: true };
    const result = await engine.loadNewer();
    if (this.engine === engine) {
      this.windowState.set(engine.windowState());
      this.conversation.set(engine.view());
    }
    return result;
  }

  /** True when the active transport can answer the canonical attachment
   * projection. A fixture or an older deployment cannot; the row then keeps
   * the event payload's display facts and names the degradation. */
  attachmentPartAvailable(): boolean {
    return typeof this.client?.attachmentPart === "function";
  }

  /** `GET /v1/sessions/{id}/attachments/{fileId}/part?seq=` — the one read the
   * attachment row and its plugin preview consume. */
  async attachmentPart(sessionId: string, fileId: string, seq: number): Promise<AttachmentPart> {
    const client = this.client;
    if (!client?.attachmentPart) throw new Error("此传输不提供附件投影");
    return client.attachmentPart(sessionId, fileId, seq);
  }

  /** The complete `tool.result` payload one call produced. Reading
   * `conversation()` first makes the caller track the projection: the result
   * arrives after the call row is on screen, so the app slot must re-render
   * when it lands. */
  toolResultFor(toolCallId: string): McpAppToolResult | undefined {
    this.conversation();
    return this.engine?.toolResultFor(toolCallId);
  }

  /** `GET /v1/mcp/apps`: the app catalogue, read through the active transport
   * (live or fixture). A transport without the surface rejects with a readable
   * reason; the caller shows that reason, never an invented catalogue. */
  async mcpApps(): Promise<McpAppCatalogueView> {
    const client = this.client;
    if (!client?.mcpApps) {
      throw new Error("此传输不提供 MCP Apps 目录");
    }
    return client.mcpApps();
  }

  /** A browser-subresource ticket for the active transport. A fixture/local
   * transport without the surface returns "" and the loader falls back to an
   * unauthenticated URL (which is what local-only mode expects). */
  async webTicket(audience: string): Promise<string> {
    const client = this.client;
    if (!client?.webTicket) return "";
    try {
      return await client.webTicket(audience);
    } catch {
      // local-only/off maps the anonymous request to the built-in local admin,
      // who has no session row to bind; that is "no ticket", not a dead
      // session. Callers fall back to the unauthenticated URL for that mode.
      return "";
    }
  }

  /** Best effort: a deployment without `/v1/mcp/apps/audit` (P3.7) answers a
   * refusal; the caller's UI must not change because of it. */
  async reportMcpAppViolation(entry: McpAppAuditEntry): Promise<boolean> {
    const client = this.client;
    if (!client?.auditMcpApp) return false;
    try {
      return await client.auditMcpApp(entry);
    } catch {
      return false;
    }
  }

  /** A View's `tools/call`, through the host proxy. The open session is the
   * call's scope (MRTR attribution and audit); no request bypasses the proxy's
   * ownership check or budget. A transport without the surface refuses; it
   * never returns an invented result. */
  async mcpAppToolCall(appId: string, name: string, args: unknown): Promise<McpAppCallToolResult> {
    const client = this.client;
    if (!client?.mcpAppToolCall) throw new Error("此传输不提供 MCP App 工具代理");
    return client.mcpAppToolCall(appId, mcpAppToolCallBody(this.activeId(), name, args));
  }

  /** A View's `resources/read`, scoped to the same server by the proxy. */
  async mcpAppReadResource(appId: string, uri: string): Promise<McpAppResourceReadResult> {
    const client = this.client;
    if (!client?.mcpAppReadResource) throw new Error("此传输不提供 MCP App 资源代理");
    return client.mcpAppReadResource(appId, mcpAppResourceReadBody(this.activeId(), uri));
  }

  /** A View's `ui/message`. The server confirms it and decides the branch;
   * this method returns the outcome so the caller can prefill on `edit`. */
  async mcpAppMessage(
    appId: string,
    content: unknown,
    requestId: string,
  ): Promise<McpAppMessageOutcome> {
    const client = this.client;
    if (!client?.mcpAppMessage) throw new Error("此传输不提供 MCP App 消息通路");
    return client.mcpAppMessage(appId, mcpAppMessageBody(this.activeId(), content, requestId));
  }

  /** A View's `ui/open-link`. Opening the returned URL is the platform layer's
   * job (the store never navigates the host page). */
  async mcpAppOpenLink(appId: string, url: string): Promise<McpAppOpenLinkOutcome> {
    const client = this.client;
    if (!client?.mcpAppOpenLink) throw new Error("此传输不提供 MCP App 链接通路");
    return client.mcpAppOpenLink(appId, mcpAppOpenLinkBody(this.activeId(), url));
  }

  /** A View's `ui/update-model-context`: overwrite-only, next-attempt scope. */
  async mcpAppUpdateModelContext(
    appId: string,
    content: unknown,
    structuredContent: unknown,
    requestId: string,
  ): Promise<void> {
    const client = this.client;
    if (!client?.mcpAppUpdateContext) throw new Error("此传输不提供 MCP App 上下文通路");
    await client.mcpAppUpdateContext(
      appId,
      mcpAppContextBody(this.activeId(), content, structuredContent, requestId),
    );
  }

  decisionTimeout(decisionId: string): number | undefined {
    return this.decisionDeadlines()[decisionId];
  }

  /** The countdown write in flight for one decision, if any. */
  decisionAdjustingFor(decisionId: string): string | undefined {
    return this.decisionAdjusting()[decisionId];
  }

  /** Whether this deployment serves the deadline route. Unknown capabilities
   * are optimistic (an older deployment may still serve it); a known false
   * hides the control and keeps the plain countdown. */
  canAdjustDecisionDeadline(): boolean {
    return !(capabilityIsKnown("decisions.deadline") && !deploymentCan("decisions.deadline"));
  }

  /** The inline refusal for one decision (answer/adjust conflict). */
  decisionConflict(decisionId: string): string | undefined {
    return this.decisionConflicts()[decisionId];
  }

  /** For the one bounded resume retry: did the decision already settle in this
   * store's projection? A settled row must not get a retry (a 409 for a
   * decision that ended in the window). Unknown (the card's own session is not
   * the active one, or the row has not projected yet) stays optimistic: a
   * resume write on an open decision is idempotent. */
  private decisionSettledInProjection(sessionId: string, decisionId: string): boolean {
    if (this.activeId() !== sessionId) return false;
    const row = this.conversation()?.decisions.find((item) => item.decisionId === decisionId);
    return row !== undefined && row.status !== "open";
  }

  private setDecisionConflict(decisionId: string, text: string) {
    this.decisionConflicts.update((map) => ({ ...map, [decisionId]: text }));
  }

  private clearDecisionConflict(decisionId: string) {
    if (this.decisionConflicts()[decisionId] === undefined) return;
    this.decisionConflicts.update((map) => {
      const next = { ...map };
      delete next[decisionId];
      return next;
    });
  }

  /** Commit one input. Returns false when nothing was committed (no session,
   * empty input, or a refused write) — the composer restores its draft then. */
  async send(text: string, mode: Delivery, pending: PendingAttachment[] = []): Promise<boolean> {
    const sessionId = this.activeId();
    const engine = this.engine;
    if (!sessionId || !engine) return false;
    // A frozen session is read-only even if a stale surface still has a
    // composer mounted; the server guard remains authoritative.
    if (this.sessionFreeze().frozen) return false;
    // A send creates a card; while any card is frozen (edited, or sitting after
    // an edited one) the server would refuse its consumption, so the store
    // refuses here too — one gate for the web composer, the TUI and any host.
    const refusal = this.frozenSendRefusal();
    if (refusal) {
      this.turnError.set({ sessionId, text: `发送被拒：${refusal}`, retryable: false });
      return false;
    }
    const trimmed = text.trim();
    if (!trimmed && pending.length === 0) return false;
    const delivery: Delivery = this.busy() ? mode : "queue";
    const requestId = newRequestId();
    const commands = this.client.commands(sessionId);
    // The session's selection fact rides every input: the model choice only.
    // Bot/TeamBot ownership is carried server-side, not as a selection token.
    const selection = selectionForSend(this.sessionSelection(), null) ?? undefined;
    const optimistic: AttachmentRef[] = pending.map((item) => ({
      name: item.name,
      mime: item.mime,
      size: item.size,
      url: item.preview,
    }));
    engine.submit(trimmed || "（附件）", delivery, requestId, optimistic);
    try {
      let attachments: AttachmentRef[] = [];
      if (pending.length) {
        if (!commands.upload) throw new Error("当前传输不支持附件上传");
        for (const item of pending) {
          if (!item.file) continue;
          const uploaded = await commands.upload(item.file);
          attachments.push({
            fileId: uploaded.fileId,
            name: item.name,
            mime: item.mime,
            size: item.size,
            url: item.preview,
          });
        }
      }
      const body = trimmed || (attachments.length ? "（附件）" : "");
      const sendOpts: SendOptions = { requestId, delivery, attachments };
      if (selection) sendOpts.selection = selection;
      // A 202 admission carries the FIFO position/ETA: patch the row now so the
      // list says 排队中 instead of "ready" (the run row is queued; nothing is
      // executing yet).
      sendOpts.onQueued = (queue) => {
        this.patchSession(sessionId, { runStatus: "queued", queue });
      };
      if (commands.sendWithAttachments) {
        await commands.sendWithAttachments(body, sendOpts);
      } else {
        await commands.send(body, sendOpts);
      }
      this.turnError.set(null);
      return true;
    } catch (error) {
      engine.removeOptimistic(requestId);
      if (this.handleFrozenRefusal(sessionId, error)) {
        this.turnError.set(null);
        return false;
      }
      this.turnError.set({
        sessionId,
        text: `发送失败：${messageOf(error)}`,
        retryable: false,
      });
      return false;
    }
  }

  /** `GET /v1/sessions/{id}` — read the pending card stack and hand it to the
   * engine as the authoritative queue. This is the single queue source: the
   * projection no longer guesses from optimistic submits, it paints what the
   * server answered. A transport that predates the route keeps the optimistic
   * stack (the read is optional), so an older deployment still renders.
   *
   * `token` fences a late answer for a session that is no longer open. */
  private async loadPendingInputs(sessionId: string, token = this.openToken): Promise<void> {
    const client = this.client;
    const engine = this.engine;
    if (!sessionId || !client.pendingInputs) {
      if (sessionId && this.activeId() === sessionId) this.sessionAccessModeLoaded.set(true);
      return;
    }
    if (token !== this.openToken || this.activeId() !== sessionId) return;
    this.sessionAccessModeLoadError.set(null);
    let response: PendingInputsResponse | null;
    try {
      response = await client.pendingInputs(sessionId);
    } catch (error) {
      // The read is an enrichment of a working chat, not a gate: a failed
      // read leaves the optimistic stack in place and the live events keep
      // converging it. The access-mode control distinguishes this honest
      // failure (error + retry) from a deployment that answered without the
      // field (unsupported): a transport error must never be shown as
      // "this deployment does not support access mode".
      if (token === this.openToken && this.activeId() === sessionId) {
        this.sessionAccessModeLoadError.set(errorMessageOf(error));
        this.sessionAccessModeLoaded.set(true);
      }
      return;
    }
    if (token !== this.openToken || this.activeId() !== sessionId || !response) return;
    this.applySessionFreeze(sessionId, {
      frozen: response.frozen === true,
      ...(response.frozenAt !== undefined ? { frozenAt: response.frozenAt } : {}),
      ...(response.frozenByAccountId !== undefined ? { frozenByAccountId: response.frozenByAccountId } : {}),
      ...(response.frozenByDisplayName !== undefined ? { frozenByDisplayName: response.frozenByDisplayName } : {}),
      ...(response.freezeReason !== undefined ? { freezeReason: response.freezeReason } : {}),
    });
    // The session's persisted access mode rides the same read: a server without
    // the field leaves the control in its honest unsupported state (`null`).
    this.sessionAccessMode.set(response.accessMode ?? null);
    this.sessionAccessModeLoadError.set(null);
    this.sessionAccessModeLoaded.set(true);
    this.pendingInputCards.set(response.pendingInputs);
    this.frozenInputs.set(response.frozenRequestIds ?? []);
    engine?.hydratePending(response.pendingInputs, response.frozenRequestIds ?? []);
  }

  /** Re-read the card stack after a mutation (the server already answered with
   * the new list; this covers a concurrent editor's change). */
  async refreshPendingInputs(): Promise<void> {
    const sessionId = this.activeId();
    if (!sessionId) return;
    await this.loadPendingInputs(sessionId);
  }

  /** Is this card frozen (must not be sent)? The server's derivation is the
   * only answer; a card whose requestId the frozen set names is frozen, and the
   * projection also carries the marker for cards that arrived live. */
  isInputFrozen(requestId: string): boolean {
    if (this.frozenInputs().includes(requestId)) return true;
    const card = this.conversation()?.queue.find((item) => item.requestId === requestId);
    return card?.frozen === true;
  }

  /** The first frozen card, when any: the composer's refusal sentence names it
   * instead of "something is frozen". */
  frozenHead(): QueueItemView | undefined {
    return this.conversation()?.queue.find((item) => item.frozen === true);
  }

  /** A send refused by the server's freeze fact, with the sentence to show.
   * `null` means "send is allowed". This is the refusal the composer (and the
   * TUI's send path) branch on — never local state. */
  frozenSendRefusal(): string | null {
    const head = this.frozenHead();
    if (!head) return null;
    const label = noticeLabel(head.text);
    if (head.editing) {
      return `卡片「${label}」正在编辑，编辑完成或取消后才能发送。`;
    }
    return `卡片「${label}」被前一张正在编辑的卡片冻结，编辑完成或取消后才能发送。`;
  }

  /** `PATCH /v1/sessions/{id}/inputs/{requestId}` — edit one unconsumed card.
   * `patch` omits what the caller did not change, so attachments and delivery
   * survive a text-only edit. The server's answer is the authoritative card. */
  async editPendingInput(requestId: string, patch: PendingInputPatch): Promise<boolean> {
    const sessionId = this.activeId();
    const client = this.client;
    if (!sessionId || !client.editPendingInput || this.pendingInputBusy()) return false;
    this.pendingInputBusy.set(true);
    try {
      const result = await client.editPendingInput(sessionId, requestId, patch);
      if (this.activeId() === sessionId) {
        // The projection applies the same fact as a committed event; a later
        // live `input.edit` for the same card is idempotent by requestId. The
        // read projection is patched in place rather than re-read: a full re-read
        // would drop a card another submit added optimistically a moment ago.
        const card = result.pendingInput;
        this.applyPendingCardFact("input.edit", {
          requestId,
          text: card.text,
          delivery: card.delivery,
          ...(card.attachments !== undefined ? { attachments: card.attachments } : {}),
          editing: card.editing === true,
        });
        this.pendingInputCards.set(
          this.pendingInputCards().map((item) => (item.requestId === requestId ? card : item)),
        );
      }
      return true;
    } catch (error) {
      if (!this.handleFrozenRefusal(sessionId, error)) {
        this.notice.set({ tone: "danger", text: `编辑失败：${messageOf(error)}` });
      }
      return false;
    } finally {
      this.pendingInputBusy.set(false);
    }
  }

  /** `DELETE /v1/sessions/{id}/inputs/{requestId}` — withdraw one unconsumed
   * card. It disappears from every client's stack. */
  async withdrawPendingInput(requestId: string): Promise<boolean> {
    const sessionId = this.activeId();
    const client = this.client;
    if (!sessionId || !client.withdrawPendingInput || this.pendingInputBusy()) return false;
    this.pendingInputBusy.set(true);
    try {
      const result = await client.withdrawPendingInput(sessionId, requestId);
      if (this.activeId() === sessionId) {
        this.applyPendingCardFact("input.withdraw", { requestId });
        this.pendingInputCards.set(result.pendingInputs);
        this.frozenInputs.set(result.frozenRequestIds ?? []);
        this.engine?.hydratePending(result.pendingInputs, result.frozenRequestIds ?? []);
      }
      return true;
    } catch (error) {
      if (!this.handleFrozenRefusal(sessionId, error)) {
        this.notice.set({ tone: "danger", text: `撤回失败：${messageOf(error)}` });
      }
      return false;
    } finally {
      this.pendingInputBusy.set(false);
    }
  }

  /** One card fact applied locally (the mutation's own answer, before the SSE
   * copy lands). It goes through the engine's event path so the projection's
   * seq watermark is untouched and the same event later from the stream is a
   * no-op duplicate only when it carries a seq; without one the projection's
   * input.edit handler is idempotent by requestId. */
  private applyPendingCardFact(kind: "input.edit" | "input.withdraw", payload: Record<string, unknown>) {
    const engine = this.engine;
    if (!engine) return;
    engine.applyPendingCard(kind, payload);
    this.conversation.set(engine.view());
  }

  /** Stop the open run. Returns false when the stop could not be written (the
   * composer's ChatView host needs the fact; existing callers ignore it). */
  async stop(): Promise<boolean> {
    const sessionId = this.activeId();
    const engine = this.engine;
    if (!sessionId || !engine) return false;
    engine.requestStop();
    try {
      await this.client.commands(sessionId).stop();
      return true;
    } catch (error) {
      engine.resetStopping();
      if (!this.handleFrozenRefusal(sessionId, error)) {
        this.notice.set({ tone: "danger", text: `停止失败：${messageOf(error)}` });
      }
      return false;
    }
  }

  /** Answer an open decision. Returns false when nothing was written (no open
   * session, an already-answered id, or a refused write); the ChatView host
   * uses the fact, existing callers ignore it. */
  async answerDecision(
    decisionId: string,
    answer: string,
    text?: string,
    extra?: { questionId?: string; skip?: boolean },
  ): Promise<boolean> {
    const sessionId = this.activeId();
    const row = this.engine?.view().decisions.find((item) => item.decisionId === decisionId);
    const batch = extra?.questionId !== undefined || (row?.questions?.length ?? 0) > 1;
    if (!sessionId || (!batch && this.answered.has(decisionId))) return false;
    if (!batch) this.answered.add(decisionId);
    try {
      await this.client.commands(sessionId).answerDecision(decisionId, answer, text, extra);
      this.clearDecisionConflict(decisionId);
      if (batch) {
        // A per-question lock is not the whole decision: let the server/projection
        // settle the question row (and fall back to a journal read when the stream
        // is unavailable).
        void this.syncDecisions(sessionId);
      } else {
        this.engine?.answerDecisionLocal(decisionId, {
          ...(extra?.skip ? { skipped: true } : answer ? { optionId: answer } : {}),
          ...(text !== undefined ? { text } : {}),
        });
        // A destructive command's question is answered: replay the SAME
        // requestId so the host executes it once (or records the refusal).
        this.replayPendingForDecision(decisionId);
      }
      return true;
    } catch (error) {
      this.answered.delete(decisionId);
      const status = error instanceof KeelApiError ? error.status : undefined;
      if (status === 409) {
        // Another window answered (or the row closed during submission). Say so
        // inline and reconcile from the journal; the card must not stay
        // actionable on a stale open row.
        this.setDecisionConflict(decisionId, "该审批已在其他窗口处理，正在同步最新状态。");
        void this.syncDecisions(sessionId);
      } else if (status === 404) {
        this.setDecisionConflict(decisionId, "该审批已不存在，正在同步最新状态。");
        void this.syncDecisions(sessionId);
      } else if (this.handleFrozenRefusal(sessionId, error)) {
        this.setDecisionConflict(decisionId, "会话已冻结，暂时无法作答。");
      } else {
        this.setDecisionConflict(decisionId, `提交失败：${messageOf(error)}`);
        this.notice.set({ tone: "danger", text: `提交答案失败：${messageOf(error)}` });
      }
      return false;
    }
  }

  /**
   * Pause, resume or extend one decision's server-owned countdown. `requestId`
   * is the idempotency key (required semantics for extend; pause/resume are
   * naturally idempotent but still carry one). The server's answer row is
   * applied immediately; the stream echo is deduped by `status:seq`.
   *
   * Returns false when nothing was written (no session/transport, an
   * adjustment already in flight, or a refused write). A transient resume
   * failure is retried once after `DECISION_RESUME_RETRY_MS` with the same
   * requestId; a 404/409 closes the card's controls and reconciles the journal;
   * it never cancels the decision.
   */
  async adjustDecisionDeadline(
    decisionId: string,
    mode: "pause" | "resume" | "extend",
    options: { seconds?: number; requestId?: string; sessionId?: string } = {},
  ): Promise<boolean> {
    // A card can be unmounted by a session switch and still owe a resume; the
    // caller names the session the card belonged to. The write is valid on
    // that session, but its answer must not be projected into the current one.
    const sessionId = options.sessionId ?? this.activeId();
    if (!sessionId) return false;
    if (capabilityIsKnown("decisions.deadline") && !deploymentCan("decisions.deadline")) {
      this.setDecisionConflict(decisionId, "当前部署不支持倒计时控制。");
      return false;
    }
    const write = this.client.adjustDecisionDeadline?.bind(this.client);
    if (!write) {
      this.setDecisionConflict(decisionId, "当前传输不支持倒计时控制。");
      return false;
    }
    if (mode === "extend" && (!options.seconds || options.seconds <= 0)) return false;
    if (this.decisionAdjusting()[decisionId]) return false;
    const requestId = options.requestId ?? `adj_${newRequestId()}`;
    this.decisionAdjusting.update((map) => ({ ...map, [decisionId]: mode }));
    try {
      let row: DecisionView;
      try {
        row = await write(sessionId, decisionId, {
          mode,
          ...(mode === "extend" ? { seconds: options.seconds } : {}),
          requestId,
        });
      } catch (error) {
        // A transient failure of a resume write gets ONE bounded retry with
        // the same idempotency key (issue #324). A deterministic refusal is
        // never retried, and a decision that settled in the window is not
        // sent a stray resume.
        if (mode !== "resume" || !transientAdjustError(error)) throw error;
        if (this.decisionSettledInProjection(sessionId, decisionId)) return false;
        await new Promise((resolve) => setTimeout(resolve, DECISION_RESUME_RETRY_MS));
        if (this.decisionSettledInProjection(sessionId, decisionId)) return false;
        row = await write(sessionId, decisionId, {
          mode,
          requestId,
        });
      }
      if (this.activeId() !== sessionId) {
        // The reader left this session. The write settled the server row (its
        // own stream/poll observes it); never apply it to the new projection.
        if (row.status !== "open") this.replayPendingForDecision(decisionId);
        return true;
      }
      this.applyDecisionRow(sessionId, row, Math.max(1, this.connection().lastSeq));
      this.clearDecisionConflict(decisionId);
      if (row.status !== "open") {
        // A control write can only win against an open row, but a duplicate
        // answer may have settled it first: settle the same way an answer does.
        this.patchSession(sessionId, { pendingDecision: waitingIn(this.engine?.view() ?? null) });
        this.replayPendingForDecision(decisionId);
      }
      return true;
    } catch (error) {
      const status = error instanceof KeelApiError ? error.status : undefined;
      if (status === 404) {
        this.setDecisionConflict(decisionId, "该审批已结束，无需再调整倒计时。");
        void this.syncDecisions(sessionId);
      } else if (status === 409) {
        this.setDecisionConflict(decisionId, "该审批已结束或倒计时调整次数已达上限。");
        void this.syncDecisions(sessionId);
      } else if (status === 403) {
        this.setDecisionConflict(decisionId, "没有调整倒计时的权限。");
      } else {
        const text = `倒计时操作失败：${messageOf(error)}`;
        this.setDecisionConflict(decisionId, text);
        this.notice.set({ tone: "danger", text });
      }
      return false;
    } finally {
      this.decisionAdjusting.update((map) => {
        if (map[decisionId] === undefined) return map;
        const next = { ...map };
        delete next[decisionId];
        return next;
      });
    }
  }

  isAnswering(decisionId: string): boolean {
    return this.answered.has(decisionId);
  }

  // ---- turn failures, retry, waiting, scroll memory (C2/C4/C6/C3) ---------

  /** Does the session wait on a human answer? The open session reads its own
   * projection; any other row reads the ledger-derived list badge. A parked
   * question is not a running task: no spinner belongs on it. */
  waiting(sessionId?: string): boolean {
    const id = sessionId ?? this.activeId();
    if (!id) return false;
    if (this.activeId() === id) return waitingIn(this.conversation());
    return this.sessions().find((row) => row.sessionId === id)?.pendingDecision === true;
  }

  /** The banner follows the open session's **newest** turn: an older failure
   * that a later turn moved past is history, not a live problem. A dismissed
   * turn stays dismissed until it fails again or is explicitly retried. */
  private syncTurnError(sessionId: string, view: ConversationView) {
    const last = view.turns[view.turns.length - 1];
    if (!last || last.status !== "failed" || !last.error) {
      if (this.turnError()?.sessionId === sessionId && this.turnError()?.turnId === undefined) {
        this.turnError.set(null);
      }
      return;
    }
    if (this.dismissedTurnError === last.turnId || this.turnError()?.turnId === last.turnId) return;
    this.turnError.set({
      sessionId,
      turnId: last.turnId,
      text: last.error,
      retryable: last.visibleInputs.some((input) => input.seq !== undefined),
    });
  }

  /** The banner's close button: a dismissal is per turn — the same failure must
   * not pop back on the next refresh of this view. Re-opening the session shows
   * it again (the turn is still the newest state). */
  dismissTurnError() {
    const current = this.turnError();
    if (current?.turnId) this.dismissedTurnError = current.turnId;
    this.turnError.set(null);
  }

  /** `POST /v1/sessions/{id}/retry {turnId}` — re-ask the input the turn
   * answered, as a new commit. The ledger only grows; history is untouched. */
  async retryTurn(turnId: string): Promise<boolean> {
    const sessionId = this.activeId();
    if (!sessionId || this.retryingTurn()) return false;
    this.retryingTurn.set(turnId);
    try {
      const result = await this.client.retryTurn(sessionId, turnId);
      if (this.dismissedTurnError === turnId) this.dismissedTurnError = null;
      if (this.turnError()?.turnId === turnId) this.turnError.set(null);
      // A retried input can land in the placement queue (202): report that
      // honestly instead of optimistically saying the run is already running.
      if (result.queue) {
        this.patchSession(sessionId, { runStatus: "queued", queue: result.queue, pendingDecision: false });
      } else {
        this.patchSession(sessionId, { runStatus: "running", queue: undefined, pendingDecision: false });
      }
      this.scheduleRefresh();
      return true;
    } catch (error) {
      this.turnError.set({ sessionId, turnId, text: `重试失败：${messageOf(error)}`, retryable: true });
      return false;
    } finally {
      this.retryingTurn.set(null);
    }
  }

  /** Per-session scroll memory (C4): where the reader was and whether they were
   * following the tail. In-memory only, like the rest of the view state. */
  scrollState(sessionId: string): ScrollState | undefined {
    return this.scrollStates.get(sessionId);
  }

  saveScrollState(sessionId: string, state: ScrollState) {
    this.scrollStates.set(sessionId, state);
  }

  async createSession(botId?: string): Promise<string | null> {
    try {
      // A Session belongs to exactly one Bot. In the live transport an
      // unowned session is a dead end (the worker refuses to run it), so the
      // caller resolves a Bot before asking; the demo transport keeps its
      // scripted sessions.
      if (this.mode() === "http" && !botId) {
        this.notice.set({
          tone: "danger",
          text: "这个租户还没有可用的员工：先到工作的员工名单创建或选择一位。",
        });
        return null;
      }
      // One empty "new session" is enough in the demo: creating again while an
      // untouched one exists reopens it instead of appending a twin row. The
      // live transport cannot tell whose Bot an empty row belongs to (the list
      // does not project ownership), so it always creates instead of reusing
      // a session that might be unowned.
      if (this.mode() !== "http") {
        const empty = this.sessions().find(
          (row) => !row.lastMessage && (row.title ?? "").trim() === "新会话",
        );
        if (empty) {
          await this.refreshSessions();
          if (this.activeId() !== empty.sessionId) await this.openSession(empty.sessionId);
          return empty.sessionId;
        }
      }
      const id = await this.client.createSession(botId);
      await this.refreshSessions();
      await this.openSession(id);
      return id;
    } catch (error) {
      this.notice.set({ tone: "danger", text: `新建会话失败：${messageOf(error)}` });
      return null;
    }
  }

  /** Create a Bot-owned Session without opening it. The draft page uses this:
   * a Session appears only when the reader's first message is sent, and the
   * panel stays on the draft until the message write settles. */
  async createBotSession(botId: string): Promise<{ sessionId?: string; error?: string }> {
    try {
      const sessionId = await this.client.createSession(botId);
      await this.refreshSessions();
      return { sessionId };
    } catch (error) {
      return { error: messageOf(error) };
    }
  }

  /** Write the first `user.message` of a draft-created Session. No engine is
   * attached yet (the draft page is not a conversation), so this uses the
   * session's command transport directly and refreshes the list on success.
   * A failure leaves the Session alive: the retry reuses it. */
  async sendFirstMessage(
    sessionId: string,
    text: string,
    pending: PendingAttachment[] = [],
  ): Promise<{ ok: boolean; error?: string; queue?: QueueFacts }> {
    const trimmed = text.trim();
    if (!trimmed && pending.length === 0) return { ok: false };
    const requestId = newRequestId();
    const commands = this.client.commands(sessionId);
    try {
      const attachments: AttachmentRef[] = [];
      if (pending.length) {
        if (!commands.upload) throw new Error("当前传输不支持附件上传");
        for (const item of pending) {
          if (!item.file) continue;
          const uploaded = await commands.upload(item.file);
          attachments.push({
            fileId: uploaded.fileId,
            name: item.name,
            mime: item.mime,
            size: item.size,
            url: item.preview,
          });
        }
      }
      const body = trimmed || (attachments.length ? "（附件）" : "");
      let queue: QueueFacts | undefined;
      const sendOpts: SendOptions = {
        requestId,
        delivery: "queue",
        attachments,
        onQueued: (facts) => {
          queue = facts;
          this.patchSession(sessionId, { runStatus: "queued", queue: facts });
        },
      };
      if (commands.sendWithAttachments) await commands.sendWithAttachments(body, sendOpts);
      else await commands.send(body, sendOpts);
      this.turnError.set(null);
      await this.refreshSessions();
      return { ok: true, queue };
    } catch (error) {
      const message = messageOf(error);
      this.turnError.set({ sessionId, text: `发送失败：${message}`, retryable: false });
      return { ok: false, error: message };
    }
  }

  async deleteSession(sessionId: string): Promise<boolean> {
    try {
      await this.client.deleteSession(sessionId);
      if (this.activeId() === sessionId) this.closeSession();
      await this.refreshSessions();
      return true;
    } catch (error) {
      this.notice.set({ tone: "danger", text: `删除会话失败：${messageOf(error)}` });
      return false;
    }
  }

  async setPartials(enabled: boolean) {
    this.showPartials.set(enabled);
    const sessionId = this.activeId();
    const engine = this.engine;
    if (!sessionId || !engine) return;
    // Restart the stream so the server's partial side channel follows. The
    // engine/adaptor reattaches the same session source in place: the old
    // stream is cancelled inside attach and the retained window (loaded
    // older pages) stays instead of resetting to the first page
    // (jixoai/keel#687 P2-6).
    this.unsubscribeStream = null;
    const detach = await engine.attach(
      this.client.source(sessionId),
      enabled,
      (event, origin) => this.onLiveEvent(event, origin),
    );
    if (this.engine === engine) {
      // The engine cancels the old stream inside the in-place reattach; the
      // previous cleanup function must not run (it would disconnect the window).
      this.unsubscribeStream = detach;
    } else {
      detach();
    }
  }

  dismissNotice() {
    if (this.noticeTimer !== undefined) clearTimeout(this.noticeTimer);
    this.notice.set(null);
  }

  flash(notice: Notice) {
    if (this.noticeTimer !== undefined) clearTimeout(this.noticeTimer);
    this.notice.set(notice);
    this.noticeTimer = setTimeout(() => this.notice.set(null), 6000) as unknown as number;
  }
}

export const store = new KeelStore();
export type { KeelStore };
