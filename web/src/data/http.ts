// The live transport: `fetch` + SSE against keel's Harness API, and the
// `SurfaceCommands` that write through it. Same origin by default (`keel
// serve` hosts the web build, the API and the stream), so no CORS and no
// tenant headers in the browser; a dev origin can be passed explicitly.
import { locale, platform, Storage } from "nsh";
import { t } from "nsh/i18n";
import type {
  AttachmentPart,
  AttachmentRef,
  CheckpointPolicyNarrowing,
  CheckpointPolicyUpdate,
  CheckpointPolicyValues,
  CheckpointPolicyView,
  CommandCatalogView,
  CommandExecutionView,
  CommandTarget,
  ConnectionState,
  DecisionAnswerView,
  DecisionDeadlineAdjustment,
  DecisionQuestionView,
  DecisionStreamFrame,
  DecisionStreamHandlers,
  DecisionStreamSnapshot,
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
  MediaCapabilitiesView,
  MediaCapabilityStatus,
  MediaCapabilityView,
  ModelCatalogFacts,
  ModelCatalogResponse,
  ModelCatalogLookupResult,
  ModelCatalogStatusView,
  ModelsResponse,
  ModelsSettingsReset,
  ModelsSettingsSaved,
  ModelsSettingsView,
  PluginsView,
  PendingInputCard,
  PendingInputEditResponse,
  PendingInputPatch,
  PendingInputsResponse,
  PendingInputWithdrawResponse,
  ProviderCredentialSaved,
  ProbeModelSource,
  ProbeModelView,
  ProviderProbeView,
  ProvidersResponse,
  RealtimeStatusView,
  RetryResult,
  SecretSaved,
  SecretsView,
  SendOptions,
  DeliverablesOptions,
  DeliverablesView,
  SessionExportOptions,
  SessionExportView,
  SessionFilesQuery,
  SessionFilesView,
  SessionAccessMode,
  SessionAccessModeResult,
  SessionFreezeResult,
  SessionFreezeState,
  SessionSearchOptions,
  SessionSearchView,
  SessionSummary,
  SessionTasksView,
  SettingsApi,
  FilePreviewView,
  TaskPanelAttachmentView,
  TaskPanelCardView,
  TaskPanelEventView,
  TaskPanelView,
  SettingsIssue,
  SkillDetailView,
  SkillInstallRequest,
  SkillRecordView,
  SkillSourceView,
  SkillsSettingsView,
  SkillUpdateRequest,
  SkillUpdateResult,
  SkillVersionView,
  TeamTaskView,
  TeamTasksView,
  TriggersView,
  UiCommands,
  WireEvent,
} from "./contract";
import { parseProjectChip, parseProjectDetail, parsePinSnapshot, parseWorkBot, parseWorkProject } from "./work-contract";
import type { CreateProjectInput, PinSnapshot, ProjectDetail, WorkProject } from "./work-contract";
import { PartialAccumulator, type PartialFramePayload } from "./partial-stream";
import { instantOf } from "./wire";
import { parseQueueFacts } from "./queue";
import { parseUpdateStatus, type UpdateStatus } from "./update";
import { parseCommandCatalog } from "./commands";
import {
  parseStorageBindings,
  parseStorageBindingsWrite,
  parseStorageEngines,
  parseStorageEvent,
  parseStorageEventSnapshot,
  parseStorageMount,
  parseStorageMounts,
  parseStorageProbe,
  STORAGE_STREAM_MAX_RETRIES,
  storageStreamRetryDelayMs,
  type StorageBindingsView,
  type StorageBindingsWriteRequest,
  type StorageBindingsWriteView,
  type StorageEnginesView,
  type StorageMountView,
  type StorageMountsView,
  type StorageProbeView,
  type StorageStreamHandlers,
  type StorageStreamOfflineReason,
  type StorageStreamState,
} from "./storage-admin";
import type {
  BoardActorsPage,
  BoardApi,
  BoardChannelAdminPage,
  BoardChannelAdminView,
  BoardChannelOwnerInput,
  BoardChannelUpdateInput,
  BoardChannelView,
  BoardChannelsPage,
  BoardCreateTaskInput,
  BoardMeView,
  BoardMessageView,
  BoardReplyInput,
  BoardScheduleView,
  BoardStreamOptions,
  BoardSyncCredentialView,
  BoardSyncEntryView,
  BoardSyncFailure,
  BoardSyncInboxItem,
  BoardSyncLag,
  BoardSyncQueueLag,
  BoardSyncStatusView,
  BoardTaskClaim,
  BoardTaskMutation,
  BoardTaskQuery,
  BoardTasksPage,
  BoardTaskView,
  BoardThreadView,
  BoardWatcherDelivery,
  BoardWatcherDeliveryDepth,
  BoardWatcherView,
} from "./board-wire";
import {
  compareBoardRef,
  parseActorsPage,
  parseChannelAdminPage,
  parseChannelAdminView,
  parseChannelView,
  parseChannelsPage,
  parseMessage,
  parseStreamFrame,
  parseTasksPage,
  parseThreadView,
  streamQueryParams,
  taskQueryParams,
} from "./board-wire";
import { parseExternalProjection, type ExternalProjectionView } from "./oar-projection";
import {
  APP_ID_PATTERN,
  McpAppRequestError,
  parseMcpAppCatalogue,
  type McpAppContextBody,
  type McpAppMessageBody,
  type McpAppOpenLinkBody,
  type McpAppResourceReadBody,
  type McpAppToolCallBody,
} from "./mcp-apps";
import {
  identityPage,
  parseAccount,
  parseAccountKey,
  parseAuditEvent,
  parseAuthSession,
  parseBot,
  parseBotKey,
  parsePermissionGroup,
  parsePermissionGroupDetail,
  parseShareView,
  parseTeamBot,
  parseWhoAmI,
  type AccountKeyView,
  type AccountView,
  type AuditEventView,
  type AuditQuery,
  type AuthSessionView,
  type BotKeyView,
  type BotView,
  type CreateAccountInput,
  type CreateBotInput,
  type CreateTeamBotInput,
  type IdentityPage,
  type PermissionGroupDetail,
  type PermissionGroupSummary,
  type ShareInput,
  type ShareResourceKind,
  type ShareView,
  type ShareWriteResult,
  type TeamBotView,
  type UpdateBotInput,
  type UpdateTeamBotInput,
  type WhoAmI,
} from "./identity";
import {
  parseProfile,
  parseRole,
  parseSessionCancel,
  parseSessionEvent,
  parseSubagent,
  parseSubagentResume,
  type ProfileView,
  type RoleView,
  type SessionCancelView,
  type SessionEventView,
  type SubagentResumeView,
  type SubagentView,
} from "./bots-wire";
import type { CreateAccountResult, IssuedAccountKeyView } from "./identity-api";

/** The structured detail of a refusal: the permission engine's 403 names the
 * key and reason; a 429 names the wait. */
export interface KeelErrorDetail {
  reason?: string;
  requiredKey?: string;
  scope?: string;
  retryAfterSeconds?: number;
}

export class KeelApiError extends Error {
  readonly status: number;
  /** The server's field-level diagnostics (settings 400), verbatim. */
  readonly issues: SettingsIssue[];
  /** The current revision of a 409 conflict, when the server named one. */
  readonly revision: number | undefined;
  /** The server's stable failure code (`pinned`, `untrusted_source`, ...).
   * A page renders it as the specific state, not a generic error. */
  readonly code: string | undefined;
  /** A 403 reason (`missing_grant`, `missing_relation`, ...) and the key that
   * was required. Kept so a permission page can say what is missing. */
  readonly reason: string | undefined;
  readonly requiredKey: string | undefined;
  readonly scope: string | undefined;
  /** A 429's Retry-After, in whole seconds. */
  readonly retryAfterSeconds: number | undefined;
  /** The server's request id (`X-Request-ID`), when the edge answered one. A
   * failed page prints it so a reader can quote it to the administrator. */
  readonly requestId: string | undefined;
  /** The durable `command.invoked` seq this failure wrote, when the server
   * recorded one. Zero/absent means the request was refused before a command
   * row existed; the client must not treat that as a durable outcome. */
  readonly eventSeq: number | undefined;
  constructor(
    status: number,
    message: string,
    issues: SettingsIssue[] = [],
    revision?: number,
    code?: string,
    detail: KeelErrorDetail = {},
    requestId?: string,
    eventSeq?: number,
  ) {
    super(message);
    this.status = status;
    this.issues = issues;
    this.revision = revision;
    this.code = code;
    this.reason = detail.reason;
    this.requiredKey = detail.requiredKey;
    this.scope = detail.scope;
    this.retryAfterSeconds = detail.retryAfterSeconds;
    this.requestId = requestId;
    this.eventSeq = eventSeq;
  }
}

const retryable = (status: number) => status === 408 || status === 429 || status >= 500;

/** Three times the decision stream's 15s heartbeat: no frame (not even a
 * comment heartbeat) inside this window means a half-open socket, so the
 * client reports non-live, re-arms the journal poll and reconnects. */
const DECISION_STREAM_IDLE_MS = 45_000;
/** A server's `retry:`/`Retry-After` hint is honored within this bound. */
const DECISION_STREAM_RECONNECT_CAP_MS = 15_000;

/** The slice of `fetch` this transport needs. Injectable so a test (or an
 * embedding host) can answer requests without a network; production always
 * uses the platform's `globalThis.fetch`. */
export type FetchLike = (input: string, init?: RequestInit) => Promise<Response>;

const asRecord = (value: unknown): Record<string, unknown> =>
  value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};

/** One pending card of the `GET /v1/sessions/{id}` / PATCH / DELETE wire. A row
 * without a requestId is unusable and is dropped by the caller; every other
 * field is read verbatim, with `frozen`/`editing` as booleans (the server is
 * the only writer of the freeze fact). */
const pendingCardOf = (value: unknown): PendingInputCard | undefined => {
  const record = asRecord(value);
  if (typeof record.requestId !== "string" || !record.requestId) return undefined;
  const delivery: Delivery = record.delivery === "guide" ? "guide" : "queue";
  return {
    requestId: record.requestId,
    seq: numberOr(record.seq, 0),
    text: asText(record.text),
    delivery,
    ...(Array.isArray(record.attachments) ? { attachments: record.attachments } : {}),
    ...(record.immediate === true ? { immediate: true } : {}),
    editing: record.editing === true,
    frozen: record.frozen === true,
    ...(typeof record.createdAt === "number" ? { createdAt: record.createdAt } : {}),
  };
};

const issueList = (value: unknown): SettingsIssue[] => {
  if (!Array.isArray(value)) return [];
  return value
    .map((item): SettingsIssue => {
      if (typeof item === "string") return { field: "", message: item };
      const row = asRecord(item);
      return { field: String(row.field ?? ""), message: String(row.message ?? "") };
    })
    .filter((issue) => issue.field || issue.message);
};

const numberOr = (value: unknown, fallback = 0): number =>
  typeof value === "number" && Number.isFinite(value) ? value : fallback;

const listOf = (value: unknown): unknown[] => (Array.isArray(value) ? value : []);

const asText = (value: unknown): string => (typeof value === "string" ? value : "");

/** The chat surface's decision status vocabulary; an unknown server value is
 * an open question rather than a silently hidden card. The backend's durable
 * status is `timed_out` (`internal/harnessext/decisions.go`), while the chat
 * contract word is `timeout`: both spellings normalize to the terminal state,
 * or a timed-out journal row would read as open forever (issue #116). */
const asStatus = (value: unknown): DecisionView["status"] => {
  switch (value) {
    case "answered":
      return "answered";
    case "timeout":
    case "timed_out":
      return "timeout";
    case "cancelled":
      return "cancelled";
    default:
      return "open";
  }
};

/** One decision row from the journal read, a stream frame or a countdown
 * answer. All three carry the same wire document (`harnessext.Decision`); this
 * is the one normalizer, so `timed_out → timeout` and the deadline/paused
 * spellings cannot drift between them. */
const decisionRowOf = (raw: unknown): DecisionView | null => {
  const row = asRecord(raw);
  const decisionId = String(row.decisionId ?? row.id ?? "");
  if (!decisionId) return null;
  // The product API writes `deadline` (RFC3339); a fixture or a compatible
  // backend may write `timeoutAt`/`expiresAt` as epoch seconds or
  // milliseconds. `deadline` stays authoritative when both are present.
  const deadline = instantOf(row.deadline) ?? instantOf(row.timeoutAt) ?? instantOf(row.expiresAt);
  const pausedAt = instantOf(row.pausedAt);
  return {
    decisionId,
    seq: numberOr(row.seq, 0),
    ...(typeof row.kind === "string" ? { kind: row.kind } : {}),
    question: String(row.question ?? row.prompt ?? "需要你的确认"),
    ...(typeof row.allowFreeText === "boolean" ? { allowFreeText: row.allowFreeText } : {}),
    // Server-declared masking only: absent or false stays a plain input.
    ...(row.sensitive === true ? { sensitive: true } : {}),
    ...(deadline !== undefined ? { deadline } : {}),
    ...(typeof row.paused === "boolean" ? { paused: row.paused } : {}),
    ...(pausedAt !== undefined ? { pausedAt } : {}),
    options: parseDecisionOptions(row.options),
    ...(listOf(row.questions).length > 0
      ? {
          questions: listOf(row.questions).flatMap((raw): DecisionQuestionView[] => {
            const entry = asRecord(raw);
            const questionId = String(entry.questionId ?? entry.qid ?? entry.id ?? "");
            if (!questionId) return [];
            return [
              {
                questionId,
                prompt: String(entry.prompt ?? entry.question ?? ""),
                options: parseDecisionOptions(entry.options),
                ...(typeof entry.allowFreeText === "boolean" ? { allowFreeText: entry.allowFreeText } : {}),
                ...(typeof entry.skipAllowed === "boolean" ? { skipAllowed: entry.skipAllowed } : {}),
              },
            ];
          }),
        }
      : {}),
    ...(row.answers && typeof row.answers === "object" && !Array.isArray(row.answers)
      ? { answers: parseDecisionAnswerMap(row.answers) }
      : {}),
    ...(typeof row.remaining === "number" && Number.isFinite(row.remaining)
      ? { remaining: Math.max(0, Math.floor(row.remaining)) }
      : {}),
    ...(typeof row.skipAllowed === "boolean" ? { skipAllowed: row.skipAllowed } : {}),
    status: asStatus(row.status),
    ...(answerOfDecision(row.answer) !== undefined ? { answer: answerOfDecision(row.answer) } : {}),
    ...(instantOf(row.answeredAt) !== undefined ? { answeredAt: instantOf(row.answeredAt) } : {}),
    ...(typeof row.recommendation === "string" ? { recommendation: row.recommendation } : {}),
  };
};

const parseDecisionOptions = (value: unknown): DecisionView["options"] =>
  listOf(value).map((option): DecisionView["options"][number] => {
    const entry = asRecord(option);
    return {
      optionId: String(entry.optionId ?? entry.id ?? ""),
      label: String(entry.label ?? entry.optionId ?? entry.id ?? ""),
      ...(typeof entry.description === "string" ? { description: entry.description } : {}),
    };
  });

const parseDecisionAnswerValue = (value: unknown): DecisionAnswerView | undefined => {
  if (typeof value === "string") return { text: value };
  if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
  const entry = asRecord(value);
  const answer: DecisionAnswerView = {
    ...(typeof entry.optionId === "string" ? { optionId: entry.optionId } : {}),
    ...(typeof entry.text === "string" ? { text: entry.text } : {}),
    ...(entry.skipped === true ? { skipped: true } : {}),
    ...(typeof entry.questionId === "string" ? { questionId: entry.questionId } : {}),
    ...(typeof entry.at === "string" ? { at: entry.at } : {}),
    ...(typeof entry.answeredBy === "string" ? { answeredBy: entry.answeredBy } : {}),
    ...(typeof entry.answeredByKind === "string" ? { answeredByKind: entry.answeredByKind } : {}),
  };
  return Object.keys(answer).length > 0 ? answer : undefined;
};

const parseDecisionAnswerMap = (value: unknown): Record<string, DecisionAnswerView> => {
  const out: Record<string, DecisionAnswerView> = {};
  for (const [questionId, raw] of Object.entries(asRecord(value))) {
    const answer = parseDecisionAnswerValue(raw);
    if (answer !== undefined) out[questionId] = answer;
  }
  return out;
};

const answerOfDecision = (value: unknown): DecisionView["answer"] | undefined => {
  if (typeof value === "string") return value;
  return parseDecisionAnswerValue(value);
};

/** One checkpoint policy document. The server always sends `tenant` and
 * `effective`; a malformed answer is an error, never an invented policy. */
function parseCheckpointPolicyValues(value: unknown): CheckpointPolicyValues {
  const row = asRecord(value);
  return {
    enabled: row.enabled === true,
    thresholdTokens: numberOr(row.thresholdTokens, 0),
    retainTokens: numberOr(row.retainTokens, 0),
    maxCheckpoints: numberOr(row.maxCheckpoints, 0),
    ttlHours: numberOr(row.ttlHours, 0),
    manualCompact: row.manualCompact === true,
    policyVersion: asText(row.policyVersion),
  };
}

const parseCheckpointOverride = (value: unknown): CheckpointPolicyUpdate | undefined => {
  if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
  const row = asRecord(value);
  const out: CheckpointPolicyUpdate = {};
  if (typeof row.enabled === "boolean") out.enabled = row.enabled;
  if (typeof row.thresholdTokens === "number") out.thresholdTokens = row.thresholdTokens;
  if (typeof row.retainTokens === "number") out.retainTokens = row.retainTokens;
  if (typeof row.maxCheckpoints === "number") out.maxCheckpoints = row.maxCheckpoints;
  if (typeof row.ttlHours === "number") out.ttlHours = row.ttlHours;
  if (typeof row.manualCompact === "boolean") out.manualCompact = row.manualCompact;
  return Object.keys(out).length > 0 ? out : undefined;
};

function parseCheckpointPolicyView(value: unknown): CheckpointPolicyView {
  const body = asRecord(value);
  if (!body.tenant || !body.effective) {
    throw new KeelApiError(500, "服务端返回了无法识别的检查点策略");
  }
  const narrowed: CheckpointPolicyNarrowing[] = listOf(body.narrowed)
    .map((entry) => {
      const row = asRecord(entry);
      return { field: asText(row.field), reason: asText(row.reason) };
    })
    .filter((entry) => entry.field || entry.reason);
  return {
    tenant: parseCheckpointPolicyValues(body.tenant),
    effective: parseCheckpointPolicyValues(body.effective),
    override: parseCheckpointOverride(body.override),
    narrowed,
    revision: numberOr(body.revision, 0),
    source: body.source === "session" ? "session" : "tenant",
  };
}

/** The share route family: sessions, bots and team bots use the same trio. */
const sharePath = (kind: ShareResourceKind, resourceId: string): string => {
  const family = kind === "session" ? "sessions" : kind === "bot" ? "bots" : "team-bots";
  return `/v1/${family}/${encodeURIComponent(resourceId)}/shares`;
};

/** One add/revoke answer. A malformed share is an error, not an empty success:
 * the dialog must not claim a tuple the server did not confirm. */
const shareWriteOf = (value: unknown): ShareWriteResult => {
  const body = asRecord(value);
  const share = parseShareView(body.share);
  if (!share) throw new KeelApiError(500, "服务端返回了无法识别的共享结果");
  const result: ShareWriteResult = { share };
  if (typeof body.created === "boolean") result.created = body.created;
  if (typeof body.revoked === "boolean") result.revoked = body.revoked;
  return result;
};

/** One immutable skill version as the wire sends it. */
function parseSkillVersion(value: unknown): SkillVersionView {
  const row = asRecord(value);
  return {
    hash: asText(row.hash),
    createdAt: asText(row.createdAt) || undefined,
    files: typeof row.files === "number" ? row.files : undefined,
    bytes: typeof row.bytes === "number" ? row.bytes : undefined,
  };
}

/** One installed skill. Unknown trust/conflict values travel verbatim (the
 * page renders the label it was given instead of guessing a safe one). */
function parseSkillRecord(value: unknown): SkillRecordView {
  const row = asRecord(value);
  return {
    name: asText(row.name),
    description: asText(row.description) || undefined,
    trust: asText(row.trust),
    source: asText(row.source) || undefined,
    sourceId: asText(row.sourceId) || undefined,
    sourceKind: asText(row.sourceKind) || undefined,
    sourceUrl: asText(row.sourceUrl) || undefined,
    currentHash: asText(row.currentHash),
    pinnedHash: asText(row.pinnedHash) || undefined,
    installedAt: asText(row.installedAt) || undefined,
    updatedAt: asText(row.updatedAt) || undefined,
    versions: listOf(row.versions).map(parseSkillVersion),
    path: asText(row.path) || undefined,
    fileCount: typeof row.fileCount === "number" ? row.fileCount : undefined,
    bytes: typeof row.bytes === "number" ? row.bytes : undefined,
    updateAvailable: row.updateAvailable === true,
    availableHash: asText(row.availableHash) || undefined,
    conflict: asText(row.conflict) || undefined,
    diagnostics: listOf(row.diagnostics).map((item) => asText(item)).filter((item) => item),
  };
}

function parseSkillSource(value: unknown): SkillSourceView {
  const row = asRecord(value);
  return {
    id: asText(row.id),
    kind: asText(row.kind),
    url: asText(row.url),
    trust: asText(row.trust),
    createdAt: asText(row.createdAt) || undefined,
  };
}

/** The error body's message, field issues, conflict revision, code and the
 * permission detail (reason/requiredKey/scope). */
async function readErrorBody(
  response: Response,
): Promise<{
  message: string;
  issues: SettingsIssue[];
  revision: number | undefined;
  code: string | undefined;
  eventSeq: number | undefined;
  detail: KeelErrorDetail;
}> {
  const issues: SettingsIssue[] = [];
  let revision: number | undefined;
  let code: string | undefined;
  let message = "";
  let reason: string | undefined;
  let requiredKey: string | undefined;
  let scope: string | undefined;
  let eventSeq: number | undefined;
  try {
    const text = await response.text();
    try {
      const body = asRecord(JSON.parse(text));
      if (typeof body.error === "string" && body.error) message = body.error;
      else if (typeof body.message === "string" && body.message) message = body.message;
      issues.push(...issueList(body.issues));
      // Commands answer a field-level 400 as `fields` (`args.path`); settings
      // answer `issues`. One carrier, so a form renders both the same way.
      issues.push(...issueList(body.fields));
      if (typeof body.revision === "number" && Number.isFinite(body.revision)) revision = body.revision;
      if (typeof body.code === "string" && body.code) code = body.code;
      if (typeof body.eventSeq === "number" && Number.isFinite(body.eventSeq) && body.eventSeq > 0) {
        eventSeq = body.eventSeq;
      }
      if (typeof body.reason === "string" && body.reason) reason = body.reason;
      if (typeof body.requiredKey === "string" && body.requiredKey) requiredKey = body.requiredKey;
      if (typeof body.key === "string" && body.key) requiredKey = requiredKey ?? body.key;
      if (typeof body.scope === "string" && body.scope) scope = body.scope;
      if (!message && issues.length) message = issues[0]?.message ?? "";
    } catch {
      message = text;
    }
    if (!message) message = `HTTP ${response.status}`;
  } catch {
    message = `HTTP ${response.status}`;
  }
  return {
    message,
    issues,
    revision,
    code,
    eventSeq,
    detail: {
      reason,
      requiredKey,
      scope,
      retryAfterSeconds: parseRetryAfter(response.headers.get("Retry-After")),
    },
  };
}

/** Retry-After is either seconds or an HTTP date; the UI shows whole seconds. */
function parseRetryAfter(value: string | null): number | undefined {
  if (!value) return undefined;
  const trimmed = value.trim();
  if (/^\d+$/.test(trimmed)) {
    const seconds = Number(trimmed);
    return Number.isFinite(seconds) && seconds >= 0 ? seconds : undefined;
  }
  const at = Date.parse(trimmed);
  if (!Number.isFinite(at)) return undefined;
  return Math.max(0, Math.ceil((at - Date.now()) / 1000));
}

/** A 503 detail that already names service unavailability must not be wrapped
 * in a second "Service unavailable:" prefix (en) or its Chinese equivalent.
 * The server's sentence is kept verbatim when it already says it once. */
