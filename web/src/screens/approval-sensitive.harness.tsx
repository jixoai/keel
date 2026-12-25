// TUI harness · the approval card's sensitivity states (issue #307). It mounts
// the production `ApprovalCard` with a local decision signal, so the masking,
// the reveal toggle and the answered chip are the real ones and no fixture
// transport is involved.
//
// Scenarios (`host.params.scenario`):
//
//   sensitive    kind=approval.prompt, sensitive:true — must mask
//   kind-password kind=approval.password, no marker — must stay plain
//   plain        an ordinary free-text decision — must stay plain
import { host, mount, signal, Text, View } from "nsh";
import type { DecisionView } from "../data/contract";
import { ApprovalCard } from "./messages";

const scenario = (): string => String(host.params.scenario ?? "sensitive");

const seed = (): DecisionView => {
  switch (scenario()) {
    case "kind-password":
      return {
        decisionId: "harness-kind-password",
        seq: 1,
        kind: "approval.password",
        question: "请输入密码（kind 只是名字，不是掩码依据）",
        options: [],
        allowFreeText: true,
        status: "open",
      };
    case "plain":
      return {
        decisionId: "harness-plain",
        seq: 1,
        kind: "approval.prompt",
        question: "发布备注？",
        options: [],
        allowFreeText: true,
        status: "open",
      };
    case "prompt-no-text":
      // The kind alone is never a free-text grant (issue #313): the same
      // `prompt` spelling as `plain`, but the server's explicit false wins.
      return {
        decisionId: "harness-prompt-no-text",
        seq: 1,
        kind: "prompt",
        question: "此请求不允许自由文本回答。",
        options: [],
        allowFreeText: false,
        status: "open",
      };
    default:
      return {
        decisionId: "harness-sensitive",
        seq: 1,
        kind: "approval.prompt",
        question: "请输入服务账号密码",
        options: [],
        allowFreeText: true,
        sensitive: true,
        status: "open",
      };
  }
};

const decision = signal<DecisionView>(seed());

function Harness() {
  return (
    <View testID="approval-sensitive-harness" style={{ padding: 16, gap: 12, flexDirection: "column" }}>
      <Text testID="harness-state">{`状态：${decision().status}`}</Text>
      <ApprovalCard
        decision={() => decision()}
        active={() => true}
        timeoutAt={() => undefined}
        submitting={() => false}
        sessionId="harness-session"
        now={() => 0}
        onAdjustDeadline={async () => true}
        onAnswer={(decisionId, optionId, text) => {
          // Mimic the server's durable answer row: the typed value lives in
          // the decision document, never in a rendered text node.
          const row = decision();
          if (row.decisionId !== decisionId) return;
          decision.set({
            ...row,
            status: "answered",
            answer: {
              ...(optionId ? { optionId } : {}),
              ...(text !== undefined ? { text } : {}),
            },
          });
        }}
      />
    </View>
  );
}

mount(Harness);
