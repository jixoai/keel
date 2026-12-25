// TUI harness · the multi-question decision card (change
// keel-decision-batch-skip). It mounts the production ApprovalCard with a local
// decision signal so the per-question lock, remaining count, answer and skip
// controls are the real ones and no fixture transport is involved.
//
// Scenarios (`host.params.scenario`):
//
//   partial  q1 is already locked (skipped), q2 is still answerable
//   skip     q2 is locked, q1 can still be skipped to settle the batch
import { host, mount, signal, Text, View } from "nsh";
import type { DecisionView } from "../data/contract";
import { ApprovalCard } from "./messages";

const scenario = (): string => String(host.params.scenario ?? "partial");

const seed = (): DecisionView => {
  const questions = [
    {
      questionId: "q1",
      prompt: "发布环境？",
      options: [
        { optionId: "prod", label: "Prod" },
        { optionId: "stage", label: "Stage" },
      ],
      allowFreeText: false,
      skipAllowed: true,
    },
    {
      questionId: "q2",
      prompt: "目标区域？",
      options: [
        { optionId: "eu", label: "EU" },
        { optionId: "us", label: "US" },
      ],
      allowFreeText: false,
      skipAllowed: true,
    },
  ];
  if (scenario() === "timeout") {
    return {
      decisionId: "harness-timeout",
      seq: 1,
      kind: "clarify",
      question: "发布备注？",
      options: [],
      remaining: 1,
      skipAllowed: true,
      status: "timeout",
    };
  }
  if (scenario() === "single") {
    return {
      decisionId: "harness-single-skip",
      seq: 1,
      kind: "clarify",
      question: "发布备注？",
      options: [],
      questions: [questions[0]!],
      remaining: 1,
      skipAllowed: true,
      status: "open",
    };
  }
  if (scenario() === "skip") {
    return {
      decisionId: "harness-batch-skip",
      seq: 1,
      kind: "clarify",
      question: "两个问题",
      options: [],
      questions,
      answers: { q2: { questionId: "q2", optionId: "eu" } },
      remaining: 1,
      skipAllowed: true,
      status: "open",
    };
  }
  return {
    decisionId: "harness-batch",
    seq: 1,
    kind: "clarify",
    question: "两个问题",
    options: [],
    questions,
    answers: { q1: { questionId: "q1", skipped: true } },
    remaining: 1,
    skipAllowed: true,
    status: "open",
  };
};

const decision = signal<DecisionView>(seed());

function Harness() {
  return (
    <View testID="approval-batch-harness" style={{ padding: 16, gap: 12, flexDirection: "column" }}>
      <Text testID="harness-state">{`状态：${decision().status} · 剩余 ${decision().remaining ?? 0}`}</Text>
      <ApprovalCard
        decision={() => decision()}
        active={() => true}
        timeoutAt={() => undefined}
        submitting={() => scenario() === "submitting"}
        readOnly={scenario() === "readonly"}
        sessionId="harness-session"
        now={() => 0}
        canSkip={() => true}
        canBatch={() => true}
        onAdjustDeadline={async () => true}
        onAnswer={(decisionId, optionId, text, extra) => {
          const row = decision();
          if (row.decisionId !== decisionId) return;
          if (!extra?.questionId) {
            decision.set({
              ...row,
              status: "answered",
              remaining: 0,
              answer: extra?.skip ? { skipped: true } : text ? { text } : { optionId },
            });
            return;
          }
          const answers = { ...(row.answers ?? {}) };
          answers[extra.questionId] = extra.skip
            ? { questionId: extra.questionId, skipped: true }
            : {
                questionId: extra.questionId,
                ...(optionId ? { optionId } : {}),
                ...(text ? { text } : {}),
              };
          const remaining = Math.max(0, (row.questions?.length ?? 0) - Object.keys(answers).length);
          decision.set({
            ...row,
            answers,
            remaining,
            status: remaining === 0 ? "answered" : "open",
          });
        }}
      />
    </View>
  );
}

mount(Harness);