function serviceUnavailableMessage(message: string | undefined): string {
  const detail = (message ?? "").trim();
  if (!detail || detail === "HTTP 503") return t("error.serviceUnavailable");
  if (
    /service\s+(?:is\s+)?(?:temporarily\s+)?unavailable/i.test(detail) ||
    detail.includes(t("error.serviceUnavailable")) ||
    detail.includes("服务暂不可用")
  ) {
    return detail;
  }
  return t("error.serviceUnavailableDetail", { detail });
}

/** One sentence per refusal status, with the server's own message appended when
 * it adds information (a 403's reason, a 400's field). Never replaces the
 * server's code: the caller still holds the KeelApiError. */
/** Backend sentences are Chinese today. An English surface must not paste one
 * into an otherwise English error: the localized status sentence carries the
 * meaning and the request id/code carry the trace. Chinese keeps its detail. */
const CJK = /[\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff]/;
export function localizedServerDetail(message: string | undefined): string {
  const detail = (message ?? "").trim();
  if (!detail) return "";
  return locale().toLowerCase().startsWith("en") && CJK.test(detail) ? "" : detail;
}

/** A server message when it is safe to show on the current locale, otherwise
 * the caller's localized fallback. */
export function localizedServerMessage(message: string | undefined, fallback: string): string {
  return localizedServerDetail(message) || fallback;
}

export function errorMessageOf(error: unknown): string {
  if (!(error instanceof KeelApiError)) {
    // A frontend-produced Error already carries UI copy (for example the
    // Work projection's Chinese failure sentence). Only server answers are
    // subject to the CJK guard, never the app's own message.
    return error instanceof Error && error.message ? error.message : String(error);
  }
  const serverDetail = localizedServerDetail(error.message);
  const detail = serverDetail && error.message !== "HTTP " + error.status
    ? t("error.detailSuffix", { detail: serverDetail })
    : "";
  switch (error.status) {
    case 400:
      return t("error.invalidInput", { detail });
    case 401:
      return t("error.authExpired");
    case 403:
      return error.requiredKey
        ? t("error.permissionRequired", { key: error.requiredKey, detail })
        : t("error.permission", { detail });
    case 404:
      return t("error.notFound");
    case 409:
      return t("error.conflict", { detail });
    case 429:
      return error.retryAfterSeconds !== undefined
        ? t("error.rateLimitedRetry", { seconds: error.retryAfterSeconds })
        : t("error.rateLimited");
    case 503:
      return serviceUnavailableMessage(localizedServerDetail(error.message));
    default:
      return localizedServerMessage(error.message, t("error.requestFailed", { status: error.status }));
  }
}

async function readError(response: Response): Promise<string> {
  return (await readErrorBody(response)).message;
}

// ---- deployment capability normalization ---------------------------------
//
// `GET /v1/media/capabilities` and `GET /v1/realtime/status` describe the
// deployment's own process, so their bodies are operator facts, not model
// output. This layer keeps only what the settings page may print: documented
// KEEL_* environment NAMES, a short human reason and a model id. URLs, keys,
// stack traces and transport errors are dropped here, before any screen sees
// them.

/** The environment names the settings page may show. Anything else in a
 * server body is not a documented operator hint and is not displayed. */
const CAPABILITY_ENV_NAME = /^KEEL_(?:MEDIA|REALTIME)_[A-Z0-9_]+$/;

const envNamesOf = (value: unknown): string[] => {
  const raw = Array.isArray(value) ? value : typeof value === "string" ? value.split(/[,\s]+/) : [];
  const names: string[] = [];
  for (const item of raw) {
    if (typeof item !== "string") continue;
    const name = item.trim();
    if (!CAPABILITY_ENV_NAME.test(name) || names.includes(name)) continue;
    names.push(name);
  }
  return names;
};

/** A provider reason is free text from outside this process. A reader can act
 * on a sentence; a URL, a credential, a stack trace or a transport error is a
 * deployment internal (and printing it would leak what the page promises not
 * to). */
