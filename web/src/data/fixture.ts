// The fixture transport: a local, scripted keel service for development runs
// (`?fixture=1` on the page, `host.params.fixture` elsewhere). It implements
// the same `EventSource` / `SurfaceCommands` / session-list surface as
// `KeelHttp`, so the UI is the same either way — but nothing in the product
// selects it: a failed connection is offline with its own reason and retry.
//
// The scripts reproduce the shapes the kernel writes (user.message with
// delivery, assistant.message with inputSeqs/toolCall blocks, tool.result,
// compaction, decision, run.finished) and the queue/guide rules: a guide sent
// to an idle session is queued; a guide sent while running joins the turn and
// is consumed by the next assistant message; stop leaves queued input alone.
import type {
  AttachmentRef,
  CheckpointPolicyUpdate,
  CheckpointPolicyValues,
  CheckpointPolicyView,
  CliCapabilityView,
  CommandCatalogView,
  CommandExecutionView,
  CommandTarget,
  CommandView,
  ConnectionState,
  DecisionDeadlineAdjustment,
  DecisionView,
  Delivery,
  EventSource,
  PagedEventSource,
  FireResultView,
  McpAppCatalogueView,
  ModelOptionSpecsView,
  ModelPricingView,
  ModelPropertiesView,
  ModelCatalogFacts,
  ModelCatalogLookupResult,
  ModelCatalogResponse,
  ModelCatalogStatusView,
  ModelsResponse,
  ModelsSettingsReset,
  ModelsSettingsSaved,
  ModelsSettingsView,
  ModelSelection,
  ModelView,
  PluginsView,
  ProviderCredentialSaved,
  ProbeModelView,
  ProviderProbeView,
  ProviderView,
  ProvidersResponse,
  RetryResult,
  SecretMeta,
  SecretSaved,
  SecretsView,
  SendOptions,
  DeliverablesOptions,
  DeliverablesView,
  SessionExportOptions,
  SessionExportView,
  SessionFilesQuery,
  SessionFilesView,
  SessionFileView,
  SessionSearchOptions,
  SessionSearchView,
  SessionSummary,
  SessionTasksView,
  SessionAccessMode,
  SessionAccessModeResult,
  PendingInputsResponse,
  SettingsApi,
  FilePreviewView,
  TaskPanelView,
  SettingsIssue,
  SkillDetailView,
  SkillInstallRequest,
  SkillRecordView,
  SkillSourceView,
  SkillsSettingsView,
  SkillUpdateRequest,
  SkillUpdateResult,
  TriggersView,
  UiCommands,
  WireEvent,
} from "./contract";
import { KeelApiError } from "./http";
import { can } from "./permissions";
import type { UpdateChannel, UpdateStatus } from "./update";
import { providerCredentialSecretName } from "./model-catalog";
import { FixtureBoard } from "./fixture-board";
import type { BoardApi, BoardStreamOptions } from "./board-wire";
import {
  FixtureIdentity,
  type FixtureIdentityOptions,
  fixtureAccountId,
  fixtureBotId,
  fixtureCurrentAccountId,
  fixtureFileHash,
  fixtureForkSessionId,
  fixtureRunSessionId,
  fixtureTenantId,
} from "./fixture-identity";
import { demoOarEvents, demoOarProjection, FIXTURE_OAR_SESSION_ID } from "./fixture-oar";
import { registerFixtureBlob, registerFixtureIconUploader } from "./blob-image";
import type {
  AccountKeyView,
  AccountView,
  AuditEventView,
  AuditQuery,
  BotKeyView,
  BotView,
  CreateAccountInput,
  CreateBotInput,
  CreateTeamBotInput,
  IdentityPage,
  PermissionGroupDetail,
  PermissionGroupSummary,
  RosterEntry,
  ShareInput,
  ShareResourceKind,
  ShareView,
  ShareWriteResult,
  PermissionScope,
  TeamBotView,
  UpdateBotInput,
  UpdateTeamBotInput,
  WhoAmI,
} from "./identity";
import type { CreateAccountResult, IssuedAccountKeyView } from "./identity-api";
import type { CreateProjectInput, PinSnapshot, ProjectDetail, WorkProject } from "./work-contract";
import type {
  ProfileView,
  RoleView,
  RunStartView,
  SessionCancelView,
  SessionEventView,
  SubagentView,
  TeamTasksView,
} from "./bots-wire";
import type { ExternalProjectionView } from "./oar-projection";
import demoShot from "../../assets/demo-shot.png";

type Subscriber = {
  cursor: number;
  partials: boolean;
  onEvent: (event: WireEvent) => void;
  onPartial?: (p: { text: string; turnId?: string }) => void;
  onState: (s: ConnectionState["status"]) => void;
};

type QueuedInput = { seq: number; requestId: string; text: string; delivery: Delivery };

type Peer = {
  id: string;
  meta: SessionSummary;
  events: WireEvent[];
  nextSeq: number;
  running: boolean;
  queue: QueuedInput[];
  timers: number[];
  subscribers: Subscriber[];
  drainPaused: boolean;
};

/** One durable command invocation of the demo transport. The real host keeps
 * this in PostgreSQL; the fixture keeps the same state machine in memory so a
 * replay and a destructive decision are exercised, not faked. */
type FixtureCommandInvocation = {
  requestId: string;
  command: string;
  source: string;
  args: Record<string, unknown>;
  status: string;
  decisionId: string;
  result?: CommandExecutionView;
};

/** Demo models.csv catalog rows used by the fixture transport's lookup: the
 * same creator facts the embedded Go catalog holds for the demo ids, so the
 * match card, 参考值 label and apply-defaults flow are reachable without a
 * live server. `config` is the ready-to-save providerModelRules shape. */
const DEMO_CATALOG_ROWS: Record<
  string,
  {
    providerId: string;
    displayName: string;
    family?: string;
    kind: string;
    iconName?: string;
    facts: ModelCatalogFacts;
    config: Record<string, unknown>;
    sourceSha256: string;
  }
> = {
  "deepseek-v4.1-flash": {
    providerId: "deepseek",
    displayName: "DeepSeek: DeepSeek V4.1 Flash",
    kind: "llm",
    iconName: "deepseek",
    sourceSha256: "e93b1cf3e9c54f1b8453b6beebb873a4faa52e773386f8d1cb231a4ba4addbf7",
    facts: {
      contextWindow: 1048576,
      maxOutput: 943718,
      inputModalities: ["text", "image"],
      outputModalities: ["text"],
      reasoning: true,
      toolCall: true,
      structuredOutput: true,
      reasoningModes: ["effort"],
      reasoningEffort: { values: ["none", "low", "high", "max"], default: "high", mandatory: false },
      pricing: { currency: "USD", input: 0.049999999999999996, output: 0.24, cacheRead: 0.018 },
      avgCacheHitRatePct: 99,
      subcategories: ["chat", "reasoning", "vision"],
      sources: ["openrouter-models-json"],
    },
    config: {
      providerType: "llm",
      properties: {
        inputFormat: { text: true, image: true, video: false, audio: false, pdf: false },
        outputFormat: { text: true, image: false, video: false, audio: false },
        contextWindow: 1048576,
        supportsToolCall: true,
        supportsJsonSchemaOutput: true,
      },
      options: {
        maxOutputTokens: { max: 943718 },
        reasoningLevel: {
          values: ["off", "low", "high", "max"],
          map: { off: {}, low: {}, high: {}, max: {} },
        },
      },
      pricing: {
        currency: "USD",
        unit: "per_1m_tokens",
        baseline: { input: 0.049999999999999996, output: 0.24, cacheRead: 0.018 },
        source: "openrouter-models-json",
      },
      taxonomy: { kind: "llm", subcategories: ["chat", "reasoning", "vision"] },
    },
  },
  "claude-sonnet-5": {
    providerId: "anthropic",
    displayName: "Claude Sonnet 5",
    family: "claude-sonnet",
    kind: "llm",
    iconName: "anthropic",
    sourceSha256: "aefd539dc3a69c8100205303945f69557d7228bfff7b2097e6153e43ea32e3d6",
    facts: {
      contextWindow: 1000000,
      maxOutput: 128000,
      inputModalities: ["text", "image", "pdf"],
      outputModalities: ["text"],
      reasoning: true,
      toolCall: true,
      structuredOutput: true,
      webSearch: true,
      systemMessages: true,
      reasoningModes: ["toggle", "effort"],
      reasoningEffort: { values: ["low", "medium", "high", "xhigh", "max"], default: "high", mandatory: false },
      pricing: { currency: "USD", input: 2, output: 10, cacheRead: 0.2, cacheWrite: 2.5 },
      avgCacheHitRatePct: 98,
      subcategories: ["chat", "reasoning", "vision"],
      sources: ["models.dev"],
    },
    config: {
      providerType: "llm",
      properties: {
        inputFormat: { text: true, image: true, video: false, audio: false, pdf: true },
        outputFormat: { text: true, image: false, video: false, audio: false },
        contextWindow: 1000000,
        supportsToolCall: true,
        supportsJsonSchemaOutput: true,
        supportsNativeWebSearch: true,
      },
      options: {
        maxOutputTokens: { max: 128000 },
        reasoningLevel: {
          values: ["low", "medium", "high", "xhigh", "max"],
          map: { low: {}, medium: {}, high: {}, xhigh: {}, max: {} },
        },
      },
      pricing: {
        currency: "USD",
        unit: "per_1m_tokens",
        baseline: { input: 2, output: 10, cacheRead: 0.2, cacheWrite: 2.5 },
        source: "models.dev",
      },
      taxonomy: { kind: "llm", subcategories: ["chat", "reasoning", "vision"] },
    },
  },
  "gpt-5.2": {
    providerId: "openai",
    displayName: "GPT-5.2",
    family: "gpt",
    kind: "llm",
    iconName: "openai",
    sourceSha256: "9ac01a6a1c2e4dd9c9fea22d1add945b69403bfbc9d1eb23a1dc94316382b305",
    facts: {
      contextWindow: 400000,
      maxOutput: 128000,
      inputModalities: ["text", "image"],
      outputModalities: ["text"],
      reasoning: true,
      toolCall: true,
      structuredOutput: true,
      webSearch: true,
      systemMessages: true,
      midConversationSystemMessages: true,
      reasoningModes: ["effort"],
      reasoningEffort: { values: ["none", "low", "medium", "high", "xhigh"], default: "medium", mandatory: false },
      pricing: { currency: "USD", input: 1.75, output: 14, cacheRead: 0.175 },
      avgCacheHitRatePct: 96,
      subcategories: ["chat", "reasoning", "vision"],
      sources: ["models.dev"],
    },
    config: {
      providerType: "llm",
      properties: {
        inputFormat: { text: true, image: true, video: false, audio: false, pdf: false },
        outputFormat: { text: true, image: false, video: false, audio: false },
        contextWindow: 400000,
        supportsToolCall: true,
        supportsJsonSchemaOutput: true,
        supportsNativeWebSearch: true,
      },
      options: {
        maxOutputTokens: { max: 128000 },
        reasoningLevel: {
          values: ["off", "low", "medium", "high", "xhigh"],
          map: { off: {}, low: {}, medium: {}, high: {}, xhigh: {} },
        },
      },
      pricing: {
        currency: "USD",
        unit: "per_1m_tokens",
        baseline: { input: 1.75, output: 14, cacheRead: 0.175 },
        source: "models.dev",
      },
      taxonomy: { kind: "llm", subcategories: ["chat", "reasoning", "vision"] },
    },
  },
  "claude-haiku-4-5": {
    providerId: "anthropic",
    displayName: "Claude Haiku 4.5 (latest)",
    family: "claude-haiku",
    kind: "llm",
    iconName: "anthropic",
    sourceSha256: "aefd539dc3a69c8100205303945f69557d7228bfff7b2097e6153e43ea32e3d6",
    facts: {
      contextWindow: 200000,
      maxOutput: 64000,
      inputModalities: ["text", "image", "pdf"],
      outputModalities: ["text"],
      reasoning: true,
      toolCall: true,
      structuredOutput: true,
      webSearch: true,
      systemMessages: true,
      reasoningModes: ["toggle", "budget_tokens"],
      reasoningBudget: { min: 1024 },
      pricing: { currency: "USD", input: 1, output: 5, cacheRead: 0.1, cacheWrite: 1.25 },
      avgCacheHitRatePct: 98,
      subcategories: ["chat", "reasoning", "vision"],
      sources: ["models.dev"],
    },
    config: {
      providerType: "llm",
      properties: {
        inputFormat: { text: true, image: true, video: false, audio: false, pdf: true },
        outputFormat: { text: true, image: false, video: false, audio: false },
        contextWindow: 200000,
        supportsToolCall: true,
        supportsJsonSchemaOutput: true,
        supportsNativeWebSearch: true,
      },
      options: { maxOutputTokens: { max: 64000 } },
      pricing: {
        currency: "USD",
        unit: "per_1m_tokens",
        baseline: { input: 1, output: 5, cacheRead: 0.1, cacheWrite: 1.25 },
        source: "models.dev",
      },
      taxonomy: { kind: "llm", subcategories: ["chat", "reasoning", "vision"] },
    },
  },
};

/** The demo catalog row for an (providerId, modelId), if any. */
const demoCatalogRow = (modelId: string, providerId: string) => {
  const row = Object.hasOwn(DEMO_CATALOG_ROWS, modelId) ? DEMO_CATALOG_ROWS[modelId] : undefined;
  return row && row.providerId === providerId ? row : undefined;
};

const demoCatalogMatch = (raw: string, providerId?: string, kind?: string): ModelCatalogLookupResult => {
  const query = raw.trim();
  const stripped = query.includes("/") ? query.slice(query.indexOf("/") + 1) : query;
  const rows = Object.entries(DEMO_CATALOG_ROWS).filter(
    ([, row]) => (!providerId || row.providerId === providerId) && (!kind || row.kind === kind),
  );
  const exact = rows.find(([id]) => id === stripped)
    ?? rows.find(([id]) => id.toLowerCase() === stripped.toLowerCase());
  if (exact) {
    const [id, row] = exact;
    return {
      query,
      modelId: id,
      providerId: row.providerId,
      displayName: row.displayName,
      family: row.family,
      kind: row.kind,
      matched: true,
      matchedBy: id === stripped ? "exact" : "case-insensitive",
      confidence: id === stripped ? "confirmed" : "reference",
      approximate: id !== stripped,
      kindMatched: false,
      iconName: row.iconName,
      iconMarkKind: row.iconName ? "brand" : undefined,
      iconLicense: row.iconName ? "MIT" : undefined,
      facts: row.facts,
      config: row.config,
      source: {
        source: "embedded",
        release: "v2026.12.27.2",
        commit: "df47dbd9e3fc16cab2e09978bb608f3fa9aac996",
        sha256: "4afc22e70d9158dae42b2186debe07526c49246be6a0cc60ccfc9f9c0811fbf8",
      },
    };
  }
  // Family/ID prefix on a token boundary: `gpt-5.2-codex-unknown` finds
  // `gpt-5.2` (the token boundary is the hyphen).
  const prefix = rows.find(([id]) => stripped.startsWith(`${id}-`) || stripped.startsWith(`${id}.`));
  if (prefix) {
    const [id, row] = prefix;
    return {
      query,
      modelId: id,
      providerId: row.providerId,
      displayName: row.displayName,
      family: row.family,
      kind: row.kind,
      matched: true,
      matchedBy: "family-prefix",
      confidence: "reference",
      approximate: true,
      kindMatched: false,
      iconName: row.iconName,
      iconMarkKind: row.iconName ? "brand" : undefined,
      iconLicense: row.iconName ? "MIT" : undefined,
      facts: row.facts,
      config: row.config,
      source: {
        source: "embedded",
        release: "v2026.12.27.2",
        commit: "df47dbd9e3fc16cab2e09978bb608f3fa9aac996",
        sha256: "4afc22e70d9158dae42b2186debe07526c49246be6a0cc60ccfc9f9c0811fbf8",
      },
    };
  }
  return {
    query,
    modelId: query,
    matched: false,
    approximate: false,
    kindMatched: false,
    source: {
      source: "embedded",
      release: "v2026.12.27.2",
      commit: "df47dbd9e3fc16cab2e09978bb608f3fa9aac996",
      sha256: "4afc22e70d9158dae42b2186debe07526c49246be6a0cc60ccfc9f9c0811fbf8",
    },
  };
};

// ---- settings demo state --------------------------------------------------

const asRecord = (value: unknown): Record<string, unknown> =>
  value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};

/** The reasoning vocabulary (modelcfg's ascending set). */
const REASONING_LEVELS = ["off", "minimal", "low", "medium", "high", "xhigh", "max"];

/** Credentials this demo process can resolve (the analogue of env vars). */
const DEMO_CREDENTIALS = ["S2API_KEY", "A6API_KEY", "MAGPIE_API_KEY"];

/** The demo provider's live line-up (what a discovery probe would answer).
 * Two ids are deliberately not declared in the demo document, so the merge
 * action has something to add. */
const DEMO_LIVE_MODELS = ["claude-sonnet-5", "deepseek-v4.1-flash", "deepseek-v4.1-pro", "gemini-flash-3"];

/** The probe's capability rows for the demo line-up: one id the built-in
 * catalog names (labeled catalog, and the fixture's own document configures
 * it), two the demo upstream "published" facts for (upstream), and one nobody
 * described (heuristic), so every source badge and the empty-capability state
 * are reachable in the development transport.
 *
 * The `source` label is the layer that would have supplied the facts. The
 * built-in catalog does NOT name `claude-sonnet-5` (its Anthropic entry lists
 * `claude-sonnet-4-5`), so that row must not claim `catalog`: it is the demo
 * probe's own upstream answer. `deepseek-v4.1-flash` is the catalog example
 * because every built-in catalog provider lists it. */
const demoProbeModel = (modelId: string): ProbeModelView => {
  if (modelId === "claude-sonnet-5") {
    return {
      modelId,
      contextWindow: 200000,
      maxOutputTokens: 8192,
      supportsReasoning: true,
      // The real Anthropic effort vocabulary (low/medium/high), not the
      // runtime's seven-level superset: the demo row simulates what the
      // upstream publishes.
      reasoningLevels: ["low", "medium", "high"],
      supportsImage: true,
      supportsTools: true,
      source: "upstream",
    };
  }
  if (modelId === "deepseek-v4.1-pro") {
    // The upstream-published row: the fixture gives it a label that differs from
    // its id, the shape a real gateway serves (`group/free` labelled `free`),
    // so the display-name edit path and the label search are reachable in the
    // development transport (issue #82).
    return {
      modelId,
      displayName: "DeepSeek V4.1 Pro Preview",
      contextWindow: 262144,
      maxOutputTokens: 16384,
      supportsReasoning: true,
      reasoningLevels: ["low", "medium", "high"],
      supportsImage: false,
      supportsTools: true,
      source: "upstream",
    };
  }
  if (modelId === "deepseek-v4.1-flash") {
    return {
      modelId,
      contextWindow: 128000,
      maxOutputTokens: 8192,
      supportsReasoning: true,
      reasoningLevels: ["off", "low", "medium", "high"],
      supportsImage: false,
      supportsTools: true,
      source: "catalog",
    };
  }
  return {
    modelId,
    contextWindow: 128000,
    maxOutputTokens: 4096,
    supportsReasoning: false,
    reasoningLevels: [],
    supportsImage: false,
    supportsTools: false,
    source: "heuristic",
  };
};

/** The masked preview rule (server: store.SecretPreview): >18 runes keeps the
 * first and last six code points, anything shorter is the fixed mask. */
const demoSecretPreview = (value: string): string => {
  const runes = [...value];
  if (runes.length <= 18) return "••••••••";
  return `${runes.slice(0, 6).join("")}…${runes.slice(-6).join("")}`;
};

const DEMO_PROTOCOLS = ["openai-chat-completions", "openai-responses", "anthropic-messages"];

/** The deployment-default models document (what a startup file would hold). */
const demoDeploymentDocument = (): Record<string, unknown> => ({
  schemaVersion: 1,
  providers: [
    {
      id: "s2api",
      name: "S2API",
      api: { type: "openai-chat-completions", baseUrl: "https://s2api.top/v1" },
      access: { type: "api-key", env: "S2API_KEY" },
      modelIds: ["deepseek-v4.1-flash"],
      visibility: "visible",
    },
    {
      id: "a6api",
      name: "A6API",
      api: { type: "openai-chat-completions", baseUrl: "https://api.a6api.com/v1" },
      access: { type: "api-key", env: "A6API_KEY" },
      modelIds: ["deepseek-v4.1-flash"],
      visibility: "visible",
    },
    {
      id: "magpie",
      name: "Magpie",
      api: { type: "anthropic-messages", baseUrl: "https://magpie.aiweb.xin" },
      access: { type: "api-key", env: "MAGPIE_API_KEY" },
      // The real Magpie gateway serves the wire id `group/free`; `free` is only
      // its display name and would probe as a display-name issue (issue #82).
      modelIds: ["group/free"],
      visibility: "visible",
    },
    {
      id: "anthropic",
      name: "Anthropic",
      api: { type: "anthropic-messages", baseUrl: "https://api.anthropic.com" },
      access: { type: "api-key", env: "ANTHROPIC_API_KEY" },
      modelIds: ["claude-sonnet-5"],
      visibility: "visible",
    },
  ],
  modelRules: [
    {
      match: "*",
      config: {
        enabled: true,
        properties: {
          contextWindow: 128000,
          inputFormat: { text: true, image: false, video: false, audio: false, pdf: false },
          outputFormat: { text: true },
          supportsToolCall: true,
          supportsJsonSchemaOutput: true,
          supportsNativeWebSearch: false,
        },
      },
    },
  ],
  selection: { providerId: "s2api", modelId: "deepseek-v4.1-flash", reasoningLevel: "high" },
});

