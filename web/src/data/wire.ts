// Wire payload helpers: the event log stores payloads as JSON objects
// (`GET /v1/sessions/{id}/events`) or JSON strings (SSE `data:` lines).
// These helpers read the shapes `internal/agentcore` writes without trusting
// optional fields, so a partial/older payload never breaks projection.
import { locale } from "nsh";
import { t } from "nsh/i18n";
import type { AttachmentRef, Delivery, ModelSelection, RunSummary, ToolCallView, WireEvent } from "./contract";

export interface ContentBlock {
  type?: string;
  text?: string;
  thinking?: string;
  id?: string;
  name?: string;
  arguments?: unknown;
  data?: string;
  mimeType?: string;
  /** `text` block inline web citations (`TextCitation`). Display fields only:
   * `url`/`title`/`citedText`/`type` (+ optional character indexes). */
  citations?: Array<{ type?: string; url?: string; title?: string; citedText?: string; startIndex?: number; endIndex?: number }>;
  /** Durable `webSearch` block (`internal/agentcore.WebSearchContent`):
   * provider-native search activity with display fields only — `replay` and
   * `encryptedContent` are replay data, never rendered. */
  provider?: string;
  queries?: string[];
  results?: Array<{ url?: string; title?: string; pageAge?: string; content?: string }>;
  error?: unknown;
  /** Replay payloads, carried by the wire and never displayed. */
  replay?: unknown[];
}

export interface UserPayload {
  text?: string;
  requestId?: string;
  delivery?: Delivery;
  attachments?: AttachmentRef[];
  content?: ContentBlock[];
  timestamp?: number;
}

export interface AssistantPayload {
  content?: ContentBlock[];
  inputSeqs?: number[];
  stopReason?: string;
  errorMessage?: string;
  usage?: { inputTokens?: number; outputTokens?: number };
  timestamp?: number;
}

export interface ToolResultPayload {
  toolCallId?: string;
  toolName?: string;
  content?: ContentBlock[];
  details?: unknown;
  isError?: boolean;
  durationMs?: number;
  timestamp?: number;
}

export interface RunFinishedPayload {
  turns?: number;
  tokensIn?: number;
  tokensOut?: number;
  tokens?: { input?: number; output?: number; total?: number };
  stopReason?: string;
  durationMs?: number;
  toolTimings?: unknown;
  /** The resolved execution identity of the attempt (the server records
   * `providerId` + `modelId` since the provider-config change). */
  provider?: string;
  model?: string;
}

export interface DecisionPayload {
  decisionId?: string;
  id?: string;
  question?: string;
  prompt?: string;
  title?: string;
  options?: Array<{ optionId?: string; id?: string; label?: string; title?: string; description?: string }>;
  recommendation?: string;
  status?: string;
  answer?: string;
  timeoutAt?: number | string;
  timestamp?: number;
}

/** A payload, whether the transport gave an object or a JSON string. */
export function payloadOf(event: WireEvent): Record<string, unknown> {
  const raw = event.payload;
  if (typeof raw === "string") {
    try {
      return JSON.parse(raw) as Record<string, unknown>;
    } catch {
      return { text: raw };
    }
  }
  if (raw && typeof raw === "object") return raw as Record<string, unknown>;
  return {};
}

