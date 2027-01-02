// Keel UI ↔ headless contract.
//
// The single source of truth is `packages/chat-surface/src/types.ts` (frozen;
// another agent owns its implementation). This module only re-exports the
// types so every screen imports them from one place, and adds the few
// UI-side shapes the contract does not cover (session list rows, attachment
// chips, the extended command set). None of this changes the frozen contract.
export type {
  CommandInvocationView,
  ConversationView,
  ConnectionState,
  DecisionAnswerView,
  DecisionOptionView,
  DecisionQuestionView,
  DecisionView,
  Delivery,
  EventSource,
  InputEditPayload,
  InputView,
  InputWithdrawPayload,
  PendingInputView,
  PendingInputsView,
  QueueItemView,
  RunSummary,
  SurfaceCommands,
  SurfaceEngine,
  TextCitationView,
  ToolCallView,
  TurnOrigin,
  TurnStatus,
  TurnView,
  UnknownAttachmentView,
  WebSearchResultView,
  WebSearchView,
  WireEvent,
  WorkSegment,
} from "../../../packages/chat-surface/src/types";

import type {
  DecisionAnswerView,
  DecisionQuestionView,
  DecisionView,
  Delivery,
  EventSource,
  PendingInputView,
  PendingInputsView,
  SurfaceCommands,
  WireEvent,
} from "../../../packages/chat-surface/src/types";
import type { UpdateStatus } from "./update";

/** Turn-aligned range paging capability (jixoai/keel#681): an EventSource
 * that can serve the `/events/range` SSE protocol. The frozen
 * `packages/chat-surface/src/types.ts` EventSource stays unchanged; this UI
 * extension is structural, so implementing it needs no contract change. */
export interface PagedEventSource extends EventSource {
  range(req: { before?: number; after?: number; turns?: number }): Promise<{
    events: WireEvent[];
    nextBeforeSeq: number;
    nextAfterSeq: number;
    hasOlder: boolean;
    hasNewer: boolean;
    firstOrdinal?: number;
    lastOrdinal?: number;
  }>;
}

/** The queue block a 202 admission carries (POST input/retry/run). position is
 * 1-based; etaSeconds is null when there is no observed history. */
export interface QueueFacts {
  position: number;
  etaKnown: boolean;
  etaSeconds: number | null;
  groupId?: string;
}

/** The body of `POST /v1/sessions/{id}/decisions/{decisionId}/deadline`.
 * `seconds` is required for `extend`; `requestId` makes that write idempotent
 * (pause/resume are naturally idempotent but carry one too, for audit). */
export interface DecisionDeadlineAdjustment {
  mode: "pause" | "resume" | "extend";
  seconds?: number;
  requestId?: string;
}

/** The decision stream's connection state. `unavailable` is the fallback
 * trigger: the parked-window journal poll runs until the stream is `live`. */
export type DecisionStreamState =
  | "connecting"
  | "live"
  | "reconnecting"
  | "unavailable"
  | "closed";

/** Why a stream stopped being usable (`closed` is the caller's own stop). */
export type DecisionStreamOfflineReason =
  | "permission"
  | "unsupported"
  | "saturated"
  | "failed"
  | "stopped";

export interface DecisionStreamStateDetail {
  /** The HTTP status behind `unavailable` (401/403/404/501/503), when known. */
  status?: number;
  reason?: DecisionStreamOfflineReason;
}

/** One `decisions.snapshot` frame: replacement state, never a cursor step.
 * `epoch` names the server stream instance; an epoch change resets the client's
 * applied rows and deadline map. */
export interface DecisionStreamSnapshot {
  epoch: string;
  decisions: DecisionView[];
}

/** One named `decision.*` frame. `cursor` is the SSE `id` verbatim
 * (`<epoch>:<seq>` on the product wire; a legacy numeric id is still passed
 * through), `type` the suffix (`opened`, `answered`, `question_answered`, ...). */
export interface DecisionStreamFrame {
  cursor: string | null;
  epoch: string | null;
  type: string;
  decision: DecisionView;
}

export interface DecisionStreamHandlers {
  onSnapshot(snapshot: DecisionStreamSnapshot): void;
  onEvent(frame: DecisionStreamFrame): void;
  onState(state: DecisionStreamState, detail?: DecisionStreamStateDetail): void;
}

/** A row of `GET /v1/sessions`. */
export interface SessionBotSummary {
  id: string;
  name: string;
  title: string;
  accountId?: string;
  avatar?: import("./identity").BotAvatar;
}

export interface SessionProjectChip {
  projectId: string;
  name: string;
  logo?: unknown;
  archived?: boolean;
}

export interface SessionSummary {
  sessionId: string;
  createdAt?: string;
  updatedAt?: string;
  lastUserMessageAt?: string;
  latestSessionCreatedAt?: string;
  bot?: SessionBotSummary;
  projectChips?: SessionProjectChip[];
  lastSeq?: number;
  runStatus?: string;
  lastMessageAt?: string;
  /** The last admission's queue fact, kept until the run starts; `runStatus`
   * alone says "queued" but not the position or ETA. */
  queue?: QueueFacts;
  /** Optional enrichments (the API may add them; the client falls back to
   * loading the last events of a session). */
  title?: string;
  lastMessage?: string;
  /** The session's newest turn is parked on an open decision. Derived from the
   * ledger (the tail's last decision event), so the list badge and the
   * conversation agree on one fact. */
  pendingDecision?: boolean;
  /** The account named by the session's owner relation (the Bot's Account, or
   * the creator for an account-owned session). */
  ownerAccountId?: string;
  /** The initiator, which may differ from the owner. */
  createdByAccountId?: string;
  /** The owner's display name, for 「由 X 共享」. */
  ownerDisplayName?: string;
  /** The owner has shared this session with at least one viewer/editor. */
  shared?: boolean;
  /** This session is visible to the caller through a share (its owner is
   * another account). Computed by the server against the caller. */
  sharedWithMe?: boolean;
  /** Durable read-only lock (change keel-session-freeze). A frozen session
   * stays in the list and readable; it only refuses content writes. */
  frozen?: boolean;
  frozenAt?: string;
  frozenByAccountId?: string;
  frozenByDisplayName?: string;
  freezeReason?: string;
}

/** The per-session access mode (change keel-composer-model-context-access,
 * #745): who answers tool confirmations for this session.
 *   ask  — every confirmation goes to a human (default);
 *   auto — non-destructive confirmations are auto-allowed;
 *   full — guardian/destructive confirmations are auto-allowed under hard
 *          policy denies. */
export type SessionAccessMode = "ask" | "auto" | "full";

/** `PATCH /v1/sessions/{id}/access-mode` answer. Repeating the stored mode
 * answers `changed: false` and writes no audit row. */
export interface SessionAccessModeResult {
  sessionId?: string;
  accessMode: SessionAccessMode;
  changed?: boolean;
}

