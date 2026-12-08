// The probe's capability rows, as the Add Provider flow reads them (change
// keel-provider-probe-capabilities, issue #76). Pure derivations only: this
// module performs no IO and holds no state, so the rules are pinned without
// rendering and the screen stays a composition.
//
// Three jobs:
//  1. find a model's discovered row and render its facts/source in the reader's
//     words (never as a raw token);
//  2. hold an editable draft of those six facts and diff it into the sparse
//     model-config patch the document layer accepts (only the groups the
//     reader changed, nothing invented);
//  3. keep the "no parameters discovered" state explicit, so an unrecognized
//     model is shown as such and never as a fabricated capability.

import {
  REASONING_LEVELS,
  applyModelMetadata,
  formatTokens,
  normalizeReasoningLevels,
} from "./model-catalog";
import type { ProbeModelSource, ProbeModelView, ProviderProbeView } from "./contract";

/** One model's editable capability facts. `undefined` on a limit is "未声明"
 * (the reader blanked it); the other groups are real booleans/toggles. */
export interface ProbeCapabilityDraft {
  contextWindow?: number;
  maxOutputTokens?: number;
  supportsReasoning: boolean;
  reasoningLevels: string[];
  supportsImage: boolean;
  supportsTools: boolean;
}

/** A model reference resolved against a probe's discovered entries: the wire id
 * a request must carry, and how the reference matched ("id" or
 * "display_name"). */
export interface ResolvedProbeReference {
  modelId: string;
  /** "id": the reference was already the wire id. "display_name": the reader
   * typed the upstream's human label (`free` for the id `group/free`). */
  matchedBy: "id" | "display_name";
}

/** Resolve a typed model reference onto one discovered entry (issue #82).
 *
 * The wire identity is the id: a saved `modelIds` entry, a selection fact and
 * the request body all carry the id `/models` answered. An upstream may serve
 * the id `group/free` under the label `free`; a reader who types the label must
 * still save the id. The order is exact id, case-insensitive id, exact display
 * name, then case-insensitive display name. A label several entries share is
 * ambiguous (`null` ambiguous=false, matched=null): the caller must ask for the
 * id instead of guessing. A reference that matches nothing answers null with
 * ambiguous=false. */
export function resolveProbeReference(
  probe: ProviderProbeView | undefined,
  reference: string,
): { matched: ResolvedProbeReference | null; ambiguous: boolean } {
  const trimmed = reference.trim();
  if (!probe || !trimmed) return { matched: null, ambiguous: false };
  // A server that answers only `models` (no `modelDetails`) has no label to
  // resolve: the id list is still the exact set the probe answered, so an id
  // reference resolves against it and a label reference does not. This is the
  // one allowed compatibility shim — a pure id lookup over the wire's own id
  // list, no fabricated row (never a label invented from an id).
  const rows: ProbeModelView[] =
    (probe.modelDetails ?? []).length > 0
      ? probe.modelDetails ?? []
      : (probe.models ?? []).map((modelId) => ({
          modelId,
          contextWindow: 0,
          maxOutputTokens: 0,
          supportsReasoning: false,
          reasoningLevels: [],
          supportsImage: false,
          supportsTools: false,
          source: "heuristic" as const,
        }));
  const ids = [
    (row: ProbeModelView) => row.modelId === trimmed,
    (row: ProbeModelView) => row.modelId.toLowerCase() === trimmed.toLowerCase(),
  ];
  for (const accept of ids) {
    const matches = rows.filter(accept);
    if (matches.length === 1) return { matched: { modelId: matches[0].modelId, matchedBy: "id" }, ambiguous: false };
    if (matches.length > 1) return { matched: null, ambiguous: true };
  }
  const names = [
    (row: ProbeModelView) => row.displayName === trimmed,
    (row: ProbeModelView) => (row.displayName ?? "").toLowerCase() === trimmed.toLowerCase(),
  ];
  for (const accept of names) {
    const matches = rows.filter((row) => (row.displayName ?? "") !== "" && accept(row));
    if (matches.length === 1) {
      return { matched: { modelId: matches[0].modelId, matchedBy: "display_name" }, ambiguous: false };
    }
    if (matches.length > 1) return { matched: null, ambiguous: true };
  }
  return { matched: null, ambiguous: false };
}

/** The label a reader sees for a discovered model: the upstream's display name
 * when it published one, else the id. The id stays the identity (a tooltip or
 * mono line carries it beside the label). */
