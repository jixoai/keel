// Wire-payload parsing for keel events.
//
// The durable event log stores opaque JSON payloads per kind:
//
//   user.message      { text, requestId, delivery?, origin?, turnId?, timestamp? }
//   assistant.message AssistantMessage (pi shape: role/content/usage/stopReason)
//                     plus keel extensions: inputSeqs, turnId, origin
//   tool.result       ToolResultMessage (toolCallId/toolName/content/details/
//                     isError/durationMs/timestamp)
//   compaction        { summary, status?/phase?, tokensBefore?, operationId?,
//                       manual?, timestamp? }
//   run.started       { turnId?, runId?, origin? }
//   run.finished      { turns, tokensIn|tokensOut|tokens|usage, toolTimings,
//                       context, model, provider, durationMs, stopReason }
//   decision          { decisionId, question, options, recommendation?,
//                       status, answer?, timeoutAt?, questions?, answers?,
//                       remaining?, skipAllowed? }
//   command.invoked   { requestId, command, source, status, actor?, decisionId?,
//                       argsHash, argsBytes, durationMs, data?, errorCode?,
//                       error? }
//   goal.*            { status/phase, target?, ... }
//   external.event    opaque backend fact (compat log)
//
// Parsing here is deliberately tolerant: unknown fields are ignored and every
// parser accepts the common alternates (text/content, thinking/reasoning,
// toolCallId/id, ...) so the projection never throws on an additive server
// change. All schema decisions are pinned in docs/CHAT-SURFACE.md.

import type {
  DecisionAnswerView,
  DecisionOptionView,
  DecisionQuestionView,
  Delivery,
  TextCitationView,
  TurnOrigin,
  WebSearchResultView,
  WebSearchView,
  WireEvent,
} from "./types";

export const TURN_ORIGINS: readonly TurnOrigin[] = [
  "user_prompt",
  "queue_drain",
  "turn_steer",
  "goal_continuation",
  "manual_compact",
];

const ORIGIN_SET = new Set<string>(TURN_ORIGINS);

export function asRecord(value: unknown): Record<string, unknown> {
  if (value && typeof value === "object" && !Array.isArray(value)) {
    return value as Record<string, unknown>;
  }
  if (typeof value === "string") {
    try {
      const parsed: unknown = JSON.parse(value);
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
        return parsed as Record<string, unknown>;
      }
    } catch {
      // Not JSON: an opaque payload. Callers fall back to string handling.
    }
  }
  return {};
}

export function asArray(value: unknown): unknown[] {
  return Array.isArray(value) ? value : [];
}

export function str(value: unknown): string | undefined {
  return typeof value === "string" ? value : undefined;
}

export function num(value: unknown): number | undefined {
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string" && value.trim() !== "" && Number.isFinite(Number(value))) {
    return Number(value);
  }
  return undefined;
}

export function bool(value: unknown): boolean | undefined {
  return typeof value === "boolean" ? value : undefined;
}

/** The earliest instant a real epoch-millisecond event timestamp can point at
 * (2000-01-01 UTC). `0` (an unstamped payload), negatives and second-precision
 * values are not times this timeline may claim: a missing timestamp must stay
 * absent so the renderer falls back to a local clock, never render 1970 as
 * an elapsed span. */
export const EARLIEST_PLAUSIBLE_MS = Date.UTC(2000, 0, 1);

/** A payload timestamp as epoch milliseconds, or undefined when it cannot be
 * a real commit time (missing, 0, negative, or second-precision). */
export function plausibleTimestamp(value: unknown): number | undefined {
  const ts = num(value);
  if (ts === undefined || ts < EARLIEST_PLAUSIBLE_MS) return undefined;
  return ts;
}

export function parseOrigin(value: unknown): TurnOrigin | undefined {
  return typeof value === "string" && ORIGIN_SET.has(value) ? (value as TurnOrigin) : undefined;
}