/** The freeze projection shared by the session list, the open-session read and
 * the freeze/unfreeze actions. A frozen session is read-only, never hidden. */
export interface SessionFreezeState {
  frozen: boolean;
  frozenAt?: string;
  frozenByAccountId?: string;
  frozenByDisplayName?: string;
  freezeReason?: string;
}

/** `POST /v1/sessions/{id}/freeze` / `unfreeze` answer. Repeating the state
 * already in force returns `changed: false` and writes no event. */
export interface SessionFreezeResult extends SessionFreezeState {
  sessionId?: string;
  changed?: boolean;
}

/** A failed turn the composer's error banner is showing (change
 * keel-workspace-polish C6). `retryable` is false when there is no committed
 * input to re-ask (a send that never reached the ledger). */
export interface TurnErrorState {
  sessionId: string;
  turnId?: string;
  text: string;
  retryable: boolean;
}

/** A conversation's scroll memory: the reader's intent (following the tail or
 * reading somewhere above) plus the offset the intent was last seen at. */
export interface ScrollState {
  intent: "following" | "detached";
  offset: number;
}

/** The answer to `POST /v1/sessions/{id}/retry`. */
export interface RetryResult {
  created: boolean;
  seq: number;
  requestId: string;
  /** The retried input may itself be queued behind a full group; the server
   * then answers 202 with the same queue block as input/run. */
  queue?: QueueFacts;
}

/** An attachment shown in the conversation (uploaded by the composer). */
export interface AttachmentRef {
  fileId?: string;
  name: string;
  mime?: string;
  size?: number;
  /** A blob: or https: URL, when the platform can show it. */
  url?: string;
}

/** What kind of thing an attachment is, classified by the blob's MIME (the
 * authority; the display name is consulted only when the record has none). */
export type AttachmentKind = "image" | "pdf" | "audio" | "video" | "file";

/** The blob's thumbnail lifecycle. `none` is a terminal "no thumbnail was
 * generated"; `failed` is a terminal failure and must not be retried by the
 * UI in a loop. */
export type AttachmentThumbStatus = "pending" | "ready" | "failed" | "none";

/** The attempt's transport form. Delivered by the message projection; the
 * server currently reports `native: false` with a reason because the attempt
 * result is not stored with the message (see the change's design §11). */
export interface AttachmentDelivery {
  native: boolean;
  reason?: string;
}

/** `GET /v1/sessions/{id}/attachments/{fileId}/part?seq=` — the canonical
 * read-only attachment projection (change keel-plugin-attachment, task 3.1).
 * Metadata and same-origin URLs only: no bytes, base64, CAS path, tenant
 * header or credential ever appears here. */
export interface AttachmentPart {
  fileId: string;
  name?: string;
  /** The blob record's normalised MIME (authoritative). */
  mime: string;
  size: number;
  kind: AttachmentKind;
  width?: number;
  height?: number;
  thumbStatus: AttachmentThumbStatus;
  /** Same-origin `/v1/files/{id}/thumbnail`, only when `thumbStatus=ready`. */
  thumbnailUrl?: string;
  /** Same-origin `/v1/files/{id}`. */
  downloadUrl: string;
  delivery: AttachmentDelivery;
}

/** One model identity: the tenant default selection, or a session's own input
 * fact. It carries no endpoint or credential data — those are resolved from
 * the tenant's configuration. */
export interface ModelSelection {
  providerId?: string;
  modelId: string;
  reasoningLevel?: string;
  /** Per-selection provider-native web search switch (issue #761): absent
   * inherits the model capability (tenant switch may narrow); false disables
   * the wire's native search construct; true requires a model that declares
   * support (the server refuses an unsupported model rather than dropping it). */
  nativeWebSearch?: boolean;
  /** The surface this selection opens (`keel-session-surfaces-v1`). The server
   * resolves it from the provider descriptor when absent; the client carries it
   * so a newly registered provider can render before a session starts. */
  surfaceKind?: string;
  /** The execution binding: the Bot this input runs as. The server resolves its
   * system prompt, tool grants and default model; the client never invents one.
   * The old `agentId` token is refused by the server (A4.2b3a). */
  botId?: string;
  /** The TeamBot this input runs as: the server resolves the captain and the
   * frozen roster into the run. A selection naming both ids is a team fact —
   * the team decides the captain. The old `teamId` token is refused by the
   * server (A4.2b3a). */
  teamBotId?: string;
}

/** What the composer sends: the contract's `send` plus attachments and the
 * session's model selection (both UI-side extensions; the server accepts the
 * `selection` object on `POST /v1/sessions/{id}/input`). */
export interface SendOptions {
  requestId: string;
  delivery: Delivery;
  attachments?: AttachmentRef[];
  /** The session's model selection for this input; absent = tenant default. */
  selection?: ModelSelection;
  /** Called when the server answers 202 with a queue block, so the session row
   * can show 排队中 + position/ETA instead of pretending the run is ready. */
  onQueued?: (queue: QueueFacts) => void;
}

export interface UiCommands extends SurfaceCommands {
  sendWithAttachments?(text: string, opts: SendOptions): Promise<void>;
}

// ---- pending input cards (change keel-message-cards) ---------------------

/** One row of `GET /v1/sessions/{id}` → `pendingInputs[]`. The server projection
 * is the single source of the card stack: `seq` is the input's ledger position
 * (the freeze derivation orders by it) and `frozen` is the server's own answer.
 * These names match the chat surface's `PendingInputView`; they are declared
 * here only because the wire carries them with `frozen` always present. */
export interface PendingInputCard extends PendingInputView {
  requestId: string;
}

/** `GET /v1/sessions/{id}` — the pending card read. Everything else about a
 * session already comes from the event stream; this read exists because the
 * card stack (and its frozen derivation) has no other committed projection. */
export interface PendingInputsResponse extends PendingInputsView {
  sessionId?: string;
  runStatus?: string;
  /** The session's persisted access mode (change
   * keel-composer-model-context-access, #745); absent when the deployment does
   * not provide it. */
  accessMode?: SessionAccessMode;
  /** The session-level freeze projection (distinct from the per-card `frozen`
   * markers, which are the queue's edit ordering). */
  frozen?: boolean;
  frozenAt?: string;
  frozenByAccountId?: string;
  frozenByDisplayName?: string;
  freezeReason?: string;
}

/** One card mutation's refusal codes. They are stable wire values. */
export type PendingInputErrorCode =
  | "input_consumed"
  | "input_not_found"
  | "input_withdrawn"
  | "input_frozen"
  | "input_invalid";

/** `PATCH /v1/sessions/{id}/inputs/{requestId}` body. An omitted field keeps
 * the stored value: a text-only edit never clears attachments or delivery. */
export interface PendingInputPatch {
  text?: string;
  delivery?: Delivery;
  attachments?: AttachmentRef[];
  /** The in-place editing marker (the freeze fact). */
  editing?: boolean;
}

/** `PATCH` answer: the authoritative card after the edit. */
export interface PendingInputEditResponse {
  pendingInput: PendingInputCard;
}

