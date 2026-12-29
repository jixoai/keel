// Table-driven tests for the per-Weight pure machines (issue #717, doctrine
// contract from PR #720). Every machine module is `import type` only; these
// tests drive states/events directly including error/denied/queue/stream and
// the decision-answered path. A negative control proves a flipped expectation
// fails.
import { expect, test } from "nsh/test";
import { machine as conversation } from "./conversation.machine";
import { machine as composer } from "./composer.machine";
import { machine as approval } from "./approval-card.machine";
import { machine as messages } from "./messages.machine";
import { machine as turnRow } from "./turn-row.machine";
import { machine as attachment } from "./attachment-row.machine";
import { machine as commandForm } from "./command-form.machine";
import { machine as commandMenu } from "./composer-commands.machine";
import { machine as modelPicker } from "./model-picker.machine";
import { machine as dock } from "./conversation-dock.machine";
import { machine as queue } from "./queue-preview.machine";
import { machine as banner } from "./turn-error-banner.machine";

test("negative control: a flipped transition expectation is rejected", () => {
  const step = commandForm.transition("editing", { type: "execute" });
  expect(step.state).toBe("editing");
  let threw = false;
  try {
    expect(step.state as string).toBe("closed");
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
});

test("conversation machine: draft/loading/ready + scroll/paging effects", () => {
  expect(conversation.transition("empty", { type: "facts", activeSession: false, snapshotLoaded: false, rowCount: 0 }).state).toBe("empty");
  expect(conversation.transition("empty", { type: "facts", activeSession: true, snapshotLoaded: false, rowCount: 0 }).state).toBe("loading");
  expect(conversation.transition("loading", { type: "facts", activeSession: true, snapshotLoaded: true, rowCount: 0 }).state).toBe("empty");
  expect(conversation.transition("empty", { type: "facts", activeSession: true, snapshotLoaded: true, rowCount: 4 }).state).toBe("ready");
  expect(conversation.transition("ready", { type: "jump-end" }).effects).toEqual([{ type: "scroll-end" }]);
  expect(conversation.transition("ready", { type: "page", direction: -1 }).effects).toEqual([{ type: "page-back" }]);
  expect(conversation.transition("ready", { type: "sentinel", headVisible: true, tailVisible: false, hasOlder: true, hasNewer: false }).effects).toEqual([{ type: "load-head" }]);
  expect(conversation.transition("ready", { type: "sentinel", headVisible: false, tailVisible: false, hasOlder: true, hasNewer: false }).effects ?? []).toEqual([]);
});

test("messages machine: empty/loading/streaming/ready and sentinel guards", () => {
  expect(messages.transition("empty", { type: "facts", rowCount: 0, loadingOlder: false, loadingNewer: false, streaming: false }).state).toBe("empty");
  expect(messages.transition("empty", { type: "facts", rowCount: 2, loadingOlder: true, loadingNewer: false, streaming: false }).state).toBe("loading-older");
  expect(messages.transition("ready", { type: "facts", rowCount: 2, loadingOlder: false, loadingNewer: true, streaming: false }).state).toBe("loading-newer");
  expect(messages.transition("ready", { type: "facts", rowCount: 2, loadingOlder: false, loadingNewer: false, streaming: true }).state).toBe("streaming");
  expect(messages.transition("ready", { type: "facts", rowCount: 2, loadingOlder: false, loadingNewer: false, streaming: false }).state).toBe("ready");
  expect(messages.transition("ready", { type: "sentinel", headVisible: false, tailVisible: true, hasOlder: false, hasNewer: true }).effects).toEqual([{ type: "load-tail" }]);
});

test("turn-row machine: synthetic/waiting/streaming/running/interrupted/failed/completed", () => {
  const facts = { status: "running" as const, visibleInputCount: 1, maintenanceOnly: false, isLastRunning: true, waiting: false, hasPartial: true };
  expect(turnRow.transition("completed", { type: "facts", ...facts, visibleInputCount: 0, maintenanceOnly: true }).state).toBe("synthetic");
  expect(turnRow.transition("running", { type: "facts", ...facts, waiting: true }).state).toBe("waiting");
  expect(turnRow.transition("running", { type: "facts", ...facts }).state).toBe("streaming");
  expect(turnRow.transition("streaming", { type: "facts", ...facts, hasPartial: false }).state).toBe("running");
  expect(turnRow.transition("running", { type: "facts", ...facts, status: "interrupted" }).state).toBe("interrupted");
  expect(turnRow.transition("running", { type: "facts", ...facts, status: "failed" }).state).toBe("failed");
  expect(turnRow.transition("running", { type: "facts", ...facts, status: "completed" }).state).toBe("completed");
});

test("approval-card machine: open/paused/expired/submitting/readonly/conflict/answered/timeout/cancelled and denied paths", () => {
  const facts = { status: "open" as const, paused: false, expired: false, submitting: false, readOnly: false, conflict: false };
  expect(approval.transition("open", { type: "facts", ...facts, status: "answered" }).state).toBe("answered");
  expect(approval.transition("open", { type: "facts", ...facts, status: "timeout" }).state).toBe("timeout");
  expect(approval.transition("open", { type: "facts", ...facts, status: "cancelled" }).state).toBe("cancelled");
  expect(approval.transition("open", { type: "facts", ...facts, readOnly: true }).state).toBe("readonly");
  expect(approval.transition("open", { type: "facts", ...facts, expired: true }).state).toBe("expired");
  expect(approval.transition("open", { type: "facts", ...facts, submitting: true }).state).toBe("submitting");
  expect(approval.transition("open", { type: "facts", ...facts, conflict: true }).state).toBe("conflict");
  expect(approval.transition("open", { type: "facts", ...facts, paused: true }).state).toBe("paused");
  expect(approval.transition("open", { type: "answer", decisionId: "d", optionId: "approve" })).toEqual({
    state: "submitting",
    effects: [{ type: "answer", detail: "approve" }],
  });
  expect(approval.transition("paused", { type: "answer", decisionId: "d", optionId: "approve" }).state).toBe("submitting");
  expect(approval.transition("conflict", { type: "answer", decisionId: "d", optionId: "approve" }).state).toBe("submitting");
  for (const locked of ["answered", "timeout", "cancelled", "readonly", "expired", "submitting"] as const) {
    const step = approval.transition(locked, { type: "answer", decisionId: "d", optionId: "approve" });
    expect(step.state).toBe(locked);
    expect(step.error).toBe("locked");
  }
  expect(approval.transition("open", { type: "submit-prompt", decisionId: "d", text: "  " }).error).toBe("empty-prompt");
  expect(approval.transition("open", { type: "pause", decisionId: "d", sessionId: "s" })).toEqual({
    state: "paused",
    effects: [{ type: "adjust-deadline", detail: "pause" }],
  });
  expect(approval.transition("open", { type: "resume", decisionId: "d", sessionId: "s" }).error).toBe("not-paused");
  expect(approval.transition("paused", { type: "resume", decisionId: "d", sessionId: "s" }).effects).toEqual([
    { type: "adjust-deadline", detail: "resume" },
  ]);
});

test("composer machine: disabled/stopping/sending/busy/idle and denied submit/stop", () => {
  const facts = { enabled: true, send: true, readOnly: false, busy: false, stopping: false, sending: false, commandSubmitting: false, hasContent: false, guide: true, mode: "queue" as const };
  expect(composer.transition("idle-empty", { type: "facts", ...facts, enabled: false }).state).toBe("disabled");
  expect(composer.transition("idle-empty", { type: "facts", ...facts, stopping: true }).state).toBe("stopping");
  expect(composer.transition("idle-empty", { type: "facts", ...facts, sending: true }).state).toBe("sending");
  expect(composer.transition("idle-empty", { type: "facts", ...facts, busy: true, mode: "queue" }).state).toBe("busy-queue");
  expect(composer.transition("busy-queue", { type: "facts", ...facts, busy: true, mode: "guide" }).state).toBe("busy-guide");
  expect(composer.transition("busy-queue", { type: "facts", ...facts, busy: true, mode: "guide", guide: false }).state).toBe("busy-queue");
  expect(composer.transition("idle-empty", { type: "facts", ...facts, hasContent: true }).state).toBe("idle-ready");
  expect(composer.transition("idle-empty", { type: "facts", ...facts }).state).toBe("idle-empty");
  expect(composer.transition("idle-ready", { type: "submit" })).toEqual({ state: "idle-ready", effects: [{ type: "submit" }] });
  expect(composer.transition("disabled", { type: "submit" }).error).toBe("cannot-submit");
  expect(composer.transition("sending", { type: "submit" }).error).toBe("cannot-submit");
  expect(composer.transition("busy-queue", { type: "stop" }).effects).toEqual([{ type: "stop" }]);
  expect(composer.transition("idle-empty", { type: "stop" }).error).toBe("cannot-stop");
  expect(composer.transition("idle-empty", { type: "mode", mode: "guide" }).effects).toEqual([{ type: "set-mode", detail: "guide" }]);
});

test("queue / dock / banner / command menu / form / model picker machines", () => {
  expect(queue.transition("hidden", { type: "facts", hasQueued: false, hasFrozen: false }).state).toBe("hidden");
  expect(queue.transition("hidden", { type: "facts", hasQueued: true, hasFrozen: false }).state).toBe("queued");
  expect(queue.transition("queued", { type: "facts", hasQueued: true, hasFrozen: true }).state).toBe("frozen");
  expect(dock.transition("hidden", { type: "facts", frozen: true, composerShown: true, bannersVisible: true }).state).toBe("frozen");
  expect(dock.transition("frozen", { type: "facts", frozen: false, composerShown: true, bannersVisible: true }).state).toBe("composer");
  expect(dock.transition("composer", { type: "facts", frozen: false, composerShown: false, bannersVisible: true }).state).toBe("banners");
  expect(dock.transition("banners", { type: "facts", frozen: false, composerShown: false, bannersVisible: false }).state).toBe("hidden");
  expect(banner.transition("hidden", { type: "facts", visible: true, detailOpen: false }).state).toBe("shown");
  expect(banner.transition("shown", { type: "toggle-detail" }).state).toBe("detail-open");
  expect(banner.transition("hidden", { type: "toggle-detail" }).error).toBe("hidden");
  expect(banner.transition("detail-open", { type: "dismiss" }).state).toBe("hidden");

  const menuFacts = { loading: false, error: null, hasCatalog: true, catalogCount: 2, matchCount: 1 };
  expect(commandMenu.transition("empty", { type: "facts", ...menuFacts, loading: true, hasCatalog: false, catalogCount: 0, matchCount: 0 }).state).toBe("loading");
  expect(commandMenu.transition("loading", { type: "facts", ...menuFacts, error: "boom" }).state).toBe("error");
  expect(commandMenu.transition("error", { type: "facts", ...menuFacts, catalogCount: 0, matchCount: 0 }).state).toBe("empty");
  expect(commandMenu.transition("empty", { type: "facts", ...menuFacts, matchCount: 0 }).state).toBe("nomatch");
  expect(commandMenu.transition("nomatch", { type: "facts", ...menuFacts }).state).toBe("ready");
  expect(commandMenu.transition("ready", { type: "pick", name: "compact", available: true, busy: false }).effects).toEqual([{ type: "pick", detail: "compact" }]);
  expect(commandMenu.transition("ready", { type: "pick", name: "compact", available: false, busy: false }).error).toBe("unavailable");
  expect(commandMenu.transition("error", { type: "retry" }).effects).toEqual([{ type: "retry" }]);

  const formFacts = { open: true, fieldErrors: 0, error: "", executing: false };
  expect(commandForm.transition("closed", { type: "facts", ...formFacts, open: false }).state).toBe("closed");
  expect(commandForm.transition("closed", { type: "facts", ...formFacts, fieldErrors: 1 }).state).toBe("invalid");
  expect(commandForm.transition("invalid", { type: "facts", ...formFacts, error: "denied" }).state).toBe("error");
  expect(commandForm.transition("error", { type: "facts", ...formFacts, executing: true }).state).toBe("executing");
  expect(commandForm.transition("executing", { type: "execute" }).error).toBe("not-editing");
  expect(commandForm.transition("editing", { type: "cancel" }).effects).toEqual([{ type: "cancel" }]);

  const pickerFacts = { open: true, switching: false, pendingConfirm: false, registryLoaded: true, registryError: "", selectableCount: 2 };
  expect(modelPicker.transition("closed", { type: "open" }).effects).toEqual([{ type: "load-registry" }]);
  expect(modelPicker.transition("closed", { type: "facts", ...pickerFacts, open: false }).state).toBe("closed");
  expect(modelPicker.transition("open", { type: "facts", ...pickerFacts, registryLoaded: false }).state).toBe("loading");
  expect(modelPicker.transition("loading", { type: "facts", ...pickerFacts, registryError: "down", selectableCount: 0 }).state).toBe("error");
  expect(modelPicker.transition("error", { type: "facts", ...pickerFacts, selectableCount: 0 }).state).toBe("empty");
  expect(modelPicker.transition("empty", { type: "facts", ...pickerFacts, pendingConfirm: true }).state).toBe("surface-confirm");
  expect(modelPicker.transition("surface-confirm", { type: "facts", ...pickerFacts, switching: true }).state).toBe("switching");
  expect(modelPicker.transition("open", { type: "select", modelId: "m", providerId: "p" }).effects).toEqual([{ type: "select", detail: "p/m" }]);
  expect(modelPicker.transition("loading", { type: "select", modelId: "m", providerId: "p" }).error).toBe("not-selectable");
  expect(modelPicker.transition("open", { type: "confirm-switch" }).error).toBe("no-pending-switch");
  expect(modelPicker.transition("surface-confirm", { type: "confirm-switch" })).toEqual({
    state: "switching",
    effects: [{ type: "confirm-switch" }],
  });
  expect(modelPicker.transition("surface-confirm", { type: "cancel-switch" })).toEqual({
    state: "open",
    effects: [{ type: "cancel-switch" }],
  });
});

test("attachment-row machine: five states, thumbnail states, denied download", () => {
  const facts = { status: "ready" as "loading" | "ready" | "forbidden" | "error", access: "ok" as "checking" | "ok" | "forbidden" | "error", isImage: false, hasThumbSource: false, thumbLoaded: false, thumbFailed: false };
  expect(attachment.transition("ready", { type: "facts", ...facts, status: "loading" }).state).toBe("loading");
  expect(attachment.transition("loading", { type: "facts", ...facts, status: "forbidden" }).state).toBe("forbidden");
  expect(attachment.transition("forbidden", { type: "facts", ...facts, status: "error" }).state).toBe("error");
  expect(attachment.transition("error", { type: "facts", ...facts, access: "forbidden" }).state).toBe("file-forbidden");
  expect(attachment.transition("ready", { type: "facts", ...facts, isImage: true, hasThumbSource: true, access: "checking" }).state).toBe("thumb-pending");
  expect(attachment.transition("thumb-pending", { type: "facts", ...facts, isImage: true, hasThumbSource: true, thumbLoaded: true }).state).toBe("thumb-ready");
  expect(attachment.transition("thumb-ready", { type: "facts", ...facts, isImage: true, hasThumbSource: true, thumbFailed: true }).state).toBe("thumb-failed");
  expect(attachment.transition("thumb-failed", { type: "facts", ...facts, isImage: true, thumbFailed: true }).state).toBe("thumb-failed");
  expect(attachment.transition("ready", { type: "facts", ...facts, isImage: true }).state).toBe("thumb-none");
  expect(attachment.transition("ready", { type: "download", fileId: "f" }).effects).toEqual([{ type: "download", detail: "f" }]);
  expect(attachment.transition("file-forbidden", { type: "download", fileId: "f" }).error).toBe("denied");
  expect(attachment.transition("ready", { type: "open-result", opened: false, note: "no app" }).effects).toEqual([{ type: "note", detail: "no app" }]);
});