export function parseDelivery(value: unknown): Delivery | undefined {
  return value === "guide" || value === "queue" ? value : undefined;
}

/** Joins the text blocks of a pi content list (or a plain string). */
export function contentText(value: unknown): string {
  if (typeof value === "string") return value;
  const blocks = asArray(value);
  const parts: string[] = [];
  for (const block of blocks) {
    const rec = asRecord(block);
    const type = str(rec.type);
    if (type === "text" || type === undefined) {
      const text = str(rec.text);
      if (text !== undefined) parts.push(text);
    }
  }
  return parts.join("\n\n");
}

/** Joins the thinking blocks of a pi content list. */
export function contentThinking(value: unknown): string {
  const blocks = asArray(value);
  const parts: string[] = [];
  for (const block of blocks) {
    const rec = asRecord(block);
    const type = str(rec.type);
    if (type === "thinking" || type === "reasoning") {
      const text = str(rec.thinking) ?? str(rec.text) ?? str(rec.reasoning);
      if (text !== undefined) parts.push(text);
    }
  }
  return parts.join("\n\n");
}

export interface ParsedUserMessage {
  text: string;
  requestId?: string;
  delivery: Delivery;
  origin?: TurnOrigin;
  turnId?: string;
  timestamp?: number;
}

export function parseUserMessage(payload: unknown): ParsedUserMessage {
  const p = asRecord(payload);
  const text = str(p.text) ?? contentText(p.content);
  const delivery = parseDelivery(p.delivery) ?? "queue";
  return {
    text,
    requestId: str(p.requestId) ?? str(p.clientId),
    delivery,
    origin: parseOrigin(p.origin),
    turnId: str(p.turnId),
    timestamp: plausibleTimestamp(p.timestamp) ?? plausibleTimestamp(p.createdAt),
  };
}

/**
 * A committed session turn boundary: a non-guide `user.message` (jixoai/keel#687
 * review). Guide inputs merge into the running turn and open no turn segment,
 * so the server's `LoadTurnBoundaries`/`CountTurnBoundaries` and the chat
 * surface count the same boundary set.
 */
export function isTurnBoundaryEvent(event: WireEvent): boolean {
  if (event.kind !== "user.message") return false;
  return parseUserMessage(event.payload).delivery !== "guide";
}

export interface ParsedToolCall {
  toolCallId: string;
  name: string;
  args?: unknown;
}

export interface ParsedAssistantMessage {
  /** All text blocks joined with a blank line. */
  text: string;
  /** Text blocks in order (AG-UI emits one message per block). */
  textBlocks: string[];
  thinking: string;
  thinkingBlocks: string[];
  toolCalls: ParsedToolCall[];
  /** Provider-native web searches carried by `webSearch` content blocks (or
   * the flat `webSearch`/`webSearches` convenience shapes). Additive optional:
   * absent when the message carries none, so a turn without search keeps its
   * previous shape byte for byte. `replay` is never parsed into the view. */
  webSearches?: WebSearchView[];
  /** Inline web citations attached to the message's `text` blocks. Additive
   * optional: absent when none. */
  citations?: TextCitationView[];
  inputSeqs: number[];
  turnId?: string;
  origin?: TurnOrigin;
  stopReason?: string;
  errorMessage?: string;
  timestamp?: number;
  tokensIn?: number;
  tokensOut?: number;
  /** The answer's own context size: input + output + cache read + cache write.
   * Absent for an error/aborted answer or when the provider reported no usage
   * (mirrors internal/compaction/tokens.go calculateContextTokens / usageApplies).
   * Never defaulted to zero. */
  contextTokens?: number;
}

function toolCallFromBlock(rec: Record<string, unknown>): ParsedToolCall | undefined {
  const toolCallId = str(rec.id) ?? str(rec.toolCallId) ?? str(rec.tool_call_id);
  const name = str(rec.name) ?? str(rec.toolName) ?? str(rec.tool_name);
  if (!toolCallId || !name) return undefined;
  const args = rec.arguments ?? rec.args ?? rec.input ?? rec.parameters;
  return { toolCallId, name, args };
}

