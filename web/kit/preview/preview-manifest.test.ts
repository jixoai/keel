// The preview manifest's contract, as a pure test over the real manifest.
//
// This file reads `COMPONENTS_MANIFEST` / `PREVIEW_MANIFEST` /
// `EXCLUDED_KIT_EXPORTS` — the same objects the app and the registry generator
// consume — so the assertions can never drift from a second hand-written
// inventory. No DOM, no browser: every rule below is a property of the manifest
// data itself.
//
// What it pins:
//   - Card keeps the `press` state and its `gallery-card-press` coverage key
//     (the only packaged page that renders Card's interactive API);
//   - every `excludedExports` entry carries a non-empty rationale, no exclusion
//     name doubles as an entry id, and the type-only rationales are typed as
//     such (the generator additionally proves kind/file agreement);
//   - every entry declares `no-variants` honestly or real variants, never an
//     empty list left to be guessed;
//   - an unsupported state carries a non-empty explanation (so the renderer can
//     show why instead of rendering a default as if it were supported);
//   - ContainerProof is the one preview/composite/container-sensitive entry with
//     both the 320 and 720 scenarios declared;
//   - the manifest is one inventory: ids are unique and COMPONENTS_MANIFEST is
//     exactly the kit entries plus the preview entries.
import { expect, test } from "nsh/test";
import { KIT_MANIFEST, PREVIEW_STATES } from "../kit-manifest";
import { COMPONENTS_MANIFEST, EXCLUDED_KIT_EXPORTS, PREVIEW_MANIFEST, type PreviewEntry } from "./preview-manifest";

const supportOf = (entry: PreviewEntry, state: string) => entry.support[state as keyof typeof entry.support];

test("manifest: Card keeps the press state and its gallery-card-press coverage key", () => {
  const card = KIT_MANIFEST.find((entry) => entry.name === "Card");
  expect(Boolean(card)).toBe(true);
  const pressState = card?.states?.find((state) => state.id === "press");
  expect(Boolean(pressState)).toBe(true);
  // The key is what motion evidence measures; losing it silently drops the only
  // live proof of Card's interactive API.
  expect(pressState?.props?.testID).toBe("gallery-card-press");
  expect(typeof pressState?.props?.onPress).toBe("function");
  // The preview entry for Card must expose press as supported (not "unsupported
  // with an explanation"), or the gallery's live cell would disappear.
  const previewCard = COMPONENTS_MANIFEST.find((entry) => entry.id === "Card");
  expect(Boolean(previewCard)).toBe(true);
  expect(supportOf(previewCard as PreviewEntry, "press").supported).toBe(true);
  expect(previewCard?.states?.some((state) => state.id === "press")).toBe(true);
});

test("manifest: every excluded export carries a non-empty rationale", () => {
  const names = Object.keys(EXCLUDED_KIT_EXPORTS);
  expect(names.length).toBeGreaterThan(0);
  const empty = names.filter((name) => !EXCLUDED_KIT_EXPORTS[name] || EXCLUDED_KIT_EXPORTS[name].trim().length === 0);
  expect(empty.join(",")).toBe("");
  // A rationale that says nothing is as bad as an empty one: each names what the
  // export is instead of just "excluded".
  const vague = names.filter((name) => EXCLUDED_KIT_EXPORTS[name].trim().length < 12);
  expect(vague.join(",")).toBe("");
});

test("manifest: exclusions never collide with entry ids and the type-only set is typed", () => {
  const entryIds = new Set(COMPONENTS_MANIFEST.map((entry) => entry.id));
  const collisions = Object.keys(EXCLUDED_KIT_EXPORTS).filter((name) => entryIds.has(name));
  expect(collisions.join(",")).toBe("");
  // Type-only exports are the largest exclusion family; each states its
  // declaration kind and the file that declares it, which is exactly what the
  // generator verifies against the compiler.
  const typed = Object.entries(EXCLUDED_KIT_EXPORTS).filter(([, rationale]) => /\b(?:type alias|interface)\b/i.test(rationale));
  expect(typed.length).toBeGreaterThan(0);
  const mismatched = typed.filter(([, rationale]) => !/\bdeclared by (?:web\/|[^;]+\.[jt]sx?)\b/i.test(rationale));
  expect(mismatched.map(([name]) => name).join(",")).toBe("");
  // Every runtime-value exclusion says why it is not a component, never "type
  // only" (that phrasing belongs to the compiler-only family above).
  const typedNames = new Set(typed.map(([name]) => name));
  const mislabelled = Object.entries(EXCLUDED_KIT_EXPORTS).filter(([name, rationale]) => !typedNames.has(name) && /\btype[- ]only\b/i.test(rationale));
  expect(mislabelled.map(([name]) => name).join(",")).toBe("");
});

