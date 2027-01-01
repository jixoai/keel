import { Scroll, batch, effect, setColorScheme, Text, UrlScheme, View, signal, windowSize, type JSX } from "nsh";
import { Combobox } from "../src/ui/kit/components/combobox";
import { Select } from "../src/ui/kit/components/select";
import { color, radius, space, typeScale, weight } from "../src/ui/kit/tokens";
import { AppShell, DOCK_HEIGHT, DOCK_RAMP_HEIGHT, PreviewPanel, type IconName, type ShellItem, type PreviewCatalogEntry, type PreviewCatalogCategory } from "../src/ui/solid-glass";
import { kitComponents, kitComponentSources, kitPublicInventory } from "./kit-registry.generated";
import { previewComponentSources, previewComponents } from "./preview/preview-registry.generated";
import { COMPONENTS_MANIFEST, PREVIEW_SECTIONS, PREVIEW_SOURCE_LABELS, isPreviewSection, type PreviewSection } from "./preview/preview-manifest";
import { PAGES_COVERAGE_SUMMARY } from "./preview/pages-coverage.generated";
import { PREVIEW_STATES } from "./kit-manifest";
import { KIT_GROUPS, KIT_MANIFEST } from "./kit-manifest";
import { KIT_SHELL_LABELS, KitGallery } from "./KitGallery";
import { ComponentsCanvas, EntryScenario } from "./preview/components-canvas";
import { overlayControlOpen, parseOverlayControl } from "./preview/overlay-control";
import { buildPreviewCatalog, weightCategoryId } from "./preview/weight-catalog";
import { weightRegistry } from "../src/weights/registry";

const params = new URL(UrlScheme.url() ?? "", "http://local").searchParams;
/** The review rail: one section filter for the whole manifest + Weight roster. */
const sectionFilter = signal<PreviewSection | "all">((() => {
  const requested = params.get("section");
  const manifestEntry = COMPONENTS_MANIFEST.find((item) => item.id === params.get("entry"));
  if (manifestEntry) return manifestEntry.section;
  // A Weight deep link (`?entry=books.run&section=pages`) asks for a Weight in
  // a specific section: render the unfiltered catalog (sections + Weight
  // groups) and seed the Weight selection below, instead of falling back to
  // the first page entry.
  const weightLinked = params.get("entry") !== null && weightRegistry().some((meta) => meta.id === params.get("entry"));
  if (weightLinked && isPreviewSection(requested)) return "all";
  if (!params.get("entry") && isPreviewSection(requested)) return requested;
  return "all";
})());
/** The selected entry id from `?entry=` (manifest id or Weight id), if it is
 * an entry the catalog knows. Used both to scope `?section=` and to seed the
 * panel/anchor selection on a Weight deep link. */
const deepLinkedEntry = (() => {
  const requested = params.get("entry");
  if (!requested) return undefined;
  const manifestEntry = COMPONENTS_MANIFEST.find((item) => item.id === requested);
  if (manifestEntry) return requested;
  return weightRegistry().some((meta) => meta.id === requested) ? requested : undefined;
})();
/** A `?entry=` id the catalog does not know: shown as a visible notice next to
 * the controls instead of silently pretending the first entry was requested. */
const unknownEntryId = (() => {
  const requested = params.get("entry");
  if (!requested) return null;
  if (COMPONENTS_MANIFEST.some((item) => item.id === requested)) return null;
  if (weightRegistry().some((meta) => meta.id === requested)) return null;
  return requested;
})();
const scheme = signal<"dark" | "light">(params.get("theme") === "light" ? "light" : "dark");
const singleOverlayControl = parseOverlayControl(params.toString());
const buildCatalog = (previewRegistry?: Record<string, unknown>) => buildPreviewCatalog({
  previewRegistry: previewRegistry ?? previewComponents,
  overlayOpen: (id) => overlayControlOpen(singleOverlayControl, id),
});
const catalog = buildCatalog();
const weightCount = weightRegistry().length;

export const resolvedEntrySource = (source: "kit" | "preview" | "page" | "composite", resolvedName?: string, pageSources?: Record<string, string>) => source === "kit" ? kitComponentSources[resolvedName ?? ""] ?? "registry" : previewComponentSources[resolvedName ?? ""] ?? pageSources?.[resolvedName ?? ""] ?? "preview";

