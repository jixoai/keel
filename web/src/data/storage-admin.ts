// The storage topology surface (change keel-storage-mounts, Slice 7 UI).
//
// `/v1/storage/*` is a deployment-infrastructure read: engines, mounts, bindings
// and one write (the binding matrix under a global revision compare-and-swap).
// Everything here is the *client's* view of that wire:
//
//   - the shapes, parsed field by field so an unknown key is dropped and a
//     malformed document is an error rather than a guessed row;
//   - one error vocabulary: a 403 is the permission face (the backend's
//     `storage.manage` bit is wired per deployment, not per caller, so the
//     GET's own 403 is the honest signal), a 503 with `storage_probe_failed`
//     is a failed probe, a 409 is a moved revision;
//   - the rebind rules the spec fixes (core is immutable, a rebind never moves
//     data, a target mount with no namespace for the scope starts empty) as
//     pure functions the page and its tests share;
//   - the TOML snippet a reader copies into `keel.toml`: the UI never writes
//     a configuration file (mounts are infrastructure), it only shows the
//     shape and links to `docs/STORAGE-MOUNTS.md`.
//
// SQLite (github.com/liustack/sqlite, Keel's embedded private SQLite) is the
// only compiled engine (issue #749); the page renders whatever descriptor the
// registry reports and never assumes a second engine. No secrets: the API
// returns a redacted location (a SQLite path) and never a secret value.

/** The scopes a binding may name. `core` is read-only by design. */
export type StorageScope = "core" | "board" | "superagent";

export const STORAGE_SCOPES: StorageScope[] = ["core", "board", "superagent"];

/** The engine facts the API advertises. Kept as booleans (not an enum) so a
 * future engine that adds a capability needs no client change. */
export interface StorageEngineCapabilities {
  durable: boolean;
  migrations: boolean;
  rowLevelSecurity: boolean;
  crossProcessLeases: boolean;
  listenNotify: boolean;
  embedded: boolean;
  multiProcess: boolean;
  requiresDSN: boolean;
}

/** One operator-facing setting a mount of this engine may declare. Display
 * only: this page does not write config, so the field is named and described,
 * never edited. */
export interface StorageEngineSettingField {
  key: string;
  label: string;
  kind: string;
  required: boolean;
  secret: boolean;
  enum?: string[];
  defaultValue?: unknown;
}

/** One compiled-in engine descriptor (`GET /v1/storage/engines`). */
export interface StorageEngineView {
  kind: string;
  displayName: string;
  version?: string;
  builtIn: boolean;
  capabilities: StorageEngineCapabilities;
  settings: StorageEngineSettingField[];
}

/** The health vocabulary the manager reports. `unchecked` is not a failure:
 * it means this process has not probed the mount since it started. */
export type StorageHealth = "healthy" | "degraded" | "unavailable" | "unchecked" | "unknown";

/** One mount's redacted projection (`GET /v1/storage/mounts`). `boundScopes`
 * is which scopes currently use it; an empty list is a declared-but-unused mount
 * (degraded at worst, never a startup blocker). */
export interface StorageMountView {
  name: string;
  engine: string;
  core: boolean;
  boundScopes: StorageScope[];
  location: string;
  health: StorageHealth;
  detail?: string;
  checkedAt?: string;
}

/** `GET /v1/storage/mounts`. */
export interface StorageMountsView {
  coreMount: string;
  bindingsRevision: number;
  mounts: StorageMountView[];
}

/** `GET /v1/storage/engines`. */
export interface StorageEnginesView {
  engines: StorageEngineView[];
}

/** One scope's persisted mount. `revision` is the row's own stamp; the write
 * compares the *global* revision. */
export interface StorageBindingView {
  scope: StorageScope;
  mount: string;
  revision: number;
  updatedAt?: string;
}

/** `GET /v1/storage/bindings` and the committed matrix in a write answer. */
export interface StorageBindingsView {
  revision: number;
  bindings: StorageBindingView[];
}

/** `PUT /v1/storage/bindings` — always `restartRequired`: the running process
 * keeps the namespaces it opened. */