export function probeModelLabel(row: ProbeModelView | null, modelId: string): string {
  const name = row?.displayName?.trim();
  return name && name.length > 0 ? name : modelId;
}

/** Whether a discovery query matches one model's id or its published label.
 * The model step filters on both: a reader who knows the model as `free` finds
 * `group/free` without typing the wire identity. */
export function probeModelMatchesQuery(
  row: ProbeModelView | null,
  modelId: string,
  query: string,
): boolean {
  const needle = query.trim().toLowerCase();
  if (!needle) return true;
  return modelId.toLowerCase().includes(needle) || (row?.displayName ?? "").toLowerCase().includes(needle);
}

/** The probe row for one model id, or null when the probe answered no facts
 * for it (a manual model, or an older server that sent only `models`). */
export function probeRowOf(
  probe: ProviderProbeView | undefined,
  modelId: string,
): ProbeModelView | null {
  const id = modelId.trim();
  if (!probe || !id) return null;
  for (const row of probe.modelDetails ?? []) {
    if (row.modelId === id) return row;
  }
  return null;
}

const SOURCE_LABELS: Record<string, string> = {
  user: "已配置",
  upstream: "上游探测",
  catalog: "内置目录",
  heuristic: "未识别",
};

/** The source in the reader's words. An unknown token (a newer server's
 * vocabulary) is shown as 未识别 rather than as the raw token: the UI never
 * invents a stronger claim than it can verify. */
export function probeSourceLabel(source: ProbeModelSource | string | undefined): string {
  if (!source) return SOURCE_LABELS.heuristic;
  return SOURCE_LABELS[source] ?? SOURCE_LABELS.heuristic;
}

/** A one-line explanation of what the label means. */
export function probeSourceHint(source: ProbeModelSource | string | undefined): string {
  switch (source) {
    case "user":
      return "配置里已经为这个模型声明过能力，保存后按它执行。";
    case "upstream":
      return "这一行有上游发布的参数；上游没发布的组由内置目录或保守默认补全（来源只标最强层）。";
    case "catalog":
      return "上游没发布参数，这里用的是内置目录对同名模型的记录。";
    default:
      return "上游和内置目录都没有这个模型的参数；下面是保守默认值，请按实际能力修改。";
  }
}

/** The row's facts in the reader's words: `128K 上下文 · 8K 输出 · 工具 ·
 * 图片 · 思考 low–high`. An undiscovered model says so and nothing more. */
export function probeCapabilitySummary(row: ProbeModelView | null): string {
  if (!row) return "未探测到参数";
  const parts: string[] = [];
  if (row.contextWindow > 0) parts.push(`${formatTokens(row.contextWindow)} 上下文`);
  if (row.maxOutputTokens > 0) parts.push(`${formatTokens(row.maxOutputTokens)} 输出`);
  if (row.supportsTools) parts.push("工具");
  if (row.supportsImage) parts.push("图片");
  if (row.supportsReasoning) {
    const levels = normalizeReasoningLevels(row.reasoningLevels);
    parts.push(levels.length > 0 ? `思考 ${levels.join("/")}` : "思考");
  }
  return parts.length > 0 ? parts.join(" · ") : "未探测到参数";
}

/** The draft the editor opens with: the probe row's facts, or an empty one for
 * a model the probe did not describe (the reader fills what they know). */
export function draftOfProbeRow(row: ProbeModelView | null): ProbeCapabilityDraft {
  if (!row) {
    return { supportsReasoning: false, reasoningLevels: [], supportsImage: false, supportsTools: false };
  }
  return {
    contextWindow: row.contextWindow > 0 ? row.contextWindow : undefined,
    maxOutputTokens: row.maxOutputTokens > 0 ? row.maxOutputTokens : undefined,
    supportsReasoning: row.supportsReasoning,
    reasoningLevels: normalizeReasoningLevels(row.reasoningLevels),
    supportsImage: row.supportsImage,
    supportsTools: row.supportsTools,
  };
}

/** Whether the draft states any fact at all. An all-empty draft writes nothing. */
export function draftHasFacts(draft: ProbeCapabilityDraft): boolean {
  return (
    draft.contextWindow !== undefined ||
    draft.maxOutputTokens !== undefined ||
    draft.supportsReasoning ||
    draft.supportsImage ||
    draft.supportsTools
  );
}