/** The review shell's rail: `PREVIEW_SECTIONS` plus the "all" overview. */
const SECTION_ICONS: Record<PreviewSection, IconName> = {
  pages: "file-text",
  composites: "blocks",
  components: "layers",
};
const REVIEW_GROUP = "审查";
const entriesInSection = (section: PreviewSection | "all") =>
  catalog.entries.filter((entry) => section === "all" || entry.category === section);
const REVIEW_ITEMS: ShellItem[] = [
  { id: "all", title: "全部", icon: "list", group: REVIEW_GROUP, detail: `${catalog.entries.length} 项` },
  ...PREVIEW_SECTIONS.map((section) => ({
    id: section.id,
    title: section.label,
    icon: SECTION_ICONS[section.id],
    group: REVIEW_GROUP,
    detail: `${entriesInSection(section.id).length} 项`,
  })),
];
const selectSection = (value: PreviewSection | "all") => sectionFilter.set(value);
const sectionLabel = (value: PreviewSection | "all") => value === "all" ? "全部" : PREVIEW_SECTIONS.find((section) => section.id === value)?.label ?? value;

function reviewStatusLeft() {
  return (
    <Text testID="preview-status-coverage" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
      {windowSize().width < 700
        ? `覆盖 ${PAGES_COVERAGE_SUMMARY.preview} · UNCOVERED ${PAGES_COVERAGE_SUMMARY.uncovered} · Weights ${weightCount}`
        : `页面/复合覆盖 ${PAGES_COVERAGE_SUMMARY.preview} 条已预览 / ${PAGES_COVERAGE_SUMMARY.uncovered} 条 UNCOVERED · Keel-Weights ${weightCount} 条已入面板`}
    </Text>
  );
}

function reviewStatusRight() {
  return (
    <Text testID="preview-status-exports" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
      {windowSize().width < 900
        ? `出口 ${kitPublicInventory.runtime}`
        : `真实组件审查 · ${kitPublicInventory.runtime} 个公开运行时出口 · ${Object.keys(kitPublicInventory.typeOnly).length} 个仅类型声明`}
    </Text>
  );
}

function Choice(props: { label: string; value: string; values: string[]; onChange: (value: string) => void }) {
  return <Select accessibilityLabel={props.label} items={props.values.map((value) => ({ value, title: value }))} value={props.value} onChange={(value) => { if (value) props.onChange(value); }} />;
}

/** The visible anchor card for the selected entry (the sg PreviewPanel owns
 * the rail, pickers, bay and metadata; the host keeps one compact card for the
 * selected entry so a reviewer can read its source/states/variants at a glance
 * and the shell's in-card dock clearance stays measurable above the ramp).
 * `inline` is the narrow-viewport form (#738 P2-10): the anchor rides inside
 * the panel's own scroll after the panel so the first 390px screen belongs to
 * the preview stage instead of a fixed 168px anchor strip. */
function SelectedEntryAnchor(props: { entries: readonly PreviewCatalogEntry[]; selectedId: string; inline?: boolean }) {
  const selected = () => props.entries.find((entry) => entry.id === props.selectedId) ?? props.entries[0];
  const content = (
    <>
      <Text testID="preview-review-count" style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
        {`${props.entries.length} 项 · Keel-Weights 每个状态机状态可在面板上方 Variant/State 切换`}
      </Text>
      <View testID={`preview-entry-card-${selected().id}`} style={{ padding: space.md, gap: space.xs, borderWidth: 1, borderColor: color.border, borderRadius: radius.md, backgroundColor: color.card }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{`${selected().name} · ${selected().tags?.[0] ?? "page"} · ${selected().category}`}</Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`${selected().summary ?? ""}`}</Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`states: ${selected().states.join(",") || "—"} · variants: ${selected().variants.map((variant) => variant.id).join(",")}`}</Text>
      </View>
    </>
  );
  const contentStyle = { padding: space.xl, gap: space.md, paddingBottom: space.xl + DOCK_HEIGHT + DOCK_RAMP_HEIGHT };
  if (props.inline) {
    // A plain block inside the panel scroll: no nested scroll, and the stage
    // keeps the whole first screen above it.
    return (
      <View testID="preview-review-anchor" style={{ flexShrink: 0, ...contentStyle }}>
        {content}
      </View>
    );
  }
  return (
    <View style={{ flexShrink: 0, minHeight: 0 }}>
      <Scroll testID="preview-review-scroll" style={{ flexShrink: 0, maxHeight: 168 }} contentStyle={contentStyle}>
        {content}
      </Scroll>
    </View>
  );
}