export interface StorageBindingsWriteView extends StorageBindingsView {
  restartRequired: boolean;
}

/** `POST /v1/storage/mounts/{name}/probe`. A failed probe is a 503 whose body
 * still carries the mount and a readable error. */
export interface StorageProbeView {
  mount: StorageMountView;
  error?: string;
  code?: string;
}

// ---- the realtime tail (`GET /v1/storage/events`) --------------------------
//
// A super-admin client tails the topology instead of polling. The stream is
// two named frames and a heartbeat:
//
//   event: snapshot   the current mounts + bindings, so a reconnect renders
//                     immediately (no second GET round trip);
//   event: storage    one change fact — `type` "mount" (a completed probe: the
//                     mount name + health) or "bindings" (a committed write:
//                     the new revision and the scopes it touched). It is an
//                     invalidation hint, never a row: the client re-reads the
//                     ordinary projections, so a fact and a row can never
//                     disagree;
//   : ping            a comment every 15s, so an idle proxy keeps the stream.
//
// A deployment without the event source answers 503
// `storage_events_unavailable` and `storage.events=false`; the page then keeps
// polling. A 403 means this caller may not tail it (super-admin only).

/** One topology change fact. `type` is the closed set `mount` | `bindings`; an
 * unknown type is still delivered (the page re-reads, which is always safe)
 * but is not described as a specific change. */
export interface StorageEventView {
  type: "mount" | "bindings" | "unknown";
  revision?: number;
  mount?: string;
  health?: string;
  scopes?: string[];
  at?: string;
}

/** `event: snapshot` — the whole topology the stream opened on. */
export interface StorageEventSnapshotView {
  coreMount: string;
  bindingsRevision: number;
  mounts: StorageMountView[];
  bindings: StorageBindingView[];
}

/** What the stream hands its caller. `state` is the transport's own word:
 *   connecting    the first attempt is in flight;
 *   live          the frames are arriving;
 *   reconnecting  a transient failure; a bounded backoff retry is scheduled;
 *   offline       the stream will not be retried in this session (403/401, an
 *                 unwired deployment, or the retry budget spent) — the page
 *                 falls back to periodic reads. */
export type StorageStreamState = "connecting" | "live" | "reconnecting" | "offline";

export interface StorageStreamHandlers {
  onSnapshot?: (snapshot: StorageEventSnapshotView) => void;
  onEvent?: (event: StorageEventView) => void;
  /** `reason` is set only when `state` is `offline`: why the stream will not
   * retry in this session (a 401/403, an unwired deployment, the retry budget
   * spent, or the caller stopping it). */
  onState?: (state: StorageStreamState, attempt: number, reason?: StorageStreamOfflineReason) => void;
}

/** The reason the stream stopped retrying, for the page's fallback copy. */
export type StorageStreamOfflineReason = "permission" | "unsupported" | "failed" | "stopped";

/** The transport's stream handle. `url`/`stream` live on `KeelHttp`; the store
 * only needs the shape, so a harness can supply its own. */
export interface StorageEventsApi {
  storageStream(handlers: StorageStreamHandlers): () => void;
}

/** How many consecutive transient failures the stream retries before it
 * reports `offline` and the page falls back to the poll. */
export const STORAGE_STREAM_MAX_RETRIES = 4;

/** The retry ladder: 1s, 2s, 4s, 8s, then the last rung repeats. Bounded so a
 * dead server is not hammered, and short enough that a proxy blip recovers
 * without the reader noticing. */
export function storageStreamRetryDelayMs(attempt: number): number {
  return Math.min(8_000, 1_000 * Math.pow(2, Math.min(Math.max(attempt, 0), 3)));
}

/** The badge's one label. The facts are passed in so the rule is pure and
 * testable, and so "the deployment says no" is never confused with "the
 * capability document has not answered yet":
 *
 *   live          the tail is open;
 *   reconnecting  a transient failure's bounded retry is running;
 *   unsupported   the deployment's `storage.events` is explicitly off, or the
 *                 route itself answered "unsupported" — the only two facts
 *                 that justify claiming the deployment cannot do realtime;
 *   fallback      any other non-live state (a 403/failed tail, or a capability
 *                 document that has not answered): the page is polling and the
 *                 label only states that, never an unsupported verdict;
 *   connecting    the first attempt is still in flight. */