const isSafeReason = (text: string): boolean => {
  if (!text || text.length > 160) return false;
  if (/https?:\/\//i.test(text)) return false;
  if (/\b(?:api[_-]?key|access[_-]?key|token|secret|bearer|authorization|password)\b\s*[:=]/i.test(text)) {
    return false;
  }
  if (/\b(?:panic|goroutine|runtime error|segmentation fault|nil pointer)\b/i.test(text)) return false;
  if (/\b[\w.-]+\.go:\d+\b/.test(text)) return false;
  if (/\b(?:dial tcp|connection refused|connection reset|no such host|i\/o timeout)\b/i.test(text)) return false;
  if (/[A-Za-z0-9_-]{32,}/.test(text)) return false;
  return true;
};

const reasonOf = (row: Record<string, unknown>): string | undefined => {
  const raw = row.reason ?? row.detail ?? row.message;
  if (typeof raw !== "string") return undefined;
  const text = raw.trim().replace(/\s+/g, " ");
  return text && isSafeReason(text) ? text : undefined;
};

const modelIdOf = (row: Record<string, unknown>): string | undefined => {
  const raw = row.model ?? row.modelId ?? row.defaultModel;
  if (typeof raw !== "string") return undefined;
  const text = raw.trim();
  if (!text || text.length > 120 || /\s/.test(text) || text.includes("://")) return undefined;
  return text;
};

const capabilityStatusOf = (row: Record<string, unknown>): MediaCapabilityStatus => {
  const token = typeof row.status === "string" ? row.status.trim().toLowerCase().replace(/_/g, "-") : "";
  if (["available", "configured", "ready", "ok", "enabled", "supported", "on"].includes(token)) {
    return "available";
  }
  if (["unsupported", "not-supported", "unavailable", "disabled", "unimplemented", "off"].includes(token)) {
    return "unsupported";
  }
  if (["unconfigured", "not-configured", "missing", "needs-config", "needs-configuration"].includes(token)) {
    return "unconfigured";
  }
  if (typeof row.available === "boolean") return row.available ? "available" : "unconfigured";
  if (typeof row.configured === "boolean") return row.configured ? "available" : "unconfigured";
  if (typeof row.supported === "boolean") return row.supported ? "available" : "unsupported";
  if (row.enabled === true) return "available";
  return "unconfigured";
};

/** `imageEdit` / `image_edit` / `image.edit` all name the same row. */
const canonicalCapabilityId = (value: unknown): string => {
  if (typeof value !== "string") return "";
  return value
    .trim()
    .replace(/([a-z0-9])([A-Z])/g, "$1-$2")
    .toLowerCase()
    .replace(/[_.\s]+/g, "-")
    .replace(/-+/g, "-")
    .replace(/^-|-$/g, "");
};

const rowRecordOf = (value: unknown): Record<string, unknown> | null =>
  value !== null && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : null;

const capabilityViewOf = (id: string, row: Record<string, unknown>): MediaCapabilityView => ({
  id: canonicalCapabilityId(id),
  status: capabilityStatusOf(row),
  reason: reasonOf(row),
  env: envNamesOf(row.env ?? row.envs ?? row.missingEnv ?? row.missingEnvVars ?? row.requiredEnv ?? row.requiredEnvVars),
  model: modelIdOf(row),
});

const CAPABILITY_CONTAINERS = ["capabilities", "media", "mediaCapabilities", "items"] as const;

/** Keys of the flat report that are not capabilities themselves. */
const FLAT_REPORT_KEYS = new Set(["configured", "ready", "models", "env", "envs", "missingEnv", "requiredEnv"]);

/** The gateway's own report is a flat map: `{configured, llm, image, decision,
 * video, tts, stt, realtime, models}`. `true` means the deployment can serve
 * it, `false` means it cannot; `models` names the model behind each one. A
 * false is「不支持」, not「未配置」: the gateway answered, and the answer was no. */
const flatCapabilityRowsOf = (body: Record<string, unknown>): MediaCapabilityView[] => {
  const models = rowRecordOf(body.models) ?? {};
  const rows: MediaCapabilityView[] = [];
  for (const [key, value] of Object.entries(body)) {
    if (typeof value !== "boolean" || FLAT_REPORT_KEYS.has(key)) continue;
    const id = canonicalCapabilityId(key);
    if (!id) continue;
    const model = typeof models[key] === "string" ? (models[key] as string) : undefined;
    rows.push({ id, status: value ? "available" : "unsupported", env: [], ...(model ? { model } : {}) });
  }
  // Editing rides on the image model: a deployment that can generate can also
  // edit with the same provider, while the screen lists the two operations apart.
  const image = rows.find((row) => row.id === "image" && row.status === "available");
  if (image && !rows.some((row) => row.id === "image-edit")) {
    rows.push({ ...image, id: "image-edit" });
  }
  return rows;
};

/** Tolerates the three natural wire shapes: a map keyed by capability id, an
 * array of rows carrying `id`/`capability`/`kind`, and the gateway's own flat
 * boolean report. */
const mediaCapabilityRowsOf = (body: Record<string, unknown>): MediaCapabilityView[] => {
  const containerKey = CAPABILITY_CONTAINERS.find((key) => key in body);
  if (containerKey === undefined) return flatCapabilityRowsOf(body);
  const container = body[containerKey];
  const rows: MediaCapabilityView[] = [];
  if (Array.isArray(container)) {
    for (const item of container) {
      const row = rowRecordOf(item);
      if (!row) continue;
      const id = canonicalCapabilityId(row.id ?? row.capability ?? row.kind ?? row.name ?? row.type);
      if (id) rows.push(capabilityViewOf(id, row));
    }
    return rows;
  }
  const map = rowRecordOf(container);
  if (!map) return rows;
  for (const [key, value] of Object.entries(map)) {
    if (typeof value === "boolean") {
      const id = canonicalCapabilityId(key);
      if (id) rows.push({ id, status: value ? "available" : "unconfigured", env: [] });
      continue;
    }
    const row = rowRecordOf(value);
    if (!row) continue;
    const id = canonicalCapabilityId(row.id ?? row.capability ?? key);
    if (id) rows.push(capabilityViewOf(id, row));
  }
  return rows;
};

const mediaCapabilitiesOf = (body: Record<string, unknown>): MediaCapabilitiesView => ({
  configured:
    typeof body.configured === "boolean" ? body.configured : typeof body.ready === "boolean" ? body.ready : true,
  capabilities: mediaCapabilityRowsOf(body),
  env: envNamesOf(body.env ?? body.envs ?? body.missingEnv ?? body.requiredEnv),
});

/** A provider/kind name is a display label; a URL smuggled into one is not. */
const safeLabelOf = (value: unknown): string | undefined => {
  if (typeof value !== "string") return undefined;
  const text = value.trim();
  if (!text || text.length > 80 || text.includes("://")) return undefined;
  return text;
};

const realtimeStatusOf = (body: Record<string, unknown>): RealtimeStatusView => ({
  configured: body.configured === true,
  provider: safeLabelOf(body.provider),
  kind: safeLabelOf(body.kind),
  models: Array.isArray(body.models)
    ? body.models.map((model) => safeLabelOf(model)).filter((model): model is string => model !== undefined)
    : [],
  inputSampleRate: typeof body.inputSampleRate === "number" ? body.inputSampleRate : undefined,
  outputSampleRate: typeof body.outputSampleRate === "number" ? body.outputSampleRate : undefined,
});

/** `POST /v1/providers/{id}/test` → the view. The error text is the server's
 * measured reason and never carries a credential (the server composes it from
 * field paths); the model ids are plain strings. */
const providerProbeOf = (body: Record<string, unknown>): ProviderProbeView => ({
  providerId: String(body.providerId ?? ""),
  providerType: textOr(body.providerType),
  apiType: textOr(body.apiType),
  endpoint: textOr(body.endpoint),
  ok: body.ok === true,
  status: String(body.status ?? "unreachable"),
  latencyMs: typeof body.latencyMs === "number" ? body.latencyMs : undefined,
  modelCount: typeof body.modelCount === "number" ? body.modelCount : undefined,
  models: Array.isArray(body.models)
    ? body.models
        .map((model) => (typeof model === "string" ? model.trim() : ""))
        .filter((model) => model !== "")
    : [],
  modelDetails: Array.isArray(body.modelDetails) ? probeModelList(body.modelDetails) : [],
  error: textOr(body.error),
  issues: issueList(body.issues),
});

/** The probe's per-model rows. A row with no id is dropped (an id is the one
 * fact a row cannot invent); a missing source is normalized to `heuristic`,
 * the weakest label, so an unreadable body can never be shown as a discovery.
 */
const probeModelList = (value: unknown[]): ProbeModelView[] =>
  value
    .map((raw): ProbeModelView | null => {
      const row = asRecord(raw);
      const modelId = textOr(row.modelId);
      if (!modelId) return null;
      const levels = Array.isArray(row.reasoningLevels)
        ? row.reasoningLevels
            .map((level) => (typeof level === "string" ? level.trim() : ""))
            .filter((level) => level !== "")
        : [];
      return {
        modelId,
        displayName: textOr(row.displayName),
        contextWindow: typeof row.contextWindow === "number" ? row.contextWindow : 0,
        maxOutputTokens: typeof row.maxOutputTokens === "number" ? row.maxOutputTokens : 0,
        supportsReasoning: row.supportsReasoning === true,
        reasoningLevels: levels,
        supportsImage: row.supportsImage === true,
        supportsTools: row.supportsTools === true,
        source: probeSourceOf(row.source),
      };
    })
    .filter((row): row is ProbeModelView => row !== null);

const probeSourceOf = (value: unknown): ProbeModelSource => {
  if (value === "user" || value === "upstream" || value === "catalog" || value === "heuristic") {
    return value;
  }
  return "heuristic";
};

// ---- agent & team registry normalization ---------------------------------
//
// The shapes are `internal/httpapi/agentteam_dto.go`. A listing may arrive as
// `{agents:[...]}` / `{teams:[...]}` or as a bare array (the envelope is the
// DTO's; a bare collection is accepted so a route that answers the array
// directly still renders). Every field is coerced here so a malformed row can
// never crash a card; ids and names survive even when the rest is missing.

const textOr = (value: unknown): string | undefined =>
  typeof value === "string" && value.trim() !== "" ? value : undefined;

const objectOr = (value: unknown): Record<string, unknown> | undefined =>
  value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : undefined;

/** The bearer of the app's live human session. KeelHttp keeps it current; the
 * media module (which writes through its own fetch) reads it so every `/v1`
 * request carries the same Authorization header, whichever code path sends it. */
let activeSessionToken: string | null = null;

const SESSION_TOKEN_KEY = "keel.session.bearer.v1";

/** Restore the persisted bearer before the first API call. The terminal is
 * headless and its tests must not share credentials across runs, so it keeps
 * the token in memory only. */
export async function hydrateSessionToken(): Promise<void> {
  if (platform.idiom === "terminal") return;
  try {
    activeSessionToken = await Storage.getItem(SESSION_TOKEN_KEY);
  } catch {
    activeSessionToken = null;
  }
}

function rememberSessionToken(token: string): void {
  activeSessionToken = token;
  if (platform.idiom === "terminal") return;
  void Storage.setItem(SESSION_TOKEN_KEY, token).catch(() => {});
}

function forgetSessionToken(): void {
  activeSessionToken = null;
  if (platform.idiom === "terminal") return;
  void Storage.removeItem(SESSION_TOKEN_KEY).catch(() => {});
}

export const currentSessionToken = (): string | null => activeSessionToken;

// ---- pending local-entry opt-out ------------------------------------------
//
// A logout request that never reaches the server leaves the local-admin entry
// enabled, so the next boot would silently claim it again. The failed caller
// records that fact and the next boot retries the opt-out before it may treat
// an ambient local admin as an entry (change keel-local-admin).

const LOCAL_LOGOUT_PENDING_KEY = "keel.local.logout-pending.v1";
let localLogoutPendingMemory = false;

/** Restore the pending opt-out flag. The terminal keeps it in memory like the
 * bearer; a browser persists it so a reload cannot forget the failed logout. */
export async function hydrateLocalLogoutPending(): Promise<boolean> {
  if (platform.idiom === "terminal") return localLogoutPendingMemory;
  try {
    localLogoutPendingMemory = (await Storage.getItem(LOCAL_LOGOUT_PENDING_KEY)) === "1";
  } catch {
    localLogoutPendingMemory = false;
  }
  return localLogoutPendingMemory;
}

/** Record (or clear) the pending opt-out flag. */
export function rememberLocalLogoutPending(pending: boolean): void {
  localLogoutPendingMemory = pending;
  if (platform.idiom === "terminal") return;
  if (pending) {
    void Storage.setItem(LOCAL_LOGOUT_PENDING_KEY, "1").catch(() => {});
  } else {
    void Storage.removeItem(LOCAL_LOGOUT_PENDING_KEY).catch(() => {});
  }
}

/** Attach the session bearer to a request's headers. Header auth needs no CSRF
 * token: a cross-site page cannot set Authorization. */
export function withAuth(headers: Record<string, string> | undefined): Record<string, string> {
  const merged = headers ? { ...headers } : {};
  if (activeSessionToken) merged.Authorization = `Bearer ${activeSessionToken}`;
  return merged;
}

const boardNumber = (value: unknown): number =>
  typeof value === "number" && Number.isFinite(value) ? value : 0;

const boardText = (value: unknown): string | undefined =>
  typeof value === "string" && value.trim() !== "" ? value : undefined;

/** One sync entry as the management API sends it. The Phase 0 DTO carries the
 * key/platform/enabled/owned facts and an inbox depth; the Phase 2 design's
 * health facts stay optional until the adapter provides them. */
function parseSyncQueueLag(value: unknown): BoardSyncQueueLag | null | undefined {
  if (value === null) return null;
  const row = asRecord(value);
  if (!row) return undefined;
  return {
    outstanding: boardNumber(row.outstanding),
    ...(typeof row.oldestAt === "string" ? { oldestAt: row.oldestAt } : {}),
    ...(typeof row.ageSeconds === "number" ? { ageSeconds: row.ageSeconds } : {}),
  };
}

/** `undefined` means the board didn't send lag; `null` means it couldn't
 * measure it. A measured object with null members means the queues are empty. */
function parseSyncLag(value: unknown): BoardSyncLag | null | undefined {
  if (value === null) return null;
  const row = asRecord(value);
  if (!row) return undefined;
  const inbox = parseSyncQueueLag(row.inbox);
  const outbox = parseSyncQueueLag(row.outbox);
  if (inbox === undefined && outbox === undefined) return undefined;
  return { inbox: inbox ?? null, outbox: outbox ?? null };
}

/** Parse GET /sync/entries, /sync/status key and /sync/entries/{key}/status.
 * key/platform/enabled/owned facts and the measured health fields are optional:
 * an older mounted board omits them, and the UI shows unknown rather than 0. */
function parseSyncEntry(value: unknown): BoardSyncEntryView {
  const row = asRecord(value);
  const inbox = asRecord(row?.inbox);
  const outbox = asRecord(row?.outbox);
  const entry: BoardSyncEntryView = {
    key: String(row?.key ?? ""),
    platform: String(row?.platform ?? ""),
    enabled: row?.enabled === true,
    owned: row?.owned === true,
    createdAt: String(row?.createdAt ?? ""),
    updatedAt: String(row?.updatedAt ?? ""),
  };
  if (inbox) {
    entry.inbox = {
      pending: boardNumber(inbox.pending),
      leased: boardNumber(inbox.leased),
      done: boardNumber(inbox.done),
      dead: boardNumber(inbox.dead),
    };
  }
  if (outbox) {
    entry.outbox = {
      pending: boardNumber(outbox.pending),
      leased: boardNumber(outbox.leased),
      done: boardNumber(outbox.done),
      dead: boardNumber(outbox.dead),
    };
  }
  const credential = boardText(row?.credential);
  if (credential === "valid" || credential === "invalid" || credential === "unknown") entry.credential = credential;
  if (Array.isArray(row?.routes)) {
    entry.routes = row.routes
      .map((item) => asRecord(item))
      .filter((item): item is Record<string, unknown> => item !== null)
      .map((item) => ({ from: String(item.from ?? ""), to: String(item.to ?? "") }));
  }
  if (Array.isArray(row?.targets)) {
    entry.targets = row.targets
      .map((item) => asRecord(item))
      .filter((item): item is Record<string, unknown> => item !== null)
      .map((item) => ({
        target: String(item.target ?? ""),
        ...(typeof item.root === "string" || typeof item.root === "number" ? { root: String(item.root) } : {}),
        status: String(item.status ?? ""),
        ...(typeof item.pending === "number" ? { pending: item.pending } : {}),
        ...(typeof item.leased === "number" ? { leased: item.leased } : {}),
        ...(typeof item.dead === "number" ? { dead: item.dead } : {}),
        ...(typeof item.attempts === "number" ? { attempts: item.attempts } : {}),
        ...(typeof item.lastError === "string" ? { lastError: item.lastError } : {}),
        ...(typeof item.undelivered === "number" ? { undelivered: item.undelivered } : {}),
        ...(typeof item.lastDeliveryAt === "string" ? { lastDeliveryAt: item.lastDeliveryAt } : {}),
      }));
  }
  if ("lag" in (row ?? {})) {
    const lag = parseSyncLag(row?.lag);
    if (lag !== undefined) entry.lag = lag;
  }
  if ("oldestPendingAgeSeconds" in (row ?? {})) {
    if (row?.oldestPendingAgeSeconds === null) entry.oldestPendingAgeSeconds = null;
    else if (typeof row?.oldestPendingAgeSeconds === "number") entry.oldestPendingAgeSeconds = row.oldestPendingAgeSeconds;
  }
  if (typeof row?.failures24h === "number") entry.failures24h = row.failures24h;
  if (typeof row?.bridgeHost === "string") entry.bridgeHost = row.bridgeHost;
  if (typeof row?.bridgeErrors === "number") entry.bridgeErrors = row.bridgeErrors;
  return entry;
}

function parseWatcher(value: unknown): BoardWatcherView {
  const row = asRecord(value) ?? {};
  const filter = asRecord(row.filter);
  const watcher: BoardWatcherView = {
    id: String(row.id ?? ""),
    channel: String(row.channel ?? ""),
    action: String(row.action ?? ""),
    enabled: row.enabled === true,
    createdAt: String(row.createdAt ?? ""),
    updatedAt: String(row.updatedAt ?? ""),
  };
  if (typeof row.bot === "string") watcher.bot = row.bot;
  if (typeof row.cursor === "string") watcher.cursor = row.cursor;
  if (filter) {
    watcher.filter = {};
    if (Array.isArray(filter.types)) {
      watcher.filter.types = filter.types.filter((item): item is string => typeof item === "string");
    }
    const labels = asRecord(filter.labels);
    if (labels) {
      const out: Record<string, string> = {};
      for (const [key, entry] of Object.entries(labels)) if (typeof entry === "string") out[key] = entry;
      watcher.filter.labels = out;
    }
  }
  if (typeof row.lastDeliveryAt === "string") watcher.lastDeliveryAt = row.lastDeliveryAt;
  if (typeof row.dead === "number") watcher.dead = row.dead;
  if (typeof row.lastError === "string") watcher.lastError = row.lastError;
  return watcher;
}

function parseSchedule(value: unknown): BoardScheduleView {
  const row = asRecord(value) ?? {};
  const labels = asRecord(row.labels);
  const schedule: BoardScheduleView = {
    id: String(row.id ?? ""),
    channel: String(row.channel ?? ""),
    creator: String(row.creator ?? ""),
    nextRunAt: String(row.nextRunAt ?? ""),
    sent: boardNumber(row.sent),
    status: String(row.status ?? ""),
    attempts: boardNumber(row.attempts),
    createdAt: String(row.createdAt ?? ""),
    updatedAt: String(row.updatedAt ?? ""),
  };
  if (typeof row.re === "string") schedule.re = row.re;
  if (labels) {
    const out: Record<string, string> = {};
    for (const [key, entry] of Object.entries(labels)) if (typeof entry === "string") out[key] = entry;
    schedule.labels = out;
  }
  if (typeof row.everySeconds === "number") schedule.everySeconds = row.everySeconds;
  if (typeof row.untilAt === "string") schedule.untilAt = row.untilAt;
  if (typeof row.times === "number") schedule.times = row.times;
  if (typeof row.lastError === "string") schedule.lastError = row.lastError;
  if (typeof row.cancelReason === "string") schedule.cancelReason = row.cancelReason;
  if (typeof row.completedAt === "string") schedule.completedAt = row.completedAt;
  return schedule;
}

/** Parse the session-level freeze projection shared by the list, the open read
 * and the freeze actions. Absent fields stay absent; `frozen` is a boolean. */
/** Narrow a wire value to the closed access-mode vocabulary. */
function isSessionAccessMode(value: unknown): value is SessionAccessMode {
  return value === "ask" || value === "auto" || value === "full";
}

function freezeFieldsOf(row: Record<string, unknown>): SessionFreezeState {
  const state: SessionFreezeState = { frozen: row.frozen === true };
  if (typeof row.frozenAt === "string") state.frozenAt = row.frozenAt;
  if (typeof row.frozenByAccountId === "string") state.frozenByAccountId = row.frozenByAccountId;
  if (typeof row.frozenByDisplayName === "string") state.frozenByDisplayName = row.frozenByDisplayName;
  if (typeof row.freezeReason === "string") state.freezeReason = row.freezeReason;
  return state;
}

/** A durable stop request id. A retry of the same click must reuse this id so
 * the server returns the same stop batch instead of allocating a second epoch. */
function newStopRequestId(): string {
  const cryptoAny = globalThis.crypto as { randomUUID?: () => string } | undefined;
  if (cryptoAny?.randomUUID) return cryptoAny.randomUUID();
  return `stop_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
}

export class KeelHttp implements SettingsApi, BoardApi {
  readonly base: string;
  private readonly fetchImpl: FetchLike;
  /** The human session bearer returned by login. Every `/v1` request attaches
   * it; there is no cookie and no CSRF token. */
  private sessionToken: string | null = null;
  /** Bumped whenever a new bearer is captured (login/change-password) and on
   * clearAuth. A request remembers the generation it was sent under, and a 401
   * only reaches the handler when it still matches: an old request for the
   * previous account must not clear the session the next account just opened. */
  private sessionGeneration = 0;
  /** The owning store's session epoch (installed with the unauthorized handler).
   * A store can replace this client with another one; the instance-local
   * generation above would still match on the replaced instance, so the epoch is
   * the per-session authority across every client the store ever used. A request
   * captures it at send time; a 401 compares it with the live epoch. */
  private sessionEpoch: (() => number) | null = null;
  /** The owning store's "a new sign-in is beginning" hook. It advances the
   * store epoch *before* a new bearer is installed, so an old request's 401
   * that arrives while login() is still in flight can never match the live
   * epoch and clear the token the answer is about to carry. */
  private signInStart: (() => void) | null = null;
  /** Whether a request without its own bearer may borrow the app's ambient
   * session token (`activeSessionToken`). App and test clients keep the
   * default; a dedicated client for another origin (the embeddable BoardView)
   * opts out so a host session never leaks to that origin. */
  private readonly ambientToken: boolean;
  /** Called on a 401 that means "the session is no longer valid" (an expired,
   * revoked or disabled session). The store turns that into the login gate; a
   * failed login attempt is not routed here. `generation` is the session the
   * rejected request was sent under. */
  private unauthorizedHandler:
    | ((error: KeelApiError, path: string, generation: number) => void)
    | null = null;

  constructor(base = "", fetchImpl?: FetchLike, options: { ambientToken?: boolean } = {}) {
    this.base = base.replace(/\/$/, "");
    this.ambientToken = options.ambientToken !== false;
    // Deferred, so constructing a client never touches a platform without
    // `fetch`; only a request does.
    this.fetchImpl = fetchImpl ?? ((input: string, init?: RequestInit) => fetch(input, init));
  }

  url(path: string): string {
    return `${this.base}${path}`;
  }

  /** The request transport with the session bearer already attached; event
   * streams use it too. */
  transport(): FetchLike {
    return (input, init) =>
      this.fetchImpl(input, { ...init, headers: this.headersFor(init) });
  }

  /** Install the session-expiry callback (the store's login gate). It receives
   * the session epoch the rejected request was sent under. */
  onUnauthorized(
    handler: ((error: KeelApiError, path: string, epoch: number) => void) | null,
  ): void {
    this.unauthorizedHandler = handler;
  }

  /** Install the owning store's session epoch. The store owns the session, so
   * the epoch survives this client being replaced: a request sent before a
   * transport swap or a login is stale afterwards even if this instance's own
   * generation never moved. */
  setSessionEpoch(reader: (() => number) | null): void {
    this.sessionEpoch = reader;
  }

  /** Install the store's sign-in boundary. login()/changePassword() call it
   * before they touch this client's bearer, so the epoch moves in the same
   * synchronous step that starts the transition: no request sent under the
   * old session can be answered and matched against the new one. */
  setSignInStart(start: (() => void) | null): void {
    this.signInStart = start;
  }

  /** A credential exchange is beginning. The store epoch advances before
   * anything is sent, so the whole transition is fenced from its first
   * synchronous instruction. `dropBearer` is true for a fresh login (a stale
   * bearer must not shadow the answer) and false for a password change, which
   * must still authenticate the request with the current bearer. */
  private beginSignIn(dropBearer: boolean): void {
    if (dropBearer) this.clearAuth();
    this.signInStart?.();
  }

  /** The session epoch in force: the store's when one is installed, else this
   * instance's own generation. */
  private currentEpoch(): number {
    return this.sessionEpoch ? this.sessionEpoch() : this.sessionGeneration;
  }

  /** The bearer in force, if any (a test can assert the header). */
  token(): string | null {
    return this.sessionToken;
  }

  /** The session generation: bumped when a bearer is captured and on
   * clearAuth, so a caller can tell whether a request belongs to the current
   * session. */
  generation(): number {
    return this.sessionGeneration;
  }

  /** Forget the session bearer (logout, or a rejected session). */
  clearAuth(): void {
    this.sessionToken = null;
    this.sessionGeneration += 1;
    forgetSessionToken();
  }

  /** Parse a session document and remember its bearer. */
  private captureSession(value: unknown): AuthSessionView {
    const session = parseAuthSession(value);
    if (session.token) {
      this.sessionToken = session.token;
      this.sessionGeneration += 1;
      rememberSessionToken(session.token);
    }
    return session;
  }

  /** The headers a request runs with: the caller's own plus the session bearer.
   * Plain objects keep this working on a host with no `Headers` global. */
  private headersFor(init: RequestInit | undefined): Record<string, string> {
    const headers: Record<string, string> = {};
    const raw = init?.headers;
    if (raw && typeof Headers !== "undefined" && raw instanceof Headers) {
      raw.forEach((value, key) => {
        headers[key] = value;
      });
    } else if (Array.isArray(raw)) {
      for (const [key, value] of raw) headers[key] = value;
    } else if (raw) {
      Object.assign(headers, raw as Record<string, string>);
    }
    const token = this.sessionToken ?? (this.ambientToken ? activeSessionToken : null);
    if (token && !headers.Authorization && !headers.authorization) {
      headers.Authorization = `Bearer ${token}`;
    }
    return headers;
  }

  async request(path: string, init?: RequestInit): Promise<Response> {
    // The session this request is sent under. A 401 that arrives after another
    // account logged in (possibly through a replacement client) belongs to the
    // previous session: the handler compares this epoch and leaves the new
    // session alone.
    const epoch = this.currentEpoch();
    const response = await this.fetchImpl(this.url(path), {
      ...init,
      headers: this.headersFor(init),
    });
    if (!response.ok) {
      const { message, issues, revision, code, eventSeq, detail } = await readErrorBody(response);
      const requestId = response.headers.get("x-request-id") ?? response.headers.get("x-keel-request-id") ?? undefined;
      const error = new KeelApiError(response.status, message, issues, revision, code, detail, requestId ?? undefined, eventSeq);
      // A 401 from a real endpoint is the session ending. Login/bootstrap 401s
      // are credential answers for the form, and a password change's 401 is the
      // current password being wrong: neither may throw the reader out. A
      // webticket 401 is a local-only/off answer (the built-in local admin has
      // no session row to bind), and callers already treat it as "no ticket".
      if (
        response.status === 401 &&
        this.unauthorizedHandler &&
        epoch === this.currentEpoch() &&
        path !== "/v1/auth/login" &&
        path !== "/v1/auth/bootstrap" &&
        path !== "/v1/auth/webticket" &&
        !(path === "/v1/auth/password" && code === "invalid_credentials")
      ) {
        this.unauthorizedHandler(error, path, epoch);
      }
      throw error;
    }
    return response;
  }

  /**
   * Probe the API: 2xx means a live, authenticated keel serve; 401/403 means a
   * live server that wants a session (the login gate); anything else (network
   * error, 404 from a static host) means there is no live API.
   */
  async probe(timeoutMs = 1600): Promise<"ok" | "auth" | "down"> {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), timeoutMs);
    try {
      const response = await this.fetchImpl(this.url("/v1/capabilities"), {
        headers: this.headersFor(undefined),
        signal: controller.signal,
      });
      if (response.ok) return "ok";
      if (response.status === 401 || response.status === 403) return "auth";
      return "down";
    } catch {
      return "down";
    } finally {
      clearTimeout(timer);
    }
  }

  /**
   * The session document. Anonymous means no bearer is configured yet; the
   * login form needs no CSRF exchange before it posts.
   */
  async authSession(): Promise<AuthSessionView> {
    const response = await this.request("/v1/auth/session");
    return this.captureSession(await response.json());
  }

  /** Exchange username+password for a human session bearer. The answer carries
   * `mustChangePassword`; a 401 is the same shape for a missing account and a
   * wrong password (the server does not say which). */
  async login(username: string, password: string): Promise<AuthSessionView> {
    // A login starts a fresh credential; a stale bearer must not shadow it.
    // beginSignIn also advances the store's session epoch *before* anything is
    // sent, so an old in-flight 401 cannot match the new session (see
    // setSignInStart).
    this.beginSignIn(true);
    const response = await this.request("/v1/auth/login", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ username, password }),
    });
    return this.captureSession(await response.json());
  }

  /** Mint the local desktop's own administrator session (change
   * keel-local-admin). Local-only/off deployments answer a loopback request
   * only; auth=required answers 409 `local_session_unavailable`, which the
   * caller treats as "this deployment has a credential gate". */
  async localSession(): Promise<AuthSessionView> {
    // The custom header makes the request non-simple: a cross-site page cannot
    // send it without a CORS preflight, which the server never approves.
    const response = await this.request("/v1/auth/local-session", {
      method: "POST",
      headers: { "X-Keel-Local-Session": "1" },
    });
    return this.captureSession(await response.json());
  }

  /** Redeem the one-time setup token. The server does not log the browser in:
   * the account starts in the must-change state, so the caller logs in next. */
  async bootstrap(token: string, username: string, password: string, displayName?: string): Promise<void> {
    this.clearAuth();
    await this.request("/v1/auth/bootstrap", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        token,
        username,
        password,
        ...(displayName && displayName.trim() ? { displayName: displayName.trim() } : {}),
      }),
    });
  }

  /** Change the password; the server revokes every old session and answers the
   * fresh bearer. */
  async changePassword(currentPassword: string, newPassword: string): Promise<AuthSessionView> {
    // The server revokes every old session and answers the fresh bearer; the
    // transition is fenced from its first synchronous instruction so an old
    // request's 401 cannot land against the new token. The current bearer is
    // kept: this request authenticates the change with it.
    this.beginSignIn(false);
    const response = await this.request("/v1/auth/password", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ currentPassword, newPassword }),
    });
    return this.captureSession(await response.json());
  }

  async logout(): Promise<void> {
    await this.request("/v1/auth/logout", { method: "POST" });
    this.clearAuth();
  }

  /** The caller's identity and effective permissions. The UI's `can()` reads
   * this answer; the server remains the authority for every request. */
  async whoami(): Promise<WhoAmI> {
    const response = await this.request("/v1/auth/whoami");
    return parseWhoAmI(await response.json());
  }

  async capabilities(): Promise<Record<string, unknown>> {
    const response = await this.request("/v1/capabilities");
    return (await response.json()) as Record<string, unknown>;
  }

  /** `POST /v1/auth/webticket`: a short-lived, audience-bound credential for a
   * browser subresource that cannot attach `Authorization` (an iframe
   * document, an <Image> source, a WebSocket handshake, a plugin WebView
   * bridge). The ticket is not a general bearer: it still names this session,
   * so revocation and expiry apply. */
  async webTicket(audience: string): Promise<string> {
    const response = await this.request("/v1/auth/webticket", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ audience }),
    });
    const body = asRecord(await response.json());
    const ticket = typeof body.ticket === "string" ? body.ticket : "";
    if (!ticket) throw new Error("服务端没有返回 web ticket");
    return ticket;
  }

  /** `GET /v1/mcp/apps`: the app catalogue (plus the theme palettes and the
   * optional second origin). A deployment without the surface answers 501; the
   * caller reports the server's reason and falls back to text. */
  async mcpApps(): Promise<McpAppCatalogueView> {
    const response = await this.request("/v1/mcp/apps");
    return parseMcpAppCatalogue(await response.json());
  }

  /** Best-effort audit write (P3.7's durable store is not wired yet): a
   * deployment without the route answers 404/405, which is reported as `false`
   * and never blocks the UI. `detail` comes from the caller and carries no URL
   * query. */
  async auditMcpApp(entry: McpAppAuditEntry): Promise<boolean> {
    try {
      await this.request("/v1/mcp/apps/audit", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(entry),
      });
      return true;
    } catch {
      return false;
    }
  }

  /** One View-initiated app request. The proxy is the only path: no app ever
   * reaches an MCP server or the product API directly. A non-2xx body is kept
   * whole (`{jsonrpc,error:{code,message}}` or `{error:string}`) so the bridge
   * can answer the View with the server's own code. Cookie/session auth is the
   * ordinary same-origin one. */
  private async mcpAppProxy<T>(appId: string, action: string, body: unknown): Promise<T> {
    if (!APP_ID_PATTERN.test(appId)) throw new Error("invalid app id");
    const response = await this.fetchImpl(
      this.url(`/v1/mcp/apps/${encodeURIComponent(appId)}/${action}`),
      {
        method: "POST",
        headers: this.headersFor({ headers: { "Content-Type": "application/json" } }),
        body: JSON.stringify(body),
      },
    );
    let payload: unknown = null;
    try {
      payload = await response.json();
    } catch {
      payload = null;
    }
    // 202 is a confirmation still waiting on the user: never a success frame.
    if (!response.ok || response.status === 202) {
      throw new McpAppRequestError(response.status, payload);
    }
    return payload as T;
  }

  /** `POST /v1/mcp/apps/{appId}/tools/call`: a standard `CallToolResult`. */
  async mcpAppToolCall(appId: string, body: McpAppToolCallBody): Promise<McpAppCallToolResult> {
    return this.mcpAppProxy<McpAppCallToolResult>(appId, "tools/call", body);
  }

  /** `POST /v1/mcp/apps/{appId}/resources/read`: `{contents:[...]}`. */
  async mcpAppReadResource(
    appId: string,
    body: McpAppResourceReadBody,
  ): Promise<McpAppResourceReadResult> {
    return this.mcpAppProxy<McpAppResourceReadResult>(appId, "resources/read", body);
  }

  /** `POST /v1/mcp/apps/{appId}/ui/message`: the confirmed send/edit/discard
   * branch. The decision wait happens on the server, bounded by its timeout. */
  async mcpAppMessage(appId: string, body: McpAppMessageBody): Promise<McpAppMessageOutcome> {
    return this.mcpAppProxy<McpAppMessageOutcome>(appId, "ui/message", body);
  }

  /** `POST /v1/mcp/apps/{appId}/ui/open-link`: `{opened,url}` after the
   * confirmation; the caller opens it with `noopener,noreferrer`. */
  async mcpAppOpenLink(appId: string, body: McpAppOpenLinkBody): Promise<McpAppOpenLinkOutcome> {
    return this.mcpAppProxy<McpAppOpenLinkOutcome>(appId, "ui/open-link", body);
  }

  /** `POST /v1/mcp/apps/{appId}/context`: `ui/update-model-context`. The route
   * answers a JSON-RPC envelope; the bridge answers the View with `{}`. */
  async mcpAppUpdateContext(appId: string, body: McpAppContextBody): Promise<unknown> {
    return this.mcpAppProxy<unknown>(appId, "context", body);
  }

  // ---- sessions ---------------------------------------------------------

  async listSessions(limit = 50, after?: string): Promise<SessionSummary[]> {
    const query = new URLSearchParams({ limit: String(limit) });
    if (after) query.set("after", after);
    const response = await this.request(`/v1/sessions?${query.toString()}`);
    const body = (await response.json()) as unknown;
    const rows = Array.isArray(body)
      ? body
      : Array.isArray((body as { sessions?: unknown }).sessions)
        ? (body as { sessions: unknown[] }).sessions
        : [];
    return rows.map((row) => this.sessionOf(row as Record<string, unknown>));
  }

  private sessionOf(row: Record<string, unknown>): SessionSummary {
    return {
      sessionId: String(row.sessionId ?? row.id ?? ""),
      createdAt: row.createdAt as string | undefined,
      updatedAt: row.updatedAt as string | undefined,
      lastUserMessageAt: row.lastUserMessageAt as string | undefined,
      latestSessionCreatedAt: row.latestSessionCreatedAt as string | undefined,
      bot: parseWorkBot(row.bot),
      projectChips: Array.isArray(row.projectChips) ? row.projectChips.map(parseProjectChip) : [],
      lastSeq: typeof row.lastSeq === "number" ? row.lastSeq : undefined,
      runStatus: row.runStatus as string | undefined,
      lastMessageAt: row.lastMessageAt as string | undefined,
      title: row.title as string | undefined,
      lastMessage: (row.lastMessage ?? row.summary) as string | undefined,
      ownerAccountId: row.ownerAccountId as string | undefined,
      createdByAccountId: row.createdByAccountId as string | undefined,
      ownerDisplayName: row.ownerDisplayName as string | undefined,
      shared: row.shared === true,
      sharedWithMe: row.sharedWithMe === true,
      ...freezeFieldsOf(row),
    };
  }

  /** `GET /v1/sessions/{id}/decisions` — the durable approval journal. The
   * chat core consumes `decision` events; the host synthesizes them from this
   * read (docs/CHAT-SURFACE.md: decisions are not kernel event kinds). */
  async decisions(sessionId: string): Promise<DecisionView[]> {
    const response = await this.request(`/v1/sessions/${encodeURIComponent(sessionId)}/decisions`);
    const body = asRecord(await response.json());
    const rows = listOf(body.decisions);
    return rows.flatMap((raw) => {
      const row = decisionRowOf(raw);
      return row ? [row] : [];
    });
  }

  /** `POST /v1/sessions/{id}/decisions/{decisionId}/deadline` — the
   * server-owned countdown control (change keel-decision-live-client). Pause
   * keeps the durable deadline and freezes `pausedAt`; resume re-arms from the
   * remaining time; extend adds seconds and is idempotent under `requestId`.
   * The answer is the decision's render view (no journal). */
  async adjustDecisionDeadline(
    sessionId: string,
    decisionId: string,
    adjustment: DecisionDeadlineAdjustment,
  ): Promise<DecisionView> {
    const body: Record<string, unknown> = { mode: adjustment.mode };
    if (adjustment.mode === "extend" && adjustment.seconds !== undefined) {
      body.seconds = adjustment.seconds;
    }
    if (adjustment.requestId) body.requestId = adjustment.requestId;
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/decisions/${encodeURIComponent(decisionId)}/deadline`,
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      },
    );
    const answer = asRecord(await response.json());
    const row = decisionRowOf(answer.decision);
    if (!row) throw new KeelApiError(500, "倒计时调整没有返回 decision");
    return row;
  }

  async createSession(botId?: string): Promise<string> {
    const response = await this.request("/v1/sessions", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: botId ? JSON.stringify({ botId }) : "{}",
    });
    const body = (await response.json()) as { sessionId?: string; id?: string };
    const id = body.sessionId ?? body.id;
    if (!id) throw new KeelApiError(500, "服务端没有返回 sessionId");
    return id;
  }

  async deleteSession(sessionId: string): Promise<void> {
    await this.request(`/v1/sessions/${encodeURIComponent(sessionId)}`, { method: "DELETE" });
  }

  /** Work-navigation APIs already present in keel-work-ia (#234 data layer). */
  async listProjects(): Promise<WorkProject[]> {
    const response = await this.request("/v1/projects?limit=200");
    const body = asRecord(await response.json());
    return listOf(body.projects).map(parseWorkProject);
  }

  async getProjectDetail(projectId: string): Promise<ProjectDetail> {
    const response = await this.request(`/v1/projects/${encodeURIComponent(projectId)}`);
    return parseProjectDetail(await response.json());
  }

  async createProject(input: CreateProjectInput): Promise<WorkProject> {
    const response = await this.request("/v1/projects", {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(input),
    });
    return parseWorkProject(asRecord(await response.json()).project);
  }

  async addProjectMember(projectId: string, botId: string): Promise<void> {
    await this.request(`/v1/projects/${encodeURIComponent(projectId)}/members`, {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ botId }),
    });
  }

  async removeProjectMember(projectId: string, botId: string): Promise<void> {
    await this.request(`/v1/projects/${encodeURIComponent(projectId)}/members/${encodeURIComponent(botId)}`, { method: "DELETE" });
  }

  async listSessionPins(): Promise<PinSnapshot> {
    const response = await this.request("/v1/session-pins");
    return parsePinSnapshot(await response.json());
  }

  async pinSession(sessionId: string): Promise<void> {
    await this.request(`/v1/session-pins/${encodeURIComponent(sessionId)}`, { method: "PUT" });
  }

  async unpinSession(sessionId: string): Promise<void> {
    await this.request(`/v1/session-pins/${encodeURIComponent(sessionId)}`, { method: "DELETE" });
  }

  async reorderSessionPins(sessionIds: string[], sortVersion: number): Promise<PinSnapshot> {
    const response = await this.request("/v1/session-pins/order", {
      method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ sessionIds, sortVersion }),
    });
    return parsePinSnapshot(await response.json());
  }

  /** `POST /v1/sessions/{id}/freeze` and `/unfreeze`. Both answer the durable
   * freeze projection; a repeated state is `changed: false` and no event. */
  async freezeSession(sessionId: string, reason: string): Promise<SessionFreezeResult> {
    return this.writeSessionFreeze(sessionId, "freeze", reason);
  }

  async unfreezeSession(sessionId: string, reason: string): Promise<SessionFreezeResult> {
    return this.writeSessionFreeze(sessionId, "unfreeze", reason);
  }

  private async writeSessionFreeze(
    sessionId: string,
    action: "freeze" | "unfreeze",
    reason: string,
  ): Promise<SessionFreezeResult> {
    const response = await this.request(`/v1/sessions/${encodeURIComponent(sessionId)}/${action}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ reason }),
    });
    const body = asRecord(await response.json());
    return {
      ...freezeFieldsOf(body),
      ...(typeof body.sessionId === "string" ? { sessionId: body.sessionId } : {}),
      changed: body.changed === true,
    };
  }

  /** `GET /v1/sessions/{id}` — the pending card stack. The server projection is
   * the only queue truth: `frozen` comes from the server's seq-order derivation
   * and is never recomputed here. An unreadable card is dropped instead of
   * being half-rendered; a missing field stays missing. */
  async pendingInputs(sessionId: string): Promise<PendingInputsResponse> {
    const response = await this.request(`/v1/sessions/${encodeURIComponent(sessionId)}`);
    const body = asRecord(await response.json());
    const cards = Array.isArray(body.pendingInputs) ? body.pendingInputs : [];
    return {
      pendingInputs: cards.flatMap((raw): PendingInputCard[] => {
        const record = asRecord(raw);
        if (typeof record.requestId !== "string" || !record.requestId) return [];
        const delivery: Delivery = record.delivery === "guide" ? "guide" : "queue";
        return [
          {
            requestId: record.requestId,
            seq: typeof record.seq === "number" ? record.seq : 0,
            text: typeof record.text === "string" ? record.text : "",
            delivery,
            ...(Array.isArray(record.attachments) ? { attachments: record.attachments } : {}),
            ...(record.immediate === true ? { immediate: true } : {}),
            editing: record.editing === true,
            frozen: record.frozen === true,
            ...(typeof record.createdAt === "number" ? { createdAt: record.createdAt } : {}),
          },
        ];
      }),
      frozenRequestIds: Array.isArray(body.frozenRequestIds)
        ? body.frozenRequestIds.filter((id): id is string => typeof id === "string")
        : [],
      ...(typeof body.sessionId === "string" ? { sessionId: body.sessionId } : {}),
      ...(typeof body.runStatus === "string" ? { runStatus: body.runStatus } : {}),
      ...(isSessionAccessMode(body.accessMode) ? { accessMode: body.accessMode } : {}),
      ...freezeFieldsOf(body),
    };
  }

  /** `PATCH /v1/sessions/{id}/access-mode` (change
   * keel-composer-model-context-access, #745): the session's access mode is a
   * server fact; the answer echoes the persisted value and whether it changed. */
  async setSessionAccessMode(sessionId: string, accessMode: SessionAccessMode): Promise<SessionAccessModeResult> {
    const response = await this.request(`/v1/sessions/${encodeURIComponent(sessionId)}/access-mode`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ accessMode }),
    });
    const body = asRecord(await response.json());
    return {
      ...(typeof body.sessionId === "string" ? { sessionId: body.sessionId } : {}),
      accessMode: isSessionAccessMode(body.accessMode) ? body.accessMode : accessMode,
      changed: body.changed === true,
    };
  }

  /** `PATCH /v1/sessions/{id}/inputs/{requestId}`. The body omits every field
   * the caller did not set, so the server keeps the stored value (a text-only
   * edit must not clear attachments or delivery). */
  async editPendingInput(
    sessionId: string,
    requestId: string,
    patch: PendingInputPatch,
  ): Promise<PendingInputEditResponse> {
    const body: Record<string, unknown> = {};
    if (patch.text !== undefined) body.text = patch.text;
    if (patch.delivery !== undefined) body.delivery = patch.delivery;
    if (patch.attachments !== undefined) body.attachments = patch.attachments;
    if (patch.editing !== undefined) body.editing = patch.editing;
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/inputs/${encodeURIComponent(requestId)}`,
      {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      },
    );
    const raw = asRecord(await response.json());
    const card = pendingCardOf(raw.pendingInput);
    if (!card) throw new KeelApiError(500, "服务端没有返回编辑后的卡片");
    return { pendingInput: card };
  }

  /** `DELETE /v1/sessions/{id}/inputs/{requestId}` — the withdraw. */
  async withdrawPendingInput(sessionId: string, requestId: string): Promise<PendingInputWithdrawResponse> {
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/inputs/${encodeURIComponent(requestId)}`,
      { method: "DELETE" },
    );
    const raw = asRecord(await response.json());
    const cards = Array.isArray(raw.pendingInputs) ? raw.pendingInputs : [];
    return {
      pendingInputs: cards.flatMap((item): PendingInputCard[] => {
        const card = pendingCardOf(item);
        return card ? [card] : [];
      }),
      frozenRequestIds: Array.isArray(raw.frozenRequestIds)
        ? raw.frozenRequestIds.filter((id): id is string => typeof id === "string")
        : [],
      ...(pendingCardOf(raw.withdrawn) ? { withdrawn: pendingCardOf(raw.withdrawn)! } : {}),
    };
  }

  /** The member task cards linked to a captain session. A card is read as the
   * projection's own fields; `result`/`summary` do not exist on this wire, so a
   * missing one stays missing instead of becoming an invented sentence. */
  async teamTasks(sessionId: string, limit = 50, after?: string): Promise<TeamTasksView> {
    const query = new URLSearchParams({ limit: String(limit) });
    if (after) query.set("after", after);
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/team-tasks?${query.toString()}`,
    );
    const body = (await response.json()) as {
      tasks?: unknown[];
      nextCursor?: unknown;
      hasMore?: unknown;
    };
    const rows = Array.isArray(body.tasks) ? body.tasks : [];
    const tasks = rows.flatMap((row): TeamTaskView[] => {
      const record = asRecord(row);
      if (typeof record.taskId !== "string" || !record.taskId) return [];
      return [
        {
          taskId: record.taskId,
          parentTaskId: typeof record.parentTaskId === "string" ? record.parentTaskId : undefined,
          sessionId: typeof record.sessionId === "string" ? record.sessionId : "",
          title: typeof record.title === "string" ? record.title : "",
          status: typeof record.status === "string" ? record.status : "open",
          origin: typeof record.origin === "string" ? record.origin : undefined,
          createdAt: typeof record.createdAt === "string" ? record.createdAt : undefined,
          updatedAt: typeof record.updatedAt === "string" ? record.updatedAt : undefined,
          closedSeq: typeof record.closedSeq === "number" ? record.closedSeq : undefined,
        },
      ];
    });
    return {
      tasks,
      nextCursor: typeof body.nextCursor === "string" && body.nextCursor ? body.nextCursor : undefined,
      hasMore: body.hasMore === true,
    };
  }

  /** Load the last few events of a session for the list's summary/title. */
  async tail(sessionId: string, lastSeq: number, count = 6): Promise<WireEvent[]> {
    const after = Math.max(0, lastSeq - count);
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/events?after=${after}&limit=${count}`,
    );
    const body = (await response.json()) as { events?: unknown[] };
    return (body.events ?? []).map((row) => {
      const event = row as { seq?: number; kind?: string; payload?: unknown };
      return {
        seq: Number(event.seq ?? 0),
        kind: String(event.kind ?? "message"),
        payload: event.payload,
      };
    });
  }

  // ---- per session ------------------------------------------------------

  source(sessionId: string): HttpEventSource {
    return new HttpEventSource(this, sessionId);
  }

  commands(sessionId: string): HttpCommands {
    return new HttpCommands(this, sessionId);
  }

  /** `GET /v1/sessions/{id}/decisions/stream` — the product-layer decision
   * push (change keel-decision-live-client). A fresh connection starts with a
   * `decisions.snapshot` replacement frame; later named `decision.*` frames
   * carry an `epoch:seq` id cursor. This is a fetch stream (not `EventSource`)
   * because the session bearer must ride the injected transport, exactly like
   * the kernel and storage streams.
   *
   * Failure policy: 401/403 stops (permission); 404/405/501 stops
   * (unsupported route on an older deployment); 503 (the 8-subscriber budget or
   * a closed broker) drains the body, reports `unavailable` and retries with
   * `Retry-After` (or the stream's own `retry:` hint); any other failure or a
   * normal close retries with the same bounded backoff. A half-open socket is
   * detected by an idle watchdog: no frame — not even the server's heartbeat —
   * inside `idleMs` reports non-live, aborts the connection and reconnects. The
   * store keeps its journal poll while this stream is not `live`, so none of
   * these paths can drop an approval. */
  decisionStream(
    sessionId: string,
    handlers: DecisionStreamHandlers,
    options: { idleMs?: number } = {},
  ): () => void {
    const idleMs = options.idleMs ?? DECISION_STREAM_IDLE_MS;
    let stopped = false;
    let scheduled = false;
    let attempt = 0;
    /** The last SSE `id:` verbatim. A snapshot clears it: state is never a
     * cursor step, so the next reconnect asks for fresh replacement state. */
    let cursor: string | null = null;
    /** The server's `retry:` hint (ms), honored on every reconnect (capped). */
    let retryHintMs: number | undefined;
    let controller: AbortController | null = null;
    let retryTimer: number | undefined;
    let idleTimer: number | undefined;

    const clearIdle = () => {
      if (idleTimer !== undefined) clearTimeout(idleTimer);
      idleTimer = undefined;
    };

    const armIdle = () => {
      if (stopped) return;
      clearIdle();
      idleTimer = setTimeout(() => {
        idleTimer = undefined;
        if (stopped) return;
        // No frame inside the window: the socket is half-open (a bounded
        // proxy, a suspended machine). Report non-live FIRST so the store
        // re-arms Poll B, then abort and reconnect for a replacement snapshot.
        handlers.onState("reconnecting", { reason: "failed" });
        controller?.abort();
        schedule();
      }, idleMs) as unknown as number;
    };

    const halt = (reason: "permission" | "unsupported", status: number) => {
      stopped = true;
      controller?.abort();
      clearIdle();
      if (retryTimer !== undefined) clearTimeout(retryTimer);
      retryTimer = undefined;
      handlers.onState("unavailable", { reason, status });
    };

    const schedule = (delayMs?: number) => {
      if (stopped || scheduled) return;
      const hinted = retryHintMs !== undefined ? Math.max(1000, retryHintMs) : undefined;
      const delay = Math.min(
        DECISION_STREAM_RECONNECT_CAP_MS,
        delayMs ?? hinted ?? Math.min(8000, 400 * Math.pow(1.7, attempt)),
      );
      attempt += 1;
      scheduled = true;
      handlers.onState("reconnecting");
      retryTimer = setTimeout(() => {
        retryTimer = undefined;
        scheduled = false;
        void connect();
      }, delay) as unknown as number;
    };

    const connect = async () => {
      if (stopped) return;
      controller = new AbortController();
      const headers: Record<string, string> = { Accept: "text/event-stream" };
      if (cursor) headers["Last-Event-ID"] = cursor;
      handlers.onState(attempt === 0 ? "connecting" : "reconnecting");
      try {
        const response = await this.transport()(
          this.url(`/v1/sessions/${encodeURIComponent(sessionId)}/decisions/stream`),
          { headers, signal: controller.signal },
        );
        if (!response.ok) {
          if (response.status === 401 || response.status === 403) {
            halt("permission", response.status);
            return;
          }
          if (response.status === 404 || response.status === 405 || response.status === 501) {
            halt("unsupported", response.status);
            return;
          }
          if (response.status === 503) {
            // Drain the refusal: an unread body keeps the connection (and the
            // server's failed-subscriber slot) alive in the browser.
            try {
              await response.body?.cancel();
            } catch {
              /* already gone */
            }
            const seconds = parseRetryAfter(response.headers.get("Retry-After"));
            const hinted = seconds !== undefined ? seconds * 1000 : retryHintMs ?? 5000;
            handlers.onState("unavailable", { reason: "saturated", status: 503 });
            schedule(Math.min(DECISION_STREAM_RECONNECT_CAP_MS, Math.max(1000, hinted)));
            return;
          }
          schedule();
          return;
        }
        if (!response.body) {
          schedule();
          return;
        }
        // A healthy connection still owes a frame (the snapshot) promptly; a
        // proxy that accepts and never answers must not keep `live` forever.
        armIdle();
        let live = false;
        const markLive = () => {
          if (live) return;
          live = true;
          attempt = 0;
          handlers.onState("live");
        };
        await this.pumpDecisionStream(
          response.body,
          (id, name, data) => {
            if (stopped) return;
            if (name === "decisions.snapshot") {
              const snapshot = this.decisionSnapshotFrame(data);
              if (!snapshot) return;
              cursor = null;
              markLive();
              handlers.onSnapshot(snapshot);
              return;
            }
            if (!name.startsWith("decision.")) return;
            const frame = this.decisionEventFrame(id, name.slice("decision.".length), data);
            if (!frame) return;
            if (id) cursor = id;
            markLive();
            handlers.onEvent(frame);
          },
          // Any frame counts as life: a heartbeat comment is exactly what
          // keeps a long-idle stream from being mistaken for a dead socket.
          armIdle,
          (ms) => {
            retryHintMs = ms;
          },
        );
        clearIdle();
        if (stopped) return;
        // A normal end (a drain, a proxy closing): resume from the last cursor;
        // an unknown/evicted cursor is answered with a fresh snapshot.
        schedule();
      } catch {
        clearIdle();
        if (stopped) return;
        schedule();
      }
    };

    void connect();
    return () => {
      if (stopped) return;
      stopped = true;
      controller?.abort();
      clearIdle();
      if (retryTimer !== undefined) clearTimeout(retryTimer);
      retryTimer = undefined;
      handlers.onState("closed", { reason: "stopped" });
    };
  }

  /** Reads the decision stream's frames. `onActivity` runs for every frame —
   * including a comment heartbeat and the `retry:` hint — so the idle watchdog
   * follows the server's own liveness signal. Only named events are delivered. */
  private async pumpDecisionStream(
    body: ReadableStream<Uint8Array>,
    onFrame: (id: string, name: string, data: string) => void,
    onActivity: () => void,
    onRetry: (retryMs: number) => void,
  ): Promise<void> {
    const reader = body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        buffer = buffer.replace(/\r\n/g, "\n");
        let boundary = buffer.indexOf("\n\n");
        while (boundary >= 0) {
          const frame = buffer.slice(0, boundary);
          buffer = buffer.slice(boundary + 2);
          onActivity();
          this.decisionSseFrame(frame, onFrame, onRetry);
          boundary = buffer.indexOf("\n\n");
        }
      }
      if (buffer.trim()) {
        onActivity();
        this.decisionSseFrame(buffer, onFrame, onRetry);
      }
    } finally {
      try {
        reader.releaseLock();
      } catch {
        /* already released */
      }
    }
  }

  private decisionSseFrame(
    text: string,
    onFrame: (id: string, name: string, data: string) => void,
    onRetry: (retryMs: number) => void,
  ) {
    let id = "";
    let name = "";
    let retry: number | undefined;
    const data: string[] = [];
    for (const line of text.split("\n")) {
      if (!line || line.startsWith(":")) continue;
      const colon = line.indexOf(":");
      const field = colon >= 0 ? line.slice(0, colon) : line;
      const value = colon >= 0 ? line.slice(colon + 1).replace(/^ /, "") : "";
      if (field === "id") id = value;
      else if (field === "event") name = value;
      else if (field === "data") data.push(value);
      else if (field === "retry") {
        const ms = Number(value);
        if (Number.isFinite(ms) && ms > 0) retry = ms;
      }
    }
    if (retry !== undefined) onRetry(retry);
    if (!name || data.length === 0) return;
    onFrame(id, name, data.join("\n"));
  }

  private decisionSnapshotFrame(raw: string): DecisionStreamSnapshot | null {
    let parsed: unknown;
    try {
      parsed = JSON.parse(raw);
    } catch {
      return null;
    }
    const body = asRecord(parsed);
    return {
      epoch: typeof body.epoch === "string" ? body.epoch : "",
      decisions: listOf(body.decisions).flatMap((item) => {
        const row = decisionRowOf(item);
        return row ? [row] : [];
      }),
    };
  }

  private decisionEventFrame(id: string, type: string, raw: string): DecisionStreamFrame | null {
    let parsed: unknown;
    try {
      parsed = JSON.parse(raw);
    } catch {
      return null;
    }
    const body = asRecord(parsed);
    // The embedded decision is the complete render view (and carries the
    // per-decision journal seq). The top-level fields are the same facts for a
    // compatible writer that omits it.
    const embedded = body.decision && typeof body.decision === "object" ? body.decision : body;
    const decision = decisionRowOf(embedded);
    if (!decision) return null;
    // The frame's own name is the transition fact. `question_answered` is the
    // per-question lock: the decision stays open, so the status alone cannot
    // tell it from a plain refresh. The top-level `answer` names the locked
    // question when the embedded decision does not already carry it.
    const answer = body.answer && typeof body.answer === "object" ? asRecord(body.answer) : undefined;
    const topLocked = answer && typeof answer.questionId === "string" ? answer.questionId : undefined;
    const viewAnswer = typeof decision.answer === "object" ? decision.answer : undefined;
    const lockedQuestionId = topLocked ?? viewAnswer?.questionId;
    // A named-epoch cursor is `<epoch>:<seq>`; a legacy numeric id has no
    // epoch. Both are passed through, but only the named form resumes a ring.
    const epoch = id.includes(":") ? id.slice(0, id.lastIndexOf(":")) : null;
    return {
      cursor: id || null,
      epoch,
      type,
      decision: {
        ...decision,
        transition: type,
        ...(lockedQuestionId !== undefined ? { lockedQuestionId } : {}),
      },
    };
  }

  // ---- chat commands (change keel-plugin-commands) -----------------------

  /** `GET /v1/sessions/{id}/commands?target=…` — the session's command catalog.
   * `target` is the surface the caller renders; the server marks a command
   * that do not support it unavailable (with a reason), never hides it. */
  async commandCatalog(sessionId: string, target: CommandTarget): Promise<CommandCatalogView> {
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/commands?target=${encodeURIComponent(target)}`,
    );
    return parseCommandCatalog(await response.json());
  }

  /** `POST /v1/sessions/{id}/commands/{name}` — one durable invocation. A
   * destructive command answers 202 with its decision; the same requestId is
   * replayed after the answer. */
  async executeCommand(
    sessionId: string,
    name: string,
    args: Record<string, unknown>,
    requestId: string,
  ): Promise<CommandExecutionView> {
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/commands/${encodeURIComponent(name)}`,
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ args, requestId }),
      },
    );
    const body = asRecord(await response.json());
    return {
      requestId: typeof body.requestId === "string" ? body.requestId : requestId,
      command: typeof body.command === "string" ? body.command : name,
      source: typeof body.source === "string" ? body.source : "",
      status: typeof body.status === "string" ? body.status : response.status === 202 ? "pending_decision" : "ok",
      data: body.data,
      ...(typeof body.eventSeq === "number" ? { eventSeq: body.eventSeq } : {}),
      ...(typeof body.durationMs === "number" ? { durationMs: body.durationMs } : {}),
      ...(body.truncated === true ? { truncated: true } : {}),
      ...(typeof body.decisionId === "string" && body.decisionId ? { decisionId: body.decisionId } : {}),
      ...(body.pending === true ? { pending: true } : {}),
      ...(typeof body.timeoutMs === "number" ? { timeoutMs: body.timeoutMs } : {}),
      ...(typeof body.errorCode === "string" && body.errorCode ? { errorCode: body.errorCode } : {}),
      ...(typeof body.error === "string" && body.error ? { error: body.error } : {}),
    };
  }

  // ---- settings (change keel-model-settings) ----------------------------

  /** `GET /v1/settings/models` — the effective models document. */
  async modelsSettings(): Promise<ModelsSettingsView> {
    const response = await this.request("/v1/settings/models");
    const body = asRecord(await response.json());
    return {
      revision: numberOr(body.revision, 0),
      source: body.source === "stored" ? "stored" : "deployment",
      document: asRecord(body.document),
      issues: issueList(body.issues),
    };
  }

  /** `PUT /v1/settings/models` — validate + store + hot-reload in one write.
   * 400 carries field issues, 409 the revision that won. */
  async saveModelsSettings(
    document: Record<string, unknown>,
    expectedRevision?: number,
  ): Promise<ModelsSettingsSaved> {
    const payload: Record<string, unknown> = { ...document };
    if (expectedRevision !== undefined) payload.expectedRevision = expectedRevision;
    const response = await this.request("/v1/settings/models", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    const body = asRecord(await response.json());
    const selectionRow = asRecord(body.selection);
    return {
      revision: numberOr(body.revision, expectedRevision ?? 0),
      source: typeof body.source === "string" ? body.source : "stored",
      selection:
        typeof selectionRow.modelId === "string" && selectionRow.modelId
          ? {
              providerId: typeof selectionRow.providerId === "string" ? selectionRow.providerId : undefined,
              modelId: selectionRow.modelId,
              reasoningLevel:
                typeof selectionRow.reasoningLevel === "string" ? selectionRow.reasoningLevel : undefined,
            }
          : undefined,
      providersExecutable:
        typeof body.providersExecutable === "number" ? body.providersExecutable : undefined,
      modelsSelectable: typeof body.modelsSelectable === "number" ? body.modelsSelectable : undefined,
    };
  }

  /** `DELETE /v1/settings/models` — clear the override, back to the
   * deployment document. */
  async resetModelsSettings(expectedRevision?: number): Promise<ModelsSettingsReset> {
    const query =
      expectedRevision !== undefined ? `?expectedRevision=${encodeURIComponent(String(expectedRevision))}` : "";
    const response = await this.request(`/v1/settings/models${query}`, { method: "DELETE" });
    const body = asRecord(await response.json());
    return { revision: numberOr(body.revision, 0), source: "deployment" };
  }

  // ---- self-update (Settings → About → 更新) ------------------------------

  /** `GET /v1/settings/update` — the local install's current update snapshot. */
  async updateStatus(): Promise<UpdateStatus> {
    const response = await this.request("/v1/settings/update");
    return parseUpdateStatus(await response.json());
  }

  /** `POST /v1/settings/update/check` — discover the latest release. */
  async checkUpdate(): Promise<UpdateStatus> {
    const response = await this.request("/v1/settings/update/check", { method: "POST" });
    return parseUpdateStatus(await response.json());
  }

  /** `POST /v1/settings/update/apply` — download, verify, replace and request
   * a relaunch. The request may drop when the host exits to restart; a client
   * should still read the last progress snapshot. */
  async applyUpdate(): Promise<UpdateStatus> {
    const response = await this.request("/v1/settings/update/apply", { method: "POST" });
    return parseUpdateStatus(await response.json());
  }

  /** `PUT /v1/settings/update/settings` — persist the mirror/manifest/channel. */
  async saveUpdateSettings(settings: { mirrorUrl?: string; manifestUrl?: string; channel?: "stable" | "alpha" }): Promise<UpdateStatus> {
    const response = await this.request("/v1/settings/update/settings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(settings),
    });
    return parseUpdateStatus(await response.json());
  }

  /** `POST /v1/sessions/{id}/retry {turnId}` — the server re-asks the input the
   * turn answered; the ledger only grows. Deliberately not idempotent: the
   * same turn retried twice is two intentional attempts. */
  async retryTurn(sessionId: string, turnId: string): Promise<RetryResult> {
    const response = await this.request(`/v1/sessions/${encodeURIComponent(sessionId)}/retry`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ turnId }),
    });
    const body = asRecord(await response.json());
    const queue = parseQueueFacts(body);
    return {
      created: body.created === true,
      seq: numberOr(body.seq, 0),
      requestId: typeof body.requestId === "string" ? body.requestId : "",
      ...(queue ? { queue } : {}),
    };
  }

  /** `GET /v1/providers` — the resolved settings view (visible providers). */
  async providers(): Promise<ProvidersResponse> {
    const response = await this.request("/v1/providers");
    const body = asRecord(await response.json());
    return {
      providers: Array.isArray(body.providers) ? (body.providers as ProvidersResponse["providers"]) : [],
      issues: issueList(body.issues),
    };
  }

  /** `GET /v1/models` — the flat selectable list a picker consumes. */
  async models(): Promise<ModelsResponse> {
    const response = await this.request("/v1/models");
    const body = asRecord(await response.json());
    const enforcement = asRecord(body.enforcement);
    return {
      models: Array.isArray(body.models) ? (body.models as ModelsResponse["models"]) : [],
      issues: issueList(body.issues),
      enforcement: {
        toolCall: enforcement.toolCall === true,
        media: enforcement.media === true,
      },
    };
  }

  /** `GET /v1/media/capabilities` — what this deployment's media gateway can
   * actually do. A 503 means the gateway itself is not configured: an ordinary
   * operator state the page renders as「未配置」, so it is folded into the view
   * instead of thrown. */
  async mediaCapabilities(): Promise<MediaCapabilitiesView> {
    let response: Response;
    try {
      response = await this.request("/v1/media/capabilities");
    } catch (error) {
      if (error instanceof KeelApiError && error.status === 503) {
        return { configured: false, capabilities: [], env: [] };
      }
      throw error;
    }
    return mediaCapabilitiesOf(asRecord(await response.json()));
  }

  /** `GET /v1/realtime/status` — the voice bridge's preflight report. 503 is
   * the bridge's own "not configured" answer, never a page error. */
  async realtimeStatus(): Promise<RealtimeStatusView> {
    let response: Response;
    try {
      response = await this.request("/v1/realtime/status");
    } catch (error) {
      if (error instanceof KeelApiError && error.status === 503) {
        return { configured: false, models: [] };
      }
      throw error;
    }
    return realtimeStatusOf(asRecord(await response.json()));
  }

  /** `POST /v1/providers/{id}/test` — the measured probe. A provider that ran
   * and failed answers 200 with `ok: false`, so this resolves either way; a
   * 404/501 rejects. The body never carries a credential: only the measured
   * state and the live model ids. */
  async testProvider(providerId: string): Promise<ProviderProbeView> {
    const response = await this.request(`/v1/providers/${encodeURIComponent(providerId)}/test`, {
      method: "POST",
    });
    return providerProbeOf(asRecord(await response.json()));
  }

  /** `GET /v1/models/catalog` — match model ids against the models.csv
   *  catalog (read-only, `model.read`). The wire body is normalized here so a
   *  missing field never turns into a fabricated fact. */
  async lookupModelCatalog(
    modelIds: readonly string[],
    options?: { providerId?: string; kind?: string },
  ): Promise<ModelCatalogResponse> {
    const query = new URLSearchParams();
    for (const modelId of modelIds) query.append("modelId", modelId);
    if (options?.providerId) query.set("providerId", options.providerId);
    if (options?.kind) query.set("kind", options.kind);
    const response = await this.request(`/v1/models/catalog?${query.toString()}`);
    const body = asRecord(await response.json());
    const rows = Array.isArray(body.results) ? body.results : [];
    return {
      query: typeof body.query === "string" ? body.query : modelIds[0] ?? "",
      results: rows.map((raw) => modelCatalogResultOf(asRecord(raw))),
    };
  }

  /** `GET /v1/models/catalog/status` — the catalog source and refresh state. */
  async modelCatalogStatus(): Promise<ModelCatalogStatusView> {
    const response = await this.request("/v1/models/catalog/status");
    const body = asRecord(await response.json());
    return {
      source: typeof body.source === "string" ? body.source : "embedded",
      release: typeof body.release === "string" ? body.release : undefined,
      commit: typeof body.commit === "string" ? body.commit : undefined,
      sha256: typeof body.sha256 === "string" ? body.sha256 : undefined,
      rows: numberOr(body.rows, 0),
      columns: numberOr(body.columns, 0),
      providers: numberOr(body.providers, 0),
      embeddedSha256: typeof body.embeddedSha256 === "string" ? body.embeddedSha256 : undefined,
      lastAttemptAt: typeof body.lastAttemptAt === "string" ? body.lastAttemptAt : undefined,
      lastSuccessAt: typeof body.lastSuccessAt === "string" ? body.lastSuccessAt : undefined,
      lastError: typeof body.lastError === "string" ? body.lastError : undefined,
      refreshInterval: typeof body.refreshInterval === "string" ? body.refreshInterval : undefined,
    };
  }

  /** `GET /v1/settings/secrets` — names, masked previews and times, never
   * values. A row without a preview (one that predates the column) keeps `""`. */
  async secrets(): Promise<SecretsView> {
    const response = await this.request("/v1/settings/secrets");
    const body = asRecord(await response.json());
    const rows = Array.isArray(body.secrets) ? body.secrets : [];
    return {
      secrets: rows.map((row) => {
        const item = asRecord(row);
        return {
          name: String(item.name ?? ""),
          preview: typeof item.preview === "string" && item.preview ? item.preview : undefined,
          createdAt: item.createdAt ? String(item.createdAt) : undefined,
          updatedAt: item.updatedAt ? String(item.updatedAt) : undefined,
        };
      }),
      available: body.available !== false,
      reason: typeof body.reason === "string" && body.reason ? body.reason : undefined,
    };
  }

  /** `PUT /v1/settings/providers/{id}/credential` — the direct-entry path:
   * write the value once, keep the reference. The value is never read back. */
  async saveProviderCredential(providerId: string, value: string): Promise<ProviderCredentialSaved> {
    const response = await this.request(
      `/v1/settings/providers/${encodeURIComponent(providerId)}/credential`,
      {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ value }),
      },
    );
    const body = asRecord(await response.json());
    return {
      providerId: String(body.providerId ?? providerId),
      secretName: String(body.secretName ?? ""),
      secretRef: String(body.secretRef ?? ""),
      preview: String(body.preview ?? ""),
      updatedAt: body.updatedAt ? String(body.updatedAt) : undefined,
    };
  }

  /** `PUT /v1/settings/secrets/{name}` — write or overwrite a secret. The
   * value is sent once and never read back. */
  async putSecret(name: string, value: string): Promise<SecretSaved> {
    const response = await this.request(`/v1/settings/secrets/${encodeURIComponent(name)}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ value }),
    });
    const body = asRecord(await response.json());
    return { name: String(body.name ?? name), updatedAt: body.updatedAt ? String(body.updatedAt) : undefined };
  }

  /** `DELETE /v1/settings/secrets/{name}`. */
  async deleteSecret(name: string): Promise<void> {
    await this.request(`/v1/settings/secrets/${encodeURIComponent(name)}`, { method: "DELETE" });
  }

  // ---- storage topology (change keel-storage-mounts, Slice 7 UI) -----------

  /** `GET /v1/storage/engines` — the compiled-in engine descriptors. */
  async storageEngines(): Promise<StorageEnginesView> {
    const response = await this.request("/v1/storage/engines");
    return parseStorageEngines(await response.json());
  }

  /** `GET /v1/storage/mounts` — the redacted mount list, the core mount name
   * and the global binding revision. */
  async storageMounts(): Promise<StorageMountsView> {
    const response = await this.request("/v1/storage/mounts");
    return parseStorageMounts(await response.json());
  }

  /** `GET /v1/storage/mounts/{name}` — last known state; a fresh check is the
   * probe route. */
  async storageMount(name: string): Promise<StorageMountView> {
    const response = await this.request(`/v1/storage/mounts/${encodeURIComponent(name)}`);
    return parseStorageMount(await response.json());
  }

  /** `POST /v1/storage/mounts/{name}/probe` — a read-only check. A failed probe
   * is a 503 whose body still describes the mount, so the answer is re-read
   * through GET (the projection the process recorded) and returned with the
   * failure text instead of throwing the mount away. */
  async storageProbeMount(name: string): Promise<StorageProbeView> {
    try {
      const response = await this.request(`/v1/storage/mounts/${encodeURIComponent(name)}/probe`, {
        method: "POST",
      });
      return parseStorageProbe(await response.json());
    } catch (error) {
      if (!(error instanceof KeelApiError) || error.code !== "storage_probe_failed") throw error;
      const mount = await this.storageMount(name);
      return { mount, error: error.message, code: error.code };
    }
  }

  /** `GET /v1/storage/bindings` — the persisted matrix and its global revision. */
  async storageBindings(): Promise<StorageBindingsView> {
    const response = await this.request("/v1/storage/bindings");
    return parseStorageBindings(await response.json());
  }

  /** `PUT /v1/storage/bindings` — compare-and-swap on the global revision.
   * `restartRequired` is always true in a committed answer. */
  async saveStorageBindings(request: StorageBindingsWriteRequest): Promise<StorageBindingsWriteView> {
    const response = await this.request("/v1/storage/bindings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(request),
    });
    return parseStorageBindingsWrite(await response.json());
  }

  /** `GET /v1/storage/events` — the topology's SSE tail. A fetch stream (not
   * `EventSource`) because the session bearer must be attached, and only the
   * injected transport can set it; this is the same reason the session and
   * board streams read through `transport()`.
   *
   * Frames: `event: snapshot` (mounts + bindings, so a reconnect renders at
   * once), `event: storage` (one change fact — the page re-reads the
   * projections), `: ping` (a comment the parser skips).
   *
   * Failure policy: 401/403 and an unwired deployment
   * (`storage_events_unavailable`) are `offline` at once — retrying cannot
   * help, and the page polls. Any other non-2xx, a missing body or a stream
   * that ends is transient: a bounded backoff retries up to
   * `STORAGE_STREAM_MAX_RETRIES`; after that the stream reports `offline`
   * (`failed`) so the page keeps the poll. The returned function stops it. */
  storageStream(handlers: StorageStreamHandlers): () => void {
    let stopped = false;
    let attempt = 0;
    /** Set once a frame proves the stream healthy: a later close is a *fresh*
     * stream (the backoff resets), while a 200 that never sends a frame keeps
     * climbing the ladder (a proxy that accepts and hangs up must not become
     * a 1s reconnect loop). */
    let healthy = false;
    let controller: AbortController | null = null;
    let retryTimer: number | undefined;

    const stop = (reason: StorageStreamOfflineReason, state: StorageStreamState = "offline") => {
      stopped = true;
      controller?.abort();
      if (retryTimer !== undefined) clearTimeout(retryTimer);
      handlers.onState?.(state, attempt, reason);
      return reason;
    };

    const schedule = () => {
      if (stopped) return;
      if (attempt >= STORAGE_STREAM_MAX_RETRIES) {
        stop("failed");
        return;
      }
      const delay = storageStreamRetryDelayMs(attempt);
      attempt += 1;
      handlers.onState?.("reconnecting", attempt);
      retryTimer = setTimeout(connect, delay) as unknown as number;
    };

    const connect = async () => {
      if (stopped) return;
      controller = new AbortController();
      handlers.onState?.(attempt === 0 ? "connecting" : "reconnecting", attempt);
      try {
        const response = await this.transport()(this.url("/v1/storage/events"), {
          headers: { Accept: "text/event-stream" },
          signal: controller.signal,
        });
        if (!response.ok) {
          if (response.status === 401 || response.status === 403) {
            stop("permission");
            return;
          }
          // An unwired deployment: the code, not the bare 503, is the signal.
          if (response.status === 503) {
            const failure = await readErrorBody(response);
            if (failure.code === "storage_events_unavailable") {
              stop("unsupported");
              return;
            }
            schedule();
            return;
          }
          schedule();
          return;
        }
        if (!response.body) {
          schedule();
          return;
        }
        handlers.onState?.("live", 0);
        await this.pumpStorage(response.body, handlers, () => {
          // The first frame of this connection: it is a real stream.
          if (!healthy) {
            healthy = true;
            attempt = 0;
          }
        });
        if (stopped) return;
        // A normal end (a proxy closing, a drain): open a new stream. The server
        // regenerates the snapshot frame, so nothing is lost.
        schedule();
      } catch {
        if (stopped) return;
        schedule();
      }
    };

    void connect();
    return () => {
      stop("stopped", "offline");
    };
  }

  /** Reads the storage stream's frames. Frames split on blank lines; a comment
   * line (`: ping`) is a heartbeat the caller never sees. Only the two named
   * events are delivered, so an unknown `event:` name cannot look like a fact. */
  private async pumpStorage(
    body: ReadableStream<Uint8Array>,
    handlers: StorageStreamHandlers,
    onFrame: () => void,
  ): Promise<void> {
    const reader = body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        buffer = buffer.replace(/\r\n/g, "\n");
        let boundary = buffer.indexOf("\n\n");
        while (boundary >= 0) {
          const frame = buffer.slice(0, boundary);
          buffer = buffer.slice(boundary + 2);
          onFrame();
          this.storageFrame(frame, handlers);
          boundary = buffer.indexOf("\n\n");
        }
      }
      // A final frame without its blank line (a proxy cut the stream).
      if (buffer.trim()) {
        onFrame();
        this.storageFrame(buffer, handlers);
      }
    } finally {
      try {
        reader.releaseLock();
      } catch {
        /* already released */
      }
    }
  }

  private storageFrame(text: string, handlers: StorageStreamHandlers) {
    let name = "";
    const data: string[] = [];
    for (const line of text.split("\n")) {
      if (!line || line.startsWith(":")) continue;
      const colon = line.indexOf(":");
      const field = colon >= 0 ? line.slice(0, colon) : line;
      const value = colon >= 0 ? line.slice(colon + 1).replace(/^ /, "") : "";
      if (field === "event") name = value;
      else if (field === "data") data.push(value);
    }
    if (name === "" || data.length === 0) return;
    const raw = data.join("\n");
    let parsed: unknown;
    try {
      parsed = JSON.parse(raw);
    } catch {
      // A truncated body is dropped: the next event (or the page's poll)
      // re-reads, and a half-parsed fact must not draw a wrong row.
      return;
    }
    if (name === "snapshot") {
      const snapshot = parseStorageEventSnapshot(parsed);
      if (snapshot) handlers.onSnapshot?.(snapshot);
      return;
    }
    if (name === "storage") handlers.onEvent?.(parseStorageEvent(parsed));
  }

  // ---- skill library (change keel-harness-v2, W7 skills) ------------------

  /** `GET /v1/sessions/{id}/checkpoint-policy` — the tenant policy narrowed by
   * the session override (revision/source/narrowed included). */
  async checkpointPolicy(sessionId: string): Promise<CheckpointPolicyView> {
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/checkpoint-policy`,
    );
    return parseCheckpointPolicyView(await response.json());
  }

  /** `PUT /v1/sessions/{id}/checkpoint-policy` — store a narrowing override
   * (omitted fields inherit; `{}` clears it) and answer the effective policy. */
  async saveCheckpointPolicy(sessionId: string, update: CheckpointPolicyUpdate): Promise<CheckpointPolicyView> {
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/checkpoint-policy`,
      {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(update),
      },
    );
    return parseCheckpointPolicyView(await response.json());
  }

  /** `GET /v1/settings/skills` — installed skills, sources and the update /
   * conflict state. `check` reads each source (the server's default); false
   * skips it for a fast local read. */
  async skillsSettings(check = true): Promise<SkillsSettingsView> {
    const response = await this.request(`/v1/settings/skills${check ? "" : "?check=0"}`);
    const body = asRecord(await response.json());
    const limits: Record<string, number> = {};
    for (const [key, value] of Object.entries(asRecord(body.limits))) {
      limits[key] = numberOr(value, 0);
    }
    const policyRow = asRecord(body.policy);
    return {
      revision: numberOr(body.revision, 0),
      root: asText(body.root) || undefined,
      checked: body.checked === true,
      skills: listOf(body.skills).map(parseSkillRecord),
      sources: listOf(body.sources).map(parseSkillSource),
      limits,
      policy: {
        trustValues: listOf(policyRow.trustValues).map((item) => asText(item)).filter((item) => item),
        sourceKinds: listOf(policyRow.sourceKinds).map((item) => asText(item)).filter((item) => item),
        maxFiles: typeof policyRow.maxFiles === "number" ? policyRow.maxFiles : undefined,
        maxBytes: typeof policyRow.maxBytes === "number" ? policyRow.maxBytes : undefined,
        maxFileBytes: typeof policyRow.maxFileBytes === "number" ? policyRow.maxFileBytes : undefined,
        scriptExecution: asText(policyRow.scriptExecution) || undefined,
      },
    };
  }

  /** `GET /v1/settings/skills/{name}` — one skill with its body and manifest. */
  async showSkill(name: string): Promise<SkillDetailView> {
    const response = await this.request(`/v1/settings/skills/${encodeURIComponent(name)}`);
    const body = asRecord(await response.json());
    const record = parseSkillRecord(body);
    return {
      ...record,
      body: asText(body.body),
      files: listOf(body.files).map((item) => {
        const file = asRecord(item);
        return {
          path: asText(file.path),
          size: numberOr(file.size, 0),
          hash: asText(file.hash) || undefined,
          mode: typeof file.mode === "number" ? file.mode : undefined,
        };
      }),
    };
  }

  /** `POST /v1/settings/skills` — install a bundle or the convenience
   * description/body form. The server returns the versioned record. */
  async installSkill(request: SkillInstallRequest): Promise<SkillRecordView> {
    const response = await this.request("/v1/settings/skills", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(request),
    });
    return parseSkillRecord(await response.json());
  }

  /** `POST /v1/settings/skills/{name}/update` — advance to the recorded
   * source's current bundle. A pinned skill answers 409 with code "pinned". */
  async updateSkill(name: string, request: SkillUpdateRequest = {}): Promise<SkillUpdateResult> {
    const response = await this.request(`/v1/settings/skills/${encodeURIComponent(name)}/update`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(request),
    });
    const body = asRecord(await response.json());
    return {
      status: asText(body.status) || "updated",
      record: body.record ? parseSkillRecord(body.record) : undefined,
      previousHash: asText(body.previousHash) || undefined,
      availableHash: asText(body.availableHash) || undefined,
      pinnedHash: asText(body.pinnedHash) || undefined,
      updateAvailable: body.updateAvailable === true,
    };
  }

  /** `POST /v1/settings/skills/{name}/pin` — activate and hold a version. */
  async pinSkill(name: string, hash?: string): Promise<SkillRecordView> {
    const response = await this.request(`/v1/settings/skills/${encodeURIComponent(name)}/pin`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(hash ? { hash } : {}),
    });
    return parseSkillRecord(await response.json());
  }

  /** `POST /v1/settings/skills/{name}/unpin` — release the hold. */
  async unpinSkill(name: string): Promise<SkillRecordView> {
    const response = await this.request(`/v1/settings/skills/${encodeURIComponent(name)}/unpin`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
    });
    return parseSkillRecord(await response.json());
  }

  /** `DELETE /v1/settings/skills/{name}`. */
  async removeSkill(name: string): Promise<void> {
    await this.request(`/v1/settings/skills/${encodeURIComponent(name)}`, { method: "DELETE" });
  }

  /** `POST /v1/settings/skills/sources` — subscribe a local source. */
  async subscribeSkillSource(source: {
    id: string;
    kind?: string;
    url: string;
    trust?: string;
  }): Promise<SkillSourceView> {
    const response = await this.request("/v1/settings/skills/sources", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(source),
    });
    return parseSkillSource(await response.json());
  }

  /** `DELETE /v1/settings/skills/sources/{id}`. */
  async unsubscribeSkillSource(id: string): Promise<void> {
    await this.request(`/v1/settings/skills/sources/${encodeURIComponent(id)}`, { method: "DELETE" });
  }

  /** `GET /v1/sessions/{id}/files` — the `$` file group's source and the task
   * panel's manifest read. A path-cursor page: `cursor` is the previous page's
   * `nextCursor`. Optional in the Client seam; the live transport always serves
   * it. */
  async sessionFiles(sessionId: string, query: SessionFilesQuery = {}): Promise<SessionFilesView> {
    const params = new URLSearchParams();
    if (query.limit !== undefined) params.set("limit", String(query.limit));
    if (query.cursor) params.set("cursor", query.cursor);
    const suffix = params.toString();
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/files${suffix ? `?${suffix}` : ""}`,
    );
    const body = asRecord(await response.json());
    return {
      files: listOf(body.files).map((item) => {
        const file = asRecord(item);
        return {
          path: asText(file.path),
          hash: asText(file.hash) || undefined,
          size: numberOr(file.size, 0),
          updatedSeq: numberOr(file.updatedSeq, 0),
          lastTaskId: asText(file.lastTaskId) || undefined,
        };
      }),
      count: numberOr(body.count, 0),
      limit: numberOr(body.limit, 0) || undefined,
      truncated: body.truncated === true,
      hasMore: body.hasMore === true,
      nextCursor: asText(body.nextCursor) || undefined,
    };
  }

  /** `GET /v1/sessions/search` — bounded transcript/session search. The
   * response keeps the server's scope: a caller that asked for messages never
   * receives a fabricated sessions list. */
  async sessionSearch(query: string, opts: SessionSearchOptions = {}): Promise<SessionSearchView> {
    const params = new URLSearchParams({ q: query });
    params.set("scope", opts.scope ?? "messages");
    if (opts.sessionId) params.set("sessionId", opts.sessionId);
    if (opts.kind) params.set("kind", opts.kind);
    if (opts.limit !== undefined) params.set("limit", String(opts.limit));
    if (opts.after) params.set("after", opts.after);
    const response = await this.request(`/v1/sessions/search?${params.toString()}`);
    const body = asRecord(await response.json());
    const scope = body.scope === "sessions" ? "sessions" : "messages";
    if (scope === "sessions") {
      return {
        scope,
        query: asText(body.query) || undefined,
        sessions: listOf(body.sessions).map((item) => {
          const row = asRecord(item);
          return {
            sessionId: asText(row.sessionId),
            title: asText(row.title),
            createdAt: asText(row.createdAt) || undefined,
            updatedAt: asText(row.updatedAt) || undefined,
            lastMessageAt: asText(row.lastMessageAt) || undefined,
            snippet: asText(row.snippet),
          };
        }),
        count: numberOr(body.count, 0),
        limit: numberOr(body.limit, 0),
        nextCursor: asText(body.nextCursor) || undefined,
        hasMore: body.hasMore === true,
      };
    }
    return {
      scope,
      query: asText(body.query) || undefined,
      messages: listOf(body.messages).map((item) => {
        const row = asRecord(item);
        return {
          sessionId: asText(row.sessionId),
          sessionTitle: asText(row.sessionTitle),
          seq: numberOr(row.seq, 0),
          kind: asText(row.kind),
          role: asText(row.role),
          at: asText(row.at) || undefined,
          snippet: asText(row.snippet),
        };
      }),
      count: numberOr(body.count, 0),
      limit: numberOr(body.limit, 0),
      nextCursor: asText(body.nextCursor) || undefined,
      hasMore: body.hasMore === true,
    };
  }

  /** `GET /v1/sessions/{id}/export` — one bounded transcript page. */
  async sessionExport(sessionId: string, opts: SessionExportOptions = {}): Promise<SessionExportView> {
    const params = new URLSearchParams();
    if (opts.afterSeq !== undefined) params.set("afterSeq", String(opts.afterSeq));
    if (opts.limit !== undefined) params.set("limit", String(opts.limit));
    const suffix = params.toString();
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/export${suffix ? `?${suffix}` : ""}`,
    );
    const body = asRecord(await response.json());
    return {
      sessionId: asText(body.sessionId),
      title: asText(body.title) || undefined,
      format: asText(body.format) || undefined,
      messages: listOf(body.messages).map((item) => {
        const row = asRecord(item);
        return {
          seq: numberOr(row.seq, 0),
          kind: asText(row.kind),
          role: asText(row.role),
          at: asText(row.at) || undefined,
          text: asText(row.text),
          textTruncated: row.textTruncated === true,
        };
      }),
      count: numberOr(body.count, 0),
      limit: numberOr(body.limit, 0),
      afterSeq: numberOr(body.afterSeq, 0),
      nextAfterSeq: numberOr(body.nextAfterSeq, 0),
      hasMore: body.hasMore === true,
      truncated: body.truncated === true,
      limits: typeof body.limits === "object" && body.limits !== null ? (body.limits as Record<string, number>) : undefined,
    };
  }

  /** `GET /v1/sessions/{id}/deliverables` — the manifest-backed workspace
   * changes, one bounded page. */
  async sessionDeliverables(sessionId: string, opts: DeliverablesOptions = {}): Promise<DeliverablesView> {
    const params = new URLSearchParams();
    if (opts.limit !== undefined) params.set("limit", String(opts.limit));
    if (opts.after) params.set("after", opts.after);
    const suffix = params.toString();
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/deliverables${suffix ? `?${suffix}` : ""}`,
    );
    const body = asRecord(await response.json());
    return {
      sessionId: asText(body.sessionId) || undefined,
      deliverables: listOf(body.deliverables).map((item) => {
        const row = asRecord(item);
        return {
          path: asText(row.path),
          hash: asText(row.hash),
          size: numberOr(row.size, 0),
          mode: typeof row.mode === "number" ? row.mode : undefined,
          updatedSeq: numberOr(row.updatedSeq, 0),
          lastTaskId: asText(row.lastTaskId) || undefined,
          previewUrl: asText(row.previewUrl),
        };
      }),
      count: numberOr(body.count, 0),
      limit: numberOr(body.limit, 0),
      nextCursor: asText(body.nextCursor) || undefined,
      hasMore: body.hasMore === true,
      limits: typeof body.limits === "object" && body.limits !== null ? (body.limits as Record<string, number>) : undefined,
    };
  }

  /** `GET /v1/sessions/{id}/tasks` — the `$` task group's source. */
  async sessionTasks(sessionId: string): Promise<SessionTasksView> {
    const response = await this.request(`/v1/sessions/${encodeURIComponent(sessionId)}/tasks`);
    const body = asRecord(await response.json());
    return {
      tasks: listOf(body.tasks).map((item) => {
        const task = asRecord(item);
        return {
          taskId: asText(task.taskId),
          parentTaskId: asText(task.parentTaskId) || undefined,
          title: asText(task.title),
          status: asText(task.status),
          updatedAt: asText(task.updatedAt) || undefined,
        };
      }),
      count: numberOr(body.count, 0),
      truncated: body.truncated === true,
    };
  }

  /** `GET /v1/sessions/{id}/external/projection` — the OAR render projection
   * (`keel.oar.render-projection/1`). Read-only and server-folded: the client
   * never folds a second record model (docs/OAR.md §6). The typed refusals are
   * the server's own: 404 `not_external_session`, 501 `oar_not_wired`, 5xx
   * `projection_corrupt`. A body that is not this schema is refused here so a
   * future document is never drawn as this one. */
  async externalProjection(sessionId: string): Promise<ExternalProjectionView> {
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/external/projection`,
    );
    const projection = parseExternalProjection(await response.json());
    if (!projection) {
      throw new KeelApiError(
        502,
        "外部运行投影的返回无法识别（不是 keel.oar.render-projection/1）",
        [],
        undefined,
        "projection_invalid",
      );
    }
    return projection;
  }

  /** `GET /v1/sessions/{id}/task-panel` — the run surface's task tree, event
   * stream and resource references. A field the projection did not send stays
   * absent; the panel never fills one in. */
  async taskPanel(sessionId: string, memberLimit?: number, eventLimit?: number): Promise<TaskPanelView> {
    const query = new URLSearchParams();
    if (memberLimit !== undefined) query.set("memberLimit", String(memberLimit));
    if (eventLimit !== undefined) query.set("eventLimit", String(eventLimit));
    const suffix = query.toString();
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/task-panel${suffix ? `?${suffix}` : ""}`,
    );
    const body = asRecord(await response.json());
    const card = (value: unknown): TaskPanelCardView => {
      const row = asRecord(value);
      const parsed: TaskPanelCardView = {
        taskId: asText(row.taskId),
        sessionId: asText(row.sessionId),
        title: asText(row.title),
        status: asText(row.status),
        parentTaskId: asText(row.parentTaskId) || undefined,
        origin: asText(row.origin) || undefined,
        originSeq: numberOr(row.originSeq, 0) || undefined,
        createdSeq: numberOr(row.createdSeq, 0) || undefined,
        updatedSeq: numberOr(row.updatedSeq, 0) || undefined,
        closedSeq: numberOr(row.closedSeq, 0) || undefined,
        createdAt: asText(row.createdAt) || undefined,
        updatedAt: asText(row.updatedAt) || undefined,
      };
      if (row.member === true) parsed.member = true;
      return parsed;
    };
    const event = (value: unknown): TaskPanelEventView => {
      const row = asRecord(value);
      const parsed: TaskPanelEventView = {
        taskId: asText(row.taskId),
        kind: asText(row.kind),
        seq: numberOr(row.seq, 0),
        at: asText(row.at) || undefined,
        title: asText(row.title) || undefined,
        status: asText(row.status) || undefined,
        parentTaskId: asText(row.parentTaskId) || undefined,
        origin: asText(row.origin) || undefined,
        originSeq: numberOr(row.originSeq, 0) || undefined,
        path: asText(row.path) || undefined,
        hash: asText(row.hash) || undefined,
        text: asText(row.text) || undefined,
        reason: asText(row.reason) || undefined,
      };
      if (row.unparsed === true) parsed.unparsed = true;
      return parsed;
    };
    const limits = asRecord(body.limits);
    return {
      sessionId: asText(body.sessionId),
      cards: listOf(body.cards).map(card),
      members: listOf(body.members).map(card),
      ancestors: listOf(body.ancestors).map(card),
      attachments: listOf(body.attachments).flatMap((value): TaskPanelAttachmentView[] => {
        const row = asRecord(value);
        const path = asText(row.path);
        if (!path) return [];
        return [{ taskId: asText(row.taskId), path, hash: asText(row.hash) }];
      }),
      events: listOf(body.events).map(event),
      limits: {
        cardLimit: numberOr(limits.cardLimit, 0) || undefined,
        cardsTruncated: limits.cardsTruncated === true,
        memberLimit: numberOr(limits.memberLimit, 0),
        truncated: limits.truncated === true,
        truncatedMemberCount: numberOr(limits.truncatedMemberCount, 0) || undefined,
        eventLimit: numberOr(limits.eventLimit, 0),
        eventsTruncated: limits.eventsTruncated === true,
        attachmentLimit: numberOr(limits.attachmentLimit, 0) || undefined,
        attachmentsTruncated: limits.attachmentsTruncated === true,
        ancestorsTruncated: limits.ancestorsTruncated === true,
      },
    };
  }

  /** `GET /v1/sessions/{id}/file-preview` — one bounded page of a path the
   * session's manifest holds. The path is passed exactly as the event recorded
   * it; no path is invented. */
  async filePreview(sessionId: string, path: string, referenceHash?: string, offset = 0): Promise<FilePreviewView> {
    const query = new URLSearchParams({ path });
    if (referenceHash) query.set("hash", referenceHash);
    if (offset > 0) query.set("offset", String(offset));
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/file-preview?${query.toString()}`,
    );
    const body = asRecord(await response.json());
    return {
      path: asText(body.path),
      hash: asText(body.hash),
      size: numberOr(body.size, 0),
      seq: numberOr(body.seq, 0) || undefined,
      offset: numberOr(body.offset, 0),
      limit: numberOr(body.limit, 0),
      totalLines: numberOr(body.totalLines, 0),
      returnedLines: numberOr(body.returnedLines, 0),
      nextOffset: numberOr(body.nextOffset, 0),
      truncated: body.truncated === true,
      content: asText(body.content),
      referenceHash: asText(body.referenceHash) || undefined,
      matchesReference:
        typeof body.matchesReference === "boolean" ? body.matchesReference : undefined,
    };
  }

  /** `GET /v1/sessions/{id}/attachments/{fileId}/part?seq=` — the canonical
   * attachment projection (metadata and same-origin URLs only). */
  async attachmentPart(sessionId: string, fileId: string, seq: number): Promise<AttachmentPart> {
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/attachments/${encodeURIComponent(fileId)}/part?seq=${encodeURIComponent(String(seq))}`,
    );
    const body = asRecord(await response.json());
    const mime = asText(body.mime).trim().toLowerCase();
    const kind = asText(body.kind);
    const thumbStatus = asText(body.thumbStatus);
    return {
      fileId: asText(body.fileId),
      name: asText(body.name) || undefined,
      mime,
      size: numberOr(body.size, 0),
      kind:
        kind === "image" || kind === "pdf" || kind === "audio" || kind === "video" || kind === "file"
          ? kind
          : "file",
      width: numberOr(body.width, 0) || undefined,
      height: numberOr(body.height, 0) || undefined,
      thumbStatus:
        thumbStatus === "pending" || thumbStatus === "ready" || thumbStatus === "failed" || thumbStatus === "none"
          ? thumbStatus
          : "none",
      thumbnailUrl: asText(body.thumbnailUrl) || undefined,
      downloadUrl: asText(body.downloadUrl),
      delivery: {
        native: (body.delivery as Record<string, unknown> | undefined)?.native === true,
        reason: asText((body.delivery as Record<string, unknown> | undefined)?.reason) || undefined,
      },
    };
  }

  /** `GET /v1/plugins` — the assembled extension surface. */
  async plugins(): Promise<PluginsView> {
    const response = await this.request("/v1/plugins");
    return (await response.json()) as PluginsView;
  }

  /** `GET /v1/triggers` — the trigger engine's registry state. */
  async triggers(): Promise<TriggersView> {
    const response = await this.request("/v1/triggers");
    const body = asRecord(await response.json());
    return { triggers: Array.isArray(body.triggers) ? (body.triggers as TriggersView["triggers"]) : [] };
  }

  /** `POST /v1/triggers/{id}/fire` — a manual fire; the audit result or the
   * server's refusal comes back verbatim. */
  async fireTrigger(id: string, reason = "manual"): Promise<FireResultView> {
    const response = await this.request(`/v1/triggers/${encodeURIComponent(id)}/fire`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ reason }),
    });
    const body = asRecord(await response.json());
    return asRecord(body.result).triggerId ? (asRecord(body.result) as FireResultView) : (body as FireResultView);
  }

  // ---- board (keel-board v0.1.1) ----------------------------------------
  //
  // One route per action, the server's own projections on the way out. A write
  // body is the board's: `epoch` + `token` for a claim, `force` for an owner's
  // recall, `revision` (and `If-Revision`) for a reply. The client never folds
  // the log.

  async boardMe(): Promise<BoardMeView> {
    const response = await this.request("/v1/board/me");
    const body = asRecord(await response.json());
    const account = asRecord(body.account);
    const bot = asRecord(body.bot);
    const can = asRecord(body.can);
    const board = asRecord(can?.board);
    const view: BoardMeView = {
      actor: String(body.actor ?? ""),
    };
    if (account) {
      view.account = {};
      if (typeof account.id === "string") view.account.id = account.id;
      if (typeof account.username === "string") view.account.username = account.username;
      if (typeof account.displayName === "string") view.account.displayName = account.displayName;
    }
    if (bot) {
      view.bot = {};
      if (typeof bot.id === "string") view.bot.id = bot.id;
      if (typeof bot.name === "string") view.bot.name = bot.name;
    }
    if (typeof body.actorName === "string") view.actorName = body.actorName;
    if (board) {
      view.can = {
        board: {
          read: board.read === true,
          write: board.write === true,
          manage: board.manage === true,
        },
      };
    }
    const channels = asRecord(body.channels);
    if (channels) {
      view.channels = {};
      for (const [path, value] of Object.entries(channels)) {
        const can = asRecord(value);
        if (!can) continue;
        view.channels[path] = {
          read: can.read === true,
          write: can.write === true,
          manage: can.manage === true,
        };
      }
    }
    return view;
  }

  async boardChannels(after?: string, limit = 100): Promise<BoardChannelsPage> {
    const params: string[] = [`limit=${encodeURIComponent(String(limit))}`];
    if (after) params.push(`after=${encodeURIComponent(after)}`);
    const response = await this.request(`/v1/board/channels?${params.join("&")}`);
    return parseChannelsPage(await response.json());
  }

  async boardCreateChannel(path: string): Promise<BoardChannelView> {
    const response = await this.boardWrite("/v1/board/channels", { path });
    const body = asRecord(await response.json());
    const channel = parseChannelView(body.channel);
    if (!channel) throw new KeelApiError(500, "服务端没有返回频道");
    return channel;
  }

  async boardChannelAdmin(): Promise<BoardChannelAdminPage> {
    const response = await this.request("/v1/board/channels/manage");
    return parseChannelAdminPage(await response.json());
  }

  async boardUpdateChannel(input: BoardChannelUpdateInput): Promise<BoardChannelAdminView> {
    const response = await this.boardWrite("/v1/board/channels/manage", {
      path: input.path,
      ...(input.displayName !== undefined ? { displayName: input.displayName } : {}),
      ...(input.archived !== undefined ? { archived: input.archived } : {}),
    });
    const body = asRecord(await response.json());
    const channel = parseChannelAdminView(body.channel);
    if (!channel) throw new KeelApiError(500, "服务端没有返回频道");
    return channel;
  }

  async boardUpdateChannelOwner(input: BoardChannelOwnerInput): Promise<BoardChannelAdminView> {
    const response = await this.boardWrite("/v1/board/channels/manage/owners", {
      path: input.path,
      accountId: input.accountId,
      action: input.action,
    });
    const body = asRecord(await response.json());
    const channel = parseChannelAdminView(body.channel);
    if (!channel) throw new KeelApiError(500, "服务端没有返回频道");
    return channel;
  }

  async boardActors(limit = 200): Promise<BoardActorsPage> {
    const response = await this.request(`/v1/board/actors?limit=${encodeURIComponent(String(limit))}`);
    return parseActorsPage(await response.json());
  }

  async boardTasks(query: BoardTaskQuery): Promise<BoardTasksPage> {
    const params = taskQueryParams(query);
    const response = await this.request(`/v1/board/tasks${params.length ? `?${params.join("&")}` : ""}`);
    return parseTasksPage(await response.json());
  }

  async boardThread(id: string, after?: string, limit = 50): Promise<BoardThreadView> {
    const params: string[] = [];
    if (after) params.push(`after=${encodeURIComponent(after)}`);
    if (limit) params.push(`limit=${encodeURIComponent(String(limit))}`);
    const response = await this.request(
      `/v1/board/messages/${encodeURIComponent(id)}${params.length ? `?${params.join("&")}` : ""}`,
    );
    const view = parseThreadView(await response.json());
    if (!view) throw new KeelApiError(500, "服务端返回了无法识别的线程");
    return view;
  }

  private boardWrite(path: string, body: unknown, ifRevision?: number): Promise<Response> {
    const headers: Record<string, string> = { "Content-Type": "application/json" };
    if (ifRevision !== undefined && Number.isFinite(ifRevision)) headers["If-Revision"] = String(ifRevision);
    return this.request(path, { method: "POST", headers, body: JSON.stringify(body) });
  }

  private async boardMutation(response: Response): Promise<BoardTaskMutation> {
    const body = asRecord(await response.json());
    const mutation: BoardTaskMutation = {};
    // A board write answers `{task: MessageView}`; the field predates the
    // task/message split. A harness may answer `{message: ...}`.
    const message = parseMessage(body.task) ?? parseMessage(body.message);
    if (message) mutation.message = message;
    const claim = asRecord(body.claim);
    if (claim) {
      const epoch = Number(claim.epoch ?? 0);
      if (Number.isFinite(epoch)) {
        const parsed: BoardTaskClaim = { epoch, until: String(claim.until ?? "") };
        if (typeof claim.token === "string" && claim.token) parsed.token = claim.token;
        mutation.claim = parsed;
      }
    }
    if (typeof body.until === "string") mutation.until = body.until;
    return mutation;
  }

  async boardCreateTask(input: BoardCreateTaskInput): Promise<{ message: BoardMessageView; claim?: BoardTaskClaim }> {
    const response = await this.boardWrite("/v1/board/tasks", {
      channel: input.channel,
      text: input.text,
      ...(input.labels ? { labels: input.labels } : {}),
      ...(input.needs?.length ? { needs: input.needs } : {}),
      ...(input.for !== undefined ? { for: input.for } : {}),
      ...(input.claim ? { claim: true } : {}),
      // The board refuses a lease without a claim (`lease` goes with `claim`);
      // the UI keeps a default lease for the claim checkbox, so it must only
      // reach the wire when claiming. Issue #187: sending it unconditionally
      // made every ordinary "新建任务" a 400.
      ...(input.claim && input.lease ? { lease: input.lease } : {}),
      ...(input.token ? { token: input.token } : {}),
      ...(input.idempotencyKey ? { id: input.idempotencyKey } : {}),
    });
    const mutation = await this.boardMutation(response);
    if (!mutation.message) throw new KeelApiError(500, "服务端没有返回任务消息");
    return { message: mutation.message, ...(mutation.claim ? { claim: mutation.claim } : {}) };
  }

  async boardReply(input: BoardReplyInput): Promise<{ message: BoardMessageView }> {
    const response = await this.boardWrite(
      "/v1/board/messages",
      {
        re: input.re,
        text: input.text,
        ...(input.idempotencyKey ? { id: input.idempotencyKey } : {}),
      },
      input.ifRevision,
    );
    const mutation = await this.boardMutation(response);
    if (!mutation.message) throw new KeelApiError(500, "服务端没有返回回复");
    return { message: mutation.message };
  }

  async boardClaim(id: string, input: { lease?: number; token?: string }): Promise<BoardTaskMutation> {
    return await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/claim`, {
        ...(input.lease ? { lease: input.lease } : {}),
        ...(input.token ? { token: input.token } : {}),
      }),
    );
  }

  async boardClaimReady(input: {
    channel: string;
    label?: Record<string, string>;
    from?: string[];
    lease?: number;
    wait?: number;
    token?: string;
  }): Promise<{ task: import("./board-wire").BoardThreadSummary | null; claim?: BoardTaskClaim }> {
    const response = await this.boardWrite("/v1/board/tasks/claim", {
      channel: input.channel,
      ...(input.label ? { label: input.label } : {}),
      ...(input.from?.length ? { from: input.from } : {}),
      ...(input.lease ? { lease: input.lease } : {}),
      ...(input.wait ? { wait: input.wait } : {}),
      ...(input.token ? { token: input.token } : {}),
    });
    const body = asRecord(await response.json());
    const task = parseMessage(body.task);
    const summary = task ? { message: task, replies: 0 } : null;
    const claimView = asRecord(body.claim);
    const claim = claimView
      ? {
          epoch: Number(claimView.epoch ?? 0),
          until: String(claimView.until ?? ""),
          ...(typeof claimView.token === "string" && claimView.token ? { token: claimView.token } : {}),
        }
      : undefined;
    return { task: summary, ...(claim ? { claim } : {}) };
  }

  async boardRenew(id: string, input: { epoch: number; token: string; lease?: number }): Promise<BoardTaskMutation> {
    return await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/renew`, {
        epoch: input.epoch,
        token: input.token,
        ...(input.lease ? { lease: input.lease } : {}),
      }),
    );
  }

  async boardRelease(
    id: string,
    input: { epoch?: number; token?: string; force?: boolean },
  ): Promise<BoardTaskMutation> {
    const body = input.force
      ? { force: true }
      : { epoch: input.epoch ?? 0, token: input.token ?? "" };
    return await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/release`, body),
    );
  }

  /** `POST /v1/board/tasks/{id}/takeover` — the Phase 2 contract action. A
   * board v0.1.1 deployment answers 404; the page names that gap instead of
   * pretending the claim came back. */
  async boardTakeover(id: string): Promise<BoardTaskMutation> {
    return await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/takeover`, {}),
    );
  }

  async boardComplete(
    id: string,
    input: { epoch: number; token: string; result?: string },
  ): Promise<BoardTaskMutation> {
    return await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/complete`, {
        epoch: input.epoch,
        token: input.token,
        ...(input.result !== undefined ? { result: input.result } : {}),
      }),
    );
  }

  async boardFail(
    id: string,
    input: { epoch: number; token: string; reason: string },
  ): Promise<BoardTaskMutation> {
    return await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/fail`, {
        epoch: input.epoch,
        token: input.token,
        reason: input.reason,
      }),
    );
  }

  async boardBlock(
    id: string,
    input: { reason: string; kind?: string; epoch?: number; token?: string },
  ): Promise<BoardTaskMutation> {
    return await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/block`, {
        reason: input.reason,
        ...(input.kind ? { kind: input.kind } : {}),
        ...(input.epoch !== undefined && input.token ? { epoch: input.epoch, token: input.token } : {}),
      }),
    );
  }

  async boardUnblock(id: string, input: { reply?: string }): Promise<BoardTaskMutation> {
    const mutation = await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/unblock`, {}),
    );
    if (input.reply?.trim()) {
      // The optional note is a second write. Its failure must not report the
      // unblock (already committed) as a rollback; the thread simply lacks the
      // note and the reader can reply again.
      try {
        await this.boardReply({ re: id, text: input.reply.trim() });
      } catch {
        /* the unblock stands */
      }
    }
    return mutation;
  }

  async boardReopen(id: string): Promise<BoardTaskMutation> {
    return await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/reopen`, {}),
    );
  }

  async boardAssign(id: string, input: { for: string | null }): Promise<BoardTaskMutation> {
    return await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/assign`, { for: input.for }),
    );
  }

  async boardNeeds(id: string, needs: string[]): Promise<BoardTaskMutation> {
    return await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/needs`, { needs }),
    );
  }

  async boardCancel(id: string, input: { reason: string }): Promise<BoardTaskMutation> {
    return await this.boardMutation(
      await this.boardWrite(`/v1/board/tasks/${encodeURIComponent(id)}/cancel`, { reason: input.reason }),
    );
  }

  async boardSyncEntries(): Promise<{ entries: BoardSyncEntryView[] }> {
    const response = await this.request("/v1/board/sync/entries");
    const body = asRecord(await response.json());
    return { entries: listOf(body.entries).map(parseSyncEntry) };
  }

  async boardSyncCredentials(): Promise<{ entries: BoardSyncCredentialView[] }> {
    const response = await this.request("/v1/board/sync/credentials");
    const body = asRecord(await response.json());
    return {
      entries: listOf(body.entries).map((value) => {
        const row = asRecord(value);
        const raw = typeof row.credential === "string" ? row.credential : "unknown";
        const credential: BoardSyncCredentialView["credential"] =
          raw === "valid" || raw === "invalid" || raw === "missing" ? raw : "unknown";
        return {
          key: String(row.key ?? ""),
          platform: String(row.platform ?? ""),
          enabled: row.enabled === true,
          credential,
          ...(row.restartRequired === true ? { restartRequired: true } : {}),
        };
      }),
    };
  }

  async boardSyncStatus(): Promise<BoardSyncStatusView> {
    const response = await this.request("/v1/board/sync/status");
    const body = asRecord(await response.json());
    const keys = listOf(body.keys).map(parseSyncEntry);
    const outbox = asRecord(body.outbox);
    const lag = "lag" in (body ?? {}) ? parseSyncLag(body.lag) : undefined;
    return {
      keys,
      outbox: {
        pending: numberOr(outbox?.pending),
        leased: numberOr(outbox?.leased),
        done: numberOr(outbox?.done),
        dead: numberOr(outbox?.dead),
      },
      ...(lag !== undefined ? { lag } : {}),
      ...(typeof body.failures24h === "number" ? { failures24h: body.failures24h } : {}),
      ...(typeof body.updatedAt === "string" ? { updatedAt: body.updatedAt } : {}),
      ...(typeof body.syncEnabled === "boolean" ? { syncEnabled: body.syncEnabled } : {}),
    };
  }

  async boardSyncSetEnabled(enabled: boolean): Promise<{ syncEnabled: boolean }> {
    const response = await this.boardWrite("/v1/board/sync/enabled", { enabled });
    const body = asRecord(await response.json());
    return { syncEnabled: body.syncEnabled === true };
  }

  async boardSyncInbox(key?: string): Promise<{ dead: BoardSyncInboxItem[] }> {
    const params: string[] = ["state=dead"];
    if (key) params.push(`key=${encodeURIComponent(key)}`);
    const response = await this.request(`/v1/board/sync/inbox?${params.join("&")}`);
    const body = asRecord(await response.json());
    return {
      dead: listOf(body.dead).map((value) => {
        const row = asRecord(value);
        return {
          id: String(row.id ?? ""),
          key: String(row.key ?? ""),
          thread: String(row.thread ?? ""),
          attempts: numberOr(row.attempts),
          ...(typeof row.dedupe === "string" ? { dedupe: row.dedupe } : {}),
          ...(typeof row.receivedAt === "string" ? { receivedAt: row.receivedAt } : {}),
          ...(typeof row.status === "string" ? { status: row.status } : {}),
          ...(typeof row.lastError === "string" ? { lastError: row.lastError } : {}),
        };
      }),
    };
  }

  async boardSyncRetryInbox(id: string, key: string): Promise<{ retried: boolean }> {
    const response = await this.boardWrite(
      `/v1/board/sync/inbox/${encodeURIComponent(id)}/retry?key=${encodeURIComponent(key)}`,
      {},
    );
    const body = asRecord(await response.json());
    return { retried: body.retried === true };
  }

  async boardSyncFailures(key?: string): Promise<{ failures: BoardSyncFailure[] }> {
    const params: string[] = [];
    if (key) params.push(`key=${encodeURIComponent(key)}`);
    const response = await this.request(`/v1/board/sync/outbox/failures${params.length ? `?${params.join("&")}` : ""}`);
    const body = asRecord(await response.json());
    return {
      failures: listOf(body.failures).map((value) => {
        const row = asRecord(value);
        return {
          delivery: String(row.delivery ?? ""),
          message: String(row.message ?? ""),
          target: String(row.target ?? ""),
          attempts: numberOr(row.attempts),
          error: String(row.error ?? ""),
          ...(typeof row.key === "string" ? { key: row.key } : {}),
          ...(typeof row.at === "string" ? { at: row.at } : {}),
        };
      }),
    };
  }

  async boardSyncRetryOutbox(id: string): Promise<{ retried: boolean }> {
    const response = await this.boardWrite(`/v1/board/sync/outbox/${encodeURIComponent(id)}/retry`, {});
    const body = asRecord(await response.json());
    return { retried: body.retried === true };
  }

  async boardWatchers(): Promise<{ watchers: BoardWatcherView[] }> {
    const response = await this.request("/v1/board/watchers");
    const body = asRecord(await response.json());
    return { watchers: listOf(body.watchers).map(parseWatcher) };
  }

  async boardWatcherEnable(id: string, enabled: boolean): Promise<BoardWatcherView> {
    const response = await this.boardWrite(
      `/v1/board/watchers/${encodeURIComponent(id)}/${enabled ? "enable" : "disable"}`,
      {},
    );
    const body = asRecord(await response.json());
    return parseWatcher(body.watcher ?? body);
  }

  async boardWatcherCreate(input: {
    channel: string;
    text: string;
    types?: string[];
    labels?: Record<string, string>;
    bot?: string;
  }): Promise<BoardWatcherView> {
    const response = await this.boardWrite("/v1/board/watchers", {
      channel: input.channel,
      action: { name: "post", params: { text: input.text } },
      ...(input.types?.length || input.labels ? { filter: { types: input.types ?? [], labels: input.labels ?? {} } } : {}),
      ...(input.bot ? { bot: input.bot } : {}),
    });
    const body = asRecord(await response.json());
    return parseWatcher(body.watcher ?? body);
  }

  async boardWatcherDeliveries(id: string): Promise<{ deliveries: BoardWatcherDelivery[]; depth?: BoardWatcherDeliveryDepth }> {
    const response = await this.request(`/v1/board/watchers/${encodeURIComponent(id)}/deliveries`);
    const body = asRecord(await response.json());
    const depth = asRecord(body.depth);
    return {
      ...(depth
        ? {
            depth: {
              pending: numberOr(depth.pending),
              leased: numberOr(depth.leased),
              done: numberOr(depth.done),
              dead: numberOr(depth.dead),
            },
          }
        : {}),
      deliveries: listOf(body.deliveries).map((value) => {
        const row = asRecord(value);
        return {
          watcherId: String(row.watcherId ?? ""),
          event: String(row.event ?? ""),
          state: String(row.state ?? ""),
          attempts: numberOr(row.attempts),
          nextAt: String(row.nextAt ?? ""),
          ...(typeof row.lastError === "string" ? { lastError: row.lastError } : {}),
          createdAt: String(row.createdAt ?? ""),
          updatedAt: String(row.updatedAt ?? ""),
          ...(typeof row.completedAt === "string" ? { completedAt: row.completedAt } : {}),
        };
      }),
    };
  }

  async boardWatcherRetryDelivery(id: string, seq: string): Promise<{ retried: boolean }> {
    const response = await this.boardWrite(
      `/v1/board/watchers/${encodeURIComponent(id)}/deliveries/${encodeURIComponent(seq)}/retry`,
      {},
    );
    const body = asRecord(await response.json());
    return { retried: body.retried === true };
  }

  async boardSchedules(): Promise<{ schedules: BoardScheduleView[] }> {
    const response = await this.request("/v1/board/schedules");
    const body = asRecord(await response.json());
    return { schedules: listOf(body.schedules).map(parseSchedule) };
  }

  async boardScheduleCreate(input: {
    channel: string;
    text: string;
    everySeconds?: number;
    times?: number;
    labels?: Record<string, string>;
  }): Promise<BoardScheduleView> {
    const response = await this.boardWrite("/v1/board/schedules", {
      channel: input.channel,
      text: input.text,
      ...(input.everySeconds ? { everySeconds: input.everySeconds } : {}),
      ...(input.times ? { times: input.times } : {}),
      ...(input.labels && Object.keys(input.labels).length ? { labels: input.labels } : {}),
    });
    const body = asRecord(await response.json());
    return parseSchedule(body.schedule);
  }

  async boardScheduleEnable(id: string, enabled: boolean): Promise<BoardScheduleView> {
    const response = await this.boardWrite(
      `/v1/board/schedules/${encodeURIComponent(id)}/${enabled ? "enable" : "disable"}`,
      {},
    );
    const body = asRecord(await response.json());
    return parseSchedule(body.schedule ?? body);
  }

  async boardScheduleCancel(
    id: string,
    opts: { reason?: string; status?: string } = {},
  ): Promise<BoardScheduleView | null> {
    const reason = opts.reason ?? "取消定时任务";
    if (opts.status === "dead") {
      // `/clear` removes a dead plan only; it refuses a live one.
      const response = await this.boardWrite(`/v1/board/schedules/${encodeURIComponent(id)}/clear`, { reason });
      const body = asRecord(await response.json());
      return body.schedule ? parseSchedule(body.schedule) : null;
    }
    // A live plan is deleted (the board has no separate "cancel" write); the
    // shared request path keeps the session CSRF header and error mapping.
    await this.request(`/v1/board/schedules/${encodeURIComponent(id)}`, { method: "DELETE" });
    return null;
  }

  /** The board's SSE feed. `Last-Event-ID` wins over `after`; a normal close
   * (a proxy, the server's drain) reconnects from the last cursor. A frame
   * with no data is a hidden event: the caller advances its cursor and does
   * not show "new activity". */
  boardStream(opts: BoardStreamOptions): () => void {
    let stopped = false;
    let cursor = opts.after ?? "";
    let attempt = 0;
    let controller: AbortController | null = null;
    let retryTimer: number | undefined;

    const schedule = () => {
      if (stopped) return;
      const delay = Math.min(30_000, 1_000 * Math.pow(2, Math.min(attempt, 5)));
      attempt += 1;
      opts.onState("reconnecting", attempt);
      retryTimer = setTimeout(connect, delay) as unknown as number;
    };

    const connect = async () => {
      if (stopped) return;
      controller = new AbortController();
      const params = streamQueryParams(opts.query, cursor || undefined);
      const headers: Record<string, string> = { Accept: "text/event-stream" };
      if (cursor) headers["Last-Event-ID"] = cursor;
      opts.onState(attempt === 0 ? "connecting" : "reconnecting", attempt);
      try {
        const response = await this.transport()(
          this.url(`/v1/board/events${params.length ? `?${params.join("&")}` : ""}`),
          { headers, signal: controller.signal },
        );
        // A stop/reconnect can land while the fetch is in flight. The old
        // stream must not report live over the new one.
        if (stopped) return;
        if (!response.ok) {
          if (response.status === 404 || response.status === 403 || response.status === 401) {
            stopped = true;
            opts.onState("offline", attempt);
            return;
          }
          schedule();
          return;
        }
        if (!response.body) {
          schedule();
          return;
        }
        attempt = 0;
        opts.onState("live", 0);
        const reader = response.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";
        try {
          for (;;) {
            const { done, value } = await reader.read();
            if (stopped) break;
            if (done) break;
            buffer += decoder.decode(value, { stream: true });
            buffer = buffer.replace(/\r\n/g, "\n");
            let boundary = buffer.indexOf("\n\n");
            while (boundary >= 0) {
              const frame = buffer.slice(0, boundary);
              buffer = buffer.slice(boundary + 2);
              let id = "";
              const data: string[] = [];
              for (const line of frame.split("\n")) {
                if (!line || line.startsWith(":")) continue;
                const colon = line.indexOf(":");
                const field = colon >= 0 ? line.slice(0, colon) : line;
                const value = colon >= 0 ? line.slice(colon + 1).replace(/^ /, "") : "";
                if (field === "id") id = value;
                else if (field === "data") data.push(value);
              }
              if (id) {
                // An id-only frame is a hidden event: the server advances the
                // subscriber's cursor without carrying content. It must still
                // reach the caller (as `event: null`) and move the replay
                // header; dropping it makes every reconnect replay the same
                // hidden event.
                const parsed = parseStreamFrame(id, data.join("\n"));
                if (parsed) {
                  // Board refs are uint64: Number() ties 9007199254740993
                  // with ...992 and would leave Last-Event-ID behind.
                  if (!cursor || compareBoardRef(parsed.id, cursor) > 0) cursor = parsed.id;
                  opts.onFrame(parsed);
                }
              }
              boundary = buffer.indexOf("\n\n");
            }
          }
        } finally {
          try {
            reader.releaseLock();
          } catch {
            /* already released */
          }
        }
        if (!stopped) schedule();
      } catch {
        if (!stopped) schedule();
      }
    };

    void connect();
    return () => {
      stopped = true;
      controller?.abort();
      if (retryTimer !== undefined) clearTimeout(retryTimer);
      opts.onState("closed", attempt);
    };
  }

  // ---- identity & access (A4.3) -----------------------------------------
  //
  // The server's authority, exposed one method per route. Every listing is
  // bounded (`limit`, 1..500); `hasMore` says a full page came back, not that
  // another page exists. A refusal keeps its status, code and — for a 403 —
  // the required key and reason (KeelApiError).

  private async readAccountList(path: string, limit: number): Promise<IdentityPage<AccountView>> {
    const response = await this.request(path);
    const body = asRecord(await response.json());
    return identityPage<AccountView>(listOf(body.accounts).map(parseAccount), identityLimitOf(limit));
  }

  async listAccounts(limit = 100): Promise<IdentityPage<AccountView>> {
    const bounded = identityLimitOf(limit);
    return this.readAccountList(`/v1/accounts?limit=${bounded}`, bounded);
  }

  async createAccount(input: CreateAccountInput): Promise<CreateAccountResult> {
    const response = await this.request("/v1/accounts", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        username: input.username,
        ...(input.displayName ? { displayName: input.displayName } : {}),
        ...(input.kind ? { kind: input.kind } : {}),
        ...(input.password ? { password: input.password } : {}),
        ...(input.issueKey ? { issueKey: true } : {}),
      }),
    });
    const body = asRecord(await response.json());
    const result: CreateAccountResult = { account: parseAccount(body.account) };
    if (typeof body.plaintext === "string") {
      result.issuedKey = {
        key: parseAccountKey(body.key),
        plaintext: body.plaintext,
        notice: String(body.notice ?? ""),
      };
    }
    return result;
  }

  async getAccount(accountId: string): Promise<{ account: AccountView; groups: PermissionGroupSummary[] }> {
    const response = await this.request(`/v1/accounts/${encodeURIComponent(accountId)}`);
    const body = asRecord(await response.json());
    return {
      account: parseAccount(body.account),
      groups: listOf(body.groups).map(parsePermissionGroup),
    };
  }

  async setAccountDisabled(accountId: string, disabled: boolean, reason?: string): Promise<AccountView> {
    const response = await this.request(`/v1/accounts/${encodeURIComponent(accountId)}/disable`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ disabled, ...(reason ? { reason } : {}) }),
    });
    return parseAccount(asRecord(await response.json()).account);
  }

  async resetAccountPassword(accountId: string, password: string): Promise<void> {
    await this.request(`/v1/accounts/${encodeURIComponent(accountId)}/password-reset`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ password }),
    });
  }

  /**
   * Renames an account (`PATCH /v1/accounts/{id}`, change keel-admin-parity).
   * Display name is the only writable field; username and kind stay put, so this
   * sends exactly that one key and lets the server refuse anything else.
   */
  async updateAccount(accountId: string, displayName: string): Promise<AccountView> {
    const response = await this.request(`/v1/accounts/${encodeURIComponent(accountId)}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ displayName }),
    });
    return parseAccount(asRecord(await response.json()).account);
  }

  async listAccountGroups(accountId: string): Promise<PermissionGroupSummary[]> {
    const response = await this.request(`/v1/accounts/${encodeURIComponent(accountId)}/groups`);
    return listOf(asRecord(await response.json()).groups).map(parsePermissionGroup);
  }

  async addAccountGroup(accountId: string, groupId: string): Promise<void> {
    await this.request(`/v1/accounts/${encodeURIComponent(accountId)}/groups`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ groupId }),
    });
  }

  async removeAccountGroup(accountId: string, groupId: string): Promise<void> {
    await this.request(
      `/v1/accounts/${encodeURIComponent(accountId)}/groups/${encodeURIComponent(groupId)}`,
      { method: "DELETE" },
    );
  }

  async createRole(input: { name: string; instruction: string }): Promise<RoleView> {
    const response = await this.request("/v1/roles", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name: input.name, instruction: input.instruction }),
    });
    return parseRole(asRecord(await response.json()).role);
  }

  async createProfile(input: { accountId: string; roleId: string }): Promise<ProfileView> {
    const response = await this.request("/v1/profiles", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ accountId: input.accountId, roleId: input.roleId }),
    });
    return parseProfile(asRecord(await response.json()).profile);
  }

  async listPermissionGroups(limit = 100): Promise<IdentityPage<PermissionGroupSummary>> {
    const bounded = identityLimitOf(limit);
    const response = await this.request(`/v1/permission-groups?limit=${bounded}`);
    const body = asRecord(await response.json());
    return identityPage<PermissionGroupSummary>(listOf(body.groups).map(parsePermissionGroup), bounded);
  }

  async getPermissionGroup(groupId: string): Promise<PermissionGroupDetail> {
    const response = await this.request(`/v1/permission-groups/${encodeURIComponent(groupId)}`);
    return parsePermissionGroupDetail(await response.json());
  }

  async createPermissionGroup(name: string): Promise<PermissionGroupSummary> {
    const response = await this.request("/v1/permission-groups", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name }),
    });
    return parsePermissionGroup(asRecord(await response.json()).group);
  }

  async renamePermissionGroup(groupId: string, name: string): Promise<PermissionGroupSummary> {
    const response = await this.request(`/v1/permission-groups/${encodeURIComponent(groupId)}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name }),
    });
    return parsePermissionGroup(asRecord(await response.json()).group);
  }

  async deletePermissionGroup(groupId: string): Promise<void> {
    await this.request(`/v1/permission-groups/${encodeURIComponent(groupId)}`, { method: "DELETE" });
  }

  async addPermissionGroupMember(groupId: string, accountId: string): Promise<void> {
    await this.request(`/v1/permission-groups/${encodeURIComponent(groupId)}/members`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ accountId }),
    });
  }

  async removePermissionGroupMember(groupId: string, accountId: string): Promise<void> {
    await this.request(
      `/v1/permission-groups/${encodeURIComponent(groupId)}/members/${encodeURIComponent(accountId)}`,
      { method: "DELETE" },
    );
  }

  async addPermissionGroupGrant(groupId: string, key: string, scope: string): Promise<void> {
    await this.request(`/v1/permission-groups/${encodeURIComponent(groupId)}/grants`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ key, scope }),
    });
  }

  async removePermissionGroupGrant(groupId: string, key: string, scope: string): Promise<void> {
    const query = new URLSearchParams({ scope });
    await this.request(
      `/v1/permission-groups/${encodeURIComponent(groupId)}/grants/${encodeURIComponent(key)}?${query.toString()}`,
      { method: "DELETE" },
    );
  }

  async listBots(limit = 100, includeArchived = false): Promise<IdentityPage<BotView>> {
    const bounded = identityLimitOf(limit);
    const query = new URLSearchParams({ limit: String(bounded) });
    if (includeArchived) query.set("includeArchived", "1");
    const response = await this.request(`/v1/bots?${query.toString()}`);
    const body = asRecord(await response.json());
    return identityPage<BotView>(listOf(body.bots).map(parseBot), bounded);
  }

  async getBot(botId: string): Promise<BotView> {
    const response = await this.request(`/v1/bots/${encodeURIComponent(botId)}`);
    return parseBot(asRecord(await response.json()).bot);
  }

  async createBot(input: CreateBotInput): Promise<BotView> {
    const response = await this.request("/v1/bots", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        ...(input.botId ? { botId: input.botId } : {}),
        name: input.name,
        ...(input.profileId ? { profileId: input.profileId } : {}),
        ...(input.account ? { account: input.account } : {}),
        ...(input.persona ? { persona: input.persona } : {}),
        modelKind: input.modelKind,
        ...(input.defaultModel ? { defaultModel: input.defaultModel } : {}),
        ...(input.defaultReasoning !== undefined ? { defaultReasoning: input.defaultReasoning } : {}),
        ...(input.avatar ? { avatar: input.avatar } : {}),
        ...(input.harness ? { harness: input.harness } : {}),
      }),
    });
    return parseBot(asRecord(await response.json()).bot);
  }

  async updateBot(botId: string, input: UpdateBotInput): Promise<BotView> {
    const response = await this.request(`/v1/bots/${encodeURIComponent(botId)}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        ...(input.name !== undefined ? { name: input.name } : {}),
        ...(input.profileId !== undefined ? { profileId: input.profileId } : {}),
        ...(input.modelKind !== undefined ? { modelKind: input.modelKind } : {}),
        ...(input.defaultModel !== undefined ? { defaultModel: input.defaultModel } : {}),
        // `undefined` leaves the stored level alone; "" clears it (the server's
        // write contract). `avatar: null` clears the stored avatar.
        ...(input.defaultReasoning !== undefined ? { defaultReasoning: input.defaultReasoning } : {}),
        ...(input.avatar !== undefined ? { avatar: input.avatar } : {}),
        ...(input.harness !== undefined ? { harness: input.harness } : {}),
        ...(input.expectedArchived !== undefined ? { expectedArchived: input.expectedArchived } : {}),
      }),
    });
    return parseBot(asRecord(await response.json()).bot);
  }

  async archiveBot(botId: string): Promise<void> {
    await this.request(`/v1/bots/${encodeURIComponent(botId)}/archive`, { method: "POST" });
  }

  /** Invoke a Bot: the server checks `bot.invoke` on that Bot; the Bot then
   * runs with its own Account ∩ Harness permissions (not the caller's). */
  async invokeBot(
    botId: string,
    text: string,
    sessionId?: string,
    requestId?: string,
  ): Promise<{ botId: string; sessionId: string; seq?: number; requestId?: string; deduped?: boolean }> {
    const response = await this.request(`/v1/bots/${encodeURIComponent(botId)}/invoke`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        text,
        ...(sessionId ? { sessionId } : {}),
        ...(requestId ? { requestId } : {}),
      }),
    });
    const body = asRecord(await response.json());
    return {
      botId: String(body.botId ?? botId),
      sessionId: String(body.sessionId ?? ""),
      seq: typeof body.seq === "number" ? body.seq : undefined,
      requestId: typeof body.requestId === "string" ? body.requestId : undefined,
      deduped: body.deduped === true,
    };
  }

  async listBotKeys(botId: string): Promise<BotKeyView[]> {
    const response = await this.request(`/v1/bots/${encodeURIComponent(botId)}/keys`);
    return listOf(asRecord(await response.json()).keys).map(parseBotKey);
  }

  /** Issue a bot credential. The plaintext appears in this answer only; the
   * caller must show it once and never keep it. */
  async issueBotKey(
    botId: string,
    label = "",
    accountId?: string,
  ): Promise<{ key: BotKeyView; plaintext: string; notice: string }> {
    const response = await this.request(`/v1/bots/${encodeURIComponent(botId)}/keys`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ label, ...(accountId ? { accountId } : {}) }),
    });
    const body = asRecord(await response.json());
    return {
      key: parseBotKey(body.key),
      plaintext: String(body.plaintext ?? ""),
      notice: String(body.notice ?? ""),
    };
  }

  async revokeBotKey(botId: string, keyId: string): Promise<void> {
    await this.request(
      `/v1/bots/${encodeURIComponent(botId)}/keys/${encodeURIComponent(keyId)}`,
      { method: "DELETE" },
    );
  }

  async listAccountKeys(accountId: string): Promise<AccountKeyView[]> {
    const response = await this.request(`/v1/accounts/${encodeURIComponent(accountId)}/keys`);
    return listOf(asRecord(await response.json()).keys).map(parseAccountKey);
  }

  /** Issue an account-level service credential. The plaintext appears in this
   * answer only; the caller must show it once and never keep it. */
  async issueAccountKey(accountId: string, label = ""): Promise<IssuedAccountKeyView> {
    const response = await this.request(`/v1/accounts/${encodeURIComponent(accountId)}/keys`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ label }),
    });
    const body = asRecord(await response.json());
    return {
      key: parseAccountKey(body.key),
      plaintext: String(body.plaintext ?? ""),
      notice: String(body.notice ?? ""),
    };
  }

  async revokeAccountKey(accountId: string, keyId: string): Promise<void> {
    await this.request(
      `/v1/accounts/${encodeURIComponent(accountId)}/keys/${encodeURIComponent(keyId)}`,
      { method: "DELETE" },
    );
  }

  async listTeamBots(limit = 100, includeArchived = false): Promise<IdentityPage<TeamBotView>> {
    const bounded = identityLimitOf(limit);
    const query = new URLSearchParams({ limit: String(bounded) });
    if (includeArchived) query.set("includeArchived", "1");
    const response = await this.request(`/v1/team-bots?${query.toString()}`);
    const body = asRecord(await response.json());
    return identityPage<TeamBotView>(listOf(body.teamBots).map(parseTeamBot), bounded);
  }

  async getTeamBot(teamBotId: string): Promise<TeamBotView> {
    const response = await this.request(`/v1/team-bots/${encodeURIComponent(teamBotId)}`);
    return parseTeamBot(asRecord(await response.json()).teamBot);
  }

  async createTeamBot(input: CreateTeamBotInput): Promise<TeamBotView> {
    const response = await this.request("/v1/team-bots", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        ...(input.teamBotId ? { teamBotId: input.teamBotId } : {}),
        name: input.name,
        mission: input.mission,
        ...(input.roster ? { roster: input.roster } : {}),
      }),
    });
    return parseTeamBot(asRecord(await response.json()).teamBot);
  }

  async updateTeamBot(teamBotId: string, input: UpdateTeamBotInput): Promise<TeamBotView> {
    const response = await this.request(`/v1/team-bots/${encodeURIComponent(teamBotId)}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        ...(input.name !== undefined ? { name: input.name } : {}),
        ...(input.mission !== undefined ? { mission: input.mission } : {}),
        ...(input.roster !== undefined ? { roster: input.roster } : {}),
        expectedRevision: input.expectedRevision,
      }),
    });
    return parseTeamBot(asRecord(await response.json()).teamBot);
  }

  /** Replace the roster (CAS on `expectedRevision`); every seat re-checks the
   * caller's `bot.invoke` server-side. */
  async updateTeamBotRoster(
    teamBotId: string,
    roster: UpdateTeamBotInput["roster"],
    expectedRevision: number,
  ): Promise<TeamBotView> {
    const response = await this.request(`/v1/team-bots/${encodeURIComponent(teamBotId)}/roster`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ roster: roster ?? [], expectedRevision }),
    });
    return parseTeamBot(asRecord(await response.json()).teamBot);
  }

  async archiveTeamBot(teamBotId: string): Promise<void> {
    await this.request(`/v1/team-bots/${encodeURIComponent(teamBotId)}/archive`, { method: "POST" });
  }

  async startTeamBot(
    teamBotId: string,
    text?: string,
    sessionId?: string,
    requestId?: string,
  ): Promise<{ teamBotId: string; captainBotId: string; sessionId: string; seq?: number; requestId?: string; deduped?: boolean }> {
    const response = await this.request(`/v1/team-bots/${encodeURIComponent(teamBotId)}/start`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        ...(text ? { text } : {}),
        ...(sessionId ? { sessionId } : {}),
        ...(requestId ? { requestId } : {}),
      }),
    });
    const body = asRecord(await response.json());
    return {
      teamBotId: String(body.teamBotId ?? teamBotId),
      captainBotId: String(body.captainBotId ?? ""),
      sessionId: String(body.sessionId ?? ""),
      seq: typeof body.seq === "number" ? body.seq : undefined,
      requestId: typeof body.requestId === "string" ? body.requestId : undefined,
      deduped: body.deduped === true,
    };
  }

  // ---- resource sharing (A6) ---------------------------------------------

  async listShares(kind: ShareResourceKind, resourceId: string): Promise<ShareView[]> {
    const response = await this.request(sharePath(kind, resourceId));
    const body = asRecord(await response.json());
    return listOf(body.shares).flatMap((item) => {
      const share = parseShareView(item);
      return share ? [share] : [];
    });
  }

  async addShare(kind: ShareResourceKind, resourceId: string, input: ShareInput): Promise<ShareWriteResult> {
    const response = await this.request(sharePath(kind, resourceId), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
    });
    return shareWriteOf(await response.json());
  }

  /** Revoke is a POST with the tuple as its body (no DELETE body). */
  async revokeShare(kind: ShareResourceKind, resourceId: string, input: ShareInput): Promise<ShareWriteResult> {
    const response = await this.request(`${sharePath(kind, resourceId)}/revoke`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(input),
    });
    return shareWriteOf(await response.json());
  }

  // ---- profiles & roles (the Bot page's identity facts) -------------------

  /** `GET /v1/profiles` — a Profile is (Account + Role); the Bot page reads it
   * to name the Bot's owner and persona. A caller without `profile.read` gets
   * the server's 403 and the page falls back to the Bot's own accountId. */
  async listProfiles(limit = 100): Promise<IdentityPage<ProfileView>> {
    const bounded = identityLimitOf(limit);
    const response = await this.request(`/v1/profiles?limit=${bounded}`);
    const body = asRecord(await response.json());
    return identityPage<ProfileView>(listOf(body.profiles).map(parseProfile), bounded);
  }

  async getProfile(profileId: string): Promise<ProfileView> {
    const response = await this.request(`/v1/profiles/${encodeURIComponent(profileId)}`);
    return parseProfile(asRecord(await response.json()).profile);
  }

  /** `GET /v1/roles` — the persona documents a Profile points at. A Role never
   * grants authority; the page only shows its name/instruction. */
  async listRoles(limit = 100): Promise<IdentityPage<RoleView>> {
    const bounded = identityLimitOf(limit);
    const response = await this.request(`/v1/roles?limit=${bounded}`);
    const body = asRecord(await response.json());
    return identityPage<RoleView>(listOf(body.roles).map(parseRole), bounded);
  }

  // ---- the run projection's reads -----------------------------------------

  /** One session's ledger events. The run page reads them for tool results,
   * usage and the final stop reason; the events are the server's, never a
   * reconstruction. */
  async sessionEvents(sessionId: string, limit = 500): Promise<SessionEventView[]> {
    const bounded = Math.min(1000, Math.max(1, Math.floor(limit)));
    const response = await this.request(
      `/v1/sessions/${encodeURIComponent(sessionId)}/events?after=0&limit=${bounded}`,
    );
    const body = asRecord(await response.json());
    return listOf(body.events)
      .flatMap((row) => {
        const event = parseSessionEvent(row);
        return event ? [event] : [];
      })
      .sort((left, right) => left.seq - right.seq);
  }

  /** `GET /v1/subagents` — the spawned/forked child runs, optionally under one
   * parent session. The list is relation-filtered by the server; a child the
   * caller cannot read is not returned. */
  async listSubagents(parentSessionId?: string, limit = 200): Promise<SubagentView[]> {
    // The server bounds this read to 1..200.
    const bounded = Math.min(200, Math.max(1, Math.floor(limit)));
    const query = new URLSearchParams({ limit: String(bounded) });
    if (parentSessionId) query.set("parentSessionId", parentSessionId);
    const response = await this.request(`/v1/subagents?${query.toString()}`);
    const body = asRecord(await response.json());
    return listOf(body.subagents).flatMap((row) => {
      const record = parseSubagent(row);
      return record ? [record] : [];
    });
  }

  /** `GET /v1/subagents?rootSessionId=` — the durable spawn-link tree. The
   * in-process registry is cold after a restart; these rows survive. The server
   * bounds this read to 1..200. */
  async listSubagentTree(rootSessionId: string, limit = 200): Promise<SubagentView[]> {
    const bounded = Math.min(200, Math.max(1, Math.floor(limit)));
    const query = new URLSearchParams({ rootSessionId, limit: String(bounded) });
    const response = await this.request(`/v1/subagents?${query.toString()}`);
    const body = asRecord(await response.json());
    return listOf(body.subagents).flatMap((row) => {
      const record = parseSubagent(row);
      return record ? [record] : [];
    });
  }

  /** `POST /v1/sessions/{id}/stop` — the run page's durable stop. The request
   * carries its own id; a deployment without the stop engine answers 503 and the
   * page prints that instead of pretending the run stopped. */
  async cancelSession(sessionId: string): Promise<SessionCancelView> {
    const response = await this.request(`/v1/sessions/${encodeURIComponent(sessionId)}/stop`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ requestId: newStopRequestId(), scope: "session_subtree", reason: "run page: stop" }),
    });
    return parseSessionCancel(await response.json());
  }

  /** `POST /v1/subagents/{id}/cancel` — one child's session_subtree. The path
   * child is the authorizing resource; the parent session is no longer a query
   * parameter. A repeat of the same request id returns the same stop. */
  async cancelSubagent(sessionId: string, _parentSessionId: string, reason = ""): Promise<SessionCancelView> {
    const response = await this.request(`/v1/subagents/${encodeURIComponent(sessionId)}/cancel`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ requestId: newStopRequestId(), reason }),
    });
    return parseSessionCancel(await response.json());
  }

  /** `POST /v1/sessions/{id}/resume` — requeue the same child session. A
   * terminal/already-running answer is returned as the server's own outcome. */
  async resumeSubagent(
    parentSessionId: string,
    sessionId: string,
    requestId = "",
    reason = "",
  ): Promise<SubagentResumeView> {
    const response = await this.request(`/v1/sessions/${encodeURIComponent(parentSessionId)}/resume`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ sessionId, requestId, reason }),
    });
    return parseSubagentResume(asRecord(await response.json()).resume);
  }

  /** `GET /v1/audit/events` — the audit ledger's read projection. The route is
   * the intended contract (A4.4a draws the page; the server slice lands with
   * it); until a deployment serves it the request answers the default-deny 404
   * and the caller renders its 待接入 state. No row is ever synthesized here.
   * `since`/`kind`/`result` narrow the ledger; `limit` is bounded like every
   * other identity listing. */
  async listAuditEvents(query: AuditQuery = {}): Promise<IdentityPage<AuditEventView>> {
    const bounded = identityLimitOf(query.limit ?? 100);
    const params = new URLSearchParams({ limit: String(bounded) });
    if (query.since) params.set("since", query.since);
    if (query.kind) params.set("kind", query.kind);
    if (query.result) params.set("result", query.result);
    const response = await this.request(`/v1/audit/events?${params.toString()}`);
    const body = asRecord(await response.json());
    return identityPage<AuditEventView>(
      listOf(body.events).flatMap((item) => {
        const event = parseAuditEvent(item);
        return event ? [event] : [];
      }),
      bounded,
    );
  }
}