/** `DELETE` answer: the withdrawn card plus the remaining stack, so the caller
 * can repaint without a second read. */
export interface PendingInputWithdrawResponse extends PendingInputsView {
  withdrawn?: PendingInputCard;
}

// ---- chat commands (change keel-plugin-commands) -------------------------

/** Where a command comes from. Unknown values travel verbatim. */
export type CommandSource = "builtin" | "plugin" | "skill";

/** The client surfaces a catalog can be read for. */
export type CommandTarget = "web" | "native" | "tui";

export type CommandDanger = "read" | "write" | "destructive";

/** One catalog entry as `GET /v1/sessions/{id}/commands` publishes it. The
 * server order is authoritative: the client MUST NOT sort a second time. */
export interface CommandView {
  /** compact, skill:<name> or <plugin-id>:<name> (send without the '/'). */
  name: string;
  source: string;
  summary: string;
  /** The JSON object schema of the command's arguments. */
  argsSchema: Record<string, unknown>;
  danger: string;
  idempotent: boolean;
  targets: string[];
  /** Permission keys an invocation needs (server-derived for plugins). */
  requiredPermissions: string[];
  available: boolean;
  /** A stable unavailability code (missing_permissions, target_unsupported, …). */
  reason?: string;
  /** The missing permission keys, when reason is missing_permissions. */
  missingPermissions?: string[];
}

/** `GET /v1/sessions/{id}/commands?target=…`. */
export interface CommandCatalogView {
  commands: CommandView[];
  truncated: boolean;
  generation?: number;
  /** Stable degradation codes (for example skills_unavailable). */
  warnings?: string[];
}

/** The 200 body of a command execution, and the 202 body of a destructive one
 * (status pending_decision, pending true). */
export interface CommandExecutionView {
  requestId: string;
  command: string;
  source: string;
  status: string;
  data?: unknown;
  eventSeq?: number;
  durationMs?: number;
  truncated?: boolean;
  decisionId?: string;
  pending?: boolean;
  timeoutMs?: number;
  errorCode?: string;
  error?: string;
}

/** What the store reports to the Composer after one invocation attempt. */
export interface CommandRunOutcome {
  status: "ok" | "pending" | "error";
  requestId: string;
  result?: CommandExecutionView;
  message?: string;
  code?: string;
  /** Field-level errors (`args.path` → message), merged from a 400. */
  fields?: Record<string, string>;
  statusCode?: number;
  requiredKey?: string;
}

/** A command failure the client observed before/without a durable
 * `command.invoked` row (a request-phase 403/404, a permission/plugin change,
 * an exhausted busy retry). It overlays the row/session for display only; the
 * server ledger remains the audit truth. */
export interface CommandLocalOutcome {
  /** The outcome to render in place of the event row's status. */
  status: string;
  errorCode?: string;
  error: string;
  /** Always true: this outcome has no durable command.invoked row. */
  local: true;
}

/** The transport seam a command surface reads (KeelHttp and the fixture both
 * implement it; a test harness can answer it in memory). */
export interface CommandApi {
  commandCatalog(sessionId: string, target: CommandTarget): Promise<CommandCatalogView>;
  executeCommand(
    sessionId: string,
    name: string,
    args: Record<string, unknown>,
    requestId: string,
  ): Promise<CommandExecutionView>;
  /** The durable decision journal, when the transport serves it (KeelHttp
   * does; the fixture delivers decisions as events). A pending destructive
   * command watches its own decision here so an approval from another client
   * or after a reload still executes once. */
  decisions?(sessionId: string): Promise<DecisionView[]>;
}

// ---- settings face (change keel-model-settings) --------------------------

/** One configuration diagnostic, tied to a dotted field path. */
export interface SettingsIssue {
  field: string;
  message: string;
}

export interface ProviderApiView {
  type?: string;
  baseUrl?: string;
  headers?: Record<string, string>;
}

/** A credential reference: `env` is a variable NAME, `ref` a tenant secret
 * reference (`secret:NAME`). Neither is ever a credential value. */
export interface ProviderAccessView {
  type?: string;
  env?: string;
  ref?: string;
}

export interface MediaFormatView {
  text?: boolean;
  image?: boolean;
  video?: boolean;
  audio?: boolean;
  pdf?: boolean;
}

/** A model's capability fact sheet (`properties`). */
export interface ModelPropertiesView {
  contextWindow?: number;
  inputFormat?: MediaFormatView;
  outputFormat?: MediaFormatView;
  supportsToolCall?: boolean;
  supportsJsonSchemaOutput?: boolean;
  supportsNativeWebSearch?: boolean;
}

export interface ModelOptionSpecsView {
  reasoningLevel?: { values?: string[]; map?: Record<string, Record<string, unknown>> };
  maxOutputTokens?: { max?: number; map?: Record<string, Record<string, unknown>> };
}

/** One resolved model (`GET /v1/models`, and each provider's `models`). */
export interface ModelView {
  providerId: string;
  modelId: string;
  /** The provider family this model belongs to (`llm` / `realtime` / `image`
   * / `video` / `tts` / `stt`), resolved from the provider document. */
  providerType?: string;
  /** The session surface this model opens. It overrides the client's inference
   * when a provider plugin ships its own descriptor. */
  surfaceKind?: string;
  api?: ProviderApiView;
  properties?: ModelPropertiesView;
  options?: ModelOptionSpecsView;
  /** The declared price list (per 1M tokens) for display and estimates; absent
   * means 未声明 and is never "free". */
  pricing?: ModelPricingView;
  enabled?: boolean;
  executable?: boolean;
  selectable?: boolean;
  /** No rule named this model: its facts are a baseline heuristic. */
  baseline?: boolean;
  /** The declared taxonomy (kind + subcategories) from the resolved view. */
  taxonomy?: { kind?: string; subcategories?: string[] };
  issues?: SettingsIssue[];
}

/** One resolved provider (`GET /v1/providers`). */
export interface ProviderView {
  providerId: string;
  name?: string;
  /** `llm` / `realtime` / `image` / `video` / `tts` / `stt`; absent means the
   * server's legacy text provider. */
  providerType?: string;
  surfaceKind?: string;
  visibility?: string;
  api?: ProviderApiView;
  access?: ProviderAccessView;
  models?: ModelView[];
  issues?: SettingsIssue[];
  executable?: boolean;
  selectable?: boolean;
}

export interface ProvidersResponse {
  providers?: ProviderView[];
  issues?: SettingsIssue[];
}

export interface ModelsResponse {
  models?: ModelView[];
  issues?: SettingsIssue[];
  enforcement?: { toolCall?: boolean; media?: boolean };
}