export function storageStreamBadgeLabel(params: {
  live: boolean;
  state: StorageStreamState;
  offline: StorageStreamOfflineReason | null;
  capabilityKnown: boolean;
  eventsOn: boolean;
}): string {
  if (params.live) return "实时";
  if (params.state === "reconnecting") return "重连中";
  if (params.offline === "unsupported" || (params.capabilityKnown && !params.eventsOn)) {
    return "不支持实时 · 兜底读取";
  }
  if (params.offline === "failed" || params.offline === "permission") return "兜底读取";
  // Capability unknown (the document has not answered, or lacks the key) with
  // the stream not running: say only that the page falls back.
  if (!params.eventsOn) return "兜底读取";
  return "连接中";
}

/** One `event: storage` payload. A malformed body is `unknown` (the page
 * re-reads), never an invented mount/health pair. */
export function parseStorageEvent(value: unknown): StorageEventView {
  const body = asRecord(value);
  const rawType = asText(body.type);
  const type: StorageEventView["type"] =
    rawType === "mount" || rawType === "bindings" ? rawType : "unknown";
  const event: StorageEventView = { type };
  const revision = body.revision;
  if (typeof revision === "number" && Number.isFinite(revision)) event.revision = revision;
  const mount = asText(body.mount);
  if (mount) event.mount = mount;
  const health = asText(body.health);
  if (health) event.health = health;
  const scopes = listOf(body.scopes)
    .map((scope) => asText(scope))
    .filter((scope) => scope !== "");
  if (scopes.length > 0) event.scopes = scopes;
  const at = asText(body.at);
  if (at) event.at = at;
  return event;
}

/** `event: snapshot`. A body without a core mount is malformed (the handler
 * always sends one); the caller keeps its current projections and re-reads
 * rather than rendering an empty topology. */
export function parseStorageEventSnapshot(value: unknown): StorageEventSnapshotView | null {
  const body = asRecord(value);
  const coreMount = asText(body.coreMount);
  if (!coreMount) return null;
  return {
    coreMount,
    bindingsRevision: numberOr(body.bindingsRevision, 0),
    mounts: listOf(body.mounts)
      .map((entry) => parseMount(entry, asText(asRecord(entry).name) === coreMount))
      .filter((mount): mount is StorageMountView => mount !== null),
    bindings: parseBindingsList(body.bindings),
  };
}

/** The normalised failure the page draws. `kind` is the designed face, not the
 * raw status:
 *   permission  403 — the caller may not read (or write) the topology;
 *   not-wired   503 `storage_not_configured` — this deployment serves no seam;
 *   conflict    409 `revision_conflict` — the matrix moved under the write;
 *   refused     400 — the request was refused (core, unknown mount, bad scope);
 *   probe       503 `storage_probe_failed` — the check itself failed;
 *   network     no status at all (transport/offline);
 *   error       anything else. */
export type StorageFailureKind =
  | "permission"
  | "not-wired"
  | "conflict"
  | "refused"
  | "probe"
  | "network"
  | "error";

export interface StorageFailure {
  kind: StorageFailureKind;
  status: number | null;
  code?: string;
  message: string;
  /** The revision named by a 409 answer, when the server sent one. */
  revision?: number;
}

/** The storage API's stable codes (`internal/harnessapi/storage.go`). */
const STORAGE_CODES = {
  notConfigured: "storage_not_configured",
  forbidden: "storage_forbidden",
  notFound: "mount_not_found",
  badRequest: "storage_bad_request",
  coreImmutable: "core_immutable",
  conflict: "revision_conflict",
  probeFailed: "storage_probe_failed",
} as const;

/** The health words in the reader's language. An unknown server word is shown
 * verbatim (never silently mapped to healthy). */
export function storageHealthLabel(health: StorageHealth): string {
  switch (health) {
    case "healthy":
      return "正常";
    case "degraded":
      return "降级";
    case "unavailable":
      return "不可用";
    case "unchecked":
      return "未检查";
    default:
      return "未知";
  }
}