/** The demo capability facts of one model identity. */
const demoModelCapabilities = (modelId: string): { contextWindow: number; image: boolean; levels: string[] } =>
  modelId === "claude-sonnet-5"
    ? { contextWindow: 200000, image: true, levels: ["off", "minimal", "low", "medium", "high", "xhigh", "max"] }
    : { contextWindow: 128000, image: false, levels: ["off", "low", "medium", "high"] };

const demoOptions = (modelId: string): ModelOptionSpecsView => ({
  reasoningLevel: {
    values: demoModelCapabilities(modelId).levels,
    map: Object.fromEntries(demoModelCapabilities(modelId).levels.map((level) => [level, {}])),
  },
  maxOutputTokens: { max: 8192, map: {} },
});

/** The demo price list per model (rates, currency and the free marker). */
const demoPricing = (modelId: string): ModelPricingView | undefined => {
  if (modelId === "deepseek-v4.1-flash") {
    return { currency: "USD", input: 0.27, output: 1.1, cacheRead: 0.07, cacheWrite: 0.27 };
  }
  if (modelId === "claude-sonnet-5") {
    return { currency: "USD", input: 3, output: 15, cacheRead: 0.3, cacheWrite: 3.75, notes: "list price" };
  }
  if (modelId === "deepseek-v4.1-pro") {
    return { currency: "USD", input: 0, output: 0, free: true, notes: "free tier" };
  }
  if (modelId === "group/free") {
    return { currency: "USD", input: 0, output: 0, free: true, notes: "free tier" };
  }
  return undefined;
};

/** A document's pricing block → the view (numbers coerced, unknown keys
 * dropped). */
const demoPricingOf = (raw: Record<string, unknown>): ModelPricingView => ({
  currency: typeof raw.currency === "string" ? raw.currency : undefined,
  input: demoNumber(raw.input),
  output: demoNumber(raw.output),
  cacheRead: demoNumber(raw.cacheRead),
  cacheWrite: demoNumber(raw.cacheWrite),
  free: raw.free === true ? true : undefined,
  notes: typeof raw.notes === "string" ? raw.notes : undefined,
});

/** A decoded JSON number, or undefined for a missing/invalid one. */
const demoNumber = (value: unknown): number | undefined => {
  if (value === null || value === undefined) return undefined;
  const parsed = typeof value === "string" && value.trim() !== "" ? Number(value) : value;
  if (typeof parsed !== "number" || !Number.isFinite(parsed) || parsed < 0) return undefined;
  return parsed;
};

/** A declared input-format object → the view (only real booleans survive). */
const demoMediaIn = (raw: Record<string, unknown>): ModelPropertiesView["inputFormat"] => ({
  text: raw.text === true ? true : undefined,
  image: raw.image === true ? true : undefined,
  video: raw.video === true ? true : undefined,
  audio: raw.audio === true ? true : undefined,
  pdf: raw.pdf === true ? true : undefined,
});

/** A declared output-format object → the view (no pdf in the vocabulary). */
const demoMediaOut = (raw: Record<string, unknown>): ModelPropertiesView["outputFormat"] => ({
  text: raw.text === true ? true : undefined,
  image: raw.image === true ? true : undefined,
  video: raw.video === true ? true : undefined,
  audio: raw.audio === true ? true : undefined,
});

interface DemoModelResolution {
  providerId: string;
  providerName: string;
  modelId: string;
  credential: string;
  credentialKind: "env" | "ref";
  executable: boolean;
}

const nowISO = () => new Date().toISOString();
/** An ISO instant relative to this boot (`-3_600_000` is an hour ago). The
 * demo's sample rows read as recent work without pinning a clock. */
const isoAt = (offsetMs: number) => new Date(Date.now() + offsetMs).toISOString();

/** A deterministic 64-hex stand-in for a bundle hash (the demo never computes
 * real content identity; the shapes are what the UI consumes). */
const demoHash = (seed: string): string => {
  const hex = seed
    .split("")
    .map((character) => character.charCodeAt(0).toString(16).padStart(2, "0"))
    .join("");
  return (hex + "0".repeat(64)).slice(0, 64);
};

const cloneSkill = (record: SkillRecordView): SkillRecordView =>
  JSON.parse(JSON.stringify(record)) as SkillRecordView;

/** The full text a fixture message carries (search/export need the whole
 * sentence; `textPreview` is the list's 90-character line). */
const payloadText = (payload: unknown): string => {
  if (!payload || typeof payload !== "object") return "";
  const row = payload as { text?: unknown; content?: unknown };
  if (typeof row.text === "string") return row.text;
  if (Array.isArray(row.content)) {
    return row.content
      .map((part) =>
        part && typeof part === "object" && typeof (part as { text?: unknown }).text === "string"
          ? (part as { text: string }).text
          : "",
      )
      .join("");
  }
  return "";
};

/** A bounded one-line window around a fixture search match. */
const matchSnippet = (text: string, needle: string): string => {
  const flat = text.replace(/\s+/g, " ").trim();
  const at = flat.toLowerCase().indexOf(needle.toLowerCase());
  if (at < 0) return flat.slice(0, 160);
  const start = Math.max(0, at - 40);
  const end = Math.min(flat.length, start + 160);
  return `${start > 0 ? "…" : ""}${flat.slice(start, end)}${end < flat.length ? "…" : ""}`;
};

/** The two generic demo paths the fixture manifest always holds. Their preview
 * content is fixed demo text; the hash is the same deterministic stand-in the
 * deliverable row carries. */
const fixtureFileContent: Record<string, string> = {
  "src/composer.tsx": "// 发布准备周报的输入组件（演示）\nexport const Composer = () => null;\n",
  "docs/release.md": "# 发布说明（演示）\n\n- 检查清单已更新\n- 回滚步骤已演练\n",
};

function textPreview(payload: unknown): string {
  if (!payload || typeof payload !== "object") return "";
  const row = payload as { text?: string; summary?: string; question?: string };
  const text = row.text ?? row.summary ?? row.question ?? "";
  return text.replace(/\s+/g, " ").slice(0, 90);
}

/** The builtin keel.team manifest's declared CLI tree, mirrored here so the
 * demo's Team CLI panel renders the same declaration the server serves
 * (`internal/pluginpkg/builtin/keel.team.yaml`). The fixture adds no command:
 * these are exactly the manifest's nine paths. */
const demoTeamCli = (): CliCapabilityView[] => [
  {
    path: ["team", "list"],
    summary: "List teams: id, name, captain, member count.",
    permissions: ["team.read"],
    danger: "read",
    idempotent: true,
    callable_by: ["ui", "agent", "team_captain"],
  },
  {
    path: ["team", "show"],
    summary: "Show one team's full document as JSON, captain first.",
    permissions: ["team.read"],
    danger: "read",
    idempotent: true,
    callable_by: ["ui", "agent", "team_captain"],
  },
  {
    path: ["team", "create"],
    summary: "Create a team; --captain is mandatory (a team without a captain is invalid).",
    permissions: ["team.write"],
    danger: "write",
    idempotent: false,
    callable_by: ["ui"],
  },
  {
    path: ["team", "update"],
    summary: "Update a team; fields not passed are preserved.",
    permissions: ["team.write"],
    danger: "write",
    idempotent: true,
    callable_by: ["ui"],
  },
  {
    path: ["team", "delete"],
    summary: "Delete a team (the agents it seated are untouched).",
    permissions: ["team.write"],
    danger: "destructive",
    idempotent: true,
    callable_by: ["ui"],
  },
  {
    path: ["team", "member", "add"],
    summary: "Seat an agent on a team (a captain may seat members through its own team CLI).",
    permissions: ["team.write"],
    danger: "write",
    idempotent: false,
    callable_by: ["ui", "team_captain"],
  },
  {
    path: ["team", "member", "remove"],
    summary: "Unseat an agent from a team (a captain may unseat members through its own team CLI).",
    permissions: ["team.write"],
    danger: "destructive",
    idempotent: true,
    callable_by: ["ui", "team_captain"],
  },
  {
    path: ["team", "save"],
    summary: "Upsert a team from a YAML or JSON configuration file.",
    permissions: ["team.write"],
    danger: "write",
    idempotent: true,
    callable_by: ["ui"],
  },
  {
    path: ["team", "start"],
    summary: "Start a team session; the captain answers and members run as their own Bots.",
    permissions: ["team.run"],
    danger: "write",
    idempotent: false,
    callable_by: ["ui", "team_captain"],
  },
];

export interface FixtureOptions {
  /** Delay a direct-credential write, so a test can observe the in-flight
   * (cancel-disabled) state of the add flow. */
  credentialDelayMs?: number;
  /** Fail the Nth settings save (1-based) with a 409; later saves succeed.
   * The add flow's draft is save #1 and the cancel cleanup is #2: a test can
   * pin the cleanup failure path and then let the retry (#3) succeed. */
  settingsFailAt?: number;
  /** Start the demo tenant on a document with no default selection (a fresh
   * deployment). The bootstrap path is otherwise unreachable in the fixture;
   * the default launch keeps its selection. */
  noDefaultSelection?: boolean;
  /** Start the demo tenant on a document with no providers (and no selection):
   * the settings page's empty face. Evidence/tests only. */
  emptyProviders?: boolean;
  /** Fail every registry read (`/v1/providers` + `/v1/models`) with a 503 while
   * `/v1/settings/models` still answers. The settings page then has cards but
   * no resolved row for any provider — the state where the provider badge used
   * to call an unknown row 已配置. */
  registryUnavailable?: boolean;
  /** Add one selectable realtime model to exercise the cross-surface session
   * confirmation; development tests only. */
  surfaceSwitchModel?: boolean;
  /** Fail the plugin inventory read with this status (503 → retryable,
   * 403 → permission); playback/evidence only. */
  pluginsFailStatus?: number;
  /** Start the demo tenant on a document whose second provider has no base
   * URL: its models are complete, its provider is not. The card must show the
   * provider 不可用 and its model 不可执行 (server: independent facts). */
  incompleteProvider?: boolean;
  /** Start the demo tenant with an `api-key` provider that declares neither
   * env nor ref: the server marks that incomplete with
   * `access environment variable name or secret reference is required`. */
  missingCredentialSource?: boolean;
  /** Delay one countdown write, so a test can observe the in-flight state and
   * the typing-pause resume retry. */
  decisionDelayMs?: number;
}

export class FixtureClient implements SettingsApi, BoardApi {
  private sessions = new Map<string, Peer>();
  private sequence = 0;
  /** Per-session access mode (change keel-composer-model-context-access, #745;
   * demo mirror of the server's sessions.access_mode; default ask). */
  private accessModes = new Map<string, SessionAccessMode>();
  /** The tenant's effective models document (demo: the deployment default
   * until a save, a saved override after one). */
  private settingsState: {
    revision: number;
    source: "stored" | "deployment";
    document: Record<string, unknown>;
  } = { revision: 3, source: "deployment", document: demoDeploymentDocument() };
  /** The demo session checkpoint overrides, keyed by session id. */
  private checkpointPolicies = new Map<string, CheckpointPolicyUpdate>();
  /** How many settings saves this client attempted (`settingsFailAt`). */
  private settingsSaveCount = 0;
  /** Secret names, masked previews and times only — the demo never keeps a
   * value either. The third row predates the preview column (empty preview),
   * which is the legacy state the settings list renders as 「已保存」. */
  private secretState: SecretMeta[] = [
    {
      name: "s2api",
      preview: "sk-liv…-a1b2-c",
      createdAt: new Date(Date.now() - 86_400_000).toISOString(),
      updatedAt: new Date(Date.now() - 3_600_000).toISOString(),
    },
    {
      name: "webhook-token",
      preview: "••••••••",
      createdAt: new Date(Date.now() - 172_800_000).toISOString(),
      updatedAt: new Date(Date.now() - 172_800_000).toISOString(),
    },
    {
      name: "legacy-env-key",
      createdAt: new Date(Date.now() - 172_800_000).toISOString(),
      updatedAt: new Date(Date.now() - 172_800_000).toISOString(),
    },
  ];
  /** The demo skill library (settings「技能」): one locally authored skill and
   * one trusted subscription source. It is editable so the demo's install,
   * update, pin and remove paths are real state transitions, not stubs. */
  private skillRevision = 2;
  private skillState: SkillRecordView[] = [
    {
      name: "deploy-flow",
      description: "发布检查清单与回滚步骤",
      trust: "local",
      currentHash: demoHash("deploy-flow-v1"),
      installedAt: new Date(Date.now() - 86_400_000).toISOString(),
      updatedAt: new Date(Date.now() - 3_600_000).toISOString(),
      versions: [
        {
          hash: demoHash("deploy-flow-v1"),
          createdAt: new Date(Date.now() - 86_400_000).toISOString(),
          files: 2,
          bytes: 512,
        },
      ],
      fileCount: 2,
      bytes: 512,
      path: "active/deploy-flow",
      updateAvailable: false,
    },
  ];
  private skillSourceState: SkillSourceView[] = [
    {
      id: "team",
      kind: "local",
      url: "team",
      trust: "trusted",
      createdAt: new Date(Date.now() - 604_800_000).toISOString(),
    },
  ];
  private triggerFires = 12;

  /** Command invocations by `<session>/<requestId>`; see the type above. */
  private commandInvocations = new Map<string, FixtureCommandInvocation>();
  private readonly identity: FixtureIdentity;

  /** The development transport's super-agent board: one ticket per headline
   * state (待人工 / 执行中 / 完成 / 失败), plus a second blocked ticket whose
   * Attention has expired. It is a working in-memory service: answer, resume
   * and stop mutate these rows, so the demo exercises the real UI transitions
   * instead of frozen sample output. */
  constructor(
    private readonly imageURL: string = demoShot.url,
    /** Include W12's slot fixture plugin (a test/evidence launch asks for it
     * with `?fixture=1&plugins=1`, or `host.params.plugins === true`). The
     * default fixture stays the product-shaped sample. */
    private readonly pluginFixtures = false,
    /** Include the OAR external-run sample (`?oar=1` / `host.params.oar`):
     * one external session, its three records and its projection. */
    private readonly oarFixtures = false,
    /** `?fixture=1&stress=1000`: a 1000-message conversation for the long-list
     * check. Development transport only; the default fixture is unchanged. */
    private readonly stressMessages = 0,
    /** Test/evidence knobs for the add flow: a delayed credential write and
     * one chosen settings save that answers 409. They change timing/failure
     * only, never the shapes the UI reads. */
    private readonly options: FixtureOptions = {},
    /** `?fixture=1&headings=1`: one session whose assistant reply is Markdown
     * with an h1, so the transcript's largest line box (TextView's h1, 34px) is
     * exercised — the top veil's height bound (issue #124 P2). Evidence only;
     * the default fixture is unchanged. Last so the existing call sites keep
     * their argument order. */
    private readonly headingFixtures = false,
    /** `?fixture=1&longTitles=1`: sessions whose derived titles sit at the
     * server's 60-rune limit (issue #186), so the palette's one-line row is
     * exercised against the real title shape. Evidence only; the default
     * fixture is unchanged. */
    private readonly longTitleFixtures = false,
    identityOptions: FixtureIdentityOptions = {},
  ) {
    this.identity = new FixtureIdentity(identityOptions);
    // The icon save path renders a Blob and asks the transport to upload it
    // (change keel-icon-image-storage). A fixture launch has no HTTP server, so
    // it records the object URL under a stable id; the consumer resolves that
    // id back to real image bytes.
    registerFixtureIconUploader(async (blob) => {
      const fileId = `fixture-icon-${++this.sequence}`;
      registerFixtureBlob(fileId, URL.createObjectURL(blob));
      return { fileId };
    });
    if (this.options.noDefaultSelection) delete this.settingsState.document.selection;
    if (this.options.emptyProviders) {
      this.settingsState.document.providers = [];
      this.settingsState.document.modelRules = [];
      this.settingsState.document.selection = {};
    }
    if (this.options.incompleteProvider) {
      // A second provider with no base URL: complete models, incomplete
      // provider. The selection stays on S2API, so the document is valid.
      const rows = this.settingsState.document.providers;
      if (Array.isArray(rows)) {
        rows.push({
          id: "solo",
          name: "Solo",
          api: { type: "openai-chat-completions" },
          access: { type: "api-key", env: "S2API_KEY" },
          modelIds: ["deepseek-v4.1-flash"],
          visibility: "visible",
        });
      }
    }
    if (this.options.missingCredentialSource) {
      // An `api-key` provider with neither env nor ref: the server refuses it
      // as incomplete (`access environment variable name or secret reference
      // is required`), unlike `type: "none"` which is credential-free.
      const rows = this.settingsState.document.providers;
      if (Array.isArray(rows)) {
        rows.push({
          id: "nosource",
          name: "NoSource",
          api: { type: "openai-chat-completions", baseUrl: "https://nosource.example/v1" },
          access: { type: "api-key" },
          modelIds: ["deepseek-v4.1-flash"],
          visibility: "visible",
        });
      }
    }
    this.seed();
    if (this.stressMessages > 0) this.seedStress(this.stressMessages);
    if (this.headingFixtures) this.seedHeadings();
    if (this.longTitleFixtures) this.seedLongTitles();
  }

  async probe(): Promise<"ok" | "auth" | "down"> {
    return "ok";
  }

  async capabilities(): Promise<Record<string, unknown>> {
    return {
      apiVersion: "v1",
      serviceVersion: "fixture",
      features: {
        "sessions.list": true,
        decisions: true,
        // The fixture delivers decisions as scripted kernel events, not through
        // the server's separate decision SSE; the countdown control is served.
        "decisions.stream": false,
        "decisions.deadline": true,
        "decision.batchClarify": true,
        "decision.skip": true,
        partials: true,
        // The development transport serves the board surface (its fixture has
        // channels, tasks and the create route), so it advertises the same
        // default-on deployment half a live keel serve does (issue #146).
        board: true,
        "mcp.apps": true,
        "mcp.apps.sandboxOrigin": false,
        "mcp.events": false,
        // The development transport answers the task panel (the fixture's run
        // has a real in-memory task tree), so the run surface's entry renders
        // exactly as a deployment with the projection wired.
        "task.panel": true,
        "session.filePreview": true,
        // The W12 reads are answered by this transport (bounded search,
        // export, and the manifest-backed deliverables page), so the fixture
        // advertises the same deployment half a live keel serve does.
        "session.search": true,
        "session.export": true,
        "session.deliverables": true,
        // The demo answers the same settings surface a live server does, so
        // the editor's discovery and direct-entry actions are exercised.
        "settings.models": true,
        "settings.secrets": true,
        // The development transport answers the same command catalog and
        // execution route a live host does (builtin + plugin + skill rows).
        commands: true,
      },
      limits: {},
      hooks: [],
    };
  }

  /** The scripted catalogue: one app, matching the binding the fixture's tool
   * result carries. `documentUrl` is a host-built path; the development server
   * has no document behind it, so a browser fixture run exercises exactly the
   * load-failure fallback (never a fabricated success). */
  async mcpApps(): Promise<McpAppCatalogueView> {
    const appId = "mcpapp_0123456789abcdef";
    const hash = "a".repeat(64);
    return {
      generation: 1,
      apps: [
        {
          appId,
          server: "weather",
          title: "天气面板",
          resourceUri: "ui://weather/dashboard",
          mimeType: "text/html;profile=mcp-app",
          visibility: ["model", "app"],
          tools: [{ tool: "dashboard", visibility: ["model", "app"] }],
          csp: "default-src 'none'",
          permissions: {},
          hash,
          documentUrl: `/v1/mcp/apps/${appId}/view?v=${hash}`,
          // The fixture is a client-only transport: this path exists only when
          // the browser E2E server serves it. A plain dev server's real answer
          // is a transport error (404), which the app slot reports verbatim —
          // never a fabricated "no document" state.
          diagnostics: ["fixture：文档路径由浏览器 E2E 服务器提供；普通 dev server 没有该路由"],
        },
      ],
      diagnostics: [],
      limits: { documentBytes: 2097152, cacheBytes: 67108864 },
    };
  }

  async listSessions(): Promise<SessionSummary[]> {
    // The fixture mirrors the server's relation check: the roster is readable
    // with bot.read, but the session projection is not without session.read.
    if (!can("session.read")) {
      throw new KeelApiError(403, "permission denied", [], undefined, "missing_relation", {
        reason: "missing_relation",
        requiredKey: "session.read",
      });
    }
    return [...this.sessions.values()]
      .map((peer) => this.identity.enrichWorkSession({ ...peer.meta }))
      .sort((a, b) => (b.lastMessageAt ?? "").localeCompare(a.lastMessageAt ?? ""));
  }

  async createSession(): Promise<string> {
    const id = `demo-${++this.sequence}`;
    const peer = this.peer(id, "新会话");
    this.sessions.set(id, peer);
    return id;
  }

  async deleteSession(sessionId: string): Promise<void> {
    const peer = this.sessions.get(sessionId);
    if (peer) this.clearTimers(peer);
    this.sessions.delete(sessionId);
  }