/** A web citation as one `TextCitation` (`internal/agentcore/content.go`).
 * Malformed entries (no url) are skipped, never thrown. The provider's
 * `encryptedIndex` replay token is not a display fact and is dropped. */
function textCitationOf(value: unknown): TextCitationView | undefined {
  const rec = asRecord(value);
  const url = str(rec.url)?.trim();
  if (!url) return undefined;
  const type = str(rec.type);
  const title = str(rec.title);
  const citedText = str(rec.citedText) ?? str(rec.cited_text);
  const startIndex = num(rec.startIndex) ?? num(rec.start_index);
  const endIndex = num(rec.endIndex) ?? num(rec.end_index);
  return {
    ...(type ? { type } : {}),
    url,
    ...(title ? { title } : {}),
    ...(citedText ? { citedText } : {}),
    ...(startIndex !== undefined ? { startIndex } : {}),
    ...(endIndex !== undefined ? { endIndex } : {}),
  };
}

function parseTextCitations(value: unknown): TextCitationView[] {
  const citations: TextCitationView[] = [];
  for (const raw of asArray(value)) {
    const citation = textCitationOf(raw);
    if (citation) citations.push(citation);
  }
  return citations;
}

/** One result of a `webSearch` block (`WebSearchResult`). Requires a url;
 * `encryptedContent` is replay data and never enters the view. */
function webSearchResultOf(value: unknown): WebSearchResultView | undefined {
  const rec = asRecord(value);
  const url = str(rec.url)?.trim();
  if (!url) return undefined;
  const title = str(rec.title)?.trim();
  const pageAge = (str(rec.pageAge) ?? str(rec.page_age))?.trim();
  const content = str(rec.content)?.trim();
  return {
    url,
    ...(title ? { title } : {}),
    ...(pageAge ? { pageAge } : {}),
    ...(content ? { content } : {}),
  };
}

/** Error strings arrive as a code (`max_uses_exceeded`); tolerate an object
 * shape carrying a message/code for future providers. */
function webSearchErrorOf(value: unknown): string | undefined {
  const text = str(value)?.trim();
  if (text) return text;
  if (value && typeof value === "object" && !Array.isArray(value)) {
    const rec = value as Record<string, unknown>;
    const nested = str(rec.message) ?? str(rec.code) ?? str(rec.errorCode) ?? str(rec.error_code);
    return nested?.trim() || undefined;
  }
  return undefined;
}

/** A durable `webSearch` block (or its flat shape): provider, queries, display
 * results and error. A block with nothing displayable (no query, result or
 * error) is dropped; `replay` is never read. */
function webSearchOf(value: unknown): WebSearchView | undefined {
  const rec = asRecord(value);
  const queries: string[] = [];
  for (const raw of asArray(rec.queries)) {
    const query = str(raw)?.trim();
    if (query) queries.push(query);
  }
  const singleQuery = str(rec.query)?.trim();
  if (queries.length === 0 && singleQuery) queries.push(singleQuery);
  const results: WebSearchResultView[] = [];
  for (const raw of asArray(rec.results)) {
    const result = webSearchResultOf(raw);
    if (result) results.push(result);
  }
  const provider = str(rec.provider)?.trim();
  const error = webSearchErrorOf(rec.error);
  if (queries.length === 0 && results.length === 0 && error === undefined) return undefined;
  return {
    ...(provider ? { provider } : {}),
    queries,
    results,
    ...(error ? { error } : {}),
  };
}

const WEB_SEARCH_BLOCK_TYPES = new Set(["webSearch", "web_search", "web-search"]);