/** The API's listing bound: 1..500, default 100 (server defaults agree). */
const identityLimitOf = (limit: number): number => {
  if (!Number.isFinite(limit)) return 100;
  return Math.min(500, Math.max(1, Math.floor(limit)));
};

export class HttpEventSource implements EventSource {
  private readonly http: KeelHttp;
  readonly sessionId: string;

  constructor(http: KeelHttp, sessionId: string) {
    this.http = http;
    this.sessionId = sessionId;
  }

  async list(after: number, limit = 500): Promise<WireEvent[]> {
    const response = await this.http.request(
      `/v1/sessions/${encodeURIComponent(this.sessionId)}/events?after=${after}&limit=${limit}`,
    );
    const body = (await response.json()) as { events?: unknown[] };
    return (body.events ?? [])
      .map((row) => {
        const event = row as { seq?: number; kind?: string; payload?: unknown };
        return {
          seq: Number(event.seq ?? 0),
          kind: String(event.kind ?? "message"),
          payload: event.payload,
        };
      })
      .filter((event) => Number.isFinite(event.seq) && event.seq > 0)
      .sort((a, b) => a.seq - b.seq);
  }

  /** Turn-aligned range page (jixoai/keel#681): GET /events/range streams
   * SSE frames and ends with a terminal `event: range` metadata frame. The
   * page resolves once the SSE body ends. */
  async range(req: { before?: number; after?: number; turns?: number }): Promise<{
    events: WireEvent[];
    nextBeforeSeq: number;
    nextAfterSeq: number;
    hasOlder: boolean;
    hasNewer: boolean;
    firstOrdinal?: number;
    lastOrdinal?: number;
  }> {
    const query = new URLSearchParams();
    if (req.before !== undefined && req.before > 0) query.set("before", String(req.before));
    if (req.after !== undefined && req.after > 0) query.set("after", String(req.after));
    if (req.turns !== undefined && req.turns > 0) query.set("turns", String(req.turns));
    let response: Response;
    try {
      response = await this.http.request(
        `/v1/sessions/${encodeURIComponent(this.sessionId)}/events/range?${query.toString()}`,
        { headers: { Accept: "text/event-stream" } },
      );
    } catch (error) {
      // A server from before the range endpoint (or a test stub that only
      // mounts /events) answers 404/405/501: fall back to one bounded list
      // page so windowed attach still opens the session instead of failing.
      if (
        error instanceof KeelApiError &&
        (error.status === 404 || error.status === 405 || error.status === 501)
      ) {
        const limit = req.turns && req.turns > 0 ? req.turns : 100;
        const events = await this.list(req.after && req.after > 0 ? req.after : 0, limit);
        return {
          events,
          nextBeforeSeq: events.length ? events[0]!.seq : 0,
          nextAfterSeq: events.length ? events[events.length - 1]!.seq : 0,
          hasOlder: false,
          hasNewer: false,
        };
      }
      throw error;
    }
    const body = response.body;
    if (!body) {
      throw new KeelApiError(500, "range response has no body");
    }
    const events: WireEvent[] = [];
    let meta: {
      nextBeforeSeq?: number;
      nextAfterSeq?: number;
      hasOlder?: boolean;
      hasNewer?: boolean;
      firstOrdinal?: number;
      lastOrdinal?: number;
    } = {};
    await this.pumpRange(body, {
      onEvent: (event) => events.push(event),
      onRange: (next) => {
        meta = next;
      },
    });
    events.sort((a, b) => a.seq - b.seq);
    return {
      events,
      nextBeforeSeq: meta.nextBeforeSeq ?? (events.length ? events[0]!.seq : 0),
      nextAfterSeq: meta.nextAfterSeq ?? (events.length ? events[events.length - 1]!.seq : 0),
      hasOlder: meta.hasOlder === true,
      hasNewer: meta.hasNewer === true,
      ...(typeof meta.firstOrdinal === "number" && meta.firstOrdinal > 0 ? { firstOrdinal: meta.firstOrdinal } : {}),
      ...(typeof meta.lastOrdinal === "number" && meta.lastOrdinal > 0 ? { lastOrdinal: meta.lastOrdinal } : {}),
    };
  }

