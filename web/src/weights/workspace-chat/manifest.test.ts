// Manifest integrity for the workspace-chat Weights (issue #717, doctrine
// contract from PR #720): `domainWeights` is the WeightMeta[] the registry
// generator and composition lint read; every Weight's machine module exports a
// valid `machine`; every machine state maps to one solid-glass PreviewStateId.
import { expect, test } from "nsh/test";
import { domainWeights } from "./manifest";
import { weightMetaMissingStates } from "../runtime";
import { machine as m_conversation } from "./conversation.machine";
import { machine as m_conversation_dock } from "./conversation-dock.machine";
import { machine as m_messages } from "./messages.machine";
import { machine as m_turn_row } from "./turn-row.machine";
import { machine as m_reasoning_block } from "./reasoning-block.machine";
import { machine as m_tool_row } from "./tool-row.machine";
import { machine as m_guide_waiting_row } from "./guide-waiting-row.machine";
import { machine as m_empty_conversation } from "./empty-conversation.machine";
import { machine as m_approval_card } from "./approval-card.machine";
import { machine as m_batch_question } from "./batch-question.machine";
import { machine as m_composer } from "./composer.machine";
import { machine as m_queue_preview } from "./queue-preview.machine";
import { machine as m_composer_commands } from "./composer-commands.machine";
import { machine as m_command_form } from "./command-form.machine";
import { machine as m_composer_completion } from "./composer-completion.machine";
import { machine as m_model_picker } from "./model-picker.machine";
import { machine as m_model_chip } from "./model-chip.machine";
import { machine as m_composer_context } from "./composer-context.machine";
import { machine as m_composer_access_mode } from "./composer-access-mode.machine";
import { machine as m_attachment_row } from "./attachment-row.machine";
import { machine as m_message_markdown } from "./message-markdown.machine";
import { machine as m_turn_error_banner } from "./turn-error-banner.machine";
import { machine as m_offline_banner } from "./offline-banner.machine";
import { machine as m_connection_banner } from "./connection-banner.machine";
import { machine as m_readonly_banner } from "./readonly-banner.machine";
import { machine as m_fold } from "./fold.machine";

const MACHINES: Array<{ meta: string; machine: { id: string; initial: string; states: readonly string[]; transition: unknown } }> = [
  { meta: "./conversation.machine", machine: m_conversation },
  { meta: "./conversation-dock.machine", machine: m_conversation_dock },
  { meta: "./messages.machine", machine: m_messages },
  { meta: "./turn-row.machine", machine: m_turn_row },
  { meta: "./reasoning-block.machine", machine: m_reasoning_block },
  { meta: "./tool-row.machine", machine: m_tool_row },
  { meta: "./guide-waiting-row.machine", machine: m_guide_waiting_row },
  { meta: "./empty-conversation.machine", machine: m_empty_conversation },
  { meta: "./approval-card.machine", machine: m_approval_card },
  { meta: "./batch-question.machine", machine: m_batch_question },
  { meta: "./composer.machine", machine: m_composer },
  { meta: "./queue-preview.machine", machine: m_queue_preview },
  { meta: "./composer-commands.machine", machine: m_composer_commands },
  { meta: "./command-form.machine", machine: m_command_form },
  { meta: "./composer-completion.machine", machine: m_composer_completion },
  { meta: "./model-picker.machine", machine: m_model_picker },
  { meta: "./model-chip.machine", machine: m_model_chip },
  { meta: "./composer-context.machine", machine: m_composer_context },
  { meta: "./composer-access-mode.machine", machine: m_composer_access_mode },
  { meta: "./attachment-row.machine", machine: m_attachment_row },
  { meta: "./message-markdown.machine", machine: m_message_markdown },
  { meta: "./turn-error-banner.machine", machine: m_turn_error_banner },
  { meta: "./offline-banner.machine", machine: m_offline_banner },
  { meta: "./connection-banner.machine", machine: m_connection_banner },
  { meta: "./readonly-banner.machine", machine: m_readonly_banner },
  { meta: "./fold.machine", machine: m_fold },
];

const machineOf = (meta: string) => MACHINES.find((row) => row.meta === meta)?.machine;

test("manifest: domain, unique ids, machine modules and preview-state mapping", () => {
  expect(domainWeights.length).toBeGreaterThan(0);
  const ids = domainWeights.map((weight) => weight.id);
  expect(new Set(ids).size).toBe(ids.length);
  for (const weight of domainWeights) {
    expect(weight.id.startsWith("workspace-chat.")).toBe(true);
    expect(weight.domain).toBe("workspace-chat");
    expect(weight.title.length).toBeGreaterThan(0);
    expect(weight.machine.startsWith("./")).toBe(true);
    expect(Object.keys(weight.states).length).toBeGreaterThan(0);
    const machine = machineOf(weight.machine as string);
    expect(machine).toBeDefined();
    if (!machine) continue;
    expect(machine.id).toBe(weight.id);
    expect(machine.states.includes(machine.initial)).toBe(true);
    expect(typeof machine.transition).toBe("function");
    // Bidirectional equality: the meta maps exactly the machine's states.
    expect(Object.keys(weight.states).sort()).toEqual([...machine.states].sort());
    const preview = ["default", "hover", "focus", "disabled", "loading", "empty", "error"];
    for (const value of Object.values(weight.states)) {
      expect(preview.includes(value)).toBe(true);
    }
  }
});

test("manifest: every WeightMeta names a known machine module", () => {
  for (const weight of domainWeights) {
    expect(MACHINES.some((row) => row.meta === weight.machine)).toBe(true);
  }
  expect(MACHINES.length).toBe(domainWeights.length);
});

test("manifest: negative control — an unmapped machine state is caught, not just a literal key", () => {
  // 1) A real machine state missing from a meta mapping is reported by the
  //    doctrine `weightMetaMissingStates` helper (the preview host's gate).
  const conversation = machineOf("./conversation.machine");
  expect(conversation).toBeDefined();
  if (!conversation) return;
  const meta = domainWeights.find((weight) => weight.id === "workspace-chat.conversation");
  expect(meta).toBeDefined();
  if (!meta) return;
  const missing = weightMetaMissingStates(
    { ...meta, states: { loading: "loading" as const, empty: "empty" as const } },
    conversation as never,
  );
  expect(missing).toEqual(["ready"]);
  // 2) The real mapping has no missing state.
  expect(weightMetaMissingStates(meta, conversation as never)).toEqual([]);
  // 3) Driving the real machine with an unknown event yields the machine code,
  //    proving the module actually executes (not a literal key lookup).
  const step = (conversation.transition as (state: string, event: { type: string }) => { error?: string })("empty", {
    type: "not-an-event",
  });
  expect(step.error).toBe("unknown-event");
});