export function parseAssistantMessage(payload: unknown): ParsedAssistantMessage {
  const p = asRecord(payload);
  const content = p.content;

  const textBlocks: string[] = [];
  const thinkingBlocks: string[] = [];
  const toolCalls: ParsedToolCall[] = [];
  const webSearches: WebSearchView[] = [];
  const citations: TextCitationView[] = [];

  if (typeof content === "string") {
    textBlocks.push(content);
  } else {
    for (const block of asArray(content)) {
      const rec = asRecord(block);
      const type = str(rec.type);
      if (type === "text") {
        const text = str(rec.text);
        if (text !== undefined && text !== "") textBlocks.push(text);
        for (const citation of parseTextCitations(rec.citations)) citations.push(citation);
      } else if (type === "thinking" || type === "reasoning") {
        const thinking = str(rec.thinking) ?? str(rec.text) ?? str(rec.reasoning);
        if (thinking !== undefined && thinking !== "") thinkingBlocks.push(thinking);
      } else if (type === "toolCall" || type === "tool_use" || type === "tool_call") {
        const call = toolCallFromBlock(rec);
        if (call) toolCalls.push(call);
      } else if (type !== undefined && WEB_SEARCH_BLOCK_TYPES.has(type)) {
        const search = webSearchOf(rec);
        if (search) webSearches.push(search);
      }
    }
  }

  // Flat alternates (agent-api convenience shape / external backends).
  const flatText = str(p.text);
  if (flatText !== undefined && textBlocks.length === 0) textBlocks.push(flatText);
  const flatThinking = str(p.thinking) ?? str(p.reasoning);
  if (flatThinking !== undefined && thinkingBlocks.length === 0) thinkingBlocks.push(flatThinking);
  for (const raw of asArray(p.toolCalls)) {
    const call = toolCallFromBlock(asRecord(raw));
    if (call && !toolCalls.some((c) => c.toolCallId === call.toolCallId)) toolCalls.push(call);
  }
  for (const citation of parseTextCitations(p.citations)) citations.push(citation);
  const flatSearch = p.webSearch;
  if (flatSearch && typeof flatSearch === "object" && !Array.isArray(flatSearch)) {
    const search = webSearchOf(flatSearch);
    if (search) webSearches.push(search);
  }
  for (const raw of asArray(p.webSearches)) {
    const search = webSearchOf(raw);
    if (search) webSearches.push(search);
  }

  const inputSeqs: number[] = [];
  for (const raw of asArray(p.inputSeqs)) {
    const seq = num(raw);
    if (seq !== undefined) inputSeqs.push(seq);
  }
  inputSeqs.sort((a, b) => a - b);

  const usage = asRecord(p.usage);
  const tokensIn = num(usage.inputTokens) ?? num(usage.input) ?? num(p.tokensIn);
  const tokensOut = num(usage.outputTokens) ?? num(usage.output) ?? num(p.tokensOut);
  const stopReason = str(p.stopReason) ?? str(p.stop_reason);
  // The answer's own context size follows the backend's calculateContextTokens:
  // input + output + cache read + cache write, only for a completed answer
  // (an error/aborted answer and a zero-token block are not usable usage).
  const cacheRead = num(usage.cacheReadTokens) ?? num(usage.cacheRead) ?? num(p.cacheReadTokens);
  const cacheWrite = num(usage.cacheWriteTokens) ?? num(usage.cacheWrite) ?? num(p.cacheWriteTokens);
  const contextSum = (tokensIn ?? 0) + (tokensOut ?? 0) + (cacheRead ?? 0) + (cacheWrite ?? 0);
  const usableAnswer = stopReason !== "error" && stopReason !== "aborted";
  const contextTokens = usableAnswer && contextSum > 0 ? contextSum : undefined;

  return {
    text: textBlocks.join("\n\n"),
    textBlocks,
    thinking: thinkingBlocks.join("\n\n"),
    thinkingBlocks,
    toolCalls,
    inputSeqs,
    turnId: str(p.turnId),
    origin: parseOrigin(p.origin),
    stopReason,
    errorMessage: str(p.errorMessage) ?? str(p.error),
    timestamp: plausibleTimestamp(p.timestamp),
    tokensIn,
    tokensOut,
    ...(webSearches.length > 0 ? { webSearches } : {}),
    ...(citations.length > 0 ? { citations } : {}),
    ...(contextTokens !== undefined ? { contextTokens } : {}),
  };
}