  /** Parses the /events/range SSE body (same frame syntax as the live
   * stream; the terminal `event: range` frame carries metadata, no id). */
  private async pumpRange(
    body: ReadableStream<Uint8Array>,
    handlers: {
      onEvent: (event: WireEvent) => void;
      onRange: (meta: { nextBeforeSeq?: number; nextAfterSeq?: number; hasOlder?: boolean; hasNewer?: boolean; firstOrdinal?: number; lastOrdinal?: number }) => void;
    },
  ): Promise<void> {
    const reader = body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    const handle = (frame: string) => {
      let id = "";
      let name = "message";
      const data: string[] = [];
      for (const line of frame.split("\n")) {
        if (!line || line.startsWith(":")) continue;
        const colon = line.indexOf(":");
        const field = colon >= 0 ? line.slice(0, colon) : line;
        const value = colon >= 0 ? line.slice(colon + 1).replace(/^ /, "") : "";
        if (field === "id") id = value;
        else if (field === "event") name = value;
        else if (field === "data") data.push(value);
      }
      if (!data.length) return;
      const raw = data.join("\n");
      if (name === "range") {
        try {
          handlers.onRange(JSON.parse(raw) as Record<string, unknown>);
        } catch {
          /* a malformed metadata frame leaves defaults */
        }
        return;
      }
      let payload: unknown = raw;
      try {
        payload = JSON.parse(raw);
      } catch {
        /* keep the raw string */
      }
      const seq = Number(id);
      if (!Number.isFinite(seq) || seq <= 0) return;
      handlers.onEvent({ seq, kind: name, payload });
    };
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        buffer = buffer.replace(/\r\n/g, "\n");
        let boundary = buffer.indexOf("\n\n");
        while (boundary >= 0) {
          handle(buffer.slice(0, boundary));
          buffer = buffer.slice(boundary + 2);
          boundary = buffer.indexOf("\n\n");
        }
      }
      if (buffer.trim()) handle(buffer);
    } finally {
      try {
        reader.releaseLock();
      } catch {
        /* already released */
      }
    }
  }

  stream(opts: {
    after: number;
    partials?: boolean;
    onEvent: (e: WireEvent) => void;
    onPartial?: (p: { text: string; turnId?: string }) => void;
    onState: (s: ConnectionState["status"]) => void;
  }): () => void {
    let stopped = false;
    let cursor = opts.after;
    let attempt = 0;
    // A 404 from the stream route is not proof that the session is gone: the
    // session may have been committed a moment ago, and a proxy in front of the
    // server can answer before the row is visible. The request is an idempotent
    // GET, so a bounded number of retries is safe — and it is what keeps a
    // transient miss from terminating the live channel for the rest of the
    // session (a "closed" stream never re-subscribes).
    let notFoundRetries = 0;
    const maxNotFoundRetries = 3;
    let controller: AbortController | null = null;
    let retryTimer: number | undefined;
    // One accumulation per subscription, not per connection: a reconnect in
    // the middle of a turn resumes the same text, and only a committed
    // boundary starts a new one (see `partial-stream.ts`).
    const partials = new PartialAccumulator();
    const emitPartial = (frame: PartialFramePayload) => {
      const next = partials.apply(frame);
      if (next) opts.onPartial?.(next);
    };

    const schedule = () => {
      if (stopped) return;
      const delay = Math.min(8000, 400 * Math.pow(1.7, attempt));
      attempt += 1;
      opts.onState("reconnecting");
      retryTimer = setTimeout(connect, delay) as unknown as number;
    };

    const connect = async () => {
      if (stopped) return;
      controller = new AbortController();
      const query = new URLSearchParams({ after: String(cursor) });
      if (opts.partials) query.set("partials", "1");
      const headers: Record<string, string> = { Accept: "text/event-stream" };
      if (cursor > 0) headers["Last-Event-ID"] = String(cursor);
      opts.onState(attempt === 0 ? "connecting" : "reconnecting");
      try {
        // The injected transport, like every other call: a test (or a host with
        // its own fetch) must be able to drive the stream too, and reading the
        // global here silently bypassed it.
        const response = await this.http.transport()(
          this.http.url(`/v1/sessions/${encodeURIComponent(this.sessionId)}/events/stream?${query.toString()}`),
          { headers, signal: controller.signal },
        );
        if (!response.ok) {
          const message = await readError(response);
          if (response.status === 404 && notFoundRetries < maxNotFoundRetries) {
            notFoundRetries += 1;
            schedule();
            return;
          }
          if (!retryable(response.status)) {
            stopped = true;
            opts.onState("closed");
            throw new KeelApiError(response.status, message);
          }
          schedule();
          return;
        }
        notFoundRetries = 0;
        if (!response.body) {
          schedule();
          return;
        }
        attempt = 0;
        opts.onState("open");
        await this.pump(response.body, {
          onEvent: (event) => {
            if (event.seq > cursor) cursor = event.seq;
            // A committed answer, or the run's end (finished or failed),
            // closes the text the partials were building: the next delta
            // starts a new message.
            if (
              event.kind === "assistant.message" ||
              event.kind === "run.finished" ||
              event.kind === "run.failed"
            ) {
              partials.reset();
            }
            opts.onEvent(event);
          },
          onPartial: emitPartial,
          onState: opts.onState,
        });
        if (stopped) return;
        // A normal end (a drain frame, a proxy closing): resume from the
        // cursor; the server replays what we missed.
        schedule();
      } catch (error) {
        if (stopped) return;
        if (error instanceof KeelApiError && !retryable(error.status)) {
          stopped = true;
          opts.onState("closed");
          return;
        }
        schedule();
      }
    };

    void connect();
    return () => {
      stopped = true;
      controller?.abort();
      if (retryTimer !== undefined) clearTimeout(retryTimer);
      opts.onState("closed");
    };
  }

  /** Reads an SSE body, splitting frames on blank lines. */
  private async pump(
    body: ReadableStream<Uint8Array>,
    handlers: {
      onEvent: (event: WireEvent) => void;
      onPartial?: (p: PartialFramePayload) => void;
      onState: (s: ConnectionState["status"]) => void;
    },
  ): Promise<void> {
    const reader = body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        buffer = buffer.replace(/\r\n/g, "\n");
        let boundary = buffer.indexOf("\n\n");
        while (boundary >= 0) {
          const frame = buffer.slice(0, boundary);
          buffer = buffer.slice(boundary + 2);
          this.frame(frame, handlers);
          boundary = buffer.indexOf("\n\n");
        }
      }
      // A final frame without its blank line (a proxy cut the stream).
      if (buffer.trim()) this.frame(buffer, handlers);
    } finally {
      try {
        reader.releaseLock();
      } catch {
        /* already released */
      }
    }
  }

  private frame(
    text: string,
    handlers: {
      onEvent: (event: WireEvent) => void;
      onPartial?: (p: PartialFramePayload) => void;
    },
  ) {
    let id = "";
    let name = "message";
    const data: string[] = [];
    for (const line of text.split("\n")) {
      if (!line || line.startsWith(":")) continue;
      const colon = line.indexOf(":");
      const field = colon >= 0 ? line.slice(0, colon) : line;
      const value = colon >= 0 ? line.slice(colon + 1).replace(/^ /, "") : "";
      if (field === "id") id = value;
      else if (field === "event") name = value;
      else if (field === "data") data.push(value);
    }
    if (!data.length) return;
    const raw = data.join("\n");
    if (name === "partial" || name === "partials" || name === "assistant.partial") {
      let parsed: unknown = raw;
      try {
        parsed = JSON.parse(raw);
      } catch {
        /* plain text */
      }
      // The server's frames carry a token suffix (`{type, delta}`); the
      // accumulator is what turns them into the engine's whole-text contract.
      // `frame` only parses; `stream` owns the per-subscription accumulation.
      if (typeof parsed === "string") {
        handlers.onPartial?.({ text: parsed });
      } else if (parsed && typeof parsed === "object") {
        handlers.onPartial?.(parsed as PartialFramePayload);
      }
      return;
    }
    let payload: unknown = raw;
    try {
      payload = JSON.parse(raw);
    } catch {
      /* keep the raw string */
    }
    const seq = Number(id);
    if (!Number.isFinite(seq) || seq <= 0) return;
    handlers.onEvent({ seq, kind: name, payload });
  }
}

