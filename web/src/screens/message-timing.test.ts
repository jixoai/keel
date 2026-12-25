// The timeline's duration words and thinking window, pinned with real epoch
// millisecond timestamps (issue #601): before the backend stamped commit
// times, every `startedAt/endedAt` was 0 and the labels read 天文数字 /
// "持续了几秒". These cases lock the formatting boundaries and the ledger
// math without mounting a screen.
import { expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import type { TurnView, WorkSegment } from "../data/contract";
import { formatElapsed, segmentDurationMs, thinkingDurationMs } from "./message-timing";

setLocale("zh-CN");

const T0 = 1_800_000_000_000;
const segment = (extra: Partial<WorkSegment> = {}): WorkSegment => ({
  segmentId: "t_1:s0",
  toolCalls: [],
  ...extra,
});
const turn = (extra: Partial<TurnView> = {}): TurnView => ({
  turnId: "t_1",
  ordinal: 1,
  origin: "user_prompt",
  status: "running",
  visibleInputs: [],
  workSegments: [],
  postTurnEvents: [],
  ...extra,
});

test("formatElapsed: 0 秒 / 59 秒 / 1 分 / 1 分 1 秒 的边界与复合格式", () => {
  expect(formatElapsed(0)).toBe("0 秒");
  expect(formatElapsed(400)).toBe("0 秒");
  expect(formatElapsed(600)).toBe("1 秒");
  expect(formatElapsed(59_000)).toBe("59 秒");
  expect(formatElapsed(59_499)).toBe("59 秒");
  expect(formatElapsed(59_500)).toBe("1 分");
  expect(formatElapsed(60_000)).toBe("1 分");
  expect(formatElapsed(60_400)).toBe("1 分");
  expect(formatElapsed(61_000)).toBe("1 分 1 秒");
  expect(formatElapsed(80_000)).toBe("1 分 20 秒");
  expect(formatElapsed(120_000)).toBe("2 分");
  // A zero-start epoch bug would hand a huge span here; the formatter still
  // does not invent seconds — the projection's gate must keep it out.
  expect(formatElapsed(12_000)).toBe("12 秒");
});

test("thinkingDurationMs: 真实毫秒时间戳给出 思考 的窗口（段首到首个工具/段尾）", () => {
  // A segment with one tool: thinking ran from the segment start to the tool.
  const withTool = segment({
    startedAt: T0,
    endedAt: T0 + 10_000,
    toolCalls: [{ toolCallId: "c1", name: "echo", startedAt: T0 + 6_000, finishedAt: T0 + 6_500 }],
  });
  expect(thinkingDurationMs(turn(), withTool)).toBe(6_000);

  // A wall-clock display of the label would read 6 秒 (`thinkingSeconds`).
  const noTool = segment({ startedAt: T0, endedAt: T0 + 4_200 });
  expect(thinkingDurationMs(turn(), noTool)).toBe(4_200);

  // Text-only turn without segment times falls back to the run summary.
  const summary = turn({ runSummary: { turns: 1, tokensIn: 1, tokensOut: 1, stopReason: "end_turn", durationMs: 3_400 } });
  expect(thinkingDurationMs(summary, segment())).toBe(3_400);
});

test("thinkingDurationMs: 0 / 缺失时间戳不给伪造窗口，交给调用方显示未知", () => {
  // The pre-fix payloads had startedAt/endedAt = 0; a 0 window must not turn
  // into a real "0 秒" or a huge negative span.
  const zeroed = segment({ startedAt: 0, endedAt: 0, toolCalls: [{ toolCallId: "c1", name: "echo", startedAt: 0 }] });
  expect(thinkingDurationMs(turn(), zeroed)).toBeUndefined();
});

test("segmentDurationMs: 段内起止优先，单 run 回退 runSummary.durationMs", () => {
  const settled = turn({
    status: "completed",
    runSummary: { turns: 1, tokensIn: 1, tokensOut: 1, stopReason: "end_turn", durationMs: 9_000 },
  });
  expect(segmentDurationMs(settled, segment({ startedAt: T0, endedAt: T0 + 12_000 }), true)).toBe(12_000);
  // No segment window (old payload / zero stamp): the run's duration stands in.
  expect(segmentDurationMs(settled, segment(), true)).toBe(9_000);
  // A non-last segment cannot borrow the run's duration.
  expect(segmentDurationMs(settled, segment(), false)).toBeUndefined();
});
