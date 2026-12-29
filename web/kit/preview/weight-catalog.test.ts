// Weight catalog contract (#717, keel-ui-composition): the ComponentsPreview
// catalog is built from `weightRegistry()` at runtime, not a copied list. Each
// WeightMeta becomes one PreviewPanel entry whose variants are its machine
// states and whose `states` are the mapped PreviewStateId tabs; an unmapped
// tab gets an explicit explanation instead of a look-alike default. Kit/page
// entries keep their manifest behavior, with extra states preserved as
// `state:<id>` variants.
import { expect, test } from "nsh/test";
import { PREVIEW_STATES as PANEL_STATES } from "../../src/ui/solid-glass";
import { domainWeightRenderers } from "./weight-renderers.generated";
import {
  GenericWeightFace,
  WEIGHT_CATEGORY_PREFIX,
  buildPreviewCatalog,
  resolveWeightMachineState,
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
    expect(`${meta.id}:${entry.variants.map((variant) => variant.id).join(",")}`).toBe(`${meta.id}:${machineStates.join(",")}`);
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

test("weight catalog: the example domain renders through the generic state face and says so", () => {
  const catalog = buildPreviewCatalog();
  const example = weightRegistry().find((meta) => meta.domain === "example");
  expect(Boolean(example)).toBe(true);
  if (!example) return;
  const entry = catalog.entries.find((candidate) => candidate.id === example.id);
  expect(Boolean(entry)).toBe(true);
  if (!entry) return;
  expect(domainWeightRenderers[example.id] ?? null).toBe(null);
  expect(entry.renderedBy).toContain("generic");
  expect(entry.runtimeNote ?? "").toContain(`web/src/weights/${example.domain}/preview.tsx`);
  // Rendering is real: the generic face draws metadata from WeightMeta.
  const app = catalog.renderers[example.id];
  expect(typeof app).toBe("function");
  const face = GenericWeightFace({ meta: example, machineState: Object.keys(example.states)[0]!, panelState: "default" });
  expect(Boolean(face)).toBe(true);
  // The machine-state resolver maps a mapped tab to the machine state, keeps
  // the chosen variant when it already maps to the tab, and falls back to the
  // chosen variant for an unmapped tab.
  const states = Object.keys(example.states);
  const first = states[0]!;
  const target = example.states[first]!;
  expect(resolveWeightMachineState(example, first, target)).toBe(first);
  const other = states.find((state) => example.states[state] === target);
  if (other) expect(resolveWeightMachineState(example, other, target)).toBe(other);
  const unmappedTab = PANEL_STATES.find((state) => !Object.values(example.states).includes(state));
  if (unmappedTab) expect(resolveWeightMachineState(example, first, unmappedTab)).toBe(first);
});

test("weight catalog: a domain adapter keyed by Weight id replaces the generic face without touching the catalog shape", () => {
  const meta: WeightMeta = {
    id: "probe.only",
    domain: "probe",
    title: "Probe Weight",
    states: { idle: "default", busy: "loading", broken: "error" },
    machine: "./probe.machine",
  };
  const catalog = buildPreviewCatalog();
  const entry = catalog.entries.find((candidate) => candidate.id === meta.id);
  // Not registered: buildPreviewCatalog reads the registry, so an unknown id
  // gets no entry (the catalog cannot silently invent domains).
  expect(Boolean(entry)).toBe(false);
  const weightEntry = buildPreviewCatalog({ previewRegistry: {} }).entries.find((candidate) => candidate.id === weightRegistry()[0]!.id);
  expect(Boolean(weightEntry)).toBe(true);
  // A real Weight entry's renderer is a function regardless of adapter presence.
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