test("manifest: every entry declares no-variants or real variants, never an empty list", () => {
  const empty = COMPONENTS_MANIFEST.filter((entry) => !entry.variants || entry.variants.length === 0);
  expect(empty.map((entry) => entry.id).join(",")).toBe("");
  for (const entry of COMPONENTS_MANIFEST) {
    const ids = entry.variants.map((variant) => variant.id);
    expect(`${entry.id}:${ids.length > 0}`).toContain("true");
    // No duplicate variant ids inside one entry.
    expect(`${entry.id}:${new Set(ids).size === ids.length}`).toContain("true");
    if (ids.length === 1) expect(`${entry.id}:${ids[0]}`).toBe(`${entry.id}:no-variants`);
  }
});

test("manifest: unsupported states carry a visible, non-empty explanation", () => {
  const problems: string[] = [];
  for (const entry of COMPONENTS_MANIFEST) {
    for (const state of PREVIEW_STATES) {
      const support = entry.support[state];
      expect(`${entry.id}:${state}:${Boolean(support)}`).toContain("true");
      if (!support) { problems.push(`${entry.id}.${state} has no support declaration`); continue; }
      if (support.supported) continue;
      const explanation = support.explanation;
      if (typeof explanation !== "string" || explanation.trim().length === 0) problems.push(`${entry.id}.${state} has an empty explanation`);
      // It must name the state, so a reviewer reading the surface knows which
      // unsupported combination they picked.
      else if (!explanation.includes(state)) problems.push(`${entry.id}.${state} explanation does not name the state`);
    }
  }
  expect(problems.join("; ")).toBe("");
  // At least one state really is unsupported, or the rule above proves nothing.
  const unsupported = COMPONENTS_MANIFEST.filter((entry) => PREVIEW_STATES.some((state) => !entry.support[state].supported));
  expect(unsupported.length).toBeGreaterThan(0);
});

test("manifest: ContainerProof is the preview composite container-sensitive entry with 320 and 720", () => {
  const proof = COMPONENTS_MANIFEST.find((entry) => entry.id === "ContainerProof");
  expect(Boolean(proof)).toBe(true);
  expect(proof?.source).toBe("preview");
  expect(proof?.category).toBe("composite");
  expect(proof?.containerSensitivity).toBe("container-sensitive");
  const widths = (proof?.scenarios ?? []).map((scenario) => scenario.containerWidth).sort((a, b) => (a ?? 0) - (b ?? 0));
  expect(JSON.stringify(widths)).toBe(JSON.stringify([320, 720]));
  // It is the only container-sensitive entry: a kit entry claiming container
  // sensitivity without a measured scenario would be an unproven claim.
  const sensitive = COMPONENTS_MANIFEST.filter((entry) => entry.containerSensitivity === "container-sensitive");
  expect(sensitive.map((entry) => entry.id).join(",")).toBe("ContainerProof");
  // Every kit entry is declared container-insensitive, so no kit card claims
  // container-query support on the strength of the preview composite.
  const kitSensitive = COMPONENTS_MANIFEST.filter((entry) => entry.source === "kit" && entry.containerSensitivity !== "container-insensitive");
  expect(kitSensitive.map((entry) => entry.id).join(",")).toBe("");
});

test("manifest: one inventory — unique ids, kit entries plus preview entries, no extra cards", () => {
  const ids = COMPONENTS_MANIFEST.map((entry) => entry.id);
  expect(new Set(ids).size).toBe(ids.length);
  expect(COMPONENTS_MANIFEST.length).toBe(KIT_MANIFEST.length + PREVIEW_MANIFEST.length);
  // Every kit entry appears exactly once with source "kit"; every non-kit
  // entry (preview-only composite, page, page-level composite) once with its
  // own declarative source.
  const kitIds = new Set(KIT_MANIFEST.map((entry) => entry.name));
  expect(COMPONENTS_MANIFEST.filter((entry) => entry.source === "kit").length).toBe(kitIds.size);
  expect(COMPONENTS_MANIFEST.filter((entry) => entry.source !== "kit").map((entry) => entry.id).join(",")).toBe(PREVIEW_MANIFEST.map((entry) => entry.id).join(","));
});