function ReviewShell(props: { title: string; subtitle: string; children: JSX.Element }) {
  return (
    <AppShell
      items={REVIEW_ITEMS}
      activeId={sectionFilter()}
      onNavigate={(id) => { if (id === "all" || isPreviewSection(id)) selectSection(id); }}
      brand={{ name: "Keel UI Kit", subtitle: "Components Preview" }}
      title={props.title}
      subtitle={props.subtitle}
      labels={KIT_SHELL_LABELS}
      contentMode="fill"
      floatingCanvas
      nativeGlass={false}
      appearanceToggle={false}
      statusLeft={reviewStatusLeft()}
      statusRight={reviewStatusRight()}
    >
      {props.children}
    </AppShell>
  );
}

const panelLabels = {
  search: "搜索页面、复合组件、组件或 Weight",
  searchShort: "搜索",
  component: "组件",
  // Left is the variant axis (kit variants, or a Weight's machine states);
  // right is the seven-state PreviewPanel tab. The two are not both "state".
  variant: (count: number) => `Variant / 变体 (${count})`,
  state: (count: number) => `State / 映射状态 (${count})`,
  metadata: "元数据",
  statesDeclared: (count: number) => `声明状态 ${count}`,
  source: "来源",
  renderedBy: "渲染",
  summary: "摘要",
  tags: "标签",
  covers: "覆盖",
  runtimeNote: "运行说明",
  declaredLive: (state: string) => `${state} 已声明并真实渲染。`,
  unsupportedTitle: "此状态不支持预览",
  unsupportedDetail: (name: string, state: string) => `${name} · ${state} · 不渲染替代状态`,
  noRenderer: (id: string) => `缺少渲染器：${id}`,
  noMatches: "没有匹配的组件",
  noMatchesFor: (query: string) => `没有匹配「${query}」的组件`,
  clearSearch: "清空搜索",
  clear: "清空",
  unsupported: "不支持",
  noVariants: "无变体",
  count: (shown: number, total: number) => `${shown} / ${total} 项`,
  otherCategory: "其他",
  unsupportedGeneric: "该组件未声明此状态；预览不渲染替代外观。",
  registryDisagrees: "清单与注册表不一致；这是可见的失败，不是空白预览舱。",
};

/** The review's single item surface: the sg public PreviewPanel over the host
 * catalog (pages/composites/components + every registered Keel-Weight). */