export function asNumber(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

export function asString(value: unknown): string | undefined {
  return typeof value === "string" ? value : undefined;
}

/** A payload timestamp in milliseconds (agentcore writes ms; tolerate s). */
export function timestampOf(payload: Record<string, unknown>, fallback: number): number {
  const raw = asNumber(payload.timestamp);
  if (raw === undefined) return fallback;
  return raw < 1e12 ? raw * 1000 : raw;
}

/** An epoch-ms instant from a deadline-shaped wire value. The durable server
 * API writes RFC3339 (`harnessext.Decision.Deadline`); a fixture or an older
 * transport may write epoch seconds or milliseconds. A numeric string is
 * treated as an epoch, not as a date Date.parse could misread. */
export function instantOf(value: unknown): number | undefined {
  if (typeof value === "number" && Number.isFinite(value)) return value < 1e12 ? value * 1000 : value;
  if (typeof value !== "string") return undefined;
  const text = value.trim();
  if (!text) return undefined;
  const numeric = Number(text);
  if (Number.isFinite(numeric)) return numeric < 1e12 ? numeric * 1000 : numeric;
  const parsed = Date.parse(text);
  return Number.isFinite(parsed) ? parsed : undefined;
}

export function contentOf(payload: Record<string, unknown>): ContentBlock[] {
  const content = payload.content;
  return Array.isArray(content) ? (content as ContentBlock[]) : [];
}

export function textOf(content: ContentBlock[] | undefined): string {
  if (!content) return "";
  return content
    .filter((block) => block.type === "text" && typeof block.text === "string")
    .map((block) => block.text as string)
    .join("");
}

export function thinkingOf(content: ContentBlock[] | undefined): string {
  if (!content) return "";
  return content
    .filter((block) => block.type === "thinking" && typeof block.thinking === "string")
    .map((block) => block.thinking as string)
    .join("");
}

export function toolCallsOf(content: ContentBlock[] | undefined, at: number): ToolCallView[] {
  if (!content) return [];
  return content
    .filter((block) => block.type === "toolCall")
    .map((block, index) => ({
      toolCallId: block.id ?? `tool-${at}-${index}`,
      name: block.name ?? "tool",
      args: block.arguments,
      startedAt: at,
    }));
}

export function imagesOf(content: ContentBlock[] | undefined): AttachmentRef[] {
  if (!content) return [];
  return content
    .filter((block) => block.type === "image" && typeof block.data === "string")
    .map((block, index) => ({
      name: `image-${index + 1}.${(block.mimeType ?? "image/png").split("/").pop() ?? "png"}`,
      mime: block.mimeType ?? "image/png",
      url: `data:${block.mimeType ?? "image/png"};base64,${block.data}`,
    }));
}

/** The attachments of a user message: an explicit `attachments` array and/or
 * image content blocks (the kernel's transcript form). */
export function attachmentsOf(payload: Record<string, unknown>): AttachmentRef[] {
  const explicit = Array.isArray(payload.attachments) ? (payload.attachments as AttachmentRef[]) : [];
  const images = imagesOf(contentOf(payload));
  return [...explicit, ...images].filter((item) => item && typeof item.name === "string");
}

export function inputSeqsOf(payload: Record<string, unknown>): number[] {
  const seqs = payload.inputSeqs;
  return Array.isArray(seqs) ? seqs.filter((n): n is number => typeof n === "number") : [];
}

export function summaryOf(payload: Record<string, unknown>): RunSummary {
  const tokens = (payload.tokens ?? {}) as Record<string, unknown>;
  const usage = (payload.usage ?? {}) as Record<string, unknown>;
  return {
    turns: asNumber(payload.turns) ?? 1,
    tokensIn:
      asNumber(payload.tokensIn) ??
      asNumber(tokens.input) ??
      asNumber(usage.inputTokens) ??
      0,
    tokensOut:
      asNumber(payload.tokensOut) ??
      asNumber(tokens.output) ??
      asNumber(usage.outputTokens) ??
      0,
    stopReason: asString(payload.stopReason) ?? "done",
    durationMs: asNumber(payload.durationMs) ?? 0,
  };
}

/** A tool result's display text: its content blocks, else its details. */
export function toolResultText(payload: Record<string, unknown>): string {
  const text = textOf(contentOf(payload));
  if (text) return text;
  if (payload.details !== undefined) {
    try {
      return typeof payload.details === "string" ? payload.details : JSON.stringify(payload.details, null, 2);
    } catch {
      return String(payload.details);
    }
  }
  return "";
}

/** A short one-line preview of a value (arguments, results). */
/** A one-line text preview without the Markdown syntax a rich composer sends
 * (`**bold**`, `# heading`, `- item`, `` `code` ``, `[text](url)`). The message
 * itself keeps its formatting; list previews are labels, not documents. */
export function plainPreview(text: string | undefined): string {
  const stripped = (text ?? "")
    .replace(/^#{1,6}\s+/gm, "")
    .replace(/^[-*+]\s+/gm, "")
    .replace(/\*\*([^*]+)\*\*/g, "$1")
    .replace(/__([^_]+)__/g, "$1")
    .replace(/\*([^*]+)\*/g, "$1")
    .replace(/`([^`]+)`/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
    .replace(/\s+/g, " ")
    .trim();
  return stripped;
}

export function preview(value: unknown, max = 120): string {
  if (value === undefined || value === null) return "";
  let text: string;
  if (typeof value === "string") text = value;
  else {
    try {
      text = JSON.stringify(value);
    } catch {
      text = String(value);
    }
  }
  text = text.replace(/\s+/g, " ").trim();
  return text.length > max ? `${text.slice(0, max - 1)}…` : text;
}

export function formatDuration(ms: number | undefined): string {
  if (!ms || ms < 0) return "";
  if (ms < 1000) return `${Math.round(ms)}ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)}s`;
  const minutes = Math.floor(ms / 60_000);
  const seconds = Math.round((ms % 60_000) / 1000);
  return `${minutes}m ${seconds}s`;
}

export function formatTokens(n: number): string {
  if (n < 1000) return String(n);
  if (n < 1_000_000) return `${(n / 1000).toFixed(n < 10_000 ? 1 : 0)}k`;
  return `${(n / 1_000_000).toFixed(1)}M`;
}

/** One stamp format per recency: "刚刚 / N 分钟前" for the last hour, an
 * absolute date-time for anything older. Never a bare clock time, and never a
 * 1970 stamp: a missing/epoch timestamp (0 or before 2000-01-01) is empty.
 * The words follow the interface language; the month name comes from the
 * locale's own short form so "11月" and "Nov" both stay one token. */
export const EARLIEST_PLAUSIBLE_MS = Date.UTC(2000, 0, 1);

export function formatTime(value: string | number | undefined, now = Date.now()): string {
  if (value === undefined || value === "") return "";
  const ms = typeof value === "number" ? value : Date.parse(value);
  if (!Number.isFinite(ms) || ms <= 0 || ms < EARLIEST_PLAUSIBLE_MS) return "";
  const diff = now - ms;
  if (diff >= 0 && diff < 60_000) return t("time.justNow");
  if (diff >= 0 && diff < 3_600_000) return t("time.minutesAgo", { count: Math.floor(diff / 60_000) });
  const date = new Date(ms);
  const hh = String(date.getHours()).padStart(2, "0");
  const mm = String(date.getMinutes()).padStart(2, "0");
  const time = `${hh}:${mm}`;
  const month = new Intl.DateTimeFormat(locale(), { month: "short" }).format(date);
  const day = date.getDate();
  return date.getFullYear() === new Date(now).getFullYear()
    ? t("time.monthDay", { month, day, time })
    : t("time.monthDayYear", { month, day, year: date.getFullYear(), time });
}

/** The unified reasoning vocabulary (modelcfg's ascending set), in the words
 * the pickers show. An unknown level is shown as it came. */
export const reasoningLevelLabels: Record<string, string> = {
  off: "关",
  minimal: "极简",
  low: "低",
  medium: "中",
  high: "高",
  xhigh: "极高",
  max: "最大",
};

export function reasoningLabel(level: string | undefined): string {
  if (!level) return "";
  switch (level) {
    case "off":
      return t("reasoning.off");
    case "minimal":
      return t("reasoning.minimal");
    case "low":
      return t("reasoning.low");
    case "medium":
      return t("reasoning.medium");
    case "high":
      return t("reasoning.high");
    case "xhigh":
      return t("reasoning.xhigh");
    case "max":
      return t("reasoning.max");
    default:
      return reasoningLevelLabels[level] ?? level;
  }
}

/** `s2api/deepseek-v4.1-flash · 高` — the wire identity. Screens show it as a
 * detail (a tooltip, a dialog's mono line), never as the primary label: that
 * is `selectionDisplay`. */
export function selectionLabel(selection: ModelSelection | null | undefined): string {
  if (!selection) return "";
  const id = `${selection.providerId ? `${selection.providerId}/` : ""}${selection.modelId}`;
  return selection.reasoningLevel ? `${id} · ${reasoningLabel(selection.reasoningLevel)}` : id;
}

/** Brand spellings a plain capitalisation would miss. A model id is a slug;
 * these are the words inside it that are not written like a word. */
const NAME_WORDS: Record<string, string> = {
  ai: "AI",
  api: "API",
  deepseek: "DeepSeek",
  glm: "GLM",
  gpt: "GPT",
  llm: "LLM",
  ocr: "OCR",
  qwen: "Qwen",
  stt: "STT",
  tts: "TTS",
  vl: "VL",
  vlm: "VLM",
};

/** A human short name derived from an id — `deepseek-v4.1-flash` reads as
 * "DeepSeek V4.1 Flash", `claude-sonnet-5` as "Claude Sonnet 5". The id stays
 * the identity; this is only what the reader sees. */
export function displayNameOf(id: string | undefined): string {
  if (!id) return "";
  return id
    .split(/[-_/\s]+/)
    .filter((part) => part.length > 0)
    .map((part) => {
      const known = NAME_WORDS[part.toLowerCase()];
      if (known) return known;
      if (/^\d/.test(part)) return part;
      if (/^v\d/i.test(part)) return `V${part.slice(1)}`;
      if (part.length <= 3 && part === part.toUpperCase()) return part;
      return part.charAt(0).toUpperCase() + part.slice(1);
    })
    .join(" ");
}

/** A provider's readable name: the declared `name` wins, else the id derived. */
export function providerDisplayName(provider: { providerId?: string; name?: string }): string {
  const name = provider.name?.trim();
  return name && name.length > 0 ? name : displayNameOf(provider.providerId);
}

/** `DeepSeek V4.1 Flash · 高` — what a selection reads as on screen. */
export function selectionDisplay(selection: ModelSelection | null | undefined): string {
  if (!selection) return "";
  const name = displayNameOf(selection.modelId);
  return selection.reasoningLevel ? `${name} · ${reasoningLabel(selection.reasoningLevel)}` : name;
}

/** A plugin's lifecycle in the reader's words. The vocabulary is the server's
 * (`harnessext.LifecycleState`, persisted by internal/store) — installed|
 * enabled|disabled|failed|invalid|uninstalled; a token this build does not
 * know keeps its raw text and is never mapped onto a made-up state. */
export const pluginStateLabels: Record<string, string> = {
  enabled: "plugin.state.enabled",
  installed: "plugin.state.installed",
  disabled: "plugin.state.disabled",
  failed: "plugin.state.failed",
  invalid: "plugin.state.invalid",
  uninstalled: "plugin.state.uninstalled",
  unknown: "plugin.state.unknown",
};

export function pluginStateLabel(state: string | undefined): string {
  if (!state) return t("plugin.state.unknown");
  const key = pluginStateLabels[state];
  return key ? t(key as Parameters<typeof t>[0]) : state;
}

/** The first model identity of a `/v1/models` row. */
export const modelKey = (model: { providerId?: string; modelId?: string }): string =>
  `${model.providerId ?? ""}/${model.modelId ?? ""}`;

/** A human capability line: context window, image input, tool calling. */
export function modelFacts(model: {
  properties?: {
    contextWindow?: number;
    inputFormat?: { image?: boolean; video?: boolean; audio?: boolean; pdf?: boolean };
    supportsToolCall?: boolean;
  };
  options?: { reasoningLevel?: { values?: string[] } };
  baseline?: boolean;
}): string {
  const facts: string[] = [];
  const window = model.properties?.contextWindow;
  if (typeof window === "number" && window > 0) {
    const tokens = window >= 1000 ? `${Math.round(window / 1000)}K` : `${window}`;
    facts.push(t("model.facts.context", { tokens }));
  }
  const input = model.properties?.inputFormat;
  const media = [
    input?.image ? t("model.facts.media.image") : "",
    input?.video ? t("model.facts.media.video") : "",
    input?.audio ? t("model.facts.media.audio") : "",
    input?.pdf ? "PDF" : "",
  ].filter(Boolean);
  facts.push(media.length ? t("model.facts.input", { formats: media.join("/") }) : t("model.facts.textOnly"));
  if (model.properties?.supportsToolCall) facts.push(t("model.facts.tools"));
  const levels = model.options?.reasoningLevel?.values ?? [];
  if (levels.length) {
    facts.push(t("model.facts.reasoning", { levels: levels.map((value) => reasoningLabel(value) || value).join("/") }));
  }
  if (model.baseline) facts.push(t("model.facts.baseline"));
  return facts.join(" · ");
}