  /** `GET /v1/sessions/{id}` fixture mirror: the pending card stack from the
   * peer queue, the freeze projection and the session's access mode. */
  async pendingInputs(sessionId: string): Promise<PendingInputsResponse> {
    const peer = this.need(sessionId);
    // The server's PendingInputs projection is a ledger fold
    // (internal/pendinginputs): every pending card, queue and guide alike,
    // unconsumed and not withdrawn; an `input.edit` marks a card editing and
    // freezes it and every later one. Mirror the same fold over the fixture's
    // own event log so the composer's queue stack and the guide waiting row
    // stay the server's facts, not a separate optimistic list.
    type Card = {
      seq: number;
      requestId: string;
      text: string;
      delivery: Delivery;
      editing: boolean;
      withdrawn: boolean;
      consumed: boolean;
      createdAt?: number;
    };
    const cards = new Map<string, Card>();
    for (const event of peer.events) {
      const payload = asRecord(event.payload);
      if (event.kind === "user.message") {
        const requestId = typeof payload.requestId === "string" ? payload.requestId : "";
        if (!requestId) continue;
        const delivery: Delivery = payload.delivery === "guide" ? "guide" : "queue";
        const text = typeof payload.text === "string" ? payload.text : "";
        cards.set(requestId, {
          seq: event.seq,
          requestId,
          text,
          delivery,
          editing: false,
          withdrawn: false,
          consumed: false,
          ...(typeof payload.timestamp === "number" ? { createdAt: payload.timestamp } : {}),
        });
      } else if (event.kind === "assistant.message") {
        const inputSeqs = Array.isArray(payload.inputSeqs) ? payload.inputSeqs : [];
        for (const card of cards.values()) {
          if (inputSeqs.includes(card.seq)) card.consumed = true;
        }
      } else if (event.kind === "input.withdraw") {
        const requestId = typeof payload.requestId === "string" ? payload.requestId : "";
        const card = cards.get(requestId);
        if (card) card.withdrawn = true;
      } else if (event.kind === "input.edit") {
        const requestId = typeof payload.requestId === "string" ? payload.requestId : "";
        const card = cards.get(requestId);
        if (!card) continue;
        card.editing = payload.editing === true;
        if (typeof payload.text === "string") card.text = payload.text;
        if (payload.delivery === "guide" || payload.delivery === "queue") card.delivery = payload.delivery;
      }
    }
    const pending = [...cards.values()]
      .filter((card) => !card.consumed && !card.withdrawn)
      .sort((a, b) => a.seq - b.seq);
    // frozen: the first editing card freezes itself and every later pending one.
    const frozen: string[] = [];
    let locked = false;
    for (const card of pending) {
      if (card.editing) locked = true;
      if (locked) frozen.push(card.requestId);
    }
    return {
      sessionId,
      runStatus: peer.meta.runStatus,
      pendingInputs: pending.map((card) => ({
        requestId: card.requestId,
        seq: card.seq,
        text: card.text,
        delivery: card.delivery,
        editing: card.editing,
        frozen: frozen.includes(card.requestId),
        ...(card.createdAt !== undefined ? { createdAt: card.createdAt } : {}),
      })),
      frozenRequestIds: frozen,
      ...(peer.meta.frozen === true ? { frozen: true } : {}),
      accessMode: this.accessModes.get(sessionId) ?? "ask",
    };
  }

  /** `PATCH /v1/sessions/{id}/access-mode` fixture mirror: same closed
   * vocabulary and changed flag as the server. */
  async setSessionAccessMode(sessionId: string, accessMode: SessionAccessMode): Promise<SessionAccessModeResult> {
    this.need(sessionId);
    if (accessMode !== "ask" && accessMode !== "auto" && accessMode !== "full") {
      throw new KeelApiError(400, `accessMode must be ask, auto or full, got "${String(accessMode)}"`);
    }
    const current = this.accessModes.get(sessionId) ?? "ask";
    if (current !== accessMode) this.accessModes.set(sessionId, accessMode);
    return { sessionId, accessMode, changed: current !== accessMode };
  }

  source(sessionId: string): PagedEventSource {
    const peer = this.need(sessionId);
    // `sessionId` is an additive source identity the core uses to match an
    // in-place reattach of the same session (jixoai/keel#687 P2-6).
    return {
      sessionId,
      list: async (after: number, limit = 500) =>
        peer.events.filter((event) => event.seq > after).slice(0, limit),
      // Turn-aligned range paging (jixoai/keel#681): mirrors the server's
      // /events/range semantics over the in-memory log so fixture/headless
      // runs exercise the windowed protocol and sentinel loading.
      range: async (req: { before?: number; after?: number; turns?: number }) => {
        const events = peer.events.filter((event) => event.seq > 0);
        const turns = req.turns && req.turns > 0 ? req.turns : 100;
        // A server turn boundary is a non-guide user.message (guide inputs
        // merge into the running turn; jixoai/keel#687 review).
        const boundaries = events
          .filter((event) => event.kind === "user.message")
          .filter((event) => {
            const payload = event.payload as { delivery?: unknown } | null;
            return !(payload && typeof payload === "object" && payload.delivery === "guide");
          })
          .map((event) => event.seq);
        if (req.after !== undefined && req.after > 0) {
          const startIdx = boundaries.findIndex((seq) => seq > req.after!);
          if (startIdx < 0) {
            // Empty page past the tail: no newer work, no page edge; both
            // existence flags false (jixoai/keel#687 P2-5).
            return { events: [], nextBeforeSeq: 0, nextAfterSeq: 0, hasOlder: false, hasNewer: false };
          }
          const endIdx = startIdx + turns;
          const endSeq = endIdx < boundaries.length ? boundaries[endIdx]! : Number.MAX_SAFE_INTEGER;
          const page = events.filter((event) => event.seq > req.after! && event.seq < endSeq);
          return {
            events: page,
            nextBeforeSeq: page.length ? page[0]!.seq : 0,
            nextAfterSeq: page.length ? page[page.length - 1]!.seq : 0,
            hasOlder: true,
            hasNewer: endIdx < boundaries.length,
            firstOrdinal: startIdx + 1,
            lastOrdinal: Math.min(endIdx, boundaries.length),
          };
        }
        if (boundaries.length === 0) {
          const page = events.filter((event) => req.before === undefined || event.seq < req.before);
          return {
            events: page,
            nextBeforeSeq: page.length ? page[0]!.seq : 0,
            nextAfterSeq: page.length ? page[page.length - 1]!.seq : 0,
            hasOlder: false,
            hasNewer: false,
            firstOrdinal: 1,
            lastOrdinal: 1,
          };
        }
        let startIdx: number;
        let endExclusive: number;
        if (req.before !== undefined && req.before > 0) {
          const below = boundaries.filter((seq) => seq < req.before!);
          startIdx = Math.max(0, below.length - turns);
          endExclusive = req.before!;
        } else {
          startIdx = Math.max(0, boundaries.length - turns);
          endExclusive = Number.MAX_SAFE_INTEGER;
        }
        const startSeq = boundaries[startIdx]!;
        const page = events.filter((event) => event.seq >= startSeq && event.seq < endExclusive);
        // A before= cursor past the tail has no newer rows; the tail page never does.
        const hasNewer =
          endExclusive !== Number.MAX_SAFE_INTEGER && events.some((event) => event.seq >= endExclusive);
        return {
          events: page,
          nextBeforeSeq: page.length ? page[0]!.seq : 0,
          nextAfterSeq: page.length ? page[page.length - 1]!.seq : 0,
          hasOlder: startIdx > 0,
          hasNewer,
          firstOrdinal: startIdx + 1,
          lastOrdinal: Math.min(startIdx + turns, boundaries.length),
        };
      },
      stream: (opts) => this.stream(peer, opts),
    } as PagedEventSource & { sessionId: string };
  }

  /** The last `count` events at or before `lastSeq`, the same window the HTTP
   * transport reads: the store's list enrichment (titles, previews, the
   * pending-decision badge) must work in the demo too, not only live. */
  async tail(sessionId: string, lastSeq: number, count = 6): Promise<WireEvent[]> {
    const peer = this.need(sessionId);
    const upto = lastSeq > 0 ? lastSeq : peer.nextSeq - 1;
    return peer.events
      .filter((event) => event.seq <= upto)
      .slice(-count);
  }

  commands(sessionId: string): UiCommands {
    const peer = this.need(sessionId);
    return {
      send: (text, opts: SendOptions) =>
        this.send(peer, text, opts.delivery, opts.requestId, opts.attachments, opts.selection),
      sendWithAttachments: (text, opts: SendOptions) =>
        this.send(peer, text, opts.delivery, opts.requestId, opts.attachments, opts.selection),
      stop: async () => this.stop(peer),
      answerDecision: async (decisionId, answer, text, extra) =>
        this.answer(peer, decisionId, answer, text, extra),
      upload: async () => ({ fileId: `fixture-file-${++this.sequence}` }),
    };
  }

  /** The demo's server-owned countdown control (issue #299). It mutates the
   * seeded decision in place and appends the same `decision` event a live
   * server pushes, so pause/resume exercise the product card rather than a
   * fixture-only branch. */
  async adjustDecisionDeadline(
    sessionId: string,
    decisionId: string,
    adjustment: DecisionDeadlineAdjustment,
  ): Promise<DecisionView> {
    if (this.options.decisionDelayMs && this.options.decisionDelayMs > 0) {
      await new Promise((resolve) => setTimeout(resolve, this.options.decisionDelayMs));
    }
    const peer = this.need(sessionId);
    let index = -1;
    for (let at = peer.events.length - 1; at >= 0; at -= 1) {
      const event = peer.events[at]!;
      if (event.kind !== "decision") continue;
      const payload = asRecord(event.payload);
      if (String(payload.decisionId ?? payload.id ?? "") === decisionId) {
        index = at;
        break;
      }
    }
    if (index < 0) throw new KeelApiError(404, "decision not found");
    const payload = asRecord(peer.events[index]!.payload);
    if (String(payload.status ?? "open") !== "open") {
      throw new KeelApiError(409, "decision is already terminal");
    }
    const now = Date.now();
    const deadline = this.decisionDeadlineMs(payload);
    const paused = payload.paused === true;
    const pausedAt = this.decisionDeadlineMs({ deadline: payload.pausedAt });
    let next: Record<string, unknown>;
    if (adjustment.mode === "pause") {
      if (paused) return this.decisionViewOf(payload, decisionId, peer);
      next = { ...payload, paused: true, pausedAt: new Date(now).toISOString(), timestamp: now };
    } else if (adjustment.mode === "resume") {
      if (!paused) return this.decisionViewOf(payload, decisionId, peer);
      const remaining = Math.max(0, deadline - (pausedAt || now));
      const deadlineAt = now + remaining;
      next = {
        ...payload,
        paused: false,
        pausedAt: undefined,
        deadline: deadlineAt,
        timeoutAt: deadlineAt,
        timestamp: now,
      };
    } else {
      const seconds = adjustment.seconds ?? 0;
      if (seconds <= 0) throw new KeelApiError(400, "seconds must be positive");
      const from = paused ? pausedAt || now : now;
      const remaining = Math.max(0, deadline - from) + seconds * 1000;
      const deadlineAt = from + remaining;
      next = { ...payload, deadline: deadlineAt, timeoutAt: deadlineAt, timestamp: now };
    }
    this.append(peer, "decision", next);
    return this.decisionViewOf(next, decisionId, peer);
  }

  /** A decision payload's deadline in epoch ms (the fixture uses `timeoutAt`,
   * while a stream-shaped payload uses `deadline`). */
  private decisionDeadlineMs(payload: Record<string, unknown>): number {
    const raw = payload.deadline ?? payload.timeoutAt ?? payload.expiresAt;
    if (typeof raw === "number" && Number.isFinite(raw)) return raw < 1e12 ? raw * 1000 : raw;
    if (typeof raw === "string") {
      const at = Date.parse(raw);
      if (Number.isFinite(at)) return at;
    }
    return 0;
  }

  /** The fixture's answer to a countdown write: the same render view the real
   * route returns (no journal). `seq` counts this decision's events so the
   * store's `status:seq` dedupe behaves as it does on the wire. */
  private decisionViewOf(
    payload: Record<string, unknown>,
    decisionId: string,
    peer: Peer,
  ): DecisionView {
    const deadline = this.decisionDeadlineMs(payload);
    const pausedAt = this.decisionDeadlineMs({ deadline: payload.pausedAt });
    const statusRaw = String(payload.status ?? "open");
    const options = (Array.isArray(payload.options) ? payload.options : []).map((raw) => {
      const option = asRecord(raw);
      return {
        optionId: String(option.optionId ?? option.id ?? ""),
        label: String(option.label ?? option.optionId ?? option.id ?? ""),
        ...(typeof option.description === "string" ? { description: option.description } : {}),
      };
    });
    const seq = peer.events.filter((event) => {
      if (event.kind !== "decision") return false;
      const row = asRecord(event.payload);
      return String(row.decisionId ?? row.id ?? "") === decisionId;
    }).length;
    const questions = (Array.isArray(payload.questions) ? payload.questions : []).map((raw) => {
      const entry = asRecord(raw);
      const qOptions = (Array.isArray(entry.options) ? entry.options : []).map((rawOption) => {
        const option = asRecord(rawOption);
        return {
          optionId: String(option.optionId ?? option.id ?? ""),
          label: String(option.label ?? option.optionId ?? option.id ?? ""),
          ...(typeof option.description === "string" ? { description: option.description } : {}),
        };
      });
      return {
        questionId: String(entry.questionId ?? ""),
        prompt: String(entry.prompt ?? ""),
        options: qOptions,
        ...(typeof entry.allowFreeText === "boolean" ? { allowFreeText: entry.allowFreeText } : {}),
        ...(typeof entry.skipAllowed === "boolean" ? { skipAllowed: entry.skipAllowed } : {}),
      };
    });
    const answers = Object.entries(asRecord(payload.answers)).reduce<
      Record<string, { optionId?: string; text?: string; skipped?: boolean; questionId?: string }>
    >((out, [qid, raw]) => {
      const entry = asRecord(raw);
      out[qid] = {
        ...(typeof entry.optionId === "string" ? { optionId: entry.optionId } : {}),
        ...(typeof entry.text === "string" ? { text: entry.text } : {}),
        ...(entry.skipped === true ? { skipped: true } : {}),
        ...(typeof entry.questionId === "string" ? { questionId: entry.questionId } : {}),
        ...(typeof entry.at === "string" ? { at: entry.at } : {}),
        ...(typeof entry.answeredBy === "string" ? { answeredBy: entry.answeredBy } : {}),
      };
      return out;
    }, {});
    return {
      decisionId,
      seq,
      ...(typeof payload.kind === "string" ? { kind: payload.kind } : {}),
      question: String(payload.question ?? payload.prompt ?? "需要你的确认"),
      options,
      ...(questions.length > 0 ? { questions } : {}),
      ...(Object.keys(answers).length > 0 ? { answers } : {}),
      ...(typeof payload.remaining === "number" ? { remaining: payload.remaining } : {}),
      ...(typeof payload.skipAllowed === "boolean" ? { skipAllowed: payload.skipAllowed } : {}),
      ...(typeof payload.allowFreeText === "boolean" ? { allowFreeText: payload.allowFreeText } : {}),
      ...(deadline > 0 ? { deadline } : {}),
      ...(payload.paused === true ? { paused: true } : {}),
      ...(pausedAt > 0 ? { pausedAt } : {}),
      status:
        statusRaw === "answered"
          ? "answered"
          : statusRaw === "timeout" || statusRaw === "timed_out"
            ? "timeout"
            : statusRaw === "cancelled"
              ? "cancelled"
              : "open",
      ...(typeof payload.answer === "string" ||
      (payload.answer !== null && typeof payload.answer === "object")
        ? { answer: payload.answer as { optionId?: string; text?: string } | string }
        : {}),
      ...(this.decisionDeadlineMs({ deadline: payload.answeredAt }) > 0
        ? { answeredAt: this.decisionDeadlineMs({ deadline: payload.answeredAt }) }
        : {}),
    };
  }

  // ---- chat commands (change keel-plugin-commands) ----------------------

  /**
   * The demo catalog, the same shape the server publishes. The order is
   * builtin → plugin → skill, exactly like the host. `demo.workflow:audit`
   * deliberately declares `targets: [web, native]`: the terminal must show it
   * unavailable with a reason instead of hiding it.
   */
  private fixtureCommands(): CommandView[] {
    const objectSchema = (properties: Record<string, unknown>, required: string[] = []) => ({
      type: "object",
      properties,
      ...(required.length ? { required } : {}),
    });
    return [
      {
        name: "compact",
        source: "builtin",
        summary: "压缩当前会话上下文",
        argsSchema: objectSchema({}),
        danger: "write",
        idempotent: true,
        targets: ["web", "native", "tui"],
        requiredPermissions: ["session.write", "model.invoke"],
        available: true,
      },
      {
        name: "demo.workflow:plan",
        source: "plugin",
        summary: "把目标拆成可执行的计划",
        argsSchema: objectSchema(
          {
            goal: { type: "string", minLength: 2, description: "要拆解的目标" },
            depth: { type: "integer", minimum: 1, maximum: 9, default: 3 },
            dryRun: { type: "boolean", default: false },
          },
          ["goal"],
        ),
        danger: "write",
        idempotent: false,
        targets: ["web", "native", "tui"],
        requiredPermissions: ["session.write", "plugin.invoke"],
        available: true,
      },
      {
        name: "demo.workflow:note",
        source: "plugin",
        summary: "把一句备注写入计划",
        argsSchema: objectSchema({ text: { type: "string", description: "备注内容" } }),
        danger: "write",
        idempotent: false,
        targets: ["web", "native", "tui"],
        requiredPermissions: ["session.write", "plugin.invoke"],
        available: true,
      },
      {
        name: "demo.workflow:status",
        source: "plugin",
        summary: "读取当前计划与各步骤状态",
        argsSchema: objectSchema({}),
        danger: "read",
        idempotent: true,
        targets: ["web", "native", "tui"],
        requiredPermissions: ["session.write", "plugin.invoke"],
        available: true,
      },
      {
        name: "demo.workflow:purge",
        source: "plugin",
        summary: "清空本工作区的计划",
        argsSchema: objectSchema({}),
        danger: "destructive",
        idempotent: false,
        targets: ["web", "native", "tui"],
        requiredPermissions: ["session.write", "plugin.invoke"],
        available: true,
      },
      {
        name: "demo.workflow:audit",
        source: "plugin",
        summary: "导出计划审计记录（仅图形客户端）",
        argsSchema: objectSchema({}),
        danger: "read",
        idempotent: true,
        targets: ["web", "native"],
        requiredPermissions: ["session.write", "plugin.invoke"],
        available: true,
      },
      {
        name: "skill:deploy-flow",
        source: "skill",
        summary: "Load skill deploy-flow for the next turn.",
        argsSchema: objectSchema({}),
        danger: "read",
        idempotent: true,
        targets: ["web", "native", "tui"],
        requiredPermissions: ["session.write", "skill.read"],
        available: true,
      },
    ];
  }

  async commandCatalog(sessionId: string, target: CommandTarget): Promise<CommandCatalogView> {
    this.need(sessionId);
    // The client applies target availability too; the fixture mirrors the
    // server so the TUI gate reads the same reason it would live.
    const commands = this.fixtureCommands().map((command) => {
      if (command.targets.includes(target)) return command;
      return { ...command, available: false, reason: "target_unsupported" };
    });
    return { commands, truncated: false, generation: 1 };
  }

  async executeCommand(
    sessionId: string,
    name: string,
    args: Record<string, unknown>,
    requestId: string,
  ): Promise<CommandExecutionView> {
    const peer = this.need(sessionId);
    const key = `${sessionId}/${requestId}`;
    const existing = this.commandInvocations.get(key);
    if (existing) {
      if (existing.command !== name || JSON.stringify(existing.args) !== JSON.stringify(args)) {
        throw new KeelApiError(
          409,
          "requestId was already used by a different command or arguments",
          [],
          undefined,
          "request_id_conflict",
        );
      }
      if (existing.status === "pending_decision") return this.pendingCommandResult(existing);
      if (existing.status === "ok" && existing.result) return existing.result;
      throw this.terminalCommandError(existing);
    }
    const command = this.fixtureCommands().find((candidate) => candidate.name === name);
    if (!command) {
      throw new KeelApiError(404, "unknown command", [], undefined, "unknown_command");
    }
    const fields = this.validateFixtureCommandArgs(command, args);
    if (fields.length) {
      throw new KeelApiError(400, "the command arguments are invalid", fields, undefined, "invalid_arguments");
    }
    const invocation: FixtureCommandInvocation = {
      requestId,
      command: name,
      source: command.source,
      args,
      status: "running",
      decisionId: "",
    };
    this.commandInvocations.set(key, invocation);
    if (command.danger === "destructive") {
      const decisionId = `dec-cmd-${requestId}`;
      invocation.status = "pending_decision";
      invocation.decisionId = decisionId;
      const seq = this.appendCommandInvoked(peer, invocation, "pending_decision", {
        decisionId,
      });
      const event = this.append(peer, "decision", {
        decisionId,
        question: `Run the destructive command /${name}? It is declared danger=destructive; approving it will execute the command once.`,
        options: [
          { optionId: "allow", label: "执行" },
          { optionId: "deny", label: "取消" },
        ],
        status: "open",
        timeoutAt: Date.now() + 5 * 60 * 1000,
        timestamp: Date.now(),
      });
      invocation.result = {
        requestId,
        command: name,
        source: command.source,
        status: "pending_decision",
        decisionId,
        pending: true,
        eventSeq: seq,
        timeoutMs: 5 * 60 * 1000,
      };
      // The decision's own event carries the durable question id; keep the
      // projection's decision row in step with the invocation.
      invocation.result.eventSeq = seq || event.seq;
      return this.pendingCommandResult(invocation);
    }
    return this.runFixtureCommand(peer, invocation);
  }

  private pendingCommandResult(invocation: FixtureCommandInvocation): CommandExecutionView {
    return {
      requestId: invocation.requestId,
      command: invocation.command,
      source: invocation.source,
      status: "pending_decision",
      decisionId: invocation.decisionId,
      pending: true,
      timeoutMs: 5 * 60 * 1000,
      ...(invocation.result?.eventSeq ? { eventSeq: invocation.result.eventSeq } : {}),
    };
  }