export interface ParsedToolResult {
  toolCallId: string;
  toolName?: string;
  /** Plain text of the result content (or the flat text field). */
  text: string;
  /** Structured result: details > result > content text. */
  result?: unknown;
  isError: boolean;
  error?: string;
  durationMs?: number;
  timestamp?: number;
}

export function parseToolResult(payload: unknown): ParsedToolResult {
  const p = asRecord(payload);
  const content = p.content;
  const text = str(p.text) ?? contentText(content);
  const isError = bool(p.isError) ?? p.error !== undefined;
  const explicitError = str(p.error) ?? str(p.errorMessage);
  const result = p.result ?? p.details ?? (text !== "" ? text : undefined);
  return {
    toolCallId: str(p.toolCallId) ?? str(p.tool_call_id) ?? str(p.id) ?? "",
    toolName: str(p.toolName) ?? str(p.name),
    text,
    result,
    isError,
    error: explicitError ?? (isError ? text || "tool error" : undefined),
    durationMs: num(p.durationMs) ?? num(p.duration),
    timestamp: plausibleTimestamp(p.timestamp),
  };
}

export type CompactionStatus = "started" | "retrying" | "completed" | "failed" | "cancelled";

export interface ParsedCompaction {
  summary: string;
  status: CompactionStatus;
  active: boolean;
  operationId?: string;
  manual: boolean;
  tokensBefore?: number;
  timestamp?: number;
}

const ACTIVE_COMPACTION = new Set(["started", "retrying", "running", "in_progress"]);

export function parseCompaction(payload: unknown): ParsedCompaction {
  const p = asRecord(payload);
  const rawStatus = (str(p.status) ?? str(p.phase) ?? "completed").toLowerCase();
  let status: CompactionStatus;
  if (ACTIVE_COMPACTION.has(rawStatus)) status = rawStatus === "retrying" ? "retrying" : "started";
  else if (rawStatus === "failed" || rawStatus === "error") status = "failed";
  else if (rawStatus === "cancelled" || rawStatus === "canceled" || rawStatus === "aborted") status = "cancelled";
  else status = "completed";
  return {
    summary: str(p.summary) ?? str(p.text) ?? "",
    status,
    active: status === "started" || status === "retrying",
    operationId: str(p.operationId) ?? str(p.id),
    manual: bool(p.manual) ?? p.reason === "manual",
    tokensBefore: num(p.tokensBefore),
    timestamp: plausibleTimestamp(p.timestamp),
  };
}

export type RunOutcome = "completed" | "interrupted" | "failed";

export interface ParsedRunFinished {
  stopReason: string;
  outcome: RunOutcome;
  turnId?: string;
  runId?: string;
  turns?: number;
  tokensIn: number;
  tokensOut: number;
  /** The latest provider-reported context size (the `run.finished` payload's
   * `context.tokens`, else `tokens.context`); undefined when absent. */
  contextTokens?: number;
  durationMs: number;
  errorMessage?: string;
  /** The execution identity the attempt resolved to (kernel-checked shape). */
  provider?: string;
  model?: string;
  timestamp?: number;
}

export function outcomeForStopReason(stopReason: string): RunOutcome {
  const r = stopReason.toLowerCase();
  if (r === "cancelled" || r === "canceled" || r === "aborted" || r === "interrupted" || r === "user_cancel") {
    return "interrupted";
  }
  if (r === "error" || r === "failed" || r === "failure") return "failed";
  return "completed";
}