/** One catalog model's facts from `GET /v1/models/catalog` (models.csv). */
export interface ModelCatalogFacts {
  contextWindow?: number;
  maxOutput?: number;
  inputModalities?: string[];
  outputModalities?: string[];
  reasoning?: boolean;
  toolCall?: boolean;
  structuredOutput?: boolean;
  webSearch?: boolean;
  systemMessages?: boolean;
  midConversationSystemMessages?: boolean;
  reasoningModes?: string[];
  /** The upstream effort vocabulary (may include "none"; the ready config maps
   * it to the runtime "off"). */
  reasoningEffort?: { values?: string[]; default?: string; mandatory?: boolean };
  reasoningBudget?: { min?: number; max?: number };
  pricing?: ModelPricingView;
  avgCacheHitRatePct?: number;
  subcategories?: string[];
  sources?: string[];
}

/** One lookup result: match metadata, creator icon, facts and the ready-to-save
 * `providerModelRules` config. `matched=false` carries no facts. */
export interface ModelCatalogLookupResult {
  query: string;
  modelId: string;
  providerId?: string;
  displayName?: string;
  family?: string;
  kind?: string;
  matched: boolean;
  matchedBy?: string;
  confidence?: string;
  approximate?: boolean;
  kindMatched?: boolean;
  iconName?: string;
  iconMarkKind?: string;
  iconLicense?: string;
  facts?: ModelCatalogFacts;
  config?: Record<string, unknown>;
  source?: { source?: string; release?: string; commit?: string; sha256?: string };
}

/** `GET /v1/models/catalog` — batch model-ID matches against models.csv. */
export interface ModelCatalogResponse {
  query: string;
  results: ModelCatalogLookupResult[];
}

/** `GET /v1/models/catalog/status` — the background refresh state. */
export interface ModelCatalogStatusView {
  source: string;
  release?: string;
  commit?: string;
  sha256?: string;
  rows: number;
  columns: number;
  providers: number;
  embeddedSha256?: string;
  lastAttemptAt?: string;
  lastSuccessAt?: string;
  lastError?: string;
  refreshInterval?: string;
}

/** `GET /v1/settings/models` — the effective models document. */
export interface ModelsSettingsView {
  revision: number;
  source: "stored" | "deployment";
  /** The effective models document. The client treats it as opaque JSON (the
   * raw-document editor shows it verbatim); only `selection` is read. */
  document: Record<string, unknown>;
  issues?: SettingsIssue[];
}

/** `PUT /v1/settings/models`'s 200 summary. */
export interface ModelsSettingsSaved {
  revision: number;
  source?: string;
  selection?: ModelSelection;
  providersExecutable?: number;
  modelsSelectable?: number;
}

/** `DELETE /v1/settings/models`'s 200 body. */
export interface ModelsSettingsReset {
  revision: number;
  source: "deployment";
}

/** `POST /v1/providers/{id}/test` — one measured upstream probe through the
 * server's own credential resolution. The body is the measurement; the
 * credential never leaves the server, and `models` is the live line-up.
 *
 * `modelDetails` carries the per-model capability discovery that goes with the
 * line-up: the facts the probe could establish and the source each row's facts
 * came from (`user` | `upstream` | `catalog` | `heuristic`). It is present on
 * success; `models` stays a plain id list for callers that only need ids. */
export interface ProviderProbeView {
  providerId: string;
  providerType?: string;
  apiType?: string;
  endpoint?: string;
  ok: boolean;
  /** `ready` | `needs_auth` | `unreachable` | `invalid_config`. */
  status: string;
  latencyMs?: number;
  modelCount?: number;
  /** The live model ids the upstream catalog answered, sorted. */
  models?: string[];
  /** One row per discovered model id (the same set as `models`). */
  modelDetails?: ProbeModelView[];
  error?: string;
  issues?: SettingsIssue[];
}

/** The source a probe row's facts came from, strongest first: an exact
 * declaration in the document, the upstream's published fields, the built-in
 * catalog, or the conservative default for a model nobody described. */
export type ProbeModelSource = "user" | "upstream" | "catalog" | "heuristic";

/** One discovered model's capability facts. A `heuristic` row IS the
 * conservative default (128K context / 4K output / no reasoning / text only);
 * the surface must label it as unrecognized and editable rather than present
 * it as a discovery. */
export interface ProbeModelView {
  modelId: string;
  displayName?: string;
  contextWindow: number;
  maxOutputTokens: number;
  supportsReasoning: boolean;
  /** The runtime's ascending thinking levels the model accepts; empty when the
   * row names no level vocabulary. */
  reasoningLevels: string[];
  supportsImage: boolean;
  supportsTools: boolean;
  source: ProbeModelSource | string;
}

/** `GET /v1/settings/secrets` — names, masked previews and times, never
 * values. `preview` is empty on a row that predates the preview column. */
export interface SecretMeta {
  name: string;
  preview?: string;
  createdAt?: string;
  updatedAt?: string;
}

/** `PUT /v1/settings/providers/{id}/credential` — the direct-entry path's
 * answer: the stored name, the reference to put in the document and the
 * masked preview. The value itself never comes back. */
export interface ProviderCredentialSaved {
  providerId: string;
  secretName: string;
  secretRef: string;
  preview: string;
  updatedAt?: string;
}

/** The pricing block of one model (`properties` is capabilities; this is the
 * display/estimate price list, per 1M tokens). `free` is the explicit
 * free/zero marker the client badges. */
export interface ModelPricingView {
  currency?: string;
  input?: number;
  output?: number;
  cacheRead?: number;
  cacheWrite?: number;
  free?: boolean;
  notes?: string;
}

export interface SecretsView {
  secrets?: SecretMeta[];
  /** False when the process has no secret box (KEEL_SECRET_KEY): the server's
   * reason is shown and writing is disabled — never a plaintext fallback. */
  available: boolean;
  reason?: string;
}

export interface SecretSaved {
  name: string;
  updatedAt?: string;
}

// ---- skill library (change keel-harness-v2, W7 skills) ---------------------

/** Where a skill came from. `trusted`/`untrusted` are subscription sources;
 * `local` is a skill authored in this deployment (an agent's skills.manage
 * create, /learn, a manual install); `builtin` is a manual shipped inside the
 * keel binary (read-only fallback, overridable by a tenant skill of the same
 * name). */
export type SkillTrust = "trusted" | "untrusted" | "local" | "builtin";

/** The update conflict codes the server publishes. They are rendered as a
 * badge and a sentence, never collapsed into "error". */
export type SkillConflict =
  | "pinned"
  | "modified"
  | "source_missing"
  | "name_mismatch"
  | "missing_active";

/** One immutable bundle version. */
export interface SkillVersionView {
  hash: string;
  createdAt?: string;
  files?: number;
  bytes?: number;
}

/** One installed skill. */
export interface SkillRecordView {
  name: string;
  description?: string;
  trust: SkillTrust | string;
  /** `builtin` marks a binary-shipped manual; empty for tenant library records. */
  source?: string;
  sourceId?: string;
  sourceKind?: string;
  sourceUrl?: string;
  currentHash: string;
  pinnedHash?: string;
  installedAt?: string;
  updatedAt?: string;
  versions?: SkillVersionView[];
  path?: string;
  fileCount?: number;
  bytes?: number;
  updateAvailable?: boolean;
  availableHash?: string;
  conflict?: SkillConflict | string;
  diagnostics?: string[];
}