function DefaultReview(props: { previewRegistry?: Record<string, unknown>; previewSources?: Record<string, string> }) {
  const localCatalog = buildCatalog(props.previewRegistry);
  const entries = () => entriesInSection(sectionFilter());
  // Mirror the PreviewPanel's selection for the anchor card. The panel owns
  // its selection signals; `onEntryIntent` reports every rail/picker choice,
  // and a section change resets both the panel and this mirror to the first
  // entry of the new list. A `?entry=` deep link seeds the selection (weight
  // ids included) so the card and bay agree on first paint.
  const initial = entries().find((entry) => entry.id === deepLinkedEntry)?.["id"] ?? entries()[0]?.id ?? "";
  const selectedId = signal(initial);
  // Below the compact phone band (<520, the sg PreviewPanel's own `compact`
  // picker breakpoint) the anchor rides inside the panel scroll instead of
  // pinning a 168px strip over the stage (#738 P2-10, 390×844).
  const narrowViewport = () => windowSize().width < 520;
  let lastSection = sectionFilter();
  effect(() => {
    const section = sectionFilter();
    if (section === lastSection) return;
    lastSection = section;
    selectedId.set(entries()[0]?.id ?? "");
  });
  const categories = (): readonly PreviewCatalogCategory[] => {
    const section = sectionFilter();
    if (section === "all") return catalog.categories;
    const base = catalog.categories.filter((category) => category.id === section);
    const weightDomains = catalog.categories.filter((category) => category.label.startsWith("Weights · "));
    return [...base, ...weightDomains];
  };
  return (
    <View style={{ flex: 1, minHeight: 0, minWidth: 0, flexDirection: "column" }}>
      <View testID="preview-review-controls" style={{ paddingHorizontal: space.xl, paddingVertical: space.md, gap: space.sm, borderBottomWidth: 1, borderColor: color.border, backgroundColor: color.panel }}>
        <Text testID="preview-review-section" style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{`${sectionLabel(sectionFilter())} · ${entries().length} 项 · Keel-Weights ${weightCount} 条`}</Text>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
          <Choice label="主题" value={scheme()} values={["dark", "light"]} onChange={(value) => { const next = value as "dark" | "light"; scheme.set(next); setColorScheme(next); }} />
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`深链 ?entry=&variant=&state=&theme= · 权重分组 ${catalog.categories.filter((category) => category.id.startsWith("weight:")).length} 个域`}</Text>
        </View>
        <If when={unknownEntryId !== null}>
          <Text testID="preview-entry-unknown" style={{ fontSize: typeScale.xs, color: color.warning }}>{`深链 ?entry=${unknownEntryId} 未找到对应条目，已回退到首项。`}</Text>
        </If>
      </View>
      <View style={{ flex: 1, minHeight: 0, flexDirection: "column" }}>
        {/* The panel's bay + metadata can exceed a short viewport (tall pages,
            390px, 800px windows). It owns one vertical Scroll inside the card so
            its content never paints over the anchor strip above the dock.
            On a narrow viewport (#738 P2-10, 390px) the anchor flies inline
            inside this same scroll after the panel instead of pinning a fixed
            168px strip over the first screen, so the stage gets the whole
            first screen and the anchor stays reachable by scrolling. */}
        <Scroll testID="preview-panel-scroll" style={{ flex: 1, minHeight: 0 }} contentStyle={{ paddingBottom: space.sm }}>
          <PreviewPanel
            entries={entries()}
            renderers={localCatalog.renderers}
            categories={categories()}
            labels={panelLabels}
            testID="preview-panel"
            style={{ width: "100%" }}
            onEntryIntent={(id) => selectedId.set(id)}
            // sg-v2.14.1 (#215, PR #216): a Variant pick also selects the
            // State tab its `props.previewState` maps to (the Weight catalog's
            // variants all carry their machine state's mapped tab, so the
            // State picker follows the variant instead of showing a stale tab).
            syncStateToVariant
          />
          <If when={narrowViewport()}>
            <SelectedEntryAnchor entries={entries()} selectedId={selectedId()} inline />
          </If>
        </Scroll>
        <If when={!narrowViewport()}>
          <SelectedEntryAnchor entries={entries()} selectedId={selectedId()} />
        </If>
      </View>
    </View>
  );
}

function ReviewSurface(props: { previewRegistry?: Record<string, unknown>; previewSources?: Record<string, string> }) {
  const mode = params.get("mode");
  if (mode === "kit") return <KitGallery onAppearanceChange={(next) => scheme.set(next)} />;
  if (mode === "canvas") {
    return (
      <ReviewShell title="Components Preview · Canvas" subtitle="真实组件审查 · 缩放画布">
        <ComponentsCanvas previewRegistry={props.previewRegistry} section={sectionFilter} />
      </ReviewShell>
    );
  }
  return (
    <ReviewShell title="Components Preview" subtitle="真实组件审查 · 单一组件卡">
      <DefaultReview previewRegistry={props.previewRegistry} previewSources={props.previewSources} />
    </ReviewShell>
  );
}

export function ComponentsPreview(props: { previewRegistry?: Record<string, unknown>; previewSources?: Record<string, string> } = {}) { setColorScheme(scheme()); return <ReviewSurface previewRegistry={props.previewRegistry} previewSources={props.previewSources} />; }
