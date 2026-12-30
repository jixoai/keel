// Manifest integrity for the board Weights (issue #717, doctrine contract from
// PR #720): `domainWeights` is the WeightMeta[] the registry generator and
// composition lint read; every Weight's machine module exports a valid
// `machine`; every machine state maps to one solid-glass PreviewStateId; and
// every machine maps onto exactly one manifest entry.
import { expect, test } from "nsh/test";
import { domainWeights } from "./manifest";
import { machine as m_page, BOARD_PAGE_STATES } from "./page.machine";
import { machine as m_live, BOARD_LIVE_STATES } from "./live.machine";
import { machine as m_queue, BOARD_QUEUE_STATES } from "./queue.machine";
import { machine as m_task, BOARD_TASK_STATES } from "./task.machine";
import { machine as m_composer, BOARD_COMPOSER_STATES } from "./composer.machine";
import { machine as m_taskCard, BOARD_TASK_CARD_STATES } from "./task-card.machine";
import { machine as m_sync, BOARD_SYNC_STATES } from "./sync.machine";
import { machine as m_automation, BOARD_AUTOMATION_STATES } from "./automation.machine";
import { machine as m_newTask, BOARD_NEW_TASK_STATES } from "./new-task.machine";
import { machine as m_dialog, BOARD_DIALOG_STATES } from "./dialog.machine";
import { machine as m_channel, BOARD_CHANNEL_STATES } from "./channel.machine";
import { machine as m_embed, BOARD_EMBED_STATES } from "./embed.machine";
import { machine as m_fold, BOARD_FOLD_STATES } from "./fold.machine";
import { machine as m_sheet, BOARD_SHEET_STATES } from "./sheet.machine";
import { weightMetaMissingStates } from "../runtime";
import type { WeightMachine } from "../types";

const PREVIEW_STATES = ["default", "hover", "focus", "disabled", "loading", "empty", "error"];

const ROWS: Array<{
  meta: string;
  machine: WeightMachine<string, never>;
  states: readonly string[];
}> = [
  { meta: "./page.machine", machine: m_page as WeightMachine<string, never>, states: BOARD_PAGE_STATES },
  { meta: "./live.machine", machine: m_live as WeightMachine<string, never>, states: BOARD_LIVE_STATES },
  { meta: "./queue.machine", machine: m_queue as WeightMachine<string, never>, states: BOARD_QUEUE_STATES },
  { meta: "./task.machine", machine: m_task as WeightMachine<string, never>, states: BOARD_TASK_STATES },
  { meta: "./composer.machine", machine: m_composer as WeightMachine<string, never>, states: BOARD_COMPOSER_STATES },
  { meta: "./task-card.machine", machine: m_taskCard as WeightMachine<string, never>, states: BOARD_TASK_CARD_STATES },
  { meta: "./sync.machine", machine: m_sync as WeightMachine<string, never>, states: BOARD_SYNC_STATES },
  { meta: "./automation.machine", machine: m_automation as WeightMachine<string, never>, states: BOARD_AUTOMATION_STATES },
  { meta: "./new-task.machine", machine: m_newTask as WeightMachine<string, never>, states: BOARD_NEW_TASK_STATES },
  { meta: "./dialog.machine", machine: m_dialog as WeightMachine<string, never>, states: BOARD_DIALOG_STATES },
  { meta: "./channel.machine", machine: m_channel as WeightMachine<string, never>, states: BOARD_CHANNEL_STATES },
  { meta: "./embed.machine", machine: m_embed as WeightMachine<string, never>, states: BOARD_EMBED_STATES },
  { meta: "./fold.machine", machine: m_fold as WeightMachine<string, never>, states: BOARD_FOLD_STATES },
  { meta: "./sheet.machine", machine: m_sheet as WeightMachine<string, never>, states: BOARD_SHEET_STATES },
];

test("manifest: domain, unique ids, and one entry per machine", () => {
  expect(domainWeights.length).toBeGreaterThan(0);
  const ids = domainWeights.map((entry) => entry.id);
  expect(new Set(ids).size).toBe(ids.length);
  for (const entry of domainWeights) {
    expect(entry.domain).toBe("board");
    expect(entry.id.startsWith("board.")).toBe(true);
    expect(entry.title.length).toBeGreaterThan(0);
    expect(entry.machine.startsWith("./")).toBe(true);
    expect(entry.machine.endsWith(".machine")).toBe(true);
  }
  const machines = domainWeights.map((entry) => entry.machine).sort();
  expect(machines).toEqual(ROWS.map((row) => row.meta).sort());
});

test("manifest: every machine state maps to a PreviewStateId and the meta matches the machine states exactly", () => {
  for (const row of ROWS) {
    const entry = domainWeights.find((meta) => meta.machine === row.meta);
    expect(entry === undefined).toBe(false);
    if (!entry) continue;
    expect(row.machine.states).toEqual([...row.states]);
    expect(weightMetaMissingStates(entry, row.machine)).toEqual([]);
    expect(Object.keys(entry.states).sort()).toEqual([...row.states].sort());
    for (const preview of Object.values(entry.states)) {
      expect((PREVIEW_STATES as readonly string[]).includes(preview)).toBe(true);
    }
  }
});

test("manifest: negative control — a forged state is not mapped and a missing state is reported", () => {
  const entry = domainWeights[0]!;
  expect(entry.states["not-a-state"]).toBeUndefined();
  const truncated = { ...entry, states: {} };
  const missing = weightMetaMissingStates(truncated, m_page as WeightMachine<string, never>);
  expect(missing.length).toBe(BOARD_PAGE_STATES.length);
  expect(missing).toContain("permission");
});