/** A subscription source. Only `local` is syncable in this build. */
export interface SkillSourceView {
  id: string;
  kind: string;
  url: string;
  trust: SkillTrust | string;
  createdAt?: string;
}

/** `GET /v1/settings/skills`. `checked` says whether the sources were read
 * (the update/conflict fields are only meaningful then). */
export interface SkillsSettingsView {
  revision: number;
  root?: string;
  checked?: boolean;
  skills?: SkillRecordView[];
  sources?: SkillSourceView[];
  limits?: Record<string, number>;
  policy?: {
    trustValues?: string[];
    sourceKinds?: string[];
    maxFiles?: number;
    maxBytes?: number;
    maxFileBytes?: number;
    scriptExecution?: string;
  };
}

/** One file of a skill bundle. */
export interface SkillFileView {
  path: string;
  size: number;
  hash?: string;
  mode?: number;
}

/** `GET /v1/settings/skills/{name}`. */
export interface SkillDetailView extends SkillRecordView {
  body?: string;
  files?: SkillFileView[];
}

/** `POST /v1/settings/skills/{name}/update`'s body. */
export interface SkillUpdateResult {
  status: "updated" | "up_to_date" | "pinned" | string;
  record?: SkillRecordView;
  previousHash?: string;
  availableHash?: string;
  pinnedHash?: string;
  updateAvailable?: boolean;
}

/** One in-memory bundle file on the wire. */
export interface SkillFileInput {
  path: string;
  content?: string;
  contentBase64?: string;
  mode?: number;
}

export interface SkillInstallRequest {
  name: string;
  description?: string;
  body?: string;
  files?: SkillFileInput[];
  sourceId?: string;
  trust?: SkillTrust | string;
  allowUntrusted?: boolean;
  pin?: boolean;
}

export interface SkillUpdateRequest {
  files?: SkillFileInput[];
  description?: string;
  body?: string;
  sourceId?: string;
  allowUntrusted?: boolean;
}

/** One file row of `GET /v1/sessions/{id}/files` (the `$` file group). `hash`
 * is the manifest's own content hash (`sha256:<hex>`), so a reader can compare
 * it with a card's recorded reference; a row without one stays without one. */
export interface SessionFileView {
  path: string;
  hash?: string;
  size: number;
  updatedSeq: number;
  lastTaskId?: string;
}

/** The manifest page's request: a path-cursor page, not an unbounded list. */
export interface SessionFilesQuery {
  limit?: number;
  /** Exclusive: the page starts after this path (the previous page's last). */
  cursor?: string;
}

export interface SessionFilesView {
  files?: SessionFileView[];
  count?: number;
  limit?: number;
  /** A later page exists (the original meaning of the route's cap). */
  truncated?: boolean;
  hasMore?: boolean;
  /** The path to pass back as `cursor`; absent on the last page. */
  nextCursor?: string;
}

/** One task-card row of `GET /v1/sessions/{id}/tasks` (the `$` task group). */
export interface SessionTaskView {
  taskId: string;
  parentTaskId?: string;
  title: string;
  status: string;
  updatedAt?: string;
}

export interface SessionTasksView {
  tasks?: SessionTaskView[];
  count?: number;
  truncated?: boolean;
}

/** One message hit of `GET /v1/sessions/search?scope=messages`. The title is
 * the session's derived title (the same projection the list renders), and the
 * snippet is the server's bounded window around the match. */
export interface SessionMessageHitView {
  sessionId: string;
  sessionTitle: string;
  seq: number;
  kind: string;
  role: string;
  at?: string;
  snippet: string;
}

export interface SessionMessageSearchView {
  scope: "messages";
  query?: string;
  messages?: SessionMessageHitView[];
  count?: number;
  limit?: number;
  nextCursor?: string;
  hasMore?: boolean;
}

/** One session hit of `GET /v1/sessions/search?scope=sessions`: the derived
 * title and the text that matched, never a second summary shape. */
export interface SessionHitView {
  sessionId: string;
  title: string;
  createdAt?: string;
  updatedAt?: string;
  lastMessageAt?: string;
  snippet: string;
}

export interface SessionSearchSessionsView {
  scope: "sessions";
  query?: string;
  sessions?: SessionHitView[];
  count?: number;
  limit?: number;
  nextCursor?: string;
  hasMore?: boolean;
}

export type SessionSearchView = SessionMessageSearchView | SessionSearchSessionsView;

export interface SessionSearchOptions {
  scope?: "messages" | "sessions";
  sessionId?: string;
  kind?: "user" | "assistant";
  limit?: number;
  after?: string;
}

export interface SessionExportOptions {
  afterSeq?: number;
  limit?: number;
}

export interface DeliverablesOptions {
  limit?: number;
  after?: string;
}

/** One transcript message of `GET /v1/sessions/{id}/export`. Only text is
 * exported; `textTruncated` marks a message the server cut at its bound. */
export interface SessionExportMessageView {
  seq: number;
  kind: string;
  role: string;
  at?: string;
  text: string;
  textTruncated?: boolean;
}

export interface SessionExportView {
  sessionId: string;
  title?: string;
  format?: string;
  messages?: SessionExportMessageView[];
  count?: number;
  limit?: number;
  afterSeq?: number;
  nextAfterSeq?: number;
  hasMore?: boolean;
  truncated?: boolean;
  limits?: Record<string, number>;
}

/** One workspace change / deliverable of `GET /v1/sessions/{id}/deliverables`:
 * a file_manifest row (path, hash, size) plus the preview link the client
 * opens it through. The manifest is the only file truth; this is a projection. */
export interface DeliverableView {
  path: string;
  hash: string;
  size: number;
  mode?: number;
  updatedSeq?: number;
  lastTaskId?: string;
  previewUrl: string;
}

export interface DeliverablesView {
  sessionId?: string;
  deliverables?: DeliverableView[];
  count?: number;
  limit?: number;
  nextCursor?: string;
  hasMore?: boolean;
  limits?: Record<string, number>;
}

/** One card of `GET /v1/sessions/{id}/task-panel`. `member` is true for a
 * card whose row lives in another session (a sub-agent or a fork). */
export interface TaskPanelCardView {
  taskId: string;
  parentTaskId?: string;
  sessionId: string;
  title: string;
  status: string;
  origin?: string;
  originSeq?: number;
  createdSeq?: number;
  updatedSeq?: number;
  closedSeq?: number;
  createdAt?: string;
  updatedAt?: string;
  member?: boolean;
}

/** One task event of the panel's stream. A field the event's kind did not
 * carry is absent; `unparsed` marks a kind this build does not decode. */