export class HttpCommands implements UiCommands {
  private readonly http: KeelHttp;
  readonly sessionId: string;

  constructor(http: KeelHttp, sessionId: string) {
    this.http = http;
    this.sessionId = sessionId;
  }

  async send(text: string, opts: SendOptions): Promise<void> {
    await this.sendWithAttachments(text, opts);
  }

  async sendWithAttachments(text: string, opts: SendOptions): Promise<void> {
    const response = await this.http.request(`/v1/sessions/${encodeURIComponent(this.sessionId)}/input`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        text,
        requestId: opts.requestId,
        delivery: opts.delivery,
        ...(opts.attachments?.length ? { attachments: opts.attachments } : {}),
        // The session's model selection travels as the input's own fact; an
        // absent selection means "the tenant default" (the server decides).
        ...(opts.selection ? { selection: opts.selection } : {}),
      }),
    });
    if (!opts.onQueued) return;
    // A queued admission is a 202 with a `queued` block; report it so the
    // session row says 排队中 (with position/ETA) instead of "ready". A body
    // without the block (200/201) simply carries no queue fact.
    try {
      const queued = parseQueueFacts(await response.json());
      if (!queued) return;
      opts.onQueued(queued);
    } catch {
      /* an empty or non-JSON body carries no queue fact */
    }
  }

  async stop(): Promise<void> {
    await this.http.request(`/v1/sessions/${encodeURIComponent(this.sessionId)}/stop`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ requestId: newStopRequestId(), scope: "session_subtree", reason: "surface: stop" }),
    });
  }

  async answerDecision(
    decisionId: string,
    answer: string,
    text?: string,
    extra?: { questionId?: string; skip?: boolean },
  ): Promise<void> {
    const body: Record<string, unknown> = extra?.skip
      ? { skip: true }
      : text
        ? { optionId: answer || undefined, text }
        : { optionId: answer };
    if (extra?.questionId) body.questionId = extra.questionId;
    await this.http.request(
      `/v1/sessions/${encodeURIComponent(this.sessionId)}/decisions/${encodeURIComponent(decisionId)}`,
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        // The answer route decodes with DisallowUnknownFields: an extra
        // `answer` field made every approval card answer a 400, so the option
        // id is the whole body (free text goes in `text`, which no card uses).
        // questionId targets one question of a multi-question decision; skip
        // records a deliberate empty answer.
        body: JSON.stringify(body),
      },
    );
  }

  async upload(file: Blob): Promise<{ fileId: string }> {
    const response = await this.http.request("/v1/files", {
      method: "POST",
      headers: { "Content-Type": file.type || "application/octet-stream" },
      body: file,
    });
    const body = (await response.json()) as { fileId?: string };
    if (!body.fileId) throw new KeelApiError(500, "上传没有返回 fileId");
    return { fileId: body.fileId };
  }
}

