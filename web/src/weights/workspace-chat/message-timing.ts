// The conversation timeline's duration words and thinking-window math.
//
// These helpers read only the frozen `TurnView` / `WorkSegment` contract. They
// live apart from `messages.tsx` so their formatting rules (C10's
// `12 秒` / `1 分 20 秒`, C11's thinking span) can be pinned by a pure unit
// test without mounting the transcript.

import type { TurnView, WorkSegment } from "../../data/contract";
import { t } from "nsh/i18n";

/** The ledger's own thinking window for a segment: from the segment's first
 * event to the first tool it triggered; a segment that never called a tool
 * falls back to its own span, then to the run's duration (C11). */
export function thinkingDurationMs(turn: TurnView, segment: WorkSegment): number | undefined {
  const start = segment.startedAt;
  if (start !== undefined) {
    const toolStarts = segment.toolCalls
      .map((call) => call.startedAt)
      .filter((value): value is number => value !== undefined);
    if (toolStarts.length) {
      const first = Math.min(...toolStarts);
      return first > start ? first - start : undefined;
    }
    if (segment.endedAt !== undefined && segment.endedAt > start) return segment.endedAt - start;
  }
  if (!segment.toolCalls.length && (turn.runSummary?.durationMs ?? 0) > 0) {
    return turn.runSummary?.durationMs;
  }
  return undefined;
}

/** `12 秒` / `1 分 20 秒` — a work segment's own words (C10). */
export function formatElapsed(ms: number): string {
  const seconds = Math.max(0, Math.round(ms / 1000));
  if (seconds < 60) return t("conversation.elapsed.seconds", { seconds });
  const minutes = Math.floor(seconds / 60);
  const rest = seconds % 60;
  return rest
    ? t("conversation.elapsed.minutesSeconds", { minutes, seconds: rest })
    : t("conversation.elapsed.minutes", { minutes });
}

/** A segment's settled span from the ledger, with the run's duration as the
 * fallback for the single-run turn (the segment was the run). */
export function segmentDurationMs(turn: TurnView, segment: WorkSegment, isLast: boolean): number | undefined {
  if (segment.startedAt !== undefined && segment.endedAt !== undefined && segment.endedAt > segment.startedAt) {
    return segment.endedAt - segment.startedAt;
  }
  if (isLast && (turn.runSummary?.durationMs ?? 0) > 0) return turn.runSummary?.durationMs;
  return undefined;
}
