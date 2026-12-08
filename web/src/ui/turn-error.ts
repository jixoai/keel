// The human face of a failed turn's error text.
//
// The ledger stores the provider's own words (`turn.error`), e.g.
// "upstream 429: rate limit exceeded (retry-after 30s)". Showing that twice —
// once in the turn and once in the banner — and with its machine fields
// (`retry-after`) is not a product sentence. This module keeps the raw string
// as `detail` (the banner's 详情 fold) and derives a short Chinese summary for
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

export interface TurnErrorCopy {
  /** The sentence the banner and history show. */
  summary: string;
  /** The raw provider text when it differs from `summary`; "" otherwise. */
  detail: string;
}

/** Store-added prefixes (`store.retryTurn` / `store.send`). */
const PREFIX = /^(重试失败|发送失败)\s*[:：]\s*/;
const UPSTREAM = /^upstream\s+(\d{3})\s*:\s*(.*)$/i;
const RETRY_AFTER = /retry-after\s+(\d+)\s*s/i;
const RATE_LIMIT = /rate[\s_-]?limit/i;
const TIMEOUT = /timeout|timed out|deadline/i;
/** A timeout is the model's only when the text names the model side first:
 * `upstream …`, `provider …`, `model …`. Other subsystems' timeouts must not
 * borrow this summary. */
const MODEL_TIMEOUT = /^(?:upstream|provider|model)(?:\s+service)?\b[^\n]*?(?:timeout|timed out|deadline exceeded)/i;

export function turnErrorCopy(raw: string): TurnErrorCopy {
  const text = raw.trim();
  if (text.length === 0) return { summary: "模型调用没有完成，稍后重试。", detail: "" };

  const prefix = text.match(PREFIX);
  const body = prefix ? text.slice(prefix[0].length).trim() : text;
  if (body.length === 0) return { summary: "模型调用没有完成，稍后重试。", detail: "" };

  const upstream = body.match(UPSTREAM);
  if (upstream) {
    const status = Number(upstream[1]);
    const reason = upstream[2] ?? "";
    if (status === 429 || RATE_LIMIT.test(reason)) {
      const retry = reason.match(RETRY_AFTER);
      return {
        summary: retry ? `模型服务限流，约 ${retry[1]} 秒后可重试。` : "模型服务限流，稍后重试。",
        detail: text,
      };
    }
    if (status === 401 || status === 403) {
      return { summary: `模型服务拒绝了这次请求（${status}），请检查密钥或权限。`, detail: text };
    }
    if (status === 408) {
      return { summary: "模型服务响应超时，稍后重试。", detail: text };
    }
    if (status >= 500) {
      return { summary: `模型服务暂时不可用（${status}），稍后重试。`, detail: text };
    }
    return { summary: `模型服务返回错误（${status}）。`, detail: text };
  }

  if (MODEL_TIMEOUT.test(body)) {
    return { summary: "模型服务响应超时，稍后重试。", detail: text };
  }
  if (TIMEOUT.test(body)) {
    // Some other subsystem timed out. Do not claim the model did, and do not
    // suggest retrying it; keep the original line in the detail fold.
    return { summary: "这次操作超时，未完成。", detail: text };
  }

  return { summary: text, detail: "" };
}