/** Normalize one `GET /v1/models/catalog` result. Facts stay absent when the
 * server omitted them; booleans stay real booleans; the ready config is kept
 * verbatim as an opaque JSON object. */
function modelCatalogResultOf(body: Record<string, unknown>): ModelCatalogLookupResult {
  const factsRecord = asRecord(body.facts);
  const stringList = (value: unknown): string[] | undefined =>
    Array.isArray(value) ? value.filter((item): item is string => typeof item === "string") : undefined;
  const boolOf = (value: unknown): boolean | undefined => (typeof value === "boolean" ? value : undefined);
  const effort = asRecord(factsRecord.reasoningEffort);
  const budget = asRecord(factsRecord.reasoningBudget);
  const pricingRecord = asRecord(factsRecord.pricing);
  const pricing = Object.keys(pricingRecord).length > 0
    ? {
        currency: typeof pricingRecord.currency === "string" ? pricingRecord.currency : undefined,
        input: numberOr(pricingRecord.input, -1) >= 0 ? numberOr(pricingRecord.input, 0) : undefined,
        output: numberOr(pricingRecord.output, -1) >= 0 ? numberOr(pricingRecord.output, 0) : undefined,
        cacheRead: numberOr(pricingRecord.cacheRead, -1) >= 0 ? numberOr(pricingRecord.cacheRead, 0) : undefined,
        cacheWrite: numberOr(pricingRecord.cacheWrite, -1) >= 0 ? numberOr(pricingRecord.cacheWrite, 0) : undefined,
        free: pricingRecord.free === true ? true : undefined,
        notes: typeof pricingRecord.notes === "string" ? pricingRecord.notes : undefined,
      }
    : undefined;
  const facts: ModelCatalogFacts | undefined = Object.keys(factsRecord).length > 0
    ? {
        contextWindow: numberOr(factsRecord.contextWindow, 0) > 0 ? numberOr(factsRecord.contextWindow, 0) : undefined,
        maxOutput: numberOr(factsRecord.maxOutput, 0) > 0 ? numberOr(factsRecord.maxOutput, 0) : undefined,
        inputModalities: stringList(factsRecord.inputModalities),
        outputModalities: stringList(factsRecord.outputModalities),
        reasoning: boolOf(factsRecord.reasoning),
        toolCall: boolOf(factsRecord.toolCall),
        structuredOutput: boolOf(factsRecord.structuredOutput),
        webSearch: boolOf(factsRecord.webSearch),
        systemMessages: boolOf(factsRecord.systemMessages),
        midConversationSystemMessages: boolOf(factsRecord.midConversationSystemMessages),
        reasoningModes: stringList(factsRecord.reasoningModes),
        reasoningEffort: Array.isArray(effort.values) || typeof effort.default === "string"
          ? {
              values: stringList(effort.values) ?? [],
              default: typeof effort.default === "string" ? effort.default : undefined,
              mandatory: boolOf(effort.mandatory),
            }
          : undefined,
        reasoningBudget: numberOr(budget.min, 0) > 0 || numberOr(budget.max, 0) > 0
          ? {
              min: numberOr(budget.min, 0) > 0 ? numberOr(budget.min, 0) : undefined,
              max: numberOr(budget.max, 0) > 0 ? numberOr(budget.max, 0) : undefined,
            }
          : undefined,
        pricing,
        avgCacheHitRatePct: typeof factsRecord.avgCacheHitRatePct === "number" ? factsRecord.avgCacheHitRatePct : undefined,
        subcategories: stringList(factsRecord.subcategories),
        sources: stringList(factsRecord.sources),
      }
    : undefined;
  const sourceRecord = asRecord(body.source);
  const source = Object.keys(sourceRecord).length > 0
    ? {
        source: typeof sourceRecord.source === "string" ? sourceRecord.source : undefined,
        release: typeof sourceRecord.release === "string" ? sourceRecord.release : undefined,
        commit: typeof sourceRecord.commit === "string" ? sourceRecord.commit : undefined,
        sha256: typeof sourceRecord.sha256 === "string" ? sourceRecord.sha256 : undefined,
      }
    : undefined;
  const matched = body.matched === true;
  return {
    query: typeof body.query === "string" ? body.query : "",
    modelId: typeof body.modelId === "string" ? body.modelId : "",
    providerId: typeof body.providerId === "string" ? body.providerId : undefined,
    displayName: typeof body.displayName === "string" ? body.displayName : undefined,
    family: typeof body.family === "string" ? body.family : undefined,
    kind: typeof body.kind === "string" ? body.kind : undefined,
    matched,
    matchedBy: matched && typeof body.matchedBy === "string" ? body.matchedBy : undefined,
    confidence: matched && typeof body.confidence === "string" ? body.confidence : undefined,
    approximate: matched && body.approximate === true ? true : false,
    kindMatched: matched && body.kindMatched === true,
    iconName: typeof body.iconName === "string" ? body.iconName : undefined,
    iconMarkKind: typeof body.iconMarkKind === "string" ? body.iconMarkKind : undefined,
    iconLicense: typeof body.iconLicense === "string" ? body.iconLicense : undefined,
    facts,
    config: matched && Object.keys(asRecord(body.config)).length > 0 ? asRecord(body.config) : undefined,
    source,
  };
}