export interface TaskPanelEventView {
  taskId: string;
  kind: string;
  seq: number;
  at?: string;
  title?: string;
  status?: string;
  parentTaskId?: string;
  origin?: string;
  originSeq?: number;
  path?: string;
  hash?: string;
  text?: string;
  reason?: string;
  unparsed?: boolean;
}

/** One live (path, hash) reference a card carries. The bytes stay in the file
 * layer; a preview resolves it by path through the session's manifest. */
export interface TaskPanelAttachmentView {
  taskId: string;
  path: string;
  hash: string;
}

export interface TaskPanelLimitsView {
  cardLimit?: number;
  cardsTruncated?: boolean;
  memberLimit: number;
  truncated?: boolean;
  truncatedMemberCount?: number;
  eventLimit: number;
  eventsTruncated?: boolean;
  /** The attach/detach page the live resource set was folded from. */
  attachmentLimit?: number;
  attachmentsTruncated?: boolean;
  ancestorsTruncated?: boolean;
}

export interface TaskPanelView {
  sessionId: string;
  cards?: TaskPanelCardView[];
  members?: TaskPanelCardView[];
  ancestors?: TaskPanelCardView[];
  attachments?: TaskPanelAttachmentView[];
  events?: TaskPanelEventView[];
  limits?: TaskPanelLimitsView;
}

/** One bounded page of `GET /v1/sessions/{id}/file-preview`. `hash` is the
 * manifest's current hash; `matchesReference` is false when the file changed
 * since the reference was recorded. */
export interface FilePreviewView {
  path: string;
  hash: string;
  size: number;
  seq?: number;
  offset: number;
  limit: number;
  totalLines: number;
  returnedLines: number;
  nextOffset: number;
  truncated?: boolean;
  content: string;
  referenceHash?: string;
  matchesReference?: boolean;
}

/** A trigger as the plugin manifest declares it. */
export interface TriggerSpecView {
  id: string;
  kind?: string;
  schedule?: string;
  prompt?: string;
  enabled?: boolean;
  owner?: string;
  maxAttempts?: number;
}

/** One node of a plugin's declared CLI capability tree (`provides.cli`): the
 * command below `keel`, its summary, the argument/output schemas the agent tool
 * face publishes, and the risk attributes --help and the settings page render. */
export interface CliCapabilityView {
  path: string[];
  summary: string;
  description?: string;
  args_schema?: Record<string, unknown>;
  output_schema?: Record<string, unknown>;
  permissions?: string[];
  danger?: string;
  idempotent?: boolean;
  callable_by?: string[];
  examples?: string[];
}

/** What one plugin declares it contributes (`provides`). The server sends the
 * manifest section verbatim; a client renders only the fields it knows. */
export interface PluginProvidesView {
  tools?: string[];
  hooks?: string[];
  triggers?: string[];
  cli?: CliCapabilityView[];
  agents?: string[];
  agent_teams?: string[];
  feature_ports?: string[];
  /** The slots this plugin declares (`provides.slots`). */
  slots?: unknown[];
}

/** One contribution a plugin makes to a slot (`contributes[]`). The server
 * sends the declaration; the client validates it before loading. */
export interface PluginContributionView {
  id?: string;
  slot: string;
  form: string;
  entry?: string;
  title?: string;
  description?: string;
  payload?: unknown;
  capabilities?: string[];
  targets?: string[];
  tool?: string;
  toolName?: string;
  part?: string;
  partKind?: string;
  /** Attachment-only MIME narrowing (`extensibility.json`): `type/subtype` or
   * `type/*`, lowercase. Absent/empty is the wildcard for `part=attachment`. */
  mime?: string[];
}

export interface PluginExtensibilityView {
  usable?: boolean;
  doc?: string;
  schema?: string;
  reason?: string;
}

export interface PluginStatusView {
  id: string;
  version?: string;
  state?: string;
  provides?: PluginProvidesView;
  requires?: string[];
  tools?: string[];
  hooks?: string[];
  triggers?: TriggerSpecView[];
  effects?: string[];
  diagnostics?: string[];
  startedAt?: string;
  stoppedAt?: string;
  /** `kernel|harness|provider|ui|service`, when the manifest declares it. */
  layer?: string;
  /** The slots this plugin declares (a tolerance alias of `provides.slots`). */
  slots?: unknown[];
  /** What this plugin contributes to other plugins' slots. */
  contributes?: PluginContributionView[];
  /** The machine-readable extension document's presence. */
  extensibility?: PluginExtensibilityView;
}

export interface HookStatsView {
  subscriptions?: number;
  emitted?: number;
  delivered?: number;
  dropped?: number;
  failed?: number;
  queued?: number;
  capacity?: number;
}

/** `GET /v1/plugins` — the assembled extension surface. */
export interface PluginsView {
  generation?: number;
  plugins?: PluginStatusView[];
  hooks?: HookStatsView;
  tools?: string[];
  hookStats?: HookStatsView;
}

export interface TriggerAuditView {
  at?: string;
  triggerId?: string;
  reason?: string;
  idempotencyKey?: string;
  sessionId?: string;
  seq?: number;
  status?: string;
  attempts?: number;
  error?: string;
}

/** One trigger's observable state (`GET /v1/triggers`). */
export interface TriggerStatusView extends TriggerSpecView {
  nextFireAt?: string;
  lastFireAt?: string;
  lastStatus?: string;
  fires?: number;
  failures?: number;
  audit?: TriggerAuditView[];
}

export interface TriggersView {
  triggers?: TriggerStatusView[];
}

/** `POST /v1/triggers/{id}/fire`'s audit result. */
export interface FireResultView {
  triggerId?: string;
  status?: string;
  idempotencyKey?: string;
  sessionId?: string;
  seq?: number;
  deduped?: boolean;
  attempts?: number;
  error?: string;
}

// ---- deployment capabilities (settings「能力」) ----------------------------

/** One media capability's status as this deployment reports it.
 *
 * `available` is a working configuration; `unconfigured` is the ordinary
 * "the operator has not set the environment yet" state (writable only by the
 * server's process); `unsupported` is the provider declining the capability
 * itself. The client never invents a status. */
export type MediaCapabilityStatus = "available" | "unconfigured" | "unsupported";

/** One row of `GET /v1/media/capabilities`. It carries facts an operator can
 * act on — a status, an optional provider reason, environment variable NAMES
 * and a model id — and never a URL, a key or a runtime error. */
export interface MediaCapabilityView {
  /** The operational id: `chat`, `image`, `image-edit`, `decision`, `video`,
   * `tts`, `stt` (plugin families may report others; the settings page only
   * renders the rows it knows). */
  id: string;
  status: MediaCapabilityStatus;
  /** Why a provider does not offer the capability. The transport sanitizes it
   * before it reaches the page: a URL, a credential or a Go error is dropped. */
  reason?: string;
  /** Environment variable NAMES that enable the capability (never values). */
  env?: string[];
  /** The model id this deployment routes the capability to, when resolved. */
  model?: string;
}

