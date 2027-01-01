// The Weight state catalog for ComponentsPreview (#717, keel-ui-composition).
//
// Every registered Keel-Weight (`web/src/weights/<domain>/manifest.ts` via
// `weightRegistry()`) becomes one PreviewPanel catalog entry:
//   - `variants` are the machine states the Weight declares (each one selectable);
//   - `states` are the sg PreviewStateId values those states map to;
//   - a renderer keyed by Weight id draws the real production Weight; a domain
//     that has not shipped a preview adapter (`web/src/weights/<domain>/preview.tsx`)
//     gets an explicit metadata-only state face instead of a look-alike default.
//
// The kit and page/composite entries stay the existing `COMPONENTS_MANIFEST`
// entries, adapted onto PreviewPanel's seven states (extra states such as
// `press`/`success` ride as `state:<id>` variants so nothing is dropped).
import type { JSX } from "nsh";
import { Text, View } from "nsh";
import { Alert, Badge, Card, CardContent, Empty, Skeleton } from "../../src/ui/kit";
import type { IconName } from "../../src/ui/icons";
import { color, lineHeight, radius, space, typeScale, weight } from "../../src/ui/kit/tokens";
import {
  PREVIEW_STATES,
  type PreviewCatalogCategory,
  type PreviewCatalogEntry,
  type PreviewCatalogVariant,
  type PreviewRenderer,
  type PreviewStateId,
} from "../../src/ui/solid-glass";
import { weightRegistry, weightRegistryByDomain } from "../../src/weights/registry";
import type { WeightMeta } from "../../src/weights/types";
import { COMPONENTS_MANIFEST, PREVIEW_SECTIONS, PREVIEW_SOURCE_LABELS, type PreviewEntry } from "./preview-manifest";
import { EntryScenario } from "./components-canvas";
import { domainWeightRenderers } from "./weight-renderers.generated";

/** The seven panel tabs (solid-glass PreviewPanel PREVIEW_STATES). */
const PANEL_STATES: readonly PreviewStateId[] = PREVIEW_STATES;

/** Renderer props a per-domain adapter receives. `variantId` is the machine
 * state (one of `Object.keys(meta.states)`), `state` is the mapped PreviewPanel
 * tab. */
export type WeightPreviewRenderer = (props: { variantId: string; state: PreviewStateId }) => JSX.Element;

/** Marker category ids: kit/preview entries keep their review section, each
 * Weight domain gets its own rail group. */
export const WEIGHT_CATEGORY_PREFIX = "weight:";

export function weightCategoryId(domain: string): string {
  return `${WEIGHT_CATEGORY_PREFIX}${domain}`;
}

function isPanelState(value: string): value is PreviewStateId {
  return (PANEL_STATES as readonly string[]).includes(value);
}

/** The machine state a Weight entry should render for a panel (variant, state)
 * pair: the selected machine state when it maps to the selected tab, else the
 * first machine state that maps to that tab, else the selected machine state. */
export function resolveWeightMachineState(meta: WeightMeta, variantId: string, state: PreviewStateId): string {
  const states = Object.keys(meta.states);
  if (states.length === 0) return variantId || "";
  const chosen = states.includes(variantId) ? variantId : states[0];
  if (meta.states[chosen] === state || !isPanelState(meta.states[chosen] ?? "")) return chosen;
  const match = states.find((candidate) => meta.states[candidate] === state);
  return match ?? chosen;
}

/** What one Weight renderer saw at its previous bay render. The sg
 * PreviewPanel only reports the (variant, state) pair. Since `sg-v2.14.1`
 * (PR #216, issue jixoai/nsh-solid-glass#215) the panel has an opt-in
 * `syncStateToVariant` that ComponentsPreview enables, so a Variant pick with a
 * mapped `props.previewState` sets `variantId` and `stateId` to that mapped tab
 * in one update. The renderer still diffs consecutive pairs as the defensive
 * fallback for variants with no mapped/declared state (sg leaves the State tab
 * unchanged then) and for pins without the sync (#738 P1-5): a Variant-only
 * change moves `variantId` while the State tab stays stale; a State pick (or a
 * deep link / entry switch) changes `state` (or both). */
export type WeightPanelSelection = { readonly variantId: string; readonly state: PreviewStateId };

/** Whether a selector pair is a Variant-only pick: the variant moved and the
 * state tab stayed exactly where it was. With `syncStateToVariant` enabled a
 * normal Weight variant pick arrives as a both-axis change (the State tab
 * follows the mapped state); this branch covers the fallback cases above.
 *
 * Known limit (#738 P3, upstream jixoai/nsh-solid-glass#215): re-selecting the
 * SAME machine state after switching the State tab away (variant unchanged,
 * state changed) is indistinguishable from a State pick — the tab wins by
 * design. Even with sg's `syncStateToVariant`, nsh's Select reports `onChange`
 * only when the value changes (choosing the chosen item again only closes the
 * list), so the variant must be re-picked through a different value after
 * returning the tab to the variant's mapped state. */
