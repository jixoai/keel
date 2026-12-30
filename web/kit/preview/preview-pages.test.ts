// Page/composite preview contract (#478): the manifest sections, the honest
// support matrix, and the dynamically generated coverage inventory.
//
// Every assertion reads the same data the preview app and the coverage gate
// read: no second hand-written list, no copied counts.
import { expect, test } from "nsh/test";
import { PREVIEW_STATES } from "../kit-manifest";
import {
  COMPONENTS_MANIFEST,
  PREVIEW_SECTIONS,
  PREVIEW_SOURCE_LABELS,
  isPreviewSection,
  pagePreview,
  previewEntry,
  sectionOf,
  type PreviewEntry,
} from "./preview-manifest";
import { PAGES_COVERAGE_ROWS, PAGES_COVERAGE_SUMMARY } from "./pages-coverage.generated";

const pages = () => COMPONENTS_MANIFEST.filter((entry) => entry.section === "pages");
const composites = () => COMPONENTS_MANIFEST.filter((entry) => entry.section === "composites");
const pageLike = () => COMPONENTS_MANIFEST.filter((entry) => entry.source === "page" || entry.source === "composite");
const supportOf = (entry: PreviewEntry, state: string) => entry.support[state as keyof typeof entry.support];

test("pages: sectionOf maps real sources to the three review groups", () => {
  expect(sectionOf("page")).toBe("pages");
  expect(sectionOf("composite")).toBe("composites");
  expect(sectionOf("preview")).toBe("composites");
  expect(sectionOf("kit")).toBe("components");
  expect(PREVIEW_SECTIONS.map((section) => section.id).join(",")).toBe("pages,composites,components");
  for (const section of PREVIEW_SECTIONS) expect(isPreviewSection(section.id)).toBe(true);
  expect(isPreviewSection("all")).toBe(false);
  expect(isPreviewSection(null)).toBe(false);
  // The preview app groups exactly by that rule, so every entry lands once.
  for (const entry of COMPONENTS_MANIFEST) expect(entry.section).toBe(sectionOf(entry.source));
  expect(PREVIEW_SOURCE_LABELS.page).toBe("Page");
  expect(PREVIEW_SOURCE_LABELS.composite).toBe("Composite");
});

test("pages: the first slice registers Conversation as a page and WorkNavigation/SessionList as composites", () => {
  const byId = (id: string) => COMPONENTS_MANIFEST.find((entry) => entry.id === id);
  expect(byId("Conversation")?.source).toBe("page");
  expect(byId("Conversation")?.category).toBe("page");
  expect(byId("Conversation")?.section).toBe("pages");
  expect(byId("WorkNavigation")?.source).toBe("composite");
  expect(byId("WorkNavigation")?.category).toBe("composite");
  expect(byId("WorkNavigation")?.section).toBe("composites");
  expect(byId("SessionList")?.source).toBe("composite");
  expect(byId("SessionList")?.section).toBe("composites");
  // Kit entries stay components, including compound kit components.
  expect(byId("Accordion")?.source).toBe("kit");
  expect(byId("Accordion")?.section).toBe("components");
  // The catalog grew from the first slice to every page/composite surface:
  // the page group owns the real screens/composites and each new entry is
  // backed by a preview wrapper + coverage row (see coverage test below).
  expect(pages().map((entry) => entry.id).sort().join(",")).toBe("AuthGate,BoardPage,Conversation,GonePage,IdentityChapter,PluginsScreen,RecordsChapter,SettingsScreen,TeamsChapter,WorkspacePage");
  expect(composites().map((entry) => entry.id).sort().join(",")).toBe("AttachmentRow,BooksChapterRoute,ChatViewEmbed,CommandPalette,ContainerProof,DeleteDialog,EmployeeDetailPanel,FreezeDialog,ListPreview,SandboxesSection,SessionList,SessionModelPicker,SessionStatusPane,SettingsFrame,ShareDialog,ShellPreview,SystemBarOverlays,TeamRunPage,WorkNavigation");
});

