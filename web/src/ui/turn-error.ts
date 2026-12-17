// The human face of a failed turn's error text.
//
// The ledger stores the provider's own words (`turn.error`), e.g.
// "upstream 429: rate limit exceeded (retry-after 30s)". Showing that twice —
// once in the turn and once in the banner — and with its machine fields
// (`retry-after`) is not a product sentence. This module keeps the raw string
// as `detail` (the banner's 详情 fold) and derives a short localized summary for
// the banner and for older turns in history.
//
// Unknown errors keep their own text as the summary and carry no detail: the
// message must never be swallowed, and repeating it would be the same bug.
// Timeouts are only called "模型服务响应超时" when the text is actually a
// model/upstream error; an OAuth callback, board wait, handoff drain, hook or
// stdio timeout gets the generic "操作超时" summary and never suggests retrying
// the model. Store-added prefixes (`重试失败：`, `发送失败：`) are stripped for
// classification so the provider body still matches; the detail keeps the
// original line.

import { t } from "nsh/i18n";

export interface TurnErrorCopy {
  /** The sentence the banner and history show. */
  summary: string;
  /** The raw provider text when it differs from `summary`; "" otherwise. */
  detail: string;
}

/** Store-added prefixes (`store.retryTurn` / `store.send`). */
const STORE_PREFIX = /^(重试失败|发送失败)\s*[:：]\s*/;
/** Prefixes the real backend puts in front of a provider failure:
 * `transport: upstream 429: …` (internal/provider/transport.go), the worker's
 * `agent: model turn failed: …`, and a stream read wrapper. They are peeled so
 * the provider body is what classification sees; the detail keeps the original.
 * `upstream:`/`provider:`/`model:` with a bare status are normalized back to
 * `upstream <status>:` below. */
const MODEL_PREFIX =
  /^(?:(?:transport|upstream|provider|model|read error)\s*[:：]\s*|agent\s*[:：]\s*model turn failed\s*[:：]\s*)/i;
/** `upstream 429: body`, `upstream 429` (connect retry exhausted) and the
 * normalized `upstream 429: body` all classify. */
const UPSTREAM = /^upstream\s+(\d{3})\b\s*[:：]?\s*(.*)$/i;
const RETRY_AFTER = /retry-after\s+(\d+)\s*s/i;
const RATE_LIMIT = /rate[\s_-]?limit/i;
const TIMEOUT = /timeout|timed out|deadline/i;
/** The model/upstream side named without a colon: `upstream request timed out`,
 * `provider timeout`, `model request deadline exceeded`. */
const MODEL_WORD = /^(?:upstream|provider|model)(?:\s+service)?\b/i;
/** The provider transport's own stream watchdogs. They are model-side even
 * without a prefix: `idle timeout: no data received` (`transport.go:245`),
 * `stream idle timeout`, `content stall timeout`. */
const STREAM_IDLE_TIMEOUT = /^(?:idle timeout|stream idle timeout|content stall timeout)\b/i;

/** Peel store and backend prefixes; `modelContext` records whether the text
 * came through the model transport. */
function stripPrefixes(text: string): { body: string; modelContext: boolean } {
  let body = text;
  const store = body.match(STORE_PREFIX);
  if (store) body = body.slice(store[0].length).trim();

  let modelContext = false;
  for (let step = 0; step < 6; step += 1) {
    const prefix = body.match(MODEL_PREFIX);
    if (!prefix) break;
    modelContext = true;
    body = body.slice(prefix[0].length).trim();
  }
  if (modelContext) {
    // `upstream: 429: body` / `provider: 429 body` → `upstream 429: body`.
    const status = body.match(/^(\d{3})\b\s*[:：]?\s*(.*)$/);
    if (status) body = `upstream ${status[1]}: ${status[2]}`.trim();
  }
  return { body, modelContext };
}

export function turnErrorCopy(raw: string): TurnErrorCopy {
  const text = raw.trim();
  if (text.length === 0) return { summary: t("error.turn.empty"), detail: "" };

  const { body, modelContext } = stripPrefixes(text);
  if (body.length === 0) return { summary: t("error.turn.empty"), detail: "" };

  const upstream = body.match(UPSTREAM);
  if (upstream) {
    const status = Number(upstream[1]);
    const reason = upstream[2] ?? "";
    if (status === 429 || RATE_LIMIT.test(reason)) {
      const retry = reason.match(RETRY_AFTER);
      return {
        summary: retry
          ? t("error.turn.rateLimitRetry", { seconds: retry[1] })
          : t("error.turn.rateLimit"),
        detail: text,
      };
    }
    if (status === 401 || status === 403) {
      return { summary: t("error.turn.refused", { status }), detail: text };
    }
    if (status === 408) {
      return { summary: t("error.turn.timeout"), detail: text };
    }
    if (status >= 500) {
      return { summary: t("error.turn.unavailable", { status }), detail: text };
    }
    return { summary: t("error.turn.status", { status }), detail: text };
  }

  if ((modelContext || MODEL_WORD.test(body) || STREAM_IDLE_TIMEOUT.test(body)) && TIMEOUT.test(body)) {
    return { summary: t("error.turn.timeout"), detail: text };
  }
  if (TIMEOUT.test(body)) {
    // Some other subsystem timed out. Do not claim the model did, and do not
    // suggest retrying it; keep the original line in the detail fold.
    return { summary: t("error.turn.operationTimeout"), detail: text };
  }

  return { summary: text, detail: "" };
}