export function isVariantOnlyChange(previous: WeightPanelSelection | null, current: WeightPanelSelection): boolean {
  return previous !== null && current.variantId !== previous.variantId && current.state === previous.state;
}

/** The machine state and the effective PreviewPanel state a Weight renders for
 * the next (variant, state) pair, given what it rendered last:
 * - a Variant-only pick (sg sync off, or the variant maps to an undeclared /
 *   missing state) renders that variant's machine state (the variant is the
 *   newest interaction; the State tab is stale until touched), and its
 *   effective panel state is the tab that machine state maps to;
 * - a State pick (or a both-axis change such as a deep link / entry switch /
 *   a synced Variant pick) keeps the tab-priority rule: the first machine
 *   state that maps to the selected tab wins over a stale variant;
 * - the first render (no previous pair) keeps the tab-priority rule, so the
 *   catalog's default-mapped-first ordering still lines up picker and face. */
export function resolveWeightSelection(
  meta: WeightMeta,
  previous: WeightPanelSelection | null,
  current: WeightPanelSelection,
): { readonly machineState: string; readonly panelState: PreviewStateId } {
  const tabResolved = resolveWeightMachineState(meta, current.variantId, current.state);
  if (!isVariantOnlyChange(previous, current)) return { machineState: tabResolved, panelState: current.state };
  const states = Object.keys(meta.states);
  const variantState = states.includes(current.variantId) ? current.variantId : tabResolved;
  const mapped = meta.states[variantState];
  const panelState = isPanelState(mapped ?? "") ? (mapped as PreviewStateId) : current.state;
  return { machineState: variantState, panelState };
}

/** Every state field is explicit: mapped tabs are declared live; a panel tab
 * the machine never maps gets a state-named explanation (never a default
 * look-alike). */
function weightEntry(meta: WeightMeta): PreviewCatalogEntry {
  const machineStates = Object.keys(meta.states);
  const mapped = [...new Set(Object.values(meta.states).filter((value): value is PreviewStateId => isPanelState(value)))];
  const declared = PANEL_STATES.filter((state) => mapped.includes(state));
  const explanations: Partial<Record<PreviewStateId, string>> = {};
  for (const state of PANEL_STATES) {
    if (declared.includes(state)) continue;
    explanations[state] = `${state} · 状态机（${machineStates.join("/") || "无"}）没有状态映射到 ${state}；不渲染替代状态。`;
  }
  const adapted = Boolean(domainWeightRenderers[meta.id]);
  // Order variants so the machine state mapped to the default tab comes first:
  // the panel selects the first variant and the `default` tab on mount, and
  // `resolveWeightMachineState` keeps a variant only when it maps to that tab.
  // With the default-mapped state first, the picker and the rendered face
  // agree on first paint (no `loading → loading` picker over a
  // `provider-editing → default` face).
  const defaultMapped = machineStates.filter((machineState) => meta.states[machineState] === "default");
  const orderedStates = [...defaultMapped, ...machineStates.filter((machineState) => !defaultMapped.includes(machineState))];
  const variants: PreviewCatalogVariant[] = orderedStates.map((machineState) => ({
    id: machineState,
    label: `${machineState} → ${meta.states[machineState]}`,
    props: { previewState: meta.states[machineState] },
  }));
  return {
    id: meta.id,
    name: meta.title,
    category: weightCategoryId(meta.domain),
    tags: ["weight", meta.domain, meta.id],
    summary: `Keel-Weight ${meta.id} · ${machineStates.length} 个状态机状态 · PreviewPanel 映射 ${mapped.join("/") || "无"}`,
    source: `web/src/weights/${meta.domain}/${meta.machine.replace(/^\.\//, "")}.ts`,
    renderedBy: adapted ? `web/src/weights/${meta.domain}/preview.tsx · ${meta.id}` : "generic Weight state face（该域生产适配器尚未提供）",
    covers: [meta.id],
    variants: variants.length > 0 ? variants : [{ id: "no-variants", label: "no-variants" }],
    states: declared,
    explanations,
    notes: `状态机状态 → PreviewPanel 态：${machineStates.map((machineState) => `${machineState}→${meta.states[machineState]}`).join("；") || "无"}`,
    runtimeNote: adapted ? undefined : `web/src/weights/${meta.domain}/preview.tsx 未提供；本条目只渲染真实元数据状态面，不冒充生产组件。`,
  };
}