test("pages: every page/composite entry declares real variants and an honest support matrix", () => {
  const problems: string[] = [];
  for (const entry of pageLike()) {
    const variantIds = entry.variants.map((variant) => variant.id);
    if (variantIds.length === 0) problems.push(`${entry.id}: no variants`);
    if (new Set(variantIds).size !== variantIds.length) problems.push(`${entry.id}: duplicate variants`);
    // A single-variant entry must say `no-variants` (the manifest contract):
    // it is a genuinely single-surface screen (GonePage's fixed 404, the one
    // DeleteDialog question, AuthGate's one form whose faces are states), not
    // a dead second variant. Entries with a real axis declare >= 2 variants.
    if (variantIds.length === 1 && variantIds[0] !== "no-variants") problems.push(`${entry.id}: single variant must be no-variants`);
    // A variant axis must be real: every variant carries its own distinct props
    // (the same variant id also reaches the wrapper). Two variants with
    // identical/empty props would render the same face.
    const variantProps = entry.variants.map((variant) => JSON.stringify(variant.props ?? {}));
    if (new Set(variantProps).size !== variantProps.length) {
      problems.push(`${entry.id}: variants do not carry distinct props (${entry.variants.map((variant, index) => `${variant.id}=${variantProps[index]}`).join(", ")})`);
    }
    for (const state of PREVIEW_STATES) {
      const support = entry.support[state];
      if (!support) { problems.push(`${entry.id}.${state}: no support declaration`); continue; }
      if (!support.supported && !support.explanation.includes(state)) problems.push(`${entry.id}.${state}: explanation does not name the state`);
    }
  }
  expect(problems.join("; ")).toBe("");
  const conversation = COMPONENTS_MANIFEST.find((entry) => entry.id === "Conversation") as PreviewEntry;
  for (const state of ["default", "loading", "empty", "error", "disabled", "success"]) {
    expect(`Conversation.${state}:${supportOf(conversation, state).supported}`).toBe(`Conversation.${state}:true`);
  }
  for (const state of ["permission-denied", "expired", "press"]) {
    expect(`Conversation.${state}:${supportOf(conversation, state).supported}`).toBe(`Conversation.${state}:false`);
  }
  for (const id of ["WorkNavigation", "SessionList"]) {
    const entry = COMPONENTS_MANIFEST.find((candidate) => candidate.id === id) as PreviewEntry;
    for (const state of ["default", "loading", "empty", "error", "permission-denied", "success"]) {
      expect(`${id}.${state}:${supportOf(entry, state).supported}`).toBe(`${id}.${state}:true`);
    }
    for (const state of ["disabled", "expired", "press"]) {
      expect(`${id}.${state}:${supportOf(entry, state).supported}`).toBe(`${id}.${state}:false`);
    }
  }
});

test("pages: pagePreview keeps unsupported states unmounted with a state-named reason", () => {
  const entry = pagePreview({
    name: "ProbePage",
    source: "page",
    note: "probe",
    variants: [{ id: "wide" }],
    states: [{ id: "default" }],
    unsupported: { "permission-denied": "permission-denied: fixture has no permission face" },
  });
  expect(entry.section).toBe("pages");
  expect(entry.support.default.supported).toBe(true);
  const denied = entry.support["permission-denied"];
  expect(denied.supported).toBe(false);
  expect(!denied.supported && denied.explanation.startsWith("permission-denied:")).toBe(true);
  // A generic unsupported state still names itself.
  const expired = entry.support.expired;
  expect(!expired.supported && expired.explanation.includes("expired")).toBe(true);
});

test("pages: coverage rows resolve to real entries and the summary is computed from the rows", () => {
  const entryIds = new Set(COMPONENTS_MANIFEST.map((entry) => entry.id));
  const previewRows = PAGES_COVERAGE_ROWS.filter((row) => row.status === "preview");
  const uncoveredRows = PAGES_COVERAGE_ROWS.filter((row) => row.status === "uncovered");
  expect(PAGES_COVERAGE_SUMMARY.total).toBe(PAGES_COVERAGE_ROWS.length);
  expect(PAGES_COVERAGE_SUMMARY.preview).toBe(previewRows.length);
  expect(PAGES_COVERAGE_SUMMARY.uncovered).toBe(uncoveredRows.length);
  expect([...PAGES_COVERAGE_SUMMARY.previewEntries].sort().join(",")).toBe(previewRows.map((row) => row.entry).sort().join(","));
  expect([...PAGES_COVERAGE_SUMMARY.uncoveredIds].sort().join(",")).toBe(uncoveredRows.map((row) => row.id).sort().join(","));
  const missingEntries = previewRows.filter((row) => !entryIds.has(row.entry));
  expect(missingEntries.map((row) => `${row.id}:${row.entry}`).join(",")).toBe("");
  // Every page/composite manifest entry is covered by a preview row.
  const covered = new Set(previewRows.map((row) => row.entry));
  const missingPages = pageLike().filter((entry) => !covered.has(entry.id));
  expect(missingPages.map((entry) => entry.id).join(",")).toBe("");
  const emptyReasons = uncoveredRows.filter((row) => !row.note.trim() || !row.owner.trim());
  expect(emptyReasons.map((row) => row.id).join(",")).toBe("");
});

test("pages: coverage rows include every real route and the auth gate", () => {
  const routes = PAGES_COVERAGE_ROWS.filter((row) => row.kind === "route").map((row) => row.id).sort();
  expect(routes.join(",")).toBe("board,gone,identity,kit,plugins,records,settings,teams,workspace");
  expect(PAGES_COVERAGE_SUMMARY.routes).toBe(9);
  expect(PAGES_COVERAGE_ROWS.some((row) => row.id === "auth-gate" && row.kind === "gate")).toBe(true);
  // Duplicates would make a route look covered twice.
  const ids = PAGES_COVERAGE_ROWS.map((row) => row.id);
  expect(new Set(ids).size).toBe(ids.length);
});

test("pages: previewEntry stays the kit path and page entries keep the same shape", () => {
  const kit = previewEntry({ name: "Probe", group: "base", states: [{ id: "default" }] });
  expect(kit.source).toBe("kit");
  expect(kit.section).toBe("components");
  expect(kit.category).toBe("primitive");
  const page = pagePreview({
    name: "ProbeComposite",
    source: "composite",
    note: "probe",
    variants: [{ id: "wide" }],
    states: [{ id: "default" }, { id: "empty" }],
    unsupported: {},
  });
  expect(page.source).toBe("composite");
  expect(page.section).toBe("composites");
  expect(page.category).toBe("composite");
  expect(page.support.empty.supported).toBe(true);
});
