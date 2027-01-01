// Weight catalog contract (#717, keel-ui-composition): the ComponentsPreview
// catalog is built from `weightRegistry()` at runtime, not a copied list. Each
// WeightMeta becomes one PreviewPanel entry whose variants are its machine
// states and whose `states` are the mapped PreviewStateId tabs; an unmapped
// tab gets an explicit explanation instead of a look-alike default. Kit/page
// entries keep their manifest behavior, with extra states preserved as
// `state:<id>` variants.
import { expect, test } from "nsh/test";
import { PREVIEW_STATES as PANEL_STATES } from "../../src/ui/solid-glass";
import { weightRenderers as exampleWeightRenderers } from "../../src/weights/example/preview";
import { domainWeightRenderers, weightRendererDomains } from "./weight-renderers.generated";
import {
  GenericWeightFace,
  WEIGHT_CATEGORY_PREFIX,
  buildPreviewCatalog,
  resolveWeightMachineState,
  resolveWeightSelection,
  weightCategoryId,
} from "./weight-catalog";
import { weightRegistry, weightRegistryByDomain } from "../../src/weights/registry";
import type { WeightMeta } from "../../src/weights/types";

test("weight catalog: every registered Weight is one PreviewPanel entry in a per-domain category", () => {
  const catalog = buildPreviewCatalog();
  const weights = weightRegistry();
  expect(weights.length).toBeGreaterThan(0);
  const weightEntries = catalog.entries.filter((entry) => entry.category.startsWith(WEIGHT_CATEGORY_PREFIX));
  expect(weightEntries.map((entry) => entry.id).sort().join(",")).toBe(weights.map((meta) => meta.id).sort().join(","));
  // Each domain from weightRegistryByDomain() owns a rail category and at
  // least one entry; the number of categories tracks the registry, not a
  // hand-written list.
  const domains = weightRegistryByDomain().map((domain) => domain.module.replace(/^\.\//, "").replace(/\/manifest$/, ""));
  for (const domain of domains) {
    expect(catalog.categories.some((category) => category.id === weightCategoryId(domain))).toBe(true);
  }
  const weightCategories = catalog.categories.filter((category) => category.id.startsWith(WEIGHT_CATEGORY_PREFIX));
  expect(weightCategories.length).toBe(new Set(weights.map((meta) => meta.domain)).size);
  // Categories come before the weight groups: the review sections stay stable.
  expect(catalog.categories.slice(0, 3).map((category) => category.id).join(",")).toBe("pages,composites,components");
});

test("weight catalog: variants are the machine states and states are their mapped PreviewPanel tabs", () => {
  const catalog = buildPreviewCatalog();
  for (const meta of weightRegistry()) {
    const entry = catalog.entries.find((candidate) => candidate.id === meta.id);
    expect(`${meta.id}:${Boolean(entry)}`).toBe(`${meta.id}:true`);
    if (!entry) continue;
    const machineStates = Object.keys(meta.states);
    // Variants are the machine states (same set). The state mapped to
    // `default` is ordered first so the panel's initial variant and initial
    // `default` tab agree; the remaining states keep their declared order.
    const defaultFirst = [
      ...machineStates.filter((state) => meta.states[state] === "default"),
      ...machineStates.filter((state) => meta.states[state] !== "default"),
    ];
    expect(`${meta.id}:${entry.variants.map((variant) => variant.id).join(",")}`).toBe(`${meta.id}:${defaultFirst.join(",")}`);
    expect(`${meta.id}:${[...entry.variants.map((variant) => variant.id)].sort().join(",")}`).toBe(`${meta.id}:${[...machineStates].sort().join(",")}`);
    const mapped = [...new Set(Object.values(meta.states))];
    expect(`${meta.id}:${[...entry.states].sort().join(",")}`).toBe(`${meta.id}:${[...mapped].sort().join(",")}`);
    // Every declared machine state maps to one of the seven panel tabs.
    for (const machineState of machineStates) {
      expect(`${meta.id}.${machineState}:${PANEL_STATES.includes(meta.states[machineState])}`).toBe(`${meta.id}.${machineState}:true`);
      expect(entry.variants.find((variant) => variant.id === machineState)?.props?.previewState).toBe(meta.states[machineState]);
    }
    // Unmapped tabs carry a state-named explanation, never a silently rendered face.
    for (const state of PANEL_STATES) {
      if (entry.states.includes(state)) {
        expect(`${meta.id}.${state}:explained`).toBe(`${meta.id}.${state}:explained`);
        expect(entry.explanations?.[state]).toBeUndefined();
      } else {
        const reason = entry.explanations?.[state] ?? "";
        expect(`${meta.id}.${state}:${reason.includes(state)}`).toBe(`${meta.id}.${state}:true`);
      }
    }
    expect(entry.tags?.includes("weight")).toBe(true);
    expect(entry.tags?.includes(meta.domain)).toBe(true);
    expect((entry.renderedBy ?? "").length).toBeGreaterThan(0);
    expect((entry.source ?? "").startsWith(`web/src/weights/${meta.domain}/`)).toBe(true);
  }
});

test("weight catalog: unadapted domains render the generic state face and say so", () => {
  const catalog = buildPreviewCatalog();
  const generic = weightRegistry().find((meta) => !domainWeightRenderers[meta.id]);
  expect(Boolean(generic)).toBe(true);
  if (!generic) return;
  const entry = catalog.entries.find((candidate) => candidate.id === generic.id);
  expect(Boolean(entry)).toBe(true);
  if (!entry) return;
  expect(entry.renderedBy).toContain("generic");
  expect(entry.runtimeNote ?? "").toContain(`web/src/weights/${generic.domain}/preview.tsx`);
  // Rendering is real: the generic face draws metadata from WeightMeta.
  expect(typeof catalog.renderers[generic.id]).toBe("function");
  const face = GenericWeightFace({ meta: generic, machineState: Object.keys(generic.states)[0]!, panelState: "default" });
  expect(Boolean(face)).toBe(true);
  // The machine-state resolver maps a mapped tab to the machine state, keeps
  // the chosen variant when it already maps to the tab, and falls back to the
  // chosen variant for an unmapped tab.
  const states = Object.keys(generic.states);
  const first = states[0]!;
  const target = generic.states[first]!;
  expect(resolveWeightMachineState(generic, first, target)).toBe(first);
  const other = states.find((state) => generic.states[state] === target);
  if (other) expect(resolveWeightMachineState(generic, other, target)).toBe(other);
  const unmappedTab = PANEL_STATES.find((state) => !Object.values(generic.states).includes(state));
  if (unmappedTab) expect(resolveWeightMachineState(generic, first, unmappedTab)).toBe(first);
});

test("weight catalog: a domain adapter keyed by Weight id replaces the generic face", () => {
  const catalog = buildPreviewCatalog();
  // The example domain ships a REAL adapter (`web/src/weights/example/preview.tsx`);
  // the generated map imports it and the catalog entry is rendered by it, not
  // by the generic metadata face.
  const example = weightRegistry().find((meta) => meta.domain === "example");
  expect(Boolean(example)).toBe(true);
  if (example) {
    expect(weightRendererDomains.includes("example")).toBe(true);
    // The generated map re-exports the domain's own adapter module (same
    // function identity), not a copied stub. The live panel test
    // (`WeightPreview.test.tsx`) mounts that renderer and asserts the
    // production StatusCard testID while the generic face is absent.
    const adapter = exampleWeightRenderers[example.id];
    expect(typeof adapter).toBe("function");
    expect(domainWeightRenderers[example.id]).toBe(adapter);
    const entry = catalog.entries.find((candidate) => candidate.id === example.id);
    expect(entry?.renderedBy).toContain(`web/src/weights/example/preview.tsx`);
    expect(entry?.runtimeNote).toBeUndefined();
    // A registered domain without an adapter still gets the generic face and
    // says so (books / workspace-chat on this tree).
    const unadapted = weightRegistry().find((meta) => !domainWeightRenderers[meta.id]);
    if (unadapted) {
      const generic = catalog.entries.find((candidate) => candidate.id === unadapted.id);
      expect(generic?.renderedBy).toContain("generic");
      expect(generic?.runtimeNote ?? "").toContain(`web/src/weights/${unadapted.domain}/preview.tsx`);
    }
  }
  // An unknown id is absent: the catalog cannot silently invent domains.
  expect(catalog.entries.some((candidate) => candidate.id === "probe.only")).toBe(false);
  // Every entry has a renderer keyed by its id.
  for (const registered of weightRegistry()) expect(typeof buildPreviewCatalog().renderers[registered.id]).toBe("function");
});

test("weight catalog: kit/page manifest entries are adapted onto the seven tabs with extra states preserved", () => {
  const catalog = buildPreviewCatalog();
  const button = catalog.entries.find((entry) => entry.id === "Button");
  expect(Boolean(button)).toBe(true);
  if (!button) return;
  expect(button.category).toBe("components");
  expect(button.states.every((state) => PANEL_STATES.includes(state))).toBe(true);
  expect(button.variants.map((variant) => variant.id).join(",")).toBe("default,secondary,outline,ghost,destructive,link,sm,lg,field");
  // Conversation declares success outside the seven tabs; it stays selectable
  // as `state:success` and renders through the same EntryScenario path.
  const conversation = catalog.entries.find((entry) => entry.id === "Conversation");
  expect(Boolean(conversation)).toBe(true);
  if (!conversation) return;
  expect(conversation.variants.some((variant) => variant.id === "state:success")).toBe(true);
  expect([...conversation.states].sort().join(",")).toBe("default,disabled,empty,error,loading");
  // Panel tabs the entry does not declare carry a state-named explanation;
  // states outside the seven stay out of the tab list (never a fake face).
  for (const state of ["hover", "focus"]) {
    const reason = conversation.explanations?.[state as "hover" | "focus"] ?? "";
    expect(`${state}:${reason.includes(state)}`).toBe(`${state}:true`);
  }
  expect(conversation.states.includes("success" as never)).toBe(false);
  expect(typeof catalog.renderers.Conversation).toBe("function");
  // Every manifest entry has a renderer keyed by its id: the panel never
  // renders a blank bay for a catalog row.
  for (const entry of catalog.entries) expect(`${entry.id}:${typeof catalog.renderers[entry.id]}`).toBe(`${entry.id}:function`);
});

test("weight selection: a Variant-only pick renders that machine state, a State pick keeps tab priority", () => {
  // #738 P1-5: sg's PreviewPanel Variant picker moves only `variantId`; the
  // renderer diffs consecutive (variant, state) pairs so the newest choice
  // wins without weakening the State-tab-priority rule.
  const meta = weightRegistry().find((candidate) => candidate.id === "settings.about");
  expect(Boolean(meta)).toBe(true);
  if (!meta) return;
  // First paint: tab-priority resolution (catalog orders the default-mapped
  // state first, so the picker and the face agree).
  const first = resolveWeightSelection(meta!, null, { variantId: "online", state: "default" });
  expect(first.machineState).toBe("online");
  expect(first.panelState).toBe("default");
  // Variant-only pick: loading → loading while the State tab stays default.
  const variantPick = resolveWeightSelection(meta!, { variantId: "online", state: "default" }, { variantId: "loading", state: "default" });
  expect(variantPick.machineState).toBe("loading");
  expect(variantPick.panelState).toBe("loading");
  // State-only pick with a stale variant: the tab still wins (loading tab
  // resolves to the first machine state that maps to loading).
  const statePick = resolveWeightSelection(meta!, { variantId: "offline", state: "default" }, { variantId: "offline", state: "loading" });
  expect(statePick.machineState).toBe("loading");
  expect(statePick.panelState).toBe("loading");
  // A deep link / entry switch changes both axes: tab priority stands.
  const both = resolveWeightSelection(meta!, { variantId: "online", state: "default" }, { variantId: "offline", state: "error" });
  expect(both.machineState).toBe("error");
  expect(both.panelState).toBe("error");
  // A variant that is not a machine state falls back to the tab resolution.
  const unknown = resolveWeightSelection(meta!, { variantId: "online", state: "default" }, { variantId: "no-variants", state: "default" });
  expect(unknown.machineState).toBe("online");
  expect(unknown.panelState).toBe("default");
});