/** The generic, honest state face for a Weight whose domain has no preview
 * adapter in this build: kit atoms + the real registry metadata + the selected
 * machine state. It never draws a fake product screen. */
export function GenericWeightFace(props: { meta: WeightMeta; machineState: string; panelState: PreviewStateId }) {
  const mapped = () => props.meta.states[props.machineState] ?? "—";
  const title = `${props.meta.title} · ${props.machineState}`;
  const body = (
    <View testID={`weight-generic-${props.meta.id}`} accessibilityLabel={`${props.meta.id} ${props.machineState} ${mapped()}`} style={{ width: "100%", maxWidth: 560, gap: space.md }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{props.meta.title}</Text>
        <Badge variant="secondary" label={props.meta.domain} />
        <Badge variant={mapped() === props.panelState ? "info" : "warning"} label={`${props.machineState} → ${mapped()}`} />
      </View>
      <Text testID={`weight-generic-${props.meta.id}-state`} style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {`状态机状态 ${props.machineState} · PreviewPanel 态 ${props.panelState} · 映射 ${mapped()}`}
      </Text>
      <If when={props.panelState === "loading"}>
        <Skeleton lines={3} accessibilityLabel={title} />
      </If>
      <If when={props.panelState === "empty"}>
        <Empty accessibilityLabel={title} icon="inbox" title={props.meta.title} description={`${props.machineState} 是状态机的空态。`} />
      </If>
      <If when={props.panelState === "error"}>
        <Alert variant="destructive" icon="alert" title={title} description={`${props.machineState} 映射到 error；真实文案由生产组件或域内 fixture 提供。`} />
      </If>
      <If when={props.panelState === "disabled"}>
        <Card>
          <CardContent>
            <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground }}>
              {`不可用态：${props.machineState}（PreviewPanel disabled）。`}
            </Text>
          </CardContent>
        </Card>
      </If>
      <Text testID={`weight-generic-${props.meta.id}-runtime`} style={{ fontSize: typeScale.xs, lineHeight: Math.round(typeScale.xs * lineHeight.normal), color: color.mutedForeground }}>
        {`真实状态面：web/src/weights/${props.meta.domain}/${props.meta.machine.replace(/^\.\//, "")}.ts 声明 ${Object.keys(props.meta.states).join("/")}；该域的生产 Weight 预览适配器不在本构建，未挂载生产组件。`}
      </Text>
    </View>
  );
  return <View style={{ width: "100%", alignItems: "center", justifyContent: "center" }}>{body}</View>;
}

/** A renderer for one Weight entry: the domain adapter when present, else the
 * generic state face. `variantId` is the machine state; `state` the tab.
 * The closure remembers the previous (variant, state) pair the bay rendered so
 * a Variant-only pick resolves to that variant's machine state (#738 P1-5
 * fallback; with sg-v2.14.1 `syncStateToVariant` enabled by ComponentsPreview a
 * mapped Variant pick also moves the State tab, and tab priority resolves the
 * same variant). An entry switch remounts the bay with the new entry's first
 * variant / default tab (a both-axis or first-paint pair), so the closure
 * never carries a stale variant across entries; a re-selected identical
 * variant after a State tab change is a State pick (tab priority) — upstream
 * jixoai/nsh-solid-glass#215. */
function weightRendererFor(meta: WeightMeta): WeightPreviewRenderer {
  const adapter = domainWeightRenderers[meta.id];
  let previous: WeightPanelSelection | null = null;
  return (props) => {
    const current: WeightPanelSelection = { variantId: props.variantId, state: props.state };
    const { machineState, panelState } = resolveWeightSelection(meta, previous, current);
    previous = current;
    if (adapter) return <>{adapter({ variantId: machineState, state: panelState })}</>;
    return <GenericWeightFace meta={meta} machineState={machineState} panelState={panelState} />;
  };
}

/** Map a non-Weight PreviewEntry onto the panel's seven states. States the
 * kit manifest declares outside the seven (press / success / permission-denied
 * / expired) stay selectable as `state:<id>` variant rows, rendered through
 * the same EntryScenario path. */