  private terminalCommandError(invocation: FixtureCommandInvocation): KeelApiError {
    // A terminal invocation already appended a command.invoked projection;
    // the error carries its seq so the client knows the durable row exists
    // (the same distinction the real host makes).
    switch (invocation.status) {
      case "refused":
        return new KeelApiError(
          403,
          "the destructive command was refused",
          [],
          undefined,
          "decision_refused",
          {},
          undefined,
          1,
        );
      case "timed_out":
        return new KeelApiError(
          408,
          "the destructive command's decision timed out",
          [],
          undefined,
          "decision_timeout",
          {},
          undefined,
          1,
        );
      case "cancelled":
        return new KeelApiError(
          409,
          "the destructive command's decision was cancelled",
          [],
          undefined,
          "decision_cancelled",
          {},
          undefined,
          1,
        );
      default:
        return new KeelApiError(
          502,
          invocation.result?.error || "the command failed",
          [],
          undefined,
          invocation.result?.errorCode || "tool_error",
          {},
          undefined,
          1,
        );
    }
  }

  private validateFixtureCommandArgs(
    command: CommandView,
    args: Record<string, unknown>,
  ): Array<{ field: string; message: string }> {
    const schema = command.argsSchema as { properties?: Record<string, unknown>; required?: string[] };
    const properties = schema.properties ?? {};
    const fields: Array<{ field: string; message: string }> = [];
    for (const key of Object.keys(args)) {
      if (!(key in properties)) fields.push({ field: `args.${key}`, message: "unknown argument" });
    }
    for (const key of schema.required ?? []) {
      if (args[key] === undefined) fields.push({ field: `args.${key}`, message: "is required" });
    }
    if (command.name === "demo.workflow:note" && args.text !== undefined) {
      if (typeof args.text !== "string") fields.push({ field: "args.text", message: "must be a string" });
    }
    if (command.name === "demo.workflow:plan" && args.goal !== undefined) {
      if (typeof args.goal !== "string") fields.push({ field: "args.goal", message: "must be a string" });
      else if (args.goal.trim().length < 2) fields.push({ field: "args.goal", message: "must be at least 2 characters" });
    }
    if (command.name === "demo.workflow:plan" && args.depth !== undefined) {
      if (typeof args.depth !== "number" || !Number.isInteger(args.depth) || args.depth < 1 || args.depth > 9) {
        fields.push({ field: "args.depth", message: "must be an integer between 1 and 9" });
      }
    }
    return fields;
  }

  private runFixtureCommand(peer: Peer, invocation: FixtureCommandInvocation): CommandExecutionView {
    invocation.status = "ok";
    let data: unknown;
    if (invocation.command === "compact") {
      // The compact command drives the existing compaction seam, so the
      // transcript shows the same divider a manual compact always showed.
      this.append(peer, "compaction", {
        summary: "上下文已压缩（命令 /compact）",
        status: "started",
        manual: true,
        timestamp: Date.now(),
      });
      this.append(peer, "compaction", {
        summary: "上下文已压缩（命令 /compact）",
        status: "completed",
        manual: true,
        timestamp: Date.now(),
      });
      data = { status: "ok", summary: "fixture compaction" };
    } else if (invocation.command === "demo.workflow:plan") {
      data = {
        plan: {
          goal: invocation.args.goal ?? "",
          steps: ["确认目标", "拆解步骤", "写入计划"],
          depth: invocation.args.depth ?? 3,
          dryRun: invocation.args.dryRun === true,
        },
      };
    } else if (invocation.command === "demo.workflow:note") {
      data = { note: invocation.args.text ?? "", saved: true };
    } else if (invocation.command === "demo.workflow:status") {
      data = { plan: { state: "active", steps: 3, done: 1 } };
    } else if (invocation.command === "demo.workflow:audit") {
      data = { records: 2 };
    } else if (invocation.command.startsWith("skill:")) {
      data = {
        skill: invocation.command.slice("skill:".length),
        hash: demoHash("deploy-flow-v1"),
        loadedFor: "next-turn",
      };
    } else {
      data = { ok: true };
    }
    const seq = this.appendCommandInvoked(peer, invocation, "ok", { data, durationMs: 12 });
    const result: CommandExecutionView = {
      requestId: invocation.requestId,
      command: invocation.command,
      source: invocation.source,
      status: "ok",
      data,
      eventSeq: seq,
      durationMs: 12,
    };
    invocation.result = result;
    return result;
  }

  /** Record one command.invoked projection line and return its seq. */
  private appendCommandInvoked(
    peer: Peer,
    invocation: FixtureCommandInvocation,
    status: string,
    extra: Record<string, unknown>,
  ): number {
    const event = this.append(peer, "command.invoked", {
      requestId: invocation.requestId,
      command: invocation.command,
      source: invocation.source,
      status,
      actor: fixtureCurrentAccountId,
      argsHash: `sha256:${demoHash(invocation.command + JSON.stringify(invocation.args))}`,
      argsBytes: JSON.stringify(invocation.args).length,
      ...extra,
    });
    return event.seq;
  }

  // ---- settings demo -----------------------------------------------------

  /** The demo's tenant checkpoint policy; a session override narrows it. */
  private readonly checkpointTenant: CheckpointPolicyValues = {
    enabled: true,
    thresholdTokens: 100000,
    retainTokens: 20000,
    maxCheckpoints: 3,
    ttlHours: 168,
    manualCompact: true,
    policyVersion: "cp1-demo",
  };

  private checkpointView(sessionId: string): CheckpointPolicyView {
    const tenant = this.checkpointTenant;
    const override = this.checkpointPolicies.get(sessionId);
    const effective: CheckpointPolicyValues = { ...tenant };
    const narrowed: { field: string; reason: string }[] = [];
    if (override) {
      if (override.enabled !== undefined) {
        if (override.enabled && !tenant.enabled) {
          narrowed.push({ field: "enabled", reason: "tenant policy disables checkpoints" });
        } else {
          effective.enabled = tenant.enabled && override.enabled;
        }
      }
      if (override.manualCompact !== undefined) {
        if (override.manualCompact && !tenant.manualCompact) {
          narrowed.push({ field: "manualCompact", reason: "tenant policy disables manual compaction" });
        } else {
          effective.manualCompact = tenant.manualCompact && override.manualCompact;
        }
      }
      if (override.thresholdTokens !== undefined) {
        if (override.thresholdTokens < tenant.thresholdTokens) {
          narrowed.push({ field: "thresholdTokens", reason: "tenant threshold is higher; the session cannot compact earlier" });
          effective.thresholdTokens = tenant.thresholdTokens;
        } else {
          effective.thresholdTokens = override.thresholdTokens;
        }
      }
      if (override.retainTokens !== undefined) {
        if (override.retainTokens > tenant.retainTokens) {
          narrowed.push({ field: "retainTokens", reason: "tenant retained-token ceiling applies" });
          effective.retainTokens = tenant.retainTokens;
        } else {
          effective.retainTokens = override.retainTokens;
        }
      }
      if (override.maxCheckpoints !== undefined) {
        if (override.maxCheckpoints === 0 || override.maxCheckpoints > tenant.maxCheckpoints) {
          narrowed.push({ field: "maxCheckpoints", reason: "tenant maximum checkpoint count applies" });
          effective.maxCheckpoints = tenant.maxCheckpoints;
        } else {
          effective.maxCheckpoints = override.maxCheckpoints;
        }
      }
      if (override.ttlHours !== undefined) {
        if (override.ttlHours === 0 || override.ttlHours > tenant.ttlHours) {
          narrowed.push({ field: "ttl", reason: "tenant expiry ceiling applies" });
          effective.ttlHours = tenant.ttlHours;
        } else {
          effective.ttlHours = override.ttlHours;
        }
      }
    }
    effective.policyVersion = override ? "cp1-demo-session" : tenant.policyVersion;
    return {
      tenant: { ...tenant },
      effective,
      override,
      narrowed,
      revision: override ? 2 : 0,
      source: override ? "session" : "tenant",
    };
  }

  async checkpointPolicy(sessionId: string): Promise<CheckpointPolicyView> {
    return this.checkpointView(sessionId);
  }

  async saveCheckpointPolicy(sessionId: string, update: CheckpointPolicyUpdate): Promise<CheckpointPolicyView> {
    if (Object.keys(update).length === 0) this.checkpointPolicies.delete(sessionId);
    else this.checkpointPolicies.set(sessionId, { ...update });
    return this.checkpointView(sessionId);
  }

  async modelsSettings(): Promise<ModelsSettingsView> {
    return {
      revision: this.settingsState.revision,
      source: this.settingsState.source,
      document: JSON.parse(JSON.stringify(this.settingsState.document)) as Record<string, unknown>,
      issues: [],
    };
  }