/** A health word's badge tone (colour is never the only channel: the label
 * carries the meaning too). */
export function storageHealthTone(health: StorageHealth): "success" | "warning" | "destructive" | "secondary" {
  switch (health) {
    case "healthy":
      return "success";
    case "degraded":
      return "warning";
    case "unavailable":
      return "destructive";
    default:
      return "secondary";
  }
}

/** Is this mount's namespace for `scope` known to be empty? The API does not
 * count rows, so the page can only say "a rebind never moves data"; the
 * warning is phrased from that fact, not from a guess. */
export function rebindWarning(scope: StorageScope, from: string, to: string): string | null {
  if (scope === "core") return null;
  if (!to || from === to) return null;
  return `把 ${scope} 改绑到 ${to} 不会搬运数据：${from} 上旧的 ${scope} 命名空间会保留；除非 ${to} 上已有该命名空间的数据，否则新命名空间从空开始。`;
}

/** The core row is the one binding the API refuses to change. A write that
 * names it is a request bug, so the page never sends it; this keeps the matrix
 * honest if a draft ever carried it. */
export function isBindableScope(scope: StorageScope): boolean {
  return scope !== "core";
}

/** The scope's reader-facing name. */
export function storageScopeLabel(scope: StorageScope): string {
  switch (scope) {
    case "core":
      return "Core（核心库）";
    case "board":
      return "Board（任务看板）";
    case "superagent":
      return "Superagent（员工端）";
    default:
      return scope;
  }
}

/** `PUT /v1/storage/bindings` body. `expectedRevision` is the value the reader
 * last saw; the server refuses a stale one with 409. */
export interface StorageBindingsWriteRequest {
  bindings: Record<string, string>;
  expectedRevision: number;
}

/** The draft the matrix edits: one chosen mount per writable scope, seeded from
 * the persisted bindings. */
export type StorageBindingDraft = Record<"board" | "superagent", string>;

/** Seed the draft from a persisted matrix. A missing row (a store that has not
 * written defaults yet) inherits the core mount, which is what first boot does. */
export function bindingDraftOf(view: StorageBindingsView | null, coreMount: string): StorageBindingDraft {
  const byScope = (scope: StorageScope): string =>
    view?.bindings.find((row) => row.scope === scope)?.mount ?? coreMount;
  return { board: byScope("board"), superagent: byScope("superagent") };
}

/** The write body for a draft: only the scopes that actually change, so a
 * reader who opens the section and presses 保存 does not manufacture a write
 * (and cannot trip a 409 or an audit row) for an unchanged matrix. */
export function bindingWriteOf(
  draft: StorageBindingDraft,
  persisted: StorageBindingDraft,
  expectedRevision: number,
): StorageBindingsWriteRequest | null {
  const bindings: Record<string, string> = {};
  for (const scope of ["board", "superagent"] as const) {
    const next = draft[scope].trim();
    if (!next) continue;
    if (next === persisted[scope]) continue;
    bindings[scope] = next;
  }
  if (Object.keys(bindings).length === 0) return null;
  return { bindings, expectedRevision };
}

/** Does the draft differ from what is persisted? (Controls the save button's
 * disabled state and the dirty note.) */
export function draftIsDirty(draft: StorageBindingDraft, persisted: StorageBindingDraft): boolean {
  return draft.board !== persisted.board || draft.superagent !== persisted.superagent;
}

/** The mounts a scope may be bound to: every declared mount (core included —
 * a module may live on the core mount), in name order. */
export function bindingMountOptions(mounts: StorageMountView[]): string[] {
  return mounts
    .map((mount) => mount.name)
    .filter((name) => name !== "")
    .sort((a, b) => a.localeCompare(b));
}

/** Which mounts a scope currently uses, for the mount cards. The API sends
 * `boundScopes`; this helper is the display join (never a second truth). */
export function scopesUsing(mount: StorageMountView): StorageScope[] {
  return mount.boundScopes;
}

/** Do any of the bound scopes sit on a mount that is currently unavailable?
 * A bound mount's failure is a real readiness fact; an *unbound* mount's is
 * only degraded (the spec's startup rule). */