/** The sparse `providerModelRules[].config` patch for one model: only the
 * groups whose value differs from the probe row the form opened with.
 *
 * A blanked limit is `null` (merge-patch "clear", the lower layer's value must
 * not reappear); a reasoning toggle-off is the single `off` level, so the model
 * stays executable (an empty values array is the resolver's "incomplete"
 * state). The per-level request patches are intentionally empty: the runtime
 * levels' wire patches come from the catalog's api-type layer, and this editor
 * does not edit them. */
export function capabilityPatch(
  before: ProbeModelView | null,
  after: ProbeCapabilityDraft,
): Record<string, unknown> {
  const seed = draftOfProbeRow(before);
  const properties: Record<string, unknown> = {};
  if (after.contextWindow !== seed.contextWindow) {
    properties.contextWindow = after.contextWindow ?? null;
  }
  if (after.supportsImage !== seed.supportsImage) {
    properties.inputFormat = { image: after.supportsImage };
  }
  if (after.supportsTools !== seed.supportsTools) {
    properties.supportsToolCall = after.supportsTools;
  }
  const config: Record<string, unknown> = {};
  if (Object.keys(properties).length > 0) config.properties = properties;

  const options: Record<string, unknown> = {};
  if (after.maxOutputTokens !== seed.maxOutputTokens) {
    options.maxOutputTokens = { max: after.maxOutputTokens ?? null };
  }
  const beforeLevels = effectiveReasoningLevels(seed);
  const afterLevels = effectiveReasoningLevels(after);
  if (beforeLevels.join(",") !== afterLevels.join(",")) {
    const map: Record<string, Record<string, unknown>> = {};
    for (const level of afterLevels) map[level] = {};
    options.reasoningLevel = { values: afterLevels, map };
  }
  if (Object.keys(options).length > 0) config.options = options;
  return config;
}

/** The executable level set of a draft. "No reasoning" is expressed as the
 * single `off` level (an empty values array is the resolver's incomplete
 * state); a model that supports reasoning without naming levels reads the same
 * way, because the document cannot express "thinking on" without a level. */
function effectiveReasoningLevels(draft: ProbeCapabilityDraft): string[] {
  if (!draft.supportsReasoning) return ["off"];
  const levels = normalizeReasoningLevels(draft.reasoningLevels);
  return levels.length > 0 ? levels : ["off"];
}

/** Apply the reader's edits for the given (providerId, modelId) pairs to a
 * document: each edited pair becomes one exact `providerModelRules` entry.
 * A pair with no config change writes nothing (an untouched form is a no-op).
 *
 * The composition is `applyModelMetadata`'s: one implementation owns the
 * "patch over an existing rule" semantics (a stored rule's null is preserved,
 * so a cleared field cannot silently re-inherit a lower layer). */
export function applyCapabilityEdits(
  document: Record<string, unknown>,
  providerId: string,
  edits: ReadonlyArray<{ modelId: string; before: ProbeModelView | null; after: ProbeCapabilityDraft }>,
): Record<string, unknown> {
  const id = providerId.trim();
  if (!id) return document;
  let next = document;
  let changed = false;
  for (const edit of edits) {
    const modelId = edit.modelId.trim();
    const patch = capabilityPatch(edit.before, edit.after);
    if (!modelId || Object.keys(patch).length === 0) continue;
    next = applyModelMetadata(next, id, modelId, patch);
    changed = true;
  }
  return changed ? next : document;
}

/** The reasoning levels the editor offers, ascending (the runtime vocabulary). */
export const CAPABILITY_REASONING_LEVELS = REASONING_LEVELS;

/** One line describing the draft the reader is editing (the live preview). */
export function capabilityDraftSummary(draft: ProbeCapabilityDraft): string {
  const parts: string[] = [];
  if (draft.contextWindow !== undefined) parts.push(`${formatTokens(draft.contextWindow)} 上下文`);
  if (draft.maxOutputTokens !== undefined) parts.push(`${formatTokens(draft.maxOutputTokens)} 输出`);
  if (draft.supportsTools) parts.push("工具");
  if (draft.supportsImage) parts.push("图片");
  if (draft.supportsReasoning) {
    const levels = normalizeReasoningLevels(draft.reasoningLevels);
    parts.push(levels.length > 0 ? `思考 ${levels.join("/")}` : "思考");
  }
  return parts.length > 0 ? parts.join(" · ") : "未声明参数";
}