  async saveModelsSettings(
    document: Record<string, unknown>,
    expectedRevision?: number,
  ): Promise<ModelsSettingsSaved> {
    this.guardRevision(expectedRevision);
    this.settingsSaveCount += 1;
    if (
      this.options.settingsFailAt !== undefined &&
      this.settingsSaveCount === this.options.settingsFailAt
    ) {
      throw new KeelApiError(
        409,
        "model settings revision conflict: this fixture launch fails one chosen save",
        [],
        this.settingsState.revision,
      );
    }
    const issues = this.validateDocument(document);
    if (issues.length) {
      throw new KeelApiError(400, `invalid models document: ${issues[0]?.message ?? ""}`, issues);
    }
    const stored: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(document)) {
      if (key !== "expectedRevision") stored[key] = value;
    }
    this.settingsState = {
      revision: this.settingsState.revision + 1,
      source: "stored",
      document: stored,
    };
    const selection = asRecord(stored.selection);
    const resolution = this.resolveSelection(stored);
    return {
      revision: this.settingsState.revision,
      source: "stored",
      selection: {
        providerId: typeof selection.providerId === "string" ? selection.providerId : undefined,
        modelId: String(selection.modelId ?? ""),
        reasoningLevel: typeof selection.reasoningLevel === "string" ? selection.reasoningLevel : undefined,
      },
      providersExecutable: (resolution.providers ?? []).filter(
        (row) => row.executable && !(row.issues ?? []).some((issue) => /^access(\.(env|ref))?$/.test(issue.field)),
      ).length,
      modelsSelectable: resolution.models.filter((row) => row.selectable).length,
    };
  }

  async resetModelsSettings(expectedRevision?: number): Promise<ModelsSettingsReset> {
    this.guardRevision(expectedRevision);
    const deployment = demoDeploymentDocument();
    if (this.options.noDefaultSelection) delete deployment.selection;
    if (this.options.emptyProviders) {
      deployment.providers = [];
      deployment.modelRules = [];
      deployment.selection = {};
    }
    this.settingsState = {
      revision: this.settingsState.revision + 1,
      source: "deployment",
      document: deployment,
    };
    return { revision: this.settingsState.revision, source: "deployment" };
  }

  async providers(): Promise<ProvidersResponse> {
    if (this.options.registryUnavailable) {
      throw new KeelApiError(503, "the registry is unavailable");
    }
    const resolution = this.resolveSelection(this.settingsState.document);
    const providers = [...resolution.providers];
    if (this.options.surfaceSwitchModel) {
      providers.push({
        providerId: "fixture-realtime",
        name: "Realtime Fixture",
        providerType: "realtime",
        executable: true,
        selectable: true,
      });
    }
    return { providers, issues: resolution.issues };
  }

  async models(): Promise<ModelsResponse> {
    if (this.options.registryUnavailable) {
      throw new KeelApiError(503, "the registry is unavailable");
    }
    const resolution = this.resolveSelection(this.settingsState.document);
    // The executable registry: only complete, enabled models of a provider
    // whose credential resolves here (server: ModelViews drops a provider's
    // whole line-up when `credentialAvailable` is false). `/v1/providers` keeps
    // the rest — the settings view is where their issues are read.
    const credentialed = new Map(
      resolution.providers.map((provider) => [
        provider.providerId,
        provider.executable !== false &&
          !(provider.issues ?? []).some((issue) => /^access(\.(env|ref))?$/.test(issue.field)),
      ]),
    );
    const models = resolution.models.filter(
      (model) =>
        model.enabled === true &&
        model.executable === true &&
        credentialed.get(model.providerId) === true,
    );
    if (this.options.surfaceSwitchModel) {
      models.push({
        providerId: "fixture-realtime",
        modelId: "fixture-realtime",
        providerType: "realtime",
        enabled: true,
        executable: true,
        selectable: true,
      });
    }
    return { models, issues: [], enforcement: { toolCall: true, media: true } };
  }

  /** `GET /v1/models/catalog` — the fixture answers from its small demo
   * catalog with the same match steps and ready config shape as the server. */
  async lookupModelCatalog(
    modelIds: readonly string[],
    options?: { providerId?: string; kind?: string },
  ): Promise<ModelCatalogResponse> {
    const results = modelIds.map((modelId) => demoCatalogMatch(modelId, options?.providerId, options?.kind));
    return { query: modelIds[0] ?? "", results };
  }

  /** `GET /v1/models/catalog/status` — the fixture's catalog is the embedded
   * release pin (no background refresh in a local demo). */
  async modelCatalogStatus(): Promise<ModelCatalogStatusView> {
    return {
      source: "embedded",
      release: "v2026.12.27.2",
      commit: "df47dbd9e3fc16cab2e09978bb608f3fa9aac996",
      sha256: "4afc22e70d9158dae42b2186debe07526c49246be6a0cc60ccfc9f9c0811fbf8",
      embeddedSha256: "4afc22e70d9158dae42b2186debe07526c49246be6a0cc60ccfc9f9c0811fbf8",
      rows: 700,
      columns: 41,
      providers: 42,
    };
  }

  async secrets(): Promise<SecretsView> {
    return { secrets: this.secretState.map((item) => ({ ...item })), available: true };
  }

  async putSecret(name: string, value: string): Promise<SecretSaved> {
    const trimmed = name.trim();
    if (!trimmed) throw new KeelApiError(400, "secret name is required");
    if (!value) throw new KeelApiError(400, "secret value is required");
    const at = nowISO();
    const preview = demoSecretPreview(value);
    const existing = this.secretState.find((item) => item.name === trimmed);
    if (existing) {
      existing.updatedAt = at;
      existing.preview = preview;
    } else {
      this.secretState.push({ name: trimmed, preview, createdAt: at, updatedAt: at });
    }
    this.secretState.sort((a, b) => a.name.localeCompare(b.name));
    return { name: trimmed, updatedAt: at };
  }

  /** The direct-entry path (server: PUT /v1/settings/providers/{id}/credential):
   * the demo stores the value under the name the server derives
   * (`provider_<id>`, collision-resistant suffix after sanitization) and
   * answers the reference plus the masked preview. It never returns the
   * value. */
  async saveProviderCredential(providerId: string, value: string): Promise<ProviderCredentialSaved> {
    const id = providerId.trim();
    if (!id) throw new KeelApiError(400, "provider id is required");
    if (!value.trim()) throw new KeelApiError(400, "value is required: a blank field never erases a stored credential");
    const delay = this.options.credentialDelayMs ?? 0;
    if (delay > 0) await new Promise<void>((resolve) => setTimeout(resolve, delay));
    const secretName = providerCredentialSecretName(id);
    const at = nowISO();
    const preview = demoSecretPreview(value);
    const existing = this.secretState.find((item) => item.name === secretName);
    if (existing) {
      existing.updatedAt = at;
      existing.preview = preview;
    } else {
      this.secretState.push({ name: secretName, preview, createdAt: at, updatedAt: at });
    }
    this.secretState.sort((a, b) => a.name.localeCompare(b.name));
    return {
      providerId: id,
      secretName,
      secretRef: `secret:${secretName}`,
      preview,
      updatedAt: at,
    };
  }

  async deleteSecret(name: string): Promise<void> {
    if (!this.secretState.some((item) => item.name === name)) {
      throw new KeelApiError(404, `secret ${name} was not found`);
    }
    this.secretState = this.secretState.filter((item) => item.name !== name);
  }

  /** The provider probe (server: POST /v1/providers/{id}/test). The demo
   * answers a measured result for a known provider: `ready` with the live
   * line-up when its credential resolves, `needs_auth` when it does not.
   * Unknown ids are a 404, exactly like the server. */
  async testProvider(providerId: string): Promise<ProviderProbeView> {
    const provider = this.resolveSelection(this.settingsState.document).providers.find(
      (row) => row.providerId === providerId,
    );
    if (!provider) throw new KeelApiError(404, `provider ${providerId} is not served by this deployment`);
    const started = Date.now();
    // The probe gate is the server's `credentialAvailable`: a provider with a
    // credential issue is never probed, however complete its config is.
    if (provider.executable !== true) {
      // The server's shape (`internal/servicehost/probe.go`): an incomplete
      // provider answers `invalid_config` with its configuration issues, and
      // only a complete one whose credential does not resolve is `needs_auth`.
      return {
        providerId,
        providerType: provider.providerType,
        apiType: provider.api?.type,
        endpoint: provider.api?.baseUrl,
        ok: false,
        status: "invalid_config",
        latencyMs: 0,
        models: [],
        error: "the provider configuration is incomplete; no request was sent",
        issues: [...(provider.issues ?? [])],
      };
    }
    if ((provider.issues ?? []).some((issue) => /^access(\.(env|ref))?$/.test(issue.field))) {
      return {
        providerId,
        providerType: provider.providerType,
        apiType: provider.api?.type,
        endpoint: provider.api?.baseUrl,
        ok: false,
        status: "needs_auth",
        latencyMs: 0,
        models: [],
        error: "no credential could be resolved; no request was sent",
        issues: (provider.issues ?? []).filter((issue) => /^access(\.(env|ref))?$/.test(issue.field)),
      };
    }
    return {
      providerId,
      providerType: provider.providerType,
      apiType: provider.api?.type,
      endpoint: provider.api?.baseUrl,
      ok: true,
      status: "ready",
      latencyMs: 12 + (Date.now() - started),
      modelCount: DEMO_LIVE_MODELS.length,
      models: [...DEMO_LIVE_MODELS],
      modelDetails: DEMO_LIVE_MODELS.map((modelId) => demoProbeModel(modelId)),
    };
  }

  // ---- skill library ------------------------------------------------------

  async skillsSettings(check = true): Promise<SkillsSettingsView> {
    return {
      revision: this.skillRevision,
      root: "managed",
      checked: check,
      skills: this.skillState.map((item) => cloneSkill(item)),
      sources: this.skillSourceState.map((item) => ({ ...item })),
      limits: { maxFiles: 256, maxBytes: 8 * 1024 * 1024, maxFileBytes: 2 * 1024 * 1024 },
      policy: {
        trustValues: ["trusted", "untrusted", "local"],
        sourceKinds: ["local"],
        maxFiles: 256,
        maxBytes: 8 * 1024 * 1024,
        maxFileBytes: 2 * 1024 * 1024,
        scriptExecution: "bash",
      },
    };
  }

  async showSkill(name: string): Promise<SkillDetailView> {
    const record = this.skillState.find((item) => item.name === name);
    if (!record) throw new KeelApiError(404, `skill ${name} was not found`, [], undefined, "not_found");
    return {
      ...cloneSkill(record),
      body: `# ${name}\n\n${record.description ?? ""}\n\n1. 运行发布检查\n2. 记录结果\n3. 需要时回滚\n`,
      files: [
        { path: "SKILL.md", size: 256, hash: demoHash(`${name}-skill`), mode: 0o644 },
        { path: "references/checklist.md", size: 256, hash: demoHash(`${name}-checklist`), mode: 0o644 },
      ],
    };
  }

  async installSkill(request: SkillInstallRequest): Promise<SkillRecordView> {
    const name = request.name.trim();
    if (!name) throw new KeelApiError(400, "skill name is required");
    const existing = this.skillState.find((item) => item.name === name);
    if (existing?.pinnedHash) {
      throw new KeelApiError(409, `skill ${name} is pinned; unpin before installing`, [], undefined, "pinned");
    }
    const hash = demoHash(`${name}-${this.skillRevision + 1}`);
    const at = nowISO();
    this.skillRevision += 1;
    if (existing) {
      existing.currentHash = hash;
      existing.updatedAt = at;
      existing.description = request.description || existing.description;
      existing.versions = [...(existing.versions ?? []), { hash, createdAt: at, files: 1, bytes: 256 }];
      if (request.pin) existing.pinnedHash = hash;
      return cloneSkill(existing);
    }
    const record: SkillRecordView = {
      name,
      description: request.description,
      trust: request.sourceId ? (this.skillSourceState.find((item) => item.id === request.sourceId)?.trust ?? "untrusted") : (request.trust ?? "local"),
      sourceId: request.sourceId,
      currentHash: hash,
      pinnedHash: request.pin ? hash : undefined,
      installedAt: at,
      updatedAt: at,
      versions: [{ hash, createdAt: at, files: 1, bytes: 256 }],
      fileCount: 1,
      bytes: 256,
      path: `active/${name}`,
      updateAvailable: false,
    };
    this.skillState = [...this.skillState, record];
    return cloneSkill(record);
  }

  async updateSkill(name: string, _request: SkillUpdateRequest = {}): Promise<SkillUpdateResult> {
    const record = this.skillState.find((item) => item.name === name);
    if (!record) throw new KeelApiError(404, `skill ${name} was not found`, [], undefined, "not_found");
    if (record.pinnedHash) {
      throw new KeelApiError(409, `skill ${name} is pinned; unpin before updating`, [], undefined, "pinned");
    }
    const previous = record.currentHash;
    const next = demoHash(`${name}-${this.skillRevision + 1}`);
    const at = nowISO();
    this.skillRevision += 1;
    record.currentHash = next;
    record.updatedAt = at;
    record.versions = [...(record.versions ?? []), { hash: next, createdAt: at, files: 1, bytes: 256 }];
    record.updateAvailable = false;
    record.availableHash = undefined;
    return { status: "updated", record: cloneSkill(record), previousHash: previous };
  }

  async pinSkill(name: string, hash?: string): Promise<SkillRecordView> {
    const record = this.skillState.find((item) => item.name === name);
    if (!record) throw new KeelApiError(404, `skill ${name} was not found`, [], undefined, "not_found");
    const target = hash || record.currentHash;
    if (!(record.versions ?? []).some((version) => version.hash === target)) {
      throw new KeelApiError(404, `skill ${name} has no version ${target.slice(0, 12)}`, [], undefined, "version_not_found");
    }
    record.currentHash = target;
    record.pinnedHash = target;
    return cloneSkill(record);
  }

  async unpinSkill(name: string): Promise<SkillRecordView> {
    const record = this.skillState.find((item) => item.name === name);
    if (!record) throw new KeelApiError(404, `skill ${name} was not found`, [], undefined, "not_found");
    record.pinnedHash = undefined;
    return cloneSkill(record);
  }

  async removeSkill(name: string): Promise<void> {
    if (!this.skillState.some((item) => item.name === name)) {
      throw new KeelApiError(404, `skill ${name} was not found`, [], undefined, "not_found");
    }
    this.skillState = this.skillState.filter((item) => item.name !== name);
  }

  async subscribeSkillSource(source: {
    id: string;
    kind?: string;
    url: string;
    trust?: string;
  }): Promise<SkillSourceView> {
    if (this.skillSourceState.some((item) => item.id === source.id)) {
      throw new KeelApiError(409, `source ${source.id} already exists`, [], undefined, "already_exists");
    }
    const stored: SkillSourceView = {
      id: source.id,
      kind: source.kind ?? "local",
      url: source.url,
      trust: source.trust ?? "untrusted",
      createdAt: nowISO(),
    };
    this.skillSourceState = [...this.skillSourceState, stored];
    return { ...stored };
  }

  async unsubscribeSkillSource(id: string): Promise<void> {
    const inUse = this.skillState.find((item) => item.sourceId === id);
    if (inUse) {
      throw new KeelApiError(409, `source ${id} is still the origin of skill ${inUse.name}`, [], undefined, "source_in_use");
    }
    if (!this.skillSourceState.some((item) => item.id === id)) {
      throw new KeelApiError(404, `source ${id} was not found`, [], undefined, "not_found");
    }
    this.skillSourceState = this.skillSourceState.filter((item) => item.id !== id);
  }

  /** The `$` file group's demo source (a session's manifest paths). The two
   * run-surface reports also carry their writing card (`lastTaskId`), which is
   * the attribution the task panel's resource view reads; the composer group's
   * own sample paths stay for the `$` menu. The CSV is a manifest-only write by
   * the summary card: no attach event names it, so the panel's file group is
   * the one place it appears. */
  async sessionFiles(sessionId?: string, query: SessionFilesQuery = {}): Promise<SessionFilesView> {
    const files: SessionFileView[] = [
      { path: "src/composer.tsx", size: 1200, updatedSeq: 8 },
      { path: "docs/release.md", size: 640, updatedSeq: 5 },
    ];
    if (sessionId === fixtureRunSessionId || sessionId === fixtureForkSessionId) {
      files.push(
        {
          path: "reports/refund-analysis.md",
          hash: fixtureFileHash("reports/refund-analysis.md"),
          size: 2048,
          updatedSeq: 19,
          lastTaskId: "task-captain",
        },
        {
          path: "reports/refund-report.json",
          hash: fixtureFileHash("reports/refund-report.json"),
          size: 180,
          updatedSeq: 21,
          lastTaskId: "task-captain",
        },
      );
    }
    if (sessionId === fixtureRunSessionId) {
      files.push({
        path: "reports/refund-by-channel.csv",
        hash: fixtureFileHash("reports/refund-by-channel.csv"),
        size: 48,
        updatedSeq: 22,
        lastTaskId: "task-captain-summary",
      });
    }
    // The route's own page contract: path-sorted, an exclusive path cursor and
    // a bounded limit, so the fixture transport is paged exactly like the live
    // one instead of growing a one-shot answer the panel cannot page.
    const sorted = [...files].sort((left, right) => (left.path < right.path ? -1 : left.path > right.path ? 1 : 0));
    const cursor = query.cursor ?? "";
    const limit = Math.max(1, query.limit ?? 200);
    const remaining = sorted.filter((file) => file.path > cursor);
    const page = remaining.slice(0, limit);
    const hasMore = remaining.length > page.length;
    return {
      files: page,
      count: page.length,
      limit,
      truncated: hasMore,
      hasMore,
      nextCursor: hasMore ? page[page.length - 1]?.path : undefined,
    };
  }

  /** `GET /v1/sessions/search` in memory: bounded message hits across the
   * fixture's sessions, or session rows matched on title/preview. */
  async sessionSearch(query: string, opts: SessionSearchOptions = {}): Promise<SessionSearchView> {
    const needle = query.trim();
    if (opts.scope === "sessions") {
      const rows = [...this.sessions.values()]
        .filter((peer) => {
          const haystack = `${peer.meta.title ?? ""} ${peer.meta.lastMessage ?? ""}`.toLowerCase();
          return haystack.includes(needle.toLowerCase());
        })
        .sort((left, right) => (right.meta.updatedAt ?? "").localeCompare(left.meta.updatedAt ?? ""))
        .slice(0, opts.limit ?? 20)
        .map((peer) => ({
          sessionId: peer.id,
          title: peer.meta.title ?? "",
          createdAt: peer.meta.createdAt,
          updatedAt: peer.meta.updatedAt,
          lastMessageAt: peer.meta.lastMessageAt,
          snippet: matchSnippet(peer.meta.lastMessage ?? peer.meta.title ?? "", needle),
        }));
      return { scope: "sessions", query: needle, sessions: rows, count: rows.length, limit: opts.limit ?? 20, hasMore: false };
    }
    const hits: Array<{ sessionId: string; sessionTitle: string; seq: number; kind: string; role: string; at?: string; snippet: string }> = [];
    for (const peer of this.sessions.values()) {
      if (opts.sessionId && peer.id !== opts.sessionId) continue;
      for (const event of peer.events) {
        if (event.kind !== "user.message" && event.kind !== "assistant.message") continue;
        if (opts.kind && event.kind !== `${opts.kind}.message`) continue;
        const text = payloadText(event.payload);
        if (!text.toLowerCase().includes(needle.toLowerCase())) continue;
        const timestamp = (event.payload as { timestamp?: number } | undefined)?.timestamp;
        hits.push({
          sessionId: peer.id,
          sessionTitle: peer.meta.title ?? "",
          seq: event.seq,
          kind: event.kind,
          role: event.kind === "user.message" ? "user" : "assistant",
          at: typeof timestamp === "number" ? new Date(timestamp).toISOString() : peer.meta.updatedAt,
          snippet: matchSnippet(text, needle),
        });
      }
    }
    hits.sort((left, right) => (right.at ?? "").localeCompare(left.at ?? ""));
    const limit = opts.limit ?? 20;
    const page = hits.slice(0, limit);
    return {
      scope: "messages",
      query: needle,
      messages: page,
      count: page.length,
      limit,
      hasMore: hits.length > limit,
    };
  }

  /** `GET /v1/sessions/{id}/export` in memory: the transcript's text messages,
   * bounded by `limit`, keyset by seq. */
  async sessionExport(sessionId: string, opts: SessionExportOptions = {}): Promise<SessionExportView> {
    const peer = this.need(sessionId);
    const limit = Math.max(1, Math.min(500, opts.limit ?? 200));
    const after = opts.afterSeq ?? 0;
    const all = peer.events
      .filter((event) => event.seq > after && (event.kind === "user.message" || event.kind === "assistant.message"))
      .map((event) => ({
        seq: event.seq,
        kind: event.kind,
        role: event.kind === "user.message" ? "user" : "assistant",
        at: peer.meta.updatedAt,
        text: payloadText(event.payload),
      }))
      .filter((message) => message.text !== "");
    const page = all.slice(0, limit);
    return {
      sessionId,
      title: peer.meta.title ?? "",
      format: "json",
      messages: page,
      count: page.length,
      limit,
      afterSeq: after,
      nextAfterSeq: page.length > 0 ? page[page.length - 1].seq : 0,
      hasMore: all.length > limit,
      truncated: false,
    };
  }

  /** `GET /v1/sessions/{id}/deliverables` in memory: the same manifest rows the
   * `$` group reads, each with the deterministic hash and the preview link. */
  async sessionDeliverables(sessionId: string, opts: DeliverablesOptions = {}): Promise<DeliverablesView> {
    const source = await this.sessionFiles(sessionId);
    const files = [...(source.files ?? [])].sort((left, right) => left.path.localeCompare(right.path));
    const start = opts.after ? files.findIndex((file) => file.path > opts.after!) : 0;
    const from = start < 0 ? files.length : start;
    const limit = opts.limit ?? 100;
    const page = files.slice(from, from + limit);
    const rows = page.map((file) => {
      const hash = `sha256:${demoHash(file.path)}`;
      return {
        path: file.path,
        hash,
        size: file.size,
        mode: 0o644,
        updatedSeq: file.updatedSeq,
        lastTaskId: file.lastTaskId,
        previewUrl: `/v1/sessions/${sessionId}/file-preview?path=${encodeURIComponent(file.path)}&hash=${encodeURIComponent(hash)}`,
      };
    });
    return {
      sessionId,
      deliverables: rows,
      count: rows.length,
      limit,
      hasMore: from + limit < files.length,
      nextCursor: from + limit < files.length ? files[from + limit - 1].path : undefined,
    };
  }

  /** The `$` task group's demo source (the session's cards). */
  async sessionTasks(_sessionId: string): Promise<SessionTasksView> {
    return {
      tasks: [
        { taskId: "task-demo-1", title: "整理发布清单", status: "open", updatedAt: nowISO() },
        { taskId: "task-demo-2", title: "回滚演练", status: "done", updatedAt: nowISO() },
      ],
      count: 2,
      truncated: false,
    };
  }

  async plugins(): Promise<PluginsView> {
    if (this.options.pluginsFailStatus) {
      const status = this.options.pluginsFailStatus;
      throw new KeelApiError(status, status === 403 ? "forbidden" : "the plugin inventory is unavailable");
    }
    const started = new Date(Date.now() - 3_600_000).toISOString();
    const plugins = [
        {
          id: "keel.team",
          version: "1.0.0",
          state: "enabled",
          provides: { cli: demoTeamCli() },
          requires: [],
          tools: [],
          hooks: [],
          triggers: [],
          diagnostics: [],
          startedAt: started,
        },
        {
          id: "demo.workflow",
          version: "0.4.1",
          state: "enabled",
          // The server sends `provides` as the manifest's object (tools/hooks/
          // triggers/cli…), never as a bare list; the fixture mirrors that.
          provides: {
            tools: ["workflow.plan", "workflow.status"],
            hooks: ["turn.start", "turn.end"],
            triggers: ["demo.workflow.daily"],
            cli: [
              {
                path: ["workflow", "plan"],
                summary: "把一段目标拆成可执行的计划并入库。",
                description: "写入计划，可被后续运行读取；不修改既有计划。",
                permissions: ["workflow.write"],
                danger: "write",
                idempotent: false,
                callable_by: ["ui"],
                examples: ["keel workflow plan --goal 发布"],
              },
              {
                path: ["workflow", "status"],
                summary: "读取当前计划与各步骤状态。",
                permissions: ["workflow.read"],
                danger: "read",
                idempotent: true,
                callable_by: ["ui", "agent"],
              },
            ],
          },
          requires: [],
          tools: ["workflow.plan", "workflow.status"],
          hooks: ["turn.start", "turn.end"],
          triggers: [
            {
              id: "demo.workflow.daily",
              kind: "interval",
              schedule: "24h",
              prompt: "生成每日工作摘要并发到工作区。",
              enabled: true,
              owner: "demo.workflow",
            },
          ],
          diagnostics: [],
          startedAt: started,
        },
        {
          // W12's fixture contribution (change keel-harness-v2): one enabled
          // plugin whose chunk draws in the host tree, plus the data nav and
          // action forms. The development transport answers the same inventory
          // shape the server does, so the registry's sync is exercised by the
          // real path with no second installer.
          id: "keel.w12.fixture",
          version: "1.0.0",
          state: "enabled",
          layer: "ui",
          provides: {},
          requires: [],
          tools: [],
          hooks: [],
          triggers: [],
          diagnostics: [],
          startedAt: started,
          extensibility: { usable: true, doc: "EXTENSIBILITY.md", schema: "extensibility.json" },
          contributes: [
            { id: "top-band", slot: "keel.ui.top-band", form: "chunk", entry: "fixture:w12-hello", title: "W12 插件" },
            { id: "sidebar", slot: "keel.ui.sidebar", form: "chunk", entry: "fixture:w12-hello", title: "W12 插件侧栏" },
            {
              id: "settings-section",
              slot: "keel.ui.settings-section",
              form: "chunk",
              entry: "fixture:w12-hello",
              title: "W12 插件设置区",
            },
            { id: "route", slot: "keel.ui.route", form: "chunk", entry: "fixture:w12-hello", title: "W12 插件路由" },
            {
              id: "tool-renderer",
              slot: "keel.ui.tool-renderer",
              form: "chunk",
              entry: "fixture:w12-hello",
              title: "W12 工具渲染器",
              tool: "deploy.prepare",
            },
            {
              id: "message-part",
              slot: "keel.ui.message-part",
              form: "chunk",
              entry: "fixture:w12-hello",
              title: "W12 消息部件",
            },
            {
              // The attachment claim (change keel-plugin-attachment): a chunk
              // preview for images, declared in order before the PDF iframe.
              id: "attachment-preview",
              slot: "keel.ui.message-part",
              form: "chunk",
              entry: "fixture:w12-hello",
              title: "W12 附件预览",
              part: "attachment",
              mime: ["image/*"],
            },
            {
              // An iframe claim narrowed to the terminal target: the fixture
              // cannot host a page, and the terminal must still show the
              // explicit "graphical interface required" degradation.
              id: "attachment-iframe",
              slot: "keel.ui.message-part",
              form: "iframe",
              entry: "/plugins/keel.w12.fixture/ui/pdf.html",
              title: "W12 PDF 预览",
              part: "attachment",
              mime: ["application/pdf"],
              targets: ["tui"],
            },
            {
              id: "nav",
              slot: "keel.ui.nav",
              form: "data",
              payload: { label: "W12 插件导航", path: "/plugins", keywords: ["插件", "w12", "slot"] },
            },
            {
              id: "action",
              slot: "keel.ui.action",
              form: "data",
              payload: { label: "W12 插件动作", action: "navigate", path: "/settings", keywords: ["设置", "w12"] },
            },
          ],
        },
        {
          // P1-1 fixtures (change keel-open-intelligent-plugin): three server
          // route declarations that must NOT become in-app native routes.
          // A data route is a navigation payload, a web-only chunk is
          // unavailable in the terminal, and a failed chunk has no renderer.
          id: "test-route-data",
          version: "1.0.0",
          state: "enabled",
          layer: "ui",
          provides: {},
          requires: [],
          tools: [],
          hooks: [],
          triggers: [],
          diagnostics: [],
          startedAt: started,
          contributes: [
            {
              id: "test-route-data-nav",
              slot: "keel.ui.route",
              form: "data",
              title: "Test data route",
              payload: { path: "/plugins/test-route-data", label: "Test data route" },
            },
          ],
        },
        {
          // [data, chunk] is the ordering that used to make the entry say
          // in-app while PluginRouteSurface picked the data entry and showed a
          // failure face. The shared selector must skip data and choose this
          // chunk.
          id: "test-route-data-then-chunk",
          version: "1.0.0",
          state: "enabled",
          layer: "ui",
          provides: {},
          requires: [],
          tools: [],
          hooks: [],
          triggers: [],
          diagnostics: [],
          startedAt: started,
          contributes: [
            {
              id: "data-then-chunk-nav",
              slot: "keel.ui.route",
              form: "data",
              title: "Test data-first navigation",
              payload: { path: "/plugins/test-route-data-then-chunk", label: "Test nav route" },
            },
            {
              id: "data-then-chunk-page",
              slot: "keel.ui.route",
              form: "chunk",
              entry: "fixture:w12-hello",
              title: "Test chunk route",
            },
          ],
        },
        {
          id: "test-route-web-only",
          version: "1.0.0",
          state: "enabled",
          layer: "ui",
          provides: {},
          requires: [],
          tools: [],
          hooks: [],
          triggers: [],
          diagnostics: [],
          startedAt: started,
          contributes: [
            {
              id: "test-route-web-only-page",
              slot: "keel.ui.route",
              form: "chunk",
              entry: "fixture:w12-hello",
              title: "Test web-only route",
              targets: ["web"],
            },
          ],
        },
        {
          id: "test-route-failed",
          version: "1.0.0",
          state: "enabled",
          layer: "ui",
          provides: {},
          requires: [],
          tools: [],
          hooks: [],
          triggers: [],
          diagnostics: [],
          startedAt: started,
          contributes: [
            {
              id: "test-route-failed-page",
              slot: "keel.ui.route",
              form: "chunk",
              entry: "fixture:w12-broken-load",
              title: "Test failed route",
            },
          ],
        },
        {
          id: "test-route-loading",
          version: "1.0.0",
          state: "enabled",
          layer: "ui",
          provides: {},
          requires: [],
          tools: [],
          hooks: [],
          triggers: [],
          diagnostics: [],
          startedAt: started,
          contributes: [
            {
              id: "test-route-loading-page",
              slot: "keel.ui.route",
              form: "chunk",
              entry: "fixture:w12-loading",
              title: "Test loading route",
            },
          ],
        },
        {
          id: "demo.webhook",
          version: "0.2.0",
          state: "failed",
          provides: { hooks: ["turn.end"] },
          requires: ["demo.workflow"],
          tools: [],
          hooks: ["turn.end"],
          triggers: [
            {
              id: "demo.webhook.oncall",
              kind: "webhook",
              prompt: "处理一条值班 webhook：{{payload}}",
              enabled: false,
              owner: "demo.webhook",
            },
          ],
          diagnostics: ["start failed: listen tcp 127.0.0.1:0: permission denied"],
          stoppedAt: new Date(Date.now() - 3_590_000).toISOString(),
        },
    ];
    return {
      generation: 3,
      plugins: this.pluginFixtures
        ? plugins
        : plugins.filter(
            (plugin) => plugin.id !== "keel.w12.fixture" && !plugin.id.startsWith("test-route-"),
          ),
      hooks: { subscriptions: 6, emitted: 42, delivered: 42, dropped: 0, failed: 1, queued: 0, capacity: 256 },
      tools: ["workflow.plan", "workflow.status", "clock.now"],
      hookStats: { subscriptions: 6, emitted: 42, delivered: 42, dropped: 0, failed: 1, queued: 0, capacity: 256 },
    };
  }

  async triggers(): Promise<TriggersView> {
    return {
      triggers: [
        {
          id: "demo.workflow.daily",
          kind: "interval",
          schedule: "24h",
          prompt: "生成每日工作摘要并发到工作区。",
          enabled: true,
          owner: "demo.workflow",
          nextFireAt: new Date(Date.now() + 6 * 3_600_000).toISOString(),
          lastFireAt: new Date(Date.now() - 18 * 3_600_000).toISOString(),
          lastStatus: "started",
          fires: this.triggerFires,
          failures: 1,
        },
        {
          id: "demo.webhook.oncall",
          kind: "webhook",
          prompt: "处理一条值班 webhook：{{payload}}",
          enabled: false,
          owner: "demo.webhook",
          fires: 3,
          failures: 3,
          lastStatus: "disabled",
        },
      ],
    };
  }

  async fireTrigger(id: string, reason = "manual"): Promise<FireResultView> {
    const registry = await this.triggers();
    const trigger = (registry.triggers ?? []).find((item) => item.id === id);
    if (!trigger) throw new KeelApiError(404, `trigger ${id} was not found`);
    if (trigger.enabled === false) throw new KeelApiError(409, `trigger ${id} is disabled`);
    this.triggerFires += 1;
    this.sequence += 1;
    void reason;
    return {
      triggerId: id,
      status: "started",
      idempotencyKey: `demo-fire-${this.sequence}`,
      sessionId: `demo-trigger-${this.sequence}`,
      seq: 1,
      deduped: false,
      attempts: 1,
    };
  }

  /** The retry seam, same contract as the server: resolve the turn's own input
   * from the log and re-ask it as a NEW queued message (never a rewrite). */
  async retryTurn(sessionId: string, turnId: string): Promise<RetryResult> {
    const peer = this.need(sessionId);
    const raw = turnId.startsWith("t_") ? turnId.slice(2) : "";
    const seq = Number.parseInt(raw, 10);
    if (!raw || !Number.isFinite(seq) || seq <= 0) {
      throw new KeelApiError(400, 'turnId must be the client turn id, "t_<seq>"');
    }
    const event = peer.events.find((item) => item.seq === seq);
    if (!event) throw new KeelApiError(404, "turn not found");
    let source: { text?: string; selection?: ModelSelection } | undefined;
    if (event.kind === "user.message") {
      source = event.payload as { text?: string; selection?: ModelSelection };
    } else if (event.kind === "assistant.message") {
      const inputSeqs = (event.payload as { inputSeqs?: number[] }).inputSeqs ?? [];
      const input = peer.events.find((item) => item.seq === inputSeqs[inputSeqs.length - 1]);
      if (!input || input.kind !== "user.message") {
        throw new KeelApiError(400, "turn is not a user turn");
      }
      source = input.payload as { text?: string; selection?: ModelSelection };
    } else {
      throw new KeelApiError(400, "turn is not a user turn");
    }
    const requestId = `retry:${this.sequence++}-${Math.random().toString(36).slice(2, 8)}`;
    await this.send(peer, source.text ?? "", "queue", requestId, undefined, source.selection);
    return { created: true, seq: peer.nextSeq - 1, requestId };
  }

  // ---- self-update (fixture) ---------------------------------------------
  //
  // The fixture is a browser demo, not a local install; there is nothing to
  // update and no process to replace. It answers the neutral idle shape so the
  // settings card explains the deployment instead of showing a fake version.
  // The selected lane is remembered (the demo has no signed release to offer
  // on either channel, so the card shows the lane it would check and still
  // reports no pending update).
  private updateChannel: UpdateChannel = "stable";

  private fixtureUpdateStatus(): UpdateStatus {
    return {
      state: "idle",
      current: "demo",
      latest: "",
      channel: this.updateChannel,
      prerelease: false,
      notes: "",
      assets: [],
      canInstall: false,
      updateAvailable: false,
      mirrorUrl: "",
      manifestUrl: "",
      progress: null,
      staged: false,
      installed: false,
      restartRequired: false,
      error: "",
      checkedAt: null,
    };
  }

  async updateStatus(): Promise<UpdateStatus> {
    return this.fixtureUpdateStatus();
  }

  async checkUpdate(): Promise<UpdateStatus> {
    return this.fixtureUpdateStatus();
  }

  async applyUpdate(): Promise<UpdateStatus> {
    return this.fixtureUpdateStatus();
  }

  async saveUpdateSettings(settings: { mirrorUrl?: string; manifestUrl?: string; channel?: UpdateChannel }): Promise<UpdateStatus> {
    // Only the channel is remembered (omitted keeps the stored lane, the
    // server's PUT semantics); the baseline fixture ignores mirror/manifest
    // (they stay "" on the status, a browser demo has no release host).
    if (settings.channel === "stable" || settings.channel === "alpha") this.updateChannel = settings.channel;
    return this.fixtureUpdateStatus();
  }

  // ---- identity & access (change keel-bot-identity-access, A4.4a) ---------
  //
  // The development fixture's sample deployment. Every method delegates to
  // `FixtureIdentity`, whose in-memory transitions are the same writes a live
  // deployment performs, so the books shell renders real state (and its five
  // states) without a server. A product launch never reaches this class.

  // ---- board (keel-board-v1, Phase 2) ------------------------------------
  //
  // The scripted tenant lives in `fixture-board.ts`; these delegations keep one
  // transport shape for the page and its harness. The product never selects
  // the fixture.

  private readonly boardFixture = new FixtureBoard();

  boardMe = () => this.boardFixture.boardMe();
  boardChannels = (after?: string, limit?: number) => this.boardFixture.boardChannels(after, limit);
  boardActors = (limit?: number) => this.boardFixture.boardActors(limit);
  boardTasks = (query: Parameters<FixtureBoard["boardTasks"]>[0]) => this.boardFixture.boardTasks(query);
  boardThread = (id: string, after?: string, limit?: number) =>
    this.boardFixture.boardThread(id, after, limit);
  boardCreateTask = (input: Parameters<FixtureBoard["boardCreateTask"]>[0]) =>
    this.boardFixture.boardCreateTask(input);
  boardReply = (input: Parameters<FixtureBoard["boardReply"]>[0]) => this.boardFixture.boardReply(input);
  boardClaim = (id: string, input: { lease?: number; token?: string }) => this.boardFixture.boardClaim(id, input);
  boardClaimReady = (input: Parameters<FixtureBoard["boardClaimReady"]>[0]) =>
    this.boardFixture.boardClaimReady(input);
  boardRenew = (id: string, input: { epoch: number; token: string; lease?: number }) =>
    this.boardFixture.boardRenew(id, input);
  boardRelease = (id: string, input: { epoch?: number; token?: string; force?: boolean }) =>
    this.boardFixture.boardRelease(id, input);
  boardTakeover = (id: string) => this.boardFixture.boardTakeover(id);
  boardComplete = (id: string, input: { epoch: number; token: string; result?: string }) =>
    this.boardFixture.boardComplete(id, input);
  boardFail = (id: string, input: { epoch: number; token: string; reason: string }) =>
    this.boardFixture.boardFail(id, input);
  boardBlock = (id: string, input: { reason: string; kind?: string; epoch?: number; token?: string }) =>
    this.boardFixture.boardBlock(id, input);
  boardUnblock = (id: string, input: { reply?: string }) => this.boardFixture.boardUnblock(id, input);
  boardReopen = (id: string) => this.boardFixture.boardReopen(id);
  boardAssign = (id: string, input: { for: string | null }) => this.boardFixture.boardAssign(id, input);
  boardNeeds = (id: string, needs: string[]) => this.boardFixture.boardNeeds(id, needs);
  boardCancel = (id: string, input: { reason: string }) => this.boardFixture.boardCancel(id, input);
  boardSyncEntries = () => this.boardFixture.boardSyncEntries();
  boardSyncCredentials = () => this.boardFixture.boardSyncCredentials();
  boardSyncStatus = () => this.boardFixture.boardSyncStatus();
  boardSyncInbox = (key?: string) => this.boardFixture.boardSyncInbox(key);
  boardSyncRetryInbox = (id: string, key: string) => this.boardFixture.boardSyncRetryInbox(id, key);
  boardSyncFailures = (key?: string) => this.boardFixture.boardSyncFailures(key);
  boardSyncRetryOutbox = (id: string) => this.boardFixture.boardSyncRetryOutbox(id);
  boardWatchers = () => this.boardFixture.boardWatchers();
  boardWatcherEnable = (id: string, enabled: boolean) => this.boardFixture.boardWatcherEnable(id, enabled);
  boardWatcherDeliveries = (id: string) => this.boardFixture.boardWatcherDeliveries(id);
  boardWatcherRetryDelivery = (id: string, seq: string) =>
    this.boardFixture.boardWatcherRetryDelivery(id, seq);
  boardSchedules = () => this.boardFixture.boardSchedules();
  boardScheduleEnable = (id: string, enabled: boolean) => this.boardFixture.boardScheduleEnable(id, enabled);
  boardScheduleCancel = (id: string, opts: { reason?: string; status?: string } = {}) =>
    this.boardFixture.boardScheduleCancel(id, opts);
  boardStream = (opts: BoardStreamOptions) => this.boardFixture.boardStream(opts);

  whoami(): Promise<WhoAmI> {
    return this.identity.whoami();
  }

  listProjects(): Promise<WorkProject[]> {
    return this.identity.listProjects();
  }

  getProjectDetail(projectId: string): Promise<ProjectDetail> {
    return this.identity.getProjectDetail(projectId);
  }

  createProject(input: CreateProjectInput): Promise<WorkProject> {
    return this.identity.createProject(input);
  }

  addProjectMember(projectId: string, botId: string): Promise<void> {
    return this.identity.addProjectMember(projectId, botId);
  }

  removeProjectMember(projectId: string, botId: string): Promise<void> {
    return this.identity.removeProjectMember(projectId, botId);
  }

  listSessionPins(): Promise<PinSnapshot> {
    return this.identity.listSessionPins();
  }

  pinSession(sessionId: string): Promise<void> {
    return this.identity.pinSession(sessionId);
  }

  unpinSession(sessionId: string): Promise<void> {
    return this.identity.unpinSession(sessionId);
  }

  reorderSessionPins(sessionIds: string[], sortVersion: number): Promise<PinSnapshot> {
    return this.identity.reorderSessionPins(sessionIds, sortVersion);
  }

  listAccounts(limit = 100): Promise<IdentityPage<AccountView>> {
    return this.identity.listAccounts(limit);
  }

  createAccount(input: CreateAccountInput): Promise<CreateAccountResult> {
    return this.identity.createAccount(input);
  }

  getAccount(accountId: string): Promise<{ account: AccountView; groups: PermissionGroupSummary[] }> {
    return this.identity.getAccount(accountId);
  }

  setAccountDisabled(accountId: string, disabled: boolean, reason?: string): Promise<AccountView> {
    return this.identity.setAccountDisabled(accountId, disabled, reason);
  }

  updateAccount(accountId: string, displayName: string): Promise<AccountView> {
    return this.identity.updateAccount(accountId, displayName);
  }

  resetAccountPassword(accountId: string, password: string): Promise<void> {
    return this.identity.resetAccountPassword(accountId, password);
  }

  addAccountGroup(accountId: string, groupId: string): Promise<void> {
    return this.identity.addAccountGroup(accountId, groupId);
  }

  removeAccountGroup(accountId: string, groupId: string): Promise<void> {
    return this.identity.removeAccountGroup(accountId, groupId);
  }

  listPermissionGroups(limit = 100): Promise<IdentityPage<PermissionGroupSummary>> {
    return this.identity.listPermissionGroups(limit);
  }

  getPermissionGroup(groupId: string): Promise<PermissionGroupDetail> {
    return this.identity.getPermissionGroup(groupId);
  }

  createPermissionGroup(name: string): Promise<PermissionGroupSummary> {
    return this.identity.createPermissionGroup(name);
  }

  addPermissionGroupMember(groupId: string, accountId: string): Promise<void> {
    return this.identity.addPermissionGroupMember(groupId, accountId);
  }

  removePermissionGroupMember(groupId: string, accountId: string): Promise<void> {
    return this.identity.removePermissionGroupMember(groupId, accountId);
  }

  addPermissionGroupGrant(groupId: string, key: string, scope: string): Promise<void> {
    return this.identity.addPermissionGroupGrant(groupId, key, scope);
  }

  removePermissionGroupGrant(groupId: string, key: string, scope: string): Promise<void> {
    return this.identity.removePermissionGroupGrant(groupId, key, scope);
  }

  listBots(limit = 100, includeArchived = false): Promise<IdentityPage<BotView>> {
    return this.identity.listBots(limit, includeArchived);
  }

  getBot(botId: string): Promise<BotView> {
    return this.identity.getBot(botId);
  }

  createBot(input: CreateBotInput): Promise<BotView> {
    return this.identity.createBot(input);
  }

  updateBot(botId: string, input: UpdateBotInput): Promise<BotView> {
    return this.identity.updateBot(botId, input);
  }

  archiveBot(botId: string): Promise<void> {
    return this.identity.archiveBot(botId);
  }

  invokeBot(botId: string, text: string): Promise<RunStartView> {
    return this.identity.invokeBot(botId, text);
  }

  listBotKeys(botId: string): Promise<BotKeyView[]> {
    return this.identity.listBotKeys(botId);
  }

  issueBotKey(botId: string, label = "", accountId?: string): Promise<{ key: BotKeyView; plaintext: string; notice: string }> {
    void accountId;
    return this.identity.issueBotKey(botId, label);
  }

  revokeBotKey(botId: string, keyId: string): Promise<void> {
    return this.identity.revokeBotKey(botId, keyId);
  }

  listAccountKeys(accountId: string): Promise<AccountKeyView[]> {
    return this.identity.listAccountKeys(accountId);
  }

  issueAccountKey(accountId: string, label = ""): Promise<IssuedAccountKeyView> {
    return this.identity.issueAccountKey(accountId, label);
  }

  revokeAccountKey(accountId: string, keyId: string): Promise<void> {
    return this.identity.revokeAccountKey(accountId, keyId);
  }

  listProfiles(limit = 100): Promise<IdentityPage<ProfileView>> {
    return this.identity.listProfiles(limit);
  }

  getProfile(profileId: string): Promise<ProfileView> {
    return this.identity.getProfile(profileId);
  }

  listRoles(limit = 100): Promise<IdentityPage<RoleView>> {
    return this.identity.listRoles(limit);
  }

  listTeamBots(limit = 100, includeArchived = false): Promise<IdentityPage<TeamBotView>> {
    return this.identity.listTeamBots(limit, includeArchived);
  }

  getTeamBot(teamBotId: string): Promise<TeamBotView> {
    return this.identity.getTeamBot(teamBotId);
  }

  createTeamBot(input: CreateTeamBotInput): Promise<TeamBotView> {
    return this.identity.createTeamBot(input);
  }

  updateTeamBot(teamBotId: string, input: UpdateTeamBotInput): Promise<TeamBotView> {
    return this.identity.updateTeamBot(teamBotId, input);
  }

  updateTeamBotRoster(
    teamBotId: string,
    roster: RosterEntry[] | undefined,
    expectedRevision: number,
  ): Promise<TeamBotView> {
    return this.identity.updateTeamBotRoster(teamBotId, roster, expectedRevision);
  }

  archiveTeamBot(teamBotId: string): Promise<void> {
    return this.identity.archiveTeamBot(teamBotId);
  }

  startTeamBot(teamBotId: string, text?: string): Promise<RunStartView> {
    return this.identity.startTeamBot(teamBotId, text);
  }

  sessionEvents(sessionId: string): Promise<SessionEventView[]> {
    return this.identity.sessionEvents(sessionId);
  }

  teamTasks(sessionId: string): Promise<TeamTasksView> {
    return this.identity.teamTasks(sessionId);
  }

  taskPanel(sessionId: string, memberLimit?: number, eventLimit?: number): Promise<TaskPanelView> {
    return this.identity.taskPanel(sessionId, memberLimit, eventLimit);
  }

  /** `GET /v1/sessions/{id}/external/projection` (change keel-oar-renderer):
   * the demo's one external session, folded server-side exactly like the live
   * route. The typed refusals mirror it too — a launch without the OAR sample
   * is a deployment without the journal (501), and every other session is not
   * external (404). */
  async externalProjection(sessionId: string): Promise<ExternalProjectionView> {
    if (!this.oarFixtures) {
      throw new KeelApiError(
        501,
        "this deployment has not wired the OAR journal",
        [],
        undefined,
        "oar_not_wired",
      );
    }
    if (sessionId !== FIXTURE_OAR_SESSION_ID) {
      throw new KeelApiError(404, "not an external session", [], undefined, "not_external_session");
    }
    return demoOarProjection(sessionId);
  }

  async filePreview(sessionId: string, path: string, referenceHash?: string, offset = 0): Promise<FilePreviewView> {
    try {
      return await this.identity.filePreview(sessionId, path, referenceHash, offset);
    } catch (error) {
      // The generic demo paths are not in the run session's file map; the
      // manifest above still holds them, so the preview reads their fixed demo
      // text instead of claiming the file is missing.
      const content = fixtureFileContent[path];
      if (content === undefined) throw error;
      const hash = `sha256:${demoHash(path)}`;
      const lines = content.split("\n").length;
      return {
        path,
        hash,
        size: content.length,
        offset,
        limit: 200,
        totalLines: lines,
        returnedLines: lines,
        nextOffset: lines,
        truncated: false,
        content,
        referenceHash,
        matchesReference: referenceHash === undefined ? undefined : referenceHash === hash,
      };
    }
  }

  listSubagents(parentSessionId?: string): Promise<SubagentView[]> {
    return this.identity.listSubagents(parentSessionId);
  }

  cancelSession(sessionId: string): Promise<SessionCancelView> {
    return this.identity.cancelSession(sessionId);
  }

  listShares(kind: ShareResourceKind, resourceId: string): Promise<ShareView[]> {
    return this.identity.listShares(kind, resourceId);
  }

  addShare(kind: ShareResourceKind, resourceId: string, input: ShareInput): Promise<ShareWriteResult> {
    return this.identity.addShare(kind, resourceId, input);
  }

  revokeShare(kind: ShareResourceKind, resourceId: string, input: ShareInput): Promise<ShareWriteResult> {
    return this.identity.revokeShare(kind, resourceId, input);
  }

  listAuditEvents(query?: AuditQuery): Promise<IdentityPage<AuditEventView>> {
    return this.identity.listAuditEvents(query);
  }

  private guardRevision(expectedRevision: number | undefined) {
    if (expectedRevision === undefined) return;
    if (expectedRevision !== this.settingsState.revision) {
      throw new KeelApiError(
        409,
        `model settings revision conflict: expected revision ${expectedRevision} does not match the current revision`,
        [],
        this.settingsState.revision,
      );
    }
  }

  /** The demo body of the resolver: provider/model views and the default
   * selection's executability share one derivation, like the server's. */
  private resolveSelection(document: Record<string, unknown>): {
    providers: ProviderView[];
    models: ModelView[];
    issues: SettingsIssue[];
  } {
    const rows = Array.isArray(document.providers) ? document.providers : [];
    const models: ModelView[] = [];
    const providers: ProviderView[] = [];
    for (const raw of rows) {
      const provider = asRecord(raw);
      const providerId = String(provider.id ?? "");
      if (!providerId) continue;
      const access = asRecord(provider.access);
      const accessType = typeof access.type === "string" ? access.type : "";
      const env = typeof access.env === "string" ? access.env : "";
      const ref = typeof access.ref === "string" ? access.ref : "";
      const refName = ref.startsWith("secret:") ? ref.slice("secret:".length) : "";
      const credential = env || ref;
      // `type: "none"` is the credential-free declaration the server's
      // modelcfg accepts for a local server (a key is not needed to resolve).
      const resolvable =
        accessType === "none"
          ? true
          : env
            ? DEMO_CREDENTIALS.includes(env)
            : refName
              ? this.secretState.some((item) => item.name === refName)
              : false;
      const modelIds = Array.isArray(provider.modelIds) ? provider.modelIds.map(String) : [];
      // Provider completeness, independent of credentials, exactly as
      // `internal/modelcfg/resolver.go` computes it: a non-demo protocol with
      // no base URL, no access type, or an access type the runtime does not
      // support is incomplete. `ProviderViews()` only appends the credential
      // issue to an *executable* provider, so this branch is what gives the
      // provider `executable: false` and a configuration issue instead.
      const providerApi = asRecord(provider.api);
      const apiType = typeof providerApi.type === "string" ? providerApi.type : "";
      const baseUrl = typeof providerApi.baseUrl === "string" ? providerApi.baseUrl : "";
      const providerIssues: SettingsIssue[] = [];
      let providerComplete = true;
      if (!DEMO_PROTOCOLS.includes(String(apiType ?? ""))) {
        providerIssues.push({
          field: "api.type",
          message: `unsupported API type ${JSON.stringify(apiType ?? "")} (want ${DEMO_PROTOCOLS.join("|")})`,
        });
        providerComplete = false;
      }
      if (String(apiType ?? "") !== "demo" && !baseUrl.trim()) {
        providerIssues.push({ field: "api.baseUrl", message: "base URL is required" });
        providerComplete = false;
      }
      if (accessType !== "none" && accessType !== "api-key") {
        providerIssues.push({
          field: "access.type",
          message: accessType
            ? `unsupported access type ${JSON.stringify(accessType)} (want api-key|none)`
            : "access type is required (want api-key|none)",
        });
        providerComplete = false;
      } else if (accessType === "api-key" && !env.trim() && !ref.trim()) {
        // The server's rule (`internal/modelcfg/resolver.go`): an api-key
        // provider must declare a source; `type: "none"` is the only free
        // declaration.
        providerIssues.push({
          field: "access",
          message: "access environment variable name or secret reference is required",
        });
        providerComplete = false;
      }
      // A complete provider whose credential cannot resolve stays executable;
      // the server only marks it unselectable and appends the credential issue.
      if (!resolvable && providerComplete) {
        // The server's shape (`internal/servicehost/models.go` credentialIssue):
        // the field names the declared access, the message reads as one
        // sentence. A complete provider stays `executable: true`; the server
        // only forces `selectable: false` on it and its models, so the settings
        // surface must read this issue instead of the flag.
        const field = env ? "access.env" : ref ? "access.ref" : "access";
        const message = env
          ? `access.env (${env}) is not set in this process, no secret named "${env}" is stored for this tenant, and no API key is configured`
          : ref
            ? `secret reference ${ref} names the tenant secret, but this deployment has no tenant secret storage (KEEL_SECRET_KEY is not configured)`
            : "the provider declares no access reference and no API key is configured";
        providerIssues.push({ field, message });
      }
      const providerModels: ModelView[] = modelIds.map((modelId) => {
        // The demo's exact per-model rule (what the model editor saves) wins
        // over the capability seed, exactly as the server's providerModelRules
        // layer does.
        const rule = asRecord(
          (Array.isArray(document.providerModelRules) ? document.providerModelRules : []).find((entry) => {
            const candidate = asRecord(entry);
            return candidate.providerId === providerId && candidate.modelId === modelId;
          }),
        );
        const ruleConfig = asRecord(rule.config);
        const ruleProperties = asRecord(ruleConfig.properties);
        const ruleOptions = asRecord(ruleConfig.options);
        const ruleMaxOutput = asRecord(ruleOptions.maxOutputTokens);
        const ruleReasoning = asRecord(ruleOptions.reasoningLevel);
        const hasRuleReasoning = Object.prototype.hasOwnProperty.call(ruleOptions, "reasoningLevel");
        const declaredReasoning = Array.isArray(ruleReasoning.values)
          ? ruleReasoning.values.filter((value): value is string => typeof value === "string")
          : [];
        const rulePricing = asRecord(ruleConfig.pricing);
        const caps = demoModelCapabilities(modelId);
        const declaredInput = asRecord(ruleProperties.inputFormat);
        const declaredOutput = asRecord(ruleProperties.outputFormat);
        const baseOptions = demoOptions(modelId);
        // Merge patch semantics (server: mergeJSONObjects): a rule's modality
        // object patches the capability seed key by key; a null key clears the
        // inherited fact, the other keys stay.
        const mergedInput: Record<string, unknown> = {
          text: true,
          image: caps.image,
          video: false,
          audio: false,
          pdf: false,
          ...declaredInput,
        };
        for (const [key, value] of Object.entries(declaredInput)) {
          if (value === null) delete mergedInput[key];
        }
        const mergedOutput: Record<string, unknown> = { text: true, ...declaredOutput };
        for (const [key, value] of Object.entries(declaredOutput)) {
          if (value === null) delete mergedOutput[key];
        }
        // The price list merges the same way: a cleared field (null) is gone
        // from this model's list, the fields the dialog did not edit stay; a
        // rule's `pricing: null` removes the whole block.
        const pricingCleared =
          Object.prototype.hasOwnProperty.call(ruleConfig, "pricing") && ruleConfig.pricing === null;
        const mergedPricing: Record<string, unknown> = pricingCleared
          ? {}
          : { ...asRecord(demoPricing(modelId)), ...rulePricing };
        for (const [key, value] of Object.entries(rulePricing)) {
          if (value === null) delete mergedPricing[key];
        }
        const modelEnabled = ruleConfig.enabled === false ? false : true;
        const model: ModelView = {
          providerId,
          modelId,
          providerType: typeof ruleConfig.providerType === "string" ? ruleConfig.providerType : undefined,
          api: asRecord(provider.api) as ModelView["api"],
          properties: {
            contextWindow:
              ruleProperties.contextWindow === null
                ? 0
                : demoNumber(ruleProperties.contextWindow) ?? caps.contextWindow,
            inputFormat: demoMediaIn(mergedInput),
            outputFormat: demoMediaOut(mergedOutput),
            supportsToolCall: ruleProperties.supportsToolCall === undefined ? true : ruleProperties.supportsToolCall === true,
            supportsJsonSchemaOutput:
              ruleProperties.supportsJsonSchemaOutput === undefined
                ? true
                : ruleProperties.supportsJsonSchemaOutput === true,
            supportsNativeWebSearch: ruleProperties.supportsNativeWebSearch === true,
          },
          options: {
            ...baseOptions,
            reasoningLevel: hasRuleReasoning
              ? {
                  values: declaredReasoning,
                  map: asRecord(ruleReasoning.map) as Record<string, Record<string, unknown>>,
                }
              : baseOptions.reasoningLevel,
            maxOutputTokens:
              Object.keys(ruleMaxOutput).length > 0
                ? {
                    max: ruleMaxOutput.max === null ? 0 : demoNumber(ruleMaxOutput.max) ?? 8192,
                    map: {},
                  }
                : baseOptions.maxOutputTokens,
          },
          pricing:
            Object.keys(mergedPricing).length > 0 ? demoPricingOf(mergedPricing) : undefined,
          taxonomy: demoCatalogRow(modelId, providerId)?.config.taxonomy as ModelView["taxonomy"] | undefined,
          enabled: modelEnabled,
          // Config completeness, exactly as the server's resolver reports it:
          // a complete model of a credential-less provider stays Executable
          // and is only Selectable=false (ProviderViews). The credential fact
          // is carried by the provider's issue, never by this flag.
          executable: true,
          selectable: resolvable && modelEnabled,
        };
        models.push(model);
        return model;
      });
      const providerView: ProviderView = {
        providerId,
        name: typeof provider.name === "string" ? provider.name : undefined,
        visibility: "visible",
        api: asRecord(provider.api) as ProviderView["api"],
        access: { type: accessType || "api-key", env: env || undefined, ref: ref || undefined },
        models: providerModels,
        issues: providerIssues.length ? providerIssues : undefined,
        // Provider and model completeness are independent on the server
        // (resolveProvider vs resolveModel): a fully-described model keeps
        // `executable: true` under a provider missing its base URL or a usable
        // access declaration, and ProviderViews keeps it on the card.
        executable: providerComplete,
        selectable: providerComplete && resolvable && providerModels.some((model) => model.selectable === true),
      };
      providers.push(providerView);
    }
    return { providers, models, issues: [] };
  }

  /** The demo validator: the same shape checks the server's modelcfg makes,
   * with field paths. */
  private validateDocument(document: Record<string, unknown>): SettingsIssue[] {
    const issues: SettingsIssue[] = [];
    if (document.schemaVersion !== 1) {
      issues.push({ field: "schemaVersion", message: "schemaVersion must be 1" });
    }
    const rows = document.providers;
    // An empty providers array is a legal document (the server's modelcfg
    // accepts `{"providers":[]}`): it is the state after deleting the last
    // provider, and `validateDocument` only refuses it when that deletion would
    // also drop a serving default (below). Non-array is still a shape error.
    if (!Array.isArray(rows)) {
      issues.push({ field: "providers", message: "providers must be an array" });
    } else {
      rows.forEach((raw, index) => {
        const provider = asRecord(raw);
        if (typeof provider.id !== "string" || !provider.id) {
          issues.push({ field: `providers[${index}].id`, message: "provider id is required" });
        }
        const api = asRecord(provider.api);
        if (!DEMO_PROTOCOLS.includes(String(api.type ?? ""))) {
          issues.push({
            field: `providers[${index}].api.type`,
            message: `unknown api type ${String(api.type ?? "(missing)")}`,
          });
        }
        const access = asRecord(provider.access);
        // `type: "none"` is the credential-free declaration the server's
        // modelcfg accepts for a local server; it needs no env/ref.
        if (access.type !== "none" && !access.env && !access.ref) {
          issues.push({ field: `providers[${index}].access`, message: "access needs env or ref" });
        }
      });
    }
    const selection = asRecord(document.selection);
    const modelId = typeof selection.modelId === "string" ? selection.modelId.trim() : "";
    const providerId = typeof selection.providerId === "string" ? selection.providerId.trim() : "";
    // The server's `defaultSelectionIssues` treats any non-zero selection as
    // executable: a providerId-only candidate is resolved through the factory,
    // which answers `selection.modelId: model id is required`. That verdict is
    // the same before and after a default exists, so this branch must not fall
    // through to the "no default yet" allowance. The zero-value selection (both
    // empty) is the only "no default" spelling.
    const serving = asRecord(this.settingsState.document.selection);
    const servingModelId = typeof serving.modelId === "string" ? serving.modelId.trim() : "";
    if (!modelId) {
      if (providerId) {
        issues.push({ field: "selection.modelId", message: "model id is required" });
      } else if (servingModelId) {
        issues.push({
          field: "selection.modelId",
          message:
            "a default selection is required: every run that carries no selection of its own resolves it",
        });
      }
    } else {
      const resolution = this.resolveSelection(document);
      const target = resolution.models.find(
        (model) => model.modelId === modelId && (!providerId || model.providerId === providerId),
      );
      if (!target) {
        issues.push({
          field: "selection.modelId",
          message: `selection ${providerId ? `${providerId}/` : ""}${modelId} does not match any declared model`,
        });
      } else if (
        !target.executable ||
        // A complete model of a credential-less provider is Executable but not
        // selectable; the default-selection contract refuses it the same way.
        // An incomplete provider is refused too: `resolveModel` alone can
        // report the model complete, but the provider factory fails closed.
        resolution.providers.find((item) => item.providerId === target.providerId)?.executable === false ||
        resolution.providers
          .find((item) => item.providerId === target.providerId)
          ?.issues?.some((issue) => /^access(\.(env|ref))?$/.test(issue.field))
      ) {
        const provider = resolution.providers.find((item) => item.providerId === target.providerId);
        issues.push({
          field: `providers.${target.providerId}.access`,
          message: provider?.issues?.[0]?.message ?? `credential for ${target.providerId} is not resolvable`,
        });
      } else {
        const level = typeof selection.reasoningLevel === "string" ? selection.reasoningLevel : "";
        const levels = target.options?.reasoningLevel?.values ?? [];
        if (level && !levels.includes(level)) {
          issues.push({
            field: "selection.reasoningLevel",
            message: REASONING_LEVELS.includes(level)
              ? `reasoning level ${level} is not declared by ${target.providerId}/${target.modelId}`
              : `unknown reasoning level ${level}`,
          });
        }
      }
    }
    return issues;
  }

  // ---- seeds ------------------------------------------------------------

  private peer(id: string, title: string, runStatus = "done"): Peer {
    return {
      id,
      meta: {
        sessionId: id,
        title,
        lastMessage: "",
        lastSeq: 0,
        runStatus,
        createdAt: nowISO(),
        updatedAt: nowISO(),
        lastMessageAt: nowISO(),
        // The fixture's sessions belong to the current user, like a live
        // deployment's own workspace. The shared sample below overrides one
        // row so 「共享给我」 has a real member.
        ownerAccountId: fixtureCurrentAccountId,
        createdByAccountId: fixtureCurrentAccountId,
        ownerDisplayName: "李娜",
        shared: false,
        sharedWithMe: false,
      },
      events: [],
      nextSeq: 1,
      running: false,
      queue: [],
      timers: [],
      subscribers: [],
      drainPaused: false,
    };
  }

  /** A long conversation: half the count in user messages and half in
   * assistant replies, with the run rows between them. */
  private seedStress(messages: number) {
    const base = Date.now();
    const turns = Math.max(1, Math.ceil(messages / 2));
    const events: Array<{ kind: string; payload: unknown }> = [];
    for (let i = 0; i < turns; i += 1) {
      const at = base - (turns - i) * 30_000;
      events.push({
        kind: "user.message",
        payload: {
          text: `压测消息 ${i + 1}：检查长会话的滚动位置与离屏创建。`,
          requestId: `stress-${i + 1}`,
          delivery: "queue",
          timestamp: at,
        },
      });
      events.push({
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [{ type: "text", text: `第 ${i + 1} 条回复：列表只创建视口附近的行，历史不参与布局。` }],
          inputSeqs: [i * 3 + 1],
          stopReason: "end_turn",
          timestamp: at + 800,
        },
      });
      events.push({
        kind: "run.finished",
        payload: { turns: 1, tokensIn: 120, tokensOut: 40, stopReason: "done", durationMs: 800, provider: "s2api", model: "deepseek-v4.1-flash", timestamp: at + 900 },
      });
    }
    this.add("stress-1000", `${turns * 2} 条消息（压测）`, events);
  }

  /** Evidence only (`?fixture=1&headings=1`): a long-enough session whose tail
   * is a Markdown h1 (34px line box) plus a tall inline `<img height="120">`,
   * so the top veil's text bound (h1, 34px) and the documented media exemption
   * (a block image may exceed the line box; the viewport clips it, the veil
   * does not claim it) can both be measured. Repeated so the list is taller
   * than the viewport and can scroll. */
  private seedHeadings() {
    const base = Date.now();
    const events: Array<{ kind: string; payload: unknown }> = [];
    for (let i = 0; i < 12; i += 1) {
      const at = base - (12 - i) * 30_000;
      events.push({
        kind: "user.message",
        payload: { text: `标题行样例 ${i + 1}：确认顶边高度覆盖最大行盒。`, requestId: `heading-${i + 1}`, delivery: "queue", timestamp: at },
      });
      events.push({
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [
            {
              type: "text",
              text: `# 一级标题 ${i + 1}\n\n<img src="${this.imageURL}" height="120" alt="媒体样例 ${i + 1}" />\n\n正文一段，用来把一级标题推送进视口顶部。`,
            },
          ],
          inputSeqs: [i * 2 + 1],
          stopReason: "end_turn",
          timestamp: at + 800,
        },
      });
      events.push({
        kind: "run.finished",
        payload: { turns: 1, tokensIn: 60, tokensOut: 20, stopReason: "done", durationMs: 800, provider: "s2api", model: "deepseek-v4.1-flash", timestamp: at + 900 },
      });
    }
    this.add("headings", "标题行高度（压测）", events);
  }

  /** Evidence only (`?fixture=1&longTitles=1`): the session titles the live
   * service derives from a first message, cut at its 60-rune limit. Four rows
   * with a common「发布」token reproduce issue #178's search panel on real
   * data — long labels, not short fixture names. */
  private seedLongTitles() {
    const base = Date.now();
    const titles = [
      "协作实验·第 1 环（开发）。【任务】写一个函数 collatz_steps(n)：返回把 n 变成 1 需要多少步。",
      "你是「产品研发团队」的 captain（产品），成员包括：发布、设计与开发三位搭档，请协调本轮交付。",
      "角色：开发（产品研发团队）。任务：发布「鹈鹕骑自行车」单一 HTML 页面，并把成品写到工作区文件 pelican-bike.html。",
      "角色：设计（产品研发团队）。任务：为「鹈鹕骑自行车」单一 HTML 页面出发布视觉与造型规格。硬约束：不得引入外部依赖。",
    ];
    const atLimit = (text: string): string => {
      const flat = text.replace(/\s+/g, " ").trim();
      const runes = [...flat];
      return runes.length <= 60 ? flat : `${runes.slice(0, 59).join("")}…`;
    };
    titles.forEach((text, index) => {
      const title = atLimit(text);
      const at = base + index * 1_000;
      this.add(`demo-long-${index + 1}`, title, [
        { kind: "user.message", payload: { text: title, requestId: `long-title-${index + 1}`, delivery: "queue", timestamp: at } },
        {
          kind: "assistant.message",
          payload: {
            role: "assistant",
            content: [{ type: "text", text: "收到，我先拆成可执行的步骤。" }],
            inputSeqs: [1],
            stopReason: "end_turn",
            timestamp: at + 500,
          },
        },
      ]);
    });
  }

  private seed() {
    const base = Date.now();
    this.add("demo-chat", "发布准备周报", [
      { kind: "user.message", payload: { text: "帮我总结一下这周的发布准备情况。", requestId: "seed-chat-1", delivery: "queue", timestamp: base - 540_000 } },
      {
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [
            { type: "thinking", thinking: "先看发布清单，再确认验收与剩余项。" },
            {
              type: "text",
              text: "本周发布准备已基本就绪：\n\n1. 构建与签名流程已跑通，web 产物可同源托管；\n2. 端到端验收覆盖了会话、审批、工具卡与断线重连；\n3. 还差一项——发布说明需要补齐关键截图。\n\n建议今天完成截图与说明，明天进入发布窗口。",
            },
          ],
          inputSeqs: [1],
          stopReason: "end_turn",
          timestamp: base - 532_000,
        },
      },
      {
        kind: "run.finished",
        payload: { turns: 1, tokensIn: 1820, tokensOut: 364, stopReason: "done", durationMs: 6400, provider: "s2api", model: "deepseek-v4.1-flash", context: { tokens: 2184, messages: 4 }, timestamp: base - 531_000 },
      },
    ]);

    this.add("demo-tools", "并行工具检查", [
      { kind: "user.message", payload: { text: "检查 api、worker、web 三个服务的健康状态。", requestId: "seed-tools-1", delivery: "queue", timestamp: base - 1_500_000 } },
      {
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [
            { type: "thinking", thinking: "三个检查彼此独立，可以并行执行。" },
            { type: "toolCall", id: "call-api", name: "health.check", arguments: { service: "api", timeoutMs: 2000 } },
            { type: "toolCall", id: "call-worker", name: "health.check", arguments: { service: "worker", timeoutMs: 2000 } },
            { type: "toolCall", id: "call-web", name: "health.check", arguments: { service: "web", timeoutMs: 2000 } },
          ],
          inputSeqs: [1],
          stopReason: "tool_use",
          timestamp: base - 1_494_000,
        },
      },
      { kind: "tool.result", payload: { toolCallId: "call-api", toolName: "health.check", content: [{ type: "text", text: "status=ok version=0.1.0 p95=42ms" }], isError: false, durationMs: 320, timestamp: base - 1_492_000 } },
      { kind: "tool.result", payload: { toolCallId: "call-worker", toolName: "health.check", content: [{ type: "text", text: "status=ok queue=0 workers=3" }], isError: false, durationMs: 410, timestamp: base - 1_491_500 } },
      { kind: "tool.result", payload: { toolCallId: "call-web", toolName: "health.check", content: [{ type: "text", text: "status=degraded upstream=503 retry=2" }], isError: true, durationMs: 280, timestamp: base - 1_491_000 } },
      {
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [{ type: "text", text: "api 与 worker 正常；web 上游返回 503（已重试 2 次），建议先切到只读降级页。" }],
          inputSeqs: [1],
          stopReason: "end_turn",
          timestamp: base - 1_489_000,
        },
      },
      {
        kind: "run.finished",
        payload: { turns: 1, tokensIn: 2210, tokensOut: 268, stopReason: "done", durationMs: 5100, provider: "s2api", model: "deepseek-v4.1-flash", context: { tokens: 2478, messages: 8 }, timestamp: base - 1_488_000 },
      },
    ]);

    this.add("demo-mcp-app", "天气面板", [
      { kind: "user.message", payload: { text: "用天气面板看看上海今天的天气。", requestId: "seed-mcp-app-1", delivery: "queue", timestamp: base - 700_000 } },
      {
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [
            { type: "thinking", thinking: "天气工具带交互面板，先调用再让面板展示。" },
            {
              type: "toolCall",
              id: "call-mcp-app",
              name: "mcp",
              arguments: { action: "call", server: "weather", tool: "dashboard", arguments: { city: "上海" } },
            },
          ],
          inputSeqs: [1],
          stopReason: "tool_use",
          timestamp: base - 696_000,
        },
      },
      {
        kind: "tool.result",
        payload: {
          toolCallId: "call-mcp-app",
          toolName: "mcp",
          content: [{ type: "text", text: "上海 24°C 多云，湿度 62%" }],
          details: {
            server: "weather",
            tool: "dashboard",
            app: { appId: "mcpapp_0123456789abcdef", resourceUri: "ui://weather/dashboard", visibility: ["model", "app"] },
            structuredContent: { city: "上海", tempC: 24 },
          },
          isError: false,
          durationMs: 420,
          timestamp: base - 694_000,
        },
      },
      {
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [{ type: "text", text: "上海现在 24°C、多云，湿度 62%。面板里可以按小时看变化。" }],
          inputSeqs: [1],
          stopReason: "end_turn",
          timestamp: base - 692_000,
        },
      },
      {
        kind: "run.finished",
        payload: { turns: 1, tokensIn: 1640, tokensOut: 220, stopReason: "done", durationMs: 3800, provider: "s2api", model: "deepseek-v4.1-flash", context: { tokens: 1860, messages: 4 }, timestamp: base - 690_000 },
      },
    ]);

    this.add("demo-approval", "发布审批", [
      {
        kind: "user.message",
        payload: {
          text: "把 0.1.0 发布到生产环境，并附上截图。",
          requestId: "seed-approval-1",
          delivery: "queue",
          timestamp: base - 240_000,
          attachments: [
            { name: "demo-shot.png", mime: "image/png", size: 39037, url: this.imageURL },
            // The plugin fixture adds a PDF so the terminal's iframe
            // degradation (and per-attachment failure isolation) is
            // exercised without changing the product-shaped demo.
            ...(this.pluginFixtures
              ? [{ name: "发布说明.pdf", mime: "application/pdf", size: 128_000 }]
              : []),
          ],
        },
      },
      {
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [
            { type: "thinking", thinking: "发布是不可逆动作，需要人工确认窗口。" },
            { type: "text", text: "发布包已构建并签名，准备进入生产窗口。需要你确认发布时间。" },
            { type: "toolCall", id: "call-deploy", name: "deploy.prepare", arguments: { version: "0.1.0", channel: "production" } },
          ],
          inputSeqs: [1],
          stopReason: "tool_use",
          timestamp: base - 234_000,
        },
      },
      { kind: "tool.result", payload: { toolCallId: "call-deploy", toolName: "deploy.prepare", content: [{ type: "text", text: "artifact=keel-0.1.0.nshpkg sha256=9f3c…c21a" }], isError: false, durationMs: 2400, timestamp: base - 230_000 } },
      {
        kind: "decision",
        payload: {
          decisionId: "dec-release",
          question: "是否在 22:00–23:00 窗口发布 Keel 0.1.0？",
          options: [
            { optionId: "approve", label: "批准发布", description: "立即进入发布窗口，发布后自动跑冒烟" },
            { optionId: "hold", label: "暂缓", description: "保持当前版本，明天再评估" },
            { optionId: "notify", label: "先通知团队", description: "发送发布预告，收集意见后再决定" },
          ],
          recommendation: "approve",
          status: "open",
          timeoutAt: base + 120_000,
          timestamp: base - 229_000,
        },
      },
    ]);

    this.add("demo-approval-prompt", "审批输入", [
      {
        kind: "decision",
        payload: {
          decisionId: "dec-release-note",
          kind: "prompt",
          prompt: "发布前需要给值班团队的备注？",
          allowFreeText: true,
          options: [],
          status: "open",
          timeoutAt: base + 180_000,
          timestamp: base - 228_000,
        },
      },
    ]);

    this.add("demo-approval-no-text", "审批不可输入", [
      {
        kind: "decision",
        payload: {
          decisionId: "dec-no-free-text",
          kind: "approval.prompt",
          prompt: "此请求不允许自由文本回答。",
          allowFreeText: false,
          options: [],
          status: "open",
          timeoutAt: base + 180_000,
          timestamp: base - 226_000,
        },
      },
    ]);

    this.add("demo-guide", "会议纪要整理", [
      { kind: "user.message", payload: { text: "整理这周的会议纪要，按主题归档。", requestId: "seed-guide-1", delivery: "queue", timestamp: base - 900_000 } },
      {
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [
            { type: "thinking", thinking: "先读日历与录音，再按主题聚类。" },
            { type: "text", text: "好的，我先读取日历和录音文件，再把纪要按主题归档。" },
            { type: "toolCall", id: "call-calendar", name: "calendar.read", arguments: { range: "this-week" } },
            { type: "toolCall", id: "call-transcripts", name: "transcript.load", arguments: { source: "meeting-notes" } },
          ],
          inputSeqs: [1],
          stopReason: "tool_use",
          timestamp: base - 894_000,
        },
      },
      { kind: "tool.result", payload: { toolCallId: "call-calendar", toolName: "calendar.read", content: [{ type: "text", text: "events=7" }], isError: false, durationMs: 180, timestamp: base - 893_000 } },
      {
        kind: "user.message",
        payload: { text: "另外，把行动项按负责人分组。", requestId: "seed-guide-2", delivery: "guide", timestamp: base - 890_000 },
      },
    ]);

    this.add("demo-compact", "重构方案续传", [
      {
        kind: "compaction",
        payload: {
          summary: "此前 42 条消息已压缩：重构方案确定采用无状态投影；迁移分两步；主要风险是事件序号乱序与断线缺口。",
          manual: true,
          tokensBefore: 48000,
          timestamp: base - 2_000_000,
        },
      },
      { kind: "user.message", payload: { text: "继续上一轮的重构方案，先做第一步。", requestId: "seed-compact-1", delivery: "queue", timestamp: base - 1_990_000 } },
      {
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [
            { type: "thinking", thinking: "从压缩摘要恢复上下文，确认第一步是无状态投影。" },
            { type: "text", text: "从压缩摘要恢复：第一步实现无状态投影（事件 → Turn 视图），保持零 DOM、可单测；第二步再接渲染器。现在先落地第一步。" },
          ],
          inputSeqs: [2],
          stopReason: "end_turn",
          timestamp: base - 1_984_000,
        },
      },
      {
        kind: "run.finished",
        payload: { turns: 1, tokensIn: 980, tokensOut: 210, stopReason: "done", durationMs: 3200, provider: "s2api", model: "deepseek-v4.1-flash", context: { tokens: 1190, messages: 3 }, timestamp: base - 1_983_000 },
      },
    ]);

    this.add("demo-failed", "生成发布说明", [
      { kind: "user.message", payload: { text: "调用模型生成发布说明。", requestId: "seed-failed-1", delivery: "queue", timestamp: base - 3_600_000 } },
      {
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [],
          inputSeqs: [1],
          stopReason: "error",
          errorMessage: "upstream 429: rate limit exceeded (retry-after 30s)",
          timestamp: base - 3_594_000,
        },
      },
      {
        kind: "run.finished",
        payload: { turns: 1, tokensIn: 0, tokensOut: 0, stopReason: "failed", durationMs: 1200, provider: "s2api", model: "deepseek-v4.1-flash", timestamp: base - 3_593_000 },
      },
    ], "failed");

    // Two state samples the review asked for: a question that arrives while a
    // tool call is still unfinished (the tool row must not spin while the
    // conversation is parked on the answer), and a session whose newest turn is
    // a maintenance compaction with no input to re-ask (no retry button, no
    // empty assistant shell).
    this.add("demo-parked", "部署卡在确认", [
      { kind: "user.message", payload: { text: "把发布包推到预发环境，然后等我确认。", requestId: "seed-parked-1", delivery: "queue", timestamp: base - 620_000 } },
      {
        kind: "assistant.message",
        payload: {
          role: "assistant",
          content: [{ type: "toolCall", id: "call-parked", name: "deploy.prepare", arguments: { channel: "staging" } }],
          inputSeqs: [1],
          stopReason: "tool_use",
          timestamp: base - 614_000,
        },
      },
      {
        kind: "decision",
        payload: {
          decisionId: "dec-parked",
          question: "预发包已就绪：继续推生产，还是先回滚？",
          options: [
            { optionId: "continue", label: "继续推生产", description: "进入生产窗口并跑冒烟" },
            { optionId: "rollback", label: "先回滚", description: "撤掉预发包，明天再评估" },
          ],
          recommendation: "continue",
          status: "open",
          timeoutAt: base + 180_000,
          timestamp: base - 600_000,
        },
      },
    ], "running");

    this.add("demo-compact-only", "仅压缩记录", [
      {
        kind: "compaction",
        payload: {
          summary: "上一轮 68 条消息已压缩：只剩摘要，没有可重问的输入。",
          manual: true,
          tokensBefore: 61000,
          timestamp: base - 1_200_000,
        },
      },
    ]);

    this.add("demo-empty", "新会话", []);

    // The plugin-renderer sample (change keel-open-intelligent-plugin / #241
    // P3): one plugin-rendered tool inside an ordinary tool group, so the
    // conversation can prove a ready tool renderer opens its enclosing group
    // by default (#259) instead of hiding behind the group's collapse. Asked
    // for with `?plugins=1` / `host.params.plugins`, so the default sample and
    // every existing test's expectations stay unchanged.
    if (this.pluginFixtures) {
      this.add("demo-plugin-render", "插件渲染", [
        { kind: "user.message", payload: { text: "把本周发布次数渲染成一张统计卡。", requestId: "seed-plugin-render-1", delivery: "queue", timestamp: base - 260_000 } },
        {
          kind: "assistant.message",
          payload: {
            role: "assistant",
            content: [
              { type: "thinking", thinking: "这个工具返回组件描述，交给插件渲染器画卡片。" },
              {
                type: "toolCall",
                id: "call-oi-render",
                name: "open_intelligent_render",
                arguments: { component: "Stat" },
              },
            ],
            inputSeqs: [1],
            stopReason: "tool_use",
            timestamp: base - 256_000,
          },
        },
        {
          kind: "tool.result",
          payload: {
            toolCallId: "call-oi-render",
            toolName: "open_intelligent_render",
            content: [{ type: "text", text: "发布次数 128，较上周 +12%" }],
            details: {
              component: "Stat",
              props: {
                label: "发布次数",
                value: "128",
                delta: "+12%",
                detail: "较上周",
                trend: "up",
                icon: "activity",
              },
            },
            isError: false,
            durationMs: 260,
            timestamp: base - 254_000,
          },
        },
        {
          kind: "assistant.message",
          payload: {
            role: "assistant",
            content: [{ type: "text", text: "发布次数已渲染为统计卡。" }],
            inputSeqs: [1],
            stopReason: "end_turn",
            timestamp: base - 252_000,
          },
        },
        {
          kind: "run.finished",
          payload: { turns: 1, tokensIn: 980, tokensOut: 96, stopReason: "done", durationMs: 2200, provider: "s2api", model: "deepseek-v4.1-flash", context: { tokens: 1076, messages: 4 }, timestamp: base - 251_000 },
        },
      ]);
    }

    // The OAR sample (change keel-oar-renderer): one external session whose
    // turn carries three `oar.record` events and whose projection is a fake
    // runtime. Asked for with `?oar=1` / `host.params.oar`, so the default
    // sample (and every existing test's expectations) stays unchanged.
    if (this.oarFixtures) {
      this.add(FIXTURE_OAR_SESSION_ID, "Codex 外部运行", [
        {
          kind: "user.message",
          payload: {
            text: "让 Codex 看一眼构建发布脚本，确认包内容没有漏项。",
            requestId: "seed-oar-1",
            delivery: "queue",
            timestamp: base - 300_000,
          },
        },
        {
          kind: "assistant.message",
          payload: {
            role: "assistant",
            content: [
              { type: "thinking", thinking: "外部工具的记录不建任务卡；归属挂在发起它的卡上。" },
              {
                type: "text",
                text: "已把这次检查交给 Codex（外部运行时）。它的记录经 OAR 汇成下方这张运行卡，任务归属仍是发起它的那张卡。",
              },
            ],
            inputSeqs: [1],
            stopReason: "end_turn",
            timestamp: base - 296_000,
          },
        },
        ...demoOarEvents(),
        {
          kind: "run.finished",
          payload: {
            turns: 1,
            tokensIn: 0,
            tokensOut: 0,
            stopReason: "done",
            durationMs: 4200,
            metering: "external",
            timestamp: base - 290_000,
          },
        },
      ]);
    }

    // One session shared with 李娜 by 陈墨, so 「共享给我」 and 「由 陈墨 共享」
    // are a real row rather than a fabricated filter.
    const sharedSession = this.sessions.get("demo-chat");
    if (sharedSession) {
      sharedSession.meta.ownerAccountId = fixtureAccountId("chenmo");
      sharedSession.meta.ownerDisplayName = "陈墨";
      sharedSession.meta.sharedWithMe = true;
    }
  }

  private add(id: string, title: string, events: Array<{ kind: string; payload: unknown }>, runStatus = "done") {
    const peer = this.peer(id, title, runStatus);
    for (const event of events) {
      peer.events.push({ seq: peer.nextSeq++, kind: event.kind, payload: event.payload });
    }
    const last = peer.events[peer.events.length - 1];
    peer.meta.lastSeq = last?.seq ?? 0;
    // Seed createdAt from the earliest event timestamp instead of construction
    // wall-clock time (nowISO): same-millisecond seeds used to tie, so
    // newest-first group order depended on insertion/load order and could
    // promote an older session to latest (#318). Keep lastMessageAt as-is.
    const firstAt = peer.events
      .map((event) => (event.payload as { timestamp?: number } | undefined)?.timestamp)
      .filter((value): value is number => typeof value === "number" && Number.isFinite(value))
      .reduce((earliest, value) => Math.min(earliest, value), Infinity);
    if (Number.isFinite(firstAt)) peer.meta.createdAt = new Date(firstAt).toISOString();
    const lastMessage = [...peer.events]
      .reverse()
      .find((event) => event.kind !== "run.finished" && textPreview(event.payload));
    peer.meta.lastMessage = lastMessage ? textPreview(lastMessage.payload) : "";
    const lastAt = [...peer.events]
      .reverse()
      .map((event) => (event.payload as { timestamp?: number } | undefined)?.timestamp)
      .find((value): value is number => typeof value === "number" && Number.isFinite(value));
    peer.meta.lastMessageAt = lastAt ? new Date(lastAt).toISOString() : undefined;
    const lastIsRunFinished = last?.kind === "run.finished";
    peer.running = peer.events.length > 0 && !lastIsRunFinished && runStatus !== "failed";
    if (peer.running) peer.meta.runStatus = "running";
    this.sessions.set(id, peer);
  }

  private need(sessionId: string): Peer {
    const peer = this.sessions.get(sessionId);
    if (!peer) throw new Error(`未知会话 ${sessionId}`);
    return peer;
  }

  // ---- events -----------------------------------------------------------

  private append(peer: Peer, kind: string, payload: unknown): WireEvent {
    const event: WireEvent = { seq: peer.nextSeq++, kind, payload };
    peer.events.push(event);
    peer.meta.lastSeq = event.seq;
    const preview = textPreview(payload);
    if (preview) peer.meta.lastMessage = preview;
    peer.meta.lastMessageAt = nowISO();
    peer.meta.updatedAt = nowISO();
    this.deliver(peer, event);
    return event;
  }

  private deliver(peer: Peer, event: WireEvent) {
    for (const sub of peer.subscribers) {
      if (event.seq > sub.cursor) {
        sub.cursor = event.seq;
        sub.onEvent(event);
      }
    }
  }

  private flush(peer: Peer) {
    for (const sub of peer.subscribers) {
      for (const event of peer.events) {
        if (event.seq > sub.cursor) {
          sub.cursor = event.seq;
          sub.onEvent(event);
        }
      }
    }
  }

  private partial(peer: Peer, text: string, turnId?: string) {
    for (const sub of peer.subscribers) {
      if (sub.partials) sub.onPartial?.({ text, turnId });
    }
  }

  private stream(
    peer: Peer,
    opts: {
      after: number;
      partials?: boolean;
      onEvent: (event: WireEvent) => void;
      onPartial?: (p: { text: string; turnId?: string }) => void;
      onState: (s: ConnectionState["status"]) => void;
    },
  ): () => void {
    const sub: Subscriber = {
      cursor: opts.after,
      partials: !!opts.partials,
      onEvent: opts.onEvent,
      onPartial: opts.onPartial,
      onState: opts.onState,
    };
    peer.subscribers.push(sub);
    const open = setTimeout(() => {
      sub.onState("open");
      this.flush(peer);
    }, 20) as unknown as number;
    void open;
    return () => {
      peer.subscribers = peer.subscribers.filter((item) => item !== sub);
      sub.onState("closed");
    };
  }

  // ---- commands ---------------------------------------------------------

  private async send(
    peer: Peer,
    text: string,
    delivery: Delivery,
    requestId: string,
    attachments?: AttachmentRef[],
    selection?: ModelSelection,
  ) {
    const extras = {
      ...(attachments?.length ? { attachments } : {}),
      // The selection is the input's own fact (never written to the tenant
      // document), exactly as the server persists it.
      ...(selection ? { selection } : {}),
    };
    if (peer.running) {
      const seq = peer.nextSeq;
      const accepted: Delivery = delivery === "guide" ? "guide" : "queue";
      const event = this.append(peer, "user.message", {
        text,
        requestId,
        delivery: accepted,
        timestamp: Date.now(),
        ...extras,
      });
      peer.meta.runStatus = "running";
      if (accepted === "queue") {
        peer.queue.push({ seq: event.seq, requestId, text, delivery: accepted });
      } else {
        // A guide is consumed inside the running turn.
        this.schedule(peer, 1100, () => {
          if (!peer.running) return;
          this.append(peer, "assistant.message", {
            role: "assistant",
            content: [
              { type: "text", text: `已按引导调整：${text}` },
            ],
            inputSeqs: [seq],
            stopReason: "end_turn",
            timestamp: Date.now(),
          });
          this.finish(peer, "done");
        });
      }
      void seq;
      return;
    }
    const event = this.append(peer, "user.message", {
      text,
      requestId,
      delivery: "queue",
      timestamp: Date.now(),
      ...extras,
    });
    peer.meta.runStatus = "running";
    this.reply(peer, event.seq, text);
  }

  private async stop(peer: Peer) {
    if (!peer.running) return;
    this.clearTimers(peer);
    peer.drainPaused = true;
    peer.running = false;
    peer.meta.runStatus = "cancelled";
    const timer = setTimeout(() => {
      this.append(peer, "run.finished", {
        turns: 1,
        tokensIn: 0,
        tokensOut: 0,
        stopReason: "cancelled",
        durationMs: 800,
        timestamp: Date.now(),
      });
    }, 320) as unknown as number;
    peer.timers.push(timer);
  }

  private async answer(
    peer: Peer,
    decisionId: string,
    answer: string,
    text?: string,
    extra?: { questionId?: string; skip?: boolean },
  ) {
    if (extra?.questionId) {
      const current = [...peer.events]
        .reverse()
        .find((event) => {
          if (event.kind !== "decision") return false;
          const row = asRecord(event.payload);
          return String(row.decisionId ?? row.id ?? "") === decisionId;
        });
      const payload = current ? asRecord(current.payload) : {};
      const questions = Array.isArray(payload.questions) ? payload.questions : [];
      if (questions.length > 1) {
        const answers = { ...asRecord(payload.answers) } as Record<string, unknown>;
        if (answers[extra.questionId] !== undefined) return;
        const target = questions
          .map((item) => asRecord(item))
          .find((item) => String(item.questionId ?? "") === extra.questionId);
        if (!target) throw new KeelApiError(400, "unknown questionId");
        if (extra.skip && target.skipAllowed === false) {
          throw new KeelApiError(400, "skip is not allowed for this question");
        }
        answers[extra.questionId] = extra.skip
          ? {
              questionId: extra.questionId,
              skipped: true,
              at: new Date().toISOString(),
              answeredBy: fixtureCurrentAccountId,
            }
          : {
              questionId: extra.questionId,
              ...(answer ? { optionId: answer } : {}),
              ...(text ? { text } : {}),
              at: new Date().toISOString(),
              answeredBy: fixtureCurrentAccountId,
            };
        const remaining = Math.max(0, questions.length - Object.keys(answers).length);
        this.append(peer, "decision", {
          ...payload,
          decisionId,
          questions,
          answers,
          remaining,
          status: remaining === 0 ? "answered" : "open",
          timestamp: Date.now(),
        });
        return;
      }
    }
    const answeredAt = new Date().toISOString();
    this.append(peer, "decision", {
      decisionId,
      status: "answered",
      answeredAt,
      answer: extra?.skip
        ? { skipped: true, at: answeredAt, answeredBy: fixtureCurrentAccountId }
        : { ...(text ? { text } : { optionId: answer }), at: answeredAt, answeredBy: fixtureCurrentAccountId },
      timestamp: Date.now(),
    });
    // A command's approval question is answered by finishing the invocation —
    // never by injecting an assistant message. A replay of the same requestId
    // reads the stored terminal state and does not execute twice.
    const command = [...this.commandInvocations.values()].find(
      (invocation) => invocation.decisionId === decisionId,
    );
    if (command) {
      if (command.status !== "pending_decision") return;
      if (answer === "allow") {
        this.runFixtureCommand(peer, command);
      } else {
        command.status = "refused";
        command.result = {
          requestId: command.requestId,
          command: command.command,
          source: command.source,
          status: "refused",
          decisionId,
          errorCode: "decision_refused",
          error: "the destructive command was refused",
        };
        this.appendCommandInvoked(peer, command, "refused", {
          decisionId,
          errorCode: "decision_refused",
          error: "the destructive command was refused",
        });
      }
      return;
    }
    this.schedule(peer, 600, () => {
      this.append(peer, "assistant.message", {
        role: "assistant",
        content: [{ type: "text", text: answer === "hold" ? "已暂缓发布，当前版本保持不变。" : "已记录你的选择，我会继续执行并汇报结果。" }],
        stopReason: "end_turn",
        timestamp: Date.now(),
      });
      this.finish(peer, "done");
    });
  }

  // ---- scripted runs ----------------------------------------------------

  private reply(peer: Peer, inputSeq: number, prompt: string) {
    peer.running = true;
    peer.meta.runStatus = "running";
    peer.drainPaused = false;
    const withTools = /工具|检查|health|部署|发布/i.test(prompt);
    const thinking = "收到。先确认上下文，再给出可执行的下一步。";
    const toolA = `call-${peer.id}-${peer.nextSeq}-a`;
    const toolB = `call-${peer.id}-${peer.nextSeq}-b`;
    this.schedule(peer, 260, () => {
      this.append(peer, "assistant.message", {
        role: "assistant",
        content: [
          { type: "thinking", thinking },
          ...(withTools
            ? [
                { type: "toolCall", id: toolA, name: "context.read", arguments: { scope: "session" } },
                { type: "toolCall", id: toolB, name: "workspace.list", arguments: { path: "." } },
              ]
            : []),
        ],
        inputSeqs: [inputSeq],
        stopReason: withTools ? "tool_use" : "end_turn",
        timestamp: Date.now(),
      });
    });
    let start = 900;
    if (withTools) {
      this.schedule(peer, 420, () => {
        this.append(peer, "tool.result", {
          toolCallId: toolA,
          toolName: "context.read",
          content: [{ type: "text", text: "loaded 2 files" }],
          isError: false,
          durationMs: 160,
          timestamp: Date.now(),
        });
      });
      this.schedule(peer, 460, () => {
        this.append(peer, "tool.result", {
          toolCallId: toolB,
          toolName: "workspace.list",
          content: [{ type: "text", text: "src/  web/  docs/" }],
          isError: false,
          durationMs: 90,
          timestamp: Date.now(),
        });
      });
      start = 1200;
    }
    const full = withTools
      ? "已检查当前工作区：src/、web/、docs/ 均可读，没有阻塞项。\n\n下一步建议：\n1. 先跑一遍 web 构建；\n2. 再用真实服务验证审批与停止；\n3. 最后补发布说明。"
      : `已收到：「${prompt}」。这是开发态本地脚本传输的流式回复——\n\n- 会话、工具卡、审批与停止都可以操作；\n- 打开「partial」可以看 token 级增量；\n- 接入真实服务后，同一份界面直接消费 Harness API。`;
    const chunks = full.match(/.{1,12}/gs) ?? [full];
    chunks.forEach((_, index) => {
      this.schedule(peer, start + index * 70, () => {
        this.partial(peer, chunks.slice(0, index + 1).join(""), `live-${inputSeq}`);
      });
    });
    const end = start + chunks.length * 70 + 120;
    this.schedule(peer, end, () => {
      this.append(peer, "assistant.message", {
        role: "assistant",
        content: [{ type: "text", text: full }],
        inputSeqs: [inputSeq],
        stopReason: "end_turn",
        timestamp: Date.now(),
      });
      this.finish(peer, "done");
    });
  }

  private finish(peer: Peer, stopReason: string) {
    peer.running = false;
    peer.meta.runStatus = stopReason === "done" ? "done" : stopReason;
    this.append(peer, "run.finished", {
      turns: 1,
      tokensIn: 640,
      tokensOut: 180,
      stopReason,
      durationMs: 2400,
      provider: "s2api",
      model: "deepseek-v4.1-flash",
      timestamp: Date.now(),
    });
    if (peer.queue.length > 0 && !peer.drainPaused) {
      const next = peer.queue.shift()!;
      this.reply(peer, next.seq, next.text);
    }
  }

  private schedule(peer: Peer, ms: number, fn: () => void) {
    const timer = setTimeout(() => {
      peer.timers = peer.timers.filter((item) => item !== timer);
      try {
        fn();
      } catch (error) {
        console.warn("fixture script failed", error);
      }
    }, ms) as unknown as number;
    peer.timers.push(timer);
  }

  private clearTimers(peer: Peer) {
    for (const timer of peer.timers) clearTimeout(timer);
    peer.timers = [];
  }
}