export function boundMountsBroken(mounts: StorageMountView[]): StorageMountView[] {
  return mounts.filter(
    (mount) => mount.health === "unavailable" && mount.boundScopes.length > 0,
  );
}

/** Mounts whose health has never been read this process: the page probes these
 * on entry so the topology is not shown as `unchecked` forever. */
export function mountsNeedingProbe(mounts: StorageMountView[]): StorageMountView[] {
  return mounts.filter((mount) => mount.health === "unchecked");
}

/** The mount by name, or `undefined` (the page resolves the core row and a
 * binding target through this, never through an index). */
export function mountNamed(mounts: StorageMountView[], name: string): StorageMountView | undefined {
  return mounts.find((mount) => mount.name === name);
}

/** The engine descriptor by kind, for the mount card's badge row. */
export function engineNamed(engines: StorageEngineView[], kind: string): StorageEngineView | undefined {
  return engines.find((engine) => engine.kind === kind);
}

/** The engine capability badges, in a stable order, from the API's booleans.
 * Nothing here is hardcoded per engine: the page shows whatever the
 * descriptor says (SQLite reports embedded + single-process, no RLS and no
 * SQL LISTEN/NOTIFY; cross-process wakeups and queues come from
 * liustack/sqlite's cdc/queue APIs). */
export function engineCapabilityBadges(engine: StorageEngineView): Array<{ label: string; on: boolean }> {
  const caps = engine.capabilities;
  return [
    { label: "持久化", on: caps.durable },
    { label: "自带迁移", on: caps.migrations },
    { label: "行级安全 (RLS)", on: caps.rowLevelSecurity },
    { label: "跨进程租约", on: caps.crossProcessLeases },
    { label: "LISTEN/NOTIFY", on: caps.listenNotify },
    { label: "内嵌", on: caps.embedded },
    { label: "多进程", on: caps.multiProcess },
    { label: "需要 DSN", on: caps.requiresDSN },
  ];
}

/** One engine's placement line: built-in/default and single-process, or
 * external and DSN-required. Read from the descriptor, not from the kind. */
export function enginePlacement(engine: StorageEngineView): string {
  const parts: string[] = [];
  parts.push(engine.builtIn ? "内置" : "外部");
  if (engine.capabilities.requiresDSN) parts.push("需要外部 DSN");
  parts.push(engine.capabilities.multiProcess ? "多进程" : "单进程");
  if (engine.capabilities.embedded) parts.push("嵌入进程内");
  return parts.join(" · ");
}

/** Is the engine the built-in default core engine? (`sqlite` today; the
 * descriptor's `builtIn` bit is what the page reads.) */
export function engineIsDefaultCore(engine: StorageEngineView): boolean {
  return engine.builtIn;
}

/** The TOML a reader copies to declare a mount. The page never writes a file:
 * this is a *sample* built from the reader's choice of engine, with the mount
 * name they typed, and it says so in the surrounding copy.
 *
 * It deliberately renders only the appendable `[[storage.mounts]]` block, not
 * `[storage] core_mount`: a snippet that repeated the core selection could
 * overwrite a deployment whose core mount is not `local` (core is immutable
 * through the API, so a copied `core_mount` line is the one harmful thing this
 * sample could do). */
export function mountTomlSnippet(name: string, engine: StorageEngineKind): string {
  // Only liustack/sqlite is compiled in (issue #749); engine is accepted for
  // call-site compatibility and there is exactly one valid snippet.
  void engine;
  const mount = name.trim() || "team-sqlite";
  return [
    "[[storage.mounts]]",
    `name = "${mount}"`,
    'engine = "sqlite"',
    `path = "/path/to/${mount}.db"   # 换成真实控制库路径；租户目录默认 <path>.tenants`,
    'busy_timeout = "5s"',
    "wal_limit = 67108864",
    'synchronous = "NORMAL"',
  ].join("\n");
}

/** The engine kinds the sample snippet offers. A kind the registry does not
 * compile in must not be offered: the page passes the registry's kinds.
 * liustack/sqlite is the only engine (issue #749). */