/** `GET /v1/media/capabilities` — what this deployment's media gateway can do.
 * A 503 from the endpoint means "the gateway itself is not configured" and is
 * reported as `configured: false`, not as an error. */
export interface MediaCapabilitiesView {
  configured: boolean;
  capabilities: MediaCapabilityView[];
  /** Gateway-level environment variable NAMES (base URL / credential). */
  env?: string[];
}

/** `GET /v1/realtime/status` — the voice bridge's preflight facts. The
 * provider URL and key stay on the server; only the protocol family and the
 * allowlisted model names cross the wire. */
export interface RealtimeStatusView {
  configured: boolean;
  /** The provider's display name (a protocol family, not an endpoint). */
  provider?: string;
  kind?: string;
  models: string[];
  inputSampleRate?: number;
  outputSampleRate?: number;
}

/** The deployment-capability probes the settings page reads. `KeelHttp`
 * implements it; the scripted fixture does not (these are facts of the live
 * process, not of the fixture). */
export interface DeploymentCapabilitiesApi {
  mediaCapabilities(): Promise<MediaCapabilitiesView>;
  realtimeStatus(): Promise<RealtimeStatusView>;
}

// ---- MCP Apps (change feat-mcp-apps-events, P2) ---------------------------

/** One tool that references an app resource (the catalogue's per-tool
 * visibility). The catalogue is the binding's single source: a client reads
 * this, never recomputes it from tool results. */
export interface McpAppToolRef {
  tool: string;
  visibility: string[];
}

/** One renderable app from `GET /v1/mcp/apps` (the server's `AppSpec`). The
 * document URL is immutable and hash-named. `csp` is the response header the
 * server will send; `cspDomains` is what the resource declared (for the
 * bridge's `hostCapabilities.sandbox`). */
export interface McpAppView {
  appId: string;
  server: string;
  title?: string;
  resourceUri: string;
  mimeType: string;
  visibility: string[];
  tools: McpAppToolRef[];
  csp: string;
  cspDomains?: {
    connectDomains?: string[];
    resourceDomains?: string[];
    frameDomains?: string[];
    baseUriDomains?: string[];
  };
  permissions: Record<string, boolean>;
  prefersBorder?: boolean;
  /** The resource's `_meta.ui.domain` (a bare hostname the server declared).
   * Validated by the host; the client passes it through for display. */
  domain?: string;
  hash: string;
  fetchedAt?: string;
  ttlMs?: number;
  diagnostics?: string[];
  documentUrl: string;
}

/** `GET /v1/mcp/apps`: the catalogue plus the two deployment inputs a View
 * needs (the optional second origin and the host theme palettes mapped onto
 * the apps standard variables). */
export interface McpAppCatalogueView {
  generation: number;
  apps: McpAppView[];
  diagnostics?: unknown[];
  sandboxOrigin?: string;
  theme?: Record<string, Record<string, string>>;
  limits?: Record<string, number>;
}

/** The `details.app` binding a `tool.result` carries (P1.4): the ledger alone
 * says which app a call belongs to, without the catalogue. */
export interface McpAppBinding {
  appId: string;
  resourceUri: string;
  visibility: string[];
}

/** The raw `tool.result` facts the app host needs. The frozen
 * `ToolCallView` keeps only one `result` value, so the core adapter indexes the
 * complete payload per call id: the View gets a real `CallToolResult`, and the
 * binding is read from `details.app` even when `result` is something else. */
export interface McpAppToolResult {
  content?: unknown;
  structuredContent?: unknown;
  isError?: boolean;
  /** The server's own `details` object (untrusted; only `app` is read). */
  details?: unknown;
}

/** One best-effort audit write for an app protocol violation. `detail` is a
 * bounded summary: no URL query, no message body, no credential (the server's
 * audit table shape is `mcp_app_audit`; P3.7 wires the durable store). */
export interface McpAppAuditEntry {
  appId: string;
  server?: string;
  sessionId?: string;
  action: "protocol.violation";
  result: "refused";
  detail: string;
}

/** A standard `CallToolResult` from the host's `tools/call` proxy. The View
 * receives exactly this object: content, structuredContent and isError, never
 * a server response header. */
export interface McpAppCallToolResult {
  content?: unknown;
  structuredContent?: unknown;
  isError?: boolean;
}

/** A `resources/read` result from the host's proxy (`{contents:[...]}` plus
 * the modern cache hints). */
export interface McpAppResourceReadResult {
  contents: unknown[];
  ttlMs?: number;
  cacheScope?: string;
}

/** One successful `ui/message` outcome. `send` reached the ledger, `edit`
 * only prefills the composer, `discard` wrote nothing. */
export interface McpAppMessageOutcome {
  result: "send" | "edit" | "discard";
  prefilled?: { text?: string };
}

/** One `ui/open-link` outcome: the host only opens an approved URL. */
export interface McpAppOpenLinkOutcome {
  opened: boolean;
  url?: string;
  reason?: string;
}


/** One effective checkpoint policy (the tenant ceiling or a session's narrowed
 * result). TTL is hours on the wire; every integer is a token/hour bound. */
export interface CheckpointPolicyValues {
  enabled: boolean;
  thresholdTokens: number;
  retainTokens: number;
  maxCheckpoints: number;
  ttlHours: number;
  manualCompact: boolean;
  policyVersion: string;
}

/** One field the tenant clamped; the reason is identifier-only. */
export interface CheckpointPolicyNarrowing {
  field: string;
  reason: string;
}

/** The write shape: omitted fields inherit the tenant policy, and an empty
 * object clears the session override. */
export interface CheckpointPolicyUpdate {
  enabled?: boolean;
  thresholdTokens?: number;
  retainTokens?: number;
  maxCheckpoints?: number;
  ttlHours?: number;
  manualCompact?: boolean;
}

/** `GET/PUT /v1/sessions/{id}/checkpoint-policy`. `effective` is always the
 * tenant policy narrowed by `override`; `narrowed` names the clamps. */
export interface CheckpointPolicyView {
  tenant: CheckpointPolicyValues;
  effective: CheckpointPolicyValues;
  override?: CheckpointPolicyUpdate;
  narrowed: CheckpointPolicyNarrowing[];
  revision: number;
  source: "tenant" | "session";
}

/** The settings face of a transport. Both `KeelHttp` and the fixture client
 * implement it, so the settings screens and the session picker work against
 * the same store in live and fixture mode. */