export function parseRunFinished(payload: unknown): ParsedRunFinished {
  const p = asRecord(payload);
  const stopReason = str(p.stopReason) ?? str(p.status) ?? "done";
  const tokens = asRecord(p.tokens);
  const usage = asRecord(p.usage);
  return {
    stopReason,
    outcome: outcomeForStopReason(stopReason),
    turnId: str(p.turnId),
    runId: str(p.runId),
    turns: num(p.turns),
    tokensIn: num(p.tokensIn) ?? num(tokens.input) ?? num(tokens.in) ?? num(usage.inputTokens) ?? 0,
    tokensOut: num(p.tokensOut) ?? num(tokens.output) ?? num(tokens.out) ?? num(usage.outputTokens) ?? 0,
    contextTokens: num(asRecord(p.context).tokens) ?? num(tokens.context),
    durationMs: num(p.durationMs) ?? num(p.duration) ?? 0,
    errorMessage: str(p.errorMessage) ?? str(p.error),
    provider: str(p.provider),
    model: str(p.model),
    timestamp: plausibleTimestamp(p.timestamp),
  };
}

export type DecisionStatus = "open" | "answered" | "timeout" | "cancelled";

export interface ParsedDecision {
  decisionId: string;
  kind?: string;
  allowFreeText?: boolean;
  /** The server says the free-text answer is secret. Only an explicit true
   * sets it; absent/false is a plain input. */
  sensitive?: boolean;
  deadline?: number;
  question: string;
  options: DecisionOptionView[];
  questions?: DecisionQuestionView[];
  answers?: Record<string, DecisionAnswerView>;
  remaining?: number;
  skipAllowed?: boolean;
  recommendation?: string;
  status: DecisionStatus;
  answer?: DecisionAnswerView | string;
  /** The server froze the countdown; the decision stays open. */
  paused?: boolean;
  /** The instant the countdown froze (epoch ms). */
  pausedAt?: number;
  /** The named wire transition that produced this state (`opened`,
   * `question_answered`, ...); a journal read has no frame type and omits it. */
  transition?: string;
  /** The question locked by a `question_answered` transition. */
  lockedQuestionId?: string;
  timestamp?: number;
}

function parseDecisionOptions(rawOptions: unknown[]): DecisionOptionView[] {
  const options: DecisionOptionView[] = [];
  for (const raw of rawOptions) {
    const rec = asRecord(raw);
    if (typeof raw === "string") {
      options.push({ optionId: raw, label: raw });
      continue;
    }
    const optionId = str(rec.optionId) ?? str(rec.id) ?? str(rec.value);
    if (!optionId) continue;
    const label = str(rec.label) ?? str(rec.title) ?? str(rec.name) ?? optionId;
    const description = str(rec.description) ?? str(rec.detail);
    options.push(description === undefined ? { optionId, label } : { optionId, label, description });
  }
  return options;
}

function parseDecisionQuestions(value: unknown): DecisionQuestionView[] | undefined {
  const rawQuestions = asArray(value);
  if (rawQuestions.length === 0) return undefined;
  const questions: DecisionQuestionView[] = [];
  for (const raw of rawQuestions) {
    const rec = asRecord(raw);
    const questionId = str(rec.questionId) ?? str(rec.qid) ?? str(rec.id);
    if (!questionId) continue;
    questions.push({
      questionId,
      prompt: str(rec.prompt) ?? str(rec.question) ?? "",
      options: parseDecisionOptions(asArray(rec.options)),
      ...(typeof rec.allowFreeText === "boolean" ? { allowFreeText: rec.allowFreeText } : {}),
      ...(typeof rec.skipAllowed === "boolean" ? { skipAllowed: rec.skipAllowed } : {}),
    });
  }
  return questions.length > 0 ? questions : undefined;
}

function parseDecisionAnswerMap(value: unknown): Record<string, DecisionAnswerView> | undefined {
  const rec = asRecord(value);
  const entries = Object.entries(rec);
  if (entries.length === 0) return undefined;
  const answers: Record<string, DecisionAnswerView> = {};
  for (const [questionId, raw] of entries) {
    const answer = decisionAnswerObjectOf(raw);
    if (answer === undefined) continue;
    answers[questionId] = answer;
  }
  return Object.keys(answers).length > 0 ? answers : undefined;
}