export type StorageEngineKind = "sqlite";

/** Does the registry compile in `kind`? */
export function engineKindAvailable(engines: StorageEngineView[], kind: string): boolean {
  return engines.some((engine) => engine.kind === kind);
}

/** Where a rebind takes effect: the next start. Used by the banner. */
export const STORAGE_RESTART_SENTENCE =
  "绑定已保存；当前进程继续使用已经打开的命名空间，重启后生效。";

/** The reference document the page points at. The UI does not write config. */
export const STORAGE_DOCS_PATH = "docs/STORAGE-MOUNTS.md";

// ---- parsing ---------------------------------------------------------------

const asRecord = (value: unknown): Record<string, unknown> =>
  value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};

const asText = (value: unknown): string => (typeof value === "string" ? value : "");

const numberOr = (value: unknown, fallback = 0): number =>
  typeof value === "number" && Number.isFinite(value) ? value : fallback;

const listOf = (value: unknown): unknown[] => (Array.isArray(value) ? value : []);

const boolOf = (value: unknown): boolean => value === true;

/** One scope value; an unknown word is dropped rather than coerced. */
const asScope = (value: unknown): StorageScope | undefined => {
  const text = asText(value);
  return text === "core" || text === "board" || text === "superagent" ? text : undefined;
};

/** The health word; an empty word is `unchecked` (the server's own default for
 * a mount it has not probed), and an unknown word is `unknown` (shown verbatim,
 * never mapped to healthy). */
const asHealth = (value: unknown): StorageHealth => {
  switch (asText(value)) {
    case "healthy":
      return "healthy";
    case "degraded":
      return "degraded";
    case "unavailable":
      return "unavailable";
    case "unchecked":
    case "":
      return "unchecked";
    default:
      return "unknown";
  }
};

function parseEngineSetting(value: unknown): StorageEngineSettingField | null {
  const row = asRecord(value);
  const key = asText(row.key);
  if (!key) return null;
  const field: StorageEngineSettingField = {
    key,
    label: asText(row.label) || key,
    kind: asText(row.kind) || "string",
    required: boolOf(row.required),
    secret: boolOf(row.secret),
  };
  const enumValues = listOf(row.enum)
    .map((item) => asText(item))
    .filter((item) => item !== "");
  if (enumValues.length > 0) field.enum = enumValues;
  if (row.default !== undefined) field.defaultValue = row.default;
  return field;
}

function parseEngine(value: unknown): StorageEngineView | null {
  const row = asRecord(value);
  const kind = asText(row.kind);
  if (!kind) return null;
  const caps = asRecord(row.capabilities);
  return {
    kind,
    displayName: asText(row.displayName) || kind,
    version: asText(row.version) || undefined,
    builtIn: boolOf(row.builtIn),
    capabilities: {
      durable: boolOf(caps.durable),
      migrations: boolOf(caps.migrations),
      rowLevelSecurity: boolOf(caps.rowLevelSecurity),
      crossProcessLeases: boolOf(caps.crossProcessLeases),
      listenNotify: boolOf(caps.listenNotify),
      embedded: boolOf(caps.embedded),
      multiProcess: boolOf(caps.multiProcess),
      requiresDSN: boolOf(caps.requiresDSN),
    },
    settings: listOf(row.settings)
      .map(parseEngineSetting)
      .filter((field): field is StorageEngineSettingField => field !== null),
  };
}

/** `GET /v1/storage/engines`. A missing `engines` array is an empty registry,
 * not an error: the route legitimately answers no compiled-in engine only in
 * a broken build, and the page says "no engine descriptors". */
export function parseStorageEngines(value: unknown): StorageEnginesView {
  const body = asRecord(value);
  return {
    engines: listOf(body.engines)
      .map(parseEngine)
      .filter((engine): engine is StorageEngineView => engine !== null),
  };
}