export interface SettingsApi {
  modelsSettings(): Promise<ModelsSettingsView>;
  saveModelsSettings(document: Record<string, unknown>, expectedRevision?: number): Promise<ModelsSettingsSaved>;
  resetModelsSettings(expectedRevision?: number): Promise<ModelsSettingsReset>;
  providers(): Promise<ProvidersResponse>;
  models(): Promise<ModelsResponse>;
  /** `POST /v1/providers/{id}/test`: the measured probe (status, latency and
   * the live model ids). A provider that ran and failed is still a resolved
   * call with `ok: false`; only a probe that could not run rejects. */
  testProvider(providerId: string): Promise<ProviderProbeView>;
  /** `GET /v1/models/catalog`: match model ids against the embedded/refreshed
   * models.csv catalog. `providerId`/`kind` narrow the candidate set. */
  lookupModelCatalog(
    modelIds: readonly string[],
    options?: { providerId?: string; kind?: string },
  ): Promise<ModelCatalogResponse>;
  /** `GET /v1/models/catalog/status`: the catalog source/refresh state. */
  modelCatalogStatus(): Promise<ModelCatalogStatusView>;
  secrets(): Promise<SecretsView>;
  putSecret(name: string, value: string): Promise<SecretSaved>;
  deleteSecret(name: string): Promise<void>;
  /** `PUT /v1/settings/providers/{id}/credential`: store a directly pasted
   * credential and answer the reference + masked preview (never the value). */
  saveProviderCredential(providerId: string, value: string): Promise<ProviderCredentialSaved>;
  checkpointPolicy(sessionId: string): Promise<CheckpointPolicyView>;
  saveCheckpointPolicy(sessionId: string, update: CheckpointPolicyUpdate): Promise<CheckpointPolicyView>;
  skillsSettings(check?: boolean): Promise<SkillsSettingsView>;
  showSkill(name: string): Promise<SkillDetailView>;
  installSkill(request: SkillInstallRequest): Promise<SkillRecordView>;
  updateSkill(name: string, request?: SkillUpdateRequest): Promise<SkillUpdateResult>;
  pinSkill(name: string, hash?: string): Promise<SkillRecordView>;
  unpinSkill(name: string): Promise<SkillRecordView>;
  removeSkill(name: string): Promise<void>;
  subscribeSkillSource(source: { id: string; kind?: string; url: string; trust?: string }): Promise<SkillSourceView>;
  unsubscribeSkillSource(id: string): Promise<void>;
  plugins(): Promise<PluginsView>;
  triggers(): Promise<TriggersView>;
  fireTrigger(id: string, reason?: string): Promise<FireResultView>;
  /** Local self-update (Settings → About → 更新). These routes exist only in a
   * local product; a deployment without them answers 501. */
  updateStatus(): Promise<UpdateStatus>;
  checkUpdate(): Promise<UpdateStatus>;
  applyUpdate(): Promise<UpdateStatus>;
  saveUpdateSettings(settings: { mirrorUrl?: string; manifestUrl?: string; channel?: "stable" | "alpha" }): Promise<UpdateStatus>;
  /** Re-ask the input an earlier turn answered: a new user.message carrying
   * retryOf, plus a run. The ledger only grows. */
  retryTurn(sessionId: string, turnId: string): Promise<RetryResult>;
  /** `GET /v1/sessions/{id}` — the pending card stack (the one queue source). */
  pendingInputs?(sessionId: string): Promise<PendingInputsResponse>;
  /** `PATCH /v1/sessions/{id}/inputs/{requestId}` — one idempotent card edit. */
  editPendingInput?(sessionId: string, requestId: string, patch: PendingInputPatch): Promise<PendingInputEditResponse>;
  /** `DELETE /v1/sessions/{id}/inputs/{requestId}` — one idempotent withdraw. */
  withdrawPendingInput?(sessionId: string, requestId: string): Promise<PendingInputWithdrawResponse>;
  /** `POST /v1/sessions/{id}/freeze` / `unfreeze`. Both are explicit metadata
   * actions and stay reachable while the session is frozen. */
  freezeSession?(sessionId: string, reason: string): Promise<SessionFreezeResult>;
  unfreezeSession?(sessionId: string, reason: string): Promise<SessionFreezeResult>;
  /** `PATCH /v1/sessions/{id}/access-mode` (change
   * keel-composer-model-context-access, #745). Optional: a transport that
   * predates the route leaves the control in its honest unsupported state. */
  setSessionAccessMode?(sessionId: string, accessMode: SessionAccessMode): Promise<SessionAccessModeResult>;
}

/** One member task card (`GET /v1/sessions/{id}/team-tasks`). The card is the
 * tasklog projection: title/status/time only. There is deliberately no result
 * or summary field — the UI must say "member task status", not invent a
 * member's result text. */
export interface TeamTaskView {
  taskId: string;
  parentTaskId?: string;
  sessionId: string;
  title: string;
  status: string;
  origin?: string;
  createdAt?: string;
  updatedAt?: string;
  closedSeq?: number;
}

/** One keyset page of a captain session's member task cards. */
export interface TeamTasksView {
  tasks: TeamTaskView[];
  nextCursor?: string;
  hasMore?: boolean;
}

/** The engine the UI runs against. `setConnection` is a client-side seam: the
 * headless core owns the view's connection state, but the transport learns
 * about it first. The local projection uses it; a future `@keel/chat-surface`
 * implementation can ignore it if it wires the transport itself. */
export interface UiEngine {
  view(): import("../../../packages/chat-surface/src/types").ConversationView;
  submit(text: string, delivery: Delivery, requestId: string, attachments?: AttachmentRef[]): void;
  apply(event: WireEvent, attachments?: AttachmentRef[]): void;
  applyPartial(partial: { text: string; turnId?: string }): void;
  hydrate(events: WireEvent[], attachmentIndex?: Map<string, AttachmentRef[]>): void;
  requestStop(): void;
  subscribe(fn: () => void): () => void;
  setConnection(status: import("../../../packages/chat-surface/src/types").ConnectionState["status"], lastSeq: number): void;
  setSessionId(sessionId: string): void;
  attachmentsFor(requestId: string): AttachmentRef[] | undefined;
  /** The complete `tool.result` payload a call produced (content/details/
   * structuredContent), indexed by the adapter because the frozen
   * `ToolCallView` keeps only one `result` value. `undefined` until it lands. */
  toolResultFor(toolCallId: string): McpAppToolResult | undefined;
  /** A decision's deadline (ms since epoch), when the event carried one. */
  decisionTimeout(decisionId: string): number | undefined;
  removeOptimistic(requestId: string): void;
  /** Replace the pending card stack with the server's `pendingInputs[]` (the
   * single queue source). Clears local guesses; the projection keeps deriving
   * the frozen set from the markers it was handed. */
  hydratePending(inputs: readonly PendingInputView[], frozen?: readonly string[]): void;
  /** Apply one card fact the host already committed (its own PATCH/DELETE
   * answer, before the SSE copy lands). It carries no seq, so it must not move
   * the event watermark; the projection's handler is idempotent by requestId. */
  applyPendingCard(kind: "input.edit" | "input.withdraw", payload: Record<string, unknown>): void;
  /** Undo a stop request the server refused (keeps the composer usable). */
  resetStopping(): void;
  /** Partial text for the turn currently streaming (UI-only). */
  partialText(): string | undefined;
  /** The turn the partial belongs to. */
  partialTurnId(): string | undefined;
}