test("manifest: components carry semantic multi-tags (Select/Combobox are form + overlay)", () => {
  for (const entry of COMPONENTS_MANIFEST) {
    expect(`${entry.id}:${entry.tags.length > 0}`).toContain("true");
    expect(`${entry.id}:${new Set(entry.tags).size === entry.tags.length}`).toContain("true");
  }
  const select = COMPONENTS_MANIFEST.find((entry) => entry.id === "Select");
  const combobox = COMPONENTS_MANIFEST.find((entry) => entry.id === "Combobox");
  expect(select?.tags.includes("form")).toBe(true);
  expect(select?.tags.includes("overlay")).toBe(true);
  expect(combobox?.tags.includes("form")).toBe(true);
  expect(combobox?.tags.includes("overlay")).toBe(true);
  const overlayTagged = COMPONENTS_MANIFEST.filter((entry) => entry.tags.includes("overlay")).map((entry) => entry.id);
  expect(overlayTagged.includes("Dialog")).toBe(true);
  expect(overlayTagged.includes("AlertDialog")).toBe(true);
  expect(overlayTagged.includes("Sheet")).toBe(true);
});

test("manifest: form controls, selectors and popups expose their real variant/size axes", () => {
  const ids = (entryId: string) => COMPONENTS_MANIFEST.find((entry) => entry.id === entryId)?.variants.map((variant) => variant.id) ?? [];
  expect(ids("Button").join(",")).toContain("link,sm,lg,field");
  expect(ids("Segmented").join(",")).toBe("sm,default,lg,field");
  expect(ids("InputGroup").join(",")).toBe("sm,default,lg,field");
  expect(ids("Combobox").join(",")).toBe("sm,default,lg,field");
  expect(ids("Select").join(",")).toContain("ghost,sm,lg,field");
  expect(ids("Popover").join(",")).toBe("bottom,top,left,right");
  expect(ids("Tooltip").join(",")).toBe("top,bottom,left,right");
  expect(ids("AlertDialog").join(",")).toBe("destructive,default");
  expect(ids("Progress").join(",")).toBe("default,danger");
  expect(ids("ContainerProof").join(",")).toBe("720,320");
});

test("manifest: ListPreview is the composite page-body list with loading/empty/error/permission states", () => {
  const list = COMPONENTS_MANIFEST.find((entry) => entry.id === "ListPreview");
  expect(Boolean(list)).toBe(true);
  expect(list?.source).toBe("preview");
  expect(list?.category).toBe("composite");
  expect(list?.wide).toBe(true);
  expect(list?.tags.join(",")).toBe("container,data-display,feedback");
  expect(list?.variants.map((variant) => variant.id).join(",")).toBe("comfortable,compact");
  for (const state of ["default", "loading", "empty", "error", "permission-denied"]) {
    expect(`${state}:${supportOf(list as PreviewEntry, state).supported}`).toBe(`${state}:true`);
  }
  expect(supportOf(list as PreviewEntry, "expired").supported).toBe(false);
});

test("manifest: ShellPreview registers the five-layer Shell composition with responsive and state coverage", () => {
  const shell = COMPONENTS_MANIFEST.find((entry) => entry.id === "ShellPreview");
  expect(Boolean(shell)).toBe(true);
  expect(shell?.source).toBe("preview");
  expect(shell?.category).toBe("composite");
  expect(shell?.wide).toBe(true);
  expect(shell?.tags.join(",")).toBe("layout,shell,navigation,container");
  expect(shell?.variants.map((variant) => variant.id).join(",")).toBe("auto,desktop,mobile");
  for (const state of ["default", "loading", "empty", "error", "permission-denied"]) {
    expect(`${state}:${supportOf(shell as PreviewEntry, state).supported}`).toBe(`${state}:true`);
  }
});