function parseMount(value: unknown, fallbackCore = false): StorageMountView | null {
  const row = asRecord(value);
  const name = asText(row.name);
  if (!name) return null;
  const mount: StorageMountView = {
    name,
    engine: asText(row.engine),
    core: boolOf(row.core) || fallbackCore,
    boundScopes: listOf(row.boundScopes)
      .map(asScope)
      .filter((scope): scope is StorageScope => scope !== undefined),
    location: asText(row.location),
    health: asHealth(row.health),
  };
  const detail = asText(row.detail);
  if (detail) mount.detail = detail;
  const checkedAt = asText(row.checkedAt);
  if (checkedAt) mount.checkedAt = checkedAt;
  return mount;
}

/** One mount (`GET /v1/storage/mounts/{name}`): the same projection as a list
 * row. A body without a name is malformed. */
export function parseStorageMount(value: unknown): StorageMountView {
  const mount = parseMount(value);
  if (!mount) throw new Error("服务端返回了无法识别的存储挂载");
  return mount;
}

/** `GET /v1/storage/mounts`. A mount list is always present (the core mount
 * exists by construction); an empty array is the page's empty face. */
export function parseStorageMounts(value: unknown): StorageMountsView {
  const body = asRecord(value);
  const coreMount = asText(body.coreMount);
  const mounts = listOf(body.mounts)
    .map((entry) => parseMount(entry, asText(asRecord(entry).name) === coreMount))
    .filter((mount): mount is StorageMountView => mount !== null);
  return {
    coreMount,
    bindingsRevision: numberOr(body.bindingsRevision, 0),
    mounts,
  };
}

function parseBinding(value: unknown): StorageBindingView | null {
  const row = asRecord(value);
  const scope = asScope(row.scope);
  const mount = asText(row.mount);
  if (!scope || !mount) return null;
  const binding: StorageBindingView = {
    scope,
    mount,
    revision: numberOr(row.revision, 0),
  };
  const updatedAt = asText(row.updatedAt);
  if (updatedAt) binding.updatedAt = updatedAt;
  return binding;
}

const parseBindingsList = (value: unknown): StorageBindingView[] =>
  listOf(value)
    .map(parseBinding)
    .filter((binding): binding is StorageBindingView => binding !== null);

/** `GET /v1/storage/bindings` (and the matrix inside a write answer). */
export function parseStorageBindings(value: unknown): StorageBindingsView {
  const body = asRecord(value);
  return { revision: numberOr(body.revision, 0), bindings: parseBindingsList(body.bindings) };
}

/** The answer to `PUT /v1/storage/bindings`. `restartRequired` defaults to
 * true: the spec says a committed write always needs a restart, so a missing
 * field must not tell a reader otherwise. */
export function parseStorageBindingsWrite(value: unknown): StorageBindingsWriteView {
  const body = asRecord(value);
  return {
    ...parseStorageBindings(body),
    restartRequired: body.restartRequired !== false,
  };
}

/** `POST /v1/storage/mounts/{name}/probe`. The mount block is the redacted
 * projection; `error` is the readable probe failure. A body without a mount is
 * malformed (the route always sends one). */
export function parseStorageProbe(value: unknown): StorageProbeView {
  const body = asRecord(value);
  const mount = parseMount(body.mount);
  if (!mount) throw new Error("服务端返回了无法识别的存储探测结果");
  const probe: StorageProbeView = { mount };
  const error = asText(body.error);
  if (error) probe.error = error;
  const code = asText(body.code);
  if (code) probe.code = code;
  return probe;
}

// ---- errors ----------------------------------------------------------------

/** The status/code pair, when the error is the transport's own refusal. */
const statusOf = (error: unknown): number | null => {
  const status = (error as { status?: unknown })?.status;
  return typeof status === "number" ? status : null;
};

const codeOf = (error: unknown): string | undefined => {
  const code = (error as { code?: unknown })?.code;
  return typeof code === "string" && code !== "" ? code : undefined;
};

const messageOf = (error: unknown): string => {
  if (error instanceof Error && error.message) return error.message;
  return String(error);
};

/** The designed face for one storage failure. Order matters: a code is more
 * specific than its status (a `storage_probe_failed` 503 is not "not wired"),
 * and a 409 is whichever code the server used (`revision_conflict` today). */