/** The questionId carried by an answer object, so a `question_answered`
 * frame's top-level `answer` names the locked question even when the writer
 * omitted `lockedQuestionId`. */
function answerQuestionIdOf(value: unknown): string | undefined {
  if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
  return str(asRecord(value).questionId);
}

function decisionAnswerObjectOf(value: unknown): DecisionAnswerView | undefined {
  if (typeof value === "string") return { text: value };
  if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
  const rec = asRecord(value);
  const optionId = str(rec.optionId);
  const text = str(rec.text);
  const skipped = rec.skipped === true ? true : undefined;
  const questionId = str(rec.questionId);
  if (optionId === undefined && text === undefined && skipped === undefined && questionId === undefined) {
    return undefined;
  }
  return {
    ...(optionId !== undefined ? { optionId } : {}),
    ...(text !== undefined ? { text } : {}),
    ...(skipped === true ? { skipped: true } : {}),
    ...(questionId !== undefined ? { questionId } : {}),
  };
}

export function parseDecisionStatus(value: unknown): DecisionStatus | undefined {
  if (typeof value !== "string") return undefined;
  switch (value.toLowerCase()) {
    case "open":
    case "pending":
    case "running":
    case "awaiting":
      return "open";
    case "answered":
    case "approved":
    case "accepted":
    case "submitted":
      return "answered";
    case "timeout":
    case "timed_out":
    case "timedout":
    case "expired":
      return "timeout";
    case "cancelled":
    case "canceled":
    case "aborted":
    case "rejected":
    case "denied":
      return "cancelled";
    default:
      return undefined;
  }
}

export function parseDecision(payload: unknown, fallbackStatus: DecisionStatus = "open"): ParsedDecision {
  const p = asRecord(payload);
  const options = parseDecisionOptions(asArray(p.options));
  const questions = parseDecisionQuestions(p.questions);
  const answers = parseDecisionAnswerMap(p.answers);
  const remaining = num(p.remaining);
  const skipAllowed = typeof p.skipAllowed === "boolean" ? p.skipAllowed : undefined;
  // The named transition is renderable only when the writer sent one: a
  // journal read has no frame type, so it must stay absent rather than be
  // guessed from `status` (a `question_answered` row is still `open`).
  const transition = str(p.transition);
  const lockedQuestionId = str(p.lockedQuestionId) ?? answerQuestionIdOf(p.answer);
  // The product layer records answers as `DecisionAnswer {optionId,text,at}`
  // (agentext); older/fixture shapes use a plain string or a top-level field.
  const answer = answerOf(p.answer) ?? str(p.optionId) ?? str(p.selected) ?? str(p.text);
  return {
    decisionId: str(p.decisionId) ?? str(p.id) ?? str(p.decision_id) ?? "",
    kind: str(p.kind),
    allowFreeText: typeof p.allowFreeText === "boolean" ? p.allowFreeText : undefined,
    sensitive: p.sensitive === true ? true : undefined,
    deadline: firstInstant(p.deadline, p.timeoutAt, p.expiresAt),
    question: str(p.question) ?? str(p.prompt) ?? str(p.title) ?? "",
    options,
    ...(questions !== undefined ? { questions } : {}),
    ...(answers !== undefined ? { answers } : {}),
    ...(remaining !== undefined ? { remaining } : {}),
    ...(skipAllowed !== undefined ? { skipAllowed } : {}),
    recommendation: str(p.recommendation) ?? str(p.recommended) ?? str(p.recommendedOptionId),
    status: parseDecisionStatus(p.status) ?? fallbackStatus,
    answer,
    paused: typeof p.paused === "boolean" ? p.paused : undefined,
    pausedAt: deadlineMs(p.pausedAt),
    ...(transition !== undefined ? { transition } : {}),
    ...(lockedQuestionId !== undefined ? { lockedQuestionId } : {}),
    timestamp: num(p.timestamp),
  };
}