function manifestEntryFor(entry: PreviewEntry): PreviewCatalogEntry {
  const supportOf = (state: string) => (entry.support as Record<string, { supported: boolean } | undefined> | undefined)?.[state];
  const declared = PANEL_STATES.filter((state) => supportOf(state)?.supported === true);
  const extras = (Object.keys(entry.support ?? {}) as Array<keyof typeof entry.support>)
    .filter((state) => !isPanelState(String(state)) && entry.support[state]?.supported === true)
    .map((state) => String(state));
  const variants: PreviewCatalogVariant[] = [
    ...entry.variants.map((variant) => ({ id: variant.id, label: variant.id })),
    ...extras.map((state) => ({ id: `state:${state}`, label: `state:${state}` })),
  ];
  const explanations: Partial<Record<PreviewStateId, string>> = {};
  for (const state of PANEL_STATES) {
    if (declared.includes(state)) continue;
    const support = supportOf(state) as { supported: boolean; explanation?: string } | undefined;
    explanations[state] = support && !support.supported
      ? (support.explanation ?? `${state} · ${entry.name} 未声明 ${state} 场景；不渲染替代状态。`)
      : `${state} · ${entry.name} 未声明 ${state} 场景；不渲染替代状态。`;
  }
  return {
    id: entry.id,
    name: entry.name,
    category: entry.section,
    tags: [entry.source, entry.category, ...(entry.tags ?? [])],
    summary: entry.note ?? `${PREVIEW_SOURCE_LABELS[entry.source]} · ${entry.category}`,
    source: entry.source === "kit" ? "web/src/ui/kit" : "web/kit/preview",
    renderedBy: `EntryScenario · ${PREVIEW_SOURCE_LABELS[entry.source]}`,
    covers: [entry.id],
    variants: variants.length > 0 ? variants : [{ id: "no-variants", label: "no-variants" }],
    states: declared,
    explanations,
    notes: entry.source === "kit" ? "Kit entry: real atom from web/src/ui/kit rendered by EntryScenario." : entry.note,
  };
}

function manifestRendererFor(entry: PreviewEntry, options: { previewRegistry?: Record<string, unknown>; overlayOpen?: (id: string) => boolean | undefined }): PreviewRenderer {
  return (props) => {
    const stateVariant = props.variantId.startsWith("state:") ? props.variantId.slice("state:".length) : null;
    return (
      <EntryScenario
        entry={entry}
        options={{
          stateId: () => stateVariant ?? props.state,
          variantId: () => (stateVariant ? entry.variants[0]?.id ?? "no-variants" : props.variantId),
          previewRegistry: options.previewRegistry,
          overlayOpen: () => options.overlayOpen?.(entry.id),
        }}
      />
    );
  };
}

export type PreviewCatalog = {
  readonly entries: readonly PreviewCatalogEntry[];
  readonly categories: readonly PreviewCatalogCategory[];
  readonly renderers: Readonly<Record<string, PreviewRenderer>>;
  readonly weightMeta: Readonly<Record<string, WeightMeta>>;
};

const DOMAIN_ICONS: Record<string, IconName> = {
  example: "spark",
  "workspace-chat": "message",
  "workspace-nav": "panel",
  books: "file",
  settings: "settings",
  board: "inbox",
  preview: "layers",
};

/** Build the complete PreviewPanel catalog: pages/composites/components from
 * the existing manifest plus every registered Weight domain from the registry.
 * Pure data + functions; safe to call on every render/import. */
export function buildPreviewCatalog(options: { previewRegistry?: Record<string, unknown>; overlayOpen?: (id: string) => boolean | undefined } = {}): PreviewCatalog {
  const sectionCategories: PreviewCatalogCategory[] = PREVIEW_SECTIONS.map((section) => ({
    id: section.id,
    label: section.label,
    icon: section.id === "pages" ? "file" : section.id === "composites" ? "blocks" : "layers",
  }));
  const domainEntries = weightRegistryByDomain().map((domainEntry) => ({
    domain: domainEntry.module.replace(/^\.\//, "").replace(/\/manifest$/, ""),
    weights: domainEntry.weights,
  }));
  const weightCategories: PreviewCatalogCategory[] = domainEntries
    .filter((entry) => entry.weights.length > 0)
    .map((entry) => ({
      id: weightCategoryId(entry.domain),
      label: `Weights · ${entry.domain}`,
      icon: DOMAIN_ICONS[entry.domain] ?? "spark",
    }));
  const categories: PreviewCatalogCategory[] = [...sectionCategories, ...weightCategories];
  const manifestEntries = COMPONENTS_MANIFEST.map(manifestEntryFor);
  const weights = weightRegistry();
  const weightEntries = weights.map(weightEntry);
  const renderers: Record<string, PreviewRenderer> = {};
  for (const entry of COMPONENTS_MANIFEST) {
    renderers[entry.id] = manifestRendererFor(entry, options);
  }
  const weightMeta: Record<string, WeightMeta> = {};
  for (const meta of weights) {
    weightMeta[meta.id] = meta;
    const render = weightRendererFor(meta);
    renderers[meta.id] = ({ variantId, state }) => render({ variantId, state });
  }
  return { entries: [...manifestEntries, ...weightEntries], categories, renderers, weightMeta };
}