export function storageFailureOf(error: unknown): StorageFailure {
  const status = statusOf(error);
  const code = codeOf(error);
  const message = messageOf(error);
  if (status === 409 || code === STORAGE_CODES.conflict) {
    const revision = (error as { revision?: unknown })?.revision;
    return {
      kind: "conflict",
      status,
      code,
      message,
      ...(typeof revision === "number" && Number.isFinite(revision) ? { revision } : {}),
    };
  }
  if (status === 403 || code === STORAGE_CODES.forbidden) {
    return { kind: "permission", status, code, message };
  }
  if (code === STORAGE_CODES.probeFailed) {
    return { kind: "probe", status, code, message };
  }
  if (status === 503 && code === STORAGE_CODES.notConfigured) {
    return { kind: "not-wired", status, code, message };
  }
  if (status === 400 || code === STORAGE_CODES.coreImmutable || code === STORAGE_CODES.badRequest) {
    return { kind: "refused", status, code, message };
  }
  if (status === 404 || code === STORAGE_CODES.notFound) {
    return { kind: "refused", status, code, message };
  }
  if (status === null) return { kind: "network", status, code, message };
  return { kind: "error", status, code, message };
}

/** The sentence the page shows for a failure. A probe failure keeps its
 * readable server text; every other face names the state. */
export function storageFailureTitle(failure: StorageFailure, action: "read" | "write" | "probe"): string {
  if (action === "probe") {
    return failure.kind === "not-wired" ? "存储探测没有接线" : "连接测试失败";
  }
  if (failure.kind === "permission") {
    return action === "write" ? "没有修改绑定的权限" : "没有读取存储拓扑的权限";
  }
  if (failure.kind === "not-wired") return "这个部署没有接入存储管理";
  if (failure.kind === "conflict") return "绑定已经被其他客户端更新";
  if (failure.kind === "refused") return action === "write" ? "绑定被服务端拒绝" : "存储拓扑读取被拒绝";
  if (failure.kind === "network") return "无法连接 Keel 服务";
  return action === "write" ? "绑定保存失败" : "存储拓扑读取失败";
}

/** Is this a failure the reader can fix by retrying the same read? */
export function storageFailureRetryable(failure: StorageFailure): boolean {
  return failure.kind === "network" || failure.kind === "error" || failure.kind === "probe";
}

/** Tests only: the codes are part of the wire contract, so a test can name
 * them without copying string literals that could drift. */
export const STORAGE_FAILURE_CODES = STORAGE_CODES;

/** How the page may act on the topology. Two independent facts decide it:
 *   - the deployment answered a topology read at all (`wired`);
 *   - the caller holds the write bit. The bit alone is not the truth (today the
 *     backend wires `storage.manage` per deployment, not per principal), so a
 *     read's own 403 (`permission`) always wins: it is the designed read-only
 *     face, and it disables every write control with its reason. */
export type StorageAccess = "read-write" | "read-only-permission" | "read-only-capability" | "unavailable";

export function storageAccess(wired: boolean, permission: boolean, capabilityOn: boolean): StorageAccess {
  if (!wired || permission) {
    if (permission) return "read-only-permission";
    return "unavailable";
  }
  return capabilityOn ? "read-write" : "read-only-capability";
}

/** Only `read-write` offers the writes; every other state explains itself. */
export function storageIsWritable(access: StorageAccess): boolean {
  return access === "read-write";
}

/** The routes this surface needs. A transport that implements them is the live
 * `KeelHttp` or an in-memory harness built on it; a transport without them
 * leaves the page saying the surface is not wired (it never invents rows). */
export interface StorageApi {
  storageEngines(): Promise<StorageEnginesView>;
  storageMounts(): Promise<StorageMountsView>;
  storageMount(name: string): Promise<StorageMountView>;
  storageProbeMount(name: string): Promise<StorageProbeView>;
  storageBindings(): Promise<StorageBindingsView>;
  saveStorageBindings(request: StorageBindingsWriteRequest): Promise<StorageBindingsWriteView>;
}

/** The type the store's signal carries, so a screen never imports the parser. */
export type StoragePanel = {
  mounts: StorageMountsView | null;
  engines: StorageEnginesView | null;
  bindings: StorageBindingsView | null;
};