/** A deadline-shaped wire value as epoch milliseconds. The server writes
 * RFC3339; a fixture or another transport may write epoch seconds or
 * milliseconds, and a numeric string is an epoch too (`Date.parse("1700000000")`
 * is NaN, so string coercion must be tried before the date parse). This is the
 * same rule as the product's `wire.ts:instantOf`, kept in sync because the
 * projection must not disagree with the host about the countdown. */
function deadlineMs(value: unknown): number | undefined {
  if (typeof value === "number" && Number.isFinite(value)) return value < 1e12 ? value * 1000 : value;
  if (typeof value !== "string") return undefined;
  const text = value.trim();
  if (!text) return undefined;
  const numeric = Number(text);
  if (Number.isFinite(numeric)) return numeric < 1e12 ? numeric * 1000 : numeric;
  const parsed = Date.parse(text);
  return Number.isFinite(parsed) ? parsed : undefined;
}

/** The first deadline spelling that parses. The fields are the same server
 * fact under three names, so a present-but-unparseable `deadline` must not
 * discard a valid `timeoutAt` (the host's live path falls back per field too). */
function firstInstant(...values: unknown[]): number | undefined {
  for (const value of values) {
    const instant = deadlineMs(value);
    if (instant !== undefined) return instant;
  }
  return undefined;
}

function answerOf(value: unknown): ParsedDecision["answer"] {
  if (typeof value === "string") return value;
  if (typeof value === "number") return String(value);
  if (value && typeof value === "object") {
    const rec = asRecord(value);
    const optionId = str(rec.optionId);
    const text = str(rec.text);
    const skipped = rec.skipped === true;
    const questionId = str(rec.questionId);
    if (skipped || optionId !== undefined || (text !== undefined && text !== "") || questionId !== undefined) {
      if (!skipped && questionId === undefined && optionId !== undefined && (!text || text === "")) return optionId;
      return {
        ...(optionId !== undefined ? { optionId } : {}),
        ...(text !== undefined ? { text } : {}),
        ...(skipped ? { skipped: true } : {}),
        ...(questionId !== undefined ? { questionId } : {}),
      };
    }
    return str(rec.value) ?? str(rec.answer);
  }
  return undefined;
}

// ---- command.invoked ------------------------------------------------------

/** The stable command statuses the server records. An unknown future value
 * stays a string (the renderer says it verbatim rather than guessing "ok"). */
export type CommandStatus =
  | "pending_decision"
  | "ok"
  | "error"
  | "refused"
  | "timed_out"
  | "cancelled";

export interface ParsedCommandInvoked {
  requestId: string;
  command: string;
  source: string;
  status: string;
  actor?: string;
  decisionId?: string;
  argsHash?: string;
  argsBytes?: number;
  durationMs?: number;
  data?: unknown;
  truncated?: boolean;
  errorCode?: string;
  error?: string;
}

/**
 * One `command.invoked` projection line. The payload never carries the argument
 * document (only its hash/length), so a row cannot leak what the user typed.
 * A destructive command's first event is `pending_decision`; its terminal
 * event replaces that row (the projection keys by requestId).
 */
export function parseCommandInvoked(payload: unknown): ParsedCommandInvoked {
  const p = asRecord(payload);
  const status = (str(p.status) ?? "unknown").toLowerCase();
  const argsHash = str(p.argsHash);
  const argsBytes = num(p.argsBytes);
  const durationMs = num(p.durationMs);
  return {
    requestId: str(p.requestId) ?? "",
    command: str(p.command) ?? "",
    source: str(p.source) ?? "",
    status,
    actor: str(p.actor),
    decisionId: str(p.decisionId),
    argsHash,
    argsBytes,
    durationMs,
    data: p.data,
    truncated: bool(p.truncated) ?? false,
    errorCode: str(p.errorCode),
    error: str(p.error),
  };
}
